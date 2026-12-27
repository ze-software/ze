// Design: website/AI.md -- a drawn page is its own markup, style and script around computed parts
// Related: drawn.go renders the page this file computes.
// Related: home_interop_history.go counts the scenarios of a day for the home page.
package site

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/repo/objects"
	sitefacts "github.com/ze-software/ze/internal/le/site/facts"
)

const (
	// yearRecordsFile holds what a person wrote about each month, and the map.
	yearRecordsFile = "year.json"
	// yearInteropFile holds what was measured from Git and no reader here
	// computes: how many scenarios of a month name each program.
	yearInteropFile = "year.interop.json"
	// yearProgramsShown is how many programs keep a line of their own.
	yearProgramsShown = 5
)

// yearMonth counts months from year 0, so that two months compare and subtract
// as numbers. Zero is a month no record named.
type yearMonth int

func yearMonthOf(day time.Time) yearMonth {
	return yearMonth(day.Year()*12 + int(day.Month()-time.January))
}

// UnmarshalText reads a month written YYYY-MM.
func (month *yearMonth) UnmarshalText(text []byte) error {
	first, err := time.Parse("2006-01", string(text))
	if err != nil {
		return fmt.Errorf("%q is not a month written YYYY-MM: %w", text, err)
	}
	*month = yearMonthOf(first)
	return nil
}

func (month yearMonth) first() time.Time {
	return time.Date(int(month)/12, time.January+time.Month(int(month)%12), 1, 0, 0, 0, 0, time.UTC)
}

// key is the month's anchor on the page and the name of its picture.
func (month yearMonth) key() string { return month.first().Format("2006-01") }

func (month yearMonth) title() string { return month.first().Format("January 2006") }

// yearDay is one day of a record. A day no record named falls in no month of the page.
type yearDay time.Time

// UnmarshalText reads a day written YYYY-MM-DD.
func (day *yearDay) UnmarshalText(text []byte) error {
	parsed, err := time.Parse(dataDateLayout, string(text))
	if err != nil {
		return fmt.Errorf("%q is not a day written YYYY-MM-DD: %w", text, err)
	}
	*day = yearDay(parsed)
	return nil
}

func (day yearDay) month() yearMonth { return yearMonthOf(time.Time(day)) }

// element is the day as a reader sees it. The month beside it gives the year.
func (day yearDay) element(before string) string {
	at := time.Time(day)
	return `<time datetime="` + at.Format(dataDateLayout) + `">` + before + at.Format("2 January") + `</time>`
}

// yearRecords is website/pages/year.json.
type yearRecords struct {
	Sources  string        `json:"sources"`
	Start    yearDay       `json:"start"`
	Months   []yearNews    `json:"months"`
	Map      yearMap       `json:"map"`
	Kinds    []yearKind    `json:"kinds"`
	Checks   []yearCheck   `json:"checks"`
	Pictures []yearPicture `json:"pictures"`
}

// yearNews is what was new in one month.
type yearNews struct {
	Month  yearMonth   `json:"month"`
	Title  string      `json:"title"`
	Events []yearEvent `json:"events"`
}

// yearEvent is one thing that was new. Places are elements of the map. Proof
// says who agreed with Ze, and holds each date as {YYYY-MM-DD} or {YYYY-MM}.
type yearEvent struct {
	Text   string   `json:"text"`
	Places []string `json:"places"`
	Level  string   `json:"level"`
	Proof  string   `json:"proof"`
	// Older says the result was recorded before the month that tells it.
	Older bool `json:"older"`
	yearEvidence
	shown string // Proof as a reader sees it; check fills it.
}

// yearLevelStarted is the one level that needs no result from another program.
const yearLevelStarted = "started"

var yearLevels = map[string]struct{ class, words string }{
	yearLevelStarted: {"s", "Started"},
	"works":          {"w", "Works in our tests"},
	"real":           {"r", "On a real line"},
}

// yearEvidence is where a reader can look: a directory below test/, or an article.
type yearEvidence struct {
	Test string `json:"test"`
	Post string `json:"post"`
}

// yearKind is one kind of test with other programs, and what it proved from
// each month on.
type yearKind struct {
	Kind  string     `json:"kind"`
	Steps []yearStep `json:"steps"`
}

type yearStep struct {
	From     yearMonth `json:"from"`
	Programs string    `json:"programs"`
	Proof    string    `json:"proof"`
	yearEvidence
}

// yearCheck is a mistake and the tool that looks for it since Date. Week says
// that the record is as exact as the week of that day.
type yearCheck struct {
	Mistake string  `json:"mistake"`
	Tool    string  `json:"tool"`
	Date    yearDay `json:"date"`
	Week    bool    `json:"week"`
	How     string  `json:"how"`
}

// yearPicture is the home page of the site on one day. Its file is
// website/pages/year.<YYYY-MM>.webp.
type yearPicture struct {
	Date  yearDay `json:"date"`
	Text  string  `json:"text"`
	Pages int     `json:"pages"`
}

// yearInterop is website/pages/year.interop.json.
type yearInterop struct {
	Sources string             `json:"sources"`
	Months  []yearInteropMonth `json:"months"`
}

type yearInteropMonth struct {
	Month yearMonth `json:"month"`
	// Commit is the last commit of the month, whose tree was measured.
	Commit   string         `json:"commit"`
	Programs map[string]int `json:"programs"`
}

