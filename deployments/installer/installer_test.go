package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestEnvFileKeepsUserContent(t *testing.T) {
	in := "# my comment\nCUSTOM=keep me\nOCIS_DOMAIN=old.example.com\n"
	e := ParseEnv([]byte(in))
	e.Set("OCIS_DOMAIN", "new.example.com", "ignored, key exists")
	e.Set("NEW_KEY", "with space $HOME", "added")
	out := string(e.Bytes())
	for _, want := range []string{"# my comment\n", "CUSTOM=keep me\n", "OCIS_DOMAIN=new.example.com\n", "# added\nNEW_KEY=\"with space \\$HOME\"\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ignored") {
		t.Error("comment added for an existing key")
	}
	re := ParseEnv([]byte(out))
	if v, _ := re.Get("NEW_KEY"); v != "with space $HOME" {
		t.Errorf("round trip: got %q", v)
	}
	if v, _ := re.Get("CUSTOM"); v != "keep me" {
		t.Errorf("unquoted value: got %q", v)
	}
}

func TestEnvQuoting(t *testing.T) {
	for _, v := range trickyEnvValues {
		e := ParseEnv(nil)
		e.Set("K", v, "")
		got, ok := ParseEnv(e.Bytes()).Get("K")
		if !ok || got != v {
			t.Errorf("value %q came back as %q", v, got)
		}
	}
}

var trickyEnvValues = []string{"plain", "it's", `a\b`, "x # y", "ownCloud <noreply@x.org>", "", `pw\`, `a\'b\`, `x"$y\`, "${HOME}", "$$", `\$x`}

// docker compose must read every value back exactly as written
func TestEnvQuotingDockerCompose(t *testing.T) {
	if out, err := exec.Command("docker", "compose", "version").CombinedOutput(); err != nil {
		t.Skipf("docker compose not available: %s", out)
	}
	dir := t.TempDir()
	e := ParseEnv(nil)
	var compose strings.Builder
	compose.WriteString("services:\n  x:\n    image: alpine\n    environment:\n")
	for i, v := range trickyEnvValues {
		e.Set(fmt.Sprintf("V%d", i), v, "")
		fmt.Fprintf(&compose, "      V%d: ${V%d}\n", i, i)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), e.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yml"), []byte(compose.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("docker", "compose", "config", "--format", "json")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config: %v\n%s", err, out)
	}
	var cfg struct {
		Services map[string]struct {
			Environment map[string]string
		}
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	for i, v := range trickyEnvValues {
		// compose escapes a literal $ as $$ in its rendered output
		if got := strings.ReplaceAll(cfg.Services["x"].Environment[fmt.Sprintf("V%d", i)], "$$", "$"); got != v {
			t.Errorf("value %q came back from docker compose as %q", v, got)
		}
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.TLS, s.Office, s.Vault, s.SMTPHost = "cloud.example.com", TLSLetsEncrypt, OfficeOnlyOffice, true, "smtp.example.com"
	s.Normalize()
	s.FillSecrets()
	e := ParseEnv(nil)
	s.SaveTo(e)
	got, err := LoadSettings(ParseEnv(e.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got != s {
		t.Errorf("round trip mismatch:\n got %+v\nwant %+v", got, s)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		mod     func(*Settings)
		wantErr string
	}{
		{"local ip ok", func(s *Settings) { s.Domain = "192.168.1.10" }, ""},
		{"local name ok", func(s *Settings) { s.Domain = "ocis.localhost" }, ""},
		{"pasted url", func(s *Settings) { s.Domain = "https://Cloud.Example.com/"; s.TLS = TLSLetsEncrypt }, ""},
		{"localhost", func(s *Settings) { s.Domain = "localhost" }, "containers"},
		{"le with ip", func(s *Settings) { s.Domain = "1.2.3.4"; s.TLS = TLSLetsEncrypt }, "domain name"},
		{"le with .local", func(s *Settings) { s.Domain = "nas.local"; s.TLS = TLSLetsEncrypt }, "public domain"},
		{"le needs port 80", func(s *Settings) { s.Domain = "a.example.com"; s.TLS = TLSLetsEncrypt; s.HTTPPort = 8080 }, "HTTP_PORT=80"},
		{"bad domain", func(s *Settings) { s.Domain = "bad_domain!" }, "not a valid domain"},
		{"port clash", func(s *Settings) { s.Domain = "x.test"; s.Office = OfficeCollabora; s.CollaboraPort = 443 }, "both use port 443"},
		{"bad smtp encryption", func(s *Settings) { s.Domain = "x.test"; s.SMTPHost = "m"; s.SMTPEncryption = "x" }, "SMTP_ENCRYPTION"},
		{"bad edit link", func(s *Settings) { s.Domain = "x.test"; s.AccountEditLink = "example.com" }, "full URL"},
		{"vault forces keycloak", func(s *Settings) { s.Domain = "x.test"; s.Vault = true }, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := DefaultSettings()
			c.mod(&s)
			s.Normalize()
			err := s.Validate()
			switch {
			case c.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Fatalf("want error containing %q, got %v", c.wantErr, err)
			}
		})
	}
}

func TestURLs(t *testing.T) {
	s := DefaultSettings()
	s.Domain = "cloud.example.com"
	if s.URL() != "https://cloud.example.com" {
		t.Error(s.URL())
	}
	s.HTTPSPort = 9443
	if s.URL() != "https://cloud.example.com:9443" || s.CollaboraURL() != "https://cloud.example.com:9980" {
		t.Error(s.URL(), s.CollaboraURL())
	}
	s.Keycloak = true
	if s.EditLink() != "https://cloud.example.com:8443/realms/oCIS/account" {
		t.Error(s.EditLink())
	}
	s.AccountEditLink = "https://id.example.com"
	if s.EditLink() != "https://id.example.com" {
		t.Error("explicit link should win")
	}
}

// combos covers every feature in both Traefik modes and both TLS modes.
func combos() map[string]Settings {
	base := DefaultSettings()
	base.Domain = "cloud.example.com"
	base.FillSecrets()
	out := map[string]Settings{}
	for _, proxy := range []string{ProxyFile, ProxyDocker} {
		for _, tls := range []string{TLSLetsEncrypt, TLSSelfSigned} {
			minimal := base
			minimal.Proxy, minimal.TLS = proxy, tls
			out[proxy+"-"+tls+"-minimal"] = minimal
			for _, office := range []string{OfficeCollabora, OfficeOnlyOffice} {
				full := minimal
				full.Office, full.Search, full.Antivirus, full.Vault = office, true, true, true
				full.SMTPHost, full.SMTPUsername = "smtp.example.com", "me"
				full.Normalize()
				out[proxy+"-"+tls+"-full-"+office] = full
			}
		}
	}
	for _, office := range []string{OfficeNone, OfficeCollabora, OfficeOnlyOffice} {
		ext := base
		ext.TLS, ext.Office = TLSExternal, office
		if office != OfficeNone {
			ext.Vault, ext.Search, ext.Antivirus = true, true, true
			ext.Normalize()
		}
		out["external-"+office] = ext
	}
	ip := base
	ip.Domain = "192.168.1.20"
	ip.Office = OfficeCollabora
	out["ip-collabora"] = ip
	return out
}

func TestRenderAllCombinations(t *testing.T) {
	for name, s := range combos() {
		t.Run(name, func(t *testing.T) {
			if err := s.Validate(); err != nil {
				t.Fatal(err)
			}
			st := BuildStack(&s, "ocis")
			compose := RenderCompose(st)
			static := RenderTraefikStatic(st)
			dynamic := RenderTraefikDynamic(st)

			if strings.Contains(compose, s.AdminPassword) {
				t.Error("secret leaked into docker-compose.yml")
			}
			if s.External() {
				if strings.Contains(compose, "\n  traefik:\n") || strings.Contains(compose, "docker.sock") {
					t.Error("traefik in external mode")
				}
				for _, p := range s.localPorts() {
					if !strings.Contains(compose, fmt.Sprintf(`"127.0.0.1:%d:`, p.port)) {
						t.Errorf("%s not published on 127.0.0.1:%d", p.name, p.port)
					}
				}
				if !strings.Contains(compose, `"cloud.example.com:host-gateway"`) {
					t.Error("extra_hosts missing")
				}
				if strings.Contains(compose, netCollabora) {
					t.Error("separate collabora network behind a web server")
				}
				return
			}
			socket := strings.Contains(compose, "docker.sock")
			if socket != (s.Proxy == ProxyDocker) {
				t.Errorf("docker socket mounted=%v for proxy %s", socket, s.Proxy)
			}
			if s.Proxy == ProxyDocker && !strings.Contains(compose, "traefik.http.routers.ocis.rule") {
				t.Error("labels missing in docker mode")
			}
			if s.Proxy == ProxyFile && strings.Contains(compose, "traefik.enable") {
				t.Error("labels present in file mode")
			}
			le := strings.Contains(static, "certificatesResolvers")
			if le != (s.TLS == TLSLetsEncrypt) {
				t.Errorf("acme resolver=%v for tls %s", le, s.TLS)
			}
			if s.TLS == TLSLetsEncrypt && s.Proxy == ProxyFile && !strings.Contains(dynamic, "certResolver: letsencrypt") {
				t.Error("routers do not use the resolver")
			}
			for _, r := range st.Routes {
				if !strings.Contains(static, "  "+r.EntryPoint+":\n") {
					t.Errorf("entry point %s missing", r.EntryPoint)
				}
			}
			for svc, want := range map[string]bool{
				"collabora:": s.Office == OfficeCollabora, "onlyoffice:": s.Office == OfficeOnlyOffice,
				"tika:": s.Search, "clamav:": s.Antivirus, "keycloak:": s.Keycloak, "storage-users-vault:": s.Vault,
			} {
				if got := strings.Contains(compose, "\n  "+svc+"\n"); got != want {
					t.Errorf("service %s present=%v, want %v", svc, got, want)
				}
			}
			if s.Vault && !strings.Contains(compose, "OCIS_MFA_ENABLED") {
				t.Error("vault without MFA")
			}
			if s.SMTPHost != "" && !strings.Contains(compose, `OCIS_ADD_RUN_SERVICES: "antivirus,notifications"`) {
				t.Error("notifications/antivirus services not started")
			}
		})
	}
}

// TestComposeConfigValid lets docker compose itself validate every combination.
func TestComposeConfigValid(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not installed")
	}
	if out, err := exec.Command("docker", "compose", "version").CombinedOutput(); err != nil {
		t.Skipf("docker compose not available: %s", out)
	}
	for name, s := range combos() {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			e := ParseEnv(nil)
			if _, err := WriteFiles(dir, &s, e); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("docker", "compose", "config", "--quiet")
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("docker compose config: %v\n%s", err, out)
			}
			if s.Office == OfficeCollabora {
				if b, err := os.ReadFile(filepath.Join(dir, "config/collabora/proof_key")); err != nil || !strings.Contains(string(b), "PRIVATE KEY") {
					t.Error("proof key missing")
				}
			}
			if st, _ := os.Stat(filepath.Join(dir, ".env")); st.Mode().Perm() != 0o600 {
				t.Errorf(".env mode %v", st.Mode().Perm())
			}
		})
	}
}

