// Design: docs/contributing/gh-pages.md -- the homepage countdown to the first release.
// Related: home_release_rulings_test.go -- the owner rulings on the same section
package site

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/spec/roadmap"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// releaseFixtureComponents declares the homepage fixture's components: BGP
// with one spec open and one closed, BMP with one spec added since the quarter
// began and one moved after the release, RPKI whose only spec closed, and fleet
// after the release. Every open spec names its component in its Subsystem
// row, bmp-moved and fleet-runtime filed after the release included, so the
// specs lists are empty; rpki-done, closed with no row, is named in
// closed-before-rows.
const releaseFixtureComponents = `{
  "quarter": "2026-08-02",
  "release": [
    {"id": "bgp", "short": "BGP", "title": "BGP", "specs": []},
    {"id": "bmp", "short": "BMP", "title": "BGP Monitoring Protocol", "specs": []},
    {"id": "rpki", "short": "RPKI", "title": "Route origin validation", "specs": []}
  ],
  "after": [
    {"id": "fleet", "short": "Fleet", "title": "Fleet management",
     "note": "One hub for several routers", "specs": []}
  ],
  "closed-before-rows": {"rpki-done": "rpki"}
}
`

// releaseFixtureGit runs git in a fixture repository with no user or system
// configuration. A date, YYYY-MM-DD, stamps the author and the committer.
func releaseFixtureGit(t *testing.T, root, date string, arguments ...string) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, arguments...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_NAME=Release Fixture", "GIT_AUTHOR_EMAIL=release@example.test",
		"GIT_COMMITTER_NAME=Release Fixture", "GIT_COMMITTER_EMAIL=release@example.test")
	if date != "" {
		command.Env = append(command.Env, "GIT_AUTHOR_DATE="+date+"T10:00:00Z", "GIT_COMMITTER_DATE="+date+"T10:00:00Z")
	}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", arguments, err, output)
	}
}

// releaseFixtureDay commits one day of a fixture's plan tree: a path with
// content is written, a path with none is removed.
func releaseFixtureDay(t *testing.T, root, date string, changes map[string]string) {
	t.Helper()
	for name, content := range changes {
		path := filepath.Join(root, filepath.FromSlash(name))
		if content == "" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			continue
		}
		writeFixtureFile(t, path, content)
	}
	releaseFixtureGit(t, root, date, "add", "-A", "plan")
	releaseFixtureGit(t, root, date, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "Plan on "+date)
}

// releaseSpecSource is a spec file the roadmap collector reads.
func releaseSpecSource(title, status string) string {
	return "# Spec: " + title + "\n\n| Field | Value |\n|---|---|\n| Status | " + status +
		" |\n| Priority | P1 |\n| Release reason | Fixture |\n| Updated | 2026-08-01 |\n"
}

// releaseSpecIn is releaseSpecSource with a Subsystem row naming component.
func releaseSpecIn(title, status, component string) string {
	return releaseSpecSource(title, status) + "| Subsystem | " + component + " |\n"
}

// writeHomeReleaseFixture gives a homepage fixture the countdown's two inputs:
// the components file in the website source, and a plan history in the
// repository. On 1 August, the day before the quarter, four release specs are
// open. On 2 August bgp-closed closes, bmp-moved moves after the release and
// bmp-added is written. On 3 August rpki-done closes. HEAD holds bgp-open and
// bmp-added in the release, and bmp-moved and fleet-runtime after it.
func writeHomeReleaseFixture(t *testing.T, root, source string) {
	t.Helper()
	writeFixtureFile(t, filepath.Join(source, "data", releaseComponentsFile), releaseFixtureComponents)
	releaseFixtureGit(t, root, "", "init", "-q", "--initial-branch=main")
	releaseFixtureDay(t, root, "2026-08-01", map[string]string{
		"plan/README.md":                        "# Plan\n",
		"plan/release/fixes/spec-bgp-open.md":   releaseSpecIn("BGP open", "ready", "bgp"),
		"plan/release/fixes/spec-bgp-closed.md": releaseSpecIn("BGP closed", "in-progress", "bgp"),
		"plan/release/fixes/spec-bmp-moved.md":  releaseSpecSource("BMP moved", "design"),
		"plan/release/fixes/spec-rpki-done.md":  releaseSpecSource("RPKI done", "verification"),
	})
	releaseFixtureDay(t, root, "2026-08-02", map[string]string{
		"plan/release/fixes/spec-bgp-closed.md":           "",
		"plan/release/fixes/spec-bmp-moved.md":            "",
		"plan/post-release/engineering/spec-bmp-moved.md": releaseSpecIn("BMP moved", "design", "bmp"),
		"plan/release/fixes/spec-bmp-added.md":            releaseSpecIn("BMP added", "skeleton", "bmp"),
	})
	releaseFixtureDay(t, root, "2026-08-03", map[string]string{
		"plan/release/fixes/spec-rpki-done.md":                "",
		"plan/post-release/engineering/spec-fleet-runtime.md": releaseSpecIn("Fleet runtime", "deferred", "fleet"),
	})
}

// releaseRowOf builds one component's row: an open spec at each stage given,
// and the closed specs named.
func releaseRowOf(component *releaseComponent, open []int, closed ...string) releaseRow {
	row := releaseRow{component: component, closed: closed}
	for index, stage := range open {
		row.add(releaseSpec{title: component.Short + " spec " + strconv.Itoa(index), stage: stage, rank: index})
	}
	return row
}

