package filter_prefix

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
)

// captureLogger points the package logger at a text handler of level and
// answers what it writes. It swaps a package variable, so a test using it
// MUST NOT run in parallel.
func captureLogger(t *testing.T, level slog.Level) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	captured := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: level}))
	old := logger
	logger = func() *slog.Logger { return captured }
	t.Cleanup(func() { logger = old })
	return &buf
}

// runFromPeer runs chain over update as a live import from 192.0.2.9, or as
// a display-only trace when trace is set.
func runFromPeer(t *testing.T, chain *policychain.Chain, nlri []byte, trace bool) {
	t.Helper()
	var view policyview.View
	view.Reset(bgpUpdate(t, nil, nil, nlri), policyview.Session{})
	defer view.Clear()
	sets := new(policychain.RunSets)
	sets.SetRoute(policychain.ExternalRoute{Direction: "import", Peer: "192.0.2.9"})
	if trace {
		chain.Trace(&view, sets, func(policychain.MemberTrace) {})
		return
	}
	chain.Run(&view, sets)
}

// TestBGPMatchLogsPrefixListDecision proves a match naming a prefix-list
// writes the line the list's own filter wrote for each decision
// (handleFilterUpdate): one Info line per UPDATE on the package's logger,
// naming the verdict, the list as filter=, the peer, the judged prefixes,
// and for a modify the accepted and rejected counts. Method: capture the
// logger at Info and run an accepted, a rejected and a mixed UPDATE.
func TestBGPMatchLogsPrefixListDecision(t *testing.T) {
	chain := matchChain(t)
	cases := []struct {
		name string
		nlri []byte
		want []string
	}{
		{"accept", []byte{24, 10, 1, 0}, []string{`msg="prefix-list accept"`, "nlri=10.1.0.0/24"}},
		{"reject", []byte{24, 192, 0, 2}, []string{`msg="prefix-list reject"`, "nlri=192.0.2.0/24"}},
		{"modify", []byte{24, 10, 1, 0, 24, 192, 0, 2},
			[]string{`msg="prefix-list modify"`, "accepted=1 rejected=1", `nlri="10.1.0.0/24 192.0.2.0/24"`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := captureLogger(t, slog.LevelInfo)
			runFromPeer(t, chain, tc.nlri, false)
			line := buf.String()
			if n := strings.Count(line, "\n"); n != 1 {
				t.Fatalf("wrote %d lines, want 1: %q", n, line)
			}
			for _, want := range append(tc.want, "level=INFO", "filter=protected", "peer=192.0.2.9") {
				if !strings.Contains(line, want) {
					t.Fatalf("line %q lacks %q", line, want)
				}
			}
		})
	}
}

// runGroupedFromPeer runs chain over update as a live import from 192.0.2.9
// through the per-prefix path the reactor takes for a multi-prefix UPDATE
// (Chain.RunGrouped, filter_library.go), and fails when the chain declines it.
func runGroupedFromPeer(t *testing.T, chain *policychain.Chain, nlri []byte) {
	t.Helper()
	var view policyview.View
	view.Reset(bgpUpdate(t, nil, nil, nlri), policyview.Session{})
	defer view.Clear()
	sets := new(policychain.RunSets)
	sets.SetRoute(policychain.ExternalRoute{Direction: "import", Peer: "192.0.2.9"})
	if !chain.NeedsPrefixSplit(&view, sets) {
		t.Fatal("NeedsPrefixSplit = false, want the per-prefix path")
	}
	if _, ok := chain.RunGrouped(&view, sets, nil); !ok {
		t.Fatal("RunGrouped declined the UPDATE")
	}
}

// decisionLines answers the lines buf holds, each without its leading
// time= field, so the lines of two runs compare.
func decisionLines(buf *bytes.Buffer) []string {
	text := strings.TrimSuffix(buf.String(), "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		_, rest, _ := strings.Cut(line, " ")
		lines[i] = rest
	}
	return lines
}

