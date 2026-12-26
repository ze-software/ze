// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- Tab completion of the peer name
// Related: complete_peer.go -- the producers this test reaches through the command tree

package cmd_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"

	// The owning packages register the peer commands and the YANG that
	// declares them, and the ipc schema declares `system command complete`,
	// the RPC every Tab asks. They are imported directly, not through
	// plugin/all, whose ike group builds only under the ze_ike tag.
	_ "github.com/ze-software/ze/internal/component/ike/cmd"
	_ "github.com/ze-software/ze/internal/component/ike/yang"
	_ "github.com/ze-software/ze/internal/core/ipc/yang"
)

// TestPeerNameTabReachesLiveState proves Tab after both peer commands offers
// the peer names the engine holds, through the same path the CLI takes. Method:
// load the daemon's builtins, hang the argument producers on the YANG command
// tree as the CLI does, fill the SA table and the peer map with different
// names, and complete each line.
//
// VALIDATES: `show vpn ipsec | limit <Tab>` offers its `peer` key and
// `show vpn ipsec dataplane sa | limit <Tab>` its `spi` key, and
// `clear vpn ipsec sa peer <Tab>` offers the configured peers, beside its leaf
// keyword `name` and after it.
// PREVENTS: Tab after `clear vpn ipsec sa peer` offering only the keyword
// `name` and no live peer, or a `| limit` key list losing its key.
func TestPeerNameTabReachesLiveState(t *testing.T) {
	table := engine.NewSATable()
	for i, name := range []string{"west", "east", "west"} {
		sa := &engine.SA{PeerName: name, State: engine.StateEstablished}
		sa.InitiatorSPI[0] = byte(i + 1)
		require.True(t, table.Insert(sa), "SA %d for %s collided in the table", i, name)
	}
	engine.SetActiveTableForTest(table)
	t.Cleanup(func() { engine.SetActiveTableForTest(nil) })
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{
		"east": new(engine.PeerSession), "north": new(engine.PeerSession), "west": new(engine.PeerSession),
	})
	t.Cleanup(func() { engine.SetActivePeersForTest(nil) })

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)
	tree := yang.BuildCommandTree(schema)
	server.WireArgCompletion(tree, func(line string) (string, error) {
		resp, dispatchErr := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, line)
		return plugin.ResponseJSON(resp, dispatchErr)
	})
	completer := command.NewTreeCompleter(tree)

	for _, tc := range []struct {
		line string
		want []string
	}{
		{"show vpn ipsec | limit ", []string{"peer"}},
		{"show vpn ipsec dataplane sa | limit ", []string{"spi"}},
		{"clear vpn ipsec sa peer ", []string{"name", "east", "north", "west"}},
		{"clear vpn ipsec sa peer name ", []string{"east", "north", "west"}},
		{"clear vpn ipsec sa peer no", []string{"north"}},
	} {
		suggestions, completeErr := completer.CompleteChecked(tc.line)
		require.NoError(t, completeErr, tc.line)
		var texts []string
		for _, suggestion := range suggestions {
			texts = append(texts, suggestion.Text)
		}
		require.Equal(t, tc.want, texts, tc.line)
	}
}

// TestShowIPsecPeerBothSpellings proves `show vpn ipsec` answers all SAs bare
// and narrows to one peer with `| limit peer <name>`, while the dispatcher
// refuses the words `show vpn ipsec peer name east`.
//
// VALIDATES: `show vpn ipsec` (bare) and `show vpn ipsec | limit peer east`
// both answer for east, and `peer name east` gets the ordinary refusal of
// words the command does not take, whose fix is the `| limit peer` form: no
// former spelling keeps a refusal of its own (the 2026-12-13 row of
// docs/architecture/api/commands.md).
// PREVENTS: positional selectors continuing to dispatch or bypassing `| limit`.
func TestShowIPsecPeerBothSpellings(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{PeerName: "east", State: engine.StateEstablished}
	sa.InitiatorSPI[0] = 1
	require.True(t, table.Insert(sa))
	engine.SetActiveTableForTest(table)
	t.Cleanup(func() { engine.SetActiveTableForTest(nil) })

	d := ipsecDispatcher(t)

	bareResp, err := d.Dispatch(&plugindispatch.CommandContext{}, "show vpn ipsec")
	require.NoError(t, err)
	require.NotNil(t, bareResp)
	require.Equal(t, plugin.StatusDone, bareResp.Status, bareResp.Error)
	bareData, ok := bareResp.Data.(plugin.Map)
	require.True(t, ok)
	sas, ok := bareData["sas"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, sas, 1)
	require.Equal(t, "east", sas[0]["peer-name"])

	narrowResp, err := d.Dispatch(&plugindispatch.CommandContext{}, "show vpn ipsec | limit peer east")
	require.NoError(t, err)
	require.NotNil(t, narrowResp)
	require.Equal(t, plugin.StatusDone, narrowResp.Status, narrowResp.Error)
	var data map[string]any
	switch v := narrowResp.Data.(type) {
	case plugin.Map:
		data = v
	case plugin.RawJSON:
		require.NoError(t, json.Unmarshal([]byte(v), &data))
	default:
		t.Fatalf("unexpected narrowResp.Data type %T", narrowResp.Data)
	}
	require.Equal(t, "east", data["peer-name"])

	// The dispatcher judges the words before any handler runs (AC-9, AC-10):
	// `peer name <name>` is three words where the default selector takes
	// one, refused with the `| limit peer` form and the name kind's example.
	_, err = d.Dispatch(&plugindispatch.CommandContext{}, "show vpn ipsec peer name east")
	require.Error(t, err)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal is not an operator error: %v", err)
	require.Contains(t, refusal.Why(), "show vpn ipsec declares no argument or view that takes them")
	require.Equal(t, "show vpn ipsec | limit peer name1", refusal.Fix())
}
