// Design: docs/contributing/gh-pages.md -- the homepage scenario card's history.
// Related: home_release_test.go -- the fixture git helpers this reuses
package site

import (
	"encoding/json"
	"html"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
	sitefacts "github.com/ze-software/ze/internal/le/site/facts"
)

// interopFixtureDay commits one day of a fixture's test tree: a path with
// content is written, a path with none is removed.
func interopFixtureDay(t *testing.T, root, date string, changes map[string]string) {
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
	releaseFixtureGit(t, root, date, "add", "-A", "test")
	releaseFixtureGit(t, root, date, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "Scenarios on "+date)
}

// interopHistoryFixture is a scenario history around a quarter that begins on
// 1 October 2026.
//
//   - 30 September, the start: a BGP case and a RADIUS login case.
//   - 1 October: ospf-ipsec-frr, an OSPFv3 case named before the ospfv3
//     prefix, and a case of the RADIUS subscriber suite.
//   - 2 October: a case of interop-gone, a suite the area map does not know
//     and HEAD no longer holds, and a case of interop-future, a suite the map
//     does not know either but HEAD still holds.
//   - 3 October (HEAD): the BGP case and the interop-gone suite are deleted,
//     and an IS-IS case is added.
func interopHistoryFixture(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	releaseFixtureGit(t, root, "", "init", "-q", "--initial-branch=main")
	interopFixtureDay(t, root, "2026-09-30", map[string]string{
		"test/interop/Dockerfile.bird":                "FROM bird\n",
		"test/interop/scenarios/bgp-routes/ze.conf":   "bgp\n",
		"test/interop/scenarios/bgp-routes/frr.conf":  "bgp\n",
		"test/interop-radius/scenarios/login/ze.conf": "login\n",
	})
	interopFixtureDay(t, root, "2026-10-01", map[string]string{
		"test/interop/scenarios/ospf-ipsec-frr/ze.conf":               "ospf\n",
		"test/interop-radius-subscriber/scenarios/accounting/ze.conf": "accounting\n",
	})
	interopFixtureDay(t, root, "2026-10-02", map[string]string{
		"test/interop-gone/scenarios/old-case/ze.conf":   "old\n",
		"test/interop-future/scenarios/new-case/ze.conf": "new\n",
	})
	interopFixtureDay(t, root, "2026-10-03", map[string]string{
		"test/interop/scenarios/bgp-routes/ze.conf":    "",
		"test/interop/scenarios/bgp-routes/frr.conf":   "",
		"test/interop-gone/scenarios/old-case/ze.conf": "",
		"test/interop/scenarios/isis-frr/ze.conf":      "isis\n",
	})
	return root
}

// interopRecorded states committed facts: the total and a partition holding
// every area key, the named ones at their count and the rest at zero, as
// factsFromInteropInventory reads them.
func interopRecorded(total int, named map[string]int) *factsInterop {
	protocols := make(map[string]int)
	for _, key := range sitefacts.InteropProtocolKeys() {
		protocols[key] = named[key]
	}
	return &factsInterop{Scenarios: total, Protocols: protocols}
}

// interopHeadFacts are the facts of the fixture's HEAD, 3 October.
func interopHeadFacts() *factsInterop {
	return interopRecorded(5, map[string]int{"radius": 2, "ospfv3": 1, "isis": 1, "other": 1})
}

// collectInteropFixture derives the fixture's history against recorded.
func collectInteropFixture(t *testing.T, root string, recorded *factsInterop) interopHistory {
	t.Helper()
	history, err := collectInteropHistory(root, "2026-10-01", recorded)
	if err != nil {
		t.Fatal(err)
	}
	return history
}

// interopAreaOn answers an area's count on the day at index, and whether the
// day states one.
func interopAreaOn(t *testing.T, history *interopHistory, area string, index int) (int, bool) {
	t.Helper()
	series, stated := history.Areas[area]
	if !stated {
		t.Fatalf("the history holds no series for the area %s", area)
	}
	if len(series) != len(history.Days) {
		t.Fatalf("the %s series holds %d days, the history %d", area, len(series), len(history.Days))
	}
	if series[index] == nil {
		return 0, false
	}
	return *series[index], true
}

