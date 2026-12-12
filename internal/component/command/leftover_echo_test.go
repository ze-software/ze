// Design: docs/architecture/api/commands.md -- the leftover-word refusal quotes the line as typed
// Related: tail_judgment.go -- leftoverRefusal

package command

import "testing"

// TestLeftoverRefusalQuotesTheTypedLine asks whether the refusal of a word
// left over after an open positional leaf took its own quotes every word the
// operator typed, and gives as its fix the command with the words its grammar
// took, on the line reader and on the model route alike.
//
// VALIDATES: `show tailplain eth0 extra`, whose leaf takes `eth0`, is refused
// with the problem quoting `show tailplain eth0 extra` and the fix
// `show tailplain eth0 | peers`.
// PREVENTS: the problem quoting a line nobody typed (`show tailplain extra`,
// the leaf's word dropped, as `clear bgp rib in * extra` was quoted without
// its `*`), and a fix that drops the words a mandatory leaf needs, so the
// pasted fix is refused in turn.
func TestLeftoverRefusalQuotesTheTypedLine(t *testing.T) {
	tailFixture(t)
	leaf := mustArgDef(NewStringArg("interface", nil, nil, ArgOptions{}))
	withArgDefSource(t, func(string) ([]ArgDef, error) { return []ArgDef{leaf}, nil })

	const wantProblem = `"show tailplain eth0 extra" holds words show tailplain does not take`
	const wantFix = "show tailplain eth0 | peers"

	_, err := CanonicalLine("show tailplain eth0 extra")
	refusal := operatorError(t, err)
	if refusal.Problem() != wantProblem {
		t.Errorf("line reader problem = %q, want %q", refusal.Problem(), wantProblem)
	}
	if refusal.Fix() != wantFix {
		t.Errorf("line reader fix = %q, want %q", refusal.Fix(), wantFix)
	}

	_, err = ValidateModelArgs(tailPlainCommand, []string{"eth0", "extra"}, nil)
	refusal = operatorError(t, err)
	if refusal.Problem() != wantProblem {
		t.Errorf("model route problem = %q, want %q", refusal.Problem(), wantProblem)
	}
	if refusal.Fix() != wantFix {
		t.Errorf("model route fix = %q, want %q", refusal.Fix(), wantFix)
	}
}
