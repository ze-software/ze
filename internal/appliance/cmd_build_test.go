package appliance

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance/permformat"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

// fakeLoopbackMount models what a real `mount -o loop,ro` makes VISIBLE, not just
// that it succeeded.
//
// tryLoopbackVerify (diskverify.go:84) runs the mount through runExternalFn and
// then STATS <mountDir>/ze/database.zefs with a real syscall. A stub that only
// reports success therefore leaves that check looking at an empty directory, and
// injectZeFS fails "loopback verify: ze/database.zefs not found". It never showed
// up on the dev host because the function returns early off Linux or when not
// root -- so it first appeared when the QEMU unit phase, which runs as root, was
// repaired and executed. Same principle as the debugfs stub below: model the
// tool's effect, not merely its exit code.
func fakeLoopbackMount(name string, args []string, dbContent []byte) {
	if len(args) == 0 {
		return
	}
	mountDir := args[len(args)-1]
	switch name {
	case "mount":
		if err := os.MkdirAll(filepath.Join(mountDir, "ze"), 0o700); err != nil {
			return
		}
		os.WriteFile(filepath.Join(mountDir, "ze", "database.zefs"), dbContent, 0o600) //nolint:errcheck,gosec // test fixture
	case "umount":
		os.RemoveAll(filepath.Join(mountDir, "ze")) //nolint:errcheck // test cleanup
	}
}

// useE2FSDir points every e2fsprogs tool at dir for the duration of the test, or
// marks them all absent when dir is "".
//
// Production resolves each tool INDEPENDENTLY (ResolveE2FSTool), because
// requiring one shared directory broke on distributions that split the package
// -- Alpine ships debugfs in e2fsprogs-extra. A test wanting a fake toolchain
// therefore has to redirect each one, which is all this does.
func useE2FSDir(t *testing.T, dir string) {
	t.Helper()
	oldMkfs, oldDebugfs, oldTune2fs, oldE2fsck := e2fsMkfs, e2fsDebugfs, e2fsTune2fs, e2fsE2fsck
	if dir == "" {
		e2fsMkfs, e2fsDebugfs, e2fsTune2fs, e2fsE2fsck = "", "", "", ""
	} else {
		e2fsMkfs = filepath.Join(dir, permformat.FormatTool)
		e2fsDebugfs = filepath.Join(dir, e2fsDebugfsTool)
		e2fsTune2fs = filepath.Join(dir, permformat.QuotaTool)
		e2fsE2fsck = filepath.Join(dir, permformat.CheckTool)
	}
	t.Cleanup(func() { e2fsMkfs, e2fsDebugfs, e2fsTune2fs, e2fsE2fsck = oldMkfs, oldDebugfs, oldTune2fs, oldE2fsck })
}

func TestEnsureModcacheRW(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	if err := ensureModcacheRW(); err != nil {
		t.Fatalf("empty GOFLAGS: %v", err)
	}
	if got := os.Getenv("GOFLAGS"); got != "-modcacherw" {
		t.Fatalf("empty GOFLAGS: got %q, want %q", got, "-modcacherw")
	}

	t.Setenv("GOFLAGS", "-mod=mod")
	if err := ensureModcacheRW(); err != nil {
		t.Fatalf("existing GOFLAGS: %v", err)
	}
	if got := os.Getenv("GOFLAGS"); got != "-mod=mod -modcacherw" {
		t.Fatalf("existing GOFLAGS: got %q, want %q", got, "-mod=mod -modcacherw")
	}

	t.Setenv("GOFLAGS", "-modcacherw -mod=mod")
	if err := ensureModcacheRW(); err != nil {
		t.Fatalf("already set: %v", err)
	}
	if got := os.Getenv("GOFLAGS"); got != "-modcacherw -mod=mod" {
		t.Fatalf("already set: got %q, want %q", got, "-modcacherw -mod=mod")
	}
}

