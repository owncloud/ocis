package extensions_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	permissionsapi "github.com/cs3org/go-cs3apis/cs3/permissions/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	"github.com/go-chi/chi/v5"
	revactx "github.com/owncloud/reva/v2/pkg/ctx"
	cs3mocks "github.com/owncloud/reva/v2/tests/cs3mocks/mocks"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/graph/mocks"
	"github.com/owncloud/ocis/v2/services/web/pkg/config"
	"github.com/owncloud/ocis/v2/services/web/pkg/extensions"
)

type fakeMarketplace struct {
	resolveErr  error
	downloadErr error
	zip         []byte
	downloads   int
}

func (f *fakeMarketplace) Resolve(_ context.Context, id, version string) (extensions.MarketplaceVersion, error) {
	if f.resolveErr != nil {
		return extensions.MarketplaceVersion{}, f.resolveErr
	}
	return extensions.MarketplaceVersion{Version: version, URL: "https://example.com/" + id + ".zip"}, nil
}

func (f *fakeMarketplace) Download(_ context.Context, _ extensions.MarketplaceVersion, _ string) (*zip.Reader, func(), error) {
	f.downloads++
	if f.downloadErr != nil {
		return nil, nil, f.downloadErr
	}
	zr, err := zip.NewReader(bytes.NewReader(f.zip), int64(len(f.zip)))
	return zr, func() {}, err
}

type handlerEnv struct {
	router      http.Handler
	dir         string
	marketplace *fakeMarketplace
	invalidated int
}

type envOptions struct {
	cfg       config.Extensions
	allowed   bool
	noUser    bool
	permCheck bool // whether a permission check is expected
	permCode  rpc.Code
}

func newHandlerEnv(t *testing.T, o envOptions) *handlerEnv {
	t.Helper()
	env := &handlerEnv{dir: t.TempDir(), marketplace: &fakeMarketplace{zip: zipBytes(t)}}

	selector := mocks.NewSelectable[gateway.GatewayAPIClient](t)
	if o.permCheck {
		gw := cs3mocks.NewGatewayAPIClient(t)
		code := rpc.Code_CODE_PERMISSION_DENIED
		if o.allowed {
			code = rpc.Code_CODE_OK
		}
		if o.permCode != 0 {
			code = o.permCode
		}
		gw.EXPECT().CheckPermission(mock.Anything, mock.MatchedBy(func(req *permissionsapi.CheckPermissionRequest) bool {
			return req.GetPermission() == "Extensions.Manage" && req.GetSubjectRef().GetUserId().GetOpaqueId() == "admin-id"
		})).Return(&permissionsapi.CheckPermissionResponse{Status: &rpc.Status{Code: code}}, nil)
		selector.EXPECT().Next().Return(gw, nil)
	}

	h := extensions.NewHandler(extensions.HandlerOptions{
		Logger:          log.NopLogger(),
		Config:          o.cfg,
		Installer:       extensions.NewInstaller(env.dir, func(id string) bool { return id == "files" }, log.NopLogger()),
		Marketplace:     env.marketplace,
		GatewaySelector: selector,
		Invalidate:      func() { env.invalidated++ },
	})

	r := chi.NewRouter()
	if !o.noUser {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := revactx.ContextSetUser(r.Context(), &userpb.User{Id: &userpb.UserId{OpaqueId: "admin-id"}})
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
	}
	r.Route("/web/extensions", h.Routes)
	env.router = r
	return env
}

func allOn() config.Extensions {
	return config.Extensions{InstallEnabled: true, LocalInstallEnabled: true}
}
func demoCfg() config.Extensions { return config.Extensions{InstallEnabled: true} }

func (e *handlerEnv) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

func installReq(id, version string) *http.Request {
	b, _ := json.Marshal(map[string]string{"id": id, "version": version})
	return httptest.NewRequest(http.MethodPost, "/web/extensions", bytes.NewReader(b))
}

