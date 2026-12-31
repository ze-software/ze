// Design: docs/architecture/doctor-and-health-checks.md -- post-config doctor check for VPP per-node-counters

package vpp

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// TestDoctorPerNodeCountersWarning proves AC-3 on the post-config doctor path:
// `vpp-stats-per-node-counters` is registered with code
// `doctor-vpp-stats-per-node-counters`, warns when `nodes` is explicitly
// selected while `per-node-counters` is false, and stays silent otherwise.
//
// VALIDATES: AC-3 -- post-config doctor check and code registration.
// PREVENTS: boot-time configs with explicit `nodes` and `per-node-counters false`
// going unreported in `ze doctor`.
func TestDoctorPerNodeCountersWarning(t *testing.T) {
	var registered *diagnostic.DoctorCheck
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig) {
		if check.Name == "vpp-stats-per-node-counters" {
			registered = &check
			break
		}
	}
	if registered == nil {
		t.Fatal("post-config doctor check vpp-stats-per-node-counters is not registered")
	}
	if registered.Component != componentVPP {
		t.Errorf("Component = %q, want %q", registered.Component, componentVPP)
	}
	if !slices.Equal(registered.Codes, []string{codeDoctorVPPStatsPerNodeCounters}) {
		t.Errorf("Codes = %v, want [%s]", registered.Codes, codeDoctorVPPStatsPerNodeCounters)
	}
	if diagnostic.Lookup(codeDoctorVPPStatsPerNodeCounters) == nil {
		t.Fatalf("diagnostic code %q is not registered", codeDoctorVPPStatsPerNodeCounters)
	}

	buildTree := func(t *testing.T, pluginMap map[string]any) *config.Tree {
		t.Helper()
		tree, err := config.TreeFromPluginMap(pluginMap)
		if err != nil {
			t.Fatalf("TreeFromPluginMap: %v", err)
		}
		return tree
	}

	t.Run("warns when nodes explicitly selected without per-node-counters", func(t *testing.T) {
		tree := buildTree(t, map[string]any{
			"vpp": map[string]any{
				"enabled": "true",
				"stats": map[string]any{
					"groups": []any{"interfaces", "nodes"},
				},
			},
		})
		findings := checkStatsPerNodeCounters(diagnostic.DoctorCheckContext{Tree: tree})
		if len(findings) != 1 {
			t.Fatalf("len(findings) = %d, want 1 (%#v)", len(findings), findings)
		}
		got := findings[0]
		if got.Code != codeDoctorVPPStatsPerNodeCounters {
			t.Errorf("Code = %q, want %q", got.Code, codeDoctorVPPStatsPerNodeCounters)
		}
		if got.Severity != diagnostic.SeverityWarning {
			t.Errorf("Severity = %v, want warning", got.Severity)
		}
		if got.Fix != vppStatsPerNodeCountersFix {
			t.Errorf("Fix = %q, want %q", got.Fix, vppStatsPerNodeCountersFix)
		}
	})

	for _, tc := range []struct {
		name string
		cfg  map[string]any
	}{
		{
			name: "per-node-counters true is silent",
			cfg: map[string]any{
				"vpp": map[string]any{
					"enabled": "true",
					"stats": map[string]any{
						"groups":            []any{"interfaces", "nodes"},
						"per-node-counters": "true",
					},
				},
			},
		},
		{
			name: "omitted groups default is silent",
			cfg: map[string]any{
				"vpp": map[string]any{
					"enabled": "true",
				},
			},
		},
		{
			name: "explicit groups without nodes is silent",
			cfg: map[string]any{
				"vpp": map[string]any{
					"enabled": "true",
					"stats": map[string]any{
						"groups": []any{"interfaces", "errors"},
					},
				},
			},
		},
		{
			name: "vpp disabled is silent",
			cfg: map[string]any{
				"vpp": map[string]any{
					"enabled": "false",
				},
			},
		},
		{
			name: "no vpp container is silent",
			cfg:  map[string]any{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := buildTree(t, tc.cfg)
			if findings := checkStatsPerNodeCounters(diagnostic.DoctorCheckContext{Tree: tree}); len(findings) != 0 {
				t.Errorf("checkStatsPerNodeCounters(%s) = %#v, want none", tc.name, findings)
			}
		})
	}
}

