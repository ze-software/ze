package role

import (
	"bytes"
	"encoding/binary"
	"log/slog"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// buildTestAttrs creates raw attributes with ORIGIN + optional OTC.
func buildTestAttrs(otcASN uint32) []byte {
	// ORIGIN attribute: flags=0x40, type=1, len=1, value=0 (IGP)
	attrs := []byte{0x40, 0x01, 0x01, 0x00}
	if otcASN > 0 {
		otc := buildOTCAttr(otcASN)
		attrs = append(attrs, otc[:]...)
	}
	return attrs
}

// buildMultiAttrWithOTC builds ORIGIN + AS_PATH + NEXT_HOP + OTC to test OTC not being first.
func buildMultiAttrWithOTC(otcASN uint32) []byte {
	// ORIGIN: flags=0x40 type=1 len=1 val=0
	attrs := []byte{0x40, 0x01, 0x01, 0x00}
	// AS_PATH (empty) + NEXT_HOP 10.0.0.1
	attrs = append(attrs, 0x40, 0x02, 0x00, 0x40, 0x03, 0x04, 10, 0, 0, 1)
	// OTC
	otc := buildOTCAttr(otcASN)
	attrs = append(attrs, otc[:]...)
	return attrs
}

// buildTestPayload creates a minimal UPDATE payload with given attrs.
// Format: withdrawnLen(2) + withdrawn + attrLen(2) + attrs + nlri.
func buildTestPayload(attrs, nlri []byte) []byte {
	payload := make([]byte, 2+2+len(attrs)+len(nlri))
	// withdrawnLen = 0
	binary.BigEndian.PutUint16(payload[0:2], 0)
	// attrLen
	binary.BigEndian.PutUint16(payload[2:4], uint16(len(attrs)))
	copy(payload[4:], attrs)
	copy(payload[4+len(attrs):], nlri)
	return payload
}

// --- findOTC tests ---

func TestFindOTC(t *testing.T) {
	tests := []struct {
		name          string
		attrs         []byte
		wantASN       uint32
		wantFound     bool
		wantMalformed bool
	}{
		// Basic cases
		{"no_otc", buildTestAttrs(0), 0, false, false},
		{"otc_present", buildTestAttrs(65001), 65001, true, false},
		{"empty_attrs", nil, 0, false, false},
		{"zero_length_attrs", []byte{}, 0, false, false},

		// OTC position: not first attribute
		{"otc_after_multiple_attrs", buildMultiAttrWithOTC(65001), 65001, true, false},

		// OTC only (no preceding attributes)
		{"otc_only", func() []byte {
			otc := buildOTCAttr(65001)
			return otc[:]
		}(), 65001, true, false},

		// Malformed OTC: wrong lengths
		{"malformed_len_0", []byte{0xC0, 35, 0}, 0, false, true},
		{"malformed_len_1", []byte{0xC0, 35, 1, 0x00}, 0, false, true},
		{"malformed_len_2", []byte{0xC0, 35, 2, 0x00, 0x01}, 0, false, true},
		{"malformed_len_3", []byte{0xC0, 35, 3, 0x00, 0x01, 0x02}, 0, false, true},
		{"malformed_len_5", []byte{0xC0, 35, 5, 0x00, 0x01, 0x02, 0x03, 0x04}, 0, false, true},

		// Malformed OTC after valid ORIGIN
		{"malformed_after_origin", []byte{
			0x40, 0x01, 0x01, 0x00, // ORIGIN
			0xC0, 35, 3, 0x00, 0x01, 0x02, // OTC len=3 (malformed)
		}, 0, false, true},

		// Truncated data: header present but value missing
		{"truncated_header_only", []byte{0xC0, 35}, 0, false, false},
		{"truncated_no_value", []byte{0xC0, 35, 4}, 0, false, false},
		{"truncated_partial_value", []byte{0xC0, 35, 4, 0x00, 0x01}, 0, false, false},

		// Extended length flag (bit 0x10 set)
		{"extended_length_otc", func() []byte {
			// flags=0xD0 (Optional+Transitive+ExtLen), type=35, len=0x0004, value
			buf := []byte{0xD0, 35, 0x00, 0x04, 0x00, 0x00, 0xFD, 0xE9} // ASN=65001
			return buf
		}(), 65001, true, false},

		// Extended length with wrong size
		{"extended_length_malformed", []byte{
			0xD0, 35, 0x00, 0x03, 0x00, 0x01, 0x02, // ExtLen OTC with len=3
		}, 0, false, true},

		// Non-OTC attribute with type code 35-adjacent (34, 36)
		{"attr_code_34_not_otc", []byte{0xC0, 34, 4, 0x00, 0x00, 0xFD, 0xE9}, 0, false, false},
		{"attr_code_36_not_otc", []byte{0xC0, 36, 4, 0x00, 0x00, 0xFD, 0xE9}, 0, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asn, found, malformed := findOTC(tt.attrs)
			assert.Equal(t, tt.wantASN, asn, "ASN mismatch")
			assert.Equal(t, tt.wantFound, found, "found mismatch")
			assert.Equal(t, tt.wantMalformed, malformed, "malformed mismatch")
		})
	}
}

// --- buildOTCAttr tests ---

func TestBuildOTCAttr(t *testing.T) {
	tests := []struct {
		name string
		asn  uint32
	}{
		{"typical", 65001},
		{"min_asn", 1},
		{"max_asn", 4294967295},
		{"zero_asn", 0},
		{"4byte_asn", 100000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			otc := buildOTCAttr(tt.asn)
			assert.Equal(t, byte(0xC0), otc[0], "flags: Optional+Transitive")
			assert.Equal(t, byte(35), otc[1], "type code: OTC")
			assert.Equal(t, byte(4), otc[2], "length: 4 bytes")
			asn := binary.BigEndian.Uint32(otc[3:])
			assert.Equal(t, tt.asn, asn, "ASN value round-trip")
		})
	}
}

// --- appendOTCToAttrs tests ---

func TestAppendOTCToAttrs(t *testing.T) {
	t.Run("appends_to_existing", func(t *testing.T) {
		orig := []byte{0x40, 0x01, 0x01, 0x00}
		result := appendOTCToAttrs(orig, 65001)
		assert.Len(t, result, len(orig)+otcWireLen)
		assert.Equal(t, orig, result[:len(orig)])
		asn, found, _ := findOTC(result)
		assert.True(t, found)
		assert.Equal(t, uint32(65001), asn)
	})

	t.Run("appends_to_empty", func(t *testing.T) {
		result := appendOTCToAttrs(nil, 42)
		assert.Len(t, result, otcWireLen)
		asn, found, _ := findOTC(result)
		assert.True(t, found)
		assert.Equal(t, uint32(42), asn)
	})

	t.Run("does_not_mutate_original", func(t *testing.T) {
		orig := []byte{0x40, 0x01, 0x01, 0x00}
		origCopy := make([]byte, len(orig))
		copy(origCopy, orig)
		_ = appendOTCToAttrs(orig, 65001)
		assert.Equal(t, origCopy, orig, "original slice must not be modified")
	})
}

// --- extractAttrsFromPayload tests ---

func TestExtractAttrsFromPayload(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
		wantLen int
		wantNil bool
	}{
		{"valid_with_attrs", buildTestPayload(buildTestAttrs(0), nil), 4, false},
		{"valid_with_otc", buildTestPayload(buildTestAttrs(65001), nil), 4 + otcWireLen, false},
		{"empty_attrs", buildTestPayload(nil, nil), 0, false},
		{"too_short", []byte{0x00}, 0, true},
		{"nil_payload", nil, 0, true},
		{"withdrawn_overflows", []byte{0x00, 0xFF, 0x00, 0x00}, 0, true},
		{"with_nlri", buildTestPayload(buildTestAttrs(0), []byte{24, 10, 0, 0}), 4, false},
		{"with_withdrawn", func() []byte {
			withdrawn := []byte{24, 10, 0, 0}
			attrs := buildTestAttrs(0)
			p := make([]byte, 2+len(withdrawn)+2+len(attrs))
			binary.BigEndian.PutUint16(p[0:2], uint16(len(withdrawn)))
			copy(p[2:], withdrawn)
			binary.BigEndian.PutUint16(p[2+len(withdrawn):], uint16(len(attrs)))
			copy(p[4+len(withdrawn):], attrs)
			return p
		}(), 4, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attrs := extractAttrsFromPayload(tt.payload)
			if tt.wantNil {
				assert.Nil(t, attrs)
			} else {
				require.NotNil(t, attrs)
				assert.Len(t, attrs, tt.wantLen)
			}
		})
	}
}

// --- checkOTCIngress comprehensive tests ---

func TestCheckOTCIngress(t *testing.T) {
	attrsNoOTC := buildTestAttrs(0)
	attrsOTC65001 := buildTestAttrs(65001)
	malformed := []byte{0x40, 0x01, 0x01, 0x00, 0xC0, 35, 3, 0x00, 0x01, 0x02}

	tests := []struct {
		name       string
		remoteRole string
		remoteASN  uint32
		attrs      []byte
		wantResult int
		wantStamp  uint32
	}{
		// Stamp: no OTC from Provider/Peer/RS
		{"stamp_from_provider", roleProvider, 65001, attrsNoOTC, otcAccept, 65001},
		{"stamp_from_peer", rolePeer, 65002, attrsNoOTC, otcAccept, 65002},
		{"stamp_from_rs", roleRS, 65003, attrsNoOTC, otcAccept, 65003},

		// No stamp: no OTC from Customer/RS-Client (legitimate, not upstream)
		// RFC requirement: RFC9234-5-3 negative -- a route without OTC from a Customer is not stamped; ingress stamping is scoped to Provider/Peer/RS.
		{"no_stamp_from_customer", roleCustomer, 65001, attrsNoOTC, otcAccept, 0},
		{"no_stamp_from_rs_client", roleRSClient, 65001, attrsNoOTC, otcAccept, 0},

		// Reject leak: OTC from Customer/RS-Client
		// RFC requirement: RFC9234-5-1 positive -- a route carrying OTC received from a Customer is a route leak and marked ineligible.
		{"reject_customer_with_otc", roleCustomer, 65001, attrsOTC65001, otcRejectLeak, 0},
		{"reject_rs_client_with_otc", roleRSClient, 65001, attrsOTC65001, otcRejectLeak, 0},

		// Peer OTC: match vs mismatch
		{"accept_peer_otc_matches", rolePeer, 65001, attrsOTC65001, otcAccept, 0},
		{"reject_peer_otc_wrong", rolePeer, 65002, attrsOTC65001, otcRejectLeak, 0},
		{"reject_peer_otc_zero_asn", rolePeer, 0, attrsOTC65001, otcRejectLeak, 0},

		// Provider/RS with OTC already: accept, no re-stamp
		// RFC requirement: RFC9234-5-1 negative -- a route carrying OTC received from a Provider is not a leak (the rule is scoped to Customer/RS-Client), so it stays eligible.
		// RFC requirement: RFC9234-5-12 negative -- a well-formed OTC (length 4) is accepted normally, never converted to a withdrawal.
		{"accept_provider_has_otc", roleProvider, 65001, attrsOTC65001, otcAccept, 0},
		{"accept_rs_has_otc", roleRS, 65001, attrsOTC65001, otcAccept, 0},

		// Malformed: treat-as-withdraw for all roles
		{"malformed_provider", roleProvider, 65001, malformed, otcTreatWithdraw, 0},
		{"malformed_customer", roleCustomer, 65001, malformed, otcTreatWithdraw, 0},
		{"malformed_peer", rolePeer, 65001, malformed, otcTreatWithdraw, 0},
		{"malformed_rs", roleRS, 65001, malformed, otcTreatWithdraw, 0},
		{"malformed_rs_client", roleRSClient, 65001, malformed, otcTreatWithdraw, 0},

		// No remote role: passthrough
		{"empty_role_no_otc", "", 65001, attrsNoOTC, otcAccept, 0},
		{"empty_role_with_otc", "", 65001, attrsOTC65001, otcAccept, 0},

		// Empty/nil attrs from Provider: still triggers stamp (no OTC found = needs stamping).
		{"nil_attrs_provider", roleProvider, 65001, nil, otcAccept, 65001},
		{"empty_attrs_provider", roleProvider, 65001, []byte{}, otcAccept, 65001},
		// Empty/nil attrs from Customer: no stamp needed.
		{"nil_attrs_customer", roleCustomer, 65001, nil, otcAccept, 0},
		{"empty_attrs_customer", roleCustomer, 65001, []byte{}, otcAccept, 0},

		// Boundary ASNs
		{"stamp_max_asn", roleProvider, 4294967295, attrsNoOTC, otcAccept, 4294967295},
		{"stamp_min_asn", roleProvider, 1, attrsNoOTC, otcAccept, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, stamp := checkOTCIngress(tt.remoteRole, tt.remoteASN, tt.attrs)
			assert.Equal(t, tt.wantResult, result, "result")
			assert.Equal(t, tt.wantStamp, stamp, "stampASN")
		})
	}
}

