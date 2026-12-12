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

package receivedsharecache_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	"github.com/owncloud/ocis/v2/reva/pkg/errtypes"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3/receivedsharecache"
	helpers "github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3/testhelpers"
	"github.com/owncloud/ocis/v2/reva/pkg/storage/utils/metadata"
	"github.com/owncloud/ocis/v2/reva/pkg/storage/utils/metadata/mocks"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Cache", func() {
	var (
		c       receivedsharecache.Cache
		storage metadata.Storage

		userID  = "user"
		spaceID = "spaceid"
		shareID = "storageid$spaceid!share1"
		share   = &collaboration.Share{
			Id: &collaboration.ShareId{
				OpaqueId: shareID,
			},
		}
		ctx    context.Context
		tmpdir string
	)

	BeforeEach(func() {
		ctx = context.Background()

		var err error
		tmpdir, err = os.MkdirTemp("", "providercache-test")
		Expect(err).ToNot(HaveOccurred())

		err = os.MkdirAll(tmpdir, 0755)
		Expect(err).ToNot(HaveOccurred())

		disk, err := metadata.NewDiskStorage(tmpdir)
		Expect(err).ToNot(HaveOccurred())
		storage = &fullDownloadStorage{Storage: disk}

		c = receivedsharecache.New(storage, 0*time.Second)
		Expect(&c).ToNot(BeNil())
	})

	AfterEach(func() {
		if tmpdir != "" {
			os.RemoveAll(tmpdir)
		}
	})

	Describe("List", func() {
		Context("when no cache file exists yet", func() {
			It("returns empty spaces", func() {
				spaces, err := c.List(ctx, userID)
				Expect(err).ToNot(HaveOccurred())
				Expect(spaces).To(BeEmpty())
			})

			// Each listing of a user without received shares gets this NotFound.
			// The NotFound must not cause more storage calls, for example a
			// lookup in the trash.
			It("makes no storage call after the NotFound download", func() {
				st := mocks.NewStorage(GinkgoT())
				st.EXPECT().Download(mock.Anything, mock.Anything).Return(nil, errtypes.NotFound("received.json")).Once()
				c2 := receivedsharecache.New(st, 0*time.Second)

				spaces, err := c2.List(ctx, userID)
				Expect(err).ToNot(HaveOccurred())
				Expect(spaces).To(BeEmpty())
			})

			It("retries a transient error on the initial sync instead of failing immediately", func() {
				fs := &flakyTooEarlyDownloadStorage{Storage: storage, failures: 3}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				_, err := c2.List(ctx, userID)
				Expect(err).ToNot(HaveOccurred())
			})

			It("fails fast on a permanent InternalError on cold-start sync instead of burning the retry budget", func() {
				fs := &alwaysFailDownloadStorage{Storage: storage, downloadErr: errtypes.InternalError("http 401: unauthorized")}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				_, err := c2.List(ctx, userID)
				Expect(err).To(HaveOccurred())
				Expect(atomic.LoadInt32(&fs.downloads)).To(Equal(int32(1)), "a permanent error must not be retried, mirroring retryPersist's own InternalError handling")
			})

			It("succeeds even when the underlying storage would refuse a write (read must not require write permission)", func() {
				ps := &alwaysFailUploadStorage{Storage: storage, err: errtypes.PermissionDenied("injected")}
				c2 := receivedsharecache.New(ps, 0*time.Second)

				spaces, err := c2.List(ctx, userID)
				Expect(err).ToNot(HaveOccurred())
				Expect(spaces).To(BeEmpty())
				Expect(atomic.LoadInt32(&ps.uploads)).To(Equal(int32(0)), "a pure read must never call Upload")
			})

			It("is readable by a fresh cache instance after first call", func() {
				_, err := c.List(ctx, userID)
				Expect(err).ToNot(HaveOccurred())

				// a new cache instance must be able to read the bootstrapped file
				c2 := receivedsharecache.New(storage, 0*time.Second)
				spaces, err := c2.List(ctx, userID)
				Expect(err).ToNot(HaveOccurred())
				Expect(spaces).To(BeEmpty())
			})

			It("allows adding a share after bootstrap", func() {
				_, err := c.List(ctx, userID)
				Expect(err).ToNot(HaveOccurred())

				rs := &collaboration.ReceivedShare{
					Share: share,
					State: collaboration.ShareState_SHARE_STATE_PENDING,
				}
				Expect(c.Add(ctx, userID, spaceID, rs)).To(Succeed())

				spaces, err := c.List(ctx, userID)
				Expect(err).ToNot(HaveOccurred())
				Expect(spaces[spaceID].States).To(HaveKey(shareID))
			})
		})
	})

	Describe("Add", func() {
		// A failed upload does not change the etag. The next sync then gets
		// NotModified and keeps the memory state. The memory state must not
		// have the new state, or this pod shows a state that is not in the file.
		It("reads the file again after a failed upload", func() {
			Expect(c.Add(ctx, userID, spaceID, &collaboration.ReceivedShare{
				Share: &collaboration.Share{Id: &collaboration.ShareId{OpaqueId: "s1"}},
				State: collaboration.ShareState_SHARE_STATE_PENDING,
			})).To(Succeed())
			fs := &helpers.ErrOnceUploadStorage{Storage: &helpers.NotModifiedStorage{Storage: storage}, Err: errtypes.PermissionDenied("injected")}
			c2 := receivedsharecache.New(fs, 0*time.Second)
			_, err := c2.List(ctx, userID)
			Expect(err).ToNot(HaveOccurred())

			Expect(c2.Add(ctx, userID, spaceID, &collaboration.ReceivedShare{
				Share: &collaboration.Share{Id: &collaboration.ShareId{OpaqueId: "s1"}},
				State: collaboration.ShareState_SHARE_STATE_ACCEPTED,
			})).ToNot(Succeed())

			st, err := c2.Get(ctx, userID, spaceID, "s1")
			Expect(err).ToNot(HaveOccurred())
			Expect(st.State).To(Equal(collaboration.ShareState_SHARE_STATE_PENDING))
		})

		It("adds an entry", func() {
			rs := &collaboration.ReceivedShare{
				Share: share,
				State: collaboration.ShareState_SHARE_STATE_PENDING,
			}
			err := c.Add(ctx, userID, spaceID, rs)
			Expect(err).ToNot(HaveOccurred())

			s, err := c.Get(ctx, userID, spaceID, shareID)
			Expect(err).ToNot(HaveOccurred())
			Expect(s).ToNot(BeNil())
		})

		It("persists the new entry", func() {
			rs := &collaboration.ReceivedShare{
				Share: share,
				State: collaboration.ShareState_SHARE_STATE_PENDING,
			}
			err := c.Add(ctx, userID, spaceID, rs)
			Expect(err).ToNot(HaveOccurred())

			c = receivedsharecache.New(storage, 0*time.Second)
			s, err := c.Get(ctx, userID, spaceID, shareID)
			Expect(err).ToNot(HaveOccurred())
			Expect(s).ToNot(BeNil())
		})
	})

	Describe("Remove for a user without received.json", func() {
		// A user who only has group shares has no received.json.
		// A cleanup of a stale group share must not create the file.
		It("does not create received.json", func() {
			cs := &helpers.CountingUploadStorage{Storage: storage}
			c2 := receivedsharecache.New(cs, 0*time.Second)

			Expect(c2.Remove(ctx, "groupsonly", spaceID, shareID)).To(Succeed())
			Expect(atomic.LoadInt32(&cs.Uploads)).To(Equal(int32(0)))
			_, err := os.Stat(filepath.Join(tmpdir, "users", "groupsonly", "received.json"))
			Expect(os.IsNotExist(err)).To(BeTrue(), "received.json must not exist")
		})
	})

	// Many shares of one user in one space go with one upload.
	Describe("RemoveMany", func() {
		BeforeEach(func() {
			for _, id := range []string{"s1", "s2", "s3"} {
				Expect(c.Add(ctx, userID, spaceID, &collaboration.ReceivedShare{
					Share: &collaboration.Share{Id: &collaboration.ShareId{OpaqueId: id}},
					State: collaboration.ShareState_SHARE_STATE_PENDING,
				})).To(Succeed())
			}
		})

		It("removes the given shares with one upload", func() {
			cs := &helpers.CountingUploadStorage{Storage: storage}
			c2 := receivedsharecache.New(cs, 0*time.Second)

			Expect(c2.RemoveMany(ctx, userID, spaceID, []string{"s1", "s2", "unknown"})).To(Succeed())
			Expect(atomic.LoadInt32(&cs.Uploads)).To(Equal(int32(1)))

			fresh := receivedsharecache.New(storage, 0*time.Second)
			for id, want := range map[string]bool{"s1": false, "s2": false, "s3": true} {
				st, err := fresh.Get(ctx, userID, spaceID, id)
				Expect(err).ToNot(HaveOccurred())
				Expect(st != nil).To(Equal(want), id)
			}
		})

		It("does not upload when none of the shares is in the space", func() {
			cs := &helpers.CountingUploadStorage{Storage: storage}
			c2 := receivedsharecache.New(cs, 0*time.Second)

			Expect(c2.RemoveMany(ctx, userID, spaceID, []string{"unknown1", "unknown2"})).To(Succeed())
			Expect(atomic.LoadInt32(&cs.Uploads)).To(Equal(int32(0)))
		})

		// A failed upload does not change the etag. The resync then gets
		// NotModified and keeps the memory state. The memory state must still
		// have the shares, or the next attempt finds nothing to remove, does not
		// upload, and reports success.
		It("removes the shares after a transient upload error", func() {
			fs := &helpers.ErrOnceUploadStorage{Storage: &helpers.NotModifiedStorage{Storage: storage}, Err: status.Error(codes.Unavailable, "injected")}
			c2 := receivedsharecache.New(fs, 0*time.Second)
			_, err := c2.List(ctx, userID)
			Expect(err).ToNot(HaveOccurred())

			Expect(c2.RemoveMany(ctx, userID, spaceID, []string{"s1", "s2", "s3"})).To(Succeed())
			Expect(atomic.LoadInt32(&fs.Uploads)).To(Equal(int32(2)), "one failed upload, one retry")

			fresh := receivedsharecache.New(storage, 0*time.Second)
			for _, id := range []string{"s1", "s2", "s3"} {
				st, err := fresh.Get(ctx, userID, spaceID, id)
				Expect(err).ToNot(HaveOccurred())
				Expect(st).To(BeNil(), id)
			}
		})

		It("removes the shares on a retry after a failed upload", func() {
			fs := &helpers.ErrOnceUploadStorage{Storage: &helpers.NotModifiedStorage{Storage: storage}, Err: errtypes.PermissionDenied("injected")}
			c2 := receivedsharecache.New(fs, 0*time.Second)
			_, err := c2.List(ctx, userID)
			Expect(err).ToNot(HaveOccurred())

			Expect(c2.RemoveMany(ctx, userID, spaceID, []string{"s1", "s2", "s3"})).ToNot(Succeed())
			Expect(c2.RemoveMany(ctx, userID, spaceID, []string{"s1", "s2", "s3"})).To(Succeed())

			fresh := receivedsharecache.New(storage, 0*time.Second)
			for _, id := range []string{"s1", "s2", "s3"} {
				st, err := fresh.Get(ctx, userID, spaceID, id)
				Expect(err).ToNot(HaveOccurred())
				Expect(st).To(BeNil(), id)
			}
		})
	})

	Describe("retryPersist's post-failure resync", func() {
		It("does not perform a redundant bootstrap upload when no file exists yet", func() {
			fs := &helpers.ErrOnceUploadStorage{Storage: storage, Err: errtypes.Aborted("injected")}
			c2 := receivedsharecache.New(fs, 0*time.Second)

			// Add, not Remove: a Remove of an unknown share does not upload.
			err := c2.Add(ctx, userID, spaceID, &collaboration.ReceivedShare{Share: share, State: collaboration.ShareState_SHARE_STATE_PENDING})
			Expect(err).ToNot(HaveOccurred())
			// 1 forced failure + 1 real write; no extra bootstrap upload from the resync in between.
			Expect(atomic.LoadInt32(&fs.Uploads)).To(Equal(int32(2)))
		})
	})

	Describe("with an existing entry", func() {
		BeforeEach(func() {
			rs := &collaboration.ReceivedShare{
				Share: share,
				State: collaboration.ShareState_SHARE_STATE_PENDING,
			}
			Expect(c.Add(ctx, userID, spaceID, rs)).To(Succeed())
		})

		Describe("Get", func() {
			It("handles unknown users", func() {
				s, err := c.Get(ctx, "something", spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).To(BeNil())
			})

			It("handles unknown spaces", func() {
				s, err := c.Get(ctx, userID, "something", shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).To(BeNil())
			})

			It("handles unknown shares", func() {
				s, err := c.Get(ctx, userID, spaceID, "something")
				Expect(err).ToNot(HaveOccurred())
				Expect(s).To(BeNil())
			})

			It("gets the entry", func() {
				s, err := c.Get(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).ToNot(BeNil())
			})

			It("retries a raw gRPC transient error on the resync path like it does on persist", func() {
				fs := &helpers.ErrOnceDownloadStorage{Storage: storage, Err: status.Error(codes.Unavailable, "backend temporarily unavailable")}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				_, err := c2.Get(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(atomic.LoadInt32(&fs.Downloads)).To(Equal(int32(2)))
			})

			It("fails fast on a non-transient Download error instead of retrying", func() {
				fs := &helpers.ErrOnceDownloadStorage{Storage: storage, Err: errtypes.PermissionDenied("injected")}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				_, err := c2.Get(ctx, userID, spaceID, shareID)
				Expect(err).To(HaveOccurred())
				Expect(atomic.LoadInt32(&fs.Downloads)).To(Equal(int32(1)))
			})

		})

		Describe("Remove", func() {
			It("removes the entry", func() {
				err := c.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())

				s, err := c.Get(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).To(BeNil())
			})

			// ListReceivedShares calls Remove for stale group shares.
			// Their IDs are not in received.json, so each upload was a byte-identical rewrite.
			It("does not upload when the share is not in the space", func() {
				cs := &helpers.CountingUploadStorage{Storage: storage}
				c2 := receivedsharecache.New(cs, 0*time.Second)

				Expect(c2.Remove(ctx, userID, spaceID, "storageid:spaceid:unknown")).To(Succeed())
				Expect(atomic.LoadInt32(&cs.Uploads)).To(Equal(int32(0)))

				s, err := c2.Get(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).ToNot(BeNil(), "the other entry must stay")
			})

			It("does not upload when the space is not in the cache", func() {
				cs := &helpers.CountingUploadStorage{Storage: storage}
				c2 := receivedsharecache.New(cs, 0*time.Second)

				Expect(c2.Remove(ctx, userID, "otherspace", shareID)).To(Succeed())
				Expect(atomic.LoadInt32(&cs.Uploads)).To(Equal(int32(0)))
			})

			It("persists the removal", func() {
				err := c.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())

				c = receivedsharecache.New(storage, 0*time.Second)
				s, err := c.Get(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).To(BeNil())
			})

			It("recovers when the backing file was deleted externally (space reprovisioned)", func() {
				// c already holds stale state from the BeforeEach Add.
				// Simulate an admin/backup wiping received.json out from under it.
				Expect(os.Remove(filepath.Join(tmpdir, "users", userID, "received.json"))).To(Succeed())

				err := c.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred(), "sync's NotFound must discard the stale snapshot so persist can bootstrap-recreate the file")
			})

			It("keeps List/Get usable on the same instance right after the backing file is found missing", func() {
				Expect(os.Remove(filepath.Join(tmpdir, "users", userID, "received.json"))).To(Succeed())

				spaces, err := c.List(ctx, userID)
				Expect(err).ToNot(HaveOccurred())
				Expect(spaces).To(BeEmpty())

				s, err := c.Get(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(s).To(BeNil())
			})

			It("returns context.Canceled immediately when ctx is already canceled", func() {
				as := &alwaysFailUploadStorage{Storage: storage, err: errtypes.PreconditionFailed("injected")}
				c2 := receivedsharecache.New(as, 0*time.Second)

				canceled, cancel := context.WithCancel(ctx)
				cancel()

				err := c2.Remove(canceled, userID, spaceID, shareID)
				Expect(err).To(MatchError(context.Canceled))
				Expect(atomic.LoadInt32(&as.uploads)).To(Equal(int32(0)))
			})

			It("exits the backoff sleep when ctx is canceled", func() {
				as := &alwaysFailUploadStorage{Storage: storage, err: errtypes.PreconditionFailed("injected")}
				c2 := receivedsharecache.New(as, 0*time.Second)

				ctx2, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
				defer cancel()

				start := time.Now()
				_ = c2.Remove(ctx2, userID, spaceID, shareID)
				Expect(time.Since(start)).To(BeNumerically("<", 200*time.Millisecond))
			})

			It("returns an error when the retry budget is exhausted, never a false success", func() {
				as := &alwaysFailUploadStorage{Storage: storage, err: errtypes.PreconditionFailed("injected")}
				c2 := receivedsharecache.New(as, 0*time.Second)

				err := c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).To(HaveOccurred(), "persist never succeeded; retryPersist must not report success")
			})

			It("fails fast on a permanent InternalError instead of burning the retry budget", func() {
				// errtypes.InternalError is NewErrtypeFromHTTPStatusCode's catch-all
				// (errtypes.go default arm) for e.g. 401/500/502 -- permanent failures,
				// not just disk.go's transient flock contention.
				as := &alwaysFailUploadStorage{Storage: storage, err: errtypes.InternalError("http 401: unauthorized")}
				c2 := receivedsharecache.New(as, 0*time.Second)

				err := c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).To(HaveOccurred())
				Expect(atomic.LoadInt32(&as.uploads)).To(Equal(int32(1)), "a permanent error must not be retried")
			})

			It("succeeds within budget when contention needs more than 10 real persist attempts", func() {
				fs := &flakyAbortedStorage{Storage: storage, failures: 14}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				err := c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred(), "retryPersist gave up before exhausting a reasonable persist-attempt budget")
				Expect(atomic.LoadInt32(&fs.uploads)).To(Equal(int32(15)))
			})

			It("retries a raw gRPC Unavailable error the way CS3's Upload actually returns it", func() {
				fs := &helpers.ErrOnceUploadStorage{Storage: storage, Err: status.Error(codes.Unavailable, "backend temporarily unavailable")}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				err := c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred(), "a transient gRPC transport error must be retried, not treated as fatal")
				Expect(atomic.LoadInt32(&fs.Uploads)).To(Equal(int32(2)))
			})

			It("retries an AlreadyExists CAS conflict on persist like other transient storage errors", func() {
				fs := &helpers.ErrOnceUploadStorage{Storage: storage, Err: errtypes.AlreadyExists("injected")}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				err := c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(atomic.LoadInt32(&fs.Uploads)).To(Equal(int32(2)))
			})

			It("retries a TooEarly CAS conflict on persist like other transient storage errors", func() {
				fs := &helpers.ErrOnceUploadStorage{Storage: storage, Err: errtypes.TooEarly("injected")}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				err := c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(atomic.LoadInt32(&fs.Uploads)).To(Equal(int32(2)))
			})

			It("retries a raw gRPC DeadlineExceeded error on persist", func() {
				fs := &helpers.ErrOnceUploadStorage{Storage: storage, Err: status.Error(codes.DeadlineExceeded, "deadline exceeded")}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				err := c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(atomic.LoadInt32(&fs.Uploads)).To(Equal(int32(2)))
			})

			It("retries a raw gRPC Canceled error on persist", func() {
				fs := &helpers.ErrOnceUploadStorage{Storage: storage, Err: status.Error(codes.Canceled, "canceled")}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				err := c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(atomic.LoadInt32(&fs.Uploads)).To(Equal(int32(2)))
			})

			It("retries a raw gRPC ResourceExhausted error on persist", func() {
				fs := &helpers.ErrOnceUploadStorage{Storage: storage, Err: status.Error(codes.ResourceExhausted, "resource exhausted")}
				c2 := receivedsharecache.New(fs, 0*time.Second)

				err := c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				Expect(atomic.LoadInt32(&fs.Uploads)).To(Equal(int32(2)))
			})

			It("does not reuse stale state when the post-failure resync itself fails transiently", func() {
				fs := &flakyDownloadStorage{Storage: storage}
				c2 := receivedsharecache.New(fs, 0*time.Second)
				// warm the cache, so Remove starts with the persist attempt
				_, err := c2.Get(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				fs.calls = nil
				atomic.StoreInt32(&fs.downloads, 0)
				atomic.StoreInt32(&fs.downloadFailures, 2)

				err = c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())

				// exactly one upload before the resync, one after it recovers — never
				// interleaved with the still-failing downloads, which is what the bug did
				Expect(fs.calls).To(Equal([]string{"upload", "download", "download", "download", "upload"}))
				Expect(atomic.LoadInt32(&fs.uploads)).To(Equal(int32(2)))
				Expect(atomic.LoadInt32(&fs.downloads)).To(Equal(int32(3)))
			})

			It("gives up an endlessly-flaky resync on its own bounded budget, independent of persistAttempts", func() {
				fs := &alwaysFailDownloadStorage{Storage: storage}
				c2 := receivedsharecache.New(fs, 0*time.Second)
				// warm the cache, so Remove starts with the persist attempt
				_, err := c2.Get(ctx, userID, spaceID, shareID)
				Expect(err).ToNot(HaveOccurred())
				fs.downloadErr = errtypes.TooEarly("injected")
				fs.uploadErr = errtypes.Aborted("injected")

				err = c2.Remove(ctx, userID, spaceID, shareID)
				Expect(err).To(HaveOccurred())
				// persistFunc/Upload is only ever called once: the single real persist
				// attempt that set needsResync. You cannot safely retry a CAS write
				// against state you can't refresh, so persistAttempts correctly stays
				// at 1 -- but the resync itself must give up on its own
				// maxResyncAttemptsPerFailure budget (20) rather than consuming the
				// old shared maxIterations budget (which used to let this run to 39).
				Expect(atomic.LoadInt32(&fs.uploads)).To(Equal(int32(1)))
				Expect(atomic.LoadInt32(&fs.downloads)).To(Equal(int32(20)), "resync retries must be bounded by maxResyncAttemptsPerFailure, not the old shared iteration budget")
			})
		})
	})

	Describe("lock acquisition", func() {
		It("does not download when the context is already canceled", func() {
			bs := helpers.NewBlockingDownloadStorage(storage)
			close(bs.Release)
			c2 := receivedsharecache.New(bs, 0*time.Second)

			cctx, cancel := context.WithCancel(ctx)
			cancel()

			_, err := c2.List(cctx, userID)
			Expect(err).To(MatchError(context.Canceled))
			Expect(atomic.LoadInt32(&bs.Downloads)).To(BeZero())
		})

		It("abandons a List waiting for the user lock once the context is canceled", func() {
			bs := helpers.NewBlockingDownloadStorage(storage)
			defer close(bs.Release)
			c2 := receivedsharecache.New(bs, 0*time.Second)

			// the holder parks inside Download while holding the user lock
			go func() {
				defer GinkgoRecover()
				_, _ = c2.List(ctx, userID)
			}()
			Eventually(bs.Entered, 2*time.Second).Should(Receive())

			cctx, cancel := context.WithCancel(ctx)
			errc := make(chan error, 1)
			go func() {
				defer GinkgoRecover()
				_, err := c2.List(cctx, userID)
				errc <- err
			}()
			Consistently(errc, 100*time.Millisecond).ShouldNot(Receive(), "waiter should block while the lock is held")

			cancel()
			var err error
			Eventually(errc, 2*time.Second).Should(Receive(&err), "waiter is still parked on the user lock after its context was canceled")
			Expect(err).To(MatchError(context.Canceled))
			Expect(atomic.LoadInt32(&bs.Downloads)).To(Equal(int32(1)), "the canceled waiter must not download")
		})

		It("abandons an Add, Get, Remove or RemoveMany waiting for the user lock once the context is done", func() {
			bs := helpers.NewBlockingDownloadStorage(storage)
			defer close(bs.Release)
			c2 := receivedsharecache.New(bs, 0*time.Second)

			go func() {
				defer GinkgoRecover()
				_, _ = c2.List(ctx, userID)
			}()
			Eventually(bs.Entered, 2*time.Second).Should(Receive())

			cctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
			defer cancel()
			calls := []func() error{
				func() error {
					return c2.Add(cctx, userID, spaceID, &collaboration.ReceivedShare{Share: share})
				},
				func() error {
					_, err := c2.Get(cctx, userID, spaceID, shareID)
					return err
				},
				func() error {
					return c2.Remove(cctx, userID, spaceID, shareID)
				},
				func() error {
					return c2.RemoveMany(cctx, userID, spaceID, []string{shareID})
				},
			}
			errc := make(chan error, len(calls))
			for _, call := range calls {
				go func() {
					defer GinkgoRecover()
					errc <- call()
				}()
			}
			for range calls {
				var err error
				Eventually(errc, 2*time.Second).Should(Receive(&err), "a call is still parked on the lock after its context expired")
				Expect(err).To(MatchError(context.DeadlineExceeded))
			}
		})

		It("still serializes and succeeds for live contexts once the holder finishes", func() {
			bs := helpers.NewBlockingDownloadStorage(storage)
			c2 := receivedsharecache.New(bs, 0*time.Second)

			errc := make(chan error, 2)
			for i := 0; i < 2; i++ {
				go func() {
					defer GinkgoRecover()
					_, err := c2.List(ctx, userID)
					errc <- err
				}()
			}
			Eventually(bs.Entered, 2*time.Second).Should(Receive())
			Consistently(bs.Entered, 100*time.Millisecond).ShouldNot(Receive(), "a second Download started while the first still held the lock")
			close(bs.Release)
			Eventually(errc, 2*time.Second).Should(Receive(BeNil()))
			Eventually(errc, 2*time.Second).Should(Receive(BeNil()))
		})
	})
})

