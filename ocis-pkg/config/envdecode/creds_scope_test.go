package envdecode

import (
	"testing"

	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
)

type credsScopeEvents struct {
	Endpoint  string `env:"TEST_EVENTS_ENDPOINT"`
	CredsFile string `env:"TEST_NATS_CREDS_FILE;TEST_SVC_EVENTS_CREDS_FILE"`
	Creds     string `env:"TEST_NATS_CREDS;TEST_SVC_EVENTS_CREDS"`
}

type credsScopeCache struct {
	ProviderCacheCredsFile string `env:"TEST_NATS_CREDS_FILE;TEST_SVC_CACHE_CREDS_FILE"`
	ProviderCacheCreds     string `env:"TEST_NATS_CREDS;TEST_SVC_CACHE_CREDS"`
}

type credsScopeConfig struct {
	Events credsScopeEvents
	Cache  *credsScopeCache
}

func TestResolveCredsScope(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		preset    credsScopeEvents // values from a config file
		wantFile  string
		wantCreds string
	}{
		{
			name:     "service file wins over global content",
			env:      map[string]string{"TEST_NATS_CREDS": "global", "TEST_SVC_EVENTS_CREDS_FILE": "/svc.creds"},
			wantFile: "/svc.creds",
		},
		{
			name:      "service content wins over global file",
			env:       map[string]string{"TEST_NATS_CREDS_FILE": "/global.creds", "TEST_SVC_EVENTS_CREDS": "svc"},
			wantFile:  "/global.creds",
			wantCreds: "svc",
		},
		{
			name:      "global scope keeps both, the content wins later",
			env:       map[string]string{"TEST_NATS_CREDS_FILE": "/global.creds", "TEST_NATS_CREDS": "global"},
			wantFile:  "/global.creds",
			wantCreds: "global",
		},
		{
			name:      "service scope keeps both, the content wins later",
			env:       map[string]string{"TEST_SVC_EVENTS_CREDS_FILE": "/svc.creds", "TEST_SVC_EVENTS_CREDS": "svc"},
			wantFile:  "/svc.creds",
			wantCreds: "svc",
		},
		{
			name:      "global content env wins over a file from the config file",
			env:       map[string]string{"TEST_NATS_CREDS": "global"},
			preset:    credsScopeEvents{CredsFile: "/yaml.creds"},
			wantFile:  "/yaml.creds",
			wantCreds: "global",
		},
		{
			name:     "service file env wins over content from the config file",
			env:      map[string]string{"TEST_SVC_EVENTS_CREDS_FILE": "/svc.creds"},
			preset:   credsScopeEvents{Creds: "yaml"},
			wantFile: "/svc.creds",
		},
		{
			name:      "only the file",
			env:       map[string]string{"TEST_NATS_CREDS_FILE": "/global.creds"},
			wantFile:  "/global.creds",
			wantCreds: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TEST_EVENTS_ENDPOINT", "nats")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			cfg := credsScopeConfig{Events: tc.preset}
			if err := Decode(&cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.Events.CredsFile != tc.wantFile || cfg.Events.Creds != tc.wantCreds {
				t.Errorf("got file %q creds %q, want file %q creds %q", cfg.Events.CredsFile, cfg.Events.Creds, tc.wantFile, tc.wantCreds)
			}
		})
	}
}

type credsScopeAuth struct {
	AuthUsername string `env:"TEST_EVENTS_AUTH_USERNAME;TEST_SVC_EVENTS_AUTH_USERNAME"`
	AuthPassword string `env:"TEST_EVENTS_AUTH_PASSWORD;TEST_SVC_EVENTS_AUTH_PASSWORD"`
	CredsFile    string `env:"TEST_NATS_CREDS_FILE;TEST_SVC_EVENTS_CREDS_FILE"`
	Creds        string `env:"TEST_NATS_CREDS;TEST_SVC_EVENTS_CREDS"`
}