func TestRealm(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.HTTPSPort, s.AdminPassword = "cloud.example.com", 9443, "s3cret"
	raw, err := RenderRealm(&s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "ocis.owncloud.test") {
		t.Error("example domain left in realm")
	}
	if !strings.Contains(string(raw), "https://cloud.example.com:9443/") {
		t.Error("realm does not use our address")
	}
	var realm struct {
		Users []struct {
			Username    string           `json:"username"`
			Credentials []map[string]any `json:"credentials"`
		} `json:"users"`
	}
	if err := json.Unmarshal(raw, &realm); err != nil {
		t.Fatal(err)
	}
	if len(realm.Users) != 1 || realm.Users[0].Username != "admin" {
		t.Fatalf("demo users not removed: %+v", realm.Users)
	}
	if realm.Users[0].Credentials[0]["value"] != "s3cret" {
		t.Error("admin password not set")
	}
}

func TestWebWizardAuth(t *testing.T) {
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	w := NewWebWizard(inst, inst.Settings, ApplyOptions{}, func(string, ...any) {})
	srv := httptest.NewServer(w.Handler())
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	get := func(path string, cookie *http.Cookie) *http.Response {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if r := get("/", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("page without token: %d", r.StatusCode)
	}
	if r := get("/api/state", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("api without token: %d", r.StatusCode)
	}
	if r := get("/?token=wrong", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("wrong token: %d", r.StatusCode)
	}
	r := get("/?token="+w.token, nil)
	if r.StatusCode != http.StatusSeeOther || len(r.Cookies()) != 1 {
		t.Fatalf("valid token: %d %v", r.StatusCode, r.Cookies())
	}
	c := r.Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Error("cookie not HttpOnly/SameSite=Strict")
	}
	if r := get("/", c); r.StatusCode != http.StatusOK || !strings.Contains(r.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("page with cookie: %d", r.StatusCode)
	}
	if r := get("/api/state", c); r.StatusCode != http.StatusOK {
		t.Errorf("api with cookie: %d", r.StatusCode)
	}

	// SameSite cookies are also sent by pages on other ports of this host
	post := func(contentType string, header map[string]string) int {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/check", strings.NewReader("{}"))
		req.AddCookie(c)
		req.Header.Set("Content-Type", contentType)
		for k, v := range header {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post("text/plain", nil); code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain post (no CORS preflight): %d", code)
	}
	if code := post("application/json", map[string]string{"Origin": "http://localhost:3000"}); code != http.StatusForbidden {
		t.Errorf("post from another origin: %d", code)
	}
	if code := post("application/json", map[string]string{"Sec-Fetch-Site": "same-site"}); code != http.StatusForbidden {
		t.Errorf("post from a same-site page: %d", code)
	}
	if code := post("application/json", map[string]string{"Origin": srv.URL, "Sec-Fetch-Site": "same-origin"}); code == http.StatusForbidden || code == http.StatusUnsupportedMediaType {
		t.Errorf("post from the setup page itself: %d", code)
	}
}

func TestWebFormDoesNotLeakSecrets(t *testing.T) {
	s := DefaultSettings()
	s.SMTPPassword, s.AdminPassword = "mailpw", "adminpw"
	b, _ := json.Marshal(formFromSettings(&s))
	if strings.Contains(string(b), "mailpw") || strings.Contains(string(b), "adminpw") {
		t.Errorf("secret in form: %s", b)
	}
	// an empty password from the form keeps the stored one
	f := formFromSettings(&s)
	f.Mail, f.SMTPHost = true, "smtp.example.com"
	if got := f.apply(s, true); got.SMTPPassword != "mailpw" {
		t.Errorf("password dropped: %q", got.SMTPPassword)
	}
}

func TestVersionAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"2.24.0": true, "2.29.1-desktop.1": true, "2.23.9": false, "5.8.1": true, "1.29": false} {
		if versionAtLeast(v, 2, 24) != want {
			t.Errorf("%s: want %v", v, want)
		}
	}
}