func uploadReq(t *testing.T, filename string, content []byte) *http.Request {
	t.Helper()
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	fw, err := mw.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, _ = fw.Write(content)
	require.NoError(t, mw.Close())
	req := httptest.NewRequest(http.MethodPost, "/web/extensions/upload", body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func allRequests(t *testing.T) map[string]func() *http.Request {
	return map[string]func() *http.Request{
		"list":      func() *http.Request { return httptest.NewRequest(http.MethodGet, "/web/extensions", nil) },
		"install":   func() *http.Request { return installReq("foo", "1.0.0") },
		"upload":    func() *http.Request { return uploadReq(t, "foo.zip", zipBytes(t)) },
		"uninstall": func() *http.Request { return httptest.NewRequest(http.MethodDelete, "/web/extensions/foo", nil) },
	}
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	return body.Error
}

func TestHandler_InstallFlagOff(t *testing.T) {
	for name, req := range allRequests(t) {
		env := newHandlerEnv(t, envOptions{cfg: config.Extensions{LocalInstallEnabled: true}})
		rec := env.do(req())
		require.Equal(t, http.StatusNotFound, rec.Code, name)
		require.Equal(t, "disabled", errorCode(t, rec), name)
	}
}

func TestHandler_NoPermission(t *testing.T) {
	for name, req := range allRequests(t) {
		env := newHandlerEnv(t, envOptions{cfg: allOn(), permCheck: true})
		require.Equal(t, http.StatusForbidden, env.do(req()).Code, name)
		require.Empty(t, dirEntries(t, env.dir), name)
	}
}

func TestHandler_PermissionCheckFails(t *testing.T) {
	env := newHandlerEnv(t, envOptions{cfg: allOn(), permCheck: true, permCode: rpc.Code_CODE_INTERNAL})
	rec := env.do(httptest.NewRequest(http.MethodGet, "/web/extensions", nil))
	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestHandler_NoUser(t *testing.T) {
	for name, req := range allRequests(t) {
		env := newHandlerEnv(t, envOptions{cfg: allOn(), noUser: true})
		require.Equal(t, http.StatusUnauthorized, env.do(req()).Code, name)
	}
}

func TestHandler_DemoConfig(t *testing.T) {
	// local install off: upload is 404, marketplace install works
	env := newHandlerEnv(t, envOptions{cfg: demoCfg(), allowed: true, permCheck: true})
	require.Equal(t, http.StatusNotFound, env.do(uploadReq(t, "foo.zip", zipBytes(t))).Code)
	require.Equal(t, http.StatusCreated, env.do(installReq("foo", "1.0.0")).Code)
}

func TestHandler_LocalWithoutInstallIsOff(t *testing.T) {
	env := newHandlerEnv(t, envOptions{cfg: config.Extensions{LocalInstallEnabled: true}})
	rec := env.do(uploadReq(t, "foo.zip", zipBytes(t)))
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "disabled", errorCode(t, rec))
}

func TestHandler_InstallListUninstall(t *testing.T) {
	env := newHandlerEnv(t, envOptions{cfg: allOn(), allowed: true, permCheck: true})

	rec := env.do(installReq("foo", "1.0.0"))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var m extensions.Marker
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &m))
	require.Equal(t, "foo", m.ID)
	require.Equal(t, "1.0.0", m.Version)
	require.Equal(t, extensions.SourceMarketplace, m.Source)
	require.Equal(t, "admin-id", m.InstalledBy)
	require.Equal(t, 1, env.invalidated)

	rec = env.do(httptest.NewRequest(http.MethodGet, "/web/extensions", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var list struct {
		Extensions []extensions.Marker `json:"extensions"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Extensions, 1)

	rec = env.do(httptest.NewRequest(http.MethodDelete, "/web/extensions/foo", nil))
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, 2, env.invalidated)
	require.Empty(t, dirEntries(t, env.dir))
}

func TestHandler_InstallChecksIDBeforeDownload(t *testing.T) {
	env := newHandlerEnv(t, envOptions{cfg: allOn(), allowed: true, permCheck: true})
	require.Equal(t, http.StatusCreated, env.do(installReq("foo", "1.0.0")).Code)
	require.Equal(t, 1, env.marketplace.downloads)

	for _, id := range []string{"foo", "files"} {
		rec := env.do(installReq(id, "1.0.0"))
		require.Equal(t, http.StatusConflict, rec.Code, id)
	}
	require.Equal(t, 1, env.marketplace.downloads)
}

func TestHandler_Upload(t *testing.T) {
	env := newHandlerEnv(t, envOptions{cfg: allOn(), allowed: true, permCheck: true})

	rec := env.do(uploadReq(t, "my-ext.zip", zipBytes(t)))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var m extensions.Marker
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &m))
	require.Equal(t, "foo", m.ID)
	require.Equal(t, extensions.SourceUpload, m.Source)
	require.Equal(t, 1, env.invalidated)
	require.FileExists(t, filepath.Join(env.dir, "foo", "manifest.json"))
}

func TestHandler_ErrorMapping(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(env *handlerEnv)
		req    func(t *testing.T) *http.Request
		status int
		code   string
	}{
		{"invalid id", nil, func(*testing.T) *http.Request { return installReq("Foo_1", "1.0.0") }, http.StatusBadRequest, "invalid_id"},
		{"reserved id", nil, func(*testing.T) *http.Request { return installReq("files", "1.0.0") }, http.StatusConflict, "reserved_id"},
		{"unknown", func(e *handlerEnv) { e.marketplace.resolveErr = extensions.ErrUnknownExtension }, func(*testing.T) *http.Request { return installReq("foo", "1.0.0") }, http.StatusBadRequest, "unknown_extension"},
		{"incompatible", func(e *handlerEnv) { e.marketplace.resolveErr = extensions.ErrIncompatibleVersion }, func(*testing.T) *http.Request { return installReq("foo", "1.0.0") }, http.StatusBadRequest, "incompatible_version"},
		{"download failed", func(e *handlerEnv) {
			e.marketplace.downloadErr = errors.Join(extensions.ErrDownloadFailed, errors.New("boom"))
		}, func(*testing.T) *http.Request { return installReq("foo", "1.0.0") }, http.StatusBadGateway, "download_failed"},
		{"too large download", func(e *handlerEnv) {
			e.marketplace.downloadErr = errors.Join(extensions.ErrDownloadFailed, extensions.ErrTooLarge)
		}, func(*testing.T) *http.Request { return installReq("foo", "1.0.0") }, http.StatusBadGateway, "download_failed"},
		{"already installed", func(e *handlerEnv) {
			require.NoError(t, os.MkdirAll(filepath.Join(e.dir, "foo"), 0o755))
		}, func(*testing.T) *http.Request { return installReq("foo", "1.0.0") }, http.StatusConflict, "already_installed"},
		{"invalid archive", nil, func(t *testing.T) *http.Request { return uploadReq(t, "foo.zip", []byte("not a zip")) }, http.StatusBadRequest, "invalid_archive"},
		{"upload without manifest", nil, func(t *testing.T) *http.Request {
			return uploadReq(t, "foo.zip", zipWithoutManifest(t))
		}, http.StatusBadRequest, "invalid_archive"},
		// the user picked no file, a broken marketplace archive is an upstream failure
		{"marketplace archive without manifest", func(e *handlerEnv) {
			e.marketplace.zip = zipWithoutManifest(t)
		}, func(*testing.T) *http.Request { return installReq("foo", "1.0.0") }, http.StatusBadGateway, "download_failed"},
		{"id required", nil, func(t *testing.T) *http.Request {
			buf := &bytes.Buffer{}
			zw := zip.NewWriter(buf)
			for _, e := range appEntries("") {
				w, _ := zw.Create(e.name)
				_, _ = w.Write([]byte(e.content))
			}
			_ = zw.Close()
			return uploadReq(t, "___.zip", buf.Bytes())
		}, http.StatusBadRequest, "id_required"},
		{"upload too large", nil, func(t *testing.T) *http.Request {
			return uploadReq(t, "foo.zip", bytes.Repeat([]byte("a"), int(extensions.MaxArchiveBytes)+1))
		}, http.StatusRequestEntityTooLarge, "too_large"},
		{"not managed", func(e *handlerEnv) {
			require.NoError(t, os.MkdirAll(filepath.Join(e.dir, "foo"), 0o755))
		}, func(*testing.T) *http.Request {
			return httptest.NewRequest(http.MethodDelete, "/web/extensions/foo", nil)
		}, http.StatusForbidden, "not_managed"},
		{"not found", nil, func(*testing.T) *http.Request {
			return httptest.NewRequest(http.MethodDelete, "/web/extensions/foo", nil)
		}, http.StatusNotFound, "not_found"},
		{"bad json", nil, func(*testing.T) *http.Request {
			return httptest.NewRequest(http.MethodPost, "/web/extensions", strings.NewReader("{"))
		}, http.StatusBadRequest, "invalid_request"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newHandlerEnv(t, envOptions{cfg: allOn(), allowed: true, permCheck: true})
			if tc.setup != nil {
				tc.setup(env)
			}
			rec := env.do(tc.req(t))
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			require.Equal(t, tc.code, errorCode(t, rec))
			require.Equal(t, 0, env.invalidated)
		})
	}
}

func TestHandler_InstallWithMarketplaceID(t *testing.T) {
	env := newHandlerEnv(t, envOptions{cfg: allOn(), allowed: true, permCheck: true})

	rec := env.do(installReq("com.github.owncloud.web-extensions.draw-io", "1.0.0"))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var m extensions.Marker
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &m))
	require.Equal(t, "draw-io", m.ID)
	require.Equal(t, "com.github.owncloud.web-extensions.draw-io", m.MarketplaceID)
	require.FileExists(t, filepath.Join(env.dir, "draw-io", "manifest.json"))
}

func TestHandler_InstallRejectsInvalidMarketplaceID(t *testing.T) {
	for _, id := range []string{"com.example.", "../evil", "Com.Example.App", "a..b"} {
		env := newHandlerEnv(t, envOptions{cfg: allOn(), allowed: true, permCheck: true})
		rec := env.do(installReq(id, "1.0.0"))
		require.Equal(t, http.StatusBadRequest, rec.Code, id)
		require.Equal(t, "invalid_id", errorCode(t, rec), id)
	}
}

func TestHandler_UploadDerivesID(t *testing.T) {
	flat := &bytes.Buffer{}
	zw := zip.NewWriter(flat)
	for _, e := range appEntries("") {
		w, _ := zw.Create(e.name)
		_, _ = w.Write([]byte(e.content))
	}
	require.NoError(t, zw.Close())

	for _, tc := range []struct {
		filename string
		zip      []byte
		want     string
	}{
		// the top-level folder wins, versioned file names would install copies under other ids
		{"foo-1.2.0.zip", zipBytes(t), "foo"},
		{"Vim_Nav 1.0.zip", zipBytes(t), "foo"},
		// a flat archive is installed under its file name
		{"Vim_Nav 1.0.zip", flat.Bytes(), "vim-nav-1-0"},
		{"vim-nav.ZIP", flat.Bytes(), "vim-nav"},
	} {
		env := newHandlerEnv(t, envOptions{cfg: allOn(), allowed: true, permCheck: true})
		rec := env.do(uploadReq(t, tc.filename, tc.zip))
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		var m extensions.Marker
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &m))
		require.Equal(t, tc.want, m.ID, tc.filename)
	}
}

func TestHandler_UploadBrokenBodyIsInvalidRequest(t *testing.T) {
	env := newHandlerEnv(t, envOptions{cfg: allOn(), allowed: true, permCheck: true})

	// cut off the body in the middle of the file part
	req := uploadReq(t, "my-ext.zip", zipBytes(t))
	full, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	truncated := httptest.NewRequest(http.MethodPost, "/web/extensions/upload", bytes.NewReader(full[:len(full)/2]))
	truncated.Header.Set("Content-Type", req.Header.Get("Content-Type"))

	rec := env.do(truncated)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Equal(t, "invalid_request", errorCode(t, rec))
}

func zipWithoutManifest(t *testing.T) []byte {
	t.Helper()
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	w, err := zw.Create("foo/js/app.js")
	require.NoError(t, err)
	_, _ = w.Write([]byte("export default {}"))
	require.NoError(t, zw.Close())
	return buf.Bytes()
}
