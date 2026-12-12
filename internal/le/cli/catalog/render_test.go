package clicatalog

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestRenderGoldenCatalogs(t *testing.T) {
	tests := []struct {
		name    string
		entries []Entry
		golden  string
	}{
		{name: "empty", golden: "empty.md"},
		{
			name: "multiple commands are escaped and sorted",
			entries: []Entry{
				{
					Path:          "show zeta",
					ShortHelp:     "Zeta | first",
					Description:   "Zeta details\nZeta second line",
					Mode:          "read-only",
					WireMethod:    "show_zeta",
					AnswerShape:   "tab",
					AddressFields: []string{"address"},
					Backend:       []string{"rib"},
					TaskSupport:   "stream",
					Args: []Argument{
						{
							Name: "family", Type: "enum", Values: []string{"blue", "red"}, Mandatory: true,
							ShortHelp: "The color to show", Description: "Rows of the other color\nare left out.",
						},
					},
					PipeOperations: []command.PipeOperationEntry{
						{Name: "json", Source: command.PipeSourceGeneric, Available: "always"},
						{Name: "match", Source: command.PipeSourceGeneric, Available: "with-rows"},
						{Name: "log", Source: command.PipeSourceGeneric, Available: "when-streaming"},
						{Name: "save", Source: command.PipeSourceGeneric, Available: "always", LocalOnly: true},
						{Name: "detail", Source: command.PipeSourceCommand, Argument: "text", Available: "always", Description: "show detail"},
						{Name: "quick", Source: command.PipeSourceAlias, Argument: "none", Available: "always", Description: "short view", Expansion: "match up | count"},
					},
					Subcommands: []string{"brief", "detail"},
				},
				{Path: "clear beta", ShortHelp: "Clear | beta", Mode: "offline"},
				{Path: "show alpha", ShortHelp: "Alpha", Mode: "daemon", WireMethod: "show_alpha"},
			},
			golden: "multi.md",
		},
		{
			name: "literal verb labels and anchors",
			entries: []Entry{
				{Path: "`show` route", Mode: "read-only", ShortHelp: "Backtick"},
				{Path: "contents route", Mode: "read-only", ShortHelp: "Reserved"},
				{Path: "show! route", Mode: "read-only", ShortHelp: "Punctuation"},
				{Path: "show? route", Mode: "read-only", ShortHelp: "Collision"},
				{Path: "表示 route", Mode: "read-only", ShortHelp: "Unicode"},
			},
			golden: "literal-verbs.md",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join("testdata", test.golden))
			if err != nil {
				t.Fatalf("read golden fixture: %v", err)
			}
			got, err := Render(test.entries)
			if err != nil {
				t.Fatalf("render catalog: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("rendered Markdown differs from %s\nwant:\n%s\ngot:\n%s", test.golden, want, got)
			}
		})
	}
}

func TestRenderRejectsUnknownOperatorAvailability(t *testing.T) {
	_, err := Render([]Entry{{
		Path: "show bad", Mode: "daemon",
		PipeOperations: []command.PipeOperationEntry{{Name: "mystery", Source: command.PipeSourceGeneric, Available: "sometimes"}},
	}})
	if err == nil || err.Error() != "unknown operator availability for mystery" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRenderLiteralProseAndDynamicCodeSpans(t *testing.T) {
	rendered, err := Render([]Entry{{
		Path:          "show `tick`",
		Mode:          "read-only",
		ShortHelp:     "*summary* | literal",
		Description:   "_detail_\n**second**",
		WireMethod:    "`wire`",
		AnswerShape:   "`shape`",
		AddressFields: []string{"`address`"},
		PipeOperations: []command.PipeOperationEntry{{
			Source:      command.PipeSourceAlias,
			Available:   command.PipeAvailableAlways,
			Name:        "`quick`",
			Description: "**literal**",
			Expansion:   "match `` value",
		}},
	}})
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}
	content := string(rendered)
	for _, want := range []string{
		"| `` show `tick` `` | read-only | \\*summary\\* \\| literal |",
		"### `` show `tick` ``",
		"\\_detail\\_\n\\*\\*second\\*\\*",
		"Mode: read-only | Wire: `` `wire` ``",
		"Answer shape: `` `shape` ``",
		"Address fields: `` `address` ``",
		"- `` `quick` `` -- \\*\\*literal\\*\\* (```match `` value```)",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("rendered catalog omitted %q:\n%s", want, content)
		}
	}
}

