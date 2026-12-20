//go:build linux

package imagestore

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

// TestApplyWhiteoutRemovesLowerEntry proves a whiteout removes a name an
// earlier layer applied, with everything under it, and touches nothing
// else.
//
// Method: a first layer applies a folder with a subtree, a file beside it
// and a file of the same prefix; a second layer whites out the folder, the
// lone file under another folder, and a name no layer applied. The folder
// and its subtree must be gone, the whited-out file gone, the rest there.
func TestApplyWhiteoutRemovesLowerEntry(t *testing.T) {
	store := newAppliedStore(t, testLimits())
	store.mustApply(t,
		folderEntry("a", 0o755),
		folderEntry("a/b", 0o755),
		fileEntry("a/b/c", "deep\n", 0o644),
		fileEntry("ab", "keep\n", 0o644),
		folderEntry("etc", 0o755),
		fileEntry("etc/old", "old\n", 0o644),
		fileEntry("etc/kept", "kept\n", 0o644),
	)
	store.mustApply(t,
		fileEntry(".wh.a", "", 0o644),
		fileEntry("etc/.wh.old", "", 0o644),
		fileEntry(".wh.never-applied", "", 0o644),
		fileEntry("missing/.wh.name", "", 0o644),
	)
	requireAbsent(t, store.rootPath, "a")
	requireAbsent(t, store.rootPath, "etc/old")
	requireAbsent(t, store.rootPath, ".wh.a")
	requireAbsent(t, store.rootPath, "etc/.wh.old")
	requireAbsent(t, store.rootPath, "missing")
	requireContent(t, store.rootPath, "ab", "keep\n")
	requireContent(t, store.rootPath, "etc/kept", "kept\n")

	err := store.applyTar(t, layerTar(t, fileEntry("etc/.wh.", "", 0o644)))
	checkRefusal(t, err, ruleWhiteoutTarget)
}

// TestApplyOpaqueDirectoryKeepsSameLayerEntries proves an opaque marker
// removes the children its folder had before the layer, and keeps the
// children the layer itself adds, whatever their place in the archive.
//
// Method: in two staged roots, a first layer applies a folder with two
// children, one of them a folder with a file. A second layer adds two
// children to the folder, one before the marker and one after it, in the
// first root; in the second root the marker comes first. Each folder must
// then hold exactly the two new children. Another marker of the family is
// never created.
func TestApplyOpaqueDirectoryKeepsSameLayerEntries(t *testing.T) {
	lower := []testEntry{
		folderEntry("d", 0o755),
		fileEntry("d/old", "old\n", 0o644),
		folderEntry("d/sub", 0o755),
		fileEntry("d/sub/older", "older\n", 0o644),
		fileEntry("beside", "beside\n", 0o644),
	}
	orders := map[string][]testEntry{
		"marker-between": {
			folderEntry("d", 0o755),
			fileEntry("d/before", "before\n", 0o644),
			fileEntry("d/.wh..wh..opq", "", 0o644),
			fileEntry("d/after", "after\n", 0o644),
			fileEntry("d/.wh..wh.plnk", "", 0o644),
		},
		"marker-first": {
			fileEntry("d/.wh..wh..opq", "", 0o644),
			fileEntry("d/before", "before\n", 0o644),
			fileEntry("d/after", "after\n", 0o644),
		},
	}
	root := preparedRoot(t)
	for staged, upper := range orders {
		store := newAppliedStoreIn(t, root, staged, testLimits())
		store.mustApply(t, lower...)
		store.mustApply(t, upper...)

		entries, err := os.ReadDir(filepath.Join(store.rootPath, "d"))
		if err != nil {
			t.Fatalf("%s: read d: %v", staged, err)
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		slices.Sort(names)
		if !slices.Equal(names, []string{"after", "before"}) {
			t.Errorf("%s: d holds %v, want [after before]", staged, names)
		}
		requireContent(t, store.rootPath, "beside", "beside\n")
	}
}

// readDirNames returns the sorted entry names directly inside dir.
func readDirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	slices.Sort(names)
	return names
}

// requireRemovedContent asserts that removedDir contains at least one regular
// file holding want.
func requireRemovedContent(t *testing.T, removedDir, want string) {
	t.Helper()
	entries, err := os.ReadDir(removedDir)
	if err != nil {
		t.Fatalf("read removed dir %s: %v", removedDir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(removedDir, entry.Name())) //nolint:gosec // G304: test temp dir
		if err != nil {
			t.Fatalf("read removed entry %s: %v", entry.Name(), err)
		}
		if string(data) == want {
			return
		}
	}
	t.Fatalf("removed dir %s does not hold a file with content %q", removedDir, want)
}

// TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink proves an opaque
// marker preserves same-layer entries even when the entry or the marker is
// addressed through a symlink alias, including nested subdirectories.
//
// VALIDATES: AC-2 (resolved parent (dev, ino) + basename opaque protection).
// PREVENTS: deleting same-layer files or subdirectories when a symlink aliases
// the directory path during opaque-marker handling.
func TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink(t *testing.T) {
	cases := []struct {
		name        string
		lower       []testEntry
		upper       []testEntry
		wantDir     []string
		wantNewPath string
		wantNewBody string
		wantRemoved string
	}{
		{
			name: "link-file-opaque-real",
			lower: []testEntry{
				folderEntry("realdir", 0o755),
				fileEntry("realdir/old", "old\n", 0o644),
				symlinkEntry("link", "realdir"),
				fileEntry("beside", "beside\n", 0o644),
			},
			upper: []testEntry{
				fileEntry("link/newfile", "new\n", 0o644),
				fileEntry("realdir/.wh..wh..opq", "", 0o644),
			},
			wantDir:     []string{"newfile"},
			wantNewPath: "realdir/newfile",
			wantNewBody: "new\n",
			wantRemoved: "old\n",
		},
		{
			name: "real-file-opaque-link",
			lower: []testEntry{
				folderEntry("realdir", 0o755),
				fileEntry("realdir/old", "old\n", 0o644),
				symlinkEntry("link", "realdir"),
				fileEntry("beside", "beside\n", 0o644),
			},
			upper: []testEntry{
				fileEntry("realdir/newfile", "new\n", 0o644),
				fileEntry("link/.wh..wh..opq", "", 0o644),
			},
			wantDir:     []string{"newfile"},
			wantNewPath: "realdir/newfile",
			wantNewBody: "new\n",
			wantRemoved: "old\n",
		},
		{
			name: "link-nested-existing-sub-opaque-real",
			lower: []testEntry{
				folderEntry("realdir", 0o755),
				fileEntry("realdir/old", "old\n", 0o644),
				folderEntry("realdir/sub", 0o755),
				fileEntry("realdir/sub/lower", "lower\n", 0o644),
				symlinkEntry("link", "realdir"),
				fileEntry("beside", "beside\n", 0o644),
			},
			upper: []testEntry{
				fileEntry("link/sub/newfile", "nested\n", 0o644),
				fileEntry("realdir/.wh..wh..opq", "", 0o644),
			},
			wantDir:     []string{"sub"},
			wantNewPath: "realdir/sub/newfile",
			wantNewBody: "nested\n",
			wantRemoved: "old\n",
		},
		{
			name: "link-nested-new-sub-opaque-real",
			lower: []testEntry{
				folderEntry("realdir", 0o755),
				fileEntry("realdir/old", "old\n", 0o644),
				symlinkEntry("link", "realdir"),
				fileEntry("beside", "beside\n", 0o644),
			},
			upper: []testEntry{
				fileEntry("link/sub/newfile", "nested\n", 0o644),
				fileEntry("realdir/.wh..wh..opq", "", 0o644),
			},
			wantDir:     []string{"sub"},
			wantNewPath: "realdir/sub/newfile",
			wantNewBody: "nested\n",
			wantRemoved: "old\n",
		},
		{
			name: "link-multi-component-target-opaque-real",
			lower: []testEntry{
				folderEntry("realdir", 0o755),
				fileEntry("realdir/old", "old\n", 0o644),
				folderEntry("realdir/sub", 0o755),
				fileEntry("realdir/sub/lower", "lower\n", 0o644),
				symlinkEntry("link", "realdir/sub"),
				fileEntry("beside", "beside\n", 0o644),
			},
			upper: []testEntry{
				fileEntry("link/newfile", "nested\n", 0o644),
				fileEntry("realdir/.wh..wh..opq", "", 0o644),
			},
			wantDir:     []string{"sub"},
			wantNewPath: "realdir/sub/newfile",
			wantNewBody: "nested\n",
			wantRemoved: "old\n",
		},
	}

	root := preparedRoot(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newAppliedStoreIn(t, root, tc.name, testLimits())
			store.mustApply(t, tc.lower...)
			store.mustApply(t, tc.upper...)

			got := readDirNames(t, filepath.Join(store.rootPath, "realdir"))
			if !slices.Equal(got, tc.wantDir) {
				t.Errorf("realdir holds %v, want %v", got, tc.wantDir)
			}
			requireContent(t, store.rootPath, tc.wantNewPath, tc.wantNewBody)
			requireAbsent(t, store.rootPath, "realdir/old")
			requireContent(t, store.rootPath, "beside", "beside\n")
			requireRemovedContent(t, filepath.Join(store.stagedPath, removedFolder), tc.wantRemoved)
		})
	}
}

// TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved proves opaque protection
// keys on resolved parent (dev, ino) + child basename rather than child inode,
// so a lower-layer hardlink sharing the same inode under another name is still
// removed.
//
// VALIDATES: AC-3 (parent dirKey + child basename prevents inode-level false
// preservation).
// PREVENTS: keeping stale lower-layer hardlinks inside an opaque directory just
// because a same-layer entry links to the same inode under a different name.
func TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved(t *testing.T) {
	store := newAppliedStore(t, testLimits())
	store.mustApply(t,
		folderEntry("dirA", 0o755),
		fileEntry("dirA/src", "shared\n", 0o644),
		folderEntry("dirB", 0o755),
		hardLinkEntry("dirB/old", "dirA/src"),
		fileEntry("dirB/stale", "stale\n", 0o644),
	)
	store.mustApply(t,
		fileEntry("dirA/fresh", "fresh\n", 0o644),
		hardLinkEntry("dirB/same", "dirA/src"),
		hardLinkEntry("dirB/freshlink", "dirA/fresh"),
		fileEntry("dirB/.wh..wh..opq", "", 0o644),
	)

	got := readDirNames(t, filepath.Join(store.rootPath, "dirB"))
	if !slices.Equal(got, []string{"freshlink", "same"}) {
		t.Errorf("dirB holds %v, want [freshlink same]", got)
	}
	requireContent(t, store.rootPath, "dirB/same", "shared\n")
	requireContent(t, store.rootPath, "dirB/freshlink", "fresh\n")
	requireContent(t, store.rootPath, "dirA/src", "shared\n")
	requireContent(t, store.rootPath, "dirA/fresh", "fresh\n")
	requireAbsent(t, store.rootPath, "dirB/old")
	requireAbsent(t, store.rootPath, "dirB/stale")
	requireRemovedContent(t, filepath.Join(store.stagedPath, removedFolder), "shared\n")
}

// TestApplyOpaqueDirectoryReplacedDirNewInode proves replacing a directory
// within a layer yields a distinct inode and does not inherit opaque protection
// recorded for the old directory inode.
//
// VALIDATES: F-4 (moveAway keeps removed directory inodes alive until close so
// replaced directories get a fresh (dev, ino) without inheriting old records).
// PREVENTS: falsely retaining a child in a replacement directory based on an
// entry applied to the directory it replaced.
func TestApplyOpaqueDirectoryReplacedDirNewInode(t *testing.T) {
	store := newAppliedStore(t, testLimits())
	store.mustApply(t,
		folderEntry("d", 0o755),
		fileEntry("d/lower", "lower\n", 0o644),
	)

	dirInode := func(rel string) uint64 {
		t.Helper()
		var stat syscall.Stat_t
		if err := syscall.Lstat(filepath.Join(store.rootPath, rel), &stat); err != nil {
			t.Fatalf("lstat %s: %v", rel, err)
		}
		return stat.Ino
	}
	applyOne := func(layer *layerState, entry testEntry) {
		t.Helper()
		tr := tar.NewReader(bytes.NewReader(layerTar(t, entry)))
		hdr, err := tr.Next()
		if err != nil {
			t.Fatalf("read header %s: %v", entry.name, err)
		}
		if err := store.applier.applyEntry(tr, hdr, layer); err != nil {
			t.Fatalf("apply %s: %v", entry.name, err)
		}
	}

	oldIno := dirInode("d")
	layer := newLayerState()
	applyOne(&layer, fileEntry("d/before", "before\n", 0o644))
	applyOne(&layer, fileEntry(".wh.d", "", 0o644))
	applyOne(&layer, folderEntry("d", 0o755))

	newIno := dirInode("d")
	if newIno == oldIno {
		t.Fatalf("replacement directory reused inode %d", oldIno)
	}

	// Simulate an entry named "before" existing inside the new directory without
	// having been applied into the new inode by this layer.
	if err := os.WriteFile(filepath.Join(store.rootPath, "d", "before"), []byte("unapplied\n"), 0o644); err != nil {
		t.Fatalf("write d/before: %v", err)
	}
	applyOne(&layer, fileEntry("d/fresh", "fresh\n", 0o644))
	applyOne(&layer, fileEntry("d/.wh..wh..opq", "", 0o644))

	got := readDirNames(t, filepath.Join(store.rootPath, "d"))
	if !slices.Equal(got, []string{"fresh"}) {
		t.Errorf("replacement d holds %v, want [fresh]", got)
	}
	requireContent(t, store.rootPath, "d/fresh", "fresh\n")
	requireAbsent(t, store.rootPath, "d/before")
	requireRemovedContent(t, filepath.Join(store.stagedPath, removedFolder), "unapplied\n")
}
