package rebuild

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/errtypes"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3/receivedsharecache"
	"github.com/owncloud/reva/v2/pkg/storage/utils/metadata"
	"github.com/owncloud/reva/v2/pkg/utils"
)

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
