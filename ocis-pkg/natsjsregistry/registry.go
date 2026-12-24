// Package natsjsregistry implements a registry using natsjs kv store
package natsjsregistry

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	natsjskv "github.com/go-micro/plugins/v4/store/nats-js-kv"
	"github.com/nats-io/nats.go"
	"github.com/owncloud/ocis/v2/ocis-pkg/config/envdecode"
	"github.com/owncloud/ocis/v2/ocis-pkg/generators"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/reva/v2/pkg/natsauth"
	revastore "github.com/owncloud/reva/v2/pkg/store"
	"go-micro.dev/v4/registry"
	"go-micro.dev/v4/server"
	"go-micro.dev/v4/store"
	"go-micro.dev/v4/util/cmd"
)

var (
	_registryName           = "nats-js-kv"
	_registryAddressEnv     = "MICRO_REGISTRY_ADDRESS"
	_registryUsernameEnv    = "MICRO_REGISTRY_AUTH_USERNAME"
	_registryPasswordEnv    = "MICRO_REGISTRY_AUTH_PASSWORD"
	_registryCredsFileEnv   = "MICRO_REGISTRY_AUTH_CREDS_FILE"
	_registryCredsEnv       = "MICRO_REGISTRY_AUTH_CREDS"
	_natsCredsFileEnv       = "OCIS_NATS_CREDS_FILE"
	_natsCredsEnv           = "OCIS_NATS_CREDS"
	_registryEnableTLSEnv   = "MICRO_REGISTRY_ENABLE_TLS"
	_registryTLSInsecureEnv = "MICRO_REGISTRY_TLS_INSECURE"
	_registryTLSRootCAEnv   = "MICRO_REGISTRY_TLS_ROOT_CA_CERTIFICATE"

	_serviceDelimiter = "@"
)

func init() {
	cmd.DefaultRegistries[_registryName] = NewRegistryMicro
}

// NewRegistryMicro returns a new natsjs registry, forcing the service name
// to be "_go-micro". This is the registry that is intended to be used by
// go-micro
func NewRegistryMicro(opts ...registry.Option) registry.Registry {
	overwrittenOpts := append(opts, ServiceName("_go-micro"))
	return NewRegistry(overwrittenOpts...)
}

// NewRegistry returns a new natsjs registry
func NewRegistry(opts ...registry.Option) registry.Registry {
	options := registry.Options{
		Context: context.Background(),
	}
	for _, o := range opts {
		o(&options)
	}
	defaultTTL, _ := options.Context.Value(defaultTTLKey{}).(time.Duration)
	n := &storeregistry{
		opts:       options,
		typ:        _registryName,
		defaultTTL: defaultTTL,
	}
	n.store = natsjskv.NewStore(n.storeOptions(options)...)
	return n
}

type storeregistry struct {
	opts       registry.Options
	store      store.Store
	typ        string
	defaultTTL time.Duration
	lock       sync.RWMutex

	// credsChecked is true after the first check of the NATS credentials.
	credsChecked atomic.Bool
}

// Init inits the registry
func (n *storeregistry) Init(opts ...registry.Option) error {
	n.lock.Lock()
	defer n.lock.Unlock()

	for _, o := range opts {
		o(&n.opts)
	}
	// NewStore and Init each apply the full option list on their own; giving
	// NewStore the options too would just apply them twice.
	n.store = natsjskv.NewStore()
	return n.store.Init(n.storeOptions(n.opts)...)
}

// Options returns the configured options
func (n *storeregistry) Options() registry.Options {
	return n.opts
}

// Register adds a service to the registry
func (n *storeregistry) Register(s *registry.Service, opts ...registry.RegisterOption) error {
	n.lock.RLock()
	defer n.lock.RUnlock()

	if s == nil {
		return errors.New("wont store nil service")
	}

	var options registry.RegisterOptions
	options.TTL = n.defaultTTL
	for _, o := range opts {
		o(&options)
	}

	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return n.store.Write(&store.Record{
		Key:    s.Name + _serviceDelimiter + server.DefaultId + _serviceDelimiter + s.Version,
		Value:  b,
		Expiry: options.TTL,
	})
}

