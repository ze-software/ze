// VALIDATES: the design digest covers exactly the four sections Thomas
// approves: Task, Acceptance Criteria, Design documents, and Design
// presentation without its Choices for Thomas subsection
// (spec-design-needs-owner-approval, AC-24, C-8).
// PREVENTS: an approval that survives a change of scope, criteria, verdicts or
// presentation, and one that a Status move or his recorded answer stales.
package specdesign_test

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	specdesign "github.com/ze-software/ze/internal/le/spec/design"
)

// TestDesignDigestCoversFourSections is AC-24. Method: one edit inside each of
// the four sections changes the digest; an edit of Status, of the Choices
// subsection, of Files to Modify and of a later section leaves it as it was.
func TestDesignDigestCoversFourSections(t *testing.T) {
	base := specdesign.DesignDigest(completeSpecText)
	stales := map[string][2]string{
		"Task":                {"Render the widget in the surface.", "Render the gadget in the surface."},
		"Acceptance Criteria": {"the surface renders it |", "the surface refuses it |"},
		"Design documents":    {"| agrees | The surface renders |", "| departs | The surface renders |"},
		"Design presentation": {"The surface renders the widget.", "The widget renders itself."},
		"the presentation's alternatives": {"Rendering in the widget, which the decision forbids.",
			"Nothing set aside."},
	}
	for section, edit := range stales {
		changed := strings.Replace(completeSpecText, edit[0], edit[1], 1)
		if changed == completeSpecText {
			t.Fatalf("the %s edit did not apply", section)
		}
		if specdesign.DesignDigest(changed) == base {
			t.Errorf("an edit of %s left the digest unchanged", section)
		}
	}
	keeps := map[string][2]string{
		"Status":               {"| Status | design |", "| Status | ready |"},
		"Choices for Thomas":   {"### Choices for Thomas\n\nNone.", "### Choices for Thomas\n\nC-1: (a), Thomas, 2026-11-20."},
		"Files to Modify":      {"- render in the surface", "- render it in the surface"},
		"Implementation Steps": {"1. Render.", "1. Render, then test."},
	}
	for section, edit := range keeps {
		changed := strings.Replace(completeSpecText, edit[0], edit[1], 1)
		if changed == completeSpecText {
			t.Fatalf("the %s edit did not apply", section)
		}
		if specdesign.DesignDigest(changed) != base {
			t.Errorf("an edit of %s changed the digest", section)
		}
	}
}

// fourSectionDigest is the digest of a spec as it stood before ## Subsystems
// changed existed, computed here from each section's text rather than by the
// code under test: each heading, a zero byte, the section's text, a zero byte.
func fourSectionDigest(sections [4][2]string) string {
	hash := sha256.New()
	for _, section := range sections {
		for _, part := range section {
			hash.Write([]byte(part)) //nolint:errcheck // a hash never fails a write
			hash.Write([]byte{0})    //nolint:errcheck // a hash never fails a write
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// fixtureSection answers completeSpecText from the start of from up to, not
// including, to.
func fixtureSection(t *testing.T, from, to string) string {
	t.Helper()
	start := strings.Index(completeSpecText, from)
	end := strings.Index(completeSpecText, to)
	if start < 0 || end < start {
		t.Fatalf("the fixture holds no %q before %q", from, to)
	}
	return completeSpecText[start:end]
}

// TestDesignDigestCoversSubsystemsChanged pins the digest of the section the
// owed pages are derived from. Method: in a spec declaring its subsystems,
// moving the declared directory changes the digest, so the approval goes
// stale; the legacy widget spec, which has no such section, digests exactly
// as its four sections alone do, so no approval recorded before the section
// existed goes stale. Before the fix the moved directory left the digest as
// it was.
func TestDesignDigestCoversSubsystemsChanged(t *testing.T) {
	declared := strings.Replace(completeSpecText, "## Files to Modify\n- `"+widgetCode+"` - render in the surface\n",
		"## Subsystems changed\n- `internal/component/widget` - render in the surface\n", 1) // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	if declared == completeSpecText {
		t.Fatal("the fixture holds no Files to Modify section to declare as subsystems")
	}
	moved := strings.Replace(declared, "`internal/component/widget`", "`internal/component/gadget`", 1) // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	if specdesign.DesignDigest(moved) == specdesign.DesignDigest(declared) {
		t.Error("moving a declared directory left the digest unchanged, so the approval would not go stale")
	}
	legacy := fourSectionDigest([4][2]string{
		{"Task", fixtureSection(t, "## Task", "\n\n## Acceptance Criteria")},
		{"Acceptance Criteria", fixtureSection(t, "## Acceptance Criteria", "\n\n## Files to Modify")},
		{"Design documents", fixtureSection(t, "## Design documents", "\n\n## Design presentation")},
		{"Design presentation", fixtureSection(t, "## Design presentation", "\n\n### Choices for Thomas")},
	})
	if got := specdesign.DesignDigest(completeSpecText); got != legacy {
		t.Errorf("the legacy spec digests %s, want %s, the digest of its four sections alone", got, legacy)
	}
}
