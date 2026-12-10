package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Check outcomes.
const (
	CheckOK   = "ok"
	CheckWarn = "warn"
	CheckFail = "fail"
)

// CheckResult is the outcome of one pre-flight check.
type CheckResult struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Port    int    `json:"-"` // the port a port check is about
}

// featureRAM is a rough extra memory need per feature, in GB.
func featureRAM(s *Settings) float64 {
	ram := 1.0 // oCIS + Traefik
	if s.Office != OfficeNone {
		ram += 2
	}
	if s.Search {
		ram += 1
	}
	if s.Antivirus {
		ram += 1.5
	}
	if s.Keycloak {
		ram += 1
	}
	return ram
}

// RunChecks checks that the settings can work on this machine.
func RunChecks(ctx context.Context, dir string, s *Settings) []CheckResult {
	var res []CheckResult
	add := func(name, status, format string, args ...any) {
		res = append(res, CheckResult{Name: name, Status: status, Message: fmt.Sprintf(format, args...)})
	}

	if s.Runtime == RuntimeBinary {
		return append(res, binaryChecks(ctx, dir, s)...)
	}
	engine, composeV, err := dockerVersions(ctx)
	dockerOK := err == nil
	switch {
	case errors.Is(err, errNoDocker):
		add("Docker", CheckFail, "Docker is not installed. See https://docs.docker.com/engine/install/")
	case err != nil:
		add("Docker", CheckFail, "%v", err)
	case !versionAtLeast(composeV, 2, 24):
		add("Docker", CheckFail, "Docker Compose %s is too old, version 2.24 or newer is needed", composeV)
	default:
		add("Docker", CheckOK, "Docker %s with Compose %s", engine, composeV)
	}

	// ports: skip the ones our own running Traefik already holds
	var running map[string]bool
	if dockerOK {
		if _, err := os.Stat(filepath.Join(dir, "docker-compose.yml")); err == nil {
			running = runningServices(ctx, dir)
		}
	}
	ours := running["traefik"] || (s.External() && running["ocis"]) ||
		servicesRunning(ctx, dir, s) // switching from running without Docker
	return append(res, commonChecks(ctx, dir, s, ours)...)
}

// containersRunning reports whether this installation's Docker containers
// hold the ports (Traefik, or oCIS behind a web server). A switch to running
// without Docker removes them only after the checks.
func containersRunning(ctx context.Context, dir string, s *Settings) bool {
	if !fileExists(filepath.Join(dir, "docker-compose.yml")) {
		return false
	}
	if _, _, err := dockerVersions(ctx); err != nil {
		return false
	}
	running := runningServices(ctx, dir)
	return running["traefik"] || (s.External() && running["ocis"])
}

// servicesRunning reports whether this installation's services without
// Docker hold the ports: Traefik, or oCIS itself behind a web server.
func servicesRunning(ctx context.Context, dir string, s *Settings) bool {
	mgr, err := newServiceManager(dir)
	if err != nil {
		return false
	}
	if s.External() {
		return mgr.running(ctx, "ocis")
	}
	return mgr.running(ctx, "traefik")
}

// binaryChecks are the checks for running without Docker.
func binaryChecks(ctx context.Context, dir string, s *Settings) []CheckResult {
	var res []CheckResult
	if err := binaryPlatformSupported(); err != nil {
		res = append(res, CheckResult{Name: "System", Status: CheckFail, Message: err.Error()})
	} else if runtime.GOOS == "linux" && os.Geteuid() != 0 {
		res = append(res, CheckResult{Name: "Permissions", Status: CheckFail, Message: "running without Docker sets up system services - run the installer with sudo"})
	} else {
		res = append(res, CheckResult{Name: "System", Status: CheckOK, Message: fmt.Sprintf("oCIS and Traefik for %s/%s will be downloaded from GitHub", runtime.GOOS, runtime.GOARCH)})
	}
	// our own Traefik holds the ports when the installation is running
	// oCIS may be down (that is often why apply runs again) while our own
	// service still holds the ports; or Docker does, while switching
	ours := servicesRunning(ctx, dir, s) || containersRunning(ctx, dir, s)
	if data, err := os.ReadFile(filepath.Join(dir, ".env")); err == nil && !ours {
		if v := installedVersion(ParseEnv(data)); v != "" {
			client, url := ocisStatusURL(s)
			status, _, err := probe(ctx, client, url)
			ours = err == nil && status == 200
		}
	}
	res = append(res, commonChecks(ctx, dir, s, ours)...)
	if !ours && !s.External() {
		// oCIS itself listens on this port on 127.0.0.1, behind Traefik
		if err := portFree("127.0.0.1", localOcisPort); err != nil && !errors.Is(err, syscall.EACCES) {
			res = append(res, CheckResult{Name: fmt.Sprintf("Local port %d (oCIS)", localOcisPort), Status: CheckFail,
				Message: "already in use by another program (another oCIS?) - stop it first"})
		}
	}
	return res
}

