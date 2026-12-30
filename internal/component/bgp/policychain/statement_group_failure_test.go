// Design: docs/architecture/core-design.md -- multi-prefix BGP UPDATE grouping across statement rules
// Related: statement_group.go -- Chain.RunGrouped, the outcome of an UPDATE one of whose prefixes failed
// Related: external_test.go -- fakeCaller, the filter that gives no answer

package policychain

import (
	"context"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The prefixes of an UPDATE that TestRunGroupedFailureOutranksEveryOtherAnswer
// judges. The statement denies groupDenied and accepts groupAccepted. It passes
// every other prefix on to the plugin's filter.
const (
	groupDenied   = "10.2.0.0/24"
	groupAccepted = "10.3.0.0/24"
	groupAsked    = "10.1.0.0/24"
	groupAskedToo = "10.4.0.0/24"
)

// failingGroupChain is the statement "split" and the plugin's filter "ext:slow"
// behind it, with on-error reject.
func failingGroupChain(t *testing.T) *Chain {
	t.Helper()
	exact := func(prefix string) map[string]any {
		return map[string]any{"prefix": map[string]any{prefix: map[string]any{}}}
	}
	split := makeStatementConfig("continue",
		stmtRuleSpec{name: "denied", cfg: map[string]any{stmtKeyWhen: exact(groupDenied), stmtKeyAction: "deny"}},
		stmtRuleSpec{name: "accepted", cfg: map[string]any{stmtKeyWhen: exact(groupAccepted), stmtKeyAction: "accept"}},
	)
	return compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{LocalPreference: 100},
		[]policy.Instance{{Name: "split", Type: policy.StatementFilterType, Config: split}},
		Member{Name: "split"}, Member{Name: "slow", Plugin: "ext"})
}

// TestRunGroupedFailureOutranksEveryOtherAnswer judges an UPDATE prefix by prefix
// when the plugin's filter gives no answer about one of them.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (aa): the whole UPDATE
// fails and names the filter that failed, whatever the other prefixes got and
// whichever prefix comes first. With no failure the UPDATE is rejected or
// accepted as before.
// PREVENTS: a clean rejection of one prefix that reads as the denial of the
// UPDATE, so that the peer loses the route no filter judged.
// Break: in RunGrouped, answer lastRejectOutcome when failedOutcome is set.
func TestRunGroupedFailureOutranksEveryOtherAnswer(t *testing.T) {
	withdraw := &rpc.FilterUpdateOutput{Action: rpc.FilterWithdraw}
	for _, tc := range []struct {
		name     string
		prefixes []string
		// second is the filter's answer to its second question. The first one
		// never gets an answer, unless answers is set.
		second  *rpc.FilterUpdateOutput
		answers bool
		want    Outcome
	}{
		{name: "the failure comes before the rejection", prefixes: []string{groupAsked, groupDenied},
			want: Outcome{Action: OutcomeReject, Failed: true, Member: "ext:slow"}},
		{name: "the rejection comes before the failure", prefixes: []string{groupDenied, groupAsked},
			want: Outcome{Action: OutcomeReject, Failed: true, Member: "ext:slow"}},
		{name: "an accepted prefix beside both", prefixes: []string{groupAsked, groupDenied, groupAccepted},
			want: Outcome{Action: OutcomeReject, Failed: true, Member: "ext:slow"}},
		{name: "a withdraw answer beside the failure", prefixes: []string{groupAsked, groupAskedToo}, second: withdraw,
			want: Outcome{Action: OutcomeReject, Failed: true, Member: "ext:slow"}},
		{name: "control: the filter answers", prefixes: []string{groupAsked, groupDenied}, answers: true,
			want: Outcome{Action: OutcomeAccept}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := failingGroupChain(t)
			prefixes := make([]netip.Prefix, len(tc.prefixes))
			for i, prefix := range tc.prefixes {
				prefixes[i] = netip.MustParsePrefix(prefix)
			}
			view := new(policyview.View)
			view.Reset(buildTestUpdateWithPrefixes(t, [][]byte{
				pathAttr(0x40, attribute.AttrOrigin, []byte{0}),
				nextHopAttr("192.0.2.1"),
			}, prefixes...), policyview.Session{})
			defer view.Clear()
			for _, display := range []bool{false, true} {
				questions := 0
				caller := &fakeCaller{filters: map[string]fakeFilter{"ext:slow": {
					decl: ExternalDeclaration{Reads: []string{"prefix"}, OnError: rpc.OnErrorReject},
					answer: func(*rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) {
						questions++
						if tc.answers {
							return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
						}
						if questions == 2 && tc.second != nil {
							return tc.second, nil
						}
						return nil, context.DeadlineExceeded
					},
				}}}
				sets := new(RunSets)
				sets.SetRoute(ExternalRoute{Caller: caller, Direction: "import"})
				var record func(MemberTrace)
				if display {
					record = func(MemberTrace) {}
				}
				grouped, ok := chain.RunGrouped(view, sets, record)
				if !ok {
					t.Fatal("RunGrouped declined the UPDATE")
				}
				if grouped.Outcome != tc.want {
					t.Fatalf("display %t: outcome %+v, want %+v", display, grouped.Outcome, tc.want)
				}
				if tc.want.Failed && len(grouped.Groups) != 0 {
					t.Fatalf("display %t: a failed UPDATE kept %d groups", display, len(grouped.Groups))
				}
			}
		})
	}
}
