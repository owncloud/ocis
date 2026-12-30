package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFiles embed.FS

// webForm is what the setup page sends and receives. Secrets are never sent
// to the page; an empty password field means "keep the current one".
type webForm struct {
	Runtime            string `json:"runtime"` // "docker" or "binary"
	Access             string `json:"access"`  // "internet", "local" or "proxy"
	ExternalSelfSigned bool   `json:"externalSelfSigned"`
	Domain             string `json:"domain"`
	Email              string `json:"email"`
	Office             string `json:"office"`
	Search             bool   `json:"search"`
	Antivirus          bool   `json:"antivirus"`
	Vault              bool   `json:"vault"`
	Extensions         bool   `json:"extensions"`
	Mail               bool   `json:"mail"`
	SMTPHost           string `json:"smtpHost"`
	SMTPPort           int    `json:"smtpPort"`
	SMTPEncryption     string `json:"smtpEncryption"`
	SMTPSender         string `json:"smtpSender"`
	SMTPUsername       string `json:"smtpUsername"`
	SMTPPassword       string `json:"smtpPassword"`
	AccountEditLink    string `json:"accountEditLink"`
	Proxy              string `json:"proxy"`
	Channel            string `json:"channel"`
	HTTPPort           int    `json:"httpPort"`
	HTTPSPort          int    `json:"httpsPort"`
	CollaboraPort      int    `json:"collaboraPort"`
	OnlyOfficePort     int    `json:"onlyofficePort"`
	KeycloakPort       int    `json:"keycloakPort"`
	DataDir            string `json:"dataDir"`
	AdminPassword      string `json:"adminPassword"` // new installation only; empty: generate one
}

func formFromSettings(s *Settings) webForm {
	f := webForm{
		Runtime: s.Runtime, Access: "local", Channel: s.Channel, Domain: s.Domain, Email: s.Email, Office: s.Office,
		Search: s.Search, Antivirus: s.Antivirus, Vault: s.Vault, Extensions: s.Extensions,
		Mail: s.SMTPHost != "", SMTPHost: s.SMTPHost, SMTPPort: s.SMTPPort, SMTPEncryption: s.SMTPEncryption,
		SMTPSender: s.SMTPSender, SMTPUsername: s.SMTPUsername,
		AccountEditLink: s.AccountEditLink, Proxy: s.Proxy, DataDir: s.DataDir,
		HTTPPort: s.HTTPPort, HTTPSPort: s.HTTPSPort, CollaboraPort: s.CollaboraPort,
		OnlyOfficePort: s.OnlyOfficePort, KeycloakPort: s.KeycloakPort,
	}
	switch s.TLS {
	case TLSLetsEncrypt:
		f.Access = "internet"
	case TLSExternal:
		f.Access = "proxy"
	}
	f.ExternalSelfSigned = s.ExternalSelfSigned
	return f
}

func (f webForm) apply(base Settings, existing bool) Settings {
	s := base
	if f.Runtime != "" {
		s.Runtime = f.Runtime
	}
	s.TLS = TLSSelfSigned
	switch f.Access {
	case "internet":
		s.TLS = TLSLetsEncrypt
	case "proxy":
		s.TLS = TLSExternal
	}
	s.Domain, s.Email, s.Office = f.Domain, f.Email, f.Office
	s.Search, s.Antivirus, s.Extensions = f.Search, f.Antivirus, f.Extensions
	s.setVault(f.Vault, existing)
	if s.Runtime == RuntimeBinary { // these need Docker; the page hides them
		s.Office, s.Search, s.Antivirus, s.Vault, s.Keycloak = OfficeNone, false, false, false, false
	}
	s.SMTPHost = ""
	if f.Mail {
		s.SMTPHost, s.SMTPPort, s.SMTPEncryption = f.SMTPHost, f.SMTPPort, f.SMTPEncryption
		s.SMTPSender, s.SMTPUsername = f.SMTPSender, f.SMTPUsername
		if f.SMTPPassword != "" {
			s.SMTPPassword = f.SMTPPassword
		}
	}
	s.AccountEditLink = f.AccountEditLink
	for _, p := range []struct {
		dst *int
		v   int
	}{{&s.HTTPPort, f.HTTPPort}, {&s.HTTPSPort, f.HTTPSPort}, {&s.CollaboraPort, f.CollaboraPort}, {&s.OnlyOfficePort, f.OnlyOfficePort}, {&s.KeycloakPort, f.KeycloakPort}} {
		if p.v != 0 {
			*p.dst = p.v
		}
	}
	if f.Channel != "" {
		s.Channel = f.Channel
	}
	if f.Proxy != "" {
		s.Proxy = f.Proxy
	}
	if !existing && f.DataDir != "" {
		s.DataDir = f.DataDir
	}
	if f.AdminPassword != "" { // checked by checkAdminPassword
		s.AdminPassword = f.AdminPassword
	}
	s.Normalize()
	return s
}

