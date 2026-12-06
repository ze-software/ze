// Design: docs/architecture/core-design.md -- multi-prefix BGP UPDATE grouping across statement rules
// Related: statement_group.go -- Chain.RunGrouped, evalStatementMemberForPrefix, reportGroupedStatements
// Related: statement.go -- runStatement, applyStatementRuleOps, logModifyApply
// Related: match.go -- MatchRoute.CountRefusal

package policychain

import (
	"bytes"
	"log/slog"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// testRefuseCounted is a match condition that refuses every route and counts
// its refusal once per UPDATE, as reject-asn does (MatchRoute.CountRefusal),
// registered by this test binary only.
var testRefuseCounted = policy.MustRegisterMatchCondition("test-refuse-counted", []policy.Field{policy.FieldLocalPreference}, false)

// testRefuseMarked is a match condition that refuses a route whose
// LOCAL_PREF is markedLocalPreference, counting that refusal as
// testRefuseCounted does, and passes any other route.
var testRefuseMarked = policy.MustRegisterMatchCondition("test-refuse-marked", []policy.Field{policy.FieldLocalPreference}, false)

// markedLocalPreference is the LOCAL_PREF testRefuseMarked refuses.
const markedLocalPreference = 300

// testRefusals counts the refusals the test conditions counted;
// testMarkedJudged counts the routes testRefuseMarked refused on a live run,
// counted or not; testReports holds the decision lines testRefuseCounted's
// reporter wrote. Tests using them MUST NOT run in parallel.
var (
	testRefusals     int
	testMarkedJudged int
	testReports      []testReport
)

// testRefusalCounter is the counter the test conditions count on.
type testRefusalCounter struct{}

func (testRefusalCounter) Inc() { testRefusals++ }

// testReport is one decision line testRefuseCounted's reporter wrote.
type testReport struct {
	verdict            MatchVerdict
	accepted, rejected int
	prefixes           int
}

func init() {
	MatchConditions.MustAdd(testRefuseCounted, func(any, policy.InstanceResolver) (policy.ConditionCheck[MatchRoute], error) {
		return func(r *MatchRoute) (bool, error) {
			r.CountRefusal(testRefusalCounter{})
			return false, nil
		}, nil
	})
	MatchConditions.MustAdd(testRefuseMarked, func(any, policy.InstanceResolver) (policy.ConditionCheck[MatchRoute], error) {
		reader, err := policyview.ReaderFor(policy.FieldLocalPreference)
		if err != nil {
			return nil, err
		}
		return func(r *MatchRoute) (bool, error) {
			localPreference, present, err := numberOf(r.View, reader)
			if err != nil {
				return false, err
			}
			if !present {
				return true, nil
			}
			if localPreference != markedLocalPreference {
				return true, nil
			}
			if r.Reports {
				testMarkedJudged++
			}
			r.CountRefusal(testRefusalCounter{})
			return false, nil
		}, nil
	})
	MustAddMatchReporter(testRefuseCounted, MatchReporter{
		Enabled: func() bool { return true },
		Compile: func(any, policy.InstanceResolver) (MatchReport, error) {
			return func(_ *MatchRoute, o *MatchOutcome) {
				testReports = append(testReports, testReport{o.Verdict, o.Accepted, o.Rejected, len(o.Prefixes)})
			}, nil
		},
	})
}

// captureStatementLog points the statement logger (bgp.filter) at a text
// handler at Info and answers what it writes, after zeroing the test
// conditions' counters.
func captureStatementLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	testRefusals, testMarkedJudged, testReports = 0, 0, nil
	var buf bytes.Buffer
	captured := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	old := stmtFilterLog
	stmtFilterLog = func() *slog.Logger { return captured }
	t.Cleanup(func() { stmtFilterLog = old })
	return &buf
}

// countSetAndSplitInstances are two statements: "count-and-set" does not read
// prefix, refuses through testRefuseCounted in its first rule (action accept,
// so the refusal is counted), then sets local-preference and continues;
// "split" reads prefix and continues on every IPv4 prefix, so a multi-prefix
// UPDATE takes the per-prefix path.
func countSetAndSplitInstances() []policy.Instance {
	countAndSet := makeStatementConfig("deny",
		stmtRuleSpec{name: "refuse", cfg: map[string]any{
			stmtKeyWhen:   map[string]any{testRefuseCounted.Key(): "any"},
			stmtKeyAction: "accept",
		}},
		stmtRuleSpec{name: "set", cfg: map[string]any{
			policy.StatementOpSet: map[string]any{"local-preference": "200"},
			stmtKeyAction:         "continue",
		}},
	)
	split := makeStatementConfig("deny",
		stmtRuleSpec{name: "any", cfg: map[string]any{
			stmtKeyWhen:   map[string]any{"prefix": map[string]any{"0.0.0.0/0": map[string]any{"le": "32"}}},
			stmtKeyAction: "continue",
		}},
	)
	return []policy.Instance{
		{Name: "count-and-set", Type: policy.StatementFilterType, Config: countAndSet},
		{Name: "split", Type: policy.StatementFilterType, Config: split},
	}
}