func TestChecksRun(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.HTTPPort, s.HTTPSPort = "ocis.localhost", 18080, 18443
	res := RunChecks(context.Background(), t.TempDir(), &s)
	names := map[string]bool{}
	for _, r := range res {
		names[r.Name] = true
	}
	for _, want := range []string{"Docker", "Port 18080", "Port 18443", "Folder for your files", "Memory"} {
		if !names[want] {
			t.Errorf("check %q missing: %+v", want, res)
		}
	}
}

func TestFirstInstallUntilStarted(t *testing.T) {
	inst, err := OpenInstallation(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	s.Domain = "ocis.localhost"
	quiet := func(string, ...any) {}
	// files written but never started: still counts as first install,
	// and the password stays the same between runs
	var firstPW string
	for i := 0; i < 2; i++ {
		res, err := inst.Apply(context.Background(), s, quiet, ApplyOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if !res.FirstInstall || res.AdminPassword == "" {
			t.Fatalf("run %d: password not shown before the first successful start", i)
		}
		if i == 0 {
			firstPW = res.AdminPassword
		} else if res.AdminPassword != firstPW {
			t.Fatal("admin password changed between runs")
		}
	}
	// after a successful start: no longer the first install, but the initial
	// password is still shown, so users who run the wizard again can find it
	inst.Env.Set(setupCompleteKey, "true", "")
	res, err := inst.Apply(context.Background(), s, quiet, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.FirstInstall || res.AdminPassword != firstPW {
		t.Fatalf("later run: first=%v password=%q", res.FirstInstall, res.AdminPassword)
	}
}

func TestBinaryRuntimeValidation(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.Runtime = "localhost", RuntimeBinary
	s.SMTPHost = "smtp.example.com"
	s.Normalize()
	if err := s.Validate(); err != nil {
		t.Fatalf("basic binary setup should be valid: %v", err)
	}
	s.Office, s.Antivirus = OfficeCollabora, true
	err := s.Validate()
	if err == nil || !strings.Contains(err.Error(), "office editing, antivirus need Docker") {
		t.Fatalf("want docker-only error, got %v", err)
	}
}

func TestBinaryTraefikAndEnv(t *testing.T) {
	dir := t.TempDir()
	s := DefaultSettings()
	s.Domain, s.Runtime, s.TLS, s.Email = "cloud.example.com", RuntimeBinary, TLSLetsEncrypt, "me@example.com"
	s.AdminPassword = "pw"
	p := pathsFor(dir, &s)
	st := binaryStack(&s, p)
	static, dynamic := RenderTraefikStatic(st), RenderTraefikDynamic(st)
	for _, want := range []string{filepath.Join(p.traefikDir, "dynamic.yml"), filepath.Join(p.certs, "acme.json"), "certificatesResolvers"} {
		if !strings.Contains(static, want) {
			t.Errorf("static config missing %q:\n%s", want, static)
		}
	}
	if !strings.Contains(dynamic, `url: "http://127.0.0.1:9200"`) || strings.Contains(static, "docker.sock") {
		t.Errorf("binary routing wrong:\n%s", dynamic)
	}
	// ocis.env from the user is merged, managed values win
	if err := os.WriteFile(filepath.Join(dir, "ocis.env"), []byte("OCIS_LOG_LEVEL=debug\nPROXY_TLS=true\nMY_VAR='x y'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, kv := range mergedEnv(dir, binaryEnv(&s, p)) {
		env[kv.K] = kv.V
	}
	if env["MY_VAR"] != "x y" || env["PROXY_TLS"] != "false" || env["OCIS_LOG_LEVEL"] != "info" {
		t.Errorf("merge: %v", env)
	}
	if env["OCIS_CONFIG_DIR"] != p.config || env["PROXY_HTTP_ADDR"] != "127.0.0.1:9200" || env["OCIS_URL"] != "https://cloud.example.com" {
		t.Errorf("managed env: %v", env)
	}
}

func TestLaunchdPlist(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(t.TempDir(), "my cloud")
	s := DefaultSettings()
	s.Domain, s.Runtime, s.AdminPassword = "localhost", RuntimeBinary, `a<b&"c`
	p := pathsFor(dir, &s)
	m := &launchdManager{project: ProjectName(dir)}
	if err := m.install(context.Background(), binaryServices(&s, p), binaryEnv(&s, p), p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(m.plist("ocis"))
	if err != nil {
		t.Fatal(err)
	}
	plist := string(raw)
	if !strings.Contains(plist, "a&lt;b&amp;&#34;c") || !strings.Contains(plist, "<key>KeepAlive</key><true/>") {
		t.Errorf("plist not escaped or not kept alive:\n%s", plist)
	}
	if st, _ := os.Stat(m.plist("ocis")); st.Mode().Perm() != 0o600 {
		t.Errorf("plist with secrets has mode %v", st.Mode().Perm())
	}
}

func TestSystemdQuote(t *testing.T) {
	// checked against systemd 252: EnvironmentFile= takes \$ for a literal $
	// and leaves $$ as two characters, ExecStart= needs $$ and %%
	if got := envFileQuote(`a "b" $c \d`); got != `"a \"b\" \$c \\d"` {
		t.Error(got)
	}
	if got := execQuote(`a "b" $c \d 50%`); got != `"a \"b\" $$c \\d 50%%"` {
		t.Error(got)
	}
}

func TestNginxConfig(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.TLS, s.Office, s.Vault = "cloud.example.com", TLSExternal, OfficeCollabora, true
	s.Normalize()
	conf := RenderNginx(&s, "/opt/ocis")
	for _, want := range []string{
		"listen 443 ssl;", "proxy_pass http://127.0.0.1:9200;",
		"listen 9980 ssl;", "proxy_pass http://127.0.0.1:19980;",
		"listen 8443 ssl;", "proxy_pass http://127.0.0.1:18080;",
		"client_max_body_size 0;", "proxy_set_header Upgrade $http_upgrade;",
		"server_name cloud.example.com;", "/etc/letsencrypt/live/cloud.example.com/fullchain.pem",
		"return 301 https://", "sudo cp /opt/ocis/nginx-ocis.conf /etc/nginx/conf.d/ocis.conf",
	} {
		if !strings.Contains(conf, want) {
			t.Errorf("nginx config missing %q", want)
		}
	}
	if s.URL() != "https://cloud.example.com" {
		t.Error(s.URL())
	}
	// a web server on another port: no http redirect block, address with port
	s.HTTPSPort = 8443
	s.Vault, s.Keycloak = false, false
	if strings.Contains(RenderNginx(&s, "/opt/ocis"), "return 301") || s.URL() != "https://cloud.example.com:8443" {
		t.Error("custom port handling")
	}
}

func TestExternalBinaryHasNoTraefik(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.TLS, s.Runtime = "cloud.example.com", TLSExternal, RuntimeBinary
	svcs := binaryServices(&s, pathsFor(t.TempDir(), &s))
	if len(svcs) != 1 || svcs[0].name != "ocis" {
		t.Errorf("services: %+v", svcs)
	}
}

// Containers bind-mount single config files; replacing such a file (new
// inode) leaves the container with a stale or missing file.
func TestMountedFilesKeepTheirInode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coolwsd.xml")
	inode := func() uint64 {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return st.Sys().(*syscall.Stat_t).Ino
	}
	if changed, err := writeMounted(path, []byte("a"), 0o644); err != nil || !changed {
		t.Fatalf("first write: %v %v", changed, err)
	}
	before := inode()
	if changed, _ := writeMounted(path, []byte("a"), 0o644); changed {
		t.Error("unchanged content reported as changed")
	}
	if changed, _ := writeMounted(path, []byte("b"), 0o644); !changed {
		t.Error("change not reported")
	}
	if inode() != before {
		t.Error("file was replaced instead of overwritten in place")
	}
	if b, _ := os.ReadFile(path); string(b) != "b" {
		t.Errorf("content %q", b)
	}
}

// the releases on GitHub when this was written
var testReleases = []release{
	{"8.2.4", false}, {"8.0.11", false}, {"9.0.0-rc.3", true}, {"9.0.0-rc.2", true},
	{"8.2.3", false}, {"8.0.10", false}, {"9.0.0-rc.10", true}, {"7.3.1", false},
}

func TestPickVersion(t *testing.T) {
	cases := []struct {
		channel, installed, want, wantErr string
		rels                              []release
	}{
		{ChannelStable, "", "8.2.4", "", testReleases},
		{ChannelStable, "8.0.10", "8.2.4", "", testReleases}, // newest 8.x, never 9
		{ChannelStable, "7.3.0", "7.3.1", "", testReleases},  // stays on 7.x
		// a development build of 9.0 is newer than any 8.x release
		{ChannelStable, "9.0.0+be71fb46", "", "cannot go back", testReleases},
		{ChannelStable, "9.0.0-rc.3", "", "cannot go back", testReleases}, // no downgrade
		// once 9.0.0 is out, stable on a release candidate moves to it
		{ChannelStable, "9.0.0-rc.3", "9.0.0", "", append([]release{{"9.0.0", false}}, testReleases...)},
		// the older major is not in the list (any more): not "newer than"
		{ChannelStable, "6.6.1", "", "no stable release of oCIS 6.x", testReleases},
		// a release candidate of an older major stays on that major
		{ChannelStable, "7.0.0-rc.1", "7.3.1", "", testReleases},
	}
	for _, c := range cases {
		got, err := pickVersion(c.rels, c.channel, c.installed)
		switch {
		case c.wantErr != "":
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s from %q: want error %q, got %q %v", c.channel, c.installed, c.wantErr, got, err)
			}
		case err != nil || got != c.want:
			t.Errorf("%s from %q: got %q %v, want %q", c.channel, c.installed, got, err, c.want)
		}
	}
	if nm := newerMajor(testReleases, "7.3.1"); nm != "8.2.4" {
		t.Errorf("newer major: %q", nm)
	}
	if nm := newerMajor(testReleases, "8.2.4"); nm != "" {
		t.Errorf("release candidates are not a newer stable major: %q", nm)
	}
}

func TestResolveVersionOnlyWhenNeeded(t *testing.T) {
	calls := 0
	old := fetchReleases
	fetchReleases = func(context.Context) ([]release, error) { calls++; return testReleases, nil }
	defer func() { fetchReleases = old }()
	quiet := func(string, ...any) {}

	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil)}
	s := DefaultSettings()
	if err := inst.resolveVersion(context.Background(), &s, s, quiet, false); err != nil || s.OcisTag != "8.2.4" {
		t.Fatalf("new install: %q %v", s.OcisTag, err)
	}
	// existing installation with an exact version: no lookup, no change
	inst.Existing = true
	inst.Env.Set(installedKey, "8.2.4", "")
	if err := inst.resolveVersion(context.Background(), &s, s, quiet, false); err != nil || calls != 1 {
		t.Fatalf("looked up again without need (%d calls)", calls)
	}
	// an older exact version set by hand is refused, even without a lookup
	older := s
	older.OcisTag = "8.2.3"
	if err := inst.resolveVersion(context.Background(), &older, s, quiet, false); err == nil || !strings.Contains(err.Error(), "older") {
		t.Fatalf("downgrade to an exact older version: %v", err)
	}
	older.Runtime, older.OcisVersion = RuntimeBinary, "7.0.0"
	if err := inst.resolveVersion(context.Background(), &older, s, quiet, false); err == nil {
		t.Fatal("binary runtime: downgrade to an exact older version was allowed")
	}
	// switching to latest uses the daily development build
	prev := s
	s.Channel = ChannelLatest
	if err := inst.resolveVersion(context.Background(), &s, prev, quiet, false); err != nil || s.OcisImage != rollingImage || s.OcisTag != "latest" {
		t.Fatalf("switch to latest: %s:%s %v", s.OcisImage, s.OcisTag, err)
	}
	// and back to stable is refused once the development build runs
	inst.Env.Set(installedKey, "9.0.0+be71fb46", "")
	prev = s
	s.Channel = ChannelStable
	if err := inst.resolveVersion(context.Background(), &s, prev, quiet, false); err == nil {
		t.Fatal("downgrade to stable was allowed")
	}
}

func TestLatestNeedsDocker(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.Runtime, s.Channel = "localhost", RuntimeBinary, ChannelLatest
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "only available with Docker") {
		t.Fatalf("got %v", err)
	}
}

