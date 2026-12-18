// VALIDATES: the design digest and the carry cover only the directories
// ## Subsystems changed declares, found by the heading test the derivation
// uses: a ticked checklist under the section, a reworded description or a
// second spelling of the same directory leaves an approval current and lets a
// carry pass, while a directory added, moved or removed stales it; and a path
// a legacy file section names that is no source file owes its doors.
// PREVENTS: an approval that goes stale, and a carry refused, because the
// implementation ticked the Integration Checklist, which spec-workflow.md says
// bookkeeping never does; a suffixed heading the derivation reads and the
// digest ignores; a legacy spec naming a directory owing no door.
package specdesign_test

import (
	"encoding/json"
	"strings"
	"testing"

	specdesign "github.com/ze-software/ze/internal/le/spec/design"
)

// declaredChecklistText is carryBaseText declaring the widget package under
// ## Subsystems changed, with the template's two checklists under it,
// unticked.
var declaredChecklistText = strings.Replace(carryBaseText,
	"## Files to Modify\n- `"+widgetCode+"` - render in the surface\n",
	"## Subsystems changed\n- `internal/component/widget` - render in the surface\n\n"+ // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"### Integration Checklist\n\n- [ ] the surface renders it\n\n"+
		"### Documentation Update Checklist\n\n- [ ] the widget page\n", 1)

// tickChecklists answers text with both checklist items ticked, as the
// implementation ticks them.
func tickChecklists(text string) string {
	return strings.Replace(strings.Replace(text, "- [ ] the surface renders it", "- [x] the surface renders it", 1),
		"- [ ] the widget page", "- [x] the widget page", 1)
}

// TestDesignDigestCoversOnlyTheDeclaredDirectories pins what of the section
// the digest binds. Method: from a spec declaring the widget package with two
// unticked checklists, three edits that declare the same directory leave the
// digest equal, and three that change what is declared change it. Before the
// fix the digest hashed the whole section, checklists included, so every row
// of the first table was red.
func TestDesignDigestCoversOnlyTheDeclaredDirectories(t *testing.T) {
	if declaredChecklistText == carryBaseText {
		t.Fatal("the fixture holds no Files to Modify section to declare as subsystems")
	}
	approved := specdesign.DesignDigest(declaredChecklistText)
	same := []struct{ name, text string }{
		{"a ticked checklist", tickChecklists(declaredChecklistText)},
		{"a reworded description", strings.Replace(declaredChecklistText,
			"- render in the surface\n\n### Integration", "- the surface renders the widget\n\n### Integration", 1)},
		{"the directory spelt with a trailing slash", strings.Replace(declaredChecklistText,
			"`internal/component/widget`", "`internal/component/widget/`", 1)}, // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	}
	for _, edit := range same {
		if edit.text == declaredChecklistText {
			t.Fatalf("%s changed nothing in the fixture", edit.name)
		}
		if specdesign.DesignDigest(edit.text) != approved {
			t.Errorf("%s changed the digest, so implementation bookkeeping would stale the approval", edit.name)
		}
	}
	stale := []struct{ name, text string }{
		{"a moved directory", strings.Replace(declaredChecklistText,
			"`internal/component/widget`", "`internal/component/gadget`", 1)}, // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		{"an added directory", strings.Replace(declaredChecklistText,
			"- render in the surface\n\n### Integration", "- render in the surface\n- `internal/component/gadget` - the gadget\n\n### Integration", 1)}, // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		{"the section removed", strings.Replace(declaredChecklistText, "## Subsystems changed\n", "## Notes\n", 1)},
	}
	for _, edit := range stale {
		if edit.text == declaredChecklistText {
			t.Fatalf("%s changed nothing in the fixture", edit.name)
		}
		if specdesign.DesignDigest(edit.text) == approved {
			t.Errorf("%s left the digest unchanged, so the approval would not go stale", edit.name)
		}
	}
}

// TestDesignDigestReadsASuffixedSubsystemsHeading pins that the digest finds
// the section the derivation reads. Method: under a heading with a suffix,
// which the derivation matches as a prefix, moving the declared directory
// changes the digest. Before the fix the digest matched the heading exactly,
// found no section, and the move left the digest as it was.
func TestDesignDigestReadsASuffixedSubsystemsHeading(t *testing.T) {
	suffixed := strings.Replace(declaredChecklistText, "## Subsystems changed\n", "## Subsystems changed (one package)\n", 1)
	if suffixed == declaredChecklistText {
		t.Fatal("the fixture holds no Subsystems changed heading")
	}
	moved := strings.Replace(suffixed, "`internal/component/widget`", "`internal/component/gadget`", 1) // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	if specdesign.DesignDigest(moved) == specdesign.DesignDigest(suffixed) {
		t.Error("moving the directory under a suffixed heading left the digest unchanged")
	}
}

// TestCarryPassesOverATickedChecklist pins the approval through the lookup and
// the carry. Method: Thomas approved the spec with its checklists unticked;
// once ticked, the lookup still answers his approval, and a row added for a
// decision of his beside the ticks carries. Before the fix the lookup found
// no approval of the ticked text and the carry exited 2 with "## Subsystems
// changed changed since the approval".
func TestCarryPassesOverATickedChecklist(t *testing.T) {
	root := trackedWidgetRoot(t, widgetCode)
	commitApproval(t, root, declaredChecklistText)
	ticked := tickChecklists(declaredChecklistText)
	if _, found, err := specdesign.Approved(root, "spec-widget", ticked); err != nil || !found {
		t.Fatalf("the ticked text is not approved (found %v, err %v)", found, err)
	}
	carried := withRow(ticked, secondRow)
	writeTree(t, root, map[string]string{widgetPage: pageWithSecondDecision})
	writeJudgeRecord(t, root, carried, "approve")
	output, code := runCarry(t, root, carried)
	if code != 0 {
		t.Fatalf("carry answered %d, want 0:\n%s", code, output)
	}
	requireContains(t, "the carry output", output, `"status":"carried"`, `"rows-added":1`)
}

// TestDesignDocumentsLegacyNonSourcePathOwesItsDoor pins the doors of a
// legacy spec. Method: a Files to Modify naming a directory and a script
// under a door's base owes the system door and that door, and no decision.
// Before the fix only source files were derived, so the spec owed the system
// door alone.
func TestDesignDocumentsLegacyNonSourcePathOwesItsDoor(t *testing.T) {
	const leDoor = "ai/doors/le-tooling.md"
	root := trackedWidgetRoot(t, widgetCode)
	writeTree(t, root, map[string]string{
		leDoor: "# Door: development tooling\n\n<!-- door-base: internal/le -->\n",
		widgetSpec: strings.Replace(widgetSpecText, "- `"+widgetCode+"` - render in the surface\n",
			"- `internal/le/hookruntime/` - the hooks\n- `internal/le/run.sh` - the script\n", 1), // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	})
	rows := documentsOf(t, widgetSpec)
	var pages []struct {
		Document string `json:"document"`
	}
	if err := json.Unmarshal(rows.Pages, &pages); err != nil {
		t.Fatal(err)
	}
	var documents []string
	for _, page := range pages {
		documents = append(documents, page.Document)
	}
	if strings.Join(documents, " ") != widgetDoor+" "+leDoor {
		t.Errorf("the legacy directory and script owe %q, want the system door and %s only", documents, leDoor)
	}
	if string(rows.Decisions) != "null" {
		t.Errorf("the legacy directory and script owe the decisions %s, want none", rows.Decisions)
	}
}
