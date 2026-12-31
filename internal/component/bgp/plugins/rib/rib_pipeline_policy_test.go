package rib

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_aspath"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community_match"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestNamedRouteInspectionUsesConfiguredLists(t *testing.T) {
	r := newTestRIBManager(t)
	cfg, read, err := parseRIBConfig([]sdk.ConfigSection{{
		Root: "policy",
		Data: `{"as-path-list":{"transit":{"entry":[
			{"regex":"^65001"}
		]}},"community-match":{"customers":{"entry":[
			{"community":"65000:100"}
		]}}}`,
	}})
	require.NoError(t, err)
	require.True(t, read)
	r.inspectionPolicy.Store(cfg.inspectionPolicy)

	// Two locally retained builds, one for each encoding used by candidate
	// origins. Both carry 65001; the first carries 65000:100 (in customers)
	// while the second carries only 65000:200 (not in customers).
	allowed := []byte{0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xE9, 0xC0, 8, 4, 0xFD, 0xE8, 0, 100}
	other := []byte{0x40, 2, 4, 2, 1, 0xFD, 0xE9, 0xC0, 8, 4, 0xFD, 0xE8, 0, 200}
	first := RouteItem{originBuild: &rpc.OriginBuild{Attributes: allowed, ASPathKnown: true, ASPathASN4: true}}
	second := RouteItem{originBuild: &rpc.OriginBuild{Attributes: other, ASPathKnown: true}}
	_, _, _, stages, problem := parsePipelineOperations(ribPipe("limit", "as-path-list", "transit", "limit", "community-list", "customers"))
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
		matches, err := run.matches(stages[test.stage].policyMatch, &test.item)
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
			matches, err := run.matches(stage.policyMatch, &item)
			require.NoError(t, err)
			require.True(t, matches)
		}
		return true
	})
}

// TestNamedRouteInspectionRefusesUnknownListsAndWrongScopes proves the RIB,
// which owns the configured lists, refuses a `| limit community-list` or
// `| limit as-path-list` name no list holds, listing the held names, and
// refuses a scope the inspection cannot read.
//
// VALIDATES: the owner-name rule of a name-kind key: problem, a why listing
// the configured lists of that type (or saying none is configured), and a
// pasteable fix naming a held list.
// PREVENTS: an unknown list name answering no rows, which reads as "no route
// matches the list".
func TestNamedRouteInspectionRefusesUnknownListsAndWrongScopes(t *testing.T) {
	r := newTestRIBManager(t)
	unknown := r.showPipeline("*", ribPipe("limit", "community-list", "unknown"))
	refusal := requireOperatorError(t, requirePipelineRefusal(t, unknown).reason)
	require.Equal(t, `no community-match named "unknown"`, refusal.Problem())
	require.Equal(t, "No community-match is configured under policy.", refusal.Why())
	require.Equal(t, "ze show rib bgp | candidates", refusal.Fix())

	advertised := r.showPipeline("*", ribPipe("advertised", "limit", "as-path-list", "transit"))
	require.ErrorContains(t, requirePipelineRefusal(t, advertised).reason, "requires the candidates or received route scope")

	cfg, read, err := parseRIBConfig([]sdk.ConfigSection{{
		Root: "policy",
		Data: `{"as-path-list":{"transit":{"entry":[{"regex":"^65001"}]},"peering":{"entry":[{"regex":"^65002"}]}},` +
			`"community-match":{"customers":{"entry":[{"community":"65000:100"}]}}}`,
	}})
	require.NoError(t, err)
	require.True(t, read)
	r.inspectionPolicy.Store(cfg.inspectionPolicy)

	missing := r.showPipeline("*", ribPipe("received", "limit", "as-path-list", "nope"))
	refusal = requireOperatorError(t, requirePipelineRefusal(t, missing).reason)
	require.Equal(t, `no as-path-list named "nope"`, refusal.Problem())
	require.Equal(t, "The configured as-path-list names are peering, transit.", refusal.Why(),
		"only as-path-list names are listed, never the community-match ones")
	require.Equal(t, "ze show rib bgp | limit as-path-list peering | received", refusal.Fix())
}

// requirePipelineRefusal answers got as the pipeline refusal it must be,
// failing the test with what the pipeline answered instead.
func requirePipelineRefusal(t *testing.T, got any) pipelineRefusal {
	t.Helper()
	refusal, refused := got.(pipelineRefusal)
	require.True(t, refused, "want a pipeline refusal, got %v", got)
	return refusal
}

// requireOperatorError answers err as the operator error it must be.
func requireOperatorError(t *testing.T, err error) *opererr.Error {
	t.Helper()
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "want an operator error, got %v", err)
	return refusal
}
