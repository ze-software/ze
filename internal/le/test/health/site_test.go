package testhealth

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/rfc"
)

// VALIDATES: Render answers both generated artifacts for one checkout, and the
// vocabulary a second renderer needs to read them, while writing neither file.
//
// The website publishes quality/health/ from this package rather than from the
// committed snapshot, so the accessors have to describe the record Render
// answers: a question key no accessor names would render a metric under no
// heading, and a status no accessor names would sort it as calm. The method is
// to read the checkout once and hold every answer against the record.
func TestRenderAnswersTheArtifactsAndTheVocabularyThatReadsThem(t *testing.T) {
	root := checkoutRoot(t)
	pageBefore := readIfPresent(t, filepath.Join(root, filepath.FromSlash(Page)))
	latestBefore := readIfPresent(t, filepath.Join(root, filepath.FromSlash(Latest)))

	rendered, err := Render(root, nil)
	if err != nil {
		t.Fatalf("render the site artifacts: %v", err)
	}

	var record struct {
		Metrics []map[string]any `json:"metrics"`
		History []map[string]any `json:"history"`
	}
	if err := json.Unmarshal([]byte(rendered.Record), &record); err != nil {
		t.Fatalf("the record is not JSON: %v", err)
	}
	if len(record.Metrics) == 0 {
		t.Fatal("the record carries no metric, so the published page would be empty")
	}
	if !strings.HasPrefix(rendered.Page, "# Testing Health") {
		t.Errorf("the page opens with %.20q, want the Testing Health heading", rendered.Page)
	}

	asked := map[string]bool{}
	for _, question := range Questions() {
		asked[question.Key] = true
	}
	known := map[string]bool{}
	for _, status := range Statuses() {
		known[status] = true
	}
	for _, metric := range record.Metrics {
		if !asked[jsonText(metric["question"])] {
			t.Errorf("metric %q asks %q, which Questions() does not name",
				jsonText(metric["key"]), jsonText(metric["question"]))
		}
		if !known[jsonText(metric["status"])] {
			t.Errorf("metric %q is %q, which Statuses() does not name",
				jsonText(metric["key"]), jsonText(metric["status"]))
		}
	}
	if first := Statuses()[0]; first != statusUnknown {
		t.Errorf("Statuses() opens with %q, want %q: a number nobody is computing outranks a bad one",
			first, statusUnknown)
	}
	for _, series := range TrendSeries() {
		if len(record.History) == 0 {
			break
		}
		if _, held := record.History[0][series.Key]; !held {
			t.Errorf("trend series %q is in no history sample", series.Key)
		}
	}

	if readIfPresent(t, filepath.Join(root, filepath.FromSlash(Page))) != pageBefore {
		t.Errorf("Render rewrote %s; it answers the artifacts and writes neither", Page)
	}
	if readIfPresent(t, filepath.Join(root, filepath.FromSlash(Latest))) != latestBefore {
		t.Errorf("Render rewrote %s; it answers the artifacts and writes neither", Latest)
	}
}

// VALIDATES: Render answers the same record and page over a corpus its caller
// already read as it does over the corpus it reads itself.
// PREVENTS: the website publishing RFC figures that `./le test health update`
// would not write for the same tree.
//
// The method is one committed fixture checkout with one proven MUST row and one
// gap, rendered both ways. The caller's corpus is read as a site build reads it
// (internal/le/site, collectRFCCorpus): rfc.Collect, then rfc.StemFiguresOf over
// a render input that gets rows of its own.
func TestRenderAnswersTheSameOverACorpusAlreadyRead(t *testing.T) {
	root := healthFixtureCheckout(t)

	own, err := Render(root, nil)
	if err != nil {
		t.Fatalf("render over the tree's own corpus: %v", err)
	}
	if !strings.Contains(own.Record, `"1 / 2"`) {
		t.Fatalf("the fixture's proof density is not 1 / 2, so the comparison would hold over an empty corpus:\n%s", own.Record)
	}

	reads := 0
	handed, err := Render(root, func() (RFCCorpus, error) {
		reads++
		collected, collectErr := rfc.Collect(root)
		if collectErr != nil {
			return RFCCorpus{}, collectErr
		}
		derived := collected
		derived.Requirements = slices.Clone(collected.Requirements)
		input, inputErr := rfc.NewRenderInput(root, derived, nil, nil)
		if inputErr != nil {
			return RFCCorpus{}, inputErr
		}
		figures, figuresErr := rfc.StemFiguresOf(&input)
		if figuresErr != nil {
			return RFCCorpus{}, figuresErr
		}
		return RFCCorpus{Collected: collected, Figures: figures}, nil
	})
	if err != nil {
		t.Fatalf("render over a corpus already read: %v", err)
	}
	if reads != 1 {
		t.Errorf("Render asked for the caller's corpus %d times, want once", reads)
	}
	if handed.Record != own.Record {
		t.Errorf("the record over a corpus already read is\n%s\nwant the one the tree answers\n%s", handed.Record, own.Record)
	}
	if handed.Page != own.Page {
		t.Errorf("the page over a corpus already read is\n%s\nwant the one the tree answers\n%s", handed.Page, own.Page)
	}
}

