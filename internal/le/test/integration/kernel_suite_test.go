// Related: gates.go -- KernelSuite, kernelAction, IntegrationTimeout

package testintegration

import (
	"slices"
	"testing"
	"time"
)

// kernelRow answers the Table row of verb, which must carry a kernel suite.
func kernelRow(t *testing.T, verb string) Action {
	t.Helper()
	for _, action := range Table() {
		if action.Verb != verb {
			continue
		}
		if action.Kernel == nil {
			t.Fatalf("row %s carries no kernel suite", verb)
		}
		return action
	}
	t.Fatalf("no row %s in Table", verb)
	return Action{}
}

// VALIDATES: every kernel-facing row runs its own suite: the -timeout its argv
// passes is the suite's declared cap in whole seconds, and the packages it runs
// are the suite's packages, in order.
// PREVENTS: a row whose command and declared cap disagree, so the cap
// IntegrationTimeout hands the QEMU guest is not the cap the host runs under.
func TestEveryKernelRowRunsItsDeclaredSuite(t *testing.T) {
	rows := 0
	for _, action := range Table() {
		if action.Kernel == nil {
			continue
		}
		rows++
		suite := action.Kernel
		if suite.Timeout <= 0 || suite.Timeout%time.Second != 0 {
			t.Errorf("row %s declares cap %v, want a positive whole number of seconds", action.Verb, suite.Timeout)
		}
		if len(suite.Packages) == 0 {
			t.Errorf("row %s declares no package", action.Verb)
		}
		argv := action.Argv()
		at := slices.Index(argv, "-timeout")
		if at < 0 || at+1 >= len(argv) {
			t.Errorf("row %s runs %v, with no -timeout value", action.Verb, argv)
			continue
		}
		if got, want := argv[at+1], GoTestTimeout(suite.Timeout); got != want {
			t.Errorf("row %s runs under -timeout %s, but declares %s", action.Verb, got, want)
		}
		if got := argv[at+2:]; !slices.Equal(got, suite.Packages) {
			t.Errorf("row %s runs packages %v, but declares %v", action.Verb, got, suite.Packages)
		}
	}
	if rows != 8 {
		t.Errorf("%d rows carry a kernel suite, want the eight of iface, fib, firewall, traffic, gtsm, as112,"+
			" kernel-module and geodns", rows)
	}
}

// VALIDATES: GoTestTimeout writes a cap in whole seconds, as the rows always
// spelled it.
// PREVENTS: a host command line that changes its spelling of a cap
// ("10m0s" for "600s") when nothing about the cap changed.
func TestGoTestTimeoutSpellsWholeSeconds(t *testing.T) {
	for limit, want := range map[time.Duration]string{
		60 * time.Second:  "60s",
		120 * time.Second: "120s",
		600 * time.Second: "600s",
	} {
		if got := GoTestTimeout(limit); got != want {
			t.Errorf("GoTestTimeout(%v) = %q, want %q", limit, got, want)
		}
	}
}

// VALIDATES: IntegrationTimeout answers the cap of the suite that shares a
// package with the pattern, through either spelling of the directory, and the
// largest cap when several suites share one; it answers false when none does.
// PREVENTS: the QEMU guest running a package under less than the cap its
// suite declares because it spells the package without "/...", or under a
// cap invented where no suite declares one.
func TestIntegrationTimeoutAnswersTheSuiteCap(t *testing.T) {
	iface := kernelRow(t, "iface").Kernel.Timeout
	gtsm := kernelRow(t, "gtsm").Kernel.Timeout
	firewall := kernelRow(t, "firewall").Kernel.Timeout
	cases := []struct {
		pattern string
		want    time.Duration
	}{
		{"./internal/component/iface/...", iface},
		{"./internal/component/iface/cmd", iface},
		{"./internal/component/gtsm", gtsm},
		{"./internal/component/bgp/reactor/...", gtsm},
		{"./internal/plugins/copp", firewall},
		{"./internal/component/firewall", firewall},
		{"./internal/component/...", max(iface, gtsm, firewall)},
	}
	for _, tc := range cases {
		got, ok := IntegrationTimeout(tc.pattern)
		if !ok {
			t.Errorf("IntegrationTimeout(%s) found no suite, want %v", tc.pattern, tc.want)
			continue
		}
		if got != tc.want {
			t.Errorf("IntegrationTimeout(%s) = %v, want %v", tc.pattern, got, tc.want)
		}
	}
	for _, pattern := range []string{
		"./internal/plugins/static",
		"./internal/component/firewallish",
		"./internal/component/firewall/sub",
	} {
		if got, ok := IntegrationTimeout(pattern); ok {
			t.Errorf("IntegrationTimeout(%s) = %v, want no suite: none shares a package with it", pattern, got)
		}
	}
}