// releaseRenderFixture is a hand-built countdown since 1 October: Alpha has
// three specs left and one closed, Beta none left and two closed, Gamma one
// left and none closed; fourteen specs wait after the release. The share
// still open falls from 100% (6 of 6) to 83% (5 of 6) to 57% (4 of 7).
func releaseRenderFixture() (releaseComponents, releaseHistory, []releaseRow, []int) {
	components := releaseComponents{
		Quarter: "2026-10-01",
		Release: []releaseComponent{
			{ID: "a", Short: "Alpha", Title: "Alpha work", Specs: []string{"alpha-one"}},
			{ID: "b", Short: "Beta", Title: "Beta work", Specs: []string{"beta-one", "beta-two"}},
			{ID: "c", Short: "Gamma", Title: "Gamma work"},
		},
		After: []releaseComponent{{ID: "fleet", Short: "Fleet", Title: "Fleet management",
			Note: "Planned for after the first release"}},
	}
	history := releaseHistory{
		Quarter: "2026-10-01", Start: 6, Added: 1,
		Days: []releaseHistoryDay{
			{Date: "2026-10-01", Open: 6},
			{Date: "2026-10-02", Open: 5, Closed: 1},
			{Date: "2026-10-03", Open: 4, Closed: 3, Added: 1},
		},
		Closed: []releaseClosed{
			{Date: "2026-10-03", Name: "beta-one", Component: "b"},
			{Date: "2026-10-03", Name: "beta-two", Component: "b"},
			{Date: "2026-10-02", Name: "alpha-one", Component: "a"},
		},
		Components: map[string][]int{"a": {0, 1, 1}, "b": {0, 0, 2}, "c": {0, 0, 0}},
	}
	rows := []releaseRow{
		releaseRowOf(&components.Release[0], []int{stageReady, stageDesigned, stageBlocked}, "alpha-one"),
		releaseRowOf(&components.Release[1], nil, "beta-one", "beta-two"),
		releaseRowOf(&components.Release[2], []int{stageOutlined}),
	}
	return components, history, rows, []int{14}
}

// renderReleaseFixture renders the hand-built countdown and answers what a
// reader without JavaScript reads: the section with every history marker
// replaced by the value the build wrote into it (historyPlain).
func renderReleaseFixture(t *testing.T) string {
	t.Helper()
	components, history, rows, after := releaseRenderFixture()
	section, err := publishReleaseProgress(t.TempDir(), &components, &history, rows, after)
	if err != nil {
		t.Fatal(err)
	}
	return historyPlain(t, section)
}

// optionalReleaseTrend renders the retained graph from its JSON view, using
// the same marker fill as the homepage when given an explicit graph.
func optionalReleaseTrend(t *testing.T, components *releaseComponents, history *releaseHistory) string {
	t.Helper()
	if err := history.View.addTrend(history); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(history.View)
	if err != nil {
		t.Fatal(err)
	}
	published := historyView{artifact: releaseHistoryArtifact}
	if err := json.Unmarshal(encoded, &published.view); err != nil {
		t.Fatal(err)
	}
	filled, err := published.fillHTML(releaseMarkup(history.View, components))
	if err != nil {
		t.Fatal(err)
	}
	return historyPlain(t, filled)
}

var (
	releaseCellNamePattern = regexp.MustCompile(`<span class="release-cell-name">([^<]*)</span>`)
	releaseCellPctPattern  = regexp.MustCompile(`<span class="release-cell-pct">(\d+)<small>%</small></span>`)
	releaseTrendLine       = regexp.MustCompile(`class="release-trend-line" d="M([^"]*)"`)
)

// releaseCells answers the name and the percentage of each cell, in page order.
func releaseCells(t *testing.T, section string) (names, percents []string) {
	t.Helper()
	for _, cell := range strings.Split(section, `<li class="release-cell"`)[1:] {
		name := releaseCellNamePattern.FindStringSubmatch(cell)
		percent := releaseCellPctPattern.FindStringSubmatch(cell)
		if name == nil || percent == nil {
			t.Fatalf("a component cell lacks its name or its percentage: %s", cell)
		}
		names = append(names, name[1])
		percents = append(percents, percent[1])
	}
	return names, percents
}

// releaseTrendHeights answers the y coordinate of every point of the trend
// line, left to right. The SVG's y grows downward.
func releaseTrendHeights(t *testing.T, section string) []float64 {
	t.Helper()
	match := releaseTrendLine.FindStringSubmatch(section)
	if match == nil {
		t.Fatal("the countdown draws no trend line")
	}
	var heights []float64
	for point := range strings.SplitSeq(strings.ReplaceAll(match[1], "L", ""), " ") {
		_, y, found := strings.Cut(point, ",")
		if !found {
			continue
		}
		value, err := strconv.ParseFloat(y, 64)
		if err != nil {
			t.Fatalf("trend point %q: %v", point, err)
		}
		heights = append(heights, value)
	}
	return heights
}

