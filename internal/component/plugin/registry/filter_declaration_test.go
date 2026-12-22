package registry

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestCompileFilterDeclarations proves the Stage 1 shape check of a filter
// declaration: exactly one of name and name-pattern, no text-era "*", a
// pattern that compiles and matches the whole name, raw read from Reads, and
// readvertise only on a filter that runs on export.
func TestCompileFilterDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		filter rpc.FilterDecl
		want   string
	}{
		{"both", rpc.FilterDecl{Name: "a", NamePattern: "a"}, "both name"},
		{"neither", rpc.FilterDecl{}, "neither name nor name-pattern"},
		{"wildcard", rpc.FilterDecl{Name: "*"}, `"name-pattern": ".+"`},
		{"bad pattern", rpc.FilterDecl{NamePattern: "("}, "not an RE2 expression"},
		{"readvertise import", rpc.FilterDecl{Name: "a", Direction: rpc.FilterImport, Readvertise: true}, "readvertise on an import-only filter"},
		{"judges-final import", rpc.FilterDecl{Name: "a", Direction: rpc.FilterImport, JudgesFinal: true}, "judges-final on an import-only filter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompileFilterDeclarations("p", []rpc.FilterDecl{tc.filter})
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), `plugin "p"`) {
				t.Fatalf("want a refusal naming the plugin and %q, got %v", tc.want, err)
			}
		})
	}

	declared, err := CompileFilterDeclarations("p", []rpc.FilterDecl{
		{NamePattern: "[0-9]+", Reads: []string{rpc.FilterFieldRaw}},
		{Name: "65001", Reads: []string{"prefix"}},
		{Name: "stale", Direction: rpc.FilterExport, Readvertise: true},
		{Name: "stale-both", Direction: rpc.FilterBoth, Readvertise: true},
		{Name: "final", Direction: rpc.FilterExport, JudgesFinal: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !declared[0].Covers("65002") || declared[0].Covers("x65002") || declared[0].Covers("65002x") {
		t.Error("a name pattern must match the whole name and only it")
	}
	if !declared[0].ReadsRaw() || declared[1].ReadsRaw() {
		t.Error("raw is read from the declared reads")
	}
	d, ok := FindDeclaredFilter(declared, "65001")
	if !ok || d.Name != "65001" {
		t.Error("an exactly declared name wins over a pattern that also covers it")
	}
	if d, ok := FindDeclaredFilter(declared, "64512"); !ok || d.Pattern == nil {
		t.Error("a name only the pattern covers resolves to the pattern")
	}
	if _, ok := FindDeclaredFilter(declared, "as-set"); ok {
		t.Error("a name nothing covers must not resolve")
	}
}

// TestCheckFilterDeclarationsNeedsAJudge proves a build that links no
// subsystem running filters refuses a plugin declaring one, rather than
// accepting it unjudged.
func TestCheckFilterDeclarationsNeedsAJudge(t *testing.T) {
	filterDeclarations.mu.Lock()
	saved := filterDeclarations.check
	filterDeclarations.check = nil
	filterDeclarations.mu.Unlock()
	t.Cleanup(func() { SetFilterDeclarationCheck(saved) })

	if err := CheckFilterDeclarations("p", nil); err != nil {
		t.Fatalf("a plugin declaring no filter needs no judge: %v", err)
	}
	err := CheckFilterDeclarations("p", []rpc.FilterDecl{{Name: "f"}})
	if err == nil || !strings.Contains(err.Error(), "ze_bgp") {
		t.Fatalf("want a refusal naming the build tag, got %v", err)
	}
}

// TestFilterDeclPeersWaitRefusedOnExportOnly proves Stage 1 refuses peers-wait
// on a filter that never judges a route a peer sends.
//
// VALIDATES: an export-only filter declaring peers-wait is refused with the
// plugin and the fix named; import, both and an unspecified direction pass.
// PREVENTS: a peer held down for the data of a filter its routes never meet.
func TestFilterDeclPeersWaitRefusedOnExportOnly(t *testing.T) {
	_, err := CompileFilterDeclarations("p", []rpc.FilterDecl{{Name: "a", Direction: rpc.FilterExport, PeersWait: true}})
	if err == nil {
		t.Fatal("an export-only filter declaring peers-wait was accepted")
	}
	for _, want := range []string{`plugin "p"`, "peers-wait on an export-only filter", "declare direction import or both"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal does not name %q: %v", want, err)
		}
	}
	for _, direction := range []rpc.FilterDirection{rpc.FilterImport, rpc.FilterBoth, rpc.FilterDirectionUnspecified} {
		if _, err := CompileFilterDeclarations("p", []rpc.FilterDecl{{Name: "a", Direction: direction, PeersWait: true}}); err != nil {
			t.Errorf("direction %s declaring peers-wait was refused: %v", direction, err)
		}
	}
}
