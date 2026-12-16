package command

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Synthetic commands of the tail-judgment tests. The paths are recorded once
// (RegisterCommandPath keeps a compiled-in path for the process) and named so
// no other test of the package types them.
const (
	tailCommand      = "show tailtest"
	tailChild        = "show tailtest history"
	tailPlainCommand = "show tailplain"
)

// testPairKind is a synthetic kind judged by form: two words joined by a
// slash, answered lowercased.
func testPairKind() ValueKind {
	return ValueKind{
		Name: "test-pair", Noun: "pair", Plural: "pairs", Example: "a/b",
		Form: "A pair is two words joined by a slash",
		Check: func(value string) (string, ValueVerdict, string) {
			if !strings.Contains(value, "/") {
				return "", ValueMalformed, ""
			}
			return strings.ToLower(value), ValueAccepted, ""
		},
	}
}

// tailFixture empties every registry the judgment reads for one test,
// records the synthetic command paths, and declares on `show tailtest` a view
// `peers`, a pipe alias `tailview`, and a `| limit` with an untyped `name`, a
// `color` of kind test-color and a `pair` of kind test-pair. `show tailplain`
// declares the same view and nothing else.
func tailFixture(t *testing.T) {
	t.Helper()
	t.Cleanup(EmptyPipeFiltersForTest())
	t.Cleanup(EmptyAliasesForTest())
	t.Cleanup(defaultSelectorRegistry.emptyForTest())
	withArgDefSource(t, func(string) ([]ArgDef, error) { return nil, nil })
	registerValueKindForTest(t, testColorKind())
	registerValueKindForTest(t, testPairKind())
	for _, path := range []string{tailCommand, tailChild, tailPlainCommand} {
		if err := RegisterCommandPath(path); err != nil {
			t.Fatalf("record %s: %v", path, err)
		}
	}
	RegisterPipeFilters([]string{tailCommand},
		PipeFilter{Name: "peers", Description: "peer rows", Argument: ArgNone},
		PipeFilter{
			Name: "limit", Description: "narrow", Argument: ArgText,
			Keys:     []string{"name", "color", "pair"},
			KeyKinds: map[string]string{"color": "test-color", "pair": "test-pair"},
		},
	)
	RegisterAliases([]string{tailCommand}, Alias{Name: "tailview", Expansion: "select name"})
	RegisterPipeFilters([]string{tailPlainCommand},
		PipeFilter{Name: "peers", Description: "peer rows", Argument: ArgNone},
	)
}

// operatorError fails the test unless err is an operator error, and answers it.
func operatorError(t *testing.T, err error) *opererr.Error {
	t.Helper()
	if err == nil {
		t.Fatal("the line was accepted; want an operator refusal")
	}
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("refusal %v is not an operator error", err)
	}
	return refusal
}

// canonicalOf answers CanonicalLine(input), failing the test on a refusal.
func canonicalOf(t *testing.T, input string) string {
	t.Helper()
	got, err := CanonicalLine(input)
	if err != nil {
		t.Fatalf("CanonicalLine(%q) refused: %v", input, err)
	}
	return got
}

// TestCanonicalLineChildWins asks whether a word naming a child command
// dispatches the child, even on a command that declares a default selector.
//
// VALIDATES: AC-9 order, the child command first (`show l2tp tunnel history`).
// PREVENTS: the default selector taking a child's name as its value.
func TestCanonicalLineChildWins(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	if got := canonicalOf(t, "show tailtest history"); got != "show tailtest history" {
		t.Errorf("child line = %q, want it unchanged", got)
	}
}

// TestCanonicalLineKeywordClaimsTheWord asks whether a word a keyword of the
// model claims, and the value after it, stay arguments on a command that
// declares a default selector.
//
// VALIDATES: AC-9 order, a word a keyword claims before a view or the
// default selector (`show policy test export update <hex>`).
// PREVENTS: a modifier keyword or its value refused as a leftover word.
func TestCanonicalLineKeywordClaimsTheWord(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	port, err := NewStringArg("port", nil, nil, ArgOptions{})
	if err != nil {
		t.Fatalf("build a definition: %v", err)
	}
	withArgDefSource(t, func(string) ([]ArgDef, error) { return []ArgDef{port}, nil })
	if got := canonicalOf(t, "show tailtest port peers"); got != "show tailtest port peers" {
		t.Errorf("keyword line = %q, want it unchanged: peers is the value of port", got)
	}
}

