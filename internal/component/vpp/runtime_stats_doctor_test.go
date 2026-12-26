// Design: docs/architecture/doctor-and-health-checks.md -- post-config doctor check for VPP per-node-counters

package vpp

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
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
