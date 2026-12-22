// Design: docs/architecture/api/commands.md -- upgraded wiki catalog and examples surface checks
// Overview: command_surfaces.go -- published command-surface drift validator
// Related: command_examples.go -- upgraded wiki and examples contract helpers

package docyangcontract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	clicatalog "github.com/ze-software/ze/internal/le/cli/catalog"
)

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-1, AC-2, AC-3, AC-9 --
// doc/yangcontract strictly decodes canonical examples, checks wiki catalog
// producer parity for examples, validates the upgraded wiki Markdown layout
// (top-level Pipe operators table, Usage, Column orders, compact per-command
// Pipes summary, Examples, targeted prose escaping), and rejects mutations on
// every wiki, website, and llms.txt surface.
// PREVENTS: wiki/website catalog upgrades silently losing coverage or examples
// drifting across surfaces.
func TestValidateGeneratedWikiCommandSurfaceUpgradedFormat(t *testing.T) {
	const catalogFixture = `[
  {
    "path": "show demo",
    "short-help": "Show demo status (v1/v2).",
    "description": "Shows demo rows without escaping periods, commas, or hyphens.",
    "mode": "read-only",
    "wire-method": "ze-demo:show",
    "usage": "show demo",
    "answer-shape": "tab",
    "address-fields": ["address"],
    "column-orders": [["name", "state"], ["peer", "prefix"]],
    "pipe-operations": [
      {"name": "json", "source": "generic", "argument": "optional", "class": "global", "available": "always", "description": "JSON output"},
      {"name": "save", "source": "generic", "argument": "path", "class": "global", "available": "always", "local-only": true, "description": "Write the answer to a file"},
      {"name": "match", "source": "generic", "argument": "text", "class": "data", "available": "with-rows", "overridable": true, "description": "Keep the rows holding this text"},
      {"name": "log", "source": "generic", "argument": "none", "class": "stream", "available": "when-streaming", "description": "Append each update"},
      {"name": "limit", "source": "command", "argument": "text", "keys": ["name"], "available": "always", "description": "Filter by name"},
      {"name": "brief", "source": "alias", "argument": "none", "available": "always", "description": "Compact view", "expansion": "select name state"}
    ],
    "examples": [
      {"command": "show demo | brief", "summary": "Show a compact demo overview (v1/v2)."},
      {"command": "show demo | json", "summary": "Print demo rows as JSON."}
    ]
  },
  {
    "path": "show plain",
    "short-help": "Show plain status.",
    "mode": "offline"
  }
]`

	const fixtureSource = "upgraded-fixture"

	t.Run("strict JSON decode validates examples", func(t *testing.T) {
		commands, err := parseCommandCatalog(fixtureSource, []byte(catalogFixture))
		if err != nil {
			t.Fatalf("parseCommandCatalog() unexpected error: %v", err)
		}
		if len(commands) != 2 || len(commands[0].Examples) != 2 || len(commands[1].Examples) != 0 {
			t.Fatalf("unexpected decoded examples: %+v", commands)
		}

		for _, tc := range []struct {
			name string
			raw  string
		}{
			{
				name: "unknown field in example entry",
				raw:  `[{"path":"show x","mode":"offline","examples":[{"command":"show x","summary":"ok","extra":"nope"}]}]`,
			},
			{
				name: "missing summary",
				raw:  `[{"path":"show x","mode":"offline","examples":[{"command":"show x"}]}]`,
			},
			{
				name: "leading ze prefix",
				raw:  `[{"path":"show x","mode":"offline","examples":[{"command":"ze show x","summary":"bad"}]}]`,
			},
			{
				name: "mismatched command prefix",
				raw:  `[{"path":"show x","mode":"offline","examples":[{"command":"show y","summary":"wrong path"}]}]`,
			},
			{
				name: "duplicate example",
				raw:  `[{"path":"show x","mode":"offline","examples":[{"command":"show x","summary":"one"},{"command":"show x","summary":"two"}]}]`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := parseCommandCatalog(fixtureSource, []byte(tc.raw)); err == nil {
					t.Fatalf("parseCommandCatalog() accepted %s", tc.name)
				}
			})
		}
	})

	t.Run("wiki catalog producer parity catches example drift", func(t *testing.T) {
		live, err := parseCommandCatalog(fixtureSource, []byte(catalogFixture))
		if err != nil {
			t.Fatalf("parseCommandCatalog() error: %v", err)
		}
		var entries []clicatalog.Entry
		if err := json.Unmarshal([]byte(catalogFixture), &entries); err != nil {
			t.Fatalf("unmarshal clicatalog entries: %v", err)
		}
		if issues := compareWikiCatalogProducer(live, entries); len(issues) != 0 {
			t.Fatalf("matching examples failed wiki parity: %+v", issues)
		}

		mutated := slices.Clone(entries)
		mutated[0].Examples = nil
		issues := compareWikiCatalogProducer(live, mutated)
		if len(issues) != 1 || issues[0].Message != "the shipping wiki catalog producer and the live command catalog disagree" {
			t.Fatalf("dropped examples escaped wiki parity check: %+v", issues)
		}
	})

	t.Run("wiki validation checks upgraded format and rejects mutations", func(t *testing.T) {
		live, err := parseCommandCatalog(fixtureSource, []byte(catalogFixture))
		if err != nil {
			t.Fatalf("parseCommandCatalog() error: %v", err)
		}
		rendered, err := renderExpectedWikiCommandSurface("", "", []byte(catalogFixture))
		if err != nil {
			t.Fatalf("renderExpectedWikiCommandSurface() error: %v", err)
		}
		if issues := validateGeneratedWikiCommandSurface(rendered, live); len(issues) != 0 {
			t.Fatalf("upgraded wiki failed validation: %+v\n%s", issues, rendered)
		}
		content := string(rendered)

		for _, tc := range []struct {
			name        string
			old         string
			replacement string
		}{
			{
				name:        "dropped top-level pipe operator row",
				old:         "| `json` | global | all | `[<option>]` | refuse | JSON output |\n",
				replacement: "",
			},
			{
				name:        "dropped usage line",
				old:         "Usage: `show demo`\n",
				replacement: "",
			},
			{
				name:        "mutated column orders",
				old:         "Column orders: `name`, `state`; `peer`, `prefix`",
				replacement: "Column orders: `name`, `state`",
			},
			{
				name:        "dropped pipe reference link",
				old:         " ([Pipe operators](#pipe-operators))",
				replacement: "",
			},
			{
				name:        "extra operator in compact pipe line",
				old:         "always: `json`, `save`",
				replacement: "always: `json`, `save`, `catalog-absent`",
			},
			{
				name:        "duplicate availability in compact pipe line",
				old:         "always: `json`, `save`",
				replacement: "always: `json`, `save`; always: `catalog-absent`",
			},
			{
				name:        "dropped example row",
				old:         "- `show demo | json` -- Print demo rows as JSON.\n",
				replacement: "",
			},
			{
				name:        "over-escaped prose period",
				old:         "Show demo status (v1/v2).",
				replacement: `Show demo status \(v1\/v2\)\.`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				mutated := strings.Replace(content, tc.old, tc.replacement, 1)
				if mutated == content {
					t.Fatalf("wiki mutation %q did not apply", tc.name)
				}
				if issues := validateGeneratedWikiCommandSurface([]byte(mutated), live); len(issues) == 0 {
					t.Fatalf("wiki mutation %q escaped validation:\n%s", tc.name, mutated)
				}
			})
		}
	})

	t.Run("website and llms surfaces validate examples and reject drift", func(t *testing.T) {
		root := t.TempDir()
		writeDoc(t, root, "live.json", catalogFixture)
		livePath := filepath.Join(root, "live.json")
		var wikiEntries []clicatalog.Entry
		if err := json.Unmarshal([]byte(catalogFixture), &wikiEntries); err != nil {
			t.Fatalf("unmarshal wiki entries: %v", err)
		}
		live, err := parseCommandCatalog(fixtureSource, []byte(catalogFixture))
		if err != nil {
			t.Fatalf("parseCommandCatalog() error: %v", err)
		}

		websiteRoot := filepath.Join(root, "website")
		writeDoc(t, root, "website/data/cli-commands.json", catalogFixture)
		if err := renderNativeCommandSurfaces(websiteRoot, live); err != nil {
			t.Fatalf("renderNativeCommandSurfaces() error: %v", err)
		}
		publishCommandReference(t, websiteRoot)
		runCheck := func() []Issue {
			return (&checker{
				root: root,
				wikiCatalogCollect: func() ([]clicatalog.Entry, error) {
					return wikiEntries, nil
				},
			}).checkPublishedCommandSurfaces(t.Context(), livePath)
		}
		if issues := runCheck(); len(issues) != 0 {
			t.Fatalf("published surfaces with declared examples failed validation: %+v", issues)
		}

		for _, tc := range []struct {
			name string
			path string
			old  string
			new  string
		}{
			{
				name: "primary HTML example",
				path: "reference/cli/index.html",
				old:  "<dt><code>show demo | brief</code></dt>",
				new:  "<dt><code>show demo | stale</code></dt>",
			},
			{
				name: "primary Markdown example",
				path: "reference/cli/index.md",
				old:  "`show demo \\| json`",
				new:  "`show demo \\| stale`",
			},
			{
				name: "equivalent HTML example",
				path: "reference/command-equivalents/show-demo/index.html",
				old:  "<td>Print demo rows as JSON.</td>",
				new:  "<td>Stale summary.</td>",
			},
			{
				name: "equivalent Markdown example",
				path: "reference/command-equivalents/show-demo/index.md",
				old:  "`show demo \\| brief`",
				new:  "`show demo \\| stale`",
			},
			{
				name: "llms.txt example",
				path: "llms.txt",
				old:  "`show demo | brief` (`Show a compact demo overview (v1/v2).`)",
				new:  "`show demo | stale` (`Show a compact demo overview (v1/v2).`)",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				target := publishedCommandFile(websiteRoot, tc.path)
				original, err := os.ReadFile(target)
				if err != nil {
					t.Fatalf("read %s: %v", tc.path, err)
				}
				mutated := strings.Replace(string(original), tc.old, tc.new, 1)
				if mutated == string(original) {
					t.Fatalf("mutation %q did not apply in %s", tc.old, tc.path)
				}
				if err := os.WriteFile(target, []byte(mutated), 0o600); err != nil {
					t.Fatalf("write mutated %s: %v", tc.path, err)
				}
				t.Cleanup(func() {
					_ = os.WriteFile(target, original, 0o600)
				})
				if issues := runCheck(); len(issues) == 0 {
					t.Fatalf("mutation %s escaped validation", tc.name)
				}
			})
		}
	})
}
