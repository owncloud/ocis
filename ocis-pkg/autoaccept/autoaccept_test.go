package autoaccept

import (
	"context"
	"errors"
	"testing"

	user "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	"github.com/owncloud/reva/v2/pkg/utils"
	"github.com/stretchr/testify/mock"
	merrors "go-micro.dev/v4/errors"
	"go-micro.dev/v4/metadata"

	"github.com/owncloud/ocis/v2/ocis-pkg/middleware"
	settingsmsg "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/settings/v0"
	settingssvc "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/settings/v0"
	settingsmocks "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/settings/v0/mocks"
	"github.com/owncloud/ocis/v2/services/settings/pkg/store/defaults"
)

func boolResponse(v bool) *settingssvc.GetValueResponse {
	return &settingssvc.GetValueResponse{
		Value: &settingsmsg.ValueWithIdentifier{
			Value: &settingsmsg.Value{
				Value: &settingsmsg.Value_BoolValue{BoolValue: v},
			},
		},
	}
}

func TestRequest(t *testing.T) {
	shareID := &collaboration.ShareId{OpaqueId: "storage$space!share"}
	uid := &user.UserId{OpaqueId: "einstein"}

	req := Request(shareID, uid)

	if req.GetShare().GetShare().GetId().GetOpaqueId() != "storage$space!share" {
		t.Errorf("share id = %q", req.GetShare().GetShare().GetId().GetOpaqueId())
	}
	if req.GetShare().GetState() != collaboration.ShareState_SHARE_STATE_ACCEPTED {
		t.Errorf("state = %v", req.GetShare().GetState())
	}
	if paths := req.GetUpdateMask().GetPaths(); len(paths) != 1 || paths[0] != "state" {
		t.Errorf("mask = %v", paths)
	}
	var got user.UserId
	if err := utils.ReadJSONFromOpaque(req.GetOpaque(), "userid", &got); err != nil || got.GetOpaqueId() != "einstein" {
		t.Errorf("opaque userid = %q, err %v", got.GetOpaqueId(), err)
	}
}

func TestUserSetting(t *testing.T) {
	uid := &user.UserId{OpaqueId: "einstein"}

	tests := []struct {
		name      string
		resp      *settingssvc.GetValueResponse
		err       error
		wantValue bool
		wantSet   bool
		wantErr   bool
	}{
		{name: "true", resp: boolResponse(true), wantValue: true, wantSet: true},
		{name: "false", resp: boolResponse(false), wantValue: false, wantSet: true},
		{name: "not set", err: merrors.NotFound("com.owncloud.api.settings", "no value"), wantSet: false},
		{name: "other error", err: errors.New("connection refused"), wantErr: true},
		// The settings service gives 500 when its store read fails.
		{name: "store read fails", err: merrors.InternalServerError("com.owncloud.api.settings", "connection refused"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vs := settingsmocks.NewValueService(t)
			vs.On("GetValueByUniqueIdentifiers", mock.MatchedBy(func(ctx context.Context) bool {
				v, ok := metadata.Get(ctx, middleware.AccountID)
				return ok && v == "einstein"
			}), mock.MatchedBy(func(req *settingssvc.GetValueByUniqueIdentifiersRequest) bool {
				return req.GetAccountUuid() == "einstein" && req.GetSettingId() == defaults.SettingUUIDProfileAutoAcceptShares
			})).Return(tt.resp, tt.err)

			value, set, err := UserSetting(context.Background(), vs, uid)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want error %v", err, tt.wantErr)
			}
			if value != tt.wantValue || set != tt.wantSet {
				t.Errorf("value, set = %v, %v; want %v, %v", value, set, tt.wantValue, tt.wantSet)
			}
		})
	}
}

func TestEnabled(t *testing.T) {
	uid := &user.UserId{OpaqueId: "einstein"}

	tests := []struct {
		name         string
		resp         *settingssvc.GetValueResponse
		err          error
		defaultValue bool
		want         bool
	}{
		{name: "user value wins over default", resp: boolResponse(false), defaultValue: true, want: false},
		{name: "not set uses default", err: merrors.NotFound("com.owncloud.api.settings", "no value"), defaultValue: true, want: true},
		{name: "error uses default", err: errors.New("connection refused"), defaultValue: false, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vs := settingsmocks.NewValueService(t)
			vs.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything).Return(tt.resp, tt.err)

			if got := Enabled(context.Background(), vs, uid, tt.defaultValue); got != tt.want {
				t.Errorf("Enabled = %v, want %v", got, tt.want)
			}
		})
	}
}
