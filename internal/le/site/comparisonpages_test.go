// Design: website/AI.md -- a comparison is an entry page and one page for each section.
package site

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// comparisonSectionPages names the section pages the comparisons gained when
// each single page was split. A later section is added here by name.
var comparisonSectionPages = []string{
	"compare/nos/routing/", "compare/nos/interfaces/", "compare/nos/security/",
	"compare/nos/services/", "compare/nos/management/", "compare/nos/platform/",
	"compare/nos/observability/", "compare/nos/architecture/", "compare/nos/products/",
	"compare/bgp/address-families/", "compare/bgp/core/", "compare/bgp/policy/",
	"compare/bgp/selection/", "compare/bgp/security/", "compare/bgp/monitoring/",
	"compare/bgp/api/", "compare/bgp/operations/", "compare/bgp/management/",
	"compare/bgp/projects/",
	"compare/igp/ospf/", "compare/igp/ospf-extensions/", "compare/igp/isis/",
	"compare/igp/isis-extensions/", "compare/igp/operations/", "compare/igp/projects/",
}

// sourceComparisonPages are the pages that compare the source of one project with
// Ze. They are documents from docs/research, so the manifest declares them.
var sourceComparisonPages = []string{
	"compare/source/bird/", "compare/source/freertr/", "compare/source/frr/", "compare/source/osvbng/", "compare/source/teraplane/", "compare/source/vyos/",
}

// comparisonSectionsFixture is a comparison of two tables on two sections. It
// is not one of today's comparisons that has sections, so a rule written for
// their names fails here.
const comparisonSectionsFixture = `{
 "reviewed":"2026-12-21",
 "products":{"ze":{"name":"Ze","model":"Implements it <itself>.","version":"abc123","reference":"manual"}},
 "sources":{"manual":"https://example.org/guide"},
 "tables":[
 {"id":"areas","title":"Areas","heading":"Feature","products":["ze"],
  "rows":[{"group":"Stub","feature":"Totally stubby","cells":{"ze":{"status":"Yes","source":"manual","reviewed":"2026-12-21"}}},
          {"group":"Stub","feature":"NSSA","cells":{"ze":{"status":"No","source":"manual","reviewed":"2026-12-21"}}}]},
 {"id":"timers","title":"Timers","heading":"Feature","products":["ze"],
  "rows":[{"feature":"Hello","cells":{"ze":{"status":"Yes","source":"manual","reviewed":"2026-12-21"}}}]}]}`

// comparisonFixtureEntries are the entry pages the fixture pages link.
var comparisonFixtureEntries = []sitePage{
	{Dest: "compare/bgp/index.html", Comparison: comparisonBGP, Tab: "BGP daemons"},
	{Dest: "compare/igp/index.html", Comparison: comparisonIGP, Tab: "OSPF & IS-IS"},
}

func comparisonFixtureSources() []comparisonSource {
	return []comparisonSource{
		{
			page: sitePage{Source: "igp.md", Dest: "compare/igp/index.html", Comparison: comparisonIGP, Tab: "OSPF & IS-IS"},
			text: "# IGP\n\nThe lead.\n\n<!-- comparison:review --> The scope.\n\n## FAQ\n",
		},
		{
			page: sitePage{Source: "igp/areas.md", Dest: "compare/igp/areas/index.html", Comparison: comparisonIGP, Tab: "Areas"},
			text: "# OSPF areas\n\n## Areas\n\n<!-- comparison:areas -->\n\n### Notes\n",
		},
		{
			page: sitePage{Source: "igp/timers.md", Dest: "compare/igp/timers/index.html", Comparison: comparisonIGP, Tab: "Timers"},
			text: "# Protocol timers\n\n## Timers\n\n<!-- comparison:timers -->\n\n### Notes\n",
		},
	}
}

