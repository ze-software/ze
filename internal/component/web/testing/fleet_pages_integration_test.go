// Design: docs/architecture/testing/runner-architecture.md -- browser checks
// Related: internal/component/web/fleetui/pages.go -- RegisteredPageKeys

//go:build integration && ze_fleet_ui && ze_fleet_ui_sample

package webtesting

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/component/web/fleetui/sample"
	"github.com/ze-software/ze/internal/core/opererr"
)

// specFleetUI2CheckedPages are the registered fleet pages checked by this spec.
var specFleetUI2CheckedPages = map[fleetui.RegisteredPageKey]bool{
	{Kind: fleetui.ObjectEstate, Tab: "devices"}:   true,
	{Kind: fleetui.ObjectGroup, Tab: "devices"}:    true,
	{Kind: fleetui.ObjectEstate, Tab: "dashboard"}: true,
	{Kind: fleetui.ObjectGroup, Tab: "dashboard"}:  true,
	{Kind: fleetui.ObjectDevice, Tab: "dashboard"}: true,
	{Kind: fleetui.ObjectEstate, Tab: "alarms"}:    true,
	{Kind: fleetui.ObjectGroup, Tab: "alarms"}:     true,
	{Kind: fleetui.ObjectDevice, Tab: "alarms"}:    true,
	{Kind: fleetui.ObjectEstate, Tab: "tasks"}:     true,
	{Kind: fleetui.ObjectGroup, Tab: "tasks"}:      true,
	{Kind: fleetui.ObjectDevice, Tab: "tasks"}:     true,
	{Kind: fleetui.ObjectTasks, Tab: ""}:           true,
}

type fleetCheckPage struct {
	path     string
	wantPath string
}

var fleetCheckedURLs = []fleetCheckPage{
	{path: "/fleet/estate/devices/", wantPath: "/devices/"},
	{path: "/fleet/group/site=lon/devices/", wantPath: "/devices/"},
	{path: "/fleet/estate/dashboard/", wantPath: "/estate/dashboard/"},
	{path: "/fleet/group/site=lon/dashboard/", wantPath: "/dashboard/"},
	{path: "/fleet/device/edge-lon-01/dashboard/", wantPath: "/device/edge-lon-01/dashboard/"},
	{path: "/fleet/estate/alarms/", wantPath: "/alarms/"},
	{path: "/fleet/group/site=lon/alarms/", wantPath: "/alarms/"},
	{path: "/fleet/device/edge-lon-01/alarms/", wantPath: "/device/edge-lon-01/alarms/"},
	{path: "/fleet/estate/tasks/", wantPath: "/tasks/"},
	{path: "/fleet/group/site=lon/tasks/", wantPath: "/tasks/"},
	{path: "/fleet/device/edge-lon-01/tasks/", wantPath: "/device/edge-lon-01/tasks/"},
	{path: "/fleet/tasks/", wantPath: "/fleet/tasks/"},
}

// specFleetOpenPageOwners lists registered pages owned by later child specs
// until each child adds its pages to specFleetUI2CheckedPages and its browser walk.
var specFleetOpenPageOwners = map[fleetui.RegisteredPageKey]string{
	{Kind: fleetui.ObjectDevice, Tab: "system"}:     "spec-fleet-ui-4",
	{Kind: fleetui.ObjectDevice, Tab: "interfaces"}: "spec-fleet-ui-4",
	{Kind: fleetui.ObjectDevice, Tab: "routing"}:    "spec-fleet-ui-4",
	{Kind: fleetui.ObjectDevice, Tab: "logs"}:       "spec-fleet-ui-4",
	{Kind: fleetui.ObjectDevice, Tab: "console"}:    "spec-fleet-ui-9",
	{Kind: fleetui.ObjectDevice, Tab: "config"}:     "spec-fleet-ui-6",
	{Kind: fleetui.ObjectEstate, Tab: "rollouts"}:   "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "access"}:      "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "audit"}:       "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "devices"}:     "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "filters"}:     "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "history"}:     "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "labels"}:      "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "settings"}:    "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "states"}:      "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "templates"}:   "spec-fleet-ui-6",
	{Kind: fleetui.ObjectAdmin, Tab: "tree-views"}:  "spec-fleet-ui-6",
}

func checkFleetPageRegistryCoverage(
	registered []fleetui.RegisteredPageKey,
	checked map[fleetui.RegisteredPageKey]bool,
	open map[fleetui.RegisteredPageKey]string,
) []string {
	var gaps []string
	seen := make(map[fleetui.RegisteredPageKey]bool, len(registered))
	for _, key := range registered {
		seen[key] = true
		inChecked := checked[key]
		owner, inOpen := open[key]
		if !inChecked && !inOpen {
			gaps = append(gaps, fmt.Sprintf("registered page %s/%q is neither checked nor on the open list", key.Kind.String(), key.Tab))
			continue
		}
		if inChecked && inOpen {
			gaps = append(gaps, fmt.Sprintf("registered page %s/%q appears in both checked and open lists (%s)", key.Kind.String(), key.Tab, owner))
		}
		if inOpen && strings.TrimSpace(owner) == "" {
			gaps = append(gaps, fmt.Sprintf("open page %s/%q names no owning child spec", key.Kind.String(), key.Tab))
		}
	}
	for key := range checked {
		if !seen[key] {
			gaps = append(gaps, fmt.Sprintf("checked page %s/%q is not registered", key.Kind.String(), key.Tab))
		}
	}
	for key := range open {
		if !seen[key] {
			gaps = append(gaps, fmt.Sprintf("open page %s/%q is not registered", key.Kind.String(), key.Tab))
		}
	}
	return gaps
}

func newSampleFleetServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newChangedFleetServer(t, func(*fleetui.Parts) {}, func(next http.Handler) http.Handler { return next })
}

// newChangedFleetServer serves the sample estate after change replaced some of
// its parts, with wrap around the fleet routes.
func newChangedFleetServer(t *testing.T, change func(*fleetui.Parts), wrap func(http.Handler) http.Handler) *httptest.Server {
	t.Helper()
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatalf("create web renderer: %v", err)
	}
	source := sample.New(func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) })
	t.Cleanup(source.Close)
	source.Hold()

	parts := source.Parts()
	change(parts)
	fleetRoutes := wrap(fleetui.NewRoutes(parts, "insecure"))
	mux := http.NewServeMux()
	mux.Handle("/assets/", http.StripPrefix("/assets/", renderer.AssetHandler()))
	mux.Handle("/fleet/", web.InsecureMiddleware(fleetRoutes))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func newFleetIntegrationBrowser(t *testing.T, baseURL string) *Browser {
	t.Helper()
	if _, err := exec.LookPath(agentBrowserBin); err != nil {
		t.Fatalf("fleet narrow/keyboard integration check requires %s: %v", agentBrowserBin, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	t.Cleanup(cancel)

	browser := newBrowser(baseURL)
	browser.ctx = ctx
	t.Cleanup(func() {
		if err := browser.Close(); err != nil {
			t.Errorf("close fleet browser: %v", err)
		}
	})
	return browser
}

type narrowReport struct {
	OK                 bool     `json:"ok"`
	ScrollWidth        int      `json:"scrollWidth"`
	InnerWidth         int      `json:"innerWidth"`
	CardGridIssues     []string `json:"cardGridIssues"`
	OffscreenControls  []string `json:"offscreenControls"`
	PanelWidth         int      `json:"panelWidth"`
	PanelState         string   `json:"panelState"`
	SidebarPosition    string   `json:"sidebarPosition"`
	SidebarCollapsed   bool     `json:"sidebarCollapsed"`
	PostToggleOverflow bool     `json:"postToggleOverflow"`
}

func evalJSON[T any](b *Browser, expr string) (T, error) {
	var zero T
	out, err := b.runAgentOutput("eval", "JSON.stringify("+expr+")")
	if err != nil {
		return zero, err
	}
	trimmed := strings.TrimSpace(out)
	// agent-browser wraps returned string values in JSON quotes.
	if strings.HasPrefix(trimmed, `"`) {
		var unquoted string
		if err := json.Unmarshal([]byte(trimmed), &unquoted); err == nil {
			trimmed = unquoted
		}
	}
	if err := json.Unmarshal([]byte(trimmed), &zero); err != nil {
		return zero, fmt.Errorf("decode %q: %w", trimmed, err)
	}
	return zero, nil
}

const narrowCheckJS = `(() => {
	const innerWidth = window.innerWidth;
	const scrollWidth = document.documentElement.scrollWidth;
	const cardGridIssues = [];
	document.querySelectorAll('.fleet-card-grid').forEach((grid, idx) => {
		const cards = Array.from(grid.children).filter(el => el.getBoundingClientRect().height > 0);
		if (cards.length > 1) {
			const tops = new Set(cards.map(c => Math.round(c.getBoundingClientRect().top)));
			if (tops.size < cards.length) {
				cardGridIssues.push('grid ' + idx + ' shares rows across ' + cards.length + ' cards at narrow width');
			}
		}
	});
	const offscreenControls = [];
	const controls = document.querySelectorAll('a[href], button:not([disabled]), input:not([type="hidden"]):not([disabled]), select:not([disabled]), summary');
	controls.forEach(el => {
		const cs = getComputedStyle(el);
		if (cs.display === 'none' || cs.visibility === 'hidden' || el.closest('[hidden], .fleet-shell--collapsed .fleet-sidebar, .fleet-side-panel[data-fleet-panel="empty"]')) {
			return;
		}
		if (el.getBoundingClientRect().width === 0 || el.getBoundingClientRect().height === 0) {
			return;
		}
		el.scrollIntoView({block: 'nearest', inline: 'nearest'});
		const r = el.getBoundingClientRect();
		if (r.right > innerWidth + 1 || r.left < -1) {
			offscreenControls.push((el.id || el.getAttribute('aria-label') || el.tagName) + ' left=' + Math.round(r.left) + ' right=' + Math.round(r.right));
		}
	});
	const afterScrollWidth = document.documentElement.scrollWidth;
	const panel = document.getElementById('fleet-side-panel');
	const sidebar = document.getElementById('fleet-sidebar');
	const shell = document.querySelector('.fleet-shell');
	return {
		ok: scrollWidth <= innerWidth && afterScrollWidth <= innerWidth && cardGridIssues.length === 0 && offscreenControls.length === 0,
		scrollWidth: Math.max(scrollWidth, afterScrollWidth),
		innerWidth: innerWidth,
		cardGridIssues: cardGridIssues,
		offscreenControls: offscreenControls,
		panelWidth: panel ? Math.round(panel.getBoundingClientRect().width) : 0,
		panelState: panel ? (panel.getAttribute('data-fleet-panel') || '') : '',
		sidebarPosition: sidebar ? getComputedStyle(sidebar).position : '',
		sidebarCollapsed: shell ? shell.classList.contains('fleet-shell--collapsed') : false
	};
})()`

func runNarrowCheck(b *Browser) (narrowReport, error) {
	rep, err := evalJSON[narrowReport](b, narrowCheckJS)
	if err != nil {
		return rep, err
	}
	if rep.ScrollWidth > rep.InnerWidth {
		return rep, fmt.Errorf("horizontal overflow at %dpx viewport: scrollWidth=%d", rep.InnerWidth, rep.ScrollWidth)
	}
	if len(rep.CardGridIssues) > 0 {
		return rep, fmt.Errorf("narrow cards did not stack in one column: %v", rep.CardGridIssues)
	}
	if len(rep.OffscreenControls) > 0 {
		return rep, fmt.Errorf("controls cannot be scrolled inside %dpx viewport: %v", rep.InnerWidth, rep.OffscreenControls)
	}
	return rep, nil
}

type focusStepReport struct {
	Tag          string `json:"tag"`
	ID           string `json:"id"`
	Label        string `json:"label"`
	VisibleFocus bool   `json:"visibleFocus"`
	OutlineStyle string `json:"outlineStyle"`
	OutlineWidth string `json:"outlineWidth"`
	BoxShadow    string `json:"boxShadow"`
}

const activeFocusCheckJS = `(() => {
	const el = document.activeElement;
	if (!el || el === document.body || el === document.documentElement) {
		return {tag: 'BODY', visibleFocus: false};
	}
	const cs = getComputedStyle(el);
	const w = parseFloat(cs.outlineWidth) || 0;
	const hasOutline = cs.outlineStyle !== 'none' && w > 0;
	const hasShadow = cs.boxShadow && cs.boxShadow !== 'none';
	return {
		tag: el.tagName,
		id: el.id || '',
		label: el.getAttribute('aria-label') || (el.textContent || '').trim().slice(0, 40),
		visibleFocus: hasOutline || hasShadow,
		outlineStyle: cs.outlineStyle,
		outlineWidth: cs.outlineWidth,
		boxShadow: cs.boxShadow
	};
})()`

func checkTabControlsShowOutline(b *Browser, steps int) error {
	seen := 0
	for range steps {
		if err := b.runAgent("press", "Tab"); err != nil {
			return fmt.Errorf("press Tab: %w", err)
		}
		rep, err := evalJSON[focusStepReport](b, activeFocusCheckJS)
		if err != nil {
			return err
		}
		if rep.Tag == "BODY" {
			continue
		}
		seen++
		if !rep.VisibleFocus {
			return fmt.Errorf("focused element <%s id=%q label=%q> has no visible outline (style=%s width=%s shadow=%s)",
				rep.Tag, rep.ID, rep.Label, rep.OutlineStyle, rep.OutlineWidth, rep.BoxShadow)
		}
	}
	if seen < 5 {
		return fmt.Errorf("expected at least 5 focusable controls via Tab, got %d", seen)
	}
	return nil
}

// failingCPUHistory is the sample history, but for the CPU of a device, which
// it refuses while failing is set.
type failingCPUHistory struct {
	fleetui.HistoryPart
	failing *atomic.Bool
}

func (part failingCPUHistory) DeviceSeries(ctx context.Context, device string, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int) (fleetui.Series, error) {
	if metric == fleetui.MetricCPU && part.failing.Load() {
		return fleetui.Series{}, opererr.New("The CPU history could not be read.", "The test refuses it.", "ze show fleet sample storage")
	}

	return part.HistoryPart.DeviceSeries(ctx, device, metric, span, maxPoints)
}

// chartCardReport is what one chart card of a device dashboard shows.
type chartCardReport struct {
	Loads string `json:"loads"`
	Note  string `json:"note"`
	Retry bool   `json:"retry"`
	Drawn bool   `json:"drawn"`
}

// awaitChartCard reads the chart card of key until it shows want. The note of
// want is a text the card's own note holds, and an empty one means no note.
func awaitChartCard(b *Browser, key string, want chartCardReport) error {
	expr := `(() => {
		const chart = document.querySelector('#fleet-card-chart-` + key + ` .fleet-chart');
		const note = chart.querySelector('[data-chart-note]');
		const retry = chart.querySelector('[data-chart-retry]');
		return {
			loads: chart.getAttribute('data-chart-loads') || '',
			note: note.checkVisibility() ? note.textContent : '',
			retry: Boolean(retry && retry.checkVisibility() && retry.textContent.includes('Retry this card')),
			drawn: Array.from(chart.querySelectorAll('canvas')).some(plot => plot.checkVisibility())
		};
	})()`

	return b.retryCommand(func() error {
		got, err := evalJSON[chartCardReport](b, expr)
		if err != nil {
			return err
		}
		noted := got.Note == ""
		if want.Note != "" {
			noted = strings.Contains(got.Note, want.Note)
		}
		if !noted {
			return fmt.Errorf("chart %s = %+v, want the note %q", key, got, want.Note)
		}
		got.Note = want.Note
		if got != want {
			return fmt.Errorf("chart %s = %+v, want %+v", key, got, want)
		}
		return nil
	})
}

// checkChartRetry opens a device dashboard whose CPU chart fails on its first
// load, and retries it from the keyboard, once while it still fails and once
// when it answers again.
func checkChartRetry(t *testing.T, srv *httptest.Server, failing *atomic.Bool, failure string) {
	t.Helper()
	browser := newFleetIntegrationBrowser(t, srv.URL)
	if err := browser.setViewport(1280, 900); err != nil {
		t.Fatal(err)
	}
	pressRetry := func() {
		t.Helper()
		if _, err := browser.runAgentOutput("eval", `document.querySelector('#fleet-card-chart-cpu [data-chart-retry]').focus();true`); err != nil {
			t.Fatalf("focus the retry of the CPU chart: %v", err)
		}
		if err := browser.runAgent("press", "Enter"); err != nil {
			t.Fatalf("press the retry of the CPU chart: %v", err)
		}
	}

	failing.Store(true)
	if err := browser.Open("/fleet/device/edge-lon-01/dashboard/"); err != nil {
		t.Fatal(err)
	}
	if err := awaitChartCard(browser, "cpu", chartCardReport{Loads: "1", Note: failure, Retry: true}); err != nil {
		t.Fatalf("a chart whose first load failed: %v", err)
	}
	// The load chart is asked for last, so the failed one had its time to ask
	// again by itself, which it must not do.
	if err := awaitChartCard(browser, "load", chartCardReport{Loads: "1", Drawn: true}); err != nil {
		t.Fatalf("a chart beside the failed one: %v", err)
	}
	if err := awaitChartCard(browser, "cpu", chartCardReport{Loads: "1", Note: failure, Retry: true}); err != nil {
		t.Fatalf("the failed chart after the others drew: %v", err)
	}

	pressRetry()
	if err := awaitChartCard(browser, "cpu", chartCardReport{Loads: "2", Note: failure, Retry: true}); err != nil {
		t.Fatalf("a retry that fails again: %v", err)
	}

	failing.Store(false)
	pressRetry()
	if err := awaitChartCard(browser, "cpu", chartCardReport{Loads: "3", Drawn: true}); err != nil {
		t.Fatalf("a retry that is answered: %v", err)
	}
}

// What a refresh of the chart that checkChartRefresh watches is answered. The
// part gives each but refreshRefused, which the server answers in its place.
const (
	refreshAnswers int32 = iota
	refreshFails
	refreshBusy
	refreshEmpty
	refreshRefused
)

const (
	refreshFailure = "The device history could not be read."
	refreshBusyHub = "The history is busy."
)

// refreshedHistory is the sample history, but for the devices that report, whose
// answer state chooses.
type refreshedHistory struct {
	fleetui.HistoryPart
	state *atomic.Int32
}

func (part refreshedHistory) SetSeries(ctx context.Context, set fleetui.DeviceSet, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int) (fleetui.Series, error) {
	series, err := part.HistoryPart.SetSeries(ctx, set, metric, span, maxPoints)
	if err != nil {
		return series, err
	}
	if metric != fleetui.MetricDevicesReporting {
		return series, nil
	}
	switch part.state.Load() {
	case refreshFails:
		return fleetui.Series{}, opererr.New(refreshFailure, "The test refuses it.", "ze show fleet sample storage")
	case refreshBusy:
		return fleetui.Series{}, opererr.Wrap(fleetui.ErrHistoryBusy, refreshBusyHub, "The test says so.", "ask again")
	case refreshEmpty:
		series.Buckets = nil
	}

	return series, nil
}

// holdPageTimersJS keeps every timer of ten seconds or more that the page starts
// after it, and runs those on demand. It stands in for the clock of the browser:
// a drawn chart asks again after 60 seconds or more, and nothing else makes it.
const holdPageTimersJS = `(() => {
	const held = new Map();
	const start = window.setTimeout;
	const stop = window.clearTimeout;
	let last = 0;
	window.setTimeout = (run, delay, ...args) => {
		if (!(delay >= 10000)) return start.call(window, run, delay, ...args);
		last -= 1;
		held.set(last, () => run(...args));
		return last;
	};
	window.clearTimeout = id => { if (!held.delete(id)) stop.call(window, id); };
	window.runHeldTimers = () => {
		const due = Array.from(held.values());
		held.clear();
		due.forEach(run => run());
		return due.length;
	};
	return true;
})()`

// checkChartRefresh refreshes a drawn chart of the estate dashboard while its
// history fails, its request fails, the hub is busy, it answers, and it holds no
// sample.
func checkChartRefresh(t *testing.T) {
	t.Helper()
	const key = "devices-reporting"
	const chart = `document.querySelector('#fleet-card-chart-` + key + ` .fleet-chart')`

	var state atomic.Int32
	var stepper fleetui.Stepper
	server := newChangedFleetServer(t, func(parts *fleetui.Parts) {
		parts.HistoryPart = refreshedHistory{HistoryPart: parts.HistoryPart, state: &state}
		stepper, _ = parts.EventPart.(fleetui.Stepper)
	}, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if state.Load() == refreshRefused && strings.Contains(r.URL.Path, "/fragment/dashboard-chart/") {
				http.Error(w, "refused by the test", http.StatusInternalServerError)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	if stepper == nil {
		t.Fatal("the sample estate has no steps")
	}

	browser := newFleetIntegrationBrowser(t, server.URL)
	if err := browser.setViewport(1280, 900); err != nil {
		t.Fatal(err)
	}
	run := func(what, script string) {
		t.Helper()
		if _, err := browser.runAgentOutput("eval", script); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	await := func(what string, want chartCardReport) {
		t.Helper()
		if err := awaitChartCard(browser, key, want); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	awaitTrue := func(what, expr string) {
		t.Helper()
		err := browser.retryCommand(func() error {
			held, err := evalJSON[bool](browser, expr)
			if err != nil {
				return err
			}
			if !held {
				return fmt.Errorf("the page does not show it: %s", expr)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	refresh := func(answer int32) {
		t.Helper()
		state.Store(answer)
		ran, err := evalJSON[int](browser, `window.runHeldTimers()`)
		if err != nil {
			t.Fatalf("refresh the chart: %v", err)
		}
		if ran == 0 {
			t.Fatal("the chart set no time to ask again")
		}
	}
	const switchTheme = `document.querySelector('[data-fleet-action="theme-toggle"]').click();true`

	// A chart that failed sets no timer, so the one of its first good answer is
	// the first to set one, and the page holds it.
	state.Store(refreshFails)
	if err := browser.Open("/fleet/estate/dashboard/"); err != nil {
		t.Fatal(err)
	}
	await("a first load that failed", chartCardReport{Loads: "1", Note: refreshFailure, Retry: true})
	awaitTrue("the live updates", `document.documentElement.getAttribute('data-fleet-stream') === 'open'`)
	run("hold the timers", holdPageTimersJS)
	state.Store(refreshAnswers)
	run("retry the chart", chart+`.querySelector('[data-chart-retry]').click();true`)
	await("the chart drawn", chartCardReport{Loads: "2", Drawn: true})

	refresh(refreshFails)
	failed := chartCardReport{Loads: "2", Note: "Refresh failed: " + refreshFailure, Drawn: true}
	await("a refresh that failed", failed)
	run("switch the theme", switchTheme)
	await("the failed refresh after a change of theme", failed)
	run("mark the chart", chart+`.dataset.testReplaced = 'no';true`)
	if _, err := stepper.Step(); err != nil {
		t.Fatalf("step the estate: %v", err)
	}
	awaitTrue("a live update that replaces the chart", `!`+chart+`.dataset.testReplaced`)
	await("the failed refresh after a live update", failed)

	refresh(refreshRefused)
	refused := chartCardReport{Loads: "2", Note: "Refresh failed (status 500).", Drawn: true}
	await("a refresh whose request failed", refused)
	run("switch the theme", switchTheme)
	await("the refused refresh after a change of theme", refused)

	refresh(refreshBusy)
	await("a refresh of a busy hub", chartCardReport{Loads: "2", Note: "Refresh failed: " + refreshBusyHub, Drawn: true})

	refresh(refreshAnswers)
	await("a refresh that is answered", chartCardReport{Loads: "2", Drawn: true})
	run("switch the theme", switchTheme)
	await("the answered chart after a change of theme", chartCardReport{Loads: "2", Drawn: true})

	refresh(refreshEmpty)
	await("a refresh that holds no sample", chartCardReport{Loads: "2", Note: "No samples were reported in this period"})
	awaitTrue("the legend of a chart with no sample", chart+`.querySelector('[data-chart-latest]').textContent.endsWith('declared')`)

	refresh(refreshAnswers)
	await("samples after a period without one", chartCardReport{Loads: "2", Drawn: true})
}

// TestFleetPagesNarrowAndKeyboard verifies registered-page coverage, negative
// fixture detection, 900px responsive layout/scroll containment, and 1,280px
// keyboard navigation and visible focus indicators across spec-fleet-ui-2 pages.
// Its chart-retry steps verify AC-5 of spec-fleet-ui-3: a chart whose first load
// failed offers a retry, which asks again and clears the error once answered.
// Its chart-refresh step verifies what a drawn chart shows after a refresh: the
// plot and a lasting note when it failed, and the empty state when no sample is
// left in the period.
func TestFleetPagesNarrowAndKeyboard(t *testing.T) {
	t.Run("registry-completeness", func(t *testing.T) {
		registered := fleetui.RegisteredPageKeys()
		if gaps := checkFleetPageRegistryCoverage(registered, specFleetUI2CheckedPages, specFleetOpenPageOwners); len(gaps) > 0 {
			t.Fatalf("page registry coverage gaps:\n%s", strings.Join(gaps, "\n"))
		}

		// Negative proof: omitting a registered page from both checked and open fails.
		missingChecked := map[fleetui.RegisteredPageKey]bool{
			{Kind: fleetui.ObjectEstate, Tab: "devices"}: true,
		}
		gaps := checkFleetPageRegistryCoverage(registered, missingChecked, specFleetOpenPageOwners)
		if len(gaps) == 0 || !strings.Contains(strings.Join(gaps, "\n"), `group/"devices"`) {
			t.Fatalf("omitted registered page did not fail check: %v", gaps)
		}
	})

	t.Run("negative-narrow-overflow", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<!doctype html><html><body style="margin:0"><div style="width:1400px;height:40px">wide</div></body></html>`))
		}))
		t.Cleanup(srv.Close)

		browser := newFleetIntegrationBrowser(t, srv.URL)
		if err := browser.setViewport(900, 800); err != nil {
			t.Fatal(err)
		}
		if err := browser.Open("/"); err != nil {
			t.Fatal(err)
		}
		if _, err := runNarrowCheck(browser); err == nil {
			t.Fatal("narrow checker accepted 1400px horizontal overflow at 900px")
		}
	})

	t.Run("negative-missing-focus-outline", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<!doctype html><html><head><style>#bad:focus,#bad:focus-visible{outline:none;box-shadow:none;}</style></head><body><button id="bad">Unoutlined</button></body></html>`))
		}))
		t.Cleanup(srv.Close)

		browser := newFleetIntegrationBrowser(t, srv.URL)
		if err := browser.setViewport(1280, 900); err != nil {
			t.Fatal(err)
		}
		if err := browser.Open("/"); err != nil {
			t.Fatal(err)
		}
		if err := checkTabControlsShowOutline(browser, 2); err == nil {
			t.Fatal("keyboard focus checker accepted a button with outline:none")
		}
	})

	srv := newSampleFleetServer(t)

	t.Run("narrow-900px", func(t *testing.T) {
		browser := newFleetIntegrationBrowser(t, srv.URL)
		if err := browser.setViewport(900, 800); err != nil {
			t.Fatal(err)
		}

		for _, page := range fleetCheckedURLs {
			if err := browser.Open(page.path); err != nil {
				t.Fatalf("open %s: %v", page.path, err)
			}
			gotPath, pathErr := browser.runAgentOutput("eval", `document.getElementById('fleet-content-body').getAttribute('data-fleet-path')`)
			if pathErr != nil || !strings.Contains(gotPath, page.wantPath) {
				t.Fatalf("%s did not render expected page (data-fleet-path=%q, want %q, err=%v)", page.path, gotPath, page.wantPath, pathErr)
			}
			rep, err := runNarrowCheck(browser)
			if err != nil {
				t.Fatalf("%s narrow check failed: %v", page.path, err)
			}
			if !rep.SidebarCollapsed {
				t.Fatalf("%s expected sidebar collapsed initially at 900px", page.path)
			}
		}

		// Verify sidebar opens as fixed overlay at 900px without horizontal overflow.
		if err := browser.Open("/fleet/estate/devices/"); err != nil {
			t.Fatal(err)
		}
		if err := browser.runAgent("click", `button[data-fleet-action="sidebar-toggle"]`); err != nil {
			t.Fatalf("toggle sidebar at 900px: %v", err)
		}
		if err := browser.waitMs("150"); err != nil {
			t.Fatal(err)
		}
		sidebarRep, err := runNarrowCheck(browser)
		if err != nil {
			t.Fatalf("narrow check with open sidebar: %v", err)
		}
		if sidebarRep.SidebarCollapsed || sidebarRep.SidebarPosition != "fixed" {
			t.Fatalf("sidebar at 900px after toggle = collapsed:%v pos:%q, want open fixed overlay",
				sidebarRep.SidebarCollapsed, sidebarRep.SidebarPosition)
		}

		// Verify open side panel spans full 900px viewport width.
		if err := browser.Open("/fleet/estate/devices/?id=edge-lon-01"); err != nil {
			t.Fatal(err)
		}
		panelRep, err := runNarrowCheck(browser)
		if err != nil {
			t.Fatalf("narrow check with open side panel: %v", err)
		}
		if panelRep.PanelState != "open" || panelRep.PanelWidth < 890 {
			t.Fatalf("open side panel at 900px = state:%q width:%d, want open width ~900", panelRep.PanelState, panelRep.PanelWidth)
		}

		// Open Run diagnostic confirm dialog at 900px and verify viewport fit.
		if err := browser.Open("/fleet/estate/devices/"); err != nil {
			t.Fatal(err)
		}
		if err := browser.Click("Select edge-lon-01"); err != nil {
			t.Fatalf("select edge-lon-01 at 900px: %v", err)
		}
		if err := browser.Click(`button "More"`); err != nil {
			t.Fatalf("open More menu at 900px: %v", err)
		}
		if err := browser.Click(`button "Run diagnostic"`); err != nil {
			t.Fatalf("open Run diagnostic at 900px: %v", err)
		}
		diagRep, err := runNarrowCheck(browser)
		if err != nil {
			t.Fatalf("narrow check with Run diagnostic dialog: %v", err)
		}
		_ = diagRep
		if err := browser.runAgent("press", "Escape"); err != nil {
			t.Fatalf("close Run diagnostic dialog at 900px: %v", err)
		}
	})

	t.Run("chart-retry-part-fails", func(t *testing.T) {
		var failing atomic.Bool
		server := newChangedFleetServer(t, func(parts *fleetui.Parts) {
			parts.HistoryPart = failingCPUHistory{HistoryPart: parts.HistoryPart, failing: &failing}
		}, func(next http.Handler) http.Handler { return next })
		checkChartRetry(t, server, &failing, "The CPU history could not be read.")
	})

	t.Run("chart-retry-request-fails", func(t *testing.T) {
		var failing atomic.Bool
		server := newChangedFleetServer(t, func(*fleetui.Parts) {}, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if failing.Load() && strings.Contains(r.URL.Path, "/fragment/dashboard-chart/") && r.URL.Query().Get("item") == "cpu" {
					http.Error(w, "refused by the test", http.StatusInternalServerError)
					return
				}
				next.ServeHTTP(w, r)
			})
		})
		checkChartRetry(t, server, &failing, "The samples could not be loaded (status 500).")
	})

	t.Run("chart-refresh", checkChartRefresh)

	t.Run("keyboard-1280px", func(t *testing.T) {
		browser := newFleetIntegrationBrowser(t, srv.URL)
		if err := browser.setViewport(1280, 900); err != nil {
			t.Fatal(err)
		}

		for _, page := range fleetCheckedURLs {
			if err := browser.Open(page.path); err != nil {
				t.Fatalf("open %s: %v", page.path, err)
			}
			gotPath, pathErr := browser.runAgentOutput("eval", `document.getElementById('fleet-content-body').getAttribute('data-fleet-path')`)
			if pathErr != nil || !strings.Contains(gotPath, page.wantPath) {
				t.Fatalf("%s did not render expected page (data-fleet-path=%q, want %q, err=%v)", page.path, gotPath, page.wantPath, pathErr)
			}
			if err := checkTabControlsShowOutline(browser, 14); err != nil {
				t.Fatalf("%s Tab focus check: %v", page.path, err)
			}
		}

		// Operate a chart-range link on the estate dashboard via keyboard Enter and observe the URL switch.
		if err := browser.Open("/fleet/estate/dashboard/"); err != nil {
			t.Fatal(err)
		}
		if _, err := browser.runAgentOutput("eval", `(() => {
			const link = document.querySelector('nav[aria-label="Chart range"] a[href*="range=week"]');
			if (!link) throw new Error('no 1 week chart range link');
			link.focus();
			return link.textContent.trim();
		})()`); err != nil {
			t.Fatalf("focus dashboard range link: %v", err)
		}
		if err := browser.runAgent("press", "Enter"); err != nil {
			t.Fatal(err)
		}
		rangeSwitched := false
		for range 10 {
			if err := browser.waitMs("150"); err != nil {
				t.Fatal(err)
			}
			searchOut, searchErr := browser.runAgentOutput("eval", `window.location.search`)
			if searchErr == nil && strings.Contains(searchOut, "range=week") {
				rangeSwitched = true
				break
			}
		}
		if !rangeSwitched {
			t.Fatal("Enter on dashboard 1 week link did not switch URL to range=week")
		}

		// Tree arrow keys + Enter activation on /fleet/estate/devices/.
		if err := browser.Open("/fleet/estate/devices/"); err != nil {
			t.Fatal(err)
		}
		if _, err := browser.runAgentOutput("eval", `(() => {
			const link = document.querySelector('#fleet-tree .fleet-tree-item[aria-expanded="true"] > .fleet-tree-row .fleet-tree-link');
			if (!link) throw new Error('no expanded tree item');
			link.focus();
			return link.textContent.trim();
		})()`); err != nil {
			t.Fatalf("focus tree item: %v", err)
		}
		if err := browser.runAgent("press", "ArrowLeft"); err != nil {
			t.Fatal(err)
		}
		collapsedVal, err := browser.runAgentOutput("eval", `document.activeElement.closest('.fleet-tree-item').getAttribute('aria-expanded')`)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(collapsedVal, "false") {
			t.Fatalf("ArrowLeft did not collapse expanded tree item: aria-expanded=%s", collapsedVal)
		}
		if err := browser.runAgent("press", "ArrowRight"); err != nil {
			t.Fatal(err)
		}
		expandedVal, err := browser.runAgentOutput("eval", `document.activeElement.closest('.fleet-tree-item').getAttribute('aria-expanded')`)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(expandedVal, "true") {
			t.Fatalf("ArrowRight did not re-expand tree item: aria-expanded=%s", expandedVal)
		}
		if err := browser.runAgent("press", "ArrowDown"); err != nil {
			t.Fatal(err)
		}
		arrowStep, err := evalJSON[focusStepReport](bZeroCheck(browser), activeFocusCheckJS)
		if err != nil {
			t.Fatal(err)
		}
		if !arrowStep.VisibleFocus || arrowStep.Tag != "A" {
			t.Fatalf("ArrowDown tree link focus = %#v, want <a> with visible outline", arrowStep)
		}

		// Column menu open via Enter, toggle Version via Space, close via Escape.
		if _, err := browser.runAgentOutput("eval", `document.querySelector('[data-fleet-columns-menu] [data-fleet-menu-button="true"]').focus();true`); err != nil {
			t.Fatal(err)
		}
		if err := browser.runAgent("press", "Enter"); err != nil {
			t.Fatal(err)
		}
		if _, err := browser.runAgentOutput("eval", `document.getElementById('fleet-col-toggle-version').focus();true`); err != nil {
			t.Fatal(err)
		}
		if err := browser.runAgent("press", "Space"); err != nil {
			t.Fatal(err)
		}
		if err := browser.waitMs("100"); err != nil {
			t.Fatal(err)
		}
		colHidden, err := browser.runAgentOutput("eval", `document.querySelector('th[data-fleet-col="version"]').hidden`)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(colHidden) != browserTrue {
			t.Fatalf("column toggle by Space did not hide version header: %s", colHidden)
		}
		if err := browser.runAgent("press", "Escape"); err != nil {
			t.Fatal(err)
		}
		menuHidden, err := browser.runAgentOutput("eval", `document.querySelector('[data-fleet-columns-menu] .fleet-columns-list').hidden`)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(menuHidden) != browserTrue {
			t.Fatalf("Escape did not close column menu: hidden=%s", menuHidden)
		}

		// Side panel open via Enter on row eye control.
		if _, err := browser.runAgentOutput("eval", `document.querySelector('[data-fleet-eye="edge-lon-01"]').focus();true`); err != nil {
			t.Fatal(err)
		}
		if err := browser.Press("Enter"); err != nil {
			t.Fatal(err)
		}
		panelState, err := browser.runAgentOutput("eval", `document.getElementById('fleet-side-panel').getAttribute('data-fleet-panel')`)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(panelState, "open") {
			t.Fatalf("Enter on eye control did not open side panel: state=%s", panelState)
		}

		// Run diagnostic dialog keyboard interaction on /fleet/estate/devices/.
		if err := browser.Open("/fleet/estate/devices/"); err != nil {
			t.Fatal(err)
		}
		if err := browser.Click("Select edge-lon-01"); err != nil {
			t.Fatalf("select edge-lon-01 at 1280px: %v", err)
		}
		if err := browser.Click(`button "More"`); err != nil {
			t.Fatalf("open More menu at 1280px: %v", err)
		}
		if err := browser.Click(`button "Run diagnostic"`); err != nil {
			t.Fatalf("open Run diagnostic dialog at 1280px: %v", err)
		}
		activeID, err := browser.runAgentOutput("eval", `document.activeElement ? document.activeElement.id : ''`)
		if err != nil || !strings.Contains(activeID, "fleet-confirm-tool") {
			// Whether the dialog opened tells a click that missed its control
			// from a dialog that lost the focus.
			page, pageErr := browser.runAgentOutput("eval", `JSON.stringify({
				dialogOpen: document.getElementById('fleet-confirm').open,
				inputMode: document.getElementById('fleet-confirm').dataset.confirmInputMode || '',
				active: document.activeElement ? document.activeElement.outerHTML.slice(0, 200) : '',
				rowsTicked: document.querySelectorAll('[data-fleet-select-row]:checked').length,
				stream: document.documentElement.getAttribute('data-fleet-stream') || '',
				staleBanner: !document.getElementById('fleet-stale').hidden
			})`)
			t.Fatalf("Run diagnostic focused element = %q, want fleet-confirm-tool (err=%v); page=%s (err=%v)", activeID, err, page, pageErr)
		}
		if err := browser.selectID("fleet-confirm-tool", "system-health"); err != nil {
			t.Fatalf("select system-health in Run diagnostic dialog: %v", err)
		}
		cmdText, err := browser.runAgentOutput("eval", `document.querySelector('[data-confirm-slot="tool-command"]').textContent`)
		if err != nil || !strings.Contains(cmdText, "show health") {
			t.Fatalf("tool command text = %q, want show health (err=%v)", cmdText, err)
		}
		if err := browser.runAgent("press", "Escape"); err != nil {
			t.Fatalf("Escape on Run diagnostic dialog: %v", err)
		}
		stillOpen, err := browser.runAgentOutput("eval", `Boolean(document.getElementById('fleet-confirm').open)`)
		if err != nil || strings.TrimSpace(stillOpen) != "false" {
			t.Fatalf("Run diagnostic dialog open after Escape = %q, want false (err=%v)", stillOpen, err)
		}
	})
}

func bZeroCheck(b *Browser) *Browser { return b }
