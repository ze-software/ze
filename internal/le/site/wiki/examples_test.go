// Design: docs/contributing/gh-pages.md -- the wiki's configuration examples, judged as the website's are
package sitewiki

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// judgeWith installs one example checker for the test and restores the previous
// one after it.
func judgeWith(t *testing.T, checker ExampleChecker) {
	t.Helper()
	previous := exampleChecker
	t.Cleanup(func() { exampleChecker = previous })
	exampleChecker = checker
}

// indexedWiki answers a repository root whose committed index states the
// fixture wiki it also answers, so a check fails on the examples alone.
func indexedWiki(t *testing.T) (root, wikiRoot string) {
	t.Helper()
	wikiRoot = fixtureWiki(t, nil)
	index, err := Derive(wikiRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "website", "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(root, index); err != nil {
		t.Fatal(err)
	}
	return root, wikiRoot
}

// VALIDATES: a machine with no wiki beside the checkout gets exit 2 and no
// answer, as before the check read examples, and no example is judged.
// PREVENTS: an absent wiki compiling Ze or asking for Docker, or passing.
func TestCheckWithoutAWikiJudgesNoExample(t *testing.T) {
	judgeWith(t, func(context.Context, string, []ExamplePage) (ExampleReport, error) {
		t.Error("the examples of an absent wiki were judged")
		return ExampleReport{}, nil
	})
	answer, code := checkWiki(t.Context(), filepath.Join(t.TempDir(), "main"), "", false)
	if code != 2 || answer != nil {
		t.Fatalf("an absent wiki answered %+v with exit %d, want no answer and exit 2", answer, code)
	}
}

// VALIDATES: a current index with a refused example fails, and with none it
// passes; examples nobody could judge are neither.
// PREVENTS: a missing Docker daemon reading as a wiki whose examples are good.
func TestCheckAnswersForTheExamples(t *testing.T) {
	root, wikiRoot := indexedWiki(t)
	refused := []ExampleRefusal{{Problem: "about.md:3", Why: "unknown leaf", Fix: "correct it"}}
	for _, tc := range []struct {
		name   string
		report ExampleReport
		err    error
		code   int
	}{
		{"accepted", ExampleReport{Checked: 4}, nil, 0},
		{"refused", ExampleReport{Checked: 4, Refused: refused}, nil, 1},
		{"not judged", ExampleReport{}, errors.New("no Docker daemon answered"), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			judgeWith(t, func(context.Context, string, []ExamplePage) (ExampleReport, error) { return tc.report, tc.err })
			payload, code := checkWiki(t.Context(), root, wikiRoot, false)
			if code != tc.code {
				t.Errorf("exit %d, want %d", code, tc.code)
			}
			answer, ok := payload.(report)
			if !ok {
				t.Fatalf("the check answered %#v", payload)
			}
			if answer.Stale {
				t.Error("the fixture's index reads as stale, so the exit code proves nothing about the examples")
			}
			if len(answer.InvalidExamples) != len(tc.report.Refused) {
				t.Errorf("the answer names %+v, want %+v", answer.InvalidExamples, tc.report.Refused)
			}
			if judged := answer.Examples != nil; judged != (tc.err == nil) {
				t.Errorf("the answer says the examples were judged: %v, with checker error %v", judged, tc.err)
			}
		})
	}
	t.Run("no checker", func(t *testing.T) {
		judgeWith(t, nil)
		if _, code := checkWiki(t.Context(), root, wikiRoot, false); code != 2 {
			t.Errorf("a check with no example checker exits %d, want 2", code)
		}
	})
}

// VALIDATES: the check reads the pages the wiki commits, and working-tree reads
// what a commit would hold: an edited page, a new page, and no deleted or
// ignored page.
// PREVENTS: another machine's uncommitted page changing the verdict on the
// wiki, and an author unable to check a page before its commit.
func TestCheckReadsHeadOrTheWorkingTree(t *testing.T) {
	root, wikiRoot := indexedWiki(t)
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(wikiRoot, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("about.md", "edited")
	write("new.md", "new")
	write("private.md", "ignored")
	write(".gitignore", "/private.md\n")
	if err := os.Remove(filepath.Join(wikiRoot, "install.md")); err != nil {
		t.Fatal(err)
	}
	read := func(workingTree bool) map[string]string {
		t.Helper()
		pages := make(map[string]string)
		judgeWith(t, func(_ context.Context, _ string, handed []ExamplePage) (ExampleReport, error) {
			for _, page := range handed {
				pages[page.Name] = string(page.Source)
			}
			return ExampleReport{}, nil
		})
		if _, code := checkWiki(t.Context(), root, wikiRoot, workingTree); code != 0 {
			t.Fatalf("exit %d, want 0", code)
		}
		return pages
	}

	committed := read(false)
	if !strings.HasPrefix(committed["about.md"], "# About") {
		t.Errorf("HEAD's about.md was read as %q", committed["about.md"])
	}
	working := read(true)
	if working["about.md"] != "edited" {
		t.Errorf("the edited about.md was read as %q", working["about.md"])
	}
	for name, want := range map[string]struct{ committed, working bool }{
		"new.md":     {false, true},
		"private.md": {false, false},
		"install.md": {true, false},
		sidebarFile:  {false, false},
	} {
		if _, held := committed[name]; held != want.committed {
			t.Errorf("%s read at HEAD: %v, want %v", name, held, want.committed)
		}
		if _, held := working[name]; held != want.working {
			t.Errorf("%s read in the working tree: %v, want %v", name, held, want.working)
		}
	}
}