// TestCanonicalLineViewWordRewritten asks whether a lone word naming a view of
// the command, a pipe operation or a pipe alias, is rewritten into its pipe
// stage byte for byte, ahead of any chain typed after it.
//
// VALIDATES: AC-9, a view word runs that view (`show bmp peers` as
// `show bmp | peers`); departure 1 of the spec.
// PREVENTS: the view word refused, or passed to the handler as an argument.
func TestCanonicalLineViewWordRewritten(t *testing.T) {
	tailFixture(t)
	for _, tc := range []struct{ input, want string }{
		{"show tailtest peers", "show tailtest | peers"},
		{"show tailtest PEERS | json", "show tailtest | peers | json"},
		{"show tailtest tailview", "show tailtest | tailview"},
		{"show tailplain peers", "show tailplain | peers"},
	} {
		if got := canonicalOf(t, tc.input); got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

// TestCanonicalLinePositionalLeafTakesTheWord asks whether an open positional
// leaf takes a word before the default selector can.
//
// VALIDATES: AC-9 order, an open positional leaf before the default key.
// PREVENTS: a declared leaf's value rewritten into `| limit`.
func TestCanonicalLinePositionalLeafTakesTheWord(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	leaf, err := NewStringArg("interface", nil, nil, ArgOptions{})
	if err != nil {
		t.Fatalf("build a definition: %v", err)
	}
	withArgDefSource(t, func(string) ([]ArgDef, error) { return []ArgDef{leaf}, nil })
	if got := canonicalOf(t, "show tailtest eth0"); got != "show tailtest eth0" {
		t.Errorf("leaf line = %q, want it unchanged: eth0 is the leaf's value", got)
	}
}

// TestCanonicalLineDefaultKeyJudgedByKind asks whether one word becomes the
// default key's value when the key's kind accepts it, in its canonical
// spelling, and is refused with the kind's why when the kind refuses it.
//
// VALIDATES: AC-9 default selector rewrite; AC-10, the why says what the type
// expected.
// PREVENTS: an unchecked word run as a `| limit` value, or a refusal that does
// not say what the key takes.
func TestCanonicalLineDefaultKeyJudgedByKind(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("color"))
	if got := canonicalOf(t, "show tailtest RED | json"); got != "show tailtest | limit color red | json" {
		t.Errorf("accepted word = %q, want the canonical value under | limit color", got)
	}
	_, err := CanonicalLine("show tailtest blue")
	refusal := operatorError(t, err)
	if !strings.Contains(refusal.Why(), "Registered colors are green, red") {
		t.Errorf("why = %q, want what the color kind expected", refusal.Why())
	}
	if refusal.Fix() != "show tailtest | limit color red" {
		t.Errorf("fix = %q, want the pipe form with the kind's example, pasteable", refusal.Fix())
	}
	if strings.Contains(refusal.Fix(), "blue") {
		t.Errorf("fix %q copies the refused word", refusal.Fix())
	}
}

// TestCanonicalLineFirstSelector asks whether a `| first` default selector
// takes a positive count and refuses any other word.
//
// VALIDATES: AC-9, `show log recent 50` as `| first 50`.
func TestCanonicalLineFirstSelector(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectFirst())
	if got := canonicalOf(t, "show tailtest 50"); got != "show tailtest | first 50" {
		t.Errorf("count line = %q, want | first 50", got)
	}
	_, err := CanonicalLine("show tailtest fifty")
	if refusal := operatorError(t, err); refusal.Fix() != "show tailtest | first <n>" {
		t.Errorf("fix = %q, want the | first usage", refusal.Fix())
	}
}

// TestCanonicalLineTwoWordsRefused asks whether two leftover words are refused
// with the `| limit` fix rather than either filling the selector.
//
// VALIDATES: AC-9, two words never fill a selector.
func TestCanonicalLineTwoWordsRefused(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	_, err := CanonicalLine("show tailtest edge1 edge2")
	refusal := operatorError(t, err)
	if refusal.Fix() != "show tailtest | limit name <name>" {
		t.Errorf("fix = %q, want the | limit usage", refusal.Fix())
	}
	if !strings.Contains(refusal.Why(), "never two or more") {
		t.Errorf("why = %q, want it to say one word fills the selector", refusal.Why())
	}
}

// TestLeftoverFixCarriesTheKindExample asks whether the leftover-word
// refusal's fix carries the example of the kind the `| limit` key declares, so
// it runs when pasted, for the default key and for a command with no default
// key alike, and keeps usage text for a key that names no kind.
//
// VALIDATES: item 11 of the Phase C audit (AC-10's fix): `show tailtest | limit
// pair a/b`, the test-pair kind's example, never `<pair>`.
// PREVENTS: a fix holding angle-bracket usage text the operator must edit
// before it runs, where the key's kind names a value it accepts.
func TestLeftoverFixCarriesTheKindExample(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("pair"))
	_, err := CanonicalLine("show tailtest x/y z/w")
	if refusal := operatorError(t, err); refusal.Fix() != "show tailtest | limit pair a/b" {
		t.Errorf("default key fix = %q, want the pair kind's example", refusal.Fix())
	}

	const keyed = "show tailkeyed"
	if err := RegisterCommandPath(keyed); err != nil {
		t.Fatalf("record %s: %v", keyed, err)
	}
	RegisterPipeFilters([]string{keyed}, PipeFilter{
		Name: "limit", Description: "narrow", Argument: ArgText,
		Keys: []string{"color"}, KeyKinds: map[string]string{"color": "test-color"},
	})
	_, err = CanonicalLine(keyed + " stray")
	if refusal := operatorError(t, err); refusal.Fix() != keyed+" | limit color red" {
		t.Errorf("no default key fix = %q, want the first key's kind example", refusal.Fix())
	}
}

