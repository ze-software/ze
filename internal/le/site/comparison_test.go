// Design: website/AI.md -- comparison inputs, review dates and downloads.
package site

import (
	"encoding/csv"
	"strings"
	"testing"
	"time"
)

const comparisonFixture = `{
 "reviewed":"2026-12-21",
 "products":{"ze":{"name":"Ze","version":"abc123","reference":"manual"}},
 "sources":{"manual":"https://example.org/guide"},
 "tables":[{"id":"security","title":"Security","heading":"Feature","products":["ze"],
 "rows":[{"feature":"Transport","cells":{"ze":{"status":"Yes","qualification":"Linux, with A | B","source":"manual","reviewed":"2025-12-20"}}}]}]}`

const comparisonTemplate = "# BGP\n\nThe lead.\n\n<!-- comparison:review -->\n\n<!-- comparison:security -->"

// comparisonFixtureOutput is a comparison whose only page is its entry.
type comparisonFixtureOutput struct {
	comparisonOutput
	markdown string
}

func expandComparisonFixture(snapshot siteFactSnapshot, input string, now time.Time) (comparisonFixtureOutput, error) {
	page := sitePage{Source: "bgp.md", Dest: "compare/bgp/index.html", Comparison: comparisonBGP}
	got, err := snapshot.expandComparison([]byte(input), []comparisonSource{{page: page, text: comparisonTemplate}}, []sitePage{page}, now)
	if err != nil {
		return comparisonFixtureOutput{}, err
	}
	return comparisonFixtureOutput{comparisonOutput: got, markdown: got.views[page.Dest].markdown}, nil
}

// VALIDATES: a dated inconclusive finding keeps its explanation, date and
// ordered evidence through the Markdown, HTML and CSV paths.
func TestComparisonExplanation(t *testing.T) {
	input := strings.Replace(comparisonFixture, `"sources":{`, `"sources":{"more":"https://example.org/more",`, 1)
	input = strings.Replace(input, `"status":"Yes"`, `"status":"Unclear","explanation":"Check <ports> & A | B","references":["more"]`, 1)
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	got, err := expandComparisonFixture(siteFactSnapshot{}, input, now)
	if err != nil {
		t.Fatal(err)
	}
	body, _, err := renderMarkdown([]byte(got.markdown))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Unclear. Linux, with A | B", `<details class="comparison-evidence">`,
		`<summary aria-label="Evidence for Ze, Transport">`, "Check &lt;ports&gt; &amp; A | B",
		"Reviewed 2025-12-20", `href="https://example.org/guide"`, `href="https://example.org/more"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
	mirror, err := htmlToMarkdown(body, "https://example.org/compare/")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Reviewed 2025-12-20", "https://example.org/guide", "https://example.org/more"} {
		if !strings.Contains(mirror, want) {
			t.Errorf("missing %q in %s", want, mirror)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(got.csv)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected one record, got %v", rows)
	}
	if len(rows[0]) != 18 {
		t.Fatalf("unexpected comparison fields %v", rows[0])
	}
	if rows[1][15] != "Check <ports> & A | B" {
		t.Errorf("unexpected explanation %q", rows[1][15])
	}
	if rows[1][16] != `["https://example.org/guide","https://example.org/more"]` {
		t.Errorf("unexpected source order %q", rows[1][16])
	}
}

// VALIDATES: a finding with a source and no explanation still shows the
// button, its review date and its link, once, in the page and in the mirror.
// PREVENTS: a bare Yes that a reader cannot check, and a descriptive finding
// that links its source twice.
func TestComparisonSourceReachesEveryFinding(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	for status, text := range map[string]string{
		"Yes": "Yes, Linux", "No": "No, Linux", "Partial": "Partial, Linux",
		"Detail": "Linux", "Evidence": "Linux",
	} {
		input := strings.Replace(comparisonFixture, `"status":"Yes","qualification":"Linux, with A | B"`,
			`"status":"`+status+`","qualification":"Linux"`, 1)
		got, err := expandComparisonFixture(siteFactSnapshot{}, input, now)
		if err != nil {
			t.Fatal(err)
		}
		body, _, err := renderMarkdown([]byte(got.markdown))
		if err != nil {
			t.Fatal(err)
		}
		const button = `<details class="comparison-evidence"><summary aria-label="Evidence for Ze, Transport">`
		const link = `<a href="https://example.org/guide">Source. Reviewed 2025-12-20</a>`
		if !strings.Contains(body, text+" "+button) {
			t.Errorf("%s has no evidence button in %s", status, body)
		}
		if !strings.Contains(body, link) {
			t.Errorf("%s has no dated source link in %s", status, body)
		}
		if links := strings.Count(body, "https://example.org/guide"); links != 1 {
			t.Errorf("%s links its source %d times, want 1", status, links)
		}
		mirror, err := htmlToMarkdown(body, "https://example.org/compare/")
		if err != nil {
			t.Fatal(err)
		}
		if want := text + " [Source. Reviewed 2025-12-20](https://example.org/guide)"; !strings.Contains(mirror, want) {
			t.Errorf("missing %q in %s", want, mirror)
		}
	}
}

// VALIDATES: a finding outside a product's role explains why, and keeps the
// N/A color with the button beside it.
func TestComparisonExplainsNotApplicable(t *testing.T) {
	input := strings.Replace(comparisonFixture,
		`"status":"Yes","qualification":"Linux, with A | B","source":"manual","reviewed":"2025-12-20"`,
		`"status":"N/A","explanation":"The program holds no kernel routes."`, 1)
	got, err := expandComparisonFixture(siteFactSnapshot{}, input, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	body, _, err := renderMarkdown([]byte(got.markdown))
	if err != nil {
		t.Fatal(err)
	}
	body = colorCodeCells(body)
	for _, want := range []string{
		`<td class="cell-na">N/A <details class="comparison-evidence">`,
		`<span class="comparison-note">The program holds no kernel routes.</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
}

