package help_test

import (
	"bytes"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/plugins/help"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestCollectCommands(t *testing.T) {
	entries := collectCommandsForTest(t)
	require.NotEmpty(t, entries, "help.CollectCommands must return commands")

	for _, e := range entries {
		assert.NotEmpty(t, e.Path, "every entry must have a path")
		assert.NotEmpty(t, e.Mode, "every entry must have a mode")
		assert.NotEmpty(t, e.ShortHelp, "command %q must have a description", e.Path)
	}

	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		assert.False(t, seen[e.Path], "duplicate path %q", e.Path)
		seen[e.Path] = true
	}

	for i := 1; i < len(entries); i++ {
		assert.True(t, entries[i-1].Path <= entries[i].Path,
			"entries must be sorted: %q > %q", entries[i-1].Path, entries[i].Path)
	}
}

// TestCollectCommandsIncludesBothRoutes checks the live catalog for a local-data
// command and a plain local shortcut whose path the daemon also serves.
func TestCollectCommandsIncludesBothRoutes(t *testing.T) {
	// The executable owns this shortcut, so reproduce its registration as the
	// existing operator test does without linking cmd/ze into this package.
	if !command.HasLocal("show version") {
		command.MustRegisterLocal("show version", func(command.ValidatedArgs) int { return 0 })
	}
	cases := []struct {
		path      string
		localData bool
		mode      string
	}{
		{path: "clear debug", localData: true, mode: "daemon, offline"},
		{path: "show version", mode: "read-only, offline"},
	}
	entries := collectCommandsForTest(t)
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			if !command.HasLocal(tc.path) {
				t.Fatalf("%s has no local route", tc.path)
			}
			if command.HasLocalData(tc.path) != tc.localData {
				t.Fatalf("%s no longer covers the intended local handler kind", tc.path)
			}
			for _, entry := range entries {
				if entry.Path != tc.path {
					continue
				}
				if entry.WireMethod == "" {
					t.Fatalf("%s has no daemon route", tc.path)
				}
				if entry.Mode != tc.mode {
					t.Errorf("%s mode = %q, want %q", tc.path, entry.Mode, tc.mode)
				}
				return
			}
			t.Fatalf("%s is absent from the catalog", tc.path)
		})
	}
}

func TestFilterCommands(t *testing.T) {
	entries := []help.CommandEntry{
		{Path: "show bgp peers", ShortHelp: "List all BGP peer sessions", Mode: "read-only"},
		{Path: "set bgp peer", ShortHelp: "Configure a BGP peer", Mode: "daemon"},
		{Path: "show interface", ShortHelp: "List OS network interfaces", Mode: "read-only"},
	}

	filtered := help.FilterCommands(entries, "bgp")
	assert.Len(t, filtered, 2)
	for _, e := range filtered {
		assert.Contains(t, e.Path+e.ShortHelp, "bgp")
	}

	filtered = help.FilterCommands(entries, "BGP")
	assert.Len(t, filtered, 2, "filter must be case-insensitive")

	filtered = help.FilterCommands(entries, "interface")
	assert.Len(t, filtered, 1)
	assert.Equal(t, "show interface", filtered[0].Path)

	filtered = help.FilterCommands(entries, "nonexistent")
	assert.Empty(t, filtered)
}

func TestExtractCommandFilter(t *testing.T) {
	assert.Equal(t, "bgp", help.ExtractCommandFilter([]string{"bgp", "--verbose"}))
	assert.Equal(t, "", help.ExtractCommandFilter([]string{"--verbose"}))
	assert.Equal(t, "show", help.ExtractCommandFilter([]string{"show"}))
	assert.Equal(t, "", help.ExtractCommandFilter(nil))
}

// VALIDATES: the published command catalog spells an argument placeholder as
// <id>, not as a unicode escape.
// PREVENTS: the state the gh-pages catalog reached on 2026-08-29, where every
// angle bracket in a usage line was published as a six-character escape,
// because encoding/json escapes HTML by default and this encoder had never
// said otherwise. The bytes decode to the same string, so no parser complains
// and nothing goes red. A person reading the reference is the one who pays.
func TestCommandJSONDoesNotEscapeAngleBrackets(t *testing.T) {
	entries := []help.CommandEntry{{
		Path:      "request cache expire",
		ShortHelp: "Remove a cached message immediately.\nUsage: request cache expire <id>.",
		Mode:      "daemon",
	}}

	var out bytes.Buffer
	require.Equal(t, 0, help.PrintCommandJSON(&out, entries))

	assert.Contains(t, out.String(), "<id>",
		"the catalog must publish the placeholder as written")
	assert.NotContains(t, strings.ToLower(out.String()), "u003c",
		"an angle bracket must not reach the catalog as a unicode escape")

	var round []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &round))
	require.Len(t, round, 1)
	assert.Equal(t, entries[0].ShortHelp, round[0].ShortHelp,
		"the answer must still parse back to the description it was given")
}

