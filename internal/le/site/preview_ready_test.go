// VALIDATES: the page "What is ready?" takes its states, counts and dates from the repository.
// PREVENTS: a hand-written word that claims more than the declarations do.
package site

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/feature"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	"github.com/ze-software/ze/internal/le/spec/roadmap"
)

// readyTestDeclarations are one complete, one partial and one future feature.
func readyTestDeclarations() []feature.Declaration {
	return []feature.Declaration{
		{ID: "alpha", Name: "Alpha record", Kind: feature.KindProtocol, Subsystem: "bgp", Scope: feature.ScopeComplete, Level: feature.LevelExperimental},
		{ID: "beta", Name: "Beta record", Subsystem: "vpn", Scope: feature.ScopePartial, Level: feature.LevelExperimental, ScopeGaps: []string{"no `beta` on Sunday"}},
		{ID: "gamma", Name: "Gamma record", Subsystem: "nowhere", Scope: feature.ScopeFuture},
	}
}

func readyTestRecords() *readyRecords {
	return &readyRecords{
		Sources: []string{"features/*.md"},
		Places: []readyPlace{
			{ID: "routes", Name: "Routes", Areas: []string{"bgp"}, Groups: []string{"BGP"}},
			{ID: "chassis", Name: "Box"},
		},
		Features: []readyWords{{ID: "alpha", Place: "routes", Name: "Alpha", Does: "It does alpha.", Gaps: []string{"an old gap"}}},
		Compared: []readyRow{
			{Row: "Telnet", Place: "chassis", Name: "Telnet", Does: "An old way in."},
			{Row: "Logs", Place: "chassis", Name: "Logs", Does: "Sends logs.", Gap: "Not over TLS"},
		},
		Base: []readyNeed{{Use: "Logs"}},
		Jobs: []readyJob{{ID: "edge", Label: "Edge", Who: "An edge", Page: "guides/bgp/", Title: "BGP", Needs: []readyNeed{
			{Use: "alpha", Name: "Half of alpha", Part: true, Gap: "only half", Written: "guides/bgp/"},
			{Use: "beta", Added: true},
		}}},
	}
}

func readyTestComparison() *comparisonData {
	row := func(group, name, ze, other string) comparisonFeature {
		return comparisonFeature{Group: group, Feature: name, Cells: map[string]comparisonCell{"ze": {Status: ze}, "vyos": {Status: other}}}
	}
	products := []string{"ze", "vyos"}
	return &comparisonData{
		Products: map[string]comparisonProduct{"ze": {Name: "Ze"}, "vyos": {Name: "VyOS"}},
		Tables: []comparisonTableData{
			{ID: "all", Products: products, Rows: []comparisonFeature{
				row("Access", "Telnet", "No", "Yes"), row("Access", "Logs", "Yes", "Yes"),
				row("BGP", "New row", "No", "No"), row("BGP", "Held", "Yes", "Yes"),
			}},
			{ID: "all-evidence", Products: products, Rows: []comparisonFeature{row("", "Explained", "No", "No")}},
		},
	}
}

func readyTestPage(records *readyRecords) (*readyPage, error) {
	declarations := readyTestDeclarations()
	pages := map[string]bool{featureStatusDirectory + "/": true, "compare/nos/": true, "guides/bgp/": true, "features/interoperability-testing/": true}
	links := &readyLinks{root: "../", pages: pages, manifest: map[string]string{}, features: feature.ByID(declarations)}
	return records.page(declarations, readyTestComparison(), links)
}

func readyTestItem(t *testing.T, page *readyPage, key string) *readyItem {
	t.Helper()
	for index := range page.Items {
		if page.Items[index].Key == key {
			return &page.Items[index]
		}
	}
	t.Fatalf("the page has no %q", key)
	return nil
}

func checkReadyError(t *testing.T, name string, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		return
	}
	if err == nil {
		t.Errorf("%s: no error, want one that names %q", name, want)
		return
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("%s: %v, want an error that names %q", name, err, want)
	}
}

