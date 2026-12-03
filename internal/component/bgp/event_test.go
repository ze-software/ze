package bgp

import (
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
)

// TestParseEvent_ZeBGPUpdateFormat verifies parsing of ze-bgp JSON update events.
// The ze-bgp format nests event data under {"type":"bgp","bgp":{...,"update":{...}}}.
//
// VALIDATES: ParseEvent extracts peer, message, family ops from ze-bgp nested format.
// PREVENTS: Breaking shared event parsing after extraction from bgp-rib.
func TestParseEvent_ZeBGPUpdateFormat(t *testing.T) {
	input := `{"type":"bgp","bgp":{
		"peer":{"address":"10.0.0.1","local":{"address":"10.0.0.2","as":65002},"remote":{"address":"10.0.0.1","as":65001}},
		"message":{"type":"update","id":42,"direction":"received"},
		"update":{
			"attributes":{"origin":"igp","as-path":[65001]},
			"nlri":{"ipv4/unicast":[{"next-hop":"10.0.0.1","action":"add","nlri":["10.0.0.0/24"]}]}
		}
	}}`

	event, err := ParseEvent([]byte(input))
	require.NoError(t, err)

	assert.Equal(t, rpc.EventKindUpdate, event.GetEventType())
	assert.Equal(t, uint64(42), event.GetMsgID())
	assert.Equal(t, "received", event.GetDirection())
	assert.Equal(t, "10.0.0.1", event.GetPeerAddress())
	peerAS, err := event.GetPeerASN()
	require.NoError(t, err)
	assert.Equal(t, rpc.RemoteASOf(65001), peerAS)
	assert.Equal(t, "igp", event.Origin)
	assert.Equal(t, []uint32{65001}, event.ASPath)

	require.Contains(t, event.FamilyOps, family.IPv4Unicast)
	ops := event.FamilyOps[family.IPv4Unicast]
	require.Len(t, ops, 1)
	assert.Equal(t, routeaction.Add, ops[0].Action)
	assert.Equal(t, "10.0.0.1", ops[0].NextHop)
	require.Len(t, ops[0].NLRIs, 1)
	assert.Equal(t, "10.0.0.0/24", ops[0].NLRIs[0])
}

// TestParseEvent_StateFormat verifies parsing of peer state events.
//
// VALIDATES: ParseEvent extracts peer state from flat format.
// PREVENTS: State events silently ignored after extraction.
func TestParseEvent_StateFormat(t *testing.T) {
	input := `{"type":"state","peer":{"address":"10.0.0.1","remote":{"address":"10.0.0.1","as":65001}},"state":"up"}`

	event, err := ParseEvent([]byte(input))
	require.NoError(t, err)

	assert.Equal(t, rpc.EventKindState, event.GetEventType())
	assert.Equal(t, "10.0.0.1", event.GetPeerAddress())
	assert.Equal(t, "up", event.GetPeerState())
}