// twoPrefixView answers a view of an UPDATE announcing two IPv4 prefixes.
func twoPrefixView(t *testing.T) *policyview.View {
	t.Helper()
	wire := buildTestUpdateWithPrefixes(t, [][]byte{
		pathAttr(0x40, attribute.AttrOrigin, []byte{0}),
		nextHopAttr("192.0.2.1"),
	}, netip.MustParsePrefix("10.1.0.0/24"), netip.MustParsePrefix("10.2.0.0/24"))
	view := new(policyview.View)
	view.Reset(wire, policyview.Session{})
	t.Cleanup(view.Clear)
	return view
}

// TestRunGroupedWritesNonPrefixStatementSideEffectsOnce proves the
// per-prefix path writes, for a statement that does not read prefix, what
// Chain.Run writes once per UPDATE: one modify apply line, one counted
// refusal, and one decision line that counts no entries. PREVENTS: a line or
// a count per prefix, or none. Method: two prefixes through RunGrouped,
// then the captured log, the refusal counter and the reporter's lines.
func TestRunGroupedWritesNonPrefixStatementSideEffectsOnce(t *testing.T) {
	buf := captureStatementLog(t)
	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{LocalPreference: 100},
		countSetAndSplitInstances(), Member{Name: "count-and-set"}, Member{Name: "split"})
	v := twoPrefixView(t)
	sets := new(RunSets)
	sets.SetRoute(ExternalRoute{Direction: "import"})
	if !chain.NeedsPrefixSplit(v, sets) {
		t.Fatal("NeedsPrefixSplit = false, want the per-prefix path")
	}
	grouped, ok := chain.RunGrouped(v, sets, nil)
	if !ok {
		t.Fatal("RunGrouped declined the UPDATE")
	}
	if grouped.Outcome.Action != OutcomeAccept {
		t.Fatalf("outcome %+v, want accept", grouped.Outcome)
	}
	if n := strings.Count(buf.String(), `msg="modify apply"`); n != 1 {
		t.Fatalf("wrote %d modify apply lines for one UPDATE, want 1: %q", n, buf.String())
	}
	if testRefusals != 1 {
		t.Fatalf("counted %d refusals for one UPDATE, want 1", testRefusals)
	}
	want := []testReport{{verdict: MatchVerdictAccept}}
	if len(testReports) != 1 || testReports[0] != want[0] {
		t.Fatalf("decision lines %+v, want %+v (one line, no entries counted)", testReports, want)
	}
}

// TestRunGroupedHandBackWritesSideEffectsOnce proves an UPDATE RunGrouped
// hands back to Chain.Run (an external member's whole-UPDATE raw override)
// still writes each once-per-UPDATE side effect once: the refusal the grouped
// run counted and the modify apply line it wrote are not repeated by the run
// that finishes the UPDATE, and the decision line comes once, from that run.
// PREVENTS: a refusal counted twice and a modify apply line written twice.
// Method: the reactor's sequence (RunGrouped declines, Chain.Run on the same
// RunSets) over two prefixes, then the log, the counter and the reporter.
func TestRunGroupedHandBackWritesSideEffectsOnce(t *testing.T) {
	buf := captureStatementLog(t)
	rawDecl := ExternalDeclaration{Reads: []string{"local-preference", rpc.FilterFieldRaw},
		Sets: []string{"local-preference"}, OnError: rpc.OnErrorReject}
	rewrite := rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: rawBody}
	caller := &fakeCaller{filters: map[string]fakeFilter{
		"ext:raw": {decl: rawDecl, answer: func(*rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) { return &rewrite, nil }},
	}}
	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{LocalPreference: 100},
		countSetAndSplitInstances(), Member{Name: "count-and-set"}, Member{Name: "split"}, Member{Name: "raw", Plugin: "ext"})
	v := twoPrefixView(t)
	sets := new(RunSets)
	sets.SetRoute(ExternalRoute{Caller: caller, Direction: "import"})
	if !chain.NeedsPrefixSplit(v, sets) {
		t.Fatal("NeedsPrefixSplit = false, want the per-prefix path")
	}
	if _, ok := chain.RunGrouped(v, sets, nil); ok {
		t.Fatal("RunGrouped kept an UPDATE an external member rewrote whole, want the hand-back")
	}
	chain.Run(v, sets)
	if n := strings.Count(buf.String(), `msg="modify apply"`); n != 1 {
		t.Fatalf("wrote %d modify apply lines for one UPDATE, want 1: %q", n, buf.String())
	}
	if testRefusals != 1 {
		t.Fatalf("counted %d refusals for one UPDATE, want 1", testRefusals)
	}
	if len(testReports) != 1 {
		t.Fatalf("wrote %d decision lines for one UPDATE, want 1: %+v", len(testReports), testReports)
	}
	// The hand-back covers its UPDATE only: the next one, judged whole on
	// the same RunSets, counts its own refusal.
	chain.Run(twoPrefixView(t), sets)
	if testRefusals != 2 {
		t.Fatalf("counted %d refusals over two UPDATEs, want 2: the hand-back reached the next UPDATE", testRefusals)
	}
}