// yearSlots answers the computed parts of website/pages/year.html.
func yearSlots(paths Paths, root string) ([]string, error) {
	var records yearRecords
	if err := readYearJSON(paths.Source, yearRecordsFile, &records); err != nil {
		return nil, err
	}
	if err := records.check(paths); err != nil {
		return nil, fmt.Errorf("%s: %w", yearRecordsFile, err)
	}
	var interop yearInterop
	if err := readYearJSON(paths.Source, yearInteropFile, &interop); err != nil {
		return nil, err
	}
	if err := interop.checkMonths(&records); err != nil {
		return nil, fmt.Errorf("%s: %w", yearInteropFile, err)
	}
	totals, err := yearScenarios(paths.Repository, interop.Months)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", yearInteropFile, err)
	}
	if err := interop.checkPrograms(totals); err != nil {
		return nil, fmt.Errorf("%s: %w", yearInteropFile, err)
	}
	growth, err := interop.growth(totals)
	if err != nil {
		return nil, err
	}
	bars, letters := records.bars(totals)
	lines, others := interop.lines()
	return []string{
		"{month_count}", textbuf.StringInt(int64(len(records.Months))),
		"{years}", records.years(),
		"{stops}", records.stops(),
		"{map}", records.draw(yearWide) + records.draw(yearTall),
		"{kinds}", records.kinds(root),
		"{scenarios}", groupThousands(totals[len(totals)-1]),
		"{bars}", bars,
		"{letters}", letters,
		"{programs}", lines,
		"{others}", others,
		"{growth}", growth,
		"{checks}", records.checks(),
		"{rows}", records.rows(root, totals),
	}, nil
}

// readYearJSON decodes one record file of the page. A field the page does not
// read is refused, because what it holds would never reach a reader.
func readYearJSON(source, name string, target any) error {
	content, err := os.ReadFile(filepath.Join(source, drawnSource, name)) //nolint:gosec // a site build reads the checkout it was pointed at
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if len(bytes.TrimSpace(content[decoder.InputOffset():])) != 0 {
		return fmt.Errorf("%s holds data after its JSON object", name)
	}
	return nil
}

// The records, checked.

func (records *yearRecords) first() yearMonth { return records.Months[0].Month }

func (records *yearRecords) last() yearMonth { return records.Months[len(records.Months)-1].Month }

func (records *yearRecords) holds(month yearMonth) bool {
	return month >= records.first() && month <= records.last()
}

// index is the place of a month on the bar, which the page's script counts in.
func (records *yearRecords) index(month yearMonth) int64 { return int64(month - records.first()) }

func (records *yearRecords) check(paths Paths) error {
	if len(records.Months) == 0 {
		return errors.New("it names no month")
	}
	for index := range records.Months {
		news := &records.Months[index]
		if news.Month == 0 {
			return fmt.Errorf("the entry %q names no month", news.Title)
		}
		if news.Month != records.first()+yearMonth(index) {
			return fmt.Errorf("the month %s does not follow the one before it", news.Month.key())
		}
		if news.Title == "" {
			return fmt.Errorf("the month %s has no title", news.Month.key())
		}
	}
	if records.Start.month() != records.first() {
		return fmt.Errorf("the start is not in the first month, %s", records.first().key())
	}
	if err := records.Map.check(records); err != nil {
		return err
	}
	for index := range records.Months {
		news := &records.Months[index]
		for number := range news.Events {
			event := &news.Events[number]
			if err := event.check(paths, &records.Map, news.Month); err != nil {
				return fmt.Errorf("the event %q of %s: %w", event.Text, news.Month.key(), err)
			}
		}
	}
	for index := range records.Kinds {
		if err := records.Kinds[index].check(paths, records); err != nil {
			return fmt.Errorf("the kind of test %q: %w", records.Kinds[index].Kind, err)
		}
	}
	for index := range records.Checks {
		if check := &records.Checks[index]; !records.holds(check.Date.month()) {
			return fmt.Errorf("the check %q has a date outside the months of the page", check.Tool)
		}
	}
	return records.checkPictures()
}

// checkPictures refuses a month without a picture once the site exists.
func (records *yearRecords) checkPictures() error {
	if len(records.Pictures) == 0 {
		return errors.New("it names no picture of the site")
	}
	expected := records.Pictures[0].Date.month()
	for index := range records.Pictures {
		month := records.Pictures[index].Date.month()
		if !records.holds(month) {
			return fmt.Errorf("the picture %q has a date outside the months of the page", records.Pictures[index].Text)
		}
		if month != expected {
			return fmt.Errorf("the pictures need one for %s where they show %s", expected.key(), month.key())
		}
		expected++
	}
	if expected <= records.last() {
		return fmt.Errorf("the pictures hold none for %s", expected.key())
	}
	return nil
}

