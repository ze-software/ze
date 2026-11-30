// Design: docs/architecture/update-building.md -- local origin duplicate suppression in Adj-RIB-Out.
// Related: selected_origin_duplicate_test.go -- installed revision and recording-connection assertions.
// Related: selected_origin_writer_test.go -- origin receipt and selected-route fixtures.
package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a replacement origin receipt keeps a local IPv4 advertisement
// installed at its new selected revision without repeating its final UPDATE.
// PREVENTS: counting a duplicate as newly sent or suppressing a changed ORIGIN.
// RFC requirement: RFC4271-9.2-1 positive -- a fresh ordinary selection of the same locally originated IPv4 unicast route leaves the peer connection's recorded bytes unchanged.
// RFC requirement: RFC4271-9.2-1 negative -- changing ORIGIN from IGP to INCOMPLETE for that selected prefix sends a second UPDATE carrying the new ORIGIN.
func TestSelectedOriginDuplicateIPv4Unicast(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	input := selectedOriginBuildInput()
	first, _ := f.issue(t, input, 1)
	answer, err := f.send(t, t.Context(), first)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 1)
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.18.7.0/24")}, updatePrefixes(t, bodies[0], false))

	requireSelectedOriginRepeat(t, f, input, first, 2)

	input.attributes[3] = 2 // ORIGIN changes from IGP to INCOMPLETE.
	changed, _ := f.issue(t, input, 3)
	answer, err = f.send(t, t.Context(), changed)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 2)
	origin, found := bodyPathAttr(t, bodies[1], byte(attribute.AttrOrigin))
	require.True(t, found)
	require.Equal(t, []byte{2}, origin)
}

// VALIDATES: the two old-4.2/api-flow native rules survive independent
// duplicate submissions. A changed traffic-rate is sent, and retiring A
// withdraws its exact native rule while B stays installed at its new revision.
// PREVENTS: treating a replacement receipt as a wire change, losing a rate
// change, or retiring the retained slot during the selected writer's cleanup.
// RFC requirement: RFC4271-9.2-1 positive -- after two distinct locally originated IPv4 FlowSpec rules are advertised, an ordinary reissue of each leaves the peer connection's recorded bytes unchanged.
// RFC requirement: RFC4271-9.2-1 negative -- changing one selected IPv4 FlowSpec rule's traffic rate sends a new UPDATE with that rule's native NLRI and new traffic-rate community.
func TestSelectedOriginDuplicateIPv4FlowSpec(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	negotiateForwardTestFamilies(f.peer, family.IPv4Unicast, fam)
	f.peer.refreshForwardFacts()
	ruleA := selectedOriginBuildInput()
	ruleA.family = fam
	ruleA.native = mustHex(t, "1301200000000002200000000003810605910c38")
	ruleA.attributes = mustHex(t, "40010100400200c010088006000000000000")
	ruleB := ruleA
	ruleB.native = mustHex(t, "0c0120ffffffff0220ffffffff")
	ruleB.attributes = mustHex(t, "40010100400200c0100880060000477fff00")
	firstA, _ := f.issue(t, ruleA, 1)
	firstB, _ := f.issue(t, ruleB, 2)
	for _, route := range []rpc.SelectedRoute{firstA, firstB} {
		answer, err := f.send(t, t.Context(), route)
		require.NoError(t, err)
		require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	}
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 2)
	for i, rule := range []originBuildInput{ruleA, ruleB} {
		reach, found := bodyPathAttr(t, bodies[i], byte(attribute.AttrMPReachNLRI))
		require.True(t, found)
		require.Equal(t, append([]byte{0, 1, 133, 0, 0}, rule.native...), reach)
		rate, found := bodyPathAttr(t, bodies[i], byte(attribute.AttrExtCommunity))
		require.True(t, found)
		require.Equal(t, rule.attributes[len(rule.attributes)-8:], rate)
	}
	requireSelectedOriginRepeat(t, f, ruleA, firstA, 3)
	retainedB := requireSelectedOriginRepeat(t, f, ruleB, firstB, 4)

	ruleA.attributes = mustHex(t, "40010100400200c01008800600003f800000")
	changedA, _ := f.issue(t, ruleA, 5)
	answer, err := f.send(t, t.Context(), changedA)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 3)
	reach, found := bodyPathAttr(t, bodies[2], byte(attribute.AttrMPReachNLRI))
	require.True(t, found)
	require.Equal(t, append([]byte{0, 1, 133, 0, 0}, ruleA.native...), reach)
	action, found := bodyPathAttr(t, bodies[2], byte(attribute.AttrExtCommunity))
	require.True(t, found)
	require.Equal(t, mustHex(t, "800600003f800000"), action)

	absent := rpc.SelectedRoute{Kind: rpc.SelectedRouteAbsent, Family: fam.String(), KeyNLRI: ruleA.native, Revision: 6}
	answer, err = f.send(t, t.Context(), absent)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedAbsent, answer.Results[0].Outcome)
	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 4)
	unreach, found := bodyPathAttr(t, bodies[3], byte(attribute.AttrMPUnreachNLRI))
	require.True(t, found)
	require.Equal(t, append([]byte{0, 1, 133}, ruleA.native...), unreach)
	require.Len(t, f.peer.adjOut.routes, 1)
	require.Len(t, f.peer.adjOut.selectedPaths, 1)
	require.Equal(t, retainedB, selectedOriginInstalledAttempt(t, f, firstB, 4))
	readmitted, _ := f.issue(t, ruleA, 7)
	answer, err = f.send(t, t.Context(), readmitted)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 5)
	require.Equal(t, bodies[2], bodies[4], "reannouncing the withdrawn rule owes its complete advertisement")
	require.Equal(t, retainedB, selectedOriginInstalledAttempt(t, f, firstB, 4))
}
