package rib

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

func TestASPathRegexpSeparatesWholeASNumbers(t *testing.T) {
	_, _, _, stages, problem := parsePipelineOperations(ribPipe("limit", "regexp", "_64501_(64502|64503)$"))
	require.Empty(t, problem)
	require.Len(t, stages, 1)
	src := &sliceSource{items: []RouteItem{
		{Peer: "partial", OutRoute: &Route{ASPath: []uint32{164501, 64502}}},
		{Peer: "matches", OutRoute: &Route{ASPath: []uint32{64496, 64501, 64503}}},
		{Peer: "wrong-end", OutRoute: &Route{ASPath: []uint32{64501, 64502, 64504}}},
	}}
	filter := stages[0].apply(src)
	item, ok := filter.Next()
	require.True(t, ok)
	require.Equal(t, "matches", item.Peer)
	_, ok = filter.Next()
	require.False(t, ok)
}

func TestRIBRegexRejectsInvalidSyntax(t *testing.T) {
	_, _, _, _, problem := parsePipelineOperations(ribPipe("limit", "regexp", "["))
	require.Contains(t, problem, `internal fault: the RIB was handed | limit regexp "["`, "the as-path-regexp kind judges the syntax; the RIB only converts")
}

func TestRIBCommunityRejectsInvalidInput(t *testing.T) {
	_, _, _, _, problem := parsePipelineOperations(ribPipe("limit", "community", "65536:7"))
	require.Contains(t, problem, `internal fault: the RIB was handed | limit community "65536:7"`, "the community kind judges the value; the RIB only converts")
}

func TestCIDROnlyFiltersNaturalMasksAndOtherFamilies(t *testing.T) {
	_, _, _, stages, problem := parsePipelineOperations(ribPipe("cidr-only", "count"))
	require.Empty(t, problem)
	require.Len(t, stages, 2)
	src := &sliceSource{items: []RouteItem{
		{Family: family.IPv4Unicast, Prefix: "10.0.0.0/8"},
		{Family: family.IPv4Unicast, Prefix: "172.16.0.0/16"},
		{Family: family.IPv4Unicast, Prefix: "192.0.2.0/24"},
		{Family: family.IPv4Unicast, Prefix: "10.0.0.0/16"},
		{Family: family.IPv4Unicast, Prefix: "192.0.2.0/25"},
		{Family: family.IPv6Unicast, Prefix: "2001:db8::/48"},
	}}
	filter := stages[1].apply(stages[0].apply(src))
	require.Equal(t, 2, filter.Meta().Count)
}
