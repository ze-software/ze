package docpages

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	docreach "github.com/ze-software/ze/internal/le/doc/reach"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

// commitFiles writes files, by path from root, and commits them with message.
// It creates the repository when root holds none.
func commitFiles(t *testing.T, root, message string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, root, "init", "-q")
	for path, content := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		fixtureGit(t, root, "add", "--", path)
	}
	fixtureGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false",
		"commit", "-q", "-m", message)
}

func fixtureGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", args...)
	command.Dir = root
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

// checkoutFixture commits files in a Ze checkout of its own and points the
// command at it.
func checkoutFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "main")
	commitFiles(t, root, "the checkout markers", map[string]string{
		"go.mod":            "module github.com/ze-software/ze\n",
		"feature-gates.txt": "# no gate\n",
	})
	commitFiles(t, root, "the tree before the change", files)
	t.Setenv("ZE_REPO_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	return root
}

// namesTie reports whether a line of text names page and, after it, tie.
func namesTie(text, page, tie string) bool {
	for line := range strings.SplitSeq(text, "\n") {
		_, rest, named := strings.Cut(line, page)
		if !named {
			continue
		}
		if strings.Contains(rest, tie) {
			return true
		}
	}
	return false
}

// TestPagesListAnswersThroughTheCommand runs `le doc pages list spec <stem>`
// over a spec whose one commit changed a feature and its guide.
//
// VALIDATES: AC-1. The list names the user guide, the website-only page, the
// comparison, the wiki page and the feature's own declaration, each on a line
// that then says what ties it to the change, and it says that it holds
// declared ties only. A page that nothing ties to the change is left out.
// PREVENTS: a kind of public page that no command lists, and a list read as
// complete by an author who then skips the search by hand.
func TestPagesListAnswersThroughTheCommand(t *testing.T) {
	const (
		source = "internal/component/thing/thing.go"
		link   = "\n<!-- source: " + source + " -- Limit -->\n"
	)
	root := checkoutFixture(t, map[string]string{
		source: "package thing\n\n// Limit bounds a thing.\nfunc Limit() int { return 1 }\n",
		"features/thing.md": "# Thing\n\n## Meta\n\n| Field | Value |\n|-------|-------|\n| Name | Thing |\n" +
			"| Kind | daemon |\n| Scope | complete |\n| Level | experimental |\n" +
			"| Components | internal/component/thing |\n| Docs | docs/guide/thing.md |\n\n## Description\n\nA thing.\n",
		"docs/guide/thing.md":              "# Thing guide\n\nThe limit is 1.\n",
		"docs/guide/untied.md":             "# Another guide\n",
		"website/use-cases/thing/index.md": "# Use a thing\n" + link,
		"website/compare/nos.md":           "# Compare\n" + link,
		"internal/le/site/docsmanifest.go": "package site\n\nvar pages = []row{\n\t{Source: \"guide/thing.md\"},\n" +
			"\t{Source: \"guide/untied.md\"},\n\t{Source: \"website/use-cases/thing/index.md\"},\n" +
			"\t{Source: \"website/compare/nos.md\"},\n}\n",
	})
	commitFiles(t, filepath.Join(filepath.Dir(root), "wiki"), "the wiki", map[string]string{
		"thing-notes.md": "# Thing notes\n\n> Adapted from [main/docs/guide/thing.md]" +
			"(https://github.com/ze-software/ze/blob/main/docs/guide/thing.md).\n",
	})
	commitFiles(t, root, "thing: raise the limit\n\nSpec-work: raise-the-limit", map[string]string{
		source:                "package thing\n\n// Limit bounds a thing.\nfunc Limit() int { return 2 }\n",
		"docs/guide/thing.md": "# Thing guide\n\nThe limit is 2.\n",
	})

	payload, code := Answer([]string{"list", "spec", "raise-the-limit"})
	if code != 0 {
		t.Fatalf("le doc pages list spec raise-the-limit answered exit code %d, want 0", code)
	}
	rendered, isText := payload.(interface{ Text() string })
	if !isText {
		t.Fatalf("the payload %T has no Text() to show an author", payload)
	}
	text := rendered.Text()
	for _, want := range []struct{ page, tie string }{
		{"features/thing.md", "internal/component/thing"},
		{"docs/guide/thing.md", "Docs"},
		{"website/use-cases/thing/index.md", source},
		{"website/compare/nos.md", source},
		{"thing-notes.md", "docs/guide/thing.md"},
	} {
		if !namesTie(text, want.page, want.tie) {
			t.Errorf("no line names %s and then its tie %q:\n%s", want.page, want.tie, text)
		}
	}
	if !strings.Contains(text, "declared ties only") {
		t.Errorf("the list does not say it holds declared ties only:\n%s", text)
	}
	if strings.Contains(text, "docs/guide/untied.md") {
		t.Errorf("the list names a page nothing ties to the change:\n%s", text)
	}
}

