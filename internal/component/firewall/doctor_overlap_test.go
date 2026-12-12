// Design: docs/architecture/doctor-and-health-checks.md -- firewall interval-set overlap doctor check
// Related: doctor_overlap.go -- checkOverlappingIntervalSets
// Related: model.go -- Set.OverlappingIntervals

package firewall

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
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
				{Wider: "192.168.0.0/16", Narrower: "192.168.8.0/24", Contained: true},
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
				{Wider: "10.0.0.0/24", Narrower: "10.0.0.5", Contained: true},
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
				{Wider: "2001:db8::/32", Narrower: "2001:db8:1::/48", Contained: true},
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
				{Wider: "0.0.0.0/0", Narrower: "10.0.0.0/8", Contained: true},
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
				{Wider: "10.0.0.1", Narrower: "10.0.0.1/32", Contained: true},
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
				if got[i].Wider != tc.wantOverlaps[i].Wider ||
					got[i].Narrower != tc.wantOverlaps[i].Narrower ||
					got[i].Contained != tc.wantOverlaps[i].Contained ||
					!slices.Equal(got[i].ReplacementCIDRs, tc.wantOverlaps[i].ReplacementCIDRs) {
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
                when { source-address @rfc1918; }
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

// TestPartialOverlapProposesReplacementCIDRs proves that when two ranges overlap
// in the middle without one fully containing the other, detectOverlappingIntervals
// marks Contained=false and proposes the minimal canonical replacement CIDR
// prefixes covering the union instead of a destructive delete command.
//
// VALIDATES: detectOverlappingIntervals, decomposeRangeToCIDRs, formatIntervalOverlapDiagnostic.
// PREVENTS: doctor advising deletion of an element on a partial overlap (which would drop addresses).
func TestPartialOverlapProposesReplacementCIDRs(t *testing.T) {
	// Partial IPv4 overlap that collapses to a single /30: [10.0.0.0..2] + [10.0.0.1..3].
	singleCIDR := detectOverlappingIntervals([]setAddrInterval{
		{first: netip.MustParseAddr("10.0.0.0"), last: netip.MustParseAddr("10.0.0.2"), raw: "10.0.0.0-10.0.0.2"},
		{first: netip.MustParseAddr("10.0.0.1"), last: netip.MustParseAddr("10.0.0.3"), raw: "10.0.0.1-10.0.0.3"},
	})
	if len(singleCIDR) != 1 || singleCIDR[0].Contained || !slices.Equal(singleCIDR[0].ReplacementCIDRs, []string{"10.0.0.0/30"}) {
		t.Fatalf("single-CIDR partial overlap = %+v, want Contained=false ReplacementCIDRs=[10.0.0.0/30]", singleCIDR)
	}

	// Partial IPv4 overlap needing multiple CIDRs: [10.0.0.1..4] + [10.0.0.3..6].
	multiCIDR := detectOverlappingIntervals([]setAddrInterval{
		{first: netip.MustParseAddr("10.0.0.1"), last: netip.MustParseAddr("10.0.0.4"), raw: "10.0.0.1-10.0.0.4"},
		{first: netip.MustParseAddr("10.0.0.3"), last: netip.MustParseAddr("10.0.0.6"), raw: "10.0.0.3-10.0.0.6"},
	})
	wantMulti := []string{"10.0.0.1/32", "10.0.0.2/31", "10.0.0.4/31", "10.0.0.6/32"}
	if len(multiCIDR) != 1 || multiCIDR[0].Contained || !slices.Equal(multiCIDR[0].ReplacementCIDRs, wantMulti) {
		t.Fatalf("multi-CIDR partial overlap = %+v, want %v", multiCIDR, wantMulti)
	}

	var tb textbuf.Buffer
	diag := formatIntervalOverlapDiagnostic(&tb, "edge", "ranges", multiCIDR[0])
	if strings.HasPrefix(diag.Fix, "delete ") {
		t.Fatalf("partial overlap must not suggest delete fix: %q", diag.Fix)
	}
	const wantFix = "replace elements 10.0.0.1-10.0.0.4 and 10.0.0.3-10.0.0.6 in firewall table edge set ranges with non-overlapping CIDR(s): 10.0.0.1/32, 10.0.0.2/31, 10.0.0.4/31, 10.0.0.6/32"
	if diag.Fix != wantFix {
		t.Errorf("partial overlap fix = %q, want %q", diag.Fix, wantFix)
	}

	// Partial IPv6 overlap: [2001:db8::..2] + [2001:db8::1..3] -> 2001:db8::/126.
	v6Partial := detectOverlappingIntervals([]setAddrInterval{
		{first: netip.MustParseAddr("2001:db8::"), last: netip.MustParseAddr("2001:db8::2"), raw: "2001:db8::-2001:db8::2"},
		{first: netip.MustParseAddr("2001:db8::1"), last: netip.MustParseAddr("2001:db8::3"), raw: "2001:db8::1-2001:db8::3"},
	})
	if len(v6Partial) != 1 || v6Partial[0].Contained || !slices.Equal(v6Partial[0].ReplacementCIDRs, []string{"2001:db8::/126"}) {
		t.Fatalf("IPv6 partial overlap = %+v, want [2001:db8::/126]", v6Partial)
	}

	// Full address-space boundaries must not overflow.
	fullV4 := decomposeRangeToCIDRs(netip.MustParseAddr("0.0.0.0"), netip.MustParseAddr("255.255.255.255"))
	if len(fullV4) != 1 || fullV4[0].String() != "0.0.0.0/0" {
		t.Errorf("full IPv4 decomposition = %v, want [0.0.0.0/0]", fullV4)
	}
	fullV6 := decomposeRangeToCIDRs(netip.MustParseAddr("::"), netip.MustParseAddr("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"))
	if len(fullV6) != 1 || fullV6[0].String() != "::/0" {
		t.Errorf("full IPv6 decomposition = %v, want [::/0]", fullV6)
	}
}
