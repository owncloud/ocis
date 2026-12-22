package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode"
)

// TLS modes.
const (
	TLSLetsEncrypt = "letsencrypt" // public domain, certificate from Let's Encrypt
	TLSSelfSigned  = "selfsigned"  // local network, Traefik's self-signed certificate
	TLSExternal    = "external"    // behind the user's own web server, which does HTTPS
)

// Traefik routing modes.
const (
	ProxyFile   = "file"   // routes from a generated file, no Docker socket
	ProxyDocker = "docker" // routes from container labels, Docker socket mounted
)

// Runtimes.
const (
	RuntimeDocker = "docker" // Docker Compose, all features
	RuntimeBinary = "binary" // oCIS and Traefik binaries as system services, basic features
)

// Office suites.
const (
	OfficeNone       = "none"
	OfficeCollabora  = "collabora"
	OfficeOnlyOffice = "onlyoffice"
)

// Settings is everything the installer needs to know. It is stored in .env.
type Settings struct {
	Runtime   string
	Domain    string
	TLS       string
	Email     string
	HTTPPort  int
	HTTPSPort int
	Proxy     string

	Office         string
	CollaboraPort  int
	OnlyOfficePort int
	Search         bool
	Antivirus      bool
	Keycloak       bool
	KeycloakPort   int
	Vault          bool
	Extensions     bool // admins install web extensions from the App Store

	SMTPHost       string
	SMTPPort       int
	SMTPSender     string
	SMTPUsername   string
	SMTPPassword   string
	SMTPEncryption string

	ExternalSelfSigned bool // behind a web server that uses a self-signed certificate

	AccountEditLink string
	DataDir         string
	LogLevel        string

	AdminPassword          string
	CollaboraAdminPassword string
	OnlyOfficeSecret       string
	KeycloakAdminPassword  string
	KeycloakDBPassword     string

	Channel       string // ChannelStable or ChannelLatest
	OcisVersion   string // binary runtime: "latest" or a version like 8.2.4
	OcisImage     string
	OcisTag       string
	TraefikTag    string
	CollaboraTag  string
	OnlyOfficeTag string
	TikaTag       string
	ClamAVTag     string
	KeycloakTag   string
	PostgresTag   string
}

// DefaultSettings returns settings for a first installation.
func DefaultSettings() Settings {
	return Settings{
		Runtime:        RuntimeDocker,
		Channel:        ChannelStable,
		OcisVersion:    "latest",
		Domain:         defaultLocalAddress(),
		TLS:            TLSSelfSigned,
		HTTPPort:       80,
		HTTPSPort:      443,
		Proxy:          ProxyFile,
		Office:         OfficeNone,
		CollaboraPort:  9980,
		OnlyOfficePort: 9981,
		KeycloakPort:   8443,
		SMTPPort:       587,
		SMTPEncryption: "starttls",
		DataDir:        "./data",
		LogLevel:       "info",
		OcisImage:      "owncloud/ocis",
		OcisTag:        "latest",
		TraefikTag:     "v3.6.10",
		CollaboraTag:   "26.04.3.1.1",
		OnlyOfficeTag:  "9.3.1.1",
		TikaTag:        "latest-full",
		ClamAVTag:      "latest",
		KeycloakTag:    "26.2.5",
		PostgresTag:    "18-alpine",
	}
}

type envField struct {
	key     string
	comment string
	str     *string
	num     *int
	flag    *bool
}

