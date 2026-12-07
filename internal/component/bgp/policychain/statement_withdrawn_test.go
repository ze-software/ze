// Design: docs/architecture/core-design.md -- a statement judges the prefixes an UPDATE announces, never the ones it withdraws
// Related: statement.go -- runStatementPerPrefix, singlePrefixEntry, runStatementMultiPrefix
// Related: statement_group.go -- Chain.RunGrouped, collectAnnouncedCIDREntries, buildWithdrawalOnlyGroup
// Related: statement_group_handback_test.go -- testRefuseCounted, captureStatementLog

package policychain

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

// withdrawalCIDRs writes prefixes as NLRI entries: a length octet, then the
// octets the length covers.
func withdrawalCIDRs(prefixes ...string) []byte {
	var out []byte
	for _, text := range prefixes {
		prefix := netip.MustParsePrefix(text)
		out = append(out, byte(prefix.Bits()))
		out = append(out, prefix.Addr().AsSlice()[:(prefix.Bits()+7)/8]...)
	}
	return out
}

// withdrawalMPUnreach builds an MP_UNREACH_NLRI attribute withdrawing nlri in
// fam.
func withdrawalMPUnreach(fam family.Family, nlri []byte) []byte {
	value := binary.BigEndian.AppendUint16(nil, uint16(fam.AFI))
	value = append(value, byte(fam.SAFI))
	value = append(value, nlri...)
	return pathAttr(0x80, attribute.AttrMPUnreachNLRI, value)
}

// withdrawalUpdate builds an UPDATE body: the Withdrawn Routes, the path
// attributes, then the body NLRI.
func withdrawalUpdate(t *testing.T, withdrawn []byte, attrs [][]byte, nlri []byte) *wireu.WireUpdate {
	t.Helper()
	section := bytes.Join(attrs, nil)
	payload := binary.BigEndian.AppendUint16(nil, uint16(len(withdrawn)))
	payload = append(payload, withdrawn...)
	payload = binary.BigEndian.AppendUint16(payload, uint16(len(section)))
	payload = append(payload, section...)
	payload = append(payload, nlri...)
	id, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionRecv))
	if err != nil {
		t.Fatalf("register context: %v", err)
	}
	return wireu.NewWireUpdate(payload, id)
}

// listedThenCountedInstances is one prefix-reading statement, "listed". Rule
// "listed" accepts a prefix of 10.0.0.0/14 up to /24 or of 2001:db8::/32 up
// to /48. Rule "counted" refuses every route that reaches it and counts the
// refusal (testRefuseCounted, action accept), as reject-asn counts one, and
// writes the statement's decision line. The default denies.
func listedThenCountedInstances() []policy.Instance {
	listed := makeStatementConfig("deny",
		stmtRuleSpec{name: "listed", cfg: map[string]any{
			stmtKeyWhen: map[string]any{"prefix": map[string]any{
				"10.0.0.0/14":   map[string]any{"le": "24"},
				"2001:db8::/32": map[string]any{"le": "48"},
			}},
			stmtKeyAction: "accept",
		}},
		stmtRuleSpec{name: "counted", cfg: map[string]any{
			stmtKeyWhen:   map[string]any{testRefuseCounted.Key(): "any"},
			stmtKeyAction: "accept",
		}},
	)
	return []policy.Instance{{Name: "listed", Type: policy.StatementFilterType, Config: listed}}
}

// withdrawalCase is one UPDATE that withdraws a prefix, and what the "listed"
// statement owes it on every run that decides it.
type withdrawalCase struct {
	name string
	// build answers the UPDATE.
	build func(t *testing.T) *wireu.WireUpdate
	// perPrefix is set when the UPDATE announces two or more prefixes, so
	// the reactor judges it on the per-prefix run (Chain.RunGrouped).
	perPrefix bool
	// whole is the outcome Chain.Run answers.
	whole OutcomeAction
	// refusals is how many refusals the statement counts, and reports the
	// decision lines it writes: the announced prefixes only.
	refusals int
	reports  []testReport
}

