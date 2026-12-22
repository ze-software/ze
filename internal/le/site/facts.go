// Design: website/AI.md -- one snapshot carries every number the site publishes
// Detail: docpage.go resolves a {{ze:...}} prose token against it, home.go
// renders the proof strip from it, derived.go states it in llms.txt.
package site

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/rfc"
	sitefacts "github.com/ze-software/ze/internal/le/site/facts"
)

// repositoryFactsFile is the committed file `./le site facts update` writes.
//
// The numbers it states are counted over the tree a person is about to
// commit rather than over whatever a build found on disk, so the site build
// reads them here instead of walking the tree for them. That is the whole
// reason internal/le/site/facts exists.
const repositoryFactsFile = "repo-facts.json"

// repositoryFactKeys are the facts the committed file owes this snapshot,
// named by the path each one takes in the published file.
//
// The names are the same on both sides, so nothing is renamed on the way
// through and a reader can trace a published number to the committed one by
// its key alone.
var repositoryFactKeys = []string{
	"interop.scenario_dirs_raw",
	"interop.scenarios",
	"interop.targets",
	"repo.design_comments",
	"repo.detail_comments",
	"repo.go_packages",
	sitefacts.GoSourceLinesKey,
	sitefacts.GoTestLinesKey,
	sitefacts.GoVendorLinesKey,
}

// The one network reach a site build makes, and its bounds.
//
// The count is published on the site header, and it exists nowhere in this
// repository, so it cannot be derived from a tree. The reach is bounded, its
// failure is not fatal, and a build that cannot make it says in _sources that
// the number it published is a carried one.
const (
	githubStarsAPI     = "https://api.github.com/repos/ze-software/ze"
	githubStarsTimeout = 5 * time.Second
)

// The three things a build can say about the star count it published.
const (
	starsSourceLive    = githubStarsAPI
	starsSourceCarried = "carried from the previous artifact: " + githubStarsAPI + " could not be reached"
	starsSourceUnknown = "unknown: " + githubStarsAPI + " could not be reached and no previous artifact stated a count"
)

// inventoryMetric is the test-health metric carrying the volume counters, and
// the four counts this snapshot publishes out of it.
const (
	inventoryMetric   = "inventory"
	inventoryCountsIn = "counts"
	countUnitTests    = "test_funcs"
	countFuzzTargets  = "fuzz_funcs"
	countCIScenarios  = "ci_files"
	countEditorTests  = "et_files"
)

// siteFacts is data/site-facts.json: every number the site publishes about this
// repository, and where each one came from.
//
// ONE model, written by publishSiteFacts and read by llmsdata.go, docpage.go
// and home.go. Two models of one file drift apart, which is what phase 6 of
// spec-site-renderers-in-go removed for features.json and
// dependencies.json.
//
// The fields are declared in the alphabetical order of their JSON keys,
// because Go serializes a struct in declaration order and this file is
// published key-sorted. A person diffing two builds then reads a content
// change rather than a reordering.
type siteFacts struct {
	// Sources says where each published number came from, one entry for each
	// fact. Nothing reads it: it is here so a person meeting a number on a page
	// can find the producer behind it (ai/rules/evidence.md).
	Sources      map[string]string `json:"_sources"`
	BlogArticles int               `json:"blog_articles"`
	Changes      int               `json:"changes"`
	CLICommands  int               `json:"cli_commands"`
	// CLIGroupCommands counts the commands of each group the CLI reference
	// shows, keyed by the group's slug (cliGroupKey), so a group the catalog
	// gains reaches the snapshot with no edit here.
	CLIGroupCommands map[string]int   `json:"cli_group_commands"`
	CLIGroups        int              `json:"cli_groups"`
	ConfigSections   int              `json:"config_sections"`
	Dependencies     int              `json:"dependencies"`
	Equivalents      factsEquivalents `json:"equivalents"`
	Features         factsFeatures    `json:"features"`
	GeneratedAt      string           `json:"generated_at"`
	GitHubStars      int              `json:"github_stars"`
	// Health carries every figure the testing-health page prints, keyed by
	// the metric's own key, and HealthTrends each trend series' figures
	// (healthFacts). Maps, so a metric or a series the record gains reaches
	// the snapshot, and the page, with no edit here.
	Health       map[string]any `json:"health"`
	HealthTrends map[string]any `json:"health_trends"`
	Interop      factsInterop   `json:"interop"`
	// Plugins counts the runtime plugin registrations data/plugin-registry.json
	// holds, which llms.txt states.
	Plugins     int    `json:"plugin_registrations"`
	PublishedAt string `json:"published_at"`
	// Release is the newest published release the committed
	// website/data/github-releases.json states, null while it states none
	// (factsFromReleases). The build never reaches the forge for it.
	Release *factsRelease `json:"release"`
	Repo    factsRepo     `json:"repo"`
	RFC     factsRFC      `json:"rfc"`
	Tests   factsTests    `json:"tests"`
}