func TestBuildUsesGokBuildFn(t *testing.T) {
	var called bool
	var gotArgs []string
	var gotArch string
	var gotCGO string
	var pinsVisibleToGok bool
	old := gokBuildFn
	gokBuildFn = func(args []string) error {
		called = true
		gotArgs = args
		gotArch = os.Getenv("GOARCH")
		gotCGO = os.Getenv("CGO_ENABLED")
		// runGokBuild defers cleanup of the prepared dir, so what gok can see must
		// be observed HERE, not after the call returns.
		if len(args) > 1 {
			_, err := os.Stat(filepath.Join(args[1], "ze", "builddir", "github.com", "ze-software", "ze", "go.mod"))
			pinsVisibleToGok = err == nil
		}
		return nil
	}
	defer func() { gokBuildFn = old }()

	oldExt := runExternalFn
	runExternalFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		return nil, nil
	}
	defer func() { runExternalFn = oldExt }()

	t.Setenv("GOARCH", archAMD64)
	t.Setenv("CGO_ENABLED", "1")

	// Every build now runs from a PREPARED instance under the project tmp/, so the
	// test needs a checked-in gokrazy tree to prepare from (AC-1).
	root := writeGokrazyFixture(t)

	cfg := &applianceConfig{}
	cfg.Image.Arch = archARM64
	cfg.Image.SizeBytes = 1073741824

	imgPath := filepath.Join(root, "test.img")
	runGokBuild(cfg, imgPath, nil)

	if !called {
		t.Fatal("gokBuildFn was not called")
	}

	// runGokBuild passes absolute paths because gok resolves modules from
	// third_party/gokrazy/modcache; relative paths would resolve incorrectly.
	wantImg, _ := filepath.Abs(imgPath)
	if len(gotArgs) != 9 {
		t.Fatalf("got %d args, want 9: %v", len(gotArgs), gotArgs)
	}
	if gotArgs[0] != "--parent_dir" {
		t.Fatalf("arg[0] = %q, want --parent_dir", gotArgs[0])
	}

	// The parent is the prepared copy under tmp/, NEVER the tracked gokrazy dir.
	// Asserting inequality alone would pass for any wrong path, so also pin the
	// prefix and confirm the pins traveled.
	tracked, _ := filepath.Abs(filepath.Join("deploy", "appliance"))
	if gotArgs[1] == tracked {
		t.Errorf("gok was pointed at the tracked dir %s", tracked)
	}
	wantTmp := filepath.Join(root, "tmp")
	if !strings.HasPrefix(gotArgs[1], wantTmp+string(filepath.Separator)) {
		t.Errorf("--parent_dir = %q, want a prepared dir under %q", gotArgs[1], wantTmp)
	}
	if !pinsVisibleToGok {
		t.Error("the prepared instance gok was handed carried no builddir pins, so gok would resolve every package over the network")
	}

	wantRest := []string{
		"-i", "ze",
		"overwrite",
		"--full", wantImg,
		"--target_storage_bytes", "1073741824",
	}
	for i, want := range wantRest {
		if gotArgs[i+2] != want {
			t.Errorf("arg[%d] = %q, want %q", i+2, gotArgs[i+2], want)
		}
	}
	if gotArch != archARM64 {
		t.Fatalf("GOARCH = %q, want %q", gotArch, archARM64)
	}
	if gotCGO != "0" {
		t.Fatalf("CGO_ENABLED = %q, want 0", gotCGO)
	}
}

// TestGokrazyConfigMatchesApplianceBuildTags asserts the gokrazy image builds
// cmd/ze with the same tag set as the native appliance build
// ("ze_core ze_appliance $(ZE_FEATURES)"): the ze_core base, the ze_appliance
// on-device mode tag, and every default-on feature gate declared in
// feature-gates.txt -- the single source of truth from which ZE_FEATURES is
// derived. The comparison is a set, not a fixed list, so a gate added to
// feature-gates.txt but not to the gokrazy config fails here instead of
// silently shipping a feature-less appliance image (the desync that left this
// test asserting a stale "ze_core only" after SSH was gated on).
func TestGokrazyConfigMatchesApplianceBuildTags(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "deploy", "appliance", "ze", "config.json")) //nolint:gosec // repo fixture
	if err != nil {
		t.Fatalf("read gokrazy config: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("parse gokrazy config: %v", err)
	}
	pkgConfig, ok := cfg["PackageConfig"].(map[string]any)
	if !ok {
		t.Fatal("PackageConfig missing")
	}
	zePkg, ok := pkgConfig["github.com/ze-software/ze/cmd/ze"].(map[string]any)
	if !ok {
		t.Fatal("ze package config missing")
	}
	rawTags, ok := zePkg["GoBuildTags"].([]any)
	if !ok {
		t.Fatal("GoBuildTags missing for ze package")
	}
	got := make(map[string]bool, len(rawTags))
	for _, v := range rawTags {
		s, ok := v.(string)
		if !ok {
			t.Fatalf("GoBuildTags entry %v is not a string", v)
		}
		got[s] = true
	}

	want := map[string]bool{"ze_core": true, "ze_appliance": true}
	for _, tag := range readFeatureGateTags(t) {
		want[tag] = true
	}

	for tag := range want {
		if !got[tag] {
			t.Errorf("gokrazy config GoBuildTags missing %q (ze_core/ze_appliance base or a feature-gates.txt gate); add it to deploy/appliance/ze/config.json", tag)
		}
	}
	for tag := range got {
		if !want[tag] {
			t.Errorf("gokrazy config GoBuildTags has unexpected %q (not the appliance base and not in feature-gates.txt); remove it or declare the gate in feature-gates.txt", tag)
		}
	}
}

// readFeatureGateTags returns the build-tag column of feature-gates.txt, through
// featuretags, the one reader of that manifest. A copy of the walk here would
// judge the gokrazy config against its own idea of the manifest.
func readFeatureGateTags(t *testing.T) []string {
	t.Helper()
	tags, err := repofeaturetags.DaemonTags(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("read the feature manifest: %v", err)
	}
	return tags
}

