package defaults

import (
	"slices"
	"testing"

	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
	idpdefaults "github.com/owncloud/ocis/v2/services/idp/pkg/config/defaults"
	"github.com/owncloud/ocis/v2/services/proxy/pkg/config"
)

const ocisURL = "https://cloud.example.com"

// the clients that are registered at the built-in IDP by default
var builtinIDPClientIDs = []string{
	"web",
	"xdXOt13JKxym1B1QcEncf2XDkLAexMBFwiT9j6EfhhHFJhs2KM9jbjTmf8JBXE69",
	"e4rAsNUSIUs0lF4nbv9FmCeUkTlV9GdgTLDH1b5uie7syb90SzEVrbN7HIpmWJeD",
	"mxd5OQDk6es5LzOzRvidJNfXLUZS2oN3oUFeXPP8LpPrhx3UroJFduGEYIBOxkY1",
}

func TestSanitizeAccessTokenVerifyAud(t *testing.T) {
	tests := []struct {
		name     string
		commons  *shared.Commons
		issuer   string
		aud      []string
		expected []string
	}{
		{
			name:     "built-in IDP: the clients registered at it by default",
			commons:  &shared.Commons{OcisURL: ocisURL},
			issuer:   ocisURL,
			expected: builtinIDPClientIDs,
		},
		{
			name:     "built-in IDP with a trailing slash in the oCIS URL",
			commons:  &shared.Commons{OcisURL: ocisURL + "/"},
			issuer:   ocisURL,
			expected: builtinIDPClientIDs,
		},
		{
			name:     "built-in IDP with a configured list",
			commons:  &shared.Commons{OcisURL: ocisURL},
			issuer:   ocisURL,
			aud:      []string{"web", "custom-client"},
			expected: []string{"web", "custom-client"},
		},
		{
			name:     "built-in IDP with the check disabled",
			commons:  &shared.Commons{OcisURL: ocisURL},
			issuer:   ocisURL,
			aud:      []string{config.AccessTokenVerifyAudAny},
			expected: nil,
		},
		{
			name:     "external IDP: no default, its client IDs are unknown",
			commons:  &shared.Commons{OcisURL: ocisURL},
			issuer:   "https://idp.example.com/realms/ocis",
			expected: nil,
		},
		{
			name:     "external IDP with a configured list",
			commons:  &shared.Commons{OcisURL: ocisURL},
			issuer:   "https://idp.example.com/realms/ocis",
			aud:      []string{"web"},
			expected: []string{"web"},
		},
		{
			name:     "external IDP with the check disabled",
			commons:  &shared.Commons{OcisURL: ocisURL},
			issuer:   "https://idp.example.com/realms/ocis",
			aud:      []string{"web", config.AccessTokenVerifyAudAny},
			expected: nil,
		},
		{
			name:     "unknown oCIS URL",
			commons:  nil,
			issuer:   ocisURL,
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Commons = tt.commons
			cfg.OIDC.Issuer = tt.issuer
			cfg.OIDC.AccessTokenVerifyAud = tt.aud

			Sanitize(cfg)

			if !slices.Equal(cfg.OIDC.AccessTokenVerifyAud, tt.expected) {
				t.Errorf("expected audiences %v, got %v", tt.expected, cfg.OIDC.AccessTokenVerifyAud)
			}
		})
	}
}

func TestSanitizeAccessTokenVerifyAudFollowsTheBuiltinIDPClients(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Commons = &shared.Commons{OcisURL: ocisURL}
	cfg.OIDC.Issuer = ocisURL

	Sanitize(cfg)

	clients := idpdefaults.DefaultClients()
	if len(cfg.OIDC.AccessTokenVerifyAud) != len(clients) {
		t.Fatalf("expected one audience per client of the built-in IDP, got %v", cfg.OIDC.AccessTokenVerifyAud)
	}
	for i, client := range clients {
		if cfg.OIDC.AccessTokenVerifyAud[i] != client.ID {
			t.Errorf("expected audience %q, got %q", client.ID, cfg.OIDC.AccessTokenVerifyAud[i])
		}
	}
}

func TestDefaultPolicies_WebExtensionsRouteIsProtected(t *testing.T) {
	for _, policy := range DefaultPolicies() {
		for _, route := range policy.Routes {
			if route.Endpoint == "/web/extensions" {
				if route.Unprotected {
					t.Fatal("/web/extensions must be protected")
				}
				if route.Service != "com.owncloud.web.web" {
					t.Fatalf("unexpected service %q", route.Service)
				}
				return
			}
		}
	}
	t.Fatal("route /web/extensions not found")
}