// VALIDATES: a day before HEAD is classified by today's area map: on
// 1 October ospf-ipsec-frr counts for OSPFv3 and the subscriber RADIUS case for
// RADIUS, beside the login case, and every area key has a series.
// PREVENTS: the history and the committed facts partitioning one tree two ways.
func TestInteropHistoryClassifiesOldDaysIntoTodaysAreas(t *testing.T) {
	history := collectInteropFixture(t, interopHistoryFixture(t), interopHeadFacts())
	if !slices.Equal(history.Days, []string{"2026-10-01", "2026-10-02", "2026-10-03"}) {
		t.Fatalf("days = %v, want 1 to 3 October", history.Days)
	}
	if got := slices.Sorted(maps.Keys(history.Areas)); !slices.Equal(got, sitefacts.InteropProtocolKeys()) {
		t.Errorf("area series = %v, want one per key %v", got, sitefacts.InteropProtocolKeys())
	}
	for area, want := range map[string]int{"bgp": 1, "ospfv3": 1, "ospfv2": 0, "radius": 2, "other": 0} {
		got, stated := interopAreaOn(t, &history, area, 0)
		if !stated || got != want {
			t.Errorf("%s on 1 October = %d (stated %t), want %d", area, got, stated, want)
		}
	}
	sum := 0
	for area := range history.Areas {
		count, _ := interopAreaOn(t, &history, area, 0)
		sum += count
	}
	if sum != 4 || history.Totals[0] != 4 {
		t.Errorf("1 October partitions %d of %d scenarios, want 4 of 4", sum, history.Totals[0])
	}
	if history.Start != 2 {
		t.Errorf("start = %d, want the 2 scenarios of 30 September", history.Start)
	}
}

// VALIDATES: the series ends at the last day whose total and partition equal
// the committed facts, when two days do, and the days after it are left out.
// PREVENTS: the card graphing days past the figure its headline states, or
// stopping at the first of several days the facts describe.
func TestInteropHistoryEndsWhereTheFactsMatch(t *testing.T) {
	root := interopHistoryFixture(t)
	// 4 October edits a case without changing the scenarios, so 3 and 4
	// October both hold what the facts state.
	interopFixtureDay(t, root, "2026-10-04", map[string]string{"test/interop/scenarios/isis-frr/frr.conf": "isis\n"})
	head := collectInteropFixture(t, root, interopHeadFacts())
	if head.Through == nil || *head.Through != "2026-10-04" || head.Unmatched != "" {
		t.Errorf("through = %v (%q), want 4 October, the last of the two days the facts describe", head.Through, head.Unmatched)
	}
	if len(head.Days) != 4 {
		t.Errorf("days = %v, want 1 to 4 October", head.Days)
	}
	first := collectInteropFixture(t, root, interopRecorded(4, map[string]int{"bgp": 1, "radius": 2, "ospfv3": 1}))
	if first.Through == nil || *first.Through != "2026-10-01" {
		t.Fatalf("through = %v, want 1 October, the day the facts describe", first.Through)
	}
	if !slices.Equal(first.Days, []string{"2026-10-01"}) || !slices.Equal(first.Totals, []int{4}) {
		t.Errorf("series = %v at %v, want 1 October alone at 4", first.Days, first.Totals)
	}
	want := []string{"test/interop-radius-subscriber/scenarios/accounting", "test/interop/scenarios/ospf-ipsec-frr"}
	if !slices.Equal(first.Added, want) {
		t.Errorf("added through 1 October = %v, want %v", first.Added, want)
	}
}

// VALIDATES: facts that describe no committed day end the series visibly,
// with no end day and the reason the renderer shows, instead of a refusal.
// PREVENTS: one stale facts file stopping the whole site build.
func TestInteropHistoryWithNoMatchingDayStatesWhy(t *testing.T) {
	history, err := collectInteropHistory(interopHistoryFixture(t), "2026-10-01", interopRecorded(99, map[string]int{"bgp": 99}))
	if err != nil {
		t.Fatalf("facts matching no day were refused: %v", err)
	}
	if history.Through != nil {
		t.Errorf("through = %q, want no end day", *history.Through)
	}
	if history.Unmatched != interopHistoryUnmatched || !strings.Contains(history.Unmatched, "./le site facts update") {
		t.Errorf("reason = %q, want %q", history.Unmatched, interopHistoryUnmatched)
	}
	if len(history.Days) != 3 {
		t.Errorf("days = %v, want all three days of the quarter", history.Days)
	}
	encoded, err := encodeInteropHistory(&history)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(encoded, `"through": null`) {
		t.Errorf("the encoded history does not state a null end day: %s", encoded)
	}
}

