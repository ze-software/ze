// VALIDATES: the activity page splits the recorded figures into parts, and adds up to them.
// PREVENTS: two pages that state different sizes or a different number of commits for one repository.
package site

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	reporewrite "github.com/ze-software/ze/internal/le/repo/rewrite"
	sitehistory "github.com/ze-software/ze/internal/le/site/history"
)

// VALIDATES: a path falls in one part, by where it is and what it is.
// PREVENTS: a test counted as Ze, or code from others counted as ours.
func TestActivityPlaces(t *testing.T) {
	for path, want := range map[string]activityPlace{
		"vendor/golang.org/x/net/ip_test.go":         {activityOthers, "Go modules"},
		"gokrazy/tools/vendor/golang.org/x/a.go":     {activityOthers, "Go modules"},
		"gokrazy/tools/tools.go":                     {activityZe, "Appliance and Linux kernel"},
		"website/assets/vendor/player.js":            {activityOthers, "Copied programs and libraries"},
		"internal/component/bgp/peer.go":             {activityZe, "BGP"},
		"internal/component/bgp/peer_test.go":        {activityTests, "Unit tests of Ze"},
		"internal/le/site/preview.go":                {activityWebsite, "Program that builds it"},
		"internal/le/site/preview_test.go":           {activityTests, "Unit tests of the website program"},
		"internal/le/commit/create.go":               {activityLe, "Plans and commits"},
		"internal/le/commit/create_test.go":          {activityTests, "Unit tests of le"},
		"test/interop/scenarios/frr/check.py":        {activityTests, "Tests against other routers"},
		"standards/rfc/full/rfc4271.txt":             {activityRFC, "RFC texts"},
		"rfc/full/rfc4271.txt":                       {activityRFC, "RFC texts"},
		"standards/rfc/short/rfc4271.md":             {activityDocs, "RFC summaries"},
		"standards/reference/README.md":              {activityDocs, "Records of RFC requirements and their tests"},
		"standards/reference/guidance.txt":           {activityRFC, "Drafts, guidance and other standards"},
		"plan/release/spec-x.md":                     {activityPlans, "Plans still to do"},
		"AGENTS.md":                                  {activityPlans, "Rules for AI agents"},
		"README.md":                                  {activityDocs, "User guides"},
		"a-directory-nobody-has-heard-of/program.go": {activityZe, "Shared core"},
	} {
		if got := activityPlaceOf(path); got != want {
			t.Errorf("%s falls in %v, want %v", path, got, want)
		}
	}
}

// activityTestLog reads a git log written by hand. Two blobs have lines: "old"
// has 7 and "new" has none, as a text file that became binary.
func activityTestLog(output string) (*activityLog, error) {
	log := newActivityLog(time.Date(2026, time.March, 3, 0, 0, 0, 0, time.UTC), func(ids []string) (map[string]int, error) {
		lines := map[string]int{"old": 7, "new": 0}
		for _, id := range ids {
			if _, known := lines[id]; !known {
				return nil, errors.New("no blob " + id)
			}
		}
		return lines, nil
	})
	err := log.read(strings.NewReader(output))
	return log, err
}

func activityTestDate(t *testing.T, text string) sitehistory.Date {
	t.Helper()
	date, err := sitehistory.ParseDate(text)
	if err != nil {
		t.Fatal(err)
	}
	return date
}

const (
	// Unix times on 1, 2 and 3 March 2026.
	activityFirst  = "@c1 1772366400 1772366400 \n\n"
	activitySecond = "@c2 1772452800 1772452800 c1\n\n"
	activityMerge  = "@c3 1772452800 1772452800 c1 c2\n\n"
	activityLater  = "@c4 1772452800 1772539200 c2\n\n"
	activityNewZe  = ":000000 100644 0 a A\tcmd/ze/main.go\n\n10\t0\tcmd/ze/main.go\n"
)