// Deregister removes a service from the registry.
func (n *storeregistry) Deregister(s *registry.Service, _ ...registry.DeregisterOption) error {
	n.lock.RLock()
	defer n.lock.RUnlock()
	return n.store.Delete(s.Name + _serviceDelimiter + server.DefaultId + _serviceDelimiter + s.Version)
}

// GetService gets a specific service from the registry
func (n *storeregistry) GetService(s string, _ ...registry.GetOption) ([]*registry.Service, error) {
	// avoid listing e.g. `webfinger` when requesting `web` by adding the delimiter to the service name
	return n.listServices(store.ListPrefix(s + _serviceDelimiter))
}

// ListServices lists all registered services
func (n *storeregistry) ListServices(...registry.ListOption) ([]*registry.Service, error) {
	return n.listServices()
}

// Watch allowes following the changes in the registry if it would be implemented
func (n *storeregistry) Watch(...registry.WatchOption) (registry.Watcher, error) {
	return NewWatcher(n)
}

// String returns the name of the registry
func (n *storeregistry) String() string {
	return n.typ
}

func (n *storeregistry) listServices(opts ...store.ListOption) ([]*registry.Service, error) {
	n.lock.RLock()
	defer n.lock.RUnlock()

	keys, err := n.store.List(opts...)
	if err != nil {
		return nil, err
	}

	versions := map[string]*registry.Service{}
	for _, k := range keys {
		s, err := n.getNode(k)
		if err != nil {
			// TODO: continue ?
			return nil, err
		}
		if versions[s.Version] == nil {
			versions[s.Version] = s
		} else {
			versions[s.Version].Nodes = append(versions[s.Version].Nodes, s.Nodes...)
		}
	}
	svcs := make([]*registry.Service, 0, len(versions))
	for _, s := range versions {
		svcs = append(svcs, s)
	}
	return svcs, nil
}

// getNode retrieves a node from the store. It returns a service to also keep track of the version.
func (n *storeregistry) getNode(s string) (*registry.Service, error) {
	recs, err := n.store.Read(s)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, registry.ErrNotFound
	}
	var svc registry.Service
	if err := json.Unmarshal(recs[0].Value, &svc); err != nil {
		return nil, err
	}
	return &svc, nil
}

func (n *storeregistry) storeOptions(opts registry.Options) []store.Option {
	storeoptions := []store.Option{
		store.Database("service-registry"),
		store.Table("service-registry"),
		natsjskv.DefaultMemory(),
		natsjskv.EncodeKeys(),
	}

	if defaultTTL, ok := opts.Context.Value(defaultTTLKey{}).(time.Duration); ok {
		storeoptions = append(storeoptions, natsjskv.DefaultTTL(defaultTTL))
	}

	serviceName := "_unknown" // use "_unknown" as default service name if nothing else is provided
	if name, ok := opts.Context.Value(serviceNameKey{}).(string); ok {
		serviceName = name
	}

	addr := []string{"127.0.0.1:9233"}
	if len(opts.Addrs) > 0 {
		addr = opts.Addrs
	} else if a := strings.Split(os.Getenv(_registryAddressEnv), ","); len(a) > 0 && a[0] != "" {
		addr = a
	}
	storeoptions = append(storeoptions, store.Nodes(addr...))

	natsOptions := nats.GetDefaultOptions()
	natsOptions.Name = generators.GenerateConnectionName(serviceName, generators.NTypeRegistry)
	natsOptions.User, natsOptions.Password = getAuth()
	credsOpt, err := n.credentialsOption()
	if err != nil {
		exit(serviceName, err, "cannot use the nats credentials of the registry")
	}
	if credsOpt != nil {
		natsOptions.User, natsOptions.Password = "", ""
		if err := credsOpt(&natsOptions); err != nil {
			exit(serviceName, err, "cannot use the nats credentials of the registry")
		}
	}
	if tlsConf := getTLS(); tlsConf != nil {
		natsOptions.TLSConfig = tlsConf
		natsOptions.Secure = true
	}
	natsOptions.ReconnectedCB = func(_ *nats.Conn) {
		if err := n.Init(); err != nil {
			exit(serviceName, err, "cannot reconnect to nats")
		}
	}
	natsOptions.ClosedCB = func(_ *nats.Conn) {
		exit(serviceName, nil, "nats connection closed")
	}
	storeoptions = append(storeoptions, natsjskv.NatsOptions(natsOptions))

	if so, ok := opts.Context.Value(storeOptionsKey{}).([]store.Option); ok {
		storeoptions = append(storeoptions, so...)
	}

	return storeoptions
}

