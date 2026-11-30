// Design: website/AI.md -- owner rulings on the homepage scenario card
// Related: home_interop.go -- the card these render
// Related: home_interop_history_test.go -- the history fixtures and the areas file helpers
package site

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	sitefacts "github.com/ze-software/ze/internal/le/site/facts"
)

// interopCardFixture renders the scenario card's markup from this checkout's
// areas file and a snapshot in which every named area holds scenarios, more
// for an area earlier in the file. other is the snapshot's bucket of
// unreviewed cases, and empty leaves the key out, as an older snapshot does.
func interopCardFixture(t *testing.T, other string) string {
	t.Helper()
	areas := checkoutInteropAreas(t)
	var facts strings.Builder
	facts.WriteString(`{"interop":{"suite_count":8,"scenarios":399,"target_display":"13","protocols":{`)
	written := 0
	for index := range areas.Areas {
		id := areas.Areas[index].ID
		count := strconv.Itoa(100 - index)
		if id == sitefacts.InteropProtocolOther {
			if other == "" {
				continue
			}
			count = other
		}
		if written > 0 {
			facts.WriteString(",")
		}
		written++
		facts.WriteString(strconv.Quote(id))
		facts.WriteString(":")
		facts.WriteString(count)
	}
	facts.WriteString(`}}}`)
	snapshot, err := parseSiteFactSnapshot([]byte(facts.String()))
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := interopSnapshotCounts(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	card, err := interopMarkup(&areas, interopRows(&areas, &recorded), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return card
}

// homeScenarioSection renders the homepage fixture and answers the scenario
// section alone, with the mirror of the whole page.
func homeScenarioSection(t *testing.T) (section, mirror string) {
	t.Helper()
	page, mirror := renderHomeFixture(t)
	return sliceBetween(t, page, `<section class="index4-scenario-panel"`, `<div class="index4-test-grid"`), mirror
}

var scenarioBoxName = regexp.MustCompile(`<span class="scenario-box-name">([^<]*)</span>`)

// TestTheScenarioSectionIsACountdownStyleCard pins the owner ruling that the
// section "Where the N scenarios are defined" is a card like the countdown: a
// large gradient total and tiles for the lab suites, the areas and the
// scenarios added since the quarter began (website/AI.md, "Owner rulings").
//
// Method: it renders the homepage fixture and requires the total in the
// countdown's own large figure, marked as the snapshot's value, the three
// tiles, and no table left in the section.
// MUTATION: restoring the table, or dropping a tile, turns it red.
func TestTheScenarioSectionIsACountdownStyleCard(t *testing.T) {
	section, _ := homeScenarioSection(t)
	for _, want := range []string{
		`<div class="scenario-card" data-ze-history-file="` + interopHistoryArtifact + `">`,
		`<p class="release-big">` + markedFact("interop.scenarios", "399") + `</p>`,
		`<div><dd>` + markedFact("interop.suite_count", "8") + `</dd><dt>lab suites</dt></div>`,
		`<div><dd><span data-ze-history="card:area-count">20</span></dd><dt>protocols and test areas</dt></div>`,
		`<div><dd>+<span data-ze-history="card:added">0</span></dd><dt>scenarios added since <span data-ze-history="card:quarter-day">2 August</span></dt></div>`,
		`Where the ` + markedFact("interop.scenarios", "399") + ` scenarios are defined.`,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the scenario card lacks %s (owner ruling, website/AI.md)", want)
		}
	}
	if strings.Contains(section, "<table") {
		t.Error("the scenario section still holds a table (owner ruling, website/AI.md)")
	}
}

// TestScenarioAreasRunFromMostToFewest pins the owner ruling that the areas
// are rows in two columns, ordered by scenario count, most first.
//
// Method: the fixture's snapshot gives BGP 144, IPsec 85, OSPFv2 36 and so on
// down to GTSM 1; areas at one count run by label; the empty Other area has no
// row.
// The two columns are the stylesheet's: the rule on the list itself.
// MUTATION: keeping the areas file's order, ordering by label, or laying the
// rows out in one column turns it red.
func TestScenarioAreasRunFromMostToFewest(t *testing.T) {
	section, _ := homeScenarioSection(t)
	var names []string
	for _, match := range scenarioBoxName.FindAllStringSubmatch(section, -1) {
		names = append(names, html.UnescapeString(match[1]))
	}
	want := []string{
		"BGP", "IPsec", "OSPFv2", "OSPFv3", "Multi-node topologies", "PPPoE", "IS-IS", "L2TP", "RADIUS", "RSVP-TE",
		"AS112", "BFD", "BMP", "DHCPv4", "LDP", "RPKI / RTR", "DHCPv6", "DNS", "VRRP", "GTSM",
	}
	if !slices.Equal(names, want) {
		t.Errorf("areas run %v, want %v (owner ruling, website/AI.md)", names, want)
	}
	columns := ""
	for _, rule := range websiteStyleRules(t) {
		if !slices.Contains(rule.selectors, ".site-home .scenario-areas") {
			continue
		}
		for _, declaration := range cssDeclarations(rule.body) {
			// A narrow screen stacks the rows in one column, in a media query the
			// rule reader flattens; the two columns are the rule that is not it.
			if declaration[0] == "columns" && declaration[1] == "2" {
				columns = declaration[1]
			}
		}
	}
	if columns != "2" {
		t.Error("no rule lays the area rows out in two columns (owner ruling, website/AI.md)")
	}
}

// TestEachAreaBoxCarriesItsCountAndCountSparkline pins the owner ruling that
// each area's box holds the area's name, its count and a graph of its number
// of scenarios on each day of the quarter, never a percentage, and that the
// name and the count lie over the graph in one short box.
//
// Method: the BGP row of the fixture must hold a box whose first child is the
// graph, then the name and the snapshot's marked count, and mark its two graph
// paths as values of data/interop-history.json; the stylesheet must lay the
// graph over the whole box. The graph itself is read from interopSparkline: it
// draws the count on the area's own scale and breaks at a day whose areas are
// unknown. The box's color is TestNoScenarioBoxTakesACompletionColor's.
// MUTATION: dropping the graph, stacking the graph under the text again, or
// drawing an unknown day at zero turns it red.
func TestEachAreaBoxCarriesItsCountAndCountSparkline(t *testing.T) {
	section, _ := homeScenarioSection(t)
	box := sliceBetween(t, section, `<li class="scenario-area scenario-family-routing">`, `</li>`)
	for _, want := range []string{
		`<div class="scenario-box"><svg class="scenario-box-spark"`,
		`</svg><span class="scenario-box-name">BGP</span><span class="scenario-box-count">` + markedFact("interop.protocols.bgp", "144") + `</span></div>`,
		`data-ze-history-d="areas.bgp:area" d="`,
		`data-ze-history-d="areas.bgp:line" d="`,
		`<p class="scenario-covers">Route exchange, path attributes, graceful restart, route reflection, route-server and session cases.</p>`,
	} {
		if !strings.Contains(box, want) {
			t.Errorf("the BGP row lacks %s (owner ruling, website/AI.md)", want)
		}
	}
	over := false
	for _, rule := range websiteStyleRules(t) {
		if !slices.Contains(rule.selectors, ".site-home .scenario-box-spark") {
			continue
		}
		declared := map[string]string{}
		for _, declaration := range cssDeclarations(rule.body) {
			declared[declaration[0]] = declaration[1]
		}
		if declared["position"] == "absolute" && declared["inset"] == "0" {
			over = true
		}
	}
	if !over {
		t.Error("no rule lays the graph over the whole box, so the name and count do not sit on it (owner ruling, website/AI.md)")
	}

	one, two, four := 1, 2, 4
	area, line := interopSparkline([]*int{&one, &two, nil, &four, &four})
	if line != "M0.0,23.0 L0.0,23.0 L25.0,16.0 M75.0,2.0 L75.0,2.0 L100.0,2.0" {
		t.Errorf("the graph of 1, 2, unknown, 4, 4 is %q, want the count on its own scale, broken at the unknown day", line)
	}
	if area != "M0.0,30 L0.0,23.0 L25.0,16.0 L25.0,30 Z M75.0,30 L75.0,2.0 L100.0,2.0 L100.0,30 Z" {
		t.Errorf("the area under 1, 2, unknown, 4, 4 is %q, want two closed areas", area)
	}
	if area, line := interopSparkline(nil); area != "" || line != "" {
		t.Errorf("a series of no day drew %q and %q, want nothing", area, line)
	}
}

// TestNoScenarioSectionTextIsDropped pins the owner ruling that the card
// drops no text of the table it replaced (website style guide, information
// preservation): every area's label and "What the cases cover" sentence, the
// caption, the column names, the All scenarios line and the lab link.
//
// Method: the labels and sentences are this checkout's areas file, which
// holds the table's own words; each must reach the page and the Markdown
// mirror.
// MUTATION: hiding the sentences behind a control, or dropping the caption or
// the All scenarios line, turns it red.
func TestNoScenarioSectionTextIsDropped(t *testing.T) {
	section, mirror := homeScenarioSection(t)
	areas := checkoutInteropAreas(t)
	for index := range areas.Areas {
		area := &areas.Areas[index]
		if area.ID == sitefacts.InteropProtocolOther {
			continue // shown only while it holds a scenario: TestHomepageOtherProtocolsStayVisible
		}
		for _, text := range []string{area.Label, area.Covers} {
			if !strings.Contains(section, html.EscapeString(text)) {
				t.Errorf("the scenario card dropped %q (owner ruling, website/AI.md)", text)
			}
			if !strings.Contains(mirror, text) {
				t.Errorf("the homepage mirror dropped %q", text)
			}
		}
	}
	for _, want := range []string{
		"The scenarios behind the figure",
		`<a href="labs/bgp-interop/">Explore the BGP lab →</a>`,
		" lab suites. The shared suite is split by primary protocol; the two RADIUS suites are combined.",
		"Protocol or test area", "Scenarios", "What the cases cover",
		"<strong>All scenarios</strong>",
		"Each scenario counts toward one category only. If it tests several protocols, we group it only under the main one it tests.",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the scenario card dropped %s (owner ruling, website/AI.md)", want)
		}
	}
}

