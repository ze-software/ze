//go:build ze_core

package main

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// VALIDATES: AC-22 for the root fallback of zeDispatch (route R6, the second
// site after cmdutil's verb route). The tail command.LookupLocal leaves is
// judged against the leaves the model declares for the matched path before the
// handler runs, and a tail at the bound reaches it unchanged.
// PREVENTS: the root fallback running its handler on a value the model refuses,
// as it did before C-T2a, when it passed LookupLocal's tail straight through.
// METHOD: invokeRootLocalHandler over the real model path `monitor ping`, served
// by the local handler internal/component/ping/cmd registers (mandatory leaf
// destination, length 1..253), with a recording handler in place of it,
// so the judgment is the model's and the handler is observable.
func TestInvokeRootLocalHandlerJudgesArguments(t *testing.T) {
	var got []string
	ran := false
	record := func(args command.ValidatedArgs) int {
		ran, got = true, args.Tokens()
		return 0
	}
	path := []string{"monitor", "ping"}

	overLong := []string{strings.Repeat("k", 254)}
	if code := invokeRootLocalHandler(record, append(path, overLong...), overLong); code != 1 {
		t.Errorf("over-long destination: exit %d, want 1", code)
	}
	if ran {
		t.Fatalf("an over-long destination reached the handler as %q", got)
	}

	if code := invokeRootLocalHandler(record, path, nil); code != 1 {
		t.Errorf("missing mandatory destination: exit %d, want 1", code)
	}
	if ran {
		t.Fatalf("a missing mandatory destination reached the handler as %q", got)
	}

	atBound := []string{strings.Repeat("k", 253)}
	if code := invokeRootLocalHandler(record, append(path, atBound...), atBound); code != 0 {
		t.Errorf("destination at the bound: exit %d, want 0", code)
	}
	if len(got) != 1 || got[0] != atBound[0] {
		t.Errorf("handler args = %q, want the destination at the bound", got)
	}
}
