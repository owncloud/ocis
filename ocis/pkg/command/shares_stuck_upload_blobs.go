package command

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	ssconfig "github.com/owncloud/ocis/v2/services/storage-system/pkg/config"
	"github.com/owncloud/reva/v2/pkg/storage/cache"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/lookup"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata/prefixes"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/node"
	"github.com/rogpeppe/go-internal/lockedfile"
	"github.com/shamaton/msgpack/v2"
	"github.com/urfave/cli/v2"
)

// outcomes of the restore of one stuck upload
const (
	outcomeRestored         = "restored"
	outcomeWouldRestore     = "would-restore"
	outcomeMarkerCleared    = "marker-cleared"
	outcomeWouldClearMarker = "would-clear-marker"
	outcomeUploadNotFound   = "upload-not-found"
	outcomeTooYoung         = "too-young"
	outcomeOtherUpload      = "other-upload"
	outcomeSizeMismatch     = "size-mismatch"
	outcomeChecksumMismatch = "checksum-mismatch"
	outcomeError            = "error"
)

// exitStillStuck is the exit code of move-stuck-upload-blobs when at least
// one node is still stuck after the run. A script can then select the next
// step, for example ocis shares rebuild-received.
const exitStillStuck = 2

// stuckUploadExit returns the error that sets the exit code of
// move-stuck-upload-blobs for the outcome counts:
//   - 1 when the command failed for a node,
//   - exitStillStuck when the command cannot repair a node: the upload file
//     is missing or does not match the node, or the node is too young,
//   - nil when each node is repaired, would be repaired in a dry run, or was
//     changed by another upload.
func stuckUploadExit(counts map[string]int) error {
	stuck := counts[outcomeUploadNotFound] + counts[outcomeSizeMismatch] + counts[outcomeChecksumMismatch] + counts[outcomeTooYoung]
	if n := counts[outcomeError]; n > 0 {
		return cli.Exit(fmt.Sprintf("%d nodes failed, %d nodes are still stuck", n, stuck), 1)
	}
	if stuck == 0 {
		return nil
	}
	lines := []string{fmt.Sprintf("%d nodes are still stuck:", stuck)}
	if n := counts[outcomeUploadNotFound]; n > 0 {
		lines = append(lines, fmt.Sprintf("  - %d nodes have no upload file. For received.json, use ocis shares rebuild-received.", n))
	}
	if n := counts[outcomeSizeMismatch] + counts[outcomeChecksumMismatch]; n > 0 {
		lines = append(lines, fmt.Sprintf("  - %d nodes have an upload file that does not match the node.", n))
	}
	if n := counts[outcomeTooYoung]; n > 0 {
		lines = append(lines, fmt.Sprintf("  - %d nodes are younger than --min-age. Run the command again later.", n))
	}
	return cli.Exit(strings.Join(lines, "\n"), exitStillStuck)
}

// stuckUploadOptions configures restoreStuckUploadBlobs.
type stuckUploadOptions struct {
	// MetadataRoot is the root of the metadata decomposedfs, for example
	// /var/lib/ocis/storage/metadata. It must be the root of Backend.
	MetadataRoot string
	// Filename selects the nodes by their name, for example received.json.
	Filename string
	// MinAge protects a running upload. A node with a younger mtime is skipped.
	MinAge time.Duration
	// DryRun only reports what would change.
	DryRun bool
	// Backend writes the node metadata. It must use the cache settings of
	// the storage-system service, so that the service sees the change.
	Backend metadata.Backend
}

// stuckUploadResult is the result for one node with a missing blob, or with
// a stale processing marker.
type stuckUploadResult struct {
	BlobID   string `json:"blobId"`
	NodePath string `json:"nodePath"`
	Outcome  string `json:"outcome"`
	Detail   string `json:"detail,omitempty"`
}

