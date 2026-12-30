package main

import (
	"regexp"
	"slices"
	"strings"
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

// the proxy forwards the Collabora editor, but not the conversion and
// document structure endpoints that oCIS does not use
func TestCollaboraRESTPathsNotForwarded(t *testing.T) {
	re := regexp.MustCompile(collaboraRESTPaths)
	for path, blocked := range map[string]bool{
		"/cool/convert-to/pdf":                   true,
		"/lool/convert-to":                       true,
		"/cool/extract-link-targets":             true,
		"/cool/extract-document-structure":       true,
		"/cool/transform-document-structure":     true,
		"/cool/get-thumbnail":                    true,
		"/cool/render-search-result":             true,
		"/hosting/discovery":                     false,
		"/browser/dist/cool.html":                false,
		"/cool/https%3A%2F%2Fwopi/ws":            false,
		"/hosting/capabilities":                  false,
		"/browser/dist/convert-to/not-a-service": false,
	} {
		if re.MatchString(path) != blocked {
			t.Errorf("%s: blocked = %v, want %v", path, !blocked, blocked)
		}
	}

	exclude := "!PathRegexp(`" + collaboraRESTPaths + "`)"
	for _, proxy := range []string{ProxyDocker, ProxyFile} {
		for _, tls := range []string{TLSSelfSigned, TLSLetsEncrypt} {
			s := DefaultSettings()
			s.Domain, s.Office, s.TLS, s.Proxy = "cloud.example.com", OfficeCollabora, tls, proxy
			s.Normalize()
			st := BuildStack(&s, "ocis")
			for _, r := range st.Routes {
				rule := routeRule(&s, r)
				if strings.Contains(rule, exclude) != (r.Name == "collabora") {
					t.Errorf("%s/%s: route %s has rule %q", proxy, tls, r.Name, rule)
				}
			}
			out := RenderCompose(st)
			if proxy == ProxyFile {
				out = RenderTraefikDynamic(st)
			}
			if !strings.Contains(out, exclude) {
				t.Errorf("%s/%s: rendered routing does not exclude the Collabora REST paths", proxy, tls)
			}
		}
	}

	s := DefaultSettings()
	s.Domain, s.TLS, s.Office = "cloud.example.com", TLSExternal, OfficeCollabora
	s.Normalize()
	conf := RenderNginx(&s, "/opt/ocis")
	want := `location ~ "` + collaboraRESTPaths + `" { return 404; }`
	if strings.Count(conf, want) != 1 {
		t.Errorf("nginx config must block the Collabora REST paths once, in the Collabora server:\n%s", conf)
	}
	collabora := conf[strings.Index(conf, "# Collabora\n"):]
	if !strings.Contains(collabora, want) {
		t.Error("the Collabora REST paths are blocked outside the Collabora server block")
	}
}
