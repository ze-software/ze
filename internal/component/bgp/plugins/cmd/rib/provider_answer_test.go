// Design: docs/architecture/api/commands.md — a provider's line renders by its hidden command's declarations
// Related: rib.go — registerProviderAnswer, the declarations of the bgp provider's answer

package rib

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// providerAnswerRoute is one BGP route of the bgp provider's answer: the
// address, peer and next-hop fields BGP declares as addresses, and an as-path
// attribute whose value child the table cell shows.
const providerAnswerRoute = `{"routes":[{"prefix":"10.0.0.0/24","family":"ipv4/unicast",` +
	`"protocol":"bgp","next-hop":"192.0.2.1","address":"192.0.2.2","peer":"192.0.2.3",` +
	`"as-path":{"value":"65001 65002","flags":"40"}}]}`

// providerStubResolver answers one name for every address, so `| resolve`
// decorates a field the instant it is selected.
type providerStubResolver struct{}

func (providerStubResolver) ResolvePTR(string) ([]string, error) {
	return []string{"router1.example.net."}, nil
}

// providerLineResolver resolves `show rib` as the dispatcher would, with no leaf.
func providerLineResolver(words []string) (command.CommandResolution, error) {
	if len(words) >= 2 && words[0] == "show" && words[1] == "rib" {
		return command.CommandResolution{Path: ribProviderCommand, Consumed: 2, Known: true, HoldsArgDefs: true}, nil
	}
	return command.CommandResolution{}, nil
}

// openShowRIBForTest opens show rib to providers, with the one `| limit`
// stage the line needs to select one, and registers the bgp provider on it,
// all taken back when the test ends, so the line reads only the declarations
// the test makes, whatever owner of show rib the test binary links.
func openShowRIBForTest(t *testing.T) {
	t.Helper()
	t.Cleanup(command.EmptyProtocolProvidersForTest())
	t.Cleanup(command.EmptyPipeFiltersForTest())
	command.RegisterPipeFilters([]string{ribProviderCommand}, command.PipeFilter{
		Name: "limit", Argument: command.ArgText, Keys: []string{ribrows.KeyProtocol, ribrows.KeyFamily},
	})
	command.RegisterProviderCommand(ribProviderCommand)
	command.RegisterProtocolProvider(ribProvider())
	command.SetPTRResolver(providerStubResolver{})
	t.Cleanup(func() { command.SetPTRResolver(nil) })
}

// VALIDATES: the declarations BGP restores on its provider's hidden command
// (registerProviderAnswer) are the ones a `show rib bgp` line reads: `| resolve`
// is admitted and decorates address, peer and next-hop; `| text` shows the
// as-path attribute's value child, as the restored table cell draws it, with
// the route columns in show rib's core order. No best-peer field and no
// best-path row order is declared: `| best` answers the one BGP row.
// PREVENTS: BGP's column orders, table cells and address fields declared where
// no reader looks, so `show rib bgp | resolve` decorates nothing BGP holds; a
// declaration naming a field the provider's rows no longer carry.
func TestBGPProviderAnswerDeclarationsReadOnTheLine(t *testing.T) {
	openShowRIBForTest(t)

	assert.Equal(t, []string{"address", "peer", "next-hop"}, command.AddressFieldsForCommand(cmdRibProviderQuery))
	orders := command.ColumnsForCommand(cmdRibProviderQuery)
	require.Len(t, orders, 2, "one order for the route rows and one for the | status record")
	assert.Equal(t, command.ColumnOrder(ribrows.CoreColumns()), orders[0],
		"the route rows are ordered as show rib's core keys")
	shape, declared := command.ShapeForCommand(cmdRibProviderQuery)
	require.True(t, declared, "the bgp provider's answer declares its shape")
	assert.Equal(t, command.ShapeTab, shape)
	assert.Equal(t, command.ColumnOrder{
		"running", "peers", "routes-in", "routes-out", "stale-routes",
		"route-counts", "route-counts-by-owner", "gr-state",
	}, orders[1], "the | status record's order")
	for _, order := range orders {
		assert.NotContains(t, order, "best-peer", "no order names the retired best-peer field")
	}

	line, err := command.ReadDispatchLineWith("show rib | limit protocol bgp | resolve | json", providerLineResolver)
	require.NoError(t, err)
	_, hidden, selected := line.Provider()
	require.True(t, selected, "the line selects the bgp provider")
	assert.Equal(t, cmdRibProviderQuery, hidden)
	require.NoError(t, line.ResidualRefusal(), "| resolve is admitted by the hidden command's address fields")
	rendered, _, failure := line.ApplyAnswerStep(providerAnswerRoute)
	require.Empty(t, failure)
	var answer struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal([]byte(rendered), &answer), "rendered: %s", rendered)
	require.Len(t, answer.Routes, 1)
	for _, field := range []string{"address", "peer", "next-hop"} {
		assert.Contains(t, answer.Routes[0], field+"-name", "the declared address field %s is decorated", field)
	}

	text, err := command.ReadDispatchLineWith("show rib | limit protocol bgp | text", providerLineResolver)
	require.NoError(t, err)
	drawn, isText, failure := text.ApplyAnswerStep(providerAnswerRoute)
	require.Empty(t, failure)
	require.True(t, isText)
	assert.Contains(t, drawn, "65001 65002", "the as-path cell shows its value child")
	assert.NotContains(t, drawn, "flags", "the cell hides the attribute's flags")
	assert.Less(t, strings.Index(drawn, "prefix"), strings.Index(drawn, "family"),
		"the route columns follow show rib's core order, prefix before family, never the alphabet: %s", drawn)
}

