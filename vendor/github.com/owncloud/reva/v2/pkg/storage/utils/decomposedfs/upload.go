// Copyright 2018-2021 CERN
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// In applying this license, CERN does not waive the privileges and immunities
// granted to it by virtue of its status as an Intergovernmental Organization
// or submit itself to any jurisdiction.

package decomposedfs

import (
	"context"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata/prefixes"
	"github.com/pkg/errors"
	"github.com/rogpeppe/go-internal/lockedfile"

	"github.com/owncloud/reva/v2/pkg/appctx"
	ctxpkg "github.com/owncloud/reva/v2/pkg/ctx"
	"github.com/owncloud/reva/v2/pkg/errtypes"
	"github.com/owncloud/reva/v2/pkg/storage"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/node"
	"github.com/owncloud/reva/v2/pkg/storagespace"
	"github.com/owncloud/reva/v2/pkg/utils"
)

// MarkProcessing toggles a processing flag on the resource.
func (fs *Decomposedfs) MarkProcessing(ctx context.Context, ref *provider.Reference, processing bool, sessionID string) error {
	n, err := fs.lu.NodeFromResource(ctx, ref)
	if err != nil {
		return err
	}
	if !n.Exists {
		return errtypes.NotFound(ref.String())
	}

	// Early lock, so MarkProcessing is atomic.
	f, err := lockedfile.OpenFile(fs.lu.MetadataBackend().LockfilePath(n.InternalPath()), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			appctx.GetLogger(ctx).Error().Err(cerr).Str("nodeid", n.ID).Msg("could not close mark-processing lock")
		}
	}()

	// Evict the node's in-process xattr cache, and read past the shared one, so
	// IsProcessing reads from disk while we hold the lock.
	n.ResetXattrsCache()
	ctx = metadata.ContextWithLockedNode(ctx, n.InternalPath())

	if !processing {
		if !n.IsProcessing(ctx) {
			return nil
		}
		id, _ := n.ProcessingID(ctx)
		if id != sessionID {
			return nil // owned by a different session, do not clear
		}
		return n.RemoveXattr(ctx, prefixes.StatusPrefix, false)
	}

	return n.SetXattrsWithContext(ctx, node.Attributes{
		prefixes.StatusPrefix: []byte(node.ProcessingStatus + sessionID),
	}, false) // acquireLock=false, because outer lock already held
}

// CommitUpload writes the staged bytes from source to the resource at ref.
// sessionID is used to identify the correct blob slot prepared before postprocessing.
// Caller owns source.Body and must close it after CommitUpload returns.
func (fs *Decomposedfs) CommitUpload(ctx context.Context, ref *provider.Reference, sessionID string, source storage.UploadSource) error {
	if source.Body == nil {
		return errtypes.BadRequest("Decomposedfs: source body is nil")
	}
	if sessionID == "" {
		return errtypes.BadRequest("Decomposedfs: sessionID is empty")
	}

	n, err := fs.lu.NodeFromResource(ctx, ref)
	if err != nil {
		appctx.GetLogger(ctx).Error().Err(err).Msg("CommitUpload: unexpected NodeFromResource failure")
		return errtypes.InternalError("CommitUpload: node lookup failed unexpectedly")
	}
	if !n.Exists {
		return errtypes.NotFound(ref.String())
	}

	// A rollback while a later upload owned the node dropped this session's revision,
	// e.g. an aborted upload that is restarted afterwards. Nothing references the blob
	// any more, so writing it would only leak storage.
	// Under the lock and read afresh: a concurrent rollback may move the revision that
	// references the blob onto the node. The check is repeated once the blob is
	// written, as the reference can go meanwhile, see clearProcessing.
	var referenced bool
	if err := fs.withNodeLock(ctx, n, func(ctx context.Context) (err error) {
		referenced, err = fs.blobReferenced(ctx, n, sessionID)
		return err
	}); err != nil {
		return err
	} else if !referenced {
		return errtypes.Aborted("Decomposedfs: upload was superseded and rolled back")
	}

	blobNode := node.New(n.SpaceID, n.ID, "", "", source.Length, sessionID,
		provider.ResourceType_RESOURCE_TYPE_FILE, nil, fs.lu)

	if err := fs.tp.WriteBlobFromReader(blobNode, source.Body, source.Length); err != nil {
		if derr := fs.tp.DeleteBlob(blobNode); derr != nil {
			appctx.GetLogger(ctx).Error().Err(derr).Str("nodeid", n.ID).Str("blobid", sessionID).Msg("could not clean up orphaned blob after failed write")
		}
		return errors.Wrap(err, "Decomposedfs: failed to write blob")
	}

	// The blob is written, so nothing may stay marked as processing for it: not the
	// node, and not a revision a later upload captured it in. In one locked step, so
	// an overwrite cannot capture the mark after it is cleared from revisions.
	if err := fs.clearProcessing(ctx, n, sessionID, blobNode); err != nil {
		if _, superseded := err.(errtypes.IsAborted); superseded {
			return err
		}
		return errors.Wrap(err, "Decomposedfs: could not clear processing mark")
	}

	// on the node, not the session: the session is deleted when the upload finishes
	if !source.ScanDate.IsZero() {
		if err := n.SetScanData(ctx, source.ScanResult, source.ScanDate); err != nil {
			appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Msg("could not set scan results")
		}
	}

	now := time.Now()
	if p, err := n.Parent(ctx); err != nil {
		appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Msg("could not read parent for etag propagation")
	} else {
		_ = p.SetTMTime(ctx, &now)
		if err := fs.tp.Propagate(ctx, p, 0); err != nil {
			appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Msg("could not propagate etag change")
		}
	}

	return nil
}

