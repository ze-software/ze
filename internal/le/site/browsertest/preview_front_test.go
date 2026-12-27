// Design: website/AI.md -- the page under review shows all that today's home page shows.
package browsertest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

// frontPieces answers what a reader sees on today's home page and on each
// slide of the page under review: every text, and every link, control and
// picture. Digits become one mark, because a figure may be filled in later.
// The groups' own arrows are left out: the picker beside them offers each
// group, and the progress line has the front page's own controls.
const frontPieces = `window.frontPieces = () => {
    const out = new Set(), root = document.querySelector('.site-home');
    const skip = 'script, style, .front-dock, .protocol-controls';
    const shown = node => node.getClientRects().length > 0 && getComputedStyle(node).visibility !== 'hidden';
    const add = text => out.add(text.replace(/[\d,.+]+/g, '#').slice(0, 300));
    const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    while (walk.nextNode()) {
        const text = walk.currentNode.data.replace(/\s+/g, ' ').trim(), parent = walk.currentNode.parentElement;
        if (text.length > 1 && !parent.closest(skip) && shown(parent)) add('text ' + text);
    }
    root.querySelectorAll('a[href], button, input, img, object, canvas, video, svg, select, summary').forEach(node => {
        if (node.closest(skip) || !shown(node)) return;
        // An address is compared as the page it reaches, and an anchor as written.
        const address = node.getAttribute('href') || node.getAttribute('src') || node.getAttribute('data');
        const place = address && !address.startsWith('#') ? new URL(address, location.href).href : address;
        add(node.tagName.toLowerCase() + ' ' + (place || node.getAttribute('aria-label') || node.id ||
            node.getAttribute('class') || node.textContent.trim().slice(0, 60)));
    });
    return [...out];
}; true`

// VALIDATES: a reader reaches, on some slide of the page under review, all
// that today's home page shows, and a link to a section opens its slide.
// PREVENTS: a text, link or picture of the home page lost in the slides.
func TestFrontPageReachesAllOfTheHomePage(t *testing.T) {
	paths := renderedBrowserSite(t)
	stageHomeRecordings(t, paths)
	copyBrowserInput(t, filepath.Join(recordedBrowserSite(paths.Repository), "data", "rfc-squares.json"),
		filepath.Join(paths.Output, "data", "rfc-squares.json"))
	for _, name := range []string{"binary-map.json", "le-map.json"} {
		copyBrowserInput(t, filepath.Join(paths.Source, "data", name), filepath.Join(paths.Output, "data", name))
	}
	copyBrowserInput(t, filepath.Join(paths.Source, "assets", "zeledon.svg"), filepath.Join(paths.Output, "assets", "zeledon.svg"))
	renderBrowserProducer(t, paths, "home")
	renderBrowserProducer(t, paths, "preview")
	server := httptest.NewServer(http.FileServer(http.Dir(paths.Output)))
	t.Cleanup(server.Close)
	browser, cancel := context.WithTimeout(newSiteBrowser(t), 180*time.Second)
	t.Cleanup(cancel)
	// Neither page moves by itself then, so both show the same feature group.
	if _, err := chromedp.Call(browser, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
		Features: []*emulation.MediaFeature{{Name: "prefers-reduced-motion", Value: "reduce"}},
	}); err != nil {
		t.Fatal(err)
	}
	for _, size := range []struct{ width, height int64 }{{1440, 900}, {390, 844}} {
		t.Run(strconv.FormatInt(size.width, 10), func(t *testing.T) {
			if _, err := chromedp.Run(browser, chromedp.EmulateViewport(size.width, size.height)); err != nil {
				t.Fatal(err)
			}
			today := frontRead(t, browser, server.URL+"/", `[data-product-showcase][data-enhanced="true"]`, frontReadToday)
			slides := frontRead(t, browser, server.URL+"/tmp/preview/front/", ".front-ready", frontReadSlides)
			reached := map[string]bool{}
			for _, piece := range slides {
				reached[piece] = true
			}
			if len(today) == 0 {
				t.Fatal("today's home page shows nothing, so the comparison proves nothing")
			}
			for _, piece := range today {
				if !reached[piece] {
					t.Errorf("no slide shows %s", piece)
				}
			}
			opened, err := chromedp.Run(browser, chromedp.Evaluate[string](frontFollowAnchor))
			if err != nil {
				t.Fatal(err)
			}
			if opened != "" {
				t.Error(opened)
			}
		})
	}
}

func frontRead(t *testing.T, ctx context.Context, address, ready, read string) []string {
	t.Helper()
	if _, err := chromedp.Run(ctx, chromedp.Navigate(address)); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`document.readyState === 'complete' && document.fonts.status === 'loaded' &&
		document.querySelector('header.site-header') !== null && document.querySelector(`+strconv.Quote(ready)+`) !== null`,
		chromedp.WithPollingTimeout(30*time.Second))); err != nil {
		t.Fatalf("%s did not become ready: %v", address, err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](frontPieces)); err != nil {
		t.Fatal(err)
	}
	// Reading waits for the pictures a scroll or a slide brings near.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](read)); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`window.frontRead !== undefined`,
		chromedp.WithPollingTimeout(60*time.Second))); err != nil {
		t.Fatalf("%s was not read to its end: %v", address, err)
	}
	pieces, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`window.frontRead`))
	if err != nil {
		t.Fatal(err)
	}
	return pieces
}

// Scroll the whole page first: its pictures are drawn as they come near.
const frontReadToday = `(async () => {
    const nap = time => new Promise(done => setTimeout(done, time));
    for (let y = 0; y < document.body.scrollHeight; y += 500) { scrollTo(0, y); await nap(60); }
    await nap(1000);
    window.frontRead = window.frontPieces();
})(); true`

const frontReadSlides = `(async () => {
    const nap = time => new Promise(done => setTimeout(done, time));
    const all = new Set();
    for (const mark of document.querySelectorAll('.front-marks button')) {
        mark.click();
        await nap(600);
        // A slide taller than the screen scrolls, inside itself or with the page,
        // and draws what comes near.
        const view = document.querySelector('.front-tall') || document.scrollingElement;
        for (let y = 500; y < view.scrollHeight; y += 500) { view.scrollTop = y; await nap(250); }
        window.frontPieces().forEach(piece => all.add(piece));
    }
    window.frontRead = [...all];
})(); true`

// The opening's first link names a section that stands on two slides.
const frontFollowAnchor = `(() => {
    document.querySelector('.front-marks button').click();
    document.querySelector('.home-opening a[href="#one-year"]').click();
    const heading = document.querySelector('#anniversary-title');
    return heading.getClientRects().length ? '' : 'the link to #one-year opened no slide that shows it';
})()`
