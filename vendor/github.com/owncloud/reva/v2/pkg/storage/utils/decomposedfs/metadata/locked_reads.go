// Copyright 2018-2026 CERN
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

package metadata

import (
	"context"
	"path/filepath"
	"strings"
)

type lockedNodesKey struct{}

// ContextWithLockedNode marks ctx as holding the metadata lock of the node at path.
// Reads of that node's attributes, and of its revisions, made with the returned
// context skip the attribute cache and read what is stored.
//
// The cache is filled by readers that do not hold the lock, so it can return an
// older state than the one the lock holders wrote: a reader that read the
// attributes before a write may put them into the cache after it. A decision taken
// under the lock must not rest on that.
func ContextWithLockedNode(ctx context.Context, path string) context.Context {
	held, _ := ctx.Value(lockedNodesKey{}).([]string)
	next := make([]string, len(held), len(held)+1)
	copy(next, held)
	return context.WithValue(ctx, lockedNodesKey{}, append(next, filepath.Clean(path)))
}

// readsUnderLock reports whether ctx holds the lock of the node at path, or of the
// node path is a revision of (<node path>.REV.<time>).
func readsUnderLock(ctx context.Context, path string) bool {
	held, _ := ctx.Value(lockedNodesKey{}).([]string)
	if len(held) == 0 {
		return false
	}
	path = filepath.Clean(path)
	for _, p := range held {
		if path == p || strings.HasPrefix(path, p+".") {
			return true
		}
	}
	return false
}

type storedReadsKey struct{}

// ContextWithStoredRead makes reads of the node at path made with the returned
// context read what is stored, without the lock. What they read is not put into the
// cache: without the lock that could overwrite a newer entry, see
// ContextWithLockedNode.
func ContextWithStoredRead(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, storedReadsKey{}, filepath.Clean(path))
}

// readsStored reports whether reads of path made with ctx skip the cache, and
// whether what they read may be put into the cache.
func readsStored(ctx context.Context, path string) (skipCache, mayCache bool) {
	if readsUnderLock(ctx, path) {
		return true, true
	}
	if p, _ := ctx.Value(storedReadsKey{}).(string); p != "" && p == filepath.Clean(path) {
		return true, false
	}
	return false, true
}

// CacheInvalidator is implemented by backends that cache attributes. Dropping an
// entry is safe without the lock: the next read misses the cache and reads what is
// stored.
type CacheInvalidator interface {
	// InvalidateCache drops the cached attributes of path.
	InvalidateCache(path string) error
}
