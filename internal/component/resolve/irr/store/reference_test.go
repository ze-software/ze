// Design: docs/architecture/irr-owner.md -- the AS-SET names a filter reference takes
package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// referencePattern compiles ReferenceASSetPattern the way config load does for
// a plugin that declares it.
func referencePattern(t *testing.T) *registry.DeclaredFilter {
	t.Helper()
	declared, err := registry.CompileFilterDeclarations("irr-test", []rpc.FilterDecl{{NamePattern: ReferenceASSetPattern}})
	if err != nil {
		t.Fatalf("the declaration is refused: %v", err)
	}
	return &declared[0]
}

// VALIDATES: AC-12 and AC-13, the names a filter reference takes. One table of
// names goes through ReferenceASSet and through the declared pattern, and both
// give the same verdict on each; an accepted name comes back in the spelling
// ASSetName gives, so both cases of one name form one key.
// PREVENTS: a name config load accepts and the filter cannot resolve, or the
// reverse; `default`, a bare number or a variable read as an AS-SET; and an
// AS number over 32 bits.
// METHOD: each name is judged by the function and by the pattern compiled
// through registry.CompileFilterDeclarations.
func TestReferenceASSetForms(t *testing.T) {
	pattern := referencePattern(t)
	for _, tc := range []struct {
		name string
		want string // empty when refused
	}{
		{"AS-TEST", "AS-TEST"},
		{"as-test", "AS-TEST"},
		{"As-Foo_Bar.Baz-9", "AS-FOO_BAR.BAZ-9"},
		{"AS64500:AS-CUSTOMERS", "AS64500:AS-CUSTOMERS"},
		{"as64500:as-customers", "AS64500:AS-CUSTOMERS"},
		{"AS-CUSTOMERS:AS64500", "AS-CUSTOMERS:AS64500"},
		{"AS1:AS2:AS-A:AS3:AS-B", "AS1:AS2:AS-A:AS3:AS-B"},
		{"RIPE::AS-TEST", "RIPE::AS-TEST"},
		{"ripe::as64500:as-test", "RIPE::AS64500:AS-TEST"},
		{"RIPE-NONAUTH::AS-TEST", "RIPE-NONAUTH::AS-TEST"},
		{"ARIN::AS-TEST", "ARIN::AS-TEST"},
		{"AFRINIC::AS-TEST", "AFRINIC::AS-TEST"},
		{"LEVEL3::AS-TEST", "LEVEL3::AS-TEST"},
		{"AS1", "AS1"},
		{"as65001", "AS65001"},
		{"AS999999999", "AS999999999"},
		{"AS1000000000", "AS1000000000"},
		{"AS4199999999", "AS4199999999"},
		{"AS4289999999", "AS4289999999"},
		{"AS4294967295", "AS4294967295"},
		{"AS4294967295:AS-X", "AS4294967295:AS-X"},

		{name: ""},
		{name: "default"},
		{name: "65001"},
		{name: "CUSTOMERS"},
		{name: "AS"},
		{name: "AS-"},
		{name: "AS0"},
		{name: "AS065001"},
		{name: "AS4294967296"},
		{name: "AS4300000000"},
		{name: "AS10000000000"},
		{name: "AS4294967296:AS-X"},
		{name: "AS0:AS-X"},
		{name: "AS64500:CUSTOMERS"},
		{name: "AS64500:AS64501"},
		{name: "AS64500:RS-ROUTES"},
		{name: "AS-TEST:RS-ROUTES"},
		{name: "AS-TEST:"},
		{name: ":AS-TEST"},
		{name: "AS64500::AS-TEST"},
		{name: "AS-ONE::AS-TWO"},
		{name: "::AS-TEST"},
		{name: "RIPE::"},
		{name: "RIPE::AS65001"},
		{name: "RIPE::ARIN::AS-TEST"},
		{name: "AS-A..B"},
		{name: "AS-A/B"},
		{name: "AS-TEST "},
		{name: " AS-TEST"},
		{name: "AS-TEST\n"},
		{name: "a\u017f-test"},
		{name: "$remote_as"},
		{name: "AS$remote_as"},
		{name: "AS$remote_as:AS-TEST"},
	} {
		got, err := ReferenceASSet(tc.name)
		if covers := pattern.Covers(tc.name); covers != (err == nil) {
			t.Errorf("%q: the declared pattern covers it %v, ReferenceASSet answers %q, %v", tc.name, covers, got, err)
		}
		if tc.want == "" {
			if !errors.Is(err, ErrReferenceForm) {
				t.Errorf("ReferenceASSet(%q) = %q, %v, want %v", tc.name, got, err, ErrReferenceForm)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("ReferenceASSet(%q) = %q, %v, want %q", tc.name, got, err, tc.want)
			continue
		}
		if key, keyErr := ASSetName(got); keyErr != nil || key != got {
			t.Errorf("ASSetName(%q) = %q, %v, want it unchanged", got, key, keyErr)
		}
	}
}

// VALIDATES: a name of 255 bytes is taken and one of 256 is refused, the one
// bound the pattern does not carry.
// PREVENTS: a reference whose dataset the store can never write, because a key
// segment is one file name.
// METHOD: judge AS- and as many letters as each length leaves.
func TestReferenceASSetLength(t *testing.T) {
	const head = "AS-"
	longest := head + strings.Repeat("A", referenceASSetMax-len(head))
	if got, err := ReferenceASSet(longest); err != nil || got != longest {
		t.Errorf("a name of %d bytes answers %v, want it taken", len(longest), err)
	}
	if got, err := ReferenceASSet(longest + "A"); !errors.Is(err, ErrReferenceTooLong) {
		t.Errorf("a name of %d bytes answers %q, %v, want %v", len(longest)+1, got, err, ErrReferenceTooLong)
	}
}
