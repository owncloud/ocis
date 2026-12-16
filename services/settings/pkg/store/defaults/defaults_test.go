package defaults

import (
	"testing"

	settingsmsg "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/settings/v0"
	"github.com/stretchr/testify/require"
)

func hasSetting(b *settingsmsg.Bundle, name string) bool {
	for _, s := range b.GetSettings() {
		if s.GetName() == name {
			return true
		}
	}
	return false
}

func TestAdminHasManageExtensions(t *testing.T) {
	admin := generateBundleAdminRole()
	require.True(t, hasSetting(admin, "Extensions.Manage"))
	for _, s := range admin.GetSettings() {
		if s.GetName() == "Extensions.Manage" {
			require.Equal(t, settingsmsg.Permission_CONSTRAINT_ALL, s.GetPermissionValue().GetConstraint())
			require.Equal(t, settingsmsg.Resource_TYPE_SYSTEM, s.GetResource().GetType())
		}
	}
}

func TestOnlyAdminHasManageExtensions(t *testing.T) {
	for _, b := range []*settingsmsg.Bundle{
		generateBundleSpaceAdminRole(),
		generateBundleUserRole(),
		generateBundleUserLightRole(),
		ServiceAccountBundle(),
	} {
		require.False(t, hasSetting(b, "Extensions.Manage"), b.GetName())
	}
}