// TestParseEvent_FormatFullRawFields verifies raw hex fields from format=full events.
// Tests both possible positions: raw inside update (legacy) and raw at bgp level
// (actual format produced by formatFullFromResult).
//
// VALIDATES: ParseEvent extracts raw.attributes, raw.nlri, raw.withdrawn.
// PREVENTS: Raw hex bytes lost after extraction — adj-rib-in depends on these.
func TestParseEvent_FormatFullRawFields(t *testing.T) {
	// Raw inside update object (legacy test — kept for backwards compatibility).
	t.Run("raw inside update", func(t *testing.T) {
		input := `{"type":"bgp","bgp":{
			"peer":{"address":"10.0.0.1","local":{"address":"10.0.0.2","as":65002},"remote":{"address":"10.0.0.1","as":65001}},
			"message":{"type":"update","id":1,"direction":"received"},
			"update":{
				"nlri":{"ipv4/unicast":[{"next-hop":"10.0.0.1","action":"add","nlri":["10.0.0.0/24"]}]},
				"raw":{"attributes":"40010100","nlri":{"ipv4/unicast":"180a0000"},"withdrawn":{"ipv4/unicast":"180a0100"}}
			}
		}}`

		event, err := ParseEvent([]byte(input))
		require.NoError(t, err)

		assert.Equal(t, "40010100", event.RawAttributes)
		require.Contains(t, event.RawNLRI, family.IPv4Unicast)
		assert.Equal(t, "180a0000", event.RawNLRI[family.IPv4Unicast])
		require.Contains(t, event.RawWithdrawn, family.IPv4Unicast)
		assert.Equal(t, "180a0100", event.RawWithdrawn[family.IPv4Unicast])

		assert.Equal(t, []byte{0x40, 0x01, 0x01, 0x00}, rawAttributes(t, event))
		assert.Equal(t, []byte{0x18, 0x0a, 0x00, 0x00}, rawNLRI(t, event, family.IPv4Unicast))
		assert.Nil(t, rawNLRI(t, event, family.IPv6Unicast), "missing family returns nil")
	})

	// Raw at bgp level (sibling of update) — actual format from formatFullFromResult.
	// formatFullFromResult injects raw at the bgp level, not inside update.
	// ParseEvent must extract it BEFORE narrowing payloadData to the update object.
	t.Run("raw at bgp level", func(t *testing.T) {
		input := `{"type":"bgp","bgp":{
			"peer":{"address":"10.0.0.1","local":{"address":"10.0.0.2","as":65002},"remote":{"address":"10.0.0.1","as":65001}},
			"message":{"type":"update","id":1,"direction":"received"},
			"update":{
				"nlri":{"ipv4/unicast":[{"next-hop":"10.0.0.1","action":"add","nlri":["10.0.0.0/24"]}]}
			},
			"raw":{"attributes":"40010100","nlri":{"ipv4/unicast":"180a0000"},"withdrawn":{"ipv4/unicast":"180a0100"}}
		}}`

		event, err := ParseEvent([]byte(input))
		require.NoError(t, err)

		assert.Equal(t, "40010100", event.RawAttributes)
		require.Contains(t, event.RawNLRI, family.IPv4Unicast)
		assert.Equal(t, "180a0000", event.RawNLRI[family.IPv4Unicast])
		require.Contains(t, event.RawWithdrawn, family.IPv4Unicast)
		assert.Equal(t, "180a0100", event.RawWithdrawn[family.IPv4Unicast])

		assert.Equal(t, []byte{0x40, 0x01, 0x01, 0x00}, rawAttributes(t, event))
		assert.Equal(t, []byte{0x18, 0x0a, 0x00, 0x00}, rawNLRI(t, event, family.IPv4Unicast))
		assert.Nil(t, rawNLRI(t, event, family.IPv6Unicast), "missing family returns nil")
	})
}

// TestEvent_ByteFieldsSkipHexRoundTrip verifies that events with byte fields
// set directly (structured producer path) return the same data from accessors
// without requiring hex string fields.
//
// VALIDATES: GetRaw*Bytes accessors prefer byte fields over hex decode.
// VALIDATES: GetRaw*Hex accessors lazily encode bytes to hex.
// VALIDATES: RawNLRIFamilies/RawWithdrawnFamilies enumerate byte-only maps.
// PREVENTS: Structured events silently losing data when hex strings are empty.
func TestEvent_ByteFieldsSkipHexRoundTrip(t *testing.T) {
	attrBytes := []byte{0x40, 0x01, 0x01, 0x00}
	nlriBytes := []byte{0x18, 0x0a, 0x00, 0x00}
	wdBytes := []byte{0x18, 0x0a, 0x01, 0x00}

	event := &Event{
		RawAttributeBytes: attrBytes,
		RawNLRIBytes:      map[family.Family][]byte{family.IPv4Unicast: nlriBytes},
		RawWithdrawnBytes: map[family.Family][]byte{family.IPv4Unicast: wdBytes},
	}

	assert.Equal(t, attrBytes, rawAttributes(t, event))
	assert.Equal(t, nlriBytes, rawNLRI(t, event, family.IPv4Unicast))
	assert.Equal(t, wdBytes, rawWithdrawn(t, event, family.IPv4Unicast))
	assert.Nil(t, rawNLRI(t, event, family.IPv6Unicast))

	assert.Equal(t, "40010100", event.GetRawAttributesHex())
	assert.Equal(t, "180a0000", event.GetRawNLRIHex(family.IPv4Unicast))
	assert.Equal(t, "", event.GetRawNLRIHex(family.IPv6Unicast))

	nlriFams := event.RawNLRIFamilies()
	require.Len(t, nlriFams, 1)
	assert.Equal(t, family.IPv4Unicast, nlriFams[0])

	wdFams := event.RawWithdrawnFamilies()
	require.Len(t, wdFams, 1)
	assert.Equal(t, family.IPv4Unicast, wdFams[0])
}