func TestRemovableMountPath(t *testing.T) {
	for p, want := range map[string]bool{"/mnt/bigdisk/ocis": true, "/media/usb": true, "/mnt": false, "/opt/ocis": false, "/mntx/a": false} {
		if isRemovableMountPath(p) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
	// a folder in the temp dir is on some filesystem; just make sure it is found
	if _, ok := sameFilesystemAsRoot(filepath.Join(t.TempDir(), "not", "there", "yet")); !ok {
		t.Error("nearest existing parent not found")
	}
}

func TestDataDirTilde(t *testing.T) {
	home, _ := os.UserHomeDir()
	s := DefaultSettings()
	s.DataDir = "~/cloud-files"
	s.Normalize()
	if s.DataDir != filepath.Join(home, "cloud-files") {
		t.Error(s.DataDir)
	}
}

// docker compose reads a bare relative path as a named volume
func TestDataDirRelative(t *testing.T) {
	for in, want := range map[string]string{
		"mydata": "./mydata", "my data/files": "./my data/files", "./data": "./data",
		"../shared": "../shared", "/srv/files": "/srv/files", ".": ".",
	} {
		s := DefaultSettings()
		s.DataDir = in
		s.Normalize()
		if s.DataDir != want {
			t.Errorf("%q became %q, want %q", in, s.DataDir, want)
		}
	}
}

func TestProbeThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/status.php":
			fmt.Fprint(w, `{"installed":true,"productversion":"8.2.4"}`)
		case "/other":
			fmt.Fprint(w, "<html>some other website</html>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := srv.Client()
	if r := probeThrough(context.Background(), c, srv.URL+"/status.php", "productversion"); r != "" {
		t.Error(r)
	}
	if r := probeThrough(context.Background(), c, srv.URL+"/other", "productversion"); !strings.Contains(r, "expected service") {
		t.Errorf("another site was taken for oCIS: %q", r)
	}
	if r := probeThrough(context.Background(), c, srv.URL+"/missing", "productversion"); r != "HTTP 404" {
		t.Error(r)
	}
}

func TestNginxChangedIsReported(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, nginxFile)
	os.WriteFile(path, []byte("old"), 0o644)
	inst := &Installation{Dir: dir, nginxBefore: []byte("old"), hadNginx: true}
	os.WriteFile(path, []byte("new with collabora"), 0o644)
	s := DefaultSettings()
	s.Domain, s.TLS, s.HTTPSPort = "localhost", TLSExternal, 1 // nothing listens: fails fast
	res := &Result{}
	inst.checkExternal(context.Background(), &s, res, func(string, ...any) {})
	if !res.NginxChanged || res.Reachable || res.NginxConfig != path {
		t.Errorf("%+v", res)
	}
}

