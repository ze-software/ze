// Design: website/AI.md -- the activity page follows the shared site theme and the published size history.
// Related: drawn_activity_test.go holds the helpers and the plain fixture repository of these tests.
//go:build integration

package site

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	webtesting "github.com/ze-software/ze/internal/component/web/testing"
	sitehistory "github.com/ze-software/ze/internal/le/site/history"
)

// activityObserve opens the published page in Chromium with script added at the
// end of its body, and reads into observed the JSON that script posts to
// /observation. The page itself is served as the build wrote it.
//
// The script ends by writing the word that says it finished. It joins that word
// from two halves, so that the page's source never holds it whole.
func activityObserve(t *testing.T, paths Paths, options, script string, observed any) {
	t.Helper()
	published, _ := activityPublished(t, paths)
	if err := renderCSS(paths.Source, paths.Output); err != nil {
		t.Fatal(err)
	}
	if err := renderJS(paths.Source, paths.Output); err != nil {
		t.Fatal(err)
	}
	if strings.Count(published, "</body>") != 1 {
		t.Fatal("the page does not close its body once")
	}
	page := strings.Replace(published, "</body>", script+"</body>", 1)

	answers := make(chan json.RawMessage, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+activityRoute+"{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, err := io.WriteString(w, page); err != nil {
			t.Errorf("serve activity: %v", err)
		}
	})
	mux.HandleFunc("POST /observation", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		select {
		case answers <- body:
		default:
			t.Error("duplicate observation")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/", http.FileServer(http.Dir(paths.Output)))
	server := httptest.NewServer(mux)
	defer server.Close()

	journey, err := webtesting.ParseWBFile(options + "action=open:path=" + activityRoute + "\nexpect=html:contains=observation-complete\n")
	if err != nil {
		t.Fatal(err)
	}
	// Chromium alone can take more than half a minute to start on a loaded
	// machine, so the bound covers a slow start as well as the page.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if result := webtesting.RunWBCase(ctx, journey, server.URL, ""); !result.Passed {
		t.Errorf("activity Chromium journey: %s", result.Error)
	}
	select {
	case answer := <-answers:
		if err := json.Unmarshal(answer, observed); err != nil {
			t.Fatalf("the observation does not read: %v", err)
		}
	default:
		t.Fatal("Chromium posted no observation")
	}
}

// activityObservationEnd posts the value named report and says the script ended.
const activityObservationEnd = `
  await fetch('/observation', {method: 'POST', body: JSON.stringify(report)});
  const done = document.createElement('p'); done.textContent = 'observation-' + 'complete'; document.body.append(done);
});
</script>`

type activityThemeSample struct {
	Theme          string `json:"theme"`
	Card           string `json:"card"`
	Ink            string `json:"ink"`
	Border         string `json:"border"`
	ExpectedCard   string `json:"expectedCard"`
	ExpectedInk    string `json:"expectedInk"`
	ExpectedBorder string `json:"expectedBorder"`
	Idle           string `json:"idle"`
	Active         string `json:"active"`
}

// TestActivityStyleUsesTheme drives the published page and its stylesheets
// through real Chromium. It reads computed styles in both themes, for the card
// of the chosen day and for squares with and without a commit, so matching the
// source of a stylesheet cannot pass it.
//
// VALIDATES: the calendar's card, text and border are the theme's own, and a
// day with commits differs from a day without on both themes.
// PREVENTS: a calendar that keeps its light colors on the dark theme.
func TestActivityStyleUsesTheme(t *testing.T) {
	var observed []activityThemeSample
	activityObserve(t, activityFixturePaths(t), "", activityThemeObservation, &observed)
	if len(observed) != 2 {
		t.Fatalf("theme samples = %d, want light and dark", len(observed))
	}
	for index, sample := range observed {
		if sample.Theme != []string{"light", "dark"}[index] {
			t.Errorf("theme sample %d = %q", index, sample.Theme)
		}
		if sample.Card != sample.ExpectedCard {
			t.Errorf("%s card = %s, theme surface %s", sample.Theme, sample.Card, sample.ExpectedCard)
		}
		if sample.Ink != sample.ExpectedInk {
			t.Errorf("%s ink = %s, theme text %s", sample.Theme, sample.Ink, sample.ExpectedInk)
		}
		if sample.Border != sample.ExpectedBorder {
			t.Errorf("%s border = %s, theme border %s", sample.Theme, sample.Border, sample.ExpectedBorder)
		}
		if sample.Idle == sample.Active {
			t.Errorf("%s active and idle squares are indistinguishable", sample.Theme)
		}
	}
	if observed[0].Card == observed[1].Card {
		t.Error("the card did not respond to the theme change")
	}
	if observed[0].Ink == observed[1].Ink {
		t.Error("the ink did not respond to the theme change")
	}
	if observed[0].Active == observed[1].Active {
		t.Error("the calendar's colors did not respond to the theme change")
	}
}

