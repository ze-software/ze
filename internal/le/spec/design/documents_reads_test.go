// VALIDATES: `le spec design documents spec <path>` prints, before any
// verdict, every door and section the judge action requires read, each with
// the exact Read offset and limit the judge's refusal would print, in the
// read tool's terms of the harness it runs under.
// PREVENTS: the judge defect met on 2026-11-29: only the judge action, and
// only once a verdict was submitted, printed the ranges, so a judge read about
// twenty sections at ranges of its own guessing, was refused for "not read 20
// section(s)", and another submitted a placeholder reason to obtain the list
// and had that placeholder recorded as its verdict.
package specdesign_test

import (
	"strings"
	"testing"

	specdesign "github.com/ze-software/ze/internal/le/spec/design"
)

// widgetDecisionsRead is the Read that records the widget page's Design
// decisions section: its heading is line 5 and the heading that ends it,
// "## Wire format", is line 11, so 7 lines from offset 5.
const widgetDecisionsRead = widgetPage + ", Design decisions: Read it with offset 5 and limit 7"

// documentsText runs the documents action over the widget spec and answers
// its text for a person and its published JSON.
func documentsText(t *testing.T) (person, published string) {
	t.Helper()
	answer, code := specdesign.Answer([]string{"documents", "spec", widgetSpec})
	if code != 0 {
		t.Fatalf("documents answered (%#v, %d), want exit 0", answer, code)
	}
	text, isText := answer.(interface{ Text() string })
	if !isText {
		t.Fatalf("the documents answer %T has no text for a person", answer)
	}
	return text.Text(), answerText(t, answer)
}

// TestDesignDocumentsListTheJudgesReads is the fix. Method: over the complete
// widget spec, whose table names the widget page's Design decisions and the
// system door, an agent that has read nothing runs documents: it exits 0,
// writes no judge record, and lists the section with offset 5 and limit 7 and
// the door as a whole read, in the text and in the JSON. The same agent then
// runs the judge action, which refuses; every read line it prints is a line
// documents printed, so the two cannot drift.
func TestDesignDocumentsListTheJudgesReads(t *testing.T) {
	root := widgetRoot(t)
	writeTree(t, root, map[string]string{widgetSpec: completeSpecText})
	useJudge(t, "judge-agent")

	person, published := documentsText(t)
	requireContains(t, "the documents text", person, widgetDecisionsRead, widgetDoor+": Read the whole door",
		"2 reads the judge owes before any verdict")
	requireContains(t, "the documents JSON", published, `"reads":`, `"section":"Design decisions"`,
		`"offset":5,"limit":7`, `"whole":true`)
	requireAbsent(t, root, judgedRecord)

	refusal, code := runJudge(t, "refuse", "the widget renders text the page forbids")
	if code != 2 {
		t.Fatalf("a judge with no read answered %d, want 2:\n%s", code, refusal)
	}
	advised := 0
	for line := range strings.SplitSeq(refusal, "\n") {
		if !strings.HasPrefix(line, "  - ") {
			continue
		}
		advised++
		if !strings.Contains(person, line+"\n") {
			t.Errorf("the judge refusal advises %q, which documents did not print:\n%s", line, person)
		}
	}
	if advised != 2 {
		t.Errorf("the judge refusal advised %d reads, want 2:\n%s", advised, refusal)
	}
}

// TestDesignDocumentsOweTheDecisionsOfAPageRowedElsewhere pins that the judge
// reads the Design decisions section of every derived page with a decision
// row, whatever section the table's row on the page names. Method: the widget
// spec's only row on the widget page names its Wire format section; documents
// lists the Design decisions read beside the Wire format read and the door,
// and the judge action, run by an agent that read nothing, refuses advising
// it. Before the fix one row on another section of the page satisfied the
// check and the judge owed the decisions no read.
func TestDesignDocumentsOweTheDecisionsOfAPageRowedElsewhere(t *testing.T) {
	root := widgetRoot(t)
	decisionsRow := "| `" + widgetPage + "` | Design decisions | Design header of `" + widgetCode + "` | \"" + widgetDecision +
		"\" | agrees | The surface renders |\n"
	text := strings.Replace(completeSpecText, decisionsRow, wireRow, 1)
	if text == completeSpecText {
		t.Fatal("the complete spec holds no Design decisions row to replace")
	}
	writeTree(t, root, map[string]string{widgetSpec: text})
	useJudge(t, "judge-agent")

	person, published := documentsText(t)
	requireContains(t, "the documents text", person, widgetDecisionsRead, widgetPage+", Wire format: ",
		"3 reads the judge owes before any verdict")
	requireContains(t, "the documents JSON", published, `"section":"Design decisions"`, `"section":"Wire format"`)

	refusal, code := runJudge(t, "refuse", "the widget renders text the page forbids")
	if code != 2 {
		t.Fatalf("a judge with no read answered %d, want 2:\n%s", code, refusal)
	}
	requireContains(t, "the judge refusal", refusal, widgetDecisionsRead)
}

// TestDesignDocumentsAdviseReadFileUnderAntigravity pins the other harness:
// with an Antigravity conversation and no ZE_AGENT_ID, documents advises the
// section as read_file's StartLine and EndLine, lines 5 to 11.
func TestDesignDocumentsAdviseReadFileUnderAntigravity(t *testing.T) {
	root := widgetRoot(t)
	writeTree(t, root, map[string]string{widgetSpec: completeSpecText})
	useAntigravity(t, t.TempDir(), agyConvID)

	person, _ := documentsText(t)
	requireContains(t, "the documents text", person,
		widgetPage+", Design decisions: read_file with StartLine 5 and EndLine 11")
}

// TestDesignDocumentsSayWhenNoTableNamesARead pins the answer for a spec with
// no Design documents section yet: no read is listed, and the text says why
// rather than reading as a judge that owes nothing.
func TestDesignDocumentsSayWhenNoTableNamesARead(t *testing.T) {
	root := widgetRoot(t)
	noTable, _, _ := strings.Cut(widgetSpecText, "## Design documents")
	writeTree(t, root, map[string]string{widgetSpec: noTable})

	person, published := documentsText(t)
	requireContains(t, "the documents text", person, "the spec has no ## Design documents section yet")
	requireContains(t, "the documents JSON", published, `"table":false`, `"reads":[]`)
}