// job is the running installation.
type job struct {
	mu     sync.Mutex
	lines  []string
	done   bool
	err    string
	result *Result
}

func (j *job) log(format string, args ...any) {
	j.mu.Lock()
	j.lines = append(j.lines, fmt.Sprintf(format, args...))
	j.mu.Unlock()
}

// WebWizard serves the setup page until the user finishes.
type WebWizard struct {
	inst *Installation
	// base and existing describe the last successful installation. Apply
	// changes inst while it runs, so the handlers never read inst itself.
	base     Settings
	existing bool
	token    string
	opt      ApplyOptions
	echo     Logger
	finish   chan struct{}
	once     sync.Once
	mu       sync.Mutex
	current  *job

	state      installState // the installation when the wizard started
	extOnce    sync.Once    // the App Store extensions check runs once
	extSupport string
	extVersion string
}

// NewWebWizard prepares a setup page for inst.
func NewWebWizard(inst *Installation, base Settings, opt ApplyOptions, echo Logger) *WebWizard {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return &WebWizard{inst: inst, base: base, existing: inst.Existing, state: inst.state(), token: hex.EncodeToString(b), opt: opt, echo: echo, finish: make(chan struct{})}
}

const cookieName = "ocis_setup"

func (w *WebWizard) authorized(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(w.token)) == 1
}

func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Handler returns the HTTP handler of the setup page.
func (w *WebWizard) Handler() http.Handler {
	static, _ := fs.Sub(webFiles, "web")
	files := http.FileServer(http.FS(static))
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", func(rw http.ResponseWriter, r *http.Request) {
		if t := r.URL.Query().Get("token"); t != "" {
			if subtle.ConstantTimeCompare([]byte(t), []byte(w.token)) != 1 {
				http.Error(rw, "This setup link is not valid. Use the link shown in the terminal.", http.StatusForbidden)
				return
			}
			http.SetCookie(rw, &http.Cookie{Name: cookieName, Value: w.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(rw, r, "/", http.StatusSeeOther) // drop the token from the address bar
			return
		}
		if !w.authorized(r) {
			http.Error(rw, "Open the setup link shown in the terminal.", http.StatusForbidden)
			return
		}
		files.ServeHTTP(rw, r)
	})
	mux.Handle("GET /assets/", files)

	api := func(pattern string, h func(http.ResponseWriter, *http.Request)) {
		mux.HandleFunc(pattern, func(rw http.ResponseWriter, r *http.Request) {
			if !w.authorized(r) || !sameOrigin(r) {
				http.Error(rw, "not authorized", http.StatusForbidden)
				return
			}
			if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); r.Method == http.MethodPost && mt != "application/json" {
				// a cross-site page can only send JSON after a CORS preflight,
				// which this server never allows
				http.Error(rw, "expected application/json", http.StatusUnsupportedMediaType)
				return
			}
			h(rw, r)
		})
	}
	api("GET /api/state", w.handleState)
	api("GET /api/extensions", w.handleExtensions)
	api("POST /api/check", w.handleCheck)
	api("POST /api/install", w.handleInstall)
	api("GET /api/progress", w.handleProgress)
	api("POST /api/finish", func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusNoContent)
		w.once.Do(func() { close(w.finish) })
	})

	return securityHeaders(mux)
}

// sameOrigin rejects requests a browser marks as coming from another page:
// SameSite cookies are also sent from other ports on the same host.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host != r.Host {
			return false
		}
	}
	return true
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		hd := rw.Header()
		hd.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; form-action 'none'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Cache-Control", "no-store")
		h.ServeHTTP(rw, r)
	})
}