func expandComparisonSections(input string, sources []comparisonSource) (comparisonOutput, error) {
	return (siteFactSnapshot{}).expandComparison([]byte(input), sources, comparisonFixtureEntries, time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
}

// VALIDATES: a comparison gains sections from its page rows and sources alone.
// Its rows of links, labels, titles, table and heading lists, and previous and
// next links all follow the declared order.
// PREVENTS: a second list of pages, or a rule that knows a comparison's name.
func TestComparisonSectionsFollowTheirDeclaration(t *testing.T) {
	got, err := expandComparisonSections(comparisonSectionsFixture, comparisonFixtureSources())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.views) != 3 {
		t.Fatalf("assembled %d pages, want 3", len(got.views))
	}
	for dest, wants := range map[string][]string{
		"compare/igp/index.html": {
			"# IGP\n\nThe lead.\n\n<nav",
			"\n" + `<a href="../bgp/">BGP daemons</a>` + "\n" + `<a href="./" aria-current="page">OSPF &amp; IS-IS</a>`,
			`<a href="./" aria-current="page">Overview</a>`,
			`<a href="areas/" data-tables="areas" data-holds="ospf-areas areas notes">Areas</a>`,
			`<a href="timers/" data-tables="timers" data-holds="protocol-timers timers notes_1">Timers</a>`,
			`<div class="comparison-picture" data-comparison-picture></div>`,
			"[Download JSON](../../data/comparisons/igp.json)",
		},
		"compare/igp/areas/index.html": {
			"# OSPF areas\n\n2 entries across 1 products, each with a source or an explanation.\n\n<nav",
			`<a href="../../bgp/">BGP daemons</a>`,
			`<a href="../" aria-current="true">OSPF &amp; IS-IS</a>`,
			`<a href="../">Overview</a>`,
			`<a href="./" data-tables="areas" data-holds="ospf-areas areas notes" aria-current="page">Areas</a>`,
			`<div class="comparison-picture" data-comparison-picture="areas"></div>`,
			"[Download JSON](../../../data/comparisons/igp.json)",
			`<ul class="cmp-models"><li><b>Ze</b> Implements it &lt;itself&gt;.</li></ul></div>`,
			`<a href="../"><small>Previous</small> Overview</a>`,
			`<a href="../timers/"><small>Next</small> Protocol timers</a>`,
		},
		"compare/igp/timers/index.html": {
			`<a href="../areas/"><small>Previous</small> OSPF areas</a>`,
			`<a href="../"><small>Back to</small> Overview</a>`,
		},
	} {
		view := got.views[dest]
		if view == nil {
			t.Errorf("no page at %s", dest)
			continue
		}
		for _, want := range append(wants, comparisonNotice) {
			if !strings.Contains(view.markdown, want) {
				t.Errorf("%s lacks %q in\n%s", dest, want, view.markdown)
			}
		}
	}
	if title := got.views["compare/igp/areas/index.html"].title; title != "OSPF areas, IGP" {
		t.Errorf("section title %q does not name its comparison", title)
	}
}

// VALIDATES: every table of the data is on exactly one page, and the review
// text is on the entry.
// PREVENTS: a table that disappears from the website or is published twice.
func TestComparisonTablesHaveOnePage(t *testing.T) {
	for name, test := range map[string]struct {
		page     int
		old, new string
		want     string
	}{
		"no page":        {2, "<!-- comparison:timers -->", "", "igp/timers.md places no table"},
		"no page listed": {2, "<!-- comparison:timers -->", "<!-- comparison:gone -->", `table "timers" has no page`},
		"two pages":      {2, "<!-- comparison:timers -->", "<!-- comparison:timers -->\n\n<!-- comparison:areas -->", "igp/areas.md and igp/timers.md"},
		"twice on one":   {1, "<!-- comparison:areas -->", "<!-- comparison:areas -->\n\n<!-- comparison:areas -->", "placed 2 times"},
		"unknown":        {1, "### Notes", "<!-- comparison:gone -->", `places table "gone"`},
		"no review":      {0, "<!-- comparison:review -->", "", "place <!-- comparison:review --> once, in igp.md"},
		"moved review":   {1, "### Notes", "<!-- comparison:review -->", "place <!-- comparison:review --> once, in igp.md"},
		"no title":       {1, "# OSPF areas\n\n", "", "open the page with a # title"},
	} {
		sources := comparisonFixtureSources()
		sources[test.page].text = strings.Replace(sources[test.page].text, test.old, test.new, 1)
		_, err := expandComparisonSections(comparisonSectionsFixture, sources)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: refused with %q, want %q", name, err, test.want)
		}
	}
}

