// Design: docs/architecture/api/commands.md — per-command answer shape
// Related: rib.go — the declarations this file pins

package rib

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"

	// The BGP peer command plugin declares a child boundary on `show bgp`.
	// Importing it verifies that `show bgp rib` resolves to its own shape and
	// column orders regardless of package initialization order.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/peer"
)

// TestShowBgpRibResolvesToTab verifies AC-4: in a process that imports both
// command plugins, `show bgp rib` resolves to the `tab` shape and the column
// orders the rib command plugin declares, whatever order the two packages
// registered in.
//
// VALIDATES: AC-4.
// PREVENTS: an empty declaration erasing the rib plugin's declaration when
// package initialization runs another plugin second.
func TestShowBgpRibResolvesToTab(t *testing.T) {
	shape, declared := command.ShapeForCommand(cmdRibShow)
	if !declared {
		t.Fatalf("%s declares no shape, want %s", cmdRibShow, command.ShapeTab)
	}
	if shape != command.ShapeTab {
		t.Errorf("%s resolves to shape %s, want %s", cmdRibShow, shape, command.ShapeTab)
	}
	if orders := command.ColumnsForCommand(cmdRibShow); len(orders) == 0 {
		t.Errorf("%s resolves to no column order, want the ones rib.go declares", cmdRibShow)
	}

	// An empty declaration made again with the rib plugin's already in the
	// registry simulates the adverse initialization order and leaves the
	// registry holding what it held, so no cleanup is owed.
	command.RegisterShape([]string{cmdRibShow})
	command.RegisterColumns([]string{cmdRibShow})

	shape, declared = command.ShapeForCommand(cmdRibShow)
	if !declared || shape != command.ShapeTab {
		t.Errorf("after an empty declaration, %s resolves to shape %s (declared=%v), want %s",
			cmdRibShow, shape, declared, command.ShapeTab)
	}
	if orders := command.ColumnsForCommand(cmdRibShow); len(orders) == 0 {
		t.Errorf("after an empty declaration, %s resolves to no column order", cmdRibShow)
	}
}

// TestRibScalarPathsDeclareForThemselves holds `show bgp rib rpf` (the
// surviving scalar document command under `show bgp rib`) to declaring its own
// `doc` shape, refusing `| count`, and isolating its non-route column order
// from `show bgp rib`'s route columns, while retired subpaths inherit neither.
//
// VALIDATES: AC-16 and Stage 3 AC-5/AC-8 child boundary isolation.
// PREVENTS: `show bgp rib`'s `tab` shape or route columns leaking down onto
// `show bgp rib rpf` or retired subcommands.
func TestRibScalarPathsDeclareForThemselves(t *testing.T) {
	t.Run(cmdRibRPF, func(t *testing.T) {
		shape, declared := command.ShapeForCommand(cmdRibRPF)
		if !declared {
			t.Fatalf("%s declares no shape of its own", cmdRibRPF)
		}
		if shape != command.ShapeDoc {
			t.Errorf("%s resolves to %s, want %s: its answer holds no rows", cmdRibRPF, shape, command.ShapeDoc)
		}

		// The refusal an operator reaches, not the registry reading alone.
		_, _, errMsg := command.ProcessPipesDefaultFormatChecked(cmdRibRPF+" | count", "")
		if errMsg == "" {
			t.Errorf("%s | count was accepted; the answer holds no rows", cmdRibRPF)
		} else if !strings.Contains(errMsg, pipeOpCount) || !strings.Contains(errMsg, "one document") {
			t.Errorf("%s | count refusal = %q, want it to name count and say the answer is one document", cmdRibRPF, errMsg)
		}

		// The route column order must not reach a document that carries no route key.
		for _, order := range command.ColumnsForCommand(cmdRibRPF) {
			for _, name := range order {
				if name == fieldDirection || name == fieldPathID || name == fieldCommunities {
					t.Errorf("%s resolves the route column order (%v); it answers a document", cmdRibRPF, order)
					break
				}
			}
		}
	})

	// Retired subpaths must not inherit `show bgp rib`'s shape or columns.
	for _, retired := range []string{
		"show bgp rib status",
		"show bgp rib best",
		"show bgp rib best status",
		"show bgp rib protocol",
	} {
		t.Run("retired/"+retired, func(t *testing.T) {
			if _, has := command.ShapeForCommand(retired); has {
				t.Errorf("retired path %q inherited a shape", retired)
			}
			if orders := command.ColumnsForCommand(retired); len(orders) != 0 {
				t.Errorf("retired path %q inherited column orders %v", retired, orders)
			}
		})
	}
}

