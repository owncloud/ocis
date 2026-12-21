package extensions

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	permissionsapi "github.com/cs3org/go-cs3apis/cs3/permissions/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	"github.com/go-chi/chi/v5"
	revactx "github.com/owncloud/reva/v2/pkg/ctx"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"
	"google.golang.org/grpc/metadata"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/web/pkg/config"
)

const (
	// ManagePermission is the permission required to manage extensions.
	ManagePermission = "Extensions.Manage"

	maxJSONBodyBytes  = 1 << 20
	multipartOverhead = 1 << 20
)

var errInvalidRequest = errors.New("invalid_request")

// MarketplaceClient resolves and downloads marketplace extensions.
type MarketplaceClient interface {
	Resolve(ctx context.Context, id, version string) (MarketplaceVersion, error)
	Download(ctx context.Context, v MarketplaceVersion, dir string) (*zip.Reader, func(), error)
}

// HandlerOptions configure the Handler.
type HandlerOptions struct {
	Logger          log.Logger
	Config          config.Extensions
	Installer       *Installer
	Marketplace     MarketplaceClient
	GatewaySelector pool.Selectable[gateway.GatewayAPIClient]
	// Invalidate is called after every successful installation or removal.
	Invalidate func()
}

// Handler serves the extension management api.
type Handler struct {
	HandlerOptions
}

// NewHandler creates a new Handler.
func NewHandler(o HandlerOptions) *Handler {
	if o.Invalidate == nil {
		o.Invalidate = func() {}
	}
	return &Handler{HandlerOptions: o}
}

// Routes registers the extension management routes.
func (h *Handler) Routes(r chi.Router) {
	r.Use(h.requireFlag(func() bool { return h.Config.InstallEnabled }))
	r.Use(h.requirePermission)

	r.Get("/", h.list)
	r.Post("/", h.install)
	r.With(h.requireFlag(func() bool { return h.Config.InstallEnabled && h.Config.LocalInstallEnabled })).
		Post("/upload", h.upload)
	r.Delete("/{id}", h.uninstall)
}

func (h *Handler) requireFlag(enabled func() bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !enabled() {
				writeError(w, http.StatusNotFound, ErrDisabled)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) requirePermission(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := revactx.ContextGetUser(r.Context())
		if !ok || user.GetId() == nil {
			writeError(w, http.StatusUnauthorized, errors.New("unauthorized"))
			return
		}

		gatewayClient, err := h.GatewaySelector.Next()
		if err != nil {
			h.Logger.Error().Err(err).Msg("could not select gateway client")
			writeError(w, http.StatusInternalServerError, errors.New("internal"))
			return
		}

		ctx := r.Context()
		if token := r.Header.Get(revactx.TokenHeader); token != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, revactx.TokenHeader, token)
		}
		rsp, err := gatewayClient.CheckPermission(ctx, &permissionsapi.CheckPermissionRequest{
			Permission: ManagePermission,
			SubjectRef: &permissionsapi.SubjectReference{
				Spec: &permissionsapi.SubjectReference_UserId{UserId: user.GetId()},
			},
		})
		if err != nil {
			h.Logger.Error().Err(err).Msg("could not check permission")
			writeError(w, http.StatusInternalServerError, errors.New("internal"))
			return
		}
		switch rsp.GetStatus().GetCode() {
		case rpc.Code_CODE_OK:
		case rpc.Code_CODE_PERMISSION_DENIED:
			writeError(w, http.StatusForbidden, errors.New("forbidden"))
			return
		default:
			h.Logger.Error().Str("code", rsp.GetStatus().GetCode().String()).Str("message", rsp.GetStatus().GetMessage()).Msg("could not check permission")
			writeError(w, http.StatusInternalServerError, errors.New("internal"))
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (h *Handler) list(w http.ResponseWriter, _ *http.Request) {
	markers, err := h.Installer.List()
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"extensions": markers})
}

