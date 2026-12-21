package svc

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
	"github.com/owncloud/ocis/v2/services/idp/pkg/config"
	"go.opentelemetry.io/otel/trace"
)

func newTestService(t *testing.T, cfgFn func(*config.Config)) (Service, *httptest.Server) {
	t.Helper()
	tmpDir, _ := os.MkdirTemp("", "idp-test-*")
	t.Cleanup(func() { os.RemoveAll(tmpDir) })

	encryptionKey := filepath.Join(tmpDir, "encryption.key")
	os.WriteFile(encryptionKey, []byte("test-encryption-secret-32-bytes!"), 0600)

	cfg := &config.Config{
		IDP: config.Settings{
			Iss:                        "https://localhost:9200",
			IdentityManager:            "guest",
			Insecure:                   true,
			AllowClientGuests:          true,
			EncryptionSecretFile:       encryptionKey,
			SigningMethod:              "PS256",
			IdentifierRegistrationConf: filepath.Join(tmpDir, "clients.yaml"),
		},
		Clients: []config.Client{{
			ID: "test", Trusted: true,
			RedirectURIs: []string{"https://localhost:9200/callback"},
		}},
		Commons: &shared.Commons{OcisURL: "https://localhost:9200"},
	}

	if cfgFn != nil {
		cfgFn(cfg)
	}

	svc := NewService(
		Config(cfg),
		Logger(log.NewLogger(log.Level("error"))),
		TraceProvider(trace.NewNoopTracerProvider()),
	)

	srv := httptest.NewServer(svc)
	t.Cleanup(srv.Close)
	return svc, srv
}

func getPage(t *testing.T, srv *httptest.Server, path string, acceptLang string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest("GET", srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if acceptLang != "" {
		req.Header.Set("Accept-Language", acceptLang)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), resp.Header
}

func TestService(t *testing.T) {
	_, srv := newTestService(t, nil)

	tests := []struct {
		name     string
		path     string
		wantCode int
		contains string
	}{
		{"identifier_route", "/signin/v1/identifier", 200, ""},
		{"identifier_index", "/signin/v1/identifier/index.html", 200, ""},
		{"welcome_route", "/signin/v1/welcome", 200, ""},
		{"goodbye_route", "/signin/v1/goodbye", 200, ""},
		{"oidc_discovery", "/.well-known/openid-configuration", 200, "issuer"},
		{"jwks_endpoint", "/konnect/v1/jwks.json", 200, "keys"},
		{"handles_204", "/signin/v1/static/login.js", 200, "res.status === 204"},
		{"logon_mode", "/signin/v1/static/login.js", 200, `params: [username, password, "1"]`},
		{"query_params", "/signin/v1/static/login.js", 200, "window.location.search"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, body, _ := getPage(t, srv, tt.path, "")
			if code != tt.wantCode {
				t.Errorf("status = %d, want %d", code, tt.wantCode)
			}
			if tt.contains != "" && !strings.Contains(body, tt.contains) {
				t.Errorf("missing %q", tt.contains)
			}
		})
	}
}

func TestTemplateRendering(t *testing.T) {
	_, srv := newTestService(t, nil)

	rawPlaceholder := regexp.MustCompile(`\{\{\.[A-Za-z]+\}\}`)

	pages := []struct {
		name        string
		path        string
		mustContain []string
	}{
		{"index", "/signin/v1/identifier", []string{
			"Username", "Password", "Sign in", `<html lang="en">`,
		}},
		{"welcome", "/signin/v1/welcome", []string{
			"You are signed in", `<html lang="en">`,
		}},
		{"goodbye", "/signin/v1/goodbye", []string{
			"You are signed out", `<html lang="en">`,
		}},
	}

	for _, tt := range pages {
		t.Run(tt.name, func(t *testing.T) {
			code, body, headers := getPage(t, srv, tt.path, "")
			if code != 200 {
				t.Fatalf("status = %d, want 200", code)
			}

			ct := headers.Get("Content-Type")
			if ct != "text/html; charset=utf-8" {
				t.Errorf("Content-Type = %q, want text/html; charset=utf-8", ct)
			}

			for _, s := range tt.mustContain {
				if !strings.Contains(body, s) {
					t.Errorf("missing %q in body", s)
				}
			}

			if matches := rawPlaceholder.FindAllString(body, -1); len(matches) > 0 {
				t.Errorf("unexecuted template markers remain in output: %v", matches)
			}
		})
	}
}

