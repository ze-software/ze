// Design: docs/contributing/gh-pages.md -- the homepage test layer cards and their history.
// Related: home_interop_history.go -- quarterDays, the days this history walks too
// Related: home_interop.go -- countSparkline, the graph each card draws
// Related: historyview.go -- the markers the cards carry and their fill
// Related: facts.go -- factsFromTestHealth, the published counts the cards show
//
// The three cards under the scenario card (Go tests, End-to-end tests, Fuzz
// targets) each show the published count over a graph of that count on each
// day since the quarter began. A test count has no target, so a graph shows
// progression only and takes no completion color.
//
// Each value has one home. The count is a value of data/site-facts.json and
// keeps its data-ze-stat marker. What the quarter's history adds (the graph,
// the change since the quarter began) is computed here into the view section
// of data/test-history.json and placed through data-ze-history markers.
//
// The daily count follows the rule the published count follows: the path
// selection and the function count of internal/le/test/health
// (InventoryFileOf, GoTestDeclarations), which collectInventory applies to
// git's index, are applied here to the committed tree of each day.

package site

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/repo/objects"
	testhealth "github.com/ze-software/ze/internal/le/test/health"
)

// testHistoryArtifact publishes the test counts of each day since the quarter
// began, and the view of them the homepage cards show.
const testHistoryArtifact = "data/test-history.json"

// The subjects of the test cards' view, which their markers name.
const (
	testSubjectCard   = "card"
	testSubjectLayers = "layers"
)

// The ids of the three layers, the keys of the history's series and its view.
const (
	testLayerUnit = "unit"
	testLayerE2E  = "e2e"
	testLayerFuzz = "fuzz"
)

// testTreeBlob is the object kind of a file in a tree listing. A submodule is
// a commit, which holds no test file.
const testTreeBlob = "blob"

// testLayer is one card: its id in the history, the site fact holding its
// published count, and its words.
type testLayer struct {
	id, fact           string
	badge, title, text string
	href, link         string
}

// testLayers are the cards, in the order the page shows them.
var testLayers = [...]testLayer{
	{
		id: testLayerUnit, fact: "tests.unit_display", badge: "Package behavior", title: "Go tests",
		text: "Check encoded bytes and parsed values. Verify configuration, state transitions and plugins. " +
			"Mutation checks with gomu examine whether tests catch code changes.",
		href: "quality/unit-fuzz-mutation/", link: "Go tests and mutation checks →",
	},
	{
		id: testLayerE2E, fact: "tests.e2e_display", badge: "Visible behavior", title: "End-to-end tests",
		text: "Start sessions and exchange route updates. Run editor commands, commits and reloads. " +
			"Check output, errors and saved state.",
		href: "quality/functional-ci/", link: "Scenarios and expected results →",
	},
	{
		id: testLayerFuzz, fact: "tests.fuzz_display", badge: "Generated inputs", title: "Fuzz targets",
		text: "Generate inputs for parsers and decoders. Probe packets and configuration text for crashes. " +
			"Replay saved failures as regression cases.",
		href: "quality/unit-fuzz-mutation/#fuzz-targets-are-still-tests", link: "Fuzz inputs and regression cases →",
	},
}

// testHistory is data/test-history.json: the test counts at the last commit of
// each day since the quarter began. Days and every series of Layers run in
// step, one entry per day. Start holds each layer's count on the day before
// the quarter, which the change on a card is measured from.
type testHistory struct {
	Quarter string           `json:"quarter"`
	Start   map[string]int   `json:"start"`
	Days    []string         `json:"days"`
	Layers  map[string][]int `json:"layers"`
	// View holds what the homepage cards show of this history, as the text
	// they print: the one copy the cards' markers are filled from. The
	// collector leaves it nil, and homeTestLayers sets it.
	View *testHistoryView `json:"view,omitempty"`
}

// testHistoryView is the view section of data/test-history.json. Every value
// is a string, the text the page prints.
type testHistoryView struct {
	Card testViewCard `json:"card"`
	// Layers holds one entry per card, keyed by its id.
	Layers map[string]testViewLayer `json:"layers"`
}

// testViewCard dates the graphs.
type testViewCard struct {
	QuarterDay string `json:"quarter-day"`
	// Span says which days the graphs cover and how each is scaled.
	Span string `json:"span"`
}

