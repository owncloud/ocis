package svc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/ocis-pkg/x/io/fsx"
	"github.com/owncloud/ocis/v2/services/graph/mocks"
	"github.com/owncloud/ocis/v2/services/web/pkg/config"
)

type fakeRegistry struct{ apps []config.ExternalApp }

func (f *fakeRegistry) ExternalApps() []config.ExternalApp { return f.apps }

func newTestWeb(reg ExternalAppProvider) Web {
	cfg := &config.Config{}
	cfg.Web.Config.ExternalApps = []config.ExternalApp{{ID: "static", Path: "static.js"}}
	return Web{logger: log.NopLogger(), config: cfg, appRegistry: reg}
}

func getConfig(t *testing.T, w Web) (*httptest.ResponseRecorder, config.WebConfig) {
	t.Helper()
	rec := httptest.NewRecorder()
	w.Config(rec, httptest.NewRequest(http.MethodGet, "/config.json", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var payload config.WebConfig
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
	return rec, payload
}

func TestConfig_NoCacheHeader(t *testing.T) {
	rec, _ := getConfig(t, newTestWeb(&fakeRegistry{}))
	require.Contains(t, rec.Header().Get("Cache-Control"), "no-cache")
}

func TestConfig_ReflectsNewApp(t *testing.T) {
	reg := &fakeRegistry{apps: []config.ExternalApp{{ID: "foo", Path: "foo.js"}}}
	w := newTestWeb(reg)

	_, payload := getConfig(t, w)
	require.Len(t, payload.ExternalApps, 2)

	reg.apps = append(reg.apps, config.ExternalApp{ID: "bar", Path: "bar.js"})
	_, payload = getConfig(t, w)
	require.Len(t, payload.ExternalApps, 3)
	require.Equal(t, "static", payload.ExternalApps[0].ID)
	require.Equal(t, "bar", payload.ExternalApps[2].ID)

	// the shared config must not be mutated
	require.Len(t, w.config.Web.Config.ExternalApps, 1)
}

func TestPayload_LocalRequiresInstall(t *testing.T) {
	for _, tc := range []struct {
		install, local         bool
		wantInstall, wantLocal bool
	}{
		{false, false, false, false},
		{false, true, false, false},
		{true, false, true, false},
		{true, true, true, true},
	} {
		w := newTestWeb(nil)
		w.config.Extensions = config.Extensions{InstallEnabled: tc.install, LocalInstallEnabled: tc.local}
		_, payload := getConfig(t, w)
		require.NotNil(t, payload.Options.Extensions)
		require.Equal(t, tc.wantInstall, payload.Options.Extensions.InstallEnabled)
		require.Equal(t, tc.wantLocal, payload.Options.Extensions.LocalInstallEnabled)
	}
}

type fakeRoutes struct{ hits int }

func (f *fakeRoutes) Routes(r chi.Router) {
	r.Get("/", func(w http.ResponseWriter, _ *http.Request) { f.hits++; w.WriteHeader(http.StatusTeapot) })
}

func TestNewService_MountsExtensionRoutes(t *testing.T) {
	cfg := &config.Config{TokenManager: &config.TokenManager{JWTSecret: "secret"}}
	cfg.HTTP.Root = "/"
	routes := &fakeRoutes{}
	s, err := NewService(
		Logger(log.NopLogger()),
		Config(cfg),
		CoreFS(fstest.MapFS{}),
		AppFS(fstest.MapFS{}),
		ThemeFS(fsx.NewFallbackFS(fsx.NewMemMapFs(), fsx.NewMemMapFs())),
		GatewaySelector(mocks.NewSelectable[gateway.GatewayAPIClient](t)),
		AppsHTTPEndpoint("/assets/apps"),
		Extensions(routes),
	)
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/web/extensions", nil))
	require.Equal(t, http.StatusTeapot, rec.Code)
	require.Equal(t, 1, routes.hits)
}

func newServiceWithFS(t *testing.T, coreFS, appFS fstest.MapFS) Service {
	t.Helper()
	cfg := &config.Config{TokenManager: &config.TokenManager{JWTSecret: "secret"}}
	cfg.HTTP.Root = "/"
	cfg.HTTP.CacheTTL = 604800
	s, err := NewService(
		Logger(log.NopLogger()),
		Config(cfg),
		CoreFS(coreFS),
		AppFS(appFS),
		ThemeFS(fsx.NewFallbackFS(fsx.NewMemMapFs(), fsx.NewMemMapFs())),
		GatewaySelector(mocks.NewSelectable[gateway.GatewayAPIClient](t)),
		AppsHTTPEndpoint("/assets/apps"),
	)
	require.NoError(t, err)
	return s
}

func get(s http.Handler, p string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
	return rec
}

func TestApps_HidesDotfiles(t *testing.T) {
	s := newServiceWithFS(t, fstest.MapFS{}, fstest.MapFS{
		"draw-io/manifest.json":    &fstest.MapFile{Data: []byte(`{}`)},
		"draw-io/.installed.json":  &fstest.MapFile{Data: []byte(`{"installedBy":"admin-uuid"}`)},
		".tmp-foo-1/manifest.json": &fstest.MapFile{Data: []byte(`{}`)},
	})

	require.Equal(t, http.StatusOK, get(s, "/assets/apps/draw-io/manifest.json").Code)
	for _, p := range []string{"/assets/apps/draw-io/.installed.json", "/assets/apps/.tmp-foo-1/manifest.json"} {
		rec := get(s, p)
		require.Equal(t, http.StatusNotFound, rec.Code, p)
		require.NotContains(t, rec.Body.String(), "admin-uuid", p)
	}
}

func TestApps_ServesDotFoldersOfApps(t *testing.T) {
	s := newServiceWithFS(t, fstest.MapFS{}, fstest.MapFS{
		"draw-io/.vite/manifest.json":      &fstest.MapFile{Data: []byte(`{}`)},
		"draw-io/.Installed.JSON":          &fstest.MapFile{Data: []byte(`{}`)},
		".trash-foo-1/.vite/manifest.json": &fstest.MapFile{Data: []byte(`{}`)},
	})

	require.Equal(t, http.StatusOK, get(s, "/assets/apps/draw-io/.vite/manifest.json").Code)
	// case-insensitive filesystems serve the marker under any casing
	require.Equal(t, http.StatusNotFound, get(s, "/assets/apps/draw-io/.Installed.JSON").Code)
	require.Equal(t, http.StatusNotFound, get(s, "/assets/apps/.trash-foo-1/.vite/manifest.json").Code)
}

func TestCore_ServesDeepLinksToHiddenFolders(t *testing.T) {
	s := newServiceWithFS(t, fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte(`<html><head></head><body>web</body></html>`)},
	}, fstest.MapFS{})

	for _, p := range []string{"/files/spaces/personal/admin/Documents", "/files/spaces/personal/admin/.obsidian", "/files/spaces/personal/admin/.git/hooks"} {
		rec := get(s, p)
		require.Equal(t, http.StatusOK, rec.Code, p)
		require.Contains(t, rec.Body.String(), "web", p)
	}
}

