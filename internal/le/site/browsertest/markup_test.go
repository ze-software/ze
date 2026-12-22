// Design: docs/contributing/gh-pages.md -- rendered proof uses the canonical publication.
package browsertest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// TestPublishedBFDDetailCardContrast checks the actual generated BFD page with
// the real stylesheet in both themes and at desktop and phone widths. Every
// visible text node in every metadata card must have readable contrast.
func TestPublishedBFDDetailCardContrast(t *testing.T) {
	base, ctx := markupBrowser(t)
	for _, width := range []int64{1440, 390} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(strconv.FormatInt(width, 10)+"/"+theme, func(t *testing.T) {
				if _, err := chromedp.Run(ctx, chromedp.EmulateViewport(width, 900)); err != nil {
					t.Fatal(err)
				}
				if _, err := chromedp.Run(ctx, chromedp.Navigate(base+"/release/master/reference/plugins/bfd/")); err != nil {
					t.Fatal(err)
				}
				if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.documentElement.setAttribute('data-theme', `+strconv.Quote(theme)+`); true`)); err != nil {
					t.Fatal(err)
				}
				if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`document.fonts.status === 'loaded' && document.querySelectorAll('.plugin-detail-panel').length >= 6`)); err != nil {
					t.Fatal(err)
				}
				issues, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](pluginCardContrast))
				if err != nil {
					t.Fatal(err)
				}
				if len(issues) != 0 {
					t.Fatal(strings.Join(issues, "; "))
				}
			})
		}
	}
}

// TestPublishedGuideTablesAreTables reads both original defective guides in
// Chrome. Headers and data cells must exist, and no pipe-delimited row may
// survive as a prose paragraph after the complete docs publishing pipeline.
func TestPublishedGuideTablesAreTables(t *testing.T) {
	base, ctx := markupBrowser(t)
	for _, guide := range []string{"firewall", "command-reference"} {
		t.Run(guide, func(t *testing.T) {
			if _, err := chromedp.Run(ctx, chromedp.Navigate(base+"/release/master/guides/"+guide+"/")); err != nil {
				t.Fatal(err)
			}
			issues, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`(() => {
                const body = document.querySelector('.md-content');
                if (!body) return ['guide body is missing'];
                const issues = [];
                if (!body.querySelector('table thead th')) issues.push('table headers are missing');
                if (!body.querySelector('table tbody td')) issues.push('table data cells are missing');
                for (const paragraph of body.querySelectorAll('p')) {
                    const text = paragraph.textContent.trim();
                    if (text.startsWith('|') && text.endsWith('|')) issues.push('raw table row: ' + text.slice(0, 200));
                }
                return issues;
            })()`))
			if err != nil {
				t.Fatal(err)
			}
			if len(issues) != 0 {
				t.Fatal(strings.Join(issues, "; "))
			}
		})
	}
}

// markupBrowser serves only the canonical artifact; the main thread regenerates
// that artifact before these tests. The test owns and closes its HTTP listener.
func markupBrowser(t *testing.T) (string, context.Context) {
	t.Helper()
	repository, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.FileServer(http.Dir(recordedBrowserSite(repository))))
	t.Cleanup(server.Close)
	options := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(findChrome(t)))
	allocator, cancelAllocator := chromedp.NewExecAllocator(t.Context(), options...)
	t.Cleanup(cancelAllocator)
	browser, cancelBrowser := chromedp.NewContext(allocator)
	t.Cleanup(cancelBrowser)
	ctx, cancel := context.WithTimeout(browser, 90*time.Second)
	t.Cleanup(cancel)
	return server.URL, ctx
}

const pluginCardContrast = `(() => {
    const issues = [];
    const rgb = value => (value.match(/[\d.]+/g) || []).map(Number);
    const luminance = color => color.slice(0, 3).map(value => {
        value /= 255;
        return value <= 0.04045 ? value / 12.92 : Math.pow((value + 0.055) / 1.055, 2.4);
    }).reduce((sum, value, index) => sum + value * [0.2126, 0.7152, 0.0722][index], 0);
    // The approved design carries the sky behind neutral translucent
    // surfaces (style guide, "Contrast and space"), so a panel's own color is
    // not what a reader sees. Laying the surface over pure black and over pure
    // white bounds the LUMINANCE of what a reader sees: every channel of any
    // backdrop lies between 0 and 255, so every blended channel, and hence the
    // blended luminance, lies between those two endpoints. Contrast is not
    // bounded the same way: a text whose luminance falls inside that range
    // matches some backdrop exactly, so its worst contrast is 1 and it fails.
    // A text outside the range is worst against the endpoint nearer to it. An
    // opaque surface makes the two endpoints one.
    const contrast = (front, back) => (Math.max(front, back) + 0.05) / (Math.min(front, back) + 0.05);
    const worstContrast = (front, darkest, brightest) => {
        if (front >= darkest && front <= brightest) return 1;
        return contrast(front, front < darkest ? darkest : brightest);
    };
    for (const panel of document.querySelectorAll('.plugin-detail-panel')) {
        const surface = rgb(getComputedStyle(panel).backgroundColor);
        const alpha = surface.length === 4 ? surface[3] : 1;
        if (surface.length < 3 || alpha === 0) {
            issues.push('metadata panel has no theme surface');
            continue;
        }
        const [darkest, brightest] = [0, 255].map(under => luminance(surface.slice(0, 3).map(value => value * alpha + under * (1 - alpha))));
        const walker = document.createTreeWalker(panel, NodeFilter.SHOW_TEXT);
        while (walker.nextNode()) {
            const text = walker.currentNode.textContent.trim();
            if (!text) continue;
            const element = walker.currentNode.parentElement;
            const style = getComputedStyle(element);
            const front = luminance(rgb(style.color));
            const ratio = worstContrast(front, darkest, brightest);
            if (ratio < 4.5) issues.push(text.slice(0, 70) + ' contrast=' + ratio.toFixed(2));
        }
    }
    if (document.documentElement.scrollWidth > innerWidth + 1) issues.push('plugin page overflows');
    return issues;
})()`
