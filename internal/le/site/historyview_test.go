// Design: docs/architecture/site-facts.md -- one published copy of each value: a history file's view, its markers and their fill
// Related: historyview.go -- the markers and the fill these prove
// Related: home_release_test.go -- the countdown fixture these render
package site

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

var (
	// historyFilledElement matches a text marker once the fill wrote into it.
	historyFilledElement = regexp.MustCompile(`<span data-ze-history="([^"<>]+)">([^<]*)</span>`)
	// historyFilledAttribute matches an attribute marker and the attribute the
	// fill wrote into.
	historyFilledAttribute = regexp.MustCompile(` data-ze-history-([a-z][a-z-]*)="([^"<>:]+:[^"<>]+)" [a-z][a-z-]*="([^"]*)"`)
	// historyFamilyAttribute matches any attribute of the marker family.
	historyFamilyAttribute = regexp.MustCompile(` data-ze-history-[a-z-]+="[^"]*"`)
)

// historyOutsideTemplates answers a page without its row templates.
func historyOutsideTemplates(t *testing.T, markup string) string {
	t.Helper()
	segments, err := historySegments(markup)
	if err != nil {
		t.Fatal(err)
	}
	var outside strings.Builder
	for _, segment := range segments {
		if !segment.template {
			outside.WriteString(segment.text)
		}
	}
	return outside.String()
}

// historyPlain answers what a reader without JavaScript reads of a filled
// page: the row templates gone, each text marker replaced by the value inside
// it, and each attribute of the marker family removed, which leaves the
// attribute it filled.
func historyPlain(t *testing.T, markup string) string {
	t.Helper()
	plain := historyFilledElement.ReplaceAllString(historyOutsideTemplates(t, markup), "$2")
	return historyFamilyAttribute.ReplaceAllString(plain, "")
}

// publishedReleaseFixture publishes the hand-built countdown into a new
// artifact directory and answers the directory, the filled section and the
// unfilled markup the section was filled from.
func publishedReleaseFixture(t *testing.T) (output, section, markup string) {
	t.Helper()
	components, history, rows, after := releaseRenderFixture()
	output = t.TempDir()
	section, err := publishReleaseProgress(output, &components, &history, rows, after)
	if err != nil {
		t.Fatal(err)
	}
	return output, section, releaseMarkup(history.View, &components)
}

// VALIDATES: every value the build writes into the countdown, in a text
// marker and in a marked attribute, is the value the published
// data/release-history.json holds for that marker, and the section carries
// both kinds. A file changed after the build fills the same markup with the
// changed value, so the fill reads the file and never the values in memory.
// PREVENTS: the page's fallback being a second derivation that can disagree
// with the file site.js fills it from.
func TestTheCountdownFallbackIsThePublishedFilesValue(t *testing.T) {
	output, section, markup := publishedReleaseFixture(t)
	view, err := readHistoryView(output, releaseHistoryArtifact)
	if err != nil {
		t.Fatal(err)
	}
	filled := historyOutsideTemplates(t, section)
	texts := historyFilledElement.FindAllStringSubmatch(filled, -1)
	attributes := historyFilledAttribute.FindAllStringSubmatch(filled, -1)
	if len(texts) < 30 || len(attributes) < 10 {
		t.Fatalf("the countdown carries %d text markers and %d marked attributes, want every figure and every path marked", len(texts), len(attributes))
	}
	check := func(marker, shown string) {
		subject, field, _ := strings.Cut(html.UnescapeString(marker), ":")
		want, err := view.value(subject, field)
		if err != nil {
			t.Errorf("marker %s: %v", marker, err)
			return
		}
		if html.UnescapeString(shown) != want {
			t.Errorf("marker %s shows %q, and the published file holds %q", marker, shown, want)
		}
	}
	for _, match := range texts {
		check(match[1], match[2])
	}
	for _, match := range attributes {
		check(match[2], match[3])
	}

	path := filepath.Join(output, filepath.FromSlash(releaseHistoryArtifact))
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var published map[string]any
	if err := json.Unmarshal(content, &published); err != nil {
		t.Fatal(err)
	}
	countdown, held := published["view"].(map[string]any)["countdown"].(map[string]any)
	if !held {
		t.Fatal("the published file holds no view.countdown")
	}
	countdown["left"] = "731"
	changed, err := json.Marshal(published)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, path, string(changed))
	reread, err := readHistoryView(output, releaseHistoryArtifact)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reread.fillHTML(markup)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(historyPlain(t, again), `<p class="release-big">731</p>`) {
		t.Error("the headline did not follow the published file's changed value")
	}
}

