// Design: docs/architecture/core-design.md -- multi-prefix UPDATE splitting and statement dry-run tracing in reactor
// Related: filter_library.go -- evaluateGroupedLibraryChain, runLibraryChain
// Related: filter_ordered.go -- runIngressPolicyChainMeta, runEgressPolicyChainASN4ForPeer
// Related: policy_dryrun_library.go -- traceLibraryChain, renderDryRunSplitGroups
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.6 ATOMIC_AGGREGATE and Section 9.1.3 subset retirement

package reactor

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/family"
)

func encodeIPv4CIDRs(prefixes ...netip.Prefix) []byte {
	var out []byte
	for _, p := range prefixes {
		addr := p.Addr().As4()
		octets := (p.Bits() + 7) / 8
		out = append(out, byte(p.Bits()))
		out = append(out, addr[:octets]...)
	}
	return out
}

func encodeIPv6CIDRs(prefixes ...netip.Prefix) []byte {
	var out []byte
	for _, p := range prefixes {
		addr := p.Addr().As16()
		octets := (p.Bits() + 7) / 8
		out = append(out, byte(p.Bits()))
		out = append(out, addr[:octets]...)
	}
	return out
}

func buildIPv6MPReachAttr(nextHop netip.Addr, prefixes ...netip.Prefix) []byte {
	nh := nextHop.As16()
	nlri := encodeIPv6CIDRs(prefixes...)
	val := make([]byte, 0, 5+len(nh)+len(nlri))
	val = binary.BigEndian.AppendUint16(val, uint16(family.AFIIPv6))
	val = append(val, byte(family.SAFIUnicast), byte(len(nh)))
	val = append(val, nh[:]...)
	val = append(val, 0) // reserved
	val = append(val, nlri...)
	return stmtTestAttr(0x80, attribute.AttrMPReachNLRI, val)
}

func decodeIPv4Prefixes(t *testing.T, body []byte) []string {
	t.Helper()
	wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
	raw, err := wu.NLRI()
	require.NoError(t, err)
	cursor := wireu.NewCIDRCursor(raw, false)
	var out []string
	for {
		_, cidr, _, more := cursor.Next()
		if !more {
			break
		}
		bits := int(cidr[0])
		var addr [4]byte
		copy(addr[:], cidr[1:])
		out = append(out, netip.PrefixFrom(netip.AddrFrom4(addr), bits).String())
	}
	require.False(t, cursor.Bad())
	return out
}

func decodeIPv4Withdrawn(t *testing.T, body []byte) []string {
	t.Helper()
	wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
	raw, err := wu.Withdrawn()
	require.NoError(t, err)
	cursor := wireu.NewCIDRCursor(raw, false)
	var out []string
	for {
		_, cidr, _, more := cursor.Next()
		if !more {
			break
		}
		bits := int(cidr[0])
		var addr [4]byte
		copy(addr[:], cidr[1:])
		out = append(out, netip.PrefixFrom(netip.AddrFrom4(addr), bits).String())
	}
	require.False(t, cursor.Bad())
	return out
}

func decodeIPv6MPReachPrefixes(t *testing.T, body []byte) []string {
	t.Helper()
	wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
	mp, err := wu.MPReach()
	require.NoError(t, err)
	require.NotNil(t, mp)
	cursor := wireu.NewCIDRCursor(mp.NLRIBytes(), false)
	var out []string
	for {
		_, cidr, _, more := cursor.Next()
		if !more {
			break
		}
		bits := int(cidr[0])
		var addr [16]byte
		copy(addr[:], cidr[1:])
		out = append(out, netip.PrefixFrom(netip.AddrFrom16(addr), bits).String())
	}
	require.False(t, cursor.Bad())
	return out
}

func decodeLocalPref(t *testing.T, body []byte) (uint32, bool) {
	t.Helper()
	u, err := message.UnpackUpdate(body)
	require.NoError(t, err)
	iter := attribute.NewAttrIterator(u.PathAttributes)
	for {
		code, _, val, ok := iter.Next()
		if !ok {
			break
		}
		if code == attribute.AttrLocalPref {
			require.Len(t, val, 4)
			return binary.BigEndian.Uint32(val), true
		}
	}
	return 0, false
}

