package fixture

import "testing"

// VALIDATES: the wedged VPP drivers read the rows of a bare array and of an
// object, and refuse an answer that holds neither.
// PREVENTS: an answer in another shape that reads as "nothing is reported".
func TestWedgedRowsRefuseAnAnswerWithoutRows(t *testing.T) {
	for _, answer := range []string{`[{"prefix":"a"}]`, `{"routes":[{"prefix":"a"}]}`} {
		rows, err := wedgedRows(answer, "routes")
		if err != nil {
			t.Fatalf("%s: %v", answer, err)
		}
		if wedgedRow(rows, "prefix", "a") == nil {
			t.Errorf("%s: no row for a in %v", answer, rows)
		}
	}
	for _, answer := range []string{"", "no routes", `{"other":[]}`, `{"routes":3}`} {
		if rows, err := wedgedRows(answer, "routes"); err == nil {
			t.Errorf("%q answered %v, want an error", answer, rows)
		}
	}
}

// VALIDATES: a commit passes only when one route was asked and the other was not
// sent.
// PREVENTS: a static that asks for both routes, which waits two limits, passing
// the test.
func TestWedgedStaticReasonsWantOneOfEach(t *testing.T) {
	row := func(prefix, reason string) map[string]any {
		return map[string]any{"prefix": prefix, "attributes": map[string]any{"skip-reason": reason}}
	}
	either := [][]map[string]any{
		{row(wedgedRouteAsked, wedgedNotKnown), row(wedgedRouteBehind, wedgedNotSent)},
		{row(wedgedRouteAsked, wedgedNotSent), row(wedgedRouteBehind, wedgedNotKnown)},
	}
	for _, rows := range either {
		if err := wedgedStaticReasons(rows); err != nil {
			t.Errorf("%v: %v", rows, err)
		}
	}
	for name, rows := range map[string][]map[string]any{
		"both asked": {row(wedgedRouteAsked, wedgedNotKnown), row(wedgedRouteBehind, wedgedNotKnown)},
		"one absent": {row(wedgedRouteAsked, wedgedNotKnown)},
		"no reason":  {row(wedgedRouteAsked, ""), row(wedgedRouteBehind, "")},
	} {
		if err := wedgedStaticReasons(rows); err == nil {
			t.Errorf("%s: accepted %v", name, rows)
		}
	}
}

// VALIDATES: only the delete of the loopback the refused commit made counts as
// its undo.
// PREVENTS: the delete of another loopback, or a delete before the create,
// passing as the undo.
func TestWedgedUndoneNeedsTheDeleteOfTheSecondLoopback(t *testing.T) {
	entry := func(message string, index int) plugin16VPPEntry {
		return plugin16VPPEntry{Message: message, Fields: map[string]any{"sw_if_index": float64(index)}}
	}
	first, second := entry(vppMsgCreateLoopback, 1), entry(vppMsgCreateLoopback, 2)
	for _, test := range []struct {
		name    string
		entries []plugin16VPPEntry
		undone  bool
	}{
		{"undone", []plugin16VPPEntry{first, second, entry("delete_loopback", 2)}, true},
		{"kept", []plugin16VPPEntry{first, second}, false},
		{"other deleted", []plugin16VPPEntry{first, second, entry("delete_loopback", 1)}, false},
		{"deleted before", []plugin16VPPEntry{first, entry("delete_loopback", 2), second}, false},
	} {
		if _, undone := wedgedUndone(test.entries); undone != test.undone {
			t.Errorf("%s: undone = %v, want %v", test.name, undone, test.undone)
		}
	}
}

// VALIDATES: a finding is matched on its code, every subject and its fix.
// PREVENTS: a finding for another route, or one without a remedy, passing.
func TestWedgedFindingWantsEverySubjectAndTheFix(t *testing.T) {
	rows := []map[string]any{{"code": "c", "message": "route a failed", "fix": ""}}
	if wedgedFinding(rows, "c", false, "route a") == nil {
		t.Error("the finding was not found")
	}
	if wedgedFinding(rows, "c", true, "route a") != nil {
		t.Error("a finding without a fix was accepted")
	}
	if wedgedFinding(rows, "c", false, "route a", "route b") != nil {
		t.Error("a finding that names one of two routes was accepted")
	}
	if wedgedFinding(rows, "d", false) != nil {
		t.Error("a finding with another code was accepted")
	}
}
