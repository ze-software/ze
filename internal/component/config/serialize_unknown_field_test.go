package config

import (
	"reflect"
	"strings"
	"testing"
)

// TestFormatKeepsOneUndeclaredFieldInItsBlock formats a container whose only
// value is a name the schema does not declare (ze:allow-unknown-fields) and
// parses the result back.
//
// VALIDATES: the formatted text parses to the same map, and the undeclared
// field stays inside the braces of its container while a single declared leaf
// still takes the inline form.
// PREVENTS: the inline form `bag bgp.reactor.peer info`, which parseContainer
// refuses because it reads a brace-less child only when the container
// declares it. Two undeclared names never took the inline form, so only a
// config that sets one undeclared field was written back unparseable.
func TestFormatKeepsOneUndeclaredFieldInItsBlock(t *testing.T) {
	schema := NewSchema()
	schema.Define("system", &ContainerNode{
		children: map[string]Node{
			"bag": &ContainerNode{
				AllowUnknown: true,
				children: map[string]Node{
					"level": &LeafNode{Type: TypeString},
				},
				order: []string{"level"},
			},
		},
		order: []string{"bag"},
	})
	const input = "system {\n\tbag {\n\t\tbgp.reactor.peer info\n\t}\n}\n"
	source, err := NewParser(schema).Parse(input)
	if err != nil {
		t.Fatalf("the input does not parse: %v", err)
	}
	formatted := Serialize(source, schema)
	reparsed, err := NewParser(schema).Parse(formatted)
	if err != nil {
		t.Fatalf("formatted text does not parse: %v\n%s", err, formatted)
	}
	if !reflect.DeepEqual(source.ToMap(), reparsed.ToMap()) {
		t.Fatalf("formatted text lowers to another map\n%s", formatted)
	}
	if !strings.Contains(formatted, "bag {") {
		t.Errorf("the undeclared field left its block:\n%s", formatted)
	}

	// A declared leaf alone still takes the inline form: the refusal is for
	// the undeclared name, not for every single-value container block.
	declared, err := NewParser(schema).Parse("system {\n\tbag {\n\t\tlevel debug\n\t}\n}\n")
	if err != nil {
		t.Fatalf("the declared input does not parse: %v", err)
	}
	if inline := Serialize(declared, schema); !strings.Contains(inline, "bag level debug") {
		t.Errorf("a declared leaf lost its inline form:\n%s", inline)
	}
}
