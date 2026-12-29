// Design: docs/architecture/bgp/interface-event-reactions.md -- what a re-advertisement does with a retained source
// Related: reactor_readvertise.go -- runExplicitReadvertisePass, the pass under test
// Related: policy_reload_relay.go -- policyReloadWalk, the walk the pass relays through
// Related: policy_reload_ended_source_test.go -- the fixture

package reactor

import (
	"encoding/json"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// readvertise runs one re-advertisement pass of IPv4 unicast toward the
// destination, and answers where in the recorded wire its messages start. The
// pass MUST end with no operator warning.
func (f *endedReloadFixture) readvertise() int {
	f.t.Helper()
	offset := len(f.conn.written())
	ctx := f.context()
	f.dst.runExplicitReadvertisePass(ctx, ctx, f.session, f.dst.negotiated.Load(),
		[]family.Family{family.IPv4Unicast}, "1", "71")
	require.NoError(f.t, f.r.fwdPool.barrierPeer(f.context(), f.dst.Settings().PeerKey()))
	require.Empty(f.t, readvertiseDiagnostics(), "the pass failed")
	return offset
}

// nextHopsSince reads the NEXT_HOP each prefix was last announced with after offset.
func (f *endedReloadFixture) nextHopsSince(offset int) map[string]string {
	f.t.Helper()
	hops := make(map[string]string)
	for _, body := range updateBodies(f.t, f.conn.written()[offset:]) {
		update, err := message.UnpackUpdate(body)
		require.NoError(f.t, err)
		for _, prefix := range updateBodyAnnouncedPrefixes(f.t, body) {
			_, _, value, found := attribute.AttrFind(update.PathAttributes, attribute.AttrNextHop)
			require.True(f.t, found, "%s was announced without NEXT_HOP", prefix)
			hop, ok := netip.AddrFromSlice(value)
			require.True(f.t, ok)
			hops[prefix.String()] = hop.String()
		}
	}
	return hops
}

// selfAt gives the destination next-hop self with the local address given.
func (f *endedReloadFixture) selfAt(local string) {
	f.dst.settings.LocalAddress = netip.MustParseAddr(local)
	f.dst.refreshForwardFacts()
}

// TestReadvertiseRelaysEndedSourceUnderLease changes the next hop Ze gives a
// client of a route server or reflector, while a source of the stored routes has
// no session any more.
//
// VALIDATES: a re-advertisement sends the routes the replaying process retains
// with the new next hop, sends the whole family each time, leaves out a route
// whose source ended without a lease, and reads every later page.
// PREVENTS: one route of an ended source ending the pass, which left the old
// next hop on that source's routes and on live routes of later pages.
func TestReadvertiseRelaysEndedSourceUnderLease(t *testing.T) {
	const before, after = "10.0.0.1", "10.0.0.9"
	for _, in := range []struct{ name, instance string }{{"default instance", ""}, {"named instance", renewStaleInstance}} {
		run := func(name string, test func(*testing.T)) { t.Run(in.name+"/"+name, test) }

		run("a retained route takes the new next hop", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.dst.settings.ExportPolicy = setExportNextHopSelf(f.dst.settings.ExportPolicy)
			f.selfAt(before)
			f.serve([]rpc.StoredRoute{f.route(f.kept, endedReloadKept)},
				[]rpc.StoredRoute{f.route(f.live, endedReloadLiveTwo)})
			all := func(hop string) map[string]string {
				return map[string]string{endedReloadKept: hop, endedReloadLiveTwo: hop}
			}
			require.Equal(t, all(before), f.nextHopsSince(f.readvertise()))

			f.retain(f.kept, endedReloadFirst)
			f.end(f.kept)
			f.selfAt(after)
			require.Equal(t, all(after), f.nextHopsSince(f.readvertise()))

			require.Equal(t, all(after), f.nextHopsSince(f.readvertise()),
				"the whole family is sent again, also what the client already holds")
		})

		run("a route without a lease is left out", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.serve([]rpc.StoredRoute{f.route(f.kept, endedReloadKept)},
				[]rpc.StoredRoute{f.route(f.live, endedReloadLiveTwo)})
			f.end(f.kept)
			announced, withdrawn := f.sentSince(f.readvertise())
			require.Equal(t, []string{endedReloadLiveTwo}, announced)
			require.Empty(t, withdrawn)
		})

		run("a source ends without a lease while its page is relayed", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.serve([]rpc.StoredRoute{f.route(f.live, endedReloadLiveOne), f.route(f.kept, endedReloadKept)},
				[]rpc.StoredRoute{f.route(f.live, endedReloadLiveTwo)})
			f.whenJudged(endedReloadLiveOne, func() { f.end(f.kept) })
			announced, withdrawn := f.sentSince(f.readvertise())
			// The live route of the refused run can leave twice.
			require.Contains(t, announced, endedReloadLiveOne)
			require.Contains(t, announced, endedReloadLiveTwo)
			require.NotContains(t, announced, endedReloadKept)
			require.Empty(t, withdrawn)
		})

		run("the second owner holds the lease", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst, endedReloadSecond)
			require.Equal(t, []plugin.Sender{plugin.SenderOf(endedReloadFirst), plugin.SenderOf(endedReloadSecond)},
				f.dst.policyReplayOwnersInInstance(in.instance))
			f.retain(f.kept, endedReloadSecond)
			f.retain(f.other, endedReloadSecond)
			f.serve(f.page())
			f.end(f.kept, f.other)
			announced, _ := f.sentSince(f.readvertise())
			require.ElementsMatch(t, []string{endedReloadLiveOne, endedReloadKept, endedReloadOther, endedReloadLiveTwo},
				announced, "each route leaves once, whichever owner relays it")
		})
	}
}