// VALIDATES: every Status a spec may declare has a stage, so a release spec
// entering any of them never stops the site build, and any other status is
// refused by name. Method: range over specstatus.Vocabulary, the one
// declaration of the statuses.
// PREVENTS: a release spec moving to verification stopping the homepage build.
func TestEveryDeclaredStatusHasACountdownStage(t *testing.T) {
	for _, status := range specstatus.Vocabulary {
		if _, err := releaseStageOf(status); err != nil {
			t.Errorf("declared status %q: %v", status, err)
		}
	}
	for status, want := range map[string]int{
		"ready": stageReady, "in-progress": stageReady, "verification": stageReady, "done": stageReady,
		"design": stageDesigned, "skeleton": stageOutlined, "blocked": stageBlocked, "deferred": stageBlocked,
	} {
		if got, err := releaseStageOf(status); err != nil || got != want {
			t.Errorf("status %q is stage %d (%v), want %d", status, got, err, want)
		}
	}
	for _, status := range []string{"", specstatus.StatusUnknown, specstatus.StatusUnparsed, "shipped"} {
		_, err := releaseStageOf(status)
		if err == nil {
			t.Errorf("status %q was given a stage, want a refusal", status)
			continue
		}
		if !strings.Contains(err.Error(), strconv.Quote(status)) {
			t.Errorf("the refusal of %q does not name it: %v", status, err)
		}
	}
}

// VALIDATES: the completion color runs from far (orange) at 0% through violet
// to near (green) at 100%, mixing the two stops around each share.
func TestTheCompletionColorFollowsTheShareClosed(t *testing.T) {
	for percent, want := range map[int]string{
		0:   "color-mix(in oklab, var(--release-pink) 0%, var(--release-far))",
		50:  "color-mix(in oklab, var(--release-violet) 60%, var(--release-pink))",
		100: "color-mix(in oklab, var(--release-near) 100%, var(--release-blue))",
	} {
		if got := releaseCompletionColor(percent); got != want {
			t.Errorf("releaseCompletionColor(%d) = %q, want %q", percent, got, want)
		}
	}
}

// VALIDATES: a spec is placed after every open release spec it depends on,
// whatever form the Depends cell names it in; a dependency outside the release
// and a spec outside it leave the roadmap's order alone.
func TestASpecIsRankedAfterTheOpenSpecItDependsOn(t *testing.T) {
	items := []roadmap.Item{
		{Name: "alpha", Path: "plan/release/fixes/spec-alpha.md", Depends: "spec-beta.md"},
		{Name: "beta", Path: "plan/release/fixes/spec-beta.md"},
		{Name: "gamma", Path: "plan/release/fixes/spec-gamma.md", Depends: "plan/post-release/engineering/spec-outside.md"},
		{Name: "outside", Path: "plan/post-release/engineering/spec-outside.md"},
	}
	ranks := releaseRanks(items)
	if ranks["alpha"] <= ranks["beta"] {
		t.Errorf("alpha (rank %d) depends on beta (rank %d) but is not placed after it", ranks["alpha"], ranks["beta"])
	}
	if ranks["alpha"] >= ranks["gamma"] {
		t.Errorf("alpha (rank %d) was moved past gamma (rank %d), the spec the roadmap puts after beta", ranks["alpha"], ranks["gamma"])
	}
	if ranks["gamma"] != 2*len(items) {
		t.Errorf("gamma depends only on a spec outside the release, yet its rank moved to %d", ranks["gamma"])
	}
	if _, ranked := ranks["outside"]; ranked {
		t.Error("a spec outside the release was ranked")
	}
}

// VALIDATES: two specs that depend on each other are both ranked, and ranking
// them ends.
func TestADependencyCycleIsRanked(t *testing.T) {
	ranks := releaseRanks([]roadmap.Item{
		{Name: "east", Path: "plan/release/fixes/spec-east.md", Depends: "spec-west"},
		{Name: "west", Path: "plan/release/fixes/spec-west.md", Depends: "spec-east"},
	})
	if len(ranks) != 2 {
		t.Fatalf("ranks = %v, want both specs of the cycle", ranks)
	}
	for _, name := range []string{"east", "west"} {
		if _, ranked := ranks[name]; !ranked {
			t.Errorf("%s, in a dependency cycle, was not ranked", name)
		}
	}
}

// VALIDATES: the headline, the flow tiles, the cells, the closed-spec log and
// the strip after the release render what the rows and the history hold.
func TestTheCountdownRendersItsRowsAndHistory(t *testing.T) {
	section := renderReleaseFixture(t)
	for _, want := range []string{
		`<p class="release-big">4</p>`,
		`Last closed on 3 October: <button type="button" class="release-last-open" popovertarget="release-closed-log"><strong>beta-one</strong><span>See all 3 closed since 1 October →</span></button>`,
		`<div><dd>6</dd><dt>open on 1 October</dt></div>`,
		`<div><dd>+1</dd><dt>added since</dt></div>`,
		`<div><dd>−3</dd><dt>closed since</dt></div>`,
		`<div><dd>−0</dd><dt>moved after the release</dt></div>`,
		`<span class="release-cell-left">0 left · 2 closed</span>`,
		`<span class="release-cell-left">3 left · 1 closed</span>`,
		`<h3>3 specs closed since 1 October</h3>`,
		`<h4>3 October <span>2 closed</span></h4><ul><li><span class="release-log-component">Beta</span>beta-one</li><li><span class="release-log-component">Beta</span>beta-two</li></ul>`,
		`<h4>2 October <span>1 closed</span></h4><ul><li><span class="release-log-component">Alpha</span>alpha-one</li></ul>`,
		`<strong>Fleet</strong><span>Planned for after the first release</span><span class="release-after-count">14 specs</span>`,
		`<a href="project/roadmap/">`,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the countdown lacks %s", want)
		}
	}
	names, percents := releaseCells(t, section)
	if !slices.Equal(names, []string{"Beta", "Gamma", "Alpha"}) || !slices.Equal(percents, []string{"100", "0", "25"}) {
		t.Errorf("cells = %v at %v%%, want [Beta Gamma Alpha] at [100 0 25]%%", names, percents)
	}
	if got := strings.Count(section, `class="release-cell-spark"`); got != 3 {
		t.Errorf("%d cells carry a sparkline, want all 3", got)
	}
	if !strings.Contains(section, `style="--c: `+releaseCompletionColor(25)+`"`) {
		t.Error("the Alpha cell is not colored for 25% closed")
	}
}

