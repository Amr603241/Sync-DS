// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package discover

import (
	"context"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

type mockTriggerFinder struct {
	triggered int
}

func (m *mockTriggerFinder) Lookup(_ context.Context, _ protocol.DeviceID) ([]string, error) {
	return nil, nil
}
func (*mockTriggerFinder) Error() error                    { return nil }
func (*mockTriggerFinder) String() string                  { return "mock-trigger" }
func (*mockTriggerFinder) Cache() map[protocol.DeviceID]CacheEntry { return nil }
func (m *mockTriggerFinder) TriggerAnnounce() {
	m.triggered++
}

func TestLocalClientTriggerAnnounceNonBlocking(t *testing.T) {
	c := &localClient{
		forcedBcastTick: make(chan time.Time, 1),
	}

	// Multiple back-to-back calls must not block even before sendLocalAnnouncements drains.
	c.TriggerAnnounce()
	c.TriggerAnnounce()
	c.TriggerAnnounce()

	select {
	case <-c.forcedBcastTick:
	default:
		t.Fatal("expected buffered forcedBcastTick notification")
	}
}

func TestManagerTriggerRefreshClearsCacheAndCallsFinders(t *testing.T) {
	tf := &mockTriggerFinder{}
	devID := protocol.DeviceID{1, 2, 3}

	cache := newCache()
	cache.Set(devID, CacheEntry{found: false, when: time.Now()})

	m := &manager{
		finders: map[string]cachedFinder{
			"local-v4": {
				Finder:       tf,
				cache:        cache,
				cacheTime:    time.Minute,
				negCacheTime: time.Minute,
			},
		},
	}

	m.TriggerRefresh(devID)

	if tf.triggered != 1 {
		t.Fatalf("triggered = %d, want 1", tf.triggered)
	}
	if _, ok := cache.Get(devID); ok {
		t.Fatal("expected cached negative lookup for deviceID to be invalidated on TriggerRefresh")
	}
}
