package extensions

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Masterminds/semver"
	"golang.org/x/net/idna"

	"github.com/owncloud/ocis/v2/services/web/pkg/config"
)

const (
	// DefaultMarketplaceURL is the marketplace index used when no repositories are configured,
	// it must match the default of the app-store web app.
	DefaultMarketplaceURL = "https://marketplace.owncloud.com/api/ocis/v1/apps.json"

	maxRedirects    = 3
	downloadTimeout = 60 * time.Second
	maxIndexBytes   = 10 << 20
)

// MarketplaceVersion is a single downloadable version of a marketplace extension.
type MarketplaceVersion struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	MinOCIS string `json:"minOCIS,omitempty"`
	// SHA256 is the optional hex encoded checksum of the archive.
	SHA256 string `json:"sha256,omitempty"`

	// indexURL is the index that lists the version.
	indexURL string
}

type marketplaceIndex struct {
	Apps []struct {
		ID       string               `json:"id"`
		Versions []MarketplaceVersion `json:"versions"`
	} `json:"apps"`
}

// Marketplace resolves and downloads extensions from the configured marketplace indexes.
type Marketplace struct {
	repoURLs        []string
	client          *http.Client
	ocisVersion     *semver.Version
	maxArchiveBytes int64
}

// NewMarketplace creates a Marketplace. Only HTTPS is allowed, redirects are capped,
// and requests time out after 60 seconds. Downloads are restricted to public addresses, see restrictedTransport.
func NewMarketplace(repoURLs []string, client *http.Client, ocisVersion *semver.Version) *Marketplace {
	c := http.Client{}
	if client != nil {
		c = *client
	}
	c.Transport = restrictedTransport(c.Transport)
	c.Timeout = downloadTimeout
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		if req.URL.Scheme != "https" {
			return errors.New("redirect to non-https url")
		}
		return nil
	}

	return &Marketplace{
		repoURLs:        repoURLs,
		client:          &c,
		ocisVersion:     ocisVersion,
		maxArchiveBytes: MaxArchiveBytes,
	}
}

// Resolve finds the given version of an extension in the marketplace indexes, the first match wins.
// An empty version resolves to the first listed compatible version, indexes list the newest version first
// (the App Store treats it as the most recent one as well).
func (m *Marketplace) Resolve(ctx context.Context, id, version string) (MarketplaceVersion, error) {
	var fetchErr error
	incompatible := false
	for _, repoURL := range m.repoURLs {
		// the index host itself may be internal, redirects to other internal hosts are refused
		index, err := m.fetchIndex(context.WithValue(ctx, dialPolicyKey{}, newDialPolicy(repoURL)), repoURL)
		if err != nil {
			fetchErr = err
			continue
		}

		for _, app := range index.Apps {
			if app.ID != id {
				continue
			}
			for _, v := range app.Versions {
				if version != "" && v.Version != version {
					continue
				}
				if !m.compatible(v.MinOCIS) {
					incompatible = true
					if version != "" {
						return MarketplaceVersion{}, ErrIncompatibleVersion
					}
					continue
				}
				v.indexURL = repoURL
				return v, nil
			}
		}
	}

	if incompatible {
		return MarketplaceVersion{}, ErrIncompatibleVersion
	}
	if fetchErr != nil {
		return MarketplaceVersion{}, fetchErr
	}
	return MarketplaceVersion{}, ErrUnknownExtension
}

func (m *Marketplace) compatible(minOCIS string) bool {
	if minOCIS == "" || m.ocisVersion == nil || m.ocisVersion.Equal(&semver.Version{}) {
		return true
	}
	minVersion, err := semver.NewVersion(minOCIS)
	if err != nil {
		return true
	}
	// pre-releases are ignored on both sides, like the App Store does
	running := semver.MustParse(fmt.Sprintf("%d.%d.%d", m.ocisVersion.Major(), m.ocisVersion.Minor(), m.ocisVersion.Patch()))
	required := semver.MustParse(fmt.Sprintf("%d.%d.%d", minVersion.Major(), minVersion.Minor(), minVersion.Patch()))
	return !running.LessThan(required)
}

func (m *Marketplace) get(ctx context.Context, rawURL string) (*http.Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return nil, errors.Join(ErrDownloadFailed, fmt.Errorf("refusing non-https url %q", redact(rawURL)))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.Join(ErrDownloadFailed, err)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			urlErr.URL = redact(urlErr.URL)
			// a location header that can't be parsed is quoted in the error
			if msg := urlErr.Err.Error(); urlQuery.MatchString(msg) || urlUserinfo.MatchString(msg) {
				urlErr.Err = errors.New(urlUserinfo.ReplaceAllString(urlQuery.ReplaceAllString(msg, ""), "//"))
			}
		}
		return nil, errors.Join(ErrDownloadFailed, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, errors.Join(ErrDownloadFailed, fmt.Errorf("unexpected status %d", resp.StatusCode))
	}
	return resp, nil
}