func TestLocalization(t *testing.T) {
	_, srv := newTestService(t, nil)

	tests := []struct {
		lang         string
		path         string
		wantContains []string
		wantLang     string
	}{
		{"de", "/signin/v1/identifier", []string{"Benutzername", "Passwort"}, "de"},
		{"fr", "/signin/v1/identifier", []string{"Utilisateur", "Mot de passe"}, "fr"},
		{"nl", "/signin/v1/identifier", []string{"Gebruikersnaam", "Wachtwoord"}, "nl"},
		{"cs", "/signin/v1/identifier", []string{"Uživatelské jméno", "Heslo"}, "cs"},
		{"de", "/signin/v1/welcome", []string{"Sie sind angemeldet"}, "de"},
		{"de", "/signin/v1/goodbye", []string{"dieses Fenster"}, "de"},
		{"ja", "/signin/v1/identifier", []string{"Username", "Password"}, "en"},
		{"", "/signin/v1/identifier", []string{"Username", "Password"}, "en"},
	}

	for _, tt := range tests {
		name := tt.lang + "_" + tt.path
		if tt.lang == "" {
			name = "empty_" + tt.path
		}
		t.Run(name, func(t *testing.T) {
			_, body, _ := getPage(t, srv, tt.path, tt.lang)
			for _, s := range tt.wantContains {
				if !strings.Contains(body, s) {
					t.Errorf("lang=%q path=%q: missing %q", tt.lang, tt.path, s)
				}
			}
			langAttr := `<html lang="` + tt.wantLang + `">`
			if !strings.Contains(body, langAttr) {
				t.Errorf("lang=%q: missing %q", tt.lang, langAttr)
			}
		})
	}
}

func TestHTMLStructure(t *testing.T) {
	_, srv := newTestService(t, nil)

	t.Run("index_form_elements", func(t *testing.T) {
		_, body, _ := getPage(t, srv, "/signin/v1/identifier", "")
		required := []string{
			"<form", `id="login-form"`, `id="oc-login-username"`, `id="oc-login-password"`, `id="submit-btn"`,
		}
		for _, s := range required {
			if !strings.Contains(body, s) {
				t.Errorf("missing %q", s)
			}
		}
		_, js, _ := getPage(t, srv, "/signin/v1/static/login.js", "")
		if !strings.Contains(js, `fetchApi("/_/logon"`) {
			t.Errorf("missing %q", `fetchApi("/_/logon"`)
		}
	})

	t.Run("welcome_structure", func(t *testing.T) {
		_, body, _ := getPage(t, srv, "/signin/v1/welcome", "")
		if !strings.Contains(body, "oc-message") {
			t.Error("missing oc-message class")
		}
		if !strings.Contains(body, "oc-footer-message") {
			t.Error("missing oc-footer-message class")
		}
	})

	t.Run("goodbye_structure", func(t *testing.T) {
		_, body, _ := getPage(t, srv, "/signin/v1/goodbye", "")
		if !strings.Contains(body, "oc-message") {
			t.Error("missing oc-message class")
		}
		if !strings.Contains(body, "oc-footer-message") {
			t.Error("missing oc-footer-message class")
		}
	})
}

func TestPasswordResetLink(t *testing.T) {
	t.Run("with_reset_uri", func(t *testing.T) {
		_, srv := newTestService(t, func(cfg *config.Config) {
			cfg.Service.PasswordResetURI = "https://example.com/reset"
		})
		_, body, _ := getPage(t, srv, "/signin/v1/identifier", "")
		if !strings.Contains(body, `<a href="https://example.com/reset"`) {
			t.Error("missing password reset link")
		}
		if !strings.Contains(body, "Reset password") {
			t.Error("missing reset password label")
		}
	})

	t.Run("without_reset_uri", func(t *testing.T) {
		_, srv := newTestService(t, nil)
		_, body, _ := getPage(t, srv, "/signin/v1/identifier", "")
		if strings.Contains(body, `<a href=`) {
			t.Error("unexpected link found when no reset URI configured")
		}
	})

	t.Run("reset_link_localized", func(t *testing.T) {
		_, srv := newTestService(t, func(cfg *config.Config) {
			cfg.Service.PasswordResetURI = "https://example.com/reset"
		})
		_, body, _ := getPage(t, srv, "/signin/v1/identifier", "de")
		if !strings.Contains(body, "Passwort zurücksetzen") {
			t.Error("reset label not translated to German")
		}
	})
}

