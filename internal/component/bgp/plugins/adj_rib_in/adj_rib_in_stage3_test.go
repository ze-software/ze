// Design: docs/architecture/plugin/rib-storage-design.md -- Stage 3 adj-rib-in unification
// Related: rib.go, rib_commands.go, pre_policy_view.go
package adj_rib_in

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	ribcmdyang "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib/yang"
	ribyang "github.com/ze-software/ze/internal/component/bgp/plugins/rib/yang"
	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestAdjRIBInHiddenPlumbingCommandDecls verifies that bgp-adj-rib-in removes
// retired show bgp adj-rib-in* declarations and registers the three internal
// plumbing commands, each hidden by the ze:hidden of its node in
// ze-rib-cmd.yang, which also carries its summary.
func TestAdjRIBInHiddenPlumbingCommandDecls(t *testing.T) {
	decls := commandDecls()
	byName := make(map[string]sdk.CommandDecl, len(decls))
	for _, d := range decls {
		byName[d.Name] = d
	}
	tree := adjRIBInCommandTree(t)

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
		path := strings.Fields(want.name)
		node := command.FindNode(tree, path)
		require.NotNil(t, node, "plumbing command %q has no node in ze-rib-cmd.yang", want.name)
		assert.True(t, command.HiddenAtPath(tree, path), "plumbing command %q must be hidden by ze:hidden on its node", want.name)
		assert.NotEmpty(t, node.ShortHelp, "plumbing command %q must carry its ze:help summary on its node", want.name)
		assert.Equal(t, want.shape, decl.Shape, "plumbing command %q shape", want.name)
	}
}