func TestBuildNoGokBinaryCheck(t *testing.T) {
	dir := t.TempDir()
	appDir := filepath.Join(dir, "test-app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Preparation is unconditional (AC-1), so even a build that stubs out gok
	// needs a checked-in gokrazy tree to prepare from.
	writeGokrazyFixture(t)

	cfg := &applianceConfig{}
	cfg.Identity.Name = "test-app"
	cfg.Image.Arch = archARM64
	cfg.Image.SizeBytes = 1073741824
	if err := saveConfig(ConfigPath(dir, "test-app"), cfg); err != nil {
		t.Fatal(err)
	}

	old := gokBuildFn
	gokBuildFn = func(args []string) error { return nil }
	defer func() { gokBuildFn = old }()

	oldExt := runExternalFn
	runExternalFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		return nil, nil
	}
	defer func() { runExternalFn = oldExt }()

	useE2FSDir(t, "/usr/sbin")

	code := runGokBuild(cfg, filepath.Join(appDir, "test.img"), nil)
	if code != exitOK {
		t.Errorf("runGokBuild returned %d, want %d", code, exitOK)
	}
}

func TestBuildGokFailure(t *testing.T) {
	old := gokBuildFn
	gokBuildFn = func(args []string) error {
		return os.ErrNotExist
	}
	defer func() { gokBuildFn = old }()

	cfg := &applianceConfig{}
	cfg.Image.SizeBytes = 1073741824

	code := runGokBuild(cfg, "/tmp/test.img", nil)
	if code != exitError {
		t.Errorf("runGokBuild returned %d on failure, want %d", code, exitError)
	}
}