// restoreStuckUploadBlobs finds the nodes in the share manager space whose blob
// is missing. For each node, it moves the upload file uploads/<blob id> to the
// blob path and removes the processing marker of the node.
//
// The blob ID of such a node equals the ID of the upload session: the upload
// wrote the node, and stopped before it wrote the blob.
//
// It also finds the nodes whose blob exists, but that still have the marker
// processing:<blob id>. An earlier run gives this state when it moved the
// blob, but could not remove the marker. For each node, it removes the marker.
func restoreStuckUploadBlobs(ctx context.Context, o stuckUploadOptions) ([]stuckUploadResult, error) {
	spaceRoot := filepath.Join(o.MetadataRoot, "spaces", lookup.Pathify(jsoncs3MetadataSpace, 1, 2))
	uploadsRoot := filepath.Join(o.MetadataRoot, "uploads")

	results := []stuckUploadResult{}
	err := filepath.WalkDir(filepath.Join(spaceRoot, "nodes"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(p) != mpkExtension {
			return nil
		}
		nodePath := strings.TrimSuffix(p, mpkExtension)
		attrs, err := readNodeAttributes(nodePath)
		if err != nil {
			results = append(results, stuckUploadResult{NodePath: nodePath, Outcome: outcomeError, Detail: err.Error()})
			return nil
		}
		if string(attrs[prefixes.NameAttr]) != o.Filename {
			return nil
		}
		blobID := string(attrs[prefixes.BlobIDAttr])
		if blobID == "" {
			return nil
		}
		blobPath := filepath.Join(spaceRoot, "blobs", lookup.Pathify(blobID, 4, 2))
		if _, err := os.Stat(blobPath); err == nil {
			if string(attrs[prefixes.StatusPrefix]) == node.ProcessingStatus+blobID {
				results = append(results, clearStaleMarker(ctx, o, nodePath, blobPath, filepath.Join(uploadsRoot, blobID), blobID))
			}
			return nil
		}
		results = append(results, restoreStuckUploadBlob(ctx, o, nodePath, blobPath, filepath.Join(uploadsRoot, blobID), blobID))
		return nil
	})
	return results, err
}

func restoreStuckUploadBlob(ctx context.Context, o stuckUploadOptions, nodePath, blobPath, binPath, blobID string) stuckUploadResult {
	result := func(outcome, detail string) stuckUploadResult {
		return stuckUploadResult{BlobID: blobID, NodePath: nodePath, Outcome: outcome, Detail: detail}
	}

	attrs, err := readNodeAttributes(nodePath)
	if err != nil {
		return result(outcomeError, err.Error())
	}
	if outcome, detail := checkStuckUpload(ctx, o, attrs, blobID, binPath); outcome != "" {
		return result(outcome, detail)
	}
	if o.DryRun {
		return result(outcomeWouldRestore, "")
	}

	// An upload of the node takes the same lock. Check the node again under the lock.
	lock, err := lockedfile.OpenFile(o.Backend.LockfilePath(nodePath), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return result(outcomeError, "lock the node: "+err.Error())
	}
	// Do not remove the lock file, to prevent stale NFS file handles.
	defer lock.Close()

	attrs, err = readNodeAttributes(nodePath)
	if err != nil {
		return result(outcomeError, err.Error())
	}
	if string(attrs[prefixes.BlobIDAttr]) != blobID {
		return result(outcomeOtherUpload, "the blob ID changed")
	}
	if _, err := os.Stat(blobPath); err == nil {
		return result(outcomeOtherUpload, "the blob exists now")
	}
	if outcome, detail := checkStuckUpload(ctx, o, attrs, blobID, binPath); outcome != "" {
		return result(outcome, detail)
	}

	if err := os.MkdirAll(filepath.Dir(blobPath), 0o700); err != nil {
		return result(outcomeError, "create the blob directory: "+err.Error())
	}
	if err := os.Rename(binPath, blobPath); err != nil {
		return result(outcomeError, "move the upload file: "+err.Error())
	}

	if len(attrs[prefixes.StatusPrefix]) > 0 {
		// Remove the marker through the backend. The backend also updates the cache entry.
		if err := o.Backend.Remove(ctx, nodePath, prefixes.StatusPrefix, false); err != nil {
			return result(outcomeError, "the blob is restored, but the processing marker remains. Run the command again to remove the marker: "+err.Error())
		}
	}

	if err := os.Remove(binPath + ".info"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return result(outcomeRestored, "could not remove the upload info file: "+err.Error())
	}
	return result(outcomeRestored, "")
}