// heldPorts lists the ports of the installation in dir as it is now. The
// checks run before the new settings are written, so .env is still the one
// the running installation uses.
func heldPorts(dir string) map[int]bool {
	held := map[int]bool{}
	data, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		return held
	}
	prev, err := LoadSettings(ParseEnv(data))
	if err != nil {
		return held
	}
	for _, p := range append(prev.publishedPorts(), prev.localPorts()...) {
		held[p.port] = true
	}
	return held
}

// checkProjectName finds another installation whose folder has the same
// name: the containers, services and agents are named after the folder, so
// the two would replace each other's.
func checkProjectName(ctx context.Context, dir string) *CheckResult {
	name := ProjectName(dir)
	fail := func(where string) *CheckResult {
		return &CheckResult{Name: "Installation name", Status: CheckFail, Message: fmt.Sprintf(
			"another installation%s also uses the name '%s' (from the folder name) - install into a folder with another name, for example --dir %s2", where, name, dir)}
	}
	if _, _, err := dockerVersions(ctx); err == nil {
		if out, err := dockerOutput(ctx, "", "compose", "ls", "--all", "--format", "json"); err == nil {
			var projects []struct{ Name, ConfigFiles string }
			if json.Unmarshal([]byte(out), &projects) == nil {
				own := filepath.Join(dir, "docker-compose.yml")
				for _, p := range projects {
					if p.Name == name && !composeUsesFile(p.ConfigFiles, own) {
						return fail(" in " + filepath.Dir(strings.SplitN(p.ConfigFiles, ",", 2)[0]))
					}
				}
			}
		}
	}
	var file string
	switch m := mustServiceManager(dir).(type) {
	case *systemdManager:
		file = filepath.Join("/etc/systemd/system", m.unit("ocis"))
	case *launchdManager:
		file = m.plist("ocis")
	}
	if data, err := os.ReadFile(file); err == nil && file != "" {
		text := string(data)
		// exact matches only: /srv/x/ocis must not count as /x/ocis
		if !strings.Contains(text, "("+unitValue(dir)+")\n") &&
			!strings.Contains(text, "<key>WorkingDirectory</key><string>"+html.EscapeString(dir)+"</string>") {
			return fail("")
		}
	}
	return nil
}

// composeUsesFile reports whether the comma-separated list of compose files
// of a project contains exactly file (symlinks resolved, e.g. macOS /tmp).
func composeUsesFile(configFiles, file string) bool {
	want := resolvedPath(file)
	for _, f := range strings.Split(configFiles, ",") {
		if f = strings.TrimSpace(f); f != "" && resolvedPath(f) == want {
			return true
		}
	}
	return false
}

func resolvedPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if r, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		return filepath.Join(r, filepath.Base(p))
	}
	return filepath.Clean(p)
}

func mustServiceManager(dir string) serviceManager {
	m, _ := newServiceManager(dir)
	return m
}

