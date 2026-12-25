package commit

import (
	"strings"
	"testing"
)

// TestCreateRefusesAClosureThatLeavesAnOwedPageUnanswered closes spec x, whose
// work changed the feature its fragment names and one of that feature's two
// guides.
//
// VALIDATES: AC-4. The closure is refused, and the refusal names the guide the
// work left alone and the website-only page whose source link names a changed
// file, what ties each to the change, the `checked` line to write, and the
// renewed Doc review an edited guide owes. It does not name the guide the work
// changed.
// PREVENTS: a closure that publishes a page still describing the old behavior,
// with nobody told that the page exists.
func TestCreateRefusesAClosureThatLeavesAnOwedPageUnanswered(t *testing.T) {
	const (
		source  = "internal/component/thing/thing.go"
		guide   = "docs/guide/thing.md"
		shell   = "docs/guide/thing-shell.md"
		website = "website/labs/thing/index.html"
	)
	root := newsFragmentRepository(t, "public-pages-owed")
	specWorkHistory(t, root)
	commitFixture(t, root, "the feature before the work", map[string]string{
		siteManifestFile: siteManifestFixture("guide/thing.md", "guide/thing-shell.md"),
		source:           "package thing\n\n// Limit bounds a thing.\nfunc Limit() int { return 1 }\n",
		"features/thing.md": "# Thing\n\n## Meta\n\n| Field | Value |\n|-------|-------|\n| Name | Thing |\n" +
			"| Kind | daemon |\n| Scope | complete |\n| Level | experimental |\n" +
			"| Components | internal/component/thing |\n| Docs | " + guide + ", " + shell + " |\n\n" +
			"## Description\n\nA thing.\n",
		guide:   "# Thing guide\n\nThe limit is 1.\n",
		shell:   "# Thing shell\n\nThe limit is 1.\n",
		website: "<h1>Thing lab</h1>\n<!-- source: " + source + " -- Limit -->\n",
	}, nil)
	commitFixture(t, root, "x: raise the limit\n\n"+trailerSpecWork+"x", map[string]string{
		source: "package thing\n\n// Limit bounds a thing.\nfunc Limit() int { return 2 }\n",
		guide:  "# Thing guide\n\nThe limit is 2.\n",
	}, nil)

	fragment := newsFragmentText("spec: x\ntopic: BGP\nfeature: thing\npages: "+guide+"\ncompare: none: fixture\n",
		newsValidSections())
	_, err := prepareFragmentClosure(t, root, map[string]string{newsClosureFragmentPath: fragment},
		[]string{newsClosureFragmentPath, source}, "")
	if err == nil {
		t.Fatal("a closure that leaves two owed pages unanswered was prepared")
	}
	for _, want := range []string{shell, "features/thing.md", website, source, "checked: ", "Doc review"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), guide) {
		t.Errorf("the refusal names %s, which the work changed:\n%v", guide, err)
	}
}

// TestCreateAsksAFixOutsideASpecThatChangesACommand prepares a commit that
// closes no spec, belongs to none, and renames a view of a command.
//
// VALIDATES: AC-6. The commit is refused, and the refusal names the package
// whose declaration changed, the declaration as it was and as it is, and both
// answers ready to copy: a fragment with its `change` key, and the no-news
// reason that names the package.
// PREVENTS: a renamed command that operators meet with no news of it.
func TestCreateAsksAFixOutsideASpecThatChangesACommand(t *testing.T) {
	const (
		directory = "internal/component/cmd/show"
		file      = directory + "/version.go"
	)
	declaring := func(view string) string {
		return "package show\n\nimport \"github.com/ze-software/ze/internal/component/command\"\n\n" +
			"func init() {\n\tcommand.RegisterPipeFilters([]string{\"show version\"}, command.PipeFilter{Name: \"" +
			view + "\"})\n}\n"
	}
	root := newsFragmentRepository(t, "public-pages-direct-fix")
	commitFixture(t, root, "the command before the fix", map[string]string{
		"go.mod": "module github.com/ze-software/ze\n",
		"internal/component/command/pipe_filter.go": "package command\n\n// PipeFilter is one view.\n" +
			"type PipeFilter struct{ Name string }\n\n// RegisterPipeFilters declares views.\n" +
			"func RegisterPipeFilters(commands []string, filters ...PipeFilter) {}\n",
		"internal/component/command/registry/registry.go": "package registry\n\n// RegisterRoot declares a root.\n" +
			"func RegisterRoot(name string) {}\n",
		file: declaring("extensive"),
	}, nil)
	writeCommitFixture(t, root, file, declaring("detail"))

	_, err := Create(root, &Options{Subject: "show: rename a view", Files: []string{file},
		NoTest: "the fixture carries no test"})
	if err == nil {
		t.Fatal("a fix that renames a command's view was prepared with neither a fragment nor a reason")
	}
	for _, want := range []string{
		directory, `"extensive"`, `"detail"`, newsFragmentDirectory, "change: ", keywordNoNews + ` "` + directory + ": ",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q:\n%v", want, err)
		}
	}
}
