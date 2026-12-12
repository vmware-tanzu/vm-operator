// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package environmentbrowser provides inventory-keyed discovery caching.
package environmentbrowser

import (
	"sync"
	"time"
)

// RefreshInterval bounds detection latency for inventory changes in vCenter.
const RefreshInterval = 5 * time.Minute

// VersionedCache retains the last successful query result for each key, tagged
// with the revision of the inventory it was computed from. Its zero value is
// usable. Values are immutable after insertion. A cold cache (including after
// leader failover) queries again; errors are never cached.
//
// Revisions are opaque: they are content hashes, not version numbers, so they
// have no ordering and are only ever compared for equality. A lookup with a
// revision that differs from the stored one is a miss regardless of which is
// newer, and replaces the stored entry. Callers read the revision from vCenter
// in the same reconcile that uses it, and reconciles for one key never run
// concurrently, so the worst case of an unexpected revision is one extra query.
//
// Queries for different keys run concurrently; queries for the same key are
// serialized so that a second caller observes the first caller's result.
type VersionedCache[T any] struct {
	mu      sync.Mutex
	entries map[string]*entry[T]
}

type entry[T any] struct {
	// mu serializes queries for one key and guards the fields below.
	mu       sync.Mutex
	valid    bool
	revision string
	value    T
}

// Get returns the query result for revision, querying only on a cache miss.
// Empty revisions disable caching, since an unknown inventory is not proof
// that the environment is unchanged.
func (c *VersionedCache[T]) Get(key, revision string, query func() (T, error)) (T, error) {
	if revision == "" {
		c.Delete(key)
		return query()
	}

	e := c.entryFor(key)
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.valid && e.revision == revision {
		return e.value, nil
	}

	// Invalidate before querying so a failure cannot resurrect stale results.
	e.valid = false
	var zero T
	e.value = zero

	v, err := query()
	if err != nil {
		return v, err
	}
	e.revision, e.value, e.valid = revision, v, true
	return v, nil
}

// Delete releases the cached result when its Kubernetes object is deleted. A
// query already in flight for the key finishes against a detached entry, so
// its result is dropped rather than resurrected.
func (c *VersionedCache[T]) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

func (c *VersionedCache[T]) entryFor(key string) *entry[T] {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]*entry[T]{}
	}
	e, ok := c.entries[key]
	if !ok {
		e = &entry[T]{}
		c.entries[key] = e
	}
	return e
}
