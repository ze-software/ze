// Detail: value_kind.go — the reason a value kind's check gives, carried into the refusal's why

package command

import (
	"strings"
	"testing"
)

// reasonCommand is a synthetic command whose one `| limit` key, its default
// selector, is typed with the test-reasoned kind.
const reasonCommand = "show reasontest"

// The why the test-reasoned kind gives without a reason, and the reason its
// check gives for a value holding two slashes.
const (
	reasonedPairForm = "A pair is two words joined by a slash"
	reasonTwoSlashes = "The value holds two slashes, and a pair holds one"
)

// checkReasonedPair accepts two words joined by one slash. A value holding two
// slashes is refused with reasonTwoSlashes, which names no part of the value;
// any other value is refused with no reason, so the form sentence speaks.
func checkReasonedPair(value string) (string, ValueVerdict, string) {
	switch strings.Count(value, "/") {
	case 1:
		return value, ValueAccepted, ""
	case 2:
		return "", ValueMalformed, reasonTwoSlashes
	}
	return "", ValueMalformed, ""
}

// reasonFixture empties the registries the judgment reads and declares
// reasonCommand with a `| limit pair` key of the test-reasoned kind, which is
// also its default selector.
func reasonFixture(t *testing.T) {
	t.Helper()
	t.Cleanup(EmptyPipeFiltersForTest())
	t.Cleanup(defaultSelectorRegistry.emptyForTest())
	t.Cleanup(retiredSpellingRegistry.emptyForTest())
	withArgDefSource(t, func(string) ([]ArgDef, error) { return nil, nil })
	registerValueKindForTest(t, ValueKind{
		Name: "test-reasoned", Noun: "pair", Plural: "pairs", Example: "a/b",
		Form: reasonedPairForm, Check: checkReasonedPair,
	})
	if err := RegisterCommandPath(reasonCommand); err != nil {
		t.Fatalf("record %s: %v", reasonCommand, err)
	}
	RegisterPipeFilters([]string{reasonCommand}, PipeFilter{
		Name: "limit", Description: "narrow", Argument: ArgText,
		Keys: []string{"pair"}, KeyKinds: map[string]string{"pair": "test-reasoned"},
	})
	RegisterDefaultSelector([]string{reasonCommand}, SelectByKey("pair"))
}

// VALIDATES: the reason a kind's check gives is the why of the `| limit`
// refusal, and a refusal with no reason keeps the kind's form sentence; the
// problem and the fix are unchanged, and the malformed value is not echoed.
// PREVENTS: a refusal that can only say what a value of the kind looks like
// when the check knows what is wrong with this one.
func TestJudgeKeyValueWhyIsTheCheckReason(t *testing.T) {
	reasonFixture(t)
	_, verdict, refusal := JudgeKeyValue(reasonCommand, reasonCommand, "limit", "pair", "x/y/z")
	if verdict != KeyValueRefused || refusal == nil {
		t.Fatalf("verdict %v, refusal %v; want refused", verdict, refusal)
	}
	if refusal.Why() != reasonTwoSlashes {
		t.Errorf("why %q, want the check's reason", refusal.Why())
	}
	if refusal.Problem() != "invalid pair in | limit pair" {
		t.Errorf("problem %q", refusal.Problem())
	}
	if refusal.Fix() != "show reasontest | limit pair a/b" {
		t.Errorf("fix %q", refusal.Fix())
	}
	if strings.Contains(refusal.Error(), "x/y/z") {
		t.Errorf("refusal echoes the malformed value: %q", refusal.Error())
	}

	_, verdict, refusal = JudgeKeyValue(reasonCommand, reasonCommand, "limit", "pair", "xyz")
	if verdict != KeyValueRefused || refusal == nil {
		t.Fatalf("verdict %v, refusal %v; want refused", verdict, refusal)
	}
	if refusal.Why() != reasonedPairForm {
		t.Errorf("why %q, want the form sentence when the check gives no reason", refusal.Why())
	}
}

// VALIDATES: a word typed after the command that its default selector's kind
// refuses is refused with the check's reason in the why, in place of the
// kind's form sentence.
// PREVENTS: the one-word shorthand losing the reason the pipe form gives.
func TestLeftoverRefusalWhyCarriesTheCheckReason(t *testing.T) {
	reasonFixture(t)
	_, err := CanonicalLine("show reasontest x/y/z")
	refusal := operatorError(t, err)
	if !strings.Contains(refusal.Why(), reasonTwoSlashes) {
		t.Errorf("why = %q, want the check's reason", refusal.Why())
	}
	if strings.Contains(refusal.Why(), reasonedPairForm) {
		t.Errorf("why = %q, want the reason in place of the form sentence", refusal.Why())
	}
	if refusal.Fix() != "show reasontest | limit pair a/b" {
		t.Errorf("fix = %q, want the pipe form with the kind's example", refusal.Fix())
	}
}

// VALIDATES: the unsigned-id kind says a number past 32 bits is too large,
// rather than restating its form.
// PREVENTS: an operator who typed a real number being told only what an ID is.
func TestJudgeKeyValueIDTooLargeSaysSo(t *testing.T) {
	widgetFilters(t)
	_, verdict, refusal := JudgeKeyValue("show widget", "show widget", "limit", "size", "4294967296")
	if verdict != KeyValueRefused || refusal == nil {
		t.Fatalf("verdict %v, refusal %v; want refused", verdict, refusal)
	}
	if refusal.Why() != reasonIDTooLarge {
		t.Errorf("why %q, want %q", refusal.Why(), reasonIDTooLarge)
	}
}

// VALIDATES: KindRefusal.Why gives the reason when there is one, the kind's
// own why when there is none, and nothing for a kind this build does not
// register.
// PREVENTS: a leftover or retired refusal dropping the reason, or naming a
// sentence for a kind nobody registered.
func TestKindRefusalWhy(t *testing.T) {
	reasonFixture(t)
	if got := (KindRefusal{Kind: "test-reasoned", Reason: reasonTwoSlashes}).Why(); got != reasonTwoSlashes {
		t.Errorf("with a reason: %q", got)
	}
	if got := (KindRefusal{Kind: "test-reasoned"}).Why(); got != reasonedPairForm {
		t.Errorf("with no reason: %q, want the form sentence", got)
	}
	if got := (KindRefusal{Kind: "test-unregistered"}).Why(); got != "" {
		t.Errorf("unregistered kind: %q, want none", got)
	}
}
