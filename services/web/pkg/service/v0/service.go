package svc

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	"github.com/go-chi/chi/v5"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"

	"github.com/owncloud/ocis/v2/ocis-pkg/account"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/ocis-pkg/middleware"
	"github.com/owncloud/ocis/v2/ocis-pkg/x/io/fsx"
	"github.com/owncloud/ocis/v2/services/web/pkg/apps"
	"github.com/owncloud/ocis/v2/services/web/pkg/assets"
	"github.com/owncloud/ocis/v2/services/web/pkg/config"
	"github.com/owncloud/ocis/v2/services/web/pkg/theme"
)

// ErrConfigInvalid is returned when the config parse is invalid.
var ErrConfigInvalid = `Invalid or missing config`

// Service defines the service handlers.
type Service interface {
	ServeHTTP(w http.ResponseWriter, r *http.Request)
	Config(w http.ResponseWriter, r *http.Request)
}

// NewService returns a service implementation for Service.
func NewService(opts ...Option) (Service, error) {
	options := newOptions(opts...)

	m := chi.NewMux()
	m.Use(options.Middleware...)

	svc := Web{
		logger:          options.Logger,
		config:          options.Config,
		mux:             m,
		coreFS:          options.CoreFS,
		themeFS:         options.ThemeFS,
		gatewaySelector: options.GatewaySelector,
		appRegistry:     options.AppRegistry,
	}

	themeService, err := theme.NewService(
		theme.ServiceOptions{}.
			WithThemeFS(options.ThemeFS).
			WithGatewaySelector(options.GatewaySelector),
	)
	if err != nil {
		return svc, err
	}

	m.Route(options.Config.HTTP.Root, func(r chi.Router) {
		r.Get("/config.json", svc.Config)
		r.Route("/branding/logo", func(r chi.Router) {
			r.Use(middleware.ExtractAccountUUID(
				account.Logger(options.Logger),
				account.JWTSecret(options.Config.TokenManager.JWTSecret),
			))
			r.Post("/", themeService.LogoUpload)
			r.Delete("/", themeService.LogoReset)
		})
		if options.Extensions != nil {
			r.Route("/web/extensions", func(r chi.Router) {
				r.Use(middleware.ExtractAccountUUID(
					account.Logger(options.Logger),
					account.JWTSecret(options.Config.TokenManager.JWTSecret),
				))
				options.Extensions.Routes(r)
			})
		}
		r.Route("/themes", func(r chi.Router) {
			r.Get("/{id}/theme.json", themeService.Get)
			r.Mount("/", svc.Static(
				options.ThemeFS.IOFS(),
				path.Join(svc.config.HTTP.Root, "/themes"),
				options.Config.HTTP.CacheTTL,
			))
		})
		r.Mount(options.AppsHTTPEndpoint, svc.Apps(
			options.AppFS,
			path.Join(svc.config.HTTP.Root, options.AppsHTTPEndpoint),
			options.Config.HTTP.CacheTTL,
		))
		r.Mount("/", svc.Static(
			svc.coreFS,
			svc.config.HTTP.Root,
			options.Config.HTTP.CacheTTL,
		))
	})
	_ = chi.Walk(m, func(method string, route string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		options.Logger.Debug().Str("method", method).Str("route", route).Int("middlewares", len(middlewares)).Msg("serving endpoint")
		return nil
	})

	return svc, nil
}

// Web defines the handlers for the web service.
type Web struct {
	logger          log.Logger
	config          *config.Config
	mux             *chi.Mux
	coreFS          fs.FS
	themeFS         *fsx.FallbackFS
	gatewaySelector pool.Selectable[gateway.GatewayAPIClient]
	appRegistry     ExternalAppProvider
}

// ExternalAppProvider provides the dynamically discovered external apps.
type ExternalAppProvider interface {
	ExternalApps() []config.ExternalApp
}

// ServeHTTP implements the Service interface.
func (p Web) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mux.ServeHTTP(w, r)
}

