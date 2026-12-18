// VALIDATES: writeSpecDoorsRead refuses a spec write until the session, or the
// subagent, read ai/doors/system.md and every door `./le spec design
// documents` derives for the spec as the edit leaves it, each in full, and lets
// the same write through once it has.
// PREVENTS: a spec's design rewritten from habit by a context that never read
// the contracts its subsystems hold (third-party plugins in any language), and
// a spec edit taxed with the doors of paths it only cites.
package hookruntime

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// specFixturePath is a spec in a real bucket, so specpath.IsSpec answers yes.
const specFixturePath = "plan/post-release/engineering/spec-widget.md"

// filesToModify opens an older spec's file section, the one the derivation
// reads files from.
const filesToModify = "## Files to Modify\n"

// specEditPayload proposes one tool call of session sess-a writing text into
// file. A MultiEdit carries one edit in the Edit tool's create form (an empty
// old_string), so on a spec not yet on disk proposedSpec applies it and the
// gate derives text through the MultiEdit path.
func specEditPayload(tool, file, text string) map[string]any {
	input := map[string]any{"file_path": file, "old_string": "a", "new_string": text, "content": text}
	if tool == "MultiEdit" {
		input = map[string]any{"file_path": file, "edits": []any{map[string]any{"old_string": "", "new_string": text}}}
	}
	return map[string]any{
		"session_id": "sess-a",
		"tool_name":  tool,
		"tool_input": input,
	}
}

