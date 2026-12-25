package firewallvpp

import (
	"math/bits"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/binapi/acl_types"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const kernelFixText = "set firewall backend kernel"

func familyTable(family firewall.TableFamily, terms ...firewall.Term) []firewall.Table {
	tables := simpleTable(baseChain(terms...))
	tables[0].Family = family
	return tables
}

func acceptTerm(name string, matches ...firewall.Match) firewall.Term {
	return firewall.Term{Name: name, Matches: matches, Actions: []firewall.Action{firewall.Accept{}}}
}

func dropTerm(name string, matches ...firewall.Match) firewall.Term {
	return firewall.Term{Name: name, Matches: matches, Actions: []firewall.Action{firewall.Drop{}}}
}

func source(prefix string) firewall.Match {
	return firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix(prefix)}}
}

func destination(prefix string) firewall.Match {
	return firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix(prefix)}}
}

func destinationPort(port uint16) firewall.Match {
	return firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: port, Hi: port}}}
}

func requireRefusal(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("accepted")
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("the refusal does not say %q: %v", part, err)
		}
	}
}

// VALIDATES: a term with a connection-state match is refused, whatever its
// states and its verdict are, with the table, the chain, the term and the fix.
// PREVENTS: an accept of established packets that accepts every packet, because
// a VPP ACL rule does not test the state.
func TestVerifyRefusesConnectionState(t *testing.T) {
	for name, states := range map[string]firewall.ConnState{
		"established":         firewall.ConnStateEstablished,
		"related":             firewall.ConnStateRelated,
		"established,related": firewall.ConnStateEstablished | firewall.ConnStateRelated,
		"new":                 firewall.ConnStateNew,
		"invalid":             firewall.ConnStateInvalid,
	} {
		match := firewall.MatchConnState{States: states}
		for _, term := range []firewall.Term{acceptTerm("return", match), dropTerm("return", match)} {
			t.Run(name, func(t *testing.T) {
				err := Verify(simpleTable(baseChain(term)))
				requireRefusal(t, err, `table "wan" chain "input" term "return": connection-state`,
					"not supported by backend vpp", "cannot test the state of a connection", kernelFixText)
				if got := strings.Count(err.Error(), "fix: "); got != 1 {
					t.Errorf("one fault is refused %d times: %v", got, err)
				}
			})
		}
	}
}

// VALIDATES: a port match is accepted beside tcp or udp only.
// PREVENTS: `destination-port 22; accept` that accepts every packet, and `drop`
// of an SCTP port that drops nothing.
func TestVerifyPortNeedsAProtocolVPPReadsPortsOf(t *testing.T) {
	protocol := func(name string) firewall.Match { return firewall.MatchProtocol{Protocol: name} }
	sourcePort := firewall.MatchSourcePort{Ranges: []firewall.PortRange{{Lo: 53, Hi: 53}}}
	cases := []struct {
		name string
		term firewall.Term
		want string // Empty for an accepted term.
	}{
		{name: "tcp", term: acceptTerm("t", protocol("tcp"), destinationPort(22))},
		{name: "udp", term: acceptTerm("t", sourcePort, protocol("udp"))},
		{name: "tcp from its flags", term: acceptTerm("t", firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN}, destinationPort(22))},
		{name: "protocol alone", term: acceptTerm("t", protocol("sctp"))},
		{name: "destination port alone", term: acceptTerm("t", destinationPort(22)), want: "needs a protocol match"},
		{name: "source port alone", term: dropTerm("t", sourcePort), want: "needs a protocol match"},
		{name: "sctp", term: dropTerm("t", protocol("sctp"), destinationPort(22)), want: "other than tcp or udp"},
		{name: "icmp", term: acceptTerm("t", destinationPort(22), protocol("icmp")), want: "other than tcp or udp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(simpleTable(baseChain(tc.term)))
			_, translated := translateTerm(&tc.term)
			if tc.want == "" {
				if err != nil {
					t.Errorf("verify: %v", err)
				}
				if translated != nil {
					t.Errorf("translate: %v", translated)
				}
				return
			}
			requireRefusal(t, err, `table "wan" chain "input" term "t": a port match`, tc.want, kernelFixText)
			requireRefusal(t, translated, `term "t"`, tc.want)
		})
	}
}