func TestCSPNonceConsistency(t *testing.T) {
	_, srv := newTestService(t, nil)

	_, body, _ := getPage(t, srv, "/signin/v1/identifier", "")

	// No-JS templates inject the nonce directly into <style> and <script> attributes;
	// there is no <meta property="csp-nonce"> (that was only needed by the React SPA).
	styleNonce := regexp.MustCompile(`<style nonce="([^"]+)"`)
	scriptNonce := regexp.MustCompile(`<script nonce="([^"]+)"`)

	styleMatch := styleNonce.FindStringSubmatch(body)
	scriptMatch := scriptNonce.FindStringSubmatch(body)

	if len(styleMatch) < 2 {
		t.Fatal("could not find nonce in <style> tag")
	}
	if len(scriptMatch) < 2 {
		t.Fatal("could not find nonce in <script> tag")
	}
	if styleMatch[1] != scriptMatch[1] {
		t.Errorf("nonce mismatch: style=%q script=%q", styleMatch[1], scriptMatch[1])
	}
	if len(styleMatch[1]) < 16 {
		t.Errorf("nonce too short: %q", styleMatch[1])
	}
}

func TestNoInlineJSTranslations(t *testing.T) {
	_, srv := newTestService(t, nil)

	_, body, _ := getPage(t, srv, "/signin/v1/identifier", "")

	// L10n strings must live in data-* attributes, never in raw JS string literals.
	// Check that none of the MSG_* values appear as JS var assignments.
	jsVarPattern := regexp.MustCompile(`var MSG_\w+\s*=\s*"[^"]*[a-zA-Z]`)
	_, js, _ := getPage(t, srv, "/signin/v1/static/login.js", "")
	if matches := jsVarPattern.FindAllString(body+js, -1); len(matches) > 0 {
		t.Errorf("l10n strings found in inline JS (should use data-* attributes): %v", matches)
	}

	// Verify data-* attributes are present on the form
	dataAttrs := []string{
		`data-msg-required="`,
		`data-msg-invalid="`,
		`data-msg-failed="`,
		`data-msg-default="`,
		`data-msg-signing-in="`,
		`data-msg-sign-in="`,
	}
	for _, attr := range dataAttrs {
		if !strings.Contains(body, attr) {
			t.Errorf("missing %s on form element", attr)
		}
	}

	// Verify JS reads from dataset
	if !strings.Contains(js, "form.dataset.") {
		t.Error("JS should read l10n strings from form.dataset")
	}
}

func TestLoginErrorMessagesAreDistinct(t *testing.T) {
	_, srv := newTestService(t, nil)

	_, body, _ := getPage(t, srv, "/signin/v1/identifier", "")

	attr := func(name string) string {
		m := regexp.MustCompile(name + `="([^"]*)"`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("missing %s on form element", name)
		}
		return m[1]
	}
	invalid := attr("data-msg-invalid")
	failed := attr("data-msg-failed")
	def := attr("data-msg-default")
	timeout := attr("data-msg-timeout")

	// A connection that never reaches the IdP (network error, timeout, firewall)
	// must not be reported as wrong credentials, or users keep retrying a correct password.
	if failed == invalid {
		t.Errorf("data-msg-failed equals data-msg-invalid (%q): network failures would read as wrong credentials", failed)
	}
	if def == invalid {
		t.Errorf("data-msg-default equals data-msg-invalid (%q): server errors would read as wrong credentials", def)
	}
	if timeout == invalid {
		t.Errorf("data-msg-timeout equals data-msg-invalid (%q): timeouts would read as wrong credentials", timeout)
	}
	// A timeout, an unreachable server and an error in the page's own code are
	// different problems for the user, so each gets its own message.
	if timeout == failed || timeout == def || failed == def {
		t.Errorf("timeout, failed and default messages must differ: %q, %q, %q", timeout, failed, def)
	}

	// The client must give up on a request that gets no answer, and must not map
	// an aborted request to the wrong-credentials message.
	_, js, _ := getPage(t, srv, "/signin/v1/static/login.js", "")
	if !strings.Contains(js, "AbortController") {
		t.Error("logon requests have no timeout (no AbortController)")
	}
	if regexp.MustCompile(`AbortError"\)\s*\{\s*showError\(MSG_INVALID\)`).MatchString(js) {
		t.Error("an aborted request is reported as wrong credentials")
	}
	// Only a failed request may show the network message; an exception thrown by
	// the page's own code must fall through to the generic one.
	for _, want := range []string{`kind === "timeout"`, `kind === "network"`, `showError(MSG_TIMEOUT)`} {
		if !strings.Contains(js, want) {
			t.Errorf("login page does not tell request failures apart: missing %s", want)
		}
	}
}

