package init

import (
	"os"
	"path"
	"strings"
	"testing"

	"gopkg.in/yaml.v2"
)

func readConfig(t *testing.T, dir string) OcisConfig {
	t.Helper()
	data, err := os.ReadFile(path.Join(dir, configFilename))
	if err != nil {
		t.Fatal(err)
	}
	var cfg OcisConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// removeNatsAuthSection removes the nats_auth section and its indented lines from the ocis.yaml file.
func removeNatsAuthSection(t *testing.T, dir string) {
	t.Helper()
	file := path.Join(dir, configFilename)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	inSection := false
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case line == "nats_auth:":
			inSection = true
			continue
		case inSection && strings.HasPrefix(line, "  "):
			continue
		}
		inSection = false
		kept = append(kept, line)
	}
	if len(kept) == len(strings.Split(string(data), "\n")) {
		t.Fatal("the ocis.yaml file has no nats_auth section")
	}
	if err := os.WriteFile(file, []byte(strings.Join(kept, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCreateConfigGeneratesNatsAuth(t *testing.T) {
	dir := t.TempDir()
	if err := CreateConfig(false, false, false, dir, "admin"); err != nil {
		t.Fatal(err)
	}
	cfg := readConfig(t, dir)
	if cfg.NatsAuth.Username != natsAuthUsername {
		t.Errorf("username %q, want %q", cfg.NatsAuth.Username, natsAuthUsername)
	}
	if len(cfg.NatsAuth.Password) != passwordLength {
		t.Errorf("password has %d characters, want %d", len(cfg.NatsAuth.Password), passwordLength)
	}
}

func TestCreateConfigDiffKeepsNatsAuth(t *testing.T) {
	dir := t.TempDir()
	if err := CreateConfig(false, false, false, dir, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := CreateConfig(false, false, true, dir, ""); err != nil {
		t.Fatal(err)
	}
	// the diff has no changes, so it writes no patch file
	if _, err := os.Stat(path.Join(dir, "ocis.config.patch")); !os.IsNotExist(err) {
		t.Errorf("the diff writes a patch file, want no patch file: %v", err)
	}
}

func TestCreateConfigDiffAddsNatsAuth(t *testing.T) {
	dir := t.TempDir()
	if err := CreateConfig(false, false, false, dir, "admin"); err != nil {
		t.Fatal(err)
	}
	// an ocis.yaml file of an older version has no nats_auth section
	removeNatsAuthSection(t, dir)

	if err := CreateConfig(false, false, true, dir, ""); err != nil {
		t.Fatal(err)
	}
	patch, err := os.ReadFile(path.Join(dir, "ocis.config.patch"))
	if err != nil {
		t.Fatal(err)
	}
	var added []string
	for _, line := range strings.Split(string(patch), "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			added = append(added, strings.TrimPrefix(line, "+"))
		}
	}
	// yaml quotes a password that starts with a special character, so parse the lines
	var section struct {
		NatsAuth NatsAuth `yaml:"nats_auth"`
	}
	if err := yaml.UnmarshalStrict([]byte(strings.Join(added, "\n")), &section); err != nil {
		t.Fatalf("the patch adds %q, want only the nats_auth section: %v", added, err)
	}
	if len(added) != 3 || section.NatsAuth.Username != natsAuthUsername || len(section.NatsAuth.Password) != passwordLength {
		t.Errorf("the patch adds %q, want the nats_auth section with the NATS username and a new password", added)
	}
}

func TestCreateConfigDiffKeepsCustomNatsUsername(t *testing.T) {
	dir := t.TempDir()
	if err := CreateConfig(false, false, false, dir, "admin"); err != nil {
		t.Fatal(err)
	}
	file := path.Join(dir, configFilename)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), "username: "+natsAuthUsername, "username: custom", 1)
	if changed == string(data) {
		t.Fatal("the ocis.yaml file has no NATS username")
	}
	if err := os.WriteFile(file, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := CreateConfig(false, false, true, dir, ""); err != nil {
		t.Fatal(err)
	}
	// the diff keeps the custom username, so it writes no patch file
	if _, err := os.Stat(path.Join(dir, "ocis.config.patch")); !os.IsNotExist(err) {
		t.Errorf("the diff writes a patch file, want no patch file: %v", err)
	}
}