// mandatoryTail returns the usage line with every bracketed group removed, so
// what is left is the part of the invocation an operator cannot omit.
//
// The brackets do not nest: writeUsageToken (internal/component/command/usage.go)
// writes one pair around one group and its values.
func mandatoryTail(usage string) string {
	var kept strings.Builder
	depth := 0
	for _, r := range usage {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		default:
			if depth == 0 {
				kept.WriteRune(r)
			}
		}
	}
	return kept.String()
}

// VALIDATES: AC-1 and AC-12 -- every catalog entry that carries a wire method
// publishes a non-empty usage string and an ordered grammar, rendering the
// grammar reproduces the usage byte for byte, and `args` is unchanged.
// PREVENTS: an agent parsing angle and square brackets out of a rendered string,
// and the two projections drifting apart.
func TestHelpCommandJSONPublishesUsage(t *testing.T) {
	entries := collectCommandsForTest(t)
	require.NotEmpty(t, entries)

	withWireMethod := 0
	for _, e := range entries {
		if e.WireMethod == "" {
			continue
		}
		withWireMethod++
		assert.NotEmpty(t, e.Usage, "%s publishes no usage", e.Path)
		assert.NotEmpty(t, e.Grammar, "%s publishes no grammar", e.Path)
		assert.Equal(t, e.Usage, command.UsageLine(e.Grammar),
			"%s: the grammar and the usage string disagree", e.Path)
		// The path keywords open the grammar, in order. A value belongs to the
		// container that declares it, so it sits between two path keywords
		// rather than after all of them, and the rendered line is therefore not
		// a prefix match on the flat path.
		//
		// A keyword AFTER the path is a mandatory group, which is the one shape
		// that flattens into a keyword and its values rather than into a group
		// token (`ze:modifier "required"`, internal/component/command/usage.go,
		// appendGroupTokens). `debug ip ospf inject opaque scope <link|area|as>
		// id <opaque-id>` is that case. Every optional group keeps its own
		// token kind, so it can never reach this list.
		keywords := make([]string, 0, len(e.Grammar))
		for _, token := range e.Grammar {
			if token.Kind == command.UsageKeyword {
				keywords = append(keywords, token.Text)
			}
		}
		path := strings.Fields(e.Path)
		require.GreaterOrEqual(t, len(keywords), len(path),
			"%s: the grammar states fewer keywords than the command path", e.Path)
		assert.Equal(t, path, keywords[:len(path)],
			"%s: the grammar does not open with the command path", e.Path)
		for _, extra := range keywords[len(path):] {
			assert.Contains(t, mandatoryTail(e.Usage), extra,
				"%s: the keyword %q is not in the mandatory part of %q", e.Path, extra, e.Usage)
		}
	}
	assert.Positive(t, withWireMethod, "no entry carries a wire method")

	// A local command runs no wire method and has no node, so it states no
	// invocation form. The type dictionary is untouched either way.
	for _, e := range entries {
		if e.WireMethod == "" {
			assert.Empty(t, e.Grammar, "%s is local and publishes a grammar", e.Path)
		}
	}
}

// VALIDATES: the published grammar survives the JSON round trip, kind names
// included.
// PREVENTS: a catalog reader that parses the answer back seeing a kind it
// cannot name.
func TestHelpCommandJSONGrammarRoundTrips(t *testing.T) {
	entries := []help.CommandEntry{{
		Path:       "show system sockets",
		Mode:       "daemon",
		WireMethod: "ze-cmd:show-system-sockets",
		Grammar: []command.UsageToken{
			{Text: "show", Kind: command.UsageKeyword},
			{Text: "port", Kind: command.UsageOption},
		},
		Usage: "show [port <port>]",
	}}

	var out bytes.Buffer
	require.Equal(t, 0, help.PrintCommandJSON(&out, entries))
	assert.Contains(t, out.String(), `"kind": "option"`,
		"the catalog must publish the kind as a word")

	var round []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &round))
	require.Len(t, round, 1)
	assert.Equal(t, entries[0].Grammar, round[0].Grammar)
}

