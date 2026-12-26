package reactor

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	bgpupdate "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/update"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

// newFlowTextPeer returns an Established peer that negotiated fam, with ADD-PATH
// send for it when addPath is set, and a command context whose server drives a
// reactor holding that peer.
func newFlowTextPeer(t *testing.T, fam family.Family, addPath bool) (*plugindispatch.CommandContext, *recordingConn) {
	t.Helper()
	peer, conn := newGroupUpdatesPeer(t, "10.0.0.2", "absent")
	peer.Settings().Capabilities = peerOffering(fam)
	peer.negotiated.Store(&NegotiatedCapabilities{families: map[family.Family]bool{fam: true}})
	encoding := &capability.EncodingCaps{ASN4: true, Families: []family.Family{fam}}
	if addPath {
		encoding.AddPathMode = map[family.Family]capability.AddPathMode{fam: capability.AddPathSend}
	}
	sendCtx := bgpctx.NewEncodingContext(nil, encoding, bgpctx.DirectionSend)
	sendCtxID, err := bgpctx.Registry.Register(sendCtx)
	require.NoError(t, err)
	peer.sendCtx.Store(sendCtx)
	peer.mu.Lock()
	peer.sendCtxID = sendCtxID
	peer.mu.Unlock()
	require.Equal(t, addPath, peer.addPathFor(fam))
	session := peer.currentSession()
	session.mu.Lock()
	session.negotiated = forwardFixtureNegotiation(peer)
	session.mu.Unlock()
	// The final writer frames the NLRI by the session's own context.
	session.setSendCtxID(sendCtxID)

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, groupUpdatesReactor([]*Peer{peer}, false))
	require.NoError(t, err)
	return &plugindispatch.CommandContext{
		Server: server, Sender: plugin.OperatorSender(), Peer: "*", RequestContext: t.Context(),
	}, conn
}

// sendUpdateText runs the words after `update text` through the command's parser
// and dispatcher, as the command handler does.
func sendUpdateText(t *testing.T, ctx *plugindispatch.CommandContext, words string) {
	t.Helper()
	parsed, err := bgpupdate.ParseUpdateText(strings.Fields(words))
	require.NoError(t, err)
	response, err := bgpupdate.DispatchNLRIGroups(ctx, parsed.Groups)
	require.NoError(t, err)
	require.NotNil(t, response)
	require.Equal(t, plugin.StatusDone, response.Status, "%+v", response)
}

// updateAttribute returns the value of attribute code in one UPDATE body.
func updateAttribute(t *testing.T, body []byte, code attribute.AttributeCode) []byte {
	t.Helper()
	withdrawn := int(binary.BigEndian.Uint16(body))
	attrs := body[2+withdrawn:]
	size := int(binary.BigEndian.Uint16(attrs))
	_, _, value, found := attribute.AttrFind(attrs[2:2+size], code)
	require.True(t, found, "attribute %d in % x", code, body)
	return value
}

// Goal: prove the Path Identifier written in `update text` reaches the peer for
// both FlowSpec families, on the announcement and on the withdrawal.
// Method: the command text goes through ParseUpdateText and DispatchNLRIGroups
// into a reactor holding one Established peer, and the MP attributes are read
// off the octets written to the connection. The rule is destination
// 10.0.0.0/24, 01 18 0a 00 00 (RFC 8955 Section 4.2.2.1).
//
// VALIDATES: with ADD-PATH negotiated the NLRI starts with the four octets, and
// without it the same command sends the NLRI alone.
// PREVENTS: `path-information` accepted and dropped in silence for FlowSpec, so
// the peer reads identifier zero for every rule.
// MUTATION: passing `0, false` to encodeViaRegistry in parseFlowSpecComponents
// writes 00 00 00 00 in place of the identifier.
//
// RFC requirement: RFC7911-3-1 positive -- `update text path-information 7` for ipv4/flow and ipv4/flow-vpn, add and del, writes 00 00 00 07 ahead of the FlowSpec NLRI in MP_REACH_NLRI and MP_UNREACH_NLRI on a session that negotiated ADD-PATH send for the family.
// RFC requirement: RFC7911-3-1 negative -- the same commands on a session that did not negotiate ADD-PATH write the FlowSpec NLRI with no identifier ahead of it.
func TestUpdateTextFlowSpecPathInformationReachesTheWire(t *testing.T) {
	const match = "destination-ipv4 10.0.0.0/24"
	pathID := []byte{0, 0, 0, 7}
	for _, tc := range []struct {
		name string
		fam  family.Family
		rule string
		nlri []byte
	}{
		{
			name: "ipv4/flow",
			fam:  family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec},
			rule: match,
			nlri: []byte{5, 1, 24, 10, 0, 0},
		},
		{
			name: "ipv4/flow-vpn",
			fam:  family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpecVPN},
			rule: "rd 65000:100 " + match,
			nlri: []byte{13, 0, 0, 0xfd, 0xe8, 0, 0, 0, 100, 1, 24, 10, 0, 0},
		},
	} {
		for _, addPath := range []bool{true, false} {
			name := tc.name + "/not-negotiated"
			want := tc.nlri
			if addPath {
				name = tc.name + "/negotiated"
				want = append(append([]byte{}, pathID...), tc.nlri...)
			}
			t.Run(name, func(t *testing.T) {
				ctx, conn := newFlowTextPeer(t, tc.fam, addPath)

				sendUpdateText(t, ctx, "path-information 7 extended-community [rate-limit:0] mp "+tc.name+" add "+tc.rule)
				sendUpdateText(t, ctx, "path-information 7 mp "+tc.name+" del "+tc.rule)

				bodies := updateBodies(t, conn.written())
				require.Len(t, bodies, 2, "one announcement and one withdrawal")
				afiSAFI := []byte{0, 1, byte(tc.fam.SAFI)}
				// RFC 8955 Section 4: the next hop length is 0; one reserved octet follows.
				reach := append(append(append([]byte{}, afiSAFI...), 0, 0), want...)
				require.Equal(t, reach, updateAttribute(t, bodies[0], attribute.AttrMPReachNLRI))
				unreach := append(append([]byte{}, afiSAFI...), want...)
				require.Equal(t, unreach, updateAttribute(t, bodies[1], attribute.AttrMPUnreachNLRI))
			})
		}
	}
}