// TestSpecDoorGateRequiresTheDoorsOfNamedPaths is the table: which doors a
// context must have read before it writes a spec, from the spec the edit
// leaves. A path under the file sections owes its door; the same path cited
// anywhere else owes none (ai/META-DECISIONS.md, "How agents work": "The
// pages and doors the spec owes are the ones the tooling derives from those
// directories, and no others").
func TestSpecDoorGateRequiresTheDoorsOfNamedPaths(t *testing.T) {
	const peer = "internal/component/bgp/reactor/peer.go"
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
		{"files-to-modify-path-needs-its-door", specFixturePath, "Write", "", filesToModify + "- `" + peer + "` - change\n", []string{doorSystem}, []string{doorBGPEngine}},
		{"files-to-modify-path-nothing-read", specFixturePath, "Write", "", filesToModify + "- `" + peer + "`\n", nil, []string{doorSystem, doorBGPEngine}},
		{"files-to-modify-path-doors-read", specFixturePath, "Write", "", filesToModify + "- `" + peer + "`\n", []string{doorSystem, doorBGPEngine}, nil},
		{"files-to-create-path-needs-its-door", specFixturePath, "Write", "", "## Files to Create\n- `internal/component/plugin/widget/widget.go`\n", []string{doorSystem}, []string{doorPluginInfra}}, // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		{"plugin-path-longest-prefix", specFixturePath, "Write", "", filesToModify + "- `internal/component/bgp/plugins/rib/rib.go`\n", []string{doorSystem, doorBGPEngine}, []string{doorBGPPlugins}},
		{"multiedit-owes-the-derived-door", specFixturePath, "MultiEdit", "", filesToModify + "- `internal/component/bgp/plugins/rib/rib.go`\n", []string{doorSystem, doorBGPEngine}, []string{doorBGPPlugins}},
		{"applied-edit-keeps-the-path-on-disk", specFixturePath, "Edit", filesToModify + "- `pkg/ze/engine.go`\n\na\n", "status only", []string{doorSystem}, []string{doorPluginInfra, doorHubEngine}},
		{"unapplied-edit-owes-the-spec-on-disk", specFixturePath, "Edit", filesToModify + "- `pkg/ze/engine.go`\n", "status only", []string{doorSystem}, []string{doorPluginInfra, doorHubEngine}},
		{"prose-path-owes-no-door", specFixturePath, "Write", "", "Touches " + peer + ".", []string{doorSystem}, nil},
		{"table-row-outside-the-file-sections-owes-no-door", specFixturePath, "Write", "", "| `" + peer + "` | change |\n", []string{doorSystem}, nil},
		{"current-behavior-path-owes-no-door", specFixturePath, "Write", "", "## Current Behavior\n\n- `" + peer + "` - read\n", []string{doorSystem}, nil},
		{"prose-directory-owes-no-door", specFixturePath, "Write", "", "Everything under ./internal/component/bgp/.", []string{doorSystem}, nil},
		{"modified-door-is-owed", specFixturePath, "Write", "", filesToModify + "- `" + doorBGPEngine + "` - a new trap\n", []string{doorSystem}, []string{doorBGPEngine}},
		{"modified-readme-is-no-door", specFixturePath, "Write", "", filesToModify + "- `" + doorReadme + "` - a new row\n", []string{doorSystem}, nil},
		{"bare-word-is-no-path", specFixturePath, "Write", "", "pkg and internal and bgp, and/or cmd", []string{doorSystem}, nil},
		{"draft-plan-not-a-spec", "plan/drafts/ze-plan-widget.md", "Write", "", filesToModify + "- `" + peer + "`\n", nil, nil},
		{"doc-not-a-spec", "docs/architecture/widget.md", "Write", "", filesToModify + "- `" + peer + "`\n", nil, nil},
		{"read-tool-never-refused", specFixturePath, "Read", "", filesToModify + "- `" + peer + "`\n", nil, nil},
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

// TestSpecDoorGateOwesTheSpecTheEditLeaves is item 7 of the Subsystems changed
// review: the gate derives the spec once, as the edit leaves it, never the
// spec on disk beside it.
//
// VALIDATES: an Edit that moves a legacy spec's file from the BGP reactor to
// the plugin server owes the plugin-infra door and not the BGP engine door the
// spec on disk owed, and passes once plugin-infra is read.
// PREVENTS: a second derivation of the spec on disk on every spec edit (a
// second door index, document index and git query), and a spec edit owing the
// doors of a subsystem it no longer changes, which the owner's rule says it
// does not owe.
//
// MUTATION: deriving the spec on disk beside the proposed text, as the
// variadic specDesignPages this replaced did, lists bgp-engine.md and turns
// the first assertion red.
func TestSpecDoorGateOwesTheSpecTheEditLeaves(t *testing.T) {
	root := t.TempDir()
	writeDoors(t, root)
	const reactor = "internal/component/bgp/reactor/peer.go"
	writeFixtureFile(t, root, specFixturePath, filesToModify+"- `"+reactor+"` - change\n")
	readDoor(t, root, "sess-a", doorSystem, nil)
	moved := map[string]any{
		"session_id": "sess-a",
		"tool_name":  "Edit",
		"tool_input": map[string]any{"file_path": specFixturePath, "old_string": reactor, "new_string": "internal/component/plugin/server/server.go"},
	}
	requireDoorGate(t, root, moved, []string{doorPluginInfra})
	readDoor(t, root, "sess-a", doorPluginInfra, nil)
	requireDoorGate(t, root, moved, nil)
}

// TestSpecDoorGateOwesTheDoorsOfTheDeclaredSubsystems holds a spec written
// from the current template to the doors its Subsystems changed derives.
//
// VALIDATES: a declared directory with a tracked file owes the door covering
// that file, a declared directory git tracks nothing under owes the door
// covering the directory (system.md here), and a source file the Task names
// in prose owes no door.
// PREVENTS: the gate owing the door of every path a spec cites, wider than the
// derivation `./le spec design documents` prints.
func TestSpecDoorGateOwesTheDoorsOfTheDeclaredSubsystems(t *testing.T) {
	root := t.TempDir()
	writeDoors(t, root)
	writeFixtureFile(t, root, "internal/component/bgp/reactor/peer.go", "package reactor\n")
	derivedDebtGit(t, root, "init", "-q")
	derivedDebtGit(t, root, "add", "--", "ai", "internal")
	readDoor(t, root, "sess-a", doorSystem, nil)
	spec := "# Spec: widget\n\n## Task\n\nThe reactor hands routes to internal/component/bgp/plugins/rib/rib.go.\n\n" +
		"## Subsystems changed\n\n- `internal/component/bgp/reactor` - the reactor\n- `internal/component/widget` - a new component\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	payload := specEditPayload("Write", specFixturePath, spec)
	requireDoorGate(t, root, payload, []string{doorBGPEngine})
	readDoor(t, root, "sess-a", doorBGPEngine, nil)
	requireDoorGate(t, root, payload, nil)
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
// paths when the tool names the spec absolutely, and to the derivation when
// the spec cites a file by its absolute path inside the checkout: such a
// citation sits in prose, outside the file sections, and owes no door.
func TestSpecDoorGateMatchesAbsolutePaths(t *testing.T) {
	root := t.TempDir()
	writeDoors(t, root)
	readDoor(t, root, "sess-a", doorSystem, nil)
	spec := filepath.Join(root, filepath.FromSlash(specFixturePath))
	requireDoorGate(t, root, specEditPayload("Write", spec, filesToModify+"- `internal/component/bgp/plugins/rib/rib.go`\n"), []string{doorBGPPlugins})
	named := filepath.ToSlash(filepath.Join(root, "internal", "component", "bgp", "plugins", "rib", "rib.go"))
	requireDoorGate(t, root, specEditPayload("Write", spec, "See "+named+"."), nil)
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
