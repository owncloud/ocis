package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ApplyOptions control what Apply does after writing the files.
type ApplyOptions struct {
	Start      bool          // start the containers and wait until they answer
	Pull       bool          // pull newer images first (update)
	SkipChecks bool          // start even if pre-flight checks fail
	Timeout    time.Duration // how long to wait for the services
}

// Result is what the user needs to know after a successful run.
type Result struct {
	NginxConfig   string `json:"nginxConfig,omitempty"` // behind an external web server
	Reachable     bool   `json:"reachable"`             // through the external web server
	NginxChanged  bool   `json:"nginxChanged"`          // must be copied to nginx again
	URL           string `json:"url"`
	AdminUser     string `json:"adminUser"`
	AdminPassword string `json:"adminPassword,omitempty"` // only on first install
	// AdminPasswordUnknown: the data folder has an admin account from an
	// earlier installation, so the password in .env is not the right one
	AdminPasswordUnknown bool     `json:"adminPasswordUnknown,omitempty"`
	AdminPasswordChosen  bool     `json:"adminPasswordChosen,omitempty"` // set by the user, not generated
	FirstInstall         bool     `json:"firstInstall"`
	KeycloakURL          string   `json:"keycloakUrl,omitempty"`
	KeycloakAdmin        string   `json:"keycloakAdminPassword,omitempty"`
	SelfSigned           bool     `json:"selfSigned"`
	OfficeURL            string   `json:"officeUrl,omitempty"` // with SelfSigned: also needs the warning accepted once
	Notes                []string `json:"notes,omitempty"`
}

// Installation is an install directory and its .env file.
type Installation struct {
	// nginx configuration before this run, to tell whether it changed
	nginxBefore []byte
	hadNginx    bool

	Dir      string
	Env      *EnvFile
	Existing bool
	Settings Settings

	relMu    sync.Mutex
	releases []release // the oCIS release list, fetched once per run
}

// stableReleases fetches the oCIS release list once per run. It only uses
// the list, so it is safe while Apply changes the installation.
func (inst *Installation) stableReleases(ctx context.Context) ([]release, error) {
	inst.relMu.Lock()
	defer inst.relMu.Unlock()
	if inst.releases != nil {
		return inst.releases, nil
	}
	rs, err := fetchReleases(ctx)
	if err == nil {
		inst.releases = rs
	}
	return rs, err
}

