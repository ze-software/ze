// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Shared NAT44-ED planner, tree check, and role provider tests
// Related: nat_plan.go -- planNAT implementation
// Related: tree_check.go -- verifyVPPNATTree implementation
// Related: interface_roles.go -- interfaceRoleUsages implementation

package firewallvpp

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	_ "github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
)

func vppIPTable(name string, chains ...firewall.Chain) firewall.Table {
	return firewall.Table{Name: name, Family: firewall.FamilyIP, Chains: chains}
}

func vppNATChain(name string, hook firewall.ChainHook, priority int32, terms ...firewall.Term) firewall.Chain {
	return firewall.Chain{
		Name:     name,
		IsBase:   true,
		Type:     firewall.ChainNAT,
		Hook:     hook,
		Priority: priority,
		Policy:   firewall.PolicyAccept,
		Terms:    terms,
	}
}

func vppMasqTerm(name string) firewall.Term {
	return firewall.Term{
		Name:    name,
		Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
		Actions: []firewall.Action{firewall.Masquerade{}},
	}
}

func vppSNATTerm(name, oif, start, end string) firewall.Term {
	snat := firewall.SNAT{Address: netip.MustParseAddr(start)}
	if end != "" {
		snat.AddressEnd = netip.MustParseAddr(end)
	}
	return firewall.Term{
		Name:    name,
		Matches: []firewall.Match{firewall.MatchOutputInterface{Name: oif}},
		Actions: []firewall.Action{snat},
	}
}

func vppDNATTerm(name, iif, extCIDR, proto string, extPort uint16, localAddr string, localPort uint16) firewall.Term {
	return firewall.Term{
		Name: name,
		Matches: []firewall.Match{
			firewall.MatchInputInterface{Name: iif},
			firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix(extCIDR)}},
			firewall.MatchProtocol{Protocol: proto},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: extPort, Hi: extPort}}},
		},
		Actions: []firewall.Action{firewall.DNAT{
			Address: netip.MustParseAddr(localAddr),
			Port:    localPort,
		}},
	}
}

func assertNoBareKernelFix(t *testing.T, msg string) {
	t.Helper()
	const bare = "firewall backend kernel"
	idx := 0
	for {
		pos := strings.Index(msg[idx:], bare)
		if pos < 0 {
			return
		}
		abs := idx + pos
		rest := msg[abs:]
		if !strings.HasPrefix(rest, "firewall backend kernel and set interface backend kernel") {
			t.Errorf("message names %q without interface backend kernel:\n%s", bare, msg)
			return
		}
		idx = abs + len(bare)
	}
}

// VALIDATES: spec-vpp-nat44-pool-ownership AC-1, AC-2, AC-3 -- planNAT accepts
// masquerade, single-address and multi-address snat (including a range ending
// at .255), and multiple TCP/UDP dnat terms (including port 65535) on the same
// outside interface, across one or two tables, and returns inactive with no
// NAT chains.
// PREVENTS: valid VPP NAT configurations being refused or losing their planned
// outside interface, pool bounds, or static mapping endpoints.
func TestNATPlanAccepted(t *testing.T) {
	t.Run("no NAT chains is inactive", func(t *testing.T) {
		plan, err := planNAT(simpleTable(baseChain(acceptTerm("allow"))))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if plan.Active || len(plan.Instances) != 0 {
			t.Fatalf("got %+v, want empty inactive plan", plan)
		}
	})

	t.Run("masquerade with TCP and UDP dnat", func(t *testing.T) {
		tables := []firewall.Table{vppIPTable("ze_wan",
			vppNATChain("srcnat", firewall.HookPostrouting, 100, vppMasqTerm("out")),
			vppNATChain("dstnat", firewall.HookPrerouting, -100,
				vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443),
				vppDNATTerm("dns", "wan0", "203.0.113.10/32", "udp", 53, "10.0.0.6", 53),
				vppDNATTerm("high", "wan0", "203.0.113.10/32", "tcp", 65535, "10.0.0.7", 65535),
			),
		)}
		plan, err := planNAT(tables)
		if err != nil {
			t.Fatalf("planNAT: %v", err)
		}
		if !plan.Active || len(plan.Instances) != 1 {
			t.Fatalf("unexpected source plan: %+v", plan)
		}
		inst := plan.Instances[0]
		if inst.VrfID != 0 || inst.SourceKind != natSourceMasquerade || inst.OutsideInterface != "wan0" {
			t.Fatalf("unexpected default instance plan: %+v", inst)
		}
		if inst.OutsideTermLocation != `table "wan" chain "srcnat" term "out"` {
			t.Errorf("OutsideTermLocation = %q", inst.OutsideTermLocation)
		}
		if len(inst.DNATs) != 3 {
			t.Fatalf("len(DNATs) = %d, want 3", len(inst.DNATs))
		}
		got := inst.DNATs[0]
		if got.Tag != "ze/ze_wan/dstnat/web" ||
			got.ExtAddr != netip.MustParseAddr("203.0.113.10") ||
			got.Protocol != protocolTCP ||
			got.ExtPort != 443 ||
			got.LocalAddr != netip.MustParseAddr("10.0.0.5") ||
			got.LocalPort != 8443 {
			t.Errorf("DNATs[0] = %+v", got)
		}
		if inst.DNATs[1].Protocol != protocolUDP || inst.DNATs[1].ExtPort != 53 {
			t.Errorf("DNATs[1] = %+v", inst.DNATs[1])
		}
		if inst.DNATs[2].ExtPort != 65535 || inst.DNATs[2].LocalPort != 65535 {
			t.Errorf("DNATs[2] = %+v", inst.DNATs[2])
		}
		if err := Verify(tables); err != nil {
			t.Fatalf("Verify refused accepted NAT config: %v", err)
		}
	})

	t.Run("snat single address and range ending at .255 across tables", func(t *testing.T) {
		for _, tc := range []struct {
			name, start, end string
		}{
			{"single", "203.0.113.10", ""},
			{"range", "203.0.113.10", "203.0.113.20"},
			{"ends at 255", "203.0.113.250", "203.0.113.255"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tables := []firewall.Table{
					vppIPTable("ze_src", vppNATChain("srcnat", firewall.HookPostrouting, 100, vppSNATTerm("out", "wan0", tc.start, tc.end))),
					vppIPTable("ze_dst", vppNATChain("dstnat", firewall.HookPrerouting, -100, vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 80, "10.0.0.5", 8080))),
				}
				plan, err := planNAT(tables)
				if err != nil {
					t.Fatalf("planNAT: %v", err)
				}
				wantEnd := tc.end
				if wantEnd == "" {
					wantEnd = tc.start
				}
				if !plan.Active || len(plan.Instances) != 1 {
					t.Fatalf("unexpected snat plan: %+v", plan)
				}
				inst := plan.Instances[0]
				if inst.SourceKind != natSourceSNAT ||
					inst.SNATStart != netip.MustParseAddr(tc.start) ||
					inst.SNATEnd != netip.MustParseAddr(wantEnd) {
					t.Fatalf("unexpected snat instance plan: %+v", inst)
				}
				if len(inst.DNATs) != 1 {
					t.Fatalf("len(DNATs) = %d, want 1", len(inst.DNATs))
				}
			})
		}
	})
}

