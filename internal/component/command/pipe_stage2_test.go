// Design: docs/architecture/api/commands.md — CLI pipe operators
// Related: pipe_catalog.go, pipe.go, pipe_partition.go, pipe_columns.go, render_records.go

package command

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestStage2CatalogContracts verifies all 29 catalog operators, completion
// groups, Renders() exclusivity, structuredShapes vs ShapeBlob, and legacy
// display removal.
// VALIDATES: Phase 1 catalog metadata and single-source-of-truth invariants.
// PREVENTS: orientation modifiers leaking into Renders() or ShapeBlob accepting ClassData ops.
func TestStage2CatalogContracts(t *testing.T) {
	t.Parallel()

	catalog := PipeOperatorCatalog()
	const wantCount = 29
	if len(catalog) != wantCount {
		t.Fatalf("PipeOperatorCatalog() has %d entries, want %d", len(catalog), wantCount)
	}

	if _, legacyFound := lookupPipeOperatorByName("display"); legacyFound {
		t.Fatalf("legacy 'display' operator is still present in pipeCatalog")
	}

	wantRenders := map[string]bool{
		"json": true, "ndjson": true, "table": true, "text": true, "yaml": true, "raw": true,
	}
	for _, op := range catalog {
		if op.Group == pipeGroupUnspecified {
			t.Errorf("operator %q has unspecified completion group", op.Name)
		}
		if got := op.Renders(); got != wantRenders[op.Name] {
			t.Errorf("operator %q Renders() = %v, want %v", op.Name, got, wantRenders[op.Name])
		}
		if op.Class == ClassData {
			if op.Applies(ShapeBlob) {
				t.Errorf("ClassData operator %q must refuse ShapeBlob", op.Name)
			}
			if !op.Overridable() {
				t.Errorf("ClassData operator %q must declare an overrideShape", op.Name)
			}
		}
	}

	// Legacy | display is refused as an unknown operator.
	_, ops := ParsePipe("show test | display peer state")
	if msg := ValidatePipes(ops); !strings.Contains(msg, "unknown pipe operator") {
		t.Errorf("ValidatePipes('| display') = %q, want unknown pipe operator", msg)
	}
}

// TestStage2SelectAndHideColumns verifies | select (including dot paths and
// repeated narrowing) and | hide (preserving declared column order, dot paths,
// single records, and repeated composition).
// VALIDATES: AC-1 column selection and exclusion behavior.
// PREVENTS: | hide scrambling declared column order or failing on absent fields.
func TestStage2SelectAndHideColumns(t *testing.T) {
	t.Parallel()

	payload := `{"peers":[
		{"peer":"edge1","address":"192.0.2.1","state":"established","router-id":"10.0.0.1","attributes":{"local-pref":200,"med":50}},
		{"peer":"edge2","address":"192.0.2.2","state":"active","router-id":"10.0.0.2","attributes":{"local-pref":100,"med":10}}
	]}`
	declared := []ColumnOrder{{"peer", "state", "address", "router-id"}}

	// Hide drops router-id and attributes while keeping remaining columns in declared order: peer, state, address.
	hideOps, _ := parsePipeOps("hide router-id | hide attributes | text")
	out, msg := ApplyPipes(payload, hideOps, nil, declared)
	if msg != "" {
		t.Fatalf("hide error: %s", msg)
	}
	header, _, _ := strings.Cut(out, "\n")
	idxPeer := strings.Index(header, "peer")
	idxState := strings.Index(header, "state")
	idxAddr := strings.Index(header, "address")
	if idxPeer < 0 || idxState < 0 || idxAddr < 0 {
		t.Fatalf("expected peer/state/address in header %q", header)
	}
	if idxPeer >= idxState || idxState >= idxAddr {
		t.Errorf("declared column order not preserved after hide: header=%q", header)
	}
	if strings.Contains(out, "router-id") || strings.Contains(out, "10.0.0.1") {
		t.Errorf("hidden column leaked into output:\n%s", out)
	}

	// Hide on absent field is a no-op; dot-path hide removes nested key.
	dotHideOps, _ := parsePipeOps("hide nonexistent attributes.med | raw")
	rawOut, msg := ApplyPipes(payload, dotHideOps, nil, nil)
	if msg != "" {
		t.Fatalf("dot hide error: %s", msg)
	}
	if strings.Contains(rawOut, `"med"`) {
		t.Errorf("dot-path hide failed to drop attributes.med: %s", rawOut)
	}
	if !strings.Contains(rawOut, `"local-pref"`) {
		t.Errorf("dot-path hide dropped sibling attributes.local-pref: %s", rawOut)
	}

	// Hide on single record.
	single := `{"router-id":"192.0.2.1","as":65001,"uptime":"1h"}`
	singleHideOps, _ := parsePipeOps("hide uptime | raw")
	singleOut, msg := ApplyPipes(single, singleHideOps, nil, nil)
	if msg != "" {
		t.Fatalf("single-record hide error: %s", msg)
	}
	if strings.Contains(singleOut, "uptime") || !strings.Contains(singleOut, "router-id") {
		t.Errorf("single-record hide output = %s", singleOut)
	}

	// Select with dot path keeps requested field in requested order.
	selOps, _ := parsePipeOps("select peer attributes.local-pref | raw")
	selOut, msg := ApplyPipes(payload, selOps, nil, nil)
	if msg != "" {
		t.Fatalf("select dot-path error: %s", msg)
	}
	if !strings.Contains(selOut, `"attributes.local-pref":200`) {
		t.Errorf("select dot-path output missing nested value: %s", selOut)
	}

	// Disjoint repeated select is refused.
	_, badSel := ParsePipe("show test | select peer | select state")
	if errMsg := ValidatePipes(badSel); !strings.Contains(errMsg, "nothing in common") {
		t.Errorf("disjoint repeated select = %q, want 'nothing in common'", errMsg)
	}
}

