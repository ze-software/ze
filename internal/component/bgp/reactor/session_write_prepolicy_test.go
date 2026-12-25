package reactor

import (
	"bytes"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// prePolicyCommunity is a COMMUNITIES attribute carrying 65000:1, the edit the
// test filter makes.
var prePolicyCommunity = []byte{0xc0, 0x08, 0x04, 0xfd, 0xe8, 0x00, 0x01}

// withAppendedAttribute answers a copy of body with attr appended to its path
// attributes.
func withAppendedAttribute(t *testing.T, body, attr []byte) []byte {
	t.Helper()
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		t.Fatal(err)
	}
	withdrawn, attrs, nlri := sections.Withdrawn(body), sections.Attrs(body), sections.NLRI(body)
	out := []byte{byte(len(withdrawn) >> 8), byte(len(withdrawn))}
	out = append(out, withdrawn...)
	total := len(attrs) + len(attr)
	out = append(out, byte(total>>8), byte(total))
	out = append(out, attrs...)
	out = append(out, attr...)
	return append(out, nlri...)
}

// TestOriginatedPrePolicyInputSurvivesWriterReuse runs the originate gate with
// a filter that edits the route and then overwrites the session's write
// buffer, as a nested write does, before the sent callback runs.
//
// VALIDATES: A-1, AC-3 -- the sent callback's receipt names the announce rail,
// this session's AS_PATH width, and the attributes the filter read, which
// differ from the sent ones; a later ordinary write carries its own input.
// PREVENTS: a refresh replaying the filter's output, or whatever bytes the
// session wrote next, as the export input.
func TestOriginatedPrePolicyInputSurvivesWriterReuse(t *testing.T) {
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	// One negotiated AS_PATH width for the encoder and the final writer. Driving
	// the FSM alone leaves negotiation absent: Peer.asn4 then encodes four-octet
	// while the writer reads two-octet, finds AS 0 in the path and sends a
	// withdrawal (RFC 7607 Section 2), which names no export input.
	caps := []capability.Capability{capIPv4()}
	neg := capability.Negotiate(caps, caps, capability.PeerIdentity{
		LocalASN: peer.settings.LocalAS,
		PeerASN:  peer.settings.PeerAS,
		Internal: peer.settings.IsIBGP(),
	})
	peer.session.negotiated = neg
	peer.negotiated.Store(NewNegotiatedCapabilities(neg))
	peer.setEncodingContexts(neg)
	peer.runInitialSyncNow()
	session := peer.session

	var inputs []wireu.PrePolicyInput
	var sentAttrs [][]byte
	session.onMessageReceived = func(_ *Session, addr netip.Addr, typ msgtype.MessageType, body []byte, wu *wireu.WireUpdate, ctxID bgpctx.ContextID, direction rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		if typ != msgtype.TypeUPDATE || direction != rpc.DirectionSent || wu == nil {
			return false
		}
		sent := wireu.NewWireUpdate(bytes.Clone(body), ctxID)
		inputs = append(inputs, sentPrePolicyInput(wu.SentOrigin(), sent, addr))
		sections, err := wire.ParseUpdateSections(body)
		if err != nil {
			t.Fatal(err)
		}
		if len(sections.NLRI(body)) == 0 {
			t.Fatalf("the writer sent % x, which announces nothing", body)
		}
		sentAttrs = append(sentAttrs, bytes.Clone(sections.Attrs(body)))
		return false
	}
	var readByFilter [][]byte
	session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		sections, err := wire.ParseUpdateSections(body)
		if err != nil {
			t.Fatal(err)
		}
		readByFilter = append(readByFilter, bytes.Clone(sections.Attrs(body)))
		override := withAppendedAttribute(t, body, prePolicyCommunity)
		// A nested write reuses the buffer body points into.
		scratch := session.writeBuf.Buffer()
		for i := range scratch {
			scratch[i] = 0xff
		}
		return false, override, nil
	}

	api := newSendPermissionReactor(t, peer)
	batch := refreshFeedbackBatch()
	batch.Replay = bgptypes.ReplayNone
	if err := api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()); err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 1 || len(readByFilter) != 1 {
		t.Fatalf("sent %d UPDATEs, filter ran %d times; want one each", len(inputs), len(readByFilter))
	}
	got := inputs[0]
	if got.Rail != wireu.PrePolicyRailAnnounce {
		t.Fatalf("rail = %v, want announce", got.Rail)
	}
	if got.ASN4 != session.sendASN4() {
		t.Fatalf("asn4 = %v, want the session's %v", got.ASN4, session.sendASN4())
	}
	if !got.AttributesDistinct {
		t.Fatal("the filter's edit left the input marked as the sent block")
	}
	if !bytes.Equal(got.Attributes, readByFilter[0]) {
		t.Fatalf("input % x, want what the filter read % x", got.Attributes, readByFilter[0])
	}
	if bytes.Equal(got.Attributes, sentAttrs[0]) {
		t.Fatal("the input equals the sent attributes")
	}
	if session.prePolicy.rail != wireu.PrePolicyRailUnspecified || session.prePolicy.attributes != nil {
		t.Fatalf("the write left its input installed: %+v", session.prePolicy)
	}

	// The same route with no edit: its input is the sent block itself.
	session.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) { return false, nil, nil }
	batch.NextHop = refreshFeedbackBatch().NextHop
	if err := api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()); err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 2 {
		t.Fatalf("sent %d UPDATEs, want 2", len(inputs))
	}
	if !inputs[1].Recorded() || inputs[1].AttributesDistinct {
		t.Fatalf("unedited write input = %+v, want a recorded input sharing the sent block", inputs[1])
	}
}

