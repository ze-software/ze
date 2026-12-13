// Design: docs/architecture/le-tooling.md -- single platform door and non-subsystem README gating
// VALIDATES: writeDesignDoorsRead and writeDocsRead enforce a single platform
// door (ai/doors/system.md) plus a non-subsystem code tree's local README.md
// and primary design doc (such as internal/le/README.md ->
// docs/architecture/le-tooling.md) when editing Go files under internal/le/.
// PREVENTS: retiring the 14 coarse group doors leaving non-subsystem code trees
// ungated or breaking single-door enforcement.
package hookruntime

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme proves that in a
// checkout holding only ai/doors/system.md (no coarse group doors), editing a
// Go file under internal/le/ first requires ai/doors/system.md, then requires
// internal/le/README.md and its primary design document
// (docs/architecture/le-tooling.md), and passes once all required pages are
// read.
func TestWriteEditGatesSingleSystemDoorAndNonSubsystemReadme(t *testing.T) {
	root := t.TempDir()
	session := "sess-single-door"

	writeFixtureFile(t, root, "go.mod", "module github.com/ze-software/ze\n")
	writeFixtureFile(t, root, "feature-gates.txt", "ze_core\n")
	writeFixtureFile(t, root, ".git", "gitdir: /dev/null\n")
	writeFixtureFile(t, root, styleGuidePath, "# Go style\n")
	writeFixtureFile(t, root, doorSystem, "# System door\n\n<!-- door-base: pkg cmd internal -->\nPlatform contracts.\n")
	writeFixtureFile(t, root, doorReadme, "# Platform door\n")
	writeFixtureFile(t, root, "docs/architecture/le-tooling.md", "# Development Tooling (le)\n\nPrimary design doc.\n")
	writeFixtureFile(t, root, "internal/le/README.md", strings.Join([]string{
		"# le (internal/le)",
		"",
		"Development tooling.",
		"",
		"## Primary design document (read first)",
		"",
		"- `docs/architecture/le-tooling.md`",
		"",
		"## What to read before editing",
		"",
		"| Document | Why |",
		"|----------|-----|",
		"| `ai/doors/system.md` | Platform-wide contracts |",
		"",
		"## Packages here",
		"",
		"- `doc` — Documentation checks",
		"",
	}, "\n"))
	targetRel := "internal/le/doc/sample.go"
	writeFixtureFile(t, root, targetRel, "// Design: docs/architecture/le-tooling.md\npackage doc\n")

	// Read style guide so only the door and docs-read gates decide the edit.
	readDoor(t, root, session, styleGuidePath, nil)

	payload := map[string]any{
		"session_id": session,
		"tool_name":  "Edit",
		"tool_input": map[string]any{
			"file_path":  filepath.Join(root, filepath.FromSlash(targetRel)),
			"old_string": "package doc\n",
			"new_string": "package doc\n\n// comment\n",
		},
	}

	// Step 1: Blocked on ai/doors/system.md alone (no coarse door).
	code, _, msg := runHook(t, root, "pretool-writeedit", payload)
	if code != 2 {
		t.Fatalf("without system.md: exit=%d, want 2 (msg=%q)", code, msg)
	}
	if !strings.Contains(msg, doorSystem) {
		t.Errorf("without system.md: refusal missing %s:\n%s", doorSystem, msg)
	}

	// Step 2: Read ai/doors/system.md; now blocked on internal/le/README.md and
	// docs/architecture/le-tooling.md by writeDocsRead.
	readDoor(t, root, session, doorSystem, nil)
	code, _, msg = runHook(t, root, "pretool-writeedit", payload)
	if code != 2 {
		t.Fatalf("without subsystem README/design doc: exit=%d, want 2 (msg=%q)", code, msg)
	}
	if !strings.Contains(msg, "internal/le/README.md") {
		t.Errorf("refusal missing internal/le/README.md:\n%s", msg)
	}
	if !strings.Contains(msg, "docs/architecture/le-tooling.md") {
		t.Errorf("refusal missing docs/architecture/le-tooling.md:\n%s", msg)
	}

	// Step 3: Read internal/le/README.md and docs/architecture/le-tooling.md;
	// edit is admitted.
	readDoor(t, root, session, "internal/le/README.md", nil)
	readDoor(t, root, session, "docs/architecture/le-tooling.md", nil)
	code, _, msg = runHook(t, root, "pretool-writeedit", payload)
	if code != 0 {
		t.Fatalf("after reading system.md, internal/le/README.md, and docs/architecture/le-tooling.md: exit=%d, want 0 (msg=%q)", code, msg)
	}
}
