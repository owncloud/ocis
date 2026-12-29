// Copyright 2018-2021 CERN
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// In applying this license, CERN does not waive the privileges and immunities
// granted to it by virtue of its status as an Intergovernmental Organization
// or submit itself to any jurisdiction.

package tus

import (
	"context"
	"net/http"
	"path"
	"regexp"
	"strconv"

	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/mitchellh/mapstructure"
	"github.com/pkg/errors"
	"github.com/rs/zerolog"
	tusd "github.com/tus/tusd/v2/pkg/handler"
	"golang.org/x/exp/slog"

	"github.com/owncloud/reva/v2/internal/http/services/owncloud/ocdav/net"
	"github.com/owncloud/reva/v2/pkg/appctx"
	"github.com/owncloud/reva/v2/pkg/events"
	"github.com/owncloud/reva/v2/pkg/rhttp/datatx"
	"github.com/owncloud/reva/v2/pkg/rhttp/datatx/manager/registry"
	"github.com/owncloud/reva/v2/pkg/rhttp/datatx/metrics"
	"github.com/owncloud/reva/v2/pkg/storage"
	"github.com/owncloud/reva/v2/pkg/storagespace"
	"github.com/owncloud/reva/v2/pkg/upload"
)

// checksumSetter is implemented by upload sessions that can receive a checksum.
// tusAdapter satisfies this interface via its SetChecksum method.
type checksumSetter interface {
	SetChecksum(ctx context.Context, checksum string) error
}

func init() {
	registry.Register("tus", New)
}

type TusConfig struct {
	CorsEnabled          bool   `mapstructure:"cors_enabled"`
	CorsAllowOrigin      string `mapstructure:"cors_allow_origin"`
	CorsAllowCredentials bool   `mapstructure:"cors_allow_credentials"`
	CorsAllowMethods     string `mapstructure:"cors_allow_methods"`
	CorsAllowHeaders     string `mapstructure:"cors_allow_headers"`
	CorsMaxAge           string `mapstructure:"cors_max_age"`
	CorsExposeHeaders    string `mapstructure:"cors_expose_headers"`
}

type manager struct {
	conf      *TusConfig
	publisher events.Publisher
	log       *zerolog.Logger
}

func parseConfig(m map[string]interface{}) (*TusConfig, error) {
	c := &TusConfig{}
	if err := mapstructure.Decode(m, c); err != nil {
		err = errors.Wrap(err, "error decoding conf")
		return nil, err
	}
	return c, nil
}

// New returns a datatx manager implementation that relies on HTTP PUT/GET.
func New(m map[string]interface{}, publisher events.Publisher, log *zerolog.Logger) (datatx.DataTX, error) {
	c, err := parseConfig(m)
	if err != nil {
		return nil, err
	}

	l := log.With().Str("datatx", "tus").Logger()

	return &manager{
		conf:      c,
		publisher: publisher,
		log:       &l,
	}, nil
}

