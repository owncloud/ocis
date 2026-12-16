package extensions_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/Masterminds/semver"
	"github.com/stretchr/testify/require"

	"github.com/owncloud/ocis/v2/services/web/pkg/config"
	"github.com/owncloud/ocis/v2/services/web/pkg/extensions"
)

func zipBytes(t *testing.T) []byte {
	t.Helper()
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	for _, e := range appEntries("foo/") {
		w, err := zw.Create(e.name)
		require.NoError(t, err)
		_, _ = w.Write([]byte(e.content))
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

type marketplaceServer struct {
	*httptest.Server
	zip []byte
}

func newMarketplaceServer(t *testing.T) *marketplaceServer {
	t.Helper()
	ms := &marketplaceServer{zip: zipBytes(t)}
	mux := http.NewServeMux()
	ms.Server = httptest.NewTLSServer(mux)
	t.Cleanup(ms.Close)

	mux.HandleFunc("/apps.json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"apps": []map[string]any{
				{
					"id": "foo",
					"versions": []map[string]any{
						{"version": "2.0.0", "minOCIS": "99.0.0", "url": ms.URL + "/foo-2.0.0.zip"},
						{"version": "1.0.0", "minOCIS": "5.0.0", "url": ms.URL + "/foo-1.0.0.zip"},
						{"version": "0.9.0", "url": strings.Replace(ms.URL, "https://", "http://", 1) + "/foo-1.0.0.zip"},
						{"version": "0.8.0", "url": ms.URL + "/redirect/4"},
						{"version": "0.7.0", "url": ms.URL + "/redirect/3"},
						{"version": "0.6.0", "url": ms.URL + "/huge.zip"},
						{"version": "0.5.0", "url": ms.URL + "/missing.zip"},
						{"version": "0.4.0", "url": ms.URL + "/huge-chunked.zip"},
					},
				},
				{
					"id": "checked",
					"versions": []map[string]any{
						{"version": "1.0.0", "sha256": fmt.Sprintf("%x", sha256.Sum256(ms.zip)), "url": ms.URL + "/foo-1.0.0.zip"},
						{"version": "0.9.0", "sha256": strings.Repeat("0", 64), "url": ms.URL + "/foo-1.0.0.zip"},
					},
				},
				{
					"id":       "future",
					"versions": []map[string]any{{"version": "1.0.0", "minOCIS": "99.0.0", "url": ms.URL + "/foo-1.0.0.zip"}},
				},
			},
		})
	})
	mux.HandleFunc("/foo-1.0.0.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(ms.zip)
	})
	mux.HandleFunc("/redirect/{n}", func(w http.ResponseWriter, r *http.Request) {
		var n int
		_, _ = fmt.Sscanf(r.PathValue("n"), "%d", &n)
		if n <= 1 {
			http.Redirect(w, r, "/foo-1.0.0.zip", http.StatusFound)
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/redirect/%d", n-1), http.StatusFound)
	})
	mux.HandleFunc("/huge.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("a"), 2048))
	})
	mux.HandleFunc("/huge-chunked.zip", func(w http.ResponseWriter, r *http.Request) {
		// flushing before the end sends no content length
		_, _ = w.Write([]byte("a"))
		w.(http.Flusher).Flush()
		_, _ = w.Write(bytes.Repeat([]byte("a"), 2048))
	})
	return ms
}

func newMarketplace(ms *marketplaceServer) *extensions.Marketplace {
	m := extensions.NewMarketplace([]string{ms.URL + "/apps.json"}, ms.Client(), semver.MustParse("8.0.0"))
	m.SetMaxArchiveBytes(1024)
	return m
}

func TestMarketplace_Resolve(t *testing.T) {
	ms := newMarketplaceServer(t)
	m := newMarketplace(ms)

	v, err := m.Resolve(context.Background(), "foo", "1.0.0")
	require.NoError(t, err)
	require.Equal(t, "1.0.0", v.Version)
	require.Equal(t, ms.URL+"/foo-1.0.0.zip", v.URL)

	_, err = m.Resolve(context.Background(), "bar", "1.0.0")
	require.ErrorIs(t, err, extensions.ErrUnknownExtension)

	_, err = m.Resolve(context.Background(), "foo", "3.0.0")
	require.ErrorIs(t, err, extensions.ErrUnknownExtension)

	_, err = m.Resolve(context.Background(), "foo", "2.0.0")
	require.ErrorIs(t, err, extensions.ErrIncompatibleVersion)

	// newest compatible version when none is given
	v, err = m.Resolve(context.Background(), "foo", "")
	require.NoError(t, err)
	require.Equal(t, "1.0.0", v.Version)
}

