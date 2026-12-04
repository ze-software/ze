// VALIDATES: the release extractor confines every write of a git archive to
// its destination on disk, refuses an archive whose symlinks lead outside it,
// and still extracts what a git tree holds: directories, regular files with
// their mode, in-tree symlinks (dangling ones included) and the pax header.
// PREVENTS: a crafted tar escaping the destination through a symlink an
// earlier entry wrote, which a lexical path check cannot see.
package buildrelease

import (
	"archive/tar"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	testExtractDest   = "dest"
	testEscapeMessage = "path escapes from parent"
	testLinkMessage   = "does not resolve inside the extracted tree"
)

// testTarEntry is one entry written by testTarStream.
type testTarEntry struct {
	name     string
	typeflag byte
	mode     int64
	linkname string
	body     string
}

// testTarStream writes entries as an in-memory tar stream.
func testTarStream(t *testing.T, entries []testTarEntry) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, entry := range entries {
		hdr := &tar.Header{
			Name:     entry.name,
			Typeflag: entry.typeflag,
			Mode:     entry.mode,
			Linkname: entry.linkname,
			Size:     int64(len(entry.body)),
		}
		if entry.typeflag == tar.TypeXGlobalHeader {
			hdr.PAXRecords = map[string]string{"comment": "0123456789abcdef"}
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write tar header %q: %v", entry.name, err)
		}
		if _, err := tw.Write([]byte(entry.body)); err != nil {
			t.Fatalf("write tar body %q: %v", entry.name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar writer: %v", err)
	}
	return &buf
}

// testExtractDir answers a fresh destination directory nested in its own
// parent, so a test can prove nothing was written beside it.
func testExtractDir(t *testing.T) (parent, dest string) {
	t.Helper()
	parent = t.TempDir()
	dest = filepath.Join(parent, testExtractDest)
	if err := os.Mkdir(dest, 0o750); err != nil {
		t.Fatal(err)
	}
	return parent, dest
}

// assertParentHoldsOnlyDest fails when extraction wrote anything beside dest.
func assertParentHoldsOnlyDest(t *testing.T, parent string) {
	t.Helper()
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{testExtractDest}) {
		t.Errorf("extraction wrote outside the destination: parent holds %v", names)
	}
}

// VALIDATES: the symlink chain that defeats a lexical check is refused.
// x/link -> .. resolves lexically to the destination itself, x/link/l2 -> ..
// lands on disk at dest/l2 and points at the parent, and l2/f would then be
// written into the parent.
// PREVENTS: a regular file written one level above the destination.
func TestExtractTarStreamRefusesSymlinkChainEscape(t *testing.T) {
	parent, dest := testExtractDir(t)
	stream := testTarStream(t, []testTarEntry{
		{name: "x/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "x/link", typeflag: tar.TypeSymlink, linkname: ".."},
		{name: "x/link/l2", typeflag: tar.TypeSymlink, linkname: ".."},
		{name: "l2/f", typeflag: tar.TypeReg, mode: 0o644, body: "escaped"},
	})

	err := extractTarStream(stream, dest)
	if err == nil {
		t.Fatal("extractTarStream accepted an archive that writes through a symlink chain out of the destination")
	}
	for _, want := range []string{"git archive entry l2/f", testEscapeMessage} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to contain %q", err, want)
		}
	}
	if _, statErr := os.Lstat(filepath.Join(parent, "f")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("file f exists beside the destination (lstat error %v)", statErr)
	}
	assertParentHoldsOnlyDest(t, parent)
}

