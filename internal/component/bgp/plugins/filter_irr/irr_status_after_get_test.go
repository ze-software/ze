// Design: docs/architecture/bgp/filter-irr.md — show bgp irr | get <branch> | status, and | status | get
// Related: command.go — showIRRWithPipes, renderIRRStatus, renderIRRPrefixes

package filter_irr

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// newStatusAfterGetIRRPlugin holds IRR state on both sides of `| get prefixes`:
// two ASNs with stored lists (four prefix rows between them, three IPv4 and
// one IPv6), one ASN still pending, and one whose read failed. The pending and
// failed ASNs are entries with no prefix row, so they are outside the branch.
func newStatusAfterGetIRRPlugin() *irrPlugin {
	return &irrPlugin{
		byASN: map[uint32]*asnState{
			65001: {
				asn:       65001,
				asSet:     "AS-ONE",
				pointer:   store.Pointer{Server: "whois.example.net", Generation: 1},
				v4Count:   2,
				v6Count:   1,
				peerAddrs: []string{"192.0.2.1"},
				list: &irrPrefixList{entries: []prefixEntry{
					{prefix: netip.MustParsePrefix("198.51.100.0/24"), ge: 24, le: 24},
					{prefix: netip.MustParsePrefix("203.0.113.0/24"), ge: 24, le: 24},
					{prefix: netip.MustParsePrefix("2001:db8::/32"), ge: 32, le: 48},
				}},
			},
			65002: {
				asn:       65002,
				asSet:     "AS-TWO",
				pointer:   store.Pointer{Server: "whois.example.net", Generation: 1},
				v4Count:   1,
				peerAddrs: []string{"192.0.2.2"},
				list: &irrPrefixList{entries: []prefixEntry{
					{prefix: netip.MustParsePrefix("192.0.2.0/24"), ge: 24, le: 24},
				}},
			},
			65003: {
				asn:       65003,
				asSet:     "AS-PENDING",
				peerAddrs: []string{"192.0.2.3"},
			},
			65004: {
				asn:       65004,
				asSet:     "AS-BROKEN",
				readErr:   "irr dataset: digest mismatch",
				peerAddrs: []string{"192.0.2.4"},
			},
		},
	}
}

// VALIDATES: `show bgp irr | get prefixes | status` answers the status of the
// prefixes branch the `| get` selected, not of the whole IRR state. A pipe
// operation works on the answer of the command before it
// (docs/architecture/api/commands.md, Design decisions, the row "A pipe
// operation works on the answer of the command before it"), so `| status`
// here describes the prefix rows. Those rows carry no state or health field
// for a status to count, so the status of the branch is its row count, the
// answer the catalog `| status` gives for any row list (buildRowListStatus):
// exactly {"count":4}, the four prefix rows of AS65001 and AS65002.
// PREVENTS: the handler answering `| status` over every enrolled ASN (four
// ASNs, two ok, one pending, one error) when the operator asked for the status
// of the prefixes branch, so the `| get` typed before it is silently ignored.
func TestIRRStatusAfterGetCoversTheBranch(t *testing.T) {
	registerIRRPipesForTest(t)

	// The dispatcher accepts the line and hands both operations, in typed
	// order, to this plugin's handler.
	const line = "show bgp irr | get prefixes | status"
	if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg != "" {
		t.Fatalf("pipe chain %q refused before the plugin: %s", line, errMsg)
	}

	plug := newStatusAfterGetIRRPlugin()
	st, data, err := plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{
		{Name: pipeOpGet, Args: []string{branchPrefixes}},
		{Name: pipeOpStatus},
	})
	if err != nil {
		t.Fatalf("%s: unexpected error: %v", line, err)
	}
	if st != statusDone {
		t.Fatalf("%s: status = %q, want %q", line, st, statusDone)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("%s: marshal answer: %v", line, err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%s: answer is not one JSON object: %v (%s)", line, err, raw)
	}

	if len(got) != 1 {
		t.Errorf("%s = %s, want exactly {\"count\":4}: the status of the prefixes branch, not of every ASN", line, raw)
	}
	if got["count"] != float64(4) {
		t.Errorf("%s count = %v, want 4 (the prefix rows of AS65001 and AS65002); answer %s", line, got["count"], raw)
	}
	for _, wholeSubject := range []string{"total-asns", "ok", "pending", "error", "entries"} {
		if _, leaked := got[wholeSubject]; leaked {
			t.Errorf("%s carries %q, a count over every enrolled ASN that ignores the | get; answer %s", line, wholeSubject, raw)
		}
	}
}

