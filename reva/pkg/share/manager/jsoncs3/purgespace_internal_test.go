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

package jsoncs3

// This file uses the internal package, because purgeSpace is not exported.

import (
	"context"
	"os"
	"sync/atomic"
	"testing"
	"time"

	groupv1beta1 "github.com/cs3org/go-cs3apis/cs3/identity/group/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	ctxpkg "github.com/owncloud/ocis/v2/reva/pkg/ctx"
	"github.com/owncloud/ocis/v2/reva/pkg/events"
	helpers "github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3/testhelpers"
	"github.com/owncloud/ocis/v2/reva/pkg/storage/utils/metadata"
	rtrace "github.com/owncloud/ocis/v2/reva/pkg/trace"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	. "github.com/onsi/gomega"
)

type purgeFixture struct {
	storage metadata.Storage
	cs      *helpers.CountingUploadStorage
	m       *Manager
	ctx     context.Context
	share   *collaboration.Share
}

// newPurgeFixture creates one group share in the space storageid$spaceid.
func newPurgeFixture(t *testing.T) *purgeFixture {
	g := NewWithT(t)

	dir, err := os.MkdirTemp("", "jsoncs3-purge")
	g.Expect(err).ToNot(HaveOccurred())
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	storage, err := metadata.NewDiskStorage(dir)
	g.Expect(err).ToNot(HaveOccurred())
	cs := &helpers.CountingUploadStorage{Storage: storage}
	m, err := New(cs, nil, 0, nil, 0)
	g.Expect(err).ToNot(HaveOccurred())

	owner := &userpb.User{Id: &userpb.UserId{OpaqueId: "admin"}}
	ctx := ctxpkg.ContextSetUser(context.Background(), owner)
	s, err := m.Share(ctx,
		&provider.ResourceInfo{
			Id:    &provider.ResourceId{StorageId: "storageid", SpaceId: "spaceid", OpaqueId: "file"},
			Owner: owner.Id,
		},
		&collaboration.ShareGrant{
			Grantee: &provider.Grantee{
				Type: provider.GranteeType_GRANTEE_TYPE_GROUP,
				Id:   &provider.Grantee_GroupId{GroupId: &groupv1beta1.GroupId{OpaqueId: "group1"}},
			},
			Permissions: &collaboration.SharePermissions{Permissions: &provider.ResourcePermissions{Stat: true}},
		})
	g.Expect(err).ToNot(HaveOccurred())

	return &purgeFixture{storage: storage, cs: cs, m: m, ctx: ctx, share: s}
}

// fresh returns a manager with empty in-memory caches, to read the state on storage.
func (f *purgeFixture) fresh(t *testing.T) *Manager {
	m, err := New(f.storage, nil, 0, nil, 0)
	NewWithT(t).Expect(err).ToNot(HaveOccurred())
	return m
}

var spaceToPurge = &provider.StorageSpaceId{OpaqueId: "storageid$spaceid"}

func TestPurgeSpaceRemovesAllEntries(t *testing.T) {
	g := NewWithT(t)
	f := newPurgeFixture(t)

	g.Expect(f.m.purgeSpace(f.ctx, spaceToPurge)).To(Succeed())

	m := f.fresh(t)
	shares, err := m.Cache.ListSpace(f.ctx, "storageid", "spaceid")
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(shares.Shares).To(BeEmpty())
	created, err := m.CreatedCache.List(f.ctx, "admin")
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(created["storageid:spaceid"].IDs).To(BeEmpty())
	group, err := m.GroupReceivedCache.List(f.ctx, "group1")
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(group["storageid:spaceid"].IDs).To(BeEmpty())
}

// The space is gone. When the group cache cannot be updated, the purge must
// still remove the created.json entry. Otherwise the creator keeps the ID forever.
func TestPurgeSpaceRemovesCreatedEntryWhenGroupRemovalFails(t *testing.T) {
	g := NewWithT(t)
	f := newPurgeFixture(t)

	f.cs.FailPath = "/groups/group1/received.json"
	_ = f.m.purgeSpace(f.ctx, spaceToPurge)
	f.cs.FailPath = ""

	created, err := f.fresh(t).CreatedCache.List(f.ctx, "admin")
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(created["storageid:spaceid"].IDs).ToNot(HaveKey(f.share.Id.OpaqueId))
}

// The purge must report each failure to the caller, with the ID of the share.
func TestPurgeSpaceReturnsTheRemovalErrors(t *testing.T) {
	g := NewWithT(t)
	f := newPurgeFixture(t)

	f.cs.FailPath = "/groups/group1/received.json"
	err := f.m.purgeSpace(f.ctx, spaceToPurge)
	f.cs.FailPath = ""

	g.Expect(err).To(HaveOccurred())
	g.Expect(err.Error()).To(ContainSubstring(f.share.Id.OpaqueId))
}

