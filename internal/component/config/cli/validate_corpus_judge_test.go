//go:build ze_bgp

// Design: docs/architecture/testing/runner-architecture.md -- repository config corpus.
// Related: validate_corpus_test.go -- the sweeps that read and judge the carriers
// Related: corpus_workers_test.go -- eachIndex, the workers

package cli

import (
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/plugins/fakeredist"
)

// sweepEnvironment is what a sweep can change about the process a body is
// validated in: the OS the schema is built for, the external modules joined to
// it, and the registered plugins. Two sweeps with the same environment get the
// same diagnostics for the same body.
//
// The plugins are held by name alone. A sweep that replaces a registration under
// the same name would read back the diagnostics of the one it replaced, so it
// needs a wider key than this.
type sweepEnvironment struct {
	goos    string
	modules string
	plugins string
}

// sweepInput is one call of validateSweepCarrier. The source is part of it
// because a diagnostic can name it.
type sweepInput struct {
	source string
	body   string
}

// sweepVerdicts holds the diagnostics of each body validated in one
// environment, so the sweep with a rule on and the sweep with it off validate
// again only the bodies the rule changes. It holds what validation answered and
// never what a sweep made of it: each sweep judges the diagnostics with its own
// rules. Safe for concurrent use. It is bounded by the bodies the repository
// carries. The zero value is not usable: construct it with newSweepVerdicts.
type sweepVerdicts struct {
	mu   sync.Mutex
	held map[sweepInput][]diagnostic.Diagnostic
}

func newSweepVerdicts() *sweepVerdicts {
	return &sweepVerdicts{held: map[sweepInput][]diagnostic.Diagnostic{}}
}

// diagnostics answers what validateSweepCarrier reports for body, validating
// it the first time it is asked. The caller MUST NOT write the answer.
func (v *sweepVerdicts) diagnostics(body, source string) []diagnostic.Diagnostic {
	input := sweepInput{source: source, body: body}
	v.mu.Lock()
	held, found := v.held[input]
	v.mu.Unlock()
	if found {
		return held
	}
	answered := validateSweepCarrier(body, source).Diagnostics
	v.mu.Lock()
	v.held[input] = answered
	v.mu.Unlock()
	return answered
}

// verdictsByEnvironment holds the verdicts of the sweeps this process ran. Only
// runSweep reads and writes it, and sweeps never run beside each other: each one
// sets the module set and the diagnostic codes of the whole process.
var verdictsByEnvironment = map[sweepEnvironment]*sweepVerdicts{}

// verdictsForSweep answers the verdicts a sweep over modules reads and adds to.
// It MUST be called once the sweep has set its environment. A sweep of the whole
// corpus starts from none, so it validates every body itself and takes no answer
// from an earlier sweep.
func verdictsForSweep(modules []configyang.ExternalModule, keep sweepKeep) *sweepVerdicts {
	var declared textbuf.Buffer
	for _, module := range modules {
		declared.Quoted(module.Plugin).Quoted(module.Module).Quoted(module.Namespace).Quoted(module.Text)
	}
	environment := sweepEnvironment{
		goos:    config.SchemaOSForTest(),
		modules: declared.String(),
		plugins: textbuf.Join(registry.Names(), " "),
	}
	if keep != nil {
		if held, found := verdictsByEnvironment[environment]; found {
			return held
		}
	}
	started := newSweepVerdicts()
	verdictsByEnvironment[environment] = started
	return started
}

// validate answers the diagnostics of one body: from the sweep's verdicts, or
// from a validation of its own in a context no sweep made.
func (s *sweepContext) validate(body, source string) []diagnostic.Diagnostic {
	if s.verdicts == nil {
		return validateSweepCarrier(body, source).Diagnostics
	}
	return s.verdicts.diagnostics(body, source)
}

// judgeEach calls judge once for each index below count, each on a context
// whose report is its own, and adds the reports to s's in index order, so a
// sweep reports the same findings in the same order however many workers run.
// judge MUST keep to what eachIndex asks of its work.
func (s *sweepContext) judgeEach(count int, judge func(part *sweepContext, index int)) {
	parts := make([]*sweepReport, count)
	eachIndex(count, func(index int) {
		part := *s
		part.report = newSweepReport()
		judge(&part, index)
		parts[index] = part.report
	})
	for _, part := range parts {
		s.report.add(part)
	}
}

func newSweepReport() *sweepReport {
	return &sweepReport{hostVerdicts: map[string]int{}, kinds: map[string]int{}}
}