// TestScenarioFamiliesShowAsALegend pins the owner ruling that the families
// of areas show as a color legend drawn from the countdown palette.
//
// Method: every family this checkout's areas file declares must be an entry
// of the card's legend, have a style rule that sets its color from a
// --release-* color, and be the class of each row of that family.
// MUTATION: dropping the legend, or declaring a family with no color, turns it red.
func TestScenarioFamiliesShowAsALegend(t *testing.T) {
	section, _ := homeScenarioSection(t)
	legend := sliceBetween(t, section, `<ul class="scenario-legend"`, `</ul>`)
	areas := checkoutInteropAreas(t)
	if len(areas.Families) == 0 {
		t.Fatal("the areas file declares no family")
	}
	rules := websiteStyleRules(t)
	for _, family := range areas.Families {
		class := "scenario-family-" + family.ID
		if !strings.Contains(legend, `<li class="`+class+`">`+html.EscapeString(family.Label)+`</li>`) {
			t.Errorf("the legend lacks the family %s (owner ruling, website/AI.md): %s", family.Label, legend)
		}
		colored := false
		for _, rule := range rules {
			if !slices.ContainsFunc(rule.selectors, func(selector string) bool { return strings.HasSuffix(selector, "."+class) }) {
				continue
			}
			if strings.Contains(rule.body, "--f: var(--release-") {
				colored = true
			}
		}
		if !colored {
			t.Errorf("no style rule colors the family %s from the countdown palette", family.ID)
		}
	}
	if !strings.Contains(section, `<li class="scenario-area scenario-family-multi-node">`) {
		t.Error("no row carries its family's class")
	}
}