// factsEquivalents counts the vendor command map the command-equivalents page
// headlines. The live command count is not here: it is cli_commands, because
// the page has one row for each live command.
//
// Groups and Vendors are maps keyed by the names the vendor map and the catalog
// hold (equivalentGroupKey, vendorCoverageKey), so a vendor or a verb the data
// gains reaches the snapshot, and the page, with no edit here.
type factsEquivalents struct {
	Groups         map[string]factsEquivalentGroup `json:"groups"`
	MappingEntries int                             `json:"mapping_entries"`
	Reviewed       int                             `json:"reviewed"`
	VendorCLI      int                             `json:"vendor_cli"`
	VendorLines    int                             `json:"vendor_lines"`
	VendorOnly     int                             `json:"vendor_only"`
	Vendors        map[string]factsVendorCoverage  `json:"vendors"`
}

// factsEquivalentGroup counts one verb's table in the full command catalog of
// the command-equivalents page (countEquivalentGroup).
type factsEquivalentGroup struct {
	Equivalent int `json:"equivalent"`
	Reviewed   int `json:"reviewed"`
	Total      int `json:"total"`
}

// factsVendorCoverage counts one vendor's coverage card on the
// command-equivalents page (countVendorCoverage).
type factsVendorCoverage struct {
	Commands int `json:"commands"`
	Lines    int `json:"lines"`
}

// factsFeatures counts the shipped and experimental feature cards, in all and
// for each category.
//
// Categories is a map rather than a field for each category, so a category the
// feature data gains reaches the snapshot, and its token, with no edit here.
type factsFeatures struct {
	Categories       map[string]int `json:"categories"`
	CoreExperimental int            `json:"core_experimental"`
}

// factsInterop inventories authored scenarios, not assertions or passing runs.
// The suite and primary-area partitions describe the same visible population.
// Targets retains only the legacy main-suite Dockerfile-plus-FRR image counter.
type factsInterop struct {
	Protocols        map[string]int `json:"protocols"`
	ScenarioDirsRaw  int            `json:"scenario_dirs_raw"`
	Scenarios        int            `json:"scenarios"`
	ScenariosDisplay string         `json:"scenarios_display"`
	SuiteCount       int            `json:"suite_count"`
	Suites           map[string]int `json:"suites"`
	TargetDisplay    string         `json:"target_display"`
	Targets          int            `json:"targets"`
}

// factsRepo counts what the Go tree holds: packages, source, test and vendor lines,
// and the file headers that explain themselves.
type factsRepo struct {
	DesignComments        int    `json:"design_comments"`
	DesignCommentsDisplay string `json:"design_comments_display"`
	DetailComments        int    `json:"detail_comments"`
	DetailCommentsDisplay string `json:"detail_comments_display"`
	GoPackages            int    `json:"go_packages"`
	GoPackagesDisplay     string `json:"go_packages_display"`
	GoSourceLines         int    `json:"go_source_lines"`
	GoSourceLinesDisplay  string `json:"go_source_lines_display"`
	GoTestLines           int    `json:"go_test_lines"`
	GoTestLinesDisplay    string `json:"go_test_lines_display"`
	GoVendorLines         int    `json:"go_vendor_lines"`
	GoVendorLinesDisplay  string `json:"go_vendor_lines_display"`
}

// factsRFC counts the RFC requirement ledger: every requirement, the summaries
// they were extracted from, the MUST-level ones, and the MUST-level ones an
// enrolled RFC makes `./le rfc check` gate.
//
// Proven, MustKept, MustBuilt, MustNotBuilt, Implemented, NotWalked, Inspected,
// ProvenPercent and ProvenBuiltPercent are the published section counts, and
// every one of them is a field of, or a percentage rendered by, the
// ImplementedSections
// `internal/le/rfc.ImplementedSectionsOf` returns: the proven MUST rows
// (`MustSections.Proven`, Ze proven plus OS verified) over the MUST rows Ze and
// the OS owe (`MustSections.Kept`: Ze proven, OS verified, proof pending, OS
// testing gap, exclusion unchecked, not assessed and not built) in the walked
// RFCs Ze implements. ProvenBuiltPercent is the same proven rows over only the
// MUST rows of what Ze builds (`MustSections.Built`: Kept less the not built
// rows), so the home page states both shares and what each counts (owner,
// 2026-11-23). Nothing here computes a numerator or a
// denominator of its own: the home page and /quality/health/ answer one
// question with one number because both read that producer, and
// /quality/rfc-compliance/ draws the same per-RFC sections (owner directive,
// 2026-09-01).
//
// Every figure here is printed EXACTLY, with no rounding, because `./le rfc
// check` compares the same numbers. A rounded figure would put the site out of
// agreement with its own gate.
type factsRFC struct {
	Bars                map[string]homeRFCBucket `json:"bars"`
	Enrolled            int                      `json:"enrolled"`
	EnrolledDisplay     string                   `json:"enrolled_display"`
	GatedMust           int                      `json:"gated_must"`
	GatedMustDisplay    string                   `json:"gated_must_display"`
	Implemented         int                      `json:"implemented"`
	ImplementedDisplay  string                   `json:"implemented_display"`
	Inspected           int                      `json:"inspected"`
	InspectedDisplay    string                   `json:"inspected_display"`
	Must                int                      `json:"must"`
	MustBuilt           int                      `json:"must_built"`
	MustBuiltDisplay    string                   `json:"must_built_display"`
	MustDisplay         string                   `json:"must_display"`
	MustKept            int                      `json:"must_kept"`
	MustKeptDisplay     string                   `json:"must_kept_display"`
	MustNotBuilt        int                      `json:"must_not_built"`
	MustNotBuiltDisplay string                   `json:"must_not_built_display"`
	NotWalked           int                      `json:"not_walked"`
	NotWalkedDisplay    string                   `json:"not_walked_display"`
	Proven              int                      `json:"proven"`
	ProvenBuiltPercent  string                   `json:"proven_built_percent"`
	ProvenDisplay       string                   `json:"proven_display"`
	ProvenPercent       string                   `json:"proven_percent"`
	ReportURL           string                   `json:"report_url"`
	Requirements        int                      `json:"requirements"`
	RequirementsDisplay string                   `json:"requirements_display"`
	Summaries           int                      `json:"summaries"`
	SummariesDisplay    string                   `json:"summaries_display"`
}

