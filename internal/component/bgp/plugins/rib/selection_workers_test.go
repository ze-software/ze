// Design: docs/architecture/plugin/rib-storage-design.md -- when a deferred family and a network instance are complete
// Related: selection_deferral.go -- settle and takeCompletion, under test
// Related: rib_selected_dispatch.go -- publish, which gives a selected key to the worker of each neighbor
// Related: selection_completion_test.go -- selectionLog, deferralSpec
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package rib

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestSelectionCompleteFollowsEveryKeyToTheWorkers looks at the workers of three
// neighbors inside the delivery of selection-complete.
//
// VALIDATES: child 2 A-1: at the event, each worker owes or has written every key
// that the instance selected, in both families. That holds for a neighbor whose
// writer does not answer, and for one that came up while a route was being selected.
//
// PREVENTS: a hold that ends, and an End-of-RIB that leaves, before the last selected
// routes are owed to the neighbors.
//
// METHOD: the End-of-RIB of IPv4 releases that family, and a nanosecond of the clock
// elects it on another goroutine, which is kept inside the election of one route,
// before its publication. The End-of-RIB of IPv6 then ends the hold, and that goroutine
// elects IPv6 after IPv4. The bound is never reached.
func TestSelectionCompleteFollowsEveryKeyToTheWorkers(t *testing.T) {
	const (
		sourceOwner, receipt = uint64(701), uint64(31)
		connection           = uint64(41)
		hold                 = 60 * time.Second
	)
	source := netip.MustParseAddr("192.0.2.1")
	hop4, hop6 := netip.MustParseAddr("198.51.100.1"), netip.MustParseAddr("2001:db8:ffff::1")
	early, late := netip.MustParsePrefix("10.99.0.0/24"), netip.MustParsePrefix("10.99.1.0/24")
	other := netip.MustParsePrefix("2001:db8:1::/48")
	selected := []advertiseKey{
		{family: family.IPv4Unicast, prefix: early},
		{family: family.IPv4Unicast, prefix: late},
		{family: family.IPv6Unicast, prefix: other},
	}
	quick := selectedDestinationID{peer: netip.MustParseAddr("192.0.2.11"), session: 1101}
	stuck := selectedDestinationID{peer: netip.MustParseAddr("192.0.2.12"), session: 1102}
	during := selectedDestinationID{peer: netip.MustParseAddr("192.0.2.13"), session: 1103}

	log := newSelectionLog(t)
	ctx := selectedDispatchContext(t)
	r, _ := sourceLeaseTestRIB(t, true)
	clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
	r.deferClk = clk
	loc := electionFixtureLocRIB(t, r, hop4, hop6)
	d, err := newSelectedDispatch(ctx, func(work context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		if input.Destination == stuck.peer.String() {
			<-work.Done()
			return nil, work.Err()
		}
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	r.selectedDispatch = d

	// As deferSelection does at a start of BGP.
	cfg, _, err := parseRIBConfig([]sdk.ConfigSection{{
		Root: configRootBGP,
		Data: deferralJSON(t, map[string]any{"bgp": deferralBGP(&deferralSpec{maxDelay: "60", peer: source.String()})}),
	}})
	require.NoError(t, err)
	require.NoError(t, r.installConfig(cfg, false))
	r.completion = newSelectionCompletion()
	r.completion.begin(map[string]time.Duration{"": hold})
	require.True(t, r.armSelectionDeferral(hold))
	t.Cleanup(r.selectionDefer.stop)

	r.peerMeta[sourceOwner] = &peerMetadata{Address: source, PeerASN: 65001, LocalASN: 65000}
	r.peerUp[sourceOwner] = true
	r.selectionDefer.onPeerNegotiated(sourceOwner, source, true, false, []family.Family{family.IPv4Unicast, family.IPv6Unicast})
	for _, event := range []*rpc.StructuredEvent{
		vrfLeakUpdateEvent(t, "", sourceOwner, 1, source, hop4, early),
		vrfLeakUpdateEvent(t, "", sourceOwner, 2, source, hop4, late),
		vrfLeakIPv6UpdateEvent(t, "", sourceOwner, 3, source, hop6, other),
	} {
		// The three UPDATEs of one session. Without its receipt a route is not
		// selected output, and no worker is ever given it.
		msg, ok := event.RawMessage.(*bgptypes.RawMessage)
		require.True(t, ok)
		msg.SourceReceipt = receipt
		msg.WireUpdate.SetSourceReceipt(receipt)
		event.SourceReceipt = receipt
		event.ConnectionID = connection
		r.dispatchStructured(event)
	}
	held, err := r.advertiseSnapshot()
	require.NoError(t, err)
	require.Empty(t, held, "control: nothing is selected while the families are deferred")

	// missing names each selected key that a worker neither owes nor has sent.
	missing := func() []string {
		d.mu.Lock()
		defer d.mu.Unlock()
		var lacks []string
		for _, id := range []selectedDestinationID{quick, stuck, during} {
			destination := d.destinations[id]
			for _, key := range selected {
				if destination != nil {
					if _, owed := destination.pending[key]; owed {
						continue
					}
					if destination.acknowledged[key].possible {
						continue
					}
				}
				lacks = append(lacks, id.peer.String()+" lacks "+key.prefix.String())
			}
		}
		return lacks
	}
	atEvent := make(chan []string, 4)
	t.Cleanup(ribevents.SelectionComplete.Subscribe(getEventBus(), func(*ribevents.SelectionCompleteEvent) {
		atEvent <- missing()
	}))

	require.NoError(t, d.destinationUp(quick.peer, quick.session))
	require.NoError(t, d.destinationUp(stuck.peer, stuck.session))

	electing, resume := make(chan struct{}), make(chan struct{})
	var enter, leave sync.Once
	goOn := func() { leave.Do(func() { close(resume) }) }
	// The Loc-RIB tells of a route before the election gives it to the workers.
	t.Cleanup(loc.OnChange(func(change locrib.Change) {
		if change.Prefix != late {
			return
		}
		enter.Do(func() {
			close(electing)
			<-resume
		})
	}))
	r.selectionDefer.onPeerEOR(sourceOwner, source, family.IPv4Unicast)
	released := make(chan struct{})
	go func() {
		defer close(released)
		clk.Add(time.Nanosecond) // Runs the releases, one after the other (settleOwed).
	}()
	t.Cleanup(func() {
		goOn()
		<-released
	})
	selectedDispatchAwait(t, ctx, electing)
	require.NoError(t, d.destinationUp(during.peer, during.session))
	require.Contains(t, missing(), quick.peer.String()+" lacks "+late.String(), "control: the late route is not with a worker yet")

	r.selectionDefer.onPeerEOR(sourceOwner, source, family.IPv6Unicast)
	require.Equal(t, []string{"deferred default 1m30s"}, log.snapshot(), "nothing is announced while the election is stopped")
	goOn()
	selectedDispatchAwait(t, ctx, released)

	require.Len(t, atEvent, 1, "the instance is complete once")
	require.Empty(t, <-atEvent, "selection-complete was sent before these keys were with their workers")
	require.Equal(t, []string{
		"deferred default 1m30s", "family default ipv4/unicast", "family default ipv6/unicast", "complete default",
	}, log.snapshot())
	routes, err := r.advertiseSnapshot()
	require.NoError(t, err)
	require.Len(t, routes, len(selected), "control: the instance selected these keys and no other")
}
