// Related: portdefaults.go -- the gate these tests drive from its entry point
//
// Every test here calls the tool as a function. The gate used to be reachable
// only as a subprocess, so its selftest reported one line of output and a
// failure named no case.

package configports

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	leroot "github.com/ze-software/ze/internal/le/le/root"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// VALIDATES: each selftest case behaves as it declares, named one by one.
// PREVENTS: the check breaking silently. This is what the script's --selftest
// carried as a single bool, and a failure now names which property stopped
// holding.
func TestEachSelftestCaseHolds(t *testing.T) {
	for _, testCase := range selftestCases {
		t.Run(testCase.name, func(t *testing.T) {
			if failure := testCase.run(); failure != "" {
				t.Error(failure)
			}
		})
	}
}

// VALIDATES: the selftest answers one result per case, and passes here.
// PREVENTS: a selftest that reports OK having run nothing.
func TestSelftestAnswersOneResultPerCase(t *testing.T) {
	report := Selftest()
	if len(report.Results) == 0 {
		t.Fatal("the selftest ran no case")
	}
	if len(report.Results) != len(selftestCases) {
		t.Fatalf("the selftest answered %d results, want one per case (%d)", len(report.Results), len(selftestCases))
	}
	if failures := report.Failures(); len(failures) != 0 {
		t.Errorf("the selftest failed: %v", failures)
	}
	if code := report.Code(2); code != 0 {
		t.Errorf("a passing selftest answers %d, want 0", code)
	}
	for i, result := range report.Results {
		if result.Case != selftestCases[i].name {
			t.Errorf("result %d names %q, want %q", i, result.Case, selftestCases[i].name)
		}
	}
}

// bothDefaults refines a listener list completely.
const bothDefaults = `refine ip { default "192.0.2.1"; } refine port { default 8080; }`

// portZero refines a port the daemon cannot bind at a known number.
const portZero = `refine ip { default "192.0.2.1"; } refine port { default 0; }`

// VALIDATES: a failing selftest answers 2, a schema that holds a finding
// answers 1, and one the check cannot judge answers 2 with no result.
// PREVENTS: a caller that reads the two codes apart losing the distinction. A
// broken gate and a broken module need different responses.
func TestABrokenSelftestAnswersTwoAndADriftedTableOne(t *testing.T) {
	broken := leroot.NewSelftestReport("ok", "failed", leroot.Fail("both-defaults", "the check stopped judging"))
	if code := broken.Code(2); code != 2 {
		t.Errorf("a failing selftest answers %d, want 2", code)
	}

	result, err := Check(fixture(t, portZero), shippedExemptions)
	if err != nil {
		t.Fatalf("check the fixture: %v", err)
	}
	if result.Valid {
		t.Fatalf("a schema that holds a finding was reported valid: %+v", result)
	}
	if _, code := answerCheck(fixture(t, portZero), shippedExemptions); code != 1 {
		t.Errorf("a schema that holds a finding answers %d, want 1", code)
	}

	payload, code := answerCheck(unreadableSchema, shippedExemptions)
	if code != 2 {
		t.Errorf("an unreadable schema answers %d, want 2", code)
	}
	if payload != nil {
		t.Errorf("an unreadable schema answered a result: %+v", payload)
	}
}

// fixture answers the shipped schema with one more module, whose listener
// lists use zt:listener with the given refine statements, one list per
// argument and at most two. The module goes through the real compiler, so what
// the check reads is what a shipped module gets.
func fixture(t *testing.T, refines ...string) schemaReader {
	t.Helper()
	names := []string{"server", "second"}
	var lists strings.Builder
	for i, refine := range refines {
		lists.WriteString("list " + names[i] + ` { key "name"; ze:listener; leaf name { type string; } uses zt:listener { ` + refine + " } }\n") //nolint:errcheck // strings.Builder never fails
	}
	module := yangtest.CompilePluginModule(t, "ze-gate-fixture-conf.yang", `module ze-gate-fixture-conf {
	namespace "urn:ze:gate:fixture:conf";
	prefix gatefixture;
	import ze-extensions { prefix ze; }
	import ze-types { prefix zt; }
	container gate-fixture {
		`+lists.String()+`
	}
}`)
	linked, err := configyang.LinkWithBusParticipants(
		append(configyang.RegisteredCompiledModules(), module), configyang.BusParticipantTargets())
	if err != nil {
		t.Fatalf("link the fixture module: %v", err)
	}
	return func() (*config.Schema, error) { return config.SchemaOf(linked) }
}

