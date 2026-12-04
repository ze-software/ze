// Design: docs/architecture/doctor-and-health-checks.md -- firewall interval-set overlap doctor check
// Related: doctor_overlap.go -- checkOverlappingIntervalSets
// Related: model.go -- Set.OverlappingIntervals

package firewall

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestOverlappingIntervalSetsAcceptedAndReported proves that overlapping
// prefixes and host addresses in a flags-interval set pass Set.Validate() and
// are surfaced by Set.OverlappingIntervals() in deterministic wider/narrower
// order, while adjacent non-overlapping prefixes produce no overlap.
//
// VALIDATES: Set.Validate, Set.OverlappingIntervals.
// PREVENTS: overlapping VyOS network-group members being refused at validate or
// escaping doctor detection.
func TestOverlappingIntervalSetsAcceptedAndReported(t *testing.T) {
	cases := []struct {
		name         string
		set          Set
		wantOverlaps []IntervalOverlap
	}{
		{
			name: "ipv4 broader and narrower prefix",
			set: Set{
				Name:  "nets",
				Type:  SetTypeIPv4,
				Flags: SetFlagInterval,
				Elements: []SetElement{
					{Value: "192.168.8.0/24"},
					{Value: "192.168.0.0/16"},
				},
			},
			wantOverlaps: []IntervalOverlap{
				{Wider: "192.168.0.0/16", Narrower: "192.168.8.0/24"},
			},
		},
		{
			name: "ipv4 prefix and bare host",
			set: Set{
				Name:  "nets",
				Type:  SetTypeIPv4,
				Flags: SetFlagInterval,
				Elements: []SetElement{
					{Value: "10.0.0.0/24"},
					{Value: "10.0.0.5"},
				},
			},
			wantOverlaps: []IntervalOverlap{
				{Wider: "10.0.0.0/24", Narrower: "10.0.0.5"},
			},
		},
		{
			name: "ipv6 broader and narrower prefix",
			set: Set{
				Name:  "nets6",
				Type:  SetTypeIPv6,
				Flags: SetFlagInterval,
				Elements: []SetElement{
					{Value: "2001:db8::/32"},
					{Value: "2001:db8:1::/48"},
				},
			},
			wantOverlaps: []IntervalOverlap{
				{Wider: "2001:db8::/32", Narrower: "2001:db8:1::/48"},
			},
		},
		{
			name: "default route covering narrower prefix",
			set: Set{
				Name:  "nets",
				Type:  SetTypeIPv4,
				Flags: SetFlagInterval,
				Elements: []SetElement{
					{Value: "0.0.0.0/0"},
					{Value: "10.0.0.0/8"},
				},
			},
			wantOverlaps: []IntervalOverlap{
				{Wider: "0.0.0.0/0", Narrower: "10.0.0.0/8"},
			},
		},
		{
			name: "duplicate bare host and /32",
			set: Set{
				Name:  "nets",
				Type:  SetTypeIPv4,
				Flags: SetFlagInterval,
				Elements: []SetElement{
					{Value: "10.0.0.1"},
					{Value: "10.0.0.1/32"},
				},
			},
			wantOverlaps: []IntervalOverlap{
				{Wider: "10.0.0.1", Narrower: "10.0.0.1/32"},
			},
		},
		{
			name: "adjacent non-overlapping prefixes produce no overlap",
			set: Set{
				Name:  "adj",
				Type:  SetTypeIPv4,
				Flags: SetFlagInterval,
				Elements: []SetElement{
					{Value: "192.0.2.0/25"},
					{Value: "192.0.2.128/25"},
				},
			},
			wantOverlaps: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.set.Validate(); err != nil {
				t.Fatalf("Set.Validate() unexpectedly refused valid set: %v", err)
			}
			got := tc.set.OverlappingIntervals()
			if len(got) != len(tc.wantOverlaps) {
				t.Fatalf("OverlappingIntervals() = %+v, want %+v", got, tc.wantOverlaps)
			}
			for i := range tc.wantOverlaps {
				if got[i] != tc.wantOverlaps[i] {
					t.Errorf("overlap[%d] = %+v, want %+v", i, got[i], tc.wantOverlaps[i])
				}
			}
		})
	}
}

// TestDoctorCheckOverlappingIntervalSets verifies that checkOverlappingIntervalSets
// inspects a parsed config tree, warns with code doctor-firewall-set-overlap
// and a delete command for the narrower element, and stays silent when sets
// have no overlap.
//
// VALIDATES: checkOverlappingIntervalSets and diagnoseOverlappingIntervalSets.
// PREVENTS: silent overlap hiding in config with no doctor warning or fix.
func TestDoctorCheckOverlappingIntervalSets(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema failed: %v", err)
	}

	const overlappingCfg = `firewall {
    table edge {
        family ip;
        set rfc1918 {
            type ipv4;
            flags-interval;
            element 192.168.0.0/16 {}
            element 192.168.8.0/24 {}
        }
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term first {
                from { source-address @rfc1918; }
                then { accept; }
            }
            term second {
                then { drop; }
            }
        }
    }
}
`
	tree, err := config.NewParser(schema).Parse(overlappingCfg)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	diags := checkOverlappingIntervalSets(diagnostic.DoctorCheckContext{Tree: tree})
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %+v, want 1 warning", diags)
	}
	d := diags[0]
	if d.Code != codeDoctorFirewallSetOverlap {
		t.Errorf("code = %q, want %q", d.Code, codeDoctorFirewallSetOverlap)
	}
	if d.Severity != diagnostic.SeverityWarning {
		t.Errorf("severity = %v, want warning", d.Severity)
	}
	for _, want := range []string{"edge", "rfc1918", "192.168.0.0/16", "192.168.8.0/24"} {
		if !strings.Contains(d.Message, want) {
			t.Errorf("message %q missing %q", d.Message, want)
		}
	}
	const wantFix = "delete firewall table edge set rfc1918 element 192.168.8.0/24"
	if d.Fix != wantFix {
		t.Errorf("fix = %q, want %q", d.Fix, wantFix)
	}

	const cleanCfg = `firewall {
    table edge {
        family ip;
        set clean {
            type ipv4;
            flags-interval;
            element 192.0.2.0/25 {}
            element 192.0.2.128/25 {}
        }
    }
}
`
	cleanTree, err := config.NewParser(schema).Parse(cleanCfg)
	if err != nil {
		t.Fatalf("Parse(clean) failed: %v", err)
	}
	if got := checkOverlappingIntervalSets(diagnostic.DoctorCheckContext{Tree: cleanTree}); len(got) != 0 {
		t.Errorf("clean config produced unexpected diagnostics: %+v", got)
	}
}
