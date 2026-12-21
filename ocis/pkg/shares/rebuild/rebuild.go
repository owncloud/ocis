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
	"strings"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	"github.com/owncloud/reva/v2/pkg/errtypes"
	"github.com/owncloud/reva/v2/pkg/storage/utils/metadata"
	"github.com/owncloud/reva/v2/pkg/utils"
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
}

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
	existing, err := r.checkNode(ctx, cfg, file, res)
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
		if err := r.resetNode(ctx, file, res); err != nil {
			return res, err
		}
	}

	// Step 7: write the state of each share.
	written, failed, denials, err := r.writeShares(ctx, uid, plan, state, res)
	if err != nil {
		return res, err
	}

	// Step 8: verify.
	if err := r.verify(ctx, uid, file, written, state, denials); err != nil {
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
// ModeMissing, it returns the IDs of the shares in received.json.
func (r *Rebuilder) checkNode(ctx context.Context, cfg Config, file string, res *Result) (map[string]bool, error) {
	info, err := r.Storage.Stat(ctx, file)
	exists := true
	switch {
	case isNotFound(err):
		exists = false
	case err != nil:
		return nil, fail(ExitPlan, "stat %s: %w", file, err)
	}
	res.EtagBefore = info.GetEtag()
	processing := exists && isProcessing(info)

	existing := map[string]bool{}
	switch cfg.Mode {
	case ModeReset:
		if !exists {
			return nil, fail(ExitGuard, "%s does not exist, so there is nothing to reset", file)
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
				return nil, fail(ExitGuard, "%s is not processing, and it can be read. Use --mode missing for a healthy node", file)
			}
			if !broken {
				return nil, notBroken(file, err)
			}
			res.Unreadable = true
			fmt.Fprintf(r.Out, "%s is not processing, but the file is broken: %v\n", file, err)
		}
		if res.EtagBefore == "" {
			return nil, fail(ExitGuard, "%s has no etag, so the reset cannot be conditional", file)
		}
		// Step 2: check the age.
		mtime := utils.TSToTime(info.GetMtime())
		if age := r.Now().Sub(mtime); age < cfg.MinAge {
			return nil, fail(ExitGuard, "%s changed %s ago, less than the minimum age %s. An upload can still run", file, age.Round(time.Second), cfg.MinAge)
		}
	case ModeMissing:
		if processing {
			return nil, fail(ExitGuard, "%s is processing. Use --mode reset for a stuck node", file)
		}
		if exists {
			var broken bool
			existing, broken, err = readShareIDs(ctx, r.Storage, file)
			switch {
			case err != nil && broken:
				return nil, fail(ExitPlan, "read %s: %w. The file is broken, so use --mode reset", file, err)
			case err != nil:
				return nil, fail(ExitPlan, "read %s: %w. The storage can have a short failure. Nothing changed. Run again later", file, err)
			}
		}
	}
	return existing, nil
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
func (r *Rebuilder) resetNode(ctx context.Context, file string, res *Result) error {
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

// writeShares writes the state of each share in the plan (step 7). It
// returns the IDs of the written shares, the IDs of the failed shares, and
// the IDs of the written denial shares.
//
// A share with an error status does not stop the run. Else the same share
// stops each run in ModeMissing, and the shares after it are never written.
// A transport error stops the run, because it is not an error of one share.
func (r *Rebuilder) writeShares(ctx context.Context, uid *userpb.UserId, plan []*collaboration.Share, state collaboration.ShareState, res *Result) (written, failed []string, denials map[string]bool, err error) {
	denials = map[string]bool{}
	for _, s := range plan {
		id := s.GetId().GetOpaqueId()
		resp, err := r.Gateway.UpdateReceivedShare(ctx, updateRequest(s.GetId(), uid, state))
		if err == nil && resp.GetStatus().GetCode() == rpc.Code_CODE_NOT_FOUND {
			res.Skipped++
			fmt.Fprintf(r.Out, "skipped %s: not found (%s)\n", id, resp.GetStatus().GetMessage())
			continue
		}
		if err != nil {
			res.Failed++
			return nil, nil, nil, fail(ExitWrite, "write share %s as %s: %v. %d shares are written. Run again with --mode missing", id, stateName(state), err, res.Accepted+res.Pending)
		}
		if resp.GetStatus().GetCode() != rpc.Code_CODE_OK {
			res.Failed++
			failed = append(failed, id)
			fmt.Fprintf(r.Out, "failed %s: %v\n", id, errtypes.NewErrtypeFromStatus(resp.GetStatus()))
			continue
		}
		if state == collaboration.ShareState_SHARE_STATE_ACCEPTED {
			res.Accepted++
		} else {
			res.Pending++
		}
		written = append(written, id)
		if isDenial(s) {
			denials[id] = true
		}
		fmt.Fprintf(r.Out, "%s %s\n", stateName(state), id)
	}
	return written, failed, denials, nil
}
