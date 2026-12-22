package command

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/test-go/testify/require"

	ssdefaults "github.com/owncloud/ocis/v2/services/storage-system/pkg/config/defaults"
)

func TestDiskNodeReaderRejectsAnotherRoot(t *testing.T) {
	cfg := ssdefaults.DefaultConfig()
	cfg.Drivers.OCIS.Root = "/var/lib/ocis/storage/metadata"

	_, err := diskNodeReader(cfg, "/tmp/other")

	require.Error(t, err)
}

func TestDiskNodeReaderReadsBelowTheMetadataRoot(t *testing.T) {
	base := t.TempDir()
	cfg := ssdefaults.DefaultConfig()
	cfg.Drivers.OCIS.Root = filepath.Join(base, "storage", "metadata")

	read, err := diskNodeReader(cfg, base)
	require.NoError(t, err)
	require.NotNil(t, read)

	// The node does not exist, so the read fails. The path is in the error.
	_, err = read(context.Background(), "0a63252d-8154-4673-baf1-bf2e827f4294")
	require.Error(t, err)
	require.Contains(t, err.Error(), cfg.Drivers.OCIS.Root)
}
