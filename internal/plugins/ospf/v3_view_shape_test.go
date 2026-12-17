// Design: docs/architecture/api/commands.md -- a plugin declares its own answer shape
// Related: register.go -- commandDecls, the declarations under test
// Related: debug_wiring.go -- v3Views, the producers whose answers are rendered

package ospf

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestOSPFv3ViewDeclsMatchV3Views checks that the per-address-family views commandDecls
// lists by hand are exactly the views v3Views serves, each declared as a table led by the
// instance identity.
//
// Method: commandDecls names each view a second time, as a literal `./le cli dispatch
// check` can read, so v3Views (debug_wiring.go) is the source and this compares the copy
// with it in both directions. Every v3Views key must have exactly one declaration, of shape
// table, whose columns start `address-family`, `instance-id`. Every declaration whose
// columns name both identity keys must be a v3Views key or one of the two Router
// Information views, which declare `af` first. No two declarations may share a columns
// slice, because the engine keeps the slice each declaration hands it.
func TestOSPFv3ViewDeclsMatchV3Views(t *testing.T) {
	decls := commandDecls()
	byName := make(map[string]rpc.CommandDecl, len(decls))
	owners := map[*string]string{}
	for _, decl := range decls {
		if _, seen := byName[decl.Name]; seen {
			t.Errorf("%q is declared twice", decl.Name)
		}
		byName[decl.Name] = decl
		if len(decl.Columns) == 0 {
			continue
		}
		if other, shared := owners[&decl.Columns[0]]; shared {
			t.Errorf("%q and %q share one columns slice", decl.Name, other)
		}
		owners[&decl.Columns[0]] = decl.Name
	}

	lead := []string{keywordAddressFamily, fieldInstanceID}
	for name := range v3Views {
		decl, declared := byName[name]
		if !declared {
			t.Errorf("v3Views serves %q, which commandDecls does not declare", name)
			continue
		}
		if decl.Shape != rpc.AnswerTypeTable {
			t.Errorf("%q declares shape %q, want %q", name, decl.Shape, rpc.AnswerTypeTable)
		}
		if len(decl.Columns) < len(lead) || !slices.Equal(decl.Columns[:len(lead)], lead) {
			t.Errorf("%q declares columns %v, want them to start %v", name, decl.Columns, lead)
		}
	}

	riV3Decl, declared := byName[cmdShowIPv6DatabaseRI]
	if declared {
		if riV3Decl.Shape != rpc.AnswerTypeTable {
			t.Errorf("%q declares shape %q, want %q", cmdShowIPv6DatabaseRI, riV3Decl.Shape, rpc.AnswerTypeTable)
		}
		riV3Lead := []string{"af", keywordAddressFamily, fieldInstanceID}
		if len(riV3Decl.Columns) < len(riV3Lead) || !slices.Equal(riV3Decl.Columns[:len(riV3Lead)], riV3Lead) {
			t.Errorf("%q declares columns %v, want them to start %v", cmdShowIPv6DatabaseRI, riV3Decl.Columns, riV3Lead)
		}
	} else {
		t.Errorf("commandDecls does not declare the Router Information view %q", cmdShowIPv6DatabaseRI)
	}

	riV2Decl, declared := byName[cmdShowDatabaseRI]
	if declared {
		if riV2Decl.Shape != rpc.AnswerTypeTable {
			t.Errorf("%q declares shape %q, want %q", cmdShowDatabaseRI, riV2Decl.Shape, rpc.AnswerTypeTable)
		}
		if len(riV2Decl.Columns) == 0 || riV2Decl.Columns[0] != "af" {
			t.Errorf("%q declares columns %v, want them to start with \"af\"", cmdShowDatabaseRI, riV2Decl.Columns)
		}
	} else {
		t.Errorf("commandDecls does not declare the Router Information view %q", cmdShowDatabaseRI)
	}

	afListings := []string{cmdShowIPv6, cmdShowIPv6Instance}
	for _, name := range afListings {
		decl, ok := byName[name]
		if !ok {
			t.Errorf("commandDecls does not declare the AF listing %q", name)
			continue
		}
		if decl.Shape != rpc.AnswerTypeTable {
			t.Errorf("%q declares shape %q, want %q", name, decl.Shape, rpc.AnswerTypeTable)
		}
		if len(decl.Columns) < len(lead) || !slices.Equal(decl.Columns[:len(lead)], lead) {
			t.Errorf("%q declares columns %v, want them to start %v", name, decl.Columns, lead)
		}
	}

	for _, decl := range decls {
		if !slices.Contains(decl.Columns, keywordAddressFamily) {
			continue
		}
		if !slices.Contains(decl.Columns, fieldInstanceID) {
			continue
		}
		if _, served := v3Views[decl.Name]; served {
			continue
		}
		if decl.Name == cmdShowIPv6DatabaseRI {
			continue
		}
		if slices.Contains(afListings, decl.Name) {
			continue
		}
		t.Errorf("%q declares the instance columns %v but is not a v3Views view", decl.Name, decl.Columns)
	}
}

