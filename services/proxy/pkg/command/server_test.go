package command

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/proxy/pkg/config"
	"github.com/owncloud/ocis/v2/services/proxy/pkg/proxy"
)

func TestNewOIDCHTTPClientKeepsConnectionsAlive(t *testing.T) {
	tr, ok := newOIDCHTTPClient(false).Transport.(*http.Transport)
	if !ok {
		t.Fatal("the transport must be an *http.Transport")
	}
	if tr.DisableKeepAlives {
		t.Fatal("DisableKeepAlives must be false")
	}
	if tr.MaxIdleConnsPerHost != 100 {
		t.Fatalf("MaxIdleConnsPerHost = %d, want 100", tr.MaxIdleConnsPerHost)
	}
	if tr.IdleConnTimeout != proxy.IdleConnTimeout {
		t.Fatalf("IdleConnTimeout = %v, want %v", tr.IdleConnTimeout, proxy.IdleConnTimeout)
	}
	if tr.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("InsecureSkipVerify must be false when insecure is false")
	}
	if !newOIDCHTTPClient(true).Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify {
		t.Fatal("InsecureSkipVerify must be true when insecure is true")
	}
}

func TestWarnIfAudienceIsNotChecked(t *testing.T) {
	// other packages of the service lower the global log level
	defer zerolog.SetGlobalLevel(zerolog.GlobalLevel())
	zerolog.SetGlobalLevel(zerolog.TraceLevel)

	tests := []struct {
		name         string
		verifyMethod string
		aud          []string
		expectWarn   bool
	}{
		{"no audiences", config.AccessTokenVerificationJWT, nil, true},
		{"audiences set", config.AccessTokenVerificationJWT, []string{"web"}, false},
		// the audience isn't checked without jwt verification, the setting has no effect then
		{"no jwt verification", config.AccessTokenVerificationNone, nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			cfg := &config.Config{OIDC: config.OIDC{
				Issuer:                  "https://idp.example.com/realms/ocis",
				AccessTokenVerifyMethod: tt.verifyMethod,
				AccessTokenVerifyAud:    tt.aud,
			}}

			warnIfAudienceIsNotChecked(cfg, log.Logger{Logger: zerolog.New(&buf)})

			warned := strings.Contains(buf.String(), "PROXY_OIDC_ACCESS_TOKEN_VERIFY_AUD")
			if warned != tt.expectWarn {
				t.Errorf("expected a warning: %t, got log %q", tt.expectWarn, buf.String())
			}
		})
	}
}
