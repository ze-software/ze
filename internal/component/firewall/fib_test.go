// Design: docs/architecture/firewall/README.md -- FIB address-type match parsing and validation
// Related: model.go -- FIBSide, FIBTypeMask, MatchFIBType, MatchDestinationLocal
// Related: config.go -- parseFIBMatch
// Related: validate.go -- validateFIBType, termIsIPv6Only

package firewall

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// VALIDATES: AC-1, AC-2 -- FIBSide and FIBTypeMask model helpers keep canonical
// ordering, zero-value invalidity, and exact IPv6-only discard-type bitmasking.
// PREVENTS: FIB route-type names drifting or zero values passing validation.
func TestFIBModelHelpers(t *testing.T) {
	if FIBSideUnspecified.Valid() {
		t.Error("FIBSideUnspecified must not be valid")
	}
	if !FIBSideSrc.Valid() || FIBSideSrc.String() != "source-address" {
		t.Errorf("FIBSideSrc = (%v, %q), want (true, source-address)", FIBSideSrc.Valid(), FIBSideSrc.String())
	}
	if !FIBSideDst.Valid() || FIBSideDst.String() != "destination-address" {
		t.Errorf("FIBSideDst = (%v, %q), want (true, destination-address)", FIBSideDst.Valid(), FIBSideDst.String())
	}
	if got := FIBSideUnspecified.String(); got != unknownStr {
		t.Errorf("FIBSideUnspecified.String() = %q, want %q", got, unknownStr)
	}

	wantAll := []string{"local", "unicast", "broadcast", "multicast", "anycast", "blackhole", "unreachable", "prohibit"}
	if got := FIBTypeAll.Names(); !slices.Equal(got, wantAll) {
		t.Errorf("FIBTypeAll.Names() = %v, want %v", got, wantAll)
	}
	wantIPv6Only := []string{"blackhole", "unreachable", "prohibit"}
	if got := FIBTypeIPv6Only.Names(); !slices.Equal(got, wantIPv6Only) {
		t.Errorf("FIBTypeIPv6Only.Names() = %v, want %v", got, wantIPv6Only)
	}
	if got := FIBTypeMask(0).String(); got != tokenNone {
		t.Errorf("FIBTypeMask(0).String() = %q, want %q", got, tokenNone)
	}
	if got := (FIBTypeProhibit | FIBTypeLocal).String(); got != "local,prohibit" {
		t.Errorf("(FIBTypeProhibit|FIBTypeLocal).String() = %q, want %q", got, "local,prohibit")
	}
}

// VALIDATES: AC-1, AC-2 -- destination-local is accepted in ip, ip6, and inet
// tables and refused with *opererr.Error (naming bare table name) in bridge,
// arp, and netdev tables.
// PREVENTS: family inet refusing destination-local after CONFIG_NFT_FIB_INET
// support or non-IP families silently accepting destination-local.
func TestValidateDestinationLocalFamilies(t *testing.T) {
	for _, fam := range []TableFamily{FamilyIP, FamilyIP6, FamilyInet} {
		t.Run("accept_"+fam.String(), func(t *testing.T) {
			tbl := Table{
				Name:   "ze_intercept",
				Family: fam,
				Chains: []Chain{{
					Name:   "prerouting",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   HookPrerouting,
					Policy: PolicyAccept,
					Terms: []Term{{
						Name:    "skip-local",
						Matches: []Match{MatchDestinationLocal{}},
						Actions: []Action{Accept{}},
					}},
				}},
			}
			if err := ValidateTables([]Table{tbl}); err != nil {
				t.Fatalf("family %s: unexpected error: %v", fam, err)
			}
		})
	}

	for _, fam := range []TableFamily{FamilyBridge, FamilyARP, FamilyNetdev} {
		t.Run("refuse_"+fam.String(), func(t *testing.T) {
			hook := HookForward
			if fam == FamilyARP {
				hook = HookInput
			}
			if fam == FamilyNetdev {
				hook = HookIngress
			}
			tbl := Table{
				Name:   "ze_intercept",
				Family: fam,
				Chains: []Chain{{
					Name:   "c",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   hook,
					Policy: PolicyAccept,
					Terms: []Term{{
						Name:    "skip-local",
						Matches: []Match{MatchDestinationLocal{}},
						Actions: []Action{Accept{}},
					}},
				}},
			}
			err := ValidateTables([]Table{tbl})
			if err == nil {
				t.Fatalf("family %s: expected refusal, got nil", fam)
			}
			var opErr *opererr.Error
			if !errors.As(err, &opErr) {
				t.Fatalf("family %s: expected *opererr.Error, got %T (%v)", fam, err, err)
			}
			msg := opErr.Error()
			for _, want := range []string{"intercept", "destination-local", fam.String()} {
				if !strings.Contains(msg, want) {
					t.Errorf("family %s: error %q missing %q", fam, msg, want)
				}
			}
			if strings.Contains(msg, "ze_intercept") {
				t.Errorf("family %s: error %q leaked kernel prefix ze_intercept", fam, msg)
			}
		})
	}
}