// alwaysFailUploadStorage fails every Upload with a configured error, never delegates.
type alwaysFailUploadStorage struct {
	metadata.Storage
	err     error
	uploads int32
}

func (a *alwaysFailUploadStorage) Upload(_ context.Context, _ metadata.UploadRequest) (*metadata.UploadResponse, error) {
	atomic.AddInt32(&a.uploads, 1)
	return nil, a.err
}

// flakyAbortedStorage fails Upload with a CAS conflict N times, then delegates.
type flakyAbortedStorage struct {
	metadata.Storage
	failures int32 // remaining failures before success
	uploads  int32
}

func (a *flakyAbortedStorage) Upload(ctx context.Context, req metadata.UploadRequest) (*metadata.UploadResponse, error) {
	atomic.AddInt32(&a.uploads, 1)
	if atomic.AddInt32(&a.failures, -1) >= 0 {
		return nil, errtypes.Aborted("injected")
	}
	return a.Storage.Upload(ctx, req)
}

// flakyTooEarlyDownloadStorage fails Download with TooEarly N times, then delegates.
type flakyTooEarlyDownloadStorage struct {
	metadata.Storage
	failures int32 // remaining transient failures before delegating
}

func (f *flakyTooEarlyDownloadStorage) Download(ctx context.Context, req metadata.DownloadRequest) (*metadata.DownloadResponse, error) {
	if atomic.AddInt32(&f.failures, -1) >= 0 {
		return nil, errtypes.TooEarly("injected")
	}
	return f.Storage.Download(ctx, req)
}