// VALIDATES: the calendar counts what git counts, and the size counts what the tree holds.
// PREVENTS: a link, a merge, a binary file or a later commit that moves one of the two.
func TestActivityLogCounts(t *testing.T) {
	first, second := activityTestDate(t, "2026-03-01"), activityTestDate(t, "2026-03-02")
	for name, test := range map[string]struct {
		output string
		commit string
		// held is what Ze holds at the commit.
		held int
		// commits, added and removed are the calendar of 2 March, for Ze.
		commits, added, removed int
	}{
		"two commits":     {activityFirst + activityNewZe + activitySecond + ":100644 100644 a b M\tcmd/ze/main.go\n\n3\t1\tcmd/ze/main.go\n", "c2", 12, 1, 3, 1},
		"a link":          {activityFirst + activityNewZe + activitySecond + ":000000 120000 0 b A\tcmd/link\n\n1\t0\tcmd/link\n", "c2", 10, 1, 1, 0},
		"link to file":    {activityFirst + activityNewZe + activitySecond + ":120000 100755 b c T\tcmd/link\n\n5\t1\tcmd/link\n", "c2", 15, 1, 5, 1},
		"text to binary":  {activityFirst + activityNewZe + activitySecond + ":100644 100644 old new M\tcmd/ze/main.go\n\n-\t-\tcmd/ze/main.go\n", "c2", 3, 1, 0, 0},
		"a new picture":   {activityFirst + activityNewZe + activitySecond + ":000000 100644 0 b A\tcmd/logo.png\n\n-\t-\tcmd/logo.png\n", "c2", 10, 1, 0, 0},
		"a merge":         {activityFirst + activityNewZe + activitySecond + activityMerge + ":100644 100644 a b M\tcmd/ze/main.go\n\n4\t0\tcmd/ze/main.go\n", "c3", 14, 2, 0, 0},
		"after the clock": {activityFirst + activityNewZe + activitySecond + activityLater + ":100644 100644 a b M\tcmd/ze/main.go\n\n4\t0\tcmd/ze/main.go\n", "c4", 14, 1, 0, 0},
	} {
		log, err := activityTestLog(test.output)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		change := log.changes[test.commit]
		if held := change.added[activityZe] - change.removed[activityZe]; held != test.held {
			t.Errorf("%s: Ze holds %d lines, want %d", name, held, test.held)
		}
		if day := log.days[first]; day.Commits != 1 || day.Touched[activityZe] != 1 || day.Added[activityZe] != 10 {
			t.Errorf("%s: the first day reads %+v", name, *day)
		}
		day := log.days[second]
		if day.Commits != test.commits || day.Added[activityZe] != test.added || day.Removed[activityZe] != test.removed {
			t.Errorf("%s: the second day reads %+v", name, *day)
		}
	}
}

// VALIDATES: a commit counts once in each part it touched.
// PREVENTS: a commit counted once for each of its files.
func TestActivityTouchedCountsCommits(t *testing.T) {
	log, err := activityTestLog(activityFirst +
		":000000 100644 0 a A\tcmd/a.go\n:000000 100644 0 b A\tcmd/b.go\n:000000 100644 0 c A\tdocs/c.md\n\n1\t0\tcmd/a.go\n1\t0\tcmd/b.go\n1\t0\tdocs/c.md\n")
	if err != nil {
		t.Fatal(err)
	}
	touched := log.days[activityTestDate(t, "2026-03-01")].Touched
	if touched != (activityCounts{activityZe: 1, activityDocs: 1}) {
		t.Errorf("touched %v", touched)
	}
}

