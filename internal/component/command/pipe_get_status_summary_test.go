// Design: docs/architecture/api/commands.md — CLI pipe operators
// Related: pipe_tree_ops.go — get, status, and summary operators

package command

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestGetPathExtractionAndChaining verifies | get on single keys, nested dot
// paths, array indices, re-rooting for downstream row operators, and clear
// refusals on missing keys or invalid paths.
// VALIDATES: AC-2 sub-tree zooming, shape clearing after get, and available-key refusals.
// PREVENTS: validateDeclaredShape prematurely refusing row ops after | get on ShapeDoc commands.
func TestGetPathExtractionAndChaining(t *testing.T) {
	restore := shapeRegistry.emptyForTest()
	t.Cleanup(restore)

	RegisterShape([]string{"show test tree"}, ShapeDoc)
	RegisterShape([]string{"show test blob"}, ShapeBlob)

	doc := `{
		"version": "1.0",
		"router": {"id": "192.0.2.1", "asn": 65001},
		"peers": [
			{"peer": "edge1", "state": "established", "prefixes": 120},
			{"peer": "edge2", "state": "active", "prefixes": 0},
			{"peer": "edge3", "state": "established", "prefixes": 450}
		],
		"roas": [
			{"prefix": "203.0.113.0/24", "asn": 65001}
		]
	}`

	// 1. Multi-stage chain starting on a ShapeDoc command: get -> where -> sort -> select.
	_, format, errMsg := ProcessPipesDefaultFormatChecked(
		"show test tree | get peers | where state == established | sort prefixes desc | select peer prefixes | json compact",
		"",
	)
	if errMsg != "" {
		t.Fatalf("ProcessPipesDefaultFormatChecked failed on ShapeDoc after get: %s", errMsg)
	}
	got := format(doc)
	if IsPipeError(got) {
		t.Fatalf("format returned pipe error: %s", got)
	}
	var envelope struct {
		Data []map[string]any `json:"data"`
	}
	if err := decodePipeJSON(strings.NewReader(got), &envelope); err != nil {
		t.Fatalf("decode rows %q: %v", got, err)
	}
	rows := envelope.Data
	if len(rows) != 2 || rows[0]["peer"] != "edge3" || rows[1]["peer"] != "edge1" {
		t.Fatalf("unexpected rows after get->where->sort->select: %v", rows)
	}

	// 2. Nested dot path and array index.
	ops, _ := parsePipeOps("get router.id | raw")
	out, msg := ApplyPipes(doc, ops, nil, nil)
	if msg != "" || out != `"192.0.2.1"` {
		t.Fatalf("get router.id = (%q, %q), want (`\"192.0.2.1\"`, ``)", out, msg)
	}

	idxOps, _ := parsePipeOps("get peers.1.peer | raw")
	out, msg = ApplyPipes(doc, idxOps, nil, nil)
	if msg != "" || out != `"edge2"` {
		t.Fatalf("get peers.1.peer = (%q, %q), want (`\"edge2\"`, ``)", out, msg)
	}

	// 3. Missing key names available keys at the failed level.
	missOps, _ := parsePipeOps("get router.nonexistent")
	_, msg = ApplyPipes(doc, missOps, nil, nil)
	if msg == "" {
		t.Fatalf("get missing key succeeded, want refusal")
	}
	if !strings.Contains(msg, "nonexistent") || !strings.Contains(msg, "asn") || !strings.Contains(msg, "id") {
		t.Errorf("missing key refusal = %q, want missing field and available keys (asn, id)", msg)
	}

	// 4. Multi-list rowOperatorRefusal suggests | get <list-key> | <op>.
	countOps, _ := parsePipeOps("count")
	_, msg = ApplyPipes(doc, countOps, nil, nil)
	if !strings.Contains(msg, "| get peers | count") {
		t.Errorf("multi-list rowOperatorRefusal = %q, want '| get peers | count'", msg)
	}

	// 5. ShapeBlob refuses | get before any reset.
	_, _, blobErr := ProcessPipesDefaultFormatChecked("show test blob | get foo", "")
	if blobErr == "" {
		t.Fatalf("ShapeBlob accepted | get, want refusal")
	}

	// 6. Path validation boundaries.
	badPaths := []string{
		"show test tree | get",
		"show test tree | get .a",
		"show test tree | get a.",
		"show test tree | get a..b",
		"show test tree | get a b",
		"show test tree | get " + strings.Repeat("a.", 32) + "z",
	}
	for _, line := range badPaths {
		_, parsed := ParsePipe(line)
		if errText := ValidatePipes(parsed); errText == "" {
			t.Errorf("ValidatePipes(%q) succeeded, want refusal", line)
		}
	}
}

