// VALIDATES: `le spec design check spec <path>` refuses each way a spec's
// Design documents table and Design presentation fall short, and passes a
// spec that owes nothing
// (spec-design-needs-owner-approval, AC-14).
// PREVENTS: a design presented to Thomas with a linked page left out, a
// verdict quoting words its page does not hold, or no judge.
package specdesign_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/rfc"
	specdesign "github.com/ze-software/ze/internal/le/spec/design"
)

// The rows of the complete spec: its verdict on the widget page's decision
// row, which the page owes, and its agrees row on a section of the system door
// the design relies on, which the door, carrying no decision row, does not
// owe.
const (
	widgetPageRow = "| `" + widgetPage + "` | Design decisions | Design header of `" + widgetCode + "` | \"" + widgetDecision +
		"\" | agrees | The surface renders |\n"
	widgetDoorRow = "| `" + widgetDoor + "` | System door | every change | \"" + widgetDoorRule + "\" | agrees | The widget change reads it |\n"
	// silentDoorRow is the door row a spec written before a page with nothing
	// to say got no row carries: still accepted, and owed no read.
	silentDoorRow = "| `" + widgetDoor + "` | System door | every change | - | silent | The door names no rule on rendering |\n"
)

// completeSpecText is the widget spec with a row for the decision row its
// file owes, a row on the door section it relies on, the five presentation
// subsections, and nothing else missing: the check's clean case.
const completeSpecText = "# Spec: widget\n\n| Field | Value |\n|-------|-------|\n| Status | design |\n" +
	"| Priority | P2 |\n| Updated | 2026-11-19 |\n\n## Task\n\nRender the widget in the surface.\n\n" +
	"## Acceptance Criteria\n\n| AC ID | Input | Expected |\n|---|---|---|\n| AC-1 | a widget | the surface renders it |\n\n" +
	"## Files to Modify\n- `" + widgetCode + "` - render in the surface\n\n" +
	"## Design documents\n\n| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |\n" +
	"|---|---|---|---|---|---|\n" +
	widgetPageRow + widgetDoorRow + "\n" +
	"## Design presentation\n\n### What changes\n\nThe surface renders the widget.\n\n" +
	"### Before and after\n\nBefore: the widget renders text. After: the surface renders it.\n\n" +
	"### Alternatives set aside\n\nRendering in the widget, which the decision forbids.\n\n" +
	"### Documents departed from\n\nnone\n\n### Choices for Thomas\n\nNone.\n\n## Implementation Steps\n\n1. Render.\n"

// writeJudgeRecord writes the judge record of the widget spec for text, as
// the judge action spells it.
func writeJudgeRecord(t *testing.T, root, text, verdict string) {
	t.Helper()
	writeTree(t, root, map[string]string{judgedRecord: "Spec: spec-widget.md\nDigest: " + specdesign.DesignDigest(text) +
		"\nVerdict: " + verdict + "\nSentence: every verdict holds\nJudge: judge-session+judge-agent\nDate: 2026-11-20\n"})
}

// runCheck runs the check over the widget spec written as text.
func runCheck(t *testing.T, root, text string) (string, int) {
	t.Helper()
	writeTree(t, root, map[string]string{widgetSpec: text})
	var answer any
	var code int
	stderr := captureStderr(t, func() {
		answer, code = specdesign.Answer([]string{"check", "spec", widgetSpec})
	})
	return answerText(t, answer) + stderr, code
}

