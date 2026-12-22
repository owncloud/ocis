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
		wantErr  bool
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
			name:     "a username without a password",
			natsAuth: &config.NatsAuth{Username: "ocis"},
			wantErr:  true,
		},
		{
			name:     "a password without a username",
			natsAuth: &config.NatsAuth{Password: "secret"},
			wantErr:  true,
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

			err := ExportNatsAuth(&config.Config{NatsAuth: tt.natsAuth})
			if tt.wantErr != (err != nil) {
				t.Fatalf("ExportNatsAuth returns %v, want an error: %v", err, tt.wantErr)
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