func decodeCommunities(t *testing.T, body []byte) []attribute.Community {
	t.Helper()
	u, err := message.UnpackUpdate(body)
	require.NoError(t, err)
	iter := attribute.NewAttrIterator(u.PathAttributes)
	for {
		code, _, val, ok := iter.Next()
		if !ok {
			break
		}
		if code == attribute.AttrCommunity {
			var out []attribute.Community
			for i := 0; i+4 <= len(val); i += 4 {
				out = append(out, attribute.Community(binary.BigEndian.Uint32(val[i:i+4])))
			}
			return out
		}
	}
	return nil
}

func testCommunity(asn, value uint16) attribute.Community {
	return attribute.Community(uint32(asn)<<16 | uint32(value))
}

const stmtSplitTestImport = "reactor-statement-split-test import"

func init() {
	fields := []routepolicy.Field{
		routepolicy.FieldPrefix,
		routepolicy.FieldFamily,
		routepolicy.FieldLocalPreference,
		routepolicy.FieldMED,
		routepolicy.FieldOrigin,
		routepolicy.FieldNextHop,
		routepolicy.FieldASPath,
		routepolicy.FieldCommunity,
		routepolicy.FieldLargeCommunity,
		routepolicy.FieldExtendedCommunity,
		routepolicy.FieldAIGP,
	}
	routepolicy.MustRegisterAttachment("bgp", stmtSplitTestImport, fields, fields)
}

func compileStatementImportPolicy(
	t testing.TB,
	instances []routepolicy.Instance,
	members []policychain.Member,
) filterapi.Policy {
	t.Helper()
	reg, err := routepolicy.NewRegistry(instances...)
	require.NoError(t, err)
	chain, err := policychain.Compile(stmtSplitTestImport, reg, members, routepolicy.FinalReject, policychain.Bases{LocalPreference: 100})
	require.NoError(t, err)
	refs := make([]routepolicy.Ref, len(members))
	for i, m := range members {
		if m.Plugin == "" {
			refs[i] = routepolicy.Ref{Name: m.Name}
		} else {
			refs[i] = routepolicy.Ref{Name: m.Plugin + ":" + m.Name}
		}
	}
	return mustPolicy(t, refs, routepolicy.FinalReject).WithLibrary(chain)
}

func ac1ImportStatementInstance() routepolicy.Instance {
	return routepolicy.Instance{
		Name: "ISP1-IN",
		Type: routepolicy.StatementFilterType,
		Config: map[string]any{
			configorder.OrderKey("rule"): []string{"default-route", "regional"},
			"rule": map[string]any{
				"default-route": map[string]any{
					"when": map[string]any{
						"prefix": map[string]any{"0.0.0.0/0": map[string]any{}},
					},
					"set": map[string]any{
						"local-preference": "200",
					},
					"action": "accept",
				},
				"regional": map[string]any{
					"when": map[string]any{
						"prefix": map[string]any{"198.51.100.0/22": map[string]any{"le": "24"}},
					},
					"set": map[string]any{
						"local-preference": "150",
						"community-add":    []any{"65001:100"},
					},
					"action": "accept",
				},
			},
			"default": "deny",
		},
	}
}

