// VALIDATES: a spec that declares the directories it changes under
// ## Subsystems changed owes the pages and decision rows the tracked source
// files under them owe, through the one derivation an older spec's file
// bullets take; the check asks for a uniquely matching verdict row per owed
// decision row (an agrees row may cite a short unique span); the carry accepts
// an added decision row on an owed page only.
// PREVENTS: a spec written from the current template owing nothing because it
// names no file, a derived decision row left without a verdict on a page the
// table already names, and an approval carried over a row on a page the spec
// does not owe.
package specdesign_test

import (
	"encoding/json"
	"strings"
	"testing"

	specdesign "github.com/ze-software/ze/internal/le/spec/design"
	"github.com/ze-software/ze/internal/le/spec/design/designtest"
)

// The second file of the widget package, whose header names a second design
// page with a decision row of its own.
const (
	renderCode     = "internal/component/widget/render.go"
	renderPage     = "docs/architecture/render.md"
	renderDecision = "The surface owns every rendering"
	renderPageText = "# Render\n\n## Design decisions\n\n| Decision | It forbids | Source | Date |\n|---|---|---|---|\n" +
		"| " + renderDecision + " | A widget that renders | " + widgetRecord + " | 2026-11-25 |\n"
	dirsSpec = "plan/release/fixes/spec-widget-dirs.md"
)

// owedRows is the part of the documents answer a spec owes: its pages and
// decision rows, without the spec's own path.
type owedRows struct {
	Pages     json.RawMessage `json:"pages"`
	Decisions json.RawMessage `json:"decisions"`
}

// documentsOf runs `documents` over spec and answers the rows it owes.
func documentsOf(t *testing.T, spec string) owedRows {
	t.Helper()
	answer, code := specdesign.Answer([]string{"documents", "spec", spec})
	if code != 0 {
		t.Fatalf("documents %s answered (%#v, %d), want exit 0", spec, answer, code)
	}
	var rows owedRows
	if err := json.Unmarshal([]byte(answerText(t, answer)), &rows); err != nil {
		t.Fatalf("the documents answer of %s does not read back: %v", spec, err)
	}
	return rows
}

