package event

import (
	"github.com/owncloud/ocis/v2/ocis-pkg/generators"
	"github.com/owncloud/ocis/v2/services/storage-users/pkg/config"
	"github.com/owncloud/ocis/v2/reva/pkg/events/stream"
	"go-micro.dev/v4/events"
)

// NewStream prepares the requested nats stream and returns it.
func NewStream(cfg *config.Config) (events.Stream, error) {
	connName := generators.GenerateConnectionName(cfg.Service.Name, generators.NTypeBus)
	return stream.NatsFromConfig(connName, false, cfg.Events.NatsConfig())
}