// VALIDATES: spec-vpp-nat44-pool-ownership AC-14, AC-15 and every verifier row
// of "Refused at commit" -- every unsupported NAT form is refused with an
// *opererr.Error naming its location, reason, and fix, never naming
// `firewall backend kernel` alone, warning that deleting dnat source-address
// opens the server to everyone, and giving interface-group the fix "Name one
// interface".
// PREVENTS: silent acceptance of NAT forms VPP cannot program faithfully, or
// misleading single-backend fixes.
func TestNATPlanRefused(t *testing.T) {
	baseSrc := vppNATChain("srcnat", firewall.HookPostrouting, 100, vppMasqTerm("out"))

	cases := []struct {
		name  string
		build func() []firewall.Table
		wants []string
	}{
		{
			name: "snat without output-interface",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, firewall.Term{
					Name:    "out",
					Actions: []firewall.Action{firewall.SNAT{Address: netip.MustParseAddr("203.0.113.10")}},
				}))}
			},
			wants: []string{`table "nat" chain "srcnat" term "out"`, "output-interface", "Name one interface", kernelFix},
		},
		{
			name: "masquerade without output-interface",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, firewall.Term{
					Name:    "out",
					Actions: []firewall.Action{firewall.Masquerade{}},
				}))}
			},
			wants: []string{`table "nat" chain "srcnat" term "out"`, "output-interface", "Name one interface", kernelFix},
		},
		{
			name: "masquerade wildcard output-interface",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, firewall.Term{
					Name:    "out",
					Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan", Wildcard: true}},
					Actions: []firewall.Action{firewall.Masquerade{}},
				}))}
			},
			wants: []string{`table "nat" chain "srcnat" term "out"`, "wildcard", "Name one interface", kernelFix},
		},
		{
			name: "snat interface-group output-interface",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, firewall.Term{
					Name:    "out",
					Matches: []firewall.Match{firewall.MatchInSet{SetName: "wans", MatchField: firewall.SetFieldOutputIface}},
					Actions: []firewall.Action{firewall.SNAT{Address: netip.MustParseAddr("203.0.113.10")}},
				}))}
			},
			wants: []string{`table "nat" chain "srcnat" term "out"`, "@wans", "Name one interface", kernelFix},
		},
		{
			name: "snat and masquerade in same term",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, firewall.Term{
					Name:    "both",
					Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
					Actions: []firewall.Action{firewall.Masquerade{}, firewall.SNAT{Address: netip.MustParseAddr("203.0.113.10")}},
				}))}
			},
			wants: []string{`table "nat" chain "srcnat" term "both"`, "snat", "masquerade", kernelFix},
		},
		{
			name: "two source NAT terms across tables",
			build: func() []firewall.Table {
				return []firewall.Table{
					vppIPTable("ze_a", vppNATChain("srcnat", firewall.HookPostrouting, 100, vppMasqTerm("out1"))),
					vppIPTable("ze_b", vppNATChain("srcnat", firewall.HookPostrouting, 100, vppSNATTerm("out2", "wan1", "203.0.113.20", ""))),
				}
			},
			wants: []string{`term "out1"`, `term "out2"`, "one address pool", kernelFix},
		},
		{
			name: "dnat without source NAT",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("dstnat", firewall.HookPrerouting, -100,
					vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443),
				))}
			},
			wants: []string{`table "nat" chain "dstnat" term "web"`, "source NAT", kernelFix},
		},
		{
			name: "dnat on different interface than source NAT",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100,
					vppDNATTerm("web", "wan1", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443),
				))}
			},
			wants: []string{`table "nat" chain "dstnat" term "web"`, `"wan1"`, `"wan0"`, kernelFix},
		},
		{
			name: "dnat without input-interface",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, firewall.Term{
					Name: "web",
					Matches: []firewall.Match{
						firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}},
						firewall.MatchProtocol{Protocol: "tcp"},
						firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}},
					},
					Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.5"), Port: 8443}},
				}))}
			},
			wants: []string{`term "web"`, "input-interface", kernelFix},
		},
		{
			name: "dnat without destination-address",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, firewall.Term{
					Name: "web",
					Matches: []firewall.Match{
						firewall.MatchInputInterface{Name: "wan0"},
						firewall.MatchProtocol{Protocol: "tcp"},
						firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}},
					},
					Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.5"), Port: 8443}},
				}))}
			},
			wants: []string{`term "web"`, "destination-address", kernelFix},
		},
		{
			name: "dnat destination-address /31 boundary",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100,
					vppDNATTerm("web", "wan0", "203.0.113.10/31", "tcp", 443, "10.0.0.5", 8443),
				))}
			},
			wants: []string{`term "web"`, "destination-address", "/32", kernelFix},
		},
		{
			name: "dnat with source-address opens server to everyone",
			build: func() []firewall.Table {
				term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
				term.Matches = append(term.Matches, firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}})
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))}
			},
			wants: []string{`term "web"`, "source-address", "opens the server to everyone", kernelFix},
		},
		{
			name: "dnat with source-port takes more connections",
			build: func() []firewall.Table {
				term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
				term.Matches = append(term.Matches, firewall.MatchSourcePort{Ranges: []firewall.PortRange{{Lo: 1024, Hi: 65535}}})
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))}
			},
			wants: []string{`term "web"`, "source-port", "the term then takes more connections", kernelFix},
		},
		{
			name: "dnat with wildcard input-interface",
			build: func() []firewall.Table {
				term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
				term.Matches[0] = firewall.MatchInputInterface{Name: "wan", Wildcard: true}
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))}
			},
			wants: []string{`term "web"`, "wildcard", "Name one interface", kernelFix},
		},
		{
			name: "dnat with interface-group input-interface",
			build: func() []firewall.Table {
				term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
				term.Matches[0] = firewall.MatchInSet{SetName: "wans", MatchField: firewall.SetFieldInputIface}
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))}
			},
			wants: []string{`term "web"`, "@wans", "Name one interface", kernelFix},
		},
		{
			name: "duplicate dnat across two terms",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100,
					vppDNATTerm("web1", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443),
					vppDNATTerm("web2", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.6", 8443),
				))}
			},
			wants: []string{`term "web1"`, `term "web2"`, "duplicate dnat"},
		},
		{
			name: "duplicate dnat inside one term",
			build: func() []firewall.Table {
				term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
				term.Actions = append(term.Actions, firewall.DNAT{Address: netip.MustParseAddr("10.0.0.6"), Port: 8443})
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))}
			},
			wants: []string{`term "web"`, "duplicate dnat"},
		},
		{
			name: "dnat destination-port range",
			build: func() []firewall.Table {
				term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
				term.Matches[3] = firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 8000, Hi: 8080}}}
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))}
			},
			wants: []string{`term "web"`, "8000-8080", "one term for each port", kernelFix},
		},
		{
			name: "dnat destination-port 0 boundary",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100,
					vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 0, "10.0.0.5", 8443),
				))}
			},
			wants: []string{`term "web"`, "1-65535", "got 0", kernelFix},
		},
		{
			name: "dnat target port 0 boundary",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100,
					vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 0),
				))}
			},
			wants: []string{`term "web"`, "target port", "1-65535", kernelFix},
		},
		{
			name: "dnat non-TCP/UDP protocol",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100,
					vppDNATTerm("web", "wan0", "203.0.113.10/32", "sctp", 443, "10.0.0.5", 8443),
				))}
			},
			wants: []string{`term "web"`, "sctp", "tcp or udp", kernelFix},
		},
		{
			name: "dnat target address range",
			build: func() []firewall.Table {
				term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
				term.Actions = []firewall.Action{firewall.DNAT{
					Address:    netip.MustParseAddr("10.0.0.5"),
					AddressEnd: netip.MustParseAddr("10.0.0.6"),
					Port:       8443,
				}}
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))}
			},
			wants: []string{`term "web"`, "target address range", kernelFix},
		},
		{
			name: "dnat target port range",
			build: func() []firewall.Table {
				term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
				term.Actions = []firewall.Action{firewall.DNAT{
					Address: netip.MustParseAddr("10.0.0.5"),
					Port:    8000,
					PortEnd: 8080,
				}}
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))}
			},
			wants: []string{`term "web"`, "target port range", kernelFix},
		},
		{
			name: "snat with port",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, firewall.Term{
					Name:    "out",
					Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
					Actions: []firewall.Action{firewall.SNAT{Address: netip.MustParseAddr("203.0.113.10"), Port: 10000}},
				}))}
			},
			wants: []string{`term "out"`, "snat port mapping", kernelFix},
		},
		{
			name: "snat inverted range boundary",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100,
					vppSNATTerm("out", "wan0", "203.0.113.20", "203.0.113.10"),
				))}
			},
			wants: []string{`term "out"`, "below start address"},
		},
		{
			name: "masquerade with port range",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, firewall.Term{
					Name:    "out",
					Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
					Actions: []firewall.Action{firewall.Masquerade{Port: 1024, PortEnd: 65535}},
				}))}
			},
			wants: []string{`term "out"`, "port mapping", kernelFix},
		},
		{
			name: "masquerade with flags",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, firewall.Term{
					Name:    "out",
					Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
					Actions: []firewall.Action{firewall.Masquerade{Flags: firewall.MasqFlagRandom}},
				}))}
			},
			wants: []string{`term "out"`, "flags", kernelFix},
		},
		{
			name: "masquerade in family inet",
			build: func() []firewall.Table {
				return []firewall.Table{{
					Name:   "ze_nat",
					Family: firewall.FamilyInet,
					Chains: []firewall.Chain{vppNATChain("srcnat", firewall.HookPostrouting, 100, vppMasqTerm("out"))},
				}}
			},
			wants: []string{`term "out"`, "family inet", "family ip", kernelFix},
		},
		{
			name: "snat IPv6 target",
			build: func() []firewall.Table {
				return []firewall.Table{{
					Name:   "ze_nat",
					Family: firewall.FamilyIP6,
					Chains: []firewall.Chain{vppNATChain("srcnat", firewall.HookPostrouting, 100, vppSNATTerm("out", "wan0", "2001:db8::1", ""))},
				}}
			},
			wants: []string{`term "out"`, "IPv6", "family ip", kernelFix},
		},
		{
			name: "snat outside postrouting",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookInput, 100, vppSNATTerm("out", "wan0", "203.0.113.10", "")))}
			},
			wants: []string{`term "out"`, "hook input", "postrouting", kernelFix},
		},
		{
			name: "dnat outside prerouting",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookOutput, -100,
					vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443),
				))}
			},
			wants: []string{`term "web"`, "hook output", "prerouting", kernelFix},
		},
		{
			name: "policy drop on NAT chain",
			build: func() []firewall.Table {
				ch := vppNATChain("srcnat", firewall.HookPostrouting, 100, vppMasqTerm("out"))
				ch.Policy = firewall.PolicyDrop
				return []firewall.Table{vppIPTable("ze_nat", ch)}
			},
			wants: []string{`table "nat" chain "srcnat"`, "policy drop", "filter chain", kernelFix},
		},
		{
			name: "drop in NAT term",
			build: func() []firewall.Table {
				term := vppMasqTerm("out")
				term.Actions = append(term.Actions, firewall.Drop{})
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, term))}
			},
			wants: []string{`term "out"`, "drop action", "filter chain", kernelFix},
		},
		{
			name: "flow-offload in NAT term",
			build: func() []firewall.Table {
				term := vppMasqTerm("out")
				term.Actions = append(term.Actions, firewall.FlowOffload{FlowtableName: "ft"})
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, term))}
			},
			wants: []string{`term "out"`, "flow-offload", "filter chain", kernelFix},
		},
		{
			name: "redirect in NAT term",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("dstnat", firewall.HookPrerouting, -100, firewall.Term{
					Name:    "redir",
					Actions: []firewall.Action{firewall.Redirect{Port: 8080}},
				}))}
			},
			wants: []string{`term "redir"`, "redirect", kernelFix},
		},
		{
			name: "exclude (Return) in NAT term",
			build: func() []firewall.Table {
				return []firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, firewall.Term{
					Name:    "skip",
					Actions: []firewall.Action{firewall.Return{}},
				}))}
			},
			wants: []string{`term "skip"`, "exclude", kernelFix},
		},
		{
			name: "destination-local with dnat",
			build: func() []firewall.Table {
				term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
				term.Matches = append(term.Matches, firewall.MatchDestinationLocal{})
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))}
			},
			wants: []string{`term "web"`, "destination-local", kernelFix},
		},
		{
			name: "NAT tag exceeds 63 bytes",
			build: func() []firewall.Table {
				longTerm := strings.Repeat("a", 64-len(natTag("ze_nat", "dstnat", "")))
				return []firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100,
					vppDNATTerm(longTerm, "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443),
				))}
			},
			wants: []string{"exceeds", "63-byte limit"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := planNAT(tc.build())
			if err == nil {
				t.Fatalf("%s: expected refusal, got nil", tc.name)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("%s: expected *opererr.Error in chain, got %T: %v", tc.name, err, err)
			}
			msg := err.Error()
			for _, want := range tc.wants {
				if !strings.Contains(msg, want) {
					t.Errorf("%s: missing %q in:\n%s", tc.name, want, msg)
				}
			}
			assertNoBareKernelFix(t, msg)
		})
	}
}

