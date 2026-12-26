// Design: docs/architecture/api/json-format.md -- network-instance emission in BGP JSON and text event formatters
// Related: text.go -- appendPeerJSON and appendNetworkInstanceText
// Related: base64.go -- base64 upd format remains unchanged

package format

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func testFormatPeer(instance string) *plugin.PeerInfo {
	return &plugin.PeerInfo{
		NetworkInstance:    instance,
		Name:               "p1",
		GroupName:          "g1",
		Address:            netip.MustParseAddr("192.0.2.2"),
		LocalAddress:       netip.MustParseAddr("192.0.2.1"),
		LocalAS:            65001,
		PeerAS:             rpc.RemoteASOf(65002),
		RouterID:           0xC0000201,
		RemoteRouterID:     0xC0000202,
		PeerOwner:          7,
		ConnectionID:       8,
		DestinationSession: 9,
		SessionGeneration:  10,
	}
}

// VALIDATES: AC-1 & AC-5 — BGP JSON and text formatters emit network-instance
// for non-default VRFs ("red") immediately after peer (JSON) and before
// peer-owner (text), emit zero extra bytes for default ("" or "default"), and
// leave base64 upd framing byte-for-byte unchanged.
// PREVENTS: default-instance byte drift, misplaced JSON keys, or altering
// base64 upd framing.
func TestEventFormatNetworkInstanceAndOmitInstance(t *testing.T) {
	t.Parallel()

	defaultPeer := testFormatPeer("")
	explicitDefaultPeer := testFormatPeer("default")
	redPeer := testFormatPeer("red")

	// Exact state JSON pinned by 4e-1 Design presentation #2 and TestDefaultInstanceKeepsItsBytes.
	const (
		wantDefaultStateJSON = `{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"group":"g1","local":{"address":"192.0.2.1","as":65001},"name":"p1","router-id":"192.0.2.1","remote":{"address":"192.0.2.2","as":65002,"router-id":"192.0.2.2"}},"peer-owner":7,"connection-id":"8","state":"up","destination-session":"9","session-generation":"10"}}` + "\n"
		wantRedStateJSON     = `{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"group":"g1","local":{"address":"192.0.2.1","as":65001},"name":"p1","router-id":"192.0.2.1","remote":{"address":"192.0.2.2","as":65002,"router-id":"192.0.2.2"}},"network-instance":"red","peer-owner":7,"connection-id":"8","state":"up","destination-session":"9","session-generation":"10"}}` + "\n"
		wantDefaultStateText = "peer 192.0.2.2 remote as 65002 state up peer-owner 7 connection-id 8 destination-session 9 session-generation 10\n"
		wantRedStateText     = "peer 192.0.2.2 remote as 65002 state up network-instance red peer-owner 7 connection-id 8 destination-session 9 session-generation 10\n"
	)

	assert.Equal(t, wantDefaultStateJSON, string(AppendStateChange(nil, defaultPeer, rpc.SessionStateUp, "", nil, plugin.EncodingJSON)))
	assert.Equal(t, wantDefaultStateJSON, string(AppendStateChange(nil, explicitDefaultPeer, rpc.SessionStateUp, "", nil, plugin.EncodingJSON)))
	assert.Equal(t, wantRedStateJSON, string(AppendStateChange(nil, redPeer, rpc.SessionStateUp, "", nil, plugin.EncodingJSON)))

	assert.Equal(t, wantDefaultStateText, string(AppendStateChange(nil, defaultPeer, rpc.SessionStateUp, "", nil, plugin.EncodingText)))
	assert.Equal(t, wantDefaultStateText, string(AppendStateChange(nil, explicitDefaultPeer, rpc.SessionStateUp, "", nil, plugin.EncodingText)))
	assert.Equal(t, wantRedStateText, string(AppendStateChange(nil, redPeer, rpc.SessionStateUp, "", nil, plugin.EncodingText)))

	// UPDATE message (parsed JSON, parsed text, summary JSON, raw JSON, base64).
	// Minimal empty IPv4 EOR UPDATE body: 0x00 0x00 (withdrawn len=0) 0x00 0x00 (attrs len=0).
	body := []byte{0x00, 0x00, 0x00, 0x00}
	wu := wireu.NewWireUpdate(body, testEncodingContext())
	attrs, err := wu.Attrs()
	require.NoError(t, err)
	msg := &bgptypes.RawMessage{
		Type:       msgtype.TypeUPDATE,
		Direction:  rpc.DirectionReceived,
		MessageID:  42,
		RawBytes:   body,
		WireUpdate: wu,
		AttrsWire:  attrs,
	}

	for _, fmtMode := range []string{plugin.FormatParsed, plugin.FormatFull, plugin.FormatRaw, plugin.FormatSummary} {
		defOut := string(AppendMessage(nil, defaultPeer, msg, bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: fmtMode}))
		redOut := string(AppendMessage(nil, redPeer, msg, bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: fmtMode}))
		assert.NotContains(t, defOut, `"network-instance"`, "default JSON format=%s", fmtMode)
		assert.Contains(t, redOut, `"network-instance":"red"`, "red JSON format=%s", fmtMode)
		assert.True(t, json.Valid([]byte(redOut)), "red JSON format=%s must be valid JSON: %s", fmtMode, redOut)
	}

	defTextUpdate := string(AppendMessage(nil, defaultPeer, msg, bgptypes.ContentConfig{Encoding: plugin.EncodingText, Format: plugin.FormatParsed}))
	redTextUpdate := string(AppendMessage(nil, redPeer, msg, bgptypes.ContentConfig{Encoding: plugin.EncodingText, Format: plugin.FormatParsed}))
	assert.NotContains(t, defTextUpdate, "network-instance")
	assert.Contains(t, redTextUpdate, " update 42 network-instance red peer-owner 7 ")

	// Base64 upd framing MUST remain byte-for-byte identical regardless of NetworkInstance.
	defB64 := string(AppendMessage(nil, defaultPeer, msg, bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: plugin.FormatBase64}))
	redB64 := string(AppendMessage(nil, redPeer, msg, bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: plugin.FormatBase64}))
	assert.Equal(t, defB64, redB64, "base64 upd framing must not change for named VRFs")

	// JSONEncoder non-UPDATE messages (Keepalive, Negotiated, StateUp, StateDown).
	enc := NewJSONEncoder("2.0")
	assert.NotContains(t, enc.Keepalive(defaultPeer, rpc.DirectionReceived, 1), `"network-instance"`)
	assert.Contains(t, enc.Keepalive(redPeer, rpc.DirectionReceived, 1), `"network-instance":"red"`)
	assert.NotContains(t, enc.Negotiated(defaultPeer, DecodedNegotiated{HoldTime: 90}), `"network-instance"`)
	assert.Contains(t, enc.Negotiated(redPeer, DecodedNegotiated{HoldTime: 90}), `"network-instance":"red"`)
	assert.NotContains(t, enc.StateUp(defaultPeer), `"network-instance"`)
	assert.Contains(t, enc.StateUp(redPeer), `"network-instance":"red"`)
	assert.NotContains(t, enc.StateDown(defaultPeer, "closed"), `"network-instance"`)
	assert.Contains(t, enc.StateDown(redPeer, "closed"), `"network-instance":"red"`)

	// Session and control text/JSON events (EOR, Connected, FSM, Signal, Congestion, Keepalive).
	assert.NotContains(t, string(AppendEOR(nil, defaultPeer, "ipv4/unicast", plugin.EncodingText)), "network-instance")
	assert.Contains(t, string(AppendEOR(nil, redPeer, "ipv4/unicast", plugin.EncodingText)), " eor ipv4/unicast network-instance red peer-owner 7 ")
	assert.Contains(t, string(AppendEOR(nil, redPeer, "ipv4/unicast", plugin.EncodingJSON)), `"network-instance":"red"`)

	assert.NotContains(t, string(AppendConnected(nil, defaultPeer, plugin.EncodingText)), "network-instance")
	assert.Contains(t, string(AppendConnected(nil, redPeer, plugin.EncodingText)), " connected network-instance red peer-owner 7 ")
	assert.Contains(t, string(AppendConnected(nil, redPeer, plugin.EncodingJSON)), `"network-instance":"red"`)

	assert.NotContains(t, string(AppendFSM(nil, defaultPeer, fsm.StateActive, fsm.StateOpenSent, plugin.EncodingText)), "network-instance")
	assert.Contains(t, string(AppendFSM(nil, redPeer, fsm.StateActive, fsm.StateOpenSent, plugin.EncodingText)), " fsm ACTIVE OPENSENT network-instance red peer-owner 7 ")
	assert.Contains(t, string(AppendFSM(nil, redPeer, fsm.StateActive, fsm.StateOpenSent, plugin.EncodingJSON)), `"network-instance":"red"`)

	assert.NotContains(t, string(AppendSignal(nil, defaultPeer, 1, "SIGHUP", plugin.EncodingText)), "network-instance")
	assert.Contains(t, string(AppendSignal(nil, redPeer, 1, "SIGHUP", plugin.EncodingText)), " signal 1 SIGHUP network-instance red peer-owner 7 ")
	assert.Contains(t, string(AppendSignal(nil, redPeer, 1, "SIGHUP", plugin.EncodingJSON)), `"network-instance":"red"`)

	assert.NotContains(t, string(AppendKeepalive(nil, defaultPeer, rpc.DirectionReceived, 5)), "network-instance")
	assert.Contains(t, string(AppendKeepalive(nil, redPeer, rpc.DirectionReceived, 5)), " keepalive 5 network-instance red peer-owner 7 ")
}