// TestEvent_StringFieldsFallback verifies that events with only hex string fields
// (JSON-sourced, no byte cache) still work through the accessors.
//
// VALIDATES: GetRaw*Bytes falls back to hex decode when byte fields are nil.
// PREVENTS: Regression in JSON-sourced event handling.
func TestEvent_StringFieldsFallback(t *testing.T) {
	event := &Event{
		RawAttributes: "40010100",
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: "180a0000"},
		RawWithdrawn:  map[family.Family]string{family.IPv4Unicast: "180a0100"},
	}

	assert.Equal(t, []byte{0x40, 0x01, 0x01, 0x00}, rawAttributes(t, event))
	assert.Equal(t, []byte{0x18, 0x0a, 0x00, 0x00}, rawNLRI(t, event, family.IPv4Unicast))
	assert.Equal(t, []byte{0x18, 0x0a, 0x01, 0x00}, rawWithdrawn(t, event, family.IPv4Unicast))

	assert.Equal(t, "40010100", event.GetRawAttributesHex())
	assert.Equal(t, "180a0000", event.GetRawNLRIHex(family.IPv4Unicast))

	fams := event.RawNLRIFamilies()
	require.Len(t, fams, 1)
	assert.Equal(t, family.IPv4Unicast, fams[0])
}

// TestParseEvent_FormatFullCachesByteFields verifies that parseRawFields
// populates the byte cache alongside the hex strings.
//
// VALIDATES: JSON-parsed events have RawAttributeBytes, RawNLRIBytes set.
// PREVENTS: JSON events paying double hex decode on accessor calls.
func TestParseEvent_FormatFullCachesByteFields(t *testing.T) {
	input := `{"type":"bgp","bgp":{
		"peer":{"address":"10.0.0.1","remote":{"address":"10.0.0.1","as":65001}},
		"message":{"type":"update","id":1,"direction":"received"},
		"update":{},
		"raw":{"attributes":"40010100","nlri":{"ipv4/unicast":"180a0000"},"withdrawn":{"ipv4/unicast":"180a0100"}}
	}}`

	event, err := ParseEvent([]byte(input))
	require.NoError(t, err)

	require.NotNil(t, event.RawAttributeBytes)
	assert.Equal(t, []byte{0x40, 0x01, 0x01, 0x00}, event.RawAttributeBytes)

	require.NotNil(t, event.RawNLRIBytes)
	assert.Equal(t, []byte{0x18, 0x0a, 0x00, 0x00}, event.RawNLRIBytes[family.IPv4Unicast])

	require.NotNil(t, event.RawWithdrawnBytes)
	assert.Equal(t, []byte{0x18, 0x0a, 0x01, 0x00}, event.RawWithdrawnBytes[family.IPv4Unicast])
}

// TestEvent_InvalidHexReturnsNil verifies that invalid hex in string fields
// returns nil bytes from accessors without panicking, together with an error,
// so a caller never reads the undecodable field as one that carries nothing.
//
// VALIDATES: GetRawAttributesBytes, GetRawNLRIBytes and GetRawWithdrawnBytes
// refuse hex that does not decode.
// PREVENTS: an undecodable raw field read as an empty attribute block or an
// empty NLRI list.
func TestEvent_InvalidHexReturnsNil(t *testing.T) {
	event := &Event{
		RawAttributes: "zzzz",
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: "not-hex"},
		RawWithdrawn:  map[family.Family]string{family.IPv4Unicast: "not-hex"},
	}
	attrs, err := event.GetRawAttributesBytes()
	require.Error(t, err, "undecodable attribute hex is refused")
	assert.Nil(t, attrs)
	nlri, err := event.GetRawNLRIBytes(family.IPv4Unicast)
	require.Error(t, err, "undecodable NLRI hex is refused")
	assert.Nil(t, nlri)
	withdrawn, err := event.GetRawWithdrawnBytes(family.IPv4Unicast)
	require.Error(t, err, "undecodable withdrawn hex is refused")
	assert.Nil(t, withdrawn)
}

