// Design: website/AI.md -- owner rulings on the homepage evidence section
// Related: home_testlayers.go -- the test layer cards and their history
// Related: home_rfc.go -- the graphs of the RFC card
// Related: home_interop_test.go -- the scenario card's own rulings and helpers
package site

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// homeEvidenceSection renders the homepage fixture and answers its evidence
// section, with the mirror of the whole page.
func homeEvidenceSection(t *testing.T) (section, mirror string) {
	t.Helper()
	page, mirror := renderHomeFixture(t)
	return sliceBetween(t, page, `<section id="proof"`, `<div class="interop-strip"`), mirror
}

// styleDeclared answers the declarations of every rule that names selector
// exactly, later rules over earlier ones.
func styleDeclared(t *testing.T, selector string) map[string]string {
	t.Helper()
	declared := map[string]string{}
	for _, rule := range websiteStyleRules(t) {
		if !slices.Contains(rule.selectors, selector) {
			continue
		}
		for _, declaration := range cssDeclarations(rule.body) {
			declared[declaration[0]] = declaration[1]
		}
	}
	return declared
}

// TestTheScenarioCardCarriesWhatTheInteropCardHeld pins the owner ruling that
// the "Interoperability scenarios" card is gone and the scenario card carries,
// below its tiles, what only that card held: the listed test images with
// their count, that they are reused across scenarios and that other labs use
// more, that the counts describe the inventory and not passing runs, and the
// link to the peer checks (website/AI.md, "Owner rulings").
//
// Method: it renders the homepage fixture; the evidence section must hold no
// second scenario card, and the scenario section must hold each moved piece
// after the tiles and before the area rows. The words must reach the mirror.
// MUTATION: restoring the removed card, or dropping the image list, either
// sentence or the link from the scenario card, turns it red.
func TestTheScenarioCardCarriesWhatTheInteropCardHeld(t *testing.T) {
	evidence, mirror := homeEvidenceSection(t)
	for _, gone := range []string{`index4-interop-title`, `>Interoperability scenarios</h3>`, `index4-evidence-top`} {
		if strings.Contains(evidence, gone) {
			t.Errorf("the evidence section still holds %s, the removed card (owner ruling, website/AI.md)", gone)
		}
	}
	section, _ := homeScenarioSection(t)
	moved := []string{
		`</dl>`,
		`<b>` + markedFact("interop.target_display", "13") + `</b> test images listed`,
		`<div class="index4-image-list" aria-label="Listed test images">`,
		`These test images are reused across many scenarios. Other labs and tools use additional images, including pmacct.`,
		`A scenario can contain many checks, and many scenarios reuse the same peer implementation. ` +
			`These counts describe the inventory, not current passing runs or individual assertions.`,
		`href="quality/qemu-interop-release/#docker-interop">Docker scenarios and peer checks →</a>`,
		`<ol class="scenario-areas">`,
	}
	at := 0
	for _, want := range moved {
		next := strings.Index(section[at:], want)
		if next < 0 {
			t.Fatalf("the scenario card lacks %s after what precedes it (owner ruling, website/AI.md)", want)
		}
		at += next + len(want)
	}
	list := sliceBetween(t, section, `<div class="index4-image-list"`, `</div>`)
	images := []string{"BIRD", "FRR", "GoBGP", "OpenBGPD", "freeRtr", "RustyBGP", "rustbgpd", "StayRTR",
		"keepalived", "dnsmasq", "Kea", "Knot DNS", "Unbound"}
	for _, image := range images {
		if !strings.Contains(list, `<span>`+image+`</span>`) {
			t.Errorf("the scenario card does not list the test image %s (owner ruling, website/AI.md)", image)
		}
	}
	if got := strings.Count(list, `<span>`); got != len(images) {
		t.Errorf("the scenario card lists %d test images, want the %d the removed card listed", got, len(images))
	}
	for _, says := range []string{"reused across many scenarios", "including pmacct",
		"describe the inventory, not current passing runs or individual assertions", "Docker scenarios and peer checks"} {
		if !strings.Contains(mirror, says) {
			t.Errorf("the homepage mirror does not say %q", says)
		}
	}
}