// factsTests counts the four test populations the homepage proof strip shows.
type factsTests struct {
	E2E           int    `json:"e2e"`
	E2EDisplay    string `json:"e2e_display"`
	Editor        int    `json:"editor"`
	EditorDisplay string `json:"editor_display"`
	Fuzz          int    `json:"fuzz"`
	FuzzDisplay   string `json:"fuzz_display"`
	Unit          int    `json:"unit"`
	UnitDisplay   string `json:"unit_display"`
}

// liveSiteFacts answers the numbers a build publishes about the checkout it
// read.
//
// It is a variable for the reason liveCommandCatalog is: a build over a
// synthetic tree has no RFC ledger, no test-health record and no committed
// repository facts, so a test that is not about the snapshot states one rather
// than laying down four inputs it does not care about.
var liveSiteFacts = deriveSiteFacts

// liveRFCLedger answers the RFC requirement ledger this checkout carries.
//
// It is a variable so a test can state a ledger, the way liveTestHealth lets a
// test state a health record. A synthetic checkout carries no standards/rfc/short tree,
// and a test held against the real one would move with every requirement
// somebody extracts.
var liveRFCLedger = func(paths Paths) (rfc.Collected, error) {
	corpus, err := paths.readRFCCorpus()
	if err != nil {
		return rfc.Collected{}, err
	}
	return corpus.derived(), nil
}

// liveStemFigures answers the verified-record figures of the RFCs in one
// checkout, the figures the published proof share is summed from.
//
// It is a variable for the reason liveRFCLedger is: a synthetic checkout
// carries no discrimination records or extraction sign-offs to derive them
// from, so a test states the figures beside the ledger it states.
var liveStemFigures = func(paths Paths) (map[string]rfc.StemFigures, error) {
	corpus, err := paths.readRFCCorpus()
	if err != nil {
		return nil, err
	}
	return corpus.figures, nil
}

// liveGitHubStars answers the star count the project's forge holds.
//
// It is a variable so a test can state an answer or a failure, the way
// liveCommandCatalog lets a test state a catalog. A test that reached the
// network would publish a different number on every run.
var liveGitHubStars = fetchGitHubStars

// publishSiteFacts writes data/site-facts.json into the artifact.
//
// It runs in refreshNativeSurfaces rather than as a producer, for the reason
// publishPluginRegistry does: three surfaces read this file, and a producer
// runs in registration order, so an input a producer writes cannot be an input
// another producer reads.
//
// It runs AFTER the command catalog and the configuration tree, because it
// counts both.
func publishSiteFacts(paths Paths) error {
	facts, err := liveSiteFacts(paths)
	if err != nil {
		return err
	}
	content, err := renderSiteFacts(&facts)
	if err != nil {
		return err
	}
	// The output was seeded from the previous artifact, so it still holds the
	// facts that artifact published. When the facts differ only in the build
	// time, the previous file is kept whole, for the reason
	// carryPublicationStamps keeps a page's stamp: a build over an unchanged
	// tree must change no byte (AC-14), and a new time over the same facts
	// states a publication that published nothing new.
	if previous, carried := previousFactsAt(paths.Output, &facts); carried {
		content = previous
	}
	return writeNamedArtifact(paths.Output, factsFile, content)
}

// renderSiteFacts answers the published form of the facts snapshot.
func renderSiteFacts(facts *siteFacts) (string, error) {
	content, err := json.MarshalIndent(facts, "", "  ")
	if err != nil {
		return "", fmt.Errorf("render %s: %w", factsFile, err)
	}
	return string(content) + "\n", nil
}

// previousFactsAt answers the facts file the previous artifact published, and
// whether it states exactly these facts at an earlier build time. Any other
// difference, or an absent or unreadable previous file, answers false, so the
// new facts are published.
func previousFactsAt(output string, facts *siteFacts) (string, bool) {
	content, err := os.ReadFile(filepath.Join(output, filepath.FromSlash(factsFile))) //nolint:gosec // a site build reads the artifact it was pointed at
	if err != nil {
		return "", false
	}
	var previous siteFacts
	if err := json.Unmarshal(content, &previous); err != nil {
		return "", false
	}
	restamp := *facts
	restamp.GeneratedAt, restamp.PublishedAt = previous.GeneratedAt, previous.PublishedAt
	restamped, err := renderSiteFacts(&restamp)
	if err != nil {
		return "", false
	}
	if restamped != string(content) {
		return "", false
	}
	return restamped, true
}