// OpenInstallation loads dir, or returns defaults when nothing is installed yet.
func OpenInstallation(dir string) (*Installation, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	inst := &Installation{Dir: abs, Env: ParseEnv(nil), Settings: DefaultSettings()}
	data, err := os.ReadFile(filepath.Join(abs, ".env"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return inst, nil
	case err != nil:
		return nil, err
	}
	inst.Existing = true
	inst.Env = ParseEnv(data)
	inst.Settings, err = LoadSettings(inst.Env)
	return inst, err
}

// Apply writes all files for s and (optionally) starts the deployment.
func (inst *Installation) Apply(ctx context.Context, s Settings, log Logger, opt ApplyOptions) (*Result, error) {
	s.Normalize()
	if err := s.Validate(); err != nil {
		return nil, err
	}
	prev := inst.Settings
	// "first" means oCIS never started successfully, so a failed first
	// attempt still shows the generated password on the next run
	done, _ := inst.Env.Get(setupCompleteKey)
	first := done != "true"
	var notes []string
	if !first && prev.Keycloak && s.Keycloak && prev.hostPort(prev.HTTPSPort) != s.hostPort(s.HTTPSPort) {
		notes = append(notes, "Keycloak keeps the old address in its login settings. Update the redirect URIs of the 'web' client in the Keycloak admin console ("+s.KeycloakURL()+"/admin).")
	}
	if !first && !sameDataDir(inst.Dir, &prev, &s) {
		notes = append(notes, "The data folder changed. Existing files stay in "+resolveDataDir(inst.Dir, &prev)+" - move them to the new folder while oCIS is stopped.")
	}
	// keep the secrets of an existing installation, generate missing ones
	for _, pair := range [][2]*string{
		{&s.AdminPassword, &prev.AdminPassword}, {&s.CollaboraAdminPassword, &prev.CollaboraAdminPassword},
		{&s.OnlyOfficeSecret, &prev.OnlyOfficeSecret}, {&s.KeycloakAdminPassword, &prev.KeycloakAdminPassword},
		{&s.KeycloakDBPassword, &prev.KeycloakDBPassword},
	} {
		if *pair[0] == "" {
			*pair[0] = *pair[1]
		}
	}
	chosen := s.AdminPassword != "" && s.AdminPassword != prev.AdminPassword
	s.FillSecrets()
	if opt.Start {
		if err := inst.resolveVersion(ctx, &s, prev, log, opt.Pull); err != nil {
			return nil, err
		}
		if s.External() {
			detectWebServerCert(ctx, &s, log)
		}
	}

	if err := os.MkdirAll(inst.Dir, 0o700); err != nil {
		return nil, err
	}
	if s.Runtime != RuntimeBinary || runtime.GOOS != "linux" {
		_ = os.Chmod(inst.Dir, 0o700) // .env and the realm contain secrets
	} // else the running oCIS service user needs to enter it (root:ocis 0750)
	// check before writing anything: a failed check must leave the running
	// installation and its .env as they are
	if opt.Start {
		log("Checking this computer")
		checks := RunChecks(ctx, inst.Dir, &s)
		for _, c := range checks {
			log("  [%s] %s: %s", c.Status, c.Name, c.Message)
		}
		if HasFailures(checks) && !opt.SkipChecks {
			return nil, errors.New("some checks failed - fix the problems above and run the installer again")
		}
	}
	log("Writing configuration to %s", inst.Dir)
	before, err := os.ReadFile(filepath.Join(inst.Dir, nginxFile))
	inst.nginxBefore, inst.hadNginx = before, err == nil
	if s.Runtime == RuntimeBinary {
		if err := writeBinaryBase(inst.Dir, &s, inst.Env); err != nil {
			return nil, fmt.Errorf("writing files: %w", err)
		}
	}
	var mountedChanged bool
	if s.Runtime != RuntimeBinary {
		var err error
		if mountedChanged, err = WriteFiles(inst.Dir, &s, inst.Env); err != nil {
			return nil, fmt.Errorf("writing files: %w", err)
		}
	}
	inst.Settings, inst.Existing = s, true

	res := &Result{URL: s.URL(), AdminUser: "admin", FirstInstall: first, SelfSigned: s.Insecure(), Notes: notes}
	// the initial password, also on later runs: it is in .env anyway, and
	// users who ran the wizard again otherwise do not know where to find it
	res.AdminPassword = s.AdminPassword
	res.AdminPasswordChosen = chosen && first
	switch s.Office {
	case OfficeCollabora:
		res.OfficeURL = s.CollaboraURL()
	case OfficeOnlyOffice:
		res.OfficeURL = s.OnlyOfficeURL()
	}
	if s.Keycloak {
		res.KeycloakURL = s.KeycloakURL() + "/admin"
		res.KeycloakAdmin = s.KeycloakAdminPassword
	}
	if !opt.Start {
		if s.Runtime == RuntimeBinary {
			return res, inst.applyBinary(ctx, &s, log, opt)
		}
		return res, nil
	}

	// Two oCIS on the same data folder would damage it. Only now, when the
	// new runtime is about to start, so failed checks or --no-start leave
	// the old one running.
	if err := inst.removeOtherRuntime(ctx, &s, log); err != nil {
		return res, fmt.Errorf("stopping the installation %s: %w - stop it by hand, then try again", runtimeName(otherRuntime(s.Runtime)), err)
	}
	// oCIS uses ADMIN_PASSWORD only when it creates the admin account
	if !adminPasswordKnown(resolveDataDir(inst.Dir, &s), &s, !first) {
		res.AdminPassword, res.AdminPasswordUnknown, res.AdminPasswordChosen = "", true, false
		res.Notes = append(res.Notes, adminPasswordUnknownNote)
		log("Note: %s", adminPasswordUnknownNote)
	}
	if s.Runtime == RuntimeBinary {
		if err := inst.applyBinary(ctx, &s, log, opt); err != nil {
			return res, err
		}
		if opt.Timeout == 0 {
			opt.Timeout = 10 * time.Minute
		}
		if err := WaitReady(ctx, &s, log, opt.Timeout); err != nil {
			return res, fmt.Errorf("%w. See the logs with: %s", err, inst.LogsHint())
		}
		inst.checkExternal(ctx, &s, res, log)
		return res, inst.markComplete(first)
	}
	if opt.Pull {
		log("Downloading new versions")
		if err := compose(ctx, inst.Dir, log, "pull", "--quiet"); err != nil {
			return res, err
		}
	}
	log("Starting containers (the first start downloads several GB and can take a few minutes)")
	up := []string{"up", "--detach", "--remove-orphans", "--quiet-pull"}
	if mountedChanged && !first {
		up = append(up, "--force-recreate") // pick up the changed config files
	}
	if err := compose(ctx, inst.Dir, log, up...); err != nil {
		return res, err
	}
	if opt.Timeout == 0 {
		opt.Timeout = 15 * time.Minute
	}
	if err := WaitReady(ctx, &s, log, opt.Timeout); err != nil {
		return res, fmt.Errorf("%w. See the logs with: %s", err, inst.LogsHint())
	}
	inst.checkExternal(ctx, &s, res, log)
	running := runningVersion(ctx, &s)
	if running == "" {
		running = s.OcisTag
	}
	inst.Env.Set(installedKey, running, "Set by the installer: the oCIS version that runs now.")
	if err := writeFile(filepath.Join(inst.Dir, ".env"), inst.Env.Bytes(), 0o600); err != nil {
		return res, err
	}
	return res, inst.markComplete(first)
}

func (inst *Installation) markComplete(first bool) error {
	if !first {
		return nil
	}
	inst.Env.Set(setupCompleteKey, "true", "Set by the installer after the first successful start.")
	return writeFile(filepath.Join(inst.Dir, ".env"), inst.Env.Bytes(), 0o600)
}

const setupCompleteKey = "SETUP_COMPLETE"

// endpoint is something WaitReady waits for.
type endpoint struct {
	name   string
	url    string
	port   int
	direct bool // plain HTTP on 127.0.0.1, behind an external web server
}

func readyEndpoints(s *Settings) []endpoint {
	// each service once: its public address and port, and its local port
	// behind an external web server
	type service struct {
		name, url, path string
		port, local     int
	}
	svcs := []service{{"oCIS", s.URL(), "/status.php", s.HTTPSPort, localOcisPort}}
	if s.Keycloak {
		svcs = append(svcs, service{"Keycloak", s.KeycloakURL(), "/realms/oCIS/.well-known/openid-configuration", s.KeycloakPort, localKeycloakPort})
	}
	switch s.Office {
	case OfficeCollabora:
		svcs = append(svcs, service{"Collabora", s.CollaboraURL(), "/hosting/discovery", s.CollaboraPort, localCollaboraPort})
	case OfficeOnlyOffice:
		svcs = append(svcs, service{"OnlyOffice", s.OnlyOfficeURL(), "/hosting/discovery", s.OnlyOfficePort, localOnlyOfficePort})
	}
	eps := make([]endpoint, 0, len(svcs))
	for _, sv := range svcs {
		if s.External() {
			eps = append(eps, endpoint{sv.name, fmt.Sprintf("http://127.0.0.1:%d%s", sv.local, sv.path), sv.local, true})
		} else {
			eps = append(eps, endpoint{sv.name, sv.url + sv.path, sv.port, false})
		}
	}
	return eps
}

// localClient talks to Traefik on this machine, whatever DNS says, so the
// check works before DNS has spread and from inside a NAT.
func localClient(s *Settings, port int) *http.Client {
	tlsCfg := &tls.Config{InsecureSkipVerify: s.Insecure()} //nolint:gosec // self-signed mode only
	if !s.IsIP() {
		tlsCfg.ServerName = s.Domain
	}
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
			},
		},
	}
}