// VALIDATES: the build publishes the scenario history with the card's view as
// data/interop-history.json, a named artifact, and facts that describe no day
// of the history end the graphs with a sentence, never by refusing the build.
// Method: the homepage fixture's repository holds no scenario, and its
// snapshot states 399.
func TestTheScenarioCardPublishesItsHistoryView(t *testing.T) {
	paths := homeFixture(t)
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	var published interopHistory
	if err := readArtifactJSON(paths.Output, interopHistoryArtifact, &published); err != nil {
		t.Fatal(err)
	}
	if published.View == nil {
		t.Fatal("data/interop-history.json was published without its view")
	}
	if published.Through != nil || published.Unmatched == "" {
		t.Errorf("the history matched a day (%v) for facts no day holds", published.Through)
	}
	if !strings.Contains(published.View.Card.Span, "from 2 August to 3 August.") ||
		!strings.Contains(published.View.Card.Span, "recorded on a day the graphs do not show") {
		t.Errorf("the card does not say its graphs end on another day than the counts: %q", published.View.Card.Span)
	}
	if got := len(published.View.Areas); got != len(sitefacts.InteropProtocolKeys()) {
		t.Errorf("the view holds %d areas, want every key of the partition", got)
	}
	if !slices.Contains(namedArtifacts, interopHistoryArtifact) {
		t.Error("data/interop-history.json is not a named artifact, so ./le site check would not miss it")
	}
}

