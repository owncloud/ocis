package main

import "testing"

// with extra containers, NATS listens on 0.0.0.0. The NATS server and all
// containers that connect to it must then use the same credentials.
func TestNatsAuthWithExtraContainers(t *testing.T) {
	s := DefaultSettings()
	s.Domain, s.Office, s.Keycloak, s.Vault = "192.168.1.20", OfficeCollabora, true, true
	s.FillSecrets()
	if s.NatsAuthPassword == "" {
		t.Fatal("FillSecrets does not generate NATS_AUTH_PASSWORD")
	}

	st := BuildStack(&s, "ocis")
	want := map[string]bool{"ocis": false, "collaboration": false, "storage-users-vault": false}
	for _, svc := range st.Services {
		if _, ok := want[svc.Name]; !ok {
			continue
		}
		env := map[string]string{}
		for _, kv := range svc.Env {
			env[kv.K] = kv.V
		}
		if env["OCIS_NATS_AUTH_USERNAME"] != natsAuthUsername || env["OCIS_NATS_AUTH_PASSWORD"] != "${NATS_AUTH_PASSWORD}" {
			t.Errorf("%s: NATS credentials %q / %q", svc.Name, env["OCIS_NATS_AUTH_USERNAME"], env["OCIS_NATS_AUTH_PASSWORD"])
		}
		want[svc.Name] = true
	}
	for name, found := range want {
		if !found {
			t.Errorf("the stack has no service %s", name)
		}
	}
}

// an existing installation keeps its NATS password
func TestNatsAuthPasswordIsKept(t *testing.T) {
	s := DefaultSettings()
	s.NatsAuthPassword = "kept"
	s.FillSecrets()
	if s.NatsAuthPassword != "kept" {
		t.Errorf("FillSecrets changes NATS_AUTH_PASSWORD to %q", s.NatsAuthPassword)
	}
}
