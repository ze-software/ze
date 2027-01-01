// Design: docs/architecture/api/commands.md -- a plugin declares its own answer shape
// Related: rib.go -- commandDecls, the declaration under test
package adj_rib_in

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	// Register the BGP value kinds, protocol name, show rib command, and bgp
	// provider so show rib bgp chains parse through the live registry.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib"
	_ "github.com/ze-software/ze/internal/component/bgp/redistribute"
	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/sysrib"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// populatedManager answers a manager holding one route from one peer, so the
// two producers below write a populated answer rather than an empty one.
func populatedManager(t *testing.T) *AdjRIBInManager {
	t.Helper()

	r := newTestManager(t)
	r.handleReceived(&bgp.Event{
		Message:       &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: 100},
		Peer:          testPeerJSON(t),
		RawAttributes: "40010100",
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: "180a0000"},
		FamilyOps: map[family.Family][]bgp.FamilyOperation{
			family.IPv4Unicast: {
				{NextHop: "10.0.0.1", Action: routeaction.Add, NLRIs: []any{"10.0.0.0/24"}},
			},
		},
	})
	require.NotEmpty(t, r.store.tables, "the fixture stored no route")
	return r
}

// peerRoute answers the event that stores one route from one peer, so a
// manager can be given two peers that an operator keeping ONE row can be told
// apart by.
func peerRoute(t *testing.T, peer, prefix, nlriHex string) *bgp.Event {
	t.Helper()

	return &bgp.Event{
		Message: &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: 100},
		Peer: mustMarshal(t, map[string]any{
			"remote": map[string]any{"address": peer, "as": uint32(65001)},
			"local":  map[string]any{"address": "10.0.0.2", "as": uint32(65002)},
		}),
		RawAttributes: "40010100",
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: nlriHex},
		FamilyOps: map[family.Family][]bgp.FamilyOperation{
			family.IPv4Unicast: {
				{NextHop: "10.0.0.2", Action: routeaction.Add, NLRIs: []any{prefix}},
			},
		},
	}
}

// twoPeerManager answers a manager holding one route from each of two peers.
//
// Two peers are what makes the row operators discriminating: over one peer,
// `| first 1` answers the whole table whether it selected a row or passed the
// payload through.
func twoPeerManager(t *testing.T) *AdjRIBInManager {
	t.Helper()

	r := newTestManager(t)
	r.handleReceived(peerRoute(t, firstPeer, firstPrefix, "180a0000"))
	r.handleReceived(peerRoute(t, secondPeer, secondPrefix, "180a0100"))
	require.Len(t, r.store.tables, 2, "the fixture stored routes for %d peers, want 2", len(r.store.tables))
	return r
}

const (
	firstPeer    = "10.0.0.1"
	secondPeer   = "10.0.0.3"
	firstPrefix  = "10.0.0.0/24"
	secondPrefix = "10.1.0.0/24"
)

// declareShapes registers this plugin's declarations the way Stage 1 does, so a
// chain is validated against what the plugin itself says about its answers.
func declareShapes(t *testing.T) {
	t.Helper()

	declared, err := command.PluginShapesFromDecls(commandDecls())
	require.NoError(t, err)
	require.NoError(t, command.RegisterPluginShapes(pluginShapeOwner, declared))
	t.Cleanup(func() { command.UnregisterPluginShapes(pluginShapeOwner) })
}

const pluginShapeOwner = "bgp-adj-rib-in-test"

// showRIBTestResolver resolves `show rib` as the command dispatcher does, with
// no YANG leaf, so the word after it (`bgp`, an address, a prefix) is judged by
// show rib's default selector and provider partition.
func showRIBTestResolver(words []string) (command.CommandResolution, error) {
	if len(words) < 2 {
		return command.CommandResolution{}, nil
	}
	if !strings.EqualFold(words[0], "show") || !strings.EqualFold(words[1], "rib") {
		return command.CommandResolution{}, nil
	}
	return command.CommandResolution{Path: "show rib", Consumed: 2, Known: true, HoldsArgDefs: true}, nil
}

