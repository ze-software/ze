//go:build linux

// Design: docs/features/interfaces.md -- `show interface` on a config with no interface section
// Related: show_interface.go -- ensureShowBackend

package cmd_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// dispatcherWithNoBackend answers the daemon's dispatcher with no interface
// backend loaded, as on a config with no `interface` section, and closes the
// backend a dispatched line loads when the test ends. The kernel backend is
// the one the daemon registers (plugin/all, imported by this package's tests),
// so a line reads the host's interfaces, which needs no privilege.
func dispatcherWithNoBackend(t *testing.T) *plugindispatch.Dispatcher {
	t.Helper()
	d := ifaceDispatcher(t)
	require.Nil(t, iface.GetBackend(), "another test left an interface backend loaded")
	t.Cleanup(func() { assert.NoError(t, iface.CloseBackend()) })
	return d
}

// TestShowInterfaceReadsTheHostWithoutAnInterfaceSection dispatches each
// command that lists the host's interfaces on a daemon that has loaded no
// interface backend.
//
// VALIDATES: `show interface` and `show interface scan` load the host's default
// backend and answer from it, as `ze show interface` answers in the caller's
// own process. The loopback is in the answer, so it is the host's.
// PREVENTS: one line answering from a shell and refused through `ze cli` with
// "iface: no backend loaded".
func TestShowInterfaceReadsTheHostWithoutAnInterfaceSection(t *testing.T) {
	for _, line := range []string{"show interface", "show interface scan"} {
		t.Run(line, func(t *testing.T) {
			resp, err := dispatcherWithNoBackend(t).Dispatch(&plugindispatch.CommandContext{}, line)
			require.NoError(t, err)
			require.NotNil(t, resp)
			require.Equal(t, plugin.StatusDone, resp.Status, "refused: %s", resp.Error)
			answer, err := json.Marshal(resp.Data)
			require.NoError(t, err)
			assert.Contains(t, string(answer), `"name":"lo"`, "the host's loopback is missing")
		})
	}
}

// TestShowInterfaceUnknownTypeRefusedBeforeAndAfterTheBackendLoads dispatches
// one line twice. The first time no backend is loaded, so the dispatcher
// accepts the type unjudged and the query refuses it; the second time the
// first run's backend is loaded and the dispatcher refuses it itself.
//
// VALIDATES: the line gets one refusal, listing the types Ze knows and the link
// types the host has, whoever judges it.
// PREVENTS: the first line typed on such a daemon answering an empty list for
// a mistyped type.
func TestShowInterfaceUnknownTypeRefusedBeforeAndAfterTheBackendLoads(t *testing.T) {
	const line = "show interface | limit type nosuchtype"
	d := dispatcherWithNoBackend(t)

	first, err := d.Dispatch(&plugindispatch.CommandContext{}, line)
	require.NoError(t, err, "the dispatcher judged the type with no list to judge it by")
	require.NotNil(t, first)
	require.Equal(t, plugin.StatusError, first.Status, "answered %v", first.Data)
	assert.Contains(t, first.Error, "unknown interface type nosuchtype\nRegistered interface types are ")
	assert.Contains(t, first.Error, "\nfix: show interface | limit type device")
	require.NotNil(t, iface.GetBackend(), "the line loaded no backend")

	_, err = d.Dispatch(&plugindispatch.CommandContext{}, line)
	require.Error(t, err, "the dispatcher did not judge the type")
	assert.Equal(t, err.Error(), first.Error)
}
