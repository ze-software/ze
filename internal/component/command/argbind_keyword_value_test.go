// Design: docs/architecture/api/commands.md -- keyword-form leaves and values spelled like a keyword

package command

import (
	"strings"
	"testing"
)

// volumeDefs answers the leaves of `delete container volume name`: the
// volume (`name`, trailing the command's words) and its container
// (`instance`, after its keyword). Both are mandatory.
func volumeDefs(t *testing.T) []ArgDef {
	t.Helper()
	return []ArgDef{
		mustArgDef(NewStringArg("name", nil, nil, ArgOptions{Mandatory: true})),
		mustArgDef(NewStringArg("instance", nil, nil, ArgOptions{Mandatory: true, KeywordOnly: true})),
	}
}

// TestValueSpelledLikeAKeywordBindsWhereItIsTyped asks whether a value spelled
// like one of the command's keywords binds to the leaf whose value position it
// is typed in, in both orders the leaves may be typed, rather than being read
// as the keyword and swapping two values.
//
// VALIDATES: ValidateArgs phase 1 (keywordIsValueAt): `instance instance web`
// is the volume `instance` of the container `web`, and `instance web instance`
// the same volume typed last; a container spelled like either keyword binds
// after the `instance` keyword; a keyword typed twice with a value after each
// stays the duplicate-keyword fault.
// PREVENTS: `delete container volume name instance instance web` deleting the
// volume `web` of a container named `instance`: the first `instance` read as
// the keyword, its value the second, and `web` left for the volume.
func TestValueSpelledLikeAKeywordBindsWhereItIsTyped(t *testing.T) {
	defs := volumeDefs(t)
	for _, tc := range []struct {
		name           string
		args           []string
		volume, holder string
	}{
		{"volume first", []string{"data", "instance", "web"}, "data", "web"},
		{"instance first", []string{"instance", "web", "data"}, "data", "web"},
		{"volume spelled instance, volume first", []string{"instance", "instance", "web"}, "instance", "web"},
		{"volume spelled instance, instance first", []string{"instance", "web", "instance"}, "instance", "web"},
		{"container spelled instance, volume first", []string{"data", "instance", "instance"}, "data", "instance"},
		{"container spelled value, volume first", []string{"data", "instance", "value"}, "data", "value"},
		{"container spelled value, instance first", []string{"instance", "value", "data"}, "data", "value"},
		{"container spelled name, volume first", []string{"data", "instance", "name"}, "data", "name"},
		{"container spelled name, instance first", []string{"instance", "name", "data"}, "data", "name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			validated, err := ValidateArgs(tc.args, defs, nil)
			if err != nil {
				t.Fatalf("ValidateArgs(%q) refused: %v", tc.args, err)
			}
			if got, found := validated.Value("name"); !found || got != tc.volume {
				t.Errorf("ValidateArgs(%q): name = %q (%v), want %q", tc.args, got, found, tc.volume)
			}
			if got, found := validated.Value("instance"); !found || got != tc.holder {
				t.Errorf("ValidateArgs(%q): instance = %q (%v), want %q", tc.args, got, found, tc.holder)
			}
		})
	}

	t.Run("a keyword typed twice with a value after each is refused", func(t *testing.T) {
		_, err := ValidateArgs([]string{"instance", "web", "instance", "db"}, defs, nil)
		if err == nil {
			t.Fatal("the line was accepted; want the duplicate keyword refused")
		}
		if !strings.Contains(err.Error(), `duplicate keyword "instance"`) {
			t.Errorf("refusal = %v, want the duplicate keyword named", err)
		}
	})

	t.Run("a flag's keyword is never a value", func(t *testing.T) {
		flagDefs := []ArgDef{
			mustArgDef(NewStringArg("name", nil, nil, ArgOptions{})),
			mustArgDef(NewFlagArg("force", ArgOptions{})),
		}
		validated, err := ValidateArgs([]string{"web", "force"}, flagDefs, nil)
		if err != nil {
			t.Fatalf("ValidateArgs refused: %v", err)
		}
		if !validated.Flag("force") {
			t.Error("force was not read as the flag")
		}
		if got, _ := validated.Value("name"); got != "web" {
			t.Errorf("name = %q, want web", got)
		}
	})
}

