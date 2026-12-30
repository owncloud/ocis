package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// Prompter asks questions in the terminal.
type Prompter struct {
	ctx  context.Context
	in   *bufio.Reader
	out  io.Writer
	term *os.File // the terminal answers come from, nil when piped
}

// NewPrompter reads answers from in and writes questions to out. Cancelling
// ctx (Ctrl+C) ends the question that is waiting for an answer.
func NewPrompter(ctx context.Context, in io.Reader, out io.Writer) *Prompter {
	p := &Prompter{ctx: ctx, in: bufio.NewReader(in), out: out}
	if f, ok := in.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			p.term = f
		}
	}
	return p
}

var errAborted = errors.New("installation cancelled")

func (p *Prompter) line() (string, error) {
	type answer struct {
		l   string
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		l, err := p.in.ReadString('\n')
		ch <- answer{l, err}
	}()
	var a answer
	select {
	case <-p.ctx.Done():
		fmt.Fprintln(p.out)
		return "", errAborted
	case a = <-ch:
	}
	if a.err != nil && (a.l == "" || !errors.Is(a.err, io.EOF)) {
		if errors.Is(a.err, io.EOF) {
			return "", errAborted
		}
		return "", a.err
	}
	return strings.TrimSpace(a.l), nil
}

// stty changes the terminal the answers come from.
func (p *Prompter) stty(arg string) error {
	cmd := exec.Command("stty", arg)
	cmd.Stdin = p.term // stty works on its standard input
	return cmd.Run()
}

// Ask asks a free-text question; Enter keeps def.
func (p *Prompter) Ask(question, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(p.out, "%s [%s]: ", question, def)
	} else {
		fmt.Fprintf(p.out, "%s: ", question)
	}
	a, err := p.line()
	if err != nil {
		return "", err
	}
	if a == "" {
		return def, nil
	}
	return a, nil
}

// Secret asks for a password without showing it (when in a terminal).
func (p *Prompter) Secret(question string, hasValue bool) (string, error) {
	hint := ""
	if hasValue {
		hint = " (Enter keeps the current one)"
	}
	fmt.Fprintf(p.out, "%s%s: ", question, hint)
	if p.term != nil {
		if p.stty("-echo") == nil {
			defer func() {
				_ = p.stty("echo")
				fmt.Fprintln(p.out)
			}()
		}
	}
	return p.line()
}

// YesNo asks a yes/no question.
func (p *Prompter) YesNo(question string, def bool) (bool, error) {
	opts := "y/N"
	if def {
		opts = "Y/n"
	}
	for {
		fmt.Fprintf(p.out, "%s [%s]: ", question, opts)
		a, err := p.line()
		if err != nil {
			return false, err
		}
		if a == "" {
			return def, nil
		}
		if b, err := parseBool(a); err == nil {
			return b, nil
		}
		fmt.Fprintln(p.out, "  Please answer y or n.")
	}
}

// Choose asks the user to pick one option; def is 0-based.
func (p *Prompter) Choose(question string, options []string, def int) (int, error) {
	fmt.Fprintln(p.out, question)
	for i, o := range options {
		fmt.Fprintf(p.out, "  %d) %s\n", i+1, o)
	}
	for {
		fmt.Fprintf(p.out, "Choose 1-%d [%d]: ", len(options), def+1)
		a, err := p.line()
		if err != nil {
			return 0, err
		}
		if a == "" {
			return def, nil
		}
		if n, err := strconv.Atoi(a); err == nil && n >= 1 && n <= len(options) {
			return n - 1, nil
		}
		fmt.Fprintf(p.out, "  Please enter a number between 1 and %d.\n", len(options))
	}
}

func indexOf(list []string, v string) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return 0
}