// The observer turns transitions off, sets the theme the site's own switch
// sets, and reports the values the browser resolved. It changes no markup of
// the page and no other declaration.
const activityThemeObservation = `<style>*, *::before, *::after { transition: none !important; }</style><script>
window.addEventListener('load', async () => {
  const root = document.documentElement, report = [];
  document.getElementById('tab-commits').click();
  const card = document.getElementById('cal-day'), probe = document.createElement('span');
  card.append(probe);
  const role = name => { probe.style.color = 'var(' + name + ')'; return getComputedStyle(probe).color; };
  const color = (selector, property) => getComputedStyle(document.querySelector(selector))[property];
  for (const theme of ['light', 'dark']) {
    root.dataset.theme = theme;
    report.push({theme, card: color('#cal-day', 'backgroundColor'), ink: color('#cal-sum b', 'color'), border: color('#cal-day', 'borderTopColor'),
      expectedCard: role('--panel'), expectedInk: role('--text'), expectedBorder: role('--line'),
      idle: color('#cal .v0', 'backgroundColor'), active: color('#cal .v1', 'backgroundColor')});
  }` + activityObservationEnd

// TestActivityBoxesHoldStillUnderThePointer drives the published page in
// Chromium, on a desktop and on a phone, with figures as large as the real
// repository's. It moves the pointer over both charts and over the calendar,
// from days with long texts to days with short ones.
//
// VALIDATES: the charts, the table's columns, the calendar and the day panel
// keep their place and size whichever day the pointer chooses.
// PREVENTS: a day whose text is longer or shorter resizing its box, so that the
// page moves under the pointer and the pointer chooses another day.
func TestActivityBoxesHoldStillUnderThePointer(t *testing.T) {
	for name, viewport := range map[string]string{"desktop": "width=1200:height=900", "phone": "width=360:height=800"} {
		t.Run(name, func(t *testing.T) {
			var failures []string
			activityObserve(t, activityCalendarFixture(t), "option=viewport:"+viewport+"\n", activityStillObservation, &failures)
			for _, failure := range failures {
				t.Error(failure)
			}
		})
	}
}

