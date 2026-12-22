// Design: docs/contributing/gh-pages.md -- current documentation lives under /release/master/.
// Related: website/AI.md -- feature cards lead to guides and guides link back to their cards.
package browsertest

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

// VALIDATES: a reader can follow a whole-guide link or a heading link and
// return through the guide sidebar to the focused card in the same theme.
// PREVENTS: two features sharing a guide sending readers back to the same card.
func TestPublishedFeatureGuideNavigation(t *testing.T) {
	base, ctx := markupBrowser(t)
	// A headless window has no focus, and then :focus matches nothing even on
	// the active element. The reader of this trip has the window in front.
	if _, err := chromedp.Call(ctx, emulation.SetFocusEmulationEnabled, emulation.SetFocusEmulationEnabledParams{Enabled: true}); err != nil {
		t.Fatalf("give the browser window focus: %v", err)
	}
	catalog := base + "/release/master/features/"
	guide := base + "/release/master/guides/firewall/"
	for _, route := range []struct{ card, heading string }{
		{"feature-firewall", ""},
		{"feature-copp", "#control-plane-protection-copp"},
	} {
		t.Run(route.card, func(t *testing.T) {
			publishedViews(t, ctx, catalog, func(t *testing.T, theme string) {
				trip, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()
				card := "#" + route.card
				followPublishedLink(t, trip, card+" a.feature-guide", guide+route.heading, theme)
				// The desktop grid uses display: contents on .md-content.
				// Check the visible heading in that wrapper at either width.
				body := ".md-content h1#firewall"
				if route.heading != "" {
					body = ".md-content " + route.heading + ":target"
				}
				if _, err := chromedp.Run(trip, chromedp.WaitVisible(chromedp.CSS(body))); err != nil {
					t.Fatalf("guide target %s: %v", body, err)
				}

				back := `.page-sidebar a[href$="features/` + card + `"]`
				followPublishedLink(t, trip, back, catalog+card, theme)
				if _, err := chromedp.Run(trip, chromedp.WaitVisible(chromedp.CSS(card+":target:focus"))); err != nil {
					t.Fatalf("return to %s: %v", card, err)
				}
				// The catalog focuses the card before scrolling to it. Leave
				// that document before the next view resizes the same tab.
				if _, err := chromedp.Run(trip, chromedp.Navigate("about:blank")); err != nil {
					t.Fatalf("leave %s after return: %v", card, err)
				}
			})
		})
	}
}

func followPublishedLink(t *testing.T, ctx context.Context, selector, want, theme string) {
	t.Helper()
	// Resolve the link in Chrome before clicking it so a broken absolute
	// link cannot take the browser outside the local publication.
	href, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector(`+strconv.Quote(selector)+`)?.href || ""`))
	if err != nil {
		t.Fatal(err)
	}
	if href != want {
		t.Fatalf("%s resolves to %q, want %q", selector, href, want)
	}
	x, y := hoverPublishedLink(t, ctx, selector)
	response, err := chromedp.RunResponse(ctx, chromedp.MouseClickXY(x, y))
	if err != nil {
		t.Fatalf("click %s at (%.1f, %.1f), waiting for %s: %v", selector, x, y, want, err)
	}
	if response == nil {
		t.Fatalf("click %s: no document response", selector)
	}
	if response.Status != http.StatusOK {
		t.Fatalf("click %s: HTTP %d, want 200", selector, response.Status)
	}
	got, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`[location.href, document.documentElement.dataset.theme]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != want || got[1] != theme {
		t.Fatalf("click %s: landed on %q, want %s in %s theme", selector, got, want, theme)
	}
}

// MouseClickXY only sends press and release. Move first and check Chrome's
// hover target after layout settles. If the page moved, reposition the
// pointer within the trip deadline. Send just one click.
func hoverPublishedLink(t *testing.T, ctx context.Context, selector string) (float64, float64) {
	t.Helper()
	type hit struct {
		X       float64 `json:"x"`
		Y       float64 `json:"y"`
		Hovered bool    `json:"hovered"`
	}
	var last hit
	for moved := false; ; moved = true {
		point, err := chromedp.Run(ctx, chromedp.PollFunction[hit](publishedLinkCenter, chromedp.WithPollingArgs(selector)))
		if err != nil {
			t.Fatalf("wait for a stable, clickable %s (last hit %+v): %v", selector, last, err)
		}
		if moved && point.Hovered && point.X == last.X && point.Y == last.Y {
			return point.X, point.Y
		}
		if _, err := chromedp.Run(ctx, chromedp.MouseEvent(chromedp.MouseMoved, point.X, point.Y)); err != nil {
			t.Fatalf("hover %s at (%.1f, %.1f): %v", selector, point.X, point.Y, err)
		}
		last = point
	}
}

// A guide can still be scrolling to its fragment when the sidebar comes
// into view. Wait for the same hit point across frames before sending the
// mouse events. A sticky header covering the link must fail the hit test.
const publishedLinkCenter = `async selector => {
    const link = document.querySelector(selector);
    if (!link || document.readyState !== 'complete' || document.getElementById('site-header-mount')) return false;
    if (link.closest('.feature-catalog:not([data-enhanced="true"])')) return false;
    await document.fonts.ready;
    link.scrollIntoView({block: 'center', inline: 'center', behavior: 'instant'});
    const frame = () => new Promise(resolve => requestAnimationFrame(resolve));
    await frame();
    const before = link.getBoundingClientRect();
    await frame();
    const after = link.getBoundingClientRect();
    if (!after.width || !after.height || before.x !== after.x || before.y !== after.y ||
        before.width !== after.width || before.height !== after.height) return false;
    const x = after.x + after.width / 2, y = after.y + after.height / 2;
    return link.contains(document.elementFromPoint(x, y)) && {x, y, hovered: link.matches(':hover')};
}`