// scenarioCompletionColors are the colors only the countdown's completion
// scale mixes: its two ends, far (orange) and near (green), are in every one.
var scenarioCompletionColors = regexp.MustCompile(`color-mix\(in oklab, var\(--release-(pink|violet|blue|near)\) \d+%, var\(--release-(far|pink|violet|blue)\)\)`)

// TestNoScenarioBoxTakesACompletionColor pins the owner ruling that a
// scenario box is never colored on the countdown's far-to-near completion
// scale: a scenario count has no target, so no color may say done or far from
// done. A box takes the color of its area's family, the same for every area
// of the family (website/AI.md, "Owner rulings").
//
// Method: the rendered section must hold no color of the completion scale, no
// style attribute and no style marker; the published view must give an area
// its two graph paths and nothing else; and every rule that styles a scenario
// box or its graph must color it from --f, the family's color, and never from
// --c, the completion color of a countdown cell.
// MUTATION: coloring a box by its share of the largest area, or drawing its
// graph in a countdown cell's color, turns it red.
func TestNoScenarioBoxTakesACompletionColor(t *testing.T) {
	for percent := 0; percent <= 100; percent += 20 {
		if !scenarioCompletionColors.MatchString(releaseCompletionColor(percent)) {
			t.Fatalf("the pattern does not match the completion color at %d%%, so it proves nothing: %s", percent, releaseCompletionColor(percent))
		}
	}
	section, _ := homeScenarioSection(t)
	card := sliceBetween(t, section, `<ol class="scenario-areas">`, `</ol>`)
	if found := scenarioCompletionColors.FindString(card); found != "" {
		t.Errorf("a scenario box takes the completion color %s (owner ruling, website/AI.md)", found)
	}
	for _, banned := range []string{` style="`, `data-ze-history-style`, `--c:`} {
		if strings.Contains(card, banned) {
			t.Errorf("the area rows carry %s: a box is colored by its family's class alone (owner ruling, website/AI.md)", banned)
		}
	}
	paths := homeFixture(t)
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	var published struct {
		View struct {
			Areas map[string]map[string]string `json:"areas"`
		} `json:"view"`
	}
	if err := readArtifactJSON(paths.Output, interopHistoryArtifact, &published); err != nil {
		t.Fatal(err)
	}
	if len(published.View.Areas) == 0 {
		t.Fatal("the published view holds no area")
	}
	for id, values := range published.View.Areas {
		for name := range values {
			if name != "area" && name != "line" {
				t.Errorf("the view gives the area %s a %s, want its two graph paths and no color", id, name)
			}
		}
	}
	styled := 0
	for _, rule := range websiteStyleRules(t) {
		if !slices.ContainsFunc(rule.selectors, func(selector string) bool {
			return strings.Contains(selector, ".scenario-box") || strings.Contains(selector, ".scenario-spark")
		}) {
			continue
		}
		styled++
		if strings.Contains(rule.body, "var(--c)") {
			t.Errorf("%s: %v colors a scenario box from --c, a countdown cell's completion color", rule.file, rule.selectors)
		}
	}
	if styled == 0 {
		t.Fatal("no style rule names a scenario box, so the stylesheet check judged nothing")
	}
	colored := false
	for _, rule := range websiteStyleRules(t) {
		if slices.Contains(rule.selectors, ".site-home .scenario-box") && strings.Contains(rule.body, "var(--f") {
			colored = true
		}
	}
	if !colored {
		t.Error("the scenario box is not colored from --f, its family's color (owner ruling, website/AI.md)")
	}
}