// The first script runs before the page's own, which is deferred, and replaces
// the fixture's figures. The parts are in the order drawn_activity.go lists.
const activityStillObservation = `<script>
{
  const node = document.getElementById('act-data'), data = JSON.parse(node.textContent), dates = data.days.map(day => day.date);
  const held = [1911402, 4188888, 552444, 157888, 649444, 315888, 3388444, 716888], added = [208444, 288888, 88444, 48888, 98444, 88888, 40444, 88888], none = held.map(() => 0);
  data.days.forEach((day, i) => { day.parts = held.map((lines, p) => i % 2 ? [lines, added[p], added[p] - 11] : [p, 0, 0]); });
  data.commits = {
    [dates[0]]: {commits: 1, touched: [1, 0, 0, 0, 0, 0, 0, 0], added: [1, 0, 0, 0, 0, 0, 0, 0], removed: none},
    [dates[1]]: {commits: 188, touched: [88, 88, 88, 88, 88, 88, 1, 88], added, removed: added.map(lines => lines - 11)},
  };
  node.textContent = JSON.stringify(data);
}
window.addEventListener('load', async () => {
  const report = [], $ = id => document.getElementById(id), press = selector => document.querySelector('.act ' + selector).click();
  // The first box watched is the one whose text must change.
  const sweep = (what, watched, moves) => {
    const first = new Map(), texts = new Set();
    for (const move of moves) {
      move();
      texts.add($(watched[0]).textContent);
      const boxes = watched.map(id => [id, $(id)]);
      if (watched.includes('parts')) [...$('parts').lastChild.children].forEach((cell, i) => boxes.push(['column ' + i, cell]));
      for (const [name, node] of boxes) {
        const box = node.getBoundingClientRect(), now = [box.left, box.top + scrollY, box.width, box.height];
        if (!first.has(name)) first.set(name, now);
        else if (now.some((v, i) => Math.abs(v - first.get(name)[i]) > 1)) { report.push(what + ': ' + name + ' moved from ' + first.get(name).map(Math.round) + ' to ' + now.map(Math.round)); first.set(name, now); }
      }
    }
    if (texts.size < 2) report.push(what + ': the pointer chose no other day');
  };
  const over = id => Array.from({length: 21}, (_, i) => () => {
    const box = $(id).getBoundingClientRect();
    $(id).dispatchEvent(new PointerEvent('pointermove', {bubbles: true, clientX: box.left + 46 + i / 20 * (box.width - 46), clientY: box.top + 50}));
  });
  try {
    for (const button of document.querySelectorAll('#parts tr.off button')) button.click();
    for (const mode of ['lines', 'share', 'change']) {
      press('[data-mode="' + mode + '"]');
      sweep('the year by ' + mode, ['year-say', 'year-chart', 'parts', 'types'], over('year-chart'));
    }
    $('tab-commits').click();
    for (const metric of ['commits', 'lines']) {
      press('[data-metric="' + metric + '"]');
      sweep('the added-up chart by ' + metric, ['total-say', 'total-chart', 'cal', 'cal-day', 'cal-key'], over('total-chart'));
      sweep('the calendar by ' + metric, ['cal-day', 'cal', 'cal-key', 'total-say', 'total-chart'], [...document.querySelectorAll('#cal button')].map(square => () => square.dispatchEvent(new PointerEvent('pointerenter'))));
    }
  } catch (error) { report.push('the observation stopped: ' + error); }` + activityObservationEnd