// deriveSiteFacts answers every published number from this checkout.
//
// A number the tree cannot answer stops the build by name. The retired renderer
// warned and published a zero, and a zero on a page reads as a measurement
// rather than as an absent one: "0 unit tests" is a claim, and it is false.
// The star count is the one exception and it says so in _sources, because it is
// the one figure this repository does not hold.
func deriveSiteFacts(paths Paths) (siteFacts, error) {
	published := buildClock().UTC()
	facts := siteFacts{
		GeneratedAt: published.Format(time.DateOnly),
		PublishedAt: published.Format(time.RFC3339),
		Sources:     map[string]string{},
	}

	if err := factsFromRepositoryFile(paths.Source, &facts); err != nil {
		return siteFacts{}, err
	}
	if err := factsFromTestHealth(paths, &facts); err != nil {
		return siteFacts{}, err
	}
	if err := factsFromRFCLedger(paths, &facts); err != nil {
		return siteFacts{}, err
	}
	if err := factsFromSiteData(paths, &facts); err != nil {
		return siteFacts{}, err
	}
	if err := factsFromReleases(paths.Source, &facts); err != nil {
		return siteFacts{}, err
	}

	stars, source := githubStars(paths.Output)
	facts.GitHubStars = stars
	facts.Sources["github_stars"] = source
	return facts, nil
}

// factsFromRepositoryFile reads the numbers the committed repository facts
// state, and refuses one the file does not carry.
//
// The refusal names `./le site facts update` because that action is the fix: a
// key missing here means the committed file predates the fact, not that the
// tree has none.
func factsFromRepositoryFile(source string, facts *siteFacts) error {
	var committed struct {
		Facts map[string]struct {
			Value  int    `json:"value"`
			Source string `json:"source"`
		} `json:"facts"`
	}
	var content json.RawMessage
	if err := readSourceJSON(source, repositoryFactsFile, &content); err != nil {
		return err
	}
	if err := json.Unmarshal(content, &committed); err != nil {
		return fmt.Errorf("read website/data/%s: %w", repositoryFactsFile, err)
	}
	for _, key := range repositoryFactKeys {
		if _, stated := committed.Facts[key]; !stated {
			return fmt.Errorf("website/data/%s states no %s; run `./le site facts update`", repositoryFactsFile, key)
		}
		facts.Sources[key] = "website/data/" + repositoryFactsFile + ": " + committed.Facts[key].Source
	}
	// Check the new measurements through pointers so a missing or null value
	// cannot masquerade as a measured zero. Existing facts retain their decoder
	// semantics; both views use the same bytes from one filesystem read.
	var measurements struct {
		Facts map[string]struct {
			Value *int `json:"value"`
		} `json:"facts"`
	}
	if err := json.Unmarshal(content, &measurements); err != nil {
		return fmt.Errorf("read website/data/%s measurements: %w", repositoryFactsFile, err)
	}
	for _, key := range []string{sitefacts.GoSourceLinesKey, sitefacts.GoTestLinesKey, sitefacts.GoVendorLinesKey} {
		if measurements.Facts[key].Value == nil {
			return fmt.Errorf("website/data/%s states no numeric value for %s; run `./le site facts update`", repositoryFactsFile, key)
		}
		if *measurements.Facts[key].Value < 0 {
			return fmt.Errorf("website/data/%s states negative %s; run `./le site facts update`", repositoryFactsFile, key)
		}
	}

	facts.Interop.ScenarioDirsRaw = committed.Facts["interop.scenario_dirs_raw"].Value
	facts.Interop.Scenarios = committed.Facts["interop.scenarios"].Value
	facts.Interop.ScenariosDisplay = displayCount(facts.Interop.Scenarios)
	facts.Interop.Targets = committed.Facts["interop.targets"].Value
	facts.Interop.TargetDisplay = displayCount(facts.Interop.Targets)
	// The same committed bytes MUST supply the full scenario partitions; the
	// inventory reader must not replace these recorded values with a tree walk.
	if err := factsFromInteropInventory(content, facts); err != nil {
		return err
	}

	facts.Repo.DesignComments = committed.Facts["repo.design_comments"].Value
	facts.Repo.DesignCommentsDisplay = displayCount(facts.Repo.DesignComments)
	facts.Repo.DetailComments = committed.Facts["repo.detail_comments"].Value
	facts.Repo.DetailCommentsDisplay = displayCount(facts.Repo.DetailComments)
	facts.Repo.GoPackages = committed.Facts["repo.go_packages"].Value
	facts.Repo.GoPackagesDisplay = displayCount(facts.Repo.GoPackages)
	facts.Repo.GoSourceLines = committed.Facts[sitefacts.GoSourceLinesKey].Value
	facts.Repo.GoSourceLinesDisplay = sitefacts.FormatGoLines(facts.Repo.GoSourceLines)
	facts.Repo.GoTestLines = committed.Facts[sitefacts.GoTestLinesKey].Value
	facts.Repo.GoTestLinesDisplay = sitefacts.FormatGoLines(facts.Repo.GoTestLines)
	facts.Repo.GoVendorLines = committed.Facts[sitefacts.GoVendorLinesKey].Value
	facts.Repo.GoVendorLinesDisplay = sitefacts.FormatGoLines(facts.Repo.GoVendorLines)
	return nil
}

