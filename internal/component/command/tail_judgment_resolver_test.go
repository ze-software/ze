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

	got, err := dispatchedCommand([]string{"show", "test", "parent", "child"})
	if err != nil || !got.Known || got.Path != "show test parent child" || got.Consumed != 4 || got.Respelled {
		t.Errorf("model child: got %+v, %v; want show test parent child, 4, known, not respelled, nil", got, err)
	}

	got, err = dispatchedCommand([]string{"show", "test", "parent", "eth0"})
	if err != nil || !got.Known || got.Path != "show test parent" || got.Consumed != 3 || got.Respelled {
		t.Errorf("word after the local route: got %+v, %v; want show test parent, 3, known, not respelled, nil", got, err)
	}

	declaredCommandSource = nil
	got, err = dispatchedCommand([]string{"show", "test", "parent", "child"})
	if err != nil || !got.Known || got.Path != "show test parent" || got.Consumed != 3 || got.Respelled {
		t.Errorf("no model source: got %+v, %v; want show test parent, 3, known, not respelled, nil", got, err)
	}
}

// TestReadDispatchLineRespellsAnAlias asks whether a line whose words name a
// command under another spelling (CommandResolution.Respelled) is read as the
// command it names: the command's own path in place of the typed words, and
// the words after it judged under that path's declarations.
//
// VALIDATES: a deprecated alias line reads, judges and partitions as its
// command, so a view word typed after the alias runs as that command's pipe
// stage.
// PREVENTS: the alias line judged under the alias, which holds no
// declaration, so its tail passes unjudged and its declared operations are
// read as residual ones.
// MUTATION: drop the head respelling in judgeCommandTail; the line keeps the
// alias and the view word stays an argument.
func TestReadDispatchLineRespellsAnAlias(t *testing.T) {
	t.Cleanup(EmptyPipeFiltersForTest())
	const canonical = "show test respell state"
	RegisterPipeFilters([]string{canonical},
		PipeFilter{Name: "brief-state", Description: "Brief state", Argument: ArgNone})
	resolve := func(words []string) (CommandResolution, error) {
		if len(words) >= 3 && words[0] == "show" && words[1] == "test" && words[2] == "old-state" {
			return CommandResolution{Path: canonical, Consumed: 3, Known: true, Respelled: true}, nil
		}
		return CommandResolution{}, nil
	}

	line, err := ReadDispatchLineWith("show test old-state brief-state", resolve)
	if err != nil {
		t.Fatalf("the alias line was refused: %v", err)
	}
	if got, want := line.Text(), canonical+" | brief-state"; got != want {
		t.Errorf("line as read = %q, want %q", got, want)
	}
	if got := line.DeclaredOperations(); len(got) != 1 || got[0].Name != "brief-state" {
		t.Errorf("declared operations = %+v, want [brief-state]", got)
	}

	line, err = ReadDispatchLineWith("show test old-state", resolve)
	if err != nil {
		t.Fatalf("the bare alias line was refused: %v", err)
	}
	if got := line.Text(); got != canonical {
		t.Errorf("bare alias line as read = %q, want %q", got, canonical)
	}
}