// TestCanonicalLineOperationWordInLongerLineRefused asks whether a pipe
// operation typed inside a longer line is refused with the line in pipe form
// as its fix, on a command that declares no selector too.
//
// VALIDATES: AC-9 and AC-10, an operation word elsewhere in a longer line is
// refused and its fix names the pipe form.
func TestCanonicalLineOperationWordInLongerLineRefused(t *testing.T) {
	tailFixture(t)
	_, err := CanonicalLine("show tailtest limit name edge1")
	refusal := operatorError(t, err)
	if !strings.Contains(refusal.Problem(), "limit is a pipe operation of show tailtest") {
		t.Errorf("problem = %q, want it to name the operation", refusal.Problem())
	}
	if refusal.Fix() != "show tailtest | limit name edge1" {
		t.Errorf("fix = %q, want the line in pipe form", refusal.Fix())
	}
}

// TestCanonicalLineOperationWordAfterAnotherWordRefused asks whether a pipe
// operation typed after another word, or first in another letter case, gets
// the operation-word refusal with the line in pipe form as its fix, and a tail
// holding the same operation after a different word gets the same refusal.
//
// VALIDATES: AC-9 and AC-10, `show tailtest old peers` and `show tailtest LIMIT
// name old` are refused as operations typed as arguments: no command declares
// a former spelling that answers before that refusal (the 2026-12-13 row of
// docs/architecture/api/commands.md); AC-120, `show tailtest LIMIT old`, a
// keyed operation followed by no key it declares, gets the leftover-word
// refusal, never a pipe-form fix the partition would refuse.
// PREVENTS: a line holding an operation word reaching any refusal but the
// operation-word one, its fix moving the operation to the wrong word, or a fix
// that is itself refused.
func TestCanonicalLineOperationWordAfterAnotherWordRefused(t *testing.T) {
	tailFixture(t)
	const why = "show tailtest runs its own pipe operations, which are typed after a pipe; one word alone runs as its view"
	for _, tc := range []struct{ input, problem, fix string }{
		{"show tailtest old peers", "peers is a pipe operation of show tailtest, not an argument", "show tailtest old | peers"},
		{"show tailtest LIMIT name old", "LIMIT is a pipe operation of show tailtest, not an argument", "show tailtest | LIMIT name old"},
	} {
		_, err := CanonicalLine(tc.input)
		refusal := operatorError(t, err)
		if refusal.Problem() != tc.problem {
			t.Errorf("problem of %q = %q, want the operation-word refusal %q", tc.input, refusal.Problem(), tc.problem)
		}
		if refusal.Why() != why {
			t.Errorf("why of %q = %q, want %q", tc.input, refusal.Why(), why)
		}
		if refusal.Fix() != tc.fix {
			t.Errorf("fix of %q = %q, want the line in pipe form %q", tc.input, refusal.Fix(), tc.fix)
		}
	}

	// A keyed operation followed by no key it declares would be refused in
	// pipe form too (`| LIMIT old` names no key), so the words are leftover:
	// the leftover-word refusal answers, its fix the default selector's form.
	_, err := CanonicalLine("show tailtest LIMIT old")
	refusal := operatorError(t, err)
	if refusal.Problem() != `"show tailtest LIMIT old" holds the words LIMIT old, which show tailtest does not take` {
		t.Errorf("problem of a keyed operation with no key = %q, want the leftover-word refusal", refusal.Problem())
	}
	if refusal.Fix() != "show tailtest | limit name <name>" {
		t.Errorf("fix of a keyed operation with no key = %q, want the default selector's pipe form", refusal.Fix())
	}

	_, err = CanonicalLine("show tailtest new peers")
	refusal = operatorError(t, err)
	if !strings.Contains(refusal.Problem(), "peers is a pipe operation of show tailtest") {
		t.Errorf("problem = %q, want the operation-word refusal for a tail no spelling matches", refusal.Problem())
	}
	if refusal.Fix() != "show tailtest new | peers" {
		t.Errorf("fix = %q, want the line in pipe form", refusal.Fix())
	}
	_, err = CanonicalLine("show tailtest limit name edge1")
	if refusal := operatorError(t, err); refusal.Fix() != "show tailtest | limit name edge1" {
		t.Errorf("fix = %q, want the operation-word refusal's pipe form", refusal.Fix())
	}
}

