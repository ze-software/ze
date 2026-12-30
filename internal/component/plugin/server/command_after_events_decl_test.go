// Design: docs/architecture/api/process-protocol.md -- a command that declares it runs after queued events (Stage 1)
// Related: command_timeout_decl_test.go -- the same path for the declared time limit
// Related: internal/component/bgp/reactor/rfc4724_purge_queued_update_test.go -- bgp-rib's own declaration, started on both transports

package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestCommandWaitDeclarationReachesTheEngine reads a Stage 1 message as the engine
// does for a plugin on either transport, and registers its commands.
//
// VALIDATES: AC-31 (e) of the graceful restart defects. after-queued-events on one
// command of the list reaches that registered command and not its sibling, and a key
// the engine does not know is still refused by name.
// PREVENTS: a declared wait lost between Stage 1 and the dispatcher, which would let
// the command overtake queued events with nothing reported.
//
// MUTATION: drop AfterQueuedEvents from the CommandDef registerProcessCommands builds.
func TestCommandWaitDeclarationReachesTheEngine(t *testing.T) {
	message := []byte(`{"protocol-version":1,"commands":[{"name":"clear query waiting","after-queued-events":true},{"name":"show query waiting"}]}`)
	declaration, err := rpc.DecodeDeclaration("query", message)
	require.NoError(t, err)
	registry := dispatch.NewCommandRegistry()
	proc := process.NewProcess(plugin.PluginConfig{Name: "query"})
	registerProcessCommands(registry, proc, registrationFromRPC(&declaration))

	waits := registry.Lookup("clear query waiting")
	require.NotNil(t, waits)
	require.True(t, waits.AfterQueuedEvents, "the declared command lost its declaration")
	other := registry.Lookup("show query waiting")
	require.NotNil(t, other)
	require.False(t, other.AfterQueuedEvents, "a command that declares nothing waits")

	_, err = rpc.DecodeDeclaration("query", []byte(`{"protocol-version":1,"commands":[{"name":"show query waiting","after-events":true}]}`))
	require.ErrorContains(t, err, "after-events")
}
