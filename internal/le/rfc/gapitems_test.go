// Related: gapitems.go -- GapNames, gapCorpus.rowOwed
//
// The commit gate's tests (../commit/rfcgaps_test.go) drive JudgeGaps and
// ListedGaps over whole trees. These hold the two answers a tree fixture shows
// badly: which stem covers an id, and a rollup that leads into a cycle.
package rfc

import (
	"reflect"
	"strings"
	"testing"
)

// TestAnItemOfAnUncountedSummaryOwesNothing: AccountFor calls an RFC that Thomas
// ruled out of scope accounted for, and neither fix of the closure gate applies
// to it, so a spec that names one of its rows can close.
//
// VALIDATES: AC-5 -- JudgeGaps over a requirement id and over a stem, for each
// state the published count leaves out. The enrolled summary is the control: its
// row and its walk are owed. The contract of another publisher owes its {gap} in
// every state, because no decision of Thomas's puts a contract in one.
// PREVENTS: a spec that can never close because its RFC left the scope, and an
// author closing a contract's gap by marking the contract out of scope.
func TestAnItemOfAnUncountedSummaryOwesNothing(t *testing.T) {
	const contractRel, contractRow = "standards/widgetco/short/widget-bus.md", "WIDGET-BUS-x-1"
	items := []string{FixtureRequirement, FixtureStem, contractRow, "widget-bus"}
	owedRow := []GapRow{{ID: FixtureRequirement, Owes: GapOwesZeCode}}
	owedContract := []GapRow{{ID: contractRow, Owes: GapOwesZeCode}}
	settled := []GapItem{{Name: FixtureRequirement}, {Name: FixtureStem},
		{Name: contractRow, Owed: owedContract}, {Name: "widget-bus", Owed: owedContract}}
	for _, one := range []struct {
		name, old, replacement string
		want                   []GapItem
	}{
		{"enrolled", enrolledRow, enrolledRow, []GapItem{
			{Name: FixtureRequirement, Owed: owedRow}, {Name: FixtureStem, Unwalked: true, Owed: owedRow},
			{Name: contractRow, Owed: owedContract}, {Name: "widget-bus", Owed: owedContract},
		}},
		{"out of scope", enrolledRow, "| Enrolment | out-of-scope |", settled},
		{"non-normative", enrolledRow, "| Enrolment | non-normative |", settled},
		{"source-restricted", enrolledRow, "| Enrolment | source-restricted |", settled},
		{"third-party", "| Implementation | ze |", "| Implementation | third-party |", settled},
		{"foundation", "| Implementation | ze |", "| Implementation | foundation |", settled},
	} {
		t.Run(one.name, func(t *testing.T) {
			files := FixtureFiles()
			swap(t, files, accountSummaryRel, one.old, one.replacement)
			files[contractRel] = strings.Replace(files[accountSummaryRel], fixtureRow,
				"- [ ] ["+contractRow+"] [MUST] The bus MUST carry the widget {gap: no Ze code carries it yet}\n", 1)
			got, err := JudgeGaps(fixtureTree(t, files), items)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, one.want) {
				t.Errorf("JudgeGaps = %+v\nwant %+v", got, one.want)
			}
		})
	}
}

// TestGapNamesMatchesAnIDToItsOwnSummary: a stem covers the ids of its own
// summary alone, though the prefix of one draft can open another's.
//
// VALIDATES: GapNames, for the same item, a stem over its id, and near misses.
// PREVENTS: a gap read as transferred because its owner names a document whose
// name merely starts the same.
func TestGapNamesMatchesAnIDToItsOwnSummary(t *testing.T) {
	for _, tc := range []struct {
		named, item string
		want        bool
	}{
		{"RFC4271-5.1.6-1", "RFC4271-5.1.6-1", true},
		{"rfc4271", "RFC4271-5.1.6-1", true},
		{"rfc4271", "rfc4271", true},
		{"sflow-v5", "SFLOW-V5-x-1", true},
		{"RFC4271-5.1.6-1", "rfc4271", false},
		{"rfc427", "RFC4271-5.1.6-1", false},
		{"draft-ietf-widget", "DRAFT-IETF-WIDGET-BIS-2-1", false},
		{"rfc4271", "RFC4272-5.1.6-1", false},
	} {
		if got := GapNames(tc.named, tc.item); got != tc.want {
			t.Errorf("GapNames(%q, %q) = %v, want %v", tc.named, tc.item, got, tc.want)
		}
	}
}

