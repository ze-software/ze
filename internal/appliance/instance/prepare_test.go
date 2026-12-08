package instance

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/modfile"
)

// TestDeriveConfigJSONPreservesFields verifies the JSON patch appends to
// KernelExtraArgs while preserving base args and unknown fields, and never
// mutates the source bytes.
//
// VALIDATES: a prepared instance keeps every config field the build does not
// understand.
// PREVENTS: a gokrazy config field being silently dropped when the instance is
// relocated.
func TestDeriveConfigJSONPreservesFields(t *testing.T) {
	src := []byte(`{
    "Hostname": "ze",
    "KernelExtraArgs": ["loglevel=8"],
    "SomeFutureField": {"nested": [1, 2, 3]},
    "Packages": ["a", "b"]
}`)
	srcCopy := append([]byte(nil), src...)

	out, err := deriveConfigJSON(src, []string{"default_hugepagesz=2M", "hugepages=512"})
	if err != nil {
		t.Fatalf("deriveConfigJSON: %v", err)
	}
	if !bytes.Equal(src, srcCopy) {
		t.Fatal("source bytes were mutated")
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatalf("result is not valid JSON: %v", err)
	}

	if _, ok := obj["SomeFutureField"]; !ok {
		t.Error("unknown field SomeFutureField dropped")
	}
	if _, ok := obj["Hostname"]; !ok {
		t.Error("Hostname dropped")
	}

	var args []string
	if err := json.Unmarshal(obj["KernelExtraArgs"], &args); err != nil {
		t.Fatalf("KernelExtraArgs not an array: %v", err)
	}
	want := []string{"loglevel=8", "default_hugepagesz=2M", "hugepages=512"}
	if strings.Join(args, ",") != strings.Join(want, ",") {
		t.Errorf("KernelExtraArgs = %v, want %v (base args must precede appended args)", args, want)
	}
}

// TestDeriveConfigJSONNoBaseArgs verifies KernelExtraArgs is created when the
// source has none.
func TestDeriveConfigJSONNoBaseArgs(t *testing.T) {
	out, err := deriveConfigJSON([]byte(`{"Hostname":"ze"}`), []string{"hugepages=4"})
	if err != nil {
		t.Fatalf("deriveConfigJSON: %v", err)
	}
	var obj struct {
		KernelExtraArgs []string
	}
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if len(obj.KernelExtraArgs) != 1 || obj.KernelExtraArgs[0] != "hugepages=4" {
		t.Errorf("KernelExtraArgs = %v, want [hugepages=4]", obj.KernelExtraArgs)
	}
}

// TestDeriveConfigJSONNoExtraArgs verifies a preparation with no extra kernel
// arguments still produces a valid config and adds no arguments. Preparation is
// unconditional (AC-1), so the empty case is the common one.
//
// VALIDATES: AC-1 -- preparing a plain build changes nothing about its cmdline.
// PREVENTS: unconditional preparation silently altering non-hugepage images.
func TestDeriveConfigJSONNoExtraArgs(t *testing.T) {
	out, err := deriveConfigJSON([]byte(`{"Hostname":"ze","KernelExtraArgs":["loglevel=8"]}`), nil)
	if err != nil {
		t.Fatalf("deriveConfigJSON: %v", err)
	}
	var obj struct {
		KernelExtraArgs []string
	}
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if len(obj.KernelExtraArgs) != 1 || obj.KernelExtraArgs[0] != "loglevel=8" {
		t.Errorf("KernelExtraArgs = %v, want the base args unchanged", obj.KernelExtraArgs)
	}
}

// zeModRelative is the shape of the checked-in ze builddir module: it replaces
// ze with a path seven levels up, which is the repository root only at the
// builddir's original depth.
const zeModRelative = `module gokrazy/build/github.com/ze-software/ze

go 1.26

require github.com/ze-software/ze v0.0.0

replace github.com/ze-software/ze => ../../../../../../../
`

// gokrazyMod is the runtime builddir module: it pins github.com/gokrazy/gokrazy
// and receives only the prepared ze.invalid/updatesig bridge replace.
const gokrazyMod = `module gokrazy/build/ze

go 1.26.2

require github.com/gokrazy/gokrazy v0.0.0-20260703061218-a4a45a20149d // indirect
`