// flakyDownloadStorage fails the first Upload with a CAS conflict (to enter
// retryPersist's post-failure resync path), then fails the subsequent Download
// calls with InternalError downloadFailures times before delegating. It records
// the call sequence so a test can prove persistFunc/Upload is never re-invoked
// with stale state while the resync is still failing transiently.
type flakyDownloadStorage struct {
	metadata.Storage

	downloadFailures int32 // remaining transient Download failures before success
	uploads          int32
	downloads        int32

	mu    sync.Mutex
	calls []string // "upload" / "download" in call order
}

func (f *flakyDownloadStorage) Upload(ctx context.Context, req metadata.UploadRequest) (*metadata.UploadResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "upload")
	f.mu.Unlock()
	if atomic.AddInt32(&f.uploads, 1) == 1 {
		return nil, errtypes.Aborted("injected")
	}
	return f.Storage.Upload(ctx, req)
}

func (f *flakyDownloadStorage) Download(ctx context.Context, req metadata.DownloadRequest) (*metadata.DownloadResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "download")
	f.mu.Unlock()
	atomic.AddInt32(&f.downloads, 1)
	if atomic.AddInt32(&f.downloadFailures, -1) >= 0 {
		return nil, errtypes.TooEarly("injected")
	}
	return f.Storage.Download(ctx, req)
}

