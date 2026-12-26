// Design: docs/architecture/core-design.md -- observing the red a record rests on
package rfc

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
	testoverlay "github.com/ze-software/ze/internal/le/test/overlay"
)

// VALIDATES: two observations of producers that share a basename, run at once
// from one session scratch, each stage their own replacement and their own
// overlay, and each overlay still selects its own break.
// PREVENTS: the IKE break compiling against the LDP agent's broken-register.go
// because the replacement was keyed on the basename alone
// (concurrent-session-corruption journal, 2026-09-28).
func TestWriteOverlayStagesEachRunApart(t *testing.T) {
	tree := t.TempDir()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "overlay-sid")
	first, err := testoverlay.Write(tree, discriminationArea,
		testoverlay.File{Rel: "internal/a/register.go", Content: "package a\n"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := testoverlay.Write(tree, discriminationArea,
		testoverlay.File{Rel: "internal/b/register.go", Content: "package b\n"})
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("both runs wrote overlay %s", first)
	}
	for overlay, want := range map[string]string{first: "package a\n", second: "package b\n"} {
		raw, err := os.ReadFile(overlay)
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct{ Replace map[string]string }
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatal(err)
		}
		for _, replacement := range parsed.Replace {
			got, err := os.ReadFile(replacement)
			if err != nil || string(got) != want {
				t.Fatalf("overlay %s selects %s holding %q, %v; want %q", filepath.Base(overlay), replacement, got, err, want)
			}
		}
	}
}

// VALIDATES: an interop break reaches the selected native child through its
// overlay while the shared producer still holds its original bytes.
// PREVENTS: a killed observation stranding a broken producer in the checkout;
// checking only after requireRed returns would accept mutate-and-restore.
func TestInteropBreakLeavesSourceUntouched(t *testing.T) {
	const (
		childRoot = "RFC_INTEROP_OVERLAY_CHILD_ROOT"
		selector  = "RFC_INTEROP_OVERLAY_SCENARIO"
		scenario  = "overlay-isolation"
		original  = "package producer\nfunc value() int { return 1 }\n"
		broken    = "package producer\nfunc value() int { panic(\"break\") }\n"
		observed  = "native child observed the isolated break"
	)
	if root := os.Getenv(childRoot); root != "" {
		source := filepath.Join(root, "producer.go")
		content, err := os.ReadFile(source)
		if err != nil || string(content) != original {
			t.Fatalf("shared source during break = %q, %v; want %q", content, err, original)
		}
		if got := os.Getenv(selector); got != scenario {
			t.Fatalf("native child scenario = %q, want %q", got, scenario)
		}
		overlay, held := strings.CutPrefix(os.Getenv("GOFLAGS"), "-overlay=")
		if !held || overlay == "" {
			t.Fatal("native child received no overlay")
		}
		raw, err := os.ReadFile(overlay)
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct{ Replace map[string]string }
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatal(err)
		}
		if len(parsed.Replace) != 1 {
			t.Fatalf("overlay replacements = %v, want only %s", parsed.Replace, source)
		}
		replacement := parsed.Replace[source]
		content, err = os.ReadFile(replacement)
		if err != nil || string(content) != broken {
			t.Fatalf("native child break = %q, %v; want %q", content, err, broken)
		}
		// Only this deliberate nonzero exit carries the evidence marker. An
		// earlier assertion failure must not be accepted as the native red.
		// The line is the shape interoplab.Suite prints for a failed scenario,
		// because the recorder accepts no red its cited assertion did not name.
		fmt.Fprintln(os.Stderr, "interop: [1/1] "+scenario+": FAIL (0s): scenario "+
			scenario+" assertion 1: "+observed)
		os.Exit(1)
	}

	tree := t.TempDir()
	source := filepath.Join(tree, "producer.go")
	if err := os.WriteFile(source, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "interop-overlay-sid")
	t.Setenv(childRoot, tree)
	t.Setenv(selector, "unselected")
	t.Setenv("GOFLAGS", "-overlay=stale-overlay.json")
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runner := observationRunner{
		tree:     tree,
		carrier:  Carrier{Kind: kindInterop},
		scenario: scenario,
		record:   DiscriminationRecord{Citation: "1"},
		self:     binary,
		suite: interoplab.SuiteMeta{
			Action:           "-test.run=^TestInteropBreakLeavesSourceUntouched$/-test.v",
			SelectorVariable: selector,
		},
	}
	red, err := runner.requireRed(testoverlay.File{Rel: "producer.go", Content: broken})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(red.Red, observed) {
		t.Fatalf("native child did not observe an isolated break:\n%s", red.Red)
	}
	wantCommand := fmt.Sprintf("%s -test.run=^TestInteropBreakLeavesSourceUntouched$ -test.v", binary)
	if red.Command != wantCommand {
		t.Errorf("recorded command = %q, want %q", red.Command, wantCommand)
	}
	content, err := os.ReadFile(source)
	if err != nil || string(content) != original {
		t.Fatalf("shared source after break = %q, %v; want %q", content, err, original)
	}
}