// PREVENTS: publishing a cell that gives its reader neither a source nor a
// reason. Every status is held to the same rule.
func TestComparisonRefusesAnUnexplainedCell(t *testing.T) {
	for _, cell := range []string{
		`"status":"N/A"`, `"status":"Not checked"`, `"status":"Unclear"`,
		`"status":"Yes","carried":true`, `"status":"Evidence","qualification":"Linux"`,
		`"status":"N/A","explanation":" "`,
	} {
		input := strings.Replace(comparisonFixture,
			`"status":"Yes","qualification":"Linux, with A | B","source":"manual","reviewed":"2025-12-20"`, cell, 1)
		_, err := expandComparisonFixture(siteFactSnapshot{}, input, time.Time{})
		if err == nil {
			t.Errorf("accepted %s", cell)
			continue
		}
		if !strings.Contains(err.Error(), "Transport, ze: supply a source, or an explanation") {
			t.Errorf("%s refused with %q, want the cell and the missing evidence named", cell, err)
		}
	}
}

// PREVENTS: an evidence panel quietly dropping a broken reference or
// presenting its primary source twice.
func TestComparisonRefusesInvalidReferences(t *testing.T) {
	for _, refs := range []string{`["manual"]`, `["missing"]`, `[""]`, `["more","more"]`} {
		input := strings.Replace(comparisonFixture, `"sources":{`, `"sources":{"more":"https://example.org/more",`, 1)
		input = strings.Replace(input, `"status":"Yes"`, `"status":"Yes","references":`+refs, 1)
		if _, err := expandComparisonFixture(siteFactSnapshot{}, input, time.Time{}); err == nil {
			t.Errorf("accepted references %s", refs)
		}
	}
}

// A date on the page must not refresh a finding carried from an older review.
func TestComparisonExportsCellEvidence(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	got, err := expandComparisonFixture(siteFactSnapshot{}, comparisonFixture, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Last reviewed 21 December 2026", "bgp.csv", "bgp.json", `Yes, Linux, with A \| B`} {
		if !strings.Contains(got.markdown, want) {
			t.Errorf("missing %q in %s", want, got.markdown)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(got.csv)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected one header and one record, got %v", rows)
	}
	cell := map[string]string{}
	for i, name := range rows[0] {
		cell[name] = rows[1][i]
	}
	for field, want := range map[string]string{"version": "abc123", "reviewed": "2025-12-20", "status": "Yes", "qualification": "Linux, with A | B", "source_url": "https://example.org/guide", "review_state": "stale"} {
		if cell[field] != want {
			t.Errorf("%s = %q, want %q", field, cell[field], want)
		}
	}
	if got.stale != 1 {
		t.Errorf("expected one stale finding, got %d", got.stale)
	}
}

// PREVENTS: silent column shifts, a claim without a citation or a new section
// disappearing because the prose has no place for its data.
func TestComparisonRefusesIncompleteInputs(t *testing.T) {
	for _, change := range [][2]string{
		{`"source":"manual",`, ""}, {`"source":"manual"`, `"source":"missing"`},
		{`"status":"Yes"`, `"status":"Maybe"`}, {`"cells":{"ze"`, `"cells":{"other"`},
		{`"products":["ze"]`, `"products":["ze","ze"]`}, {"2025-12-20", "2027-01-01"},
		{"2025-12-20", "2025-02-30"}, {`"id":"security"`, `"id":"routing"`},
		{"https://example.org/guide", "javascript:alert(1)"}, {`"qualification"`, `"quallification"`},
	} {
		input := strings.Replace(comparisonFixture, change[0], change[1], 1)
		if _, err := expandComparisonFixture(siteFactSnapshot{}, input, time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)); err == nil {
			t.Errorf("accepted %s changed to %s", change[0], change[1])
		}
	}
}

// PREVENTS: mistaking the project reference and page review date for a
// citation and review of an individual finding. A formatted site count must
// remain a single CSV field after substitution.
func TestComparisonCarriedFinding(t *testing.T) {
	input := strings.Replace(comparisonFixture, `"source":"manual","reviewed":"2025-12-20"`, `"carried":true,"explanation":"No citation was recorded."`, 1)
	input = strings.Replace(input, "Linux, with A | B", "{{ze:interop.scenarios_display}} scenarios", 1)
	snapshot := siteFactSnapshot{facts: map[string]any{"interop": map[string]any{"scenarios_display": "1,234"}}}
	result, err := expandComparisonFixture(snapshot, input, time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if result.carried != 1 || result.missing != 1 {
		t.Fatalf("expected one carried finding without a citation, got %d carried and %d missing", result.carried, result.missing)
	}
	rows, err := csv.NewReader(strings.NewReader(result.csv)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected a header and one finding, got %v", rows)
	}
	want := map[string]string{
		"qualification": "1,234 scenarios",
		"source_url":    "",
		"project_url":   "https://example.org/guide",
		"reviewed":      "",
		"review_state":  "carried",
		"page_reviewed": "2026-12-21",
	}
	for i, name := range rows[0] {
		if value, ok := want[name]; ok && value != rows[1][i] {
			t.Errorf("%s = %q, want %q", name, rows[1][i], value)
		}
	}
}