func TestRenderZeroSupportCommandsHaveCanonicalPipeVerdict(t *testing.T) {
	rendered, err := Render([]Entry{
		{
			Path:      "clear minimal",
			Mode:      "offline",
			ShortHelp: "Minimal offline command",
		},
		{
			Path:       "show wire-backed",
			Mode:       "daemon",
			ShortHelp:  "Wire-backed command",
			WireMethod: "show_wire_backed",
		},
	})
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}
	content := string(rendered)
	if count := strings.Count(content, "**Pipes:** not available"); count != 2 {
		t.Fatalf("canonical no-support verdict count = %d, want 2:\n%s", count, content)
	}
	if count := strings.Count(content, "This command runs offline."); count != 1 {
		t.Fatalf("offline explanation count = %d, want 1:\n%s", count, content)
	}
	_, wireDetail, found := strings.Cut(content, "### `show wire-backed`")
	if !found {
		t.Fatalf("wire-backed command has no detail:\n%s", content)
	}
	if strings.Contains(wireDetail, "offline") {
		t.Fatalf("wire-backed command was described as offline:\n%s", wireDetail)
	}
}

func TestRenderCurrentCatalogAnswersPipeSupportForEveryCommand(t *testing.T) {
	entries := collectForTest(t)
	rendered, err := Render(entries)
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}
	zeroSupport := 0
	for _, entry := range entries {
		if len(entry.PipeOperations) == 0 {
			zeroSupport++
		}
	}
	content := string(rendered)
	if details := strings.Count(content, "\n### "); details != len(entries) {
		t.Fatalf("command detail count = %d, want %d", details, len(entries))
	}
	if verdicts := strings.Count(
		content, "\n**Pipes:** not available\n",
	); verdicts != zeroSupport {
		t.Fatalf("no-support verdict count = %d, want %d", verdicts, zeroSupport)
	}
}

func TestRenderAliasOnlyEntryIncludesDetail(t *testing.T) {
	rendered, err := Render([]Entry{{
		Path:      "show alias",
		Mode:      "read-only",
		ShortHelp: "Alias command",
		PipeOperations: []command.PipeOperationEntry{{
			Source:      command.PipeSourceAlias,
			Available:   command.PipeAvailableAlways,
			Name:        "brief",
			Description: "Show a summary",
			Expansion:   "select address",
		}},
	}})
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}
	content := string(rendered)
	for _, want := range []string{
		"### `show alias`",
		"Named chains:\n- `brief` -- Show a summary (`select address`)",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("alias-only catalog omitted %q:\n%s", want, content)
		}
	}
}

