package vrfnet

import (
	"maps"
	"slices"
	"testing"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- on every system, and for a list no kernel
// gave, the links inside an instance are the marked VRF devices and their members. A
// member of a member, and a link with no master beside a link with index 0, are outside.
// PREVENTS: a backend whose list has no kernel index getting another rule.
//
// MUTATION: take the test of the kind or that of the alias out of isInstance, or isMember
// out of LinksInside.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	links := []Link{
		{Index: 0},
		{Index: 1, Master: 10}, // before its device: the order of a list means nothing
		{Index: 10, Kind: "vrf", Alias: OwnedAliasPrefix + "red"},
		{Index: 11, Kind: "vrf", Alias: "made by hand"},
		{Index: 2, Master: 11},
		{Index: 12, Kind: "bridge", Alias: OwnedAliasPrefix + "bridge"},
		{Index: 3, Master: 12},
		{Index: 4, Master: 1},
		{Index: 5},
	}
	if got := slices.Sorted(maps.Keys(LinksInside(links))); !slices.Equal(got, []int{1, 10}) {
		t.Errorf("the links inside an instance are %v, want [1 10]", got)
	}
	if got := LinksInside(nil); len(got) != 0 {
		t.Errorf("no link gives %v, want none", got)
	}
}