// VALIDATES: a module that refines both defaults is clean, one that refines an
// unusable port is one finding naming the service, its path and both defaults,
// and the count of services judged reaches the answer.
// PREVENTS: a gate that reports a clean schema having judged nothing, and one
// whose reader loses the refine between the module and the schema.
func TestAgreementAndDriftOverATree(t *testing.T) {
	shipped, err := Check(config.YANGSchema, shippedExemptions)
	if err != nil {
		t.Fatalf("check the shipped schema: %v", err)
	}

	result, err := Check(fixture(t, bothDefaults), shippedExemptions)
	if err != nil {
		t.Fatalf("check the clean module: %v", err)
	}
	if !result.Valid || len(result.Drifts) != 0 {
		t.Fatalf("a module that refines both defaults drew %+v", result)
	}
	if result.Checked != shipped.Checked+1 {
		t.Errorf("the gate judged %d services, want the %d shipped ones and the fixture", result.Checked, shipped.Checked)
	}

	result, err = Check(fixture(t, portZero), shippedExemptions)
	if err != nil {
		t.Fatalf("check the unusable module: %v", err)
	}
	if len(result.Drifts) != 1 || result.Drifts[0].Reason != ReasonInvalidEndpoint {
		t.Fatalf("a module with an unusable port drew %+v", result.Drifts)
	}
	drift := result.Drifts[0]
	if drift.Service != "gate-fixture" || drift.Leaf != leafPort || drift.Path != "gate-fixture/server" {
		t.Errorf("the finding names service %q leaf %q path %q", drift.Service, drift.Leaf, drift.Path)
	}
	if drift.YANGIP != "192.0.2.1" || drift.YANGPort != 0 {
		t.Errorf("the finding names yang-ip=%s yang-port=%d, want both values", drift.YANGIP, drift.YANGPort)
	}
}

// VALIDATES: a list that refines nothing is a finding for each leaf, and two
// lists of one module are judged each on its own.
// PREVENTS: the gate taking the default of one list for its neighbor, which is
// what reading a module as text had to refuse (as112 declares two lists).
func TestEachListIsJudgedOnItsOwnDefaults(t *testing.T) {
	for _, tc := range []struct {
		name    string
		refines []string
		want    string
	}{
		{"one list, both defaults", []string{bothDefaults}, ""},
		{"one list, no refine", []string{""},
			"no-refine-default gate-fixture ip ip= port=-1; no-refine-default gate-fixture port ip= port=-1"},
		{"two lists, both defaults", []string{bothDefaults, bothDefaults}, ""},
		{"two lists, one without a port", []string{bothDefaults, `refine ip { default "::"; }`},
			"no-refine-default gate-fixture-second port ip=:: port=-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Check(fixture(t, tc.refines...), shippedExemptions)
			if err != nil {
				t.Fatalf("check the fixture: %v", err)
			}
			if got := describe(result.Drifts); got != tc.want {
				t.Error(mismatch(got, tc.want))
			}
		})
	}
}

// VALIDATES: a schema that cannot be read, and one that declares no listener
// service, are each an ERROR, not a clean answer.
// PREVENTS: the gate reporting sound defaults over a schema it never read.
func TestATreeWithNoCentralTableIsAnError(t *testing.T) {
	for name, read := range map[string]schemaReader{
		"unreadable schema":          unreadableSchema,
		"schema with no ze:listener": emptySchema,
	} {
		t.Run(name, func(t *testing.T) {
			result, err := Check(read, shippedExemptions)
			if err == nil {
				t.Error("the check passed, so it judged nothing and said so to nobody")
			}
			if result.Valid {
				t.Errorf("the check answered an error and a valid result: %+v", result)
			}
		})
	}
}

