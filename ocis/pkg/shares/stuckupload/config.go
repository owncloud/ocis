package stuckupload

import (
	"fmt"
	"path/filepath"

	ssconfig "github.com/owncloud/ocis/v2/services/storage-system/pkg/config"
	"github.com/owncloud/reva/v2/pkg/storage/cache"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata"
)

// CheckConfig checks that metadataRoot is the root of the
// storage-system service. The cache key of a node is its path relative to the
// root, so a backend with another root writes cache entries that the service
// never reads. The warning is not empty when the service cache is local to
// each pod. A dry run and a real run do the same check.
func CheckConfig(cfg *ssconfig.Config, metadataRoot string) (string, error) {
	root := filepath.Clean(metadataRoot)
	if serviceRoot := filepath.Clean(cfg.Drivers.OCIS.Root); serviceRoot != root {
		return "", fmt.Errorf("the metadata root %s is not the storage-system root %s (STORAGE_SYSTEM_OCIS_ROOT)", root, serviceRoot)
	}
	if c := cfg.FileMetadataCache; c.Store == "memory" {
		return fmt.Sprintf("the storage-system cache store is 'memory'. Each storagesystem pod keeps its own cache. "+
			"The pods can serve the old node metadata for up to %s. Restart the storagesystem pods to apply the change at once.", c.TTL), nil
	}
	return "", nil
}

// NewBackend returns a metadata backend with the root and the cache
// settings of the storage-system service. Call CheckConfig first.
func NewBackend(cfg *ssconfig.Config, metadataRoot string) metadata.Backend {
	c := cfg.FileMetadataCache
	return metadata.NewMessagePackBackend(filepath.Clean(metadataRoot), cache.Config{
		Store:              c.Store,
		Nodes:              c.Nodes,
		Database:           c.Database,
		TTL:                c.TTL,
		DisablePersistence: c.DisablePersistence,
		AuthUsername:       c.AuthUsername,
		AuthPassword:       c.AuthPassword,
		CredsFile:          c.CredsFile,
		Creds:              c.Creds,
		EnableTLS:          c.EnableTLS,
		TLSInsecure:        c.TLSInsecure,
		TLSRootCACert:      c.TLSRootCACertificate,
	})
}