func (h *Handler) install(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("invalid_request"))
		return
	}
	id, err := InstallID(body.ID)
	if err != nil {
		h.fail(w, err)
		return
	}
	if err := h.Installer.Available(id); err != nil {
		h.fail(w, err)
		return
	}

	v, err := h.Marketplace.Resolve(r.Context(), body.ID, body.Version)
	if err != nil {
		h.fail(w, err)
		return
	}
	zr, cleanup, err := h.Marketplace.Download(r.Context(), v, h.Installer.StagingDir())
	if err != nil {
		h.fail(w, err)
		return
	}
	defer cleanup()

	h.installArchive(w, r, zr, id, "", Marker{MarketplaceID: body.ID, Version: v.Version, Source: SourceMarketplace}, true)
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxArchiveBytes+multipartOverhead)

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("invalid_request"))
		return
	}

	var (
		fallbackID string
		zr         *zip.Reader
		cleanup    = func() {}
	)
	defer func() { cleanup() }()

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			h.fail(w, uploadError(errors.Join(ErrReadFailed, err)))
			return
		}

		switch part.FormName() {
		case "file":
			if zr != nil {
				writeError(w, http.StatusBadRequest, errors.New("invalid_request"))
				return
			}
			// the extension is installed under the single top-level folder of the archive,
			// flat archives under their file name
			fallbackID = IDFromFilename(part.FileName())
			zr, cleanup, err = ReadArchive(part, h.Installer.StagingDir(), MaxArchiveBytes)
			if err != nil {
				cleanup = func() {}
				h.fail(w, uploadError(err))
				return
			}
		}
		_ = part.Close()
	}

	if zr == nil {
		writeError(w, http.StatusBadRequest, errors.New("invalid_request"))
		return
	}

	h.installArchive(w, r, zr, "", fallbackID, Marker{Source: SourceUpload}, false)
}

// installArchive installs the archive, fromMarketplace reports broken archives as upstream failures, the user picked no file.
func (h *Handler) installArchive(w http.ResponseWriter, r *http.Request, zr *zip.Reader, id, fallbackID string, m Marker, fromMarketplace bool) {
	user := revactx.ContextMustGetUser(r.Context())
	m.InstalledAt = time.Now().UTC()
	m.InstalledBy = user.GetId().GetOpaqueId()

	id, err := h.Installer.Install(zr, id, fallbackID, m)
	if err != nil {
		if fromMarketplace && (errors.Is(err, ErrInvalidArchive) || errors.Is(err, ErrTooLarge)) {
			err = errors.Join(ErrDownloadFailed, err)
		}
		h.fail(w, err)
		return
	}
	h.Invalidate()
	m.ID = id

	h.Logger.Info().
		Str("id", m.ID).
		Str("version", m.Version).
		Str("source", string(m.Source)).
		Str("user", m.InstalledBy).
		Msg("extension installed")

	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) uninstall(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Installer.Uninstall(id); err != nil {
		h.fail(w, err)
		return
	}
	h.Invalidate()

	h.Logger.Info().
		Str("id", id).
		Str("user", revactx.ContextMustGetUser(r.Context()).GetId().GetOpaqueId()).
		Msg("extension uninstalled")

	w.WriteHeader(http.StatusNoContent)
}

// uploadError maps body size errors of the request to ErrTooLarge and broken request bodies to errInvalidRequest.
func uploadError(err error) error {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return ErrTooLarge
	}
	if errors.Is(err, ErrReadFailed) {
		return errInvalidRequest
	}
	return err
}

var errorStatus = []struct {
	err    error
	status int
}{
	// download failures may wrap other errors like ErrTooLarge, they must be matched first
	{ErrDownloadFailed, http.StatusBadGateway},
	{ErrTooLarge, http.StatusRequestEntityTooLarge},
	{errInvalidRequest, http.StatusBadRequest},
	{ErrInvalidID, http.StatusBadRequest},
	{ErrIDRequired, http.StatusBadRequest},
	{ErrInvalidArchive, http.StatusBadRequest},
	{ErrIncompatibleVersion, http.StatusBadRequest},
	{ErrUnknownExtension, http.StatusBadRequest},
	{ErrAlreadyInstalled, http.StatusConflict},
	{ErrReservedID, http.StatusConflict},
	{ErrNotManaged, http.StatusForbidden},
	{ErrNotFound, http.StatusNotFound},
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	for _, e := range errorStatus {
		if errors.Is(err, e.err) {
			if e.status == http.StatusBadGateway {
				h.Logger.Warn().Err(err).Msg("extension download failed")
			}
			writeError(w, e.status, e.err)
			return
		}
	}
	h.Logger.Error().Err(err).Msg("extension operation failed")
	writeError(w, http.StatusInternalServerError, errors.New("internal"))
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
