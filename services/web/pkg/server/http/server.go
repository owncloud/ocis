package http

import (
	"fmt"
	"io/fs"
	stdhttp "net/http"
	"path"
	"slices"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"
	"go-micro.dev/v4"

	"github.com/owncloud/ocis/v2/ocis-pkg/cors"
	"github.com/owncloud/ocis/v2/ocis-pkg/middleware"
	"github.com/owncloud/ocis/v2/ocis-pkg/registry"
	"github.com/owncloud/ocis/v2/ocis-pkg/service/http"
	"github.com/owncloud/ocis/v2/ocis-pkg/version"
	"github.com/owncloud/ocis/v2/ocis-pkg/x/io/fsx"
	"github.com/owncloud/ocis/v2/services/web"
	"github.com/owncloud/ocis/v2/services/web/pkg/apps"
	"github.com/owncloud/ocis/v2/services/web/pkg/config"
	"github.com/owncloud/ocis/v2/services/web/pkg/extensions"
	svc "github.com/owncloud/ocis/v2/services/web/pkg/service/v0"
)

var (
	// _customAppsEndpoint path is used to make app artifacts available by the web service.
	_customAppsEndpoint = "/assets/apps"
)

// Server initializes the http service and server.
func Server(opts ...Option) (http.Service, error) {
	options := newOptions(opts...)

	service, err := http.NewService(
		http.TLSConfig(options.Config.HTTP.TLS),
		http.Logger(options.Logger),
		http.Namespace(options.Namespace),
		http.Name(options.Config.Service.Name),
		http.Version(version.GetString()),
		http.Address(options.Config.HTTP.Addr),
		http.Context(options.Context),
		http.Flags(options.Flags...),
		http.TraceProvider(options.TraceProvider),
	)
	if err != nil {
		options.Logger.Error().
			Err(err).
			Msg("Error initializing http service")
		return http.Service{}, fmt.Errorf("could not initialize http service: %w", err)
	}

	gatewaySelector, err := pool.GatewaySelector(
		options.Config.GatewayAddress,
		pool.WithRegistry(registry.GetRegistry()),
		pool.WithTracerProvider(options.TraceProvider),
	)
	if err != nil {
		return http.Service{}, err
	}

	appsFS := fsx.NewFallbackFS(
		fsx.NewReadOnlyFs(fsx.NewBasePathFs(fsx.NewOsFs(), options.Config.Asset.AppsPath)),
		fsx.NewBasePathFs(fsx.FromIOFS(web.Assets), "assets/apps"),
	)
	// the list of applications is built dynamically and refreshed whenever the apps folder changes
	appRegistry := apps.NewRegistry(
		options.Logger,
		options.Config.Asset.AppsPath,
		options.Config.Apps,
		path.Join(options.Config.HTTP.Root, _customAppsEndpoint),
		appsFS.Secondary().IOFS(), appsFS.Primary().IOFS(),
	)

	coreFS := fsx.NewFallbackFS(
		fsx.NewBasePathFs(fsx.NewOsFs(), options.Config.Asset.CorePath),
		fsx.NewBasePathFs(fsx.FromIOFS(web.Assets), "assets/core"),
	)
	themeFS := fsx.NewFallbackFS(
		fsx.NewBasePathFs(fsx.NewOsFs(), options.Config.Asset.ThemesPath),
		fsx.NewBasePathFs(fsx.FromIOFS(web.Assets), "assets/themes"),
	)
	// oCis is Apache licensed, and the ownCloud branding is AGPLv3.
	// we are not allowed to have the ownCloud branding as part of the oCIS repository,
	// as workaround we layer the embedded core fs on top of the theme fs to provide the ownCloud branding.
	// each asset that is part of the embedded core fs (coreFS secondary fs)
	// is downloaded at build time from the ownCloud web repository,
	// web is licensed under AGPLv3 too, and is allowed to contain the ownCloud branding.
	// themeFS = themeFS.Primary (rw) < themeFS.Secondary (ro) < coreFS.Secondary (ro)
	themeFS = fsx.NewFallbackFS(
		themeFS,
		fsx.NewBasePathFs(coreFS.Secondary(), "themes"),
	)

	installer := extensions.NewInstaller(options.Config.Asset.AppsPath, reservedAppIDs(options.Config))
	if options.Config.Extensions.InstallEnabled {
		if err := installer.Cleanup(staleExtensionFolderAge); err != nil {
			options.Logger.Warn().Err(err).Msg("failed to remove leftovers of interrupted extension installs")
		}
	}

	handle, err := svc.NewService(
		svc.Logger(options.Logger),
		svc.CoreFS(coreFS.IOFS()),
		svc.AppFS(appsFS.IOFS()),
		svc.ThemeFS(themeFS),
		svc.AppsHTTPEndpoint(_customAppsEndpoint),
		svc.Config(options.Config),
		svc.GatewaySelector(gatewaySelector),
		svc.AppRegistry(appRegistry),
		svc.Extensions(extensions.NewHandler(extensions.HandlerOptions{
			Logger:          options.Logger,
			Config:          options.Config.Extensions,
			Installer:       installer,
			Marketplace:     extensions.NewMarketplace(marketplaceRepositories(options.Config), &stdhttp.Client{}, version.Parsed()),
			GatewaySelector: gatewaySelector,
			Invalidate:      appRegistry.Invalidate,
		})),
		svc.Middleware(
			middleware.GetOtelhttpMiddleware(options.Config.Service.Name, options.TraceProvider),
			chimiddleware.RealIP,
			chimiddleware.RequestID,
			chimiddleware.Compress(5),
			middleware.NoCache,
			middleware.Version(
				options.Config.Service.Name,
				version.GetString(),
			),
			middleware.Logger(
				options.Logger,
			),
			middleware.Cors(
				cors.Logger(options.Logger),
				cors.AllowedOrigins(options.Config.HTTP.CORS.AllowedOrigins),
				cors.AllowedMethods(options.Config.HTTP.CORS.AllowedMethods),
				cors.AllowedHeaders(options.Config.HTTP.CORS.AllowedHeaders),
				cors.AllowCredentials(options.Config.HTTP.CORS.AllowCredentials),
			),
		),
		svc.TraceProvider(options.TraceProvider),
	)

	if err != nil {
		return http.Service{}, err
	}

	{
		handle = svc.NewInstrument(handle, options.Metrics)
		handle = svc.NewLogging(handle, options.Logger)
	}

	if err := micro.RegisterHandler(service.Server(), handle); err != nil {
		return http.Service{}, err
	}

	return service, nil
}

