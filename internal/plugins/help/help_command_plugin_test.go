//go:build ze_bgp

// VALIDATES: AC-3. `ze help command --json` names a command only a PLUGIN
// provides, and reports the shape, the column order and the address fields that
// plugin declares. The path reaches no YANG command tree and no local command
// registry, so before this the catalog answered that the command did not exist.
// PREVENTS: a published catalog that silently omits every purely
// plugin-provided command. It answered 270 commands at ze_core,ze_bgp and named
// no `show bgp rpki` path, while the plugin declared a shape and a column order
// for four of them.
//
// The file is tagged ze_bgp because bgp-rpki and bgp-adj-rib-in are behind that
// gate. The normal unit run carries every feature tag
// (internal/le/go/toolchain, Toolchain.TestTags).

package help_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/help"
)

func TestHelpCommandNamesAPluginCommand(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommand(&out, []string{help.FlagJSON}))

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))

	byPath := make(map[string]help.CommandEntry, len(entries))
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}

	// bgp-rpki declares all three in commandDecls()
	// (internal/component/bgp/plugins/rpki/rpki.go). No YANG node carries the
	// path and no builtin RPC answers it, so the entry can only have come from
	// registry.Registration.Commands.
	const path = "show bgp rpki roa"
	entry, found := byPath[path]
	require.True(t, found, "the catalog names no %q", path)
	assert.Equal(t, "tab", entry.AnswerShape)
	assert.Equal(t, [][]string{{"prefix", "max-length", "asn"}}, entry.ColumnOrders)
	assert.Equal(t, []string{"prefix"}, entry.AddressFields)
	assert.NotEmpty(t, entry.ShortHelp, "%q publishes no summary", path)
	assert.NotEmpty(t, entry.PipeOperations, "%q publishes no operator", path)

	// A hidden declaration stays out. The daemon keeps it out of
	// VisibleCommandEntries and out of completion, so a catalog an operator
	// reads would be the only surface offering it.
	_, hidden := byPath["request bgp adj-rib-in claim-replay"]
	assert.False(t, hidden, "a hidden plugin command reached the published catalog")

}

// VALIDATES: AC-2. The catalog reports a pipe ALIAS a plugin declares, which
// until now reached the daemon's Stage 1 message alone and so reached no reader
// outside a running daemon. bgp-rpki puts `summary` on `show bgp rpki`
// (internal/component/bgp/plugins/rpki/rpki.go, pipeDecls).
// PREVENTS: the published catalog listing a plugin's commands without the names
// they answer to, which is the second of the two deferral rows this spec exists
// to close.
func TestHelpCommandReportsAPluginDeclaredAlias(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommand(&out, []string{help.FlagJSON}))

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))

	byPath := make(map[string]help.CommandEntry, len(entries))
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}

	const path = "show bgp rpki"
	entry, found := byPath[path]
	require.True(t, found, "the catalog names no %q", path)
	require.Len(t, help.Aliases(&entry), 1, "%q publishes %d aliases", path, len(help.Aliases(&entry)))
	assert.Equal(t, "summary", help.Aliases(&entry)[0].Name)
	assert.NotEmpty(t, help.Aliases(&entry)[0].Description, "the alias publishes no summary")
	assert.NotEmpty(t, help.Aliases(&entry)[0].Expansion,
		"the alias publishes no expansion, which is the whole of what the name does")

	// The barrier holds. An alias sits on ONE command path, and the plugin's
	// own commands below it answer to no inherited name
	// (internal/component/command/alias.go, aliasBarriers).
	for _, below := range []string{"show bgp rpki roa", "show bgp rpki summary"} {
		child, named := byPath[below]
		require.True(t, named, "the catalog names no %q", below)
		assert.Empty(t, help.Aliases(&child), "%q inherited an alias that sits on %q", below, path)
	}
}

// VALIDATES: a command that declares its OWN answer publishes it, and does not
// publish the declaration of an ancestor path. `show bgp rib` declares the
// eleven route columns and two address fields
// (internal/component/bgp/plugins/cmd/rib/rib.go), and the three meta-commands
// under it answer subcommand names, command rows and event names.
// PREVENTS: the two channels resolving one after the other rather than by path
// length together. `ze help command --json` published route columns and
// `| resolve` on `show bgp rib help`, `show bgp rib commands` and
// `show bgp rib events`, whose producers (ribHelp, ribCommandList,
// ribEventList, internal/component/bgp/plugins/rib/rib_commands.go) write not
// one of the eleven keys and hold no address.
func TestHelpCommandGivesAMetaCommandItsOwnAnswer(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommand(&out, []string{help.FlagJSON}))

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))

	byPath := make(map[string]help.CommandEntry, len(entries))
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}

	// The ancestor still declares the routes, so the test compares two answers
	// rather than asserting one absence.
	parent, found := byPath["show bgp rib"]
	require.True(t, found, "the catalog names no \"show bgp rib\"")
	assert.Equal(t, "tab", parent.AnswerShape)
	assert.Equal(t, []string{"peer", "next-hop"}, parent.AddressFields)
	require.Len(t, parent.ColumnOrders, 1)
	routeColumns := parent.ColumnOrders[0]

	for path, want := range map[string]help.CommandEntry{
		"show bgp rib help":     {AnswerShape: "map"},
		"show bgp rib events":   {AnswerShape: "map"},
		"show bgp rib commands": {AnswerShape: "tab", ColumnOrders: [][]string{{"name", "description"}}},
	} {
		entry, named := byPath[path]
		require.True(t, named, "the catalog names no %q", path)
		assert.Equal(t, want.AnswerShape, entry.AnswerShape, "%q publishes the wrong shape", path)
		assert.Equal(t, want.ColumnOrders, entry.ColumnOrders, "%q publishes the wrong column order", path)
		assert.Empty(t, entry.AddressFields,
			"%q declares an address field, and its answer holds no address", path)
		for _, order := range entry.ColumnOrders {
			assert.NotEqual(t, routeColumns, order,
				"%q publishes the route column order of its parent", path)
		}
	}
}