// --- checkOTCEgress comprehensive tests ---

func TestCheckOTCEgress(t *testing.T) {
	withOTC := buildTestAttrs(65001)
	noOTC := buildTestAttrs(0)

	tests := []struct {
		name     string
		destRole string
		attrs    []byte
		suppress bool
	}{
		// OTC present: suppress to Provider/Peer/RS
		{"otc_provider", roleProvider, withOTC, true},
		{"otc_peer", rolePeer, withOTC, true},
		{"otc_rs", roleRS, withOTC, true},
		// OTC present: allow to Customer/RS-Client
		{"otc_customer", roleCustomer, withOTC, false},
		{"otc_rs_client", roleRSClient, withOTC, false},
		// No OTC: never suppress
		{"no_otc_provider", roleProvider, noOTC, false},
		{"no_otc_customer", roleCustomer, noOTC, false},
		{"no_otc_peer", rolePeer, noOTC, false},
		{"no_otc_rs", roleRS, noOTC, false},
		{"no_otc_rs_client", roleRSClient, noOTC, false},
		// Empty role: never suppress
		{"otc_empty_role", "", withOTC, false},
		{"no_otc_empty_role", "", noOTC, false},
		// Nil/empty attrs: never suppress
		{"nil_attrs", roleProvider, nil, false},
		{"empty_attrs", roleProvider, []byte{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.suppress, checkOTCEgress(tt.destRole, tt.attrs))
		})
	}
}

// --- bgp-role:otc-ingress filter answer tests ---

func TestOTCIngressFilter(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.2": {role: roleCustomer},
		"10.0.0.3": {role: rolePeer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.2", "", roleProvider)
	setFilterRemoteRole("10.0.0.3", "", rolePeer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	t.Run("no_config_passthrough", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99"), PeerAS: 65099}
		payload := buildTestPayload(buildTestAttrs(65001), nil)
		out := otcIngressAnswer(t, src, payload)
		assert.Equal(t, sdk.FilterAccept, out.Action)
		_, stamped := answerOTC(t, out)
		assert.False(t, stamped)
		// No role config for 10.0.0.99 -> no src-role in meta.
		meta := answerMeta(t, out)
		_, hasSrcRole := meta["src-role"]
		assert.False(t, hasSrcRole, "no role config -> no src-role in meta")
	})

	t.Run("config_but_no_remote_role", func(t *testing.T) {
		setFilterState(map[string]*peerRoleConfig{
			"10.0.0.50": {role: roleProvider},
		}, nil)
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.50"), PeerAS: 65050}
		out := otcIngressAnswer(t, src, buildTestPayload(buildTestAttrs(0), nil))
		assert.NotEqual(t, sdk.FilterWithdraw, out.Action)
		_, stamped := answerOTC(t, out)
		assert.False(t, stamped)
		// Has role config (provider) -> meta["src-role"] should be set.
		meta := answerMeta(t, out)
		assert.Equal(t, "provider", meta["src-role"], "src-role should reflect our config")
		// Restore original configs and remote roles (setFilterState clears remote roles).
		setFilterState(map[string]*peerRoleConfig{
			"10.0.0.1": {role: roleProvider},
			"10.0.0.2": {role: roleCustomer},
			"10.0.0.3": {role: rolePeer},
		}, nil)
		setFilterRemoteRole("10.0.0.1", "", roleCustomer)
		setFilterRemoteRole("10.0.0.2", "", roleProvider)
		setFilterRemoteRole("10.0.0.3", "", rolePeer)
	})

	t.Run("reject_leak_from_customer", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}
		out := otcIngressAnswer(t, src, buildTestPayload(buildTestAttrs(65001), nil))
		assert.Equal(t, sdk.FilterWithdraw, out.Action)
	})

	// The payload carries NLRI: RFC 9234 Section 5 conditions the stamp against that shape.
	// RFC requirement: RFC9234-5-3 positive -- a route without OTC received from a Provider is stamped on ingress with the remote AS number.
	t.Run("stamp_from_provider", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.2"), PeerAS: 65002}
		out := otcIngressAnswer(t, src, buildTestPayload(buildTestAttrs(0), []byte{24, 10, 2, 2}))
		assert.Equal(t, sdk.FilterModify, out.Action)
		// Meta set after stamping.
		// Role config for 10.0.0.2 is "customer" -> src-role set.
		assert.Equal(t, "customer", answerMeta(t, out)["src-role"], "src-role should reflect our config")
		asn, found := answerOTC(t, out)
		assert.True(t, found)
		assert.Equal(t, uint32(65002), asn)
	})

	// RFC requirement: RFC9234-5-2 negative -- a route with OTC from a Peer whose OTC value equals the Peer's AS number is not a leak: it is not withdrawn, and the filter does not set OTC on it.
	t.Run("accept_peer_otc_matches", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.3"), PeerAS: 65003}
		out := otcIngressAnswer(t, src, buildTestPayload(buildTestAttrs(65003), nil))
		assert.Equal(t, sdk.FilterModify, out.Action)
		_, stamped := answerOTC(t, out)
		assert.False(t, stamped)
	})

	// RFC requirement: RFC9234-5-2 positive -- a route with OTC from a Peer whose OTC value differs from the Peer's AS number is a route leak and marked ineligible.
	t.Run("reject_peer_otc_mismatch", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.3"), PeerAS: 65003}
		out := otcIngressAnswer(t, src, buildTestPayload(buildTestAttrs(65099), nil))
		assert.Equal(t, sdk.FilterWithdraw, out.Action)
	})

	t.Run("reject_malformed_otc", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.2"), PeerAS: 65002}
		malformed := []byte{0x40, 0x01, 0x01, 0x00, 0xC0, 35, 3, 0x00, 0x01, 0x02}
		out := otcIngressAnswer(t, src, buildTestPayload(malformed, nil))
		assert.Equal(t, sdk.FilterWithdraw, out.Action)
	})
}

// --- OTCEgressFilter wrapper tests ---

func TestOTCEgressFilter(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1":  {role: roleProvider, export: []string{"default"}, resolvedExport: resolveExport(roleProvider, []string{"default"})},
		"10.0.0.5":  {role: roleProvider, export: []string{"customer", "peer"}, resolvedExport: resolveExport(roleProvider, []string{"customer", "peer"})},
		"10.0.0.6":  {role: roleProvider, export: []string{"default", "unknown"}, resolvedExport: resolveExport(roleProvider, []string{"default", "unknown"})},
		"10.0.0.7":  {role: roleProvider},
		"10.0.0.10": {role: roleProvider},
		"10.0.0.11": {role: roleCustomer},
		"10.0.0.12": {role: rolePeer},
		"10.0.0.13": {role: roleRS},
		"10.0.0.15": {role: roleRSClient},
	}, nil)
	setFilterRemoteRole("10.0.0.10", "", roleCustomer)
	setFilterRemoteRole("10.0.0.11", "", roleProvider)
	setFilterRemoteRole("10.0.0.12", "", rolePeer)
	setFilterRemoteRole("10.0.0.13", "", roleRSClient)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), nil)
	withOTC := buildTestPayload(buildTestAttrs(65001), nil)

	t.Run("no_source_config_accept", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.10")}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("no_export_no_otc_accept", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.7")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.11")}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("default_to_customer_accept", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.10")}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("default_to_provider_suppress", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.11")}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("default_to_rs_client_accept", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.13")}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("default_to_peer_suppress", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.12")}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("explicit_customer_peer_to_customer", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.10")}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("explicit_customer_peer_to_provider", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.11")}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("default_unknown_to_untagged", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.6")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.14")}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("default_only_to_untagged_suppress", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.14")}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, nil, nil))
	})

	t.Run("otc_suppress_to_provider", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.7")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.11")}
		assert.False(t, OTCEgressFilter(src, dest, withOTC, map[string]any{"src-role": "provider"}, nil))
	})

	t.Run("otc_allow_to_customer", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.7")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.10")}
		assert.True(t, OTCEgressFilter(src, dest, withOTC, map[string]any{"src-role": "provider"}, nil))
	})

	t.Run("otc_suppress_to_peer", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.7")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.12")}
		assert.False(t, OTCEgressFilter(src, dest, withOTC, map[string]any{"src-role": "provider"}, nil))
	})

	t.Run("otc_suppress_to_rs", func(t *testing.T) {
		setFilterRemoteRole("10.0.0.15", "", roleRS)
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.7")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.15")}
		assert.False(t, OTCEgressFilter(src, dest, withOTC, map[string]any{"src-role": "provider"}, nil))
	})

	t.Run("otc_allow_to_rs_client", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.7")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.13")}
		assert.True(t, OTCEgressFilter(src, dest, withOTC, map[string]any{"src-role": "provider"}, nil))
	})

	t.Run("meta_wrong_type_not_suppressed", func(t *testing.T) {
		// meta["src-role"] with wrong type (int instead of string) must NOT trigger Gao-Rexford suppression.
		// Use noOTC payload: wire-bytes OTC check would suppress withOTC to Provider regardless of meta.
		//
		// The source is 10.0.0.99, which has NO role config, and that is now
		// load-bearing. It used to be 10.0.0.7, whose config role is "provider" --
		// once resolveSrcRole falls back to config, "provider" means the source IS
		// our Customer and is never suppressed anyway, so the assertion would have
		// held whether or not the type check worked. A config-less source leaves
		// meta as the only signal, which is what this subtest is about.
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.11")} // provider
		assert.True(t, OTCEgressFilter(src, dest, noOTC, map[string]any{"src-role": 42}, nil),
			"int src-role is not string -- Gao-Rexford must not trigger")
		assert.True(t, OTCEgressFilter(src, dest, noOTC, map[string]any{"src-role": true}, nil),
			"bool src-role is not string -- Gao-Rexford must not trigger")
	})

	// --- src-role metadata tests (config-based suppression) ---

	// --- src-role metadata tests (Gao-Rexford leak prevention) ---
	// meta["src-role"] = OUR local role for the source peer.
	// Our role determines the source peer's type:
	//   customer  → source IS Provider    peer     → source IS Peer
	//   rs-client → source IS RS          provider → source IS Customer
	//   rs        → source IS RS-Client

	// RFC requirement: RFC9234-3.1-1 positive -- a route learned from a Provider (our role Customer) is not propagated to a Provider destination.
	t.Run("src_role_customer_to_provider_suppress", func(t *testing.T) {
		// src-role "customer" = we are customer = source IS Provider → suppress to Provider.
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.11")} // provider
		meta := map[string]any{"src-role": "customer"}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS Provider (our role=customer), dest=provider: suppress")
	})

	// RFC requirement: RFC9234-3.1-1 negative -- a route learned from a Customer (our role Provider) may be propagated to a Provider destination, so the prohibition is scoped to Provider/Peer/RS/RS-Client-learned routes.
	t.Run("src_role_provider_to_provider_accept", func(t *testing.T) {
		// src-role "provider" = we are provider = source IS Customer → accept to Provider.
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.7")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.11")} // provider
		meta := map[string]any{"src-role": "provider"}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS Customer (our role=provider), dest=provider: accept")
	})

	t.Run("src_role_provider_to_customer_accept", func(t *testing.T) {
		// src-role "provider" = source IS Customer → accept to Customer.
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.7")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.10")} // customer
		meta := map[string]any{"src-role": "provider"}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS Customer (our role=provider), dest=customer: accept")
	})

	t.Run("src_role_peer_to_peer_suppress", func(t *testing.T) {
		// src-role "peer" = source IS Peer → suppress to Peer.
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.12")} // peer
		meta := map[string]any{"src-role": "peer"}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS Peer (our role=peer), dest=peer: suppress")
	})

	t.Run("src_role_peer_to_rs_suppress", func(t *testing.T) {
		// src-role "peer" = source IS Peer → suppress to RS.
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.15")} // RS
		meta := map[string]any{"src-role": "peer"}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS Peer (our role=peer), dest=RS: suppress")
	})

	t.Run("src_role_rs_client_to_provider_suppress", func(t *testing.T) {
		// src-role "rs-client" = we are RS-client = source IS RS → suppress to Provider.
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.11")} // provider
		meta := map[string]any{"src-role": "rs-client"}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS RS (our role=rs-client), dest=provider: suppress")
	})

	// RFC requirement: RFC9234-3.1-1 positive -- a route learned from an RS-Client (our role RS) is not propagated to a Provider destination, because an RS-Client is not a Customer.
	t.Run("src_role_rs_to_provider_suppress", func(t *testing.T) {
		// src-role "rs" = we are RS = source IS RS-Client → suppress to Provider.
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.11")} // provider
		meta := map[string]any{"src-role": "rs"}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS RS-Client (our role=rs), dest=provider: suppress")
	})

	// RFC requirement: RFC9234-3.1-1 positive -- a route learned from an RS-Client (our role RS) is not propagated to a Peer destination.
	t.Run("src_role_rs_to_peer_suppress", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.12")} // peer
		meta := map[string]any{"src-role": "rs"}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS RS-Client (our role=rs), dest=peer: suppress")
	})

	// RFC requirement: RFC9234-3.1-1 positive -- a route learned from an RS-Client (our role RS) is not propagated to an RS destination.
	t.Run("src_role_rs_to_rs_suppress", func(t *testing.T) {
		setFilterRemoteRole("10.0.0.15", "", roleRS)
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.15")} // RS
		meta := map[string]any{"src-role": "rs"}
		assert.False(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS RS-Client (our role=rs), dest=RS: suppress")
	})

	// RFC requirement: RFC9234-3.1-1 negative -- a route learned from an RS-Client (our role RS) still reaches a Customer destination, so the suppression is scoped to Provider, Peer and RS destinations.
	t.Run("src_role_rs_to_customer_accept", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.10")} // customer
		meta := map[string]any{"src-role": "rs"}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS RS-Client (our role=rs), dest=customer: accept")
	})

	// RFC requirement: RFC9234-3.1-1 negative -- a route learned from an RS-Client (our role RS) still reaches an RS-Client destination.
	t.Run("src_role_rs_to_rs_client_accept", func(t *testing.T) {
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.99")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.13")} // rs-client
		meta := map[string]any{"src-role": "rs"}
		assert.True(t, OTCEgressFilter(src, dest, noOTC, meta, nil),
			"src IS RS-Client (our role=rs), dest=rs-client: accept")
	})
}