// testViewLayer is one card's graph, as its two paths, and the signed change
// of its count since the day before the quarter. It carries no color: a test
// count has no target.
type testViewLayer struct {
	Area   string `json:"area"`
	Line   string `json:"line"`
	Change string `json:"change"`
}

// testTreeFiles is what one committed tree holds of the inventory: the blob of
// each Go test file, one entry per file, and the number of .ci scenarios.
type testTreeFiles struct {
	goTests   []string
	scenarios int
}

// homeTestLayers renders the three test layer cards and publishes
// data/test-history.json. The counts are the published snapshot's, and the
// history is derived from the committed tree of each day since the quarter the
// countdown measures from.
func homeTestLayers(paths Paths, snapshot siteFactSnapshot) (string, error) {
	components, err := readReleaseCatalog(paths.Source)
	if err != nil {
		return "", err
	}
	history, err := collectTestHistory(paths.Repository, components.Quarter)
	if err != nil {
		return "", fmt.Errorf("homepage test history: %w", err)
	}
	view := testViewOf(&history)
	history.View = &view
	encoded, err := json.MarshalIndent(&history, "", " ")
	if err != nil {
		return "", fmt.Errorf("encode the test history: %w", err)
	}
	if err := writeNamedArtifact(paths.Output, testHistoryArtifact, string(encoded)+"\n"); err != nil {
		return "", err
	}
	published, err := readHistoryView(paths.Output, testHistoryArtifact)
	if err != nil {
		return "", err
	}
	markup, err := testLayersMarkup(snapshot)
	if err != nil {
		return "", err
	}
	return published.fillHTML(markup)
}

// collectTestHistory derives the quarter's test counts from the committed
// history, at the last commit of each day since quarter began, the days the
// countdown and the scenario card read (quarterDays). Each day's tree is
// listed once, and each distinct Go test blob of the quarter is read once,
// through one git process, whatever the number of days that hold it.
func collectTestHistory(root, quarter string) (testHistory, error) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseHistoryTimeout)
	defer cancel()
	_, days, first, err := quarterDays(ctx, root, quarter)
	if err != nil {
		return testHistory{}, err
	}
	// The day before the quarter comes first: the change is measured from it.
	walked := days[first-1:]
	trees := make([]testTreeFiles, 0, len(walked))
	var blobs []string
	queued := make(map[string]bool)
	for _, day := range walked {
		files, err := readTestTree(ctx, root, day.Tree)
		if err != nil {
			return testHistory{}, err
		}
		for _, id := range files.goTests {
			if queued[id] {
				continue
			}
			queued[id] = true
			blobs = append(blobs, id)
		}
		trees = append(trees, files)
	}
	declared := make(map[string]testhealth.GoTestDeclared, len(blobs))
	err = objects.Stream(ctx, root, blobs, func(id string, blob []byte) error {
		declared[id] = testhealth.GoTestDeclarations(blob)
		return nil
	})
	if err != nil {
		return testHistory{}, err
	}
	history := testHistory{
		Quarter: quarter, Days: make([]string, 0, len(walked)-1),
		Start:  make(map[string]int, len(testLayers)),
		Layers: make(map[string][]int, len(testLayers)),
	}
	for index := range testLayers {
		history.Layers[testLayers[index].id] = make([]int, 0, len(walked)-1)
	}
	for index := range trees {
		unit, fuzz := 0, 0
		for _, id := range trees[index].goTests {
			unit += declared[id].Tests
			fuzz += declared[id].Fuzz
		}
		if index == 0 {
			history.Start[testLayerUnit] = unit
			history.Start[testLayerE2E] = trees[index].scenarios
			history.Start[testLayerFuzz] = fuzz
			continue
		}
		history.Days = append(history.Days, walked[index].Date.String())
		history.Layers[testLayerUnit] = append(history.Layers[testLayerUnit], unit)
		history.Layers[testLayerE2E] = append(history.Layers[testLayerE2E], trees[index].scenarios)
		history.Layers[testLayerFuzz] = append(history.Layers[testLayerFuzz], fuzz)
	}
	return history, nil
}

