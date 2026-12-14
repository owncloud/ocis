// Copyright 2018-2023 CERN
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// In applying this license, CERN does not waive the privileges and immunities
// granted to it by virtue of its status as an Intergovernmental Organization
// or submit itself to any jurisdiction.

package store

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"os"
	"strings"
	"time"

	natsjs "github.com/go-micro/plugins/v4/store/nats-js"
	natsjskv "github.com/go-micro/plugins/v4/store/nats-js-kv"
	"github.com/go-micro/plugins/v4/store/redis"
	redisopts "github.com/go-redis/redis/v8"
	"github.com/nats-io/nats.go"
	"github.com/owncloud/ocis/v2/reva/pkg/natsauth"
	"github.com/owncloud/ocis/v2/reva/pkg/store/etcd"
	"github.com/owncloud/ocis/v2/reva/pkg/store/memory"
	"go-micro.dev/v4/logger"
	microstore "go-micro.dev/v4/store"
)

var ocMemStore *microstore.Store

const (
	// TypeMemory represents memory stores
	TypeMemory = "memory"
	// TypeNoop represents noop stores
	TypeNoop = "noop"
	// TypeEtcd represents etcd stores
	TypeEtcd = "etcd"
	// TypeRedis represents redis stores
	TypeRedis = "redis"
	// TypeRedisSentinel represents redis-sentinel stores
	TypeRedisSentinel = "redis-sentinel"
	// TypeOCMem represents ocmem stores
	TypeOCMem = "ocmem"
	// TypeNatsJS represents nats-js stores
	TypeNatsJS = "nats-js"
	// TypeNatsJSKV represents nats-js-kv stores
	TypeNatsJSKV = "nats-js-kv"
)

// UsesNats returns true when a store of the given type connects to NATS.
// Only these stores use the NATS credentials.
func UsesNats(storeType string) bool {
	return storeType == TypeNatsJS || storeType == TypeNatsJSKV
}

// Create initializes a new store
func Create(opts ...microstore.Option) microstore.Store {
	options := &microstore.Options{
		Context: context.Background(),
	}
	for _, o := range opts {
		o(options)
	}

	storeType, _ := options.Context.Value(typeContextKey{}).(string)

	if tlsOpts, ok := options.Context.Value(tlsContextKey{}).(tlsOptions); ok && tlsOpts.enable &&
		!UsesNats(storeType) {
		logger.Logf(logger.WarnLevel,
			"reva-store: TLS requested but store type %q does not support TLS — settings ignored", storeType)
	}

	switch storeType {
	case TypeNoop:
		return microstore.NewNoopStore(opts...)
	case TypeEtcd:
		return etcd.NewStore(opts...)
	case TypeRedis:
		// FIXME redis plugin does not support redis cluster or ring -> needs upstream patch or our implementation
		return redis.NewStore(opts...)
	case TypeRedisSentinel:
		redisMaster := ""
		redisNodes := []string{}
		for _, node := range options.Nodes {
			parts := strings.SplitN(node, "/", 2)
			if len(parts) != 2 {
				return nil
			}
			// the first node is used to retrieve the redis master
			redisNodes = append(redisNodes, parts[0])
			if redisMaster == "" {
				redisMaster = parts[1]
			}
		}
		return redis.NewStore(
			microstore.Database(options.Database),
			microstore.Table(options.Table),
			microstore.Nodes(redisNodes...),
			redis.WithRedisOptions(redisopts.UniversalOptions{
				MasterName: redisMaster,
			}),
		)
	case TypeOCMem:
		if ocMemStore == nil {
			var memStore microstore.Store

			sizeNum, _ := options.Context.Value(sizeContextKey{}).(int)
			if sizeNum <= 0 {
				memStore = memory.NewMultiMemStore()
			} else {
				memStore = memory.NewMultiMemStore(
					microstore.WithContext(
						memory.NewContext(
							context.Background(),
							map[string]interface{}{
								"maxCap": sizeNum,
							},
						)),
				)
			}
			ocMemStore = &memStore
		}
		return *ocMemStore
	case TypeNatsJS:
		ttl, _ := options.Context.Value(ttlContextKey{}).(time.Duration)
		if mem, _ := options.Context.Value(disablePersistanceContextKey{}).(bool); mem {
			opts = append(opts, natsjs.DefaultMemory())
		}
		// TODO nats needs a DefaultTTL option as it does not support per Write TTL ...
		// FIXME nats has restrictions on the key, we cannot use slashes AFAICT
		// host, port, clusterid
		natsOptions := defaultNatsOptions(options)
		return natsjs.NewStore(
			append(opts,
				natsjs.NatsOptions(natsOptions), // always pass in properly initialized default nats options
				natsjs.DefaultTTL(ttl))...,
		) // TODO test with ocis nats
	case TypeNatsJSKV:
		// NOTE: nats needs a DefaultTTL option as it does not support per Write TTL ...
		ttl, _ := options.Context.Value(ttlContextKey{}).(time.Duration)
		if mem, _ := options.Context.Value(disablePersistanceContextKey{}).(bool); mem {
			opts = append(opts, natsjskv.DefaultMemory())
		}

		natsOptions := defaultNatsOptions(options)
		return natsjskv.NewStore(
			append(opts,
				natsjskv.NatsOptions(natsOptions), // always pass in properly initialized default nats options
				natsjskv.EncodeKeys(),
				natsjskv.DefaultTTL(ttl))...,
		)
	case TypeMemory, "mem", "": // allow existing short form and use as default
		return microstore.NewMemoryStore(opts...)
	default:
		// try to log an error
		if options.Logger == nil {
			options.Logger = logger.DefaultLogger
		}
		options.Logger.Logf(logger.ErrorLevel, "unknown store type: '%s', falling back to memory", storeType)
		return microstore.NewMemoryStore(opts...)
	}
}

