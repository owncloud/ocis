// Copyright 2018-2021 CERN
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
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

package decomposedfs_test

import (
	"context"

	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/owncloud/ocis/v2/reva/pkg/conversions"
	ctxpkg "github.com/owncloud/ocis/v2/reva/pkg/ctx"
	"github.com/owncloud/ocis/v2/reva/pkg/errtypes"
	"github.com/owncloud/ocis/v2/reva/pkg/storage/utils/decomposedfs/node"
	"github.com/owncloud/ocis/v2/reva/pkg/storage/utils/decomposedfs/permissions/mocks"
	helpers "github.com/owncloud/ocis/v2/reva/pkg/storage/utils/decomposedfs/testhelpers"
	"github.com/stretchr/testify/mock"
)

var _ = Describe("Recycle", func() {
	var (
		env       *helpers.TestEnv
		projectID *provider.ResourceId
	)

	BeforeEach(func() {
		var err error
		env, err = helpers.NewTestEnv(nil)
		Expect(err).ToNot(HaveOccurred())
	})

	Context("with sufficient permissions", func() {
		When("a user deletes files from the same space", func() {

			BeforeEach(func() {
				// in this scenario user "25b69780-5f39-43be-a7ac-a9b9e9fe4230" has this permissions:
				registerPermissions(env.Permissions, "25b69780-5f39-43be-a7ac-a9b9e9fe4230", &provider.ResourcePermissions{
					InitiateFileUpload: true,
					Delete:             true,
					ListRecycle:        true,
					PurgeRecycle:       true,
					RestoreRecycleItem: true,
					GetQuota:           true,
				})
			})

			JustBeforeEach(func() {
				_, err := env.Fs.Delete(env.Ctx, &provider.Reference{
					ResourceId: env.SpaceRootRes,
					Path:       "/dir1/file1",
				})
				Expect(err).ToNot(HaveOccurred())

				_, err = env.Fs.Delete(env.Ctx, &provider.Reference{
					ResourceId: env.SpaceRootRes,
					Path:       "/dir1/subdir1",
				})
				Expect(err).ToNot(HaveOccurred())
			})

			It("they are stored in the same trashbin", func() {
				items, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(2))
			})

			It("they do not count towards the quota anymore", func() {
				_, used, _, err := env.Fs.GetQuota(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes})
				Expect(err).ToNot(HaveOccurred())
				Expect(used).To(Equal(uint64(0)))
			})

			It("they can be permanently deleted by this user", func() {
				// mock call to blobstore
				env.Blobstore.On("Delete", mock.Anything).Return(nil).Times(2)

				items, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(2))

				err = env.Fs.PurgeRecycleItem(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "")
				Expect(err).ToNot(HaveOccurred())

				err = env.Fs.PurgeRecycleItem(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, items[1].Key, "")
				Expect(err).ToNot(HaveOccurred())

				items, err = env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(0))
			})

			It("they can be restored", func() {
				env.Blobstore.On("Delete", mock.Anything).Return(nil).Times(2)

				items, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(2))

				_, err = env.Fs.RestoreRecycleItem(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "", nil)
				Expect(err).ToNot(HaveOccurred())

				items, err = env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(1))
			})

			It("restoring an already restored item returns not found", func() {
				env.Blobstore.On("Delete", mock.Anything).Return(nil).Times(2)

				items, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(2))

				_, err = env.Fs.RestoreRecycleItem(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "", nil)
				Expect(err).ToNot(HaveOccurred())

				_, err = env.Fs.RestoreRecycleItem(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "", nil)
				Expect(err).To(HaveOccurred())
				_, ok := err.(errtypes.IsNotFound)
				Expect(ok).To(BeTrue(), "expected errtypes.NotFound, got %T: %v", err, err)
			})
		})

		When("two users delete files from the same space", func() {
			var ctx context.Context

			BeforeEach(func() {
				ctx = ctxpkg.ContextSetUser(context.Background(), &userpb.User{
					Id: &userpb.UserId{
						Idp:      "anotheridp",
						OpaqueId: "anotheruserid",
						Type:     userpb.UserType_USER_TYPE_PRIMARY,
					},
					Username: "anotherusername",
				})

				// in this scenario user "25b69780-5f39-43be-a7ac-a9b9e9fe4230" has this permissions:
				registerPermissions(env.Permissions, "25b69780-5f39-43be-a7ac-a9b9e9fe4230", &provider.ResourcePermissions{
					InitiateFileUpload: true,
					Delete:             true,
					ListRecycle:        true,
					PurgeRecycle:       true,
					RestoreRecycleItem: true,
				})

				// and user "anotheruserid" has the same permissions:
				registerPermissions(env.Permissions, "anotheruserid", &provider.ResourcePermissions{
					InitiateFileUpload: true,
					Delete:             true,
					ListRecycle:        true,
					PurgeRecycle:       true,
					RestoreRecycleItem: true,
				})
			})

			JustBeforeEach(func() {
				_, err := env.Fs.Delete(env.Ctx, &provider.Reference{
					ResourceId: env.SpaceRootRes,
					Path:       "/dir1/file1",
				})
				Expect(err).ToNot(HaveOccurred())

				_, err = env.Fs.Delete(ctx, &provider.Reference{
					ResourceId: env.SpaceRootRes,
					Path:       "/dir1/subdir1",
				})
				Expect(err).ToNot(HaveOccurred())

			})

			It("they are stored in the same trashbin (for both users)", func() {
				itemsA, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(itemsA)).To(Equal(2))
				itemsB, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(itemsB)).To(Equal(2))
				Expect(itemsA).To(ConsistOf(itemsB))
			})

			It("they can be permanently deleted by the other user", func() {
				env.Blobstore.On("Delete", mock.Anything).Return(nil).Times(2)

				items, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(2))

				// pick correct ctx
				var ctx1, ctx2 context.Context
				switch items[0].Type {
				case provider.ResourceType_RESOURCE_TYPE_FILE:
					ctx1 = env.Ctx
					ctx2 = ctx
				case provider.ResourceType_RESOURCE_TYPE_CONTAINER:
					ctx1 = ctx
					ctx2 = env.Ctx
				}

				err = env.Fs.PurgeRecycleItem(ctx1, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "")
				Expect(err).ToNot(HaveOccurred())

				err = env.Fs.PurgeRecycleItem(ctx2, &provider.Reference{ResourceId: env.SpaceRootRes}, items[1].Key, "")
				Expect(err).ToNot(HaveOccurred())

				items, err = env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(0))
			})

			It("they can be restored by the other user", func() {
				env.Blobstore.On("Delete", mock.Anything).Return(nil).Times(2)

				items, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(2))

				// pick correct ctx
				var ctx1, ctx2 context.Context
				switch items[0].Type {
				case provider.ResourceType_RESOURCE_TYPE_FILE:
					ctx1 = env.Ctx
					ctx2 = ctx
				case provider.ResourceType_RESOURCE_TYPE_CONTAINER:
					ctx1 = ctx
					ctx2 = env.Ctx
				}

				_, err = env.Fs.RestoreRecycleItem(ctx1, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "", nil)
				Expect(err).ToNot(HaveOccurred())

				_, err = env.Fs.RestoreRecycleItem(ctx2, &provider.Reference{ResourceId: env.SpaceRootRes}, items[1].Key, "", nil)
				Expect(err).ToNot(HaveOccurred())

				items, err = env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(0))
			})
		})

		When("a user deletes files from different spaces", func() {
			BeforeEach(func() {
				var err error
				projectID, err = env.CreateTestStorageSpace("project", &provider.Quota{QuotaMaxBytes: 2000})
				Expect(err).ToNot(HaveOccurred())
				Expect(projectID).ToNot(BeNil())

				// in this scenario user "25b69780-5f39-43be-a7ac-a9b9e9fe4230" has this permissions:
				registerPermissions(env.Permissions, "25b69780-5f39-43be-a7ac-a9b9e9fe4230", &provider.ResourcePermissions{
					Stat:               true,
					InitiateFileUpload: true,
					Delete:             true,
					ListRecycle:        true,
					PurgeRecycle:       true,
					RestoreRecycleItem: true,
					GetQuota:           true,
				})
			})

			JustBeforeEach(func() {
				_, err := env.Fs.Delete(env.Ctx, &provider.Reference{
					ResourceId: env.SpaceRootRes,
					Path:       "/dir1/file1",
				})
				Expect(err).ToNot(HaveOccurred())

				_, err = env.Fs.Delete(env.Ctx, &provider.Reference{
					ResourceId: projectID,
					Path:       "/dir1/file1",
				})
				Expect(err).ToNot(HaveOccurred())
			})

			It("they are stored in different trashbins", func() {
				items, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(1))
				recycled1 := items[0]

				items, err = env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: projectID}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(1))
				recycled2 := items[0]

				Expect(recycled1).ToNot(Equal(recycled2))
			})

			It("they can excess the spaces quota if restored", func() {
				items, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: projectID}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(1))

				// use up 2000 byte quota
				_, err = env.CreateTestFile("largefile", "largefile-blobid", projectID.OpaqueId, projectID.SpaceId, 2000)
				Expect(err).ToNot(HaveOccurred())

				_, err = env.Fs.RestoreRecycleItem(env.Ctx, &provider.Reference{ResourceId: projectID}, items[0].Key, "", nil)
				Expect(err).ToNot(HaveOccurred())

				max, used, remaining, err := env.Fs.GetQuota(env.Ctx, &provider.Reference{ResourceId: projectID})
				Expect(err).ToNot(HaveOccurred())
				Expect(max).To(Equal(uint64(2000)))
				Expect(used).To(Equal(uint64(3234)))
				Expect(remaining).To(Equal(uint64(0)))
			})

		})
	})
	Context("with insufficient permissions", func() {
		When("a user who can only read from a drive", func() {
			var ctx context.Context
			BeforeEach(func() {
				ctx = ctxpkg.ContextSetUser(context.Background(), &userpb.User{
					Id: &userpb.UserId{
						Idp:      "readidp",
						OpaqueId: "readuserid",
						Type:     userpb.UserType_USER_TYPE_PRIMARY,
					},
					Username: "readusername",
				})

				// in this scenario user "25b69780-5f39-43be-a7ac-a9b9e9fe4230" has this permissions:
				registerPermissions(env.Permissions, "25b69780-5f39-43be-a7ac-a9b9e9fe4230", &provider.ResourcePermissions{
					Stat:               true,
					Delete:             true,
					ListRecycle:        true,
					PurgeRecycle:       true,
					RestoreRecycleItem: true,
					InitiateFileUpload: true,
				})

				// and user "readuserid" has this permissions:
				registerPermissions(env.Permissions, "readuserid", &provider.ResourcePermissions{
					Stat:        true,
					ListRecycle: true,
				})
			})

			It("can list the trashbin", func() {
				_, err := env.Fs.Delete(env.Ctx, &provider.Reference{
					ResourceId: env.SpaceRootRes,
					Path:       "/dir1/file1",
				})
				Expect(err).ToNot(HaveOccurred())

				items, err := env.Fs.ListRecycle(ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(1))
			})

			It("cannot delete files", func() {
				_, err := env.Fs.Delete(ctx, &provider.Reference{
					ResourceId: env.SpaceRootRes,
					Path:       "/dir1/file1",
				})
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("permission denied"))

				items, err := env.Fs.ListRecycle(ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(0))
			})

			It("cannot purge files from trashbin", func() {
				_, err := env.Fs.Delete(env.Ctx, &provider.Reference{
					ResourceId: env.SpaceRootRes,
					Path:       "/dir1/file1",
				})
				Expect(err).ToNot(HaveOccurred())

				items, err := env.Fs.ListRecycle(ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(1))

				err = env.Fs.PurgeRecycleItem(ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "")
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("permission denied"))
			})

			It("cannot restore files from trashbin", func() {
				_, err := env.Fs.Delete(env.Ctx, &provider.Reference{
					ResourceId: env.SpaceRootRes,
					Path:       "/dir1/file1",
				})
				Expect(err).ToNot(HaveOccurred())

				items, err := env.Fs.ListRecycle(ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
				Expect(err).ToNot(HaveOccurred())
				Expect(len(items)).To(Equal(1))

				_, err = env.Fs.RestoreRecycleItem(ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "", nil)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("permission denied"))
			})
		})
	})

	When("a user who cannot read from a drive", func() {
		var ctx context.Context
		BeforeEach(func() {
			ctx = ctxpkg.ContextSetUser(context.Background(), &userpb.User{
				Id: &userpb.UserId{
					Idp:      "maliciousidp",
					OpaqueId: "h-a-c-k-er",
					Type:     userpb.UserType_USER_TYPE_PRIMARY,
				},
				Username: "mrhacker",
			})

			// in this scenario user "userid" has this permissions:
			registerPermissions(env.Permissions, "25b69780-5f39-43be-a7ac-a9b9e9fe4230", &provider.ResourcePermissions{
				Stat:               true,
				Delete:             true,
				ListRecycle:        true,
				PurgeRecycle:       true,
				RestoreRecycleItem: true,
				InitiateFileUpload: true,
			})

			// and user "hacker" has no permissions:
			registerPermissions(env.Permissions, "h-a-c-k-er", &provider.ResourcePermissions{})
		})

		It("cannot delete, list, purge or restore", func() {
			_, err := env.Fs.Delete(ctx, &provider.Reference{
				ResourceId: env.SpaceRootRes,
				Path:       "/dir1/file1",
			})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not found"))

			_, err = env.Fs.Delete(env.Ctx, &provider.Reference{
				ResourceId: env.SpaceRootRes,
				Path:       "/dir1/file1",
			})
			Expect(err).ToNot(HaveOccurred())

			_, err = env.Fs.ListRecycle(ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not found"))

			items, err := env.Fs.ListRecycle(env.Ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, "", "")
			Expect(err).ToNot(HaveOccurred())
			Expect(len(items)).To(Equal(1))

			err = env.Fs.PurgeRecycleItem(ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not found"))

			_, err = env.Fs.RestoreRecycleItem(ctx, &provider.Reference{ResourceId: env.SpaceRootRes}, items[0].Key, "", nil)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not found"))
		})
	})

	When("a space viewer lists the trash bin", func() {
		const viewerID = "viewerid"
		var viewerCtx context.Context

		// addViewer stores a space member grant for the viewer the same way the web UI does
		addViewer := func(perms *provider.ResourcePermissions) {
			err := env.Fs.AddGrant(env.Ctx, &provider.Reference{ResourceId: projectID}, &provider.Grant{
				Grantee: &provider.Grantee{
					Type: provider.GranteeType_GRANTEE_TYPE_USER,
					Id:   &provider.Grantee_UserId{UserId: &userpb.UserId{OpaqueId: viewerID}},
				},
				Permissions: perms,
			})
			Expect(err).ToNot(HaveOccurred())
		}

		BeforeEach(func() {
			var err error
			projectID, err = env.CreateTestStorageSpace("project", nil)
			Expect(err).ToNot(HaveOccurred())

			// the owner may delete files and add members
			registerPermissions(env.Permissions, "25b69780-5f39-43be-a7ac-a9b9e9fe4230", &provider.ResourcePermissions{
				Stat:               true,
				AddGrant:           true,
				Delete:             true,
				ListRecycle:        true,
				RestoreRecycleItem: true,
				PurgeRecycle:       true,
			})

			// the viewer's permissions are assembled by the real permission code
			// from the grant stored on the space root
			realPermissions := node.NewPermissions(env.Lookup)
			isViewer := mock.MatchedBy(func(ctx context.Context) bool {
				return ctxpkg.ContextMustGetUser(ctx).GetId().GetOpaqueId() == viewerID
			})
			env.Permissions.On("AssemblePermissions", isViewer, mock.Anything).Return(realPermissions.AssemblePermissions)
			env.Permissions.On("AssembleTrashPermissions", isViewer, mock.Anything).Return(realPermissions.AssembleTrashPermissions)

			viewerCtx = ctxpkg.ContextSetUser(context.Background(), &userpb.User{
				Id: &userpb.UserId{
					Idp:      "viewidp",
					OpaqueId: viewerID,
					Type:     userpb.UserType_USER_TYPE_PRIMARY,
				},
				Username: "viewer",
			})

			_, err = env.Fs.Delete(env.Ctx, &provider.Reference{ResourceId: projectID, Path: "/dir1/file1"})
			Expect(err).ToNot(HaveOccurred())
		})

		It("is denied", func() {
			addViewer(conversions.NewSpaceViewerRole().CS3ResourcePermissions())

			_, err := env.Fs.ListRecycle(viewerCtx, &provider.Reference{ResourceId: projectID}, "", "")
			Expect(err).To(HaveOccurred())
			Expect(err).To(BeAssignableToTypeOf(errtypes.PermissionDenied("")))
		})

		It("is allowed with a grant stored before the role lost the trash bin access", func() {
			oldViewer := conversions.NewSpaceViewerRole().CS3ResourcePermissions()
			oldViewer.ListRecycle = true
			addViewer(oldViewer)

			items, err := env.Fs.ListRecycle(viewerCtx, &provider.Reference{ResourceId: projectID}, "", "")
			Expect(err).ToNot(HaveOccurred())
			Expect(items).To(HaveLen(1))
		})
	})
})

func registerPermissions(m *mocks.PermissionsChecker, uid string, exp *provider.ResourcePermissions) {
	p := &provider.ResourcePermissions{}
	if exp != nil {
		p = exp
	}
	m.On("AssemblePermissions",
		mock.MatchedBy(func(ctx context.Context) bool {
			return uid == "" || ctxpkg.ContextMustGetUser(ctx).Id.OpaqueId == uid
		}),
		mock.Anything,
	).Return(p, nil)
	m.On("AssembleTrashPermissions",
		mock.MatchedBy(func(ctx context.Context) bool {
			return uid == "" || ctxpkg.ContextMustGetUser(ctx).Id.OpaqueId == uid
		}),
		mock.Anything,
	).Return(p, nil)
}