func (event *yearEvent) check(paths Paths, network *yearMap, month yearMonth) error {
	if event.Text == "" {
		return errors.New("it has no text")
	}
	if _, known := yearLevels[event.Level]; !known {
		return fmt.Errorf("the level %q is not one of %v", event.Level, slices.Sorted(maps.Keys(yearLevels)))
	}
	shown, dates, err := yearProof(event.Proof, month)
	if err != nil {
		return err
	}
	event.shown = shown
	proven := event.Level != yearLevelStarted
	if proven {
		if slices.ContainsFunc(dates, func(date yearMonth) bool { return date > month }) {
			return errors.New("its result has a date after the month")
		}
		if !event.Older && !slices.Contains(dates, month) {
			return errors.New("its result has no date in the month; add one, or set older if the result is from before")
		}
	}
	for _, id := range event.Places {
		place, _ := network.find(id)
		if place == nil {
			return fmt.Errorf("the map has no element %q", id)
		}
		if !place.stands(month) {
			return fmt.Errorf("the map does not show %q in that month", id)
		}
		if proven && place.waits(month) {
			return fmt.Errorf("it works, and the map says that %q does not yet", id)
		}
	}
	return event.yearEvidence.check(paths)
}

var yearDateToken = regexp.MustCompile(`\{[^{}]*\}`)

// yearProof answers a proof with its dates in words, and the month of each.
// The year is left out where it is the year of the month that tells it.
func yearProof(proof string, month yearMonth) (string, []yearMonth, error) {
	if proof == "" {
		return "", nil, errors.New("it has no proof")
	}
	var dates []yearMonth
	var failure error
	shown := yearDateToken.ReplaceAllStringFunc(proof, func(token string) string {
		layout, words := dataDateLayout, "2 January"
		if len(token) == len("{2006-01}") {
			layout, words = "2006-01", "January"
		}
		day, err := time.Parse(layout, strings.Trim(token, "{}"))
		if err != nil {
			failure = fmt.Errorf("its proof holds the date %s: %w", token, err)
			return token
		}
		dates = append(dates, yearMonthOf(day))
		if day.Year() != month.first().Year() {
			words += " 2006"
		}
		return day.Format(words)
	})
	return shown, dates, failure
}

// check finds what the record links, so that a rename breaks the page's build
// and not the page.
func (evidence yearEvidence) check(paths Paths) error {
	if evidence.Test != "" {
		if evidence.Post != "" {
			return errors.New("it names a test and an article; keep one")
		}
		info, err := os.Stat(filepath.Join(paths.Repository, "test", filepath.FromSlash(evidence.Test)))
		if err != nil {
			return fmt.Errorf("its test: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("its test test/%s is not a directory", evidence.Test)
		}
	}
	if evidence.Post != "" {
		if _, err := os.Stat(filepath.Join(paths.Source, filepath.FromSlash(blogSourceDirectory), evidence.Post+".md")); err != nil {
			return fmt.Errorf("its article: %w", err)
		}
	}
	return nil
}

func (evidence yearEvidence) link(root, text string) string {
	target := ""
	if evidence.Test != "" {
		target = codeHostTree + "test/" + evidence.Test
	}
	if evidence.Post != "" {
		target = root + blogDirectory + "/" + evidence.Post + "/"
	}
	if target == "" {
		return html.EscapeString(text)
	}
	return `<a href="` + html.EscapeString(target) + `">` + html.EscapeString(text) + `</a>`
}

func (kind *yearKind) check(paths Paths, records *yearRecords) error {
	if len(kind.Steps) == 0 {
		return errors.New("it has no step")
	}
	before := yearMonth(0)
	for index := range kind.Steps {
		step := &kind.Steps[index]
		if !records.holds(step.From) {
			return fmt.Errorf("the step %q starts outside the months of the page", step.Proof)
		}
		if step.From <= before {
			return fmt.Errorf("the step %q does not start after the step before it", step.Proof)
		}
		before = step.From
		if err := step.yearEvidence.check(paths); err != nil {
			return fmt.Errorf("the step %q: %w", step.Proof, err)
		}
	}
	return nil
}

// The scenarios of each month.

// checkMonths refuses a measurement that does not cover the months of the page.
func (interop *yearInterop) checkMonths(records *yearRecords) error {
	for index := range interop.Months {
		if month := interop.Months[index].Month; month != records.first()+yearMonth(index) {
			return fmt.Errorf("its entry %d is not the month %s", index+1, (records.first() + yearMonth(index)).key())
		}
		if interop.Months[index].Programs == nil {
			return fmt.Errorf("its month %s has no programs; write {} for a month that names none", interop.Months[index].Month.key())
		}
	}
	if len(interop.Months) != len(records.Months) {
		return fmt.Errorf("it holds %d months, and %s holds %d; measure it again", len(interop.Months), yearRecordsFile, len(records.Months))
	}
	return nil
}

// checkPrograms refuses a program that more scenarios name than the month held.
func (interop *yearInterop) checkPrograms(totals []int) error {
	for index := range interop.Months {
		month := &interop.Months[index]
		for name, count := range month.Programs {
			if count < 1 {
				return fmt.Errorf("%s in %s has the count %d; leave out a program no scenario names", name, month.Month.key(), count)
			}
			if count > totals[index] {
				return fmt.Errorf("%s is in %d scenarios of %s, which held %d", name, count, month.Month.key(), totals[index])
			}
		}
	}
	return nil
}

// yearOldSuite is how a suite was named until August 2026: test/ipsec-interop
// is test/interop-ipsec today. The site's rule knows the names of today only.
var yearOldSuite = regexp.MustCompile(`^test/([^/]+)-interop/`)

// yearScenarios counts the scenarios of each month in the tree the programs
// were measured in, with the rule every other page counts scenarios by.
func yearScenarios(repository string, months []yearInteropMonth) ([]int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseHistoryTimeout)
	defer cancel()
	head, err := objects.Resolve(ctx, repository, "HEAD")
	if err != nil {
		return nil, err
	}
	history, err := objects.FirstParents(ctx, repository, head)
	if err != nil {
		return nil, err
	}
	commits := make(map[string]objects.Commit, len(history))
	for _, commit := range history {
		commits[commit.ID] = commit
	}
	totals := make([]int, 0, len(months))
	for index := range months {
		month := &months[index]
		commit, known := commits[month.Commit]
		if !known {
			return nil, fmt.Errorf("the commit %q of %s is not in the history of this checkout", month.Commit, month.Month.key())
		}
		if yearMonthOf(commit.AuthorTime) != month.Month {
			return nil, fmt.Errorf("the commit %s is not from %s", month.Commit, month.Month.key())
		}
		entries, err := objects.List(ctx, repository, commit.Tree)
		if err != nil {
			return nil, err
		}
		paths := make([]string, 0, len(entries))
		for _, entry := range entries {
			if strings.HasPrefix(entry.Path, interopTestRoot) {
				paths = append(paths, yearOldSuite.ReplaceAllString(entry.Path, "test/interop-$1/"))
			}
		}
		totals = append(totals, len(sitefacts.InteropScenarios(paths)))
	}
	return totals, nil
}