// TestCommandCatalogCarriesSummaryAndHelp reads the published catalog and
// asserts the two declared help texts arrive under two distinct kebab-case
// keys, each holding what its node declares.
//
// VALIDATES: AC-6 -- `ze help command '|' json` carries the summary and the long
// help separately.
// PREVENTS: an agent parsing one string for two answers, and the table row
// cutting a summary at the first newline.
func TestCommandCatalogCarriesSummaryAndHelp(t *testing.T) {
	entries := []help.CommandEntry{{
		Path:        "show bgp rib",
		Mode:        "read-only",
		ShortHelp:   "Show the BGP RIB.",
		Description: "The RIB answers per family.\nAdd a prefix to narrow it.",
	}, {
		// An unconverted node, whose one description still holds both halves.
		// The renderers must print what they are given rather than cut it: a
		// cut hides the defect the shape gate exists to name.
		Path:      "show bgp summary",
		Mode:      "read-only",
		ShortHelp: "Show one row per session.\nThe row carries state, ASN and uptime.",
	}}

	encoded, err := json.Marshal(entries)
	require.NoError(t, err)

	var decoded []map[string]any
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Len(t, decoded, 2)

	assert.Equal(t, "Show the BGP RIB.", decoded[0]["short-help"])
	assert.Equal(t, "The RIB answers per family.\nAdd a prefix to narrow it.", decoded[0]["description"])
	assert.NotContains(t, decoded[0], "help",
		"`help` names the SUMMARY on the plugin boundary; the long form must not take that spelling")

	assert.NotContains(t, decoded[1], "description", "an undeclared description publishes no key")

	// The table row prints the declared summary whole, with no newline cut.
	var buf bytes.Buffer
	help.PrintCommandTable(helpfmt.NewRenderWriter(&buf), entries)
	assert.Contains(t, buf.String(), "Show the BGP RIB.")
	assert.Contains(t, buf.String(), "The row carries state, ASN and uptime.",
		"the table row cut the description at its first newline")

	// The verbose page prints the summary and then the long explanation.
	buf.Reset()
	help.PrintCommandVerbose(helpfmt.NewRenderWriter(&buf), entries)
	verbose := buf.String()
	assert.Contains(t, verbose, "  Show the BGP RIB.\n")
	assert.Contains(t, verbose, "  The RIB answers per family.\n")
	assert.Contains(t, verbose, "  Add a prefix to narrow it.\n")
}

// TestCommandCatalogDerivesNeitherHelpTextFromTheOther walks the REAL tree.
// Each published key is byte-identical to the field its node declares. A
// hand-built entry proves the JSON shape. This proves the producer feeds it.
//
// It says nothing about whether a summary is short. That is the content the
// shape gate covers (AC-14), over the whole tree rather than the catalog.
func TestCommandCatalogDerivesNeitherHelpTextFromTheOther(t *testing.T) {
	tree := yangTreeForTest(t)
	require.NotNil(t, tree, "the YANG command tree is empty, so this test proves nothing")

	checked := 0
	for _, e := range collectCommandsForTest(t) {
		node := help.FindNode(tree, e.Path)
		if node == nil {
			continue
		}
		checked++
		assert.Equal(t, node.ShortHelp, e.ShortHelp,
			"command %q publishes a summary the node does not declare", e.Path)
		assert.Equal(t, node.Description, e.Description,
			"command %q publishes a long help the node does not declare", e.Path)
	}
	require.Greater(t, checked, 100, "too few YANG-backed commands were compared")
}

// VALIDATES: AC-5 at the offline catalog's own entry point. `ze help command
// --json` publishes the column order a command declares. No reader published
// one before this, so a person had to run the command to learn the order its
// rows are read in.
// PREVENTS: a catalog that names every operator a command supports and stays
// silent about the order of its columns.
func TestHelpCommandReportsTheDeclaredColumnOrder(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommandJSON(&out, nil))

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))

	byPath := make(map[string]help.CommandEntry, len(entries))
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}

	// internal/plugins/env/register.go declares this order, and it is the
	// order `| table` reads the rows against.
	const path = "show env list"
	entry, found := byPath[path]
	require.True(t, found, "the catalog names no %q", path)
	assert.Equal(t,
		[][]string{{"key", "type", "default", "current", "description"}},
		entry.ColumnOrders,
		"%q publishes no column order, and an in-tree package declares one", path)

	// The order is published for every command that declares one, never for
	// the single command this test names.
	ordered := 0
	for _, published := range entries {
		if len(published.ColumnOrders) > 0 {
			ordered++
		}
	}
	require.Greater(t, ordered, 1, "only one command publishes a column order")
}

