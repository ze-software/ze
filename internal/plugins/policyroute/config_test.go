package policyroute

import (
	"math"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
)

// Both packet rule owners are linked here. A list key named "from" must
// survive while the old condition at the next position gets a correction.
func TestPacketRuleConditionPaths(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		file string
	}{
		{"firewall table wan chain input term from", "firewall { table wan { chain input { term from { from { protocol tcp; } } } } }"},
		{"policy route edge rule from", "policy { route edge { rule from { from { protocol tcp; } } } }"},
	} {
		line := "set " + tc.path + " from protocol tcp\n"
		_, fileErr := config.NewParser(schema).Parse(tc.file)
		_, setErr := config.NewSetParser(schema).Parse(line)
		_, _, metaErr := config.NewSetParser(schema).ParseWithMeta("#alice " + line)
		for form, refusal := range map[string]error{"file": fileErr, "set": setErr, "metadata": metaErr} {
			if refusal == nil || !strings.Contains(refusal.Error(), "write when instead") {
				t.Errorf("%s %s: expected a correction to when, got %v", tc.path, form, refusal)
			}
		}
		current := "set " + tc.path + " when protocol tcp\n"
		tree, err := config.NewSetParser(schema).Parse(current)
		if err != nil {
			t.Fatal(err)
		}
		reloaded, err := config.NewParser(schema).Parse(config.Serialize(tree, schema))
		if err != nil {
			t.Fatal(err)
		}
		if got := config.SerializeSet(reloaded, schema); !strings.Contains(got, strings.TrimSpace(current)) {
			t.Errorf("missing %q after hierarchical round trip in %q", current, got)
		}
		draft, meta, err := config.NewSetParser(schema).ParseWithMeta("#alice " + current)
		if err != nil {
			t.Fatal(err)
		}
		if got := config.SerializeSetWithMeta(draft, meta, schema); !strings.Contains(got, "#alice") || !strings.Contains(got, strings.TrimSpace(current)) {
			t.Errorf("lost owner or path in %q", got)
		}
	}
}

func TestPolicyRuleConditions(t *testing.T) {
	for _, fields := range []map[string]any{
		{"then": map[string]any{"accept": ""}},
		{"when": map[string]any{}, "then": map[string]any{"accept": ""}},
	} {
		rule, err := parsePolicyRule("all", fields)
		if err != nil || rule.Match.Protocol != "" || rule.Match.DestinationPort != "" {
			t.Errorf("expected unrestricted rule for %v, got %+v, %v", fields, rule, err)
		}
	}
	if _, err := parsePolicyRule("all", map[string]any{}); err == nil {
		t.Errorf("expected missing-then rule refusal, got nil")
	}
	for _, raw := range []string{`"from":{}`, `"from":null,"when":{}`, `"when":"tcp"`, `"when":null`} {
		input := `{"policy":{"route":{"edge":{"rule":{"web":{` + raw + `,"then":{"accept":""}}}}}}}`
		if _, err := parsePolicyConfig(input); err == nil || !strings.Contains(err.Error(), "when") {
			t.Errorf("expected a when diagnostic for %s, got %v", raw, err)
		}
	}
}

func TestParsePolicyConfig(t *testing.T) {
	input := `{
		"policy": {
			"route": {
				"surfprotect": {
					"interface": "l2tp*",
					"rule": {
						"bypass-dst": {
							"when": {
								"destination-port": "80,443",
								"protocol": "tcp"
							},
							"then": { "accept": "" }
						}
					}
				}
			}
		}
	}`

	policies, err := parsePolicyConfig(input)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(policies) != 1 {
		t.Fatalf("expected 1 policy, got %d", len(policies))
	}
	p := policies[0]
	if p.Name != "surfprotect" {
		t.Errorf("name = %q, want surfprotect", p.Name)
	}
	if len(p.Interfaces) != 1 || p.Interfaces[0].Name != "l2tp" || !p.Interfaces[0].Wildcard {
		t.Errorf("interface = %+v, want l2tp*", p.Interfaces)
	}
	if len(p.Rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(p.Rules))
	}
	if p.Rules[0].Action.Type != ActionNone {
		t.Errorf("action type = %d, want ActionNone", p.Rules[0].Action.Type)
	}
	if p.Rules[0].Action.Disposition != DispositionAccept {
		t.Errorf("disposition = %d, want DispositionAccept", p.Rules[0].Action.Disposition)
	}
}

