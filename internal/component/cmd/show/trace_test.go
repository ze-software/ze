// Design: docs/architecture/diagnostics/production-diagnostics.md -- unit tests for show system trace and request system trace snapshot
// Related: trace.go -- trace inspection and snapshot handlers

package show

import (
	"encoding/base64"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/flightrec"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestHandleSystemTraceSnapshotAndFetch exercises request system trace snapshot,
// show system trace, show system trace | limit id <id>, and operator-error refusals when
// the flight recorder is stopped or an unknown snapshot ID is requested.
//
// VALIDATES: AC-3 -- live flight-recorder capture returns snapshot metadata,
// show system trace lists metadata without raw trace bytes, show system trace |
// limit id <id> returns go-trace-base64 payload, and stopped/unknown-ID calls return
// StatusError refusals.
// PREVENTS: broken YANG handler wiring, raw trace blobs leaking into list
// responses, or silent success on stopped recorder / missing snapshot IDs.
func TestHandleSystemTraceSnapshotAndFetch(t *testing.T) {
	flightrec.ResetForTest()
	t.Cleanup(flightrec.ResetForTest)

	stoppedResp, err := handleRequestSystemTraceSnapshot(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, stoppedResp)
	assert.Equal(t, plugin.StatusError, stoppedResp.Status)
	assert.NotEmpty(t, stoppedResp.Error)
	assert.Contains(t, stoppedResp.Error, "fix: ze show system trace")

	require.NoError(t, flightrec.Start())

	snapResp, err := handleRequestSystemTraceSnapshot(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, snapResp)
	require.Equal(t, plugin.StatusDone, snapResp.Status, "error=%s", snapResp.Error)

	snapData, ok := snapResp.Data.(plugin.Map)
	require.True(t, ok, "snapshot response data is %T, want plugin.Map", snapResp.Data)
	snapID, ok := snapData["id"].(string)
	require.True(t, ok, "snapshot id is %T, want string", snapData["id"])
	require.NotEmpty(t, snapID)
	assert.Equal(t, "operator-request", snapData["trigger"])
	assert.NotEmpty(t, snapData["captured-at"])
	snapBytes, ok := snapData["bytes"].(int)
	require.True(t, ok, "snapshot bytes is %T, want int", snapData["bytes"])
	assert.Greater(t, snapBytes, 0)

	listResp, err := handleShowSystemTrace(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, listResp)
	require.Equal(t, plugin.StatusDone, listResp.Status, "error=%s", listResp.Error)

	listData, ok := listResp.Data.(plugin.Map)
	require.True(t, ok, "list response data is %T, want plugin.Map", listResp.Data)
	assert.Equal(t, true, listData["enabled"])
	snaps, ok := listData["snapshots"].([]map[string]any)
	require.True(t, ok, "snapshots is %T, want []map[string]any", listData["snapshots"])
	found := false
	for _, row := range snaps {
		if row["id"] == snapID {
			found = true
			_, hasData := row["data"]
			assert.False(t, hasData, "list view must not include raw trace bytes")
		}
	}
	assert.True(t, found, "show system trace must list snapshot %q", snapID)

	fetchResp, err := handleShowSystemTrace(nil, traceLimitID(snapID))
	require.NoError(t, err)
	require.NotNil(t, fetchResp)
	require.Equal(t, plugin.StatusDone, fetchResp.Status, "error=%s", fetchResp.Error)

	fetchData, ok := fetchResp.Data.(plugin.Map)
	require.True(t, ok, "fetch response data is %T, want plugin.Map", fetchResp.Data)
	assert.Equal(t, snapID, fetchData["id"])
	assert.Equal(t, "go-trace-base64", fetchData["format"])
	encoded, ok := fetchData["data"].(string)
	require.True(t, ok, "fetch data is %T, want string", fetchData["data"])
	rawTrace, err := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, err)
	assert.NotEmpty(t, rawTrace)

	missingResp, err := handleShowSystemTrace(nil, traceLimitID("trace-nonexistent"))
	require.NoError(t, err)
	require.NotNil(t, missingResp)
	assert.Equal(t, plugin.StatusError, missingResp.Status)
	assert.NotEmpty(t, missingResp.Error)
	assert.Contains(t, missingResp.Error, "fix: ze show system trace")
}

// traceLimitID builds the arguments of `show system trace | limit id <id>`.
func traceLimitID(id string) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyID, id}},
	})
}

// VALIDATES: the retired `show system trace id <id>` form is refused by the
// dispatcher with the `| limit id` pipe form as its fix (AC-9, two words), and
// the one-word shorthand `show system trace <id>` runs as `| limit id <id>`.
// Moved from the handler's own refusal of a positional ID.
// PREVENTS: the handler reading an identifier from words the model never
// declares, so the usage line shows nothing to type and the validator judges
// nothing.
func TestShowSystemTraceRefusesPositionalID(t *testing.T) {
	flightrec.ResetForTest()
	t.Cleanup(flightrec.ResetForTest)
	require.NoError(t, flightrec.Start())

	snapResp, err := handleRequestSystemTraceSnapshot(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, snapResp.Status, "error=%s", snapResp.Error)
	snapData, ok := snapResp.Data.(plugin.Map)
	require.True(t, ok, "snapshot response data is %T, want plugin.Map", snapResp.Data)
	snapID, ok := snapData["id"].(string)
	require.True(t, ok, "snapshot id is %T, want string", snapData["id"])

	// The retired `id <id>` form is two words after the command: the
	// dispatcher refuses it with the `| limit id` fix. The one-word shorthand
	// of the same snapshot runs as its pipe form, which the handler answers.
	_, err = command.CanonicalLine("show system trace id " + snapID)
	require.Error(t, err, "the retired id <id> form must be refused")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "the refusal is not an operator error: %v", err)
	assert.Contains(t, refusal.Fix(), "show system trace | limit id")

	got, err := command.CanonicalLine("show system trace " + snapID)
	require.NoError(t, err)
	assert.Equal(t, "show system trace | limit id "+snapID, got)
	resp, err := handleShowSystemTrace(nil, traceLimitID(snapID))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status, "error=%s", resp.Error)
}