// TestCanonicalLineKeywordOnlyLeafTakesNoBareWord asks whether a keyword-only
// leaf (ze:keyword-only) is claimed by its keyword alone and never takes a
// bare word as an open positional leaf, so the bare word reaches the default
// selector.
//
// VALIDATES: AC-9 order, an open positional leaf is one a spare word may fill
// (`show l2tp session 7` as `show l2tp session | limit id 7` beside the
// keyword-only `tunnel-id`, `listener` and `expected-id` qualifiers).
// PREVENTS: a keyword-only qualifier swallowing the default selector's value
// or a stray pair of words.
func TestCanonicalLineKeywordOnlyLeafTakesNoBareWord(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	qualifier := mustArgDef(NewStringArg("tunnel-id", nil, nil, ArgOptions{KeywordOnly: true}))
	withArgDefSource(t, func(string) ([]ArgDef, error) { return []ArgDef{qualifier}, nil })

	for _, tc := range []struct{ input, want string }{
		{"show tailtest edge1", "show tailtest | limit name edge1"},
		{"show tailtest all", "show tailtest | limit name all"},
		{"show tailtest tunnel-id 5 edge1", "show tailtest tunnel-id 5 | limit name edge1"},
		{"show tailtest tunnel-id 5", "show tailtest tunnel-id 5"},
	} {
		if got := canonicalOf(t, tc.input); got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}

	_, err := CanonicalLine("show tailtest id 7")
	refusal := operatorError(t, err)
	if want := `"show tailtest id 7" holds the words id 7, which show tailtest does not take`; refusal.Problem() != want {
		t.Errorf("problem = %q, want the leftover-word refusal %q", refusal.Problem(), want)
	}
	if refusal.Fix() != "show tailtest | limit name <name>" {
		t.Errorf("fix = %q, want the | limit usage", refusal.Fix())
	}
}

// TestCanonicalLineUndeclaredCommandRefusesItsWords asks whether a command
// that declares no leaf and no default selector refuses
// a word that names none of its views, alone or beside another word, on the
// line reader and on the model route alike, while its view word still runs.
//
// VALIDATES: AC-10, every word left over after a command's declared grammar
// is refused with a problem, a why and a fix, whatever the command declares.
// PREVENTS: a word after a command that declares no default selector passing
// through to its handler unjudged (the escape
// judgeTailWords and judgeResolvedTail held before AC-10 was switched on).
func TestCanonicalLineUndeclaredCommandRefusesItsWords(t *testing.T) {
	tailFixture(t)
	for _, tc := range []struct{ input, typed string }{
		{"show tailplain eth0", "show tailplain eth0"},
		{"show tailplain a b | json", "show tailplain a b"},
	} {
		_, err := CanonicalLine(tc.input)
		refusal := operatorError(t, err)
		if !strings.Contains(refusal.Problem(), tc.typed) {
			t.Errorf("CanonicalLine(%q) problem = %q, want it to quote %q", tc.input, refusal.Problem(), tc.typed)
		}
		if !strings.Contains(refusal.Problem(), "does not take") {
			t.Errorf("CanonicalLine(%q) problem = %q, want the leftover-word refusal", tc.input, refusal.Problem())
		}
		if refusal.Fix() != "show tailplain | peers" {
			t.Errorf("CanonicalLine(%q) fix = %q, want the command's view in pipe form", tc.input, refusal.Fix())
		}
	}

	_, err := ValidateModelArgs(tailPlainCommand, []string{"eth0"}, nil)
	if refusal := operatorError(t, err); !strings.Contains(refusal.Problem(), "does not take") {
		t.Errorf("model route problem = %q, want the leftover-word refusal", refusal.Problem())
	}

	if got := canonicalOf(t, "show tailplain peers"); got != "show tailplain | peers" {
		t.Errorf("view line = %q, want the view still run", got)
	}
}

// TestLeftoverRefusalNamesTheViews asks whether the refusal of a word after a
// command with no default selector names the command's views, read from its
// own registrations: its pipe operations that take no argument and its pipe
// aliases, sorted, the first of them its fix. An operation that takes an
// argument runs no view alone, so it is not named.
//
// VALIDATES: item (e) of the Phase C audit: `show host bogus` names the
// sections `show host` offers (cpu, kernel, ...) as the retired
// RefuseShowHostPositionalArgs did, from the registry rather than a hand list.
// PREVENTS: a refusal that tells the operator a word is wrong without naming
// the words that are right; a views list kept beside the registrations.
func TestLeftoverRefusalNamesTheViews(t *testing.T) {
	tailFixture(t)
	const viewed = "show tailviews"
	if err := RegisterCommandPath(viewed); err != nil {
		t.Fatalf("record %s: %v", viewed, err)
	}
	RegisterPipeFilters([]string{viewed},
		PipeFilter{Name: "status", Description: "health", Argument: ArgNone},
		PipeFilter{Name: "get", Description: "one section", Argument: ArgText},
	)
	RegisterAliases([]string{viewed},
		Alias{Name: "kernel", Expansion: "get kernel"},
		Alias{Name: "cpu", Expansion: "get cpu"},
	)

	_, err := CanonicalLine(viewed + " bogus")
	refusal := operatorError(t, err)
	if !strings.Contains(refusal.Why(), "its views, typed after a pipe, are cpu, kernel, status") {
		t.Errorf("why = %q, want the views sorted", refusal.Why())
	}
	if strings.Contains(refusal.Why(), "get") {
		t.Errorf("why = %q names get, an operation that takes an argument", refusal.Why())
	}
	if refusal.Fix() != viewed+" | cpu" {
		t.Errorf("fix = %q, want the first view in pipe form", refusal.Fix())
	}
}