// TestARollupOwesNothingForAnUncountedRow: a rollup that sums a row of an RFC
// ruled out of scope waits for nothing there, and waits for the same row while
// the RFC is counted.
//
// VALIDATES: AC-5 -- gapCorpus.owes, reached from another RFC's {rollup}.
// PREVENTS: a closure held by a row that nobody owes, through a rollup.
func TestARollupOwesNothingForAnUncountedRow(t *testing.T) {
	rows := []Requirement{
		{RFC: "rfc2", RID: "RFC2-1-1", Level: levelMust, Annotation: &Annotation{Kind: AnnotationGap}},
		{RFC: "rfc1", RID: "RFC1-5-1", Level: levelMust,
			Annotation: &Annotation{Kind: AnnotationRollup, Targets: []string{"RFC2-1-1"}}},
	}
	corpus := &gapCorpus{priority: nextCorpusOf(rows, nil, acceptEveryExclusion{}),
		rows: map[string]*Requirement{}, mandatory: map[string][]string{}, rollups: map[string][]string{},
		uncounted: map[string]bool{}}
	corpus.add(rows)
	row, owed := corpus.rowOwed(corpus.rows["RFC1-5-1"])
	if want := (GapRow{ID: "RFC1-5-1", Owes: GapOwesZeCode, Through: "RFC2-1-1"}); !owed || row != want {
		t.Errorf("a rollup over a counted gap owes %+v (%v), want %+v", row, owed, want)
	}
	corpus.uncounted["rfc2"] = true
	if row, owed := corpus.rowOwed(corpus.rows["RFC1-5-1"]); owed {
		t.Errorf("a rollup over a row of an RFC out of scope owes %+v, want nothing", row)
	}
}

// TestRollupLeadingIntoACycleIsUnsettled: a rollup that sums another one which
// sums itself owes work, though it is on no cycle and its other row is proven.
//
// VALIDATES: gapCorpus.rowOwed over rollups built in code.
// PREVENTS: a walk that ends at the cycle and answers that nothing is owed.
func TestRollupLeadingIntoACycleIsUnsettled(t *testing.T) {
	rollup := func(id string, targets ...string) Requirement {
		return Requirement{RFC: "rfc1", RID: id, Level: levelMust,
			Annotation: &Annotation{Kind: AnnotationRollup, Targets: targets}}
	}
	rows := []Requirement{
		{RFC: "rfc1", RID: "RFC1-1-1", Level: levelMust},
		rollup("RFC1-5-1", "RFC1-1-1"),
		rollup("RFC1-5-2", "RFC1-1-1", "RFC1-5-3"),
		rollup("RFC1-5-3", "RFC1-5-4"),
		rollup("RFC1-5-4", "RFC1-5-3"),
	}
	proof := []DiscriminationVerdict{nextVerdict("RFC1-1-1", "x.go::f")}
	corpus := &gapCorpus{priority: nextCorpusOf(rows, proof, acceptEveryExclusion{}),
		rows: map[string]*Requirement{}, mandatory: map[string][]string{}, rollups: map[string][]string{}}
	corpus.add(rows)
	if row, owed := corpus.rowOwed(corpus.rows["RFC1-5-1"]); owed {
		t.Errorf("a rollup over a proven row owes %+v, want nothing", row)
	}
	row, owed := corpus.rowOwed(corpus.rows["RFC1-5-2"])
	if want := (GapRow{ID: "RFC1-5-2", Owes: GapOwesUnsettled, Through: "RFC1-5-3"}); !owed || row != want {
		t.Errorf("a rollup leading into a cycle owes %+v (%v), want %+v", row, owed, want)
	}
}