// VALIDATES: with nothing closed since the quarter began, the countdown shows
// no last-closed button and no log for it to open.
func TestACountdownWithNothingClosedHasNoLog(t *testing.T) {
	components, history, rows, after := releaseRenderFixture()
	history.Closed = nil
	section, err := publishReleaseProgress(t.TempDir(), &components, &history, rows, after)
	if err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{"release-last-open", "release-closed-log"} {
		if strings.Contains(section, absent) {
			t.Errorf("a countdown with nothing closed still carries %s", absent)
		}
	}
}

// VALIDATES: the optional whole-quarter graph still requires two days.
func TestTheOptionalReleaseTrendNeedsTwoDays(t *testing.T) {
	_, history, _, _ := releaseRenderFixture()
	for _, length := range []int{1, 0} {
		history.Days = history.Days[:length]
		var view releaseView
		if err := view.addTrend(&history); err == nil || !strings.Contains(err.Error(), "needs two") {
			t.Errorf("a %d-day graph returned %v, want a refusal naming the two days the trend needs", length, err)
		}
	}
}

// VALIDATES: the first day of a quarter can publish the current figures.
func TestACountdownCanPublishItsFirstDay(t *testing.T) {
	components := releaseComponents{Quarter: "2026-10-01", Release: []releaseComponent{{ID: "a", Short: "Alpha", Title: "Alpha work"}}}
	history := releaseHistory{
		Quarter: components.Quarter, Start: 1,
		Days:       []releaseHistoryDay{{Date: components.Quarter, Open: 1}},
		Components: map[string][]int{"a": {0}},
	}
	rows := []releaseRow{releaseRowOf(&components.Release[0], []int{stageReady})}
	section, err := publishReleaseProgress(t.TempDir(), &components, &history, rows, nil)
	if err != nil {
		t.Fatal(err)
	}
	section = historyPlain(t, section)
	for _, want := range []string{
		`<p class="release-big">1</p>`, `<div><dd>1</dd><dt>open on 1 October</dt></div>`,
		`<span class="release-cell-left">1 left · 0 closed</span>`,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("first-day countdown lacks %s", want)
		}
	}
	history.Days = nil
	if _, err := publishReleaseProgress(t.TempDir(), &components, &history, rows, nil); err == nil || !strings.Contains(err.Error(), "no days") {
		t.Errorf("an empty history returned %v, want a refusal naming the missing days", err)
	}
}

// VALIDATES: the published file keeps raw days and per-component curves,
// and omits both the derived graph and its hover text, even as empty keys.
func TestCountdownHistoryOmitsTheUnusedTrend(t *testing.T) {
	output, _, _ := publishedReleaseFixture(t)
	published, err := readHistoryView(output, releaseHistoryArtifact)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"trend", "days"} {
		if _, found := published.view[key]; found {
			t.Errorf("published view includes the dormant graph field %q", key)
		}
	}
	var history releaseHistory
	if err := readArtifactJSON(output, releaseHistoryArtifact, &history); err != nil {
		t.Fatal(err)
	}
	_, expected, _, _ := releaseRenderFixture()
	if !slices.Equal(history.Days, expected.Days) || !reflect.DeepEqual(history.Components, expected.Components) {
		t.Error("published countdown lost raw daily counts or component history")
	}
	if len(history.View.Cells) != len(expected.Components) {
		t.Fatalf("published countdown has %d component cells, want %d", len(history.View.Cells), len(expected.Components))
	}
	for _, cell := range history.View.Cells {
		if cell.Line == "" || cell.Area == "" {
			t.Errorf("published countdown omits the curve for %s", cell.Name)
		}
	}
}

