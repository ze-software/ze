// Design: docs/architecture/site-facts.md -- a history file's view, filled into its markers by site.js
// Related: fill_test.go -- the fixture site, the browser and the snapshot fill this sits beside
package browsertest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// historyPath is the URL path of the history file the fixture page names.
const historyPath = "/data/release-history.json"

// historyPagePath is the fixture page, one level down so the file is fetched
// from the site root and not beside the page.
const historyPagePath = "/project/countdown.html"

// historyFixturePage is shaped like the homepage countdown the build writes
// (releaseMarkup, internal/le/site/home_release_view.go): a holder naming its
// file, text markers, attribute markers on a path and a title, a list of
// cells with its row template, and a list of days whose rows hold a list of
// specs. Every value is the word "fallback", so a value the script placed is
// told from one the build wrote.
const historyFixturePage = `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><title>fixture</title></head>
<body>
<div id="site-header-mount" data-header-src="../assets/header.html" data-site-root="../"></div>
<main>
<section id="release-progress" data-ze-history-file="data/release-history.json">
    <p class="release-big"><span data-ze-history="countdown:left">fallback</span></p>
    <svg viewBox="0 0 1000 100"><path class="release-trend-line" data-ze-history-d="trend:line" d="M0,0"></path></svg>
    <ol class="release-cells" data-ze-history-list="cells"><template><li class="release-cell" data-ze-history-title="cells.#:title" title=""><span class="release-cell-name"><span data-ze-history="cells.#:name"></span></span><svg viewBox="0 0 100 30"><path class="release-cell-line" data-ze-history-d="cells.#:line" d=""></path></svg></li></template>
        <li class="release-cell" data-ze-history-title="cells.0:title" title="fallback"><span class="release-cell-name"><span data-ze-history="cells.0:name">fallback</span></span><svg viewBox="0 0 100 30"><path class="release-cell-line" data-ze-history-d="cells.0:line" d="M0,0"></path></svg></li>
    </ol>
    <div class="release-log-body" data-ze-history-list="log"><template><h4><span data-ze-history="log.#:day"></span></h4><ul data-ze-history-list="log.#.specs"><template><li><span data-ze-history="log.#.specs.#:name"></span></li></template></ul></template>
        <h4><span data-ze-history="log.0:day">fallback</span></h4><ul data-ze-history-list="log.0.specs"><template><li><span data-ze-history="log.0.specs.#:name"></span></li></template><li><span data-ze-history="log.0.specs.0:name">fallback</span></li></ul>
    </div>
</section>
<p id="outside"><span data-ze-history="countdown:left">outside</span></p>
</main>
<script src="../assets/site.js" defer></script>
</body>
</html>
`

// historyFallback is what the fixture page shows before the script fills it,
// and what it must still show when the file cannot be read.
const historyFallback = `{"left":"fallback","trend":"M0,0","cells":[{"name":"fallback","title":"fallback","line":"M0,0"}],` +
	`"log":[{"day":"fallback","specs":["fallback"]}],"outside":"outside"}`

// readHistoryPage answers, as one JSON string, what the page shows in its
// marked elements: the headline, the trend's path, each cell in page order
// with its title and path, each day of the log with its specs, and the marker
// outside any holder.
const readHistoryPage = `(function () {
    function text(node) { return node ? node.textContent : "<missing>"; }
    var section = document.querySelector("#release-progress");
    function rows(list, selector) {
        return Array.prototype.filter.call(list.children, function (child) { return child.matches(selector); });
    }
    var log = section.querySelector(".release-log-body");
    return JSON.stringify({
        left: text(section.querySelector(".release-big")),
        trend: section.querySelector(".release-trend-line").getAttribute("d"),
        cells: rows(section.querySelector(".release-cells"), "li").map(function (cell) {
            return {name: text(cell.querySelector(".release-cell-name")), title: cell.getAttribute("title"),
                line: cell.querySelector(".release-cell-line").getAttribute("d")};
        }),
        log: rows(log, "h4").map(function (heading) {
            return {day: text(heading), specs: rows(heading.nextElementSibling, "li").map(text)};
        }),
        outside: text(document.querySelector("#outside"))
    });
})()`