// factsFromTestHealth reads the four test counts, and every figure the
// testing-health page prints (healthFacts), from the SAME producer that page
// reads.
//
// One counter, so the two pages cannot disagree about how many tests ze has.
// The retired build had two counters over one tree and they differed by 30 the
// moment both existed; reading test/health/latest.json here instead would bring
// that back, because health.go reads the tree while the committed snapshot is
// refreshed by hand.
func factsFromTestHealth(paths Paths, facts *siteFacts) error {
	rendered, err := paths.readTestHealth()
	if err != nil {
		return err
	}
	record, err := parseHealthRecord(rendered.Record)
	if err != nil {
		return err
	}
	counts, err := inventoryCounts(record)
	if err != nil {
		return err
	}
	facts.Tests.Unit = counts[countUnitTests]
	facts.Tests.UnitDisplay = displayCount(facts.Tests.Unit)
	facts.Tests.Fuzz = counts[countFuzzTargets]
	facts.Tests.FuzzDisplay = displayCount(facts.Tests.Fuzz)
	facts.Tests.E2E = counts[countCIScenarios]
	facts.Tests.E2EDisplay = displayCount(facts.Tests.E2E)
	facts.Tests.Editor = counts[countEditorTests]
	facts.Tests.EditorDisplay = displayCount(facts.Tests.Editor)
	facts.Sources["tests"] = "internal/le/test/health.Render, over the tree this build read"
	facts.Health, facts.HealthTrends, err = healthFacts(record)
	if err != nil {
		return err
	}
	facts.Sources[healthSection] = "internal/le/test/health.Render, every figure /quality/health/ prints"
	facts.Sources[healthTrendsSection] = "internal/le/test/health.Render, every trend figure /quality/health/ prints"
	return nil
}

// inventoryCounts answers the four volume counters the test-health record's
// inventory metric carries.
//
// A count the metric does not state is refused by name rather than read as
// zero: the metric is generated, so an absent key means the generator changed
// and this snapshot has to change with it.
func inventoryCounts(record healthRecord) (map[string]int, error) {
	wanted := []string{countUnitTests, countFuzzTargets, countCIScenarios, countEditorTests}
	for _, metric := range record.Metrics {
		if metric.text("key") != inventoryMetric {
			continue
		}
		stated, isObject := metric[inventoryCountsIn].(map[string]any)
		if !isObject {
			return nil, fmt.Errorf("the test-health %s metric states no %s object", inventoryMetric, inventoryCountsIn)
		}
		counts := make(map[string]int, len(wanted))
		for _, name := range wanted {
			value, ok := jsonInt(stated[name])
			if !ok {
				return nil, fmt.Errorf("the test-health %s metric states no %s count", inventoryMetric, name)
			}
			counts[name] = value
		}
		return counts, nil
	}
	return nil, fmt.Errorf("the test-health record has no %s metric, so the published test counts would be zero", inventoryMetric)
}

// jsonInt answers a whole number a JSON decoder read, whichever of its two
// number shapes it used. parseHealthRecord decodes with UseNumber, so the
// values arrive as json.Number; a record built by a test may hold float64.
func jsonInt(value any) (int, bool) {
	switch typed := value.(type) {
	case json.Number:
		whole, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(whole), true
	case float64:
		return int(typed), true
	}
	return 0, false
}