// growth is what the page's script reads: for each month, the scenarios and
// how many of them name each program.
func (interop *yearInterop) growth(totals []int) (string, error) {
	kept := make([][2]any, 0, len(totals))
	for index, total := range totals {
		kept = append(kept, [2]any{total, interop.Months[index].Programs})
	}
	encoded, err := json.Marshal(kept)
	return string(encoded), err
}

// lines draws the programs with the most scenarios in the last month, which
// keep their line all year, and names the others.
func (interop *yearInterop) lines() (drawn, others string) {
	programs := interop.Months[len(interop.Months)-1].Programs
	names := slices.SortedFunc(maps.Keys(programs), func(a, b string) int {
		return cmp.Or(cmp.Compare(programs[b], programs[a]), cmp.Compare(a, b))
	})
	shown := names[:min(yearProgramsShown, len(names))]
	var out textbuf.Buffer
	out.Reset()
	for _, name := range shown {
		text := html.EscapeString(name)
		out.Str(`<li data-program="`).Str(text).Str(`"><span>`).Str(text).Str(`</span><u><i style="width:`).
			Float(float64(programs[name])/float64(programs[shown[0]])*100, 1).
			Str(`%"></i></u><b>`).Int(int64(programs[name])).Str(`</b></li>`)
	}
	if rest := names[len(shown):]; len(rest) > 0 {
		others = "Also " + html.EscapeString(strings.Join(rest, ", ")) + "."
	}
	return out.String(), others
}

// The control, the lists and the words.

// years labels the bar with each year, over the months it holds.
func (records *yearRecords) years() string {
	var out textbuf.Buffer
	out.Reset()
	for from := 0; from < len(records.Months); {
		year := records.Months[from].Month.first().Year()
		to := from
		for to < len(records.Months) && records.Months[to].Month.first().Year() == year {
			to++
		}
		text := textbuf.StringInt(int64(year))
		out.Str(`<b style="grid-column:`).Int(int64(from + 1)).Str(` / span `).Int(int64(to - from)).
			Str(`" aria-hidden="true"><u>`).Str(text[:2]).Str(`</u>`).Str(text[2:]).Str(`</b>`)
		from = to
	}
	return out.String()
}

// stops are the months to choose from. The first is only the start of the work,
// so it says which day that was.
func (records *yearRecords) stops() string {
	var out textbuf.Buffer
	out.Reset()
	for index := range records.Months {
		month := records.Months[index].Month
		name := month.first().Month().String()
		out.Str(`<label><input type="radio" name="month" value="`).Int(int64(index)).Str(`"`)
		if month == records.last() {
			out.Str(` checked`)
		}
		out.Str(` aria-label="`).Str(month.title()).Str(`"><span aria-hidden="true">`)
		if index == 0 {
			out.Str(`<i class="full">Start</i><small>`).Str(time.Time(records.Start).Format("2 Jan")).
				Str(`</small><i class="thin">`).Str(name[:1]).Str(`</i>`)
		} else {
			out.Str(`<i>`).Str(name[:1]).Str(`<u>`).Str(name[1:3]).Str(`</u></i>`)
		}
		out.Str(`</span></label>`)
	}
	return out.String()
}

func (records *yearRecords) bars(totals []int) (bars, letters string) {
	var columns, names textbuf.Buffer
	columns.Reset()
	names.Reset()
	most := max(1, slices.Max(totals))
	for index, total := range totals {
		// A month without a scenario keeps a foot, so that the row has no hole.
		height := max(float64(total)/float64(most)*100, 0.6)
		columns.Str(`<i data-m="`).Int(int64(index)).Str(`" style="height:`).Float(height, 1).Str(`%"></i>`)
		names.Str(`<span>`).Str(records.Months[index].Month.first().Month().String()[:1]).Str(`</span>`)
	}
	return columns.String(), names.String()
}

