package lg

import "testing"

// TestExtractRoutesNormalizesFlatRows pins the shape `show rib` answers.
//
// It answers ONE envelope under `routes`, one row per route, each BGP row
// carrying `peer` and `direction` under `attributes` (or at top level in legacy
// producers). extractRoutes normalizes every row: lifting `attributes`,
// unwrapping attribute flag wrappers, and copying `peer` into `peer-address`.
//
// VALIDATES: a flat row reaches the graph with the two fields it reads.
// PREVENTS: an added payload key colliding with an existing branch that handles
// it wrongly and quietly.
func TestExtractRoutesNormalizesFlatRows(t *testing.T) {
	got := extractRoutes(map[string]any{
		"routes": []any{
			map[string]any{
				"peer":      "192.0.2.1",
				"direction": "received",
				"prefix":    "10.0.0.0/24",
				"as-path":   map[string]any{"value": "65001"},
			},
		},
	})

	if len(got) != 1 {
		t.Fatalf("extractRoutes answered %d rows, want 1", len(got))
	}
	row, ok := got[0].(map[string]any)
	if !ok {
		t.Fatalf("row is %T, want a record", got[0])
	}
	if row["peer-address"] != "192.0.2.1" {
		t.Errorf("peer-address = %v; a flat row names its peer in `peer` and the "+
			"graph reads `peer-address`", row["peer-address"])
	}
	if wrapped, isMap := row["as-path"].(map[string]any); isMap {
		t.Errorf("the attribute was not unwrapped, still %v", wrapped)
	}
}

// TestExtractRoutesLiftsNestedRouteAttributes pins the unified D-3 row
// `show rib | limit protocol bgp` answers for a received or advertised route:
// core fields (`prefix`, `family`, `protocol`, `next-hop`, ...) at top level
// and BGP metadata (`peer`, `direction`, `best`, path attributes) nested under
// `attributes` (internal/component/bgp/plugins/rib/rib_pipeline_row.go).
//
// VALIDATES: a received row reaches the page with its peer lifted to
// `peer-address`, its next hop and unwrapped AS path at the top of the row,
// and a non-nil core field is never overwritten by an attribute.
// PREVENTS: the looking glass rendering rows with no attributes over a full RIB.
func TestExtractRoutesLiftsNestedRouteAttributes(t *testing.T) {
	got := extractRoutes(map[string]any{
		"routes": []any{
			map[string]any{
				"family":   "ipv4/unicast",
				"prefix":   "10.0.0.0/24",
				"protocol": "bgp",
				"selected": false,
				"next-hop": "198.51.100.7",
				"attributes": map[string]any{
					"peer":      "192.0.2.1",
					"direction": "received",
					"best":      false,
					"as-path":   map[string]any{"value": "65001"},
					"prefix":    "attribute must not replace the row's prefix",
				},
			},
		},
	})

	if len(got) != 1 {
		t.Fatalf("extractRoutes answered %d rows, want 1", len(got))
	}
	row, ok := got[0].(map[string]any)
	if !ok {
		t.Fatalf("row is %T, want a record", got[0])
	}
	if row["next-hop"] != "198.51.100.7" {
		t.Errorf("next-hop = %v; the attributes must reach the top of the row", row["next-hop"])
	}
	if row["as-path"] != "65001" {
		t.Errorf("as-path = %v, want the unwrapped value", row["as-path"])
	}
	if row["prefix"] != "10.0.0.0/24" {
		t.Errorf("prefix = %v; an attribute overwrote a row field", row["prefix"])
	}
	if row["peer-address"] != "192.0.2.1" {
		t.Errorf("peer-address = %v, want the row's peer", row["peer-address"])
	}
	if _, kept := row["attributes"]; kept {
		t.Errorf("the attributes record stayed on the row after it was lifted")
	}
}

