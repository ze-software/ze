// VALIDATES: the page of the year is computed from its records and from Git.
// PREVENTS: a wrong record, a dead link or a stale month reaching the page.
package site

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/repo/objects"
)

// yearFixture is three months over the end of a year, with one of everything.
const yearFixture = `{
 "sources": "a test", "start": "2025-12-19",
 "months": [
  {"month": "2025-12", "title": "It starts.", "events": [
   {"text": "first", "places": ["edge"], "level": "started", "proof": "Our own."}]},
  {"month": "2026-01", "title": "It works.", "events": [
   {"text": "second", "places": ["edge", "check"], "level": "works", "proof": "FRR, {2026-01-28}.", "test": "interop/scenarios/one"}]},
  {"month": "2026-02", "title": "It is real.", "events": [
   {"text": "third", "places": [], "level": "started", "proof": "Our own."},
   {"text": "fourth", "places": ["new"], "level": "real", "proof": "Since {2025-12-30}, on {2026-02}.", "post": "a-post"}]}],
 "map": {
  "zones": [{"title": "Net", "from": "2025-12", "wide": {"box": [0, 0, 9, 9], "name": [1, 1], "anchor": "end"}, "tall": {"box": [0, 0, 9, 9], "name": [1, 1], "anchor": "end"}}],
  "wires": [{"kind": "bgp", "ends": ["edge", "old"], "from": "2025-12", "wide": [[5, 6]]}],
  "labels": [{"id": "check", "text": "Check", "wide": [300, 100], "tall": [30, 10], "from": "2026-01", "works": "2026-01"},
   {"text": "Later", "wide": [1, 2], "tall": [3, 4], "from": "2026-01", "not-yet": true}],
  "nodes": [{"id": "edge", "kind": "ze", "label": "Edge", "wide": [100, 200], "tall": [10, 20], "from": "2025-12", "works": "2026-01"},
   {"id": "old", "kind": "home", "label": "Old", "wide": [7, 8], "tall": [9, 9], "from": "2025-12", "to": "2026-01"},
   {"id": "new", "kind": "ze", "label": "New", "wide": [7, 8], "tall": [9, 9], "from": "2026-02", "replaces": "old", "works": "2026-02"}]},
 "kinds": [{"kind": "BGP", "steps": [{"from": "2025-12", "programs": "FRR", "proof": "a"}, {"from": "2026-02", "programs": "BIRD", "proof": "b", "test": "interop/scenarios/one"}]}],
 "checks": [{"mistake": "m", "tool": "Fuzzing", "date": "2026-01-10", "week": true, "how": "h"}],
 "pictures": [{"date": "2026-01-05", "text": "p", "pages": 1200}, {"date": "2026-02-05", "text": "q", "pages": 5}]
}`

// readYearFixture reads and checks the fixture, after it replaced old by changed.
func readYearFixture(t *testing.T, old, changed string) (*yearRecords, error) {
	t.Helper()
	if strings.Count(yearFixture, old) == 0 {
		t.Fatalf("the fixture does not hold %q", old)
	}
	root := t.TempDir()
	paths := Paths{Repository: root, Source: filepath.Join(root, "website")}
	writeFixtureFile(t, filepath.Join(root, "test", "interop", "scenarios", "one", "ze.conf"), "bgp\n")
	writeFixtureFile(t, filepath.Join(paths.Source, blogSourceDirectory, "a-post.md"), "# A post\n")
	writeFixtureFile(t, filepath.Join(paths.Source, previewSource, yearRecordsFile), strings.Replace(yearFixture, old, changed, 1))
	records := &yearRecords{}
	if err := readYearJSON(paths.Source, yearRecordsFile, records); err != nil {
		return nil, err
	}
	err := records.check(paths)
	return records, err
}