// PrepareUpload finalizes node metadata after bytes are received, before postprocessing,
// and marks the node as processing for sessionID. CommitUpload is called after
// postprocessing completes.
func (fs *Decomposedfs) PrepareUpload(ctx context.Context, ref *provider.Reference, sessionID string, info storage.UploadInfo) (*storage.PrepareUploadResult, error) {
	ctx, span := tracer.Start(ctx, "PrepareUpload")
	defer span.End()

	n, err := fs.lu.NodeFromResource(ctx, ref)
	if err != nil {
		appctx.GetLogger(ctx).Error().Err(err).Msg("PrepareUpload: unexpected NodeFromResource failure")
		return nil, errtypes.InternalError("PrepareUpload: node lookup failed unexpectedly")
	}
	// A new file nobody has created yet: PrepareUpload creates it, under the id the
	// ref already carries.
	create := !n.Exists && !info.NodeExisted && info.ParentID != "" && info.Name != ""
	if !n.Exists && !create {
		return nil, errtypes.NotFound(ref.String())
	}
	if create {
		if err := fs.checkNewFileParent(ctx, n.SpaceID, info); err != nil {
			return nil, err
		}
		n.ParentID = info.ParentID
		n.Name = info.Name
	}

	committed := false
	// Only a node this upload created is purged, and one it is creating only once the
	// name is its own: Purge removes the name link by name.
	purge := !info.NodeExisted && !create
	// This upload created the node, so a failure must not leave it behind as an
	// empty file. Purge, not trash: it never had content, and Purge needs no
	// Delete permission. Registered before the lock is taken, so it runs once the
	// lock is released. Purge leaves the lock file alone: InitNewNode's unlock
	// removes it, a plain lockedfile's does not.
	defer func() {
		if committed || !purge {
			return
		}
		if err := n.Purge(ctx); err != nil {
			appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Msg("could not purge new node after failed prepare")
		}
	}()

	n.SpaceRoot, err = node.ReadNode(ctx, fs.lu, n.SpaceID, n.SpaceID, false, nil, false)
	if err != nil {
		return nil, err
	}

	if create {
		// A node still to be created holds no lock, so any lock id is a mismatch, the
		// answer CheckLock would give, here without creating the node first.
		if lockID, _ := ctxpkg.ContextGetLockID(ctx); lockID != "" {
			return nil, errtypes.Aborted("not locked")
		}
	} else if err := n.CheckLock(ctx); err != nil {
		return nil, err
	}

	// scope to space owner GID for posix deployments; no-op with NullMapper
	if spaceGID, ok := ctx.Value(CtxKeySpaceGID).(uint32); ok {
		unscope, err := fs.um.ScopeUserByIds(-1, int(spaceGID))
		if err != nil {
			return nil, errors.Wrap(err, "failed to scope user")
		}
		if unscope != nil {
			defer func() { _ = unscope() }()
		}
	}

	var (
		f      *lockedfile.File
		unlock func() error
	)
	if create {
		// InitNewNode refuses a name already taken, checks the quota, and on failure
		// removes what it made and releases its lock. Its lock is the one PrepareUpload
		// would take, so it is kept rather than taken again.
		unlock, err = fs.tp.InitNewNode(ctx, n, uint64(info.Size))
		if err != nil {
			return nil, err
		}
		purge = true
	} else {
		f, err = lockedfile.OpenFile(fs.lu.MetadataBackend().LockfilePath(n.InternalPath()), os.O_RDWR|os.O_CREATE, 0600)
		if err != nil {
			return nil, err
		}
		unlock = func() error { return f.Close() }
	}
	// decide on the stored attributes, not on what a reader may have cached
	// meanwhile, nor on what the node read before the lock was taken
	n.ResetXattrsCache()
	ctx = metadata.ContextWithLockedNode(ctx, n.InternalPath())
	targetPath := n.InternalPath()
	defer func() {
		if err := unlock(); err != nil {
			appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Msg("could not close lock")
		}
	}()

	var (
		sizeDiff       int64
		revisionSeq    int64
		versionCreated bool
		versionPath    string
		oldAttrs       node.Attributes
		oldMtime       time.Time
	)

	defer func() {
		if committed {
			return
		}
		if versionCreated {
			if err := os.Remove(versionPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				appctx.GetLogger(ctx).Error().Err(err).Str("versionpath", versionPath).Msg("could not remove version file during rollback")
			}
			if err := fs.lu.MetadataBackend().Purge(ctx, versionPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				appctx.GetLogger(ctx).Error().Err(err).Str("versionpath", versionPath).Msg("could not purge version metadata during rollback")
			}
		}
		if info.NodeExisted && oldAttrs != nil {
			// mtime goes in the same batch: we still hold the metadata lock and
			// SetMTime would deadlock trying to retake it
			if err := fs.lu.TimeManager().OverrideMtime(ctx, n, &oldAttrs, oldMtime); err != nil {
				appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Msg("could not restore node mtime during rollback")
			}
			if err := n.SetXattrsWithContext(ctx, oldAttrs, false); err != nil {
				appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Msg("could not restore node xattrs during rollback")
			}
			// Restoring only rewrites the old keys, so the mark this upload added would
			// stay, and with the session discarded nothing else would ever remove it.
			if _, ok := oldAttrs[prefixes.StatusPrefix]; !ok {
				if err := n.RemoveXattr(ctx, prefixes.StatusPrefix, false); err != nil {
					appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Msg("could not remove processing mark during rollback")
				}
			}
		}
	}()

	var (
		old         *node.Node
		overwrite   bool
		oldBlobsize int64
	)
	if info.NodeExisted {
		old, err = node.ReadNode(ctx, fs.lu, n.SpaceID, n.ID, false, nil, false)
		if err != nil {
			return nil, errors.Wrap(err, "PrepareUpload: failed to read existing node")
		}
		overwrite = old.BlobID != ""
		oldBlobsize = old.Blobsize
	}

	// also for new files: the coordinator's check fails open without GetQuota
	// permission, and CheckQuota guards disk space too. InitNewNode has checked a
	// node it created.
	if !create {
		if _, err := node.CheckQuota(ctx, n.SpaceRoot, overwrite, uint64(oldBlobsize), uint64(info.Size)); err != nil {
			return nil, err
		}
	}

	if info.NodeExisted {
		oldMtime, err = old.GetMTime(ctx)
		if err != nil {
			return nil, err
		}
		oldEtag, err := node.CalculateEtag(old.ID, oldMtime)
		if err != nil {
			return nil, err
		}

		if info.IfMatch != "" && info.IfMatch != oldEtag {
			return nil, errtypes.Aborted("etag mismatch")
		}
		if info.IfNoneMatch != "" {
			if info.IfNoneMatch == "*" {
				return nil, errtypes.Aborted("etag mismatch, resource exists")
			}
			for _, tag := range strings.Split(info.IfNoneMatch, ",") {
				if tag == oldEtag {
					return nil, errtypes.Aborted("etag mismatch")
				}
			}
		}
		if !info.IfUnmodifiedSince.IsZero() && oldMtime.After(info.IfUnmodifiedSince) {
			return nil, errtypes.Aborted("if-unmodified-since mismatch")
		}

		// capture full node xattrs for rollback before any write
		oldAttrs, err = fs.lu.MetadataBackend().All(ctx, targetPath)
		if err != nil {
			return nil, err
		}

		// also without versioning: a failed upload must restore what it replaced. The
		// revision is dropped once the node settles, see dropRevisions.
		versionPath = fs.lu.InternalPath(n.SpaceID, n.ID+node.RevisionIDDelimiter+oldMtime.UTC().Format(time.RFC3339Nano))
		revFile, err := os.OpenFile(versionPath, os.O_CREATE|os.O_EXCL, 0600)
		switch {
		case err == nil:
			revFile.Close()
		case !errors.Is(err, os.ErrExist):
			return nil, err
		case fs.canReclaimRevision(ctx, n, oldAttrs, versionPath):
			// the same, written content twice under one name: keep one blob
			blobID, _, err := fs.lu.ReadBlobIDAndSizeAttr(ctx, versionPath, nil)
			if err != nil {
				return nil, err
			}
			// a restore that failed to remove its revision leaves one sharing the node's blob
			if blobID != old.BlobID {
				if err := fs.tp.DeleteBlob(&node.Node{BlobID: blobID, SpaceID: n.SpaceID}); err != nil {
					return nil, err
				}
			}
			f2, err := os.Create(versionPath)
			if err != nil {
				return nil, err
			}
			f2.Close()
		default:
			// The existing revision may be the only reference to its blob, or
			// the content differs, so keep both.
			if versionPath, err = fs.createRevisionAfter(n, oldMtime); err != nil {
				return nil, err
			}
		}
		// from here a failure must remove it again
		versionCreated = true
		// The copy below only adds keys, so metadata left at this path, by a
		// reclaimed revision or a failed purge, would survive it.
		if err := fs.lu.MetadataBackend().Purge(ctx, versionPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}

		if err := fs.lu.CopyMetadataWithSourceLock(ctx, targetPath, versionPath, func(attributeName string, value []byte) ([]byte, bool) {
			if attributeName == prefixes.StatusPrefix {
				// a version still in postprocessing stays marked, so restoring it
				// keeps it hidden until its upload finishes
				return value, node.OwnProcessingMark([]byte(old.BlobID), value) != nil
			}
			return value, strings.HasPrefix(attributeName, prefixes.ChecksumPrefix) ||
				attributeName == prefixes.TypeAttr ||
				attributeName == prefixes.BlobIDAttr ||
				attributeName == prefixes.BlobsizeAttr ||
				attributeName == prefixes.MTimeAttr
		}, f, true); err != nil {
			return nil, err
		}
		if revisionSeq, err = n.NextRevisionSeq(ctx); err != nil {
			return nil, err
		}
		revAttrs := map[string][]byte{prefixes.RevisionSeqAttr: []byte(strconv.FormatInt(revisionSeq, 10))}
		if fs.o.DisableVersioning {
			revAttrs[prefixes.TransientRevisionAttr] = []byte("1")
		}
		if err := fs.lu.MetadataBackend().SetMultiple(ctx, versionPath, revAttrs, true); err != nil {
			return nil, err
		}
		if err := os.Chtimes(versionPath, oldMtime, oldMtime); err != nil {
			return nil, errtypes.InternalError(fmt.Sprintf("failed to set mtime on version node: %s", err))
		}

		sizeDiff = info.Size - old.Blobsize
	} else {
		// InitNewNode has cached a node it created
		if c, ok := fs.lu.(node.IDCacher); ok && !create {
			if err := c.CacheID(ctx, n.SpaceID, n.ID, filepath.Join(n.ParentPath(), n.Name)); err != nil {
				appctx.GetLogger(ctx).Error().Err(err).Msg("failed to cache id")
			}
		}
		sizeDiff = info.Size
	}

	attrs := node.Attributes{}
	attrs.SetString(prefixes.IDAttr, n.ID)
	attrs.SetInt64(prefixes.TypeAttr, int64(provider.ResourceType_RESOURCE_TYPE_FILE))
	attrs.SetString(prefixes.ParentidAttr, n.ParentID)
	attrs.SetString(prefixes.NameAttr, n.Name)
	attrs.SetString(prefixes.BlobIDAttr, sessionID)
	attrs.SetInt64(prefixes.BlobsizeAttr, info.Size)
	attrs[prefixes.ChecksumPrefix+"sha1"] = info.Checksums.SHA1
	attrs[prefixes.ChecksumPrefix+"md5"] = info.Checksums.MD5
	attrs[prefixes.ChecksumPrefix+"adler32"] = info.Checksums.Adler32
	// in the same batch, so marking the node costs no write of its own
	attrs.SetString(prefixes.StatusPrefix, node.ProcessingStatus+sessionID)
	if versionCreated {
		attrs.SetInt64(prefixes.RevisionSeqAttr, revisionSeq)
	}

	mtime := time.Now()
	if !info.MTime.IsZero() {
		mtime = info.MTime
	}
	if err := fs.lu.TimeManager().OverrideMtime(ctx, n, &attrs, mtime); err != nil {
		return nil, errors.Wrap(err, "failed to set mtime")
	}

	if err := n.SetXattrsWithContext(ctx, attrs, false); err != nil {
		return nil, errors.Wrap(err, "could not write metadata")
	}

	if err := fs.tp.Propagate(ctx, n, sizeDiff); err != nil {
		return nil, errors.Wrap(err, "could not propagate size change")
	}
	committed = true

	result := &storage.PrepareUploadResult{VersionCreated: versionCreated && !fs.o.DisableVersioning, SizeDiff: sizeDiff}
	if !info.NodeExisted {
		// Read off the disk, not through ListGrants: an uploader who cannot see the
		// space root still needs the manager of a project space reported.
		result.SpaceOwner = n.SpaceOwnerOrManager(ctx)
	}
	return result, nil
}

