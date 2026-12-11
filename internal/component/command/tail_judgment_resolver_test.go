// Design: docs/architecture/api/commands.md — the dispatcher judges the words after a command
// Related: tail_judgment.go — dispatchedCommand, the resolver under test

package command

import "testing"

// TestDispatchedCommandModelChildUnderLocalRoute asks whether a command the
// model declares under a local route's path is resolved as that child, and
// not as its local parent with the child's name left as a word of the tail.
//
// VALIDATES: a registered child command wins over the word (the 2026-12-09
// default-selector row of docs/architecture/api/commands.md), on a route with
// no dispatcher, where `show interface` is a local route and `show interface
// rate` a command only the model declares.
// PREVENTS: `show interface rate` judged as `show interface | limit name
// rate`, and `| limit type` accepted on `show interface rate` because the line
// was read as its parent's.
func TestDispatchedCommandModelChildUnderLocalRoute(t *testing.T) {
	ResetLocalForTest()
	t.Cleanup(ResetLocalForTest)
	MustRegisterLocal("show test parent", func(ValidatedArgs) int { return 0 })
	previous := declaredCommandSource
	t.Cleanup(func() { declaredCommandSource = previous })
	declaredCommandSource = func(path string) (bool, error) {
		return path == "show test parent child", nil
	}

	path, consumed, known, err := dispatchedCommand([]string{"show", "test", "parent", "child"})
	if err != nil || !known || path != "show test parent child" || consumed != 4 {
		t.Errorf("model child: got %q, %d, %v, %v; want show test parent child, 4, true, nil",
			path, consumed, known, err)
	}

	path, consumed, known, err = dispatchedCommand([]string{"show", "test", "parent", "eth0"})
	if err != nil || !known || path != "show test parent" || consumed != 3 {
		t.Errorf("word after the local route: got %q, %d, %v, %v; want show test parent, 3, true, nil",
			path, consumed, known, err)
	}

	declaredCommandSource = nil
	path, consumed, known, err = dispatchedCommand([]string{"show", "test", "parent", "child"})
	if err != nil || !known || path != "show test parent" || consumed != 3 {
		t.Errorf("no model source: got %q, %d, %v, %v; want show test parent, 3, true, nil",
			path, consumed, known, err)
	}
}
