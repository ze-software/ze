// Design: docs/architecture/plugin/rib-storage-design.md -- the start of BGP arms the hold of each network instance
// Related: selection_deferral.go -- handleDeferralBound, deferSelection
// Related: selection_completion.go -- begin, planLocked
// Related: selection_completion_test.go -- deferralPlugin, startDeferralBGP, selectionLog
// RFC naming: untagged -- the RFC 4724 tags and their discrimination records are owed by the proof phase of the graceful restart spec

package rib

import (
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/sim"
)

// TestSelectionDeferralArmsOnDefaultBound proves that bgp-rib defers for the
// bound the event names, whatever its own configuration says.
//
// VALIDATES: child 1 AC-11: with max-delay not written, a bound of 120 seconds
// arms the hold, the End-of-RIB of the last peer ends it, and the timer ends it
// at the bound when the peer never comes up. A bound of zero arms nothing.
//
// PREVENTS: a restarting start that selects its routes at once because no
// max-delay is written.
func TestSelectionDeferralArmsOnDefaultBound(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.51")
	// The configuration bgp-rib reads names the peer and no max-delay.
	unwritten := deferralSpec{peer: peer.String()}
	start := func(t *testing.T, bound string) (*RIBManager, *selectionLog, *sim.FakeClock) {
		t.Helper()
		log := newSelectionLog(t)
		rp := deferralPlugin(t, unwritten, nil)
		require.Empty(t, log.take(), "a bound of zero announces nothing")
		main := deferralManager(t, rp, "")
		require.False(t, main.selectionDefer.isHolding())
		clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
		main.deferClk = clk
		startDeferralBGP(t, rp, deferralSpec{maxDelay: bound}, nil)
		return main, log, clk
	}

	t.Run("End-of-RIB", func(t *testing.T) {
		main, log, _ := start(t, "120")
		require.True(t, main.selectionDefer.isDeferred(family.IPv4Unicast))
		main.selectionDefer.onPeerNegotiated(1, peer, true, false, []family.Family{family.IPv4Unicast})
		require.True(t, main.selectionDefer.isHolding())
		main.selectionDefer.onPeerEOR(1, peer, family.IPv4Unicast)
		assert.False(t, main.selectionDefer.isHolding())
		assert.Equal(t, []string{"deferred default 2m30s", "family default ipv4/unicast", "complete default"}, log.take())
	})
	t.Run("the peer stays down", func(t *testing.T) {
		main, _, clk := start(t, "120")
		clk.Add(119 * time.Second)
		require.True(t, main.selectionDefer.isHolding())
		clk.Add(time.Second)
		assert.False(t, main.selectionDefer.isHolding())
	})
	t.Run("zero", func(t *testing.T) {
		main, log, _ := start(t, "0")
		assert.False(t, main.selectionDefer.isHolding())
		assert.Empty(t, log.take())
	})
}

// TestReloadArmsNoSelectionDeferral proves that a configuration never arms the
// hold.
//
// VALIDATES: child 1 AC-12: a reload that adds max-delay, and one that raises
// it, arm nothing in the middle of a run, and a route is still selected at once.
//
// PREVENTS: a commit that makes a running bgp-rib stop selecting for up to an
// hour.
func TestReloadArmsNoSelectionDeferral(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.52")
	hop := netip.MustParseAddr("198.51.152.1")
	prefix := netip.MustParsePrefix("10.152.0.0/24")
	log := newSelectionLog(t)
	loc := deferralTable(t, ni.DefaultTableID, netip.MustParsePrefix("198.51.152.0/24"), prefix)
	rp := deferralPlugin(t, deferralSpec{peer: peer.String()}, nil)
	main := deferralManager(t, rp, "")

	for _, maxDelay := range []string{"60", "3600"} {
		reloadTestL3VPNPlugin(t, rp, deferralSections(t, deferralSpec{maxDelay: maxDelay, peer: peer.String()}, nil))
		require.False(t, main.selectionDefer.isHolding(), "max-delay %s", maxDelay)
	}
	assert.Empty(t, log.take())

	deferralPeerUp(rp, "", 1, peer)
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, peer, hop, prefix))
	assert.True(t, hasIPv4Route(loc, prefix), "selection must go on after the reload")
}