// checkNewFileParent re-checks, for a file PrepareUpload is about to create, what
// TouchFile checked: the parent still exists, and the user may still upload into it.
// Either may have changed while the bytes were in flight.
func (fs *Decomposedfs) checkNewFileParent(ctx context.Context, spaceID string, info storage.UploadInfo) error {
	parentID := &provider.ResourceId{SpaceId: spaceID, OpaqueId: info.ParentID}
	parent, err := fs.lu.NodeFromID(ctx, parentID)
	if err != nil {
		return errtypes.InternalError(err.Error())
	}
	f, _ := storagespace.FormatReference(&provider.Reference{ResourceId: parentID, Path: info.Name})
	if !parent.Exists {
		return errtypes.NotFound(f)
	}

	rp, err := fs.p.AssemblePermissions(ctx, parent)
	switch {
	case err != nil:
		return err
	case !rp.InitiateFileUpload:
		if rp.Stat {
			return errtypes.PermissionDenied(f)
		}
		return errtypes.NotFound(f)
	}
	return nil
}

// RollbackUpload reverts the node state written by PrepareUpload after a failed or aborted
// postprocessing run. It restores the previous revision (or purges the node if versioning is
// disabled and no prior version exists) and reverts the optimistic size propagation.
func (fs *Decomposedfs) RollbackUpload(ctx context.Context, ref *provider.Reference, sessionID string, info storage.RollbackInfo) error {
	n, err := fs.lu.NodeFromResource(ctx, ref)
	if err != nil {
		// The node metadata is unreadable, so the upload can never finish and its
		// quota would stay consumed forever.
		return fs.rollbackOrphaned(ctx, ref, sessionID, info, err)
	}
	if !n.Exists {
		return nil // nothing was written yet
	}
	n.SpaceRoot, err = node.ReadNode(ctx, fs.lu, n.SpaceID, n.SpaceID, false, nil, false)
	if err != nil {
		return err
	}

	// Locked as MarkProcessing and PrepareUpload are, so a concurrent upload, commit or
	// rollback cannot change the owner between the check and the revert.
	f, err := lockedfile.OpenFile(fs.lu.MetadataBackend().LockfilePath(n.InternalPath()), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			appctx.GetLogger(ctx).Error().Err(cerr).Str("nodeid", n.ID).Msg("could not close rollback lock")
		}
	}()
	n.ResetXattrsCache()
	ctx = metadata.ContextWithLockedNode(ctx, n.InternalPath())

	curProcessingID, err := n.ProcessingID(ctx)
	if err != nil && !metadata.IsAttrUnset(err) {
		return fmt.Errorf("RollbackUpload: could not read processing ID: %w", err)
	}
	if curProcessingID != sessionID {
		// The node is not this upload's: it was committed, already rolled back, or a
		// later upload overwrote it. In the last case the later upload captured this
		// session's BlobID in a revision. The blob will not be written, so drop that
		// revision, otherwise rolling back the later upload restores a missing blob.
		// The size stays: the later upload's diff was computed against this one, and
		// its rollback reverts by what it actually restores.
		return n.RemoveProcessingRevisions(ctx, sessionID)
	}

	return fs.revertOwnedLocked(ctx, n, sessionID, info.NodeExisted)
}

