package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The binary runtime runs the oCIS and Traefik release binaries as system
// services (systemd on Linux, launchd on macOS), without Docker.

const (
	serviceUser     = "ocis" // Linux: services run as this system user
	ocisRelease     = "https://github.com/owncloud/ocis/releases/download/v%[1]s/ocis-%[1]s-%[2]s-%[3]s"
	traefikRelease  = "https://github.com/traefik/traefik/releases/download/%[1]s/traefik_%[1]s_%[2]s_%[3]s.tar.gz"
	traefikSums     = "https://github.com/traefik/traefik/releases/download/%[1]s/traefik_%[1]s_checksums.txt"
	installedKey    = "OCIS_INSTALLED_VERSION"
	oldInstalledKey = "OCIS_BINARY_INSTALLED" // name used by earlier installer versions
	hostsMarker     = "# added by ocis-installer"
	launchdPrefix   = "com.owncloud.ocis-installer."
	systemdPrefix   = "ocis-installer-"
	ocisInternalURL = "http://127.0.0.1:9200"
)

var errLinuxNeedsRoot = errors.New("running without Docker sets up system services - run the installer with sudo")

func binaryPlatformSupported() error {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return fmt.Errorf("running without Docker is only supported on Linux and macOS")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return fmt.Errorf("running without Docker is only supported on amd64 and arm64")
	}
	return nil
}

// binaryPaths are the folders of a binary installation.
type binaryPaths struct {
	dir, bin, ocis, traefik, config, data, traefikDir, certs, logs, envFile string
}

func pathsFor(dir string, s *Settings) binaryPaths {
	data := resolveDataDir(dir, s)
	return binaryPaths{
		dir:     dir,
		bin:     filepath.Join(dir, "bin"),
		ocis:    filepath.Join(dir, "bin", "ocis"),
		traefik: filepath.Join(dir, "bin", "traefik"),
		config:  filepath.Join(data, "ocis-config"),
		data:    filepath.Join(data, "ocis-data"),
		// not ./traefik: the Docker stack reads that folder, and a switch
		// between the two writes the new files while the old one still runs
		traefikDir: filepath.Join(dir, "runtime", "traefik"),
		certs:      filepath.Join(dir, "runtime", "traefik", "certs"),
		logs:       filepath.Join(dir, "logs"),
		envFile:    filepath.Join(dir, "runtime", "ocis-managed.env"),
	}
}

// binaryStack is the Traefik routing for the binary runtime: one route to
// oCIS on localhost.
func binaryStack(s *Settings, p binaryPaths) *Stack {
	copyS := *s
	copyS.Proxy = ProxyFile
	return &Stack{
		S:         &copyS,
		Project:   "ocis",
		Routes:    []Route{{Name: "ocis", EntryPoint: "https", Port: s.HTTPSPort, Target: "127.0.0.1", TargetPort: 9200}},
		ConfigDir: p.traefikDir,
		CertsDir:  p.certs,
	}
}

// binaryEnv is the managed oCIS environment of the binary runtime.
func binaryEnv(s *Settings, p binaryPaths) []KV {
	env := []KV{
		{"OCIS_URL", s.URL()},
		{"OCIS_INSECURE", strconv.FormatBool(s.Insecure())},
		{"PROXY_TLS", "false"}, // Traefik terminates TLS
		{"PROXY_HTTP_ADDR", "127.0.0.1:9200"},
		{"OCIS_CONFIG_DIR", p.config},
		{"OCIS_BASE_DATA_PATH", p.data},
		{"OCIS_LOG_LEVEL", s.LogLevel}, // LOG_LEVEL in .env, like with Docker
		{"IDM_ADMIN_PASSWORD", s.AdminPassword},
	}
	if s.SMTPHost != "" {
		auth := "auto"
		if s.SMTPUsername == "" {
			auth = "none"
		}
		sender := s.SMTPSender
		if sender == "" {
			sender = "ownCloud <noreply@" + s.Domain + ">"
		}
		env = append(env,
			KV{"OCIS_ADD_RUN_SERVICES", "notifications"},
			KV{"NOTIFICATIONS_SMTP_HOST", s.SMTPHost},
			KV{"NOTIFICATIONS_SMTP_PORT", strconv.Itoa(s.SMTPPort)},
			KV{"NOTIFICATIONS_SMTP_SENDER", sender},
			KV{"NOTIFICATIONS_SMTP_USERNAME", s.SMTPUsername},
			KV{"NOTIFICATIONS_SMTP_PASSWORD", s.SMTPPassword},
			KV{"NOTIFICATIONS_SMTP_AUTHENTICATION", auth},
			KV{"NOTIFICATIONS_SMTP_ENCRYPTION", s.SMTPEncryption},
		)
	}
	if s.Extensions {
		env = append(env, KV{extensionsEnvKey, "true"})
	}
	if link := s.EditLink(); link != "" {
		env = append(env, KV{"WEB_OPTION_ACCOUNT_EDIT_LINK_HREF", link})
	}
	return env
}

