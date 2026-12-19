// Design: website/AI.md -- owner rulings on the homepage countdown to the first release
// Related: home_release_test.go -- the fixture these renders read
package site

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/site/components"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// homeReleaseSection renders the homepage fixture and answers the countdown
// section alone, as a reader without JavaScript reads it: every history marker
// replaced by the value the build wrote into it (historyPlain).
func homeReleaseSection(t *testing.T) string {
	t.Helper()
	page, _ := renderHomeFixture(t)
	return historyPlain(t, sliceBetween(t, page, `<section id="release-progress"`, `<section class="home-section-panel home-section-panel-momentum"`))
}

// checkoutReleaseComponents reads this checkout's website/data/release-components.json.
func checkoutReleaseComponents(t *testing.T) releaseComponents {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(components.Path)))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := components.Parse(components.Path, content)
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

// TestHomepageCountdownPrecedesUpdates pins the owner ruling that the
// homepage has a "Road to the first release." section directly before
// "Recent development updates." (website/AI.md, "Owner rulings").
//
// Method: it renders the homepage from the fixture and requires the section
// after the hero and no other section between it and recent updates.
// MUTATION: moving {release_progress} in homeTemplate, or dropping it, turns it red.
func TestHomepageCountdownPrecedesUpdates(t *testing.T) {
	page, mirror := renderHomeFixture(t)
	countdownText, updates := strings.Index(mirror, "Road to the first release."), strings.Index(mirror, "Recent development updates.")
	if countdownText < 0 || updates < countdownText {
		t.Error("the homepage mirror does not carry the countdown before recent updates")
	}
	hero := strings.Index(page, `<section class="hero"`)
	countdown := strings.Index(page, `<section id="release-progress"`)
	if hero < 0 || countdown < hero {
		t.Fatalf("the countdown (at %d) does not follow the hero (at %d)", countdown, hero)
	}
	between := sliceBetween(t, page, `<section id="release-progress"`, `<section class="home-section-panel home-section-panel-momentum"`)
	if got := strings.Count(between, "<section"); got != 1 {
		t.Errorf("%d sections run from the countdown to recent updates, want the countdown alone", got)
	}
	if !strings.Contains(between, `<h2 id="release-title" class="release-title reveal">Road to the first release.</h2>`) {
		t.Error("the section before recent updates is not headed \"Road to the first release.\"")
	}
	if !strings.Contains(sliceBetween(t, page, `<section class="home-section-panel home-section-panel-momentum"`, "</h2>"), "Recent development updates.") {
		t.Error("the section after the countdown is not \"Recent development updates.\"")
	}
}

// The published countdown shows the two release specs still open and omits
// the quarter-wide graph, its caption and hover text from both formats.
func TestHomepageCountdownCountsTheSpecsLeft(t *testing.T) {
	page, mirror := renderHomeFixture(t)
	section := historyPlain(t, sliceBetween(t, page, `<section id="release-progress"`, `<section class="home-section-panel home-section-panel-momentum"`))
	for _, want := range []string{
		`<p class="release-eyebrow">Specs to the first release · counting down</p>`,
		`<p class="release-big">2</p>`,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the countdown lacks %s (owner ruling, website/AI.md)", want)
		}
	}
	for _, absent := range []string{"release-trend", "of the work still open", "Share of the work still open", "% still open ("} {
		if strings.Contains(page, absent) || strings.Contains(mirror, absent) {
			t.Errorf("published homepage includes the dormant graph's %q", absent)
		}
	}
}

// The same git fixture still supplies the original caption when a caller
// explicitly renders the quarter-wide graph.
func TestTheOptionalTrendCountsTheFixtureQuarter(t *testing.T) {
	paths := homeFixture(t)
	if _, err := homeReleaseProgress(paths); err != nil {
		t.Fatal(err)
	}
	components, err := readReleaseCatalog(paths.Source)
	if err != nil {
		t.Fatal(err)
	}
	var history releaseHistory
	if err := readArtifactJSON(paths.Output, releaseHistoryArtifact, &history); err != nil {
		t.Fatal(err)
	}
	section := optionalReleaseTrend(t, &components, &history)
	const caption = `<strong>50%</strong> of the work still open, down from 100% on 2 August (2 open, 2 closed, 1 added since)`
	if !strings.Contains(section, caption) {
		t.Errorf("optional graph lacks %s", caption)
	}
}