// revertOwnedLocked reverts the node sessionID owns to the version before it, or
// purges it if the upload created it. The caller must hold the node's metadata lock.
func (fs *Decomposedfs) revertOwnedLocked(ctx context.Context, n *node.Node, sessionID string, nodeExisted bool) error {
	_, before, err := fs.lu.ReadBlobIDAndSizeAttr(ctx, n.InternalPath(), nil)
	if err != nil {
		return fmt.Errorf("RollbackUpload: could not read blob size: %w", err)
	}
	var after int64
	if nodeExisted {
		// skipping a leftover capture of this session's own blob, see below
		if after, err = n.RevertCurrentRevisionLocked(ctx, sessionID); err != nil {
			return err
		}
	} else {
		// the upload created this node, so undo it. Purge, not trash: the file never
		// became visible, and Purge needs no Delete permission
		if err := n.Purge(ctx); err != nil {
			return fmt.Errorf("RollbackUpload: could not purge node: %w", err)
		}
	}

	// By what the node lost, not the session's SizeDiff: a dropped revision of an
	// earlier upload may have been skipped.
	fs.revertPropagation(ctx, n, before-after)
	if !nodeExisted {
		return nil
	}

	// A revision still marked for this session is left only when removing a
	// restored revision failed. Its blob will not be written.
	if err := n.RemoveProcessingRevisions(ctx, sessionID); err != nil {
		appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Msg("RollbackUpload: could not remove leftover revisions")
	}
	n.ResetXattrsCache()
	if !n.IsProcessing(ctx) {
		fs.dropRevisions(ctx, n)
	}
	return nil
}