// VALIDATES: spec-vpp-nat44-pool-ownership AC-15 -- every concrete firewall.Match
// type declared in internal/component/firewall/model.go (plus an unknown match
// type) is refused on snat, masquerade, and dnat whenever it is not one of the
// exact fields that form accepts. Fails immediately if model.go gains a new
// Match type not listed here.
// PREVENTS: a new or unlisted Match type silently passing VPP NAT validation
// and widening translation beyond what the operator wrote.
func TestNATPlanRefusesEveryOtherMatch(t *testing.T) {
	allMatches := map[string]firewall.Match{
		"MatchSourceAddress":              firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}},
		"MatchDestinationAddress":         firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}},
		"MatchDestinationLocal":           firewall.MatchDestinationLocal{},
		"MatchFIBType":                    firewall.MatchFIBType{Side: firewall.FIBSideDst, Types: firewall.FIBTypeLocal},
		"MatchSocketTransparent":          firewall.MatchSocketTransparent{},
		"MatchSourcePort":                 firewall.MatchSourcePort{Ranges: []firewall.PortRange{{Lo: 1024, Hi: 65535}}},
		"MatchDestinationPort":            firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}},
		"MatchProtocol":                   firewall.MatchProtocol{Protocol: "tcp"},
		"MatchInputInterface":             firewall.MatchInputInterface{Name: "lan0"},
		"MatchOutputInterface":            firewall.MatchOutputInterface{Name: "wan1"},
		"MatchInputNetworkInstance":       firewall.MatchInputNetworkInstance{Name: "red"},
		"MatchOutputNetworkInstance":      firewall.MatchOutputNetworkInstance{Name: "red"},
		"MatchConnState":                  firewall.MatchConnState{States: firewall.ConnStateEstablished},
		"MatchConnMark":                   firewall.MatchConnMark{Value: 1, Mask: 1},
		"MatchMark":                       firewall.MatchMark{Value: 1, Mask: 1},
		"MatchDSCP":                       firewall.MatchDSCP{Value: 46},
		"MatchInSet":                      firewall.MatchInSet{SetName: "grp", MatchField: firewall.SetFieldSourceAddr},
		"MatchICMPType":                   firewall.MatchICMPType{Type: 8},
		"MatchICMPv6Type":                 firewall.MatchICMPv6Type{Type: 128},
		"MatchTCPFlags":                   firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN, Mask: firewall.TCPFlagSYN},
		"MatchUnicast":                    firewall.MatchUnicast{},
		"MatchIPsecTransform":             firewall.MatchIPsecTransform{},
		"MatchInputInterfaceKind":         firewall.MatchInputInterfaceKind{Kind: "vrf"},
		"MatchHopLimit":                   firewall.MatchHopLimit{Value: 64},
		"MatchIPv4TTLBelow":               firewall.MatchIPv4TTLBelow{Floor: 255},
		"MatchIPv6HopLimitBelow":          firewall.MatchIPv6HopLimitBelow{Floor: 255},
		"MatchICMPErrorQuotedTCPPort":     firewall.MatchICMPErrorQuotedTCPPort{Port: 179, Side: firewall.QuotedPortDestination},
		"MatchICMPErrorQuotedDestination": firewall.MatchICMPErrorQuotedDestination{Addr: netip.MustParseAddr("192.0.2.1")},
		"MatchARPOperation":               firewall.MatchARPOperation{Operation: firewall.ARPOperationRequest},
		"MatchARPSenderAddress":           firewall.MatchARPSenderAddress{Addr: netip.MustParseAddr("192.0.2.1")},
		"MatchNDTargetAddress":            firewall.MatchNDTargetAddress{Addr: netip.MustParseAddr("2001:db8::1")},
	}

	modelTypes := parseModelMatchTypes(t)
	for name := range modelTypes {
		if _, listed := allMatches[name]; !listed {
			t.Errorf("internal/component/firewall/model.go defines Match type %s that TestNATPlanRefusesEveryOtherMatch does not list", name)
		}
	}
	for name := range allMatches {
		if !modelTypes[name] {
			t.Errorf("TestNATPlanRefusesEveryOtherMatch lists %s which is no longer a Match type in model.go", name)
		}
	}

	// Also verify an unknown concrete Match type that planNAT has no case for.
	allMatches["unknownMatch"] = unknownMatch{}

	baseSrc := vppNATChain("srcnat", firewall.HookPostrouting, 100, vppMasqTerm("out"))
	dnatAllowed := map[string]bool{
		"MatchInputInterface":     true,
		"MatchDestinationAddress": true,
		"MatchProtocol":           true,
		"MatchDestinationPort":    true,
	}

	for name, match := range allMatches {
		t.Run("snat/"+name, func(t *testing.T) {
			term := vppSNATTerm("out", "wan0", "203.0.113.10", "")
			term.Matches = append(term.Matches, match)
			_, err := planNAT([]firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, term))})
			if err == nil {
				t.Fatalf("snat accepted extra match %s", name)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("expected *opererr.Error, got %T: %v", err, err)
			}
			if strings.Contains(err.Error(), "firewall.Match") {
				t.Errorf("refusal leaked Go type name: %v", err)
			}
			assertNoBareKernelFix(t, err.Error())
		})

		t.Run("masquerade/"+name, func(t *testing.T) {
			term := vppMasqTerm("out")
			term.Matches = append(term.Matches, match)
			_, err := planNAT([]firewall.Table{vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, term))})
			if err == nil {
				t.Fatalf("masquerade accepted extra match %s", name)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("expected *opererr.Error, got %T: %v", err, err)
			}
			if strings.Contains(err.Error(), "firewall.Match") {
				t.Errorf("refusal leaked Go type name: %v", err)
			}
			assertNoBareKernelFix(t, err.Error())
		})

		t.Run("dnat/"+name, func(t *testing.T) {
			term := vppDNATTerm("web", "wan0", "203.0.113.10/32", "tcp", 443, "10.0.0.5", 8443)
			term.Matches = append(term.Matches, match)
			_, err := planNAT([]firewall.Table{vppIPTable("ze_nat", baseSrc, vppNATChain("dstnat", firewall.HookPrerouting, -100, term))})
			if err == nil {
				t.Fatalf("dnat accepted duplicate/extra match %s", name)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("expected *opererr.Error, got %T: %v", err, err)
			}
			if !dnatAllowed[name] && strings.Contains(err.Error(), "firewall.Match") {
				t.Errorf("refusal leaked Go type name: %v", err)
			}
			assertNoBareKernelFix(t, err.Error())
		})
	}
}