func TestParsePolicyConfigTable(t *testing.T) {
	input := `{
		"policy": {
			"route": {
				"test": {
					"interface": "eth0",
					"rule": {
						"r1": {
							"when": { "protocol": "tcp" },
							"then": { "table": "100", "accept": "" }
						}
					}
				}
			}
		}
	}`

	policies, err := parsePolicyConfig(input)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rule := policies[0].Rules[0]
	if rule.Action.Type != ActionTable {
		t.Errorf("action type = %d, want ActionTable", rule.Action.Type)
	}
	if rule.Action.Disposition != DispositionAccept {
		t.Errorf("disposition = %d, want DispositionAccept", rule.Action.Disposition)
	}
	if rule.Action.Table != 100 {
		t.Errorf("table = %d, want 100", rule.Action.Table)
	}
	if _, err := parsePolicyConfig(`{
		"policy": { "route": { "test": { "interface": "eth0", "rule": {
			"r1": { "when": { "protocol": "tcp" }, "then": { "table": "100" } }
		} } } }
	}`); err == nil {
		t.Fatal("bare table 100 without disposition must be refused")
	}
}

func TestParsePolicyConfigTCPMSS(t *testing.T) {
	input := `{
		"policy": {
			"route": {
				"test": {
					"interface": "eth0",
					"rule": {
						"r1": {
							"when": { "protocol": "tcp" },
							"then": { "table": "100", "tcp-mss": "1436", "continue": "" }
						}
					}
				}
			}
		}
	}`

	policies, err := parsePolicyConfig(input)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rule := policies[0].Rules[0]
	if rule.Action.Type != ActionTable {
		t.Errorf("action type = %d, want ActionTable", rule.Action.Type)
	}
	if rule.Action.Disposition != DispositionContinue {
		t.Errorf("disposition = %d, want DispositionContinue", rule.Action.Disposition)
	}
	if rule.Action.TCPMSS != 1436 {
		t.Errorf("tcp-mss = %d, want 1436", rule.Action.TCPMSS)
	}
	if _, err := parsePolicyConfig(`{
		"policy": { "route": { "test": { "interface": "eth0", "rule": {
			"r1": { "when": { "protocol": "tcp" }, "then": { "tcp-mss": "1436" } }
		} } } }
	}`); err == nil {
		t.Fatal("bare tcp-mss without disposition must be refused")
	}
}

func TestParsePolicyConfigNextHop(t *testing.T) {
	input := `{
		"policy": {
			"route": {
				"test": {
					"interface": "eth0",
					"rule": {
						"r1": {
							"when": { "protocol": "tcp" },
							"then": { "next-hop": "10.0.0.1", "accept": "" }
						}
					}
				}
			}
		}
	}`

	policies, err := parsePolicyConfig(input)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rule := policies[0].Rules[0]
	if rule.Action.Type != ActionNextHop {
		t.Errorf("action type = %d, want ActionNextHop", rule.Action.Type)
	}
	if rule.Action.Disposition != DispositionAccept {
		t.Errorf("disposition = %d, want DispositionAccept", rule.Action.Disposition)
	}
	want := netip.MustParseAddr("10.0.0.1")
	if rule.Action.NextHop != want {
		t.Errorf("next-hop = %s, want %s", rule.Action.NextHop, want)
	}
	if _, err := parsePolicyConfig(`{
		"policy": { "route": { "test": { "interface": "eth0", "rule": {
			"r1": { "when": { "protocol": "tcp" }, "then": { "next-hop": "10.0.0.1" } }
		} } } }
	}`); err == nil {
		t.Fatal("bare next-hop without disposition must be refused")
	}
}

// VALIDATES: the refusal of an IPv6 next hop names the address, says that policy
// routing has IPv4 next hops only, and says what to write.
// PREVENTS: a refusal that reads as a mistyped address.
// MUTATION: drop the Is4 check in parsePolicyAction; the policy is accepted.
func TestParseIPv6NextHopRefused(t *testing.T) {
	_, err := parsePolicyConfig(`{
		"policy": { "route": { "test": { "interface": "eth0", "rule": {
			"r1": { "when": { "protocol": "tcp" }, "then": { "next-hop": "2001:db8::1", "accept": "" } }
		} } } }
	}`)
	if err == nil {
		t.Fatal("an IPv6 next hop must be refused")
	}
	for _, want := range []string{"2001:db8::1 is an IPv6 address", "IPv4 next hops only", "write the IPv4 address of the gateway"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not say %q", err, want)
		}
	}
}

