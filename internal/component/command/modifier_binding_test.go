// Design: docs/architecture/api/commands.md — the values a command's modifier groups bind
// Related: modifier_binding.go — bindGroups, secondGroupFault

package command

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// bindLine validates line, the words typed after the test command, binding
// the groups of node.
func bindLine(t *testing.T, node *Node, line string) (ValidatedArgs, error) {
	t.Helper()
	return validateArgs("", strings.Fields(line), nil, ModifierClaimsOf(node), nil)
}

// TestValidateCommandArgsBindsModifierGroups asks whether the leaves of a
// command's modifier groups, which the model declares on each group rather
// than on the command, answer by name once the line is validated.
//
// VALIDATES: a choice word binds its group's leaf in the model's spelling; a
// group's keyword binds its leaves, in the bare and the keyword form, and a
// flag leaf its keyword; the words stay spare words for the handler that
// parses the groups (PositionalTokens); ValidateArgs, which holds no group,
// binds none; ValidateCommandArgs reads the groups from the model's source.
// PREVENTS: a handler reading Value of a group's leaf and getting not-found on
// the real route, so the operator's word is ignored (`show policy chain
// export` answered both halves).
func TestValidateCommandArgsBindsModifierGroups(t *testing.T) {
	node := tailGroupCommand(t)
	for _, tc := range []struct {
		line   string
		values map[string]string
		flags  []string
	}{
		{"update deadbeef filter f1 UDP", map[string]string{"hex": "deadbeef", "name": "f1", "protocol": "udp"}, nil},
		{"update hex deadbeef trace verbose", map[string]string{"hex": "deadbeef"}, []string{"verbose"}},
		{"tcp rate 500", map[string]string{"protocol": "tcp", "bytes": "500"}, nil},
	} {
		validated, err := bindLine(t, node, tc.line)
		if err != nil {
			t.Fatalf("%q refused: %v", tc.line, err)
		}
		for leaf, want := range tc.values {
			got, found := validated.Value(leaf)
			if !found {
				t.Errorf("%q: leaf %q not bound", tc.line, leaf)
				continue
			}
			if got != want {
				t.Errorf("%q: leaf %q = %q, want %q", tc.line, leaf, got, want)
			}
		}
		for _, flag := range tc.flags {
			if !validated.Flag(flag) {
				t.Errorf("%q: flag %q not bound", tc.line, flag)
			}
		}
		if got := strings.Join(validated.PositionalTokens(), " "); got != tc.line {
			t.Errorf("%q: positional tokens %q, want every word kept for the group's parser", tc.line, got)
		}
	}

	plain, err := ValidateArgs([]string{"udp"}, nil, nil)
	if err != nil {
		t.Fatalf("ValidateArgs refused a word it holds no definition for: %v", err)
	}
	if _, found := plain.Value("protocol"); found {
		t.Error("ValidateArgs bound a group's leaf it holds no group for")
	}

	claims := ModifierClaimsOf(node)
	withModifierClaimSource(t, func(path string) (ModifierClaims, error) {
		if path != tailCommand {
			return ModifierClaims{}, nil
		}
		return claims, nil
	})
	routed, err := ValidateCommandArgs(tailCommand, []string{"udp"}, nil, nil)
	if err != nil {
		t.Fatalf("ValidateCommandArgs refused a choice word: %v", err)
	}
	if got, _ := routed.Value("protocol"); got != "udp" {
		t.Errorf("ValidateCommandArgs bound protocol %q, want udp", got)
	}
}

// TestValidateCommandArgsRefusesAGroupGivenTwice asks whether a choice group,
// and a group the model does not declare repeatable, given a second time on a
// line is refused, while a repeat group is not, and whether the restated fix
// is the line without the second occurrence.
//
// VALIDATES: at most once for choice, once, required and one-of member groups
// (secondGroupFault), the fix dropping the second occurrence (wholeCommand,
// dropped); a repeat group binds no single value and is never refused for
// repeating; a leaf two groups declare binds under neither name.
// PREVENTS: `show pki certificate fingerprint sha256 sha512` or `filter a
// filter b` running with one of the two words silently dropped.
func TestValidateCommandArgsRefusesAGroupGivenTwice(t *testing.T) {
	node := tailGroupCommand(t)
	for _, tc := range []struct{ line, problem, fix string }{
		{"tcp UDP", tailCommand + ` protocol: "UDP" is given a second time`, tailCommand + " tcp"},
		{"filter a update ff filter b", tailCommand + ` filter: "filter b" is given a second time`, tailCommand + " filter a update ff"},
		{"update ff update hex ee", tailCommand + ` update: "update hex ee" is given a second time`, tailCommand + " update ff"},
	} {
		_, err := bindLine(t, node, tc.line)
		if err == nil {
			t.Errorf("%q accepted; want the second occurrence refused", tc.line)
			continue
		}
		faults, listed := errors.AsType[*ArgumentFaults](err)
		if !listed {
			t.Fatalf("%q refused with %T, want *ArgumentFaults: %v", tc.line, err, err)
		}
		restated := faults.RestatedForLine(nil, tailCommand, tailCommand, strings.Fields(tc.line), "", "")
		refusal, ok := errors.AsType[*opererr.Error](restated)
		if !ok {
			t.Fatalf("%q: restated refusal is not an operator error", tc.line)
		}
		if refusal.Problem() != tc.problem {
			t.Errorf("%q: problem %q, want %q", tc.line, refusal.Problem(), tc.problem)
		}
		if refusal.Fix() != tc.fix {
			t.Errorf("%q: fix %q, want %q", tc.line, refusal.Fix(), tc.fix)
		}
	}

	group := func(name string, modifier Modifier, defs ...ArgDef) *Node {
		return &Node{Name: name, Modifier: modifier, ArgDefs: defs}
	}
	key, err := NewStringArg("key", nil, nil, ArgOptions{Mandatory: true})
	if err != nil {
		t.Fatal(err)
	}
	name, err := NewStringArg("name", nil, nil, ArgOptions{Mandatory: true})
	if err != nil {
		t.Fatal(err)
	}
	repeated := &Node{Name: "repeated", WireMethod: "test:repeated", Children: map[string]*Node{
		"label": group("label", ModifierRepeat, key),
		"from":  group("from", ModifierOnce, name),
		"to":    group("to", ModifierOnce, name),
	}}
	validated, err := bindLine(t, repeated, "label a label b from x to y")
	if err != nil {
		t.Fatalf("a repeat group given twice was refused: %v", err)
	}
	if value, found := validated.Value("key"); found {
		t.Errorf("a repeat group bound %q under its leaf; each occurrence holds its own value", value)
	}
	if value, found := validated.Value("name"); found {
		t.Errorf("a leaf two groups declare bound %q; the name answers for neither", value)
	}
}