// TestOriginatedInputNamesTwoOctetDestinationWidth originates a route toward
// a destination that negotiated two-octet AS numbers, through an export
// filter that edits it.
//
// VALIDATES: AC-3, AC-4 -- the announce rail is the producer of a false width:
// its input is the body encoded for this destination, so the input names
// two-octet, holds the two-octet AS_PATH the filter read, and the false
// survives both transports (the structured value and the full-JSON
// pre-policy-asn4 member). A forward input never does: ingest reconciled it to
// four octets (TestForwardTwoOctetSourceRecordsReconciledInput).
// PREVENTS: a refresh reading a two-octet input AS_PATH at four octets, or a
// JSON reader taking a false width for an absent one.
func TestOriginatedInputNamesTwoOctetDestinationWidth(t *testing.T) {
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	// No four-octet AS number capability on either side: RFC 6793 Section 4
	// then has the destination speak two-octet AS numbers. Encoder and writer
	// read the one negotiation (see TestOriginatedPrePolicyInputSurvivesWriterReuse).
	caps := []capability.Capability{capIPv4()}
	neg := capability.Negotiate(caps, caps, capability.PeerIdentity{
		LocalASN: peer.settings.LocalAS,
		PeerASN:  peer.settings.PeerAS,
		Internal: peer.settings.IsIBGP(),
	})
	require.False(t, neg.ASN4, "the fixture must negotiate two-octet AS numbers")
	peer.session.negotiated = neg
	peer.negotiated.Store(NewNegotiatedCapabilities(neg))
	peer.setEncodingContexts(neg)
	peer.runInitialSyncNow()
	session := peer.session
	require.False(t, session.sendASN4(), "the destination encodes two-octet AS numbers")

	records := recordSentPrePolicy(session)
	var readByFilter [][]byte
	session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		sections, err := wire.ParseUpdateSections(body)
		if err != nil {
			t.Error(err)
			return true, nil, nil
		}
		readByFilter = append(readByFilter, bytes.Clone(sections.Attrs(body)))
		return false, withAppendedAttribute(t, body, prePolicyCommunity), nil
	}

	api := newSendPermissionReactor(t, peer)
	batch := refreshFeedbackBatch()
	batch.Replay = bgptypes.ReplayNone
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
	record := awaitSentPrePolicy(t, records)
	require.Len(t, readByFilter, 1, "the export filter ran once")
	require.Equal(t, wireu.PrePolicyRailAnnounce, record.input.Rail)
	require.False(t, record.input.ASN4, "the input is encoded for a two-octet destination")
	require.True(t, record.input.AttributesDistinct, "the filter's edit left the input marked as the sent block")
	require.Equal(t, readByFilter[0], record.input.Attributes, "the input is what the filter read")
	path, ok := bodyPathAttr(t, prePolicyRailBody(nil, record.input.Attributes), byte(attribute.AttrASPath))
	require.True(t, ok, "the input carries an AS_PATH")
	// One AS_SEQUENCE of the local AS 65000 (0xfde8), two octets wide.
	require.Equal(t, []byte{0x02, 0x01, 0xfd, 0xe8}, path, "the input AS_PATH is two octets wide")
	requireSamePrePolicy(t, record.input, record.decoded)
}

