// VALIDATES: Problem judges a spec's `## Subsystems changed` declaration from
// status design on: a spec carrying it beside a file section, one whose
// section names no directory, and one whose bullet names a file are refused,
// while a spec declaring directories alone, a legacy spec with only its file
// sections, and a skeleton carrying both pass.
// PREVENTS: a new-form spec that still lists files (two declarations of one
// change), and an empty or file-level declaration from which the pages and
// doors the spec owes derive nothing or the wrong thing.
package specmechanisms

import (
	"strings"
	"testing"
)

// subsystemsSpec builds a spec with status, a filled Existing Mechanisms table
// so that judgment passes, and the given change sections.
func subsystemsSpec(status, sections string) string {
	return "# Spec: widget\n\n| Field | Value |\n|---|---|\n| Status | " + status + " |\n\n" +
		"## Current Behavior\n\nnothing\n\n" +
		"## Existing Mechanisms (MANDATORY)\n\n" + mechanismsTable + mechanismsRow + "\n" +
		sections + "## Implementation Steps\n\n1. Build it.\n"
}

const (
	subsystemsSection = "## Subsystems changed\n\n- `internal/component/bgp/reactor` -- the reactor learns the widget\n- `.github/workflows/` -- CI runs it\n\n"
	modifySection     = "## Files to Modify\n\n- `internal/component/bgp/reactor/peer.go` -- the widget\n\n"   // <!-- doc-links: ignore (a synthetic legacy file bullet in a test fixture) -->
	createSection     = "## Files to Create\n\n- `internal/component/bgp/reactor/widget.go` -- the widget\n\n" // <!-- doc-links: ignore (a synthetic planned file in a test fixture) -->
)

