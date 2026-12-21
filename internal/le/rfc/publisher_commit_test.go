// Design: docs/contributing/rfc-conformance-gates.md -- what a commit is refused for
package rfc

import (
	"strings"
	"testing"
)

const (
	contractRel    = "standards/widgetco/short/widget-bus.md"
	contractFirst  = "- [ ] [WIDGET-BUS-x-1] [MUST] The bus MUST carry the widget {gap: no Ze code carries it yet}\n"
	contractSecond = "- [ ] [WIDGET-BUS-x-2] [MUST] The bus MUST name the widget\n"
	contractRecord = "standards/rfc/corrections/widget-bus.md"
)

// contractText is the summary of a contract of another publisher holding rows.
func contractText(t *testing.T, rows string) string {
	t.Helper()
	return strings.Replace(summaryAs(t, enrolledRow, enrolledRow), fixtureRow, rows, 1)
}

// VALIDATES: AC-6 -- a requirement row leaves the summary of another publisher
// only with the paragraph that retires it, wherever the commit puts the file. No
// other kind of problem is judged there.
// PREVENTS: a gap a spec names being deleted in one commit and dropped from the
// spec in the next.
func TestAnotherPublishersSummaryLosingARowIsRefused(t *testing.T) {
	const moved = "standards/busco/short/widget-bus.md"
	const stored = "standards/rfc/short/widget-bus.md"
	both, second := contractText(t, contractFirst+contractSecond), contractText(t, contractSecond)
	outOfScope := func(text string) string {
		return strings.Replace(text, enrolledRow, "| Enrolment | out-of-scope |", 1)
	}
	refused := func(rel, ids string) string {
		return rel + " no longer lists " + ids + "\n" +
			"a requirement id is permanent, and deleting its row drops the obligation with nothing to say so\n" +
			"fix: put each row back in " + rel + ". When no sentence of the document states it, carry instead a `Retired` paragraph for each id in " +
			contractRecord + ", in the format standards/rfc/corrections/README.md shows"
	}
	const first = "WIDGET-BUS-x-1"
	retired := "# Widget bus\n\nRetired 2026-12-21: `" + first + "` read the whole text, §x.\n"
	held := map[string]string{contractRel: both}
	for _, one := range []struct {
		name          string
		before, after map[string]string
		want          string
	}{
		{"a row deleted", held, map[string]string{contractRel: second}, refused(contractRel, first)},
		{"a row retired", held, map[string]string{contractRel: second, contractRecord: retired}, ""},
		{"a row reworded", held, map[string]string{contractRel: strings.Replace(both, "name the widget", "name each widget", 1)}, ""},
		{"the summary removed", held, nil, refused(contractRel, first+", WIDGET-BUS-x-2")},
		{"moved to another publisher", held, map[string]string{moved: both}, ""},
		{"moved, and a row lost", held, map[string]string{moved: second}, refused(moved, first)},
		{"moved out of the RFC store, and a row lost", map[string]string{stored: both}, map[string]string{contractRel: second}, refused(contractRel, first)},
		{"a contract removed from the RFC store", map[string]string{stored: both}, nil, refused(stored, first+", WIDGET-BUS-x-2")},
		{"a contract removed from the RFC store, its rows retired", map[string]string{stored: both},
			map[string]string{contractRecord: retired + "\nRetired 2026-12-21: `WIDGET-BUS-x-2` read the whole text, §x.\n"}, ""},
		{"moved out of the RFC store", map[string]string{stored: both}, held, ""},
		{"out of scope before and after", map[string]string{contractRel: outOfScope(both)}, map[string]string{contractRel: outOfScope(second)}, refused(contractRel, first)},
		{"out of scope, and removed", map[string]string{contractRel: outOfScope(both)}, nil, refused(contractRel, first+", WIDGET-BUS-x-2")},
		{"no longer enrolled, and no public row", held,
			map[string]string{contractRel: strings.Replace(strings.Replace(both, enrolledRow, "| Enrolment | backlog |", 1), publicRow, privateRow, 1)}, ""},
		{"a level lowered", held, map[string]string{contractRel: strings.Replace(both, "x-2] [MUST]", "x-2] [SHOULD]", 1)}, ""},
		{"a new summary", nil, held, ""},
		{"broken", held, map[string]string{contractRel: contractText(t, contractFirst+contractFirst)},
			contractRel + " does not parse: " + contractRel + ": duplicate requirement id " + first + " (lines 19 and 20). IDs are permanent and unique.\n" +
				"nobody could tell which requirements it lost, and no spec that names an RFC gap could be closed\n" +
				"fix: correct " + contractRel + " as the first line says"},
		{"repaired", map[string]string{contractRel: contractText(t, contractFirst+contractFirst)}, map[string]string{contractRel: second}, ""},
	} {
		if got := judgeWhole(t, one.before, one.after, nil); got != one.want {
			t.Errorf("%s: the check answered:\n%s\nwant:\n%s", one.name, got, one.want)
		}
	}
}