func parseModelMatchTypes(t *testing.T) map[string]bool {
	t.Helper()
	modelPath := filepath.Join("..", "..", "..", "component", "firewall", "model.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, modelPath, nil, 0)
	if err != nil {
		t.Fatalf("parse model.go: %v", err)
	}
	out := make(map[string]bool)
	for _, decl := range file.Decls {
		fn, isFunc := decl.(*ast.FuncDecl)
		if !isFunc || fn.Name.Name != "matchMarker" || fn.Recv == nil || len(fn.Recv.List) != 1 {
			continue
		}
		if ident, ok := fn.Recv.List[0].Type.(*ast.Ident); ok {
			out[ident.Name] = true
		}
	}
	if len(out) == 0 {
		t.Fatal("found zero matchMarker() implementations in model.go")
	}
	return out
}

// VALIDATES: spec-vpp-nat44-pool-ownership AC-16 and R-3 -- beside active NAT,
// arriving filter chains matching destination-address or destination-port are
// accepted only at hook prerouting with priority < -100 (-101 passes, -100 is
// refused), leaving filter chains matching source-address or source-port are
// accepted only at hook postrouting with priority > 100 (101 passes, 100 is
// refused), non-translated matches pass, and reserved producer tables (such as
// FlowSpec) name the plugin and command that control them.
// PREVENTS: filter chains silently seeing post-NAT or pre-NAT addresses that
// disagree with Linux nftables hook ordering.
func TestNATPlanFilterChains(t *testing.T) {
	natTbl := vppIPTable("ze_nat", vppNATChain("srcnat", firewall.HookPostrouting, 100, vppMasqTerm("out")))
	makeFilter := func(name string, hook firewall.ChainHook, prio int32, matches ...firewall.Match) firewall.Table {
		return vppIPTable("ze_flt", firewall.Chain{
			Name:     name,
			IsBase:   true,
			Type:     firewall.ChainFilter,
			Hook:     hook,
			Priority: prio,
			Policy:   firewall.PolicyAccept,
			Terms: []firewall.Term{{
				Name:    "t1",
				Matches: matches,
				Actions: []firewall.Action{firewall.Accept{}},
			}},
		})
	}

	dstAddr := firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("10.0.0.5/32")}}
	dstPort := firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}}
	srcAddr := firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}}
	srcPort := firewall.MatchSourcePort{Ranges: []firewall.PortRange{{Lo: 1024, Hi: 65535}}}
	tcp := firewall.MatchProtocol{Protocol: "tcp"}

	accepted := []struct {
		name string
		flt  firewall.Table
	}{
		{"arriving prerouting -101 with dst addr+port", makeFilter("pre", firewall.HookPrerouting, -101, dstAddr, tcp, dstPort)},
		{"arriving input 0 without dst match", makeFilter("in", firewall.HookInput, 0, srcAddr, tcp)},
		{"leaving postrouting 101 with src addr+port", makeFilter("post", firewall.HookPostrouting, 101, srcAddr, tcp, srcPort)},
		{"leaving output 0 without src match", makeFilter("out", firewall.HookOutput, 0, dstAddr, tcp)},
	}
	for _, tc := range accepted {
		t.Run("accept/"+tc.name, func(t *testing.T) {
			if _, err := planNAT([]firewall.Table{natTbl, tc.flt}); err != nil {
				t.Fatalf("expected acceptance, got %v", err)
			}
		})
	}

	refused := []struct {
		name  string
		flt   firewall.Table
		wants []string
	}{
		{
			name:  "arriving prerouting -100 boundary with dst addr",
			flt:   makeFilter("pre", firewall.HookPrerouting, -100, dstAddr),
			wants: []string{"destination-address", "hook prerouting", "-100", kernelFix},
		},
		{
			name:  "arriving input 0 with dst port",
			flt:   makeFilter("in", firewall.HookInput, 0, tcp, dstPort),
			wants: []string{"destination-port", "hook prerouting", "-100", kernelFix},
		},
		{
			name:  "arriving forward 0 with dst addr",
			flt:   makeFilter("fwd", firewall.HookForward, 0, dstAddr),
			wants: []string{"destination-address", "hook prerouting", "-100", kernelFix},
		},
		{
			name:  "leaving postrouting 100 boundary with src addr",
			flt:   makeFilter("post", firewall.HookPostrouting, 100, srcAddr),
			wants: []string{"source-address", "hook postrouting", "100", kernelFix},
		},
		{
			name:  "leaving output 0 with src port",
			flt:   makeFilter("out", firewall.HookOutput, 0, tcp, srcPort),
			wants: []string{"source-port", "hook postrouting", "100", kernelFix},
		},
	}
	for _, tc := range refused {
		t.Run("refuse/"+tc.name, func(t *testing.T) {
			_, err := planNAT([]firewall.Table{natTbl, tc.flt})
			if err == nil {
				t.Fatalf("expected refusal for %s", tc.name)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("expected *opererr.Error, got %T: %v", err, err)
			}
			for _, want := range tc.wants {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("missing %q in:\n%s", want, err.Error())
				}
			}
			assertNoBareKernelFix(t, err.Error())
		})
	}

	t.Run("reserved producer table names controlling plugin", func(t *testing.T) {
		const reserved = "ze_test_vpp_nat_flowspec"
		firewall.MustReserveTableNames("test-vpp-nat-fs", firewall.TableControl{
			Plugin:  "flowspec plugin",
			Decides: "received BGP FlowSpec routes",
			Command: "show bgp rib flowspec",
		}, reserved)
		fsTbl := firewall.Table{
			Name:   reserved,
			Family: firewall.FamilyIP,
			Chains: []firewall.Chain{{
				Name:     "forward",
				IsBase:   true,
				Type:     firewall.ChainFilter,
				Hook:     firewall.HookForward,
				Priority: 0,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name:    "fs-drop",
					Matches: []firewall.Match{dstAddr},
					Actions: []firewall.Action{firewall.Drop{}},
				}},
			}},
		}
		_, err := planNAT([]firewall.Table{natTbl, fsTbl})
		if err == nil {
			t.Fatal("expected refusal for FlowSpec table beside NAT")
		}
		for _, want := range []string{reserved, "flowspec plugin", "received BGP FlowSpec routes", "show bgp rib flowspec", `table "nat" chain "srcnat" term "out"`} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("missing %q in:\n%s", want, err.Error())
			}
		}
	})
}

