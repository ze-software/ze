package update

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/raw/yang" // blank import: registers ze-raw-cmd.yang (send bgp selector leaf) for pluginserver.NewServer
	evpn "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/evpn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/flowspec" // blank import: registers the FlowSpec families and NLRI encoder
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/labeled"  // blank import: registers InProcessNLRIDecoder
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mup"      // blank import: registers the MUP NLRI encoder
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mvpn"     // blank import: registers the MVPN NLRI encoder
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/srpolicy"
	vplspkg "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpls"
	vpn "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpn"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/flowspec"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// testExtractOrigin extracts Origin from Wire for testing.
func testExtractOrigin(t *testing.T, wire *attribute.AttributesWire) uint8 {
	t.Helper()
	attrs, err := wire.All()
	require.NoError(t, err)
	for _, a := range attrs {
		if o, ok := a.(attribute.Origin); ok {
			return uint8(o)
		}
	}
	t.Fatal("Origin not found in Wire")
	return 0
}

// testExtractMED extracts MED from Wire for testing.
func testExtractMED(t *testing.T, wire *attribute.AttributesWire) uint32 {
	t.Helper()
	attrs, err := wire.All()
	require.NoError(t, err)
	for _, a := range attrs {
		if m, ok := a.(attribute.MED); ok {
			return uint32(m)
		}
	}
	t.Fatal("MED not found in Wire")
	return 0
}

// testExtractLocalPref extracts LocalPref from Wire for testing.
func testExtractLocalPref(t *testing.T, wire *attribute.AttributesWire) uint32 {
	t.Helper()
	attrs, err := wire.All()
	require.NoError(t, err)
	for _, a := range attrs {
		if lp, ok := a.(attribute.LocalPref); ok {
			return uint32(lp)
		}
	}
	t.Fatal("LocalPref not found in Wire")
	return 0
}

// testExtractCommunities extracts Communities from Wire for testing.
func testExtractCommunities(t *testing.T, wire *attribute.AttributesWire) []uint32 {
	t.Helper()
	attrs, err := wire.All()
	require.NoError(t, err)
	for _, a := range attrs {
		if comms, ok := a.(attribute.Communities); ok {
			result := make([]uint32, len(comms))
			for i, c := range comms {
				result[i] = uint32(c)
			}
			return result
		}
	}
	return nil
}

// testExtractLargeCommunities extracts LargeCommunities from Wire for testing.
func testExtractLargeCommunities(t *testing.T, wire *attribute.AttributesWire) []bgptypes.LargeCommunity {
	t.Helper()
	attrs, err := wire.All()
	require.NoError(t, err)
	for _, a := range attrs {
		if lcs, ok := a.(attribute.LargeCommunities); ok {
			return lcs
		}
	}
	return nil
}

// testExtractExtCommunities extracts ExtendedCommunities from Wire for testing.
func testExtractExtCommunities(t *testing.T, wire *attribute.AttributesWire) []attribute.ExtendedCommunity {
	t.Helper()
	attrs, err := wire.All()
	require.NoError(t, err)
	for _, a := range attrs {
		if ecs, ok := a.(attribute.ExtendedCommunities); ok {
			return ecs
		}
	}
	return nil
}

// testHasOrigin checks if Origin exists in Wire.
func testHasOrigin(t *testing.T, wire *attribute.AttributesWire) bool {
	t.Helper()
	if wire == nil {
		return false
	}
	has, err := wire.Has(attribute.AttrOrigin)
	require.NoError(t, err)
	return has
}

// testExtractASPath extracts AS_PATH as []uint32 from Wire for testing.
func testExtractASPath(t *testing.T, wire *attribute.AttributesWire) []uint32 {
	t.Helper()
	if wire == nil {
		return nil
	}
	attrs, err := wire.All()
	require.NoError(t, err)
	for _, a := range attrs {
		if asp, ok := a.(*attribute.ASPath); ok {
			var result []uint32
			for _, seg := range asp.Segments {
				result = append(result, seg.ASNs...)
			}
			return result
		}
	}
	return nil
}

// testExtractFlowSpec decodes WireNLRI back to FlowSpec for test assertions.
// FlowSpec text parsing returns WireNLRI (engine is FlowSpec-agnostic),
// so tests use this helper to verify FlowSpec components.
func testExtractFlowSpec(t *testing.T, n nlri.NLRI) *flowspec.FlowSpec {
	t.Helper()
	wire, ok := n.(*nlri.WireNLRI)
	require.True(t, ok, "expected WireNLRI, got %T", n)
	fs, err := flowspec.ParseFlowSpec(wire.Family(), wire.Bytes())
	require.NoError(t, err)
	return fs
}

// testExtractFlowSpecVPN decodes WireNLRI back to FlowSpecVPN for test assertions.
func testExtractFlowSpecVPN(t *testing.T, n nlri.NLRI) *flowspec.FlowSpecVPN {
	t.Helper()
	wire, ok := n.(*nlri.WireNLRI)
	require.True(t, ok, "expected WireNLRI, got %T", n)
	fsv, err := flowspec.ParseFlowSpecVPN(wire.Family(), wire.Bytes())
	require.NoError(t, err)
	return fsv
}

// testDecodeVPN decodes WireNLRI back to VPN JSON map for test assertions.
// VPN text parsing returns WireNLRI (registry-based encode), so tests use
// this helper to verify VPN fields (RD, prefix, labels).
func testDecodeVPN(t *testing.T, n nlri.NLRI) map[string]any {
	t.Helper()
	wire, ok := n.(*nlri.WireNLRI)
	require.True(t, ok, "expected WireNLRI, got %T", n)
	hexData := hex.EncodeToString(wire.Bytes())
	result, err := vpn.DecodeNLRIHex(wire.Family().String(), hexData, false, false)
	require.NoError(t, err, "VPN decode failed")
	raw, err := json.Marshal(result)
	require.NoError(t, err, "VPN JSON marshal failed")
	var data map[string]any
	err = json.Unmarshal(raw, &data)
	require.NoError(t, err, "VPN JSON parse failed")
	return data
}

// testDecodeEVPN decodes WireNLRI back to EVPN JSON map for test assertions.
// EVPN text parsing returns WireNLRI (registry-based encode), so tests use
// this helper to verify EVPN fields.
func testDecodeEVPN(t *testing.T, n nlri.NLRI) map[string]any {
	t.Helper()
	wire, ok := n.(*nlri.WireNLRI)
	require.True(t, ok, "expected WireNLRI, got %T", n)
	hexData := hex.EncodeToString(wire.Bytes())
	result, err := evpn.DecodeNLRIHex(wire.Family().String(), hexData, false, false)
	require.NoError(t, err, "EVPN decode failed")
	raw, err := json.Marshal(result)
	require.NoError(t, err, "EVPN JSON marshal failed")
	var data []map[string]any
	err = json.Unmarshal(raw, &data)
	require.NoError(t, err, "EVPN JSON parse failed")
	require.Len(t, data, 1, "expected single EVPN route")
	return data[0]
}

// =============================================================================
// Phase 2 TDD: Flat Grammar Tests (no set/add/del on attributes)
// =============================================================================

// TestParseUpdateText_FlatAttributes verifies flat attribute syntax without set keyword.
//
// VALIDATES: AC-7: origin/nhop/med/local-preference parsed without set keyword.
// PREVENTS: Regression to old accumulator-based set syntax.
func TestParseUpdateText_FlatAttributes(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"origin", "igp",
		"med", "100",
		"local-preference", "200",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	wire := result.Groups[0].Wire
	require.NotNil(t, wire)
	assert.Equal(t, uint8(0), testExtractOrigin(t, wire))
	assert.Equal(t, uint32(100), testExtractMED(t, wire))
	assert.Equal(t, uint32(200), testExtractLocalPref(t, wire))

	// Verify next-hop.
	nh := result.Groups[0].NextHop
	assert.True(t, nh.IsExplicit())
	assert.Equal(t, netip.MustParseAddr("10.0.0.1"), nh.Addr)
}

// TestParseUpdateText_FlatListAttributes verifies list attributes without set keyword.
//
// VALIDATES: AC-7: as-path and community parsed flat with comma-separated values.
// PREVENTS: List attributes requiring old set keyword.
func TestParseUpdateText_FlatListAttributes(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"as-path", "65001,65002",
		"community", "65000:100,65000:200",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	wire := result.Groups[0].Wire
	require.NotNil(t, wire)
	assert.Equal(t, []uint32{65001, 65002}, testExtractASPath(t, wire))
	assert.Equal(t, []uint32{0xFDE80064, 0xFDE800C8}, testExtractCommunities(t, wire))
}

// TestParseUpdateText_FlatNhopSelf verifies nhop self without set keyword.
//
// VALIDATES: AC-7: nhop self parsed flat.
// PREVENTS: nhop self requiring set keyword.
func TestParseUpdateText_FlatNhopSelf(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "self",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.True(t, result.Groups[0].NextHop.IsSelf())
}

// TestParseUpdateText_RejectSetKeyword verifies set keyword produces migration hint.
//
// VALIDATES: AC-8: origin set igp rejected with error mentioning set removal.
// PREVENTS: Old accumulator syntax silently working.
func TestParseUpdateText_RejectSetKeyword(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"origin set", []string{"origin", "set", "igp", "nlri", "add", "10.0.0.0/24"}},
		{"med set", []string{"med", "set", "100", "nlri", "add", "10.0.0.0/24"}},
		{"as-path set", []string{"as-path", "set", "65001", "nlri", "add", "10.0.0.0/24"}},
		{"community set", []string{"community", "set", "65000:100", "nlri", "add", "10.0.0.0/24"}},
		{"nhop set", []string{"nhop", "set", "10.0.0.1", "nlri", "add", "10.0.0.0/24"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseUpdateText(tt.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "set")
		})
	}
}

// TestParseUpdateText_RejectMidStreamAttrs verifies attrs after nlri section are rejected.
//
// VALIDATES: AC-9: attributes after first nlri section produce error.
// PREVENTS: Mid-stream attribute modification (old accumulator model).
func TestParseUpdateText_RejectMidStreamAttrs(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"origin", "igp",
		"nlri", "add", "10.0.0.0/24",
		"origin", "egp",
		"nlri", "add", "10.0.1.0/24",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "attributes must precede all nlri sections")
}

// TestParseUpdateText_FlatRD verifies rd without set keyword.
//
// VALIDATES: rd parsed flat as keyword-value.
// PREVENTS: rd requiring set keyword.
func TestParseUpdateText_FlatRD(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "10.0.0.1",
		"rd", "65000:100",
		"label", "100",
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
}

// TestParseUpdateText_FlatLabel verifies label without set keyword.
//
// VALIDATES: label parsed flat as keyword-value.
// PREVENTS: label requiring set keyword.
func TestParseUpdateText_FlatLabel(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "10.0.0.1",
		"label", "100",
		"rd", "65000:200",
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
}

// TestParseUpdateText_FlatPathInfo verifies path-information as per-NLRI-section modifier.
//
// VALIDATES: path-information parsed as in-NLRI modifier (not top-level).
// PREVENTS: path-information requiring set keyword.
func TestParseUpdateText_FlatPathInfo(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "10.0.0.1",
		"nlri", "path-information", "42", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
	assert.Equal(t, uint32(42), result.Groups[0].Announce[0].PathID())
}

// TestParseUpdateText_ShortAlias_Next verifies "next" is accepted as next-hop alias.
//
// VALIDATES: AC-1 — "next" resolves to next-hop.
// PREVENTS: Short alias "next" rejected as unknown token.
func TestParseUpdateText_ShortAlias_Next(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"next", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.True(t, result.Groups[0].NextHop.Addr.IsValid())
}

// TestParseUpdateText_ShortAlias_Pref verifies "pref" is accepted as local-preference alias.
//
// VALIDATES: AC-6 — "pref" resolves to local-preference.
// PREVENTS: Short alias "pref" rejected as unknown token.
func TestParseUpdateText_ShortAlias_Pref(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"pref", "200",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
}

// TestParseUpdateText_ShortAlias_Path verifies "path" is accepted as as-path alias.
//
// VALIDATES: AC-2 — "path" with comma list parsed as AS_PATH.
// PREVENTS: Short alias "path" rejected as unknown token.
func TestParseUpdateText_ShortAlias_Path(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"path", "65001,65002",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
}

// TestParseUpdateText_ShortAlias_SCom verifies "s-com" is accepted as community alias.
//
// VALIDATES: AC-6 — "s-com" resolves to community.
// PREVENTS: Short alias "s-com" rejected as unknown token.
func TestParseUpdateText_ShortAlias_SCom(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"s-com", "65000:100",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
}

// TestParseUpdateText_ShortAlias_LCom verifies "l-com" is accepted as large-community alias.
//
// VALIDATES: AC-6 — "l-com" resolves to large-community.
// PREVENTS: Short alias "l-com" rejected as unknown token.
func TestParseUpdateText_ShortAlias_LCom(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"l-com", "65000:100:200",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
}

// TestParseUpdateText_ShortAlias_ECom verifies "e-com" is accepted as extended-community alias.
//
// VALIDATES: AC-6 — "e-com" resolves to extended-community.
// PREVENTS: Short alias "e-com" rejected as unknown token.
func TestParseUpdateText_ShortAlias_ECom(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"e-com", "origin:65000:1.2.3.4",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
}

// TestParseUpdateText_PathIDModifier verifies info (path-information) inside nlri section.
//
// VALIDATES: AC-5 — "nlri info 42 add 10.0.0.0/24" parsed correctly.
// PREVENTS: info only accepted as top-level keyword.
func TestParseUpdateText_PathIDModifier(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "10.0.0.1",
		"nlri", "info", "42", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
	// Verify path-information was applied to the NLRI
	assert.Equal(t, uint32(42), result.Groups[0].Announce[0].PathID())
}

// TestParseUpdateText_PathIDBothPositionsAgree verifies path-information means
// the same thing before the first nlri section and inside one.
//
// VALIDATES: both positions set the same path identifier on the NLRI, as `rd`
// and `label` already did in both positions.
// PREVENTS: the asymmetry this test used to PIN. It asserted that the top-level
// keyword was refused, so `send bgp <peer> update text path-information 42 ...`
// answered "unexpected token", while the same keyword one section later was
// read. The wire bytes are asserted in update_text_exabgp_test.go
// (TestPathInformationAtTheTopLevelReachesTheNLRI).
func TestParseUpdateText_PathIDBothPositionsAgree(t *testing.T) {
	topLevel, err := ParseUpdateText([]string{
		"path-information", "42",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, topLevel.Groups, 1)
	require.Len(t, topLevel.Groups[0].Announce, 1)

	inSection, err := ParseUpdateText([]string{
		"nhop", "10.0.0.1",
		"nlri", "path-information", "42", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, inSection.Groups, 1)
	require.Len(t, inSection.Groups[0].Announce, 1)

	assert.Equal(t, uint32(42), topLevel.Groups[0].Announce[0].PathID())
	assert.Equal(t, uint32(42), inSection.Groups[0].Announce[0].PathID())
}

// TestParseUpdateText_LongForm_NextHop verifies "next-hop" is accepted alongside legacy "nhop".
//
// VALIDATES: AC-1 — "next-hop" accepted as canonical form.
// PREVENTS: Regression where only "nhop" works.
func TestParseUpdateText_LongForm_NextHop(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"next-hop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.True(t, result.Groups[0].NextHop.Addr.IsValid())
}

// TestParseUpdateText_EmptyInput verifies empty args returns empty result.
//
// VALIDATES: Empty args produces empty Groups, no error.
// PREVENTS: Panic on nil/empty input.
func TestParseUpdateText_EmptyInput(t *testing.T) {
	result, err := ParseUpdateText([]string{})
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Empty(t, result.Groups)
	assert.Empty(t, result.WatchdogName)
}

// TestParseUpdateText_OriginSet verifies origin attribute parsing.
//
// VALIDATES: origin igp/egp/incomplete stores correct value.
// PREVENTS: Origin value misinterpretation.
func TestParseUpdateText_OriginSet(t *testing.T) {
	tests := []struct {
		name   string
		origin string
		want   uint8
	}{
		{"igp", "igp", 0},
		{"egp", "egp", 1},
		{"incomplete", "incomplete", 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseUpdateText([]string{
				"origin", tt.origin,
				"nlri", "add", "10.0.0.0/24",
			})
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)
			require.NotNil(t, result.Groups[0].Wire)
			assert.Equal(t, tt.want, testExtractOrigin(t, result.Groups[0].Wire))
		})
	}
}

// TestParseUpdateText_MultipleAttrs verifies multiple attrs in sequence.
//
// VALIDATES: Multiple per-attribute sections parsed correctly.
// PREVENTS: Only first attribute being parsed.
func TestParseUpdateText_MultipleAttrs(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"origin", "igp",
		"med", "100",
		"local-preference", "200",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	wire := result.Groups[0].Wire
	require.NotNil(t, wire)
	assert.Equal(t, uint8(0), testExtractOrigin(t, wire))
	assert.Equal(t, uint32(100), testExtractMED(t, wire))
	assert.Equal(t, uint32(200), testExtractLocalPref(t, wire))
}

// TestParseUpdateText_CommunitySet verifies community parsing.
//
// VALIDATES: Community list parsed in various formats.
// PREVENTS: Community parsing failures.
func TestParseUpdateText_CommunitySet(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"community", "[65000:100", "65000:200]",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	comms := testExtractCommunities(t, result.Groups[0].Wire)
	require.Len(t, comms, 2)
	assert.Equal(t, uint32(65000<<16|100), comms[0])
	assert.Equal(t, uint32(65000<<16|200), comms[1])
}

// TestParseUpdateText_CommunityCloseOnLastValue proves a list that opens with
// a lone `[` and closes on its last value, `community [ 54591:123]`, ends at
// that value.
//
// VALIDATES: the values before the closing bracket are the list, and the
// words after it (`nlri add ...`) are parsed as the rest of the command.
// ExaBGP's 4.2 qa/api api-vpls script writes its lists this way.
// PREVENTS: the bracketed value being refused as a malformed community, and
// the list swallowing every word after it.
func TestParseUpdateText_CommunityCloseOnLastValue(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want []uint32
	}{
		{"one value", []string{"community", "[", "54591:123]", "nlri", "add", "10.0.0.0/24"}, []uint32{54591<<16 | 123}},
		{"two values", []string{"community", "[", "65000:100", "65000:200]", "nlri", "add", "10.0.0.0/24"}, []uint32{65000<<16 | 100, 65000<<16 | 200}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := ParseUpdateText(tc.args)
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)
			assert.Equal(t, tc.want, testExtractCommunities(t, result.Groups[0].Wire))
		})
	}
}