// TestDesignCheckJudgement is AC-14. Method: the complete widget spec with a
// current judge approval passes with "ready to present"; then one edit per
// problem the criterion names, each exiting 1 with a line naming the problem
// and the closing line naming the documents command.
func TestDesignCheckJudgement(t *testing.T) {
	root := widgetRoot(t)
	writeJudgeRecord(t, root, completeSpecText, "approve")
	text, code := runCheck(t, root, completeSpecText)
	if code != 0 {
		t.Fatalf("the complete spec answered %d, want 0:\n%s", code, text)
	}
	requireContains(t, "the clean check", text, "ready to present")

	modifiesPage := strings.Replace(completeSpecText, "render in the surface\n",
		"render in the surface\n- `"+widgetPage+"` - the page this spec changes\n", 1)
	cases := []struct {
		name   string
		text   string
		judged string
		want   string
	}{
		{"no Design documents section", cutBetween(completeSpecText, "## Design documents", "## Design presentation"), "", "has no ## Design documents section"},
		{"a page with a decision row given no row", strings.Replace(completeSpecText, widgetPageRow, "", 1), "", "is missing a row for 1 page"},
		{"a page the checkout does not hold", strings.Replace(completeSpecText, "| `"+widgetDoor+"` |", "| `ai/doors/other.md` |", 1), "", "ai/doors/other.md does not exist"}, // <!-- doc-links: ignore (the test replaces the door with an invented one) -->
		{"a verdict outside the three", strings.Replace(completeSpecText, "| agrees |", "| agree |", 1), "", "none of agrees, departs, silent"},
		{"a section the page does not hold", strings.Replace(completeSpecText, "| Design decisions |", "| Design choices |", 1), "", "holds no section"},
		{"a quote that is not verbatim", strings.Replace(completeSpecText, "\""+widgetDecision+"\" | agrees", "\"The widget renders text\" | agrees", 1), "", "not a verbatim span"},
		{"a door quote that is not verbatim", strings.Replace(completeSpecText, widgetDoorRule, "Every change skips this door.", 1), "", "not a verbatim span of " + widgetDoor},
		{"a silent row with no reason", strings.Replace(completeSpecText, widgetDoorRow,
			"| `"+widgetDoor+"` | System door | every change | - | silent | |\n", 1), "", "gives no reason"},
		{"a page the spec modifies marked silent", strings.Replace(modifiesPage, "| `"+widgetDoor+"` |",
			"| `"+widgetPage+"` | Wire format | modified | - | silent | nothing on rendering |\n| `"+widgetDoor+"` |", 1), "", "cannot be silent on it"},
		{"a decision row marked silent", strings.Replace(completeSpecText, "| agrees | The surface renders |", "| silent | The surface renders |", 1), "", "a decision row cannot be silent"},
		{"no What changes", strings.Replace(completeSpecText, "### What changes\n\nThe surface renders the widget.\n\n", "", 1), "", "has no ### What changes"},
		{"an empty Before and after", strings.Replace(completeSpecText, "Before: the widget renders text. After: the surface renders it.\n\n", "", 1), "", "### Before and after is empty"},
		{"no Alternatives set aside", strings.Replace(completeSpecText, "### Alternatives set aside", "### Alternatives", 1), "", "has no ### Alternatives set aside"},
		{"no Documents departed from", strings.Replace(completeSpecText, "### Documents departed from", "### Departures", 1), "", "has no ### Documents departed from"},
		{"no Choices for Thomas", strings.Replace(completeSpecText, "### Choices for Thomas", "### Choices", 1), "", "has no ### Choices for Thomas"},
		{"a departs page left unnamed", strings.Replace(completeSpecText, "| agrees | The surface renders |", "| departs | The surface renders |", 1), "", "does not name " + widgetPage},
		{"no judge record", completeSpecText, "none", "no judge has judged this design"},
		{"a judge record of another text", completeSpecText, "stale", "the judge judged another text"},
		{"a refusing judge", completeSpecText, "refuse", "the judge refused this design"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			switch tc.judged {
			case "":
				writeJudgeRecord(t, root, tc.text, "approve")
			case "none":
				requireRemoved(t, root, judgedRecord)
			case "stale":
				writeJudgeRecord(t, root, strings.Replace(tc.text, "Render the widget", "Render the gadget", 1), "approve")
			case "refuse":
				writeJudgeRecord(t, root, tc.text, "refuse")
			}
			text, code := runCheck(t, root, tc.text)
			if code != 1 {
				t.Fatalf("answered %d, want 1:\n%s", code, text)
			}
			requireContains(t, "the check", text, tc.want, "run ./le spec design documents spec "+widgetSpec+" to list the owed rows")
		})
	}
}

// TestDesignCheckOwesNoRowOnAPageWithNoDecision pins the owner's rule that a
// spec's design table carries a row only for documentation that says
// something about the change. Method: the system door is derived for the
// widget spec and carries no decision row; with its row removed, and with a
// silent row in its place, the spec passes with a current judge approval.
// Before the rule the check refused the spec missing a row for the door, so
// every spec carried a silent row for each page with nothing to say.
func TestDesignCheckOwesNoRowOnAPageWithNoDecision(t *testing.T) {
	root := widgetRoot(t)
	for name, row := range map[string]string{"no row on the door": "", "a silent row on the door": silentDoorRow} {
		t.Run(name, func(t *testing.T) {
			text := strings.Replace(completeSpecText, widgetDoorRow, row, 1)
			if text == completeSpecText {
				t.Fatal("the complete spec holds no door row to replace")
			}
			output, code := checkWithJudge(t, root, text)
			if code != 0 {
				t.Fatalf("answered %d, want 0:\n%s", code, output)
			}
			requireContains(t, "the clean check", output, "ready to present")
		})
	}
}