// withdrawalCases are the shapes of an UPDATE that withdraws: beside two
// announcements, beside one, alone, in the body and in MP_UNREACH_NLRI, with
// the withdrawn prefix on either side of the list.
func withdrawalCases() []withdrawalCase {
	origin := pathAttr(0x40, attribute.AttrOrigin, []byte{0})
	nextHop := nextHopAttr("192.0.2.1")
	nextHop6 := netip.MustParseAddr("2001:db8::1").As16()
	return []withdrawalCase{
		{
			// The finder's UPDATE: 10.9.0.0/24 is not listed, so a rule
			// judging it would count a refusal and deny it.
			name: "refused withdrawal beside two accepted announcements",
			build: func(t *testing.T) *wireu.WireUpdate {
				return withdrawalUpdate(t, withdrawalCIDRs("10.9.0.0/24"), [][]byte{origin, nextHop},
					withdrawalCIDRs("10.1.0.0/24", "10.2.0.0/24"))
			},
			perPrefix: true,
			whole:     OutcomeAccept,
			reports:   []testReport{{verdict: MatchVerdictAccept, accepted: 2, prefixes: 2}},
		},
		{
			// The listed 10.1.0.0/24 is withdrawn: a rule judging it would
			// accept it, and the statement would then pass the UPDATE.
			name: "listed withdrawal beside two refused announcements",
			build: func(t *testing.T) *wireu.WireUpdate {
				return withdrawalUpdate(t, withdrawalCIDRs("10.1.0.0/24"), [][]byte{origin, nextHop},
					withdrawalCIDRs("192.0.2.0/24", "198.51.100.0/24"))
			},
			perPrefix: true,
			whole:     OutcomeReject,
			refusals:  1,
			reports:   []testReport{{verdict: MatchVerdictReject, rejected: 2, prefixes: 2}},
		},
		{
			name: "refused MP_UNREACH_NLRI withdrawal beside two accepted MP_REACH_NLRI announcements",
			build: func(t *testing.T) *wireu.WireUpdate {
				return withdrawalUpdate(t, nil, [][]byte{
					origin,
					mpReachAttr(family.IPv6Unicast, nextHop6[:], withdrawalCIDRs("2001:db8:1::/48", "2001:db8:2::/48")),
					withdrawalMPUnreach(family.IPv6Unicast, withdrawalCIDRs("2001:db9::/48")),
				}, nil)
			},
			perPrefix: true,
			whole:     OutcomeAccept,
			reports:   []testReport{{verdict: MatchVerdictAccept, accepted: 2, prefixes: 2}},
		},
		{
			name: "refused withdrawal beside one accepted announcement",
			build: func(t *testing.T) *wireu.WireUpdate {
				return withdrawalUpdate(t, withdrawalCIDRs("192.0.2.0/24"), [][]byte{origin, nextHop},
					withdrawalCIDRs("10.1.0.0/24"))
			},
			whole:   OutcomeAccept,
			reports: []testReport{{verdict: MatchVerdictAccept, accepted: 1, prefixes: 1}},
		},
		{
			// Nothing is announced, so the statement judges nothing and the
			// chain's final accept decides.
			name: "refused withdrawal alone",
			build: func(t *testing.T) *wireu.WireUpdate {
				return withdrawalUpdate(t, withdrawalCIDRs("192.0.2.0/24"), nil, nil)
			},
			whole: OutcomeAccept,
		},
		{
			name: "refused MP_UNREACH_NLRI withdrawal alone",
			build: func(t *testing.T) *wireu.WireUpdate {
				return withdrawalUpdate(t, nil, [][]byte{
					withdrawalMPUnreach(family.IPv6Unicast, withdrawalCIDRs("2001:db9::/48")),
				}, nil)
			},
			whole: OutcomeAccept,
		},
	}
}

// withdrawnDrops answers how many entries sets drops from the two withdrawn
// sections of an UPDATE.
func withdrawnDrops(sets *Sets) int {
	return len(sets.NLRIDrops(NLRISectionWithdrawn)) + len(sets.NLRIDrops(NLRISectionMPUnreach))
}

// withdrawalRun readies the "listed" chain, a view of the case's UPDATE and the run
// sets of an import, with the statement's counters and decision lines zeroed.
func withdrawalRun(t *testing.T, tc *withdrawalCase) (*Chain, *policyview.View, *RunSets) {
	t.Helper()
	captureStatementLog(t)
	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{LocalPreference: 100},
		listedThenCountedInstances(), Member{Name: "listed"})
	view := new(policyview.View)
	view.Reset(tc.build(t), policyview.Session{})
	t.Cleanup(view.Clear)
	sets := new(RunSets)
	sets.SetRoute(ExternalRoute{Direction: "import"})
	return chain, view, sets
}