// VALIDATES: a log that does not read as expected is refused.
// PREVENTS: a page of figures that miss what the reader did not understand.
func TestActivityLogRefusals(t *testing.T) {
	for name, output := range map[string]string{
		"no commit":       ":000000 100644 0 a A\tx\n",
		"short commit":    "@c1 1772366400\n",
		"bad time":        "@c1 today 1772366400 \n",
		"unknown parent":  "@c2 1772452800 1772452800 c1\n",
		"no kind of file": activityFirst + "1\t0\tcmd/a.go\n",
		"no count":        activityFirst + "warning: something\n",
		"unknown blob":    activityFirst + ":100644 100644 x y M\tcmd/a.go\n\n-\t-\tcmd/a.go\n",
	} {
		if _, err := activityTestLog(output); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// VALIDATES: the parts of a recorded day add up to the total the size history holds.
// PREVENTS: a page that states another size than the record.
func TestActivitySizesMustMatchTheHistory(t *testing.T) {
	log, err := activityTestLog(activityFirst + activityNewZe)
	if err != nil {
		t.Fatal(err)
	}
	day := func(commit string, lines uint64) []sitehistory.DayRecord {
		return []sitehistory.DayRecord{{Date: activityTestDate(t, "2026-03-01"), Commit: commit,
			Sections: map[string]sitehistory.SectionValues{"go-production": {Lines: lines}}}}
	}
	sizes, err := log.sizes(day("c1", 10))
	if err != nil {
		t.Fatal(err)
	}
	if sizes[0].Parts[activityZe] != [3]int{10, 10, 0} {
		t.Errorf("Ze reads %v", sizes[0].Parts[activityZe])
	}
	if _, err := log.sizes(day("c1", 11)); err == nil {
		t.Error("a day with another total was accepted")
	}
	if _, err := log.sizes(day("gone", 10)); err == nil {
		t.Error("a day measured outside the history was accepted")
	}
}

// VALIDATES: the page's calendar is the measured calendar.
// PREVENTS: a page that splits another number of commits than the one it states.
func TestActivityMustAgreeWithTodaysPage(t *testing.T) {
	log, err := activityTestLog(activityFirst + activityNewZe)
	if err != nil {
		t.Fatal(err)
	}
	window := reporewrite.ActivityWindow{Start: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC)}
	window.Commits = reporewrite.ActivitySeries{Total: 1, ActiveDays: 1, Peak: 1}
	window.Lines.Total = 10
	if err := log.agrees(&window); err != nil {
		t.Error(err)
	}
	window.Commits.Total = 2
	if err := log.agrees(&window); err == nil {
		t.Error("another number of commits was accepted")
	}
}

// VALIDATES: a day the size history leaves out is named with its reason.
// PREVENTS: a page that says every day has a size when one has none.
func TestActivityGaps(t *testing.T) {
	log := newActivityLog(time.Time{}, nil)
	log.days[activityTestDate(t, "2026-03-03")] = &activityLogDay{Commits: 1}
	text := activityGapsText([]sitehistory.DayRecord{{Date: activityTestDate(t, "2026-03-01")}, {Date: activityTestDate(t, "2026-03-04")}}, log)
	idle, late, found := strings.Cut(text, "3 March 2026")
	if !found || !strings.Contains(idle, "2 March 2026") || strings.Contains(late, "2 March 2026") {
		t.Errorf("the gaps read %q", text)
	}
	if text := activityGapsText([]sitehistory.DayRecord{{Date: activityTestDate(t, "2026-03-01")}, {Date: activityTestDate(t, "2026-03-02")}}, log); text != "" {
		t.Errorf("no gap reads %q", text)
	}
}

// activityTestCommit commits the whole tree at noon of a day and answers the commit.
func activityTestCommit(t *testing.T, repository, day string) string {
	t.Helper()
	activityFixtureGit(t, repository, "add", "-A")
	commit := exec.CommandContext(t.Context(), "git", "-C", repository, "-c", "commit.gpgsign=false", "commit", "-q", "-m", day)
	commit.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+day+"T12:00:00Z", "GIT_COMMITTER_DATE="+day+"T12:00:00Z")
	if output, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v: %s", err, output)
	}
	head, err := exec.CommandContext(t.Context(), "git", "-C", repository, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(head))
}

func activityTestWrite(t *testing.T, repository, name, content string) {
	t.Helper()
	path := filepath.Join(repository, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// activityFixtureDay is the day every build in this file runs on. The calendar
// ends on it, so a fixed day makes the page the same on every run.
var activityFixtureDay = time.Date(2026, time.August, 25, 11, 30, 0, 0, time.UTC)

func activityFixtureGit(t *testing.T, repository string, arguments ...string) {
	t.Helper()
	argv := append([]string{"-C", repository}, arguments...)
	if output, err := exec.CommandContext(t.Context(), "git", argv...).CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(arguments, " "), err, output)
	}
}

// activityFixtureCommits answers a Paths whose repository is a throwaway git
// tree with two commits and no size history yet, and the two commits.
//
// The repository is not this checkout, whose whole history takes long to read.
// The source is this checkout's website directory, which holds the page's
// markup, style and script.
func activityFixtureCommits(t *testing.T) (paths Paths, first, second string) {
	t.Helper()
	repository, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	activityFixtureGit(t, repository, "init", "-q")
	activityFixtureGit(t, repository, "config", "user.name", "Fixture")
	activityFixtureGit(t, repository, "config", "user.email", "fixture@example.test")
	activityTestWrite(t, repository, "main.go", "package main\n\n// One comment line.\nfunc main() {}\n")
	activityTestWrite(t, repository, "vendor/x/x.go", "package x\n")
	activityTestWrite(t, repository, "README.md", "a\nb\n")
	if err := os.Symlink("README.md", filepath.Join(repository, "link.md")); err != nil {
		t.Fatal(err)
	}
	first = activityTestCommit(t, repository, "2026-08-20")
	activityTestWrite(t, repository, "README.md", "a\x00b\n")
	activityTestWrite(t, repository, "docs/page.md", "a\nb\nc\n")
	second = activityTestCommit(t, repository, "2026-08-21")

	previous := buildClock
	buildClock = func() time.Time { return activityFixtureDay }
	t.Cleanup(func() { buildClock = previous })
	return Paths{Repository: repository, Source: filepath.Join(repositoryRoot(t), "website"), Output: t.TempDir()}, first, second
}