// TestParseUpdateText_CommunityWellKnownNames verifies that ALL IANA
// well-known community names parse via "update text", not just the 3
// (no-export, no-advertise, no-export-subconfed) parseCommunityText used to
// hardcode. Regression test for a bug found by spec-as112-3: a watchdog-gated
// route configured with "community [ nopeer ]" (RFC 3765, ze-bgp-conf.yang:237)
// parses fine at config-load time (attribute.ParseCommunity), but the SAME
// text re-parsed on watchdog announce replay (bgp.FormatAnnounceCommand ->
// "update text ... community [nopeer] ...") used to fail with "invalid
// community format: nopeer (expected ASN:value)", silently dropping the
// route instead of announcing it. parseCommunityText now delegates to
// attribute.ParseCommunity so both paths share one well-known-name table.
//
// VALIDATES: "update text" community keyword accepts any registered
// well-known name (RFC 1997 NO_EXPORT family + RFC 3765 NOPEER), matching
// the config-time parser.
// PREVENTS: watchdog/GR route replay silently dropping a route whose
// configured community isn't one of a hardcoded subset of well-known names.
func TestParseUpdateText_CommunityWellKnownNames(t *testing.T) {
	cases := []struct {
		name string
		want uint32
	}{
		{"no-export", 0xFFFFFF01},
		{"no-advertise", 0xFFFFFF02},
		{"no-export-subconfed", 0xFFFFFF03},
		{"nopeer", 0xFFFFFF04},
		{"blackhole", 0xFFFF029A},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := ParseUpdateText([]string{
				"community", tc.name,
				"nlri", "add", "10.0.0.0/24",
			})
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)

			comms := testExtractCommunities(t, result.Groups[0].Wire)
			require.Len(t, comms, 1)
			assert.Equal(t, tc.want, comms[0])
		})
	}
}

// Accumulator tests (CommunityAdd, CommunityDel, CommunityNotFoundDel, EmptyListOKDel,
// FirstInstanceOnlyDel, ThenAddSet) removed: accumulator model replaced by flat grammar.
// Equivalent functionality covered by TestParseUpdateText_FlatListAttributes and
// TestParseUpdateText_RejectSetKeyword.

// TestParseUpdateText_LargeCommunity verifies large community parsing.
//
// VALIDATES: Large community (ASN:value1:value2) parsed correctly.
// PREVENTS: Large community format errors.
func TestParseUpdateText_LargeCommunity(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"large-community", "[65000:1:2]",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	lcomms := testExtractLargeCommunities(t, result.Groups[0].Wire)
	require.Len(t, lcomms, 1)
	assert.Equal(t, bgptypes.LargeCommunity{GlobalAdmin: 65000, LocalData1: 1, LocalData2: 2}, lcomms[0])
}

// TestParseUpdateText_ExtendedCommunity verifies extended community parsing.
//
// VALIDATES: Extended community parsed correctly.
// PREVENTS: Extended community format errors.
func TestParseUpdateText_ExtendedCommunity(t *testing.T) {
	// Parser supports: origin:ASN:IP, redirect:ASN:target, rate-limit:bps
	result, err := ParseUpdateText([]string{
		"extended-community", "[origin:65000:1.2.3.4]",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	extcomms := testExtractExtCommunities(t, result.Groups[0].Wire)
	require.Len(t, extcomms, 1)
	// Origin: Type 0x00, Subtype 0x03, 2-byte ASN + IPv4
	// 65000 = 0xFDE8 → bytes [0xFD, 0xE8]
	// 1.2.3.4 → bytes [1, 2, 3, 4]
	assert.Equal(t, attribute.ExtendedCommunity{0x00, 0x03, 0xfd, 0xe8, 1, 2, 3, 4}, extcomms[0])
}

// TestParseUpdateText_RejectAddOnAttributes verifies add on attributes returns error.
//
// VALIDATES: add keyword rejected on attributes with migration hint.
// PREVENTS: Silent acceptance of accumulator syntax.
func TestParseUpdateText_RejectAddOnAttributes(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"origin", []string{"origin", "add", "igp", "nlri", "add", "10.0.0.0/24"}},
		{"med", []string{"med", "add", "100", "nlri", "add", "10.0.0.0/24"}},
		{"local-preference", []string{"local-preference", "add", "100", "nlri", "add", "10.0.0.0/24"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseUpdateText(tt.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "keyword removed")
		})
	}
}

// Accumulator tests removed: ScalarDelConditional, ScalarDelClearsAttribute, ASPathAdd,
// ASPathDelValue, ASPathDelClear, ASPathDelNotFound — accumulator model replaced by flat grammar.
// Equivalent rejection tests in TestParseUpdateText_RejectSetKeyword and RejectAddOnAttributes.

// TestParseUpdateText_NLRISectionBasic verifies basic NLRI add.
//
// VALIDATES: nlri <family> add <prefix> creates group.
// PREVENTS: Basic NLRI parsing failures.
func TestParseUpdateText_NLRISectionBasic(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	g := result.Groups[0]
	assert.Equal(t, family.IPv4Unicast, g.Family)
	require.Len(t, g.Announce, 1)
	assert.Equal(t, "10.0.0.0/24", g.Announce[0].String())
	assert.Empty(t, g.Withdraw)
}

// TestParseUpdateText_NLRIMultiplePrefixes verifies multiple prefixes.
//
// VALIDATES: Multiple prefixes in single nlri section.
// PREVENTS: Only first prefix being parsed.
func TestParseUpdateText_NLRIMultiplePrefixes(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nlri", "add", "10.0.0.0/24", "10.0.1.0/24", "10.0.2.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 3)
}

// TestParseUpdateText_NLRIMixedAddDel verifies mixed add/del.
//
// VALIDATES: add X del Y in same section produces both lists.
// PREVENTS: add/del mode confusion.
func TestParseUpdateText_NLRIMixedAddDel(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nlri", "add", "10.0.0.0/24", "del", "10.0.1.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	g := result.Groups[0]
	require.Len(t, g.Announce, 1)
	require.Len(t, g.Withdraw, 1)
	assert.Equal(t, "10.0.0.0/24", g.Announce[0].String())
	assert.Equal(t, "10.0.1.0/24", g.Withdraw[0].String())
}

// TestParseUpdateText_NLRIWithdrawOnly verifies del-only section.
//
// VALIDATES: nlri <family> del <prefix> works without add.
// PREVENTS: Requiring add before del.
func TestParseUpdateText_NLRIWithdrawOnly(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nlri", "del", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	g := result.Groups[0]
	assert.Empty(t, g.Announce)
	require.Len(t, g.Withdraw, 1)
	assert.Equal(t, "10.0.0.0/24", g.Withdraw[0].String())
}

// TestParseUpdateText_NLRIPrefixKeyword verifies "prefix" type keyword is skipped.
//
// VALIDATES: "nlri <family> add prefix <cidr>" works (keyword from NLRI String()).
// PREVENTS: bgp-rs withdrawal command failing due to "prefix" token in CIDR position.
func TestParseUpdateText_NLRIPrefixKeyword(t *testing.T) {
	// With prefix keyword (as generated by NLRI String() and bgp-rs withdrawals)
	result, err := ParseUpdateText([]string{
		"nlri", "add", "prefix", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
	assert.Equal(t, "10.0.0.0/24", result.Groups[0].Announce[0].String())

	// Del with prefix keyword
	result, err = ParseUpdateText([]string{
		"nlri", "del", "prefix", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Withdraw, 1)
	assert.Equal(t, "10.0.0.0/24", result.Groups[0].Withdraw[0].String())

	// Mixed: add with prefix, del with prefix
	result, err = ParseUpdateText([]string{
		"nlri", "add", "prefix", "10.0.0.0/24", "del", "prefix", "10.0.1.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
	require.Len(t, result.Groups[0].Withdraw, 1)
}

// TestParseUpdateText_NLRIMultipleAddDel verifies multiple add/del switches.
//
// VALIDATES: add X Y del Z add W produces correct lists.
// PREVENTS: Mode switching errors.
func TestParseUpdateText_NLRIMultipleAddDel(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nlri", "add", "10.0.0.0/24", "10.0.1.0/24",
		"del", "10.0.2.0/24",
		"add", "10.0.3.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	g := result.Groups[0]
	require.Len(t, g.Announce, 3) // 10.0.0.0, 10.0.1.0, 10.0.3.0
	require.Len(t, g.Withdraw, 1) // 10.0.2.0
}

// TestParseUpdateText_NLRIEmptyError verifies empty section fails.
//
// VALIDATES: nlri <family> with no prefixes returns error.
// PREVENTS: Empty groups in result.
func TestParseUpdateText_NLRIEmptyError(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nlri",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrEmptyNLRISection)
}

// TestParseUpdateText_NLRIMissingAddDel verifies missing add/del fails.
//
// VALIDATES: Prefix without add/del mode returns error.
// PREVENTS: Silent default behavior.
func TestParseUpdateText_NLRIMissingAddDel(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nlri", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrMissingAddDel)
}

// TestParseUpdateText_AttrAndNLRI verifies combined attr + nlri.
//
// VALIDATES: Attributes applied to NLRI group (flat grammar).
// PREVENTS: Attribute/NLRI disconnection.
func TestParseUpdateText_AttrAndNLRI(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"origin", "igp",
		"nhop", "192.0.2.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	g := result.Groups[0]
	assert.True(t, g.NextHop.IsExplicit())
	assert.Equal(t, netip.MustParseAddr("192.0.2.1"), g.NextHop.Addr)
	assert.True(t, testHasOrigin(t, g.Wire))
	assert.Equal(t, uint8(0), testExtractOrigin(t, g.Wire))
	require.Len(t, g.Announce, 1)
}

// TestParseUpdateText_MultipleGroups verifies shared attributes across multiple nlri sections.
//
// VALIDATES: Shared attributes applied to both nlri sections.
// PREVENTS: Attribute loss across multiple nlri sections.
func TestParseUpdateText_MultipleGroups(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"origin", "igp",
		"community", "[65000:100]",
		"nlri", "add", "10.0.0.0/24",
		"mp", "ipv6/unicast", "add", "2001:db8::/32",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 2)

	// Both groups share the same community
	comms0 := testExtractCommunities(t, result.Groups[0].Wire)
	require.Len(t, comms0, 1)
	assert.Equal(t, uint32(65000<<16|100), comms0[0])

	comms1 := testExtractCommunities(t, result.Groups[1].Wire)
	require.Len(t, comms1, 1)
	assert.Equal(t, uint32(65000<<16|100), comms1[0])
}

// TestParseUpdateText_IPv6 verifies IPv6 support.
//
// VALIDATES: IPv6 prefixes parsed correctly.
// PREVENTS: IPv6 parsing failures.
func TestParseUpdateText_IPv6(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv6/unicast", "add", "2001:db8::/32",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	g := result.Groups[0]
	assert.Equal(t, family.IPv6Unicast, g.Family)
	require.Len(t, g.Announce, 1)
	assert.Equal(t, "2001:db8::/32", g.Announce[0].String())
}

// TestParseUpdateText_FamilyMismatch verifies family/prefix validation.
//
// VALIDATES: IPv4 prefix in ipv6/unicast returns error.
// PREVENTS: Family/prefix mismatches.
func TestParseUpdateText_FamilyMismatch(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"mp", "ipv6/unicast", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrFamilyMismatch)
}

// TestParseUpdateText_UnknownAttribute verifies unknown attr fails with hint.
//
// VALIDATES: Unknown attribute keyword returns error with alias hints.
// PREVENTS: Silent ignore of typos.
func TestParseUpdateText_UnknownAttribute(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"unknown-attr", "value",
		"nlri", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown-attr")
}

// TestParseUpdateText_UnsupportedFamily verifies unsupported family fails.
//
// VALIDATES: Unsupported family returns error.
// PREVENTS: Silent ignore of unsupported families.
// unwritableTestFamily is a registered family no parser here and no plugin
// encoder writes. A real family stops serving once its plugin gains an encoder:
// the example was MVPN until update_text_exabgp_test.go
// TestMVPNSectionMatchesTheExaBGPWire, then RTC until nlri/rtc/encode.go.
// SAFI 241 is in the RFC 4760 private-use range, which no plugin registers.
var unwritableTestFamily = family.MustRegister(family.AFIIPv4, family.SAFI(241), "ipv4", "test-unwritable")

func TestParseUpdateText_UnsupportedFamily(t *testing.T) {
	// A valid family this parser cannot write is refused as unsupported.
	_, err := ParseUpdateText([]string{
		"mp", unwritableTestFamily.String(), "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrFamilyNotSupported)
}

// TestParseUpdateText_InvalidFamilyString verifies invalid family fails.
//
// VALIDATES: Invalid family string returns error.
// PREVENTS: Panic on invalid family.
func TestParseUpdateText_InvalidFamilyString(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"mp", "not-a-family", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrInvalidFamily)
}

// TestParseUpdateText_InvalidPrefix verifies invalid prefix fails.
//
// VALIDATES: Invalid prefix format returns error.
// PREVENTS: Panic on invalid prefix.
func TestParseUpdateText_InvalidPrefix(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nlri", "add", "not-a-prefix",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrInvalidPrefix)
}

// TestParseUpdateText_MissingPrefixAfterAdd verifies add without prefix fails.
//
// VALIDATES: nlri <family> add (no prefix) returns error.
// PREVENTS: Empty announce list.
func TestParseUpdateText_MissingPrefixAfterAdd(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nlri", "add",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrEmptyNLRISection)
}

// TestParseUpdateText_Watchdog verifies watchdog inside nlri section.
//
// VALIDATES: nlri ... add ... watchdog set <name> stored in group.
// PREVENTS: Watchdog name loss.
func TestParseUpdateText_Watchdog(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nlri", "add", "10.0.0.0/24", "watchdog", "set", "my-watchdog",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.Equal(t, "my-watchdog", result.Groups[0].WatchdogName)
	assert.Equal(t, "my-watchdog", result.WatchdogName) // Also set globally for compat
}

// TestParseUpdateText_WatchdogLegacy verifies legacy standalone watchdog still works.
//
// VALIDATES: watchdog <name> (standalone) still works for backward compat.
// PREVENTS: Breaking existing scripts.
func TestParseUpdateText_WatchdogLegacy(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"watchdog", "my-watchdog",
	})
	require.NoError(t, err)
	assert.Equal(t, "my-watchdog", result.WatchdogName)
	assert.Empty(t, result.Groups)
}

// TestParseSendableUpdateText_RefusesWatchdog verifies that the parse the
// handler sends from refuses both watchdog forms, and passes a plain route.
//
// VALIDATES: ParseSendableUpdateText is ParseUpdateText plus the handler's
// refusals, so `watchdog <name>` and `watchdog set <name>` are refused with a
// message that names the fix, and a route with no watchdog parses as before.
// PREVENTS: a judge or caller that parses with ParseUpdateText alone counting
// a watchdog route as sent while the daemon refuses it.
func TestParseSendableUpdateText_RefusesWatchdog(t *testing.T) {
	for _, args := range [][]string{
		{"nhop", "1.2.3.4", "watchdog", "my-watchdog", "nlri", "add", "10.0.0.0/24"},
		{"nhop", "1.2.3.4", "nlri", "add", "10.0.0.0/24", "watchdog", "set", "my-watchdog"},
	} {
		_, err := ParseSendableUpdateText(args)
		require.ErrorIs(t, err, errUpdateTextWatchdog, "%v", args)
		assert.Contains(t, err.Error(), "request bgp watchdog announce <name>")
	}
	result, err := ParseSendableUpdateText([]string{"nhop", "1.2.3.4", "nlri", "add", "10.0.0.0/24"})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.Len(t, result.Groups[0].Announce, 1)
}

// TestParseUpdateText_SpecExample verifies comprehensive flat grammar example.
//
// VALIDATES: Multi-family command with shared attributes parses correctly.
// PREVENTS: Inter-section interaction bugs.
func TestParseUpdateText_SpecExample(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"origin", "igp",
		"nhop", "192.0.2.1",
		"community", "65000:100,65000:200",
		"nlri", "add", "10.0.0.0/24", "10.0.1.0/24",
		"mp", "ipv6/unicast", "add", "2001:db8::/32",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 2)

	// First group: ipv4/unicast
	g1 := result.Groups[0]
	assert.Equal(t, family.IPv4Unicast, g1.Family)
	assert.True(t, g1.NextHop.IsExplicit())
	assert.Equal(t, netip.MustParseAddr("192.0.2.1"), g1.NextHop.Addr)
	require.Len(t, testExtractCommunities(t, g1.Wire), 2) // 65000:100 + 65000:200
	require.Len(t, g1.Announce, 2)

	// Second group: ipv6/unicast (shared attrs)
	g2 := result.Groups[1]
	assert.Equal(t, family.IPv6Unicast, g2.Family)
	assert.True(t, g2.NextHop.IsExplicit())
	assert.Equal(t, netip.MustParseAddr("192.0.2.1"), g2.NextHop.Addr)
	require.Len(t, testExtractCommunities(t, g2.Wire), 2) // same communities
	require.Len(t, g2.Announce, 1)
}

// TestParsedAttrs_Snapshot_DeepCopy verifies snapshot creates independent copies.
//
// VALIDATES: Modifying original after snapshot doesn't affect copy.
// PREVENTS: Shared slice bugs.
func TestParsedAttrs_Snapshot_DeepCopy(t *testing.T) {
	orig := parsedAttrs{
		Communities: []uint32{1, 2, 3},
	}

	wire, _, _ := orig.snapshot()

	// Modify original
	orig.Communities = append(orig.Communities, 4)

	// Snapshot should be unaffected (Wire is built at snapshot time)
	comms := testExtractCommunities(t, wire)
	assert.Len(t, comms, 3)
}

// TestParsedAttrs_Snapshot_DeepCopyPointers verifies pointer fields are deep copied.
//
// VALIDATES: Pointer fields are independent after snapshot.
// PREVENTS: Shared pointer mutation between groups.
func TestParsedAttrs_Snapshot_DeepCopyPointers(t *testing.T) {
	origin := uint8(0)
	orig := parsedAttrs{
		Origin: &origin,
	}

	wire, _, _ := orig.snapshot()

	// Modify original pointer value
	*orig.Origin = 2

	// Snapshot should be unaffected (Wire built at snapshot time with origin=0)
	extractedOrigin := testExtractOrigin(t, wire)
	assert.Equal(t, uint8(0), extractedOrigin)
}

// TestParseUpdateText_EmptyAttrSection removed: tested "attr set" syntax which no longer exists.
// Flat grammar has no "attr set" — attributes are keyword-value pairs directly.

// TestParseUpdateText_MultipleWatchdog verifies per-group watchdog.
//
// VALIDATES: Each nlri section can have its own watchdog.
// PREVENTS: Watchdog bleeding across sections.
func TestParseUpdateText_MultipleWatchdog(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nlri", "add", "10.0.0.0/24", "watchdog", "set", "first",
		"nlri", "add", "10.0.1.0/24", "watchdog", "set", "second",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 2)
	assert.Equal(t, "first", result.Groups[0].WatchdogName)
	assert.Equal(t, "second", result.Groups[1].WatchdogName)
	assert.Equal(t, "second", result.WatchdogName) // Global is last one for compat
}

// TestParseUpdateText_IPv6InIPv4Family verifies reverse family mismatch.
//
// VALIDATES: IPv6 prefix in ipv4/unicast returns error.
// PREVENTS: Wrong address family accepted.
func TestParseUpdateText_IPv6InIPv4Family(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nlri", "add", "2001:db8::/32",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrFamilyMismatch)
}

// TestParseUpdateText_MulticastFamily verifies multicast family support.
//
// VALIDATES: ipv4/multicast and ipv6/multicast are supported.
// PREVENTS: Multicast treated as unsupported.
func TestParseUpdateText_MulticastFamily(t *testing.T) {
	tests := []struct {
		name   string
		family string
		prefix string
		want   family.Family
	}{
		{"ipv4/multicast", "ipv4/multicast", "224.0.0.0/4", family.IPv4Multicast},
		{"ipv6/multicast", "ipv6/multicast", "ff00::/8", family.IPv6Multicast},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseUpdateText([]string{
				"mp", tt.family, "add", tt.prefix,
			})
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)
			assert.Equal(t, tt.want, result.Groups[0].Family)
		})
	}
}

