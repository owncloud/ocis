// Copyright 2018-2024 CERN
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// In applying this license, CERN does not waive the privileges and immunities
// granted to it by virtue of its status as an Intergovernmental Organization
// or submit itself to any jurisdiction.

package gateway

import (
	"context"
	"testing"

	grouppb "github.com/cs3org/go-cs3apis/cs3/identity/group/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	typesv1beta1 "github.com/cs3org/go-cs3apis/cs3/types/v1beta1"
	"github.com/owncloud/ocis/v2/reva/pkg/conversions"
)

func userGrantee(id string) *provider.Grantee {
	return &provider.Grantee{
		Type: provider.GranteeType_GRANTEE_TYPE_USER,
		Id:   &provider.Grantee_UserId{UserId: &userpb.UserId{OpaqueId: id}},
	}
}

func managerGrant(grantee *provider.Grantee, exp *typesv1beta1.Timestamp) *provider.Grant {
	return &provider.Grant{
		Grantee:     grantee,
		Permissions: &provider.ResourcePermissions{RemoveGrant: true},
		Expiration:  exp,
	}
}

func viewerGrant(grantee *provider.Grantee, exp *typesv1beta1.Timestamp) *provider.Grant {
	return &provider.Grant{
		Grantee:     grantee,
		Permissions: &provider.ResourcePermissions{RemoveGrant: false},
		Expiration:  exp,
	}
}