// TestBGPProviderAnswerResolvesToTab proves the bgp provider's answer, on its
// hidden command, resolves to the tab shape and its two column orders, and
// that an empty re-declaration of that command, as another package's init()
// running second would make, erases neither.
//
// VALIDATES: AC-4 of TestShowBgpRibResolvesToTab, on the command BGP's table
// now answers under (spec-show-rib-4-bgp-commands AC-3).
// PREVENTS: an empty declaration erasing the provider's shape or column
// orders when package initialization runs another declaration second.
func TestBGPProviderAnswerResolvesToTab(t *testing.T) {
	shape, declared := command.ShapeForCommand(cmdRibProviderQuery)
	require.True(t, declared, "%s declares its shape", cmdRibProviderQuery)
	assert.Equal(t, command.ShapeTab, shape)
	require.Len(t, command.ColumnsForCommand(cmdRibProviderQuery), 2)

	// An empty declaration made again with BGP's already in the registry
	// simulates the adverse initialization order and leaves the registry
	// holding what it held, so no cleanup is owed.
	command.RegisterShape([]string{cmdRibProviderQuery})
	command.RegisterColumns([]string{cmdRibProviderQuery})

	shape, declared = command.ShapeForCommand(cmdRibProviderQuery)
	require.True(t, declared, "after an empty declaration, %s still declares its shape", cmdRibProviderQuery)
	assert.Equal(t, command.ShapeTab, shape)
	assert.Len(t, command.ColumnsForCommand(cmdRibProviderQuery), 2,
		"after an empty declaration, %s keeps its two column orders", cmdRibProviderQuery)
}

// TestBGPProviderStatusColumnsExistInPayload proves each column of the
// `| status` order the bgp provider declares is a key bgp-rib's status record
// writes (RIBManager.status, rib_commands.go: route-counts,
// route-counts-by-owner and gr-state are row arrays).
//
// VALIDATES: AC-21, the status half of TestDeclaredColumnsExistInPayload, on
// the provider's hidden command (spec-show-rib-4-bgp-commands AC-3).
// PREVENTS: a declared status column the payload never carries.
func TestBGPProviderStatusColumnsExistInPayload(t *testing.T) {
	statusRow := decodeFixture(t, `{"running":true,"peers":2,"routes-in":10,"routes-out":4,`+
		`"stale-routes":0,`+
		`"route-counts":[{"address":"192.0.2.1","in":10,"out":4}],`+
		`"route-counts-by-owner":[{"owner":1,"address":"192.0.2.1","in":10,"out":4}],`+
		`"gr-state":[{"address":"192.0.2.1","stale-at":"2026-08-24T00:00:00Z","restart-time":120,"expires-at":"2026-08-24T00:02:00Z"}]}`)

	orders := command.ColumnsForCommand(cmdRibProviderQuery)
	require.Len(t, orders, 2, "one order for the route rows and one for the | status record")
	require.NotEmpty(t, orders[1])
	for _, column := range orders[1] {
		assert.Contains(t, statusRow, column, "the | status order declares %q; the producer writes %v",
			column, sortedRecordKeys(statusRow))
	}
}

// decodeFixture reads a fixture as an operator's chain reads an answer.
func decodeFixture(t *testing.T, payload string) map[string]any {
	t.Helper()

	var decoded map[string]any
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		t.Fatalf("fixture does not decode: %v", err)
	}
	return decoded
}

// sortedRecordKeys names a record's keys for a failure message.
func sortedRecordKeys(record map[string]any) []string {
	names := make([]string, 0, len(record))
	for name := range record {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