// TestTheRFCCardIsACountdownStyleCard pins the owner ruling that "Mandatory
// RFC requirements proven" is a full-width card in the countdown's style: its
// two percentages as large gradient figures, each over its sentence, the small
// figures as tiles, "Our testing goal" and "Counting history" kept, and both
// links kept (website/AI.md, "Owner rulings"). What each percentage says is
// TestHomeRFCPanelStatesBothSharesAndWhatEachCounts's.
//
// Method: the rendered panel must hold both figures in the countdown's large
// figure, the two tiles, both folds and both links, and sit directly in the
// evidence section, not in a row beside another card; a rule under the
// section's id must draw the figures with the gradient through their text.
// MUTATION: putting the card back in a two-column row, drawing a percentage as
// flat text, or turning a tile back into a plain figure turns it red.
func TestTheRFCCardIsACountdownStyleCard(t *testing.T) {
	evidence, _ := homeEvidenceSection(t)
	panel := sliceBetween(t, evidence, `<article class="index4-rfc-panel" aria-labelledby="index4-rfc-title">`, `</article>`)
	for _, want := range []string{
		`<h3 id="index4-rfc-title">Mandatory RFC requirements proven</h3>`,
		`<p class="release-big">` + markedFact("rfc.proven_percent", "54.2") + `<span class="index4-percent">%</span></p>`,
		`<p class="release-big">` + markedFact("rfc.proven_built_percent", "80.5") + `<span class="index4-percent">%</span></p>`,
		`<dl class="release-stats rfc-stats">`,
		`<div><dd>` + markedFact("rfc.implemented_display", "140") + `</dd><dt>RFCs implemented</dt></div>`,
		`<div><dd>` + markedFact("rfc.not_walked_display", "31") + `</dd><dt>unreviewed requirement lists excluded</dt></div>`,
		`<summary>Our testing goal</summary>`,
		`<summary>Counting history</summary>`,
		`Each test identifies the requirement it checks. The ledger names the evidence and missing coverage.`,
		`href="quality/rfc-compliance/">Standards requirements and test results →</a>`,
		`<a href="quality/rfc-map/">RFC dependency map</a>`,
	} {
		if !strings.Contains(panel, want) {
			t.Errorf("the RFC card lacks %s (owner ruling, website/AI.md)", want)
		}
	}
	// Full width: the card is a child of the evidence section, with no row
	// around it and no card beside it.
	before, _, found := strings.Cut(evidence, `<article class="index4-rfc-panel"`)
	if !found {
		t.Fatal("the evidence section holds no RFC card")
	}
	if !strings.HasSuffix(strings.TrimSpace(before), `</div>`) || strings.Count(before, `<div`) != strings.Count(before, `</div>`) {
		t.Error("the RFC card opens inside another element of the evidence section, so it is not full width (owner ruling, website/AI.md)")
	}
	if strings.Contains(panel, `<article`) || strings.Contains(panel, `index4-metric-panel`) {
		t.Error("the RFC card holds a card of its own (owner ruling, website/AI.md)")
	}
	figure := styleDeclared(t, "#proof.index4-evidence .rfc-card .release-big")
	if !strings.HasPrefix(figure["background"], "linear-gradient(") || !strings.Contains(figure["background"], "--release-figure-") {
		t.Errorf("the RFC card's percentages have the background %q, want the --release-figure-* gradient", figure["background"])
	}
	if figure["background-clip"] != "text" || figure["color"] != "transparent" {
		t.Errorf("the RFC card's percentages are not drawn through their text: background-clip %q, color %q",
			figure["background-clip"], figure["color"])
	}
}