func TestResolveCredsScopeUsernameAndPassword(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		preset    credsScopeAuth // values from a config file
		wantFile  string
		wantCreds string
	}{
		{
			name:     "service username and password win over a global file",
			env:      map[string]string{"TEST_NATS_CREDS_FILE": "/global.creds", "TEST_SVC_EVENTS_AUTH_USERNAME": "user", "TEST_SVC_EVENTS_AUTH_PASSWORD": "pass"},
			wantFile: "",
		},
		{
			name: "service username and password win over global content and a global file",
			env:  map[string]string{"TEST_NATS_CREDS": "global", "TEST_NATS_CREDS_FILE": "/global.creds", "TEST_SVC_EVENTS_AUTH_USERNAME": "user", "TEST_SVC_EVENTS_AUTH_PASSWORD": "pass"},
		},
		{
			name:     "service username and global password win over a global file",
			env:      map[string]string{"TEST_NATS_CREDS_FILE": "/global.creds", "TEST_SVC_EVENTS_AUTH_USERNAME": "user", "TEST_EVENTS_AUTH_PASSWORD": "pass"},
			wantFile: "",
		},
		{
			name:      "service password alone does not win over global content",
			env:       map[string]string{"TEST_NATS_CREDS": "global", "TEST_SVC_EVENTS_AUTH_PASSWORD": "pass"},
			wantCreds: "global",
		},
		{
			name:     "service username alone does not win over a global file",
			env:      map[string]string{"TEST_NATS_CREDS_FILE": "/global.creds", "TEST_SVC_EVENTS_AUTH_USERNAME": "user"},
			wantFile: "/global.creds",
		},
		{
			name:     "global username does not win over a global file",
			env:      map[string]string{"TEST_NATS_CREDS_FILE": "/global.creds", "TEST_EVENTS_AUTH_USERNAME": "user"},
			wantFile: "/global.creds",
		},
		{
			name:      "service username does not win over service content",
			env:       map[string]string{"TEST_SVC_EVENTS_CREDS": "svc", "TEST_SVC_EVENTS_AUTH_USERNAME": "user"},
			wantCreds: "svc",
		},
		{
			name:     "service file wins over a global username",
			env:      map[string]string{"TEST_SVC_EVENTS_CREDS_FILE": "/svc.creds", "TEST_EVENTS_AUTH_USERNAME": "user"},
			wantFile: "/svc.creds",
		},
		{
			name:     "username from the config file does not win over a global file",
			env:      map[string]string{"TEST_NATS_CREDS_FILE": "/global.creds"},
			preset:   credsScopeAuth{AuthUsername: "user", AuthPassword: "pass"},
			wantFile: "/global.creds",
		},
		{
			name:     "service username and password do not clear a file from the config file",
			env:      map[string]string{"TEST_SVC_EVENTS_AUTH_USERNAME": "user", "TEST_SVC_EVENTS_AUTH_PASSWORD": "pass"},
			preset:   credsScopeAuth{CredsFile: "/yaml.creds"},
			wantFile: "/yaml.creds",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			cfg := tc.preset
			if err := Decode(&cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.CredsFile != tc.wantFile || cfg.Creds != tc.wantCreds {
				t.Errorf("got file %q creds %q, want file %q creds %q", cfg.CredsFile, cfg.Creds, tc.wantFile, tc.wantCreds)
			}
		})
	}
}

// TestResolveCredsScopeRealStruct pins resolveCredsScope against a real production
// struct (shared.Cache), not only the synthetic structs above.
func TestResolveCredsScopeRealStruct(t *testing.T) {
	t.Setenv("OCIS_NATS_CREDS_FILE", "/global.creds")
	t.Setenv("OCIS_NATS_CREDS", "global")

	var c shared.Cache
	if err := Decode(&c); err != nil {
		t.Fatal(err)
	}
	if c.CredsFile != "/global.creds" || c.Creds != "global" {
		t.Errorf("got file %q creds %q, want file %q creds %q", c.CredsFile, c.Creds, "/global.creds", "global")
	}
}

func TestResolveCredsScopePrefixedPointerStruct(t *testing.T) {
	t.Setenv("TEST_NATS_CREDS", "global")
	t.Setenv("TEST_SVC_CACHE_CREDS_FILE", "/cache.creds")
	cfg := credsScopeConfig{Cache: &credsScopeCache{}}
	if err := Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Cache.ProviderCacheCredsFile != "/cache.creds" || cfg.Cache.ProviderCacheCreds != "" {
		t.Errorf("got file %q creds %q", cfg.Cache.ProviderCacheCredsFile, cfg.Cache.ProviderCacheCreds)
	}
	// the events struct has only the global content, so it keeps it
	if cfg.Events.Creds != "global" {
		t.Errorf("events creds %q, want %q", cfg.Events.Creds, "global")
	}
}

type sharedAuthEvents struct {
	AuthUsername string `env:"TEST_EVENTS_AUTH_USERNAME;TEST_SVC_EVENTS_AUTH_USERNAME"`
	AuthPassword string `env:"TEST_EVENTS_AUTH_PASSWORD;TEST_SVC_EVENTS_AUTH_PASSWORD"`
	CredsFile    string `env:"TEST_NATS_CREDS_FILE;TEST_SVC_EVENTS_CREDS_FILE"`
	Creds        string `env:"TEST_NATS_CREDS;TEST_SVC_EVENTS_CREDS"`
}

