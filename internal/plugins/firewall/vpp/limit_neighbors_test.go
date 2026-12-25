// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- which terms may stand beside a rate limit
// Related: limit_neighbors.go -- neighborsOf and refuseLimitsSharedByChains

package firewallvpp

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

func portTerm(name, protocol string, low, high uint16, actions ...firewall.Action) firewall.Term {
	return firewall.Term{
		Name: name,
		Matches: []firewall.Match{
			firewall.MatchProtocol{Protocol: protocol},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: low, Hi: high}}},
		},
		Actions: actions,
	}
}

func sourceTerm(name, prefix string, actions ...firewall.Action) firewall.Term {
	return firewall.Term{
		Name:    name,
		Matches: []firewall.Match{firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix(prefix)}}},
		Actions: actions,
	}
}

func icmpTerm(name string, icmpType uint8, actions ...firewall.Action) firewall.Term {
	return firewall.Term{Name: name, Matches: []firewall.Match{firewall.MatchICMPType{Type: icmpType}}, Actions: actions}
}

// VALIDATES: a limit is accepted only while no other term of its chain can take
// one of its packets with another result than VPP's, and a refusal names the
// limited term, the other term and which of the two directions differs.
// PREVENTS: VPP dropping a packet over the rate that a later term accepts, and
// VPP limiting a packet that an earlier term accepts.
func TestVerifyLimitNeighbors(t *testing.T) {
	limit := bytesASecond(1_000_000, 0)
	accept, drop := firewall.Accept{}, firewall.Drop{}
	ssh := portTerm("ssh", "tcp", 22, 22, limit, accept)
	established := firewall.Term{
		Name:    "established",
		Matches: []firewall.Match{firewall.MatchConnState{States: firewall.ConnStateEstablished | firewall.ConnStateRelated}},
		Actions: []firewall.Action{accept},
	}
	// ssh names no address, so an inet table refuses its limit for the IPv6
	// packets it takes. Its cases use family ip, where only the neighbors count.
	const ip, inet = firewall.FamilyIP, firewall.FamilyInet
	cases := []struct {
		name   string
		family firewall.TableFamily
		terms  []firewall.Term
		want   string // Empty for an accepted chain.
	}{
		{name: "alone", family: ip, terms: []firewall.Term{ssh}},
		{name: "another port", family: ip, terms: []firewall.Term{ssh, portTerm("web", "tcp", 80, 443, accept), portTerm("bgp", "tcp", 179, 179, accept)}},
		// VPP accepts the later fragments of both terms by the first one.
		{name: "earlier port of the same protocol", family: ip, terms: []firewall.Term{portTerm("web", "tcp", 80, 443, accept), ssh}, want: `after term "web", which accepts the same IPv4 fragments`},
		{name: "earlier icmp type", family: inet, terms: []firewall.Term{icmpTerm("ping", 8, accept), icmpTerm("unreachable", 3, limit, accept)}, want: `after term "ping", which accepts the same IPv4 fragments`},
		{name: "earlier port with its own limit", family: ip, terms: []firewall.Term{portTerm("web", "tcp", 80, 80, limit, accept), ssh}},
		{name: "earlier port that drops", family: ip, terms: []firewall.Term{portTerm("telnet", "tcp", 23, 23, drop), ssh}},
		{
			name: "earlier port of another source", family: ip,
			terms: []firewall.Term{
				{Name: "web", Matches: append(portTerm("", "tcp", 80, 80).Matches, sourceTerm("", "192.0.2.0/24").Matches...), Actions: []firewall.Action{accept}},
				{Name: "ssh", Matches: append(portTerm("", "tcp", 22, 22).Matches, sourceTerm("", "198.51.100.0/24").Matches...), Actions: []firewall.Action{limit, accept}},
			},
		},
		{name: "another protocol", family: ip, terms: []firewall.Term{portTerm("udp", "udp", 1, 65535, accept), ssh, icmpTerm("ping", 8, accept)}},
		{name: "another icmp type", family: inet, terms: []firewall.Term{icmpTerm("ping", 8, limit, accept), icmpTerm("unreachable", 3, accept)}},
		{name: "another source", family: inet, terms: []firewall.Term{sourceTerm("a", "192.0.2.0/24", limit, accept), sourceTerm("b", "198.51.100.0/24", accept)}},
		{name: "two limits apart", family: ip, terms: []firewall.Term{ssh, portTerm("dns", "udp", 53, 53, limit, accept)}},
		{name: "later drop of the same packets", family: ip, terms: []firewall.Term{ssh, {Name: "rest", Actions: []firewall.Action{drop}}}},

		{name: "later accept", family: ip, terms: []firewall.Term{ssh, sourceTerm("lan", "10.0.0.0/8", accept)}, want: `before term "lan"`},
		{name: "later accept of a port range", family: ip, terms: []firewall.Term{ssh, portTerm("low", "tcp", 1, 22, accept)}, want: `before term "low"`},
		{name: "later limit", family: ip, terms: []firewall.Term{ssh, sourceTerm("lan", "10.0.0.0/8", limit, accept)}, want: `before term "lan"`},
		{name: "later established", family: ip, terms: []firewall.Term{ssh, established}, want: `before term "established"`},
		{name: "earlier accept", family: ip, terms: []firewall.Term{sourceTerm("lan", "10.0.0.0/8", accept), ssh}, want: `after term "lan", which can accept`},
		{name: "earlier established", family: ip, terms: []firewall.Term{established, ssh}, want: `after term "established", which can accept`},
		// The ACL drops the packets of bogon before the policer counts them.
		{name: "earlier drop", family: ip, terms: []firewall.Term{sourceTerm("bogon", "192.0.2.0/24", drop), ssh}},
		{
			name: "one prefix inside the other", family: inet,
			terms: []firewall.Term{sourceTerm("a", "192.0.2.0/24", limit, accept), sourceTerm("b", "192.0.2.128/25", accept)},
			want:  `before term "b"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(familyTable(tc.family, tc.terms...))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("accepted")
			}
			for _, part := range []string{`table "wan" chain "input" term `, tc.want, "or set firewall backend kernel"} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("the refusal does not say %q: %v", part, err)
				}
			}
		})
	}
}

// VALIDATES: a limit after an accept of the same protocol is accepted when an
// earlier drop takes every later fragment of the limited term, and refused when
// the drop takes only some of them or stands after the accept. The refusal offers
// to move the limited term only when it passes no drop of its own packets, and
// otherwise names that drop.
// PREVENTS: a fix that makes the firewall accept packets a drop term took, and the
// refusal of a limit that VPP can hold.
func TestVerifyLimitAfterADropAndAnAccept(t *testing.T) {
	limit, accept, drop := bytesASecond(1_000_000, 0), firewall.Accept{}, firewall.Drop{}
	from := func(term firewall.Term, prefix string) firewall.Term {
		term.Matches = append(term.Matches, sourceTerm("", prefix).Matches...)
		return term
	}
	smtp, web := portTerm("smtp", "tcp", 25, 25, drop), portTerm("web", "tcp", 80, 80, accept)
	https := portTerm("https", "tcp", 443, 443, limit, accept)
	const moves, separates = `fix: move this term before term "web"`, `fix: give this term and term "web" different protocols or addresses`
	for _, tc := range []struct {
		name  string
		terms []firewall.Term
		want  string // Empty for an accepted chain.
		not   string
	}{
		{name: "drop of the protocol first", terms: []firewall.Term{smtp, web, https}},
		{name: "drop of a wider source first", terms: []firewall.Term{from(smtp, "192.0.0.0/16"), web, from(https, "192.0.2.0/24")}},
		{name: "drop of a narrower source first", terms: []firewall.Term{from(smtp, "192.0.2.0/24"), web, from(https, "192.0.0.0/16")}, want: moves},
		{name: "drop of one source, limit of all", terms: []firewall.Term{from(smtp, "192.0.2.0/24"), web, https}, want: moves},
		{name: "drop of another protocol first", terms: []firewall.Term{portTerm("dns", "udp", 53, 53, drop), web, https}, want: moves},
		{name: "drop of other packets between", terms: []firewall.Term{web, smtp, https}, want: moves, not: `"smtp"`},
		{name: "drop of the same packets before both", terms: []firewall.Term{sourceTerm("bogon", "192.0.2.0/24", drop), web, https}, want: moves, not: `"bogon"`},
		{name: "drop of the same packets between", terms: []firewall.Term{web, sourceTerm("bogon", "192.0.2.0/24", drop), https}, want: separates + `. Moving this term first is no fix here: it would also pass term "bogon"`, not: "fix: move"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(familyTable(firewall.FamilyIP, tc.terms...))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			requireRefusal(t, err, `term "https"`, "accepts the same IPv4 fragments", tc.want, "or set firewall backend kernel")
			if tc.not != "" && strings.Contains(err.Error(), tc.not) {
				t.Errorf("the refusal says %q: %v", tc.not, err)
			}
		})
	}
}

// VALIDATES: a limit is refused at the check and at the apply beside a chain of
// type nat in any table, with both places and a fix, and each of the two is
// accepted alone.
// PREVENTS: a limited term whose packets NAT rewrites before the limit reads them.
func TestLimitBesideNAT(t *testing.T) {
	limited := familyTable(firewall.FamilyIP, portTerm("ssh", "tcp", 22, 22, bytesASecond(1_000_000, 0), firewall.Accept{}))
	open := familyTable(firewall.FamilyIP, portTerm("ssh", "tcp", 22, 22, firewall.Accept{}))
	open[0].Chains[0].Hook = firewall.HookPrerouting
	open[0].Chains[0].Priority = -101
	nat := []firewall.Table{{
		Name: "nat", Family: firewall.FamilyIP,
		Chains: []firewall.Chain{{
			Name: "postrouting", IsBase: true, Type: firewall.ChainNAT,
			Hook: firewall.HookPostrouting, Policy: firewall.PolicyAccept,
			Terms: []firewall.Term{{
				Name:    "out",
				Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
				Actions: []firewall.Action{firewall.Masquerade{}},
			}},
		}},
	}}
	for name, tables := range map[string][]firewall.Table{
		"nat last":  {limited[0], nat[0]},
		"nat first": {nat[0], limited[0]},
	} {
		_, planned := planLimits(tables)
		for door, err := range map[string]error{"verify": Verify(tables), "apply": planned} {
			t.Run(name+"/"+door, func(t *testing.T) {
				requireRefusal(t, err, `table "wan" chain "input" term "ssh": limit-rate is not supported by backend vpp beside a chain of type nat`,
					`table "nat" chain "postrouting"`, "fix: delete every chain of type nat, or delete the limit-rate from this term, or set firewall backend kernel")
			})
		}
	}
	for name, tables := range map[string][]firewall.Table{"limit alone": limited, "nat beside an accept": {open[0], nat[0]}} {
		if err := Verify(tables); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// VALIDATES: two limits in different chains that can match one packet are
// refused at the check and at the apply. Two that share no packet are not
// refused for each other: the check refuses only their two chains, because VPP
// reads one filter chain in each direction, and the apply plans both limits.
// PREVENTS: a second limit that VPP ignores, because a packet meets one policer.
func TestLimitsOfTwoChains(t *testing.T) {
	limit := bytesASecond(1_000_000, 0)
	chains := func(second firewall.Term) []firewall.Table {
		input := baseChain(portTerm("ssh", "tcp", 22, 22, limit, firewall.Accept{}))
		forward := baseChain(second)
		forward.Name, forward.Hook = "forward", firewall.HookForward
		tables := simpleTable(input, forward)
		tables[0].Family = firewall.FamilyIP
		return tables
	}

	shared := chains(sourceTerm("lan", "10.0.0.0/8", limit, firewall.Accept{}))
	_, planned := planLimits(shared)
	for door, err := range map[string]error{"verify": Verify(shared), "apply": planned} {
		if err == nil {
			t.Errorf("%s: accepted", door)
			continue
		}
		for _, part := range []string{
			`chain "forward" term "lan"`, `chain "input" term "ssh"`,
			"fix: keep one of these chains, with the terms of both, and give its terms with a limit different protocols, addresses or ports",
		} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: the refusal does not say %q: %v", door, part, err)
			}
		}
	}

	// The fix, followed.
	if err := Verify(familyTable(firewall.FamilyIP,
		portTerm("ssh", "tcp", 22, 22, limit, firewall.Accept{}),
		portTerm("lan", "udp", 53, 53, limit, firewall.Accept{}),
	)); err != nil {
		t.Errorf("one chain with the terms of both is refused: %v", err)
	}

	apart := chains(portTerm("dns", "udp", 53, 53, limit, firewall.Accept{}))
	refusal := Verify(apart)
	requireRefusal(t, refusal, "more than one filter chain")
	if strings.Contains(refusal.Error(), "can match the same packets") {
		t.Errorf("two limits that share no packet are refused for each other: %v", refusal)
	}
	limits, err := planLimits(apart)
	if err != nil {
		t.Fatalf("plan of two limits that share no packet: %v", err)
	}
	if len(limits) != 2 {
		t.Errorf("planned %d limits, want 2", len(limits))
	}
}

// VALIDATES: a term that neither accepts nor drops is refused at the check.
// PREVENTS: a config that passes the check and fails at the apply, because no
// VPP ACL rule can hold such a term.
func TestVerifyRefusesATermWithoutAVerdict(t *testing.T) {
	err := Verify(simpleTable(baseChain(firewall.Term{
		Name: "nothing", Actions: []firewall.Action{firewall.FlowOffload{FlowtableName: "ft"}},
	})))
	if err == nil {
		t.Fatal("accepted")
	}
	for _, part := range []string{`term "nothing"`, "without accept or drop"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("the refusal does not say %q: %v", part, err)
		}
	}
}