// commonChecks are the checks for both runtimes.
func commonChecks(ctx context.Context, dir string, s *Settings, portsOurs bool) []CheckResult {
	var res []CheckResult
	add := func(name, status, format string, args ...any) {
		res = append(res, CheckResult{Name: name, Status: status, Message: fmt.Sprintf(format, args...)})
	}
	ports := s.publishedPorts()
	listenHost := ""
	if s.External() {
		ports, listenHost = s.localPorts(), "127.0.0.1"
	}
	held := heldPorts(dir)
	for _, p := range ports {
		name := fmt.Sprintf("Port %d", p.port)
		if s.External() {
			name = fmt.Sprintf("Local port %d (%s)", p.port, p.name)
		}
		if portsOurs && held[p.port] {
			add(name, CheckOK, "used by this installation")
			continue
		}
		err := portFree(listenHost, p.port)
		switch {
		case err == nil:
			add(name, CheckOK, "free")
		case errors.Is(err, syscall.EACCES):
			add(name, CheckWarn, "could not be tested without admin rights (Docker will report it if it is in use)")
		default:
			add(name, CheckFail, "already in use by another program - stop it or choose another port")
			res[len(res)-1].Port = p.port
		}
	}

	switch {
	case s.External():
		add("HTTPS", CheckOK, "handled by your web server; the installer writes an nginx configuration for it")
		if !s.IsIP() {
			if _, err := net.DefaultResolver.LookupHost(ctx, s.Domain); err != nil {
				add("Domain "+s.Domain, CheckWarn, "does not resolve yet - your web server needs it to point to this computer")
			}
		}
	case s.TLS == TLSLetsEncrypt:
		res = append(res, checkDNS(ctx, s.Domain))
	default:
		add("HTTPS", CheckWarn, "your browser will show a security warning the first time - normal in a home network, the connection is still encrypted")
	}

	res = append(res, checkDataDir(ctx, dir, s))
	if c := checkProjectName(ctx, dir); c != nil {
		res = append(res, *c)
	}

	ram := featureRAM(s)
	if total := totalMemoryGB(); total > 0 && total < ram {
		add("Memory", CheckWarn, "the selected features need about %.1f GB of RAM, this computer has %.1f GB", ram, total)
	} else {
		add("Memory", CheckOK, "the selected features need about %.1f GB of RAM", ram)
	}
	return res
}

func checkDNS(ctx context.Context, domain string) CheckResult {
	name := "Domain " + domain
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, domain)
	if err != nil || len(ips) == 0 {
		return CheckResult{Name: name, Status: CheckFail, Message: "does not point to any server yet. Add a DNS 'A' record for it with your server's public IP address at your domain provider, then try again (changes can take a while to spread)"}
	}
	if allLoopback(ips) && hasOwnHostsEntry(domain) {
		return CheckResult{Name: name, Status: CheckWarn, Message: "points to 127.0.0.1 through the installer's entry in /etc/hosts, so the public DNS record cannot be checked from here - make sure it still points to this server"}
	}
	local := localIPs()
	var found []string
	for _, ip := range ips {
		found = append(found, ip.IP.String())
		if local[ip.IP.String()] && !ip.IP.IsLoopback() {
			return CheckResult{Name: name, Status: CheckOK, Message: "points to this server (" + ip.IP.String() + ")"}
		}
	}
	for _, ip := range ips {
		if ip.IP.IsPrivate() || ip.IP.IsLoopback() {
			return CheckResult{Name: name, Status: CheckFail, Message: fmt.Sprintf("points to %s, a private address - Let's Encrypt cannot reach it", ip.IP)}
		}
	}
	return CheckResult{Name: name, Status: CheckWarn, Message: fmt.Sprintf("points to %s. If that is your router's public IP, make sure ports 80 and 443 are forwarded to this computer", strings.Join(found, ", "))}
}

func allLoopback(ips []net.IPAddr) bool {
	for _, ip := range ips {
		if !ip.IP.IsLoopback() {
			return false
		}
	}
	return len(ips) > 0
}

func hasOwnHostsEntry(domain string) bool {
	data, err := os.ReadFile(hostsPath)
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(data), "\n") {
		if strings.Contains(l, hostsMarker) && slices.Contains(strings.Fields(strings.SplitN(l, "#", 2)[0]), domain) {
			return true
		}
	}
	return false
}

