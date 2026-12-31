package command

import (
	"os"
	"path"
	"testing"

	"github.com/urfave/cli/v2"

	"github.com/owncloud/ocis/v2/ocis-pkg/config"
	"github.com/owncloud/ocis/v2/ocis-pkg/config/envdecode"
)

// TestVersionCommandExportsNatsAuth checks that the version command reads the
// nats_auth section of the ocis.yaml file before it connects to the service
// registry. The registry reads its NATS credentials only from the environment.
func TestVersionCommandExportsNatsAuth(t *testing.T) {
	t.Setenv("MICRO_REGISTRY", "memory") // do not connect to a real NATS server
	t.Setenv(envdecode.SharedAuthUsernameEnv, "")
	t.Setenv(envdecode.SharedAuthPasswordEnv, "")
	dir := t.TempDir()
	t.Setenv("OCIS_CONFIG_DIR", dir)
	if err := os.WriteFile(path.Join(dir, "ocis.yaml"), []byte("nats_auth:\n  username: ocis\n  password: secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := &cli.App{Commands: []*cli.Command{VersionCommand(config.DefaultConfig())}}
	if err := app.Run([]string{"ocis", "version"}); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(envdecode.SharedAuthUsernameEnv); got != "ocis" {
		t.Errorf("%s = %q, want %q", envdecode.SharedAuthUsernameEnv, got, "ocis")
	}
	if got := os.Getenv(envdecode.SharedAuthPasswordEnv); got != "secret" {
		t.Errorf("%s = %q, want %q", envdecode.SharedAuthPasswordEnv, got, "secret")
	}
}
