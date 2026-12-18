//go:build ze_bgp

// VALIDATES: AC-3. `ze help command '|' json` names a command only a PLUGIN
// provides, and reports the shape, the column order and the address fields that
// plugin declares. Such a path reaches no YANG command tree and no local command
// registry, so before this the catalog answered that the command did not exist.
// The subject is a probe plugin registered for the test, whose command is
// declared on its registry.Registration.Commands, and whose node, in a -cmd
// fixture module, carries its summary and no ze:command.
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
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/plugins/help"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// registerDeclarationProbe registers, for the rest of the test, a plugin whose
// only command is decl, and refuses to go on while an in-tree registry
// declares a shape, a column order or address fields for decl's path or an
// ancestor of it. That refusal is what keeps the probe on the plugin route:
// command.DeclaredForCommand answers a path from whichever channel declares
// it, so an in-tree declaration would answer the probe with the plugin route
// broken, as it came to answer `show bgp rpki`.
func registerDeclarationProbe(t *testing.T, name string, decl *rpc.CommandDecl) {
	t.Helper()
	if shape, declared := command.ShapeForCommand(decl.Name); declared {
		t.Fatalf("an in-tree package declares shape %s for %q, so the probe would not reach Registration.Commands",
			shape, decl.Name)
	}
	if orders := command.ColumnsForCommand(decl.Name); len(orders) != 0 {
		t.Fatalf("an in-tree package declares column orders %v for %q, so the probe would not reach Registration.Commands",
			orders, decl.Name)
	}
	if fields := command.AddressFieldsForCommand(decl.Name); len(fields) != 0 {
		t.Fatalf("an in-tree package declares address fields %v for %q, so the probe would not reach Registration.Commands",
			fields, decl.Name)
	}

	snapshot := pluginregistry.Snapshot()
	t.Cleanup(func() { pluginregistry.Restore(snapshot) })
	if err := pluginregistry.Register(pluginregistry.Registration{
		Name:        name,
		Description: "Probe for a command declared only on its plugin registration",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		Commands:    []rpc.CommandDecl{*decl},
	}); err != nil {
		t.Fatalf("register probe plugin %s: %v", name, err)
	}
}

func TestHelpCommandNamesAPluginCommand(t *testing.T) {
	const (
		probePath    = "show zz-help-plugin probe"
		probeSummary = "Probe command summary its node declares."
	)
	// The probe's node carries its summary as ze:help and no ze:command, so no
	// wire method names it, and the declaration states no summary: a match can
	// only come from the node, the one source of a command's help (spec
	// cli-command-rationalization-families AC-99).
	t.Cleanup(yangtest.UseModule(t, "help-plugin-probe-cmd.yang", `
module help-plugin-probe-cmd {
 namespace "urn:test:help-plugin-probe"; prefix hpp;
 import ze-extensions { prefix ze; }
 container show { config false;
  container zz-help-plugin { config false;
   container probe { config false; ze:help "`+probeSummary+`"; }
  }
 }
}`))
	// Neither alphabetical nor any order a reader could build, so a match can
	// only come from the declaration.
	probeColumns := []string{"state", "address", "uptime"}
	registerDeclarationProbe(t, "zz-help-plugin-probe", &rpc.CommandDecl{
		Name:          probePath,
		Shape:         "tab",
		Columns:       probeColumns,
		AddressFields: []string{"address"},
	})

	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommandJSON(&out, nil))

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))

	byPath := make(map[string]help.CommandEntry, len(entries))
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}

	// The probe's node carries no ze:command, so no wire method names it, and
	// it has no in-tree declaration (registerDeclarationProbe checks the
	// second), so its entry can only have come from
	// registry.Registration.Commands, with its summary from its node.
	probe, found := byPath[probePath]
	require.True(t, found, "the catalog names no %q, so the plugin's Registration.Commands did not reach it", probePath)
	assert.Empty(t, probe.WireMethod, "%q publishes a wire method, and only its plugin registration names it", probePath)
	assert.Equal(t, "tab", probe.AnswerShape)
	assert.Equal(t, [][]string{probeColumns}, probe.ColumnOrders)
	assert.Equal(t, []string{"address"}, probe.AddressFields)
	assert.Equal(t, probeSummary, probe.ShortHelp)
	assert.NotEmpty(t, probe.PipeOperations, "%q publishes no operator", probePath)

	// bgp-rpki declares show bgp rpki in commandDecls()
	// (internal/component/bgp/plugins/rpki/rpki.go). It was the subject until
	// it gained a YANG node with a builtin RPC (ze-bgp:show-rpki) and declared
	// its shape in-tree at init (command.RegisterDeclaredShapes in its
	// register.go), so its entry no longer comes from Registration.Commands.
	// It stays asserted, because the catalog must still publish what it
	// declares, whichever channel carries it.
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

	// A command whose node carries ze:hidden stays out (claim-replay's node in
	// ze-rib-cmd.yang does). The daemon marks its command list row hidden and
	// keeps it out of completion, so a catalog an operator reads would be the only
	// surface offering it.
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
	require.Equal(t, 0, help.RenderHelpCommandJSON(&out, nil))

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
// does not inherit the declaration of an ancestor path. `show rib` declares
// a `tab` shape, the route column order and two address fields
// (`prefix`, `next-hop`; internal/component/sysrib/register.go, commandDecls),
// while its child `show rib rpf` declares a `doc` shape, its own column order,
// and its own three address fields (`source`, `matched-prefix`, `next-hop`).
// PREVENTS: ancestor answer shapes, column orders, or address fields leaking
// onto child commands across a child boundary.
func TestHelpCommandGivesAMetaCommandItsOwnAnswer(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommandJSON(&out, nil))

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))

	byPath := make(map[string]help.CommandEntry, len(entries))
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}

	// The ancestor declares the route table, so the test compares parent and
	// child declarations side by side.
	parent, found := byPath["show rib"]
	require.True(t, found, "the catalog names no \"show rib\"")
	assert.Equal(t, "tab", parent.AnswerShape)
	assert.Equal(t, []string{"prefix", "next-hop"}, parent.AddressFields)
	require.Len(t, parent.ColumnOrders, 1)

	const childPath = "show rib rpf"
	child, named := byPath[childPath]
	require.True(t, named, "the catalog names no %q", childPath)
	assert.Equal(t, "doc", child.AnswerShape, "%q publishes the wrong shape", childPath)
	assert.Equal(t, [][]string{{
		"source", "family", "found", "matched-prefix", "next-hop", "distance", "metric",
	}}, child.ColumnOrders, "%q publishes the wrong column order", childPath)
	assert.Equal(t, []string{"source", "matched-prefix", "next-hop"}, child.AddressFields,
		"%q publishes the wrong address fields", childPath)
	for _, childOrder := range child.ColumnOrders {
		for _, parentOrder := range parent.ColumnOrders {
			assert.NotEqual(t, parentOrder, childOrder,
				"%q publishes a column order of its parent", childPath)
		}
	}

	for _, retired := range []string{
		"show bgp rib help", "show bgp rib events", "show bgp rib commands", "show bgp rib", "show bgp rib rpf",
	} {
		_, stillPresent := byPath[retired]
		assert.False(t, stillPresent, "retired command %q still reached the published catalog", retired)
	}
}
