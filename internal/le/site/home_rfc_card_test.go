// Design: docs/architecture/site-facts.md -- homepage RFC counts and evidence.
package site

import (
	"maps"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/rfc"
)

// VALIDATES: the report selects exactly the implemented RFCs, even one whose
// requirements await review. The bars partition the percentages' two populations.
func TestHomeRFCBarsAndReportComeFromTheHeadlinePopulation(t *testing.T) {
	ledger := fixtureRFCLedger()
	ledger.Metas["draft-example"] = ledger.Metas["rfc4271"]
	ledger.Metas["contract-example"] = ledger.Metas["rfc4271"]
	stubRFCLedger(t, ledger)
	liveStemFigures = func(Paths) (map[string]rfc.StemFigures, error) {
		return map[string]rfc.StemFigures{
			"rfc4271": {Walked: true, OSVerified: 2, OSGap: 3, ProofPending: 4,
				ExclusionUnchecked: 1, NotAssessed: 8, NotBuilt: 5,
				Mandatory: rfc.Figure{Total: 27, Proven: 2, Attainable: 20,
					Excluded: map[string]int{rfc.AnnotationLowerLayer: 5, rfc.AnnotationNotApplicable: 2}}},
			"rfc7606": {}, "draft-example": {}, "contract-example": {},
		}, nil
	}
	facts := siteFacts{Sources: map[string]string{}}
	if err := factsFromRFCLedger(Paths{Repository: t.TempDir()}, &facts); err != nil {
		t.Fatal(err)
	}
	card := facts.RFC
	if card.ReportURL != fixtureHomeRFCReport || card.Implemented != 2 || card.NotWalked != 1 {
		t.Errorf("report URL %q, implemented %d, unreviewed %d; want %q, 2 and 1",
			card.ReportURL, card.Implemented, card.NotWalked, fixtureHomeRFCReport)
	}
	want := map[string]homeRFCBucket{
		"ze-proven":           {Display: "2", AllWidth: 8, BuiltWidth: 10},
		"os-verified":         {Display: "2", AllWidth: 8, BuiltWidth: 10},
		"os-gap":              {Display: "3", AllWidth: 12, BuiltWidth: 15},
		"proof-pending":       {Display: "4", AllWidth: 16, BuiltWidth: 20},
		"exclusion-unchecked": {Display: "1", AllWidth: 4, BuiltWidth: 5},
		"not-assessed":        {Display: "8", AllWidth: 32, BuiltWidth: 40},
		"not-built":           {Display: "5", AllWidth: 20},
	}
	if !maps.Equal(card.Bars, want) {
		t.Errorf("coverage buckets = %+v, want %+v", card.Bars, want)
	}
}

// VALIDATES: both bars keep every applicable segment, while their legends
// list each category exactly once, from the same marked count as its segment.
func TestHomeRFCLegendsShowTheAdditionalCategoryOnce(t *testing.T) {
	page, _ := renderHomeFixture(t)
	for _, bar := range []struct {
		heading, width string
		segments, keys []string
	}{
		{"rfc-shipped", "built_width",
			[]string{"ze-proven", "os-verified", "proof-pending", "os-gap", "exclusion-unchecked", "not-assessed"},
			[]string{"ze-proven", "os-verified", "proof-pending", "os-gap", "exclusion-unchecked", "not-assessed"}},
		{"rfc-all", "all_width",
			[]string{"ze-proven", "os-verified", "proof-pending", "os-gap", "exclusion-unchecked", "not-assessed", "not-built"},
			[]string{"not-built"}},
	} {
		share := sliceBetween(t, page, `aria-labelledby="`+bar.heading+`"`, `</section>`)
		track := sliceBetween(t, share, `class="rfc-seg-bar"`, `</div>`)
		legend := sliceBetween(t, share, `class="rfc-seg-legend"`, `</ul>`)
		if strings.Count(track, "data-segment=") != len(bar.segments) || strings.Count(legend, "<li") != len(bar.keys) {
			t.Fatalf("%s has an extra or missing bar segment or legend entry: %s", bar.heading, share)
		}
		for _, segment := range bar.segments {
			key := "rfc.bars." + segment
			part := sliceBetween(t, track, `data-segment="`+segment+`"`, `</span>`)
			if !strings.Contains(part, `data-ze-stat-width="`+key+"."+bar.width+`"`) ||
				!strings.Contains(part, `class="rfc-seg-count"`) || !strings.Contains(part, `data-ze-stat="`+key+`.display"`) {
				t.Errorf("%s %s has the wrong width or count marker: %s", bar.heading, segment, part)
			}
		}
		for _, segment := range bar.keys {
			entry := sliceBetween(t, legend, "rfc-seg-swatch rfc-seg-"+segment+`"`, "</li>")
			if !strings.Contains(entry, `data-ze-stat="rfc.bars.`+segment+`.display"`) {
				t.Errorf("%s %s legend has the wrong count: %s", bar.heading, segment, entry)
			}
		}
	}
}