func TestRenderLiteralVerbLabelsAndHeadingAnchors(t *testing.T) {
	rendered, err := Render([]Entry{
		{Path: "!!! route", Mode: "read-only", ShortHelp: "Empty ASCII anchor"},
		{Path: "`show` route", Mode: "read-only", ShortHelp: "Backtick"},
		{Path: "contents route", Mode: "read-only", ShortHelp: "Reserved"},
		{Path: "show! route", Mode: "read-only", ShortHelp: "Punctuation"},
		{Path: "show? route", Mode: "read-only", ShortHelp: "Collision"},
		{Path: "show-1 route", Mode: "read-only", ShortHelp: "Slug collision"},
		{Path: "表示 route", Mode: "read-only", ShortHelp: "Unicode"},
		{Path: "u--212121 route", Mode: "read-only", ShortHelp: "Reserved collision"},
		{Path: "！！！ route", Mode: "read-only", ShortHelp: "Empty Unicode anchor"},
	})
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}
	content := string(rendered)
	for _, want := range []string{
		"- [!!!](#u--212121) (1)",
		"- [\\`show\\`](#show) (1)",
		"- [contents](#contents-1) (1)",
		"- [show!](#show-1) (1)",
		"- [show?](#show-2) (1)",
		"- [show-1](#show-1-1) (1)",
		"## show-1",
		"- [表示](#表示) (1)",
		"- [u--212121](#u--212121-1) (1)",
		"- [！！！](#u--efbc81efbc81efbc81) (1)",
		"## \\`show\\`",
		"## contents",
		"## show!",
		"## show?",
		"## 表示",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("literal-verb catalog omitted %q:\n%s", want, content)
		}
	}
}

// VALIDATES: a carriage return in either declared half is normalized, and the
// caller's own entries are left as they were.
//
// A summary is one line by declaration, so the line break this normalizes is
// the long form's. A summary that still carries one is joined with a space,
// because a Markdown table cell cannot hold a line break.
func TestRenderNormalizesDescriptionLineBreaks(t *testing.T) {
	entries := []Entry{
		{Path: "show crlf", Mode: "read-only", ShortHelp: "one line", Description: "first\r\nsecond"},
		{Path: "clear cr", Mode: "offline", ShortHelp: "one line", Description: "first\rsecond"},
		{Path: "set mixed", Mode: "offline", ShortHelp: "first\r\nsecond", Description: "third\nfourth"},
	}
	rendered, err := Render(entries)
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}
	content := string(rendered)
	for _, want := range []string{
		"| `show crlf` | read-only | one line |",
		"### `show crlf`\n\nfirst\nsecond\n\nMode: read-only",
		"| `clear cr` | offline | one line |",
		"### `clear cr`\n\nfirst\nsecond\n\nMode: offline",
		"| `set mixed` | offline | first second |",
		"### `set mixed`\n\nthird\nfourth\n\nMode: offline",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("normalized catalog omitted %q:\n%s", want, content)
		}
	}
	if strings.ContainsRune(content, '\r') {
		t.Fatalf("normalized catalog retained carriage returns:\n%q", content)
	}
	if entries[0].Description != "first\r\nsecond" {
		t.Fatalf("Render() mutated caller-owned entries: %q", entries[0].Description)
	}
}

// VALIDATES: the summary column takes the declared summary verbatim and the
// detail block takes the declared long form (AC-10).
//
// The method is to declare two halves that share no substring, then look for
// each half where its own surface renders it and refuse it on the other. A
// renderer that cut one authored string in two would put the same words in
// both places, so the two negative assertions are what discriminate.
func TestWikiCatalogRendersDeclaredSummary(t *testing.T) {
	entries := []Entry{
		{
			Path:        "show declared",
			Mode:        "read-only",
			ShortHelp:   "Show what the node declares as its summary.",
			Description: "The explanation runs over two lines.\nIt reaches the detail block alone.",
		},
		{
			Path:      "show terse",
			Mode:      "read-only",
			ShortHelp: "Show a node that declares no long form.",
		},
	}
	rendered, err := Render(entries)
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}
	content := string(rendered)

	for _, want := range []string{
		"| `show declared` | read-only | Show what the node declares as its summary. |",
		"### `show declared`\n\nThe explanation runs over two lines.\n" +
			"It reaches the detail block alone.\n\nMode: read-only",
		"| `show terse` | read-only | Show a node that declares no long form. |",
		"### `show terse`\n\nMode: read-only",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("the catalog omits %q:\n%s", want, content)
		}
	}

	summaryRow, _, found := strings.Cut(content, "### `show declared`")
	if !found {
		t.Fatalf("the catalog has no detail block for show declared:\n%s", content)
	}
	if strings.Contains(summaryRow, "detail block alone") {
		t.Error("the summary table carries the long form, which belongs to the detail block alone")
	}
	detail, _, _ := strings.Cut(content, "### `show terse`")
	_, detail, _ = strings.Cut(detail, "### `show declared`")
	if strings.Contains(detail, "declares as its summary") {
		t.Error("the detail block repeats the summary, which the table row already carries")
	}
}

