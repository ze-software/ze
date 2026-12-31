// Design: docs/architecture/plugin/rib-storage-design.md -- an event handler decides a release, and elects nothing.
// Related: selection_deferral.go -- oweLocked, settleOwed and takeOwed, under test
package rib

import (
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
)

// awaitReleases returns once every release that an event decided is settled: elected
// and announced. That runs on a goroutine of the clock (settleOwed), which a fake
// clock starts when it moves. Without such a release it does nothing.
func awaitReleases(t *testing.T, d *selectionDeferral) {
	t.Helper()
	owed := func() (clock.Clock, bool) {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.clk, d.owedTimer != nil
	}
	clk, waits := owed()
	if !waits {
		return
	}
	if fake, driven := clk.(interface{ Add(delay time.Duration) }); driven {
		fake.Add(time.Nanosecond)
	}
	require.Eventually(t, func() bool {
		_, waits := owed()
		return !waits
	}, 10*time.Second, time.Millisecond, "a release never settled")
}

// TestEndOfRIBDoesNotElectInItsHandler blocks the election of a family, and delivers
// the event that releases it. The other family is released while that election runs.
//
// VALIDATES: the handler of an End-of-RIB, of a negotiated event and of a down returns
// while the election cannot end, and the hold is over by then. The families are announced
// in the order they were released, and the completion follows both.
// PREVENTS: a forked bgp-rib that elects a whole table inside the delivery of an event.
// Past ze.plugin.delivery.timeout that delivery fails: Ze stops bgp-rib after a state
// event, and after an End-of-RIB nothing confirms its events until it restarts.
// MUTATION: in onPeerEOR, onPeerNegotiated or onPeerDown, settle the release instead of
// giving it to oweLocked (the handler does not return). For the order: in takeOwed, set
// owedTimer to nil when a release is taken (IPv6 is announced first).
func TestEndOfRIBDoesNotElectInItsHandler(t *testing.T) {
	const ownerA, ownerB = uint64(1), uint64(2)
	peerA, peerB := netip.MustParseAddr("192.0.2.95"), netip.MustParseAddr("198.51.100.95")
	both := []family.Family{family.IPv4Unicast, family.IPv6Unicast}
	// Peer A is the one of the start. Peer B is a member of a dynamic group that is up.
	for name, release := range map[string]func(d *selectionDeferral, fam family.Family){
		"End-of-RIB": func(d *selectionDeferral, fam family.Family) { d.onPeerEOR(ownerB, peerB, fam) },
		"negotiated": func(d *selectionDeferral, fam family.Family) {
			// A new session of B that has only the families B still owes.
			var left []family.Family
			if fam == family.IPv4Unicast {
				left = []family.Family{family.IPv6Unicast}
			}
			d.onPeerNegotiated(ownerB, peerB, true, false, left)
		},
		"down": func(d *selectionDeferral, fam family.Family) {
			if fam == family.IPv4Unicast {
				d.onPeerEOR(ownerB, peerB, fam)
				return
			}
			d.onPeerDown(ownerB, peerB)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				electing, resume := make(chan struct{}), make(chan struct{})
				announced := make(chan string, 8)
				var d selectionDeferral
				d.onSettled = func(fam family.Family) { announced <- fam.String() }
				require.True(t, d.arm(clock.RealClock{}, time.Hour, []netip.Addr{peerA}, func(fam family.Family) {
					if fam == family.IPv4Unicast {
						close(electing)
						<-resume
					}
				}, func() { announced <- "complete" }))
				t.Cleanup(d.stop)
				d.onPeerNegotiated(ownerB, peerB, true, false, both)
				d.onPeerNegotiated(ownerA, peerA, false, false, both)
				require.True(t, d.isDeferred(family.IPv4Unicast))
				require.True(t, d.isDeferred(family.IPv6Unicast))

				returned := make(chan struct{})
				go func() {
					defer close(returned)
					release(&d, family.IPv4Unicast)
					<-electing // The other family is released while this election runs.
					release(&d, family.IPv6Unicast)
				}()
				inTime := true
				select {
				case <-returned:
				case <-time.After(10 * time.Second):
					inTime = false
				}
				synctest.Wait() // A second goroutine that settles the other family has run by now.
				holding, early := d.isHolding(), len(announced)
				close(resume)
				<-returned
				require.True(t, inTime, "the handler waited for the election")
				require.False(t, holding, "the release is decided when the handler returns")
				require.Zero(t, early, "nothing is announced before its election")
				for _, want := range []string{"ipv4/unicast", "ipv6/unicast", "complete"} {
					require.Equal(t, want, <-announced)
				}
			})
		})
	}
}