// WaitReady waits until every enabled service answers through Traefik.
func WaitReady(ctx context.Context, s *Settings, log Logger, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	start := time.Now()
	for _, ep := range readyEndpoints(s) {
		log("Waiting for %s at %s", ep.name, strings.TrimSuffix(ep.url, "/status.php"))
		client := localClient(s, ep.port)
		if ep.direct {
			client = &http.Client{Timeout: 10 * time.Second}
		}
		lastReport := time.Now()
		var lastErr string
		for {
			status, _, err := probe(ctx, client, ep.url)
			if err == nil && status == http.StatusOK {
				log("  %s is ready", ep.name)
				break
			}
			msg := fmt.Sprintf("HTTP %d", status)
			if err != nil {
				msg = err.Error()
				if strings.Contains(msg, "certificate") && s.TLS == TLSLetsEncrypt {
					msg = "waiting for the Let's Encrypt certificate"
				}
			}
			lastErr = msg
			if time.Now().After(deadline) {
				return fmt.Errorf("%s did not become ready within %s (last result: %s)", ep.name, timeout, lastErr)
			}
			if time.Since(lastReport) > 30*time.Second {
				log("  still starting after %s (%s)", time.Since(start).Round(time.Second), lastErr)
				lastReport = time.Now()
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(3 * time.Second):
			}
		}
	}
	return nil
}

