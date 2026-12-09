// Design: docs/architecture/plugin/rib-storage-design.md -- Stage 3 adj-rib-in unification
// Related: rib.go, rib_commands.go, pre_policy_view.go
package adj_rib_in

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestAdjRIBInHiddenPlumbingCommandDecls verifies that bgp-adj-rib-in removes
// retired show bgp adj-rib-in* declarations and registers the three Hidden
// internal plumbing commands.
func TestAdjRIBInHiddenPlumbingCommandDecls(t *testing.T) {
	decls := commandDecls()
	byName := make(map[string]sdk.CommandDecl, len(decls))
	for _, d := range decls {
		byName[d.Name] = d
	}

	for _, retired := range []string{
		"show bgp adj-rib-in",
		"show bgp adj-rib-in status",
		"show bgp adj-rib-in pre-policy",
	} {
		assert.NotContains(t, byName, retired, "retired command %q must not be declared", retired)
	}

	for _, want := range []struct {
		name  string
		shape string
	}{
		{cmdAdjRIBInQueryRoutes, "tab"},
		{cmdAdjRIBInQueryPrePolicy, "tab"},
		{cmdAdjRIBInQueryStatus, "doc"},
	} {
		decl, ok := byName[want.name]
		require.True(t, ok, "missing hidden plumbing command %q", want.name)
		assert.True(t, decl.Hidden, "plumbing command %q must be Hidden", want.name)
		assert.Equal(t, want.shape, decl.Shape, "plumbing command %q shape", want.name)
	}
}

func stage3NamedPeerUpdate(t *testing.T, peerIP, peerName, prefix, nlriHex, nextHop string) *bgp.Event {
	t.Helper()
	peerObj := map[string]any{
		"remote": map[string]any{"address": peerIP, "as": uint32(65001)},
		"local":  map[string]any{"address": "10.0.0.2", "as": uint32(65002)},
	}
	if peerName != "" {
		peerObj["name"] = peerName
	}
	return &bgp.Event{
		Message:       &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: 100},
		Peer:          mustMarshal(t, peerObj),
		RawAttributes: "40010100",
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: nlriHex},
		FamilyOps: map[family.Family][]bgp.FamilyOperation{
			family.IPv4Unicast: {
				{NextHop: nextHop, Action: routeaction.Add, NLRIs: []any{prefix}},
			},
		},
	}
}

// TestAdjRIBInQueryRoutesFilterAndNestedAttributes verifies that
// `request bgp adj-rib-in query-routes` returns a flat `{"routes": [...]}`
// array with `address`, optional `peer`, `prefix`, `family`, and nested
// `attributes`, and supports `limit peer/family/prefix/exact/covering`,
// `count`, `first`, `last`, and `match`.
func TestAdjRIBInQueryRoutesFilterAndNestedAttributes(t *testing.T) {
	r := newTestManager(t)
	r.handleReceived(stage3NamedPeerUpdate(t, "192.0.2.1", "edge1", "10.0.0.0/24", "180a0000", "192.0.2.1"))
	r.handleReceived(stage3NamedPeerUpdate(t, "192.0.2.2", "", "10.0.1.0/24", "180a0100", "192.0.2.2"))

	query := func(t *testing.T, pipes ...sdk.PipeOperation) map[string]any {
		t.Helper()
		status, data, err := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*", pipes...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		encoded, err := json.Marshal(data)
		require.NoError(t, err)
		var out map[string]any
		require.NoError(t, json.Unmarshal(encoded, &out))
		return out
	}

	// Default query returns flat routes array with address, optional peer, and nested attributes.
	all := query(t, sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	routes, ok := all[routeKeyRoutes].([]any)
	require.True(t, ok)
	require.Len(t, routes, 2)

	firstRow, ok := routes[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "192.0.2.1", firstRow[routeKeyAddress])
	assert.Equal(t, "edge1", firstRow[routeKeyPeer])
	assert.Equal(t, "10.0.0.0/24", firstRow[routeKeyPrefix])
	assert.Equal(t, "ipv4/unicast", firstRow[routeKeyFamily])
	attrs, ok := firstRow[routeKeyAttributes].(map[string]any)
	require.True(t, ok, "route row must nest attributes")
	assert.Equal(t, "192.0.2.1", attrs[routeKeyNextHop])
	assert.NotNil(t, attrs["origin"])

	secondRow, ok := routes[1].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "192.0.2.2", secondRow[routeKeyAddress])
	assert.NotContains(t, secondRow, routeKeyPeer, "peer name must be omitted when empty")

	// | limit peer matches configured name as well as IP.
	byName := query(t, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{routeKeyPeer, "edge1"}})
	assert.Len(t, byName[routeKeyRoutes], 1)

	// | limit family, | limit prefix, | limit exact, | limit covering narrow cleanly.
	byExact := query(t,
		sdk.PipeOperation{Name: pipeOpLimit, Args: []string{routeKeyFamily, "ipv4/unicast"}},
		sdk.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyExact, "10.0.1.0/24"}},
	)
	assert.Len(t, byExact[routeKeyRoutes], 1)

	byPrefix := query(t, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{routeKeyPrefix, "10.0.0.0/23"}})
	assert.Len(t, byPrefix[routeKeyRoutes], 2)

	byCovering := query(t, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyCovering, "10.0.0.42"}})
	assert.Len(t, byCovering[routeKeyRoutes], 1)

	// | count, | first, | last, | match.
	counted := query(t, sdk.PipeOperation{Name: pipeOpCount})
	assert.Equal(t, float64(2), counted[pipeOpCount])

	firstOnly := query(t, sdk.PipeOperation{Name: pipeOpFirst, Args: []string{"1"}})
	assert.Len(t, firstOnly[routeKeyRoutes], 1)

	lastOnly := query(t, sdk.PipeOperation{Name: pipeOpLast, Args: []string{"1"}})
	lastRows := lastOnly[routeKeyRoutes].([]any)
	require.Len(t, lastRows, 1)
	assert.Equal(t, "192.0.2.2", lastRows[0].(map[string]any)[routeKeyAddress])

	matched := query(t, sdk.PipeOperation{Name: pipeOpMatch, Args: []string{"edge1"}})
	assert.Len(t, matched[routeKeyRoutes], 1)

	// Legacy bare filters are refused with Stage 3 limit guidance.
	_, _, legacyErr := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*", sdk.PipeOperation{Name: routeKeyFamily, Args: []string{"ipv4/unicast"}})
	require.Error(t, legacyErr)
	assert.Contains(t, legacyErr.Error(), "| limit")
}