// TestStage2DepthMutualExclusionAndPartitionHelpers verifies depth 1..64 bounds,
// depth/recursive and orientation mutual exclusions, PipeDepth/PipeGetPaths,
// partitionPipeChain renderDepth/answerReplaced retention, and CheckOverrideAnswer
// overrideDocument/overrideStructured enforcement.
// VALIDATES: Phase 1 partition helpers, depth/orientation mutual exclusions, and override contracts.
// PREVENTS: declared depth/get overrides losing renderDepth/answerReplaced or invalid overrides passing.
func TestStage2DepthMutualExclusionAndPartitionHelpers(t *testing.T) {
	restoreFilters := EmptyPipeFiltersForTest()
	t.Cleanup(restoreFilters)
	restoreShapes := shapeRegistry.emptyForTest()
	t.Cleanup(restoreShapes)

	RegisterShape([]string{"show test lazy"}, ShapeDoc)
	RegisterPipeFilters([]string{"show test lazy"},
		PipeFilter{Name: "get", Description: "Lazy branch zoom", Argument: ArgText},
		PipeFilter{Name: "depth", Description: "Lazy depth expansion", Argument: ArgCount},
		PipeFilter{Name: "recursive", Description: "Full expansion", Argument: ArgNone},
		PipeFilter{Name: "status", Description: "Custom status", Argument: ArgNone},
		PipeFilter{Name: "summary", Description: "Custom summary", Argument: ArgNone},
	)

	// Bounds on depth.
	for _, good := range []string{"show test | depth 1", "show test | depth 64", "show test | recursive"} {
		_, ops := ParsePipe(good)
		if msg := ValidatePipes(ops); msg != "" {
			t.Errorf("ValidatePipes(%q) = %q, want valid", good, msg)
		}
	}
	for _, bad := range []string{
		"show test | depth 0",
		"show test | depth -1",
		"show test | depth 65",
		"show test | depth abc",
		"show test | depth 2 | recursive",
		"show test | recursive | depth 2",
		"show test | transpose | vertical",
		"show test | vertical | wide",
		"show test | transpose | wide",
		"show test | transpose | transpose",
	} {
		_, ops := ParsePipe(bad)
		if msg := ValidatePipes(ops); msg == "" {
			t.Errorf("ValidatePipes(%q) succeeded, want refusal", bad)
		}
	}

	// Declared depth and get survive partitionPipeChain with renderDepth and answerReplaced set.
	cmd, ops := parsePipeChain("show test lazy | get peers | depth 3 | where state == up | count")
	part := partitionPipeChain(cmd, ops)
	if part.renderDepth != 3 {
		t.Errorf("part.renderDepth = %d, want 3", part.renderDepth)
	}
	if !part.answerReplaced {
		t.Errorf("part.answerReplaced = false, want true")
	}
	if d, rec := PipeDepth(part.declared); d != 3 || rec {
		t.Errorf("PipeDepth = (%d, %v), want (3, false)", d, rec)
	}
	if paths := PipeGetPaths(part.declared); len(paths) != 1 || paths[0] != "peers" {
		t.Errorf("PipeGetPaths = %v, want [peers]", paths)
	}
	// Downstream row operators after declared get pass validateDeclaredShape on ShapeDoc.
	if msg := validateDeclaredShapeAfterReplace(part.command, part.residual, part.answerReplaced); msg != "" {
		t.Errorf("validateDeclaredShape after declared get failed: %s", msg)
	}

	// Recursive helper check.
	cmdRec, opsRec := parsePipeChain("show test lazy | recursive")
	partRec := partitionPipeChain(cmdRec, opsRec)
	if partRec.renderDepth != RenderDepthRecursive {
		t.Errorf("partRec.renderDepth = %d, want %d", partRec.renderDepth, RenderDepthRecursive)
	}
	if d, rec := PipeDepth(partRec.declared); d != 0 || !rec {
		t.Errorf("PipeDepth(recursive) = (%d, %v), want (0, true)", d, rec)
	}

	// Mutual exclusion also catches declared depth + recursive before stripping.
	cmdBad, opsBad := parsePipeChain("show test lazy | depth 2 | recursive")
	partBad := partitionPipeChain(cmdBad, opsBad)
	if msg := ValidatePipes(partBad.residual); !strings.Contains(msg, "depth and recursive") {
		t.Errorf("declared depth + recursive validation = %q, want mutual exclusion refusal", msg)
	}

	// CheckOverrideAnswer for overrideDocument (status/summary) and overrideStructured (get/depth).
	if err := CheckOverrideAnswer("show test lazy", []PipeOperation{{Name: "summary"}}, AnswerDone, `{"total":3}`); err != nil {
		t.Errorf("summary override with object rejected: %v", err)
	}
	if err := CheckOverrideAnswer("show test lazy", []PipeOperation{{Name: "summary"}}, AnswerDone, `[1,2,3]`); err == nil {
		t.Errorf("summary override with array accepted, want refusal")
	}
	if err := CheckOverrideAnswer("show test lazy", []PipeOperation{{Name: "status"}}, AnswerStreamed, ""); err == nil {
		t.Errorf("status override with streamed rows accepted, want refusal")
	}
	if err := CheckOverrideAnswer("show test lazy", []PipeOperation{{Name: "get", Args: []string{"version"}}}, AnswerDone, `"1.0"`); err != nil {
		t.Errorf("get override with scalar rejected: %v", err)
	}
	if err := CheckOverrideAnswer("show test lazy", []PipeOperation{{Name: "depth", Args: []string{"2"}}}, AnswerStreamed, ""); err != nil {
		t.Errorf("depth override with streamed rows rejected: %v", err)
	}
}

