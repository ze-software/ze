// Design: docs/architecture/site-facts.md -- the figures a page publishes
// Related: rfccompliance.go -- rfcProofCard
// Related: rfcledger.go -- rfcLedgerCoverage.Unrecorded

package site

import (
	"strings"
	"testing"
)

// VALIDATES: the proof card counts the linked tests no fault record names, on
// the index and on an RFC's own page, and the parts add up to the total.
// PREVENTS: a page that names the lapsed and the excused tests and leaves a
// reader to subtract to find the larger number nobody has examined.
func TestTheProofCardCountsTestsWithNoFaultRecord(t *testing.T) {
	ledger := twoStemLedger()
	for index := range ledger.Stems {
		coverage := &ledger.Stems[index].Coverage
		coverage.Units, coverage.Records, coverage.Escapes, coverage.Stale = 0, 0, 0, 0
	}
	entry := &ledger.Stems[0]
	entry.Enrolled = true
	entry.Coverage.Units, entry.Coverage.Records = 1900, 79
	entry.Coverage.Escapes, entry.Coverage.Stale = 2, 7

	cards := map[string][]rfcCard{
		"index":  rfcComplianceCards(publishedRFCComplianceRef(t), ledger),
		"detail": rfcDetailCards(entry),
	}
	for name, held := range cards {
		found := false
		for _, card := range held {
			if card.Label != rfcProofCardLabel {
				continue
			}
			found = true
			if card.Value != "70" {
				t.Errorf("the %s proof card reads %q proven, want 70", name, card.Value)
			}
			if !strings.Contains(card.Count, "1,821 with no fault record") {
				t.Errorf("the %s proof card does not count the tests with no fault record: %q", name, card.Count)
			}
		}
		if !found {
			t.Errorf("the %s cards carry no proof card", name)
		}
	}
	coverage := entry.Coverage
	if total := coverage.Proven() + coverage.Unrecorded() + coverage.Escapes + coverage.Stale; total != coverage.Units {
		t.Errorf("the parts add up to %d of %d tests", total, coverage.Units)
	}
}
