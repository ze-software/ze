// Design: website/AI.md -- the homepage coverage bars and headline colors.
package browsertest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// VALIDATES: the actual stylesheet hides an entire count when the bar gets
// narrow and shows it again when it fits. New facts refill the legend, bar
// and report link. The headline colors are checked after the browser resolves
// theme variables, cascade and selectors.
func TestHomeRFCBarsFitTheCountAndFollowTheSnapshot(t *testing.T) {
	dir := t.TempDir()
	writeFixtureSite(t, dir)
	files := http.FileServer(http.Dir(dir))
	page := strings.Replace(fixturePage(""), "</head>", `<link rel="stylesheet" href="card.css"></head>`, 1)
	page = strings.Replace(page, "<main>", `<main class="site-home">
<strong id="countdown" class="release-big">50</strong>
<section id="proof" class="index4-evidence">
  <div class="scenario-card"><strong id="scenarios" class="release-big">20</strong></div>
  <div class="rfc-card"><section class="rfc-share"><strong id="share" class="release-big">90</strong>
    <div class="rfc-seg-bar" id="track">
      <span id="segment" class="rfc-seg rfc-seg-ze-proven" data-ze-stat-width="rfc.bars.ze-proven.all_width" style="width:10%">
        <span class="rfc-seg-count"><span data-ze-stat="rfc.bars.ze-proven.display">old</span></span>
      </span>
    </div>
    <ul class="rfc-seg-legend">
      <li id="present" data-ze-stat-nonzero="rfc.bars.ze-proven.display" hidden>Ze verified <span data-ze-stat="rfc.bars.ze-proven.display">old</span></li>
      <li id="absent" data-ze-stat-nonzero="rfc.bars.not-built.display">Not built <span data-ze-stat="rfc.bars.not-built.display">old</span></li>
    </ul>
    <a id="report" href="old" data-ze-stat-href="rfc.report_url">Report</a>
  </section></div>
</section>`, 1)
	copyBrowserInput(t, filepath.Join("..", "..", "..", "..", "website", "assets", "css", "30-components.css"),
		filepath.Join(dir, "card.css"))
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	const facts = `{"rfc":{"report_url":"quality/rfc-compliance/?rfc=rfc42#rfc-list",
		"bars":{"ze-proven":{"display":"2,671","all_width":50},"not-built":{"display":"0"}}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == factsPath {
			w.Header().Set("Content-Type", "application/json")
			if _, err := w.Write([]byte(facts)); err != nil {
				t.Error(err)
			}
			return
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	options := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(findChrome(t)))
	alloc, cancelAlloc := chromedp.NewExecAllocator(t.Context(), options...)
	t.Cleanup(cancelAlloc)
	browser, cancelBrowser := chromedp.NewContext(alloc)
	t.Cleanup(cancelBrowser)
	// Chrome starts on the first action. The page deadline measures the
	// local navigation and snapshot update once the browser has a target.
	if err := chromedp.Do(browser); err != nil {
		t.Fatalf("start Chrome for the RFC card: %v", err)
	}
	ctx, cancel := context.WithTimeout(browser, 60*time.Second)
	t.Cleanup(cancel)
	if _, err := chromedp.Run(ctx, chromedp.Navigate(server.URL)); err != nil {
		t.Fatalf("navigate to the RFC card fixture: %v", err)
	}
	const loaded = `document.querySelector('#segment').textContent.trim() === '2,671' &&
		document.querySelector('#segment').style.width === '50%' &&
		document.querySelector('#present').textContent === 'Ze verified 2,671' &&
		getComputedStyle(document.querySelector('#present')).display !== 'none' &&
		getComputedStyle(document.querySelector('#absent')).display === 'none' &&
		document.querySelector('#report').getAttribute('href') === 'quality/rfc-compliance/?rfc=rfc42#rfc-list'`
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](loaded, chromedp.WithPollingTimeout(5*time.Second))); err != nil {
		t.Fatalf("the snapshot did not reach the bar, visible legend and report link: %v", err)
	}
	issues, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](homeRFCLayoutIssues))
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range issues {
		t.Error(issue)
	}
}

const homeRFCLayoutIssues = `(() => {
    const issues = [];
    const track = document.querySelector('#track');
    const segment = document.querySelector('#segment');
    const text = document.createRange();
    text.selectNodeContents(segment.querySelector('[data-ze-stat]'));
    for (const width of [240, 12, 240]) {
        track.style.width = width + 'px';
        const box = segment.getBoundingClientRect(), ink = text.getBoundingClientRect();
        const fits = ink.left >= box.left && ink.right <= box.right && ink.top >= box.top && ink.bottom <= box.bottom;
        const clipped = getComputedStyle(segment).overflowY === 'hidden' && ink.top >= box.bottom;
        if (width === 12 ? !clipped : !fits) issues.push('Count clipped or hidden incorrectly at bar width ' + width);
    }
    for (const theme of ['dark', 'light']) {
        document.documentElement.dataset.theme = theme;
        for (const id of ['countdown', 'scenarios', 'share']) {
            const gradient = getComputedStyle(document.getElementById(id)).backgroundImage;
            const stops = theme === 'dark' ? ['rgb(216, 204, 255)', 'rgb(144, 187, 255)'] :
                id === 'share' ? ['rgb(87, 39, 137)', 'rgb(41, 82, 147)'] :
                ['rgb(88, 28, 135)', 'rgb(76, 29, 149)', 'rgb(49, 46, 129)', 'rgb(30, 58, 138)'];
            const actual = gradient.match(/rgb\([^)]+\)/g) || [];
            if (actual.join('|') !== stops.join('|')) issues.push(theme + ' ' + id + ' has gradient ' + gradient);
        }
    }
    return issues;
})()`
