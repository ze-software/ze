// Design: docs/architecture/config/syntax.md -- ze:required enforcement.
// Related: required.go -- CheckRequired

package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/configvalue"
)

// TestRequiredViolationNamesARepeatByItsWrittenKey checks a required field
// missing from an entry written under a key its list already held, delivered
// under a generated key with the written key recorded beside its fields.
//
// VALIDATES: the violation names the entry by the key the operator wrote, its
// path and its set hint address the entry by its storage key, and the hint,
// given a value, sets the field on that entry and not on the first entry
// written under the key.
// PREVENTS: a message naming a key no operator wrote (`edge#1`), and a hint
// that names the written key, which reaches the other entry.
func TestRequiredViolationNamesARepeatByItsWrittenKey(t *testing.T) {
	schema := NewSchema()
	schema.Define("target", listWithRequired([][]string{{"address"}},
		Field("address", Leaf(TypeString)),
	))
	data := map[string]any{"target": map[string]any{
		"edge":   map[string]any{"address": "192.0.2.1"},
		"edge#1": map[string]any{configvalue.ListKeyField: []any{"edge"}},
	}}

	violations := CheckRequired(schema, data)
	if len(violations) != 1 {
		t.Fatalf("violations = %v, want one", violations)
	}
	violation := violations[0]
	if violation.EntryKey != "edge" {
		t.Errorf("entry key = %q, want the key as written", violation.EntryKey)
	}
	if want := []string{"target", "edge#1", "address"}; !slices.Equal(violation.Path, want) {
		t.Errorf("path = %q, want %q", violation.Path, want)
	}
	if violation.SetHint != `set target "edge#1" address <value>` {
		t.Fatalf("set hint = %q", violation.SetHint)
	}

	tree := NewTree()
	first := NewTree()
	first.Set("address", "192.0.2.1")
	first.SetInactive(true)
	tree.AddListEntry("target", "edge", first)
	tree.AddListEntry("target", "edge", NewTree())
	line := strings.Replace(violation.SetHint, "<value>", "192.0.2.9", 1)
	if err := NewSetParser(schema).parseLine(tree, line, 1); err != nil {
		t.Fatalf("the hint does not parse: %v", err)
	}
	entries := tree.GetList("target")
	if len(entries) != 2 {
		t.Fatalf("the hint created an entry: %d entries", len(entries))
	}
	if address, _ := entries["edge#1"].Get("address"); address != "192.0.2.9" {
		t.Errorf("the repeat holds address %q, want the hint's value", address)
	}
	if address, _ := entries["edge"].Get("address"); address != "192.0.2.1" {
		t.Errorf("the first entry holds address %q, want it unchanged", address)
	}
}
