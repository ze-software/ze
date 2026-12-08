package testfunctional

import "testing"

// VALIDATES: BudgetConcurrency answers the -p a suite's own arguments pin, and
// ParallelFloor for every suite that pins none.
// PREVENTS: a run that scales a budget by concurrency (the QEMU guest) scaling
// a serial suite as if its budget held at the floor, or the reverse.
func TestBudgetConcurrencyIsThePinnedOrFloorConcurrency(t *testing.T) {
	for _, want := range []struct {
		suite       string
		concurrency int
	}{
		{suiteReload, 1},
		{suiteManaged, 1},
		{suiteUi, 8},
		{suitePlugin, ParallelFloor},
		{suiteStatic, ParallelFloor},
	} {
		declared, found := SuiteNamed(want.suite)
		if !found {
			t.Fatalf("Suites declares no suite %q", want.suite)
		}
		if got := declared.BudgetConcurrency(); got != want.concurrency {
			t.Errorf("suite %s: budget concurrency %d, want %d", want.suite, got, want.concurrency)
		}
	}
}

// VALIDATES: a -p with no positive whole number after it is refused as a Ze
// defect rather than read as the floor.
// PREVENTS: a typo in the literal suite table silently scaling a budget.
func TestBudgetConcurrencyRefusesAMalformedPin(t *testing.T) {
	for _, args := range [][]string{
		{"x", allTests, concurrencyFlag},
		{"x", allTests, concurrencyFlag, "many"},
		{"x", allTests, concurrencyFlag, "0"},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("arguments %q were accepted", args)
				}
			}()
			_ = Suite{Name: "x", Args: args}.BudgetConcurrency()
		}()
	}
}