// TerminalWizard asks all questions and updates s.
func TerminalWizard(ctx context.Context, p *Prompter, inst *Installation, s *Settings, dockerMissing bool) error {
	w := p.out
	fmt.Fprintln(w, "\nownCloud Infinite Scale installer")
	fmt.Fprintln(w, "=================================")
	if inst.Existing {
		fmt.Fprintf(w, "Found an existing installation in %s.\nPress Enter to keep a current value.\n", inst.Dir)
	} else {
		fmt.Fprintf(w, "This sets up oCIS in %s. Press Enter to accept a [default].\n", inst.Dir)
	}

	ask := true
	for {
		if ask {
			if err := askAll(p, inst, s, dockerMissing); err != nil {
				return err
			}
			s.Normalize()
			if err := s.Validate(); err != nil {
				fmt.Fprintf(w, "\nPlease fix the following and try again:\n  %s\n", strings.ReplaceAll(err.Error(), "\n", "\n  "))
				continue
			}
		}
		ask = false
		printSummary(w, inst, s)
		if dockerMissing && s.Runtime == RuntimeDocker && runtime.GOOS == "linux" {
			// the menu promised it: offer the install before the checks fail on it
			if err := ensureDocker(ctx, p, false); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				fmt.Fprintf(w, "\n%v\n", err)
			} else if _, _, err := dockerVersions(ctx); !errors.Is(err, errNoDocker) {
				dockerMissing = false
			}
		}
		fmt.Fprintln(w, "\nChecking this computer...")
		checks := RunChecks(ctx, inst.Dir, s)
		for _, c := range checks {
			fmt.Fprintf(w, "  %s %s: %s\n", checkIcon(c.Status), c.Name, c.Message)
		}
		if HasFailures(checks) {
			// ports in use: suggest free ones right away instead of asking everything again
			fixed, err := offerFreePorts(p, s, checks)
			if err != nil {
				return err
			}
			if fixed {
				continue
			}
			choice, err := p.Choose("\nSome checks failed. What now?", []string{
				"Check again (after fixing the problem, e.g. starting Docker or stopping another program)",
				"Change the settings",
				"Quit",
			}, 0)
			if err != nil {
				return err
			}
			switch choice {
			case 0:
				continue
			case 1:
				ask = true
				continue
			}
			return errors.New("checks failed - fix the problems above and run the installer again")
		}
		ok, err := p.YesNo("\nInstall with these settings?", true)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		again, err := p.YesNo("Change the settings?", true)
		if err != nil {
			return err
		}
		if !again {
			return errAborted
		}
		ask = true
	}
}

// offerFreePorts handles failed port checks: it finds free ports for the
// ones in use and asks once whether to use them.
func offerFreePorts(p *Prompter, s *Settings, checks []CheckResult) (bool, error) {
	busy := map[int]bool{}
	for _, c := range checks {
		if c.Status == CheckFail && c.Port > 0 {
			busy[c.Port] = true
		}
	}
	if len(busy) == 0 {
		return false, nil
	}
	if s.External() {
		fmt.Fprintln(p.out, "\nThe local ports oCIS needs behind your web server are in use by another program.\nStop that program (e.g. another oCIS installation), then check again.")
		return false, nil
	}
	// used: the port belongs to a part of this setup; fix: it may change
	targets := []struct {
		name      string
		dst       *int
		alt       int
		used, fix bool
	}{
		{"HTTP", &s.HTTPPort, 8080, true, s.TLS != TLSLetsEncrypt},
		{"HTTPS", &s.HTTPSPort, 8443, true, true},
		{"Collabora", &s.CollaboraPort, 9990, s.Office == OfficeCollabora, true},
		{"OnlyOffice", &s.OnlyOfficePort, 9991, s.Office == OfficeOnlyOffice, true},
		{"Keycloak", &s.KeycloakPort, 8843, s.Keycloak, true},
	}
	taken := map[int]bool{}
	for _, t := range targets {
		taken[*t.dst] = true
	}
	var changes []string
	plan := map[*int]int{}
	for _, t := range targets {
		if !t.used || !busy[*t.dst] {
			continue // a switched-off feature can share its default port
		}
		if !t.fix {
			fmt.Fprintf(p.out, "\nPort %d (%s) is in use, and Let's Encrypt needs exactly this port.\nStop the program that uses it - or choose \"Through my own web server\" if it is a web server like nginx that must keep running.\n", *t.dst, t.name)
			return false, nil
		}
		free := nextFreePort(t.alt, taken)
		if free == 0 {
			return false, nil
		}
		taken[free] = true
		plan[t.dst] = free
		changes = append(changes, fmt.Sprintf("%s %d -> %d", t.name, *t.dst, free))
	}
	if len(changes) == 0 {
		return false, nil
	}
	fmt.Fprintf(p.out, "\nSome ports are already used by another program on this computer.\n")
	if s.HTTPSPort != 443 || plan[&s.HTTPSPort] != 0 {
		fmt.Fprintln(p.out, "With another HTTPS port, the address of your cloud includes the port (e.g. https://name:8443).")
	}
	ok, err := p.YesNo("Use free ports instead ("+strings.Join(changes, ", ")+")?", true)
	if err != nil || !ok {
		return false, err
	}
	for dst, port := range plan {
		*dst = port
	}
	return true, nil
}

