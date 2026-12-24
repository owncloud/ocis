// Package autoaccept holds the parts of the share auto-accept that more than
// one component uses: the frontend event handler and the
// `ocis shares rebuild-received` command.
package autoaccept

import (
	"context"
	"net/http"

	user "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	"github.com/owncloud/reva/v2/pkg/utils"
	merrors "go-micro.dev/v4/errors"
	"go-micro.dev/v4/metadata"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/owncloud/ocis/v2/ocis-pkg/middleware"
	settingssvc "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/settings/v0"
	"github.com/owncloud/ocis/v2/services/settings/pkg/store/defaults"
)

// Request returns the request that accepts the share for the user. The
// caller sends it with a service account context. The server then computes
// the mount point.
func Request(shareID *collaboration.ShareId, uid *user.UserId) *collaboration.UpdateReceivedShareRequest {
	return &collaboration.UpdateReceivedShareRequest{
		Opaque: utils.AppendJSONToOpaque(nil, "userid", uid),
		Share: &collaboration.ReceivedShare{
			Share: &collaboration.Share{
				Id: shareID,
			},
			State: collaboration.ShareState_SHARE_STATE_ACCEPTED,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"state"}},
	}
}

// UserSetting reads the profile setting `auto-accept-shares` of the user.
// set is false when the user has no value for the setting.
func UserSetting(ctx context.Context, vs settingssvc.ValueService, uid *user.UserId) (value bool, set bool, err error) {
	granteeCtx := metadata.Set(ctx, middleware.AccountID, uid.GetOpaqueId())
	resp, err := vs.GetValueByUniqueIdentifiers(granteeCtx,
		&settingssvc.GetValueByUniqueIdentifiersRequest{
			AccountUuid: uid.GetOpaqueId(),
			SettingId:   defaults.SettingUUIDProfileAutoAcceptShares,
		},
	)
	if err != nil {
		if merrors.FromError(err).GetCode() == http.StatusNotFound {
			return false, false, nil
		}
		return false, false, err
	}
	return resp.GetValue().GetValue().GetBoolValue(), true, nil
}

// Enabled returns the setting `auto-accept-shares` of the user. It returns
// defaultValue when the user has no value, or when the read fails.
func Enabled(ctx context.Context, vs settingssvc.ValueService, uid *user.UserId, defaultValue bool) bool {
	value, set, err := UserSetting(ctx, vs, uid)
	if err != nil || !set {
		return defaultValue
	}
	return value
}
