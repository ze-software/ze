// Design: docs/architecture/rib/unified-locrib.md -- a stale winner the kernel already forwards on
// Related: stale_winner.go -- retainedByKernel, the one test of that state

package sysrib

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// forEachSeededPlacement is forEachPlacement over a table set that seed filled
// before the system RIB started, as BGP's start hook fills it.
func forEachSeededPlacement(t *testing.T, seed, check func(t *testing.T, f *tablesFixture)) {
	t.Helper()
	for name, forked := range map[string]bool{"internal": false, "forked": true} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			t.Cleanup(cancel)
			f := &tablesFixture{set: locrib.NewTableSet(), bus: newTestEventBus(), source: redistevents.RegisterProtocol("static")}
			seed(t, f)
			f.client = openTablesSysRIB(t, ctx, f.set, forked, newSysRIB(), f.bus)
			require.NoError(t, f.client.Start(ctx))
			waitForCurrentSysRIB(t, f.client)
			check(t, f)
		})
	}
}

// ebgpVia is an eBGP path over gateway.
func ebgpVia(gateway string) locrib.Path {
	path := via(gateway)
	path.Source = redistevents.RegisterProtocol("bgp")
	path.IsBGP = true
	path.IsEBGP = true
	return path
}

// insertStale stores path in the main table as a route of the previous run.
func (f *tablesFixture) insertStale(t *testing.T, prefix string, path locrib.Path) {
	t.Helper()
	parsed := netip.MustParsePrefix(prefix)
	_, changed := f.set.Main().InsertStale(familyForPrefix(parsed), parsed, path)
	require.True(t, changed, "the stale path of %s is selected when it is stored", prefix)
}

// settle returns once everything the table set held when it was called is
// published. The worker publishes in the order it reads, so a marker inserted
// now is published with or after it, and a second marker proves that the
// publication which carried the first one is complete.
func (f *tablesFixture) settle(t *testing.T, device string) {
	t.Helper()
	for _, marker := range []string{"172.16.1.0/24", "172.16.2.0/24"} {
		f.insert(t, mainTable, marker, locrib.Path{Interface: device})
		f.await(t, mainTable, marker, overDevice(device))
	}
}

// VALIDATES: AC-1, AC-2, AC-3 and AC-6 of spec-bgp-graceful-restart-rfc-defects-1:
// while BGP has not selected routes again, a stale BGP winner publishes nothing,
// is not tracked, and stays unpublished through a cascade and a permission
// sweep; a prefix with no stale winner is programmed at once; a stale winner
// that takes a prefix back from a route Ze programmed is an Update; and a fresh
// path in the place of a stale one is published with every field equal.
// PREVENTS: the retained kernel route replaced before BGP selected anything, and
// a re-learned route that is never refreshed, which the final sweep then removes.
//
// Method: the Loc-RIB is seeded before the system RIB starts, and the real
// worker runs over it, reading the tables themselves and then the JSON feed of a
// forked process. Each step ends with a marker route, so silence is an answer.
func TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked(t *testing.T) {
	const (
		cover     = "192.0.2.0/24"
		gateway   = "192.0.2.1"
		outside   = "198.51.100.9" // a gateway no route covers
		held      = "10.1.0.0/24"  // stale eBGP over a waiting OSPF route
		free      = "10.2.0.0/24"  // OSPF alone
		beaten    = "10.3.0.0/24"  // stale eBGP behind a static route
		promoted  = "10.4.0.0/24"  // stale eBGP that BGP never re-learns, over OSPF
		gone      = "10.5.0.0/24"  // stale eBGP that BGP never re-learns, alone
		uncovered = "10.6.0.0/24"  // stale eBGP through outside
	)
	bgp := redistevents.RegisterProtocol("bgp")
	igp := locrib.Path{Source: redistevents.RegisterProtocol("ospf"), Interface: "igp0"}

	seed := func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, cover, locrib.Path{Interface: "up0"})
		for _, prefix := range []string{held, beaten, promoted, gone} {
			f.insertStale(t, prefix, ebgpVia(gateway))
		}
		f.insertStale(t, uncovered, ebgpVia(outside))
		for _, prefix := range []string{held, free, promoted} {
			f.insert(t, mainTable, prefix, igp)
		}
		f.insert(t, mainTable, beaten, locrib.Path{Interface: "st0"})
	}

	forEachSeededPlacement(t, seed, func(t *testing.T, f *tablesFixture) {
		silent := func(step string) {
			t.Helper()
			for _, prefix := range []string{held, promoted, gone, uncovered} {
				assert.Empty(t, f.published(mainTable, prefix), "%s after %s", prefix, step)
			}
			hop := trackedHop{table: mainTable, addr: netip.MustParseAddr(gateway)}
			assert.Empty(t, f.client.rib.resolvers.Load().dependents(hop), "routes tracked after %s", step)
		}

		f.await(t, mainTable, free, overDevice("igp0"))
		f.await(t, mainTable, beaten, overDevice("st0"))
		f.settle(t, "mark0")
		silent("the start")

		// A cover that moves re-evaluates its dependents.
		f.insert(t, mainTable, cover, locrib.Path{Interface: "up1"})
		f.await(t, mainTable, cover, overDevice("up1"))
		f.settle(t, "mark1")
		silent("the cover moved")
		parsed := netip.MustParsePrefix(held)
		key := prefixKey{table: mainTable, family: familyForPrefix(parsed), prefix: parsed}
		f.client.rib.mu.Lock()
		cascaded := f.client.rib.cascadeRecompute(key)
		f.client.rib.mu.Unlock()
		assert.Nil(t, cascaded, "a cascade that reaches the prefix programs nothing")

		// Withholding BGP and permitting it again sweeps every BGP winner.
		distances, err := parseAdminDistanceConfig("{}")
		require.NoError(t, err)
		for _, text := range []string{`{"rib":{"fib-withhold":["bgp"]}}`, "{}"} {
			permitted, err := parseFIBImportConfig(text)
			require.NoError(t, err)
			require.NoError(t, f.client.applyConfiguration(t.Context(), distances, permitted))
		}
		f.settle(t, "mark2")
		silent("the permission sweep")

		// The static route replaced the retained one in the kernel, so the stale
		// path has to be programmed when that static route leaves.
		f.remove(t, mainTable, beaten)
		back := f.await(t, mainTable, beaten, func(entry *outgoingChange) bool { return entry.Protocol == "bgp" })
		assert.Equal(t, routeaction.Update, back.Action)
		assert.Equal(t, netip.MustParseAddr(gateway), back.NextHop)
		before := len(f.published(mainTable, beaten))

		// BGP selects the same routes again.
		f.insert(t, mainTable, held, ebgpVia(gateway))
		f.insert(t, mainTable, uncovered, ebgpVia(outside))
		f.insert(t, mainTable, beaten, ebgpVia(gateway))
		for prefix, nextHop := range map[string]string{held: gateway, uncovered: outside} {
			fresh := f.await(t, mainTable, prefix, func(entry *outgoingChange) bool { return entry.Protocol == "bgp" })
			assert.Equal(t, routeaction.Add, fresh.Action, prefix)
			assert.Equal(t, netip.MustParseAddr(nextHop), fresh.NextHop, prefix)
		}
		waitFor(t, 5*time.Second, func() bool { return len(f.published(mainTable, beaten)) > before })
		refreshed := f.published(mainTable, beaten)
		require.Greater(t, len(refreshed), before, "the fresh path of %s refreshes the kernel route", beaten)
		assert.Equal(t, routeaction.Update, refreshed[len(refreshed)-1].Action)

		// The end of the wait removes what BGP did not re-learn.
		assert.Equal(t, 2, f.set.Main().RemoveStale(bgp), "the stale paths of %s and %s", promoted, gone)
		assert.Equal(t, routeaction.Add, f.await(t, mainTable, promoted, overDevice("igp0")).Action)
		f.settle(t, "mark3")
		assert.Empty(t, f.published(mainTable, gone), "Ze never programmed it, so it withdraws nothing")
		assert.Len(t, f.published(mainTable, held), 1, "one refresh")
		assert.Len(t, f.published(mainTable, free), 1, "the wait of other prefixes changed nothing")
	})
}