// VALIDATES: matches of two protocols in one term are refused, and two matches
// that name the same protocol are accepted, in either order.
// PREVENTS: the last match deciding the protocol of the rule, so `protocol udp`
// with `tcp-flags` accepts TCP packets.
func TestVerifyRefusesTwoProtocolsInOneTerm(t *testing.T) {
	syn := firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN}
	protocol := func(name string) firewall.Match { return firewall.MatchProtocol{Protocol: name} }
	cases := []struct {
		name    string
		matches []firewall.Match
		refused bool
	}{
		{name: "udp and tcp-flags", matches: []firewall.Match{protocol("udp"), syn}, refused: true},
		{name: "tcp-flags and udp", matches: []firewall.Match{syn, protocol("udp")}, refused: true},
		{name: "tcp and icmp-type", matches: []firewall.Match{protocol("tcp"), firewall.MatchICMPType{Type: 8}}, refused: true},
		{name: "tcp and icmpv6-type", matches: []firewall.Match{protocol("tcp"), firewall.MatchICMPv6Type{Type: 128}}, refused: true},
		{name: "icmp and icmpv6-type", matches: []firewall.Match{protocol("icmp"), firewall.MatchICMPv6Type{Type: 128}}, refused: true},
		{name: "tcp and tcp-flags", matches: []firewall.Match{protocol("tcp"), syn}},
		{name: "icmp-type and icmp", matches: []firewall.Match{firewall.MatchICMPType{Type: 8}, protocol("icmp")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			term := acceptTerm("t", tc.matches...)
			err := Verify(simpleTable(baseChain(term)))
			_, translated := translateTerm(&term)
			if !tc.refused {
				if err != nil {
					t.Errorf("verify: %v", err)
				}
				if translated != nil {
					t.Errorf("translate: %v", translated)
				}
				return
			}
			requireRefusal(t, err, `table "wan" chain "input" term "t": matches of different protocols`, kernelFixText)
			requireRefusal(t, translated, `term "t": matches of different protocols`)
		})
	}
}

// VALIDATES: a table is accepted for the packets VPP ACLs match, and an arp, a
// bridge and a netdev table are refused by name.
// PREVENTS: the rules of an arp table applied to every IPv4 packet.
func TestVerifyTableFamilies(t *testing.T) {
	for _, family := range []firewall.TableFamily{firewall.FamilyInet, firewall.FamilyIP, firewall.FamilyIP6} {
		if err := Verify(familyTable(family, acceptTerm("t"))); err != nil {
			t.Errorf("%s: %v", family, err)
		}
	}
	for _, family := range []firewall.TableFamily{firewall.FamilyARP, firewall.FamilyBridge, firewall.FamilyNetdev} {
		tables := familyTable(family, acceptTerm("t"))
		requireRefusal(t, Verify(tables), `table "wan": family `+family.String()+" is not supported by backend vpp", kernelFixText)
		if _, err := tableACLRules(family, &tables[0].Chains[0]); err == nil {
			t.Errorf("%s: translated", family)
		}
	}
}

// VALIDATES: each match Ze's own tables use and VPP has no field for is refused
// by its name and with a reason, and none reaches a rule.
// PREVENTS: "not recognized", which does not say what to change, and a rule that
// leaves the match out and takes every packet.
func TestVerifyNamesTheMatchVPPHasNoFieldFor(t *testing.T) {
	cases := []struct {
		match firewall.Match
		name  string
		why   string
	}{
		{firewall.MatchIPv4TTLBelow{Floor: 255}, "IPv4 TTL match", "TTL of a packet"},
		{firewall.MatchIPv6HopLimitBelow{Floor: 255}, "IPv6 hop limit floor match", "hop limit of a packet"},
		{firewall.MatchICMPErrorQuotedTCPPort{Port: 179, Side: firewall.QuotedPortSource}, "TCP port quoted in an ICMP error match", "ICMP error quotes"},
		{firewall.MatchICMPErrorQuotedDestination{Addr: netip.MustParseAddr("192.0.2.1")}, "destination address quoted in an ICMP error match", "ICMP error quotes"},
		{firewall.MatchARPOperation{Operation: firewall.ARPOperationRequest}, "ARP operation match", "ARP is neither"},
		{firewall.MatchARPSenderAddress{Addr: netip.MustParseAddr("192.0.2.1")}, "ARP sender address match", "ARP is neither"},
		{firewall.MatchNDTargetAddress{Addr: netip.MustParseAddr("2001:db8::1")}, "neighbor discovery target address match", "nothing after them"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			term := dropTerm("t", tc.match)
			err := Verify(simpleTable(baseChain(term)))
			requireRefusal(t, err, `table "wan" chain "input" term "t": `+tc.name+" is not supported by backend vpp", tc.why, kernelFixText)
			if err != nil && strings.Contains(err.Error(), "not recognized") {
				t.Errorf("the refusal does not know the match: %v", err)
			}
			_, translated := translateTerm(&term)
			requireRefusal(t, translated, `term "t"`, "no ACL field")
		})
	}
}

