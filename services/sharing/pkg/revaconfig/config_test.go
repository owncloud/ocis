package revaconfig

import (
	"testing"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
	"github.com/owncloud/ocis/v2/services/sharing/pkg/config/defaults"
)

// TestEventsNatsSettings checks that each events map in the reva config of the
// sharing service gets all the connection, TLS and authentication settings of
// the events broker.
func TestEventsNatsSettings(t *testing.T) {
	cfg := defaults.FullDefaultConfig()
	// The runtime sets the gRPC TLS settings. The defaults do not.
	cfg.GRPC.TLS = &shared.GRPCServiceTLS{}
	cfg.Events.Endpoint = "nats.example.com:4222"
	cfg.Events.Cluster = "ocis-cluster"
	cfg.Events.EnableTLS = true
	cfg.Events.TLSInsecure = true
	cfg.Events.TLSRootCACertificate = "/etc/ocis/ca.crt"
	cfg.Events.AuthUsername = "nats-user"
	cfg.Events.AuthPassword = "nats-password"
	cfg.Events.CredsFile = "/etc/ocis/nats.creds"
	cfg.Events.Creds = "creds-content"

	revaCfg, err := SharingConfigFromStruct(cfg, log.NopLogger())
	if err != nil {
		t.Fatal(err)
	}

	grpc := revaCfg["grpc"].(map[string]interface{})
	userShareProvider := grpc["services"].(map[string]interface{})["usershareprovider"].(map[string]interface{})
	jsoncs3 := userShareProvider["drivers"].(map[string]interface{})["jsoncs3"].(map[string]interface{})

	tests := []struct {
		name   string
		events map[string]interface{}
		want   map[string]interface{}
	}{
		{
			name:   "jsoncs3 share manager",
			events: jsoncs3["events"].(map[string]interface{}),
			want: map[string]interface{}{
				"natsaddress":          "nats.example.com:4222",
				"natsclusterid":        "ocis-cluster",
				"enabletls":            true,
				"tlsinsecure":          true,
				"tlsrootcacertificate": "/etc/ocis/ca.crt",
				"authusername":         "nats-user",
				"authpassword":         "nats-password",
				"credsfile":            "/etc/ocis/nats.creds",
				"creds":                "creds-content",
			},
		},
		{
			name:   "events middleware",
			events: grpc["interceptors"].(map[string]interface{})["eventsmiddleware"].(map[string]interface{}),
			want: map[string]interface{}{
				"address":          "nats.example.com:4222",
				"clusterID":        "ocis-cluster",
				"enable-tls":       true,
				"tls-insecure":     true,
				"tls-root-ca-cert": "/etc/ocis/ca.crt",
				"username":         "nats-user",
				"password":         "nats-password",
				"creds-file":       "/etc/ocis/nats.creds",
				"creds":            "creds-content",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.want {
				if got := tt.events[key]; got != value {
					t.Errorf("%s = %v, want %v", key, got, value)
				}
			}
		})
	}
}

// TestUserSharingJSONCS3Settings checks that the reva config of the jsoncs3
// user share manager gets the time budget, the cleanup interval and the group
// cache TTL.
func TestUserSharingJSONCS3Settings(t *testing.T) {
	cfg := defaults.FullDefaultConfig()
	// The runtime sets the gRPC TLS settings. The defaults do not.
	cfg.GRPC.TLS = &shared.GRPCServiceTLS{}
	cfg.UserSharingDrivers.JSONCS3.ListTimeout = 15
	cfg.UserSharingDrivers.JSONCS3.CleanupInterval = -1
	cfg.UserSharingDrivers.JSONCS3.GroupCacheTTL = 30

	revaCfg, err := SharingConfigFromStruct(cfg, log.NopLogger())
	if err != nil {
		t.Fatal(err)
	}

	grpc := revaCfg["grpc"].(map[string]interface{})
	userShareProvider := grpc["services"].(map[string]interface{})["usershareprovider"].(map[string]interface{})
	jsoncs3 := userShareProvider["drivers"].(map[string]interface{})["jsoncs3"].(map[string]interface{})

	want := map[string]interface{}{
		"list_timeout":     15,
		"cleanup_interval": -1,
		"group_cache_ttl":  30,
	}
	for key, value := range want {
		if got := jsoncs3[key]; got != value {
			t.Errorf("%s = %v, want %v", key, got, value)
		}
	}
}

// TestUserSharingJSONCS3SettingsDefaults checks that the defaults leave the
// three settings at 0. Then reva uses its own defaults.
func TestUserSharingJSONCS3SettingsDefaults(t *testing.T) {
	cfg := defaults.FullDefaultConfig()
	// The runtime sets the gRPC TLS settings. The defaults do not.
	cfg.GRPC.TLS = &shared.GRPCServiceTLS{}

	revaCfg, err := SharingConfigFromStruct(cfg, log.NopLogger())
	if err != nil {
		t.Fatal(err)
	}

	grpc := revaCfg["grpc"].(map[string]interface{})
	userShareProvider := grpc["services"].(map[string]interface{})["usershareprovider"].(map[string]interface{})
	jsoncs3 := userShareProvider["drivers"].(map[string]interface{})["jsoncs3"].(map[string]interface{})

	for _, key := range []string{"list_timeout", "cleanup_interval", "group_cache_ttl"} {
		if got := jsoncs3[key]; got != 0 {
			t.Errorf("%s = %v, want 0", key, got)
		}
	}
}