// rawWatermarkSend is what one sent event of a raw write reported.
type rawWatermarkSend struct {
	direction rpc.MessageDirection
	receipt   uint64
	local     bool
}

// rawWatermarkPeer is a raw-capable destination whose export policy changed
// once: its generation is above zero and its watermark sits at that change,
// which it answers. The sent events of its session are appended to sends.
func rawWatermarkPeer(t *testing.T, sends *[]rawWatermarkSend) (*Peer, *rawOwnershipConn, uint64) {
	t.Helper()
	peer, conn := rawOwnershipPeer(t)
	// peer_session_factory.go sets this on every session a Peer runs.
	peer.session.aigpPeer = peer
	// The producer every export policy publish site calls
	// (TestExportWatermarkAtEveryPublishSite).
	peer.mu.Lock()
	peer.noteExportPolicyChangeLocked()
	peer.mu.Unlock()
	require.NotZero(t, peer.exportGeneration.Load(), "the policy change left the generation at zero")
	peer.session.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, _ []byte, receipt *wireu.WireUpdate, _ bgpctx.ContextID, direction rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		send := rawWatermarkSend{direction: direction}
		if receipt != nil {
			send.receipt = receipt.MessageID()
			if origin := receipt.SentOrigin(); origin != nil {
				send.local = origin.Local
			}
		}
		*sends = append(*sends, send)
		return false
	}
	return peer, conn, peer.exportPolicyFrom.Load()
}

