// VALIDATES: `le spec design carry` permits dropping approved agrees or silent
// rows that name a retired (missing) coarse door under ai/doors/, reporting
// rows-dropped in JSON and text while keeping zero-drop output byte-for-byte
// unchanged, and still refuses dropping departs rows, ai/doors/system.md,
// ai/doors/README.md, existing doors, non-door pages, nested door paths, or
// path traversals; and `specdesign.Admit` still admits an unchanged approved
// spec whose table cites a deleted coarse door.
// PREVENTS: retiring the 14 coarse group doors from blocking later carry-overs
// or invalidating Thomas's existing approval digests, and prevents loosening
// carry-over into a bypass for departs rows or live design pages.
package specdesign_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	specdesign "github.com/ze-software/ze/internal/le/spec/design"
)

// Fixture paths and text for retired coarse door carry-over tests.
const (
	retiredForwardingDoor = "ai/doors/forwarding.md"
	existingWidgetDoor    = "ai/doors/widget.md"
	doorsReadmePath       = "ai/doors/README.md"
	deletedNonDoorPage    = "docs/architecture/deleted.md"
	traversalDoorPath     = "ai/doors/../docs/x.md"
	nestedDoorPath        = "ai/doors/sub/nested.md"

	forwardingDoorRule = "Forwarding stays in the kernel."
	forwardingDoorText = "# Forwarding door\n\n## Rules\n\n" + forwardingDoorRule + "\n\n<!-- door-base: internal/component/widget -->\n"
	existingDoorRule   = "Widget door stays live."
	existingDoorText   = "# Widget door\n\n## Rules\n\n" + existingDoorRule + "\n\n<!-- door-base: internal/component/widget -->\n"

	carryRemovedRefusal = "was removed, or changed in more than its quoted statement"
	carryVerdictApprove = "approve"
)

// textRenderer is the human-rendering method of le action answers.
type textRenderer interface {
	Text() string
}

// tableRowLine formats one Design documents table row without embedding
// backticked synthetic paths directly as literals in Go source.
func tableRowLine(document, section, derived, statement, verdict, stands string) string {
	return "| `" + document + "` | " + section + " | " + derived + " | " + statement + " | " + verdict + " | " + stands + " |\n"
}

// runCarryDetailed writes the widget spec as text, runs `le spec design carry`,
// and returns the JSON rendering, human Text() rendering, stderr, and exit code.
func runCarryDetailed(t *testing.T, root, text string) (jsonOut, textOut, stderr string, code int) {
	t.Helper()
	writeTree(t, root, map[string]string{widgetSpec: text})
	var answer any
	stderr = captureStderr(t, func() {
		answer, code = specdesign.Answer([]string{"carry", "spec", widgetSpec})
	})
	if answer == nil {
		return "", "", stderr, code
	}
	jsonOut = answerText(t, answer)
	renderer, ok := answer.(textRenderer)
	if !ok {
		t.Fatalf("carry answer %T does not implement Text() string", answer)
	}
	return jsonOut, renderer.Text(), stderr, code
}

// removeFixtureFile deletes a checkout-relative file under root.
func removeFixtureFile(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
		t.Fatalf("remove %s: %v", rel, err)
	}
}