// staleExtensionFolderAge is the age after which temporary extension folders are removed,
// younger ones may belong to an install running on another replica.
const staleExtensionFolderAge = time.Hour

// reservedAppIDs returns a function reporting ids that can't be installed or uninstalled:
// the embedded apps and the core apps of web.
func reservedAppIDs(cfg *config.Config) func(id string) bool {
	reserved := slices.Clone(cfg.Web.Config.Apps)
	if entries, err := fs.ReadDir(web.Assets, "assets/apps"); err == nil {
		for _, entry := range entries {
			reserved = append(reserved, entry.Name())
		}
	}
	for _, app := range cfg.Web.Config.ExternalApps {
		reserved = append(reserved, app.ID)
	}

	return func(id string) bool {
		return slices.Contains(reserved, id)
	}
}

// marketplaceRepositories returns the marketplace indexes of the app-store app,
// the configuration of the app-store external app entry wins as that is what the frontend uses.
func marketplaceRepositories(cfg *config.Config) []string {
	appsConfig := map[string]config.App{}
	for id, app := range cfg.Apps {
		appsConfig[id] = app
	}
	for _, app := range cfg.Web.Config.ExternalApps {
		if app.ID == "app-store" && app.Config["repositories"] != nil {
			appsConfig["app-store"] = config.App{Config: app.Config}
		}
	}
	return extensions.RepositoriesFromConfig(appsConfig)
}
