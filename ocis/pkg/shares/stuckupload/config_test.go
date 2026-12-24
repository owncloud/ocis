package stuckupload

import (
	"testing"

	ssdefaults "github.com/owncloud/ocis/v2/services/storage-system/pkg/config/defaults"
	"github.com/test-go/testify/require"
)

func TestCheckConfigRejectsOtherRoot(t *testing.T) {
	cfg := ssdefaults.DefaultConfig()
	cfg.Drivers.OCIS.Root = "/var/lib/ocis/storage/metadata"

	_, err := CheckConfig(cfg, "/tmp/other/storage/metadata")

	require.Error(t, err)
}

func TestCheckConfigWarnsForMemoryStore(t *testing.T) {
	cfg := ssdefaults.DefaultConfig()
	cfg.Drivers.OCIS.Root = "/var/lib/ocis/storage/metadata/"
	cfg.FileMetadataCache.Store = "memory"

	warning, err := CheckConfig(cfg, "/var/lib/ocis/storage/metadata")

	require.NoError(t, err)
	require.NotEmpty(t, warning)
	require.NotNil(t, NewBackend(cfg, "/var/lib/ocis/storage/metadata"))
}

func TestCheckConfigSharedStoreHasNoWarning(t *testing.T) {
	cfg := ssdefaults.DefaultConfig()
	cfg.Drivers.OCIS.Root = "/var/lib/ocis/storage/metadata"
	cfg.FileMetadataCache.Store = "noop"

	warning, err := CheckConfig(cfg, "/var/lib/ocis/storage/metadata")

	require.NoError(t, err)
	require.Empty(t, warning)
}
