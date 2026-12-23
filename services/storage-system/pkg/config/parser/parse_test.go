package parser

import (
	"testing"

	"github.com/owncloud/ocis/v2/services/storage-system/pkg/config/defaults"
	"github.com/stretchr/testify/require"
)

func unsetSecrets(t *testing.T) {
	for _, k := range []string{"OCIS_JWT_SECRET", "STORAGE_SYSTEM_JWT_SECRET", "OCIS_SYSTEM_USER_API_KEY", "OCIS_SYSTEM_USER_ID"} {
		t.Setenv(k, "")
	}
}

func TestParseConfigNeedsTheSystemUserKey(t *testing.T) {
	unsetSecrets(t)
	t.Setenv("OCIS_JWT_SECRET", "jwt")
	t.Setenv("OCIS_SYSTEM_USER_ID", "id")

	err := ParseConfig(defaults.DefaultConfig())

	require.Error(t, err)
}

func TestParseOfflineNeedsNoSecrets(t *testing.T) {
	unsetSecrets(t)
	t.Setenv("STORAGE_SYSTEM_OCIS_ROOT", "/var/lib/ocis/storage/metadata")
	cfg := defaults.DefaultConfig()

	err := ParseOffline(cfg)

	require.NoError(t, err)
	require.Equal(t, "/var/lib/ocis/storage/metadata", cfg.Drivers.OCIS.Root)
}
