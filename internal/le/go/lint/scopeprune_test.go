// Related: scopeprune.go -- scoped flavor pre-pruning before go list
// Related: verifylint.go -- scoped planning integration and drift checks
//
// VALIDATES: scoped lint pre-pruning skips irrelevant matrix flavors before
// spawning go list while producing the exact same LintPlan as unpruned
// planning, respecting tree-walk exclusions, cross-toolchain dotted tags,
// ambient Go environment variables, symlinks, fail-safe fallbacks, and input
// drift checks across both sequential and parallel workers.
// PREVENTS: scoped lint falsely skipping a flavor that matches an unclaimed
// tagged, arch, microarch/release-tagged, compile-out, or !cgo file, falsely
// skipping nested vendor or symlinked directories, falsely scanning testdata or
// nested modules, or missing a concurrent file addition when all extra flavors
// prune.
package golint

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/le/job"
)

func newRealScopedModule(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOENV", "")
	t.Setenv("GOEXPERIMENT", "")
	t.Setenv("GOAMD64", "")
	t.Setenv("GOARM64", "")
	t.Setenv("GOOS", "")
	t.Setenv("GOARCH", "")
	writeLintFile(t, root, configName, fixtureConfig)
	writeLintFile(t, root, "go.mod", "module scopefixture\n\ngo 1.26.0\n")
	writeLintFile(t, root, ".gitignore", "tmp/\n")
	for rel, content := range files {
		writeLintFile(t, root, rel, content)
	}
	for _, argv := range [][]string{
		{"init", "--quiet"},
		{"add", "."},
		{"-c", "user.name=fixture", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "scoped prune fixture"},
	} {
		cmd := exec.CommandContext(t.Context(), "git", argv...)
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v: %s", argv, err, output)
		}
	}
	return root
}