// ospfShapeOwner is the owner the test declares this plugin's answer shapes under.
const ospfShapeOwner = "ospf-shape-test"

// declareOSPFShapes registers this plugin's answer shapes through the conversion Stage 1
// calls (command.PluginShapesFromDecls, from registerPluginShapes in
// internal/component/plugin/server/startup.go), so a chain renders against what the plugin
// itself declares, and withdraws them when the test ends.
func declareOSPFShapes(t *testing.T) {
	t.Helper()
	declared, err := command.PluginShapesFromDecls(commandDecls())
	if err != nil {
		t.Fatalf("Stage 1 refuses the OSPF answer shapes: %v", err)
	}
	if err := command.RegisterPluginShapes(ospfShapeOwner, declared); err != nil {
		t.Fatalf("register the OSPF answer shapes: %v", err)
	}
	t.Cleanup(func() { command.UnregisterPluginShapes(ospfShapeOwner) })
}

// renderV3View runs chain over payload the way the CLI runs it: the declaration decides
// whether the chain is admitted, and the renderer reads the declared columns.
func renderV3View(t *testing.T, chain string, payload []byte) string {
	t.Helper()
	_, format, refusal := command.ProcessPipesDefaultFormatChecked(chain, "")
	if refusal != "" {
		t.Fatalf("%s was refused: %s", chain, refusal)
	}
	return format(string(payload))
}

// tableRowCells answers the cells of the header and of each row of a `| table` rendering,
// header first. A row whose cell holds a nested table spans several lines, and only its
// first line names the row's leading cell, so a line whose first cell is blank continues the
// row above it and is skipped.
func tableRowCells(table string) [][]string {
	var rows [][]string
	for line := range strings.SplitSeq(table, "\n") {
		if !strings.HasPrefix(line, "│") {
			continue
		}
		parts := strings.Split(line, "│")
		cells := make([]string, 0, len(parts))
		for _, part := range parts[1 : len(parts)-1] {
			cells = append(cells, strings.TrimSpace(part))
		}
		if len(cells) == 0 {
			continue
		}
		if cells[0] == "" {
			continue
		}
		rows = append(rows, cells)
	}
	return rows
}

// TestOSPFv3ViewTableLeadsWithTheInstance checks that `| table` over a two-family answer
// puts `address-family` and `instance-id` in the first two columns and renders the same rows
// as `| json` (AC-10).
//
// Method: two AF engines (ipv6-unicast at Instance ID 0, ipv4-unicast at Instance ID 64)
// each bring a neighbor to Full, and `show ospf ipv6 neighbor` is answered through its
// v3Views producer and rendered by the CLI's pipe chain under the plugin's own
// declarations. Declared columns put `address-family`, `instance-id`, and `router-id` first
// (instead of sorting `area` between the identity keys). Each table row must then carry, in
// order, the family, Instance ID and router-id of the matching `| json` row, so neither
// rendering lost or reordered a row of either family.
func TestOSPFv3ViewTableLeadsWithTheInstance(t *testing.T) {
	declareOSPFShapes(t)
	synctest.Test(t, func(t *testing.T) {
		set := twoAFViewSet(t)
		answer, err := v3Views[cmdShowIPv6Neighbor](set, nil, cmdShowIPv6Neighbor, nil)
		if err != nil {
			t.Fatalf("%s: %v", cmdShowIPv6Neighbor, err)
		}
		payload, err := json.Marshal(answer)
		if err != nil {
			t.Fatalf("%s: marshal: %v", cmdShowIPv6Neighbor, err)
		}

		// Verify the raw payload satisfies the named-envelope contract.
		rawDec := json.NewDecoder(strings.NewReader(string(payload)))
		rawDec.UseNumber()
		var envelope struct {
			Neighbors []map[string]any `json:"neighbors"`
		}
		if err := rawDec.Decode(&envelope); err != nil {
			t.Fatalf("raw payload is not a named neighbors envelope: %v\n%s", err, payload)
		}
		if envelope.Neighbors == nil {
			t.Fatalf("raw payload envelope missing \"neighbors\" key:\n%s", payload)
		}

		// `| json` unwraps single-key array envelopes into a JSON array of rows.
		rendered := renderV3View(t, cmdShowIPv6Neighbor+" | json", payload)
		dec := json.NewDecoder(strings.NewReader(rendered))
		dec.UseNumber()
		var jsonRows []map[string]any
		if err := dec.Decode(&jsonRows); err != nil {
			t.Fatalf("`| json` is not a list of rows: %v\n%s", err, rendered)
		}
		families := map[any]bool{}
		for _, row := range jsonRows {
			families[row[keywordAddressFamily]] = true
		}
		if !families[afNameIPv6Unicast] || !families[afNameIPv4Unicast] {
			t.Fatalf("`| json` holds rows of %v, want rows of both running families:\n%s", families, rendered)
		}

		table := renderV3View(t, cmdShowIPv6Neighbor+" | table", payload)
		rows := tableRowCells(table)
		if len(rows) == 0 {
			t.Fatalf("`| table` rendered no header:\n%s", table)
		}
		header := rows[0]
		lead := []string{keywordAddressFamily, fieldInstanceID, colRouterID}
		if len(header) < len(lead) {
			t.Fatalf("`| table` header %v, want it to start %v:\n%s", header, lead, table)
		}
		for i, name := range lead {
			if header[i] != name {
				t.Fatalf("`| table` header %v, want it to start %v:\n%s", header, lead, table)
			}
		}
		routerIDColumn := -1
		for i, name := range header {
			if name == colRouterID {
				routerIDColumn = i
			}
		}
		if routerIDColumn < 0 {
			t.Fatalf("`| table` header %v has no router-id column:\n%s", header, table)
		}

		data := rows[1:]
		if len(data) != len(jsonRows) {
			t.Fatalf("`| table` renders %d rows and `| json` %d:\n%s\n%s", len(data), len(jsonRows), table, rendered)
		}
		for i, row := range data {
			want := []string{
				jsonString(jsonRows[i][keywordAddressFamily]),
				jsonString(jsonRows[i][fieldInstanceID]),
				jsonString(jsonRows[i][colRouterID]),
			}
			got := []string{row[0], row[1], row[routerIDColumn]}
			for j := range want {
				if got[j] != want[j] {
					t.Fatalf("table row %d is %v, want the json row's %v:\n%s\n%s", i, got, want, table, rendered)
				}
			}
		}
	})
}

