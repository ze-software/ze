// VALIDATES: writeSpecDoorsRead refuses a spec write until the session, or the
// subagent, read ai/doors/system.md and every door covering a path the spec
// names, each in full, and lets the same write through once it has.
// PREVENTS: a spec's design rewritten from habit by a context that never read
// the contracts its subsystems hold (third-party plugins in any language).
package hookruntime

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// specFixturePath is a spec in a real bucket, so specpath.IsSpec answers yes.
const specFixturePath = "plan/post-release/engineering/spec-widget.md"

// specEditPayload proposes one tool call of session sess-a writing text into
// file.
func specEditPayload(tool, file, text string) map[string]any {
	return map[string]any{
		"session_id": "sess-a",
		"tool_name":  tool,
		"tool_input": map[string]any{"file_path": file, "old_string": "a", "new_string": text, "content": text},
	}
}

// TestSpecDoorGateRequiresTheDoorsOfNamedPaths is the table: which doors a
// context must have read before it writes a spec, from what the spec on disk
// and the proposed text name.
func TestSpecDoorGateRequiresTheDoorsOfNamedPaths(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		tool   string
		disk   string
		text   string
		read   []string
		unread []string
	}{
		{"new-spec-no-path-needs-system", specFixturePath, "Write", "", "# Spec: widget\n", nil, []string{doorSystem}},
		{"new-spec-no-path-system-read", specFixturePath, "Write", "", "# Spec: widget\n", []string{doorSystem}, nil},
		{"bgp-path-needs-bgp-door", specFixturePath, "Write", "", "| `internal/component/bgp/reactor/peer.go` | change |\n", []string{doorSystem}, []string{doorBGPEngine}},
		{"bgp-path-nothing-read", specFixturePath, "Edit", "", "Touches internal/component/bgp/reactor/peer.go.", nil, []string{doorSystem, doorBGPEngine}},
		{"bgp-path-doors-read", specFixturePath, "Write", "", "- `internal/component/bgp/reactor/peer.go`\n", []string{doorSystem, doorBGPEngine}, nil},
		{"plugin-path-longest-prefix", specFixturePath, "MultiEdit", "", "internal/component/bgp/plugins/rib/rib.go", []string{doorSystem, doorBGPEngine}, []string{doorBGPPlugins}},
		{"path-on-disk-still-owed", specFixturePath, "Edit", "## Files to Modify\n- `pkg/ze/engine.go`\n", "status only", []string{doorSystem}, []string{doorPluginInfra, doorHubEngine}},
		{"directory-path-with-slash", specFixturePath, "Write", "", "Everything under ./internal/component/bgp/.", []string{doorSystem}, []string{doorBGPEngine}},
		{"bare-word-is-no-path", specFixturePath, "Write", "", "pkg and internal and bgp, and/or cmd", []string{doorSystem}, nil},
		{"draft-plan-not-a-spec", "plan/drafts/ze-plan-widget.md", "Write", "", "internal/component/bgp/reactor/peer.go", nil, nil},
		{"doc-not-a-spec", "docs/architecture/widget.md", "Write", "", "internal/component/bgp/reactor/peer.go", nil, nil},
		{"read-tool-never-refused", specFixturePath, "Read", "", "internal/component/bgp/reactor/peer.go", nil, nil},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeDoors(t, root)
			if test.disk != "" {
				writeFixtureFile(t, root, test.file, test.disk)
			}
			for _, door := range test.read {
				readDoor(t, root, "sess-a", door, nil)
			}
			requireDoorGate(t, root, specEditPayload(test.tool, test.file, test.text), test.unread)
		})
	}
}

// TestSpecDoorGateClearsAfterTheReads walks one edit from refused to admitted:
// the same Write of a spec naming a BGP path is refused, then passes once the
// context has read system.md and the BGP door, whole.
func TestSpecDoorGateClearsAfterTheReads(t *testing.T) {
	root := t.TempDir()
	writeDoors(t, root)
	payload := specEditPayload("Write", specFixturePath, "## Files to Modify\n- `internal/component/bgp/reactor/peer.go`\n")
	requireDoorGate(t, root, payload, []string{doorSystem, doorBGPEngine})
	readDoor(t, root, "sess-a", doorSystem, nil)
	requireDoorGate(t, root, payload, []string{doorBGPEngine})
	readDoor(t, root, "sess-a", doorBGPEngine, nil)
	requireDoorGate(t, root, payload, nil)
}

// TestSpecDoorGateMatchesAbsolutePaths holds the gate to repository-relative
// paths when the tool names the spec absolutely, and when the spec names a
// file by its absolute path inside the checkout.
func TestSpecDoorGateMatchesAbsolutePaths(t *testing.T) {
	root := t.TempDir()
	writeDoors(t, root)
	readDoor(t, root, "sess-a", doorSystem, nil)
	spec := filepath.Join(root, filepath.FromSlash(specFixturePath))
	named := filepath.ToSlash(filepath.Join(root, "internal", "component", "bgp", "plugins", "rib", "rib.go"))
	requireDoorGate(t, root, specEditPayload("Edit", spec, "See "+named+"."), []string{doorBGPPlugins})
}

