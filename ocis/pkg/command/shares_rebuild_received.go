package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/mitchellh/mapstructure"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"
	"github.com/owncloud/reva/v2/pkg/storage/utils/metadata"
	"github.com/owncloud/reva/v2/pkg/utils"
	"github.com/urfave/cli/v2"

	"github.com/owncloud/ocis/v2/ocis-pkg/autoaccept"
	"github.com/owncloud/ocis/v2/ocis-pkg/config"
	"github.com/owncloud/ocis/v2/ocis-pkg/config/configlog"
	"github.com/owncloud/ocis/v2/ocis-pkg/config/parser"
	mregistry "github.com/owncloud/ocis/v2/ocis-pkg/registry"
	"github.com/owncloud/ocis/v2/ocis-pkg/service/grpc"
	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
	"github.com/owncloud/ocis/v2/ocis/pkg/shares/rebuild"
	settingssvc "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/settings/v0"
	sharingparser "github.com/owncloud/ocis/v2/services/sharing/pkg/config/parser"
)

func rebuildReceivedCmd(cfg *config.Config) *cli.Command {
	return &cli.Command{
		Name:  "rebuild-received",
		Usage: `Rebuild the received.json of one user from the space share files`,
		Description: `The command writes each user share of the user again through the gateway.
The auto-accept setting of the user selects the state. The setting is the user
value of auto-accept-shares, or --auto-accept-default when the user has no value.
When the auto-accept is on, the command accepts the share. The server computes
the mount point with the same rule as the share auto-accept. When the auto-accept
is off, the command writes the share as pending.
Renamed mount points, declined shares and hidden shares are lost.
The plan counts the group shares of the current groups of the user. Without
--accept-group-shares, they stay pending for the user. The group and the other
members are never touched.

Modes:
  reset    received.json is stuck in processing, or the file is broken: the blob
           is missing (the download returns 404), or the content is empty or
           is not valid JSON. Another read error, for example a timeout, stops
           the run with exit code 3, because the file can be healthy. The
           command overwrites the file with an empty document, then writes all
           user shares.
  missing  received.json is healthy. The command writes only the user shares that
           are not in the file. Use it to continue a stopped run.

Exit codes: 0 done, 2 a guard failed, 3 the plan failed, 4 a write failed after
the reset, 5 the reset failed. A share that the server refuses does not stop
the run. The run writes the other shares, and ends with exit code 4. After exit
code 4, remove the cause, then run the command again with --mode missing. After exit code 5, run the command again with --mode reset.`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:     "user-id",
				Usage:    "the opaque ID of the user",
				Required: true,
			},
			&cli.StringFlag{
				Name:  "mode",
				Value: string(rebuild.ModeMissing),
				Usage: "'reset' for a stuck received.json, 'missing' for a healthy one",
			},
			&cli.BoolFlag{
				Name:  "dry-run",
				Value: true,
				Usage: "only print the plan. Set --dry-run=false to write",
			},
			&cli.BoolFlag{
				Name:  "accept-group-shares",
				Value: false,
				Usage: "also accept the group shares of the current groups of the user. The auto-accept accepted a group share only for the members at share creation time. The command refuses this option when the auto-accept is off for the user",
			},
			&cli.BoolFlag{
				Name:     "auto-accept-default",
				Usage:    "the instance default of the share auto-accept. Use the value of FRONTEND_AUTO_ACCEPT_SHARES of the frontend service. The command uses it when the user has no value for the setting auto-accept-shares",
				EnvVars:  []string{"FRONTEND_AUTO_ACCEPT_SHARES"},
				Required: true,
				// There is no default. The help must not show "false".
				DefaultText: "none",
			},
			&cli.DurationFlag{
				Name:  "min-age",
				Value: 24 * time.Hour,
				Usage: "in reset mode, refuse a node that changed less than this time ago. A running upload has the same state",
			},
			&cli.BoolFlag{
				Name:    "verbose",
				Aliases: []string{"v"},
				Usage:   "print a line for each space share file before the read. The last line then names a file whose read hangs",
			},
			&cli.StringFlag{
				Name:     serviceAccountIDFlag,
				Usage:    "ID of the service account. The frontend uses the same account for the auto-accept",
				EnvVars:  []string{"OCIS_SERVICE_ACCOUNT_ID"},
				Required: true,
			},
			&cli.StringFlag{
				Name:     serviceAccountSecretFlag,
				Usage:    "secret of the service account",
				EnvVars:  []string{"OCIS_SERVICE_ACCOUNT_SECRET"},
				Required: true,
			},
		},
		Before: func(c *cli.Context) error {
			if err := parser.ParseConfig(cfg, true); err != nil {
				return configlog.ReturnError(err)
			}
			cfg.Sharing.Commons = cfg.Commons
			return configlog.ReturnError(sharingparser.ParseConfig(cfg.Sharing))
		},
		Action: func(c *cli.Context) error {
			return rebuildReceived(c, cfg)
		},
	}
}

