package site

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/rfc"
)

// VALIDATES: the squares file counts the implemented, reviewed RFCs in the
// order of the MUST bar, and an RFC whose segments miss a requirement is
// refused rather than drawn short.
func TestHomeRFCSquaresCountEachRequirementOnce(t *testing.T) {
	output := t.TempDir()
	data := rfcData{index: rfcDataIndex{Bars: rfcBars}, stems: []rfcStemData{
		{Stem: "rfc1", Title: "One", Implemented: true, Must: &rfc.MustSections{Kept: 6, ZeProven: 3, OSGap: 1, NotBuilt: 2}},
		{Stem: "rfc2", Title: "Not implemented", Must: &rfc.MustSections{Kept: 9, NotBuilt: 9}},
		{Stem: "rfc3", Title: "Not reviewed", Implemented: true},
		{Stem: "draft-x", Title: "Draft", Implemented: true, Must: &rfc.MustSections{Kept: 4, ZeProven: 4}},
	}}
	if err := writeRFCData(output, &data); err != nil {
		t.Fatal(err)
	}
	var squares homeRFCSquares
	if err := readArtifactJSON(output, homeRFCSquaresFile, &squares); err != nil {
		t.Fatal(err)
	}
	if len(squares.RFCs) != 1 || squares.RFCs[0].Stem != "rfc1" {
		t.Fatalf("the squares hold %+v, want rfc1 alone", squares.RFCs)
	}
	for kind, want := range map[string]int{rfcSegZeProven: 3, rfcSegOSGap: 1, rfcSegNotBuilt: 2, rfcSegProofPending: 0} {
		if got := squares.RFCs[0].Counts[slices.Index(squares.Segments, kind)]; got != want {
			t.Errorf("%s counts %d squares, want %d", kind, got, want)
		}
	}
	data.stems[0].Must.Kept = 7
	if err := writeRFCData(output, &data); err == nil {
		t.Error("6 squares were published for an RFC of 7 requirements")
	}
}

// VALIDATES: the maps of the Ze binary and of le have their own section
// directly after the trial choices, state the sizes they draw and load the script that draws them.
func TestHomepageShowsTheBinaryMapAfterTheTrialChoices(t *testing.T) {
	page, _ := renderHomeFixture(t)
	_, after, found := strings.Cut(page, `id="run-title"`)
	if !found {
		t.Fatal("the homepage has no trial choices")
	}
	_, next, _ := strings.Cut(after, "<section")
	section, _, _ := strings.Cut(next, "</section>")
	for _, want := range []string{`id="inside-ze"`, ">Inside Ze</h2>", `class="vis-map"`, "2 MB of compiled code",
		`data-vis-file="data/binary-map.json"`, `data-vis-file="data/le-map.json"`, "3 MB of compiled code"} {
		if !strings.Contains(section, want) {
			t.Errorf("the section after the trial choices lacks %s", want)
		}
	}
	for _, want := range []string{`src="assets/home-visuals.js"`, `class="vis-rfc"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the homepage lacks %s", want)
		}
	}
}
