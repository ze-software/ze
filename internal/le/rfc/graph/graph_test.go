package graph

// VALIDATES: edges, redirects, cycle components and levels (AC-1, AC-3).
// PREVENTS: a cycle or an obsoleted target mis-ordering the tree.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestGraphRedirectsObsoleted holds AC-1: one edge per in-corpus relation, no
// RFC 2119 or 8174 edge, no self-edge, no edge out of the corpus, and a
// builds-on edge to an obsoleted document lands on its successor while the
// header edge keeps the document the header names.
// Method: a four-text corpus whose citations hit each case.
func TestGraphRedirectsObsoleted(t *testing.T) {
	g := Build(map[string]Text{
		"rfc4271": {Obsoletes: []string{"rfc1771"}, Cites: []string{"rfc2119", "rfc4271"}},
		"rfc1771": {},
		"rfc7606": {Updates: []string{"rfc4271", "rfc9999"}, Cites: []string{"rfc1771", "rfc8174", "rfc5555"}},
		"rfc9000": {Cites: []string{"rfc7606", "rfc7606"}},
	})
	want := []Edge{
		{From: "rfc4271", Kind: KindObsoletes, To: "rfc1771"},
		{From: "rfc7606", Kind: KindBuildsOn, To: "rfc4271"},
		{From: "rfc7606", Kind: KindUpdates, To: "rfc4271"},
		{From: "rfc9000", Kind: KindBuildsOn, To: "rfc7606"},
	}
	if got := g.Edges(); !slices.Equal(got, want) {
		t.Errorf("Edges = %v, want %v", got, want)
	}
	if got := g.Updaters("rfc4271"); !slices.Equal(got, []string{"rfc7606"}) {
		t.Errorf("Updaters(rfc4271) = %v", got)
	}
	if got, _ := g.HeaderUpdates("rfc7606"); !slices.Equal(got, []string{"rfc4271", "rfc9999"}) {
		t.Errorf("HeaderUpdates keeps out-of-corpus RFCs: got %v", got)
	}
	tsv := g.TSV()
	if !strings.Contains(tsv, "rfc7606\tupdates\trfc4271\n") || strings.Contains(tsv, "rfc2119") {
		t.Errorf("TSV rows wrong:\n%s", tsv)
	}
}

// TestGraphCycleSharesLevel holds AC-3: A and B cite each other, so they are
// one component at one level; C cites A, so C is one level above; D cites
// nothing in the corpus, so it is level 0.
func TestGraphCycleSharesLevel(t *testing.T) {
	g := Build(map[string]Text{
		"rfc1": {Cites: []string{"rfc2", "rfc4"}},
		"rfc2": {Cites: []string{"rfc1"}},
		"rfc3": {Cites: []string{"rfc1"}},
		"rfc4": {},
	})
	levels := map[string]int{}
	for _, stem := range g.Nodes() {
		level, ok := g.Level(stem)
		if !ok {
			t.Fatalf("no level for %s", stem)
		}
		levels[stem] = level
	}
	if levels["rfc4"] != 0 || levels["rfc1"] != 1 || levels["rfc2"] != 1 || levels["rfc3"] != 2 {
		t.Errorf("levels = %v, want rfc4 0, rfc1 and rfc2 1, rfc3 2", levels)
	}
	if members, _ := g.Component("rfc2"); !slices.Equal(members, []string{"rfc1", "rfc2"}) {
		t.Errorf("Component(rfc2) = %v", members)
	}
	if _, ok := g.Level("rfc77"); ok {
		t.Error("a stem outside the corpus answered a level")
	}
}