func planRealScope(t *testing.T, root string, patterns []string, prune bool, workers int) (LintPlan, int) {
	t.Helper()
	var listCount atomic.Int64
	ops := runnerOps{
		lookPath: func(name string) (string, error) { return "/bin/" + name, nil },
		capture: func(ctx context.Context, argv []string, dir string, environment []string) commandResult {
			if len(argv) > 0 && argv[0] == listProgram {
				listCount.Add(1)
			}
			return captureCommand(ctx, argv, dir, environment)
		},
		stream:             func(context.Context, []string, string, []string, io.Writer) (int, error) { return 0, nil },
		release:            pinnedLinter,
		inputSnapshot:      unchangedSnapshot,
		inputChanges:       unchangedInputs,
		listWorkers:        workers,
		pruneScopedFlavors: prune,
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	plan, err := runner.planScope(patterns)
	if err != nil {
		t.Fatalf("planScope(%q, prune=%v, workers=%d): %v", patterns, prune, workers, err)
	}
	return plan, int(listCount.Load())
}

func assertPlansIdentical(t *testing.T, got, want LintPlan) {
	t.Helper()
	if got.NeedsTagless != want.NeedsTagless {
		t.Fatalf("NeedsTagless = %v, want %v", got.NeedsTagless, want.NeedsTagless)
	}
	if got.TaglessConfig != want.TaglessConfig {
		t.Fatalf("TaglessConfig = %q, want %q", got.TaglessConfig, want.TaglessConfig)
	}
	if len(got.Passes) != len(want.Passes) {
		t.Fatalf("pass count = %d, want %d", len(got.Passes), len(want.Passes))
	}
	for index := range want.Passes {
		gotPass, wantPass := got.Passes[index], want.Passes[index]
		if !reflect.DeepEqual(gotPass, wantPass) {
			t.Fatalf("pass %d (%s) differs:\n got: %#v\nwant: %#v", index, wantPass.Name, gotPass, wantPass)
		}
	}
}

func expectedMatrixCount() int {
	return len(basePasses()) + len(flavorMatrix([]string{"ze_a", "ze_b"}))
}

func findPass(t *testing.T, plan LintPlan, name string) *PassPlan {
	t.Helper()
	for index := range plan.Passes {
		if plan.Passes[index].Name == name {
			return &plan.Passes[index]
		}
	}
	t.Fatalf("pass %q not found in plan", name)
	return nil
}

// TestScopedPrunePlainPackageRunsOnlyBasePasses proves that a plain package
// with no build-tagged or arch-specific Go files (even with a non-.go header
// file beside it) runs only the two base go list calls, skips all 13 extra
// flavors, and matches the unpruned LintPlan.
func TestScopedPrunePlainPackageRunsOnlyBasePasses(t *testing.T) {
	root := newRealScopedModule(t, map[string]string{
		"pkg/plain/plain.go":      "package plain\n\nconst Value = 1\n",
		"pkg/plain/plain_test.go": "package plain\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) { _ = Value }\n",
		"pkg/plain/note.h":        "/* non-Go header should not defeat pruning */\n",
	})
	for _, workers := range []int{1, 4} {
		name := "sequential"
		if workers > 1 {
			name = "parallel"
		}
		t.Run(name, func(t *testing.T) {
			unpruned, unprunedCalls := planRealScope(t, root, []string{"./pkg/plain"}, false, workers)
			if unprunedCalls != expectedMatrixCount() {
				t.Fatalf("unpruned go list calls = %d, want %d", unprunedCalls, expectedMatrixCount())
			}
			pruned, prunedCalls := planRealScope(t, root, []string{"./pkg/plain"}, true, workers)
			if prunedCalls != len(basePasses()) {
				t.Fatalf("pruned go list calls = %d, want %d", prunedCalls, len(basePasses()))
			}
			for index := len(basePasses()); index < len(pruned.Passes); index++ {
				if !pruned.Passes[index].Skipped {
					t.Fatalf("extra pass %s was not skipped on plain package", pruned.Passes[index].Name)
				}
			}
			assertPlansIdentical(t, pruned, unpruned)
		})
	}
}

// TestScopedPruneTaggedPackageMatchesUnprunedExactly proves that scoped
// pruning selects every flavor matching an unclaimed tagged, arch, compile-out,
// or !cgo file, ignores non-Linux OS files, skips unmatched flavors, and
// produces the exact same LintPlan as unpruned planning.
func TestScopedPruneTaggedPackageMatchesUnprunedExactly(t *testing.T) {
	root := newRealScopedModule(t, map[string]string{
		"pkg/tagged/base.go":            "package tagged\n\nconst Base = 1\n",
		"pkg/tagged/distro.go":          "//go:build ze_distro\n\npackage tagged\n\nconst Distro = 1\n",
		"pkg/tagged/arch_arm64.go":      "package tagged\n\nconst Arm64 = 1\n",
		"pkg/tagged/arch_amd64.go":      "package tagged\n\nconst Amd64 = 1\n",
		"pkg/tagged/compileout.go":      "//go:build !ze_a\n\npackage tagged\n\nconst CompileOut = 1\n",
		"pkg/tagged/nocgo.go":           "//go:build !cgo\n\npackage tagged\n\nconst NoCgo = 1\n",
		"pkg/tagged/nocgo_appliance.go": "//go:build !cgo && ze_appliance\n\npackage tagged\n\nconst NoCgoAppliance = 1\n",
		"pkg/tagged/only_darwin.go":     "package tagged\n\nconst OnlyDarwin = 1\n",
		"pkg/tagged/only_freebsd.go":    "package tagged\n\nconst OnlyFreeBSD = 1\n",
	})

	// Base (2): host, linux-integration.
	// Matched extras: distro, appliance, personalities, compile-out (4), plus
	// each arch flavor whose _<arch>.go file the host pass did not already claim.
	wantArchQueries := 2
	if runtime.GOARCH == "arm64" || runtime.GOARCH == "amd64" {
		wantArchQueries = 1
	}
	wantPrunedCalls := len(basePasses()) + 4 + wantArchQueries

	for _, workers := range []int{1, 4} {
		name := "sequential"
		if workers > 1 {
			name = "parallel"
		}
		t.Run(name, func(t *testing.T) {
			unpruned, unprunedCalls := planRealScope(t, root, []string{"./pkg/tagged"}, false, workers)
			if unprunedCalls != expectedMatrixCount() {
				t.Fatalf("unpruned go list calls = %d, want %d", unprunedCalls, expectedMatrixCount())
			}
			pruned, prunedCalls := planRealScope(t, root, []string{"./pkg/tagged"}, true, workers)
			if prunedCalls != wantPrunedCalls {
				t.Fatalf("pruned go list calls = %d, want %d (skipped %d of %d)",
					prunedCalls, wantPrunedCalls, expectedMatrixCount()-wantPrunedCalls, expectedMatrixCount())
			}
			if !pruned.NeedsTagless {
				t.Fatal("pruned plan lost NeedsTagless for compile-out flavor")
			}
			assertPlansIdentical(t, pruned, unpruned)
		})
	}
}

// TestScopedPruneTreeWalkSkipsTestdataAndNestedModule proves that tree walking
// for ./pkg/... finds tagged-only subpackages (including nested pkg/vendor,
// which is a real package in module mode) while skipping testdata,
// dot/underscore directories, and nested Go modules.
func TestScopedPruneTreeWalkSkipsTestdataAndNestedModule(t *testing.T) {
	root := newRealScopedModule(t, map[string]string{
		"pkg/base/base.go":             "package base\n\nconst Base = 1\n",
		"pkg/distroonly/only.go":       "//go:build ze_distro\n\npackage distroonly\n\nconst Only = 1\n",
		"pkg/vendor/vend.go":           "//go:build ze_distro\n\npackage vendor\n\nconst Vend = 1\n",
		"pkg/base/testdata/ignored.go": "//go:build tinygo\n\npackage testdata\n",
		"pkg/nested/go.mod":            "module nestedmod\n\ngo 1.26.0\n",
		"pkg/nested/only.go":           "//go:build ze_installer\n\npackage nested\n",
		"pkg/.hidden/hidden.go":        "//go:build ze_setup\n\npackage hidden\n",
		"pkg/_under/under.go":          "//go:build ze_appliance\n\npackage under\n",
	})

	// Base (2) + distro + personalities (2) = 4 go list calls.
	const wantPrunedCalls = 4

	for _, workers := range []int{1, 4} {
		name := "sequential"
		if workers > 1 {
			name = "parallel"
		}
		t.Run(name, func(t *testing.T) {
			unpruned, _ := planRealScope(t, root, []string{"./pkg/..."}, false, workers)
			pruned, prunedCalls := planRealScope(t, root, []string{"./pkg/..."}, true, workers)
			if prunedCalls != wantPrunedCalls {
				t.Fatalf("pruned tree go list calls = %d, want %d", prunedCalls, wantPrunedCalls)
			}
			assertPlansIdentical(t, pruned, unpruned)

			distroPass := findPass(t, pruned, "distro")
			if distroPass.Skipped {
				t.Fatalf("distro pass = %#v, want runnable for ./pkg/distroonly and ./pkg/vendor", distroPass)
			}
			wantPkgs := []string{"./pkg/distroonly", "./pkg/vendor"}
			if !slices.Equal(distroPass.Packages, wantPkgs) {
				t.Fatalf("distro packages = %q, want %q", distroPass.Packages, wantPkgs)
			}
		})
	}
}

// TestScopedPruneDottedTagsAndToolEnvNoFalseSkip proves that cross-arch
// microarchitecture tags (amd64.v1, arm64.v8.0), future release tags
// (go1.99 && ze_distro), and GOEXPERIMENT/GOAMD64/GOARM64 overrides are never
// falsely skipped when build.Default reflects a different host arch or Go
// version.
func TestScopedPruneDottedTagsAndToolEnvNoFalseSkip(t *testing.T) {
	t.Run("real-scope-parity", func(t *testing.T) {
		root := newRealScopedModule(t, map[string]string{
			"pkg/dotted/base.go":   "package dotted\n\nconst Base = 1\n",
			"pkg/dotted/v1.go":     "//go:build amd64.v1\n\npackage dotted\n\nconst V1 = 1\n",
			"pkg/dotted/v8.go":     "//go:build arm64.v8.0\n\npackage dotted\n\nconst V8 = 1\n",
			"pkg/dotted/future.go": "//go:build go1.99 && ze_distro\n\npackage dotted\n\nconst Future = 1\n",
		})
		unpruned, _ := planRealScope(t, root, []string{"./pkg/dotted"}, false, 1)
		pruned, prunedCalls := planRealScope(t, root, []string{"./pkg/dotted"}, true, 1)
		if prunedCalls != expectedMatrixCount() {
			t.Fatalf("dotted-tag go list calls = %d, want conservative %d", prunedCalls, expectedMatrixCount())
		}
		crossArchPass := "linux-amd64"
		if runtime.GOARCH == "amd64" {
			crossArchPass = "linux-arm64"
		}
		if findPass(t, pruned, crossArchPass).Skipped {
			t.Fatalf("%s pass was falsely skipped for cross-arch microarch tag", crossArchPass)
		}
		assertPlansIdentical(t, pruned, unpruned)
	})

	t.Run("direct-flavor-match", func(t *testing.T) {
		t.Setenv("GOEXPERIMENT", "")
		t.Setenv("GOAMD64", "")
		t.Setenv("GOARM64", "")
		root := t.TempDir()
		writeLintFile(t, root, "pkg/d/amd64v1.go", "//go:build amd64.v1\n\npackage d\n")
		writeLintFile(t, root, "pkg/d/arm64v8.go", "//go:build arm64.v8.0\n\npackage d\n")
		writeLintFile(t, root, "pkg/d/future.go", "//go:build go1.99 && ze_distro\n\npackage d\n")
		dir := filepath.Join(root, "pkg", "d")
		cases := []struct {
			file   string
			flavor Flavor
			tags   []string
		}{
			{"amd64v1.go", Flavor{Name: "linux-amd64", GOOS: goosLinux, GOARCH: "amd64"}, []string{"ze_core"}},
			{"arm64v8.go", Flavor{Name: "linux-arm64", GOOS: goosLinux, GOARCH: "arm64"}, []string{"ze_core"}},
			{"future.go", Flavor{Name: "distro", GOOS: goosLinux, Tags: []string{"ze_distro"}}, []string{"ze_core", "ze_distro"}},
		}
		for _, tc := range cases {
			candidate := scopedCandidate{rel: "pkg/d/" + tc.file, absDir: dir, name: tc.file}
			if !flavorCanSelectAny(tc.flavor, tc.tags, []scopedCandidate{candidate}) {
				t.Fatalf("flavorCanSelectAny(%s, %s) = false, want true", tc.flavor.Name, tc.file)
			}
		}
	})

	t.Run("tool-env-override", func(t *testing.T) {
		root := t.TempDir()
		writeLintFile(t, root, "pkg/e/other.go", "//go:build freebsd\n\npackage e\n")
		candidate := scopedCandidate{rel: "pkg/e/other.go", absDir: filepath.Join(root, "pkg", "e"), name: "other.go"}
		flavor := Flavor{Name: "distro", GOOS: goosLinux, Tags: []string{"ze_distro"}}
		for _, key := range []string{"GOEXPERIMENT", "GOAMD64", "GOARM64"} {
			t.Run(key, func(t *testing.T) {
				t.Setenv("GOEXPERIMENT", "")
				t.Setenv("GOAMD64", "")
				t.Setenv("GOARM64", "")
				t.Setenv(key, "custom")
				if !flavorCanSelectAny(flavor, []string{"ze_core", "ze_distro"}, []scopedCandidate{candidate}) {
					t.Fatalf("flavorCanSelectAny with %s=custom returned false, want true", key)
				}
			})
		}
	})
}

// TestScopedPruneRespectsAmbientGoArchAndGoEnv proves that ambient GOARCH is
// honored when a flavor leaves GOARCH empty, and that custom GOENV or an active
// go.work workspace falls back to unpruned planning.
func TestScopedPruneRespectsAmbientGoArchAndGoEnv(t *testing.T) {
	t.Run("ambient-goarch", func(t *testing.T) {
		otherArch := "amd64"
		if runtime.GOARCH == "amd64" {
			otherArch = "arm64"
		}
		root := newRealScopedModule(t, map[string]string{
			"pkg/envarch/base.go":                     "package envarch\n\nconst Base = 1\n",
			"pkg/envarch/distro_" + otherArch + ".go": "//go:build ze_distro\n\npackage envarch\n\nconst Distro = 1\n",
		})
		t.Setenv("GOARCH", otherArch)
		unpruned, _ := planRealScope(t, root, []string{"./pkg/envarch"}, false, 1)
		pruned, prunedCalls := planRealScope(t, root, []string{"./pkg/envarch"}, true, 1)
		// Base (2) + distro + personalities (2) = 4 go list calls.
		if prunedCalls != 4 {
			t.Fatalf("ambient GOARCH pruned go list calls = %d, want 4", prunedCalls)
		}
		distroPass := findPass(t, pruned, "distro")
		if distroPass.Skipped {
			t.Fatalf("distro pass was falsely skipped under ambient GOARCH=%s", otherArch)
		}
		assertPlansIdentical(t, pruned, unpruned)
	})

	t.Run("custom-goenv-falls-back", func(t *testing.T) {
		root := newRealScopedModule(t, map[string]string{
			"pkg/plain/plain.go": "package plain\n\nconst Value = 1\n",
			"go.env":             "",
		})
		t.Setenv("GOENV", filepath.Join(root, "go.env"))
		unpruned, _ := planRealScope(t, root, []string{"./pkg/plain"}, false, 1)
		pruned, prunedCalls := planRealScope(t, root, []string{"./pkg/plain"}, true, 1)
		if prunedCalls != expectedMatrixCount() {
			t.Fatalf("GOENV go list calls = %d, want full fallback %d", prunedCalls, expectedMatrixCount())
		}
		assertPlansIdentical(t, pruned, unpruned)
	})

	t.Run("active-gowork-falls-back", func(t *testing.T) {
		root := newRealScopedModule(t, map[string]string{
			"pkg/plain/plain.go": "package plain\n\nconst Value = 1\n",
			"go.work":            "go 1.26.0\n\nuse .\n",
		})
		t.Setenv("GOWORK", "")
		t.Setenv("GOFLAGS", "")
		unpruned, _ := planRealScope(t, root, []string{"./pkg/plain"}, false, 1)
		pruned, prunedCalls := planRealScope(t, root, []string{"./pkg/plain"}, true, 1)
		if prunedCalls != expectedMatrixCount() {
			t.Fatalf("go.work go list calls = %d, want full fallback %d", prunedCalls, expectedMatrixCount())
		}
		assertPlansIdentical(t, pruned, unpruned)
	})
}

// TestScopedPruneSymlinkedDirFallsBackToUnpruned proves that symlinked tree
// roots (./pkg/linkdir/...) and symlinked subdirectories inside a tree fall
// back to unpruned planning so tagged files behind symlinks are never skipped.
func TestScopedPruneSymlinkedDirFallsBackToUnpruned(t *testing.T) {
	t.Run("symlinked-pattern-root", func(t *testing.T) {
		root := newRealScopedModule(t, map[string]string{
			"pkg/plain/plain.go": "package plain\n\nconst Value = 1\n",
			"ext/distro.go":      "//go:build ze_distro\n\npackage ext\n\nconst Distro = 1\n",
		})
		if err := os.Symlink(filepath.Join("..", "ext"), filepath.Join(root, "pkg", "linkdir")); err != nil {
			t.Fatalf("symlink pkg/linkdir: %v", err)
		}
		patterns := []string{"./pkg/plain", "./pkg/linkdir/..."}
		unpruned, _ := planRealScope(t, root, patterns, false, 1)
		pruned, prunedCalls := planRealScope(t, root, patterns, true, 1)
		if prunedCalls != expectedMatrixCount() {
			t.Fatalf("symlinked pattern root go list calls = %d, want full fallback %d", prunedCalls, expectedMatrixCount())
		}
		distroPass := findPass(t, pruned, "distro")
		if distroPass.Skipped {
			t.Fatalf("distro pass was falsely skipped behind symlinked pattern root: %#v", distroPass)
		}
		assertPlansIdentical(t, pruned, unpruned)
	})

	t.Run("symlinked-subdirectory", func(t *testing.T) {
		root := newRealScopedModule(t, map[string]string{
			"pkg/tree/base.go": "package tree\n\nconst Base = 1\n",
			"ext/distro.go":    "//go:build ze_distro\n\npackage ext\n\nconst Distro = 1\n",
		})
		if err := os.Symlink(filepath.Join("..", "..", "ext"), filepath.Join(root, "pkg", "tree", "sublink")); err != nil {
			t.Fatalf("symlink pkg/tree/sublink: %v", err)
		}
		patterns := []string{"./pkg/tree/..."}
		unpruned, _ := planRealScope(t, root, patterns, false, 1)
		pruned, prunedCalls := planRealScope(t, root, patterns, true, 1)
		if prunedCalls != expectedMatrixCount() {
			t.Fatalf("symlinked subdir go list calls = %d, want full fallback %d", prunedCalls, expectedMatrixCount())
		}
		assertPlansIdentical(t, pruned, unpruned)
	})
}

// TestScopedPruneFailSafeFallbacks proves that malformed build constraints,
// non-local import paths, unbounded patterns, and root escapes fall back to
// querying every flavor rather than falsely skipping any build.
func TestScopedPruneFailSafeFallbacks(t *testing.T) {
	t.Run("malformed-build-constraint", func(t *testing.T) {
		root := newRealScopedModule(t, map[string]string{
			"pkg/bad/base.go":   "package bad\n\nconst Value = 1\n",
			"pkg/bad/broken.go": "//go:build ((invalid\n\npackage bad\n",
		})
		unpruned, _ := planRealScope(t, root, []string{"./pkg/bad"}, false, 1)
		pruned, prunedCalls := planRealScope(t, root, []string{"./pkg/bad"}, true, 1)
		if prunedCalls != expectedMatrixCount() {
			t.Fatalf("malformed constraint go list calls = %d, want full fallback %d", prunedCalls, expectedMatrixCount())
		}
		assertPlansIdentical(t, pruned, unpruned)
	})

	t.Run("non-local-import-path", func(t *testing.T) {
		root := newRealScopedModule(t, map[string]string{
			"pkg/plain/plain.go": "package plain\n\nconst Value = 1\n",
		})
		unpruned, _ := planRealScope(t, root, []string{"scopefixture/pkg/plain"}, false, 1)
		pruned, prunedCalls := planRealScope(t, root, []string{"scopefixture/pkg/plain"}, true, 1)
		if prunedCalls != expectedMatrixCount() {
			t.Fatalf("import path go list calls = %d, want full fallback %d", prunedCalls, expectedMatrixCount())
		}
		assertPlansIdentical(t, pruned, unpruned)
	})

	t.Run("unbounded-and-escape-patterns", func(t *testing.T) {
		root := newRealScopedModule(t, map[string]string{
			"pkg/plain/plain.go": "package plain\n\nconst Value = 1\n",
		})
		rejected := [][]string{
			nil,
			{"./..."},
			{"././..."},
			{"./pkg..."},
			{"./pkg/.../sub"},
			{"./../escape"},
			{"../escape"},
			{"scopefixture/pkg/plain"},
			{"./missing"},
		}
		for _, patterns := range rejected {
			candidates, ok := collectScopedCandidates(root, patterns)
			if ok || len(candidates) != 0 {
				t.Fatalf("collectScopedCandidates(%q) = (%v, %v), want (nil, false)", patterns, candidates, ok)
			}
		}
		_, fullCalls := planRealScope(t, root, []string{"./..."}, true, 1)
		if fullCalls != expectedMatrixCount() {
			t.Fatalf("./... go list calls = %d, want %d", fullCalls, expectedMatrixCount())
		}
	})

	t.Run("cgo-and-nocgo-candidates", func(t *testing.T) {
		t.Setenv("GOEXPERIMENT", "")
		t.Setenv("GOAMD64", "")
		t.Setenv("GOARM64", "")
		root := t.TempDir()
		writeLintFile(t, root, "pkg/cgo/withcgo.go", "//go:build cgo\n\npackage cgo\n")
		writeLintFile(t, root, "pkg/cgo/nocgo.go", "//go:build !cgo\n\npackage cgo\n")
		dir := filepath.Join(root, "pkg", "cgo")
		flavor := Flavor{Name: "distro", GOOS: goosLinux, Tags: []string{"ze_distro"}}
		tags := []string{"ze_core", "ze_distro"}
		for _, name := range []string{"withcgo.go", "nocgo.go"} {
			candidate := scopedCandidate{rel: "pkg/cgo/" + name, absDir: dir, name: name}
			if !flavorCanSelectAny(flavor, tags, []scopedCandidate{candidate}) {
				t.Fatalf("flavorCanSelectAny(%s) = false, want true", name)
			}
		}
	})
}

// TestScopedPruneDetectsDriftEvenWhenAllExtrasPruned proves that a concurrent
// source file added after the base passes still fails planning via
// checkPlanningInputs, both when every extra flavor is pruned (len(needed) == 0)
// and when the new file activates an extra flavor.
func TestScopedPruneDetectsDriftEvenWhenAllExtrasPruned(t *testing.T) {
	cases := []struct {
		name      string
		addedFile string
		contents  string
		wantAfter string
	}{
		{
			name:      "all-extras-pruned",
			addedFile: "pkg/plain/late_freebsd.go",
			contents:  "//go:build freebsd\n\npackage plain\n",
			wantAfter: "scoped-flavor-prune",
		},
		{
			name:      "late-tagged-file",
			addedFile: "pkg/plain/late_distro.go",
			contents:  "//go:build ze_distro\n\npackage plain\n",
			wantAfter: "distro",
		},
	}

	for _, tc := range cases {
		for _, workers := range []int{1, 4} {
			mode := "sequential"
			if workers > 1 {
				mode = "parallel"
			}
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				root := newRealScopedModule(t, map[string]string{
					"pkg/plain/plain.go": "package plain\n\nconst Value = 1\n",
				})
				measured := realRunnerOps()
				var checks atomic.Int64
				ops := runnerOps{
					lookPath:      func(name string) (string, error) { return "/bin/" + name, nil },
					capture:       captureCommand,
					stream:        func(context.Context, []string, string, []string, io.Writer) (int, error) { return 0, nil },
					release:       pinnedLinter,
					inputSnapshot: measured.inputSnapshot,
					inputChanges: func(dir string, start job.InputSnapshot, reaches func(string) bool) ([]job.InputChange, error) {
						changes, err := measured.inputChanges(dir, start, reaches)
						if checks.Add(1) == int64(len(basePasses())) {
							writeLintFile(t, root, tc.addedFile, tc.contents)
						}
						return changes, err
					},
					listWorkers:        workers,
					pruneScopedFlavors: true,
				}
				runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
				if err != nil {
					t.Fatalf("newRunner: %v", err)
				}
				plan, err := runner.planScope([]string{"./pkg/plain"})
				if err == nil {
					t.Fatalf("drift after base passes produced a plan: %#v", plan)
				}
				wantMsg := "inputs changed during planning after " + tc.wantAfter
				if !strings.Contains(err.Error(), wantMsg) {
					t.Fatalf("drift refusal %q does not contain %q", err, wantMsg)
				}
				if !strings.Contains(err.Error(), tc.addedFile) {
					t.Fatalf("drift refusal %q does not name %s", err, tc.addedFile)
				}
			})
		}
	}
}