func writeJSON(rw http.ResponseWriter, status int, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(v)
}

func readForm(r *http.Request) (webForm, error) {
	var f webForm
	dec := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	dec.DisallowUnknownFields()
	err := dec.Decode(&f)
	return f, err
}

func dockerErr() error {
	_, _, err := dockerVersions(context.Background())
	return err
}

func (w *WebWizard) getBase() (Settings, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.base, w.existing
}

// checkAdminPassword validates a password chosen in the form. It can only
// be set before oCIS created its admin account.
func (w *WebWizard) checkAdminPassword(f webForm, s *Settings) error {
	if f.AdminPassword == "" {
		return nil
	}
	if adminAccountExists(resolveDataDir(w.inst.Dir, s), s) {
		return errors.New("oCIS already has an admin account in this data folder - change its password after logging in")
	}
	return checkAdminPassword(f.AdminPassword)
}

func (w *WebWizard) handleState(rw http.ResponseWriter, _ *http.Request) {
	base, existing := w.getBase()
	w.mu.Lock()
	running := w.current != nil && !w.current.isDone()
	w.mu.Unlock()
	writeJSON(rw, http.StatusOK, map[string]any{
		"running":  running, // a reloaded page shows the progress again
		"existing": existing,
		// the admin password can only be chosen before oCIS created the account
		"adminPasswordFixed": adminAccountExists(resolveDataDir(w.inst.Dir, &base), &base),
		"dir":                w.inst.Dir,
		"form":               formFromSettings(&base),
		"hasSmtpPassword":    base.SMTPPassword != "",
		"detectedAddress":    defaultLocalAddress(),
		"dockerMissing":      errors.Is(dockerErr(), errNoDocker),
		"os":                 runtime.GOOS,
		"dataDirResolved":    resolveDataDir(w.inst.Dir, &base),
	})
}

// handleExtensions tells whether the stable version supports App Store
// extensions. The page asks for it in the background: the check can take a
// while without internet.
func (w *WebWizard) handleExtensions(rw http.ResponseWriter, _ *http.Request) {
	w.extOnce.Do(func() {
		// not the request's context: a closed tab must not leave "unknown" behind
		s, _ := w.getBase() // a finished install changes it
		s.Channel = ChannelStable
		w.extSupport, w.extVersion = w.inst.stableExtensionsSupport(context.Background(), w.state, &s)
	})
	writeJSON(rw, http.StatusOK, map[string]any{"support": w.extSupport, "version": w.extVersion})
}

func (w *WebWizard) handleCheck(rw http.ResponseWriter, r *http.Request) {
	f, err := readForm(r)
	if err != nil {
		writeJSON(rw, http.StatusBadRequest, map[string]any{"error": "invalid request"})
		return
	}
	s := f.apply(w.getBase())
	if err := errors.Join(s.Validate(), w.checkAdminPassword(f, &s)); err != nil {
		writeJSON(rw, http.StatusOK, map[string]any{"errors": strings.Split(err.Error(), "\n")})
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"url": s.URL(), "checks": RunChecks(r.Context(), w.inst.Dir, &s)})
}

func (w *WebWizard) handleInstall(rw http.ResponseWriter, r *http.Request) {
	f, err := readForm(r)
	if err != nil {
		writeJSON(rw, http.StatusBadRequest, map[string]any{"error": "invalid request"})
		return
	}
	s := f.apply(w.getBase())
	if err := errors.Join(s.Validate(), w.checkAdminPassword(f, &s)); err != nil {
		writeJSON(rw, http.StatusBadRequest, map[string]any{"errors": strings.Split(err.Error(), "\n")})
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.current != nil && !w.current.isDone() {
		writeJSON(rw, http.StatusConflict, map[string]any{"error": "an installation is already running"})
		return
	}
	j := &job{}
	w.current = j
	logBoth := func(format string, args ...any) {
		j.log(format, args...)
		w.echo(format, args...)
	}
	go func() {
		res, err := w.inst.Apply(context.Background(), s, logBoth, w.opt)
		if err == nil {
			w.mu.Lock()
			// a failed first attempt keeps the choices of the form, such as
			// the data folder, for the next try
			w.base, w.existing = w.inst.Settings, true
			w.mu.Unlock()
		}
		j.mu.Lock()
		defer j.mu.Unlock()
		j.done, j.result = true, res
		if err != nil {
			j.err = err.Error()
		}
	}()
	writeJSON(rw, http.StatusAccepted, map[string]any{"started": true})
}

func (j *job) isDone() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.done
}

