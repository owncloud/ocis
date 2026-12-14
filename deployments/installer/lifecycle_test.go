package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// a data folder below a file cannot be created, so the checks fail
func failingDataDir(t *testing.T) string {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(blocker, "data")
}

// a failed check must leave the running installation and its .env alone
func TestFailedChecksChangeNothing(t *testing.T) {
	fakeDocker(t)
	quiet := func(string, ...any) {}
	dir := t.TempDir()
	env := []byte("RUNTIME=docker\nTRAEFIK_PROVIDER=file\n")
	files := map[string][]byte{
		".env":                env,
		"docker-compose.yml":  []byte("services: {}\n"),
		"traefik/dynamic.yml": []byte("http: {}\n"),
	}
	for name, data := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	inst, err := OpenInstallation(dir)
	if err != nil {
		t.Fatal(err)
	}
	inst.Settings.Domain = "cloud.example.com"
	s := inst.Settings
	s.TLS = TLSExternal // would remove traefik/
	s.DataDir = failingDataDir(t)
	if _, err := inst.Apply(context.Background(), s, quiet, ApplyOptions{Start: true}); err == nil {
		t.Fatal("checks passed")
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != string(want) {
			t.Errorf("%s changed by a failed check: %v", name, err)
		}
	}
}

// after a switch to running without Docker that has not started, .env says
// binary but the containers still run: stop must stop them
func TestStopStopsEveryRuntime(t *testing.T) {
	calls := fakeDocker(t)
	quiet := func(string, ...any) {}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inst := &Installation{Dir: dir, Env: ParseEnv(nil), Existing: true, Settings: DefaultSettings()}
	inst.Settings.Runtime = RuntimeBinary
	if err := inst.Stop(context.Background(), quiet); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(calls(), "compose stop") {
		t.Fatalf("containers not stopped; calls:\n%s", calls())
	}
}

// only the ports the running installation publishes are "ours"; a newly
// enabled port held by another program must fail
func TestPortsOursOnlyForHeldPorts(t *testing.T) {
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	busy := l.Addr().(*net.TCPAddr).Port

	dir := t.TempDir()
	prev := DefaultSettings()
	prev.Domain = "cloud.example.com"
	e := ParseEnv(nil)
	prev.SaveTo(e)
	if err := os.WriteFile(filepath.Join(dir, ".env"), e.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	s := prev
	s.Office, s.CollaboraPort = OfficeCollabora, busy
	var seen bool
	for _, c := range commonChecks(context.Background(), dir, &s, true) {
		switch c.Name {
		case "Port " + strconv.Itoa(busy):
			seen = true
			if c.Status != CheckFail {
				t.Errorf("%s: %s %q, want fail", c.Name, c.Status, c.Message)
			}
		case "Port " + strconv.Itoa(prev.HTTPSPort):
			if c.Message != "used by this installation" {
				t.Errorf("%s: %q, want used by this installation", c.Name, c.Message)
			}
		}
	}
	if !seen {
		t.Fatal("no check for the Collabora port")
	}
}

// Docker 7.1.0 -> without Docker, updated to 7.3.0 -> back to Docker
func TestRuntimeSwitchKeepsInstalledVersion(t *testing.T) {
	old := fetchReleases
	fetchReleases = func(context.Context) ([]release, error) { t.Fatal("looked up releases"); return nil, nil }
	defer func() { fetchReleases = old }()

	inst := &Installation{Dir: t.TempDir(), Existing: true, Env: ParseEnv([]byte(installedKey + "=7.3.0\n"))}
	prev := DefaultSettings()
	prev.Runtime, prev.OcisVersion, prev.OcisTag = RuntimeBinary, "7.3.0", "7.1.0"
	s := prev
	s.Runtime, s.OcisImage = RuntimeDocker, stableImage
	if err := inst.resolveVersion(context.Background(), &s, prev, func(string, ...any) {}, false); err != nil {
		t.Fatal(err)
	}
	if s.OcisTag != "7.3.0" {
		t.Fatalf("tag %q, want the installed 7.3.0", s.OcisTag)
	}
	// an older version chosen on purpose is still refused
	s = prev
	s.Runtime, s.OcisImage, s.OcisTag = RuntimeDocker, stableImage, "7.0.0"
	if err := inst.resolveVersion(context.Background(), &s, prev, func(string, ...any) {}, false); err == nil {
		t.Fatal("downgrade to 7.0.0 allowed")
	}
}

// the installer's own /etc/hosts entry is not the public DNS record
func TestDNSIgnoresOwnHostsEntry(t *testing.T) {
	hosts := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(hosts, []byte("127.0.0.1 localhost "+hostsMarker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := hostsPath
	hostsPath = hosts
	defer func() { hostsPath = old }()

	c := checkDNS(context.Background(), "localhost")
	if c.Status != CheckWarn || !strings.Contains(c.Message, "/etc/hosts") {
		t.Fatalf("%s %q, want a warning about the hosts entry", c.Status, c.Message)
	}
}

// two installations in folders with the same name would share containers
func TestProjectNameCollision(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	bin := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  "info --format {{.ServerVersion}}") echo 29.0.0 ;;
  "compose version --short") echo 2.30.0 ;;
  "compose ls --all --format json") echo '[{"Name":"ocis","Status":"running(5)","ConfigFiles":"/opt/ocis/docker-compose.yml"}]' ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	other := filepath.Join(t.TempDir(), "ocis")
	if c := checkProjectName(context.Background(), other); c == nil || c.Status != CheckFail || !strings.Contains(c.Message, "/opt/ocis") {
		t.Fatalf("collision with /opt/ocis not found: %+v", c)
	}
	if c := checkProjectName(context.Background(), "/opt/ocis"); c != nil {
		t.Fatalf("own installation reported: %+v", c)
	}
}
