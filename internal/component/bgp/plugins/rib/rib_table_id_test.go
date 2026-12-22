package rib

import "testing"

// VALIDATES: spec-vrf-2: `show rib bgp | limit table-id 254` keeps every row
// `| limit table default` keeps, another number keeps none, and an injected
// protocol's row, in none of Ze's tables, matches no number.
// PREVENTS: BGP refusing the key show rib declares, or listing its main-table
// routes under an instance table.
func TestProtocolRowsAnswerTableID(t *testing.T) {
	for _, tc := range []struct {
		value    string
		injected string
		want     bool
	}{
		{"254", "", true}, {"1001", "", false}, {"254", "bmp", false},
	} {
		stage, fault := buildValueFilterStage(rowKeyTableID, tc.value)
		if fault != "" {
			t.Fatalf("table-id %s refused: %s", tc.value, fault)
		}
		if got := routeTableIDMatch(stage.tableID)(RouteItem{injected: tc.injected}); got != tc.want {
			t.Errorf("table-id %s keeps a row injected by %q: %v, want %v", tc.value, tc.injected, got, tc.want)
		}
	}
}