// TestLeftoverFixKeepsDeclaredView asks which view a refusal suggests when
// the operator followed a registered alias with an extra argument.
//
// VALIDATES: AC-10, the fix runs the requested view in pipe form.
// PREVENTS: suggesting the alphabetically first branch of a different query.
func TestLeftoverFixKeepsDeclaredView(t *testing.T) {
	tailFixture(t)
	RegisterAliases([]string{tailPlainCommand}, Alias{Name: "tailview", Expansion: "get peers"})
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	for _, tc := range []struct{ input, want string }{
		{"show tailplain TAILVIEW 192.0.2.1", "show tailplain | tailview"},
		{"show tailplain password tailview", "show tailplain | peers"},
		{"show tailtest tailview 192.0.2.1", "show tailtest | limit name <name>"},
	} {
		_, err := CanonicalLine(tc.input)
		if got := operatorError(t, err).Fix(); got != tc.want {
			t.Errorf("fix for %q = %q, want %q", tc.input, got, tc.want)
		}
	}

	// The leaf consumes "password", so the first leftover word looks
	// exactly like a declared view but is a credential.
	leaf := mustArgDef(NewStringArg("interface", nil, nil, ArgOptions{}))
	withArgDefSource(t, func(string) ([]ArgDef, error) { return []ArgDef{leaf}, nil })
	_, err := CanonicalLine("show tailplain password tailview extra")
	refusal := operatorError(t, err)
	if strings.Contains(refusal.Problem(), "tailview") || !strings.Contains(refusal.Problem(), "holds the words <redacted> extra") {
		t.Errorf("problem = %q, want the credential masked", refusal.Problem())
	}
	if refusal.Fix() != "show tailplain password | peers" {
		t.Errorf("fix = %q, want the fallback view with its pipe intact", refusal.Fix())
	}
}

// TestCanonicalLineLimitValueJudgedByKind asks whether a typed
// `| limit <key> <value>` is refused by its key's kind with problem, why and
// fix, and replaced by the canonical value when accepted; an untyped key keeps
// its value.
//
// VALIDATES: AC-11, `| limit <key> <value>` judged by the key's kind before
// the command runs.
// PREVENTS: a value the kind refuses answered with no rows.
func TestCanonicalLineLimitValueJudgedByKind(t *testing.T) {
	tailFixture(t)
	_, err := CanonicalLine("show tailtest | peers | limit pair foo")
	refusal := operatorError(t, err)
	if refusal.Problem() != "invalid pair in | limit pair" {
		t.Errorf("problem = %q, want the kind's malformed wording", refusal.Problem())
	}
	if refusal.Why() != "A pair is two words joined by a slash" {
		t.Errorf("why = %q, want the kind's form sentence", refusal.Why())
	}
	if refusal.Fix() != "show tailtest | peers | limit pair a/b" {
		t.Errorf("fix = %q, want the operations typed before the key and the example", refusal.Fix())
	}
	if got := canonicalOf(t, "show tailtest | limit color GREEN | json"); got != "show tailtest | limit color green | json" {
		t.Errorf("accepted value = %q, want its canonical spelling", got)
	}
	if got := canonicalOf(t, "show tailtest | limit name Edge1"); got != "show tailtest | limit name Edge1" {
		t.Errorf("untyped value = %q, want the line unchanged", got)
	}
}

// TestCanonicalLineEmptyLimitValueJudgedByKind asks whether an empty quoted
// value of a typed key, `| limit <key> ""`, is refused by the key's kind with
// its problem, why and fix, in the order the operations were typed, while the
// partition's own refusal stands where the kind has no say: an untyped key,
// and a `| limit` typed after a residual operation.
//
// VALIDATES: AC-11, and commands.md design decisions "A value the key's type
// refuses is refused with a problem, a why and a fix" for the empty value,
// which the partition refused first with a generic sentence and no why.
// PREVENTS: the partition's earlier guard hiding the kind's refusal, a fix
// that repeats a chain the partition refuses (`| json | limit pair a/b`), and
// a kind that answers ValueUnknown for "" worded `unknown color ` with
// nothing after it.
func TestCanonicalLineEmptyLimitValueJudgedByKind(t *testing.T) {
	tailFixture(t)
	for _, tc := range []struct{ input, problem, fix string }{
		{`show tailtest | limit pair ""`, "invalid pair in | limit pair", "show tailtest | limit pair a/b"},
		{`show tailtest | peers | limit pair ""`, "invalid pair in | limit pair", "show tailtest | peers | limit pair a/b"},
		// The empty value is typed first, so its refusal answers before the
		// refusal of the value typed after it.
		{`show tailtest | limit pair "" | limit color blue`, "invalid pair in | limit pair", "show tailtest | limit pair a/b"},
		// test-color answers ValueUnknown for every value it does not hold.
		{`show tailtest | limit color ""`, "invalid color in | limit color", "show tailtest | limit color red"},
	} {
		_, err := CanonicalLine(tc.input)
		refusal := operatorError(t, err)
		if refusal.Problem() != tc.problem {
			t.Errorf("%s: problem = %q, want %q", tc.input, refusal.Problem(), tc.problem)
		}
		if refusal.Why() == "" {
			t.Errorf("%s: the refusal gives no why", tc.input)
		}
		if refusal.Fix() != tc.fix {
			t.Errorf("%s: fix = %q, want %q", tc.input, refusal.Fix(), tc.fix)
		}
	}
	_, err := CanonicalLine(`show tailtest | limit pair ""`)
	if why := operatorError(t, err).Why(); why != "A pair is two words joined by a slash" {
		t.Errorf("why = %q, want the kind's form sentence", why)
	}
	for input, want := range map[string]string{
		`show tailtest | limit name ""`:         "non-empty value",
		`show tailtest | json | limit pair ""`:  "before json",
		`show tailtest | json | limit color ""`: "before json",
		`show tailtest | limit name "" | peers`: "non-empty value",
		`show tailtest | peers | limit name ""`: "non-empty value",
	} {
		line, err := ReadDispatchLine(input)
		if err != nil {
			t.Fatalf("ReadDispatchLine(%q) = %v, want the partition's refusal in the residual chain", input, err)
		}
		refusal := line.ResidualRefusal()
		if refusal == nil {
			t.Fatalf("%s: ResidualRefusal = nil, want the partition's refusal", input)
		}
		if !strings.Contains(refusal.Error(), want) {
			t.Errorf("%s: refusal = %q, want it to hold %q", input, refusal.Error(), want)
		}
	}
}

