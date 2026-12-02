package rib

import (
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_aspath"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community_match"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestNamedRouteInspectionUsesConfiguredLists(t *testing.T) {
	r := newTestRIBManager(t)
	cfg, read, err := parseRIBConfig([]sdk.ConfigSection{{
		Root: "policy",
		Data: `{"as-path-list":{"transit":{"entry":[
			{"regex":"(^| )64512( |$)","action":"reject"},
			{"regex":"^65001","action":"accept"}
		]}},"community-match":{"customers":{"entry":[
			{"community":"65000:200","action":"reject"},
			{"community":"65000:100","action":"accept"}
		]}}}`,
	}})
	require.NoError(t, err)
	require.True(t, read)
	r.inspectionPolicy.Store(cfg.inspectionPolicy)

	// Two locally retained builds, one for each encoding used by candidate
	// origins. Both carry 65001 and a permitted community. The second also
	// carries a community denied by the first list entry.
	allowed := []byte{0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xE9, 0xC0, 8, 4, 0xFD, 0xE8, 0, 100}
	denied := []byte{0x40, 2, 4, 2, 1, 0xFD, 0xE9, 0xC0, 8, 8, 0xFD, 0xE8, 0, 100, 0xFD, 0xE8, 0, 200}
	first := RouteItem{originBuild: &rpc.OriginBuild{Attributes: allowed, ASPathKnown: true, ASPathASN4: true}}
	second := RouteItem{originBuild: &rpc.OriginBuild{Attributes: denied, ASPathKnown: true}}
	_, _, _, stages, problem := parsePipelineOperations(ribPipe("as-path-list", "transit", "community-list", "customers"))
	require.Empty(t, problem)
	require.NoError(t, r.bindInspectionPolicies(scopeCandidates, stages))
	run := inspectionRun{}
	for _, test := range []struct {
		item     RouteItem
		stage    int
		selected bool
	}{
		{first, 0, true},
		{second, 0, true},
		{first, 1, true},
		{second, 1, false},
	} {
		matches, err := run.matches(stages[test.stage].policyMatch, test.item)
		require.NoError(t, err)
		require.Equal(t, test.selected, matches)
	}

	// Accepted learned paths use the actual retained pool fields, not
	// destination-specific export attributes.
	in := storage.NewPeerRIB("192.0.2.1")
	defer in.Clear()
	in.Insert(family.IPv4Unicast, allowed, []byte{24, 203, 0, 113})
	in.IterateSorted(func(_ family.Family, _ []byte, entry storage.RouteEntry) bool {
		item := RouteItem{HasInEntry: true, InEntry: entry}
		for _, stage := range stages {
			matches, err := run.matches(stage.policyMatch, item)
			require.NoError(t, err)
			require.True(t, matches)
		}
		return true
	})
}

func TestNamedRouteInspectionRefusesUnknownListsAndWrongScopes(t *testing.T) {
	r := newTestRIBManager(t)
	unknown := r.showPipeline("*", ribPipe("community-list", "unknown"))
	require.ErrorContains(t, unknown.(pipelineRefusal).reason, `policy has no community-match named "unknown"`)
	advertised := r.showPipeline("*", ribPipe("advertised", "as-path-list", "transit"))
	require.ErrorContains(t, advertised.(pipelineRefusal).reason, "requires the candidates or received route scope")
}
