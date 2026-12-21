package rebuild

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"time"

	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/share"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3/providercache"
	"github.com/owncloud/reva/v2/pkg/storage/utils/metadata"
	"github.com/owncloud/reva/v2/pkg/storagespace"
	"github.com/owncloud/reva/v2/pkg/utils"
)

// autoAccept is the auto-accept setting of the user and its source.
type autoAccept struct {
	enabled bool
	source  string
}

// state returns the state that the run writes for each share.
func (a autoAccept) state() collaboration.ShareState {
	if a.enabled {
		return collaboration.ShareState_SHARE_STATE_ACCEPTED
	}
	return collaboration.ShareState_SHARE_STATE_PENDING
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