// --- Boundary tests ---

func TestOTCBoundaryASN(t *testing.T) {
	for _, asn := range []uint32{1, 65001, 100000, 23456, 4294967295} {
		t.Run("round_trip_"+string(rune(asn)), func(t *testing.T) {
			attrs := buildTestAttrs(asn)
			got, found, malformed := findOTC(attrs)
			require.True(t, found)
			assert.False(t, malformed)
			assert.Equal(t, asn, got)
		})
	}
}

func TestOTCBoundaryLength(t *testing.T) {
	for _, length := range []byte{0, 1, 2, 3, 5, 6, 255} {
		t.Run("malformed_len_"+string(rune(length)), func(t *testing.T) {
			value := make([]byte, length)
			attr := append([]byte{0xC0, 35, length}, value...)
			_, _, malformed := findOTC(attr)
			assert.True(t, malformed, "length %d should be malformed", length)
		})
	}

	t.Run("valid_len_4", func(t *testing.T) {
		attr := []byte{0xC0, 35, 4, 0x00, 0x00, 0xFD, 0xE9}
		_, found, malformed := findOTC(attr)
		assert.True(t, found)
		assert.False(t, malformed)
	})
}

// buildMPReachAttr creates a minimal MP_REACH_NLRI attribute with the given AFI and SAFI.
// Format: flags(1) + type(1) + len(1) + AFI(2) + SAFI(1) + nhlen(1) + nh(0).
func buildMPReachAttr(afi uint16, safi byte) []byte {
	attr := make([]byte, 7)
	attr[0] = 0x80 | 0x40 // Optional + Transitive
	attr[1] = mpReachAttrCode
	attr[2] = 4 // length: AFI(2) + SAFI(1) + nhlen(1)
	binary.BigEndian.PutUint16(attr[3:5], afi)
	attr[5] = safi
	attr[6] = 0 // nhlen = 0
	return attr
}

// VALIDATES: AC-6, AC-7 — OTC scoped to unicast families only.
// PREVENTS: OTC applied to non-unicast families violating RFC 9234 Section 5.
func TestIsPayloadUnicast(t *testing.T) {
	origin := []byte{0x40, 0x01, 0x01, 0x00} // ORIGIN = IGP

	tests := []struct {
		name string
		afi  uint16
		safi byte
		want bool
	}{
		{"ipv4_unicast", 1, 1, true},
		{"ipv6_unicast", 2, 1, true},
		{"ipv4_multicast", 1, 2, false},
		{"ipv6_multicast", 2, 2, false},
		{"ipv4_vpn", 1, 128, false},
		{"ipv6_vpn", 2, 128, false},
		{"ipv4_flow", 1, 133, false},
		{"l2vpn_evpn", 25, 70, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mpReach := buildMPReachAttr(tt.afi, tt.safi)
			attrs := make([]byte, 0, len(origin)+len(mpReach))
			attrs = append(attrs, origin...)
			attrs = append(attrs, mpReach...)
			payload := buildTestPayload(attrs, nil)
			assert.Equal(t, tt.want, isPayloadUnicast(payload))
		})
	}

	t.Run("no_mp_reach_is_ipv4_unicast", func(t *testing.T) {
		payload := buildTestPayload(origin, nil)
		assert.True(t, isPayloadUnicast(payload), "no MP_REACH = IPv4 unicast")
	})

	t.Run("empty_payload", func(t *testing.T) {
		assert.True(t, isPayloadUnicast(nil), "nil payload treated as unicast")
	})
}

// --- Loose mode OTC filtering: IBGP peer without role, route has OTC ---

// TestLooseIngressFilter_IBGPNoRole_RouteWithOTC verifies that routes with OTC
// from an IBGP peer (no role configured/negotiated) pass through the ingress filter.
// This is the "loose" case: session established without role, no ingress rules apply.
//
// VALIDATES: No OTC filtering when peer has no role config.
// PREVENTS: OTC routes from IBGP being silently dropped.
func TestLooseIngressFilter_IBGPNoRole_RouteWithOTC(t *testing.T) {
	// No config for the IBGP peer.
	setFilterState(nil, nil)
	defer setFilterState(nil, nil)

	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.100"), PeerAS: 65000}
	payload := buildTestPayload(buildTestAttrs(65001), nil) // route has OTC
	out := otcIngressAnswer(t, src, payload)
	assert.Equal(t, sdk.FilterAccept, out.Action, "IBGP peer without role: route with OTC should pass, with no modification")
}

// --- IBGP-to-EBGP: route tagged with OTC on IBGP arrives, egress to EBGP peer ---

// TestEgressFilter_IBGPSourceToEBGPDest_WithOTC verifies that a route
// learned from an IBGP peer (no role) that carries OTC (tagged by a remote
// ingress filter) is suppressed when forwarded to an EBGP provider/peer/RS.
//
// Real-world scenario: EBGP customer peer stamps OTC on ingress at the edge.
// Route propagates via IBGP to another router. That router should suppress
// the route to EBGP providers (OTC means "only to customer").
//
// VALIDATES: OTC egress suppression works regardless of whether the source peer has role config.
// PREVENTS: OTC-tagged routes leaking to upstream EBGP peers via IBGP transit.
func TestEgressFilter_IBGPSourceToEBGPDest_WithOTC(t *testing.T) {
	// Source: IBGP peer with no role config (internal mesh).
	// Dest: EBGP provider, peer, RS, customer, rs-client.
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.100": {role: roleProvider}, // we are provider to 10.0.0.100 but the route doesn't come from here
		"10.0.0.200": {role: roleCustomer},
		"10.0.0.201": {role: roleProvider},
		"10.0.0.202": {role: rolePeer},
		"10.0.0.203": {role: roleRSClient},
		"10.0.0.204": {role: roleRS},
	}, nil)
	setFilterRemoteRole("10.0.0.200", "", roleProvider) // EBGP dest: provider
	setFilterRemoteRole("10.0.0.201", "", roleCustomer) // EBGP dest: customer
	setFilterRemoteRole("10.0.0.202", "", rolePeer)     // EBGP dest: peer
	setFilterRemoteRole("10.0.0.203", "", roleRS)       // EBGP dest: RS
	setFilterRemoteRole("10.0.0.204", "", roleRSClient) // EBGP dest: RS-client
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	// Source is IBGP peer (no config for this address), route has OTC.
	ibgpSrc := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.50"), PeerAS: 65000}
	withOTC := buildTestPayload(buildTestAttrs(65001), nil)

	// OTC -> Provider: SUPPRESS (RFC 9234: routes with OTC must not propagate to providers).
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.200")}
	assert.False(t, OTCEgressFilter(ibgpSrc, dest, withOTC, map[string]any{"src-role": "provider"}, nil), "OTC route from IBGP to EBGP provider: suppress")

	// OTC -> Customer: ALLOW (customer is downstream, OTC is fine).
	dest = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.201")}
	assert.True(t, OTCEgressFilter(ibgpSrc, dest, withOTC, map[string]any{"src-role": "provider"}, nil), "OTC route from IBGP to EBGP customer: allow")

	// OTC -> Peer: SUPPRESS.
	dest = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.202")}
	assert.False(t, OTCEgressFilter(ibgpSrc, dest, withOTC, map[string]any{"src-role": "provider"}, nil), "OTC route from IBGP to EBGP peer: suppress")

	// OTC -> RS: SUPPRESS.
	dest = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.203")}
	assert.False(t, OTCEgressFilter(ibgpSrc, dest, withOTC, map[string]any{"src-role": "provider"}, nil), "OTC route from IBGP to EBGP RS: suppress")

	// OTC -> RS-Client: ALLOW (downstream).
	dest = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.204")}
	assert.True(t, OTCEgressFilter(ibgpSrc, dest, withOTC, map[string]any{"src-role": "provider"}, nil), "OTC route from IBGP to EBGP RS-client: allow")
}

// TestEgressFilter_IBGPSourceToEBGPDest_NoOTC verifies routes without OTC
// from IBGP pass through to all EBGP destinations (no suppression).
//
// VALIDATES: Routes without OTC are never suppressed by OTC egress rules.
// PREVENTS: Legitimate routes from IBGP being dropped on egress.
func TestEgressFilter_IBGPSourceToEBGPDest_NoOTC(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.200": {role: roleCustomer},
		"10.0.0.201": {role: roleProvider},
		"10.0.0.202": {role: rolePeer},
	}, nil)
	setFilterRemoteRole("10.0.0.200", "", roleProvider)
	setFilterRemoteRole("10.0.0.201", "", roleCustomer)
	setFilterRemoteRole("10.0.0.202", "", rolePeer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	ibgpSrc := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.50"), PeerAS: 65000}
	noOTC := buildTestPayload(buildTestAttrs(0), nil)

	for _, destAddr := range []string{"10.0.0.200", "10.0.0.201", "10.0.0.202"} {
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr(destAddr)}
		assert.True(t, OTCEgressFilter(ibgpSrc, dest, noOTC, nil, nil),
			"route without OTC from IBGP to %s: should pass", destAddr)
	}
}

// --- Mixed topology: some peers with role, some without ---

