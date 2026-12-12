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

package sharecache

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"time"

	backoff "github.com/cenkalti/backoff/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/exp/maps"

	"github.com/owncloud/ocis/v2/reva/pkg/appctx"
	"github.com/owncloud/ocis/v2/reva/pkg/errtypes"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3/cas"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3/keylock"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3/shareid"
	"github.com/owncloud/ocis/v2/reva/pkg/storage/utils/decomposedfs/mtimesyncedcache"
	"github.com/owncloud/ocis/v2/reva/pkg/storage/utils/metadata"
)

// name is the Tracer name used to identify this instrumentation library.
const tracerName = "sharecache"

// Cache caches the list of share ids for users/groups
// It functions as an in-memory cache with a persistence layer
// The storage is sharded by user/group
type Cache struct {
	lockMap keylock.Map

	UserShares mtimesyncedcache.Map[string, *UserShareCache]

	storage   metadata.Storage
	namespace string
	filename  string
	ttl       time.Duration
}

// UserShareCache holds the space/share map for one user
type UserShareCache struct {
	UserShares map[string]*SpaceShareIDs

	Etag string
}

// SpaceShareIDs holds the unique list of share ids for a space
type SpaceShareIDs struct {
	IDs map[string]struct{}
}

// lockUser acquires the per-user/group lock, giving up with ctx.Err() once ctx
// is done so abandoned requests don't stay parked behind a slow holder.
func (c *Cache) lockUser(ctx context.Context, userID string) (func(), error) {
	return c.lockMap.Lock(ctx, userID)
}