// VALIDATES: every other shape of escape is refused, by the Root for an entry
// path and by the final symlink resolution for a link target.
// PREVENTS: an archive leaving an entry, or a link a later reader follows,
// outside the destination.
func TestExtractTarStreamRefusesEscapes(t *testing.T) {
	tests := []struct {
		name    string
		entries []testTarEntry
		want    []string
	}{
		{
			name: "symlink chain left pointing out",
			entries: []testTarEntry{
				{name: "x/link", typeflag: tar.TypeSymlink, linkname: ".."},
				{name: "x/link/l2", typeflag: tar.TypeSymlink, linkname: ".."},
			},
			want: []string{testLinkMessage, "x/link/l2"},
		},
		{
			name: "dotdot after a link to the destination",
			entries: []testTarEntry{
				{name: "a", typeflag: tar.TypeSymlink, linkname: "."},
				{name: "q", typeflag: tar.TypeSymlink, linkname: "a/.."},
			},
			want: []string{testLinkMessage, `"a/.."`},
		},
		{
			name: "link target retargeted by a later entry",
			entries: []testTarEntry{
				{name: "q", typeflag: tar.TypeSymlink, linkname: "a/.."},
				{name: "a", typeflag: tar.TypeSymlink, linkname: "."},
			},
			want: []string{testLinkMessage, `"a/.."`},
		},
		{
			name: "absolute symlink target",
			entries: []testTarEntry{
				{name: "etc", typeflag: tar.TypeSymlink, linkname: "/etc"},
			},
			want: []string{testLinkMessage, `"/etc"`},
		},
		{
			name: "relative symlink target above the destination",
			entries: []testTarEntry{
				{name: "sub/up", typeflag: tar.TypeSymlink, linkname: "../../x"},
			},
			want: []string{testLinkMessage, `"../../x"`},
		},
		{
			name: "absolute entry path",
			entries: []testTarEntry{
				{name: "/abs/f", typeflag: tar.TypeReg, mode: 0o644, body: "x"},
			},
			want: []string{"git archive entry /abs/f", testEscapeMessage},
		},
		{
			name: "dotdot entry path",
			entries: []testTarEntry{
				{name: "../f", typeflag: tar.TypeReg, mode: 0o644, body: "x"},
			},
			want: []string{"git archive entry ../f", testEscapeMessage},
		},
		{
			name: "unsupported entry type",
			entries: []testTarEntry{
				{name: "pipe", typeflag: tar.TypeFifo, mode: 0o644},
			},
			want: []string{"git archive entry pipe", "is neither a directory, a regular file nor a symlink"},
		},
		{
			// The Root stops at the missing name before the climb, so the
			// target's shape is what refuses it.
			name: "dangling target climbing after a name",
			entries: []testTarEntry{
				{name: "l", typeflag: tar.TypeSymlink, linkname: "missing/../../x"},
			},
			want: []string{"l -> missing/../../x", "climbs with .. after a name"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parent, dest := testExtractDir(t)
			err := extractTarStream(testTarStream(t, tc.entries), dest)
			if err == nil {
				t.Fatal("extractTarStream accepted the archive")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to contain %q", err, want)
				}
			}
			assertParentHoldsOnlyDest(t, parent)
		})
	}
}

// VALIDATES: a well-formed archive extracts as before: directories, regular
// files with their mode, in-tree symlinks including one written before its
// target, one to the destination itself and a dangling one, with the pax
// global header skipped.
// PREVENTS: the confinement refusing the shapes the real release tree holds.
func TestExtractTarStreamExtractsGitTree(t *testing.T) {
	parent, dest := testExtractDir(t)
	stream := testTarStream(t, []testTarEntry{
		{name: "pax_global_header", typeflag: tar.TypeXGlobalHeader},
		{name: "pkg/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "pkg/bin/tool", typeflag: tar.TypeSymlink, linkname: "../run.sh"},
		{name: "pkg/run.sh", typeflag: tar.TypeReg, mode: 0o755, body: "#!/bin/sh\n"},
		{name: "pkg/data.txt", typeflag: tar.TypeReg, mode: 0o644, body: "data\n"},
		{name: "pkg/up", typeflag: tar.TypeSymlink, linkname: ".."},
		{name: "js/x.wasm", typeflag: tar.TypeSymlink, linkname: "../vendor/build/x.wasm"},
	})

	if err := extractTarStream(stream, dest); err != nil {
		t.Fatalf("extractTarStream: %v", err)
	}
	assertParentHoldsOnlyDest(t, parent)

	run, err := os.Stat(filepath.Join(dest, filepath.FromSlash("pkg/run.sh")))
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode().Perm()&0o100 == 0 {
		t.Errorf("pkg/run.sh mode = %v, want the owner execute bit the archive records", run.Mode().Perm())
	}
	data, err := os.Stat(filepath.Join(dest, filepath.FromSlash("pkg/data.txt")))
	if err != nil {
		t.Fatal(err)
	}
	if data.Mode().Perm()&0o111 != 0 {
		t.Errorf("pkg/data.txt mode = %v, want no execute bit", data.Mode().Perm())
	}

	tool, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash("pkg/bin/tool")))
	if err != nil {
		t.Fatalf("read pkg/bin/tool through its symlink: %v", err)
	}
	if string(tool) != "#!/bin/sh\n" {
		t.Errorf("pkg/bin/tool = %q, want the content of pkg/run.sh", tool)
	}
	links := map[string]string{
		"pkg/bin/tool": "../run.sh",
		"pkg/up":       "..",
		"js/x.wasm":    "../vendor/build/x.wasm",
	}
	for name, want := range links {
		got, err := os.Readlink(filepath.Join(dest, filepath.FromSlash(name)))
		if err != nil {
			t.Errorf("readlink %s: %v", name, err)
			continue
		}
		if got != want {
			t.Errorf("readlink %s = %q, want %q", name, got, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(dest, "pax_global_header")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("pax global header was extracted as a file (lstat error %v)", err)
	}
}