// TestGenericStatusAndSummary verifies | status and | summary on ShapeDoc,
// ShapeTab, ShapeMap, and refusal on ShapeBlob.
// VALIDATES: AC-4 generic flat document behavior across all structured shapes and blob refusal.
// PREVENTS: nested collections leaking into | summary or | status accepting ShapeBlob.
func TestGenericStatusAndSummary(t *testing.T) {
	restore := shapeRegistry.emptyForTest()
	t.Cleanup(restore)

	RegisterShape([]string{"show test doc"}, ShapeDoc)
	RegisterShape([]string{"show test tab"}, ShapeTab)
	RegisterShape([]string{"show test map"}, ShapeMap)
	RegisterShape([]string{"show test rawblob"}, ShapeBlob)

	// ShapeDoc with status scalars + non-status scalars + nested list.
	doc := `{
		"router-id": "192.0.2.1",
		"state": "running",
		"peers-established": 3,
		"uptime": "2d",
		"peers": [{"name": "p1", "state": "established"}]
	}`

	statusOps, _ := parsePipeOps("status | raw")
	statusOut, msg := ApplyPipes(doc, statusOps, nil, nil)
	if msg != "" {
		t.Fatalf("status on doc error: %s", msg)
	}
	var statusObj map[string]any
	if err := json.Unmarshal([]byte(statusOut), &statusObj); err != nil {
		t.Fatalf("unmarshal status %q: %v", statusOut, err)
	}
	if statusObj["state"] != "running" || statusObj["uptime"] != "2d" {
		t.Errorf("status missing expected health fields: %v", statusObj)
	}
	if _, hasPeers := statusObj["peers"]; hasPeers {
		t.Errorf("status leaked nested peers collection: %v", statusObj)
	}
	if _, hasRouterID := statusObj["router-id"]; hasRouterID {
		t.Errorf("status included non-status scalar when status scalars matched: %v", statusObj)
	}

	summaryOps, _ := parsePipeOps("summary | raw")
	summaryOut, msg := ApplyPipes(doc, summaryOps, nil, nil)
	if msg != "" {
		t.Fatalf("summary on doc error: %s", msg)
	}
	var summaryObj map[string]any
	if err := json.Unmarshal([]byte(summaryOut), &summaryObj); err != nil {
		t.Fatalf("unmarshal summary %q: %v", summaryOut, err)
	}
	if summaryObj["router-id"] != "192.0.2.1" || summaryObj["state"] != "running" {
		t.Errorf("summary missing top-level scalars: %v", summaryObj)
	}
	if _, hasPeers := summaryObj["peers"]; hasPeers {
		t.Errorf("summary leaked nested peers collection: %v", summaryObj)
	}

	// Row list (ShapeTab / bare array): status counts states & booleans, summary returns count.
	listPayload := `{"peers":[
		{"peer":"p1","state":"established","synced":true},
		{"peer":"p2","state":"established","synced":true},
		{"peer":"p3","state":"active","synced":false}
	]}`
	listStatus, msg := ApplyPipes(listPayload, statusOps, nil, nil)
	if msg != "" {
		t.Fatalf("status on list error: %s", msg)
	}
	var listStatusObj map[string]any
	if err := json.Unmarshal([]byte(listStatus), &listStatusObj); err != nil {
		t.Fatalf("unmarshal list status: %v", err)
	}
	if listStatusObj["count"] != float64(3) || listStatusObj["established"] != float64(2) ||
		listStatusObj["active"] != float64(1) || listStatusObj["synced"] != float64(2) {
		t.Errorf("unexpected list status rollup: %v", listStatusObj)
	}

	listSummary, msg := ApplyPipes(listPayload, summaryOps, nil, nil)
	if msg != "" {
		t.Fatalf("summary on list error: %s", msg)
	}
	var listSummaryObj map[string]any
	if err := json.Unmarshal([]byte(listSummary), &listSummaryObj); err != nil {
		t.Fatalf("unmarshal list summary: %v", err)
	}
	if listSummaryObj["count"] != float64(3) {
		t.Errorf("list summary = %v, want count=3", listSummaryObj)
	}

	// Homogeneous map-of-maps (ShapeMap).
	mapPayload := `{
		"192.0.2.1": {"state": "established", "remote-as": 65001},
		"192.0.2.2": {"state": "idle", "remote-as": 65002}
	}`
	mapSummary, msg := ApplyPipes(mapPayload, summaryOps, nil, nil)
	if msg != "" {
		t.Fatalf("summary on map error: %s", msg)
	}
	var mapSummaryObj map[string]any
	if err := json.Unmarshal([]byte(mapSummary), &mapSummaryObj); err != nil {
		t.Fatalf("unmarshal map summary: %v", err)
	}
	if mapSummaryObj["count"] != float64(2) {
		t.Errorf("map summary = %v, want count=2", mapSummaryObj)
	}

	// Declared shape checks: doc/map/tab accepted, blob refused.
	for _, cmdPath := range []string{"show test doc", "show test tab", "show test map"} {
		for _, op := range []string{"status", "summary"} {
			if _, _, errText := ProcessPipesDefaultFormatChecked(cmdPath+" | "+op, ""); errText != "" {
				t.Errorf("%s | %s unexpectedly refused: %s", cmdPath, op, errText)
			}
		}
	}
	for _, op := range []string{"status", "summary"} {
		if _, _, errText := ProcessPipesDefaultFormatChecked("show test rawblob | "+op, ""); errText == "" {
			t.Errorf("show test rawblob | %s accepted, want refusal", op)
		}
	}
}