func TestParsePolicyConfigRejectReservedTable(t *testing.T) {
	for _, tbl := range []string{"1000", "1500", "2000", "2999", "3000", "3999"} {
		input := `{
			"policy": {
				"route": {
					"test": {
						"interface": "eth0",
						"rule": {
							"r1": {
								"when": { "protocol": "tcp" },
								"then": { "table": "` + tbl + `", "accept": "" }
							}
						}
					}
				}
			}
		}`

		_, err := parsePolicyConfig(input)
		if err == nil {
			t.Errorf("table %s: expected error for reserved range, got nil", tbl)
		}
	}
}

func TestParsePolicyConfigRejectKernelTable(t *testing.T) {
	for _, tbl := range []string{"253", "254", "255"} {
		input := `{
			"policy": {
				"route": {
					"test": {
						"interface": "eth0",
						"rule": {
							"r1": {
								"when": { "protocol": "tcp" },
								"then": { "table": "` + tbl + `", "accept": "" }
							}
						}
					}
				}
			}
		}`

		_, err := parsePolicyConfig(input)
		if err == nil {
			t.Errorf("table %s: expected error for kernel system table, got nil", tbl)
		}
	}
}

func TestParsePolicyConfigConflictingActions(t *testing.T) {
	tests := []struct {
		name string
		then string
	}{
		{"table+next-hop", `"table": "100", "next-hop": "10.0.0.1", "accept": ""`},
		{"accept+drop", `"accept": "", "drop": ""`},
		{"accept+continue", `"accept": "", "continue": ""`},
		{"drop+continue", `"drop": "", "continue": ""`},
		{"drop+table", `"table": "100", "drop": ""`},
		{"drop+next-hop", `"next-hop": "10.0.0.1", "drop": ""`},
		{"drop+tcp-mss", `"tcp-mss": "1436", "drop": ""`},
		{"no-disposition-table", `"table": "100"`},
		{"no-disposition-tcp-mss", `"tcp-mss": "1436"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := `{
				"policy": {
					"route": {
						"test": {
							"interface": "eth0",
							"rule": {
								"r1": {
									"when": { "protocol": "tcp" },
									"then": { ` + tt.then + ` }
								}
							}
						}
					}
				}
			}`

			_, err := parsePolicyConfig(input)
			if err == nil {
				t.Errorf("expected error for %s, got nil", tt.name)
			}
		})
	}
}

func TestParsePolicyConfigValidCombinations(t *testing.T) {
	tests := []struct {
		name            string
		then            string
		wantType        PolicyActionType
		wantDisposition PolicyDisposition
		wantTCPMSS      uint16
	}{
		{"table+accept", `"table": "100", "accept": ""`, ActionTable, DispositionAccept, 0},
		{"table+continue", `"table": "100", "continue": ""`, ActionTable, DispositionContinue, 0},
		{"next-hop+accept", `"next-hop": "10.0.0.1", "accept": ""`, ActionNextHop, DispositionAccept, 0},
		{"next-hop+continue", `"next-hop": "10.0.0.1", "continue": ""`, ActionNextHop, DispositionContinue, 0},
		{"tcp-mss+continue", `"tcp-mss": "1436", "continue": ""`, ActionNone, DispositionContinue, 1436},
		{"tcp-mss+accept", `"tcp-mss": "1436", "accept": ""`, ActionNone, DispositionAccept, 1436},
		{"continue-only", `"continue": ""`, ActionNone, DispositionContinue, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := `{
				"policy": {
					"route": {
						"test": {
							"interface": "eth0",
							"rule": {
								"r1": {
									"when": { "protocol": "tcp" },
									"then": { ` + tt.then + ` }
								}
							}
						}
					}
				}
			}`
			policies, err := parsePolicyConfig(input)
			if err != nil {
				t.Fatalf("parse %s: %v", tt.name, err)
			}
			got := policies[0].Rules[0].Action
			if got.Type != tt.wantType || got.Disposition != tt.wantDisposition || got.TCPMSS != tt.wantTCPMSS {
				t.Fatalf("%s: got %+v, want type=%d disposition=%d tcpmss=%d",
					tt.name, got, tt.wantType, tt.wantDisposition, tt.wantTCPMSS)
			}
		})
	}
}

// VALIDATES: the rules of a policy come out in the order they are written, which the engine
// delivers under "@rule", each with its own content.
// PREVENTS: a sort by name, or the order of a Go map. The written order here is neither the
// alphabetical one nor its reverse.
func TestParsePolicyConfigRuleOrder(t *testing.T) {
	input := `{
		"policy": {
			"route": {
				"test": {
					"interface": "eth0",
					"rule": {
						"last": {
							"when": { "protocol": "udp" },
							"then": { "drop": "" }
						},
						"first": {
							"when": { "protocol": "tcp" },
							"then": { "accept": "" }
						},
						"middle": {
							"when": { "protocol": "icmp" },
							"then": { "drop": "" }
						}
					},
					"@rule": ["first", "middle", "last"]
				}
			}
		}
	}`

	policies, err := parsePolicyConfig(input)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rules := policies[0].Rules
	if len(rules) != 3 {
		t.Fatalf("expected 3 rules, got %d", len(rules))
	}
	if rules[0].Name != "first" || rules[1].Name != "middle" || rules[2].Name != "last" {
		t.Errorf("order wrong: got %s, %s, %s", rules[0].Name, rules[1].Name, rules[2].Name)
	}
	if rules[0].Match.Protocol != "tcp" || rules[1].Match.Protocol != "icmp" || rules[2].Match.Protocol != "udp" {
		t.Errorf("the rules carry %s, %s, %s, want tcp, icmp, udp",
			rules[0].Match.Protocol, rules[1].Match.Protocol, rules[2].Match.Protocol)
	}
}

// VALIDATES: two rules that arrive with no order are refused, and the refusal names the policy
// and the list.
// PREVENTS: an invented order, such as the alphabet, deciding which rule a packet meets first.
func TestParsePolicyConfigRulesNeedTheirOrder(t *testing.T) {
	_, err := parsePolicyConfig(`{"policy":{"route":{"test":{"rule":{` +
		`"bravo":{"then":{"accept":""}},"alpha":{"then":{"drop":""}}}}}}}`)
	requireRefusal(t, err, `policy route "test"`, "rule: 2 entries delivered with no order")
}

// VALIDATES: a name decides nothing: bravo is written before alpha, and it stays first.
// PREVENTS: a leftover sort by name, which broke the tie between two rules when a rule had an
// order value.
func TestParsePolicyConfigRunsRulesAsWritten(t *testing.T) {
	input := `{
		"policy": {
			"route": {
				"test": {
					"interface": "eth0",
					"rule": {
						"bravo": {
							"when": { "protocol": "tcp" },
							"then": { "accept": "" }
						},
						"alpha": {
							"when": { "protocol": "udp" },
							"then": { "drop": "" }
						}
					},
					"@rule": ["bravo", "alpha"]
				}
			}
		}
	}`

	policies, err := parsePolicyConfig(input)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rules := policies[0].Rules
	if rules[0].Name != "bravo" || rules[1].Name != "alpha" {
		t.Errorf("order wrong: got %s, %s, want bravo, alpha", rules[0].Name, rules[1].Name)
	}
}

// VALIDATES: validateActionTable rejects a table value that does not survive
// the conversion to Go int that netlink.Rule.Table performs, while still
// accepting every value at or below the bound it is given.
// PREVENTS: `then table <N>` above MaxInt32 on a 32-bit build silently losing
// its table selection. iprule.Mark.Rule converts to int (internal/core/iprule) and the
// encoder emits FRA_TABLE only for Table >= 256 and the compat byte only for
// 0 <= Table < 256 (vendor/github.com/vishvananda/netlink/rule_linux.go:57,126),
// so a negative Table installs a rule with RT_TABLE_UNSPEC and the operator's
// steering is dropped without any error.
func TestValidateActionTableRejectsUnencodable(t *testing.T) {
	// The bound is passed explicitly so a case can pin either side of it
	// without restating maxEncodableTable.
	const maxInt32 = uint64(math.MaxInt32)

	tests := []struct {
		name       string
		tbl        uint64
		maxEncode  uint64
		wantReject bool
	}{
		{"below bound", 4000, maxInt32, false},
		{"at bound", math.MaxInt32, maxInt32, false},
		{"one above bound", math.MaxInt32 + 1, maxInt32, true},
		{"max uint32 on 32-bit", math.MaxUint32, maxInt32, true},
		{"max uint32 under a wider bound", math.MaxUint32, uint64(math.MaxInt), false},
		{"reserved range still rejected", 2000, maxInt32, true},
		{"kernel table still rejected", 254, maxInt32, true},
		{"zero still rejected", 0, maxInt32, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateActionTable(tt.tbl, tt.maxEncode)
			if tt.wantReject && err == nil {
				t.Fatalf("validateActionTable(%d, %d): accepted, want rejection", tt.tbl, tt.maxEncode)
			}
			if !tt.wantReject && err != nil {
				t.Fatalf("validateActionTable(%d, %d): unexpected error: %v", tt.tbl, tt.maxEncode, err)
			}
		})
	}
}

// VALIDATES: the bound parsePolicyAction applies is this build's own int limit,
// so a table value is accepted exactly when it survives the int conversion.
// PREVENTS: the parser being wired to a hardcoded 32-bit bound, which would
// reject kernel-legal table IDs on the 64-bit targets Ze ships. That narrowing
// was shipped once to quiet CodeQL alert 171 and reverted: the int conversion
// is answered where it happens (iprule tableInt), not by refusing config.
func TestParsePolicyConfigTableBoundMatchesBuild(t *testing.T) {
	for _, tbl := range []uint64{4000, math.MaxInt32, math.MaxInt32 + 1, math.MaxUint32} {
		input := `{
			"policy": {
				"route": {
					"test": {
						"interface": "eth0",
						"rule": {
							"r1": {
								"when": { "protocol": "tcp" },
								"then": { "table": "` + strconv.FormatUint(tbl, 10) + `", "accept": "" }
							}
						}
					}
				}
			}
		}`

		_, err := parsePolicyConfig(input)
		fits := tbl <= uint64(math.MaxInt)
		if fits != (err == nil) {
			t.Errorf("table %d: fits in int = %v, accepted = %v (err=%v)", tbl, fits, err == nil, err)
		}
	}
}

func TestParsePolicyConfigAllowNonReservedTable(t *testing.T) {
	for _, tbl := range []string{"1", "100", "999", "4000", "5000"} {
		input := `{
			"policy": {
				"route": {
					"test": {
						"interface": "eth0",
						"rule": {
							"r1": {
								"when": { "protocol": "tcp" },
								"then": { "table": "` + tbl + `", "accept": "" }
							}
						}
					}
				}
			}
		}`

		_, err := parsePolicyConfig(input)
		if err != nil {
			t.Errorf("table %s: unexpected error: %v", tbl, err)
		}
	}
}

func policyConfigWithProtocol(proto string) string {
	return `{
		"policy": {
			"route": {
				"test": {
					"interface": "eth0",
					"rule": {
						"r1": {
							"when": { "protocol": "` + proto + `" },
							"then": { "table": "100", "accept": "" }
						}
					}
				}
			}
		}
	}`
}

// TestPolicyRouteProtocolRejectsUnknownName closes the config-side instance of
// the protocol-name drift.
//
// VALIDATES: a protocol spelling outside the canonical firewall table is
// refused at parse time, and the error names the leaf and the accepted values.
// PREVENTS: an operator committing a protocol that only fails hours later, at
// reconcile time, inside the kernel firewall backend -- where the failure is not local to
// the offending rule, because Apply returns before its single Flush and leaves
// every firewall owner's ruleset unapplied.
func TestPolicyRouteProtocolRejectsUnknownName(t *testing.T) {
	for _, proto := range []string{"TCP", "132", "igmp", "bogus", "tcp6"} {
		_, err := parsePolicyConfig(policyConfigWithProtocol(proto))
		if err == nil {
			t.Errorf("protocol %q: expected the commit to be refused, got nil", proto)
			continue
		}
		for _, want := range []string{"protocol", "tcp"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("protocol %q: error %q must name %q", proto, err, want)
			}
		}
	}
}

// TestPolicyRouteProtocolAcceptsEveryCanonicalName is the other half: the leaf
// must accept everything the backends can lower.
//
// VALIDATES: every name firewall.ProtocolNames returns is accepted.
// PREVENTS: the validator becoming a second, narrower protocol table.
func TestPolicyRouteProtocolAcceptsEveryCanonicalName(t *testing.T) {
	for _, name := range firewall.ProtocolNames() {
		routes, err := parsePolicyConfig(policyConfigWithProtocol(name))
		if err != nil {
			t.Fatalf("canonical protocol %q must be accepted: %v", name, err)
		}
		if got := routes[0].Rules[0].Match.Protocol; got != name {
			t.Errorf("protocol %q parsed as %q", name, got)
		}
	}
}

// TestPolicyRouteEmptyProtocolStaysOptional pins the leaf as optional.
//
// VALIDATES: a rule with no protocol leaf still parses.
// PREVENTS: the new validator turning an optional match into a required one.
func TestPolicyRouteEmptyProtocolStaysOptional(t *testing.T) {
	input := `{
		"policy": {
			"route": {
				"test": {
					"interface": "eth0",
					"rule": {
						"r1": {
							"when": { "destination-port": "80" },
							"then": { "table": "100", "accept": "" }
						}
					}
				}
			}
		}
	}`
	if _, err := parsePolicyConfig(input); err != nil {
		t.Fatalf("a rule with no protocol must parse: %v", err)
	}
}