// adjRIBInCommandTree builds the command tree of ze-rib-cmd.yang, the module
// that holds the nodes of the bgp-adj-rib-in commands. A command's summary
// and hidden flag are statements of its node, and the command registry reads
// them from that node alone (command.FindNode, command.HiddenAtPath).
func adjRIBInCommandTree(t *testing.T) *command.Node {
	t.Helper()
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions, ribyang.ZeRibAPI), "load the embedded modules")
	require.NoError(t, loader.AddModuleFromText("ze-rib-cmd.yang", ribcmdyang.ZeRibCmd.SourceText()), "load ze-rib-cmd")
	schema, err := loader.Resolve()
	require.NoError(t, err, "resolve ze-rib-cmd")
	return configyang.BuildCommandTree(schema)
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
	assert.Equal(t, "10.0.0.0/24", firstRow[routeKeyPrefix])
	assert.Equal(t, "ipv4/unicast", firstRow[routeKeyFamily])
	assert.Equal(t, "192.0.2.1", firstRow[routeKeyNextHop])
	attrs, ok := firstRow[routeKeyAttributes].(map[string]any)
	require.True(t, ok, "route row must nest attributes")
	assert.Equal(t, "192.0.2.1", attrs[routeKeyAddress])
	assert.Equal(t, "edge1", attrs[routeKeyPeer])
	assert.NotNil(t, attrs["origin"])

	secondRow, ok := routes[1].(map[string]any)
	require.True(t, ok)
	secondAttrs, ok := secondRow[routeKeyAttributes].(map[string]any)
	require.True(t, ok, "second route row must nest attributes")
	assert.Equal(t, "192.0.2.2", secondAttrs[routeKeyAddress])
	assert.NotContains(t, secondAttrs, routeKeyPeer, "peer name must be omitted when empty")

	// | limit peer matches configured name as well as IP.
	byName := query(t, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{routeKeyPeer, "edge1"}})
	assert.Len(t, byName[routeKeyRoutes], 1)

	// A name compares exactly, as the RIB and the config compare it: the
	// config holds `edge1` and `EDGE1` as two peers, so `EDGE1` names none
	// here, and its exclusion admits every route. `!edge1` admits the peer
	// configured without a name, which no name selector names.
	byOtherCase := query(t, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{routeKeyPeer, "EDGE1"}})
	assert.Empty(t, byOtherCase[routeKeyRoutes], "a name in another case is another peer's name")
	notOtherCase := query(t, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{routeKeyPeer, "!EDGE1"}})
	assert.Len(t, notOtherCase[routeKeyRoutes], 2)
	notName := query(t, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{routeKeyPeer, "!edge1"}})
	notNameRoutes, ok := notName[routeKeyRoutes].([]any)
	require.True(t, ok)
	require.Len(t, notNameRoutes, 1)
	notNameRow, ok := notNameRoutes[0].(map[string]any)
	require.True(t, ok)
	notNameAttrs, ok := notNameRow[routeKeyAttributes].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "192.0.2.2", notNameAttrs[routeKeyAddress], "the unnamed peer is outside every name")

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
	lastRows, isList := lastOnly[routeKeyRoutes].([]any)
	require.True(t, isList, "| last answers its routes as a list")
	require.Len(t, lastRows, 1)
	lastRow, isRow := lastRows[0].(map[string]any)
	require.True(t, isRow, "| last answers each route as an object")
	lastAttrs, ok := lastRow[routeKeyAttributes].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "192.0.2.2", lastAttrs[routeKeyAddress])

	matched := query(t, sdk.PipeOperation{Name: pipeOpMatch, Args: []string{"edge1"}})
	assert.Len(t, matched[routeKeyRoutes], 1)

	// Legacy bare filters are refused with the undeclared-operation refusal.
	_, _, legacyErr := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*", sdk.PipeOperation{Name: routeKeyFamily, Args: []string{"ipv4/unicast"}})
	require.Error(t, legacyErr)
	assert.Contains(t, legacyErr.Error(), `show command help "show rib"`)
	assert.NotContains(t, legacyErr.Error(), "| limit")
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
	assert.Equal(t, "203.0.113.0/24", row[routeKeyPrefix])
	assert.Equal(t, "192.0.2.1", row[routeKeyNextHop])
	rowAttrs, ok := row[routeKeyAttributes].(map[string]any)
	require.True(t, ok, "pre-policy route row must nest attributes")
	assert.Equal(t, "192.0.2.1", rowAttrs[routeKeyAddress])
	assert.Equal(t, "edge", rowAttrs[routeKeyPeer])
	assert.NotNil(t, rowAttrs["origin"])
	assert.NotContains(t, row, "origin", "path attributes must stay nested under attributes")

	// Legacy bare peer filter is refused with the undeclared-operation refusal.
	_, err = store.show("", []sdk.PipeOperation{{Name: routeKeyPeer, Args: []string{"edge"}}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `show command help "show rib"`)
	assert.NotContains(t, err.Error(), "| limit")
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

// TestAdjRIBInQueryStatusHonoursLimits drives the status command with the
// operations show rib declares and forwards: `show rib bgp <prefix> |
// adj-rib-in | status` arrives with the default selector staged as
// `| limit prefix`, and the `| limit` keys of the route query reach it too.
//
// VALIDATES: status and summary count only the routes every `| limit` selects
// (peer by address or name, family, prefix, exact, covering), per peer and in
// total, keep a row for each peer the peer limit admits, and refuse a route
// operation (`| first`, `| match`, `| count`) or an operation the Adj-RIB-In
// does not hold, each with its fix.
// PREVENTS: handleCommand answering r.statusWithError without reading the pipes, so
// a prefix or peer typed on the line was dropped and the whole Adj-RIB-In
// counted as if it were the narrowed one.
func TestAdjRIBInQueryStatusHonoursLimits(t *testing.T) {
	r := newTestManager(t)
	r.handleReceived(stage3NamedPeerUpdate(t, "192.0.2.1", "edge1", "10.0.0.0/24", "180a0000", "192.0.2.1"))
	r.handleReceived(stage3NamedPeerUpdate(t, "192.0.2.2", "", "10.0.1.0/24", "180a0100", "192.0.2.2"))

	type statusDoc struct {
		TotalRoutes int              `json:"total-routes"`
		Peers       []map[string]any `json:"peers"`
	}
	statusOf := func(t *testing.T, view string, limits ...sdk.PipeOperation) statusDoc {
		t.Helper()
		pipes := append([]sdk.PipeOperation{{Name: pipeOpAdjRIBIn}}, limits...)
		pipes = append(pipes, sdk.PipeOperation{Name: view})
		status, data, err := r.handleCommand(cmdAdjRIBInQueryStatus, nil, "*", pipes...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		encoded, err := json.Marshal(data)
		require.NoError(t, err)
		var doc statusDoc
		require.NoError(t, json.Unmarshal(encoded, &doc))
		return doc
	}
	limit := func(key, value string) sdk.PipeOperation {
		return sdk.PipeOperation{Name: pipeOpLimit, Args: []string{key, value}}
	}
	routesOf := func(doc statusDoc) map[string]float64 {
		counts := make(map[string]float64, len(doc.Peers))
		for _, row := range doc.Peers {
			address, isText := row[routeKeyAddress].(string)
			require.True(t, isText, "a status row names its peer address as text")
			routes, isNumber := row[routeKeyRoutes].(float64)
			require.True(t, isNumber, "a status row counts its routes as a number")
			counts[address] = routes
		}
		return counts
	}

	whole := statusOf(t, pipeOpStatus)
	assert.Equal(t, 2, whole.TotalRoutes)
	assert.Equal(t, map[string]float64{"192.0.2.1": 1, "192.0.2.2": 1}, routesOf(whole))

	byPrefix := statusOf(t, pipeOpStatus, limit(routeKeyPrefix, "10.0.1.0/24"))
	assert.Equal(t, 1, byPrefix.TotalRoutes, "the prefix the default selector staged narrows the total")
	assert.Equal(t, map[string]float64{"192.0.2.1": 0, "192.0.2.2": 1}, routesOf(byPrefix),
		"every peer keeps its row, counting only the prefix's routes")

	byName := statusOf(t, pipeOpSummary, limit(routeKeyPeer, "edge1"))
	assert.Equal(t, 1, byName.TotalRoutes)
	assert.Equal(t, map[string]float64{"192.0.2.1": 1}, routesOf(byName), "the peer limit admits one peer, by its name")

	byAddress := statusOf(t, pipeOpStatus, limit(routeKeyPeer, "192.0.2.2"))
	assert.Equal(t, map[string]float64{"192.0.2.2": 1}, routesOf(byAddress), "the peer limit admits one peer, by its address")

	otherFamily := statusOf(t, pipeOpStatus, limit(routeKeyFamily, "ipv6/unicast"))
	assert.Equal(t, 0, otherFamily.TotalRoutes, "no route of another family is counted")

	exact := statusOf(t, pipeOpStatus, limit(limitKeyExact, "10.0.0.0/24"))
	assert.Equal(t, map[string]float64{"192.0.2.1": 1, "192.0.2.2": 0}, routesOf(exact))

	covering := statusOf(t, pipeOpStatus, limit(limitKeyCovering, "10.0.1.9"))
	assert.Equal(t, map[string]float64{"192.0.2.1": 0, "192.0.2.2": 1}, routesOf(covering))

	refused := []sdk.PipeOperation{
		{Name: pipeOpFirst, Args: []string{"1"}},
		{Name: pipeOpMatch, Args: []string{"edge1"}},
		{Name: pipeOpCount},
		{Name: "received"},
	}
	for _, op := range refused {
		_, _, err := r.handleCommand(cmdAdjRIBInQueryStatus, nil, "*",
			sdk.PipeOperation{Name: pipeOpAdjRIBIn}, sdk.PipeOperation{Name: pipeOpStatus}, op)
		require.Error(t, err, "| %s is refused beside | status", op.Name)
		assert.Contains(t, err.Error(), "| "+op.Name)
		assert.Contains(t, err.Error(), "fix: ze show rib bgp | adj-rib-in | status")
	}
}
