// Design: docs/architecture/le-tooling.md -- which commands and settings a change touches
// Related: surface.go -- the two git trees both halves read

// VALIDATES: both halves read the two trees named, and nothing else.
// PREVENTS: a revision or a word reaching git as an option, and a file read
// once for each process.
package docsurface

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/repo/objects"
)

// treesFixture answers a comparison in which a.go changed, b.go stood still,
// old.go went and new.go came.
func treesFixture(t *testing.T) *trees {
	t.Helper()
	r := newYANGRepository(t)
	r.write("internal/one/a.go", "package one\n\nconst Shared = 1\n")
	r.write("internal/one/b.go", "package one\n\nvar b = Shared\n")
	r.write("internal/one/old.go", "package one\n\nvar old = SharedLonger\n")
	r.write("internal/one/notes.txt", "Shared\n")
	r.write("internal/one/deep/c.go", "package deep\n\nvar c = \"--all\"\n")
	before := r.commit()
	r.write("internal/one/a.go", "package one\n\nconst Shared = 2\n")
	r.remove("internal/one/old.go")
	r.write("internal/one/new.go", "package one\n")
	after := r.commit()
	r.write("internal/one/a.go", "package one\n\nconst Shared = 3\n")
	compared, err := newTrees(r.root, before, after)
	if err != nil {
		t.Fatal(err)
	}
	return compared
}

func TestTreesNameWhatDiffers(t *testing.T) {
	want := []string{"internal/one/a.go", "internal/one/new.go", "internal/one/old.go"}
	if changed := treesFixture(t).changed; !slices.Equal(changed, want) {
		t.Fatalf("changed = %q, want %q", changed, want)
	}
}

func TestTreesReadEachSideInOneBatch(t *testing.T) {
	compared := treesFixture(t)
	for _, test := range []struct {
		side    side
		name    string
		text    string
		present bool
	}{
		{side: sideBefore, name: "internal/one/a.go", text: "package one\n\nconst Shared = 1\n", present: true},
		{side: sideAfter, name: "internal/one/a.go", text: "package one\n\nconst Shared = 2\n", present: true},
		{side: sideBefore, name: "internal/one/new.go"},
		{side: sideAfter, name: "internal/one/old.go"},
		{side: sideAfter, name: "internal/one"},
	} {
		text, present, err := compared.read(test.side, test.name)
		if err != nil {
			t.Fatal(err)
		}
		if present != test.present {
			t.Fatalf("%s on side %d: present = %t, want %t", test.name, test.side, present, test.present)
		}
		if text != test.text {
			t.Fatalf("%s on side %d = %q, want %q", test.name, test.side, text, test.text)
		}
		// The first read brings both versions of a.go, old.go and new.go.
		if len(compared.texts) != 4 {
			t.Fatalf("%d texts are cached, want the four changed ones", len(compared.texts))
		}
	}
}

func TestTreesListOneDirectory(t *testing.T) {
	compared := treesFixture(t)
	for _, test := range []struct {
		side      side
		directory string
		want      []string
	}{
		{side: sideBefore, directory: "internal/one", want: []string{"internal/one/a.go", "internal/one/b.go", "internal/one/notes.txt", "internal/one/old.go"}},
		{side: sideAfter, directory: "internal/one/", want: []string{"internal/one/a.go", "internal/one/b.go", "internal/one/new.go", "internal/one/notes.txt"}},
		{side: sideAfter, directory: "internal/none"},
	} {
		names, err := compared.list(test.side, test.directory)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(names, test.want) {
			t.Fatalf("%s on side %d = %q, want %q", test.directory, test.side, names, test.want)
		}
	}
}

func TestTreesFindFilesHoldingAWord(t *testing.T) {
	compared := treesFixture(t)
	for _, test := range []struct {
		word, under string
		want        []string
	}{
		{word: "Shared", under: "internal", want: []string{"internal/one/a.go", "internal/one/b.go"}},
		{word: "Shared", under: "internal/one/deep"},
		{word: "SharedLonger", under: "internal", want: []string{"internal/one/old.go"}},
		{word: "--all", under: "internal", want: []string{"internal/one/deep/c.go"}},
	} {
		names, err := compared.naming(sideBefore, test.word, test.under)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(names, test.want) {
			t.Fatalf("%q under %s = %q, want %q", test.word, test.under, names, test.want)
		}
	}
}

// TestASearchThatRunsOutOfTimeIsAnError searches under a deadline that passed.
//
// VALIDATES: a search its context stopped answers objects.ErrStopped, with the
// context's own error and what to do.
// PREVENTS: a search cut short reading as a word that no file holds.
func TestASearchThatRunsOutOfTimeIsAnError(t *testing.T) {
	compared := treesFixture(t)
	expired, release := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer release()
	output, err := searchTree(expired, compared.root, compared.before, "Shared", "internal")
	if err == nil {
		t.Fatalf("a search whose time ran out answered %q", output)
	}
	if !errors.Is(err, objects.ErrStopped) {
		t.Errorf("error = %v, want it to be objects.ErrStopped", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want it to hold the deadline's own error", err)
	}
	if !strings.Contains(err.Error(), "run the command again") {
		t.Errorf("error = %q, want it to say what to do", err)
	}
}

func TestTreesRefuseWhatTheyCannotAnswer(t *testing.T) {
	compared := treesFixture(t)
	if _, _, err := compared.read(sideUnspecified, "internal/one/a.go"); err == nil {
		t.Fatal("a read of neither side was answered")
	}
	if _, err := compared.list(sideUnspecified, "internal/one"); err == nil {
		t.Fatal("a listing of neither side was answered")
	}
	if _, err := compared.naming(sideUnspecified, "Shared", "internal"); err == nil {
		t.Fatal("a search of neither side was answered")
	}
	for _, revision := range []string{"", "--all", "missing-history"} {
		if _, err := Compare(compared.root, revision, "HEAD"); err == nil {
			t.Fatalf("the revision %q was compared", revision)
		}
	}
}

// TestConcernsNamesTheFilesCompareReads asserts which paths can change an
// answer of Compare.
//
// VALIDATES: a shipped YANG module and product Go concern it; a page, a test, a
// fixture and the development tooling do not.
// PREVENTS: a caller that skips a comparison which would have found a change.
func TestConcernsNamesTheFilesCompareReads(t *testing.T) {
	for name, want := range map[string]bool{
		"internal/component/thing/yang/ze-thing-conf.yang": true,
		"internal/component/cmd/show/version.go":           true,
		"cmd/ze/main.go":                                   true,
		"pkg/sdk/sdk.go":                                   true,
		"internal/component/cmd/show/version_test.go":      false,
		"internal/component/cmd/show/testdata/version.go":  false,
		"internal/test/runner/runner.go":                   false,
		"internal/le/commit/prepare.go":                    false,
		"docs/guide/thing.md":                              false,
		"docs/ze-thing-conf.yang":                          false,
		"":                                                 false,
	} {
		if got := Concerns(name); got != want {
			t.Errorf("Concerns(%q) = %t, want %t", name, got, want)
		}
	}
}