// VALIDATES: AC-8 at the shared producer. Every column order, answer shape and
// address-field list this catalog publishes comes from
// command.DeclaredForCommand, which reads the declaration registries and then a
// plugin's registry.Registration.Commands. internal/le/cli/catalog reads the
// same function, so the two catalogs agree by derivation.
// PREVENTS: a second join in this file that reads the registries directly and
// drifts from the wiki producer, which is the drift compareWikiCatalogProducer
// was written to catch after the fact.
func TestHelpCommandDerivesEveryDeclarationFromOneReader(t *testing.T) {
	entries := collectCommandsForTest(t)
	require.NotEmpty(t, entries)

	checked := 0
	for _, entry := range entries {
		if entry.AnswerShape == "" && len(entry.ColumnOrders) == 0 && len(entry.AddressFields) == 0 {
			continue
		}
		checked++
		declared := command.DeclaredForCommand(entry.Path)
		assert.Equal(t, command.ColumnNames(declared.Columns), entry.ColumnOrders,
			"%q publishes a column order the declaration reader does not answer", entry.Path)
		assert.Equal(t, declared.AddressFields, entry.AddressFields,
			"%q publishes address fields the declaration reader does not answer", entry.Path)
		if entry.AnswerShape != "" {
			require.True(t, declared.ShapeDeclared,
				"%q publishes a shape the declaration reader calls undeclared", entry.Path)
			assert.Equal(t, declared.Shape.String(), entry.AnswerShape,
				"%q publishes a shape the declaration reader does not answer", entry.Path)
		}
	}
	require.Greater(t, checked, 10, "too few declaring commands were compared")
}

// VALIDATES: a plugin's declared argument reaches the published usage line as a
// PLACEHOLDER an operator fills in, not as a keyword an operator types.
// PREVENTS: the catalog publishing `set sysctl key value` (as it once published
// `show sysctl key key`, a path now retired onto `show sysctl keys | limit key`).
// help.PluginUsage concatenates the declared tokens verbatim, which is right,
// so a bare identifier in the declaration is a wrong invocation form on the
// website and in `show command help`.
func TestHelpCommandPublishesAPluginArgumentAsAPlaceholder(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommandJSON(&out, nil))

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))

	usage := make(map[string]string, len(entries))
	for _, entry := range entries {
		usage[entry.Path] = entry.Usage
	}

	for path, want := range map[string]string{
		"set sysctl": "set sysctl <key> <value>",
	} {
		line, found := usage[path]
		require.True(t, found, "the catalog names no %q", path)
		assert.Equal(t, want, line, "%q publishes an invocation form it does not answer to", path)
	}
}

