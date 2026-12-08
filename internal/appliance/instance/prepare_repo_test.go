package instance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/modfile"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// repoRoot walks up from the test's working directory to the module root (the
// directory holding go.mod alongside deploy/appliance/). It returns "" when the layout is
// not present, so the tests below can skip rather than fail in a stripped tree.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "deploy", "appliance", Name, "config.json")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// TestPrepareRealInstanceCarriesEveryModule verifies preparation of the ACTUAL
// checked-in gokrazy instance carries every builddir module and every tracked
// go.sum. The synthetic fixtures elsewhere in this package use two modules; only
// this test proves the real eight survive, which is what gok resolves the image
// from.
//
// VALIDATES: AC-3 -- the prepared instance holds all eight builddir modules.
// PREVENTS: a copy that silently drops modules, which would send gok to the
// network for whatever it could not find (the 2026-07-18 kernel module defect).
func TestPrepareRealInstanceCarriesEveryModule(t *testing.T) {
	root := repoRoot(t)
	if root == "" {
		t.Skip("checked-in gokrazy instance not found; not a full checkout")
	}
	srcBuildDir := filepath.Join(root, "deploy", "appliance", Name, buildDirName)

	// Enumerate the tracked modules rather than hardcoding a count, so adding a
	// gokrazy submodule cannot leave this test asserting a stale number.
	var wantMods, wantSums []string
	if err := filepath.WalkDir(srcBuildDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(srcBuildDir, path)
		if relErr != nil {
			return relErr
		}
		switch d.Name() {
		case GoModName:
			wantMods = append(wantMods, rel)
		case "go.sum":
			wantSums = append(wantSums, rel)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk checked-in builddir: %v", err)
	}
	if len(wantMods) == 0 {
		t.Fatalf("no go.mod under %s; the fixture assumption is wrong", srcBuildDir)
	}

	prepared, cleanup, err := Prepare(filepath.Join(root, "deploy", "appliance"), testOptions(t))
	if err != nil {
		t.Fatalf("Prepare the real instance: %v", err)
	}
	defer cleanup()

	preparedBuildDir := filepath.Join(prepared, Name, buildDirName)
	for _, rel := range append(append([]string{}, wantMods...), wantSums...) {
		if _, err := os.Stat(filepath.Join(preparedBuildDir, rel)); err != nil {
			t.Errorf("prepared instance is missing %s: %v", rel, err)
		}
	}

	// Every filesystem-path replace must now be absolute and must exist. A
	// relative one would resolve against the new depth and point at nothing,
	// which is precisely how the pins were lost before.
	for _, rel := range wantMods {
		p := filepath.Join(preparedBuildDir, rel)
		data, readErr := os.ReadFile(p) //nolint:gosec // test-controlled path
		if readErr != nil {
			t.Errorf("read %s: %v", rel, readErr)
			continue
		}
		f, parseErr := modfile.Parse(p, data, nil)
		if parseErr != nil {
			t.Errorf("parse %s: %v", rel, parseErr)
			continue
		}
		for _, r := range f.Replace {
			if !modfile.IsDirectoryPath(r.New.Path) {
				continue // module-to-module version replace, depth-independent
			}
			if !filepath.IsAbs(r.New.Path) {
				t.Errorf("%s: replace %s => %s is still relative after preparation", rel, r.Old.Path, r.New.Path)
				continue
			}
			if _, err := os.Stat(r.New.Path); err != nil {
				t.Errorf("%s: replace %s => %s does not exist: %v", rel, r.Old.Path, r.New.Path, err)
			}
		}
	}
}

// listModules resolves the full module graph of the module rooted at dir,
// offline and against the checked-in gokrazy module cache, exactly as gok does
// (-mod=mod). It returns the raw "path version" lines, or an error.
func listModules(t *testing.T, dir, modcache string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "list", "-mod=mod", "-m", "-f", "{{.Path}} {{.Version}}", "all")
	cmd.Dir = dir
	var tb textbuf.Buffer
	cmd.Env = append(os.Environ(),
		tb.Str("GOMODCACHE=").Str(modcache).String(),
		"GOFLAGS=-modcacherw",
		"GOPROXY=off",
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// vendorGraph keeps the selected source graph for Ze. Upstream-only test
// requirements disappear when source modules receive minimal bridge manifests.
func vendorGraph(t *testing.T, root, graph string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "vendor", "modules.txt"))
	if err != nil {
		t.Fatal(err)
	}
	modules, err := parseVendorModules(string(data))
	if err != nil {
		t.Fatal(err)
	}
	selected := map[string]bool{
		"github.com/ze-software/ze":               true,
		"gokrazy/build/github.com/ze-software/ze": true,
	}
	for _, m := range modules {
		selected[m.path] = true
	}
	var result strings.Builder
	for line := range strings.SplitSeq(graph, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && selected[fields[0]] {
			result.WriteString(line)
			result.WriteByte('\n')
		}
	}
	return result.String()
}

