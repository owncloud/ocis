package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// KV is an ordered key/value pair.
type KV struct{ K, V string }

// NetRef attaches a service to a network.
type NetRef struct {
	Key     string
	Aliases []string
}

// Dep is a depends_on entry.
type Dep struct{ Name, Condition string }

// Service is one docker compose service.
type Service struct {
	Name        string
	Image       string
	User        string
	Entrypoint  []string
	Command     []string
	Ports       []string
	Env         []KV
	EnvFile     string
	Volumes     []string
	Networks    []NetRef
	DependsOn   []Dep
	Labels      []string
	CapAdd      []string
	Healthcheck []string
	OneShot     bool
	NoNetwork   bool
	ExtraHosts  []string
}

// Route is a public entry point that Traefik forwards to a container.
type Route struct {
	Name       string
	EntryPoint string
	Port       int // public port
	Target     string
	TargetPort int
	Network    string // docker network name Traefik uses to reach Target
	Headers    []KV
	Exclude    string // regular expression of paths the proxy does not forward
}

// collaboraRESTPaths matches the Collabora conversion, document structure and
// search result rendering endpoints. oCIS does not use them, so the proxy does
// not forward them.
const collaboraRESTPaths = `^/(cool|lool)/(convert-to|extract-link-targets|extract-document-structure|transform-document-structure|get-thumbnail|render-search-result)`

// NetDef is a docker network.
type NetDef struct {
	Key      string
	Internal bool
}

// Stack is the full deployment derived from Settings.
type Stack struct {
	S       *Settings
	Project string
	// Traefik's config and certificate folders; empty means the container paths
	ConfigDir string
	CertsDir  string
	Services  []*Service
	Routes    []Route
	Volumes   []string
	Networks  []NetDef
}

const (
	netOcis      = "ocis-net"
	netCollabora = "collabora-net"
)

