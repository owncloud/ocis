package svc

import (
	"context"
	"crypto/mldsa"
	"crypto/sha3"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	goidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/libregraph/lico/bootstrap"
	"github.com/libregraph/lico/identity"
	"github.com/libregraph/lico/identity/managers"
	"github.com/owncloud/ocis/v2/ocis-pkg/oidc"
	"github.com/owncloud/ocis/v2/services/idp/pkg/config"
	proxyconfig "github.com/owncloud/ocis/v2/services/proxy/pkg/config"
	"github.com/owncloud/ocis/v2/services/proxy/pkg/middleware"
	"go-micro.dev/v4/store"
	"golang.org/x/oauth2"
)

func TestMLDSALogin(t *testing.T) {
	err := bootstrap.RegisterIdentityManager("test-user", func(bootstrap.Bootstrap) (identity.Manager, error) {
		return managers.NewDummyIdentityManager(&identity.Config{}, "alice"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, params := range []mldsa.Parameters{mldsa.MLDSA44(), mldsa.MLDSA65(), mldsa.MLDSA87()} {
		t.Run(params.String(), func(t *testing.T) {
			key, err := mldsa.GenerateKey(params)
			if err != nil {
				t.Fatal(err)
			}
			der, err := x509.MarshalPKCS8PrivateKey(key)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "signer.pem")
			if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
				t.Fatal(err)
			}

			srv := httptest.NewUnstartedServer(nil)
			issuer := "https://" + srv.Listener.Addr().String()
			srv.Config.Handler = newTestIDP(t, func(cfg *config.Config) {
				cfg.IDP.Iss = issuer
				cfg.IDP.AuthorizationEndpointURI = issuer + "/signin/v1/identifier/_/authorize"
				cfg.IDP.EndsessionEndpointURI = issuer + "/signin/v1/identifier/_/endsession"
				cfg.IDP.IdentityManager = "test-user"
				cfg.IDP.SigningMethod = params.String()
				cfg.IDP.SigningPrivateKeyFiles = []string{path}
				cfg.IDP.AccessTokenDurationSeconds = 300
				cfg.IDP.IDTokenDurationSeconds = 300
			})
			srv.StartTLS()
			t.Cleanup(srv.Close)
			client := srv.Client()
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
			provider, err := goidc.NewProvider(ctx, issuer)
			if err != nil {
				t.Fatal(err)
			}
			tokens := loginWithPKCE(t, ctx, client, provider)
			idToken, _ := tokens.Extra("id_token").(string)
			idClaims, err := provider.Verifier(&goidc.Config{ClientID: "test"}).Verify(ctx, idToken)
			if err != nil {
				t.Fatal(err)
			}
			hash := sha3.SumSHAKE256([]byte(tokens.AccessToken), 64)
			if idClaims.AccessTokenHash != base64.RawURLEncoding.EncodeToString(hash[:32]) {
				t.Fatal("incorrect access token hash in ID token")
			}
			verifierClient := oidc.NewOIDCClient(
				oidc.WithOidcIssuer(issuer),
				oidc.WithHTTPClient(client),
				oidc.WithAccessTokenVerifyMethod(proxyconfig.AccessTokenVerificationJWT),
				oidc.WithAccessTokenVerifyAudiences([]string{"test"}),
			)
			auth := middleware.NewOIDCAuthenticator(
				middleware.OIDCIss(issuer),
				middleware.HTTPClient(client),
				middleware.OIDCClient(verifierClient),
				middleware.UserInfoCache(store.NewMemoryStore()),
			)
			req := httptest.NewRequest(http.MethodGet, "/remote.php/dav/files/alice/", nil)
			req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
			authenticated, err := auth.Authenticate(req)
			if err != nil {
				t.Fatal(err)
			}
			if subject := oidc.FromContext(authenticated.Context())["sub"]; idClaims.Subject == "" || subject != idClaims.Subject {
				t.Fatalf("authenticated subject %v, want %s", subject, idClaims.Subject)
			}
			parts := strings.Split(tokens.AccessToken, ".")
			signature, err := base64.RawURLEncoding.DecodeString(parts[2])
			if err != nil {
				t.Fatal(err)
			}
			signature[0] ^= 1
			parts[2] = base64.RawURLEncoding.EncodeToString(signature)
			req.Header.Set("Authorization", "Bearer "+strings.Join(parts, "."))
			if _, err := auth.Authenticate(req); !errors.Is(err, middleware.ErrAuthenticationFailed) {
				t.Fatalf("modified signature: got %v, want authentication failure", err)
			}
		})
	}
}

func loginWithPKCE(t *testing.T, ctx context.Context, client *http.Client, provider *goidc.Provider) *oauth2.Token {
	t.Helper()
	oauth := oauth2.Config{
		ClientID:    "test",
		Endpoint:    provider.Endpoint(),
		RedirectURL: "https://localhost:9200/callback",
		Scopes:      []string{"openid"},
	}
	verifier := oauth2.GenerateVerifier()
	response, err := client.Get(oauth.AuthCodeURL("state", oauth2.S256ChallengeOption(verifier)))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	location, err := response.Location()
	if err != nil {
		t.Fatalf("authorize status %d: %v", response.StatusCode, err)
	}
	code := location.Query().Get("code")
	if code == "" {
		t.Fatalf("authorization failed: %s", location.Query().Get("error_description"))
	}
	tokens, err := oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}