// TestPreparedModulesResolveIdenticallyToTracked verifies that every builddir
// module keeps its selected source versions after preparation, offline and
// against the checked-in module cache. Ze compares its canonical vendor graph;
// system and kernel modules compare their complete upstream graphs.
//
// This is the assertion that would have caught the 2026-07-18 defect on the day
// it landed. "The build succeeded" does not distinguish a build that used the
// pins from one that silently fetched newer versions; only comparing the
// resolved graph does.
//
// the two t.Skip calls below are ENVIRONMENT guards on a new test,
// not a relaxation of existing coverage. They fire only outside a full checkout
// or before `./le setup install` has populated the cache, where no baseline
// exists to compare against. The test cannot skip its way to a false pass: if
// every module ends up skipped it calls t.Fatal, because a comparison test that
// compared nothing has proved nothing.
//
// VALIDATES: AC-5 -- per-module resolved versions are unchanged by preparation.
// PREVENTS: a preparation that quietly changes which upstream source is compiled
// into the appliance image, including its kernel.
func TestPreparedModulesResolveIdenticallyToTracked(t *testing.T) {
	root := repoRoot(t)
	if root == "" {
		t.Skip("checked-in gokrazy instance not found; not a full checkout")
	}
	modcache := filepath.Join(root, "third_party", "gokrazy", "modcache")
	// Probe the DOWNLOAD cache, not the modcache directory. Only the vendored
	// gokrazy init sources under third_party/gokrazy/modcache are tracked (60 files); the
	// download cache that makes `go list` resolve offline is gitignored. A fresh
	// checkout therefore has the directory but resolves nothing, so every module
	// lost its baseline and the zero-comparison guard below reddened CI on every
	// push instead of reporting an absent prerequisite.
	if _, err := os.Stat(filepath.Join(modcache, "cache", "download")); err != nil {
		t.Skip("third_party/gokrazy/modcache download cache not populated; run ./le setup install")
	}
	srcBuildDir := filepath.Join(root, "deploy", "appliance", Name, buildDirName)

	var mods []string
	if err := filepath.WalkDir(srcBuildDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == GoModName {
			rel, relErr := filepath.Rel(srcBuildDir, filepath.Dir(path))
			if relErr != nil {
				return relErr
			}
			mods = append(mods, rel)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk checked-in builddir: %v", err)
	}

	prepared, cleanup, err := Prepare(filepath.Join(root, "deploy", "appliance"), testOptions(t))
	if err != nil {
		t.Fatalf("Prepare the real instance: %v", err)
	}
	defer cleanup()
	preparedBuildDir := filepath.Join(prepared, Name, buildDirName)
	updatesigPkg := filepath.Join(prepared, updatesigPackageDir)

	compared := 0
	for _, rel := range mods {
		baselineDir := baselineModuleDir(t, filepath.Join(srcBuildDir, rel), updatesigPkg)
		want, wantErr := listModules(t, baselineDir, modcache)
		if wantErr != nil {
			// The tracked module itself cannot resolve offline, so there is no
			// baseline to compare against. Logging is honest here; failing would
			// blame preparation for a pre-existing cache gap.
			//
			// The go output is included because "exit status 1" alone is not
			// actionable: when every module lost its baseline the run ended at the
			// zero-comparison Fatal below with no indication of WHY go could not
			// resolve, which is exactly the state the QEMU unit phase reported.
			// a third ENVIRONMENT guard, in the same spirit as the two
			// documented on this test already, not a relaxed assertion. A missing Go
			// TOOLCHAIN is a prerequisite rather than a cache gap, and it strips every
			// module of its baseline at once -- so the zero-comparison Fatal below
			// fires and reads as a preparation regression when nothing was prepared
			// wrongly. The builddir modules pin a toolchain directive; when the
			// running Go is older and GOPROXY=off forbids fetching it, go reports
			// "toolchain not available" and resolves nothing. That is exactly the
			// QEMU VM, whose Go is installed by internal/le/test/qemu/run.go. The
			// test still cannot skip its way to a false pass: on a host with the
			// toolchain it runs in full, and ze-precommit-verify is that host.
			if strings.Contains(want, "toolchain not available") {
				t.Skipf("go toolchain pinned by the builddir modules is unavailable offline; run where it is installed, or bump the VM's Go in internal/le/test/qemu/run.go:\n%s", want)
			}
			t.Logf("no baseline for %s: tracked module does not resolve offline: %v\n%s", rel, wantErr, want)
			continue
		}
		got, gotErr := listModules(t, filepath.Join(preparedBuildDir, rel), modcache)
		if gotErr != nil {
			t.Errorf("%s: prepared module does not resolve offline though the tracked one does: %v\n%s", rel, gotErr, got)
			continue
		}
		if filepath.ToSlash(rel) == "github.com/ze-software/ze" {
			want = vendorGraph(t, root, want)
			got = vendorGraph(t, root, got)
		}
		if got != want {
			t.Errorf("%s: preparation changed the resolved module graph\n--- tracked ---\n%s\n--- prepared ---\n%s", rel, want, got)
		}
		compared++
	}

	if compared == 0 {
		t.Fatal("no module could be compared, so this test proved nothing; populate third_party/gokrazy/modcache with ./le setup install")
	}
	t.Logf("compared resolved module graphs for %d/%d builddir modules", compared, len(mods))
}

// baselineModuleDir returns the directory used to compute the tracked baseline
// module graph for srcDir. Modules that do not reference github.com/gokrazy/gokrazy
// resolve directly from srcDir. Because the patched gokrazy runtime requires the
// local ze.invalid/updatesig bridge, a gokrazy-referencing module resolves from a
// temporary copy of its tracked go.mod and go.sum carrying ONLY the local
// ze.invalid/updatesig replace so every upstream pin is still compared intact.
func baselineModuleDir(t *testing.T, srcDir, updatesigPkg string) string {
	t.Helper()
	modPath := filepath.Join(srcDir, GoModName)
	data, err := os.ReadFile(modPath) //nolint:gosec // test-controlled repo path
	if err != nil {
		t.Fatalf("read tracked %s: %v", modPath, err)
	}
	f, err := modfile.Parse(modPath, data, nil)
	if err != nil {
		t.Fatalf("parse tracked %s: %v", modPath, err)
	}
	if !referencesGokrazyRuntime(f) {
		return srcDir
	}
	if err := ensureUpdatesigGoVersion(f); err != nil {
		t.Fatalf("raise baseline go directive to %s: %v", updatesigGoVersion, err)
	}
	if err := f.AddRequire(UpdatesigModule, updatesigVersion); err != nil {
		t.Fatalf("add baseline %s require: %v", UpdatesigModule, err)
	}
	if err := f.AddReplace(UpdatesigModule, "", updatesigPkg, ""); err != nil {
		t.Fatalf("add baseline %s replace: %v", UpdatesigModule, err)
	}
	f.Cleanup()
	out, err := f.Format()
	if err != nil {
		t.Fatalf("format baseline %s: %v", modPath, err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, GoModName), out, 0o600); err != nil {
		t.Fatalf("write baseline go.mod: %v", err)
	}
	sumPath := filepath.Join(srcDir, "go.sum")
	if sumData, readErr := os.ReadFile(sumPath); readErr == nil { //nolint:gosec // test-controlled repo path
		if err := os.WriteFile(filepath.Join(dir, "go.sum"), sumData, 0o600); err != nil {
			t.Fatalf("write baseline go.sum: %v", err)
		}
	}
	return dir
}

// TestPreparedGokrazyRuntimeBuildsOffline verifies that the patched
// github.com/gokrazy/gokrazy runtime (including signed_update.go importing
// ze.invalid/updatesig) compiles offline inside the prepared builddir against
// the real third_party/gokrazy/modcache download cache.
//
// VALIDATES: A-2 -- the prepared ze.invalid/updatesig require + replace bridge
// compiles github.com/gokrazy/gokrazy end-to-end offline.
// PREVENTS: Go reading the unpatched upstream .mod from GOMODCACHE/cache/download
// and failing with "ze.invalid/updatesig is replaced but not required".
func TestPreparedGokrazyRuntimeBuildsOffline(t *testing.T) {
	root := repoRoot(t)
	if root == "" {
		t.Skip("checked-in gokrazy instance not found; not a full checkout")
	}
	modcache := filepath.Join(root, "third_party", "gokrazy", "modcache")
	if _, err := os.Stat(filepath.Join(modcache, "cache", "download")); err != nil {
		t.Skip("third_party/gokrazy/modcache download cache not populated; run ./le setup install")
	}

	prepared, cleanup, err := Prepare(filepath.Join(root, "deploy", "appliance"), testOptions(t))
	if err != nil {
		t.Fatalf("Prepare the real instance: %v", err)
	}
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", gokrazyRuntimeModule)
	cmd.Dir = filepath.Join(prepared, Name, buildDirName, filepath.FromSlash(gokrazyRuntimeModule))
	var tb textbuf.Buffer
	cmd.Env = append(os.Environ(),
		"GOOS=linux",
		"GOARCH=amd64",
		"CGO_ENABLED=0",
		"GOPROXY=off",
		tb.Str("GOMODCACHE=").Str(modcache).String(),
		"GOFLAGS=-modcacherw",
		"GODEBUG=goindex=0",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "toolchain not available") {
			t.Skipf("go toolchain pinned by the builddir modules is unavailable offline:\n%s", out)
		}
		t.Fatalf("offline build of %s in prepared builddir failed: %v\n%s", gokrazyRuntimeModule, err, out)
	}
}

