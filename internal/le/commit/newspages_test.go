package commit

import (
	"strings"
	"testing"
)

// siteManifestFixture is a site page table naming the comparison page and each
// docs-relative source given.
func siteManifestFixture(sources ...string) string {
	var text strings.Builder
	text.WriteString("package site\n\nvar pages = []row{\n\t{Source: \"website/compare/nos.md\"},\n")
	for _, source := range sources {
		text.WriteString("\t{Source: \"" + source + "\"},\n")
	}
	text.WriteString("}\n")
	return text.String()
}

// closeAnswering prepares the closure of spec x whose fragment carries the
// given page answers, with carryA committed beside the fragment in commit A.
func closeAnswering(t *testing.T, session, answers string, carryA map[string]string) error {
	t.Helper()
	root := newsFragmentRepository(t, session)
	specWorkHistory(t, root)
	commitFixture(t, root, "pages the spec never touched", map[string]string{
		siteManifestFile:         siteManifestFixture("guide/old.md", "guide/landed.md", "docs/labs/full.md"),
		"docs/guide/old.md":      "# Old\n",
		"docs/guide/gone.md":     "# Gone\n",
		"website/compare/nos.md": "# Compare\n",
		"features/README.md":     "# Features\n",
	}, nil)
	commitFixture(t, root, "x: an earlier piece\n\n"+trailerSpecWork+"x", map[string]string{
		"features/thing.md":           thingDeclaration("Docs", "docs/guide/landed.md"),
		"docs/guide/landed.md":        "# Landed\n",
		"docs/labs/full.md":           "# Lab\n",
		siteProjectPage:               "# Project\n",
		"website/labs/x/index.html":   "<h1>Lab</h1>\n",
		"website/blog/posts/later.md": "# Article\n",
	}, []string{"docs/guide/gone.md"})
	files := map[string]string{
		newsClosureFragmentPath: newsFragmentText("spec: x\ntopic: BGP\n"+answers, newsValidSections()),
	}
	pinned := []string{newsClosureFragmentPath, "website/labs/x/index.html"}
	for path, content := range carryA {
		files[path] = content
		pinned = append(pinned, path)
	}
	_, err := prepareFragmentClosure(t, root, files, pinned, "")
	return err
}