// TestParseUpdateText_FamilyCaseSensitive verifies family is case-sensitive.
//
// VALIDATES: Uppercase family string fails.
// PREVENTS: Case-insensitive matching confusion.
func TestParseUpdateText_FamilyCaseSensitive(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"mp", "IPV4/UNICAST", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrInvalidFamily)
}

// TestParseUpdateText_OnlyAttrs verifies attrs without nlri returns empty result.
//
// VALIDATES: Attributes without nlri section returns empty groups.
// PREVENTS: Error on valid partial command.
func TestParseUpdateText_OnlyAttrs(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"origin", "igp",
	})
	require.NoError(t, err)
	assert.Empty(t, result.Groups)
	assert.Empty(t, result.WatchdogName)
}

// TestParseUpdateText_WatchdogBeforeNLRI verifies watchdog can appear before nlri.
//
// VALIDATES: Order of sections is flexible.
// PREVENTS: Requiring specific section order.
func TestParseUpdateText_WatchdogBeforeNLRI(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"watchdog", "my-pool",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	assert.Equal(t, "my-pool", result.WatchdogName)
	require.Len(t, result.Groups, 1)
}

// TestParseUpdateText_AttrBetweenNLRISections removed: tested mid-stream attribute modification
// which is now rejected by the flat grammar. See TestParseUpdateText_RejectMidStreamAttrs.

// =============================================================================
// Handler Integration Tests (TDD for handleUpdateText)
// =============================================================================

// mockReactorBatch implements ReactorLifecycle + BGPReactor for batch handler testing.
// Used by handler integration tests.
type mockReactorBatch struct {
	eorCalls           int // AnnounceEOR calls
	replayEORCalls     int // AnnounceReplayEOR calls
	announceError      error
	withdrawError      error
	announceCalls      []bgptypes.NLRIBatch
	withdrawCalls      []bgptypes.NLRIBatch
	peerSelector       string
	noPeersMatching    bool
	noPeersAccepted    bool // Simulates family not negotiated
	noPeersAcceptedFor family.Family
	notConfiguredFor   family.Family // SelectedPeersCarry refuses this family
}

// Same reason as the assertion in mock_reactor_test.go: requireBGPReactor
// asserts at runtime, so drift out of the interface would silently reroute every
// test below to the "BGP reactor not available" branch.
var _ bgptypes.BGPReactor = (*mockReactorBatch)(nil)

func (m *mockReactorBatch) SelectedPeersCarry(_ *selector.Selector, afi uint16, safi uint8, _ plugin.Sender) error {
	if m.notConfiguredFor != (family.Family{}) && m.notConfiguredFor == (family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}) {
		return fmt.Errorf("%w: %s", route.ErrNoPeerConfiguredFamily, m.notConfiguredFor)
	}
	return nil
}

func (m *mockReactorBatch) AnnounceNLRIBatch(_ context.Context, sel *selector.Selector, batch bgptypes.NLRIBatch, _ plugin.Sender) error {
	if m.noPeersMatching {
		return route.ErrNoPeersMatch
	}
	if m.noPeersAccepted || (m.noPeersAcceptedFor != family.Family{} && m.noPeersAcceptedFor == batch.Family) {
		return route.ErrNoPeersAcceptedFamily
	}
	m.peerSelector = sel.String()
	m.announceCalls = append(m.announceCalls, batch)
	return m.announceError

}

func (m *mockReactorBatch) WithdrawNLRIBatch(_ context.Context, sel *selector.Selector, batch bgptypes.NLRIBatch, _ plugin.Sender) error {
	if m.noPeersMatching {
		return route.ErrNoPeersMatch
	}
	if m.noPeersAccepted || (m.noPeersAcceptedFor != family.Family{} && m.noPeersAcceptedFor == batch.Family) {
		return route.ErrNoPeersAcceptedFamily
	}
	m.peerSelector = sel.String()
	m.withdrawCalls = append(m.withdrawCalls, batch)
	return m.withdrawError

}

// Stub implementations for other ReactorLifecycle methods.
func (m *mockReactorBatch) Peers() []plugin.PeerInfo { return nil }

func (m *mockReactorBatch) UpdateDelayStatus() plugin.UpdateDelayStatus {
	return plugin.UpdateDelayStatus{}
}

func (m *mockReactorBatch) Stats() plugin.ReactorStats                                    { return plugin.ReactorStats{} }
func (m *mockReactorBatch) Stop()                                                         {}
func (m *mockReactorBatch) Reload() error                                                 { return nil }
func (m *mockReactorBatch) DrainPeerSync(_ context.Context) error                         { return nil }
func (m *mockReactorBatch) VerifyConfig(_ map[string]any) error                           { return nil }
func (m *mockReactorBatch) ApplyConfigDiff(_ map[string]any) error                        { return nil }
func (m *mockReactorBatch) RemovePeer(_ netip.Addr) error                                 { return nil }
func (m *mockReactorBatch) AddDynamicPeer(_ netip.Addr, _ map[string]any) error           { return nil }
func (m *mockReactorBatch) PausePeer(_ context.Context, _ netip.Addr, _, _ uint64) error  { return nil }
func (m *mockReactorBatch) ResumePeer(_ context.Context, _ netip.Addr, _, _ uint64) error { return nil }
func (m *mockReactorBatch) FlushForwardPool(_ context.Context) error                      { return nil }
func (m *mockReactorBatch) FlushForwardPoolPeer(_ context.Context, _ string) error        { return nil }
func (m *mockReactorBatch) AnnounceEOR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	m.eorCalls++
	return nil
}
func (m *mockReactorBatch) AnnounceReplayEOR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	m.replayEORCalls++
	return nil
}
func (m *mockReactorBatch) RIBInRoutes(_ string) []rib.RouteJSON { return nil }
func (m *mockReactorBatch) RIBStats() bgptypes.RIBStatsInfo      { return bgptypes.RIBStatsInfo{} }
func (m *mockReactorBatch) SendRoutes(_ *selector.Selector, _ []*rib.Route, _ []nlri.NLRI, _ bool, _ plugin.Sender) (bgptypes.TransactionResult, error) {
	return bgptypes.TransactionResult{}, nil
}
func (m *mockReactorBatch) ClearRIBIn() int { return 0 }
func (m *mockReactorBatch) PeerNegotiatedCapabilities(_ netip.Addr) *plugin.PeerCapabilitiesInfo {
	return nil
}
func (m *mockReactorBatch) GetConfigTree() map[string]any { return nil }

// ReloadRunning answers the running config: the mock keeps no runtime state across a reload.
func (m *mockReactorBatch) ReloadRunning(map[string]any) map[string]any { return m.GetConfigTree() }

// CreatedPeers answers none: the mock creates no peer at runtime.
func (m *mockReactorBatch) CreatedPeers() map[netip.Addr]string { return nil }

// RestoreCreatedPeers marks and rebuilds nothing: the mock creates no peer at
// runtime.
func (m *mockReactorBatch) RestoreCreatedPeers(map[string]any, map[netip.Addr]string) error {
	return nil
}

func (m *mockReactorBatch) SetConfigTree(_ map[string]any) {}
func (m *mockReactorBatch) ForwardUpdate(_ *selector.Selector, _ uint64, _ string, _ plugin.Sender) error {
	return nil
}
func (m *mockReactorBatch) DeleteUpdate(_ uint64) error            { return nil }
func (m *mockReactorBatch) RetainUpdate(_ uint64) error            { return nil }
func (m *mockReactorBatch) ReleaseUpdate(_ uint64, _ string) error { return nil }
func (m *mockReactorBatch) ListUpdates() []uint64                  { return nil }
func (m *mockReactorBatch) SignalAPIReady()                        {}
func (m *mockReactorBatch) AddAPIProcessCount(_ int)               {}
func (m *mockReactorBatch) SignalPluginStartupComplete() error     { return nil }
func (m *mockReactorBatch) SignalPeerAPIReady(_ context.Context, _ string, _ plugin.Sender, _ uint64) error {
	return nil
}
func (m *mockReactorBatch) SetPeerUpBarrier(_ string, _ int)       {}
func (m *mockReactorBatch) SignalPeerUpBarrier(_ string)           {}
func (m *mockReactorBatch) RegisterCacheConsumer(_ string, _ bool) {}
func (m *mockReactorBatch) UnregisterCacheConsumer(_ string)       {}
func (m *mockReactorBatch) ForwardUpdatesDirect(_ []uint64, _ []netip.AddrPort, _ string, _ plugin.Sender) error {
	return nil
}

// RelayStoredRoute satisfies plugin.ReactorRelayCoordinator; this stub relays
// nothing because these tests exercise command dispatch, not the forward rail.
func (m *mockReactorBatch) RelayStoredRoute(_ netip.Addr, _ []rpc.StoredRoute, _ plugin.Sender) error {
	return nil
}
func (m *mockReactorBatch) ReleaseUpdates(_ []uint64, _ string) error { return nil }
func (m *mockReactorBatch) SendRawMessage(_ netip.Addr, _ uint8, _ []byte, _ plugin.Sender) error {
	return nil
}

func (m *mockReactorBatch) SendRefresh(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactorBatch) SendBoRR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactorBatch) SendEoRR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactorBatch) SoftClearPeer(_ *selector.Selector, _ plugin.Sender) ([]string, error) {
	return nil, nil
}

// mustNewServer creates a server, panicking on error (test helper).
func mustNewServer(config *pluginserver.ServerConfig, reactor plugin.ReactorLifecycle) *pluginserver.Server {
	srv, err := pluginserver.NewServer(config, reactor)
	if err != nil {
		panic("mustNewServer: " + err.Error())
	}
	return srv
}

// TestHandleUpdateText_SimpleAnnounce verifies single route announcement.
//
// VALIDATES: Single NLRI announced via reactor batch method.
// PREVENTS: Handler not calling reactor.
func TestHandleUpdateText_SimpleAnnounce(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "192.0.2.1",
	}

	args := []string{
		"origin", "igp",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "done", resp.Status)

	// Verify reactor was called
	require.Len(t, reactor.announceCalls, 1)
	assert.Equal(t, "192.0.2.1", reactor.peerSelector)
	assert.Equal(t, family.IPv4Unicast, reactor.announceCalls[0].Family)
	assert.Len(t, reactor.announceCalls[0].NLRIs, 1)
}

// TestHandleUpdateText_MultipleRoutes verifies multiple NLRIs in one group.
//
// VALIDATES: Multiple NLRIs batched in single reactor call.
// PREVENTS: Separate calls per NLRI.
func TestHandleUpdateText_MultipleRoutes(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24", "10.0.1.0/24", "10.0.2.0/24",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	// All NLRIs in single batch
	require.Len(t, reactor.announceCalls, 1)
	assert.Len(t, reactor.announceCalls[0].NLRIs, 3)
}

// TestHandleUpdateText_MixedAnnounceWithdraw verifies add and del in same call.
//
// VALIDATES: Announce and withdraw in same group produce separate reactor calls.
// PREVENTS: Missing withdraw call.
func TestHandleUpdateText_MixedAnnounceWithdraw(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24", "del", "10.0.1.0/24",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	// One announce call, one withdraw call
	require.Len(t, reactor.announceCalls, 1)
	require.Len(t, reactor.withdrawCalls, 1)
	assert.Len(t, reactor.announceCalls[0].NLRIs, 1)
	assert.Len(t, reactor.withdrawCalls[0].NLRIs, 1)
}

// TestHandleUpdateText_MultipleGroups verifies shared attrs across nlri sections.
//
// VALIDATES: Each NLRI section produces separate reactor call with shared attrs.
// PREVENTS: Attribute loss between groups.
func TestHandleUpdateText_MultipleGroups(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"nhop", "10.0.0.1",
		"community", "[65000:100]",
		"nlri", "add", "10.0.0.0/24",
		"nlri", "add", "10.0.1.0/24",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	// Two groups = two announce calls
	require.Len(t, reactor.announceCalls, 2)

	// Both groups: same 1 community (shared attrs)
	comms0 := testExtractCommunities(t, reactor.announceCalls[0].Wire)
	assert.Equal(t, 1, len(comms0))

	comms1 := testExtractCommunities(t, reactor.announceCalls[1].Wire)
	assert.Equal(t, 1, len(comms1))
}

// TestHandleUpdateText_WithdrawUnicast verifies unicast withdrawal batch.
//
// VALIDATES: Withdraw-only NLRI section calls withdraw method.
// PREVENTS: Withdraw interpreted as announce.
func TestHandleUpdateText_WithdrawUnicast(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"nlri", "del", "10.0.0.0/24", "10.0.1.0/24",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	// No announce, one withdraw
	assert.Empty(t, reactor.announceCalls)
	require.Len(t, reactor.withdrawCalls, 1)
	assert.Len(t, reactor.withdrawCalls[0].NLRIs, 2)
}

// TestHandleUpdateText_ParseError verifies invalid input returns error.
//
// VALIDATES: Parse errors propagate to response.
// PREVENTS: Silent failure on bad input.
func TestHandleUpdateText_ParseError(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"nlri", "invalid-family", "add", "10.0.0.0/24",
	}

	resp, err := handleUpdateText(ctx, args)
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "error", resp.Status)
}

// TestHandleUpdateText_PeerNotFound verifies reactor returns no peers error.
//
// VALIDATES: No-peers-match error propagates.
// PREVENTS: Silent success when no peers match.
func TestHandleUpdateText_PeerNotFound(t *testing.T) {
	reactor := &mockReactorBatch{noPeersMatching: true}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "192.0.2.99",
	}

	args := []string{
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	}

	resp, err := handleUpdateText(ctx, args)
	require.Error(t, err)
	assert.Equal(t, "error", resp.Status)
}

// TestHandleUpdateText_WatchdogDeferred verifies watchdog returns error (deferred).
//
// VALIDATES: Watchdog feature returns "not implemented" error.
// PREVENTS: Silent ignore of watchdog.
func TestHandleUpdateText_WatchdogDeferred(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
		"watchdog", "my-pool",
	}

	resp, err := handleUpdateText(ctx, args)
	require.Error(t, err)
	assert.Equal(t, "error", resp.Status)
	assert.Contains(t, resp.Error, "watchdog")
}

// TestHandleUpdateText_EmptyResult verifies empty groups returns warning.
//
// VALIDATES: Empty result produces warning status.
// PREVENTS: Silent success with no routes.
func TestHandleUpdateText_EmptyResult(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	// Just nhop, no nlri section
	args := []string{
		"nhop", "10.0.0.1",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "warning", resp.Status)
}

// TestHandleUpdateText_IPv6Announce verifies IPv6 unicast announcement.
//
// VALIDATES: IPv6 family handled correctly.
// PREVENTS: IPv6 parsing or dispatch failures.
func TestHandleUpdateText_IPv6Announce(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"nhop", "2001:db8::1",
		"mp", "ipv6/unicast", "add", "2001:db8:1::/48",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	require.Len(t, reactor.announceCalls, 1)
	assert.Equal(t, family.IPv6Unicast, reactor.announceCalls[0].Family)
}

// TestHandleUpdateText_NextHopSelf verifies nhop set self flag passed to batch.
//
// VALIDATES: bgptypes.NextHopSelf flag propagated to reactor.
// PREVENTS: Flag loss in handler.
func TestHandleUpdateText_NextHopSelf(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"nhop", "self",
		"nlri", "add", "10.0.0.0/24",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	require.Len(t, reactor.announceCalls, 1)
	assert.True(t, reactor.announceCalls[0].NextHop.IsSelf())
}

// TestHandleUpdateText_FamilyNotAccepted verifies warning when no peers accept family.
//
// VALIDATES: Warning response when all peers skip due to family.
// PREVENTS: Silent success when nothing was sent.
func TestHandleUpdateText_FamilyNotAccepted(t *testing.T) {
	reactor := &mockReactorBatch{noPeersAccepted: true}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err) // Warning is not an error at handler level
	assert.Equal(t, "warning", resp.Status)
	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map, got %T", resp.Data)
	assert.Contains(t, m["message"], "no peers have family negotiated")
}

// TestHandleUpdateText_FamilyNoSelectedPeerConfiguredIsRefused pins that a
// command carrying a family no selected peer is configured for is refused
// before any of its routes is announced.
//
// VALIDATES: IPv4 and IPv6 sections where the selected peers are configured
// for IPv4 only answer an error naming ipv6/unicast, and the IPv4 section is
// not announced either.
// PREVENTS: a route queued and answered accepted for a session whose OPEN
// never offers its family, and half a command sent before the refusal.
func TestHandleUpdateText_FamilyNoSelectedPeerConfiguredIsRefused(t *testing.T) {
	reactor := &mockReactorBatch{notConfiguredFor: family.IPv6Unicast}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}
	args := []string{
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
		"mp", "ipv6/unicast", "add", "2001:db8:1::/48",
	}

	resp, err := handleUpdateText(ctx, args)
	require.ErrorIs(t, err, route.ErrNoPeerConfiguredFamily)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "ipv6/unicast")
	assert.Empty(t, reactor.announceCalls, "no section is announced once one is refused")
}

// TestHandleUpdateText_PartialFamilyAccepted verifies mixed success/warning.
//
// VALIDATES: Success with warnings when some families not accepted.
// PREVENTS: All-or-nothing behavior.
func TestHandleUpdateText_PartialFamilyAccepted(t *testing.T) {
	// Only IPv6 is not accepted
	reactor := &mockReactorBatch{noPeersAcceptedFor: family.IPv6Unicast}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	// Single nhop shared across two nlri sections (ipv4 accepted, ipv6 not)
	args := []string{
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
		"mp", "ipv6/unicast", "add", "2001:db8:1::/48",
	}

	resp, err := handleUpdateText(ctx, args)
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	// Should have IPv4 announced, IPv6 warning
	result, ok := resp.Data.(*plugin.RouteResult)
	require.True(t, ok)
	assert.Equal(t, uint32(1), result.Announced)
	assert.NotEmpty(t, result.Warnings)
}

// TestHandleUpdate_TextSubcommand verifies update text routing.
//
// VALIDATES: "update text" dispatches to handleUpdateText.
// PREVENTS: Wrong subcommand handler.
func TestHandleUpdate_TextSubcommand(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{
		"text",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	}

	resp, err := handleUpdate(ctx, commandtest.Args(args...))
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	require.Len(t, reactor.announceCalls, 1)
}

// TestHandleUpdate_UnknownEncoding verifies unknown encoding returns error.
//
// VALIDATES: Unsupported encodings fail with clear error.
// PREVENTS: Silent failure or panic.
func TestHandleUpdate_UnknownEncoding(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &pluginserver.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}

	args := []string{"unknown", "some", "args"}

	_, err := handleUpdate(ctx, commandtest.Args(args...))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown encoding")
}

// =============================================================================
// Phase 1: nhop and path-information tests
// =============================================================================

// TestParseUpdateText_NhopSet verifies nhop <addr> flat syntax.
//
// VALIDATES: nhop <addr> stores next-hop as explicit.
// PREVENTS: Missing nhop keyword support.
func TestParseUpdateText_NhopSet(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.True(t, result.Groups[0].NextHop.IsExplicit())
	assert.Equal(t, netip.MustParseAddr("192.0.2.1"), result.Groups[0].NextHop.Addr)
}