func TestMarketplace_ResolveWithoutCompatibleVersion(t *testing.T) {
	ms := newMarketplaceServer(t)
	_, err := newMarketplace(ms).Resolve(context.Background(), "future", "")
	require.ErrorIs(t, err, extensions.ErrIncompatibleVersion)
}

func TestMarketplace_SkipsCompatibilityForUnknownVersion(t *testing.T) {
	ms := newMarketplaceServer(t)
	m := extensions.NewMarketplace([]string{ms.URL + "/apps.json"}, ms.Client(), &semver.Version{})
	v, err := m.Resolve(context.Background(), "foo", "2.0.0")
	require.NoError(t, err)
	require.Equal(t, "2.0.0", v.Version)
}

func TestMarketplace_RejectsHTTPIndex(t *testing.T) {
	ms := newMarketplaceServer(t)
	m := extensions.NewMarketplace([]string{strings.Replace(ms.URL, "https://", "http://", 1) + "/apps.json"}, ms.Client(), semver.MustParse("8.0.0"))
	_, err := m.Resolve(context.Background(), "foo", "1.0.0")
	require.ErrorIs(t, err, extensions.ErrDownloadFailed)
}

func download(t *testing.T, ms *marketplaceServer, version string) error {
	t.Helper()
	m := newMarketplace(ms)
	v, err := m.Resolve(context.Background(), "foo", version)
	require.NoError(t, err)
	zr, cleanup, err := m.Download(context.Background(), v, "")
	if err != nil {
		return err
	}
	defer cleanup()
	require.NotEmpty(t, zr.File)
	return nil
}

func TestMarketplace_Download(t *testing.T) {
	ms := newMarketplaceServer(t)
	require.NoError(t, download(t, ms, "1.0.0"))
	require.NoError(t, download(t, ms, "0.7.0"), "3 redirects are allowed")
	require.ErrorIs(t, download(t, ms, "0.9.0"), extensions.ErrDownloadFailed, "http is refused")
	require.ErrorIs(t, download(t, ms, "0.8.0"), extensions.ErrDownloadFailed, "4 redirects are refused")
	require.ErrorIs(t, download(t, ms, "0.6.0"), extensions.ErrDownloadFailed, "too large")
	require.ErrorIs(t, download(t, ms, "0.5.0"), extensions.ErrDownloadFailed, "404")
	require.ErrorIs(t, download(t, ms, "0.4.0"), extensions.ErrDownloadFailed, "too large without content length")
}

func TestMarketplace_VerifiesChecksum(t *testing.T) {
	ms := newMarketplaceServer(t)
	m := extensions.NewMarketplace([]string{ms.URL + "/apps.json"}, ms.Client(), semver.MustParse("8.0.0"))
	for version, wantErr := range map[string]bool{"1.0.0": false, "0.9.0": true} {
		v, err := m.Resolve(context.Background(), "checked", version)
		require.NoError(t, err)
		_, cleanup, err := m.Download(context.Background(), v, "")
		if wantErr {
			require.ErrorIs(t, err, extensions.ErrDownloadFailed, version)
			continue
		}
		require.NoError(t, err, version)
		cleanup()
	}
}

func TestRepositoriesFromConfig(t *testing.T) {
	require.Equal(t, []string{extensions.DefaultMarketplaceURL}, extensions.RepositoriesFromConfig(nil))
	require.Equal(t, []string{extensions.DefaultMarketplaceURL}, extensions.RepositoriesFromConfig(map[string]config.App{
		"app-store": {Config: map[string]any{}},
	}))
	require.Equal(t, []string{"https://a/apps.json", "https://b/apps.json"}, extensions.RepositoriesFromConfig(map[string]config.App{
		"app-store": {Config: map[string]any{
			"repositories": []any{
				map[string]any{"name": "a", "url": "https://a/apps.json"},
				map[string]any{"name": "b", "url": "https://b/apps.json"},
			},
		}},
	}))
}

func TestMarketplace_IgnoresPrereleaseOfOCISVersion(t *testing.T) {
	ms := newMarketplaceServer(t)
	// 2.0.0 requires oCIS 99.0.0, a release candidate of it must be accepted like the App Store does
	m := extensions.NewMarketplace([]string{ms.URL + "/apps.json"}, ms.Client(), semver.MustParse("99.0.0-rc.1"))
	v, err := m.Resolve(context.Background(), "foo", "2.0.0")
	require.NoError(t, err)
	require.Equal(t, "2.0.0", v.Version)
}

