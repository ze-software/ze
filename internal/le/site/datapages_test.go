// Design: website/AI.md -- the data pages read one committed file and publish its own order
package site

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// dataPagePaths lays out one source tree carrying the named data fixtures, plus
// the repository's own page-links.json so a page takes the sidebar it publishes
// with.
//
// The data files preserve the shipped facts from gh-pages 2fa8fa2ad. Retired
// pending-spec cards are excluded because the release inventory owns that data.
func dataPagePaths(t *testing.T, fixtures map[string]string) Paths {
	t.Helper()
	root := repositoryRoot(t)
	source := t.TempDir()
	if err := os.MkdirAll(filepath.Join(source, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, fixture := range fixtures {
		copyFixture(t, filepath.Join("testdata", fixture), filepath.Join(source, "data", name))
	}
	copyFixture(t, filepath.Join(root, "website", "data", "page-links.json"),
		filepath.Join(source, "data", "page-links.json"))
	paths := Paths{Repository: root, Source: source, Output: t.TempDir()}
	if _, found := fixtures[milestonesDataFile]; found {
		copyFixture(t, filepath.Join(root, "website", topicsVocabularyFile),
			filepath.Join(source, topicsVocabularyFile))
		var data milestoneData
		if err := readSourceJSON(source, milestonesDataFile, &data); err != nil {
			t.Fatal(err)
		}
		for _, item := range data.Milestones {
			if item.Blog == "" {
				continue
			}
			writeArtifactFile(t, source, changesSourceDirectory+"/"+item.Blog+markdownExtension,
				"---\ncovers: "+item.Blog+"\ntags: BGP\n---\n**Update**\nIntro.\n\n**Routing**\nDetails.\n")
		}
	}
	return paths
}

// featuresPaths lays out the source the features page reads.
func featuresPaths(t *testing.T) Paths {
	t.Helper()
	paths := dataPagePaths(t, map[string]string{featuresDataFile: "published-features.json"})
	paths.Repository = t.TempDir()
	copyFeatureInputs(t, paths.Source, paths.Repository, nil)
	return paths
}

// milestonesPaths lays out the source the timeline reads.
func milestonesPaths(t *testing.T) Paths {
	t.Helper()
	return dataPagePaths(t, map[string]string{milestonesDataFile: "published-milestones.json"})
}

// talksPaths lays out the source the talks listing reads.
func talksPaths(t *testing.T) Paths {
	t.Helper()
	return dataPagePaths(t, map[string]string{talksDataFile: "published-talks.json"})
}

// writeSourceData replaces one data file of a laid-out source tree, so a test
// can state the input it wants rather than the whole tree.
func writeSourceData(t *testing.T, paths Paths, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(paths.Source, "data", name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: the features page publishes the sections and the cards in the data
// file's own order, and never in an order a Go map or a sort produced.
//
// The method is positional: every section id and every card title is looked up
// in the rendered page and its offset must rise. A single misordered card moves
// one offset below the one before it.
func TestTheFeaturesPageKeepsTheDataFilesOwnOrder(t *testing.T) {
	paths := featuresPaths(t)

	if _, err := renderFeatures(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, featuresDest)

	data, err := loadFeatureData(paths)
	if err != nil {
		t.Fatal(err)
	}

	if len(data.Sections) != 2 {
		t.Fatalf("the fixture holds %d sections, want the published core and experimental 2", len(data.Sections))
	}

	previous := -1
	cards := 0
	for _, section := range data.Sections {
		if len(section.Cards) == 0 {
			// No declaration a card names is supported yet, so the derivation
			// places every card in experimental and core is left empty. An
			// empty section is not published.
			if strings.Contains(page, `<section id="`+section.ID+`"`) {
				t.Fatalf("the page publishes the empty %q section", section.ID)
			}
			continue
		}
		at := strings.Index(page, `<section id="`+section.ID+`" aria-labelledby="`+section.ID+`-title"`)
		if at < 0 {
			t.Fatalf("the page carries no %q section", section.ID)
		}
		if at < previous {
			t.Fatalf("section %q sits above the section declared before it", section.ID)
		}
		previous = at
		for _, card := range section.Cards {
			cards++
			at := strings.Index(page, "<h3>"+card.Title+"</h3>")
			if at < 0 {
				t.Fatalf("the page carries no card titled %q", card.Title)
			}
			if at < previous {
				t.Fatalf("card %q sits above the card declared before it", card.Title)
			}
			previous = at
		}
	}
	if cards != 52 {
		t.Fatalf("the fixture holds %d cards, want the published 52 shipped and experimental", cards)
	}
}

// VALIDATES: the category legend is written in the page's own declared order,
// never in the order the data happens to name the categories.
//
// The data's first card is "automate", which sits fourth in the legend. A
// legend derived from the data would put it first, and would drop any category
// no card carries.
func TestTheFeatureLegendFollowsItsOwnCategoryOrder(t *testing.T) {
	paths := featuresPaths(t)

	if _, err := renderFeatures(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, featuresDest)

	previous := -1
	for _, category := range legendCategories {
		at := strings.Index(page, `<button class="cat-`+category+`" data-cat="`+category+`"`)
		if at < 0 {
			t.Fatalf("the legend carries no button for %s", category)
		}
		if at < previous {
			t.Fatalf("the %s button sits above the category declared before it", category)
		}
		previous = at
	}
	for _, count := range []string{
		`aria-label="Filter features by Operate, 6 features"`,
		`aria-label="Filter features by Routing, 9 features"`,
		`aria-label="Filter features by Setup, 6 features"`,
	} {
		if !strings.Contains(page, count) {
			t.Errorf("the legend is missing %s", count)
		}
	}
	document, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	for node := range document.Descendants() {
		if node.Data != "button" {
			continue
		}
		if featureNodeAttribute(node, "data-cat") == categoryPlatform {
			if got := featureNodeAttribute(node, "aria-label"); got != "Filter features by Setup, 6 features" {
				t.Errorf("the accessible category label is %q", got)
			}
		}
		for _, attribute := range node.Attr {
			if attribute.Key != "data-cat" {
				continue
			}
			for ancestor := node; ancestor != nil; ancestor = ancestor.Parent {
				for _, property := range ancestor.Attr {
					if property.Key == "hidden" {
						t.Errorf("the %s category count is hidden without JavaScript", attribute.Val)
					}
				}
			}
		}
	}
}

// VALIDATES: the published catalog retains the full visible text and
// Markdown for all 52 historical cards with their guide and evidence links.
// PREVENTS: dropping content when moving a guide or a project destination.
func TestTheFeaturesPageReadsAsThePublishedPage(t *testing.T) {
	paths := featuresPaths(t)

	routes, err := renderFeatures(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0] != "/features/" {
		t.Fatalf("the producer claimed %v, want [/features/]", routes)
	}

	page := readArtifact(t, paths.Output, featuresDest)
	for _, chrome := range []string{
		"<title>Features - Ze</title>",
		`<link rel="canonical" href="https://ze-software.net/release/master/features/" />`,
		`<link rel="stylesheet" href="../../../assets/site.css" />`,
		`<div id="site-header-mount" data-header-src="../../../assets/header.html"`,
		`<main id="top" class="has-page-sidebar" tabindex="-1">`,
		`<section aria-labelledby="features-title">`,
		`<h1 id="features-title">What Ze can do today.</h1>`,
		`<aside class="page-sidebar" aria-label="Related page links">`,
		"<footer>",
	} {
		if !strings.Contains(page, chrome) {
			t.Errorf("the features page is missing %q", chrome)
		}
	}

	got := featureOriginalText(t, mainContent(t, page))
	want := visibleText(readFixture(t, "published-features-body.html"))
	if got != want {
		t.Errorf("the features page reads as\n  %q\nthe published page reads as\n  %q", got, want)
	}

	mirror := readArtifact(t, paths.Output, "features/"+pageMirrorFile)
	wantMirror := readFixture(t, "published-features.md")
	if mirror != wantMirror {
		t.Errorf("the mirror is\n%q\nthe published mirror is\n%q",
			mirror, wantMirror)
	}
}

// featureOriginalText removes only the new catalog controls and explicit
// shipped labels before comparing all original content with the fixture.
func featureOriginalText(t *testing.T, markup string) string {
	t.Helper()
	page, err := xhtml.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatal(err)
	}
	var additions []*xhtml.Node
	for node := range page.Descendants() {
		if featureNodeAttribute(node, "class") == "feature-filter-controls" {
			additions = append(additions, node)
			continue
		}
		if featureNodeAttribute(node, "id") == "feature-empty" {
			additions = append(additions, node)
			continue
		}
		if node.Data != "span" {
			continue
		}
		if featureNodeAttribute(node, "class") != "status" {
			continue
		}
		if featureNodeAttribute(node.Parent, "data-maturity") != "supported" {
			continue
		}
		if node.FirstChild != nil && node.FirstChild.Data == "Shipped in current code" {
			additions = append(additions, node)
		}
	}
	for _, addition := range additions {
		addition.Parent.RemoveChild(addition)
	}
	var original strings.Builder
	if err := xhtml.Render(&original, page); err != nil {
		t.Fatal(err)
	}
	return visibleText(original.String())
}

// featureNodeAttribute reads the semantic attribute used by the catalog's
// actual controls and cards, without introducing test-only production markers.
func featureNodeAttribute(node *xhtml.Node, name string) string {
	if node == nil {
		return ""
	}
	for _, attribute := range node.Attr {
		if attribute.Key == name {
			return attribute.Val
		}
	}
	return ""
}

// VALIDATES: every element the page labels by id keeps that link.
//
// visibleText cannot see an attribute, so the parity test above passes whether
// or not aria-labelledby names an element that exists. Phase 5 broke five such
// attributes with every parity test still green.
func TestEveryFeatureSectionIsLabelledByItsOwnHeading(t *testing.T) {
	paths := featuresPaths(t)
	paths.Repository = declaredRepository(t, map[string]string{
		"solid":  siteDeclaration("Solid", "complete", "supported"),
		"dashed": siteDeclaration("Dashed", "complete", "experimental"),
	})
	writeSourceData(t, paths, featuresDataFile, `{"sections":[
		{"id":"core","heading":"Core","lead":"Lead","note":null},
		{"id":"experimental","heading":"Experimental","lead":"Lead","note":null}],"cards":[
		{"id":"solid","kind":"project","category":"operate","features":["solid"],"title":"Solid","href":"project/activity/","aliases":["solid"],"summary":"Solid overview.","bullets":["One","Two","Three"]},
		{"id":"dashed","kind":"project","category":"operate","features":["dashed"],"title":"Dashed","href":"project/activity/","aliases":["dashed"],"summary":"Dashed overview.","bullets":["One","Two","Three"]}]}`)

	if _, err := renderFeatures(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, featuresDest)

	for _, pair := range [][2]string{
		{`aria-labelledby="features-title"`, `id="features-title"`},
		{`aria-labelledby="core-title"`, `id="core-title"`},
		{`aria-labelledby="experimental-title"`, `id="experimental-title"`},
		{`aria-labelledby="roadmap-title"`, `id="roadmap-title"`},
	} {
		if !strings.Contains(page, pair[0]) {
			t.Errorf("the page carries no %s", pair[0])
		}
		if !strings.Contains(page, pair[1]) {
			t.Errorf("%s names %s, which the page does not carry", pair[0], pair[1])
		}
	}
}

// VALIDATES: a catalog card cannot send the reader off site.
// PREVENTS: an external flag bypassing the local guide and evidence checks.
func TestAnExternalFeatureCardIsRefused(t *testing.T) {
	paths := featuresPaths(t)
	writeSourceData(t, paths, featuresDataFile, `{"sections":[{"id":"core"},{"id":"experimental"}],"cards":[
		{"id":"external","category":"secure","features":["interoperability-testing"],"title":"External evidence",
			"aliases":["interop"],"summary":"Inspect evidence.","bullets":["One","Two","Three"],
			"href":"https://example.test/evidence","external":true}]}`)
	_, err := renderFeatures(paths)
	if err == nil || !strings.Contains(err.Error(), `feature card "external" needs a local destination`) {
		t.Fatalf("external card refusal = %v", err)
	}
}

// VALIDATES: evidence and project cards link to their respective local pages.
// PREVENTS: moving project activity inside a release or losing a guide action.
func TestFeatureCardsKeepLocalActions(t *testing.T) {
	paths := featuresPaths(t)
	if _, err := renderFeatures(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, featuresDest)
	for _, want := range []string{
		`<a class="feature-guide" href="../features/interoperability-testing/" aria-label="Explore testing evidence — Evidence Over Claims">Explore testing evidence <span aria-hidden="true">→</span></a>`,
		`<a class="feature-guide" href="../../../project/activity/" aria-label="View project activity — Development Activity">View project activity <span aria-hidden="true">→</span></a>`,
		`<a class="feature-guide" href="../guides/bfd/" aria-label="Configure and use — BFD">Configure and use <span aria-hidden="true">→</span></a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("missing local card action %s", want)
		}
	}
}

// VALIDATES: the homepage overview isolates external targets and keeps
// internal links relative before publication.
// PREVENTS: opening a new tab with access to the page that opened it.
func TestHomeFeatureOverviewSafeExternalLinks(t *testing.T) {
	overview := homeFeatureOverview(featureData{Cards: []featureCard{
		{Category: "automate", Title: "AI Tool Interfaces", Href: "features/ai-first/"},
		{Category: "secure", Title: "External evidence", Href: "https://example.test/evidence", External: true},
	}})
	for _, want := range []string{
		`<a href="https://example.test/evidence" target="_blank" rel="noopener">External evidence</a>`,
		`<a href="features/ai-first/">AI Tool Interfaces</a>`,
	} {
		if !strings.Contains(overview, want) {
			t.Errorf("homepage overview is missing %s", want)
		}
	}
}

// VALIDATES: a guide link resolves to an actual heading in a published
// document and a related task resolves through the task dictionary.
// PREVENTS: a missing heading passing because an example contains its HTML.
func TestFeatureGuideTargets(t *testing.T) {
	paths := dataPagePaths(t, nil)
	paths.Repository = declaredRepository(t, map[string]string{"filter": siteDeclaration("Filter", "complete", "supported")})
	writeArtifactFile(t, paths.Repository, "docs/guide/firewall.md",
		"# Firewall\n\n## Configure rules\n\n## Show rules\n\n```html\n<h2 id=\"missing\">Missing</h2>\n```\n")
	const valid = `{"sections":[{"id":"core"},{"id":"experimental"}],
		"tasks":{"inspect":{"href":"guides/firewall/#show-rules","label":"Inspect","desc":"Show the rules."}},
		"cards":[{"id":"filter","features":["filter"],"title":"Packet filter","category":"secure",
			"href":"guides/firewall/#configure-rules","related":["inspect"],"summary":"Filter traffic.",
			"aliases":["policy"],"bullets":["Match","Permit","Drop"]}]}`
	writeSourceData(t, paths, featuresDataFile, valid)
	if _, err := renderFeatures(paths); err != nil {
		t.Fatal(err)
	}
	mirror := readArtifact(t, paths.Output, "features/"+pageMirrorFile)
	for _, target := range []string{
		"[Configure and use](https://ze-software.net/release/master/guides/firewall/#configure-rules)",
		"[Inspect](https://ze-software.net/release/master/guides/firewall/#show-rules)",
	} {
		if !strings.Contains(mirror, target) {
			t.Errorf("feature mirror lost %s", target)
		}
	}
	for _, tc := range []struct{ name, old, replacement, message string }{
		{"primary heading", "#configure-rules", "#missing", `missing heading or anchor "missing"`},
		{"related heading", "#show-rules", "#missing", `missing heading or anchor "missing"`},
		{"unknown task", `["inspect"]`, `["unknown"]`, `unknown task "unknown"`},
		{"duplicate task", "#show-rules", "#configure-rules", `repeats link "guides/firewall/#configure-rules"`},
		{"unpublished", "guides/firewall/#configure-rules", "guides/absent/", `unpublished page "guides/absent/"`},
		{"no alias", `["policy"]`, "[]", "needs search aliases"},
		{"invalid ID", `"id":"filter"`, `"id":"Bad ID"`, "needs a lowercase, hyphen-separated id"},
		{"missing highlight", `,"Drop"`, "", "needs a summary and three highlights"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeSourceData(t, paths, featuresDataFile, strings.Replace(valid, tc.old, tc.replacement, 1))
			_, err := renderFeatures(paths)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("refusal = %v, want %q", err, tc.message)
			}
		})
	}
}

// TestFeaturesLinkTheCanonicalRoadmap checks the live feature inventory rather
// than a frozen pending-card list, and preserves every shipped capability.
func TestFeaturesLinkTheCanonicalRoadmap(t *testing.T) {
	root := repositoryRoot(t)
	paths := Paths{Repository: root, Source: filepath.Join(root, "website"), Output: t.TempDir()}
	if _, err := renderFeatures(paths); err != nil {
		t.Fatal(err)
	}
	data, err := loadFeatureData(paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, section := range data.Sections {
		switch section.ID {
		case featureSectionCore, featureSectionComplete, featureSectionPartial, featureSectionExperimental:
		default:
			t.Fatalf("feature data retains a separate backlog section %q", section.ID)
		}
	}
	page := readArtifact(t, paths.Output, featuresDest)
	mirror := readArtifact(t, paths.Output, "features/"+pageMirrorFile)
	for _, content := range []string{page, mirror} {
		if !strings.Contains(content, "project/roadmap/") {
			t.Error("features lost the link to the canonical release inventory")
		}
		if strings.Contains(content, "/plan/spec-") {
			t.Error("features still publishes a separate pending-spec list")
		}
	}
	for _, section := range data.Sections {
		for _, card := range section.Cards {
			if !strings.Contains(mirror, "### "+card.Title) {
				t.Errorf("the cutover omitted feature %q", card.Title)
			}
		}
	}
}

// VALIDATES: a card whose category is not one of the seven is refused by name.
//
// An unknown category renders a cat- class no stylesheet defines, so the card
// loses its color and its filter button with nothing to notice. The retired
// build refused the same input.
func TestAFeatureCardWithAnUnknownCategoryIsRefused(t *testing.T) {
	paths := featuresPaths(t)
	writeSourceData(t, paths, featuresDataFile, `{"sections":[
		{"id":"core","heading":"Core","lead":"Lead","note":null},
		{"id":"experimental","heading":"Experimental","lead":"Lead","note":null}],"cards":[
		{"category":"telepathy","features":["web-interface"],"title":"Mind Reading","href":"features/","external":false,"chips":[],"bullets":[]}]}`)

	_, err := renderFeatures(paths)
	if err == nil {
		t.Fatal("a card in an unknown category was published")
	}
	for _, named := range []string{"Mind Reading", "telepathy"} {
		if !strings.Contains(err.Error(), named) {
			t.Errorf("the refusal is %q, which does not name %q", err, named)
		}
	}
}

// VALIDATES: a data file with no core or no experimental section is refused,
// rather than publishing a feature count that means something else.
func TestFeaturesWithNoShippedSectionAreRefused(t *testing.T) {
	paths := featuresPaths(t)
	paths.Repository = declaredRepository(t, map[string]string{"web-interface": siteDeclaration("Web", "complete", "supported")})
	writeSourceData(t, paths, featuresDataFile, `{"sections":[
		{"id":"core","heading":"Core","lead":"Lead","note":null}],"cards":[
		{"id":"web","kind":"project","category":"operate","features":["web-interface"],"title":"Web","href":"project/activity/","aliases":["web"],"summary":"Web overview.","bullets":["One","Two","Three"]}]}`)

	_, err := renderFeatures(paths)
	if err == nil {
		t.Fatal("a file with no experimental section was published")
	}
	if !strings.Contains(err.Error(), "experimental") {
		t.Errorf("the refusal is %q, which does not name the missing section", err)
	}
}

// VALIDATES: three-section feature catalogs place Supported and Complete+Stub-backed
// cards in core, Complete+Experimental cards in complete, and Partial cards in
// partial, with two separate linked Scope+Level badges pointing at #term-* anchors.
func TestFeaturesThreeSectionsAndLinkedTerminologyBubbles(t *testing.T) {
	paths := featuresPaths(t)
	paths.Repository = declaredRepository(t, map[string]string{
		"sup":  siteDeclaration("Sup", "complete", "supported"),
		"stub": siteDeclaration("Stub", "complete", "stub-backed"),
		"comp": siteDeclaration("Comp", "complete", "experimental"),
		"part": siteDeclaration("Part", "partial", "experimental"),
	})
	writeSourceData(t, paths, featuresDataFile, `{"sections":[
		{"id":"core","heading":"First-release ready.","lead":"Lead.","note":"See [Supported](../reference/feature-status/#term-supported)."},
		{"id":"complete","heading":"Feature-complete.","lead":"Lead.","note":null},
		{"id":"partial","heading":"Partial.","lead":"Lead.","note":null}],"cards":[
		{"id":"supported-feature","kind":"project","category":"routing","features":["sup"],"title":"Supported Feature","href":"project/activity/","aliases":["supported-feature"],"summary":"Supported Feature overview.","bullets":["One","Two","Three"]},
		{"id":"stubbed-feature","kind":"project","category":"secure","features":["stub"],"title":"Stubbed Feature","href":"project/activity/","aliases":["stubbed-feature"],"summary":"Stubbed Feature overview.","bullets":["One","Two","Three"]},
		{"id":"complete-feature","kind":"project","category":"operate","features":["comp"],"title":"Complete Feature","href":"project/activity/","aliases":["complete-feature"],"summary":"Complete Feature overview.","bullets":["One","Two","Three"]},
		{"id":"partial-feature","kind":"project","category":"services","features":["part"],"title":"Partial Feature","href":"project/activity/","aliases":["partial-feature"],"summary":"Partial Feature overview.","bullets":["One","Two","Three"]}]}`)

	if _, err := renderFeatures(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, featuresDest)

	coreSection := sliceBetween(t, page, `<section id="core"`, `</section>`)
	completeSection := sliceBetween(t, page, `<section id="complete"`, `</section>`)
	partialSection := sliceBetween(t, page, `<section id="partial"`, `</section>`)

	for _, want := range []string{
		"Supported Feature",
		"Stubbed Feature",
		`<a href="../reference/feature-status/#term-supported">Supported</a>`,
		`<a class="fs-badge fs-badge-complete" href="../reference/feature-status/#term-complete" title="What Complete means">Complete</a> <a class="fs-badge fs-badge-supported" href="../reference/feature-status/#term-supported" title="What Supported means">Supported</a>`,
		`<a class="fs-badge fs-badge-complete" href="../reference/feature-status/#term-complete" title="What Complete means">Complete</a> <a class="fs-badge fs-badge-stub" href="../reference/feature-status/#term-stub-backed" title="What Stub-backed means">Stub-backed</a>`,
	} {
		if !strings.Contains(coreSection, want) {
			t.Errorf("core section lacks %s", want)
		}
	}
	if !strings.Contains(completeSection, "Complete Feature") ||
		!strings.Contains(completeSection, `<a class="fs-badge fs-badge-complete" href="../reference/feature-status/#term-complete" title="What Complete means">Complete</a> <a class="fs-badge fs-badge-experimental" href="../reference/feature-status/#term-experimental" title="What Experimental means">Experimental</a>`) {
		t.Errorf("complete section lacks Complete Feature or its two linked bubbles:\n%s", completeSection)
	}
	if !strings.Contains(partialSection, "Partial Feature") ||
		!strings.Contains(partialSection, `<a class="fs-badge fs-badge-partial" href="../reference/feature-status/#term-partial" title="What Partial means">Partial</a> <a class="fs-badge fs-badge-experimental" href="../reference/feature-status/#term-experimental" title="What Experimental means">Experimental</a>`) {
		t.Errorf("partial section lacks Partial Feature or its two linked bubbles:\n%s", partialSection)
	}
	if !strings.Contains(page, `<details class="feature-maturity-guide reveal">`) {
		t.Error("features page lacks collapsible terminology guide")
	}
}

// VALIDATES: the timeline sorts newest first and groups all of a month's
// milestones in one card.
//
// The method reads the rendered page: month dates must never rise, each month
// appears once, and every fixture landmark remains present.
func TestTheTimelineSortsNewestFirstAndGroupsByMonth(t *testing.T) {
	paths := milestonesPaths(t)

	if _, err := renderMilestones(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, milestonesDest)

	dates := betweenAll(page, `data-month="`, `"`)
	var data milestoneData
	if err := readSourceJSON(paths.Source, milestonesDataFile, &data); err != nil {
		t.Fatal(err)
	}
	wantMonths := make(map[string]bool)
	for _, item := range data.Milestones {
		wantMonths[item.Date[:7]] = true
	}
	if len(dates) != len(wantMonths) {
		t.Fatalf("the page carries %d monthly cards, want %d", len(dates), len(wantMonths))
	}
	seen := make(map[string]bool)
	for _, date := range dates {
		if seen[date] || !wantMonths[date] {
			t.Errorf("monthly card %q is duplicated or unexpected", date)
		}
		seen[date] = true
	}
	for index := 1; index < len(dates); index++ {
		if dates[index] > dates[index-1] {
			t.Errorf("month %d is dated %s, after the older %s", index, dates[index], dates[index-1])
		}
	}
	if strings.Contains(page, "data-latest-month") || strings.Contains(page, "Latest month") {
		t.Error("the timeline carries a redundant latest-month shortcut")
	}
	if points := strings.Count(page, `class="tl-title"`); points != len(data.Milestones) {
		t.Errorf("the cards carry %d key points, want all %d landmarks", points, len(data.Milestones))
	}
}

// VALIDATES: two milestones sharing one date keep the data file's own order, so
// a rebuild over an unchanged file publishes the same page.
func TestTwoMilestonesOnOneDateKeepTheFilesOrder(t *testing.T) {
	paths := milestonesPaths(t)
	writeSourceData(t, paths, milestonesDataFile, `{"intro":"Intro.","milestones":[
		{"date":"2026-03-02","title":"First of March","category":"operate","blog":"","blurb":"One."},
		{"date":"2026-01-05","title":"Older","category":"routing","blog":"","blurb":"Older."},
		{"date":"2026-03-02","title":"Second of March","category":"secure","blog":"","blurb":"Two."},
		{"date":"2026-03-01","title":"Earlier in March","category":"services","blog":"","blurb":"Earlier."}]}`)

	if _, err := renderMilestones(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, milestonesDest)

	titles := betweenAll(page, `<span class="tl-title">`, `</span>`)
	want := []string{"First of March", "Second of March", "Earlier in March", "Older"}
	if len(titles) != len(want) {
		t.Fatalf("the page lists %v, want %v", titles, want)
	}
	for index := range want {
		if titles[index] != want[index] {
			t.Fatalf("the page lists %v, want %v", titles, want)
		}
	}
}

// VALIDATES: each month has one concise card and its footer links every report,
// including a report with no landmark and a report spanning the next month.
func TestMonthlyMilestonesCombineKeyPointsAndAllReports(t *testing.T) {
	paths := milestonesPaths(t)
	writeSourceData(t, paths, milestonesDataFile, `{"intro":"Intro.","milestones":[
		{"date":"2026-05-04","title":"First capability","category":"routing","blog":"2026-05-04","blurb":"Long explanation that belongs in the report."},
		{"date":"2026-05-04","title":"Second capability","category":"operate","blog":"2026-05-04","blurb":"Another long explanation."}]}`)
	for name, covers := range map[string]string{
		"2026-05-04.md": "2026-05-04 .. 2026-05-10",
		"2026-05-11.md": "2026-05-11 .. 2026-05-17",
		"2026-05-25.md": "2026-05-25 .. 2026-06-14",
		"2026-06-01.md": "2026-06-01 .. 2026-06-07",
		"same-start.md": "2026-05-04 .. 2026-05-10",
	} {
		writeArtifactFile(t, paths.Source, changesSourceDirectory+"/"+name,
			"---\ncovers: "+covers+"\ntags: BGP\n---\n**Update**\nIntro.\n\n**Routing**\nDetails.\n")
	}
	if _, err := renderMilestones(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, milestonesDest)
	if count := strings.Count(page, `data-month="2026-05"`); count != 1 {
		t.Fatalf("May has %d cards, want one", count)
	}
	start := strings.Index(page, `data-month="2026-05"`)
	end := strings.Index(page[start:], "</article>")
	if end < 0 {
		t.Fatal("May has no complete monthly article")
	}
	card := page[start : start+end]
	footer := strings.Index(card, `<footer class="tl-reports">`)
	if footer < 0 {
		t.Fatal("May has no report footer")
	}
	for _, title := range []string{"First capability", "Second capability"} {
		if at := strings.Index(card, title); at < 0 || at >= footer {
			t.Errorf("key point %q is missing above the footer", title)
		}
	}
	previous := -1
	for _, slug := range []string{"2026-05-25", "2026-05-11", "2026-05-04"} {
		link := `href="../changes/` + slug + `/"`
		if count := strings.Count(card[footer:], link); count != 1 {
			t.Errorf("May footer carries %d links to %s, want one", count, slug)
		}
		at := strings.Index(card[footer:], link)
		if at <= previous {
			t.Errorf("May report %s is out of newest-first order", slug)
		}
		previous = at
	}
	if strings.Contains(card, "2026-06-01/") {
		t.Error("a June report appears in May")
	}
	if !strings.Contains(page, `data-month="2026-06"`) {
		t.Error("the month with reports but no new landmark has no card")
	}
	mirror := readArtifact(t, paths.Output, "project/milestones/"+pageMirrorFile)
	for _, text := range []string{"First capability", "Second capability", "../changes/2026-05-11/", "../changes/2026-05-25/", "No milestone recorded for this month."} {
		if !strings.Contains(mirror, text) {
			t.Errorf("the Markdown mirror is missing %q", text)
		}
	}
	for _, text := range []string{"Long explanation that belongs in the report.", "Another long explanation."} {
		if strings.Contains(page, text) || strings.Contains(mirror, text) {
			t.Errorf("the monthly overview carries long report prose %q", text)
		}
	}
}

// VALIDATES: a report the monthly footer cannot parse stops publication and
// names its source, instead of publishing an incomplete report list.
func TestMonthlyMilestonesRefuseAnInvalidReport(t *testing.T) {
	paths := milestonesPaths(t)
	writeArtifactFile(t, paths.Source, changesSourceDirectory+"/invalid.md",
		"---\ncovers: invalid\ntags: BGP\n---\n**Update**\nIntro.\n\n**Routing**\nDetails.\n")
	if _, err := renderMilestones(paths); err == nil || !strings.Contains(err.Error(), "invalid.md") {
		t.Fatalf("invalid report publication answers %v, want refusal naming invalid.md", err)
	}
}

// VALIDATES: the monthly timeline retains page chrome and every landmark's
// title and category in HTML and Markdown, with full prose left in its reports.
func TestTheTimelineRetainsLandmarksAndPageChrome(t *testing.T) {
	paths := milestonesPaths(t)

	routes, err := renderMilestones(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0] != "/project/milestones/" {
		t.Fatalf("the producer claimed %v, want [/project/milestones/]", routes)
	}

	page := readArtifact(t, paths.Output, milestonesDest)
	for _, chrome := range []string{
		"<title>Milestones - Ze</title>",
		`<link rel="canonical" href="https://ze-software.net/project/milestones/" />`,
		`<link rel="stylesheet" href="../../assets/site.css" />`,
		`<main id="top" class="has-page-sidebar" tabindex="-1">`,
		`<section class="tl-overview" aria-labelledby="milestones-title">`,
		`<h1 id="milestones-title">Milestones</h1>`,
		`<section class="tl-timeline reveal" aria-label="Milestone timeline">`,
		".tl-month-title {",
		`<aside class="page-sidebar" aria-label="Related page links">`,
		"<footer>",
	} {
		if !strings.Contains(page, chrome) {
			t.Errorf("the timeline is missing %q", chrome)
		}
	}

	var data milestoneData
	if err := readSourceJSON(paths.Source, milestonesDataFile, &data); err != nil {
		t.Fatal(err)
	}
	mirror := readArtifact(t, paths.Output, "project/milestones/"+pageMirrorFile)
	if !strings.Contains(visibleText(mainContent(t, page)), data.Intro) || !strings.Contains(mirror, data.Intro) {
		t.Error("the timeline drops its source introduction")
	}
	for _, item := range data.Milestones {
		point := `<li class="tl-item cat-` + item.Category + `" data-cat="` + item.Category + `"><span class="tl-title">` + item.Title + `</span>`
		if !strings.Contains(page, point) {
			t.Errorf("the HTML drops the title or category of %q", item.Title)
		}
		want := "- " + item.Title + " (" + strings.ToLower(categoryLabel(item.Category)) + ")"
		if !strings.Contains(mirror, want) {
			t.Errorf("the Markdown drops %q", want)
		}
		if strings.Contains(page, item.Blurb) || strings.Contains(mirror, item.Blurb) {
			t.Errorf("the key-point overview repeats the long blurb for %q", item.Title)
		}
		if item.Blog != "" {
			link := "../changes/" + item.Blog + "/"
			if !strings.Contains(page, link) || !strings.Contains(mirror, link) {
				t.Errorf("the timeline drops the report for %q", item.Title)
			}
		}
	}
}

// VALIDATES: the talks listing sorts newest first, and reads as the published
// listing with a byte-identical mirror.
func TestTheTalksListingReadsAsThePublishedListing(t *testing.T) {
	paths := talksPaths(t)

	routes, err := renderTalkIndex(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0] != "/talks/" {
		t.Fatalf("the producer claimed %v, want [/talks/]", routes)
	}

	page := readArtifact(t, paths.Output, talksDest)
	for _, chrome := range []string{
		"<title>Talks - Ze</title>",
		`<link rel="canonical" href="https://ze-software.net/talks/" />`,
		`<link rel="stylesheet" href="../assets/site.css" />`,
		`<main id="top" tabindex="-1">`,
		`<section id="talks" aria-labelledby="talks-title">`,
		`<h1 id="talks-title">Talks and presentations.</h1>`,
		"<footer>",
	} {
		if !strings.Contains(page, chrome) {
			t.Errorf("the talks listing is missing %q", chrome)
		}
	}
	if strings.Contains(page, "page-sidebar") {
		t.Error("the talks listing carries a sidebar the published page has not")
	}

	got := visibleText(mainContent(t, page))
	want := visibleText(readFixture(t, "published-talks-body.html"))
	if got != want {
		t.Errorf("the talks listing reads as\n  %q\nthe published listing reads as\n  %q", got, want)
	}

	mirror := readArtifact(t, paths.Output, "talks/"+pageMirrorFile)
	if mirror != readFixture(t, "published-talks.md") {
		t.Errorf("the mirror is\n%q\nthe published mirror is\n%q",
			mirror, readFixture(t, "published-talks.md"))
	}
}

// VALIDATES: the talks listing is written newest first whatever order the data
// file states, and the file's order alone would publish the older talk first.
func TestTheTalksListingSortsNewestFirst(t *testing.T) {
	paths := talksPaths(t)
	writeSourceData(t, paths, talksDataFile, `{"talks":[
		{"slug":"oldest","venue":"First Venue","title":"Oldest","date":"2025-01-05"},
		{"slug":"newest","venue":"Third Venue","title":"Newest","date":"2026-09-01"},
		{"slug":"middle","venue":"Second Venue","title":"Middle","date":"2026-02-02"}]}`)

	if _, err := renderTalkIndex(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, talksDest)

	venues := betweenAll(page, "<h3>", "</h3>")
	want := []string{"Third Venue", "Second Venue", "First Venue"}
	if len(venues) != len(want) {
		t.Fatalf("the listing names %v, want %v", venues, want)
	}
	for index := range want {
		if venues[index] != want[index] {
			t.Fatalf("the listing names %v, want %v", venues, want)
		}
	}
}

// VALIDATES: the talks producer writes the listing page and its mirror, and
// nothing under a talk's own directory.
//
// The asymmetry is load-bearing: the retired build regenerated talks/index.html
// and froze every other talks/ path, so an authored deck survives a build
// untouched. refreshTalks owns the decks; this producer must not reach them.
func TestTheTalksProducerLeavesTheDecksAlone(t *testing.T) {
	paths := talksPaths(t)

	deck := filepath.Join(paths.Output, "talks", "linx-2026-06")
	if err := os.MkdirAll(deck, 0o755); err != nil {
		t.Fatal(err)
	}
	authored := "<html><body>the authored deck</body></html>\n"
	for _, name := range []string{"index.html", "index-inlined.html", pageMirrorFile} {
		if err := os.WriteFile(filepath.Join(deck, name), []byte(authored), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := renderTalkIndex(paths); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"index.html", "index-inlined.html", pageMirrorFile} {
		content := readArtifact(t, paths.Output, "talks/linx-2026-06/"+name)
		if content != authored {
			t.Errorf("the producer rewrote the deck's %s:\n%s", name, content)
		}
	}
	written := publishedFiles(t, filepath.Join(paths.Output, "talks"))
	want := []string{"index.html", "index.md", "linx-2026-06/index-inlined.html",
		"linx-2026-06/index.html", "linx-2026-06/index.md"}
	if strings.Join(written, " ") != strings.Join(want, " ") {
		t.Errorf("the talks directory holds %v, want %v", written, want)
	}
}

// VALIDATES: a talk with no date is refused by name rather than sorted to the
// end of the listing with an empty date line.
func TestATalkWithNoDateIsRefused(t *testing.T) {
	paths := talksPaths(t)
	writeSourceData(t, paths, talksDataFile,
		`{"talks":[{"slug":"undated","venue":"Somewhere","title":"Undated","date":""}]}`)

	_, err := renderTalkIndex(paths)
	if err == nil {
		t.Fatal("a talk with no date was published")
	}
	if !strings.Contains(err.Error(), "Undated") {
		t.Errorf("the refusal is %q, which does not name the talk", err)
	}
}

// VALIDATES: the four data pages together claim four routes, each of them one
// the site publishes, and no route twice.
//
// The claims are collected by RUNNING the producers into one artifact rather
// than from a list a test states, because a producer answers what it wrote. A
// route two of them wrote would appear twice here and the check below is what
// the coverage arithmetic would otherwise be the first to see, at phase 10.
func TestTheDataPagesClaimEachPublishedRouteOnce(t *testing.T) {
	published := make(map[string]bool)
	for _, route := range publishedArtifactRoutes(t) {
		published[route] = true
	}

	paths := dataPagePaths(t, map[string]string{
		featuresDataFile:     "published-features.json",
		milestonesDataFile:   "published-milestones.json",
		talksDataFile:        "published-talks.json",
		dependenciesDataFile: "published-dependencies.json",
	})
	repository := t.TempDir()
	copyFixture(t, filepath.Join("testdata", "published-go.mod"), filepath.Join(repository, "go.mod"))
	// The published cards name real feature ids, and the features producer
	// derives each card's state from their declarations.
	copyFeatureInputs(t, paths.Source, repository, nil)
	paths.Repository = repository

	writers := make(map[string][]string)
	for _, producer := range []Producer{
		{Name: featuresDirectory, Render: renderFeatures},
		{Name: "milestones", Render: renderMilestones},
		{Name: talksDirectory, Render: renderTalkIndex},
		{Name: dependenciesDirectory, Render: renderDependencies},
	} {
		routes, err := producer.Render(paths)
		if err != nil {
			t.Fatalf("producer %s: %v", producer.Name, err)
		}
		for _, route := range routes {
			writers[route] = append(writers[route], producer.Name)
		}
	}

	if len(writers) != 4 {
		t.Fatalf("the data pages claim %d routes, want 4: %v", len(writers), writers)
	}
	for route, names := range writers {
		if len(names) != 1 {
			t.Errorf("%s is written by %v, and exactly one producer may write a route", route, names)
		}
		if !published[route] {
			t.Errorf("the data pages claim %s, which the published site has not", route)
		}
	}
	t.Logf("the data pages claim %d of the %d published routes, leaving %d",
		len(writers), len(published), len(published)-len(writers))
}

// betweenAll answers every substring between one opening and closing marker, in
// the order they appear.
func betweenAll(text, opening, closing string) []string {
	var found []string
	rest := text
	for {
		start := strings.Index(rest, opening)
		if start < 0 {
			return found
		}
		rest = rest[start+len(opening):]
		end := strings.Index(rest, closing)
		if end < 0 {
			return found
		}
		found = append(found, rest[:end])
		rest = rest[end:]
	}
}

// publishedFiles answers every file under one directory, as slash-separated
// paths relative to it, sorted.
func publishedFiles(t *testing.T, directory string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(directory, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		found = append(found, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// VALIDATES: every remaining refusal a data page carries, each named by the
// thing it refuses.
//
// A guard with no test is a guard nobody has run. Each case here states one
// malformed data file and asserts that the producer refuses it and says which
// input is wrong, because a build that stops without naming the file leaves an
// author reading the renderer.
func TestAMalformedDataFileIsRefusedByName(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		content string
		render  func(Paths) ([]string, error)
		names   string
	}{
		{
			name:    "a section with no id",
			file:    featuresDataFile,
			content: `{"sections":[{"id":"","heading":"H","lead":"L","note":null}],"cards":[]}`,
			render:  renderFeatures,
			names:   "no id",
		},
		{
			name: "two sections sharing an id",
			file: featuresDataFile,
			content: `{"sections":[
				{"id":"core","heading":"H","lead":"L","note":null},
				{"id":"core","heading":"H","lead":"L","note":null}],"cards":[]}`,
			render: renderFeatures,
			names:  `two "core" sections`,
		},
		{
			name:    "a card that links nowhere",
			file:    featuresDataFile,
			content: `{"sections":[{"id":"core","heading":"H","lead":"L","note":null},{"id":"experimental"}],"cards":[{"category":"operate","features":["web-interface"],"title":"Linkless","href":"","external":false,"chips":[],"bullets":[]}]}`,
			render:  renderFeatures,
			names:   "Linkless",
		},
		{
			name:    "a card that types its own status",
			file:    featuresDataFile,
			content: `{"sections":[{"id":"core","heading":"H","lead":"L","note":null},{"id":"experimental"}],"cards":[{"category":"operate","features":["web-interface"],"status":"almost","title":"Almost","href":"features/","external":false,"chips":[],"bullets":[]}]}`,
			render:  renderFeatures,
			names:   `"status"`,
		},
		{
			name:    "a timeline with no lead",
			file:    milestonesDataFile,
			content: `{"intro":"","milestones":[]}`,
			render:  renderMilestones,
			names:   "no intro",
		},
		{
			name:    "a milestone in an unknown category",
			file:    milestonesDataFile,
			content: `{"intro":"Intro.","milestones":[{"date":"2026-01-01","title":"Odd","category":"telepathy","blog":"","blurb":"B."}]}`,
			render:  renderMilestones,
			names:   "telepathy",
		},
		{
			name:    "a milestone with an unparseable date",
			file:    milestonesDataFile,
			content: `{"intro":"Intro.","milestones":[{"date":"the fifth","title":"Undated","category":"operate","blog":"","blurb":"B."}]}`,
			render:  renderMilestones,
			names:   "Undated",
		},
		{
			name:    "a talk with no slug",
			file:    talksDataFile,
			content: `{"talks":[{"slug":"","venue":"Venue","title":"Title","date":"2026-01-01"}]}`,
			render:  renderTalkIndex,
			names:   "slug",
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			paths := dataPagePaths(t, map[string]string{
				featuresDataFile:   "published-features.json",
				milestonesDataFile: "published-milestones.json",
				talksDataFile:      "published-talks.json",
			})
			writeSourceData(t, paths, test.file, test.content)

			_, err := test.render(paths)
			if err == nil {
				t.Fatalf("%s was published", test.name)
			}
			if !strings.Contains(err.Error(), test.names) {
				t.Errorf("the refusal is %q, which does not name %q", err, test.names)
			}
		})
	}
}

// VALIDATES: a data file that is not JSON is refused with the decoder's own
// complaint, named against the file it read.
//
// The assertion is on the decoder's error type rather than on a phrase, because
// every later guard also names data/features.json: a test that only looked for
// the file name would pass with the decode error swallowed.
func TestADataFileThatIsNotJSONIsRefused(t *testing.T) {
	paths := featuresPaths(t)
	writeSourceData(t, paths, featuresDataFile, "not json at all\n")

	_, err := renderFeatures(paths)
	if err == nil {
		t.Fatal("a data file that is not JSON was published")
	}
	if _, decoded := errors.AsType[*json.SyntaxError](err); !decoded {
		t.Errorf("the refusal is %q, which does not carry the decoder's own complaint", err)
	}
	if !strings.Contains(err.Error(), "data/"+featuresDataFile) {
		t.Errorf("the refusal is %q, which does not name the file it read", err)
	}
}

// siteDeclaration is a features/<id>.md the site tests state the maturity of.
// It parses; whether its evidence holds is `./le feature check`'s question,
// not the site's.
func siteDeclaration(name, scope, level string) string {
	text := "# " + name + "\n\n## Meta\n\n| Field | Value |\n|-------|-------|\n" +
		"| Name | " + name + " |\n| Kind | daemon |\n| Scope | " + scope + " |\n"
	if level != "" {
		text += "| Level | " + level + " |\n| Components | internal/x |\n"
	}
	if scope == "partial" {
		text += "| Scope gaps | the rest |\n"
	}
	return text + "\n## Description\n\n" + name + " does its job.\n"
}

// declaredRepository writes a repository root whose features/ holds the given
// declarations, keyed by id.
func declaredRepository(t *testing.T, declarations map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for id, text := range declarations {
		writeArtifactFile(t, root, "features/"+id+".md", text)
	}
	return root
}

// copyFeatureInputs keeps the 52-card historical sample self-contained.
// Each declaration used by the sample retains its actual maturity. The
// homepage needs only the headings, while the full catalog exercises the guides.
func copyFeatureInputs(t *testing.T, source, target string, outlines map[string]string) {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	var data featureData
	if err := readSourceJSON(source, featuresDataFile, &data); err != nil {
		t.Fatal(err)
	}
	files := make(map[string]bool)
	pages := make(map[string]bool)
	for index := range data.Cards {
		card := &data.Cards[index]
		for _, id := range card.Features {
			files["features/"+id+".md"] = true
		}
		directory, _, _ := strings.Cut(card.Href, "#")
		pages[directory] = true
	}
	for _, task := range data.Tasks {
		directory, _, _ := strings.Cut(task.Href, "#")
		pages[directory] = true
	}
	manifest, err := docsProducerPages()
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range manifest {
		directory := normalizePageKey(page.Dest)
		if !pages[directory] {
			continue
		}
		if outlines != nil {
			writeFixtureFile(t, filepath.Join(target, page.Source), "# Guide\n\n"+outlines[directory]+"\n")
			continue
		}
		files[page.Source] = true
	}
	for file := range files {
		copyFixture(t, filepath.Join(root, file), filepath.Join(target, file))
	}
}

// VALIDATES: a card's section, border class, filter attribute, and linked Scope
// + Level bubbles are derived strictly from the features/*.md declarations it
// names: complete+supported or complete+stub-backed sit in core, complete+experimental
// sits in complete (solid), and any partial/future mix sits in partial (dashed).
// A card naming an unknown id, only future features, or nothing is refused by
// name, and so is a card that still types its own status (AC-18, AC-19).
func TestFeaturesProducerDerivesCardState(t *testing.T) {
	paths := featuresPaths(t)
	paths.Repository = declaredRepository(t, map[string]string{
		"solid":   siteDeclaration("Solid", "complete", "supported"),
		"stub":    siteDeclaration("Stub", "complete", "stub-backed"),
		"comp":    siteDeclaration("Comp", "complete", "experimental"),
		"partial": siteDeclaration("Partial", "partial", "supported"),
		"later":   siteDeclaration("Later", "future", ""),
	})
	cards := func(list string) string {
		return `{"sections":[{"id":"core","heading":"Core","lead":"L"},` +
			`{"id":"complete","heading":"Complete","lead":"L"},` +
			`{"id":"partial","heading":"Partial","lead":"L"}],"cards":[` + list + `]}`
	}
	writeSourceData(t, paths, featuresDataFile, cards(
		`{"id":"complete-card","kind":"project","category":"operate","features":["comp"],"title":"Complete card","href":"project/activity/","aliases":["complete-card"],"summary":"Complete card overview.","bullets":["One","Two","Three"]},
		{"id":"solid-card","kind":"project","category":"routing","features":["solid"],"title":"Solid card","href":"project/activity/","aliases":["solid-card"],"summary":"Solid card overview.","bullets":["One","Two","Three"]},
		{"id":"stub-card","kind":"project","category":"automate","features":["stub"],"title":"Stub card","href":"project/activity/","aliases":["stub-card"],"summary":"Stub card overview.","bullets":["One","Two","Three"]},
		{"id":"mixed-card","kind":"project","category":"secure","features":["solid","partial"],"title":"Mixed card","href":"project/activity/","aliases":["mixed-card"],"summary":"Mixed card overview.","bullets":["One","Two","Three"]},
		{"id":"planned-part","kind":"project","category":"observe","features":["solid","later"],"title":"Planned part","href":"project/activity/","aliases":["planned-part"],"summary":"Planned part overview.","bullets":["One","Two","Three"]}`))

	if _, err := renderFeatures(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, featuresDest)
	core := strings.Index(page, `<section id="core"`)
	completeSec := strings.Index(page, `<section id="complete"`)
	partialSec := strings.Index(page, `<section id="partial"`)
	if core < 0 || completeSec < core || partialSec < completeSec {
		t.Fatalf("the page does not carry core, complete, then partial:\n%s", page)
	}
	expectations := map[string]struct {
		sectionStart, sectionEnd int
		maturity, class          string
		scopeBadge, levelBadge   string
		forbidden                string
	}{
		"Solid card":    {core, completeSec, "supported", "", `href="../reference/feature-status/#term-complete"`, `href="../reference/feature-status/#term-supported"`, `href="../reference/feature-status/#term-experimental"`},
		"Stub card":     {core, completeSec, "stub-backed", "", `href="../reference/feature-status/#term-complete"`, `href="../reference/feature-status/#term-stub-backed"`, `href="../reference/feature-status/#term-experimental"`},
		"Complete card": {completeSec, partialSec, "complete", "feature-card complete", `href="../reference/feature-status/#term-complete"`, `href="../reference/feature-status/#term-experimental"`, `feature-card partial`},
		"Mixed card":    {partialSec, len(page), "partial", "feature-card partial", `href="../reference/feature-status/#term-partial"`, `href="../reference/feature-status/#term-experimental"`, `href="../reference/feature-status/#term-supported"`},
		"Planned part":  {partialSec, len(page), "partial", "feature-card partial", `href="../reference/feature-status/#term-partial"`, `href="../reference/feature-status/#term-experimental"`, `href="../reference/feature-status/#term-supported"`},
	}
	for title, want := range expectations {
		at := strings.Index(page, "<h3>"+title+"</h3>")
		if at < 0 {
			t.Fatalf("the page carries no card %q", title)
		}
		if at < want.sectionStart || at > want.sectionEnd {
			t.Errorf("%q sits in the wrong section (at %d, want [%d,%d])", title, at, want.sectionStart, want.sectionEnd)
		}
		opening := strings.LastIndex(page[:at], "<article")
		closing := strings.Index(page[at:], "</article>")
		if opening < 0 || closing < 0 {
			t.Fatalf("card %q has no enclosing article", title)
		}
		article := page[opening : at+closing]
		if want.class != "" {
			if !strings.Contains(article, want.class) {
				t.Errorf("%q lacks class %q: %s", title, want.class, article)
			}
		} else if strings.Contains(article, "feature-card partial") || strings.Contains(article, "feature-card complete") {
			t.Errorf("%q carries unexpected non-core border class: %s", title, article)
		}
		if strings.Contains(article, want.forbidden) {
			t.Errorf("%q carries forbidden markup %q: %s", title, want.forbidden, article)
		}
		for _, markup := range []string{`data-maturity="` + want.maturity + `"`, want.scopeBadge, want.levelBadge} {
			if !strings.Contains(article, markup) {
				t.Errorf("%q lacks %s: %s", title, markup, article)
			}
		}
	}
	for _, control := range []string{`id="feature-search"`, `id="feature-maturity"`,
		`id="feature-filter-status"`, `data-reset-features`, `id="feature-empty"`} {
		if !strings.Contains(page, control) {
			t.Errorf("the feature catalog has no %s control", control)
		}
	}
	mirror := readArtifact(t, paths.Output, "features/"+pageMirrorFile)
	for _, line := range []string{
		"### Solid card\n\nSolid card overview.\n\n*routing / Supported*",
		"### Stub card\n\nStub card overview.\n\n*automate / Complete · Stub-backed*",
		"### Complete card\n\nComplete card overview.\n\n*operate / Complete · Experimental*",
		"### Mixed card\n\nMixed card overview.\n\n*secure / Partial · Experimental*",
	} {
		if !strings.Contains(mirror, line) {
			t.Errorf("the mirror is missing %q", line)
		}
	}

	for _, refusal := range []struct{ list, says string }{
		{`{"id":"unknown","kind":"project","category":"operate","features":["unicorn"],"title":"Unknown","href":"project/activity/","aliases":["unknown"],"summary":"Unknown overview.","bullets":["One","Two","Three"]}`, "unicorn"},
		{`{"id":"only-later","kind":"project","category":"operate","features":["later"],"title":"Only later","href":"project/activity/","aliases":["only-later"],"summary":"Only later overview.","bullets":["One","Two","Three"]}`, "only future or rejected"},
		{`{"id":"nothing","kind":"project","category":"operate","title":"Nothing","href":"project/activity/","aliases":["nothing"],"summary":"Nothing overview.","bullets":["One","Two","Three"]}`, "names no feature"},
		{`{"category":"operate","features":["solid"],"status":"","title":"Typed","href":"features/"}`, `"status"`},
	} {
		writeSourceData(t, paths, featuresDataFile, cards(refusal.list))
		_, err := renderFeatures(paths)
		if err == nil {
			t.Errorf("%s was published", refusal.list)
			continue
		}
		if !strings.Contains(err.Error(), refusal.says) {
			t.Errorf("the refusal is %q, which does not name %q", err, refusal.says)
		}
	}
}
