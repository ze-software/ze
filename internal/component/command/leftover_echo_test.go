// Design: docs/architecture/api/commands.md -- the leftover-word refusal quotes the line as typed
// Related: tail_judgment.go -- leftoverRefusal

package command

import (
	"strings"
	"testing"
)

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

	const wantProblem = `"show tailplain eth0 extra" holds the word extra, which show tailplain does not take`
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

// TestLeftoverRefusalNamesTheLeftoverWords asks whether the refusal names the
// words left over, and only them, so the operator reads which of the words
// typed the command refused, each masked as the quoted line masks it.
//
// VALIDATES: `show tailplain eth0 bogus extra`, whose leaf takes `eth0`, names
// `bogus extra`, in the order typed and not `eth0`; a word holding a space is
// quoted, so the operator reads where it ends; a word typed after a credential
// keyword is named as redact.Placeholder, whether that keyword is a leftover
// word too or a word the leaf took, so the secret is in neither the quoted
// line nor the named words.
// PREVENTS: a problem that names no leftover word, so the operator cannot tell
// which word was refused; a named word that is a word the grammar took; and a
// secret shown in the named words while the quoted line masks it.
func TestLeftoverRefusalNamesTheLeftoverWords(t *testing.T) {
	tailFixture(t)
	leaf := mustArgDef(NewStringArg("interface", nil, nil, ArgOptions{}))
	withArgDefSource(t, func(string) ([]ArgDef, error) { return []ArgDef{leaf}, nil })

	const secret = "hunter2-leftover"
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"two words, named in the order typed", []string{"eth0", "bogus", "extra"},
			`"show tailplain eth0 bogus extra" holds the words bogus extra, which show tailplain does not take`},
		{"a word holding a space is quoted", []string{"eth0", "two words"},
			`"show tailplain eth0 two words" holds the word "two words", which show tailplain does not take`},
		{"a secret after a leftover keyword", []string{"eth0", "password", secret},
			`"show tailplain eth0 password <redacted>" holds the words password <redacted>, which show tailplain does not take`},
		{"a secret after a word the leaf took", []string{"password", secret},
			`"show tailplain password <redacted>" holds the word <redacted>, which show tailplain does not take`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateModelArgs(tailPlainCommand, tc.args, nil)
			refusal := operatorError(t, err)
			if refusal.Problem() != tc.want {
				t.Errorf("problem = %q, want %q", refusal.Problem(), tc.want)
			}
			if strings.Contains(refusal.Problem(), secret) {
				t.Errorf("problem %q shows the secret typed after a credential keyword", refusal.Problem())
			}
		})
	}
}