// TestMixedTopology_RoleAndNoRolePeers verifies correct filtering when
// some peers have role config and others don't.
//
// VALIDATES: OTC filtering applies only to peers with role, others unaffected.
// PREVENTS: Role config on one peer affecting filtering decisions for other peers.
func TestMixedTopology_RoleAndNoRolePeers(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1":  {role: roleProvider, export: []string{"default"}, resolvedExport: resolveExport(roleProvider, []string{"default"})},
		"10.0.0.10": {role: roleCustomer},
		// 10.0.0.2 has NO role config (IBGP or legacy peer)
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer) // EBGP: we are provider, they are customer
	// 10.0.0.2: no remote role
	setFilterRemoteRole("10.0.0.10", "", roleProvider) // dest with role
	// 10.0.0.20: dest without role
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	withOTC := buildTestPayload(buildTestAttrs(65001), nil)
	noOTC := buildTestPayload(buildTestAttrs(0), nil)

	// Route from configured peer (provider, export default) to provider dest: suppress (not in default set).
	src1 := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest1 := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.10")}
	assert.False(t, OTCEgressFilter(src1, dest1, noOTC, nil, nil), "provider src, export default, to provider dest: suppress")

	// Route from unconfigured peer (no role) WITH OTC to provider dest: SUPPRESS.
	// RFC 9234 Section 5 egress rule 2: "If a route already contains the OTC Attribute,
	// it MUST NOT be propagated to Providers, Peers, or RSes." (unconditional on source role)
	src2 := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.2")}
	assert.False(t, OTCEgressFilter(src2, dest1, withOTC, nil, nil), "no-role src with OTC to provider: suppress (RFC 9234 egress rule 2)")

	// Route from unconfigured peer to provider dest without OTC: pass (no OTC, no filtering).
	assert.True(t, OTCEgressFilter(src2, dest1, noOTC, nil, nil), "no-role src, no OTC to provider: pass")

	// Route from unconfigured peer to untagged dest: always pass.
	dest2 := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.20")}
	assert.True(t, OTCEgressFilter(src2, dest2, noOTC, nil, nil), "no-role src to untagged: pass")
}

// --- OTC egress stamping via mods ---

// VALIDATES: AC-1, AC-11 — Route without OTC to Customer gets mods.Op(35, AttrModSet, ...).
// PREVENTS: Missing OTC egress stamping per RFC 9234 Section 5.
//
// The payload carries NLRI: RFC 9234 Section 5 conditions the stamp against that shape.
// RFC requirement: RFC9234-5-4 positive -- a route without OTC advertised to a Customer is stamped with the local AS number.
// RFC requirement: RFC9234-5-10 negative -- OTC egress processing DOES run for an IPv4 unicast route (the family gate admits AFI 1/2 SAFI 1), so a unicast route to a Customer is stamped.
func TestOTCEgressStampMod(t *testing.T) {
	// Provider (local role) sends to Customer (dest role).
	// Route has no OTC -> should write mod to stamp OTC with local ASN.
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.5": {role: roleProvider},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.5", "", roleCustomer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), []byte{24, 10, 2, 2})
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	// dest.LocalAS is the reactor-supplied effective per-peer local AS used to stamp OTC.
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5"), LocalAS: 65000}
	meta := map[string]any{"src-role": roleCustomer} // Our role for src peer is provider

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, noOTC, meta, &mods)
	assert.True(t, accept, "route should be accepted")

	ops := mods.Ops()
	require.Len(t, ops, 1, "should write exactly one AttrOp")
	assert.Equal(t, otcAttrCode, ops[0].Code, "op code should be OTC (35)")
	assert.Equal(t, filterapi.AttrModSet, ops[0].Action, "op action should be AttrModSet")
	assert.Len(t, ops[0].Buf, 4, "op buf should be 4-byte ASN")
	asn := binary.BigEndian.Uint32(ops[0].Buf)
	assert.Equal(t, uint32(65000), asn, "OTC should be stamped with local ASN")
}

// VALIDATES: AC-4 — Route without OTC to Provider does NOT get OTC stamped.
// PREVENTS: OTC stamped on routes to Provider (upstream).
//
// RFC requirement: RFC9234-5-4 negative -- a route without OTC advertised to a Provider is not stamped; egress stamping is scoped to Customer/Peer/RS-Client.
//
// WHAT CHANGED AND WHY. The source was configured {role: customer}, i.e. the
// source peer IS our Provider, and the destination is also a Provider. Under
// Gao-Rexford that route MUST be suppressed (RFC 9234 Section 5), and this test
// asserted it was ACCEPTED. It only passed because meta was nil, so the old
// egress filter read "" for src-role and skipped the check -- the test was
// pinning the fail-open as correct behavior.
//
// The fix is NOT to flip the assertion to accept==false. That would have kept
// the RFC9234-5-4 tag on a test that no longer proves it: a suppressed route
// returns before the stamping code, so "no stamp" would hold for the wrong
// reason and pass equally if stamping were deleted. Instead the source is now
// {role: provider} (source IS our Customer), a route that legitimately MAY
// transit to a Provider. It reaches the stamping path and must not be stamped
// there because the destination is a Provider, which is exactly what the tag
// claims. meta stays nil so the config fallback is still the thing under test.
//
// The suppression case this fixture used to hold is now proven, with the
// correct expectation, by TestOTCEgressSuppressProviderLearnedWithoutMeta.
//
// SECOND CHANGE, same approval, found by independent review. The fixture above
// still proved nothing: dest carried no LocalAS, so the stamp was blocked by
// the inner `localASN > 0` guard (otc.go) and not by the destination-role gate
// this tag names. Deleting that gate entirely left the whole role package
// green. dest.LocalAS is now set, so the destination-role gate is the ONLY
// thing preventing the stamp and widening it turns this red.
func TestOTCEgressNoStampProvider(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.5": {role: roleCustomer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.5", "", roleProvider)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	// The payload announces 10.2.2.0/24. Without NLRI, payloadAdvertisesNLRI
	// refuses the stamp first and the destination-role gate is never reached.
	noOTC := buildTestPayload(buildTestAttrs(0), []byte{24, 10, 2, 2})
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	// LocalAS is load-bearing here. Without it the stamp is refused by the
	// `localASN > 0` guard, and the test then passes even with the destination-role
	// gate deleted.
	dest := filterapi.PeerFilterInfo{
		Address: netip.MustParseAddr("10.0.0.5"),
		LocalAS: 65000,
	}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, noOTC, nil, &mods)
	assert.True(t, accept)
	assert.Equal(t, 0, mods.Len(), "no mod should be written for Provider destination")
}

// VALIDATES: spec-fixit-otc-src-role-meta-fallback -- a caller with NO ingress
// metadata still gets the Gao-Rexford leak guard, because the egress filter
// recovers our role for the source peer from config.
// PREVENTS: the fail-open this spec was opened for. OTCEgressFilter read
// meta["src-role"] and treated a missing key as "no restriction", so any caller
// that had not been through the otc-ingress filter -- RelayStoredRoute replaying the
// Adj-RIB-In is one, and not the only possible one -- leaked a Provider-learned
// route to a Provider. Deleting the fallback in resolveSrcRole turns this red.
//
// This fixture is the one TestOTCEgressNoStampProvider used to carry, with the
// expectation corrected from accept to suppress.
//
// RFC requirement: RFC9234-3.1-1 positive -- a route learned from a Provider (our role Customer) is not propagated to a Provider destination, including when the egress filter is reached with no ingress metadata.
func TestOTCEgressSuppressProviderLearnedWithoutMeta(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleCustomer}, // our role customer => 10.0.0.1 IS our Provider
		"10.0.0.5": {role: roleCustomer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleProvider)
	setFilterRemoteRole("10.0.0.5", "", roleProvider)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), nil)
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5")}

	var mods filterapi.ModAccumulator
	// meta is nil: exactly the RelayStoredRoute shape.
	accept := OTCEgressFilter(src, dest, noOTC, nil, &mods)
	assert.False(t, accept,
		"Provider-learned route to a Provider must be suppressed even with no ingress metadata (RFC 9234 Section 5)")
}

// VALIDATES: RFC 9234 Section 5 egress rule 1 does NOT depend on the SOURCE
// peer having role config -- a route advertised to a Customer is stamped with
// the local AS whatever the source is.
// PREVENTS: the fourth gate on this MUST, found in review round 3. An early
// `if srcCfg == nil { return true }` sat between the export check and the
// stamping block, so every route from a source with no `role { import ... }`
// container -- an iBGP peer, an RR client, a locally originated or
// API-injected route -- reached a Customer WITHOUT OTC. The customer could
// then leak it upward with nothing for a compliant neighbor to catch, which is
// the entire purpose of the attribute. The RFC conditions this rule on the
// DESTINATION only.
//
// This had zero coverage before: making the stamp source-independent left the
// whole package green, while ai/RFC-REQUIREMENTS.md still reported
// RFC9234-5-4 proven -- by a test whose source DOES have role config.
//
// The payload carries NLRI: RFC 9234 Section 5 conditions the stamp against that shape.
//
// Re-audited 2026-07-27 against the RFC text itself, because this test gained
// its RFC tag and its fixture correction in the SAME session, so the hook that
// protects it was not protecting it when the fixture was written. The
// correction stands: RFC 9234 Section 5 conditions BOTH rules on a route --
// ingress rule 3 "If a route is received from a Provider, a Peer, or an RS and
// the OTC Attribute is not present, then it MUST be added", egress rule 1 "If a
// route is to be advertised to a Customer, a Peer, or an RS-Client ... then
// when advertising the route, an OTC Attribute MUST be added". A payload with
// attributes and no NLRI carries no route, so it is outside both rules, and the
// edit is byte-identical to the three corrections approved alongside it
// (`nil` -> `[]byte{24, 10, 2, 2}`, no assertion touched).
// RFC requirement: RFC9234-5-4 positive -- a route advertised to a Customer is
// stamped with the local AS number, and the rule is conditioned on the
// DESTINATION alone, so it holds when the source has no role configuration.
// Tagged because the ledger previously credited this MUST solely to
// TestOTCEgressStampMod, whose source IS configured: the requirement now turns
// on the config-less case, and no tagged test exercised it.
func TestOTCEgressStampsToCustomerWhenSourceHasNoRoleConfig(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		// Only the destination is configured. 10.0.0.70 (the source) has no
		// role container at all: an iBGP peer, an RR client, or an origination.
		"10.0.0.71": {role: roleProvider}, // our role provider => 10.0.0.71 IS our Customer
	}, nil)
	setFilterRemoteRole("10.0.0.71", "", roleCustomer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), []byte{24, 10, 2, 2})
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.70")}
	dest := filterapi.PeerFilterInfo{
		Address: netip.MustParseAddr("10.0.0.71"),
		LocalAS: 65000,
	}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, noOTC, nil, &mods)
	assert.True(t, accept, "the route is advertised to the Customer")
	assert.Equal(t, 1, mods.Len(),
		"RFC 9234 Section 5: a route advertised to a Customer MUST be stamped with OTC even when the source has no role config")
}

// VALIDATES: resolvePeerRole on INGRESS -- the RFC 9234 Section 5 ingress
// procedures still run for a source peer that sent no Role capability, using
// the locally configured role, so a route without OTC from a configured
// Provider is stamped with the remote AS.
// PREVENTS: the third instance of the same zero-value trap. Two earlier
// commits swept the two getFilterConfig readers in OTCEgressFilter and left
// this one, 155 lines above, still gated on the capability-only value: an empty
// role returned early and skipped ALL THREE ingress MUSTs (leak from a
// Customer/RS-Client, the Peer ASN mismatch, and this stamp). RFC 9234
// Section 4.2 settles it -- "The locally configured BGP Role is used for the
// procedures described in Section 5" -- and Section 8 names the non-compliant
// remote as precisely the case the local AS must still stamp for. Without the
// stamp the attribute never propagates, so a leak cannot be caught hops away.
//
// The existing subtest that covers this branch, TestOTCIngressFilter's
// config_but_no_remote_role, pins the PERMISSIVE outcome and cannot detect
// this: its fixture is {role: provider}, whose complement is Customer, and no
// ingress rule bites a Customer sending a route without OTC. It reads as
// coverage while proving nothing.
func TestOTCIngressStampsWhenPeerSentNoRoleCapability(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		// our role customer => 10.0.0.60 IS our Provider
		"10.0.0.60": {role: roleCustomer},
	}, nil)
	// Deliberately NO setFilterRemoteRole: the peer sent no Role capability,
	// which validateOpenRolePair accepts when strict is unset.
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.60"), PeerAS: 65060}
	out := otcIngressAnswer(t, src, buildTestPayload(buildTestAttrs(0), []byte{24, 10, 2, 2}))
	require.Equal(t, sdk.FilterModify, out.Action, "a route without OTC from a Provider is accepted, and it must be stamped on ingress (RFC 9234 Section 5)")

	asn, found := answerOTC(t, out)
	assert.True(t, found, "OTC must be present after ingress stamping")
	assert.Equal(t, uint32(65060), asn, "OTC must carry the remote peer's AS number")
}