func (records *yearRecords) kinds(root string) string {
	var out textbuf.Buffer
	out.Reset()
	for index := range records.Kinds {
		kind := &records.Kinds[index]
		out.Str(`<li data-a="`).Int(records.index(kind.Steps[0].From)).Str(`"><b>`).Str(html.EscapeString(kind.Kind)).
			Str(`</b><span class="no">not yet</span>`)
		for number := range kind.Steps {
			step := &kind.Steps[number]
			until := records.last()
			if number+1 < len(kind.Steps) {
				until = kind.Steps[number+1].From - 1
			}
			out.Str(`<span class="step" data-a="`).Int(records.index(step.From)).Str(`" data-z="`).Int(records.index(until)).
				Str(`">`).Str(step.words(root)).Str(`</span>`)
		}
		out.Str(`</li>`)
	}
	return out.String()
}

func (step *yearStep) words(root string) string {
	return step.link(root, step.Programs) + ": " + html.EscapeString(step.Proof)
}

func (records *yearRecords) checks() string {
	var out textbuf.Buffer
	out.Reset()
	for index := range records.Checks {
		check := &records.Checks[index]
		tool := html.EscapeString(check.Tool)
		out.Str(`<li data-a="`).Int(records.index(check.Date.month())).Str(`"><span>`).Str(html.EscapeString(check.Mistake)).
			Str(`</span><i aria-hidden="true"></i><b data-tool="`).Str(tool).Str(`">`).Str(tool).Str(`</b></li>`)
	}
	return out.String()
}

// rows says the whole year in words. The page's script shows one of them
// beside the map, so a reader without it loses no word.
func (records *yearRecords) rows(root string, totals []int) string {
	var out textbuf.Buffer
	out.Reset()
	for index := range records.Months {
		news := &records.Months[index]
		out.Str(`<li><div class="r-ze"><h3><a href="#`).Str(news.Month.key()).Str(`">`).Str(news.Month.title()).
			Str(`</a></h3><p class="can">`).Str(html.EscapeString(news.Title)).Str(`</p><ol>`)
		for number := range news.Events {
			event := &news.Events[number]
			level := yearLevels[event.Level]
			out.Str(`<li class="`).Str(level.class).Str(`"><b>`).Int(int64(number + 1)).Str(`</b><span>`).Str(html.EscapeString(event.Text)).
				Str(` <small><em>`).Str(level.words).Str(`.</em> `).Str(event.link(root, event.shown)).Str(`</small></span></li>`)
		}
		out.Str(`</ol></div><div class="r-proof">`)
		records.proof(&out, root, news.Month, totals[index])
		out.Str(`</div><div class="r-site">`)
		records.picture(&out, news.Month)
		out.Str("</div></li>\n")
	}
	return out.String()
}

// proof says how the work of one month was checked.
func (records *yearRecords) proof(out *textbuf.Buffer, root string, month yearMonth, total int) {
	var met textbuf.Buffer
	met.Reset()
	for index := range records.Kinds {
		kind := &records.Kinds[index]
		for number := range kind.Steps {
			if step := &kind.Steps[number]; step.From == month {
				met.Str(`<li><strong>`).Str(html.EscapeString(kind.Kind)).Str(`</strong> `).Str(step.words(root)).Str(`</li>`)
			}
		}
	}
	if met.Len() == 0 {
		out.Str(`<p>No new kind of test with another program.</p>`)
	} else {
		out.Str(`<ul class="met">`).Str(met.String()).Str(`</ul>`)
	}
	if total > 0 {
		when := "at the end of the month"
		if month == records.last() {
			when = "so far"
		}
		// The count belongs to that month. The site's own count of today is a
		// marked fact, and a figure before the word would read as a copy of it.
		out.Str(`<p class="sum">Scenarios `).Str(when).Str(`: `).Str(groupThousands(total)).Str(`</p>`)
	}
	for index := range records.Checks {
		check := &records.Checks[index]
		if check.Date.month() != month {
			continue
		}
		before := ""
		if check.Week {
			before = "week of "
		}
		out.Str(`<p><strong>`).Str(html.EscapeString(check.Tool)).Str(`</strong> `).Str(check.Date.element(before)).
			Str(`<br>`).Str(html.EscapeString(check.How)).Str(`</p>`)
	}
}

// picture shows the site as it was. checkPictures made sure that only the
// months before the first picture have none.
func (records *yearRecords) picture(out *textbuf.Buffer, month yearMonth) {
	index := slices.IndexFunc(records.Pictures, func(picture yearPicture) bool { return picture.Date.month() == month })
	if index < 0 {
		if month == records.first() {
			out.Str(`<p>No website yet.</p>`)
		} else {
			out.Str(`<p>Still no website.</p>`)
		}
		return
	}
	picture := &records.Pictures[index]
	file := yearPictureFile(month)
	out.Str(`<a href="`).Str(file).Str(`"><img src="`).Str(file).
		Str(`" width="1080" height="675" loading="lazy" alt="The Ze home page on `).
		Str(time.Time(picture.Date).Format(displayDateLayout)).Str(`. Open it at full size"></a><p>`).
		Str(picture.Date.element("")).Str(` `).Str(html.EscapeString(picture.Text)).Str(` <small>`).
		Str(groupThousands(picture.Pages)).Str(` pages</small></p>`)
}

func yearPictureFile(month yearMonth) string { return month.key() + ".webp" }

// yearPictures answers the pictures that stand beside the page.
func yearPictures(paths Paths) (map[string][]byte, error) {
	var records yearRecords
	if err := readYearJSON(paths.Source, yearRecordsFile, &records); err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for index := range records.Pictures {
		file := yearPictureFile(records.Pictures[index].Date.month())
		content, err := os.ReadFile(filepath.Join(paths.Source, drawnSource, "year."+file)) //nolint:gosec // a site build reads the checkout it was pointed at
		if err != nil {
			return nil, err
		}
		files[file] = content
	}
	return files, nil
}