// VALIDATES: spec-vpp-nat44-pool-ownership masquerade multi-address whole-tree
// check -- zero or one configured IPv4 address on the masquerade interface
// passes, two or more configured IPv4 addresses on ethernet, tunnel, bond,
// dummy, or VLAN sub-interface are refused naming the interface and snat fix,
// while snat and kernel backend remain accepted with multiple addresses.
// PREVENTS: VPP silently taking only the first IPv4 address where Linux chooses
// by next hop.
func TestNATTreeCheckMasqueradeAddresses(t *testing.T) {
	accepted := []struct {
		name string
		cfg  string
	}{
		{
			name: "zero IPv4 addresses on masquerade interface",
			cfg: `
interface {
	backend vpp;
	ethernet wan0 {
	}
}
firewall {
	backend vpp;
	table nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface wan0; } then { masquerade; } }
		}
	}
}
`,
		},
		{
			name: "one IPv4 address on masquerade interface plus VLAN unit address",
			cfg: `
interface {
	backend vpp;
	ethernet wan0 {
		unit 0 { ipv4 { address [ 203.0.113.10/24 ]; } }
		unit u100 { vlan-id 100; ipv4 { address [ 198.51.100.1/24 ]; } }
	}
}
firewall {
	backend vpp;
	table nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface wan0; } then { masquerade; } }
		}
	}
}
`,
		},
		{
			name: "one IPv4 address on VLAN masquerade interface",
			cfg: `
interface {
	backend vpp;
	ethernet eth0 {
		unit 0 { ipv4 { address [ 203.0.113.10/24 203.0.113.11/24 ]; } }
		unit u100 { vlan-id 100; ipv4 { address [ 198.51.100.1/24 ]; } }
	}
}
firewall {
	backend vpp;
	table nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface eth0.100; } then { masquerade; } }
		}
	}
}
`,
		},
		{
			name: "two IPv4 addresses with snat is accepted",
			cfg: `
interface {
	backend vpp;
	ethernet wan0 {
		unit 0 { ipv4 { address [ 203.0.113.10/24 203.0.113.11/24 ]; } }
	}
}
firewall {
	backend vpp;
	table nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface wan0; } then { snat { to 203.0.113.10; } } }
		}
	}
}
`,
		},
		{
			name: "two IPv4 addresses under kernel backend is accepted",
			cfg: `
interface {
	backend kernel;
	ethernet wan0 {
		unit 0 { ipv4 { address [ 203.0.113.10/24 203.0.113.11/24 ]; } }
	}
}
firewall {
	backend kernel;
	table nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface wan0; } then { masquerade; } }
		}
	}
}
`,
		},
	}

	for _, tc := range accepted {
		t.Run("accept/"+tc.name, func(t *testing.T) {
			tree := parseFirewallRoleTree(t, tc.cfg)
			if err := verifyVPPNATTree(tree); err != nil {
				t.Fatalf("expected acceptance, got %v", err)
			}
		})
	}

	refused := []struct {
		name  string
		iface string
		cfg   string
	}{
		{
			name:  "ethernet with two IPv4 addresses",
			iface: "wan0",
			cfg: `
interface {
	backend vpp;
	ethernet wan0 {
		unit 0 { ipv4 { address [ 203.0.113.10/24 203.0.113.11/24 ]; } }
	}
}
firewall {
	backend vpp;
	table nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface wan0; } then { masquerade; } }
		}
	}
}
`,
		},
		{
			name:  "VLAN sub-interface with two IPv4 addresses",
			iface: "eth0.100",
			cfg: `
interface {
	backend vpp;
	ethernet eth0 {
		unit u100 { vlan-id 100; ipv4 { address [ 198.51.100.1/24 198.51.100.2/24 ]; } }
	}
}
firewall {
	backend vpp;
	table nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface eth0.100; } then { masquerade; } }
		}
	}
}
`,
		},
		{
			name:  "dummy interface with two IPv4 addresses across two untagged units",
			iface: "dum0",
			cfg: `
interface {
	backend vpp;
	dummy dum0 {
		unit 0 { ipv4 { address [ 203.0.113.1/24 ]; } }
		unit 1 { ipv4 { address [ 203.0.113.2/24 ]; } }
	}
}
firewall {
	backend vpp;
	table nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface dum0; } then { masquerade; } }
		}
	}
}
`,
		},
		{
			name:  "tunnel interface with two IPv4 addresses",
			iface: "tun0",
			cfg: `
interface {
	backend vpp;
	tunnel tun0 {
		encapsulation {
			gre {
				local { ip 192.0.2.1; }
				remote { ip 192.0.2.2; }
			}
		}
		unit 0 { ipv4 { address [ 198.51.100.1/30 198.51.100.2/30 ]; } }
	}
}
firewall {
	backend vpp;
	table nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface tun0; } then { masquerade; } }
		}
	}
}
`,
		},
	}

	for _, tc := range refused {
		t.Run("refuse/"+tc.name, func(t *testing.T) {
			tree := parseFirewallRoleTree(t, tc.cfg)
			err := verifyVPPNATTree(tree)
			if err == nil {
				t.Fatalf("expected refusal for %s", tc.name)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("expected *opererr.Error, got %T: %v", err, err)
			}
			for _, want := range []string{tc.iface, "next hop", "first IPv4 address", "snat", kernelFix} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("missing %q in:\n%s", want, err.Error())
				}
			}
			assertNoBareKernelFix(t, err.Error())
		})
	}
}