// TestRibBestDeclaresItsOwnRows holds unified `show bgp rib` (`| best` view)
// to declaring `ShapeTab`, the best-path row's column order, `| select prefix
// best-peer` ordering, and all four address fields (`address`, `peer`,
// `best-peer`, `next-hop`) for `| origin` and `| resolve`.
//
// VALIDATES: AC-14, AC-15, and Stage 3 AC-5/AC-K3 best-path view columns and
// address fields on `show bgp rib`.
// PREVENTS: best-path rows losing their column order or address decoration
// after `show bgp rib best` moved onto `show bgp rib | best`.
func TestRibBestDeclaresItsOwnRows(t *testing.T) {
	shape, declared := command.ShapeForCommand(cmdRibShow)
	if !declared || shape != command.ShapeTab {
		t.Fatalf("%s = %v/%v, want tab/declared", cmdRibShow, shape, declared)
	}

	orders := command.ColumnsForCommand(cmdRibShow)
	if len(orders) != 3 {
		t.Fatalf("%s declares %d column orders, want 3 (route, best-path, status)", cmdRibShow, len(orders))
	}
	for _, name := range orders[1] {
		if _, written := bestPathRow(t)[name]; !written {
			t.Errorf("%s best-path order declares column %q, which bestResult does not write", cmdRibShow, name)
		}
	}

	_, format, errMsg := command.ProcessPipesDefaultFormatChecked(cmdRibShow+" | best | select prefix best-peer", "")
	if errMsg != "" {
		t.Fatalf("%s | best | select prefix best-peer was refused: %s", cmdRibShow, errMsg)
	}
	answer := format(bestPathFixture)
	prefixAt := strings.Index(answer, fieldPrefix)
	peerAt := strings.Index(answer, fieldBestPeer)
	if prefixAt < 0 || peerAt < 0 {
		t.Fatalf("%s | best | select prefix best-peer answered %q, want both fields", cmdRibShow, answer)
	}
	if prefixAt > peerAt {
		t.Errorf("%s | best | select prefix best-peer put best-peer before prefix: %q", cmdRibShow, answer)
	}
	if strings.Contains(answer, "ipv4") {
		t.Errorf("%s | best | select kept the family column: %q", cmdRibShow, answer)
	}

	// `| origin` and `| resolve` walk all four declared address fields across
	// route rows, best-path rows, Adj-RIB-In rows, and status row arrays.
	fields := command.AddressFieldsForCommand(cmdRibShow)
	want := []string{fieldAddress, fieldPeer, fieldBestPeer, fieldNextHop}
	if len(fields) != len(want) {
		t.Fatalf("%s address fields = %v, want %v", cmdRibShow, fields, want)
	}
	for i, name := range want {
		if fields[i] != name {
			t.Errorf("%s address fields = %v, want %v", cmdRibShow, fields, want)
		}
	}
	if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(cmdRibShow+" | best | origin", ""); errMsg != "" {
		t.Errorf("%s | best | origin was refused: %s", cmdRibShow, errMsg)
	}
}