// lockUserTraced waits for the lock of the user or group. A "Grab lock" span,
// a child of the span in ctx, shows the wait. The caller keeps its own
// context, so the work after the wait is not a child of the lock span.
func lockUserTraced(ctx context.Context, c *Cache, userID string) (func(), error) {
	// A lock span is only useful under a recorded parent span. With tracing
	// off, the parent is never recorded, so do not pay for the span.
	if !trace.SpanFromContext(ctx).IsRecording() {
		return c.lockUser(ctx, userID)
	}
	_, span := appctx.GetTracerProvider(ctx).Tracer(tracerName).Start(ctx, "Grab lock")
	span.SetAttributes(attribute.String("cs3.userid", userID))
	unlock, err := c.lockUser(ctx, userID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
	return unlock, err
}

// New returns a new Cache instance
func New(s metadata.Storage, namespace, filename string, ttl time.Duration) Cache {
	return Cache{
		UserShares: mtimesyncedcache.Map[string, *UserShareCache]{},
		storage:    s,
		namespace:  namespace,
		filename:   filename,
		ttl:        ttl,
	}
}

// dropOnFailedUpload drops the user from memory after a failed upload that
// is not a CAS conflict. The memory state is then different from the file,
// and the etag did not change, so a sync gets NotModified and keeps it.
// After the drop, the next call reads the file. A CAS conflict syncs anyway.
// Call it with the user lock held.
func (c *Cache) dropOnFailedUpload(err error, userid string) {
	if err != nil && !cas.IsConflict(err) {
		c.UserShares.Delete(userid)
	}
}

// Add adds a share to the cache
func (c *Cache) Add(ctx context.Context, userid, shareID string) error {
	ctx, span := appctx.GetTracerProvider(ctx).Tracer(tracerName).Start(ctx, "Add")
	defer span.End()
	span.SetAttributes(attribute.String("cs3.userid", userid), attribute.String("cs3.shareid", shareID))
	unlock, err := lockUserTraced(ctx, c, userid)
	if err != nil {
		return err
	}
	defer unlock()

	if _, ok := c.UserShares.Load(userid); !ok {
		err := c.syncWithRetry(ctx, userid)
		if err != nil {
			return err
		}
	}

	storageid, spaceid, _ := shareid.Decode(shareID)
	ssid := storageid + shareid.IDDelimiter + spaceid

	persistFunc := func() error {
		c.initializeIfNeeded(userid, ssid)

		// add share id
		us, _ := c.UserShares.Load(userid)
		us.UserShares[ssid].IDs[shareID] = struct{}{}
		err := c.Persist(ctx, userid)
		// With the share in memory, this pod lists a share that is not in the file.
		c.dropOnFailedUpload(err, userid)
		return err
	}

	log := appctx.GetLogger(ctx).With().
		Str("hostname", os.Getenv("HOSTNAME")).
		Str("userID", userid).
		Str("shareID", shareID).Logger()

	err = cas.RetryPersist(ctx, 100, persistFunc,
		func() error { return c.resyncAfterConflict(ctx, userid) },
		func(err error) { log.Debug().Err(err).Msg("CAS conflict persisting added share, retrying...") },
		func(err error) {
			span.SetStatus(codes.Error, fmt.Sprintf("persisting added share failed. giving up: %s", err.Error()))
			log.Error().Err(err).Msg("persisting added share failed")
		},
		func(err error) {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			log.Error().Err(err).Msg("persisting added share failed. giving up.")
		},
	)
	if err == nil {
		span.SetStatus(codes.Ok, "")
	}
	return err
}

// Remove removes a share for the given user
func (c *Cache) Remove(ctx context.Context, userid, shareID string) error {
	return c.RemoveMany(ctx, userid, []string{shareID})
}

// RemoveMany removes the given shares of one user or group with one upload.
// The shares can be in different spaces. It does not upload when none of the
// shares is in the cache.
func (c *Cache) RemoveMany(ctx context.Context, userid string, shareIDs []string) error {
	ctx, span := appctx.GetTracerProvider(ctx).Tracer(tracerName).Start(ctx, "Remove")
	defer span.End()
	span.SetAttributes(attribute.String("cs3.userid", userid), attribute.Int("cs3.sharecount", len(shareIDs)))
	unlock, err := lockUserTraced(ctx, c, userid)
	if err != nil {
		return err
	}
	defer unlock()

	ssidOf := make(map[string]string, len(shareIDs))
	for _, shareID := range shareIDs {
		storageid, spaceid, _ := shareid.Decode(shareID)
		ssidOf[shareID] = storageid + shareid.IDDelimiter + spaceid
	}

	// When a share is not in memory, sync first. A cold or stale cache does
	// not show if the share is in the file. When all shares are in memory,
	// the CAS write in Persist detects stale state.
	for shareID, ssid := range ssidOf {
		if !c.has(userid, ssid, shareID) {
			if err := c.syncWithRetry(ctx, userid); err != nil {
				return err
			}
			break
		}
	}

	persistFunc := func() error {
		removed := false
		for shareID, ssid := range ssidOf {
			if c.has(userid, ssid, shareID) {
				us, _ := c.UserShares.Load(userid)
				delete(us.UserShares[ssid].IDs, shareID)
				// An empty space entry makes each listing read the space file again.
				if len(us.UserShares[ssid].IDs) == 0 {
					delete(us.UserShares, ssid)
				}
				removed = true
			}
		}
		if !removed {
			return nil // nothing to remove, do not upload
		}

		err := c.Persist(ctx, userid)
		// Without the shares in memory, a retry finds nothing to remove and does not upload.
		c.dropOnFailedUpload(err, userid)
		return err
	}

	log := appctx.GetLogger(ctx).With().
		Str("hostname", os.Getenv("HOSTNAME")).
		Str("userID", userid).
		Int("shareCount", len(shareIDs)).Logger()

	err = cas.RetryPersist(ctx, 100, persistFunc,
		func() error { return c.resyncAfterConflict(ctx, userid) },
		func(err error) { log.Debug().Err(err).Msg("CAS conflict persisting removed share, retrying...") },
		func(err error) {
			span.SetStatus(codes.Error, fmt.Sprintf("persisting removed share failed. giving up: %s", err.Error()))
			log.Error().Err(err).Msg("persisting removed share failed")
		},
		func(err error) {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		},
	)
	if err == nil {
		span.SetStatus(codes.Ok, "")
	}
	return err
}

// List return the list of spaces/shares for the given user/group
func (c *Cache) List(ctx context.Context, userid string) (map[string]SpaceShareIDs, error) {
	ctx, span := appctx.GetTracerProvider(ctx).Tracer(tracerName).Start(ctx, "List")
	defer span.End()
	span.SetAttributes(attribute.String("cs3.userid", userid))
	unlock, err := lockUserTraced(ctx, c, userid)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := c.syncWithRetry(ctx, userid); err != nil {
		return nil, err
	}

	r := map[string]SpaceShareIDs{}
	us, ok := c.UserShares.Load(userid)
	if !ok {
		return r, nil
	}
	if us.Etag == "" {
		// No file exists yet. Create the empty file, so the next sync gets a
		// NotModified instead of another NotFound. Only a listing does this.
		// Add writes the file anyway, and RemoveMany does not create it,
		// because it removes nothing.
		if err := c.Persist(ctx, userid); err != nil {
			log := appctx.GetLogger(ctx).With().Str("userID", userid).Logger()
			if cas.IsConflict(err) {
				// Another replica created the file. The next sync reads it.
				log.Debug().Err(err).Msg("empty share cache file already created by another writer")
			} else {
				log.Warn().Err(err).Msg("failed to create empty share cache file")
			}
		}
	}

	for ssid, cached := range us.UserShares {
		r[ssid] = SpaceShareIDs{
			IDs: maps.Clone(cached.IDs),
		}
	}
	return r, nil
}

// syncWithLock treats NotFound as a legitimately empty cache (cold-start only).
func (c *Cache) syncWithLock(ctx context.Context, userID string) error {
	return c.doSync(ctx, userID, true)
}

// Unlike syncWithLock, a NotFound here must not reset the cache -- a pending
// mutation is about to overwrite it, dropping a sibling writer's data.
func (c *Cache) resyncAfterConflict(ctx context.Context, userID string) error {
	return c.doSync(ctx, userID, false)
}

func (c *Cache) doSync(ctx context.Context, userID string, resetOnNotFound bool) error {
	ctx, span := appctx.GetTracerProvider(ctx).Tracer(tracerName).Start(ctx, "Sync")
	defer span.End()
	span.SetAttributes(attribute.String("cs3.userid", userID))

	log := appctx.GetLogger(ctx).With().Str("userID", userID).Logger()

	c.initializeIfNeeded(userID, "")

	userCreatedPath := c.userCreatedPath(userID)
	span.AddEvent("updating cache")
	//  - update cached list of created shares for the user in memory if changed
	dlreq := metadata.DownloadRequest{
		Path: userCreatedPath,
	}
	var hadEtag bool
	if us, ok := c.UserShares.Load(userID); ok && us.Etag != "" {
		hadEtag = true
		dlreq.IfNoneMatch = []string{us.Etag}
	}

	dlres, err := c.storage.Download(ctx, dlreq)

	switch err.(type) {
	case nil:
		span.AddEvent("updating local cache")
	case errtypes.NotFound:
		if !cas.DecideNotFoundReset(resetOnNotFound, hadEtag) {
			span.SetStatus(codes.Error, err.Error())
			log.Error().Err(err).Msg("lost update: backing file disappeared mid-retry")
			return err
		}
		c.UserShares.Store(userID, &UserShareCache{UserShares: map[string]*SpaceShareIDs{}})
		span.SetStatus(codes.Ok, "")
		return nil
	case errtypes.NotModified:
		span.SetStatus(codes.Ok, "")
		return nil
	default:
		span.SetStatus(codes.Error, fmt.Sprintf("Failed to download the share cache: %s", err.Error()))
		log.Error().Err(err).Msg("Failed to download the share cache")
		return err
	}

	newShareCache := &UserShareCache{}
	span.SetAttributes(attribute.Int("metadata.bytes", len(dlres.Content)))
	err = json.Unmarshal(dlres.Content, newShareCache)
	if err != nil {
		span.SetStatus(codes.Error, fmt.Sprintf("Failed to unmarshal the share cache: %s", err.Error()))
		log.Error().Err(err).Msg("Failed to unmarshal the share cache")
		return err
	}
	span.AddEvent("decoded")
	newShareCache.Etag = dlres.Etag

	c.UserShares.Store(userID, newShareCache)
	span.SetStatus(codes.Ok, "")
	return nil
}

// Persist persists the data for one user/group to the storage
func (c *Cache) Persist(ctx context.Context, userid string) error {
	ctx, span := appctx.GetTracerProvider(ctx).Tracer(tracerName).Start(ctx, "Persist")
	defer span.End()
	span.SetAttributes(attribute.String("cs3.userid", userid))

	us, ok := c.UserShares.Load(userid)
	if !ok {
		span.SetStatus(codes.Ok, "no user shares")
		return nil
	}
	createdBytes, err := json.Marshal(us)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	jsonPath := c.userCreatedPath(userid)
	if err := c.storage.MakeDirIfNotExist(ctx, path.Dir(jsonPath)); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}

	ur := metadata.UploadRequest{
		Path:        jsonPath,
		Content:     createdBytes,
		IfMatchEtag: us.Etag,
	}
	// when there is no etag in memory make sure the file has not been created on the server, see https://www.rfc-editor.org/rfc/rfc9110#field.if-match
	// > If the field value is "*", the condition is false if the origin server has a current representation for the target resource.
	if us.Etag == "" {
		ur.IfNoneMatch = []string{"*"}
	}

	res, err := c.storage.Upload(ctx, ur)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	us.Etag = res.Etag

	span.SetStatus(codes.Ok, "")
	return nil
}

