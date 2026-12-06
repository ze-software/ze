package policychain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/policy"
)

// TestChainSameMembersLeavesTheFinalAside asks whether two chains compiled
// from the same members under different finals are told apart by SameDecisions
// and held alike by SameMembers.
//
// VALIDATES: the chain config loading compiles for an absent export policy
// (CompileUnconfigured) and the one it compiles for `final accept` (Compile),
// both over the implied next-hop:auto member, answer SameMembers true and
// SameDecisions false; a different member or base answers SameMembers false.
// PREVENTS: SameMembers reading the final or the unconfigured mark, which
// would make every change of final look like a change of member.
func TestChainSameMembersLeavesTheFinalAside(t *testing.T) {
	// The test binary links no bgp/config, so the production "bgp export"
	// attachment is not registered here; nexthop_intent_test.go registers an
	// export attachment that carries next-hop for next-hop:auto.
	const attachment = testAttachmentNextHopExport
	auto := []Member{{Name: BuiltinNextHopAuto}}

	unconfigured, err := CompileUnconfigured(attachment, nil, auto, Bases{})
	require.NoError(t, err)
	accept, err := Compile(attachment, nil, auto, policy.FinalAccept, Bases{})
	require.NoError(t, err)
	reject, err := Compile(attachment, nil, auto, policy.FinalReject, Bases{})
	require.NoError(t, err)

	assert.True(t, unconfigured.SameMembers(accept), "an absent policy and final accept run the same member")
	assert.True(t, accept.SameMembers(unconfigured))
	assert.False(t, unconfigured.SameDecisions(accept))

	assert.True(t, accept.SameMembers(reject), "the finals differ, the members do not")
	assert.False(t, accept.SameDecisions(reject))

	assert.True(t, accept.SameMembers(accept))
	assert.True(t, accept.SameDecisions(accept))

	self, err := Compile(attachment, nil, []Member{{Name: BuiltinNextHopSelf}}, policy.FinalAccept, Bases{})
	require.NoError(t, err)
	assert.False(t, accept.SameMembers(self), "a different member is a different chain")

	based, err := Compile(attachment, nil, auto, policy.FinalAccept, Bases{LocalPreference: 200})
	require.NoError(t, err)
	assert.False(t, accept.SameMembers(based), "a different base changes what a member computes")
}
