// Design: docs/architecture/api/commands.md — the dispatcher judges the words after a command
// Related: tail_judgment.go — loneKeywordValue, the readings of a guarded line this file tests

package command

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// swappedReadingDefs answers the leaves of `act demo guarded`: a mandatory
// selector, a plain string when selectors is nil and an enum of selectors
// otherwise, and a keyword-only family beside it.
func swappedReadingDefs(t *testing.T, selectors []string) []ArgDef {
	t.Helper()
	var selector ArgDef
	var err error
	if selectors == nil {
		selector, err = NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true})
	} else {
		selector, err = NewEnumArg("selector", selectors, ArgOptions{Mandatory: true})
	}
	if err != nil {
		t.Fatal(err)
	}
	family, err := NewEnumArg("family", []string{"ipv4/unicast", "ipv6/unicast"}, ArgOptions{KeywordOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	return []ArgDef{selector, family}
}

// TestGuardedLineReadsTheKeywordOnlyValueInEitherOrder asks which reading the
// tail judgment gives a line of two bare words, one the guarded selector's
// and one a keyword-only leaf's typed without its keyword. The guarded leaf
// takes no word by position, so either word may be the family: a line the
// words read one way only is refused with that reading's fix, and a line they
// read both ways, or neither, is kept for the route's guard.
//
// VALIDATES: with the selector guarded, `ipv4/unicast *` gets the fix
// `act demo guarded * family ipv4/unicast` (the family typed first);
// `* ipv4/unicast` keeps the fix `* family ipv4/unicast`; `ipv4/unicast
// ipv6/unicast`, where either word may be the selector, reads unchanged and
// unrefused, as does a line whose selector refuses both words; a selector
// whose check accepts one word decides the order (`ipv4/unicast edge1` gets
// `edge1 family ipv4/unicast`); one word typed twice is one reading. With no
// guarded leaf, position decides, and the first word stays the selector. The
// problem names the family value as the word refused, even where position
// left the selector's word over (`ipv4/unicast *` names `ipv4/unicast`).
// PREVENTS: a fix that writes the first bare word as the selector when the
// line reads as well the other way (`clear bgp rib out ipv4/unicast
// ipv6/unicast` answered `clear bgp rib out ipv4/unicast family
// ipv6/unicast`), a fix naming a selector its leaf refuses, and a family typed
// before the selector left without its keyword hint.
// MUTATION: consider only the leftover word as the keyword-only value; the
// family typed first loses its fix and the ambiguous line is refused with
// the first word as the selector.
func TestGuardedLineReadsTheKeywordOnlyValueInEitherOrder(t *testing.T) {
	anySelector := swappedReadingDefs(t, nil)
	namedSelector := swappedReadingDefs(t, []string{"edge1", "edge2"})
	refused := []struct {
		name    string
		defs    []ArgDef
		guarded string
		line    string
		refused string
		why     string
		fix     string
	}{
		{"selector then family", anySelector, "selector", "act demo guarded * ipv4/unicast", "ipv4/unicast",
			"; ipv4/unicast is a value of family, typed after its keyword", "act demo guarded * family ipv4/unicast"},
		{"family then selector", anySelector, "selector", "act demo guarded ipv4/unicast *", "ipv4/unicast",
			"; ipv4/unicast is a value of family, typed after its keyword", "act demo guarded * family ipv4/unicast"},
		{"one word twice", anySelector, "selector", "act demo guarded ipv4/unicast ipv4/unicast", "ipv4/unicast",
			"; ipv4/unicast is a value of family, typed after its keyword", "act demo guarded ipv4/unicast family ipv4/unicast"},
		{"named selector second", namedSelector, "selector", "act demo guarded ipv4/unicast edge1", "ipv4/unicast",
			"; ipv4/unicast is a value of family, typed after its keyword", "act demo guarded edge1 family ipv4/unicast"},
		{"named selector first", namedSelector, "selector", "act demo guarded edge1 ipv6/unicast", "ipv6/unicast",
			"; ipv6/unicast is a value of family, typed after its keyword", "act demo guarded edge1 family ipv6/unicast"},
		{"unguarded, position decides", anySelector, "", "act demo guarded ipv4/unicast ipv6/unicast", "ipv6/unicast",
			"; ipv6/unicast is a value of family, typed after its keyword", "act demo guarded ipv4/unicast family ipv6/unicast"},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ReadDispatchLineWith(tt.line, guardedResolver(tt.defs, tt.guarded))
			refusal, isRefusal := errors.AsType[*opererr.Error](err)
			if !isRefusal {
				t.Fatalf("want the leftover refusal, got %v", err)
			}
			if want := `"` + tt.line + `" holds the word ` + tt.refused + `, which act demo guarded does not take`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "act demo guarded declares no argument, view or retired spelling that takes them" + tt.why; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if refusal.Fix() != tt.fix {
				t.Errorf("fix %q, want %q", refusal.Fix(), tt.fix)
			}
		})
	}

	kept := []struct {
		name string
		defs []ArgDef
		line string
	}{
		{"either word may be the selector", anySelector, "act demo guarded ipv4/unicast ipv6/unicast"},
		{"the selector refuses both words", namedSelector, "act demo guarded ipv4/unicast ipv6/unicast"},
	}
	for _, tt := range kept {
		t.Run(tt.name, func(t *testing.T) {
			read, err := ReadDispatchLineWith(tt.line, guardedResolver(tt.defs, "selector"))
			if err != nil {
				t.Fatalf("the line is the guard's, got refusal %v", err)
			}
			if read.Text() != tt.line {
				t.Errorf("the line must read as typed, got %q", read.Text())
			}
		})
	}
}
