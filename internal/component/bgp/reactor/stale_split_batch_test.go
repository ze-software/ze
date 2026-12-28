// Design: docs/architecture/core-design.md -- the stale readvertise rail
// Related: stale_batch_refused_route_test.go -- one refused route of a batch sent one by one
// Related: statement_split_test.go -- the statement split on the live rails

package reactor

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// splitEdited and splitOther are the two routes of a stale batch the policy
// tells apart: its one rule matches splitEdited.
var splitEdited, splitOther = staleBatchRoutes[0], staleBatchRoutes[1]

const (
	splitExternalAS = 65001
	splitInternalAS = 65000
	// splitStaleAttr is a COMMUNITIES attribute that holds LLGR_STALE alone.
	splitStaleAttr = "c00804ffff0006"
)

// splitRail is one way a stale batch reaches the whole export chain.
type splitRail struct {
	name string
	// received re-advertises a route another peer sent, not a local one.
	received bool
	// opted has the policy hold the filter that opts into the rail.
	opted bool
}

var splitRails = []splitRail{
	{name: "originated", opted: true},
	{name: "received", received: true, opted: true},
	{name: "received without an opted filter", received: true},
}

// splitPolicy compiles an export policy whose one rule adds 65000:10 to each of
// prefixes and accepts. fallback is the statement's default for every other
// route, and the policy accepts at its end.
func splitPolicy(t *testing.T, opted bool, fallback string, prefixes ...[]byte) filterapi.Policy {
	t.Helper()
	matched := make(map[string]any, len(prefixes))
	for _, raw := range prefixes {
		matched[staleBatchPrefix(raw).String()] = map[string]any{}
	}
	reg, err := routepolicy.NewRegistry(routepolicy.Instance{
		Name: "SPLIT",
		Type: routepolicy.StatementFilterType,
		Config: map[string]any{
			configorder.OrderKey("rule"): []string{"edit"},
			"rule": map[string]any{"edit": map[string]any{
				"when":   map[string]any{"prefix": matched},
				"set":    map[string]any{"community-add": []any{"65000:10"}},
				"action": "accept",
			}},
			"default": fallback,
		},
	})
	require.NoError(t, err)
	members := []policychain.Member{{Name: "SPLIT"}}
	refs := []routepolicy.Ref{{Name: "SPLIT"}}
	if opted {
		members = append(members, policychain.Member{Name: "stale", Plugin: answerPlugin})
		refs = append(refs, routepolicy.Ref{Name: answerPlugin + ":stale"})
	}
	members = append(members, policychain.Member{Name: policychain.BuiltinNextHopAuto, AutoDefault: true})
	refs = append(refs, routepolicy.Ref{Name: policychain.BuiltinNextHopAuto})
	chain, err := policychain.Compile("bgp export", reg, members, routepolicy.FinalAccept, policychain.Bases{LocalPreference: 100})
	require.NoError(t, err)
	return mustPolicy(t, refs, routepolicy.FinalAccept).WithLibrary(chain)
}

// newSplitFixture returns a peer in peerAS that holds both routes without
// LLGR_STALE, whose export policy then changed to splitPolicy(fallback, edited),
// and the call that re-advertises the two as one batch, now stale.
func newSplitFixture(t *testing.T, rail splitRail, peerAS uint32, fallback string, edited ...[]byte) (*staleChangeFixture, func() (int, error)) {
	t.Helper()
	requireLLGRStaleRegistered(t)
	f := newStaleChangeFixture(t, true, "community", "local-preference")
	staleBatchThreeRoutes(t, f)
	f.batch.NLRIs = f.batch.NLRIs[:2]

	target := announceTarget{peer: f.peer, session: f.peer.session}
	if rail.received {
		target = staleRefusedReceived(t, f)
		f.batch.PrePolicy.AttributesDistinct = true
		f.batch.PrePolicy.Attributes = slices.Concat(f.batch.PrePolicy.Attributes, nlriHex(t, splitStaleAttr))
	} else {
		attrs := buildTestIPv4Attrs([]uint32{splitExternalAS}, "10.0.0.1", 200, 0, false)
		f.batch.Attrs = nil
		f.batch.Wire = attribute.NewAttributesWire(attrs, bgpctx.APIContextID)
		f.batch.SentOwnerMessage = f.seedOwner(t)
		f.batch.Wire = attribute.NewAttributesWire(slices.Concat(attrs, nlriHex(t, splitStaleAttr)), bgpctx.APIContextID)
	}
	require.Equal(t, 2, f.heldRoutes(), "setup: the peer holds both routes")

	f.peer.settings.PeerAS = peerAS
	f.peer.refreshForwardFacts()
	mustApplyHotSwappableSettings(t, f.peer, &PeerSettings{
		ExportPolicy: splitPolicy(t, rail.opted, fallback, edited...),
	}, exportPolicySwap)
	require.True(t, f.peer.exportPolicyNewerThan(f.batch.SentOwnerMessage), "setup: the receipt is older than the policy")

	send := f.a.sendStaleReadvertise
	if !rail.opted {
		send = f.a.sendStaleForwardWithoutOptedRail
	}
	return f, func() (int, error) {
		return send(t.Context(), target, &f.batch, netip.MustParseAddr("10.0.0.1"),
			peerAS == splitInternalAS, f.peer.negotiated.Load())
	}
}