// VALIDATES: resolveSrcRole -- a src-role that is PRESENT but unusable takes the
// config fallback, so a malformed input is never more permissive than a missing
// one.
// PREVENTS: a refactor that falls back only when the key is ABSENT. The
// distinction is invisible without this test: meta_wrong_type_not_suppressed
// uses a source with no config at all, so resolveSrcRole returns "" there for
// any implementation of the type check. Rewriting resolveSrcRole to return ""
// on a malformed value left the whole package green before this test existed.
func TestOTCEgressMalformedMetaTakesConfigFallback(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleCustomer}, // our role customer => 10.0.0.1 IS our Provider
		"10.0.0.5": {role: roleCustomer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleProvider)
	setFilterRemoteRole("10.0.0.5", "", roleProvider)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), nil)
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5")}

	// Present, non-string: a producer bug, not an absent key.
	meta := map[string]any{"src-role": 42}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, noOTC, meta, &mods)
	assert.False(t, accept,
		"a malformed src-role must fall back to config and still suppress, never fail open")
}

// VALIDATES: resolveSrcRole precedence -- meta wins over config when both are
// present and usable.
// PREVENTS: swapping the two branches. Every other fixture either agrees on both
// sources or supplies only one, so the order was unpinned: exchanging the meta
// and config branches left the suite green.
func TestOTCEgressMetaTakesPrecedenceOverConfig(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		// Config says our role is customer => source IS our Provider => suppress.
		"10.0.0.1": {role: roleCustomer},
		"10.0.0.5": {role: roleCustomer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleProvider)
	setFilterRemoteRole("10.0.0.5", "", roleProvider)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), nil)
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5")}

	// meta disagrees: our role is provider => source IS our Customer => transit
	// to a Provider is legitimate. If meta wins, the route is accepted.
	meta := map[string]any{"src-role": roleProvider}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, noOTC, meta, &mods)
	assert.True(t, accept,
		"meta src-role must take precedence over the config fallback")
}

// VALIDATES: resolvePeerRole -- the RFC 9234 Section 5 leak guard still fires
// when the destination peer sent NO Role capability, by recovering what the peer
// IS from the complement of our configured role toward it.
// PREVENTS: the destination-side twin of the src-role fail-open. filterRemoteRoles
// is written only from the OPEN Role capability (role.go, OnValidateOpen), and
// validateOpenRolePair deliberately ACCEPTS a peer that sent none when strict is
// unset. destRemoteRole was then "", which selected the permissive branch of
// every Section 5 gate, so a route carrying OTC was forwarded to a peer we have
// configured as our Provider. Deleting the destCfg fallback in resolvePeerRole
// turns this red.
func TestOTCEgressSuppressToProviderWithoutRoleCapability(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider}, // source IS our Customer: may transit
		"10.0.0.5": {role: roleCustomer}, // our role customer => 10.0.0.5 IS our Provider
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	// 10.0.0.5 deliberately gets NO setFilterRemoteRole: it sent no Role
	// capability, which is an accepted session when strict is unset.
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	withOTC := buildTestPayload(buildTestAttrs(65001), nil)
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5")}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, withOTC, nil, &mods)
	assert.False(t, accept,
		"a route carrying OTC must not be propagated to a Provider that announced no Role capability (RFC 9234 Section 5)")
}

// VALIDATES: AC-5 — Route with existing OTC preserved unchanged (no mod written).
// PREVENTS: Double-stamping OTC on routes that already have it.
func TestOTCEgressPreserveExisting(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.5": {role: roleProvider},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.5", "", roleCustomer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	withOTC := buildTestPayload(buildTestAttrs(65001), nil)
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5")}
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, withOTC, meta, &mods)
	assert.True(t, accept)
	assert.Equal(t, 0, mods.Len(), "no mod when OTC already present")
}

// VALIDATES: AC-1, AC-11 — OTC stamp value is local ASN, not source or dest peer ASN.
// PREVENTS: Stamping with wrong ASN.
//
// The payload carries NLRI: RFC 9234 Section 5 conditions the stamp against that shape.
// RFC requirement: RFC9234-5-9 positive -- the egress OTC stamp uses dest.LocalAS (the effective per-peer internet-facing local AS), not the source or destination peer AS.
func TestOTCEgressStampLocalASN(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.5": {role: roleProvider},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.5", "", roleCustomer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), []byte{24, 10, 2, 2})
	// dest.LocalAS 64999 is the reactor-supplied local AS; it must be stamped,
	// not the src peer AS (65001) or the dest peer AS (65002).
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5"), PeerAS: 65002, LocalAS: 64999}
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	OTCEgressFilter(src, dest, noOTC, meta, &mods)

	ops := mods.Ops()
	require.Len(t, ops, 1)
	asn := binary.BigEndian.Uint32(ops[0].Buf)
	assert.Equal(t, uint32(64999), asn, "must use local ASN (64999), not src (65001) or dest peer AS (65002)")
}

// VALIDATES: RFC 9234 Section 5, "Once the OTC Attribute has been set, it
// MUST be preserved unchanged (this also applies to an AS Confederation)." at
// the egress filter: OTCEgressFilter queues no OTC set op over an OTC the
// route already carries.
// PREVENTS: the egress stamp being planned over an existing OTC.
//
// Method: a route learned from a Provider (our role Customer) carries OTC
// 64496, the value the Section 5 ingress rule sets for a route from Provider
// AS 64496. It carries NLRI, so the stamp's "is to be advertised" clause
// holds, and it goes to a Customer with local AS 64497. The filter must accept
// it and queue no OTC set op: the only op it could queue is the 64497 stamp
// that the "not present" condition guards. Only the queued ops are checked,
// not the bytes written. Documentation ASNs (RFC 5398) are used.
//
// RFC requirement: RFC9234-5-6 positive -- a route that already carries OTC 64496 and advertises NLRI to a Customer is accepted and OTCEgressFilter queues no OTC set op, so egress planning leaves the existing value for preservation rather than stamping the local AS 64497.
func TestOTCEgressExistingOTCNotRewrittenToLocalASN(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleCustomer},
		"10.0.0.5": {role: roleProvider},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleProvider)
	setFilterRemoteRole("10.0.0.5", "", roleCustomer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	withOTC := buildTestPayload(buildTestAttrs(64496), []byte{24, 10, 2, 2})
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 64496}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5"), PeerAS: 64498, LocalAS: 64497}
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, withOTC, meta, &mods)

	assert.True(t, accept, "a route carrying OTC may be propagated to a Customer (RFC 9234 Section 5)")
	assert.Empty(t, mods.Ops(),
		"no OTC set op may be queued over an OTC already set (64496), so the local AS (64497) is not stamped")
}

// VALIDATES: AC-7 — Non-unicast egress skips OTC processing entirely.
// PREVENTS: OTC applied to non-unicast families.
//
// RFC requirement: RFC9234-5-10 positive -- an IPv4 multicast (AFI 1, SAFI 2) announcement without OTC, sent to a Customer over a session whose local AS is 65000, is accepted and gets no OTC, while the same announcement in IPv4 unicast is stamped.
//
// MUTATION: in otc.go OTCEgressFilter, remove the isPayloadUnicast check: OTC 65000 is queued.
func TestOTCEgressUnicastOnly(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.5": {role: roleProvider},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.5", "", roleCustomer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	// Build multicast payload (AFI=1, SAFI=2).
	origin := []byte{0x40, 0x01, 0x01, 0x00}
	mpReach := buildMPReachAttr(1, 2) // ipv4/multicast
	attrs := make([]byte, 0, len(origin)+len(mpReach))
	attrs = append(attrs, origin...)
	attrs = append(attrs, mpReach...)
	multicastPayload := buildTestPayload(attrs, nil)

	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	// The local AS is the value of the stamp. Without it no family is stamped, and the
	// family check decides nothing.
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5"), LocalAS: 65000}
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, multicastPayload, meta, &mods)
	assert.True(t, accept, "non-unicast always accepted")
	assert.Equal(t, 0, mods.Len(), "no OTC mod for non-unicast")

	// Control: the same announcement in IPv4 unicast (SAFI 1) is stamped.
	unicastPayload := buildTestPayload(append(origin, buildMPReachAttr(1, 1)...), nil)
	var unicastMods filterapi.ModAccumulator
	require.True(t, OTCEgressFilter(src, dest, unicastPayload, meta, &unicastMods))
	ops := unicastMods.Ops()
	require.Len(t, ops, 1, "a unicast announcement on this session gets OTC")
	assert.Equal(t, otcAttrCode, ops[0].Code)
	assert.Equal(t, uint32(65000), binary.BigEndian.Uint32(ops[0].Buf))
}

// VALIDATES: the otc-ingress filter skips OTC processing for non-unicast families.
// PREVENTS: Non-unicast routes incorrectly rejected by OTC leak check.
func TestOTCIngressUnicastOnly(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleCustomer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleProvider)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	// Build multicast payload with OTC (would be rejected for unicast from Provider).
	origin := []byte{0x40, 0x01, 0x01, 0x00}
	otc := buildOTCAttr(65000)
	mpReach := buildMPReachAttr(1, 2) // ipv4/multicast
	attrs := make([]byte, 0, len(origin)+len(otc)+len(mpReach))
	attrs = append(attrs, origin...)
	attrs = append(attrs, otc[:]...)
	attrs = append(attrs, mpReach...)
	multicastPayload := buildTestPayload(attrs, nil)

	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	out := otcIngressAnswer(t, src, multicastPayload)
	assert.NotEqual(t, sdk.FilterWithdraw, out.Action, "non-unicast always accepted even with OTC from Provider")
	_, stamped := answerOTC(t, out)
	assert.False(t, stamped, "non-unicast should not modify payload")
}

// planOTCAttr drives otcAttrModHandler over a synthetic one-attribute section
// and returns the finished edit set together with the slot the handler planned.
//
// The handler no longer writes bytes: it describes the output, and the edit set
// is what materializes it. A test therefore reads the outcome through the same
// accessors the rebuild uses, rather than through a returned offset.
func planOTCAttr(srcAttr []byte, ops []filterapi.AttrOp) (*filterapi.EditSet, filterapi.SlotID) {
	mods := &filterapi.ModAccumulator{}
	edit := mods.EditSet()
	edit.Begin()

	var src []byte
	srcOff, srcLen, valOff, valLen := 0, 0, 0, 0
	if len(srcAttr) > 0 {
		hdr := 3
		if srcAttr[0]&0x10 != 0 {
			hdr = 4
		}
		src = srcAttr
		srcLen = len(srcAttr)
		valOff, valLen = hdr, len(srcAttr)-hdr
	}

	p := edit.Attr(otcAttrCode, src, srcOff, srcLen, valOff, valLen, ops, 0)
	otcAttrModHandler(p)
	id := edit.Commit(p)
	return edit, id
}

// planOTCBytes runs otcAttrModHandler over a synthetic one-attribute section and
// returns the bytes it plans. ok is false when the plan dropped or refused.
//
// srcAttr is passed to SlotWrite as the attribute section because a KeepAll plan
// emits the source attribute verbatim, and the writer reads those bytes from the
// section rather than from the plan.
func planOTCBytes(srcAttr []byte, ops []filterapi.AttrOp) (out []byte, ok bool) {
	edit, id := planOTCAttr(srcAttr, ops)
	if edit.SlotFailed(id) || edit.SlotDropped(id) {
		return nil, false
	}
	n := edit.SlotSize(id)
	buf := make([]byte, n)
	if got := edit.SlotWrite(id, srcAttr, ops, buf, 0); got != n {
		return nil, false
	}
	return buf, true
}