// The map.

// yearMap is an example network. Everything on it has a life, so the page can
// show it as it was in any month.
type yearMap struct {
	Zones  []yearZone  `json:"zones"`
	Wires  []yearWire  `json:"wires"`
	Labels []yearLabel `json:"labels"`
	Nodes  []yearNode  `json:"nodes"`
}

// yearLife says when an element is on the map: from a month, to a month or to
// the end. For a part of Ze, Works is the month it first worked in our tests
// with another program, and NotYet says that it never has.
type yearLife struct {
	From   yearMonth `json:"from"`
	To     yearMonth `json:"to"`
	Works  yearMonth `json:"works"`
	NotYet bool      `json:"not-yet"`
}

// yearPlace is an element that stands at one point of each drawing.
type yearPlace struct {
	yearLife
	Wide []int `json:"wide"`
	Tall []int `json:"tall"`
}

type yearZone struct {
	Title string `json:"title"`
	Own   bool   `json:"own"`
	yearLife
	Wide yearZoneBox `json:"wide"`
	Tall yearZoneBox `json:"tall"`
}

// yearZoneBox is a zone's x, y, width and height, and the point its name stands at.
type yearZoneBox struct {
	Box    []int  `json:"box"`
	Name   []int  `json:"name"`
	Anchor string `json:"anchor"`
}

// yearWire joins two elements, through the points between them if there are any.
type yearWire struct {
	Kind string   `json:"kind"`
	Ends []string `json:"ends"`
	yearLife
	Wide [][]int `json:"wide"`
	Tall [][]int `json:"tall"`
}

type yearLabel struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Bad  bool   `json:"bad"`
	yearPlace
}

type yearNode struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	// Replaces names the node that stood at this place until the month before.
	Replaces string `json:"replaces"`
	yearPlace
}

// yearView is one of the two drawings: wide for a desk, tall for a phone.
type yearView struct {
	class         string
	width, height int
	scale         float64
	tall          bool
}

var (
	yearWide = yearView{class: "wide", width: 900, height: 506, scale: 1}
	yearTall = yearView{class: "tall", width: 600, height: 1130, scale: 1.45, tall: true}
)

func yearPick[T any](view yearView, wide, tall T) T {
	if view.tall {
		return tall
	}
	return wide
}

// yearNodeZe is the kind of node that is a Ze router. It carries the name
// where every other kind carries a drawing.
const yearNodeZe = "ze"

var yearIcons = map[string]string{
	yearNodeZe: `<text class="ze-mark" y="7">Ze</text>`,
	"router":   `<path d="M-8 0H8M0-8V8M-8 0l3-3M-8 0l3 3M8 0l-3-3M8 0l-3 3M0-8l-3 3M0-8l3 3M0 8l-3-3M0 8l3-3"/>`,
	"host":     `<path d="M-9-7H9V4H-9ZM-3 8H3"/>`,
	"server":   `<path d="M-8-8H8V-1H-8ZM-8 1H8V8H-8ZM-5-4.5h1M-5 4.5h1"/>`,
	"home":     `<path d="M-9 0 0-8 9 0M-6-2V8H6V-2"/>`,
	"cloud":    `<path d="M-7 6a5 5 0 0 1 0-9 7 7 0 0 1 13-1 5 5 0 0 1 1 10Z"/>`,
	"switch":   `<path d="M-10-5H10V5H-10ZM-6 0h2M-1 0h2M4 0h2"/>`,
}

// The two kinds of line that carry no packet of their own.
const (
	yearWireMPLS = "mpls"
	yearWireAPI  = "api"
)

// yearWireKinds gives the class of each kind of line, and whether a packet
// crosses it in the month it is new.
var yearWireKinds = map[string]struct {
	class  string
	packet bool
}{
	"plain":      {"wire plain", true},
	"bgp":        {"wire bgp", true},
	"bgp dash":   {"wire bgp dash", true},
	"igp":        {"wire igp", true},
	"tunnel":     {"wire tunnel", true},
	"wg":         {"wire wg", true},
	yearWireMPLS: {"wire mpls", false},
	yearWireAPI:  {"wire api", false},
	"faint":      {"wire faint", false},
	"flood":      {"flood", false},
}

func (life yearLife) check(records *yearRecords) error {
	if !records.holds(life.From) {
		return errors.New("it starts outside the months of the page")
	}
	if life.To != 0 && life.To < life.From {
		return errors.New("it ends before it starts")
	}
	if life.Works != 0 {
		if life.NotYet {
			return errors.New("it works and does not work yet; keep one")
		}
		if life.Works < life.From {
			return errors.New("it works before it starts")
		}
	}
	return nil
}

// stands reports whether the map shows the element in a month.
func (life yearLife) stands(month yearMonth) bool {
	if month < life.From {
		return false
	}
	return life.To == 0 || month <= life.To
}

// waits reports whether the element has started and does not work yet.
func (life yearLife) waits(month yearMonth) bool { return life.NotYet || month < life.Works }

