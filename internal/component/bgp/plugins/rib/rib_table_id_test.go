package rib

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

// TestReceivedRowsLimitTableID proves `| limit table-id <n>` narrows BGP's own
// received rows through the command that answers `show rib bgp`: every one is in
// the main table, 254, and none is in another.
//
// VALIDATES: spec-vrf-2 AC-18 for BGP's received routes.
// PREVENTS: BGP refusing the key show rib declares, or listing its main-table
// routes under the number of an instance table.
// MUTATION: in routeTableIDMatch, answer true for every row; 1001 lists all four.
// MUTATION: refuse rowKeyTableID in buildValueFilterStage; the command fails.
func TestReceivedRowsLimitTableID(t *testing.T) {
	r := longestMatchRIB(t)
	all := longestMatchRows(t, r)
	require.Len(t, all, 4, "two peers each hold two prefixes")

	assert.ElementsMatch(t, all, longestMatchRows(t, r, "limit", "table-id", "254"))
	assert.Equal(t, 4, longestMatchCount(t, r, "limit", "table-id", "254", "count"))

	assert.Empty(t, longestMatchRows(t, r, "limit", "table-id", "1001"))
	assert.Zero(t, longestMatchCount(t, r, "limit", "table-id", "1001", "count"))
}

// TestValidLimitKeysAreTheDeclaredKeys holds the key list this package writes in
// a refusal to the keys the registry has for `show rib bgp`.
//
// VALIDATES: spec-vrf-2 AC-18: the list names table-id.
// PREVENTS: a key added to show rib or to its bgp provider and left out here.
// MUTATION: remove table-id from validLimitKeysList.
func TestValidLimitKeysAreTheDeclaredKeys(t *testing.T) {
	var declared []string
	for _, filter := range command.PipeFiltersForCommand(providerCommand) {
		if filter.Name == filterLimit {
			declared = append(declared, filter.Keys...)
		}
	}
	require.NotEmpty(t, declared, "show rib declares no limit key")
	provider, registered := command.ProtocolProviderFor(providerCommand, providerProtocol)
	require.True(t, registered)
	for _, key := range provider.Keys {
		declared = append(declared, key.Key)
	}
	assert.ElementsMatch(t, declared, strings.Split(validLimitKeysList, ", "))
}

// VALIDATES: spec-vrf-2: `show rib bgp | limit table-id 254` keeps every row
// `| limit table default` keeps, another number keeps none, and an injected
// protocol's row, in none of Ze's tables, matches no number.
// PREVENTS: BGP refusing the key show rib declares, or listing its main-table
// routes under an instance table.
func TestProtocolRowsAnswerTableID(t *testing.T) {
	for _, tc := range []struct {
		value    string
		injected string
		want     bool
	}{
		{"254", "", true}, {"1001", "", false}, {"254", "bmp", false},
	} {
		stage, fault := buildValueFilterStage(rowKeyTableID, tc.value)
		if fault != "" {
			t.Fatalf("table-id %s refused: %s", tc.value, fault)
		}
		if got := routeTableIDMatch(stage.tableID)(RouteItem{injected: tc.injected}); got != tc.want {
			t.Errorf("table-id %s keeps a row injected by %q: %v, want %v", tc.value, tc.injected, got, tc.want)
		}
	}
}
