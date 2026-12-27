// Design: website/AI.md -- the slides of the home page show all of its body.
package browsertest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

// frontPieces answers what a reader sees on the home page without its script and
// on each of its slides: every text, and every link, control and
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

// VALIDATES: a reader reaches, on some slide of the home page, all
// that its body holds, a link to a section opens its slide, and the
// arrow keys, the edges of the window and a swipe turn one slide.
// PREVENTS: a text, link or picture of the home page lost in the slides, and a
// reader who can turn them only with the small arrows of the progress line.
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
	renderBrowserProducer(t, paths, "year")
	// Without its script the page stands as one long page, so it shows all it holds.
	var frontScriptAnswers atomic.Bool
	files := http.FileServer(http.Dir(paths.Output))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/page.js" && !frontScriptAnswers.Load() {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	}))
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
			frontScriptAnswers.Store(false)
			whole := frontRead(t, browser, server.URL+"/", `[data-product-showcase][data-enhanced="true"]`, frontReadToday)
			frontScriptAnswers.Store(true)
			slides := frontRead(t, browser, server.URL+"/", ".front-ready", frontReadSlides)
			reached := map[string]bool{}
			for _, piece := range slides {
				reached[piece] = true
			}
			if len(whole) == 0 {
				t.Fatal("the page without its slides shows nothing, so the comparison proves nothing")
			}
			for _, piece := range whole {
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
			turned, err := chromedp.Run(browser, chromedp.Evaluate[string](frontTurns))
			if err != nil {
				t.Fatal(err)
			}
			if turned != "" {
				t.Error(turned)
			}
		})
	}
	t.Run("squares", func(t *testing.T) { frontSquaresFollowThePointer(t, browser, server.URL+"/#trust") })
	t.Run("year", func(t *testing.T) { yearPageTurns(t, browser, server.URL+"/project/year/") })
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

// frontTurns answers which turn failed: the arrow keys, the edges of the
// window and a swipe each move one slide, and a control keeps its own keys.
const frontTurns = `(() => {
    const marks = [...document.querySelectorAll('.front-marks button')];
    const at = () => marks.findIndex(mark => mark.hasAttribute('aria-current'));
    const press = (key, on) => (on || document.body).dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
    const view = document.querySelector('.front-view');
    const finger = (type, x, y) => {
        const touch = new Touch({ identifier: 1, target: view, clientX: x, clientY: y });
        view.dispatchEvent(new TouchEvent(type, { bubbles: true, touches: type === 'touchend' ? [] : [touch], changedTouches: [touch] }));
    };
    const swipe = (across, down) => { finger('touchstart', 300, 300); finger('touchend', 300 + across, 300 + down); };
    const field = document.createElement('input');
    view.append(field);
    const wrong = [];
    const expect = (name, from, act, want) => {
        marks[from].click();
        act();
        if (at() !== want) wrong.push(name + ' went from slide ' + from + ' to ' + at() + ', want ' + want);
    };
    expect('right arrow', 1, () => press('ArrowRight'), 2);
    expect('left arrow', 2, () => press('ArrowLeft'), 1);
    expect('left arrow on the first slide', 0, () => press('ArrowLeft'), marks.length - 1);
    // A ring that changes size leaves the pointer, comes back under it and flashes.
    marks[1].click();
    const ring = document.querySelector('.year-days'), size = () => { const r = ring.getBoundingClientRect(); return [r.x, r.y, r.width].map(Math.round).join(); };
    const idle = size(), r = ring.getBoundingClientRect();
    if (r.width < 200) wrong.push('the second slide does not show the ring of the year');
    for (let turn = 0; turn < 24; turn++) for (const far of [0.27, 0.36]) {
        const angle = turn / 24 * 2 * Math.PI;
        ring.dispatchEvent(new PointerEvent('pointermove', { clientX: r.x + r.width * (0.5 + far * Math.cos(angle)), clientY: r.y + r.width * (0.5 + far * Math.sin(angle)) }));
        if (size() !== idle && !wrong.some(one => one.startsWith('the ring'))) wrong.push('the ring moves under the pointer from ' + idle + ' to ' + size());
    }
    ring.dispatchEvent(new PointerEvent('pointerleave'));
    const play = document.querySelector('.front-play');
    expect('right arrow on the Play button while it plays', 1, () => { play.click(); press('ArrowRight', play); }, 2);
    if (play.classList.contains('on')) wrong.push('an arrow key on the Play button left the slides playing');
    const lines = () => document.getAnimations().filter(one => one.effect.pseudoElement === '::after' && marks.includes(one.effect.target)).map(one => marks.indexOf(one.effect.target) + ':' + one.effect.getTiming().duration).join();
    marks[0].click(); play.click();
    if (lines() !== '0:13000') wrong.push('the line of the opening runs as ' + lines());
    marks[1].click();
    if (!play.classList.contains('on')) play.click();
    if (lines() !== '1:13000') wrong.push('the line of the second slide runs as ' + lines());
    marks[1].click(); press('ArrowRight');
    if (play.classList.contains('on')) wrong.push('an arrow key left the slides playing');
    if (document.activeElement !== marks[2]) wrong.push('an arrow key did not move to the progress line');
    expect('right arrow in a field', 1, () => press('ArrowRight', field), 1);
    expect('right edge', 1, () => document.querySelector('.front-edge:not(.front-edge-back)').click(), 2);
    expect('left edge', 2, () => document.querySelector('.front-edge-back').click(), 1);
    expect('swipe to the left', 1, () => swipe(-120, 10), 2);
    expect('swipe to the right', 2, () => swipe(120, 10), 1);
    expect('scroll with a finger', 1, () => swipe(-70, 200), 1);
    field.remove();
    return wrong.join('; ');
})()`