// TestClosureFragmentAnswersPageQuestions drives the page questions through
// Create, the entry point `./le commit create ... remove <spec>` reaches.
//
// VALIDATES: a closure is refused, naming the key at fault, when its fragment
// leaves feature, pages or compare unanswered, declines one with no reason,
// names a feature with no declaration, or names a page that is of the wrong
// kind, absent, not published by the website, or untouched by the spec's work;
// the same closure is prepared when every answer holds, whether commit A or an
// earlier commit of the spec changed the page, and whether the page's row was
// there or arrives in commit A.
// PREVENTS: a feature closing with no entry on the feature status page, and a
// guide or comparison page claimed as updated that nobody updated.
func TestClosureFragmentAnswersPageQuestions(t *testing.T) {
	const declined = "none: fixture\n"
	pages := map[string]string{
		"docs/guide/thing.md":    "# Thing\n",
		"website/compare/nos.md": "# Compare\n\nThing: yes\n",
		siteManifestFile:         siteManifestFixture("guide/old.md", "guide/landed.md", "guide/thing.md"),
	}
	unlisted := map[string]string{"docs/guide/thing.md": "# Thing\n"}
	cases := []struct {
		name    string
		answers string
		carry   map[string]string
		wants   []string
	}{
		{name: "answered", carry: pages,
			answers: "feature: thing\npages: docs/guide/thing.md\ncompare: website/compare/nos.md\n"},
		{name: "earlier-commit", answers: "feature: " + declined + "pages: docs/guide/landed.md\ncompare: " + declined},
		{name: "every-published-form", answers: "feature: " + declined +
			"pages: docs/labs/full.md, " + siteProjectPage + ", website/labs/x/index.html\ncompare: " + declined},
		{name: "article-as-page", answers: "feature: " + declined + "pages: website/blog/posts/later.md\ncompare: " + declined,
			wants: []string{"website/blog/ holds articles"}},
		{name: "capital-none", answers: "feature: None: fixture\npages: None: fixture\ncompare: NONE: fixture\n"},
		{name: "unpublished", carry: unlisted, answers: "feature: " + declined + "pages: docs/guide/thing.md\ncompare: " + declined,
			wants: []string{"docs/guide/thing.md, which the website does not publish", siteManifestFile}},
		{name: "removed-page", answers: "feature: " + declined + "pages: docs/guide/gone.md\ncompare: " + declined,
			wants: []string{"docs/guide/gone.md, which the tree"}},
		{name: "extra-comma", answers: "feature: " + declined + "pages: docs/guide/landed.md,\ncompare: " + declined,
			wants: []string{"pages has an empty entry"}},
		{name: "comparison-as-page", answers: "feature: " + declined + "pages: website/compare/nos.md\ncompare: " + declined,
			wants: []string{"compare names the pages under website/compare/"}},
		{name: "unpublished-comparison", answers: "feature: " + declined + "pages: " + declined + "compare: docs/comparison.md\n",
			wants: []string{"docs/comparison.md is not published"}},
		{name: "feature-readme", answers: "feature: README\npages: " + declined + "compare: " + declined,
			wants: []string{"not a feature"}},
		{name: "declined", answers: newsNoPages},
		{name: "unanswered", wants: []string{"which feature", "`pages:", "`compare:"}},
		{name: "no-reason", answers: "feature: none\npages: none:\ncompare: None.\n",
			wants: []string{"feature says none", "pages says none", "compare says none"}},
		{name: "undeclared-feature", answers: "feature: absent\npages: " + declined + "compare: " + declined,
			wants: []string{"has no declaration features/absent.md"}},
		{name: "feature-path", answers: "feature: ../thing\npages: " + declined + "compare: " + declined,
			wants: []string{"not one feature id"}},
		{name: "untouched-page", answers: "feature: " + declined + "pages: docs/guide/old.md\ncompare: " + declined,
			wants: []string{"docs/guide/old.md, which no work of this spec changed"}},
		{name: "untouched-comparison", answers: "feature: " + declined + "pages: " + declined + "compare: website/compare/nos.md\n",
			wants: []string{"website/compare/nos.md, which no work of this spec changed"}},
		{name: "absent-page", answers: "feature: " + declined + "pages: docs/guide/absent.md\ncompare: " + declined,
			wants: []string{"docs/guide/absent.md, which the tree"}},
		{name: "fragment-as-page", answers: "feature: " + declined + "pages: " + newsClosureFragmentPath + "\ncompare: " + declined,
			wants: []string{"pages names", "website/changes/ is news"}},
		{name: "guide-as-comparison", carry: pages, answers: "feature: thing\npages: " + declined + "compare: docs/guide/thing.md\n",
			wants: []string{"compare names", "which is not a page under website/compare/"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := closeAnswering(t, "news-pages-"+tc.name, tc.answers, tc.carry)
			if len(tc.wants) == 0 {
				if err != nil {
					t.Fatalf("a closure whose answers hold was refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("the closure was prepared")
			}
			for _, want := range tc.wants {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal does not name %q:\n%v", want, err)
				}
			}
		})
	}
}

// TestFragmentWithoutPageAnswersStillParses reads a fragment written before
// the page questions existed.
//
// VALIDATES: a commit that closes no spec may carry a fragment with no
// feature, pages or compare key.
// PREVENTS: the update report and the release notes failing on every fragment
// already in the tree.
func TestFragmentWithoutPageAnswersStillParses(t *testing.T) {
	root := newsFragmentRepository(t, "news-pages-older")
	if _, err := createCarrying(t, root, map[string]string{
		newsClosureFragmentPath: newsFragmentText("spec: x\ntopic: BGP\n", newsValidSections()),
	}); err != nil {
		t.Fatalf("an older fragment was refused outside a closure: %v", err)
	}
}

// TestFeatureAnswersNoIDWhenDeclined reads a declined feature answer.
//
// VALIDATES: Feature answers "" for `none: <reason>` and the id otherwise.
// PREVENTS: a report printing the reason as though it were a feature.
func TestFeatureAnswersNoIDWhenDeclined(t *testing.T) {
	if got := (NewsFragment{featureAnswer: "none: tooling"}).Feature(); got != "" {
		t.Errorf("a declined feature reads as %q", got)
	}
	if got := (NewsFragment{featureAnswer: "bgp-protocol"}).Feature(); got != "bgp-protocol" {
		t.Errorf("the feature id reads as %q", got)
	}
}

// TestClosureReportsWhatWaitsForPublication drives the report through Create.
//
// VALIDATES: a closure prints a site= line that names the fragment landed after
// the commit the published site was generated from and the closing spec's own,
// and leaves out the one that commit held, however new the publication itself
// is; with no published branch it says unknown; an ordinary commit prints no
// site= line.
// PREVENTS: a stale website nobody is told about, and a checkout that cannot
// see the published branch reading as one with nothing to publish.
func TestClosureReportsWhatWaitsForPublication(t *testing.T) {
	root := newsFragmentRepository(t, "news-site-pending")
	source := commitFixture(t, root, "a change the site shows",
		map[string]string{newsFragmentDirectory + "already-live.md": newsClosureFragment()}, nil)
	commitFixture(t, root, "a change the site lacks",
		map[string]string{newsFragmentDirectory + "waiting.md": newsClosureFragment()}, nil)
	specWorkHistory(t, root)

	if report := sitePendingReport(root, "HEAD"); !strings.HasPrefix(report, "unknown: ") {
		t.Errorf("a checkout with no published branch does not say so: %s", report)
	}

	option := commitFixture(t, root, "a published site whose revision is no commit",
		map[string]string{siteRevisionFile: `{"revision":"--stat"}`}, nil)
	runCommitGit(t, root, "update-ref", sitePublishedRef, option)
	if report := sitePendingReport(root, "HEAD"); !strings.HasPrefix(report, "unknown: ") {
		t.Errorf("a revision that names no commit was handed to git: %s", report)
	}

	published := commitFixture(t, root, "the published site",
		map[string]string{siteRevisionFile: `{"revision":"` + source + `"}`}, nil)
	runCommitGit(t, root, "update-ref", sitePublishedRef, published)
	closure, err := prepareFragmentClosure(t, root, map[string]string{newsClosureFragmentPath: newsClosureFragment()},
		[]string{newsClosureFragmentPath}, "")
	if err != nil {
		t.Fatalf("the closure was refused: %v", err)
	}
	text := closure.Text()
	if !strings.Contains(text, "\nsite=2 operator-visible change(s)") || !strings.Contains(text, ": waiting, x; ") {
		t.Errorf("the closure does not name exactly the waiting change and its own:\n%s", text)
	}

	ordinary, err := createCarrying(t, root, map[string]string{"notes.txt": "a note\n"})
	if err != nil {
		t.Fatalf("an ordinary commit was refused: %v", err)
	}
	if strings.Contains(ordinary.Text(), "\nsite=") {
		t.Errorf("a commit that closes no spec prints a site= line:\n%s", ordinary.Text())
	}
}
