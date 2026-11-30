package runtime

import (
	"context"

	"github.com/owncloud/ocis/v2/ocis-pkg/config"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/ocis-pkg/tracing"
	"github.com/owncloud/ocis/v2/ocis/pkg/runtime/service"
)

// Runtime represents an oCIS runtime environment.
type Runtime struct {
	c *config.Config
}

// New creates a new oCIS + micro runtime
func New(cfg *config.Config) Runtime {
	return Runtime{
		c: cfg,
	}
}

// Start rpc runtime
func (r *Runtime) Start(ctx context.Context) error {
	// The services run in this process. Fix the default tracer provider, so
	// that no service replaces it when it starts.
	tcfg := tracing.Config{}
	if r.c.Tracing != nil {
		tcfg = tracing.Config{
			Enabled:   r.c.Tracing.Enabled,
			Type:      r.c.Tracing.Type,
			Endpoint:  r.c.Tracing.Endpoint,
			Collector: r.c.Tracing.Collector,
		}
	}
	if err := tracing.InitProcessDefault(tcfg); err != nil {
		l := log.NewLogger()
		l.Error().Err(err).Msg("cannot start the default tracer provider")
	}
	return service.Start(ctx, service.WithConfig(r.c))
}
