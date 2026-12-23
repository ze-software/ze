// Design: docs/architecture/static-routes.md -- ze:reference source for configured routing-table names
// Related: reference.go -- routingTableReference

package routingtable

import (
	"slices"
	"testing"
)

// VALIDATES: routingTableReference returns sorted configured `routing { table }`
// entry names, omits the built-in "default" name and empty keys, and answers
// empty when no routing table entries are configured.
// PREVENTS: ze:reference "routing-table" reading a stale root path or
// accepting the built-in "default" table as a named routing table entry.
func TestRoutingTableReferenceSource(t *testing.T) {
	root := map[string]any{
		"routing": map[string]any{
			"table": map[string]any{
				"tproxy":  map[string]any{"id": "100", "static": map[string]any{}},
				"blue":    map[string]any{"id": "171"},
				"default": map[string]any{"id": "1"},
				"":        map[string]any{"id": "2"},
			},
			"rule": map[string]any{
				"tproxy-v4": map[string]any{"priority": "1100"},
			},
		},
	}
	answer := routingTableReference(root, nil)
	want := []string{"blue", "tproxy"}
	if !slices.Equal(answer.Names, want) {
		t.Fatalf("routingTableReference names = %v, want %v", answer.Names, want)
	}

	empty := routingTableReference(map[string]any{}, nil)
	if len(empty.Names) != 0 {
		t.Fatalf("empty root names = %v, want empty", empty.Names)
	}
}
