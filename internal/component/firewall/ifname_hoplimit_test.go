// Design: docs/guide/firewall.md -- ifname set matching and IPv6 hop-limit match
// Related: config.go -- parseInterfaceMatch, parseWhenBlock
// Related: validate.go -- validateMatch, validateSetFieldMatch
// Related: explain.go -- evalIfnameSetMatch

package firewall

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/firewall/yang"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// TestIfnameSetMatchConfigValidateAndExplain covers parsing `@set` on
// input-interface and output-interface, verifying set-type compatibility across
// table families (including arp), refusing non-ifname sets, and evaluating
// traffic through EvaluatePacket.
//
// VALIDATES: parseInterfaceMatch, validateSetFieldMatch, ipHeaderMatchLeaf, evalIfnameSetMatch.
// PREVENTS: ifname sets remaining unreachable from firewall terms or misrejected in arp tables.
func TestIfnameSetMatchConfigValidateAndExplain(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema failed: %v", err)
	}

	const cfgText = `policy {
    interface-group lan-ifs {
        interface [ eth1 eth2 ];
    }
    interface-group wan-ifs {
        interface [ pppoe0 ];
    }
}
firewall {
    backend kernel;
    table edge {
        family inet;
        chain forward {
            type filter;
            hook forward;
            priority 0;
            policy drop;
            term lan-to-wan {
                when {
                    input-interface @lan-ifs;
                    output-interface @wan-ifs;
                }
                then {
                    accept;
                }
            }
        }
    }
}
`
	tree, err := config.NewParser(schema).Parse(cfgText)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	policyMap := configvalue.Section(configRootPolicy, tree.ToPluginMap())
	tables, err := ParseFirewallConfig(mustMarshalFirewallTree(t, tree), policygroup.FromSection(policyMap))
	if err != nil {
		t.Fatalf("ParseFirewallConfig failed: %v", err)
	}
	if err := ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables failed: %v", err)
	}
	matches := tables[0].Chains[0].Terms[0].Matches
	if len(matches) != 2 {
		t.Fatalf("matches = %+v, want 2 MatchInSet entries", matches)
	}
	wantIn := MatchInSet{SetName: "pgi_lan-ifs", MatchField: SetFieldInputIface}
	wantOut := MatchInSet{SetName: "pgi_wan-ifs", MatchField: SetFieldOutputIface}
	if matches[0] != wantIn {
		t.Errorf("match[0] = %+v, want %+v", matches[0], wantIn)
	}
	if matches[1] != wantOut {
		t.Errorf("match[1] = %+v, want %+v", matches[1], wantOut)
	}

	// Explain hits when both interfaces are in their respective ifname sets.
	hit, opErr := EvaluatePacket(tables, TraceQuery{
		Table:        "edge",
		Chain:        "forward",
		InInterface:  "eth2",
		OutInterface: "pppoe0",
	})
	if opErr != nil {
		t.Fatalf("hit trace error: %v", opErr)
	}
	if hit.Verdict != "accept" || hit.MatchedTerm != "lan-to-wan" {
		t.Errorf("hit trace = (verdict=%q, term=%q), want (accept, lan-to-wan)", hit.Verdict, hit.MatchedTerm)
	}

	// Explain misses when input interface is not in @lan-ifs.
	miss, opErr := EvaluatePacket(tables, TraceQuery{
		Table:        "edge",
		Chain:        "forward",
		InInterface:  "eth9",
		OutInterface: "pppoe0",
	})
	if opErr != nil {
		t.Fatalf("miss trace error: %v", opErr)
	}
	if miss.Verdict != "drop" {
		t.Errorf("miss trace verdict = %q, want drop", miss.Verdict)
	}

	// An ifname set reference is also valid in a family arp table.
	arpTable := Table{
		Name:   "ze_arp_ifset",
		Family: FamilyARP,
		Sets: []Set{{
			Name:     "lan-ifs",
			Type:     SetTypeIfname,
			Elements: []SetElement{{Value: "eth1"}},
		}},
		Chains: []Chain{{
			Name:     "input",
			Type:     ChainFilter,
			Hook:     HookInput,
			Priority: 0,
			Policy:   PolicyAccept,
			Terms: []Term{{
				Name:    "allow-lan",
				Matches: []Match{MatchInSet{SetName: "lan-ifs", MatchField: SetFieldInputIface}},
				Actions: []Action{Accept{}},
			}},
		}},
	}
	if err := ValidateTables([]Table{arpTable}); err != nil {
		t.Fatalf("arp table with ifname set unexpectedly rejected: %v", err)
	}

	// Referencing a non-ifname set from input-interface is rejected.
	badTable := Table{
		Name:   "ze_bad_ifset",
		Family: FamilyInet,
		Sets: []Set{{
			Name:     "hosts",
			Type:     SetTypeIPv4,
			Elements: []SetElement{{Value: "192.0.2.1"}},
		}},
		Chains: []Chain{{
			Name:     "input",
			Type:     ChainFilter,
			Hook:     HookInput,
			Priority: 0,
			Policy:   PolicyDrop,
			Terms: []Term{{
				Name:    "bad",
				Matches: []Match{MatchInSet{SetName: "hosts", MatchField: SetFieldInputIface}},
				Actions: []Action{Accept{}},
			}},
		}},
	}
	if err := ValidateTables([]Table{badTable}); err == nil || !strings.Contains(err.Error(), "expects an ifname set") {
		t.Errorf("wrong set type err = %v, want 'expects an ifname set'", err)
	}
}

