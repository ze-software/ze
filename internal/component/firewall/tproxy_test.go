// Design: docs/architecture/firewall/README.md -- TProxy and socket-transparent parsing, validation, and family narrowing
// Related: config.go -- parseNonAddressWhenBlock, parseTProxyAction
// Related: validate.go -- validateMatch, validateTProxy
// Related: policy_group.go -- TermFamilyConstraint

package firewall

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// VALIDATES: AC-1, AC-4, and AC-5 of spec-tproxy-intercept-1: socket-transparent
// and tproxy parse into typed model values, validate on prerouting filter chains
// across ip/ip6/inet, refuse all invalid hooks/chain types/protocols/NAT
// conflicts/table families/ports, and narrow dual-family @address-group
// references via TermFamilyConstraint when to-address fixes the IP family.
// PREVENTS: invalid tproxy or socket-transparent configs reaching kernel apply
// or failing with IPv6 mismatch errors on dual-family address groups.
func TestParseAndValidateTProxyAndSocketTransparent(t *testing.T) {
	t.Run("AC-1 valid inet parse and validate", func(t *testing.T) {
		cfg := `{
			"firewall": {
				"table": {
					"intercept": {
						"family": "inet",
						"chain": {
							"prerouting": {
								"type": "filter",
								"hook": "prerouting",
								"priority": "-150",
								"policy": "accept",
								"` + configorder.OrderKey("term") + `": ["existing", "redirect-to-proxy", "redirect-v4-addr", "redirect-v6-addr"],
								"term": {
									"existing": {
										"when": {
											"protocol": "tcp",
											"socket-transparent": ""
										},
										"then": {
											"mark-set": {"value": "0x1"},
											"accept": ""
										}
									},
									"redirect-to-proxy": {
										"when": {
											"protocol": "tcp",
											"destination-port": "80"
										},
										"then": {
											"tproxy": {"to-port": "12345"},
											"mark-set": {"value": "0x1"},
											"accept": ""
										}
									},
									"redirect-v4-addr": {
										"when": {
											"protocol": "udp",
											"destination-port": "53"
										},
										"then": {
											"tproxy": {"to-port": "12345", "to-address": "::ffff:127.0.0.1"},
											"accept": ""
										}
									},
									"redirect-v6-addr": {
										"when": {
											"protocol": "tcp",
											"destination-port": "443"
										},
										"then": {
											"tproxy": {"to-port": "12345", "to-address": "::1"},
											"accept": ""
										}
									}
								}
							}
						}
					}
				}
			}
		}`

		tables, err := ParseFirewallConfig(cfg, policygroup.FromSection(map[string]any{}))
		if err != nil {
			t.Fatalf("ParseFirewallConfig: %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
		if len(tables) != 1 || len(tables[0].Chains) != 1 {
			t.Fatalf("unexpected tables/chains: %+v", tables)
		}

		byName := make(map[string]Term)
		for _, term := range tables[0].Chains[0].Terms {
			byName[term.Name] = term
		}

		existing := byName["existing"]
		protoIdx, sockIdx := -1, -1
		for idx, m := range existing.Matches {
			switch m.(type) {
			case MatchProtocol:
				protoIdx = idx
			case MatchSocketTransparent:
				sockIdx = idx
			}
		}
		if sockIdx < 0 {
			t.Fatalf("existing term missing MatchSocketTransparent: %+v", existing.Matches)
		}
		if protoIdx < 0 || protoIdx >= sockIdx {
			t.Fatalf("existing term must place MatchProtocol (%d) before MatchSocketTransparent (%d): %+v",
				protoIdx, sockIdx, existing.Matches)
		}

		wantTProxy := map[string]TProxy{
			"redirect-to-proxy": {Port: 12345},
			"redirect-v4-addr":  {Address: netip.MustParseAddr("127.0.0.1"), Port: 12345},
			"redirect-v6-addr":  {Address: netip.MustParseAddr("::1"), Port: 12345},
		}
		for name, want := range wantTProxy {
			term := byName[name]
			var got TProxy
			found := false
			for _, a := range term.Actions {
				if tp, ok := a.(TProxy); ok {
					got = tp
					found = true
				}
			}
			if !found {
				t.Fatalf("term %q missing TProxy action: %+v", name, term.Actions)
			}
			if got != want {
				t.Errorf("term %q TProxy = %+v, want %+v", name, got, want)
			}
		}
	})

	t.Run("valid ip ip6 and regular chain from prerouting filter", func(t *testing.T) {
		validTables := []Table{
			{
				Name:   "ze_tproxy_v4",
				Family: FamilyIP,
				Chains: []Chain{
					{
						Name:   "prerouting",
						IsBase: true,
						Type:   ChainFilter,
						Hook:   HookPrerouting,
						Policy: PolicyAccept,
						Terms: []Term{
							{
								Name:    "jump-helper",
								Matches: []Match{MatchSocketTransparent{}},
								Actions: []Action{Jump{Target: "tproxy_helper"}},
							},
						},
					},
					{
						Name:   "tproxy_helper",
						IsBase: false,
						Terms: []Term{
							{
								Name:    "deliver",
								Matches: []Match{MatchProtocol{Protocol: "tcp"}},
								Actions: []Action{TProxy{Address: netip.MustParseAddr("127.0.0.1"), Port: 12345}, Accept{}},
							},
						},
					},
				},
			},
			{
				Name:   "ze_tproxy_v6",
				Family: FamilyIP6,
				Chains: []Chain{
					{
						Name:   "prerouting",
						IsBase: true,
						Type:   ChainFilter,
						Hook:   HookPrerouting,
						Policy: PolicyAccept,
						Terms: []Term{
							{
								Name:    "deliver6",
								Matches: []Match{MatchProtocol{Protocol: "udp"}, MatchSocketTransparent{}},
								Actions: []Action{TProxy{Address: netip.MustParseAddr("::1"), Port: 12345}, Accept{}},
							},
						},
					},
				},
			},
		}
		if err := ValidateTables(validTables); err != nil {
			t.Fatalf("expected valid ip/ip6/regular-chain tables to pass, got: %v", err)
		}
	})

	t.Run("parse refusals for malformed tproxy", func(t *testing.T) {
		cases := []struct {
			name   string
			tproxy string
			want   string
		}{
			{"non-object", `"12345"`, "requires a block"},
			{"missing to-port", `{}`, "missing required leaf to-port"},
			{"zero to-port", `{"to-port":"0"}`, "1-65535"},
			{"bad to-port", `{"to-port":"notaport"}`, "not a valid port"},
			{"bad to-address", `{"to-port":"12345","to-address":"notanip"}`, "not a valid IP address"},
			{"zoned ipv6", `{"to-port":"12345","to-address":"fe80::1%eth0"}`, "zone identifier"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				cfg := `{"firewall":{"table":{"t":{"family":"inet","chain":{"pre":{"type":"filter","hook":"prerouting","priority":"-150","policy":"accept","term":{"r":{"when":{"protocol":"tcp"},"then":{"tproxy":` + tc.tproxy + `}}}}}}}}}`
				_, err := ParseFirewallConfig(cfg, policygroup.FromSection(map[string]any{}))
				if err == nil {
					t.Fatalf("expected parse error for %s", tc.name)
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Errorf("error %q missing %q", err.Error(), tc.want)
				}
			})
		}
	})

	t.Run("AC-4 invalid placements and constraints refused", func(t *testing.T) {
		validMatches := []Match{MatchProtocol{Protocol: "tcp"}}
		validTProxy := TProxy{Port: 12345}

		makeSingleBase := func(fam TableFamily, ctype ChainType, hook ChainHook, matches []Match, actions []Action) []Table {
			return []Table{{
				Name:   "ze_tproxy",
				Family: fam,
				Chains: []Chain{{
					Name:   "c1",
					IsBase: true,
					Type:   ctype,
					Hook:   hook,
					Policy: PolicyAccept,
					Terms: []Term{{
						Name:    "t1",
						Matches: matches,
						Actions: actions,
					}},
				}},
			}}
		}

		cases := []struct {
			name   string
			tables []Table
			want   string
		}{
			{
				name:   "tproxy on hook input",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookInput, validMatches, []Action{validTProxy}),
				want:   "hook prerouting",
			},
			{
				name:   "tproxy on hook forward",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookForward, validMatches, []Action{validTProxy}),
				want:   "hook prerouting",
			},
			{
				name:   "tproxy on hook output",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookOutput, validMatches, []Action{validTProxy}),
				want:   "hook prerouting",
			},
			{
				name:   "tproxy on hook postrouting",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPostrouting, validMatches, []Action{validTProxy}),
				want:   "hook prerouting",
			},
			{
				name:   "tproxy on type nat prerouting",
				tables: makeSingleBase(FamilyInet, ChainNAT, HookPrerouting, validMatches, []Action{validTProxy}),
				want:   "type filter",
			},
			{
				name:   "tproxy on type route prerouting",
				tables: makeSingleBase(FamilyInet, ChainRoute, HookPrerouting, validMatches, []Action{validTProxy}),
				want:   "type filter",
			},
			{
				name: "tproxy in regular chain reachable from input",
				tables: []Table{{
					Name:   "ze_tproxy",
					Family: FamilyInet,
					Chains: []Chain{
						{
							Name:   "pre",
							IsBase: true,
							Type:   ChainFilter,
							Hook:   HookPrerouting,
							Policy: PolicyAccept,
							Terms:  []Term{{Name: "j1", Actions: []Action{Jump{Target: "shared"}}}},
						},
						{
							Name:   "in",
							IsBase: true,
							Type:   ChainFilter,
							Hook:   HookInput,
							Policy: PolicyAccept,
							Terms:  []Term{{Name: "j2", Actions: []Action{Jump{Target: "shared"}}}},
						},
						{
							Name:   "shared",
							IsBase: false,
							Terms:  []Term{{Name: "tp", Matches: validMatches, Actions: []Action{validTProxy}}},
						},
					},
				}},
				want: `Base chain "in"`,
			},
			{
				name: "tproxy in regular chain reachable from nat prerouting",
				tables: []Table{{
					Name:   "ze_tproxy",
					Family: FamilyInet,
					Chains: []Chain{
						{
							Name:   "nat_pre",
							IsBase: true,
							Type:   ChainNAT,
							Hook:   HookPrerouting,
							Policy: PolicyAccept,
							Terms:  []Term{{Name: "j1", Actions: []Action{Goto{Target: "helper"}}}},
						},
						{
							Name:   "helper",
							IsBase: false,
							Terms:  []Term{{Name: "tp", Matches: validMatches, Actions: []Action{validTProxy}}},
						},
					},
				}},
				want: `Base chain "nat_pre"`,
			},
			{
				name:   "tproxy missing protocol match",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPrerouting, nil, []Action{validTProxy}),
				want:   "explicit protocol match",
			},
			{
				name:   "tproxy non-tcp-udp protocol icmp",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPrerouting, []Match{MatchProtocol{Protocol: "icmp"}}, []Action{validTProxy}),
				want:   "protocol tcp or udp",
			},
			{
				name:   "tproxy non-tcp-udp protocol esp",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPrerouting, []Match{MatchProtocol{Protocol: "esp"}}, []Action{validTProxy}),
				want:   "protocol tcp or udp",
			},
			{
				name:   "tproxy combined with dnat",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPrerouting, validMatches, []Action{validTProxy, DNAT{Address: netip.MustParseAddr("10.0.0.1"), Port: 80}}),
				want:   "cannot be combined with dnat",
			},
			{
				name:   "tproxy combined with snat",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPrerouting, validMatches, []Action{validTProxy, SNAT{Address: netip.MustParseAddr("10.0.0.1")}}),
				want:   "cannot be combined with snat",
			},
			{
				name:   "tproxy combined with masquerade",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPrerouting, validMatches, []Action{validTProxy, Masquerade{}}),
				want:   "cannot be combined with masquerade",
			},
			{
				name:   "tproxy combined with redirect",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPrerouting, validMatches, []Action{validTProxy, Redirect{Port: 8080}}),
				want:   "cannot be combined with redirect",
			},
			{
				name:   "tproxy ipv6 address in family ip",
				tables: makeSingleBase(FamilyIP, ChainFilter, HookPrerouting, validMatches, []Action{TProxy{Address: netip.MustParseAddr("::1"), Port: 12345}}),
				want:   "does not match table family ip",
			},
			{
				name:   "tproxy ipv4 address in family ip6",
				tables: makeSingleBase(FamilyIP6, ChainFilter, HookPrerouting, validMatches, []Action{TProxy{Address: netip.MustParseAddr("127.0.0.1"), Port: 12345}}),
				want:   "does not match table family ip6",
			},
			{
				name:   "tproxy port 0",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPrerouting, validMatches, []Action{TProxy{Port: 0}}),
				want:   "1 and 65535, got 0",
			},
			{
				name:   "tproxy 4in6 address",
				tables: makeSingleBase(FamilyInet, ChainFilter, HookPrerouting, validMatches, []Action{TProxy{Address: netip.MustParseAddr("::ffff:127.0.0.1"), Port: 12345}}),
				want:   "IPv4-mapped IPv6",
			},
			{
				name:   "tproxy in bridge table",
				tables: makeSingleBase(FamilyBridge, ChainFilter, HookPrerouting, validMatches, []Action{validTProxy}),
				want:   "got bridge",
			},
			{
				name:   "tproxy in arp table",
				tables: makeSingleBase(FamilyARP, ChainFilter, HookPrerouting, nil, []Action{validTProxy}),
				want:   "got arp",
			},
			{
				name:   "tproxy in netdev table",
				tables: makeSingleBase(FamilyNetdev, ChainFilter, HookIngress, validMatches, []Action{validTProxy}),
				want:   "got netdev",
			},
			{
				name:   "socket-transparent in bridge table",
				tables: makeSingleBase(FamilyBridge, ChainFilter, HookPrerouting, []Match{MatchSocketTransparent{}}, []Action{Accept{}}),
				want:   "socket-transparent is valid only in family ip, ip6, or inet, got bridge",
			},
			{
				name:   "socket-transparent in arp table",
				tables: makeSingleBase(FamilyARP, ChainFilter, HookInput, []Match{MatchSocketTransparent{}}, []Action{Accept{}}),
				want:   "socket-transparent is valid only in family ip, ip6, or inet, got arp",
			},
			{
				name:   "socket-transparent in netdev table",
				tables: makeSingleBase(FamilyNetdev, ChainFilter, HookIngress, []Match{MatchSocketTransparent{}}, []Action{Accept{}}),
				want:   "socket-transparent is valid only in family ip, ip6, or inet, got netdev",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := ValidateTables(tc.tables)
				if err == nil {
					t.Fatalf("expected ValidateTables refusal for %s", tc.name)
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Errorf("error %q missing %q", err.Error(), tc.want)
				}
			})
		}
	})

	t.Run("AC-5 TermFamilyConstraint narrows dual-family address-group", func(t *testing.T) {
		c4 := TermFamilyConstraint("intercept", FamilyInet, nil, []Action{
			TProxy{Address: netip.MustParseAddr("127.0.0.1"), Port: 12345},
		})
		if !c4.AllowV4 || c4.AllowV6 {
			t.Fatalf("IPv4 TProxy constraint = %+v, want AllowV4=true AllowV6=false", c4)
		}
		if c4.NoV6Reason != "tproxy action (IPv4 target)" {
			t.Errorf("NoV6Reason = %q, want %q", c4.NoV6Reason, "tproxy action (IPv4 target)")
		}

		c6 := TermFamilyConstraint("intercept", FamilyInet, nil, []Action{
			TProxy{Address: netip.MustParseAddr("::1"), Port: 12345},
		})
		if c6.AllowV4 || !c6.AllowV6 {
			t.Fatalf("IPv6 TProxy constraint = %+v, want AllowV4=false AllowV6=true", c6)
		}
		if c6.NoV4Reason != "tproxy action (IPv6 target)" {
			t.Errorf("NoV4Reason = %q, want %q", c6.NoV4Reason, "tproxy action (IPv6 target)")
		}

		cAny := TermFamilyConstraint("intercept", FamilyInet, nil, []Action{
			TProxy{Port: 12345},
		})
		if !cAny.AllowV4 || !cAny.AllowV6 {
			t.Fatalf("address-less TProxy constraint = %+v, want AllowV4=true AllowV6=true", cAny)
		}

		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"dual": map[string]any{
					"cidr": []any{"10.0.0.0/8", "2001:db8::/32"},
				},
				"v6only": map[string]any{
					"cidr": []any{"2001:db8::/32"},
				},
			},
		})

		const dualV4Cfg = `{
			"firewall": {
				"table": {
					"intercept": {
						"family": "inet",
						"chain": {
							"prerouting": {
								"type": "filter",
								"hook": "prerouting",
								"priority": "-150",
								"policy": "accept",
								"term": {
									"proxy": {
										"when": {
											"protocol": "tcp",
											"source-address": "@dual"
										},
										"then": {
											"tproxy": {"to-address": "127.0.0.1", "to-port": "12345"},
											"accept": ""
										}
									}
								}
							}
						}
					}
				}
			}
		}`

		tables, err := ParseFirewallConfig(dualV4Cfg, groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig dual+v4 tproxy: %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables dual+v4 tproxy: %v", err)
		}
		if len(tables[0].Chains[0].Terms) != 1 {
			t.Fatalf("expected 1 narrowed IPv4 term (no _v6 twin), got %d: %+v",
				len(tables[0].Chains[0].Terms), tables[0].Chains[0].Terms)
		}
		if len(tables[0].Sets) != 1 || tables[0].Sets[0].Type != SetTypeIPv4 {
			t.Fatalf("expected 1 IPv4 set for narrowed @dual, got %+v", tables[0].Sets)
		}

		const mismatchCfg = `{
			"firewall": {
				"table": {
					"intercept": {
						"family": "inet",
						"chain": {
							"prerouting": {
								"type": "filter",
								"hook": "prerouting",
								"priority": "-150",
								"policy": "accept",
								"term": {
									"proxy": {
										"when": {
											"protocol": "tcp",
											"source-address": "@v6only"
										},
										"then": {
											"tproxy": {"to-address": "127.0.0.1", "to-port": "12345"},
											"accept": ""
										}
									}
								}
							}
						}
					}
				}
			}
		}`
		_, err = ParseFirewallConfig(mismatchCfg, groups)
		if err == nil {
			t.Fatal("expected refusal when IPv6-only @v6only is combined with IPv4 tproxy to-address")
		}
		if !strings.Contains(err.Error(), "tproxy action (IPv4 target)") {
			t.Errorf("error %q missing %q", err.Error(), "tproxy action (IPv4 target)")
		}
	})

	t.Run("inet single-family literal and dual group with address-less tproxy set NFProto", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"dual": map[string]any{
					"cidr": []any{"192.0.2.0/24", "2001:db8::/32"},
				},
			},
		})
		cfg := `{
			"firewall": {
				"table": {
					"intercept": {
						"family": "inet",
						"chain": {
							"prerouting": {
								"type": "filter",
								"hook": "prerouting",
								"priority": "-150",
								"policy": "accept",
								"` + configorder.OrderKey("term") + `": ["v4-lit", "v6-lit", "dual-grp"],
								"term": {
									"v4-lit": {
										"when": {
											"protocol": "tcp",
											"source-address": "192.0.2.0/24"
										},
										"then": {
											"tproxy": {"to-port": "12345"},
											"accept": ""
										}
									},
									"v6-lit": {
										"when": {
											"protocol": "tcp",
											"source-address": "2001:db8::/32"
										},
										"then": {
											"tproxy": {"to-port": "12345"},
											"accept": ""
										}
									},
									"dual-grp": {
										"when": {
											"protocol": "tcp",
											"source-address": "@dual"
										},
										"then": {
											"tproxy": {"to-port": "12345"},
											"accept": ""
										}
									}
								}
							}
						}
					}
				}
			}
		}`

		tables, err := ParseFirewallConfig(cfg, groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig: %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
		terms := tables[0].Chains[0].Terms
		if len(terms) != 4 {
			t.Fatalf("len(terms) = %d, want 4 (v4-lit, v6-lit, dual-grp, dual-grp_v6): %+v", len(terms), terms)
		}
		wantNF := []struct {
			name    string
			nfproto TableFamily
		}{
			{"v4-lit", FamilyIP},
			{"v6-lit", FamilyIP6},
			{"dual-grp", FamilyIP},
			{"dual-grp_v6", FamilyIP6},
		}
		for i, want := range wantNF {
			if terms[i].Name != want.name {
				t.Errorf("terms[%d].Name = %q, want %q", i, terms[i].Name, want.name)
			}
			if terms[i].NFProto != want.nfproto {
				t.Errorf("terms[%d] (%s) NFProto = %v, want %v", i, terms[i].Name, terms[i].NFProto, want.nfproto)
			}
		}
	})
}
