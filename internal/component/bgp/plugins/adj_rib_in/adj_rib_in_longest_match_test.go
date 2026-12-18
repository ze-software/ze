// Design: docs/architecture/plugin/rib-storage-design.md -- Adj-RIB-In command handlers
// Related: rib_commands.go -- resolveLongestMatchLocked, admitsLongestMatch
package adj_rib_in

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestAdjRIBInLongestMatch proves `show rib bgp <address> | adj-rib-in`, which
// runs as `| limit longest-match <address> | adj-rib-in`, answers the routes of
// the most specific prefix containing the address over every selected peer,
// in the rows and in the status counts alike: the first peer holds
// 10.0.0.0/24 and the second only 10.0.0.0/16, so 10.0.0.9 answers the first
// peer's /24 alone, while an address no route contains answers no row.
//
// VALIDATES: the Adj-RIB-In view answers the address form as the RIB does.
// PREVENTS: the default address form refused by bgp-adj-rib-in, or answered
// per peer with the second peer's /16 beside the /24.
func TestAdjRIBInLongestMatch(t *testing.T) {
	r := newTestManager(t)
	r.handleReceived(stage3NamedPeerUpdate(t, "192.0.2.1", "edge1", "10.0.0.0/24", "180a0000", "192.0.2.1"))
	r.handleReceived(stage3NamedPeerUpdate(t, "192.0.2.2", "", "10.0.0.0/16", "100a00", "192.0.2.2"))

	longest := func(address string) sdk.PipeOperation {
		return sdk.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyLongestMatch, address}}
	}
	rowsOf := func(t *testing.T, pipes ...sdk.PipeOperation) []any {
		t.Helper()
		status, data, err := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*", pipes...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		encoded, err := json.Marshal(data)
		require.NoError(t, err)
		var out map[string]any
		require.NoError(t, json.Unmarshal(encoded, &out))
		rows, isList := out[routeKeyRoutes].([]any)
		require.True(t, isList, "the routes are a list: %s", encoded)
		return rows
	}

	rows := rowsOf(t, sdk.PipeOperation{Name: pipeOpAdjRIBIn}, longest("10.0.0.9"))
	require.Len(t, rows, 1, "only the longest prefix over both peers answers: %v", rows)
	row, isRow := rows[0].(map[string]any)
	require.True(t, isRow)
	attrs, ok := row[routeKeyAttributes].(map[string]any)
	require.True(t, ok, "route row must carry attributes")
	assert.Equal(t, "192.0.2.1", attrs[routeKeyAddress])
	assert.Equal(t, "10.0.0.0/24", row[routeKeyPrefix])

	// The second peer's /16 is the longest match of an address outside the /24.
	rows = rowsOf(t, sdk.PipeOperation{Name: pipeOpAdjRIBIn}, longest("10.0.200.1"))
	require.Len(t, rows, 1, "%v", rows)
	row, isRow = rows[0].(map[string]any)
	require.True(t, isRow)
	assert.Equal(t, "10.0.0.0/16", row[routeKeyPrefix])

	assert.Empty(t, rowsOf(t, sdk.PipeOperation{Name: pipeOpAdjRIBIn}, longest("172.16.0.1")),
		"an address no route contains answers no row")

	status, data, err := r.handleCommand(cmdAdjRIBInQueryStatus, nil, "*",
		sdk.PipeOperation{Name: pipeOpAdjRIBIn}, longest("10.0.0.9"), sdk.PipeOperation{Name: pipeOpStatus})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	encoded, err := json.Marshal(data)
	require.NoError(t, err)
	var doc struct {
		TotalRoutes int `json:"total-routes"`
	}
	require.NoError(t, json.Unmarshal(encoded, &doc))
	assert.Equal(t, 1, doc.TotalRoutes, "the status counts the same selection the rows answer")

	_, _, badErr := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*",
		sdk.PipeOperation{Name: pipeOpAdjRIBIn}, longest("10.0.0.0/24"))
	require.Error(t, badErr, "longest-match takes an address, not a prefix")
	assert.Contains(t, badErr.Error(), "limit longest-match")
}