// TestReactorMultiPrefixUpdateSplitsByRuleOutcome verifies AC-2 and Risk R-2
// across five packed-UPDATE scenarios:
//  1. Packed IPv4 UPDATE (0.0.0.0/0, 198.51.100.0/24, 203.0.113.0/24) splits
//     into 2 rewritten UPDATEs with exact decoded attributes/prefixes plus
//     deniedPayload carrying 203.0.113.0/24.
//  2. Packed IPv6 MP_REACH_NLRI UPDATE (::/0, 2001:db8:1::/48, 2001:db8:2::/48)
//     splits into 2 IPv6 MP_REACH_NLRI UPDATEs plus deniedPayload.
//  3. Packed IPv4 UPDATE carrying both withdrawals (192.0.2.0/24) and splitting
//     announcements preserves withdrawals once (on group 0 only) while emitting
//     both announcement groups.
//  4. Packed UPDATE carrying ATOMIC_AGGREGATE preserves the marker on every
//     split group and retires only the denied prefix (never an accepted group).
//  5. Single-outcome multi-prefix UPDATE stays on the 1-payload fast path.
//
// VALIDATES: spec-policy-composable-statement-rules AC-2 and Risk R-2.
// PREVENTS: Dropped IPv6 prefixes, duplicated withdrawals, lost ATOMIC_AGGREGATE
// markers, or premature retirement of accepted split-group routes.
func TestReactorMultiPrefixUpdateSplitsByRuleOutcome(t *testing.T) {
	family.RegisterTestFamilies()
	r := New(&Config{})
	peerAddr := netip.MustParseAddr("192.0.2.2")

	t.Run("ipv4 packed update splits and extracts deniedPayload", func(t *testing.T) {
		impPolicy := compileStatementImportPolicy(t,
			[]routepolicy.Instance{ac1ImportStatementInstance()},
			[]policychain.Member{{Name: "ISP1-IN"}},
		)
		peer := &Peer{
			addrString: peerAddr.String(),
			settings: &PeerSettings{
				Name:         "isp1",
				Address:      peerAddr,
				LocalAS:      65000,
				PeerAS:       65001,
				ImportPolicy: impPolicy,
			},
		}
		nlri := encodeIPv4CIDRs(
			netip.MustParsePrefix("0.0.0.0/0"),
			netip.MustParsePrefix("198.51.100.0/24"),
			netip.MustParsePrefix("203.0.113.0/24"),
		)
		body := stmtTestIPv4Body(nlri, peerAddr, 65001)
		wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
		var meta map[string]any
		res := r.runIngressPolicyChainMeta(peer, peerAddr, nil, &meta, wu, body)

		require.True(t, res.accept)
		require.NotNil(t, res.modifiedPayload)
		require.Len(t, res.extraPayloads, 1)
		require.NotNil(t, res.deniedPayload)

		// Group 0: 0.0.0.0/0 with LP 200 and no community.
		require.Equal(t, []string{"0.0.0.0/0"}, decodeIPv4Prefixes(t, res.modifiedPayload))
		lp0, hasLP0 := decodeLocalPref(t, res.modifiedPayload)
		require.True(t, hasLP0)
		require.Equal(t, uint32(200), lp0)
		require.Empty(t, decodeCommunities(t, res.modifiedPayload))

		// Group 1: 198.51.100.0/24 with LP 150 and community 65001:100.
		require.Equal(t, []string{"198.51.100.0/24"}, decodeIPv4Prefixes(t, res.extraPayloads[0]))
		lp1, hasLP1 := decodeLocalPref(t, res.extraPayloads[0])
		require.True(t, hasLP1)
		require.Equal(t, uint32(150), lp1)
		require.Equal(t, []attribute.Community{testCommunity(65001, 100)}, decodeCommunities(t, res.extraPayloads[0]))

		// Denied payload: 203.0.113.0/24 with original pre-policy attributes.
		require.Equal(t, []string{"203.0.113.0/24"}, decodeIPv4Prefixes(t, res.deniedPayload))
		_, hasLPDenied := decodeLocalPref(t, res.deniedPayload)
		require.False(t, hasLPDenied)
	})

	t.Run("ipv6 mp_reach packed update splits and extracts deniedPayload", func(t *testing.T) {
		v6Stmt := routepolicy.Instance{
			Name: "ISP1-V6-IN",
			Type: routepolicy.StatementFilterType,
			Config: map[string]any{
				configorder.OrderKey("rule"): []string{"v6-default", "v6-regional"},
				"rule": map[string]any{
					"v6-default": map[string]any{
						"when": map[string]any{
							"prefix": map[string]any{"::/0": map[string]any{}},
						},
						"set":    map[string]any{"local-preference": "200"},
						"action": "accept",
					},
					"v6-regional": map[string]any{
						"when": map[string]any{
							"prefix": map[string]any{"2001:db8:1::/48": map[string]any{}},
						},
						"set":    map[string]any{"local-preference": "150"},
						"action": "accept",
					},
				},
				"default": "deny",
			},
		}
		impPolicy := compileStatementImportPolicy(t,
			[]routepolicy.Instance{v6Stmt},
			[]policychain.Member{{Name: "ISP1-V6-IN"}},
		)
		peer := &Peer{
			addrString: peerAddr.String(),
			settings: &PeerSettings{
				Name:         "isp1-v6",
				Address:      peerAddr,
				LocalAS:      65000,
				PeerAS:       65001,
				ImportPolicy: impPolicy,
			},
		}
		asPath := []byte{0x02, 0x01, 0, 0, 0xFD, 0xE9}
		attrs := make([]byte, 0, 128)
		attrs = append(attrs, buildIPv6MPReachAttr(
			netip.MustParseAddr("2001:db8::1"),
			netip.MustParsePrefix("::/0"),
			netip.MustParsePrefix("2001:db8:1::/48"),
			netip.MustParsePrefix("2001:db8:2::/48"),
		)...)
		attrs = append(attrs, stmtTestAttr(0x40, attribute.AttrOrigin, []byte{0x00})...)
		attrs = append(attrs, stmtTestAttr(0x40, attribute.AttrASPath, asPath)...)
		body := makeUpdateBody(nil, attrs, nil)
		wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
		var meta map[string]any
		res := r.runIngressPolicyChainMeta(peer, peerAddr, nil, &meta, wu, body)

		require.True(t, res.accept)
		require.NotNil(t, res.modifiedPayload)
		require.Len(t, res.extraPayloads, 1)
		require.NotNil(t, res.deniedPayload)

		require.Equal(t, []string{"::/0"}, decodeIPv6MPReachPrefixes(t, res.modifiedPayload))
		lp0, ok0 := decodeLocalPref(t, res.modifiedPayload)
		require.True(t, ok0)
		require.Equal(t, uint32(200), lp0)

		require.Equal(t, []string{"2001:db8:1::/48"}, decodeIPv6MPReachPrefixes(t, res.extraPayloads[0]))
		lp1, ok1 := decodeLocalPref(t, res.extraPayloads[0])
		require.True(t, ok1)
		require.Equal(t, uint32(150), lp1)

		require.Equal(t, []string{"2001:db8:2::/48"}, decodeIPv6MPReachPrefixes(t, res.deniedPayload))
	})

	t.Run("mixed withdrawals and splitting announcements preserve withdrawals once", func(t *testing.T) {
		impPolicy := compileStatementImportPolicy(t,
			[]routepolicy.Instance{ac1ImportStatementInstance()},
			[]policychain.Member{{Name: "ISP1-IN"}},
		)
		peer := &Peer{
			addrString: peerAddr.String(),
			settings: &PeerSettings{
				Name:         "isp1-mixed",
				Address:      peerAddr,
				LocalAS:      65000,
				PeerAS:       65001,
				ImportPolicy: impPolicy,
			},
		}
		withdrawn := encodeIPv4CIDRs(netip.MustParsePrefix("192.0.2.0/24"))
		nlri := encodeIPv4CIDRs(
			netip.MustParsePrefix("0.0.0.0/0"),
			netip.MustParsePrefix("198.51.100.0/24"),
		)
		nh := peerAddr.As4()
		asPath := []byte{0x02, 0x01, 0, 0, 0xFD, 0xE9}
		attrs := append(stmtTestAttr(0x40, attribute.AttrOrigin, []byte{0}), stmtTestAttr(0x40, attribute.AttrASPath, asPath)...)
		attrs = append(attrs, stmtTestAttr(0x40, attribute.AttrNextHop, nh[:])...)
		body := makeUpdateBody(withdrawn, attrs, nlri)
		wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
		var meta map[string]any
		res := r.runIngressPolicyChainMeta(peer, peerAddr, nil, &meta, wu, body)

		require.True(t, res.accept)
		require.NotNil(t, res.modifiedPayload)
		require.Len(t, res.extraPayloads, 1)
		require.Nil(t, res.deniedPayload)

		// Withdrawal travels on group 0 ONLY, never duplicated on group 1.
		require.Equal(t, []string{"192.0.2.0/24"}, decodeIPv4Withdrawn(t, res.modifiedPayload))
		require.Equal(t, []string{"0.0.0.0/0"}, decodeIPv4Prefixes(t, res.modifiedPayload))
		require.Empty(t, decodeIPv4Withdrawn(t, res.extraPayloads[0]))
		require.Equal(t, []string{"198.51.100.0/24"}, decodeIPv4Prefixes(t, res.extraPayloads[0]))
	})

	t.Run("atomic aggregate preserved across split groups and retires only denied prefix", func(t *testing.T) {
		impPolicy := compileStatementImportPolicy(t,
			[]routepolicy.Instance{ac1ImportStatementInstance()},
			[]policychain.Member{{Name: "ISP1-IN"}},
		)
		peer := &Peer{
			addrString: peerAddr.String(),
			settings: &PeerSettings{
				Name:         "isp1-atomic",
				Address:      peerAddr,
				LocalAS:      65000,
				PeerAS:       65001,
				ImportPolicy: impPolicy,
			},
		}
		nlri := encodeIPv4CIDRs(
			netip.MustParsePrefix("0.0.0.0/0"),
			netip.MustParsePrefix("198.51.100.0/24"),
			netip.MustParsePrefix("203.0.113.0/24"),
		)
		atomicAttr := stmtTestAttr(0x40, attribute.AttrAtomicAggregate, nil)
		body := stmtTestIPv4Body(nlri, peerAddr, 65001, atomicAttr)
		wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
		var meta map[string]any
		res := r.runIngressPolicyChainMeta(peer, peerAddr, nil, &meta, wu, body)

		require.True(t, res.accept)
		require.NotNil(t, res.modifiedPayload)
		require.Len(t, res.extraPayloads, 1)
		// Both split groups preserve ATOMIC_AGGREGATE (RFC 4271 Section 5.1.6).
		u0, err := message.UnpackUpdate(res.modifiedPayload)
		require.NoError(t, err)
		marked0, err := atomicPolicyMarker(u0.PathAttributes)
		require.NoError(t, err)
		require.True(t, marked0)
		u1, err := message.UnpackUpdate(res.extraPayloads[0])
		require.NoError(t, err)
		marked1, err := atomicPolicyMarker(u1.PathAttributes)
		require.NoError(t, err)
		require.True(t, marked1)

		// Removals retire ONLY the omitted prefix (203.0.113.0/24), never 198.51.100.0/24!
		require.Len(t, res.removals, 1)
		require.Equal(t, []string{"203.0.113.0/24"}, decodeIPv4Withdrawn(t, res.removals[0]))
	})

	t.Run("single outcome multi-prefix stays on single payload fast path", func(t *testing.T) {
		impPolicy := compileStatementImportPolicy(t,
			[]routepolicy.Instance{ac1ImportStatementInstance()},
			[]policychain.Member{{Name: "ISP1-IN"}},
		)
		peer := &Peer{
			addrString: peerAddr.String(),
			settings: &PeerSettings{
				Name:         "isp1-same",
				Address:      peerAddr,
				LocalAS:      65000,
				PeerAS:       65001,
				ImportPolicy: impPolicy,
			},
		}
		nlri := encodeIPv4CIDRs(
			netip.MustParsePrefix("198.51.100.0/24"),
			netip.MustParsePrefix("198.51.101.0/24"),
		)
		body := stmtTestIPv4Body(nlri, peerAddr, 65001)
		wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
		var meta map[string]any
		res := r.runIngressPolicyChainMeta(peer, peerAddr, nil, &meta, wu, body)

		require.True(t, res.accept)
		require.NotNil(t, res.modifiedPayload)
		require.Empty(t, res.extraPayloads)
		require.Nil(t, res.deniedPayload)
		require.Equal(t, []string{"198.51.100.0/24", "198.51.101.0/24"}, decodeIPv4Prefixes(t, res.modifiedPayload))
	})

	t.Run("egress multi-prefix split produces extraGroups with per-group attributes", func(t *testing.T) {
		expStmt := routepolicy.Instance{
			Name: "ISP1-OUT",
			Type: routepolicy.StatementFilterType,
			Config: map[string]any{
				configorder.OrderKey("rule"): []string{"lan-a", "lan-b"},
				"rule": map[string]any{
					"lan-a": map[string]any{
						"when": map[string]any{
							"prefix": map[string]any{"198.51.100.0/24": map[string]any{}},
						},
						"set":    map[string]any{"community-add": []any{"65000:10"}},
						"action": "accept",
					},
					"lan-b": map[string]any{
						"when": map[string]any{
							"prefix": map[string]any{"198.51.101.0/24": map[string]any{}},
						},
						"set":    map[string]any{"community-add": []any{"65000:20"}},
						"action": "accept",
					},
				},
				"default": "deny",
			},
		}
		expPolicy := compileStatementExportPolicy(t,
			[]routepolicy.Instance{expStmt},
			[]policychain.Member{{Name: "ISP1-OUT"}, {Name: policychain.BuiltinNextHopAuto, AutoDefault: true}},
			routepolicy.FinalReject,
		)
		nlri := encodeIPv4CIDRs(
			netip.MustParsePrefix("198.51.100.0/24"),
			netip.MustParsePrefix("198.51.101.0/24"),
		)
		body := stmtTestIPv4Body(nlri, netip.MustParseAddr("192.0.2.10"), 65000)
		wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
		session := policyview.ExportSession(
			filterapi.PeerFilterInfo{Address: peerAddr, PeerAS: 65001, LocalAS: 65000},
			filterapi.PeerFilterInfo{}, false, filterapi.ExportExplicit,
		)
		out := r.runEgressPolicyChainASN4ForPeer(nil, expPolicy, peerAddr.String(), 65001, 65000, false, &session, wu, true)

		require.True(t, out.accept)
		require.NotNil(t, out.wireOverride)
		require.Len(t, out.extraGroups, 1)
		require.Equal(t, policychain.NextHopModeAuto, out.nextHop.Mode)
		require.Equal(t, policychain.NextHopModeAuto, out.extraGroups[0].nextHop.Mode)
		require.Equal(t, []string{"198.51.100.0/24"}, decodeIPv4Prefixes(t, out.wireOverride.Payload()))
		require.Equal(t, []attribute.Community{testCommunity(65000, 10)}, decodeCommunities(t, out.wireOverride.Payload()))
		require.Equal(t, []string{"198.51.101.0/24"}, decodeIPv4Prefixes(t, out.extraGroups[0].wireOverride.Payload()))
		require.Equal(t, []attribute.Community{testCommunity(65000, 20)}, decodeCommunities(t, out.extraGroups[0].wireOverride.Payload()))
	})
}