// TestCarryPermitsDroppingRetiredCoarseDoorRowOnly verifies the narrow retired
// coarse-door exception in `le spec design carry`. Method: positive cases drop
// agrees and silent rows for a deleted ai/doors/forwarding.md and check JSON,
// Text(), and lookup state; zero-drop case verifies output stays byte-for-byte
// unchanged; negative cases pin refusal of departs rows, ai/doors/system.md,
// ai/doors/README.md, existing doors, missing non-door pages, path traversals,
// and nested paths under ai/doors/.
func TestCarryPermitsDroppingRetiredCoarseDoorRowOnly(t *testing.T) {
	forwardingAgrees := tableRowLine(retiredForwardingDoor, "Rules", "door covering `"+widgetCode+"`",
		`"`+forwardingDoorRule+`"`, "agrees", "Widget follows forwarding rules")
	forwardingSilent := tableRowLine(retiredForwardingDoor, "Rules", "door covering `"+widgetCode+"`",
		"-", "silent", "Forwarding door has no rendering rule")
	forwardingDeparts := tableRowLine(retiredForwardingDoor, "Rules", "door covering `"+widgetCode+"`",
		`"`+forwardingDoorRule+`"`, "departs", "Widget moves forwarding")

	t.Run("agrees row on retired coarse door dropped", func(t *testing.T) {
		root := widgetRoot(t)
		gitInit(t, root)
		writeTree(t, root, map[string]string{retiredForwardingDoor: forwardingDoorText})
		baseText := withRow(completeSpecText, forwardingAgrees)
		commitApproval(t, root, baseText)
		removeFixtureFile(t, root, retiredForwardingDoor)

		writeJudgeRecord(t, root, completeSpecText, carryVerdictApprove)
		jsonOut, textOut, stderr, code := runCarryDetailed(t, root, completeSpecText)
		if code != 0 {
			t.Fatalf("carry answered %d, want 0:\n%s%s", code, jsonOut, stderr)
		}
		requireContains(t, "carry JSON", jsonOut, `"status":"carried"`, `"rows-added":0`, `"quotes-renamed":0`, `"rows-dropped":1`)
		requireContains(t, "carry text", textOut, "quotes follow a rename on their page, 1 retired door row dropped; the judge:")

		approval, found, err := specdesign.Approved(root, "spec-widget", completeSpecText)
		if err != nil {
			t.Fatal(err)
		}
		if !found {
			t.Fatal("carried text is not approved")
		}
		if approval.CarriedFrom != specdesign.DesignDigest(baseText) {
			t.Errorf("CarriedFrom = %q, want %q", approval.CarriedFrom, specdesign.DesignDigest(baseText))
		}
		if approval.Words != carryWords {
			t.Errorf("Words = %q, want %q", approval.Words, carryWords)
		}
		if approval.Date != carryDate {
			t.Errorf("Date = %q, want %q", approval.Date, carryDate)
		}
	})

	t.Run("agrees and silent rows on retired coarse door dropped", func(t *testing.T) {
		root := widgetRoot(t)
		gitInit(t, root)
		writeTree(t, root, map[string]string{retiredForwardingDoor: forwardingDoorText})
		baseText := withRow(completeSpecText, forwardingAgrees+forwardingSilent)
		commitApproval(t, root, baseText)
		removeFixtureFile(t, root, retiredForwardingDoor)

		writeJudgeRecord(t, root, completeSpecText, carryVerdictApprove)
		jsonOut, textOut, stderr, code := runCarryDetailed(t, root, completeSpecText)
		if code != 0 {
			t.Fatalf("carry answered %d, want 0:\n%s%s", code, jsonOut, stderr)
		}
		requireContains(t, "carry JSON", jsonOut, `"status":"carried"`, `"rows-dropped":2`)
		requireContains(t, "carry text", textOut, "quotes follow a rename on their page, 2 retired door rows dropped; the judge:")

		if _, found, err := specdesign.Approved(root, "spec-widget", completeSpecText); err != nil || !found {
			t.Fatalf("carried text is not approved: found %v, err %v", found, err)
		}
	})

	t.Run("zero dropped rows keeps text and json unchanged", func(t *testing.T) {
		root := approvedRoot(t)
		writeTree(t, root, map[string]string{widgetPage: pageWithSecondDecision})
		nextText := withRow(carryBaseText, secondRow)
		writeJudgeRecord(t, root, nextText, carryVerdictApprove)

		jsonOut, textOut, stderr, code := runCarryDetailed(t, root, nextText)
		if code != 0 {
			t.Fatalf("carry answered %d, want 0:\n%s%s", code, jsonOut, stderr)
		}
		if strings.Contains(jsonOut, `"rows-dropped"`) {
			t.Errorf("JSON carries rows-dropped when 0 rows were dropped:\n%s", jsonOut)
		}
		requireContains(t, "carry text", textOut, "quotes follow a rename on their page; the judge:")
		if strings.Contains(textOut, "retired door") {
			t.Errorf("text mentions retired door when 0 rows were dropped:\n%s", textOut)
		}
	})

	// Negative case 1: departs row on a missing coarse door is still refused.
	// Keep ### Documents departed from identical between approved and new text
	// so carryChanges rejects solely for the dropped departs row.
	t.Run("departs row on missing coarse door refused", func(t *testing.T) {
		root := widgetRoot(t)
		gitInit(t, root)
		writeTree(t, root, map[string]string{retiredForwardingDoor: forwardingDoorText})
		withDepartedNote := strings.Replace(completeSpecText,
			"### Documents departed from\n\nnone\n",
			"### Documents departed from\n\n`"+retiredForwardingDoor+"`: before, kernel; after, moved.\n", 1)
		baseText := withRow(withDepartedNote, forwardingDeparts)
		commitApproval(t, root, baseText)
		removeFixtureFile(t, root, retiredForwardingDoor)

		writeJudgeRecord(t, root, withDepartedNote, carryVerdictApprove)
		jsonOut, _, stderr, code := runCarryDetailed(t, root, withDepartedNote)
		if code != 2 {
			t.Fatalf("carry answered %d, want 2:\n%s%s", code, jsonOut, stderr)
		}
		requireContains(t, "departs refusal", stderr, carryRemovedRefusal)
		requireAbsent(t, root, carriedRecord)
		if _, found, err := specdesign.Approved(root, "spec-widget", withDepartedNote); err != nil || found {
			t.Errorf("refused carry left text approved: found %v, err %v", found, err)
		}
	})

	// Negative case 2a: system door row is refused even when system.md is
	// missing in a synthetic tree.
	t.Run("agrees row on missing system door refused", func(t *testing.T) {
		root := widgetRoot(t)
		gitInit(t, root)
		commitApproval(t, root, completeSpecText)
		removeFixtureFile(t, root, widgetDoor)
		withoutSystemRow := strings.Replace(completeSpecText, widgetDoorRow, "", 1)

		writeJudgeRecord(t, root, withoutSystemRow, carryVerdictApprove)
		jsonOut, _, stderr, code := runCarryDetailed(t, root, withoutSystemRow)
		if code != 2 {
			t.Fatalf("carry answered %d, want 2:\n%s%s", code, jsonOut, stderr)
		}
		requireAbsent(t, root, carriedRecord)
		if _, found, err := specdesign.Approved(root, "spec-widget", withoutSystemRow); err != nil || found {
			t.Errorf("refused carry left text approved: found %v, err %v", found, err)
		}
	})

	// Negative cases that pass checkSpec and must be rejected directly by
	// retiredCoarseDoorRow inside carryChanges.
	refusedCases := []struct {
		name      string
		extraFile map[string]string
		baseText  string
		nextText  string
	}{
		{
			name:     "agrees row on existing system door refused",
			baseText: completeSpecText,
			nextText: strings.Replace(completeSpecText, widgetDoorRow, "", 1),
		},
		{
			name:     "agrees row on missing doors README refused",
			baseText: withRow(completeSpecText, tableRowLine(doorsReadmePath, "Doors", "index", `"Doors index"`, "agrees", "Index stays")),
			nextText: completeSpecText,
		},
		{
			name:      "agrees row on existing coarse door refused",
			extraFile: map[string]string{existingWidgetDoor: existingDoorText},
			baseText:  withRow(completeSpecText, tableRowLine(existingWidgetDoor, "Rules", "door covering `"+widgetCode+"`", `"`+existingDoorRule+`"`, "agrees", "Door stays live")),
			nextText:  completeSpecText,
		},
		{
			name:     "agrees row on missing non-door page refused",
			baseText: withRow(completeSpecText, tableRowLine(deletedNonDoorPage, "Overview", "manual", `"Deleted doc rule."`, "agrees", "Followed deleted doc")),
			nextText: completeSpecText,
		},
		{
			name:     "path traversal out of doors dir refused",
			baseText: withRow(completeSpecText, tableRowLine(traversalDoorPath, "Overview", "manual", `"Traversal rule."`, "agrees", "Followed traversed path")),
			nextText: completeSpecText,
		},
		{
			name:     "nested path under doors dir refused",
			baseText: withRow(completeSpecText, tableRowLine(nestedDoorPath, "Overview", "manual", `"Nested rule."`, "agrees", "Followed nested path")),
			nextText: completeSpecText,
		},
	}
	for _, tc := range refusedCases {
		t.Run(tc.name, func(t *testing.T) {
			root := widgetRoot(t)
			gitInit(t, root)
			if len(tc.extraFile) > 0 {
				writeTree(t, root, tc.extraFile)
			}
			commitApproval(t, root, tc.baseText)

			writeJudgeRecord(t, root, tc.nextText, carryVerdictApprove)
			jsonOut, _, stderr, code := runCarryDetailed(t, root, tc.nextText)
			if code != 2 {
				t.Fatalf("carry answered %d, want 2:\n%s%s", code, jsonOut, stderr)
			}
			requireContains(t, "carry refusal", stderr, carryRemovedRefusal)
			requireAbsent(t, root, carriedRecord)
			if _, found, err := specdesign.Approved(root, "spec-widget", tc.nextText); err != nil || found {
				t.Errorf("refused carry left text approved: found %v, err %v", found, err)
			}
		})
	}
}

// TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor verifies that an
// already-approved spec citing a retired coarse door remains admitted by
// DesignDigest after that door file is deleted from disk. Method: commit
// Thomas's approval of a spec whose Design documents table cites
// ai/doors/forwarding.md, delete ai/doors/forwarding.md without changing the
// spec text, and assert specdesign.Admit returns Admitted == true.
func TestAdmitAcceptsApprovedSpecCitingRetiredCoarseDoor(t *testing.T) {
	root := widgetRoot(t)
	gitInit(t, root)
	writeTree(t, root, map[string]string{retiredForwardingDoor: forwardingDoorText})

	forwardingRow := tableRowLine(retiredForwardingDoor, "Rules", "door covering `"+widgetCode+"`",
		`"`+forwardingDoorRule+`"`, "agrees", "Widget follows forwarding rules")
	approvedText := withRow(completeSpecText, forwardingRow)
	commitApproval(t, root, approvedText)
	removeFixtureFile(t, root, retiredForwardingDoor)

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	admission, err := specdesign.Admit(root, widgetSpec, approvedText, now)
	if err != nil {
		t.Fatalf("Admit returned error: %v", err)
	}
	if !admission.Admitted {
		t.Fatalf("Admit refused unchanged approved spec after coarse door deletion: %+v", admission)
	}
	if admission.Approval.Away {
		t.Errorf("Admit returned away admission instead of Thomas's approval: %+v", admission.Approval)
	}
	if admission.Approval.Digest != specdesign.DesignDigest(approvedText) {
		t.Errorf("Digest = %q, want %q", admission.Approval.Digest, specdesign.DesignDigest(approvedText))
	}
	if admission.Approval.Date != carryDate {
		t.Errorf("Date = %q, want %q", admission.Approval.Date, carryDate)
	}
	if admission.Approval.Words != carryWords {
		t.Errorf("Words = %q, want %q", admission.Approval.Words, carryWords)
	}
}
