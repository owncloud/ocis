package parser

import (
	"os"
	"testing"

	"github.com/owncloud/ocis/v2/services/nats/pkg/config"
	"github.com/owncloud/ocis/v2/services/nats/pkg/config/defaults"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name     string
		nats     config.Nats
		wantFail bool
	}{
		{name: "loopback without authentication", nats: config.Nats{Host: "127.0.0.1"}},
		{name: "localhost without authentication", nats: config.Nats{Host: "localhost"}},
		{name: "all interfaces without authentication", nats: config.Nats{Host: "0.0.0.0"}, wantFail: true},
		{name: "empty host without authentication", nats: config.Nats{Host: ""}, wantFail: true},
		{name: "host name without authentication", nats: config.Nats{Host: "ocis"}, wantFail: true},
		{name: "all interfaces without authentication and allow no auth", nats: config.Nats{Host: "0.0.0.0", AllowNoAuth: true}},
		{name: "all interfaces with authentication", nats: config.Nats{Host: "0.0.0.0", AuthUsername: "ocis", AuthPassword: "secret"}},
		{name: "loopback with authentication", nats: config.Nats{Host: "127.0.0.1", AuthUsername: "ocis", AuthPassword: "secret"}},
		{name: "password without username", nats: config.Nats{Host: "127.0.0.1", AuthPassword: "secret"}, wantFail: true},
		{name: "username without password", nats: config.Nats{Host: "127.0.0.1", AuthUsername: "ocis"}, wantFail: true},
		{name: "password without username and allow no auth", nats: config.Nats{Host: "0.0.0.0", AuthPassword: "secret", AllowNoAuth: true}, wantFail: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(&config.Config{Nats: tt.nats})
			if tt.wantFail && err == nil {
				t.Error("Validate returns no error, want an error")
			}
			if !tt.wantFail && err != nil {
				t.Errorf("Validate returns %v, want no error", err)
			}
		})
	}
}

func TestIsLoopbackHost(t *testing.T) {
	tests := map[string]bool{
		"127.0.0.1":     true,
		"127.0.0.2":     true,
		"::1":           true,
		"localhost":     true,
		"":              false,
		"0.0.0.0":       false,
		"::":            false,
		"10.0.0.1":      false,
		"ocis":          false,
		"ip6-localhost": false,
	}
	for host, want := range tests {
		if got := IsLoopbackHost(host); got != want {
			t.Errorf("IsLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

// TestParseConfigReadsOnlySharedAuth checks that the NATS server reads its credentials
// only from the sources that the NATS clients also read. Other sources make the server
// require credentials that no client sends.
func TestParseConfigReadsOnlySharedAuth(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		file     string
		wantUser string
		wantPass string
	}{
		{
			name:     "OCIS_NATS_AUTH_* sets the credentials",
			env:      map[string]string{"OCIS_NATS_AUTH_USERNAME": "ocis", "OCIS_NATS_AUTH_PASSWORD": "secret"},
			wantUser: "ocis",
			wantPass: "secret",
		},
		{name: "NATS_AUTH_* does not set the credentials", env: map[string]string{"NATS_AUTH_USERNAME": "ocis", "NATS_AUTH_PASSWORD": "secret"}},
		{name: "the nats.yaml file does not set the credentials", file: "nats:\n  auth_username: ocis\n  auth_password: secret\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("OCIS_CONFIG_DIR", dir)
			t.Setenv("NATS_NATS_HOST", "127.0.0.1")
			// an empty variable overwrites the nats.yaml file, so unset the variables.
			// t.Setenv restores them after the test.
			for _, k := range []string{"OCIS_NATS_AUTH_USERNAME", "OCIS_NATS_AUTH_PASSWORD", "NATS_AUTH_USERNAME", "NATS_AUTH_PASSWORD"} {
				t.Setenv(k, "")
				os.Unsetenv(k)
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if tt.file != "" {
				if err := os.WriteFile(dir+"/nats.yaml", []byte(tt.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg := defaults.DefaultConfig()
			if err := ParseConfig(cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.Nats.AuthUsername != tt.wantUser || cfg.Nats.AuthPassword != tt.wantPass {
				t.Errorf("the NATS server uses %q / %q, want %q / %q", cfg.Nats.AuthUsername, cfg.Nats.AuthPassword, tt.wantUser, tt.wantPass)
			}
		})
	}
}

// TestParseConfigAllowNoAuth checks the variables that allow a start without
// authentication on an address that other hosts can reach. Many deployments set
// OCIS_INSECURE only for self-signed certificates, so it must not open the server.
func TestParseConfigAllowNoAuth(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		wantFail bool
	}{
		{name: "no variable", wantFail: true},
		{name: "OCIS_INSECURE does not allow it", env: map[string]string{"OCIS_INSECURE": "true"}, wantFail: true},
		{name: "NATS_ALLOW_NO_AUTH allows it", env: map[string]string{"NATS_ALLOW_NO_AUTH": "true"}},
		{name: "NATS_ALLOW_NO_AUTH false", env: map[string]string{"NATS_ALLOW_NO_AUTH": "false"}, wantFail: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("OCIS_CONFIG_DIR", t.TempDir())
			t.Setenv("NATS_NATS_HOST", "0.0.0.0")
			t.Setenv("OCIS_NATS_AUTH_USERNAME", "")
			t.Setenv("OCIS_NATS_AUTH_PASSWORD", "")
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			err := ParseConfig(defaults.DefaultConfig())
			if tt.wantFail && err == nil {
				t.Error("ParseConfig returns no error, want an error")
			}
			if !tt.wantFail && err != nil {
				t.Errorf("ParseConfig returns %v, want no error", err)
			}
		})
	}
}