// TestDoctorVPPStatsPollingFailure verifies AC-5 (Decision C-5): failed
// statsPoller snapshots (statsUp == 0 or failed group poll) and disabled
// telemetry groups surface under vpp-runtime-stats / doctor-vpp-stats with Fix,
// while initial pre-first-poll pending state and disconnected VPP stay silent.
func TestDoctorVPPStatsPollingFailure(t *testing.T) {
	runtimeStatsTestState(t)
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	// No snapshot -> silent.
	if diags := checkRuntimeStats(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("no snapshot: diags = %+v, want none", diags)
	}

	// Connected VPP pre-first-poll pending state stays silent (avoid boot noise).
	setActiveTelemetrySnapshotFn(func() (VPPTelemetryStatus, bool) {
		return VPPTelemetryStatus{
			Connected: true,
			Groups: []VPPStatGroupStatus{
				{Name: StatGroupInterfaces, Enabled: true, State: statGroupStatePending},
			},
		}, true
	})
	if diags := checkRuntimeStats(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("initial pending state: diags = %+v, want none", diags)
	}

	// statsUp == 0 (all enabled groups failing) emits doctor-vpp-stats with Fix.
	setActiveTelemetrySnapshotFn(func() (VPPTelemetryStatus, bool) {
		return VPPTelemetryStatus{
			Connected: false,
			Groups: []VPPStatGroupStatus{
				{Name: StatGroupInterfaces, Enabled: true, State: statGroupStateError, LastError: "statseg read timeout"},
			},
		}, true
	})
	diags := checkRuntimeStats(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 || diags[0].Code != codeDoctorVPPStats || diags[0].Fix != runtimeStatsFix {
		t.Fatalf("statsUp==0: diags = %+v, want single %s with Fix %q", diags, codeDoctorVPPStats, runtimeStatsFix)
	}
	if !strings.Contains(diags[0].Message, "statseg read timeout") {
		t.Fatalf("statsUp==0 message = %q, want poll error", diags[0].Message)
	}

	// Healthy poll clears finding.
	setActiveTelemetrySnapshotFn(func() (VPPTelemetryStatus, bool) {
		return VPPTelemetryStatus{
			Connected: true,
			Groups: []VPPStatGroupStatus{
				{Name: StatGroupInterfaces, Enabled: true, State: statGroupStateOK},
			},
		}, true
	})
	if diags := checkRuntimeStats(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("healthy poll: diags = %+v, want none", diags)
	}

	// Disconnected non-nil Connector stays silent even with failing snapshot.
	oldConn := GetActiveConnector()
	setActiveConnector(NewConnector("/run/ze-vpp/test-api.sock"))
	t.Cleanup(func() { setActiveConnector(oldConn) })
	setActiveTelemetrySnapshotFn(func() (VPPTelemetryStatus, bool) {
		return VPPTelemetryStatus{
			Connected: false,
			Groups: []VPPStatGroupStatus{
				{Name: StatGroupInterfaces, Enabled: true, State: statGroupStateError, LastError: "statseg read timeout"},
			},
		}, true
	})
	if diags := checkRuntimeStats(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("disconnected connector: diags = %+v, want none", diags)
	}
	setActiveConnector(oldConn)

	// Telemetry with all groups disabled warns with set command Fix.
	setActiveTelemetrySnapshotFn(func() (VPPTelemetryStatus, bool) {
		return VPPTelemetryStatus{
			Connected: true,
			Groups: []VPPStatGroupStatus{
				{Name: StatGroupInterfaces, Enabled: false, State: statGroupStateDisabled},
			},
		}, true
	})
	diags = checkRuntimeStats(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 || diags[0].Code != codeDoctorVPPStats || !strings.Contains(diags[0].Fix, "set vpp stats groups") {
		t.Fatalf("all disabled: diags = %+v, want %s with set vpp stats groups fix", diags, codeDoctorVPPStats)
	}
}