// readHistoryState answers what the holder says it shows: "filled" from the
// file, "kept" from the last build, or nothing while the file is on its way.
const readHistoryState = `(document.querySelector("#release-progress").getAttribute("data-ze-history-state") || "")`

// historyVersion is one version of the history file's view and what the page
// must show once it has read it.
type historyVersion struct {
	view  map[string]any
	shown string
}

// historyVersions are two views of one countdown. The second changes the
// headline and the trend's path, puts Beta before Alpha and adds Gamma, and
// adds a day and a spec to the log.
func historyVersions() []historyVersion {
	cell := func(name, title, line string) map[string]any {
		return map[string]any{"name": name, "title": title, "line": line}
	}
	day := func(name string, specs ...string) map[string]any {
		rows := make([]any, 0, len(specs))
		for _, spec := range specs {
			rows = append(rows, map[string]any{"name": spec})
		}
		return map[string]any{"day": name, "specs": rows}
	}
	return []historyVersion{
		{
			view: map[string]any{
				"countdown": map[string]any{"left": "214"},
				"trend":     map[string]any{"line": "M0,8 L1000,40"},
				"cells":     []any{cell("Alpha", "Alpha: 1 closed", "M0,30 L100,20"), cell("Beta", "Beta: 2 closed", "M0,30 L100,2")},
				"log":       []any{day("2 October", "alpha-one")},
			},
			shown: `{"left":"214","trend":"M0,8 L1000,40","cells":[{"name":"Alpha","title":"Alpha: 1 closed","line":"M0,30 L100,20"},` +
				`{"name":"Beta","title":"Beta: 2 closed","line":"M0,30 L100,2"}],` +
				`"log":[{"day":"2 October","specs":["alpha-one"]}],"outside":"outside"}`,
		},
		{
			view: map[string]any{
				"countdown": map[string]any{"left": "209"},
				"trend":     map[string]any{"line": "M0,8 L500,40 L1000,61"},
				"cells": []any{cell("Beta", "Beta: 4 closed", "M0,30 L100,9"), cell("Alpha", "Alpha: 1 closed", "M0,30 L100,20"),
					cell("Gamma <b>", "Gamma: 0 closed", "")},
				"log": []any{day("3 October", "beta-three", "beta-four"), day("2 October", "alpha-one")},
			},
			shown: `{"left":"209","trend":"M0,8 L500,40 L1000,61","cells":[{"name":"Beta","title":"Beta: 4 closed","line":"M0,30 L100,9"},` +
				`{"name":"Alpha","title":"Alpha: 1 closed","line":"M0,30 L100,20"},{"name":"Gamma <b>","title":"Gamma: 0 closed","line":""}],` +
				`"log":[{"day":"3 October","specs":["beta-three","beta-four"]},{"day":"2 October","specs":["alpha-one"]}],"outside":"outside"}`,
		},
	}
}

// waitForHistory polls the page until it shows want, and fails with what the
// page shows when it never does.
func waitForHistory(ctx context.Context, t *testing.T, step, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		var err error
		got, err = chromedp.Run(ctx, chromedp.Evaluate[string](readHistoryPage))
		if err != nil {
			t.Fatalf("%s: read the marked elements: %v", step, err)
		}
		if got == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s: the marked elements never showed the file's view\n got: %s\nwant: %s", step, got, want)
}