// VALIDATES: only a complete feature at the supported level is proven.
// PREVENTS: a partial, experimental or stub-backed feature shown as proven.
func TestReadyStateNeedsBothScopeAndLevel(t *testing.T) {
	for _, test := range []struct {
		scope feature.Scope
		level feature.Level
		want  readyState
	}{
		{feature.ScopeComplete, feature.LevelSupported, readyProven},
		{feature.ScopeComplete, feature.LevelExperimental, readyFull},
		{feature.ScopeComplete, feature.LevelStubBacked, readyFull},
		{feature.ScopePartial, feature.LevelSupported, readyPart},
		{feature.ScopeFuture, feature.LevelUnspecified, readyNone},
		{feature.ScopeRejected, feature.LevelUnspecified, readyNone},
	} {
		if got := readyStateOf(test.scope, test.level); got != test.want {
			t.Errorf("%s at %s is %s, want %s", test.scope, test.level, readyStateWords[got], readyStateWords[test.want])
		}
	}
}

// VALIDATES: a feature with no words keeps its own title, gaps and area.
// PREVENTS: a new declaration that breaks the build, or an old gap that stays
// on a feature that is now complete.
func TestReadyFeatures(t *testing.T) {
	page, err := readyTestPage(readyTestRecords())
	if err != nil {
		t.Fatal(err)
	}
	if page.Declared != 3 {
		t.Errorf("the page counts %d features, want the 3 declared ones", page.Declared)
	}
	alpha := readyTestItem(t, page, "alpha")
	if alpha.State != readyFull || len(alpha.Gaps) != 0 {
		t.Errorf("a complete feature is %s with the gaps %q, want full and none", readyStateWords[alpha.State], alpha.Gaps)
	}
	beta := readyTestItem(t, page, "beta")
	if beta.Name != "Beta record" || beta.Place != "chassis" {
		t.Errorf("a feature with no words is %q in %q, want its own title in the last place", beta.Name, beta.Place)
	}
	if strings.Join(beta.Gaps, "|") != "no beta on Sunday" {
		t.Errorf("a feature with no words has the gaps %q, want its own", beta.Gaps)
	}
}

// VALIDATES: the comparison gives the missing things and who has them.
// PREVENTS: a row that Ze has in the list of everything, a new missing row that
// nobody sees, or a written gap on a thing shown as full.
func TestReadyComparedRows(t *testing.T) {
	page, err := readyTestPage(readyTestRecords())
	if err != nil {
		t.Fatal(err)
	}
	telnet := readyTestItem(t, page, "Telnet")
	if telnet.State != readyNone || strings.Join(telnet.Have, "|") != "VyOS" {
		t.Errorf("Telnet is %s and %q have it, want none and VyOS", readyStateWords[telnet.State], telnet.Have)
	}
	logs := readyTestItem(t, page, "Logs")
	if logs.State != readyPart || !logs.Compared {
		t.Errorf("a row with a written gap is %s, want part and kept for the jobs", readyStateWords[logs.State])
	}
	if row := readyTestItem(t, page, "New row"); row.Place != "routes" {
		t.Errorf("a row with no words is in %q, want the place of its group", row.Place)
	}
	for index := range page.Items {
		if key := page.Items[index].Key; key == "Held" || key == "Explained" {
			t.Errorf("the page shows %q, which is not a missing thing", key)
		}
	}
}

// VALIDATES: a job lowers a feature it uses in part, and never raises one.
// PREVENTS: a job that shows a feature as better than its declaration.
func TestReadyJobNeeds(t *testing.T) {
	records := readyTestRecords()
	records.Jobs[0].Needs = append(records.Jobs[0].Needs, readyNeed{Use: "gamma", Gap: "nothing yet", Written: "guides/bgp/"})
	page, err := readyTestPage(records)
	if err != nil {
		t.Fatal(err)
	}
	needs := page.Jobs[0].Needs
	for index, want := range []readyWanted{
		{Key: "alpha", Origin: "page", State: readyPart},
		{Key: "beta", Origin: "added", State: readyUnspecified},
		{Key: "gamma", Origin: "page", State: readyNone},
		{Key: "Logs", Origin: "base", State: readyUnspecified},
	} {
		if got := needs[index]; got.Key != want.Key || got.Origin != want.Origin || got.State != want.State {
			t.Errorf("need %d is %s from %s with the state %q, want %s from %s with %q", index, got.Key, got.Origin, readyStateWords[got.State],
				want.Key, want.Origin, readyStateWords[want.State])
		}
	}
}