// requireSplitAnnounced returns the one body of bodies that announces raw.
func requireSplitAnnounced(t *testing.T, bodies [][]byte, raw []byte) []byte {
	t.Helper()
	var found [][]byte
	for _, body := range bodies {
		if slices.Contains(updatePrefixes(t, body, false), staleBatchPrefix(raw)) {
			found = append(found, body)
		}
	}
	require.Len(t, found, 1, "%s is announced once", staleBatchPrefix(raw))
	return found[0]
}

// TestStaleBatchSplitByPolicySendsEveryRoute re-advertises two stale routes the
// peer was sent under an older export policy, and the new one edits only one.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the
// route is further advertised".
//
// VALIDATES: both routes reach the peer with LLGR_STALE, each with its own edits.
// PREVENTS: the routes outside the policy's first group being neither sent nor
// withdrawn, so that the peer keeps them as fresh.
func TestStaleBatchSplitByPolicySendsEveryRoute(t *testing.T) {
	for _, rail := range splitRails {
		t.Run(rail.name, func(t *testing.T) {
			f, readvertise := newSplitFixture(t, rail, splitExternalAS, "continue", splitEdited)

			before := len(f.conn.written())
			sent, err := readvertise()
			require.NoError(t, err)
			assert.Equal(t, 2, sent)

			bodies := updateBodies(t, f.conn.written()[before:])
			require.Len(t, bodies, 2, "one UPDATE per route")
			edited := requireSplitAnnounced(t, bodies, splitEdited)
			other := requireSplitAnnounced(t, bodies, splitOther)
			assert.True(t, holdsLLGRStale(t, edited))
			assert.True(t, holdsLLGRStale(t, other))
			assert.Contains(t, decodeCommunities(t, edited), testCommunity(65000, 10))
			assert.NotContains(t, decodeCommunities(t, other), testCommunity(65000, 10))
			assert.Equal(t, 2, f.heldRoutes())
		})
	}
}

// TestStaleBatchPartlyRejectedWithdrawsTheRest re-advertises two stale routes the
// peer was sent under an older export policy, and the new one rejects one.
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be
// withdrawn from service by means of an UPDATE message (see 9.2)."
//
// VALIDATES: the accepted route is sent with LLGR_STALE, the rejected one is
// withdrawn, and the Adj-RIB-Out holds the accepted one alone.
// PREVENTS: the rejected route staying with the peer as fresh.
func TestStaleBatchPartlyRejectedWithdrawsTheRest(t *testing.T) {
	for _, rail := range splitRails {
		t.Run(rail.name, func(t *testing.T) {
			f, readvertise := newSplitFixture(t, rail, splitExternalAS, "deny", splitEdited)

			before := len(f.conn.written())
			sent, err := readvertise()
			require.NoError(t, err)
			assert.Equal(t, 2, sent, "an announcement and a withdrawal")

			bodies := updateBodies(t, f.conn.written()[before:])
			require.Len(t, bodies, 2)
			accepted := requireSplitAnnounced(t, bodies, splitEdited)
			assert.True(t, holdsLLGRStale(t, accepted))
			var announced, withdrawn []netip.Prefix
			for _, body := range bodies {
				announced = append(announced, updatePrefixes(t, body, false)...)
				withdrawn = append(withdrawn, updatePrefixes(t, body, true)...)
			}
			assert.Equal(t, []netip.Prefix{staleBatchPrefix(splitEdited)}, announced)
			assert.Equal(t, []netip.Prefix{staleBatchPrefix(splitOther)}, withdrawn)

			table := f.peer.session.adjOut
			assert.True(t, snapshotAdjOutRoute(t, table, family.IPv4Unicast, splitEdited).present)
			assert.False(t, snapshotAdjOutRoute(t, table, family.IPv4Unicast, splitOther).present)
		})
	}
}

