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
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Masterminds/semver"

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
// and requests time out after 60 seconds.
func NewMarketplace(repoURLs []string, client *http.Client, ocisVersion *semver.Version) *Marketplace {
	c := http.Client{}
	if client != nil {
		c = *client
	}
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
		index, err := m.fetchIndex(ctx, repoURL)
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
		return nil, errors.Join(ErrDownloadFailed, fmt.Errorf("refusing non-https url %q", rawURL))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.Join(ErrDownloadFailed, err)
	}
	resp, err := m.client.Do(req)
	if err != nil {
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
func (m *Marketplace) Download(ctx context.Context, v MarketplaceVersion) (*zip.Reader, func(), error) {
	resp, err := m.get(ctx, v.URL)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	// the marketplace serves the archive, so its size and read errors are upstream failures
	if resp.ContentLength > m.maxArchiveBytes {
		return nil, nil, errors.Join(ErrDownloadFailed, ErrTooLarge)
	}

	hash := sha256.New()
	zr, cleanup, err := ReadArchive(io.TeeReader(resp.Body, hash), m.maxArchiveBytes)
	if errors.Is(err, ErrReadFailed) || errors.Is(err, ErrTooLarge) {
		return nil, nil, errors.Join(ErrDownloadFailed, err)
	}
	if err != nil {
		return nil, nil, err
	}

	// the archive is executed in the browser of every user, it must be the one listed in the index
	if v.SHA256 != "" && !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), v.SHA256) {
		cleanup()
		return nil, nil, errors.Join(ErrDownloadFailed, fmt.Errorf("checksum mismatch for %q", v.URL))
	}
	return zr, cleanup, nil
}

// ReadArchive buffers the archive into a temporary file and opens it, refusing archives above limit bytes.
// The returned cleanup function must be called once the archive is no longer needed.
func ReadArchive(r io.Reader, limit int64) (*zip.Reader, func(), error) {
	f, err := os.CreateTemp("", "ocis-web-extension-*.zip")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}

	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	if err != nil {
		cleanup()
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return nil, nil, ErrTooLarge
		}
		return nil, nil, errors.Join(ErrReadFailed, err)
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
