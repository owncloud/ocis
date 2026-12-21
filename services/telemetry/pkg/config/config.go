package config

import (
	"context"
	"time"

	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
)

// Config combines all available configuration parts.
type Config struct {
	Commons *shared.Commons `yaml:"-"` // don't use this directly as configuration for a service

	Service Service `yaml:"-"`

	Tracing *Tracing `yaml:"tracing"`
	Log     *Log     `yaml:"log"`

	Events    Events    `yaml:"events"`
	Telemetry Telemetry `yaml:"telemetry"`

	Context context.Context `yaml:"-"`
}

// Telemetry holds the settings of the telemetry snapshot.
type Telemetry struct {
	Endpoint   string        `yaml:"endpoint" env:"TELEMETRY_ENDPOINT" desc:"The URL the telemetry snapshot is POSTed to. Required to start the service." introductionVersion:"9.1.0"`
	Interval   time.Duration `yaml:"interval" env:"TELEMETRY_INTERVAL" desc:"The time between two snapshots." introductionVersion:"9.1.0"`
	InstanceID string        `yaml:"instance_id" env:"TELEMETRY_INSTANCE_ID" desc:"The ID that identifies this instance in the snapshot. If empty, a random ID is generated once and stored in the oCIS base data path." introductionVersion:"9.1.0"`
	Edition    string        `yaml:"edition" env:"OCIS_EDITION;TELEMETRY_EDITION" desc:"The edition of oCIS, reported in the snapshot." introductionVersion:"9.1.0"`
}

// Events combines the configuration options for the event bus.
type Events struct {
	Endpoint             string `yaml:"endpoint" env:"OCIS_EVENTS_ENDPOINT;TELEMETRY_EVENTS_ENDPOINT" desc:"The address of the event system. The event system is the message queuing service. It is used as message broker for the microservice architecture." introductionVersion:"9.1.0"`
	Cluster              string `yaml:"cluster" env:"OCIS_EVENTS_CLUSTER;TELEMETRY_EVENTS_CLUSTER" desc:"The clusterID of the event system. The event system is the message queuing service. It is used as message broker for the microservice architecture. Mandatory when using NATS as event system." introductionVersion:"9.1.0"`
	TLSInsecure          bool   `yaml:"tls_insecure" env:"OCIS_INSECURE;TELEMETRY_EVENTS_TLS_INSECURE" desc:"Whether to verify the server TLS certificates." introductionVersion:"9.1.0"`
	TLSRootCACertificate string `yaml:"tls_root_ca_certificate" env:"OCIS_EVENTS_TLS_ROOT_CA_CERTIFICATE;TELEMETRY_EVENTS_TLS_ROOT_CA_CERTIFICATE" desc:"The root CA certificate used to validate the server's TLS certificate. If provided TELEMETRY_EVENTS_TLS_INSECURE will be seen as false." introductionVersion:"9.1.0"`
	EnableTLS            bool   `yaml:"enable_tls" env:"OCIS_EVENTS_ENABLE_TLS;TELEMETRY_EVENTS_ENABLE_TLS" desc:"Enable TLS for the connection to the events broker. The events broker is the ocis service which receives and delivers events between the services." introductionVersion:"9.1.0"`
	AuthUsername         string `yaml:"username" env:"OCIS_EVENTS_AUTH_USERNAME;TELEMETRY_EVENTS_AUTH_USERNAME" desc:"The username to authenticate with the events broker. The events broker is the ocis service which receives and delivers events between the services." introductionVersion:"9.1.0"`
	AuthPassword         string `yaml:"password" env:"OCIS_EVENTS_AUTH_PASSWORD;TELEMETRY_EVENTS_AUTH_PASSWORD" desc:"The password to authenticate with the events broker. The events broker is the ocis service which receives and delivers events between the services." introductionVersion:"9.1.0"`
	CredsFile            string `yaml:"creds_file" env:"OCIS_NATS_CREDS_FILE;TELEMETRY_EVENTS_CREDS_FILE" desc:"Path to a NATS .creds file with a user JWT and an NKey seed. Use it to authenticate with the events broker when NATS runs in JWT (operator) mode. When set, the service does not use the username and the password. Exception: a service-specific username and password take precedence over the global OCIS_NATS_CREDS and OCIS_NATS_CREDS_FILE variables when both have a value. The service reads the file again on each reconnect." introductionVersion:"9.1.0"`
	Creds                string `mask:"password" yaml:"creds" env:"OCIS_NATS_CREDS;TELEMETRY_EVENTS_CREDS" desc:"Content of a NATS .creds file with a user JWT and an NKey seed. Use it to authenticate with the events broker when NATS runs in JWT (operator) mode. A service-specific variable takes precedence over a global variable. In the same scope, the content takes precedence over the path of a .creds file. When set, the service does not use the username and the password. Exception: a service-specific username and password take precedence over the global OCIS_NATS_CREDS and OCIS_NATS_CREDS_FILE variables when both have a value." introductionVersion:"9.1.0"`
}