// ProjectName derives the docker compose project name from the install
// folder, the same way docker compose does.
func ProjectName(dir string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(filepath.Base(dir)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	name := strings.TrimLeft(b.String(), "-_")
	if name == "" {
		return "ocis"
	}
	return name
}

// netName is the real docker network name, as Traefik's docker provider needs it.
func (st *Stack) netName(key string) string { return st.Project + "_" + key }

const ocisImage = "${OCIS_DOCKER_IMAGE}:${OCIS_DOCKER_TAG}"

// natsAuthUsername is the NATS username of all oCIS containers. The password
// is the generated secret NATS_AUTH_PASSWORD in .env.
const natsAuthUsername = "ocis"

var ocisVolumes = []string{"${DATA_DIR}/ocis-config:/etc/ocis", "${DATA_DIR}/ocis-data:/var/lib/ocis"}

// BuildStack derives all services, routes and volumes from the settings.
func BuildStack(s *Settings, project string) *Stack {
	st := &Stack{S: s, Project: project, Volumes: []string{"traefik-certs"}}
	st.Networks = []NetDef{{Key: netOcis}}
	insecure := strconv.FormatBool(s.Insecure())

	st.Routes = append(st.Routes, Route{Name: "ocis", EntryPoint: "https", Port: s.HTTPSPort, Target: "ocis", TargetPort: 9200, Network: st.netName(netOcis)})

	// --- oCIS ---------------------------------------------------------
	env := []KV{
		{"OCIS_URL", s.URL()},
		{"OCIS_INSECURE", insecure},
		{"PROXY_TLS", "false"}, // Traefik terminates TLS
		{"OCIS_LOG_LEVEL", "${LOG_LEVEL:-info}"},
		{"IDM_ADMIN_PASSWORD", "${ADMIN_PASSWORD}"},
		{"PROXY_CSP_CONFIG_FILE_LOCATION", "/etc/ocis-installer/csp.yaml"},
	}
	var addServices []string
	needsSharedRuntime := s.Office != OfficeNone || s.Vault
	if needsSharedRuntime {
		// make the gateway and registry reachable for the extra containers
		env = append(env,
			KV{"GATEWAY_GRPC_ADDR", "0.0.0.0:9142"},
			KV{"MICRO_REGISTRY_ADDRESS", "127.0.0.1:9233"},
			KV{"NATS_NATS_HOST", "0.0.0.0"},
			KV{"NATS_NATS_PORT", "9233"},
			// the extra containers can reach NATS, so NATS requires authentication
			KV{"OCIS_NATS_AUTH_USERNAME", natsAuthUsername},
			KV{"OCIS_NATS_AUTH_PASSWORD", "${NATS_AUTH_PASSWORD}"},
		)
	}
	if s.Office == OfficeCollabora {
		env = append(env,
			KV{"FRONTEND_APP_HANDLER_SECURE_VIEW_APP_ADDR", "com.owncloud.api.collaboration.CollaboraOnline"},
			KV{"GRAPH_AVAILABLE_ROLES", "b1e2218d-eef8-4d4c-b82d-0f1a1b48f3b5,a8d5fe5e-96e3-418d-825b-534dbdf22b99,fb6c3e19-e378-47e5-b277-9732f9de6e21,58c63c02-1d89-4572-916a-870abc5a1b7d,2d00ce52-1fc2-4dbc-8b95-a73b73395f5a,1c996275-f1c9-4e71-abdf-a42f6495e960,312c0871-5ef7-4b3a-85b6-0e4074c64049,aa97fe03-7980-45ac-9e50-b325749fd7e6"},
		)
	}
	if s.Search {
		env = append(env,
			KV{"SEARCH_EXTRACTOR_TYPE", "tika"},
			KV{"SEARCH_EXTRACTOR_TIKA_TIKA_URL", "http://tika:9998"},
			KV{"FRONTEND_FULL_TEXT_SEARCH_ENABLED", "true"},
		)
	}
	if s.Antivirus {
		addServices = append(addServices, "antivirus")
		env = append(env,
			KV{"ANTIVIRUS_SCANNER_TYPE", "clamav"},
			KV{"ANTIVIRUS_CLAMAV_SOCKET", "/var/run/clamav/clamd.sock"},
			KV{"POSTPROCESSING_STEPS", "virusscan"},
			KV{"STORAGE_USERS_DATA_GATEWAY_URL", "http://ocis:9200/data"},
		)
	}
	if s.SMTPHost != "" {
		addServices = append(addServices, "notifications")
		auth := "auto"
		if s.SMTPUsername == "" {
			auth = "none"
		}
		env = append(env,
			KV{"NOTIFICATIONS_SMTP_HOST", "${SMTP_HOST}"},
			KV{"NOTIFICATIONS_SMTP_PORT", "${SMTP_PORT}"},
			KV{"NOTIFICATIONS_SMTP_SENDER", "${SMTP_SENDER:-ownCloud <noreply@" + s.Domain + ">}"},
			KV{"NOTIFICATIONS_SMTP_USERNAME", "${SMTP_USERNAME}"},
			KV{"NOTIFICATIONS_SMTP_PASSWORD", "${SMTP_PASSWORD}"},
			KV{"NOTIFICATIONS_SMTP_AUTHENTICATION", auth},
			KV{"NOTIFICATIONS_SMTP_ENCRYPTION", "${SMTP_ENCRYPTION}"},
		)
	}
	if s.Keycloak {
		env = append(env,
			KV{"PROXY_AUTOPROVISION_ACCOUNTS", "true"},
			KV{"PROXY_ROLE_ASSIGNMENT_DRIVER", "oidc"},
			KV{"OCIS_OIDC_ISSUER", s.KeycloakURL() + "/realms/oCIS"},
			KV{"PROXY_OIDC_REWRITE_WELLKNOWN", "true"},
			KV{"WEB_OIDC_CLIENT_ID", "web"},
			KV{"PROXY_USER_OIDC_CLAIM", "preferred_username"},
			KV{"PROXY_USER_CS3_CLAIM", "username"},
			KV{"OCIS_EXCLUDE_RUN_SERVICES", "idp"},
			KV{"GRAPH_ASSIGN_DEFAULT_USER_ROLE", "false"},
			KV{"GRAPH_USERNAME_MATCH", "none"},
			KV{"WEB_OIDC_SCOPE", "openid profile email acr"},
		)
	}
	if s.Vault {
		env = append(env,
			KV{"OCIS_MFA_ENABLED", "true"},
			KV{"OCIS_ENABLE_VAULT_MODE", "true"},
			KV{"SETTINGS_GRPC_ADDR", "ocis:9191"},
		)
	}
	if link := s.EditLink(); link != "" {
		// compose would read a $ in the link as a variable
		env = append(env, KV{"WEB_OPTION_ACCOUNT_EDIT_LINK_HREF", strings.ReplaceAll(link, "$", "$$")})
	}
	if len(addServices) > 0 {
		env = append(env, KV{"OCIS_ADD_RUN_SERVICES", strings.Join(addServices, ",")})
	}

	ocisVols := append([]string{}, ocisVolumes...)
	ocisVols = append(ocisVols, "./config/csp.yaml:/etc/ocis-installer/csp.yaml:ro")
	if s.Antivirus {
		ocisVols = append(ocisVols, "clamav-socket:/var/run/clamav")
	}

	traefik := &Service{
		Name:    "traefik",
		Image:   "traefik:${TRAEFIK_DOCKER_TAG}",
		Command: []string{"--configFile=/etc/traefik/traefik.yml"},
		Volumes: []string{"./traefik:/etc/traefik:ro", "traefik-certs:/certs"},
	}
	if s.Proxy == ProxyDocker {
		traefik.Volumes = append(traefik.Volumes, "/var/run/docker.sock:/var/run/docker.sock:ro")
	}
	ocisNet := NetRef{Key: netOcis}
	if !s.IsIP() {
		// containers reach the public address through Traefik, without leaving Docker
		ocisNet.Aliases = []string{s.Domain}
	}
	traefik.Networks = []NetRef{ocisNet}

	st.Services = append(st.Services, traefik,
		&Service{
			Name:       "ocis-data-init",
			Image:      "alpine:3",
			User:       "root",
			Entrypoint: []string{"/bin/sh", "-c"},
			// oCIS runs as uid 1000. Check the owners on every start instead of
			// a one-time marker: running without Docker in between gives the
			// folders to the "ocis" service user. Looking two levels deep also
			// catches an interrupted chown, without walking all files each time.
			// busybox find knows -user (not -uid); if find fails, chown anyway.
			Command:   []string{`for d in /etc/ocis /var/lib/ocis; do o=$$(find "$$d" -maxdepth 2 ! -user 1000) || o=failed; [ -z "$$o" ] || chown -R 1000:1000 "$$d"; done`},
			Volumes:   ocisVolumes,
			OneShot:   true,
			NoNetwork: true,
		},
		&Service{
			Name:       "ocis",
			Image:      ocisImage,
			Entrypoint: []string{"/bin/sh", "-c"},
			Command:    []string{"[ -f /etc/ocis/ocis.yaml ] || ocis init --insecure " + insecure + "; exec ocis server"},
			EnvFile:    "./ocis.env",
			Env:        env,
			Volumes:    ocisVols,
			Networks:   []NetRef{{Key: netOcis}},
			DependsOn:  []Dep{{"ocis-data-init", "service_completed_successfully"}},
		},
	)

	// --- office -------------------------------------------------------
	switch s.Office {
	case OfficeCollabora:
		st.Networks = append(st.Networks, NetDef{Key: netCollabora, Internal: true})
		traefik.Networks = append(traefik.Networks, NetRef{Key: netCollabora})
		st.Routes = append(st.Routes, Route{Name: "collabora", EntryPoint: "collabora", Port: s.CollaboraPort, Target: "collabora", TargetPort: 9980, Network: st.netName(netCollabora), Exclude: collaboraRESTPaths})
		st.Services = append(st.Services,
			collaborationService(s, "collaboration", "CollaboraOnline", "Collabora", s.CollaboraURL(), s.CollaboraURL()+"/favicon.ico", insecure,
				[]NetRef{{Key: netOcis}, {Key: netCollabora}}, "collabora"),
			&Service{
				Name:  "collabora",
				Image: "collabora/code:${COLLABORA_DOCKER_TAG}",
				Env: []KV{
					{"DONT_GEN_SSL_CERT", "YES"},
					{"extra_params", "--o:ssl.enable=false --o:ssl.termination=true --o:welcome.enable=false --o:net.frame_ancestors=" + s.hostPort(s.HTTPSPort)},
					{"username", "admin"},
					{"password", "${COLLABORA_ADMIN_PASSWORD}"},
				},
				Volumes: []string{
					"./config/collabora/coolwsd.xml:/etc/coolwsd/coolwsd.xml:ro",
					"./config/collabora/proof_key:/etc/coolwsd/proof_key:ro",
				},
				Networks:    []NetRef{{Key: netCollabora}},
				CapAdd:      []string{"MKNOD"},
				Healthcheck: []string{"CMD", "/usr/bin/coolwsd", "--probe"},
			},
		)
	case OfficeOnlyOffice:
		st.Routes = append(st.Routes, Route{Name: "onlyoffice", EntryPoint: "onlyoffice", Port: s.OnlyOfficePort, Target: "onlyoffice", TargetPort: 80, Network: st.netName(netOcis),
			Headers: []KV{{"X-Forwarded-Proto", "https"}}}) // websockets fail without it
		st.Services = append(st.Services,
			collaborationService(s, "collaboration-oo", "OnlyOffice", "OnlyOffice", s.OnlyOfficeURL(),
				s.OnlyOfficeURL()+"/web-apps/apps/documenteditor/main/resources/img/favicon.ico", insecure,
				[]NetRef{{Key: netOcis}}, "onlyoffice"),
			&Service{
				Name:       "onlyoffice",
				Image:      "onlyoffice/documentserver:${ONLYOFFICE_DOCKER_TAG}",
				Entrypoint: []string{"/bin/sh", "/entrypoint-override.sh"},
				Env: []KV{
					{"WOPI_ENABLED", "true"},
					{"USE_UNAUTHORIZED_STORAGE", insecure},
					{"JWT_ENABLED", "false"},
				},
				Volumes: []string{
					"./config/onlyoffice/entrypoint-override.sh:/entrypoint-override.sh:ro",
					"./config/onlyoffice/local.json:/etc/onlyoffice/documentserver/local.dist.json:ro",
				},
				Networks:    []NetRef{{Key: netOcis}},
				Healthcheck: []string{"CMD", "curl", "-f", "http://localhost/hosting/discovery"},
			},
		)
	}

	// --- search and antivirus ----------------------------------------
	if s.Search {
		st.Services = append(st.Services, &Service{Name: "tika", Image: "apache/tika:${TIKA_DOCKER_TAG}", Networks: []NetRef{{Key: netOcis}}})
	}
	if s.Antivirus {
		st.Volumes = append(st.Volumes, "clamav-socket", "clamav-db")
		st.Services = append(st.Services, &Service{
			Name:     "clamav",
			Image:    "clamav/clamav-debian:${CLAMAV_DOCKER_TAG}", // also built for arm64, unlike clamav/clamav
			Volumes:  []string{"clamav-socket:/tmp", "clamav-db:/var/lib/clamav"},
			Networks: []NetRef{{Key: netOcis}},
		})
	}

	// --- Keycloak and vault ------------------------------------------
	if s.Keycloak {
		st.Routes = append(st.Routes, Route{Name: "keycloak", EntryPoint: "keycloak", Port: s.KeycloakPort, Target: "keycloak", TargetPort: 8080, Network: st.netName(netOcis)})
		st.Services = append(st.Services,
			&Service{
				Name:  "postgres",
				Image: "postgres:${POSTGRES_DOCKER_TAG}",
				Env: []KV{
					{"POSTGRES_DB", "keycloak"},
					{"POSTGRES_USER", "keycloak"},
					{"POSTGRES_PASSWORD", "${KEYCLOAK_DB_PASSWORD}"},
				},
				Volumes:  []string{"${DATA_DIR}/keycloak-postgres:/var/lib/postgresql"},
				Networks: []NetRef{{Key: netOcis}},
			},
			&Service{
				Name:    "keycloak",
				Image:   "quay.io/keycloak/keycloak:${KEYCLOAK_DOCKER_TAG}",
				Command: []string{"start", "--spi-connections-http-client-default-disable-trust-manager=" + insecure, "--import-realm"},
				Env: []KV{
					{"KC_HOSTNAME", s.KeycloakURL()},
					{"KC_DB", "postgres"},
					{"KC_DB_URL", "jdbc:postgresql://postgres:5432/keycloak"},
					{"KC_DB_USERNAME", "keycloak"},
					{"KC_DB_PASSWORD", "${KEYCLOAK_DB_PASSWORD}"},
					{"KC_BOOTSTRAP_ADMIN_USERNAME", "admin"},
					{"KC_BOOTSTRAP_ADMIN_PASSWORD", "${KEYCLOAK_ADMIN_PASSWORD}"},
					{"KC_PROXY_HEADERS", "xforwarded"},
					{"KC_HTTP_ENABLED", "true"},
				},
				Volumes:   []string{"./config/keycloak/oCIS-realm.json:/opt/keycloak/data/import/oCIS-realm.json:ro"},
				Networks:  []NetRef{{Key: netOcis}},
				DependsOn: []Dep{{"postgres", "service_started"}},
			},
		)
	}
	if s.Vault {
		st.Services = append(st.Services, &Service{
			Name:    "storage-users-vault",
			Image:   ocisImage,
			Command: []string{"storage-users", "server"},
			Env: []KV{
				{"OCIS_LOG_LEVEL", "${LOG_LEVEL:-info}"},
				{"OCIS_GATEWAY_GRPC_ADDR", "ocis:9142"},
				{"OCIS_EVENTS_ENDPOINT", "ocis:9233"},
				{"OCIS_CACHE_STORE_NODES", "ocis:9233"},
				{"MICRO_REGISTRY_ADDRESS", "ocis:9233"},
				{"OCIS_NATS_AUTH_USERNAME", natsAuthUsername},
				{"OCIS_NATS_AUTH_PASSWORD", "${NATS_AUTH_PASSWORD}"},
				{"STORAGE_USERS_ENABLE_VAULT_MODE", "true"},
				{"STORAGE_USERS_SERVICE_NAME", "storage-users-vault"},
				{"STORAGE_USERS_GRPC_ADDR", "storage-users-vault:9285"},
				{"STORAGE_USERS_HTTP_ADDR", "storage-users-vault:9286"},
				{"STORAGE_USERS_DATA_SERVER_URL", "http://storage-users-vault:9286/data"},
				{"STORAGE_USERS_DEBUG_ADDR", "storage-users-vault:9287"},
				{"STORAGE_USERS_OCIS_ROOT", "/var/lib/ocis/storage/users-vault"},
				{"STORAGE_USERS_EVENTS_CONSUMER_GROUP", "vault-dcfs"},
			},
			Volumes:   ocisVolumes,
			Networks:  []NetRef{{Key: netOcis}},
			DependsOn: []Dep{{"ocis", "service_started"}},
		})
	}

	if s.External() {
		st.useExternalWebServer()
		return st
	}
	for _, r := range st.Routes {
		traefik.Ports = append(traefik.Ports, fmt.Sprintf("%d:%d", r.Port, r.Port))
	}
	traefik.Ports = append([]string{fmt.Sprintf("%d:%d", s.HTTPPort, s.HTTPPort)}, traefik.Ports...)

	if s.Proxy == ProxyDocker {
		for _, r := range st.Routes {
			st.service(r.Target).Labels = append(st.service(r.Target).Labels, routeLabels(s, r)...)
		}
	}
	return st
}

// useExternalWebServer replaces Traefik with the user's own web server: the
// services publish their ports on 127.0.0.1 only, and reach the public
// address through the web server on the host.
func (st *Stack) useExternalWebServer() {
	local := map[string]string{
		"ocis":       fmt.Sprintf("127.0.0.1:%d:9200", localOcisPort),
		"collabora":  fmt.Sprintf("127.0.0.1:%d:9980", localCollaboraPort),
		"onlyoffice": fmt.Sprintf("127.0.0.1:%d:80", localOnlyOfficePort),
		"keycloak":   fmt.Sprintf("127.0.0.1:%d:8080", localKeycloakPort),
	}
	var kept []*Service
	for _, svc := range st.Services {
		if svc.Name == "traefik" {
			continue
		}
		if p, ok := local[svc.Name]; ok {
			svc.Ports = []string{p}
		}
		// containers that call the public address (oCIS's own login, the
		// office apps, Keycloak) go to the web server on the host
		if !st.S.IsIP() && !svc.NoNetwork && svc.Name != "tika" && svc.Name != "clamav" && svc.Name != "postgres" {
			svc.ExtraHosts = []string{st.S.Domain + ":host-gateway"}
		}
		kept = append(kept, svc)
	}
	// One network only: a second network for Collabora would have to be
	// non-internal to publish its port, and then the collaboration service
	// may register its address on that network, which oCIS cannot reach.
	for _, svc := range kept {
		var nets []NetRef
		seen := false
		for _, n := range svc.Networks {
			if n.Key == netCollabora || n.Key == netOcis {
				if !seen {
					nets = append(nets, NetRef{Key: netOcis, Aliases: n.Aliases})
					seen = true
				}
				continue
			}
			nets = append(nets, n)
		}
		svc.Networks = nets
	}
	st.Services = kept
	st.Routes = nil
	var vols []string
	for _, v := range st.Volumes {
		if v != "traefik-certs" {
			vols = append(vols, v)
		}
	}
	st.Volumes = vols
	st.Networks = []NetDef{{Key: netOcis}}
}

func collaborationService(s *Settings, name, appName, product, appAddr, icon, insecure string, nets []NetRef, office string) *Service {
	// oCIS calls the service at the address it registers. Listening on
	// 0.0.0.0 registers the IP of a random network when it has two (Collabora
	// uses its own), and oCIS then cannot reach it ("app not found"). This
	// name exists only on the oCIS network, so it resolves to that IP.
	grpcHost := name + "-grpc"
	for i := range nets {
		if nets[i].Key == netOcis {
			nets[i].Aliases = append(nets[i].Aliases, grpcHost)
		}
	}
	return &Service{
		Name:    name,
		Image:   ocisImage,
		Command: []string{"collaboration", "server"},
		Env: []KV{
			{"COLLABORATION_GRPC_ADDR", grpcHost + ":9301"},
			{"COLLABORATION_HTTP_ADDR", "0.0.0.0:9300"},
			{"MICRO_REGISTRY", "nats-js-kv"},
			{"MICRO_REGISTRY_ADDRESS", "ocis:9233"},
			{"OCIS_NATS_AUTH_USERNAME", natsAuthUsername},
			{"OCIS_NATS_AUTH_PASSWORD", "${NATS_AUTH_PASSWORD}"},
			{"COLLABORATION_WOPI_SRC", "http://" + name + ":9300"},
			{"COLLABORATION_APP_NAME", appName},
			{"COLLABORATION_APP_PRODUCT", product},
			{"COLLABORATION_APP_ADDR", appAddr},
			{"COLLABORATION_APP_ICON", icon},
			{"COLLABORATION_APP_INSECURE", insecure},
			{"COLLABORATION_CS3API_DATAGATEWAY_INSECURE", insecure},
			{"COLLABORATION_LOG_LEVEL", "${LOG_LEVEL:-info}"},
			{"OCIS_URL", s.URL()},
		},
		Volumes:   []string{"${DATA_DIR}/ocis-config:/etc/ocis"},
		Networks:  nets,
		DependsOn: []Dep{{"ocis", "service_started"}, {office, "service_healthy"}},
	}
}

func (st *Stack) service(name string) *Service {
	for _, s := range st.Services {
		if s.Name == name {
			return s
		}
	}
	panic("unknown service " + name)
}

// rule matches the requests a route serves. With Let's Encrypt the domain
// must be named so Traefik knows which certificate to request.
func routeRule(s *Settings, r Route) string {
	rule := "PathPrefix(`/`)"
	if s.TLS == TLSLetsEncrypt {
		rule = "Host(`" + s.Domain + "`)"
	}
	if r.Exclude != "" {
		rule += " && !PathRegexp(`" + r.Exclude + "`)"
	}
	return rule
}

func routeLabels(s *Settings, r Route) []string {
	p := "traefik.http.routers." + r.Name
	l := []string{
		"traefik.enable=true",
		"traefik.docker.network=" + r.Network,
		p + ".entrypoints=" + r.EntryPoint,
		p + ".rule=" + routeRule(s, r),
		p + ".service=" + r.Name,
		p + ".tls=true",
	}
	if s.TLS == TLSLetsEncrypt {
		l = append(l, p+".tls.certresolver=letsencrypt")
	}
	l = append(l, fmt.Sprintf("traefik.http.services.%s.loadbalancer.server.port=%d", r.Name, r.TargetPort))
	if len(r.Headers) > 0 {
		for _, h := range r.Headers {
			l = append(l, fmt.Sprintf("traefik.http.middlewares.%s-headers.headers.customrequestheaders.%s=%s", r.Name, h.K, h.V))
		}
		l = append(l, p+".middlewares="+r.Name+"-headers")
	}
	return l
}