func TestMarketplace_RefusesDownloadsFromOtherInternalHosts(t *testing.T) {
	ms := newMarketplaceServer(t)
	// a second internal host, the index must not be able to make the server fetch from it
	internal := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(ms.zip)
	}))
	t.Cleanup(internal.Close)

	m := newMarketplace(ms)
	_, _, err := m.Download(context.Background(), extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", internal.URL+"/foo.zip"), "")
	require.ErrorIs(t, err, extensions.ErrDownloadFailed)

	// redirects are checked as well
	ms.Config.Handler.(*http.ServeMux).HandleFunc("/to-internal", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/foo.zip", http.StatusFound)
	})
	_, _, err = m.Download(context.Background(), extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", ms.URL+"/to-internal"), "")
	require.ErrorIs(t, err, extensions.ErrDownloadFailed)

	// downloads from the host of the index are allowed, e.g. for internal mirrors
	zr, cleanup, err := m.Download(context.Background(), extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", ms.URL+"/foo-1.0.0.zip"), "")
	require.NoError(t, err)
	defer cleanup()
	require.NotEmpty(t, zr.File)
}

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"140.82.121.4":        true,
		"2606:4700::1111":     true,
		"127.0.0.1":           false,
		"::1":                 false,
		"10.0.0.5":            false,
		"172.16.0.1":          false,
		"192.168.1.1":         false,
		"169.254.169.254":     false,
		"100.100.100.200":     false,
		"0.0.0.0":             false,
		"fc00::1":             false,
		"fe80::1":             false,
		"::ffff:10.0.0.1":     false,
		"::ffff:140.82.121.4": true,
		"224.0.0.1":           false,
		"255.255.255.255":     false,
		"0.1.2.3":             false,
		"192.0.0.1":           false,
		"198.18.0.1":          false,
		"240.0.0.1":           false,
		"::a00:1":             false,
		"64:ff9b::a00:1":      false,
		"64:ff9b:1::a00:1":    false,
		"2002:a00:1::":        false,
		"fec0::1":             false,
		// NAT64 and 6to4 addresses are checked by the ipv4 address they embed
		"64:ff9b::8c52:7904": true,
		"2002:8c52:7904::":   true,
		"::ffff:0:a00:5":     false,
		"2001::1":            false,
		// zones must not hide the address from the prefix checks
		"64:ff9b::a00:1%x":     false,
		"2002:a00:1::%x":       false,
		"::ffff:0:a00:1%x":     false,
		"fec0::1%x":            false,
		"2001::1%x":            false,
		"::a00:1%x":            false,
		"64:ff9b:1::a00:1%x":   false,
		"64:ff9b::8c52:7904%x": true,
	} {
		require.Equal(t, want, extensions.IsPublic(netip.MustParseAddr(addr)), addr)
	}
}

func TestMarketplace_AllowsDownloadsThroughAProxy(t *testing.T) {
	ms := newMarketplaceServer(t)
	internal := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(ms.zip)
	}))
	t.Cleanup(internal.Close)

	// a CONNECT proxy, it decides itself which hosts are reachable
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstream, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			upstream.Close()
			return
		}
		go func() { _, _ = io.Copy(upstream, conn); upstream.Close() }()
		go func() { _, _ = io.Copy(conn, upstream); conn.Close() }()
	}))
	t.Cleanup(proxy.Close)

	client := ms.Client()
	transport := client.Transport.(*http.Transport).Clone()
	proxyURL, err := url.Parse(proxy.URL)
	require.NoError(t, err)
	transport.Proxy = http.ProxyURL(proxyURL)
	client.Transport = transport

	m := extensions.NewMarketplace([]string{ms.URL + "/apps.json"}, client, semver.MustParse("8.0.0"))
	zr, cleanup, err := m.Download(context.Background(), extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", internal.URL+"/foo.zip"), "")
	require.NoError(t, err)
	defer cleanup()
	require.NotEmpty(t, zr.File)
}

// readOnlyTempFile returns a temp file that can't be written, like one on a full or read-only volume.
func readOnlyTempFile(dir, pattern string) (*os.File, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	return os.Open(f.Name())
}

func TestReadArchive_WriteErrorsAreServerErrors(t *testing.T) {
	defer extensions.SetCreateTempFile(readOnlyTempFile)()

	_, _, err := extensions.ReadArchive(bytes.NewReader(zipBytes(t)), "", extensions.MaxArchiveBytes)
	require.Error(t, err)
	require.NotErrorIs(t, err, extensions.ErrReadFailed)

	ms := newMarketplaceServer(t)
	m := newMarketplace(ms)
	v, err := m.Resolve(context.Background(), "foo", "1.0.0")
	require.NoError(t, err)
	_, _, err = m.Download(context.Background(), v, "")
	require.Error(t, err)
	require.NotErrorIs(t, err, extensions.ErrDownloadFailed)
}

