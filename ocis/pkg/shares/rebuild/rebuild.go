// Package rebuild rebuilds the received.json of one user in the jsoncs3 share
// manager. It reads the user shares of the user from the space share files,
// and it writes each share again through the gateway. The auto-accept setting
// of the user selects the state. When the auto-accept is on, the package
// accepts the share, and the server computes the mount point with the same
// rule as the share auto-accept. When the auto-accept is off, the package
// writes the share as pending, as the share manager does for a new share.
//
// The package never writes the space share files. The only direct write is
// the conditional reset of received.json in ModeReset. All other writes go
// through the sharing service.
package rebuild

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/errtypes"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/node"
	"github.com/owncloud/reva/v2/pkg/storage/utils/metadata"
	"github.com/owncloud/reva/v2/pkg/storagespace"
	"github.com/owncloud/reva/v2/pkg/utils"

	"github.com/owncloud/ocis/v2/ocis/pkg/shares/stuckupload"
)

// UserSettingFunc reads the setting `auto-accept-shares` of the user. Set
// tells if the user has a value. See autoaccept.UserSetting.
type UserSettingFunc func(ctx context.Context, uid *userpb.UserId) (value bool, set bool, err error)

// Rebuilder rebuilds the received.json of one user for each call of Run.
type Rebuilder struct {
	// Storage is the metadata storage of the share manager space.
	Storage metadata.Storage
	// Gateway gets a context with the service account.
	Gateway gateway.GatewayAPIClient
	// UserSetting reads the auto-accept setting of the user.
	UserSetting UserSettingFunc
	// Out gets the plan and the progress. It never gets resource names.
	Out io.Writer
	// Now returns the current time.
	Now func() time.Time
	// ReadDiskNode reads a node of the share manager space from the disk of
	// the storage-system service. ModeReset needs it for a processing node.
	ReadDiskNode DiskNodeFunc
}

// DiskNodeFunc reads the node with the node ID from the disk. See
// stuckupload.ReadNode.
type DiskNodeFunc func(ctx context.Context, nodeID string) (stuckupload.Node, error)

// New returns a Rebuilder that writes the plan and the progress to stderr.
func New(storage metadata.Storage, gw gateway.GatewayAPIClient, userSetting UserSettingFunc) *Rebuilder {
	return &Rebuilder{
		Storage:     storage,
		Gateway:     gw,
		UserSetting: userSetting,
		Out:         os.Stderr,
		Now:         time.Now,
	}
}

// Run runs the procedure for one user. It returns the result also when it
// fails. The result then tells how far the run got.
func (r *Rebuilder) Run(ctx context.Context, cfg Config) (*Result, error) {
	res := &Result{Mode: cfg.Mode, DryRun: cfg.DryRun, AcceptGroupShares: cfg.AcceptGroupShares}
	if cfg.UserID == "" {
		return res, fail(ExitPlan, "the user id is empty")
	}
	if cfg.Mode != ModeReset && cfg.Mode != ModeMissing {
		return res, fail(ExitPlan, "unknown mode %q", cfg.Mode)
	}
	uid := &userpb.UserId{OpaqueId: cfg.UserID}
	file := receivedPath(cfg.UserID)

	// Steps 1 and 2: check the node.
	existing, diskNodeID, err := r.checkNode(ctx, cfg, file, res)
	if err != nil {
		return res, err
	}

	// Step 3: get the auto-accept setting of the user.
	aa, err := r.autoAccept(ctx, cfg, uid, res)
	if err != nil {
		return res, err
	}
	state := aa.state()

	// Steps 4 and 5: build and print the plan.
	plan, err := r.plan(ctx, cfg, uid, aa, existing, res)
	if err != nil {
		return res, err
	}
	if cfg.DryRun {
		return res, nil
	}

	// Step 6: reset.
	if cfg.Mode == ModeReset {
		if err := r.resetNode(ctx, file, diskNodeID, res); err != nil {
			return res, err
		}
	}

	// Step 7: write the state of each share.
	written, failed, denials, err := r.writeShares(ctx, uid, plan, state, res)
	if err != nil {
		return res, err
	}

	// Step 8: verify.
	if err := r.verify(ctx, uid, file, written, denials); err != nil {
		return res, err
	}
	if after, err := r.Storage.Stat(ctx, file); err == nil {
		res.EtagAfter = after.GetEtag()
	}
	if len(failed) > 0 {
		return res, fail(ExitWrite, "%d shares failed: %s. %d shares are written. Fix the cause, then run again with --mode missing", len(failed), strings.Join(failed, ", "), res.Accepted+res.Pending)
	}
	return res, nil
}