// rawAttributes answers the event's raw attribute bytes, failing the test when
// they do not decode.
func rawAttributes(t *testing.T, event *Event) []byte {
	t.Helper()
	attrs, err := event.GetRawAttributesBytes()
	require.NoError(t, err)
	return attrs
}

// rawNLRI answers the event's raw NLRI bytes of fam, failing the test when
// they do not decode.
func rawNLRI(t *testing.T, event *Event, fam family.Family) []byte {
	t.Helper()
	nlri, err := event.GetRawNLRIBytes(fam)
	require.NoError(t, err)
	return nlri
}

// rawWithdrawn answers the event's raw withdrawn bytes of fam, failing the
// test when they do not decode.
func rawWithdrawn(t *testing.T, event *Event, fam family.Family) []byte {
	t.Helper()
	withdrawn, err := event.GetRawWithdrawnBytes(fam)
	require.NoError(t, err)
	return withdrawn
}

// TestParseEvent_AddPathField verifies ADD-PATH per-family flags from format=full events.
//
// VALIDATES: ParseEvent extracts raw.add-path map into Event.AddPath.
// PREVENTS: RIB plugin unable to determine ADD-PATH state from event JSON.
func TestParseEvent_AddPathField(t *testing.T) {
	t.Run("add_path_present", func(t *testing.T) {
		input := `{"type":"bgp","bgp":{
			"peer":{"address":"10.0.0.1","local":{"address":"10.0.0.2","as":65002},"remote":{"address":"10.0.0.1","as":65001}},
			"message":{"type":"update","id":1,"direction":"received"},
			"update":{
				"nlri":{"ipv4/unicast":[{"next-hop":"10.0.0.1","action":"add","nlri":["10.0.0.0/24"]}]}
			},
			"raw":{"attributes":"40010100","nlri":{"ipv4/unicast":"180a0000"},"add-path":{"ipv4/unicast":true}}
		}}`

		event, err := ParseEvent([]byte(input))
		require.NoError(t, err)

		require.NotNil(t, event.AddPath, "AddPath map should be populated")
		assert.True(t, event.AddPath[family.IPv4Unicast], "IPv4 unicast should be true")
		_, hasIPv6 := event.AddPath[family.IPv6Unicast]
		assert.False(t, hasIPv6, "IPv6 unicast should be absent")
	})

	t.Run("add_path_absent", func(t *testing.T) {
		input := `{"type":"bgp","bgp":{
			"peer":{"address":"10.0.0.1","local":{"address":"10.0.0.2","as":65002},"remote":{"address":"10.0.0.1","as":65001}},
			"message":{"type":"update","id":1,"direction":"received"},
			"update":{
				"nlri":{"ipv4/unicast":[{"next-hop":"10.0.0.1","action":"add","nlri":["10.0.0.0/24"]}]}
			},
			"raw":{"attributes":"40010100","nlri":{"ipv4/unicast":"180a0000"}}
		}}`

		event, err := ParseEvent([]byte(input))
		require.NoError(t, err)

		assert.Empty(t, event.AddPath, "AddPath map should be nil/empty when no add-path in JSON")
	})
}

