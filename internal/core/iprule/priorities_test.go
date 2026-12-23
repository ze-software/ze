package iprule

import (
	"slices"
	"testing"
)

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- the one table of rule priorities: its
// rows are those of the spec, in order, no two of them overlap, and the priority of
// the local rule is the only one a named instance changes.
// Method: compare both tables with literal numbers, then remove the local row from
// each and compare the rest.
// PREVENTS: an owner's band moving over another's, or an instance that moves the rules
// of MPLS, of the operator or of the policies.
func TestRuleLayout(t *testing.T) {
	rest := []RuleBand{
		{PriorityRange{1010, 1010}, RuleUseMPLSSelector},
		{PriorityRange{1011, 1011}, RuleUseMPLSGuard},
		{PriorityRange{1100, 9999}, RuleUseOperator},
		{PriorityRange{10000, 19999}, RuleUseDefaultPolicy},
		{PriorityRange{20000, 29999}, RuleUseOperator},
		{PriorityRange{30000, 30000}, RuleUseIPsecSourceGuard},
		{PriorityRange{30001, 32765}, RuleUseOperator},
		{PriorityRange{32766, 32766}, RuleUseMain},
		{PriorityRange{32767, 32767}, RuleUseDefault},
	}
	members := RuleBand{PriorityRange{100, 999}, RuleUseMemberPolicy}
	l3mdev := RuleBand{PriorityRange{1000, 1000}, RuleUseL3mdev}
	want := map[bool][]RuleBand{
		false: append([]RuleBand{{PriorityRange{0, 0}, RuleUseLocal}, members, l3mdev}, rest...),
		true:  append([]RuleBand{members, l3mdev, {PriorityRange{1001, 1001}, RuleUseLocal}}, rest...),
	}
	for withInstance, bands := range want {
		got := RuleLayout(withInstance)
		if !slices.Equal(got, bands) {
			t.Errorf("RuleLayout(%v) = %v, want %v", withInstance, got, bands)
		}
		for i := range got {
			if got[i].First > got[i].Last {
				t.Errorf("RuleLayout(%v) row %d is empty: %v", withInstance, i, got[i])
			}
			if i > 0 && got[i].First <= got[i-1].Last {
				t.Errorf("RuleLayout(%v): %v overlaps %v", withInstance, got[i], got[i-1])
			}
		}
	}

	notLocal := func(bands []RuleBand) []RuleBand {
		return slices.DeleteFunc(bands, func(b RuleBand) bool { return b.Use == RuleUseLocal })
	}
	if without, with := notLocal(RuleLayout(false)), notLocal(RuleLayout(true)); !slices.Equal(without, with) {
		t.Errorf("an instance changes more than the local rule: %v without, %v with", without, with)
	}
}

// VALIDATES: OperatorPriority accepts the two operator ranges and nothing else.
// Method: ask for every priority from -1 to past the last, and compare with the rows
// RuleLayout gives to the operator.
// PREVENTS: an operator rule at the priority of a rule that Ze or the kernel owns.
func TestOperatorPriorityIsTheOperatorRows(t *testing.T) {
	for priority := -1; priority <= DefaultPriority+1; priority++ {
		want := false
		for _, band := range RuleLayout(true) {
			if band.Use == RuleUseOperator && band.Contains(priority) {
				want = true
			}
		}
		if got := OperatorPriority(priority); got != want {
			t.Errorf("OperatorPriority(%d) = %v, want %v", priority, got, want)
		}
	}
	for priority, want := range map[int]bool{
		0: false, 1: false, 1099: false, 1100: true, 9999: true, 10000: false, 19999: false,
		20000: true, 29999: true, 30000: false, 30001: true, 32765: true, 32766: false,
	} {
		if got := OperatorPriority(priority); got != want {
			t.Errorf("OperatorPriority(%d) = %v, want %v", priority, got, want)
		}
	}
}