// TestRIViewTableLeadsWithTheVersion checks that `| table` over Router Information views
// puts `af`, `address-family` and `instance-id` first on the OSPFv3 view (`riViewColumns`)
// and puts `af`, `scope`, and `advertising-router` first on the shared OSPFv2/OSPFv3 view
// (`riV2ViewColumns`).
//
// Method: an OSPFv2 engine and two OSPFv3 address-family engines (ipv6-unicast, ipv4-unicast)
// each hold an RI LSA. Both `show ospf ipv6 database router-information` and
// `show ospf database router-information` are answered through their producers and rendered
// by the CLI's pipe chain under the plugin's own declarations.
func TestRIViewTableLeadsWithTheVersion(t *testing.T) {
	declareOSPFShapes(t)
	resetOpaqueConsumers()
	t.Cleanup(resetOpaqueConsumers)
	resetRITLVs()
	t.Cleanup(resetRITLVs)

	v4 := newRIv2Engine(t)
	set := twoAFIdleSet(t)
	router := types.RouterID{10, 0, 0, 1}
	originateV6RIArea(t, set, afIPv6Unicast, router, packet.RIInfoBitStubRouter)
	originateV6RIArea(t, set, afIPv4Unicast, router, packet.RIInfoBitGracefulRestart)

	findRIHeader := func(t *testing.T, table string) []string {
		t.Helper()
		for line := range strings.SplitSeq(table, "\n") {
			var cells []string
			for part := range strings.SplitSeq(line, "│") {
				if cell := strings.TrimSpace(part); cell != "" {
					cells = append(cells, cell)
				}
			}
			if slices.Contains(cells, "af") && slices.Contains(cells, "advertising-router") {
				return cells
			}
		}
		t.Fatalf("`| table` rendered no header for the Router Information entries:\n%s", table)
		return nil
	}

	t.Run("ospfv3", func(t *testing.T) {
		answer, err := v3RouterInformationView(set, v4, cmdShowIPv6DatabaseRI, nil)
		if err != nil {
			t.Fatalf("%s: %v", cmdShowIPv6DatabaseRI, err)
		}
		payload, err := json.Marshal(answer)
		if err != nil {
			t.Fatalf("%s: marshal: %v", cmdShowIPv6DatabaseRI, err)
		}
		table := renderV3View(t, cmdShowIPv6DatabaseRI+" | table", payload)
		header := findRIHeader(t, table)
		lead := []string{"af", keywordAddressFamily, fieldInstanceID}
		if len(header) < len(lead) || !slices.Equal(header[:len(lead)], lead) {
			t.Fatalf("`| table` entries header %v, want it to start %v:\n%s", header, lead, table)
		}
	})

	t.Run("shared", func(t *testing.T) {
		answer, err := routerInformationView(set, v4, cmdShowDatabaseRI, nil)
		if err != nil {
			t.Fatalf("%s: %v", cmdShowDatabaseRI, err)
		}
		payload, err := json.Marshal(answer)
		if err != nil {
			t.Fatalf("%s: marshal: %v", cmdShowDatabaseRI, err)
		}
		table := renderV3View(t, cmdShowDatabaseRI+" | table", payload)
		header := findRIHeader(t, table)
		lead := []string{"af", labelScope, "advertising-router"}
		if len(header) < len(lead) || !slices.Equal(header[:len(lead)], lead) {
			t.Fatalf("`| table` entries header %v, want it to start %v:\n%s", header, lead, table)
		}
	})
}

// jsonString spells a decoded JSON scalar as a table cell spells it.
func jsonString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		return ""
	}
}