// activityCalendarFixture answers a repository made for the charts: every Go
// figure of its newest day differs from the others in its row, one day removes
// more of our lines than it adds, and one day removes lines of others.
//
// The files those two days cut down were committed in August 2025, before the
// calendar's year and before the first recorded day. The calendar never counts
// their lines as added, so its sums fall below zero.
//
// Lines held after each commit, and what the calendar counts that day:
//
//	            Ze  tests  documentation  others    ours + -   others + -
//	20 August    4     10             43      22      18   0      17   0
//	21 August    4     10             43      22       3   0       0   0
//	22 August    4     10              8      22       2  37       0   0
//	23 August    4     10              8      18       0   0       0   4
//
// The 18 of 20 August hold the one line of the symbolic link, which the sizes
// leave out. README.md turns binary on 21 August: the sizes lose its three
// lines, and Git counts none.
func activityCalendarFixture(t *testing.T) Paths {
	t.Helper()
	repository, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	activityFixtureGit(t, repository, "init", "-q")
	activityFixtureGit(t, repository, "config", "user.name", "Fixture")
	activityFixtureGit(t, repository, "config", "user.email", "fixture@example.test")
	activityTestWrite(t, repository, "docs/old.md", strings.Repeat("old\n", 40))
	activityTestWrite(t, repository, "vendor/y/NOTES", strings.Repeat("words\n", 5))
	activityTestCommit(t, repository, "2025-08-10")

	activityTestWrite(t, repository, "main.go", "package main\n\n// One comment line.\nfunc main() {}\n")
	activityTestWrite(t, repository, "a_test.go", "package main\n\n\n// One.\n// Two.\n// Three.\n")
	activityTestWrite(t, repository, "b_test.go", "package main\nvar b int\nvar c int\nvar d int\n")
	activityTestWrite(t, repository, "vendor/x/x.go", "package x\n\n\n\n\n"+strings.Repeat("// More.\n", 5)+"var a int\nvar b int\nvar c int\nvar d int\n")
	activityTestWrite(t, repository, "vendor/y/y.go", "package y\n")
	activityTestWrite(t, repository, "vendor/z/z.go", "package z\n")
	activityTestWrite(t, repository, "vendor/w/w.go", "package w\n")
	activityTestWrite(t, repository, "README.md", "a\nb\nc\n")
	if err := os.Symlink("README.md", filepath.Join(repository, "link.md")); err != nil {
		t.Fatal(err)
	}
	first := activityTestCommit(t, repository, "2026-08-20")
	activityTestWrite(t, repository, "README.md", "a\x00b\n")
	activityTestWrite(t, repository, "docs/page.md", "a\nb\nc\n")
	second := activityTestCommit(t, repository, "2026-08-21")
	activityTestWrite(t, repository, "docs/page.md", "a\nb\nc\nd\ne\n")
	activityTestWrite(t, repository, "docs/old.md", strings.Repeat("old\n", 3))
	third := activityTestCommit(t, repository, "2026-08-22")
	activityTestWrite(t, repository, "vendor/y/NOTES", "words\n")
	fourth := activityTestCommit(t, repository, "2026-08-23")

	program := sitehistory.SectionValues{Files: 1, Lines: 4, Go: sitehistory.GoLines{Code: 2, Blank: 1, Comment: 1}}
	tests := sitehistory.SectionValues{Files: 2, Lines: 10, Go: sitehistory.GoLines{Code: 5, Blank: 2, Comment: 3}}
	copied := sitehistory.SectionValues{Files: 4, Lines: 17, Go: sitehistory.GoLines{Code: 8, Blank: 4, Comment: 5}}
	gained := func(values sitehistory.SectionValues) sitehistory.SectionValues {
		values.Gained = values.Lines
		return values
	}
	history, err := sitehistory.NewHistory(sitehistory.RulesIdentifier(), sitehistory.Sections(), []sitehistory.DayRecord{
		{Date: activityTestDate(t, "2026-08-20"), Commit: first, Modules: 4, Sections: map[string]sitehistory.SectionValues{
			"go-production": gained(program), "go-tests": gained(tests), "third-party-go": gained(copied),
			"documentation": {Files: 2, Lines: 43, Gained: 43}, "third-party-other": {Files: 1, Lines: 5, Gained: 5}}},
		{Date: activityTestDate(t, "2026-08-21"), Commit: second, Modules: 4, Sections: map[string]sitehistory.SectionValues{
			"go-production": program, "go-tests": tests, "third-party-go": copied,
			"documentation": {Files: 3, Lines: 43, Gained: 3, Lost: 3}, "third-party-other": {Files: 1, Lines: 5}}},
		{Date: activityTestDate(t, "2026-08-22"), Commit: third, Modules: 4, Sections: map[string]sitehistory.SectionValues{
			"go-production": program, "go-tests": tests, "third-party-go": copied,
			"documentation": {Files: 3, Lines: 8, Gained: 2, Lost: 37}, "third-party-other": {Files: 1, Lines: 5}}},
		{Date: activityTestDate(t, "2026-08-23"), Commit: fourth, Modules: 4, Sections: map[string]sitehistory.SectionValues{
			"go-production": program, "go-tests": tests, "third-party-go": copied,
			"documentation": {Files: 3, Lines: 8}, "third-party-other": {Files: 1, Lines: 1, Lost: 4}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sitehistory.WriteHistory(repository, history); err != nil {
		t.Fatal(err)
	}

	previous := buildClock
	buildClock = func() time.Time { return activityFixtureDay }
	t.Cleanup(func() { buildClock = previous })
	return Paths{Repository: repository, Source: filepath.Join(repositoryRoot(t), "website"), Output: t.TempDir()}
}

// TestActivitySizeChartFollowsTheHistoryFile drives the published page in
// Chromium at 320px, the narrowest width the site supports.
//
// The page is built over the fixture's history, then one section's label is
// changed in the published copy of the file, so a table that shows the new
// label can only have read the file. activityCalendarFixture states the figures
// the page must show.
//
// VALIDATES: the page opens on the sizes; both views are reached by pointer and
// by keyboard; the tables by type of file follow the published file on every
// recorded day; the scale follows the parts shown; every chart stays inside its
// plot, says its figures, moves by pointer and by slider, and keeps the chosen
// day when its metric changes; the added-up lines fall below zero when more are
// removed; nothing is wider than a 320px screen.
// PREVENTS: a script that draws other figures than the build recorded.
func TestActivitySizeChartFollowsTheHistoryFile(t *testing.T) {
	paths := activityCalendarFixture(t)
	history := readActivityFixtureHistory(t, paths.Repository)
	if strings.Count(history, `"label":"Documentation"`) != 1 {
		t.Fatal("the fixture history does not label Documentation once")
	}
	activityTestWrite(t, paths.Output, historyDataFile, strings.Replace(history, `"label":"Documentation"`, `"label":"Renamed section"`, 1))
	var failures []string
	activityObserve(t, paths, "option=viewport:width=320:height=800\n", activitySizeObservation, &failures)
	for _, failure := range failures {
		t.Error(failure)
	}
}

func readActivityFixtureHistory(t *testing.T, repository string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(repository, "website", filepath.FromSlash(historyDataFile)))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

const activitySizeObservation = `<script>
window.addEventListener('load', async () => {
  const report = [], $ = id => document.getElementById(id);
  const check = (ok, message) => { if (!ok) report.push(message); };
  const same = (got, want, what) => check(got === want, what + ' reads "' + got + '", want "' + want + '"');
  const key = (node, name) => node.dispatchEvent(new KeyboardEvent('keydown', {key: name, bubbles: true, cancelable: true}));
  const press = selector => document.querySelector('.act ' + selector).click();
  const fits = view => check(document.documentElement.scrollWidth <= window.innerWidth + 1, view + ' is ' + document.documentElement.scrollWidth + 'px wide on a ' + window.innerWidth + 'px screen');
  const until = async (ready, what) => {
    for (let turn = 0; turn < 400; turn++) { if (ready()) return true; await new Promise(next => setTimeout(next, 25)); }
    report.push('timed out: ' + what);
    return false;
  };
  const cells = (table, name) => {
    for (const row of document.querySelectorAll(table + ' tr')) if (row.cells[0] && row.cells[0].textContent === name) return [...row.cells].slice(1).map(cell => cell.textContent).join(' ');
    return 'no such row';
  };
  const slide = (id, index) => { $(id).value = index; $(id).dispatchEvent(new Event('input', {bubbles: true})); };
  const shown = id => $(id).getClientRects().length > 0;
  const year = want => {
    same($('year-say').textContent, want, 'the year');
    same($('day').getAttribute('aria-valuetext'), want.slice(0, want.indexOf(':')), 'the spoken day of the year');
  };
  const total = want => {
    same($('total-say').textContent, want, 'the added-up count');
    same($('total-chart').getAttribute('aria-label'), want, 'the name of the added-up chart');
    same($('total-day').getAttribute('aria-valuetext'), want, 'the spoken day of the added-up chart');
  };
  // The plot of a chart runs from 46 to the right edge, 12 below the top and 28 above the bottom.
  const move = (id, share) => {
    const box = $(id).getBoundingClientRect();
    $(id).dispatchEvent(new PointerEvent('pointermove', {bubbles: true, clientX: box.left + 46 + share * (box.width - 46), clientY: box.top + 50}));
  };
  const inside = (id, selector, count) => {
    const paths = [...$(id).querySelectorAll(selector)], {width, height} = $(id).viewBox.baseVal;
    same(paths.length, count, 'the number of ' + selector + ' in ' + id);
    for (const path of paths) {
      const box = path.getBBox();
      check(box.x >= 45.5 && box.x + box.width <= width + 0.5 && box.y >= 11.5 && box.y + box.height <= height - 27.5,
        selector + ' of ' + id + ' leaves its plot: ' + [box.x, box.y, box.width, box.height] + ' in ' + [width, height]);
    }
  };
  const ticks = id => [...$(id).querySelectorAll('text[x="38"]')];
  const zero = id => +ticks(id).find(label => label.textContent === '0').getAttribute('y') - 4;
  const top = () => Math.max(...ticks('year-chart').map(label => +label.textContent));
  const heights = selector => $('total-chart').querySelector(selector).getAttribute('d').slice(1).split('L').map(point => +point.split(' ')[1]);
  try {
    check(window.innerWidth === 320, 'the screen is ' + window.innerWidth + 'px wide, want 320');
    check(!$('view-size').hidden && $('view-commits').hidden, 'the page must open on the sizes');

    // The sizes, on each recorded day.
    const byType = document.querySelector('.act [data-cut="types"]');
    await until(() => !byType.disabled, 'the published history was not read');
    check($('types-error').hidden, 'the page says it could not read the published history');
    $('types').open = true;
    await until(() => $('by-type').textContent.includes('Renamed section'), 'the tables by type do not follow the published file');
    same(cells('#by-type', 'Renamed section'), '3 8 0 0', 'the newest day');
    same(cells('#go', 'Files'), '1 2 3 4', 'the Go files');
    same(cells('#go', 'Code'), '2 5 7 8', 'the Go code');
    same(cells('#go', 'Blank'), '1 2 3 4', 'the blank Go lines');
    same(cells('#go', 'Comments'), '1 3 4 5', 'the Go comments');
    same(cells('#go', 'Total'), '4 10 14 17', 'the Go lines');
    year('Sunday 23 August 2026: our work held 22 lines. The day added 0 lines and removed 0.');
    same($('year-chart').getAttribute('aria-label'), 'Lines held on each day of the year, one layer for each row of the table. The table beside it gives the numbers of the chosen day.', 'the name of the year chart');
    slide('day', 2);
    same(cells('#by-type', 'Renamed section'), '3 8 2 37', 'the third day');
    year('Saturday 22 August 2026: our work held 22 lines. The day added 2 lines and removed 37.');
    slide('day', 0);
    same(cells('#by-type', 'Renamed section'), '2 43 43 0', 'the first day');
    year('Thursday 20 August 2026: our work held 57 lines. The day added 57 lines and removed 0.');
    move('year-chart', 1 / 3);
    year('Friday 21 August 2026: our work held 57 lines. The day added 3 lines and removed 3.');
    same($('day').value, '1', 'the slider after the pointer');
    same(cells('#by-type', 'Renamed section'), '3 43 3 3', 'the day under the pointer');
    inside('year-chart', 'path.layer', 6);
    fits('the size view');

    // The scale follows the parts shown.
    const documentation = () => [...$('parts').querySelectorAll('button')].find(button => button.textContent === 'Documentation');
    same(top(), 40, 'the top of the axis');
    documentation().click();
    same(documentation().getAttribute('aria-pressed'), 'false', 'the hidden part');
    year('Friday 21 August 2026: the rows shown held 14 lines. The day added 0 lines and removed 0.');
    same(top(), 10, 'the top of the axis without the documentation');
    inside('year-chart', 'path.layer', 5);
    documentation().click();
    same(top(), 40, 'the top of the axis with the documentation again');

    // Added above the zero line, removed below it.
    press('[data-mode="change"]');
    year('Friday 21 August 2026: our work held 57 lines. The day added 3 lines and removed 3.');
    same($('year-chart').getAttribute('aria-label'), 'Lines added above the axis and removed below it, on each day of the year. The table beside it gives the numbers of the chosen day.', 'the name of the chart of changes');
    const gained = $('year-chart').querySelector('path.gained').getBBox(), lost = $('year-chart').querySelector('path.lost').getBBox(), line = zero('year-chart');
    check(gained.height > 1 && Math.abs(gained.y + gained.height - line) < 0.2, 'the added lines run from ' + gained.y + ' over ' + gained.height + ', and must stand on the zero line at ' + line);
    check(lost.height > 1 && Math.abs(lost.y - line) < 0.2, 'the removed lines run from ' + lost.y + ' over ' + lost.height + ', and must hang from the zero line at ' + line);
    press('[data-mode="lines"]');
    byType.click();
    same(cells('#parts', 'Renamed section'), '43 3 3', 'the year by type of file');

    // The calendar, by commits.
    key($('tab-size'), 'ArrowRight');
    check($('view-size').hidden && !$('view-commits').hidden, 'the arrow key must open the calendar');
    check(shown('tab-size') && shown('tab-commits'), 'both tabs must show with the calendar');
    check(shown('view-commits') && !shown('view-size'), 'the calendar must show alone');
    same($('cal-sum').textContent, '4 commits from 20 August 2026 to 25 August 2026, on 4 of the 6 days. The busiest was 20 August 2026, with 1.', 'the calendar');
    total('From 20 August 2026 to 25 August 2026: 4 commits.');
    const squares = [...document.querySelectorAll('#cal button')], names = () => squares.map(square => square.getAttribute('aria-label')).join('; ');
    same(squares.length, 6, 'the number of squares');
    same(names(), 'Thursday 20 August 2026: 1 commit; Friday 21 August 2026: 1 commit; Saturday 22 August 2026: 1 commit; Sunday 23 August 2026: 1 commit; Monday 24 August 2026: 0 commits; Tuesday 25 August 2026: 0 commits', 'the squares by commits');
    inside('total-chart', 'path.total-line', 1);
    move('total-chart', 2 / 5);
    total('From 20 August 2026 to 22 August 2026: 3 commits.');
    same($('cal-day').querySelector('h3').textContent, 'Saturday 22 August 2026', 'the day under the pointer');

    // The calendar, by lines.
    press('[data-metric="lines"]');
    total('From 20 August 2026 to 22 August 2026, added minus removed: -14 lines. 23 were added and 37 removed. With the code copied from others, the dashed line: 3.');
    same($('cal-sum').textContent, '23 lines added from 20 August 2026 to 25 August 2026, and 37 removed. The difference is -14. Lines were added on 3 of the 6 days. The most in one day was 18, on 20 August 2026.', 'the calendar by lines');
    same(names(), 'Thursday 20 August 2026: 18 lines; Friday 21 August 2026: 3 lines; Saturday 22 August 2026: 2 lines; Sunday 23 August 2026: 0 lines; Monday 24 August 2026: 0 lines; Tuesday 25 August 2026: 0 lines', 'the squares by lines');
    inside('total-chart', 'path.total-line', 2);
    // A greater height is lower on the screen.
    const ours = heights('path.total-line:not(.all)'), all = heights('path.total-line.all'), floor = zero('total-chart');
    check(ours[1] < ours[0] && ours[2] > ours[1] && ours[3] === ours[2], 'the line must rise, fall on the third day and rest: ' + ours);
    check(ours[1] < floor && ours[2] > floor, 'the line must fall from above the zero line at ' + floor + ' to below it: ' + ours);
    check(all[2] > all[1] && all[3] > all[2] && all[3] > floor, 'the dashed line must fall on the third and fourth day, to below the zero line at ' + floor + ': ' + all);
    slide('total-day', 1);
    total('From 20 August 2026 to 21 August 2026, added minus removed: 21 lines. 21 were added and 0 removed. With the code copied from others, the dashed line: 38.');
    slide('total-day', 3);
    total('From 20 August 2026 to 23 August 2026, added minus removed: -14 lines. 23 were added and 37 removed. With the code copied from others, the dashed line: -1.');
    same($('cal-day').querySelector('h3').textContent, 'Sunday 23 August 2026', 'the day of the slider');
    press('[data-metric="commits"]');
    total('From 20 August 2026 to 23 August 2026: 4 commits.');

    // One day, by pointer and by keyboard.
    squares[0].click();
    const card = $('cal-day');
    same(card.querySelector('h3').textContent, 'Thursday 20 August 2026', 'the chosen day');
    same(card.querySelector('strong').textContent, '1 commit', 'the commits of the day');
    same(card.querySelector('p').textContent, '18 lines added, 0 removed. Code from others: 17 added, 0 removed.', 'the lines of the day');
    key(squares[0], 'ArrowRight');
    const reached = document.activeElement.getAttribute('aria-label') || '';
    check(reached.includes('21 August 2026'), 'the arrow key reaches "' + reached + '"');
    fits('the calendar');
    $('tab-size').click();
    check(shown('view-size') && !shown('view-commits'), 'the pointer must open the sizes again');
  } catch (error) {
    report.push('the observation stopped: ' + error);
  }` + activityObservationEnd