// open writes the group of one element, as it is in the last month. The page's
// script reads the months it changes in.
func (records *yearRecords) open(out *textbuf.Buffer, life yearLife, classes string) {
	last := records.last()
	out.Str(`<g class="t`).Str(classes)
	if !life.stands(last) {
		out.Str(` gone`)
	}
	if life.waits(last) {
		out.Str(` started`)
	}
	to, works := life.To, life.Works
	if to == 0 {
		to = last
	}
	if life.NotYet {
		works = last + 1
	}
	out.Str(`" data-a="`).Int(records.index(life.From)).Str(`" data-z="`).Int(records.index(to)).Str(`"`)
	if works != 0 {
		out.Str(` data-w="`).Int(records.index(works)).Str(`"`)
	}
}

func (network *yearMap) check(records *yearRecords) error {
	named := map[string]bool{}
	for index := range network.Zones {
		zone := &network.Zones[index]
		if err := zone.check(records); err != nil {
			return fmt.Errorf("the zone %q: %w", zone.Title, err)
		}
	}
	for index := range network.Labels {
		label := &network.Labels[index]
		if err := label.check(records); err != nil {
			return fmt.Errorf("the label %q: %w", label.Text, err)
		}
		if label.ID == "" {
			continue // only a label that an event or a wire names has one
		}
		if named[label.ID] {
			return fmt.Errorf("two elements of the map are named %q", label.ID)
		}
		named[label.ID] = true
	}
	for index := range network.Nodes {
		node := &network.Nodes[index]
		if node.ID == "" {
			return fmt.Errorf("the node with the label %q has no id", node.Label)
		}
		if named[node.ID] {
			return fmt.Errorf("two elements of the map are named %q", node.ID)
		}
		named[node.ID] = true
		if err := node.check(records); err != nil {
			return fmt.Errorf("the node %q: %w", node.ID, err)
		}
		if _, known := yearIcons[node.Kind]; !known {
			return fmt.Errorf("the node %q has the kind %q, which is not one of %v", node.ID, node.Kind, slices.Sorted(maps.Keys(yearIcons)))
		}
	}
	for index := range network.Nodes {
		if err := network.checkReplaced(&network.Nodes[index]); err != nil {
			return err
		}
	}
	for index := range network.Wires {
		wire := &network.Wires[index]
		if err := network.checkWire(wire, records); err != nil {
			return fmt.Errorf("the wire %v: %w", wire.Ends, err)
		}
	}
	return nil
}

func (network *yearMap) checkReplaced(node *yearNode) error {
	if node.Replaces == "" {
		return nil
	}
	before, _ := network.find(node.Replaces)
	if before == nil {
		return fmt.Errorf("the node %q replaces %q, which is not on the map", node.ID, node.Replaces)
	}
	if before.To+1 != node.From {
		return fmt.Errorf("the node %q does not start in the month after %q ends", node.ID, node.Replaces)
	}
	return nil
}

func (network *yearMap) checkWire(wire *yearWire, records *yearRecords) error {
	if err := wire.yearLife.check(records); err != nil {
		return err
	}
	if _, known := yearWireKinds[wire.Kind]; !known {
		return fmt.Errorf("the kind %q is not one of %v", wire.Kind, slices.Sorted(maps.Keys(yearWireKinds)))
	}
	if len(wire.Ends) != 2 {
		return errors.New("it does not have two ends")
	}
	for _, id := range wire.Ends {
		end, _ := network.find(id)
		if end == nil {
			return fmt.Errorf("the map has no element %q", id)
		}
		if wire.From < end.From {
			return fmt.Errorf("it starts before %q", id)
		}
	}
	for _, point := range slices.Concat(wire.Wide, wire.Tall) {
		if len(point) != 2 {
			return fmt.Errorf("the point %v is not x and y", point)
		}
	}
	return nil
}

func (place *yearPlace) check(records *yearRecords) error {
	if len(place.Wide) != 2 {
		return errors.New("its wide place is not x and y")
	}
	if len(place.Tall) != 2 {
		return errors.New("its tall place is not x and y")
	}
	return place.yearLife.check(records)
}

func (zone *yearZone) check(records *yearRecords) error {
	for _, box := range []*yearZoneBox{&zone.Wide, &zone.Tall} {
		if len(box.Box) != 4 {
			return errors.New("a box is not x, y, width and height")
		}
		if len(box.Name) != 2 {
			return errors.New("the place of its name is not x and y")
		}
	}
	return zone.yearLife.check(records)
}

// find answers the element an event or a wire names, and whether it is a
// label. It answers nil when the map has none.
func (network *yearMap) find(id string) (place *yearPlace, label bool) {
	for index := range network.Nodes {
		if network.Nodes[index].ID == id {
			return &network.Nodes[index].yearPlace, false
		}
	}
	for index := range network.Labels {
		if network.Labels[index].ID == id {
			return &network.Labels[index].yearPlace, true
		}
	}
	return nil, false
}

// draw answers one drawing of the map. The later parts lie over the earlier.
func (records *yearRecords) draw(view yearView) string {
	var out textbuf.Buffer
	out.Reset()
	out.Str(`<svg class="net `).Str(view.class).Str(`" viewBox="0 0 `).Int(int64(view.width)).Str(` `).Int(int64(view.height)).
		Str(`" role="img" aria-label="An example network. It grows as Ze learns new things. The list beside it says what is new.">`)
	for index := range records.Map.Zones {
		records.drawZone(&out, view, &records.Map.Zones[index])
	}
	for index := range records.Map.Wires {
		records.drawWire(&out, view, &records.Map.Wires[index])
	}
	for index := range records.Map.Labels {
		records.drawLabel(&out, view, &records.Map.Labels[index])
	}
	for index := range records.Map.Nodes {
		records.drawNode(&out, view, &records.Map.Nodes[index])
	}
	for index := range records.Months {
		records.drawBadges(&out, view, &records.Months[index])
	}
	out.Str(`</svg>`)
	return out.String()
}

