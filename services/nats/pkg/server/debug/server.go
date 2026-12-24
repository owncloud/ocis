package debug

import (
	"net/http"
	"strconv"

	"github.com/nats-io/nats.go"

	"github.com/owncloud/ocis/v2/ocis-pkg/checks"
	"github.com/owncloud/ocis/v2/ocis-pkg/handlers"
	"github.com/owncloud/ocis/v2/ocis-pkg/service/debug"
	"github.com/owncloud/ocis/v2/ocis-pkg/version"
)

// Server initializes the debug service and server.
func Server(opts ...Option) (*http.Server, error) {
	options := newOptions(opts...)

	// The check must authenticate when the nats server requires authentication.
	var natsOpts []nats.Option
	if options.Config.Nats.AuthUsername != "" {
		natsOpts = append(natsOpts, nats.UserInfo(options.Config.Nats.AuthUsername, options.Config.Nats.AuthPassword))
	}

	// For nats readiness and liveness checks are identical
	// the nats server will neither be healthy nor ready when it can not reach the nats server/cluster
	checkHandler := handlers.NewCheckHandler(
		handlers.NewCheckHandlerConfiguration().
			WithLogger(options.Logger).
			WithCheck("nats reachability", checks.NewNatsCheck(options.Config.Nats.Host+":"+strconv.Itoa(options.Config.Nats.Port), natsOpts...)),
	)

	return debug.NewService(
		debug.Logger(options.Logger),
		debug.Name(options.Config.Service.Name),
		debug.Version(version.GetString()),
		debug.Address(options.Config.Debug.Addr),
		debug.Token(options.Config.Debug.Token),
		debug.Pprof(options.Config.Debug.Pprof),
		debug.Zpages(options.Config.Debug.Zpages),
		debug.Health(checkHandler),
		debug.Ready(checkHandler),
	), nil
}
