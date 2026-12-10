package main

import (
	"slices"
	"testing"
)

// with Collabora the collaboration service is on two networks; it must
// register an address on the oCIS network, or oCIS cannot reach it
func TestCollaborationRegistersOcisNetworkAddress(t *testing.T) {
	for _, tls := range []string{TLSSelfSigned, TLSExternal} {
		s := DefaultSettings()
		s.Domain, s.Office, s.TLS = "192.168.1.20", OfficeCollabora, tls
		st := BuildStack(&s, "ocis")
		for _, svc := range st.Services {
			if svc.Name != "collaboration" {
				continue
			}
			var addr string
			for _, kv := range svc.Env {
				if kv.K == "COLLABORATION_GRPC_ADDR" {
					addr = kv.V
				}
			}
			if addr != "collaboration-grpc:9301" {
				t.Errorf("%s: GRPC address %q", tls, addr)
			}
			for _, n := range svc.Networks {
				if has := slices.Contains(n.Aliases, "collaboration-grpc"); has != (n.Key == netOcis) {
					t.Errorf("%s: network %s has the gRPC name: %v", tls, n.Key, has)
				}
			}
		}
	}
}
