package priority

import (
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/le/coord"
)

// VALIDATES: le coord host priority list, set, and clean manage priority rules
// per host and recompute queued auto-priority waiter positions.
func TestPriorityListSetClean(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZE_COORD_STATE_DIR", dir)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	// Default claude host has vpp rule.
	val, code := Answer(nil)
	if code != 0 {
		t.Fatalf("list exit = %d, want 0", code)
	}
	listRep, ok := val.(RuleListReport)
	if !ok {
		t.Fatalf("list type = %T, want RuleListReport", val)
	}
	if got := len(listRep.Rules); got != 1 || listRep.Rules[0].Name != "vpp" {
		t.Fatalf("default rules = %+v, want [vpp]", listRep.Rules)
	}

	// Seed two queued waiters: w1 normal, w2 mentions "fleet".
	if err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		hs := coord.EnsureHost(st, "claude")
		hs.Queue = []coord.Waiter{
			{Agent: "w1", Purpose: "bgp", RequestedAt: 100, Priority: 0, PriorityMode: "auto"},
			{Agent: "w2", Purpose: "fleet ui", RequestedAt: 200, Priority: 0, PriorityMode: "auto"},
		}
		return true, nil
	}); err != nil {
		t.Fatalf("seed queue: %v", err)
	}

	// Add fleet priority rule; w2 should be promoted ahead of w1 in queue order.
	setVal, code := Answer([]string{verbSet, kwHost, "claude", kwName, "fleet", kwKeywords, "fleet", kwPriority, "20"})
	if code != 0 {
		t.Fatalf("set exit = %d, want 0", code)
	}
	setRep, ok := setVal.(RuleMutationReport)
	if !ok {
		t.Fatalf("set type = %T, want RuleMutationReport", setVal)
	}
	if !setRep.Reordered {
		t.Fatal("expected Reordered=true after adding matching rule")
	}

	// Clean named rule.
	cleanVal, code := Answer([]string{verbClean, kwHost, "claude", kwName, "fleet"})
	if code != 0 {
		t.Fatalf("clean named exit = %d, want 0", code)
	}
	cleanRep, ok := cleanVal.(RuleMutationReport)
	if !ok {
		t.Fatalf("clean type = %T, want RuleMutationReport", cleanVal)
	}
	if cleanRep.Removed != 1 {
		t.Fatalf("removed = %d, want 1", cleanRep.Removed)
	}

	// Clean all rules.
	cleanAll, code := Answer([]string{verbClean, kwHost, "claude"})
	if code != 0 {
		t.Fatalf("clean all exit = %d, want 0", code)
	}
	cleanAllRep, ok := cleanAll.(RuleMutationReport)
	if !ok {
		t.Fatalf("clean all type = %T, want RuleMutationReport", cleanAll)
	}
	if len(cleanAllRep.Rules) != 0 {
		t.Fatalf("rules remaining = %+v, want empty", cleanAllRep.Rules)
	}
}
