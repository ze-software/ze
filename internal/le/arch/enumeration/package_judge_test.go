// Design: docs/architecture/core-design.md -- the parallel walk answers what a sequential one would

package archenumeration

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// writeTree writes a fixture tree, one file for each name.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, source := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// onCPUs runs the rest of the test with that many CPUs for the runtime.
func onCPUs(t *testing.T, count int) {
	t.Helper()
	previous := runtime.GOMAXPROCS(count)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
}

// alphaBeta is a flat registry of two keys.
func alphaBeta() []Corpus {
	return []Corpus{{Name: "names", Groups: []Group{{Name: "names", Keys: []string{"alpha", "beta"}}}}}
}

// TestPackagesAnswerInPathOrder
//
// VALIDATES: forty packages of different sizes answer the same rows in the same
// order on one CPU and on eight, every package is judged, and its rows follow
// its path.
// PREVENTS: the schedule of the workers showing in a report, and a package
// dropped between the workers and the answer.
func TestPackagesAnswerInPathOrder(t *testing.T) {
	const packages = 40
	files := map[string]string{}
	var want []string
	for i := range packages {
		dir := fmt.Sprintf("internal/p%02d", i)
		files[dir+"/copy.go"] = "package p\nvar copied = []string{\"alpha\", \"beta\"}\n"
		// A package late in path order is the largest, so it is read first.
		for extra := range i {
			files[fmt.Sprintf("%s/more%02d.go", dir, extra)] = "package p\n"
		}
		want = append(want, dir+"/copy.go")
	}
	root := writeTree(t, files)

	answered := map[int]Findings{}
	for _, cpus := range []int{1, 8} {
		onCPUs(t, cpus)
		found, err := Check(root, []string{"internal"}, alphaBeta(), len(files))
		if err != nil {
			t.Fatalf("walk on %d CPU(s): %v", cpus, err)
		}
		var got []string
		for _, finding := range found {
			got = append(got, finding.File)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("on %d CPU(s) the rows name %v, want %v", cpus, got, want)
		}
		answered[cpus] = found
	}
	if !reflect.DeepEqual(answered[1], answered[8]) {
		t.Fatalf("one CPU and eight answered different rows:\n%s\n%s", answered[1].Text(), answered[8].Text())
	}
}

// TestTheFirstUnreadablePackageIsRefused
//
// VALIDATES: a tree holding two packages that do not parse refuses, and names
// the first of them in path order although the second is larger and read first.
// PREVENTS: an unreadable package answering no finding, and a refusal that
// names another file on the next run.
func TestTheFirstUnreadablePackageIsRefused(t *testing.T) {
	root := writeTree(t, map[string]string{
		"internal/a/broken.go": "package a\nvar broken = [\n",
		"internal/b/broken.go": "package b\nvar broken = [\n",
		"internal/b/more.go":   "package b\n",
		"internal/b/other.go":  "package b\n",
		"internal/c/copy.go":   "package c\nvar copied = []string{\"alpha\", \"beta\"}\n",
	})
	found, err := Check(root, []string{"internal"}, alphaBeta(), 0)
	if err == nil {
		t.Fatalf("two packages that do not parse answered:\n%s", found.Text())
	}
	if !strings.Contains(err.Error(), "internal/a/broken.go") {
		t.Errorf("the refusal says %q, want the first unreadable file named", err.Error())
	}
	if found != nil {
		t.Errorf("a refused walk answered rows:\n%s", found.Text())
	}
}

// TestTestDeclarations
//
// VALIDATES: the names a gated marker can resolve to are the test functions a
// file declares at the start of a line.
// PREVENTS: a quoted declaration, a method, a helper or a generic function
// passing for the test a marker names.
func TestTestDeclarations(t *testing.T) {
	const source = `func TestFirst(t *testing.T) {}

// func TestQuoted(t *testing.T) is written in a comment.
	func TestIndented(t *testing.T) {}
func testLower(t *testing.T) {}
func (s suite) TestMethod(t *testing.T) {}
func TestGeneric[T any](t *testing.T) {}
func Test(t *testing.T) {}
func Test_Under9(t *testing.T) {}
func TestUnfinished`
	want := []string{"TestFirst", "Test", "Test_Under9"}
	if got := testDeclarations([]byte(source)); !slices.Equal(got, want) {
		t.Fatalf("the declarations are %v, want %v", got, want)
	}
	if got := testDeclarations(nil); len(got) != 0 {
		t.Fatalf("an empty file declares %v", got)
	}
}

// TestBestGroupAnswersTheMostCopiedGroup
//
// VALIDATES: the indexed lookup answers the group a unit matches most, the
// first listed of two matched equally, a closed group only when the unit holds
// all of it, and a flat group only when its keys are enough of the unit.
// PREVENTS: the index answering another group than a scan of every group, or a
// different one on each run.
func TestBestGroupAnswersTheMostCopiedGroup(t *testing.T) {
	groups := []Group{
		{Name: "pair", Keys: []string{"in", "out"}},
		{Name: "first", Keys: []string{"a", "b", "c"}},
		{Name: "second", Keys: []string{"b", "c", "d"}},
		{Name: "whole", Keys: []string{"a", "b", "c", "d"}},
	}
	for _, test := range []struct {
		name    string
		closed  bool
		groups  []Group
		keys    []string
		want    string
		matched []string
	}{
		{"a closed group held whole", true, groups, []string{"a", "b", "c", "x"}, "first", []string{"a", "b", "c"}},
		{"the largest closed group", true, groups, []string{"a", "b", "c", "d"}, "whole", []string{"a", "b", "c", "d"}},
		{"part of a closed group", true, groups, []string{"a", "b"}, "", nil},
		{"a closed group too small to copy", true, groups, []string{"in", "out"}, "", nil},
		{"two closed groups matched equally", true, groups[:3], []string{"a", "b", "c", "d"}, "first", []string{"a", "b", "c"}},
		{"two flat groups matched equally", false, groups[1:3], []string{"b", "c", "x"}, "first", []string{"b", "c"}},
		{"a flat group matched most", false, groups[1:3], []string{"c", "d", "x"}, "second", []string{"c", "d"}},
		{"a string no group holds", false, groups, []string{"x", "y"}, "", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			indexed, _ := indexCorpora([]Corpus{{Closed: test.closed, Groups: test.groups}})
			// The counts are read from a map, so a wrong tie shows on some runs.
			for range 20 {
				group, matched := indexed[0].bestGroup(test.keys)
				if group != test.want || !slices.Equal(matched, test.matched) {
					t.Fatalf("%v answered %q with %v, want %q with %v", test.keys, group, matched, test.want, test.matched)
				}
			}
		})
	}

	// Two keys among twenty-five strings are exactly the least share. One more
	// string puts them under it.
	unit := []string{"b", "c"}
	for i := range 23 {
		unit = append(unit, fmt.Sprintf("filler%02d", i))
	}
	indexed, _ := indexCorpora([]Corpus{{Groups: groups[1:2]}})
	if group, _ := indexed[0].bestGroup(unit); group != "first" {
		t.Errorf("two keys of twenty-five strings answered %q, want the group", group)
	}
	if group, _ := indexed[0].bestGroup(append(unit, "filler23")); group != "" {
		t.Errorf("two keys of twenty-six strings answered %q, want none", group)
	}
}
