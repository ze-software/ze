package commit

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The files of the thing fixture. thingSource is what the spec's work changes.
const (
	thingSource  = "internal/component/thing/thing.go"
	thingGuide   = "docs/guide/thing.md"
	thingShell   = "docs/guide/thing-shell.md"
	thingDesign  = "docs/architecture/thing.md"
	thingLab     = "website/labs/thing/index.html"
	thingFeature = "features/thing.md"
	otherFeature = "features/other.md"
	comparePage  = "website/compare/nos.md"
	compareData  = "website/data/comparisons/nos.json"

	thingBefore = "package thing\n\n// Limit bounds a thing.\nfunc Limit() int { return 1 }\n"
	thingAfter  = "package thing\n\n// Limit bounds a thing.\nfunc Limit() int { return 2 }\n"
)

// thingLink is a source link to thingSource.
const thingLink = "<!-- source: " + thingSource + " -- Limit -->\n"

// thingDeclaration declares the feature thing, with one more row.
func thingDeclaration(field, value string) string {
	return "# Thing\n\n## Meta\n\n| Field | Value |\n|-------|-------|\n| Name | Thing |\n| Kind | daemon |\n" +
		"| Scope | complete |\n| Level | experimental |\n| Components | internal/component/thing |\n| " + field + " | " +
		value + " |\n\n## Description\n\nA thing.\n"
}

// thingRepository holds the feature thing, with two guides and a lab page that
// links its source, and spec x, whose landed commit writes work. overrides
// replaces or adds files of the state before that work.
func thingRepository(t *testing.T, session string, overrides, work map[string]string) string {
	t.Helper()
	root := newsFragmentRepository(t, session)
	specWorkHistory(t, root)
	before := map[string]string{
		siteManifestFile: siteManifestFixture("guide/thing.md", "guide/thing-shell.md"),
		thingSource:      thingBefore,
		thingFeature:     thingDeclaration("Docs", thingGuide+", "+thingShell),
		thingGuide:       "# Thing guide\n\nThe limit is 1.\n",
		thingShell:       "# Thing shell\n\nThe limit is 1.\n",
		thingLab:         "<h1>Thing lab</h1>\n" + thingLink,
	}
	maps.Copy(before, overrides)
	commitFixture(t, root, "the feature before the work", before, nil)
	if len(work) != 0 {
		commitFixture(t, root, "x: raise the limit\n\n"+trailerSpecWork+"x", work, nil)
	}
	return root
}

// thingWork is the usual work of spec x: the source and one of its two guides.
func thingWork() map[string]string {
	return map[string]string{thingSource: thingAfter, thingGuide: "# Thing guide\n\nThe limit is 2.\n"}
}

// closeThing prepares the closure of spec x with a fragment that gives answers,
// and carryA beside it in commit A.
func closeThing(t *testing.T, root, answers string, carryA map[string]string) (Prepared, error) {
	t.Helper()
	files := map[string]string{
		newsClosureFragmentPath: newsFragmentText("spec: x\ntopic: BGP\n"+answers, newsValidSections()),
	}
	pinned := []string{newsClosureFragmentPath, thingSource}
	for path, content := range carryA {
		files[path] = content
		if !slices.Contains(pinned, path) {
			pinned = append(pinned, path)
		}
	}
	return prepareFragmentClosure(t, root, files, pinned, "")
}

// reportLines answers the lines of a prepared commit's text that open with key.
func reportLines(prepared *Prepared, key string) []string {
	var lines []string
	for line := range strings.SplitSeq(prepared.Text(), "\n") {
		if value, named := strings.CutPrefix(line, key+"="); named {
			lines = append(lines, value)
		}
	}
	return lines
}

// assertPagesReport fails when the pages= lines leave out one of wants.
func assertPagesReport(t *testing.T, prepared *Prepared, wants ...string) {
	t.Helper()
	report := strings.Join(reportLines(prepared, "pages"), "\n")
	for _, want := range wants {
		if !strings.Contains(report, want) {
			t.Errorf("the pages= lines do not say %q:\n%s", want, report)
		}
	}
}