// revertStale reverts what an upload whose session is gone left behind, for the
// RevertRevision event "ocis storage-users uploads delete-stale-nodes" sends for
// every metadata file marked processing without a session. A node is reverted like
// a failed upload. A revision, addressed as <node id>.REV.<time>, is dropped with the
// node's other revisions still marked for that upload: its blob will never be written.
func (fs *Decomposedfs) revertStale(ctx context.Context, id *provider.ResourceId) error {
	nodeID, revision, isRevision := strings.Cut(id.GetOpaqueId(), node.RevisionIDDelimiter)
	n, err := fs.lu.NodeFromID(ctx, &provider.ResourceId{StorageId: id.GetStorageId(), SpaceId: id.GetSpaceId(), OpaqueId: nodeID})
	if err != nil {
		return err
	}
	if !n.Exists {
		return nil
	}
	if n.SpaceRoot, err = node.ReadNode(ctx, fs.lu, n.SpaceID, n.SpaceID, false, nil, false); err != nil {
		return err
	}
	return fs.withNodeLock(ctx, n, func(ctx context.Context) error {
		var (
			status []byte
			err    error
		)
		if isRevision {
			status, err = fs.lu.MetadataBackend().Get(ctx, n.InternalPath()+node.RevisionIDDelimiter+revision, prefixes.StatusPrefix)
		} else {
			status, err = n.Xattr(ctx, prefixes.StatusPrefix)
		}
		switch {
		case metadata.IsAttrUnset(err), errors.Is(err, os.ErrNotExist):
			return nil // no longer stale
		case err != nil:
			return err
		}
		sessionID, ok := strings.CutPrefix(string(status), node.ProcessingStatus)
		if !ok || sessionID == "" {
			return nil
		}
		// The command found the upload's session gone, but it only sends the node: by
		// now a new upload may own it.
		if _, err := os.Stat(filepath.Join(fs.o.UploadDirectory, sessionID+".info")); !errors.Is(err, os.ErrNotExist) {
			return err // nil if the session exists
		}
		if isRevision {
			return n.RemoveProcessingRevisions(ctx, sessionID)
		}
		return fs.revertOwnedLocked(ctx, n, sessionID, true)
	})
}

