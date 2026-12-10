package parser

import (
	"testing"

	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
	"github.com/owncloud/ocis/v2/services/proxy/pkg/config/defaults"
)

// The default audiences depend on the issuer, which can be set with environment variables, so they
// have to be set after those were read.
func TestParseConfigAccessTokenVerifyAud(t *testing.T) {
	tests := []struct {
		name          string
		env           map[string]string
		expectedCount int
	}{
		{
			name:          "built-in IDP",
			env:           map[string]string{"OCIS_URL": "https://cloud.example.com"},
			expectedCount: 4,
		},
		{
			name: "external IDP set with PROXY_OIDC_ISSUER",
			env: map[string]string{
				"OCIS_URL":          "https://cloud.example.com",
				"PROXY_OIDC_ISSUER": "https://idp.example.com/realms/ocis",
			},
			expectedCount: 0,
		},
		{
			name: "external IDP set with OCIS_OIDC_ISSUER",
			env: map[string]string{
				"OCIS_URL":         "https://cloud.example.com",
				"OCIS_OIDC_ISSUER": "https://idp.example.com/realms/ocis",
			},
			expectedCount: 0,
		},
		{
			name: "list set with PROXY_OIDC_ACCESS_TOKEN_VERIFY_AUD",
			env: map[string]string{
				"OCIS_URL":                           "https://cloud.example.com",
				"PROXY_OIDC_ACCESS_TOKEN_VERIFY_AUD": "web,custom-client",
			},
			expectedCount: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// no config files of the machine running the test
			t.Setenv("OCIS_CONFIG_DIR", t.TempDir())
			t.Setenv("PROXY_MACHINE_AUTH_API_KEY", "machine-auth-api-key")
			t.Setenv("PROXY_SERVICE_ACCOUNT_ID", "service-account-id")
			t.Setenv("PROXY_SERVICE_ACCOUNT_SECRET", "service-account-secret")
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			cfg := defaults.DefaultConfig()
			// what the oCIS runtime copies from OCIS_URL
			cfg.Commons = &shared.Commons{OcisURL: tt.env["OCIS_URL"]}

			if err := ParseConfig(cfg); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(cfg.OIDC.AccessTokenVerifyAud) != tt.expectedCount {
				t.Errorf("expected %d audiences, got %v", tt.expectedCount, cfg.OIDC.AccessTokenVerifyAud)
			}
		})
	}
}