// TestStaleBatchSplitTowardInternalNeighborDepreferencesEveryRoute splits a stale
// batch toward an internal neighbor without LLGR. The opted-in filter answers as
// llgr-egress does when the neighbor has advertise-llgr-stale enabled.
//
// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be attached to
// the stale routes." and "The stale routes MUST have their LOCAL_PREF set to
// zero."
//
// VALIDATES: both routes carry LLGR_STALE, NO_EXPORT and LOCAL_PREF 0.
// PREVENTS: a route outside the first group staying preferred in that neighbor.
func TestStaleBatchSplitTowardInternalNeighborDepreferencesEveryRoute(t *testing.T) {
	for _, rail := range splitRails {
		if !rail.opted {
			continue
		}
		t.Run(rail.name, func(t *testing.T) {
			f, readvertise := newSplitFixture(t, rail, splitInternalAS, "continue", splitEdited)
			f.answers = map[string]rpc.FilterUpdateOutput{"stale": {
				Action: rpc.FilterModify,
				Sets:   []rpc.FilterSet{staleNoExportSet, staleLocalPrefZeroSet},
			}}

			before := len(f.conn.written())
			sent, err := readvertise()
			require.NoError(t, err)
			assert.Equal(t, 2, sent)

			bodies := updateBodies(t, f.conn.written()[before:])
			for _, raw := range [][]byte{splitEdited, splitOther} {
				body := requireSplitAnnounced(t, bodies, raw)
				assert.True(t, holdsLLGRStale(t, body))
				assert.Contains(t, decodeCommunities(t, body), testCommunity(65535, 65281), "NO_EXPORT")
				preference, present := decodeLocalPref(t, body)
				assert.True(t, present, "LOCAL_PREF is sent")
				assert.Zero(t, preference)
			}
		})
	}
}

// TestStaleBatchTreatedAlikeStaysOneUpdate re-advertises two stale routes under a
// changed policy that edits both the same way.
//
// VALIDATES: the batch is judged once and goes out as one UPDATE.
// PREVENTS: a peer that groups updates being sent one route per message whenever
// its export policy changed.
func TestStaleBatchTreatedAlikeStaysOneUpdate(t *testing.T) {
	for _, rail := range splitRails {
		t.Run(rail.name, func(t *testing.T) {
			f, readvertise := newSplitFixture(t, rail, splitExternalAS, "deny", splitEdited, splitOther)

			before := len(f.conn.written())
			sent, err := readvertise()
			require.NoError(t, err)
			assert.Equal(t, 1, sent)

			bodies := updateBodies(t, f.conn.written()[before:])
			require.Len(t, bodies, 1)
			assert.ElementsMatch(t, []netip.Prefix{staleBatchPrefix(splitEdited), staleBatchPrefix(splitOther)},
				updatePrefixes(t, bodies[0], false))
			assert.True(t, holdsLLGRStale(t, bodies[0]))
			assert.Contains(t, decodeCommunities(t, bodies[0]), testCommunity(65000, 10))
		})
	}
}

// TestUnownedStaleBatchPartlyRejectedWithdrawsNothing re-advertises a batch that
// names no sent receipt, under a policy that rejects one of its two routes.
//
// VALIDATES: the accepted route is sent, and nothing is withdrawn.
// PREVENTS: judging the routes one at a time lifting the rule that an unowned
// batch cannot say whose route it would withdraw.
func TestUnownedStaleBatchPartlyRejectedWithdrawsNothing(t *testing.T) {
	f, readvertise := newSplitFixture(t, splitRails[0], splitExternalAS, "deny", splitEdited)
	f.batch.SentOwnerMessage = 0

	before := len(f.conn.written())
	sent, err := readvertise()
	require.NoError(t, err)
	assert.Equal(t, 1, sent, "the announcement alone")

	bodies := updateBodies(t, f.conn.written()[before:])
	require.Len(t, bodies, 1)
	assert.Equal(t, []netip.Prefix{staleBatchPrefix(splitEdited)}, updatePrefixes(t, bodies[0], false))
	assert.Empty(t, updatePrefixes(t, bodies[0], true))
	assert.True(t, snapshotAdjOutRoute(t, f.peer.session.adjOut, family.IPv4Unicast, splitOther).present)
}

