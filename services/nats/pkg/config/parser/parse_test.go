package parser

import (
	"testing"

	"github.com/owncloud/ocis/v2/services/nats/pkg/config"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name     string
		nats     config.Nats
		wantFail bool
	}{
		{name: "loopback without authentication", nats: config.Nats{Host: "127.0.0.1"}},
		{name: "localhost without authentication", nats: config.Nats{Host: "localhost"}},
		{name: "all interfaces without authentication", nats: config.Nats{Host: "0.0.0.0"}, wantFail: true},
		{name: "empty host without authentication", nats: config.Nats{Host: ""}, wantFail: true},
		{name: "host name without authentication", nats: config.Nats{Host: "ocis"}, wantFail: true},
		{name: "all interfaces without authentication and insecure", nats: config.Nats{Host: "0.0.0.0", Insecure: true}},
		{name: "all interfaces with authentication", nats: config.Nats{Host: "0.0.0.0", AuthUsername: "ocis", AuthPassword: "secret"}},
		{name: "loopback with authentication", nats: config.Nats{Host: "127.0.0.1", AuthUsername: "ocis", AuthPassword: "secret"}},
		{name: "password without username", nats: config.Nats{Host: "127.0.0.1", AuthPassword: "secret"}, wantFail: true},
		{name: "username without password", nats: config.Nats{Host: "127.0.0.1", AuthUsername: "ocis"}, wantFail: true},
		{name: "password without username and insecure", nats: config.Nats{Host: "0.0.0.0", AuthPassword: "secret", Insecure: true}, wantFail: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(&config.Config{Nats: tt.nats})
			if tt.wantFail && err == nil {
				t.Error("Validate returns no error, want an error")
			}
			if !tt.wantFail && err != nil {
				t.Errorf("Validate returns %v, want no error", err)
			}
		})
	}
}

func TestIsLoopbackHost(t *testing.T) {
	tests := map[string]bool{
		"127.0.0.1":     true,
		"127.0.0.2":     true,
		"::1":           true,
		"localhost":     true,
		"":              false,
		"0.0.0.0":       false,
		"::":            false,
		"10.0.0.1":      false,
		"ocis":          false,
		"ip6-localhost": false,
	}
	for host, want := range tests {
		if got := IsLoopbackHost(host); got != want {
			t.Errorf("IsLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}