// TestDesignCheckDepartsQuotesTheDecisionWhole pins the one row that quotes a
// decision row whole. Method: the departing widget spec, whose decision row
// departs quoting its Decision cell whole, passes with a judge's approval;
// the same row citing the decision by a few of its words, which an agrees row
// may (TestDesignCheckOwesOneRowPerPage), exits 1 naming the row and the fix.
// Before the fix the few-word departure passed, so Thomas could approve a
// departure the decision-row gate would never find (Departure.names).
func TestDesignCheckDepartsQuotesTheDecisionWhole(t *testing.T) {
	root := widgetRoot(t)
	output, code := checkWithJudge(t, root, departingSpecText)
	if code != 0 {
		t.Fatalf("a departure quoting its Decision cell whole answered %d, want 0:\n%s", code, output)
	}
	cited := strings.Replace(departingSpecText, "\""+widgetDecision+"\" | departs", "\"answers data\" | departs", 1)
	if cited == departingSpecText {
		t.Fatal("the departing fixture holds no departs row quoting the widget decision")
	}
	output, code = checkWithJudge(t, root, cited)
	if code != 1 {
		t.Fatalf("a departure citing a few words answered %d, want 1:\n%s", code, output)
	}
	requireContains(t, "the check", output, "the departs row does not quote a Decision cell of "+widgetPage+" whole",
		"fix: quote the Decision cell of the row the design departs from, whole")
}

// The design check reports the first header it sees. Authors may separate
// subsequent verdicts with blank lines, including departures owed to Thomas.
func TestDesignCheckKeepsFirstHeaderErrorAndSeparatedDeparture(t *testing.T) {
	root := widgetRoot(t)
	const header = "| Document | Section |"
	spec := strings.Replace(completeSpecText, header, "| Obsolete columns |\n|---|\n\n"+header, 1)
	spec = strings.Replace(spec, "| `"+widgetPage+"` | Design decisions |", "\n| `"+widgetPage+"` | Design decisions |", 1)
	spec = strings.Replace(spec, "| agrees | The surface renders |", "| departs | The surface renders |", 1)
	writeJudgeRecord(t, root, spec, "approve")

	answer, code := runCheck(t, root, spec)
	if code != 1 {
		t.Fatalf("answered %d, want 1:\n%s", code, answer)
	}
	requireContains(t, "the design check", answer, "has the columns Obsolete columns; fix: write the columns Document, Section",
		"departs, and ### Documents departed from does not name "+widgetPage)

	departures := specdesign.Departures(spec)
	want := specdesign.Departure{Page: widgetPage, Section: "Design decisions", Statement: "\"" + widgetDecision + "\""}
	if len(departures) != 1 {
		t.Fatalf("the approval record reads %d departures, want 1", len(departures))
	}
	if departures[0] != want {
		t.Errorf("the approval record reads departures %v, want [%v]", departures, want)
	}
}

// cutBetween removes text from the line starting from up to the line starting
// to, keeping to.
func cutBetween(text, from, to string) string {
	start := strings.Index(text, from)
	end := strings.Index(text, to)
	if start < 0 || end < start {
		return text
	}
	return text[:start] + text[end:]
}

// The fact fixture: the widget page with a Facts section of one verified and
// one unverified fact, and a contract summary with one requirement line.
const (
	widgetVerifiedFact   = "The widget answers within one second"
	widgetUnverifiedFact = "The surface caches every answer"
	widgetFactsPageText  = widgetPageText + "\n## Facts\n\n| Fact | Source | Status | Date |\n|---|---|---|---|\n" +
		"| " + widgetVerifiedFact + " | " + widgetRecord + " | verified: timed in widget_test.go | 2026-11-28 |\n" +
		"| " + widgetUnverifiedFact + " | " + widgetRecord + " | unverified: a trace of the surface settles it | 2026-11-28 |\n"
	contractSummary     = "standards/rfc/short/onie-nos-interface.md"
	contractRequirement = "[ONIE-NOS-INTERFACE-x-1] [MUST] The installer exits 0 on success"
	contractSummaryText = "# ONIE NOS interface\n\n## Requirements\n\n- [ ] " + contractRequirement + "\n"
)

// withCitation is completeSpecText with one more Design documents row, before the
// door's.
func withCitation(row string) string {
	doorRow := "| `" + widgetDoor + "` |"
	return strings.Replace(completeSpecText, doorRow, row+doorRow, 1)
}