// defaultNatsOptions builds the nats.Options shared by the nats-js and
// nats-js-kv store backends. It overrides the NATS client defaults so the
// client never permanently gives up on a closed connection: the default
// MaxReconnect (60) combined with the default ReconnectWait (2s) means any
// NATS outage longer than ~2 minutes leaves the client permanently closed,
// which the store plugins then surface as "nats: connection closed" on every
// subsequent operation. Reconnecting forever, together with the connection
// state handlers, keeps the client alive and makes the transitions visible.
func defaultNatsOptions(options *microstore.Options) nats.Options {
	natsOptions := nats.GetDefaultOptions()
	natsOptions.Name = "reva-store"
	natsOptions.MaxReconnect = -1 // reconnect forever; the default of 60 gives up after ~2 minutes
	natsOptions.ReconnectWait = 5 * time.Second
	if auth, ok := options.Context.Value(authenticationContextKey{}).([]string); ok && len(auth) == 2 {
		natsOptions.User = auth[0]
		natsOptions.Password = auth[1]
	}
	if creds, ok := options.Context.Value(credentialsContextKey{}).(credentialsOptions); ok {
		credsOpt, err := natsauth.CredentialsOption(creds.credsFile, creds.creds)
		switch {
		case err != nil && creds.creds == "":
			// Create cannot return an error. A .creds file can appear or become
			// valid later, for example when a secret is mounted after the start.
			// So each connect attempt reads the file again.
			logger.Logf(logger.ErrorLevel, "reva-store: %v", err)
			credsOpt = natsauth.Option(creds.credsFile, "")
		case err != nil:
			// The content cannot change. Make each connect attempt fail with the
			// real cause instead of an authorization error from the server.
			logger.Logf(logger.ErrorLevel, "reva-store: %v", err)
			credsOpt = func(o *nats.Options) error {
				o.UserJWT = func() (string, error) { return "", err }
				o.SignatureCB = func([]byte) ([]byte, error) { return nil, err }
				return nil
			}
		}
		if credsOpt != nil {
			if natsOptions.User != "" || natsOptions.Password != "" {
				logger.Logf(logger.WarnLevel, "reva-store: nats jwt credentials are configured, ignoring username and password")
			}
			natsOptions.User, natsOptions.Password = "", ""
			_ = credsOpt(&natsOptions)
		}
	}
	if tlsOpts, ok := options.Context.Value(tlsContextKey{}).(tlsOptions); ok && tlsOpts.enable {
		natsOptions.TLSConfig = BuildNatsTLSConfig(tlsOpts.insecure, tlsOpts.rootCACert)
		natsOptions.Secure = true
	}
	natsOptions.DisconnectedErrCB = func(_ *nats.Conn, err error) {
		logger.Logf(logger.WarnLevel, "reva-store: nats connection disconnected: %v", err)
	}
	natsOptions.ReconnectedCB = func(c *nats.Conn) {
		logger.Logf(logger.InfoLevel, "reva-store: nats connection reconnected to %s", c.ConnectedUrl())
	}
	natsOptions.ClosedCB = func(_ *nats.Conn) {
		logger.Logf(logger.ErrorLevel, "reva-store: nats connection closed")
	}
	return natsOptions
}

// BuildNatsTLSConfig constructs a tls.Config for NATS client connections.
// insecure skips certificate verification; rootCACert is an optional path to a
// PEM file whose CA is used to validate the server certificate.
func BuildNatsTLSConfig(insecure bool, rootCACert string) *tls.Config {
	tlsConf := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure} //nolint:gosec
	if rootCACert != "" {
		b, err := os.ReadFile(rootCACert)
		if err != nil {
			logger.Logf(logger.WarnLevel, "reva-store: failed to read TLS root CA cert %q: %v", rootCACert, err)
		} else {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(b) {
				tlsConf.RootCAs = pool
				tlsConf.InsecureSkipVerify = false
			} else {
				logger.Logf(logger.WarnLevel, "reva-store: no valid PEM certificates found in %q", rootCACert)
			}
		}
	}
	return tlsConf
}