// readTestTree answers what one committed tree, or commit, holds of the test
// inventory. testhealth.InventoryFileOf selects the files, as it selects them
// from git's index for the published counts.
func readTestTree(ctx context.Context, root, tree string) (testTreeFiles, error) {
	entries, err := objects.List(ctx, root, tree)
	if err != nil {
		return testTreeFiles{}, err
	}
	var files testTreeFiles
	for index := range entries {
		if entries[index].Kind != testTreeBlob {
			continue
		}
		switch testhealth.InventoryFileOf(entries[index].Path) {
		case testhealth.InventoryFileGoTest:
			files.goTests = append(files.goTests, entries[index].ID)
		case testhealth.InventoryFileCIScenario:
			files.scenarios++
		case testhealth.InventoryFileEditorTest, testhealth.InventoryFileNotCounted, testhealth.InventoryFileUnspecified:
			// No card counts an editor test, and the rest is not a test file.
		}
	}
	return files, nil
}

// testViewOf computes what the quarter's history adds to the cards: each
// card's graph and change, and the sentence that dates the graphs. A graph
// runs from its layer's lowest day to its highest, because a count in the
// thousands drawn from zero is a flat line that shows no day's change.
func testViewOf(history *testHistory) testHistoryView {
	view := testHistoryView{Layers: make(map[string]testViewLayer, len(history.Layers))}
	for id, series := range history.Layers {
		layer := testViewLayer{Change: signedCount(0)}
		if len(series) > 0 {
			counts := make([]*int, len(series))
			for index := range series {
				counts[index] = &series[index]
			}
			layer.Area, layer.Line = countSparkline(counts, slices.Min(series))
			layer.Change = signedCount(series[len(series)-1] - history.Start[id])
		}
		view.Layers[id] = layer
	}
	quarter := releaseDay(history.Quarter)
	// The collector always records a day: a quarter with none is refused there.
	// A history built by hand with none dates its graphs from the quarter alone.
	last := quarter
	if len(history.Days) > 0 {
		last = releaseDay(history.Days[len(history.Days)-1])
	}
	view.Card = testViewCard{
		QuarterDay: quarter,
		Span: "Each graph shows its count at the last commit of each day, from " + quarter + " to " + last +
			", drawn from its lowest day to its highest. The figure above each graph counts the tree this site was built from.",
	}
	return view
}

// signedCount writes a change with its sign and grouped thousands.
func signedCount(change int) string {
	if change < 0 {
		return "-" + groupThousands(-change)
	}
	return "+" + groupThousands(change)
}

// testLayersMarkup writes the three cards: the snapshot's count in its
// data-ze-stat marker over the graph, and a history marker for every value of
// the view.
func testLayersMarkup(snapshot siteFactSnapshot) (string, error) {
	card := func(field string) string { return historyValueHTML(testSubjectCard, field) }
	var b textbuf.Buffer
	b.Str("<div class=\"index4-test-grid\" aria-label=\"Other test layers\"").Str(historyFileHTML(testHistoryArtifact)).Str(">\n")
	for index := range testLayers {
		layer := &testLayers[index]
		value, found := snapshot.value(layer.fact)
		if !found {
			return "", fmt.Errorf("the published site facts hold no %s, so the homepage %s card cannot show its count; "+
				"run ./le site facts update, then ./le site build", layer.fact, layer.title)
		}
		subject := testSubjectLayers + "." + layer.id
		b.Str("                    <article><span class=\"index4-badge concept-evidence\">").Str(html.EscapeString(layer.badge)).
			Str("</span><h3>").Str(html.EscapeString(layer.title)).Str("</h3>")
		// The graph comes first, so the count lies over it.
		b.Str("<div class=\"index4-test-trend\">")
		b.Str("<svg class=\"scenario-box-spark\" viewBox=\"0 0 100 30\" preserveAspectRatio=\"none\" aria-hidden=\"true\"><path class=\"scenario-spark-area\"").
			Str(historyAttributeHTML("d", subject, "area")).Str("></path><path class=\"scenario-spark-line\"").
			Str(historyAttributeHTML("d", subject, "line")).Str("></path></svg>")
		b.Str("<p class=\"index4-test-figure\">").Str(markedFact(layer.fact, value)).Str("</p></div>\n")
		b.Str("                        <p class=\"index4-test-change\">").Str(historyValueHTML(subject, "change")).
			Str(" since ").Str(card("quarter-day")).Str("</p>\n")
		b.Str("                        <p>").Str(html.EscapeString(layer.text)).Str("</p><a href=\"").Str(html.EscapeString(layer.href)).
			Str("\">").Str(html.EscapeString(layer.link)).Str("</a></article>\n")
	}
	b.Str("                    <p class=\"index4-test-span\">").Str(card("span")).Str("</p>\n")
	b.Str("                </div>")
	return b.String(), nil
}
