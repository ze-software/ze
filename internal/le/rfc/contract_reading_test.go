// VALIDATES: a contract's text is read as one section unless its summary
// declares `| Source sections | numbered |`, while an RFC's text is still cut
// at its numbered headings: the inventory and the row quote check take the
// reading from the stem's class and that one Meta row.
// PREVENTS: a contract whose prose opens a line with a dotted number at
// column 0 ("3.2 of the UEFI specification.", ONIE's x86_uefi.rst) being cut
// into false sections, so every row of the contract lands in front matter or
// in a section its source never has, and a contract laid out like an RFC
// (sFlow v5) losing the sections its rows cite.

package rfc

import (
	"slices"
	"strings"
	"testing"
)

// contractProseSource is a contract text in reStructuredText whose prose wraps
// a section reference of another document onto column 0, as ONIE's
// x86_uefi.rst does three times.
const contractProseSource = "Booting under UEFI\n==================\n\n" +
	"The boot order is read from a number of UEFI global variables, defined in section\n" +
	"3.2 of the UEFI specification.\n\n" +
	"The installer must create a new boot entry for the NOS before it returns.\n"

// contractProseQuote is the obligation of contractProseSource, after the line
// shaped like a heading.
const contractProseQuote = "The installer must create a new boot entry for the NOS before it returns."

// sectionIDs answers the ids of bodies, in order.
func sectionIDs(bodies []sectionBody) []string {
	ids := make([]string, 0, len(bodies))
	for _, one := range bodies {
		ids = append(ids, one.id)
	}
	return ids
}

// TestContractTextReadsAsOneSection checks that the whole-text reading cuts
// no section at a column-0 dotted number, and that the numbered reading an
// RFC takes still does. Method: sectionBodies over contractProseSource under
// each reading, and the row quote check over the same text under each.
func TestContractTextReadsAsOneSection(t *testing.T) {
	whole := sectionBodies(contractProseSource, readingWhole)
	if got := sectionIDs(whole); !slices.Equal(got, []string{frontSection}) {
		t.Fatalf("the whole-text reading cut sections %q, want only %q", got, frontSection)
	}
	if !strings.Contains(whole[0].body, "3.2 of the UEFI specification.") {
		t.Errorf("the whole-text reading lost the line shaped like a heading: %q", whole[0].body)
	}

	numbered := sectionBodies(contractProseSource, readingNumbered)
	if got := sectionIDs(numbered); !slices.Equal(got, []string{frontSection, "3.2"}) {
		t.Fatalf("the numbered reading cut sections %q, want %q and the false heading 3.2", got, frontSection)
	}

	req := Requirement{RFC: contractStem, RID: Prefix(contractStem) + "-x-1", Level: "MUST",
		Text: contractProseQuote + " (§x)", Section: "x"}
	if message, refused := rowQuoteRefusal(&req, newQuoteSource(contractProseSource, readingWhole)); refused {
		t.Errorf("a row citing x is refused against the whole text: %s", message)
	}
	if _, refused := rowQuoteRefusal(&req, newQuoteSource(contractProseSource, readingNumbered)); !refused {
		t.Errorf("a row citing x is accepted against the text cut at 3.2, want the unresolved anchor " +
			"the RFC reading gives it")
	}
}

// TestSourceReadingComesFromClassAndMeta checks the one decision every reader
// of a source text takes: an RFC and a draft are cut at their numbered
// headings, a contract is one section, and a contract whose summary declares
// `Source sections` numbered is cut as an RFC is. Any other value, and the
// row on an RFC, is refused. Method: sourceReadingOf over a fixture checkout,
// and the Deriver's inventory of a contract text holding a column-0 dotted
// number, without and with the row.
func TestSourceReadingComesFromClassAndMeta(t *testing.T) {
	source := "| Authoritative URL | " + contractURL + " |\n| Source revision | Version 2 |\n"
	tree := t.TempDir()
	writeFixtureFiles(t, tree, map[string]string{
		"standards/rfc/short/example-prose.md":    contractMetaHead + source,
		"standards/rfc/full/example-prose.txt":    contractProseSource,
		"standards/rfc/short/example-numbered.md": contractMetaHead + source + "| Source sections | numbered |\n",
		"standards/rfc/full/example-numbered.txt": contractProseSource,
		"standards/rfc/short/example-wrong.md":    contractMetaHead + source + "| Source sections | yes |\n",
		"standards/rfc/full/example-wrong.txt":    contractProseSource,
		"standards/rfc/short/rfc9999.md":          contractMetaHead + "| Source sections | numbered |\n",
	})
	cases := []struct {
		stem string
		want headingReading
	}{
		{"rfc9998", readingNumbered},
		{"draft-ietf-idr-widget-03", readingNumbered},
		{"example-prose", readingWhole},
		{"example-numbered", readingNumbered},
		{"example-unsummarised", readingWhole},
	}
	for _, one := range cases {
		got, err := sourceReadingOf(tree, one.stem)
		if err != nil {
			t.Errorf("sourceReadingOf(%q): %v", one.stem, err)
			continue
		}
		if got != one.want {
			t.Errorf("sourceReadingOf(%q) = %d, want %d", one.stem, got, one.want)
		}
	}
	if _, err := sourceReadingOf(tree, "example-wrong"); err == nil || !strings.Contains(err.Error(), metaSourceSections) ||
		!strings.Contains(err.Error(), "'yes'") {
		t.Errorf("sourceReadingOf(example-wrong) answered %v, want a refusal naming %q and 'yes'", err,
			metaSourceSections)
	}
	wrongRows := []Requirement{
		{RFC: "example-wrong", RID: Prefix("example-wrong") + "-x-1", Level: "MUST",
			Text: contractProseQuote + " (§x)", Section: "x"},
		{RFC: "example-wrong", RID: Prefix("example-wrong") + "-x-2", Level: "MUST",
			Text: contractProseQuote + " (§x)", Section: "x"},
	}
	if refusals := checkRowQuotes(newEvidenceReader(tree), wrongRows); len(refusals) != 1 ||
		!strings.Contains(refusals[0], metaSourceSections) {
		t.Errorf("checkRowQuotes over two rows of a text no reading cuts answered %q, want one refusal "+
			"naming %q", refusals, metaSourceSections)
	}
	profiles := Profiles{Aggregates: map[string]Aggregate{"drafts": {Name: "drafts"}}}
	_, problems, err := summaryMetas(tree, map[string]bool{"rfc9999": true, "example-wrong": true,
		"example-numbered": true}, profiles)
	if err != nil {
		t.Fatalf("summaryMetas: %v", err)
	}
	for stem, want := range map[string]string{"example-wrong": "'yes'", "rfc9999": "only a contract takes"} {
		if problem := problems[stem]; !strings.Contains(problem, metaSourceSections) || !strings.Contains(problem, want) {
			t.Errorf("summaryMetas refused %s with %q, want a refusal naming %q and %q", stem, problem,
				metaSourceSections, want)
		}
	}
	if problem, refused := problems["example-numbered"]; refused {
		t.Errorf("summaryMetas refused the numbered contract: %s", problem)
	}

	deriver := NewDeriver(tree)
	for stem, want := range map[string][]string{
		"example-prose":    {frontSection},
		"example-numbered": {frontSection, "3.2"},
	} {
		inventory, err := deriver.Inventory(stem, 1)
		if err != nil {
			t.Fatalf("Inventory(%q): %v", stem, err)
		}
		got := make([]string, 0, len(inventory.Sections))
		for _, section := range inventory.Sections {
			got = append(got, section.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("Inventory(%q) sections = %q, want %q", stem, got, want)
		}
	}
}