// TestTheRFCCardGraphsEachPercentageOncePublished pins the owner ruling that
// the RFC card carries a graph of each of its two percentages per day, under
// the percentage, drawn like the countdown's and the scenario boxes' graphs
// (website/AI.md, "Owner rulings"). The daily values are the RFC history
// file's: a build that publishes none draws no graph and no empty frame.
//
// Method: the homepage fixture publishes no RFC history, and its card must
// hold no graph. With data/rfc/history.json published, holding the two curves
// in the home subject of its view, each share must hold its own curve after
// its sentence, marked as that file's value. A view whose home subject lacks a
// curve stops the build; a curve published empty draws no frame.
// MUTATION: drawing a frame with no history or for an empty curve, dropping a graph when the
// history is published, or swapping the two curves turns it red.
func TestTheRFCCardGraphsEachPercentageOncePublished(t *testing.T) {
	panelOf := func(paths Paths) string {
		t.Helper()
		if _, err := renderHome(paths); err != nil {
			t.Fatal(err)
		}
		return sliceBetween(t, readArtifact(t, paths.Output, homeDest), `aria-labelledby="index4-rfc-title"`, `</article>`)
	}
	bare := panelOf(homeFixture(t))
	for _, drawn := range []string{`rfc-share-trend`, `<svg`, `data-ze-history`, `{rfc_graph`} {
		if strings.Contains(bare, drawn) {
			t.Errorf("with no RFC history published the RFC card holds %s, want no graph and no frame", drawn)
		}
	}

	paths := homeFixture(t)
	writeArtifactFile(t, paths.Output, rfcHistoryArtifact, `{"view":{"home":{`+
		`"all":{"area":"M0.0,30 L0.0,20.0 L100.0,10.0 L100.0,30 Z","line":"M0.0,20.0 L100.0,10.0"},`+
		`"built":{"area":"M0.0,30 L0.0,8.0 L100.0,4.0 L100.0,30 Z","line":"M0.0,8.0 L100.0,4.0"}}}}`)
	panel := panelOf(paths)
	order := []string{
		`which need no test until they are built.</p>`,
		`<div class="rfc-share-trend" data-ze-history-file="` + rfcHistoryArtifact + `"><svg class="scenario-box-spark"`,
		`data-ze-history-d="home.all:area" d="M0.0,30 L0.0,20.0 L100.0,10.0 L100.0,30 Z"`,
		`data-ze-history-d="home.all:line" d="M0.0,20.0 L100.0,10.0"`,
		markedFact("rfc.proven_built_percent", "80.5"),
		`This shows how well the features Ze ships are tested.</p>`,
		`<div class="rfc-share-trend" data-ze-history-file="` + rfcHistoryArtifact + `"><svg class="scenario-box-spark"`,
		`data-ze-history-d="home.built:area" d="M0.0,30 L0.0,8.0 L100.0,4.0 L100.0,30 Z"`,
		`data-ze-history-d="home.built:line" d="M0.0,8.0 L100.0,4.0"`,
	}
	at := 0
	for _, want := range order {
		next := strings.Index(panel[at:], want)
		if next < 0 {
			t.Fatalf("the RFC card lacks %s after what precedes it (owner ruling, website/AI.md)", want)
		}
		at += next + len(want)
	}
	if got := strings.Count(panel, `rfc-share-trend`); got != 2 {
		t.Errorf("the RFC card holds %d graphs, want one under each percentage", got)
	}
	trend := styleDeclared(t, ".site-home .rfc-share-trend")
	if trend["position"] != "relative" || trend["height"] == "" {
		t.Errorf("no rule gives the RFC card's graph a box to draw in: position %q, height %q", trend["position"], trend["height"])
	}

	// A history with nothing to draw yet: the view is published and one curve
	// is empty. That percentage shows no frame, the other its graph, and the
	// build does not stop.
	empty := homeFixture(t)
	writeArtifactFile(t, empty.Output, rfcHistoryArtifact, `{"view":{"home":{`+
		`"all":{"area":"","line":""},`+
		`"built":{"area":"M0.0,30 L0.0,8.0 L100.0,4.0 L100.0,30 Z","line":"M0.0,8.0 L100.0,4.0"}}}}`)
	half := panelOf(empty)
	if got := strings.Count(half, `rfc-share-trend`); got != 1 {
		t.Errorf("with one empty curve the RFC card holds %d graphs, want the one that has a line and no empty frame", got)
	}
	if strings.Contains(half, `home.all`) || !strings.Contains(half, `data-ze-history-d="home.built:line" d="M0.0,8.0 L100.0,4.0"`) {
		t.Error("with an empty curve for every MUST the RFC card drew its frame, or lost the graph of what Ze builds")
	}
	none := homeFixture(t)
	writeArtifactFile(t, none.Output, rfcHistoryArtifact,
		`{"view":{"home":{"all":{"area":"","line":""},"built":{"area":"","line":""}}}}`)
	for _, drawn := range []string{`rfc-share-trend`, `<svg`, `data-ze-history`} {
		if strings.Contains(panelOf(none), drawn) {
			t.Errorf("with both curves empty the RFC card holds %s, want no graph and no frame", drawn)
		}
	}

	partial := homeFixture(t)
	writeArtifactFile(t, partial.Output, rfcHistoryArtifact,
		`{"view":{"home":{"all":{"area":"M0.0,30 Z","line":"M0.0,20.0"}}}}`)
	if _, err := renderHome(partial); err == nil || !strings.Contains(err.Error(), "home.built") {
		t.Errorf("a view whose home subject lacks the built curve rendered the homepage (error %v), want a refusal naming home.built", err)
	}
}

