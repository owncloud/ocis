package helpers

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	registryv1beta1 "github.com/cs3org/go-cs3apis/cs3/app/registry/v1beta1"
	gatewayv1beta1 "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	rpcv1beta1 "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	"github.com/owncloud/reva/v2/pkg/mime"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/ocis-pkg/registry"
	"github.com/owncloud/ocis/v2/ocis-pkg/version"
	"github.com/owncloud/ocis/v2/services/collaboration/pkg/config"
)

// RegisterOcisService will register this service.
// There are no explicit requirements for the context, and it will be passed
// without changes to the underlying RegisterService method.
func RegisterOcisService(ctx context.Context, cfg *config.Config, logger log.Logger) error {
	svc := registry.BuildGRPCService(cfg.GRPC.Namespace+"."+cfg.Service.Name+"."+cfg.App.Name, cfg.GRPC.Protocol, cfg.GRPC.Addr, version.GetString())
	return registry.RegisterService(ctx, logger, svc, cfg.Debug.Addr)
}

// registrationTimeout bounds a single registration attempt, so a hanging
// gateway connection can't block the re-registration loop forever
const registrationTimeout = 30 * time.Second

// RegisterAppProvider will register this service as app provider in REVA.
// The GatewayAPIClient is expected to be provided via `helpers.GetCS3apiClient`.
// The appUrls are expected to be provided via `helpers.GetAppURLs`
//
// Note that this method registers the service once. Use
// `KeepAppProviderRegistered` to keep the registration alive.
func RegisterAppProvider(
	ctx context.Context,
	cfg *config.Config,
	logger log.Logger,
	gws pool.Selectable[gatewayv1beta1.GatewayAPIClient],
	appUrls map[string]map[string]string,
) error {
	return addAppProvider(ctx, cfg, gws, appProviderMimeTypes(cfg, logger, appUrls))
}

// KeepAppProviderRegistered registers this service as app provider in REVA
// and keeps it registered: every `cfg.CS3Api.AppRegistrationInterval` it
// checks that the app registry still lists it for all its mime types and, if
// not, for example because the app registry restarted and lost its in-memory
// state, registers it again.
//
// The service is registered unconditionally until the first registration
// succeeds, so configuration changes are applied on startup. Afterwards, an
// unchanged registration isn't sent again, because re-adding a provider
// reorders providers with the same priority in the app registry. For the same
// reason, failed checks and mime types taken over by another provider with the
// same name are logged instead of registering again.
//
// Failed attempts are logged and retried on the next tick. The method blocks
// until the context is done. A non-positive interval registers only once, use
// `RegisterAppProvider` instead to handle the error.
func KeepAppProviderRegistered(
	ctx context.Context,
	cfg *config.Config,
	logger log.Logger,
	gws pool.Selectable[gatewayv1beta1.GatewayAPIClient],
	appUrls map[string]map[string]string,
) {
	mimeTypes := appProviderMimeTypes(cfg, logger, appUrls)
	logger.Debug().
		Str("AppName", cfg.App.Name).
		Strs("Mimetypes", mimeTypes).
		Msg("Registering mimetypes in the app provider")

	interval := cfg.CS3Api.AppRegistrationInterval
	if interval <= 0 {
		if err := addAppProvider(ctx, cfg, gws, mimeTypes); err != nil {
			logger.Error().Err(err).Msg("Failed to register app provider")
		}
		return
	}

	registered := false
	ensureRegistered := func() {
		attemptCtx, cancel := context.WithTimeout(ctx, registrationTimeout)
		defer cancel()

		if registered {
			state, err := appProviderRegistrationState(attemptCtx, cfg, gws, mimeTypes)
			switch {
			case err != nil:
				logger.Warn().Err(err).Dur("RetryIn", interval).Msg("Failed to check the app provider registration")
				return
			case state.conflictingAddress != "":
				logger.Warn().
					Str("AppName", cfg.App.Name).
					Str("Address", appProviderAddress(cfg)).
					Str("ConflictingAddress", state.conflictingAddress).
					Msg("Another app provider with the same name is registered, not registering again. App names must be unique")
				return
			case state.registered:
				return
			}
		}

		if err := addAppProvider(attemptCtx, cfg, gws, mimeTypes); err != nil {
			logger.Warn().Err(err).Dur("RetryIn", interval).Msg("Failed to register app provider")
			return
		}
		registered = true
		logger.Info().Str("AppName", cfg.App.Name).Msg("Registered app provider")
	}

	ensureRegistered()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ensureRegistered()
		}
	}
}