// trackedWidgetRoot is the widget checkout made a repository whose index
// holds paths.
func trackedWidgetRoot(t *testing.T, paths ...string) string {
	t.Helper()
	root := widgetRoot(t)
	gitInit(t, root)
	if err := designtest.Git(root, append([]string{"add", "--"}, paths...)...); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestDesignDocumentsDeclaredDirectoryOwesWhatItsFilesOwe pins the one
// derivation. Method: the widget package holds two tracked files whose
// headers name two pages, and an untracked file naming a third; a spec that
// declares the package directory owes exactly the pages and decision rows of
// the spec that names the two tracked files, and nothing of the untracked one.
func TestDesignDocumentsDeclaredDirectoryOwesWhatItsFilesOwe(t *testing.T) {
	const untrackedPage = "docs/architecture/untracked.md"
	root := trackedWidgetRoot(t, widgetCode)
	codeBullet := "- `" + widgetCode + "` - render in the surface\n"
	writeTree(t, root, map[string]string{
		renderCode:                           "// Design: " + renderPage + " -- rendering\n\npackage widget\n",
		renderPage:                           renderPageText,
		"internal/component/widget/draft.go": "// Design: " + untrackedPage + " -- another session's draft\n\npackage widget\n",
		untrackedPage: "# Untracked\n\n## Design decisions\n\n| Decision | It forbids | Source | Date |\n|---|---|---|---|\n" +
			"| A draft decision | Nothing | " + widgetRecord + " | 2026-11-26 |\n",
		// The files in the order git lists them, so the two answers compare
		// as written.
		widgetSpec: strings.Replace(widgetSpecText, codeBullet, "- `"+renderCode+"` - render\n"+codeBullet, 1),
		dirsSpec: strings.Replace(widgetSpecText, "## Files to Modify\n"+codeBullet,
			"## Subsystems changed\n- `internal/component/widget/` - render in the surface\n", 1), // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	})
	if err := designtest.Git(root, "add", "--", renderCode); err != nil {
		t.Fatal(err)
	}
	named, declared := documentsOf(t, widgetSpec), documentsOf(t, dirsSpec)
	if string(declared.Pages) != string(named.Pages) {
		t.Errorf("the declared directory owes the pages\n%s\nwhere its files owe\n%s", declared.Pages, named.Pages)
	}
	if string(declared.Decisions) != string(named.Decisions) {
		t.Errorf("the declared directory owes the decisions\n%s\nwhere its files owe\n%s", declared.Decisions, named.Decisions)
	}
	requireContains(t, "the owed decisions", string(declared.Decisions), widgetDecision, renderDecision)
	if strings.Contains(string(declared.Pages), untrackedPage) {
		t.Errorf("the declared directory owes %s, which only an untracked file names:\n%s", untrackedPage, declared.Pages)
	}
}

// TestDesignDocumentsAbsentDirectoryOwesItsDoorOnly pins the directory a
// change creates. Method: a spec declares internal/component/gadget, under
// which the checkout tracks nothing, beside a door whose base is
// internal/component; it owes the system door and that door, and no page or
// decision row.
func TestDesignDocumentsAbsentDirectoryOwesItsDoorOnly(t *testing.T) {
	const componentDoor = "ai/doors/component.md"
	root := trackedWidgetRoot(t, widgetCode)
	writeTree(t, root, map[string]string{
		componentDoor: "# Component door\n\n<!-- door-base: internal/component -->\n",
		dirsSpec: strings.Replace(widgetSpecText, "## Files to Modify\n- `"+widgetCode+"` - render in the surface\n",
			"## Subsystems changed\n- `internal/component/gadget` - the new gadget\n", 1), // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	})
	rows := documentsOf(t, dirsSpec)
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
	if strings.Join(documents, " ") != widgetDoor+" "+componentDoor {
		t.Errorf("the absent directory owes %q, want the system door and %s only", documents, componentDoor)
	}
	if string(rows.Decisions) != "null" {
		t.Errorf("the absent directory owes the decisions %s, want none", rows.Decisions)
	}
}

// TestDesignDocumentsDeclaredDocsDirectoryModifiesItsPages pins that a page
// under a declared directory is a page the spec changes. Method: a spec
// declaring the widget package and docs/architecture, under which git tracks
// the widget page, owes that page as one it modifies, and a silent row on its
// Wire format section exits 1 refusing the silence, as it does for a page
// Files to Modify names. Before the fix only Files to Modify listed modified
// pages and .md files were not read under a declared directory, so the
// silent row passed.
func TestDesignDocumentsDeclaredDocsDirectoryModifiesItsPages(t *testing.T) {
	root := trackedWidgetRoot(t, widgetCode, widgetPage)
	declared := strings.Replace(completeSpecText, "## Files to Modify\n- `"+widgetCode+"` - render in the surface\n",
		"## Subsystems changed\n- `internal/component/widget` - render in the surface\n- `docs/architecture` - the widget page\n", 1) // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	if declared == completeSpecText {
		t.Fatal("the complete spec holds no Files to Modify section to declare as subsystems")
	}
	writeTree(t, root, map[string]string{widgetSpec: declared})
	rows := documentsOf(t, widgetSpec)
	requireContains(t, "the owed pages", string(rows.Pages), `"document":"`+widgetPage+`"`, "a page this spec modifies")

	silent := strings.Replace(declared, "| `"+widgetDoor+"` |",
		"| `"+widgetPage+"` | Wire format | modified | - | silent | nothing on rendering |\n| `"+widgetDoor+"` |", 1)
	output, code := checkWithJudge(t, root, silent)
	if code != 1 {
		t.Fatalf("a silent row on a page under a declared directory answered %d, want 1:\n%s", code, output)
	}
	requireContains(t, "the check", output, "the spec modifies "+widgetPage+", so it cannot be silent on it")
}

// TestDesignDocumentsTableFileSectionOwesWhatItsBulletsOwe pins the older
// specs that write Files to Modify as a table. Method: the widget spec with
// its file bullet rewritten as a table row, beside a row naming the widget
// page, owes the pages and decision rows the bullet spec owes, and a silent
// row on that page is refused as on a page the spec modifies. Before the fix
// a table row named no file, so the table spec owed only the system door.
func TestDesignDocumentsTableFileSectionOwesWhatItsBulletsOwe(t *testing.T) {
	root := widgetRoot(t)
	bullet := "## Files to Modify\n- `" + widgetCode + "` - render in the surface\n"
	table := strings.Replace(completeSpecText, bullet, "## Files to Modify\n\n| File | Change |\n|------|--------|\n"+
		"| `"+widgetCode+"` | render in the surface |\n| `"+widgetPage+"` | the page this spec changes |\n", 1)
	if table == completeSpecText {
		t.Fatal("the complete spec holds no file bullet to rewrite as a table")
	}
	listed := strings.Replace(completeSpecText, bullet, bullet+"- `"+widgetPage+"` - the page this spec changes\n", 1)
	writeTree(t, root, map[string]string{widgetSpec: listed})
	named := documentsOf(t, widgetSpec)
	writeTree(t, root, map[string]string{widgetSpec: table})
	tabled := documentsOf(t, widgetSpec)
	if string(tabled.Pages) != string(named.Pages) {
		t.Errorf("the table owes the pages\n%s\nwhere the bullets owe\n%s", tabled.Pages, named.Pages)
	}
	if string(tabled.Decisions) != string(named.Decisions) {
		t.Errorf("the table owes the decisions\n%s\nwhere the bullets owe\n%s", tabled.Decisions, named.Decisions)
	}
	silent := strings.Replace(table, "| `"+widgetDoor+"` |",
		"| `"+widgetPage+"` | Wire format | modified | - | silent | nothing on rendering |\n| `"+widgetDoor+"` |", 1)
	output, code := checkWithJudge(t, root, silent)
	if code != 1 {
		t.Fatalf("a silent row on a page the table names answered %d, want 1:\n%s", code, output)
	}
	requireContains(t, "the check", output, "the spec modifies "+widgetPage+", so it cannot be silent on it")
}

// TestDesignCheckOwesOneRowPerPage pins that the check holds every decision
// row on a derived page to a uniquely matching verdict row, while allowing an
// agrees row to cite its decision row by a short unique span rather than its
// whole Decision cell. Method: the widget page carries two decision rows; the
// complete spec's one row on it, and a row citing the first decision by a few
// of its words, each exit 1 naming the missing second decision; adding a row
// citing a short snippet of the second decision makes both pass with a current
// judge approval. A table with no row on the page still exits 1 listing both
// decisions under it.
func TestDesignCheckOwesOneRowPerPage(t *testing.T) {
	root := widgetRoot(t)
	writeTree(t, root, map[string]string{widgetPage: pageWithSecondDecision})
	cited := strings.Replace(completeSpecText, "\""+widgetDecision+"\" | agrees", "\"answers data\" | agrees", 1)
	for name, text := range map[string]string{
		"one row quoting one of two decisions":         completeSpecText,
		"a row citing a few words of one decision row": cited,
	} {
		t.Run("missing second decision: "+name, func(t *testing.T) {
			output, code := checkWithJudge(t, root, text)
			if code != 1 {
				t.Fatalf("answered %d, want 1:\n%s", code, output)
			}
			requireContains(t, "the check", output, "is missing a verdict for 1 decision row", secondDecision)
		})
	}
	citedSecondRow := "| `" + widgetPage + "` | Design decisions | Decision of 2026-11-24 | \"keeps no cache\" | agrees | No cache is added |\n"
	for name, text := range map[string]string{
		"whole first plus short second": withRow(completeSpecText, citedSecondRow),
		"short first plus short second": withRow(cited, citedSecondRow),
	} {
		t.Run("both decisions covered: "+name, func(t *testing.T) {
			output, code := checkWithJudge(t, root, text)
			if code != 0 {
				t.Fatalf("answered %d, want 0:\n%s", code, output)
			}
			requireContains(t, "the clean check", output, "ready to present")
		})
	}
	pageRow := "| `" + widgetPage + "` | Design decisions | Design header of `" + widgetCode + "` | \"" + widgetDecision +
		"\" | agrees | The surface renders |\n"
	output, code := checkWithJudge(t, root, strings.Replace(completeSpecText, pageRow, "", 1))
	if code != 1 {
		t.Fatalf("a table with no row on the page answered %d, want 1:\n%s", code, output)
	}
	requireContains(t, "the check", output, "is missing a row for 1 page",
		widgetPage+", Design decisions, decision of 2026-08-21", widgetDecision,
		widgetPage+", Design decisions, decision of 2026-11-24", secondDecision)
}

// TestCarryAcceptsAnAddedRowOnAnOwedPageOnly pins the carry's added-row rule.
// Method: from a history carrying Thomas's approval, the widget page gains a
// decision; a row added on it that cites the row by a few of its words, not
// its whole Decision cell, carries, and a decision row added on a page the
// spec does not owe is refused by name.
func TestCarryAcceptsAnAddedRowOnAnOwedPageOnly(t *testing.T) {
	const otherPage = "docs/architecture/other.md"
	citedRow := "| `" + widgetPage + "` | Design decisions | Decision of 2026-11-24 | \"keeps no cache\" | agrees | No cache is added |\n"
	otherRow := "| `" + otherPage + "` | Design decisions | not derived | \"The other keeps state\" | agrees | Nothing changes |\n"
	for _, tc := range []struct {
		name string
		text string
		code int
		want string
	}{
		{"a row citing a decision of an owed page", withRow(carryBaseText, citedRow), 0, `"rows-added":1`},
		{"a row on a page the spec does not owe", withRow(withRow(carryBaseText, citedRow), otherRow), 2, "a page ./le spec design documents does not derive for this spec"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := approvedRoot(t)
			writeTree(t, root, map[string]string{
				widgetPage: pageWithSecondDecision,
				otherPage: "# Other\n\n## Design decisions\n\n| Decision | It forbids | Source | Date |\n|---|---|---|---|\n" +
					"| The other keeps state | Nothing | " + widgetRecord + " | 2026-11-24 |\n",
			})
			writeJudgeRecord(t, root, tc.text, "approve")
			output, code := runCarry(t, root, tc.text)
			if code != tc.code {
				t.Fatalf("carry answered %d, want %d:\n%s", code, tc.code, output)
			}
			requireContains(t, "the carry output", output, tc.want)
		})
	}
}