func goodYearFixture(t *testing.T) *yearRecords {
	t.Helper()
	records, err := readYearFixture(t, "{", "{")
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func TestYearRefusesAWrongRecord(t *testing.T) {
	for name, test := range map[string]struct{ old, changed, want string }{
		"unknown field":            {`"sources"`, `"source"`, `unknown field`},
		"data after the object":    {`"pages": 5}]` + "\n}", `"pages": 5}]` + "\n} {}", `after its JSON object`},
		"month that is no month":   {`"month": "2026-01"`, `"month": "2026-13"`, `2026-13`},
		"month left out":           {`"month": "2026-01"`, `"month": "2026-03"`, `2026-03 does not follow`},
		"start in another month":   {`"start": "2025-12-19"`, `"start": "2026-01-19"`, `start`},
		"unknown level":            {`"level": "real"`, `"level": "perfect"`, `"fourth" of 2026-02: the level "perfect"`},
		"result with no date":      {`FRR, {2026-01-28}.`, `FRR.`, `no date in the month`},
		"result of another month":  {`FRR, {2026-01-28}.`, `FRR, {2025-12-28}.`, `no date in the month`},
		"result after the month":   {`FRR, {2026-01-28}.`, `FRR, {2026-01-28}, {2026-02-01}.`, `after the month`},
		"date that is no day":      {`{2026-01-28}`, `{2026-01-32}`, `{2026-01-32}`},
		"place not on the map":     {`"places": ["new"]`, `"places": ["moon"]`, `no element "moon"`},
		"place not there yet":      {`"places": ["edge"]`, `"places": ["check"]`, `does not show "check"`},
		"place gone":               {`"places": ["new"]`, `"places": ["old"]`, `does not show "old"`},
		"map behind an event":      {`"from": "2025-12", "works": "2026-01"`, `"from": "2025-12", "works": "2026-02"`, `"edge" does not yet`},
		"test that is gone":        {`"test": "interop/scenarios/one"`, `"test": "interop/scenarios/two"`, `scenarios/two`},
		"article that is gone":     {`a-post`, `b-post`, `b-post`},
		"element that goes back":   {`"from": "2026-02", "replaces": "old", "works": "2026-02"`, `"from": "2026-02", "replaces": "old", "works": "2026-01"`, `works before it starts`},
		"element that ends first":  {`"to": "2026-01"`, `"to": "2025-11"`, `ends before it starts`},
		"gap before a replacement": {`"to": "2026-01"`, `"to": "2025-12"`, `month after "old" ends`},
		"two elements of one name": {`"id": "old"`, `"id": "edge"`, `are named "edge"`},
		"unknown kind of node":     {`"kind": "home"`, `"kind": "house"`, `"house"`},
		"unknown kind of wire":     {`"kind": "bgp"`, `"kind": "rope"`, `"rope"`},
		"wire to nowhere":          {`"ends": ["edge", "old"]`, `"ends": ["edge", "moon"]`, `no element "moon"`},
		"wire before its end":      {`"ends": ["edge", "old"]`, `"ends": ["edge", "check"]`, `starts before "check"`},
		"point with one number":    {`"wide": [[5, 6]]`, `"wide": [[5]]`, `not x and y`},
		"steps out of order":       {`{"from": "2026-02", "programs"`, `{"from": "2025-12", "programs"`, `after the step before it`},
		"check outside the year":   {`"date": "2026-01-10"`, `"date": "2026-03-10"`, `"Fuzzing" has a date outside`},
		"month without a picture":  {`, {"date": "2026-02-05", "text": "q", "pages": 5}`, ``, `none for 2026-02`},
		"two pictures of a month":  {`"date": "2026-02-05"`, `"date": "2026-01-25"`, `need one for 2026-02`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := readYearFixture(t, test.old, test.changed)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("the refusal does not say %q: %v", test.want, err)
			}
		})
	}
}

// VALIDATES: a result from before its month is accepted when the record says so.
func TestYearAcceptsAnOlderResultThatSaysSo(t *testing.T) {
	if _, err := readYearFixture(t, `"proof": "FRR, {2026-01-28}."`, `"proof": "FRR, {2025-12-28}.", "older": true`); err != nil {
		t.Error(err)
	}
}

