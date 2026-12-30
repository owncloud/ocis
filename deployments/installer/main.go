// Command ocis-installer sets up ownCloud Infinite Scale with Docker Compose
// and Traefik, using a terminal or browser wizard. It does not change oCIS
// itself: it only generates the deployment files around the official image.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

const usage = `ocis-installer - set up ownCloud Infinite Scale (oCIS)

Usage:
  ocis-installer [install] [flags]      set up oCIS, or change an existing setup
  ocis-installer apply     [--dir DIR]  apply changes made by hand in .env
  ocis-installer check     [--dir DIR]  check this computer for problems
  ocis-installer update    [--dir DIR]  back up the configuration, download new versions, restart
  ocis-installer status    [--dir DIR]  show what is running
  ocis-installer stop      [--dir DIR]  stop oCIS
  ocis-installer start     [--dir DIR]  start oCIS again
  ocis-installer uninstall [--dir DIR] [--delete-data] [--yes]
                                        remove oCIS; files are kept unless you choose to delete them

Install flags:
  --dir DIR          installation folder (default: %s)
  --ui               use the setup page in the browser instead of the terminal
  --ui-addr ADDR     address of the setup page (default: 127.0.0.1:8888, only this
                     computer; :8888 opens it to the network over plain HTTP)
  --no-browser       do not open the setup page automatically
  --yes              no questions; use the flags below and the current settings
  --without-docker   run oCIS and Traefik as system services instead of Docker
                     (basic: no office, search, antivirus or vault)
  --channel NAME     stable (newest tested release, default) or latest (daily
                     development build of the main branch, testing only, needs Docker)
  --domain NAME      domain name or address of this computer
  --data-dir PATH    folder on this computer for your files (default: data
                     inside the installation folder)
  --admin-password PW  password of the user 'admin' for a new installation (at
                     least 8 characters; default: a generated one). Other users
                     of this computer can see it in the process list.
  --letsencrypt      get a Let's Encrypt certificate (needs a public domain)
  --email ADDR       email for Let's Encrypt
  --web-server       behind your own web server (nginx ...) that handles HTTPS;
                     --https-port is then your web server's port
  --web-server-self-signed   trust your web server's own certificate even if the
                     installer cannot check it (it is normally detected)
  --office NAME      none, collabora or onlyoffice
  --search           enable full-text search
  --antivirus        enable antivirus
  --vault            enable the vault (adds Keycloak)
  --extensions       let admins install web extensions from the App Store
  --proxy MODE       file (no Docker socket) or docker (labels + socket)
  --http-port N, --https-port N   ports for Traefik
  --no-start         only write the files
  --skip-checks      start even if checks fail
  --timeout D        how long to wait for the services (default: 15m)

Switch a feature off with --NAME=false, e.g. --antivirus=false.
Other settings (email, ports of the office suites, Keycloak, image versions)
are in .env - edit them and run "ocis-installer apply".

apply, update and check also accept --dir and --skip-checks.
`

func defaultDir() string {
	if os.Geteuid() == 0 {
		return "/opt/ocis"
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "ocis")
	}
	return "ocis"
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return // usage was printed
		}
		if errors.Is(err, errAborted) {
			fmt.Fprintln(os.Stderr, "Cancelled - nothing was started.")
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "\nError:", err)
		os.Exit(1)
	}
}