func TestApps_RevalidatesFiles(t *testing.T) {
	installed := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	appFS := fstest.MapFS{
		"draw-io/.installed.json": &fstest.MapFile{Data: []byte(`{"id":"draw-io"}`)},
		"draw-io/js/chunk.js":     &fstest.MapFile{Data: []byte("v1"), ModTime: installed},
	}
	s := newServiceWithFS(t, fstest.MapFS{}, appFS)

	rec := get(s, "/assets/apps/draw-io/js/chunk.js")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
	require.Equal(t, installed.Format(http.TimeFormat), rec.Header().Get("Last-Modified"))

	revalidate := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/assets/apps/draw-io/js/chunk.js", nil)
		req.Header.Set("If-Modified-Since", installed.Format(http.TimeFormat))
		s.ServeHTTP(rec, req)
		return rec
	}
	require.Equal(t, http.StatusNotModified, revalidate().Code)

	// a reinstall writes the files again
	appFS["draw-io/js/chunk.js"] = &fstest.MapFile{Data: []byte("v2"), ModTime: installed.Add(time.Minute)}
	rec = revalidate()
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "v2", rec.Body.String())
}

func TestApps_CachesEmbeddedFiles(t *testing.T) {
	// embedded files have no modification time, they only change with a new binary
	s := newServiceWithFS(t, fstest.MapFS{}, fstest.MapFS{
		"embedded/js/app.js": &fstest.MapFile{Data: []byte("app")},
	})

	rec := get(s, "/assets/apps/embedded/js/app.js")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "max-age=604800", rec.Header().Get("Cache-Control"))
}