// TestTheScenarioTotalKeepsTheCountdownGradient pins the owner ruling that the
// card's large total is a gradient figure like the countdown's, a decoration
// and not a completion color.
//
// Method: the evidence section colors every paragraph under its id, which
// outranks the countdown's own rule, so a rule under that id must give the
// card's total the gradient, clipped to the text, with a transparent color.
// MUTATION: dropping that rule leaves the total in the section's flat grey
// and turns it red.
func TestTheScenarioTotalKeepsTheCountdownGradient(t *testing.T) {
	for _, rule := range websiteStyleRules(t) {
		if !slices.Contains(rule.selectors, "#proof.index4-evidence .scenario-card .release-big") {
			continue
		}
		declared := map[string]string{}
		for _, declaration := range cssDeclarations(rule.body) {
			declared[declaration[0]] = declaration[1]
		}
		if !strings.HasPrefix(declared["background"], "linear-gradient(") {
			t.Errorf("the scenario total's background is %q, want the countdown's gradient", declared["background"])
		}
		if declared["background-clip"] != "text" || declared["color"] != "transparent" {
			t.Errorf("the scenario total is not drawn through its text: background-clip %q, color %q", declared["background-clip"], declared["color"])
		}
		return
	}
	t.Error("no rule under the evidence section's id gives the scenario total its gradient (owner ruling, website/AI.md)")
}

// TestTheScenarioSectionIsOneContainer pins the owner ruling that the scenario
// section is one container, not a card inside a panel, with one eyebrow and
// one heading.
//
// Method: the rendered section must open with the eyebrow "The scenarios
// behind the figure", the heading with the marked total and the lab link, in
// that order before the large total; hold no second eyebrow; and the
// stylesheet must draw a box (border, background or padding) on the section
// and none on the card inside it.
// MUTATION: giving .scenario-card a border or background again, or restoring
// the "Interoperability scenarios defined" eyebrow, turns it red.
func TestTheScenarioSectionIsOneContainer(t *testing.T) {
	section, _ := homeScenarioSection(t)
	order := []string{
		`<span class="index4-kicker">The scenarios behind the figure</span>`,
		`<h3 id="index4-scenario-title">Where the ` + markedFact("interop.scenarios", "399") + ` scenarios are defined.</h3>`,
		`<a href="labs/bgp-interop/">Explore the BGP lab →</a>`,
		`<p class="release-big">`,
	}
	at := 0
	for _, want := range order {
		next := strings.Index(section[at:], want)
		if next < 0 {
			t.Fatalf("the scenario section lacks %s after what precedes it (owner ruling, website/AI.md)", want)
		}
		at += next + len(want)
	}
	for _, second := range []string{"release-eyebrow", "Interoperability scenarios defined"} {
		if strings.Contains(section, second) {
			t.Errorf("the scenario section carries a second title, %s (owner ruling, website/AI.md)", second)
		}
	}
	if got := strings.Count(section, "<section"); got != 1 {
		t.Errorf("the scenario section holds %d section elements, want itself alone", got)
	}
	boxed := map[string]bool{}
	for _, rule := range websiteStyleRules(t) {
		for _, name := range []string{".index4-scenario-panel", ".scenario-card"} {
			if !slices.ContainsFunc(rule.selectors, func(selector string) bool { return strings.HasSuffix(selector, name) }) {
				continue
			}
			for _, declaration := range cssDeclarations(rule.body) {
				if declaration[0] == "border" || declaration[0] == "background" || declaration[0] == "padding" {
					boxed[name] = true
				}
			}
		}
	}
	if !boxed[".index4-scenario-panel"] {
		t.Error("the scenario section draws no box, so the card has no container")
	}
	if boxed[".scenario-card"] {
		t.Error("the card inside the scenario section draws a box of its own: a section in a section (owner ruling, website/AI.md)")
	}
}