// TestPrepareRealInstanceLeavesTrackedTreeClean verifies preparing the real
// instance writes nothing under the tracked gokrazy directory.
//
// VALIDATES: AC-2 at the unit level -- preparation is one-directional.
// PREVENTS: a build step mutating a tracked path, the cross-commit hazard this
// spec exists to remove.
func TestPrepareRealInstanceLeavesTrackedTreeClean(t *testing.T) {
	root := repoRoot(t)
	if root == "" {
		t.Skip("checked-in gokrazy instance not found; not a full checkout")
	}
	tracked := filepath.Join(root, "deploy", "appliance", Name)

	before, err := snapshotTree(tracked)
	if err != nil {
		t.Fatalf("snapshot before: %v", err)
	}

	prepared, cleanup, err := Prepare(filepath.Join(root, "deploy", "appliance"), testOptions(t, "hugepages=512"))
	if err != nil {
		t.Fatalf("Prepare the real instance: %v", err)
	}
	if !strings.HasPrefix(prepared, filepath.Join(root, "tmp")+string(filepath.Separator)) {
		t.Errorf("prepared parent %s is not under the project tmp/", prepared)
	}
	cleanup()

	after, err := snapshotTree(tracked)
	if err != nil {
		t.Fatalf("snapshot after: %v", err)
	}
	if len(before) != len(after) {
		t.Fatalf("tracked tree changed size: %d entries before, %d after", len(before), len(after))
	}
	for path, mod := range before {
		if after[path] != mod {
			t.Errorf("tracked file %s was modified by a build preparation", path)
		}
	}
}