// VALIDATES: a wrong record stops the build and is named.
// PREVENTS: a dead link, or a word about a feature that is gone.
func TestReadyRecordsRefused(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*readyRecords)
		want   string
	}{
		"good":               {func(*readyRecords) {}, ""},
		"feature is gone":    {func(r *readyRecords) { r.Features[0].ID = "delta" }, `"delta"`},
		"feature twice":      {func(r *readyRecords) { r.Features = append(r.Features, r.Features[0]) }, `"alpha"`},
		"no such place":      {func(r *readyRecords) { r.Features[0].Place = "attic" }, `"attic"`},
		"row is gone":        {func(r *readyRecords) { r.Compared[0].Row = "Gopher" }, `"Gopher"`},
		"need is unknown":    {func(r *readyRecords) { r.Jobs[0].Needs[1].Use = "delta" }, `"delta"`},
		"need twice":         {func(r *readyRecords) { r.Base[0].Use = "beta" }, `"beta-record"`},
		"job page is gone":   {func(r *readyRecords) { r.Jobs[0].Page = "guides/gone/" }, `"guides/gone/"`},
		"gap page is gone":   {func(r *readyRecords) { r.Jobs[0].Needs[0].Written = "guides/gone/" }, `"guides/gone/"`},
		"gap has no page":    {func(r *readyRecords) { r.Jobs[0].Needs[0].Written = "" }, `"alpha"`},
		"note has no date":   {func(r *readyRecords) { r.Notes = []readyNote{{Date: "18 December", Text: "why"}} }, `"why"`},
		"job is no address":  {func(r *readyRecords) { r.Jobs[0].ID = "The edge" }, `"The edge"`},
		"feature link wrong": {func(r *readyRecords) { r.Jobs[0].Page = "reference/feature-status/#feature-delta" }, `"delta"`},
	} {
		records := readyTestRecords()
		test.change(records)
		err := records.check()
		if err == nil {
			_, err = readyTestPage(records)
		}
		checkReadyError(t, name, err, test.want)
	}
}

// VALIDATES: a field with a wrong name stops the build.
// PREVENTS: a gap that disappears because of a spelling mistake.
func TestReadyRecordsAreStrict(t *testing.T) {
	source := t.TempDir()
	writeFixtureFile(t, filepath.Join(source, filepath.FromSlash(readyRecordsFile)), `{"sources": ["a"], "featrues": []}`)
	_, err := readReadyRecords(source)
	checkReadyError(t, "unknown field", err, "featrues")
}

// VALIDATES: a written test, a recorded pass and a pass of every test are told
// apart, and a test that changed after its pass is marked.
// PREVENTS: a test that only exists shown as a test that passed.
func TestReadyInteropKinds(t *testing.T) {
	repository := t.TempDir()
	const one, two = "bgp/first-frr", "bgp/second-frr"
	directory, err := readyScenario(one)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(repository, filepath.FromSlash(directory), "check.txt"), "check\n")
	releaseFixtureGit(t, repository, "", "init", "-q", "--initial-branch=main")
	releaseFixtureGit(t, repository, "2026-12-01", "add", "-A")
	releaseFixtureGit(t, repository, "2026-12-01", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "tests")
	pass := map[string]feature.ScenarioRun{one: {Scenario: one, ScenarioTree: "another tree", Date: "2026-12-02"}}
	for name, test := range map[string]struct {
		declaration feature.Declaration
		passed      map[string]feature.ScenarioRun
		kind        string
		tests       int
		runs        int
	}{
		"written":       {feature.Declaration{Interop: []string{one, two}}, nil, readyMetWritten, 2, 0},
		"one passed":    {feature.Declaration{Interop: []string{one, two}}, pass, readyMetRun, 2, 1},
		"stand-in only": {feature.Declaration{Interop: []string{one}, StubEvidence: []string{one}}, pass, readyMetOwn, 0, 0},
		"protocol":      {feature.Declaration{Kind: feature.KindProtocol}, nil, readyMetOwn, 0, 0},
		"nobody to ask": {feature.Declaration{}, nil, readyMetNothing, 0, 0},
	} {
		met, err := readyMet(t.Context(), repository, &test.declaration, nil, test.passed)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if met.Kind != test.kind || met.Tests != test.tests || met.Passed != test.runs {
			t.Errorf("%s: %s, %d of %d, want %s, %d of %d", name, met.Kind, met.Passed, met.Tests, test.kind, test.runs, test.tests)
		}
		if met.Changed != (test.runs > 0) {
			t.Errorf("%s: changed is %t, and the recorded tree is another one", name, met.Changed)
		}
	}
}