// assertRefusalOmits fails when the refusal names something it must not.
func assertRefusalOmits(t *testing.T, err error, unwanted ...string) {
	t.Helper()
	for _, text := range unwanted {
		if strings.Contains(err.Error(), text) {
			t.Errorf("the refusal names %q:\n%v", text, err)
		}
	}
}

// TestCreateAcceptsAClosureThatAnswersEveryOwedPage closes a spec that changed
// one guide and read the two other pages.
//
// VALIDATES: AC-3. The closure is prepared, and prints how many further pages
// are tied to the change, how many of them the work left alone, and the command
// that lists them: here the declaration and an unpublished page whose source
// link names the changed file.
// PREVENTS: a page that is only to read holding a closure back, or going
// unsaid.
func TestCreateAcceptsAClosureThatAnswersEveryOwedPage(t *testing.T) {
	root := thingRepository(t, "owed-answered", map[string]string{thingDesign: "# Thing design\n\n" + thingLink}, thingWork())
	prepared, err := closeThing(t, root, "feature: thing\npages: "+thingGuide+"\ncompare: none: fixture\nchecked: "+
		thingShell+", "+thingLab+"\n", nil)
	if err != nil {
		t.Fatalf("a closure that answers every owed page was refused: %v", err)
	}
	if lines := reportLines(&prepared, "pages"); len(lines) != 1 {
		t.Errorf("the closure prints %d pages= lines, want 1: %q", len(lines), lines)
	}
	assertPagesReport(t, &prepared, "2 further page(s)", "did not change 2 of them", "./le doc pages list spec x")
}

// TestCreateOwesPagesTiedToTheClosuresOwnFirstCommit changes the source in
// commit A alone, so no landed commit of the spec names it.
//
// VALIDATES: AC-4 over an earlier block of the closure's own script.
// PREVENTS: a page left out because the change that reaches it has not landed.
func TestCreateOwesPagesTiedToTheClosuresOwnFirstCommit(t *testing.T) {
	root := thingRepository(t, "owed-first-commit", nil, nil)
	_, err := closeThing(t, root, newsNoPages, map[string]string{thingSource: thingAfter})
	assertRefusalNames(t, err, "page: "+thingLab, "source link to "+thingSource, "\n    checked: "+thingLab)
}

// TestCreateOwesAPageDeclaredWithASection declares the shell guide by one of
// its sections.
//
// VALIDATES: AC-4. A Page row with a #section owes the page that holds it.
// PREVENTS: a published page read as unpublished, and a checked line that names
// no file.
func TestCreateOwesAPageDeclaredWithASection(t *testing.T) {
	root := thingRepository(t, "owed-section",
		map[string]string{thingFeature: thingDeclaration("Page", thingShell+"#limits"), thingLab: "<h1>Thing lab</h1>\n"},
		map[string]string{thingSource: thingAfter})
	_, err := closeThing(t, root, "feature: thing\npages: none: fixture\ncompare: none: fixture\n", nil)
	assertRefusalNames(t, err, "Page of feature thing ("+thingFeature+")", "\n    checked: "+thingShell)
	assertRefusalOmits(t, err, "#limits")
}

// TestRefusalSaysAnEditedDocsPageOwesADocReview leaves out a page of a Docs row,
// and then a page only a source link ties.
//
// VALIDATES: AC-4. The refusal says that a change to a Docs page owes a renewed
// Doc review, and says it only when such a page is unanswered. The checked line
// it gives keeps the entry already valid.
// PREVENTS: an author sent from this refusal straight into the one of
// ./le feature check.
func TestRefusalSaysAnEditedDocsPageOwesADocReview(t *testing.T) {
	root := thingRepository(t, "owed-doc-review", nil, thingWork())
	_, err := closeThing(t, root, "feature: thing\npages: "+thingGuide+"\ncompare: none: fixture\n", nil)
	assertRefusalNames(t, err, thingShell, "Docs of feature thing ("+thingFeature+")", "renewed `Doc review`")

	linked := thingRepository(t, "owed-no-doc-review", nil, thingWork())
	_, err = closeThing(t, linked, "feature: thing\npages: "+thingGuide+"\ncompare: none: fixture\nchecked: "+thingShell+"\n", nil)
	assertRefusalNames(t, err, "page: "+thingLab, "\n    checked: "+thingShell+", "+thingLab)
	assertRefusalOmits(t, err, "Doc review")
}

