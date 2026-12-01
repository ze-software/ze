//go:build ze_bgp

// Design: docs/architecture/doctor-and-health-checks.md -- the local and daemon BGP checks.
package archdoctorcoverage

import (
	"slices"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/config"
	_ "github.com/ze-software/ze/internal/component/doctor"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/report"
)

// TestBGPEngineCheckPhases verifies which process will run each BGP check.
func TestBGPEngineCheckPhases(t *testing.T) {
	want := map[string]diagnostic.DoctorCheckPhase{
		"bgp-policy-absence":        diagnostic.DoctorPhasePostConfig,
		"bgp-peer-config":           diagnostic.DoctorPhasePostConfig,
		"bgp-md5":                   diagnostic.DoctorPhasePostConfig,
		"bgp-capture-directory":     diagnostic.DoctorPhasePostConfig,
		"bgp-bfd-strict-engine":     diagnostic.DoctorPhasePostConfig,
		"bgp-filter-references":     diagnostic.DoctorPhaseParsedConfig,
		"bgp-neighbor-table":        diagnostic.DoctorPhasePostConfig,
		"bgp-transport-scopes":      diagnostic.DoctorPhasePostConfig,
		"bgp-prefix-data":           diagnostic.DoctorPhasePostConfig,
		"bgp-peer-complete":         diagnostic.DoctorPhasePostConfig,
		"bgp-dynamic-group":         diagnostic.DoctorPhasePostConfig,
		"bgp-bfd-auth":              diagnostic.DoctorPhasePostConfig,
		"bgp-default-originate":     diagnostic.DoctorPhasePostConfig,
		"bgp-route-server-attach":   diagnostic.DoctorPhasePostConfig,
		"bgp-source-receipt-issuer": diagnostic.DoctorPhaseRuntime,
		"bgp-runtime":               diagnostic.DoctorPhaseRuntime,
	}
	for _, check := range diagnostic.DoctorChecks() {
		phase, expected := want[check.Name]
		if !expected {
			continue
		}
		if phase != check.Phase {
			t.Errorf("%s runs in %s, want %s", check.Name, check.Phase, phase)
		}
		delete(want, check.Name)
	}
	for name := range want {
		t.Errorf("no registered check %s", name)
	}
}

// TestBGPEngineHealthReasonsReachDoctor verifies that each warning read by
// the bgp health probe also appears, with its fix, in the daemon's doctor.
// A second runtime owner declaring one of these warnings suppresses it from
// recent-events and would leave the health row without its explanation.
func TestBGPEngineHealthReasonsReachDoctor(t *testing.T) {
	checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime)
	recent := slices.IndexFunc(checks, func(c diagnostic.DoctorCheck) bool { return c.Name == "recent-events" })
	if recent < 0 {
		t.Fatal("no runtime recent-events check")
	}
	assertStatus := func(t *testing.T, want health.Status) {
		t.Helper()
		for _, row := range health.Check().Components {
			if row.Name == "bgp" {
				if row.Status != want {
					t.Errorf("BGP health = %s, want %s", row.Status, want)
				}
				return
			}
		}
		t.Fatal("BGP health row missing")
	}
	for _, code := range []string{"doctor-bgp-session-stuck", "doctor-bgp-session-flap", "doctor-bgp-eor-timeout"} {
		t.Run(code, func(t *testing.T) {
			const addr = "192.0.2.1"
			const fix = "ze show bgp peers"
			report.RaiseWarningFix("bgp", code, addr, "BGP health warning", fix)
			t.Cleanup(func() { report.ClearWarning("bgp", code, addr) })
			assertStatus(t, health.StatusDegraded)
			issues := checks[recent].Check(diagnostic.DoctorCheckContext{})
			if !slices.ContainsFunc(issues, func(d diagnostic.Diagnostic) bool { return d.Code == code && d.Fix == fix }) {
				t.Errorf("missing doctor issue %s with fix %q: %+v", code, fix, issues)
			}
			report.ClearWarning("bgp", code, addr)
			assertStatus(t, health.StatusHealthy)
		})
	}
}