// snapshotTree maps each regular file under dir to its size and modification
// time, enough to detect any write without hashing the whole builddir.
func snapshotTree(dir string) (map[string]string, error) {
	out := make(map[string]string)
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return statErr
		}
		var b strings.Builder
		b.WriteString(info.ModTime().UTC().Format("20060102150405.000000000"))
		b.WriteByte(':')
		b.WriteString(strings.TrimSpace(formatInt(info.Size())))
		out[path] = b.String()
		return nil
	})
	return out, err
}

func formatInt(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// TestNoRtr7KernelReference verifies the tree carries no route to the rtr7
// kernel: no file outside plan/ (the specs and records describing the removal)
// names its module, its builddir
// module is gone, and the instance's KernelPackage is ze's kernel module.
//
// VALIDATES: AC-4 -- ze's own kernel is the only kernel an image can carry.
// PREVENTS: a doc, default or skeleton that selects rtr7 again.
func TestNoRtr7KernelReference(t *testing.T) {
	root := repoRoot(t)
	if root == "" {
		t.Skip("checked-in gokrazy instance not found; not a full checkout")
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		t.Skip("not a git checkout, so the tracked file set is unknown")
	}

	rtr7 := "github.com/rtr7/" + "kernel" // split so this file does not match itself
	grep := exec.CommandContext(context.Background(), "git", "grep", "-l", "-F", rtr7, "--",
		".", ":!plan", ":!vendor", ":!third_party/gokrazy/modcache")
	grep.Dir = root
	out, err := grep.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		t.Errorf("files still name %s:\n%s", rtr7, out)
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		// git grep exits 1 when nothing matches.
	default:
		t.Fatalf("git grep: %v", err)
	}

	if _, err := os.Stat(filepath.Join(root, "deploy", "appliance", Name, buildDirName, "github.com", "rtr7")); !os.IsNotExist(err) {
		t.Errorf("the rtr7 builddir module is still present: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(root, "deploy", "appliance", Name, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct{ KernelPackage string }
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("parse instance config: %v", err)
	}
	if cfg.KernelPackage != KernelModule {
		t.Errorf("config.json KernelPackage = %q, want %q", cfg.KernelPackage, KernelModule)
	}
}