// withoutProtocolSelection drops the provider-selecting `| limit protocol bgp`
// stage, matching plugin/server/provider_forward.go before handing declared
// operations to bgp-adj-rib-in.
func withoutProtocolSelection(ops []command.PipeOperation) []sdk.PipeOperation {
	out := make([]sdk.PipeOperation, 0, len(ops))
	for _, op := range ops {
		if strings.EqualFold(op.Name, pipeOpLimit) && len(op.Args) == 2 &&
			strings.EqualFold(op.Args[0], ribrows.KeyProtocol) &&
			strings.EqualFold(op.Args[1], protocolNameBGP) {
			continue
		}
		out = append(out, sdk.PipeOperation{Name: op.Name, Args: op.Args})
	}
	return out
}

// answerOf runs a chain the way the CLI and daemon run it: the unified
// `show rib` declaration admits the chain, selects the `bgp` provider, and
// partitions it into declared operations (handed to bgp-adj-rib-in) and the
// residual format chain (applied to the JSON answer).
func answerOf(t *testing.T, r *AdjRIBInManager, chain string) string {
	t.Helper()

	line, err := command.ReadDispatchLineWith(chain, showRIBTestResolver)
	require.NoError(t, err, "%s failed to parse", chain)
	require.NoError(t, line.ResidualRefusal(), "%s was refused", chain)

	sdkPipes := withoutProtocolSelection(line.DeclaredOperations())
	targetCmd := cmdAdjRIBInQueryRoutes
	for _, op := range sdkPipes {
		switch strings.ToLower(op.Name) {
		case pipeOpPrePolicy:
			targetCmd = cmdAdjRIBInQueryPrePolicy
		case pipeOpStatus, pipeOpSummary:
			targetCmd = cmdAdjRIBInQueryStatus
		}
	}
	status, data, err := r.handleCommand(targetCmd, nil, "*", sdkPipes...)
	require.NoError(t, err, "%s handler failed", chain)
	require.Equal(t, statusDone, status)

	payload, err := json.Marshal(data)
	require.NoError(t, err)
	rendered, _, failure := line.ApplyAnswerStep(string(payload))
	require.Empty(t, failure, "%s answer step failed", chain)
	return rendered
}

// TestShowAnswersRowsKeyedByPeer proves `show rib bgp | adj-rib-in | first 1 |
// json` keeps ONE flat `routes[]` row (`firstPeer`) and drops `secondPeer`,
// with no `identity-key` envelope residue.
//
// VALIDATES: Stage 3 AC-7, AC-K2, and AC-K4 flat `routes[]` row shape.
// PREVENTS: reverting to an IP-keyed `adj-rib-in` map or leaking `identity-key`
// into flat route rows.
func TestShowAnswersRowsKeyedByPeer(t *testing.T) {
	declareShapes(t)
	r := twoPeerManager(t)

	answer := answerOf(t, r, "show rib bgp | adj-rib-in | first 1 | json")

	var decoded map[string]any
	require.NoError(t, json.Unmarshal([]byte(answer), &decoded), "the answer does not parse: %s", answer)
	routes, isList := decoded[routeKeyRoutes].([]any)
	require.True(t, isList, "the answer must carry flat routes[]: %s", answer)
	require.Len(t, routes, 1, "`| first 1` kept %d rows: %s", len(routes), answer)

	row, isRow := routes[0].(map[string]any)
	require.True(t, isRow, "route row must be an object: %s", answer)
	attrs, ok := row[routeKeyAttributes].(map[string]any)
	require.True(t, ok, "route row must carry attributes: %s", answer)
	assert.Equal(t, firstPeer, attrs[routeKeyAddress], "`| first 1` kept the wrong peer: %s", answer)
	assert.Equal(t, firstPrefix, row[routeKeyPrefix], "`| first 1` kept the wrong prefix: %s", answer)
	assert.NotContains(t, row, "identity-key", "flat route row must carry no identity-key: %s", answer)
	assert.NotContains(t, answer, "identity-key", "flat route output must carry no identity-key: %s", answer)
	assert.NotContains(t, answer, secondPeer, "`| first 1` kept the second peer too: %s", answer)
	assert.NotContains(t, answer, secondPrefix, "`| first 1` kept the second peer's routes: %s", answer)
}

