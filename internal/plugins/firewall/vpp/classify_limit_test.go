// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- what a rate limit becomes in VPP
// Related: classify.go -- planTerm and limitPolicer
// Related: limit_neighbors_test.go -- the terms that may stand beside a limit

package firewallvpp

import (
	"net/netip"
	"strings"
	"testing"

	"go.fd.io/govpp/binapi/policer_types"

	"github.com/ze-software/ze/internal/component/firewall"
)

func bytesASecond(rate uint64, burst uint32) firewall.Limit {
	return firewall.Limit{Rate: rate, Unit: "second", Dimension: firewall.RateDimensionBytes, Burst: burst}
}

// VALIDATES: the rate and the burst of a limit in bytes reach VPP unchanged, in
// the units it reads: kilobits per second and octets.
// PREVENTS: a default bucket smaller than one packet, which lets that packet pass
// at any rate, and one above 32 bits, which VPP cuts without a word.
func TestLimitPolicerUnits(t *testing.T) {
	cases := []struct {
		name  string
		limit firewall.Limit
		cir   uint32
		cb    uint64
	}{
		{"one second of burst", bytesASecond(1_000_000, 0), 8000, 1_000_000},
		{"burst given", bytesASecond(1_000_000, 80_000), 8000, 80_000},
		{"one second of burst is below one packet", bytesASecond(1000, 0), 8, 65535 + 6},
		{"smallest rate", bytesASecond(125, 0), 1, 65535},
		{"one second of burst is above 32 bits", bytesASecond(5_000_000_000, 0), 40_000_000, 1<<32 - 1},
		{
			"bytes a minute", firewall.Limit{Rate: 120_000, Unit: "minute", Dimension: firewall.RateDimensionBytes},
			16, 65535 + 13,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := limitPolicer("ze-fw/a/b/c", &tc.limit)
			if err != nil {
				t.Fatal(err)
			}
			if got.RateType != policer_types.SSE2_QOS_RATE_API_KBPS {
				t.Errorf("rate type = %v, want kilobits per second", got.RateType)
			}
			if got.Cir != tc.cir {
				t.Errorf("rate = %d, want %d", got.Cir, tc.cir)
			}
			if got.Cb != tc.cb {
				t.Errorf("burst = %d, want %d", got.Cb, tc.cb)
			}
			if got.Eir != 0 {
				t.Errorf("excess rate = %d, and VPP refuses a one-rate policer that has one", got.Eir)
			}
			if got.Eb != 0 {
				t.Errorf("excess burst = %d, and VPP refuses a one-rate policer that has one", got.Eb)
			}
		})
	}
}

