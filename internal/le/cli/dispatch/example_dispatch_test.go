// Design: docs/architecture/cli/command-namespacing.md -- dispatch check of declared command examples
// Related: cidispatch.go -- command dispatch checker under test

package clidispatch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

func emptyScanTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, root := range scanRoots {
		if err := os.MkdirAll(filepath.Join(dir, root), 0o750); err != nil {
			t.Fatalf("create %s: %v", root, err)
		}
	}
	return dir
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-4, R-5 -- CheckWith validates
// every declared canonical CommandExample against the live command surface
// (including registered local commands such as help command) and the pipe
// validator (including keyed | limit <key> <value> checks), reports a non-zero
// ExamplesChecked count on real checkout declarations, refuses dead command
// paths and invalid pipe chains, and refuses ExamplesChecked == 0 when floored.
// PREVENTS: declared command examples silently rotting when commands or pipe
// operators are renamed or removed.
func TestDispatchCheckValidatesDeclaredCommandExamples(t *testing.T) {
	_, loaded := surface(t)
	emptyTree := emptyScanTree(t)

	t.Run("real declared examples pass with non-zero count", func(t *testing.T) {
		report, err := CheckWith(loaded, emptyTree, 0)
		if err != nil {
			t.Fatalf("CheckWith() failed: %v", err)
		}
		if !report.Valid() {
			t.Fatalf("real checkout declared examples failed dispatch check:\n%s", report.Text())
		}
		if report.ExamplesChecked < 4 {
			t.Errorf("ExamplesChecked = %d, want >= 4 covering system command help and help command", report.ExamplesChecked)
		}
		if !strings.Contains(report.Text(), "Examples checked:") {
			t.Errorf("Report.Text() omitted Examples checked line:\n%s", report.Text())
		}
	})

	t.Run("dead path, unknown pipe, and unknown limit key fail while valid limit key passes", func(t *testing.T) {
		t.Cleanup(command.EmptyExamplesForTest())
		t.Cleanup(command.EmptyPipeFiltersForTest())

		const ownerCmd = "system command help"
		command.RegisterPipeFilters([]string{ownerCmd}, command.PipeFilter{
			Name:        "limit",
			Argument:    command.ArgText,
			Keys:        []string{"name"},
			Description: "Narrow by command name",
		})

		const deadCmd = "show nonexistent-example-wiring"
		command.RegisterExamples([]string{deadCmd}, command.CommandExample{
			Command: deadCmd,
			Summary: "Dead command path that must fail dispatch check.",
		})
		command.RegisterExamples([]string{ownerCmd},
			command.CommandExample{
				Command: ownerCmd + ` name "system command list" | limit name foo`,
				Summary: "Valid keyed limit pipe example.",
			},
			command.CommandExample{
				Command: ownerCmd + ` name "system command list" | not-a-real-pipe`,
				Summary: "Unknown pipe operator example.",
			},
			command.CommandExample{
				Command: ownerCmd + ` name "system command list" | limit unknown-key foo`,
				Summary: "Unknown limit key example.",
			},
		)

		report, err := CheckWith(loaded, emptyTree, 0)
		if err != nil {
			t.Fatalf("CheckWith() unexpected error: %v", err)
		}
		if report.ExamplesChecked != 4 {
			t.Errorf("ExamplesChecked = %d, want 4", report.ExamplesChecked)
		}
		if len(report.Findings) != 3 {
			t.Fatalf("got %d findings, want 3:\n%s", len(report.Findings), report.Text())
		}

		byCommand := make(map[string]Finding, len(report.Findings))
		for _, finding := range report.Findings {
			byCommand[finding.Command] = finding
		}
		if _, found := byCommand[deadCmd]; !found {
			t.Errorf("missing finding for dead path %q: %+v", deadCmd, report.Findings)
		}
		if _, found := byCommand[ownerCmd+` name "system command list" | not-a-real-pipe`]; !found {
			t.Errorf("missing finding for unknown pipe operator: %+v", report.Findings)
		}
		if finding, found := byCommand[ownerCmd+` name "system command list" | limit unknown-key foo`]; !found {
			t.Errorf("missing finding for unknown limit key: %+v", report.Findings)
		} else if !strings.Contains(finding.Detail, "unknown-key") {
			t.Errorf("unknown limit key finding detail %q does not name offending key", finding.Detail)
		}
		if _, spurious := byCommand[ownerCmd+` name "system command list" | limit name foo`]; spurious {
			t.Errorf("valid keyed limit example drew spurious finding: %+v", spurious)
		}
	})

	t.Run("zero declared examples fails floor check", func(t *testing.T) {
		t.Cleanup(command.EmptyExamplesForTest())

		flooredTree := emptyScanTree(t)
		writeFixtureFile(t, flooredTree, "internal/demo/emitter.go", `package demo
func run(s interface{ SendCommand(string) }) {
	s.SendCommand("show bgp health")
}
`)
		if _, err := CheckWith(loaded, flooredTree, 1); err == nil {
			t.Fatal("CheckWith() passed with ExamplesChecked == 0 and floor == 1")
		}
	})
}