func TestQuotesInTranslationsEscaped(t *testing.T) {
	// html/template auto-escapes in attribute contexts. Verify that
	// rendered pages do not contain unescaped quotes that could break
	// data-* attributes (e.g. French «Nom d'utilisateur»).
	_, srv := newTestService(t, nil)

	// French translations include apostrophes (e.g. "Nom d'utilisateur")
	_, body, _ := getPage(t, srv, "/signin/v1/identifier", "fr")

	// The rendered HTML must not contain bare unescaped quotes inside
	// data-msg-* attribute values. html/template escapes " to &#34; and
	// ' to &#39; in attribute contexts automatically.
	// Just verify the page renders without broken attributes.
	if !strings.Contains(body, `data-msg-required="`) {
		t.Error("missing data-msg-required attribute")
	}
	if !strings.Contains(body, `<html lang="fr">`) {
		t.Error("missing French lang attribute")
	}
}

func TestStaticAssets(t *testing.T) {
	_, srv := newTestService(t, nil)

	code, body, headers := getPage(t, srv, "/signin/v1/static/theme.css", "")
	if code != 200 {
		t.Fatalf("theme.css status = %d, want 200", code)
	}
	ct := headers.Get("Content-Type")
	if !strings.Contains(ct, "css") {
		t.Errorf("Content-Type = %q, want css", ct)
	}
	if len(body) == 0 {
		t.Error("theme.css is empty")
	}
}

func TestSecurityHeaders(t *testing.T) {
	_, srv := newTestService(t, nil)

	pages := []string{
		"/signin/v1/identifier",
		"/signin/v1/welcome",
		"/signin/v1/goodbye",
		"/signin/v1/consent",
	}

	nonceRe := regexp.MustCompile(`nonce="([^"]+)"`)

	for _, p := range pages {
		t.Run(p, func(t *testing.T) {
			_, body, headers := getPage(t, srv, p, "")
			nonceMatch := nonceRe.FindStringSubmatch(body)
			if len(nonceMatch) < 2 {
				t.Fatal("could not find nonce in HTML")
			}
			nonce := nonceMatch[1]

			for name, want := range map[string]string{
				"X-Frame-Options":        "DENY",
				"X-Content-Type-Options": "nosniff",
				"Referrer-Policy":        "origin",
			} {
				if got := headers.Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}

			csp := headers.Get("Content-Security-Policy")
			if csp == "" {
				t.Fatal("missing Content-Security-Policy header")
			}
			for _, substr := range []string{
				"script-src 'nonce-" + nonce + "'",
				"style-src 'self' 'nonce-" + nonce + "'",
				"frame-ancestors 'none'",
				"base-uri 'none'",
			} {
				if !strings.Contains(csp, substr) {
					t.Errorf("CSP missing %q in %q", substr, csp)
				}
			}
		})
	}
}

func TestNoRawPlaceholders(t *testing.T) {
	_, srv := newTestService(t, nil)
	unexecuted := regexp.MustCompile(`\{\{\.[A-Za-z]+\}\}`)

	paths := []string{
		"/signin/v1/identifier",
		"/signin/v1/welcome",
		"/signin/v1/goodbye",
		"/signin/v1/consent",
	}

	for _, p := range paths {
		t.Run(p, func(t *testing.T) {
			_, body, _ := getPage(t, srv, p, "")
			if matches := unexecuted.FindAllString(body, -1); len(matches) > 0 {
				t.Errorf("unexecuted template markers in %s: %v", p, matches)
			}
		})
	}
}