// markGuardRawInstances are two statements and an external raw member's
// declaration. "mark" reads prefix: it sets LOCAL_PREF to
// markedLocalPreference on 10.2.0.0/24 only and continues on every IPv4
// prefix. "guard" does not read prefix: it accepts a route testRefuseMarked
// passes (action accept, so a refusal is counted) and continues otherwise.
func markGuardRawInstances() []policy.Instance {
	mark := makeStatementConfig("deny",
		stmtRuleSpec{name: "mark", cfg: map[string]any{
			stmtKeyWhen:           map[string]any{"prefix": map[string]any{"10.2.0.0/24": map[string]any{}}},
			policy.StatementOpSet: map[string]any{"local-preference": "300"},
			stmtKeyAction:         "continue",
		}},
		stmtRuleSpec{name: "any", cfg: map[string]any{
			stmtKeyWhen:   map[string]any{"prefix": map[string]any{"0.0.0.0/0": map[string]any{"le": "32"}}},
			stmtKeyAction: "continue",
		}},
	)
	guard := makeStatementConfig("deny",
		stmtRuleSpec{name: "unmarked", cfg: map[string]any{
			stmtKeyWhen:   map[string]any{testRefuseMarked.Key(): "any"},
			stmtKeyAction: "accept",
		}},
		stmtRuleSpec{name: "marked", cfg: map[string]any{stmtKeyAction: "continue"}},
	)
	return []policy.Instance{
		{Name: "mark", Type: policy.StatementFilterType, Config: mark},
		{Name: "guard", Type: policy.StatementFilterType, Config: guard},
	}
}

// TestRunGroupedHandBackCountsWhatTheDecidingRunCounts proves a refusal the
// per-prefix pass met on a prefix is not counted when that pass hands the
// UPDATE back and the run that decides it does not refuse: the operator's
// counter reads what Chain.Run counts for the same UPDATE. The chain is mark,
// guard, then an external member that answers a whole-UPDATE raw rewrite.
// Per prefix, 10.1.0.0/24 is accepted by guard, and 10.2.0.0/24, marked, is
// refused by guard's first rule, continues and reaches the raw member, which
// hands the UPDATE back. Judged whole, mark carries its first survivor's
// edits (no mark), so guard accepts and nothing is refused. PREVENTS: an
// overcount of a refusal the per-prefix pass counted for a run that never
// decided the UPDATE. Method: the reactor's sequence (RunGrouped declines,
// Chain.Run on the same RunSets) against Chain.Run alone, on the same chain
// and the same UPDATE.
func TestRunGroupedHandBackCountsWhatTheDecidingRunCounts(t *testing.T) {
	judge := func(grouped bool) (outcome Outcome, refusals, judged int) {
		captureStatementLog(t)
		rawDecl := ExternalDeclaration{Reads: []string{"local-preference", rpc.FilterFieldRaw},
			Sets: []string{"local-preference"}, OnError: rpc.OnErrorReject}
		rewrite := rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: rawBody}
		caller := &fakeCaller{filters: map[string]fakeFilter{
			"ext:raw": {decl: rawDecl, answer: func(*rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) { return &rewrite, nil }},
		}}
		chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{LocalPreference: 100},
			markGuardRawInstances(), Member{Name: "mark"}, Member{Name: "guard"}, Member{Name: "raw", Plugin: "ext"})
		v := twoPrefixView(t)
		sets := new(RunSets)
		sets.SetRoute(ExternalRoute{Caller: caller, Direction: "import"})
		if grouped {
			if !chain.NeedsPrefixSplit(v, sets) {
				t.Fatal("NeedsPrefixSplit = false, want the per-prefix path")
			}
			if _, ok := chain.RunGrouped(v, sets, nil); ok {
				t.Fatal("RunGrouped kept an UPDATE an external member rewrote whole, want the hand-back")
			}
		}
		outcome = chain.Run(v, sets)
		return outcome, testRefusals, testMarkedJudged
	}
	wholeOutcome, wholeRefusals, _ := judge(false)
	if wholeOutcome.Action != OutcomeAccept {
		t.Fatalf("Chain.Run outcome %+v, want accept by guard", wholeOutcome)
	}
	if wholeRefusals != 0 {
		t.Fatalf("Chain.Run counted %d refusals, want 0: the whole-UPDATE run must see no mark for this test to discriminate", wholeRefusals)
	}
	groupedOutcome, groupedRefusals, groupedJudged := judge(true)
	if groupedJudged == 0 {
		t.Fatal("the per-prefix pass never refused the marked prefix, so the count below proves nothing")
	}
	if groupedOutcome != wholeOutcome {
		t.Fatalf("outcome after the hand-back %+v, want Chain.Run's %+v", groupedOutcome, wholeOutcome)
	}
	if groupedRefusals != wholeRefusals {
		t.Fatalf("counted %d refusals after the hand-back, want Chain.Run's %d for the same UPDATE", groupedRefusals, wholeRefusals)
	}
}
