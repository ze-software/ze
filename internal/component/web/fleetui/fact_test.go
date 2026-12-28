package fleetui

import (
	"math"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/core/opererr"
)

// The part a missing fact names in these tests, and the words of its failure.
const (
	testFactPart        = "bgp-peers"
	testFactFailedWords = "The peers cannot be read. The store is closed. Fix: restart the hub"
)

func testFactFailure() error {
	return opererr.New("The peers cannot be read.", "The store is closed.", "restart the hub")
}

// TestFactStates reads a count in each of the five states of a fact.
//
// VALIDATES: only a given fact answers a value, a measured 0 included; the
// zero Fact is not reported; and each state is shown as its own words, with
// the class of its part where a part is missing or failed.
// PREVENTS: a fact nobody reported read, or written, as 0.
func TestFactStates(t *testing.T) {
	cases := []struct {
		name      string
		fact      Fact[int]
		value     int
		given     bool
		words     string
		partClass string
	}{
		{"given", Given(7), 7, true, "7", ""},
		{"given zero", Given(0), 0, true, "0", ""},
		{"none", None[int](), 0, false, "No value", ""},
		{"zero fact", Fact[int]{}, 0, false, "Not reported", ""},
		{
			"not available", notAvailableFact[int](testFactPart), 0, false,
			"Not available on this hub yet.", " fleet-not-available-bgp-peers",
		},
		{
			"failed", failedFact[int](testFactPart, testFactFailure()), 0, false,
			testFactFailedWords, " fleet-failed-bgp-peers",
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			value, given := test.fact.Value()
			assert.Equal(t, test.value, value)
			assert.Equal(t, test.given, given)

			written := false
			shown := test.fact.Shown(func(count int) string {
				written = true

				return countText(count)
			})
			assert.Equal(t, test.given, written, "only a given value is written as a text")
			assert.Equal(t, test.words, shown.Words())
			assert.Equal(t, test.partClass, shown.partClass())

			_, shownGiven := shown.Value()
			assert.Equal(t, test.given, shownGiven)

			drawn := Number(test.fact, func(count int) int { return count })
			number, numberGiven := drawn.Value()
			assert.Equal(t, test.value, number)
			assert.Equal(t, test.given, numberGiven)
			assert.Equal(t, shown, drawn.Shown(countText), "a number is shown as its fact is")
		})
	}
}

// TestFactTellsAnUnansweredPart asks a fact in each of the five states whether
// its part knows that there is no value, whether the part gave no answer, and
// for its state as a fact of another type.
//
// VALIDATES: only None is "no value", and only an absent or a failed part is
// "no answer", which is shown in its own words. The state of a missing fact is
// the same for another type, its part and its error included. A fact that holds
// a value has no state to hand on, so asking for it is a defect of Ze.
// PREVENTS: a figure nobody reported read as a refusal of the device, or as the
// absence of its part.
func TestFactTellsAnUnansweredPart(t *testing.T) {
	failure := testFactFailure()
	cases := []struct {
		name       string
		fact       Fact[int]
		none       bool
		unanswered string
		state      Fact[string]
	}{
		{"none", None[int](), true, "", None[string]()},
		{"zero fact", Fact[int]{}, false, "", Fact[string]{}},
		{
			"not available", notAvailableFact[int](testFactPart), false,
			"Not available on this hub yet.", notAvailableFact[string](testFactPart),
		},
		{
			"failed", failedFact[int](testFactPart, failure), false,
			testFactFailedWords, failedFact[string](testFactPart, failure),
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.none, test.fact.none())
			assert.Equal(t, test.state, stateOf[string](test.fact))

			state := test.fact.unanswered()
			if test.unanswered == "" {
				assert.Nil(t, state)
				return
			}
			if assert.NotNil(t, state) {
				assert.Equal(t, test.unanswered, state.Words())
			}
		})
	}

	for _, count := range []int{7, 0} {
		given := Given(count)
		assert.False(t, given.none(), "%d", count)
		assert.Nil(t, given.unanswered(), "%d", count)
		assert.Panics(t, func() { stateOf[string](given) }, "%d", count)
	}
}

