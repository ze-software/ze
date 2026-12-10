// Design: docs/contributing/running-commands.md -- where a Go test keeps its temp dirs
// Related: gotoolchain_test.go -- the temp base's length budget and its creation

package gotoolchain

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// shortLinkDir makes an empty directory /tmp/<prefix><n>, short enough that
// its resolved spelling plus "/zt" fits testTempPathMax even where /tmp is a
// link (/private/tmp on macOS), and removes it when the test ends.
func shortLinkDir(t *testing.T, prefix string) string {
	t.Helper()
	for attempt := range 1000 {
		dir := "/tmp/" + prefix + strconv.Itoa((os.Getpid()+attempt)%10000)
		err := os.Mkdir(dir, 0o700)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			t.Fatalf("make a short directory under /tmp: %v", err)
		}
		t.Cleanup(func() {
			if err := os.RemoveAll(dir); err != nil {
				t.Errorf("remove %s: %v", dir, err)
			}
		})
		return dir
	}
	t.Fatal("no free short directory name under /tmp")
	return ""
}

// shortLinkName answers an unused path /tmp/<prefix><n> for a link, removed
// when the test ends.
func shortLinkName(t *testing.T, prefix string) string {
	t.Helper()
	for attempt := range 1000 {
		name := "/tmp/" + prefix + strconv.Itoa((os.Getpid()+attempt)%10000)
		if _, err := os.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			t.Cleanup(func() {
				if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("remove %s: %v", name, err)
				}
			})
			return name
		}
	}
	t.Fatal("no free short link name under /tmp")
	return ""
}

func evalSymlinks(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve %s: %v", path, err)
	}
	return resolved
}

// TestTheTempBaseOfALinkedCacheHomeHasNoLinkOnIt proves the temp base is
// spelled where the cache home's links lead.
//
// VALIDATES: a cache home that is a link (~/.cache -> elsewhere on a Mac)
// gives the base <link target>/zt, which is the directory testTempDirFor
// creates and answers, with no link left on its path.
// PREVENTS: GOTMPDIR=<link>/zt, under which every test that opens a zefs
// store in t.TempDir() fails with "unsafe component <link>: not a directory"
// (pkg/zefs, OpenDirectory refuses a link on the path).
func TestTheTempBaseOfALinkedCacheHomeHasNoLinkOnIt(t *testing.T) {
	target := shortLinkDir(t, "zr")
	link := shortLinkName(t, "zl")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("link %s -> %s: %v", link, target, err)
	}
	want := filepath.Join(evalSymlinks(t, target), testTempLeaf)

	base, err := TestTempBase(link)
	if err != nil || base != want {
		t.Fatalf("TestTempBase(%s, a link to %s) = %q, %v; want %q", link, target, base, err, want)
	}
	made, err := testTempDirFor(func() (string, error) { return link, nil })
	if err != nil || made != want {
		t.Fatalf("testTempDirFor(%s, a link to %s) = %q, %v; want %q", link, target, made, err, want)
	}
	if resolved := evalSymlinks(t, made); resolved != made {
		t.Errorf("testTempDirFor answered %q, which still leads through a link to %q", made, resolved)
	}
}

// TestALinkedTempLeafIsRefused proves a zt that is itself a link is refused.
//
// VALIDATES: a real cache home whose zt entry is a link to another directory
// makes testTempDirFor refuse, naming the link and the command that removes
// it.
// PREVENTS: GOTMPDIR naming a link even though the cache home holds none.
func TestALinkedTempLeafIsRefused(t *testing.T) {
	cacheHome := shortLinkDir(t, "zh")
	elsewhere := t.TempDir()
	leaf := filepath.Join(evalSymlinks(t, cacheHome), testTempLeaf)
	if err := os.Symlink(elsewhere, leaf); err != nil {
		t.Fatalf("link %s -> %s: %v", leaf, elsewhere, err)
	}
	made, err := testTempDirFor(func() (string, error) { return cacheHome, nil })
	if err == nil {
		t.Fatalf("testTempDirFor(a zt linked to %s) = %q with no error; want a refusal", elsewhere, made)
	}
	if !strings.Contains(err.Error(), "is a link to") || !strings.Contains(err.Error(), "rm "+leaf) {
		t.Errorf("testTempDirFor(a linked zt) = %q; want it to name the link and its fix rm %s", err, leaf)
	}
}

// TestALinkedCacheHomeTooLongWhereItLeadsIsRefusedThere proves the socket
// budget measures the resolved base.
//
// VALIDATES: a cache home whose own spelling is short but whose links lead to
// a path too long for the budget is refused, and the refusal names the
// resolved base and says it is where the links lead.
// PREVENTS: a base that fits only as spelled through a link, so a socket
// under t.TempDir() overflows sun_path once the link is resolved.
func TestALinkedCacheHomeTooLongWhereItLeadsIsRefusedThere(t *testing.T) {
	long := evalSymlinks(t, t.TempDir())
	link := shortLinkName(t, "zk")
	if err := os.Symlink(long, link); err != nil {
		t.Fatalf("link %s -> %s: %v", link, long, err)
	}
	base, err := TestTempBase(link)
	if err == nil {
		t.Fatalf("TestTempBase(%s, a link to %d-byte %s) = %q with no error; want a refusal", link, len(long), long, base)
	}
	for _, want := range []string{filepath.Join(long, testTempLeaf), "where the links in " + link, "with no link in it"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("TestTempBase(a link to a long path) = %q; want it to name %q", err, want)
		}
	}
}

// TestAResolvedTailThatDoesNotExistYetKeepsItsSpelling proves resolveLinks on
// a path le has not created.
//
// VALIDATES: the missing tail of a path is kept as written under its deepest
// existing ancestor, resolved; a path with no link is unchanged.
// PREVENTS: a refusal for a cache home le would create on first use, and the
// store trim naming a base spelled differently from the one the go command
// gets.
func TestAResolvedTailThatDoesNotExistYetKeepsItsSpelling(t *testing.T) {
	root := evalSymlinks(t, t.TempDir())
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		filepath.Join(link, "missing", "deeper"):   filepath.Join(target, "missing", "deeper"),
		filepath.Join(target, "missing", "deeper"): filepath.Join(target, "missing", "deeper"),
		target: target,
	}
	for path, want := range cases {
		if got, err := resolveLinks(path); err != nil || got != want {
			t.Errorf("resolveLinks(%s) = %q, %v; want %q", path, got, err, want)
		}
	}
}