func appProviderAddress(cfg *config.Config) string {
	return cfg.GRPC.Namespace + "." + cfg.Service.Name + "." + cfg.App.Name
}

// appProviderMimeTypes returns the mime types to register for the given app urls
func appProviderMimeTypes(cfg *config.Config, logger log.Logger, appUrls map[string]map[string]string) []string {
	mimeTypesMap := make(map[string]bool)
	for _, extensions := range appUrls {
		for ext := range extensions {
			if slices.Contains(cfg.Wopi.DisabledExtensions, strings.TrimPrefix(ext, ".")) {
				logger.Debug().Str("AppName", cfg.App.Name).Str("Extension", ext).Msg("Skipping disabled extension")
				continue
			}

			m := mime.Detect(false, ext)
			// skip the default
			if m == "application/octet-stream" {
				continue
			}
			mimeTypesMap[m] = true
		}
	}

	mimeTypes := make([]string, 0, len(mimeTypesMap))
	for m := range mimeTypesMap {
		mimeTypes = append(mimeTypes, m)
	}
	return mimeTypes
}

type registrationState struct {
	// registered is true if the app registry lists this service for all its mime types
	registered bool
	// conflictingAddress is the address of another app provider with the same
	// name that is listed instead of this service for one of its mime types
	conflictingAddress string
}

// appProviderRegistrationState checks how the app registry lists this service.
// It uses ListSupportedMimeTypes because, unlike ListAppProviders, it doesn't
// require a user token.
func appProviderRegistrationState(
	ctx context.Context,
	cfg *config.Config,
	gws pool.Selectable[gatewayv1beta1.GatewayAPIClient],
	mimeTypes []string,
) (registrationState, error) {
	gwc, err := gws.Next()
	if err != nil {
		return registrationState{}, err
	}
	resp, err := gwc.ListSupportedMimeTypes(ctx, &registryv1beta1.ListSupportedMimeTypesRequest{})
	if err != nil {
		return registrationState{}, err
	}
	if resp.GetStatus().GetCode() != rpcv1beta1.Code_CODE_OK {
		return registrationState{}, fmt.Errorf("ListSupportedMimeTypes failed with status code %s", resp.GetStatus().GetCode())
	}

	wanted := make(map[string]bool, len(mimeTypes))
	for _, m := range mimeTypes {
		wanted[m] = true
	}

	address := appProviderAddress(cfg)
	state := registrationState{}
	listed := make(map[string]bool, len(mimeTypes))
	for _, mt := range resp.GetMimeTypes() {
		if !wanted[mt.GetMimeType()] {
			continue
		}
		for _, p := range mt.GetAppProviders() {
			switch {
			case p.GetAddress() == address:
				listed[mt.GetMimeType()] = true
			case p.GetName() == cfg.App.Name:
				// the app registry identifies the providers of a mime type by name,
				// so registering again would evict the other provider
				state.conflictingAddress = p.GetAddress()
			}
		}
	}
	state.registered = len(listed) == len(wanted)
	return state, nil
}

func addAppProvider(
	ctx context.Context,
	cfg *config.Config,
	gws pool.Selectable[gatewayv1beta1.GatewayAPIClient],
	mimeTypes []string,
) error {
	// TODO: an added app provider shouldn't last forever. Instead the registry should use a TTL
	// and delete providers that didn't register again. If an app provider dies or get's disconnected,
	// the users will be no longer available to choose to open a file with it (currently, opening a file just fails)
	req := &registryv1beta1.AddAppProviderRequest{
		Provider: &registryv1beta1.ProviderInfo{
			Name:        cfg.App.Name,
			Description: cfg.App.Description,
			Icon:        cfg.App.Icon,
			Address:     appProviderAddress(cfg),
			MimeTypes:   mimeTypes,
			ProductName: cfg.App.Product,
		},
	}
	gwc, err := gws.Next()
	if err != nil {
		return err
	}
	resp, err := gwc.AddAppProvider(ctx, req)
	if err != nil {
		return fmt.Errorf("AddAppProvider failed: %w", err)
	}

	if resp.GetStatus().GetCode() != rpcv1beta1.Code_CODE_OK {
		return fmt.Errorf("AddAppProvider failed with status code %s", resp.GetStatus().GetCode())
	}

	return nil
}