// TestCanonicalLineMissingLimitValueJudgedByKind asks whether a typed key with
// no value after it, `| limit <key>`, is refused by the key's kind with an
// operator error whose fix is the whole line, the operations typed before the
// key included, with the key followed by its kind's example; and whether an
// untyped key, which has no example, says what it takes and is fixed by the
// command's help rather than by a placeholder.
//
// VALIDATES: spec-show-rib-3-sysrib AC-15, and commands.md design decisions
// "A value the key's type refuses is refused with a problem, a why and a fix"
// for the value never typed, which the partition refused with a plain
// sentence whose fix carried the placeholder `<value>`.
// PREVENTS: a missing value answered with `use: | limit pair <value>`, a fix
// that does not run when pasted, a fix that drops the command or the stages
// typed before the key, and a fix that names a key other than the one typed.
func TestCanonicalLineMissingLimitValueJudgedByKind(t *testing.T) {
	tailFixture(t)
	for _, tc := range []struct{ input, problem, why, fix string }{
		// test-pair is judged by form: its why is the form sentence.
		{
			"show tailtest | limit pair", "missing pair in | limit pair",
			"A pair is two words joined by a slash", "show tailtest | limit pair a/b",
		},
		{
			"show tailtest | peers | limit PAIR", "missing pair in | limit pair",
			"A pair is two words joined by a slash", "show tailtest | peers | limit pair a/b",
		},
		// The missing value is typed first, so its refusal answers before the
		// value typed after it is judged.
		{
			"show tailtest | limit pair | limit color blue", "missing pair in | limit pair",
			"A pair is two words joined by a slash", "show tailtest | limit pair a/b",
		},
		// test-color enumerates its values: its why lists them.
		{
			"show tailtest | limit color", "missing color in | limit color",
			"Registered colors are green, red", "show tailtest | limit color red",
		},
		{
			"show tailtest | limit color green | limit pair", "missing pair in | limit pair",
			"A pair is two words joined by a slash", "show tailtest | limit color green | limit pair a/b",
		},
	} {
		_, err := CanonicalLine(tc.input)
		refusal := operatorError(t, err)
		if refusal.Problem() != tc.problem {
			t.Errorf("%s: problem = %q, want %q", tc.input, refusal.Problem(), tc.problem)
		}
		if refusal.Why() != tc.why {
			t.Errorf("%s: why = %q, want %q", tc.input, refusal.Why(), tc.why)
		}
		if refusal.Fix() != tc.fix {
			t.Errorf("%s: fix = %q, want %q", tc.input, refusal.Fix(), tc.fix)
		}
		if strings.Contains(refusal.Error(), "<value>") {
			t.Errorf("%s: refusal %q carries the placeholder <value>", tc.input, refusal.Error())
		}
		if _, readErr := ReadDispatchLine(tc.input); readErr == nil {
			t.Errorf("%s: ReadDispatchLine accepted the line; want the dispatcher to refuse it", tc.input)
		}
	}

	_, err := CanonicalLine("show tailtest | limit name")
	refusal := operatorError(t, err)
	if refusal.Problem() != "missing value in | limit name" {
		t.Errorf("untyped key: problem = %q, want the missing value named", refusal.Problem())
	}
	if want := "show tailtest | limit name takes one value after the key"; !strings.Contains(refusal.Why(), want) {
		t.Errorf("untyped key: why = %q, want it to hold %q", refusal.Why(), want)
	}
	if refusal.Fix() != `show command help "show tailtest"` {
		t.Errorf("untyped key: fix = %q, want the command's help", refusal.Fix())
	}
	if strings.Contains(refusal.Error(), "<") {
		t.Errorf("untyped key: refusal %q carries a placeholder", refusal.Error())
	}
}