// add counts part into r and appends what it found. r MUST come from
// newSweepReport.
func (r *sweepReport) add(part *sweepReport) {
	r.findings = append(r.findings, part.findings...)
	r.absentRoots = append(r.absentRoots, part.absentRoots...)
	r.zeConfigs += part.zeConfigs
	r.migrated += part.migrated
	r.refused += part.refused
	r.skipped += part.skipped
	r.sequences += part.sequences
	r.steps += part.steps
	r.stagedDrafts += part.stagedDrafts
	r.legacyNative = append(r.legacyNative, part.legacyNative...)
	r.peerConfigs = append(r.peerConfigs, part.peerConfigs...)
	for code, n := range part.hostVerdicts {
		r.hostVerdicts[code] += n
	}
	for kind, n := range part.kinds {
		r.kinds[kind] += n
	}
}

// TestSweepReportAddKeepsEveryField adds a report with every field set to one
// that already holds a finding.
//
// VALIDATES: each count is summed and each list is appended in order, and a
// field the report gains later cannot be left out of add: the test refuses a
// part that leaves any field unset.
// PREVENTS: a worker's findings or counts lost on the way to the sweep's report.
func TestSweepReportAddKeepsEveryField(t *testing.T) {
	part := &sweepReport{
		findings: []string{"second"}, absentRoots: []string{"root"},
		zeConfigs: 1, migrated: 2, refused: 3, skipped: 4, sequences: 5, steps: 6, stagedDrafts: 7,
		legacyNative: []string{"native"}, peerConfigs: []string{"peer"},
		hostVerdicts: map[string]int{"host": 8}, kinds: map[string]int{".ci": 9},
	}
	fields := reflect.ValueOf(part).Elem()
	for i := range fields.NumField() {
		if fields.Field(i).IsZero() {
			t.Errorf("this test sets no %s: set it here and add it in sweepReport.add", fields.Type().Field(i).Name)
		}
	}
	total := newSweepReport()
	total.find("first")
	total.add(part)
	total.add(part)
	want := &sweepReport{
		findings: []string{"first", "second", "second"}, absentRoots: []string{"root", "root"},
		zeConfigs: 2, migrated: 4, refused: 6, skipped: 8, sequences: 10, steps: 12, stagedDrafts: 14,
		legacyNative: []string{"native", "native"}, peerConfigs: []string{"peer", "peer"},
		hostVerdicts: map[string]int{"host": 16}, kinds: map[string]int{".ci": 18},
	}
	if !reflect.DeepEqual(total, want) {
		t.Errorf("two reports added to one = %+v, want %+v", total, want)
	}
}

// TestSweepVerdictsFollowTheEnvironment asks for the verdicts of sweeps that
// differ in one part of their environment.
//
// VALIDATES: a narrowed sweep reads the verdicts of an earlier sweep only when
// the schema's OS, the external modules and the plugins are the same, and a
// sweep of the whole corpus always starts from none.
// PREVENTS: a sweep with a rule off reading back the answer the rule gave, which
// would report the rule as turning nothing away.
func TestSweepVerdictsFollowTheEnvironment(t *testing.T) {
	previous := verdictsByEnvironment
	verdictsByEnvironment = map[sweepEnvironment]*sweepVerdicts{}
	t.Cleanup(func() { verdictsByEnvironment = previous })

	narrowed := sweepKeep{"anything"}
	whole := verdictsForSweep(nil, nil)
	if verdictsForSweep(nil, narrowed) != whole {
		t.Error("a narrowed sweep of the same environment does not read the whole sweep's verdicts")
	}
	same := verdictsForSweep(nil, nil)
	if same == whole {
		t.Error("a second whole sweep reads the first one's verdicts instead of validating again")
	}

	modules := []configyang.ExternalModule{{Plugin: "p", Module: "m", Namespace: "n", Text: "t"}}
	if verdictsForSweep(modules, narrowed) == same {
		t.Error("a sweep with an external module reads the verdicts of one without it")
	}
	t.Run("another OS", func(t *testing.T) {
		t.Cleanup(config.SetSchemaOSForTest("plan9"))
		if verdictsForSweep(nil, narrowed) == same {
			t.Error("a sweep over another OS's schema reads this OS's verdicts")
		}
	})
	t.Run("without the test plugins", func(t *testing.T) {
		withoutTestPlugins(t)
		if slices.Contains(registry.Names(), fakeredist.Name) {
			t.Fatal("the test plugins are still registered, so the environment did not change")
		}
		if verdictsForSweep(nil, narrowed) == same {
			t.Error("a sweep without the test plugins reads the verdicts of one with them")
		}
	})
	if verdictsForSweep(nil, narrowed) != same {
		t.Error("the first environment, restored, no longer reads its own verdicts")
	}
}
