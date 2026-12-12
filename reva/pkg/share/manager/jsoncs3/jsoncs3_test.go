// Copyright 2018-2022 CERN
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

package jsoncs3_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	gatewayv1beta1 "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	groupv1beta1 "github.com/cs3org/go-cs3apis/cs3/identity/group/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	providerv1beta1 "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	typesv1beta1 "github.com/cs3org/go-cs3apis/cs3/types/v1beta1"
	"github.com/owncloud/ocis/v2/reva/pkg/conversions"
	ctxpkg "github.com/owncloud/ocis/v2/reva/pkg/ctx"
	"github.com/owncloud/ocis/v2/reva/pkg/errtypes"
	"github.com/owncloud/ocis/v2/reva/pkg/rgrpc/status"
	"github.com/owncloud/ocis/v2/reva/pkg/rgrpc/todo/pool"
	sharespkg "github.com/owncloud/ocis/v2/reva/pkg/share"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3/sharecache"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3/shareid"
	helpers "github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3/testhelpers"
	"github.com/owncloud/ocis/v2/reva/pkg/storage/utils/metadata"
	"github.com/owncloud/ocis/v2/reva/pkg/utils"
	"github.com/owncloud/ocis/v2/reva/tests/cs3mocks/mocks"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Jsoncs3", func() {
	var (
		user1 = &userpb.User{
			Id: &userpb.UserId{
				Idp:      "https://localhost:9200",
				OpaqueId: "admin",
			},
		}
		user2 = &userpb.User{
			Id: &userpb.UserId{
				Idp:      "https://localhost:9200",
				OpaqueId: "einstein",
			},
			Groups: []string{"group1"},
		}

		sharedResource = &providerv1beta1.ResourceInfo{
			Id: &providerv1beta1.ResourceId{
				StorageId: "storageid",
				SpaceId:   "spaceid",
				OpaqueId:  "opaqueid",
			},
		}

		sharedResource2 = &providerv1beta1.ResourceInfo{
			Id: &providerv1beta1.ResourceId{
				StorageId: "storageid2",
				SpaceId:   "spaceid2",
				OpaqueId:  "opaqueid2",
			},
		}

		grantee = &userpb.User{
			Id:     user2.Id,
			Groups: []string{"users"},
		}
		grant *collaboration.ShareGrant

		groupGrant = &collaboration.ShareGrant{
			Grantee: &provider.Grantee{
				Type: provider.GranteeType_GRANTEE_TYPE_GROUP,
				Id: &provider.Grantee_GroupId{GroupId: &groupv1beta1.GroupId{
					OpaqueId: "group1",
				}},
			},
			Permissions: &collaboration.SharePermissions{
				Permissions: &providerv1beta1.ResourcePermissions{
					InitiateFileUpload: false,
				},
			},
		}
		storage metadata.Storage
		client  *mocks.GatewayAPIClient
		tmpdir  string
		m       *jsoncs3.Manager

		ctx        = ctxpkg.ContextSetUser(context.Background(), user1)
		granteeCtx = ctxpkg.ContextSetUser(context.Background(), user2)
		otherCtx   = ctxpkg.ContextSetUser(context.Background(), &userpb.User{Id: &userpb.UserId{OpaqueId: "otheruser"}})

		// helper functions
		shareBykey = func(key *collaboration.ShareKey) *collaboration.Share {
			s, err := m.GetShare(ctx, &collaboration.ShareReference{
				Spec: &collaboration.ShareReference_Key{
					Key: key,
				},
			})
			ExpectWithOffset(1, err).ToNot(HaveOccurred())
			ExpectWithOffset(1, s).ToNot(BeNil())
			return s
		}

		mockStat = func(ref *provider.Reference, info *provider.ResourceInfo) {
			client.On("Stat", mock.Anything, mock.MatchedBy(func(req *provider.StatRequest) bool {
				return utils.ResourceIDEqual(req.Ref.ResourceId, ref.ResourceId) &&
					(ref.Path == "" || req.Ref.Path == ref.Path)
			})).Return(&provider.StatResponse{
				Status: status.NewOK(ctx),
				Info:   info,
			}, nil)
		}
	)

	BeforeEach(func() {
		grant = &collaboration.ShareGrant{
			Grantee: &provider.Grantee{
				Type: provider.GranteeType_GRANTEE_TYPE_USER,
				Id:   &provider.Grantee_UserId{UserId: grantee.GetId()},
			},
			Permissions: &collaboration.SharePermissions{
				Permissions: &providerv1beta1.ResourcePermissions{
					InitiateFileUpload: false,
				},
			},
		}

		var err error
		tmpdir, err = os.MkdirTemp("", "jsoncs3-test")
		Expect(err).ToNot(HaveOccurred())

		err = os.MkdirAll(tmpdir, 0755)
		Expect(err).ToNot(HaveOccurred())

		storage, err = metadata.NewDiskStorage(tmpdir)
		Expect(err).ToNot(HaveOccurred())

		pool.RemoveSelector("GatewaySelector" + "com.owncloud.api.gateway")
		client = &mocks.GatewayAPIClient{}
		gatewaySelector := pool.GetSelector[gatewayv1beta1.GatewayAPIClient](
			"GatewaySelector",
			"com.owncloud.api.gateway",
			func(cc grpc.ClientConnInterface) gatewayv1beta1.GatewayAPIClient {
				return client
			},
		)
		m, err = jsoncs3.New(storage, gatewaySelector, 0, nil, 0)
		Expect(err).ToNot(HaveOccurred())
	})

	AfterEach(func() {
		if tmpdir != "" {
			os.RemoveAll(tmpdir)
		}
	})

	Describe("Load", func() {
		It("loads shares including state and mountpoint information", func() {

			sharesChan := make(chan *collaboration.Share)
			receivedChan := make(chan sharespkg.ReceivedShareWithUser)

			share := &collaboration.Share{
				Id:         &collaboration.ShareId{OpaqueId: "1iaeiae$vlcvlcvlc!pzbpzbpzb"},
				ResourceId: &provider.ResourceId{StorageId: "1iaeiae", SpaceId: "vlcvlcvlc", OpaqueId: "abcd"},
				Creator:    user1.GetId(),
				Grantee: &provider.Grantee{
					Type: provider.GranteeType_GRANTEE_TYPE_USER,
					Id:   &provider.Grantee_UserId{UserId: grantee.GetId()},
				},
				Permissions: &collaboration.SharePermissions{
					Permissions: &provider.ResourcePermissions{
						GetPath:              true,
						InitiateFileDownload: true,
						ListFileVersions:     true,
						ListContainer:        true,
						Stat:                 true,
					},
				},
			}

			wg := sync.WaitGroup{}
			wg.Add(2)
			go func() {
				err := m.Load(ctx, sharesChan, receivedChan)
				Expect(err).ToNot(HaveOccurred())
				wg.Done()
			}()
			go func() {
				sharesChan <- share
				close(sharesChan)
				close(receivedChan)
				wg.Done()
			}()
			wg.Wait()
			Eventually(sharesChan).Should(BeClosed())
			Eventually(receivedChan).Should(BeClosed())

			s, err := m.GetShare(ctx, &collaboration.ShareReference{Spec: &collaboration.ShareReference_Id{
				Id: share.Id,
			}})

			Expect(err).ToNot(HaveOccurred())
			Expect(s.ResourceId.OpaqueId).To(Equal(share.ResourceId.OpaqueId))
		})
	})

	Describe("Share", func() {
		It("fails if the share already exists", func() {
			_, err := m.Share(ctx, sharedResource, grant)
			Expect(err).ToNot(HaveOccurred())
			_, err = m.Share(ctx, sharedResource, grant)
			Expect(err).To(HaveOccurred())
		})

		It("creates a user share", func() {
			share, err := m.Share(ctx, sharedResource, grant)
			Expect(err).ToNot(HaveOccurred())

			Expect(share).ToNot(BeNil())
			Expect(share.ResourceId).To(Equal(sharedResource.Id))
		})

		It("creates a group share", func() {
			share, err := m.Share(ctx, sharedResource, groupGrant)
			Expect(err).ToNot(HaveOccurred())

			Expect(share).ToNot(BeNil())
			Expect(share.ResourceId).To(Equal(sharedResource.Id))
		})

		It("persists the share", func() {
			_, err := m.Share(ctx, sharedResource, grant)
			Expect(err).ToNot(HaveOccurred())

			s := shareBykey(&collaboration.ShareKey{
				ResourceId: sharedResource.Id,
				Grantee:    grant.Grantee,
			})
			Expect(s).ToNot(BeNil())

			m, err = jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
			Expect(err).ToNot(HaveOccurred())

			s = shareBykey(&collaboration.ShareKey{
				ResourceId: sharedResource.Id,
				Grantee:    grant.Grantee,
			})
			Expect(s).ToNot(BeNil())
		})
	})

	// A partial write failure must not leave a group entry
	// that has no share. Such an entry is a stale group share.
	Context("with a failing metadata write", func() {
		var (
			cs      *helpers.CountingUploadStorage
			fm      *jsoncs3.Manager
			ssid    = "storageid2:spaceid2"
			groupOf = func() map[string]struct{} {
				fresh, err := jsoncs3.New(storage, nil, 0, nil, 0) // read the state on storage
				ExpectWithOffset(1, err).ToNot(HaveOccurred())
				list, err := fresh.GroupReceivedCache.List(ctx, "group1")
				ExpectWithOffset(1, err).ToNot(HaveOccurred())
				return list[ssid].IDs
			}
		)

		BeforeEach(func() {
			cs = &helpers.CountingUploadStorage{Storage: storage}
			var err error
			fm, err = jsoncs3.New(cs, nil, 0, nil, 0)
			Expect(err).ToNot(HaveOccurred())
		})

		It("does not leave a group entry when Share cannot store the share", func() {
			cs.FailPath = "/storages/storageid2/spaceid2.json"
			_, err := fm.Share(ctx, sharedResource2, groupGrant)
			Expect(err).To(HaveOccurred())
			cs.FailPath = ""

			Expect(groupOf()).To(BeEmpty())
		})

		// The gateway removes the storage grant also when RemoveShare fails.
		// Thus Unshare must remove the share also when the grantee entry cannot be removed.
		It("removes the share when Unshare cannot update the group cache, and the next listing removes the group entry", func() {
			s, err := fm.Share(ctx, sharedResource2, groupGrant)
			Expect(err).ToNot(HaveOccurred())

			cs.FailPath = "/groups/group1/received.json"
			err = fm.Unshare(ctx, &collaboration.ShareReference{Spec: &collaboration.ShareReference_Id{Id: s.Id}})
			Expect(err).ToNot(HaveOccurred(), "the share is removed, so Unshare reports success")
			cs.FailPath = ""

			fresh, err := jsoncs3.New(storage, nil, 0, nil, 0)
			Expect(err).ToNot(HaveOccurred())
			fresh.StaleShareGracePeriod = 0 // this test checks the cleanup, not the grace period
			_, err = fresh.GetShare(ctx, &collaboration.ShareReference{Spec: &collaboration.ShareReference_Id{Id: s.Id}})
			Expect(err).To(HaveOccurred(), "the share must be gone")
			Expect(groupOf()).To(HaveKey(s.Id.OpaqueId), "the group entry stays until the next listing")

			_, err = fresh.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
			Expect(err).ToNot(HaveOccurred())
			Expect(groupOf()).ToNot(HaveKey(s.Id.OpaqueId))
		})

		It("removes the share when Unshare cannot update the received.json of the grantee", func() {
			s, err := fm.Share(ctx, sharedResource2, grant)
			Expect(err).ToNot(HaveOccurred())

			cs.FailPath = "/users/einstein/received.json"
			err = fm.Unshare(ctx, &collaboration.ShareReference{Spec: &collaboration.ShareReference_Id{Id: s.Id}})
			Expect(err).ToNot(HaveOccurred(), "the share is removed, so Unshare reports success")
			cs.FailPath = ""

			fresh, err := jsoncs3.New(storage, nil, 0, nil, 0)
			Expect(err).ToNot(HaveOccurred())
			_, err = fresh.GetShare(ctx, &collaboration.ShareReference{Spec: &collaboration.ShareReference_Id{Id: s.Id}})
			Expect(err).To(HaveOccurred(), "the share must be gone")
		})

		It("returns an error when Unshare cannot remove the share", func() {
			s, err := fm.Share(ctx, sharedResource2, groupGrant)
			Expect(err).ToNot(HaveOccurred())

			cs.FailPath = "/storages/storageid2/spaceid2.json"
			err = fm.Unshare(ctx, &collaboration.ShareReference{Spec: &collaboration.ShareReference_Id{Id: s.Id}})
			Expect(err).To(HaveOccurred(), "the share stays, so the caller must see the failure")
			cs.FailPath = ""
		})

		It("allows a new Share after a Share that could not update the group cache", func() {
			cs.FailPath = "/groups/group1/received.json"
			_, err := fm.Share(ctx, sharedResource2, groupGrant)
			Expect(err).To(HaveOccurred())
			cs.FailPath = ""

			_, err = fm.Share(ctx, sharedResource2, groupGrant)
			Expect(err).ToNot(HaveOccurred(), "the failed Share must not leave a share that blocks a new one")
		})

		It("allows a new Share after a Share that could not update created.json", func() {
			cs.FailPath = "/users/admin/created.json"
			_, err := fm.Share(ctx, sharedResource2, groupGrant)
			Expect(err).To(HaveOccurred())
			cs.FailPath = ""

			_, err = fm.Share(ctx, sharedResource2, groupGrant)
			Expect(err).ToNot(HaveOccurred(), "the failed Share must not leave a share that blocks a new one")
		})

		It("does not leave a created.json entry when Share cannot store the share", func() {
			cs.FailPath = "/storages/storageid2/spaceid2.json"
			_, err := fm.Share(ctx, sharedResource2, groupGrant)
			Expect(err).To(HaveOccurred())
			cs.FailPath = ""

			fresh, err := jsoncs3.New(storage, nil, 0, nil, 0)
			Expect(err).ToNot(HaveOccurred())
			created, err := fresh.CreatedCache.List(ctx, "admin")
			Expect(err).ToNot(HaveOccurred())
			Expect(created[ssid].IDs).To(BeEmpty())
		})
	})

	Context("with a space manager", func() {
		var (
			share *collaboration.Share

			manager = &userpb.User{
				Id: &userpb.UserId{
					Idp:      "https://localhost:9200",
					OpaqueId: "spacemanager",
				},
			}
			managerCtx context.Context
		)

		BeforeEach(func() {
			managerCtx = ctxpkg.ContextSetUser(context.Background(), manager)

			var err error
			share, err = m.Share(ctx, sharedResource, grant)
			Expect(err).ToNot(HaveOccurred())

			_, err = m.Share(ctx, &providerv1beta1.ResourceInfo{
				Id: &providerv1beta1.ResourceId{
					StorageId: "storageid",
					SpaceId:   "spaceid",
					OpaqueId:  "spaceid",
				},
			}, &collaboration.ShareGrant{
				Grantee: &providerv1beta1.Grantee{
					Type: provider.GranteeType_GRANTEE_TYPE_USER,
					Id:   &providerv1beta1.Grantee_UserId{UserId: manager.Id},
				},
				Permissions: &collaboration.SharePermissions{
					Permissions: conversions.NewManagerRole().CS3ResourcePermissions(),
				},
			})
			Expect(err).ToNot(HaveOccurred())
		})

		Describe("ListShares", func() {
			BeforeEach(func() {
				mockStat(
					&provider.Reference{ResourceId: sharedResource.Id},
					&providerv1beta1.ResourceInfo{PermissionSet: &providerv1beta1.ResourcePermissions{ListGrants: true}},
				)
			})
			It("returns the share requested by id even though it's not owned or created by the manager", func() {

				shares, err := m.ListShares(managerCtx, []*collaboration.Filter{
					{
						Type: collaboration.Filter_TYPE_RESOURCE_ID,
						Term: &collaboration.Filter_ResourceId{
							ResourceId: sharedResource.Id,
						},
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(shares).To(HaveLen(1))
				Expect(shares[0].Id).To(Equal(share.Id))
			})
		})

		Describe("Unshare", func() {
			It("removes a share created by another user when the manager has RemoveGrant permission", func() {
				mockStat(
					&provider.Reference{ResourceId: sharedResource.Id},
					&providerv1beta1.ResourceInfo{PermissionSet: &providerv1beta1.ResourcePermissions{RemoveGrant: true}},
				)

				err := m.Unshare(managerCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: share.Id.OpaqueId,
						},
					},
				})
				Expect(err).ToNot(HaveOccurred())
			})

			It("does not remove a share created by another user when the manager lacks RemoveGrant permission", func() {
				mockStat(
					&provider.Reference{ResourceId: sharedResource.Id},
					&providerv1beta1.ResourceInfo{PermissionSet: &providerv1beta1.ResourcePermissions{RemoveGrant: false}},
				)

				err := m.Unshare(managerCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: share.Id.OpaqueId,
						},
					},
				})
				Expect(err).To(HaveOccurred())
			})
		})
	})

	Context("with an existing share", func() {
		var (
			share    *collaboration.Share
			shareRef *collaboration.ShareReference
		)

		BeforeEach(func() {
			var err error
			share, err = m.Share(ctx, sharedResource, grant)
			Expect(err).ToNot(HaveOccurred())

			shareRef = &collaboration.ShareReference{
				Spec: &collaboration.ShareReference_Id{
					Id: &collaboration.ShareId{
						OpaqueId: share.Id.OpaqueId,
					},
				},
			}

		})

		Describe("GetShare", func() {
			BeforeEach(func() {
				mockStat(
					&provider.Reference{ResourceId: sharedResource.Id},
					&providerv1beta1.ResourceInfo{PermissionSet: &providerv1beta1.ResourcePermissions{ListGrants: false}},
				)
			})
			It("handles unknown ids", func() {
				s, err := m.GetShare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: "unknown-id",
						},
					},
				})
				Expect(s).To(BeNil())
				Expect(err).To(HaveOccurred())
			})

			It("handles unknown keys", func() {
				s, err := m.GetShare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Key{
						Key: &collaboration.ShareKey{
							ResourceId: &providerv1beta1.ResourceId{
								OpaqueId: "unknown",
							},
							Grantee: grant.Grantee,
						},
					},
				})
				Expect(s).To(BeNil())
				Expect(err).To(HaveOccurred())
			})

			It("considers the resource id part of the key", func() {
				s, err := m.GetShare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Key{
						Key: &collaboration.ShareKey{
							ResourceId: &providerv1beta1.ResourceId{
								StorageId: "storageid",
								SpaceId:   "spaceid",
								OpaqueId:  "unknown",
							},
							Grantee: grant.Grantee,
						},
					},
				})
				Expect(s).To(BeNil())
				Expect(err).To(HaveOccurred())
			})

			It("retrieves an existing share by id", func() {
				s, err := m.GetShare(ctx, shareRef)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).ToNot(BeNil())
				Expect(share.ResourceId).To(Equal(sharedResource.Id))
			})

			It("retrieves an existing share by key", func() {
				s := shareBykey(&collaboration.ShareKey{
					ResourceId: sharedResource.Id,
					Grantee:    grant.Grantee,
				})
				Expect(s.ResourceId).To(BeComparableTo(sharedResource.Id, protocmp.Transform()))
				Expect(s.Id.OpaqueId).To(Equal(share.Id.OpaqueId))
			})

			It("reloads the provider cache when it is outdated", func() {
				s, err := m.GetShare(ctx, shareRef)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).ToNot(BeNil())
				Expect(s.Permissions.Permissions.InitiateFileUpload).To(BeFalse())

				// Change providercache on disk
				spaces, ok := m.Cache.Providers.Load("storageid")
				Expect(ok).To(BeTrue())
				cache, ok := spaces.Spaces.Load("spaceid")
				Expect(ok).To(BeTrue())
				cache.Shares[share.Id.OpaqueId].Permissions.Permissions.InitiateFileUpload = true
				bytes, err := json.Marshal(cache)
				Expect(err).ToNot(HaveOccurred())
				Expect(storage.SimpleUpload(context.Background(), "storages/storageid/spaceid.json", bytes)).To(Succeed())
				Expect(err).ToNot(HaveOccurred())

				// Reset providercache in memory
				cache.Shares[share.Id.OpaqueId].Permissions.Permissions.InitiateFileUpload = false

				// Set local cache etag to something other then on disk
				cache.Etag = "reset1" // trigger reload
				s, err = m.GetShare(ctx, shareRef)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).ToNot(BeNil())
				Expect(s.Permissions.Permissions.InitiateFileUpload).To(BeTrue())
			})

			It("loads the cache when it doesn't have an entry", func() {
				m, err := jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
				Expect(err).ToNot(HaveOccurred())

				s, err := m.GetShare(ctx, shareRef)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).ToNot(BeNil())
			})

			It("does not return other users' shares", func() {
				s, err := m.GetShare(otherCtx, shareRef)
				Expect(err).To(HaveOccurred())
				Expect(s).To(BeNil())
			})
		})

		Describe("UnShare", func() {
			BeforeEach(func() {
				mockStat(
					&provider.Reference{ResourceId: sharedResource.Id},
					&providerv1beta1.ResourceInfo{PermissionSet: &providerv1beta1.ResourcePermissions{RemoveGrant: false}},
				)
			})
			It("does not remove shares of other users", func() {
				err := m.Unshare(otherCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: share.Id.OpaqueId,
						},
					},
				})

				Expect(err).To(HaveOccurred())
			})

			It("removes an existing share", func() {
				err := m.Unshare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: share.Id.OpaqueId,
						},
					},
				})
				Expect(err).ToNot(HaveOccurred())

				s, err := m.GetShare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Key{
						Key: &collaboration.ShareKey{
							ResourceId: sharedResource.Id,
							Grantee:    grant.Grantee,
						},
					},
				})
				Expect(err).To(HaveOccurred())
				Expect(s).To(BeNil())
			})

			It("removes an existing share from the storage", func() {
				err := m.Unshare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: share.Id.OpaqueId,
						},
					},
				})
				Expect(err).ToNot(HaveOccurred())

				m, err = jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
				Expect(err).ToNot(HaveOccurred())

				s, err := m.GetShare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Key{
						Key: &collaboration.ShareKey{
							ResourceId: sharedResource.Id,
							Grantee:    grant.Grantee,
						},
					},
				})
				Expect(err).To(HaveOccurred())
				Expect(s).To(BeNil())
			})
		})

		Describe("UpdateShare", func() {
			BeforeEach(func() {
				mockStat(
					&provider.Reference{ResourceId: sharedResource.Id},
					&providerv1beta1.ResourceInfo{PermissionSet: &providerv1beta1.ResourcePermissions{ListGrants: false}},
				)
			})
			It("does not update shares of other users", func() {
				_, err := m.UpdateShare(otherCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: share.Id.OpaqueId,
						},
					},
				}, &collaboration.SharePermissions{
					Permissions: &providerv1beta1.ResourcePermissions{
						InitiateFileUpload: true,
					},
				}, nil, nil)
				Expect(err).To(HaveOccurred())
			})

			It("updates an existing share", func() {
				s := shareBykey(&collaboration.ShareKey{
					ResourceId: sharedResource.Id,
					Grantee:    grant.Grantee,
				})
				Expect(s.GetPermissions().GetPermissions().InitiateFileUpload).To(BeFalse())

				// enhance privileges
				us, err := m.UpdateShare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: share.Id.OpaqueId,
						},
					},
				}, &collaboration.SharePermissions{
					Permissions: &providerv1beta1.ResourcePermissions{
						InitiateFileUpload: true,
					},
				}, nil, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(us).ToNot(BeNil())
				Expect(us.GetPermissions().GetPermissions().InitiateFileUpload).To(BeTrue())

				s = shareBykey(&collaboration.ShareKey{
					ResourceId: sharedResource.Id,
					Grantee:    grant.Grantee,
				})
				Expect(s.GetPermissions().GetPermissions().InitiateFileUpload).To(BeTrue())

				// reduce privileges
				us, err = m.UpdateShare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: share.Id.OpaqueId,
						},
					},
				}, &collaboration.SharePermissions{
					Permissions: &providerv1beta1.ResourcePermissions{
						InitiateFileUpload: false,
					},
				}, nil, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(us).ToNot(BeNil())
				Expect(us.GetPermissions().GetPermissions().InitiateFileUpload).To(BeFalse())

				s = shareBykey(&collaboration.ShareKey{
					ResourceId: sharedResource.Id,
					Grantee:    grant.Grantee,
				})
				Expect(s.GetPermissions().GetPermissions().InitiateFileUpload).To(BeFalse())
			})

			It("persists the change", func() {
				s := shareBykey(&collaboration.ShareKey{
					ResourceId: sharedResource.Id,
					Grantee:    grant.Grantee,
				})
				Expect(s.GetPermissions().GetPermissions().InitiateFileUpload).To(BeFalse())

				// enhance privileges
				us, err := m.UpdateShare(ctx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: &collaboration.ShareId{
							OpaqueId: share.Id.OpaqueId,
						},
					},
				}, &collaboration.SharePermissions{
					Permissions: &providerv1beta1.ResourcePermissions{
						InitiateFileUpload: true,
					},
				}, nil, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(us).ToNot(BeNil())
				Expect(us.GetPermissions().GetPermissions().InitiateFileUpload).To(BeTrue())

				m, err = jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
				Expect(err).ToNot(HaveOccurred())

				s = shareBykey(&collaboration.ShareKey{
					ResourceId: sharedResource.Id,
					Grantee:    grant.Grantee,
				})
				Expect(s.GetPermissions().GetPermissions().InitiateFileUpload).To(BeTrue())
			})

			// The injected PreconditionFailed leaves the backing etag unchanged, so the
			// resync is a NotModified no-op. These specs prove that UpdateShare does not
			// deadlock and that the update survives the retry. Re-applying the update
			// onto genuinely fresh state is covered by the providercache Update specs.
			Context("when the first persist hits a CAS conflict", func() {
				var (
					fs *helpers.ErrOnceUploadStorage
					m2 *jsoncs3.Manager
				)

				// updateShare runs UpdateShare in a goroutine so that a
				// self-deadlock fails the spec instead of hanging the suite.
				updateShare := func(ref *collaboration.ShareReference, p *collaboration.SharePermissions, updated *collaboration.Share, fieldMask *fieldmaskpb.FieldMask) (*collaboration.Share, error) {
					type result struct {
						s   *collaboration.Share
						err error
					}
					mgr, uctx := m2, ctx
					done := make(chan result, 1)
					go func() {
						s, err := mgr.UpdateShare(uctx, ref, p, updated, fieldMask)
						done <- result{s, err}
					}()
					var r result
					Eventually(done, 10*time.Second).Should(Receive(&r), "UpdateShare did not return: the CAS retry path deadlocked")
					return r.s, r.err
				}

				BeforeEach(func() {
					fs = &helpers.ErrOnceUploadStorage{Storage: storage, Err: errtypes.PreconditionFailed("injected")}
					var err error
					m2, err = jsoncs3.New(fs, nil, 0, nil, 0)
					Expect(err).ToNot(HaveOccurred())
				})

				It("retries the update without deadlocking on the space lock", func() {
					ref := &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{Id: &collaboration.ShareId{OpaqueId: share.Id.OpaqueId}},
					}
					us, err := updateShare(ref, &collaboration.SharePermissions{
						Permissions: &providerv1beta1.ResourcePermissions{InitiateFileUpload: true},
					}, nil, nil)
					Expect(err).ToNot(HaveOccurred())
					Expect(us.GetPermissions().GetPermissions().InitiateFileUpload).To(BeTrue())
					Expect(atomic.LoadInt32(&fs.Uploads)).To(Equal(int32(2)))

					// the space lock must have been released again
					s, err := m2.GetShare(ctx, ref)
					Expect(err).ToNot(HaveOccurred())
					Expect(s.GetPermissions().GetPermissions().InitiateFileUpload).To(BeTrue())

					m, err = jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
					Expect(err).ToNot(HaveOccurred())
					s = shareBykey(&collaboration.ShareKey{
						ResourceId: sharedResource.Id,
						Grantee:    grant.Grantee,
					})
					Expect(s.GetPermissions().GetPermissions().InitiateFileUpload).To(BeTrue())
				})

				It("keeps a field mask update when no share reference is given", func() {
					expiration := &typesv1beta1.Timestamp{Seconds: uint64(time.Now().Add(24 * time.Hour).Unix())}
					us, err := updateShare(nil, nil, &collaboration.Share{
						Id:         &collaboration.ShareId{OpaqueId: share.Id.OpaqueId},
						Expiration: expiration,
					}, &fieldmaskpb.FieldMask{Paths: []string{"expiration"}})
					Expect(err).ToNot(HaveOccurred())
					Expect(us.GetExpiration().GetSeconds()).To(Equal(expiration.GetSeconds()))
					Expect(us.GetPermissions()).To(BeComparableTo(share.GetPermissions(), protocmp.Transform()))

					m, err = jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
					Expect(err).ToNot(HaveOccurred())
					s := shareBykey(&collaboration.ShareKey{
						ResourceId: sharedResource.Id,
						Grantee:    grant.Grantee,
					})
					Expect(s.GetExpiration().GetSeconds()).To(Equal(expiration.GetSeconds()))
					Expect(s.GetPermissions()).To(BeComparableTo(share.GetPermissions(), protocmp.Transform()))
				})
			})
		})

		Describe("ListShares", func() {
			It("lists an existing share", func() {
				shares, err := m.ListShares(ctx, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(shares).To(HaveLen(1))

				Expect(shares[0].Id).To(Equal(share.Id))
			})

			It("syncronizes the provider cache before listing", func() {
				shares, err := m.ListShares(ctx, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(shares)).To(Equal(1))
				Expect(shares[0].Id.OpaqueId).To(Equal(share.Id.OpaqueId))
				Expect(shares[0].Permissions.Permissions.InitiateFileUpload).To(BeFalse())

				// Change providercache on disk
				spaces, ok := m.Cache.Providers.Load("storageid")
				Expect(ok).To(BeTrue())
				cache, ok := spaces.Spaces.Load("spaceid")
				Expect(ok).To(BeTrue())
				cache.Shares[share.Id.OpaqueId].Permissions.Permissions.InitiateFileUpload = true
				bytes, err := json.Marshal(cache)
				Expect(err).ToNot(HaveOccurred())
				Expect(storage.SimpleUpload(context.Background(), "storages/storageid/spaceid.json", bytes)).To(Succeed())
				Expect(err).ToNot(HaveOccurred())

				// Reset providercache in memory
				cache.Shares[share.Id.OpaqueId].Permissions.Permissions.InitiateFileUpload = false

				cache.Etag = "reset1" // trigger reload
				shares, err = m.ListShares(ctx, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(shares)).To(Equal(1))
				Expect(shares[0].Id.OpaqueId).To(Equal(share.Id.OpaqueId))
				Expect(shares[0].Permissions.Permissions.InitiateFileUpload).To(BeTrue())
			})

			It("syncronizes the share cache before listing", func() {
				shares, err := m.ListShares(ctx, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(shares)).To(Equal(1))

				// Add a second cache to the provider cache so it can be referenced
				secondShareID := "storageid" + shareid.IDDelimiter + "spaceid" + shareid.IDDelimiter + "secondshare"
				Expect(m.Cache.Add(ctx, "storageid", "spaceid", secondShareID, &collaboration.Share{
					Id:      &collaboration.ShareId{OpaqueId: secondShareID},
					Creator: user1.Id,
				})).To(Succeed())

				cache := sharecache.UserShareCache{
					Etag: "etag1",
					UserShares: map[string]*sharecache.SpaceShareIDs{
						"storageid" + shareid.IDDelimiter + "spaceid": {
							IDs: map[string]struct{}{
								shares[0].Id.OpaqueId: {},
								"storageid" + shareid.IDDelimiter + "spaceid" + shareid.IDDelimiter + "secondshare": {},
							},
						},
					},
				}
				bytes, err := json.Marshal(cache)
				Expect(err).ToNot(HaveOccurred())
				err = os.WriteFile(filepath.Join(tmpdir, "users/admin/created.json"), bytes, 0x755)
				Expect(err).ToNot(HaveOccurred())

				cc, _ := m.CreatedCache.UserShares.Load("admin")
				cc.Etag = "reset1" // trigger reload
				shares, err = m.ListShares(ctx, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(shares)).To(Equal(2))
			})

			It("filters by resource id", func() {
				shares, err := m.ListShares(ctx, []*collaboration.Filter{
					{
						Type: collaboration.Filter_TYPE_RESOURCE_ID,
						Term: &collaboration.Filter_ResourceId{
							ResourceId: &providerv1beta1.ResourceId{
								StorageId: "storageid",
								SpaceId:   "spaceid",
								OpaqueId:  "somethingelse",
							},
						},
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(shares).To(HaveLen(0))
			})
		})

		Describe("ListReceivedShares", func() {
			It("lists the received shares", func() {
				received, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(received)).To(Equal(1))
				Expect(received[0].Share.ResourceId).To(BeComparableTo(sharedResource.Id, protocmp.Transform()))
				Expect(received[0].State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))
			})

			It("syncronizes the provider cache before listing", func() {
				received, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(received)).To(Equal(1))
				Expect(received[0].Share.Permissions.Permissions.InitiateFileUpload).To(BeFalse())

				// Change providercache on disk
				spaces, ok := m.Cache.Providers.Load("storageid")
				Expect(ok).To(BeTrue())
				cache, ok := spaces.Spaces.Load("spaceid")
				Expect(ok).To(BeTrue())
				cache.Shares[share.Id.OpaqueId].Permissions.Permissions.InitiateFileUpload = true
				bytes, err := json.Marshal(cache)
				Expect(err).ToNot(HaveOccurred())
				Expect(storage.SimpleUpload(context.Background(), "storages/storageid/spaceid.json", bytes)).To(Succeed())
				Expect(err).ToNot(HaveOccurred())

				// Reset providercache in memory
				cache.Shares[share.Id.OpaqueId].Permissions.Permissions.InitiateFileUpload = false

				cache.Etag = "reset1" // trigger reload
				received, err = m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(received)).To(Equal(1))
				Expect(received[0].Share.Permissions.Permissions.InitiateFileUpload).To(BeTrue())
			})

			It("syncronizes the user received cache before listing", func() {
				m, err := jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
				Expect(err).ToNot(HaveOccurred())

				received, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(received)).To(Equal(1))
			})

			It("filters by resource id", func() {
				share2, err := m.Share(ctx, sharedResource2, grant)
				Expect(err).ToNot(HaveOccurred())

				received, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(received)).To(Equal(2))

				received, err = m.ListReceivedShares(granteeCtx, []*collaboration.Filter{
					{
						Type: collaboration.Filter_TYPE_RESOURCE_ID,
						Term: &collaboration.Filter_ResourceId{
							ResourceId: sharedResource.Id,
						},
					},
				}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(received)).To(Equal(1))
				Expect(received[0].Share.ResourceId).To(BeComparableTo(sharedResource.Id, protocmp.Transform()))
				Expect(received[0].State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))
				Expect(received[0].Share.Id).To(Equal(share.Id))

				received, err = m.ListReceivedShares(granteeCtx, []*collaboration.Filter{
					{
						Type: collaboration.Filter_TYPE_RESOURCE_ID,
						Term: &collaboration.Filter_ResourceId{
							ResourceId: sharedResource2.Id,
						},
					},
				}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(len(received)).To(Equal(1))
				Expect(received[0].Share.ResourceId).To(BeComparableTo(sharedResource2.Id, protocmp.Transform()))
				Expect(received[0].State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))
				Expect(received[0].Share.Id).To(Equal(share2.Id))
			})

			Context("with a group share", func() {
				var (
					gshare *collaboration.Share
				)

				BeforeEach(func() {
					var err error
					gshare, err = m.Share(ctx, sharedResource, groupGrant)
					Expect(err).ToNot(HaveOccurred())
				})

				It("lists the group share", func() {
					received, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
					Expect(err).ToNot(HaveOccurred())
					Expect(len(received)).To(Equal(2))
					ids := []string{}
					for _, s := range received {
						ids = append(ids, s.Share.Id.OpaqueId)
					}
					Expect(ids).To(ConsistOf(share.Id.OpaqueId, gshare.Id.OpaqueId))
				})

				It("syncronizes the group received cache before listing", func() {
					m, err := jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
					Expect(err).ToNot(HaveOccurred())

					received, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
					Expect(err).ToNot(HaveOccurred())
					Expect(len(received)).To(Equal(2))
					ids := []string{}
					for _, s := range received {
						ids = append(ids, s.Share.Id.OpaqueId)
					}
					Expect(ids).To(ConsistOf(share.Id.OpaqueId, gshare.Id.OpaqueId))
				})

				It("merges the user state with the group share", func() {
					rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(err).ToNot(HaveOccurred())

					rs.State = collaboration.ShareState_SHARE_STATE_ACCEPTED
					_, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"state"}}, nil)
					Expect(err).ToNot(HaveOccurred())

					received, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
					Expect(err).ToNot(HaveOccurred())
					Expect(len(received)).To(Equal(2))
				})

				// A stale group share is an ID in the group cache
				// that has no share in the provider cache.
				Context("with a stale group share", func() {
					var ghostID string

					BeforeEach(func() {
						// These tests check the cleanup, not the grace period.
						m.StaleShareGracePeriod = 0
						ghostID = shareid.Encode("storageid", "spaceid", "ghost")
						Expect(m.GroupReceivedCache.Add(ctx, "group1", ghostID)).To(Succeed())
					})

					// A NotFound for the space file can be temporary. Then the provider cache
					// has an empty space with no etag. A listing removes the entries only
					// after the grace period, so a temporary NotFound removes nothing.
					It("keeps all entries when the space file cannot be found for less than the grace period", func() {
						spaceFile := filepath.Join(tmpdir, "storages", "storageid", "spaceid.json")
						content, err := os.ReadFile(spaceFile)
						Expect(err).ToNot(HaveOccurred())
						Expect(os.Remove(spaceFile)).To(Succeed())

						m2, err := jsoncs3.New(storage, nil, 0, nil, 0) // cold cache, default grace period
						Expect(err).ToNot(HaveOccurred())
						_, err = m2.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
						Expect(err).ToNot(HaveOccurred())

						// the storage recovers
						Expect(os.WriteFile(spaceFile, content, 0644)).To(Succeed())

						m3, err := jsoncs3.New(storage, nil, 0, nil, 0)
						Expect(err).ToNot(HaveOccurred())
						received, err := m3.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
						Expect(err).ToNot(HaveOccurred())
						ids := []string{}
						for _, s := range received {
							ids = append(ids, s.Share.Id.OpaqueId)
						}
						Expect(ids).To(ConsistOf(share.Id.OpaqueId, gshare.Id.OpaqueId), "the user share and the group share must come back")
					})

					It("does not list the stale share", func() {
						received, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
						Expect(err).ToNot(HaveOccurred())
						ids := []string{}
						for _, s := range received {
							ids = append(ids, s.Share.Id.OpaqueId)
						}
						Expect(ids).To(ConsistOf(share.Id.OpaqueId, gshare.Id.OpaqueId))
					})

					It("removes the stale share from the group cache and persists the removal", func() {
						_, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
						Expect(err).ToNot(HaveOccurred())

						m2, err := jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
						Expect(err).ToNot(HaveOccurred())
						list, err := m2.GroupReceivedCache.List(ctx, "group1")
						Expect(err).ToNot(HaveOccurred())
						Expect(list["storageid:spaceid"].IDs).ToNot(HaveKey(ghostID))
						Expect(list["storageid:spaceid"].IDs).To(HaveKey(gshare.Id.OpaqueId), "the valid group share must stay")
					})

					It("does not upload anything on the listings after the first one", func() {
						cs := &helpers.CountingUploadStorage{Storage: storage}
						m2, err := jsoncs3.New(cs, nil, 0, nil, 0)
						Expect(err).ToNot(HaveOccurred())
						m2.StaleShareGracePeriod = 0

						_, err = m2.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
						Expect(err).ToNot(HaveOccurred())
						afterFirst := atomic.LoadInt32(&cs.Uploads)

						for i := 0; i < 3; i++ {
							_, err = m2.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
							Expect(err).ToNot(HaveOccurred())
						}
						Expect(atomic.LoadInt32(&cs.Uploads)).To(Equal(afterFirst), "a stale group share must not cause an upload on each listing")
					})

					It("removes the stale share of a user in more than one group", func() {
						// group2 has a share in another space only.
						group2Grant := &collaboration.ShareGrant{
							Grantee: &provider.Grantee{
								Type: provider.GranteeType_GRANTEE_TYPE_GROUP,
								Id:   &provider.Grantee_GroupId{GroupId: &groupv1beta1.GroupId{OpaqueId: "group2"}},
							},
							Permissions: groupGrant.Permissions,
						}
						g2share, err := m.Share(ctx, sharedResource2, group2Grant)
						Expect(err).ToNot(HaveOccurred())

						twoGroupsCtx := ctxpkg.ContextSetUser(context.Background(), &userpb.User{
							Id:     user2.Id,
							Groups: []string{"group2", "group1"},
						})
						received, err := m.ListReceivedShares(twoGroupsCtx, []*collaboration.Filter{}, nil)
						Expect(err).ToNot(HaveOccurred())
						Expect(received).To(HaveLen(3))

						list, err := m.GroupReceivedCache.List(ctx, "group1")
						Expect(err).ToNot(HaveOccurred())
						Expect(list["storageid:spaceid"].IDs).ToNot(HaveKey(ghostID))

						list, err = m.GroupReceivedCache.List(ctx, "group2")
						Expect(err).ToNot(HaveOccurred())
						Expect(list["storageid2:spaceid2"].IDs).To(HaveKey(g2share.Id.OpaqueId), "the group2 share must stay")
					})

					It("removes the stale share when the user accepted it before", func() {
						ghost := &collaboration.Share{
							Id:         &collaboration.ShareId{OpaqueId: ghostID},
							ResourceId: sharedResource.Id,
							Grantee:    groupGrant.Grantee,
						}
						Expect(m.UserReceivedStates.Add(ctx, user2.Id.OpaqueId, "storageid:spaceid", &collaboration.ReceivedShare{
							Share: ghost,
							State: collaboration.ShareState_SHARE_STATE_ACCEPTED,
						})).To(Succeed())

						_, err := m.ListReceivedShares(granteeCtx, []*collaboration.Filter{}, nil)
						Expect(err).ToNot(HaveOccurred())

						list, err := m.GroupReceivedCache.List(ctx, "group1")
						Expect(err).ToNot(HaveOccurred())
						Expect(list["storageid:spaceid"].IDs).ToNot(HaveKey(ghostID))
						state, err := m.UserReceivedStates.Get(ctx, user2.Id.OpaqueId, "storageid:spaceid", ghostID)
						Expect(err).ToNot(HaveOccurred())
						Expect(state).To(BeNil())
					})
				})
			})
		})

		Describe("GetReceivedShare", func() {
			It("gets the state", func() {
				rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: share.Id,
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))
			})

			It("syncs the cache", func() {
				m, err := jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
				Expect(err).ToNot(HaveOccurred())

				rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: share.Id,
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))
			})

			Context("with a group share", func() {
				var (
					gshare *collaboration.Share
				)

				BeforeEach(func() {
					var err error
					gshare, err = m.Share(ctx, sharedResource, groupGrant)
					Expect(err).ToNot(HaveOccurred())
				})

				It("gets the group share", func() {
					rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(err).ToNot(HaveOccurred())
					Expect(rs).ToNot(BeNil())
				})

				It("syncs the cache", func() {
					m, err := jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
					Expect(err).ToNot(HaveOccurred())

					rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(err).ToNot(HaveOccurred())
					Expect(rs).ToNot(BeNil())
				})
			})
		})

		Describe("UpdateReceivedShare", func() {
			It("updates the state", func() {
				rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: share.Id,
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))

				rs.State = collaboration.ShareState_SHARE_STATE_ACCEPTED
				rs, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"state"}}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))

				rs, err = m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: share.Id,
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))
			})

			It("updates the mountpoint", func() {
				rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: share.Id,
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.MountPoint).To(BeNil())

				rs.MountPoint = &providerv1beta1.Reference{
					Path: "newMP",
				}
				rs, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"mount_point"}}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.MountPoint.Path).To(Equal("newMP"))

				rs, err = m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: share.Id,
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.MountPoint.Path).To(Equal("newMP"))
				Expect(rs.Hidden).To(Equal(false))
			})

			It("hides the share", func() {
				rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: share.Id,
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.MountPoint).To(BeNil())

				rs.MountPoint = &providerv1beta1.Reference{
					Path: "newMP",
				}
				rs.Hidden = true

				rs, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"hidden", "mount_point"}}, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.MountPoint.Path).To(Equal("newMP"))
				Expect(rs.Hidden).To(Equal(true))

				rs, err = m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: share.Id,
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(rs.MountPoint.Path).To(Equal("newMP"))
				Expect(rs.Hidden).To(Equal(true))
			})

			It("handles invalid field masks", func() {
				rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
					Spec: &collaboration.ShareReference_Id{
						Id: share.Id,
					},
				})
				Expect(err).ToNot(HaveOccurred())

				_, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"invalid"}}, nil)
				Expect(err).To(HaveOccurred())
			})

			Context("with a group share", func() {
				var (
					gshare *collaboration.Share
				)

				BeforeEach(func() {
					var err error
					gshare, err = m.Share(ctx, sharedResource, groupGrant)
					Expect(err).ToNot(HaveOccurred())
				})

				It("updates the received group share", func() {
					rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))

					rs.State = collaboration.ShareState_SHARE_STATE_ACCEPTED
					rs, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"state"}}, nil)
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))

					rs, err = m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))
				})

				It("persists the change", func() {
					rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))

					rs.State = collaboration.ShareState_SHARE_STATE_ACCEPTED
					rs, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"state"}}, nil)
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))

					m, err := jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
					Expect(err).ToNot(HaveOccurred())

					rs, err = m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))
				})

				It("hides share and persists the change", func() {
					rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))

					rs.State = collaboration.ShareState_SHARE_STATE_ACCEPTED
					rs.Hidden = true
					rs, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"state", "hidden"}}, nil)
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))
					Expect(rs.Hidden).To(Equal(true))

					m, err := jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
					Expect(err).ToNot(HaveOccurred())

					rs, err = m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(rs.Hidden).To(Equal(true))
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))
				})

				It("hides and unhides the share and persists the change", func() {
					rs, err := m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))

					rs.State = collaboration.ShareState_SHARE_STATE_ACCEPTED
					rs.Hidden = true
					rs, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"state", "hidden"}}, nil)
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))
					Expect(rs.Hidden).To(Equal(true))

					m, err := jsoncs3.New(storage, nil, 0, nil, 0) // Reset in-memory cache
					Expect(err).ToNot(HaveOccurred())

					rs, err = m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(rs.Hidden).To(Equal(true))
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))

					rs.Hidden = false
					rs, err = m.UpdateReceivedShare(granteeCtx, rs, &fieldmaskpb.FieldMask{Paths: []string{"state", "hidden"}}, nil)
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))
					Expect(rs.Hidden).To(Equal(false))

					rs, err = m.GetReceivedShare(granteeCtx, &collaboration.ShareReference{
						Spec: &collaboration.ShareReference_Id{
							Id: gshare.Id,
						},
					})
					Expect(rs.Hidden).To(Equal(false))
					Expect(err).ToNot(HaveOccurred())
					Expect(rs.State).To(Equal(collaboration.ShareState_SHARE_STATE_ACCEPTED))
				})
			})
		})
	})
})