// checkNode reads the state of the node (step 1), and checks it for the
// mode. In ModeReset, it also checks the age of the node (step 2). In
// ModeMissing, it returns the IDs of the shares in received.json. For a
// processing node in ModeReset, it returns the node ID that the reset must
// check on the disk again.
func (r *Rebuilder) checkNode(ctx context.Context, cfg Config, file string, res *Result) (existing map[string]bool, diskNodeID string, err error) {
	existing, info, err := r.checkNodeState(ctx, cfg, file, res)
	if err != nil || cfg.Mode != ModeReset || !isProcessing(info) {
		return existing, "", err
	}
	diskNodeID = info.GetId().GetOpaqueId()
	if err := r.checkDisk(ctx, file, diskNodeID); err != nil {
		return nil, "", err
	}
	return existing, diskNodeID, nil
}

// checkDisk checks on the disk of the storage-system service that the
// processing node has no blob and no upload file. Through CS3, the download
// of a processing node fails also when its blob exists. A reset then loses
// the content, but move-stuck-upload-blobs keeps it.
func (r *Rebuilder) checkDisk(ctx context.Context, file, nodeID string) error {
	if r.ReadDiskNode == nil {
		return fail(ExitGuard, "%s is processing. Only the disk tells if its blob is missing. Run the command in a storagesystem pod with --basepath", file)
	}
	if nodeID == "" {
		return fail(ExitPlan, "%s has no node ID", file)
	}
	n, err := r.ReadDiskNode(ctx, nodeID)
	if err != nil {
		return fail(ExitPlan, "read the node %s of %s on the disk: %w", nodeID, file, err)
	}
	switch {
	case n.Name != path.Base(file):
		return fail(ExitGuard, "the node %s on the disk is %q, not %s. Check --basepath", nodeID, n.Name, path.Base(file))
	case n.BlobID == "" || n.Status != node.ProcessingStatus+n.BlobID:
		return fail(ExitGuard, "%s is not processing on the disk (status %q). The cache of the storage-system service can be old. Run the command again later", file, n.Status)
	case n.BlobExists:
		return fail(ExitGuard, "the blob %s of %s exists. Run ocis shares move-stuck-upload-blobs. It removes the processing marker and keeps the content", n.BlobID, file)
	case n.UploadExists:
		return fail(ExitGuard, "the upload file of %s exists (uploads/%s). Run ocis shares move-stuck-upload-blobs. It restores the blob from the upload file", file, n.BlobID)
	}
	fmt.Fprintf(r.Out, "the blob %s and its upload file are missing on the disk\n", n.BlobID)
	return nil
}

// checkNodeState reads the state of the node through CS3, and checks it for
// the mode. It also returns the result of the Stat.
func (r *Rebuilder) checkNodeState(ctx context.Context, cfg Config, file string, res *Result) (map[string]bool, *provider.ResourceInfo, error) {
	info, err := r.Storage.Stat(ctx, file)
	exists := true
	switch {
	case isNotFound(err):
		exists = false
	case err != nil:
		return nil, nil, fail(ExitPlan, "stat %s: %w", file, err)
	}
	res.EtagBefore = info.GetEtag()
	processing := exists && isProcessing(info)

	existing := map[string]bool{}
	switch cfg.Mode {
	case ModeReset:
		if !exists {
			return nil, nil, fail(ExitGuard, "%s does not exist, so there is nothing to reset", file)
		}
		if !processing {
			// A node with a missing blob is not processing, but its
			// download fails with NotFound. A node with an empty or broken
			// file is not processing, but its content does not decode.
			// Only these two errors show a broken file. Any other error
			// can be a short storage failure of a healthy file, so the
			// run stops. Step 6 reads the node again.
			_, broken, err := readReceived(ctx, r.Storage, file)
			if err == nil {
				return nil, nil, fail(ExitGuard, "%s is not processing, and it can be read. Use --mode missing for a healthy node", file)
			}
			if !broken {
				return nil, nil, notBroken(file, err)
			}
			res.Unreadable = true
			fmt.Fprintf(r.Out, "%s is not processing, but the file is broken: %v\n", file, err)
		}
		if res.EtagBefore == "" {
			return nil, nil, fail(ExitGuard, "%s has no etag, so the reset cannot be conditional", file)
		}
		// Step 2: check the age.
		mtime := utils.TSToTime(info.GetMtime())
		if age := r.Now().Sub(mtime); age < cfg.MinAge {
			return nil, nil, fail(ExitGuard, "%s changed %s ago, less than the minimum age %s. An upload can still run", file, age.Round(time.Second), cfg.MinAge)
		}
	case ModeMissing:
		if processing {
			return nil, nil, fail(ExitGuard, "%s is processing. Use --mode reset for a stuck node", file)
		}
		if exists {
			var broken bool
			existing, broken, err = readShareIDs(ctx, r.Storage, file)
			switch {
			case err != nil && broken:
				return nil, nil, fail(ExitPlan, "read %s: %w. The file is broken, so use --mode reset", file, err)
			case err != nil:
				return nil, nil, fail(ExitPlan, "read %s: %w. The storage can have a short failure. Nothing changed. Run again later", file, err)
			}
		}
	}
	return existing, info, nil
}