// alwaysFailDownloadStorage fails every Download with downloadErr, never delegating.
// If uploadErr is also set, Upload fails with that too; otherwise Upload delegates normally.
type alwaysFailDownloadStorage struct {
	metadata.Storage
	downloadErr error
	uploadErr   error
	downloads   int32
	uploads     int32
}

func (a *alwaysFailDownloadStorage) Download(ctx context.Context, req metadata.DownloadRequest) (*metadata.DownloadResponse, error) {
	if a.downloadErr == nil {
		return a.Storage.Download(ctx, req)
	}
	atomic.AddInt32(&a.downloads, 1)
	return nil, a.downloadErr
}

func (a *alwaysFailDownloadStorage) Upload(ctx context.Context, req metadata.UploadRequest) (*metadata.UploadResponse, error) {
	if a.uploadErr == nil {
		return a.Storage.Upload(ctx, req)
	}
	atomic.AddInt32(&a.uploads, 1)
	return nil, a.uploadErr
}

// fullDownloadStorage always sends the full file, even when IfNoneMatch has the
// etag of the file. The tests inject CAS conflicts while the file does not
// change. A real conflict changes the etag, so a real re-read gets the new
// file. metadata.Disk answers NotModified here, and a re-read then keeps the
// state that the failed write changed.
type fullDownloadStorage struct {
	metadata.Storage
}

// Download clears IfNoneMatch and delegates to the wrapped Storage.
func (f *fullDownloadStorage) Download(ctx context.Context, req metadata.DownloadRequest) (*metadata.DownloadResponse, error) {
	req.IfNoneMatch = nil
	return f.Storage.Download(ctx, req)
}