// historyVisibleDigits answers each run of reader-visible text of a fragment
// that holds a digit outside a marker: text nodes, and the title and
// aria-label attributes a marker does not place.
func historyVisibleDigits(t *testing.T, fragment string) []string {
	t.Helper()
	document, err := xhtml.Parse(strings.NewReader(fragment))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	stack := []*xhtml.Node{document}
	for len(stack) != 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Type == xhtml.TextNode {
			if strings.ContainsAny(node.Data, "0123456789") {
				found = append(found, strings.TrimSpace(node.Data))
			}
			continue
		}
		if node.Type == xhtml.ElementNode {
			if figureMarked(node) {
				continue
			}
			for _, attribute := range node.Attr {
				if attribute.Key != "title" && attribute.Key != "aria-label" {
					continue
				}
				if historyPlacedAttribute(node, attribute.Key) {
					continue
				}
				if strings.ContainsAny(attribute.Val, "0123456789") {
					found = append(found, attribute.Key+"="+attribute.Val)
				}
			}
		}
		for child := node.LastChild; child != nil; child = child.PrevSibling {
			stack = append(stack, child)
		}
	}
	return found
}

// VALIDATES: the countdown section shows no digit outside a marker. Method:
// the filled section of the hand-built countdown, its row templates removed,
// is walked as a reader's browser parses it; a text node, a title or an
// aria-label holding a digit outside a data-ze-history marker is a figure the
// file cannot update. The same walk finds a figure written straight into the
// markup, which proves the walk can fail.
// PREVENTS: a count, a percentage or a date written into the page beside the
// file that holds it.
func TestNoCountdownDigitStandsOutsideAMarker(t *testing.T) {
	_, section, _ := publishedReleaseFixture(t)
	if found := historyVisibleDigits(t, historyOutsideTemplates(t, section)); len(found) != 0 {
		t.Errorf("the countdown shows digits outside a marker: %q", found)
	}
	planted := strings.Replace(section, "counting down</p>", "counting down since 1 October</p>", 1)
	if found := historyVisibleDigits(t, historyOutsideTemplates(t, planted)); len(found) != 1 {
		t.Errorf("a figure written into the eyebrow was found %d times, want once: %q", len(found), found)
	}
}

// historyTestView is a small view: a group, a list of two rows and a number.
func historyTestView() historyView {
	return historyView{artifact: "data/test-history.json", view: map[string]any{
		"card":  map[string]any{"left": "7", "count": float64(7)},
		"cells": []any{map[string]any{"name": "Alpha", "line": "M0,1 L2,3"}, map[string]any{"name": "Beta <b>", "line": ""}},
	}}
}

