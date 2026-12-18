// Design: docs/architecture/api/commands.md — a provider's line renders by its hidden command's declarations
// Related: rib.go — registerProviderAnswer, the attribute cells of the bgp provider's answer

package rib

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

const routeAttributeFixture = `{"routes":[{"peer":"192.0.2.1","prefix":"203.0.113.0/24","local-preference":{"value":125,"optional":false,"partial":false,"transitive":true}}]}`

// TestRouteTableProjectsAttributeValues verifies that on the line that selects
// BGP, `| text` and `| table` show a selected path attribute by its value and
// hide its flags.
//
// VALIDATES: the attribute table cell of the bgp provider's answer, read on
// show rib with `| limit protocol bgp` (spec-show-rib-4-bgp-commands AC-15).
// PREVENTS: a table cell that expands the attribute's flag object, or loses
// its value.
func TestRouteTableProjectsAttributeValues(t *testing.T) {
	openShowRIBForTest(t)
	for _, format := range []string{"text", "table"} {
		typed := "show rib | limit protocol bgp | select prefix local-preference | " + format
		line, err := command.ReadDispatchLineWith(typed, providerLineResolver)
		require.NoError(t, err, typed)
		answer, _, failure := line.ApplyAnswerStep(routeAttributeFixture)
		require.Empty(t, failure, typed)
		assert.Contains(t, answer, "local-preference", typed)
		assert.Contains(t, answer, "125", "%s: the cell shows the attribute's value", typed)
		assert.NotContains(t, answer, "optional", "%s: the cell hides the flags", typed)
		assert.NotContains(t, answer, "transitive", "%s: the cell hides the flags", typed)
	}
}

// TestRouteJSONKeepsAttributeFlagObject verifies that on the line that selects
// BGP, `| json` keeps a path attribute's whole object, its value and its
// flags.
//
// VALIDATES: structured formats keep the data shape the table cell projects
// (spec-show-rib-4-bgp-commands AC-15).
// PREVENTS: the table cell's projection leaking into `| json`.
func TestRouteJSONKeepsAttributeFlagObject(t *testing.T) {
	openShowRIBForTest(t)
	typed := "show rib | limit protocol bgp | json"
	line, err := command.ReadDispatchLineWith(typed, providerLineResolver)
	require.NoError(t, err, typed)
	answer, _, failure := line.ApplyAnswerStep(routeAttributeFixture)
	require.Empty(t, failure, typed)
	var routes struct {
		Routes []struct {
			LocalPreference map[string]any `json:"local-preference"`
		} `json:"routes"`
	}
	require.NoError(t, json.Unmarshal([]byte(answer), &routes), answer)
	require.Len(t, routes.Routes, 1)
	assert.EqualValues(t, 125, routes.Routes[0].LocalPreference["value"])
	assert.Equal(t, true, routes.Routes[0].LocalPreference["transitive"])
}