// nextFreePort returns the first free port from start on that is not taken.
func nextFreePort(start int, taken map[int]bool) int {
	for port := start; port < start+100 && port < 65536; port++ {
		if taken[port] {
			continue
		}
		if portFree("", port) == nil {
			return port
		}
	}
	return 0
}

func askAll(p *Prompter, inst *Installation, s *Settings, dockerMissing bool) error {
	w := p.out
	var err error

	fmt.Fprintln(w, "\n1. How to run")
	if dockerMissing {
		fmt.Fprintln(w, "Docker is not installed on this computer.")
	}
	runtimes := []string{RuntimeDocker, RuntimeBinary}
	dockerLabel := "With Docker - all features (recommended)"
	if dockerMissing && runtime.GOOS == "linux" {
		dockerLabel += " - the installer can install Docker for you"
	} else if dockerMissing {
		dockerLabel += " - install Docker Desktop first"
	}
	r, err := p.Choose("How should oCIS run?", []string{
		dockerLabel,
		"Without Docker - basic: oCIS with HTTPS and email, no office, search, antivirus or vault",
	}, indexOf(runtimes, s.Runtime))
	if err != nil {
		return err
	}
	s.Runtime = runtimes[r]
	basic := s.Runtime == RuntimeBinary
	if basic && runtime.GOOS == "linux" && os.Geteuid() != 0 {
		fmt.Fprintln(w, "Note: running without Docker sets up system services, so the installer needs sudo.")
	}

	fmt.Fprintln(w, "\n2. Access")
	access := map[string]int{TLSLetsEncrypt: 0, TLSSelfSigned: 1, TLSExternal: 2}[s.TLS]
	access, err = p.Choose("How will people reach your cloud?", []string{
		"From the internet, with my own domain name (e.g. cloud.example.com)",
		"Only in my home or office network",
		"Through my own web server (nginx, Apache, Caddy ...) that already handles HTTPS",
	}, access)
	if err != nil {
		return err
	}
	if access == 2 {
		s.TLS = TLSExternal
		fmt.Fprintln(w, "oCIS will only listen on this computer (127.0.0.1); your web server forwards to it.\nThe installer writes a ready-to-use nginx configuration.")
		if s.Domain, err = p.Ask("Public address of your cloud (domain name)", s.Domain); err != nil {
			return err
		}
		port, err := p.Ask("HTTPS port of your web server", strconv.Itoa(s.HTTPSPort))
		if err != nil {
			return err
		}
		if s.HTTPSPort, err = strconv.Atoi(port); err != nil {
			s.HTTPSPort = 0 // reported by Validate
		}
		fmt.Fprintln(w, "The installer checks your web server's HTTPS certificate itself - you do not need to know\nwhat kind it is. If you have none yet, the nginx steps at the end show how to get one.")
	} else if access == 0 {
		s.TLS = TLSLetsEncrypt
		s.HTTPPort = 80 // Let's Encrypt only checks port 80; an earlier local setup may have moved it
		def := s.Domain
		if cur := (&Settings{Domain: def}); cur.IsIP() || !strings.Contains(def, ".") || strings.HasSuffix(def, ".localhost") {
			def = ""
		}
		fmt.Fprintln(w, "Your domain must already point to this server (a DNS 'A' record),\nand ports 80 and 443 must be reachable from the internet.")
		if s.Domain, err = p.Ask("Domain name", def); err != nil {
			return err
		}
		if s.Email, err = p.Ask("Email for certificate expiry notices (optional)", s.Email); err != nil {
			return err
		}
	} else {
		s.TLS = TLSSelfSigned
		def := s.Domain
		if def == "" {
			def = defaultLocalAddress()
		}
		fmt.Fprintln(w, `Others in your network open the cloud with this computer's address.

About the security warning: in a home network the cloud cannot get an
official HTTPS certificate, so it makes its own. The first time, your browser
shows a warning such as "Your connection is not private". That is expected:
choose "Advanced" and then "Continue" (or "Accept the risk"). The connection
is still encrypted.`)
		if s.Domain, err = p.Ask("Address of this computer", def); err != nil {
			return err
		}
	}

	fmt.Fprintln(w, "\n3. Features")
	if basic {
		s.Office, s.Search, s.Antivirus, s.Vault, s.Keycloak = OfficeNone, false, false, false, false
		fmt.Fprintln(w, "Without Docker: office editing, full-text search, antivirus and the vault are not available.")
		return askMailAndRest(p, inst, s, basic)
	}
	offices := []string{OfficeNone, OfficeCollabora, OfficeOnlyOffice}
	o, err := p.Choose("Edit documents in the browser? (needs about 2 GB extra RAM)", []string{
		"No", "Yes, with Collabora Online", "Yes, with OnlyOffice",
	}, indexOf(offices, s.Office))
	if err != nil {
		return err
	}
	s.Office = offices[o]
	if s.Search, err = p.YesNo("Search inside documents (full-text search, ~1 GB RAM)?", s.Search); err != nil {
		return err
	}
	if s.Antivirus, err = p.YesNo("Scan uploads for viruses (ClamAV, ~1.5 GB RAM)?", s.Antivirus); err != nil {
		return err
	}
	vault, err := p.YesNo("Vault: extra-protected storage with multi-factor login (adds Keycloak, ~1 GB RAM)?", s.Vault)
	if err != nil {
		return err
	}
	s.setVault(vault, inst.Existing)
	return askMailAndRest(p, inst, s, basic)
}