// TestSubsystemsDeclarationIsJudgedFromDesignOn is the table.
//
// MUTATION: (subsystems.go, "if len(dirs) == 0 {", "if false {") turns the
// empty rows red.
// MUTATION: (subsystems.go, "if namesFile(dir) {", "if false {") turns the
// file-bullet row red.
// MUTATION: (specmechanisms.go, "if problem := subsystemsProblem(name, status, text); problem != \"\" {", "if false {")
// turns every refused row red.
// MUTATION: (subsystems.go, "if len(bullet.Paths) > 1 {", "if false {") turns
// the two-paths rows red.
// MUTATION: (../citation/subsystems.go, "if !strings.Contains(span, \"/\") {", "if false {")
// turns the slashless-symbol row red.
// MUTATION: (subsystems.go, "if strings.HasSuffix(bullet.Span, placeholderEnd) {", "if false {")
// turns the placeholder row into a file refusal, so its needle is red.
func TestSubsystemsDeclarationIsJudgedFromDesignOn(t *testing.T) {
	cases := []struct {
		name    string
		spec    string
		refused string
	}{
		{"design-subsystems-only", subsystemsSpec("design", subsystemsSection), ""},
		{"design-legacy-modify-only", subsystemsSpec("design", modifySection), ""},
		{"design-legacy-both-file-sections", subsystemsSpec("design", modifySection+createSection), ""},
		{"skeleton-both-forms", subsystemsSpec("skeleton", subsystemsSection+modifySection), ""},
		{"design-both-modify", subsystemsSpec("design", subsystemsSection+modifySection), "Conflicting sections: ## Subsystems changed and ## Files to Modify"},
		{"ready-both-create", subsystemsSpec("ready", subsystemsSection+createSection), "Conflicting sections: ## Subsystems changed and ## Files to Create"},
		{"design-empty", subsystemsSpec("design", "## Subsystems changed\n\n"), "Empty section: ## Subsystems changed"},
		{"design-bullet-without-path", subsystemsSpec("design", "## Subsystems changed\n\n- the reactor\n\n"), "Empty section: ## Subsystems changed"},
		{"design-go-file", subsystemsSpec("design", "## Subsystems changed\n\n- `internal/component/bgp/reactor/peer.go` -- the widget\n\n"), "File in ## Subsystems changed: `internal/component/bgp/reactor/peer.go`"},
		{"design-dot-slash-accepted", subsystemsSpec("design", "## Subsystems changed\n\n- `./internal/component/bgp/reactor` -- the widget\n\n"), ""},
		{"design-absolute", subsystemsSpec("design", "## Subsystems changed\n\n- `/internal/component/bgp/reactor` -- the widget\n\n"), "Not a checkout directory in ## Subsystems changed: `/internal/component/bgp/reactor`"},
		{"design-climbs-out", subsystemsSpec("design", "## Subsystems changed\n\n- `internal/../../ze/internal/le` -- the widget\n\n"), "Not a checkout directory in ## Subsystems changed: `internal/../../ze/internal/le`"},
		{"design-root", subsystemsSpec("design", "## Subsystems changed\n\n- `./` -- everything\n\n"), "Not a checkout directory in ## Subsystems changed: `./`"},
		{"design-blank", subsystemsSpec("design", "## Subsystems changed\n\n- `internal/component/bgp reactor` -- the widget\n\n"), "Not a checkout directory in ## Subsystems changed: `internal/component/bgp reactor`"},
		{"design-two-paths", subsystemsSpec("design", "## Subsystems changed\n\n- `internal/component/bgp/reactor`, `internal/component/bgp/wire` -- the widget\n\n"), "Two paths in one bullet of ## Subsystems changed: `internal/component/bgp/reactor` and `internal/component/bgp/wire`"},                     // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		{"design-two-paths-after-prose", subsystemsSpec("design", "## Subsystems changed\n\n- The reactor and wire: `internal/component/bgp/reactor`, `internal/component/bgp/wire`\n\n"), "Two paths in one bullet of ## Subsystems changed: `internal/component/bgp/reactor` and `internal/component/bgp/wire`"}, // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		{"design-slashless-symbol-accepted", subsystemsSpec("design", "## Subsystems changed\n\n- `internal/component/bgp/reactor`, where `Peer` lives\n\n"), ""},
		{"design-second-span-in-description", subsystemsSpec("design", "## Subsystems changed\n\n- `internal/component/bgp/reactor` -- the widget, as `internal/component/bgp/wire` does\n\n"), ""}, // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		{"design-placeholder", subsystemsSpec("design", "## Subsystems changed\n\n- `internal/...` - [what changes there]\n\n"), "Placeholder in ## Subsystems changed: `internal/...`"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			problem := Problem("plan/spec-widget.md", test.spec)
			if test.refused == "" {
				if problem != "" {
					t.Fatalf("refused a valid spec: %s", problem)
				}
				return
			}
			if !strings.Contains(problem, test.refused) {
				t.Fatalf("want a refusal containing %q, got %q", test.refused, problem)
			}
			if !strings.Contains(problem, "Fix: ") {
				t.Fatalf("the refusal names no fix: %s", problem)
			}
		})
	}
}

// TestFileBulletRefusalNamesItsDirectory checks the fix names the directory
// the file sits in, so the author can paste it.
func TestFileBulletRefusalNamesItsDirectory(t *testing.T) {
	problem := Problem("plan/spec-widget.md", subsystemsSpec("design",
		"## Subsystems changed\n\n- `internal/le/spec/mechanisms/subsystems.go` -- the check\n\n"))
	if !strings.Contains(problem, "replace `internal/le/spec/mechanisms/subsystems.go` with its directory `internal/le/spec/mechanisms`") {
		t.Fatalf("the fix does not name the file's directory: %s", problem)
	}
}

// TestHiddenDirectoryIsNoFile checks a leading dot alone is no extension.
func TestHiddenDirectoryIsNoFile(t *testing.T) {
	for _, dir := range []string{".github", ".claude/hooks", "internal/le"} {
		if namesFile(dir) {
			t.Errorf("namesFile(%q) = true, want false", dir)
		}
	}
	for _, file := range []string{"internal/le/x.go", ".github/workflows/ci.yml", "Makefile.mk"} {
		if !namesFile(file) {
			t.Errorf("namesFile(%q) = false, want true", file)
		}
	}
}
