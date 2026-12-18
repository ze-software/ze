// Design: docs/contributing/spec-workflow.md -- the spec template and the checks that judge it
// VALIDATES: the spec validator accepts a spec that declares its change under
// `## Subsystems changed` and names no file, keeps accepting an older spec
// with only `## Files to Modify`, and refuses one with neither; and the
// daemon-path proof gate judges a declared directory, refusing one that holds
// or will hold daemon code without a functional test, and passing tooling,
// documentation and a directory whose spec names its functional test.
// PREVENTS: a spec written from the current template refused for lacking the
// file section the template no longer has, and a new-form spec passing the
// proof gate unjudged because it names no file (its changed text was empty).
package hookruntime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// legacyFilesSection is the change section specFixture writes.
const legacyFilesSection = "## Files to Modify\n\nOne.\n\n"

// subsystemsFixture is specFixture with its Files to Modify section replaced
// by section.
func subsystemsFixture(t *testing.T, section string) string {
	t.Helper()
	base := specFixture("internal/probe/probe.go")
	if !strings.Contains(base, legacyFilesSection) {
		t.Fatalf("specFixture no longer carries the section this test replaces: %q", legacyFilesSection)
	}
	return strings.Replace(base, legacyFilesSection, section, 1)
}

// missingChangeSection answers the validator's refusal of a spec that declares
// no change, or "".
func missingChangeSection(errors []string) string {
	for _, got := range errors {
		if strings.Contains(got, "Missing required section: ## Subsystems changed") {
			return got
		}
		if strings.Contains(got, "Missing required section: ## Files to Modify") {
			return got
		}
	}
	return ""
}

// TestValidateSpecAcceptsEitherChangeSection is the validator's table.
//
// MUTATION: (lifecycle.go, "if !specHeadingPresent(text, speccitation.SubsystemsHeading) && !specHeadingPresent(text, legacyFilesHeading) {", "if false {")
// turns the neither row red.
// MUTATION: (lifecycle.go, adding "## Files to Modify" back to the required list) turns the subsystems-only row red.
func TestValidateSpecAcceptsEitherChangeSection(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		refused bool
	}{
		{"subsystems-only", subsystemsFixture(t, "## Subsystems changed\n\n- `internal/le/probe` -- the probe changes\n\n"), false}, // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		{"legacy-files-only", specFixture("internal/probe/probe.go"), false},
		{"neither", subsystemsFixture(t, ""), true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			errors, _ := validateSpecText(t.TempDir(), test.body)
			refusal := missingChangeSection(errors)
			if !test.refused {
				if refusal != "" {
					t.Fatalf("refused a spec that declares its change: %s", refusal)
				}
				return
			}
			if refusal == "" {
				t.Fatalf("a spec declaring no change was accepted: %v", errors)
			}
			if !strings.Contains(refusal, "Fix: add `## Subsystems changed`") {
				t.Fatalf("the refusal names no fix: %s", refusal)
			}
		})
	}
}

// TestDaemonProofJudgesDeclaredSubsystems drives daemonProofProblem over a
// checkout holding daemon code, tooling and documentation, with specs that
// declare one directory each and name no file.
//
// MUTATION: (specproof.go, "daemon, problem := declaredDaemonDirs(root, text)", "daemon, problem := []string(nil), \"\"")
// turns the daemon, parent and planned rows red: a new-form spec passes unjudged.
// MUTATION: (specproof.go, "\tif daemonProofExempt(path + \"/\") {\n\t\treturn false, nil", "\tif false {\n\t\treturn false, nil")
// turns the planned-tooling row red: a tool package the change creates is
// judged as a planned daemon package.
// MUTATION: (specproof.go, "\tif !sourceKind(relative) {\n\t\treturn nil", "\tif false {\n\t\treturn nil")
// turns the docs row red: a page is judged as daemon code.
// MUTATION: (specproof.go, "\t\treturn true, nil\n\t}\n\tif err != nil", "\t\treturn false, nil\n\t}\n\tif err != nil")
// turns the planned row red: a package the change creates owes no proof.
func TestDaemonProofJudgesDeclaredSubsystems(t *testing.T) {
	root := t.TempDir()
	for path, content := range map[string]string{
		"internal/component/widget/widget.go": "package widget\n",
		"internal/le/probe/probe.go":          "package probe\n",
		"docs/guide/widget.md":                "# Widget\n",
		"test/plugin/widget.ci":               "# widget\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	declare := func(dir string) string {
		return resolutionHeader + "## Subsystems changed\n\n- `" + dir + "` -- the widget changes\n"
	}
	cases := []struct {
		name    string
		spec    string
		refused string
	}{
		{"daemon", declare("internal/component/widget"), "internal/component/widget"},
		{"daemon-with-trailing-slash", declare("internal/component/widget/"), "internal/component/widget"},
		{"parent-of-daemon", declare("internal"), "from the checkout root: internal."},
		{"planned-package", declare("internal/component/gadget"), "internal/component/gadget"}, // <!-- doc-links: ignore (a planned package the fixture checkout does not hold) -->
		{"tooling", declare("internal/le/probe"), ""},
		{"planned-tooling", declare("internal/le/newtool"), ""}, // <!-- doc-links: ignore (a planned tool package the fixture checkout does not hold) -->
		{"test-tree", declare("test/plugin"), ""},
		{"docs", declare("docs/guide"), ""},
		{"daemon-with-functional-test", declare("internal/component/widget") + "\n## Wiring Test\n\n`test/plugin/widget.ci`\n", ""}, // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			problem := daemonProofProblem(root, test.spec)
			if test.refused == "" {
				if problem != "" {
					t.Fatalf("refused a spec that owes no proof: %s", problem)
				}
				return
			}
			if !strings.Contains(problem, "Daemon-path changes must reference a functional test file under test/") {
				t.Fatalf("a daemon directory with no functional test was not refused: %q", problem)
			}
			if !strings.Contains(problem, test.refused) {
				t.Fatalf("the refusal does not name %q: %s", test.refused, problem)
			}
		})
	}
}

// TestDaemonProofKeepsLegacyVerdicts checks that an older spec, which names
// files and declares no subsystem, is judged exactly as before: a daemon file
// owes proof and a tooling file does not.
func TestDaemonProofKeepsLegacyVerdicts(t *testing.T) {
	root := t.TempDir()
	daemon := daemonProofProblem(root, resolutionHeader+"## Files to Modify\n\n- `internal/component/widget/widget.go`\n") // <!-- doc-links: ignore (a synthetic daemon file in a test fixture) -->
	if !strings.Contains(daemon, "Judged as daemon code, from the checkout root: internal/component/widget/widget.go.") {
		t.Fatalf("a legacy daemon file was not refused as before: %q", daemon)
	}
	if tooling := daemonProofProblem(root, resolutionHeader+"## Files to Modify\n\n- `internal/le/probe/probe.go`\n"); tooling != "" { // <!-- doc-links: ignore (a synthetic tooling file in a test fixture) -->
		t.Fatalf("a legacy tooling file was refused: %s", tooling)
	}
}