// TestHomepageCountdownMeasuresFromTheQuarter pins the owner ruling that
// progress is measured from the start of the quarter the components file
// names, showing the specs open then and the specs added, closed and moved
// after the release since.
//
// Method: the fixture's quarter is 2 August; four release specs were open the
// day before, one was added, two closed and one moved after the release.
// MUTATION: measuring from the first commit, or dropping a flow tile, turns it red.
func TestHomepageCountdownMeasuresFromTheQuarter(t *testing.T) {
	section := homeReleaseSection(t)
	stats := sliceBetween(t, section, `<dl class="release-stats">`, "</dl>")
	for _, want := range []string{
		`<div><dd>4</dd><dt>open on 2 August</dt></div>`,
		`<div><dd>+1</dd><dt>added since</dt></div>`,
		`<div><dd>−2</dd><dt>closed since</dt></div>`,
		`<div><dd>−1</dd><dt>moved after the release</dt></div>`,
	} {
		if !strings.Contains(stats, want) {
			t.Errorf("the flow tiles lack %s (owner ruling, website/AI.md): %s", want, stats)
		}
	}
	if !strings.Contains(section, "Work closed since 2 August, by component") {
		t.Error("the component cells do not say they measure from the quarter")
	}
}

// TestHomepageCountdownShowsEachComponentAsOneCell pins the owner ruling that
// each component is one compact cell with its percentage closed and a
// sparkline, colored for its share closed, ordered by the specs left, fewest
// first, and that no list of specs takes the room.
//
// Method: the fixture's RPKI has none left, BGP one left and one closed, BMP
// one left and none closed, so the cells read RPKI 100%, BGP 50%, BMP 0%. In
// that fixture the share closed falls in the same order, so the hand-built
// countdown, where Gamma (1 left, 0%) comes before Alpha (3 left, 25%),
// decides the order.
// MUTATION: listing the open specs, ordering by name or by share, or dropping
// the sparkline or the color turns it red.
func TestHomepageCountdownShowsEachComponentAsOneCell(t *testing.T) {
	section := homeReleaseSection(t)
	names, percents := releaseCells(t, section)
	if !slices.Equal(names, []string{"RPKI", "BGP", "BMP"}) || !slices.Equal(percents, []string{"100", "50", "0"}) {
		t.Errorf("cells = %v at %v%%, want [RPKI BGP BMP] at [100 50 0]%% (owner ruling, website/AI.md)", names, percents)
	}
	if order, _ := releaseCells(t, renderReleaseFixture(t)); !slices.Equal(order, []string{"Beta", "Gamma", "Alpha"}) {
		t.Errorf("cells run %v, want [Beta Gamma Alpha]: 0, 1 and 3 specs left (owner ruling, website/AI.md)", order)
	}
	for _, percent := range []int{100, 50, 0} {
		if !strings.Contains(section, `style="--c: `+releaseCompletionColor(percent)+`"`) {
			t.Errorf("no cell is colored for %d%% closed", percent)
		}
	}
	if got := strings.Count(section, `class="release-cell-spark"`); got != len(names) {
		t.Errorf("%d of %d cells carry a sparkline", got, len(names))
	}
	for _, title := range []string{"BGP open", "BMP added"} {
		if strings.Contains(section, title) {
			t.Errorf("the countdown lists the open spec %q, which the cells replaced", title)
		}
	}
}