// fields maps every setting to its .env key. The order is the order in .env.
func (s *Settings) fields() []envField {
	return []envField{
		{key: "RUNTIME", str: &s.Runtime, comment: "How oCIS runs: 'docker' (Docker Compose, all features) or 'binary'\n(oCIS and Traefik as system services, without Docker; basic features only)."},
		{key: "OCIS_DOMAIN", str: &s.Domain, comment: "Address of your cloud: a domain name (internet) or the IP/name of this computer (local network)."},
		{key: "TLS_MODE", str: &s.TLS, comment: "HTTPS certificate: 'letsencrypt' (needs a public domain), 'selfsigned' (local network;\nthe cloud makes its own certificate and browsers warn about it the first time)\nor 'external' (behind your own web server such as nginx, which does HTTPS;\nHTTPS_PORT is then the port of your web server)."},
		{key: "EXTERNAL_SELF_SIGNED", flag: &s.ExternalSelfSigned, comment: "With TLS_MODE=external: true if browsers warn about your web server's certificate\n(self-signed: made by yourself, not from Let's Encrypt or another provider)."},
		{key: "ACME_EMAIL", str: &s.Email, comment: "Optional email for Let's Encrypt expiry notices."},
		{key: "HTTP_PORT", num: &s.HTTPPort, comment: "Ports Traefik listens on. Let's Encrypt needs 80 and 443."},
		{key: "HTTPS_PORT", num: &s.HTTPSPort},
		{key: "TRAEFIK_PROVIDER", str: &s.Proxy, comment: "How Traefik learns its routes: 'file' (generated file, no Docker socket, safer)\nor 'docker' (container labels, mounts the Docker socket)."},
		{key: "OFFICE", str: &s.Office, comment: "Edit documents in the browser: 'none', 'collabora' or 'onlyoffice'."},
		{key: "COLLABORA_PORT", num: &s.CollaboraPort},
		{key: "ONLYOFFICE_PORT", num: &s.OnlyOfficePort},
		{key: "FULLTEXT_SEARCH", flag: &s.Search, comment: "Search inside documents (Apache Tika)."},
		{key: "ANTIVIRUS", flag: &s.Antivirus, comment: "Scan uploads for viruses (ClamAV)."},
		{key: "KEYCLOAK", flag: &s.Keycloak, comment: "Use Keycloak for login (required for VAULT)."},
		{key: "KEYCLOAK_PORT", num: &s.KeycloakPort},
		{key: "VAULT", flag: &s.Vault, comment: "Vault: an extra-protected storage area that needs multi-factor login."},
		{key: "EXTENSIONS", flag: &s.Extensions, comment: "Let admins install web extensions from the App Store. Only takes effect with\nan oCIS version that supports it."},
		{key: "SMTP_HOST", str: &s.SMTPHost, comment: "Email notifications. Leave SMTP_HOST empty to disable."},
		{key: "SMTP_PORT", num: &s.SMTPPort},
		{key: "SMTP_SENDER", str: &s.SMTPSender},
		{key: "SMTP_USERNAME", str: &s.SMTPUsername},
		{key: "SMTP_PASSWORD", str: &s.SMTPPassword},
		{key: "SMTP_ENCRYPTION", str: &s.SMTPEncryption, comment: "'starttls', 'ssltls' or 'none'."},
		{key: "ACCOUNT_EDIT_LINK", str: &s.AccountEditLink, comment: "Optional URL for the 'Edit' button on the account page (automatic with Keycloak)."},
		{key: "DATA_DIR", str: &s.DataDir, comment: "Where oCIS keeps its configuration and files."},
		{key: "LOG_LEVEL", str: &s.LogLevel, comment: "How much oCIS logs: 'error', 'warn', 'info' or 'debug'."},
		{key: "ADMIN_PASSWORD", str: &s.AdminPassword, comment: "Initial password of the 'admin' user. Only used on the very first start;\nchanging it here later has no effect - change it in the web UI instead."},
		{key: "COLLABORA_ADMIN_PASSWORD", str: &s.CollaboraAdminPassword, comment: "Generated secrets - keep them private."},
		{key: "ONLYOFFICE_SECRET", str: &s.OnlyOfficeSecret},
		{key: "KEYCLOAK_ADMIN_PASSWORD", str: &s.KeycloakAdminPassword},
		{key: "KEYCLOAK_DB_PASSWORD", str: &s.KeycloakDBPassword},
		{key: "OCIS_CHANNEL", str: &s.Channel, comment: "Which oCIS versions to install and update to: 'stable' (newest tested release;\nupdates stay on the same major version) or 'latest' (daily development build\nof the main branch, owncloud/ocis-rolling - for testing only, needs Docker)."},
		{key: "OCIS_BINARY_VERSION", str: &s.OcisVersion, comment: "Without Docker: oCIS version to download ('latest' or e.g. 8.2.4)."},
		{key: "OCIS_DOCKER_IMAGE", str: &s.OcisImage, comment: "Image versions. 'ocis-installer update' pulls new images for these tags."},
		{key: "OCIS_DOCKER_TAG", str: &s.OcisTag},
		{key: "TRAEFIK_DOCKER_TAG", str: &s.TraefikTag},
		{key: "COLLABORA_DOCKER_TAG", str: &s.CollaboraTag},
		{key: "ONLYOFFICE_DOCKER_TAG", str: &s.OnlyOfficeTag},
		{key: "TIKA_DOCKER_TAG", str: &s.TikaTag},
		{key: "CLAMAV_DOCKER_TAG", str: &s.ClamAVTag},
		{key: "KEYCLOAK_DOCKER_TAG", str: &s.KeycloakTag},
		{key: "POSTGRES_DOCKER_TAG", str: &s.PostgresTag},
	}
}