// parseFlags parses args and refuses anything left over: the flag package
// stops at the first argument that is not a flag and ignores the rest.
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q - write the command first (ocis-installer status --dir ...) and yes/no options as --search or --search=false", fs.Arg(0))
	}
	return nil
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	cmd := "install"
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	log := func(format string, a ...any) { fmt.Fprintf(out, format+"\n", a...) }

	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() { fmt.Fprintf(out, usage, defaultDir()) }
	dir := fs.String("dir", defaultDir(), "")

	switch cmd {
	case "help", "-h", "--help":
		fs.Usage()
		return nil
	case "install":
		return runInstall(ctx, fs, dir, args, in, out, log)
	case "stop", "start", "uninstall":
		return runLifecycle(ctx, cmd, fs, dir, args, in, out, log)
	case "apply", "check", "update", "status":
		skip := fs.Bool("skip-checks", false, "")
		if err := parseFlags(fs, args); err != nil {
			return err
		}
		inst, err := OpenInstallation(*dir)
		if err != nil {
			return err
		}
		if cmd == "check" {
			s := inst.Settings
			for _, c := range RunChecks(ctx, inst.Dir, &s) {
				log("%s %s: %s", checkIcon(c.Status), c.Name, c.Message)
			}
			return nil
		}
		if !inst.Existing {
			return fmt.Errorf("no installation found in %s (use --dir, or run 'ocis-installer' to install)", inst.Dir)
		}
		switch cmd {
		case "status":
			if inst.Settings.Runtime == RuntimeBinary {
				mgr, err := newServiceManager(inst.Dir)
				if err != nil {
					return err
				}
				if err := mgr.status(ctx, out); err != nil {
					return err
				}
				log("\nLogs: %s", mgr.logsHint())
			} else {
				c := exec.CommandContext(ctx, "docker", "compose", "ps")
				c.Dir, c.Stdout, c.Stderr = inst.Dir, out, out
				if err := c.Run(); err != nil {
					return err
				}
			}
			log("\nAddress: %s", inst.Settings.URL())
			return nil
		case "update":
			if _, err := inst.Backup(ctx, log); err != nil {
				return err
			}
		}
		res, err := inst.Apply(ctx, inst.Settings, log, ApplyOptions{Start: true, Pull: cmd == "update", SkipChecks: *skip})
		if err != nil {
			return err
		}
		PrintResult(out, inst, res)
		return nil
	default:
		fs.Usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func runInstall(ctx context.Context, fs *flag.FlagSet, dir *string, args []string, in io.Reader, out io.Writer, log Logger) error {
	ui := fs.Bool("ui", false, "")
	// only this computer by default: the page uses plain HTTP, and its token
	// would let anyone on the network who reads it set up this installation
	uiAddr := fs.String("ui-addr", "127.0.0.1:8888", "")
	noBrowser := fs.Bool("no-browser", false, "")
	yes := fs.Bool("yes", false, "")
	withoutDocker := fs.Bool("without-docker", false, "")
	noStart := fs.Bool("no-start", false, "")
	skip := fs.Bool("skip-checks", false, "")
	domain := fs.String("domain", "", "")
	channel := fs.String("channel", "", "")
	dataDir := fs.String("data-dir", "", "")
	adminPassword := fs.String("admin-password", "", "")
	le := fs.Bool("letsencrypt", false, "")
	webServer := fs.Bool("web-server", false, "")
	webServerSelfSigned := fs.Bool("web-server-self-signed", false, "")
	email := fs.String("email", "", "")
	office := fs.String("office", "", "")
	search := fs.Bool("search", false, "")
	antivirus := fs.Bool("antivirus", false, "")
	vault := fs.Bool("vault", false, "")
	extensions := fs.Bool("extensions", false, "")
	proxy := fs.String("proxy", "", "")
	httpPort := fs.Int("http-port", 0, "")
	httpsPort := fs.Int("https-port", 0, "")
	timeout := fs.Duration("timeout", 15*time.Minute, "")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	// one prompter for all questions: it buffers piped answers ahead
	prompter := NewPrompter(ctx, in, out)

	inst, err := OpenInstallation(*dir)
	if err != nil {
		return err
	}
	s := inst.Settings
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "domain":
			s.Domain = *domain
		case "channel":
			s.Channel = *channel
		case "data-dir":
			if next := (Settings{DataDir: *dataDir}); inst.Existing && !sameDataDir(inst.Dir, &s, &next) {
				log("Note: your files stay in %s - move them by hand (see \"Files and folders\" in the README)", resolveDataDir(inst.Dir, &s))
			}
			s.DataDir = *dataDir
		case "letsencrypt":
			s.TLS = TLSSelfSigned
			if *le {
				s.TLS = TLSLetsEncrypt
			}
		case "web-server":
			if *webServer {
				s.TLS = TLSExternal
			} else if s.TLS == TLSExternal {
				s.TLS = TLSSelfSigned
			}
		case "web-server-self-signed":
			s.ExternalSelfSigned = *webServerSelfSigned
		case "email":
			s.Email = *email
		case "office":
			s.Office = *office
		case "search":
			s.Search = *search
		case "antivirus":
			s.Antivirus = *antivirus
		case "vault":
			s.setVault(*vault, inst.Existing)
		case "extensions":
			s.Extensions = *extensions
		case "proxy":
			s.Proxy = *proxy
		case "http-port":
			s.HTTPPort = *httpPort
		case "https-port":
			s.HTTPSPort = *httpsPort
		case "without-docker":
			s.Runtime = RuntimeDocker
			if *withoutDocker {
				s.Runtime = RuntimeBinary
			}
		}
	})
	if *adminPassword != "" {
		if adminAccountExists(resolveDataDir(inst.Dir, &s), &s) {
			return errors.New("--admin-password: oCIS already has an admin account in this data folder - change its password after logging in")
		}
		if err := checkAdminPassword(*adminPassword); err != nil {
			return fmt.Errorf("--admin-password: %w", err)
		}
		s.AdminPassword = *adminPassword
	}
	_, _, dockerErr := dockerVersions(ctx)
	dockerMissing := errors.Is(dockerErr, errNoDocker)
	runtimeChosen := inst.Existing
	fs.Visit(func(f *flag.Flag) { runtimeChosen = runtimeChosen || f.Name == "without-docker" })
	if dockerMissing && !runtimeChosen {
		s.Runtime = RuntimeBinary // suggest the option that works right away
	}
	opt := ApplyOptions{Start: !*noStart, SkipChecks: *skip, Timeout: *timeout}

	switch {
	case *ui:
		if dockerMissing {
			log("Docker is not installed. The setup page offers to run oCIS without Docker (basic features).")
			log("For office editing, search, antivirus or the vault, install Docker first and start the installer again.")
		}
		w := NewWebWizard(inst, s, opt, log)
		if err := w.Serve(ctx, *uiAddr, out, !*noBrowser); err != nil {
			return err
		}
		res, err := w.Result()
		if err != nil {
			return err
		}
		PrintResult(out, inst, res)
		return nil
	case !*yes:
		if err := TerminalWizard(ctx, prompter, inst, &s, dockerMissing); err != nil {
			return err
		}
	default: // the wizard tells this before the version choice
		if s.Extensions && s.Channel == ChannelStable {
			log(extensionsCheckMsg)
			latest := ""
			if s.Runtime == RuntimeDocker {
				latest = " The 'latest' version has them (--channel latest)."
			}
			support, version := inst.stableExtensionsSupport(ctx, inst.state(), &s)
			if note := extensionsNote(support, version, latest); note != "" {
				log("%s", note)
			}
		}
	}
	if opt.Start && s.Runtime == RuntimeDocker {
		if err := ensureDocker(ctx, prompter, *yes); err != nil {
			return err
		}
	}
	res, err := inst.Apply(ctx, s, log, opt)
	if err != nil {
		return err
	}
	if !opt.Start {
		log("Files written to %s. Start with: ocis-installer apply --dir %s", inst.Dir, inst.Dir)
		return nil
	}
	PrintResult(out, inst, res)
	return nil
}