// autoAccept gets the auto-accept setting of the user. The frontend uses
// the same rule for a new share. The setting selects the state of the shares.
func (r *Rebuilder) autoAccept(ctx context.Context, cfg Config, uid *userpb.UserId, res *Result) (autoAccept, error) {
	value, set, err := r.UserSetting(ctx, uid)
	if err != nil {
		return autoAccept{}, fail(ExitPlan, "read the setting auto-accept-shares of the user: %w", err)
	}
	aa := autoAccept{enabled: cfg.AutoAcceptDefault, source: "instance default"}
	if set {
		aa = autoAccept{enabled: value, source: "user setting"}
	}
	res.AutoAccept = aa.enabled
	if !aa.enabled && cfg.AcceptGroupShares {
		return autoAccept{}, fail(ExitGuard, "the auto-accept is off for the user (%s). Remove --accept-group-shares. The group shares then stay pending", aa.source)
	}
	return aa, nil
}

// plan builds the plan (step 4) and prints it (step 5).
func (r *Rebuilder) plan(ctx context.Context, cfg Config, uid *userpb.UserId, aa autoAccept, existing map[string]bool, res *Result) ([]*collaboration.Share, error) {
	user, err := getUser(ctx, r.Gateway, uid)
	if err != nil {
		return nil, err
	}
	p, err := buildPlan(ctx, r.Storage, user, existing, r.Out, cfg.Verbose)
	if err != nil {
		return nil, err
	}
	plan := p.userShares
	if cfg.AcceptGroupShares {
		plan = append(plan, p.groupShares...)
	}
	sortByCtime(plan)
	res.Planned = len(plan)
	res.GroupShares = len(p.groupShares)
	res.Expired = p.expired

	printPlan(r.Out, cfg, aa, plan, p, len(existing))
	return plan, nil
}

// resetNode overwrites received.json with an empty document (step 6).
func (r *Rebuilder) resetNode(ctx context.Context, file, diskNodeID string, res *Result) error {
	if diskNodeID != "" {
		// The disk check protects a blob that move-stuck-upload-blobs
		// restored after step 1. The etag of a node does not include the
		// processing marker, so the conditional upload does not stop.
		if err := r.checkDisk(ctx, file, diskNodeID); err != nil {
			return err
		}
	}
	if res.Unreadable {
		// The second read protects a healthy node from a short
		// storage failure in step 1. The file must still be broken.
		_, broken, err := readReceived(ctx, r.Storage, file)
		if err == nil {
			return fail(ExitGuard, "%s can be read now. The first read had a short failure. Use --mode missing", file)
		}
		if !broken {
			return notBroken(file, err)
		}
	}
	return reset(ctx, r.Storage, file, res.EtagBefore)
}