// TestCanonicalLineKeepsInvocationFlags asks whether a client's invocation
// flag typed after a command, with its value, is left out of the judgment and
// kept on the line where it was typed, while the value word beside it is still
// judged as the default selector's value.
//
// VALIDATES: the judgment sees only the command's words: `show data cat
// --path <store> <key>` keeps `--path <store>` for the daemon's flag refusal
// and the local `--path` route, and runs `<key>` as `| limit key <key>`.
// PREVENTS: a flag and its value judged as leftover or selector words, which
// refused the line before the flag refusal or the local route could read it.
func TestCanonicalLineKeepsInvocationFlags(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	declareFlagsForTest(t, storePathFlag)
	for _, tc := range []struct{ input, want string }{
		{"show tailtest --path /tmp/store edge1", "show tailtest --path /tmp/store | limit name edge1"},
		{"show tailtest edge1 --path=/tmp/store", "show tailtest --path=/tmp/store | limit name edge1"},
		{"show tailtest --path /tmp/store", "show tailtest --path /tmp/store"},
		{"show tailtest --path /tmp/store peers", "show tailtest --path /tmp/store | peers"},
	} {
		if got := canonicalOf(t, tc.input); got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
	_, err := CanonicalLine("show tailtest --path /tmp/store edge1 edge2")
	refusal := operatorError(t, err)
	if strings.Contains(refusal.Problem(), "--path") {
		t.Errorf("problem = %q names the flag; want only the words the command does not take", refusal.Problem())
	}
}

// TestCanonicalLinePairsOnlyDeclaredValueFlags asks whether a flag takes the
// word after it only when its path declares it as taking a value: a declared
// value-less flag and an undeclared flag stand alone, and the word after them
// is judged as the command's own word.
//
// VALIDATES: item 12 of the Phase C audit: `show tailtest --verbose edge1`
// runs as `show tailtest --verbose | limit name edge1` when `--verbose` is
// declared without a value, and so does an undeclared `--quiet`.
// PREVENTS: a value-less flag swallowing the selector word typed after it, so
// the command answered every subject instead of the one named.
func TestCanonicalLinePairsOnlyDeclaredValueFlags(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	declareFlagsForTest(t,
		storePathFlag,
		registry.FlagSpec{Name: "--verbose", Description: "more", ValueHint: registry.FlagValueNone},
	)
	for _, tc := range []struct{ input, want string }{
		{"show tailtest --verbose edge1", "show tailtest --verbose | limit name edge1"},
		{"show tailtest --quiet edge1", "show tailtest --quiet | limit name edge1"},
		{"show tailtest edge1 --verbose", "show tailtest --verbose | limit name edge1"},
		{"show tailtest --path /tmp/store --verbose edge1", "show tailtest --path /tmp/store --verbose | limit name edge1"},
	} {
		if got := canonicalOf(t, tc.input); got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
	// The pairing is the declaring path's alone: on the path that declares
	// `--path` as taking a value, the word after it is the store; on a path
	// that declares no flag, `--path` stands alone, so the same word is the
	// command's own word, its default selector's value.
	const flagless = "show tailflagless"
	if err := RegisterCommandPath(flagless); err != nil {
		t.Fatalf("record %s: %v", flagless, err)
	}
	RegisterPipeFilters([]string{flagless}, PipeFilter{
		Name: "limit", Description: "narrow", Argument: ArgText, Keys: []string{"name"},
	})
	RegisterDefaultSelector([]string{flagless}, SelectByKey("name"))
	for _, tc := range []struct{ input, want string }{
		{"show tailtest --path edge1", "show tailtest --path edge1"},
		{flagless + " --path edge1", flagless + " --path | limit name edge1"},
	} {
		if got := canonicalOf(t, tc.input); got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

// TestCanonicalLineKeepsUndeclaredFlagLines asks whether a line holding a
// flag its path does not declare, whose other words the judgment would
// refuse, is kept as typed rather than refused with a line the operator never
// typed, while a line whose flags are all declared is still refused.
//
// VALIDATES: `show route --limit 50` reaches the daemon's flag refusal, which
// names `--limit`, instead of a leftover refusal quoting "show route 50": an
// undeclared flag may take the word after it, and nothing says whether it
// does, so the words around it are not judged by a guess.
// PREVENTS: a refusal that drops the flag the operator typed and names a
// line they never typed.
func TestCanonicalLineKeepsUndeclaredFlagLines(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("color"))
	declareFlagsForTest(t, storePathFlag)

	for _, input := range []string{
		"show tailtest --limit 50",
		"show tailtest --limit=50 edge1 edge2",
		"show tailtest --path /tmp/store --limit 50",
	} {
		if got := canonicalOf(t, input); got != input {
			t.Errorf("CanonicalLine(%q) = %q, want the line kept as typed for the flag refusal", input, got)
		}
	}

	// Every flag declared: the judgment still refuses the words it does not take.
	_, err := CanonicalLine("show tailtest --path /tmp/store edge1 edge2")
	refusal := operatorError(t, err)
	if !strings.Contains(refusal.Problem(), "edge2") {
		t.Errorf("problem = %q, want the words the command does not take", refusal.Problem())
	}
}

// TestStreamLineReadsTheCanonicalLine asks whether the stream route reads the
// line the one-shot route reads: one word after a streaming command with a
// default selector reaches its handler as `| limit <key> <word>`, and a word
// the key's kind refuses is refused before the stream opens.
//
// VALIDATES: AC-9 on the stream route (`monitor interface rate eth0` streams
// as `monitor interface rate | limit name eth0`), one judgment for every route.
// PREVENTS: the selector word dropped or passed as a token, so the stream
// answers every subject instead of the one named.
func TestStreamLineReadsTheCanonicalLine(t *testing.T) {
	tailFixture(t)
	const path = "monitor tailstream"
	if err := RegisterCommandPath(path); err != nil {
		t.Fatalf("record %s: %v", path, err)
	}
	RegisterPipeFilters([]string{path}, PipeFilter{
		Name: "limit", Description: "narrow", Argument: ArgText,
		Keys: []string{"name", "color"}, KeyKinds: map[string]string{"color": "test-color"},
	})
	RegisterDefaultSelector([]string{path}, SelectByKey("name"))

	line, err := ReadStreamLine(path+" eth0", StreamRenderingEngine)
	if err != nil {
		t.Fatalf("ReadStreamLine refused the selector word: %v", err)
	}
	if words := line.Words(); !slices.Equal(words, []string{"monitor", "tailstream"}) {
		t.Errorf("stream words = %q, want the command alone", words)
	}
	want := []PipeOperation{{Name: "limit", Args: []string{"name", "eth0"}}}
	if got := line.DeclaredOperations(); !slices.EqualFunc(got, want, sameLocalPipeOperation) {
		t.Errorf("declared operations = %+v, want %+v", got, want)
	}

	const colored = "monitor tailstreamcolor"
	if err := RegisterCommandPath(colored); err != nil {
		t.Fatalf("record %s: %v", colored, err)
	}
	RegisterPipeFilters([]string{colored}, PipeFilter{
		Name: "limit", Description: "narrow", Argument: ArgText,
		Keys: []string{"color"}, KeyKinds: map[string]string{"color": "test-color"},
	})
	RegisterDefaultSelector([]string{colored}, SelectByKey("color"))
	if _, err := ReadStreamLine(colored+" blue", StreamRenderingEngine); err == nil {
		t.Error("ReadStreamLine accepted a word the selector key's kind refuses; want it refused before the stream opens")
	}
}

// TestOfflineRouteHandsTheCanonicalLine asks whether the offline route hands
// its fallback the words of the same canonical line its pipe plan comes from:
// a view word typed after the command reaches the handler as its declared
// pipe operation alone, never also as a positional word.
//
// VALIDATES: AC-9 on the offline route, one judgment for every route
// (`show host cpu` offline runs as `show host | cpu`, as on the daemon).
// PREVENTS: the handler reading the raw word `peers` as an argument while the
// plan runs it as `| peers`, so its own positional refusal answers instead.
func TestOfflineRouteHandsTheCanonicalLine(t *testing.T) {
	tailFixture(t)
	const path = "show tailoffline"
	if err := RegisterCommandPath(path); err != nil {
		t.Fatalf("record %s: %v", path, err)
	}
	RegisterPipeFilters([]string{path}, PipeFilter{Name: "peers", Description: "peer rows", Argument: ArgNone})
	var tokens []string
	var operations []PipeOperation
	handled := false
	if err := RegisterOfflineDataFallback(path, func(args ValidatedArgs, _ DaemonUnanswered) LocalAnswer {
		handled = true
		tokens, operations = args.Tokens(), args.PipeOperations()
		return LocalAnswer{Payload: map[string]any{"ok": true}}
	}); err != nil {
		t.Fatal(err)
	}
	var code int
	var served bool
	captureStderr(t, func() {
		code, served = serveOfflineCause(path+" peers", noListenerCause())
	})
	if !served || code != 0 {
		t.Fatalf("exit = %d served %v, want the fallback's answer", code, served)
	}
	if !handled {
		t.Fatal("the fallback never ran")
	}
	if len(tokens) != 0 {
		t.Errorf("handler tokens = %q, want none: peers is the view, not an argument", tokens)
	}
	want := []PipeOperation{{Name: "peers"}}
	if !slices.EqualFunc(operations, want, sameLocalPipeOperation) {
		t.Errorf("handler pipe operations = %+v, want %+v", operations, want)
	}
}

// TestCanonicalLineUnknownCommandUnchanged asks whether a line naming no known
// command is answered unchanged, for its route to refuse.
func TestCanonicalLineUnknownCommandUnchanged(t *testing.T) {
	tailFixture(t)
	const input = "show nosuchtail peers"
	if got := canonicalOf(t, input); got != input {
		t.Errorf("CanonicalLine(%q) = %q, want it unchanged", input, got)
	}
}