// TestRibBestFiltersSurviveDeclaration holds the command-owned pipe operations
// (`count`, `graph`, `histogram`, `reason`) on unified `show bgp rib` (`| best`
// view) to reaching `DeclaredOperations` rather than being intercepted by the
// generic row operator.
//
// VALIDATES: AC-22 and Stage 3 AC-5.
// PREVENTS: a declared `ShapeTab` changing which side of the boundary a
// command-owned operation is answered on.
func TestRibBestFiltersSurviveDeclaration(t *testing.T) {
	for _, filter := range []string{pipeOpCount, pipeOpGraph, pipeOpHistogram, pipeOpReason} {
		t.Run(filter, func(t *testing.T) {
			typed := cmdRibShow + " | best | " + filter
			commandPart, format, errMsg := command.ProcessPipesDefaultFormatChecked(typed, "")
			if errMsg != "" {
				t.Fatalf("%s was refused: %s", typed, errMsg)
			}
			if commandPart != cmdRibShow {
				t.Errorf("%s answered the command %q, want the command part as typed, %q", typed, commandPart, cmdRibShow)
			}

			// The operations reach the producer in the declared list, the one
			// carrier the dispatcher hands them in.
			line, err := command.ReadDispatchLine(typed)
			if err != nil {
				t.Fatalf("%s was refused by the dispatcher's read: %v", typed, err)
			}
			want := []command.PipeOperation{{Name: pipeOpBest}, {Name: filter}}
			if got := line.DeclaredOperations(); !slices.EqualFunc(got, want, samePipeOperation) {
				t.Errorf("%s declared %v, want %v", typed, got, want)
			}

			// The producer answers it, so the formatter must not fold the rows
			// into a number of its own. Feeding it a two-row answer and getting
			// "2" back would mean the row operator ran after all.
			answer := format(bestPathFixture)
			if answer == "2" || strings.Contains(answer, `"count": 2`) {
				t.Errorf("%s | %s was answered by the row operator: %q", cmdRibShow, filter, answer)
			}
		})
	}
}

// TestPeerRibDeclaresTheRouteShape verifies that unified `show bgp rib`
// declares `ShapeTab`, its three column orders (route, best-path, status), and
// all four address fields (`address`, `peer`, `best-peer`, `next-hop`), while
// retired `show bgp peer rib` declares none.
//
// VALIDATES: Stage 3 AC-3, AC-5, and AC-K3.
// PREVENTS: retired `show bgp peer rib` retaining route shape declarations or
// `show bgp rib` missing its column orders or address fields.
func TestPeerRibDeclaresTheRouteShape(t *testing.T) {
	shape, declared := command.ShapeForCommand(cmdRibShow)
	if !declared || shape != command.ShapeTab {
		t.Fatalf("%s = %v/%v, want tab/declared", cmdRibShow, shape, declared)
	}
	if orders := command.ColumnsForCommand(cmdRibShow); len(orders) != 3 {
		t.Fatalf("%s declares %d orders, want 3", cmdRibShow, len(orders))
	}
	if got, want := strings.Join(command.AddressFieldsForCommand(cmdRibShow), ","),
		strings.Join([]string{fieldAddress, fieldPeer, fieldBestPeer, fieldNextHop}, ","); got != want {
		t.Errorf("%s address fields = %q, want %q", cmdRibShow, got, want)
	}

	const retiredPeerRib = "show bgp peer rib"
	if _, has := command.ShapeForCommand(retiredPeerRib); has {
		t.Errorf("retired %s must not declare a shape", retiredPeerRib)
	}
	if orders := command.ColumnsForCommand(retiredPeerRib); len(orders) != 0 {
		t.Errorf("retired %s must not declare column orders, got %v", retiredPeerRib, orders)
	}
	if fields := command.AddressFieldsForCommand(retiredPeerRib); len(fields) != 0 {
		t.Errorf("retired %s must not declare address fields, got %v", retiredPeerRib, fields)
	}
}

