// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- Tab completion of the peer name
// Related: complete_peer.go -- the producers this test reaches through the command tree

package cmd_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"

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
// VALIDATES: `show vpn ipsec peer name <Tab>` offers the peers with an IKE SA,
// and `clear vpn ipsec sa peer <Tab>` the configured peers. Clear offers them
// beside its leaf keyword; show does not offer `name` again after its own path
// word `name`, because the dispatcher already binds the next word to the leaf.
// PREVENTS: Tab offering only the keyword `name`, which completed the show
// line to `show vpn ipsec peer name name` and answered "peer not found: name".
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
		resp, dispatchErr := server.Dispatcher().Dispatch(&pluginserver.CommandContext{Server: server}, line)
		return plugin.ResponseJSON(resp, dispatchErr)
	})
	completer := command.NewTreeCompleter(tree)

	for _, tc := range []struct {
		line string
		want []string
	}{
		{"show vpn ipsec peer name ", []string{"east", "west"}},
		{"show vpn ipsec peer name we", []string{"west"}},
		{"show vpn ipsec peer name name ", []string{"east", "west"}},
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

// TestShowIPsecPeerBothSpellings proves the show peer command answers the peer
// whether the operator types `name` once, as the path word, or twice, as the
// path word and then the leaf keyword Tab offers. Method: dispatch each
// spelling through the daemon's builtins with one SA in the table and prove
// the answer names that peer, then prove a word after the peer is refused.
//
// VALIDATES: `show vpn ipsec peer name east` and
// `show vpn ipsec peer name name east` both answer for east.
// PREVENTS: the doubled keyword being read as a peer called `name`, which
// answered "peer not found: name" for a line Tab built.
func TestShowIPsecPeerBothSpellings(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{PeerName: "east", State: engine.StateEstablished}
	sa.InitiatorSPI[0] = 1
	require.True(t, table.Insert(sa))
	engine.SetActiveTableForTest(table)
	t.Cleanup(func() { engine.SetActiveTableForTest(nil) })

	d := ipsecDispatcher(t)
	for _, line := range []string{
		"show vpn ipsec peer name east",
		"show vpn ipsec peer name name east",
	} {
		t.Run(line, func(t *testing.T) {
			resp, err := d.Dispatch(&pluginserver.CommandContext{}, line)
			require.NoError(t, err)
			require.NotNil(t, resp)
			require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok)
			require.Equal(t, "east", data["peer-name"])
		})
	}

	resp, err := d.Dispatch(&pluginserver.CommandContext{}, "show vpn ipsec peer name east extra")
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "unexpected words after the peer name")
}
