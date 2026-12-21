package command

import (
	"context"
	"fmt"
	"net/http"
	"os/signal"
	"time"

	"github.com/owncloud/reva/v2/pkg/events"
	"github.com/owncloud/reva/v2/pkg/events/stream"
	"github.com/urfave/cli/v2"

	"github.com/owncloud/ocis/v2/ocis-pkg/config/configlog"
	"github.com/owncloud/ocis/v2/ocis-pkg/config/defaults"
	"github.com/owncloud/ocis/v2/ocis-pkg/generators"
	"github.com/owncloud/ocis/v2/ocis-pkg/runner"
	"github.com/owncloud/ocis/v2/ocis-pkg/version"
	"github.com/owncloud/ocis/v2/services/telemetry/pkg/config"
	"github.com/owncloud/ocis/v2/services/telemetry/pkg/config/parser"
	"github.com/owncloud/ocis/v2/services/telemetry/pkg/logging"
	svc "github.com/owncloud/ocis/v2/services/telemetry/pkg/service"
)

// Server is the entrypoint for the server command.
func Server(cfg *config.Config) *cli.Command {
	return &cli.Command{
		Name:     "server",
		Usage:    fmt.Sprintf("start the %s service without runtime (unsupervised mode)", cfg.Service.Name),
		Category: "server",
		Before: func(c *cli.Context) error {
			return configlog.ReturnFatal(parser.ParseConfig(cfg))
		},
		Action: func(c *cli.Context) error {
			var cancel context.CancelFunc
			if cfg.Context == nil {
				cfg.Context, cancel = signal.NotifyContext(context.Background(), runner.StopSignals...)
				defer cancel()
			}
			ctx := cfg.Context

			logger := logging.Configure(cfg.Service.Name, cfg.Log)

			connName := generators.GenerateConnectionName(cfg.Service.Name, generators.NTypeBus)
			client, err := stream.NatsFromConfig(connName, false, stream.NatsConfig(cfg.Events))
			if err != nil {
				return err
			}
			// queue group consumer: events are counted, never stored
			evts, err := events.ConsumeAll(client, cfg.Service.Name)
			if err != nil {
				return err
			}

			instanceID, err := svc.ResolveInstanceID(cfg.Telemetry.InstanceID, defaults.BaseDataPath())
			if err != nil {
				return fmt.Errorf("could not get the instance id: %w", err)
			}

			s := &svc.Service{
				Log:        logger,
				Client:     &http.Client{Timeout: 30 * time.Second},
				Endpoint:   cfg.Telemetry.Endpoint,
				Interval:   cfg.Telemetry.Interval,
				InstanceID: instanceID,
				Version:    version.GetString(),
				Edition:    cfg.Telemetry.Edition,
			}

			logger.Warn().Msgf("starting service %s", cfg.Service.Name)
			s.Run(ctx, evts)
			logger.Warn().Msgf("service %s stopped", cfg.Service.Name)
			return nil
		},
	}
}