// TestParseEvent_PeerFormats verifies both flat and nested peer formats.
//
// VALIDATES: GetPeerAddress/GetPeerASN work for both sent (flat) and received (nested) events.
// PREVENTS: Peer info extraction failing for one format after extraction.
func TestParseEvent_PeerFormats(t *testing.T) {
	tests := []struct {
		name  string
		input string
		addr  string
		asn   uint32
	}{
		{
			name:  "flat format (sent/state events)",
			input: `{"type":"state","peer":{"address":"192.168.1.1","remote":{"address":"192.168.1.1","as":64512}},"state":"down"}`,
			addr:  "192.168.1.1",
			asn:   64512,
		},
		{
			name: "nested format (received events)",
			input: `{"type":"bgp","bgp":{
				"peer":{"address":"192.168.1.1","local":{"address":"10.0.0.2","as":65002},"remote":{"address":"192.168.1.1","as":64512}},
				"message":{"type":"update","id":1,"direction":"received"},
				"update":{"nlri":{"ipv4/unicast":[{"next-hop":"10.0.0.1","action":"add","nlri":["10.0.0.0/24"]}]}}
			}}`,
			addr: "192.168.1.1",
			asn:  64512,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event, err := ParseEvent([]byte(tt.input))
			require.NoError(t, err)
			assert.Equal(t, tt.addr, event.GetPeerAddress())
			peerAS, err := event.GetPeerASN()
			require.NoError(t, err)
			assert.Equal(t, rpc.RemoteASOf(tt.asn), peerAS)
		})
	}
}

// TestParseEvent_MultipleFamilies verifies multi-family UPDATE parsing.
//
// VALIDATES: Multiple address families extracted from single event.
// PREVENTS: Only first family parsed, others silently dropped.
func TestParseEvent_MultipleFamilies(t *testing.T) {
	input := `{"type":"bgp","bgp":{
		"peer":{"address":"10.0.0.1","remote":{"address":"10.0.0.1","as":65001}},
		"message":{"type":"update","id":1,"direction":"received"},
		"update":{
			"nlri":{
				"ipv4/unicast":[{"next-hop":"10.0.0.1","action":"add","nlri":["10.0.0.0/24"]}],
				"ipv6/unicast":[{"next-hop":"::1","action":"add","nlri":["2001:db8::/32"]}]
			}
		}
	}}`

	event, err := ParseEvent([]byte(input))
	require.NoError(t, err)

	require.Len(t, event.FamilyOps, 2)
	assert.Contains(t, event.FamilyOps, family.IPv4Unicast)
	assert.Contains(t, event.FamilyOps, family.IPv6Unicast)
}

// TestParseEvent_InvalidJSON verifies error on malformed input.
//
// VALIDATES: ParseEvent returns error for invalid JSON.
// PREVENTS: Panic on malformed input.
func TestParseEvent_InvalidJSON(t *testing.T) {
	_, err := ParseEvent([]byte(`{not json`))
	require.Error(t, err)
}

// TestParseNLRIValue verifies NLRI value extraction from both formats.
//
// VALIDATES: ParseNLRIValue handles string and structured NLRI formats.
// PREVENTS: Path-ID silently lost from structured format.
func TestParseNLRIValue(t *testing.T) {
	tests := []struct {
		name       string
		input      any
		wantPrefix string
		wantPathID uint32
	}{
		{"string format", "10.0.0.0/24", "10.0.0.0/24", 0},
		{"structured with path-id", map[string]any{"prefix": "10.0.0.0/24", "path-id": float64(42)}, "10.0.0.0/24", 42},
		{"structured without path-id", map[string]any{"prefix": "10.0.0.0/24"}, "10.0.0.0/24", 0},
		{"nil input", nil, "", 0},
		{"integer input", 42, "", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prefix, pathID := ParseNLRIValue(tt.input)
			assert.Equal(t, tt.wantPrefix, prefix)
			assert.Equal(t, tt.wantPathID, pathID)
		})
	}
}