// probe GETs url and returns the status and up to 1 MB of the answer. All
// checks of our own services go through it, so timeouts come from client
// and the status handling stays in one place.
func probe(ctx context.Context, client *http.Client, url string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

// ocisStatusURL is how this computer reaches oCIS's status.php: through
// Traefik, or directly behind an external web server.
func ocisStatusURL(s *Settings) (*http.Client, string) {
	if s.External() {
		return &http.Client{Timeout: 10 * time.Second}, fmt.Sprintf("http://127.0.0.1:%d/status.php", localOcisPort)
	}
	return localClient(s, s.HTTPSPort), s.URL() + "/status.php"
}

// Backup saves oCIS's configuration folder (secrets, keys) to backups/.
func (inst *Installation) Backup(ctx context.Context, log Logger) (string, error) {
	cfg := filepath.Join(resolveDataDir(inst.Dir, &inst.Settings), "ocis-config")
	if !fileExists(cfg) {
		return "", nil
	}
	backups := filepath.Join(inst.Dir, "backups")
	if err := os.MkdirAll(backups, 0o700); err != nil {
		return "", err
	}
	name := "ocis-config-" + time.Now().Format("20060102-150405") + ".tar.gz"
	log("Backing up the oCIS configuration to backups/%s", name)
	if inst.Settings.Runtime == RuntimeBinary {
		dst := filepath.Join(backups, name)
		return dst, tarGzDir(cfg, dst)
	}
	// the files belong to the container user, so archive them from a container
	out, err := dockerOutput(ctx, inst.Dir, "run", "--rm",
		"-v", cfg+":/src:ro", "-v", backups+":/dst",
		"alpine:3", "sh", "-c", `tar czf "/dst/$0" -C /src . && chown "$1" "/dst/$0" && chmod 600 "/dst/$0"`,
		name, fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
	if err != nil {
		return "", fmt.Errorf("backup failed: %v: %s", err, out)
	}
	return filepath.Join(backups, name), nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// LogsHint tells the user how to look at the logs.
func (inst *Installation) LogsHint() string {
	if inst.Settings.Runtime == RuntimeBinary {
		if mgr, err := newServiceManager(inst.Dir); err == nil {
			return mgr.logsHint()
		}
	}
	return "cd " + shellQuote(inst.Dir) + " && docker compose logs ocis traefik"
}

// checkExternal tries the public address through the user's web server and
// tells the user what is left to do.
func (inst *Installation) checkExternal(ctx context.Context, s *Settings, res *Result, log Logger) {
	if !s.External() {
		return
	}
	res.NginxConfig = filepath.Join(inst.Dir, nginxFile)
	if now, err := os.ReadFile(res.NginxConfig); err == nil && inst.hadNginx && !bytes.Equal(now, inst.nginxBefore) {
		res.NginxChanged = true
		log("The nginx configuration changed - copy %s to nginx again", res.NginxConfig)
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: s.Insecure()}, //nolint:gosec // only with a self-signed web server certificate
	}}
	// a request from this server to the public address: it only succeeds if
	// the web server accepts it with a working certificate and forwards it to
	// oCIS (it cannot tell whether a firewall blocks visitors from outside)
	log("Checking %s through your web server", s.URL())
	if reason := probeThrough(ctx, client, s.URL()+"/status.php", "productversion"); reason != "" {
		log("  not reachable yet (%s) - set up your web server next", reason)
		return
	}
	res.Reachable = true
	log("  reachable")

	office := map[string]string{OfficeCollabora: "Collabora", OfficeOnlyOffice: "OnlyOffice"}[s.Office]
	if office == "" {
		return
	}
	officeURL := s.CollaboraURL()
	if s.Office == OfficeOnlyOffice {
		officeURL = s.OnlyOfficeURL()
	}
	log("Checking %s at %s through your web server", office, officeURL)
	if reason := probeThrough(ctx, client, officeURL+"/hosting/discovery", "wopi-discovery"); reason != "" {
		log("  not reachable (%s)", reason)
		res.Reachable = false
		res.Notes = append(res.Notes, fmt.Sprintf("%s is not reachable through your web server at %s (%s), so documents do not open. Make sure nginx has the %s block from %s (copy the file again and reload nginx), then run 'ocis-installer apply' again.", office, officeURL, reason, office, res.NginxConfig))
		return
	}
	log("  reachable")
	// the office connector looks up the office suite through the web server
	// only when it starts; restart it now that this works
	if s.Runtime == RuntimeDocker {
		svc := map[string]string{OfficeCollabora: "collaboration", OfficeOnlyOffice: "collaboration-oo"}[s.Office]
		log("Restarting the office connector")
		if err := compose(ctx, inst.Dir, log, "restart", svc); err != nil {
			log("  %v", err)
		}
	}
}

// probeThrough fetches url and returns why it failed, or "" when the answer
// is HTTP 200 and contains want (so it really came from the right service).
func probeThrough(ctx context.Context, client *http.Client, url, want string) string {
	status, body, err := probe(ctx, client, url)
	switch {
	case err != nil:
		return err.Error()
	case status != http.StatusOK:
		return fmt.Sprintf("HTTP %d", status)
	case !strings.Contains(string(body), want):
		return "the answer does not come from the expected service - check that nginx forwards to the right local port"
	}
	return ""
}

// installedVersion is the oCIS version that runs now ("" if unknown).
func installedVersion(e *EnvFile) string {
	if v, _ := e.Get(installedKey); v != "" {
		return v
	}
	v, _ := e.Get(oldInstalledKey)
	return v
}

// resolveVersion picks the oCIS version for the chosen channel. It asks
// GitHub only when needed: on the first installation, on update, when the
// channel changed, or when no exact version is set yet.
func (inst *Installation) resolveVersion(ctx context.Context, s *Settings, prev Settings, log Logger, update bool) error {
	current, stale := s.OcisTag, prev.OcisTag
	if s.Runtime == RuntimeBinary {
		current, stale = s.OcisVersion, prev.OcisVersion
	}
	if s.Runtime == RuntimeDocker && s.OcisImage != stableImage && s.OcisImage != rollingImage {
		return nil // a custom image is managed by hand
	}
	installed := installedVersion(inst.Env)
	if s.Channel == ChannelLatest {
		// the daily development build; "update" pulls the newest one
		if s.OcisImage != rollingImage || s.OcisTag != "latest" {
			log("oCIS version: newest development build (%s:latest)", rollingImage)
		}
		s.OcisImage, s.OcisTag = rollingImage, "latest"
		return nil
	}
	if s.OcisImage == rollingImage { // back from latest to stable
		s.OcisImage, current = stableImage, ""
	}
	cv, exact := parseVersion(current)
	iv, ok := parseVersion(installed)
	if inst.Existing && prev.Runtime != s.Runtime && current == stale && exact && ok && cv.less(iv) {
		// this runtime's version is from before the other runtime was
		// updated: continue with the version that runs now
		log("oCIS version: %s (as installed)", installed)
		current, cv = installed, iv
		if s.Runtime == RuntimeBinary {
			s.OcisVersion = current
		} else {
			s.OcisTag = current
		}
	}
	if exact && ok && cv.less(iv) {
		return fmt.Errorf("oCIS %s is older than the installed %s - oCIS cannot go back to an older version", current, installed)
	}
	if !update && exact && inst.Existing && prev.Channel == s.Channel {
		return nil
	}
	releases, err := inst.stableReleases(ctx)
	if err != nil {
		if exact {
			log("Could not check for oCIS versions (%v) - keeping %s", err, current)
			return nil
		}
		return err
	}
	v, err := pickVersion(releases, s.Channel, installed)
	if err != nil {
		return err
	}
	if v != current {
		log("oCIS version: %s (%s)", v, s.Channel)
	}
	if s.Channel == ChannelStable {
		if nm := newerMajor(releases, v); nm != "" {
			log("Note: oCIS %s is available. Updates stay on version %s.x; read the release notes before switching to a new major version.", nm, strings.SplitN(v, ".", 2)[0])
		}
	}
	if s.Runtime == RuntimeBinary {
		s.OcisVersion = v
	} else {
		s.OcisTag = v
	}
	return nil
}

// runningVersion asks the running oCIS for its version ("" if unknown).
func runningVersion(ctx context.Context, s *Settings) string {
	client, url := ocisStatusURL(s)
	status, body, err := probe(ctx, client, url)
	if err != nil || status != http.StatusOK {
		return ""
	}
	var st struct {
		Version string `json:"productversion"`
	}
	if json.Unmarshal(body, &st) != nil {
		return ""
	}
	return st.Version
}

// webServerCert describes the certificate the user's web server presents.
type webServerCert int

const (
	certUnknown   webServerCert = iota // no answer yet, e.g. nginx not set up
	certTrusted                        // e.g. Let's Encrypt: browsers do not warn
	certOwn                            // made by the user: browsers warn
	certWrongName                      // for another name: nginx serves the wrong site
)

// checkWebServerCert connects to the public address and checks the
// certificate the way a browser does.
func checkWebServerCert(ctx context.Context, s *Settings) (webServerCert, string) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, s.URL()+"/", nil)
	if err != nil {
		return certUnknown, err.Error()
	}
	resp, err := (&http.Client{}).Do(req)
	if err == nil {
		resp.Body.Close()
		return certTrusted, ""
	}
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	switch {
	case errors.As(err, &unknown):
		return certOwn, ""
	case errors.As(err, &hostname):
		return certWrongName, hostname.Error()
	}
	return certUnknown, err.Error()
}

// detectWebServerCert decides whether oCIS must trust the web server's own
// certificate, so users do not have to know what kind of certificate they
// have. Without an answer the previous setting stays.
func detectWebServerCert(ctx context.Context, s *Settings, log Logger) {
	kind, detail := checkWebServerCert(ctx, s)
	switch kind {
	case certTrusted:
		if s.ExternalSelfSigned {
			log("Your web server now has a certificate that browsers trust")
		}
		s.ExternalSelfSigned = false
	case certOwn:
		if !s.ExternalSelfSigned {
			log("Your web server uses its own certificate (not from Let's Encrypt or another provider): browsers will warn about it, and oCIS is set up to trust it")
		}
		s.ExternalSelfSigned = true
	case certWrongName:
		log("Warning: your web server answers %s with a certificate for another name (%s) - nginx probably serves a different site there", s.URL(), detail)
	}
}
