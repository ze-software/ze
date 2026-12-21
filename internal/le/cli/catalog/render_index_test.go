// Design: docs/guide/command-reference.md -- published invocations and command details

package clicatalog

import (
	"strings"
	"testing"
)

// VALIDATES: The index shows the shortest invocation, while the detail heading
// keeps the registry path and the usage line retains the complete syntax.
// PREVENTS: Dropping a required value in the middle of a command or changing
// existing links to its detail section when the invocation is corrected.
func TestRenderIndexKeepsRequiredValuesAndStableDetailHeadings(t *testing.T) {
	rendered, err := Render([]Entry{
		{
			Path:      "clear interface name counters",
			Usage:     "clear interface name <name> [family <family> [detail]] counters",
			Mode:      "daemon",
			ShortHelp: "Clear counters",
		},
		{Path: "show version", Mode: "offline", ShortHelp: "Show version"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| `clear interface name <name> counters` | daemon | Clear counters |",
		"### `clear interface name counters`",
		"Usage: `clear interface name <name> [family <family> [detail]] counters`",
		"| `show version` | offline | Show version |",
	} {
		if !strings.Contains(string(rendered), want) {
			t.Errorf("missing %q in rendered catalog:\n%s", want, rendered)
		}
	}
}