// TestNumberReadsAPercentage makes a length of a measured percentage, which a
// part answers as a float64, in each of the five states.
//
// VALIDATES: a given value is read into the number, and each missing state is
// carried through with its own words and the class of its part.
// PREVENTS: a part that is absent or failed drawn as "Not reported".
func TestNumberReadsAPercentage(t *testing.T) {
	cases := []struct {
		name      string
		fact      Fact[float64]
		number    int
		given     bool
		words     string
		partClass string
	}{
		{"given", Given(71.6), 72, true, "72%", ""},
		{"none", None[float64](), 0, false, wordNoValue, ""},
		{"zero fact", Fact[float64]{}, 0, false, wordNotReported, ""},
		{
			"not available", notAvailableFact[float64](testFactPart), 0, false,
			wordNotAvailable, " fleet-not-available-bgp-peers",
		},
		{
			"failed", failedFact[float64](testFactPart, testFactFailure()), 0, false,
			testFactFailedWords, " fleet-failed-bgp-peers",
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			read := false
			percent := Number(test.fact, func(value float64) int {
				read = true

				return int(math.Round(value))
			})
			assert.Equal(t, test.given, read, "only a given value is read")

			number, given := percent.Value()
			assert.Equal(t, test.number, number)
			assert.Equal(t, test.given, given)

			shown := percent.Shown(percentText)
			assert.Equal(t, test.words, shown.Words())
			assert.Equal(t, test.partClass, shown.partClass())
		})
	}
}

// TestNamedMissingWords reads the words of a missing title that has a name.
//
// VALIDATES: a place of text alone, such as the title of the browser tab and the
// name of a menu, says the name and the state. A part that failed or refused the
// account says its error there, as it does in the tooltip of the dash.
// PREVENTS: a tab title and a menu name that do not say why the value is missing.
func TestNamedMissingWords(t *testing.T) {
	refusal := refusingPart("The peers are refused.")

	cases := []struct {
		name    string
		fact    Fact[int]
		words   string
		tooltip string
	}{
		{"not available", notAvailableFact[int](testFactPart), "version, not available on this hub yet", "Not available on this hub yet."},
		{"failed", failedFact[int](testFactPart, testFactFailure()), "version, " + testFactFailedWords, testFactFailedWords},
		{
			"refused", failedFact[int](testFactPart, refusal),
			"version, The peers are refused. The hub denied the command. Fix: ask an administrator",
			"The peers are refused. The hub denied the command. Fix: ask an administrator",
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			shown := test.fact.Shown(countText).named("version")
			assert.Equal(t, test.words, shown.Words())
			assert.Contains(t, componentMarkup(t, cellText(shown, shownPlace{})), `title="`+test.tooltip+`"`)
		})
	}
}

// TestShownDrawsEachState draws a text and each missing state in the three
// kinds of place.
//
// VALIDATES: a place with room writes the words of a missing text, a place
// without it draws a dash whose tooltip holds them, and the dash of a part
// that is absent or failed says them to a screen reader too. An empty text of
// the page's own is the "No value" dash, or nothing in a bare place.
// PREVENTS: a missing text drawn as an empty element.
func TestShownDrawsEachState(t *testing.T) {
	const (
		noValue     = `<span class="fleet-absent" title="No value">-</span>`
		notReported = `<span class="fleet-absent" title="Not reported">-</span>`
		unavailable = `<span class="fleet-absent fleet-not-available-bgp-peers" title="Not available on this hub yet.">` +
			`<span aria-hidden="true">-</span> <span class="fleet-visually-hidden">Not available on this hub yet.</span></span>`
		failed = `<span class="fleet-absent fleet-failed-bgp-peers" title="` + testFactFailedWords + `">` +
			`<span aria-hidden="true">-</span> <span class="fleet-visually-hidden">` + testFactFailedWords + `</span></span>`
	)

	cases := []struct {
		name  string
		shown Shown
		short string
		bare  string
		long  string
	}{
		{"text", Own("7"), `<span class="fleet-mono">7</span>`, `7`, `<span class="fleet-mono">7</span>`},
		{"empty text", Own(""), noValue, ``, noValue},
		{"none", None[int]().Shown(countText), noValue, noValue, noValue},
		{"zero shown", Shown{}, notReported, notReported, `<span class="fleet-absent">Not reported</span>`},
		{
			"not available", notAvailableFact[int](testFactPart).Shown(countText), unavailable, unavailable,
			`<span class="fleet-absent fleet-not-available-bgp-peers">Not available on this hub yet.</span>`,
		},
		{
			"failed", failedFact[int](testFactPart, testFactFailure()).Shown(countText), failed, failed,
			`<span class="fleet-absent fleet-failed-bgp-peers">` + testFactFailedWords + `</span>`,
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.short, componentMarkup(t, cellText(test.shown, shownPlace{class: "fleet-mono"})), "a short place")
			assert.Equal(t, test.bare, componentMarkup(t, cellText(test.shown, shownPlace{bare: true})), "a bare place")
			assert.Equal(t, test.long, componentMarkup(t, cellText(test.shown, shownPlace{class: "fleet-mono", long: true})), "a long place")
		})
	}
}