// VALIDATES: the bar has the months of the records and the years they are in.
// PREVENTS: a year written in the code, which would be wrong in the next one.
func TestYearBarFollowsTheRecords(t *testing.T) {
	records := goodYearFixture(t)
	years := records.years()
	for _, want := range []string{`grid-column:1 / span 1" aria-hidden="true"><u>20</u>25<`, `grid-column:2 / span 2" aria-hidden="true"><u>20</u>26<`} {
		if !strings.Contains(years, want) {
			t.Errorf("the years %s lack %s", years, want)
		}
	}
	stops := records.stops()
	if got := strings.Count(stops, `type="radio"`); got != 3 {
		t.Errorf("%d months to choose from", got)
	}
	if !strings.Contains(stops, `value="2" checked aria-label="February 2026"`) {
		t.Errorf("the last month is not the one chosen: %s", stops)
	}
	if !strings.Contains(stops, `<small>19 Dec</small>`) {
		t.Errorf("the first month does not say the day of the start: %s", stops)
	}
}

// VALIDATES: the map opens as the last month left it, and says when each element changes.
func TestYearMapStates(t *testing.T) {
	records := goodYearFixture(t)
	wide, tall := records.draw(yearWide), records.draw(yearTall)
	for _, want := range []string{
		`<g class="t" data-a="0" data-z="2" data-w="1"><g class="node ze" transform="translate(100 200) scale(1.00)">`,
		`<g class="t gone" data-a="0" data-z="1"><g class="node home"`,
		`<g class="t unseen" data-a="2" data-z="2" data-w="2"><g class="node ze"`,
		`<g class="t chip started" data-a="1" data-z="2" data-w="3"`,
		`<path class="wire bgp" d="M100 200L5 6L7 8"/>`,
		// The number of an event stands beside a node, and above a label.
		`<g class="badge w" data-m="1" transform="translate(80 183) scale(1.00)"><circle class="ring"`,
		`<g class="badge w" data-m="1" transform="translate(300 79) scale(1.00)"><circle r="11"/>`,
		`<g class="badge r" data-m="2"`,
	} {
		if !strings.Contains(wide, want) {
			t.Errorf("the wide map lacks %s", want)
		}
	}
	if !strings.Contains(tall, `<path class="wire bgp" d="M10 20L9 9"/>`) {
		t.Error("the tall map does not use its own points")
	}
}

func TestYearWords(t *testing.T) {
	records := goodYearFixture(t)
	rows := records.rows("../", []int{0, 3, 1200})
	for _, want := range []string{
		`<h3><a href="#2026-01">January 2026</a></h3>`,
		`<a href="` + codeHostTree + `test/interop/scenarios/one">FRR, 28 January.</a>`,
		`<a href="../blog/a-post/">Since 30 December 2025, on February.</a>`,
		`<time datetime="2026-01-10">week of 10 January</time>`,
		`3 scenarios at the end of the month`,
		`1,200 scenarios so far`,
		`<img src="2026-01.webp"`,
		`1,200 pages`,
	} {
		if !strings.Contains(rows, want) {
			t.Errorf("the words lack %s", want)
		}
	}
	if !strings.Contains(records.kinds("../"), `<span class="step" data-a="0" data-z="1">FRR: a</span><span class="step" data-a="2" data-z="2">`) {
		t.Errorf("a step does not last until the next: %s", records.kinds("../"))
	}
}

// VALIDATES: the programs with the most scenarios have a line, and the rest are named.
func TestYearProgramLines(t *testing.T) {
	interop := yearInterop{Months: []yearInteropMonth{{Programs: map[string]int{"a": 1, "b": 9, "c": 3, "d": 3, "e": 4, "f": 5, "g": 1}}}}
	lines, others := interop.lines()
	at := -1
	for _, name := range []string{"b", "f", "e", "c", "d"} {
		next := strings.Index(lines, `data-program="`+name+`"`)
		if next <= at {
			t.Fatalf("the line of %s is missing or out of order: %s", name, lines)
		}
		at = next
	}
	if others != "Also a, g." {
		t.Errorf("the others are %q", others)
	}
}