func TestUseSharedAuth(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		preset   sharedAuthEvents // values from a config file
		wantUser string
		wantPass string
		wantFile string
	}{
		{
			name: "no variables",
		},
		{
			name:     "shared credentials fill empty credentials",
			env:      map[string]string{SharedAuthUsernameEnv: "shared", SharedAuthPasswordEnv: "secret"},
			wantUser: "shared",
			wantPass: "secret",
		},
		{
			name: "shared username alone is not used",
			env:  map[string]string{SharedAuthUsernameEnv: "shared"},
		},
		{
			name: "shared password alone is not used",
			env:  map[string]string{SharedAuthPasswordEnv: "secret"},
		},
		{
			name: "global events credentials win over shared credentials",
			env: map[string]string{
				SharedAuthUsernameEnv: "shared", SharedAuthPasswordEnv: "secret",
				"TEST_EVENTS_AUTH_USERNAME": "events", "TEST_EVENTS_AUTH_PASSWORD": "events-secret",
			},
			wantUser: "events",
			wantPass: "events-secret",
		},
		{
			name: "service credentials win over shared credentials",
			env: map[string]string{
				SharedAuthUsernameEnv: "shared", SharedAuthPasswordEnv: "secret",
				"TEST_SVC_EVENTS_AUTH_USERNAME": "svc", "TEST_SVC_EVENTS_AUTH_PASSWORD": "svc-secret",
			},
			wantUser: "svc",
			wantPass: "svc-secret",
		},
		{
			name: "a username without a password is kept and not completed",
			env: map[string]string{
				SharedAuthUsernameEnv: "shared", SharedAuthPasswordEnv: "secret",
				"TEST_SVC_EVENTS_AUTH_USERNAME": "svc",
			},
			wantUser: "svc",
		},
		{
			name: "a creds file wins over shared credentials",
			env: map[string]string{
				SharedAuthUsernameEnv: "shared", SharedAuthPasswordEnv: "secret",
				"TEST_NATS_CREDS_FILE": "/global.creds",
			},
			wantFile: "/global.creds",
		},
		{
			name:     "credentials from a config file win over shared credentials",
			env:      map[string]string{SharedAuthUsernameEnv: "shared", SharedAuthPasswordEnv: "secret"},
			preset:   sharedAuthEvents{AuthUsername: "yaml", AuthPassword: "yaml-secret"},
			wantUser: "yaml",
			wantPass: "yaml-secret",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			cfg := tt.preset
			_ = Decode(&cfg) // the only possible error is "no env var is set"
			if cfg.AuthUsername != tt.wantUser || cfg.AuthPassword != tt.wantPass || cfg.CredsFile != tt.wantFile {
				t.Errorf("got user %q pass %q file %q, want user %q pass %q file %q",
					cfg.AuthUsername, cfg.AuthPassword, cfg.CredsFile, tt.wantUser, tt.wantPass, tt.wantFile)
			}
		})
	}
}

// TestUseSharedAuthRealStruct pins useSharedAuth against a real production struct.
func TestUseSharedAuthRealStruct(t *testing.T) {
	t.Setenv(SharedAuthUsernameEnv, "shared")
	t.Setenv(SharedAuthPasswordEnv, "secret")

	var c shared.Cache
	_ = Decode(&c)
	if c.AuthUsername != "shared" || c.AuthPassword != "secret" {
		t.Errorf("got user %q pass %q, want user %q pass %q", c.AuthUsername, c.AuthPassword, "shared", "secret")
	}
}

// sharedAuthNoCreds is a store config with a username and a password, but without
// creds fields. Example: the Store struct in services/llm/pkg/config/config.go.
type sharedAuthNoCreds struct {
	AuthUsername      string `env:"TEST_STORE_AUTH_USERNAME;TEST_SVC_STORE_AUTH_USERNAME"`
	AuthPassword      string `env:"TEST_STORE_AUTH_PASSWORD;TEST_SVC_STORE_AUTH_PASSWORD"`
	CacheAuthUsername string `env:"TEST_SVC_CACHE_AUTH_USERNAME"`
	CacheAuthPassword string `env:"TEST_SVC_CACHE_AUTH_PASSWORD"`
}

func TestUseSharedAuthWithoutCredsFields(t *testing.T) {
	t.Run("shared credentials fill empty credentials", func(t *testing.T) {
		t.Setenv(SharedAuthUsernameEnv, "shared")
		t.Setenv(SharedAuthPasswordEnv, "secret")
		var cfg sharedAuthNoCreds
		_ = Decode(&cfg)
		if cfg.AuthUsername != "shared" || cfg.AuthPassword != "secret" ||
			cfg.CacheAuthUsername != "shared" || cfg.CacheAuthPassword != "secret" {
			t.Errorf("got %+v, want the shared credentials in both pairs", cfg)
		}
	})
	t.Run("service credentials win over shared credentials", func(t *testing.T) {
		t.Setenv(SharedAuthUsernameEnv, "shared")
		t.Setenv(SharedAuthPasswordEnv, "secret")
		t.Setenv("TEST_SVC_STORE_AUTH_USERNAME", "svc")
		t.Setenv("TEST_SVC_STORE_AUTH_PASSWORD", "svc-secret")
		var cfg sharedAuthNoCreds
		_ = Decode(&cfg)
		if cfg.AuthUsername != "svc" || cfg.AuthPassword != "svc-secret" {
			t.Errorf("got user %q pass %q, want user %q pass %q", cfg.AuthUsername, cfg.AuthPassword, "svc", "svc-secret")
		}
	})
}
