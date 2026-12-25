// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- names, verdicts, families and bursts VPP holds as written
// Related: classify.go -- policerBurstMin and planPolicer
// Related: translate.go -- refuseTwoVerdicts
// Related: families.go -- termFamilies

package firewallvpp

import (
	"math"
	"math/bits"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// VALIDATES: the smallest burst Ze accepts holds the tokens of one period on
// every clock and one packet, and the length of no IPv4 packet wraps in 32 bits.
// One octet less is refused with that number, and the burst Ze chooses is
// accepted at every rate.
// PREVENTS: a burst that VPP fills and cuts at each period, so that a limit of 1
// GB a second gives far less, and a packet larger than the burst that passes at
// any rate because its length in tokens wraps.
func TestPolicerBurstMinimum(t *testing.T) {
	rates := []uint32{math.MaxUint32}
	for shift := range 32 {
		rates = append(rates, 1<<shift, 1<<shift+1)
	}
	for _, kilobits := range rates {
		rate := uint64(kilobits) * octetsPerKilobit
		smallest := policerBurstMin(kilobits)
		for _, clockHz := range []float64{19.2e6, 25e6, 1e9, 8e9} {
			period := float64(rate) * (1 << 17) / clockHz
			if room := float64(smallest) - 65535; period >= room+1 {
				t.Errorf("%d kbit/s at %.0f Hz: a period adds %.0f octets and the burst has room for %.0f beside a packet", kilobits, clockHz, period, room)
			}
			// compute_policer_params: the scale leaves the larger of the burst and
			// 1024 periods inside 32 bits.
			scale := bits.LeadingZeros32(max(uint32(smallest), uint32(uint64(period))<<10))
			if uint64(65535)<<scale > math.MaxUint32 {
				t.Errorf("%d kbit/s at %.0f Hz: the length of a packet of 65535 octets wraps at scale %d", kilobits, clockHz, scale)
			}
		}
		if _, err := planPolicer("here", "name", bytesASecond(rate, 0)); err != nil {
			t.Errorf("%d kbit/s: the burst Ze chooses is refused: %v", kilobits, err)
		}
	}

	// 125 MB a second is 853333 octets in a period of 2^17 ticks at 19.2 MHz.
	for burst, refused := range map[uint32]bool{2048: true, 918_867: true, 918_868: false} {
		_, err := planPolicer("here", "name", bytesASecond(125_000_000, burst))
		if refused {
			requireRefusal(t, err, "here: burst ", "write burst 918868 or more", kernelFixText)
			continue
		}
		if err != nil {
			t.Errorf("burst %d: %v", burst, err)
		}
	}
}

// VALIDATES: an ACL tag, a NAT tag and a policer name of 63 octets pass the
// check, and one of 64 is refused.
// PREVENTS: a name of 64 octets, which VPP refuses for an ACL and cuts when it
// lists a policer, so that the next apply cannot find its own policer.
func TestVerifyNameLengths(t *testing.T) {
	nat := func(term string) []firewall.Table {
		src := firewall.Chain{
			Name: "srcnat", IsBase: true, Type: firewall.ChainNAT,
			Hook: firewall.HookPostrouting, Priority: 100, Policy: firewall.PolicyAccept,
			Terms: []firewall.Term{{
				Name:    "out",
				Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
				Actions: []firewall.Action{firewall.Masquerade{}},
			}},
		}
		dst := firewall.Chain{
			Name: "input", IsBase: true, Type: firewall.ChainNAT,
			Hook: firewall.HookPrerouting, Priority: -100, Policy: firewall.PolicyAccept,
			Terms: []firewall.Term{{
				Name: term,
				Matches: []firewall.Match{
					firewall.MatchInputInterface{Name: "wan0"},
					firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}},
					firewall.MatchProtocol{Protocol: "tcp"},
					firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 80}}},
				},
				Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.1"), Port: 8080}},
			}},
		}
		return []firewall.Table{{Name: "wan", Family: firewall.FamilyIP, Chains: []firewall.Chain{src, dst}}}
	}
	acl := func(chain string) []firewall.Table {
		ch := baseChain(acceptTerm("web"))
		ch.Name = chain
		return simpleTable(ch)
	}
	limit := func(term string) []firewall.Table {
		return familyTable(firewall.FamilyIP, firewall.Term{
			Name: term, Actions: []firewall.Action{bytesASecond(1_000_000, 0), firewall.Accept{}},
		})
	}
	for _, tc := range []struct {
		name   string
		empty  string // The name in VPP when the varying part is empty.
		tables func(part string) []firewall.Table
	}{
		{"ACL tag", aclTag("wan", ""), acl},
		{"NAT tag", natTag("wan", "input", ""), nat},
		{"policer name", limitPolicerName("wan", "input", ""), limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fits := strings.Repeat("x", 63-len(tc.empty))
			if err := Verify(tc.tables(fits)); err != nil {
				t.Errorf("63 octets: %v", err)
			}
			requireRefusal(t, Verify(tc.tables(fits+"x")), "exceeds", "63-byte limit")
		})
	}
}

// VALIDATES: a term with both accept and drop is refused by the check and by the
// translation, in either order.
// PREVENTS: the last of the two deciding on VPP, and the first on the kernel.
func TestVerifyRefusesTwoVerdicts(t *testing.T) {
	accept, drop := firewall.Accept{}, firewall.Drop{}
	for name, actions := range map[string][]firewall.Action{
		"accept first": {accept, drop},
		"drop first":   {drop, accept},
	} {
		t.Run(name, func(t *testing.T) {
			term := firewall.Term{Name: "both", Actions: actions}
			requireRefusal(t, Verify(familyTable(firewall.FamilyInet, term)),
				`table "wan" chain "input" term "both": accept and drop in one term`, "fix: ")
			_, err := translateTerm(&term)
			requireRefusal(t, err, `term "both": accept and drop in one term`)
		})
	}
}

// VALIDATES: a term restricted to one address family becomes a rule of that
// family alone, and counts as an IPv4 term for a limit.
// PREVENTS: a term for IPv4 that accepts the same IPv6 packets on VPP.
func TestTermOfOneFamily(t *testing.T) {
	for family, unwanted := range map[firewall.TableFamily]string{
		firewall.FamilyIP:  "permit ip6",
		firewall.FamilyIP6: "permit ip4",
	} {
		term := acceptTerm("web", firewall.MatchProtocol{Protocol: "tcp"})
		term.NFProto = family
		ch := baseChain(term)
		rules, err := tableACLRules(firewall.FamilyInet, &ch)
		if err != nil {
			t.Fatal(err)
		}
		described := describeRules(rules)
		if slices.ContainsFunc(described, func(rule string) bool { return strings.HasPrefix(rule, unwanted) }) {
			t.Errorf("family %s: rules = %v, and one accepts the other family", family, described)
		}
		if !slices.ContainsFunc(described, func(rule string) bool { return strings.HasPrefix(rule, "permit ") }) {
			t.Errorf("family %s: rules = %v, and none accepts", family, described)
		}
	}

	limited := portTerm("ssh", "tcp", 22, 22, bytesASecond(1_000_000, 0), firewall.Accept{})
	limited.NFProto = firewall.FamilyIP
	if err := Verify(familyTable(firewall.FamilyInet, limited)); err != nil {
		t.Errorf("a limit on the IPv4 packets of an inet table: %v", err)
	}
}
