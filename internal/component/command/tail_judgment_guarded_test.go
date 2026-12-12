// Design: docs/architecture/api/commands.md — the dispatcher judges the words after a command
// Related: tail_judgment.go — guardAnswers, the guarded leaf this file tests

package command

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// guardedResolver answers the command `act demo guarded` with defs as its
// leaves, held by the resolver as the daemon's dispatcher holds a builtin's,
// and guarded as the leaf the route's own guard answers for.
func guardedResolver(defs []ArgDef, guarded string) CommandResolver {
	return func(words []string) (CommandResolution, error) {
		if len(words) < 3 {
			return CommandResolution{}, nil
		}
		return CommandResolution{
			Path: "act demo guarded", Consumed: 3, Known: true,
			HoldsArgDefs: true, ArgDefs: defs, GuardedLeaf: guarded,
		}, nil
	}
}

// TestTailJudgmentLeavesAGuardedLeafToItsGuard asks whether the tail judgment
// keeps a line for the route's guard when the leaf that guard answers for
// would take a bare word only by its position, and judges it as before
// everywhere else.
//
// VALIDATES: with the selector guarded, `act demo guarded unicast
// 10.0.0.0/24` reads unchanged and unrefused (CommandResolution.GuardedLeaf);
// with no guarded leaf the same line is the leftover refusal; a selector
// typed after its keyword takes no bare word by position, so a word left over
// beside it is still refused here.
// PREVENTS: a leftover refusal whose fix runs the command on the first bare
// word (`act demo guarded unicast`), and a guarded leaf that exempts a line
// whose selector the operator typed from the judgment.
// MUTATION: make guardAnswers answer false; the guarded line is refused with
// the fix naming `unicast`.
func TestTailJudgmentLeavesAGuardedLeafToItsGuard(t *testing.T) {
	selector, err := NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true})
	if err != nil {
		t.Fatal(err)
	}
	defs := []ArgDef{selector}
	const line = "act demo guarded unicast 10.0.0.0/24"

	read, err := ReadDispatchLineWith(line, guardedResolver(defs, "selector"))
	if err != nil {
		t.Fatalf("guarded: the line is the guard's, got refusal %v", err)
	}
	if read.Text() != line {
		t.Errorf("guarded: the line must read as typed, got %q", read.Text())
	}

	_, err = ReadDispatchLineWith(line, guardedResolver(defs, ""))
	refusal, refused := errors.AsType[*opererr.Error](err)
	if !refused {
		t.Fatalf("unguarded: want the leftover refusal, got %v", err)
	}
	if refusal.Fix() != "act demo guarded unicast" {
		t.Errorf("unguarded: fix %q, want the words the open leaf took", refusal.Fix())
	}

	_, err = ReadDispatchLineWith("act demo guarded selector edge1 extra", guardedResolver(defs, "selector"))
	refusal, refused = errors.AsType[*opererr.Error](err)
	if !refused {
		t.Fatalf("keyed selector: want the leftover refusal, got %v", err)
	}
	if refusal.Fix() != "act demo guarded selector edge1" {
		t.Errorf("keyed selector: fix %q, want the keyed selector kept and the stray word dropped", refusal.Fix())
	}
}
