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

const comparisonTemplate = "<!-- comparison:review -->\n\n<!-- comparison:security -->"

// VALIDATES: a dated inconclusive finding keeps its explanation, date and
// ordered evidence through the Markdown, HTML and CSV paths.
func TestComparisonExplanation(t *testing.T) {
	input := strings.Replace(comparisonFixture, `"sources":{`, `"sources":{"more":"https://example.org/more",`, 1)
	input = strings.Replace(input, `"status":"Yes"`, `"status":"Unclear","explanation":"Check <ports> & A | B","references":["more"]`, 1)
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	got, err := (siteFactSnapshot{}).expandComparison([]byte(input), comparisonTemplate, "bgp", now)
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
	if len(rows[0]) != 17 {
		t.Fatalf("unexpected comparison fields %v", rows[0])
	}
	if rows[1][15] != "Check <ports> & A | B" {
		t.Errorf("unexpected explanation %q", rows[1][15])
	}
	if rows[1][16] != `["https://example.org/guide","https://example.org/more"]` {
		t.Errorf("unexpected source order %q", rows[1][16])
	}
}

// PREVENTS: an evidence panel quietly dropping a broken reference or
// presenting its primary source twice.
func TestComparisonRefusesInvalidReferences(t *testing.T) {
	for _, refs := range []string{`["manual"]`, `["missing"]`, `[""]`, `["more","more"]`} {
		input := strings.Replace(comparisonFixture, `"sources":{`, `"sources":{"more":"https://example.org/more",`, 1)
		input = strings.Replace(input, `"status":"Yes"`, `"status":"Yes","references":`+refs, 1)
		if _, err := (siteFactSnapshot{}).expandComparison([]byte(input), comparisonTemplate, "bgp", time.Time{}); err == nil {
			t.Errorf("accepted references %s", refs)
		}
	}
}

// A date on the page must not refresh a finding carried from an older review.
func TestComparisonExportsCellEvidence(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	got, err := (siteFactSnapshot{}).expandComparison([]byte(comparisonFixture), comparisonTemplate, "bgp", now)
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
		if _, err := (siteFactSnapshot{}).expandComparison([]byte(input), comparisonTemplate, "bgp", time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)); err == nil {
			t.Errorf("accepted %s changed to %s", change[0], change[1])
		}
	}
}

// PREVENTS: mistaking the project reference and page review date for a
// citation and review of an individual finding. A formatted site count must
// remain a single CSV field after substitution.
func TestComparisonCarriedFinding(t *testing.T) {
	input := strings.Replace(comparisonFixture, `"source":"manual","reviewed":"2025-12-20"`, `"carried":true`, 1)
	input = strings.Replace(input, "Linux, with A | B", "{{ze:interop.scenarios_display}} scenarios", 1)
	snapshot := siteFactSnapshot{facts: map[string]any{"interop": map[string]any{"scenarios_display": "1,234"}}}
	result, err := snapshot.expandComparison([]byte(input), comparisonTemplate, "bgp", time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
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
