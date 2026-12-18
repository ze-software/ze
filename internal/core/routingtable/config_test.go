// Design: docs/architecture/static-routes.md -- top-level routing-table config parsing
// Related: config.go -- ParseConfig

package routingtable

import "testing"

// VALIDATES: ParseConfig parses top-level `list routing-table` entries in both
// JSON string and JSON number delivery forms, tolerates augmented blocks such
// as `static` and optional `description`, and rejects built-in "default",
// reserved table IDs, missing/invalid IDs, and the retired nested `table` form.
// PREVENTS: augmented children breaking routing-table parsing, string-valued
// IDs failing coercion, or the retired nested `routing-table { table ... }`
// shape being silently accepted as empty.
func TestParseTopLevelRoutingTable(t *testing.T) {
	t.Run("top-level entries with augmented static and description", func(t *testing.T) {
		input := `{
			"routing-table": {
				"tproxy": {
					"id": "100",
					"description": "transparent proxy local delivery",
					"static": {
						"route": {
							"0.0.0.0/0": {"next": {"interface": {"lo": {}}}}
						}
					}
				},
				"lns": {
					"id": 200
				}
			}
		}`
		tables, err := ParseConfig(input)
		if err != nil {
			t.Fatalf("ParseConfig: %v", err)
		}
		if len(tables) != 2 {
			t.Fatalf("got %d tables, want 2", len(tables))
		}
		if tables["tproxy"] != 100 {
			t.Errorf("tproxy = %d, want 100", tables["tproxy"])
		}
		if tables["lns"] != 200 {
			t.Errorf("lns = %d, want 200", tables["lns"])
		}
	})

	t.Run("empty or absent routing-table section", func(t *testing.T) {
		for _, input := range []string{`{}`, `{"routing-table":{}}`} {
			tables, err := ParseConfig(input)
			if err != nil {
				t.Fatalf("ParseConfig(%s): %v", input, err)
			}
			if len(tables) != 0 {
				t.Errorf("ParseConfig(%s): got %d tables, want 0", input, len(tables))
			}
		}
	})

	t.Run("refuses invalid names, reserved IDs, and retired nested form", func(t *testing.T) {
		cases := []struct {
			name  string
			input string
		}{
			{"empty name", `{"routing-table":{"":{"id":"100"}}}`},
			{"built-in default name", `{"routing-table":{"default":{"id":"100"}}}`},
			{"missing id", `{"routing-table":{"lns":{}}}`},
			{"non-numeric id", `{"routing-table":{"lns":{"id":"abc"}}}`},
			{"negative id", `{"routing-table":{"lns":{"id":"-1"}}}`},
			{"overflow uint32", `{"routing-table":{"lns":{"id":"4294967296"}}}`},
			{"reserved id 0", `{"routing-table":{"lns":{"id":"0"}}}`},
			{"reserved id 254", `{"routing-table":{"lns":{"id":"254"}}}`},
			{"ze-reserved VRF range", `{"routing-table":{"lns":{"id":"1000"}}}`},
			{"ze-reserved policyroute range", `{"routing-table":{"lns":{"id":"2000"}}}`},
			{"ze-reserved ipsec range", `{"routing-table":{"lns":{"id":"3000"}}}`},
			{"non-map entry", `{"routing-table":{"lns":"100"}}`},
			{"retired nested table container", `{"routing-table":{"table":{"red":{"id":"100"}}}}`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := ParseConfig(tc.input); err == nil {
					t.Fatalf("ParseConfig(%s) accepted invalid input, want error", tc.input)
				}
			})
		}
	})
}