func askMailAndRest(p *Prompter, inst *Installation, s *Settings, basic bool) error {
	w := p.out
	var err error
	if s.Extensions, err = p.YesNo("Let admins install web extensions from the App Store?", s.Extensions); err != nil {
		return err
	}
	mail, err := p.YesNo("Send email notifications (needs an existing mail server)?", s.SMTPHost != "")
	if err != nil {
		return err
	}
	if mail {
		if s.SMTPHost, err = p.Ask("  Mail server (SMTP host)", s.SMTPHost); err != nil {
			return err
		}
		port, err := p.Ask("  Port", strconv.Itoa(s.SMTPPort))
		if err != nil {
			return err
		}
		if s.SMTPPort, err = strconv.Atoi(port); err != nil {
			s.SMTPPort = 0 // reported by Validate
		}
		encs := []string{"starttls", "ssltls", "none"}
		e, err := p.Choose("  Encryption", []string{"STARTTLS (usually port 587)", "SSL/TLS (usually port 465)", "None"}, indexOf(encs, s.SMTPEncryption))
		if err != nil {
			return err
		}
		s.SMTPEncryption = encs[e]
		def := s.SMTPSender
		if def == "" {
			def = "ownCloud <noreply@" + s.Domain + ">"
		}
		if s.SMTPSender, err = p.Ask("  Sender", def); err != nil {
			return err
		}
		if s.SMTPUsername, err = p.Ask("  Username (empty if none)", s.SMTPUsername); err != nil {
			return err
		}
		if s.SMTPUsername != "" {
			pw, err := p.Secret("  Password", s.SMTPPassword != "")
			if err != nil {
				return err
			}
			if pw != "" {
				s.SMTPPassword = pw
			}
		}
	} else {
		s.SMTPHost = ""
	}

	if !s.Keycloak {
		link, err := p.Ask("Link for the 'Edit' button on the account page (optional, Enter to skip)", s.AccountEditLink)
		if err != nil {
			return err
		}
		s.AccountEditLink = link
	} else {
		fmt.Fprintln(w, "The account page's 'Edit' button will open Keycloak's account settings.")
	}

	fmt.Fprintln(w, "\n4. Technical details")
	note := ""
	if s.Extensions { // also with 'latest': stable may be chosen below
		fmt.Fprintln(w, extensionsCheckMsg)
		latest := " The 'latest' version below has them."
		if basic {
			latest = ""
		}
		support, version := inst.stableExtensionsSupport(p.ctx, inst.state(), s)
		note = extensionsNote(support, version, latest)
	}
	if basic {
		s.Channel = ChannelStable
		fmt.Fprintln(w, "oCIS version: stable (the daily development build is only available with Docker).")
		if note != "" {
			fmt.Fprintln(w, note)
		}
	} else {
		if note != "" {
			fmt.Fprintln(w, note)
		}
		channels := []string{ChannelStable, ChannelLatest}
		c, err := p.Choose("Which oCIS version?", []string{
			"Stable - the newest tested release (recommended). Updates bring fixes, but stay on the same major version",
			"Latest - the daily development build of the main branch: the newest features, but it can break any day. For testing only, never for important data",
		}, indexOf(channels, s.Channel))
		if err != nil {
			return err
		}
		s.Channel = channels[c]
	}
	if !s.External() { // the web server's ports were asked already
		if err := askPorts(p, s); err != nil {
			return err
		}
	}
	if !basic && !s.External() {
		modes := []string{ProxyFile, ProxyDocker}
		fmt.Fprintln(w, `Access to the Docker socket gives control over Docker on this server. Read more:
  Docker:  https://docs.docker.com/engine/security/#docker-daemon-attack-surface
  Traefik: https://doc.traefik.io/traefik/reference/install-configuration/providers/docker/#docker-api-access
           https://doc.traefik.io/traefik/reference/install-configuration/providers/others/file/`)
		m, err := p.Choose("How should Traefik (the HTTPS proxy) be set up?", []string{
			"With a generated config file, no Docker socket access (recommended, safer)",
			"With container labels and the Docker socket (like the oCIS examples)",
		}, indexOf(modes, s.Proxy))
		if err != nil {
			return err
		}
		s.Proxy = modes[m]
	}
	if inst.Existing {
		fmt.Fprintf(w, "Your files are stored in %s on this computer.\n(To move them, see \"Files and folders\" in the README.)\n", resolveDataDir(inst.Dir, s))
		return nil
	}
	def := resolveDataDir(inst.Dir, s)
	fmt.Fprintf(w, `
Where should your files be stored on this computer?
This is a normal folder on this computer, not inside Docker. oCIS keeps your
files and its own settings there, and they stay when oCIS is updated or the
containers are removed. Press Enter to use %s,
or enter a full path, for example on another drive: %s
`, def, exampleDataDir())
	ans, err := p.Ask("Folder", def)
	if err != nil {
		return err
	}
	if ans != def {
		s.DataDir = ans
	}
	return askAdminPassword(p, inst, s)
}

