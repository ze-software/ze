// Design: docs/architecture/plugin/rib-storage-design.md -- the AS an aggregate is originated from
// Related: aggregate.go -- aggregateOriginAS, aggregateBriefASPath, aggregateAtomic
//
// VALIDATES: an aggregate with no brief-origin-as is originated from this
// router's own AS, whatever contributes to it, and is not made at all while
// that AS is not known.
// PREVENTS: an origin AS that follows the contributors, which RPKI origin
// validation then refuses for some sets of contributors (RFC 9774 Section 5.1).

package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// requireLocalOrigin reads the aggregate where consumers and peers do: no AS in
// the AS_PATH, so the AS an external session prepends is the origin.
func requireLocalOrigin(t *testing.T, sent *aggCapture, atomic bool) {
	t.Helper()
	change, found := sent.lastChangeFor(aggTestPrefix)
	require.True(t, found, "no best-change event")
	require.Empty(t, decodeWireASPath4(t, change.Attributes))
	_, atomics := countAttrs(change.Attributes, attribute.AttrAtomicAggregate)

	command, found := sent.lastCommandContaining(aggTestPrefix.String())
	require.True(t, found, "no peer was sent the aggregate")
	require.NotContains(t, command, "as-path")
	if atomic {
		require.Equal(t, 1, atomics, "AS numbers were left out")
		require.Contains(t, command, " atomic-aggregate")
		return
	}
	require.Zero(t, atomics, "no AS number was left out")
	require.NotContains(t, command, "atomic-aggregate")
}

// The routes are R1, R2 and R4 of RFC 9774 Appendix B, where plain brief
// aggregation gives the origin 64501, then none, then 64501 again.
//
// RFC requirement: RFC9774-5.2-2 positive -- the contributor's AS 64501 is left out of the AS_PATH, and the aggregate carries one ATOMIC_AGGREGATE in the best-change event and in the command sent to the peer
func TestAggregateOriginIsTheLocalASWhoeverContributes(t *testing.T) {
	r, _, sent := newAggregateTestRIB(t, nil, aggTestPeer)
	installAggregateTestConfig(t, r, aggTestConfig())

	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, aggTestContributor,
		aggTestRoute([]uint32{64501}, 10))
	requireLocalOrigin(t, sent, true)
	first, active := r.ActiveAggregate(aggTestPrefix)
	require.True(t, active)

	// Neither a second contributor nor the loss of the first changes the route,
	// so no consumer and no peer hears of either.
	sent.reset()
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, aggTestSecond,
		aggTestRoute([]uint32{64502}, 10))
	third := netip.MustParsePrefix("10.3.0.0/16")
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, third,
		aggTestRoute([]uint32{64504, 64501}, 10))
	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestContributor)

	last, active := r.ActiveAggregate(aggTestPrefix)
	require.True(t, active)
	require.Equal(t, first.Attributes, last.Attributes)
	_, changed := sent.lastChangeFor(aggTestPrefix)
	require.False(t, changed, "the origin did not change and a best-change event says it did")
	_, sentAgain := sent.lastCommandContaining(aggTestPrefix.String())
	require.False(t, sentAgain, "the origin did not change and the aggregate was sent again")
}

// RFC requirement: RFC9774-5.2-2 negative -- the contributor's AS_PATH is empty, so no AS is left out, and the aggregate carries no ATOMIC_AGGREGATE in the best-change event or in the command sent to the peer
func TestAggregateOfRoutesWithNoASPathIsNotAtomic(t *testing.T) {
	r, _, sent := newAggregateTestRIB(t, nil, aggTestPeer)
	installAggregateTestConfig(t, r, aggTestConfig())

	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestLocalAS, family.IPv4Unicast, aggTestContributor,
		aggTestRoute(nil, 10))
	requireLocalOrigin(t, sent, false)
}

// The AGGREGATOR attribute is off in every case: it needs the local AS as well,
// and would hide the refusal this test is about.
func TestAggregateWithNoKnownOriginASIsNotCreated(t *testing.T) {
	config := func(entry map[string]any) map[string]any {
		entry["prefix"] = aggTestPrefix.String()
		entry["aggregator"] = "false"
		return map[string]any{"aggregate": map[string]any{aggTestPrefix.String(): entry}}
	}
	r, loc, sent := newAggregateTestRIB(t, nil, aggTestPeer)
	raw, err := json.Marshal(map[string]any{"bgp": config(map[string]any{})})
	require.NoError(t, err)
	_, _, err = parseRIBConfig([]sdk.ConfigSection{{Root: "bgp", Data: string(raw)}})
	require.ErrorIs(t, err, errAggregateNoOriginAS)
	require.ErrorContains(t, err, "brief-origin-as")

	// The parser refuses this rule, so it is installed beneath the parser: the
	// RIB makes no aggregate for it either.
	unformable := unconfiguredRIB()
	unformable.aggregates = aggregateConfig{Rules: []aggregateRule{{Prefix: aggTestPrefix, Family: family.IPv4Unicast}}}
	require.NoError(t, r.installConfig(unformable, false))
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, aggTestContributor,
		aggTestRoute([]uint32{aggTestPeerAS}, 10))

	_, active := r.ActiveAggregate(aggTestPrefix)
	require.False(t, active)
	_, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.False(t, found)
	_, announced := sent.lastCommandContaining(aggTestPrefix.String())
	require.False(t, announced)

	_, _, err = aggregateBriefASPath(aggregateRule{}, aggregateSpeaker{}, []aggregateContributor{{ASPath: []uint32{aggTestPeerAS}}})
	require.ErrorIs(t, err, errAggregateNoOriginAS)

	// An origin the operator names needs no local AS.
	installAggregateTestConfig(t, r, config(map[string]any{"brief-origin-as": "65010"}))
	agg, active := r.ActiveAggregate(aggTestPrefix)
	require.True(t, active)
	require.Equal(t, []uint32{aggTestPeerAS}, agg.ASPath)

	// The local AS arriving is a config change, and it makes the aggregate.
	known := config(map[string]any{})
	known["session"] = map[string]any{"asn": map[string]any{"local": "65000"}}
	sent.reset()
	installAggregateTestConfig(t, r, known)
	requireLocalOrigin(t, sent, true)
}
