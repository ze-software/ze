// Design: website/AI.md -- the home page shows its whole body, cut into slides
package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// frontTestPlan is a plan of one chapter that shows the named elements.
func frontTestPlan(names ...string) *frontPlan {
	return &frontPlan{Chapters: []frontChapter{{ID: "first", Title: "First", Slides: []frontSlide{{Name: "One", Shows: names}}}}}
}

// VALIDATES: a part of the page that no slide shows fails the build, by name.
// PREVENTS: a block added to the home page that disappears from the front page.
func TestFrontPlanRefusesWhatNoSlideShows(t *testing.T) {
	const shown = `<div class="site-home"><section id="a"><p>Shown</p><a href="x/">Shown too</a></section><style>p{}</style>`
	if err := frontTestPlan("#a").check(shown + "</div>"); err != nil {
		t.Fatalf("a page whose parts all stand on a slide is refused: %v", err)
	}
	for name, test := range map[string]struct{ markup, names string }{
		"text":            {`<p class="lead">A new note</p>`, "A new note"},
		"text in a block": {`<section><div>Deep</div></section>`, "Deep"},
		"hidden text":     {`<p hidden>Later</p>`, "Later"},
		"link":            {`<a href="new/"></a>`, "new/"},
		"button":          {`<button id="go"></button>`, "go"},
		"picture":         {`<img src="new.webp" alt="">`, "new.webp"},
		"canvas":          {`<div class="b"><canvas id="drawn"></canvas></div>`, "drawn"},
	} {
		t.Run(name, func(t *testing.T) {
			err := frontTestPlan("#a").check(shown + test.markup + "</div>")
			if err == nil {
				t.Fatal("accepted a part no slide shows")
			}
			if !strings.Contains(err.Error(), test.names) {
				t.Errorf("the refusal does not name %q: %v", test.names, err)
			}
		})
	}
}

// VALIDATES: each name in the plan finds one element, and an address of the
// page means one thing.
// PREVENTS: an empty slide, and a chapter address that opens another slide.
func TestFrontPlanRefusesABadPlan(t *testing.T) {
	const page = `<section id="a" class="x y"><i class="z" data-vis-file="../data/m.json"></i></section><section class="x"></section>`
	for _, name := range []string{"#a", ".y", "#a .z", `[data-vis-file$="/m.json"]`} {
		if err := frontTestPlan(name).check(page); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"", "#gone", ".x", ".z .y", "section", "#a > .z"} {
		if err := frontTestPlan(name).check(page); err == nil {
			t.Errorf("the name %q was accepted", name)
		}
	}
	same := frontTestPlan("#a")
	same.Chapters[0].ID = "a"
	twice := frontTestPlan("#a")
	twice.Chapters = append(twice.Chapters, twice.Chapters[0])
	empty := frontTestPlan("#a")
	empty.Chapters[0].Slides = nil
	for name, plan := range map[string]*frontPlan{"an id the page has": same, "one id twice": twice, "no slide": empty, "no name": frontTestPlan()} {
		if err := plan.check(page); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, content := range map[string]string{
		"unknown field": `{"chapters":[{"id":"a","title":"A","slide":[]}]}`,
		"text after it": `{"chapters":[{"id":"a","title":"A"}]} {}`,
		"no chapter":    `{"source":"x"}`,
	} {
		if _, err := frontReadPlan([]byte(content)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// VALIDATES: the map comes with the classes its style needs, and its links
// lead to the use cases page.
// PREVENTS: an unstyled map, and links to sections the front page does not have.
func TestFrontCutMap(t *testing.T) {
	class, box, err := frontCutMap(`<div class="uses wide"><h1>No</h1><div class="map-box"><svg viewBox="0 0 1 1"><a href="#edge"><circle r="1"/></a></svg><a href="../x/">x</a></div><p>No</p></div>`, "../")
	if err != nil {
		t.Fatal(err)
	}
	if class != "uses wide" {
		t.Errorf("classes %q", class)
	}
	for _, want := range []string{`viewBox="0 0 1 1"`, `href="../use-cases/#edge"`, `href="../x/"`} {
		if !strings.Contains(box, want) {
			t.Errorf("the map lacks %s: %s", want, box)
		}
	}
	if strings.Contains(box, "No") {
		t.Errorf("the cut took more than the map: %s", box)
	}
	if _, _, err := frontCutMap("<p>No map</p>", ""); err == nil {
		t.Error("a page without a map was accepted")
	}
	repository := repositoryRoot(t)
	class, _, err = frontMapBox(Paths{Repository: repository, Source: filepath.Join(repository, "website")}, "../")
	if err != nil {
		t.Fatal(err)
	}
	if class == "" {
		t.Error("the checkout's own map comes without the class of its page")
	}
}

// VALIDATES: the published home page holds the whole body in its markup, so a
// reader without JavaScript and the Markdown mirror lose nothing.
// PREVENTS: a home page that asks search engines to pass it over, or that
// links the review area.
func TestFrontPageHoldsTheWholeBody(t *testing.T) {
	paths := homeFixture(t)
	home, err := homePageBody(paths)
	if err != nil {
		t.Fatal(err)
	}
	slots, err := frontSlots(paths, homeRoot)
	if err != nil {
		t.Fatal(err)
	}
	if slots[1] != home {
		t.Error("the page changes the body")
	}
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"page.css", "page.js"} {
		if _, err := os.Stat(filepath.Join(paths.Output, name)); err != nil {
			t.Error(err)
		}
	}
	page := readArtifact(t, paths.Output, homeDest)
	if strings.Contains(page, "noindex") || strings.Contains(page, previewDirectory) {
		t.Error("the page still reads as a page under review")
	}
	if !strings.Contains(page, `href="release/master/use-cases/#`) {
		t.Error("the map does not link the use cases")
	}
}

// VALIDATES: a block added to the home page stops the build
// until a slide shows it.
// PREVENTS: the loss Thomas found twice in the mockup.
func TestFrontPlanCoversTheHomeTemplate(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(repositoryRoot(t), "website", drawnSource, frontName+".json"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := frontReadPlan(content)
	if err != nil {
		t.Fatal(err)
	}
	paths := homeFixture(t)
	home, err := homePageBody(paths)
	if err != nil {
		t.Fatal(err)
	}
	page := home + `<section id="front-map"></section>`
	if err := plan.check(page); err != nil {
		t.Fatal(err)
	}
	for _, block := range []string{"index4-development-note", "vis-lead"} {
		lost := strings.Replace(page, block, "renamed", 1)
		if err := plan.check(lost); err == nil {
			t.Errorf("the plan still passes when %s is gone", block)
		}
	}
	added := strings.Replace(page, `<section id="inside-ze"`, `<p>A new block</p><section id="inside-ze"`, 1)
	if err := plan.check(added); err == nil || !strings.Contains(err.Error(), "A new block") {
		t.Errorf("a new block of the home page was not named: %v", err)
	}
}