// twoStatementChain compiles a chain of two statements, each naming its own
// prefix-list: "wide" passes 10.0.0.0/8 ge 16 le 24 on (continue) and denies
// the rest, then "narrow" accepts 10.1.0.0/16 le 24 and denies the rest.
func twoStatementChain(t *testing.T) *policychain.Chain {
	t.Helper()
	statement := func(list, action string) map[string]any {
		return map[string]any{
			"default": "deny",
			"rule": map[string]any{
				"r1": map[string]any{"when": map[string]any{filterTypeName: list}, "action": action},
			},
		}
	}
	reg, err := policy.NewRegistry(
		policy.Instance{Name: "wide", Type: policy.StatementFilterType, Config: statement("protected", "continue")},
		policy.Instance{Name: "narrow", Type: policy.StatementFilterType, Config: statement("ten-one", "accept")},
	)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	reg.AddData(filterTypeName, "protected", map[string]any{"entry": map[string]any{
		"allow-10": map[string]any{"prefix": "10.0.0.0/8", "ge": "16", "le": "24"}}})
	reg.AddData(filterTypeName, "ten-one", map[string]any{"entry": map[string]any{
		"allow-10-1": map[string]any{"prefix": "10.1.0.0/16", "le": "24"}}})
	members := []policychain.Member{{Name: "wide"}, {Name: "narrow"}}
	chain, err := policychain.Compile(testAttachmentBGP, reg, members, policy.FinalAccept, policychain.Bases{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return chain
}

// TestBGPMatchGroupedLogsPrefixListDecision proves the per-prefix path the
// reactor takes for a multi-prefix UPDATE (Chain.RunGrouped) writes the
// decision lines Chain.Run writes for the same UPDATE: the same lines, with
// the same verdict, counts and judged prefixes in walk order, one per
// statement in member order. PREVENTS: a multi-prefix UPDATE judged with no
// decision line (prefix-filter-modify-partial.ci). Method: capture the logger
// at Info, run each UPDATE through Chain.Run, then through Chain.RunGrouped,
// check the Run lines against the table, and require the RunGrouped lines to
// equal them; the two-statement chain pins the order and one line per member.
func TestBGPMatchGroupedLogsPrefixListDecision(t *testing.T) {
	cases := []struct {
		name  string
		chain *policychain.Chain
		nlri  []byte
		want  [][]string // per line, in order
	}{
		{"accept", matchChain(t), []byte{24, 10, 1, 0, 24, 10, 2, 0},
			[][]string{{`msg="prefix-list accept"`, "filter=protected", `nlri="10.1.0.0/24 10.2.0.0/24"`}}},
		{"reject", matchChain(t), []byte{24, 192, 0, 2, 24, 198, 51, 100},
			[][]string{{`msg="prefix-list reject"`, "filter=protected", `nlri="192.0.2.0/24 198.51.100.0/24"`}}},
		{"modify", matchChain(t), []byte{24, 10, 1, 0, 24, 192, 0, 2},
			[][]string{{`msg="prefix-list modify"`, "filter=protected", "accepted=1 rejected=1",
				`nlri="10.1.0.0/24 192.0.2.0/24"`}}},
		{"two statements", twoStatementChain(t), []byte{24, 10, 1, 0, 24, 10, 2, 0, 24, 192, 0, 2},
			[][]string{
				{`msg="prefix-list modify"`, "filter=protected", "accepted=2 rejected=1",
					`nlri="10.1.0.0/24 10.2.0.0/24 192.0.2.0/24"`},
				{`msg="prefix-list modify"`, "filter=ten-one", "accepted=1 rejected=1",
					`nlri="10.1.0.0/24 10.2.0.0/24"`},
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := captureLogger(t, slog.LevelInfo)
			runFromPeer(t, tc.chain, tc.nlri, false)
			whole := decisionLines(buf)
			if len(whole) != len(tc.want) {
				t.Fatalf("Run wrote %d lines, want %d: %q", len(whole), len(tc.want), whole)
			}
			for i, wants := range tc.want {
				for _, want := range append(wants, "level=INFO", "peer=192.0.2.9") {
					if !strings.Contains(whole[i], want) {
						t.Fatalf("Run line %d %q lacks %q", i, whole[i], want)
					}
				}
			}

			buf.Reset()
			runGroupedFromPeer(t, tc.chain, tc.nlri)
			grouped := decisionLines(buf)
			if len(grouped) != len(whole) {
				t.Fatalf("RunGrouped wrote %d lines, want the %d Run wrote: %q", len(grouped), len(whole), grouped)
			}
			for i := range whole {
				if grouped[i] != whole[i] {
					t.Fatalf("RunGrouped line %d = %q, want Run's %q", i, grouped[i], whole[i])
				}
			}
		})
	}
}

// TestBGPMatchTraceLogsNothing proves a display-only run (show policy test)
// writes no decision line: no route is refused. Method: a mixed UPDATE
// through Chain.Trace with the logger captured at Debug.
func TestBGPMatchTraceLogsNothing(t *testing.T) {
	chain := matchChain(t)
	buf := captureLogger(t, slog.LevelDebug)
	runFromPeer(t, chain, []byte{24, 10, 1, 0, 24, 192, 0, 2}, true)
	if buf.Len() != 0 {
		t.Fatalf("a trace wrote %q, want nothing", buf.String())
	}
}

// TestBGPMatchLogDisabledAllocatesNothing proves the decision line costs no
// allocation when its level is off. Method: the logger at Warn, then
// testing.AllocsPerRun over a mixed UPDATE that drops a prefix.
func TestBGPMatchLogDisabledAllocatesNothing(t *testing.T) {
	chain := matchChain(t)
	buf := captureLogger(t, slog.LevelWarn)
	update := bgpUpdate(t, nil, nil, []byte{24, 10, 1, 0, 24, 192, 0, 2})
	var view policyview.View
	sets := new(policychain.RunSets)
	run := func() {
		view.Reset(update, policyview.Session{})
		sets.SetRoute(policychain.ExternalRoute{Direction: "import", Peer: "192.0.2.9"})
		if outcome := chain.Run(&view, sets); outcome.Action != policychain.OutcomeAccept {
			t.Fatalf("outcome = %+v, want accept with drops", outcome)
		}
		view.Clear()
	}
	run()
	if allocs := testing.AllocsPerRun(100, run); allocs != 0 {
		t.Fatalf("a run allocates %.1f times with the line off, want 0", allocs)
	}
	if buf.Len() != 0 {
		t.Fatalf("wrote %q at Warn, want nothing", buf.String())
	}
}