// spaceExists tells if the space of the share exists. Only then a NOT_FOUND
// of an accept means that the resource is gone. The gateway also answers
// NOT_FOUND when it finds no storage provider.
func (r *Rebuilder) spaceExists(ctx context.Context, s *collaboration.Share) bool {
	id := s.GetResourceId()
	resp, err := r.Gateway.Stat(ctx, &provider.StatRequest{Ref: &provider.Reference{
		ResourceId: &provider.ResourceId{StorageId: id.GetStorageId(), SpaceId: id.GetSpaceId(), OpaqueId: id.GetSpaceId()},
	}})
	if err == nil && resp.GetStatus().GetCode() == rpc.Code_CODE_OK {
		return true
	}
	// Decomposedfs answers NOT_FOUND for the root of a disabled space. The
	// list with an ID filter still lists it, and it lists nothing without a provider.
	list, err := r.Gateway.ListStorageSpaces(ctx, &provider.ListStorageSpacesRequest{
		Filters: []*provider.ListStorageSpacesRequest_Filter{{
			Type: provider.ListStorageSpacesRequest_Filter_TYPE_ID,
			Term: &provider.ListStorageSpacesRequest_Filter_Id{Id: &provider.StorageSpaceId{
				OpaqueId: storagespace.FormatResourceID(&provider.ResourceId{StorageId: id.GetStorageId(), SpaceId: id.GetSpaceId()}),
			}},
		}},
	})
	return err == nil && list.GetStatus().GetCode() == rpc.Code_CODE_OK && len(list.GetStorageSpaces()) > 0
}

// writeShares writes the state of each share in the plan (step 7). It
// returns the state of each written share by share ID, the IDs of the
// failed shares, and the IDs of the written denial shares.
//
// A share with an error status does not stop the run. Else the same share
// stops each run in ModeMissing, and the shares after it are never written.
// A transport error stops the run, because it is not an error of one share.
//
// An accept stats the resource for the mount point. For a resource in the
// trash or in a disabled space, the accept gives NOT_FOUND. The run then
// writes the share as pending, because a pending write does not stat the
// resource. Else the user never sees the share again, also after a restore.
// The share is skipped only when the pending write also gives NOT_FOUND,
// for example when the share is gone.
func (r *Rebuilder) writeShares(ctx context.Context, uid *userpb.UserId, plan []*collaboration.Share, state collaboration.ShareState, res *Result) (written map[string]collaboration.ShareState, failed []string, denials map[string]bool, err error) {
	written = map[string]collaboration.ShareState{}
	denials = map[string]bool{}
	for _, s := range plan {
		id := s.GetId().GetOpaqueId()
		shareState := state
		resp, err := r.Gateway.UpdateReceivedShare(ctx, updateRequest(s.GetId(), uid, shareState))
		if err == nil && resp.GetStatus().GetCode() == rpc.Code_CODE_NOT_FOUND && shareState == collaboration.ShareState_SHARE_STATE_ACCEPTED {
			if !r.spaceExists(ctx, s) {
				res.Failed++
				failed = append(failed, id)
				fmt.Fprintf(r.Out, "failed %s: not found (%s), and the space is not found. The share is not written\n", id, resp.GetStatus().GetMessage())
				continue
			}
			fmt.Fprintf(r.Out, "pending %s: the resource is not found (%s). The share is written as pending\n", id, resp.GetStatus().GetMessage())
			shareState = collaboration.ShareState_SHARE_STATE_PENDING
			res.PendingNotFound = append(res.PendingNotFound, id)
			resp, err = r.Gateway.UpdateReceivedShare(ctx, updateRequest(s.GetId(), uid, shareState))
		}
		if err == nil && resp.GetStatus().GetCode() == rpc.Code_CODE_NOT_FOUND {
			res.Skipped++
			fmt.Fprintf(r.Out, "skipped %s: not found (%s)\n", id, resp.GetStatus().GetMessage())
			continue
		}
		if err != nil {
			res.Failed++
			return nil, nil, nil, fail(ExitWrite, "write share %s as %s: %v. %d shares are written. Run again with --mode missing", id, stateName(shareState), err, res.Accepted+res.Pending)
		}
		if resp.GetStatus().GetCode() != rpc.Code_CODE_OK {
			res.Failed++
			failed = append(failed, id)
			fmt.Fprintf(r.Out, "failed %s: %v\n", id, errtypes.NewErrtypeFromStatus(resp.GetStatus()))
			continue
		}
		if shareState == collaboration.ShareState_SHARE_STATE_ACCEPTED {
			res.Accepted++
		} else {
			res.Pending++
		}
		written[id] = shareState
		if isDenial(s) {
			denials[id] = true
		}
		fmt.Fprintf(r.Out, "%s %s\n", stateName(shareState), id)
	}
	return written, failed, denials, nil
}