// testHistoryFixtureDay commits one day of a fixture's whole tree: a path with
// content is written, a path with none is removed.
func testHistoryFixtureDay(t *testing.T, root, date string, changes map[string]string) {
	t.Helper()
	for name, content := range changes {
		path := filepath.Join(root, filepath.FromSlash(name))
		if content == "" {
			releaseFixtureGit(t, root, date, "rm", "-q", "--", name)
			continue
		}
		writeFixtureFile(t, path, content)
	}
	releaseFixtureGit(t, root, date, "add", "-A", ".")
	releaseFixtureGit(t, root, date, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "Tests on "+date)
}

// VALIDATES: the test history counts each day's committed tree by the rule of
// the published test counts: Go test functions and fuzz targets under
// internal, cmd, pkg and test, .ci files under test, nothing under vendor or
// testdata; a file two days share is counted on both, and two files with one
// content are counted twice. The day before the quarter is the start.
// PREVENTS: a graph drawn from a second counting rule, or from the working
// tree in place of each day's commit.
func TestTheTestHistoryCountsEachDayOfTheQuarter(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	releaseFixtureGit(t, root, "", "init", "-q", "--initial-branch=main")
	const twoTests = "package a\n\nfunc TestOne(t *testing.T) {}\nfunc TestTwo(t *testing.T) {}\nfunc FuzzParse(f *testing.F) {}\n"
	testHistoryFixtureDay(t, root, "2026-09-30", map[string]string{
		"internal/a/a_test.go": twoTests,
		"vendor/v/v_test.go":   "package v\n\nfunc TestVendored(t *testing.T) {}\n",
		"test/parse/one.ci":    "cmd=foreground\n",
		"test/editor/one.et":   "input=x\n",
	})
	testHistoryFixtureDay(t, root, "2026-10-01", map[string]string{
		// The same content as internal/a/a_test.go: one blob, two files.
		"pkg/c/c_test.go":               twoTests,
		"internal/a/testdata/x_test.go": "package x\n\nfunc TestFixture(t *testing.T) {}\n",
		"test/parse/two.ci":             "cmd=foreground\n",
	})
	testHistoryFixtureDay(t, root, "2026-10-02", map[string]string{
		"internal/a/a_test.go": twoTests + "func TestThree(t *testing.T) {}\nfunc FuzzDecode(f *testing.F) {}\n",
		"test/parse/one.ci":    "",
		"test/parse/three.ci":  "cmd=foreground\n",
		"test/parse/four.ci":   "cmd=foreground\n",
	})
	// An uncommitted test file is no day's.
	writeFixtureFile(t, filepath.Join(root, "cmd", "d", "d_test.go"), "package d\n\nfunc TestUncommitted(t *testing.T) {}\n")

	history, err := collectTestHistory(root, "2026-10-01")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(history.Days, []string{"2026-10-01", "2026-10-02"}) {
		t.Fatalf("days = %v, want 1 and 2 October", history.Days)
	}
	for layer, want := range map[string]struct {
		start  int
		series []int
	}{
		testLayerUnit: {2, []int{4, 5}},
		testLayerE2E:  {1, []int{2, 3}},
		testLayerFuzz: {1, []int{2, 3}},
	} {
		if history.Start[layer] != want.start {
			t.Errorf("%s on the day before the quarter = %d, want %d", layer, history.Start[layer], want.start)
		}
		if !slices.Equal(history.Layers[layer], want.series) {
			t.Errorf("%s per day = %v, want %v", layer, history.Layers[layer], want.series)
		}
	}

	view := testViewOf(&history)
	if got := view.Layers[testLayerUnit].Change; got != "+3" {
		t.Errorf("the Go test card's change is %q, want +3 since the day before the quarter", got)
	}
	if got := view.Layers[testLayerUnit].Line; got != "M0.0,30.0 L0.0,30.0 L100.0,2.0" {
		t.Errorf("the Go test graph is %q, want the count from its lowest day to its highest", got)
	}
	if !strings.Contains(view.Card.Span, "from 1 October to 2 October") {
		t.Errorf("the cards do not date their graphs: %q", view.Card.Span)
	}
	if _, err := collectTestHistory(root, "2026-09-30"); err == nil {
		t.Error("a quarter with no day before it was accepted, so the change had no start to be measured from")
	}
}

