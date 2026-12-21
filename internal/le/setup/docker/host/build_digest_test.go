package dockerhost

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestSourceDigestCoversEveryPathThatShapesTheImage builds a fake repository
// holding one source file and one test file under each path that shapes the
// image, then changes each file in turn and compares the digest.
//
// VALIDATES: review R1-3: a change to the guest program, the instance, this
// package (extra files, modes, static recipe), the instance preparation or
// the gok run gives a new image key; a test file or testdata does not.
// PREVENTS: `./le setup docker host start` reusing a cached image built
// from code that has since changed.
func TestSourceDigestCoversEveryPathThatShapesTheImage(t *testing.T) {
	shaping := []string{
		"cmd/ze-docker-host",
		"internal/appliance/dockerhost",
		"deploy/appliance/docker-host",
		"internal/le/setup/docker/host",
		"internal/appliance/instance",
		"internal/le/build/gokrazy",
		"internal/appliance/permformat",
	}
	repo := t.TempDir()
	write := func(relative, content string) {
		t.Helper()
		path := filepath.Join(repo, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range shaping {
		write(dir+"/source.go", "package x\n")
		write(dir+"/source_test.go", "package x\n")
		write(dir+"/testdata/fixture", "fixture\n")
	}
	write("cmd/ze-serial-shell/_gokrazy/extrafiles_arm64.tar", "busybox\n")

	base, err := sourceDigest(repo, "arm64", 8)
	if err != nil {
		t.Fatalf("sourceDigest: %v", err)
	}
	for _, dir := range shaping {
		write(dir+"/source.go", "package x // changed\n")
		changed, err := sourceDigest(repo, "arm64", 8)
		if err != nil {
			t.Fatalf("sourceDigest after changing %s: %v", dir, err)
		}
		if changed == base {
			t.Errorf("changing %s/source.go kept the digest", dir)
		}
		write(dir+"/source.go", "package x\n")

		write(dir+"/source_test.go", "package x // changed\n")
		write(dir+"/testdata/fixture", "changed\n")
		unchanged, err := sourceDigest(repo, "arm64", 8)
		if err != nil {
			t.Fatalf("sourceDigest after changing %s tests: %v", dir, err)
		}
		if unchanged != base {
			t.Errorf("changing %s's test file or testdata changed the digest", dir)
		}
		write(dir+"/source_test.go", "package x\n")
		write(dir+"/testdata/fixture", "fixture\n")
	}
}

// TestSourceDigestIgnoresDerivedZeBuildDirGoSum verifies that sourceDigest
// ignores the gitignored ze-module go.sum regenerated during a gok build while
// continuing to hash tracked builddir go.sum files.
//
// VALIDATES: adding or modifying
// deploy/appliance/docker-host/builddir/github.com/ze-software/ze/go.sum keeps the
// source digest identical, while modifying a tracked builddir go.sum such as
// deploy/appliance/docker-host/builddir/github.com/gokrazy/gokrazy/go.sum changes it.
// PREVENTS: a clean checkout or detached worktree missing the cached
// docker-host.img because gok has not generated the derived ze go.sum there,
// or a tracked builddir go.sum change silently reusing a stale image.
func TestSourceDigestIgnoresDerivedZeBuildDirGoSum(t *testing.T) {
	const (
		arch         = "arm64"
		zeGoSum      = "deploy/appliance/docker-host/builddir/github.com/ze-software/ze/go.sum"
		trackedGoSum = "deploy/appliance/docker-host/builddir/github.com/gokrazy/gokrazy/go.sum"
	)

	repo := t.TempDir()
	write := func(relative, content string) {
		t.Helper()
		path := filepath.Join(repo, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range digestRoots {
		write(dir+"/source.go", "package x\n")
	}
	write("cmd/ze-serial-shell/_gokrazy/extrafiles_arm64.tar", "busybox\n")
	write(trackedGoSum, "github.com/gokrazy/gokrazy v0.0.0 h1:initial=\n")

	base, err := sourceDigest(repo, arch, 8)
	if err != nil {
		t.Fatalf("sourceDigest baseline: %v", err)
	}

	write(zeGoSum, "github.com/ze-software/ze v0.0.0 h1:generated=\n")
	afterAdd, err := sourceDigest(repo, arch, 8)
	if err != nil {
		t.Fatalf("sourceDigest after adding derived ze go.sum: %v", err)
	}
	if afterAdd != base {
		t.Errorf("adding %s changed the digest: got %s, want %s", zeGoSum, afterAdd, base)
	}

	write(zeGoSum, "github.com/ze-software/ze v0.0.0 h1:modified=\n")
	afterModify, err := sourceDigest(repo, arch, 8)
	if err != nil {
		t.Fatalf("sourceDigest after modifying derived ze go.sum: %v", err)
	}
	if afterModify != base {
		t.Errorf("modifying %s changed the digest: got %s, want %s", zeGoSum, afterModify, base)
	}

	write(trackedGoSum, "github.com/gokrazy/gokrazy v0.0.0 h1:updated=\n")
	afterTracked, err := sourceDigest(repo, arch, 8)
	if err != nil {
		t.Fatalf("sourceDigest after modifying tracked go.sum: %v", err)
	}
	if afterTracked == base {
		t.Errorf("modifying tracked %s kept the digest %s", trackedGoSum, base)
	}
}

// TestImageKeyCoversThePermFormat verifies that internal/appliance/permformat
// is in digestRoots and that changing a file inside it moves the image key.
//
// VALIDATES: spec R-10: changing the shared persistent-partition format
// definition produces a new docker-host image key.
// PREVENTS: a cached lab image built under an earlier persistent format from
// being reused after permformat changes.
func TestImageKeyCoversThePermFormat(t *testing.T) {
	const permFormatDir = "internal/appliance/permformat"
	if !slices.Contains(digestRoots, permFormatDir) {
		t.Fatalf("digestRoots %v does not contain %s", digestRoots, permFormatDir)
	}

	repo := t.TempDir()
	write := func(relative, content string) {
		t.Helper()
		path := filepath.Join(repo, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range digestRoots {
		write(dir+"/source.go", "package x\n")
	}
	write("cmd/ze-serial-shell/_gokrazy/extrafiles_arm64.tar", "busybox\n")

	pins := &Pins{downloads: []Pin{{Name: dockerCLI, Arch: "arm64"}}}
	baseDigest, err := sourceDigest(repo, "arm64", 8)
	if err != nil {
		t.Fatalf("sourceDigest baseline: %v", err)
	}
	baseKey, err := ImageKey(pins, KeyInputs{Arch: "arm64", KernelKey: "kernel-sha", SourceDigest: baseDigest})
	if err != nil {
		t.Fatalf("ImageKey baseline: %v", err)
	}

	write(permFormatDir+"/permformat.go", "package permformat // changed\n")
	afterDigest, err := sourceDigest(repo, "arm64", 8)
	if err != nil {
		t.Fatalf("sourceDigest after permformat edit: %v", err)
	}
	afterKey, err := ImageKey(pins, KeyInputs{Arch: "arm64", KernelKey: "kernel-sha", SourceDigest: afterDigest})
	if err != nil {
		t.Fatalf("ImageKey after permformat edit: %v", err)
	}
	if afterKey == baseKey {
		t.Errorf("changing %s/permformat.go kept image key %s", permFormatDir, baseKey)
	}
}