// TestParseUpdateText_NhopSetSelf verifies nhop self flat syntax.
//
// VALIDATES: nhop self stores next-hop as self policy.
// PREVENTS: Missing self keyword support.
func TestParseUpdateText_NhopSetSelf(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "self",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.True(t, result.Groups[0].NextHop.IsSelf())
}

// Accumulator nhop/path-info tests removed: NhopDel, NhopDelConditional, NhopPerFamily,
// PathInfo, PathInfoChange, PathInfoInvalid, PathInfoDel.
// Flat grammar has no del/set on nhop or top-level path-information.
// nhop is a flat keyword-value. path-information is a per-NLRI-section modifier.
// See TestParseUpdateText_FlatNhopSelf, TestParseUpdateText_FlatPathInfo,
// TestParseUpdateText_PathIDModifier, TestParseUpdateText_PathIDBothPositionsAgree.

// =============================================================================
// Phase 2: rd and label tests (VPN/Labeled families)
// =============================================================================

// TestParseUpdateText_RDSet verifies rd <value> flat syntax.
//
// VALIDATES: rd <ASN:value> stores RD for subsequent VPN NLRIs.
// PREVENTS: Missing RD support.
func TestParseUpdateText_RDSet(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"rd", "65000:100",
		"label", "1000",
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)

	// Get IPVPN NLRI and check RD
	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "0:65000:100", vpnData["rd"])
}

// TestParseUpdateText_RDSetIPFormat verifies rd with IP:value format.
//
// VALIDATES: rd <IP:value> stores Type 1 RD (IP:assigned).
// PREVENTS: Only ASN:value format working.
func TestParseUpdateText_RDSetIPFormat(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"rd", "192.0.2.1:100",
		"label", "1000",
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "1:192.0.2.1:100", vpnData["rd"])
}

// Accumulator rd del tests removed: RDDel, RDDelConditional.
// Flat grammar has no del on rd — rd is a keyword-value pair.
// See TestParseUpdateText_FlatRD for flat rd syntax.

// TestParseUpdateText_LabelSet verifies label <value> flat syntax.
//
// VALIDATES: label <value> stores label for VPN/labeled NLRIs.
// PREVENTS: Missing label support.
func TestParseUpdateText_LabelSet(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"rd", "65000:100",
		"label", "1000",
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "0:65000:100", vpnData["rd"])
	assert.Equal(t, "10.0.0.0/24", vpnData["prefix"])
}

// TestParseUpdateText_LabelSetZero verifies label=0 (Explicit Null) is valid.
//
// VALIDATES: label 0 is accepted (RFC 3032 Explicit Null).
// PREVENTS: Zero label rejection.
func TestParseUpdateText_LabelSetZero(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"rd", "65000:100",
		"label", "0",
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "0:65000:100", vpnData["rd"])
	assert.Equal(t, "10.0.0.0/24", vpnData["prefix"])
}

// TestParseUpdateText_LabelSetMax verifies max label value (20-bit).
//
// VALIDATES: label 1048575 (max 20-bit) is accepted.
// PREVENTS: Valid max label rejection.
func TestParseUpdateText_LabelSetMax(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"rd", "65000:100",
		"label", "1048575", // 0xFFFFF = max 20-bit
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "0:65000:100", vpnData["rd"])
	assert.Equal(t, "10.0.0.0/24", vpnData["prefix"])
}

// TestParseUpdateText_LabelSetOverflow verifies label > 20-bit fails.
//
// VALIDATES: label 1048576+ returns error.
// PREVENTS: Invalid label values accepted.
func TestParseUpdateText_LabelSetOverflow(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"rd", "65000:100",
		"label", "1048576", // > 20-bit max
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "label out of range")
}

// Accumulator label del tests removed: LabelDel, LabelDelConditional.
// Flat grammar has no del on label — label is a keyword-value pair.
// See TestParseUpdateText_FlatLabel for flat label syntax.

// TestParseUpdateText_VPNMissingRD verifies VPN family requires RD.
//
// VALIDATES: ipv4/mpls-vpn without rd returns error.
// PREVENTS: VPN NLRI created without RD.
func TestParseUpdateText_VPNMissingRD(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"label", "1000", // label but no rd
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrMissingRD)
}

// TestParseUpdateText_VPNMissingLabel verifies VPN family requires label.
//
// VALIDATES: ipv4/mpls-vpn without label returns error.
// PREVENTS: VPN NLRI created without label.
func TestParseUpdateText_VPNMissingLabel(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"rd", "65000:100", // rd but no label
		"mp", "ipv4/mpls-vpn", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrMissingLabel)
}

// TestParseUpdateText_LabeledUnicast verifies labeled unicast family.
//
// VALIDATES: ipv4/nlri-mpls creates LabeledUnicast NLRI with label.
// PREVENTS: Wrong NLRI type for labeled unicast.
func TestParseUpdateText_LabeledUnicast(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"label", "1000",
		"mp", "ipv4/mpls-label", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)

	wireNLRI, ok := result.Groups[0].Announce[0].(*nlri.WireNLRI)
	require.True(t, ok, "expected WireNLRI, got %T", result.Groups[0].Announce[0])
	decoded, err := registry.DecodeNLRIByFamily(wireNLRI.Family().String(), hex.EncodeToString(wireNLRI.Bytes()), wireNLRI.HasAddPath(), false)
	require.NoError(t, err)
	assert.Contains(t, string(decoded), `"prefix":"10.0.0.0/24"`)
	assert.Contains(t, string(decoded), `"labels":[[1000,16001]]`)
}

// TestParseUpdateText_LabeledUnicastMissingLabel verifies labeled unicast requires label.
//
// VALIDATES: ipv4/nlri-mpls without label returns error.
// PREVENTS: LabeledUnicast NLRI created without label.
func TestParseUpdateText_LabeledUnicastMissingLabel(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		// no label
		"mp", "ipv4/mpls-label", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrMissingLabel)
}

// TestParseUpdateText_IPv6VPN verifies IPv6 VPN family.
//
// VALIDATES: ipv6/mpls-vpn creates IPVPN NLRI with IPv6 prefix.
// PREVENTS: IPv6 VPN family not working.
func TestParseUpdateText_IPv6VPN(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "2001:db8::1",
		"rd", "65000:100",
		"label", "1000",
		"mp", "ipv6/mpls-vpn", "add", "2001:db8:1::/48",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "0:65000:100", vpnData["rd"])
	assert.Equal(t, "2001:db8:1::/48", vpnData["prefix"])
}

// TestParseUpdateText_IPv6LabeledUnicast verifies IPv6 labeled unicast family.
//
// VALIDATES: ipv6/nlri-mpls creates LabeledUnicast NLRI with IPv6 prefix.
// PREVENTS: IPv6 labeled unicast not working.
func TestParseUpdateText_IPv6LabeledUnicast(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "2001:db8::1",
		"label", "1000",
		"mp", "ipv6/mpls-label", "add", "2001:db8:1::/48",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	wireNLRI, ok := result.Groups[0].Announce[0].(*nlri.WireNLRI)
	require.True(t, ok, "expected WireNLRI, got %T", result.Groups[0].Announce[0])
	decoded, err := registry.DecodeNLRIByFamily(wireNLRI.Family().String(), hex.EncodeToString(wireNLRI.Bytes()), wireNLRI.HasAddPath(), false)
	require.NoError(t, err)
	assert.Contains(t, string(decoded), `"prefix":"2001:db8:1::/48"`)
}

// TestParseUpdateText_VPNWithPathInfo removed: tested top-level path-information set syntax.
// path-information is now a per-NLRI-section modifier.
// See TestParseUpdateText_FlatPathInfo and TestParseUpdateText_PathIDModifier.

// Mid-stream RD/label change tests removed: RDChangesBetweenSections, LabelChangesBetweenSections.
// Flat grammar rejects attributes after first nlri section (mid-stream attrs).
// Use in-NLRI modifier syntax for per-section rd/label overrides.
// See TestParseUpdateText_InNLRIModifierSyntax, TestParseUpdateText_RejectMidStreamAttrs.

// =============================================================================
// In-NLRI modifier syntax (rd/label without 'set')
// =============================================================================

// TestParseUpdateText_InNLRIModifierSyntax verifies rd/label inside nlri section.
//
// VALIDATES: mp ipv4/mpls-vpn rd 65000:100 label 1000 add 10.0.0.0/24 works.
// PREVENTS: Requiring accumulator syntax for VPN routes.
func TestParseUpdateText_InNLRIModifierSyntax(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"mp", "ipv4/mpls-vpn", "rd", "65000:100", "label", "1000", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)

	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "0:65000:100", vpnData["rd"])
	assert.Equal(t, "10.0.0.0/24", vpnData["prefix"])
}

// TestParseUpdateText_InNLRIModifierMultiplePrefixes verifies in-NLRI modifiers apply to all prefixes.
//
// VALIDATES: rd/label in nlri section applies to all prefixes in that section.
// PREVENTS: Modifiers only applying to first prefix.
func TestParseUpdateText_InNLRIModifierMultiplePrefixes(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"mp", "ipv4/mpls-vpn", "rd", "65000:100", "label", "1000",
		"add", "10.0.0.0/24", "10.0.1.0/24", "10.0.2.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 3)

	// All three prefixes should have same RD
	for i, n := range result.Groups[0].Announce {
		vpnData := testDecodeVPN(t, n)
		assert.Equal(t, "0:65000:100", vpnData["rd"], "prefix %d", i)
	}
}

// TestParseUpdateText_InNLRIModifierOverridesAccumulator verifies in-NLRI modifiers override top-level.
//
// VALIDATES: In-NLRI rd/label overrides top-level values for that section.
// PREVENTS: Top-level values not being overridable.
func TestParseUpdateText_InNLRIModifierOverridesAccumulator(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"rd", "65000:100", // Top-level RD
		"label", "1000", // Top-level label
		"mp", "ipv4/mpls-vpn", "rd", "65000:200", "label", "2000", // Override in-section
		"add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	// Should use in-NLRI values, not accumulated
	assert.Equal(t, "0:65000:200", vpnData["rd"])
}

// TestParseUpdateText_InNLRIModifierIPv6VPN verifies IPv6 VPN with in-NLRI modifiers.
//
// VALIDATES: mp ipv6/mpls-vpn rd ... label ... add ... works.
// PREVENTS: IPv6 VPN not supporting in-NLRI modifier syntax.
func TestParseUpdateText_InNLRIModifierIPv6VPN(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "2001:db8::1",
		"mp", "ipv6/mpls-vpn", "rd", "65000:100", "label", "1000", "add", "2001:db8:1::/48",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "0:65000:100", vpnData["rd"])
	assert.Equal(t, "2001:db8:1::/48", vpnData["prefix"])
}

// TestParseUpdateText_InNLRIModifierLabelOnly verifies label-only in-NLRI modifier.
//
// VALIDATES: mp ipv4/nlri-mpls label 1000 add ... works (labeled unicast).
// PREVENTS: Label-only modifier not working.
func TestParseUpdateText_InNLRIModifierLabelOnly(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"mp", "ipv4/mpls-label", "label", "1000", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	wireNLRI, ok := result.Groups[0].Announce[0].(*nlri.WireNLRI)
	require.True(t, ok, "expected WireNLRI, got %T", result.Groups[0].Announce[0])
	decoded, err := registry.DecodeNLRIByFamily(wireNLRI.Family().String(), hex.EncodeToString(wireNLRI.Bytes()), wireNLRI.HasAddPath(), false)
	require.NoError(t, err)
	assert.Contains(t, string(decoded), `"labels":[[1000,16001]]`)
}

// TestParseUpdateText_InNLRIModifierRDOnlyStillNeedsLabel verifies rd-only still requires label.
//
// VALIDATES: mp ipv4/mpls-vpn rd ... add ... fails (missing label).
// PREVENTS: VPN routes created without label.
func TestParseUpdateText_InNLRIModifierRDOnlyStillNeedsLabel(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"mp", "ipv4/mpls-vpn", "rd", "65000:100", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrMissingLabel)
}

// TestParseUpdateText_InNLRIModifierLabelOnlyStillNeedsRDForVPN verifies label-only still requires rd for VPN.
//
// VALIDATES: mp ipv4/mpls-vpn label ... add ... fails (missing rd).
// PREVENTS: VPN routes created without RD.
func TestParseUpdateText_InNLRIModifierLabelOnlyStillNeedsRDForVPN(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"mp", "ipv4/mpls-vpn", "label", "1000", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrMissingRD)
}

// TestParseUpdateText_InNLRIModifierScopeIsSectionOnly verifies modifiers don't leak to next section.
//
// VALIDATES: In-NLRI modifiers only affect that section, not subsequent sections.
// PREVENTS: Modifier values leaking across sections.
func TestParseUpdateText_InNLRIModifierScopeIsSectionOnly(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"mp", "ipv4/mpls-vpn", "rd", "65000:100", "label", "1000", "add", "10.0.0.0/24",
		"nlri", "add", "10.0.1.0/24", // unicast doesn't need rd/label
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 2)

	// First group: VPN with in-NLRI modifiers
	vpnData := testDecodeVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "0:65000:100", vpnData["rd"])

	// Second group: unicast (no VPN requirements)
	assert.Equal(t, family.IPv4Unicast, result.Groups[1].Family)
}

// ============================================================================
// FlowSpec Text Mode Tests (RFC 8955)
// ============================================================================

// TestParseUpdateText_FlowSpecBasic verifies basic FlowSpec with destination only.
//
// VALIDATES: FlowSpec NLRI with single destination prefix component.
// PREVENTS: FlowSpec family not being recognized.
func TestParseUpdateText_FlowSpecBasic(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "destination-ipv4", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowDestPrefix, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecResponderGrammar validates that the ddos-flowspec
// responder's rendered update-text grammar (renderFlowspecCommand in
// internal/plugins/ddos/flowspec/responder.go) parses through the real tokeniser
// for both v4 and v6. Guards spec-ddos-flowspec-wire assumption A-2 (grammar
// accepted verbatim). A prefix keyword names its family, so the v4 cases send
// `destination-ipv4` and the v6 case sends `destination-ipv6`. The bare
// `destination` keyword is no longer accepted. Tokens mirror
// renderFlowspecCommand output minus the leading `update text` and minus the
// `nhop self` pair.
func TestParseUpdateText_FlowSpecResponderGrammar(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{
			"v4 rate-limit full (protocol =6)",
			[]string{"extended-community", "[rate-limit:9600]", "mp", "ipv4/flow", "add",
				"destination-ipv4", "192.0.2.0/24", "protocol", "=6", "destination-port", "=80", "source-port", "=1024", "tcp-flags", "syn&ack"},
		},
		{
			"v4 bare protocol parses same as =6",
			[]string{"mp", "ipv4/flow", "add", "destination-ipv4", "192.0.2.0/24", "protocol", "6"},
		},
		{
			"v4 discard as rate 0",
			[]string{"extended-community", "[rate-limit:0]", "mp", "ipv4/flow", "add", "destination-ipv4", "203.0.113.5/32"},
		},
		{
			"v6 rate-limit uses destination-ipv6 keyword",
			[]string{"extended-community", "[rate-limit:1000]", "mp", "ipv6/flow", "add", "destination-ipv6", "2001:db8::/32", "protocol", "=17"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseUpdateText(tt.args)
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)
			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.NotEmpty(t, fs.Components())
			assert.Equal(t, flowspec.FlowDestPrefix, fs.Components()[0].Type())
		})
	}
}

// TestParseUpdateText_FlowSpecProtocol verifies protocol component parsing.
//
// VALIDATES: Protocol names (tcp/udp/icmp) and numbers translate correctly.
// PREVENTS: Protocol component not parsed.
func TestParseUpdateText_FlowSpecProtocol(t *testing.T) {
	tests := []struct {
		name     string
		protocol string
		want     uint8
	}{
		{"tcp", "tcp", 6},
		{"udp", "udp", 17},
		{"icmp", "icmp", 1},
		{"gre", "gre", 47},
		{"numeric", "89", 89}, // OSPF
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseUpdateText([]string{
				"mp", "ipv4/flow", "add", "protocol", tt.protocol,
			})
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.Len(t, fs.Components(), 1)
			assert.Equal(t, flowspec.FlowIPProtocol, fs.Components()[0].Type())
		})
	}
}

// TestParseUpdateText_FlowSpecPort verifies port with operators.
//
// VALIDATES: Port operators (=, >, <, >=, <=) parsed correctly.
// PREVENTS: Port operator syntax errors.
func TestParseUpdateText_FlowSpecPort(t *testing.T) {
	tests := []struct {
		name string
		port string
		op   flowspec.FlowOperator
		val  uint64
	}{
		{"equal", "=80", flowspec.FlowOpEqual, 80},
		{"gt", ">1024", flowspec.FlowOpGreater, 1024},
		{"lt", "<1024", flowspec.FlowOpLess, 1024},
		{"ge", ">=1024", flowspec.FlowOpGreater | flowspec.FlowOpEqual, 1024},
		{"le", "<=1024", flowspec.FlowOpLess | flowspec.FlowOpEqual, 1024},
		{"bare", "80", flowspec.FlowOpEqual, 80}, // default to equal
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseUpdateText([]string{
				"mp", "ipv4/flow", "add", "destination-port", tt.port,
			})
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.Len(t, fs.Components(), 1)
			assert.Equal(t, flowspec.FlowDestPort, fs.Components()[0].Type())
		})
	}
}

// TestParseUpdateText_FlowSpecPortRange verifies port range syntax.
//
// VALIDATES: Port range (>=1 <=1023) creates two matches with AND.
// PREVENTS: Port range not being parsed as AND condition.
func TestParseUpdateText_FlowSpecPortRange(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "destination-port", ">=1", "<=1023",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowDestPort, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecMultipleComponents verifies multiple components.
//
// VALIDATES: Multiple match components combine with AND logic.
// PREVENTS: Only first component being parsed.
func TestParseUpdateText_FlowSpecMultipleComponents(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add",
		"destination-ipv4", "10.0.0.0/24",
		"protocol", "tcp",
		"destination-port", "=80",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 3)

	// Verify all three components present (order may vary due to sorting)
	types := make(map[flowspec.FlowComponentType]bool)
	for _, c := range fs.Components() {
		types[c.Type()] = true
	}
	assert.True(t, types[flowspec.FlowDestPrefix])
	assert.True(t, types[flowspec.FlowIPProtocol])
	assert.True(t, types[flowspec.FlowDestPort])
}

// TestParseUpdateText_FlowSpecWithdraw verifies del syntax for FlowSpec.
//
// VALIDATES: del creates withdrawal for FlowSpec rule.
// PREVENTS: FlowSpec withdraw not working.
func TestParseUpdateText_FlowSpecWithdraw(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "del", "destination-ipv4", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Withdraw, 1)
	require.Empty(t, result.Groups[0].Announce)

	fs := testExtractFlowSpec(t, result.Groups[0].Withdraw[0])
	require.Len(t, fs.Components(), 1)
}

// TestParseUpdateText_FlowSpecVPN verifies FlowSpec VPN with rd.
//
// VALIDATES: flowspec-vpn creates FlowSpecVPN NLRI with RD.
// PREVENTS: FlowSpec VPN not parsing RD.
func TestParseUpdateText_FlowSpecVPN(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow-vpn", "add", "rd", "65000:100",
		"destination-ipv4", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fsv := testExtractFlowSpecVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "0:65000:100", fsv.RD().String())
	require.Len(t, fsv.Components(), 1)
}