// factsFromRFCLedger counts the requirement ledger from the gate's own parse.
//
// The figures are the ones ai/RFC-REQUIREMENTS.md prints in its summary line,
// and they are derived here from the same rfc.Collect that generates that line
// rather than parsed back out of the generated text (ai/rules/evidence.md: read
// the producer).
//
// The section counts are not computed here at all. rfc.ImplementedSectionsOf
// answers them, and its MustInspected is what GatedMust states: the count this function walked
// the requirements for until 2026-09-02 was a second declaration of the same
// fact, and two counters over one population are a future disagreement with
// nothing to arbitrate it (ai/rules/principles.md).
//
// The sections are summed from rfc.StemFiguresOf, the verified-record figures,
// on every surface that states them, so none can answer a different number.
func factsFromRFCLedger(paths Paths, facts *siteFacts) error {
	collected, err := liveRFCLedger(paths)
	if err != nil {
		return err
	}
	if len(collected.Requirements) == 0 {
		return fmt.Errorf("the RFC ledger states no requirement, so the published RFC counts would be zero")
	}
	figures, err := liveStemFigures(paths)
	if err != nil {
		return err
	}
	sections, err := rfc.ImplementedSectionsOf(collected.Metas, figures)
	if err != nil {
		return err
	}
	summaries := map[string]bool{}
	for _, requirement := range collected.Requirements {
		summaries[requirement.RFC] = true
		if requirement.Gated() {
			facts.RFC.Must++
		}
	}
	facts.RFC.Requirements = len(collected.Requirements)
	facts.RFC.Summaries = len(summaries)
	facts.RFC.Enrolled = len(collected.Enrolled)
	facts.RFC.GatedMust = sections.MustInspected
	facts.RFC.Inspected = sections.Inspected
	facts.RFC.Implemented = sections.RFCs
	facts.RFC.NotWalked = sections.NotWalked
	facts.RFC.MustKept = sections.Sections.Must.Kept
	facts.RFC.Proven = sections.Sections.Must.Proven()
	facts.RFC.ProvenPercent = sections.ProvenPercent()
	facts.RFC.MustBuilt = sections.Sections.Must.Built()
	facts.RFC.MustNotBuilt = sections.Sections.Must.NotBuilt
	facts.RFC.ProvenBuiltPercent, err = sections.ProvenBuiltPercent()
	if err != nil {
		return err
	}
	facts.RFC.Bars = homeRFCBuckets(&sections.Sections.Must)
	facts.RFC.ReportURL = homeRFCReportURL(collected.Metas)

	facts.RFC.EnrolledDisplay = groupThousands(facts.RFC.Enrolled)
	facts.RFC.GatedMustDisplay = groupThousands(facts.RFC.GatedMust)
	facts.RFC.ImplementedDisplay = groupThousands(facts.RFC.Implemented)
	facts.RFC.InspectedDisplay = groupThousands(facts.RFC.Inspected)
	facts.RFC.MustDisplay = groupThousands(facts.RFC.Must)
	facts.RFC.MustBuiltDisplay = groupThousands(facts.RFC.MustBuilt)
	facts.RFC.MustKeptDisplay = groupThousands(facts.RFC.MustKept)
	facts.RFC.MustNotBuiltDisplay = groupThousands(facts.RFC.MustNotBuilt)
	facts.RFC.NotWalkedDisplay = groupThousands(facts.RFC.NotWalked)
	facts.RFC.ProvenDisplay = groupThousands(facts.RFC.Proven)
	facts.RFC.RequirementsDisplay = groupThousands(facts.RFC.Requirements)
	facts.RFC.SummariesDisplay = groupThousands(facts.RFC.Summaries)
	// standards/rfc/enrolled.txt was named here until 2026-09-01 and Collect had stopped
	// reading it: enrolment is declared in each summary's `## Meta` table and
	// that file is GENERATED from the same tables. A published _sources string
	// naming an input its producer does not read is a false provenance claim in
	// machine-readable data, which is worse than a stale comment
	// (independent review; ai/rules/principles.md).
	facts.Sources["rfc"] = "internal/le/rfc.Collect, over standards/rfc/short/*.md"
	facts.Sources["rfc.proven"] = "internal/le/rfc.ImplementedSectionsOf, the one producer of " +
		"mandatory requirements proven, by Ze's tests or as OS verified (a layer under Ze performs the " +
		"requirement and a test sees it happen on the state Ze installs for it), divided by mandatory " +
		"requirements Ze or the OS must meet, " +
		"for implemented RFCs whose requirement lists have been reviewed"
	facts.Sources["rfc.proven_built"] = "internal/le/rfc.ImplementedSectionsOf, the same proven " +
		"mandatory requirements divided by only those of what Ze builds: the mandatory requirements Ze or " +
		"the OS must meet, less the ones for parts of an RFC Ze does not build yet"
	return nil
}

// factsFromSiteData counts what the site's own sources and this build's own
// artifact hold: the feature cards, the articles, the weeks, the dependencies,
// the commands and the configuration sections.
func factsFromSiteData(paths Paths, facts *siteFacts) error {
	// The count is the cards loadFeatureData kept: each one backed by the
	// declarations it names, and placed by the state they derive. It refuses
	// a zero count itself, so no reader can publish one.
	features, err := loadFeatureData(paths)
	if err != nil {
		return err
	}
	facts.Features = catalogCounts(features)
	facts.Sources["features"] = "website/" + featuresFile

	articles, err := countMarkdownSources(paths.Source, blogSourceDirectory)
	if err != nil {
		return err
	}
	facts.BlogArticles = articles
	facts.Sources["blog_articles"] = "website/" + blogSourceDirectory

	weeks, err := countMarkdownSources(paths.Source, changesSourceDirectory)
	if err != nil {
		return err
	}
	facts.Changes = weeks
	facts.Sources["changes"] = "website/" + changesSourceDirectory

	versions, err := directModuleVersions(filepath.Join(paths.Repository, goModuleFile))
	if err != nil {
		return err
	}
	if len(versions) == 0 {
		return fmt.Errorf("%s requires no module directly, so the published dependency count would be zero", goModuleFile)
	}
	facts.Dependencies = len(versions)
	facts.Sources["dependencies"] = goModuleFile + ", the direct requirements only"

	if err := factsFromCommandSurfaces(paths.Output, facts); err != nil {
		return err
	}

	var plugins []registryPlugin
	if err := readArtifactJSON(paths.Output, pluginFile, &plugins); err != nil {
		return err
	}
	facts.Plugins = len(plugins)
	facts.Sources["plugin_registrations"] = pluginFile + ", published by this build from the runtime registry"

	_, tree, err := readConfigTree(paths.Output)
	if err != nil {
		return err
	}
	facts.ConfigSections = len(tree)
	facts.Sources["config_sections"] = configTreeFile + ", published by this build from the live schema"
	return nil
}