func (p Web) getPayload() (payload []byte, err error) {
	// render dynamically using config, work on a copy to not mutate the shared config
	webConfig := p.config.Web.Config

	// build theme url
	if themeServer, err := url.Parse(p.config.Web.ThemeServer); err == nil {
		webConfig.Theme = themeServer.String() + p.config.Web.ThemePath
	} else {
		webConfig.Theme = p.config.Web.ThemePath
	}

	// make apps render as empty array if it is empty
	// TODO remove once https://github.com/golang/go/issues/27589 is fixed
	if len(webConfig.Apps) == 0 {
		webConfig.Apps = make([]string, 0)
	}

	// expose the extension installation flags, local installation requires installation to be enabled
	webConfig.Options.Extensions = &config.ExtensionsOptions{
		InstallEnabled:      p.config.Extensions.InstallEnabled,
		LocalInstallEnabled: p.config.Extensions.InstallEnabled && p.config.Extensions.LocalInstallEnabled,
	}

	// append the dynamically discovered apps to the statically configured ones
	if p.appRegistry != nil {
		externalApps := make([]config.ExternalApp, 0, len(webConfig.ExternalApps))
		externalApps = append(externalApps, webConfig.ExternalApps...)
		webConfig.ExternalApps = append(externalApps, p.appRegistry.ExternalApps()...)
	}

	return json.Marshal(webConfig)
}

// Config implements the Service interface.
func (p Web) Config(w http.ResponseWriter, _ *http.Request) {
	payload, err := p.getPayload()
	if err != nil {
		http.Error(w, ErrConfigInvalid, http.StatusUnprocessableEntity)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	// the app list changes when extensions get installed, never cache it.
	// keep a stricter header if a middleware already set one.
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(payload); err != nil {
		p.logger.Error().Err(err).Msg("could not write config response")
	}
}

// Static simply serves all static files.
func (p Web) Static(f fs.FS, root string, ttl int) http.HandlerFunc {
	rootWithSlash := root

	if !strings.HasSuffix(rootWithSlash, "/") {
		rootWithSlash = rootWithSlash + "/"
	}

	static := http.StripPrefix(
		rootWithSlash,
		assets.FileServer(f),
	)

	lastModified := time.Now().UTC().Format(http.TimeFormat)
	expires := time.Now().Add(time.Second * time.Duration(ttl)).UTC().Format(http.TimeFormat)

	return func(w http.ResponseWriter, r *http.Request) {
		if rootWithSlash != "/" && r.URL.Path == p.config.HTTP.Root {
			http.Redirect(
				w,
				r,
				rootWithSlash,
				http.StatusMovedPermanently,
			)
			return
		}

		w.Header().Set("Cache-Control", "max-age="+strconv.Itoa(ttl))
		w.Header().Set("Expires", expires)
		w.Header().Set("Last-Modified", lastModified)
		w.Header().Set("SameSite", "Strict")

		static.ServeHTTP(w, r)
	}
}

// Apps serves the files of the external apps.
// Installing an extension replaces its files without a restart, so browsers have to revalidate them.
// Embedded apps and apps placed by the administrator are cached for ttl seconds like the other static assets.
func (p Web) Apps(f fs.FS, root string, ttl int) http.HandlerFunc {
	prefix := strings.TrimSuffix(root, "/") + "/"
	files := http.StripPrefix(prefix, assets.FileServer(f))

	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), prefix)
		// hide the staging folders of the installer and the marker of installed extensions
		if strings.HasPrefix(name, ".") || slices.ContainsFunc(strings.Split(name, "/"), func(s string) bool { return strings.EqualFold(s, apps.MarkerFile) }) {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Cache-Control", "max-age="+strconv.Itoa(ttl))
		if info, err := fs.Stat(f, name); err == nil && info.Mode().IsRegular() && !info.ModTime().IsZero() && installed(f, name) {
			// the files may also be replaced by an older version, a cached copy is only valid for the exact same file
			etag := fmt.Sprintf(`W/"%x-%x"`, info.Size(), info.ModTime().UnixNano())
			lastModified := info.ModTime().UTC().Format(http.TimeFormat)
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("ETag", etag)
			w.Header().Set("Last-Modified", lastModified)
			if notModified(r, etag, lastModified) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}

		files.ServeHTTP(w, r)
	}
}

// installed reports if the file belongs to an extension installed by the web service, only those change without a restart.
func installed(f fs.FS, name string) bool {
	top, _, _ := strings.Cut(name, "/")
	_, err := fs.Stat(f, path.Join(top, apps.MarkerFile))
	return err == nil
}

// notModified reports if the cached copy of the client is the file with the given validators.
func notModified(r *http.Request, etag, lastModified string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if match := r.Header.Get("If-None-Match"); match != "" {
		return slices.ContainsFunc(strings.Split(match, ","), func(s string) bool { return strings.TrimSpace(s) == etag })
	}
	return r.Header.Get("If-Modified-Since") == lastModified
}