// TestTheCompletionScaleRunsFromFarToNearThroughBlueAndGreen pins the owner
// ruling that the cell colors run on a spectrum from far (orange and pink) to
// near completion (blue and green), in both themes.
//
// Method: it reads the scale at 0%, 90% and 100%, and requires every scale
// color declared in the dark and in the light theme.
// MUTATION: a scale without blue or green, or a theme without them, turns it red.
func TestTheCompletionScaleRunsFromFarToNearThroughBlueAndGreen(t *testing.T) {
	if far := releaseCompletionColor(0); !strings.Contains(far, "--release-far") || !strings.Contains(far, "--release-pink") {
		t.Errorf("0%% closed is %q, want the far end, orange and pink", far)
	}
	if nearly := releaseCompletionColor(90); !strings.Contains(nearly, "--release-blue") || !strings.Contains(nearly, "--release-near") {
		t.Errorf("90%% closed is %q, want blue and green", nearly)
	}
	if done := releaseCompletionColor(100); !strings.Contains(done, "var(--release-near) 100%") {
		t.Errorf("100%% closed is %q, want green", done)
	}
	for _, theme := range []string{`:root[data-theme="dark"]`, `:root[data-theme="light"]`} {
		declared := false
		for _, rule := range websiteStyleRules(t) {
			if !slices.Contains(rule.selectors, theme) || !strings.Contains(rule.body, "--release-near:") {
				continue
			}
			declared = true
			for _, color := range []string{"--release-far:", "--release-pink:", "--release-violet:", "--release-blue:"} {
				if !strings.Contains(rule.body, color) {
					t.Errorf("%s: %s declares the scale without %s", rule.file, theme, strings.TrimSuffix(color, ":"))
				}
			}
		}
		if !declared {
			t.Errorf("no stylesheet declares the completion scale for %s", theme)
		}
	}
}

// TestHomepageCountdownKeepsAComponentAtZero pins the owner ruling that a
// component with no spec left keeps its cell.
//
// Method: the fixture's RPKI closed its only spec, so its cell must remain,
// with nothing left and its one closed spec.
// MUTATION: skipping a row whose open list is empty turns it red.
func TestHomepageCountdownKeepsAComponentAtZero(t *testing.T) {
	section := homeReleaseSection(t)
	cell := sliceBetween(t, section, `title="Route origin validation:`, "</li>")
	for _, want := range []string{
		`<span class="release-cell-name">RPKI</span>`,
		`<span class="release-cell-pct">100<small>%</small></span>`,
		`<span class="release-cell-left">0 left · 1 closed</span>`,
	} {
		if !strings.Contains(cell, want) {
			t.Errorf("the RPKI cell at zero lacks %s (owner ruling, website/AI.md)", want)
		}
	}
}

