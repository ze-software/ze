// Design: docs/architecture/behavior/peer-lifecycle.md -- the purge of a peer's retained paths
// Related: source_policy_reload.go -- purgeRetained, retainedPurgeRefusal

package reactor

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRetainedPurgeRefusalPrintsOneFix purges a peer's retained paths while
// bgp-rib holds the command and its process does not run, then words the
// refusal of the same failure as an answer's text and of a plain failure.
//
// VALIDATES: the refusal names the peer and prints one fix, alone on the last
// line: bgp-rib's restart when that is what failed, else the purge itself.
// PREVENTS: the purge command appended to the fix line of the refusal inside
// it, so the operator copies a line that is no command.
func TestRetainedPurgeRefusalPrintsOneFix(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", LocalAS: 65001})
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	r.api = srv
	config := plugin.PluginConfig{Name: "bgp-rib", Internal: true}
	srv.SetProcessManagerForTest(process.NewProcessManager([]plugin.PluginConfig{config}))
	stopped := process.NewProcess(config)
	for _, res := range srv.Dispatcher().Registry().Register(stopped, []plugindispatch.CommandDef{{Name: retainedPurgeCommand}}) {
		require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
	}
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301))

	native := r.purgeRetained(peer)
	require.ErrorIs(t, native, plugindispatch.ErrPluginProcessNotRunning)
	asText := opererr.New("the command got no answer", "ze could not send it", "ze request plugin restart bgp-rib")

	deadline := opererr.New(`ze stopped waiting for plugin "bgp-rib" to answer the command`,
		"ze does not know whether the command took effect", "ze show system subsystem list")
	const (
		purge     = "ze request bgp rib purge-stale 192.0.2.1"
		purgeNext = "Apply the fix below, then run " + purge
	)

	for _, tc := range []struct {
		name    string
		refusal error
		fix     string
		notSent bool // the purge never reached bgp-rib
		then    bool // the fix repairs bgp-rib, and the purge is run after it
	}{
		{"stopped bgp-rib", native, "ze request plugin restart bgp-rib", true, true},
		{"answer text", retainedPurgeRefusal(retainedPurge{address: "192.0.2.1"}, errors.New(asText.Error()), purge), "ze request plugin restart bgp-rib", false, true},
		{"deadline text", retainedPurgeRefusal(retainedPurge{address: "192.0.2.1"}, errors.New(deadline.Error()), purge), "ze show system subsystem list", false, true},
		{"plain failure", retainedPurgeRefusal(retainedPurge{address: "192.0.2.1"}, errors.New("the purge returned no answer"), purge), purge, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := tc.refusal.Error()
			require.True(t, strings.HasPrefix(text, "peer 192.0.2.1: the import policy now rejects its routes"), text)
			require.Equal(t, 1, strings.Count(text, "fix: "), "one fix in:\n%s", text)
			require.True(t, strings.HasSuffix(text, "\nfix: "+tc.fix), "the fix is the last line, alone, of:\n%s", text)
			require.Equal(t, tc.notSent, strings.Contains(text, "were not purged"), text)
			require.Equal(t, !tc.notSent, strings.Contains(text, "a retained path can still be advertised"), text)
			require.Equal(t, tc.then, strings.Contains(text, purgeNext), text)
		})
	}
}

// TestRetainedPurgeRefusalCarriesOneFix words the refusal of a cause that is
// itself a refusal carrying another one, as a retaining plugin answers when a store
// refused the cleanup.
//
// VALIDATES: the text holds the fix of the cause alone, on its last line, and every
// problem, why and plain cause, for a native cause and for its text.
// PREVENTS: the fix of each refusal inside the cause printed above the last line.
func TestRetainedPurgeRefusalCarriesOneFix(t *testing.T) {
	store := opererr.Wrap(errors.New("the store is closed"), "a store kept its rows", "it did not answer", "ze show errors")
	native := opererr.Wrap(store, "the retention did not end for 192.0.2.7", "its routes can be replayed", "ze request quiesce")
	for _, tc := range []struct {
		name  string
		cause error
	}{
		{"native", native},
		{"answer text", errors.New(native.Error())},
		{"native, after a refused end", &retentionEndError{announced: native, purge: errors.New(store.Error())}},
		{"answer text, after a refused end", &retentionEndError{announced: errors.New(native.Error())}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := retainedPurgeRefusal(retainedPurge{address: "192.0.2.1"}, tc.cause, exampleShowErrors).Error()
			require.Equal(t, 1, strings.Count(text, "fix: "), text)
			require.True(t, strings.HasSuffix(text, "\nfix: ze request quiesce"), text)
			for _, kept := range []string{"the retention did not end for 192.0.2.7", "its routes can be replayed",
				"a store kept its rows", "it did not answer", "the store is closed"} {
				require.Contains(t, text, kept)
			}
		})
	}
}

// TestRetainedPurgeRefusedByTheRIBKeepsItsText purges a peer's retained paths
// through a plugin that ran the purge and refused, as bgp-rib does when a
// destination refused a withdrawal (purgeStaleRefused).
//
// VALIDATES: the refusal keeps bgp-rib's text, which says what was removed and
// what to change, and its fix is ze show errors.
// PREVENTS: "those paths were not purged" above a text that says they were
// removed, and the purge named as the fix when running it again withdraws
// nothing.
func TestRetainedPurgeRefusedByTheRIBKeepsItsText(t *testing.T) {
	const name = "retained-purge-refusing-rib"
	const refused = "purge-stale removed the retained paths of peer 192.0.2.1, but a destination refused their withdrawal"
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	require.NoError(t, registry.Register(registry.Registration{
		Name: name, Description: "RIB fixture that refuses a purge",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnExecuteCommand(func(string, string, []string, string, []sdk.PipeOperation) (string, any, error) {
				return rpc.StatusError, nil, errors.New(refused)
			})
			if err := p.Run(context.Background(), &sdk.Registration{
				Commands: []sdk.CommandDecl{{Name: retainedPurgeCommand}},
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
	r := New(&Config{ListenAddr: "127.0.0.1:0", LocalAS: 65001})
	srv := policyFinalPluginServer(t, r, name)
	proc := srv.ProcessManager().Get(name)
	require.NotNil(t, proc)
	require.NotNil(t, proc.Bridge())
	lowEventually(t, proc.Bridge().HasExecuteCommand, "purge-stale callback published")

	err := r.purgeRetained(NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)))
	require.Error(t, err)
	text := err.Error()
	require.Contains(t, text, refused)
	require.NotContains(t, text, "were not purged")
	require.True(t, strings.HasSuffix(text, "\nfix: ze show errors"), text)
}