// VALIDATES: AC-12 — otcAttrModHandler registered by attr code 35 via init().
// PREVENTS: Progressive build cannot find OTC handler.
func TestOTCAttrModHandlerRegisteredInRegistry(t *testing.T) {
	handler := filterapi.AttrModHandlerFor(otcAttrCode)
	require.NotNil(t, handler, "attr mod handler for code 35 must be registered via init()")
}

// VALIDATES: AC-14 — otcAttrModHandler creates OTC from scratch when source absent.
// PREVENTS: OTC not added when attribute is missing from source.
//
// RFC requirement: RFC9234-5-6 negative -- when no OTC is present in the source, the handler creates one from the op; there is no prior value to preserve.
func TestOTCAttrModHandlerNewAttr(t *testing.T) {
	asnBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(asnBuf, 65000)
	ops := []filterapi.AttrOp{{Code: otcAttrCode, Action: filterapi.AttrModSet, Buf: asnBuf}}

	buf, ok := planOTCBytes(nil, ops)
	require.True(t, ok, "the handler must plan an emitted OTC attribute")
	newOff := len(buf)

	assert.Equal(t, otcWireLen, newOff, "should write 7 bytes (OTC header + value)")
	assert.Equal(t, otcAttrFlags, buf[0], "flags")
	assert.Equal(t, otcAttrCode, buf[1], "type code")
	assert.Equal(t, byte(otcAttrLen), buf[2], "length")
	asn := binary.BigEndian.Uint32(buf[3:7])
	assert.Equal(t, uint32(65000), asn, "ASN value")
}

// VALIDATES: AC-5 — otcAttrModHandler preserves existing OTC unchanged.
// PREVENTS: Double-stamping or overwriting existing OTC value.
//
// RFC requirement: RFC9234-5-6 positive -- a source route that already carries OTC keeps it unchanged; the set op is ignored so the value is preserved.
func TestOTCAttrModHandlerExistingPreserved(t *testing.T) {
	// Source has OTC = 65001.
	srcOTC := buildOTCAttr(65001)
	asnBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(asnBuf, 65000) // Different ASN in the op.
	ops := []filterapi.AttrOp{{Code: otcAttrCode, Action: filterapi.AttrModSet, Buf: asnBuf}}

	buf, ok := planOTCBytes(srcOTC[:], ops)
	require.True(t, ok, "the handler must plan an emitted OTC attribute")
	newOff := len(buf)

	assert.Equal(t, otcWireLen, newOff, "should copy source OTC (7 bytes)")
	asn := binary.BigEndian.Uint32(buf[3:7])
	assert.Equal(t, uint32(65001), asn, "must preserve source OTC (65001), not op value (65000)")
}

// VALIDATES: AC-10 — otcAttrModHandler handles buffer overflow gracefully.
// PREVENTS: Panic or buffer overrun on small output buffer.
//
// The bound moved with the contract: a handler no longer touches the output
// buffer, so the check now sits in SlotWrite, which is the only code that does.
// The guarantee is the same one the handler used to carry -- a short buffer is
// left untouched and the offset does not advance.
func TestOTCAttrModHandlerOverflow(t *testing.T) {
	asnBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(asnBuf, 65000)
	ops := []filterapi.AttrOp{{Code: otcAttrCode, Action: filterapi.AttrModSet, Buf: asnBuf}}

	edit, id := planOTCAttr(nil, ops)
	require.Equal(t, otcWireLen, edit.SlotSize(id), "the plan needs the full 7-byte OTC")

	buf := make([]byte, 3) // Too small for 7-byte OTC.
	newOff := edit.SlotWrite(id, nil, ops, buf, 0)
	assert.Equal(t, 0, newOff, "should return original offset on overflow")
	assert.Equal(t, make([]byte, 3), buf, "a short buffer must not be written at all")
}

// VALIDATES: OTC egress stamp for Peer destination (not just Customer).
// PREVENTS: Missing OTC stamp for Peer destination per RFC 9234 Section 5.
func TestOTCEgressStampPeer(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: rolePeer},
		"10.0.0.5": {role: rolePeer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", rolePeer)
	setFilterRemoteRole("10.0.0.5", "", rolePeer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), nil)
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5")}
	meta := map[string]any{"src-role": rolePeer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, noOTC, meta, &mods)
	// Peer-to-Peer with no OTC: Gao-Rexford suppresses (src=peer, dest=peer).
	// RFC 9234 Section 3.1: Peer MAY only propagate Customer-learned or local routes to Peer.
	assert.False(t, accept, "peer-to-peer without OTC: Gao-Rexford suppresses")
}

// VALIDATES: OTC egress stamp for RSClient destination.
// PREVENTS: Missing OTC stamp for RSClient per RFC 9234 Section 5.
func TestOTCEgressStampRSClient(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleRS},
		"10.0.0.5": {role: roleRS},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.5", "", roleRSClient)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), []byte{24, 10, 2, 2})
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	// dest.LocalAS is the reactor-supplied effective per-peer local AS used to stamp OTC.
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5"), LocalAS: 65000}
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, noOTC, meta, &mods)
	assert.True(t, accept, "route to RS-client should be accepted")

	ops := mods.Ops()
	require.Len(t, ops, 1, "should write exactly one AttrOp for RS-client dest")
	assert.Equal(t, otcAttrCode, ops[0].Code)
	asn := binary.BigEndian.Uint32(ops[0].Buf)
	assert.Equal(t, uint32(65000), asn)
}

// VALIDATES: OTC egress stamp skipped when localASN is 0 (not configured).
// PREVENTS: Stamping with ASN 0 when local-as is missing from config.
func TestOTCEgressStampLocalASNZero(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.5": {role: roleProvider},
	}, nil) // localASN = 0
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.5", "", roleCustomer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	noOTC := buildTestPayload(buildTestAttrs(0), nil)
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5")}
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, noOTC, meta, &mods)
	assert.True(t, accept)
	assert.Equal(t, 0, mods.Len(), "no mod when localASN is 0")
}

// TestOTCEgressStampFailClosedObservability is the AC-4 fail-closed proof
// (plan/spec-fixit-local-asn-config-key.md, ai/rules/evidence.md):
// when a Customer/Peer/RS-client destination has no local AS (dest.LocalAS==0),
// the OTC stamp is skipped AND the skip is observable (a WARN is emitted), so a
// missing local AS is never a silent, valid-looking zero. Driven from the
// caller entry point OTCEgressFilter, not the guard helper alone.
func TestOTCEgressStampFailClosedObservability(t *testing.T) {
	// Install a capturing WARN-level logger; restore the discard default after.
	var buf bytes.Buffer
	prev := logger()
	ConfigureLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer func() { ConfigureLogger(prev); loggerPtr.Store(slogutil.DiscardLogger()) }()

	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.5": {role: roleProvider},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.5", "", roleCustomer)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	// Carries an NLRI: the fail-closed WARN under test lives in the stamping
	// block, which RFC 9234 Section 5 only reaches for an advertised route.
	noOTC := buildTestPayload(buildTestAttrs(0), []byte{24, 10, 2, 2})
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	// dest.LocalAS deliberately 0: a peer with no local AS cannot be established
	// (config parsing rejects it), so a zero here is a wiring failure, not "AS 0".
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5"), LocalAS: 0}
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, noOTC, meta, &mods)
	assert.True(t, accept, "route still accepted; only the stamp is skipped")
	assert.Equal(t, 0, mods.Len(), "no OTC stamped when dest.LocalAS is 0")
	assert.Contains(t, buf.String(), "OTC egress stamp skipped",
		"fail-closed: a missing local AS must be observable, not a silent zero")
}

// VALIDATES: isPayloadUnicast handles extended-length MP_REACH_NLRI.
// PREVENTS: Wrong family detection on extended-length attributes.
func TestIsPayloadUnicastExtendedLength(t *testing.T) {
	origin := []byte{0x40, 0x01, 0x01, 0x00} // ORIGIN = IGP

	// Build extended-length MP_REACH_NLRI (flags=0x90: Optional + ExtLength).
	// Format: flags(1) + type(1) + len(2) + AFI(2) + SAFI(1) + nhlen(1).
	mpReach := make([]byte, 8)
	mpReach[0] = 0x80 | 0x10 // Optional + Extended Length
	mpReach[1] = mpReachAttrCode
	binary.BigEndian.PutUint16(mpReach[2:4], 4) // length: AFI(2)+SAFI(1)+nhlen(1)
	binary.BigEndian.PutUint16(mpReach[4:6], 1) // AFI = IPv4
	mpReach[6] = 1                              // SAFI = unicast
	mpReach[7] = 0                              // nhlen = 0

	attrs := make([]byte, 0, len(origin)+len(mpReach))
	attrs = append(attrs, origin...)
	attrs = append(attrs, mpReach...)
	payload := buildTestPayload(attrs, nil)
	assert.True(t, isPayloadUnicast(payload), "extended-length IPv4 unicast MP_REACH")

	// Non-unicast with extended length.
	mpReach[6] = 2 // SAFI = multicast
	attrs2 := make([]byte, 0, len(origin)+len(mpReach))
	attrs2 = append(attrs2, origin...)
	attrs2 = append(attrs2, mpReach...)
	payload2 := buildTestPayload(attrs2, nil)
	assert.False(t, isPayloadUnicast(payload2), "extended-length IPv4 multicast MP_REACH")
}

// VALIDATES: isPayloadUnicast handles truncated MP_REACH (attrLen < 3).
// PREVENTS: Panic or wrong result on malformed MP_REACH.
func TestIsPayloadUnicastTruncatedMPReach(t *testing.T) {
	origin := []byte{0x40, 0x01, 0x01, 0x00} // ORIGIN = IGP

	// MP_REACH with attrLen=2 (too short for AFI+SAFI).
	mpReach := []byte{0x80 | 0x40, mpReachAttrCode, 2, 0x00, 0x01}
	attrs := make([]byte, 0, len(origin)+len(mpReach))
	attrs = append(attrs, origin...)
	attrs = append(attrs, mpReach...)
	payload := buildTestPayload(attrs, nil)
	assert.True(t, isPayloadUnicast(payload), "truncated MP_REACH treated as unicast (fail-open)")
}

// VALIDATES: RFC 9234 Section 5 egress rule 2 is unconditional on wire-bytes OTC.
// PREVENTS: OTC-bearing routes leaking to Provider/Peer/RS when source has no role config.
//
// RFC requirement: RFC9234-5-5 positive -- a route already carrying OTC is suppressed (not propagated) to a Provider, Peer, or RS destination.
// RFC requirement: RFC9234-5-5 negative -- an OTC route to a Customer, and a route without OTC to a Provider, are not suppressed, so the rule is scoped.
// RFC requirement: RFC9234-5-11 positive -- a route carrying OTC is still withheld from a Provider, a Peer and an RS when the operator configures no role for its source, so leaving that role out does not turn the suppression off.
func TestOTCEgressWireBytesCheck(t *testing.T) {
	// Only destination peer has role config. Source peer has none.
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.200": {role: roleCustomer},
		"10.0.0.201": {role: roleProvider},
		"10.0.0.202": {role: rolePeer},
		"10.0.0.203": {role: roleRSClient},
	}, nil)
	setFilterRemoteRole("10.0.0.200", "", roleProvider)
	setFilterRemoteRole("10.0.0.201", "", roleCustomer)
	setFilterRemoteRole("10.0.0.202", "", rolePeer)
	setFilterRemoteRole("10.0.0.203", "", roleRS)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.50")}
	withOTC := buildTestPayload(buildTestAttrs(65001), nil)
	noOTC := buildTestPayload(buildTestAttrs(0), nil)

	// Route WITH OTC to Provider: MUST NOT propagate (RFC 9234 Section 5 egress rule 2).
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.200")}
	assert.False(t, OTCEgressFilter(src, dest, withOTC, nil, nil), "OTC to provider: suppress")

	// Route WITH OTC to Peer: MUST NOT propagate.
	dest = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.202")}
	assert.False(t, OTCEgressFilter(src, dest, withOTC, nil, nil), "OTC to peer: suppress")

	// Route WITH OTC to RS: MUST NOT propagate.
	dest = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.203")}
	assert.False(t, OTCEgressFilter(src, dest, withOTC, nil, nil), "OTC to RS: suppress")

	// Route WITH OTC to Customer: allowed (downstream).
	dest = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.201")}
	assert.True(t, OTCEgressFilter(src, dest, withOTC, nil, nil), "OTC to customer: allow")

	// Route WITHOUT OTC to Provider: allowed (no OTC, no filtering from unconfigured src).
	dest = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.200")}
	assert.True(t, OTCEgressFilter(src, dest, noOTC, nil, nil), "no OTC to provider: allow")
}