// TestStatementJudgesNoWithdrawnPrefix proves a statement whose rules read
// prefix judges the prefixes an UPDATE announces and never one it withdraws,
// on the whole-UPDATE run (Chain.Run).
//
// VALIDATES: RFC 4271 Section 9, a withdrawn route "SHALL be removed from the
// Adj-RIB-In": no rule is handed a withdrawn prefix, so the statement counts
// no refusal for it, its decision line neither counts nor lists it, and its
// verdict drops no entry of the Withdrawn Routes or MP_UNREACH_NLRI. An UPDATE
// that only withdraws is not judged at all.
// PREVENTS: a default deny dropping a withdrawal, which leaves the route it
// names in place; a refusal counted for a prefix the UPDATE does not announce.
// Method: each UPDATE through Chain.Run, then the outcome, the folded drops,
// the refusal counter and the reporter's lines.
// MUTATION: walking NLRISectionWithdrawn and NLRISectionMPUnreach again in
// runStatementMultiPrefix, or counting them in singlePrefixEntry, reddens
// every case.
func TestStatementJudgesNoWithdrawnPrefix(t *testing.T) {
	for _, tc := range withdrawalCases() {
		t.Run(tc.name, func(t *testing.T) {
			chain, view, sets := withdrawalRun(t, &tc)
			// The reactor takes the per-prefix run only for two or more
			// announced prefixes: Chain.Run alone decides every other case.
			if split := chain.NeedsPrefixSplit(view, sets); split != tc.perPrefix {
				t.Fatalf("NeedsPrefixSplit = %v, want %v", split, tc.perPrefix)
			}
			outcome := chain.Run(view, sets)
			if outcome.Action != tc.whole {
				t.Fatalf("outcome %+v, want action %d", outcome, tc.whole)
			}
			if outcome.Failed {
				t.Fatalf("outcome %+v: the statement failed, it did not decide", outcome)
			}
			if n := withdrawnDrops(sets.Folded()); n != 0 {
				t.Fatalf("the statement dropped %d withdrawn entries, want 0: a withdrawal is never refused", n)
			}
			if testRefusals != tc.refusals {
				t.Fatalf("counted %d refusals, want %d: only an announced prefix reaches a rule", testRefusals, tc.refusals)
			}
			if !slices.Equal(testReports, tc.reports) {
				t.Fatalf("decision lines %+v, want %+v: the line counts and lists announced prefixes only", testReports, tc.reports)
			}
		})
	}
}

// TestRunGroupedAndRunAgreeBesideWithdrawals proves the per-prefix run
// (Chain.RunGrouped) and the whole-UPDATE run (Chain.Run) follow one rule on
// an UPDATE that withdraws beside two or more announcements: neither judges
// the withdrawn prefix, so they count the same refusals and write the same
// decision line, and neither drops a withdrawn entry.
//
// VALIDATES: the operator reads one line and one count for an UPDATE whichever
// run decided it.
// PREVENTS: the two runs disagreeing on accepted, rejected or the listed
// prefixes; either run dropping a withdrawal.
// Method: the same chain and UPDATE through each run, compared, then against
// the case's fixed expectation. Where the statement refuses every
// announcement the two runs answer differently by design, and both keep the
// withdrawal: Chain.Run rejects the UPDATE, which the reactor turns into the
// withdrawal of every route it names, and RunGrouped accepts it with every
// announcement dropped (buildWithdrawalOnlyGroup).
func TestRunGroupedAndRunAgreeBesideWithdrawals(t *testing.T) {
	for _, tc := range withdrawalCases() {
		if !tc.perPrefix {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			chain, view, sets := withdrawalRun(t, &tc)
			chain.Run(view, sets)
			wholeRefusals, wholeReports := testRefusals, slices.Clone(testReports)

			chain, view, sets = withdrawalRun(t, &tc)
			if !chain.NeedsPrefixSplit(view, sets) {
				t.Fatal("NeedsPrefixSplit = false, want the per-prefix path")
			}
			grouped, ok := chain.RunGrouped(view, sets, nil)
			if !ok {
				t.Fatal("RunGrouped declined the UPDATE")
			}
			if grouped.Outcome.Action != OutcomeAccept {
				t.Fatalf("grouped outcome %+v, want accept: the withdrawal travels on", grouped.Outcome)
			}
			if n := withdrawnDrops(&grouped.DeniedSets); n != 0 {
				t.Fatalf("the denied subset drops %d withdrawn entries, want 0", n)
			}
			for i := range grouped.Groups {
				if n := withdrawnDrops(&grouped.Groups[i].Sets); n != 0 {
					t.Fatalf("group %d drops %d withdrawn entries, want 0", i, n)
				}
			}
			if testRefusals != wholeRefusals {
				t.Fatalf("RunGrouped counted %d refusals, Chain.Run %d, for the same UPDATE", testRefusals, wholeRefusals)
			}
			if !slices.Equal(testReports, wholeReports) {
				t.Fatalf("RunGrouped wrote %+v, Chain.Run %+v, for the same UPDATE", testReports, wholeReports)
			}
			if testRefusals != tc.refusals {
				t.Fatalf("counted %d refusals, want %d", testRefusals, tc.refusals)
			}
			if !slices.Equal(testReports, tc.reports) {
				t.Fatalf("decision lines %+v, want %+v", testReports, tc.reports)
			}
		})
	}
}