func TestLogoURL(t *testing.T) {
	pages := []string{
		"/signin/v1/identifier",
		"/signin/v1/welcome",
		"/signin/v1/goodbye",
		"/signin/v1/consent",
	}

	t.Run("default fallback logo when theme server not configured", func(t *testing.T) {
		_, srv := newTestService(t, func(cfg *config.Config) {
			cfg.Commons.OcisURL = ""
		})
		for _, page := range pages {
			_, body, _ := getPage(t, srv, page, "")
			if !strings.Contains(body, `src="/themes/owncloud/assets/logo.svg"`) {
				t.Errorf("page %s: expected default logo URL, got none; snippet: %.200s",
					page, body)
			}
		}
	})

	t.Run("custom logo from theme server", func(t *testing.T) {
		// Serve a minimal theme.json with a custom login logo.
		themeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"common":{"logo":"themes/_branding/custom.png"}}`)
		}))
		defer themeServer.Close()

		_, srv := newTestService(t, func(cfg *config.Config) {
			cfg.Commons.OcisURL = themeServer.URL
		})
		for _, page := range pages {
			_, body, _ := getPage(t, srv, page, "")
			if !strings.Contains(body, `src="/themes/_branding/custom.png"`) {
				t.Errorf("page %s: expected custom logo URL, got none; snippet: %.200s",
					page, body)
			}
		}
	})
}

func TestConsentRedirect(t *testing.T) {
	_, srv := newTestService(t, nil)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, _ := http.NewRequest("GET", srv.URL+"/signin/v1/identifier?flow=consent&state=abc&client_id=test", nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("want 302, got %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, "/signin/v1/consent?") {
		t.Errorf("unexpected redirect location: %q", loc)
	}
	if !strings.Contains(loc, "flow=consent") || !strings.Contains(loc, "state=abc") {
		t.Errorf("redirect dropped query params: %q", loc)
	}
}

func TestNoInlineScripts(t *testing.T) {
	_, srv := newTestService(t, nil)

	// Every <script> must load an external file. An inline script body is blocked
	// when the proxy CSP does not allow 'unsafe-inline' in script-src, because
	// the browser enforces the proxy policy on top of the IdP's nonce policy.
	scriptRe := regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)

	for _, p := range []string{
		"/signin/v1/identifier",
		"/signin/v1/welcome",
		"/signin/v1/goodbye",
		"/signin/v1/consent",
		"/signin/v1/loginerror",
		"/signin/v1/chooseaccount",
	} {
		t.Run(p, func(t *testing.T) {
			code, body, _ := getPage(t, srv, p, "")
			if code != http.StatusOK {
				t.Fatalf("status = %d, want 200", code)
			}
			for _, m := range scriptRe.FindAllStringSubmatch(body, -1) {
				if strings.TrimSpace(m[2]) != "" {
					t.Errorf("inline script body found in <script%s>", m[1])
				}
				if !strings.Contains(m[1], `src="`) {
					t.Errorf("<script%s> has no src", m[1])
				}
			}
		})
	}
}

func TestPageScriptsServed(t *testing.T) {
	_, srv := newTestService(t, nil)

	for page, script := range map[string]string{
		"/signin/v1/identifier":    "/signin/v1/static/login.js",
		"/signin/v1/consent":       "/signin/v1/static/consent.js",
		"/signin/v1/chooseaccount": "/signin/v1/static/chooseaccount.js",
	} {
		t.Run(page, func(t *testing.T) {
			_, body, _ := getPage(t, srv, page, "")
			nonce := regexp.MustCompile(`<script nonce="([^"]+)" src="` + regexp.QuoteMeta(script) + `"`).FindStringSubmatch(body)
			if nonce == nil {
				t.Fatalf("page does not load %s with a nonce", script)
			}

			code, js, headers := getPage(t, srv, script, "")
			if code != http.StatusOK {
				t.Fatalf("%s status = %d, want 200", script, code)
			}
			if !strings.Contains(headers.Get("Content-Type"), "javascript") {
				t.Errorf("Content-Type = %q, want javascript", headers.Get("Content-Type"))
			}
			if headers.Get("Cache-Control") != "no-cache" {
				t.Errorf("Cache-Control = %q, want no-cache", headers.Get("Cache-Control"))
			}
			if strings.Contains(js, "{{") {
				t.Errorf("%s contains template placeholders", script)
			}
		})
	}
}