func (records *yearRecords) drawZone(out *textbuf.Buffer, view yearView, zone *yearZone) {
	place := yearPick(view, &zone.Wide, &zone.Tall)
	class := "zone"
	if zone.Own {
		class = "zone own"
	}
	records.open(out, zone.yearLife, "")
	out.Str(` data-quiet><rect class="`).Str(class).Str(`" x="`).Int(int64(place.Box[0])).Str(`" y="`).Int(int64(place.Box[1])).
		Str(`" width="`).Int(int64(place.Box[2])).Str(`" height="`).Int(int64(place.Box[3])).
		Str(`" rx="20"/><text class="zone-name" x="`).Int(int64(place.Name[0])).Str(`" y="`).Int(int64(place.Name[1])).
		Str(`" text-anchor="`).Str(html.EscapeString(place.Anchor)).Str(`">`).Str(html.EscapeString(zone.Title)).Str(`</text></g>`)
}

func (records *yearRecords) drawWire(out *textbuf.Buffer, view yearView, wire *yearWire) {
	from, _ := records.Map.find(wire.Ends[0])
	to, _ := records.Map.find(wire.Ends[1])
	points := slices.Concat([][]int{yearPick(view, from.Wide, from.Tall)}, yearPick(view, wire.Wide, wire.Tall),
		[][]int{yearPick(view, to.Wide, to.Tall)})
	var line textbuf.Buffer
	line.Reset()
	for index, point := range points {
		if index == 0 {
			line.Str(`M`)
		} else {
			line.Str(`L`)
		}
		line.Int(int64(point[0])).Str(` `).Int(int64(point[1]))
	}
	path := line.String()
	kind := yearWireKinds[wire.Kind]
	records.open(out, wire.yearLife, "")
	out.Str(`><path class="`).Str(kind.class).Str(`" d="`).Str(path).Str(`"/>`)
	if kind.packet {
		out.Str(`<path class="packet" pathLength="100" d="`).Str(path).Str(`"/>`)
	}
	out.Str(`</g>`)
}

func (records *yearRecords) drawLabel(out *textbuf.Buffer, view yearView, label *yearLabel) {
	classes := " chip"
	if label.Bad {
		classes = " chip bad"
	}
	width := 14 + 6.9*float64(len(label.Text)) // the text at 12 px, and room at its ends
	at := yearPick(view, label.Wide, label.Tall)
	records.open(out, label.yearLife, classes)
	yearTransform(out, view, float64(at[0]), float64(at[1]))
	out.Str(`><rect x="`).Float(-width/2, 0).Str(`" y="-11" width="`).Float(width, 0).
		Str(`" height="22" rx="11"/><text y="4">`).Str(html.EscapeString(label.Text)).Str(`</text></g>`)
}

func (records *yearRecords) drawNode(out *textbuf.Buffer, view yearView, node *yearNode) {
	classes := ""
	if node.Replaces != "" {
		classes = " unseen" // the other node stands here before
	}
	shape := `<rect x="-22" y="-19" width="44" height="38" rx="10"/>`
	if node.Kind == yearNodeZe || node.Kind == "router" {
		shape = `<circle r="23"/>`
	}
	at := yearPick(view, node.Wide, node.Tall)
	records.open(out, node.yearLife, classes)
	out.Str(`><g class="node `).Str(node.Kind).Str(`"`)
	yearTransform(out, view, float64(at[0]), float64(at[1]))
	out.Str(`>`).Str(shape).Str(yearIcons[node.Kind]).Str(`<text class="name" y="38">`).Str(html.EscapeString(node.Label)).Str(`</text></g></g>`)
}

// drawBadges puts the number of each event of a month at the places it names.
func (records *yearRecords) drawBadges(out *textbuf.Buffer, view yearView, news *yearNews) {
	for number := range news.Events {
		event := &news.Events[number]
		for _, id := range event.Places {
			place, label := records.Map.find(id)
			at := yearPick(view, place.Wide, place.Tall)
			// A label is small: its number stands above it, and no ring marks it.
			ring, right, down := `<circle class="ring" cx="20" cy="17" r="28"/>`, -20.0, -17.0
			if label {
				ring, right, down = "", 0, -21
			}
			out.Str(`<g class="badge `).Str(yearLevels[event.Level].class).Str(`" data-m="`).Int(records.index(news.Month)).Str(`"`)
			yearTransform(out, view, float64(at[0])+right*view.scale, float64(at[1])+down*view.scale)
			out.Str(`>`).Str(ring).Str(`<circle r="11"/><text y="4.5">`).Int(int64(number + 1)).Str(`</text></g>`)
		}
	}
}

func yearTransform(out *textbuf.Buffer, view yearView, x, y float64) {
	out.Str(` transform="translate(`).Float(x, 0).Str(` `).Float(y, 0).Str(`) scale(`).Float(view.scale, 2).Str(`)"`)
}
