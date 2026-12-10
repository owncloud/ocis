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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/errtypes"
	"github.com/owncloud/reva/v2/pkg/share"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3/providercache"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3/receivedsharecache"
	"github.com/owncloud/reva/v2/pkg/storage/utils/grants"
	"github.com/owncloud/reva/v2/pkg/storage/utils/metadata"
	"github.com/owncloud/reva/v2/pkg/storagespace"
	"github.com/owncloud/reva/v2/pkg/utils"

	"github.com/owncloud/ocis/v2/ocis-pkg/autoaccept"
)

// Mode selects what the tool does with received.json.
type Mode string

const (
	// ModeReset clears a stuck received.json, then writes all user shares.
	// The node must be processing, or the download of the node must fail,
	// for example because the blob is missing.
	ModeReset Mode = "reset"
	// ModeMissing needs a healthy received.json. It writes only the user
	// shares that are not in the file. Use it to continue a stopped run.
	ModeMissing Mode = "missing"
)

// The exit codes of the command.
const (
	// ExitGuard tells that a guard failed. Nothing changed.
	ExitGuard = 2
	// ExitPlan tells that the plan failed. Nothing changed.
	ExitPlan = 3
	// ExitWrite tells that a write or the verification failed after the
	// reset. Run again in ModeMissing.
	ExitWrite = 4
	// ExitReset tells that the reset in ModeReset failed. The command wrote
	// no share. The node can still be stuck, so ModeMissing can refuse it.
	// Run again in ModeReset.
	ExitReset = 5
)

// emptyReceived is the content of received.json after the reset.
const emptyReceived = `{"Spaces":{}}`