func (m *manager) Handler(coord upload.Coordinator, _ storage.FS) (http.Handler, error) {
	// A storage backend for tusd may consist of multiple different parts which
	// handle upload creation, locking, termination and so on. The composer is a
	// place where all those separated pieces are joined together.
	composer := tusd.NewStoreComposer()

	// the coordinator serves the tus protocol on behalf of every driver
	coord.UseIn(composer)

	config := tusd.Config{
		StoreComposer:         composer,
		NotifyCompleteUploads: true,
		Logger:                slog.New(tusdLogger{log: m.log}),
	}

	if m.conf.CorsEnabled {
		allowOrigin, err := regexp.Compile(m.conf.CorsAllowOrigin)
		if m.conf.CorsAllowOrigin != "" && err != nil {
			return nil, err
		}

		config.Cors = &tusd.CorsConfig{
			Disable:          false,
			AllowOrigin:      allowOrigin,
			AllowCredentials: m.conf.CorsAllowCredentials,
			AllowMethods:     m.conf.CorsAllowMethods,
			AllowHeaders:     m.conf.CorsAllowHeaders,
			MaxAge:           m.conf.CorsMaxAge,
			ExposeHeaders:    m.conf.CorsExposeHeaders,
		}
	}

	handler, err := tusd.NewUnroutedHandler(config)
	if err != nil {
		return nil, err
	}

	go func() {
		for {
			ev := <-handler.CompleteUploads
			// tus erases its info files, so read the session back for the event's properties
			ups, err := coord.ListUploadSessions(context.Background(), storage.UploadSessionFilter{ID: &ev.Upload.ID})
			if err != nil {
				appctx.GetLogger(context.Background()).Error().Err(err).Str("session", ev.Upload.ID).Msg("failed to list upload session")
				continue
			}
			if len(ups) < 1 {
				appctx.GetLogger(context.Background()).Error().Str("session", ev.Upload.ID).Msg("upload session not found")
				continue
			}
			up := ups[0]
			executant := up.Executant()
			ref := up.Reference()
			if m.publisher != nil {
				if err := datatx.EmitFileUploadedEvent(up.SpaceOwner(), &executant, &ref, m.publisher); err != nil {
					appctx.GetLogger(context.Background()).Error().Err(err).Msg("failed to publish FileUploaded event")
				}
			}
		}
	}()

	h := handler.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sublog := m.log.With().Str("uploadid", r.URL.Path).Logger()
		r = r.WithContext(appctx.WithLogger(r.Context(), &sublog))
		method := r.Method
		// https://github.com/tus/tus-resumable-upload-protocol/blob/master/protocol.md#x-http-method-override
		if r.Header.Get("X-HTTP-Method-Override") != "" {
			method = r.Header.Get("X-HTTP-Method-Override")
		}

		switch method {
		case "POST":
			metrics.UploadsActive.Add(1)
			defer func() {
				metrics.UploadsActive.Sub(1)
			}()
			// set etag, mtime and file id
			setHeaders(coord, w, r)
			handler.PostFile(w, r)
		case "HEAD":
			handler.HeadFile(w, r)
		case "PATCH":
			metrics.UploadsActive.Add(1)
			defer func() {
				metrics.UploadsActive.Sub(1)
			}()
			// A completed upload stays on disk until async postprocessing commits it.
			// Reject a stale offset immediately with 404 instead of letting tusd
			// answer 409 while cleanup is still pending. A PATCH at the final
			// offset is left to tusd, which answers 204 for a retried last chunk.
			if offset, err := strconv.ParseInt(r.Header.Get(net.HeaderUploadOffset), 10, 64); err == nil &&
				uploadCompleted(r.Context(), coord, path.Base(r.URL.Path), offset) {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			// Store Upload-Checksum into the session before tusd processes the chunk.
			// tusd v2 dropped built-in checksum support; we bridge the gap so that
			// FinishUpload can verify the checksum once all bytes have arrived.
			//
			// Only store for single-chunk uploads (offset == 0 and the chunk covers
			// the entire file). For multi-chunk TUS uploads each PATCH carries the
			// checksum of that chunk only, which is NOT the whole-file checksum that
			// FinishUpload verifies. Storing a per-chunk checksum would cause every
			// chunked upload to fail with 460 Checksum Mismatch.
			if cs := r.Header.Get(net.HeaderUploadChecksum); cs != "" && r.ContentLength > 0 {
				id := path.Base(r.URL.Path)
				if up, err := coord.GetUpload(r.Context(), id); err == nil {
					if info, err := up.GetInfo(r.Context()); err == nil {
						if checksum, ok := upload.WholeFileChecksum(cs, info.Offset, r.ContentLength, info.Size); ok {
							if setter, ok := up.(checksumSetter); ok {
								_ = setter.SetChecksum(r.Context(), checksum)
							}
						}
					}
				}
			}
			// set etag, mtime and file id
			setHeaders(coord, w, r)
			handler.PatchFile(w, r)
		case "DELETE":
			handler.DelFile(w, r)
		case "GET":
			metrics.DownloadsActive.Add(1)
			defer func() {
				metrics.DownloadsActive.Sub(1)
			}()
			// NOTE: this is breaking change - allthought it does not seem to be used
			// We can make a switch here depending on some header value if that is needed
			// download.GetOrHeadFile(w, r, fs, "")
			handler.GetFile(w, r)
		default:
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))

	return h, nil
}

// uploadCompleted reports whether all declared bytes have been received and
// the request resumes from a stale offset. The session is only removed after
// postprocessing commits, so its existence alone does not tell a client whether
// the upload is still resumable. tusd answers 204 for a PATCH at the final
// offset, keeping retried last chunks idempotent.
func uploadCompleted(ctx context.Context, coord upload.Coordinator, id string, offset int64) bool {
	up, err := coord.GetUpload(ctx, id)
	if err != nil {
		return false
	}
	info, err := up.GetInfo(ctx)
	return err == nil && !info.SizeIsDeferred && info.Offset == info.Size && offset != info.Size
}

func setHeaders(coord upload.Coordinator, w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := path.Base(r.URL.Path)
	upload, err := coord.GetUpload(ctx, id)
	if err != nil {
		appctx.GetLogger(ctx).Error().Err(err).Msg("could not get upload from storage")
		return
	}
	info, err := upload.GetInfo(ctx)
	if err != nil {
		appctx.GetLogger(ctx).Error().Err(err).Msg("could not get upload info for upload")
		return
	}
	expires := info.MetaData["expires"]
	if expires != "" {
		w.Header().Set(net.HeaderTusUploadExpires, expires)
	}
	// the node id is only valid once the upload commits; skip the header for new files
	if info.Storage["NodeExists"] != "true" {
		return
	}
	resourceid := &provider.ResourceId{
		StorageId: info.MetaData["providerID"],
		SpaceId:   info.Storage["SpaceRoot"],
		OpaqueId:  info.Storage["NodeId"],
	}
	w.Header().Set(net.HeaderOCFileID, storagespace.FormatResourceID(resourceid))
}

// tusdLogger is a logger implementation (slog) for tusd that uses zerolog.
type tusdLogger struct {
	log *zerolog.Logger
}

// Handle handles the record
func (l tusdLogger) Handle(_ context.Context, r slog.Record) error {
	switch r.Level {
	case slog.LevelDebug:
		l.log.Debug().Msg(r.Message)
	case slog.LevelInfo:
		l.log.Info().Msg(r.Message)
	case slog.LevelWarn:
		l.log.Warn().Msg(r.Message)
	case slog.LevelError:
		l.log.Error().Msg(r.Message)
	}
	return nil
}

// Enabled returns true
func (l tusdLogger) Enabled(_ context.Context, _ slog.Level) bool { return true }

// WithAttrs creates a new logger with the given attributes
func (l tusdLogger) WithAttrs(attr []slog.Attr) slog.Handler {
	fields := make(map[string]interface{}, len(attr))
	for _, a := range attr {
		fields[a.Key] = a.Value
	}
	c := l.log.With().Fields(fields).Logger()
	sLog := tusdLogger{log: &c}
	return sLog
}

// WithGroup is not implemented
func (l tusdLogger) WithGroup(name string) slog.Handler { return l }
