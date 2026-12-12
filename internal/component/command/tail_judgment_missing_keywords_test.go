// Design: docs/architecture/api/commands.md — the dispatcher judges the words after a command
// Related: tail_judgment.go — leftoverRefusal

package command

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: a refusal of several bare values names each missing mandatory
// keyword without guessing which value belongs to it.
// PREVENTS: suggesting the bare command for a positional RPF lookup, which
// still needs both family and address.
func TestLeftoverFixIncludesMissingKeywords(t *testing.T) {
	var defs []ArgDef
	for _, name := range []string{"family", "address", "detail"} {
		def, err := NewStringArg(name, nil, nil, ArgOptions{Mandatory: name != "detail", KeywordOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		defs = append(defs, def)
	}
	for _, tc := range []struct{ words, fix string }{
		{"ipv4/unicast 10.10.0.5", "family <family> address <address>"},
		{"family ipv4/unicast extra words", "family ipv4/unicast address <address>"},
	} {
		_, err := ReadDispatchLineWith("act demo guarded "+tc.words, guardedResolver(defs, ""))
		refusal, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("%q should be refused, got %v", tc.words, err)
		}
		if want := "act demo guarded " + tc.fix; refusal.Fix() != want {
			t.Errorf("fix %q, want %q", refusal.Fix(), want)
		}
	}
}