// factsFromCommandSurfaces counts the command catalog and the vendor command
// map this build published: the commands, the groups the CLI reference shows
// them in and each group's commands, the vendor map's headline populations,
// each vendor's coverage card, and each verb table of the equivalents catalog.
//
// The groups and the map's populations are counted by the functions the two
// pages render with (groupCommands, equivalentMapping.rows,
// countEquivalentRows, countVendorCoverage, groupEquivalentRows,
// countEquivalentGroup), so a page and its snapshot value cannot count two
// different populations under one name.
//
// The vendor map is a tracked source the build staged into the output
// (stageSources) before refreshNativeSurfaces runs, so this reads the same
// copy the command-equivalents page reads.
func factsFromCommandSurfaces(output string, facts *siteFacts) error {
	commands, err := loadCommandCatalog(output)
	if err != nil {
		return err
	}
	facts.CLICommands = len(commands)
	facts.Sources["cli_commands"] = catalogFile + ", published by this build from the live binary"
	groups := groupCommands(commands)
	facts.CLIGroups = len(groups)
	facts.Sources["cli_groups"] = catalogFile + ", grouped the way /reference/cli/ shows it"
	facts.CLIGroupCommands = make(map[string]int, len(groups))
	for index := range groups {
		segment, err := factKeySegment(commandSlug(groups[index].Label), "command group "+groups[index].Label)
		if err != nil {
			return err
		}
		if _, taken := facts.CLIGroupCommands[segment]; taken {
			return fmt.Errorf("two command groups publish under the snapshot key %s: rename one", cliGroupKey(groups[index].Label))
		}
		facts.CLIGroupCommands[segment] = len(groups[index].Commands)
	}
	facts.Sources["cli_group_commands"] = catalogFile + ", one count for each group /reference/cli/ lists"

	mapping, err := loadEquivalentMapping(output)
	if err != nil {
		return err
	}
	rows, vendorOnly := mapping.rows(commands)
	vendors := mapping.vendorIDs()
	reviewed, vendorCLI := countEquivalentRows(rows, vendors)
	facts.Equivalents = factsEquivalents{
		Groups:         map[string]factsEquivalentGroup{},
		MappingEntries: len(mapping.Entries),
		Reviewed:       reviewed,
		VendorCLI:      vendorCLI,
		VendorOnly:     len(vendorOnly),
		Vendors:        make(map[string]factsVendorCoverage, len(vendors)),
	}
	for _, vendor := range vendors {
		segment, err := factKeySegment(vendor, "vendor "+vendor+" of "+equivalentsFile)
		if err != nil {
			return err
		}
		mapped, lines := countVendorCoverage(rows, vendor)
		facts.Equivalents.Vendors[segment] = factsVendorCoverage{Commands: mapped, Lines: lines}
		facts.Equivalents.VendorLines += lines
	}
	for _, group := range groupEquivalentRows(rows) {
		segment, err := factKeySegment(commandSlug(group.Label), "command group "+group.Label)
		if err != nil {
			return err
		}
		if _, taken := facts.Equivalents.Groups[segment]; taken {
			return fmt.Errorf("two command groups publish under the snapshot key %s: rename one",
				equivalentGroupKey(group.Label, "total"))
		}
		equivalent, groupReviewed := countEquivalentGroup(group, vendors)
		facts.Equivalents.Groups[segment] = factsEquivalentGroup{
			Equivalent: equivalent, Reviewed: groupReviewed, Total: len(group.Rows),
		}
	}
	facts.Sources["equivalents"] = equivalentsFile + " over " + catalogFile
	return nil
}

// factKeySegment answers one name from the site's data as one segment of a
// dotted snapshot key. A name that is empty or holds a dot cannot be one,
// because a dotted key would then name a different value, so it is refused by
// what it names rather than published under a key no page can read.
func factKeySegment(name, what string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("%s has no name a snapshot key can carry", what)
	}
	if strings.Contains(name, ".") {
		return "", fmt.Errorf("%s holds a dot, so no snapshot key can name it: rename it without one", what)
	}
	return name, nil
}

func catalogCounts(features featureData) factsFeatures {
	return factsFeatures{
		Categories:       featureCategoryCounts(features),
		CoreExperimental: len(features.Cards),
	}
}

// A catalog preview owns only the feature counts. Keep all other facts,
// including publication times and fields from a different build, verbatim
// as JSON values. No live repository, daemon or remote data is needed.
func refreshFeatureFacts(output string, features featureData) error {
	var snapshot map[string]json.RawMessage
	if err := readArtifactJSON(output, factsFile, &snapshot); err != nil {
		return err
	}
	if _, ok := snapshot["features"]; !ok {
		return fmt.Errorf("published %s has no feature counts", factsFile)
	}
	counts, err := json.Marshal(catalogCounts(features))
	if err != nil {
		return fmt.Errorf("render feature counts: %w", err)
	}
	snapshot["features"] = counts
	content, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("render %s: %w", factsFile, err)
	}
	return writeNamedArtifact(output, factsFile, string(content)+"\n")
}