// TestReadvertiseWithholdsRetainedStaleRoute re-advertises to a client without
// LLGR while the store holds a long-lived stale route. A filter stands in for
// bgp-gr's llgr-egress: it withdraws a route rebuilt from storage whose source
// connection is the one that ended, the two facts llgr-egress finds the stale
// level by.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor from
// which the Long-Lived Graceful Restart Capability has not been received."
//
// VALIDATES: the pass asks the export chain about the retained route, as a
// rebuilt route of the ended session, and obeys the answer. The live route of
// the next page is sent.
// PREVENTS: the pass sending a long-lived stale route as a fresh one.
func TestReadvertiseWithholdsRetainedStaleRoute(t *testing.T) {
	f := newEndedReloadFixture(t, renewStaleInstance, endedReloadFirst)
	stale := f.kept.session.connectionID
	var mu sync.Mutex
	asked := 0
	f.r.filterTransportSeam = &answerTransport{
		reads: []string{policyview.FieldSourceConnectionID.String(), policyview.FieldRebuilt.String()},
		answer: func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			var fields struct {
				Connection uint64 `json:"source-connection-id"`
				Rebuilt    bool   `json:"rebuilt"`
			}
			if err := json.Unmarshal(input.Fields, &fields); err != nil {
				t.Errorf("read the filter input: %v", err)
			}
			if fields.Rebuilt && fields.Connection == stale {
				mu.Lock()
				defer mu.Unlock()
				asked++
				return rpc.FilterUpdateOutput{Action: rpc.FilterWithdraw}
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		},
	}
	f.dst.refreshForwardFacts()
	f.retain(f.kept, endedReloadFirst)
	f.serve([]rpc.StoredRoute{f.route(f.kept, endedReloadKept)},
		[]rpc.StoredRoute{f.route(f.live, endedReloadLiveTwo)})
	f.end(f.kept)

	announced, _ := f.sentSince(f.readvertise())
	require.Equal(t, []string{endedReloadLiveTwo}, announced)
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, 1, asked, "the export chain was asked about the retained route as the ended session's")
}

// TestReadvertiseRestoresRetainedRouteWithoutElection re-advertises a retained
// route that its own earlier withdrawal left a tombstone for.
//
// VALIDATES: the route is sent by the pass itself, and no election is asked.
// PREVENTS: the offer being owed to an election, which ranks live sources only
// and so never sends the route.
func TestReadvertiseRestoresRetainedRouteWithoutElection(t *testing.T) {
	f := newEndedReloadFixture(t, "", endedReloadFirst)
	f.retain(f.kept, endedReloadFirst)
	f.serve([]rpc.StoredRoute{f.route(f.kept, endedReloadKept)})
	f.end(f.kept)

	announced, _ := f.sentSince(f.readvertise())
	require.Equal(t, []string{endedReloadKept}, announced)

	f.deny(endedReloadKept)
	announced, withdrawn := f.sentSince(f.readvertise())
	require.Empty(t, announced)
	require.Equal(t, []string{endedReloadKept}, withdrawn)
	f.dst.adjOut.mu.Lock()
	tombstones := len(f.dst.adjOut.tombstones)
	f.dst.adjOut.mu.Unlock()
	require.Equal(t, 1, tombstones, "the withdrawal left no tombstone, so the case under test is not reached")
	lookups := f.elect(nil)

	f.deny()
	announced, withdrawn = f.sentSince(f.readvertise())
	require.Equal(t, []string{endedReloadKept}, announced, "the permitted route comes back")
	require.Empty(t, withdrawn)
	require.Empty(t, lookups.all(), "a retained route is never owed to an election")
}
