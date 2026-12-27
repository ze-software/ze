// Design: website/AI.md -- the page under review shows all that today's home page shows
package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: a home page body moves down the site with every address it holds,
// and nothing else of it changes.
// PREVENTS: dead links, pictures and map data on the page under review, and
// in-page anchors that leave the page.
func TestFrontRebase(t *testing.T) {
	for _, test := range []struct{ name, body, want string }{
		{"link", `<a class="x" href="features/#routing">href="a/" in text</a>`, `<a class="x" href="../../features/#routing">href="a/" in text</a>`},
		{"picture and script", `<img src='a.svg' alt="b/c"/><script src="s.js?v=1">"src=a/"</script>`, `<img src='../../a.svg' alt="b/c"/><script src="../../s.js?v=1">"src=a/"</script>`},
		{"map data", `<div data-vis-file="data/map.json">`, `<div data-vis-file="../../data/map.json">`},
		{"data the script finds from the root", `<div data-ze-history-file="data/h.json">`, `<div data-ze-history-file="data/h.json">`},
		{"two in one tag", `<a href="x/" data-cast-src="y.cast">`, `<a href="../../x/" data-cast-src="../../y.cast">`},
		{"anchor", `<a href="#lab"><use href="#node"/></a>`, `<a href="#lab"><use href="#node"/></a>`},
		{"other places", `<a href="https://example.net/"></a><a href="//example.net/"></a><a href="/x/"></a><a href=""></a>`,
			`<a href="https://example.net/"></a><a href="//example.net/"></a><a href="/x/"></a><a href=""></a>`},
		{"without a script", `<noscript><a href="x/">y</a></noscript>`, `<noscript><a href="../../x/">y</a></noscript>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := frontRebase(test.body, "../../")
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Errorf("rebased to %s, want %s", got, test.want)
			}
		})
	}
}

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
	for _, want := range []string{`viewBox="0 0 1 1"`, `href="../tmp/preview/use-cases/#edge"`, `href="../x/"`} {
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

// frontFixture is the home page's test site with the checkout's own page
// under review. A test passes its own map, because the real one links pages
// this small site does not publish.
func frontFixture(t *testing.T) (paths Paths, page *previewPage) {
	t.Helper()
	paths = homeFixture(t)
	source := filepath.Join(repositoryRoot(t), "website", previewSource)
	for _, extension := range []string{".html", ".css", ".js", ".json"} {
		copyFixture(t, filepath.Join(source, frontPreviewName+extension),
			filepath.Join(paths.Source, previewSource, frontPreviewName+extension))
	}
	copyFixture(t, filepath.Join(source, frontMapPage+".css"), filepath.Join(paths.Source, previewSource, frontMapPage+".css"))
	for index := range previewPages {
		if previewPages[index].Name == frontPreviewName {
			return paths, &previewPages[index]
		}
	}
	t.Fatal("no page under review is named " + frontPreviewName)
	return paths, nil
}

// VALIDATES: the page under review holds the whole body of today's home page
// in its markup, so a reader without JavaScript loses nothing, and the
// checkout's own plan shows every part of it.
// PREVENTS: a second copy of the home page that falls behind the first.
func TestFrontPageHoldsTodaysHomePage(t *testing.T) {
	paths, page := frontFixture(t)
	writeArtifactFile(t, paths.Output, homeRFCSquaresFile, `{"rfcs":[]}`)
	root := pageRoot(page.dest())
	home, err := homePageBody(paths)
	if err != nil {
		t.Fatal(err)
	}
	slots, err := frontFill(paths, root, home, "map", "<p>Map</p>")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.ReplaceAll(slots[1], root, ""); got != home {
		t.Error("the body differs from today's home page by more than its addresses")
	}
	beside := filepath.Join(paths.Output, filepath.FromSlash(previewDirectory), frontPreviewName, filepath.FromSlash(homeRFCSquaresFile))
	if _, err := os.Stat(beside); err != nil {
		t.Errorf("home-visuals.js cannot fetch the squares from this page: %v", err)
	}
}

// VALIDATES: a block added to the home page stops the build of the page under
// review until a slide shows it.
// PREVENTS: the loss Thomas found twice in the mockup.
func TestFrontPlanCoversTheHomeTemplate(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(repositoryRoot(t), "website", previewSource, frontPreviewName+".json"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := frontReadPlan(content)
	if err != nil {
		t.Fatal(err)
	}
	paths, _ := frontFixture(t)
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