// TestReleaseComponentsKeepBMPApartFromBGP pins the owner ruling that BMP is a
// component of its own, separate from BGP.
//
// Method: it reads this checkout's components file and every spec's
// declaration of its component (its Subsystem row, a components list, or the
// closed-before-rows record), and requires a bgp and a bmp component, with
// every BMP spec declared under bmp and none under bgp. A BMP spec is one whose
// name holds bmp as a hyphen-separated word (isBMPSpec): bmp-statistics-... and
// show-rib-6-bmp alike.
// MUTATION: merging the bmp component into bgp, or writing bgp in a BMP
// spec's Subsystem row, turns it red.
func TestReleaseComponentsKeepBMPApartFromBGP(t *testing.T) {
	catalog := checkoutReleaseComponents(t)
	// The components themselves come from the catalog alone: a spec's row
	// naming bmp proves nothing once the catalog has merged bmp into bgp.
	hasBGP := catalog.KindOf("bgp") == components.KindRelease
	hasBMP := catalog.KindOf("bmp") == components.KindRelease
	if !hasBGP || !hasBMP {
		t.Fatalf("the components file holds the release components bgp=%t and bmp=%t, want both (owner ruling, website/AI.md)", hasBGP, hasBMP)
	}
	specs := map[string][]string{}
	for _, component := range catalog.Release {
		specs[component.ID] = append(specs[component.ID], component.Specs...)
	}
	for name, id := range catalog.ClosedBeforeRows {
		specs[id] = append(specs[id], name)
	}
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(filepath.Join(root, "plan"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "spec-") || !strings.HasSuffix(entry.Name(), ".md") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, id := range specstatus.SubsystemRows(string(text)) {
			specs[id] = append(specs[id], strings.TrimSuffix(strings.TrimPrefix(entry.Name(), "spec-"), ".md"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	bgp, hasBGP := specs["bgp"]
	bmp, hasBMP := specs["bmp"]
	if !hasBGP || !hasBMP {
		t.Fatalf("the specs declare bgp=%t and bmp=%t, want both (owner ruling, website/AI.md)", hasBGP, hasBMP)
	}
	if len(bmp) == 0 {
		t.Error("no spec declares the bmp component")
	}
	for _, name := range bgp {
		if isBMPSpec(name) {
			t.Errorf("the BMP spec %s is listed under bgp", name)
		}
	}
	for _, name := range bmp {
		if !isBMPSpec(name) {
			t.Errorf("the bmp component lists %s, which is not a BMP spec", name)
		}
	}
}

// isBMPSpec reports whether a spec name, without its spec- prefix and .md
// suffix, holds bmp as one of its hyphen-separated words.
func isBMPSpec(name string) bool {
	return slices.Contains(strings.Split(name, "-"), "bmp")
}

// releaseLogElement reports whether a selector styles the closed-spec popover
// itself, rather than a part inside it or its open state.
var releaseLogElement = regexp.MustCompile(`(^|\s)\.release-log($|[\[.])`)

// TestTheClosedSpecsOpenAsAPopover pins the owner ruling that the list of
// closed specs opens from the "Last closed" line as a popover that takes no
// room on the page while it is closed.
//
// Method: it requires the button to target the list by id, the list to be a
// popover holding every closed spec newest day first, and no style rule on the
// closed popover to set display, which would show it in the page.
// MUTATION: rendering the list inline, or giving .release-log a display of its
// own outside :popover-open, turns it red.
func TestTheClosedSpecsOpenAsAPopover(t *testing.T) {
	section := homeReleaseSection(t)
	if !strings.Contains(sliceBetween(t, section, `<p class="release-last">`, "</p>"),
		`<button type="button" class="release-last-open" popovertarget="release-closed-log"><strong>rpki-done</strong>`) {
		t.Error("the Last closed line does not open the closed-spec list (owner ruling, website/AI.md)")
	}
	log := sliceBetween(t, section, `<div id="release-closed-log" class="release-log" popover>`, `<p class="release-more">`)
	newest, oldest := strings.Index(log, "rpki-done"), strings.Index(log, "bgp-closed")
	if newest < 0 || oldest < newest {
		t.Errorf("the popover does not list rpki-done (3 August) before bgp-closed (2 August): %s", log)
	}
	for _, rule := range websiteStyleRules(t) {
		for _, selector := range rule.selectors {
			if !releaseLogElement.MatchString(selector) || strings.Contains(selector, ":popover-open") {
				continue
			}
			for _, declaration := range cssDeclarations(rule.body) {
				if declaration[0] == "display" {
					t.Errorf("%s: %q sets display: %s on the closed popover, so it takes room on the page",
						rule.file, selector, declaration[1])
				}
			}
		}
	}
}

// TestVPPIsShownAfterTheRelease pins the owner ruling that VPP is shown apart,
// after the first release and outside the count, as working but not supported
// in the first release.
//
// Method: it requires this checkout's components file to hold VPP among the
// components after the release, saying so, and no release component named
// VPP; and the fixture's homepage to show the VPP strip apart from the cells.
// MUTATION: moving VPP into the release components, or changing its note, turns it red.
func TestVPPIsShownAfterTheRelease(t *testing.T) {
	components := checkoutReleaseComponents(t)
	vpp := slices.IndexFunc(components.After, func(component releaseComponent) bool { return component.ID == "vpp" })
	if vpp < 0 {
		t.Fatal("the components file shows no VPP after the first release (owner ruling, website/AI.md)")
	}
	if note := components.After[vpp].Note; note != "Partial kernel parity, unsupported" {
		t.Errorf("the VPP note reads %q, want \"Partial kernel parity, unsupported\"", note)
	}
	for _, component := range components.Release {
		if component.ID == "vpp" || strings.Contains(component.Short, "VPP") {
			t.Errorf("the release component %s (%s) counts VPP", component.ID, component.Short)
		}
	}

	section := homeReleaseSection(t)
	if got := strings.Count(section, `<span class="release-after-tag">Planned for after the first release</span>`); got != 1 {
		t.Errorf("the after-release row carries its label %d times, want once", got)
	}
	strip := sliceBetween(t, section, `<a class="release-after"`, "</a>")
	for _, want := range []string{
		`<strong>VPP data plane</strong><span>Partial kernel parity, unsupported</span>`,
		`<span class="release-after-count">1 spec</span>`,
	} {
		if !strings.Contains(strip, want) {
			t.Errorf("the VPP strip lacks %s", want)
		}
	}
	if cells := sliceBetween(t, section, `<ol class="release-cells">`, "</ol>"); strings.Contains(cells, "VPP") {
		t.Error("VPP has a cell among the release components")
	}
}

// TestADelayedComponentSaysPostRelease pins the owner ruling that a component
// at zero only because its specs moved after the first release says so,
// while one at zero because its work closed may read 100%.
//
// Method: three hand-built rows: one whose every spec moved after the release,
// one that closed its work and moved one spec, one with nothing listed.
// MUTATION: rendering the percentage for the first row, or dropping the
// post-release mark, turns it red.
func TestADelayedComponentSaysPostRelease(t *testing.T) {
	delayed := releaseRow{component: &releaseComponent{ID: "isis", Short: "IS-IS", Title: "IS-IS"}, delayed: 2, movedOut: 2}
	done := releaseRow{component: &releaseComponent{ID: "ospf", Short: "OSPF", Title: "OSPF"}, closed: []string{"a", "b", "c"}, delayed: 1}
	// A component whose release work all closed before the quarter began has
	// nothing left and nothing closed, and only later work filed after the
	// release: it is done, so it reads 100%, never Post-release.
	before := releaseRow{component: &releaseComponent{ID: "mpls", Short: "MPLS", Title: "MPLS"}, delayed: 3}
	history := releaseHistory{Quarter: "2026-10-01", Components: map[string][]int{},
		Days: []releaseHistoryDay{{Date: "2026-10-01", Open: 3}, {Date: "2026-10-02", Closed: 3}}}
	section, err := publishReleaseProgress(t.TempDir(), &releaseComponents{}, &history, []releaseRow{delayed, done, before}, nil)
	if err != nil {
		t.Fatal(err)
	}
	html := historyPlain(t, section)
	isis := sliceBetween(t, html, `title="IS-IS:`, "</li>")
	if !strings.Contains(isis, "Post-release</span>") || strings.Contains(isis, "100<small>%") {
		t.Errorf("a component whose specs all moved after the release must say Post-release, not 100%%: %s (owner ruling, website/AI.md)", isis)
	}
	if !strings.Contains(isis, `<span class="release-cell-delayed">2 post-release</span>`) {
		t.Errorf("the IS-IS cell must name its 2 post-release specs: %s", isis)
	}
	ospf := sliceBetween(t, html, `title="OSPF:`, "</li>")
	if !strings.Contains(ospf, "100<small>%</small>") || !strings.Contains(ospf, "1 post-release") {
		t.Errorf("a component that closed its work reads 100%% and still names what moved: %s (owner ruling, website/AI.md)", ospf)
	}
	mpls := sliceBetween(t, html, `title="MPLS:`, "</li>")
	if strings.Contains(mpls, "Post-release</span>") || !strings.Contains(mpls, "100<small>%</small>") || !strings.Contains(mpls, "3 post-release") {
		t.Errorf("a component whose release work closed before the quarter reads 100%% and names its later work: %s (owner ruling, website/AI.md)", mpls)
	}
}

// TestReleaseComponentsNameTheRoutingProtocols pins the owner ruling that
// OSPF, IS-IS, MPLS and BFD with VRRP are components of their own.
//
// Method: it reads this checkout's components file and requires each id, and
// no merged igp-mpls component.
// MUTATION: merging them back into one igp-mpls component turns it red.
func TestReleaseComponentsNameTheRoutingProtocols(t *testing.T) {
	components := checkoutReleaseComponents(t)
	ids := map[string]bool{}
	for _, component := range components.Release {
		ids[component.ID] = true
	}
	for _, want := range []string{"ospf", "isis", "mpls", "bfd-vrrp"} {
		if !ids[want] {
			t.Errorf("the components file lacks the %s component (owner ruling, website/AI.md)", want)
		}
	}
	if ids["igp-mpls"] {
		t.Error("the components file still merges the routing protocols into igp-mpls (owner ruling, website/AI.md)")
	}
}

// TestReleaseCellsCarryOverlayDataThroughHistoryMarkers pins the owner ruling
// that each homepage countdown cell carries concrete implemented capabilities,
// known limits, verified feature/test/interop coverage, and remaining spec
// bucket counts via data-ze-history markers backed by data/release-history.json.
func TestReleaseCellsCarryOverlayDataThroughHistoryMarkers(t *testing.T) {
	catalog := checkoutReleaseComponents(t)
	for _, component := range catalog.Release {
		if component.Summary == "" {
			t.Errorf("release component %q has no summary in website/%s", component.ID, components.File)
		}
		if len(component.Capabilities) == 0 {
			t.Errorf("release component %q lists no concrete capabilities in website/%s", component.ID, components.File)
		}
		for _, capText := range component.Capabilities {
			if strings.Contains(capText, "VPP") {
				t.Errorf("release component %q capability %q mentions VPP (owner ruling: VPP stays after the release)", component.ID, capText)
			}
		}
	}

	row := releaseRow{
		component: &releaseComponent{
			ID:           "ospf",
			Short:        "OSPF",
			Title:        "OSPF (v2 and v3)",
			Summary:      "Unified native OSPF engine.",
			Capabilities: []string{"OSPFv2 and OSPFv3", "Stub and NSSA areas"},
			Limitations:  "Single-ABR NSSA default is post-release.",
		},
		open:     []releaseSpec{{title: "Hidden spec title", bucket: "release-features"}},
		closed:   []string{"closed-one"},
		features: releaseFeatureSummary{total: 2, complete: 1, partial: 1, tests: 14, interop: 8},
	}
	history := releaseHistory{
		Quarter: "2026-10-01",
		Components: map[string][]int{
			"ospf": {0, 1},
		},
		Days: []releaseHistoryDay{{Date: "2026-10-01", Open: 2}, {Date: "2026-10-02", Open: 1, Closed: 1}},
	}
	section, err := publishReleaseProgress(t.TempDir(), &releaseComponents{}, &history, []releaseRow{row}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{
		`data-ze-history-data-release-heading="cells.0:heading"`,
		`data-ze-history-data-release-summary="cells.0:summary"`,
		`data-ze-history-data-release-capabilities="cells.0:capabilities"`,
		`data-ze-history-data-release-limitations="cells.0:limitations"`,
		`data-ze-history-data-release-features="cells.0:features"`,
		`data-ze-history-data-release-remaining="cells.0:remaining"`,
	} {
		if !strings.Contains(section, marker) {
			t.Errorf("countdown cell lacks history marker %s", marker)
		}
	}
	plain := historyPlain(t, section)
	for _, want := range []string{
		`data-release-capabilities="OSPFv2 and OSPFv3` + "\n" + `Stub and NSSA areas"`,
		`data-release-limitations="Single-ABR NSSA default is post-release."`,
		`data-release-features="2 features (1 full scope, 1 partial) · 14 real-path tests · 8 interop scenarios"`,
		`data-release-remaining="1 feature"`,
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("rendered cell lacks %s", want)
		}
	}
	if strings.Contains(plain, "Hidden spec title") {
		t.Error("countdown cell leaked an open spec title into the overlay")
	}
}

// TestReleaseEyebrowDoesNotWrapAtDesktopWidth pins the owner ruling that the
// desktop .release-stats grid caps its tile width so the countdown eyebrow
// ("Specs to the first release · counting down") does not wrap at "down".
func TestReleaseEyebrowDoesNotWrapAtDesktopWidth(t *testing.T) {
	foundCap := false
	for _, rule := range websiteStyleRules(t) {
		if !slices.Contains(rule.selectors, ".site-home .release-stats") {
			continue
		}
		for _, decl := range cssDeclarations(rule.body) {
			if decl[0] == "grid-template-columns" && strings.Contains(decl[1], "8.5rem") {
				foundCap = true
			}
		}
	}
	if !foundCap {
		t.Error(".site-home .release-stats no longer caps desktop stat tile width at 8.5rem, allowing the countdown eyebrow to wrap at \"down\"")
	}
}