func (fs *Decomposedfs) revertPropagation(ctx context.Context, n *node.Node, sizeDiff int64) {
	if sizeDiff == 0 {
		return
	}
	if err := fs.tp.Propagate(ctx, n, -sizeDiff); err != nil {
		appctx.GetLogger(ctx).Error().Err(err).Msg("RollbackUpload: could not revert propagate")
	}
}

// withNodeLock runs f holding the node's metadata lock. f gets a context that reads
// the node's attributes, and those of its revisions, from disk and not from the
// cache, see metadata.ContextWithLockedNode.
func (fs *Decomposedfs) withNodeLock(ctx context.Context, n *node.Node, f func(ctx context.Context) error) error {
	lock, err := lockedfile.OpenFile(fs.lu.MetadataBackend().LockfilePath(n.InternalPath()), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := lock.Close(); cerr != nil {
			appctx.GetLogger(ctx).Error().Err(cerr).Str("nodeid", n.ID).Msg("could not close node lock")
		}
	}()
	n.ResetXattrsCache()
	return f(metadata.ContextWithLockedNode(ctx, n.InternalPath()))
}

// clearProcessing clears the processing marks for sessionID's written blob, or
// deletes the blob if nothing references it any more: with versioning disabled a
// later upload's commit drops the revision of one still processing.
func (fs *Decomposedfs) clearProcessing(ctx context.Context, n *node.Node, sessionID string, blob *node.Node) error {
	return fs.withNodeLock(ctx, n, func(ctx context.Context) error {
		referenced, err := fs.blobReferenced(ctx, n, sessionID)
		if err != nil {
			return err
		}
		if !referenced {
			if err := fs.tp.DeleteBlob(blob); err != nil {
				appctx.GetLogger(ctx).Error().Err(err).Str("nodeid", n.ID).Str("blobid", sessionID).Msg("could not delete blob of superseded upload")
			}
			return errtypes.Aborted("Decomposedfs: upload was superseded and rolled back")
		}
		return fs.clearProcessingLocked(ctx, n, sessionID)
	})
}

func (fs *Decomposedfs) clearProcessingLocked(ctx context.Context, n *node.Node, sessionID string) error {
	// revisions first: if that fails, the node stays processing and the commit is
	// retried, rather than the new content going live on a failed commit
	if err := n.ClearRevisionsProcessing(ctx, sessionID); err != nil {
		return err
	}
	n.ResetXattrsCache()
	id, err := n.ProcessingID(ctx)
	if err != nil && !metadata.IsAttrUnset(err) {
		return err
	}
	if id != sessionID {
		return nil
	}
	if err := n.RemoveXattr(ctx, prefixes.StatusPrefix, false); err != nil {
		return err
	}
	fs.dropRevisions(ctx, n)
	return nil
}

// dropRevisions removes, with versioning disabled, the revisions kept while uploads
// were processing, once the node settled, and deletes the written blobs they held.
// Revisions from before versioning was disabled stay.
// A pending upload whose revision goes was superseded and is refused at commit. It
// is cleanup, so failures are logged. The caller must hold the node's metadata lock.
func (fs *Decomposedfs) dropRevisions(ctx context.Context, n *node.Node) {
	if !fs.o.DisableVersioning {
		return
	}
	log := appctx.GetLogger(ctx).With().Str("nodeid", n.ID).Logger()
	cur, err := n.Xattr(ctx, prefixes.BlobIDAttr)
	if err != nil {
		log.Error().Err(err).Msg("could not read blob id, keeping revisions")
		return
	}
	revisions, err := n.Revisions(ctx)
	if err != nil {
		log.Error().Err(err).Msg("could not list revisions")
		return
	}
	for _, rev := range revisions {
		attrs, err := fs.lu.MetadataBackend().All(ctx, rev)
		if err != nil {
			log.Error().Err(err).Str("revision", rev).Msg("could not read revision")
			continue
		}
		if _, transient := attrs[prefixes.TransientRevisionAttr]; !transient {
			continue
		}
		// the revision first, so none is left pointing at a deleted blob
		if err := n.RemoveRevision(ctx, rev); err != nil {
			log.Error().Err(err).Str("revision", rev).Msg("could not remove revision")
			continue
		}
		blobID := string(attrs[prefixes.BlobIDAttr])
		if blobID == "" || blobID == string(cur) || strings.HasPrefix(string(attrs[prefixes.StatusPrefix]), node.ProcessingStatus) {
			continue // no blob, the node's own, or never written
		}
		// another revision, e.g. one a revert failed to remove, may still reference it
		if others, err := n.RevisionsWithBlobID(ctx, blobID, false); err != nil || len(others) > 0 {
			if err != nil {
				log.Error().Err(err).Str("blobid", blobID).Msg("could not check other revisions, keeping blob")
			}
			continue
		}
		if err := fs.tp.DeleteBlob(&node.Node{BlobID: blobID, SpaceID: n.SpaceID}); err != nil {
			log.Error().Err(err).Str("blobid", blobID).Msg("could not delete blob of dropped revision")
		}
	}
}