// featureCategoryCounts counts the cards of each category the features page
// shows, a category no card carries included, so its button states a zero
// rather than naming a key the snapshot lacks.
func featureCategoryCounts(features featureData) map[string]int {
	counts := make(map[string]int, len(legendCategories))
	for _, category := range legendCategories {
		counts[category] = 0
	}
	for index := range features.Cards {
		counts[features.Cards[index].Category]++
	}
	return counts
}

// countMarkdownSources counts the Markdown files one source directory holds.
//
// A directory with none is refused: the site publishes an index over each of
// these two, so an empty one is a checkout the build cannot describe rather
// than a count of zero.
func countMarkdownSources(source, directory string) (int, error) {
	entries, err := os.ReadDir(filepath.Join(source, filepath.FromSlash(directory)))
	if err != nil {
		return 0, err
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), markdownExtension) {
			count++
		}
	}
	if count == 0 {
		return 0, fmt.Errorf("no Markdown source in website/%s, so its published count would be zero", directory)
	}
	return count, nil
}

// githubStars answers the star count this build publishes and the sentence
// _sources states about it.
//
// The fetch is bounded and its failure is not fatal, so a build with no network
// still finishes. It publishes the number the previous artifact published, or
// zero when there is no previous artifact to carry one from, and the sentence
// says which: a carried number is not a measurement of today, and a reader of
// the file has to be able to tell the two apart.
func githubStars(output string) (int, string) {
	stars, err := liveGitHubStars()
	if err == nil {
		return stars, starsSourceLive
	}
	carried, published := previousStarCount(output)
	if !published {
		return 0, starsSourceUnknown
	}
	return carried, starsSourceCarried
}

// fetchGitHubStars reads the star count from the project's forge.
func fetchGitHubStars() (int, error) {
	// The context is the ONE bound on this call, and it covers the body read as
	// well as the connection. A Timeout on the client beside it would be a
	// second statement of one limit, and the two would disagree the day
	// somebody changed one.
	ctx, cancel := context.WithTimeout(context.Background(), githubStarsTimeout)
	defer cancel()

	client := http.Client{}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, githubStarsAPI, http.NoBody)
	if err != nil {
		return 0, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "ze-site-build")
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close() //nolint:errcheck // the body is drained below and a close error cannot change the answer
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%s answered %s", githubStarsAPI, response.Status)
	}
	// The repository record is a few kilobytes. The bound is stated because
	// nothing on the other side of a socket is obliged to stop
	// (docs/contributing/ze-go-style.md, "A limit on everything").
	const bodyMax = 1 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, bodyMax))
	if err != nil {
		return 0, err
	}
	var record struct {
		Stars *int `json:"stargazers_count"`
	}
	if err := json.Unmarshal(body, &record); err != nil {
		return 0, fmt.Errorf("read what %s answered: %w", githubStarsAPI, err)
	}
	if record.Stars == nil {
		return 0, fmt.Errorf("%s stated no stargazers_count", githubStarsAPI)
	}
	return *record.Stars, nil
}

// previousStarCount answers the star count the previous artifact published, and
// whether it published one at all.
//
// An artifact with no snapshot, or one whose snapshot cannot be read, has
// published no count. The absence is answered rather than defaulted, so the
// caller can say "unknown" instead of inventing a number no tree holds.
func previousStarCount(output string) (int, bool) {
	content, err := os.ReadFile(filepath.Join(output, filepath.FromSlash(factsFile))) //nolint:gosec // a site build reads the artifact it was pointed at
	if err != nil {
		return 0, false
	}
	var previous struct {
		Stars *int `json:"github_stars"`
	}
	if err := json.Unmarshal(content, &previous); err != nil || previous.Stars == nil {
		return 0, false
	}
	return *previous.Stars, true
}

// displayCount rounds a count down to one tenth of its own magnitude and marks
// a rounded answer with a plus.
//
// A magnitude's last digits answer nothing and they rewrite every page carrying
// the number on every build, which is why the published figure is rounded and
// the exact one sits beside it under its own key. 23,718 unit tests publishes
// as "23,700+", 166 editor tests as "160+", and 78 fuzz targets exactly,
// because a count below a hundred is already at its own precision.
func displayCount(count int) string {
	step := 1
	switch {
	case count < 100:
		step = 1
	case count < 1000:
		step = 10
	default:
		// The step is one tenth of the count's own thousands group: a
		// five-digit count rounds to hundreds, an eight-digit one to hundreds
		// of thousands. The loop is bounded by the digit count of an int.
		for range 3*((len(strconv.Itoa(count))-1)/3) - 1 {
			step *= 10
		}
	}
	rounded := (count / step) * step
	if rounded == count {
		return groupThousands(rounded)
	}
	return groupThousands(rounded) + "+"
}
