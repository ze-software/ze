// Design: docs/architecture/policyroute/policy-routing.md -- netlink route and ip rule management

package iprule

import (
	"math"
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// VALIDATES: a source rule is encoded in the prefix's family, from the masked
// prefix, into the requested table, at the requested priority, and starts from
// netlink.NewRule (the -1 "unset" fields stay unset, so no FRA_GOTO or FRA_FLOW
// reaches the kernel). An invalid prefix and a 4-in-6 prefix are refused.
// Method: encode an IPv4 and an IPv6 source rule and compare each field with a
// fresh netlink.NewRule's.
// PREVENTS: an IPv6 guard rule installed as IPv4 (matching nothing), and the EINVAL
// that a zero-valued netlink.Rule literal draws from the kernel.
func TestSourceRuleEncodesBothFamilies(t *testing.T) {
	seed := netlink.NewRule()
	cases := []struct {
		from   string
		family int
		src    string
	}{
		{"192.0.2.7/24", unix.AF_INET, "192.0.2.0/24"},
		{"2001:db8::1/128", unix.AF_INET6, "2001:db8::1/128"},
	}
	for _, tc := range cases {
		rule, err := Source{Priority: 100, From: netip.MustParsePrefix(tc.from), Table: IPsecSourceGuardTables.First}.Rule()
		if err != nil {
			t.Fatalf("%s: %v", tc.from, err)
		}
		if rule.Family != tc.family {
			t.Errorf("%s: family %d, want %d", tc.from, rule.Family, tc.family)
		}
		if rule.Src == nil || rule.Src.String() != tc.src {
			t.Errorf("%s: source %v, want %s", tc.from, rule.Src, tc.src)
		}
		if rule.Table != int(IPsecSourceGuardTables.First) || rule.Priority != 100 {
			t.Errorf("%s: table %d priority %d", tc.from, rule.Table, rule.Priority)
		}
		if rule.Goto != seed.Goto || rule.Flow != seed.Flow || rule.SuppressIfgroup != seed.SuppressIfgroup || rule.SuppressPrefixlen != seed.SuppressPrefixlen {
			t.Errorf("%s: the rule did not start from netlink.NewRule: %+v", tc.from, rule)
		}
	}
	if _, err := (Source{From: netip.Prefix{}, Table: 3000}).Rule(); err == nil {
		t.Error("an invalid prefix was encoded")
	}
	if _, err := (Source{From: netip.MustParsePrefix("::ffff:192.0.2.1/128"), Table: 3000}).Rule(); err == nil {
		t.Error("a 4-in-6 prefix was encoded")
	}
}

// VALIDATES: the fwmark rule keeps the encoding policyroute shipped: IPv4, mark and
// mask, table, priority, seeded by netlink.NewRule (AC-11 at the encoder).
// PREVENTS: the move changing the rules policyroute installs.
func TestMarkRuleEncoding(t *testing.T) {
	rule, err := Mark{Priority: 200, Mark: 0x50001, Mask: math.MaxUint32, Table: 2000}.Rule()
	if err != nil {
		t.Fatal(err)
	}
	seed := netlink.NewRule()
	if rule.Family != unix.AF_INET || rule.Mark != 0x50001 || rule.Mask == nil || *rule.Mask != math.MaxUint32 {
		t.Errorf("mark rule %+v", rule)
	}
	if rule.Table != 2000 || rule.Priority != 200 || rule.Goto != seed.Goto || rule.Flow != seed.Flow {
		t.Errorf("mark rule %+v", rule)
	}
}

// VALIDATES: Mark.Rule() defaults zero Family to unix.AF_INET, preserves
// explicit AF_INET and AF_INET6 families, encodes IifName, Mark, Mask,
// Priority, and Table cleanly starting from netlink.NewRule(), and refuses
// unsupported address families.
// PREVENTS: IPv6 fwmark rules silently encoded as IPv4, missing IifName on
// ingress-scoped rules, or breaking zero-Family policyroute callers.
func TestIPRuleMarkFamilyAndIif(t *testing.T) {
	seed := netlink.NewRule()
	cases := []struct {
		name       string
		mark       Mark
		wantFamily int
		wantIif    string
	}{
		{
			name: "zero family defaults to IPv4",
			mark: Mark{
				Priority: 100,
				Mark:     0x1,
				Mask:     0x1,
				Table:    100,
			},
			wantFamily: unix.AF_INET,
		},
		{
			name: "explicit IPv4 with iif",
			mark: Mark{
				Priority: 110,
				Mark:     0x2,
				Mask:     math.MaxUint32,
				Table:    101,
				Family:   unix.AF_INET,
				IifName:  "eth0",
			},
			wantFamily: unix.AF_INET,
			wantIif:    "eth0",
		},
		{
			name: "explicit IPv6 with iif",
			mark: Mark{
				Priority: 120,
				Mark:     0x3,
				Mask:     0xff,
				Table:    102,
				Family:   unix.AF_INET6,
				IifName:  "lo",
			},
			wantFamily: unix.AF_INET6,
			wantIif:    "lo",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule, err := tc.mark.Rule()
			if err != nil {
				t.Fatalf("Rule() error = %v", err)
			}
			if rule.Family != tc.wantFamily {
				t.Errorf("Family = %d, want %d", rule.Family, tc.wantFamily)
			}
			if rule.IifName != tc.wantIif {
				t.Errorf("IifName = %q, want %q", rule.IifName, tc.wantIif)
			}
			if rule.Priority != tc.mark.Priority {
				t.Errorf("Priority = %d, want %d", rule.Priority, tc.mark.Priority)
			}
			if rule.Mark != tc.mark.Mark {
				t.Errorf("Mark = 0x%x, want 0x%x", rule.Mark, tc.mark.Mark)
			}
			if rule.Mask == nil || *rule.Mask != tc.mark.Mask {
				t.Errorf("Mask = %v, want 0x%x", rule.Mask, tc.mark.Mask)
			}
			if rule.Table != int(tc.mark.Table) {
				t.Errorf("Table = %d, want %d", rule.Table, tc.mark.Table)
			}
			if rule.Goto != seed.Goto || rule.Flow != seed.Flow || rule.SuppressIfgroup != seed.SuppressIfgroup || rule.SuppressPrefixlen != seed.SuppressPrefixlen {
				t.Errorf("rule did not preserve netlink.NewRule defaults: %+v", rule)
			}
		})
	}

	if _, err := (Mark{Priority: 100, Mark: 0x1, Mask: 0x1, Table: 100, Family: unix.AF_BRIDGE}).Rule(); err == nil {
		t.Error("unsupported address family AF_BRIDGE was accepted, want error")
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-1 -- a route carries its metric to the
// encoder, the metric of the unreachable default route included, which is above the
// largest 32-bit int. A route with no metric names none, as before the field was there.
// Method: encode routes and read the priority, with no kernel.
// PREVENTS: an unreachable default route at the metric of the kernel, which wins over the
// default route of the instance.
//
// MUTATION: leave Priority out of the route netlinkRoute builds.
func TestRouteMetricEncoding(t *testing.T) {
	for _, prefix := range []string{"0.0.0.0/0", "::/0"} {
		route := Route{Table: 1001, Dst: netip.MustParsePrefix(prefix), Unreachable: true}
		plain, err := route.netlinkRoute()
		if err != nil {
			t.Fatalf("%s: %v", prefix, err)
		}
		if plain.Priority != 0 {
			t.Errorf("%s: a route with no metric has priority %d, want 0", prefix, plain.Priority)
		}
		route.Metric = UnreachableDefaultMetric
		encoded, err := route.netlinkRoute()
		if err != nil {
			t.Fatalf("%s: %v", prefix, err)
		}
		if int64(encoded.Priority) != 4278198272 {
			t.Errorf("%s: priority %d, want 4278198272", prefix, encoded.Priority)
		}
	}
}
