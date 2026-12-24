package parser

import (
	"errors"
	"fmt"
	"net"

	ociscfg "github.com/owncloud/ocis/v2/ocis-pkg/config"
	"github.com/owncloud/ocis/v2/services/nats/pkg/config"
	"github.com/owncloud/ocis/v2/services/nats/pkg/config/defaults"

	"github.com/owncloud/ocis/v2/ocis-pkg/config/envdecode"
)

// ParseConfig loads configuration from known paths.
func ParseConfig(cfg *config.Config) error {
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

	return Validate(cfg)
}

// Validate checks the authentication settings of the NATS server.
//
//   - The username and the password must be set together. The NATS server
//     ignores a password without a username, and then accepts all clients.
//   - The server must not accept clients without authentication on an
//     address that other hosts can reach, unless NATS_ALLOW_NO_AUTH is true.
//     OCIS_INSECURE has no effect here: many deployments set it only to accept
//     self-signed certificates.
func Validate(cfg *config.Config) error {
	hasUsername := cfg.Nats.AuthUsername != ""
	hasPassword := cfg.Nats.AuthPassword != ""
	if hasUsername != hasPassword {
		return errors.New("the NATS server needs both a username and a password: " +
			"set OCIS_NATS_AUTH_USERNAME and OCIS_NATS_AUTH_PASSWORD together, or set neither")
	}

	if !hasUsername && !cfg.Nats.AllowNoAuth && !IsLoopbackHost(cfg.Nats.Host) {
		return fmt.Errorf("the NATS server listens on %q without authentication: "+
			"run 'ocis init --diff' to add the nats_auth section to the ocis.yaml file, "+
			"or set OCIS_NATS_AUTH_USERNAME and OCIS_NATS_AUTH_PASSWORD, "+
			"or set NATS_NATS_HOST to a loopback address, "+
			"or set NATS_ALLOW_NO_AUTH=true to start without authentication (only for tests)", cfg.Nats.Host)
	}

	return nil
}

// IsLoopbackHost returns true when host is a loopback IP address or "localhost".
// An empty host makes the NATS server listen on all interfaces, so the function
// returns false for it. It also returns false for all other host names, because
// a host name can resolve to an address that other hosts can reach.
func IsLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}
