package command

import (
	"context"
	"testing"

	groupv1beta1 "github.com/cs3org/go-cs3apis/cs3/identity/group/v1beta1"
	userv1beta1 "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3"
	"github.com/owncloud/reva/v2/pkg/storage/utils/metadata"
	"github.com/test-go/testify/require"
)

const (
	rebuildStorageID = "storage"
	rebuildSpaceID   = "space"
	rebuildShareID   = rebuildStorageID + ":" + rebuildSpaceID + ":share"
	rebuildSSID      = rebuildStorageID + ":" + rebuildSpaceID
)

func newRebuildManager(t *testing.T) *jsoncs3.Manager {
	t.Helper()
	storage, err := metadata.NewDiskStorage(t.TempDir())
	require.NoError(t, err)
	mgr, err := jsoncs3.New(storage, nil, 0, nil, 0)
	require.NoError(t, err)
	return mgr
}

func rebuildShare(grantee *provider.Grantee) *collaboration.Share {
	return &collaboration.Share{
		Id:         &collaboration.ShareId{OpaqueId: rebuildShareID},
		ResourceId: &provider.ResourceId{StorageId: rebuildStorageID, SpaceId: rebuildSpaceID, OpaqueId: "file"},
		Grantee:    grantee,
		Creator:    &userv1beta1.UserId{OpaqueId: "creator"},
		Owner:      &userv1beta1.UserId{OpaqueId: "creator"},
	}
}

func TestRebuildIndexesForGroupShareAddsTheShareID(t *testing.T) {
	ctx := context.Background()
	mgr := newRebuildManager(t)
	share := rebuildShare(&provider.Grantee{
		Type: provider.GranteeType_GRANTEE_TYPE_GROUP,
		Id:   &provider.Grantee_GroupId{GroupId: &groupv1beta1.GroupId{OpaqueId: "group"}},
	})

	require.Empty(t, rebuildIndexesForShare(ctx, mgr, share))

	list, err := mgr.GroupReceivedCache.List(ctx, "group")
	require.NoError(t, err)
	require.Contains(t, list, rebuildSSID)
	ids := list[rebuildSSID].IDs
	require.Contains(t, ids, rebuildShareID, "the group index must hold the share ID")
	require.NotContains(t, ids, rebuildSSID, "the group index must not hold the space ID")
}

func TestRebuildIndexesForUserShareAddsPendingState(t *testing.T) {
	ctx := context.Background()
	mgr := newRebuildManager(t)
	share := rebuildShare(&provider.Grantee{
		Type: provider.GranteeType_GRANTEE_TYPE_USER,
		Id:   &provider.Grantee_UserId{UserId: &userv1beta1.UserId{OpaqueId: "user"}},
	})

	require.Empty(t, rebuildIndexesForShare(ctx, mgr, share))

	state, err := mgr.UserReceivedStates.Get(ctx, "user", rebuildSSID, rebuildShareID)
	require.NoError(t, err)
	require.NotNil(t, state)
	require.Equal(t, collaboration.ShareState_SHARE_STATE_PENDING, state.State)

	created, err := mgr.CreatedCache.List(ctx, "creator")
	require.NoError(t, err)
	require.Contains(t, created[rebuildSSID].IDs, rebuildShareID)
}

func TestRemoveGroupIndexSpaceIDsRemovesTheIDsOfOldRuns(t *testing.T) {
	ctx := context.Background()
	storage, err := metadata.NewDiskStorage(t.TempDir())
	require.NoError(t, err)
	mgr, err := jsoncs3.New(storage, nil, 0, nil, 0)
	require.NoError(t, err)

	// An old run added the space ID. A correct run added the share ID.
	require.NoError(t, mgr.GroupReceivedCache.Add(ctx, "group", rebuildSSID))
	require.NoError(t, mgr.GroupReceivedCache.Add(ctx, "group", rebuildShareID))
	require.NoError(t, mgr.GroupReceivedCache.Add(ctx, "clean-group", rebuildShareID))

	removed, changed, errs := removeGroupIndexSpaceIDs(ctx, storage, mgr)
	require.Empty(t, errs)
	require.Equal(t, 1, removed)
	require.Equal(t, 1, changed)

	// A new manager reads the files, so the change must be on the storage.
	fresh, err := jsoncs3.New(storage, nil, 0, nil, 0)
	require.NoError(t, err)
	list, err := fresh.GroupReceivedCache.List(ctx, "group")
	require.NoError(t, err)
	require.Contains(t, list[rebuildSSID].IDs, rebuildShareID)
	require.NotContains(t, list[rebuildSSID].IDs, rebuildSSID)
	clean, err := fresh.GroupReceivedCache.List(ctx, "clean-group")
	require.NoError(t, err)
	require.Contains(t, clean[rebuildSSID].IDs, rebuildShareID)

	removed, changed, errs = removeGroupIndexSpaceIDs(ctx, storage, fresh)
	require.Empty(t, errs)
	require.Zero(t, removed, "a second run finds nothing")
	require.Zero(t, changed)
}

func TestRemoveGroupIndexSpaceIDsWithoutGroups(t *testing.T) {
	ctx := context.Background()
	storage, err := metadata.NewDiskStorage(t.TempDir())
	require.NoError(t, err)
	mgr, err := jsoncs3.New(storage, nil, 0, nil, 0)
	require.NoError(t, err)

	removed, changed, errs := removeGroupIndexSpaceIDs(ctx, storage, mgr)
	require.Empty(t, errs)
	require.Zero(t, removed)
	require.Zero(t, changed)
}
