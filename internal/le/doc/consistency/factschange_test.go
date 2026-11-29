// VALIDATES: `./le commit create` refuses a commit that adds a malformed fact
// row, changes a row into a malformed one, or adds a shape problem to a Facts
// section, and accepts a commit that changes or removes a well-formed row.
// PREVENTS: a fact recorded with a source nobody can follow, and an owner gate
// on a fact, which whoever holds new evidence corrects.
package docconsistency

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// factRowsCheck answers the registered change-set check that judges fact rows,
// by its name, so the test runs what `./le commit create` runs.
func factRowsCheck(t *testing.T) changecheck.Check {
	t.Helper()
	for _, check := range changecheck.Registered() {
		if check.Name == factsCheckName {
			return check
		}
	}
	t.Fatalf("no change-set check named %q is registered", factsCheckName)
	return changecheck.Check{}
}

// factsChange is a commit carrying the facts fixture page, before and after.
func factsChange(root, before, after string) changecheck.Change {
	side := func(text string) changecheck.Side {
		return func(path string) (string, bool, error) {
			if path != factsPage {
				return "", false, nil
			}
			return text, true, nil
		}
	}
	return changecheck.Change{Root: root, Paths: []string{factsPage}, Before: side(before), After: side(after)}
}

// judgeFacts runs check over the change and fails the test when it cannot
// judge.
func judgeFacts(t *testing.T, check changecheck.Check, change changecheck.Change) string {
	t.Helper()
	refusal, err := check.Judge(change)
	if err != nil {
		t.Fatalf("the check could not judge: %v", err)
	}
	return refusal
}

// TestCommitRefusesMalformedAddedFactRow is the commit half of the Facts page
// format. Method: judge a commit that adds a row with no Source, one that
// rewrites the Date of a row into a malformed one, and one that adds an empty
// section; each is refused naming the page and what is wrong. A commit that
// edits the page elsewhere and leaves a malformed row alone is accepted.
func TestCommitRefusesMalformedAddedFactRow(t *testing.T) {
	root := t.TempDir()
	writeDecisionsTree(t, root, map[string]string{factsRecord: "package appliance\n"})
	check := factRowsCheck(t)
	malformed := factWith("The board has two management ports", "", "unverified: the unit settles it", "2026-11-28")

	refusal := judgeFacts(t, check, factsChange(root, factsPageWith(factRow), factsPageWith(factRow+malformed)))
	for _, want := range []string{factsPage, "row 2", "Source", "./le doc consistency"} {
		if !strings.Contains(refusal, want) {
			t.Errorf("the refusal of an added row with no Source does not name %q: %q", want, refusal)
		}
	}

	misdated := strings.Replace(factRow, "2026-11-28", "28/11/2026", 1)
	refusal = judgeFacts(t, check, factsChange(root, factsPageWith(factRow), factsPageWith(misdated)))
	for _, want := range []string{factsPage, "Date", "YYYY-MM-DD"} {
		if !strings.Contains(refusal, want) {
			t.Errorf("the refusal of a row changed to a malformed Date does not name %q: %q", want, refusal)
		}
	}

	refusal = judgeFacts(t, check, factsChange(root, "# Board\n", factsPageWith("")))
	for _, want := range []string{factsPage, "holds no fact row"} {
		if !strings.Contains(refusal, want) {
			t.Errorf("the refusal of an added empty section does not name %q: %q", want, refusal)
		}
	}

	held := factsPageWith(malformed)
	if refusal := judgeFacts(t, check, factsChange(root, held, strings.Replace(held, "None.", "None at all.", 1))); refusal != "" {
		t.Errorf("a commit that leaves a malformed row alone was refused: %q", refusal)
	}

	const spec = "plan/release/fixes/spec-board.md"
	outside := changecheck.Change{Root: root, Paths: []string{spec},
		Before: func(string) (string, bool, error) { return "", false, nil },
		After:  func(string) (string, bool, error) { return factsPageWith(malformed), true, nil }}
	if refusal := judgeFacts(t, check, outside); refusal != "" {
		t.Errorf("a ## Facts section outside docs/ was judged as the page format's: %q", refusal)
	}
}

// TestCommitAcceptsChangedAndRemovedFactRows pins that a fact has no owner
// gate. Method: judge a commit that corrects a well-formed row, one that
// removes a row, one that removes the section and one that deletes the page;
// none is refused.
func TestCommitAcceptsChangedAndRemovedFactRows(t *testing.T) {
	root := t.TempDir()
	writeDecisionsTree(t, root, map[string]string{factsRecord: "package appliance\n"})
	check := factRowsCheck(t)
	second := factWith("The board has two management ports", factsRecord, "unverified: the unit settles it", "2026-11-28")
	corrected := strings.Replace(strings.Replace(factRow, "legacy BIOS", "UEFI", 1), "2026-11-28", "2026-11-29", 1)

	for label, after := range map[string]string{
		"corrected":       factsPageWith(corrected + second),
		"a row removed":   factsPageWith(factRow),
		"section removed": "# Board\n\n## Wire format\n\nNone.\n",
	} {
		if refusal := judgeFacts(t, check, factsChange(root, factsPageWith(factRow+second), after)); refusal != "" {
			t.Errorf("%s: a commit was refused: %q", label, refusal)
		}
	}

	deleted := factsChange(root, factsPageWith(factRow+second), "")
	deleted.Paths, deleted.Removed = nil, []string{factsPage}
	if refusal := judgeFacts(t, check, deleted); refusal != "" {
		t.Errorf("a commit that deletes the page was refused: %q", refusal)
	}
}