func (m *Marketplace) fetchIndex(ctx context.Context, repoURL string) (marketplaceIndex, error) {
	resp, err := m.get(ctx, repoURL)
	if err != nil {
		return marketplaceIndex{}, err
	}
	defer resp.Body.Close()

	var index marketplaceIndex
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxIndexBytes)).Decode(&index); err != nil {
		return marketplaceIndex{}, errors.Join(ErrDownloadFailed, err)
	}
	return index, nil
}

// Download fetches the archive of the given version into a temporary file.
// The returned cleanup function must be called once the archive is no longer needed.
func (m *Marketplace) Download(ctx context.Context, v MarketplaceVersion, dir string) (*zip.Reader, func(), error) {
	resp, err := m.get(context.WithValue(ctx, dialPolicyKey{}, newDialPolicy(v.indexURL)), v.URL)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	// the marketplace serves the archive, so its size, read and format errors are upstream failures
	if resp.ContentLength > m.maxArchiveBytes {
		return nil, nil, errors.Join(ErrDownloadFailed, ErrTooLarge)
	}

	hash := sha256.New()
	zr, cleanup, err := ReadArchive(io.TeeReader(resp.Body, hash), dir, m.maxArchiveBytes)
	if errors.Is(err, ErrReadFailed) || errors.Is(err, ErrTooLarge) || errors.Is(err, ErrInvalidArchive) {
		return nil, nil, errors.Join(ErrDownloadFailed, err)
	}
	if err != nil {
		return nil, nil, err
	}

	// the archive is executed in the browser of every user, it must be the one listed in the index
	if v.SHA256 != "" && !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), v.SHA256) {
		cleanup()
		return nil, nil, errors.Join(ErrDownloadFailed, fmt.Errorf("checksum mismatch for %q", redact(v.URL)))
	}
	return zr, cleanup, nil
}

// dialPolicyKey marks requests whose connections are restricted to public addresses.
type dialPolicyKey struct{}

// dialPolicy lists the hosts a restricted request may connect to regardless of their address.
type dialPolicy struct {
	mu      sync.Mutex
	allowed map[string]struct{}
}

// newDialPolicy allows the host of the index, internal marketplace mirrors serve the archives themselves.
func newDialPolicy(indexURL string) *dialPolicy {
	p := &dialPolicy{allowed: map[string]struct{}{}}
	if u, err := url.Parse(indexURL); err == nil && u.Host != "" {
		p.allow(u)
	}
	return p
}

func (p *dialPolicy) allow(u *url.URL) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.allowed[hostPort(u)] = struct{}{}
}

func (p *dialPolicy) allows(addr string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.allowed[strings.ToLower(addr)]
	return ok
}

// urlQuery and urlUserinfo match the query and the credentials of a url quoted in an error message.
var (
	urlQuery    = regexp.MustCompile(`\?[^\s"]*`)
	urlUserinfo = regexp.MustCompile(`//[^/\s"@]*@`)
)

// redact removes credentials and the query from a url before it is logged, signed download urls carry tokens there.
func redact(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "<invalid url>"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func hostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443", "socks5": "1080", "socks5h": "1080"}[u.Scheme]
	}
	host := u.Hostname()
	// the transport dials the ascii form of international names
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		host = ascii
	}
	return strings.ToLower(net.JoinHostPort(host, port))
}

var errInternalAddress = errors.New("refusing to connect to an internal address")

// internalRanges are not covered by netip.
var internalRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	// carrier-grade NAT, used e.g. for the metadata service of some cloud providers
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	// ipv4-compatible, ipv4-translated (SIIT), local-use NAT64 and Teredo addresses can reach internal ipv4 hosts
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"),
	// deprecated site-local addresses
	netip.MustParsePrefix("fec0::/10"),
}

var (
	// on ipv6-only networks with DNS64, every ipv4-only host resolves to a NAT64 address
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour = netip.MustParsePrefix("2002::/16")
)