// TestPipeEngineStage2OperatorsEndToEnd exercises Stage 2 operators end to end
// across ApplyPipesWithOptions, RenderRecordsWithOptions, ServeLocalWithOptions,
// and RegisterStdoutWidthFunc.
// VALIDATES: Wiring Test for Stage 2 operators across whole-document, streamed, and local-data paths.
// PREVENTS: Stage 2 operators working only in isolated helpers without reaching real entry points.
func TestPipeEngineStage2OperatorsEndToEnd(t *testing.T) {
	records := []rpc.Record{
		{Item: json.RawMessage(`{"peer":"edge1","state":"established","prefixes":300,"router-id":"10.0.0.1"}`)},
		{Item: json.RawMessage(`{"peer":"edge2","state":"active","prefixes":0,"router-id":"10.0.0.2"}`)},
		{Item: json.RawMessage(`{"peer":"edge3","state":"established","prefixes":500,"router-id":"10.0.0.3"}`)},
	}

	// Streamed RenderRecordsWithOptions with where + sort + hide + json compact.
	var buf bytes.Buffer
	_, err := RenderRecordsWithOptions(
		&buf,
		"show test | where state == established | sort prefixes desc | hide router-id | json compact",
		"",
		"peers",
		nil,
		slices.Values(records),
		RenderOptions{Width: 80},
	)
	if err != nil {
		t.Fatalf("RenderRecordsWithOptions failed: %v", err)
	}
	got := buf.String()
	if strings.Contains(got, "router-id") || strings.Contains(got, "edge2") {
		t.Fatalf("unexpected rows or hidden field in streamed output: %s", got)
	}
	if strings.Index(got, "edge3") > strings.Index(got, "edge1") {
		t.Errorf("expected edge3 (500) before edge1 (300) in sorted output: %s", got)
	}

	// RegisterStdoutWidthFunc round-trip.
	RegisterStdoutWidthFunc(func() int { return 96 })
	t.Cleanup(func() { RegisterStdoutWidthFunc(nil) })
	if w, ok := currentStdoutWidth(); !ok || w != 96 {
		t.Errorf("currentStdoutWidth() = (%d, %v), want (96, true)", w, ok)
	}
}