// TestRouteKey verifies unique key generation for routes.
//
// VALIDATES: RouteKey produces unique keys; path-id creates distinct entries.
// PREVENTS: Route collisions between same prefix with different path-ids.
func TestRouteKey(t *testing.T) {
	tests := []struct {
		name   string
		family string
		prefix string
		pathID uint32
		has    bool
		want   string
	}{
		{"no path-id", "ipv4/unicast", "10.0.0.0/24", 0, false, "ipv4/unicast:10.0.0.0/24"},
		{"with path-id", "ipv4/unicast", "10.0.0.0/24", 42, true, "ipv4/unicast:10.0.0.0/24:42"},
		{"path-id zero", "ipv4/unicast", "10.0.0.0/24", 0, true, "ipv4/unicast:10.0.0.0/24:0"},
		{"ipv6", "ipv6/unicast", "2001:db8::/32", 0, false, "ipv6/unicast:2001:db8::/32"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RouteKey(tt.family, tt.prefix, tt.pathID, tt.has)
			assert.Equal(t, tt.want, got)
		})
	}
}

// BenchmarkGetRawAttributesBytes_ByteField measures the direct byte path
// (structured producer, no hex decode).
func BenchmarkGetRawAttributesBytes_ByteField(b *testing.B) {
	event := &Event{
		RawAttributeBytes: []byte{0x40, 0x01, 0x01, 0x00, 0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9},
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = event.GetRawAttributesBytes()
	}
}

// BenchmarkGetRawAttributesBytes_HexDecode measures the hex decode fallback
// (JSON-sourced events without byte cache).
func BenchmarkGetRawAttributesBytes_HexDecode(b *testing.B) {
	event := &Event{
		RawAttributes: "400101004002060201000000fde9",
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = event.GetRawAttributesBytes()
	}
}

// BenchmarkGetRawNLRIBytes_ByteField measures direct byte access per family.
func BenchmarkGetRawNLRIBytes_ByteField(b *testing.B) {
	event := &Event{
		RawNLRIBytes: map[family.Family][]byte{
			family.IPv4Unicast: {0x18, 0x0a, 0x00, 0x00, 0x18, 0x0a, 0x01, 0x00, 0x18, 0x0a, 0x02, 0x00},
		},
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = event.GetRawNLRIBytes(family.IPv4Unicast)
	}
}

// BenchmarkGetRawNLRIBytes_HexDecode measures the hex decode fallback per family.
func BenchmarkGetRawNLRIBytes_HexDecode(b *testing.B) {
	event := &Event{
		RawNLRI: map[family.Family]string{
			family.IPv4Unicast: "180a0000180a0100180a0200",
		},
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = event.GetRawNLRIBytes(family.IPv4Unicast)
	}
}

// TestGetPeerRouterID_Boundaries drives the accessor over the edges of what an
// event can carry in remote.router-id: absent, present and valid, an IPv6
// address, and a string that is not an address at all.
//
// VALIDATES: RFC 4271 Section 4.2 defines a BGP Identifier as a 32-bit value
// spelled as an IPv4 address, so the accessor converts a dotted quad and
// nothing else. Zero is the answer for "the event states none", which is what
// RFC 4271 Section 9.1.2.2 step f) reads as "no identifier to compare"; RFC
// 6286 Section 2.2 forbids a real identifier of zero, so no peer is confused
// with one.
// PREVENTS: a partial parse turning an unusable string into a number, which
// would enter best-path selection as a real identifier and decide step f)
// against a peer whose identifier ze never read.
func TestGetPeerRouterID_Boundaries(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  uint32
	}{
		{
			name:  "absent leaves no identifier",
			input: `{"type":"bgp","bgp":{"peer":{"remote":{"address":"192.168.1.1","as":64512}}}}`,
			want:  0,
		},
		{
			name:  "dotted quad reads as the 32-bit value",
			input: `{"type":"bgp","bgp":{"peer":{"remote":{"address":"192.168.1.1","as":64512,"router-id":"10.0.0.9"}}}}`,
			want:  0x0A000009,
		},
		{
			name:  "lowest usable identifier",
			input: `{"type":"bgp","bgp":{"peer":{"remote":{"address":"192.168.1.1","as":64512,"router-id":"0.0.0.1"}}}}`,
			want:  1,
		},
		{
			name:  "highest identifier does not overflow",
			input: `{"type":"bgp","bgp":{"peer":{"remote":{"address":"192.168.1.1","as":64512,"router-id":"255.255.255.255"}}}}`,
			want:  0xFFFFFFFF,
		},
		{
			name:  "an IPv6 address is not a BGP Identifier",
			input: `{"type":"bgp","bgp":{"peer":{"remote":{"address":"2001:db8::1","as":64512,"router-id":"2001:db8::1"}}}}`,
			want:  0,
		},
		{
			name:  "a string that is not an address yields none",
			input: `{"type":"bgp","bgp":{"peer":{"remote":{"address":"192.168.1.1","as":64512,"router-id":"10.0.0"}}}}`,
			want:  0,
		},
		{
			name:  "the top-level router-id is this speaker's and is not read",
			input: `{"type":"bgp","bgp":{"peer":{"router-id":"192.0.2.254","remote":{"address":"192.168.1.1","as":64512}}}}`,
			want:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event, err := ParseEvent([]byte(tt.input))
			require.NoError(t, err)
			assert.Equal(t, tt.want, event.GetPeerRouterID())
		})
	}
}

