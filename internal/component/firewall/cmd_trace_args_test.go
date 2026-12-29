// Design: docs/architecture/firewall/README.md -- show firewall trace reads the leaves ze-firewall-cmd declares
// Related: cmd_trace.go -- traceArg, parseTraceQuery

package firewall

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang" // Registers the model's argument definitions every route judges against.
	"github.com/ze-software/ze/internal/component/plugin"
)

// cmdTraceUnderTest is the command path whose YANG leaves judge each line.
const cmdTraceUnderTest = "show firewall trace"

// storeTraceTable applies one table, edge, for the length of the test. Its
// default entry chain is input, which drops all but TCP port 22.
func storeTraceTable(t *testing.T) {
	t.Helper()
	prev := LastApplied()
	t.Cleanup(func() { StoreLastApplied(prev) })
	StoreLastApplied([]Table{{
		Name:   "ze_edge",
		Family: FamilyInet,
		Chains: []Chain{
			{
				Name: "input", IsBase: true, Type: ChainFilter, Hook: HookInput, Policy: PolicyDrop,
				Terms: []Term{{
					Name: "allow-ssh",
					Matches: []Match{
						MatchProtocol{Protocol: "tcp"},
						MatchDestinationPort{Ranges: []PortRange{{Lo: 22, Hi: 22}}},
					},
					Actions: []Action{Accept{}},
				}},
			},
			{Name: "forward", IsBase: true, Type: ChainFilter, Hook: HookForward, Priority: 10, Policy: PolicyAccept},
		},
	}})
}

// traceLine judges words as every dispatch route does and answers what the
// handler returned for them.
func traceLine(t *testing.T, words []string) plugin.Map {
	t.Helper()
	validated, err := command.ValidateModelArgs(cmdTraceUnderTest, words, nil)
	if err != nil {
		t.Fatalf("%q: the model refused the line: %v", words, err)
	}
	resp, err := handleShowFirewallTrace(nil, validated)
	if err != nil {
		t.Fatalf("%q: handler error: %v", words, err)
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("%q: status %q (error %q), want %q", words, resp.Status, resp.Error, plugin.StatusDone)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("%q: payload is %T, want plugin.Map", words, resp.Data)
	}
	return data
}

// VALIDATES: the table typed bare, as the published usage writes it, and the
// table typed after its keyword trace the same packet, alone and beside
// keyword leaves that decide the chain and the verdict.
// PREVENTS: the model accepting a bare table that the handler then refuses as
// a missing table argument.
func TestTraceReadsTheTableBareOrByKeyword(t *testing.T) {
	storeTraceTable(t)

	for _, tc := range []struct {
		name    string
		words   []string
		chain   string
		verdict string
		term    string // "" when the chain's policy decides.
	}{
		{"bare table", []string{"edge"}, "input", verdictDrop, ""},
		{"table keyword", []string{"table", "edge"}, "input", verdictDrop, ""},
		{"bare table then keyword leaves", []string{"edge", "protocol", "tcp", "destination-port", "22"}, "input", verdictAccept, "allow-ssh"},
		{"table keyword then keyword leaves", []string{"table", "edge", "protocol", "tcp", "destination-port", "22"}, "input", verdictAccept, "allow-ssh"},
		{"bare table then chain", []string{"edge", "chain", "forward"}, "forward", verdictAccept, ""},
		{"keyword leaves then bare table", []string{"protocol", "tcp", "destination-port", "22", "edge"}, "input", verdictAccept, "allow-ssh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := traceLine(t, tc.words)
			if data["table"] != "edge" {
				t.Errorf("table = %v, want edge", data["table"])
			}
			if data["chain"] != tc.chain {
				t.Errorf("chain = %v, want %s", data["chain"], tc.chain)
			}
			if data["verdict"] != tc.verdict {
				t.Errorf("verdict = %v, want %s", data["verdict"], tc.verdict)
			}
			if tc.term == "" {
				if data["default-policy"] != true {
					t.Errorf("default-policy = %v, want true", data["default-policy"])
				}
				return
			}
			if data["matched-term"] != tc.term {
				t.Errorf("matched-term = %v, want %s", data["matched-term"], tc.term)
			}
		})
	}
}

// VALIDATES: a line with no table is refused, and the refusal names table.
// PREVENTS: a keyword leaf's value being read as the table.
func TestTraceRefusesALineWithNoTable(t *testing.T) {
	for _, words := range [][]string{nil, {"protocol", "tcp"}} {
		_, err := command.ValidateModelArgs(cmdTraceUnderTest, words, nil)
		var missing *command.MissingArgumentError
		if !errors.As(err, &missing) {
			t.Fatalf("%q: error = %v, want a missing argument", words, err)
		}
		if missing.Leaf != traceLeafTable {
			t.Errorf("%q: missing leaf = %q, want %q", words, missing.Leaf, traceLeafTable)
		}
	}
}

// VALIDATES: the fix every trace refusal prints is a line that runs once its
// placeholders are filled in.
// PREVENTS: a refusal sending the operator to a form that is refused again.
func TestTraceFixTextIsALineThatRuns(t *testing.T) {
	storeTraceTable(t)

	line, found := strings.CutPrefix(traceUsageFix, "ze "+cmdTraceUnderTest+" ")
	if !found {
		t.Fatalf("fix %q does not start with the command", traceUsageFix)
	}
	filled := strings.NewReplacer("<table-name>", "edge", "<ip>", "192.0.2.1", "<port>", "22").Replace(line)
	if data := traceLine(t, strings.Fields(filled)); data["matched-term"] != "allow-ssh" {
		t.Errorf("matched-term = %v, want allow-ssh", data["matched-term"])
	}
}