// VALIDATES: the trend line starts at 100% of the work open and falls, day by
// day, to the share still open, which the line above it states.
func TestTheTrendFallsAsWorkCloses(t *testing.T) {
	components, history, rows, after := releaseRenderFixture()
	view, err := releaseViewOf(&components, &history, rows, after)
	if err != nil {
		t.Fatal(err)
	}
	history.View = &view
	section := optionalReleaseTrend(t, &components, &history)
	for _, tooltip := range []string{
		"1 October: 100% still open (6 open, 0 closed)",
		"2 October: 83% still open (5 open, 1 closed)",
		"3 October: 57% still open (4 open, 3 closed)",
	} {
		if !strings.Contains(section, `title="`+tooltip+`"`) {
			t.Errorf("optional graph lacks day tooltip %q", tooltip)
		}
	}
	if !strings.Contains(section, `<strong>57%</strong> of the work still open, down from 100% on 1 October (4 open, 3 closed, 1 added since)`) {
		t.Errorf("the trend does not state the share still open: %s", section)
	}
	heights := releaseTrendHeights(t, section)
	if len(heights) != len(history.Days)+1 {
		t.Fatalf("the trend line has %d points, want one per day after its start: %v", len(heights), heights)
	}
	if heights[0] != 8 {
		t.Errorf("the trend starts at y=%v, want 8, the height of 100%%", heights[0])
	}
	for index := 1; index < len(heights); index++ {
		if heights[index] < heights[index-1] {
			t.Errorf("the trend rises from y=%v to y=%v: the share open went up", heights[index-1], heights[index])
		}
	}
	if heights[len(heights)-1] <= heights[0] {
		t.Errorf("the trend ends at y=%v, no lower than it began", heights[len(heights)-1])
	}
}

// VALIDATES: a release spec counts in the component its Subsystem row names,
// a spec filed after the release counts as post-release in the component its
// row names, and the build publishes the history it derived as
// data/release-history.json.
// PREVENTS: a spec's component read from anywhere but its one declaration.
func TestAReleaseSpecCountsInTheComponentItsRowNames(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "website")
	writeHomeReleaseFixture(t, root, source)
	releaseFixtureDay(t, root, "2026-08-04", map[string]string{
		"plan/release/fixes/spec-routed.md":               releaseSpecIn("Routed", "ready", "bgp"),
		"plan/post-release/engineering/spec-bgp-later.md": releaseSpecIn("BGP later", "deferred", "bgp"),
	})
	output := t.TempDir()
	section, err := homeReleaseProgress(Paths{Repository: root, Source: source, Output: output})
	if err != nil {
		t.Fatal(err)
	}
	section = historyPlain(t, section)
	if !strings.Contains(section, `<p class="release-big">3</p>`) {
		t.Error("the headline does not count the release spec its row places")
	}
	cell := sliceBetween(t, section, `title="BGP:`, "</li>")
	if !strings.Contains(cell, `<span class="release-cell-left">2 left · 1 closed</span>`) {
		t.Errorf("the BGP cell does not hold the spec whose row names bgp: %s", cell)
	}
	if !strings.Contains(cell, "1 post-release") {
		t.Errorf("the BGP cell does not count the post-release spec whose row names bgp: %s", cell)
	}
	if strings.Contains(section, "Not yet assigned") {
		t.Errorf("the countdown still shows a Not yet assigned cell: %s", section)
	}
	var published releaseHistory
	if err := readArtifactJSON(output, releaseHistoryArtifact, &published); err != nil {
		t.Fatal(err)
	}
	if published.Quarter != "2026-08-02" || published.Start != 4 || published.Added != 2 || published.MovedOut != 1 {
		t.Errorf("published history = %+v, want the quarter 2026-08-02, 4 open then, 2 added and 1 moved out", published)
	}
	if got := len(published.Days); got != 3 {
		t.Errorf("published history holds %d days, want 2, 3 and 4 August", got)
	}
}

// renderReleaseFixtureWith renders the homepage fixture after a fourth day,
// 4 August, that writes the release spec routed and the specs later gives,
// and answers the history the build published, its view included.
func renderReleaseFixtureWith(t *testing.T, later map[string]string) releaseHistory {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "website")
	writeHomeReleaseFixture(t, root, source)
	day := map[string]string{"plan/release/fixes/spec-routed.md": releaseSpecIn("Routed", "ready", "bgp")}
	maps.Copy(day, later)
	releaseFixtureDay(t, root, "2026-08-04", day)
	output := t.TempDir()
	if _, err := homeReleaseProgress(Paths{Repository: root, Source: source, Output: output}); err != nil {
		t.Fatal(err)
	}
	var published releaseHistory
	if err := readArtifactJSON(output, releaseHistoryArtifact, &published); err != nil {
		t.Fatal(err)
	}
	if published.View == nil {
		t.Fatal("the published history holds no view")
	}
	return published
}