func TestDetectWebServerCert(t *testing.T) {
	// a web server with its own certificate, like a self-made one on nginx
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	port, _ := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	s := DefaultSettings()
	s.Domain, s.TLS, s.HTTPSPort = "127.0.0.1", TLSExternal, port
	if kind, _ := checkWebServerCert(context.Background(), &s); kind != certOwn {
		t.Fatalf("own certificate not detected: %v", kind)
	}
	detectWebServerCert(context.Background(), &s, func(string, ...any) {})
	if !s.ExternalSelfSigned || !s.Insecure() {
		t.Error("oCIS not set up to trust the own certificate")
	}
	// nothing answers: keep the previous setting
	srv.Close()
	detectWebServerCert(context.Background(), &s, func(string, ...any) {})
	if !s.ExternalSelfSigned {
		t.Error("setting changed without an answer")
	}
}

func TestRealmNeverImportsSecretPlaceholders(t *testing.T) {
	raw, err := assets.ReadFile("assets/keycloak-realm.json")
	if err != nil {
		t.Fatal(err)
	}
	// a newer copy of the example realm, with a placeholder client secret
	patched := strings.Replace(string(raw), `"clientId": "web"`, `"clientId": "web", "secret": "__INVITATIONS_CLIENT_SECRET__"`, 1)
	if !strings.Contains(patched, "__INVITATIONS_CLIENT_SECRET__") {
		t.Fatal("test setup: placeholder not inserted")
	}
	s := DefaultSettings()
	s.Domain, s.AdminPassword = "cloud.example.com", "pw"
	got, err := renderRealm([]byte(patched), &s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "_SECRET__") {
		t.Fatal("placeholder imported as a secret")
	}
}

// a program that only holds the IPv4 address must count as "in use"
func TestPortFreeSeesIPv4Only(t *testing.T) {
	l, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	if portFree("", port) == nil {
		t.Fatalf("port %d held on IPv4 was reported free", port)
	}
	if nextFreePort(port, map[int]bool{}) == port {
		t.Fatal("suggested a port that is in use")
	}
}