// TestRawWriteDoesNotRaiseExportWatermark proves an explicit raw UPDATE, which
// no export chain judged, leaves the export watermark where the last policy
// change put it, while an accountable one keeps its receipt, its Adj-RIB-Out
// ownership and its sent event. Opaque raw bytes take no receipt, keep their
// admission and refusal, and still retire the session. A managed write nothing
// stamped still raises the watermark, so the exemption is the raw rail's alone.
//
// VALIDATES: AC-12, writeUpdateBody calling Session.noteExportWrite only for a
// managed write, through the authorized SendRawMessage API in both its forms.
// PREVENTS: a diagnostic injection after a reload raising the watermark past its
// own receipt, so every route sent before it reads as decided under an older
// chain and a later stale pass re-judges them all.
func TestRawWriteDoesNotRaiseExportWatermark(t *testing.T) {
	announceBody := rawOwnershipAnnounceBody()
	for _, packet := range []bool{false, true} {
		name := "accountable-body"
		kind, payload := uint8(msgtype.TypeUPDATE), announceBody
		if packet {
			name = "accountable-packet"
			kind, payload = 0, rawOwnershipPacket(announceBody, msgtype.TypeUPDATE)
		}
		t.Run(name, func(t *testing.T) {
			var sends []rawWatermarkSend
			peer, conn, from := rawWatermarkPeer(t, &sends)
			api := newSendPermissionReactor(t, peer)
			require.NoError(t, api.SendRawMessage(peer.settings.Address, kind, payload, plugin.SenderOf(keytest.Default(railGranted))))
			bodies := updateBodies(t, conn.written())
			require.Len(t, bodies, 1, "the raw UPDATE did not reach the wire once")
			require.Equal(t, announceBody, bodies[0], "the raw UPDATE changed on the wire")
			require.Len(t, sends, 1, "the raw UPDATE's sent event")
			require.Equal(t, rpc.DirectionSent, sends[0].direction)
			require.NotZero(t, sends[0].receipt, "the raw UPDATE took no receipt")
			require.True(t, sends[0].local, "the raw UPDATE is not owned as a local route")
			require.Len(t, peer.adjOut.routes, 1, "the raw route is not held in the Adj-RIB-Out")
			require.False(t, conn.closed, "accountable raw output closed its connection")
			require.False(t, peer.session.tearingDown.Load(), "accountable raw output retired its session")
			require.Equal(t, from, peer.exportPolicyFrom.Load(), "the raw write moved the export watermark")
			require.False(t, peer.exportPolicyNewerThan(sends[0].receipt), "the raw route reads as decided under an older chain")
		})
	}
	bad := []byte{0xde, 0xad, 0xbe, 0xef}
	t.Run("opaque-admitted", func(t *testing.T) {
		var sends []rawWatermarkSend
		peer, conn, from := rawWatermarkPeer(t, &sends)
		receipt := peer.session.sentReceipt.MessageID()
		api := newSendPermissionReactor(t, peer)
		require.NoError(t, api.SendRawMessage(peer.settings.Address, uint8(msgtype.TypeUPDATE), bad, plugin.SenderOf(keytest.Default(railGranted))))
		require.Equal(t, rawOwnershipPacket(bad, msgtype.TypeUPDATE), conn.written(), "the admitted diagnostic bytes did not reach the wire")
		cause := peer.session.closeReason.Load()
		require.NotNil(t, cause, "opaque bytes did not retire the session")
		require.True(t, errors.Is(*cause, errRawOwnership), "the retirement does not name the opaque injection: %v", *cause)
		require.Empty(t, sends, "opaque bytes produced a sent event")
		require.Equal(t, receipt, peer.session.sentReceipt.MessageID(), "opaque bytes took a route receipt")
		require.Equal(t, from, peer.exportPolicyFrom.Load(), "opaque bytes moved the export watermark")
	})
	t.Run("opaque-refused", func(t *testing.T) {
		var sends []rawWatermarkSend
		peer, conn, from := rawWatermarkPeer(t, &sends)
		// An export final that rejects this destination: uncertain bytes could
		// carry an announcement, so they are refused before they escape.
		peer.session.egressFinalAccepts = func(filterapi.ExportKind) bool { return false }
		api := newSendPermissionReactor(t, peer)
		require.NoError(t, api.SendRawMessage(peer.settings.Address, uint8(msgtype.TypeUPDATE), bad, plugin.SenderOf(keytest.Default(railGranted))))
		require.Empty(t, conn.written(), "refused diagnostic bytes reached the wire")
		require.Empty(t, sends, "refused bytes produced a sent event")
		require.False(t, conn.closed, "a refused injection closed its connection")
		require.False(t, peer.session.tearingDown.Load(), "a refused injection retired its session")
		require.Equal(t, from, peer.exportPolicyFrom.Load(), "refused bytes moved the export watermark")
	})
	t.Run("managed-unstamped-write-still-raises", func(t *testing.T) {
		var sends []rawWatermarkSend
		peer, _, from := rawWatermarkPeer(t, &sends)
		// No egress gate is installed, so no export chain stamps this write.
		require.NoError(t, peer.session.SendUpdate(ownershipWriterUpdate(t, announceBody)))
		require.Len(t, sends, 1, "the managed UPDATE's sent event")
		require.Greater(t, peer.exportPolicyFrom.Load(), from, "a managed write nothing stamped left the watermark: the raw exemption reached it")
	})
}