// VALIDATES: a graph of a count drawn from a floor shows the change alone, a
// falling count gets a minus sign, and a count that never moves is drawn at
// mid-height, never on the baseline where it would read as zero.
func TestATestGraphRunsFromItsLowestDayToItsHighest(t *testing.T) {
	history := testHistory{
		Quarter: "2026-10-01", Days: []string{"2026-10-01", "2026-10-02", "2026-10-03"},
		Start:  map[string]int{testLayerUnit: 8, testLayerE2E: 9, testLayerFuzz: 5},
		Layers: map[string][]int{testLayerUnit: {10, 12, 11}, testLayerE2E: {7, 7, 6}, testLayerFuzz: {5, 5, 5}},
	}
	view := testViewOf(&history)
	for layer, want := range map[string]testViewLayer{
		testLayerUnit: {Change: "+3", Line: "M0.0,30.0 L0.0,30.0 L50.0,2.0 L100.0,16.0",
			Area: "M0.0,30 L0.0,30.0 L50.0,2.0 L100.0,16.0 L100.0,30 Z"},
		testLayerE2E: {Change: "-3", Line: "M0.0,2.0 L0.0,2.0 L50.0,2.0 L100.0,30.0",
			Area: "M0.0,30 L0.0,2.0 L50.0,2.0 L100.0,30.0 L100.0,30 Z"},
		testLayerFuzz: {Change: "+0", Line: "M0.0,16.0 L0.0,16.0 L50.0,16.0 L100.0,16.0",
			Area: "M0.0,30 L0.0,16.0 L50.0,16.0 L100.0,16.0 L100.0,30 Z"},
	} {
		if got := view.Layers[layer]; got != want {
			t.Errorf("the %s card's view is %+v, want %+v", layer, got, want)
		}
	}
	if got := signedCount(12345); got != "+12,345" {
		t.Errorf("a change of 12345 reads %q, want +12,345", got)
	}
}

