//go:build linux

package cli

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	ifacepkg "github.com/ze-software/ze/internal/component/iface"
)

// These run `ze show interface` against the host's kernel through the real
// local handler, which loads the kernel backend and closes it when it has
// answered (loadKernelBackend). They are serial, and each puts the backend
// the package's init loaded back, because the parallel tests read it.

// restoreKernelBackend reloads the backend active now when the test ends.
func restoreKernelBackend(t *testing.T) {
	t.Helper()
	previous := ifacepkg.ActiveBackendName()
	t.Cleanup(func() {
		if previous == "" {
			return
		}
		if err := ifacepkg.LoadBackend(previous); err != nil {
			t.Errorf("restore backend %q: %v", previous, err)
		}
	})
}

// decodeInterfaceRows answers the rows of a `{"interfaces": [...]}` answer.
func decodeInterfaceRows(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var envelope struct {
		Interfaces []map[string]any `json:"interfaces"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &envelope), "answer %s", raw)
	return envelope.Interfaces
}

// TestShowInterfaceLocalBriefIsAnInterfaceName asks what the real local
// handler answers for `ze show interface brief` now that `brief` is no former
// spelling: an interface name like any other word, looked up on the host.
//
// VALIDATES: AC-119: the local route answers exit 1, nothing on stdout, the
// unknown-interface refusal naming `brief`, and a fix in the `| limit name`
// form (the interface it names is the host's first, so the line is matched
// up to it); the text names no former spelling and no replacement for one.
// PREVENTS: `brief` recognized as a former spelling and answered with the
// view that replaced it.
func TestShowInterfaceLocalBriefIsAnInterfaceName(t *testing.T) {
	noArgDefs(t)
	restoreKernelBackend(t)
	code, stdout, stderr := invokeShowInterface(t, "brief")
	assert.Equal(t, 1, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, `error: show interface: unknown interface "brief"`)
	assert.Contains(t, stderr, "\nfix: show interface | limit name ")
	assert.NotContains(t, stderr, "retired")
	assert.NotContains(t, stderr, "| summary")
}

// TestShowInterfaceLocalUnknownTypeRefused asks what `ze show interface |
// limit type nosuchtype` answers when the process has no backend loaded as the
// line is judged, which is so in every process that runs that command.
//
// VALIDATES: the local route refuses a word that names no type, listing the
// types Ze knows and the link types the host has, as the daemon does.
// PREVENTS: exit 0 and an empty list for a mistyped type.
func TestShowInterfaceLocalUnknownTypeRefused(t *testing.T) {
	noArgDefs(t)
	restoreKernelBackend(t)
	require.NoError(t, ifacepkg.CloseBackend())
	code, stdout, stderr := invokeShowInterface(t, "|", "limit", "type", "nosuchtype")
	assert.Equal(t, 1, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "unknown interface type nosuchtype\nRegistered interface types are ")
	assert.Contains(t, stderr, "\nfix: show interface | limit type device")
}

// VALIDATES: AC-14's replacement for `ze interface show --json` lists the
// interfaces as a JSON array when no selector contributes pipe metadata.
// PREVENTS: the advertised fix printing plain text or an empty list.
func TestShowInterfaceLocalAllJSON(t *testing.T) {
	noArgDefs(t)
	restoreKernelBackend(t)
	code, stdout, stderr := invokeShowInterface(t, "|", "json")
	require.Equal(t, 0, code, "stderr: %s", stderr)
	var rows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &rows), "answer %s", stdout)
	assert.True(t, slices.ContainsFunc(rows, func(row map[string]any) bool {
		return row["name"] == "lo"
	}), "loopback missing from %s", stdout)
}

// TestShowInterfaceLocalLoopbackShorthand asks whether `ze show interface lo
// | json` answers the loopback alone, as `show interface | limit name lo`
// does, and not every interface of the host.
//
// VALIDATES: AC-9 on the local route through the real handler and kernel.
// PREVENTS: the regression where the word became `| limit name lo`, the
// handler read only Tokens(), and listed every interface.
func TestShowInterfaceLocalLoopbackShorthand(t *testing.T) {
	noArgDefs(t)
	restoreKernelBackend(t)
	code, stdout, stderr := invokeShowInterface(t, "lo", "|", "json")
	require.Equal(t, 0, code, "stderr: %s", stderr)
	rows := decodeRenderedRows(t, stdout, map[string]string{"op": "limit", "arg": "name lo"})
	require.Len(t, rows, 1, "answer %s", stdout)
	assert.Equal(t, "lo", rows[0]["name"])
}

// TestShowInterfaceLocalErrorsViewWord asks whether `ze show interface errors
// | json` answers the errors view, the projection the daemon's producer makes
// for `show interface | errors`, and not the interface list.
//
// Method: every row must carry exactly the errors view's fields, and the
// interfaces listed must be the ones the daemon handler lists for `| errors`
// read right after. Counter values are not compared: a host's drop counters
// move between the two reads, while a row's presence needs a counter to go
// from zero to non-zero in between.
//
// VALIDATES: AC-9 (a view word runs its view) on the local route.
// PREVENTS: `ze show interface errors` answering every interface.
func TestShowInterfaceLocalErrorsViewWord(t *testing.T) {
	noArgDefs(t)
	restoreKernelBackend(t)
	code, stdout, stderr := invokeShowInterface(t, "errors", "|", "json")
	require.Equal(t, 0, code, "stderr: %s", stderr)
	localRows := decodeRenderedRows(t, stdout, map[string]string{"op": "errors"})
	errorsFields := []string{"name", "rx-dropped", "rx-errors", "tx-dropped", "tx-errors"}
	localNames := make([]string, 0, len(localRows))
	for _, row := range localRows {
		fields := make([]string, 0, len(row))
		for field := range row {
			fields = append(fields, field)
		}
		slices.Sort(fields)
		assert.Equal(t, errorsFields, fields, "row %v is not an errors view row", row)
		name, isString := row["name"].(string)
		require.True(t, isString, "row %v has no name", row)
		localNames = append(localNames, name)
	}

	// The handler closed the backend it loaded; the daemon handler reads the
	// one the package's init loaded.
	require.NoError(t, ifacepkg.LoadBackend(backendKernel))
	daemonRows := decodeInterfaceRows(t, callShowInterfaceRPC(t,
		[]command.PipeOperation{{Name: ifacepkg.ShowInterfaceOpErrors}}))
	daemonNames := make([]string, 0, len(daemonRows))
	for _, row := range daemonRows {
		name, isString := row["name"].(string)
		require.True(t, isString, "daemon row %v has no name", row)
		daemonNames = append(daemonNames, name)
	}
	slices.Sort(localNames)
	slices.Sort(daemonNames)
	assert.Equal(t, daemonNames, localNames)
}

// A selector adds pipe metadata, so the interfaces list keeps its envelope.
func decodeRenderedRows(t *testing.T, raw string, wantStep map[string]string) []map[string]any {
	t.Helper()
	var envelope struct {
		Interfaces []map[string]any    `json:"interfaces"`
		Pipe       []map[string]string `json:"pipe"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &envelope), "answer %s", raw)
	require.NotNil(t, envelope.Interfaces, "answer %s", raw)
	assert.Equal(t, []map[string]string{wantStep}, envelope.Pipe)
	return envelope.Interfaces
}
