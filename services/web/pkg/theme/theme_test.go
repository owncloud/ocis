package theme_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/owncloud/ocis/v2/services/graph/pkg/unifiedrole"
	"github.com/owncloud/ocis/v2/services/web/pkg/theme"
)

// TestAllowedLogoFileTypes is here to ensure that a certain set of bare minimum file types are allowed for logos.
func TestAllowedLogoFileTypes(t *testing.T) {
	type test struct {
		filename string
		mimetype string
		allowed  bool
	}

	tests := []test{
		{filename: "foo.jpg", mimetype: "image/jpeg", allowed: true},
		{filename: "foo.jpeg", mimetype: "image/jpeg", allowed: true},
		{filename: "foo.png", mimetype: "image/png", allowed: true},
		{filename: "foo.gif", mimetype: "image/gif", allowed: true},
		{filename: "foo.tiff", mimetype: "image/tiff", allowed: false},
	}

	for _, tc := range tests {
		assert.Equal(t, theme.IsFiletypePermitted(tc.filename, tc.mimetype), tc.allowed)
	}
}

// shareRoleIconName returns the iconName configured for the given role id in
// the default theme's common.shareRoles map.
func shareRoleIconName(t *testing.T, roleID string) (string, bool) {
	t.Helper()

	defaults := theme.GetThemeDefaults()

	common, ok := defaults["common"].(theme.KV)
	if !ok {
		return "", false
	}

	shareRoles, ok := common["shareRoles"].(theme.KV)
	if !ok {
		return "", false
	}

	role, ok := shareRoles[roleID].(theme.KV)
	if !ok {
		return "", false
	}

	iconName, ok := role["iconName"].(string)
	return iconName, ok
}

// TestGetThemeDefaultsShareRoleIcons ensures every shareRoles entry in the default theme keeps its expected icon.
func TestGetThemeDefaultsShareRoleIcons(t *testing.T) {
	type test struct {
		roleID   string
		iconName string
	}

	tests := []test{
		{roleID: unifiedrole.UnifiedRoleViewerID, iconName: "eye"},
		{roleID: unifiedrole.UnifiedRoleViewerListGrantsID, iconName: "eye"},
		{roleID: unifiedrole.UnifiedRoleSpaceViewerID, iconName: "eye"},
		{roleID: unifiedrole.UnifiedRoleFileEditorID, iconName: "pencil"},
		{roleID: unifiedrole.UnifiedRoleFileEditorListGrantsID, iconName: "pencil"},
		{roleID: unifiedrole.UnifiedRoleFileEditorListGrantsWithVersionsID, iconName: "pencil-plus"},
		{roleID: unifiedrole.UnifiedRoleEditorID, iconName: "pencil"},
		{roleID: unifiedrole.UnifiedRoleEditorListGrantsID, iconName: "pencil"},
		{roleID: unifiedrole.UnifiedRoleEditorListGrantsWithVersionsID, iconName: "pencil-plus"},
		{roleID: unifiedrole.UnifiedRoleSpaceEditorID, iconName: "pencil"},
		{roleID: unifiedrole.UnifiedRoleSpaceEditorWithoutVersionsID, iconName: "pencil"},
		{roleID: unifiedrole.UnifiedRoleSpaceEditorWithoutTrashbinID, iconName: "pencil-plus"},
		{roleID: unifiedrole.UnifiedRoleSpaceEditorWithoutVersionsWithoutTrashbinID, iconName: "pencil"},
		{roleID: unifiedrole.UnifiedRoleManagerID, iconName: "user-star"},
		{roleID: unifiedrole.UnifiedRoleEditorLiteID, iconName: "upload"},
		{roleID: unifiedrole.UnifiedRoleSecureViewerID, iconName: "shield"},
		{roleID: unifiedrole.UnifiedRoleDeniedID, iconName: "stop-circle"},
	}

	defaults := theme.GetThemeDefaults()
	common, ok := defaults["common"].(theme.KV)
	assert.True(t, ok)
	shareRoles, ok := common["shareRoles"].(theme.KV)
	assert.True(t, ok)
	assert.Len(t, tests, len(shareRoles), "test table must cover every shareRoles entry so a new/removed role can't slip by")

	for _, tc := range tests {
		iconName, ok := shareRoleIconName(t, tc.roleID)
		assert.True(t, ok, "expected shareRoles entry for %s", tc.roleID)
		assert.Equal(t, tc.iconName, iconName, "unexpected iconName for %s", tc.roleID)
	}
}