// TestEachTestLayerCardGraphsItsCount pins the owner ruling that Go tests,
// End-to-end tests and Fuzz targets each carry a progress graph of their count
// on each day since the quarter began, like the scenario boxes, written
// through the data-ze-history markers from a history file with a view
// (website/AI.md, "Owner rulings"). A test count has no target, so a card
// takes no completion color.
//
// Method: it renders the homepage fixture, whose repository holds no test
// file. Each card must hold its published count, marked as the snapshot's,
// lying over a graph whose two paths are values of data/test-history.json,
// then the change since the quarter began; every word and link the cards had
// must remain; the published view must give a card its two paths and its
// change and no color; and the stylesheet must lay the graph under the count
// and color it from --f.
// MUTATION: dropping a card's graph, printing the change outside a marker, or
// coloring a card on the completion scale turns it red.
func TestEachTestLayerCardGraphsItsCount(t *testing.T) {
	paths := homeFixture(t)
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, homeDest)
	grid := sliceBetween(t, page, `<div class="index4-test-grid"`, `<p class="index4-development-note">`)
	if !strings.HasPrefix(grid, `<div class="index4-test-grid" aria-label="Other test layers" data-ze-history-file="`+testHistoryArtifact+`">`) {
		t.Errorf("the test layer cards do not name %s as the file their markers read", testHistoryArtifact)
	}
	for _, card := range []struct{ id, fact, value, title string }{
		{testLayerUnit, "tests.unit_display", "23,700+", "Go tests"},
		{testLayerE2E, "tests.e2e_display", "1,700+", "End-to-end tests"},
		{testLayerFuzz, "tests.fuzz_display", "78", "Fuzz targets"},
	} {
		article := sliceBetween(t, grid, `<h3>`+card.title+`</h3>`, `</article>`)
		for _, want := range []string{
			`<div class="index4-test-trend"><svg class="scenario-box-spark" viewBox="0 0 100 30"`,
			`data-ze-history-d="layers.` + card.id + `:area" d="`,
			`data-ze-history-d="layers.` + card.id + `:line" d="`,
			`</svg><p class="index4-test-figure">` + markedFact(card.fact, card.value) + `</p></div>`,
			`<span data-ze-history="layers.` + card.id + `:change">+0</span> since <span data-ze-history="card:quarter-day">2 August</span>`,
		} {
			if !strings.Contains(article, want) {
				t.Errorf("the %s card lacks %s (owner ruling, website/AI.md)", card.title, want)
			}
		}
	}
	for _, kept := range []string{
		"Package behavior", "Visible behavior", "Generated inputs",
		"Check encoded bytes and parsed values. Verify configuration, state transitions and plugins. Mutation checks with gomu examine whether tests catch code changes.",
		"Start sessions and exchange route updates. Run editor commands, commits and reloads. Check output, errors and saved state.",
		"Generate inputs for parsers and decoders. Probe packets and configuration text for crashes. Replay saved failures as regression cases.",
		`<a href="quality/unit-fuzz-mutation/">Go tests and mutation checks →</a>`,
		`<a href="quality/functional-ci/">Scenarios and expected results →</a>`,
		`<a href="quality/unit-fuzz-mutation/#fuzz-targets-are-still-tests">Fuzz inputs and regression cases →</a>`,
		`<p class="index4-test-span"><span data-ze-history="card:span">Each graph shows its count at the last commit of each day, from 2 August to 3 August,`,
	} {
		if !strings.Contains(grid, kept) {
			t.Errorf("the test layer cards dropped %s", kept)
		}
	}
	for _, banned := range []string{` style="`, `data-ze-history-style`, `--c:`, `color-mix(`} {
		if strings.Contains(grid, banned) {
			t.Errorf("the test layer cards carry %s: a test count has no target, so a card takes no completion color", banned)
		}
	}

	var published struct {
		Days []string `json:"days"`
		View struct {
			Layers map[string]map[string]string `json:"layers"`
		} `json:"view"`
	}
	if err := readArtifactJSON(paths.Output, testHistoryArtifact, &published); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(published.Days, []string{"2026-08-02", "2026-08-03"}) {
		t.Errorf("the published test history covers %v, want each day since the fixture's quarter began", published.Days)
	}
	if len(published.View.Layers) != len(testLayers) {
		t.Fatalf("the published view holds %d layers, want one per card", len(published.View.Layers))
	}
	for id, values := range published.View.Layers {
		for name := range values {
			if name != "area" && name != "line" && name != "change" {
				t.Errorf("the view gives the layer %s a %s, want its two graph paths, its change and no color", id, name)
			}
		}
	}
	if !slices.Contains(namedArtifacts, testHistoryArtifact) {
		t.Error("data/test-history.json is not a named artifact, so ./le site check would not miss it")
	}

	trend := styleDeclared(t, "#proof.index4-evidence .index4-test-trend")
	if trend["position"] != "relative" || trend["--f"] == "" {
		t.Errorf("no rule lays the count over its graph and colors the graph from --f: position %q, --f %q", trend["position"], trend["--f"])
	}
	if strings.Contains(trend["--f"], "--release-near") || strings.Contains(trend["--f"], "--release-far") || strings.Contains(trend["--f"], "var(--c)") {
		t.Errorf("the test layer graph takes %q, a color of the completion scale", trend["--f"])
	}
}