// activityFixtureHistory records the sizes of the two commits, counted by hand.
// The file stays untracked, so the calendar does not count it.
func activityFixtureHistory(t *testing.T, repository, first, second string) {
	t.Helper()
	program := sitehistory.SectionValues{Files: 1, Lines: 4, Gained: 4, Go: sitehistory.GoLines{Code: 2, Blank: 1, Comment: 1}}
	copied := sitehistory.SectionValues{Files: 1, Lines: 1, Gained: 1, Go: sitehistory.GoLines{Code: 1}}
	kept := func(values sitehistory.SectionValues) sitehistory.SectionValues { values.Gained = 0; return values }
	history, err := sitehistory.NewHistory(sitehistory.RulesIdentifier(), sitehistory.Sections(), []sitehistory.DayRecord{
		{Date: activityTestDate(t, "2026-08-20"), Commit: first, Sections: map[string]sitehistory.SectionValues{
			"go-production": program, "third-party-go": copied, "documentation": {Files: 1, Lines: 2, Gained: 2}}},
		{Date: activityTestDate(t, "2026-08-21"), Commit: second, Modules: 3, Sections: map[string]sitehistory.SectionValues{
			"go-production": kept(program), "third-party-go": kept(copied), "documentation": {Files: 2, Lines: 3, Gained: 3, Lost: 2}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sitehistory.WriteHistory(repository, history); err != nil {
		t.Fatal(err)
	}
}

// activityFixturePaths answers the fixture repository with its size history.
func activityFixturePaths(t *testing.T) Paths {
	t.Helper()
	paths, first, second := activityFixtureCommits(t)
	activityFixtureHistory(t, paths.Repository, first, second)
	return paths
}

// activityPublished publishes the page and answers it with its mirror.
func activityPublished(t *testing.T, paths Paths) (page, mirror string) {
	t.Helper()
	routes, err := drawnPageNamed(activityName).publish(paths)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(routes, []string{activityRoute}) {
		t.Fatalf("routes = %v, want [%s]", routes, activityRoute)
	}
	return readArtifact(t, paths.Output, activityDirectory+"/"+pageIndexFile), readArtifact(t, paths.Output, activityDirectory+"/"+pageMirrorFile)
}

// VALIDATES: the page renders over a real history, with a link, a copied
// program and a file that turned binary, and carries both readings of it.
// PREVENTS: a page that renders only because no real git was behind it.
func TestActivityPreviewRenders(t *testing.T) {
	repository, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	activityFixtureGit(t, repository, "init", "-q")
	activityFixtureGit(t, repository, "config", "user.name", "Fixture")
	activityFixtureGit(t, repository, "config", "user.email", "fixture@example.test")
	activityTestWrite(t, repository, "main.go", "package main\n\n// One comment line.\nfunc main() {}\n")
	activityTestWrite(t, repository, "vendor/x/x.go", "package x\n")
	activityTestWrite(t, repository, "README.md", "a\nb\n")
	if err := os.Symlink("README.md", filepath.Join(repository, "link.md")); err != nil {
		t.Fatal(err)
	}
	first := activityTestCommit(t, repository, "2026-08-20")
	activityTestWrite(t, repository, "README.md", "a\x00b\n")
	activityTestWrite(t, repository, "docs/page.md", "a\nb\nc\n")
	second := activityTestCommit(t, repository, "2026-08-21")

	previous := buildClock
	buildClock = func() time.Time { return activityFixtureDay }
	t.Cleanup(func() { buildClock = previous })
	paths := Paths{Repository: repository, Source: filepath.Join(repositoryRoot(t), "website"), Output: t.TempDir()}
	var page *drawnPage
	for index := range drawnPages {
		if drawnPages[index].Name == "activity" {
			page = &drawnPages[index]
		}
	}
	if page == nil {
		t.Fatal("no drawn page is named activity")
	}
	if _, err := page.render(paths); !errors.Is(err, sitehistory.ErrNoHistory) {
		t.Errorf("without a size history the page answers %v", err)
	}

	program := sitehistory.SectionValues{Files: 1, Lines: 4, Gained: 4, Go: sitehistory.GoLines{Code: 2, Blank: 1, Comment: 1}}
	copied := sitehistory.SectionValues{Files: 1, Lines: 1, Gained: 1, Go: sitehistory.GoLines{Code: 1}}
	kept := func(values sitehistory.SectionValues) sitehistory.SectionValues { values.Gained = 0; return values }
	history, err := sitehistory.NewHistory(sitehistory.RulesIdentifier(), sitehistory.Sections(), []sitehistory.DayRecord{
		{Date: activityTestDate(t, "2026-08-20"), Commit: first, Sections: map[string]sitehistory.SectionValues{
			"go-production": program, "third-party-go": copied, "documentation": {Files: 1, Lines: 2, Gained: 2}}},
		{Date: activityTestDate(t, "2026-08-21"), Commit: second, Sections: map[string]sitehistory.SectionValues{
			"go-production": kept(program), "third-party-go": kept(copied), "documentation": {Files: 2, Lines: 3, Gained: 3, Lost: 2}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join(repository, filepath.FromSlash(sitehistory.HistoryFile))), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := sitehistory.WriteHistory(repository, history); err != nil {
		t.Fatal(err)
	}
	content, err := page.render(paths)
	if err != nil {
		t.Fatal(err)
	}
	_, payload, _ := strings.Cut(content, `id="act-data">`)
	payload, _, _ = strings.Cut(payload, "</script>")
	var data activityData
	if err := json.Unmarshal([]byte(payload), &data); err != nil {
		t.Fatal(err)
	}
	if got := data.Days[1].Parts; got[activityDocs] != [3]int{3, 3, 2} || got[activityZe] != [3]int{4, 0, 0} || got[activityOthers] != [3]int{1, 0, 0} {
		t.Errorf("the second day reads %v", got)
	}
	if len(data.Commits) != 2 || data.Inside[activityDocs].Files != 2 {
		t.Errorf("the page carries %d days of commits and %d documents", len(data.Commits), data.Inside[activityDocs].Files)
	}
}

// The build stages the website sources, then the registered producer writes the
// page. The page's figures are counted by hand from the fixture's two commits.
//
// VALIDATES: the artifact carries the committed size history, the size view
// comes before the calendar, names that file, and states its newest day, in the
// page and in the mirror.
// PREVENTS: a page whose script asks for a file nobody published, or that
// states sizes the file does not hold.
func TestActivityPagePublishesSizeHistory(t *testing.T) {
	paths := activityFixturePaths(t)
	// The sources are the fixture repository's own website directory, so the
	// file the producer reads is the file the staging publishes.
	website := filepath.Join(paths.Repository, "website")
	for _, extension := range []string{".html", ".css", ".js"} {
		name := filepath.Join(drawnSource, activityName+extension)
		copyFixture(t, filepath.Join(paths.Source, name), filepath.Join(website, name))
	}
	paths.Source = website
	files, err := trackedAndUntrackedSourceFiles(paths)
	if err != nil {
		t.Fatal(err)
	}
	if err := stageSources(paths.Source, paths.Output, files); err != nil {
		t.Fatal(err)
	}
	var routes []string
	for _, producer := range allProducers() {
		if producer.Name != activityName {
			continue
		}
		routes, err = producer.Render(paths)
		if err != nil {
			t.Fatalf("the registered activity producer refused: %v", err)
		}
	}
	if !slices.Equal(routes, []string{activityRoute}) {
		t.Fatalf("the registered activity producer answered %v, want [%s]", routes, activityRoute)
	}
	if err := removeSourceOnly(paths.Output); err != nil {
		t.Fatal(err)
	}

	committed, err := os.ReadFile(filepath.Join(paths.Repository, filepath.FromSlash(sitehistory.HistoryFile)))
	if err != nil {
		t.Fatal(err)
	}
	if readLiteralArtifact(t, paths.Output, historyDataFile) != string(committed) {
		t.Errorf("the artifact's %s is not the committed file", historyDataFile)
	}
	if slices.Contains(checkNamedArtifacts(paths.Output), historyDataFile) {
		t.Errorf("the artifact check reports %s missing", historyDataFile)
	}
	for _, name := range []string{"page.css", "page.js"} {
		if readArtifact(t, paths.Output, activityDirectory+"/"+name) == "" {
			t.Errorf("%s beside the page is empty", name)
		}
	}

	page := readArtifact(t, paths.Output, activityDirectory+"/"+pageIndexFile)
	size, calendar := strings.Index(page, `id="view-size"`), strings.Index(page, `id="view-commits"`)
	if size < 0 || calendar < size {
		t.Errorf("the size view must precede the calendar: size at %d, calendar at %d", size, calendar)
	}
	for _, want := range []string{
		`data-history="../../` + historyDataFile + `"`,
		`On <b>21 August 2026</b> the repository held <b>8</b> lines.`,
		`<tr><th scope="row">Go production</th><td>1</td><td>4</td><td>0</td><td>0</td></tr>`,
		`<tr><th scope="row">Third-party Go</th><td>1</td><td>1</td><td>0</td><td>0</td></tr>`,
		`<tr><th scope="row">Documentation</th><td>2</td><td>3</td><td>3</td><td>2</td></tr>`,
		`<tr><th scope="row">All</th><td>4</td><td>8</td><td>3</td><td>2</td></tr>`,
		"On 21 August 2026, all Go files together held 5 lines. The third-party Go comes from 3 modules.",
		"Code from others is what we keep in vendor/, third_party/, website/assets/vendor/, gokrazy/tools/vendor/",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not state %s", want)
		}
	}
	mirror := readArtifact(t, paths.Output, activityDirectory+"/"+pageMirrorFile)
	for _, want := range []string{
		"On **21 August 2026** the repository held **8** lines.",
		"| Documentation | 2 | 3 | 3 | 2 |",
		"all Go files together held 5 lines",
	} {
		if !strings.Contains(mirror, want) {
			t.Errorf("the mirror does not state %q", want)
		}
	}
}

// VALIDATES: without a size history the page is refused, and the refusal ends
// with the command that records one.
// PREVENTS: a page published with no size, or with sizes of zero.
func TestActivityPageRefusesMissingHistory(t *testing.T) {
	paths, _, _ := activityFixtureCommits(t)
	_, err := drawnPageNamed(activityName).publish(paths)
	if !errors.Is(err, sitehistory.ErrNoHistory) {
		t.Fatalf("the refusal does not carry ErrNoHistory: %v", err)
	}
	message := err.Error()
	if !strings.Contains(message, "has not been recorded") {
		t.Errorf("the refusal does not say the history has not been recorded: %s", message)
	}
	if !strings.HasSuffix(message, "./le site history update") {
		t.Errorf("the refusal does not end with ./le site history update: %s", message)
	}
	written := filepath.Join(paths.Output, filepath.FromSlash(versionPath(activityDirectory+"/"+pageIndexFile)))
	if _, statErr := os.Stat(written); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("a refused build still wrote the page: %v", statErr)
	}
}

// VALIDATES: a second build over an unchanged history writes the same page and
// the same mirror.
// PREVENTS: a page that depends on the wall clock or on the order of a map.
func TestTwoActivityBuildsOverOneHistoryWriteTheSameBytes(t *testing.T) {
	paths := activityFixturePaths(t)
	page, mirror := activityPublished(t, paths)
	paths.Output = t.TempDir()
	again, mirrorAgain := activityPublished(t, paths)
	if page != again {
		t.Error("two builds over one history wrote different pages")
	}
	if mirror != mirrorAgain {
		t.Error("two builds over one history wrote different mirrors")
	}
}

// Every producer is asked, because a second writer of the route would carry a
// name of its own. The sweep runs over the throwaway repository, so a producer
// that needs this checkout refuses: the failure names it and does not count it.
//
// VALIDATES: the route is one the site published, and one producer writes it.
// PREVENTS: a page whose content depends on the order of registration.
func TestExactlyOneProducerClaimsTheActivityRoute(t *testing.T) {
	if !slices.Contains(publishedArtifactRoutes(t), activityRoute) {
		t.Errorf("%s is not a route the site published", activityRoute)
	}
	paths := activityFixturePaths(t)
	var claimants, refused []string
	for _, producer := range allProducers() {
		paths.Output = t.TempDir()
		routes, err := producer.Render(paths)
		if err != nil {
			refused = append(refused, producer.Name)
			continue
		}
		if slices.Contains(routes, activityRoute) {
			claimants = append(claimants, producer.Name)
		}
	}
	if !slices.Equal(claimants, []string{activityName}) {
		t.Errorf("%s is claimed by %v, want [%s]; producers that could not run here: %v",
			activityRoute, claimants, activityName, refused)
	}
}

// VALIDATES: the page has the title, address, style, script, menu target and
// footer of the shared shell, with its own style and script beside it.
// PREVENTS: a page that stands outside the site.
func TestTheActivityPageCarriesTheSharedShell(t *testing.T) {
	page, _ := activityPublished(t, activityFixturePaths(t))
	for _, want := range []string{
		`<title>Project activity - Ze</title>`,
		`<link rel="canonical" href="https://ze-software.net/project/activity/" />`,
		`<link rel="stylesheet" href="../../assets/site.css" />`,
		`<link rel="stylesheet" href="page.css" />`,
		`<script src="page.js" defer></script>`,
		`<main id="top" class="site-main-wide" tabindex="-1">`,
		`<script src="../../assets/site.js" defer></script>`,
		"<footer>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page does not carry %s", want)
		}
	}
}

// VALIDATES: the names and roles a reader cannot see. The tabs stay hidden and
// both views stay open until the script takes over.
// PREVENTS: a view, a drawing or a control with no name for a screen reader,
// and a view a reader without JavaScript cannot reach.
func TestTheActivityPageStatesTheLabelsAReaderCannotSee(t *testing.T) {
	page, _ := activityPublished(t, activityFixturePaths(t))
	for _, want := range []string{
		`<div class="act-tabs" role="tablist" aria-label="Project activity" data-live hidden>`,
		`<button type="button" role="tab" id="tab-size" aria-controls="view-size" aria-selected="true">`,
		`<button type="button" role="tab" id="tab-commits" aria-controls="view-commits" aria-selected="false" tabindex="-1">`,
		`<section id="view-size" role="tabpanel" aria-labelledby="tab-size" data-history="../../data/repo-history.json">`,
		`<section id="view-commits" role="tabpanel" aria-labelledby="tab-commits">`,
		`role="group" aria-label="How to divide the repository"`,
		`role="group" aria-label="How to draw the year"`,
		`role="group" aria-label="What to count"`,
		`role="group" aria-label="Which part of the project"`,
		`<button type="button" data-metric="commits" aria-pressed="true">Commits</button>`,
		`<button type="button" data-metric="lines" aria-pressed="false">Lines added</button>`,
		`<svg id="year-chart" role="img">`,
		`<svg id="total-chart" role="img">`,
		`<div class="cal-day" id="cal-day" aria-live="polite">`,
		`<p id="types-error" role="status" hidden>`,
		`<nav class="act-links" aria-label="Related pages">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page does not carry %s", want)
		}
	}
}

// VALIDATES: every bullet and heading of the mirror stands on its line with its
// text, each part's name and lines open a line of their own, and so do the
// calendar's totals.
// PREVENTS: a mirror whose blocks or words run into one another.
func TestTheActivityMirrorStartsEveryBlockOnItsOwnLine(t *testing.T) {
	_, mirror := activityPublished(t, activityFixturePaths(t))
	held := activityCounts{activityZe: 4, activityDocs: 3, activityOthers: 1}
	lines := strings.Split(mirror, "\n")
	for number, line := range lines {
		text := strings.TrimSpace(line)
		if text == "-" || text == "*" || text == "+" {
			t.Errorf("mirror line %d is a bullet with nothing after its marker: %q", number+1, line)
		}
		if text != "" && strings.Trim(text, "#") == "" {
			t.Errorf("mirror line %d is a heading with nothing after its marker: %q", number+1, line)
		}
	}
	for part, name := range activityParts {
		want := "- " + name[0] + " **" + groupThousands(held[part]) + "**"
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, want) }) {
			t.Errorf("no line of the mirror starts with %q", want)
		}
	}
	if !strings.Contains(mirror, "\n**2 commits** from ") {
		t.Error("the calendar's totals do not start their own line")
	}
}

// VALIDATES: the calendar's totals state the lines added, the lines removed and
// their difference, which falls below zero when more were removed.
// PREVENTS: a total that hides what was removed.
func TestActivityCalendarStatesNetLines(t *testing.T) {
	window := reporewrite.ActivityWindow{}
	window.Lines.Total, window.Deleted.Total = 17, 19
	text := activityCalendarHTML(&window)
	if want := "<b>17 lines added</b>, and 19 removed. The difference is -2."; !strings.Contains(text, want) {
		t.Errorf("the calendar does not state %q: %s", want, text)
	}
}

// Every figure of a row differs from the others in it, so a column that shows
// another section's figure fails.
//
// VALIDATES: each row of the Go composition states production, tests, their sum
// and third-party Go, in that order.
// PREVENTS: a figure under the wrong heading, or a sum that takes in third-party
// Go.
func TestActivityGoCompositionStatesEveryFigure(t *testing.T) {
	composition := activityGoHTML(&sitehistory.DayRecord{Date: activityTestDate(t, "2026-08-21"), Modules: 7, Sections: map[string]sitehistory.SectionValues{
		"go-production":  {Files: 11, Lines: 1600, Go: sitehistory.GoLines{Code: 1100, Blank: 200, Comment: 300}},
		"go-tests":       {Files: 23, Lines: 3500, Go: sitehistory.GoLines{Code: 2500, Blank: 410, Comment: 590}},
		"third-party-go": {Files: 47, Lines: 9000, Go: sitehistory.GoLines{Code: 7000, Blank: 830, Comment: 1170}},
	}})
	for _, want := range []string{
		"<tr><th>Go</th><th>Go production</th><th>Go tests</th><th>Both together</th><th>Third-party Go</th></tr>",
		`<tr><th scope="row">Files</th><td>11</td><td>23</td><td>34</td><td>47</td></tr>`,
		`<tr><th scope="row">Code</th><td>1,100</td><td>2,500</td><td>3,600</td><td>7,000</td></tr>`,
		`<tr><th scope="row">Blank</th><td>200</td><td>410</td><td>610</td><td>830</td></tr>`,
		`<tr><th scope="row">Comments</th><td>300</td><td>590</td><td>890</td><td>1,170</td></tr>`,
		`<tr><th scope="row">Total</th><td>1,600</td><td>3,500</td><td>5,100</td><td>9,000</td></tr>`,
		"all Go files together held 14,100 lines. The third-party Go comes from 7 modules.",
	} {
		if !strings.Contains(composition, want) {
			t.Errorf("the Go composition does not state %s", want)
		}
	}
}

// Every Go section holds another power of ten, so a section the total leaves
// out shows in the sum.
//
// VALIDATES: the Go composition counts every section that splits Go lines, and
// a recorded day that lacks one is refused.
// PREVENTS: a total of all Go files that misses a section added later.
func TestAllGoNamesEveryGoSection(t *testing.T) {
	day := sitehistory.DayRecord{Date: activityTestDate(t, "2026-08-21"), Sections: map[string]sitehistory.SectionValues{}}
	var total uint64
	lines := uint64(1)
	for _, section := range sitehistory.Sections() {
		if !section.GoSplit {
			continue
		}
		day.Sections[section.ID] = sitehistory.SectionValues{Lines: lines}
		total += lines
		lines *= 10
	}
	if total == 0 {
		t.Fatal("no section of the size history splits Go lines")
	}
	composition := activityGoHTML(&day)
	if want := "all Go files together held " + groupThousands(activityInt(total)) + " lines"; !strings.Contains(composition, want) {
		t.Errorf("the Go composition does not state %q: %s", want, composition)
	}

	paths := activityFixturePaths(t)
	history, err := sitehistory.ReadHistory(paths.Repository)
	if err != nil {
		t.Fatal(err)
	}
	days := history.Days()
	newest := &days[len(days)-1]
	if _, err := activityInside(t.Context(), paths.Repository, newest); err != nil {
		t.Fatalf("the recorded day was refused: %v", err)
	}
	delete(newest.Sections, "go-production")
	if _, err := activityInside(t.Context(), paths.Repository, newest); err == nil || !strings.HasSuffix(err.Error(), "./le site history update") {
		t.Errorf("a day without its Go section did not refuse with the repair command: %v", err)
	}
}

// VALIDATES: the calendar has five levels on each theme, and its empty squares
// and its card take the theme's own colors.
// PREVENTS: a calendar whose levels, or whose days without a commit, vanish on
// one theme.
func TestActivityPublishesThemeAwareSequentialLevels(t *testing.T) {
	paths := activityFixturePaths(t)
	activityPublished(t, paths)
	style := strings.Join(strings.Fields(readArtifact(t, paths.Output, activityDirectory+"/page.css")), "")
	for selector, wants := range map[string][]string{
		".act":                            {"--l1:#1c5c52;--l2:#237e6c;--l3:#2ca58d;--l4:#63d0b6;--l5:#baf5dd"},
		`:root[data-theme="light"].act`:   {"--l1:#c4e9e0;--l2:#8fd5c4;--l3:#45b69e;--l4:#1d7a66;--l5:#083d32"},
		":where(.act).cal-day":            {"background:var(--panel)", "border:1pxsolidvar(--line)"},
		":where(.act).month:is(button,u)": {"background:var(--line)"},
		":where(.act).month.v1":           {"background:var(--l1)"},
		":where(.act).month.v2":           {"background:var(--l2)"},
		":where(.act).month.v3":           {"background:var(--l3)"},
		":where(.act).month.v4":           {"background:var(--l4)"},
		":where(.act).month.v5":           {"background:var(--l5)"},
	} {
		_, rest, found := strings.Cut(style, selector+"{")
		if !found {
			t.Errorf("the page's style has no rule for %s", selector)
			continue
		}
		rule, _, _ := strings.Cut(rest, "}")
		for _, want := range wants {
			if !strings.Contains(rule, want) {
				t.Errorf("the rule for %s does not carry %s", selector, want)
			}
		}
	}
}

// VALIDATES: the rules sort the real tree, and the count matches the committed size history.
// PREVENTS: a part of the map that is empty because a directory moved.
func TestActivityInsideTheRealTree(t *testing.T) {
	root := repositoryRoot(t)
	history, err := sitehistory.ReadHistory(root)
	if err != nil {
		t.Fatal(err)
	}
	days := history.Days()
	inside, err := activityInside(t.Context(), root, &days[len(days)-1])
	if err != nil {
		t.Fatal(err)
	}
	for part, holding := range inside {
		if len(holding.Groups) == 0 {
			t.Errorf("%s holds nothing", activityParts[part][0])
		}
	}
}
