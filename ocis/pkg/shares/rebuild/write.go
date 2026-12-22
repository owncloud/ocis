package rebuild

import (
	"context"
	"sort"
	"strings"

	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/errtypes"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3/receivedsharecache"
	"github.com/owncloud/reva/v2/pkg/storage/utils/grants"
	"github.com/owncloud/reva/v2/pkg/storage/utils/metadata"
	"github.com/owncloud/reva/v2/pkg/utils"

	"github.com/owncloud/ocis/v2/ocis-pkg/autoaccept"
)

// emptyReceived is the content of received.json after the reset.
const emptyReceived = `{"Spaces":{}}`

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
// written share in its written state. An accepted share must also have a
// mount point in received.json. The sharing service never lists a denial
// share, so verify checks a denial share only in received.json.
func (r *Rebuilder) verify(ctx context.Context, uid *userpb.UserId, file string, written map[string]collaboration.ShareState, denials map[string]bool) error {
	if len(written) == 0 {
		return nil
	}
	rs, _, err := readReceived(ctx, r.Storage, file)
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

	resp, err := r.Gateway.ListReceivedShares(ctx, &collaboration.ListReceivedSharesRequest{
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
	for id, state := range written {
		st := inFile[id]
		if st == nil || st.State != state ||
			(state == collaboration.ShareState_SHARE_STATE_ACCEPTED && st.MountPoint.GetPath() == "") {
			bad = append(bad, id+" (file, want "+stateName(state)+")")
			continue
		}
		if denials[id] {
			continue
		}
		if listed[id] != state {
			bad = append(bad, id+" (list, want "+stateName(state)+")")
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fail(ExitWrite, "verify: %d written shares do not have the written state: %s", len(bad), strings.Join(bad, ", "))
	}
	return nil
}