// TestOTCIngressMalformedTreatAsWithdraw drives the bgp-role:otc-ingress filter
// with a malformed OTC (length 3) on an UPDATE that announces a prefix, and
// asserts the filter answers the withdraw verdict, RFC 9234 Section 5's
// treat-as-withdraw (RFC 7606 Section 2), never a drop or an accept. The import
// step applies that verdict as the UPDATE rewritten to the withdrawal of its
// routes, the NLRI in the withdrawn section and no path attribute; the engine
// test that proves the rewrite is reactor TestWithdrawVerdictReactorRails.
//
// RFC requirement: RFC9234-5-12 positive -- a malformed OTC on an UPDATE announcing a prefix is answered with the withdraw verdict, the treat-as-withdraw the import step applies, not a drop and not an accept.
func TestOTCIngressMalformedTreatAsWithdraw(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleCustomer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleProvider)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	// ORIGIN + malformed OTC (length 3, not the required 4).
	attrs := []byte{0x40, 0x01, 0x01, 0x00, 0xC0, 35, 3, 0x00, 0x01, 0x02}
	nlri := []byte{24, 10, 0, 0} // 10.0.0.0/24 announcement
	payload := buildTestPayload(attrs, nlri)

	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}
	out := otcIngressAnswer(t, src, payload)

	require.Equal(t, sdk.FilterWithdraw, out.Action,
		"treat-as-withdraw: the announced prefix is withdrawn, the message is neither dropped nor accepted")
	assert.Empty(t, out.Sets, "a withdrawal carries no path attribute, so the answer sets none")
}

// --- AC-11: OTC is never stamped onto an UPDATE that advertises no route ---
//
// RFC 9234 Section 5 conditions BOTH stamping rules on a route being carried:
// egress "If a route is to be advertised ... then when advertising the route",
// ingress "If a route is received ... then it MUST be added". A withdrawal
// carries no route. Stamping one produced, on the wire, an UPDATE with a path
// attribute and no reachable NLRI -- the shape RFC 4271 Section 4.3 forbids and
// RFC 7606 Section 5.2 makes a receiver distrust (any later attribute error in
// such a message escalates to "session reset"), and which for an MP_UNREACH-only
// message destroys an RFC 4724 End-of-RIB marker.

// buildWithdrawOnlyPayload builds an UPDATE that only withdraws IPv4 prefixes:
// withdrawnLen(2) + withdrawn + attrLen(2)=0, and no NLRI.
func buildWithdrawOnlyPayload(withdrawn []byte) []byte {
	payload := make([]byte, 2+len(withdrawn)+2)
	binary.BigEndian.PutUint16(payload[0:2], uint16(len(withdrawn)))
	copy(payload[2:], withdrawn)
	binary.BigEndian.PutUint16(payload[2+len(withdrawn):], 0)
	return payload
}

// buildMPUnreachAttr builds an MP_UNREACH_NLRI (type 15) attribute carrying
// AFI(2) + SAFI(1) and no withdrawn NLRI (the RFC 4724 End-of-RIB shape).
func buildMPUnreachAttr(afi uint16, safi byte) []byte {
	attr := make([]byte, 6)
	attr[0] = 0x80 // Optional
	attr[1] = mpUnreachAttrCode
	attr[2] = 3 // length: AFI(2) + SAFI(1)
	binary.BigEndian.PutUint16(attr[3:5], afi)
	attr[5] = safi
	return attr
}

// customerEgressPeers configures 10.0.0.1 as our Provider role (so the source is
// our Customer) and 10.0.0.5 as a Customer destination -- the role pair under
// which RFC 9234 Section 5 egress rule 1 demands a stamp for a real route.
func customerEgressPeers(t *testing.T) (src, dest filterapi.PeerFilterInfo) {
	t.Helper()
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.5": {role: roleProvider},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleCustomer)
	setFilterRemoteRole("10.0.0.5", "", roleCustomer)
	t.Cleanup(func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	})
	src = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest = filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5"), LocalAS: 65000}
	return src, dest
}

// VALIDATES: AC-11 -- a pure IPv4 withdrawal toward a Customer queues no OTC.
// PREVENTS: a withdraw-only UPDATE reaching the wire with a 7-byte OTC
// attribute and no NLRI (RFC 4271 Section 4.3; RFC 7606 Section 5.2).
//
// RFC requirement: RFC9234-5-4 negative -- the egress stamping rule does not
// fire for an UPDATE that advertises no route, because "is to be advertised" is
// a condition of the rule and a withdrawal satisfies no part of it.
func TestOTCEgressNoStampOnPureWithdrawal(t *testing.T) {
	src, dest := customerEgressPeers(t)

	// Withdraw 10.1.1.0/24. No path attributes, no NLRI.
	payload := buildWithdrawOnlyPayload([]byte{24, 10, 1, 1})
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, payload, meta, &mods)
	assert.True(t, accept, "a withdrawal is forwarded, it is only not stamped")
	assert.Equal(t, 0, mods.Len(),
		"RFC 9234 Section 5: a withdrawal advertises no route, so no OTC may be added")
}

// VALIDATES: AC-11 -- an MP_UNREACH-only UPDATE toward a Customer queues no OTC.
// PREVENTS: corrupting an RFC 4724 End-of-RIB marker, and putting a
// non-MP_UNREACH attribute on a withdraw-only UPDATE (RFC 7606 Section 5.2).
//
// RFC requirement: RFC9234-5-4 negative -- an MP_UNREACH-only UPDATE carries no
// advertised route, so the egress stamping rule does not fire.
func TestOTCEgressNoStampOnMPUnreachOnly(t *testing.T) {
	src, dest := customerEgressPeers(t)

	// IPv6 unicast withdrawal: in scope by family, but nothing is advertised.
	payload := buildTestPayload(buildMPUnreachAttr(2, 1), nil)
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, payload, meta, &mods)
	assert.True(t, accept, "the withdrawal is forwarded")
	assert.Equal(t, 0, mods.Len(),
		"RFC 9234 Section 5: an MP_UNREACH-only UPDATE advertises no route, so no OTC may be added")
}

// VALIDATES: AC-11 -- the legacy (completely empty) End-of-RIB marker is not
// stamped. RFC 7606 Section 5.2 names this encoding explicitly.
// PREVENTS: an EoR relayed through the route-server rail
// (reactor_notify.go:576 gates only on message type) acquiring an OTC
// attribute, which would stop it being an End-of-RIB marker at all.
func TestOTCEgressNoStampOnLegacyEndOfRIB(t *testing.T) {
	src, dest := customerEgressPeers(t)

	// RFC 4724 legacy EoR: withdrawnLen=0, attrLen=0, no NLRI.
	payload := []byte{0x00, 0x00, 0x00, 0x00}
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, payload, meta, &mods)
	assert.True(t, accept, "the marker is forwarded")
	assert.Equal(t, 0, mods.Len(),
		"an End-of-RIB marker advertises no route and must not gain an attribute")
}

// VALIDATES: AC-11 -- the gate is scoped to withdrawals: an UPDATE that both
// withdraws and announces IS an advertisement and MUST still be stamped.
// PREVENTS: the advertisement gate over-reaching into a mixed UPDATE and
// silently dropping a mandatory stamp (the false-negative direction, which
// would let a route reach a Customer with no OTC to catch a later leak).
//
// RFC requirement: RFC9234-5-4 positive -- an UPDATE carrying reachable NLRI
// toward a Customer is stamped with the local AS even when it also withdraws.
func TestOTCEgressStampsMixedWithdrawAndAnnounce(t *testing.T) {
	src, dest := customerEgressPeers(t)

	// withdrawnLen=4 (10.1.1.0/24) + attrs(ORIGIN) + NLRI 10.2.2.0/24.
	withdrawn := []byte{24, 10, 1, 1}
	attrs := buildTestAttrs(0)
	nlri := []byte{24, 10, 2, 2}
	payload := make([]byte, 0, 2+len(withdrawn)+2+len(attrs)+len(nlri))
	payload = binary.BigEndian.AppendUint16(payload, uint16(len(withdrawn)))
	payload = append(payload, withdrawn...)
	payload = binary.BigEndian.AppendUint16(payload, uint16(len(attrs)))
	payload = append(payload, attrs...)
	payload = append(payload, nlri...)

	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, payload, meta, &mods)
	assert.True(t, accept, "the route is advertised to the Customer")
	ops := mods.Ops()
	require.Len(t, ops, 1, "a mixed UPDATE still advertises a route, so it MUST be stamped")
	assert.Equal(t, otcAttrCode, ops[0].Code)
	assert.Equal(t, uint32(65000), binary.BigEndian.Uint32(ops[0].Buf),
		"stamped with the local AS")
}

// VALIDATES: AC-11 (ingress half) -- a pure withdrawal from a Provider is not
// rewritten to carry OTC.
// PREVENTS: the ingress stamp turning a withdraw-only UPDATE into one with
// an OTC attribute and no NLRI before it ever reaches the RIB.
//
// RFC requirement: RFC9234-5-3 negative -- the ingress stamping rule acts on "a
// route ... received"; a withdrawal carries none, so nothing is stamped.
func TestOTCIngressNoStampOnPureWithdrawal(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		// our role customer => 10.0.0.1 IS our Provider, the role that stamps.
		"10.0.0.1": {role: roleCustomer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleProvider)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	payload := buildWithdrawOnlyPayload([]byte{24, 10, 1, 1})
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}

	out := otcIngressAnswer(t, src, payload)
	assert.NotEqual(t, sdk.FilterWithdraw, out.Action, "the withdrawal is accepted")
	_, stamped := answerOTC(t, out)
	assert.False(t, stamped,
		"RFC 9234 Section 5: a withdrawal carries no received route, so no OTC is added")
}

// VALIDATES: AC-11 (ingress half) -- an MP_UNREACH-only UPDATE from a Provider
// is not rewritten to carry OTC.
// PREVENTS: the same ingress rewrite for the multiprotocol withdrawal shape.
//
// RFC requirement: RFC9234-5-3 negative -- an MP_UNREACH-only UPDATE carries no
// received route, so the ingress stamping rule does not fire.
func TestOTCIngressNoStampOnMPUnreachOnly(t *testing.T) {
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleCustomer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleProvider)
	defer func() {
		setFilterState(nil, nil)
		testRun.filterMu.Lock()
		testRun.filterRemoteRoles = nil
		testRun.filterMu.Unlock()
	}()

	payload := buildTestPayload(buildMPUnreachAttr(2, 1), nil)
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}

	out := otcIngressAnswer(t, src, payload)
	assert.NotEqual(t, sdk.FilterWithdraw, out.Action, "the withdrawal is accepted")
	_, stamped := answerOTC(t, out)
	assert.False(t, stamped,
		"RFC 9234 Section 5: an MP_UNREACH-only UPDATE carries no received route")
}

// --- Family scoping for the withdrawal shape (MP_UNREACH_NLRI) ---