// pinnedMod is a builddir module with no filesystem-path replace and no
// gokrazy runtime reference; it must be copied through byte-for-byte.
const pinnedMod = `module gokrazy/build/ze

go 1.26.2

require example.com/standalone v1.0.0 // indirect
`

// writePreparedParentFixture lays out a gokrazy parent dir shaped like the
// checked-in one: <root>/deploy/appliance/ze/{config.json,ze.conf,builddir/...} plus
// <root>/go.mod and <root>/pkg/updatesig for the ze.invalid/updatesig bridge. It
// returns the repo root and the parent dir.
func writePreparedParentFixture(t *testing.T, origConfig []byte) (root, srcParent string) {
	t.Helper()
	root = t.TempDir()
	srcParent = filepath.Join(root, "deploy", "appliance")
	zeMod := filepath.Join(srcParent, "ze", "builddir", "github.com", "ze-software", "ze")
	gokMod := filepath.Join(srcParent, "ze", "builddir", "github.com", "gokrazy", "gokrazy")
	standaloneMod := filepath.Join(srcParent, "ze", "builddir", "example.com", "standalone")
	vendored := filepath.Join(root, "vendor", "example.com", "patched")
	updatesigDir := filepath.Join(root, "pkg", "updatesig")
	for _, d := range []string{zeMod, gokMod, standaloneMod, vendored, updatesigDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string, data []byte) {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, GoModName), []byte("module github.com/ze-software/ze\n\ngo 1.27\n"))
	write(filepath.Join(zeMod, "go.mod"), []byte(zeModRelative))
	write(filepath.Join(zeMod, "go.sum"), []byte("codeberg.org/example v0.0.0 h1:deadbeef=\n"))
	write(filepath.Join(gokMod, "go.mod"), []byte(gokrazyMod))
	write(filepath.Join(standaloneMod, "go.mod"), []byte(pinnedMod))
	kernelMod := filepath.Join(srcParent, "ze", "builddir", filepath.FromSlash(KernelModule))
	if err := os.MkdirAll(kernelMod, 0o755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(kernelMod, "go.mod"), []byte(trackedKernelMod))
	write(filepath.Join(srcParent, "ze", "config.json"), origConfig)
	write(filepath.Join(srcParent, "ze", "ze.conf"), []byte("seed"))
	write(filepath.Join(root, "vendor", "modules.txt"), []byte("# example.com/patched v1.2.3\n## explicit; go 1.26\nexample.com/patched\n"))
	write(filepath.Join(vendored, "patched.go"), []byte("package patched\nconst Patched = true\n"))
	write(filepath.Join(updatesigDir, "statement.go"), []byte("package updatesig\n"))
	write(filepath.Join(updatesigDir, "verify.go"), []byte("package updatesig\n"))
	write(filepath.Join(updatesigDir, "verify_test.go"), []byte("package updatesig\n"))
	return root, srcParent
}