// VALIDATES: a day holding a suite the area map does not know and HEAD no
// longer holds states no area count, null rather than zero, and a gap naming
// the suite; its total still counts every scenario. A suite the map does not
// know that HEAD still holds counts as other, as the facts count it.
// PREVENTS: a sparkline dipping to zero on a day whose areas are unknown.
func TestInteropHistoryUnknownHistoricalSuiteIsAGap(t *testing.T) {
	history := collectInteropFixture(t, interopHistoryFixture(t), interopHeadFacts())
	for area := range history.Areas {
		if count, stated := interopAreaOn(t, &history, area, 1); stated {
			t.Errorf("%s on 2 October = %d, want no count", area, count)
		}
	}
	if len(history.Gaps) != 1 || history.Gaps[0].Date != "2026-10-02" {
		t.Fatalf("gaps = %+v, want 2 October alone", history.Gaps)
	}
	reason := history.Gaps[0].Reason
	if !strings.Contains(reason, "interop-gone") || strings.Contains(reason, "interop-future") {
		t.Errorf("gap reason = %q, want interop-gone named and interop-future not", reason)
	}
	if history.Totals[1] != 6 {
		t.Errorf("2 October total = %d, want 6", history.Totals[1])
	}
	if other, stated := interopAreaOn(t, &history, "other", 2); !stated || other != 1 {
		t.Errorf("other on 3 October = %d (stated %t), want the interop-future case", other, stated)
	}
	encoded, err := encodeInteropHistory(&history)
	if err != nil {
		t.Fatal(err)
	}
	var published struct {
		Areas map[string][]*int `json:"areas"`
	}
	if err := json.Unmarshal([]byte(encoded), &published); err != nil {
		t.Fatal(err)
	}
	if series := published.Areas["bgp"]; len(series) != 3 || series[1] != nil {
		t.Errorf("published bgp series = %v, want null on 2 October", series)
	}
}

// VALIDATES: the scenarios added since the quarter began are those present on
// the last day and absent on the start day, and the removed ones the reverse;
// a case added and deleted inside the quarter is in neither.
// PREVENTS: reporting the net change, which a deletion during the quarter
// shrinks below what was written.
func TestInteropHistoryAddedIsTheSetDifference(t *testing.T) {
	history := collectInteropFixture(t, interopHistoryFixture(t), interopHeadFacts())
	added := []string{
		"test/interop-future/scenarios/new-case",
		"test/interop-radius-subscriber/scenarios/accounting",
		"test/interop/scenarios/isis-frr",
		"test/interop/scenarios/ospf-ipsec-frr",
	}
	if !slices.Equal(history.Added, added) {
		t.Errorf("added = %v, want %v", history.Added, added)
	}
	if !slices.Equal(history.Removed, []string{"test/interop/scenarios/bgp-routes"}) {
		t.Errorf("removed = %v, want the BGP case", history.Removed)
	}
	if net := history.Totals[len(history.Totals)-1] - history.Start; net == len(history.Added) {
		t.Errorf("the fixture's net change %d equals the added count, so it cannot tell them apart", net)
	}
}

// VALIDATES: the history refuses a quarter it cannot measure: one with no day
// before it, one after the last day, and one not written YYYY-MM-DD.
func TestInteropHistoryRefusesAQuarterItCannotMeasure(t *testing.T) {
	root := interopHistoryFixture(t)
	recorded := interopHeadFacts()
	if _, err := collectInteropHistory(root, "2026-09-30", recorded); err == nil || !strings.Contains(err.Error(), "no day before") {
		t.Errorf("a quarter starting on the first day of the history was accepted (%v)", err)
	}
	if _, err := collectInteropHistory(root, "2026-12-01", recorded); err == nil || !strings.Contains(err.Error(), "no day since") {
		t.Errorf("a quarter after the last day of the history was accepted (%v)", err)
	}
	if _, err := collectInteropHistory(root, "October", recorded); err == nil {
		t.Error("a quarter not written YYYY-MM-DD was accepted")
	}
}

