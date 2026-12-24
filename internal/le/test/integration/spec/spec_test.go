// Related: spec.go -- GoTestTimeout, IntegrationTimeout, StressScenarios, StressScenarioHelp, StressReport

package testintegrationspec

import (
	"slices"
	"testing"
	"time"
)

// suiteTimeout looks up verb's declared cap from KernelSuites.
func suiteTimeout(t *testing.T, verb string) time.Duration {
	t.Helper()
	for _, suite := range KernelSuites() {
		if suite.Verb == verb {
			return suite.Timeout
		}
	}
	t.Fatalf("KernelSuites has no suite %q", verb)
	return 0
}

// VALIDATES: GoTestTimeout formats caps as whole seconds.
// PREVENTS: a command line spelling drift (such as "10m0s" for "600s") for the
// same declared duration.
func TestGoTestTimeout(t *testing.T) {
	for limit, want := range map[time.Duration]string{
		60 * time.Second:   "60s",
		120 * time.Second:  "120s",
		600 * time.Second:  "600s",
		1800 * time.Second: "1800s",
	} {
		if got := GoTestTimeout(limit); got != want {
			t.Errorf("GoTestTimeout(%v) = %q, want %q", limit, got, want)
		}
	}
}

// VALIDATES: IntegrationTimeout returns the largest cap among overlapping
// kernel suites and reports false when no suite shares a package.
// PREVENTS: a package running under less than its suite's declared cap or
// inheriting a cap from an unrelated prefix match.
func TestIntegrationTimeout(t *testing.T) {
	iface := suiteTimeout(t, "iface")
	gtsm := suiteTimeout(t, "gtsm")
	firewall := suiteTimeout(t, "firewall")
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
			t.Errorf("IntegrationTimeout(%s) = %v, want no suite", pattern, got)
		}
	}
}

// VALIDATES: KernelSuites returns independent copies in listing order.
// PREVENTS: a caller mutating the shared kernel suite table.
func TestKernelSuitesReturnsCopy(t *testing.T) {
	first := KernelSuites()
	if len(first) != 8 {
		t.Fatalf("KernelSuites returned %d suites, want 8", len(first))
	}
	original := first[0].Packages[0]
	first[0].Packages[0] = "./mutated"
	second := KernelSuites()
	if second[0].Packages[0] != original {
		t.Fatalf("mutating returned slice changed KernelSuites: got %q, want %q",
			second[0].Packages[0], original)
	}
}

// VALIDATES: StressScenarios and StressScenarioHelp expose the exact ordered
// scenario set with a non-empty summary for every scenario.
// PREVENTS: missing or drifted help entries for a registered stress scenario.
func TestStressScenariosAndHelp(t *testing.T) {
	want := []string{
		"01-bulk-ipv4",
		"02-multi-peer",
		"03-session-flap",
		"04-bulk-ipv4-bird",
		"05-profile-1m",
	}
	names := StressScenarios()
	if !slices.Equal(names, want) {
		t.Fatalf("StressScenarios() = %v, want %v", names, want)
	}
	help := StressScenarioHelp()
	if len(help) != len(names) {
		t.Fatalf("StressScenarioHelp() has %d entries, want %d", len(help), len(names))
	}
	for _, name := range names {
		if help[name] == "" {
			t.Errorf("StressScenarioHelp()[%q] is empty", name)
		}
	}
}

// VALIDATES: StressReport.Text formats failure, pass, and mixed-verdict outputs.
// PREVENTS: a broken summary line when structured rendering is not requested.
func TestStressReportText(t *testing.T) {
	if got := (StressReport{Failure: "boom"}).Text(); got != "boom" {
		t.Errorf("failure Text() = %q, want %q", got, "boom")
	}
	if got := (StressReport{Passed: 2}).Text(); got != "PASS  2 scenario(s)" {
		t.Errorf("pass Text() = %q, want %q", got, "PASS  2 scenario(s)")
	}
	mixed := StressReport{
		Passed: 1,
		Failed: 2,
		Scenarios: []StressScenarioReport{
			{Name: "01-bulk-ipv4", Passed: true},
			{Name: "02-multi-peer", Passed: false},
			{Name: "05-profile-1m", Passed: false},
		},
	}
	want := "FAIL  1 passed, 2 failed: 02-multi-peer 05-profile-1m"
	if got := mixed.Text(); got != want {
		t.Errorf("mixed Text() = %q, want %q", got, want)
	}
}