// ensureDocker offers to install Docker on Linux when it is missing.
func ensureDocker(ctx context.Context, p *Prompter, nonInteractive bool) error {
	_, _, err := dockerVersions(ctx)
	if !errors.Is(err, errNoDocker) {
		return nil // other problems are reported by the checks
	}
	if runtime.GOOS != "linux" {
		return errors.New("Docker is not installed. Install Docker Desktop from https://www.docker.com/products/docker-desktop/ and run the installer again, or choose to run without Docker")
	}
	if nonInteractive {
		return errors.New("Docker is not installed. Install it with: curl -fsSL https://get.docker.com | sh - or use --without-docker")
	}
	ok, err := p.YesNo("Docker is not installed. Install it now with Docker's official script (get.docker.com)?", true)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("Docker is needed - install it and run the installer again")
	}
	script := "curl -fsSL https://get.docker.com | sh"
	if os.Geteuid() != 0 {
		script = "curl -fsSL https://get.docker.com | sudo sh"
	}
	c := exec.CommandContext(ctx, "sh", "-c", script)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, p.out, p.out
	if err := c.Run(); err != nil {
		return fmt.Errorf("installing Docker failed: %w", err)
	}
	return nil
}

// runLifecycle handles stop, start and uninstall.
func runLifecycle(ctx context.Context, cmd string, fs *flag.FlagSet, dir *string, args []string, in io.Reader, out io.Writer, log Logger) error {
	deleteData := fs.Bool("delete-data", false, "")
	yes := fs.Bool("yes", false, "")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	inst, err := OpenInstallation(*dir)
	if err != nil {
		return err
	}
	if !inst.Existing {
		return fmt.Errorf("no installation found in %s (use --dir)", inst.Dir)
	}
	if inst.Settings.Runtime == RuntimeBinary && runtime.GOOS == "linux" && os.Geteuid() != 0 {
		return errLinuxNeedsRoot
	}
	switch cmd {
	case "stop":
		if err := inst.Stop(ctx, log); err != nil {
			return err
		}
		log("oCIS is stopped. Start it again with: ocis-installer start --dir %s", inst.Dir)
		return nil
	case "start":
		if err := inst.Start(ctx, log); err != nil {
			return err
		}
		log("oCIS is running at %s", inst.Settings.URL())
		return nil
	}
	// uninstall
	if !*yes {
		p := NewPrompter(ctx, in, out)
		ok, err := p.YesNo(fmt.Sprintf("Remove oCIS installed in %s from this computer?", inst.Dir), false)
		if err != nil {
			return err
		}
		if !ok {
			return errAborted
		}
		if !*deleteData {
			if *deleteData, err = p.YesNo("Also delete all files, users and settings? This cannot be undone", false); err != nil {
				return err
			}
		}
	}
	if err := inst.Uninstall(ctx, log, *deleteData); err != nil {
		return err
	}
	log("oCIS was removed.")
	return nil
}