// TestBuildValidatesConfig verifies buildOne rejects an out-of-range hugepage
// reservation before invoking the gok builder (AC-4, AC-7). The validation runs
// right after LoadConfig, so the builder must never be reached.
func TestBuildValidatesConfig(t *testing.T) {
	oldBase := baseDir
	baseDir = t.TempDir()
	defer func() { baseDir = oldBase }()

	appDir := filepath.Join(baseDir, "hp-app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig("hp-app")
	cfg.Image.Hugepages = &Hugepages{Size: "1gb", PageSize: "4mb"} // invalid: page-size must be 2mb or 1gb
	if err := saveConfig(ConfigPath(baseDir, "hp-app"), &cfg); err != nil {
		t.Fatal(err)
	}

	called := false
	old := gokBuildFn
	gokBuildFn = func(_ []string) error { called = true; return nil }
	defer func() { gokBuildFn = old }()

	if code := buildOne("hp-app"); code != exitError {
		t.Errorf("buildOne with invalid hugepages = %d, want exitError (%d)", code, exitError)
	}
	if called {
		t.Error("gok builder was invoked despite an invalid config")
	}
}

func TestGokSizeArg(t *testing.T) {
	tests := []struct {
		input int64
		want  string
	}{
		{0, "0"},
		{1073741824, "1073741824"},
		{-1, "-1"},
		{4294967296, "4294967296"},
	}
	for _, tt := range tests {
		got := gokSizeArg(tt.input)
		if got != tt.want {
			t.Errorf("gokSizeArg(%d) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestInjectZeFSUsesRunExternalFn(t *testing.T) {
	var calledNames []string
	var mkfsArgs []string
	old := runExternalFn
	defer func() { runExternalFn = old }()

	imgDir := t.TempDir()
	imgPath := filepath.Join(imgDir, "test.img")

	// Image must be large enough for extractPartition (Go ReadAt) to succeed.
	// Partition at LBA 8..15 → offset 4096, size 4096 → image >= 8192 bytes.
	writeInjectTestImage(t, imgPath)

	dbContent := []byte("test-database-zefs-content")
	dbPath := filepath.Join(imgDir, "database.zefs")
	if err := os.WriteFile(dbPath, dbContent, 0o644); err != nil {
		t.Fatal(err)
	}

	e2fs := t.TempDir()
	for _, tool := range []string{"mkfs.ext4", "debugfs", "tune2fs", "e2fsck"} {
		if err := os.WriteFile(filepath.Join(e2fs, tool), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	useE2FSDir(t, e2fs)

	// debugfs write is mocked: simulate success by injecting db bytes into
	// the perm temp file so verifyInjectedDB (bytes.Contains) passes, and write
	// a valid superblock from tune2fs so verifySuperblockProperties passes.
	runExternalFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		base := filepath.Base(name)
		calledNames = append(calledNames, base)
		if base == "mkfs.ext4" {
			mkfsArgs = append([]string{}, args...)
		}
		fakeLoopbackMount(base, args, dbContent)
		if base == "debugfs" {
			for _, a := range args {
				if len(a) > 6 && a[:6] == "write " {
					// Append db content to the perm temp file so verify passes.
					permTmp := args[len(args)-1]
					f, _ := os.OpenFile(permTmp, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec,errcheck // test
					if f != nil {
						f.Write(dbContent) //nolint:errcheck // test
						f.Close()          //nolint:errcheck // test
					}
				}
			}
		}
		if base == "tune2fs" {
			writeValidPermSuperblock(t, args[len(args)-1], nil)
		}
		return nil, nil
	}

	code := injectZeFS(t.Context(), imgPath, dbPath, "", runExternalFn)
	if code != exitOK {
		t.Fatalf("injectZeFS returned %d, want %d", code, exitOK)
	}

	hasMkfs := false
	hasDebugfs := false
	hasTune2fs := false
	hasE2fsck := false
	for _, n := range calledNames {
		switch n {
		case "mkfs.ext4":
			hasMkfs = true
		case "debugfs":
			hasDebugfs = true
		case "tune2fs":
			hasTune2fs = true
		case "e2fsck":
			hasE2fsck = true
		}
	}
	if !hasMkfs {
		t.Error("injectZeFS did not call mkfs.ext4 via runExternalFn")
	}
	if !hasDebugfs {
		t.Error("injectZeFS did not call debugfs via runExternalFn")
	}
	if !hasTune2fs {
		t.Error("injectZeFS did not call tune2fs via runExternalFn")
	}
	if !hasE2fsck {
		t.Error("injectZeFS did not call e2fsck via runExternalFn")
	}

	// mkfs.ext4 must force 4096-byte blocks. For partition LBA 8..15:
	// permSize = 4096, perm4K = 1, permBlocks = 1.
	foundB := false
	for i := 0; i+1 < len(mkfsArgs); i++ {
		if mkfsArgs[i] == "-b" && mkfsArgs[i+1] == "4096" {
			foundB = true
		}
	}
	if !foundB {
		t.Errorf("mkfs.ext4 missing -b 4096: %v", mkfsArgs)
	}
	if len(mkfsArgs) == 0 || mkfsArgs[len(mkfsArgs)-1] != "1" {
		t.Errorf("mkfs.ext4 block count = last arg of %v, want 1 (perm4K)", mkfsArgs)
	}
}

// VALIDATES: AC-1 wiring test — injectZeFS fails when debugfs write silently drops the file.
func TestInjectZeFSFailsWhenWriteSilentlyDropped(t *testing.T) {
	imgDir := t.TempDir()
	imgPath := filepath.Join(imgDir, "test.img")

	writeInjectTestImage(t, imgPath)
	dbPath := filepath.Join(imgDir, "database.zefs")
	if err := os.WriteFile(dbPath, []byte("unique-zefs-content"), 0o644); err != nil {
		t.Fatal(err)
	}

	e2fs := t.TempDir()
	for _, tool := range []string{"mkfs.ext4", "debugfs", "tune2fs", "e2fsck"} {
		if err := os.WriteFile(filepath.Join(e2fs, tool), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	useE2FSDir(t, e2fs)
	old := runExternalFn
	runExternalFn = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return nil, nil
	}
	defer func() { runExternalFn = old }()

	code := injectZeFS(t.Context(), imgPath, dbPath, "", runExternalFn)
	if code != exitError {
		t.Fatalf("injectZeFS should fail when debugfs write is silent-dropped, got %d want %d", code, exitError)
	}

	if _, err := os.Stat(imgPath); err != nil {
		t.Errorf("image file should still exist (caller removes it), got: %v", err)
	}
}

// VALIDATES: AC-5 — exact mkfs.ext4 argument vector is pinned.
func TestInjectZeFSMkfsArgsPinned(t *testing.T) {
	imgDir := t.TempDir()
	imgPath := filepath.Join(imgDir, "test.img")

	writeInjectTestImage(t, imgPath)
	dbContent := []byte("mkfs-test-db")
	dbPath := filepath.Join(imgDir, "database.zefs")
	if err := os.WriteFile(dbPath, dbContent, 0o644); err != nil {
		t.Fatal(err)
	}

	e2fs := t.TempDir()
	for _, tool := range []string{"mkfs.ext4", "debugfs", "tune2fs", "e2fsck"} {
		if err := os.WriteFile(filepath.Join(e2fs, tool), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	useE2FSDir(t, e2fs)

	var mkfsArgs []string
	old := runExternalFn
	runExternalFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if filepath.Base(name) == "mkfs.ext4" {
			mkfsArgs = append([]string{}, args...)
		}
		fakeLoopbackMount(filepath.Base(name), args, dbContent)
		if filepath.Base(name) == "debugfs" {
			for _, a := range args {
				if len(a) > 6 && a[:6] == "write " {
					permTmp := args[len(args)-1]
					f, _ := os.OpenFile(permTmp, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec,errcheck // test
					if f != nil {
						f.Write(dbContent) //nolint:errcheck // test
						f.Close()          //nolint:errcheck // test
					}
				}
			}
		}
		if filepath.Base(name) == "tune2fs" {
			writeValidPermSuperblock(t, args[len(args)-1], nil)
		}
		return nil, nil
	}
	defer func() { runExternalFn = old }()

	code := injectZeFS(t.Context(), imgPath, dbPath, "", runExternalFn)
	if code != exitOK {
		t.Fatalf("injectZeFS returned %d, want %d", code, exitOK)
	}

	// Partition LBA 8..15: permOff=4096, permBlocks=1
	wantArgs := append(permformat.FormatArgs("offset=4096"), imgPath, "1")
	if len(mkfsArgs) != len(wantArgs) {
		t.Fatalf("mkfs.ext4 args = %v, want %v", mkfsArgs, wantArgs)
	}
	for i := range wantArgs {
		if mkfsArgs[i] != wantArgs[i] {
			t.Errorf("mkfs.ext4 arg[%d] = %q, want %q", i, mkfsArgs[i], wantArgs[i])
		}
	}
}

// writeInjectTestImage writes a small image with a valid GPT whose only
// partition is sectors 8 to 15: offset 4096, size 4096, so the formatter is
// asked for one 4096-byte block. The entry array is four entries in sector 2,
// and the backup copy sits in sectors 18 and 19.
func writeInjectTestImage(t *testing.T, imgPath string) {
	t.Helper()
	layout := gptfixture.Layout{DiskSectors: 20, EntryCount: 4, FirstUsable: 3, Partitions: []gptfixture.Partition{
		{Type: gptfixture.TypeLinuxFilesystem, First: 8, Last: 15},
	}}
	if err := os.WriteFile(imgPath, layout.Image(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindLastPartitionRejectsCorruptGPT(t *testing.T) {
	imgDir := t.TempDir()
	imgPath := filepath.Join(imgDir, "bad.img")

	// A table that is valid in every other way, checksums included, whose
	// last partition ends at sector 2048, before it starts at sector 4096.
	layout := gptfixture.Layout{DiskSectors: 8192, EntryCount: 4, FirstUsable: 3, Partitions: []gptfixture.Partition{
		{Type: gptfixture.TypeLinuxFilesystem, First: 4096, Last: 2048},
	}}
	if err := os.WriteFile(imgPath, layout.Image(), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, err := findLastPartition(imgPath)
	if err == nil {
		t.Fatal("findLastPartition accepted a GPT with endLBA < startLBA; expected error")
	}
	if !strings.Contains(err.Error(), "ends at sector 2048, before it starts at sector 4096") {
		t.Fatalf("findLastPartition refused for another reason than the reversed entry: %v", err)
	}
}

func TestBuildOneRejectsInvalidName(t *testing.T) {
	oldBase := baseDir
	baseDir = t.TempDir()
	defer func() { baseDir = oldBase }()

	// A name with a space would inject an extra debugfs command via dbPath.
	if code := buildOne("bad name"); code != exitError {
		t.Errorf("buildOne(%q) = %d, want exitError (%d)", "bad name", code, exitError)
	}
}

// VALIDATES: a non-empty manifest path makes injectZeFS bake ze/build.json into
// the image alongside ze/database.zefs, so `ze version` can report build identity.
func TestInjectZeFSBakesManifest(t *testing.T) {
	imgDir := t.TempDir()
	imgPath := filepath.Join(imgDir, "test.img")

	writeInjectTestImage(t, imgPath)

	dbContent := []byte("bake-test-db")
	dbPath := filepath.Join(imgDir, "database.zefs")
	if err := os.WriteFile(dbPath, dbContent, 0o644); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(imgDir, ".build.json.baked")
	if err := os.WriteFile(manifestPath, []byte(`{"image":"ze-x.img"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	e2fs := t.TempDir()
	for _, tool := range []string{permformat.FormatTool, e2fsDebugfsTool, permformat.QuotaTool, permformat.CheckTool} {
		if err := os.WriteFile(filepath.Join(e2fs, tool), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	useE2FSDir(t, e2fs)

	hasSuffix := func(s, suf string) bool {
		return len(s) >= len(suf) && s[len(s)-len(suf):] == suf
	}

	var writes []string
	old := runExternalFn
	runExternalFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		base := filepath.Base(name)
		fakeLoopbackMount(base, args, dbContent)
		if base == e2fsDebugfsTool {
			for _, a := range args {
				if len(a) > 6 && a[:6] == "write " {
					writes = append(writes, a)
					permTmp := args[len(args)-1]
					f, _ := os.OpenFile(permTmp, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec,errcheck // test
					if f != nil {
						f.Write(dbContent) //nolint:errcheck // test
						f.Close()          //nolint:errcheck // test
					}
				}
			}
		}
		if base == permformat.QuotaTool {
			writeValidPermSuperblock(t, args[len(args)-1], nil)
		}
		return nil, nil
	}
	defer func() { runExternalFn = old }()

	if code := injectZeFS(t.Context(), imgPath, dbPath, manifestPath, runExternalFn); code != exitOK {
		t.Fatalf("injectZeFS returned %d, want %d", code, exitOK)
	}

	foundDB, foundManifest := false, false
	for _, w := range writes {
		if hasSuffix(w, "ze/database.zefs") {
			foundDB = true
		}
		if hasSuffix(w, "ze/build.json") {
			foundManifest = true
		}
	}
	if !foundDB {
		t.Errorf("expected a debugfs write of ze/database.zefs, got %v", writes)
	}
	if !foundManifest {
		t.Errorf("expected a debugfs write of ze/build.json, got %v", writes)
	}
}

// VALIDATES: an empty manifest path bakes only ze/database.zefs (no build.json).
func TestInjectZeFSNoManifest(t *testing.T) {
	imgDir := t.TempDir()
	imgPath := filepath.Join(imgDir, "test.img")

	writeInjectTestImage(t, imgPath)

	dbContent := []byte("no-manifest-db")
	dbPath := filepath.Join(imgDir, "database.zefs")
	if err := os.WriteFile(dbPath, dbContent, 0o644); err != nil {
		t.Fatal(err)
	}

	e2fs := t.TempDir()
	for _, tool := range []string{permformat.FormatTool, e2fsDebugfsTool, permformat.QuotaTool, permformat.CheckTool} {
		if err := os.WriteFile(filepath.Join(e2fs, tool), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	useE2FSDir(t, e2fs)

	hasSuffix := func(s, suf string) bool {
		return len(s) >= len(suf) && s[len(s)-len(suf):] == suf
	}

	sawManifest := false
	old := runExternalFn
	runExternalFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		base := filepath.Base(name)
		fakeLoopbackMount(base, args, dbContent)
		if base == e2fsDebugfsTool {
			for _, a := range args {
				if len(a) > 6 && a[:6] == "write " {
					if hasSuffix(a, "ze/build.json") {
						sawManifest = true
					}
					permTmp := args[len(args)-1]
					f, _ := os.OpenFile(permTmp, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec,errcheck // test
					if f != nil {
						f.Write(dbContent) //nolint:errcheck // test
						f.Close()          //nolint:errcheck // test
					}
				}
			}
		}
		if base == permformat.QuotaTool {
			writeValidPermSuperblock(t, args[len(args)-1], nil)
		}
		return nil, nil
	}
	defer func() { runExternalFn = old }()

	if code := injectZeFS(t.Context(), imgPath, dbPath, "", runExternalFn); code != exitOK {
		t.Fatalf("injectZeFS returned %d, want %d", code, exitOK)
	}
	if sawManifest {
		t.Error("injectZeFS wrote ze/build.json despite an empty manifest path")
	}
}

// writeApplianceWithArch creates a minimal appliance directory whose config
// names the given architecture. It is enough for LoadConfig, which is all the
// --all arch guard needs.
func writeApplianceWithArch(t *testing.T, dir, name, arch string) {
	t.Helper()
	if err := os.MkdirAll(AppliancePath(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig(name)
	cfg.Image.Arch = arch
	if err := saveConfig(ConfigPath(dir, name), &cfg); err != nil {
		t.Fatal(err)
	}
}

// TestBuildAllRefusesMixedArch verifies `ze appliance build --all` refuses a set
// of appliances that do not share one architecture, before any image is written.
//
// gok's build environment is memoized once per process
// (vendor/github.com/gokrazy/tools/packer/gotool.go Env/envOnce), and that
// memoized slice carries GOARCH into every target compile (same file, getPkg).
// buildAll loops in ONE process while runGokBuild sets GOARCH per appliance, so
// the second and later appliances would compile for the FIRST appliance's arch
// while packer.TargetArch() -- which reads the environment fresh -- lays the
// image out for their own. The result is an image whose GPT and binaries
// disagree, produced with exit code 0.
//
// VALIDATES: AC-12 -- the run is refused, naming both architectures.
// PREVENTS: silently shipping an appliance image whose userland cannot execute.
func TestBuildAllRefusesMixedArch(t *testing.T) {
	t.Run("mixed is refused", func(t *testing.T) {
		dir := t.TempDir()
		writeApplianceWithArch(t, dir, "edge-amd", archAMD64)
		writeApplianceWithArch(t, dir, "edge-arm", archARM64)

		_, err := uniformArch(dir, []string{"edge-amd", "edge-arm"})
		if err == nil {
			t.Fatal("uniformArch accepted a mixed-architecture set")
		}
		if !strings.Contains(err.Error(), archAMD64) || !strings.Contains(err.Error(), archARM64) {
			t.Errorf("error names neither architecture: %v", err)
		}
		if !strings.Contains(err.Error(), "edge-arm") {
			t.Errorf("error does not name the appliance that differs: %v", err)
		}
	})

	t.Run("uniform is accepted", func(t *testing.T) {
		dir := t.TempDir()
		writeApplianceWithArch(t, dir, "edge-01", archARM64)
		writeApplianceWithArch(t, dir, "edge-02", archARM64)

		got, err := uniformArch(dir, []string{"edge-01", "edge-02"})
		if err != nil {
			t.Fatalf("uniformArch rejected a uniform set: %v", err)
		}
		if got != archARM64 {
			t.Errorf("arch = %q, want %q", got, archARM64)
		}
	})

	// This subtest must DISCRIMINATE. Asserting only "gokBuildFn was not called"
	// is vacuous: buildOne fails on missing secrets long before it reaches gok, so
	// that assertion passes with the guard deleted. Assert the refusal itself --
	// the message on stderr, and that no per-appliance build was ever announced.
	t.Run("refused before any appliance is attempted", func(t *testing.T) {
		dir := t.TempDir()
		baseDir = dir
		writeApplianceWithArch(t, dir, "edge-amd", archAMD64)
		writeApplianceWithArch(t, dir, "edge-arm", archARM64)

		old := gokBuildFn
		gokBuildFn = func(args []string) error { return nil }
		defer func() { gokBuildFn = old }()

		stderr := captureStderr(t, func() {
			if code := buildAll(); code != exitError {
				t.Errorf("buildAll returned %d, want %d for a mixed-arch set", code, exitError)
			}
		})

		if !strings.Contains(stderr, "cannot mix architectures") {
			t.Errorf("buildAll did not refuse the mixed set; stderr was:\n%s", stderr)
		}
		// buildOne announces "building <name>..." for each appliance it attempts.
		// The guard runs first, so none may appear.
		if strings.Contains(stderr, "building ") {
			t.Errorf("an appliance build was attempted despite the refusal; stderr was:\n%s", stderr)
		}
	})
}

// captureStderr redirects os.Stderr for the duration of fn and returns what was
// written. Needed because buildAll reports through os.Stderr directly.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stderr.txt")
	f, err := os.Create(path) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stderr
	os.Stderr = f
	fn()
	os.Stderr = orig
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// VALIDATES: AC-1 of spec-appliance-perm-format.md — injectZeFS passes every
// property from permformat.FormatArgs (including metadata_csum and never
// ^metadata_csum or uninit_bg) and runs tune2fs with QuotaStepArgs after the
// debugfs writes.
func TestInjectFormatsPersistentPartition(t *testing.T) {
	imgDir := t.TempDir()
	imgPath := filepath.Join(imgDir, "test.img")
	writeInjectTestImage(t, imgPath)

	dbContent := []byte("format-test-db")
	dbPath := filepath.Join(imgDir, "database.zefs")
	if err := os.WriteFile(dbPath, dbContent, 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(imgDir, ".build.json.baked")
	if err := os.WriteFile(manifestPath, []byte(`{"image":"ze-test.img"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	e2fs := t.TempDir()
	for _, tool := range []string{permformat.FormatTool, e2fsDebugfsTool, permformat.QuotaTool, permformat.CheckTool} {
		if err := os.WriteFile(filepath.Join(e2fs, tool), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	useE2FSDir(t, e2fs)

	type call struct {
		tool string
		args []string
	}
	var calls []call
	execStub := func(_ context.Context, name string, args ...string) ([]byte, error) {
		base := filepath.Base(name)
		calls = append(calls, call{tool: base, args: append([]string(nil), args...)})
		fakeLoopbackMount(base, args, dbContent)
		if base == e2fsDebugfsTool {
			for _, a := range args {
				if strings.HasPrefix(a, "write ") {
					f, err := os.OpenFile(args[len(args)-1], os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // test fixture
					if err == nil {
						_, _ = f.Write(dbContent)
						_ = f.Close()
					}
				}
			}
		}
		if base == permformat.QuotaTool {
			writeValidPermSuperblock(t, args[len(args)-1], nil)
		}
		return nil, nil
	}

	if code := injectZeFS(t.Context(), imgPath, dbPath, manifestPath, execStub); code != exitOK {
		t.Fatalf("injectZeFS returned %d, want %d", code, exitOK)
	}

	wantMkfs := append(permformat.FormatArgs("offset=4096"), imgPath, "1")
	mkfsIdx, lastDebugfsIdx, tuneIdx, fsckIdx := -1, -1, -1, -1
	var mkfsArgs, tuneArgs []string
	for i, c := range calls {
		switch c.tool {
		case permformat.FormatTool:
			mkfsIdx, mkfsArgs = i, c.args
		case e2fsDebugfsTool:
			lastDebugfsIdx = i
		case permformat.QuotaTool:
			tuneIdx, tuneArgs = i, c.args
		case permformat.CheckTool:
			fsckIdx = i
		}
	}
	if mkfsIdx < 0 {
		t.Fatalf("mkfs.ext4 was not called: %v", calls)
	}
	if !slices.Equal(mkfsArgs, wantMkfs) {
		t.Errorf("mkfs.ext4 args = %v, want %v", mkfsArgs, wantMkfs)
	}
	joinedMkfs := strings.Join(mkfsArgs, " ")
	if !strings.Contains(joinedMkfs, "metadata_csum") {
		t.Errorf("mkfs.ext4 args missing metadata_csum: %v", mkfsArgs)
	}
	if strings.Contains(joinedMkfs, "^metadata_csum") {
		t.Errorf("mkfs.ext4 args must never contain ^metadata_csum: %v", mkfsArgs)
	}
	if strings.Contains(joinedMkfs, "uninit_bg") {
		t.Errorf("mkfs.ext4 args must never contain uninit_bg: %v", mkfsArgs)
	}
	for _, feat := range permformat.Features() {
		if !strings.Contains(joinedMkfs, feat) {
			t.Errorf("mkfs.ext4 args missing feature %q: %v", feat, mkfsArgs)
		}
	}
	if tuneIdx < 0 {
		t.Fatalf("tune2fs was not called: %v", calls)
	}
	if tuneIdx <= lastDebugfsIdx {
		t.Errorf("tune2fs (index %d) ran before last debugfs call (index %d)", tuneIdx, lastDebugfsIdx)
	}
	wantQuotaPrefix := permformat.QuotaStepArgs()
	if len(tuneArgs) != len(wantQuotaPrefix)+1 || !slices.Equal(tuneArgs[:len(wantQuotaPrefix)], wantQuotaPrefix) {
		t.Errorf("tune2fs args = %v, want prefix %v followed by perm image path", tuneArgs, wantQuotaPrefix)
	}
	if fsckIdx <= tuneIdx {
		t.Errorf("e2fsck (index %d) must run after tune2fs (index %d)", fsckIdx, tuneIdx)
	}
}

// VALIDATES: A-7 of spec-appliance-perm-format.md — with real host e2fsprogs
// tools, injectZeFS formats a 256 MiB persistent partition, writes the seed and
// manifest, runs tune2fs quota step, passes verifySuperblockProperties, and
// passes strict e2fsck -fn.
func TestInjectedImagePassesStructuralCheck(t *testing.T) {
	mkfs := ResolveE2FSTool(permformat.FormatTool)
	debugfs := ResolveE2FSTool(e2fsDebugfsTool)
	tune2fs := ResolveE2FSTool(permformat.QuotaTool)
	e2fsck := ResolveE2FSTool(permformat.CheckTool)
	for _, tool := range []struct{ name, path string }{
		{permformat.FormatTool, mkfs},
		{e2fsDebugfsTool, debugfs},
		{permformat.QuotaTool, tune2fs},
		{permformat.CheckTool, e2fsck},
	} {
		if tool.path == "" {
			t.Fatalf("host missing %s; %s", tool.name, e2fsInstallFix)
		}
	}

	oldMkfs, oldDebugfs, oldTune2fs, oldE2fsck := e2fsMkfs, e2fsDebugfs, e2fsTune2fs, e2fsE2fsck
	e2fsMkfs, e2fsDebugfs, e2fsTune2fs, e2fsE2fsck = mkfs, debugfs, tune2fs, e2fsck
	t.Cleanup(func() { e2fsMkfs, e2fsDebugfs, e2fsTune2fs, e2fsE2fsck = oldMkfs, oldDebugfs, oldTune2fs, oldE2fsck })

	dir := t.TempDir()
	imgPath := filepath.Join(dir, "appliance.img")
	const permBytes = 256 * 1024 * 1024
	layout := gptfixture.Appliance(permBytes / gptfixture.SectorBytes)
	f, err := os.Create(imgPath) //nolint:gosec // test fixture
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(int64(layout.DiskSectors * gptfixture.SectorBytes)); err != nil { //nolint:gosec // 256 MiB test image
		_ = f.Close()
		t.Fatal(err)
	}
	if err := layout.Write(f); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	dbContent := []byte("ze-perm-format-real-e2fsprogs-seed-payload")
	dbPath := filepath.Join(dir, "database.zefs")
	if err := os.WriteFile(dbPath, dbContent, 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, ".build.json.baked")
	if err := os.WriteFile(manifestPath, []byte(`{"appliance":"test","image":"appliance.img"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if code := injectZeFS(t.Context(), imgPath, dbPath, manifestPath, runExternal); code != exitOK {
		t.Fatalf("injectZeFS with real host e2fsprogs returned %d, want %d", code, exitOK)
	}

	permOff, permSize, err := findLastPartition(imgPath)
	if err != nil {
		t.Fatalf("findLastPartition: %v", err)
	}
	permData, err := extractPartition(imgPath, permOff, permSize)
	if err != nil {
		t.Fatalf("extractPartition: %v", err)
	}
	if !bytes.Contains(permData, dbContent) {
		t.Fatal("seed database bytes not found in injected persistent partition")
	}
	permCheck := filepath.Join(dir, "perm-check.img")
	if err := os.WriteFile(permCheck, permData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifySuperblockProperties(permCheck); err != nil {
		t.Fatalf("verifySuperblockProperties failed: %v", err)
	}
	if _, err := runExternal(t.Context(), e2fsck, "-f", "-n", permCheck); err != nil {
		t.Fatalf("strict e2fsck -fn failed: %v", err)
	}
}
