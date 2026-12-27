// VALIDATES: the activity preview splits the figures of today's page into parts, and adds up to them.
// PREVENTS: two pages that state different sizes or a different number of commits for one repository.
package site

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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
// PREVENTS: a preview that states another size than today's page.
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

// VALIDATES: the calendar of the preview is the calendar of today's page.
// PREVENTS: two pages that count the commits of one repository differently.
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
	var page *previewPage
	for index := range previewPages {
		if previewPages[index].Name == "activity" {
			page = &previewPages[index]
		}
	}
	if page == nil {
		t.Fatal("no preview is named activity")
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