// TestNoneNamingAnOwedPageAnswersForIt closes with `none` under pages.
//
// VALIDATES: AC-3. A none reason answers for the owed page it names whole, and
// for no other: not for a page it leaves out, nor for one whose path only
// starts another.
// PREVENTS: any reason under one key settling every page.
func TestNoneNamingAnOwedPageAnswersForIt(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		refused      bool
	}{
		{name: "names", reason: thingShell + " was updated by 0123abcd"},
		{name: "ends-a-sentence", reason: "other work updated " + thingShell + "."},
		{name: "names-none", reason: "every page is right", refused: true},
		{name: "names-a-longer-path", reason: thingShell + ".old was updated by 0123abcd", refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := thingRepository(t, "owed-none-"+tc.name, nil, thingWork())
			_, err := closeThing(t, root, "feature: thing\npages: none: "+tc.reason+"\ncompare: none: fixture\nchecked: "+
				thingLab+"\n", nil)
			if tc.refused {
				assertRefusalNames(t, err, "page: "+thingShell)
				return
			}
			if err != nil {
				t.Fatalf("a none that names the owed page was refused: %v", err)
			}
		})
	}
}

// TestFragmentWithNoFeatureOwesOnlyLinkedPages closes with `feature: none`.
//
// VALIDATES: AC-4. Such a fragment is asked about the website page that links a
// changed file, and not about the guides of a feature it does not name. The
// closure prints that it names none, with the feature that holds the change.
// PREVENTS: a tooling spec asked about every guide of each feature it touches.
func TestFragmentWithNoFeatureOwesOnlyLinkedPages(t *testing.T) {
	root := thingRepository(t, "owed-no-feature", nil, map[string]string{thingSource: thingAfter})
	_, err := closeThing(t, root, newsNoPages, nil)
	assertRefusalNames(t, err, "page: "+thingLab)
	assertRefusalOmits(t, err, thingGuide, thingShell)

	answered := thingRepository(t, "owed-no-feature-answered", nil, map[string]string{thingSource: thingAfter})
	prepared, err := closeThing(t, answered, newsNoPages+"checked: "+thingLab+"\n", nil)
	if err != nil {
		t.Fatalf("a closure that answers the linked page was refused: %v", err)
	}
	assertPagesReport(t, &prepared, "3 further page(s)", "names no feature", "thing (1 file(s))")
}

// TestCreatePrintsAFeatureThatHoldsNoneOfTheChange files the change under a
// feature that does not hold it.
//
// VALIDATES: AC-4. The closure is prepared, and prints that the feature named
// holds none of the change and which one does.
// PREVENTS: a wrong feature answer that no reviewer notices.
func TestCreatePrintsAFeatureThatHoldsNoneOfTheChange(t *testing.T) {
	other := strings.NewReplacer("Thing", "Other", "internal/component/thing", "internal/component/other").
		Replace(thingDeclaration("Docs", thingGuide))
	root := thingRepository(t, "owed-wrong-feature", map[string]string{otherFeature: other}, thingWork())
	prepared, err := closeThing(t, root, "feature: other\npages: "+thingGuide+"\ncompare: none: fixture\nchecked: "+thingLab+"\n", nil)
	if err != nil {
		t.Fatalf("a feature that holds none of the change refused the closure: %v", err)
	}
	assertPagesReport(t, &prepared, "other, holds no file this work changed", "thing (1 file(s))")
}

// TestCompareAcceptsAPageWhoseDataChanged changes only the data file a
// comparison page renders.
//
// VALIDATES: AC-3. compare accepts the page, and an owed comparison page whose
// data changed needs no answer.
// PREVENTS: a page whose tables the work updated refused as untouched.
func TestCompareAcceptsAPageWhoseDataChanged(t *testing.T) {
	for _, tc := range []struct{ name, compare string }{
		{"named", comparePage},
		{"owed-only", "none: fixture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := thingRepository(t, "owed-data-"+tc.name, map[string]string{
				siteManifestFile: "package site\n\nvar pages = []row{\n\t{Source: \"" + comparePage + "\", Comparison: \"nos\"},\n}\n",
				comparePage:      "# Compare\n\n" + thingLink,
				compareData:      "{}\n",
			}, map[string]string{thingSource: thingAfter})
			answers := "feature: none: fixture\npages: none: fixture\ncompare: " + tc.compare + "\nchecked: " + thingLab + "\n"
			if _, err := closeThing(t, root, answers, map[string]string{compareData: "{\"thing\": true}\n"}); err != nil {
				t.Fatalf("a comparison page whose data changed was refused: %v", err)
			}
		})
	}
}