// VALIDATES: a table groups all of its rows or none, and the groups change
// neither the CSV nor the tables a reader sees.
// PREVENTS: a picture with rows that belong to no named block.
func TestComparisonGroupsCoverATable(t *testing.T) {
	const group = `"group":"Stub",`
	grouped, err := expandComparisonSections(comparisonSectionsFixture, comparisonFixtureSources())
	if err != nil {
		t.Fatal(err)
	}
	plain, err := expandComparisonSections(strings.ReplaceAll(comparisonSectionsFixture, group, ""), comparisonFixtureSources())
	if err != nil {
		t.Fatal(err)
	}
	if grouped.csv != plain.csv {
		t.Errorf("groups changed the CSV from %s to %s", plain.csv, grouped.csv)
	}
	const dest = "compare/igp/areas/index.html"
	if grouped.views[dest].markdown != plain.views[dest].markdown {
		t.Error("groups changed the published table")
	}
	before, after, _ := strings.CutLast(comparisonSectionsFixture, group)
	for name, input := range map[string]string{
		"first row alone": before + after,
		"later row alone": strings.Replace(comparisonSectionsFixture, group, "", 1),
		"blank group":     strings.Replace(comparisonSectionsFixture, group, `"group":" ",`, 1),
	} {
		if _, err := expandComparisonSections(input, comparisonFixtureSources()); err == nil || !strings.Contains(err.Error(), "group") {
			t.Errorf("%s: got %v, want a refusal that names the group", name, err)
		}
	}
}

var comparisonContest = regexp.MustCompile(`(?i)\b(win|wins|winner|winning|won|lose|loses|loser|losing|lost|beats?|beaten|defeats?)\b`)

// VALIDATES: the picture and the generated text speak of benefits.
// PREVENTS: a comparison that names a winner, which Thomas ruled out.
func TestComparisonsNameNoWinner(t *testing.T) {
	script, err := os.ReadFile(filepath.Join(repositoryRoot(t), "website", "assets", "js", "comparison-picture.js"))
	if err != nil {
		t.Fatal(err)
	}
	if found := comparisonContest.FindString(string(script)); found != "" {
		t.Errorf("the picture's script says %q", found)
	}
	got, err := expandComparisonSections(comparisonSectionsFixture, comparisonFixtureSources())
	if err != nil {
		t.Fatal(err)
	}
	for dest, view := range got.views {
		if found := comparisonContest.FindString(view.markdown); found != "" {
			t.Errorf("%s says %q", dest, found)
		}
	}
}

