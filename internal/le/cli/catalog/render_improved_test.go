// Design: docs/architecture/api/commands.md -- upgraded wiki command catalog rendering
// Related: render.go -- Markdown catalog renderer under test

package clicatalog

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-1, AC-2 -- clicatalog.Render
// emits one shared top-level Pipe operators Reference table, renders Usage,
// Column orders, and canonical Examples for commands that declare them, and
// leaves ordinary prose punctuation unescaped while escaping Markdown syntax.
// PREVENTS: dropping Usage and ColumnOrders from generated documentation,
// repeating multi-line global-pipe boilerplate on every command, and
// backslash-escaping ordinary prose periods and hyphens.
func TestRenderImprovedCatalogIncludesPipeReferenceUsageColumnsAndExamples(t *testing.T) {
	entry := Entry{
		Path:          "show demo",
		ShortHelp:     "Show demo status (v1/v2).",
		Description:   "Shows demo rows without escaping periods, commas, or hyphens.",
		Mode:          "read-only",
		WireMethod:    "ze-demo:show",
		AnswerShape:   "tab",
		Usage:         "show demo",
		ColumnOrders:  [][]string{{"name", "state", "count"}, {"peer", "prefix"}},
		AddressFields: []string{"address"},
		PipeOperations: []command.PipeOperationEntry{
			{Name: "json", Source: command.PipeSourceGeneric, Available: command.PipeAvailableAlways},
			{Name: "match", Source: command.PipeSourceGeneric, Available: command.PipeAvailableWithRows},
			{Name: "log", Source: command.PipeSourceGeneric, Available: command.PipeAvailableWhenStreaming},
			{Name: "save", Source: command.PipeSourceGeneric, Available: command.PipeAvailableAlways, LocalOnly: true},
			{Name: "limit", Source: command.PipeSourceCommand, Argument: command.ArgText.String(), Keys: []string{"name"}, Available: command.PipeAvailableAlways, Description: "Filter by name"},
			{Name: "summary", Source: command.PipeSourceAlias, Argument: command.ArgNone.String(), Available: command.PipeAvailableAlways, Description: "Compact overview", Expansion: "display name state"},
		},
		Examples: []command.CommandExample{
			{
				Command: "show demo | summary",
				Summary: "Show a compact demo summary.",
			},
		},
	}

	rendered, err := Render([]Entry{entry})
	if err != nil {
		t.Fatalf("Render() error: %v", err)
	}
	content := string(rendered)

	for _, want := range []string{
		"## Pipe operators",
		"| Operator | Class | Surface | Argument | Repeated | Description |",
		"Usage: `show demo`",
		"Column orders: `name`, `state`, `count`; `peer`, `prefix`",
		"**Pipes:** always: `json`, `save`; with-rows: `match`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))",
		"Named chains:\n- `summary` -- Compact overview (`display name state`)",
		"Command-specific:\n- `limit` `name` `<value>` -- Filter by name",
		"**Examples:**\n- `show demo | summary` -- Show a compact demo summary.",
		"Show demo status (v1/v2).",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("rendered catalog missing %q\nrendered:\n%s", want, content)
		}
	}
	for _, op := range command.PipeOperatorCatalog() {
		rowMarker := "| `" + op.Name + "` | " + op.Class.String() + " |"
		if !strings.Contains(content, rowMarker) {
			t.Errorf("Pipe operators reference table missing operator %q (%q)", op.Name, rowMarker)
		}
	}
	for _, forbidden := range []string{
		`Show demo status \(v1\/v2\)\.`,
		"When the answer has rows:",
		"this command has not declared its answer shape",
		"daemon-expanded SSH and web chains refuse these operators",
	} {
		if strings.Contains(content, forbidden) {
			t.Errorf("rendered catalog retained retired text %q:\n%s", forbidden, content)
		}
	}
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-2, R-1 -- markdownLiteralProse
// leaves ordinary prose punctuation unescaped while escaping Markdown syntax
// triggers and leading block markers in both paragraphs and table cells.
// PREVENTS: backslash-cluttered prose or unescaped Markdown/table syntax
// corrupting rendered catalog output.
func TestRenderTargetedProseEscaping(t *testing.T) {
	t.Run("ordinary prose punctuation stays unescaped", func(t *testing.T) {
		const prose = `Status: ok, ready; check (v1/v2) - "yes" or 'no'! Done? 1.2.3.4`
		if got := markdownLiteralProse(prose); got != prose {
			t.Errorf("markdownLiteralProse(%q) = %q, want unchanged", prose, got)
		}
	})

	t.Run("inline markdown syntax and table pipe stay escaped", func(t *testing.T) {
		const raw = `a \ b ` + "`" + `c` + "`" + ` *d* _e_ [f](g) <h> ~i~ j | k`
		const want = `a \\ b \` + "`" + `c\` + "`" + ` \*d\* \_e\_ \[f\](g) \<h\> \~i\~ j \| k`
		if got := markdownLiteralProse(raw); got != want {
			t.Errorf("markdownLiteralProse(%q) = %q, want %q", raw, got, want)
		}
	})

	t.Run("leading block markers are escaped without escaping mid-line punctuation", func(t *testing.T) {
		cases := []struct {
			name string
			in   string
			want string
		}{
			{name: "atx heading", in: "# Heading", want: `\# Heading`},
			{name: "indented atx heading", in: "  ## Sub", want: `  \## Sub`},
			{name: "blockquote", in: "> Quoted", want: `\> Quoted`},
			{name: "dash list", in: "- Item one", want: `\- Item one`},
			{name: "plus list", in: "+ Item two", want: `\+ Item two`},
			{name: "thematic break", in: "---", want: `\---`},
			{name: "setext underline", in: "===", want: `\===`},
			{name: "ordered dot list", in: "1. First step", want: `1\. First step`},
			{name: "ordered paren list", in: "2) Second step", want: `2\) Second step`},
			{name: "hyphenated word stays unescaped", in: "read-only mode", want: "read-only mode"},
			{name: "version dot stays unescaped", in: "1.2.3 release", want: "1.2.3 release"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := markdownLiteralProse(tc.in); got != tc.want {
					t.Errorf("markdownLiteralProse(%q) = %q, want %q", tc.in, got, tc.want)
				}
			})
		}
	})

	t.Run("rendered paragraphs and table cells apply targeted escaping", func(t *testing.T) {
		entry := Entry{
			Path:        "show escape-test",
			Mode:        "read-only",
			ShortHelp:   "Check (a/b): *bold* | pipe.",
			Description: "# Heading\n- Bullet\n1. Step\nPlain: v1.0, read-only (ok).",
			Args: []Argument{{
				Name:        "target",
				Type:        "string",
				ShortHelp:   "Host/IP (v4/v6): _key_ | alt.",
				Description: "Uses [a](b) and <tag>.",
			}},
			Examples: []command.CommandExample{{
				Command: "show escape-test | json",
				Summary: "Print *json* (v1/v2) without escaping periods.",
			}},
		}
		rendered, err := Render([]Entry{entry})
		if err != nil {
			t.Fatalf("Render() error: %v", err)
		}
		content := string(rendered)
		for _, want := range []string{
			`| ` + "`show escape-test`" + ` | read-only | Check (a/b): \*bold\* \| pipe. |`,
			"\n\\# Heading\n\\- Bullet\n1\\. Step\nPlain: v1.0, read-only (ok).\n",
			`| Host/IP (v4/v6): \_key\_ \| alt. | Uses \[a\](b) and \<tag\>. |`,
			"- `show escape-test | json` -- Print \\*json\\* (v1/v2) without escaping periods.",
		} {
			if !strings.Contains(content, want) {
				t.Errorf("rendered catalog missing %q\nrendered:\n%s", want, content)
			}
		}
	})
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3 -- Collect() populates
// declared canonical examples for both daemon and local commands via
// command.ReadDeclarations().
// PREVENTS: clicatalog.Collect dropping Examples and diverging from
// ze help command --json.
func TestCollectPopulatesDeclaredExamples(t *testing.T) {
	entries := collectForTest(t)
	found := make(map[string][]command.CommandExample)
	for _, entry := range entries {
		if len(entry.Examples) > 0 {
			found[entry.Path] = entry.Examples
		}
	}
	for _, path := range []string{"system command help", "help command"} {
		if len(found[path]) == 0 {
			t.Errorf("Collect() omitted declared canonical examples for %q", path)
		}
	}
}
