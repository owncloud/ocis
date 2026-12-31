package parser

import (
	"os"
	"testing"

	"github.com/owncloud/ocis/v2/ocis-pkg/config"
	"github.com/owncloud/ocis/v2/ocis-pkg/config/envdecode"
)

func TestExportNatsAuth(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		natsAuth *config.NatsAuth
		wantUser string
		wantPass string
	}{
		{name: "no nats_auth section"},
		{name: "empty nats_auth section", natsAuth: &config.NatsAuth{}},
		{
			name:     "the ocis.yaml file sets the variables",
			natsAuth: &config.NatsAuth{Username: "ocis", Password: "secret"},
			wantUser: "ocis",
			wantPass: "secret",
		},
		{
			name:     "empty variables do not block the ocis.yaml file",
			env:      map[string]string{envdecode.SharedAuthUsernameEnv: "", envdecode.SharedAuthPasswordEnv: ""},
			natsAuth: &config.NatsAuth{Username: "ocis", Password: "secret"},
			wantUser: "ocis",
			wantPass: "secret",
		},
		{
			name:     "the variables take precedence over the ocis.yaml file",
			env:      map[string]string{envdecode.SharedAuthUsernameEnv: "env", envdecode.SharedAuthPasswordEnv: "env-secret"},
			natsAuth: &config.NatsAuth{Username: "ocis", Password: "secret"},
			wantUser: "env",
			wantPass: "env-secret",
		},
		{
			name:     "one variable blocks the ocis.yaml file",
			env:      map[string]string{envdecode.SharedAuthUsernameEnv: "env"},
			natsAuth: &config.NatsAuth{Username: "ocis", Password: "secret"},
			wantUser: "env",
		},
		{
			// the nats service rejects a single value, see TestValidateNatsAuth
			name:     "a username without a password",
			natsAuth: &config.NatsAuth{Username: "ocis"},
			wantUser: "ocis",
		},
		{
			name:     "a password without a username",
			natsAuth: &config.NatsAuth{Password: "secret"},
			wantPass: "secret",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// t.Setenv restores the variables after the test, also after os.Setenv
			t.Setenv(envdecode.SharedAuthUsernameEnv, "")
			t.Setenv(envdecode.SharedAuthPasswordEnv, "")
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			if err := ExportNatsAuth(&config.Config{NatsAuth: tt.natsAuth}); err != nil {
				t.Fatal(err)
			}
			if got := os.Getenv(envdecode.SharedAuthUsernameEnv); got != tt.wantUser {
				t.Errorf("%s = %q, want %q", envdecode.SharedAuthUsernameEnv, got, tt.wantUser)
			}
			if got := os.Getenv(envdecode.SharedAuthPasswordEnv); got != tt.wantPass {
				t.Errorf("%s = %q, want %q", envdecode.SharedAuthPasswordEnv, got, tt.wantPass)
			}
		})
	}
}