// TestPolicyDryRunStatementRuleTracesAndSplitGroups proves AC-11: show policy
// test returns per-rule traces (statement, rule, matched, action, delta,
// prefix) and split group outcomes for a multi-prefix UPDATE without mutating
// live RIB or session state.
//
// VALIDATES: spec-policy-composable-statement-rules AC-11.
// PREVENTS: Missing per-rule traces or missing split-group details in show policy test.
func TestPolicyDryRunStatementRuleTracesAndSplitGroups(t *testing.T) {
	family.RegisterTestFamilies()
	r := New(&Config{})
	peerAddr := netip.MustParseAddr("192.0.2.2")
	impPolicy := compileStatementImportPolicy(t,
		[]routepolicy.Instance{ac1ImportStatementInstance()},
		[]policychain.Member{{Name: "ISP1-IN"}},
	)
	settings := &PeerSettings{
		Name:         "isp1",
		Address:      peerAddr,
		LocalAS:      65000,
		PeerAS:       65001,
		ImportPolicy: impPolicy,
	}
	peer := &Peer{
		addrString:  peerAddr.String(),
		sourceOwner: 77,
		settings:    settings,
	}
	r.peers[settings.PeerKey()] = peer

	nlri := encodeIPv4CIDRs(
		netip.MustParsePrefix("0.0.0.0/0"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
	)
	body := stmtTestIPv4Body(nlri, peerAddr, 65001)

	result, err := (&reactorAPIAdapter{r: r}).PolicyDryRun(peer.sourceOwner, directionImport, "", body, true, "")
	require.NoError(t, err)
	require.Equal(t, dryRunActionModify, result.Action)
	require.Len(t, result.Trace, 1)
	require.Equal(t, "ISP1-IN", result.Trace[0].Filter)
	require.NotEmpty(t, result.Trace[0].Rules)

	// Verify per-rule trace captures each prefix's rule path.
	wantMatches := map[string]plugin.PolicyRuleTrace{
		"0.0.0.0/0":       {Statement: "ISP1-IN", Rule: "default-route", Matched: true, Action: "accept", Delta: "local-preference 200", Prefix: "0.0.0.0/0"},
		"198.51.100.0/24": {Statement: "ISP1-IN", Rule: "regional", Matched: true, Action: "accept", Delta: "local-preference 150 community add 65001:100", Prefix: "198.51.100.0/24"},
		"203.0.113.0/24":  {Statement: "ISP1-IN", Rule: "default", Matched: true, Action: "deny", Prefix: "203.0.113.0/24"},
	}
	for pfx, want := range wantMatches {
		require.Contains(t, result.Trace[0].Rules, want, "missing rule trace for %s", pfx)
	}

	// Verify split groups include both accepted groups and the denied group.
	require.Len(t, result.Groups, 3)
	require.Equal(t, []string{"0.0.0.0/0"}, result.Groups[0].Prefixes)
	require.Equal(t, dryRunActionModify, result.Groups[0].Verdict)
	require.Contains(t, result.Groups[0].TextAfter, "local-preference 200")
	require.Equal(t, []string{"198.51.100.0/24"}, result.Groups[1].Prefixes)
	require.Equal(t, dryRunActionModify, result.Groups[1].Verdict)
	require.Contains(t, result.Groups[1].TextAfter, "local-preference 150")
	require.Contains(t, result.Groups[1].TextAfter, "65001:100")
	require.Equal(t, []string{"203.0.113.0/24"}, result.Groups[2].Prefixes)
	require.Equal(t, "deny", result.Groups[2].Verdict)
}