// getAuth returns the username and the password for the registry. When the registry
// has no other NATS credentials, they come from OCIS_NATS_AUTH_USERNAME and
// OCIS_NATS_AUTH_PASSWORD, like for every other NATS client.
func getAuth() (string, string) {
	cfg := decodeCredsScope()
	return cfg.AuthUsername, cfg.AuthPassword
}

// credentialsOption returns the nats.Option for the JWT credentials of the registry.
//
// Only the first call checks the credentials, at startup. An invalid value then stops
// the service. Later calls happen in Init, for example after a reconnect. A rotated
// .creds file can then be partly written. So later calls do not check the file.
// The option of a later call reads the file only when the connection connects.
// The connection retries on an error.
func (n *storeregistry) credentialsOption() (nats.Option, error) {
	credsFile, creds := getCreds()
	if !n.credsChecked.Swap(true) {
		return natsauth.CredentialsOption(credsFile, creds)
	}
	return natsauth.Option(credsFile, creds), nil
}

// exit logs the error through the oCIS logger and stops the process. The registry
// constructor cannot return an error, because go-micro defines its signature.
func exit(serviceName string, err error, msg string) {
	logger := log.NewLogger(log.Name(serviceName), log.Level("error"))
	logger.Error().Err(err).Msg(msg)
	os.Exit(1)
}

// credsScope lets resolveCredsScope apply the same precedence as other services.
// The leading empty tag entry puts AuthUsername/AuthPassword at registry-JWT scope.
type credsScope struct {
	CredsFile    string `env:"OCIS_NATS_CREDS_FILE;MICRO_REGISTRY_AUTH_CREDS_FILE" desc:"Path to a NATS .creds file with a user JWT and an NKey seed. Use it to authenticate the service registry with the nats cluster when NATS runs in JWT (operator) mode." introductionVersion:"9.0.0"`
	Creds        string `env:"OCIS_NATS_CREDS;MICRO_REGISTRY_AUTH_CREDS" desc:"Content of a NATS .creds file with a user JWT and an NKey seed. Use it to authenticate the service registry with the nats cluster when NATS runs in JWT (operator) mode. Takes precedence over the path of a .creds file." introductionVersion:"9.0.0"`
	AuthUsername string `env:";MICRO_REGISTRY_AUTH_USERNAME" desc:"The username to authenticate the service registry with the nats cluster. Optional when using nats to authenticate with the nats cluster." introductionVersion:"5.0"`
	AuthPassword string `env:";MICRO_REGISTRY_AUTH_PASSWORD" desc:"The password to authenticate the service registry with the nats cluster. Optional when using nats to authenticate with the nats cluster." introductionVersion:"5.0"`
}

// getCreds returns the path and the content of the NATS .creds file for the registry,
// applying the same global/service-specific precedence as every other service config.
func getCreds() (string, string) {
	cfg := decodeCredsScope()
	return cfg.CredsFile, cfg.Creds
}

// decodeCredsScope reads the NATS credentials of the registry from the environment.
func decodeCredsScope() credsScope {
	var cfg credsScope
	_ = envdecode.Decode(&cfg) // the only possible error is "no env var is set"; an empty result is correct then
	return cfg
}

var (
	_tlsOnce   sync.Once
	_tlsConfig *tls.Config
)

func getTLS() *tls.Config {
	_tlsOnce.Do(func() {
		if os.Getenv(_registryEnableTLSEnv) != "true" {
			return
		}
		// MICRO_REGISTRY_TLS_INSECURE disables authentication of the NATS server. It must
		// only be used for testing with self-signed certificates, never in production.
		insecure := os.Getenv(_registryTLSInsecureEnv) == "true"
		rootCA := os.Getenv(_registryTLSRootCAEnv)
		_tlsConfig = revastore.BuildNatsTLSConfig(insecure, rootCA)
	})
	return _tlsConfig
}