// TestTailJudgmentReadsAValueSpelledLikeAKeywordAsTheBinderDoes asks whether
// the tail judgment claims the same words the binder binds, so a value
// spelled like a keyword in either order is no leftover word and reaches the
// binder whole, on the line reader and on the model route.
//
// VALIDATES: keywordClaims reads keywordIsValueAt, as ValidateArgs does.
// PREVENTS: the judgment and the binder disagreeing on which word is a
// keyword, so a line the binder accepts is refused as holding a leftover word,
// or the reverse.
func TestTailJudgmentReadsAValueSpelledLikeAKeywordAsTheBinderDoes(t *testing.T) {
	tailFixture(t)
	defs := volumeDefs(t)
	withArgDefSource(t, func(string) ([]ArgDef, error) { return defs, nil })

	for _, words := range [][]string{
		{"instance", "instance", "web"},
		{"instance", "web", "instance"},
	} {
		line := tailPlainCommand + " " + strings.Join(words, " ")
		if got := canonicalOf(t, line); got != line {
			t.Errorf("CanonicalLine(%q) = %q, want it unchanged", line, got)
		}
		validated, err := ValidateModelArgs(tailPlainCommand, words, nil)
		if err != nil {
			t.Fatalf("model route refused %q: %v", words, err)
		}
		if got, _ := validated.Value("name"); got != "instance" {
			t.Errorf("model route %q: name = %q, want instance", words, got)
		}
		if got, _ := validated.Value("instance"); got != "web" {
			t.Errorf("model route %q: instance = %q, want web", words, got)
		}
	}
}

// TestLeftoverRefusalNamesTheKeywordOfALoneValue asks whether a lone leftover
// word that exactly one keyword-only leaf, whose keyword the line does not
// hold, accepts is refused with a fix typing it after that keyword, and
// whether every other leftover keeps the generic fix.
//
// VALIDATES: leftoverRefusal and keywordOnlyTaker (the main session's
// addendum (a) of spec-cli-command-rationalization-families): `clear bgp rib
// out * ipv4/unicast` gets the fix `clear bgp rib out * family ipv4/unicast`
// and a why naming the value's leaf.
// PREVENTS: a fix that drops the value the operator typed, or names a keyword
// the value does not belong to.
func TestLeftoverRefusalNamesTheKeywordOfALoneValue(t *testing.T) {
	tailFixture(t)
	selector := mustArgDef(NewStringArg("selector", nil, nil, ArgOptions{}))
	family := mustArgDef(NewEnumArg("family", []string{"ipv4/unicast", "ipv6/unicast"}, ArgOptions{KeywordOnly: true}))
	defs := []ArgDef{selector, family}
	withArgDefSource(t, func(string) ([]ArgDef, error) { return defs, nil })

	_, err := CanonicalLine(tailPlainCommand + " * ipv4/unicast")
	refusal := operatorError(t, err)
	if want := tailPlainCommand + " * family ipv4/unicast"; refusal.Fix() != want {
		t.Errorf("fix = %q, want %q", refusal.Fix(), want)
	}
	if want := "; ipv4/unicast is a value of family, typed after its keyword"; !strings.HasSuffix(refusal.Why(), want) {
		t.Errorf("why = %q, want it to end %q", refusal.Why(), want)
	}

	for _, tc := range []struct{ name, input, fix string }{
		{"two leftover words", tailPlainCommand + " * ipv4/unicast extra", tailPlainCommand + " * | peers"},
		{"no leaf accepts the word", tailPlainCommand + " * bogus", tailPlainCommand + " * | peers"},
		{"the keyword is typed", tailPlainCommand + " * family ipv4/unicast ipv6/unicast", tailPlainCommand + " * family ipv4/unicast | peers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CanonicalLine(tc.input)
			refusal := operatorError(t, err)
			if refusal.Fix() != tc.fix {
				t.Errorf("fix = %q, want %q", refusal.Fix(), tc.fix)
			}
			if strings.Contains(refusal.Why(), "typed after its keyword") {
				t.Errorf("why = %q, want no keyword named", refusal.Why())
			}
		})
	}

	t.Run("two keyword-only leaves accept the word", func(t *testing.T) {
		label := mustArgDef(NewStringArg("label", nil, nil, ArgOptions{KeywordOnly: true}))
		both := []ArgDef{selector, family, label}
		withArgDefSource(t, func(string) ([]ArgDef, error) { return both, nil })
		_, err := CanonicalLine(tailPlainCommand + " * ipv4/unicast")
		if refusal := operatorError(t, err); refusal.Fix() != tailPlainCommand+" * | peers" {
			t.Errorf("fix = %q, want the generic fix: two keywords take the word", refusal.Fix())
		}
	})

	// A command with a default selector reads one word as the selector's
	// value, so a word its kind refused keeps the `| limit` fix.
	t.Run("a default selector keeps the limit fix", func(t *testing.T) {
		RegisterDefaultSelector([]string{tailCommand}, SelectByKey("pair"))
		label := mustArgDef(NewStringArg("label", nil, nil, ArgOptions{KeywordOnly: true}))
		withArgDefSource(t, func(string) ([]ArgDef, error) { return []ArgDef{label}, nil })
		_, err := CanonicalLine(tailCommand + " nopair")
		refusal := operatorError(t, err)
		if refusal.Fix() != tailCommand+" | limit pair a/b" {
			t.Errorf("fix = %q, want the | limit fix of the selector", refusal.Fix())
		}
		if strings.Contains(refusal.Why(), "typed after its keyword") {
			t.Errorf("why = %q, want no keyword named", refusal.Why())
		}
	})
}