// VALIDATES: the result is structured data under its published keys, including
// the kebab-case ones.
// PREVENTS: a renamed key, which would change what every caller of the JSON
// reads.
func TestResultIsStructuredData(t *testing.T) {
	raw, err := json.Marshal(Result{Drifts: []Drift{{
		Service: "web", Leaf: leafPort, YANGIP: "0.0.0.0", YANGPort: 2, Path: "p", File: "f",
		Reason: ReasonInvalidEndpoint, Detail: "d",
	}}, Checked: 3})
	if err != nil {
		t.Fatalf("marshal the result: %v", err)
	}
	const want = `{"drifts":[{"service":"web","leaf":"port","yang-ip":"0.0.0.0","yang-port":2,` +
		`"path":"p","file":"f","reason":"invalid-endpoint","detail":"d"}],"services-checked":3,"valid":false}`
	if string(raw) != want {
		t.Errorf("the payload is\n%s\nwant\n%s", raw, want)
	}
}

// VALIDATES: the page carries the heading, the count and either the finding
// list or the verdict.
// PREVENTS: a page that says OK over a result holding a finding.
func TestTextCarriesTheCountAndTheVerdict(t *testing.T) {
	clean := Result{Checked: 8, Valid: true}.Text()
	if !strings.Contains(clean, "Services checked: 8") || !strings.Contains(clean, "port-defaults: OK\n") {
		t.Errorf("the clean page is:\n%s", clean)
	}

	drifted := Result{Drifts: []Drift{{
		Service: "web", Leaf: leafPort, YANGIP: "0.0.0.0", YANGPort: 0, Path: "environment/web/server",
		Reason: ReasonInvalidEndpoint, Detail: "what to change",
	}}, Checked: 8}.Text()
	if strings.Contains(drifted, "port-defaults: OK") {
		t.Errorf("a page holding a finding still says OK:\n%s", drifted)
	}
	if !strings.Contains(drifted, "  [invalid-endpoint] service=web leaf=port yang-ip=0.0.0.0 yang-port=0 environment/web/server: what to change\n") {
		t.Errorf("the page does not carry its finding:\n%s", drifted)
	}
	if !strings.Contains(drifted, "## Drift (1)") || !strings.Contains(drifted, "port-defaults: FAILED") {
		t.Errorf("the page does not carry the verdict:\n%s", drifted)
	}
}

// VALIDATES: the two actions are reachable by their verbs, an unknown verb
// answers 2, and a value after a verb answers 2.
// PREVENTS: an area whose gates cannot be selected.
func TestTheAreaDispatchesItsTwoGates(t *testing.T) {
	rows := Actions()
	if len(rows.Actions) != 2 || rows.Actions[0].Verb != "check" || rows.Actions[1].Verb != "selftest" {
		t.Fatalf("the area lists %v, want check and selftest", rows.Actions)
	}
	if _, code := Answer([]string{"selftest"}); code != 0 {
		t.Errorf("the selftest action answers %d over its own cases, want 0", code)
	}
	if _, code := Answer([]string{"nonesuch"}); code != 2 {
		t.Errorf("an unknown action answers %d, want 2", code)
	}
	if _, code := Answer([]string{"check", "web"}); code != 2 {
		t.Errorf("a value after an action answers %d, want 2", code)
	}
}

// minServices is a floor under the services of the shipped schema, not a
// count: 16 on 2026-12-22. A build that linked fewer would pass having judged
// little.
const minServices = 12

// VALIDATES: this checkout passes the gate, from the entry point a developer
// runs, and every shipped exemption is needed.
// PREVENTS: a listener whose entry has no endpoint when it omits a leaf.
func TestThisCheckoutPassesTheGate(t *testing.T) {
	payload, code := Answer([]string{"check"})
	result, ok := payload.(Result)
	if !ok {
		t.Fatalf("the check answered %T, want a Result", payload)
	}
	if code != 0 || !result.Valid {
		t.Fatalf("the gate answers %d over this checkout:\n%s", code, result.Text())
	}
	if result.Checked < minServices {
		t.Errorf("the gate judged %d services, floor %d: the schema walk covers too little", result.Checked, minServices)
	}

	// Without the exemptions, exactly the exempt leaves are findings.
	bare, err := Check(config.YANGSchema, nil)
	if err != nil {
		t.Fatalf("check without exemptions: %v", err)
	}
	if len(bare.Drifts) != len(shippedExemptions) {
		t.Errorf("%d leaves have no usable default, want the %d exempt ones:\n%s", len(bare.Drifts), len(shippedExemptions), bare.Text())
	}
}
