package testqemu

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	testfunctional "github.com/ze-software/ze/internal/le/test/functional"
)

// listedVMSuite answers the vmSuites row of one suite, failing the test when no
// row names it.
func listedVMSuite(t *testing.T, name string) vmSuite {
	t.Helper()
	for _, suite := range vmSuites {
		if suite.Name == name {
			return suite
		}
	}
	t.Fatalf("vmSuites lists no suite %q", name)
	return vmSuite{}
}

// clearSuiteBudgetOverrides empties every functional budget override the named
// suites read, so their caps come from the declared budgets alone.
func clearSuiteBudgetOverrides(t *testing.T, names []string) {
	t.Helper()
	t.Setenv("ZE_SUITE_TIMEOUT", "")
	for _, name := range names {
		declared, found := testfunctional.SuiteNamed(name)
		if !found {
			t.Fatalf("testfunctional.Suites declares no suite %q", name)
		}
		t.Setenv(declared.BudgetVar(), "")
	}
	env.ResetCache()
	t.Cleanup(env.ResetCache)
}

// VALIDATES: with no ZE_QEMU_SUITE_TIMEOUT, a guest suite's cap is its
// functional budget times the concurrency that budget holds at over the
// concurrency the guest runs the suite at, rounded up and never below one; an
// operator cap owns every suite.
// PREVENTS: the guest keeping a cap table of its own. One 900s cap for every
// suite cut the plugin suite, whose budget is 1500s at -p 8, at 887.7s when the
// 2026-12-07 nightly ran it at -p 2.
// METHOD: the expected cap is the declared budget times a literal factor, so the
// test pins the derivation without copying the budget table.
func TestEachSuiteCapDerivesFromItsFunctionalBudget(t *testing.T) {
	cases := []struct {
		suite, parallel string
		factor          int
	}{
		// Scaled in the guest, the floor of 8 on the host.
		{"plugin", "2", 4},
		{"plugin", "3", 3},
		{"plugin", "8", 1},
		{"plugin", "16", 1},
		{"encode", "2", 4},
		// Scaled in the guest, -p 8 pinned on the host.
		{"ui", "2", 4},
		// Serial in the guest, -p 1 pinned on the host.
		{"reload", "2", 1},
		{"managed", "2", 1},
		// Serial in the guest, the floor on the host.
		{"static", "2", 8},
		// The runner's own default in both.
		{"editor", "2", 1},
	}
	names := make([]string, 0, len(cases))
	for _, c := range cases {
		names = append(names, c.suite)
	}
	clearSuiteBudgetOverrides(t, names)

	for _, c := range cases {
		declared, _ := testfunctional.SuiteNamed(c.suite)
		budget := testfunctional.DurationSeconds(declared.Budget())
		if budget <= 0 {
			t.Fatalf("suite %s declares budget %q, which is not whole seconds", c.suite, declared.Budget())
		}
		run := &allTestsRun{Parallel: c.parallel}
		got, err := run.suiteTimeout(listedVMSuite(t, c.suite))
		if err != nil {
			t.Errorf("suite %s at -p %s: %v", c.suite, c.parallel, err)
			continue
		}
		if want := time.Duration(budget*c.factor) * time.Second; got != want {
			t.Errorf("suite %s at -p %s: cap %s, want %s (budget %ds times %d)",
				c.suite, c.parallel, got, want, budget, c.factor)
		}
	}

	operator := &allTestsRun{Parallel: "2", Timeout: "1200s"}
	for _, name := range []string{"plugin", "reload", "static"} {
		got, err := operator.suiteTimeout(listedVMSuite(t, name))
		if err != nil || got != 1200*time.Second {
			t.Errorf("suite %s under ZE_QEMU_SUITE_TIMEOUT=1200s: cap %s, error %v", name, got, err)
		}
	}
}

// VALIDATES: a knob that leaves a suite without a usable cap refuses the run
// before any child starts.
// PREVENTS: a malformed concurrency or operator cap surfacing an hour into a
// run, as the suite it reached reporting that it could not start.
func TestAnUnusableSuiteCapRefusesBeforeAnyChild(t *testing.T) {
	clearSuiteBudgetOverrides(t, []string{"plugin"})
	for _, run := range []*allTestsRun{
		{Parallel: "two"},
		{Parallel: "0"},
		{Parallel: "4", Timeout: "soon"},
		{Parallel: "4", Timeout: "0s"},
	} {
		if err := run.verifySuiteTimeouts(); err == nil {
			t.Errorf("Parallel %q and Timeout %q were accepted", run.Parallel, run.Timeout)
		}
	}
	if _, err := (&allTestsRun{Parallel: "4"}).suiteTimeout(vmSuite{Name: "no-such-suite", Concurrency: serial}); err == nil {
		t.Error("a suite testfunctional does not declare was given a cap")
	}
}
