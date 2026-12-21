// Copyright 2026 Michael Bortlik <michael@bortlik.io>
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

package keyedmutex

import (
	"sync"
)

// KeyedMutex is a mutual exclusion lock per key. Lock and Unlock work like the methods of sync.Mutex, for the given
// key only: goroutines that lock the same key wait for each other, goroutines that lock different keys do not.
// Unlike NamedRWMutex in pkg/storage/utils/sync, KeyedMutex removes the lock of a key as soon as no goroutine holds
// it or waits for it, so its memory does not grow with the number of different keys used over time (for example one
// key per user).
//
// As with sync.Mutex, unlocking a key that is not locked is a run-time error, and a locked key is not associated
// with a particular goroutine.
//
// The zero value is an unlocked KeyedMutex. A KeyedMutex must not be copied after first use.
type KeyedMutex struct {
	// locksMutex guards the map locks and the field waiters of every keyedLock in it. It is held only for short
	// bookkeeping and never while a goroutine waits for a key, so that waiting for one key does not block the others.
	locksMutex sync.Mutex
	// locks holds one entry for every key that a goroutine holds or waits for.
	locks map[string]*keyedLock
}

// keyedLock is the entry of one key in KeyedMutex.locks.
type keyedLock struct {
	// mutex is the lock of this key; the goroutines that lock the key wait for it.
	mutex sync.Mutex
	// waiters counts the goroutines that hold the key or wait for it, guarded by KeyedMutex.locksMutex. The entry is
	// removed when it drops to zero.
	waiters int
}

// Lock locks key. If key is already locked, Lock blocks until it is unlocked.
func (m *KeyedMutex) Lock(key string) {
	// Step 1: take locksMutex for the bookkeeping. Every access to the map has to be guarded, as a Go map must not be
	// changed by several goroutines at the same time.
	m.locksMutex.Lock()

	// Step 2: find the entry of the key, or create it if no goroutine holds or waits for the key yet. All goroutines
	// that lock the same key get the same entry and so the same mutex. The map is created on first use, so that the
	// zero value of KeyedMutex works without a constructor.
	if m.locks == nil {
		m.locks = map[string]*keyedLock{}
	}
	keylock, ok := m.locks[key]
	if !ok {
		keylock = &keyedLock{}
		m.locks[key] = keylock
	}

	// Step 3: count this goroutine as a waiter before releasing locksMutex. Unlock removes the entry when the count
	// drops to zero; without counting the waiters, Unlock of the current holder could remove the entry while this
	// goroutine still waits for its mutex, and a third goroutine would then create a new entry with a new mutex, so
	// that two goroutines would hold the same key at the same time.
	keylock.waiters++

	// Step 4: release locksMutex before waiting for the key, so that goroutines that lock other keys, or that unlock
	// this one, are not blocked while this goroutine waits.
	m.locksMutex.Unlock()

	// Step 5: wait until the key is free and take it. Only goroutines that lock the same key wait for each other here.
	keylock.mutex.Lock()
}

// Unlock unlocks key. It panics if key is not locked, as sync.Mutex does.
func (m *KeyedMutex) Unlock(key string) {
	// Step 1: take locksMutex for the bookkeeping. It can be held until the end: Unlock never waits for anything.
	m.locksMutex.Lock()
	defer m.locksMutex.Unlock()

	// Step 2: find the entry of the key. Without an entry no goroutine holds or waits for the key, so it is not
	// locked: unlocking it is a bug in the caller, which is reported loudly instead of being ignored.
	keylock, ok := m.locks[key]
	if !ok {
		panic("keyedmutex: unlock of unlocked key " + key)
	}

	// Step 3: release the key. If other goroutines wait for it, one of them gets it now. If the entry exists but the
	// key is not held, sync.Mutex stops the program with "unlock of unlocked mutex", as for any other mutex.
	keylock.mutex.Unlock()

	// Step 4: this goroutine is done with the key. Remove the entry when no goroutine holds or waits for the key
	// anymore, so that the map does not keep an entry for every key ever used (for the space index one per user and
	// per group).
	keylock.waiters--
	if keylock.waiters == 0 {
		delete(m.locks, key)
	}
}

// Len returns the number of keys that a goroutine holds or waits for. Keys are removed as soon as nobody holds or
// waits for them, so after all goroutines have unlocked their keys Len is 0; a Len that keeps growing would mean
// that keys are kept forever. Len takes locksMutex like every other access to the map, so it can be called at any
// time.
func (m *KeyedMutex) Len() int {
	m.locksMutex.Lock()
	defer m.locksMutex.Unlock()
	return len(m.locks)
}