// TestGetPeerASNWithoutRemoteASIsUnknown proves that a peer object with no
// remote.as, which format.appendPeerJSON writes while a dynamic peer's AS is
// not yet negotiated, decodes as an unknown AS rather than AS 0.
func TestGetPeerASNWithoutRemoteASIsUnknown(t *testing.T) {
	event := &Event{Peer: json.RawMessage(`{"remote":{"address":"10.0.0.1"},"local":{"address":"10.0.0.2","as":65001}}`)}
	peerAS, err := event.GetPeerASN()
	require.NoError(t, err)
	_, known := peerAS.ASN()
	assert.False(t, known, "a peer object without remote.as must not name an AS")
}

// TestGetPeerASNUnreadablePeerIsAnError proves that a peer member the decoder
// cannot read is reported as an error, never as the unknown AS a readable
// member without remote.as means: "unreadable" and "not yet negotiated" are
// two answers, and a caller that refuses an unknown AS must still learn the
// event itself was malformed.
func TestGetPeerASNUnreadablePeerIsAnError(t *testing.T) {
	event := &Event{Peer: json.RawMessage(`{"remote":{"as":"not-a-number"}}`)}
	_, err := event.GetPeerASN()
	require.Error(t, err, "an unreadable peer member must be an error")
}

// TestParseEvent_LosslessUint64ReplayTransition verifies that full-JSON sent
// events decode raw.replay-transition, raw.replay-prior-receipt, and
// route-meta.source-message-id losslessly above 2^53 (9007199254740993), while
// ignoring unknown transition tokens or caller route-meta smuggling.
//
// VALIDATES: AC-7 lossless uint64 decoding for source-message-id and
// replay-prior-receipt, and separation of writer-owned raw.replay-transition
// from route-meta.
// PREVENTS: float64 rounding of 9007199254740993 to 9007199254740992 or
// spoofed replay-transition tokens from route-meta.
func TestParseEvent_LosslessUint64ReplayTransition(t *testing.T) {
	t.Parallel()
	const highID uint64 = 9007199254740993

	t.Run("policy-withdrawn lossless uint64", func(t *testing.T) {
		t.Parallel()
		input := `{"type":"bgp","bgp":{
			"message":{"type":"sent","id":9007199254740995,"direction":"sent"},
			"peer":{"local":{"address":"10.0.0.2","as":65002},"remote":{"address":"10.0.0.1","as":65001}},
			"update":{"attr":{},"nlri":{"ipv4/unicast":[{"action":"del","nlri":["10.0.0.0/24"]}]}},
			"raw":{"withdrawn":{"ipv4/unicast":"180a0000"},"update":"0004180a00000000","replay-transition":"policy-withdrawn","replay-prior-receipt":9007199254740993},
			"route-meta":{"source-peer":"10.0.0.9","source-message-id":9007199254740993}
		}}`
		event, err := ParseEvent([]byte(input))
		require.NoError(t, err)
		assert.Equal(t, bgptypes.ReplayTransitionPolicyWithdrawn, event.ReplayTransition)
		assert.Equal(t, highID, event.ReplayPriorReceipt)
		assert.Equal(t, highID, event.SourceMessageID)
	})

	t.Run("policy-restored lossless uint64", func(t *testing.T) {
		t.Parallel()
		input := `{"type":"bgp","bgp":{
			"message":{"type":"sent","id":9007199254740999,"direction":"sent"},
			"peer":{"local":{"address":"10.0.0.2","as":65002},"remote":{"address":"10.0.0.1","as":65001}},
			"update":{"attr":{},"nlri":{"ipv4/unicast":[{"action":"add","nlri":["10.0.0.0/24"]}]}},
			"raw":{"attributes":"40010100","nlri":{"ipv4/unicast":"180a0000"},"update":"0000000440010100180a0000","replay-transition":"policy-restored","replay-prior-receipt":9007199254740993},
			"route-meta":{"source-message-id":9007199254740993}
		}}`
		event, err := ParseEvent([]byte(input))
		require.NoError(t, err)
		assert.Equal(t, bgptypes.ReplayTransitionPolicyRestored, event.ReplayTransition)
		assert.Equal(t, highID, event.ReplayPriorReceipt)
		assert.Equal(t, highID, event.SourceMessageID)
	})

	t.Run("unknown transition ignored and route-meta cannot supply transition", func(t *testing.T) {
		t.Parallel()
		input := `{"type":"bgp","bgp":{
			"message":{"type":"sent","id":10,"direction":"sent"},
			"peer":{"local":{"address":"10.0.0.2","as":65002},"remote":{"address":"10.0.0.1","as":65001}},
			"update":{"attr":{},"nlri":{}},
			"raw":{"update":"00000000","replay-transition":"bogus","replay-prior-receipt":42},
			"route-meta":{"replay-transition":"policy-withdrawn","replay-prior-receipt":99}
		}}`
		event, err := ParseEvent([]byte(input))
		require.NoError(t, err)
		assert.Empty(t, event.ReplayTransition)
		assert.Zero(t, event.ReplayPriorReceipt)
	})
}