// factRowText is a Design documents row on the widget page's Facts section.
func factRowText(statement, verdict string) string {
	return "| `" + widgetPage + "` | Facts | relied on by the design | \"" + statement + "\" | " + verdict + " | The design rests on it |\n"
}

// contractRowText is a Design documents row on the contract summary.
func contractRowText(statement, verdict string) string {
	return "| `" + contractSummary + "` | Requirements | the installer | \"" + statement + "\" | " + verdict + " | Ze's installer obeys it |\n"
}

// checkWithJudge runs the check over text with a current judge approval of it.
func checkWithJudge(t *testing.T, root, text string) (string, int) {
	t.Helper()
	writeJudgeRecord(t, root, text, "approve")
	return runCheck(t, root, text)
}

// TestDesignCheckFactRows pins how a spec cites a fact. Method: over the
// widget page with a Facts section, a spec citing no fact passes (a fact owes
// no row), a spec quoting the verified fact whole with agrees passes, and an
// unverified fact passes once ### Choices for Thomas quotes it; departs,
// silent, a part of a Fact cell and an unverified fact left out of Choices
// each exit 1 naming the problem.
func TestDesignCheckFactRows(t *testing.T) {
	root := widgetRoot(t)
	writeTree(t, root, map[string]string{widgetPage: widgetFactsPageText})
	quotedChoice := strings.Replace(withCitation(factRowText(widgetUnverifiedFact, "agrees")), "### Choices for Thomas\n\nNone.\n",
		"### Choices for Thomas\n\nWhether the design may rest on this: "+widgetUnverifiedFact+". A trace of the surface settles it.\n", 1)
	for name, text := range map[string]string{
		"a spec citing no fact":                completeSpecText,
		"the verified fact, whole, agreed":     withCitation(factRowText(widgetVerifiedFact, "agrees")),
		"an unverified fact quoted in Choices": quotedChoice,
	} {
		t.Run(name, func(t *testing.T) {
			text, code := checkWithJudge(t, root, text)
			if code != 0 {
				t.Fatalf("answered %d, want 0:\n%s", code, text)
			}
			requireContains(t, "the clean check", text, "ready to present")
		})
	}
	for _, tc := range []struct {
		name string
		text string
		want string
	}{
		{"a fact row that departs", withCitation(factRowText(widgetVerifiedFact, "departs")), "a fact row cannot depart"},
		{"a silent fact row", withCitation(factRowText(widgetVerifiedFact, "silent")), "a fact row cannot be silent"},
		{"a part of a Fact cell", withCitation(factRowText("The widget answers", "agrees")), "is not one Fact cell"},
		{"an unverified fact left out of Choices", withCitation(factRowText(widgetUnverifiedFact, "agrees")), "does not quote it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, code := checkWithJudge(t, root, tc.text)
			if code != 1 {
				t.Fatalf("answered %d, want 1:\n%s", code, text)
			}
			requireContains(t, "the check", text, tc.want, "run ./le spec design documents spec "+widgetSpec+" to list the owed rows")
		})
	}
}

// TestDesignCheckContractRows pins how a spec cites a contract requirement.
// Method: a row on the summary quoting the checklist line from its id passes;
// a quote with no id and a silent row each exit 1 naming the problem. The id
// the refusal names is rfc.Prefix's, which the check's copy must match.
func TestDesignCheckContractRows(t *testing.T) {
	root := widgetRoot(t)
	writeTree(t, root, map[string]string{contractSummary: contractSummaryText})
	text, code := checkWithJudge(t, root, withCitation(contractRowText(contractRequirement, "agrees")))
	if code != 0 {
		t.Fatalf("the requirement quoted from its id answered %d, want 0:\n%s", code, text)
	}
	for _, tc := range []struct {
		name string
		text string
		want string
	}{
		{"a quote with no id", withCitation(contractRowText("The installer exits 0 on success", "agrees")), "does not open with a requirement id [" + rfc.Prefix("onie-nos-interface") + "-"},
		{"a silent contract row", withCitation(contractRowText(contractRequirement, "silent")), "a contract row cannot be silent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, code := checkWithJudge(t, root, tc.text)
			if code != 1 {
				t.Fatalf("answered %d, want 1:\n%s", code, text)
			}
			requireContains(t, "the check", text, tc.want)
		})
	}
}

// requireRemoved removes path under root, which may not exist.
func requireRemoved(t *testing.T, root, path string) {
	t.Helper()
	err := os.Remove(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