// VALIDATES: a `| get` typed after `| status` reads the status answer, so
// `show bgp irr | status | get ok` answers exactly 2, the ASNs whose stored
// list is enforced (AS65001 and AS65002; AS65003 is pending, AS65004 failed).
// The dispatcher hands the plugin `| status` alone, since the view replaced
// its answer, and runs the generic `| get ok` over that answer.
// PREVENTS: the `| get` typed after the view handed to the plugin, or
// dropped from the answer.
func TestIRRGetAfterStatusReadsTheStatus(t *testing.T) {
	registerIRRPipesForTest(t)

	const input = "show bgp irr | status | get ok"
	line, err := command.ReadDispatchLine(input)
	if err != nil {
		t.Fatalf("%s: %v", input, err)
	}
	if refusal := line.ResidualRefusal(); refusal != nil {
		t.Fatalf("pipe chain %q refused before the plugin: %v", input, refusal)
	}
	declared := line.DeclaredOperations()
	if len(declared) != 1 || declared[0].Name != pipeOpStatus {
		t.Fatalf("%s handed the plugin %+v, want | status alone", input, declared)
	}

	plug := newStatusAfterGetIRRPlugin()
	st, data, err := plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{
		{Name: declared[0].Name, Args: declared[0].Args},
	})
	if err != nil {
		t.Fatalf("%s: unexpected error: %v", input, err)
	}
	if st != statusDone {
		t.Fatalf("%s: status = %q, want %q", input, st, statusDone)
	}
	document, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("%s: marshal answer: %v", input, err)
	}
	rendered, _, failure := line.ApplyAnswerStep(string(document))
	if failure != "" {
		t.Fatalf("%s: the generic | get ok refused the status answer: %s", input, failure)
	}
	var got any
	if err := json.Unmarshal([]byte(rendered), &got); err != nil {
		t.Fatalf("%s: answer is not JSON: %v (%s)", input, err, rendered)
	}
	if got != float64(2) {
		t.Errorf("%s = %s, want 2 (the ok count of the status answer)", input, rendered)
	}
}

// TestIRROperationAfterViewIsAnInternalFault asks what `show bgp irr`
// answers when handed an operation after its view, which the dispatcher
// never hands: a second view, or a `| get` the generic runs over the view's
// answer.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": a second view is refused as two views (command.TwoViewsFault), any
// other operation as one typed after the view (command.AfterViewFault).
// PREVENTS: the plugin answering the first view and dropping what follows
// it, a silently wrong answer to a fault between the dispatcher and it.
func TestIRROperationAfterViewIsAnInternalFault(t *testing.T) {
	plug := newStatusAfterGetIRRPlugin()
	for _, tc := range []struct {
		name  string
		pipes []sdk.PipeOperation
		want  string
	}{
		{"status then summary", []sdk.PipeOperation{{Name: pipeOpStatus}, {Name: pipeOpSummary}},
			command.TwoViewsFault(cmdShowIRR, pipeOpStatus, pipeOpSummary).Error()},
		{"summary then status", []sdk.PipeOperation{{Name: pipeOpSummary}, {Name: pipeOpStatus}},
			command.TwoViewsFault(cmdShowIRR, pipeOpSummary, pipeOpStatus).Error()},
		{"status then get", []sdk.PipeOperation{{Name: pipeOpStatus}, {Name: pipeOpGet, Args: []string{"ok"}}},
			command.AfterViewFault(cmdShowIRR, pipeOpStatus, pipeOpGet).Error()},
	} {
		st, _, err := plug.handleCommandWithPipes(cmdShowIRR, nil, tc.pipes)
		if err == nil {
			t.Fatalf("%s: handed to the plugin, answered no error", tc.name)
		}
		if st != statusError {
			t.Errorf("%s: status = %q, want %q", tc.name, st, statusError)
		}
		if err.Error() != tc.want {
			t.Errorf("%s: error = %q, want %q", tc.name, err.Error(), tc.want)
		}
	}
}
