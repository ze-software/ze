package firewall

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/drift"
)

func inputKindTables(kind string) []Table {
	return []Table{{
		Name:   "ze_arrival",
		Family: FamilyInet,
		Chains: []Chain{{
			Name: "arrival", IsBase: true, Type: ChainFilter, Hook: HookPrerouting, Policy: PolicyAccept,
			Terms: []Term{{
				Name:    "instance",
				Matches: []Match{MatchInputInterfaceKind{Kind: kind}},
				Actions: []Action{Return{}},
			}},
		}},
	}}
}

// VALIDATES: spec-vrf-3-linux-instances AC-5 -- the validation, the trace, the drift
// check and the audit each know the match on the kind of the input device.
// Method: one table with the match through each reader. The backend of the drift check
// answers what the kernel backend reads back: the chain and the name of the term, with
// no match. A backend that lost the term is the positive control.
// PREVENTS: a reader that takes the match for an unknown one, or that reports drift
// for a rule that is in the kernel.
func TestInputKindMatchReaders(t *testing.T) {
	tables := inputKindTables("vrf")

	if err := ValidateTables(tables); err != nil {
		t.Errorf("validation refuses the kind vrf: %v", err)
	}
	if err := ValidateTables(inputKindTables(strings.Repeat("k", 15))); err != nil {
		t.Errorf("validation refuses a kind of 15 bytes: %v", err)
	}
	for _, kind := range []string{"", strings.Repeat("k", 16)} {
		err := ValidateTables(inputKindTables(kind))
		if err == nil || !strings.Contains(err.Error(), "input-interface kind") {
			t.Errorf("validation of the kind %q = %v, want a refusal that names the match", kind, err)
		}
	}

	res, opErr := EvaluatePacket(tables, TraceQuery{Table: "arrival", Protocol: "tcp", InInterface: "red"})
	if opErr != nil {
		t.Fatalf("trace: %v", opErr)
	}
	if !res.Incomplete || len(res.Steps) != 1 || !res.Steps[0].Unevaluated {
		t.Fatalf("trace = %+v, want one step that is not evaluated", res)
	}
	for _, want := range []string{"input-interface kind vrf", "not the kind of its device"} {
		if !strings.Contains(res.Steps[0].Reason, want) {
			t.Errorf("the reason of the trace is %q, want it to say %q", res.Steps[0].Reason, want)
		}
	}

	readBack := inputKindTables("vrf")
	readBack[0].Chains[0].Terms = []Term{{Name: "instance"}}
	b := &driftTestBackend{tables: readBack}
	setupFirewallDriftTest(t, b)
	StoreLastApplied(tables)
	if out := checkFirewallDrift(); out.Status != string(drift.StatusClean) || out.Checked != 1 {
		t.Errorf("drift check = %+v, want one clean table", out)
	}
	if findings, err := AuditTables(); err != nil || findings != 0 {
		t.Errorf("audit = %d findings, %v; want none", findings, err)
	}
	b.tables[0].Chains[0].Terms = nil
	if out := checkFirewallDrift(); out.Status != string(drift.StatusDrifted) {
		t.Errorf("drift check with the term gone = %+v, want drift", out)
	}
}