// VALIDATES: a recorded failure is no pass, and the last pass is kept.
// PREVENTS: a failed run counted as a pass.
func TestReadyPassesAreOnlyPasses(t *testing.T) {
	repository := t.TempDir()
	writeFixtureFile(t, filepath.Join(repository, filepath.FromSlash(readyRunsDirectory), "alpha.json"), `{"feature": "alpha", "runs": [], "interop": [
		{"scenario": "bgp/a", "date": "2026-12-01", "result": "pass"}, {"scenario": "bgp/a", "date": "2026-12-03", "result": "pass"},
		{"scenario": "bgp/b", "date": "2026-12-02", "result": "fail"}]}`)
	passed, err := readyPasses(repository)
	if err != nil {
		t.Fatal(err)
	}
	if len(passed) != 1 || passed["bgp/a"].Date != "2026-12-03" {
		t.Errorf("the passes are %v, want the one of bgp/a on 2026-12-03", passed)
	}
}

// VALIDATES: a proof line names tests that exist and that its feature names.
// PREVENTS: a sentence about what a deleted test proves.
func TestReadyProofRefused(t *testing.T) {
	repository := t.TempDir()
	const held = "bgp/first-frr"
	directory, err := readyScenario(held)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(repository, filepath.FromSlash(directory), "check.txt"), "check\n")
	declaration := &feature.Declaration{ID: "alpha", Interop: []string{held, "bgp/gone-frr"}}
	for name, test := range map[string]struct {
		declaration *feature.Declaration
		tests       []string
		want        string
	}{
		"good":            {declaration, []string{held}, ""},
		"no feature":      {nil, []string{held}, "no feature"},
		"no test":         {declaration, nil, "name the tests"},
		"test is gone":    {declaration, []string{"bgp/gone-frr"}, "bgp/gone-frr"},
		"suite is gone":   {declaration, []string{"gopher/a"}, "gopher/a"},
		"feature has not": {&feature.Declaration{ID: "alpha"}, []string{held}, held},
	} {
		proof := readyProof{Feature: "alpha", With: []string{"FRR"}, Tests: test.tests}
		checkReadyError(t, name, proof.check(repository, test.declaration), test.want)
	}
}

