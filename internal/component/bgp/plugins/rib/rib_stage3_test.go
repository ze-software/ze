// Design: docs/architecture/plugin/rib-storage-design.md -- Stage 3 show rib bgp unification
// Related: rib.go, rib_commands.go, rib_pipeline.go, rib_pipeline_detail.go, rib_status_counts.go
package rib

import (
	"encoding/binary"
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type stage3MockPTRResolver struct {
	results map[string][]string
}

func (m *stage3MockPTRResolver) ResolvePTR(addr string) ([]string, error) {
	return m.results[addr], nil
}

// TestShowBGPRIBRecursiveProvenance verifies lazy provenance expansion (AC-6,
// R-8) on `show rib bgp`: plain `| limit exact` and `| limit covering` omit
// provenance fields, while adding `| recursive` or `| depth 2` enriches
// matching routes with `attributes-changed-at`, `source-peer-owner`,
// `source-connection-id`, `source-router-id`, `peer-type`,
// `advertised-peers`, and `learned-best-path` (omitting empty fields), and
// verifies uniform `attributes` nesting across `show rib bgp` and `| best`.
func TestShowBGPRIBRecursiveProvenance(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	fam := family.IPv4Unicast
	attrs := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001, testWireCommunity)

	peer1Addr := netip.MustParseAddr("192.0.2.1")
	peer2Addr := netip.MustParseAddr("192.0.2.2")
	routerID := binary.BigEndian.Uint32(peer1Addr.AsSlice())

	r.peerMeta[11] = &peerMetadata{
		Address:        peer1Addr,
		ConnectionID:   7,
		PeerASN:        65001,
		LocalASN:       65000,
		IsIBGP:         false,
		RemoteRouterID: routerID,
	}
	r.peerNames[11] = "edge1"
	r.peerMeta[22] = &peerMetadata{
		Address:      peer2Addr,
		ConnectionID: 9,
		PeerASN:      65002,
		LocalASN:     65000,
	}

	in1 := storage.NewPeerRIB(peer1Addr.String())
	pfxAdv := netip.MustParsePrefix("203.0.113.0/24")
	pfxQuiet := netip.MustParsePrefix("198.51.100.0/24")
	srcRef := storage.NewSourceReference(11, 7, nil)
	r.insertPoolNLRIs(in1, fam, []byte{24, 203, 0, 113}, attrs, false, 101, 0, 11, false, srcRef)
	r.insertPoolNLRIs(in1, fam, []byte{24, 198, 51, 100}, attrs, false, 102, 0, 11, false, srcRef)
	r.bgpPeers[11] = in1

	// Advertise 203.0.113.0/24 to peer 22 with matching source provenance;
	// leave 198.51.100.0/24 unadvertised to verify omission when empty.
	r.ribOut.Set(22, fam, ribOutKey{Prefix: pfxAdv}, ribOutEntry{
		SourceOwner: 11, SourceConnectionID: 7, SourceMessageID: 101,
	})
	r.noteSentPathIDLocked(22, fam, 0)

	// Recompute best path for 203.0.113.0/24 so learned-best-path is populated.
	r.reconcileBestPath(fam, []byte{24, 203, 0, 113})

	decodeRoutes := func(t *testing.T, pipes ...sdk.PipeOperation) []map[string]any {
		t.Helper()
		status, data, err := r.handleCommand(cmdShowRIB, "*", nil, pipes...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		var env struct {
			Routes []map[string]any `json:"routes"`
		}
		require.NoError(t, json.Unmarshal([]byte(dataStr(t, data)), &env))
		return env.Routes
	}

	// Default exact lookup omits provenance fields lazily and keeps attributes nested.
	plain := decodeRoutes(t, sdk.PipeOperation{Name: filterLimit, Args: []string{filterExact, pfxAdv.String()}})
	require.Len(t, plain, 1)
	assert.Equal(t, pfxAdv.String(), plain[0][rowKeyPrefix])
	attrsObj, ok := plain[0][rowKeyAttributes].(map[string]any)
	require.True(t, ok, "path attributes must be nested under attributes")
	assert.Equal(t, "10.0.0.1", plain[0]["next-hop"], "the next hop is the row's core key")
	assert.NotNil(t, attrsObj["as-path"])
	for _, lazyKey := range []string{
		"attributes-changed-at", "source-peer-owner", "source-connection-id",
		"source-router-id", "peer-type", "advertised-peers", "learned-best-path",
	} {
		assert.NotContains(t, attrsObj, lazyKey, "plain exact lookup must omit lazy provenance key %q", lazyKey)
		assert.NotContains(t, plain[0], lazyKey, "provenance key %q never sits beside the core keys", lazyKey)
	}

	// Exact lookup + | recursive and + | depth 2 both populate full provenance.
	for _, tc := range []struct {
		name  string
		pipes []sdk.PipeOperation
	}{
		{
			name: "exact_recursive",
			pipes: []sdk.PipeOperation{
				{Name: filterLimit, Args: []string{filterExact, pfxAdv.String()}},
				{Name: pipeOpRecursive},
			},
		},
		{
			name: "exact_depth_2",
			pipes: []sdk.PipeOperation{
				{Name: filterLimit, Args: []string{filterExact, pfxAdv.String()}},
				{Name: pipeOpDepth, Args: []string{"2"}},
			},
		},
		{
			name: "covering_recursive",
			pipes: []sdk.PipeOperation{
				{Name: filterLimit, Args: []string{filterCovering, "203.0.113.42"}},
				{Name: pipeOpRecursive},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := decodeRoutes(t, tc.pipes...)
			require.Len(t, rows, 1)
			provenance, isRecord := rows[0][rowKeyAttributes].(map[string]any)
			require.True(t, isRecord, "provenance sits under the row's attributes, got %v", rows[0])
			assert.NotEmpty(t, provenance["attributes-changed-at"])
			assert.Equal(t, float64(11), provenance["source-peer-owner"])
			assert.Equal(t, float64(7), provenance["source-connection-id"])
			assert.Equal(t, peer1Addr.String(), provenance["source-router-id"])
			assert.Equal(t, "external", provenance["peer-type"])
			advPeers, ok := provenance["advertised-peers"].([]any)
			require.True(t, ok)
			require.Len(t, advPeers, 1)
			advEntry, ok := advPeers[0].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, peer2Addr.String(), advEntry["peer"])
			assert.NotNil(t, provenance["learned-best-path"])
		})
	}

	// Unadvertised prefix with no learned-best-path omits empty provenance keys.
	quietRows := decodeRoutes(t,
		sdk.PipeOperation{Name: filterLimit, Args: []string{filterExact, pfxQuiet.String()}},
		sdk.PipeOperation{Name: pipeOpRecursive},
	)
	require.Len(t, quietRows, 1)
	quiet, ok := quietRows[0][rowKeyAttributes].(map[string]any)
	require.True(t, ok, "provenance sits under the row's attributes, got %v", quietRows[0])
	assert.Equal(t, float64(11), quiet["source-peer-owner"])
	assert.NotContains(t, quiet, "advertised-peers", "empty advertised-peers must be omitted")

	// | best also nests path attributes uniformly under attributes.
	status, bestData, err := r.handleCommand(cmdShowRIB, "*", nil,
		sdk.PipeOperation{Name: pipeOpBest},
		sdk.PipeOperation{Name: filterLimit, Args: []string{rowKeyFamily, fam.String()}},
	)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	var bestEnv struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal([]byte(dataStr(t, bestData)), &bestEnv))
	require.NotEmpty(t, bestEnv.Routes)
	bestAttrs, ok := bestEnv.Routes[0][rowKeyAttributes].(map[string]any)
	require.True(t, ok, "best rows must keep path attributes nested under attributes")
	assert.NotNil(t, bestAttrs["as-path"])
	assert.Equal(t, "10.0.0.1", bestEnv.Routes[0]["next-hop"], "the next hop is the row's core key")
}