// unknownMatch is a match type a later model adds.
type unknownMatch struct{ firewall.Match }

// VALIDATES: a match the translation has no case for is an error that names it.
// PREVENTS: a rule without the match, which takes every packet.
func TestTranslateRefusesAnUnknownMatch(t *testing.T) {
	term := acceptTerm("t", unknownMatch{})
	rules, err := translateTerm(&term)
	requireRefusal(t, err, `term "t"`, "unknownMatch")
	if len(rules) != 0 {
		t.Errorf("rules = %v, want none", rules)
	}

	term = acceptTerm("t", firewall.MatchConnState{States: firewall.ConnStateEstablished})
	_, err = translateTerm(&term)
	requireRefusal(t, err, `term "t"`, "connection-state")
}

func filterChain(name string, hook firewall.ChainHook, terms ...firewall.Term) firewall.Chain {
	ch := baseChain(terms...)
	ch.Name, ch.Hook = name, hook
	return ch
}

// VALIDATES: two filter chains whose packets VPP filters at one place are
// refused with both named, in one table and across tables, and one chain for
// each direction is accepted.
// PREVENTS: a chain that never decides a packet, because the policy of an
// earlier one matches all of them.
func TestVerifyRefusesAHiddenChain(t *testing.T) {
	web := acceptTerm("web", firewall.MatchProtocol{Protocol: "tcp"}, destinationPort(80))
	input := filterChain("in", firewall.HookInput, web)
	preAllow := filterChain("in", firewall.HookPrerouting, web)
	preAllow.Priority = -101
	srcNAT := natChain(firewall.HookPostrouting, firewall.Term{
		Name:    "out",
		Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
		Actions: []firewall.Action{firewall.Masquerade{}},
	})
	srcNAT.Name = "srcnat"
	dstNAT := natChain(firewall.HookPrerouting, firewall.Term{
		Name: "web-dnat",
		Matches: []firewall.Match{
			firewall.MatchInputInterface{Name: "wan0"},
			firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}},
			firewall.MatchProtocol{Protocol: "tcp"},
			destinationPort(443),
		},
		Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.5"), Port: 8443}},
	})
	dstNAT.Name = "dstnat"
	other := func(chain firewall.Chain) firewall.Table {
		return firewall.Table{Name: "lan", Family: firewall.FamilyInet, Chains: []firewall.Chain{chain}}
	}
	cases := []struct {
		name   string
		tables []firewall.Table
		want   []string // Empty for accepted tables.
	}{
		{name: "one for each direction", tables: simpleTable(input, filterChain("out", firewall.HookOutput, web))},
		{name: "beside a nat chain", tables: []firewall.Table{{Name: "wan", Family: firewall.FamilyIP, Chains: []firewall.Chain{preAllow, srcNAT, dstNAT}}}},
		{name: "the same rules on both hooks", tables: simpleTable(input, filterChain("fwd", firewall.HookForward, web))},
		{
			name: "one table", tables: simpleTable(input, filterChain("fwd", firewall.HookForward)),
			want: []string{`table "wan" chain "in" and table "wan" chain "fwd"`, "packets that arrive"},
		},
		{
			name: "two tables", tables: append(simpleTable(input), other(filterChain("raw", firewall.HookPrerouting))),
			want: []string{`table "wan" chain "in" and table "lan" chain "raw"`, "packets that arrive"},
		},
		{
			name: "leaving", tables: append(simpleTable(filterChain("out", firewall.HookOutput, web)), other(filterChain("post", firewall.HookPostrouting))),
			want: []string{`table "wan" chain "out" and table "lan" chain "post"`, "packets that leave"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(tc.tables)
			if len(tc.want) == 0 {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			requireRefusal(t, err, append(tc.want, "more than one filter chain", kernelFixText)...)
		})
	}

	t.Run("same rules in another family", func(t *testing.T) {
		tables := append(familyTable(firewall.FamilyIP, web), familyTable(firewall.FamilyIP6, web)...)
		requireRefusal(t, Verify(tables), "more than one filter chain")
	})
}

