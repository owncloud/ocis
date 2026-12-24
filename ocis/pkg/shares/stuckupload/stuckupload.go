// Package stuckupload repairs the nodes of the jsoncs3 share manager space
// whose upload stopped before the blob was written. It works on the
// decomposedfs of the storage-system service. That service has only the
// ocis driver, so the blobs are always on the local disk of the service.
package stuckupload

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

	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/lookup"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata/prefixes"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/node"
	"github.com/rogpeppe/go-internal/lockedfile"
	"github.com/shamaton/msgpack/v2"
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

// ExitStillStuck is the exit code of move-stuck-upload-blobs when at least
// one node is still stuck after the run. A script can then select the next
// step, for example ocis shares rebuild-received.
const ExitStillStuck = 2

const (
	// metadataSpace is the space ID of the jsoncs3 share manager space.
	metadataSpace = "jsoncs3-share-manager-metadata"
	// mpkExtension is the extension of the node metadata files.
	mpkExtension = ".mpk"
)

// SpacePath returns the path of the share manager space below the root of
// the metadata decomposedfs.
func SpacePath(metadataRoot string) string {
	return filepath.Join(metadataRoot, "spaces", lookup.Pathify(metadataSpace, 1, 2))
}

// Exit returns the exit code and the message of move-stuck-upload-blobs for
// the outcome counts:
//   - 1 when the command failed for a node,
//   - ExitStillStuck when the command cannot repair a node: the upload file
//     is missing or does not match the node, or the node is too young,
//   - 0 when each node is repaired, would be repaired in a dry run, or was
//     changed by another upload. The message is then empty.
//
// The message has one line for each cause.
func Exit(counts map[string]int) (int, string) {
	stuck := counts[outcomeUploadNotFound] + counts[outcomeSizeMismatch] + counts[outcomeChecksumMismatch] + counts[outcomeTooYoung]
	if n := counts[outcomeError]; n > 0 {
		return 1, fmt.Sprintf("%d nodes failed, %d nodes are still stuck", n, stuck)
	}
	if stuck == 0 {
		return 0, ""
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
	return ExitStillStuck, strings.Join(lines, "\n")
}

// Options configures Restore.
type Options struct {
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

// Result is the result for one node with a missing blob, or with
// a stale processing marker.
type Result struct {
	BlobID   string `json:"blobId"`
	NodePath string `json:"nodePath"`
	Outcome  string `json:"outcome"`
	Detail   string `json:"detail,omitempty"`
}

// Restore finds the nodes in the share manager space whose blob
// is missing. For each node, it moves the upload file uploads/<blob id> to the
// blob path and removes the processing marker of the node.
//
// The blob ID of such a node equals the ID of the upload session: the upload
// wrote the node, and stopped before it wrote the blob.
//
// It also finds the nodes whose blob exists, but that still have the marker
// processing:<blob id>. An earlier run gives this state when it moved the
// blob, but could not remove the marker. For each node, it removes the marker.
func Restore(ctx context.Context, o Options) ([]Result, error) {
	spaceRoot := SpacePath(o.MetadataRoot)
	uploadsRoot := filepath.Join(o.MetadataRoot, "uploads")

	results := []Result{}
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
			results = append(results, Result{NodePath: nodePath, Outcome: outcomeError, Detail: err.Error()})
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
		results = append(results, restoreBlob(ctx, o, nodePath, blobPath, filepath.Join(uploadsRoot, blobID), blobID))
		return nil
	})
	return results, err
}

func restoreBlob(ctx context.Context, o Options, nodePath, blobPath, binPath, blobID string) Result {
	result := func(outcome, detail string) Result {
		return Result{BlobID: blobID, NodePath: nodePath, Outcome: outcome, Detail: detail}
	}

	attrs, err := readNodeAttributes(nodePath)
	if err != nil {
		return result(outcomeError, err.Error())
	}
	if outcome, detail := checkContent(ctx, o, attrs, blobID, binPath); outcome != "" {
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
	if outcome, detail := checkContent(ctx, o, attrs, blobID, binPath); outcome != "" {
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
func clearStaleMarker(ctx context.Context, o Options, nodePath, blobPath, binPath, blobID string) Result {
	result := func(outcome, detail string) Result {
		return Result{BlobID: blobID, NodePath: nodePath, Outcome: outcome, Detail: detail}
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
		return checkContent(ctx, o, attrs, blobID, blobPath)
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

// checkContent returns an outcome when the file at contentPath does not
// match the node. contentPath is the upload file, or the blob for a stale
// marker.
func checkContent(ctx context.Context, o Options, attrs map[string][]byte, blobID, contentPath string) (string, string) {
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

// Node is the state of a node of the share manager space on the disk.
type Node struct {
	// Name is the name of the node, for example received.json.
	Name string
	// BlobID is the blob ID of the node.
	BlobID string
	// Status is the value of the nodestatus attribute, for example
	// processing:<blob id>. It is empty when the node has no status.
	Status string
	// BlobExists tells if the blob of the node exists.
	BlobExists bool
	// UploadExists tells if the upload file uploads/<blob id> exists.
	UploadExists bool
}

// ReadNode reads the node with the ID nodeID in the share manager space
// from the disk. It does not read the cache, and it changes nothing.
func ReadNode(metadataRoot, nodeID string) (Node, error) {
	if !safeID(nodeID) {
		return Node{}, fmt.Errorf("the node ID %q is not valid", nodeID)
	}
	spaceRoot := SpacePath(metadataRoot)
	attrs, err := readNodeAttributes(filepath.Join(spaceRoot, "nodes", lookup.Pathify(nodeID, 4, 2)))
	if err != nil {
		return Node{}, err
	}
	n := Node{
		Name:   string(attrs[prefixes.NameAttr]),
		BlobID: string(attrs[prefixes.BlobIDAttr]),
		Status: string(attrs[prefixes.StatusPrefix]),
	}
	if !safeID(n.BlobID) {
		return n, nil
	}
	if n.BlobExists, err = pathExists(filepath.Join(spaceRoot, "blobs", lookup.Pathify(n.BlobID, 4, 2))); err != nil {
		return Node{}, fmt.Errorf("check the blob %s: %w", n.BlobID, err)
	}
	if n.UploadExists, err = pathExists(filepath.Join(metadataRoot, "uploads", n.BlobID)); err != nil {
		return Node{}, fmt.Errorf("check the upload %s: %w", n.BlobID, err)
	}
	return n, nil
}

// safeID tells if id can be a part of a path. A node ID and a blob ID are
// UUIDs.
func safeID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\`) && !strings.Contains(id, "..")
}

// pathExists counts only ErrNotExist as missing. It returns any other error.
func pathExists(p string) (bool, error) {
	_, err := os.Stat(p)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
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