// VALIDATES: the scenarios are counted in the recorded commit, under the old
// names of the suites too, and a commit of another month is refused.
func TestYearScenarios(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	releaseFixtureGit(t, root, "", "init", "-q", "--initial-branch=main")
	commit := func(date string, changes map[string]string) string {
		interopFixtureDay(t, root, date, changes)
		id, err := objects.Resolve(t.Context(), root, "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	may := commit("2026-05-31", map[string]string{
		"test/interop/scenarios/bgp-routes/ze.conf":  "bgp\n",
		"test/interop/scenarios/bgp-routes/frr.conf": "bgp\n",
		"test/ipsec-interop/scenarios/psk/ze.conf":   "ipsec\n",
		"test/plugin/scenarios/other/ze.conf":        "no\n",
	})
	june := commit("2026-06-30", map[string]string{
		"test/ipsec-interop/scenarios/psk/ze.conf": "",
		"test/interop-ipsec/scenarios/psk/ze.conf": "ipsec\n",
		"test/interop-ipsec/scenarios/eap/ze.conf": "ipsec\n",
	})
	month := func(number time.Month) yearMonth {
		return yearMonthOf(time.Date(2026, number, 1, 0, 0, 0, 0, time.UTC))
	}
	totals, err := yearScenarios(root, []yearInteropMonth{{Month: month(5), Commit: may}, {Month: month(6), Commit: june}})
	if err != nil || !slices.Equal(totals, []int{2, 3}) {
		t.Errorf("counted %v, %v", totals, err)
	}
	if _, err := yearScenarios(root, []yearInteropMonth{{Month: month(6), Commit: may}}); err == nil {
		t.Error("a commit of another month was accepted")
	}
	if _, err := yearScenarios(root, []yearInteropMonth{{Month: month(5), Commit: strings.Repeat("0", 40)}}); err == nil {
		t.Error("a commit the history does not hold was accepted")
	}
}

func TestYearRefusesAWrongMeasurement(t *testing.T) {
	records := goodYearFixture(t)
	none := map[string]int{}
	first := records.first()
	for name, months := range map[string][]yearInteropMonth{
		"month missing":     {{Month: first, Programs: none}, {Month: first + 1, Programs: none}},
		"another month":     {{Month: first, Programs: none}, {Month: first + 2, Programs: none}, {Month: first + 1, Programs: none}},
		"programs left out": {{Month: first, Programs: none}, {Month: first + 1}, {Month: first + 2, Programs: none}},
	} {
		if err := (&yearInterop{Months: months}).checkMonths(records); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, count := range map[string]int{"more than the month held": 4, "zero": 0} {
		interop := yearInterop{Months: []yearInteropMonth{{Month: first, Programs: map[string]int{"FRR": count}}}}
		if err := interop.checkPrograms([]int{3}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// VALIDATES: the page is made from the records of the repository, with its pictures.
// PREVENTS: a renamed test, article or picture that leaves a dead link.
func TestYearPageRendersFromItsRecords(t *testing.T) {
	root := repositoryRoot(t)
	paths := Paths{Repository: root, Source: filepath.Join(root, "website"), Output: t.TempDir()}
	index := slices.IndexFunc(previewPages, func(page previewPage) bool { return page.Name == "year" })
	if index < 0 {
		t.Fatal("no page under review is named year")
	}
	if err := previewPages[index].write(paths); err != nil {
		t.Fatal(err)
	}
	var records yearRecords
	if err := readYearJSON(paths.Source, yearRecordsFile, &records); err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(paths.Output, filepath.FromSlash(previewDirectory), "year")
	page, err := os.ReadFile(filepath.Join(directory, pageIndexFile))
	if err != nil {
		t.Fatal(err)
	}
	for index := range records.Months {
		if anchor := `<a href="#` + records.Months[index].Month.key() + `">`; !strings.Contains(string(page), anchor) {
			t.Errorf("the page does not hold %s", anchor)
		}
	}
	for index := range records.Pictures {
		file := yearPictureFile(records.Pictures[index].Date.month())
		if !strings.Contains(string(page), `<img src="`+file+`"`) {
			t.Errorf("the page does not show %s", file)
		}
		if _, err := os.Stat(filepath.Join(directory, file)); err != nil {
			t.Error(err)
		}
	}
	_, after, _ := strings.Cut(string(page), `id="growth">`)
	kept, _, _ := strings.Cut(after, `</script>`)
	var growth [][2]any
	if err := json.Unmarshal([]byte(kept), &growth); err != nil || len(growth) != len(records.Months) {
		t.Errorf("the script reads %d months of tests, %v", len(growth), err)
	}
}
