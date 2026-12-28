//go:build linux

package firewallvpp

import (
	"net/netip"
	"testing"

	"go.fd.io/govpp/binapi/nat_types"

	"github.com/ze-software/ze/internal/component/firewall"
)

// TestBuildDNATMappingProtocol checks that plannedDNATToMapping populates the
// exact VPP NAT44-ED static mapping fields from planNAT for TCP and UDP, and
// that planNAT refuses protocols VPP NAT44-ED port mappings cannot hold as
// well as unknown or missing protocol matches.
//
// VALIDATES: AC-3, AC-15 -- DNAT static mappings carry the IANA protocol number
// (6 for TCP, 17 for UDP), the exact /32 external address and port, the local
// target address and port, NAT_IS_OUT2IN_ONLY, and ExternalSwIfIndex == ^0,
// while non-TCP/UDP protocols (sctp, icmp, gre, unknown) and missing protocol
// matches are refused.
// PREVENTS: programming 0.0.0.0 as external address or accepting non-TCP/UDP
// or missing protocols in a VPP port mapping.
func TestBuildDNATMappingProtocol(t *testing.T) {
	extAddr := netip.MustParseAddr("203.0.113.10")
	localAddr := netip.MustParseAddr("10.0.0.1")

	makeTables := func(matches []firewall.Match) []firewall.Table {
		return []firewall.Table{{
			Name:   "ze_nat",
			Family: firewall.FamilyIP,
			Chains: []firewall.Chain{
				{
					Name:   "post",
					IsBase: true,
					Type:   firewall.ChainNAT,
					Hook:   firewall.HookPostrouting,
					Policy: firewall.PolicyAccept,
					Terms: []firewall.Term{{
						Name:    "out",
						Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
						Actions: []firewall.Action{firewall.Masquerade{}},
					}},
				},
				{
					Name:   "pre",
					IsBase: true,
					Type:   firewall.ChainNAT,
					Hook:   firewall.HookPrerouting,
					Policy: firewall.PolicyAccept,
					Terms: []firewall.Term{{
						Name:    "svc",
						Matches: matches,
						Actions: []firewall.Action{firewall.DNAT{Address: localAddr, Port: 8443}},
					}},
				},
			},
		}}
	}

	for _, tt := range []struct {
		proto string
		want  uint8
	}{
		{"tcp", 6},
		{"udp", 17},
	} {
		tables := makeTables([]firewall.Match{
			firewall.MatchInputInterface{Name: "wan0"},
			firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.PrefixFrom(extAddr, 32)}},
			firewall.MatchProtocol{Protocol: tt.proto},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}},
		})
		plan, err := planNAT(tables)
		if err != nil {
			t.Fatalf("protocol %q: planNAT: %v", tt.proto, err)
		}
		if len(plan.Instances) != 1 || len(plan.Instances[0].DNATs) != 1 {
			t.Fatalf("protocol %q: got instances=%+v, want 1 DNAT", tt.proto, plan.Instances)
		}
		m := plannedDNATToMapping(plan.Instances[0].DNATs[0], plan.Instances[0].VrfID)
		if m.Protocol != tt.want {
			t.Errorf("protocol %q: mapping.Protocol = %d, want %d", tt.proto, m.Protocol, tt.want)
		}
		if m.ExternalAddr != addrToIP4(extAddr) || m.ExternalPort != 443 {
			t.Errorf("protocol %q: external = %v:%d, want %s:443", tt.proto, m.ExternalAddr, m.ExternalPort, extAddr)
		}
		if m.LocalAddr != addrToIP4(localAddr) || m.LocalPort != 8443 {
			t.Errorf("protocol %q: local = %v:%d, want %s:8443", tt.proto, m.LocalAddr, m.LocalPort, localAddr)
		}
		if m.Flags != nat_types.NAT_IS_OUT2IN_ONLY || m.ExternalSwIfIndex != noSwIfIndex {
			t.Errorf("protocol %q: flags=%v swIf=%d, want NAT_IS_OUT2IN_ONLY and ^0", tt.proto, m.Flags, m.ExternalSwIfIndex)
		}
	}

	for _, refused := range []string{"sctp", "icmp", "gre", "bogus"} {
		t.Run("refused/"+refused, func(t *testing.T) {
			tables := makeTables([]firewall.Match{
				firewall.MatchInputInterface{Name: "wan0"},
				firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.PrefixFrom(extAddr, 32)}},
				firewall.MatchProtocol{Protocol: refused},
				firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}},
			})
			if _, err := planNAT(tables); err == nil {
				t.Errorf("protocol %q: planNAT accepted non-TCP/UDP DNAT protocol, want refusal", refused)
			}
		})
	}

	t.Run("refused/missing-protocol", func(t *testing.T) {
		tables := makeTables([]firewall.Match{
			firewall.MatchInputInterface{Name: "wan0"},
			firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.PrefixFrom(extAddr, 32)}},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}},
		})
		if _, err := planNAT(tables); err == nil {
			t.Error("missing MatchProtocol: planNAT accepted DNAT without protocol, want refusal")
		}
	})
}