// TestParseEventRawUpdateBytes verifies that format=full JSON events decode
// raw.update into Event.RawUpdate and Event.GetRawUpdateBytes(), and that
// GetRawUpdateBytes handles lazy decoding, absence, and invalid hex cleanly.
//
// VALIDATES: raw.update hex is decoded and exposed by GetRawUpdateBytes so
// forked JSON consumers can read the verbatim UPDATE body (including
// MP_REACH_NLRI stripped from raw.attributes).
// PREVENTS: raw.update being silently discarded by parseRawFields.
func TestParseEventRawUpdateBytes(t *testing.T) {
	t.Parallel()

	const updateHex = "00000008400101004003040a000001180a0000"
	wantBytes, err := hex.DecodeString(updateHex)
	require.NoError(t, err)

	input := `{"type":"bgp","bgp":{
		"message":{"type":"update","id":7,"direction":"received"},
		"peer":{"local":{"address":"10.0.0.2","as":65002},"remote":{"address":"10.0.0.1","as":65001}},
		"update":{"attr":{"origin":"igp"},"nlri":{"ipv4/unicast":[{"next-hop":"10.0.0.1","action":"add","nlri":["10.0.0.0/24"]}]}},
		"raw":{"attributes":"400101004003040a000001","nlri":{"ipv4/unicast":"180a0000"},"update":"` + updateHex + `"}
	}}`
	event, err := ParseEvent([]byte(input))
	require.NoError(t, err)
	assert.Equal(t, updateHex, event.RawUpdate)
	assert.Equal(t, wantBytes, event.GetRawUpdateBytes())

	// Direct struct construction with only RawUpdate hex decodes lazily.
	lazy := &Event{RawUpdate: updateHex}
	assert.Equal(t, wantBytes, lazy.GetRawUpdateBytes())
	assert.Equal(t, wantBytes, lazy.RawUpdateBytes)

	// Absent or invalid hex returns nil without panicking.
	assert.Nil(t, (&Event{}).GetRawUpdateBytes())
	assert.Nil(t, (&Event{RawUpdate: "not-hex"}).GetRawUpdateBytes())
}