func (w *WebWizard) handleProgress(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	j := w.current
	w.mu.Unlock()
	if j == nil {
		writeJSON(rw, http.StatusOK, map[string]any{"lines": []string{}, "done": false})
		return
	}
	from, _ := strconv.Atoi(r.URL.Query().Get("from"))
	j.mu.Lock()
	defer j.mu.Unlock()
	if from < 0 || from > len(j.lines) {
		from = 0
	}
	// always a list, never null: the page reads lines.length
	lines := append([]string{}, j.lines[from:]...)
	resp := map[string]any{"lines": lines, "next": len(j.lines), "done": j.done, "error": j.err}
	if j.done && j.result != nil {
		res := *j.result
		// passwords only travel over a local connection (e.g. an SSH tunnel);
		// over plain HTTP on the network they are only shown in the terminal
		res.Notes = append([]string{}, res.Notes...)
		resp["passwordInTerminal"] = false
		if !isLoopback(r) {
			if res.AdminPassword != "" {
				resp["passwordInTerminal"] = true
			}
			res.AdminPassword, res.KeycloakAdmin = "", ""
		}
		resp["result"] = res
	}
	writeJSON(rw, http.StatusOK, resp)
}

// Serve runs the setup page on addr until the user clicks Finish or ctx ends.
func (w *WebWizard) Serve(ctx context.Context, addr string, out io.Writer, openBrowser bool) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("cannot start the setup page on %s: %w", addr, err)
	}
	srv := &http.Server{Handler: w.Handler(), ReadHeaderTimeout: 10 * time.Second}
	port := ln.Addr().(*net.TCPAddr).Port
	fmt.Fprintln(out, "\nOpen the setup page in your browser:")
	host, _, _ := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	onNetwork := host == "" || (ip != nil && ip.IsUnspecified())
	loopback := host == "localhost" || (ip != nil && ip.IsLoopback())
	open := fmt.Sprintf("http://localhost:%d/?token=%s", port, w.token)
	switch {
	case onNetwork:
		if lip := defaultLocalAddress(); net.ParseIP(lip) != nil {
			fmt.Fprintf(out, "  http://%s/?token=%s\n", net.JoinHostPort(lip, strconv.Itoa(port)), w.token)
		}
	case !loopback:
		// only that address answers, localhost does not
		open = fmt.Sprintf("http://%s/?token=%s", net.JoinHostPort(host, strconv.Itoa(port)), w.token)
		fmt.Fprintf(out, "  %s\n", open)
	}
	if onNetwork || loopback {
		fmt.Fprintf(out, "  http://localhost:%d/?token=%s   (on this computer, or through an SSH tunnel:\n", port, w.token)
		fmt.Fprintf(out, "   ssh -L %d:localhost:%d <user>@<this-server>)\n", port, port)
	}
	if !loopback {
		fmt.Fprintln(out, "The page uses plain HTTP, so passwords are only shown on a local or tunnelled connection.")
	} else {
		fmt.Fprintf(out, "The page only answers on this computer. To open it from another computer on your network\ninstead of a tunnel, start with --ui-addr :%d (plain HTTP, anyone on the network could read the link).\n", port)
	}
	fmt.Fprintln(out, "Press Ctrl+C to stop.")
	if openBrowser {
		if err := launchBrowser(open); err == nil {
			fmt.Fprintln(out, "Opening the setup page in your browser...")
		}
	}

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
	case <-w.finish:
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	return nil
}

// Result returns the last finished run, if any.
func (w *WebWizard) Result() (*Result, error) {
	w.mu.Lock()
	j := w.current
	w.mu.Unlock()
	if j == nil {
		return nil, errAborted
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.done {
		return nil, errors.New("setup page closed while the installation was still running")
	}
	if j.err != "" {
		return j.result, errors.New(j.err)
	}
	return j.result, nil
}