// blobReferenced reports whether the node or one of its revisions references blobID.
func (fs *Decomposedfs) blobReferenced(ctx context.Context, n *node.Node, blobID string) (bool, error) {
	cur, err := n.Xattr(ctx, prefixes.BlobIDAttr)
	if err != nil {
		return false, fmt.Errorf("CommitUpload: could not read blob ID: %w", err)
	}
	if string(cur) == blobID {
		return true, nil
	}
	revisions, err := n.RevisionsWithBlobID(ctx, blobID, false)
	if err != nil {
		return false, fmt.Errorf("CommitUpload: could not read revisions: %w", err)
	}
	return len(revisions) > 0, nil
}

// node metadata corrupt, use session ids to release quota
func (fs *Decomposedfs) rollbackOrphaned(ctx context.Context, ref *provider.Reference, sessionID string, info storage.RollbackInfo, lookupErr error) error {
	if info.NodeID == "" || info.ParentID == "" {
		return fmt.Errorf("RollbackUpload: node lookup failed: %w", lookupErr)
	}
	spaceID := ref.GetResourceId().GetSpaceId()
	if spaceID == "" {
		return fmt.Errorf("RollbackUpload: node lookup failed: %w", lookupErr)
	}
	appctx.GetLogger(ctx).Info().Err(lookupErr).Str("sessionid", sessionID).Str("nodeid", info.NodeID).
		Msg("node unreadable, rolling back orphaned upload")
	n := node.New(spaceID, info.NodeID, info.ParentID, info.Filename, info.Size, sessionID,
		provider.ResourceType_RESOURCE_TYPE_FILE, nil, fs.lu)
	spaceRoot, err := node.ReadNode(ctx, fs.lu, spaceID, spaceID, false, nil, false)
	if err != nil {
		return fmt.Errorf("RollbackUpload: space root lookup failed: %w", err)
	}
	n.SpaceRoot = spaceRoot
	if info.SizeDiff != 0 {
		// return error so caller keeps session for retry
		if err := fs.tp.Propagate(ctx, n, -info.SizeDiff); err != nil {
			return fmt.Errorf("RollbackUpload: could not revert propagate: %w", err)
		}
	}
	nodePath := n.InternalPath()
	if err := utils.RemoveItem(nodePath); err != nil && !errors.Is(err, iofs.ErrNotExist) {
		appctx.GetLogger(ctx).Error().Err(err).Str("nodepath", nodePath).Msg("RollbackUpload: removing orphaned node failed")
	}
	if err := fs.lu.MetadataBackend().Purge(ctx, nodePath); err != nil && !errors.Is(err, iofs.ErrNotExist) {
		appctx.GetLogger(ctx).Error().Err(err).Str("nodepath", nodePath).Msg("RollbackUpload: purging orphaned node metadata failed")
	}
	// parent holds a child entry pointing to the now-removed node
	childEntry := filepath.Join(n.ParentPath(), n.Name)
	if err := os.Remove(childEntry); err != nil && !errors.Is(err, iofs.ErrNotExist) {
		appctx.GetLogger(ctx).Error().Err(err).Str("path", childEntry).Msg("RollbackUpload: removing orphaned child entry failed")
	}
	return nil
}

// canReclaimRevision reports whether the existing revision at versionPath can give
// up its blob for the version about to be captured: both are written, neither is
// still processing, and their checksums match.
func (fs *Decomposedfs) canReclaimRevision(ctx context.Context, n *node.Node, nodeAttrs node.Attributes, versionPath string) bool {
	if strings.HasPrefix(string(nodeAttrs[prefixes.StatusPrefix]), node.ProcessingStatus) {
		return false
	}
	// without versioning the reclaimed slot becomes transient, which would drop a kept version
	if fs.o.DisableVersioning {
		if _, err := fs.lu.MetadataBackend().Get(ctx, versionPath, prefixes.TransientRevisionAttr); err != nil {
			return false
		}
	}
	status, err := fs.lu.MetadataBackend().Get(ctx, versionPath, prefixes.StatusPrefix)
	if err != nil && !metadata.IsAttrUnset(err) {
		return false
	}
	if strings.HasPrefix(string(status), node.ProcessingStatus) {
		return false
	}
	// the blob it would delete must be referenced by this revision only
	blobID, err := fs.lu.MetadataBackend().Get(ctx, versionPath, prefixes.BlobIDAttr)
	if err != nil || len(blobID) == 0 || string(blobID) == string(nodeAttrs[prefixes.BlobIDAttr]) {
		return false
	}
	if others, err := n.RevisionsWithBlobID(ctx, string(blobID), false); err != nil || len(others) != 1 {
		return false
	}
	return validateChecksums(ctx, fs.lu, n, versionPath) == nil
}