func rebuildReceived(c *cli.Context, cfg *config.Config) error {
	if cfg.Sharing.UserSharingDriver != jsoncs3Driver {
		return cli.Exit("rebuild-received is only implemented for the jsoncs3 share manager", rebuild.ExitPlan)
	}
	rcfg := rebuild.Config{
		UserID: c.String("user-id"),
		Mode:   rebuild.Mode(c.String("mode")),
		DryRun: c.Bool("dry-run"),
		MinAge: c.Duration("min-age"),

		AcceptGroupShares: c.Bool("accept-group-shares"),
		AutoAcceptDefault: c.Bool("auto-accept-default"),
		Verbose:           c.Bool("verbose"),
	}

	deps, err := rebuildReceivedDeps(c.Context, cfg, c.String(serviceAccountIDFlag), c.String(serviceAccountSecretFlag))
	if err != nil {
		return cli.Exit(err.Error(), rebuild.ExitPlan)
	}

	res, err := rebuild.Run(deps.ctx, rcfg, deps.Deps)
	if line, jerr := json.Marshal(res); jerr == nil {
		fmt.Println(string(line))
	}
	if err != nil {
		var e *rebuild.Error
		if errors.As(err, &e) {
			return cli.Exit(e.Error(), e.Code)
		}
		return cli.Exit(err.Error(), rebuild.ExitWrite)
	}
	return nil
}

type rebuildDeps struct {
	rebuild.Deps
	ctx context.Context
}

// rebuildReceivedDeps connects to the metadata storage of the share manager,
// the gateway and the settings service.
func rebuildReceivedDeps(ctx context.Context, cfg *config.Config, serviceAccountID, serviceAccountSecret string) (*rebuildDeps, error) {
	// Initialize the registry to make the service lookup work.
	_ = mregistry.GetRegistry()

	conf := struct {
		ProviderAddr      string `mapstructure:"provider_addr"`
		ServiceUserID     string `mapstructure:"service_user_id"`
		ServiceUserIdp    string `mapstructure:"service_user_idp"`
		MachineAuthAPIKey string `mapstructure:"machine_auth_apikey"`
	}{}
	if err := mapstructure.Decode(revaShareConfig(cfg.Sharing)[jsoncs3Driver], &conf); err != nil {
		return nil, fmt.Errorf("decode the jsoncs3 configuration: %w", err)
	}
	storage, err := metadata.NewCS3Storage(conf.ProviderAddr, conf.ProviderAddr, conf.ServiceUserID, conf.ServiceUserIdp, conf.MachineAuthAPIKey)
	if err != nil {
		return nil, fmt.Errorf("create the metadata storage: %w", err)
	}
	// Do not call storage.Init. Init creates the space when the provider
	// does not have it, also in a dry run. A wrong provider address then
	// gives a new empty space and an empty plan. The root of the metadata
	// space has the space ID as space ID and as opaque ID.
	cs3, ok := storage.(*metadata.CS3)
	if !ok {
		return nil, fmt.Errorf("the metadata storage is %T, not *metadata.CS3", storage)
	}
	cs3.SpaceRoot = &provider.ResourceId{SpaceId: jsoncs3MetadataSpace, OpaqueId: jsoncs3MetadataSpace}
	if _, err := storage.Stat(ctx, "/"); err != nil {
		return nil, fmt.Errorf("open the metadata space %s at %s: %w. Check SHARING_USER_JSONCS3_PROVIDER_ADDR", jsoncs3MetadataSpace, conf.ProviderAddr, err)
	}

	revaOpts := append(cfg.Sharing.Reva.GetRevaOptions(), pool.WithRegistry(mregistry.GetRegistry()))
	gatewaySelector, err := pool.GatewaySelector(cfg.Sharing.Reva.Address, revaOpts...)
	if err != nil {
		return nil, fmt.Errorf("create the gateway selector: %w", err)
	}
	gwc, err := gatewaySelector.Next()
	if err != nil {
		return nil, fmt.Errorf("get a gateway client: %w", err)
	}
	serviceCtx, err := utils.GetServiceUserContextWithContext(ctx, gwc, serviceAccountID, serviceAccountSecret)
	if err != nil {
		return nil, fmt.Errorf("authenticate the service account: %w", err)
	}

	tlsCfg := cfg.Commons.GRPCClientTLS
	if tlsCfg == nil {
		tlsCfg = &shared.GRPCClientTLS{}
	}
	grpcClient, err := grpc.NewClient(grpc.GetClientOptions(tlsCfg)...)
	if err != nil {
		return nil, fmt.Errorf("create the grpc client: %w", err)
	}
	valueService := settingssvc.NewValueService("com.owncloud.api.settings", grpcClient)

	return &rebuildDeps{
		ctx: serviceCtx,
		Deps: rebuild.Deps{
			Storage: storage,
			Gateway: gwc,
			UserSetting: func(ctx context.Context, uid *userpb.UserId) (bool, bool, error) {
				return autoaccept.UserSetting(ctx, valueService, uid)
			},
			Out: os.Stderr,
			Now: time.Now,
		},
	}, nil
}