// TestDeclaredColumnsExistInPayload holds every column name this package
// declares on `show bgp rib` (route, best-path, and row-array status orders)
// and `show bgp rib rpf` to being a key its producer writes.
//
// VALIDATES: AC-21 and Stage 3 AC-5/AC-8/AC-K3 for the surviving rib paths.
// PREVENTS: a declared column name that the payload never carries.
func TestDeclaredColumnsExistInPayload(t *testing.T) {
	routeRow := decodeFixture(t, `{"address":"198.51.100.1","peer":"edge1","direction":"received",`+
		`"family":"ipv4/unicast","prefix":"192.0.2.0/24","path-id":0,"next-hop":"198.51.100.1",`+
		`"as-path":{"value":[65001]},"origin":{"value":"igp"},"local-preference":{"value":100},`+
		`"med":{"value":0},"community":{"value":["65001:100"]},"attributes":{"next-hop":"198.51.100.1"}}`)
	// RIBManager.status, rib_commands.go: route-counts, route-counts-by-owner,
	// and gr-state are row arrays.
	statusRow := decodeFixture(t, `{"running":true,"peers":2,"routes-in":10,"routes-out":4,`+
		`"stale-routes":0,`+
		`"route-counts":[{"address":"192.0.2.1","in":10,"out":4}],`+
		`"route-counts-by-owner":[{"owner":1,"address":"192.0.2.1","in":10,"out":4}],`+
		`"gr-state":[{"address":"192.0.2.1","stale-at":"2026-08-24T00:00:00Z","restart-time":120,"expires-at":"2026-08-24T00:02:00Z"}]}`)
	// RIBManager.rpfLookup, rib_commands.go, the FOUND branch.
	rpfRow := decodeFixture(t, `{"source":"192.0.2.9","family":"ipv4/unicast","found":true,`+
		`"matched-prefix":"192.0.2.0/24","next-hop":"198.51.100.1","distance":20,"metric":0}`)

	ribOrders := command.ColumnsForCommand(cmdRibShow)
	if len(ribOrders) != 3 {
		t.Fatalf("%s declares %d column orders, want 3", cmdRibShow, len(ribOrders))
	}
	rpfOrders := command.ColumnsForCommand(cmdRibRPF)
	if len(rpfOrders) != 1 {
		t.Fatalf("%s declares %d column orders, want 1", cmdRibRPF, len(rpfOrders))
	}

	cases := []struct {
		name   string
		order  command.ColumnOrder
		record map[string]any
	}{
		{"rib_route", ribOrders[0], routeRow},
		{"rib_best", ribOrders[1], bestPathRow(t)},
		{"rib_status", ribOrders[2], statusRow},
		{cmdRibRPF, rpfOrders[0], rpfRow},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.order) == 0 {
				t.Fatalf("%s declares no column order", tc.name)
			}
			for _, col := range tc.order {
				if _, written := tc.record[col]; !written {
					t.Errorf("%s declares column %q; the producer writes %v", tc.name, col, sortedRecordKeys(tc.record))
				}
			}
		})
	}
}

// bestPathFixture is one `show bgp rib | best` answer, in the spelling
// bestResult and bestPathEnvelopeKey produce
// (internal/component/bgp/plugins/rib/rib_pipeline_best.go). "attributes"
// carries what enrichRouteMapFromEntry renders, next-hop among it
// (rib_attr_format.go).
const bestPathFixture = `{"best-path":[` +
	`{"family":"ipv4 unicast","prefix":"192.0.2.0/24","best-peer":"198.51.100.1",` +
	`"multipath-peers":["198.51.100.2"],"attributes":{"next-hop":"198.51.100.1","origin":"igp"}},` +
	`{"family":"ipv4 unicast","prefix":"203.0.113.0/24","best-peer":"198.51.100.2",` +
	`"multipath-peers":[],"attributes":{"next-hop":"198.51.100.2","origin":"igp"}}]}`

// bestPathRow answers the first row of bestPathFixture.
func bestPathRow(t *testing.T) map[string]any {
	t.Helper()

	envelope := decodeFixture(t, bestPathFixture)
	rows, isRows := envelope["best-path"].([]any)
	if !isRows || len(rows) == 0 {
		t.Fatalf("the best-path fixture carries no rows")
	}
	row, isRecord := rows[0].(map[string]any)
	if !isRecord {
		t.Fatalf("the first best-path row is %T, want a record", rows[0])
	}
	return row
}

// decodeFixture reads a fixture as an operator's chain reads an answer.
func decodeFixture(t *testing.T, payload string) map[string]any {
	t.Helper()

	var decoded map[string]any
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		t.Fatalf("fixture does not decode: %v", err)
	}
	return decoded
}

// sortedRecordKeys names a record's keys for a failure message.
func sortedRecordKeys(record map[string]any) []string {
	names := make([]string, 0, len(record))
	for name := range record {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