func isPublic(a netip.Addr) bool {
	// prefixes never contain zoned addresses, the zone doesn't change the destination
	a = a.WithZone("").Unmap()
	// NAT64 and 6to4 addresses are as public as the ipv4 address they embed
	b := a.As16()
	switch {
	case nat64.Contains(a):
		return isPublic(netip.AddrFrom4([4]byte(b[12:16])))
	case sixToFour.Contains(a):
		return isPublic(netip.AddrFrom4([4]byte(b[2:6])))
	}
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range internalRanges {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// restrictedTransport keeps the download urls of an index from reaching internal hosts.
// The address is checked when connecting, so it also covers redirects and dns names resolving to internal addresses.
// A configured proxy is allowed, it decides itself which hosts are reachable.
func restrictedTransport(rt http.RoundTripper) *http.Transport {
	t, ok := rt.(*http.Transport)
	if !ok || t == nil {
		t = http.DefaultTransport.(*http.Transport)
	}
	t = t.Clone()
	// reused connections are not checked again, a connection to an index host must not serve a download from another index
	t.DisableKeepAlives = true
	// custom tls dialers would bypass the address check of DialContext
	t.DialTLSContext = nil
	t.DialTLS = nil //nolint:staticcheck // deprecated, but still used by the transport
	t.Dial = nil    //nolint:staticcheck // deprecated, but still used by the transport
	// http/2 shares connections between concurrent requests even without keep-alives
	t.Protocols = new(http.Protocols)
	t.Protocols.SetHTTP1(true)
	if t.TLSClientConfig != nil {
		t.TLSClientConfig = t.TLSClientConfig.Clone()
		t.TLSClientConfig.NextProtos = nil
	}

	proxy := t.Proxy
	t.Proxy = func(req *http.Request) (*url.URL, error) {
		if proxy == nil {
			return nil, nil
		}
		u, err := proxy(req)
		if p, ok := req.Context().Value(dialPolicyKey{}).(*dialPolicy); ok && u != nil {
			p.allow(u)
		}
		return u, err
	}

	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		if p, ok := ctx.Value(dialPolicyKey{}).(*dialPolicy); ok && !p.allows(addr) {
			d.Control = func(_, address string, _ syscall.RawConn) error {
				ap, err := netip.ParseAddrPort(address)
				if err != nil || !isPublic(ap.Addr()) {
					return errInternalAddress
				}
				return nil
			}
		}
		return d.DialContext(ctx, network, addr)
	}
	return t
}

// createTempFile creates the file archives are buffered in, tests replace it to simulate write errors.
var createTempFile = os.CreateTemp

// ReadArchive buffers the archive into a temporary file in dir and opens it, refusing archives above limit bytes.
// An empty dir uses the default temporary folder.
// The returned cleanup function must be called once the archive is no longer needed.
func ReadArchive(r io.Reader, dir string, limit int64) (*zip.Reader, func(), error) {
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, nil, err
		}
	}
	f, err := createTempFile(dir, tmpPrefix+"archive-*.zip")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}

	n, err := io.Copy(f, io.LimitReader(sourceReader{r, ErrReadFailed}, limit+1))
	if err != nil {
		cleanup()
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return nil, nil, ErrTooLarge
		}
		// write errors of the temporary file are problems of the server
		return nil, nil, err
	}
	if n > limit {
		cleanup()
		return nil, nil, ErrTooLarge
	}

	zr, err := zip.NewReader(f, n)
	if err != nil {
		cleanup()
		return nil, nil, errors.Join(ErrInvalidArchive, err)
	}

	return zr, cleanup, nil
}

// sourceReader marks errors of the archive source with tag, io.Copy returns the write errors of the destination as well.
type sourceReader struct {
	r   io.Reader
	tag error
}

func (s sourceReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = errors.Join(s.tag, err)
	}
	return n, err
}

// RepositoriesFromConfig returns the marketplace index urls configured for the app-store app,
// or the default marketplace if none are configured.
func RepositoriesFromConfig(apps map[string]config.App) []string {
	appStore, ok := apps["app-store"]
	if !ok || appStore.Config["repositories"] == nil {
		return []string{DefaultMarketplaceURL}
	}

	// the config is untyped, round-trip it through json to read it
	b, err := json.Marshal(appStore.Config["repositories"])
	if err != nil {
		return []string{DefaultMarketplaceURL}
	}
	var repositories []struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(b, &repositories); err != nil {
		return []string{DefaultMarketplaceURL}
	}

	urls := make([]string, 0, len(repositories))
	for _, r := range repositories {
		if r.URL != "" {
			urls = append(urls, r.URL)
		}
	}
	if len(urls) == 0 {
		return []string{DefaultMarketplaceURL}
	}
	return urls
}
