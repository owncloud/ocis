package config

import (
	"context"

	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
)

// Config combines all available configuration parts.
type Config struct {
	Commons *shared.Commons `yaml:"-"` // don't use this directly as configuration for a service
	Service Service         `yaml:"-"`
	Tracing *Tracing        `yaml:"tracing"`
	Log     *Log            `yaml:"log"`
	Debug   Debug           `yaml:"debug"`

	Nats Nats `ociConfig:"nats"`

	Context context.Context `yaml:"-"`
}

// Nats is the nats config
type Nats struct {
	Host                    string `yaml:"host" env:"NATS_NATS_HOST" desc:"Bind address." introductionVersion:"pre5.0"`
	Port                    int    `yaml:"port" env:"NATS_NATS_PORT" desc:"Bind port." introductionVersion:"pre5.0"`
	ClusterID               string `yaml:"clusterid" env:"NATS_NATS_CLUSTER_ID" desc:"ID of the NATS cluster." introductionVersion:"pre5.0"`
	StoreDir                string `yaml:"store_dir" env:"NATS_NATS_STORE_DIR" desc:"The directory where the filesystem storage will store NATS JetStream data. If not defined, the root directory derives from $OCIS_BASE_DATA_PATH/nats." introductionVersion:"pre5.0"`
	TLSCert                 string `yaml:"tls_cert" env:"NATS_TLS_CERT" desc:"Path/File name of the TLS server certificate (in PEM format) for the NATS listener. If not defined, the root directory derives from $OCIS_BASE_DATA_PATH/nats." introductionVersion:"pre5.0"`
	TLSKey                  string `yaml:"tls_key" env:"NATS_TLS_KEY" desc:"Path/File name for the TLS certificate key (in PEM format) for the NATS listener. If not defined, the root directory derives from $OCIS_BASE_DATA_PATH/nats." introductionVersion:"pre5.0"`
	TLSSkipVerifyClientCert bool   `yaml:"tls_skip_verify_client_cert" env:"OCIS_INSECURE;NATS_TLS_SKIP_VERIFY_CLIENT_CERT" desc:"Whether the NATS server should skip the client certificate verification during the TLS handshake." introductionVersion:"pre5.0"`
	EnableTLS               bool   `yaml:"enable_tls" env:"OCIS_EVENTS_ENABLE_TLS;NATS_EVENTS_ENABLE_TLS" desc:"Enable TLS for the connection to the events broker. The events broker is the ocis service which receives and delivers events between the services." introductionVersion:"pre5.0"`
	AuthUsername            string `yaml:"-" env:"OCIS_NATS_AUTH_USERNAME" desc:"The username that the NATS server requires from each client. Set it together with the password. The NATS clients of all services also use OCIS_NATS_AUTH_USERNAME when they have no other NATS credentials. When this variable and OCIS_NATS_AUTH_PASSWORD are empty, oCIS uses the nats_auth section of the ocis.yaml file. If the username and the password are empty, the server accepts clients without authentication. The server then starts on a loopback address only, or when NATS_ALLOW_NO_AUTH is true." introductionVersion:"%%NEXT%%"`
	AuthPassword            string `yaml:"-" env:"OCIS_NATS_AUTH_PASSWORD" desc:"The password that the NATS server requires from each client. Set it together with the username. The NATS clients of all services also use OCIS_NATS_AUTH_PASSWORD when they have no other NATS credentials. When this variable and OCIS_NATS_AUTH_USERNAME are empty, oCIS uses the nats_auth section of the ocis.yaml file. If the username and the password are empty, the server accepts clients without authentication. The server then starts on a loopback address only, or when NATS_ALLOW_NO_AUTH is true." introductionVersion:"%%NEXT%%" mask:"password"`
	AllowNoAuth             bool   `yaml:"allow_no_auth" env:"NATS_ALLOW_NO_AUTH" desc:"Let the NATS server start without authentication on an address that is not a loopback address. Each process that can reach the address can then read and send all internal events. Use this only for tests. OCIS_INSECURE has no effect on this setting." introductionVersion:"%%NEXT%%"`
}

// Tracing is the tracing config
type Tracing struct {
	Enabled   bool   `yaml:"enabled" env:"OCIS_TRACING_ENABLED;NATS_TRACING_ENABLED" desc:"Activates tracing." introductionVersion:"pre5.0"`
	Type      string `yaml:"type" env:"OCIS_TRACING_TYPE;NATS_TRACING_TYPE" desc:"The type of tracing. Defaults to '', which is the same as 'jaeger'. Allowed tracing types are 'jaeger', 'otlp' and '' as of now." introductionVersion:"pre5.0"`
	Endpoint  string `yaml:"endpoint" env:"OCIS_TRACING_ENDPOINT;NATS_TRACING_ENDPOINT" desc:"The endpoint of the tracing agent." introductionVersion:"pre5.0"`
	Collector string `yaml:"collector" env:"OCIS_TRACING_COLLECTOR;NATS_TRACING_COLLECTOR" desc:"The HTTP endpoint for sending spans directly to a collector, i.e. http://jaeger-collector:14268/api/traces. Only used if the tracing endpoint is unset." introductionVersion:"pre5.0"`
}