func TestApps_RevalidationEdgeCases(t *testing.T) {
	installed := time.Date(2026, 12, 15, 10, 0, 0, 500_000_000, time.UTC)
	appFS := fstest.MapFS{
		"draw-io/.installed.json": &fstest.MapFile{Data: []byte(`{"id":"draw-io"}`)},
		"draw-io/js/chunk.js":     &fstest.MapFile{Data: []byte("v1"), ModTime: installed},
	}
	s := newServiceWithFS(t, fstest.MapFS{}, appFS)
	// like the NoCache middleware of the web service
	withNoCache := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
		s.ServeHTTP(w, r)
	})
	do := func(method string, header map[string]string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/assets/apps/draw-io/js/chunk.js", nil)
		for k, v := range header {
			req.Header.Set(k, v)
		}
		withNoCache.ServeHTTP(rec, req)
		return rec
	}

	first := do(http.MethodGet, nil)
	etag := first.Header().Get("ETag")
	lastModified := first.Header().Get("Last-Modified")
	require.NotEmpty(t, etag)
	require.Equal(t, installed.Format(http.TimeFormat), lastModified)

	t.Run("304 keeps the validators of the file", func(t *testing.T) {
		rec := do(http.MethodGet, map[string]string{"If-None-Match": etag})
		require.Equal(t, http.StatusNotModified, rec.Code)
		require.Equal(t, lastModified, rec.Header().Get("Last-Modified"))
		require.Equal(t, etag, rec.Header().Get("ETag"))

		rec = do(http.MethodGet, map[string]string{"If-Modified-Since": lastModified})
		require.Equal(t, http.StatusNotModified, rec.Code)
		require.Equal(t, lastModified, rec.Header().Get("Last-Modified"))
	})

	t.Run("only GET and HEAD are revalidated", func(t *testing.T) {
		require.Equal(t, http.StatusNotModified, do(http.MethodHead, map[string]string{"If-None-Match": etag}).Code)
		require.NotEqual(t, http.StatusNotModified, do(http.MethodPost, map[string]string{"If-None-Match": etag}).Code)
	})

	t.Run("reinstall within the same second", func(t *testing.T) {
		appFS["draw-io/js/chunk.js"] = &fstest.MapFile{Data: []byte("v2"), ModTime: installed.Add(100 * time.Millisecond)}
		rec := do(http.MethodGet, map[string]string{"If-None-Match": etag, "If-Modified-Since": lastModified})
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "v2", rec.Body.String())
	})

	t.Run("files replaced with an older version", func(t *testing.T) {
		appFS["draw-io/js/chunk.js"] = &fstest.MapFile{Data: []byte("v0"), ModTime: installed.Add(-time.Hour)}
		rec := do(http.MethodGet, map[string]string{"If-Modified-Since": lastModified})
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "v0", rec.Body.String())
	})
}

func TestApps_CachesAppsNotInstalledByTheWebService(t *testing.T) {
	// apps placed by the administrator only change with a restart, like the other static assets
	s := newServiceWithFS(t, fstest.MapFS{}, fstest.MapFS{
		"custom/js/app.js": &fstest.MapFile{Data: []byte("app"), ModTime: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)},
	})

	rec := get(s, "/assets/apps/custom/js/app.js")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "max-age=604800", rec.Header().Get("Cache-Control"))
	require.Empty(t, rec.Header().Get("ETag"))
}