// LoadSettings reads settings from a .env file on top of the defaults.
func LoadSettings(e *EnvFile) (Settings, error) {
	s := DefaultSettings()
	for _, f := range s.fields() {
		v, ok := e.Get(f.key)
		if !ok {
			continue
		}
		switch {
		case f.str != nil:
			*f.str = v
		case f.num != nil:
			if v == "" {
				continue
			}
			n, err := strconv.Atoi(v)
			if err != nil {
				return s, fmt.Errorf("%s in .env must be a number, got %q", f.key, v)
			}
			*f.num = n
		case f.flag != nil:
			b, err := parseBool(v)
			if err != nil {
				return s, fmt.Errorf("%s in the .env file: %w", f.key, err)
			}
			*f.flag = b
		}
	}
	return s, nil
}

// SaveTo writes the settings into e, keeping everything else in the file.
func (s *Settings) SaveTo(e *EnvFile) {
	for _, f := range s.fields() {
		var v string
		switch {
		case f.str != nil:
			v = *f.str
		case f.num != nil:
			v = strconv.Itoa(*f.num)
		case f.flag != nil:
			v = strconv.FormatBool(*f.flag)
		}
		e.Set(f.key, v, f.comment)
	}
}

func parseBool(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "y", "on":
		return true, nil
	case "", "0", "false", "no", "n", "off":
		return false, nil
	}
	return false, fmt.Errorf("expected true or false, got %q", v)
}

// setVault switches the vault on or off. Keycloak comes with the vault; on a
// new installation it goes with it too. An existing installation keeps a
// Keycloak it has: its users log in there.
func (s *Settings) setVault(on, existing bool) {
	s.Vault = on
	if on || !existing {
		s.Keycloak = on
	}
}

// Normalize cleans up user input and applies feature dependencies.
func (s *Settings) Normalize() {
	d := strings.TrimSpace(strings.ToLower(s.Domain))
	if u, err := url.Parse(d); err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
		d = u.Hostname() // user pasted a URL
	}
	d = strings.TrimSuffix(strings.Trim(d, "[]"), "/")
	s.Domain = d
	s.Email = strings.TrimSpace(s.Email)
	s.SMTPHost = strings.TrimSpace(s.SMTPHost)
	s.AccountEditLink = strings.TrimSpace(s.AccountEditLink)
	s.DataDir = strings.TrimSpace(s.DataDir)
	if s.DataDir == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			s.DataDir = home
		}
	}
	s.LogLevel = strings.ToLower(strings.TrimSpace(s.LogLevel))
	if s.LogLevel == "" {
		s.LogLevel = "info" // like ${LOG_LEVEL:-info} in docker-compose.yml
	}
	if strings.HasPrefix(s.DataDir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			s.DataDir = filepath.Join(home, s.DataDir[2:])
		}
	}
	// docker compose reads "mydata/ocis-config" as the name of a volume;
	// only "./mydata" or an absolute path is a folder
	if d := s.DataDir; d != "" && !filepath.IsAbs(d) && d != "." && d != ".." &&
		!strings.HasPrefix(d, "./") && !strings.HasPrefix(d, "../") {
		s.DataDir = "./" + d
	}
	if s.Vault {
		s.Keycloak = true // vault needs multi-factor login, which needs Keycloak
	}
	if s.Office == "" {
		s.Office = OfficeNone
	}
	if s.Runtime == "" {
		s.Runtime = RuntimeDocker
	}
	if s.Channel == "" {
		s.Channel = ChannelStable
	}
	if s.OcisVersion == "" {
		s.OcisVersion = "latest"
	}
	s.OcisVersion = strings.TrimPrefix(strings.TrimSpace(s.OcisVersion), "v")
}

var hostnameRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// IsIP reports whether the address is an IP rather than a name.
func (s *Settings) IsIP() bool { return net.ParseIP(s.Domain) != nil }

// Validate returns a user-friendly error for invalid settings.
func (s *Settings) Validate() error {
	var errs []error
	ip := net.ParseIP(s.Domain)
	switch {
	case s.Domain == "":
		errs = append(errs, errors.New("the address of your cloud is missing"))
	case s.Runtime != RuntimeBinary && (s.Domain == "localhost" || (ip != nil && ip.IsLoopback())):
		errs = append(errs, errors.New("'localhost' does not work inside containers - use this computer's network IP or a name like ocis.localhost"))
	case s.Runtime == RuntimeBinary && runtime.GOOS == "darwin" && strings.HasSuffix(s.Domain, ".localhost"):
		// the oCIS binary cannot resolve *.localhost names, and on macOS the
		// installer runs without the admin rights to add them to /etc/hosts
		errs = append(errs, fmt.Errorf("without Docker on macOS, use 'localhost' instead of %q", s.Domain))
	case ip == nil && (len(s.Domain) > 253 || !hostnameRe.MatchString(s.Domain)):
		errs = append(errs, fmt.Errorf("%q is not a valid domain name", s.Domain))
	}
	switch s.TLS {
	case TLSLetsEncrypt:
		if ip != nil {
			errs = append(errs, errors.New("Let's Encrypt needs a domain name, not an IP address - choose the local network option instead"))
		} else if !strings.Contains(s.Domain, ".") || strings.HasSuffix(s.Domain, ".localhost") || strings.HasSuffix(s.Domain, ".local") || strings.HasSuffix(s.Domain, ".lan") {
			errs = append(errs, fmt.Errorf("Let's Encrypt needs a public domain name; %q only works in a local network", s.Domain))
		}
		if s.HTTPPort != 80 {
			errs = append(errs, errors.New("Let's Encrypt needs HTTP_PORT=80"))
		}
	case TLSSelfSigned, TLSExternal:
	default:
		errs = append(errs, fmt.Errorf("TLS_MODE must be %q, %q or %q", TLSLetsEncrypt, TLSSelfSigned, TLSExternal))
	}
	if s.Email != "" && !strings.Contains(s.Email, "@") {
		errs = append(errs, fmt.Errorf("%q is not a valid email address", s.Email))
	}
	if s.Channel != ChannelStable && s.Channel != ChannelLatest {
		errs = append(errs, fmt.Errorf("OCIS_CHANNEL must be %q or %q", ChannelStable, ChannelLatest))
	}
	switch s.Runtime {
	case RuntimeDocker:
	case RuntimeBinary:
		var needDocker []string
		if s.Office != OfficeNone {
			needDocker = append(needDocker, "office editing")
		}
		if s.Search {
			needDocker = append(needDocker, "full-text search")
		}
		if s.Antivirus {
			needDocker = append(needDocker, "antivirus")
		}
		if s.Vault || s.Keycloak {
			needDocker = append(needDocker, "vault/Keycloak")
		}
		if len(needDocker) > 0 {
			errs = append(errs, fmt.Errorf("%s need Docker - switch them off or run with Docker", strings.Join(needDocker, ", ")))
		}
		if err := binaryPlatformSupported(); err != nil {
			errs = append(errs, err)
		}
		if s.Channel == ChannelLatest {
			errs = append(errs, errors.New("'latest' (the daily development build) is only available with Docker - choose 'stable' without Docker"))
		}
	default:
		errs = append(errs, fmt.Errorf("RUNTIME must be %q or %q", RuntimeDocker, RuntimeBinary))
	}
	if s.Proxy != ProxyFile && s.Proxy != ProxyDocker {
		errs = append(errs, fmt.Errorf("TRAEFIK_PROVIDER must be %q or %q", ProxyFile, ProxyDocker))
	}
	if s.Office != OfficeNone && s.Office != OfficeCollabora && s.Office != OfficeOnlyOffice {
		errs = append(errs, fmt.Errorf("OFFICE must be %q, %q or %q", OfficeNone, OfficeCollabora, OfficeOnlyOffice))
	}
	if s.Vault && !s.Keycloak {
		errs = append(errs, errors.New("VAULT needs KEYCLOAK=true"))
	}
	seen := map[int]string{}
	for _, p := range s.publishedPorts() {
		if p.port < 1 || p.port > 65535 {
			errs = append(errs, fmt.Errorf("%s %d is not a valid port", p.name, p.port))
			continue
		}
		if other, dup := seen[p.port]; dup {
			errs = append(errs, fmt.Errorf("%s and %s both use port %d", other, p.name, p.port))
		}
		seen[p.port] = p.name
	}
	if s.SMTPHost != "" {
		if s.SMTPPort < 1 || s.SMTPPort > 65535 {
			errs = append(errs, errors.New("SMTP_PORT is not a valid port"))
		}
		switch s.SMTPEncryption {
		case "starttls", "ssltls", "none":
		default:
			errs = append(errs, errors.New("SMTP_ENCRYPTION must be 'starttls', 'ssltls' or 'none'"))
		}
	}
	if s.AccountEditLink != "" {
		if u, err := url.Parse(s.AccountEditLink); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, errors.New("the account edit link must be a full URL starting with https://"))
		}
	}
	switch s.LogLevel {
	case "panic", "fatal", "error", "warn", "info", "debug", "trace":
	default:
		errs = append(errs, fmt.Errorf("LOG_LEVEL must be 'error', 'warn', 'info' or 'debug', not %q", s.LogLevel))
	}
	if s.DataDir == "" {
		errs = append(errs, errors.New("the data folder is missing"))
	}
	errs = append(errs, s.controlCharErrors()...)
	return errors.Join(errs...)
}