// VALIDATES: spec-vpp-nat44-pool-ownership AC-18 -- interfaceRoleUsages reports
// the VPP NAT outside interface once as RoleFeature naming the source NAT term
// (even alongside multiple dnat terms on that interface), refuses a bond member
// conflict via candidate verification, refuses deleting the interface while NAT
// references it, and accepts deleting both together.
// PREVENTS: dangling VPP NAT references or incompatible bond/bridge roles on
// the NAT outside interface.
func TestInterfaceRoleUsagesNAT(t *testing.T) {
	t.Run("reports outside interface once even with multiple dnat terms", func(t *testing.T) {
		tree := parseFirewallRoleTree(t, `
interface {
	backend vpp;
	ethernet wan0 {
	}
}
firewall {
	backend vpp;
	table wan-nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface wan0; } then { masquerade; } }
		}
		chain dstnat {
			type nat; hook prerouting; priority -100; policy accept;
			term web {
				when { input-interface wan0; destination-address 203.0.113.10/32; protocol tcp; destination-port 443; }
				then { dnat { to "10.0.0.5:8443"; } }
			}
			term dns {
				when { input-interface wan0; destination-address 203.0.113.10/32; protocol udp; destination-port 53; }
				then { dnat { to "10.0.0.6:53"; } }
			}
		}
	}
}
`)
		usages, err := interfaceRoleUsages(tree)
		if err != nil {
			t.Fatalf("interfaceRoleUsages: %v", err)
		}
		if len(usages) != 1 {
			t.Fatalf("len(usages) = %d, want 1: %+v", len(usages), usages)
		}
		u := usages[0]
		if u.Interface != "wan0" || u.Role != vppcomp.RoleFeature {
			t.Fatalf("usage = %+v, want wan0 RoleFeature", u)
		}
		if !strings.Contains(u.Source, `table "wan-nat" chain "srcnat" term "out"`) {
			t.Errorf("Source = %q, want NAT term location", u.Source)
		}
	})

	t.Run("kernel backend emits zero usages", func(t *testing.T) {
		tree := parseFirewallRoleTree(t, `
firewall {
	backend kernel;
	table wan-nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface wan0; } then { masquerade; } }
		}
	}
}
`)
		usages, err := interfaceRoleUsages(tree)
		if err != nil {
			t.Fatalf("interfaceRoleUsages: %v", err)
		}
		if len(usages) != 0 {
			t.Fatalf("expected zero usages for kernel backend, got %+v", usages)
		}
	})

	t.Run("transition refuses deleting NAT interface and accepts deleting both", func(t *testing.T) {
		prevTree := parseFirewallRoleTree(t, `
interface {
	backend vpp;
	ethernet eth2 {
	}
}
firewall {
	backend vpp;
	table wan-nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface eth2; } then { masquerade; } }
		}
	}
}
`)
		delIfaceOnly := parseFirewallRoleTree(t, `
interface {
	backend vpp;
}
firewall {
	backend vpp;
	table wan-nat {
		family ip;
		chain srcnat {
			type nat; hook postrouting; priority 100; policy accept;
			term out { when { output-interface eth2; } then { masquerade; } }
		}
	}
}
`)
		delBoth := parseFirewallRoleTree(t, `
interface {
	backend vpp;
}
firewall {
	backend vpp;
}
`)

		errs := config.VerifyPluginConfigMapTransition(prevTree.ToPluginMap(), delIfaceOnly.ToPluginMap())
		if len(errs) == 0 {
			t.Fatal("deleting eth2 while referenced by VPP NAT must be refused")
		}
		joined := errors.Join(errs...).Error()
		for _, want := range []string{`cannot delete VPP interface "eth2"`, "wan-nat"} {
			if !strings.Contains(joined, want) {
				t.Errorf("transition refusal missing %q:\n%s", want, joined)
			}
		}

		if errs := config.VerifyPluginConfigMapTransition(prevTree.ToPluginMap(), delBoth.ToPluginMap()); len(errs) != 0 {
			t.Fatalf("deleting both eth2 and NAT term should succeed, got %v", errs)
		}
	})
}
