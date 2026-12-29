// Design: docs/architecture/cli/error-surface.md -- the fix line stays last
// Related: executor.go -- withIncompleteRollback
// Related: orchestrator.go -- rollBackWithin

package transaction

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
)

// TestRolledBackErrorEndsWithTheFix adds to a refusal an undo that failed and then
// the outcome of the rollback, as a commit that fails twice does.
//
// VALIDATES: each is said, above the one fix, and errors.As still finds the refusal
// and the incomplete rollback.
// PREVENTS: "Rollback: ..." after the command the operator is to type.
func TestRolledBackErrorEndsWithTheFix(t *testing.T) {
	refusal := opererr.New("cannot listen on 192.0.2.10:179", "no interface has it", "set bgp peer paris connection local ip 192.0.2.1")
	err := withIncompleteRollback(refusal, errors.New("undo of the listener failed"))
	err = opererr.Join(err, errors.New(rollbackLinePrefix+"iface did not answer"))

	lines := strings.Split(err.Error(), "\n")
	want := []string{
		"cannot listen on 192.0.2.10:179", "no interface has it", "undo of the listener failed",
		"Rollback: iface did not answer", "fix: set bgp peer paris connection local ip 192.0.2.1",
	}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Fatalf("error = %q, want %q", lines, want)
	}
	if found, ok := errors.AsType[*opererr.Error](err); !ok || found != refusal {
		t.Error("the refusal is not in the chain")
	}
	if _, ok := errors.AsType[*IncompleteRollbackError](err); !ok {
		t.Error("the incomplete rollback is not in the chain")
	}
}

// TestRefusedApplyEndsWithItsFix runs a transaction that a plugin refuses to apply, in
// the text of an operator error.
//
// VALIDATES: the error of the transaction says what the rollback did, above the fix.
// PREVENTS: rollBackWithin writing the outcome after the command.
func TestRefusedApplyEndsWithItsFix(t *testing.T) {
	const fix = "fix: set interface dummy d0 address 192.0.2.1/32"
	gw := newTestGateway()
	bgp := testParticipant{name: "bgp", configRoots: []string{"bgp"}}
	iface := testParticipant{name: "iface", configRoots: []string{"interface"}, applyErr: "cannot add the address\nthe kernel refused it\n" + fix}
	orch := newTestOrchestrator(t, gw, []testParticipant{bgp, iface})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan *TxResult, 1)
	go func() {
		done <- orch.Execute(ctx, map[string][]DiffSection{"bgp": {{Root: "bgp"}}, "interface": {{Root: "interface"}}})
	}()
	txID := orch.TransactionID()
	waitForEmit(t, gw, EventVerifyFor("bgp"))
	bgp.respondVerify(gw, txID)
	iface.respondVerify(gw, txID)
	waitForEmit(t, gw, EventApplyFor("bgp"))
	bgp.respondApply(gw, txID)
	iface.respondApply(gw, txID)
	waitForEmit(t, gw, EventRollback)
	bgp.respondRollback(gw, txID)
	iface.respondRollback(gw, txID)

	result := <-done
	if result.State != StateRolledBack {
		t.Fatalf("state = %s, want %s", result.State, StateRolledBack)
	}
	text := result.Err.Error()
	if !strings.HasSuffix(text, "\n"+fix) || !strings.Contains(text, "\n"+rollbackLinePrefix) {
		t.Fatalf("error = %q, want the rollback above %q", text, fix)
	}
}