// TestPrepare verifies the prepared parent dir carries a patched config.json,
// symlinks sibling files, carries a complete builddir whose filesystem-path
// replaces still resolve from the new depth, lives under the project tmp/, and
// leaves the checked-in source untouched.
//
// VALIDATES: AC-3, AC-4 -- a prepared build resolves the checked-in pins.
// PREVENTS: gok silently falling back to `go get` and building unpinned
// upstream versions, which happened on 2026-07-18 and 2026-07-20 for the
// kernel module then pinned.
func TestPrepare(t *testing.T) {
	origConfig := []byte(`{"Hostname":"ze","KernelExtraArgs":["loglevel=8"]}`)
	root, srcParent := writePreparedParentFixture(t, origConfig)
	srcInstance := filepath.Join(srcParent, "ze")

	parent, cleanup, err := Prepare(srcParent, testOptions(t, "hugepages=512"))
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	defer cleanup()

	// Patched config.json carries the extra arg.
	patched, err := os.ReadFile(filepath.Join(parent, "ze", "config.json"))
	if err != nil {
		t.Fatalf("read patched config: %v", err)
	}
	if !strings.Contains(string(patched), "hugepages=512") || !strings.Contains(string(patched), "loglevel=8") {
		t.Errorf("patched config missing args:\n%s", patched)
	}

	// ze.conf symlinked in.
	if _, err := os.Stat(filepath.Join(parent, "ze", "ze.conf")); err != nil {
		t.Errorf("ze.conf not present in prepared dir: %v", err)
	}

	// The prepared parent lives under the project tmp/, not the system temp dir.
	wantTmp := filepath.Join(root, "tmp")
	if !strings.HasPrefix(parent, wantTmp+string(filepath.Separator)) {
		t.Errorf("prepared parent %s is not under project tmp %s", parent, wantTmp)
	}

	// builddir travels with the instance: every module and its sum.
	preparedZeMod := filepath.Join(parent, "ze", "builddir", "github.com", "ze-software", "ze", "go.mod")
	preparedGokMod := filepath.Join(parent, "ze", "builddir", "github.com", "gokrazy", "gokrazy", "go.mod")
	preparedZeSum := filepath.Join(parent, "ze", "builddir", "github.com", "ze-software", "ze", "go.sum")
	for _, p := range []string{preparedZeMod, preparedGokMod, preparedZeSum} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("builddir entry missing from prepared instance: %v", err)
		}
	}

	// The relative self-replace is rewritten to the absolute path it named at the
	// source depth, so it still resolves to the repository root.
	preparedData, err := os.ReadFile(preparedZeMod)
	if err != nil {
		t.Fatalf("read prepared ze go.mod: %v", err)
	}
	f, err := modfile.Parse(preparedZeMod, preparedData, nil)
	if err != nil {
		t.Fatalf("parse prepared ze go.mod: %v", err)
	}
	var selfReplace *modfile.Replace
	for _, r := range f.Replace {
		if r.Old.Path == "github.com/ze-software/ze" {
			selfReplace = r
		}
	}
	if selfReplace == nil {
		t.Fatalf("prepared ze go.mod lost its self-replace:\n%s", preparedData)
	}
	// Compare resolved paths, not spellings: copyBuildDir resolves the builddir
	// source through EvalSymlinks, and on darwin the tempdir prefix /var is a
	// symlink to /private/var, so the written target is the resolved form of
	// the same directory. The property under test is "the replace resolves to
	// the repository root", not a particular spelling of it.
	got := selfReplace.New.Path
	gotResolved, gotErr := filepath.EvalSymlinks(got)
	wantResolved, wantErr := filepath.EvalSymlinks(root)
	if gotErr != nil || wantErr != nil || gotResolved != wantResolved {
		t.Errorf("replace target = %q (resolved %q, %v), want the repo root %q (resolved %q, %v)",
			got, gotResolved, gotErr, root, wantResolved, wantErr)
	}
	hasZe := false
	for _, r := range f.Require {
		if r.Mod.Path == "github.com/ze-software/ze" {
			hasZe = true
		}
	}
	if !hasZe {
		t.Errorf("prepared ze go.mod lost its require:\n%s", preparedData)
	}

	// A module with no filesystem-path replace and no gokrazy runtime reference
	// is copied byte-for-byte.
	preparedStandaloneMod := filepath.Join(parent, "ze", "builddir", "example.com", "standalone", "go.mod")
	standaloneData, err := os.ReadFile(preparedStandaloneMod)
	if err != nil {
		t.Fatalf("read prepared standalone go.mod: %v", err)
	}
	if string(standaloneData) != pinnedMod {
		t.Errorf("standalone go.mod was rewritten:\n%s", standaloneData)
	}

	// The gokrazy runtime module retains its tracked upstream require and gains
	// only the ze.invalid/updatesig bridge require and replace.
	gokData, err := os.ReadFile(preparedGokMod)
	if err != nil {
		t.Fatalf("read prepared gokrazy go.mod: %v", err)
	}
	gokFile, err := modfile.Parse(preparedGokMod, gokData, nil)
	if err != nil {
		t.Fatalf("parse prepared gokrazy go.mod: %v", err)
	}
	var hasGokReq, hasUpdatesigReq bool
	for _, r := range gokFile.Require {
		switch r.Mod.Path {
		case gokrazyRuntimeModule:
			hasGokReq = true
		case UpdatesigModule:
			if r.Mod.Version == updatesigVersion {
				hasUpdatesigReq = true
			}
		}
	}
	if len(gokFile.Require) != 2 || !hasGokReq || !hasUpdatesigReq {
		t.Errorf("gokrazy go.mod requires unexpected (want %s + %s %s):\n%s", gokrazyRuntimeModule, UpdatesigModule, updatesigVersion, gokData)
	}
	if len(gokFile.Replace) != 1 || gokFile.Replace[0].Old.Path != UpdatesigModule {
		t.Errorf("gokrazy go.mod replaces unexpected:\n%s", gokData)
	}

	// Source config.json and source go.mod untouched.
	after, err := os.ReadFile(filepath.Join(srcInstance, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, origConfig) {
		t.Errorf("source config.json was modified:\n%s", after)
	}
	srcMod, err := os.ReadFile(filepath.Join(srcInstance, "builddir", "github.com", "ze-software", "ze", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if string(srcMod) != zeModRelative {
		t.Errorf("source ze go.mod was modified:\n%s", srcMod)
	}

	// Cleanup removes the prepared dir.
	cleanup()
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Errorf("cleanup did not remove prepared dir: %v", err)
	}
}

// trackedKernelMod is the shape of the checked-in kernel builddir module: it
// requires KernelModule, which only a prepared instance's replace can resolve.
const trackedKernelMod = `module gokrazy/build/ze

go 1.26.2

require ze.invalid/kernel v0.0.0
`

// TestReapStalePreparedDirs verifies that a prepared dir left behind by a build
// that died without cleanup (gok's pack.Main os.Exit skips both the deferred and
// the explicit cleanup) is removed by a later preparation, while a fresh sibling
// from a concurrent build is left alone.
//
// VALIDATES: the leak on gok's os.Exit build-failure path is bounded.
// PREVENTS: unbounded accumulation of orphaned tmp/appliance-build-* dirs.
func TestReapStalePreparedDirs(t *testing.T) {
	root, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze"}`))
	tmpRoot := filepath.Join(root, "tmp")
	if err := os.MkdirAll(tmpRoot, 0o750); err != nil {
		t.Fatal(err)
	}

	// A leaked dir from a long-dead build: old mtime.
	stale := filepath.Join(tmpRoot, "appliance-build-STALE")
	if err := os.MkdirAll(stale, 0o750); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	// A fresh dir from a concurrent build: recent mtime. Must survive.
	fresh := filepath.Join(tmpRoot, "appliance-build-FRESH")
	if err := os.MkdirAll(fresh, 0o750); err != nil {
		t.Fatal(err)
	}

	// A sibling that is not ours: must never be touched.
	bystander := filepath.Join(tmpRoot, "something-else")
	if err := os.MkdirAll(bystander, 0o750); err != nil {
		t.Fatal(err)
	}

	_, cleanup, err := Prepare(srcParent, testOptions(t))
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	defer cleanup()

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale prepared dir was not reaped: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("a fresh concurrent build's dir was wrongly reaped: %v", err)
	}
	if _, err := os.Stat(bystander); err != nil {
		t.Errorf("an unrelated sibling was reaped: %v", err)
	}
}

