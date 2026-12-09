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

	// bgp-rpki declares show bgp rpki in commandDecls()
	// (internal/component/bgp/plugins/rpki/rpki.go). No YANG node carries the
	// path and no builtin RPC answers it, so the entry can only have come from
	// registry.Registration.Commands.
	const path = "show bgp rpki"
	entry, found := byPath[path]
	require.True(t, found, "the catalog names no %q", path)
	assert.Equal(t, "tab", entry.AnswerShape)
	assert.Equal(t, [][]string{{
		"address", "port", "preference", "state", "synced", "version",
		"session-id", "serial", "refresh-interval", "retry-interval",
		"expire-interval",
	}}, entry.ColumnOrders)
	assert.Equal(t, []string{"address"}, entry.AddressFields)
	assert.NotEmpty(t, entry.ShortHelp, "%q publishes no summary", path)
	assert.NotEmpty(t, entry.PipeOperations, "%q publishes no operator", path)

	// A hidden declaration stays out. The daemon keeps it out of
	// VisibleCommandEntries and out of completion, so a catalog an operator
	// reads would be the only surface offering it.
	_, hidden := byPath["request bgp adj-rib-in claim-replay"]
	assert.False(t, hidden, "a hidden plugin command reached the published catalog")

}

// VALIDATES: AC-2. The catalog reports pipe ALIASES a plugin declares, which
// until now reached the daemon's Stage 1 message alone and so reached no reader
// outside a running daemon. bgp-rpki puts `cache`, `roas`, and `aspas` on
// `show bgp rpki` (internal/component/bgp/plugins/rpki/rpki.go, pipeDecls).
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
	aliases := help.Aliases(&entry)
	require.Len(t, aliases, 3, "%q publishes %d aliases", path, len(aliases))
	byAlias := make(map[string]struct{ desc, exp string }, len(aliases))
	for _, a := range aliases {
		byAlias[a.Name] = struct{ desc, exp string }{desc: a.Description, exp: a.Expansion}
	}
	for name, wantExp := range map[string]string{
		"cache": "get cache-servers",
		"roas":  "get roas",
		"aspas": "get aspas",
	} {
		got, ok := byAlias[name]
		require.True(t, ok, "%q missing plugin-declared alias %q", path, name)
		assert.NotEmpty(t, got.desc, "alias %q publishes no summary", name)
		assert.Equal(t, wantExp, got.exp, "alias %q publishes wrong expansion", name)
	}

	// Retired RPKI subcommands no longer appear in the catalog.
	for _, retired := range []string{"show bgp rpki roa", "show bgp rpki summary"} {
		_, named := byPath[retired]
		assert.False(t, named, "retired command %q still reached the published catalog", retired)
	}
}

// VALIDATES: a child command that declares its OWN answer publishes it, and
// does not inherit the declaration of an ancestor path. `show bgp rib` declares
// route/best/status column orders and four address fields
// (internal/component/bgp/plugins/cmd/rib/rib.go), while its child
// `show bgp rib rpf` declares a `doc` shape, its own column order, and its own
// two address fields (`source`, `next-hop`).
// PREVENTS: ancestor answer shapes, column orders, or address fields leaking
// onto child commands across a child boundary.
func TestHelpCommandGivesAMetaCommandItsOwnAnswer(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommand(&out, []string{help.FlagJSON}))

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))

	byPath := make(map[string]help.CommandEntry, len(entries))
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}

	// The ancestor still declares the routes, best-path, and status tables, so
	// the test compares parent and child declarations side by side.
	parent, found := byPath["show bgp rib"]
	require.True(t, found, "the catalog names no \"show bgp rib\"")
	assert.Equal(t, "tab", parent.AnswerShape)
	assert.Equal(t, []string{"address", "peer", "best-peer", "next-hop"}, parent.AddressFields)
	require.Len(t, parent.ColumnOrders, 3)

	const childPath = "show bgp rib rpf"
	child, named := byPath[childPath]
	require.True(t, named, "the catalog names no %q", childPath)
	assert.Equal(t, "doc", child.AnswerShape, "%q publishes the wrong shape", childPath)
	assert.Equal(t, [][]string{{
		"source", "family", "found", "matched-prefix", "next-hop", "distance", "metric",
	}}, child.ColumnOrders, "%q publishes the wrong column order", childPath)
	assert.Equal(t, []string{"source", "next-hop"}, child.AddressFields,
		"%q publishes the wrong address fields", childPath)
	for _, childOrder := range child.ColumnOrders {
		for _, parentOrder := range parent.ColumnOrders {
			assert.NotEqual(t, parentOrder, childOrder,
				"%q publishes a column order of its parent", childPath)
		}
	}

	for _, retired := range []string{"show bgp rib help", "show bgp rib events", "show bgp rib commands"} {
		_, stillPresent := byPath[retired]
		assert.False(t, stillPresent, "retired command %q still reached the published catalog", retired)
	}
}
