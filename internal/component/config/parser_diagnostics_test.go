// Design: docs/architecture/config/syntax.md — corrective parser diagnostics.

package config

import (
	"slices"
	"strings"
	"testing"
)

// TestSchemaRefusalCarriesOriginalPath exercises a keyed ancestor and checks
// schema-derived corrections without pinning the entire error message. A
// presence container given a value keeps its slash path and write: line; an
// enumeration leaf's refusal names the same path, keyed ancestor included, in
// the words the operator types, and its fix: line is the corrected line.
func TestSchemaRefusalCarriesOriginalPath(t *testing.T) {
	policy := &ContainerNode{
		Presence: true,
		children: map[string]Node{
			"filters": &BracketLeafListNode{Type: TypeString},
			"final":   &LeafNode{Type: TypeString, Enums: []string{"accept", "reject"}},
		},
		order: []string{"filters", "final"},
	}
	schema := NewSchema()
	schema.Define("peer", &ListNode{
		KeyType:  TypeString,
		children: map[string]Node{"policy": policy},
		order:    []string{"policy"},
	})
	for _, tc := range []struct {
		input string
		path  string
		fix   string
	}{
		{"peer edge { policy [ one ]; }", "peer/edge/policy", "write: policy { filters [ VALUE ]; final <accept|reject>; }"},
		{"peer edge { policy { final permit; } }", "peer edge policy final: \"permit\" is not an accepted value", "\nfix: final <accept|reject>;"},
	} {
		_, err := NewParser(schema).Parse(tc.input)
		if err == nil {
			t.Fatalf("invalid input accepted: %s", tc.input)
		}
		for _, want := range []string{tc.path, tc.fix} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal %q lacks %q", err, want)
			}
		}
	}
	if _, err := NewParser(schema).Parse("peer edge { policy { filters [ one ]; final reject; } }"); err != nil {
		t.Fatalf("positive control refused: %v", err)
	}
	_, err := NewParser(schema).ParseAt("policy [ one ];", []string{"peer", "edge"})
	if err == nil {
		t.Fatal("invalid relative fragment accepted")
	}
	if !strings.Contains(err.Error(), "peer/edge/policy") {
		t.Fatalf("relative refusal lost editor context: %v", err)
	}
	for input, wants := range map[string][]string{
		"set peer edge policy [ one ]":      {"peer/edge/policy", "write:", "accept|reject"},
		"set peer edge policy final permit": {"peer edge policy final: \"permit\" is not an accepted value", "\nfix: set peer edge policy final <accept|reject>"},
	} {
		_, plainErr := NewSetParser(schema).Parse(input)
		_, _, metaErr := NewSetParser(schema).ParseWithMeta(input)
		for _, refusal := range []error{plainErr, metaErr} {
			if refusal == nil {
				t.Fatalf("invalid set input accepted: %s", input)
			}
			for _, want := range wants {
				if !strings.Contains(refusal.Error(), want) {
					t.Errorf("set refusal %q lacks %q", refusal, want)
				}
			}
		}
	}
}