// healthFixtureCheckout answers a committed checkout every collector can read:
// one walked RFC whose first MUST row has a recorded break and whose second is
// a gap, one Go test, one functional test and the feature manifest.
func healthFixtureCheckout(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		".github/workflows/fixture.yml": "name: fixture\non: push\njobs: {}\n",
		"feature-gates.txt":             "ze_widget internal/sample\n",
		"standards/rfc/short/rfc9999.md": "# RFC 9999\n\n## Meta\n\n| Field | Value |\n|---|---|\n| Use cases | - |\n| Optional use cases | - |\n" +
			"| Title | Widgets |\n| Enrolment | enrolled |\n| Enrolment reason | isolated fixture |\n" +
			"| Implementation | ze |\n| Implementation reason | fixture production boundary |\n" +
			"| Support | bgp-core |\n| Support area | Widgets |\n\n" +
			"## Compliance Checklist\n\n" +
			"- [ ] [RFC9999-2-1] [MUST] A widget MUST be zero when sent. (§2)\n" +
			"- [ ] [RFC9999-2-2] [MUST] A gadget MUST be one when sent. (§2) {gap: not built yet}\n",
		rfc.FixtureAggregateRel:          rfc.FixtureAggregateProfile,
		"standards/rfc/full/rfc9999.txt": "Test RFC 9999\n\n2.  Widgets\n\nA widget MUST be zero when sent. A gadget MUST be one when sent.\n",
		"test/plugin/widget.ci":          "# RFC requirement: RFC9999-2-1 positive -- a widget is sent as zero\nexpect=stdout:contains=OK\n",
		"internal/sample/widget.go":      "package sample\n\nfunc SendWidget(n int) int { return n }\n",
		"internal/sample/widget_test.go": "package sample\n\nimport \"testing\"\n\nfunc TestSendWidget(t *testing.T) {\n\tif SendWidget(1) != 1 {\n\t\tt.Fatal(\"the widget changed\")\n\t}\n}\n",
	} {
		writeFixtureFile(t, root, rel, body)
	}
	if err := rfc.FixtureProof(root, "rfc9999", map[string]string{"2:1": "RFC9999-2-1", "2:2": "RFC9999-2-2"},
		rfc.DiscriminationRecord{RID: "RFC9999-2-1", Polarity: rfc.PolarityPositive,
			Unit: "test/plugin/widget.ci", Route: rfc.RouteRevert, Producer: "internal/sample/widget.go::SendWidget",
			Break: "return n -> return 0", Citation: "expect=stdout:contains=OK"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.email=fixture@example.invalid", "-c", "user.name=fixture", "commit", "-q", "-m", "fixture"},
	} {
		command := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // this test's own throwaway fixture repository
		command.Dir = root
		command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v: %s", args, err, output)
		}
	}
	return root
}

// checkoutRoot answers this repository's root, refusing a tree with no go.mod.
func checkoutRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve checkout root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("checkout root %s has no go.mod: %v", root, err)
	}
	return root
}

// readIfPresent answers a file's bytes, and the empty string when it is absent.
func readIfPresent(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path) //nolint:gosec // a test reads the checkout it runs in
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// jsonText answers a decoded JSON value as the string it holds, and the empty
// string for anything else.
func jsonText(value any) string {
	word, ok := value.(string)
	if !ok {
		return ""
	}
	return word
}