func TestMarketplace_InvalidArchiveIsADownloadFailure(t *testing.T) {
	ms := newMarketplaceServer(t)
	ms.Config.Handler.(*http.ServeMux).HandleFunc("/not-a-zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>not a zip</html>"))
	})

	_, _, err := newMarketplace(ms).Download(context.Background(), extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", ms.URL+"/not-a-zip"), "")
	require.ErrorIs(t, err, extensions.ErrDownloadFailed)
}

func TestMarketplace_RefusesIndexRedirectsToOtherInternalHosts(t *testing.T) {
	ms := newMarketplaceServer(t)
	internal := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"apps":[{"id":"foo","versions":[{"version":"1.0.0","url":"https://example.invalid/foo.zip"}]}]}`))
	}))
	t.Cleanup(internal.Close)
	ms.Config.Handler.(*http.ServeMux).HandleFunc("/to-internal.json", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/apps.json", http.StatusFound)
	})

	m := extensions.NewMarketplace([]string{ms.URL + "/to-internal.json"}, ms.Client(), semver.MustParse("8.0.0"))
	_, err := m.Resolve(context.Background(), "foo", "")
	require.ErrorIs(t, err, extensions.ErrDownloadFailed)
}

func TestMarketplace_UsesHTTP1(t *testing.T) {
	// http/2 shares connections between requests, a download could reuse one that was not checked
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, r.ProtoMajor)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)

	client := srv.Client()
	transport := client.Transport.(*http.Transport).Clone()
	transport.ForceAttemptHTTP2 = true
	client.Transport = transport
	m := extensions.NewMarketplace(nil, client, nil)

	resp, err := m.Client().Get(srv.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, "1", string(body))
}

func TestHostPort(t *testing.T) {
	for raw, want := range map[string]string{
		"https://Market.Example":      "market.example:443",
		"https://market.example:8443": "market.example:8443",
		"http://proxy":                "proxy:80",
		"socks5://proxy":              "proxy:1080",
		"socks5h://proxy":             "proxy:1080",
		// the transport dials the ascii form of international names
		"https://märkte.intern": "xn--mrkte-gra.intern:443",
	} {
		u, err := url.Parse(raw)
		require.NoError(t, err)
		require.Equal(t, want, extensions.HostPort(u), raw)
	}
}

func TestMarketplace_ChecksAddressesWithCustomTLSDialers(t *testing.T) {
	ms := newMarketplaceServer(t)
	internal := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(ms.zip)
	}))
	t.Cleanup(internal.Close)

	client := ms.Client()
	transport := client.Transport.(*http.Transport).Clone()
	transport.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return tls.Dial(network, addr, transport.TLSClientConfig)
	}
	client.Transport = transport
	m := extensions.NewMarketplace([]string{ms.URL + "/apps.json"}, client, semver.MustParse("8.0.0"))

	_, _, err := m.Download(context.Background(), extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", internal.URL+"/foo.zip"), "")
	require.ErrorIs(t, err, extensions.ErrDownloadFailed)
}

func TestMarketplace_RedactsURLsInErrors(t *testing.T) {
	ms := newMarketplaceServer(t)
	m := newMarketplace(ms)
	// net/http quotes a location it can't parse in the error
	ms.Config.Handler.(*http.ServeMux).HandleFunc("/bad-location", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://user:password@example.invalid/%zz?token=secret")
		w.WriteHeader(http.StatusFound)
	})
	checksum := extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", ms.URL+"/foo-1.0.0.zip?token=secret")
	checksum.SHA256 = strings.Repeat("0", 64)

	for name, v := range map[string]extensions.MarketplaceVersion{
		"non-https": extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", "http://user:password@example.com/foo.zip?token=secret"),
		"refused":   extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", "https://user:password@127.0.0.1:1/foo.zip?token=secret"),
		"checksum":  checksum,
		"location":  extensions.MarketplaceVersionFromIndex(ms.URL+"/apps.json", ms.URL+"/bad-location?token=secret"),
	} {
		_, _, err := m.Download(context.Background(), v, "")
		require.ErrorIs(t, err, extensions.ErrDownloadFailed, name)
		require.NotContains(t, err.Error(), "secret", name)
		require.NotContains(t, err.Error(), "password", name)
	}
}