// VALIDATES: a rate VPP has no exact number for is an error, and one between two
// rates names both.
// PREVENTS: a rounded rate: 126 bytes a second programmed as 250.
func TestLimitPolicerRefusesARateVPPCannotHold(t *testing.T) {
	bytesRate := firewall.RateDimensionBytes
	cases := []struct {
		name  string
		limit firewall.Limit
		want  string
	}{
		{"one packet a day", firewall.Limit{Rate: 1, Unit: "day", Dimension: firewall.RateDimensionPackets}, "does not count bytes"},
		{"1000 packets a second", firewall.Limit{Rate: 1000, Unit: "second", Dimension: firewall.RateDimensionPackets}, "does not count bytes"},
		{"no dimension", firewall.Limit{Rate: 1000, Unit: "second"}, "does not count bytes"},
		{"124 bytes a second", bytesASecond(124, 0), "125bytes/second"},
		{"126 bytes a second", bytesASecond(126, 0), "125bytes/second and 250bytes/second"},
		{"1mbytes a second", bytesASecond(1<<20, 0), "1048500bytes/second and 1048625bytes/second"},
		{"59 seconds of a kilobit a minute", firewall.Limit{Rate: 7375, Unit: "minute", Dimension: bytesRate}, "7500bytes/minute"},
		{"above 32 bits of kilobits", bytesASecond(125<<32, 0), "above the largest rate"},
		{"largest rate in bytes", bytesASecond(1<<64-1, 0), "above the largest rate"},
		{"unknown unit", firewall.Limit{Rate: 1000, Unit: "week", Dimension: bytesRate}, `unknown limit unit "week"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := limitPolicer("ze-fw/a/b/c", &tc.limit)
			if err == nil {
				t.Fatalf("accepted as rate %d", got.Cir)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not say %q", err, tc.want)
			}
		})
	}
}

// VALIDATES: each limit VPP cannot apply as written is refused once, with the
// table, the chain, the term, the reason and the fix.
// PREVENTS: a limit that polices packets the term does not name, that drops what
// the config accepts, or that VPP holds to another rate.
func TestPlanTermRefusals(t *testing.T) {
	limit := bytesASecond(1_000_000, 0)
	over := limit
	over.Over = true
	packets := firewall.Limit{Rate: 1000, Unit: "second", Dimension: firewall.RateDimensionPackets}
	accept := firewall.Accept{}
	limited := []firewall.Action{limit, accept}
	cases := []struct {
		name    string
		family  firewall.TableFamily
		hook    firewall.ChainHook
		policy  firewall.Policy
		matches []firewall.Match
		actions []firewall.Action
		want    string
	}{
		{name: "mark-set", actions: []firewall.Action{firewall.SetMark{Value: 1}, accept}, want: "mark-set is not supported by backend vpp"},
		{name: "mark-set beside a limit", actions: []firewall.Action{firewall.SetMark{Value: 1}, limit, accept}, want: "mark-set is not supported by backend vpp"},
		{name: "over the rate", actions: []firewall.Action{over, accept}, want: "over its rate"},
		{name: "two limits", actions: []firewall.Action{limit, limit, accept}, want: "more than one limit-rate"},
		{name: "beside drop", actions: []firewall.Action{limit, firewall.Drop{}}, want: "beside drop"},
		{name: "no verdict", actions: []firewall.Action{limit}, want: "without accept"},
		{name: "output hook", hook: firewall.HookOutput, actions: limited, want: "on hook output"},
		{name: "ip6 table", family: firewall.FamilyIP6, actions: limited, want: "family ip6"},
		{name: "policy accept", policy: firewall.PolicyAccept, actions: limited, want: "without policy drop"},
		{name: "packets", actions: []firewall.Action{packets, accept}, want: "limit-rate in packets"},
		{name: "rate between two kilobits", actions: []firewall.Action{bytesASecond(126, 0), accept}, want: "125bytes/second and 250bytes/second"},
		{name: "burst below one frame", actions: []firewall.Action{bytesASecond(1_000_000, 2047), accept}, want: "burst 2047"},
		{name: "burst too large for the rate", actions: []firewall.Action{bytesASecond(125, 65536), accept}, want: "write burst 65535 or less"},
		{
			name:    "connection state",
			matches: []firewall.Match{firewall.MatchConnState{States: firewall.ConnStateEstablished}},
			actions: limited, want: "connection-state is not a field of the packet",
		},
		{
			name: "two prefixes",
			matches: []firewall.Match{firewall.MatchSourceAddress{Prefixes: []netip.Prefix{
				netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"),
			}}},
			actions: limited, want: "source address with 2 prefixes",
		},
		{
			name:    "IPv6 address",
			matches: []firewall.Match{firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")}}},
			actions: limited, want: "IPv6 source address 2001:db8::/32",
		},
		{
			name: "port range",
			matches: []firewall.Match{
				firewall.MatchProtocol{Protocol: "tcp"},
				firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 1, Hi: 9}}},
			},
			actions: limited, want: "destination port range 1-9",
		},
		{
			name:    "port without a protocol",
			matches: []firewall.Match{firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 22, Hi: 22}}}},
			actions: limited, want: "needs a protocol match",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tbl := firewall.Table{Name: "wan", Family: firewall.FamilyInet}
			if tc.family != 0 {
				tbl.Family = tc.family
			}
			ch := firewall.Chain{
				Name: "edge", IsBase: true, Type: firewall.ChainFilter,
				Hook: firewall.HookInput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "web", Matches: tc.matches, Actions: tc.actions}},
			}
			if tc.hook != 0 {
				ch.Hook = tc.hook
			}
			if tc.policy != 0 {
				ch.Policy = tc.policy
			}

			_, _, err := planTerm(&tbl, &ch, 0)
			if err == nil {
				t.Fatal("accepted")
			}
			for _, part := range []string{`table "wan"`, `chain "edge"`, `term "web"`, "set firewall backend kernel", tc.want} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("the refusal does not say %s: %v", part, err)
				}
			}
			if got := strings.Count(err.Error(), "fix: "); got != 1 {
				t.Errorf("one fault is refused %d times: %v", got, err)
			}
		})
	}
}

// VALIDATES: a term without a limit plans nothing and is accepted, whatever its
// chain is, because the limit rules are not about it.
func TestPlanTermWithoutALimit(t *testing.T) {
	tbl := firewall.Table{Name: "wan", Family: firewall.FamilyIP6}
	ch := firewall.Chain{
		Name: "out", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookOutput,
		Terms: []firewall.Term{{Name: "web", Actions: []firewall.Action{firewall.Drop{}}}},
	}
	_, limited, err := planTerm(&tbl, &ch, 0)
	if err != nil {
		t.Fatal(err)
	}
	if limited {
		t.Error("a term without a limit was planned as one")
	}
}

// VALIDATES: traffic control does not take a firewall policer for its own, and
// the verifier measures the name VPP gets: 63 octets pass and 64 do not.
// PREVENTS: its startup cleanup, which deletes every policer named ze/...,
// removing the limits of the firewall, and a name the verifier accepted that VPP
// cannot hold.
func TestLimitPolicerNameIsNotATrafficControlName(t *testing.T) {
	name := limitPolicerName("wan", "input", "ssh")
	if strings.HasPrefix(name, "ze/") {
		t.Errorf("policer name %q starts with ze/, which traffic control deletes", name)
	}
	fits := strings.Repeat("x", 63-len(limitPolicerName("wan", "input", "")))
	for term, refused := range map[string]bool{fits: false, fits + "x": true} {
		err := Verify(familyTable(firewall.FamilyIP, firewall.Term{
			Name: term, Actions: []firewall.Action{bytesASecond(1_000_000, 0), firewall.Accept{}},
		}))
		if (err != nil) != refused {
			t.Errorf("a policer name of %d octets: err = %v, want refused %v", len(limitPolicerName("wan", "input", term)), err, refused)
		}
		if refused {
			requireRefusal(t, err, "exceeds")
		}
	}
}