// TestSelectionDeferredCarriesReleaseMargin proves what fib-kernel is told.
//
// VALIDATES: child 1 AC-4 (d), AC-22: with a bound of 30 seconds in blue and of
// 120 in the default instance, each selection-deferred carries the longest one
// plus 30 seconds.
//
// PREVENTS: the stale sweep of the kernel falling due at the moment bgp-rib
// releases, or while an instance still waits for the one that feeds it.
func TestSelectionDeferredCarriesReleaseMargin(t *testing.T) {
	log := newSelectionLog(t)
	deferralPlugin(t, deferralSpec{maxDelay: "120", peer: "192.0.2.53"}, map[string]deferralSpec{
		"blue": {table: 1153, bgp: true, maxDelay: "30", peer: "192.0.2.54"},
	})
	assert.ElementsMatch(t, []string{"deferred default 2m30s", "deferred blue 2m30s"}, log.take())
	for _, instance := range []string{"", "blue"} {
		assert.Equal(t, 150*time.Second, ribevents.ActiveSelectionDeferralInInstance(instance), "instance %q", instance)
	}
}

// TestZeroBoundInstanceCompletesItself proves that an instance with the bound
// zero does not wait for a timer.
//
// VALIDATES: child 1 AC-24 (a) to (e).
//
// PREVENTS: the retained routes of that instance holding back an OSPF route until
// the timer of BGP's start hook, or being removed while the instance that feeds
// it still defers.
func TestZeroBoundInstanceCompletesItself(t *testing.T) {
	peerBlue := netip.MustParseAddr("192.0.2.56")
	releaseBlue := func(t *testing.T, rp *ribPlugin) {
		t.Helper()
		blue := deferralManager(t, rp, "blue")
		blue.selectionDefer.onPeerNegotiated(1, peerBlue, true, false, []family.Family{family.IPv4Unicast})
		blue.selectionDefer.onPeerEOR(1, peerBlue, family.IPv4Unicast)
	}
	blue := deferralSpec{table: 1156, bgp: true, maxDelay: "120", peer: peerBlue.String()}

	t.Run("a and d: nothing feeds the default instance", func(t *testing.T) {
		log := newSelectionLog(t)
		rp := deferralPlugin(t, deferralSpec{peer: "192.0.2.55"}, map[string]deferralSpec{"blue": blue})
		assert.ElementsMatch(t, []string{"deferred blue 2m30s", "complete default"}, log.take())
		releaseBlue(t, rp)
		assert.Equal(t, []string{"family blue ipv4/unicast", "complete blue"}, log.take())
	})
	t.Run("b: blue feeds the default instance", func(t *testing.T) {
		log := newSelectionLog(t)
		rp := deferralPlugin(t, deferralSpec{peer: "192.0.2.55", importFrom: "blue"}, map[string]deferralSpec{"blue": blue})
		assert.ElementsMatch(t, []string{"deferred blue 2m30s", "deferred default 2m30s"}, log.take())
		releaseBlue(t, rp)
		lines := log.take()
		assert.ElementsMatch(t, []string{
			"family blue ipv4/unicast", "family default ipv4/unicast", "complete blue", "complete default",
		}, lines)
		assert.Less(t, slices.Index(lines, "family default ipv4/unicast"), slices.Index(lines, "complete default"))
	})
	t.Run("c: an instance with no bgp block that only the event names", func(t *testing.T) {
		log := newSelectionLog(t)
		rp := deferralPlugin(t, deferralSpec{}, map[string]deferralSpec{"blue": blue})
		log.take()
		main, vrf := deferralManager(t, rp, ""), deferralManager(t, rp, "blue")
		main.selectionDefer.reset()
		vrf.selectionDefer.releaseAll()
		log.take()
		startDeferralBGP(t, rp, deferralSpec{}, map[string]deferralSpec{"blue": blue, "red": {}})
		assert.ElementsMatch(t, []string{"deferred blue 2m30s", "complete default", "complete red"}, log.take())
	})
	t.Run("e: every bound is zero", func(t *testing.T) {
		log := newSelectionLog(t)
		off := blue
		off.maxDelay = "0"
		rp := deferralPlugin(t, deferralSpec{maxDelay: "0"}, map[string]deferralSpec{"blue": off, "red": {table: 1157}})
		assert.Empty(t, log.take())
		assert.False(t, deferralManager(t, rp, "blue").selectionDefer.isHolding())
	})
}