// the example realm's keys and client secrets are public in the ocis repo;
// importing them would let anyone sign tokens for this installation
func TestRealmHasNoPublicKeysOrSecrets(t *testing.T) {
	raw, err := assets.ReadFile("assets/keycloak-realm.json")
	if err != nil {
		t.Fatal(err)
	}
	var example map[string]any
	if err := json.Unmarshal(raw, &example); err != nil {
		t.Fatal(err)
	}
	render := func(kcPassword string) map[string]any {
		s := DefaultSettings()
		s.Domain, s.AdminPassword, s.KeycloakAdminPassword = "cloud.example.com", "pw", kcPassword
		got, err := RenderRealm(&s)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(got), "privateKey") {
			t.Fatal("realm contains a private key")
		}
		var realm map[string]any
		if err := json.Unmarshal(got, &realm); err != nil {
			t.Fatal(err)
		}
		if _, ok := realm["components"].(map[string]any)["org.keycloak.keys.KeyProvider"]; ok {
			t.Fatal("realm contains the example key providers")
		}
		return realm
	}
	secrets := func(realm map[string]any) map[string]string {
		out := map[string]string{}
		for _, c := range realm["clients"].([]any) {
			cm := c.(map[string]any)
			if sec, ok := cm["secret"].(string); ok {
				out[fmt.Sprint(cm["clientId"])] = sec
			}
		}
		return out
	}
	orig, a, again, other := secrets(example), secrets(render("kc-one")), secrets(render("kc-one")), secrets(render("kc-two"))
	if len(orig) == 0 {
		t.Fatal("test setup: example realm has no client secrets")
	}
	for id, sec := range orig {
		switch {
		case appClients[id]:
			if a[id] != sec {
				t.Errorf("app client %s: secret changed, the app could no longer log in", id)
			}
		case a[id] == sec:
			t.Errorf("client %s keeps the public example secret", id)
		case a[id] != again[id]:
			t.Errorf("client %s: secret differs between runs", id)
		case a[id] == other[id]:
			t.Errorf("client %s: two installations share the secret", id)
		}
	}
}

// Ctrl+C must end a question that is waiting for an answer
func TestPrompterStopsOnCancel(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	p := NewPrompter(ctx, r, io.Discard)
	done := make(chan error, 1)
	go func() {
		_, err := p.Ask("Domain", "")
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, errAborted) {
			t.Fatalf("got %v, want errAborted", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("question still waiting after cancel")
	}
}

// the flag package stops at the first non-flag argument; the rest must not
// be dropped silently
func TestLeftoverArgumentsAreRefused(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"--dir", dir, "--letsencrypt", "yes", "--search"},
		{"--dir", dir, "status"},
		{"status", "--dir", dir, "extra"},
		{"stop", "--dir", dir, "now"},
	} {
		err := run(context.Background(), args, strings.NewReader(""), io.Discard)
		if err == nil || !strings.Contains(err.Error(), "unexpected argument") {
			t.Errorf("%v: got %v, want an unexpected argument error", args, err)
		}
	}
}

// the version goes into the download URL
func TestParseVersionRejectsOddPreRelease(t *testing.T) {
	for _, v := range []string{"8.2.4-x/../..", "8.2.4-", "8.2.4-rc 1", "8.2.4-rc.1?x"} {
		if _, ok := parseVersion(v); ok {
			t.Errorf("%q accepted", v)
		}
	}
	for _, v := range []string{"8.2.4", "9.0.0-rc.10", "9.0.0+be71fb46", "8.0.0-beta.1"} {
		if _, ok := parseVersion(v); !ok {
			t.Errorf("%q rejected", v)
		}
	}
}