// VALIDATES: specs under plan/post-release/ whose Subsystem rows name a
// release component (bgp) and a component after the release (fleet) change no
// figure the countdown counts. The history, the headline and flow tiles, the
// trend, its days, the closed-spec log, and every cell's name, title, color,
// share closed, specs left, specs closed and curve are those the same tree
// renders without them. They show only in the marks the countdown leaves out
// of its figures, as the owner ruled (website/AI.md, "Owner rulings"): the
// BGP cell's post-release count and the fleet strip after the release.
// PREVENTS: the Subsystem rows every post-release spec now carries moving the
// countdown to the first release.
func TestAPostReleaseRowChangesNoCountdownFigure(t *testing.T) {
	without := renderReleaseFixtureWith(t, nil)
	with := renderReleaseFixtureWith(t, map[string]string{
		"plan/post-release/features/spec-bgp-later.md":   releaseSpecIn("BGP later", "skeleton", "bgp"),
		"plan/post-release/features/spec-fleet-later.md": releaseSpecIn("Fleet later", "skeleton", "fleet"),
	})
	viewWithout, viewWith := *without.View, *with.View
	without.View, with.View = nil, nil
	if !reflect.DeepEqual(with, without) {
		t.Errorf("the post-release rows changed the history:\n%+v\nwant\n%+v", with, without)
	}
	if viewWith.Countdown != viewWithout.Countdown {
		t.Errorf("the post-release rows changed the headline or a flow tile:\n%+v\nwant\n%+v", viewWith.Countdown, viewWithout.Countdown)
	}
	if err := viewWith.addTrend(&with); err != nil {
		t.Fatal(err)
	}
	if err := viewWithout.addTrend(&without); err != nil {
		t.Fatal(err)
	}
	if viewWith.Trend == nil || viewWithout.Trend == nil || *viewWith.Trend != *viewWithout.Trend {
		t.Errorf("the post-release rows changed the trend:\n%+v\nwant\n%+v", viewWith.Trend, viewWithout.Trend)
	}
	if !reflect.DeepEqual(viewWith.Days, viewWithout.Days) || !reflect.DeepEqual(viewWith.Log, viewWithout.Log) {
		t.Errorf("the post-release rows changed the trend's days or the closed-spec log")
	}
	if len(viewWith.Cells) != len(viewWithout.Cells) {
		t.Fatalf("the post-release rows changed the cells from %d to %d", len(viewWithout.Cells), len(viewWith.Cells))
	}
	marks := map[string][2]string{}
	for index := range viewWith.Cells {
		cellWith, cellWithout := viewWith.Cells[index], viewWithout.Cells[index]
		marks[cellWith.Name] = [2]string{cellWithout.Delayed, cellWith.Delayed}
		cellWith.Delayed, cellWithout.Delayed = "", ""
		if cellWith != cellWithout {
			t.Errorf("the post-release rows changed a counted figure of a cell:\n%+v\nwant\n%+v", cellWith, cellWithout)
		}
	}
	if got := marks["BGP"]; got != [2]string{"", "1 post-release"} {
		t.Errorf("the BGP cell's post-release mark reads %q without the rows and %q with them, want none and 1 post-release", got[0], got[1])
	}
	if len(viewWith.After) != 1 || len(viewWithout.After) != 1 {
		t.Fatalf("the countdown shows %d and %d strips after the release, want the one of fleet", len(viewWithout.After), len(viewWith.After))
	}
	if viewWithout.After[0].Count != "1 spec" || viewWith.After[0].Count != "2 specs" {
		t.Errorf("the fleet strip counts %s without the rows and %s with them, want 1 spec and 2 specs", viewWithout.After[0].Count, viewWith.After[0].Count)
	}
}

// VALIDATES: the build stops, naming the spec and the fix, on a release spec
// with no Subsystem row, one naming a component the catalog lacks or one
// after the release; on a post-release spec with no row, even one a list
// names, and one naming a component the catalog lacks; and on a spec
// declared both by a row and by a list.
// PREVENTS: a release spec left out of every cell, the "Not yet assigned"
// cell this replaced, and a post-release spec left without the component
// the next release's objective will count it in.
func TestAReleaseSpecWithoutAKnownSubsystemStopsTheBuild(t *testing.T) {
	cases := []struct {
		name, path, text, listed, refusal string
	}{
		{"no-row", "plan/release/fixes/spec-unlisted.md", releaseSpecSource("Unlisted", "ready"), "", "has no Subsystem row"},
		{"unknown", "plan/release/fixes/spec-unlisted.md", releaseSpecIn("Unlisted", "ready", "bfd"), "", "names bfd in its Subsystem row"},
		{"after", "plan/release/fixes/spec-unlisted.md", releaseSpecIn("Unlisted", "ready", "fleet"), "", "comes after the first release"},
		{"post-release-no-row", "plan/post-release/features/spec-later.md", releaseSpecSource("Later", "skeleton"), "", "has no Subsystem row"},
		{"post-release-listed-no-row", "plan/post-release/features/spec-later.md", releaseSpecSource("Later", "skeleton"), "later", "still lists it under bmp"},
		{"post-release-unknown", "plan/post-release/features/spec-later.md", releaseSpecIn("Later", "skeleton", "bfd"), "", "names bfd in its Subsystem row"},
		{"twice", "plan/post-release/features/spec-later.md", releaseSpecIn("Later", "skeleton", "bmp"), "later", "declares its component twice"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(root, "website")
			writeHomeReleaseFixture(t, root, source)
			if test.listed != "" {
				listed := strings.Replace(releaseFixtureComponents, `"title": "BGP Monitoring Protocol", "specs": []`,
					`"title": "BGP Monitoring Protocol", "specs": ["`+test.listed+`"]`, 1)
				if listed == releaseFixtureComponents {
					t.Fatal("the fixture components no longer hold the bmp component with an empty specs list")
				}
				writeFixtureFile(t, filepath.Join(source, "data", releaseComponentsFile), listed)
			}
			releaseFixtureDay(t, root, "2026-08-04", map[string]string{test.path: test.text})
			_, err = homeReleaseProgress(Paths{Repository: root, Source: source, Output: t.TempDir()})
			if err == nil {
				t.Fatalf("the build rendered the countdown over %s", test.path)
			}
			if !strings.Contains(err.Error(), test.path) || !strings.Contains(err.Error(), test.refusal) {
				t.Fatalf("the build stopped without naming %s and %q: %v", test.path, test.refusal, err)
			}
		})
	}
}