// TestPrepareIsolatesConcurrentBuilds verifies two preparations of the same
// source get distinct directories, so builds in one checkout cannot collide.
//
// VALIDATES: AC-11.
// PREVENTS: two concurrent builds in one checkout corrupting each other.
func TestPrepareIsolatesConcurrentBuilds(t *testing.T) {
	_, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze"}`))

	first, cleanupFirst, err := Prepare(srcParent, testOptions(t, "hugepages=4"))
	if err != nil {
		t.Fatalf("first Prepare: %v", err)
	}
	defer cleanupFirst()
	second, cleanupSecond, err := Prepare(srcParent, testOptions(t, "hugepages=4"))
	if err != nil {
		t.Fatalf("second Prepare: %v", err)
	}
	defer cleanupSecond()

	if first == second {
		t.Errorf("both builds share the prepared dir %s", first)
	}
}

// TestPrepareFailsClosedWithoutBuildDir verifies a source instance with NO
// builddir is refused. copyBuildDir guards an empty builddir, but an absent one
// would simply never be copied, and gok would resolve everything over the
// network from a prepared instance that looked fine.
//
// VALIDATES: AC-6 -- the fail-closed guard covers absence, not just emptiness.
// PREVENTS: a caller that assembles its own parent dir (the L2TP evidence
// script) silently producing an unpinned image by forgetting the builddir.
func TestPrepareFailsClosedWithoutBuildDir(t *testing.T) {
	root := t.TempDir()
	srcParent := filepath.Join(root, "deploy", "appliance")
	if err := os.WriteFile(filepath.Join(root, GoModName), []byte("module github.com/ze-software/ze\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srcParent, "ze"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcParent, "ze", "config.json"), []byte(`{"Hostname":"ze"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	_, cleanup, err := Prepare(srcParent, testOptions(t))
	if cleanup != nil {
		cleanup()
	}
	if err == nil {
		t.Fatal("Prepare accepted an instance with no builddir")
	}
	if !strings.Contains(err.Error(), buildDirName) {
		t.Errorf("error does not name the missing directory: %v", err)
	}
}

// TestPrepareAcceptsSymlinkedBuildDir verifies a builddir that is a SYMLINK to
// the real one is copied through. This lets a caller assemble a parent dir with
// a patched config.json without duplicating the builddir first, which is how the
// L2TP evidence script avoids carrying its own copy of this logic.
//
// VALIDATES: one preparer, not several.
// PREVENTS: callers reimplementing the copy because a symlink was rejected.
func TestPrepareAcceptsSymlinkedBuildDir(t *testing.T) {
	_, realParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze"}`))

	// A second parent whose builddir is a symlink to the real one.
	linkRoot := t.TempDir()
	linkParent := filepath.Join(linkRoot, "deploy", "appliance")
	if err := os.WriteFile(filepath.Join(linkRoot, GoModName), []byte("module github.com/ze-software/ze\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkInstance := filepath.Join(linkParent, "ze")
	if err := os.MkdirAll(linkInstance, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linkInstance, "config.json"), []byte(`{"Hostname":"ze"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(realParent, "ze", "builddir"), filepath.Join(linkInstance, "builddir")); err != nil {
		t.Fatal(err)
	}

	prepared, cleanup, err := Prepare(linkParent, testOptions(t))
	if err != nil {
		t.Fatalf("Prepare rejected a symlinked builddir: %v", err)
	}
	defer cleanup()

	zeMod := filepath.Join(prepared, "ze", "builddir", "github.com", "ze-software", "ze", GoModName)
	data, err := os.ReadFile(zeMod)
	if err != nil {
		t.Fatalf("prepared instance is missing the ze module: %v", err)
	}
	f, err := modfile.Parse(zeMod, data, nil)
	if err != nil {
		t.Fatalf("parse prepared ze go.mod: %v", err)
	}
	// The fixture also vendors a module, which Prepare binds with a replace
	// of its own, so the self-replace is found by its path, not by position.
	var selfReplace *modfile.Replace
	for _, r := range f.Replace {
		if r.Old.Path == "github.com/ze-software/ze" {
			selfReplace = r
		}
	}
	if selfReplace == nil {
		t.Fatalf("prepared ze go.mod lost its self-replace:\n%s", data)
	}
	if !filepath.IsAbs(selfReplace.New.Path) {
		t.Errorf("the self-replace was not absolutized through the symlink:\n%s", data)
	}
}

// TestCopyBuildDirFailsClosedWithoutModules verifies an empty builddir is a loud
// error, never a quiet copy that would leave gok resolving over the network.
//
// VALIDATES: AC-6 -- fail-closed guard on the pin set.
// PREVENTS: a silent unpinned build after a copy or layout regression.
func TestCopyBuildDirFailsClosedWithoutModules(t *testing.T) {
	src := filepath.Join(t.TempDir(), "builddir")
	if err := os.MkdirAll(filepath.Join(src, "github.com", "gokrazy"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := copyBuildDir(src, filepath.Join(t.TempDir(), "dst"))
	if err == nil {
		t.Fatal("copyBuildDir accepted a builddir with no go.mod")
	}
	if !strings.Contains(err.Error(), "no go.mod found") {
		t.Errorf("error does not name the cause: %v", err)
	}
}

// TestAbsolutizeReplacesLeavesVersionReplaces verifies a module-to-module version
// replace (serial-busybox) is not touched, and the file is returned
// unchanged when there is nothing to rewrite.
func TestAbsolutizeReplacesLeavesVersionReplaces(t *testing.T) {
	const versionReplace = `module gokrazy/build/ze

go 1.26.2

require github.com/gokrazy/serial-busybox v0.0.0-20250119153030-ac58ba7574e7 // indirect

replace github.com/gokrazy/gokrazy v0.0.0-20200501080617-f3445e01a904 => github.com/gokrazy/gokrazy v0.0.0-20260703061218-a4a45a20149d
`
	out, err := absolutizeReplaces(filepath.Join(t.TempDir(), "go.mod"), []byte(versionReplace))
	if err != nil {
		t.Fatalf("absolutizeReplaces: %v", err)
	}
	if string(out) != versionReplace {
		t.Errorf("version replace was rewritten:\n%s", out)
	}
}

// TestPrepareBindsCanonicalVendorSources guards source identity, embed-compatible
// files and nested-module ownership, which module version comparisons cannot see.
func TestPrepareBindsCanonicalVendorSources(t *testing.T) {
	root, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze"}`))
	vendor := filepath.Join(root, "vendor")
	declarations := "# example.com/patched v1.2.3\n## explicit; go 1.26\nexample.com/patched\n" +
		"# example.com/patched/nested v1.0.0\n## explicit; go 1.25\nexample.com/patched/nested\n"
	if err := os.WriteFile(filepath.Join(vendor, "modules.txt"), []byte(declarations), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"example.com/patched/assets/data.txt", "example.com/patched/nested/nested.go"} {
		path := filepath.Join(vendor, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("canonical source\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	parent, cleanup, err := Prepare(srcParent, testOptions(t))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	goMod := filepath.Join(parent, Name, buildDirName, "github.com", "ze-software", "ze", GoModName)
	data, err := os.ReadFile(goMod)
	if err != nil {
		t.Fatal(err)
	}
	f, err := modfile.Parse(goMod, data, nil)
	if err != nil {
		t.Fatal(err)
	}
	replacements := make(map[string]string)
	for _, r := range f.Replace {
		replacements[r.Old.Path] = r.New.Path
	}
	for modulePath, rel := range map[string]string{
		"example.com/patched":        "assets/data.txt",
		"example.com/patched/nested": "nested.go",
	} {
		dst := replacements[modulePath]
		if dst == "" {
			t.Fatalf("prepared build has no source binding for %s", modulePath)
		}
		source, err := os.Stat(filepath.Join(vendor, filepath.FromSlash(modulePath), rel))
		if err != nil {
			t.Fatal(err)
		}
		bound, err := os.Lstat(filepath.Join(dst, rel))
		if err != nil {
			t.Fatal(err)
		}
		if !bound.Mode().IsRegular() || !os.SameFile(source, bound) {
			t.Errorf("%s does not expose the canonical regular file", modulePath)
		}
	}
	if _, err := os.Stat(filepath.Join(replacements["example.com/patched"], "nested")); !os.IsNotExist(err) {
		t.Fatalf("parent module contains the nested module, causing ambiguous imports: %v", err)
	}
}

// TestPrepareTakesTheInstanceName verifies Prepare copies the instance the
// caller names, and refuses a name that is empty or is not one directory.
//
// VALIDATES: spec-ze-image-docker-host Phase 1, a second instance
// (deploy/appliance/docker-host) prepared through the same function as deploy/appliance/ze.
// PREVENTS: a build of one instance silently preparing the other, and a name
// that escapes the parent dir.
func TestPrepareTakesTheInstanceName(t *testing.T) {
	_, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"docker-host"}`))
	if err := os.Rename(filepath.Join(srcParent, "ze"), filepath.Join(srcParent, "docker-host")); err != nil {
		t.Fatal(err)
	}

	opts := testOptions(t)
	opts.Instance = "docker-host"
	parent, cleanup, err := Prepare(srcParent, opts)
	if err != nil {
		t.Fatalf("Prepare docker-host: %v", err)
	}
	defer cleanup()
	config, err := os.ReadFile(filepath.Join(parent, "docker-host", "config.json"))
	if err != nil {
		t.Fatalf("read prepared docker-host config: %v", err)
	}
	if !strings.Contains(string(config), `"docker-host"`) {
		t.Errorf("prepared config is not the docker-host instance's:\n%s", config)
	}
	if _, err := os.Stat(filepath.Join(parent, "docker-host", "builddir")); err != nil {
		t.Errorf("builddir did not travel with the docker-host instance: %v", err)
	}

	for _, name := range []string{"", "ze", "a/b", ".", ".."} {
		bad := testOptions(t)
		bad.Instance = name
		_, badCleanup, err := Prepare(srcParent, bad)
		if badCleanup != nil {
			badCleanup()
		}
		if err == nil {
			t.Errorf("Prepare accepted instance %q", name)
		}
	}
}

// TestPrepareAssemblesUpdatesigBridge verifies Prepare assembles the stdlib-only
// ze.invalid/updatesig bridge module from pkg/updatesig (hardlinking non-test
// Go files only) and injects replace ze.invalid/updatesig into every builddir
// module referencing github.com/gokrazy/gokrazy without triggering
// bindVendoredModules or modifying tracked files.
//
// VALIDATES: A-2 -- the patched gokrazy runtime resolves pkg/updatesig offline
// through ze.invalid/updatesig without changing upstream pins.
// PREVENTS: gok trying to fetch ze.invalid/updatesig over the network, or
// bindVendoredModules rewriting github.com/gokrazy/gokrazy's upstream pins.
func TestPrepareAssemblesUpdatesigBridge(t *testing.T) {
	root, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze"}`))

	// Add a companion gokrazy command module and a version-replace module
	// (matching cmd/randomd and serial-busybox in the real builddir).
	randomdDir := filepath.Join(srcParent, "ze", "builddir", "github.com", "gokrazy", "gokrazy", "cmd", "randomd")
	busyboxDir := filepath.Join(srcParent, "ze", "builddir", "github.com", "gokrazy", "serial-busybox")
	for _, dir := range []string{randomdDir, busyboxDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(randomdDir, GoModName), []byte(gokrazyMod), 0o644); err != nil {
		t.Fatal(err)
	}
	const busyboxMod = "module gokrazy/build/ze\n\ngo 1.26.2\n\nrequire github.com/gokrazy/serial-busybox v0.0.0-20250119153030-ac58ba7574e7 // indirect\n\nreplace github.com/gokrazy/gokrazy v0.0.0-20200501080617-f3445e01a904 => github.com/gokrazy/gokrazy v0.0.0-20260703061218-a4a45a20149d\n"
	if err := os.WriteFile(filepath.Join(busyboxDir, GoModName), []byte(busyboxMod), 0o644); err != nil {
		t.Fatal(err)
	}

	prepared, cleanup, err := Prepare(srcParent, testOptions(t))
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	defer cleanup()

	bridgeDir := filepath.Join(prepared, updatesigPackageDir)
	bridgeModData, err := os.ReadFile(filepath.Join(bridgeDir, GoModName))
	if err != nil {
		t.Fatalf("read bridge go.mod: %v", err)
	}
	bridgeMod, err := modfile.Parse(GoModName, bridgeModData, nil)
	if err != nil {
		t.Fatalf("parse bridge go.mod: %v", err)
	}
	if bridgeMod.Module.Mod.Path != UpdatesigModule {
		t.Errorf("bridge module = %q, want %q", bridgeMod.Module.Mod.Path, UpdatesigModule)
	}
	if len(bridgeMod.Require) != 0 {
		t.Errorf("bridge go.mod must have zero requires, got %d:\n%s", len(bridgeMod.Require), bridgeModData)
	}

	for _, name := range []string{"statement.go", "verify.go"} {
		srcInfo, err := os.Stat(filepath.Join(root, "pkg", "updatesig", name))
		if err != nil {
			t.Fatal(err)
		}
		dstInfo, err := os.Lstat(filepath.Join(bridgeDir, name))
		if err != nil {
			t.Fatalf("bridge missing %s: %v", name, err)
		}
		if !dstInfo.Mode().IsRegular() {
			t.Errorf("bridge %s is not a regular file", name)
		}
		if !os.SameFile(srcInfo, dstInfo) {
			t.Errorf("bridge %s is not hard-linked to pkg/updatesig/%s", name, name)
		}
	}
	if _, err := os.Stat(filepath.Join(bridgeDir, "verify_test.go")); !os.IsNotExist(err) {
		t.Errorf("bridge included test file verify_test.go: %v", err)
	}

	for _, rel := range []string{
		"github.com/gokrazy/gokrazy",
		"github.com/gokrazy/gokrazy/cmd/randomd",
		"github.com/gokrazy/serial-busybox",
	} {
		modPath := filepath.Join(prepared, Name, buildDirName, filepath.FromSlash(rel), GoModName)
		data, err := os.ReadFile(modPath)
		if err != nil {
			t.Fatalf("read prepared %s/go.mod: %v", rel, err)
		}
		f, err := modfile.Parse(modPath, data, nil)
		if err != nil {
			t.Fatalf("parse prepared %s/go.mod: %v", rel, err)
		}
		var updatesigReqVersion string
		for _, r := range f.Require {
			if r.Mod.Path == UpdatesigModule {
				updatesigReqVersion = r.Mod.Version
			}
		}
		if updatesigReqVersion != updatesigVersion {
			t.Errorf("%s require %s = %q, want %q", rel, UpdatesigModule, updatesigReqVersion, updatesigVersion)
		}
		var updatesigTarget string
		for _, r := range f.Replace {
			if r.Old.Path == UpdatesigModule {
				updatesigTarget = r.New.Path
			}
			if r.Old.Path == "example.com/patched" {
				t.Errorf("%s unexpectedly received vendor binding for %s", rel, r.Old.Path)
			}
		}
		if updatesigTarget != bridgeDir {
			t.Errorf("%s replace %s = %q, want %q", rel, UpdatesigModule, updatesigTarget, bridgeDir)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(modPath), "vendor-modules")); !os.IsNotExist(err) {
			t.Errorf("%s unexpectedly created vendor-modules: %v", rel, err)
		}
	}

	// Tracked gokrazy/gokrazy go.mod remains untouched.
	trackedGok, err := os.ReadFile(filepath.Join(srcParent, Name, buildDirName, "github.com", "gokrazy", "gokrazy", GoModName))
	if err != nil {
		t.Fatal(err)
	}
	if string(trackedGok) != gokrazyMod {
		t.Errorf("tracked gokrazy go.mod was modified:\n%s", trackedGok)
	}

	// Fail closed when pkg/updatesig is absent.
	if err := os.RemoveAll(filepath.Join(root, "pkg", "updatesig")); err != nil {
		t.Fatal(err)
	}
	_, badCleanup, err := Prepare(srcParent, testOptions(t))
	if badCleanup != nil {
		badCleanup()
	}
	if err == nil {
		t.Fatal("Prepare succeeded without pkg/updatesig")
	}
	if !strings.Contains(err.Error(), UpdatesigModule) {
		t.Errorf("missing pkg/updatesig refusal does not name %s: %v", UpdatesigModule, err)
	}
}

// TestReplaceUpdatesigGoDirective verifies replaceUpdatesig raises an older or
// absent go directive to updatesigGoVersion so offline builds can require
// ze.invalid/updatesig without mutating tracked builddir go.mod files, while
// preserving a newer go directive unchanged.
//
// VALIDATES: prepared builddir go.mod files satisfy ze.invalid/updatesig's go
// directive minimum under GOPROXY=off.
// PREVENTS: Go 1.27 refusing to build github.com/gokrazy/gokrazy offline when
// a tracked builddir module still declares go 1.26.2.
func TestReplaceUpdatesigGoDirective(t *testing.T) {
	cases := []struct {
		name    string
		goLine  string
		wantVer string
	}{
		{name: "upgrades older 1.26.2", goLine: "go 1.26.2\n\n", wantVer: updatesigGoVersion},
		{name: "preserves newer 1.27.4", goLine: "go 1.27.4\n\n", wantVer: "1.27.4"},
		{name: "adds when absent", goLine: "", wantVer: updatesigGoVersion},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buildDir := t.TempDir()
			modDir := filepath.Join(buildDir, "github.com", "gokrazy", "gokrazy")
			if err := os.MkdirAll(modDir, 0o755); err != nil {
				t.Fatal(err)
			}
			modPath := filepath.Join(modDir, GoModName)
			content := "module gokrazy/build/ze\n\n" + tc.goLine + "require github.com/gokrazy/gokrazy v0.0.0-20260703061218-a4a45a20149d // indirect\n"
			if err := os.WriteFile(modPath, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			pkgDir := filepath.Join(t.TempDir(), updatesigPackageDir)
			if err := replaceUpdatesig(buildDir, pkgDir); err != nil {
				t.Fatalf("replaceUpdatesig: %v", err)
			}
			data, err := os.ReadFile(modPath)
			if err != nil {
				t.Fatal(err)
			}
			f, err := modfile.Parse(modPath, data, nil)
			if err != nil {
				t.Fatalf("parse updated go.mod: %v", err)
			}
			if f.Go == nil {
				t.Fatalf("updated go.mod has no go directive:\n%s", data)
			}
			if f.Go.Version != tc.wantVer {
				t.Errorf("go directive = %q, want %q:\n%s", f.Go.Version, tc.wantVer, data)
			}
		})
	}
}