// TestGraphObsoletersAndTransitiveLineage verifies Obsoleters, cycle-safe
// multi-hop Lineage (including a 2-node mutual cycle), and exact updates and
// obsoletes parity between LoadLineage and Load.
func TestGraphObsoletersAndTransitiveLineage(t *testing.T) {
	t.Run("obsoleters and multi-hop lineage ignore builds-on", func(t *testing.T) {
		g := Build(map[string]Text{
			"rfc100": {},
			"rfc200": {Obsoletes: []string{"rfc100"}},
			"rfc250": {Obsoletes: []string{"rfc100"}},
			"rfc300": {Updates: []string{"rfc200"}},
			"rfc400": {Obsoletes: []string{"rfc300"}, Updates: []string{"rfc200"}},
			"rfc500": {Cites: []string{"rfc100", "rfc200"}},
		})
		if got := g.Obsoleters("rfc100"); !slices.Equal(got, []string{"rfc200", "rfc250"}) {
			t.Errorf("Obsoleters(rfc100) = %v, want [rfc200 rfc250]", got)
		}
		if got := g.Obsoleters("rfc400"); len(got) != 0 {
			t.Errorf("Obsoleters(rfc400) = %v, want empty", got)
		}
		want := []Edge{
			{From: "rfc200", Kind: KindObsoletes, To: "rfc100"},
			{From: "rfc250", Kind: KindObsoletes, To: "rfc100"},
			{From: "rfc300", Kind: KindUpdates, To: "rfc200"},
			{From: "rfc400", Kind: KindUpdates, To: "rfc200"},
			{From: "rfc400", Kind: KindObsoletes, To: "rfc300"},
		}
		if got := g.Lineage("rfc100"); !slices.Equal(got, want) {
			t.Errorf("Lineage(rfc100) = %v, want %v", got, want)
		}
	})

	t.Run("two-node mutual cycle terminates", func(t *testing.T) {
		g := Build(map[string]Text{
			"rfc1": {Obsoletes: []string{"rfc2"}},
			"rfc2": {Obsoletes: []string{"rfc1"}, Updates: []string{"rfc3"}},
			"rfc3": {},
		})
		want := []Edge{
			{From: "rfc2", Kind: KindObsoletes, To: "rfc1"},
		}
		if got := g.Lineage("rfc1"); !slices.Equal(got, want) {
			t.Errorf("Lineage(rfc1) = %v, want %v", got, want)
		}
		wantFrom3 := []Edge{
			{From: "rfc1", Kind: KindObsoletes, To: "rfc2"},
			{From: "rfc2", Kind: KindUpdates, To: "rfc3"},
			{From: "rfc2", Kind: KindObsoletes, To: "rfc1"},
		}
		if got := g.Lineage("rfc3"); !slices.Equal(got, wantFrom3) {
			t.Errorf("Lineage(rfc3) = %v, want %v", got, wantFrom3)
		}
	})

	t.Run("LoadLineage refuses empty file and handles absent tree", func(t *testing.T) {
		emptyDir := t.TempDir()
		emptyGraph, err := LoadLineage(emptyDir)
		if err != nil {
			t.Fatalf("LoadLineage on absent standards dir: %v", err)
		}
		if len(emptyGraph.Nodes()) != 0 {
			t.Errorf("absent dir nodes = %v, want empty", emptyGraph.Nodes())
		}
		fullDir := filepath.Join(emptyDir, "standards", "rfc", "full")
		if err := os.MkdirAll(fullDir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fullDir, "rfc9999.txt"), []byte("   \n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadLineage(emptyDir); err == nil {
			t.Error("LoadLineage accepted empty RFC file; want error")
		}
	})

	t.Run("LoadLineage matches Load on real corpus", func(t *testing.T) {
		tree, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
		if err != nil {
			t.Fatal(err)
		}
		full, err := Load(tree)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		lineage, err := LoadLineage(tree)
		if err != nil {
			t.Fatalf("LoadLineage: %v", err)
		}
		if !slices.Equal(lineage.Nodes(), full.Nodes()) {
			t.Errorf("LoadLineage nodes differ from Load: got %d, want %d", len(lineage.Nodes()), len(full.Nodes()))
		}
		var wantEdges []Edge
		for _, edge := range full.Edges() {
			if isLineageKind(edge.Kind) {
				wantEdges = append(wantEdges, edge)
			}
		}
		gotEdges := lineage.Edges()
		if !slices.Equal(gotEdges, wantEdges) {
			t.Errorf("LoadLineage edges differ from Load lineage edges: got %d, want %d", len(gotEdges), len(wantEdges))
		}
		if !slices.Equal(lineage.Lineage("rfc4271"), full.Lineage("rfc4271")) {
			t.Errorf("Lineage(rfc4271) mismatch between LoadLineage and Load")
		}
		if !slices.Equal(lineage.Obsoleters("rfc1771"), full.Obsoleters("rfc1771")) {
			t.Errorf("Obsoleters(rfc1771) mismatch between LoadLineage and Load")
		}
	})
}