// a busy port that only a switched-off feature would use must not block
// the offer of a free port
func TestOfferFreePortsIgnoresUnusedFeatures(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.TLS, s.Keycloak = "cloud.example.com", TLSSelfSigned, false
	s.HTTPSPort = s.KeycloakPort // e.g. 8443, Keycloak's default
	checks := []CheckResult{{Name: "Port", Status: CheckFail, Port: s.HTTPSPort}}
	var out strings.Builder
	p := NewPrompter(context.Background(), strings.NewReader("y\n"), &out)
	changed, err := offerFreePorts(p, &s, checks)
	if err != nil || !changed {
		t.Fatalf("no free port offered: %v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "Keycloak") || s.HTTPSPort == s.KeycloakPort {
		t.Errorf("advice about the switched-off Keycloak:\n%s", out.String())
	}
}

func TestIsWithin(t *testing.T) {
	for _, c := range []struct {
		dir, path string
		want      bool
	}{
		{"/srv/ocis", "/srv/ocis", true},
		{"/srv/ocis", "/srv/ocis/data", true},
		{"/srv/ocis", "/srv/ocis-data", false},
		{"/srv/ocis", "/mnt/usb", false},
		{"/srv/ocis", "/srv/ocis/../other", false},
	} {
		if got := isWithin(c.dir, c.path); got != c.want {
			t.Errorf("isWithin(%q, %q) = %v", c.dir, c.path, got)
		}
	}
}

// the page polls right after starting: before the first log line, "lines"
// must be a list, or app.js stops polling and the progress box stays empty
func TestProgressBeforeFirstLine(t *testing.T) {
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	w := NewWebWizard(inst, inst.Settings, ApplyOptions{}, func(string, ...any) {})
	w.current = &job{}
	rec := httptest.NewRecorder()
	w.handleProgress(rec, httptest.NewRequest(http.MethodGet, "/api/progress?from=0", nil))
	var resp struct {
		Lines *[]string `json:"lines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Lines == nil {
		t.Fatalf("lines is null: %s", rec.Body.String())
	}
}

// with a VPN on, the default route goes through the tunnel; the address
// for the local network is the one on the real interface
func TestPickLocalAddress(t *testing.T) {
	a := func(iface, ip string) ifaceAddr { return ifaceAddr{iface, net.ParseIP(ip)} }
	lan := a("en0", "192.168.1.20")
	cases := []struct {
		name, route string
		addrs       []ifaceAddr
		want        string
	}{
		{"no VPN", "192.168.1.20", []ifaceAddr{lan}, "192.168.1.20"},
		{"company VPN", "10.8.0.5", []ifaceAddr{a("utun4", "10.8.0.5"), lan}, "192.168.1.20"},
		{"WireGuard", "10.2.0.2", []ifaceAddr{a("wg0", "10.2.0.2"), a("eth0", "192.168.0.7")}, "192.168.0.7"},
		{"Tailscale", "100.101.1.2", []ifaceAddr{a("tailscale0", "100.101.1.2"), lan}, "192.168.1.20"},
		{"Docker bridge listed first", "192.168.1.20", []ifaceAddr{a("docker0", "172.17.0.1"), lan}, "192.168.1.20"},
		{"two LANs, keep the routed one", "10.0.0.9", []ifaceAddr{lan, a("eth1", "10.0.0.9")}, "10.0.0.9"},
		{"server bridge br0 is a real LAN", "192.168.5.2", []ifaceAddr{a("br0", "192.168.5.2")}, "192.168.5.2"},
		{"only a public address", "203.0.113.4", []ifaceAddr{a("eth0", "203.0.113.4")}, "203.0.113.4"},
		{"nothing", "", nil, ""},
	}
	for _, c := range cases {
		if got := pickLocalAddress(c.route, c.addrs); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// a failed first installation already wrote .env (inst.Existing is true);
// the retry must still use the data folder chosen in the form
func TestWebRetryKeepsDataDir(t *testing.T) {
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	w := NewWebWizard(inst, inst.Settings, ApplyOptions{}, func(string, ...any) {})
	inst.Existing = true // what a failed Apply leaves behind
	f := formFromSettings(&inst.Settings)
	f.Domain, f.DataDir = "cloud.example.com", "/srv/cloud-files"
	if s := f.apply(w.getBase()); s.DataDir != "/srv/cloud-files" {
		t.Fatalf("retry uses data folder %q", s.DataDir)
	}
}

func TestReadyEndpoints(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.Keycloak, s.Office, s.HTTPSPort, s.KeycloakPort, s.CollaboraPort = "cloud.example.com", true, OfficeCollabora, 443, 8443, 9980
	got := fmt.Sprint(readyEndpoints(&s))
	want := "[{oCIS https://cloud.example.com/status.php 443 false} {Keycloak https://cloud.example.com:8443/realms/oCIS/.well-known/openid-configuration 8443 false} {Collabora https://cloud.example.com:9980/hosting/discovery 9980 false}]"
	if got != want {
		t.Errorf("public:\n got %s\nwant %s", got, want)
	}
	s.TLS, s.Office = TLSExternal, OfficeOnlyOffice
	got = fmt.Sprint(readyEndpoints(&s))
	want = fmt.Sprintf("[{oCIS http://127.0.0.1:%d/status.php %d true} {Keycloak http://127.0.0.1:%d/realms/oCIS/.well-known/openid-configuration %d true} {OnlyOffice http://127.0.0.1:%d/hosting/discovery %d true}]",
		localOcisPort, localOcisPort, localKeycloakPort, localKeycloakPort, localOnlyOfficePort, localOnlyOfficePort)
	if got != want {
		t.Errorf("external:\n got %s\nwant %s", got, want)
	}
}

// answering vault yes, then no, must not leave Keycloak behind on a new
// installation; an existing one keeps the Keycloak its users log in to
func TestVaultOffRemovesKeycloakOnNewInstall(t *testing.T) {
	s := DefaultSettings()
	s.Domain = "cloud.example.com"
	f := formFromSettings(&s)
	f.Vault = true
	s = f.apply(s, false)
	if !s.Keycloak {
		t.Fatal("vault without Keycloak")
	}
	f.Vault = false
	if got := f.apply(s, false); got.Keycloak {
		t.Error("new installation: Keycloak stays after switching the vault off")
	}
	if got := f.apply(s, true); !got.Keycloak {
		t.Error("existing installation: Keycloak was removed")
	}
	var out strings.Builder
	p := NewPrompter(context.Background(), strings.NewReader("n\n"), &out)
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil)}
	ts := s // Vault and Keycloak on, as after a first "yes"
	v, err := p.YesNo("Vault?", ts.Vault)
	if err != nil {
		t.Fatal(err)
	}
	ts.setVault(v, inst.Existing)
	if ts.Keycloak {
		t.Error("terminal: Keycloak stays after answering no")
	}
}

// LOG_LEVEL in .env sets oCIS's log level without Docker too
func TestBinaryLogLevel(t *testing.T) {
	e := ParseEnv([]byte("LOG_LEVEL=debug\n"))
	s, err := LoadSettings(e)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, kv := range binaryEnv(&s, pathsFor(t.TempDir(), &s)) {
		if kv.K == "OCIS_LOG_LEVEL" {
			found = true
			if kv.V != "debug" {
				t.Fatalf("OCIS_LOG_LEVEL=%s", kv.V)
			}
		}
	}
	if !found {
		t.Fatal("OCIS_LOG_LEVEL not set")
	}
	for in, want := range map[string]string{"": "info", " DEBUG ": "debug"} {
		ls, err := LoadSettings(ParseEnv([]byte("LOG_LEVEL=" + in + "\n")))
		if err != nil {
			t.Fatal(err)
		}
		ls.Domain = "cloud.example.com"
		ls.Normalize()
		if ls.LogLevel != want || ls.Validate() != nil {
			t.Errorf("LOG_LEVEL=%q: got %q, %v", in, ls.LogLevel, ls.Validate())
		}
	}
	s.LogLevel = "loud"
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "LOG_LEVEL") {
		t.Errorf("invalid level accepted: %v", err)
	}
}

// switching away from Docker must work when Docker is installed but not
// running: no container of ours can run then
func TestRemoveRuntimeWithoutRunningDocker(t *testing.T) {
	bin := t.TempDir()
	fake := "#!/bin/sh\necho 'Cannot connect to the Docker daemon' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inst := &Installation{Dir: dir, Env: ParseEnv(nil), Existing: true}
	s := DefaultSettings()
	s.Runtime = RuntimeBinary
	if err := inst.removeOtherRuntime(context.Background(), &s, func(string, ...any) {}); err != nil {
		t.Fatalf("Docker not running blocks the switch: %v", err)
	}
}

// fakeDocker puts a docker command on PATH that answers like a running
// Docker with one container of this project, and records its calls.
func fakeDocker(t *testing.T) (calls func() string) {
	t.Helper()
	bin := t.TempDir()
	logFile := filepath.Join(bin, "calls.log")
	script := `#!/bin/sh
echo "$*" >> "` + logFile + `"
case "$*" in
  "info --format {{.ServerVersion}}") echo 29.0.0 ;;
  "compose version --short") echo 2.30.0 ;;
  "compose ps --all --quiet") echo 0123456789ab ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() string { b, _ := os.ReadFile(logFile); return string(b) }
}