func localIPs() map[string]bool {
	m := map[string]bool{}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return m
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			m[n.IP.String()] = true
		}
	}
	return m
}

func checkDataDir(ctx context.Context, dir string, s *Settings) CheckResult {
	path := resolveDataDir(dir, s)
	name := "Folder for your files"
	// a drive that is not mounted: the folder would end up on the system disk
	if runtime.GOOS == "linux" && isRemovableMountPath(path) {
		if same, ok := sameFilesystemAsRoot(path); ok && same {
			return CheckResult{Name: name, Status: CheckFail, Message: fmt.Sprintf("%s is on the system disk - the drive does not seem to be mounted. Mount it (and add it to /etc/fstab so it is mounted at boot), then try again", path)}
		}
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return CheckResult{Name: name, Status: CheckFail, Message: fmt.Sprintf("cannot create %s: %v", path, err)}
	}
	f, err := os.CreateTemp(path, ".write-test-")
	if err != nil {
		return CheckResult{Name: name, Status: CheckFail, Message: fmt.Sprintf("%s is not writable: %v", path, err)}
	}
	f.Close()
	os.Remove(f.Name())
	// Docker Desktop only reaches the folders it shares
	if runtime.GOOS == "darwin" && s.Runtime == RuntimeDocker {
		if out, err := dockerOutput(ctx, "", "run", "--rm", "-v", path+":/check", "alpine:3", "true"); err != nil {
			low := strings.ToLower(out)
			if strings.Contains(low, "mounts denied") || strings.Contains(low, "not shared") || strings.Contains(low, "file sharing") {
				return CheckResult{Name: name, Status: CheckFail, Message: fmt.Sprintf("Docker Desktop cannot use %s - it only shares some folders (by default /Users, /Volumes, /private and /tmp). Add this folder in Docker Desktop -> Settings -> Resources -> File sharing, or choose a folder under /Users or /Volumes", path)}
			}
		}
	}
	if free := freeDiskGB(path); free >= 0 && free < 5 {
		return CheckResult{Name: name, Status: CheckWarn, Message: fmt.Sprintf("%s has only %.1f GB free", path, free)}
	}
	return CheckResult{Name: name, Status: CheckOK, Message: path + " (on this computer)"}
}

// portFree tests whether port can be opened. Without a host it tests IPv4
// and IPv6 separately: a program may hold only one of them (on macOS a dual
// stack test passes although 0.0.0.0:port is taken), and Docker needs both.
func portFree(host string, port int) error {
	addrs := []struct{ network, addr string }{{"tcp", net.JoinHostPort(host, strconv.Itoa(port))}}
	if host == "" {
		addrs = []struct{ network, addr string }{
			{"tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(port))},
			{"tcp6", net.JoinHostPort("::", strconv.Itoa(port))},
		}
	}
	for _, a := range addrs {
		l, err := net.Listen(a.network, a.addr)
		if err != nil {
			if a.network == "tcp6" && !errors.Is(err, syscall.EADDRINUSE) && !errors.Is(err, syscall.EACCES) {
				continue // no IPv6 on this computer
			}
			return err
		}
		l.Close()
	}
	return nil
}

// isRemovableMountPath reports whether path is where extra drives are mounted.
func isRemovableMountPath(path string) bool {
	for _, p := range []string{"/mnt/", "/media/", "/run/media/"} {
		if strings.HasPrefix(path+"/", p) && len(path) > len(p) {
			return true
		}
	}
	return false
}

// sameDataDir reports whether a and b use the same data folder, however
// it is written ("mydata", "./mydata/", an absolute path).
func sameDataDir(dir string, a, b *Settings) bool {
	return filepath.Clean(resolveDataDir(dir, a)) == filepath.Clean(resolveDataDir(dir, b))
}

func resolveDataDir(dir string, s *Settings) string {
	if filepath.IsAbs(s.DataDir) {
		return s.DataDir
	}
	return filepath.Join(dir, s.DataDir)
}

// HasFailures reports whether any check failed.
func HasFailures(res []CheckResult) bool {
	for _, r := range res {
		if r.Status == CheckFail {
			return true
		}
	}
	return false
}