// VALIDATES: isPayloadUnicast reads the family from MP_UNREACH_NLRI when the
// UPDATE only withdraws, so the AFI 1/2 + SAFI 1 scoping holds for withdrawals.
// PREVENTS: the previous behavior, where inspecting only MP_REACH (type 14)
// made EVERY MP_UNREACH-only UPDATE fall through to "no MP_REACH found: IPv4
// unicast" -- so a VPNv4, EVPN or flowspec withdrawal was processed as unicast.
//
// RFC requirement: RFC9234-5-10 positive -- the OTC procedures are not applied
// to address families outside AFI 1/2 SAFI 1 when the family is carried by
// MP_UNREACH_NLRI rather than MP_REACH_NLRI.
func TestIsPayloadUnicastMPUnreachFamily(t *testing.T) {
	tests := []struct {
		name string
		afi  uint16
		safi byte
		want bool
	}{
		{"ipv4_unicast_withdrawal", 1, 1, true},
		{"ipv6_unicast_withdrawal", 2, 1, true},
		{"ipv4_multicast_withdrawal", 1, 2, false},
		{"ipv4_vpn_withdrawal", 1, 128, false},
		{"ipv6_vpn_withdrawal", 2, 128, false},
		{"ipv4_flow_withdrawal", 1, 133, false},
		{"l2vpn_evpn_withdrawal", 25, 70, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := buildTestPayload(buildMPUnreachAttr(tt.afi, tt.safi), nil)
			assert.Equal(t, tt.want, isPayloadUnicast(payload))
		})
	}

	t.Run("mp_reach_wins_over_mp_unreach", func(t *testing.T) {
		// Attribute order must not decide: MP_REACH carries the advertised
		// routes the procedures act on, so it wins wherever it appears.
		unreachFirst := append(buildMPUnreachAttr(1, 128), buildMPReachAttr(1, 1)...)
		assert.True(t, isPayloadUnicast(buildTestPayload(unreachFirst, nil)),
			"MP_REACH (unicast) must win over an MP_UNREACH for another family")

		reachFirst := append(buildMPReachAttr(1, 128), buildMPUnreachAttr(1, 1)...)
		assert.False(t, isPayloadUnicast(buildTestPayload(reachFirst, nil)),
			"MP_REACH (vpn) must win over an MP_UNREACH for unicast")
	})
}

// VALIDATES: RFC 9234 Section 5's family scoping applied end-to-end to a
// non-unicast withdrawal through the egress filter.
// PREVENTS: a VPNv4 withdrawal being processed by the OTC procedures at all --
// the MUST NOT in "MUST NOT be applied to other address families by default".
func TestOTCEgressNonUnicastWithdrawalNotProcessed(t *testing.T) {
	src, dest := customerEgressPeers(t)

	// VPNv4 (AFI 1, SAFI 128) withdrawal.
	payload := buildTestPayload(buildMPUnreachAttr(1, 128), nil)
	meta := map[string]any{"src-role": roleCustomer}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, payload, meta, &mods)
	assert.True(t, accept, "non-unicast is always accepted")
	assert.Equal(t, 0, mods.Len(),
		"RFC 9234 Section 5: the OTC procedures MUST NOT be applied to other address families")
}

// TestOTCNonUnicastWithdrawalSkipsOTCProcedures is the DISCRIMINATING proof for
// the MP_UNREACH family gate, and exists because the obvious assertion is
// vacuous.
//
// Asserting "no OTC stamped" on a non-unicast withdrawal proves nothing about
// the family gate: the advertisement gate already suppresses the stamp for
// every withdrawal of every family, so that assertion stays green with the
// family fix reverted. Verified, not assumed -- replacing `mpUnreachAttrCode`
// with an unused code in isPayloadUnicast leaves such a test passing while
// TestIsPayloadUnicastMPUnreachFamily goes red.
//
// The two outcomes below are reachable ONLY through the family gate, because
// each is produced by an OTC procedure that a withdrawal can still trigger:
//   - egress rule 2 suppression (RFC 9234 Section 5): would drop the withdrawal
//   - ingress leak detection (rule 1): would reject it
//
// Both are real harm, not bookkeeping: a suppressed or rejected withdrawal
// leaves the peer holding a route we meant to remove.
//
// VALIDATES: RFC 9234 Section 5 family scoping for the withdrawal shape.
// PREVENTS: OTC procedures running on VPNv4/EVPN/flowspec withdrawals, which
// inspecting only MP_REACH (type 14) allowed -- every MP_UNREACH-only UPDATE
// fell through to "no MP_REACH found: IPv4 unicast".
//
// RFC requirement: RFC9234-5-10 positive -- the OTC procedures are not applied
// to address families outside AFI 1/2 SAFI 1 when the family is carried by
// MP_UNREACH_NLRI.
func TestOTCNonUnicastWithdrawalSkipsOTCProcedures(t *testing.T) {
	t.Run("egress_rule_2_does_not_suppress", func(t *testing.T) {
		setFilterState(map[string]*peerRoleConfig{
			"10.0.0.1": {role: roleProvider},
			// our role customer => 10.0.0.5 IS our Provider, the role that
			// egress rule 2 suppresses an OTC-carrying route towards.
			"10.0.0.5": {role: roleCustomer},
		}, nil)
		setFilterRemoteRole("10.0.0.1", "", roleCustomer)
		setFilterRemoteRole("10.0.0.5", "", roleProvider)
		t.Cleanup(func() {
			setFilterState(nil, nil)
			testRun.filterMu.Lock()
			testRun.filterRemoteRoles = nil
			testRun.filterMu.Unlock()
		})

		// VPNv4 (AFI 1, SAFI 128) withdrawal that also carries OTC.
		otc := buildOTCAttr(65001)
		attrs := append(buildMPUnreachAttr(1, 128), otc[:]...)
		payload := buildTestPayload(attrs, nil)

		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
		dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5"), LocalAS: 65000}

		var mods filterapi.ModAccumulator
		accept := OTCEgressFilter(src, dest, payload, nil, &mods)
		assert.True(t, accept,
			"RFC 9234 Section 5: the procedures MUST NOT be applied to other address "+
				"families, so a VPNv4 withdrawal is not suppressed by the OTC-present rule")
	})

	t.Run("ingress_rule_1_does_not_reject", func(t *testing.T) {
		setFilterState(map[string]*peerRoleConfig{
			// our role provider => 10.0.0.1 IS our Customer, and OTC received
			// from a Customer is a leak -- for unicast only.
			"10.0.0.1": {role: roleProvider},
		}, nil)
		setFilterRemoteRole("10.0.0.1", "", roleCustomer)
		t.Cleanup(func() {
			setFilterState(nil, nil)
			testRun.filterMu.Lock()
			testRun.filterRemoteRoles = nil
			testRun.filterMu.Unlock()
		})

		otc := buildOTCAttr(65002)
		attrs := append(buildMPUnreachAttr(25, 70), otc[:]...) // l2vpn/evpn
		payload := buildTestPayload(attrs, nil)

		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}
		out := otcIngressAnswer(t, src, payload)
		assert.NotEqual(t, sdk.FilterWithdraw, out.Action,
			"an EVPN withdrawal carrying OTC is outside the OTC procedures and "+
				"must not be rejected as a route leak")
		_, stamped := answerOTC(t, out)
		assert.False(t, stamped, "and it is not rewritten")
	})
}

// TestOTCNotStampedWithoutReachableNLRI is the proof for the STRICT form of the
// gate, and the reason the three RFC-tagged fixtures were corrected to carry
// NLRI (rfc-test-change-approved, 2026-07-27).
//
// The payload here is the shape those fixtures used to have: path attributes
// present, no NLRI field, no MP_REACH, nothing withdrawn. It advertises no
// route, so RFC 9234 Section 5 raises no stamping obligation for it -- "if a
// route is to be advertised" and "if a route is received" are both unsatisfied.
// While the fixtures asserted a stamp on this shape, the gate could not be
// tightened past "would adding an attribute newly break this message", and the
// shape stayed stamped.
//
// This test is what keeps the strict form: loosening the gate to admit an
// UPDATE that merely carries some non-MP_UNREACH attribute turns both subtests
// red.
//
// VALIDATES: OTC is stamped only onto an UPDATE that advertises reachable NLRI.
// PREVENTS: reintroducing a stamp on an UPDATE with attributes and no route,
// which RFC 7606 Section 5.2 already classes as one whose NLRI a receiver
// cannot trust.
func TestOTCNotStampedWithoutReachableNLRI(t *testing.T) {
	// Sanity: the predicate itself, so a failure below is unambiguous.
	t.Run("predicate", func(t *testing.T) {
		assert.False(t, payloadAdvertisesNLRI(buildTestPayload(buildTestAttrs(0), nil)),
			"attributes with no NLRI advertise no route")
		assert.True(t, payloadAdvertisesNLRI(buildTestPayload(buildTestAttrs(0), []byte{24, 10, 2, 2})),
			"the same attributes plus an NLRI field DO advertise a route")
	})

	t.Run("egress_to_customer", func(t *testing.T) {
		src, dest := customerEgressPeers(t)
		payload := buildTestPayload(buildTestAttrs(0), nil)

		var mods filterapi.ModAccumulator
		accept := OTCEgressFilter(src, dest, payload, map[string]any{"src-role": roleCustomer}, &mods)
		assert.True(t, accept, "the UPDATE is still forwarded")
		assert.Equal(t, 0, mods.Len(),
			"RFC 9234 Section 5: no route is advertised, so no OTC may be added")
	})

	t.Run("ingress_from_provider", func(t *testing.T) {
		setFilterState(map[string]*peerRoleConfig{
			// our role customer => 10.0.0.1 IS our Provider, the role that stamps.
			"10.0.0.1": {role: roleCustomer},
		}, nil)
		setFilterRemoteRole("10.0.0.1", "", roleProvider)
		t.Cleanup(func() {
			setFilterState(nil, nil)
			testRun.filterMu.Lock()
			testRun.filterRemoteRoles = nil
			testRun.filterMu.Unlock()
		})

		payload := buildTestPayload(buildTestAttrs(0), nil)
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}

		out := otcIngressAnswer(t, src, payload)
		assert.NotEqual(t, sdk.FilterWithdraw, out.Action, "the UPDATE is still accepted")
		_, stamped := answerOTC(t, out)
		assert.False(t, stamped,
			"RFC 9234 Section 5: no route is received, so the payload is not rewritten")
	})
}

// VALIDATES: spec-fixit-send-community-suppress-ignored AC-6, AC-7 --
// otcAttrModHandler no longer ignores AttrModSuppress. With a source OTC the
// suppression is refused, because RFC 9234 Section 5 requires a set OTC to be
// preserved unchanged; with no source OTC it prevents the attribute being
// created.
// PREVENTS: the blind spot that shipped a fail-open in the community handler.
// Reading AttrModSet alone consumed a Suppress operation and re-emitted the
// attribute in silence, so the next producer to suppress code 35 would have
// rediscovered the same defect rather than seeing a line naming the refusal.
func TestOTCSuppressRefusedAndPreserved(t *testing.T) {
	otc := buildOTCAttr(65001)

	t.Run("present-source-is-preserved-unchanged", func(t *testing.T) {
		ops := []filterapi.AttrOp{
			{Code: otcAttrCode, Action: filterapi.AttrModSuppress},
		}
		out, ok := planOTCBytes(otc[:], ops)
		require.True(t, ok,
			"RFC 9234 Section 5: a set OTC attribute MUST be preserved unchanged, so the plan must not drop it")
		assert.Equal(t, otc[:], out,
			"the preserved attribute is byte-identical to the source")
	})

	t.Run("absent-source-is-not-created", func(t *testing.T) {
		var asn [otcAttrLen]byte
		binary.BigEndian.PutUint32(asn[:], 65002)
		ops := []filterapi.AttrOp{
			{Code: otcAttrCode, Action: filterapi.AttrModSet, Buf: asn[:]},
			{Code: otcAttrCode, Action: filterapi.AttrModSuppress},
		}
		_, ok := planOTCBytes(nil, ops)
		assert.False(t, ok,
			"nothing is yet set, so the later Suppress overrides the Set and no OTC is emitted")
	})

	t.Run("set-after-suppress-still-creates", func(t *testing.T) {
		var asn [otcAttrLen]byte
		binary.BigEndian.PutUint32(asn[:], 65002)
		ops := []filterapi.AttrOp{
			{Code: otcAttrCode, Action: filterapi.AttrModSuppress},
			{Code: otcAttrCode, Action: filterapi.AttrModSet, Buf: asn[:]},
		}
		out, ok := planOTCBytes(nil, ops)
		require.True(t, ok, "the later Set must win over the earlier Suppress")
		want := buildOTCAttr(65002)
		assert.Equal(t, want[:], out)
	})
}