// VALIDATES: the fill writes a text marker's value as escaped text and an
// attribute marker's value into the attribute it names, accepts a list marker
// naming a list, and leaves a row template as written.
func TestTheHistoryFillWritesTextAttributesAndLeavesTemplates(t *testing.T) {
	page := `<ol` + historyListHTML("cells") + `><template><li` + historyAttributeHTML("d", "cells.#", "line") + `>` +
		historyValueHTML("cells.#", "name") + `</li></template>` +
		`<li` + historyAttributeHTML("d", "cells.1", "line") + `>` + historyValueHTML("cells.1", "name") + `</li>` +
		`<li` + historyAttributeHTML("d", "cells.0", "line") + `>` + historyValueHTML("cells.0", "name") + `</li></ol>` +
		`<p` + historyFileHTML("data/test-history.json") + `>` + historyValueHTML("card", "left") + `</p>`
	filled, err := historyTestView().fillHTML(page)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<template><li data-ze-history-d="cells.#:line" d=""><span data-ze-history="cells.#:name"></span></li></template>`,
		`<li data-ze-history-d="cells.1:line" d=""><span data-ze-history="cells.1:name">Beta &lt;b&gt;</span></li>`,
		`<li data-ze-history-d="cells.0:line" d="M0,1 L2,3"><span data-ze-history="cells.0:name">Alpha</span></li>`,
		`<span data-ze-history="card:left">7</span>`,
	} {
		if !strings.Contains(filled, want) {
			t.Errorf("the filled page lacks %s: %s", want, filled)
		}
	}
}

// VALIDATES: a marker of the family not written in the shape the fill reaches
// is refused, whichever form it takes, and the refusal shows the marker.
// PREVENTS: a marked element publishing without its file's value because the
// fill passed over it.
func TestAStrayHistoryMarkerIsRefused(t *testing.T) {
	for name, page := range map[string]string{
		"text marker with another attribute":      `<span class="big" data-ze-history="card:left"></span>`,
		"text marker before another attribute":    `<span data-ze-history="card:left" class="figure"></span>`,
		"text marker on another element":          `<strong data-ze-history="card:left"></strong>`,
		"text marker already holding text":        `<span data-ze-history="card:left">7</span>`,
		"attribute marker before another one":     `<path data-ze-history-d="cells.0:line" class="line" d="">`,
		"attribute marker naming another":         `<path data-ze-history-d="cells.0:line" title="">`,
		"attribute marker already holding":        `<path data-ze-history-d="cells.0:line" d="M0,0">`,
		"attribute marker named list":             `<ol data-ze-history-list="cells.0:line" list="">`,
		"attribute marker named file":             `<ol data-ze-history-file="cells.0:line" file="">`,
		"list marker naming a field":              `<ol data-ze-history-list="cells:name">`,
		"marker with no subject":                  `<span data-ze-history="left"></span>`,
		"attribute marker with no leading space":  `<path	data-ze-history-d="cells.0:line" d="">`,
		"text marker with no field after subject": `<span data-ze-history="card:"></span>`,
	} {
		_, err := historyTestView().fillHTML(page)
		if err == nil {
			t.Errorf("%s: %s was filled, want a refusal", name, page)
			continue
		}
		if !strings.Contains(err.Error(), "not in the shape the build fills") {
			t.Errorf("%s: the refusal does not say the marker is misshapen: %v", name, err)
		}
		if !strings.Contains(err.Error(), page) {
			t.Errorf("%s: the refusal does not show the marker %s: %v", name, page, err)
		}
	}
	if err := historyStrayMarker(`<script>querySelectorAll('[data-ze-history]')</script>`); err != nil {
		t.Errorf("a script naming the attribute in a selector was refused as a marker: %v", err)
	}
}

// VALIDATES: a well-formed marker the view cannot answer is refused by name,
// with the file: a subject or a field the view lacks, a row past the end of a
// list, a value that is not a string, a list marker naming a group, a row
// placeholder outside a template, and a template left open.
// PREVENTS: a marker publishing empty, or a number printed as Go formats it.
func TestAHistoryMarkerTheViewCannotAnswerIsRefused(t *testing.T) {
	for name, test := range map[string]struct{ page, want string }{
		"unknown subject":     {historyValueHTML("headline", "left"), `"headline"`},
		"unknown field":       {historyValueHTML("card", "right"), `"right"`},
		"row past the end":    {historyValueHTML("cells.2", "name"), "no row 2"},
		"not a string":        {historyValueHTML("card", "count"), "not a string"},
		"under a value":       {historyValueHTML("card.left.deep", "x"), "under a value"},
		"field of a value":    {historyValueHTML("card.left", "x"), "not a group of values"},
		"list naming a group": {`<ol` + historyListHTML("card") + `></ol>`, "not a list"},
		"placeholder outside": {historyValueHTML("cells.#", "name"), "index of a row"},
		"attribute unknown":   {`<path` + historyAttributeHTML("d", "cells.0", "area") + `>`, `"area"`},
		"template left open":  {`<ol><template>` + historyValueHTML("cells.#", "name") + `</ol>`, "never closes"},
		"template only shut":  {`<ol></template></ol>`, "closes without opening"},
	} {
		_, err := historyTestView().fillHTML(test.page)
		if err == nil {
			t.Errorf("%s: %s was filled, want a refusal", name, test.page)
			continue
		}
		if !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: the refusal does not say %s: %v", name, test.want, err)
		}
	}
}

// VALIDATES: a history file published without a view section is refused by
// name, so a page never fills from a file that holds no value for it.
func TestAHistoryFileWithoutAViewIsRefused(t *testing.T) {
	output := t.TempDir()
	writeFixtureFile(t, filepath.Join(output, "data", "test-history.json"), `{"days": []}`)
	if _, err := readHistoryView(output, "data/test-history.json"); err == nil || !strings.Contains(err.Error(), "without a view section") {
		t.Errorf("a file with no view was read (%v), want a refusal naming the missing view", err)
	}
}

// VALIDATES: the plain-figures guard reads an attribute a history marker
// places as marked, an unmarked title as prose, and skips a row template.
// PREVENTS: ./le site check refusing the countdown's own titles, or passing a
// figure written into a title beside them.
func TestThePlainFiguresGuardKnowsTheHistoryMarkers(t *testing.T) {
	figures := []publishedFigure{{Key: "tests.unit", Text: "23700", Unit: "tests"}}
	page := `<html><body><ol><template><li title="23700 tests"></li></template>` +
		`<li data-ze-history-title="cells.0:title" title="23700 tests"><span data-ze-history="cells.0:name">23700 tests</span></li>` +
		`<li title="23700 tests">plain</li></ol></body></html>`
	found, err := plainFigures("index.html", page, figures)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Errorf("the guard found %d plain figures, want the one unmarked title: %+v", len(found), found)
	}
}

// TestNoSecondFigureMarkerFamilyExists pins the owner ruling that the
// countdown's figures are placed by extending the data-ze-history markers, and
// that no generic figure marker is added beside them (website/AI.md, "Owner
// rulings").
//
// Method: it reads the site script and every Go source of this package that is
// not a test, and requires none to name a data-ze-fig marker; and it requires
// the script to fill the history markers it would otherwise replace.
// MUTATION: adding a data-ze-fig marker family to the page or the script turns
// it red.
func TestNoSecondFigureMarkerFamilyExists(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "website", "assets", "js", "site.js")
	sources, err := filepath.Glob(filepath.Join(root, "internal", "le", "site", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range append(sources, script) {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(content), "data-ze-fig") {
			t.Errorf("%s names a data-ze-fig marker: the history markers are extended, never doubled (owner ruling, website/AI.md)", path)
		}
		if path != script {
			continue
		}
		for _, want := range []string{`var historyMarker = "data-ze-history";`, "function fillHistoryViews(scope)", "fillHistoryViews(document);"} {
			if !strings.Contains(string(content), want) {
				t.Errorf("the site script lacks %s, so it does not fill the history markers", want)
			}
		}
	}
}