// TestMayRemoveLastPermanentManager covers the guard that prevents orphaning a
// space: a manager grant that gains an expiration must be treated the same as a
// manager that loses the role, because an expiring manager is not a permanent
// manager.
func TestMayRemoveLastPermanentManager(t *testing.T) {
	alice := userGrantee("alice")
	exp := &typesv1beta1.Timestamp{Seconds: 1}

	tests := []struct {
		name  string
		grant *provider.Grant
		want  bool
	}{
		{"permanent manager, unchanged", managerGrant(alice, nil), false},
		{"manager gains an expiration", managerGrant(alice, exp), true},
		{"manager role dropped", viewerGrant(alice, nil), true},
		{"non-manager with expiration", viewerGrant(alice, exp), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mayRemoveLastPermanentManager(tt.grant); got != tt.want {
				t.Errorf("mayRemoveLastPermanentManager() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestIsSpaceManagerRemaining documents the invariant the guard relies on: only
// another permanent (non-expiring), non-self manager keeps a space managed.
func TestIsSpaceManagerRemaining(t *testing.T) {
	alice := userGrantee("alice")
	bob := userGrantee("bob")
	exp := &typesv1beta1.Timestamp{Seconds: 1}

	tests := []struct {
		name     string
		grants   []*provider.Grant
		updating *provider.Grantee
		want     bool
	}{
		{"another permanent manager remains", []*provider.Grant{managerGrant(alice, nil), managerGrant(bob, nil)}, alice, true},
		{"only the updated grantee is manager", []*provider.Grant{managerGrant(alice, nil)}, alice, false},
		{"the other manager is expiring", []*provider.Grant{managerGrant(alice, nil), managerGrant(bob, exp)}, alice, false},
		{"the other grantee is only a viewer", []*provider.Grant{managerGrant(alice, nil), viewerGrant(bob, nil)}, alice, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isSpaceManagerRemaining(tt.grants, tt.updating); got != tt.want {
				t.Errorf("isSpaceManagerRemaining() = %v, want %v", got, tt.want)
			}
		})
	}
}

// spaceRootGrantRejected mirrors the guard used in both addSpaceShare and updateSpaceShare.
func spaceRootGrantRejected(perms *provider.ResourcePermissions) bool {
	return hasGrantManagementBits(perms) && !conversions.SufficientCS3Permissions(perms, managerPerms)
}

func TestSpaceShareRejectsPartialGrantManagement(t *testing.T) {
	// a single grant-management bit must be rejected
	if !spaceRootGrantRejected(&provider.ResourcePermissions{RemoveGrant: true}) {
		t.Error("single-bit RemoveGrant grant should be rejected on a space root")
	}
	// read bits plus a grant-management bit (the update-path stealth-manager payload) must be rejected
	if !spaceRootGrantRejected(&provider.ResourcePermissions{Stat: true, GetPath: true, ListGrants: true, RemoveGrant: true}) {
		t.Error("read+RemoveGrant grant should be rejected on a space root")
	}
	// a full manager grant must be accepted
	if spaceRootGrantRejected(conversions.NewManagerRole().CS3ResourcePermissions()) {
		t.Error("full manager grant should be accepted on a space root")
	}
	// viewer/editor grants carry no grant-management bits and must be accepted
	if spaceRootGrantRejected(conversions.NewSpaceViewerRole().CS3ResourcePermissions()) {
		t.Error("space viewer grant should be accepted on a space root")
	}
	if spaceRootGrantRejected(conversions.NewSpaceEditorRole().CS3ResourcePermissions()) {
		t.Error("space editor grant should be accepted on a space root")
	}
}

func groupGrantee(id string) *provider.Grantee {
	return &provider.Grantee{
		Type: provider.GranteeType_GRANTEE_TYPE_GROUP,
		Id:   &provider.Grantee_GroupId{GroupId: &grouppb.GroupId{OpaqueId: id}},
	}
}

// TestVaultPermissionSubject covers which grantees are eligible for a VaultMode check at all.
func TestVaultPermissionSubject(t *testing.T) {
	tests := []struct {
		name        string
		grantee     *provider.Grantee
		wantSubject bool
	}{
		{"user grantee is checked", userGrantee("alice"), true},
		{"group grantee has no subject", groupGrantee("students"), false},
		{"invalid grantee is denied outright", &provider.Grantee{Type: provider.GranteeType_GRANTEE_TYPE_INVALID}, false},
		{"nil grantee is denied outright", nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := vaultPermissionSubject(tt.grantee)
			if (got != nil) != tt.wantSubject {
				t.Fatalf("vaultPermissionSubject() subject = %v, want subject %v", got, tt.wantSubject)
			}
			if tt.wantSubject && got.GetUserId().GetOpaqueId() != tt.grantee.GetUserId().GetOpaqueId() {
				t.Errorf("vaultPermissionSubject() checked %q, want the grantee %q",
					got.GetUserId().GetOpaqueId(), tt.grantee.GetUserId().GetOpaqueId())
			}
		})
	}
}

// TestGranteeMayAccessVaultGroups covers the group grantees, which are decided without a VaultMode check.
func TestGranteeMayAccessVaultGroups(t *testing.T) {
	tests := []struct {
		name    string
		grantee *provider.Grantee
		want    bool
	}{
		{"group grantee is allowed", groupGrantee("students"), true},
		{"group grantee without id is denied", &provider.Grantee{Type: provider.GranteeType_GRANTEE_TYPE_GROUP}, false},
		{"invalid grantee is denied", &provider.Grantee{Type: provider.GranteeType_GRANTEE_TYPE_INVALID}, false},
		{"nil grantee is denied", nil, false},
	}

	s := &svc{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.granteeMayAccessVault(context.Background(), tt.grantee)
			if err != nil {
				t.Fatalf("granteeMayAccessVault() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("granteeMayAccessVault() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestVaultPermissionGranted covers the fail-closed contract: only a definitive OK grants access.
func TestVaultPermissionGranted(t *testing.T) {
	tests := []struct {
		name    string
		status  *rpc.Status
		want    bool
		wantErr bool
	}{
		{"ok grants", &rpc.Status{Code: rpc.Code_CODE_OK}, true, false},
		{"permission denied denies", &rpc.Status{Code: rpc.Code_CODE_PERMISSION_DENIED}, false, false},
		{"internal error fails closed", &rpc.Status{Code: rpc.Code_CODE_INTERNAL}, false, true},
		{"not found fails closed", &rpc.Status{Code: rpc.Code_CODE_NOT_FOUND}, false, true},
		{"unset status fails closed", nil, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := vaultPermissionGranted(tt.status)
			if (err != nil) != tt.wantErr {
				t.Fatalf("vaultPermissionGranted() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("vaultPermissionGranted() = %v, want %v", got, tt.want)
			}
		})
	}
}