// VALIDATES: the year page opens on the whole year, and the arrow keys, the
// edges of the window and a swipe turn one month.
// PREVENTS: the year in words hidden behind a tab, and an arrow key that turns
// the tabs instead of the months.
func yearPageTurns(t *testing.T, browser context.Context, address string) {
	t.Helper()
	if _, err := chromedp.Run(browser, chromedp.EmulateViewport(1440, 900)); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(browser, chromedp.Navigate(address)); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(browser, chromedp.Poll[bool](`document.querySelector('.year .edge') !== null`,
		chromedp.WithPollingTimeout(20*time.Second))); err != nil {
		t.Fatal(err)
	}
	wrong, err := chromedp.Run(browser, chromedp.Evaluate[string](yearTurns))
	if err != nil {
		t.Fatal(err)
	}
	if wrong != "" {
		t.Error(wrong)
	}
}

// VALIDATES: the requirements lit under the pointer are those it points at, on
// a slide that draws the squares smaller than their own size.
// PREVENTS: the highlight standing further from the mouse the further it goes.
func frontSquaresFollowThePointer(t *testing.T, browser context.Context, address string) {
	t.Helper()
	if _, err := chromedp.Run(browser, chromedp.EmulateViewport(1440, 900)); err != nil {
		t.Fatal(err)
	}
	// The page before this one may be the same page, and then only its anchor changes.
	for _, place := range []string{"about:blank", address} {
		if _, err := chromedp.Run(browser, chromedp.Navigate(place)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := chromedp.Run(browser, chromedp.Poll[bool](`(() => {
		const canvas = document.querySelector('.front-ready .vis-rfc canvas');
		return canvas !== null && canvas.width > 300 && canvas.getContext('2d').getImageData(2, 2, 1, 1).data[3] === 255;
	})()`, chromedp.WithPollingTimeout(20*time.Second))); err != nil {
		t.Fatal(err)
	}
	wrong, err := chromedp.Run(browser, chromedp.Evaluate[string](frontPointAtSquares))
	if err != nil {
		t.Fatal(err)
	}
	if wrong != "" {
		t.Error(wrong)
	}
}

// Pointing at a requirement dims all but those of its RFC.
const frontPointAtSquares = `(() => {
    const canvas = document.querySelector('.vis-rfc canvas'), ink = canvas.getContext('2d'), wrong = [];
    const alpha = (x, y) => ink.getImageData(x, y, 1, 1).data[3];
    const box = canvas.getBoundingClientRect();
    if (box.width > 0.9 * canvas.offsetWidth) return 'the slide draws the squares at their own size, so this proves nothing';
    let pointed = 0;
    for (const across of [0.1, 0.5, 0.9]) for (const down of [0.1, 0.5, 0.85]) {
        canvas.dispatchEvent(new PointerEvent('pointerleave'));
        // Aim at the middle of a square, not at the space between two.
        const left = Math.round(across * canvas.width), top = Math.round(down * canvas.height);
        const inside = (x, y) => [[0, 0], [-2, 0], [2, 0], [0, -2], [0, 2]].every(([a, b]) => alpha(x + a, y + b) === 255);
        let x = -1, y = -1;
        for (let step = 0; step < 900 && x < 0; step++) if (inside(left + step % 30, top + Math.floor(step / 30))) [x, y] = [left + step % 30, top + Math.floor(step / 30)];
        if (x < 0) continue;
        pointed++;
        canvas.dispatchEvent(new PointerEvent('pointermove', { clientX: box.left + x / canvas.width * box.width, clientY: box.top + y / canvas.height * box.height }));
        if (alpha(x, y) !== 255) wrong.push('pointing at ' + across + ' across and ' + down + ' down lights another place');
    }
    if (pointed < 9) wrong.push('only ' + pointed + ' points fell on a square of ' + canvas.width + ' by ' + canvas.height);
    return wrong.join('; ');
})()`

const yearTurns = `(() => {
    const months = [...document.querySelectorAll('.year input[name=month]')], last = months.length - 1;
    const shown = selector => document.querySelector(selector).getClientRects().length > 0;
    const at = () => months.findIndex(month => month.checked);
    const press = (key, on) => (on || document.body).dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
    const stage = document.querySelector('.year .stage');
    const swipe = across => [['touchstart', 400], ['touchend', 400 + across]].forEach(([type, x]) => {
        const touch = new Touch({ identifier: 1, target: stage, clientX: x, clientY: 400 });
        stage.dispatchEvent(new TouchEvent(type, { bubbles: true, touches: type === 'touchend' ? [] : [touch], changedTouches: [touch] }));
    });
    const wrong = [];
    const whole = when => {
        if (at() !== -1 || !shown('#year-words') || !shown('.map') || shown('.tabs')) wrong.push(when + ' does not show the whole year');
    };
    const month = (when, want) => {
        if (at() !== want || shown('#year-words') || !shown('.tabs')) wrong.push(when + ' shows month ' + at() + ', want ' + want);
    };
    whole('the page as it opens');
    press('ArrowRight'); month('right arrow from the whole year', 0);
    press('ArrowRight'); month('right arrow', 1);
    document.getElementById('tab-tests').click();
    press('ArrowRight', document.getElementById('tab-tests')); month('right arrow on a tab', 2);
    if (!shown('#year-tests')) wrong.push('turning the month left the chosen tab');
    press('ArrowLeft'); month('left arrow', 1);
    document.querySelector('.edge:not(.edge-back)').click(); month('right edge', 2);
    document.querySelector('.edge-back').click(); month('left edge', 1);
    swipe(-150); month('swipe to the left', 2);
    swipe(150); month('swipe to the right', 1);
    document.getElementById('whole').click(); whole('the button of the year');
    press('ArrowLeft'); month('left arrow from the whole year', last);
    press('ArrowRight'); whole('right arrow after the last month');
    return wrong.join('; ');
})()`