// The space is gone, so the purge must empty the provider cache also after a failure.
func TestPurgeSpacePurgesTheSpaceWhenGroupRemovalFails(t *testing.T) {
	g := NewWithT(t)
	f := newPurgeFixture(t)

	f.cs.FailPath = "/groups/group1/received.json"
	_ = f.m.purgeSpace(f.ctx, spaceToPurge)
	f.cs.FailPath = ""

	shares, err := f.fresh(t).Cache.ListSpace(f.ctx, "storageid", "spaceid")
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(shares.Shares).To(BeEmpty())
}

// The tests below send a SpaceDeleted event to ProcessEvents, as in production.
// ProcessEvents runs the purge in a goroutine.

// member is a user in group1, the grantee of the fixture share.
var member = &userpb.User{Id: &userpb.UserId{OpaqueId: "einstein"}, Groups: []string{"group1"}}

// deleteSpace sends the SpaceDeleted event and waits until the purge emptied the space.
func (f *purgeFixture) deleteSpace(t *testing.T) {
	ch := make(chan events.Event)
	go f.m.ProcessEvents(ch)
	t.Cleanup(func() { close(ch) })
	ch <- events.Event{Event: events.SpaceDeleted{ID: spaceToPurge}}

	// metadata.Disk does not write atomically, so a read during the purge can
	// see a partial file. Then the poll tries again.
	NewWithT(t).Eventually(func() (int, error) {
		m, err := New(f.storage, nil, 0, nil, 0)
		if err != nil {
			return -1, err
		}
		shares, err := m.Cache.ListSpace(f.ctx, "storageid", "spaceid")
		if err != nil {
			return -1, err
		}
		return len(shares.Shares), nil
	}, 5*time.Second, 20*time.Millisecond).Should(BeZero(), "the purge must empty the space")
	// PurgeSpace is the last write of the purge. Let the goroutine return.
	time.Sleep(100 * time.Millisecond)
}

// uploadsPerListing lists the received shares of the member n times and
// returns the number of uploads for each listing.
func (f *purgeFixture) uploadsPerListing(t *testing.T, n int) []int32 {
	g := NewWithT(t)
	ctx := ctxpkg.ContextSetUser(context.Background(), member)
	out := make([]int32, 0, n)
	for i := 0; i < n; i++ {
		before := atomic.LoadInt32(&f.cs.Uploads)
		received, err := f.m.ListReceivedShares(ctx, nil, nil)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(received).To(BeEmpty(), "the member must not see shares of the deleted space")
		out = append(out, atomic.LoadInt32(&f.cs.Uploads)-before)
	}
	return out
}

func TestSpaceDeletedEventRemovesTheGroupShares(t *testing.T) {
	g := NewWithT(t)
	f := newPurgeFixture(t)

	f.deleteSpace(t)

	group, err := f.fresh(t).GroupReceivedCache.List(f.ctx, "group1")
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(group["storageid:spaceid"].IDs).To(BeEmpty())
	g.Expect(f.uploadsPerListing(t, 3)).To(Equal([]int32{0, 0, 0}))
}

// The stale group entry that a failed purge leaves must go away on the first
// listing. Before, each listing uploaded received.json again, with no end.
func TestSpaceDeletedEventWithAFailedGroupWriteIsCleanedOnTheFirstListing(t *testing.T) {
	g := NewWithT(t)
	f := newPurgeFixture(t)
	f.m.StaleShareGracePeriod = 0 // this test checks the cleanup, not the grace period

	f.cs.FailPath = "/groups/group1/received.json"
	f.deleteSpace(t)
	f.cs.FailPath = ""

	group, err := f.fresh(t).GroupReceivedCache.List(f.ctx, "group1")
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(group["storageid:spaceid"].IDs).To(HaveKey(f.share.Id.OpaqueId), "the failed purge leaves the group entry")

	// The first listing rewrites the group file once. The next listings do no uploads.
	g.Expect(f.uploadsPerListing(t, 3)).To(Equal([]int32{1, 0, 0}))

	group, err = f.fresh(t).GroupReceivedCache.List(f.ctx, "group1")
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(group["storageid:spaceid"].IDs).To(BeEmpty())
}

// A SpaceDeleted event has no request. The spans of the purge must still reach
// the default tracer provider.
func TestSpaceDeletedEventRecordsTheSpansOfThePurge(t *testing.T) {
	g := NewWithT(t)
	rec := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	rtrace.SetDefaultTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	f := newPurgeFixture(t)
	f.deleteSpace(t)

	names := map[string]bool{}
	for _, s := range rec.Ended() {
		names[s.Name()] = true
	}
	g.Expect(names).To(HaveKey("initialize"))
	g.Expect(names).To(HaveKey("Grab lock"), "the spans of the caches must be recorded")
}
