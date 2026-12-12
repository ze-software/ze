package command

import (
	"strings"
	"testing"
)

// VALIDATES: the refusal of a retired spelling answered by its any-word
// pattern says what the value kind of each more specific typed pattern
// expected, after the declared why, as the leftover-word refusal does; the
// refused word stays out of the fix (AC-11: `show bgp rpki roa foo` is
// refused with a why that states the prefix form).
// PREVENTS: RetiredRefusal giving the declared why alone and dropping the kind
// that refused the word, so the operator is not told what the word should be.
func TestRetiredRefusalCarriesRefusedKindWhy(t *testing.T) {
	roaCommand(t)
	prefixKind, registered := LookupValueKind(ValueKindPrefixOrAddress)
	if !registered {
		t.Fatalf("value kind %s is not registered", ValueKindPrefixOrAddress)
	}

	tail := []string{"roa", "foo"}
	refusal := RetiredRefusal("show roa-like", tail, MatchRetiredSpelling("show roa-like", tail))
	if want := "roa is a view; " + KindWhy(prefixKind); refusal.Why() != want {
		t.Errorf("why of roa foo = %q, want %q", refusal.Why(), want)
	}
	if refusal.Fix() != "show roa-like | roas | limit prefix <pfx>" {
		t.Errorf("fix of roa foo = %q", refusal.Fix())
	}
	if strings.Contains(refusal.Fix(), "foo") {
		t.Errorf("the fix copies the refused word: %q", refusal.Fix())
	}

	// Both typed `tie` patterns refused x, so `tie *` answers and both kinds
	// are named, sorted by kind name.
	tail = []string{"tie", "x"}
	refusal = RetiredRefusal("show roa-like", tail, MatchRetiredSpelling("show roa-like", tail))
	if want := "tie; " + KindWhy(digitsKind()) + "; " + KindWhy(evenKind()); refusal.Why() != want {
		t.Errorf("why of tie x = %q, want %q", refusal.Why(), want)
	}
}

// VALIDATES: a kind refused at the answering pattern's own specificity is not
// named: `tie <a>` accepts 7 and answers, so the even kind that `tie <b>`
// refused 7 with says nothing about the line; a literal spelling with no
// typed sibling keeps its declared why alone (AC-11).
// PREVENTS: a refusal explaining a form the operator's word was never judged
// against by the pattern that answered.
func TestRetiredRefusalOmitsKindsAtTheAnswersSpecificity(t *testing.T) {
	roaCommand(t)
	tail := []string{"tie", "7"}
	outcome := MatchRetiredSpelling("show roa-like", tail)
	if !outcome.Matched || outcome.Fix != "show roa-like | limit num 7" {
		t.Fatalf("tie 7: %+v; want the digits fix", outcome)
	}
	if len(outcome.RefusedKinds) != 0 {
		t.Errorf("RefusedKinds of tie 7 = %v, want none", outcome.RefusedKinds)
	}
	if refusal := RetiredRefusal("show roa-like", tail, outcome); refusal.Why() != "tie" {
		t.Errorf("why of tie 7 = %q, want the declared why alone", refusal.Why())
	}

	tail = []string{"roa", "special"}
	if refusal := RetiredRefusal("show roa-like", tail, MatchRetiredSpelling("show roa-like", tail)); refusal.Why() != "special is gone" {
		t.Errorf("why of roa special = %q, want the declared why alone", refusal.Why())
	}
}