// controlCharErrors rejects line breaks and other control characters in any
// text setting: they would end up as extra lines in .env and unit files.
func (s *Settings) controlCharErrors() []error {
	var errs []error
	v := reflect.ValueOf(s).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() != reflect.String {
			continue
		}
		if strings.ContainsFunc(f.String(), unicode.IsControl) {
			errs = append(errs, fmt.Errorf("%s must not contain line breaks or other control characters", v.Type().Field(i).Name))
		}
	}
	return errs
}

type namedPort struct {
	name string
	port int
}

// Local ports used behind an external web server. They only listen on
// 127.0.0.1 and differ from the public ports, so the web server can use those.
const (
	localOcisPort       = 9200
	localCollaboraPort  = 19980
	localOnlyOfficePort = 19981
	localKeycloakPort   = 18080
)

// External reports whether the user's own web server sits in front.
func (s *Settings) External() bool { return s.TLS == TLSExternal }

// localPorts lists the ports on 127.0.0.1 behind an external web server.
func (s *Settings) localPorts() []namedPort {
	ports := []namedPort{{"oCIS", localOcisPort}}
	switch s.Office {
	case OfficeCollabora:
		ports = append(ports, namedPort{"Collabora", localCollaboraPort})
	case OfficeOnlyOffice:
		ports = append(ports, namedPort{"OnlyOffice", localOnlyOfficePort})
	}
	if s.Keycloak {
		ports = append(ports, namedPort{"Keycloak", localKeycloakPort})
	}
	return ports
}

// publishedPorts lists the public ports: Traefik's, or the web server's.
func (s *Settings) publishedPorts() []namedPort {
	ports := []namedPort{{"HTTP_PORT", s.HTTPPort}, {"HTTPS_PORT", s.HTTPSPort}}
	if s.External() {
		ports = ports[1:] // the web server's HTTP port is none of our business
	}
	switch s.Office {
	case OfficeCollabora:
		ports = append(ports, namedPort{"COLLABORA_PORT", s.CollaboraPort})
	case OfficeOnlyOffice:
		ports = append(ports, namedPort{"ONLYOFFICE_PORT", s.OnlyOfficePort})
	}
	if s.Keycloak {
		ports = append(ports, namedPort{"KEYCLOAK_PORT", s.KeycloakPort})
	}
	return ports
}

// hostPort returns host[:port], leaving out the default HTTPS port.
func (s *Settings) hostPort(port int) string {
	h := s.Domain
	if strings.Contains(h, ":") { // IPv6
		h = "[" + h + "]"
	}
	if port == 443 {
		return h
	}
	return h + ":" + strconv.Itoa(port)
}