// TestTheEvidenceCardsAreOneSet pins the owner ruling that the evidence cards
// sit as one consistent set with the countdown and the scenario card: one
// surface for the RFC card, the scenario card and the test layer cards, and
// no card inside a card (website/AI.md, "Owner rulings").
//
// Method: the three kinds of card must each take the countdown card's
// background and the same radius and border from the stylesheet; the cards
// inside the RFC and scenario sections must draw no box of their own; no rule
// may style the removed panel; and the large figures of the section must be
// smaller than the countdown's own.
// MUTATION: giving one kind of card another background or radius, boxing
// .rfc-card, or restoring a .index4-metric-panel rule turns it red.
func TestTheEvidenceCardsAreOneSet(t *testing.T) {
	surfaces := map[string]map[string]string{}
	for _, selector := range []string{
		"#proof.index4-evidence .index4-rfc-panel",
		"#proof.index4-evidence .index4-scenario-panel",
		"#proof.index4-evidence .index4-test-grid article",
	} {
		surfaces[selector] = styleDeclared(t, selector)
	}
	for selector, declared := range surfaces {
		if declared["background"] != "var(--release-card)" {
			t.Errorf("%s has the background %q, want the countdown card's (owner ruling, website/AI.md)", selector, declared["background"])
		}
		if declared["border-radius"] != "1.5rem" || declared["border"] != "1px solid var(--line)" {
			t.Errorf("%s has the radius %q and the border %q, want the set's 1.5rem and 1px solid var(--line)",
				selector, declared["border-radius"], declared["border"])
		}
	}
	for _, rule := range websiteStyleRules(t) {
		for _, selector := range rule.selectors {
			if strings.Contains(selector, ".index4-metric-panel") || strings.Contains(selector, ".index4-evidence-top") {
				t.Errorf("%s: %s styles the removed two-card row", rule.file, selector)
			}
			inner := strings.HasSuffix(selector, ".rfc-card") || strings.HasSuffix(selector, ".scenario-card")
			if !inner {
				continue
			}
			for _, declaration := range cssDeclarations(rule.body) {
				if declaration[0] == "border" || declaration[0] == "background" || declaration[0] == "padding" {
					t.Errorf("%s: %s draws a box inside its section: a card in a card (owner ruling, website/AI.md)", rule.file, selector)
				}
			}
		}
	}
	countdown := styleDeclared(t, ".site-home .release-big")["font-size"]
	scenario := styleDeclared(t, "#proof.index4-evidence .scenario-card .release-big")["font-size"]
	percentages := styleDeclared(t, "#proof.index4-evidence .rfc-card .release-big")["font-size"]
	if countdown != "clamp(5rem, 14vw, 10rem)" || scenario != "clamp(4rem, 10vw, 7rem)" || percentages != "clamp(3.2rem, 7vw, 5rem)" {
		t.Errorf("the large figures are sized %q (countdown), %q (scenario total) and %q (RFC percentages); "+
			"want each smaller than the one before it, in scale with its card", countdown, scenario, percentages)
	}
}