// VALIDATES: AC-19 on `ze help command '|' json`. Each catalog row publishes one
// `pipe-operations` list, the same list `show command help` answers for that
// command (command.PipeOperationsForCommand, read by commandHelp in
// internal/plugins/meta/cmd/help.go), and none of the retired keys.
// PREVENTS: the offline catalog and the daemon's help each joining the
// registries their own way, which is how `count` came to appear twice on the
// RIB's catalog row, once as a generic and once as a command pipe.
//
// Method: the rows come from the real renderer. A row for which a compiled-in
// plugin registration declares a shape, address fields, an operation or an
// alias the registries do not hold is not compared (registriesHold): the offline
// catalog reads that registration (command.DeclaredForCommand) where a daemon
// reads the plugin's Stage 1 declaration, which this process never receives.
// Every other row must be equal, and the RIB's row is pinned on its own so an
// empty pair cannot pass.
func TestCatalogPipeOperations(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommandJSON(&out, nil))

	var raw []map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &raw))
	for _, row := range raw {
		for _, retired := range []string{"operators", "pipes", "pipe-aliases", "pipe-filters"} {
			_, present := row[retired]
			assert.False(t, present, "catalog row %v publishes the retired key %q", row["path"], retired)
		}
	}

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))
	compared := 0
	for _, entry := range entries {
		if len(entry.PipeOperations) == 0 {
			continue
		}
		if !registriesHold(entry.Path, command.DeclaredForCommand(entry.Path)) {
			continue
		}
		compared++
		assert.Equal(t, command.PipeOperationsForCommand(entry.Path), entry.PipeOperations,
			"%q: the catalog row and `show command help` answer different pipe-operations lists", entry.Path)
	}
	require.Greater(t, compared, 10, "too few catalog rows were compared with `show command help`")

	byPath := make(map[string]help.CommandEntry, len(entries))
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}
	rib, found := byPath["show bgp rib"]
	require.True(t, found, "the catalog names no show bgp rib")
	counts := 0
	for _, operation := range rib.PipeOperations {
		if operation.Name != "count" {
			continue
		}
		counts++
		assert.Equal(t, command.PipeSourceOverride, operation.Source, "show bgp rib publishes count as %q", operation.Source)
	}
	assert.Equal(t, 1, counts, "show bgp rib publishes count %d times, want once, as its override", counts)
}

// registriesHold answers whether this process's registries hold every input
// command.PipeOperations reads from the declaration the catalog resolved for
// path: the answer shape, the address fields, the operations and the aliases.
// A compiled-in plugin's own declaration (a shape, an operation, an alias)
// reaches the registries only at a daemon's Stage 1, so this process's
// `show command help` cannot answer it yet, and its row is not comparable.
func registriesHold(path string, declared command.Declared) bool {
	shape, shapeDeclared := command.ShapeForCommand(path)
	if shapeDeclared != declared.ShapeDeclared {
		return false
	}
	if shapeDeclared && shape != declared.Shape {
		return false
	}
	if !slices.Equal(command.AddressFieldsForCommand(path), declared.AddressFields) {
		return false
	}
	if !slices.Equal(names(declared.Operations), names(command.PipeFiltersForCommand(path))) {
		return false
	}
	return len(declared.Aliases) == len(command.AliasesForCommand(path))
}

// names answers the names of declared pipe operations, in order.
func names(filters []command.PipeFilter) []string {
	out := make([]string, 0, len(filters))
	for _, filter := range filters {
		out = append(out, filter.Name)
	}
	return out
}