// TestRenderIncludesDeclaredFailuresAndHiddenSection verifies that Render emits
// a **Failures:** Markdown table for visible commands declaring failures, omits
// it for undeclared commands, appends "## Hidden commands" only when hidden
// commands declare failures without affecting verb tables or the operator
// command total, and that CollectHiddenFailures collects only hidden commands
// with declared failures across plugin and schema-hidden sources.
//
// VALIDATES: AC-1, AC-2 -- visible failure tables and Choice C-1(a) hidden section.
// PREVENTS: missing/unescaped failure tables, empty hidden headings, or hidden
// commands inflating operator verb tables or command counts.
func TestRenderIncludesDeclaredFailuresAndHiddenSection(t *testing.T) {
	entries := []Entry{
		{
			Path:      "clear demo rib out-excluding-owner",
			Mode:      "daemon",
			ShortHelp: "Resend Adj-RIB-Out excluding one owner.",
			Failures: []command.CommandFailure{
				{
					Message: "worker missing | retry",
					Fix:     "ze show bgp rib | count",
				},
				{
					Message: "dispatcher stopped fatally",
					Why:     "The *dispatcher* stopped deciding output.",
					Fix:     "ze request plugin restart bgp-rib",
				},
			},
		},
		{
			Path:      "show demo clean",
			Mode:      "read-only",
			ShortHelp: "Show clean status.",
		},
	}

	// Without hidden failures (and with an empty-failure hidden entry ignored),
	// no "## Hidden commands" section is emitted.
	noHiddenBytes, err := Render(entries, HiddenFailureEntry{
		Path:  "request demo empty-hidden",
		Owner: "demo-plugin",
	})
	if err != nil {
		t.Fatalf("Render without hidden failures: %v", err)
	}
	noHidden := string(noHiddenBytes)
	if strings.Contains(noHidden, "## Hidden commands") {
		t.Fatalf("Render emitted Hidden commands section with no hidden failures:\n%s", noHidden)
	}
	if !strings.Contains(noHidden, "*2 commands total.*") {
		t.Fatalf("operator command total missing or wrong:\n%s", noHidden)
	}

	// Visible command with failures carries **Failures:** table with escaped cells.
	clearSection, showSection, splitOK := strings.Cut(noHidden, "### `show demo clean`")
	if !splitOK {
		t.Fatalf("missing detail section for show demo clean:\n%s", noHidden)
	}
	for _, want := range []string{
		"**Failures:**\n\n| Error | Why | Fix |\n|-------|-----|-----|",
		`| worker missing \| retry |  | ` + "`" + `ze show bgp rib \| count` + "`" + ` |`,
		`| dispatcher stopped fatally | The \*dispatcher\* stopped deciding output. | ` + "`ze request plugin restart bgp-rib`" + ` |`,
	} {
		if !strings.Contains(clearSection, want) {
			t.Errorf("visible command detail missing %q:\n%s", want, clearSection)
		}
	}
	if strings.Contains(showSection, "**Failures:**") {
		t.Errorf("undeclared command must omit Failures table:\n%s", showSection)
	}

	// With hidden failures passed unsorted, Render appends "## Hidden commands"
	// sorted by path while leaving verb summary tables and total untouched.
	hiddenInput := []HiddenFailureEntry{
		{
			Path:  "request demo z-hidden",
			Owner: "builtin",
			Failures: []command.CommandFailure{{
				Message: "schema-hidden worker unavailable",
				Fix:     "ze show demo clean",
			}},
		},
		{
			Path:      "request demo a-hidden",
			Owner:     "bgp-rib",
			ShortHelp: "Refresh selected routes.",
			Failures: []command.CommandFailure{{
				Message: "selected output dispatcher failed fatally",
				Why:     "No refresh can settle.",
				Fix:     "ze request plugin restart bgp-rib",
			}},
		},
	}
	withHiddenBytes, err := Render(entries, hiddenInput...)
	if err != nil {
		t.Fatalf("Render with hidden failures: %v", err)
	}
	withHidden := string(withHiddenBytes)

	// Caller's slice order must not be mutated.
	if hiddenInput[0].Path != "request demo z-hidden" {
		t.Errorf("Render mutated caller-owned hidden slice: %+v", hiddenInput)
	}

	operatorPart, hiddenPart, hasHiddenSection := strings.Cut(withHidden, "\n## Hidden commands\n")
	if !hasHiddenSection {
		t.Fatalf("Render omitted Hidden commands section:\n%s", withHidden)
	}
	if !strings.Contains(operatorPart, "*2 commands total.*") {
		t.Errorf("operator total changed when hidden failures were added:\n%s", operatorPart)
	}
	if strings.Contains(operatorPart, "request demo a-hidden") || strings.Contains(operatorPart, "request demo z-hidden") {
		t.Errorf("hidden commands leaked into operator verb tables or contents:\n%s", operatorPart)
	}
	if strings.Contains(operatorPart, "- [request]") {
		t.Errorf("hidden command verb leaked into Contents:\n%s", operatorPart)
	}

	idxA := strings.Index(hiddenPart, "### `request demo a-hidden`")
	idxZ := strings.Index(hiddenPart, "### `request demo z-hidden`")
	if idxA < 0 || idxZ < 0 || idxA >= idxZ {
		t.Fatalf("hidden commands not rendered sorted by path (idxA=%d idxZ=%d):\n%s", idxA, idxZ, hiddenPart)
	}
	for _, want := range []string{
		"### `request demo a-hidden`\n\nRefresh selected routes.\n\nOwner: `bgp-rib`\n\n**Failures:**",
		`| selected output dispatcher failed fatally | No refresh can settle. | ` + "`ze request plugin restart bgp-rib`" + ` |`,
		"### `request demo z-hidden`\n\nOwner: `builtin`\n\n**Failures:**",
		`| schema-hidden worker unavailable |  | ` + "`ze show demo clean`" + ` |`,
	} {
		if !strings.Contains(hiddenPart, want) {
			t.Errorf("Hidden commands section missing %q:\n%s", want, hiddenPart)
		}
	}

	// End-to-end Collect + CollectHiddenFailures over live registries and schema.
	t.Run("CollectHiddenFailures", func(t *testing.T) {
		t.Cleanup(command.EmptyFailuresForTest())
		snapshot := pluginregistry.Snapshot()
		t.Cleanup(func() { pluginregistry.Restore(snapshot) })
		t.Cleanup(yangtest.UseModule(t, "catalog-hidden-failures-cmd.yang", `
module catalog-hidden-failures-cmd {
 namespace "urn:test:catalog-hidden-failures"; prefix chf;
 import ze-extensions { prefix ze; }
 container request { config false;
  container zz-cat-hidden { config false; ze:hidden true;
   container with-failure { config false; ze:command "fixture:hidden-with-failure";
    ze:help "Hidden schema command with failure.";
   }
   container no-failure { config false; ze:command "fixture:hidden-no-failure";
    ze:help "Hidden schema command without failure.";
   }
   container plugin-declared { config false;
    ze:help "Hidden plugin command with failure.";
   }
   container plugin-silent { config false;
    ze:help "Hidden plugin command without failure.";
   }
  }
 }
}`))

		command.RegisterFailures(
			[]string{"request zz-cat-hidden with-failure"},
			command.CommandFailure{
				Message: "hidden built-in refused",
				Fix:     "ze show env list",
			},
		)

		if err := pluginregistry.Register(pluginregistry.Registration{
			Name:        "zz-cat-hidden-fixture",
			Description: "Hidden failures collection fixture",
			RunEngine:   func(net.Conn) int { return 0 },
			CLIHandler:  func([]string) int { return 0 },
			Commands: []rpc.CommandDecl{
				// The two plugin commands below state no summary and no
				// hidden flag: their nodes, under the ze:hidden grouping of
				// the module above, carry both (spec
				// cli-command-rationalization-families AC-99, AC-100).
				{
					Name: "request zz-cat-hidden plugin-declared",
					Failures: []rpc.CommandFailureDecl{{
						Message: "plugin hidden worker failed",
						Fix:     "ze request plugin restart zz-cat-hidden-fixture",
					}},
				},
				{
					Name: "request zz-cat-hidden plugin-silent",
				},
				{
					Name:      "show zz-cat-visible with-failure",
					ShortHelp: "Visible plugin command with failure.",
					Failures: []rpc.CommandFailureDecl{{
						Message: "visible plugin error",
						Fix:     "ze show zz-cat-visible with-failure",
					}},
				},
			},
		}); err != nil {
			t.Fatalf("register fixture plugin: %v", err)
		}

		collectedVisible, err := Collect()
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		visibleByPath := make(map[string]Entry, len(collectedVisible))
		for _, entry := range collectedVisible {
			visibleByPath[entry.Path] = entry
		}
		visibleEntry, found := visibleByPath["show zz-cat-visible with-failure"]
		if !found {
			t.Fatal("visible plugin command missing from Collect()")
		}
		if len(visibleEntry.Failures) != 1 || visibleEntry.Failures[0].Message != "visible plugin error" {
			t.Errorf("visible plugin command failures = %+v", visibleEntry.Failures)
		}
		for _, hiddenPath := range []string{
			"request zz-cat-hidden with-failure",
			"request zz-cat-hidden no-failure",
			"request zz-cat-hidden plugin-declared",
			"request zz-cat-hidden plugin-silent",
		} {
			if _, leaked := visibleByPath[hiddenPath]; leaked {
				t.Errorf("hidden command %q leaked into Collect()", hiddenPath)
			}
		}

		collectedHidden, err := CollectHiddenFailures()
		if err != nil {
			t.Fatalf("CollectHiddenFailures: %v", err)
		}
		hiddenByPath := make(map[string]HiddenFailureEntry, len(collectedHidden))
		for _, entry := range collectedHidden {
			hiddenByPath[entry.Path] = entry
		}

		pluginHidden, found := hiddenByPath["request zz-cat-hidden plugin-declared"]
		if !found {
			t.Fatalf("hidden plugin command with failure missing from CollectHiddenFailures(): %+v", collectedHidden)
		}
		if pluginHidden.Owner != "zz-cat-hidden-fixture" || pluginHidden.ShortHelp != "Hidden plugin command with failure." || len(pluginHidden.Failures) != 1 {
			t.Errorf("unexpected hidden plugin entry: %+v", pluginHidden)
		}

		builtinHidden, found := hiddenByPath["request zz-cat-hidden with-failure"]
		if !found {
			t.Fatalf("schema-hidden built-in command with failure missing from CollectHiddenFailures(): %+v", collectedHidden)
		}
		if builtinHidden.Owner != "builtin" || builtinHidden.ShortHelp != "Hidden schema command with failure." || len(builtinHidden.Failures) != 1 {
			t.Errorf("unexpected hidden built-in entry: %+v", builtinHidden)
		}

		for _, excluded := range []string{
			"request zz-cat-hidden no-failure",
			"request zz-cat-hidden plugin-silent",
			"show zz-cat-visible with-failure",
		} {
			if _, present := hiddenByPath[excluded]; present {
				t.Errorf("command %q must not appear in CollectHiddenFailures()", excluded)
			}
		}
	})
}