// TestParseConfigUsesNatsAuthFromFile checks that the NATS clients in the oCIS config
// get the credentials of the nats_auth section. The runtime connects to NATS with
// this config before the services start.
func TestParseConfigUsesNatsAuthFromFile(t *testing.T) {
	t.Setenv(envdecode.SharedAuthUsernameEnv, "")
	t.Setenv(envdecode.SharedAuthPasswordEnv, "")
	dir := t.TempDir()
	t.Setenv("OCIS_CONFIG_DIR", dir)
	if err := os.WriteFile(dir+"/ocis.yaml", []byte("nats_auth:\n  username: ocis\n  password: secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig()
	if err := ParseConfig(cfg, true); err != nil {
		t.Fatal(err)
	}
	events := cfg.Postprocessing.Postprocessing.Events
	if events.AuthUsername != "ocis" || events.AuthPassword != "secret" {
		t.Errorf("the postprocessing events use %q / %q, want %q / %q", events.AuthUsername, events.AuthPassword, "ocis", "secret")
	}
}

// TestParseConfigIgnoresNatsAuthForExternalNats checks that the NATS clients do not
// use the nats_auth section when the runtime does not start the nats service. An
// external NATS server does not know the credentials of the ocis.yaml file.
func TestParseConfigIgnoresNatsAuthForExternalNats(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		runtime  string
		wantUser string
		wantPass string
	}{
		{name: "the runtime starts nats", wantUser: "ocis", wantPass: "secret"},
		{name: "OCIS_EXCLUDE_RUN_SERVICES has nats", env: map[string]string{"OCIS_EXCLUDE_RUN_SERVICES": "idm,nats"}},
		{name: "OCIS_RUN_SERVICES does not have nats", env: map[string]string{"OCIS_RUN_SERVICES": "proxy,web"}},
		{
			name:     "OCIS_RUN_SERVICES has nats",
			env:      map[string]string{"OCIS_RUN_SERVICES": "nats,proxy"},
			wantUser: "ocis",
			wantPass: "secret",
		},
		{
			name:     "OCIS_EXCLUDE_RUN_SERVICES has no effect when OCIS_RUN_SERVICES is set",
			env:      map[string]string{"OCIS_RUN_SERVICES": "nats", "OCIS_EXCLUDE_RUN_SERVICES": "nats"},
			wantUser: "ocis",
			wantPass: "secret",
		},
		{name: "the ocis.yaml file excludes nats", runtime: "runtime:\n  disabled_services: [nats]\n"},
		{name: "the ocis.yaml file does not run nats", runtime: "runtime:\n  services: [proxy]\n"},
		{
			name:     "the variables of the operator still apply",
			env:      map[string]string{"OCIS_EXCLUDE_RUN_SERVICES": "nats", envdecode.SharedAuthUsernameEnv: "ext", envdecode.SharedAuthPasswordEnv: "ext-secret"},
			wantUser: "ext",
			wantPass: "ext-secret",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// t.Setenv restores the variables after the test, also after os.Setenv
			for _, k := range []string{envdecode.SharedAuthUsernameEnv, envdecode.SharedAuthPasswordEnv, "OCIS_RUN_SERVICES", "OCIS_RUN_EXTENSIONS", "OCIS_EXCLUDE_RUN_SERVICES"} {
				t.Setenv(k, "")
				os.Unsetenv(k)
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			dir := t.TempDir()
			t.Setenv("OCIS_CONFIG_DIR", dir)
			yaml := "nats_auth:\n  username: ocis\n  password: secret\n" + tt.runtime
			if err := os.WriteFile(dir+"/ocis.yaml", []byte(yaml), 0o600); err != nil {
				t.Fatal(err)
			}

			cfg := config.DefaultConfig()
			if err := ParseConfig(cfg, true); err != nil {
				t.Fatal(err)
			}
			events := cfg.Postprocessing.Postprocessing.Events
			if events.AuthUsername != tt.wantUser || events.AuthPassword != tt.wantPass {
				t.Errorf("the postprocessing events use %q / %q, want %q / %q", events.AuthUsername, events.AuthPassword, tt.wantUser, tt.wantPass)
			}
		})
	}
}

func validOcisConfig(natsAuth *config.NatsAuth) *config.Config {
	cfg := config.DefaultConfig()
	EnsureDefaults(cfg)
	cfg.TokenManager.JWTSecret = "jwt"
	cfg.TransferSecret = "transfer"
	cfg.MachineAuthAPIKey = "machine"
	cfg.SystemUserID = "system"
	cfg.NatsAuth = natsAuth
	return cfg
}

func TestValidateNatsAuth(t *testing.T) {
	tests := []struct {
		name     string
		natsAuth *config.NatsAuth
		wantErr  bool
	}{
		{name: "no nats_auth section"},
		{name: "empty nats_auth section", natsAuth: &config.NatsAuth{}},
		{name: "a username and a password", natsAuth: &config.NatsAuth{Username: "ocis", Password: "secret"}},
		{name: "a username without a password", natsAuth: &config.NatsAuth{Username: "ocis"}, wantErr: true},
		{name: "a password without a username", natsAuth: &config.NatsAuth{Password: "secret"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(validOcisConfig(tt.natsAuth))
			if tt.wantErr != (err != nil) {
				t.Errorf("Validate returns %v, want an error: %v", err, tt.wantErr)
			}
		})
	}
}

// TestParseConfigPartialNatsAuthSkipValidate checks that a nats_auth section with
// one value does not stop the parse. A service command ignores the error of
// ParseConfig, so an early return leaves a half-parsed config.
func TestParseConfigPartialNatsAuthSkipValidate(t *testing.T) {
	t.Setenv(envdecode.SharedAuthUsernameEnv, "")
	t.Setenv(envdecode.SharedAuthPasswordEnv, "")
	dir := t.TempDir()
	t.Setenv("OCIS_CONFIG_DIR", dir)
	if err := os.WriteFile(dir+"/ocis.yaml", []byte("nats_auth:\n  username: ocis\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig()
	if err := ParseConfig(cfg, true); err != nil {
		t.Fatal(err)
	}
	if cfg.Commons == nil {
		t.Error("ParseConfig does not set the commons")
	}
	// the nats service gets one value and refuses to start
	if got := os.Getenv(envdecode.SharedAuthUsernameEnv); got != "ocis" {
		t.Errorf("%s = %q, want %q", envdecode.SharedAuthUsernameEnv, got, "ocis")
	}
}