// TestCheckedNamesOnlyPagesLeftAlone gives checked entries that answer for
// nothing.
//
// VALIDATES: AC-4 and the shape of the key. Each entry is a published page of
// the produced tree that this work did not change, named once, and each fault
// is named with its fix.
// PREVENTS: a misspelled path read as an answer, and one page both updated and
// left alone.
func TestCheckedNamesOnlyPagesLeftAlone(t *testing.T) {
	for _, tc := range []struct{ name, checked, want string }{
		{"absent", "docs/guide/absent.md", "checked names docs/guide/absent.md, which the tree this commit produces does not hold"},
		{"unpublished", thingDesign, thingDesign + ", which the website does not publish"},
		{"changed", thingGuide, thingGuide + ", which this spec's work changed: name it under pages"},
		{"twice", thingShell, "checked names " + thingShell + " twice"},
		{"no-page", thingSource, thingSource + ", which is no page"},
		{"extra-comma", "", "checked has an empty entry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := thingRepository(t, "owed-checked-"+tc.name, map[string]string{thingDesign: "# Thing design\n"}, thingWork())
			_, err := closeThing(t, root, "feature: thing\npages: "+thingGuide+"\ncompare: none: fixture\nchecked: "+
				thingShell+", "+thingLab+", "+tc.checked+"\n", nil)
			assertRefusalNames(t, err, tc.want)
			assertRefusalOmits(t, err, "it leaves out")
		})
	}
	t.Run("none", func(t *testing.T) {
		root := thingRepository(t, "owed-checked-none", nil, thingWork())
		_, err := closeThing(t, root, "feature: thing\npages: "+thingGuide+"\ncompare: none: fixture\nchecked: none: fixture\n", nil)
		assertRefusalNames(t, err, "the key is optional: remove the line", "page: "+thingShell)
	})
}

// TestOwedPagesAreReadFromTheProducedTree removes the source link in the
// working tree, and the closure carries nothing of it.
//
// VALIDATES: AC-4 judges the tree the script produces.
// PREVENTS: another session's uncommitted edit excusing a page.
func TestOwedPagesAreReadFromTheProducedTree(t *testing.T) {
	root := thingRepository(t, "owed-produced-tree", nil, map[string]string{thingSource: thingAfter})
	writeCommitFixture(t, root, thingLab, "<h1>Thing lab</h1>\n")
	_, err := closeThing(t, root, newsNoPages, nil)
	assertRefusalNames(t, err, "page: "+thingLab)
}

// TestUnknownPublicationIsNoAnswer closes where the page manifest is absent and
// a page may be owed.
//
// VALIDATES: a manifest that cannot be read answers exit 3.
// PREVENTS: a failed reading taken as a website that publishes nothing, so that
// no page is owed.
func TestUnknownPublicationIsNoAnswer(t *testing.T) {
	root := newsFragmentRepository(t, "owed-no-manifest")
	specWorkHistory(t, root)
	commitFixture(t, root, "a page that links the source",
		map[string]string{thingSource: thingBefore, thingLab: "<h1>Thing lab</h1>\n" + thingLink}, nil)
	commitFixture(t, root, "x: raise the limit\n\n"+trailerSpecWork+"x", map[string]string{thingSource: thingAfter}, nil)
	_, err := closeThing(t, root, newsNoPages, nil)
	assertRefusalNames(t, err, siteManifestFile)
	if code := exitCodeOf(err); code != 3 {
		t.Errorf("exit code %d, want 3: %v", code, err)
	}
}