// TestAdjRIBInQueryPrePolicyLimitFilters verifies that pre-policy queries
// accept `| limit peer/family/exact`, reject legacy bare filters, and return
// rows with `address`, optional `peer`, and nested `attributes`.
func TestAdjRIBInQueryPrePolicyLimitFilters(t *testing.T) {
	store := prePolicyTestStore()
	attrs := []byte{0x40, 1, 1, 0, 0x40, 3, 4, 192, 0, 2, 1}
	store.observe(prePolicyUpdate(t, prePolicyTestPeer, prePolicyIPv4Body(nil, []byte{24, 203, 0, 113, 24, 198, 51, 100}, attrs)))

	result, err := store.show("", []sdk.PipeOperation{
		{Name: pipeOpPrePolicy},
		{Name: pipeOpLimit, Args: []string{routeKeyPeer, "edge"}},
		{Name: pipeOpLimit, Args: []string{routeKeyFamily, "ipv4/unicast"}},
		{Name: pipeOpLimit, Args: []string{limitKeyExact, "203.0.113.0/24"}},
	})
	require.NoError(t, err)

	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	var doc struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal(encoded, &doc))
	require.Len(t, doc.Routes, 1)
	row := doc.Routes[0]
	assert.Equal(t, "192.0.2.1", row[routeKeyAddress])
	assert.Equal(t, "edge", row[routeKeyPeer])
	assert.Equal(t, "203.0.113.0/24", row[routeKeyPrefix])
	rowAttrs, ok := row[routeKeyAttributes].(map[string]any)
	require.True(t, ok, "pre-policy route row must nest attributes")
	assert.Equal(t, "192.0.2.1", rowAttrs[routeKeyNextHop])
	assert.NotNil(t, rowAttrs["origin"])
	assert.NotContains(t, row, "origin", "path attributes must stay nested under attributes")

	// Legacy bare peer filter is refused.
	_, err = store.show("", []sdk.PipeOperation{{Name: routeKeyPeer, Args: []string{"edge"}}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "| limit")
}

// TestAdjRIBInQueryStatusPeerRowArray verifies that
// `request bgp adj-rib-in query-status` returns `peers` as a JSON array of
// rows holding `address`, optional `peer`, and `routes` instead of an IP-keyed map.
func TestAdjRIBInQueryStatusPeerRowArray(t *testing.T) {
	r := newTestManager(t)
	r.handleReceived(stage3NamedPeerUpdate(t, "192.0.2.1", "edge1", "10.0.0.0/24", "180a0000", "192.0.2.1"))
	r.handleReceived(stage3NamedPeerUpdate(t, "192.0.2.2", "", "10.0.1.0/24", "180a0100", "192.0.2.2"))

	status, data, err := r.handleCommand(cmdAdjRIBInQueryStatus, nil, "*", sdk.PipeOperation{Name: pipeOpAdjRIBIn})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	encoded, err := json.Marshal(data)
	require.NoError(t, err)
	var doc struct {
		Running     bool             `json:"running"`
		TotalRoutes int              `json:"total-routes"`
		Peers       []map[string]any `json:"peers"`
	}
	require.NoError(t, json.Unmarshal(encoded, &doc))
	assert.True(t, doc.Running)
	assert.Equal(t, 2, doc.TotalRoutes)
	require.Len(t, doc.Peers, 2)
	assert.Equal(t, "192.0.2.1", doc.Peers[0][routeKeyAddress])
	assert.Equal(t, "edge1", doc.Peers[0][routeKeyPeer])
	assert.Equal(t, float64(1), doc.Peers[0][routeKeyRoutes])
	assert.Equal(t, "192.0.2.2", doc.Peers[1][routeKeyAddress])
	assert.NotContains(t, doc.Peers[1], routeKeyPeer)
	assert.Equal(t, float64(1), doc.Peers[1][routeKeyRoutes])
}