// TestExtractRoutesStillHandlesTheGroupedShape keeps the other producers
// working. The grouped shape is not dead: only `show rib` left it.
func TestExtractRoutesStillHandlesTheGroupedShape(t *testing.T) {
	got := extractRoutes(map[string]any{
		"adj-rib-in": map[string]any{
			"198.51.100.7": []any{
				map[string]any{"prefix": "10.0.0.0/24", "as-path": map[string]any{"value": "65002"}},
			},
		},
	})

	if len(got) != 1 {
		t.Fatalf("extractRoutes answered %d rows, want 1", len(got))
	}
	row, ok := got[0].(map[string]any)
	if !ok {
		t.Fatalf("row is %T, want a record", got[0])
	}
	if row["peer-address"] != "198.51.100.7" {
		t.Errorf("peer-address = %v, want the key the row was grouped under", row["peer-address"])
	}
	if wrapped, isMap := row["as-path"].(map[string]any); isMap {
		t.Errorf("the attribute was not unwrapped, still %v", wrapped)
	}
}

// TestExtractRoutesReadsTheBestPathEnvelope pins the unified D-3 shape
// `show rib | limit protocol bgp | best` answers: rows under `routes`, each
// carrying core fields (`prefix`, `family`, `protocol`, `selected`, `next-hop`,
// `ecmp-paths`, `age: null`) at top level and BGP metadata (`peer`, `best`,
// path attributes) nested under `attributes`
// (internal/component/bgp/plugins/rib/rib_pipeline_row.go).
//
// VALIDATES: best-path rows (the winner with `best: true` and a multipath
// sibling with `selected: true, best: false`) reach the route table with their
// prefix, attributes at top level, peer lifted to `peer-address`, and `best`
// preserved without relying on retired `best-path` or `best-peer` keys.
// PREVENTS: the best table rendering empty over a full Loc-RIB or conflating a
// multipath sibling with the election winner.
func TestExtractRoutesReadsTheBestPathEnvelope(t *testing.T) {
	got := extractRoutes(map[string]any{
		"routes": []any{
			map[string]any{
				"prefix":     "10.0.0.0/24",
				"family":     "ipv4/unicast",
				"protocol":   "bgp",
				"selected":   true,
				"next-hop":   "192.0.2.1",
				"age":        nil,
				"ecmp-paths": float64(2),
				"attributes": map[string]any{
					"peer":    "192.0.2.1",
					"best":    true,
					"as-path": map[string]any{"value": "65001"},
				},
			},
			map[string]any{
				"prefix":     "10.0.0.0/24",
				"family":     "ipv4/unicast",
				"protocol":   "bgp",
				"selected":   true,
				"next-hop":   "192.0.2.2",
				"age":        nil,
				"ecmp-paths": float64(2),
				"attributes": map[string]any{
					"peer":    "192.0.2.2",
					"best":    false,
					"as-path": map[string]any{"value": "65001"},
				},
			},
		},
	})

	if len(got) != 2 {
		t.Fatalf("extractRoutes answered %d rows, want 2", len(got))
	}
	winner, ok := got[0].(map[string]any)
	if !ok {
		t.Fatalf("row[0] is %T, want a record", got[0])
	}
	if winner["prefix"] != "10.0.0.0/24" {
		t.Errorf("prefix = %v, want 10.0.0.0/24", winner["prefix"])
	}
	if winner["peer-address"] != "192.0.2.1" {
		t.Errorf("peer-address = %v, want 192.0.2.1", winner["peer-address"])
	}
	if winner["next-hop"] != "192.0.2.1" {
		t.Errorf("next-hop = %v, want 192.0.2.1", winner["next-hop"])
	}
	if winner["as-path"] != "65001" {
		t.Errorf("as-path = %v, want the unwrapped value", winner["as-path"])
	}
	if winner["best"] != true {
		t.Errorf("winner best = %v, want true", winner["best"])
	}
	if winner["selected"] != true {
		t.Errorf("winner selected = %v, want true", winner["selected"])
	}

	sibling, ok := got[1].(map[string]any)
	if !ok {
		t.Fatalf("row[1] is %T, want a record", got[1])
	}
	if sibling["peer-address"] != "192.0.2.2" {
		t.Errorf("sibling peer-address = %v, want 192.0.2.2", sibling["peer-address"])
	}
	if sibling["best"] != false {
		t.Errorf("sibling best = %v, want false for a multipath sibling", sibling["best"])
	}
	if sibling["selected"] != true {
		t.Errorf("sibling selected = %v, want true for a multipath sibling", sibling["selected"])
	}
}
