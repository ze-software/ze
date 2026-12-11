package cmdutil

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// VALIDATES: AC-22 for the `ze <verb>` local route (R6). Every token the
// handler will see, the argv values included, is judged against the leaves the
// model declares for the matched path before the handler runs, and a token at
// the bound reaches it.
// PREVENTS: `ze monitor ping` running its handler on a 254-character
// destination, or with no destination at all.
// METHOD: the real model path `monitor ping`, served by the local handler
// internal/component/ping/cmd registers, whose mandatory leaf destination is
// bounded to 1..253 characters (ze-ping-cmd.yang), with a recording handler in
// place of the registered one.
func TestInvokeLocalHandlerJudgesArguments(t *testing.T) {
	var got []string
	ran := false
	record := func(args command.ValidatedArgs) int {
		ran, got = true, args.Tokens()
		return 0
	}
	words := []string{"monitor", "ping"}
	overLong := []string{strings.Repeat("k", 254)}
	if code := invokeLocalHandler(record, words, overLong, overLong, nil); code != 1 {
		t.Errorf("over-long destination: exit %d, want 1", code)
	}
	if ran {
		t.Fatalf("an over-long destination reached the handler as %q", got)
	}
	if code := invokeLocalHandler(record, words, nil, nil, nil); code != 1 {
		t.Errorf("missing mandatory destination: exit %d, want 1", code)
	}
	if ran {
		t.Fatalf("a missing mandatory destination reached the handler as %q", got)
	}
	atBound := []string{strings.Repeat("k", 253)}
	if code := invokeLocalHandler(record, words, atBound, atBound, nil); code != 0 {
		t.Errorf("destination at the bound: exit %d, want 0", code)
	}
	if len(got) != 1 || got[0] != atBound[0] {
		t.Errorf("handler args = %q, want the destination at the bound", got)
	}
}