// TestShowBGPRIBStatusRowsAndResolveWiring verifies that `show rib bgp | status`
// emits `route-counts`, `route-counts-by-owner`, and `gr-state` as JSON row
// arrays carrying `address`/`owner`/`peer`, that `| best | status` and
// `| summary` work through the hidden route read, that retired commands are
// removed from `commandDecls()`, and that `| resolve` on `show rib bgp` walks
// the address fields the bgp provider declares.
func TestShowBGPRIBStatusRowsAndResolveWiring(t *testing.T) {
	// Verify commandDecls removed retired commands and declares no address field.
	decls := commandDecls()
	declByName := make(map[string]sdk.CommandDecl, len(decls))
	for _, d := range decls {
		declByName[d.Name] = d
	}
	showDecl, ok := declByName[cmdShowRIB]
	require.True(t, ok, "bgp-rib must declare its route read %q", cmdShowRIB)
	// A provider line renders by the declarations of the provider's own hidden
	// command, never by this one (AC-1 of spec-show-rib-5-bgp-rib).
	assert.Empty(t, showDecl.AddressFields)
	for _, retired := range []string{
		"show bgp rib status",
		"show bgp rib best",
		"show bgp rib best status",
		"show bgp rib protocol",
		"show bgp rib commands",
		"show bgp rib events",
		"show bgp rib help",
	} {
		assert.NotContains(t, declByName, retired, "retired command %q must not be declared by bgp-rib", retired)
	}

	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	fam := family.IPv4Unicast
	attrs := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001)
	peer1Addr := netip.MustParseAddr("192.0.2.1")
	peer2Addr := netip.MustParseAddr("192.0.2.2")

	in1 := storage.NewPeerRIB(peer1Addr.String())
	in1.Insert(fam, attrs, []byte{24, 10, 0, 0})
	r.bgpPeers[1] = in1
	r.peerMeta[1] = &peerMetadata{Address: peer1Addr}
	r.peerNames[1] = "edge1"

	in2 := storage.NewPeerRIB(peer2Addr.String())
	in2.Insert(fam, attrs, []byte{24, 10, 1, 0})
	r.bgpPeers[2] = in2
	r.peerMeta[2] = &peerMetadata{Address: peer2Addr}

	now := time.Now().UTC()
	r.grState[1] = &peerGRState{
		StaleAt:     now,
		RestartTime: 120,
		ExpiresAt:   now.Add(120 * time.Second),
	}
	r.reconcileBestPath(fam, []byte{24, 10, 0, 0})

	// | status emits row arrays for route-counts, route-counts-by-owner, and gr-state.
	status, statusData, err := r.handleCommand(cmdShowRIB, "*", nil, sdk.PipeOperation{Name: pipeOpStatus})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	statusJSON := dataStr(t, statusData)
	var statusDoc struct {
		Running            bool             `json:"running"`
		RouteCounts        []map[string]any `json:"route-counts"`
		RouteCountsByOwner []map[string]any `json:"route-counts-by-owner"`
		GRState            []map[string]any `json:"gr-state"`
	}
	require.NoError(t, json.Unmarshal([]byte(statusJSON), &statusDoc))
	assert.True(t, statusDoc.Running)
	require.Len(t, statusDoc.RouteCounts, 2)
	assert.Equal(t, peer1Addr.String(), statusDoc.RouteCounts[0][rowKeyAddress])
	assert.Equal(t, "edge1", statusDoc.RouteCounts[0][rowKeyPeer])
	assert.Equal(t, peer2Addr.String(), statusDoc.RouteCounts[1][rowKeyAddress])
	assert.NotContains(t, statusDoc.RouteCounts[1], rowKeyPeer)

	require.Len(t, statusDoc.RouteCountsByOwner, 2)
	assert.Equal(t, "1", statusDoc.RouteCountsByOwner[0]["owner"])
	assert.Equal(t, peer1Addr.String(), statusDoc.RouteCountsByOwner[0][rowKeyAddress])
	assert.Equal(t, "edge1", statusDoc.RouteCountsByOwner[0][rowKeyPeer])

	require.Len(t, statusDoc.GRState, 1)
	assert.Equal(t, "1", statusDoc.GRState[0]["owner"])
	assert.Equal(t, peer1Addr.String(), statusDoc.GRState[0][rowKeyAddress])
	assert.Equal(t, "edge1", statusDoc.GRState[0][rowKeyPeer])

	// | best | status returns bestPathStatus.
	status, bestStatusData, err := r.handleCommand(cmdShowRIB, "*", nil,
		sdk.PipeOperation{Name: pipeOpBest},
		sdk.PipeOperation{Name: pipeOpStatus},
	)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	var bestStatusDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(dataStr(t, bestStatusData)), &bestStatusDoc))
	assert.Contains(t, bestStatusDoc, "total-routes")

	// | summary returns compact totals.
	status, summaryData, err := r.handleCommand(cmdShowRIB, "*", nil, sdk.PipeOperation{Name: pipeOpSummary})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	var summaryDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(dataStr(t, summaryData)), &summaryDoc))
	assert.Equal(t, true, summaryDoc["running"])
	assert.Contains(t, summaryDoc, "routes-in")

	// | resolve walks, on both the | status and the | best payload, the address
	// fields the bgp provider of show rib declares on its own hidden command.
	provider, registered := command.ProtocolProviderFor(providerCommand, providerProtocol)
	require.True(t, registered, "%s has no provider for the protocol %s", providerCommand, providerProtocol)
	assert.Equal(t, []string{rowKeyAddress, rowKeyPeer, "next-hop"}, command.AddressFieldsForCommand(provider.HiddenCommand))

	command.SetPTRResolver(&stage3MockPTRResolver{
		results: map[string][]string{
			peer1Addr.String(): {"edge1.example.net."},
			peer2Addr.String(): {"edge2.example.net."},
			"10.0.0.1":         {"nh1.example.net."},
		},
	})
	t.Cleanup(func() { command.SetPTRResolver(nil) })

	_, fmtStatus, errMsg := command.ProcessPipesDefaultFormatChecked("show rib | limit protocol bgp | resolve | json", "")
	require.Empty(t, errMsg)
	resolvedStatus := fmtStatus(statusJSON)
	var resolvedStatusDoc struct {
		RouteCounts []map[string]any `json:"route-counts"`
		GRState     []map[string]any `json:"gr-state"`
	}
	require.NoError(t, json.Unmarshal([]byte(resolvedStatus), &resolvedStatusDoc))
	require.Len(t, resolvedStatusDoc.RouteCounts, 2)
	assert.Equal(t, "edge1.example.net", resolvedStatusDoc.RouteCounts[0]["address-name"])
	assert.Equal(t, "edge2.example.net", resolvedStatusDoc.RouteCounts[1]["address-name"])
	require.Len(t, resolvedStatusDoc.GRState, 1)
	assert.Equal(t, "edge1.example.net", resolvedStatusDoc.GRState[0]["address-name"])

	// | best + | resolve decorates attributes.peer-name and next-hop-name.
	_, bestData, err := r.handleCommand(cmdShowRIB, "*", nil, sdk.PipeOperation{Name: pipeOpBest})
	require.NoError(t, err)
	resolvedBest := fmtStatus(dataStr(t, bestData))
	// The stage that selects BGP is recorded beside the rows, so the answer
	// keeps its envelope.
	var resolvedBestDoc struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal([]byte(resolvedBest), &resolvedBestDoc))
	require.NotEmpty(t, resolvedBestDoc.Routes)
	bestAttrs, ok := resolvedBestDoc.Routes[0][rowKeyAttributes].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "edge1.example.net", bestAttrs["peer-name"])
	assert.Equal(t, "nh1.example.net", resolvedBestDoc.Routes[0]["next-hop-name"])
}