// syncWithRetry retries syncWithLock's cold-start read on transient errors, since callers have no other retry wrapper.
func (c *Cache) syncWithRetry(ctx context.Context, userID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	_, err := backoff.Retry(ctx, func() (struct{}, error) {
		err := c.syncWithLock(ctx, userID)
		if err != nil && !cas.IsSyncTransient(err) {
			return struct{}{}, backoff.Permanent(err)
		}
		return struct{}{}, err
	}, backoff.WithBackOff(cas.NewBackoff()), backoff.WithMaxTries(20))
	return err
}

func (c *Cache) userCreatedPath(userid string) string {
	return filepath.Join("/", c.namespace, userid, c.filename)
}

// has reports if the in-memory state has the share. The caller must hold the user lock.
func (c *Cache) has(userid, ssid, shareID string) bool {
	us, ok := c.UserShares.Load(userid)
	if !ok || us.UserShares[ssid] == nil {
		return false
	}
	_, ok = us.UserShares[ssid].IDs[shareID]
	return ok
}

func (c *Cache) initializeIfNeeded(userid, ssid string) {
	us, _ := c.UserShares.LoadOrStore(userid, &UserShareCache{
		UserShares: map[string]*SpaceShareIDs{},
	})
	if ssid != "" && us.UserShares[ssid] == nil {
		us.UserShares[ssid] = &SpaceShareIDs{
			IDs: map[string]struct{}{},
		}
	}
}