// URL is the address users open in the browser.
func (s *Settings) URL() string { return "https://" + s.hostPort(s.HTTPSPort) }

// CollaboraURL is the public address of Collabora.
func (s *Settings) CollaboraURL() string { return "https://" + s.hostPort(s.CollaboraPort) }

// OnlyOfficeURL is the public address of OnlyOffice.
func (s *Settings) OnlyOfficeURL() string { return "https://" + s.hostPort(s.OnlyOfficePort) }

// KeycloakURL is the public address of Keycloak.
func (s *Settings) KeycloakURL() string { return "https://" + s.hostPort(s.KeycloakPort) }

// Insecure reports whether oCIS has to accept self-signed certificates.
func (s *Settings) Insecure() bool {
	return s.TLS == TLSSelfSigned || (s.External() && s.ExternalSelfSigned)
}

// EditLink is the account edit link, automatic when Keycloak is used.
func (s *Settings) EditLink() string {
	if s.AccountEditLink != "" {
		return s.AccountEditLink
	}
	if s.Keycloak {
		return s.KeycloakURL() + "/realms/oCIS/account"
	}
	return ""
}

// FillSecrets generates any secret that is still empty.
func (s *Settings) FillSecrets() {
	for _, p := range []*string{&s.AdminPassword, &s.CollaboraAdminPassword, &s.OnlyOfficeSecret, &s.KeycloakAdminPassword, &s.KeycloakDBPassword} {
		if *p == "" {
			*p = randomPassword(24)
		}
	}
}

const passwordAlphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomPassword(n int) string {
	b := make([]byte, n)
	max := big.NewInt(int64(len(passwordAlphabet)))
	for i := range b {
		r, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err)
		}
		b[i] = passwordAlphabet[r.Int64()]
	}
	return string(b)
}

// defaultLocalAddress guesses this computer's address in the local network.
func defaultLocalAddress() string {
	route := ""
	// UDP "dial" sends no packets; it only selects the outgoing interface.
	if conn, err := net.Dial("udp", "192.0.2.1:9"); err == nil {
		if a, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			route = a.IP.String()
		}
		conn.Close()
	}
	var addrs []ifaceAddr
	if ifaces, err := net.Interfaces(); err == nil {
		for _, ifc := range ifaces {
			if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
				continue
			}
			as, _ := ifc.Addrs()
			for _, a := range as {
				if n, ok := a.(*net.IPNet); ok {
					addrs = append(addrs, ifaceAddr{ifc.Name, n.IP})
				}
			}
		}
	}
	if ip := pickLocalAddress(route, addrs); ip != "" {
		return ip
	}
	return "ocis.localhost"
}

type ifaceAddr struct {
	iface string
	ip    net.IP
}

// virtualIface matches VPN tunnels and virtual networks (Docker, VMs):
// other devices in the local network cannot reach their addresses.
var virtualIface = regexp.MustCompile(`^(bridge1[0-9][0-9]|utun|tun|tap|wg|tailscale|zt|ppp|ipsec|gif|stf|awdl|llw|anpi|docker|br-|veth|virbr|vboxnet|vmnet|vnic|cni|flannel|cali|lxc|lxd|podman|nordlynx|proton|mullvad)`)

// cgnat is 100.64.0.0/10, used by Tailscale and other VPNs.
var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// pickLocalAddress prefers a private IPv4 address on a real network
// interface. With a VPN on, the default route goes through the tunnel, and
// its address does not work for other devices (or even for this one).
func pickLocalAddress(route string, addrs []ifaceAddr) string {
	usable := func(a ifaceAddr) bool {
		ip := a.ip.To4()
		return ip != nil && ip.IsPrivate() && !cgnat.Contains(ip) && !virtualIface.MatchString(a.iface)
	}
	var first string
	for _, a := range addrs {
		if !usable(a) {
			continue
		}
		if a.ip.String() == route {
			return route
		}
		if first == "" {
			first = a.ip.String()
		}
	}
	if first != "" {
		return first
	}
	if ip := net.ParseIP(route); ip != nil && !ip.IsLoopback() {
		return route // nothing better found
	}
	return ""
}