// VALIDATES: collectReleaseHistory classifies each change of the release tree
// between one day and the next: a spec gone from the plan tree closed, a spec
// still in it elsewhere moved out, a new release spec added, and a spec moved
// from the old layout (plan/immediate, plan/pre-release) into plan/release
// neither. Each closed spec counts for the component its last text's
// Subsystem row names, or closed-before-rows gives it, the specs
// of one day are sorted by name, and the newest day comes first.
// PREVENTS: the last closed spec and data/release-history.json changing from
// one build of the same history to the next.
func TestTheReleaseHistoryClassifiesEachChange(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	releaseFixtureGit(t, root, "", "init", "-q", "--initial-branch=main")
	releaseFixtureDay(t, root, "2026-09-30", map[string]string{
		"plan/README.md":                       "# Plan\n",
		"plan/immediate/spec-legacy.md":        releaseSpecSource("Legacy", "ready"),
		"plan/pre-release/fixes/spec-old.md":   releaseSpecSource("Old", "ready"),
		"plan/release/fixes/spec-moving.md":    releaseSpecSource("Moving", "design"),
		"plan/post-release/engineering/spec-x": "not a spec file: no .md suffix\n",
	})
	releaseFixtureDay(t, root, "2026-10-01", map[string]string{
		"plan/immediate/spec-legacy.md":            "",
		"plan/release/fixes/spec-legacy.md":        releaseSpecSource("Legacy", "ready"),
		"plan/pre-release/fixes/spec-old.md":       "",
		"plan/release/fixes/spec-new.md":           releaseSpecIn("New", "skeleton", "y"),
		"plan/post-release/engineering/spec-up.md": releaseSpecSource("Elsewhere", "deferred"),
	})
	releaseFixtureDay(t, root, "2026-10-02", map[string]string{
		"plan/release/fixes/spec-moving.md":            "",
		"plan/post-release/engineering/spec-moving.md": releaseSpecSource("Moving", "design"),
		"plan/release/fixes/spec-new.md":               "",
		"plan/release/fixes/spec-legacy.md":            "",
	})
	components := releaseComponents{Release: []releaseComponent{{ID: "x"}, {ID: "y"}},
		ClosedBeforeRows: map[string]string{"legacy": "x", "old": "x"}}
	got, err := collectReleaseHistory(root, "2026-10-01", &components)
	if err != nil {
		t.Fatal(err)
	}
	want := releaseHistory{
		Quarter: "2026-10-01", Start: 3, Added: 1, MovedOut: 1, movedOut: map[string]bool{"moving": true},
		Days: []releaseHistoryDay{
			{Date: "2026-10-01", Open: 3, Closed: 1, Added: 1},
			{Date: "2026-10-02", Open: 0, Closed: 3, Added: 1},
		},
		Closed: []releaseClosed{
			{Date: "2026-10-02", Name: "legacy", Component: "x"},
			{Date: "2026-10-02", Name: "new", Component: "y"},
			{Date: "2026-10-01", Name: "old", Component: "x"},
		},
		Components: map[string][]int{"x": {1, 2}, "y": {0, 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("history =\n%+v\nwant\n%+v", got, want)
	}

	// The specs open when the quarter began are those of the day before it, so
	// a quarter the history holds no day before is refused by name.
	if _, err := collectReleaseHistory(root, "2026-09-30", &components); err == nil || !strings.Contains(err.Error(), "no day before") {
		t.Errorf("a quarter starting on the first day of the history was accepted (%v)", err)
	}
	if _, err := collectReleaseHistory(root, "October", &components); err == nil {
		t.Error("a quarter not written YYYY-MM-DD was accepted")
	}
}

// VALIDATES: a release spec written and deleted again on one day, which
// neither day's tree holds, counts as added and closed that day for the
// component that lists it. A spec written into the release and moved after it
// within the day is neither, and a spec the day before held in the release,
// deleted, written again and deleted again, closed once.
// PREVENTS: a spec opened and closed within one UTC day leaving its
// component's closed count, so a cell reads lower than the work closed.
func TestASpecWrittenAndClosedWithinADayIsAddedAndClosed(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	releaseFixtureGit(t, root, "", "init", "-q", "--initial-branch=main")
	releaseFixtureDay(t, root, "2026-09-30", map[string]string{
		"plan/README.md":                    "# Plan\n",
		"plan/release/fixes/spec-steady.md": releaseSpecSource("Steady", "ready"),
		"plan/release/fixes/spec-again.md":  releaseSpecIn("Again", "ready", "x"),
	})
	releaseFixtureDay(t, root, "2026-10-01", map[string]string{
		"plan/release/fixes/spec-blink.md": releaseSpecIn("Blink", "ready", "x"),
		"plan/release/fixes/spec-drift.md": releaseSpecSource("Drift", "design"),
		"plan/release/fixes/spec-again.md": "",
	})
	releaseFixtureDay(t, root, "2026-10-01", map[string]string{
		"plan/release/fixes/spec-blink.md":            "",
		"plan/release/fixes/spec-drift.md":            "",
		"plan/post-release/engineering/spec-drift.md": releaseSpecSource("Drift", "design"),
		"plan/release/fixes/spec-again.md":            releaseSpecSource("Again", "ready"),
	})
	releaseFixtureDay(t, root, "2026-10-01", map[string]string{
		"plan/release/fixes/spec-again.md": "",
	})
	releaseFixtureDay(t, root, "2026-10-02", map[string]string{
		"plan/release/fixes/spec-steady.md": releaseSpecSource("Steady", "in-progress"),
	})
	components := releaseComponents{Release: []releaseComponent{{ID: "x"}, {ID: "y"}}}
	got, err := collectReleaseHistory(root, "2026-10-01", &components)
	if err != nil {
		t.Fatal(err)
	}
	want := releaseHistory{
		Quarter: "2026-10-01", Start: 2, Added: 1, MovedOut: 0, movedOut: map[string]bool{},
		Days: []releaseHistoryDay{
			{Date: "2026-10-01", Open: 1, Closed: 2, Added: 1},
			{Date: "2026-10-02", Open: 1, Closed: 2, Added: 1},
		},
		Closed: []releaseClosed{
			{Date: "2026-10-01", Name: "again", Component: "x"},
			{Date: "2026-10-01", Name: "blink", Component: "x"},
		},
		Components: map[string][]int{"x": {2, 2}, "y": {0, 0}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("history =\n%+v\nwant\n%+v", got, want)
	}
}

// VALIDATES: a name a component lists that is absent at HEAD and that the
// quarter's history never saw close, such as a misspelling or a spec closed
// before the quarter began, adds nothing to the component's closed count.
// PREVENTS: a stale or misspelled entry in release-components.json raising a
// cell's share closed.
func TestAListedNameTheHistoryNeverClosedCountsNothing(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "website")
	writeHomeReleaseFixture(t, root, source)
	listed := strings.Replace(releaseFixtureComponents, `"title": "BGP Monitoring Protocol", "specs": []`,
		`"title": "BGP Monitoring Protocol", "specs": ["bmp-typo"]`, 1)
	if listed == releaseFixtureComponents {
		t.Fatal("the fixture components no longer hold the bmp component with an empty specs list")
	}
	writeFixtureFile(t, filepath.Join(source, "data", releaseComponentsFile), listed)
	section, err := homeReleaseProgress(Paths{Repository: root, Source: source, Output: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	cell := sliceBetween(t, historyPlain(t, section), `title="BGP Monitoring Protocol:`, "</li>")
	if !strings.Contains(cell, `<span class="release-cell-left">1 left · 0 closed</span>`) {
		t.Errorf("the BMP cell counts a name the history never closed: %s", cell)
	}
	if !strings.Contains(cell, `<span class="release-cell-pct">0<small>%</small></span>`) {
		t.Errorf("the BMP cell's share closed counts a name the history never closed: %s", cell)
	}
}

// VALIDATES: a closed spec takes the component of its last text's Subsystem
// row, or of its closed-before-rows entry when it closed with no row; the
// history stops, naming the spec and the fix, on a closed spec declared by
// both or by neither, and on a closed-before-rows name the quarter never
// closes (a misspelling, or a spec closed in an earlier quarter).
// PREVENTS: a closure counted for no component, and a frozen record that
// grows or keeps names no closure of the quarter needs.
func TestAClosedSpecTakesItsLastRowOrItsFrozenEntry(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	releaseFixtureGit(t, root, "", "init", "-q", "--initial-branch=main")
	releaseFixtureDay(t, root, "2026-09-30", map[string]string{
		"plan/README.md":                    "# Plan\n",
		"plan/release/fixes/spec-before.md": releaseSpecSource("Before", "ready"),
		"plan/release/fixes/spec-rowed.md":  releaseSpecIn("Rowed", "ready", "y"),
	})
	releaseFixtureDay(t, root, "2026-10-01", map[string]string{
		"plan/release/fixes/spec-before.md": "",
		"plan/release/fixes/spec-rowed.md":  "",
	})
	catalog := func(frozen map[string]string) *releaseComponents {
		return &releaseComponents{Release: []releaseComponent{{ID: "x"}, {ID: "y"}}, ClosedBeforeRows: frozen}
	}
	got, err := collectReleaseHistory(root, "2026-10-01", catalog(map[string]string{"before": "x"}))
	if err != nil {
		t.Fatal(err)
	}
	want := []releaseClosed{
		{Date: "2026-10-01", Name: "before", Component: "x"},
		{Date: "2026-10-01", Name: "rowed", Component: "y"},
	}
	if !reflect.DeepEqual(got.Closed, want) {
		t.Errorf("closed = %+v, want %+v", got.Closed, want)
	}
	if !reflect.DeepEqual(got.Components, map[string][]int{"x": {1}, "y": {1}}) {
		t.Errorf("components = %v, want one closed in each", got.Components)
	}
	for _, test := range []struct {
		name    string
		frozen  map[string]string
		refusal string
	}{
		{"neither", nil, "before closed this quarter with no Subsystem row"},
		{"both", map[string]string{"before": "x", "rowed": "y"}, "rowed is declared twice"},
		{"never-closed", map[string]string{"before": "x", "befor": "x"}, "befor is in closed-before-rows"},
	} {
		if _, err := collectReleaseHistory(root, "2026-10-01", catalog(test.frozen)); err == nil || !strings.Contains(err.Error(), test.refusal) {
			t.Errorf("%s: the history did not stop with %q: %v", test.name, test.refusal, err)
		}
	}
}