// mergedEnv combines the user's ocis.env with the managed settings, which win.
func mergedEnv(dir string, managed []KV) []KV {
	keys := map[string]string{}
	if data, err := os.ReadFile(filepath.Join(dir, "ocis.env")); err == nil {
		e := ParseEnv(data)
		for _, l := range e.lines {
			if k, raw, ok := splitEnvLine(l); ok {
				keys[k] = unquoteEnv(raw)
			}
		}
	}
	for _, kv := range managed {
		keys[kv.K] = kv.V
	}
	out := make([]KV, 0, len(keys))
	for k, v := range keys {
		out = append(out, KV{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].K < out[j].K })
	return out
}

// envFileQuote quotes a value for a systemd EnvironmentFile. systemd does
// not expand variables there; inside double quotes only a backslash escapes.
func envFileQuote(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "$", `\$`, "`", "\\`")
	return `"` + r.Replace(v) + `"`
}

// execQuote quotes one argument of an ExecStart line, where systemd expands
// $VAR and %-specifiers.
func execQuote(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "$", "$$", "%", "%%")
	return `"` + r.Replace(v) + `"`
}

// unitValue escapes %-specifiers in a value written into a unit file.
func unitValue(v string) string { return strings.ReplaceAll(v, "%", "%%") }

// ---------------------------------------------------------------------
// services

// serviceDef describes one background service.
type serviceDef struct {
	name string   // "ocis" or "traefik"
	args []string // program and arguments
	bind bool     // needs to bind ports below 1024
}