// TestParseUpdateText_FlowSpecIPv6 verifies IPv6 FlowSpec.
//
// VALIDATES: ipv6/flow with IPv6 prefix works.
// PREVENTS: IPv6 FlowSpec not being parsed.
func TestParseUpdateText_FlowSpecIPv6(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv6/flow", "add", "destination-ipv6", "2001:db8::/32",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	assert.Equal(t, family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIFlowSpec}, fs.Family())
}

// TestParseUpdateText_FlowSpecTCPFlags verifies TCP flags matching.
//
// VALIDATES: tcp-flags component with flag names.
// PREVENTS: TCP flags not parsed.
func TestParseUpdateText_FlowSpecTCPFlags(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "tcp-flags", "syn", "ack",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowTCPFlags, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecFragment verifies fragment component.
//
// VALIDATES: fragment component with fragment flags.
// PREVENTS: Fragment component not parsed.
func TestParseUpdateText_FlowSpecFragment(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "fragment", "dont-fragment",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowFragment, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecTCPFlagsOperators verifies bitmask operators.
//
// VALIDATES: !, =, & operators work per RFC 8955 Section 4.2.1.2.
// PREVENTS: Bitmask operators not parsed correctly.
func TestParseUpdateText_FlowSpecTCPFlagsOperators(t *testing.T) {
	tests := []struct {
		name   string
		flags  []string
		wantOp flowspec.FlowOperator
		wantV  uint8
	}{
		{"bare_flag", []string{"syn"}, 0, 0x02},
		{"match_exact", []string{"=syn"}, flowspec.FlowOpMatch, 0x02},
		{"not_flag", []string{"!rst"}, flowspec.FlowOpNot, 0x04},
		{"not_match", []string{"!=ack"}, flowspec.FlowOpNot | flowspec.FlowOpMatch, 0x10},
		{"combined_flags", []string{"syn&ack"}, 0, 0x12},                     // SYN + ACK
		{"exact_combined", []string{"=syn&ack"}, flowspec.FlowOpMatch, 0x12}, // exact SYN+ACK
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", "ipv4/flow", "add", "tcp-flags"}, tt.flags...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.Len(t, fs.Components(), 1)
			assert.Equal(t, flowspec.FlowTCPFlags, fs.Components()[0].Type())
		})
	}
}

// TestParseUpdateText_FlowSpecFragmentOperators verifies fragment bitmask operators.
//
// VALIDATES: !, =, & operators work for fragment component.
// PREVENTS: Fragment operators not parsed correctly.
func TestParseUpdateText_FlowSpecFragmentOperators(t *testing.T) {
	tests := []struct {
		name  string
		flags []string
	}{
		{"bare_flag", []string{"dont-fragment"}},
		{"not_flag", []string{"!is-fragment"}},
		{"match_exact", []string{"=first-fragment"}},
		{"combined", []string{"dont-fragment&first-fragment"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", "ipv4/flow", "add", "fragment"}, tt.flags...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.Len(t, fs.Components(), 1)
			assert.Equal(t, flowspec.FlowFragment, fs.Components()[0].Type())
		})
	}
}

// TestParseUpdateText_FlowSpecMissingAdd verifies error without add/del.
//
// VALIDATES: FlowSpec without add/del returns appropriate error.
// PREVENTS: Components parsed without mode.
func TestParseUpdateText_FlowSpecMissingAdd(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "destination-ipv4", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrMissingAddDel)
}

// TestParseUpdateText_FlowSpecVPNMissingRD verifies VPN requires RD.
//
// VALIDATES: flowspec-vpn without rd returns error.
// PREVENTS: FlowSpec VPN created without RD.
func TestParseUpdateText_FlowSpecVPNMissingRD(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"mp", "ipv4/flow-vpn", "add", "destination-ipv4", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, route.ErrMissingRD)
}

// ============================================================================
// Extended Community Function Syntax Tests
// ============================================================================

// TestParseUpdateText_ExtCommTrafficRate verifies traffic-rate function.
//
// VALIDATES: extended-community traffic-rate <asn> <rate> creates correct extcomm.
// PREVENTS: Traffic-rate function not parsed.
func TestParseUpdateText_ExtCommTrafficRate(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"extended-community", "traffic-rate", "65000", "1000000",
		"mp", "ipv4/flow", "add", "destination-ipv4", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, testExtractExtCommunities(t, result.Groups[0].Wire), 1)
}

// TestParseUpdateText_ExtCommTrafficRatePackets verifies RFC 8955 packet-rate function.
//
// VALIDATES: extended-community traffic-rate <asn> <rate> packets creates subtype 0x0c extcomm.
// PREVENTS: ExaBGP FlowSpec packet-rate actions being rejected by update text.
func TestParseUpdateText_ExtCommTrafficRatePackets(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"extended-community", "traffic-rate", "65000", "1000", "packets",
		"mp", "ipv4/flow", "add", "destination-ipv4", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	extcomms := testExtractExtCommunities(t, result.Groups[0].Wire)
	require.Len(t, extcomms, 1)
	assert.Equal(t, attribute.ExtendedCommunity{0x80, 0x0c, 0xfd, 0xe8, 0x44, 0x7a, 0x00, 0x00}, extcomms[0])
}

// TestParseUpdateText_ExtCommDiscard verifies discard sugar.
//
// VALIDATES: discard creates traffic-rate 0 0.
// PREVENTS: Discard sugar not working.
func TestParseUpdateText_ExtCommDiscard(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"extended-community", "discard",
		"mp", "ipv4/flow", "add", "destination-ipv4", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, testExtractExtCommunities(t, result.Groups[0].Wire), 1)
}

// TestParseUpdateText_ExtCommRedirect verifies redirect function.
//
// VALIDATES: extended-community redirect <asn> <value> creates redirect RT.
// PREVENTS: Redirect function not parsed.
func TestParseUpdateText_ExtCommRedirect(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"extended-community", "redirect", "65000", "100",
		"mp", "ipv4/flow", "add", "destination-ipv4", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, testExtractExtCommunities(t, result.Groups[0].Wire), 1)
}

// TestParseUpdateText_ExtCommTrafficMarking verifies traffic-marking function.
//
// VALIDATES: extended-community traffic-marking <dscp> creates correct extcomm.
// PREVENTS: Traffic-marking function not parsed.
func TestParseUpdateText_ExtCommTrafficMarking(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"extended-community", "traffic-marking", "46",
		"mp", "ipv4/flow", "add", "destination-ipv4", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, testExtractExtCommunities(t, result.Groups[0].Wire), 1)
}

// TestParseUpdateText_ExtCommRateLimitPacketsList verifies ExaBGP list syntax.
//
// VALIDATES: extended-community [rate-limit:N:packets] creates RFC 8955 subtype 0x0c.
// PREVENTS: ExaBGP API commands carrying packet-rate actions from losing the action.
func TestParseUpdateText_ExtCommRateLimitPacketsList(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"extended-community", "[rate-limit:1000:packets]",
		"mp", "ipv4/flow", "add", "source-ipv4", "10.0.1.0/24", "protocol", "tcp", "destination-port", "=3128",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	extcomms := testExtractExtCommunities(t, result.Groups[0].Wire)
	require.Len(t, extcomms, 1)
	assert.Equal(t, attribute.ExtendedCommunity{0x80, 0x0c, 0x00, 0x00, 0x44, 0x7a, 0x00, 0x00}, extcomms[0])
}

// TestParseUpdateText_ExtCommRateLimitPacketsLegacyList verifies ExaBGP 5.0 list syntax.
//
// VALIDATES: extended-community [rate-limit-packets:N] stays accepted as a legacy alias.
// PREVENTS: ExaBGP 5.0 packet-rate actions being rejected by update text.
func TestParseUpdateText_ExtCommRateLimitPacketsLegacyList(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"extended-community", "[rate-limit-packets:1000]",
		"mp", "ipv4/flow", "add", "source-ipv4", "10.0.1.0/24", "protocol", "tcp", "destination-port", "=3128",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	extcomms := testExtractExtCommunities(t, result.Groups[0].Wire)
	require.Len(t, extcomms, 1)
	assert.Equal(t, attribute.ExtendedCommunity{0x80, 0x0c, 0x00, 0x00, 0x44, 0x7a, 0x00, 0x00}, extcomms[0])
}

// TestParseUpdateText_FlowSpecSourcePrefix verifies source prefix component.
//
// VALIDATES: source prefix component parsed correctly.
// PREVENTS: Only destination prefix working.
func TestParseUpdateText_FlowSpecSourcePrefix(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "source-ipv4", "192.168.1.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowSourcePrefix, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecICMPType verifies ICMP type component.
//
// VALIDATES: icmp-type component parsed.
// PREVENTS: ICMP type not recognized.
func TestParseUpdateText_FlowSpecICMPType(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "icmp-type", "8", // Echo request
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowICMPType, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecICMPCode verifies ICMP code component.
//
// VALIDATES: icmp-code component parsed.
// PREVENTS: ICMP code not recognized.
func TestParseUpdateText_FlowSpecICMPCode(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "icmp-code", "0",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowICMPCode, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecDSCP verifies DSCP component.
//
// VALIDATES: dscp component parsed.
// PREVENTS: DSCP not recognized.
func TestParseUpdateText_FlowSpecDSCP(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "dscp", "46", // EF
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowDSCP, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecPacketLength verifies packet-length component.
//
// VALIDATES: packet-length component parsed.
// PREVENTS: Packet length not recognized.
func TestParseUpdateText_FlowSpecPacketLength(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "packet-length", ">=100", "<=1500",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowPacketLength, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecSourcePort verifies source-port component.
//
// VALIDATES: source-port component parsed.
// PREVENTS: Source port not recognized.
func TestParseUpdateText_FlowSpecSourcePort(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "source-port", "=443",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowSourcePort, fs.Components()[0].Type())
}

// TestParseUpdateText_FlowSpecPort verifies port (any) component.
//
// VALIDATES: port component (matches src OR dst) parsed.
// PREVENTS: Generic port component not recognized.
func TestParseUpdateText_FlowSpecPortComponent(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/flow", "add", "port", "=22",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)

	fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
	require.Len(t, fs.Components(), 1)
	assert.Equal(t, flowspec.FlowPort, fs.Components()[0].Type())
}

// ============================================================================
// Comprehensive FlowSpec Component Combination Tests
// ============================================================================

// TestParseUpdateText_FlowSpecAllComponentTypes verifies all 12 component types.
//
// VALIDATES: Every RFC 8955 component type is parseable.
// PREVENTS: Missing component implementations.
func TestParseUpdateText_FlowSpecAllComponentTypes(t *testing.T) {
	tests := []struct {
		name      string
		component []string
		wantType  flowspec.FlowComponentType
	}{
		{"destination-ipv4", []string{"destination-ipv4", "10.0.0.0/24"}, flowspec.FlowDestPrefix},
		{"source-ipv4", []string{"source-ipv4", "192.168.0.0/16"}, flowspec.FlowSourcePrefix},
		{"protocol_tcp", []string{"protocol", "tcp"}, flowspec.FlowIPProtocol},
		{"protocol_udp", []string{"protocol", "udp"}, flowspec.FlowIPProtocol},
		{"protocol_icmp", []string{"protocol", "icmp"}, flowspec.FlowIPProtocol},
		{"protocol_gre", []string{"protocol", "gre"}, flowspec.FlowIPProtocol},
		{"protocol_numeric", []string{"protocol", "47"}, flowspec.FlowIPProtocol},
		{"port", []string{"port", "=80"}, flowspec.FlowPort},
		{"destination-port", []string{"destination-port", "=443"}, flowspec.FlowDestPort},
		{"source-port", []string{"source-port", ">=1024"}, flowspec.FlowSourcePort},
		{"icmp-type", []string{"icmp-type", "8"}, flowspec.FlowICMPType},
		{"icmp-code", []string{"icmp-code", "0"}, flowspec.FlowICMPCode},
		{"tcp-flags", []string{"tcp-flags", "syn"}, flowspec.FlowTCPFlags},
		{"packet-length", []string{"packet-length", ">=64"}, flowspec.FlowPacketLength},
		{"dscp", []string{"dscp", "46"}, flowspec.FlowDSCP},
		{"fragment", []string{"fragment", "dont-fragment"}, flowspec.FlowFragment},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", "ipv4/flow", "add"}, tt.component...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err, "component %s failed", tt.name)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.Len(t, fs.Components(), 1, "expected 1 component for %s", tt.name)
			assert.Equal(t, tt.wantType, fs.Components()[0].Type())
		})
	}
}

// TestParseUpdateText_FlowSpecNumericOperators verifies all numeric operators.
//
// VALIDATES: =, >, <, >=, <= operators work for numeric components.
// PREVENTS: Operator parsing failures.
func TestParseUpdateText_FlowSpecNumericOperators(t *testing.T) {
	operators := []string{"=80", ">80", "<80", ">=80", "<=80", "80"}
	components := []string{"port", "destination-port", "source-port", "packet-length"}

	for _, comp := range components {
		for _, op := range operators {
			t.Run(comp+"_"+op, func(t *testing.T) {
				result, err := ParseUpdateText([]string{
					"mp", "ipv4/flow", "add", comp, op,
				})
				require.NoError(t, err, "%s %s failed", comp, op)
				require.Len(t, result.Groups, 1)
				require.Len(t, result.Groups[0].Announce, 1)

				fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
				require.Len(t, fs.Components(), 1)
			})
		}
	}
}

// TestParseUpdateText_FlowSpecBitmaskWireEncoding verifies wire encoding of bitmask operators.
//
// VALIDATES: Operator bytes encode correctly per RFC 8955 Section 4.2.1.2.
// PREVENTS: Wrong bit positions for NOT/Match/And operators.
func TestParseUpdateText_FlowSpecBitmaskWireEncoding(t *testing.T) {
	tests := []struct {
		name     string
		flags    []string
		wantOps  []flowspec.FlowOperator // Expected Op field per match
		wantAnds []bool                  // Expected And field per match
		wantVals []uint64                // Expected Value field per match
	}{
		{
			name:     "bare_syn",
			flags:    []string{"syn"},
			wantOps:  []flowspec.FlowOperator{0}, // INCLUDE = 0x00
			wantAnds: []bool{false},
			wantVals: []uint64{0x02},
		},
		{
			name:     "match_syn",
			flags:    []string{"=syn"},
			wantOps:  []flowspec.FlowOperator{flowspec.FlowOpMatch}, // 0x01
			wantAnds: []bool{false},
			wantVals: []uint64{0x02},
		},
		{
			name:     "not_syn",
			flags:    []string{"!syn"},
			wantOps:  []flowspec.FlowOperator{flowspec.FlowOpNot}, // 0x02
			wantAnds: []bool{false},
			wantVals: []uint64{0x02},
		},
		{
			name:     "not_match_syn",
			flags:    []string{"!=syn"},
			wantOps:  []flowspec.FlowOperator{flowspec.FlowOpNot | flowspec.FlowOpMatch}, // 0x03
			wantAnds: []bool{false},
			wantVals: []uint64{0x02},
		},
		{
			name:     "syn_and_ack",
			flags:    []string{"syn&ack"},
			wantOps:  []flowspec.FlowOperator{0, 0}, // Two terms: SYN set AND ACK set
			wantAnds: []bool{false, true},
			wantVals: []uint64{0x02, 0x10},
		},
		{
			name:     "syn_plus_ack",
			flags:    []string{"syn+ack"},
			wantOps:  []flowspec.FlowOperator{0}, // One operand of two bits
			wantAnds: []bool{false},
			wantVals: []uint64{0x12}, // SYN(0x02) | ACK(0x10) = 0x12
		},
		{
			name:     "syn_or_ack_tokens",
			flags:    []string{"syn", "ack"},
			wantOps:  []flowspec.FlowOperator{0, 0}, // Two matches, OR logic (And=false)
			wantAnds: []bool{false, false},
			wantVals: []uint64{0x02, 0x10},
		},
		{
			name:     "syn_and_not_rst",
			flags:    []string{"syn", "&!rst"},
			wantOps:  []flowspec.FlowOperator{0, flowspec.FlowOpNot}, // syn=0, !rst=0x02
			wantAnds: []bool{false, true},                            // Second has And=true
			wantVals: []uint64{0x02, 0x04},
		},
		{
			name:     "match_syn_and_not_rst",
			flags:    []string{"=syn", "&!rst"},
			wantOps:  []flowspec.FlowOperator{flowspec.FlowOpMatch, flowspec.FlowOpNot}, // =syn=0x01, !rst=0x02
			wantAnds: []bool{false, true},
			wantVals: []uint64{0x02, 0x04},
		},
		{
			name:     "ece_cwr",
			flags:    []string{"ece+cwr"},
			wantOps:  []flowspec.FlowOperator{0},
			wantAnds: []bool{false},
			wantVals: []uint64{0xC0}, // ECE(0x40) | CWR(0x80) = 0xC0
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", "ipv4/flow", "add", "tcp-flags"}, tt.flags...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.Len(t, fs.Components(), 1)

			comp := fs.Components()[0]
			assert.Equal(t, flowspec.FlowTCPFlags, comp.Type())

			// Get the matches from the component
			type matchGetter interface {
				Matches() []flowspec.FlowMatch
			}
			mg, ok := comp.(matchGetter)
			require.True(t, ok, "component should have Matches() method")

			matches := mg.Matches()
			require.Len(t, matches, len(tt.wantOps), "wrong number of matches")

			for i, m := range matches {
				assert.Equal(t, tt.wantOps[i], m.Op, "match[%d] Op mismatch", i)
				assert.Equal(t, tt.wantAnds[i], m.And, "match[%d] And mismatch", i)
				assert.Equal(t, tt.wantVals[i], m.Value, "match[%d] Value mismatch", i)
			}
		})
	}
}

// TestParseUpdateText_FlowSpecBitmaskWireBytes verifies actual wire bytes output.
//
// VALIDATES: Full wire encoding matches RFC 8955 Section 4.2.1.2.
// PREVENTS: Incorrect operator byte assembly.
func TestParseUpdateText_FlowSpecBitmaskWireBytes(t *testing.T) {
	tests := []struct {
		name      string
		flags     []string
		wantBytes []byte // Expected component bytes (type + [op, value]+)
	}{
		{
			name:  "bare_syn",
			flags: []string{"syn"},
			// Type=9, Op=0x80 (End), Value=0x02
			wantBytes: []byte{0x09, 0x80, 0x02},
		},
		{
			name:  "match_syn",
			flags: []string{"=syn"},
			// Type=9, Op=0x81 (End|Match), Value=0x02
			wantBytes: []byte{0x09, 0x81, 0x02},
		},
		{
			name:  "not_syn",
			flags: []string{"!syn"},
			// Type=9, Op=0x82 (End|Not), Value=0x02
			wantBytes: []byte{0x09, 0x82, 0x02},
		},
		{
			name:  "not_match_syn",
			flags: []string{"!=syn"},
			// Type=9, Op=0x83 (End|Not|Match), Value=0x02
			wantBytes: []byte{0x09, 0x83, 0x02},
		},
		{
			name:  "syn_and_not_rst",
			flags: []string{"syn", "&!rst"},
			// Type=9, Op1=0x00 (no End), Value1=0x02, Op2=0xC2 (End|And|Not), Value2=0x04
			wantBytes: []byte{0x09, 0x00, 0x02, 0xC2, 0x04},
		},
		{
			name:  "match_syn_and_not_match_rst",
			flags: []string{"=syn", "&!=rst"},
			// Type=9, Op1=0x01 (Match), Value1=0x02, Op2=0xC3 (End|And|Not|Match), Value2=0x04
			wantBytes: []byte{0x09, 0x01, 0x02, 0xC3, 0x04},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", "ipv4/flow", "add", "tcp-flags"}, tt.flags...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.Len(t, fs.Components(), 1)

			// Get component bytes
			gotBytes := fs.Components()[0].Bytes()
			assert.Equal(t, tt.wantBytes, gotBytes,
				"wire bytes mismatch\nwant: %02x\ngot:  %02x", tt.wantBytes, gotBytes)
		})
	}
}