// TestTheBrowserFillsAHistoryViewFromItsFile proves that site.js places the
// view of a history file into the markers of the element that names the file:
// text, an attribute (a path's d, a title), and the rows of a list in the
// file's order, a list inside a row included. After the file changes, a reload
// shows the new text, the new paths, the cells in their new order with the one
// that was added, and the longer log, with the file fetched once per load. A
// value holding markup is shown as text. A marker outside a holder is left
// alone. When the file cannot be read, or holds no view, the page keeps every
// value the build wrote.
//
// Method: serve the fixture site carrying the real site script, with a page
// shaped like the homepage countdown whose every fallback is the word
// "fallback"; load it in headless Chrome against two versions of the file,
// then against a file with no view, then with the file gone. For the last two
// the test waits
// until the holder says it kept the build's values, and requires the fallback
// untouched.
func TestTheBrowserFillsAHistoryViewFromItsFile(t *testing.T) {
	chrome := findChrome(t)

	dir := t.TempDir()
	writeFixtureSite(t, dir)
	pageFile := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(historyPagePath, "/")))
	historyFile := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(historyPath, "/")))
	for _, path := range []string{pageFile, historyFile} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create %s: %v", filepath.Dir(path), err)
		}
	}
	if err := os.WriteFile(pageFile, []byte(historyFixturePage), 0o644); err != nil {
		t.Fatalf("write the fixture page: %v", err)
	}

	var historyRequests atomic.Int64
	files := http.FileServer(http.Dir(dir))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == historyPath {
			historyRequests.Add(1)
		}
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	}))
	defer server.Close()

	options := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome))
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(t.Context(), options...)
	defer cancelAlloc()
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	defer cancelBrowser()
	ctx, cancelTimeout := context.WithTimeout(browserCtx, 60*time.Second)
	defer cancelTimeout()

	for index, version := range historyVersions() {
		body, err := json.Marshal(map[string]any{"quarter": "2026-10-01", "view": version.view})
		if err != nil {
			t.Fatalf("encode version %d of the history file: %v", index+1, err)
		}
		if err := os.WriteFile(historyFile, body, 0o644); err != nil {
			t.Fatalf("write the history file: %v", err)
		}
		historyRequests.Store(0)
		load := chromedp.Navigate(server.URL + historyPagePath)
		if index > 0 {
			load = chromedp.Reload()
		}
		if _, err := chromedp.Run(ctx, load); err != nil {
			t.Fatalf("load version %d: %v", index+1, err)
		}
		waitForHistory(ctx, t, "version "+string(rune('1'+index)), version.shown)
		if count := historyRequests.Load(); count != 1 {
			t.Errorf("version %d: %s fetched %d times in one page load, want once", index+1, historyPath, count)
		}
	}

	unreadable := []struct {
		name    string
		prepare func() error
	}{
		{"a file with no view", func() error { return os.WriteFile(historyFile, []byte(`{"quarter": "2026-10-01"}`), 0o644) }},
		{"a file that is gone", func() error { return os.Remove(historyFile) }},
	}
	for _, step := range unreadable {
		if err := step.prepare(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		historyRequests.Store(0)
		if _, err := chromedp.Run(ctx, chromedp.Reload()); err != nil {
			t.Fatalf("%s: reload: %v", step.name, err)
		}
		// The script marks the holder once it has decided, so the page is read
		// after the fill gave up and never while the file is still on its way.
		deadline := time.Now().Add(10 * time.Second)
		for {
			state, err := chromedp.Run(ctx, chromedp.Evaluate[string](readHistoryState))
			if err != nil {
				t.Fatalf("%s: read the holder's state: %v", step.name, err)
			}
			if state == "kept" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: the holder's state is %q, and never became kept", step.name, state)
			}
			time.Sleep(50 * time.Millisecond)
		}
		if count := historyRequests.Load(); count != 1 {
			t.Errorf("%s: %s fetched %d times in one page load, want once", step.name, historyPath, count)
		}
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](readHistoryPage))
		if err != nil {
			t.Fatalf("%s: read the marked elements: %v", step.name, err)
		}
		if got != historyFallback {
			t.Errorf("%s: the page did not keep the values the build wrote\n got: %s\nwant: %s", step.name, got, historyFallback)
		}
	}
}