// askAdminPassword lets the user choose the admin password of a new
// installation; Enter generates one.
func askAdminPassword(p *Prompter, inst *Installation, s *Settings) error {
	if s.AdminPassword != "" || adminAccountExists(resolveDataDir(inst.Dir, s), s) {
		return nil // set by --admin-password, or oCIS already has its admin account
	}
	fmt.Fprintln(p.out, "\nThe user 'admin' manages your cloud. Choose its password (at least 8 characters),\nor press Enter and the installer generates a secure one and shows it at the end.")
	for {
		pw, err := p.Secret("Admin password", false)
		if err != nil {
			return err
		}
		if pw == "" {
			return nil
		}
		if err := checkAdminPassword(pw); err != nil {
			fmt.Fprintf(p.out, "  %v\n", err)
			continue
		}
		again, err := p.Secret("Repeat the admin password", false)
		if err != nil {
			return err
		}
		if again != pw {
			fmt.Fprintln(p.out, "  The passwords differ - please try again.")
			continue
		}
		s.AdminPassword = pw
		return nil
	}
}

// exampleDataDir is an example path on another drive for this system.
func exampleDataDir() string {
	if runtime.GOOS == "darwin" {
		return "/Volumes/MyDrive/ocis"
	}
	return "/mnt/bigdisk/ocis"
}