// createRevisionAfter creates a revision of n named a little after mtime, for when the
// name mtime gives is taken. The name only orders revisions without a capture number.
func (fs *Decomposedfs) createRevisionAfter(n *node.Node, mtime time.Time) (string, error) {
	for i := 1; i <= 1000; i++ {
		path := fs.lu.InternalPath(n.SpaceID, n.ID+node.RevisionIDDelimiter+mtime.Add(time.Duration(i)).UTC().Format(time.RFC3339Nano))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			return path, f.Close()
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", errtypes.InternalError("could not find a free revision name")
}

func validateChecksums(ctx context.Context, lu node.PathLookup, n *node.Node, versionPath string) error {
	for _, t := range []string{"md5", "sha1", "adler32"} {
		key := prefixes.ChecksumPrefix + t
		checksum, err := n.Xattr(ctx, key)
		if err != nil {
			return err
		}
		revisionChecksum, err := lu.MetadataBackend().Get(ctx, versionPath, key)
		if err != nil {
			return err
		}
		if string(checksum) == "" || string(revisionChecksum) == "" {
			return errors.New("checksum not found")
		}
		if string(checksum) != string(revisionChecksum) {
			return errors.New("checksum mismatch")
		}
	}
	return nil
}

// IsOrphaned reports whether the referenced resource exists but its metadata is unreadable.
func (fs *Decomposedfs) IsOrphaned(ctx context.Context, ref *provider.Reference) bool {
	_, err := fs.lu.NodeFromResource(ctx, ref)
	return err != nil
}

// clearStaleProcessing reports whether the processing mark n was read with is stale,
// and clears a stale mark. CommitUpload writes the blob before it clears the mark,
// so a mark whose blob is written was left behind, and a mark that is gone from disk
// was read from an outdated cache entry. Any other mark is kept: a mark without a
// session id, like the one TouchFile sets, a mark whose blob is not written, and a
// mark whose blob cannot be read right now. An upload that ended without writing its
// blob is reverted by the stale nodes command, not by a read.
func (fs *Decomposedfs) clearStaleProcessing(ctx context.Context, n *node.Node) bool {
	log := appctx.GetLogger(ctx).With().Str("nodeid", n.ID).Logger()

	// Without the lock first: an upload in progress, the usual reason for a mark, has
	// no blob yet, and is refused without waiting for the lock it may hold.
	sessionID, err := n.ProcessingID(ctx)
	if err != nil || sessionID == "" {
		return false
	}
	var checked *checkedBlob
	if sessionID == n.BlobID {
		checked = &checkedBlob{id: n.BlobID, size: n.Blobsize, written: fs.blobWritten(n.SpaceID, n.ID, n.BlobID, n.Blobsize)}
		if !checked.written {
			log.Debug().Str("sessionid", sessionID).Msg("refusing to read a node whose upload has not written its blob")
			return false
		}
	}

	stale := false
	err = fs.withNodeLock(ctx, n, func(ctx context.Context) error {
		sessionID, err := n.ProcessingID(ctx)
		switch {
		case metadata.IsAttrUnset(err):
			stale = true // cleared meanwhile; reading it under the lock refreshed the cache
			return nil
		case err != nil:
			return err
		case sessionID == "":
			return nil // a mark without an upload, e.g. set by TouchFile
		}
		blobID, size, err := fs.lu.ReadBlobIDAndSizeAttr(ctx, n.InternalPath(), nil)
		if err != nil {
			return err
		}
		if blobID != sessionID {
			return nil // the node does not hold this upload's blob
		}
		// A blob does not change once written, so a check of the same blob without the
		// lock still holds.
		written := checked != nil && checked.id == blobID && checked.size == size && checked.written
		if !written {
			written = fs.blobWritten(n.SpaceID, n.ID, blobID, size)
		}
		if !written {
			return nil // not written, or not readable right now
		}
		if err := fs.clearProcessingLocked(ctx, n, sessionID); err != nil {
			return err
		}
		log.Warn().Str("sessionid", sessionID).Msg("cleared the processing mark of an upload whose blob is written")
		stale = true
		return nil
	})
	if err != nil {
		log.Error().Err(err).Msg("could not check the processing mark")
		return false
	}
	return stale
}

// checkedBlob is the outcome of a blobWritten check made without the node lock.
type checkedBlob struct {
	id      string
	size    int64
	written bool
}

// blobWritten reports whether the blob is known to be written: only a blob that can
// be opened counts, any error, also a transient one, does not. The s3ng blobstore
// refuses to open a blob of another size. The ocis blobstore writes a blob to a
// temporary file and renames it into place, so a blob it can open is complete.
func (fs *Decomposedfs) blobWritten(spaceID, nodeID, blobID string, size int64) bool {
	if blobID == "" {
		return false
	}
	r, err := fs.tp.ReadBlob(node.New(spaceID, nodeID, "", "", size, blobID, provider.ResourceType_RESOURCE_TYPE_FILE, nil, fs.lu))
	if err != nil {
		return false
	}
	_ = r.Close()
	return true
}