// TestReleaseCellOverlayOpensOnInteraction validates that clicking a countdown
// cell opens #release-cell-popover with its summary, concrete capabilities list,
// known limits, verified coverage, and terminology link, and hides on Escape.
func TestReleaseCellOverlayOpensOnInteraction(t *testing.T) {
	chrome := findChrome(t)
	siteDir := t.TempDir()
	writeFixtureSite(t, siteDir)
	overlayFile := filepath.Join(siteDir, "project", "overlay.html")
	if err := os.MkdirAll(filepath.Dir(overlayFile), 0o755); err != nil {
		t.Fatalf("create overlay dir: %v", err)
	}
	const overlayPage = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>overlay</title></head>
<body>
<div id="site-header-mount" data-header-src="../assets/header.html" data-site-root="../"></div>
<main>
<section id="release-progress">
  <ol class="release-cells">
    <li class="release-cell" tabindex="0" style="--c: #4ea1ff" title="OSPF: 4 closed, 1 left"
        data-release-heading="OSPF (v2 and v3)"
        data-release-summary="Unified native OSPF engine."
        data-release-capabilities="OSPFv2 and OSPFv3&#10;Stub and NSSA areas"
        data-release-limitations="Single-ABR NSSA default is post-release."
        data-release-features="1 feature (partial scope) · 14 real-path tests · 8 interop scenarios"
        data-release-remaining="1 feature">
      <span class="release-cell-name">OSPF</span>
      <span class="release-cell-pct">80<small>%</small></span>
    </li>
  </ol>
</section>
</main>
<script src="../assets/site.js" defer></script>
</body></html>`
	if err := os.WriteFile(overlayFile, []byte(overlayPage), 0o644); err != nil {
		t.Fatalf("write overlay page: %v", err)
	}
	server := httptest.NewServer(http.FileServer(http.Dir(siteDir)))
	defer server.Close()

	options := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome))
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(t.Context(), options...)
	defer cancelAlloc()
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	defer cancelBrowser()
	ctx, cancelTimeout := context.WithTimeout(browserCtx, 45*time.Second)
	defer cancelTimeout()

	if _, err := chromedp.Run(ctx, chromedp.Navigate(server.URL+"/project/overlay.html")); err != nil {
		t.Fatalf("navigate to overlay fixture: %v", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	var opened bool
	for time.Now().Before(deadline) {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(function () {
			var cell = document.querySelector(".release-cell");
			var pop = document.querySelector("#release-cell-popover");
			if (!cell || !pop) return false;
			if (pop.hidden) cell.click();
			return !pop.hidden && pop.textContent.indexOf("OSPF (v2 and v3)") >= 0;
		})()`))
		if err != nil {
			t.Fatalf("trigger release cell overlay: %v", err)
		}
		if ok {
			opened = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !opened {
		t.Fatal("clicking .release-cell never opened #release-cell-popover")
	}

	got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector("#release-cell-popover").textContent`))
	if err != nil {
		t.Fatalf("read overlay text: %v", err)
	}
	for _, want := range []string{
		"OSPF (v2 and v3)",
		"Unified native OSPF engine.",
		"OSPFv2 and OSPFv3",
		"Stub and NSSA areas",
		"Single-ABR NSSA default is post-release.",
		"14 real-path tests",
		"Status definitions",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("overlay text lacks %q:\n%s", want, got)
		}
	}

	hidden, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(function () {
		document.dispatchEvent(new KeyboardEvent("keydown", {key: "Escape", bubbles: true}));
		return document.querySelector("#release-cell-popover").hidden;
	})()`))
	if err != nil {
		t.Fatalf("dismiss overlay with Escape: %v", err)
	}
	if !hidden {
		t.Error("overlay remained visible after Escape")
	}
}