// VALIDATES: a stale winner is programmed when Ze already removed the kernel's
// route for the prefix in this run, whichever route it removed.
// PREVENTS: a prefix no kernel route forwards until BGP selects routes again,
// because the stale path was read as still programmed by the previous run.
//
// Method: a static route wins the prefix and is programmed. Its gateway loses
// its cover, so the cascade withdraws it, and only then does the static route
// leave. The stale path that wins is programmed, and it follows its own cover.
func TestStaleWinnerIsProgrammedOnceTheKernelLostItsRoute(t *testing.T) {
	const (
		prefix      = "10.7.0.0/24"
		staleCover  = "192.0.2.0/24"
		staleHop    = "192.0.2.1"
		staticCover = "203.0.113.0/24"
		staticHop   = "203.0.113.1"
	)
	seed := func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, staleCover, locrib.Path{Interface: "up0"})
		f.insert(t, mainTable, staticCover, locrib.Path{Interface: "st0"})
		f.insertStale(t, prefix, ebgpVia(staleHop))
		f.insert(t, mainTable, prefix, via(staticHop))
	}
	forEachSeededPlacement(t, seed, func(t *testing.T, f *tablesFixture) {
		f.await(t, mainTable, prefix, overDevice("st0"))
		f.remove(t, mainTable, staticCover)
		f.await(t, mainTable, prefix, withdrawn)

		f.remove(t, mainTable, prefix)
		entry := f.await(t, mainTable, prefix, overDevice("up0"))
		assert.Equal(t, routeaction.Add, entry.Action, "Ze holds no install to replace")
		assert.Equal(t, "bgp", entry.Protocol)

		f.remove(t, mainTable, staleCover)
		f.await(t, mainTable, prefix, withdrawn)
		f.insert(t, mainTable, staleCover, locrib.Path{Interface: "up1"})
		f.await(t, mainTable, prefix, overDevice("up1"))

		f.client.rib.mu.RLock()
		defer f.client.rib.mu.RUnlock()
		assert.Empty(t, f.client.rib.removedInRun, "a programmed prefix has no removal on record")
	})
}

// VALIDATES: the record of a removed kernel route leaves with the prefix.
// PREVENTS: one entry kept for every prefix a long-lived router ever withdrew.
//
// Method: the cover of a programmed route leaves, which withdraws the route and
// records it, and then the route itself leaves.
func TestRemovedRouteRecordLeavesWithThePrefix(t *testing.T) {
	const cover, prefix = "192.0.2.0/24", "10.8.0.0/24"
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, cover, locrib.Path{Interface: "up0"})
		f.insert(t, mainTable, prefix, via("192.0.2.1"))
		f.await(t, mainTable, prefix, overDevice("up0"))
		f.remove(t, mainTable, cover)
		f.await(t, mainTable, prefix, withdrawn)
		recorded := func() int {
			f.client.rib.mu.RLock()
			defer f.client.rib.mu.RUnlock()
			return len(f.client.rib.removedInRun)
		}
		assert.Equal(t, 1, recorded())
		f.remove(t, mainTable, prefix)
		waitFor(t, 5*time.Second, func() bool { return recorded() == 0 })
		assert.Zero(t, recorded())
	})
}