// publishComparisons renders every declared comparison page of this checkout
// and answers the published directory.
func publishComparisons(t *testing.T) string {
	t.Helper()
	root := repositoryRoot(t)
	paths := Paths{Repository: root, Source: filepath.Join(root, "website"), Output: t.TempDir()}
	renderer, err := newDocsRenderer(paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range comparePages {
		if page.Comparison == "" {
			continue
		}
		if err := renderer.render(page); err != nil {
			t.Fatalf("render %s: %v", page.Source, err)
		}
	}
	return paths.Output
}

func readPublished(t *testing.T, output, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(output, filepath.FromSlash(name))) //nolint:gosec // a page this test rendered
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

var (
	comparisonTabLink  = regexp.MustCompile(`<a href="([^"]+)" data-tables="([^"]*)" data-holds="([^"]*)"`)
	comparisonHeading  = regexp.MustCompile(`<h[1-6][^>]* id="([^"]+)"`)
	comparisonPartsRow = regexp.MustCompile(`(?s)<nav class="cmp-tabs parts".*?</nav>`)
)

// VALIDATES: on the real pages the notice, the links and the text are in the
// HTML itself, each link names a published page and the headings that page
// carries, and the downloads keep their address.
// PREVENTS: a page that needs JavaScript to be read or left, and an address of
// the former single page that arrives nowhere.
func TestPublishedComparisonPages(t *testing.T) {
	output := publishComparisons(t)
	for _, entry := range comparisonEntries(comparePages) {
		family := comparisonFamily(comparePages, entry.Comparison)
		ids := map[string]string{}
		for index, page := range family {
			body := readPublished(t, output, versionPath(page.Dest))
			mirror := readPublished(t, output, versionPath(strings.TrimSuffix(page.Dest, pageIndexFile)+pageMirrorFile))
			hero := strings.Index(body, "</h1>")
			notice := strings.Index(body, `<div class="cmp-notice">`)
			text := strings.Index(body, `<div class="doc-body">`)
			if hero < 0 || notice < hero || text < notice {
				t.Errorf("%s: title at %d, notice at %d, text at %d, want that order", page.Dest, hero, notice, text)
			}
			for _, want := range []string{"AI wrote this comparison.", "Ze is pre-release", repositoryURL + "/issues"} {
				if !strings.Contains(mirror, want) {
					t.Errorf("%s: the Markdown mirror lacks %q", page.Dest, want)
				}
			}
			if strings.Contains(body, "comparison-text") || strings.Contains(body, "comparison-end") {
				t.Errorf("%s publishes a layout mark", page.Dest)
			}
			if sets := strings.Count(body, `<nav class="cmp-tabs sets"`); sets != 1 {
				t.Errorf("%s has %d rows of comparisons, want 1", page.Dest, sets)
			}
			if section := index > 0; section != strings.Contains(body, `<nav class="cmp-turn"`) {
				t.Errorf("%s: a section, and only a section, links the previous and next page", page.Dest)
			}
			for _, heading := range comparisonHeading.FindAllStringSubmatch(body, -1) {
				if other, taken := ids[heading[1]]; taken && strings.Contains(body[text:], heading[0]) {
					t.Errorf("%s and %s both carry the heading id %s", other, page.Dest, heading[1])
				}
				ids[heading[1]] = page.Dest
			}
		}
		links := comparisonTabLink.FindAllStringSubmatch(comparisonPartsRow.FindString(readPublished(t, output, versionPath(entry.Dest))), -1)
		if len(links) != len(family)-1 {
			t.Errorf("%s links %d sections, want %d", entry.Dest, len(links), len(family)-1)
			continue
		}
		for index, link := range links {
			section := family[index+1]
			if want := strings.TrimPrefix(section.destinationDirectory(), entry.destinationDirectory()+"/") + "/"; link[1] != want {
				t.Errorf("%s links %s, want %s", entry.Dest, link[1], want)
			}
			body := readPublished(t, output, versionPath(section.Dest))
			for id := range strings.FieldsSeq(link[3]) {
				if !strings.Contains(body, ` id="`+id+`"`) {
					t.Errorf("%s is said to hold #%s and does not", section.Dest, id)
				}
			}
		}
		if !json.Valid([]byte(readPublished(t, output, comparisonDirectory+entry.Comparison+".json"))) {
			t.Errorf("the %s download is not JSON", entry.Comparison)
		}
		if rows := readPublished(t, output, comparisonDirectory+entry.Comparison+".csv"); !strings.HasPrefix(rows, strings.Join(comparisonCSVHeader, ",")) {
			t.Errorf("the %s CSV does not open with its columns", entry.Comparison)
		}
	}
}

// VALIDATES: the addresses other websites link arrive. An anchor of the former
// single page is on the entry or named by the link of the page that took it.
func TestOldComparisonAnchorsReachTheirPage(t *testing.T) {
	output := publishComparisons(t)
	for _, test := range []struct{ entry, anchor, page string }{
		{"compare/nos/index.html", "status-legend", ""},
		{"compare/nos/index.html", "routing-and-control-plane-matrix", "routing/"},
		{"compare/nos/index.html", "interfaces-l2-l3-and-dataplane-matrix", "interfaces/"},
		{"compare/nos/index.html", "firewall-security-vpn-and-aaa-matrix", "security/"},
		{"compare/nos/index.html", "product-model-snapshot", "products/"},
		{"compare/bgp/index.html", "where-ze-is-behind-today", ""},
		{"compare/bgp/index.html", "address-families", "address-families/"},
		{"compare/bgp/index.html", "core-protocol", "core/"},
		{"compare/bgp/index.html", "policy-route-manipulation", "policy/"},
		{"compare/bgp/index.html", "best-path-selection", "selection/"},
		{"compare/bgp/index.html", "security", "security/"},
		{"compare/bgp/index.html", "monitoring-observability", "monitoring/"},
		{"compare/bgp/index.html", "api-programmability", "api/"},
		{"compare/bgp/index.html", "operations", "operations/"},
		{"compare/bgp/index.html", "management-and-configuration", "management/"},
		{"compare/bgp/index.html", "overview", "projects/"},
	} {
		body := readPublished(t, output, versionPath(test.entry))
		onEntry := strings.Contains(body, ` id="`+test.anchor+`"`)
		if onEntry != (test.page == "") {
			t.Errorf("%s: #%s on the entry is %t", test.entry, test.anchor, onEntry)
		}
		holder := ""
		for _, link := range comparisonTabLink.FindAllStringSubmatch(body, -1) {
			if holder == "" && slices.Contains(strings.Fields(link[3]), test.anchor) {
				holder = link[1]
			}
		}
		if holder != test.page {
			t.Errorf("%s: #%s leads to %q, want %q", test.entry, test.anchor, holder, test.page)
		}
	}
}

// VALIDATES: every product of the network OS comparison says how it works, and
// every VyOS feature names the software behind it.
// PREVENTS: a Yes for a product that configures another program read as a
// protocol it implements.
func TestEveryComparedNetworkOSSaysHowItWorks(t *testing.T) {
	var data comparisonData
	if err := readSourceJSON(filepath.Join(repositoryRoot(t), "website"), "comparisons/nos.json", &data); err != nil {
		t.Fatal(err)
	}
	for _, table := range data.Tables {
		for _, row := range table.Rows {
			for _, key := range []string{"vyos", "osvbng", "teraplane"} {
				cell := row.Cells[key]
				if cell.With == "" && (cell.Status == "Yes" || cell.Status == "Partial") {
					t.Errorf("table %s, %q: say which software %s uses, in \"with\"", table.ID, row.Feature, key)
				}
			}
		}
	}
	for key, product := range data.Products {
		if product.Model == "" {
			t.Errorf("%s has no model, so its Yes does not say whose code does the work", key)
		}
	}
}

// VALIDATES: a cell names the software behind it, and tells a product's own
// code from the code of another program.
// PREVENTS: a product credited with the work of a program it configures.
func TestComparisonCellNamesTheSoftware(t *testing.T) {
	for with, want := range map[string]string{
		"":      "",
		"VyOS":  ` <span class="comparison-with">own code</span>`,
		"A <B>": ` <span class="comparison-with">uses A &lt;B&gt;</span>`,
	} {
		if got := (comparisonCell{With: with}).software("VyOS"); got != want {
			t.Errorf("%q answers %q, want %q", with, got, want)
		}
	}
}

// VALIDATES: the network OS comparison answers No for DDoS protection when a
// product cannot stop the traffic itself (Thomas, 2026-12-28).
// PREVENTS: FlowSpec exchange, firewall rules or an SSH login guard counted as
// DDoS protection.
func TestDDoSProtectionMeansStoppingTheTraffic(t *testing.T) {
	var data comparisonData
	if err := readSourceJSON(filepath.Join(repositoryRoot(t), "website"), "comparisons/nos.json", &data); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, table := range data.Tables {
		for _, row := range table.Rows {
			if row.Feature != "DDoS detection and mitigation" {
				continue
			}
			found = true
			if !strings.Contains(row.Notes, "only when the router itself can stop the traffic") {
				t.Errorf("the note must say what counts as a response, got %q", row.Notes)
			}
			if got := row.Cells["vyos"].Status; got != "No" {
				t.Errorf("VyOS exchanges FlowSpec rules and does not apply them, so its answer is No, got %q", got)
			}
		}
	}
	if !found {
		t.Fatal("the comparison holds no DDoS row, so this test checked nothing")
	}
}