// TestParseUpdateText_FlowSpecTCPFlagsAllOperators verifies all bitmask operators for tcp-flags.
//
// VALIDATES: All RFC 8955 Section 4.2.1.2 bitmask operators.
// PREVENTS: Bitmask operator combinations not working.
func TestParseUpdateText_FlowSpecTCPFlagsAllOperators(t *testing.T) {
	tests := []struct {
		name  string
		flags []string
	}{
		// Single flag with different operators
		{"bare_syn", []string{"syn"}},
		{"bare_ack", []string{"ack"}},
		{"bare_fin", []string{"fin"}},
		{"bare_rst", []string{"rst"}},
		{"bare_psh", []string{"psh"}},
		{"bare_urg", []string{"urg"}},
		// Match operator (exact)
		{"match_syn", []string{"=syn"}},
		{"match_ack", []string{"=ack"}},
		// NOT operator
		{"not_syn", []string{"!syn"}},
		{"not_rst", []string{"!rst"}},
		// NOT + Match
		{"not_match_syn", []string{"!=syn"}},
		{"not_match_ack", []string{"!=ack"}},
		// Combined flags (single token)
		{"syn_ack", []string{"syn&ack"}},
		{"match_syn_ack", []string{"=syn&ack"}},
		{"not_syn_ack", []string{"!syn&ack"}},
		{"syn_ack_fin", []string{"syn&ack&fin"}},
		// Multiple tokens (OR between them)
		{"syn_or_ack", []string{"syn", "ack"}},
		{"syn_or_rst", []string{"syn", "rst"}},
		// AND between tokens
		{"syn_and_ack", []string{"syn", "&ack"}},
		{"syn_and_not_rst", []string{"syn", "&!rst"}},
		// Complex combinations
		{"match_syn_and_not_rst", []string{"=syn", "&!rst"}},
		{"syn_ack_and_not_fin", []string{"syn&ack", "&!fin"}},
		// ECN flags (RFC 3168)
		{"ece_flag", []string{"ece"}},
		{"cwr_flag", []string{"cwr"}},
		{"ece_cwr", []string{"ece&cwr"}},
		{"syn_ece_cwr", []string{"syn&ece&cwr"}},
		{"match_ece", []string{"=ece"}},
		{"not_cwr", []string{"!cwr"}},
		// ExaBGP compatibility
		{"push_alias", []string{"push"}}, // alias for psh
		{"push_ack", []string{"push&ack"}},
		{"match_push", []string{"=push"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", "ipv4/flow", "add", "tcp-flags"}, tt.flags...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err, "tcp-flags %v failed", tt.flags)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.Len(t, fs.Components(), 1)
			assert.Equal(t, flowspec.FlowTCPFlags, fs.Components()[0].Type())
		})
	}
}

// TestParseUpdateText_FlowSpecFragmentAllOperators verifies all bitmask operators for fragment.
//
// VALIDATES: All RFC 8955 Section 4.2.1.2 bitmask operators for fragment.
// PREVENTS: Fragment operator combinations not working.
func TestParseUpdateText_FlowSpecFragmentAllOperators(t *testing.T) {
	tests := []struct {
		name  string
		flags []string
	}{
		// Single flag
		{"dont_fragment", []string{"dont-fragment"}},
		{"is_fragment", []string{"is-fragment"}},
		{"first_fragment", []string{"first-fragment"}},
		{"last_fragment", []string{"last-fragment"}},
		// Match operator
		{"match_df", []string{"=dont-fragment"}},
		{"match_isf", []string{"=is-fragment"}},
		// NOT operator
		{"not_df", []string{"!dont-fragment"}},
		{"not_isf", []string{"!is-fragment"}},
		{"not_ff", []string{"!first-fragment"}},
		// NOT + Match
		{"not_match_df", []string{"!=dont-fragment"}},
		// Combined flags
		{"df_ff", []string{"dont-fragment&first-fragment"}},
		{"not_df_ff", []string{"!dont-fragment&first-fragment"}},
		// Multiple tokens
		{"df_or_isf", []string{"dont-fragment", "is-fragment"}},
		{"df_and_not_isf", []string{"dont-fragment", "&!is-fragment"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", "ipv4/flow", "add", "fragment"}, tt.flags...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err, "fragment %v failed", tt.flags)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			require.Len(t, fs.Components(), 1)
			assert.Equal(t, flowspec.FlowFragment, fs.Components()[0].Type())
		})
	}
}

// TestParseUpdateText_FlowSpecMultiComponent verifies multiple components combine with AND.
//
// VALIDATES: Multiple components create single rule with AND logic.
// PREVENTS: Component combination failures.
func TestParseUpdateText_FlowSpecMultiComponent(t *testing.T) {
	tests := []struct {
		name       string
		components []string
		wantCount  int
	}{
		{
			name:       "dest_proto",
			components: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp"},
			wantCount:  2,
		},
		{
			name:       "dest_proto_port",
			components: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp", "destination-port", "=80"},
			wantCount:  3,
		},
		{
			name:       "dest_src_proto_port",
			components: []string{"destination-ipv4", "10.0.0.0/24", "source-ipv4", "192.168.0.0/16", "protocol", "tcp", "destination-port", "=443"},
			wantCount:  4,
		},
		{
			name:       "dest_proto_flags",
			components: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp", "tcp-flags", "syn"},
			wantCount:  3,
		},
		{
			name:       "dest_proto_port_dscp",
			components: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp", "destination-port", "=80", "dscp", "46"},
			wantCount:  4,
		},
		{
			name:       "icmp_rule",
			components: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "icmp", "icmp-type", "8", "icmp-code", "0"},
			wantCount:  4,
		},
		{
			name:       "fragment_rule",
			components: []string{"destination-ipv4", "10.0.0.0/24", "fragment", "!is-fragment"},
			wantCount:  2,
		},
		{
			name:       "port_range",
			components: []string{"protocol", "tcp", "destination-port", ">=1", "<=1023"},
			wantCount:  2, // protocol + port (with range)
		},
		{
			name:       "full_tcp_rule",
			components: []string{"destination-ipv4", "10.0.0.0/24", "source-ipv4", "192.168.0.0/16", "protocol", "tcp", "destination-port", "=80", "tcp-flags", "=syn", "packet-length", ">=64", "<=1500"},
			wantCount:  6,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", "ipv4/flow", "add"}, tt.components...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err, "components %v failed", tt.components)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			assert.Len(t, fs.Components(), tt.wantCount, "expected %d components", tt.wantCount)
		})
	}
}

// TestParseUpdateText_FlowSpecIPv6Variants verifies IPv6 FlowSpec families.
//
// VALIDATES: IPv6 FlowSpec with IPv6 prefixes.
// PREVENTS: IPv6 family handling failures.
func TestParseUpdateText_FlowSpecIPv6Variants(t *testing.T) {
	tests := []struct {
		name       string
		family     string
		components []string
	}{
		{"ipv6_dest", "ipv6/flow", []string{"destination-ipv6", "2001:db8::/32"}},
		{"ipv6_src", "ipv6/flow", []string{"source-ipv6", "2001:db8:1::/48"}},
		{"ipv6_dest_proto", "ipv6/flow", []string{"destination-ipv6", "2001:db8::/32", "protocol", "tcp"}},
		{"ipv6_dest_proto_port", "ipv6/flow", []string{"destination-ipv6", "2001:db8::/32", "protocol", "tcp", "destination-port", "=80"}},
		{"ipv6_tcp_flags", "ipv6/flow", []string{"protocol", "tcp", "tcp-flags", "syn"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", tt.family, "add"}, tt.components...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err, "IPv6 %s failed", tt.name)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			assert.Equal(t, family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIFlowSpec}, fs.Family())
		})
	}
}

// TestParseUpdateText_FlowSpecVPNVariants verifies FlowSpec VPN with RD.
//
// VALIDATES: FlowSpec VPN requires and uses RD correctly.
// PREVENTS: VPN variant handling failures.
func TestParseUpdateText_FlowSpecVPNVariants(t *testing.T) {
	tests := []struct {
		name       string
		family     string
		rdInput    string // RD input format
		rdOutput   string // RD output format (with type prefix)
		components []string
	}{
		{"ipv4_vpn_basic", "ipv4/flow-vpn", "65000:100", "0:65000:100", []string{"destination-ipv4", "10.0.0.0/24"}},
		{"ipv4_vpn_full", "ipv4/flow-vpn", "1.2.3.4:100", "1:1.2.3.4:100", []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp", "destination-port", "=80"}},
		{"ipv6_vpn_basic", "ipv6/flow-vpn", "65000:200", "0:65000:200", []string{"destination-ipv6", "2001:db8::/32"}},
		{"ipv6_vpn_full", "ipv6/flow-vpn", "65000:300", "0:65000:300", []string{"destination-ipv6", "2001:db8::/32", "protocol", "tcp"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", tt.family, "add", "rd", tt.rdInput}, tt.components...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err, "VPN %s failed", tt.name)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)

			fsv := testExtractFlowSpecVPN(t, result.Groups[0].Announce[0])
			assert.Equal(t, tt.rdOutput, fsv.RD().String())
		})
	}
}

// TestParseUpdateText_FlowSpecWithdraw verifies del syntax for all components.
//
// VALIDATES: Withdrawal works for all component types.
// PREVENTS: Withdraw handling failures.
func TestParseUpdateText_FlowSpecWithdrawVariants(t *testing.T) {
	tests := []struct {
		name       string
		components []string
	}{
		{"dest_only", []string{"destination-ipv4", "10.0.0.0/24"}},
		{"dest_proto", []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp"}},
		{"dest_proto_port", []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp", "destination-port", "=80"}},
		{"full_rule", []string{"destination-ipv4", "10.0.0.0/24", "source-ipv4", "192.168.0.0/16", "protocol", "tcp", "tcp-flags", "syn"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"mp", "ipv4/flow", "del"}, tt.components...)
			result, err := ParseUpdateText(args)
			require.NoError(t, err, "withdraw %s failed", tt.name)
			require.Len(t, result.Groups, 1)
			require.Empty(t, result.Groups[0].Announce)
			require.Len(t, result.Groups[0].Withdraw, 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Withdraw[0])
			assert.Greater(t, len(fs.Components()), 0)
		})
	}
}

// TestParseUpdateText_FlowSpecErrors verifies error handling.
//
// VALIDATES: Appropriate errors for invalid inputs.
// PREVENTS: Silent failures or panics on bad input.
func TestParseUpdateText_FlowSpecErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "missing_add_del",
			args:    []string{"mp", "ipv4/flow", "destination-ipv4", "10.0.0.0/24"},
			wantErr: "add' or 'del",
		},
		{
			name:    "vpn_missing_rd",
			args:    []string{"mp", "ipv4/flow-vpn", "add", "destination-ipv4", "10.0.0.0/24"},
			wantErr: "rd required",
		},
		{
			name:    "invalid_prefix",
			args:    []string{"mp", "ipv4/flow", "add", "destination-ipv4", "not-a-prefix"},
			wantErr: "invalid",
		},
		{
			name:    "ipv4_prefix_for_ipv6",
			args:    []string{"mp", "ipv6/flow", "add", "destination-ipv6", "10.0.0.0/24"},
			wantErr: "IPv4",
		},
		{
			name:    "ipv6_prefix_for_ipv4",
			args:    []string{"mp", "ipv4/flow", "add", "destination-ipv4", "2001:db8::/32"},
			wantErr: "IPv6",
		},
		{
			name:    "unknown_protocol",
			args:    []string{"mp", "ipv4/flow", "add", "protocol", "unknown"},
			wantErr: "invalid protocol",
		},
		{
			name:    "invalid_tcp_flag",
			args:    []string{"mp", "ipv4/flow", "add", "tcp-flags", "unknown"},
			wantErr: "is not a flag",
		},
		{
			name:    "invalid_fragment_type",
			args:    []string{"mp", "ipv4/flow", "add", "fragment", "unknown"},
			wantErr: "is not a flag",
		},
		{
			name:    "missing_destination_value",
			args:    []string{"mp", "ipv4/flow", "add", "destination-ipv4"},
			wantErr: "requires prefix",
		},
		{
			name:    "missing_protocol_value",
			args:    []string{"mp", "ipv4/flow", "add", "protocol"},
			wantErr: "requires",
		},
		{
			name:    "empty_flowspec",
			args:    []string{"mp", "ipv4/flow", "add"},
			wantErr: "no prefixes", // FlowSpec requires at least one component
		},
		{
			name:    "port_value_overflow",
			args:    []string{"mp", "ipv4/flow", "add", "destination-port", "99999"},
			wantErr: "exceeds max",
		},
		{
			name:    "dscp_value_overflow",
			args:    []string{"mp", "ipv4/flow", "add", "dscp", "64"},
			wantErr: "exceeds max",
		},
		{
			name:    "protocol_value_overflow",
			args:    []string{"mp", "ipv4/flow", "add", "protocol", "256"},
			wantErr: "invalid protocol", // ParseUint with 8-bit limit catches this
		},
		{
			name:    "icmp_type_overflow",
			args:    []string{"mp", "ipv4/flow", "add", "icmp-type", "256"},
			wantErr: "exceeds max",
		},
		{
			name:    "icmp_code_overflow",
			args:    []string{"mp", "ipv4/flow", "add", "icmp-code", "256"},
			wantErr: "exceeds max",
		},
		{
			name:    "source_port_overflow",
			args:    []string{"mp", "ipv4/flow", "add", "source-port", "65536"},
			wantErr: "exceeds max",
		},
		{
			name:    "packet_length_overflow",
			args:    []string{"mp", "ipv4/flow", "add", "packet-length", "65536"},
			wantErr: "exceeds max",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseUpdateText(tt.args)
			require.Error(t, err, "expected error for %s", tt.name)
			assert.Contains(t, strings.ToLower(err.Error()), strings.ToLower(tt.wantErr),
				"error %q should contain %q", err.Error(), tt.wantErr)
		})
	}
}

// TestParseUpdateText_FlowSpecBoundaryValues verifies max valid values are accepted.
//
// VALIDATES: Maximum valid values for each component type parse correctly.
// PREVENTS: Off-by-one errors in range validation.
func TestParseUpdateText_FlowSpecBoundaryValues(t *testing.T) {
	tests := []struct {
		name      string
		component string
		value     string
	}{
		{"port_max", "destination-port", "65535"},
		{"port_zero", "destination-port", "0"},
		{"dscp_max", "dscp", "63"},
		{"dscp_zero", "dscp", "0"},
		{"icmp_type_max", "icmp-type", "255"},
		{"icmp_code_max", "icmp-code", "255"},
		{"packet_length_max", "packet-length", "65535"},
		{"source_port_max", "source-port", "65535"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseUpdateText([]string{
				"mp", "ipv4/flow", "add", tt.component, tt.value,
			})
			require.NoError(t, err, "%s=%s should be valid", tt.component, tt.value)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)
		})
	}
}

// TestParseUpdateText_FlowSpecWithExtComm verifies FlowSpec with actions.
//
// VALIDATES: Extended community actions combined with FlowSpec NLRI.
// PREVENTS: Action + NLRI combination failures.
func TestParseUpdateText_FlowSpecWithExtComm(t *testing.T) {
	tests := []struct {
		name       string
		extcomm    []string
		components []string
	}{
		{
			name:       "traffic_rate",
			extcomm:    []string{"extended-community", "traffic-rate", "65000", "1000000"},
			components: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp", "destination-port", "=80"},
		},
		{
			name:       "discard",
			extcomm:    []string{"extended-community", "discard"},
			components: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "udp"},
		},
		{
			name:       "redirect",
			extcomm:    []string{"extended-community", "redirect", "65000", "100"},
			components: []string{"destination-ipv4", "10.0.0.0/24"},
		},
		{
			name:       "traffic_marking",
			extcomm:    []string{"extended-community", "traffic-marking", "46"},
			components: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp"},
		},
		{
			name:       "traffic_rate_packets",
			extcomm:    []string{"extended-community", "traffic-rate", "65000", "1000", "packets"},
			components: []string{"destination-ipv4", "10.0.0.0/24", "protocol", "tcp"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nlriPart := append([]string{"mp", "ipv4/flow", "add"}, tt.components...)
			args := append(tt.extcomm, nlriPart...) //nolint:gocritic // appendAssign: intentional
			result, err := ParseUpdateText(args)
			require.NoError(t, err, "extcomm+flowspec %s failed", tt.name)
			require.Len(t, result.Groups, 1)
			require.Len(t, result.Groups[0].Announce, 1)
			require.Len(t, testExtractExtCommunities(t, result.Groups[0].Wire), 1)

			fs := testExtractFlowSpec(t, result.Groups[0].Announce[0])
			assert.Greater(t, len(fs.Components()), 0)
		})
	}
}

// TestParseUpdateText_EORIPv4Unicast verifies EOR parsing for IPv4 unicast.
//
// VALIDATES: "nlri eor" produces EORFamilies with correct family.
// PREVENTS: EOR command being rejected or parsed incorrectly.
// RFC 4724 Section 2: End-of-RIB marker.
func TestParseUpdateText_EORIPv4Unicast(t *testing.T) {
	result, err := ParseUpdateText([]string{"nlri", "eor"})
	require.NoError(t, err)
	require.Len(t, result.EORFamilies, 1)
	assert.Equal(t, family.IPv4Unicast, result.EORFamilies[0])
	assert.Empty(t, result.Groups, "EOR should not produce NLRI groups")
}

// TestParseUpdateText_EORIPv6Unicast verifies EOR parsing for IPv6 unicast.
//
// VALIDATES: "mp ipv6/unicast eor" produces EORFamilies with correct family.
// PREVENTS: IPv6 family being rejected.
// RFC 4724 Section 2: End-of-RIB marker.
func TestParseUpdateText_EORIPv6Unicast(t *testing.T) {
	result, err := ParseUpdateText([]string{"mp", "ipv6/unicast", "eor"})
	require.NoError(t, err)
	require.Len(t, result.EORFamilies, 1)
	assert.Equal(t, family.IPv6Unicast, result.EORFamilies[0])
}

// TestParseUpdateText_EORL2VPNEVPN verifies EOR parsing for L2VPN/EVPN.
//
// VALIDATES: "mp l2vpn/evpn eor" produces EORFamilies with correct family.
// PREVENTS: EVPN EOR being rejected.
// RFC 4724 Section 2: End-of-RIB marker.
func TestParseUpdateText_EORL2VPNEVPN(t *testing.T) {
	result, err := ParseUpdateText([]string{"mp", "l2vpn/evpn", "eor"})
	require.NoError(t, err)
	require.Len(t, result.EORFamilies, 1)
	assert.Equal(t, family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}, result.EORFamilies[0])
}