// Error is an error with the exit code for the command.
type Error struct {
	Code int
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

func fail(code int, format string, a ...any) *Error {
	return &Error{Code: code, Err: fmt.Errorf(format, a...)}
}

// Config holds the options of one run.
type Config struct {
	// UserID is the opaque ID of the user.
	UserID string
	Mode   Mode
	// DryRun builds and prints the plan. It does not write.
	DryRun bool
	// MinAge is the minimum age of a stuck node in ModeReset. It protects an
	// upload that is still running.
	MinAge time.Duration
	// AcceptGroupShares also accepts the group shares of the current groups
	// of the user. Without it, the plan only counts them. The run refuses
	// it when the auto-accept is off for the user.
	AcceptGroupShares bool
	// AutoAcceptDefault is the instance default of the auto-accept, the
	// value of FRONTEND_AUTO_ACCEPT_SHARES. The run uses it when the user
	// has no value for the setting `auto-accept-shares`.
	AutoAcceptDefault bool
	// Verbose prints a line for each space share file before the read.
	Verbose bool
}

// Deps holds the services that the run uses.
type Deps struct {
	// Storage is the metadata storage of the share manager space.
	Storage metadata.Storage
	// Gateway gets a context with the service account.
	Gateway gateway.GatewayAPIClient
	// UserSetting reads the setting `auto-accept-shares` of the user. See
	// autoaccept.UserSetting.
	UserSetting func(ctx context.Context, uid *userpb.UserId) (value bool, set bool, err error)
	// Out gets the plan and the progress. It never gets resource names.
	Out io.Writer
	// Now returns the current time.
	Now func() time.Time
}

// Result holds the counts of one run. It has no names.
type Result struct {
	Mode              Mode `json:"mode"`
	DryRun            bool `json:"dry_run"`
	AcceptGroupShares bool `json:"accept_group_shares"`
	// AutoAccept is the auto-accept setting of the user. When it is false,
	// the run writes the shares as pending.
	AutoAccept bool `json:"auto_accept"`
	Planned    int  `json:"planned"`
	// GroupShares is the number of group shares of the current groups of
	// the user that are not expired and not in received.json. With
	// AcceptGroupShares, Planned includes them.
	GroupShares int `json:"group_shares"`
	// Unreadable tells that received.json was not processing, but the file
	// is broken: the blob is missing, or the content does not decode.
	// ModeReset then resets the node.
	Unreadable bool   `json:"unreadable"`
	Expired    int    `json:"expired"`
	Accepted   int    `json:"accepted"`
	Pending    int    `json:"pending"`
	Skipped    int    `json:"skipped"`
	Failed     int    `json:"failed"`
	EtagBefore string `json:"etag_before"`
	EtagAfter  string `json:"etag_after"`
}

func receivedPath(userID string) string {
	return path.Join("users", userID, "received.json")
}

func isProcessing(info *provider.ResourceInfo) bool {
	return utils.ReadPlainFromOpaque(info.GetOpaque(), "status") == "processing"
}

func isNotFound(err error) bool {
	var nf errtypes.IsNotFound
	return errors.As(err, &nf)
}

// Run runs the procedure for one user. It returns the result also when it
// fails. The result then tells how far the run got.
func Run(ctx context.Context, cfg Config, deps Deps) (*Result, error) {
	res := &Result{Mode: cfg.Mode, DryRun: cfg.DryRun, AcceptGroupShares: cfg.AcceptGroupShares}
	if cfg.UserID == "" {
		return res, fail(ExitPlan, "the user id is empty")
	}
	if cfg.Mode != ModeReset && cfg.Mode != ModeMissing {
		return res, fail(ExitPlan, "unknown mode %q", cfg.Mode)
	}
	uid := &userpb.UserId{OpaqueId: cfg.UserID}
	file := receivedPath(cfg.UserID)

	// Step 1: read the node state.
	info, err := deps.Storage.Stat(ctx, file)
	exists := true
	switch {
	case isNotFound(err):
		exists = false
	case err != nil:
		return res, fail(ExitPlan, "stat %s: %w", file, err)
	}
	res.EtagBefore = info.GetEtag()
	processing := exists && isProcessing(info)

	existing := map[string]bool{}
	switch cfg.Mode {
	case ModeReset:
		if !exists {
			return res, fail(ExitGuard, "%s does not exist, so there is nothing to reset", file)
		}
		if !processing {
			// A node with a missing blob is not processing, but its
			// download fails with NotFound. A node with an empty or broken
			// file is not processing, but its content does not decode.
			// Only these two errors show a broken file. Any other error
			// can be a short storage failure of a healthy file, so the
			// run stops. Step 6 reads the node again.
			_, broken, err := readReceived(ctx, deps.Storage, file)
			if err == nil {
				return res, fail(ExitGuard, "%s is not processing, and it can be read. Use --mode missing for a healthy node", file)
			}
			if !broken {
				return res, notBroken(file, err)
			}
			res.Unreadable = true
			fmt.Fprintf(deps.Out, "%s is not processing, but the file is broken: %v\n", file, err)
		}
		if res.EtagBefore == "" {
			return res, fail(ExitGuard, "%s has no etag, so the reset cannot be conditional", file)
		}
		// Step 2: check the age.
		mtime := utils.TSToTime(info.GetMtime())
		if age := deps.Now().Sub(mtime); age < cfg.MinAge {
			return res, fail(ExitGuard, "%s changed %s ago, less than the minimum age %s. An upload can still run", file, age.Round(time.Second), cfg.MinAge)
		}
	case ModeMissing:
		if processing {
			return res, fail(ExitGuard, "%s is processing. Use --mode reset for a stuck node", file)
		}
		if exists {
			var broken bool
			existing, broken, err = readShareIDs(ctx, deps.Storage, file)
			switch {
			case err != nil && broken:
				return res, fail(ExitPlan, "read %s: %w. The file is broken, so use --mode reset", file, err)
			case err != nil:
				return res, fail(ExitPlan, "read %s: %w. The storage can have a short failure. Nothing changed. Run again later", file, err)
			}
		}
	}

	// Step 3: get the auto-accept setting of the user. The frontend uses the
	// same rule for a new share. The setting selects the state of the shares.
	value, set, err := deps.UserSetting(ctx, uid)
	if err != nil {
		return res, fail(ExitPlan, "read the setting auto-accept-shares of the user: %w", err)
	}
	aa := autoAccept{enabled: cfg.AutoAcceptDefault, source: "instance default"}
	if set {
		aa = autoAccept{enabled: value, source: "user setting"}
	}
	res.AutoAccept = aa.enabled
	if !aa.enabled && cfg.AcceptGroupShares {
		return res, fail(ExitGuard, "the auto-accept is off for the user (%s). Remove --accept-group-shares. The group shares then stay pending", aa.source)
	}
	state := collaboration.ShareState_SHARE_STATE_ACCEPTED
	if !aa.enabled {
		state = collaboration.ShareState_SHARE_STATE_PENDING
	}

	// Step 4: build the plan.
	user, err := getUser(ctx, deps.Gateway, uid)
	if err != nil {
		return res, err
	}
	p, err := buildPlan(ctx, deps.Storage, user, existing, deps.Out, cfg.Verbose)
	if err != nil {
		return res, err
	}
	plan := p.userShares
	if cfg.AcceptGroupShares {
		plan = append(plan, p.groupShares...)
	}
	sortByCtime(plan)
	res.Planned = len(plan)
	res.GroupShares = len(p.groupShares)
	res.Expired = p.expired

	// Step 5: print the plan.
	printPlan(deps.Out, cfg, aa, plan, p, len(existing))
	if cfg.DryRun {
		return res, nil
	}

	// Step 6: reset.
	if cfg.Mode == ModeReset {
		if res.Unreadable {
			// The second read protects a healthy node from a short
			// storage failure in step 1. The file must still be broken.
			_, broken, err := readReceived(ctx, deps.Storage, file)
			if err == nil {
				return res, fail(ExitGuard, "%s can be read now. The first read had a short failure. Use --mode missing", file)
			}
			if !broken {
				return res, notBroken(file, err)
			}
		}
		if err := reset(ctx, deps.Storage, file, res.EtagBefore); err != nil {
			return res, err
		}
	}

	// Step 7: write the state of each share.
	// A share with an error status does not stop the run. Else the same
	// share stops each run in ModeMissing, and the shares after it are
	// never written. A transport error stops the run, because it is not
	// an error of one share.
	var written, failed []string
	denials := map[string]bool{}
	for _, s := range plan {
		id := s.GetId().GetOpaqueId()
		resp, err := deps.Gateway.UpdateReceivedShare(ctx, updateRequest(s.GetId(), uid, state))
		if err == nil && resp.GetStatus().GetCode() == rpc.Code_CODE_NOT_FOUND {
			res.Skipped++
			fmt.Fprintf(deps.Out, "skipped %s: not found (%s)\n", id, resp.GetStatus().GetMessage())
			continue
		}
		if err != nil {
			res.Failed++
			return res, fail(ExitWrite, "write share %s as %s: %v. %d shares are written. Run again with --mode missing", id, stateName(state), err, res.Accepted+res.Pending)
		}
		if resp.GetStatus().GetCode() != rpc.Code_CODE_OK {
			res.Failed++
			failed = append(failed, id)
			fmt.Fprintf(deps.Out, "failed %s: %v\n", id, errtypes.NewErrtypeFromStatus(resp.GetStatus()))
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
		fmt.Fprintf(deps.Out, "%s %s\n", stateName(state), id)
	}

	// Step 8: verify.
	if err := verify(ctx, deps, uid, file, written, state, denials); err != nil {
		return res, err
	}
	if after, err := deps.Storage.Stat(ctx, file); err == nil {
		res.EtagAfter = after.GetEtag()
	}
	if len(failed) > 0 {
		return res, fail(ExitWrite, "%d shares failed: %s. %d shares are written. Fix the cause, then run again with --mode missing", len(failed), strings.Join(failed, ", "), res.Accepted+res.Pending)
	}
	return res, nil
}

// autoAccept is the auto-accept setting of the user and its source.
type autoAccept struct {
	enabled bool
	source  string
}

// updateRequest returns the request that sets the state of the share for
// the user. For the state accepted, it is the request of the auto-accept.
// The server then computes the mount point with the same rule. For the
// state pending, the server sets no mount point, as for a new share.
func updateRequest(shareID *collaboration.ShareId, uid *userpb.UserId, state collaboration.ShareState) *collaboration.UpdateReceivedShareRequest {
	req := autoaccept.Request(shareID, uid)
	req.Share.State = state
	return req
}

func stateName(state collaboration.ShareState) string {
	if state == collaboration.ShareState_SHARE_STATE_ACCEPTED {
		return "accepted"
	}
	return "pending"
}

// isDenial tells if the share is a denial share. The share has no
// permissions. The sharing service uses the same rule for the filter
// Filter_TYPE_EXCLUDE_DENIALS, so it never lists a denial share.
func isDenial(s *collaboration.Share) bool {
	return grants.PermissionsEqual(s.GetPermissions().GetPermissions(), &provider.ResourcePermissions{})
}

// readShareIDs returns the IDs of all shares in received.json. When the read
// fails, broken has the meaning of readReceived.
func readShareIDs(ctx context.Context, s metadata.Storage, file string) (ids map[string]bool, broken bool, err error) {
	rs, broken, err := readReceived(ctx, s, file)
	if err != nil {
		return nil, broken, err
	}
	ids = map[string]bool{}
	for _, sp := range rs.Spaces {
		if sp == nil {
			continue
		}
		for id := range sp.States {
			ids[id] = true
		}
	}
	return ids, false, nil
}

// readReceived downloads and decodes received.json. When the read fails,
// broken tells if the file itself is broken: the blob is missing, or the
// content does not decode, for example an empty file. For any other error,
// broken is false. The storage can then have a short failure, and the file
// can be healthy.
func readReceived(ctx context.Context, s metadata.Storage, file string) (rs *receivedsharecache.Spaces, broken bool, err error) {
	b, err := s.SimpleDownload(ctx, file)
	if err != nil {
		return nil, isMissingBlob(err, file), err
	}
	rs = &receivedsharecache.Spaces{}
	if err := json.Unmarshal(b, rs); err != nil {
		return nil, true, fmt.Errorf("decode: %w", err)
	}
	return rs, false, nil
}

// isMissingBlob tells if the download of file failed because the blob is
// missing. The data GET then returns HTTP 404, and metadata.CS3.Download
// returns a NotFound with the path of the data URL.
//
// metadata.CS3.Download also returns a NotFound when the call
// InitiateFileDownload fails, for example with a timeout or a lost
// connection (reva/pkg/storage/utils/metadata/cs3.go). That NotFound has
// the relative path of the request. It does not show a missing blob, so
// isMissingBlob returns false for it.
func isMissingBlob(err error, file string) bool {
	var nf errtypes.NotFound
	if !errors.As(err, &nf) {
		return false
	}
	return string(nf) != utils.MakeRelativePath(file)
}

// notBroken returns the error for a node that is not processing, and whose
// read fails with an error that does not show a broken file.
func notBroken(file string, err error) *Error {
	return fail(ExitPlan, "read %s: %v. The node is not processing, and the error does not show a missing blob or a broken content. The storage can have a short failure. Nothing changed. Run again later", file, err)
}

// getUser returns the user with the current groups. The sharing service
// uses the same groups to list the received group shares.
func getUser(ctx context.Context, gw gateway.GatewayAPIClient, uid *userpb.UserId) (*userpb.User, error) {
	resp, err := gw.GetUser(ctx, &userpb.GetUserRequest{UserId: uid})
	if err != nil {
		return nil, fail(ExitPlan, "get user %s: %w", uid.GetOpaqueId(), err)
	}
	if resp.GetStatus().GetCode() != rpc.Code_CODE_OK {
		return nil, fail(ExitPlan, "get user %s: %s %s", uid.GetOpaqueId(), resp.GetStatus().GetCode(), resp.GetStatus().GetMessage())
	}
	return resp.GetUser(), nil
}

// candidates holds the shares that are not expired and not in received.json.
type candidates struct {
	userShares  []*collaboration.Share
	groupShares []*collaboration.Share // shares to a current group of the user
	expired     int
	// found counts the shares to the user or to a current group of the
	// user, before the filter for expired shares and existing shares.
	found int

	user     *userpb.User
	groups   map[string]bool
	existing map[string]bool
}

// progressEvery is the number of space share files between two counter
// lines of the scan.
const progressEvery = 100

// buildPlan reads all space share files. It keeps the user shares of the
// user and the group shares of the current groups of the user. It drops
// expired shares and the shares in existing.
//
// It writes the scan progress to out: one line for each storage, and a
// counter line every progressEvery files and at the end. With verbose, it
// also writes a line for each file before the read, so the last line names
// a file whose read hangs.
func buildPlan(ctx context.Context, s metadata.Storage, user *userpb.User, existing map[string]bool, out io.Writer, verbose bool) (*candidates, error) {
	c := &candidates{groups: map[string]bool{}, user: user, existing: existing}
	for _, g := range user.GetGroups() {
		c.groups[g] = true
	}

	// List the space share files of all storages first, so the counter
	// knows the total.
	storages, err := s.ReadDir(ctx, "storages")
	if err != nil {
		if isNotFound(err) {
			fmt.Fprintln(out, "scan: no space share files")
			return c, nil
		}
		return nil, fail(ExitPlan, "read the directory storages: %w", err)
	}
	var files []string
	for i, storage := range storages {
		dir := path.Join("storages", storage)
		spaces, err := s.ReadDir(ctx, dir)
		if err != nil {
			return nil, fail(ExitPlan, "read the directory %s: %w", dir, err)
		}
		n := 0
		for _, space := range spaces {
			if strings.HasSuffix(space, ".json") {
				files = append(files, path.Join(dir, space))
				n++
			}
		}
		fmt.Fprintf(out, "scan storage %d/%d %s: %d space files\n", i+1, len(storages), storage, n)
	}

	for i, file := range files {
		if verbose {
			fmt.Fprintf(out, "  read %s\n", file)
		}
		b, err := s.SimpleDownload(ctx, file)
		if err != nil {
			return nil, fail(ExitPlan, "read %s: %w", file, err)
		}
		if len(b) > 0 {
			shares := &providercache.Shares{}
			if err := json.Unmarshal(b, shares); err != nil {
				return nil, fail(ExitPlan, "decode %s: %w", file, err)
			}
			for _, sh := range shares.Shares {
				c.add(sh)
			}
		}
		if done := i + 1; done%progressEvery == 0 || done == len(files) {
			fmt.Fprintf(out, "scan: %d/%d space files, %d shares for the user found\n", done, len(files), c.found)
		}
	}
	if len(files) == 0 {
		fmt.Fprintln(out, "scan: no space share files")
	}
	return c, nil
}

// add sorts one share from a space share file into the candidates.
func (c *candidates) add(sh *collaboration.Share) {
	var isGroupShare bool
	switch sh.GetGrantee().GetType() {
	case provider.GranteeType_GRANTEE_TYPE_USER:
		if sh.GetGrantee().GetUserId().GetOpaqueId() != c.user.GetId().GetOpaqueId() {
			return
		}
	case provider.GranteeType_GRANTEE_TYPE_GROUP:
		if !c.groups[sh.GetGrantee().GetGroupId().GetOpaqueId()] {
			return
		}
		isGroupShare = true
	default:
		return
	}
	c.found++
	if c.existing[sh.GetId().GetOpaqueId()] {
		return
	}
	if share.IsExpired(sh) {
		c.expired++
		return
	}
	if isGroupShare {
		c.groupShares = append(c.groupShares, sh)
	} else {
		c.userShares = append(c.userShares, sh)
	}
}

// sortByCtime sorts the shares by creation time, the oldest share first.
func sortByCtime(plan []*collaboration.Share) {
	sort.Slice(plan, func(i, j int) bool {
		ti, tj := utils.TSToTime(plan[i].GetCtime()), utils.TSToTime(plan[j].GetCtime())
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return plan[i].GetId().GetOpaqueId() < plan[j].GetId().GetOpaqueId()
	})
}

func printPlan(out io.Writer, cfg Config, aa autoAccept, plan []*collaboration.Share, c *candidates, existing int) {
	fmt.Fprintf(out, "plan for user %s, mode %s, dry run %t\n", cfg.UserID, cfg.Mode, cfg.DryRun)
	if aa.enabled {
		fmt.Fprintf(out, "auto-accept for the user: on (%s)\n", aa.source)
		fmt.Fprintf(out, "user shares to accept: %d\n", len(c.userShares))
	} else {
		fmt.Fprintf(out, "auto-accept for the user: off (%s)\n", aa.source)
		fmt.Fprintf(out, "user shares to write as pending: %d\n", len(c.userShares))
	}
	if cfg.AcceptGroupShares {
		fmt.Fprintf(out, "group shares of the current groups: %d (accepted, --accept-group-shares is set)\n", len(c.groupShares))
	} else {
		fmt.Fprintf(out, "group shares of the current groups: %d (not accepted. They stay pending. Use --accept-group-shares to accept them)\n", len(c.groupShares))
	}
	if cfg.Mode == ModeMissing {
		fmt.Fprintf(out, "shares already in received.json: %d\n", existing)
	}
	fmt.Fprintf(out, "expired shares, not accepted: %d\n", c.expired)
	fmt.Fprintf(out, "shares in the plan: %d\n", len(plan))
	for _, s := range plan {
		kind := "user"
		if s.GetGrantee().GetType() == provider.GranteeType_GRANTEE_TYPE_GROUP {
			kind = "group"
		}
		fmt.Fprintf(out, "  %-5s %s %s %s\n",
			kind,
			s.GetId().GetOpaqueId(),
			storagespace.FormatResourceID(s.GetResourceId()),
			utils.TSToTime(s.GetCtime()).UTC().Format(time.RFC3339))
	}
}

// reset overwrites the stuck received.json with an empty document. The
// upload has the etag from step 1 as a condition. The upload also clears
// the processing marker of the node.
func reset(ctx context.Context, s metadata.Storage, file, etag string) error {
	if _, err := s.Upload(ctx, metadata.UploadRequest{
		Path:        file,
		Content:     []byte(emptyReceived),
		IfMatchEtag: etag,
	}); err != nil {
		return fail(ExitReset, "reset %s: %w. Nothing is written. Run the command again with --mode reset", file, err)
	}
	info, err := s.Stat(ctx, file)
	if err != nil {
		return fail(ExitReset, "stat %s after the reset: %w. Nothing is written. Run the command again with --mode reset. If it tells that the node is healthy, use --mode missing", file, err)
	}
	if isProcessing(info) {
		return fail(ExitReset, "%s is still processing after the reset. Nothing is written. Run the command again with --mode reset", file)
	}
	return nil
}

// verify checks that received.json and the sharing service have each
// written share in the state. An accepted share must also have a mount
// point in received.json. The sharing service never lists a denial share,
// so verify checks a denial share only in received.json.
func verify(ctx context.Context, deps Deps, uid *userpb.UserId, file string, written []string, state collaboration.ShareState, denials map[string]bool) error {
	if len(written) == 0 {
		return nil
	}
	rs, _, err := readReceived(ctx, deps.Storage, file)
	if err != nil {
		return fail(ExitWrite, "verify: read %s: %w", file, err)
	}
	inFile := map[string]*receivedsharecache.State{}
	for _, sp := range rs.Spaces {
		if sp == nil {
			continue
		}
		for id, st := range sp.States {
			inFile[id] = st
		}
	}

	resp, err := deps.Gateway.ListReceivedShares(ctx, &collaboration.ListReceivedSharesRequest{
		Opaque: utils.AppendJSONToOpaque(nil, "userid", uid),
	})
	if err == nil && resp.GetStatus().GetCode() != rpc.Code_CODE_OK {
		err = errtypes.NewErrtypeFromStatus(resp.GetStatus())
	}
	if err != nil {
		return fail(ExitWrite, "verify: list the received shares: %w", err)
	}
	listed := map[string]collaboration.ShareState{}
	for _, s := range resp.GetShares() {
		listed[s.GetShare().GetId().GetOpaqueId()] = s.GetState()
	}

	var bad []string
	for _, id := range written {
		st := inFile[id]
		if st == nil || st.State != state ||
			(state == collaboration.ShareState_SHARE_STATE_ACCEPTED && st.MountPoint.GetPath() == "") {
			bad = append(bad, id+" (file)")
			continue
		}
		if denials[id] {
			continue
		}
		if listed[id] != state {
			bad = append(bad, id+" (list)")
		}
	}
	if len(bad) > 0 {
		return fail(ExitWrite, "verify: %d written shares are not %s: %s", len(bad), stateName(state), strings.Join(bad, ", "))
	}
	return nil
}