// checkoutInteropAreas reads this checkout's website/data/interop-areas.json.
func checkoutInteropAreas(t *testing.T) interopAreas {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	areas, err := readInteropAreas(filepath.Join(root, "website"))
	if err != nil {
		t.Fatal(err)
	}
	return areas
}

// VALIDATES: the committed areas file has one entry for every key of the
// committed partition, and nothing else.
func TestInteropAreasFileCoversEveryKey(t *testing.T) {
	areas := checkoutInteropAreas(t)
	ids := make([]string, 0, len(areas.Areas))
	for index := range areas.Areas {
		ids = append(ids, areas.Areas[index].ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, sitefacts.InteropProtocolKeys()) {
		t.Errorf("areas = %v, want %v", ids, sitefacts.InteropProtocolKeys())
	}
}

// VALIDATES: each area of the areas file has one row of the homepage scenario
// card, and that one row holds the area's label, its own count marked as
// interop.protocols.<id>, and its "What the cases cover" sentence, word for
// word. Method: the fixture gives the area at index i of the file 100-i
// scenarios, and the area of unreviewed cases 4, so a count beside the wrong
// label is told apart.
// PREVENTS: the card dropping an area's words, or pairing a label with
// another area's count or sentence, when its layout changes.
func TestInteropAreasKeepTheHomepageWording(t *testing.T) {
	card := interopCardFixture(t, "4")
	rows := strings.Split(card, `<li class="scenario-area `)[1:]
	areas := checkoutInteropAreas(t)
	if len(rows) != len(areas.Areas) {
		t.Fatalf("the scenario card holds %d area rows, want one for each of the %d areas", len(rows), len(areas.Areas))
	}
	for index := range areas.Areas {
		area := &areas.Areas[index]
		count := strconv.Itoa(100 - index)
		if area.ID == sitefacts.InteropProtocolOther {
			count = "4"
		}
		name := `<span class="scenario-box-name">` + html.EscapeString(area.Label) + `</span>`
		var held []string
		for _, row := range rows {
			item, _, _ := strings.Cut(row, "</li>")
			if strings.Contains(item, name) {
				held = append(held, item)
			}
		}
		if len(held) != 1 {
			t.Errorf("%d rows of the scenario card are named %s, want one", len(held), area.Label)
			continue
		}
		for _, want := range []string{
			`<span class="scenario-box-count">` + markedFact("interop.protocols."+area.ID, count) + `</span>`,
			`<p class="scenario-covers">` + html.EscapeString(area.Covers) + `</p>`,
		} {
			if !strings.Contains(held[0], want) {
				t.Errorf("the row of %s lacks %s: %s", area.Label, want, held[0])
			}
		}
	}
}

// writeInteropAreas writes areas as a website source's areas file and answers
// the source directory.
func writeInteropAreas(t *testing.T, areas *interopAreas) string {
	t.Helper()
	encoded, err := json.Marshal(areas)
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	writeFixtureFile(t, filepath.Join(source, "data", interopAreasFile), string(encoded))
	return source
}

// VALIDATES: the areas reader refuses a partition key with no entry, an entry
// naming a key the partition does not have, and an area of an unknown family,
// each by name with the file to fix.
func TestInteropAreasRefusesAnIncompleteOrUnknownEntry(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*interopAreas)
		want   string
	}{
		{"missing-key", func(areas *interopAreas) {
			areas.Areas = slices.DeleteFunc(areas.Areas, func(area interopArea) bool { return area.ID == "ospfv3" })
		}, `"ospfv3"`},
		{"unknown-key", func(areas *interopAreas) {
			areas.Areas = append(areas.Areas, interopArea{ID: "unreviewed", Label: "Unreviewed", Family: "routing", Covers: "Cases."})
		}, `"unreviewed"`},
		{"unknown-family", func(areas *interopAreas) {
			for index := range areas.Areas {
				if areas.Areas[index].ID == "bgp" {
					areas.Areas[index].Family = "transport"
				}
			}
		}, `"transport"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			areas := checkoutInteropAreas(t)
			test.mutate(&areas)
			_, err := readInteropAreas(writeInteropAreas(t, &areas))
			if err == nil {
				t.Fatal("accepted the areas file")
			}
			if !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), interopAreasFile) {
				t.Errorf("refusal = %v, want %s and the file named", err, test.want)
			}
		})
	}
}