// TestParseUpdateText_EORL2VPNVPLS verifies EOR parsing for L2VPN/VPLS.
//
// VALIDATES: "mp l2vpn/vpls eor" produces EORFamilies with correct family.
// PREVENTS: VPLS EOR being rejected.
// RFC 4724 Section 2: End-of-RIB marker.
func TestParseUpdateText_EORL2VPNVPLS(t *testing.T) {
	result, err := ParseUpdateText([]string{"mp", "l2vpn/vpls", "eor"})
	require.NoError(t, err)
	require.Len(t, result.EORFamilies, 1)
	assert.Equal(t, family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIVPLS}, result.EORFamilies[0])
}

// TestParseUpdateText_EORMultipleFamilies verifies multiple EOR families.
//
// VALIDATES: Multiple "nlri <family> eor" sections accumulate.
// PREVENTS: Only first EOR being parsed.
func TestParseUpdateText_EORMultipleFamilies(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nlri", "eor",
		"mp", "ipv6/unicast", "eor",
	})
	require.NoError(t, err)
	require.Len(t, result.EORFamilies, 2)
	assert.Equal(t, family.IPv4Unicast, result.EORFamilies[0])
	assert.Equal(t, family.IPv6Unicast, result.EORFamilies[1])
}

// TestParseUpdateText_EORWithNLRI verifies EOR can coexist with NLRI.
//
// VALIDATES: EOR and NLRI sections in same command both work.
// PREVENTS: EOR breaking NLRI parsing or vice versa.
func TestParseUpdateText_EORWithNLRI(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"origin", "igp",
		"mp", "ipv6/unicast", "eor",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Len(t, result.EORFamilies, 1)
	assert.Equal(t, family.IPv6Unicast, result.EORFamilies[0])
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
}

// TestParseUpdateText_VPLSBasic verifies basic VPLS parsing.
//
// VALIDATES: "mp l2vpn/vpls add rd ... ve-id ... label ..." produces correct VPLS NLRI.
// PREVENTS: VPLS family being rejected.
// RFC 4761 Section 3.2.2: VPLS BGP NLRI format.
func TestParseUpdateText_VPLSBasic(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "l2vpn/vpls", "add",
		"rd", "1:1",
		"ve-id", "1",
		"ve-block-offset", "0",
		"ve-block-size", "10",
		"label-base", "1000",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
	assert.Equal(t, family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIVPLS}, result.Groups[0].Family)

	wireNLRI, ok := result.Groups[0].Announce[0].(*nlri.WireNLRI)
	require.True(t, ok, "expected WireNLRI, got %T", result.Groups[0].Announce[0])
	// Parse wire bytes via VPLS parser (test imports tolerated)
	vplsNLRI, _, err := vplspkg.ParseVPLS(wireNLRI.Bytes())
	require.NoError(t, err)
	assert.Equal(t, uint16(1), vplsNLRI.VEID())
	assert.Equal(t, uint16(0), vplsNLRI.VEBlockOffset())
	assert.Equal(t, uint16(10), vplsNLRI.VEBlockSize())
	assert.Equal(t, uint32(1000), vplsNLRI.LabelBase())
}

// TestParseUpdateText_VPLSWithdraw verifies VPLS withdrawal parsing.
//
// VALIDATES: "mp l2vpn/vpls del rd ..." produces correct withdrawal.
// PREVENTS: VPLS withdrawals being rejected.
func TestParseUpdateText_VPLSWithdraw(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "l2vpn/vpls", "del",
		"rd", "1:1",
		"ve-id", "1",
		"ve-block-offset", "0",
		"ve-block-size", "10",
		"label-base", "1000",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Withdraw, 1)
	assert.Equal(t, family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIVPLS}, result.Groups[0].Family)
}

// TestParseUpdateText_VPLSMissingRD verifies VPLS requires RD.
//
// VALIDATES: VPLS without rd returns error.
// PREVENTS: Silent failures on missing required fields.
func TestParseUpdateText_VPLSMissingRD(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"mp", "l2vpn/vpls", "add",
		"ve-id", "1",
		"ve-block-offset", "0",
		"ve-block-size", "10",
		"label-base", "1000",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rd")
}

// TestParseUpdateText_EVPNType2Basic verifies EVPN Type 2 (MAC/IP) parsing.
//
// VALIDATES: "mp l2vpn/evpn add mac-ip rd ... mac ... label ..." produces correct EVPN NLRI.
// PREVENTS: EVPN family being rejected.
// RFC 7432 Section 7.2: MAC/IP Advertisement Route.
func TestParseUpdateText_EVPNType2Basic(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "l2vpn/evpn", "add", "mac-ip",
		"rd", "1:1",
		"mac", "00:11:22:33:44:55",
		"label", "100",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
	assert.Equal(t, family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}, result.Groups[0].Family)

	evpnData := testDecodeEVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "00:11:22:33:44:55", evpnData["mac"])
}

// TestParseUpdateText_EVPNType2WithIP verifies EVPN Type 2 with IP parsing.
//
// VALIDATES: "mp l2vpn/evpn add mac-ip rd ... mac ... ip ... label ..." works.
// PREVENTS: EVPN MAC/IP with IP being rejected.
// RFC 7432 Section 7.2: IP Address Length can be 0, 32, or 128.
func TestParseUpdateText_EVPNType2WithIP(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "l2vpn/evpn", "add", "mac-ip",
		"rd", "1:1",
		"mac", "00:11:22:33:44:55",
		"ip", "192.168.1.1",
		"label", "100",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)

	evpnData := testDecodeEVPN(t, result.Groups[0].Announce[0])
	assert.NotEmpty(t, evpnData["ip"], "expected non-empty IP")
}

// TestParseUpdateText_EVPNType5Basic verifies EVPN Type 5 (IP Prefix) parsing.
//
// VALIDATES: "mp l2vpn/evpn add ip-prefix rd ... prefix ... label ..." works.
// PREVENTS: EVPN IP Prefix routes being rejected.
// RFC 9136 Section 3: IP Prefix Route.
func TestParseUpdateText_EVPNType5Basic(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "l2vpn/evpn", "add", "ip-prefix",
		"rd", "1:1",
		"prefix", "10.0.0.0/24",
		"label", "100",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
	assert.Equal(t, family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}, result.Groups[0].Family)

	evpnData := testDecodeEVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "10.0.0.0/24", evpnData["prefix"])
}

// TestParseUpdateText_EVPNMissingType verifies EVPN requires route type.
//
// VALIDATES: EVPN without route type returns error.
// PREVENTS: Silent failures on missing required fields.
func TestParseUpdateText_EVPNMissingType(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"mp", "l2vpn/evpn", "add",
		"rd", "1:1",
	})
	require.Error(t, err)
}

// TestParseUpdateText_EVPNType3Multicast verifies EVPN Type 3 parsing.
//
// VALIDATES: RFC 7432 Section 7.3 - Inclusive Multicast Ethernet Tag route.
// PREVENTS: Type 3 routes silently failing.
func TestParseUpdateText_EVPNType3Multicast(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"extended-community", "target:65000:1",
		"mp", "l2vpn/evpn", "add", "multicast",
		"rd", "1:1",
		"ip", "192.168.1.1",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
	assert.Equal(t, family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}, result.Groups[0].Family)

	evpnData := testDecodeEVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "192.168.1.1", evpnData["originator"])
}

// TestParseUpdateText_EVPNType5WithGateway verifies EVPN Type 5 with GW IP Overlay Index.
//
// VALIDATES: RFC 9136 Section 3.1 - GW IP Address for recursive resolution.
// PREVENTS: Gateway field not being parsed.
func TestParseUpdateText_EVPNType5WithGateway(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "l2vpn/evpn", "add", "ip-prefix",
		"rd", "1:1",
		"prefix", "10.0.0.0/24",
		"gateway", "192.168.1.254",
		"overlay-index", "gateway-ip",
		"label", "100",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)

	evpnData := testDecodeEVPN(t, result.Groups[0].Announce[0])
	assert.Equal(t, "10.0.0.0/24", evpnData["prefix"])
	assert.Equal(t, "192.168.1.254", evpnData["gateway"])
}

// TestParseUpdateText_EVPNType5ESIGatewayMutualExclusion verifies RFC 9136 constraint.
//
// VALIDATES: RFC 9136 Section 3.2 - ESI and GW IP MUST NOT both be non-zero:
// the EVPN encoder refuses a gateway beside the ESI the route names as its
// Overlay Index.
// PREVENTS: Invalid routes being created that violate the RFC.
func TestParseUpdateText_EVPNType5ESIGatewayMutualExclusion(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"mp", "l2vpn/evpn", "add", "ip-prefix",
		"rd", "1:1",
		"prefix", "10.0.0.0/24",
		"esi", "00:01:02:03:04:05:06:07:08:09",
		"gateway", "192.168.1.254",
		"overlay-index", "esi",
		"label", "100",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "overlay-index esi needs an all-zero GW IP, but gateway is 192.168.1.254")
}