// TestUnclosedListSaysWhatToWrite checks the refusal of a bracket list that does
// not close in its own statement.
//
// VALIDATES: the refusal names the line the list stops on, the leaf-list and the
// end it met, and its fix is the whole list on one line, the members of the
// lines below included, for a plain and a bracket leaf-list alike. The printed
// line parses. A list with no `]` of its own takes no word of the next
// statement, and a long list is not printed whole.
// PREVENTS: "expected item or ']' in to, got SEMICOLON", which names no line to
// write.
func TestUnclosedListSaysWhatToWrite(t *testing.T) {
	const why = `Ze ends a statement at ";" and at the end of a line that ends with a value, so the members of a list and its "]" are on one line`
	schema := NewSchema()
	schema.Define("block", Container(
		Field("plain", &ValueOrArrayNode{Type: TypeString}),
		Field("bracket", &BracketLeafListNode{Type: TypeString}),
		Field("other", Leaf(TypeString)),
	))
	for _, tc := range []struct {
		name    string
		list    string // LEAF stands for the leaf-list.
		line    string
		end     string
		fix     string
		example bool // The fix holds a placeholder, so it is no line to parse.
	}{
		{name: "members on several lines", list: "LEAF [\n  a\n  b\n];\n", line: "3",
			end: "the end of the statement", fix: "LEAF [ a b ];"},
		{name: "second line closes the list", list: "LEAF [ a\n  \"b c\" d ]\n", line: "2",
			end: "the end of the statement", fix: `LEAF [ a "b c" d ];`},
		{name: "semicolon inside the list", list: "LEAF [ a; b ];\n", line: "2",
			end: "the end of the statement", fix: "LEAF [ a b ];"},
		{name: "deactivated list stays deactivated", list: "inactive: LEAF [ a\n b ];\n", line: "2",
			end: "the end of the statement", fix: "inactive: LEAF [ a b ];"},
		{name: "no closing bracket", list: "LEAF [ a b;\nother x;\n", line: "2",
			end: "the end of the statement", fix: "LEAF [ a b ];"},
		{name: "next statement holds a list", list: "LEAF [ a b\nLEAF [ c ];\n", line: "2",
			end: "the end of the statement", fix: "LEAF [ a b ];"},
		{name: "brace in the list", list: "LEAF [ a { b } ];\n", line: "2",
			end: `"{"`, fix: "LEAF [ a ];"},
		{name: "no member", list: "LEAF [ {\n", line: "2",
			end: `"{"`, fix: "LEAF [ <member> ];", example: true},
		{name: "more members than the fix writes out", list: "LEAF [ 1 2 3 4 5\n 6 7 8 9 10 ];\n", line: "2",
			end: "the end of the statement", fix: "LEAF [ 1 2 3 4 5 6 7 8 <the other 2 members> ];", example: true},
	} {
		for _, leaf := range []string{"plain", "bracket"} {
			t.Run(tc.name+"/"+leaf, func(t *testing.T) {
				_, err := NewParser(schema).Parse("block {\n" + strings.ReplaceAll(tc.list, "LEAF", leaf) + "}\n")
				if err == nil {
					t.Fatal("a list that does not close was accepted")
				}
				fix := strings.ReplaceAll(tc.fix, "LEAF", leaf)
				want := "line " + tc.line + ": " + leaf + `: the list has no "]" before ` + tc.end + "\n" + why + "\nfix: " + fix
				if err.Error() != want {
					t.Fatalf("refusal:\n%s\nwant:\n%s", err, want)
				}
				if tc.example {
					return
				}
				if _, err := NewParser(schema).Parse("block {\n" + fix + "\n}\n"); err != nil {
					t.Fatalf("the printed line does not parse: %v", err)
				}
			})
		}
	}
	_, err := NewParser(schema).Parse("block {\nplain [ a")
	if err == nil {
		t.Fatal("a list cut off by the end of the file was accepted")
	}
	if !strings.Contains(err.Error(), "\nfix: plain [ a ];") {
		t.Fatalf("refusal at the end of the file names no line to write: %v", err)
	}
}

// TestTreeValidatorRegistrationRefusesInvalidHandlers checks programmer errors
// without adding callbacks to the process-global registry.
func TestTreeValidatorRegistrationRefusesInvalidHandlers(t *testing.T) {
	if err := RegisterTreeValidator("", func(*Tree) error { return nil }); err == nil {
		t.Fatal("unnamed tree validator registered")
	}
	if err := RegisterTreeValidator("invalid-nil-handler", nil); err == nil {
		t.Fatal("nil tree validator registered")
	}
}

// TestTreeValidatorRegistrationRejectsDuplicate exercises the registry's error
// boundary, independently of whether any production component registered itself.
func TestTreeValidatorRegistrationRejectsDuplicate(t *testing.T) {
	name := t.Name()
	if err := RegisterTreeValidator(name, func(*Tree) error { return nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		treeValidators.Lock()
		defer treeValidators.Unlock()
		for i, registered := range treeValidators.functions {
			if registered.name == name {
				treeValidators.functions = slices.Delete(treeValidators.functions, i, i+1)
				return
			}
		}
	})
	if err := RegisterTreeValidator(name, func(*Tree) error { return nil }); err == nil {
		t.Fatal("duplicate tree validator registration accepted")
	}
}