// TestSpecDoorGateOwesTheDecisionsSection is the wiring row "pre-write hook,
// spec naming such a file" (spec-design-needs-owner-approval,
// AC-3). Method: a context that read every door the spec owes writes a spec
// naming a code file whose // Design: page carries a Design decisions section,
// and the write is refused naming the page and the section, in the one list
// writeSpecDoorsRead prints.
func TestSpecDoorGateOwesTheDecisionsSection(t *testing.T) {
	root := t.TempDir()
	writeDecisionsFixture(t, root)
	payload := specEditPayload("Write", specFixturePath, "## Files to Modify\n- `"+decisionsCodeFile+"` - change\n")
	code, _, message := runHook(t, root, "pretool-writeedit", payload)
	if code != 2 {
		t.Fatalf("a spec naming %s whose page's decisions are unread exited %d, want 2: %q", decisionsCodeFile, code, message)
	}
	for _, want := range []string{decisionsPage, decisionsHeading} {
		if !strings.Contains(message, want) {
			t.Fatalf("the spec door refusal does not name %q: %q", want, message)
		}
	}

	// A spec naming the page itself owes its section too (AC-3), and once
	// the context read the section the same write owes nothing more of it.
	named := specEditPayload("Write", specFixturePath, "## Files to Modify\n- `"+decisionsPage+"` - its first decision row\n")
	code, _, message = runHook(t, root, "pretool-writeedit", named)
	if code != 2 || !strings.Contains(message, decisionsPage) || !strings.Contains(message, decisionsHeading) {
		t.Fatalf("a spec naming a page with a Design decisions section did not owe it (code %d): %q", code, message)
	}
	readWholePage(t, root, "", decisionsPage, decisionsPageText)
	if _, _, message := runHook(t, root, "pretool-writeedit", payload); strings.Contains(message, decisionsHeading) {
		t.Fatalf("the section was read and the spec write still owes it: %q", message)
	}
}

// TestSpecDoorGateOwesOnlyTheDerivedPages holds the spec gate to the pages
// `./le spec design documents` derives (ai/META-DECISIONS.md, "How agents
// work": "that list is the whole reading the spec owes").
//
// VALIDATES: a spec whose Current Behavior names a code file whose // Design:
// header links a page with a Design decisions section, and whose change
// declares nothing that derives that page, does not owe the page's section;
// the same file named under Files to Modify does.
// PREVENTS: the gate owing every page a spec mentions, the reading the rule
// says is not owed, which taxed every spec edit with sections the design
// judge never reads.
//
// MUTATION: (sectionread.go, "derived, err := specdesign.DerivedPages(checkout.root, file, text)", restoring the per-path header walk over specRepoPaths)
// turns the read-only row red.
func TestSpecDoorGateOwesOnlyTheDerivedPages(t *testing.T) {
	root := t.TempDir()
	writeDecisionsFixture(t, root)
	readOnly := specEditPayload("Write", specFixturePath, "## Current Behavior\n\n- [ ] `"+decisionsCodeFile+"` - read\n")
	if _, _, message := runHook(t, root, "pretool-writeedit", readOnly); strings.Contains(message, decisionsPage) {
		t.Fatalf("a spec that only read %s owes %s, which its derivation does not list: %q", decisionsCodeFile, decisionsPage, message)
	}
	changed := specEditPayload("Write", specFixturePath, "## Current Behavior\n\n- [ ] `"+decisionsCodeFile+"` - read\n\n"+
		"## Files to Modify\n- `"+decisionsCodeFile+"` - change\n")
	code, _, message := runHook(t, root, "pretool-writeedit", changed)
	if code != 2 || !strings.Contains(message, decisionsPage) || !strings.Contains(message, decisionsHeading) {
		t.Fatalf("a spec changing %s did not owe %s (code %d): %q", decisionsCodeFile, decisionsPage, code, message)
	}
}

// TestSpecRepoPathsTrimsAndDeduplicates pins the path extraction: punctuation
// and `./` trimmed, a URL's host path and slashless words dropped, each path
// once.
func TestSpecRepoPathsTrimsAndDeduplicates(t *testing.T) {
	text := "Edit `./internal/a/b.go`, then internal/a/b.go. See https://example.com/x/y and the word test."
	got := specRepoPaths("/repo", text+" /repo/pkg/ze/z.go")
	want := []string{"internal/a/b.go", "pkg/ze/z.go"}
	if !slices.Equal(got, want) {
		t.Fatalf("specRepoPaths = %q, want %q", got, want)
	}
}