// TestShowCountsThePeers proves `show rib bgp | adj-rib-in | count | json`
// answers the number of rows rather than echoing the route rows.
//
// VALIDATES: Stage 3 AC-7 and AC-K2 counting over flat `routes[]`.
// PREVENTS: `| count` passing the payload through instead of counting it.
func TestShowCountsThePeers(t *testing.T) {
	declareShapes(t)
	r := twoPeerManager(t)

	answer := answerOf(t, r, "show rib bgp | adj-rib-in | count | json")

	assert.Contains(t, answer, "2", "`| count` over two peers = %s", answer)
	assert.NotContains(t, answer, firstPrefix, "`| count` answered the rows rather than their number: %s", answer)
}

// TestShowRendersInEveryFormat proves the same flat `routes[]` payload reaches
// an operator through each of the three renderings, which is what
// `ai/rules/cli.md` requires of a command answering structured data.
//
// VALIDATES: `| json`, `| yaml` and `| table` each render `show rib bgp | adj-rib-in`.
// PREVENTS: a shape declaration that admits an operator on one rendering and
// answers nothing on another.
func TestShowRendersInEveryFormat(t *testing.T) {
	declareShapes(t)
	r := twoPeerManager(t)

	for _, format := range []string{"json", "yaml", "table"} {
		t.Run(format, func(t *testing.T) {
			answer := answerOf(t, r, "show rib bgp | adj-rib-in | "+format)

			for _, held := range []string{firstPrefix, secondPrefix} {
				assert.Contains(t, answer, held, "`| %s` does not carry %s: %s", format, held, answer)
			}
			if format != "table" {
				for _, held := range []string{firstPeer, secondPeer} {
					assert.Contains(t, answer, held, "`| %s` does not carry %s: %s", format, held, answer)
				}
			}
		})
	}
	t.Run("table with selected address", func(t *testing.T) {
		answer := answerOf(t, r, "show rib bgp | adj-rib-in | select prefix address | table")
		for _, held := range []string{firstPeer, secondPeer, firstPrefix, secondPrefix} {
			assert.Contains(t, answer, held, "`| select prefix address | table` does not carry %s: %s", held, answer)
		}
	})
}

// TestStatusHoldsNoRowSet proves `r.statusWithError` emits `peers[]` rows (`address`,
// `routes`) alongside scalar `running` and `total-routes`, with no
// `identity-key`.
//
// VALIDATES: Stage 3 AC-7 and AC-K4 status row-array shape.
// PREVENTS: regressing `peers` back to an IP-keyed map or injecting an
// `identity-key` field.
func TestStatusHoldsNoRowSet(t *testing.T) {
	r := populatedManager(t)

	raw, err := r.statusWithError(&adjRIBInQueryOptions{})
	require.NoError(t, err)
	envelope, isEnvelope := raw.(map[string]any)
	require.True(t, isEnvelope, "`request bgp adj-rib-in query-status` answers an envelope")

	peers, isPeerRows := envelope["peers"].([]map[string]any)
	require.True(t, isPeerRows, "the envelope carries its peers as a row array under \"peers\"")
	require.Len(t, peers, 1, "the fixture produced %d peers, want 1", len(peers))
	assert.Equal(t, firstPeer, peers[0][routeKeyAddress], "peer row must carry address")
	assert.Equal(t, 1, peers[0][routeKeyRoutes], "peer row must carry routes count")
	assert.NotContains(t, peers[0], "identity-key", "peer row must carry no identity-key")
	assert.NotContains(t, envelope, "identity-key", "status envelope must carry no identity-key")

	assert.Equal(t, true, envelope["running"], "\"running\" holds a scalar")
	assert.Equal(t, 1, envelope["total-routes"], "\"total-routes\" holds a scalar")
}

// TestShowMatchesInsideARow proves `show rib bgp | adj-rib-in | match <prefix>`
// filters flat `routes[]` rows to the peer holding that prefix.
//
// VALIDATES: Stage 3 AC-7 and AC-K2 `| match` over flat `routes[]`.
// PREVENTS: a row set whose rows `| match` cannot filter by prefix.
func TestShowMatchesInsideARow(t *testing.T) {
	declareShapes(t)
	r := twoPeerManager(t)

	answer := answerOf(t, r, "show rib bgp | adj-rib-in | match "+secondPrefix+" | json")

	assert.Contains(t, answer, secondPeer, "`| match` dropped the peer holding the prefix: %s", answer)
	assert.NotContains(t, answer, firstPeer, "`| match` kept the peer that does not hold it: %s", answer)
}
