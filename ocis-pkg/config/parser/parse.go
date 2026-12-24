package parser

import (
	"errors"
	"os"
	"slices"

	"github.com/owncloud/ocis/v2/ocis-pkg/config"
	"github.com/owncloud/ocis/v2/ocis-pkg/config/envdecode"
	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
	"github.com/owncloud/ocis/v2/ocis-pkg/structs"
)

// ParseConfig loads the ocis configuration and
// copies applicable parts into the commons part, from
// where the services can copy it into their own config
func ParseConfig(cfg *config.Config, skipValidate bool) error {
	err := config.BindSourcesToStructs("ocis", cfg)
	if err != nil {
		return err
	}

	EnsureDefaults(cfg)

	// The NATS clients in cfg read OCIS_NATS_AUTH_* during envdecode.Decode, so
	// the variables must be set before it. The runtime connects to NATS with cfg.
	if err := ExportNatsAuth(cfg); err != nil {
		return err
	}

	// load all env variables relevant to the config in the current context.
	if err := envdecode.Decode(cfg); err != nil {
		// no environment variable set for this config is an expected "error"
		if !errors.Is(err, envdecode.ErrNoTargetFieldsAreSet) {
			return err
		}
	}

	EnsureCommons(cfg)

	if skipValidate {
		return nil
	}

	return Validate(cfg)
}

// EnsureDefaults ensures that all pointers in the
// oCIS config (not the services configs) are initialized
func EnsureDefaults(cfg *config.Config) {
	if cfg.Tracing == nil {
		cfg.Tracing = &shared.Tracing{}
	}
	if cfg.Log == nil {
		cfg.Log = &shared.Log{}
	}
	if cfg.TokenManager == nil {
		cfg.TokenManager = &shared.TokenManager{}
	}
	if cfg.Cache == nil {
		cfg.Cache = &shared.Cache{}
	}
	if cfg.GRPCClientTLS == nil {
		cfg.GRPCClientTLS = &shared.GRPCClientTLS{}
	}
	if cfg.GRPCClientOptions == nil {
		cfg.GRPCClientOptions = &shared.GRPCClientOptions{}
	}
	if cfg.GRPCServiceTLS == nil {
		cfg.GRPCServiceTLS = &shared.GRPCServiceTLS{}
	}
	if cfg.Reva == nil {
		cfg.Reva = &shared.Reva{}
	}
}

// EnsureCommons copies applicable parts of the oCIS config into the commons part
func EnsureCommons(cfg *config.Config) {
	// ensure the commons part is initialized
	if cfg.Commons == nil {
		cfg.Commons = &shared.Commons{}
	}

	cfg.Commons.Log = structs.CopyOrZeroValue(cfg.Log)
	cfg.Commons.Tracing = structs.CopyOrZeroValue(cfg.Tracing)
	cfg.Commons.Cache = structs.CopyOrZeroValue(cfg.Cache)

	if cfg.GRPCClientTLS != nil {
		cfg.Commons.GRPCClientTLS = cfg.GRPCClientTLS
	}

	if cfg.GRPCClientOptions != nil {
		cfg.Commons.GRPCClientOptions = cfg.GRPCClientOptions
	}

	if cfg.GRPCServiceTLS != nil {
		cfg.Commons.GRPCServiceTLS = cfg.GRPCServiceTLS
	}

	cfg.Commons.HTTPServiceTLS = cfg.HTTPServiceTLS

	cfg.Commons.TokenManager = structs.CopyOrZeroValue(cfg.TokenManager)

	// copy machine auth api key to the commons part if set
	if cfg.MachineAuthAPIKey != "" {
		cfg.Commons.MachineAuthAPIKey = cfg.MachineAuthAPIKey
	}

	if cfg.SystemUserAPIKey != "" {
		cfg.Commons.SystemUserAPIKey = cfg.SystemUserAPIKey
	}

	// copy transfer secret to the commons part if set
	if cfg.TransferSecret != "" {
		cfg.Commons.TransferSecret = cfg.TransferSecret
	}

	// copy metadata user id to the commons part if set
	if cfg.SystemUserID != "" {
		cfg.Commons.SystemUserID = cfg.SystemUserID
	}

	// copy admin user id to the commons part if set
	if cfg.AdminUserID != "" {
		cfg.Commons.AdminUserID = cfg.AdminUserID
	}

	if cfg.OcisURL != "" {
		cfg.Commons.OcisURL = cfg.OcisURL
	}

	cfg.Commons.Reva = structs.CopyOrZeroValue(cfg.Reva)
}

// Validate checks that all required configs are set. If a required config value
// is missing an error will be returned.
func Validate(cfg *config.Config) error {
	if cfg.TokenManager.JWTSecret == "" {
		return shared.MissingJWTTokenError("ocis")
	}

	if cfg.TransferSecret == "" {
		return shared.MissingRevaTransferSecretError("ocis")
	}

	if cfg.MachineAuthAPIKey == "" {
		return shared.MissingMachineAuthApiKeyError("ocis")
	}

	if cfg.SystemUserID == "" {
		return shared.MissingSystemUserID("ocis")
	}

	if cfg.NatsAuth != nil && (cfg.NatsAuth.Username == "") != (cfg.NatsAuth.Password == "") {
		return errors.New("the nats_auth section of the ocis.yaml file needs both a username and a password")
	}

	return nil
}

// ExportNatsAuth sets OCIS_NATS_AUTH_USERNAME and OCIS_NATS_AUTH_PASSWORD from the
// nats_auth section of the ocis.yaml file.
//
// The nats service and all NATS clients read these variables. The service registry
// reads only environment variables, so the values must be in the environment.
// ParseConfig calls this function before it reads the environment variables.
//
// It does nothing when one of the two variables already has a value. Then the
// variables of the operator take precedence over the ocis.yaml file.
//
// It also does nothing when the runtime does not start the nats service. Then
// oCIS uses an external NATS server, which does not know these credentials.
//
// It also exports a section with only one value, and it returns no error for it.
// A service command ignores the error of ParseConfig, so an error here leaves a
// half-parsed config. With one value, the nats service refuses to start, and
// Validate reports the error for the full server.
func ExportNatsAuth(cfg *config.Config) error {
	if cfg.NatsAuth == nil || !runsNats(cfg) {
		return nil
	}
	if os.Getenv(envdecode.SharedAuthUsernameEnv) != "" || os.Getenv(envdecode.SharedAuthPasswordEnv) != "" {
		return nil
	}
	if cfg.NatsAuth.Username != "" {
		if err := os.Setenv(envdecode.SharedAuthUsernameEnv, cfg.NatsAuth.Username); err != nil {
			return err
		}
	}
	if cfg.NatsAuth.Password != "" {
		return os.Setenv(envdecode.SharedAuthPasswordEnv, cfg.NatsAuth.Password)
	}
	return nil
}

// runsNats returns false when the runtime settings exclude the nats service. It
// uses the rules of generateRunSet in ocis/pkg/runtime/service/service.go. It
// decodes the variables into a copy, because ParseConfig calls ExportNatsAuth
// before it decodes the variables into cfg.
func runsNats(cfg *config.Config) bool {
	rt := cfg.Runtime
	if err := envdecode.Decode(&rt); err != nil && !errors.Is(err, envdecode.ErrNoTargetFieldsAreSet) {
		return true // ParseConfig returns this error later
	}
	name := "nats"
	if cfg.Nats != nil && cfg.Nats.Service.Name != "" {
		name = cfg.Nats.Service.Name
	}
	if rt.Services != nil {
		return slices.Contains(rt.Services, name)
	}
	return !slices.Contains(rt.Disabled, name)
}
