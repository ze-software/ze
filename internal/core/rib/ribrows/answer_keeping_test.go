package ribrows

import (
	"slices"
	"testing"
)

// VALIDATES: AnswerKeeping runs a provider's own narrowing view after the
// line's longest match and shared views, so the view narrows the rows the
// longest match kept rather than the longest match being taken over the
// view's rows, and an answer-replacing view counts only the rows it kept.
// PREVENTS: a provider view applied before `| limit longest-match`, which
// would answer a less specific prefix the view kept in place of the longest
// match, and a `| totals` that counts the rows the provider view dropped.
func TestAnswerKeepingRunsTheProviderViewLast(t *testing.T) {
	keepsStatic := func(row *Row[testAttributes]) bool { return row.Protocol == "static" }

	answer := AnswerKeeping(answerRows(), queryOf(t), keepsStatic)
	routes, ok := answer.(Routes[testAttributes])
	if !ok {
		t.Fatalf("AnswerKeeping answers %T, want Routes", answer)
	}
	want := []string{"static 10.0.0.0/8", "static 10.1.0.0/16", "static 10.2.0.0/24"}
	if got := prefixesOf(routes.Routes); !slices.Equal(got, want) {
		t.Fatalf("provider view kept %v, want %v", got, want)
	}
	if routes.RoutesTotal != 3 {
		t.Fatalf("routes-total = %d, want 3", routes.RoutesTotal)
	}

	// The longest match of 10.1.2.3 is 10.1.0.0/16 over every row; the view
	// then keeps its static row. Applied first, the view would keep the
	// static rows only and the answer would be the same prefix; 10.9.9.9 is
	// covered by 10.0.0.0/8 alone, so the view keeps that one row.
	answer = AnswerKeeping(answerRows(), queryOf(t, []string{OperationLimit, KeyLongestMatch, "10.1.2.3"}), keepsStatic)
	routes, ok = answer.(Routes[testAttributes])
	if !ok {
		t.Fatalf("AnswerKeeping with longest-match answers %T, want Routes", answer)
	}
	if got := prefixesOf(routes.Routes); !slices.Equal(got, []string{"static 10.1.0.0/16"}) {
		t.Fatalf("longest-match then provider view kept %v, want the static row of 10.1.0.0/16", got)
	}

	// The provider view runs after the shared `| best`: no selected static row
	// sits on 10.1.0.0/16, so only 10.0.0.0/8's selected static row stays.
	answer = AnswerKeeping(answerRows(), queryOf(t, []string{ViewBest}), keepsStatic)
	routes, ok = answer.(Routes[testAttributes])
	if !ok {
		t.Fatalf("AnswerKeeping with best answers %T, want Routes", answer)
	}
	if got := prefixesOf(routes.Routes); !slices.Equal(got, []string{"static 10.0.0.0/8"}) {
		t.Fatalf("best then provider view kept %v, want the selected static row of 10.0.0.0/8", got)
	}

	answer = AnswerKeeping(answerRows(), queryOf(t, []string{ViewTotals}), keepsStatic)
	totals, ok := answer.(Totals)
	if !ok {
		t.Fatalf("AnswerKeeping with | totals answers %T, want Totals", answer)
	}
	if len(totals.Totals) != 1 {
		t.Fatalf("| totals over the provider view = %+v, want one static line", totals.Totals)
	}
	if totals.Totals[0].Protocol != "static" {
		t.Fatalf("| totals line protocol = %q, want static", totals.Totals[0].Protocol)
	}
	if totals.Totals[0].RoutesTotal != 3 {
		t.Fatalf("| totals routes-total = %d, want 3 (the rows the view kept)", totals.Totals[0].RoutesTotal)
	}
}