// TestHopLimitMatchConfigAndValidate covers parsing `hop-limit 255` through
// YANG and ParseFirewallConfig, accepting ip6/inet families, and refusing
// ip/arp/bridge/netdev families and out-of-range values.
//
// VALIDATES: ze-firewall-conf.yang hop-limit leaf, parseWhenBlock, validateMatch.
// PREVENTS: hop-limit accepted in non-IPv6 tables or unparsed from config.
func TestHopLimitMatchConfigAndValidate(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema failed: %v", err)
	}

	const cfgText = `firewall {
    backend kernel;
    table v6-edge {
        family ip6;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term nd-hop-255 {
                when {
                    protocol icmpv6;
                    icmpv6-type nd-neighbor-solicit;
                    hop-limit 255;
                }
                then {
                    accept;
                }
            }
        }
    }
}
`
	tree, err := config.NewParser(schema).Parse(cfgText)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	tables, err := ParseFirewallConfig(mustMarshalFirewallTree(t, tree), policygroup.FromSection(map[string]any{}))
	if err != nil {
		t.Fatalf("ParseFirewallConfig failed: %v", err)
	}
	if err := ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables(ip6) failed: %v", err)
	}

	var found bool
	for _, m := range tables[0].Chains[0].Terms[0].Matches {
		if hl, ok := m.(MatchHopLimit); ok {
			found = true
			if hl.Value != 255 {
				t.Errorf("hop-limit value = %d, want 255", hl.Value)
			}
		}
	}
	if !found {
		t.Fatalf("MatchHopLimit not produced in matches: %+v", tables[0].Chains[0].Terms[0].Matches)
	}

	// Valid in inet, rejected in ip, arp, bridge, netdev.
	familyCases := []struct {
		family  TableFamily
		wantErr string
	}{
		{FamilyIP6, ""},
		{FamilyInet, ""},
		{FamilyIP, "hop-limit is valid only in family ip6 or inet"},
		{FamilyARP, "hop-limit is valid only in family ip6 or inet"},
		{FamilyBridge, "hop-limit is valid only in family ip6 or inet"},
		{FamilyNetdev, "hop-limit is valid only in family ip6 or inet"},
	}
	for _, tc := range familyCases {
		tbl := Table{
			Name:   "ze_hl",
			Family: tc.family,
			Chains: []Chain{{
				Name: "input",
				Terms: []Term{{
					Name:    "t1",
					Matches: []Match{MatchHopLimit{Value: 255}},
					Actions: []Action{Accept{}},
				}},
			}},
		}
		err := ValidateTables([]Table{tbl})
		if tc.wantErr == "" {
			if err != nil {
				t.Errorf("family %s: unexpected error %v", tc.family, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("family %s: err = %v, want substring %q", tc.family, err, tc.wantErr)
		}
	}

	// Out-of-range value (>255) rejected by parser.
	if _, err := parseWhenBlock(map[string]any{"hop-limit": "256"}); err == nil {
		t.Error("parseWhenBlock accepted hop-limit 256, want error")
	}
	// Boundary value 0 accepted.
	zeroMatches, err := parseWhenBlock(map[string]any{"hop-limit": "0"})
	if err != nil {
		t.Fatalf("parseWhenBlock(hop-limit 0) failed: %v", err)
	}
	if len(zeroMatches) != 1 || zeroMatches[0] != (MatchHopLimit{Value: 0}) {
		t.Errorf("hop-limit 0 matches = %+v, want [MatchHopLimit{0}]", zeroMatches)
	}
}

// VALIDATES: Set.Validate rejects invalid ifname set elements (empty, >15 bytes,
// NUL byte, '*' wildcard) and flags-interval on type ifname sets, while
// accepting exact 1..15-byte interface names.
// PREVENTS: truncated IFNAMSIZ keys in nftables or explain/kernel disagreement
// on '*' wildcards inside ifname sets.
func TestIfnameSetValidationRejectsInvalidElements(t *testing.T) {
	valid := Set{
		Name: "wan_ifaces",
		Type: SetTypeIfname,
		Elements: []SetElement{
			{Value: "eth0"},
			{Value: "123456789012345"}, // exact 15-byte boundary
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid ifname set rejected: %v", err)
	}

	invalidCases := []struct {
		name    string
		set     Set
		wantErr string
	}{
		{
			name: "flags-interval on ifname set",
			set: Set{
				Name:     "wan_ifaces",
				Type:     SetTypeIfname,
				Flags:    SetFlagInterval,
				Elements: []SetElement{{Value: "eth0"}},
			},
			wantErr: "flags-interval",
		},
		{
			name: "empty element",
			set: Set{
				Name:     "wan_ifaces",
				Type:     SetTypeIfname,
				Elements: []SetElement{{Value: ""}},
			},
			wantErr: "empty interface name",
		},
		{
			name: "16-byte name exceeds IFNAMSIZ-1",
			set: Set{
				Name:     "wan_ifaces",
				Type:     SetTypeIfname,
				Elements: []SetElement{{Value: "1234567890123456"}},
			},
			wantErr: "15-byte",
		},
		{
			name: "NUL byte in name",
			set: Set{
				Name:     "wan_ifaces",
				Type:     SetTypeIfname,
				Elements: []SetElement{{Value: "eth\x000"}},
			},
			wantErr: "NUL byte",
		},
		{
			name: "wildcard star rejected in ifname set",
			set: Set{
				Name:     "wan_ifaces",
				Type:     SetTypeIfname,
				Elements: []SetElement{{Value: "eth*"}},
			},
			wantErr: "wildcard",
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.set.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Set.Validate() = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func mustMarshalFirewallTree(t *testing.T, tree *config.Tree) string {
	t.Helper()
	fwTree := tree.GetContainer(ConfigRoot)
	if fwTree == nil {
		t.Fatal("parsed tree missing firewall container")
	}
	b, err := json.Marshal(map[string]any{ConfigRoot: fwTree.ToMap()})
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return string(b)
}