// VALIDATES: AC-1, AC-2 -- MatchFIBType allows local/unicast/broadcast/multicast/
// anycast on ip, ip6, and inet; allows blackhole/unreachable/prohibit on family
// ip6 and IPv6-only family inet terms; refuses blackhole/unreachable/prohibit on
// family ip and IPv4-capable family inet terms with *opererr.Error; and refuses
// bridge/arp/netdev tables and malformed Side/Types values.
// PREVENTS: silent IPv4 discard-type non-matching (violating exact-or-reject)
// or valid IPv6 discard-type filters being rejected.
func TestFIBInetAndGeneralFIBMatch(t *testing.T) {
	const commonTypes = FIBTypeLocal | FIBTypeUnicast | FIBTypeBroadcast | FIBTypeMulticast | FIBTypeAnycast

	t.Run("common types accepted across ip, ip6, and inet", func(t *testing.T) {
		for _, fam := range []TableFamily{FamilyIP, FamilyIP6, FamilyInet} {
			for _, side := range []FIBSide{FIBSideSrc, FIBSideDst} {
				for _, inv := range []bool{false, true} {
					tbl := Table{
						Name:   "ze_intercept",
						Family: fam,
						Chains: []Chain{{
							Name:   "prerouting",
							IsBase: true,
							Type:   ChainFilter,
							Hook:   HookPrerouting,
							Policy: PolicyAccept,
							Terms: []Term{{
								Name:    "fib-common",
								Matches: []Match{MatchFIBType{Side: side, Types: commonTypes, Invert: inv}},
								Actions: []Action{Accept{}},
							}},
						}},
					}
					if err := ValidateTables([]Table{tbl}); err != nil {
						t.Fatalf("family=%s side=%s invert=%v: unexpected error: %v", fam, side, inv, err)
					}
				}
			}
		}
	})

	t.Run("discard types accepted in family ip6", func(t *testing.T) {
		for _, mask := range []FIBTypeMask{FIBTypeBlackhole, FIBTypeUnreachable, FIBTypeProhibit, FIBTypeIPv6Only, FIBTypeAll} {
			tbl := Table{
				Name:   "ze_filter6",
				Family: FamilyIP6,
				Chains: []Chain{{
					Name:   "prerouting",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   HookPrerouting,
					Policy: PolicyAccept,
					Terms: []Term{{
						Name:    "drop-discard",
						Matches: []Match{MatchFIBType{Side: FIBSideSrc, Types: mask}},
						Actions: []Action{Drop{}},
					}},
				}},
			}
			if err := ValidateTables([]Table{tbl}); err != nil {
				t.Fatalf("mask=%s: unexpected error: %v", mask, err)
			}
		}
	})

	t.Run("discard types accepted on IPv6-only family inet terms", func(t *testing.T) {
		ipv6Cases := []struct {
			name    string
			sets    []Set
			nfproto TableFamily
			matches []Match
			actions []Action
		}{
			{
				name:    "NFProto FamilyIP6",
				nfproto: FamilyIP6,
				matches: []Match{MatchFIBType{Side: FIBSideSrc, Types: FIBTypeBlackhole}},
				actions: []Action{Drop{}},
			},
			{
				name: "IPv6 MatchSourceAddress",
				matches: []Match{
					MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")}},
					MatchFIBType{Side: FIBSideSrc, Types: FIBTypeBlackhole},
				},
				actions: []Action{Drop{}},
			},
			{
				name: "IPv6 MatchDestinationAddress",
				matches: []Match{
					MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")}},
					MatchFIBType{Side: FIBSideDst, Types: FIBTypeUnreachable},
				},
				actions: []Action{Drop{}},
			},
			{
				name: "IPv6 MatchInSet",
				sets: []Set{{Name: "pg6_nets", Type: SetTypeIPv6, Flags: SetFlagInterval}},
				matches: []Match{
					MatchInSet{SetName: "pg6_nets", MatchField: SetFieldSourceAddr},
					MatchFIBType{Side: FIBSideSrc, Types: FIBTypeProhibit},
				},
				actions: []Action{Drop{}},
			},
			{
				name: "IPv6 pair MatchInSet",
				sets: []Set{{Name: "pg2v6_pairs", Type: SetTypeIPv6Pair, Flags: SetFlagInterval}},
				matches: []Match{
					MatchInSet{SetName: "pg2v6_pairs", MatchField: SetFieldSrcDstAddr},
					MatchFIBType{Side: FIBSideSrc, Types: FIBTypeIPv6Only},
				},
				actions: []Action{Drop{}},
			},
			{
				name: "MatchICMPv6Type",
				matches: []Match{
					MatchICMPv6Type{Type: 128},
					MatchFIBType{Side: FIBSideSrc, Types: FIBTypeBlackhole},
				},
				actions: []Action{Drop{}},
			},
			{
				name: "MatchHopLimit",
				matches: []Match{
					MatchHopLimit{Value: 255},
					MatchFIBType{Side: FIBSideSrc, Types: FIBTypeUnreachable},
				},
				actions: []Action{Drop{}},
			},
			{
				name: "MatchIPv6HopLimitBelow",
				matches: []Match{
					MatchIPv6HopLimitBelow{Floor: 255},
					MatchFIBType{Side: FIBSideSrc, Types: FIBTypeProhibit},
				},
				actions: []Action{Drop{}},
			},
			{
				name: "MatchNDTargetAddress",
				matches: []Match{
					MatchNDTargetAddress{Addr: netip.MustParseAddr("2001:db8::1")},
					MatchFIBType{Side: FIBSideSrc, Types: FIBTypeBlackhole},
				},
				actions: []Action{Drop{}},
			},
			{
				name: "MatchProtocol icmpv6",
				matches: []Match{
					MatchProtocol{Protocol: traceProtoICMPv6},
					MatchFIBType{Side: FIBSideSrc, Types: FIBTypeUnreachable},
				},
				actions: []Action{Drop{}},
			},
			{
				name: "IPv6 TProxy action",
				matches: []Match{
					MatchProtocol{Protocol: traceProtoTCP},
					MatchFIBType{Side: FIBSideDst, Types: FIBTypeProhibit},
				},
				actions: []Action{TProxy{Address: netip.MustParseAddr("::1"), Port: 12345}, Accept{}},
			},
		}

		for _, tc := range ipv6Cases {
			t.Run(tc.name, func(t *testing.T) {
				tbl := Table{
					Name:   "ze_inet_v6",
					Family: FamilyInet,
					Sets:   tc.sets,
					Chains: []Chain{{
						Name:   "prerouting",
						IsBase: true,
						Type:   ChainFilter,
						Hook:   HookPrerouting,
						Policy: PolicyAccept,
						Terms: []Term{{
							Name:    "v6-discard",
							NFProto: tc.nfproto,
							Matches: tc.matches,
							Actions: tc.actions,
						}},
					}},
				}
				if err := ValidateTables([]Table{tbl}); err != nil {
					t.Fatalf("expected IPv6-only inet term to pass, got: %v", err)
				}
			})
		}
	})

	t.Run("discard types refused on IPv4-capable terms with opererr", func(t *testing.T) {
		refusalCases := []struct {
			name       string
			family     TableFamily
			nfproto    TableFamily
			sets       []Set
			matches    []Match
			wantOffend string
			wantFamily string
		}{
			{
				name:       "family ip blackhole",
				family:     FamilyIP,
				matches:    []Match{MatchFIBType{Side: FIBSideSrc, Types: FIBTypeBlackhole}},
				wantOffend: "blackhole",
				wantFamily: "ip",
			},
			{
				name:       "family ip unreachable and prohibit",
				family:     FamilyIP,
				matches:    []Match{MatchFIBType{Side: FIBSideDst, Types: FIBTypeLocal | FIBTypeUnreachable | FIBTypeProhibit}},
				wantOffend: "unreachable,prohibit",
				wantFamily: "ip",
			},
			{
				name:       "family inet unrestricted blackhole",
				family:     FamilyInet,
				matches:    []Match{MatchFIBType{Side: FIBSideSrc, Types: FIBTypeBlackhole}},
				wantOffend: "blackhole",
				wantFamily: "inet",
			},
			{
				name:       "family inet with IPv4 address match",
				family:     FamilyInet,
				matches:    []Match{MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}, MatchFIBType{Side: FIBSideSrc, Types: FIBTypeUnreachable}},
				wantOffend: "unreachable",
				wantFamily: "inet",
			},
			{
				name:       "family inet with IPv4 set",
				family:     FamilyInet,
				sets:       []Set{{Name: "pg4_nets", Type: SetTypeIPv4, Flags: SetFlagInterval}},
				matches:    []Match{MatchInSet{SetName: "pg4_nets", MatchField: SetFieldSourceAddr}, MatchFIBType{Side: FIBSideSrc, Types: FIBTypeProhibit}},
				wantOffend: "prohibit",
				wantFamily: "inet",
			},
			{
				name:       "family inet pinned to FamilyIP",
				family:     FamilyInet,
				nfproto:    FamilyIP,
				matches:    []Match{MatchFIBType{Side: FIBSideSrc, Types: FIBTypeIPv6Only}},
				wantOffend: "blackhole,unreachable,prohibit",
				wantFamily: "inet",
			},
		}

		for _, tc := range refusalCases {
			t.Run(tc.name, func(t *testing.T) {
				tbl := Table{
					Name:   "ze_edge",
					Family: tc.family,
					Sets:   tc.sets,
					Chains: []Chain{{
						Name:   "prerouting",
						IsBase: true,
						Type:   ChainFilter,
						Hook:   HookPrerouting,
						Policy: PolicyAccept,
						Terms: []Term{{
							Name:    "bad-discard",
							NFProto: tc.nfproto,
							Matches: tc.matches,
							Actions: []Action{Drop{}},
						}},
					}},
				}
				err := ValidateTables([]Table{tbl})
				if err == nil {
					t.Fatal("expected refusal, got nil")
				}
				var opErr *opererr.Error
				if !errors.As(err, &opErr) {
					t.Fatalf("expected *opererr.Error, got %T (%v)", err, err)
				}
				msg := opErr.Error()
				for _, want := range []string{
					"edge",
					"prerouting",
					"bad-discard",
					tc.wantOffend,
					tc.wantFamily,
					"inet_dev_addr_type",
					"RT_TABLE_LOCAL",
					"family ip6",
				} {
					if !strings.Contains(msg, want) {
						t.Errorf("error %q missing %q", msg, want)
					}
				}
				if strings.Contains(msg, "ze_edge") {
					t.Errorf("error %q leaked kernel prefix ze_edge", msg)
				}
			})
		}
	})

	t.Run("mixed address-group in family inet refuses discard types on v4 twin", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"mixed": map[string]any{
					"cidr": []any{"192.0.2.0/24", "2001:db8::/32"},
				},
			},
		})
		const cfg = `{"firewall":{"table":{"edge":{"family":"inet","chain":{"prerouting":{` +
			`"type":"filter","hook":"prerouting","priority":"-150","policy":"accept",` +
			`"term":{"drop-bh":{"when":{"source-address":"@mixed","fib":{"lookup":"source-address","type":"blackhole"}},"then":{"drop":""}}}}}}}}}`
		tables, err := ParseFirewallConfig(cfg, groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig: %v", err)
		}
		err = ValidateTables(tables)
		if err == nil {
			t.Fatal("expected ValidateTables to refuse mixed-group IPv4 twin with blackhole")
		}
		var opErr *opererr.Error
		if !errors.As(err, &opErr) {
			t.Fatalf("expected *opererr.Error, got %T (%v)", err, err)
		}
		if !strings.Contains(opErr.Error(), "blackhole") {
			t.Errorf("error %q missing blackhole", opErr.Error())
		}
	})

	t.Run("IPv6-only address literal in family inet accepts discard types end-to-end", func(t *testing.T) {
		const cfg = `{"firewall":{"table":{"edge":{"family":"inet","chain":{"prerouting":{` +
			`"type":"filter","hook":"prerouting","priority":"-150","policy":"accept",` +
			`"term":{"drop-bh6":{"when":{"source-address":"2001:db8::/32","fib":{"lookup":"source-address","type":["blackhole","unreachable","prohibit"]}},"then":{"drop":""}}}}}}}}}`
		tables, err := ParseFirewallConfig(cfg, policygroup.FromSection(map[string]any{}))
		if err != nil {
			t.Fatalf("ParseFirewallConfig: %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
	})

	t.Run("non-IP families and malformed MatchFIBType refused", func(t *testing.T) {
		badCases := []struct {
			name   string
			family TableFamily
			hook   ChainHook
			match  MatchFIBType
			want   string
		}{
			{"bridge", FamilyBridge, HookForward, MatchFIBType{Side: FIBSideSrc, Types: FIBTypeLocal}, "bridge"},
			{"arp", FamilyARP, HookInput, MatchFIBType{Side: FIBSideSrc, Types: FIBTypeLocal}, "arp"},
			{"netdev", FamilyNetdev, HookIngress, MatchFIBType{Side: FIBSideSrc, Types: FIBTypeLocal}, "netdev"},
			{"unspecified side", FamilyInet, HookPrerouting, MatchFIBType{Side: FIBSideUnspecified, Types: FIBTypeLocal}, "source-address or destination-address"},
			{"empty types", FamilyInet, HookPrerouting, MatchFIBType{Side: FIBSideDst, Types: 0}, "at least one route type"},
			{"unknown type bit", FamilyInet, HookPrerouting, MatchFIBType{Side: FIBSideDst, Types: FIBTypeMask(1 << 12)}, "unsupported route-type bits"},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				tbl := Table{
					Name:   "ze_bad",
					Family: tc.family,
					Chains: []Chain{{
						Name:   "c",
						IsBase: true,
						Type:   ChainFilter,
						Hook:   tc.hook,
						Policy: PolicyAccept,
						Terms: []Term{{
							Name:    "t",
							Matches: []Match{tc.match},
							Actions: []Action{Accept{}},
						}},
					}},
				}
				err := ValidateTables([]Table{tbl})
				if err == nil {
					t.Fatal("expected refusal, got nil")
				}
				var opErr *opererr.Error
				if !errors.As(err, &opErr) {
					t.Fatalf("expected *opererr.Error, got %T (%v)", err, err)
				}
				if !strings.Contains(opErr.Error(), tc.want) {
					t.Errorf("error %q missing %q", opErr.Error(), tc.want)
				}
			})
		}
	})
}