// VALIDATES: release work is counted by area and kind. Work for later is not.
// PREVENTS: work that moves to another area, or leaves the count, in silence.
func TestReadyWorkByArea(t *testing.T) {
	catalog := &releaseComponents{Release: []releaseComponent{{ID: "bgp", Title: "BGP (the core)"}, {ID: "bmp", Title: "Monitoring"}}}
	item := func(name, directory, bucket, area string) roadmap.Item {
		return roadmap.Item{Name: name, Path: "plan/" + directory + "/" + bucket + "/spec-" + name + ".md", Bucket: bucket, Subsystem: area}
	}
	page := &readyPage{}
	err := page.countWork(catalog, []roadmap.Item{
		item("one", "release", specpath.Fixes, "bgp"), item("two", "release", specpath.Validation, "bgp"),
		item("three", "release", specpath.Delivery, "bmp"), item("later", "post-release", specpath.Features, "bgp"),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []readyArea{{ID: "bgp", Name: "BGP", Left: 2, Fix: 1, Prove: 1}, {ID: "bmp", Name: "Monitoring", Left: 1, Ship: 1}}
	for index := range want {
		if page.Areas[index] != want[index] {
			t.Errorf("area %d is %+v, want %+v", index, page.Areas[index], want[index])
		}
	}
	if page.Left != 3 {
		t.Errorf("%d pieces of work are left, want 3", page.Left)
	}
	checkReadyError(t, "unknown kind", (&readyArea{}).add("gardening"), `"gardening"`)
}

// VALIDATES: the change of a month comes from the declarations in Git, and a
// note shows only in its month.
// PREVENTS: a wrong sentence from a history that is too short or cut.
func TestReadyHistory(t *testing.T) {
	repository := t.TempDir()
	declare := func(id, scope string) {
		gaps := ""
		if scope == "partial" {
			gaps = "| Scope gaps | a gap |\n"
		}
		writeFixtureFile(t, filepath.Join(repository, readyFeaturesDirectory, id+".md"), "# "+id+"\n\n## Meta\n\n| Field | Value |\n|---|---|\n| Name | "+id+
			" |\n| Kind | protocol |\n| Subsystem | bgp |\n| Scope | "+scope+" |\n"+gaps+"| Level | experimental |\n| Components | internal/a |\n\n## Description\n\nWords.\n")
	}
	commit := func(date string) {
		releaseFixtureGit(t, repository, date, "add", "-A")
		releaseFixtureGit(t, repository, date, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "features on "+date)
	}
	releaseFixtureGit(t, repository, "", "init", "-q", "--initial-branch=main")
	declare("alpha", "partial")
	writeFixtureFile(t, filepath.Join(repository, readyFeaturesDirectory, "old.md"), "# A form that nobody reads now\n")
	commit("2026-10-01")
	declare("alpha", "complete")
	declare("fresh", "complete")
	commit("2026-12-10")
	page := func() *readyPage {
		return &readyPage{Declared: 3, Items: []readyItem{{Key: "alpha"}, {Key: "fresh"}, {Key: "old"}}}
	}
	notes := []readyNote{{Date: "2026-12-01", Text: "in the month"}, {Date: "2026-10-01", Text: "before it"}}

	dated := page()
	if err := dated.addHistory(t.Context(), repository, time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC), notes); err != nil {
		t.Fatal(err)
	}
	if !dated.Dated {
		t.Fatal("the page has no history, and the repository holds it")
	}
	for index, want := range []string{"part", readyNew, ""} {
		if got := dated.Items[index].Before; got != want {
			t.Errorf("%s was %q a month ago, want %q", dated.Items[index].Key, got, want)
		}
	}
	if dated.Note != "in the month" {
		t.Errorf("the note is %q, want the one of this month", dated.Note)
	}

	shallow := filepath.Join(t.TempDir(), "shallow")
	releaseFixtureGit(t, repository, "", "clone", "-q", "--depth", "1", "file://"+repository, shallow)
	for name, test := range map[string]struct {
		repository string
		now        time.Time
	}{
		"shallow clone": {shallow, time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)},
		"too short":     {repository, time.Date(2026, time.October, 5, 12, 0, 0, 0, time.UTC)},
	} {
		silent := page()
		if err := silent.addHistory(t.Context(), test.repository, test.now, notes); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if silent.Dated || silent.Note != "" || silent.Items[0].Before != "" {
			t.Errorf("%s: the page says what changed, and nothing can tell it", name)
		}
	}
}

// VALIDATES: the real records, declarations and comparison make the page, and
// each need of a job finds its square.
// PREVENTS: a page that breaks when a declaration or a comparison row changes.
func TestReadyPageOfThisRepository(t *testing.T) {
	repository := repositoryRoot(t)
	paths := Paths{Repository: repository, Source: filepath.Join(repository, "website"), Output: t.TempDir()}
	slots, err := readyPreviewSlots(paths, "../../../")
	if err != nil {
		t.Fatal(err)
	}
	template, err := os.ReadFile(filepath.Join(paths.Source, previewSource, "ready.html"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fillPreview(string(template), "../../../", slots); err != nil {
		t.Fatal(err)
	}
	var page struct {
		Declared int
		Items    []struct{ K, S, U string }
		Jobs     []struct {
			ID    string
			Needs []struct{ K string }
		}
	}
	if err := json.Unmarshal([]byte(slots[1]), &page); err != nil {
		t.Fatal(err)
	}
	declarations, err := feature.Declared(repository)
	if err != nil {
		t.Fatal(err)
	}
	if page.Declared != len(declarations) {
		t.Errorf("the page counts %d features, and %d are declared", page.Declared, len(declarations))
	}
	known := map[string]bool{}
	for _, item := range page.Items {
		known[item.K] = true
		if item.S == "" || item.U == "" {
			t.Errorf("%q has the state %q and the link %q, want both", item.K, item.S, item.U)
		}
	}
	for _, job := range page.Jobs {
		for _, need := range job.Needs {
			if !known[need.K] {
				t.Errorf("job %s needs %q, which has no square", job.ID, need.K)
			}
		}
	}
}
