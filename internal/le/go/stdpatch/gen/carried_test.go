// VALIDATES: a GOROOT that already carries every patch is answered itself, and
// any other GOROOT takes the build.
// PREVENTS: a le start in a QEMU guest walking the whole Go source to rebuild
// the patched tree it already runs, and a partly patched GOROOT read as whole.

package gen

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// unpatchedGOROOT writes a GOROOT holding, for each hunk of patches, the text
// the hunk expects, and answers it. Each text sits far from the line its hunk
// names, as in a Go release that moved it. No toolchain is read: `git apply`,
// which refuses text that is not what the hunk expects, judges the fixture.
func unpatchedGOROOT(t *testing.T, patches []Patch) string {
	t.Helper()
	files := make(map[string][]byte)
	for _, patch := range patches {
		hunks, judged := patchHunks(patch.Body)
		if !judged {
			t.Fatalf("%s holds something its hunks do not show, so no GOROOT can be recognized as carrying it", patch.Path)
		}
		for _, change := range hunks {
			if len(change.before) == 0 {
				continue
			}
			files[change.path] = append(files[change.path], "// filler\n// filler\n"...)
			files[change.path] = append(files[change.path], change.before...)
			files[change.path] = append(files[change.path], "// filler\n"...)
		}
	}
	goroot := filepath.Join(t.TempDir(), "go")
	for path, body := range files {
		target := filepath.Join(goroot, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return goroot
}

// stampedToolchain answers goroot as a toolchain of the release the patches
// were reviewed against, so the stamp check passes.
func stampedToolchain(t *testing.T, goroot string, patches []Patch) Toolchain {
	t.Helper()
	version, err := Stamp(patches[0])
	if err != nil {
		t.Fatal(err)
	}
	return Toolchain{GOROOT: goroot, Version: version}
}

// patchWithGit applies patches to goroot with the build's own `git apply`.
func patchWithGit(t *testing.T, goroot string, patches []Patch) {
	t.Helper()
	toolchain := stampedToolchain(t, goroot, patches)
	for _, patch := range patches {
		if err := apply(filepath.Dir(goroot), goroot, patch, toolchain); err != nil {
			t.Fatal(err)
		}
	}
}

// rewrite replaces the one occurrence of old in a file of goroot.
func rewrite(t *testing.T, goroot, path, old, replacement string) {
	t.Helper()
	target := filepath.Join(goroot, filepath.FromSlash(path))
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(body), old); count != 1 {
		t.Fatalf("%s holds %q %d times, want once", path, old, count)
	}
	if err := os.WriteFile(target, []byte(strings.Replace(string(body), old, replacement, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestAGOROOTCarryingEveryPatchAnswersItself proves that the shipped patches,
// applied by git, are recognized, and that nothing is staged: the cache
// directory does not exist, so a build that staged anything would fail.
func TestAGOROOTCarryingEveryPatchAnswersItself(t *testing.T) {
	patches := shippedPatches(t)
	goroot := unpatchedGOROOT(t, patches)
	patchWithGit(t, goroot, patches)

	cache := filepath.Join(t.TempDir(), "absent")
	tree, err := builder{cache: cache, toolchain: stampedToolchain(t, goroot, patches), patches: patches, layout: layoutVersion}.build()
	if err != nil {
		t.Fatal(err)
	}
	if tree != goroot {
		t.Errorf("build answered %s, want the patched GOROOT %s itself", tree, goroot)
	}
	if _, err := os.Lstat(cache); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the build touched the cache directory %s (lstat: %v)", cache, err)
	}
}

// TestAGOROOTNotCarryingEveryPatchIsStaged proves that anything less than
// every patch takes the build. The build's own refusal is the evidence: `git
// apply` refusing in the staged tree, or, over an unpatched GOROOT, the
// `go list` that follows a clean apply and finds no go in the fixture.
func TestAGOROOTNotCarryingEveryPatchIsStaged(t *testing.T) {
	const (
		tlsFile     = "src/crypto/tls/handshake_server.go"
		markerFile  = "src/crypto/tls/zz_ze_server_session_id.go"
		runtimeFile = "src/runtime/traceback.go"
	)
	patches := shippedPatches(t)
	gitRefused := "does not apply to the"
	for _, test := range []struct {
		name string
		want string
		// change turns the GOROOT, unpatched, into the one under test.
		change func(t *testing.T, goroot string)
	}{
		{"unpatched", "`go list std cmd` under", func(*testing.T, string) {}},
		{"the first patch only", gitRefused, func(t *testing.T, goroot string) {
			patchWithGit(t, goroot, patches[:1])
		}},
		{"the added file only", gitRefused, func(t *testing.T, goroot string) {
			patched := unpatchedGOROOT(t, patches)
			patchWithGit(t, patched, patches)
			body, err := os.ReadFile(filepath.Join(patched, filepath.FromSlash(markerFile)))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(goroot, filepath.FromSlash(markerFile)), body, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"one changed line of the first patch", gitRefused, func(t *testing.T, goroot string) {
			patchWithGit(t, goroot, patches)
			rewrite(t, goroot, tlsFile, "make([]byte, 32)", "make([]byte, 16)")
		}},
		{"one changed line of the last patch", gitRefused, func(t *testing.T, goroot string) {
			patchWithGit(t, goroot, patches)
			rewrite(t, goroot, runtimeFile, "if hi <= lo {", "if hi < lo {")
		}},
		{"one changed line of the added file", gitRefused, func(t *testing.T, goroot string) {
			patchWithGit(t, goroot, patches)
			rewrite(t, goroot, markerFile, "ZeServerChoosesSessionID = true", "ZeServerChoosesSessionID = false")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			goroot := unpatchedGOROOT(t, patches)
			test.change(t, goroot)
			cache := t.TempDir()
			tree, err := builder{cache: cache, toolchain: stampedToolchain(t, goroot, patches), patches: patches, layout: layoutVersion}.build()
			if err == nil {
				t.Fatalf("build answered %s without staging a tree", tree)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("the build stopped with %q, want its error to hold %q", err, test.want)
			}
			if names := cacheEntries(t, cache); len(names) != 0 {
				t.Errorf("a refused build left %v in the cache", names)
			}
		})
	}
}

// TestAnUnreadableAddedFileIsAnError proves that a file the check cannot read
// is refused by name, never answered as patched or as unpatched. A directory
// in the file's place fails the read for every user, root included.
func TestAnUnreadableAddedFileIsAnError(t *testing.T) {
	patches := shippedPatches(t)
	goroot := unpatchedGOROOT(t, patches)
	patchWithGit(t, goroot, patches)
	added := AddedFiles(patches[0])
	if len(added) == 0 {
		t.Fatalf("%s adds no file", patches[0].Path)
	}
	marker := filepath.Join(goroot, filepath.FromSlash(added[0]))
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(marker, 0o750); err != nil {
		t.Fatal(err)
	}

	tree, err := builder{cache: t.TempDir(), toolchain: stampedToolchain(t, goroot, patches), patches: patches, layout: layoutVersion}.build()
	if err == nil {
		t.Fatalf("build answered %s over a file it could not read", tree)
	}
	for _, want := range []string{added[0], "cannot be read", repairCommand} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q:\n%v", want, err)
		}
	}
}

// TestActivateSelectsAGOROOTCarryingEveryPatch proves the route le takes at
// its start in the QEMU nightly's guest: the inherited GOROOT and the first go
// on PATH are one patched copy, and the activation selects that copy and
// writes no tree. The go is a script that answers `go env` with the copy.
func TestActivateSelectsAGOROOTCarryingEveryPatch(t *testing.T) {
	patches := shippedPatches(t)
	goroot := unpatchedGOROOT(t, patches)
	patchWithGit(t, goroot, patches)
	version := stampedToolchain(t, goroot, patches).Version

	bin := filepath.Join(goroot, "bin")
	if err := os.Mkdir(bin, 0o750); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf '%s\\n' '" + goroot + "' '" + version + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0o700); err != nil { //nolint:gosec // the fake go must be executable
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module fixture\n\ngo "+strings.TrimPrefix(version, "go")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(PatchDir)), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, patch := range patches {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(patch.Path)), patch.Body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	searchPath := bin + string(filepath.ListSeparator) + os.Getenv("PATH")
	t.Setenv("GOROOT", goroot)
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("PATH", searchPath)

	tree, err := activate(root)
	if err != nil {
		t.Fatal(err)
	}
	if tree != goroot {
		t.Errorf("the activation answered %s, want the patched GOROOT %s", tree, goroot)
	}
	if got := os.Getenv("GOROOT"); got != goroot {
		t.Errorf("GOROOT = %s, want %s", got, goroot)
	}
	if got := os.Getenv("PATH"); got != searchPath {
		t.Errorf("PATH = %s, want it unchanged, with %s first", got, bin)
	}
	cache, err := CacheDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if names := cacheEntries(t, cache); len(names) != 0 {
		t.Errorf("the activation left %v in the cache", names)
	}
}

// TestHunkAppliedTo proves the shapes in which finding the patched text would
// not show the hunk applied.
func TestHunkAppliedTo(t *testing.T) {
	for _, test := range []struct {
		name                string
		before, after, body string
		want                bool
	}{
		{"applied", "a\nb\n", "a\nnew\nb\n", "x\na\nnew\nb\n", true},
		{"applied at the end of the file", "a\nb\n", "a\nb\nnew\n", "a\nb\nnew\n", true},
		{"not applied", "a\nb\n", "a\nnew\nb\n", "x\na\nb\n", false},
		{"a twin elsewhere", "a\nb\n", "a\nnew\nb\n", "a\nnew\nb\nx\na\nb\n", false},
		{"found inside a longer line", "a\nb\n", "a\nnew\nb\n", "xa\nnew\nb\n", false},
		{"a removal an unpatched file already shows", "a\na\na\n", "a\na\n", "a\na\na\n", false},
		{"a created file", "", "new\n", "new\n", true},
		{"a created file with a line more", "", "new\n", "new\nx\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			change := hunk{path: "f", before: []byte(test.before), after: []byte(test.after)}
			if got := change.appliedTo([]byte(test.body)); got != test.want {
				t.Errorf("appliedTo(%q) = %v, want %v", test.body, got, test.want)
			}
		})
	}
}

// TestPatchHunksReadsEachHunk proves the reading of a patch: the leading text
// is skipped, a context line that lost its space is an empty line, and a
// removed line that looks like a file header stays inside its hunk.
func TestPatchHunksReadsEachHunk(t *testing.T) {
	body := "Leading text.\n\ndiff --git a/f b/f\nindex 1..2 100644\n--- a/f\n+++ b/f\n" +
		"@@ -1,3 +1,2 @@ func f() {\n a\n\n--- a/g\n@@ -9 +8 @@\n-old\n+new\n"
	hunks, judged := patchHunks([]byte(body))
	if !judged {
		t.Fatal("a plain diff was not judged")
	}
	want := []hunk{
		{path: "f", before: []byte("a\n\n-- a/g\n"), after: []byte("a\n\n")},
		{path: "f", before: []byte("old\n"), after: []byte("new\n")},
	}
	if len(hunks) != len(want) {
		t.Fatalf("patchHunks answered %d hunks, want %d", len(hunks), len(want))
	}
	for i, got := range hunks {
		if got.path != want[i].path {
			t.Errorf("hunk %d is of %q, want %q", i, got.path, want[i].path)
		}
		if !bytes.Equal(got.before, want[i].before) {
			t.Errorf("hunk %d expects %q, want %q", i, got.before, want[i].before)
		}
		if !bytes.Equal(got.after, want[i].after) {
			t.Errorf("hunk %d produces %q, want %q", i, got.after, want[i].after)
		}
	}
}

// TestPatchHunksDoesNotJudgeWhatHunksDoNotShow proves that a patch whose
// effect is more than its hunks is never judged, so the build puts it to git.
func TestPatchHunksDoesNotJudgeWhatHunksDoNotShow(t *testing.T) {
	const (
		header = "diff --git a/f b/f\n"
		change = "--- a/f\n+++ b/f\n@@ -1 +1 @@\n-old\n+new\n"
	)
	if _, judged := patchHunks([]byte(header + change)); !judged {
		t.Fatal("the plain change every case below adds to was not judged")
	}
	for name, body := range map[string]string{
		"no diff":              "Leading text only.\n",
		"a changed mode":       header + "old mode 100644\nnew mode 100755\n" + change,
		"an executable file":   header + "new file mode 100755\n" + change,
		"a rename":             "diff --git a/e b/f\nrename from e\nrename to f\n" + change,
		"a deletion":           header + "deleted file mode 100644\n--- a/f\n+++ /dev/null\n@@ -1 +0,0 @@\n-old\n",
		"an empty new file":    header + change + "diff --git a/g b/g\nnew file mode 100644\nindex 0..1\n",
		"no newline at end":    header + change + "\\ No newline at end of file\n",
		"a truncated hunk":     header + "--- a/f\n+++ b/f\n@@ -1,3 +1,3 @@\n-old\n+new\n",
		"counts that disagree": header + "--- a/f\n+++ b/f\n@@ -1 +1,2 @@\n a\n b\n",
		"unreadable counts":    header + "--- a/f\n+++ b/f\n@@ -1,x +1 @@\n-old\n+new\n",
	} {
		t.Run(name, func(t *testing.T) {
			if hunks, judged := patchHunks([]byte(body)); judged {
				t.Errorf("the patch was judged by %d hunks that do not show all it does", len(hunks))
			}
		})
	}
}

// TestApplySaysWhenGitIsMissing proves that a git that never ran is reported
// as that, and not as a patch the toolchain refuses.
func TestApplySaysWhenGitIsMissing(t *testing.T) {
	patches := shippedPatches(t)
	goroot := unpatchedGOROOT(t, patches)
	t.Setenv("PATH", t.TempDir())
	err := apply(filepath.Dir(goroot), goroot, patches[0], stampedToolchain(t, goroot, patches))
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("apply without git answered %v, want exec.ErrNotFound", err)
	}
	if !strings.Contains(err.Error(), "install git") {
		t.Errorf("the error does not say to install git: %v", err)
	}
	if strings.Contains(err.Error(), "does not apply") {
		t.Errorf("the error blames the patch for a missing git: %v", err)
	}
}