// VALIDATES: `remove` and `remove-list` resolve tracked paths into Go -overlay
// deletions (`Absent: true`), merge them into observation overlays without
// touching files on disk, and refuse paths that escape the tree or hide the
// tagged unit or producer.
// PREVENTS: `./le rfc record` failing to compile when a commit relocates files
// via `./le commit create remove-list` and leaves the untouched originals on
// disk per git-safety rules.
func TestAbsentOverlayHidesPendingRemovedFile(t *testing.T) {
	tree := t.TempDir()
	stale := filepath.Join(tree, "internal", "pkg", "stale.go")
	unit := filepath.Join(tree, "internal", "pkg", "unit_test.go")
	if err := os.MkdirAll(filepath.Dir(stale), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("package pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unit, []byte("package pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	listFile := filepath.Join(tree, "remove.txt")
	if err := os.WriteFile(listFile, []byte("# pending deletions\n\ninternal/pkg/stale.go\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := loadRemovedOverlayPaths(tree, []string{"internal/pkg/stale.go"}, []string{listFile})
	if err != nil {
		t.Fatalf("loadRemovedOverlayPaths: %v", err)
	}
	if len(got) != 1 || got[0] != "internal/pkg/stale.go" {
		t.Fatalf("loaded paths = %v, want [internal/pkg/stale.go]", got)
	}

	absent, err := absentOverlayFiles(tree, got, "internal/pkg/unit_test.go", "internal/pkg/prod.go::Run")
	if err != nil {
		t.Fatalf("absentOverlayFiles: %v", err)
	}
	if len(absent) != 1 || absent[0].Rel != "internal/pkg/stale.go" || !absent[0].Absent {
		t.Fatalf("absent entries = %+v, want single Absent entry for internal/pkg/stale.go", absent)
	}

	runner := observationRunner{absent: absent}
	merged := runner.withAbsent([]testoverlay.File{{Rel: "internal/pkg/prod.go", Content: "package pkg\n"}})
	if len(merged) != 2 || !merged[0].Absent || merged[1].Rel != "internal/pkg/prod.go" {
		t.Fatalf("withAbsent = %+v, want absent entry followed by break entry", merged)
	}

	if _, err := absentOverlayFiles(tree, []string{"internal/pkg/unit_test.go"}, "internal/pkg/unit_test.go", "internal/pkg/prod.go::Run"); err == nil {
		t.Fatal("absentOverlayFiles accepted hiding the tagged unit file")
	}
	if _, err := loadRemovedOverlayPaths(tree, []string{"../escape.go"}, nil); err == nil {
		t.Fatal("loadRemovedOverlayPaths accepted path escaping tree")
	}
}

// VALIDATES: break overlays override any commit-isolation base entry for the
// same producer path, and commitScopeOverlay.sourceReader serves overlay
// content/deletions ahead of disk files without touching the working tree.
// PREVENTS: a broken producer overlay colliding with its HEAD base entry when
// `./le rfc record` runs commit-isolated on a shared checkout.
func TestCommitScopeOverlayBreakOverridesBaseAndReader(t *testing.T) {
	tree := t.TempDir()
	prodPath := filepath.Join(tree, "internal", "pkg", "prod.go")
	if err := os.MkdirAll(filepath.Dir(prodPath), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prodPath, []byte("package pkg\nfunc Run() int { return 99 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	scope := commitScopeOverlayFromMap(map[string]testoverlay.File{
		"internal/pkg/prod.go":  {Rel: "internal/pkg/prod.go", Content: "package pkg\nfunc Run() int { return 1 }\n"},
		"internal/pkg/stale.go": {Rel: "internal/pkg/stale.go", Absent: true},
	})
	reader := scope.sourceReader(tree)
	got := reader.read("internal/pkg/prod.go")
	if got == nil || !strings.Contains(*got, "return 1") {
		t.Fatalf("overlay sourceReader prod.go = %v, want HEAD overlay content", got)
	}
	if reader.read("internal/pkg/stale.go") != nil {
		t.Fatal("overlay sourceReader returned content for Absent file")
	}

	runner := observationRunner{absent: scope.files}
	merged := runner.withAbsent([]testoverlay.File{
		{Rel: "internal/pkg/prod.go", Content: "package pkg\nfunc Run() int { panic(\"break\") }\n"},
	})
	if len(merged) != 2 {
		t.Fatalf("withAbsent len = %d, want 2 (%+v)", len(merged), merged)
	}
	if merged[0].Rel != "internal/pkg/stale.go" || !merged[0].Absent {
		t.Fatalf("merged[0] = %+v, want Absent stale.go", merged[0])
	}
	if merged[1].Rel != "internal/pkg/prod.go" || !strings.Contains(merged[1].Content, "panic") {
		t.Fatalf("merged[1] = %+v, want broken prod.go overriding base", merged[1])
	}

	// Single-break revert skips -coverpkg only when a base overlay entry sits
	// inside the unit or producer package (working around go tool cover ignoring
	// -overlay). Unrelated package overlays still collect coverage profiles.
	unrelated := observationRunner{
		carrier: Carrier{Kind: kindUnit},
		tag:     Tag{File: "internal/unit/u_test.go"},
		record:  DiscriminationRecord{Route: RouteRevert, Producer: "internal/prod/p.go::Run"},
		absent:  []testoverlay.File{{Rel: "internal/other/x.go", Content: "package other\n"}},
	}
	if !unrelated.wantsProfile() {
		t.Fatal("wantsProfile() = false for unrelated package overlay, want true")
	}
	overlapping := unrelated
	overlapping.absent = []testoverlay.File{{Rel: "internal/prod/dirty.go", Content: "package prod\n"}}
	if overlapping.wantsProfile() {
		t.Fatal("wantsProfile() = true when overlay masks a file in the producer package, want false")
	}

	filtered := scope.filterTags([]Tag{
		{File: "internal/pkg/prod.go", RID: "RFC4271-1-1"},
		{File: "internal/pkg/stale.go", RID: "RFC4271-1-2"},
	})
	if len(filtered) != 1 || filtered[0].File != "internal/pkg/prod.go" {
		t.Fatalf("filterTags = %+v, want only non-Absent prod.go tag", filtered)
	}
}
