package middleware

import (
	"net/http"
	"os"
	"strings"

	gofig "github.com/gookit/config/v2"
	"github.com/gookit/config/v2/yaml"
	"github.com/owncloud/ocis/v2/services/proxy/pkg/config"
	"github.com/unrolled/secure"
	"github.com/unrolled/secure/cspbuilder"
)

// idpCheckSessionIframePath is the path of the built-in IDP's OIDC
// check-session iframe, see lico's bootstrap.
const idpCheckSessionIframePath = "/konnect/v1/session/check-session.html"

// LoadCSPConfig loads CSP header configuration from a yaml file.
func LoadCSPConfig(proxyCfg *config.Config) (*config.CSP, error) {
	serviceName := proxyCfg.Service.Name
	yamlContent, err := loadCSPYaml(proxyCfg)
	if err != nil {
		return nil, err
	}
	return loadCSPConfig(serviceName, yamlContent)
}

// LoadCSPConfig loads CSP header configuration from a yaml file.
func loadCSPConfig(svcName string, yamlContent []byte) (*config.CSP, error) {
	// The LoadCSPConfig (public) is expected to be called once, so
	// creating a new gookit config instance each time here is fine.
	// substitute env vars and load to struct
	cfg := gofig.NewWithOptions(svcName, gofig.ParseEnv)
	cfg.AddDriver(yaml.Driver)

	err := cfg.LoadSources("yaml", yamlContent)
	if err != nil {
		return nil, err
	}

	// read yaml
	cspConfig := config.CSP{}
	err = cfg.BindStruct("", &cspConfig)
	if err != nil {
		return nil, err
	}

	return &cspConfig, nil
}

func loadCSPYaml(proxyCfg *config.Config) ([]byte, error) {
	if proxyCfg.CSPConfigFileLocation == "" {
		return []byte(config.DefaultCSPConfig), nil
	}
	return os.ReadFile(proxyCfg.CSPConfigFileLocation)
}

// Security is a middleware to apply security relevant http headers like CSP.
func Security(cfg *config.Config, cspConfig *config.CSP) func(h http.Handler) http.Handler {
	cspBuilder := cspbuilder.Builder{
		Directives: cspConfig.Directives,
	}

	opts := secure.Options{
		ContentSecurityPolicy:        cspBuilder.MustBuild(),
		ContentTypeNosniff:           true,
		CustomFrameOptionsValue:      "SAMEORIGIN",
		CustomBrowserXssValue:        "0",
		FrameDeny:                    true,
		ReferrerPolicy:               "no-referrer",
		STSSeconds:                   315360000,
		ForceSTSHeader:               cfg.HTTP.ForceStrictTransportSecurity,
		STSIncludeSubdomains:         true,
		STSPreload:                   true,
		PermittedCrossDomainPolicies: "none",
		RobotTag:                     "none",
	}
	secureMiddleware := secure.New(opts)

	// The built-in IDP serves its OIDC check-session iframe with inline
	// scripts and its own nonce-based CSP. A second CSP from the proxy would
	// block those scripts, so leave the CSP to the IDP on that page.
	opts.ContentSecurityPolicy = ""
	noCSPMiddleware := secure.New(opts)

	return func(next http.Handler) http.Handler {
		withCSP := secureMiddleware.Handler(next)
		withoutCSP := noCSPMiddleware.Handler(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, idpCheckSessionIframePath) {
				withoutCSP.ServeHTTP(w, r)
				return
			}
			withCSP.ServeHTTP(w, r)
		})
	}
}