// switching from Docker to running without it must leave the containers
// running until the new runtime really starts: not with --no-start, not
// when a check fails
func TestRuntimeSwitchKeepsOldStackUntilStart(t *testing.T) {
	calls := fakeDocker(t)
	quiet := func(string, ...any) {}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inst := &Installation{Dir: dir, Env: ParseEnv([]byte("RUNTIME=docker\n")), Existing: true, Settings: DefaultSettings()}
	inst.Settings.Domain = "cloud.example.com"
	s := inst.Settings
	s.Runtime = RuntimeBinary
	if runtime.GOOS == "darwin" {
		s.Domain = "localhost"
	}

	if _, err := inst.Apply(context.Background(), s, quiet, ApplyOptions{Start: false}); err != nil {
		t.Fatalf("--no-start: %v", err)
	}
	if strings.Contains(calls(), "compose down") {
		t.Fatal("--no-start removed the running containers")
	}

	// a data folder that cannot be created makes the checks fail
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.DataDir = filepath.Join(blocker, "data")
	if _, err := inst.Apply(context.Background(), s, quiet, ApplyOptions{Start: true}); err == nil {
		t.Fatal("checks passed with a data folder below a file")
	}
	if strings.Contains(calls(), "compose down") {
		t.Fatal("failed checks removed the running containers")
	}

	// once the new runtime starts, the containers go - even though .env
	// already says RUNTIME=binary since the --no-start run
	if err := inst.removeOtherRuntime(context.Background(), &s, quiet); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(calls(), "compose down --remove-orphans") {
		t.Fatalf("containers not removed before the start; calls:\n%s", calls())
	}
}

// "mydata" and "./mydata/" are the same folder: no "data folder changed"
func TestSameDataDir(t *testing.T) {
	dir := "/srv/ocis"
	a, b, c := Settings{DataDir: "mydata"}, Settings{DataDir: "./mydata/"}, Settings{DataDir: "/srv/ocis/mydata"}
	if !sameDataDir(dir, &a, &b) || !sameDataDir(dir, &a, &c) {
		t.Error("same folder reported as changed")
	}
	if d := (Settings{DataDir: "./other"}); sameDataDir(dir, &a, &d) {
		t.Error("another folder reported as the same")
	}
}

// ./data pointing to a drive is the user's folder: it must not be chowned,
// only made traversable
func TestMakeTraversableFollowsSymlinkToUserFolder(t *testing.T) {
	inst, drive := t.TempDir(), t.TempDir()
	if err := os.Chmod(drive, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(inst, "data")
	if err := os.Symlink(drive, link); err != nil {
		t.Fatal(err)
	}
	// gid -1 would fail a chown for a normal user: only chmod may happen
	if err := makeTraversable(inst, link, -1); err != nil {
		t.Fatalf("treated the drive behind the link as part of the installation: %v", err)
	}
	st, err := os.Stat(drive)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o701 {
		t.Errorf("drive mode %o, want 701", st.Mode().Perm())
	}
}

// installations made before runtime/traefik keep their certificates
func TestMoveOldCerts(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "traefik", "certs")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "acme.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	p := pathsFor(dir, &s)
	if err := moveOldCerts(dir, p); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(p.certs, "acme.json")) {
		t.Fatal("certificates not moved to", p.certs)
	}
	if err := moveOldCerts(dir, p); err != nil { // second run: nothing to do
		t.Fatal(err)
	}
}

// "launchctl print" has nested sections with their own state
func TestLaunchdState(t *testing.T) {
	out := "gui/501/com.owncloud.ocis-installer.ocis.traefik = {\n\tactive count = 1\n\tstate = running\n\n\tendpoints = {\n\t\t\"x\" = {\n\t\t\tstate = active\n\t\t}\n\t}\n}\n"
	if got := launchdState(out); got != "running" {
		t.Errorf("got %q, want running", got)
	}
	if got := launchdState("gui/501/x = {\n}\n"); got != "loaded" {
		t.Errorf("no state: got %q", got)
	}
}

// review: a folder whose path ends with another installation's path must
// not count as the same installation
func TestComposeUsesFileComparesWholePaths(t *testing.T) {
	own := "/x/ocis/docker-compose.yml"
	for files, want := range map[string]bool{
		"/srv/x/ocis/docker-compose.yml":                        false,
		"/x/ocis/docker-compose.yml":                            true,
		"/other/docker-compose.yml,/x/ocis/docker-compose.yml":  true,
		"/x/ocis/docker-compose.yml.bak":                        false,
		"/srv/x/ocis/docker-compose.yml, /y/docker-compose.yml": false,
	} {
		if got := composeUsesFile(files, own); got != want {
			t.Errorf("%q: got %v, want %v", files, got, want)
		}
	}
}

func TestProjectNameCheckLaunchdExactDir(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	other := filepath.Join(t.TempDir(), "srv", "x", "ocis") // ends with /x/ocis
	s := DefaultSettings()
	s.Domain, s.Runtime = "localhost", RuntimeBinary
	p := pathsFor(other, &s)
	m := &launchdManager{project: ProjectName(other), logs: p.logs}
	if err := m.install(context.Background(), binaryServices(&s, p), nil, p); err != nil {
		t.Fatal(err)
	}
	suffix := filepath.Join(strings.TrimSuffix(other, filepath.Join("srv", "x", "ocis")), "x", "ocis")
	if r := checkProjectName(context.Background(), suffix); r == nil {
		t.Errorf("%s was taken for the installation in %s", suffix, other)
	}
	if r := checkProjectName(context.Background(), other); r != nil {
		t.Errorf("own installation reported as another: %s", r.Message)
	}
}

func TestHostsEntriesPerInstallation(t *testing.T) {
	f := filepath.Join(t.TempDir(), "hosts")
	old := hostsPath
	hostsPath = f
	defer func() { hostsPath = old }()
	os.WriteFile(f, []byte("127.0.0.1 localhost\n127.0.0.1 legacy.example # added by ocis-installer\n127.0.0.1 keep-legacy.example # added by ocis-installer\n"), 0o644)
	quiet := func(string, ...any) {}
	if err := ensureHostsEntry("a.example", "one", quiet); err != nil {
		t.Fatal(err)
	}
	if err := ensureHostsEntry("b.example", "two", quiet); err != nil {
		t.Fatal(err)
	}
	removeHostsEntry("one", "a.example")
	removeHostsEntry("legacy", "legacy.example") // an old entry without a name
	b, _ := os.ReadFile(f)
	got := string(b)
	for want, present := range map[string]bool{
		"localhost": true, "b.example": true, "keep-legacy.example": true,
		"a.example": false, "legacy.example #": false,
	} {
		if strings.Contains(got, "127.0.0.1 "+want) != present {
			t.Errorf("%q present=%v in:\n%s", want, !present, got)
		}
	}
}