// TestPagesListSaysTheWikiWasNotRead runs the list where no wiki checkout
// stands beside this one.
//
// VALIDATES: AC-2. The list still names this repository's pages, says that the
// wiki was not read, and carries no wiki group in its data.
// PREVENTS: a missing checkout read as a change that leaves no wiki page
// behind.
func TestPagesListSaysTheWikiWasNotRead(t *testing.T) {
	root := checkoutFixture(t, map[string]string{
		"features/thing.md": "# Thing\n\n## Meta\n\n| Field | Value |\n|-------|-------|\n| Name | Thing |\n" +
			"| Kind | daemon |\n| Scope | complete |\n| Level | experimental |\n" +
			"| Components | internal/component/thing |\n\n## Description\n\nA thing.\n",
		"internal/le/site/docsmanifest.go": "package site\n\nvar pages = []row{{Source: \"guide/thing.md\"}}\n",
	})
	commitFiles(t, root, "thing: add it", map[string]string{"internal/component/thing/thing.go": "package thing\n"})

	payload, code := Answer([]string{"list", "commit", "HEAD"})
	if code != 0 {
		t.Fatalf("le doc pages list commit HEAD answered exit code %d, want 0", code)
	}
	list, isReport := payload.(report)
	if !isReport {
		t.Fatalf("the payload is a %T, want a report", payload)
	}
	text := list.Text()
	if !namesTie(text, "features/thing.md", "internal/component/thing") {
		t.Errorf("the list lost this repository's own page:\n%s", text)
	}
	if !strings.Contains(text, "The wiki was not read") {
		t.Errorf("the list does not say the wiki was not read:\n%s", text)
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if read, isBool := fields["wiki-read"].(bool); !isBool || read {
		t.Errorf("wiki-read = %v, want false", fields["wiki-read"])
	}
	if group, present := fields["wiki"]; present {
		t.Errorf("the data holds a wiki group nobody read: %v", group)
	}
}

// TestPagesListRefusesASpecWithNoCommit asks about a spec no commit names.
//
// VALIDATES: the list is refused with exit code 2 and no payload. A commit
// attributed to a longer stem is not one of the spec's.
// PREVENTS: a misspelled stem read as a spec that reaches no page.
func TestPagesListRefusesASpecWithNoCommit(t *testing.T) {
	root := checkoutFixture(t, map[string]string{"features/README.md": "# Features\n"})
	commitFiles(t, root, "other work\n\nSpec-work: raise-the-limit-again", map[string]string{"a.txt": "a\n"})

	payload, code := Answer([]string{"list", "spec", "raise-the-limit"})
	if code != 2 {
		t.Errorf("exit code %d, want 2", code)
	}
	if payload != nil {
		t.Errorf("the refusal carries a list: %v", payload)
	}
	_, err := pagesReached(root, specSubject{stem: "raise-the-limit"})
	if err == nil {
		t.Fatal("the list was answered")
	}
	if !strings.Contains(err.Error(), "is attributed to spec raise-the-limit") {
		t.Errorf("the refusal is about something else: %v", err)
	}
}

// TestChangeReadsTheSymbolsACommitChanged reads one commit over a file whose
// two declarations are both linked.
//
// VALIDATES: only the declaration whose lines moved is reached.
// PREVENTS: a page about an untouched symbol listed as closest to the change.
func TestChangeReadsTheSymbolsACommitChanged(t *testing.T) {
	const source = "internal/thing.go"
	root := checkoutFixture(t, map[string]string{source: "package thing\n\nconst Low = 1\n\nconst High = 2\n"})
	commitFiles(t, root, "raise High", map[string]string{source: "package thing\n\nconst Low = 1\n\nconst High = 3\n"})

	head := commitSubject{id: fixtureGit(t, root, "rev-parse", "HEAD")}
	got, err := changeOf(root, head, map[string]bool{source: true})
	if err != nil {
		t.Fatal(err)
	}
	want := docreach.Touched{Names: map[string]bool{"High": true}}
	if !reflect.DeepEqual(got.touched[source], want) {
		t.Errorf("touched = %+v, want %+v", got.touched[source], want)
	}
}

// TestSubjectNamesOneChange reads each form of subject.
//
// VALIDATES: a stem, a revision and a directory each become the subject they
// name: the revision as the commit it resolves to, and an absolute path as its
// path from the checkout root.
// PREVENTS: a validation that refuses every subject.
func TestSubjectNamesOneChange(t *testing.T) {
	root := checkoutFixture(t, map[string]string{"docs/guide/thing.md": "# Thing\n"})
	head := fixtureGit(t, root, "rev-parse", "HEAD")
	for _, tc := range []struct {
		name string
		args leaction.Arguments
		want subject
	}{
		{"spec", leaction.Arguments{keySpec: {"raise-the-limit"}}, specSubject{stem: "raise-the-limit"}},
		{"commit", leaction.Arguments{keyCommit: {"HEAD"}}, commitSubject{id: head}},
		{"path", leaction.Arguments{keyPath: {"docs/guide/"}}, directorySubject{path: "docs/guide"}},
		{"absolute-path", leaction.Arguments{keyPath: {filepath.Join(root, "docs")}}, directorySubject{path: "docs"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := subjectOf(root, tc.args)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if got != tc.want {
				t.Errorf("subject = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestSubjectRefusesWhatNamesNoOneChange reads the lines that name no change,
// two, or one outside what the command may read.
//
// VALIDATES: each is refused, and the refusal says what is wrong with it. An
// option-shaped value is refused here too, whatever the keyword parser did.
// PREVENTS: a value that git reads as an option or a range, and a path that
// leaves the checkout by "..", by an absolute path or by a symbolic link.
func TestSubjectRefusesWhatNamesNoOneChange(t *testing.T) {
	root := checkoutFixture(t, map[string]string{"docs/guide/thing.md": "# Thing\n"})
	commitFiles(t, root, "a second commit, so HEAD~1 exists", map[string]string{"docs/guide/other.md": "# Other\n"})
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args leaction.Arguments
		want string
	}{
		{"none", leaction.Arguments{}, "does not say which change"},
		{"two", leaction.Arguments{keySpec: {"x"}, keyPath: {"docs"}}, "spec and path together"},
		{"stem-option", leaction.Arguments{keySpec: {"--all"}}, "is not a spec stem"},
		{"stem-path", leaction.Arguments{keySpec: {"../x"}}, "is not a spec stem"},
		{"stem-glob", leaction.Arguments{keySpec: {"x*"}}, "is not a spec stem"},
		{"revision-option", leaction.Arguments{keyCommit: {"--all"}}, "does not name one commit"},
		{"revision-range", leaction.Arguments{keyCommit: {"HEAD~1..HEAD"}}, "does not name one commit"},
		{"revision-absent", leaction.Arguments{keyCommit: {"no-such-branch"}}, "does not name one commit"},
		{"path-parent", leaction.Arguments{keyPath: {"docs/../../wiki"}}, "is not in this checkout"},
		{"path-absolute", leaction.Arguments{keyPath: {outside}}, "is not in this checkout"},
		{"path-symlink", leaction.Arguments{keyPath: {"escape"}}, "cannot be read in this checkout"},
		{"path-absent", leaction.Arguments{keyPath: {"docs/absent"}}, "cannot be read in this checkout"},
		{"path-file", leaction.Arguments{keyPath: {"docs/guide/thing.md"}}, "is not a directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := subjectOf(root, tc.args)
			if err == nil {
				t.Fatalf("accepted as %v", got)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("the refusal does not say %q:\n%v", tc.want, err)
			}
		})
	}
}
