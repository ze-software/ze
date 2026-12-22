package filterapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/policy"
)

// finalLibraryChain is a library chain that, like policychain.Chain, holds its
// members and the final it was compiled under.
type finalLibraryChain struct {
	members string
	final   policy.Final
}

func (finalLibraryChain) Refused() uint64 { return 0 }

func (c finalLibraryChain) SameDecisions(other LibraryChain) bool {
	o, ok := other.(finalLibraryChain)
	return ok && c == o
}

func (c finalLibraryChain) SameMembers(other LibraryChain) bool {
	o, ok := other.(finalLibraryChain)
	return ok && c.members == o.members
}

func (finalLibraryChain) NamesExternalFilter(_, _ string) bool { return false }

func (finalLibraryChain) ExternalFilters() []ExternalFilter { return nil }

func (finalLibraryChain) CanAcceptEarly() bool { return false }

// TestSameMembersLeavesTheFinalAside asks whether SameMembers separates a
// change of final from a change of the chain a route runs.
//
// VALIDATES: two policies with the same members answer SameMembers true
// whatever their finals (accept, reject, absent), with and without a library
// chain compiled under each final, while SameDecisions still tells them apart;
// a different member, a failed member, a different library member or a
// library on one side only answers false.
// PREVENTS: a caller that already acted on a change of final treating a
// change of member as covered; SameDecisions losing its final comparison; and
// SameMembers answering false for every reload because each library chain
// carries its own final.
func TestSameMembersLeavesTheFinalAside(t *testing.T) {
	refs := []policy.Ref{{Name: "bgp-filter-community:ONE"}}
	accept, err := NewPolicy(refs, policy.FinalAccept)
	require.NoError(t, err)
	reject, err := NewPolicy(refs, policy.FinalReject)
	require.NoError(t, err)
	absent := InternalPolicy(refs)
	other, err := NewPolicy([]policy.Ref{{Name: "bgp-filter-community:TWO"}}, policy.FinalAccept)
	require.NoError(t, err)

	assert.True(t, accept.SameMembers(accept))
	assert.True(t, accept.SameDecisions(accept))

	assert.True(t, accept.SameMembers(reject), "the finals differ, the members do not")
	assert.False(t, accept.SameDecisions(reject))

	assert.True(t, absent.SameMembers(accept), "an absent policy and a configured one run the same members")
	assert.False(t, absent.SameDecisions(accept))

	assert.False(t, accept.SameMembers(other), "a different member is a different chain")
	assert.False(t, accept.SameMembers(accept.WithFailedMember("bgp-filter-community:ONE")),
		"a failed member changes what the chain decides")

	absentLibrary := absent.WithLibrary(finalLibraryChain{members: "one"})
	acceptLibrary := accept.WithLibrary(finalLibraryChain{members: "one", final: policy.FinalAccept})
	assert.True(t, absentLibrary.SameMembers(acceptLibrary), "the library chains differ only in the final each was compiled under")
	assert.False(t, absentLibrary.SameDecisions(acceptLibrary))
	assert.True(t, acceptLibrary.SameDecisions(acceptLibrary))

	assert.False(t, acceptLibrary.SameMembers(accept.WithLibrary(finalLibraryChain{members: "two", final: policy.FinalAccept})),
		"a different library member is a different chain")
	assert.False(t, acceptLibrary.SameMembers(accept), "a library chain on one side only is a different chain")
	assert.False(t, accept.SameMembers(acceptLibrary))
}