func printSummary(w io.Writer, inst *Installation, s *Settings) {
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	office := map[string]string{OfficeNone: "no", OfficeCollabora: "Collabora Online", OfficeOnlyOffice: "OnlyOffice"}[s.Office]
	cert := "Let's Encrypt"
	switch {
	case s.External():
		cert = "your own web server (nginx configuration is generated)"
	case s.Insecure():
		cert = "made by the cloud itself (browser warning the first time)"
	}
	mail := "no"
	if s.SMTPHost != "" {
		mail = s.SMTPHost
	}
	proxy := "config file (no Docker socket)"
	if s.Proxy == ProxyDocker {
		proxy = "container labels (Docker socket)"
	}
	run := "Docker"
	if s.Runtime == RuntimeBinary {
		run = "without Docker (system services)"
	}
	fmt.Fprintln(w, "\nSummary")
	fmt.Fprintf(w, "  Runs:                %s\n", run)
	fmt.Fprintf(w, "  Address:             %s\n", s.URL())
	fmt.Fprintf(w, "  oCIS version:        %s\n", map[string]string{ChannelStable: "stable (newest tested release)", ChannelLatest: "latest (daily development build, for testing only)"}[s.Channel])
	fmt.Fprintf(w, "  HTTPS certificate:   %s\n", cert)
	fmt.Fprintf(w, "  Office editing:      %s\n", office)
	fmt.Fprintf(w, "  Full-text search:    %s\n", yes(s.Search))
	fmt.Fprintf(w, "  Antivirus:           %s\n", yes(s.Antivirus))
	fmt.Fprintf(w, "  Vault (+ Keycloak):  %s\n", yes(s.Vault))
	fmt.Fprintf(w, "  App Store installs:  %s\n", yes(s.Extensions))
	if s.Keycloak && !s.Vault {
		fmt.Fprintf(w, "  Keycloak login:      yes\n")
	}
	fmt.Fprintf(w, "  Email notifications: %s\n", mail)
	if l := s.EditLink(); l != "" {
		fmt.Fprintf(w, "  Account edit link:   %s\n", l)
	}
	if s.Runtime == RuntimeDocker && !s.External() {
		fmt.Fprintf(w, "  Traefik routing:     %s\n", proxy)
	}
	fmt.Fprintf(w, "  Files stored in:     %s (on this computer)\n", resolveDataDir(inst.Dir, s))
}

func checkIcon(status string) string {
	switch status {
	case CheckOK:
		return "[ok]  "
	case CheckWarn:
		return "[warn]"
	}
	return "[FAIL]"
}