// VALIDATES: when the other chain is in a table that Ze writes, the refusal says
// which plugin writes it, what decides its rules and what shows them.
// PREVENTS: a refusal that names a chain the operator cannot find in the config.
func TestVerifyNamesTheWriterOfAHiddenChain(t *testing.T) {
	const reserved = "ze_test_vpp_hidden"
	firewall.MustReserveTableNames("test-vpp-hidden", firewall.TableControl{
		Plugin: "test-guard plugin", Decides: "the guard section", Command: "show guard",
	}, reserved)
	tables := append(simpleTable(baseChain(acceptTerm("web"))), firewall.Table{
		Name: reserved, Family: firewall.FamilyInet, Chains: []firewall.Chain{filterChain("guard", firewall.HookInput, dropTerm("bad", source("192.0.2.0/24")))},
	})
	requireRefusal(t, Verify(tables), `table "wan" chain "input" and table "`+reserved+`" chain "guard"`,
		"the test-guard plugin writes table", "the guard section", "show guard")
}

// describeRules writes each rule as verdict, family, protocol and prefixes.
func describeRules(rules []acl_types.ACLRule) []string {
	described := make([]string, 0, len(rules))
	for i := range rules {
		rule := &rules[i]
		var tb textbuf.Buffer
		verdict := "deny"
		if rule.IsPermit == acl_types.ACL_ACTION_API_PERMIT {
			verdict = "permit"
		}
		tb.Str(verdict)
		for _, prefix := range []ip_types.Prefix{rule.SrcPrefix, rule.DstPrefix} {
			family := " ip4/"
			if prefix.Address.Af == ip_types.ADDRESS_IP6 {
				family = " ip6/"
			}
			tb.Str(family).Uint(uint64(prefix.Len))
		}
		described = append(described, tb.Str(" proto ").Uint(uint64(rule.Proto)).String())
	}
	return described
}

