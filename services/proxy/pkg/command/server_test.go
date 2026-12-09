package command

import (
	"bytes"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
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

func TestErrorIfWebClientIsNotAccepted(t *testing.T) {
	// other packages of the service lower the global log level
	defer zerolog.SetGlobalLevel(zerolog.GlobalLevel())
	zerolog.SetGlobalLevel(zerolog.TraceLevel)

	const ocisURL = "https://cloud.example.com"
	builtinDefaults := []string{"web", "xdXOt13JKxym1B1QcEncf2XDkLAexMBFwiT9j6EfhhHFJhs2KM9jbjTmf8JBXE69"}

	tests := []struct {
		name         string
		issuer       string
		verifyMethod string
		aud          []string
		clientID     string
		expectError  bool
	}{
		{"built-in IDP, default web client", ocisURL, config.AccessTokenVerificationJWT, builtinDefaults, "web", false},
		{"built-in IDP, other web client", ocisURL, config.AccessTokenVerificationJWT, builtinDefaults, "foo", true},
		{"built-in IDP, other web client in the list", ocisURL + "/", config.AccessTokenVerificationJWT, []string{"foo"}, "foo", false},
		{"built-in IDP, list without the default web client", ocisURL, config.AccessTokenVerificationJWT, []string{"desktop"}, "web", true},
		// an empty list means no check, e.g. after PROXY_OIDC_ACCESS_TOKEN_VERIFY_AUD=*
		{"built-in IDP, audience not checked", ocisURL, config.AccessTokenVerificationJWT, nil, "foo", false},
		{"built-in IDP, no jwt verification", ocisURL, config.AccessTokenVerificationNone, builtinDefaults, "foo", false},
		// an external IDP can add audiences to the tokens of the web client that are in the list
		{"external IDP", "https://idp.example.com/realms/ocis", config.AccessTokenVerificationJWT, []string{"ocis"}, "web", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			cfg := &config.Config{
				Commons: &shared.Commons{OcisURL: ocisURL},
				OIDC: config.OIDC{
					Issuer:                  tt.issuer,
					AccessTokenVerifyMethod: tt.verifyMethod,
					AccessTokenVerifyAud:    tt.aud,
				},
			}

			errorIfWebClientIsNotAccepted(cfg, log.Logger{Logger: zerolog.New(&buf)}, tt.clientID)

			logged := buf.String()
			gotError := strings.Contains(logged, `"level":"error"`) && strings.Contains(logged, `"client_id":"`+tt.clientID+`"`)
			if gotError != tt.expectError {
				t.Errorf("expected an error: %t, got log %q", tt.expectError, logged)
			}
		})
	}
}

func TestWebClientID(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		expected string
	}{
		{"not set", nil, "web"},
		{"OCIS_OIDC_CLIENT_ID", map[string]string{"OCIS_OIDC_CLIENT_ID": "ocis-id"}, "ocis-id"},
		{"WEB_OIDC_CLIENT_ID", map[string]string{"WEB_OIDC_CLIENT_ID": "web-id"}, "web-id"},
		{"WEB_OIDC_CLIENT_ID wins", map[string]string{"OCIS_OIDC_CLIENT_ID": "ocis-id", "WEB_OIDC_CLIENT_ID": "web-id"}, "web-id"},
		{"empty", map[string]string{"WEB_OIDC_CLIENT_ID": ""}, "web"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range []string{"OCIS_OIDC_CLIENT_ID", "WEB_OIDC_CLIENT_ID"} {
				// t.Setenv restores the variable after the test, it can't unset it
				t.Setenv(name, "")
				if err := os.Unsetenv(name); err != nil {
					t.Fatal(err)
				}
			}
			for name, value := range tt.env {
				t.Setenv(name, value)
			}

			if got := webClientID(); got != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, got)
			}
		})
	}
}