// TestViewsDrawAMissingValue hands each shared view a value nobody reported.
//
// VALIDATES: every shared view that takes a Shown or a ShownNumber draws the
// state of a missing one, and none of what belongs to a value: no unit, no
// copy control, no fill, and no link on a legend line. A donut and a stacked
// bar draw the counts that are given and state the total they were handed,
// whether or not a count is missing.
// PREVENTS: a component that drops the state its view carries, and a total
// hidden, or summed short, because one count is not reported.
func TestViewsDrawAMissingValue(t *testing.T) {
	const (
		dash  = `title="Not reported">-</span>`
		words = `<span class="fleet-absent">Not reported</span>`

		legendDash = `<span class="fleet-legend-count"><span class="fleet-absent" ` + dash
		tabDash    = `<span class="fleet-pill"><span class="fleet-absent" ` + dash
	)
	tabs := []TaskTabView{{Label: "Running"}}
	counts := []DonutSegmentView{
		{Word: "Up", Count: OwnNumber(3), Tone: ToneSuccess},
		{Word: "Down", Tone: ToneError},
	}

	cases := []struct {
		name      string
		component templ.Component
		want      []string
		refused   string
	}{
		{"text cell", Cell(TextCell(Shown{})), []string{dash}, ""},
		{"time cell", Cell(TimeCell(Shown{}, "")), []string{dash}, "fleet-cell-time"},
		{"link cell", Cell(LinkCell(Shown{}, "/fleet/estate/")), []string{dash}, ""},
		{"object cell", Cell(ObjectCell(ObjectIconView{Icon: iconDevice}, Shown{}, "/fleet/estate/")), []string{dash}, ""},
		{"row", KeyValueList(KeyValueListView{Rows: []ValueView{{Label: "Serial", Copy: true}}}), []string{words}, "data-fleet-copy"},
		{"figure", Figure(FigureView{Caption: "Used", Unit: "GiB"}), []string{words}, "GiB"},
		{"tag", Tag(TagView{Key: "site"}), []string{`title="site=Not reported"`, dash}, ""},
		{"crumb", breadcrumb([]CrumbView{{Current: true}}), []string{dash}, ""},
		{"object header", objectHeader(ObjectHeaderView{Icon: ObjectIconView{Icon: iconDevice}}), []string{dash}, ""},
		{"usage", UsageMini(UsageBarView{Name: "CPU"}), []string{`aria-label="CPU, not reported"`, dash}, "fleet-usage-fill"},
		{
			"usage of an absent part", UsageMini(UsageBarView{Name: "CPU", Percent: Number(notAvailableFact[int](testFactPart), clampPercent)}),
			[]string{
				`aria-label="CPU, Not available on this hub yet."`,
				`class="fleet-usage-percent fleet-not-available-bgp-peers" title="Not available on this hub yet.">-</span>`,
			}, "fleet-usage-fill",
		},
		{
			"donut", Donut(DonutView{Caption: "Peers", Total: OwnNumber(7), Segments: counts}),
			[]string{
				`aria-label="Peers, total 7"`, `<dd class="fleet-donut-total-figure">7</dd>`,
				"fleet-donut-arc", legendDash,
			}, "total Not reported",
		},
		{
			"donut total", Donut(DonutView{Caption: "Peers", Segments: counts}),
			[]string{
				`aria-label="Peers, total Not reported"`,
				`<dd class="fleet-donut-total-figure"><span class="fleet-absent" ` + dash, "fleet-donut-arc",
			}, "",
		},
		{
			"legend count", legendLine(DonutSegmentView{Word: "Down", Href: "/fleet/estate/", Tone: ToneError}),
			[]string{legendDash}, "fleet-legend-link",
		},
		{
			"stacked bar", StackedBar(StackedBarView{Name: "Peers", Total: OwnNumber(7), Segments: counts}),
			[]string{`aria-label="Peers, total 7"`, "fleet-stacked-part", legendDash}, "total Not reported",
		},
		{
			"stacked bar total", StackedBar(StackedBarView{Name: "Peers", Segments: counts}),
			[]string{`aria-label="Peers, total Not reported"`, "fleet-stacked-part"}, "",
		},
		{
			"tree row", treeRow(TreeRowView{Icon: ObjectIconView{Icon: iconDevice}, Expandable: true}),
			[]string{
				`aria-label="Expand or collapse Not reported"`,
				`<span class="fleet-tree-name"><span class="fleet-absent" ` + dash,
			}, "",
		},
		{"task panel tab", TaskPanel(TaskPanelView{Tabs: tabs}), []string{tabDash}, ""},
		{"task panel preview tab", TaskPanel(TaskPanelView{Tabs: tabs, Preview: true}), []string{tabDash}, ""},
		{
			"hidden tag", Cell(TagsCell([]TagView{{Key: "site", Value: Own("lon")}, {Key: "role", Value: Own("edge")}, {Key: "rack"}})),
			[]string{`title="1 more labels: rack=Not reported"`}, "",
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			markup := componentMarkup(t, test.component)
			for _, want := range test.want {
				assert.Contains(t, markup, want)
			}
			if test.refused != "" {
				assert.NotContains(t, markup, test.refused)
			}
		})
	}
}