// TestHelpCommandIncludesDeclaredFailures verifies that `ze help command '|' json`
// and `--verbose` include declared failures for visible built-in and plugin
// commands, omit `"failures"` and `failures:` when a command declares none, and
// keep plugin commands whose node carries ze:hidden absent from the operator
// listing. Each synthetic plugin command's summary and hidden flag are
// statements of its node in a -cmd fixture module, never of its declaration
// (spec cli-command-rationalization-families AC-99, AC-100).
//
// VALIDATES: AC-1, AC-2 -- live catalog JSON and verbose failure projection with hidden omission.
// PREVENTS: declared failures failing to surface in `ze help command` or hidden commands leaking in.
func TestHelpCommandIncludesDeclaredFailures(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Cleanup(command.EmptyFailuresForTest())
	snapshot := pluginregistry.Snapshot()
	t.Cleanup(func() { pluginregistry.Restore(snapshot) })

	const (
		builtinPath = "show env list"
		visiblePath = "show zz-help-failure visible"
		plainPath   = "show zz-help-failure plain"
		hiddenPath  = "request zz-help-failure secret"
	)

	command.RegisterFailures(
		[]string{builtinPath},
		command.CommandFailure{
			Message: "environment table unavailable",
			Fix:     "ze show env list",
		},
	)

	t.Cleanup(yangtest.UseModule(t, "help-failure-fixture-cmd.yang", `
module help-failure-fixture-cmd {
 namespace "urn:test:help-failure-fixture"; prefix hff;
 import ze-extensions { prefix ze; }
 container show { config false;
  container zz-help-failure { config false;
   container visible { config false; ze:help "Visible command with declared failures."; }
   container plain { config false; ze:help "Visible command without failures."; }
  }
 }
 container request { config false;
  container zz-help-failure { config false;
   container secret { config false; ze:hidden true; ze:help "Hidden command with declared failures."; }
  }
 }
}`))

	require.NoError(t, pluginregistry.Register(pluginregistry.Registration{
		Name:        "zz-help-failure-fixture",
		Description: "Fixture for help command failure declarations",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		Commands: []rpc.CommandDecl{
			{
				Name: visiblePath,
				Failures: []rpc.CommandFailureDecl{
					{
						Message: "refresh worker missing",
						Fix:     "ze show zz-help-failure plain",
					},
					{
						Message: "dispatcher stopped fatally",
						Why:     "No destination can settle while the dispatcher is down.",
						Fix:     "ze request plugin restart zz-help-failure-fixture",
					},
				},
			},
			{
				Name: plainPath,
			},
			{
				Name: hiddenPath,
				Failures: []rpc.CommandFailureDecl{
					{
						Message: "internal replay refused",
						Fix:     "ze show zz-help-failure plain",
					},
				},
			},
		},
	}))

	// JSON output carries failures for visible built-in and plugin commands,
	// omits "failures" for undeclared commands, and hides a command whose node
	// carries ze:hidden.
	var jsonOut bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommandJSON(&jsonOut, nil))

	var rawRows []map[string]any
	require.NoError(t, json.Unmarshal(jsonOut.Bytes(), &rawRows))
	rawByPath := make(map[string]map[string]any, len(rawRows))
	for _, row := range rawRows {
		if path, ok := row["path"].(string); ok {
			rawByPath[path] = row
		}
	}

	_, hiddenPresent := rawByPath[hiddenPath]
	assert.False(t, hiddenPresent, "a command whose node carries ze:hidden must stay omitted from ze help command '|' json")
	require.Len(t, command.DeclaredForCommand(hiddenPath).Failures, 1,
		"hidden command failures must remain readable via command.DeclaredForCommand")

	plainRow, found := rawByPath[plainPath]
	require.True(t, found, "visible undeclared command missing from JSON catalog")
	_, hasFailuresKey := plainRow["failures"]
	assert.False(t, hasFailuresKey, "undeclared command must omit failures key in JSON")

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(jsonOut.Bytes(), &entries))
	byPath := make(map[string]help.CommandEntry, len(entries))
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}

	builtinEntry, found := byPath[builtinPath]
	require.True(t, found, "built-in command %q missing from JSON catalog", builtinPath)
	assert.Equal(t, []command.CommandFailure{{
		Message: "environment table unavailable",
		Fix:     "ze show env list",
	}}, builtinEntry.Failures)

	visibleEntry, found := byPath[visiblePath]
	require.True(t, found, "visible plugin command %q missing from JSON catalog", visiblePath)
	assert.Equal(t, []command.CommandFailure{
		{
			Message: "refresh worker missing",
			Fix:     "ze show zz-help-failure plain",
		},
		{
			Message: "dispatcher stopped fatally",
			Why:     "No destination can settle while the dispatcher is down.",
			Fix:     "ze request plugin restart zz-help-failure-fixture",
		},
	}, visibleEntry.Failures)

	// Verify why is omitted in JSON when empty.
	visibleRawFailures, ok := rawByPath[visiblePath]["failures"].([]any)
	require.True(t, ok)
	require.Len(t, visibleRawFailures, 2)
	firstFailure, ok := visibleRawFailures[0].(map[string]any)
	require.True(t, ok)
	_, hasWhy := firstFailure["why"]
	assert.False(t, hasWhy, "empty why must be omitted from JSON")

	// Verbose output renders failures: block for declared commands, omits it
	// for undeclared commands, and continues hiding a command whose node
	// carries ze:hidden.
	var verboseOut bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommand(&verboseOut, []string{"zz-help-failure", "--verbose"}))
	verbose := verboseOut.String()
	assert.NotContains(t, verbose, hiddenPath)

	plainBlock, visibleBlock, splitOK := strings.Cut(verbose, visiblePath+"\n")
	require.True(t, splitOK, "verbose output missing %q:\n%s", visiblePath, verbose)
	assert.NotContains(t, plainBlock, "failures:", "undeclared command must omit failures: in verbose output")
	for _, want := range []string{
		"  failures:\n",
		"    refresh worker missing\n",
		"      fix: ze show zz-help-failure plain\n",
		"    dispatcher stopped fatally\n",
		"      No destination can settle while the dispatcher is down.\n",
		"      fix: ze request plugin restart zz-help-failure-fixture\n",
	} {
		assert.Contains(t, visibleBlock, want)
	}
}