// VALIDATES: a term gives a rule for each address family it reaches in its
// table, both prefixes of a rule are of its family, the policy covers the
// families of the table, and an ip or ip6 table lets the other family through,
// as the kernel does.
// PREVENTS: an address-less term that is an IPv4 rule only, an IPv6 destination
// that VPP refuses at the apply, and an ip table that drops all IPv6.
func TestTableACLRulesByFamily(t *testing.T) {
	const (
		deny4 = "deny ip4/0 ip4/0 proto 0"
		deny6 = "deny ip6/0 ip6/0 proto 0"
		pass4 = "permit ip4/0 ip4/0 proto 0"
		pass6 = "permit ip6/0 ip6/0 proto 0"
	)
	tcp := firewall.MatchProtocol{Protocol: "tcp"}
	cases := []struct {
		name   string
		family firewall.TableFamily
		term   firewall.Term
		want   []string
	}{
		{
			name: "inet without address", family: firewall.FamilyInet, term: acceptTerm("t", tcp),
			want: []string{"permit ip4/0 ip4/0 proto 6", "permit ip6/0 ip6/0 proto 6", deny4, deny6},
		},
		{
			name: "ip without address", family: firewall.FamilyIP, term: acceptTerm("t", tcp),
			want: []string{"permit ip4/0 ip4/0 proto 6", deny4, pass6},
		},
		{
			name: "ip6 without address", family: firewall.FamilyIP6, term: acceptTerm("t", tcp),
			want: []string{"permit ip6/0 ip6/0 proto 6", deny6, pass4},
		},
		{
			name: "every IPv4 address", family: firewall.FamilyInet, term: acceptTerm("t", source("0.0.0.0/0")),
			want: []string{pass4, deny4, deny6},
		},
		{
			name: "every IPv6 address", family: firewall.FamilyInet, term: acceptTerm("t", source("::/0")),
			want: []string{pass6, deny4, deny6},
		},
		{
			name: "IPv6 destination alone", family: firewall.FamilyInet, term: acceptTerm("t", destination("2001:db8::/32")),
			want: []string{"permit ip6/0 ip6/32 proto 0", deny4, deny6},
		},
		{
			name: "icmp-type", family: firewall.FamilyInet, term: acceptTerm("t", firewall.MatchICMPType{Type: 8}),
			want: []string{"permit ip4/0 ip4/0 proto 1", deny4, deny6},
		},
		{
			name: "icmpv6-type", family: firewall.FamilyInet, term: acceptTerm("t", firewall.MatchICMPv6Type{Type: 135}),
			want: []string{"permit ip6/0 ip6/0 proto 58", deny4, deny6},
		},
		{
			name: "icmpv6-type in ip6", family: firewall.FamilyIP6, term: acceptTerm("t", firewall.MatchICMPv6Type{Type: 135}),
			want: []string{"permit ip6/0 ip6/0 proto 58", deny6, pass4},
		},
		{
			name: "protocol icmpv6", family: firewall.FamilyInet, term: acceptTerm("t", firewall.MatchProtocol{Protocol: "icmpv6"}),
			want: []string{"permit ip4/0 ip4/0 proto 58", "permit ip6/0 ip6/0 proto 58", deny4, deny6},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tables := familyTable(tc.family, tc.term)
			if err := Verify(tables); err != nil {
				t.Fatalf("verify: %v", err)
			}
			rules, err := tableACLRules(tc.family, &tables[0].Chains[0])
			if err != nil {
				t.Fatalf("translate: %v", err)
			}
			if got := describeRules(rules); !slices.Equal(got, tc.want) {
				t.Errorf("rules =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}

	accept := baseChain()
	accept.Policy = firewall.PolicyAccept
	rules, err := tableACLRules(firewall.FamilyInet, &accept)
	if err != nil {
		t.Fatalf("policy accept: %v", err)
	}
	if got, want := describeRules(rules), []string{pass4, pass6}; !slices.Equal(got, want) {
		t.Errorf("policy accept = %v, want %v", got, want)
	}
}

// VALIDATES: a term whose matches name two address families, or packets its
// table never sees, is refused at the check and gives no rule.
// PREVENTS: a rule of one family for a term that matches no packet at all.
func TestVerifyRefusesAddressFamiliesThatNoPacketHas(t *testing.T) {
	cases := []struct {
		name   string
		family firewall.TableFamily
		term   firewall.Term
		want   string
	}{
		{"source and destination", firewall.FamilyInet, acceptTerm("t", source("192.0.2.0/24"), destination("2001:db8::/32")), "IPv4 and IPv6 matches in one term"},
		{"icmp-type and IPv6", firewall.FamilyInet, acceptTerm("t", firewall.MatchICMPType{Type: 8}, source("2001:db8::/32")), "IPv4 and IPv6 matches in one term"},
		{"icmpv6-type and IPv4", firewall.FamilyInet, acceptTerm("t", firewall.MatchICMPv6Type{Type: 135}, source("192.0.2.0/24")), "IPv4 and IPv6 matches in one term"},
		{"IPv6 in ip", firewall.FamilyIP, acceptTerm("t", source("2001:db8::/32")), "a table of family ip never sees"},
		{"IPv4 in ip6", firewall.FamilyIP6, acceptTerm("t", destination("192.0.2.0/24")), "a table of family ip6 never sees"},
		{"icmpv6-type in ip", firewall.FamilyIP, acceptTerm("t", firewall.MatchICMPv6Type{Type: 135}), "a table of family ip never sees"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tables := familyTable(tc.family, tc.term)
			requireRefusal(t, Verify(tables), `table "wan" chain "input" term "t"`, tc.want)
			if rules, err := tableACLRules(tc.family, &tables[0].Chains[0]); err == nil {
				t.Errorf("translated to %v", describeRules(rules))
			}
		})
	}
}

// VALIDATES: a limit is accepted on a term of IPv4 packets, and refused on one
// that also takes IPv6 packets, which the policer does not see.
// PREVENTS: IPv6 packets of a limited term that pass at any rate.
func TestVerifyLimitOnBothFamilies(t *testing.T) {
	limited := func(matches ...firewall.Match) firewall.Term {
		return firewall.Term{
			Name: "ssh", Matches: append(matches, firewall.MatchProtocol{Protocol: "tcp"}, destinationPort(22)),
			Actions: []firewall.Action{bytesASecond(1_000_000, 0), firewall.Accept{}},
		}
	}
	if err := Verify(familyTable(firewall.FamilyIP, limited())); err != nil {
		t.Errorf("ip table: %v", err)
	}
	if err := Verify(familyTable(firewall.FamilyInet, limited(source("0.0.0.0/0")))); err != nil {
		t.Errorf("inet table with an IPv4 address: %v", err)
	}
	both := familyTable(firewall.FamilyInet, limited())
	requireRefusal(t, Verify(both), `table "wan" chain "input" term "ssh": limit-rate on a term that takes IPv4 and IPv6 packets`,
		"fix: add an IPv4 address match to this term, such as source-address 0.0.0.0/0, or set family ip on the table, which then filters no IPv6 packet and lets every one through",
		kernelFixText)

	rules, err := tableACLRules(firewall.FamilyInet, &both[0].Chains[0])
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if got := describeRules(rules); slices.Contains(got, "permit ip6/0 ip6/0 proto 6") {
		t.Errorf("IPv6 packets pass without a limit: %v", got)
	}
}

// tokensPerPeriod is compute_policer_params of VPP v26.06 for a policer with one
// rate: the exact tokens a period, and those VPP adds.
func tokensPerPeriod(clockHz float64, kilobits uint32, burst uint64) (exact float64, held uint32) {
	const ticksPerPeriod = 1 << 17
	octets := float64(kilobits) * 125 / (clockHz / ticksPerPeriod)
	largest := max(uint32(burst), uint32(octets)<<10)
	exact = octets * float64(uint64(1)<<bits.LeadingZeros32(largest))
	return exact, uint32(max(exact, 1))
}

// VALIDATES: the largest burst Ze accepts keeps the rate VPP holds within one
// percent on every clock from 1 to 8 GHz, and one octet more is refused where
// it would not.
// PREVENTS: a burst that makes VPP police at another rate than the config says.
func TestPolicerBurstBound(t *testing.T) {
	for _, kilobits := range []uint32{1, 3, 8, 1000, 1_000_000, 100_000_000} {
		largest := policerBurstMax(kilobits)
		for _, clockHz := range []float64{1e9, 2.4e9, 8e9} {
			exact, held := tokensPerPeriod(clockHz, kilobits, largest)
			if lost := (exact - float64(held)) / exact; lost < 0 || lost > 0.01 {
				t.Errorf("%d kbit/s, burst %d, %.0f Hz: VPP holds %d tokens for %.2f", kilobits, largest, clockHz, held, exact)
			}
		}
		if largest < 1<<32-1 {
			if exact, _ := tokensPerPeriod(8e9, kilobits, largest+1); exact >= 100 {
				t.Errorf("%d kbit/s: burst %d is refused at %.2f tokens a period", kilobits, largest+1, exact)
			}
		}
	}

	for burst, refused := range map[uint32]bool{65535: false, 65536: true} {
		_, err := planPolicer("here", "name", bytesASecond(125, burst))
		if !refused {
			if err != nil {
				t.Errorf("burst %d: %v", burst, err)
			}
			continue
		}
		requireRefusal(t, err, "here: burst 65536 at this limit-rate", "write burst 65535 or less", kernelFixText)
	}
	for _, rate := range []uint64{125, 125_000, 125_000_000, 1_250_000_000, 125_000_000_000} {
		if _, err := planPolicer("here", "name", bytesASecond(rate, 0)); err != nil {
			t.Errorf("the burst Ze chooses for %d bytes a second: %v", rate, err)
		}
	}
}
