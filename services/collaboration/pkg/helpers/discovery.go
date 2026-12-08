package helpers

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/beevik/etree"
	"github.com/cenkalti/backoff/v5"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/collaboration/pkg/config"
	"github.com/pkg/errors"
)

// defaultDiscoveryTimeout bounds a single /hosting/discovery request, so a
// WOPI app that accepts the connection but never replies cannot block startup
// (or a retry attempt) forever.
const defaultDiscoveryTimeout = 10 * time.Second

// GetAppURLs gets the edit and view urls for different file types from the
// target WOPI app (onlyoffice, collabora, etc) via their "/hosting/discovery"
// endpoint.
func GetAppURLs(cfg *config.Config, logger log.Logger) (map[string]map[string]string, error) {
	wopiAppUrl := cfg.App.Addr + "/hosting/discovery"

	httpClient := http.Client{
		Timeout: defaultDiscoveryTimeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:         tls.VersionTLS12,
				InsecureSkipVerify: cfg.App.Insecure,
			},
		},
	}

	httpResp, err := httpClient.Get(wopiAppUrl)
	if err != nil {
		logger.Error().
			Err(err).
			Str("WopiAppUrl", wopiAppUrl).
			Msg("WopiDiscovery: failed to access wopi app url")
		return nil, err
	}

	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		logger.Error().
			Str("WopiAppUrl", wopiAppUrl).
			Int("HttpCode", httpResp.StatusCode).
			Msg("WopiDiscovery: wopi app url failed with unexpected code")
		return nil, errors.New("status code was not 200")
	}

	var appURLs map[string]map[string]string

	appURLs, err = parseWopiDiscovery(httpResp.Body)
	if err != nil {
		logger.Error().
			Err(err).
			Str("WopiAppUrl", wopiAppUrl).
			Msg("WopiDiscovery: failed to parse wopi discovery response")
		return nil, errors.Wrap(err, "error parsing wopi discovery response")
	}

	if len(appURLs) == 0 {
		logger.Error().
			Str("WopiAppUrl", wopiAppUrl).
			Msg("WopiDiscovery: no usable app URLs found in discovery response")
		return nil, errors.New("no usable app URLs found in discovery response")
	}

	// We won't log anything if successful
	return appURLs, nil
}

// GetAppURLsWithRetry calls GetAppURLs until it succeeds or the retry budget
// from the configuration (App.DiscoveryRetryMaxElapsed) is exhausted. A WOPI
// app may still be booting — answering with connection errors, 404 or 502 —
// when the collaboration service starts, so a single failed attempt must not
// be fatal. Retries use exponential backoff between
// App.DiscoveryRetryBaseDelay and App.DiscoveryRetryMaxDelay (0 means the
// library default), and stop when the context is cancelled. A
// DiscoveryRetryMaxElapsed of 0 disables retrying: GetAppURLs is called once.
func GetAppURLsWithRetry(ctx context.Context, cfg *config.Config, logger log.Logger) (map[string]map[string]string, error) {
	operation := func() (map[string]map[string]string, error) {
		return GetAppURLs(cfg, logger)
	}

	if cfg.App.DiscoveryRetryMaxElapsed <= 0 {
		return operation()
	}

	b := backoff.NewExponentialBackOff()
	if cfg.App.DiscoveryRetryBaseDelay > 0 {
		b.InitialInterval = cfg.App.DiscoveryRetryBaseDelay
	}
	if cfg.App.DiscoveryRetryMaxDelay > 0 {
		b.MaxInterval = cfg.App.DiscoveryRetryMaxDelay
	}

	return backoff.Retry(ctx, operation,
		backoff.WithBackOff(b),
		backoff.WithMaxElapsedTime(cfg.App.DiscoveryRetryMaxElapsed),
		backoff.WithNotify(func(err error, d time.Duration) {
			logger.Warn().
				Err(err).
				Dur("WaitingTime", d).
				Msg("WopiDiscovery: WOPI app isn't ready yet. Retrying")
		}),
	)
}

// parseWopiDiscovery parses the response of the "/hosting/discovery" endpoint
func parseWopiDiscovery(body io.Reader) (map[string]map[string]string, error) {
	appURLs := make(map[string]map[string]string)

	doc := etree.NewDocument()
	if _, err := doc.ReadFrom(body); err != nil {
		return nil, err
	}
	root := doc.SelectElement("wopi-discovery")
	if root == nil {
		return nil, errors.New("wopi-discovery element not found in the XML body")
	}

	for _, netzone := range root.SelectElements("net-zone") {

		if strings.Contains(netzone.SelectAttrValue("name", ""), "external") {
			for _, app := range netzone.SelectElements("app") {
				for _, action := range app.SelectElements("action") {
					access := action.SelectAttrValue("name", "")
					if access == "view" || access == "edit" || access == "view_comment" {
						ext := action.SelectAttrValue("ext", "")
						urlString := action.SelectAttrValue("urlsrc", "")

						if ext == "" || urlString == "" {
							continue
						}

						u, err := url.Parse(urlString)
						if err != nil {
							continue
						}

						// remove any malformed query parameter from discovery urls
						q := u.Query()
						for k := range q {
							if strings.Contains(k, "<") || strings.Contains(k, ">") {
								q.Del(k)
							}
						}

						u.RawQuery = q.Encode()

						if _, ok := appURLs[access]; !ok {
							appURLs[access] = make(map[string]string)
						}
						appURLs[access]["."+ext] = u.String()
					}
				}
			}
		}
	}
	return appURLs, nil
}
