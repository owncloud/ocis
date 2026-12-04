package oidc_test

import (
	"crypto/mldsa"
	"errors"
	"testing"

	"github.com/MicahParks/keyfunc/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/owncloud/ocis/v2/ocis-pkg/oidc"
	"github.com/owncloud/ocis/v2/services/proxy/pkg/config"
)

// Exercise the proxy's access-token verifier with an in-memory public key.
// Parsing published ML-DSA keys from a remote JWKS is a separate integration.
func TestVerifyAccessTokenMLDSA(t *testing.T) {
	const issuer = "https://issuer.example"
	for _, method := range []*jwt.SigningMethodMLDSA{
		jwt.SigningMethodMLDSA44, jwt.SigningMethodMLDSA65, jwt.SigningMethodMLDSA87,
	} {
		t.Run(method.Alg(), func(t *testing.T) {
			key, err := mldsa.GenerateKey(method.Params)
			if err != nil {
				t.Fatal(err)
			}
			keys := keyfunc.NewGiven(map[string]keyfunc.GivenKey{
				"current": keyfunc.NewGivenCustom(key.Public(), keyfunc.GivenKeyOptions{Algorithm: method.Alg()}),
			})
			client := oidc.NewOIDCClient(
				oidc.WithOidcIssuer(issuer),
				oidc.WithJWKS(keys),
				oidc.WithProviderMetadata(&oidc.ProviderMetadata{}),
				oidc.WithAccessTokenVerifyMethod(config.AccessTokenVerificationJWT),
				oidc.WithAccessTokenVerifyAudiences([]string{"web"}),
			)
			token := jwt.NewWithClaims(method, jwt.MapClaims{"iss": issuer, "aud": "web", "sub": "user"})
			token.Header["kid"] = "current"
			signed, err := token.SignedString(key)
			if err != nil {
				t.Fatal(err)
			}
			claims, _, err := client.VerifyAccessToken(t.Context(), signed)
			if err != nil || claims.Subject != "user" {
				t.Fatalf("verify signed token: subject=%q err=%v", claims.Subject, err)
			}
			otherKey, err := mldsa.GenerateKey(method.Params)
			if err != nil {
				t.Fatal(err)
			}
			wrongSignature, err := token.SignedString(otherKey)
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = client.VerifyAccessToken(t.Context(), wrongSignature)
			if !errors.Is(err, jwt.ErrTokenSignatureInvalid) {
				t.Fatalf("expected invalid signature, got %v", err)
			}
		})
	}
}