// TestSplitStaleBatchRetriesOneRouteAlone changes the export policy again while
// the second route of a divided batch is being judged.
//
// VALIDATES: that route is judged again, and each route is sent once.
// PREVENTS: the retry sending the first route a second time, or losing the second.
func TestSplitStaleBatchRetriesOneRouteAlone(t *testing.T) {
	f, readvertise := newSplitFixture(t, splitRails[0], splitExternalAS, "continue", splitEdited)
	asked := 0
	f.respond = func(rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
		asked++
		if asked == 2 {
			f.peer.mu.Lock()
			f.peer.noteExportPolicyChangeLocked()
			f.peer.mu.Unlock()
		}
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
	}

	before := len(f.conn.written())
	sent, err := readvertise()
	require.NoError(t, err)
	assert.Equal(t, 2, sent)
	assert.Equal(t, 3, asked, "the first route once, the second twice")

	bodies := updateBodies(t, f.conn.written()[before:])
	require.Len(t, bodies, 2)
	requireSplitAnnounced(t, bodies, splitEdited)
	requireSplitAnnounced(t, bodies, splitOther)
}

// TestStaleLossOf pins which accepting runs leave a route without an answer.
//
// VALIDATES: a body with no route left is a withdrawal, a route missing from a
// body of several divides it, and a withdrawal the run names answers for it.
// PREVENTS: a batch divided, or withdrawn, whose routes all have an answer.
func TestStaleLossOf(t *testing.T) {
	attrs := buildTestIPv4Attrs([]uint32{splitExternalAS}, "10.0.0.1", 200, 0, false)
	both := slices.Concat(splitEdited, splitOther)
	cases := []struct {
		name     string
		judgeAll bool
		routes   int
		input    []byte
		judged   []byte
		groups   int
		removals [][]byte
		want     staleLoss
	}{
		{name: "not rewritten", judgeAll: true, routes: 2, input: both, want: staleLossNone},
		{name: "rewritten whole", judgeAll: true, routes: 2, input: both, judged: makeUpdateBody(nil, attrs, both), want: staleLossNone},
		{name: "one route missing", judgeAll: true, routes: 2, input: both, judged: makeUpdateBody(nil, attrs, splitEdited), want: staleLossSome},
		{name: "another group", judgeAll: true, routes: 2, input: both, judged: makeUpdateBody(nil, attrs, splitEdited), groups: 1, want: staleLossSome},
		{name: "a removal answers", judgeAll: true, routes: 2, input: both, judged: makeUpdateBody(nil, attrs, splitEdited),
			removals: [][]byte{makeUpdateBody(splitOther, nil, nil)}, want: staleLossNone},
		{name: "the body withdraws it", judgeAll: true, routes: 2, input: both, judged: makeUpdateBody(splitOther, attrs, splitEdited), want: staleLossNone},
		{name: "no route left of several", judgeAll: true, routes: 2, input: both, judged: makeUpdateBody(nil, attrs, nil), want: staleLossAll},
		{name: "no route left of one", judgeAll: true, routes: 1, input: splitEdited, judged: makeUpdateBody(nil, attrs, nil), want: staleLossAll},
		{name: "opted members alone", routes: 2, input: both, judged: makeUpdateBody(nil, attrs, splitEdited), want: staleLossNone},
		{name: "a body the writer refuses", judgeAll: true, routes: 2, input: both, judged: []byte{0}, want: staleLossNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chain := staleChain{judgeAll: tc.judgeAll, routes: tc.routes}
			input := staleBody{bytes: makeUpdateBody(nil, attrs, tc.input), ctxID: bgpctx.APIContextID}
			judged := staleBody{bytes: tc.judged, ctxID: bgpctx.APIContextID}
			assert.Equal(t, tc.want, staleLossOf(&chain, input, judged, make([]libraryGroupResult, tc.groups), tc.removals))
		})
	}
}