// clearStaleMarker removes the processing marker of a node whose blob exists.
// The marker must be processing:<blob id>, the node must be older than
// MinAge, and the blob must match the size and the checksums of the node.
// The function does not change the blob and the upload file.
func clearStaleMarker(ctx context.Context, o stuckUploadOptions, nodePath, blobPath, binPath, blobID string) stuckUploadResult {
	result := func(outcome, detail string) stuckUploadResult {
		return stuckUploadResult{BlobID: blobID, NodePath: nodePath, Outcome: outcome, Detail: detail}
	}
	check := func(attrs map[string][]byte) (string, string) {
		if string(attrs[prefixes.BlobIDAttr]) != blobID {
			return outcomeOtherUpload, "the blob ID changed"
		}
		if status := string(attrs[prefixes.StatusPrefix]); status != node.ProcessingStatus+blobID {
			return outcomeOtherUpload, "node status is " + status
		}
		if _, err := os.Stat(blobPath); err != nil {
			return outcomeOtherUpload, "the blob does not exist now"
		}
		return checkStuckUpload(ctx, o, attrs, blobID, blobPath)
	}

	attrs, err := readNodeAttributes(nodePath)
	if err != nil {
		return result(outcomeError, err.Error())
	}
	if outcome, detail := check(attrs); outcome != "" {
		return result(outcome, detail)
	}
	if o.DryRun {
		return result(outcomeWouldClearMarker, "")
	}

	// An upload of the node takes the same lock. Check the node again under the lock.
	lock, err := lockedfile.OpenFile(o.Backend.LockfilePath(nodePath), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return result(outcomeError, "lock the node: "+err.Error())
	}
	// Do not remove the lock file, to prevent stale NFS file handles.
	defer lock.Close()

	attrs, err = readNodeAttributes(nodePath)
	if err != nil {
		return result(outcomeError, err.Error())
	}
	if outcome, detail := check(attrs); outcome != "" {
		return result(outcome, detail)
	}

	// Remove the marker through the backend. The backend also updates the cache entry.
	if err := o.Backend.Remove(ctx, nodePath, prefixes.StatusPrefix, false); err != nil {
		return result(outcomeError, "remove the processing marker: "+err.Error())
	}

	// The info file stays when the earlier run stopped after the move.
	// Remove it only when the upload file is gone.
	if _, err := os.Stat(binPath); errors.Is(err, fs.ErrNotExist) {
		if err := os.Remove(binPath + ".info"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return result(outcomeMarkerCleared, "could not remove the upload info file: "+err.Error())
		}
	}
	return result(outcomeMarkerCleared, "")
}

// checkStuckUpload returns an outcome when the file at contentPath does not
// match the node. contentPath is the upload file, or the blob for a stale
// marker.
func checkStuckUpload(ctx context.Context, o stuckUploadOptions, attrs map[string][]byte, blobID, contentPath string) (string, string) {
	if status := string(attrs[prefixes.StatusPrefix]); status != "" && status != node.ProcessingStatus+blobID {
		return outcomeOtherUpload, "node status is " + status
	}

	mtime, err := time.Parse(time.RFC3339Nano, string(attrs[prefixes.MTimeAttr]))
	if err != nil {
		return outcomeError, "parse the node mtime: " + err.Error()
	}
	if age := time.Since(mtime); age < o.MinAge {
		return outcomeTooYoung, fmt.Sprintf("the node changed %s ago", age.Round(time.Second))
	}

	info, err := os.Stat(contentPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return outcomeUploadNotFound, ""
		}
		return outcomeError, err.Error()
	}

	size, err := strconv.ParseInt(string(attrs[prefixes.BlobsizeAttr]), 10, 64)
	if err != nil {
		return outcomeError, "parse the blob size: " + err.Error()
	}
	if info.Size() != size {
		return outcomeSizeMismatch, fmt.Sprintf("%s has %d bytes, node expects %d", filepath.Base(contentPath), info.Size(), size)
	}

	sha1h, md5h, adler32h, err := node.CalculateChecksums(ctx, contentPath)
	if err != nil {
		return outcomeError, "calculate the checksums: " + err.Error()
	}
	for name, sum := range map[string][]byte{"sha1": sha1h.Sum(nil), "md5": md5h.Sum(nil), "adler32": adler32h.Sum(nil)} {
		expected, ok := attrs[prefixes.ChecksumPrefix+name]
		if ok && !bytes.Equal(expected, sum) {
			return outcomeChecksumMismatch, name + " does not match"
		}
	}
	return "", ""
}

// readNodeAttributes reads the attributes of a node from its metadata file on disk.
// It does not read the cache, because the cache can be stale.
func readNodeAttributes(nodePath string) (map[string][]byte, error) {
	b, err := os.ReadFile(nodePath + mpkExtension)
	if err != nil {
		return nil, err
	}
	attrs := map[string][]byte{}
	if err := msgpack.Unmarshal(b, &attrs); err != nil {
		return nil, fmt.Errorf("decode %s: %w", nodePath+mpkExtension, err)
	}
	return attrs, nil
}

// checkStorageSystemConfig checks that metadataRoot is the root of the
// storage-system service. The cache key of a node is its path relative to the
// root, so a backend with another root writes cache entries that the service
// never reads. The warning is not empty when the service cache is local to
// each pod. A dry run and a real run do the same check.
func checkStorageSystemConfig(cfg *ssconfig.Config, metadataRoot string) (string, error) {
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

// storageSystemBackend returns a metadata backend with the root and the cache
// settings of the storage-system service. Call checkStorageSystemConfig first.
func storageSystemBackend(cfg *ssconfig.Config, metadataRoot string) metadata.Backend {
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