func binaryServices(s *Settings, p binaryPaths) []serviceDef {
	initCmd := fmt.Sprintf("[ -f %s ] || %s init --insecure %t; exec %s server",
		shellQuote(filepath.Join(p.config, "ocis.yaml")), shellQuote(p.ocis), s.Insecure(), shellQuote(p.ocis))
	svcs := []serviceDef{{name: "ocis", args: []string{"/bin/sh", "-c", initCmd}}}
	if !s.External() { // behind the user's own web server there is no Traefik
		svcs = append(svcs, serviceDef{name: "traefik", args: []string{p.traefik, "--configFile=" + filepath.Join(p.traefikDir, "traefik.yml")}, bind: true})
	}
	return svcs
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// serviceManager installs and controls the background services.
type serviceManager interface {
	install(ctx context.Context, svcs []serviceDef, env []KV, p binaryPaths) error
	start(ctx context.Context) error
	stop(ctx context.Context) error
	restart(ctx context.Context) error
	remove(ctx context.Context) error
	status(ctx context.Context, out io.Writer) error
	stopped(ctx context.Context) error             // stop, and stay stopped after a reboot
	resumed(ctx context.Context) error             // undo stopped
	running(ctx context.Context, name string) bool // "ocis" or "traefik"
	installed() bool                               // any service of this installation
	logsHint() string
}

func newServiceManager(dir string) (serviceManager, error) {
	switch runtime.GOOS {
	case "linux":
		return &systemdManager{project: ProjectName(dir)}, nil
	case "darwin":
		return &launchdManager{project: ProjectName(dir), logs: filepath.Join(dir, "logs")}, nil
	}
	return nil, binaryPlatformSupported()
}

func runCmd(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// --- systemd (Linux) ---

type systemdManager struct{ project string }

func (m *systemdManager) unit(name string) string {
	return systemdPrefix + m.project + "-" + name + ".service"
}

// units lists the installed units of this installation.
func (m *systemdManager) units() []string {
	var units []string
	for _, n := range []string{"ocis", "traefik"} {
		if fileExists(filepath.Join("/etc/systemd/system", m.unit(n))) {
			units = append(units, m.unit(n))
		}
	}
	return units
}

// dropUnused stops and removes units that are no longer part of the setup.
func (m *systemdManager) dropUnused(ctx context.Context, svcs []serviceDef) {
	wanted := map[string]bool{}
	for _, s := range svcs {
		wanted[s.name] = true
	}
	for _, n := range []string{"ocis", "traefik"} {
		if !wanted[n] && fileExists(filepath.Join("/etc/systemd/system", m.unit(n))) {
			_ = runCmd(ctx, "systemctl", "disable", "--now", m.unit(n))
			_ = os.Remove(filepath.Join("/etc/systemd/system", m.unit(n)))
		}
	}
}

func (m *systemdManager) install(ctx context.Context, svcs []serviceDef, env []KV, p binaryPaths) error {
	m.dropUnused(ctx, svcs)
	var b strings.Builder
	b.WriteString("# Generated by ocis-installer - add your own settings to ocis.env instead.\n")
	for _, kv := range env {
		fmt.Fprintf(&b, "%s=%s\n", kv.K, envFileQuote(kv.V))
	}
	if err := writeFile(p.envFile, []byte(b.String()), 0o600); err != nil {
		return err
	}
	for _, s := range svcs {
		var u strings.Builder
		fmt.Fprintf(&u, "# Generated by ocis-installer\n[Unit]\nDescription=ownCloud Infinite Scale %s (%s)\nAfter=network-online.target\nWants=network-online.target\n", s.name, unitValue(p.dir))
		if s.name == "traefik" {
			fmt.Fprintf(&u, "After=%s\n", m.unit("ocis"))
		}
		fmt.Fprintf(&u, "\n[Service]\nUser=%s\nGroup=%s\n", serviceUser, serviceUser)
		if s.name == "ocis" {
			fmt.Fprintf(&u, "EnvironmentFile=%s\n", unitValue(p.envFile))
			u.WriteString("LimitNOFILE=65536\n")
		}
		if s.bind {
			u.WriteString("AmbientCapabilities=CAP_NET_BIND_SERVICE\nCapabilityBoundingSet=CAP_NET_BIND_SERVICE\n")
		}
		quoted := make([]string, len(s.args))
		for i, a := range s.args {
			quoted[i] = execQuote(a)
		}
		fmt.Fprintf(&u, "ExecStart=%s\nRestart=always\nRestartSec=5\nNoNewPrivileges=true\n\n[Install]\nWantedBy=multi-user.target\n", strings.Join(quoted, " "))
		if err := writeFile(filepath.Join("/etc/systemd/system", m.unit(s.name)), []byte(u.String()), 0o644); err != nil {
			return err
		}
	}
	if err := runCmd(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	return runCmd(ctx, "systemctl", append([]string{"enable"}, m.units()...)...)
}

func (m *systemdManager) start(ctx context.Context) error { return m.systemctl(ctx, "start") }

func (m *systemdManager) stop(ctx context.Context) error { return m.systemctl(ctx, "stop") }

// stopped keeps the services off after a reboot too, like stopped containers.
func (m *systemdManager) stopped(ctx context.Context) error {
	return m.systemctl(ctx, "disable", "--now")
}

func (m *systemdManager) resumed(ctx context.Context) error {
	return m.systemctl(ctx, "enable", "--now")
}

func (m *systemdManager) restart(ctx context.Context) error { return m.systemctl(ctx, "restart") }

// systemctl runs verb on our units; without units (never started) there is
// nothing to do, and systemctl would fail with "too few arguments".
func (m *systemdManager) systemctl(ctx context.Context, verb ...string) error {
	units := m.units()
	if len(units) == 0 {
		return nil
	}
	return runCmd(ctx, "systemctl", append(verb, units...)...)
}

func (m *systemdManager) remove(ctx context.Context) error {
	_ = runCmd(ctx, "systemctl", append([]string{"disable", "--now"}, m.units()...)...)
	for _, u := range m.units() {
		_ = os.Remove(filepath.Join("/etc/systemd/system", u))
	}
	return runCmd(ctx, "systemctl", "daemon-reload")
}

func (m *systemdManager) status(ctx context.Context, out io.Writer) error {
	c := exec.CommandContext(ctx, "systemctl", append([]string{"status", "--no-pager", "--lines=0"}, m.units()...)...)
	c.Stdout, c.Stderr = out, out
	_ = c.Run() // non-zero when a unit is stopped
	return nil
}

func (m *systemdManager) installed() bool { return len(m.units()) > 0 }

func (m *systemdManager) running(ctx context.Context, name string) bool {
	return fileExists(filepath.Join("/etc/systemd/system", m.unit(name))) &&
		exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", m.unit(name)).Run() == nil
}

func (m *systemdManager) logsHint() string {
	hint := "journalctl"
	for _, u := range m.units() {
		hint += " -u " + u
	}
	return hint
}

// --- launchd (macOS) ---

type launchdManager struct{ project, logs string }

func (m *launchdManager) label(name string) string { return launchdPrefix + m.project + "." + name }

func (m *launchdManager) plist(name string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", m.label(name)+".plist")
}

func (m *launchdManager) domain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

// names lists the installed agents of this installation.
func (m *launchdManager) names() []string {
	var names []string
	for _, n := range []string{"ocis", "traefik"} {
		if fileExists(m.plist(n)) {
			names = append(names, n)
		}
	}
	return names
}

func (m *launchdManager) install(ctx context.Context, svcs []serviceDef, env []KV, p binaryPaths) error {
	if err := os.MkdirAll(p.logs, 0o755); err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, s := range svcs {
		wanted[s.name] = true
	}
	for _, n := range m.names() { // agents no longer part of the setup
		if !wanted[n] {
			_ = runCmd(ctx, "launchctl", "bootout", m.domain()+"/"+m.label(n))
			_ = os.Remove(m.plist(n))
		}
	}
	esc := html.EscapeString
	for _, s := range svcs {
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- Generated by ocis-installer -->
<plist version="1.0">
<dict>
`)
		fmt.Fprintf(&b, "  <key>Label</key><string>%s</string>\n  <key>ProgramArguments</key>\n  <array>\n", esc(m.label(s.name)))
		for _, a := range s.args {
			fmt.Fprintf(&b, "    <string>%s</string>\n", esc(a))
		}
		b.WriteString("  </array>\n")
		if s.name == "ocis" {
			b.WriteString("  <key>EnvironmentVariables</key>\n  <dict>\n")
			for _, kv := range env {
				fmt.Fprintf(&b, "    <key>%s</key><string>%s</string>\n", esc(kv.K), esc(kv.V))
			}
			b.WriteString("  </dict>\n")
		}
		fmt.Fprintf(&b, "  <key>RunAtLoad</key><true/>\n  <key>KeepAlive</key><true/>\n  <key>WorkingDirectory</key><string>%s</string>\n", esc(p.dir))
		fmt.Fprintf(&b, "  <key>StandardOutPath</key><string>%s</string>\n  <key>StandardErrorPath</key><string>%s</string>\n",
			esc(filepath.Join(p.logs, s.name+".log")), esc(filepath.Join(p.logs, s.name+".log")))
		b.WriteString("</dict>\n</plist>\n")
		// the plist holds secrets (admin password), so keep it private
		if err := writeFile(m.plist(s.name), []byte(b.String()), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (m *launchdManager) loaded(ctx context.Context, name string) bool {
	return exec.CommandContext(ctx, "launchctl", "print", m.domain()+"/"+m.label(name)).Run() == nil
}

func (m *launchdManager) start(ctx context.Context) error {
	for _, n := range m.names() {
		_ = runCmd(ctx, "launchctl", "enable", m.domain()+"/"+m.label(n)) // undo stop
		if m.loaded(ctx, n) {
			continue
		}
		// launchd can refuse a bootstrap while a previous instance is still
		// shutting down ("Input/output error"); retry for a few seconds
		var err error
		for i := 0; i < 10; i++ {
			if err = runCmd(ctx, "launchctl", "bootstrap", m.domain(), m.plist(n)); err == nil || m.loaded(ctx, n) {
				err = nil
				break
			}
			if serr := sleepCtx(ctx, time.Second); serr != nil {
				return serr
			}
		}
		if err != nil {
			return fmt.Errorf("starting %s: %w", n, err)
		}
	}
	return nil
}

func (m *launchdManager) stop(ctx context.Context) error {
	for _, n := range m.names() {
		_ = runCmd(ctx, "launchctl", "bootout", m.domain()+"/"+m.label(n))
		for i := 0; i < 20 && m.loaded(ctx, n); i++ { // wait until it is gone
			if err := sleepCtx(ctx, 500*time.Millisecond); err != nil {
				return err
			}
		}
	}
	return nil
}

// stopped keeps the agents off at the next login too (RunAtLoad).
func (m *launchdManager) stopped(ctx context.Context) error {
	if err := m.stop(ctx); err != nil {
		return err
	}
	for _, n := range m.names() {
		_ = runCmd(ctx, "launchctl", "disable", m.domain()+"/"+m.label(n))
	}
	return nil
}

func (m *launchdManager) resumed(ctx context.Context) error {
	return m.start(ctx)
}

func (m *launchdManager) restart(ctx context.Context) error {
	// stop + start reloads the plist, so new settings take effect
	_ = m.stop(ctx)
	return m.start(ctx)
}

func (m *launchdManager) remove(ctx context.Context) error {
	_ = m.stop(ctx)
	for _, n := range m.names() {
		_ = os.Remove(m.plist(n))
	}
	return nil
}

func (m *launchdManager) status(ctx context.Context, out io.Writer) error {
	for _, n := range m.names() {
		fmt.Fprintf(out, "%-8s %s\n", n, m.state(ctx, n))
	}
	return nil
}

// state is launchd's state of the agent, e.g. "running".
func (m *launchdManager) state(ctx context.Context, name string) string {
	o, err := exec.CommandContext(ctx, "launchctl", "print", m.domain()+"/"+m.label(name)).CombinedOutput()
	if err != nil {
		return "not running"
	}
	return launchdState(string(o))
}

// launchdState reads the agent's state from "launchctl print". Nested
// sections (e.g. its sockets) have a "state" too; the agent's comes first.
func launchdState(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "state = ") {
			return strings.TrimPrefix(t, "state = ")
		}
	}
	return "loaded"
}

func (m *launchdManager) installed() bool { return len(m.names()) > 0 }

func (m *launchdManager) running(ctx context.Context, name string) bool {
	return m.state(ctx, name) == "running"
}

func (m *launchdManager) logsHint() string {
	hint := "tail -f"
	for _, n := range m.names() {
		hint += " " + shellQuote(filepath.Join(m.logs, n+".log"))
	}
	return hint
}

// ---------------------------------------------------------------------
// downloads

// sleepCtx waits for d, or less when ctx is cancelled (Ctrl+C).
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// httpClient allows a slow download of the oCIS binary, but gives up on a
// server that does not answer, and never follows a redirect away from HTTPS.
var httpClient = &http.Client{
	Timeout: 30 * time.Minute,
	Transport: func() http.RoundTripper {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.ResponseHeaderTimeout = 30 * time.Second
		return t
	}(),
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return fmt.Errorf("refusing redirect to %s: not HTTPS", req.URL.Redacted())
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

func httpGet(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ocis-installer")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}
	return resp, nil
}

// expectedSum reads the SHA-256 for asset from a sha256sum-style file.
func expectedSum(ctx context.Context, url, asset string) (string, error) {
	resp, err := httpGet(ctx, url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum for %s in %s", asset, url)
}

// downloadVerified downloads url to a temporary file and checks its SHA-256.
func downloadVerified(ctx context.Context, url, sum string, log Logger) (string, error) {
	log("  downloading %s", url)
	resp, err := httpGet(ctx, url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	f, err := os.CreateTemp("", "ocis-installer-*")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	f.Close()
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		os.Remove(f.Name())
		return "", fmt.Errorf("checksum mismatch for %s - the download is damaged or was tampered with", url)
	}
	return f.Name(), nil
}

func installExecutable(tmp, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil { // different filesystem: copy
		in, err2 := os.Open(tmp)
		if err2 != nil {
			return err
		}
		defer in.Close()
		defer os.Remove(tmp)
		out, err2 := os.OpenFile(dst+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err2 != nil {
			return err2
		}
		if _, err2 := io.Copy(out, in); err2 != nil {
			out.Close()
			return err2
		}
		out.Close()
		return os.Rename(dst+".tmp", dst)
	}
	return nil
}

// ensureOcisBinary downloads the configured oCIS version if needed.
func ensureOcisBinary(ctx context.Context, inst *Installation, s *Settings, p binaryPaths, log Logger, upgrade bool) (string, error) {
	installed := installedVersion(inst.Env)
	if !upgrade && installed != "" && fileExists(p.ocis) && s.OcisVersion == installed {
		return installed, nil // no download (and no internet access) needed
	}
	version := s.OcisVersion
	if _, exact := parseVersion(version); !exact {
		// resolveVersion picks an exact version first; GitHub's "latest"
		// release could be a patch of an older major
		return "", fmt.Errorf("no oCIS version chosen (OCIS_BINARY_VERSION=%q)", version)
	}
	if installed == version && fileExists(p.ocis) {
		log("oCIS %s is already the newest version", version)
		return version, nil
	}
	log("Downloading oCIS %s", version)
	asset := fmt.Sprintf("ocis-%s-%s-%s", version, runtime.GOOS, runtime.GOARCH)
	url := fmt.Sprintf(ocisRelease, version, runtime.GOOS, runtime.GOARCH)
	sum, err := expectedSum(ctx, url+".sha256", asset)
	if err != nil {
		return "", err
	}
	tmp, err := downloadVerified(ctx, url, sum, log)
	if err != nil {
		return "", err
	}
	return version, installExecutable(tmp, p.ocis)
}

// ensureTraefikBinary downloads Traefik if it is missing or the version changed.
func ensureTraefikBinary(ctx context.Context, inst *Installation, s *Settings, p binaryPaths, log Logger) error {
	version := s.TraefikTag
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	if v, _ := inst.Env.Get("TRAEFIK_BINARY_INSTALLED"); v == version && fileExists(p.traefik) {
		return nil
	}
	log("Downloading Traefik %s", version)
	asset := fmt.Sprintf("traefik_%s_%s_%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
	sum, err := expectedSum(ctx, fmt.Sprintf(traefikSums, version), asset)
	if err != nil {
		return err
	}
	tmp, err := downloadVerified(ctx, fmt.Sprintf(traefikRelease, version, runtime.GOOS, runtime.GOARCH), sum, log)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	bin, err := extractFromTarGz(tmp, "traefik")
	if err != nil {
		return err
	}
	if err := installExecutable(bin, p.traefik); err != nil {
		return err
	}
	inst.Env.Set("TRAEFIK_BINARY_INSTALLED", version, "")
	return nil
}

func extractFromTarGz(archive, name string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return "", fmt.Errorf("%s not found in the archive", name)
		}
		if err != nil {
			return "", err
		}
		if filepath.Base(h.Name) != name || h.Typeflag != tar.TypeReg {
			continue
		}
		out, err := os.CreateTemp("", "ocis-installer-*")
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(out, io.LimitReader(tr, 512<<20)); err != nil {
			out.Close()
			os.Remove(out.Name())
			return "", err
		}
		out.Close()
		return out.Name(), nil
	}
}

// ---------------------------------------------------------------------
// Linux system setup

// ensureServiceUser creates the "ocis" system user and gives it the data.
func ensureServiceUser(ctx context.Context, p binaryPaths) error {
	if _, err := user.Lookup(serviceUser); err != nil {
		shell := "/usr/sbin/nologin"
		if !fileExists(shell) {
			shell = "/bin/false"
		}
		if err := runCmd(ctx, "useradd", "--system", "--no-create-home", "--home-dir", p.data, "--shell", shell, serviceUser); err != nil {
			return fmt.Errorf("creating the %q user: %w", serviceUser, err)
		}
	}
	u, err := user.Lookup(serviceUser)
	if err != nil {
		return err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	// the install folder: root owns it, the service group may enter it
	if err := os.Chown(p.dir, 0, gid); err != nil {
		return err
	}
	if err := os.Chmod(p.dir, 0o750); err != nil {
		return err
	}
	// runtime/ holds Traefik's files; the managed env file in it stays 0600
	if err := os.MkdirAll(filepath.Dir(p.envFile), 0o750); err != nil {
		return err
	}
	if err := os.Chown(filepath.Dir(p.envFile), 0, gid); err != nil {
		return err
	}
	for _, d := range []string{p.config, p.data, p.certs, filepath.Dir(p.config)} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
	}
	// the data folder may be an existing drive: only take over the folders
	// oCIS uses. ocis-data can hold millions of files, so it is only walked
	// when it does not belong to the service user yet.
	if err := makeTraversable(p.dir, filepath.Dir(p.config), gid); err != nil {
		return err
	}
	walk := []string{p.config, p.certs}
	if owner, ok := fileOwner(p.data); !ok || owner != uid {
		walk = append(walk, p.data)
	}
	for _, d := range walk {
		// the folder itself last: its owner tells later runs whether the walk
		// finished, so an interrupted run is repeated instead of skipped
		if err := filepath.WalkDir(d, func(path string, _ fs.DirEntry, err error) error {
			if err != nil || path == d {
				return err
			}
			return os.Lchown(path, uid, gid)
		}); err != nil {
			return err
		}
		if err := os.Lchown(d, uid, gid); err != nil {
			return err
		}
	}
	// traefik reads its config, the service group needs access
	return filepath.WalkDir(p.traefikDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || strings.HasPrefix(path, p.certs) {
			return err
		}
		return os.Lchown(path, 0, gid)
	})
}

// moveOldCerts moves the certificates of an installation made before the
// Traefik files moved to runtime/traefik, so Let's Encrypt is not asked again.
func moveOldCerts(dir string, p binaryPaths) error {
	old := filepath.Join(dir, "traefik", "certs")
	if fileExists(p.certs) || !fileExists(old) {
		return nil
	}
	if err := os.MkdirAll(p.traefikDir, 0o750); err != nil {
		return err
	}
	return os.Rename(old, p.certs)
}

// makeTraversable lets the service user reach ocis-config and ocis-data in
// root without taking root over. Inside the install folder it gets the same
// owner as that folder; a folder the user chose (maybe a whole drive) keeps
// its owner and mode and only gets search permission (o+x, no listing).
func makeTraversable(installDir, root string, gid int) error {
	// chown and chmod follow symlinks: compare where the folders really are,
	// so ./data pointing to a drive counts as the user's folder
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	realDir, err := filepath.EvalSymlinks(installDir)
	if err != nil {
		return err
	}
	if isWithin(realDir, realRoot) {
		if err := os.Chown(root, 0, gid); err != nil {
			return err
		}
		return os.Chmod(root, 0o750)
	}
	st, err := os.Stat(root)
	if err != nil {
		return err
	}
	if st.Mode().Perm()&0o001 == 0 {
		return os.Chmod(root, st.Mode().Perm()|0o001)
	}
	return nil
}

// isWithin reports whether path is dir or inside it.
func isWithin(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// hostsPath is a variable for the tests.
var hostsPath = "/etc/hosts"

// ensureHostsEntry makes the cloud's name point to this computer, so oCIS
// reaches itself through Traefik. This avoids routers that cannot connect a
// server to its own public address, and names like ocis.localhost that the
// static oCIS binary cannot resolve.
func ensureHostsEntry(domain, project string, log Logger) error {
	if net.ParseIP(domain) != nil {
		return nil
	}
	data, err := os.ReadFile(hostsPath)
	if err != nil {
		return err
	}
	for _, l := range strings.Split(string(data), "\n") {
		f := strings.Fields(strings.SplitN(l, "#", 2)[0])
		for _, name := range f[min(1, len(f)):] {
			if name == domain {
				return nil
			}
		}
	}
	log("Adding %s to /etc/hosts so oCIS can reach itself", domain)
	text := string(data)
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += fmt.Sprintf("127.0.0.1 %s %s\n", domain, hostsMarkerFor(project))
	return os.WriteFile(hostsPath, []byte(text), 0o644)
}

// hostsMarkerFor marks the /etc/hosts line of one installation, so removing
// it leaves the entries of other installations alone.
func hostsMarkerFor(project string) string { return hostsMarker + " (" + project + ")" }

func removeHostsEntry(project, domain string) {
	data, err := os.ReadFile(hostsPath)
	if err != nil {
		return
	}
	var kept []string
	for _, l := range strings.Split(string(data), "\n") {
		own := strings.Contains(l, hostsMarkerFor(project))
		// lines from installer versions without a name in the marker: only
		// the one for this installation's domain
		legacy := strings.HasSuffix(strings.TrimSpace(l), hostsMarker) &&
			slices.Contains(strings.Fields(strings.SplitN(l, "#", 2)[0]), domain)
		if !own && !legacy {
			kept = append(kept, l)
		}
	}
	_ = os.WriteFile(hostsPath, []byte(strings.Join(kept, "\n")), 0o644)
}

// ---------------------------------------------------------------------
// apply for the binary runtime

func (inst *Installation) applyBinary(ctx context.Context, s *Settings, log Logger, opt ApplyOptions) error {
	p := pathsFor(inst.Dir, s)
	if err := moveOldCerts(inst.Dir, p); err != nil {
		return err
	}
	for _, d := range []string{p.bin, p.config, p.data, p.certs, filepath.Dir(p.envFile)} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
	}
	// the service user runs the programs in bin/; they are not secret
	if err := os.Chmod(p.bin, 0o755); err != nil {
		return err
	}
	if s.External() {
		if err := writeFile(filepath.Join(inst.Dir, nginxFile), []byte(RenderNginx(s, inst.Dir)), 0o644); err != nil {
			return err
		}
	} else {
		st := binaryStack(s, p)
		if err := writeFile(filepath.Join(p.traefikDir, "traefik.yml"), []byte(RenderTraefikStatic(st)), 0o640); err != nil {
			return err
		}
		if err := writeFile(filepath.Join(p.traefikDir, "dynamic.yml"), []byte(RenderTraefikDynamic(st)), 0o640); err != nil {
			return err
		}
	}
	if !opt.Start {
		// the rewritten files belong to root now; let an existing service
		// user read them again before the next start
		if runtime.GOOS == "linux" && os.Geteuid() == 0 {
			if _, err := user.Lookup(serviceUser); err == nil {
				return ensureServiceUser(ctx, p)
			}
		}
		return nil
	}
	if runtime.GOOS == "linux" && os.Geteuid() != 0 {
		return errLinuxNeedsRoot
	}

	version, err := ensureOcisBinary(ctx, inst, s, p, log, opt.Pull)
	if err != nil {
		return err
	}
	if !s.External() {
		if err := ensureTraefikBinary(ctx, inst, s, p, log); err != nil {
			return err
		}
	}
	mgr, err := newServiceManager(inst.Dir)
	if err != nil {
		return err
	}
	if runtime.GOOS == "linux" {
		if err := ensureServiceUser(ctx, p); err != nil {
			return err
		}
		if err := ensureHostsEntry(s.Domain, ProjectName(inst.Dir), log); err != nil {
			return err
		}
	}
	if s.External() {
		log("Starting oCIS as a background service")
	} else {
		log("Starting oCIS and Traefik as background services")
	}
	env := mergedEnv(inst.Dir, binaryEnv(s, p))
	if err := mgr.install(ctx, binaryServices(s, p), env, p); err != nil {
		return err
	}
	if err := mgr.restart(ctx); err != nil {
		return err
	}
	inst.Env.Set(installedKey, version, "Set by the installer: the oCIS version that runs now.")
	return writeFile(filepath.Join(inst.Dir, ".env"), inst.Env.Bytes(), 0o600)
}

// ---------------------------------------------------------------------
// stop, start and uninstall for both runtimes

// dockerPresent reports whether this folder has Docker containers.
func (inst *Installation) dockerPresent(ctx context.Context) bool {
	if !fileExists(filepath.Join(inst.Dir, "docker-compose.yml")) {
		return false
	}
	if _, _, err := dockerVersions(ctx); err != nil {
		return false // not installed or not running: no container of ours can run either
	}
	out, err := dockerOutput(ctx, inst.Dir, "compose", "ps", "--all", "--quiet")
	return err != nil || strings.TrimSpace(out) != ""
}

// binaryPresent reports whether this folder has services without Docker.
func (inst *Installation) binaryPresent() bool {
	mgr, err := newServiceManager(inst.Dir)
	return err == nil && mgr.installed()
}

// presentRuntimes lists the runtimes with containers or services in this
// folder, starting with the configured one. After a switch that has not
// started yet, .env names the new runtime while the old one still runs.
func (inst *Installation) presentRuntimes(ctx context.Context) []string {
	rts := []string{inst.Settings.Runtime}
	other := otherRuntime(inst.Settings.Runtime)
	if (other == RuntimeDocker && inst.dockerPresent(ctx)) || (other == RuntimeBinary && inst.binaryPresent()) {
		rts = append(rts, other)
	}
	return rts
}

// removeOtherRuntime removes what the other runtime has installed in this
// folder (Docker containers, or the services without Docker), so it does not
// run next to the one that starts now. It looks at what is installed, not at
// the previous settings: after a switch with --no-start, .env already names
// the new runtime. Files and data stay.
func (inst *Installation) removeOtherRuntime(ctx context.Context, s *Settings, log Logger) error {
	if s.Runtime == RuntimeDocker {
		if !inst.binaryPresent() {
			return nil
		}
		log("Removing the background services of the installation without Docker")
		return inst.removeRuntime(ctx, RuntimeBinary, log, false)
	}
	if !inst.dockerPresent(ctx) {
		return nil
	}
	log("Removing the containers of the installation with Docker")
	return inst.removeRuntime(ctx, RuntimeDocker, log, false)
}

func (inst *Installation) removeRuntime(ctx context.Context, r string, log Logger, deleteData bool) error {
	if r == RuntimeBinary {
		mgr, err := newServiceManager(inst.Dir)
		if err != nil {
			return err
		}
		if err := mgr.remove(ctx); err != nil {
			return err
		}
		if runtime.GOOS == "linux" {
			removeHostsEntry(ProjectName(inst.Dir), inst.Settings.Domain)
		}
		return nil
	}
	args := []string{"down", "--remove-orphans"}
	if deleteData {
		args = append(args, "--volumes")
	}
	return compose(ctx, inst.Dir, log, args...)
}

func otherRuntime(r string) string {
	if r == RuntimeBinary {
		return RuntimeDocker
	}
	return RuntimeBinary
}

func runtimeName(r string) string {
	if r == RuntimeBinary {
		return "without Docker"
	}
	return "with Docker"
}

// Stop stops oCIS and everything around it, with every runtime that has
// something in this folder. It stays stopped after a reboot.
func (inst *Installation) Stop(ctx context.Context, log Logger) error {
	for _, r := range inst.presentRuntimes(ctx) {
		if r == RuntimeBinary {
			mgr, err := newServiceManager(inst.Dir)
			if err != nil {
				return err
			}
			log("Stopping oCIS")
			if err := mgr.stopped(ctx); err != nil {
				return err
			}
			continue
		}
		log("Stopping the containers")
		if err := compose(ctx, inst.Dir, log, "stop"); err != nil {
			return err
		}
	}
	return nil
}

// Start starts a stopped installation again.
func (inst *Installation) Start(ctx context.Context, log Logger) error {
	s := inst.Settings
	if s.Runtime == RuntimeBinary {
		mgr, err := newServiceManager(inst.Dir)
		if err != nil {
			return err
		}
		log("Starting oCIS")
		if err := mgr.resumed(ctx); err != nil {
			return err
		}
	} else {
		log("Starting the containers")
		if err := compose(ctx, inst.Dir, log, "up", "--detach"); err != nil {
			return err
		}
	}
	return WaitReady(ctx, &s, log, 10*time.Minute)
}

// Uninstall removes the services or containers of every runtime that has
// something in this folder; files only with deleteData.
func (inst *Installation) Uninstall(ctx context.Context, log Logger, deleteData bool) error {
	rts := inst.presentRuntimes(ctx)
	for _, r := range rts {
		if r == RuntimeBinary {
			log("Removing the background services")
		} else {
			log("Removing the containers")
		}
		if err := inst.removeRuntime(ctx, r, log, deleteData); err != nil {
			return err
		}
	}
	if !deleteData {
		log("Your files and settings are kept in %s. Delete that folder to remove them too.", inst.Dir)
		return nil
	}
	log("Deleting %s", inst.Dir)
	if data := resolveDataDir(inst.Dir, &inst.Settings); !isWithin(inst.Dir, data) {
		// a folder the user chose, maybe a whole drive: not ours to delete
		log("Not deleted: your files in %s are outside the installation folder. Delete them by hand if you no longer need them.", data)
	}
	if err := os.RemoveAll(inst.Dir); err != nil && slices.Contains(rts, RuntimeDocker) {
		// files written by the containers may belong to another user
		out, derr := dockerOutput(ctx, "", "run", "--rm", "-v", inst.Dir+":/target", "alpine:3", "sh", "-c", "rm -rf /target/* /target/.[!.]*")
		if derr != nil {
			return fmt.Errorf("deleting %s: %v: %s", inst.Dir, err, out)
		}
		return os.RemoveAll(inst.Dir)
	} else if err != nil {
		return err
	}
	return nil
}
