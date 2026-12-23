package parser

import (
	"errors"

	ociscfg "github.com/owncloud/ocis/v2/ocis-pkg/config"
	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
	"github.com/owncloud/ocis/v2/services/storage-system/pkg/config"
	"github.com/owncloud/ocis/v2/services/storage-system/pkg/config/defaults"

	"github.com/owncloud/ocis/v2/ocis-pkg/config/envdecode"
)

// ParseConfig loads configuration from known paths.
func ParseConfig(cfg *config.Config) error {
	if err := ParseOffline(cfg); err != nil {
		return err
	}
	return Validate(cfg)
}

// ParseOffline loads the configuration like ParseConfig, but it does not
// validate the secrets. An offline command, that reads only the root and the
// cache settings, uses it.
func ParseOffline(cfg *config.Config) error {
	err := ociscfg.BindSourcesToStructs(cfg.Service.Name, cfg)
	if err != nil {
		return err
	}

	defaults.EnsureDefaults(cfg)

	// load all env variables relevant to the config in the current context.
	if err := envdecode.Decode(cfg); err != nil {
		// no environment variable set for this config is an expected "error"
		if !errors.Is(err, envdecode.ErrNoTargetFieldsAreSet) {
			return err
		}
	}

	defaults.Sanitize(cfg)

	return nil
}

func Validate(cfg *config.Config) error {
	if cfg.TokenManager.JWTSecret == "" {
		return shared.MissingJWTTokenError(cfg.Service.Name)
	}

	if cfg.SystemUserAPIKey == "" {
		return shared.MissingSystemUserApiKeyError(cfg.Service.Name)
	}

	if cfg.SystemUserID == "" {
		return shared.MissingSystemUserID(cfg.Service.Name)
	}
	return nil
}