// PrintResult tells the user how to log in.
func PrintResult(w io.Writer, inst *Installation, r *Result) {
	fmt.Fprintln(w, "\noCIS is ready!")
	fmt.Fprintf(w, "  Open:      %s\n", r.URL)
	fmt.Fprintf(w, "  User:      %s\n", r.AdminUser)
	switch {
	case r.AdminPasswordUnknown:
		fmt.Fprintln(w, "  Password:  the one of the earlier installation (see the note below)")
	case r.AdminPassword != "" && r.AdminPasswordChosen:
		fmt.Fprintln(w, "  Password:  the one you chose")
	case r.AdminPassword != "" && r.FirstInstall:
		fmt.Fprintf(w, "  Password:  %s\n", r.AdminPassword)
		fmt.Fprintln(w, "             (write it down - change it after the first login)")
	case r.AdminPassword != "":
		fmt.Fprintf(w, "  Password:  %s\n", r.AdminPassword)
		fmt.Fprintln(w, "             (the initial password - if you changed it in oCIS, use your own)")
	default:
		fmt.Fprintln(w, "  Password:  unchanged")
	}
	if r.KeycloakURL != "" {
		fmt.Fprintf(w, "  Keycloak admin console: %s (user 'admin', password KEYCLOAK_ADMIN_PASSWORD in .env)\n", r.KeycloakURL)
	}
	if r.SelfSigned {
		fmt.Fprintln(w, `
  The first time, your browser shows a security warning ("Your connection is
  not private"). That is expected: choose "Advanced", then "Continue". The
  connection is still encrypted.`)
		if r.OfficeURL != "" {
			fmt.Fprintf(w, "  Do the same once for the office editor, or documents do not open:\n    open %s and continue.\n", r.OfficeURL)
		}
	}
	if r.NginxConfig != "" {
		switch {
		case r.NginxChanged:
			fmt.Fprintf(w, "\nThe nginx configuration changed (e.g. a new office port). Copy it to nginx again:\n")
			fmt.Fprintf(w, "  sudo cp %s /etc/nginx/conf.d/ocis.conf\n  sudo nginx -t && sudo systemctl reload nginx\n", r.NginxConfig)
			fmt.Fprintln(w, "  Then run 'ocis-installer apply' once more to connect the office apps.")
		case r.Reachable:
			fmt.Fprintf(w, "  Your web server forwards to oCIS. nginx configuration: %s\n", r.NginxConfig)
		default:
			fmt.Fprintf(w, "\nNext step - set up your web server:\n  The nginx configuration is in %s\n", r.NginxConfig)
			fmt.Fprintln(w, "  Follow the steps at the top of that file, then run 'ocis-installer apply' once more:")
			fmt.Fprintln(w, "  it checks your web server and connects the office apps.")
		}
	}
	for _, n := range r.Notes {
		fmt.Fprintf(w, "  Note: %s\n", n)
	}
	fmt.Fprintf(w, "\nSettings are in %s/.env. To change them later, run the installer again,\nor edit .env and run: ocis-installer apply --dir %s\n", inst.Dir, inst.Dir)
}

// askPorts lets the user move away from ports that are already taken.
func askPorts(p *Prompter, s *Settings) error {
	if s.TLS == TLSLetsEncrypt {
		fmt.Fprintln(p.out, "Let's Encrypt needs port 80; the cloud uses port 80 and 443 unless you change it.")
	}
	keep, err := p.YesNo(fmt.Sprintf("Use ports %d (HTTP) and %d (HTTPS)? Choose 'n' if another program already uses them", s.HTTPPort, s.HTTPSPort), true)
	if err != nil {
		return err
	}
	ports := []struct {
		label string
		dst   *int
		show  bool
	}{
		{"  HTTP port", &s.HTTPPort, !keep && s.TLS != TLSLetsEncrypt},
		{"  HTTPS port", &s.HTTPSPort, !keep},
		{"  Collabora port", &s.CollaboraPort, !keep && s.Office == OfficeCollabora},
		{"  OnlyOffice port", &s.OnlyOfficePort, !keep && s.Office == OfficeOnlyOffice},
		{"  Keycloak port", &s.KeycloakPort, !keep && s.Keycloak},
	}
	for _, pt := range ports {
		if !pt.show {
			continue
		}
		for {
			a, err := p.Ask(pt.label, strconv.Itoa(*pt.dst))
			if err != nil {
				return err
			}
			n, err := strconv.Atoi(a)
			if err == nil && n > 0 && n < 65536 {
				*pt.dst = n
				break
			}
			fmt.Fprintln(p.out, "  Please enter a number between 1 and 65535.")
		}
	}
	return nil
}