// TestParseUpdateText_EVPNType5GatewayFamilyMismatch verifies RFC 9136 family constraint.
//
// VALIDATES: RFC 9136 Section 3.1 - prefix and gateway MUST be same IP family.
// PREVENTS: Invalid routes with mismatched address families.
func TestParseUpdateText_EVPNType5GatewayFamilyMismatch(t *testing.T) {
	// IPv4 prefix with IPv6 gateway - invalid
	_, err := ParseUpdateText([]string{
		"mp", "l2vpn/evpn", "add", "ip-prefix",
		"rd", "1:1",
		"prefix", "10.0.0.0/24",
		"gateway", "2001:db8::1",
		"label", "100",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "same IP family")

	// IPv6 prefix with IPv4 gateway - invalid
	_, err = ParseUpdateText([]string{
		"mp", "l2vpn/evpn", "add", "ip-prefix",
		"rd", "1:1",
		"prefix", "2001:db8::/32",
		"gateway", "192.168.1.1",
		"label", "100",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "same IP family")
}

// =============================================================================
// YANG Validation Tests
// =============================================================================

// testValidator is a mock ValueValidator that records calls and optionally returns errors.
type testValidator struct {
	calls []testValidatorCall
	errs  map[string]error // path → error to return
}

type testValidatorCall struct {
	Path  string
	Value any
}

func newTestValidator() *testValidator {
	return &testValidator{errs: make(map[string]error)}
}

func (v *testValidator) Validate(path string, value any) error {
	v.calls = append(v.calls, testValidatorCall{Path: path, Value: value})
	if err, ok := v.errs[path]; ok {
		return err
	}
	return nil
}

func (v *testValidator) callsFor(path string) []testValidatorCall {
	var result []testValidatorCall
	for _, c := range v.calls {
		if c.Path == path {
			result = append(result, c)
		}
	}
	return result
}

// TestUpdateText_OriginValidation_YANG verifies origin values are validated against YANG.
//
// VALIDATES: YANG validator is called with correct path and value for origin.
// PREVENTS: Origin values bypassing YANG schema validation.
func TestUpdateText_OriginValidation_YANG(t *testing.T) {
	v := newTestValidator()
	plugin.SetYANGValidator(v)
	defer plugin.SetYANGValidator(nil)

	// Parse valid origin
	_, err := ParseUpdateText([]string{
		"origin", "igp",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)

	// Verify YANG validator was called with correct path and value
	originCalls := v.callsFor(yangPathOrigin)
	require.Len(t, originCalls, 1, "YANG validator should be called once for origin")
	assert.Equal(t, "igp", originCalls[0].Value)

	// Test that YANG rejection is propagated
	v2 := newTestValidator()
	v2.errs[yangPathOrigin] = errors.New("enum error: value \"bad\" is not valid")
	plugin.SetYANGValidator(v2)

	_, err = ParseUpdateText([]string{
		"origin", "bad",
		"nlri", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "origin")
}

// TestUpdateText_MEDRange_YANG verifies MED values are validated against YANG uint32.
//
// VALIDATES: YANG validator is called with correct path and value for MED.
// PREVENTS: MED values bypassing YANG schema validation.
func TestUpdateText_MEDRange_YANG(t *testing.T) {
	v := newTestValidator()
	plugin.SetYANGValidator(v)
	defer plugin.SetYANGValidator(nil)

	// Parse valid MED
	_, err := ParseUpdateText([]string{
		"med", "50",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)

	// Verify YANG validator was called with correct path and parsed uint32 value
	medCalls := v.callsFor(yangPathMED)
	require.Len(t, medCalls, 1, "YANG validator should be called once for MED")
	assert.Equal(t, uint32(50), medCalls[0].Value)

	// Test YANG rejection propagation
	v2 := newTestValidator()
	v2.errs[yangPathMED] = errors.New("range error: value outside range")
	plugin.SetYANGValidator(v2)

	_, err = ParseUpdateText([]string{
		"med", "100",
		"nlri", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "med")
}

// TestUpdateText_LocalPrefRange_YANG verifies local-preference values are validated against YANG uint32.
//
// VALIDATES: YANG validator is called with correct path and value for local-preference.
// PREVENTS: Local-preference values bypassing YANG schema validation.
func TestUpdateText_LocalPrefRange_YANG(t *testing.T) {
	v := newTestValidator()
	plugin.SetYANGValidator(v)
	defer plugin.SetYANGValidator(nil)

	// Parse valid local-preference
	_, err := ParseUpdateText([]string{
		"local-preference", "100",
		"nlri", "add", "10.0.0.0/24",
	})
	require.NoError(t, err)

	// Verify YANG validator was called with correct path and parsed uint32 value
	lpCalls := v.callsFor(yangPathLocalPref)
	require.Len(t, lpCalls, 1, "YANG validator should be called once for local-preference")
	assert.Equal(t, uint32(100), lpCalls[0].Value)

	// Test YANG rejection propagation
	v2 := newTestValidator()
	v2.errs[yangPathLocalPref] = errors.New("range error: value outside range")
	plugin.SetYANGValidator(v2)

	_, err = ParseUpdateText([]string{
		"local-preference", "200",
		"nlri", "add", "10.0.0.0/24",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "local-preference")
}

// TestParseUpdateText_SRPolicyBasic verifies SR-Policy NLRI announce.
//
// VALIDATES: SR-Policy NLRI parsed from update text with distinguisher/color/endpoint.
// PREVENTS: SR-Policy family not recognized, NLRI fields not extracted.
func TestParseUpdateText_SRPolicyBasic(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "192.0.2.1",
		"mp", "ipv4/sr-policy", "add",
		"distinguisher", "0", "color", "100", "endpoint", "10.0.0.1",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.Equal(t, family.SAFISRPolicy, result.Groups[0].Family.SAFI)
	require.Len(t, result.Groups[0].Announce, 1)

	// Verify wire round-trip: decode the WireNLRI bytes back through srpolicy.Parse
	wireBytes := result.Groups[0].Announce[0].Bytes()
	// Wire format: [length-bits:1][distinguisher:4][color:4][endpoint:4]
	require.Equal(t, 13, len(wireBytes), "IPv4 SR-Policy wire NLRI = 1 + 12 bytes")
	assert.Equal(t, byte(96), wireBytes[0], "length = 96 bits for IPv4")
	sp, parseErr := srpolicy.Parse(family.AFIIPv4, wireBytes[1:])
	require.NoError(t, parseErr)
	assert.Equal(t, uint32(0), sp.Distinguisher())
	assert.Equal(t, uint32(100), sp.Color())
	assert.Equal(t, "10.0.0.1", sp.Endpoint().String())
}

// TestParseUpdateText_SRPolicyWithdraw verifies SR-Policy NLRI withdraw.
//
// VALIDATES: SR-Policy withdraw parsed correctly.
// PREVENTS: Withdraw path broken for SR-Policy.
func TestParseUpdateText_SRPolicyWithdraw(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/sr-policy", "del",
		"distinguisher", "0", "color", "100", "endpoint", "10.0.0.1",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.Equal(t, family.SAFISRPolicy, result.Groups[0].Family.SAFI)
	require.Len(t, result.Groups[0].Withdraw, 1)
}

// TestParseUpdateText_SRPolicyIPv6 verifies IPv6 SR-Policy NLRI.
//
// VALIDATES: IPv6 endpoint parsed correctly in SR-Policy.
// PREVENTS: IPv6 SR-Policy treated as IPv4.
func TestParseUpdateText_SRPolicyIPv6(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"nhop", "2001:db8::2",
		"mp", "ipv6/sr-policy", "add",
		"distinguisher", "1", "color", "200", "endpoint", "2001:db8::1",
	})
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	assert.Equal(t, family.AFIIPv6, result.Groups[0].Family.AFI)
	assert.Equal(t, family.SAFISRPolicy, result.Groups[0].Family.SAFI)
	require.Len(t, result.Groups[0].Announce, 1)
}

// TestParseUpdateText_SRPolicyMissingField verifies error on incomplete SR-Policy.
//
// VALIDATES: Missing endpoint rejected with clear error.
// PREVENTS: Partial SR-Policy NLRI silently accepted.
func TestParseUpdateText_SRPolicyMissingField(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nhop", "1.2.3.4",
		"mp", "ipv4/sr-policy", "add",
		"distinguisher", "0", "color", "100",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "endpoint")
}

// TestParseUpdateText_SRPolicyEOR verifies SR-Policy EOR marker.
//
// VALIDATES: EOR for SR-Policy family accepted.
// PREVENTS: SR-Policy EOR rejected.
func TestParseUpdateText_SRPolicyEOR(t *testing.T) {
	result, err := ParseUpdateText([]string{
		"mp", "ipv4/sr-policy", "eor",
	})
	require.NoError(t, err)
	require.Len(t, result.EORFamilies, 1)
	assert.Equal(t, family.SAFISRPolicy, result.EORFamilies[0].SAFI)
}

// TestParseUpdateText_SRPolicyUnknownKeyword verifies typos are rejected.
//
// VALIDATES: Unknown keywords produce clear error instead of silent skip.
// PREVENTS: Typo in "distinguisher" silently dropped, confusing "missing" error.
func TestParseUpdateText_SRPolicyUnknownKeyword(t *testing.T) {
	_, err := ParseUpdateText([]string{
		"nhop", "1.2.3.4",
		"mp", "ipv4/sr-policy", "add",
		"distingisher", "0", "color", "100", "endpoint", "10.0.0.1",
	})
	require.Error(t, err)
	// The config-route parser's refusal names the typo and the words it reads.
	assert.Contains(t, err.Error(), `"distingisher" is not one of them`)
	assert.Contains(t, err.Error(), "distinguisher, color, endpoint")
}

// TestStaleLevelFromMeta verifies the LLGR stale-level extraction (RFC 9494)
// that DispatchNLRIGroups uses to carry meta["stale"] onto NLRIBatch.Stale.
// It must accept the uint8 the RIB sets in-process and the float64 a forked
// plugin's JSON round-trip produces, and default to 0 otherwise.
func TestStaleLevelFromMeta(t *testing.T) {
	cases := []struct {
		name string
		meta map[string]any
		want uint8
	}{
		{"nil meta", nil, 0},
		{"no stale key", map[string]any{"other": 1}, 0},
		{"uint8 in-process", map[string]any{"stale": uint8(2)}, 2},
		{"int", map[string]any{"stale": 3}, 3},
		{"float64 json round-trip", map[string]any{"stale": float64(4)}, 4},
		{"out-of-range int", map[string]any{"stale": 300}, 0},
		{"negative int", map[string]any{"stale": -1}, 0},
		{"wrong type", map[string]any{"stale": "high"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := staleLevelFromMeta(tc.meta); got != tc.want {
				t.Errorf("staleLevelFromMeta(%v) = %d, want %d", tc.meta, got, tc.want)
			}
		})
	}
}

// srPolicyWire builds the SR-Policy NLRI bytes the plugin type produces, the
// reference every accepted `update text` input must reach.
func srPolicyWire(afi family.AFI, distinguisher, color uint32, endpoint string) []byte {
	return srpolicy.New(afi, distinguisher, color, netip.MustParseAddr(endpoint)).Bytes()
}

// TestSRPolicyTextMatchesPluginGrammar runs the A-3 input table of
// spec-plugin-ownership-imports through ParseUpdateText. Accepted rows must
// carry the bytes the plugin type builds; refused rows must name the problem.
//
// VALIDATES: AC-11a to AC-11f: `update text` speaks the grammar the SR-Policy
// plugin registers. A top-level path-information gives the SR-Policy NLRI its
// ADD-PATH Path Identifier (RFC 7911 Section 3), as a config route's does
// (sr-policy review round 2, I-3); written after the family or inside the run
// it is refused, as for every registry family.
// PREVENTS: a second SR-Policy grammar in `update`, a path-information dropped
// silently, and the API refusing a Path Identifier the config route sends.
func TestSRPolicyTextMatchesPluginGrammar(t *testing.T) {
	const tail = "distinguisher 1 color 2 endpoint 10.0.0.1"
	accepted := []struct {
		name string
		args string
		del  bool
		want []byte
	}{
		{"ipv4 add", "nhop 192.0.2.1 mp ipv4/sr-policy add distinguisher 0 color 100 endpoint 10.0.0.1", false, srPolicyWire(family.AFIIPv4, 0, 100, "10.0.0.1")},
		{"ipv6 add", "nhop 2001:db8::2 mp ipv6/sr-policy add distinguisher 0 color 100 endpoint 2001:db8::1", false, srPolicyWire(family.AFIIPv6, 0, 100, "2001:db8::1")},
		{"ipv4 del", "mp ipv4/sr-policy del " + tail, true, srPolicyWire(family.AFIIPv4, 1, 2, "10.0.0.1")},
		{"max fields", "nhop 192.0.2.1 mp ipv4/sr-policy add distinguisher 4294967295 color 4294967295 endpoint 10.0.0.1", false, srPolicyWire(family.AFIIPv4, 4294967295, 4294967295, "10.0.0.1")},
	}
	for _, tc := range accepted {
		t.Run("accept/"+tc.name, func(t *testing.T) {
			// Each accepted row writes no path-information, so no NLRI carries one.
			result, err := ParseUpdateText(strings.Fields(tc.args))
			require.NoError(t, err)
			require.Len(t, result.Groups, 1)
			got := result.Groups[0].Announce
			if tc.del {
				got = result.Groups[0].Withdraw
			}
			require.Len(t, got, 1)
			assert.Equal(t, tc.want, got[0].Bytes())
			wire, ok := got[0].(*nlri.WireNLRI)
			require.True(t, ok, "sr-policy NLRI is a WireNLRI, got %T", got[0])
			assert.False(t, wire.HasAddPath(), "no path-information, so no Path Identifier")
		})
	}

	// A top-level path-information applies to the SR-Policy section, add or del,
	// and to every other section of the command.
	withPathID := []struct {
		name string
		args string
		del  bool
	}{
		{"top level add", "nhop 192.0.2.1 path-information 5 mp ipv4/sr-policy add " + tail, false},
		{"top level del", "path-information 5 mp ipv4/sr-policy del " + tail, true},
		{"top level mixed", "nhop 192.0.2.1 path-information 5 nlri add 10.0.0.0/24 mp ipv4/sr-policy add " + tail, false},
	}
	for _, tc := range withPathID {
		t.Run("path-id/"+tc.name, func(t *testing.T) {
			result, err := ParseUpdateText(strings.Fields(tc.args))
			require.NoError(t, err)
			var sawSRPolicy bool
			for _, g := range result.Groups {
				got := g.Announce
				if tc.del {
					got = g.Withdraw
				}
				require.Len(t, got, 1)
				assert.Equal(t, uint32(5), got[0].PathID(), "%s Path Identifier", g.Family)
				if g.Family.SAFI == family.SAFISRPolicy {
					sawSRPolicy = true
					wire, ok := got[0].(*nlri.WireNLRI)
					require.True(t, ok, "sr-policy NLRI is a WireNLRI, got %T", got[0])
					assert.True(t, wire.HasAddPath(), "the Path Identifier is framed ahead of the NLRI")
					want := append([]byte{0, 0, 0, 5}, srPolicyWire(family.AFIIPv4, 1, 2, "10.0.0.1")...)
					assert.Equal(t, want, got[0].Bytes())
				}
			}
			assert.True(t, sawSRPolicy, "sr-policy group present")
		})
	}

	refused := []struct {
		name    string
		args    string
		is      error  // nil when the row is judged by message alone
		message string // a fragment the operator must read
	}{
		{"AC-11b later del", "nhop 192.0.2.1 mp ipv4/sr-policy add distinguisher 1 del color 2 endpoint 10.0.0.1", errLaterAddDel, "right after the family"},
		{"AC-11c field before add", "nhop 192.0.2.1 mp ipv4/sr-policy " + tail, route.ErrMissingAddDel, ""},
		{"AC-11d before add", "nhop 192.0.2.1 mp ipv4/sr-policy path-information 5 add " + tail, route.ErrMissingAddDel, "needs add or del"},
		{"AC-11d inside run", "nhop 192.0.2.1 mp ipv4/sr-policy add distinguisher 1 path-information 5 color 2 endpoint 10.0.0.1", nil, `"path-information" is not one of them`},
		{"AC-11e rd", "nhop 192.0.2.1 mp ipv4/sr-policy add distinguisher 1 rd 100:1 color 2 endpoint 10.0.0.1", nil, `"rd"`},
		{"AC-11e label", "nhop 192.0.2.1 mp ipv4/sr-policy add distinguisher 1 label 100 color 2 endpoint 10.0.0.1", nil, `"label"`},
		{"AC-11f endpoint family", "nhop 192.0.2.1 mp ipv4/sr-policy add distinguisher 1 color 2 endpoint 2001:db8::1", nil, "not IPv4"},
	}
	for _, tc := range refused {
		t.Run("refuse/"+tc.name, func(t *testing.T) {
			_, err := ParseUpdateText(strings.Fields(tc.args))
			require.Error(t, err)
			if tc.is != nil {
				require.ErrorIs(t, err, tc.is)
			}
			assert.Contains(t, err.Error(), tc.message)
		})
	}
	for _, token := range []string{"rd", "label"} {
		_, err := ParseUpdateText(strings.Fields("nhop 192.0.2.1 mp ipv4/sr-policy add distinguisher 1 " + token + " 1 color 2 endpoint 10.0.0.1"))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "distinguisher, color, endpoint", "AC-11e names the three fields")
	}

	// Q-A control row: a path-information inside ANOTHER family's section stays
	// with that section; the SR-Policy NLRI carries none.
	result, err := ParseUpdateText(strings.Fields(
		"nhop 192.0.2.1 nlri path-information 5 add 10.0.0.0/24 mp ipv4/sr-policy add " + tail))
	require.NoError(t, err)
	var sawUnicast, sawSRPolicy bool
	for _, g := range result.Groups {
		require.Len(t, g.Announce, 1)
		if g.Family.SAFI == family.SAFIUnicast {
			sawUnicast = true
			assert.Equal(t, uint32(5), g.Announce[0].PathID())
		}
		if g.Family.SAFI == family.SAFISRPolicy {
			sawSRPolicy = true
			assert.Equal(t, srPolicyWire(family.AFIIPv4, 1, 2, "10.0.0.1"), g.Announce[0].Bytes())
		}
	}
	assert.True(t, sawUnicast, "unicast group present")
	assert.True(t, sawSRPolicy, "sr-policy group present")
}

// TestRegistrySectionRefusesLaterAddDel proves the shared registry section
// parser refuses a later add/del for every registry family with one message,
// while a native family keeps its mode switch.
//
// VALIDATES: AC-11b and A-8: one grammar for every plugin family.
// PREVENTS: a later add/del reaching a plugin encoder as a value, or a native
// family being routed through the registry parser.
func TestRegistrySectionRefusesLaterAddDel(t *testing.T) {
	for _, tc := range []struct{ name, args string }{
		{"mup", "nhop 192.0.2.1 mp ipv4/mup add route-type mup-isd rd 100:100 del prefix 10.0.0.0/24"},
		{"mvpn", "nhop 192.0.2.1 mp ipv4/mvpn add source-ad source 10.99.12.4 del group 239.251.255.228 rd 65000:99999"},
		{"sr-policy", "nhop 192.0.2.1 mp ipv4/sr-policy add distinguisher 1 del color 2 endpoint 10.0.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseUpdateText(strings.Fields(tc.args))
			require.ErrorIs(t, err, errLaterAddDel)
			assert.Contains(t, err.Error(), "write one add or del right after the family")
		})
	}

	t.Run("native unicast switches mode", func(t *testing.T) {
		result, err := ParseUpdateText(strings.Fields("nhop 192.0.2.1 nlri add 10.0.0.0/24 del 10.0.1.0/24"))
		require.NoError(t, err)
		require.Len(t, result.Groups, 1)
		assert.Len(t, result.Groups[0].Announce, 1)
		assert.Len(t, result.Groups[0].Withdraw, 1)
	})
	t.Run("native vpn with rd and label switches mode", func(t *testing.T) {
		result, err := ParseUpdateText(strings.Fields("nhop 192.0.2.1 mp ipv4/mpls-vpn rd 100:1 label 100 add 10.0.0.0/24 del 10.0.1.0/24"))
		require.NoError(t, err)
		require.Len(t, result.Groups, 1)
		assert.Len(t, result.Groups[0].Announce, 1)
		assert.Len(t, result.Groups[0].Withdraw, 1)
	})
}

func (m *mockReactorBatch) WithdrawAdvertised(_ context.Context, _ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) (int, error) {
	return 0, nil
}

// TestUpdateTextReplayKindMeta verifies replayFromMeta and DispatchNLRIGroups
// through both `update text` and `update hex`: bool true becomes ReplayRefresh,
// string "drain" becomes ReplayDrain, false or absent becomes ReplayNone, and
// any other value (including unknown strings and non-boolean types) is refused.
//
// VALIDATES: AC-9, AC-27 (round 3 I-2, round 4 N-1/N-2): meta["replay"] carries
// the replay kind end-to-end across both update text and update hex without a
// second metadata key, refusing malformed values instead of downgrading them.
// PREVENTS: a drain replay being mistaken for an ordinary refresh or an invalid
// replay value silently bypassing Adj-RIB-Out suppression.
func TestUpdateTextReplayKindMeta(t *testing.T) {
	textArgs := []string{
		"origin", "igp",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	}
	hexArgs := []string{
		"attr", "set", "400101",
		"nhop", "set", "0a000001",
		"nlri", "ipv4/unicast", "add", "180a0000",
	}

	accepted := []struct {
		name string
		meta map[string]any
		want bgptypes.ReplayKind
	}{
		{name: "absent", meta: nil, want: bgptypes.ReplayNone},
		{name: "false", meta: map[string]any{"replay": false}, want: bgptypes.ReplayNone},
		{name: "refresh true", meta: map[string]any{"replay": true}, want: bgptypes.ReplayRefresh},
		{name: "drain string", meta: map[string]any{"replay": bgptypes.MetaReplayDrain}, want: bgptypes.ReplayDrain},
	}

	for _, rail := range []struct {
		name string
		run  func(ctx *pluginserver.CommandContext) (*plugin.Response, error)
	}{
		{name: "update-text", run: func(ctx *pluginserver.CommandContext) (*plugin.Response, error) {
			return handleUpdateText(ctx, textArgs)
		}},
		{name: "update-hex", run: func(ctx *pluginserver.CommandContext) (*plugin.Response, error) { return handleUpdateHex(ctx, hexArgs) }},
	} {
		t.Run(rail.name, func(t *testing.T) {
			for _, tc := range accepted {
				t.Run(tc.name, func(t *testing.T) {
					reactor := &mockReactorBatch{}
					ctx := &pluginserver.CommandContext{
						Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
						Peer:   "192.0.2.1",
						Meta:   tc.meta,
					}
					resp, err := rail.run(ctx)
					require.NoError(t, err)
					require.NotNil(t, resp)
					assert.Equal(t, plugin.StatusDone, resp.Status)
					require.Len(t, reactor.announceCalls, 1)
					assert.Equal(t, tc.want, reactor.announceCalls[0].Replay)
				})
			}

			refused := []struct {
				name string
				meta map[string]any
			}{
				{name: "unknown string", meta: map[string]any{"replay": "unknown"}},
				{name: "empty string", meta: map[string]any{"replay": ""}},
				{name: "integer", meta: map[string]any{"replay": 1}},
				{name: "float64", meta: map[string]any{"replay": float64(1)}},
			}
			for _, tc := range refused {
				t.Run("refuse/"+tc.name, func(t *testing.T) {
					reactor := &mockReactorBatch{}
					ctx := &pluginserver.CommandContext{
						Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
						Peer:   "192.0.2.1",
						Meta:   tc.meta,
					}
					resp, err := rail.run(ctx)
					if err == nil && resp != nil {
						assert.Equal(t, plugin.StatusError, resp.Status, "invalid replay value must be refused")
					} else {
						require.Error(t, err)
					}
					assert.Empty(t, reactor.announceCalls, "refused replay metadata must not dispatch announce batch")
				})
			}
		})
	}
}

// TestUpdateTextReconcileMeta verifies reconcileFromMeta and DispatchNLRIGroups
// across update text, update hex, and update cursor on both in-process and JSON
// transports: meta["reconcile"] == true alongside replay=true and a nonzero
// sent-owner-message sets NLRIBatch.Reconcile, absent or false leaves it false,
// and malformed or out-of-scope values are refused.
//
// VALIDATES: AC-4 (spec-bgp-export-policy-reload-readvertise) — meta["reconcile"]
// travels through DispatchNLRIGroups onto NLRIBatch.Reconcile on every update
// rail (including cursor and hex used by bgp-rib reconcile-export-local) and
// refuses non-boolean values, non-refresh replays, missing sent receipts, and
// withdrawals.
// PREVENTS: meta["reconcile"] being silently dropped at DispatchNLRIGroups so
// the reactor never sees it, or malformed reconcile metadata bypassing RFC 2918
// refresh semantics.
func TestUpdateTextReconcileMeta(t *testing.T) {
	textArgs := []string{
		"origin", "igp",
		"nhop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	}
	hexArgs := []string{
		"attr", "set", "40010100",
		"nhop", "set", "0a000001",
		"nlri", "ipv4/unicast", "add", "180a0000",
	}
	cursorArgs := []string{
		"origin", "igp",
		"next-hop", "10.0.0.1",
		"nlri", "add", "10.0.0.0/24",
	}
	withdrawArgs := []string{
		"nlri", "del", "10.0.0.0/24",
	}

	validReconcileMeta := func() map[string]any {
		return map[string]any{
			"replay":                      true,
			bgptypes.SentOwnerMessageMeta: "21",
			bgptypes.ReconcileMeta:        true,
		}
	}

	accepted := []struct {
		name      string
		meta      map[string]any
		want      bool
		wantOwner uint64
	}{
		{name: "absent", meta: nil, want: false},
		{name: "false", meta: map[string]any{bgptypes.ReconcileMeta: false}, want: false},
		{name: "refresh without reconcile", meta: map[string]any{"replay": true, bgptypes.SentOwnerMessageMeta: "21"}, want: false, wantOwner: 21},
		{name: "reconcile in-process", meta: validReconcileMeta(), want: true, wantOwner: 21},
		{name: "reconcile json round-trip", meta: jsonRoundTrip(t, validReconcileMeta()), want: true, wantOwner: 21},
	}

	rails := []struct {
		name string
		run  func(ctx *pluginserver.CommandContext) (*plugin.Response, error)
	}{
		{name: "update-text", run: func(ctx *pluginserver.CommandContext) (*plugin.Response, error) {
			return handleUpdateText(ctx, textArgs)
		}},
		{name: "update-hex", run: func(ctx *pluginserver.CommandContext) (*plugin.Response, error) {
			return handleUpdateHex(ctx, hexArgs)
		}},
		{name: "update-cursor", run: func(ctx *pluginserver.CommandContext) (*plugin.Response, error) {
			t.Cleanup(func() { clearProcessCursors("") })
			return handleUpdateCursor(ctx, cursorArgs)
		}},
	}

	for _, rail := range rails {
		t.Run(rail.name, func(t *testing.T) {
			for _, tc := range accepted {
				t.Run(tc.name, func(t *testing.T) {
					reactor := &mockReactorBatch{}
					ctx := &pluginserver.CommandContext{
						Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
						Peer:   "192.0.2.1",
						Meta:   tc.meta,
					}
					resp, err := rail.run(ctx)
					require.NoError(t, err)
					require.NotNil(t, resp)
					assert.Equal(t, plugin.StatusDone, resp.Status)
					require.Len(t, reactor.announceCalls, 1)
					assert.Equal(t, tc.want, reactor.announceCalls[0].Reconcile)
					if tc.want {
						assert.Equal(t, bgptypes.ReplayRefresh, reactor.announceCalls[0].Replay)
						assert.Equal(t, tc.wantOwner, reactor.announceCalls[0].SentOwnerMessage)
					}
				})
			}

			refused := []struct {
				name string
				meta map[string]any
			}{
				{name: "string value", meta: map[string]any{"replay": true, bgptypes.SentOwnerMessageMeta: "21", bgptypes.ReconcileMeta: "true"}},
				{name: "int value", meta: map[string]any{"replay": true, bgptypes.SentOwnerMessageMeta: "21", bgptypes.ReconcileMeta: 1}},
				{name: "missing replay", meta: map[string]any{bgptypes.SentOwnerMessageMeta: "21", bgptypes.ReconcileMeta: true}},
				{name: "drain replay", meta: map[string]any{"replay": bgptypes.MetaReplayDrain, bgptypes.SentOwnerMessageMeta: "21", bgptypes.ReconcileMeta: true}},
				{name: "missing sent-owner-message", meta: map[string]any{"replay": true, bgptypes.ReconcileMeta: true}},
			}
			for _, tc := range refused {
				t.Run("refuse/"+tc.name, func(t *testing.T) {
					reactor := &mockReactorBatch{}
					ctx := &pluginserver.CommandContext{
						Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
						Peer:   "192.0.2.1",
						Meta:   tc.meta,
					}
					resp, err := rail.run(ctx)
					if err == nil && resp != nil {
						assert.Equal(t, plugin.StatusError, resp.Status, "invalid reconcile metadata must be refused")
					} else {
						require.Error(t, err)
					}
					assert.Empty(t, reactor.announceCalls, "refused reconcile metadata must not dispatch announce batch")
				})
			}
		})
	}

	t.Run("refuse/withdrawal", func(t *testing.T) {
		reactor := &mockReactorBatch{}
		ctx := &pluginserver.CommandContext{
			Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
			Peer:   "192.0.2.1",
			Meta:   validReconcileMeta(),
		}
		resp, err := handleUpdateText(ctx, withdrawArgs)
		if err == nil && resp != nil {
			assert.Equal(t, plugin.StatusError, resp.Status, "reconcile metadata on a withdrawal must be refused")
		} else {
			require.Error(t, err)
		}
		assert.Empty(t, reactor.withdrawCalls, "refused reconcile metadata must not dispatch withdraw batch")
	})
}