// TestUnreadableDeclarationIsRefused names a feature whose declaration does not
// parse.
//
// VALIDATES: the closure is refused, naming the declaration.
// PREVENTS: its pages, which nobody can list, read as none.
func TestUnreadableDeclarationIsRefused(t *testing.T) {
	root := thingRepository(t, "owed-malformed",
		map[string]string{thingFeature: "# Thing\n", thingLab: "<h1>Thing lab</h1>\n"}, thingWork())
	_, err := closeThing(t, root, "feature: thing\npages: "+thingGuide+"\ncompare: none: fixture\n", nil)
	assertRefusalNames(t, err, "the pages it owes are unknown", thingFeature)
}

// TestNoNewsClosurePrintsItsWebsitePages closes with a reason and no fragment.
//
// VALIDATES: AC-5. The closure is prepared, and prints the website page tied to
// its change for the reviewer.
// PREVENTS: a page that nobody is asked about and nobody is told of.
func TestNoNewsClosurePrintsItsWebsitePages(t *testing.T) {
	root := thingRepository(t, "owed-no-news", nil, map[string]string{thingSource: thingAfter})
	prepared, err := prepareFragmentClosure(t, root, nil, []string{thingSource}, "tooling: operators see nothing")
	if err != nil {
		t.Fatalf("the closure was refused: %v", err)
	}
	assertPagesReport(t, &prepared, thingLab+", not changed: source link to "+thingSource)
}

// TestClosureNamesTheWikiPagesItLeavesBehind stands a wiki beside the checkout,
// where one page follows the guide the work changed.
//
// VALIDATES: AC-8 through Create. A closure prints one wiki= line that names the
// page, here one the closure's own script puts behind; with no wiki it says
// unknown; an ordinary commit prints none.
// PREVENTS: a wiki left behind with nobody told, and a missing wiki read as one
// that is up to date.
func TestClosureNamesTheWikiPagesItLeavesBehind(t *testing.T) {
	const answers = "feature: thing\npages: " + thingGuide + "\ncompare: none: fixture\nchecked: " + thingShell + ", " + thingLab + "\n"
	t.Run("own-script", func(t *testing.T) {
		root := thingRepository(t, "owed-wiki", nil, map[string]string{thingSource: thingAfter})
		wikiFixture(t, root)
		prepared, err := closeThing(t, root, answers, map[string]string{thingGuide: "# Thing guide\n\nThe limit is 2.\n"})
		if err != nil {
			t.Fatalf("the closure was refused: %v", err)
		}
		lines := reportLines(&prepared, "wiki")
		if len(lines) != 1 {
			t.Fatalf("the closure prints %d wiki= lines, want 1: %q", len(lines), lines)
		}
		if !strings.HasPrefix(lines[0], "1 page(s) follow what this work changed: thing.md;") {
			t.Errorf("the wiki= line does not name the page that follows the guide: %s", lines[0])
		}
	})
	t.Run("no-wiki", func(t *testing.T) {
		root := thingRepository(t, "owed-no-wiki", nil, thingWork())
		prepared, err := closeThing(t, root, answers, nil)
		if err != nil {
			t.Fatalf("a missing wiki refused the closure: %v", err)
		}
		if lines := reportLines(&prepared, "wiki"); len(lines) != 1 || !strings.HasPrefix(lines[0], "unknown: ") {
			t.Errorf("the closure does not say the wiki is unknown: %q", lines)
		}
		ordinary, err := createCarrying(t, root, map[string]string{"notes.txt": "a note\n"})
		if err != nil {
			t.Fatalf("an ordinary commit was refused: %v", err)
		}
		if lines := slices.Concat(reportLines(&ordinary, "wiki"), reportLines(&ordinary, "pages")); len(lines) != 0 {
			t.Errorf("a commit that closes no spec prints a closure's lines: %q", lines)
		}
	})
}

// wikiFixture commits a wiki beside root, synced from root's HEAD, whose page
// thing.md follows the guide.
func wikiFixture(t *testing.T, root string) {
	t.Helper()
	wiki := filepath.Join(filepath.Dir(root), "wiki")
	source := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))
	writeCommitFixture(t, wiki, "README.txt", "the wiki\n")
	runCommitGit(t, wiki, "init", "-q")
	commitFixture(t, wiki, "the wiki", map[string]string{
		".source-commit": source + "\n",
		"_Sidebar.md":    "**Home**\n",
		"thing.md":       "# Thing\n\n> Adapted from [main/" + thingGuide + "](https://example.com/" + thingGuide + ").\n",
	}, nil)
}
