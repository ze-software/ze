// Design: website/AI.md -- comparison findings on the rendered website.
package browsertest

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// VALIDATES: on a phone and desktop a reader can open a finding, reach its
// citation, dismiss it with Escape and reopen it by tapping in either theme.
// PREVENTS: comparison tables clipping evidence panels or losing keyboard focus.
func TestPublishedComparisonEvidence(t *testing.T) {
	base, ctx := markupBrowser(t)
	for _, page := range []string{"bgp/core", "bgp/policy", "igp/ospf", "igp/isis", "nos/routing", "nos/services"} {
		t.Run(page, func(t *testing.T) {
			publishedViews(t, ctx, base+"/release/master/compare/"+page+"/", func(t *testing.T, _ string) {
				issue, err := chromedp.Run(ctx, chromedp.Evaluate[string](comparisonInteraction))
				if err != nil {
					t.Fatal(err)
				}
				if issue != "" {
					t.Errorf("compare/%s: %s", page, issue)
				}
			})
		})
	}
}

// VALIDATES: an address of the former single page reaches the section that took
// its heading, and one whose heading stayed remains on the entry.
func TestPublishedComparisonAnchorsArrive(t *testing.T) {
	base, ctx := markupBrowser(t)
	compare := base + "/release/master/compare/"
	for address, want := range map[string]string{
		"nos/#routing-and-control-plane-matrix": "nos/routing/#routing-and-control-plane-matrix",
		"nos/#status-legend":                    "nos/#status-legend",
		"bgp/#best-path-selection":              "bgp/selection/#best-path-selection",
	} {
		if _, err := chromedp.Run(ctx, chromedp.Navigate(compare+address)); err != nil {
			t.Fatal(err)
		}
		// The redirect replaces the page, so ask until the address settles.
		var got string
		for range 50 {
			answer, err := chromedp.Run(ctx, chromedp.Evaluate[string](
				`document.readyState === 'complete' && document.getElementById(location.hash.slice(1)) ? location.href : ''`))
			if err == nil && answer != "" {
				got = answer
				break
			}
			if _, err := chromedp.Run(ctx, chromedp.Sleep(100*time.Millisecond)); err != nil {
				t.Fatal(err)
			}
		}
		if got != compare+want {
			t.Errorf("%s arrived at %q, want %s", address, got, want)
		}
	}
}

// Set the current page's theme and the preference the next page will read.
func publishedViews(t *testing.T, ctx context.Context, url string, check func(*testing.T, string)) {
	t.Helper()
	for _, size := range []struct{ width, height int64 }{{390, 844}, {1440, 900}} {
		for _, theme := range []string{"dark", "light"} {
			t.Run(strconv.FormatInt(size.width, 10)+"/"+theme, func(t *testing.T) {
				if _, err := chromedp.Run(ctx, chromedp.EmulateViewport(size.width, size.height)); err != nil {
					t.Fatal(err)
				}
				if _, err := chromedp.Run(ctx, chromedp.Navigate(url)); err != nil {
					t.Fatal(err)
				}
				setTheme := `localStorage.setItem('ze-theme', ` + strconv.Quote(theme) + `);
                    document.documentElement.dataset.theme = localStorage.getItem('ze-theme')`
				got, err := chromedp.Run(ctx, chromedp.Evaluate[string](setTheme))
				if err != nil {
					t.Fatal(err)
				}
				if got != theme {
					t.Fatalf("theme = %q, want %q", got, theme)
				}
				check(t, theme)
			})
		}
	}
}

const comparisonInteraction = `(() => {
    const link = document.querySelector('.comparison-note a[href^="https://"]');
    if (!link) return 'no linked evidence';
    const note = link.closest('.comparison-note');
    const summary = note.parentElement.querySelector('summary');
    // A phone starts with two products. Reveal the same citation as on desktop.
    const cell = summary.closest('td');
    if (cell.hidden) {
        const table = cell.closest('table');
        const controls = table.closest('.doc-body').querySelector('[data-compare-filter]') ||
            table.previousElementSibling;
        if (!controls) return 'no column controls for the hidden citation';
        if (controls.matches('details:not([open])')) controls.querySelector('summary').click();
        const all = [...controls.querySelectorAll('.column-selector-actions button')]
            .find(button => button.textContent === 'All');
        if (!all?.getClientRects().length) return 'All button unavailable';
        all.click();
        if (cell.hidden || !summary.getClientRects().length) return 'All left the citation hidden';
    }
    summary.scrollIntoView({block: 'center', inline: 'center', behavior: 'instant'});
    summary.dispatchEvent(new PointerEvent('pointerover', {bubbles: true, pointerType: 'mouse'}));
    if (!note.matches(':popover-open')) return 'hover did not open the panel';
    const rect = note.getBoundingClientRect();
    if (!rect.width || rect.left < 0 || rect.right > innerWidth ||
        rect.top < 0 || rect.bottom > innerHeight) return 'panel outside viewport';
    link.focus();
    if (document.activeElement !== link) return 'source link cannot receive focus';
    link.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true}));
    if (note.matches(':popover-open')) return 'Escape left the panel open';
    if (document.activeElement !== summary) return 'Escape lost the control';
    summary.click();
    if (!note.matches(':popover-open')) return 'activation did not reopen the panel';
    summary.click();
    return note.matches(':popover-open') ? 'second activation did not dismiss the panel' : '';
})()`
