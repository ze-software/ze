// Design: docs/architecture/update-building.md — BGP graceful-shutdown stop-drain reactor unit tests
// RFC: standards/rfc/short/rfc8326.md — Graceful BGP Session Shutdown (Sections 1, 4, 4.2, 4.3, Appendix C.1)
// RFC: standards/rfc/short/rfc4271.md — BGP-4 UPDATE layout (Section 4.3), NEXT_HOP (Section 5.1.3), LOCAL_PREF (Section 5.1.5), duplicate suppression (Section 9.2)
// RFC: standards/rfc/short/rfc4456.md — Route Reflection (Section 10)
// RFC: standards/rfc/short/rfc7947.md — IXP BGP Route Server (Section 2.2.4)
// RFC: standards/rfc/short/rfc8654.md — Extended Message Support for BGP (Section 4)
// Related: drain.go — Reactor.RunStopDrain, splitAndWriteDrainUpdate, drainProvenance
// Related: session_write.go — Session.writeUpdateBodyWithDrain
// Related: session_ownership.go — adjOutKeyFor, walkAnnouncedNLRI, adjOutWrite.allow
// Related: drain_alloc_norace_test.go — assertDrainedWriteAddsNoAllocs, the comparison skipped under -race

package reactor

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	drainTestAttachExport = "reactor-drain-test export"
	drainTestFilterType   = "reactor-drain-test-sets"
	drainTestNextHopIPv4  = "192.0.2.1"
	drainTestNextHopIPv6  = "2001:db8::1"
	drainTestPeerEBGPAddr = "192.0.2.20"
	drainTestPeerIBGPAddr = "192.0.2.21"
	drainTestPeerRSAddr   = "192.0.2.22"
	drainTestSourceEBGP   = "192.0.2.10"
	drainTestSourceIBGP   = "192.0.2.11"
	drainTestSessionComp  = "bgp.session"
	drainTestNoRoomSubstr = "has no room"
	drainTestSyncConsumer = "sync-order-fixture"
	drainTestPrefix100    = "198.51.100.0/24"
	drainTestPrefix1      = "198.51.1.0/24"
)

var drainTestEval func(*policyview.View, *policychain.Sets) error

func init() {
	reads := []routepolicy.Field{routepolicy.FieldPrefix}
	sets := []routepolicy.Field{
		routepolicy.FieldCommunity,
		routepolicy.FieldNextHop,
		routepolicy.FieldLocalPreference,
	}
	routepolicy.MustRegisterAttachment("bgp", drainTestAttachExport, reads, sets)
	routepolicy.MustRegisterFilterType(drainTestFilterType, reads, sets)
	prefixReader, err := policyview.ReaderFor(routepolicy.FieldPrefix)
	if err != nil {
		panic("BUG: reactor drain test: no prefix reader: " + err.Error())
	}
	policychain.MustRegisterEvaluator(drainTestFilterType, rpc.OnErrorReject, func(string, map[string]any, routepolicy.InstanceResolver) (policychain.Evaluator, error) {
		return func(view *policyview.View, sets *policychain.Sets) (policychain.Decision, error) {
			if _, err := view.Read(prefixReader); err != nil {
				return policychain.DecisionUnspecified, err
			}
			if drainTestEval == nil {
				return policychain.DecisionPass, nil
			}
			return policychain.DecisionPass, drainTestEval(view, sets)
		}, nil
	})
}

func drainTestExportPolicy(t *testing.T, fn func(*policyview.View, *policychain.Sets) error) filterapi.Policy {
	t.Helper()
	prev := drainTestEval
	drainTestEval = fn
	t.Cleanup(func() { drainTestEval = prev })
	return libraryPolicy(t, drainTestAttachExport, drainTestFilterType, routepolicy.FinalAccept)
}

func drainTestScopeOn() drainverdict.Scope {
	return drainverdict.Scope{
		Router: true,
		Epoch:  drainverdict.Epoch{Counter: 1},
	}
}

func drainTestScopeOffAfterOn() drainverdict.Scope {
	return drainverdict.Scope{
		Router:   false,
		Epoch:    drainverdict.Epoch{Counter: 2},
		Replaced: drainverdict.ScopeFields{Router: true},
	}
}

func drainTestAttrBlock(localPref *uint32, comms []attribute.Community) []byte {
	nh := netip.MustParseAddr(drainTestNextHopIPv4).As4()
	// ORIGIN IGP + empty AS_PATH + NEXT_HOP.
	out := []byte{
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x00,
		0x40, 0x03, 0x04, nh[0], nh[1], nh[2], nh[3],
	}
	if localPref != nil {
		out = append(out, 0x40, 0x05, 0x04)
		out = binary.BigEndian.AppendUint32(out, *localPref)
	}
	if len(comms) > 0 {
		val := make([]byte, 0, len(comms)*4)
		for _, c := range comms {
			val = binary.BigEndian.AppendUint32(val, uint32(c))
		}
		if len(val) > 255 {
			out = append(out, byte(attribute.FlagOptional|attribute.FlagTransitive|attribute.FlagExtLength), byte(attribute.AttrCommunity))
			out = binary.BigEndian.AppendUint16(out, uint16(len(val)))
		} else {
			out = append(out, byte(attribute.FlagOptional|attribute.FlagTransitive), byte(attribute.AttrCommunity), byte(len(val)))
		}
		out = append(out, val...)
	}
	return out
}

func drainTestAttrBlockNoNH() []byte {
	// ORIGIN IGP + empty AS_PATH.
	return []byte{0x40, 0x01, 0x01, 0x00, 0x40, 0x02, 0x00}
}

func drainTestIPv4Body(withdrawn, attrs, nlriBytes []byte) []byte {
	out := make([]byte, 0, 4+len(withdrawn)+len(attrs)+len(nlriBytes))
	out = binary.BigEndian.AppendUint16(out, uint16(len(withdrawn)))
	out = append(out, withdrawn...)
	out = binary.BigEndian.AppendUint16(out, uint16(len(attrs)))
	out = append(out, attrs...)
	out = append(out, nlriBytes...)
	return out
}

func drainTestMPAttr(code attribute.AttributeCode, val []byte) []byte {
	flags := attribute.FlagOptional
	if len(val) > 255 {
		flags |= attribute.FlagExtLength
		out := make([]byte, 4+len(val))
		attribute.WriteHeaderTo(out, 0, flags, code, uint16(len(val)))
		copy(out[4:], val)
		return out
	}
	out := make([]byte, 3+len(val))
	attribute.WriteHeaderTo(out, 0, flags, code, uint16(len(val)))
	copy(out[3:], val)
	return out
}

func drainTestMPReachIPv6Val(nh netip.Addr, mpNLRI []byte) []byte {
	nhBytes := nh.As16()
	val := make([]byte, 0, 5+16+len(mpNLRI))
	val = append(val, 0, byte(family.AFIIPv6), byte(family.SAFIUnicast), 16)
	val = append(val, nhBytes[:]...)
	val = append(val, 0) // Reserved
	val = append(val, mpNLRI...)
	return val
}

func drainTestMPUnreachIPv6Val(mpNLRI []byte) []byte {
	val := make([]byte, 0, 3+len(mpNLRI))
	val = append(val, 0, byte(family.AFIIPv6), byte(family.SAFIUnicast))
	val = append(val, mpNLRI...)
	return val
}

func drainTestMPReachBody(nh netip.Addr, mpNLRI, baseAttrs, ipv4NLRI []byte) []byte {
	mpReach := drainTestMPAttr(attribute.AttrMPReachNLRI, drainTestMPReachIPv6Val(nh, mpNLRI))
	attrs := make([]byte, 0, len(mpReach)+len(baseAttrs))
	attrs = append(attrs, mpReach...)
	attrs = append(attrs, baseAttrs...)
	return drainTestIPv4Body(nil, attrs, ipv4NLRI)
}

func drainTestPaddingAttr(totalWireLen int) []byte {
	// Unknown optional transitive attribute (code 250, high-coded > 14).
	if totalWireLen < 4 {
		return nil
	}
	if totalWireLen <= 258 {
		valLen := totalWireLen - 3
		out := make([]byte, totalWireLen)
		out[0] = byte(attribute.FlagOptional | attribute.FlagTransitive)
		out[1] = 250
		out[2] = byte(valLen)
		for i := 3; i < len(out); i++ {
			out[i] = 0xAA
		}
		return out
	}
	valLen := totalWireLen - 4
	out := make([]byte, totalWireLen)
	out[0] = byte(attribute.FlagOptional | attribute.FlagTransitive | attribute.FlagExtLength)
	out[1] = 250
	binary.BigEndian.PutUint16(out[2:4], uint16(valLen))
	for i := 4; i < len(out); i++ {
		out[i] = 0xAA
	}
	return out
}

func drainTestParseFrames(t *testing.T, raw []byte) [][]byte {
	t.Helper()
	var bodies [][]byte
	off := 0
	for off < len(raw) {
		require.LessOrEqual(t, off+message.HeaderLen, len(raw), "truncated BGP header")
		msgLen := int(binary.BigEndian.Uint16(raw[off+16 : off+18]))
		require.GreaterOrEqual(t, msgLen, message.HeaderLen)
		require.LessOrEqual(t, off+msgLen, len(raw), "truncated BGP message")
		if raw[off+18] == byte(msgtype.TypeUPDATE) {
			bodies = append(bodies, append([]byte(nil), raw[off+message.HeaderLen:off+msgLen]...))
		}
		off += msgLen
	}
	return bodies
}

func drainTestCountGShut(t *testing.T, body []byte) int {
	t.Helper()
	sec, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	_, _, val, found := attribute.AttrFind(sec.Attrs(body), attribute.AttrCommunity)
	if !found {
		return 0
	}
	count := 0
	for i := 0; i+4 <= len(val); i += 4 {
		if attribute.Community(binary.BigEndian.Uint32(val[i:])) == attribute.CommunityGracefulShutdown {
			count++
		}
	}
	return count
}

func drainTestCommunities(t *testing.T, body []byte) []attribute.Community {
	t.Helper()
	sec, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	_, _, val, found := attribute.AttrFind(sec.Attrs(body), attribute.AttrCommunity)
	if !found {
		return nil
	}
	out := make([]attribute.Community, 0, len(val)/4)
	for i := 0; i+4 <= len(val); i += 4 {
		out = append(out, attribute.Community(binary.BigEndian.Uint32(val[i:])))
	}
	return out
}

func drainTestLocalPref(t *testing.T, body []byte) (uint32, bool) {
	t.Helper()
	sec, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	_, _, val, found := attribute.AttrFind(sec.Attrs(body), attribute.AttrLocalPref)
	if !found {
		return 0, false
	}
	require.Len(t, val, 4)
	return binary.BigEndian.Uint32(val), true
}

func drainTestEstablishedPeer(t *testing.T, r *Reactor, settings *PeerSettings, ctxID bgpctx.ContextID) (*Peer, *Session, *recordingConn) {
	t.Helper()
	fams := []family.Family{family.IPv4Unicast, family.IPv6Unicast}
	if settings.Connection == (ConnectionMode{}) {
		settings.Connection = ConnectionBoth
	}
	if settings.RouterID == 0 {
		settings.RouterID = 0x01020304
	}
	if settings.PeerAS != settings.LocalAS && !settings.ExportPolicy.Configured() {
		settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	}
	if settings.PeerAS != settings.LocalAS && !settings.ImportPolicy.Configured() {
		settings.ImportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	}
	peer := NewPeer(settings)
	peer.SetReactor(r)
	peer.resolvedPeerAS.Store(settings.PeerAS)
	peer.state.Store(int32(PeerStateEstablished))
	peer.forwardGeneration.Store(1)
	peer.advanceSourcePolicyEpoch()

	famMap := make(map[family.Family]bool, len(fams))
	for _, f := range fams {
		famMap[f] = true
	}
	ctx := bgpctx.Registry.Get(ctxID)
	peer.negotiated.Store(&NegotiatedCapabilities{
		families: famMap,
	})
	peer.sendCtx.Store(ctx)
	peer.sendCtxID = ctxID
	peer.recvCtx = ctx
	peer.recvCtxID = ctxID

	sess := NewSession(settings)
	sess.doctorPeer = peer
	sess.adjOut = &peer.adjOut
	sess.SetSourceID(peer.SourceID())
	sess.setSendCtxID(ctxID)
	sess.negotiated = forwardFixtureNegotiation(peer)
	sess.negotiated.PeerASN = settings.PeerAS
	require.NoError(t, sess.fsm.Event(fsm.EventManualStart))
	require.NoError(t, sess.fsm.Event(fsm.EventTCPConnectionConfirmed))
	require.NoError(t, sess.fsm.Event(fsm.EventBGPOpen))
	require.NoError(t, sess.fsm.Event(fsm.EventKeepaliveMsg))
	require.Equal(t, fsm.StateEstablished, sess.fsm.State())

	conn := &recordingConn{}
	sess.mu.Lock()
	sess.conn = conn
	sess.bufWriter = bufio.NewWriterSize(conn, 4096)
	sess.mu.Unlock()

	peer.mu.Lock()
	peer.session = sess
	peer.mu.Unlock()
	peer.establishedSession.Store(sess)
	peer.refreshForwardFacts()
	return peer, sess, conn
}

func drainTestWriteWithItem(t *testing.T, sess *Session, item *fwdItem, meta map[string]any, body []byte) error {
	t.Helper()
	sess.writeMu.Lock()
	sess.sentForward = item
	sess.sentMeta = meta
	_, err := sess.writeUpdateBody(body, false)
	if err == nil {
		err = sess.flushWrites()
	}
	sess.sentForward = nil
	sess.sentMeta = nil
	sess.writeMu.Unlock()
	return err
}

func drainTestSourcePeer(t *testing.T, r *Reactor, name, addr string, peerAS uint32, ctxID bgpctx.ContextID) *Peer {
	t.Helper()
	p, _, _ := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name:    name,
		Address: netip.MustParseAddr(addr),
		LocalAS: 65000,
		PeerAS:  peerAS,
	}, ctxID)
	return p
}

func drainTestForwardSourceInfo(src *Peer, isIBGP bool) forwardSourceInfo {
	return forwardSourceInfo{
		peer:          src,
		isIBGP:        isIBGP,
		globalLocalAS: 65000,
		resolved:      true,
		sender:        plugin.OperatorSender(),
		filterInfo: filterapi.PeerFilterInfo{
			PeerOwner: src.sourceOwner,
			Address:   src.Settings().Address,
			PeerAS:    src.Settings().PeerAS,
			LocalAS:   src.Settings().LocalAS,
			ASN4:      true,
			Name:      src.Settings().Name,
		},
	}
}

func drainTestRecentLogsSince(since time.Time, substr string) []slogutil.LogEntry {
	var out []slogutil.LogEntry
	for _, e := range slogutil.GlobalLogRing().Recent(0) {
		if e.Timestamp.Before(since) {
			continue
		}
		if e.Component != drainTestSessionComp {
			continue
		}
		if substr != "" && !strings.Contains(e.Message, substr) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// TestBGPDrainVerdictTable verifies every cell of the 3x3 (provenance x destination
// class) drain verdict table through Session.writeUpdateBody, plus ProvenanceNone,
// undrained scope, next-hop self on a reflected iBGP path, and next-hop unchanged
// on an eBGP path.
//
// VALIDATES: AC-9, R-2 — every cell of the drain verdict matrix produces the
// exact wire outcome (tag, tag+LP0, or untouched), independent of next-hop
// rewrite policy (next-hop self on reflected iBGP still untouched; next-hop
// unchanged on eBGP still tagged).
// PREVENTS: Misclassifying reflected iBGP paths as transit (setting LOCAL_PREF 0
// when next-hop self is configured) or omitting GRACEFUL_SHUTDOWN on eBGP peers
// with next-hop unchanged.
func TestBGPDrainVerdictTable(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000})
	r.setDrainScope(drainTestScopeOn())

	ebgpSrc := drainTestSourcePeer(t, r, "src-ebgp", drainTestSourceEBGP, 65001, ctxID)
	ibgpSrc := drainTestSourcePeer(t, r, "src-ibgp", drainTestSourceIBGP, 65000, ctxID)

	lp100 := uint32(100)
	ebgpBody := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 100})
	ibgpBody := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), []byte{24, 198, 51, 100})

	cells := []struct {
		name      string
		prov      drainverdict.Provenance
		dest      drainverdict.DestClass
		wantGShut int
		wantLP    *uint32
	}{
		{"originated->ebgp", drainverdict.ProvenanceOriginated, drainverdict.DestEBGP, 1, nil},
		{"ebgp->ebgp", drainverdict.ProvenanceEBGP, drainverdict.DestEBGP, 1, nil},
		{"ibgp->ebgp", drainverdict.ProvenanceIBGP, drainverdict.DestEBGP, 1, nil},
		{"originated->rs-client", drainverdict.ProvenanceOriginated, drainverdict.DestRSClient, 1, nil},
		{"ebgp->rs-client", drainverdict.ProvenanceEBGP, drainverdict.DestRSClient, 0, nil},
		{"ibgp->rs-client", drainverdict.ProvenanceIBGP, drainverdict.DestRSClient, 0, nil},
		{"originated->ibgp", drainverdict.ProvenanceOriginated, drainverdict.DestIBGP, 1, new(uint32)},
		{"ebgp->ibgp", drainverdict.ProvenanceEBGP, drainverdict.DestIBGP, 1, new(uint32)},
		{"ibgp->ibgp-reflected", drainverdict.ProvenanceIBGP, drainverdict.DestIBGP, 0, &lp100},
	}

	for _, tc := range cells {
		t.Run(tc.name, func(t *testing.T) {
			settings := &PeerSettings{
				Name:    tc.name,
				Address: netip.MustParseAddr(drainTestPeerEBGPAddr),
				LocalAS: 65000,
			}
			body := ebgpBody
			switch tc.dest {
			case drainverdict.DestEBGP:
				settings.PeerAS = 65100
			case drainverdict.DestRSClient:
				settings.PeerAS = 65100
				settings.RSClient = true
			case drainverdict.DestIBGP:
				settings.PeerAS = 65000
				body = ibgpBody
			case drainverdict.DestUnspecified:
				t.Fatal("unexpected DestUnspecified")
			}
			destPeer, destSess, conn := drainTestEstablishedPeer(t, r, settings, ctxID)

			var item *fwdItem
			switch tc.prov {
			case drainverdict.ProvenanceOriginated:
				item = &fwdItem{peer: destPeer, session: destSess, originated: true}
			case drainverdict.ProvenanceEBGP:
				item = &fwdItem{
					peer: destPeer, session: destSess, authority: adjOutForwarded,
					receivedPeer: ebgpSrc, receivedGeneration: ebgpSrc.forwardGeneration.Load(),
					sourcePolicyEpoch: ebgpSrc.sourcePolicyEpoch.Load(),
				}
			case drainverdict.ProvenanceIBGP:
				item = &fwdItem{
					peer: destPeer, session: destSess, authority: adjOutForwarded,
					receivedPeer: ibgpSrc, receivedGeneration: ibgpSrc.forwardGeneration.Load(),
					sourcePolicyEpoch: ibgpSrc.sourcePolicyEpoch.Load(),
				}
			case drainverdict.ProvenanceNone:
				t.Fatal("unexpected ProvenanceNone")
			}

			require.NoError(t, drainTestWriteWithItem(t, destSess, item, nil, body))
			frames := drainTestParseFrames(t, conn.written())
			require.Len(t, frames, 1)
			assert.Equal(t, tc.wantGShut, drainTestCountGShut(t, frames[0]))
			gotLP, hasLP := drainTestLocalPref(t, frames[0])
			if tc.wantLP == nil {
				assert.False(t, hasLP, "eBGP/RS cell must not carry LOCAL_PREF")
			} else {
				require.True(t, hasLP)
				assert.Equal(t, *tc.wantLP, gotLP)
			}
		})
	}

	t.Run("next-hop self reflected iBGP stays untouched", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		f.r.setDrainScope(drainTestScopeOn())
		// Make source iBGP so forwarding to iBGP destination is route reflection.
		f.source.settings.PeerAS = 65000
		f.source.resolvedPeerAS.Store(65000)
		f.source.refreshForwardFacts()
		f.destination.settings.RouteReflectorClient = true
		f.destination.settings.LocalAddress = netip.MustParseAddr("10.0.0.254")
		f.destination.settings.ExportPolicy = drainTestExportPolicy(t, func(_ *policyview.View, sets *policychain.Sets) error {
			return sets.NextHopMode(policychain.NextHopModeSelf, false)
		})
		f.destination.refreshForwardFacts()

		body := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), []byte{24, 198, 51, 50})
		update := f.publish(t, f.source, f.ctxID, body)
		api := &reactorAPIAdapter{r: f.r}
		srcInfo := drainTestForwardSourceInfo(f.source, true)
		require.NoError(t, api.forwardUpdateCore(update, f.id, []*Peer{f.destination}, srcInfo))
		lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "reflected next-hop self write")

		frames := drainTestParseFrames(t, f.conn.written())
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "reflected iBGP with next-hop self must stay untouched")
		gotLP, hasLP := drainTestLocalPref(t, frames[0])
		require.True(t, hasLP)
		assert.Equal(t, uint32(100), gotLP, "reflected iBGP must keep LOCAL_PREF 100")
	})

	t.Run("next-hop unchanged eBGP still tagged", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		f.r.setDrainScope(drainTestScopeOn())
		f.destination.settings.PeerAS = 65200
		f.destination.resolvedPeerAS.Store(65200)
		f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
		f.destination.session.negotiated.PeerASN = 65200
		f.destination.settings.ExportPolicy = drainTestExportPolicy(t, func(_ *policyview.View, sets *policychain.Sets) error {
			return sets.NextHopMode(policychain.NextHopModeUnchanged, false)
		})
		f.destination.refreshForwardFacts()

		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 51})
		update := f.publish(t, f.source, f.ctxID, body)
		api := &reactorAPIAdapter{r: f.r}
		srcInfo := drainTestForwardSourceInfo(f.source, false)
		require.NoError(t, api.forwardUpdateCore(update, f.id, []*Peer{f.destination}, srcInfo))
		lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "eBGP next-hop unchanged write")

		frames := drainTestParseFrames(t, f.conn.written())
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "eBGP with next-hop unchanged must still get GRACEFUL_SHUTDOWN")
		_, hasLP := drainTestLocalPref(t, frames[0])
		assert.False(t, hasLP, "eBGP must never receive LOCAL_PREF")
	})
}

// TestBGPDrainTagEveryRail drives every writer and population named in AC-9
// through its real production rail to Session.writeUpdateBody during an active
// drain, verifying exact tagging, single-tag idempotency when an egress policy
// also adds 65535:0, migration-AS source classification, and ProvenanceNone for
// a sourceless forward item.
//
// VALIDATES: AC-9, B-3, round 2 B-2, round 6 I-4, redesign 2026-10-14.
// PREVENTS: Any rail bypassing Session.writeUpdateBody's drain verdict, double
// 65535:0 tagging with egress community policies, or guessing origination on a
// sourceless forward item.
func TestBGPDrainTagEveryRail(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	lp100 := uint32(100)

	tag65535Policy := func(t *testing.T) filterapi.Policy {
		return drainTestExportPolicy(t, func(_ *policyview.View, sets *policychain.Sets) error {
			return sets.AddCommunity(uint32(attribute.CommunityGracefulShutdown))
		})
	}

	t.Run("ForwardUpdatesDirect and egress tag 65535:0 dedup", func(t *testing.T) {
		for _, srcHasGShut := range []bool{false, true} {
			name := "source-without-gshut"
			if srcHasGShut {
				name = "source-with-gshut"
			}
			t.Run(name, func(t *testing.T) {
				f := ownershipRailNew(t, nil)
				f.r.setDrainScope(drainTestScopeOn())
				f.destination.settings.PeerAS = 65200
				f.destination.resolvedPeerAS.Store(65200)
				f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
				f.destination.session.negotiated.PeerASN = 65200
				f.destination.settings.ExportPolicy = tag65535Policy(t)
				f.destination.refreshForwardFacts()

				var comms []attribute.Community
				if srcHasGShut {
					comms = []attribute.Community{attribute.CommunityGracefulShutdown}
				}
				body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, comms), []byte{24, 198, 51, 10})
				f.publish(t, f.source, f.ctxID, body)
				api := &reactorAPIAdapter{r: f.r}
				require.NoError(t, api.ForwardUpdatesDirect([]uint64{f.id}, []netip.AddrPort{f.destination.Settings().PeerKey()}, drainTestSyncConsumer, plugin.OperatorSender()))
				lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "ForwardUpdatesDirect write")

				frames := drainTestParseFrames(t, f.conn.written())
				assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "egress tag + drain must emit exactly one 65535:0")
			})
		}
	})

	t.Run("RelayStoredRoute and egress tag 65535:0 dedup", func(t *testing.T) {
		for _, srcHasGShut := range []bool{false, true} {
			name := "source-without-gshut"
			if srcHasGShut {
				name = "source-with-gshut"
			}
			t.Run(name, func(t *testing.T) {
				f := ownershipRailNew(t, nil)
				f.r.clock = clock.RealClock{}
				f.r.setDrainScope(drainTestScopeOn())
				f.source.recvCtxID = f.ctxID
				f.destination.settings.ExportPolicy = tag65535Policy(t)
				f.destination.refreshForwardFacts()

				var comms []attribute.Community
				if srcHasGShut {
					comms = []attribute.Community{attribute.CommunityGracefulShutdown}
				}
				attrs := drainTestAttrBlock(nil, comms)
				nlriBytes := []byte{24, 198, 51, 11}
				nh := netip.MustParseAddr(drainTestNextHopIPv4).As4()
				stored := rpc.StoredRoute{
					SourcePeer:        f.source.Settings().Address.String(),
					SourcePolicyEpoch: f.source.sourcePolicyEpoch.Load(),
					Family:            family.IPv4Unicast.String(),
					AttrHex:           hex.EncodeToString(attrs),
					NLRIHex:           hex.EncodeToString(nlriBytes),
					NextHopHex:        hex.EncodeToString(nh[:]),
					MsgID:             nextMsgID(),
					NLRIFraming:       rpc.NLRIFramingPrefixOnly,
				}
				api := &reactorAPIAdapter{r: f.r}
				require.NoError(t, api.RelayStoredRoute(f.destination.Settings().Address, []rpc.StoredRoute{stored}, plugin.OperatorSender()))
				lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "RelayStoredRoute write")

				frames := drainTestParseFrames(t, f.conn.written())
				assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "RelayStoredRoute + egress tag + drain must emit exactly one 65535:0")
				gotLP, hasLP := drainTestLocalPref(t, frames[0])
				require.True(t, hasLP, "eBGP->iBGP RelayStoredRoute must set LOCAL_PREF 0")
				assert.Equal(t, uint32(0), gotLP)
			})
		}
	})

	t.Run("ordinary forwardUpdateCore with migration-AS source and egress tag", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		f.r.setDrainScope(drainTestScopeOn())
		// Source is iBGP via MigrationAS == PeerAS -> reflected to RR client iBGP destination stays untouched.
		f.source.settings.LocalAS = 65000
		f.source.settings.MigrationAS = 65001
		f.source.settings.PeerAS = 65001
		f.source.resolvedPeerAS.Store(65001)
		f.source.refreshForwardFacts()
		f.destination.settings.RouteReflectorClient = true
		f.destination.settings.LocalAddress = netip.MustParseAddr("10.0.0.254")
		f.destination.refreshForwardFacts()

		body := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), []byte{24, 198, 51, 12})
		update := f.publish(t, f.source, f.ctxID, body)
		api := &reactorAPIAdapter{r: f.r}
		srcInfo := drainTestForwardSourceInfo(f.source, true)
		require.NoError(t, api.forwardUpdateCore(update, f.id, []*Peer{f.destination}, srcInfo))
		lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "ordinary forwardUpdateCore write")
		frames := drainTestParseFrames(t, f.conn.written())
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "migration-AS iBGP source reflected to iBGP stays untouched")
		gotLP, hasLP := drainTestLocalPref(t, frames[0])
		require.True(t, hasLP)
		assert.Equal(t, uint32(100), gotLP)
	})

	t.Run("queueRecovery with egress tag 65535:0 dedup", func(t *testing.T) {
		rail := newOwedRail(t)
		other := adjOutTestOtherSource(rail.r, rail.source)
		originalOther := captureRecoveryFixtureOrigin(t, other, recoveryFixtureSession(t, other, rail.source.sendCtxID), rail.source.sendCtxID)
		attachRecoveryOwner(t, rail.r, rail.source, other)
		p := []byte{24, 198, 51, 13}
		adjOutTestForward(t, rail.destination, rail.source, p, 11)

		rail.destination.settings.ExportPolicy = tag65535Policy(t)
		rail.destination.refreshForwardFacts()
		rail.r.setDrainScope(drainTestScopeOn())

		before := len(drainTestParseFrames(t, rail.conn.written()))
		rail.forward(t, true, p)
		rail.request(t)
		rail.release <- owedSurvivorMessage(originalOther, other.sourcePolicyEpoch.Load(), p, 21)
		lowEventually(t, func() bool { return len(rail.owed()) == 0 }, "queueRecovery settled")
		frames := drainTestParseFrames(t, rail.conn.written())[before:]
		require.Len(t, frames, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "queueRecovery + egress tag + drain must emit exactly one 65535:0")
		gotLP, hasLP := drainTestLocalPref(t, frames[0])
		require.True(t, hasLP)
		assert.Equal(t, uint32(0), gotLP)
	})

	t.Run("reactorForwardRS with RS client untouched, eBGP tagged, and egress tag dedup", func(t *testing.T) {
		for _, rsClient := range []bool{true, false} {
			name := "ebgp-dest-tagged"
			if rsClient {
				name = "rs-client-untouched"
			}
			t.Run(name, func(t *testing.T) {
				f := ownershipRailNew(t, nil)
				f.r.setDrainScope(drainTestScopeOn())
				f.destination.settings.PeerAS = 65200
				f.destination.resolvedPeerAS.Store(65200)
				f.destination.settings.RSClient = rsClient
				f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
				f.destination.session.negotiated.PeerASN = 65200
				if rsClient {
					f.destination.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
				} else {
					f.destination.settings.ExportPolicy = tag65535Policy(t)
				}
				f.destination.refreshForwardFacts()

				body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 14})
				update := f.publish(t, f.source, f.ctxID, body)
				_, dispatched := reactorForwardRS(f.r, update, f.id, f.source.Settings().Address, f.source)
				require.Equal(t, 1, dispatched)
				f.flush(t)
				lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "reactorForwardRS write")

				frames := drainTestParseFrames(t, f.conn.written())
				if rsClient {
					assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "RS client must receive forwarded route untouched")
				} else {
					assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "non-RS eBGP + egress tag + drain must emit exactly one 65535:0")
				}
			})
		}
	})

	t.Run("AnnounceNLRIBatch originated", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		r.setDrainScope(drainTestScopeOn())
		ebgpDst, _, ebgpConn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "ebgp-orig", Address: netip.MustParseAddr("192.0.2.40"), LocalAS: 65000, PeerAS: 65100,
		}, ctxID)
		ibgpDst, _, ibgpConn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "ibgp-orig", Address: netip.MustParseAddr("192.0.2.41"), LocalAS: 65000, PeerAS: 65000,
		}, ctxID)
		rsDst, _, rsConn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "rs-orig", Address: netip.MustParseAddr("192.0.2.42"), LocalAS: 65000, PeerAS: 65101, RSClient: true,
		}, ctxID)
		r.mu.Lock()
		r.peers[ebgpDst.Settings().PeerKey()] = ebgpDst
		r.peers[ibgpDst.Settings().PeerKey()] = ibgpDst
		r.peers[rsDst.Settings().PeerKey()] = rsDst
		r.mu.Unlock()
		publishTestBusGraph(t, r)

		api := &reactorAPIAdapter{r: r}
		batch := adjOutBatch(drainTestPrefix100, drainTestNextHopIPv4)
		for _, dst := range []*Peer{ebgpDst, ibgpDst, rsDst} {
			sel := selector.ParseDefault(dst.Settings().Address.String())
			require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, batch, plugin.OperatorSender()))
		}
		for _, pair := range []struct {
			name   string
			conn   *recordingConn
			wantLP bool
		}{
			{"ebgp", ebgpConn, false},
			{"ibgp", ibgpConn, true},
			{"rs-client", rsConn, false},
		} {
			frames := drainTestParseFrames(t, pair.conn.written())
			require.Len(t, frames, 1, pair.name)
			assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), pair.name)
			lp, hasLP := drainTestLocalPref(t, frames[0])
			assert.Equal(t, pair.wantLP, hasLP, pair.name)
			if pair.wantLP {
				assert.Equal(t, uint32(0), lp, pair.name)
			}
		}
	})

	t.Run("config-static initial sync", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		r.setDrainScope(drainTestScopeOn())
		lp := uint32(100)
		staticRoutes := []StaticRoute{{
			Prefix:             netip.MustParsePrefix("198.51.100.0/24"),
			NextHop:            bgptypes.NewNextHopExplicit(netip.MustParseAddr(drainTestNextHopIPv4)),
			LocalPreference:    lp,
			HasLocalPreference: true,
		}}
		ebgpDst, ebgpSess, ebgpConn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "static-ebgp", Address: netip.MustParseAddr("192.0.2.43"), LocalAS: 65000, PeerAS: 65100,
			StaticRoutes: staticRoutes,
		}, ctxID)
		ibgpDst, ibgpSess, ibgpConn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "static-ibgp", Address: netip.MustParseAddr("192.0.2.44"), LocalAS: 65000, PeerAS: 65000,
			StaticRoutes: staticRoutes,
		}, ctxID)

		ebgpDst.sendStaticRoutes(ebgpSess, staticRoutes, false, message.MaxMsgLen)
		ibgpDst.sendStaticRoutes(ibgpSess, staticRoutes, false, message.MaxMsgLen)

		ebgpFrames := drainTestParseFrames(t, ebgpConn.written())
		require.Len(t, ebgpFrames, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, ebgpFrames[0]))
		_, hasLP := drainTestLocalPref(t, ebgpFrames[0])
		assert.False(t, hasLP)

		ibgpFrames := drainTestParseFrames(t, ibgpConn.written())
		require.Len(t, ibgpFrames, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, ibgpFrames[0]))
		gotLP, hasLP := drainTestLocalPref(t, ibgpFrames[0])
		require.True(t, hasLP)
		assert.Equal(t, uint32(0), gotLP)
	})

	t.Run("bgp-rib peer-up replay", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		r.setDrainScope(drainTestScopeOn())
		ibgpSrc := drainTestSourcePeer(t, r, "src-ibgp", "192.0.2.45", 65000, ctxID)
		dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "dst-ibgp", Address: netip.MustParseAddr("192.0.2.46"), LocalAS: 65000, PeerAS: 65000,
		}, ctxID)
		r.mu.Lock()
		r.peers[ibgpSrc.Settings().PeerKey()] = ibgpSrc
		r.peers[dst.Settings().PeerKey()] = dst
		r.mu.Unlock()
		publishTestBusGraph(t, r)
		sess.initialReplay.Store(7)
		dst.testInitialSync().initialSyncEOROwed.Store(true)

		api := &reactorAPIAdapter{r: r}
		sel := selector.ParseDefault(dst.Settings().Address.String())

		// Local peer-up replay -> tagged + LOCAL_PREF 0.
		localBatch := adjOutBatch(drainTestPrefix100, drainTestNextHopIPv4)
		localBatch.Replay = bgptypes.ReplayRefresh
		localBatch.SentOwnerMessage = 91
		localBatch.InitialReplay = 7
		localBatch.InitialLocal = true
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, localBatch, plugin.OperatorSender()))

		// iBGP-learned peer-up replay -> reflected untouched, keeps LOCAL_PREF.
		reflectedBatch := adjOutBatch("198.51.101.0/24", drainTestNextHopIPv4)
		reflectedBatch.Replay = bgptypes.ReplayRefresh
		reflectedBatch.SentOwnerMessage = 92
		reflectedBatch.InitialReplay = 7
		reflectedBatch.InitialLocal = false
		reflectedBatch.InitialSourcePeer = ibgpSrc.Settings().Address.String()
		reflectedBatch.InitialSourceID = uint32(ibgpSrc.SourceID())
		reflectedBatch.InitialSourceOwner = ibgpSrc.sourceOwner
		reflectedBatch.SourcePolicyEpoch = ibgpSrc.sourcePolicyEpoch.Load()
		reflectedBatch.InitialSourceMessage = 55
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, reflectedBatch, plugin.OperatorSender()))

		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 2)
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "local peer-up replay must be tagged")
		lp0, hasLP0 := drainTestLocalPref(t, frames[0])
		require.True(t, hasLP0)
		assert.Equal(t, uint32(0), lp0)

		assert.Equal(t, 0, drainTestCountGShut(t, frames[1]), "reflected iBGP peer-up replay must stay untouched")
	})

	t.Run("bgp-rib refresh replay and drain replay", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "dst-ebgp", Address: netip.MustParseAddr("192.0.2.47"), LocalAS: 65000, PeerAS: 65100,
		}, ctxID)
		r.mu.Lock()
		r.peers[dst.Settings().PeerKey()] = dst
		r.mu.Unlock()
		publishTestBusGraph(t, r)

		// Install originated route undrained to establish adjOut revision.
		api := &reactorAPIAdapter{r: r}
		sel := selector.ParseDefault(dst.Settings().Address.String())
		origBatch := adjOutBatch(drainTestPrefix100, drainTestNextHopIPv4)
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, origBatch, plugin.OperatorSender()))
		entry, ok := adjOutTestEntry(dst)
		require.True(t, ok)
		rev := entry.revision
		conn.reset()

		// Enable drain.
		r.setDrainScope(drainTestScopeOn())

		// Refresh replay -> sent tagged, counters untouched.
		refreshBatch := adjOutBatch(drainTestPrefix100, drainTestNextHopIPv4)
		refreshBatch.Replay = bgptypes.ReplayRefresh
		refreshBatch.SentOwnerMessage = rev
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, refreshBatch, plugin.OperatorSender()))
		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]))
		assert.Zero(t, dst.drainReadvertised.Load())

		// Drain replay of changed route -> sent tagged, counted re-advertised.
		conn.reset()
		entry2, ok := adjOutTestEntry(dst)
		require.True(t, ok)
		drainBatch := adjOutBatch(drainTestPrefix100, drainTestNextHopIPv4)
		drainBatch.Replay = bgptypes.ReplayDrain
		drainBatch.SentOwnerMessage = entry2.revision
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, drainBatch, plugin.OperatorSender()))
		frames = drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]))
		assert.Equal(t, uint64(1), dst.drainReadvertised.Load())

		// Drain replay of route whose input already holds 65535:0 -> withheld & counted.
		conn.reset()
		entry3, ok := adjOutTestEntry(dst)
		require.True(t, ok)
		alreadyBody := drainTestIPv4Body(nil, drainTestAttrBlock(nil, []attribute.Community{attribute.CommunityGracefulShutdown}), []byte{24, 198, 51, 100})
		item := &fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: entry3.revision}
		require.NoError(t, drainTestWriteWithItem(t, sess, item, map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()}, alreadyBody))
		assert.Empty(t, drainTestParseFrames(t, conn.written()))
		assert.Equal(t, uint64(1), dst.drainWithheld.Load())
	})

	t.Run("bgp-rs withdrawal passed through untagged", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		f.r.setDrainScope(drainTestScopeOn())
		p := []byte{24, 198, 51, 99}
		adjOutTestForward(t, f.destination, f.source, p, 10)
		f.conn.reset()

		wdBody := ownershipRailBody(family.IPv4Unicast, true, p, 0)
		update := f.publish(t, f.source, f.ctxID, wdBody)
		_, dispatched := reactorForwardRS(f.r, update, f.id, f.source.Settings().Address, f.source)
		require.Equal(t, 1, dispatched)
		f.flush(t)
		lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "withdrawal write")
		frames := drainTestParseFrames(t, f.conn.written())
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "withdrawal must never carry COMMUNITIES")
		_, hasLP := drainTestLocalPref(t, frames[0])
		assert.False(t, hasLP, "withdrawal must never carry LOCAL_PREF")
	})

	t.Run("forward item with no source is provenance none", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		r.setDrainScope(drainTestScopeOn())
		dst, sess, _ := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "no-src-ebgp", Address: netip.MustParseAddr("192.0.2.48"), LocalAS: 65000, PeerAS: 65100,
		}, ctxID)
		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 88})
		item := &fwdItem{peer: dst, session: sess, originated: false, authority: adjOutForwarded, receivedPeer: nil}

		sess.writeMu.Lock()
		sess.sentForward = item
		ownership, err := sess.beginAdjOut(false)
		require.NoError(t, err)
		prov := sess.drainProvenance(ownership, body)
		ownership.release()
		sess.sentForward = nil
		sess.writeMu.Unlock()
		assert.Equal(t, drainverdict.ProvenanceNone, prov, "forward item with nil source must resolve to ProvenanceNone")
	})
}

// TestBGPDrainWriteIdleIsOneLoad verifies that an undrained UPDATE write loads
// the drain scope once, takes no pool buffer, writes U byte-for-byte unchanged,
// and incurs zero extra allocations per write (drained or undrained) beyond
// the sent event's existing copy.
//
// The drained-versus-undrained writeUpdateBody comparisons run in their own
// subtests through assertDrainedWriteAddsNoAllocs, which compares only without
// -race (drain_alloc_norace_test.go) and skips under it
// (drain_alloc_race_test.go). Every writeUpdateBody, drained or undrained,
// takes an adjOutWrite from adjOutWritePool, a sync.Pool whose New allocates
// the struct and ten maps; under -race sync.Pool drops a quarter of puts at
// random, so the floored AllocsPerRun samples of either side flip at random
// and the difference is the detector's. Every other assertion, wire content
// included, runs in both.
//
// VALIDATES: I-9, ai/rules/performance.md — zero hot-path allocation and zero
// pool-buffer traffic when undrained; zero heap allocation for drained rewrite
// when pooled buffers are warm.
// PREVENTS: Hot-path regressions that allocate or copy on every UPDATE when
// drain is idle.
func TestBGPDrainWriteIdleIsOneLoad(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000})
	src := drainTestSourcePeer(t, r, "idle-src", drainTestSourceEBGP, 65001, ctxID)
	dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name: "idle-ebgp", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
	}, ctxID)
	body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 1})

	// Seed source-owned route so repeated forwarded writes update the existing
	// adjOut entry in place without allocating a new table entry or signature.
	fwd := &fwdItem{
		peer: dst, session: sess, authority: adjOutForwarded,
		receivedPeer: src, receivedGeneration: src.forwardGeneration.Load(),
		sourcePolicyEpoch: src.sourcePolicyEpoch.Load(),
	}
	require.NoError(t, drainTestWriteWithItem(t, sess, fwd, nil, body))

	// Undrained: zero pool buffer held delta, byte-for-byte unchanged, 0 allocs.
	conn.reset()
	_, inUseBefore := bufMuxStd.Stats()
	require.NoError(t, drainTestWriteWithItem(t, sess, fwd, nil, body))
	_, inUseAfter := bufMuxStd.Stats()
	assert.Equal(t, inUseBefore, inUseAfter, "undrained write must retain no pool buffer")
	frames := drainTestParseFrames(t, conn.written())
	require.Len(t, frames, 1)
	assert.Equal(t, body, frames[0], "undrained write must emit U byte-for-byte unchanged")

	// Use counting discard writer so recordingConn buffer growth does not count as
	// writeUpdateBody allocs while proving every iteration actually emits wire bytes.
	discard := &drainDiscardWriter{}
	sess.bufWriter = bufio.NewWriterSize(discard, 4096)

	// Idle drain check itself performs strictly 0 allocations (one atomic load + compare).
	idleCheckAllocs := minAllocsPerRun(func() {
		sc := sess.loadDrainScope()
		if sc.Router {
			t.Fatal("expected Router=false when undrained")
		}
		if !sc.EqualsReplaced() {
			t.Fatal("expected EqualsReplaced when undrained")
		}
	})
	assert.Equal(t, float64(0), idleCheckAllocs, "undrained scope load and active check must perform 0 heap allocations")

	// Drained verdict + rewrite pipeline itself performs strictly 0 allocations into a caller buffer.
	var rewriteBuf [message.MaxMsgLen]byte
	drainedScope := drainTestScopeOn()
	verdictRewriteAllocs := minAllocsPerRun(func() {
		reachable, ok := drainverdict.HasReachableNLRI(body)
		if !ok {
			t.Fatal("expected parseable UPDATE")
		}
		if !reachable {
			t.Fatal("expected reachable NLRI")
		}
		act := drainverdict.Judge(drainverdict.ProvenanceEBGP, drainverdict.DestEBGP, false, drainedScope)
		if _, gOK := drainverdict.Growth(body, act); !gOK {
			t.Fatal("expected valid growth")
		}
		if _, chOK := drainverdict.EvalChange(body, act); !chOK {
			t.Fatal("expected valid change evaluation")
		}
		if _, _, rwOK := drainverdict.Rewrite(rewriteBuf[:], body, act); !rwOK {
			t.Fatal("expected rewrite success")
		}
	})
	assert.Equal(t, float64(0), verdictRewriteAllocs, "drained verdict and rewrite pipeline must perform 0 heap allocations")

	// Forwarded write: warm undrained path, then compare undrained vs drained
	// allocations while asserting every iteration emitted wire bytes.
	for range 3 {
		sess.writeMu.Lock()
		sess.sentForward = fwd
		_, _ = sess.writeUpdateBody(body, false)
		_ = sess.flushWrites()
		sess.sentForward = nil
		sess.writeMu.Unlock()
	}
	discard.reset()
	undrainedFwdAllocs := minAllocsPerRun(func() {
		sess.writeMu.Lock()
		sess.sentForward = fwd
		_, _ = sess.writeUpdateBody(body, false)
		_ = sess.flushWrites()
		sess.sentForward = nil
		sess.writeMu.Unlock()
	})
	require.GreaterOrEqual(t, discard.writes, 300, "undrained forwarded pass must emit wire bytes on every run")
	undrainedFwdBytesPerWrite := discard.bytes / discard.writes

	// Originated write: warm undrained path, then compare undrained vs drained
	// allocations while asserting every iteration emitted wire bytes.
	orig := &fwdItem{peer: dst, session: sess, originated: true}
	clearAdjOut := func() {
		dst.adjOut.mu.Lock()
		dst.adjOut.clearRoutes()
		dst.adjOut.mu.Unlock()
	}
	for range 3 {
		clearAdjOut()
		sess.writeMu.Lock()
		sess.sentForward = orig
		_, _ = sess.writeUpdateBody(body, false)
		_ = sess.flushWrites()
		sess.sentForward = nil
		sess.writeMu.Unlock()
	}
	discard.reset()
	undrainedOrigAllocs := minAllocsPerRun(func() {
		clearAdjOut()
		sess.writeMu.Lock()
		sess.sentForward = orig
		_, _ = sess.writeUpdateBody(body, false)
		_ = sess.flushWrites()
		sess.sentForward = nil
		sess.writeMu.Unlock()
	})
	require.GreaterOrEqual(t, discard.writes, 300, "undrained originated pass must emit wire bytes on every run")
	undrainedOrigBytesPerWrite := discard.bytes / discard.writes

	// Warm drained pooled buffer, then measure drained forwarded and originated allocations.
	r.setDrainScope(drainedScope)
	clearAdjOut()
	for range 3 {
		sess.writeMu.Lock()
		sess.sentForward = fwd
		_, _ = sess.writeUpdateBody(body, false)
		_ = sess.flushWrites()
		sess.sentForward = nil
		sess.writeMu.Unlock()
	}
	discard.reset()
	drainedFwdAllocs := minAllocsPerRun(func() {
		sess.writeMu.Lock()
		sess.sentForward = fwd
		_, _ = sess.writeUpdateBody(body, false)
		_ = sess.flushWrites()
		sess.sentForward = nil
		sess.writeMu.Unlock()
	})
	require.GreaterOrEqual(t, discard.writes, 300, "drained forwarded pass must emit wire bytes on every run")
	assert.Greater(t, discard.bytes/discard.writes, undrainedFwdBytesPerWrite, "drained forwarded writes must carry the added 65535:0 community")
	t.Run("forwarded-allocs", func(t *testing.T) {
		assertDrainedWriteAddsNoAllocs(t, drainedFwdAllocs, undrainedFwdAllocs, "drained forwarded writeUpdateBody must add 0 extra heap allocations over undrained")
	})

	for range 3 {
		clearAdjOut()
		sess.writeMu.Lock()
		sess.sentForward = orig
		_, _ = sess.writeUpdateBody(body, false)
		_ = sess.flushWrites()
		sess.sentForward = nil
		sess.writeMu.Unlock()
	}
	discard.reset()
	drainedOrigAllocs := minAllocsPerRun(func() {
		clearAdjOut()
		sess.writeMu.Lock()
		sess.sentForward = orig
		_, _ = sess.writeUpdateBody(body, false)
		_ = sess.flushWrites()
		sess.sentForward = nil
		sess.writeMu.Unlock()
	})
	require.GreaterOrEqual(t, discard.writes, 300, "drained originated pass must emit wire bytes on every run")
	assert.Greater(t, discard.bytes/discard.writes, undrainedOrigBytesPerWrite, "drained originated writes must carry the added 65535:0 community")
	t.Run("originated-allocs", func(t *testing.T) {
		assertDrainedWriteAddsNoAllocs(t, drainedOrigAllocs, undrainedOrigAllocs, "drained originated writeUpdateBody must add 0 extra heap allocations over undrained")
	})
}

// minAllocsPerRun returns the minimum of 3 testing.AllocsPerRun samples.
// testing.AllocsPerRun reads process-wide MemStats.Mallocs across all
// goroutines, so a single sample can include a one-shot background allocation
// from an earlier test in the same binary; any genuine per-call allocation
// appears in all 3 samples.
func minAllocsPerRun(fn func()) float64 {
	const runs = 100
	best := testing.AllocsPerRun(runs, fn)
	for range 2 {
		if sample := testing.AllocsPerRun(runs, fn); sample < best {
			best = sample
		}
	}
	return best
}

type drainDiscardWriter struct {
	writes int
	bytes  int
}

func (w *drainDiscardWriter) Write(p []byte) (int, error) {
	w.writes++
	w.bytes += len(p)
	return len(p), nil
}

func (w *drainDiscardWriter) reset() {
	w.writes = 0
	w.bytes = 0
}

// BenchmarkBGPDrainWriteIdle benchmarks Session.writeUpdateBody under undrained
// and drained scopes to confirm zero heap allocations per write.
func BenchmarkBGPDrainWriteIdle(b *testing.B) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	if err != nil {
		b.Fatal(err)
	}
	r := New(&Config{LocalAS: 65000})
	settings := &PeerSettings{
		Name:       "bench-ebgp",
		Address:    netip.MustParseAddr(drainTestPeerEBGPAddr),
		LocalAS:    65000,
		PeerAS:     65100,
		Connection: ConnectionBoth,
		RouterID:   0x01020304,
	}
	peer := NewPeer(settings)
	peer.SetReactor(r)
	peer.resolvedPeerAS.Store(65100)
	peer.state.Store(int32(PeerStateEstablished))
	peer.negotiated.Store(&NegotiatedCapabilities{
		families: map[family.Family]bool{family.IPv4Unicast: true},
	})
	sess := NewSession(settings)
	sess.doctorPeer = peer
	sess.adjOut = &peer.adjOut
	sess.setSendCtxID(ctxID)
	sess.negotiated = forwardFixtureNegotiation(peer)
	sess.negotiated.PeerASN = 65100
	sess.bufWriter = bufio.NewWriterSize(&drainDiscardWriter{}, 4096)
	peer.establishedSession.Store(sess)

	body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 1})
	item := &fwdItem{peer: peer, session: sess, originated: true}

	for _, drained := range []bool{false, true} {
		name := "undrained"
		if drained {
			name = "drained"
			r.setDrainScope(drainTestScopeOn())
		} else {
			r.setDrainScope(drainverdict.Scope{})
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				peer.adjOut.mu.Lock()
				peer.adjOut.clearRoutes()
				peer.adjOut.mu.Unlock()
				sess.writeMu.Lock()
				sess.sentForward = item
				_, writeErr := sess.writeUpdateBody(body, false)
				if writeErr == nil {
					writeErr = sess.flushWrites()
				}
				sess.sentForward = nil
				sess.writeMu.Unlock()
				if writeErr != nil {
					b.Fatal(writeErr)
				}
			}
		})
	}
}

// TestBGPDrainWriteTimeScope verifies write-time scope evaluation across the
// forward worker and tryDirectWriteNoFlush, undrain reversion to U, and the
// sent-event contract carrying U's attributes in UndrainedAttrs while keeping
// the wire body drained for BMP/MRT.
//
// VALIDATES: AC-27 (b), A-16 — scope is loaded at write time inside writeMu,
// never at queue time; sent events carry UndrainedAttrs = U while wire body is
// f(U).
// PREVENTS: In-flight queued items going out untagged after drain starts, or
// going out tagged after undrain, or BMP/MRT seeing undrained bytes instead of
// wire bytes.
func TestBGPDrainWriteTimeScope(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	t.Run("forward worker item queued before flag goes out tagged after flag", func(t *testing.T) {
		gate := ownershipRailNewGate()
		f := ownershipRailNew(t, gate)
		gate.armed.Store(true)

		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 20})
		f.publish(t, f.source, f.ctxID, body)
		api := &reactorAPIAdapter{r: f.r}
		require.NoError(t, api.ForwardUpdatesDirect([]uint64{f.id}, []netip.AddrPort{f.destination.Settings().PeerKey()}, drainTestSyncConsumer, plugin.OperatorSender()))

		select {
		case <-gate.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("forward worker did not reach gate")
		}
		// Item is already queued on the worker BEFORE drain flag is set.
		f.r.setDrainScope(drainTestScopeOn())
		gate.release()

		lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "held forward written after flag")
		frames := drainTestParseFrames(t, f.conn.written())
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "item queued before flag must be tagged at write time")
		gotLP, hasLP := drainTestLocalPref(t, frames[0])
		require.True(t, hasLP)
		assert.Equal(t, uint32(0), gotLP)
	})

	t.Run("tryDirectWriteNoFlush item built before flag goes out tagged after flag", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		src := drainTestSourcePeer(t, r, "src-direct", drainTestSourceEBGP, 65001, ctxID)
		dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "dst-direct", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
		}, ctxID)
		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 21})

		// Build fwdItem BEFORE drain flag is set.
		item := &fwdItem{
			peer: dst, session: sess, authority: adjOutForwarded,
			receivedPeer: src, receivedGeneration: src.forwardGeneration.Load(),
			sourcePolicyEpoch: src.sourcePolicyEpoch.Load(),
			rawBodies:         [][]byte{body},
		}

		// Set drain flag AFTER item is built, BEFORE tryDirectWriteNoFlush writes it.
		r.setDrainScope(drainTestScopeOn())
		handled, delivered, writtenSess := tryDirectWriteNoFlush(item)
		require.True(t, handled)
		require.True(t, delivered)
		require.Same(t, sess, writtenSess)
		sess.writeMu.Lock()
		require.NoError(t, sess.flushWrites())
		sess.writeMu.Unlock()

		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]))
	})

	t.Run("forward worker item queued before undrain goes out as U after undrain", func(t *testing.T) {
		gate := ownershipRailNewGate()
		f := ownershipRailNew(t, gate)
		f.r.setDrainScope(drainTestScopeOn())
		gate.armed.Store(true)

		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 22})
		f.publish(t, f.source, f.ctxID, body)
		api := &reactorAPIAdapter{r: f.r}
		require.NoError(t, api.ForwardUpdatesDirect([]uint64{f.id}, []netip.AddrPort{f.destination.Settings().PeerKey()}, drainTestSyncConsumer, plugin.OperatorSender()))

		select {
		case <-gate.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("forward worker did not reach gate")
		}
		// Undrain BEFORE write executes.
		f.r.setDrainScope(drainTestScopeOffAfterOn())
		gate.release()

		lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "held forward written after undrain")
		frames := drainTestParseFrames(t, f.conn.written())
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "item written after undrain must go out without 65535:0")
	})

	t.Run("sent event carries U attributes in UndrainedAttrs and drained wire body unchanged", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		r.setDrainScope(drainTestScopeOn())
		dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "sent-event-ibgp", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000,
		}, ctxID)

		lp100 := uint32(100)
		uAttrs := drainTestAttrBlock(&lp100, nil)
		uBody := drainTestIPv4Body(nil, uAttrs, []byte{24, 198, 51, 23})

		var gotWireBody []byte
		var gotUndrainedAttrs []byte
		sess.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, rawBytes []byte, wu *wireu.WireUpdate, _ bgpctx.ContextID, _ rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
			gotWireBody = append([]byte(nil), rawBytes...)
			if wu != nil && wu.SentOrigin() != nil {
				gotUndrainedAttrs = append([]byte(nil), wu.SentOrigin().UndrainedAttrs...)
			}
			return false
		}

		item := &fwdItem{peer: dst, session: sess, originated: true}
		require.NoError(t, drainTestWriteWithItem(t, sess, item, nil, uBody))

		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, frames[0], gotWireBody, "sent event wire body must equal drained wire bytes (for BMP/MRT)")
		assert.Equal(t, 1, drainTestCountGShut(t, gotWireBody))
		gotLP, hasLP := drainTestLocalPref(t, gotWireBody)
		require.True(t, hasLP)
		assert.Equal(t, uint32(0), gotLP)

		assert.Equal(t, uAttrs, gotUndrainedAttrs, "sent event UndrainedAttrs must equal U's original attributes")
		_, _, _, hasComm := attribute.AttrFind(gotUndrainedAttrs, attribute.AttrCommunity)
		assert.False(t, hasComm, "UndrainedAttrs must not contain drain-added 65535:0")
	})
}

// TestBGPDrainGrowthNearMaxSplits verifies A-19 near-maximum splitting across
// all producer shapes (bucketed forward, tryDirectWriteNoFlush, gated write,
// writeOrdinaryUpdateBody chunk in writeBuf) for IPv4 and MP_REACH, exact
// growth thresholds (0, 4, 5, 7), untouched/already-tagged unsplit at full max,
// and all refusal isolation cases (ErrNLRITooLarge, ErrAttributesTooLarge,
// ErrMPOverheadTooLarge, highLen > 0, no-oversized-NLRI fallback, ErrNLRIMalformed).
//
// VALIDATES: A-19, redesign rounds 1-4 — zero deadlocks, chunks <= 4096 carrying
// 65535:0 and exact f(chunkU), sent event UndrainedAttrs per chunk, exact
// boundary split/unsplit, and per-NLRI / per-section refusal isolation.
// PREVENTS: Deadlocking on adjOut.mu during split, corrupting chunks 2..n by
// reading U from writeBuf, duplicating emitted withdrawals on refusal, or
// sending fitting NLRIs/sections untagged after an oversized NLRI or MP refusal.
func TestBGPDrainGrowthNearMaxSplits(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	nh6 := netip.MustParseAddr(drainTestNextHopIPv6)

	buildNearMaxIPv4 := func(targetTotal int, attrs []byte) []byte {
		// header(19) + wdLen(2) + attrLen(2) + attrs + nlri == targetTotal.
		nlriBudget := targetTotal - message.HeaderLen - 4 - len(attrs)
		require.GreaterOrEqual(t, nlriBudget, 8)
		var nlri []byte
		idx := 0
		for len(nlri)+4 <= nlriBudget {
			nlri = append(nlri, 24, 10, byte(idx>>8), byte(idx))
			idx++
		}
		rem := nlriBudget - len(nlri)
		switch rem {
		case 1:
			nlri = append(nlri, 0) // /0 = 1 byte
		case 2:
			nlri = append(nlri, 8, 199) // /8 = 2 bytes
		case 3:
			nlri = append(nlri, 16, 198, 18) // /16 = 3 bytes
		}
		body := drainTestIPv4Body(nil, attrs, nlri)
		require.Equal(t, targetTotal, message.HeaderLen+len(body))
		return body
	}

	buildNearMaxMPReach := func(targetTotal int, baseAttrs []byte) []byte {
		// header(19) + 4 + mpAttrHdr(4, extlen) + mpPrefix(21) + mpNLRI + baseAttrs == targetTotal.
		mpPrefixLen := 21
		nlriBudget := targetTotal - message.HeaderLen - 4 - 4 - mpPrefixLen - len(baseAttrs)
		require.GreaterOrEqual(t, nlriBudget, 18)
		var mpNLRI []byte
		idx := 0
		for len(mpNLRI)+9 <= nlriBudget {
			mpNLRI = append(mpNLRI, 64, 0x20, 0x01, 0x0d, 0xb8, byte(idx>>8), byte(idx), 0, 0)
			idx++
		}
		rem := nlriBudget - len(mpNLRI)
		if rem > 0 {
			// Prefix of exact wire length rem: 1 length byte + (rem-1) prefix bytes.
			bits := byte((rem - 1) * 8)
			p := make([]byte, rem)
			p[0] = bits
			if rem > 1 {
				p[1] = 0x2a
			}
			mpNLRI = append(mpNLRI, p...)
		}
		body := drainTestMPReachBody(nh6, mpNLRI, baseAttrs, nil)
		require.Equal(t, targetTotal, message.HeaderLen+len(body))
		return body
	}

	assertChunksValid := func(t *testing.T, r *Reactor, dst *Peer, sess *Session, conn *recordingConn, sentU [][]byte, origNLRI []byte, isMP bool) {
		t.Helper()
		frames := drainTestParseFrames(t, conn.written())
		require.GreaterOrEqual(t, len(frames), 2, "must split into at least 2 chunks")
		require.Len(t, sentU, len(frames), "one sent event per emitted chunk")

		var reassembled []byte
		for i, frame := range frames {
			assert.LessOrEqual(t, message.HeaderLen+len(frame), message.MaxMsgLen, "chunk %d exceeds 4096", i)
			assert.Equal(t, 1, drainTestCountGShut(t, frame), "chunk %d must carry 65535:0", i)

			// Verify chunk wire body is byte-for-byte f(chunkU) where chunkU uses sentU[i].
			sec, parseErr := wire.ParseUpdateSections(frame)
			require.NoError(t, parseErr)
			chunkU := drainTestIPv4Body(sec.Withdrawn(frame), sentU[i], sec.NLRI(frame))
			_, _, _, hasGShutInU := attribute.AttrFind(sentU[i], attribute.AttrCommunity)
			assert.False(t, hasGShutInU, "chunk %d sent event UndrainedAttrs must not hold drain-added 65535:0", i)

			g, gOK := drainverdict.Growth(chunkU, drainverdict.ActionTag)
			require.True(t, gOK)
			wantDrained := make([]byte, len(chunkU)+g)
			n, _, rwOK := drainverdict.Rewrite(wantDrained, chunkU, drainverdict.ActionTag)
			require.True(t, rwOK)
			assert.Equal(t, wantDrained[:n], frame, "chunk %d must be byte-for-byte f(chunkU)", i)

			// Re-sending chunkU under undrained scope emits chunkU byte-for-byte.
			savedScope := r.DrainScope()
			r.setDrainScope(drainverdict.Scope{})
			dst.adjOut.mu.Lock()
			dst.adjOut.clearRoutes()
			dst.adjOut.mu.Unlock()
			reConn := &recordingConn{}
			origBW := sess.bufWriter
			sess.bufWriter = bufio.NewWriterSize(reConn, 4096)
			require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, chunkU))
			sess.bufWriter = origBW
			r.setDrainScope(savedScope)
			reFrames := drainTestParseFrames(t, reConn.written())
			require.Len(t, reFrames, 1)
			assert.Equal(t, chunkU, reFrames[0], "chunk %d re-sent undrained must equal chunkU byte-for-byte", i)

			if isMP {
				_, _, mpVal, found := attribute.AttrFind(sec.Attrs(frame), attribute.AttrMPReachNLRI)
				require.True(t, found)
				reassembled = append(reassembled, mpVal[21:]...)
			} else {
				reassembled = append(reassembled, sec.NLRI(frame)...)
			}
		}
		assert.Equal(t, origNLRI, reassembled, "all NLRIs must be preserved across chunks in order")
	}

	t.Run("producer paths IPv4 and MP_REACH split without deadlock", func(t *testing.T) {
		producers := []string{"bucketed-forward", "tryDirectWriteNoFlush", "writeUpdateGated", "writeOrdinaryUpdateBody-in-writeBuf"}
		for _, prod := range producers {
			for _, isMP := range []bool{false, true} {
				famName := "ipv4"
				if isMP {
					famName = "mp-reach"
				}
				t.Run(prod+"/"+famName, func(t *testing.T) {
					r := New(&Config{LocalAS: 65000})
					r.setDrainScope(drainTestScopeOn())
					src := drainTestSourcePeer(t, r, "src-split", drainTestSourceEBGP, 65001, ctxID)
					dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
						Name: "dst-split", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
					}, ctxID)

					var sentU [][]byte
					sess.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, _ []byte, wu *wireu.WireUpdate, _ bgpctx.ContextID, _ rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
						if wu != nil && wu.SentOrigin() != nil && len(wu.SentOrigin().UndrainedAttrs) > 0 {
							sentU = append(sentU, append([]byte(nil), wu.SentOrigin().UndrainedAttrs...))
						}
						return false
					}

					var body []byte
					var origNLRI []byte
					if isMP {
						baseAttrs := drainTestAttrBlockNoNH()
						body = buildNearMaxMPReach(message.MaxMsgLen, baseAttrs)
						sec, parseErr := wire.ParseUpdateSections(body)
						require.NoError(t, parseErr)
						_, _, mpVal, _ := attribute.AttrFind(sec.Attrs(body), attribute.AttrMPReachNLRI)
						origNLRI = append([]byte(nil), mpVal[21:]...)
					} else {
						attrs := drainTestAttrBlock(nil, nil)
						body = buildNearMaxIPv4(message.MaxMsgLen, attrs)
						sec, parseErr := wire.ParseUpdateSections(body)
						require.NoError(t, parseErr)
						origNLRI = append([]byte(nil), sec.NLRI(body)...)
					}

					done := make(chan error, 1)
					go func() {
						switch prod {
						case "bucketed-forward":
							if !isMP {
								// Pack via real fwdBucketMerge to fwdBucketMaxBodySize(false).
								sec, _ := wire.ParseUpdateSections(body)
								attrs := sec.Attrs(body)
								nlri := sec.NLRI(body)
								var items []fwdItem
								for off := 0; off < len(nlri); {
									bits := int(nlri[off])
									nLen := 1 + (bits+7)/8
									single := drainTestIPv4Body(nil, attrs, nlri[off:off+nLen])
									items = append(items, fwdItem{peer: dst, receivedPeer: src, rawBodies: [][]byte{single}})
									off += nLen
								}
								merged := fwdBucketMerge(items, fwdBucketMaxBodySize(false))
								var writeErr error
								for i := range merged {
									if len(merged[i].rawBodies) == 0 {
										continue
									}
									item := &fwdItem{
										peer: dst, session: sess, authority: adjOutForwarded,
										receivedPeer: src, receivedGeneration: src.forwardGeneration.Load(),
										sourcePolicyEpoch: src.sourcePolicyEpoch.Load(),
									}
									writeErr = drainTestWriteWithItem(t, sess, item, nil, merged[i].rawBodies[0])
									if writeErr != nil {
										break
									}
								}
								done <- writeErr
								return
							}
							item := &fwdItem{
								peer: dst, session: sess, authority: adjOutForwarded,
								receivedPeer: src, receivedGeneration: src.forwardGeneration.Load(),
								sourcePolicyEpoch: src.sourcePolicyEpoch.Load(),
							}
							done <- drainTestWriteWithItem(t, sess, item, nil, body)
						case "tryDirectWriteNoFlush":
							item := &fwdItem{
								peer: dst, session: sess, authority: adjOutForwarded,
								receivedPeer: src, receivedGeneration: src.forwardGeneration.Load(),
								sourcePolicyEpoch: src.sourcePolicyEpoch.Load(),
								rawBodies:         [][]byte{body},
							}
							handled, delivered, _ := tryDirectWriteNoFlush(item)
							if !handled {
								done <- errors.New("tryDirectWriteNoFlush did not handle item")
								return
							}
							if !delivered {
								done <- errors.New("tryDirectWriteNoFlush did not deliver item")
								return
							}
							sess.writeMu.Lock()
							flushErr := sess.flushWrites()
							sess.writeMu.Unlock()
							done <- flushErr
						case "writeUpdateGated":
							sec, _ := wire.ParseUpdateSections(body)
							u := &message.Update{WithdrawnRoutes: sec.Withdrawn(body), PathAttributes: sec.Attrs(body), NLRI: sec.NLRI(body)}
							sess.writeMu.Lock()
							sess.sentForward = &fwdItem{peer: dst, session: sess, originated: true}
							wErr := sess.writeUpdateGated(u, false)
							if wErr == nil {
								wErr = sess.flushWrites()
							}
							sess.sentForward = nil
							sess.writeMu.Unlock()
							done <- wErr
						case "writeOrdinaryUpdateBody-in-writeBuf":
							// Force writeOrdinaryUpdateBody's emit callback to place U in s.writeBuf
							// and call writeRawUpdateBody(s.writeBuf.Buffer()[HeaderLen:n]).
							sess.writeMu.Lock()
							sess.sentForward = &fwdItem{peer: dst, session: sess, originated: true}
							// Overridden=true with non-MP-first or stripAIGP forces splitter emit into writeBuf.
							copy(sess.writeBuf.Buffer()[message.HeaderLen:], body)
							inBuf := sess.writeBuf.Buffer()[message.HeaderLen : message.HeaderLen+len(body)]
							wErr := sess.writeOrdinaryUpdateBody(inBuf, true, false)
							if wErr == nil {
								wErr = sess.flushWrites()
							}
							sess.sentForward = nil
							sess.writeMu.Unlock()
							done <- wErr
						}
					}()

					select {
					case runErr := <-done:
						require.NoError(t, runErr)
					case <-time.After(5 * time.Second):
						t.Fatal("near-maximum split deadlocked")
					}

					assertChunksValid(t, r, dst, sess, conn, sentU, origNLRI, isMP)
				})
			}
		}
	})

	t.Run("exact growth thresholds 0, 4, 5, 7 and untouched/already-tagged unsplit", func(t *testing.T) {
		lp100 := uint32(100)
		// 63 communities = 252 bytes; adding 65535:0 crosses 255 -> 256 bytes (extlen: growth = 5).
		comms63 := make([]attribute.Community, 63)
		for i := range comms63 {
			comms63[i] = attribute.Community(0x00640001 + uint32(i))
		}

		cases := []struct {
			name        string
			peerAS      uint32
			rsClient    bool
			fromIBGP    bool
			attrs       []byte
			growth      int
			expectSplit bool
			totalLen    int
			wantGShut   int
		}{
			{"untouched-reflected-at-4096", 65000, false, true, drainTestAttrBlock(&lp100, nil), 0, false, message.MaxMsgLen, 0},
			{"untouched-rs-client-at-4096", 65100, true, false, drainTestAttrBlock(nil, nil), 0, false, message.MaxMsgLen, 0},
			{"already-has-65535:0-at-4096", 65100, false, false, drainTestAttrBlock(nil, []attribute.Community{attribute.CommunityGracefulShutdown}), 0, false, message.MaxMsgLen, 1},
			{"g=4-at-max-4-unsplit", 65100, false, false, drainTestAttrBlock(nil, []attribute.Community{0x00640001}), 4, false, message.MaxMsgLen - 4, 1},
			{"g=4-at-max-3-split", 65100, false, false, drainTestAttrBlock(nil, []attribute.Community{0x00640001}), 4, true, message.MaxMsgLen - 3, 1},
			{"g=5-at-max-5-unsplit", 65100, false, false, drainTestAttrBlock(nil, comms63), 5, false, message.MaxMsgLen - 5, 1},
			{"g=5-at-max-4-split", 65100, false, false, drainTestAttrBlock(nil, comms63), 5, true, message.MaxMsgLen - 4, 1},
			{"g=7-create-comm-at-max-7-unsplit", 65100, false, false, drainTestAttrBlock(nil, nil), 7, false, message.MaxMsgLen - 7, 1},
			{"g=7-create-comm-at-max-6-split", 65100, false, false, drainTestAttrBlock(nil, nil), 7, true, message.MaxMsgLen - 6, 1},
			{"ibgp-lp-replaced-g=0-at-4096-unsplit", 65000, false, false, drainTestAttrBlock(&lp100, []attribute.Community{attribute.CommunityGracefulShutdown}), 0, false, message.MaxMsgLen, 1},
			{"ibgp-lp-created-g=7-at-max-7-unsplit", 65000, false, false, drainTestAttrBlock(nil, []attribute.Community{attribute.CommunityGracefulShutdown}), 7, false, message.MaxMsgLen - 7, 1},
			{"ibgp-lp-created-g=7-at-max-6-split", 65000, false, false, drainTestAttrBlock(nil, []attribute.Community{attribute.CommunityGracefulShutdown}), 7, true, message.MaxMsgLen - 6, 1},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				r := New(&Config{LocalAS: 65000})
				r.setDrainScope(drainTestScopeOn())
				srcAS := uint32(65001)
				if tc.fromIBGP {
					srcAS = 65000
				}
				src := drainTestSourcePeer(t, r, "src-g", drainTestSourceEBGP, srcAS, ctxID)
				dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
					Name: tc.name, Address: netip.MustParseAddr(drainTestPeerEBGPAddr),
					LocalAS: 65000, PeerAS: tc.peerAS, RSClient: tc.rsClient,
				}, ctxID)
				body := buildNearMaxIPv4(tc.totalLen, tc.attrs)
				item := &fwdItem{
					peer: dst, session: sess, authority: adjOutForwarded,
					receivedPeer: src, receivedGeneration: src.forwardGeneration.Load(),
					sourcePolicyEpoch: src.sourcePolicyEpoch.Load(),
				}
				since := time.Now()
				require.NoError(t, drainTestWriteWithItem(t, sess, item, nil, body))

				frames := drainTestParseFrames(t, conn.written())
				if tc.expectSplit {
					require.GreaterOrEqual(t, len(frames), 2, "expected split")
				} else {
					require.Len(t, frames, 1, "expected unsplit")
				}
				for _, frame := range frames {
					assert.LessOrEqual(t, message.HeaderLen+len(frame), message.MaxMsgLen)
					assert.Equal(t, tc.wantGShut, drainTestCountGShut(t, frame))
				}
				assert.Zero(t, dst.drainSentUntagged.Load())
				assert.Empty(t, drainTestRecentLogsSince(since, drainTestNoRoomSubstr))
			})
		}
	})

	t.Run("refusal ErrAttributesTooLarge nothing emitted", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		r.setDrainScope(drainTestScopeOn())
		dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "attr-too-large", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
		}, ctxID)
		// g = 7 -> maxSize = 4089. overhead(23) + attrLen(4069) = 4092 > 4089 -> ErrAttributesTooLarge before any emit.
		// U total = 23 + 4069 + 4 = 4096 (fits U).
		base := drainTestAttrBlock(nil, nil)
		pad := drainTestPaddingAttr(4069 - len(base))
		attrs := slices.Concat(base, pad)
		body := drainTestIPv4Body(nil, attrs, []byte{24, 198, 51, 1})
		require.Equal(t, message.MaxMsgLen, message.HeaderLen+len(body))

		since := time.Now()
		item := &fwdItem{peer: dst, session: sess, originated: true}
		require.NoError(t, drainTestWriteWithItem(t, sess, item, map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()}, body))

		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, body, frames[0], "must be written unchanged")
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]))
		assert.Equal(t, uint64(1), dst.drainSentUntagged.Load())
		assert.Zero(t, dst.drainReadvertised.Load(), "sent-untagged must not increment drainReadvertised")
		assert.NotEmpty(t, drainTestRecentLogsSince(since, drainTestNoRoomSubstr))
	})

	t.Run("refusal ErrAttributesTooLarge after IPv4 withdrawn chunks on IPv4 and MP paths", func(t *testing.T) {
		for _, isMP := range []bool{false, true} {
			name := "ipv4-path"
			if isMP {
				name = "mp-path"
			}
			t.Run(name, func(t *testing.T) {
				r := New(&Config{LocalAS: 65000})
				r.setDrainScope(drainTestScopeOn())
				dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
					Name: "wd-then-attr-" + name, Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
				}, ctxID)
				// Seed withdrawn prefix in adjOut so ownership admits the withdrawal.
				wdPrefix := []byte{24, 198, 51, 200}
				seedBody := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), wdPrefix)
				r.setDrainScope(drainverdict.Scope{})
				require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, seedBody))
				conn.reset()
				r.setDrainScope(drainTestScopeOn())

				// g = 7 -> maxSize = 4089.
				var body []byte
				if isMP {
					// MP path: maxMPAttrValue = 4089 - 23 - baseLen - 4 = 4062 - baseLen <= 0 when baseLen = 4062.
					// Emit wdPrefix first, then MP_REACH hits ErrAttributesTooLarge.
					// To keep U <= 4096: baseLen + mpReach(3+21+1=25) + wd(4) + 23 <= 4096 -> use baseLen=4040 so maxMPAttrValue=22,
					// wait: MP_REACH IPv6 overhead is 21, so baseLen=4044 -> maxMPAttrValue=18 <= 21 -> ErrMPOverheadTooLarge;
					// for ErrAttributesTooLarge with wd first, we need baseLen >= 4062 which makes U with MP_REACH > 4096 unless
					// we use a smaller MP_REACH (IPv4 unicast nhLen=4 -> mpPrefix=9, mpTLV=13): 23+4+13+4056=4096 -> baseLen=4056, maxMPAttrValue=6.
					// With g=14 (iBGP creating both LP and COMM): maxSize = 4082 -> maxMPAttrValue = 4055 - baseLen <= 0 at baseLen = 4055!
					// 23 + wd(4) + mpTLV(3+9+1=13) + baseLen(4055) = 4095 <= 4096!
					dst.settings.PeerAS = 65000
					dst.resolvedPeerAS.Store(65000)
					sess.negotiated.PeerASN = 65000
					base := drainTestAttrBlockNoNH()
					baseAttrs := slices.Concat(base, drainTestPaddingAttr(4055-len(base)))
					mpVal := []byte{0, 1, 1, 4, 192, 0, 2, 1, 0, 0} // IPv4/unicast MP_REACH with /0 (1 byte) -> valLen=10, TLV=13
					mpReach := drainTestMPAttr(attribute.AttrMPReachNLRI, mpVal)
					body = drainTestIPv4Body(wdPrefix, append(mpReach, baseAttrs...), nil)
					require.LessOrEqual(t, message.HeaderLen+len(body), message.MaxMsgLen)
				} else {
					// overhead(23) + attrLen(4066) == 4089 -> emits wdPrefix first, then nlriSpace=0 -> ErrAttributesTooLarge.
					base := drainTestAttrBlock(nil, nil)
					attrs := slices.Concat(base, drainTestPaddingAttr(4066-len(base)))
					body = drainTestIPv4Body(wdPrefix, attrs, []byte{16, 198, 18}) // 23+4+4066+3 = 4096
				}

				since := time.Now()
				require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, body))

				frames := drainTestParseFrames(t, conn.written())
				require.Len(t, frames, 2, "must emit withdrawal chunk once, then isolated announcement once")
				sec0, _ := wire.ParseUpdateSections(frames[0])
				sec1, _ := wire.ParseUpdateSections(frames[1])
				assert.Equal(t, wdPrefix, sec0.Withdrawn(frames[0]), "first frame carries IPv4 withdrawal")
				assert.Empty(t, sec1.Withdrawn(frames[1]), "withdrawal must not be duplicated on refusal")
				assert.Equal(t, 0, drainTestCountGShut(t, frames[1]))
				assert.Equal(t, uint64(1), dst.drainSentUntagged.Load())
				assert.Len(t, drainTestRecentLogsSince(since, drainTestNoRoomSubstr), 1)
			})
		}
	})

	t.Run("isolation (i) ErrNLRITooLarge MP_REACH + IPv4 NLRI, IPv4 NLRI, two oversized, MP_UNREACH, highLen>0, zero-oversized fallback", func(t *testing.T) {
		t.Run("one oversized MP_REACH NLRI among fitting + trailing IPv4 NLRI", func(t *testing.T) {
			r := New(&Config{LocalAS: 65000})
			r.setDrainScope(drainTestScopeOn())
			dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
				Name: "iso-mp-reach", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
			}, ctxID)
			// g=7 -> maxSize = 4089.
			// We want nlriSpace for IPv6 MP_REACH = maxMPAttrValue - 21 = (4089 - 23 - baseLen - 4) - 21 = 4041 - baseLen = 12.
			// -> baseLen = 4029.
			// Oversized IPv6 /128 = 17 bytes (> 12); fitting IPv6 /48 = 7 bytes (<= 12).
			// Trailing IPv4 /24 = 4 bytes; IPv4 nlriSpace = 4089 - 23 - 4029 = 37 bytes (fits!).
			// Total U = 23 + baseLen(4029) + mpTLV(3 + 21 + 17 + 7 = 48 -> ext? 45<=255 so 3+45=48) + ipv4(4) = 4104 > 4096.
			// Use g=14 (iBGP creating both LP and COMM): maxSize = 4082.
			// nlriSpace = 4082 - 23 - baseLen - 4 - 21 = 4034 - baseLen = 12 -> baseLen = 4022.
			// U total = 23 + 4022 + (3 + 21 + 17 + 7) + 4 = 4097 -> use /32 IPv6 (5 bytes) instead of /48 (7 bytes):
			// U total = 23 + 4022 + (3 + 21 + 17 + 5) + 4 = 4095 <= 4096!
			dst.settings.PeerAS = 65000
			dst.resolvedPeerAS.Store(65000)
			sess.negotiated.PeerASN = 65000
			base := drainTestAttrBlock(nil, nil)
			baseAttrs := slices.Concat(base, drainTestPaddingAttr(4022-len(base)))
			oversizedV6 := []byte{128, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1} // 17 bytes > 12
			fittingV6 := []byte{32, 0x20, 0x01, 0x0d, 0xb8}                                        // 5 bytes <= 12
			ipv4NLRI := []byte{24, 198, 51, 77}                                                    // 4 bytes
			mpNLRI := append(append([]byte(nil), oversizedV6...), fittingV6...)
			body := drainTestMPReachBody(nh6, mpNLRI, baseAttrs, ipv4NLRI)
			require.LessOrEqual(t, message.HeaderLen+len(body), message.MaxMsgLen)

			// Seed entries in adjOut so we can also test drain-kind replay counting.
			since := time.Now()
			item := &fwdItem{peer: dst, session: sess, originated: true}
			require.NoError(t, drainTestWriteWithItem(t, sess, item, map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()}, body))

			frames := drainTestParseFrames(t, conn.written())
			require.GreaterOrEqual(t, len(frames), 2, "expect oversized alone + drained remainder")
			// Frame 0: oversized MP_REACH alone, unchanged (0 GShut).
			assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "oversized MP_REACH NLRI must go out untagged")
			sec0, _ := wire.ParseUpdateSections(frames[0])
			_, _, mp0, found0 := attribute.AttrFind(sec0.Attrs(frames[0]), attribute.AttrMPReachNLRI)
			require.True(t, found0)
			assert.Equal(t, oversizedV6, mp0[21:])

			// Remaining frames: every fitting MP_REACH NLRI and IPv4 NLRI drained (<= 4096, 1 GShut, LP 0).
			var gotMP, gotV4 []byte
			for idx := 1; idx < len(frames); idx++ {
				assert.LessOrEqual(t, message.HeaderLen+len(frames[idx]), message.MaxMsgLen)
				assert.Equal(t, 1, drainTestCountGShut(t, frames[idx]), "drained remainder frame %d must carry 65535:0", idx)
				secI, _ := wire.ParseUpdateSections(frames[idx])
				if _, _, mpI, foundI := attribute.AttrFind(secI.Attrs(frames[idx]), attribute.AttrMPReachNLRI); foundI {
					gotMP = append(gotMP, mpI[21:]...)
				}
				gotV4 = append(gotV4, secI.NLRI(frames[idx])...)
			}
			assert.Equal(t, fittingV6, gotMP, "fitting MP_REACH NLRI must go out drained")
			assert.Equal(t, ipv4NLRI, gotV4, "trailing IPv4 NLRI must go out drained")

			assert.Equal(t, uint64(1), dst.drainSentUntagged.Load(), "1 oversized NLRI counted sent-untagged")
			assert.Equal(t, uint64(2), dst.drainReadvertised.Load(), "2 fitting NLRIs counted re-advertised")
			assert.Len(t, drainTestRecentLogsSince(since, drainTestNoRoomSubstr), 1)
		})

		t.Run("wrapped ErrNLRITooLarge for MP_REACH NLRI after MP_UNREACH chunks", func(t *testing.T) {
			r := New(&Config{LocalAS: 65000})
			dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
				Name: "iso-unreach-then-reach", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000,
			}, ctxID)
			// Seed 2000::/8 in adjOut so ownership admits MP_UNREACH withdrawal.
			mpUnreachV6 := []byte{8, 0x20} // 2 bytes -> MP_UNREACH TLV = 3+3+2 = 8 bytes
			seedMP := drainTestMPReachBody(nh6, mpUnreachV6, drainTestAttrBlockNoNH(), nil)
			require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, seedMP))
			conn.reset()

			r.setDrainScope(drainTestScopeOn())
			// g=14 -> maxSize=4082. baseLen=4022 -> maxMPAttrValue=33.
			// MP_UNREACH nlriSpace = 30 >= 2 -> emitted FIRST.
			// MP_REACH nlriSpace = 33 - 21 = 12; overV6 (17 bytes) > 12, fitV6 (2 bytes) <= 12.
			// Total U = 23 + 4022 + 8 + (3 + 21 + 17 + 2) = 4096 <= 4096.
			base := drainTestAttrBlockNoNH()
			baseAttrs := slices.Concat(base, drainTestPaddingAttr(4022-len(base)))
			mpUnreachAttr := drainTestMPAttr(attribute.AttrMPUnreachNLRI, drainTestMPUnreachIPv6Val(mpUnreachV6))
			overV6 := []byte{128, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 3}
			fitV6 := []byte{8, 0x2a}
			mpReachAttr := drainTestMPAttr(attribute.AttrMPReachNLRI, drainTestMPReachIPv6Val(nh6, append(append([]byte(nil), overV6...), fitV6...)))
			attrs := append(append(mpUnreachAttr, mpReachAttr...), baseAttrs...)
			body := drainTestIPv4Body(nil, attrs, nil)
			require.Equal(t, message.MaxMsgLen, message.HeaderLen+len(body))

			require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, body))

			frames := drainTestParseFrames(t, conn.written())
			require.Len(t, frames, 3, "MP_UNREACH once + oversized MP_REACH alone + fitting MP_REACH drained")
			unreachCount := 0
			for _, fr := range frames {
				sec, _ := wire.ParseUpdateSections(fr)
				if _, _, _, found := attribute.AttrFind(sec.Attrs(fr), attribute.AttrMPUnreachNLRI); found {
					unreachCount++
				}
			}
			assert.Equal(t, 1, unreachCount, "MP_UNREACH must reach peer exactly once")
			assert.Equal(t, 0, drainTestCountGShut(t, frames[1]), "oversized MP_REACH sent alone unchanged")
			assert.Equal(t, 1, drainTestCountGShut(t, frames[2]), "fitting MP_REACH sent drained")
			assert.Equal(t, uint64(1), dst.drainSentUntagged.Load())
		})

		t.Run("oversized IPv4 NLRI and two oversized NLRIs in one section", func(t *testing.T) {
			r := New(&Config{LocalAS: 65000})
			r.setDrainScope(drainTestScopeOn())
			dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
				Name: "iso-ipv4-two", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000,
			}, ctxID)
			// g=14 (iBGP creating LP+COMM): maxSize = 4082.
			// IPv4 nlriSpace = 4082 - 23 - attrLen = 4059 - attrLen = 4.
			// -> attrLen = 4055. Two /32s (5 bytes each > 4) + one /24 (4 bytes <= 4) = 14 bytes.
			// U total = 23 + 4055 + 14 = 4092 <= 4096!
			base := drainTestAttrBlock(nil, nil)
			attrs := slices.Concat(base, drainTestPaddingAttr(4055-len(base)))
			over1 := []byte{32, 198, 51, 100, 1}
			over2 := []byte{32, 198, 51, 100, 2}
			fit1 := []byte{24, 198, 51, 101}
			nlri := append(append(append([]byte(nil), over1...), fit1...), over2...)
			body := drainTestIPv4Body(nil, attrs, nlri)
			require.LessOrEqual(t, message.HeaderLen+len(body), message.MaxMsgLen)

			require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, body))

			frames := drainTestParseFrames(t, conn.written())
			require.Len(t, frames, 3, "two oversized each alone + fitting drained")
			assert.Equal(t, 0, drainTestCountGShut(t, frames[0]))
			assert.Equal(t, 0, drainTestCountGShut(t, frames[1]))
			assert.Equal(t, 1, drainTestCountGShut(t, frames[2]))
			assert.Equal(t, uint64(2), dst.drainSentUntagged.Load())
		})

		t.Run("oversized MP_UNREACH NLRI goes out alone with zero count and trailing IPv4 NLRI drained", func(t *testing.T) {
			r := New(&Config{LocalAS: 65000})
			dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
				Name: "iso-mp-unreach", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000,
			}, ctxID)
			overV6 := []byte{128, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 9}
			// Seed overV6 in adjOut so ownership admits its MP_UNREACH withdrawal.
			seedMP := drainTestMPReachBody(nh6, overV6, drainTestAttrBlockNoNH(), nil)
			require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, seedMP))
			conn.reset()

			r.setDrainScope(drainTestScopeOn())
			// g=14 -> maxSize=4082. MP_UNREACH nlriSpace = (4082 - 23 - baseLen - 4) - 3 = 4052 - baseLen = 10 -> baseLen=4042.
			// MP_UNREACH TLV = 3 + 3 + 17 = 23; IPv4 NLRI = 4 -> total U = 23 + 4042 + 23 + 4 = 4092 <= 4096.
			base := drainTestAttrBlock(nil, nil)
			baseAttrs := slices.Concat(base, drainTestPaddingAttr(4042-len(base)))
			mpUnreach := drainTestMPAttr(attribute.AttrMPUnreachNLRI, drainTestMPUnreachIPv6Val(overV6))
			ipv4NLRI := []byte{24, 198, 51, 80}
			body := drainTestIPv4Body(nil, append(mpUnreach, baseAttrs...), ipv4NLRI)
			require.LessOrEqual(t, message.HeaderLen+len(body), message.MaxMsgLen)

			since := time.Now()
			require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, body))

			frames := drainTestParseFrames(t, conn.written())
			require.Len(t, frames, 2)
			assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "MP_UNREACH withdrawal has no COMMUNITIES")
			assert.Equal(t, 1, drainTestCountGShut(t, frames[1]), "trailing IPv4 NLRI must go out drained")
			assert.Zero(t, dst.drainSentUntagged.Load(), "oversized MP_UNREACH must count nothing")
			assert.Empty(t, drainTestRecentLogsSince(since, drainTestNoRoomSubstr))
		})

		t.Run("MP_REACH with highLen > 0 uses NLRITooLargeError.MaxSize", func(t *testing.T) {
			r := New(&Config{LocalAS: 65000})
			r.setDrainScope(drainTestScopeOn())
			dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
				Name: "iso-highlen", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000,
			}, ctxID)
			// Base attrs include a high-coded attribute (code 250, after MP_REACH code 14).
			// g=14 -> maxSize=4082. baseLen = 4022 -> maxMPAttrValue = 4082 - 23 - 4022 - 4 = 33; mpOverhead = 21 -> MaxSize = 12.
			base := drainTestAttrBlockNoNH()
			highAttr := drainTestPaddingAttr(4022 - len(base)) // code 250 > 14 (highLen > 0)
			baseAttrs := slices.Concat(base, highAttr)
			overV6 := []byte{128, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2} // 17 bytes > 12
			fitV6 := []byte{32, 0x20, 0x01, 0x0d, 0xb8}                                       // 5 bytes <= 12
			body := drainTestMPReachBody(nh6, append(append([]byte(nil), overV6...), fitV6...), baseAttrs, nil)
			require.LessOrEqual(t, message.HeaderLen+len(body), message.MaxMsgLen)

			// Verify directly that Splitter.Split yields *NLRITooLargeError with MaxSize == 12.
			sec, _ := wire.ParseUpdateSections(body)
			sp := message.NewSplitter()
			spErr := sp.Split(&message.Update{PathAttributes: sec.Attrs(body)}, message.MaxMsgLen-14, func(family.Family) bool { return false }, func(*message.Update) error { return nil })
			var tooLarge *message.NLRITooLargeError
			require.True(t, errors.As(spErr, &tooLarge))
			assert.Equal(t, 12, tooLarge.MaxSize)

			require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, body))
			frames := drainTestParseFrames(t, conn.written())
			require.Len(t, frames, 2)
			assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "oversized NLRI sent alone unchanged")
			assert.Equal(t, 1, drainTestCountGShut(t, frames[1]), "fitting NLRI sent drained")
			assert.Equal(t, uint64(1), dst.drainSentUntagged.Load())
		})

		t.Run("zero oversized NLRI falls back to Step 3 without looping", func(t *testing.T) {
			r := New(&Config{LocalAS: 65000})
			r.setDrainScope(drainTestScopeOn())
			dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
				Name: "iso-fallback", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
			}, ctxID)
			body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 5})
			sec, _ := wire.ParseUpdateSections(body)
			u := message.Update{PathAttributes: sec.Attrs(body), NLRI: sec.NLRI(body)}
			var present, emitted [drainSecCount]bool
			present[drainSecNLRI] = true
			encoding := bgpctx.Registry.Get(ctxID)

			// With maxNLRI = 100, no /24 (4 bytes) exceeds maxNLRI -> handled must be false.
			sess.writeMu.Lock()
			sess.sentForward = &fwdItem{peer: dst, session: sess, originated: true}
			handled, isoErr := sess.isolateDrainOversizedNLRI(body, &u, present, emitted, drainSecNLRI, nil, nil, nil, nil, encoding, 100, message.ErrNLRITooLarge, false)
			require.NoError(t, isoErr)
			assert.False(t, handled, "zero oversized NLRI must return handled=false so Step 3 runs once")
			// Step 3 (writeDrainUnemittedRemainder with drainWriteNoSplit) writes once and terminates.
			require.NoError(t, sess.writeDrainUnemittedRemainder(body, &u, present, emitted, nil, nil, false, drainWriteNoSplit, message.ErrNLRITooLarge))
			require.NoError(t, sess.flushWrites())
			sess.sentForward = nil
			sess.writeMu.Unlock()
			assert.Len(t, drainTestParseFrames(t, conn.written()), 1)
		})
	})

	t.Run("isolation (ii) ErrAttributesTooLarge and ErrMPOverheadTooLarge for MP_REACH followed by IPv4 NLRI", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			baseLen int // with g=14 (maxSize=4082): maxMPAttrValue = 4055 - baseLen, ipv4Space = 4059 - baseLen
		}{
			{"ErrAttributesTooLarge-MP_REACH-then-IPv4-drained", 4055}, // maxMPAttrValue = 0 <= 0; ipv4Space = 4 >= 4
			{"ErrMPOverheadTooLarge-MP_REACH-then-IPv4-drained", 4040}, // maxMPAttrValue = 15 <= 21; ipv4Space = 19 >= 4
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := New(&Config{LocalAS: 65000})
				r.setDrainScope(drainTestScopeOn())
				dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
					Name: tc.name, Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000,
				}, ctxID)
				base := drainTestAttrBlock(nil, nil)
				baseAttrs := slices.Concat(base, drainTestPaddingAttr(tc.baseLen-len(base)))
				ipv4NLRI := []byte{24, 198, 51, 90}
				var mpAttr []byte
				if tc.baseLen == 4055 {
					// Use compact IPv4 MP_REACH (valLen=10, TLV=13) so U = 23 + 13 + 4055 + 4 = 4095 <= 4096.
					mpAttr = drainTestMPAttr(attribute.AttrMPReachNLRI, []byte{0, 1, 1, 4, 192, 0, 2, 1, 0, 0})
				} else {
					// Use IPv6 MP_REACH (overhead 21 >= maxMPAttrValue 15 -> ErrMPOverheadTooLarge):
					// U = 23 + (3+21+5) + 4040 + 4 = 4096 <= 4096.
					mpAttr = drainTestMPAttr(attribute.AttrMPReachNLRI, drainTestMPReachIPv6Val(nh6, []byte{32, 0x20, 0x01, 0x0d, 0xb8}))
				}
				body := drainTestIPv4Body(nil, append(mpAttr, baseAttrs...), ipv4NLRI)
				require.LessOrEqual(t, message.HeaderLen+len(body), message.MaxMsgLen)

				since := time.Now()
				require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, body))

				frames := drainTestParseFrames(t, conn.written())
				require.Len(t, frames, 2, "MP_REACH alone unchanged + IPv4 NLRI drained")
				assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "refused MP_REACH section must go out unchanged")
				assert.Equal(t, 1, drainTestCountGShut(t, frames[1]), "later IPv4 NLRI section must still go out drained")
				assert.Equal(t, uint64(1), dst.drainSentUntagged.Load())
				assert.Len(t, drainTestRecentLogsSince(since, drainTestNoRoomSubstr), 1)
			})
		}
	})

	t.Run("isolation (iii) ErrNLRIMalformed remainder drained when fits and unchanged when too large", func(t *testing.T) {
		for _, remFits := range []bool{true, false} {
			name := "remainder-does-not-fit"
			if remFits {
				name = "remainder-fits-drained"
			}
			t.Run(name, func(t *testing.T) {
				r := New(&Config{LocalAS: 65000})
				dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
					Name: "iso-malformed-" + name, Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
				}, ctxID)
				wdPrefix := []byte{24, 198, 51, 201}
				seedBody := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), wdPrefix)
				require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, seedBody))
				conn.reset()
				r.setDrainScope(drainTestScopeOn())

				// Truncated IPv4 NLRI: prefix length /24 claiming 3 bytes, only 1 byte present -> ErrNLRIMalformed.
				malformedNLRI := []byte{24, 10}
				base := drainTestAttrBlock(nil, nil)
				var body []byte
				if remFits {
					// Withdrawn (20 bytes of valid /24s) makes total U = 4096 so split triggers,
					// but once withdrawn is emitted, remainder (23 + attrs + 2) + 7 <= 4096 fits!
					wd := make([]byte, 0, 20)
					for i := range 5 {
						wd = append(wd, 24, 198, 51, byte(201+i))
					}
					pad := drainTestPaddingAttr(message.MaxMsgLen - message.HeaderLen - 4 - len(wd) - len(base) - len(malformedNLRI))
					body = drainTestIPv4Body(wd, append(base, pad...), malformedNLRI)
				} else {
					// No withdrawn; remainder == whole U at 4096 -> f(remainder) is 4103 > 4096 -> unchanged with warning.
					pad := drainTestPaddingAttr(message.MaxMsgLen - message.HeaderLen - 4 - len(base) - len(malformedNLRI))
					body = drainTestIPv4Body(nil, append(base, pad...), malformedNLRI)
				}
				require.Equal(t, message.MaxMsgLen, message.HeaderLen+len(body))

				since := time.Now()
				sess.writeMu.Lock()
				sess.sentForward = &fwdItem{peer: dst, session: sess, originated: true}
				_, writeErr := sess.writeUpdateBody(body, true) // raw=true lets opaque malformed remainder emit
				if writeErr == nil {
					writeErr = sess.flushWrites()
				}
				sess.sentForward = nil
				sess.writeMu.Unlock()
				require.NoError(t, writeErr)

				frames := drainTestParseFrames(t, conn.written())
				if remFits {
					// Withdrawn chunk (admitted 1 of 5) + malformed remainder drained.
					require.GreaterOrEqual(t, len(frames), 1)
					last := frames[len(frames)-1]
					assert.Equal(t, 1, drainTestCountGShut(t, last), "malformed remainder that fits f(remainder) must go out drained")
					assert.Empty(t, drainTestRecentLogsSince(since, drainTestNoRoomSubstr))
				} else {
					require.Len(t, frames, 1)
					assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "malformed remainder that cannot fit must go out unchanged")
					assert.NotEmpty(t, drainTestRecentLogsSince(since, drainTestNoRoomSubstr))
				}
			})
		}
	})
}

// TestBGPDrainRunsOncePerStaleWrite verifies that an LLGR stale re-advertisement
// is judged once at Session.writeUpdateBody (not also in decideStaleReadvertise),
// and that a path whose source peer is down is still classed from its stored *Peer.
//
// VALIDATES: AC-9, round 2 B-2 — LLGR stale batch gets one 65535:0 tag (never two),
// and a down source peer's provenance still resolves accurately from *Peer.
// PREVENTS: Double-tagging LLGR stale writes or losing provenance when the source
// peer went down (the exact situation LLGR exists for).
func TestBGPDrainRunsOncePerStaleWrite(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000})
	ebgpSrc := drainTestSourcePeer(t, r, "down-ebgp-src", drainTestSourceEBGP, 65001, ctxID)
	ibgpSrc := drainTestSourcePeer(t, r, "down-ibgp-src", drainTestSourceIBGP, 65000, ctxID)
	dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name: "llgr-ibgp-dst", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000,
	}, ctxID)
	r.mu.Lock()
	r.peers[ebgpSrc.Settings().PeerKey()] = ebgpSrc
	r.peers[ibgpSrc.Settings().PeerKey()] = ibgpSrc
	r.peers[dst.Settings().PeerKey()] = dst
	r.mu.Unlock()
	publishTestBusGraph(t, r)

	// Install one eBGP-learned route and one iBGP-learned route in dst's adjOut.
	pEBGP := []byte{24, 198, 51, 30}
	pIBGP := []byte{24, 198, 51, 31}
	lp100 := uint32(100)
	adjOutTestForward(t, dst, ebgpSrc, pEBGP, 10)
	adjOutTestForward(t, dst, ibgpSrc, pIBGP, 11)

	dst.adjOut.mu.Lock()
	var revEBGP, revIBGP uint64
	for _, e := range dst.adjOut.routes {
		switch e.owner.source {
		case ebgpSrc:
			revEBGP = e.revision
		case ibgpSrc:
			revIBGP = e.revision
		}
	}
	dst.adjOut.mu.Unlock()
	require.NotZero(t, revEBGP)
	require.NotZero(t, revIBGP)

	// Take BOTH source peers DOWN (LLGR scenario: source session is gone).
	ebgpSrc.state.Store(int32(PeerStateStopped))
	ebgpSrc.establishedSession.Store(nil)
	ibgpSrc.state.Store(int32(PeerStateStopped))
	ibgpSrc.establishedSession.Store(nil)
	conn.reset()

	// Enable drain.
	r.setDrainScope(drainTestScopeOn())

	// 1. Verify decideStaleReadvertise itself adds NO drain tag.
	api := &reactorAPIAdapter{r: r}
	rawEBGP := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), pEBGP)
	outcome, modBody, _ := api.decideStaleReadvertise(filterapi.PeerFilterInfo{Address: dst.Settings().Address}, staleChain{}, rawEBGP, 1)
	assert.Equal(t, staleKeep, outcome)
	assert.Nil(t, modBody, "decideStaleReadvertise must not apply drain rewrite")

	// 2. Write stale batch through writeOriginatedBodyPreFiltered (the stale writer)
	// for the down eBGP source -> tagged ONCE + LOCAL_PREF 0.
	staleEBGPItem := &fwdItem{
		peer: dst, session: sess, originated: true,
		authority: adjOutExpected, expectedMessage: revEBGP,
		sourcePolicyEpoch: ebgpSrc.sourcePolicyEpoch.Load(),
	}
	sess.writeMu.Lock()
	sess.sentForward = staleEBGPItem
	require.NoError(t, sess.writeOriginatedBodyPreFiltered(rawEBGP))
	require.NoError(t, sess.flushWrites())
	sess.sentForward = nil
	sess.writeMu.Unlock()

	// 3. Write stale batch for the down iBGP source -> reflected untouched, keeps LOCAL_PREF 100.
	rawIBGP := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), pIBGP)
	staleIBGPItem := &fwdItem{
		peer: dst, session: sess, originated: true,
		authority: adjOutExpected, expectedMessage: revIBGP,
		sourcePolicyEpoch: ibgpSrc.sourcePolicyEpoch.Load(),
	}
	sess.writeMu.Lock()
	sess.sentForward = staleIBGPItem
	require.NoError(t, sess.writeOriginatedBodyPreFiltered(rawIBGP))
	require.NoError(t, sess.flushWrites())
	sess.sentForward = nil
	sess.writeMu.Unlock()

	frames := drainTestParseFrames(t, conn.written())
	require.Len(t, frames, 2)
	assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "down eBGP source stale batch must get exactly one 65535:0")
	gotLP0, hasLP0 := drainTestLocalPref(t, frames[0])
	require.True(t, hasLP0)
	assert.Equal(t, uint32(0), gotLP0)

	assert.Equal(t, 0, drainTestCountGShut(t, frames[1]), "down iBGP source stale batch reflected to iBGP must stay untouched")
	gotLP1, hasLP1 := drainTestLocalPref(t, frames[1])
	require.True(t, hasLP1)
	assert.Equal(t, uint32(100), gotLP1)
}

// TestBGPDrainVerdictOnEveryWriter verifies that every UPDATE writer reaches
// Session.writeUpdateBody's drain verdict, including writeUpdateGated, writes
// while forwardFacts() is nil, sendWithdraw (untagged), UPDATE through
// writeMessageWithin, SendRawMessage in both modes (and opaque raw unchanged),
// and a test-only subtest for Session.SendAnnounce.
//
// VALIDATES: round 3 N-3, round 4 N-4, redesign 2026-10-14.
// PREVENTS: Any writer bypassing the drain verdict or failing when forwardFacts
// is nil.
func TestBGPDrainVerdictOnEveryWriter(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	newDrainedPeer := func(t *testing.T, name string) (*Reactor, *Peer, *Session, *recordingConn) {
		r := New(&Config{LocalAS: 65000})
		r.setDrainScope(drainTestScopeOn())
		p, s, c := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: name, Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
		}, ctxID)
		return r, p, s, c
	}

	t.Run("writeUpdateGated with nil forwardFacts still judged", func(t *testing.T) {
		_, dst, sess, conn := newDrainedPeer(t, "nil-facts")
		dst.fwdFacts.Store(nil)
		require.Nil(t, dst.forwardFacts(), "precondition: forwardFacts() must be nil")

		u := &message.Update{
			PathAttributes: drainTestAttrBlock(nil, nil),
			NLRI:           []byte{24, 198, 51, 40},
		}
		sess.writeMu.Lock()
		require.NoError(t, sess.writeUpdateGated(u, true))
		require.NoError(t, sess.flushWrites())
		sess.writeMu.Unlock()

		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "nil forwardFacts() must still judge from PeerSettings")
	})

	t.Run("sendWithdraw passes through untagged", func(t *testing.T) {
		_, _, sess, conn := newDrainedPeer(t, "send-withdraw")
		u := &message.Update{
			PathAttributes: drainTestAttrBlock(nil, nil),
			NLRI:           []byte{24, 198, 51, 41},
		}
		require.NoError(t, sess.SendUpdate(u))
		conn.reset()

		require.NoError(t, sess.sendWithdraw(netip.MustParsePrefix("198.51.41.0/24"), false))
		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "sendWithdraw must not add 65535:0")
	})

	t.Run("UPDATE through writeMessageWithin tagged", func(t *testing.T) {
		_, _, sess, conn := newDrainedPeer(t, "write-msg-within")
		u := &message.Update{
			PathAttributes: drainTestAttrBlock(nil, nil),
			NLRI:           []byte{24, 198, 51, 42},
		}
		require.NoError(t, sess.writeMessageWithin(conn, u, time.Second))
		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "UPDATE via writeMessageWithin must be tagged")
	})

	t.Run("SendRawMessage full-packet and body-only modes tagged, opaque unchanged", func(t *testing.T) {
		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 43})

		// Mode 1: msgType == TypeUPDATE (body only).
		_, _, sess1, conn1 := newDrainedPeer(t, "raw-body")
		require.NoError(t, sess1.SendRawMessage(uint8(msgtype.TypeUPDATE), body))
		frames1 := drainTestParseFrames(t, conn1.written())
		require.Len(t, frames1, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, frames1[0]), "SendRawMessage body mode UPDATE must be tagged")

		// Mode 2: msgType == 0 (full packet with 19-byte header).
		_, _, sess2, conn2 := newDrainedPeer(t, "raw-full")
		full := make([]byte, message.HeaderLen+len(body))
		copy(full[:message.MarkerLen], message.Marker[:])
		binary.BigEndian.PutUint16(full[16:18], uint16(len(full)))
		full[18] = byte(msgtype.TypeUPDATE)
		copy(full[message.HeaderLen:], body)
		require.NoError(t, sess2.SendRawMessage(0, full))
		frames2 := drainTestParseFrames(t, conn2.written())
		require.Len(t, frames2, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, frames2[0]), "SendRawMessage full-packet UPDATE must be tagged")

		// Mode 3: opaque unparseable raw UPDATE body -> written unchanged.
		_, _, sess3, conn3 := newDrainedPeer(t, "raw-opaque")
		opaqueBody := []byte{0xFF, 0xFF, 0x01} // truncated withdrawn length -> unparseable
		require.NoError(t, sess3.SendRawMessage(uint8(msgtype.TypeUPDATE), opaqueBody))
		rawOut := conn3.written()
		require.Equal(t, message.HeaderLen+len(opaqueBody), len(rawOut))
		assert.Equal(t, opaqueBody, rawOut[message.HeaderLen:], "opaque raw UPDATE must be written unchanged")
	})

	t.Run("test-only: Session.SendAnnounce", func(t *testing.T) {
		_, _, sess, conn := newDrainedPeer(t, "test-only-announce")
		route := bgptypes.RouteSpec{
			Prefix:  netip.MustParsePrefix("198.51.44.0/24"),
			NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr(drainTestNextHopIPv4)),
		}
		require.NoError(t, sess.SendAnnounce(route, netip.Addr{}, 65000, false, true, false))
		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "test-only Session.SendAnnounce reaches writeUpdateBody")
	})
}

// TestBGPDrainGateProvenanceFromAdjOut verifies A-18: receipt replays
// (adjOutExpected) resolve provenance from the destination's stored adj-out
// entry for the first key passing allow's revision check (including down source
// peers, missing first key, replaced first key, ADD-PATH keys, IPv4 and
// MP_REACH, and session table reset), and adjOutInitial resolves from
// initialLocal / receivedPeer.
//
// VALIDATES: A-18, round 4 I-11, round 5 I-1.
// PREVENTS: Classing receipt replays from stale or wrong keys, mishandling
// ADD-PATH path IDs, or leaking prior-session entries across reconnect.
func TestBGPDrainGateProvenanceFromAdjOut(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	addPathCtxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{
		family.IPv4Unicast: true,
		family.IPv6Unicast: true,
	}))
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000})
	ebgpSrc := drainTestSourcePeer(t, r, "prov-ebgp", drainTestSourceEBGP, 65001, ctxID)
	ibgpSrc := drainTestSourcePeer(t, r, "prov-ibgp", drainTestSourceIBGP, 65000, ctxID)
	dst, sess, _ := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name: "prov-dst", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000,
	}, ctxID)

	probe := func(t *testing.T, s *Session, item *fwdItem, body []byte) drainverdict.Provenance {
		t.Helper()
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		s.sentForward = item
		defer func() { s.sentForward = nil }()
		w, bErr := s.beginAdjOut(false)
		require.NoError(t, bErr)
		defer w.release()
		return s.drainProvenance(w, body)
	}

	// Install originated, eBGP-learned, and iBGP-learned IPv4 paths + an MP_REACH IPv6 path.
	pOrig := []byte{24, 198, 51, 1}
	pEBGP := []byte{24, 198, 51, 2}
	pIBGP := []byte{24, 198, 51, 3}
	pV6 := []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0, 1, 0, 0}

	require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil,
		drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pOrig)))
	adjOutTestForward(t, dst, ebgpSrc, pEBGP, 21)
	adjOutTestForward(t, dst, ibgpSrc, pIBGP, 22)
	v6Body := drainTestMPReachBody(netip.MustParseAddr(drainTestNextHopIPv6), pV6, drainTestAttrBlockNoNH(), nil)
	require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{
		peer: dst, session: sess, authority: adjOutForwarded,
		receivedPeer: ebgpSrc, receivedGeneration: ebgpSrc.forwardGeneration.Load(),
		sourcePolicyEpoch: ebgpSrc.sourcePolicyEpoch.Load(),
	}, nil, v6Body))

	revOf := func(fam family.Family, raw []byte) uint64 {
		dst.adjOut.mu.Lock()
		defer dst.adjOut.mu.Unlock()
		var scratch [64]byte
		k, kErr := adjOutKeyFor(bgpctx.Registry.Get(ctxID), fam, raw, false, scratch[:])
		require.NoError(t, kErr)
		e := dst.adjOut.routes[k]
		require.NotNil(t, e)
		return e.revision
	}
	revOrig := revOf(family.IPv4Unicast, pOrig)
	revEBGP := revOf(family.IPv4Unicast, pEBGP)
	revIBGP := revOf(family.IPv4Unicast, pIBGP)
	revV6 := revOf(family.IPv6Unicast, pV6)

	t.Run("originated, eBGP, iBGP, and MP_REACH receipts", func(t *testing.T) {
		assert.Equal(t, drainverdict.ProvenanceOriginated, probe(t, sess,
			&fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: revOrig},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pOrig)))
		assert.Equal(t, drainverdict.ProvenanceEBGP, probe(t, sess,
			&fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: revEBGP},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pEBGP)))
		assert.Equal(t, drainverdict.ProvenanceIBGP, probe(t, sess,
			&fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: revIBGP},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pIBGP)))
		assert.Equal(t, drainverdict.ProvenanceEBGP, probe(t, sess,
			&fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: revV6},
			v6Body))
	})

	t.Run("down source peer still classed from stored *Peer", func(t *testing.T) {
		ebgpSrc.state.Store(int32(PeerStateStopped))
		ebgpSrc.establishedSession.Store(nil)
		assert.Equal(t, drainverdict.ProvenanceEBGP, probe(t, sess,
			&fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: revEBGP},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pEBGP)))
	})

	t.Run("first key missing entry skips to first key passing allow", func(t *testing.T) {
		pMissing := []byte{24, 198, 51, 99}
		combined := append(append([]byte(nil), pMissing...), pIBGP...)
		assert.Equal(t, drainverdict.ProvenanceIBGP, probe(t, sess,
			&fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: revIBGP},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), combined)))
	})

	t.Run("first key replaced by newer write with another owner skips to next key matching revision", func(t *testing.T) {
		// Write pA and pB together under one revision (owned by ibgpSrc), then overwrite pA with originated.
		pA := []byte{24, 198, 51, 60}
		pB := []byte{24, 198, 51, 61}
		adjOutTestForward(t, dst, ibgpSrc, append(append([]byte(nil), pA...), pB...), 30)
		revBatch := revOf(family.IPv4Unicast, pB)
		// Overwrite pA with an originated write (new revision & different owner).
		require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil,
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pA)))
		// Receipt for revBatch carrying [pA, pB]: pA's revision moved, so pB's matching entry (ibgpSrc) wins!
		assert.Equal(t, drainverdict.ProvenanceIBGP, probe(t, sess,
			&fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: revBatch},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), append(append([]byte(nil), pA...), pB...))))
	})

	t.Run("ADD-PATH destination keys carry path ID separately", func(t *testing.T) {
		apDst, apSess, _ := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "prov-ap", Address: netip.MustParseAddr("192.0.2.55"), LocalAS: 65000, PeerAS: 65000,
		}, addPathCtxID)
		ebgpSrc.state.Store(int32(PeerStateEstablished))
		ebgpSrc.forwardGeneration.Store(2)
		ebgpSrc.recvCtxID = addPathCtxID
		ibgpSrc.recvCtxID = addPathCtxID

		ap1 := []byte{0, 0, 0, 1, 24, 198, 51, 70}
		ap2 := []byte{0, 0, 0, 2, 24, 198, 51, 70}
		require.NoError(t, drainTestWriteWithItem(t, apSess, &fwdItem{
			peer: apDst, session: apSess, authority: adjOutForwarded,
			receivedPeer: ebgpSrc, receivedGeneration: ebgpSrc.forwardGeneration.Load(),
			sourcePolicyEpoch: ebgpSrc.sourcePolicyEpoch.Load(),
		}, nil, drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), ap1)))
		require.NoError(t, drainTestWriteWithItem(t, apSess, &fwdItem{
			peer: apDst, session: apSess, authority: adjOutForwarded,
			receivedPeer: ibgpSrc, receivedGeneration: ibgpSrc.forwardGeneration.Load(),
			sourcePolicyEpoch: ibgpSrc.sourcePolicyEpoch.Load(),
		}, nil, drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), ap2)))

		apDst.adjOut.mu.Lock()
		var rev1, rev2 uint64
		for k, e := range apDst.adjOut.routes {
			switch k.path.received {
			case 1:
				rev1 = e.revision
			case 2:
				rev2 = e.revision
			}
		}
		apDst.adjOut.mu.Unlock()
		require.NotZero(t, rev1)
		require.NotZero(t, rev2)

		assert.Equal(t, drainverdict.ProvenanceEBGP, probe(t, apSess,
			&fwdItem{peer: apDst, session: apSess, originated: true, authority: adjOutExpected, expectedMessage: rev1},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), ap1)))
		assert.Equal(t, drainverdict.ProvenanceIBGP, probe(t, apSess,
			&fwdItem{peer: apDst, session: apSess, originated: true, authority: adjOutExpected, expectedMessage: rev2},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), ap2)))
	})

	t.Run("table reset for new session answers ProvenanceNone and moves neither counter", func(t *testing.T) {
		r.setDrainScope(drainTestScopeOn())
		newSess := NewSession(dst.settings)
		newSess.doctorPeer = dst
		newSess.adjOut = &dst.adjOut
		newSess.setSendCtxID(ctxID)
		newSess.negotiated = forwardFixtureNegotiation(dst)
		newSess.negotiated.PeerASN = dst.settings.PeerAS
		newSess.initialReplay.Store(sess.initialReplay.Load() + 1)
		newConn := &recordingConn{}
		newSess.bufWriter = bufio.NewWriterSize(newConn, 4096)

		readvBefore := dst.drainReadvertised.Load()
		withheldBefore := dst.drainWithheld.Load()
		item := &fwdItem{peer: dst, session: newSess, originated: true, authority: adjOutExpected, expectedMessage: revOrig}
		require.NoError(t, drainTestWriteWithItem(t, newSess, item, map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pOrig)))
		assert.Empty(t, drainTestParseFrames(t, newConn.written()))
		assert.Equal(t, readvBefore, dst.drainReadvertised.Load())
		assert.Equal(t, withheldBefore, dst.drainWithheld.Load())
	})

	t.Run("adjOutInitial classed from initialLocal and receivedPeer", func(t *testing.T) {
		initDst, initSess, _ := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "prov-init", Address: netip.MustParseAddr("192.0.2.56"), LocalAS: 65000, PeerAS: 65000,
		}, ctxID)
		initSess.initialReplay.Store(9)
		initDst.testInitialSync().initialSyncEOROwed.Store(true)
		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pOrig)

		assert.Equal(t, drainverdict.ProvenanceOriginated, probe(t, initSess,
			&fwdItem{peer: initDst, session: initSess, originated: true, authority: adjOutInitial, initialUpdate: true, expectedMessage: 91, initialReplay: 9, initialLocal: true}, body))
		assert.Equal(t, drainverdict.ProvenanceEBGP, probe(t, initSess,
			&fwdItem{peer: initDst, session: initSess, originated: true, authority: adjOutInitial, initialUpdate: true, expectedMessage: 92, initialReplay: 9, receivedPeer: ebgpSrc, receivedGeneration: ebgpSrc.forwardGeneration.Load(), sourcePolicyEpoch: ebgpSrc.sourcePolicyEpoch.Load(), initialSourceState: PeerStateEstablished}, body))
		assert.Equal(t, drainverdict.ProvenanceIBGP, probe(t, initSess,
			&fwdItem{peer: initDst, session: initSess, originated: true, authority: adjOutInitial, initialUpdate: true, expectedMessage: 93, initialReplay: 9, receivedPeer: ibgpSrc, receivedGeneration: ibgpSrc.forwardGeneration.Load(), sourcePolicyEpoch: ibgpSrc.sourcePolicyEpoch.Load(), initialSourceState: PeerStateEstablished}, body))
	})
}

// TestBGPDrainReplayQueuedBehindForwards verifies that a drain replay queued
// through queueBehindForwards (when peer.withdrawBehindForwards() holds) still
// reads provenance from adj-out, tags changed paths, and withholds unchanged
// paths.
//
// VALIDATES: AC-9, round 3 I-2 — queueBehindForwards preserves ReplayDrain and
// adjOutExpected so the forward worker applies the same verdict and withhold as
// a direct write.
// PREVENTS: A queued drain replay losing its drain marker or provenance and
// re-sending unchanged reflected paths or tagging them wrongly.
func TestBGPDrainReplayQueuedBehindForwards(t *testing.T) {
	f := ownershipRailNew(t, nil)
	f.r.config = &Config{LocalAS: 65000}

	// Seed two paths in destination (iBGP): one eBGP-learned (needs tag+LP0), one iBGP-learned (reflected untouched).
	f.other.settings.PeerAS = 65000
	f.other.resolvedPeerAS.Store(65000)
	f.other.refreshForwardFacts()

	pEBGP := []byte{24, 198, 51, 70}
	pIBGP := []byte{24, 198, 51, 71}
	adjOutTestForward(t, f.destination, f.source, pEBGP, 101)
	adjOutTestForward(t, f.destination, f.other, pIBGP, 102)

	f.destination.adjOut.mu.Lock()
	var revEBGP, revIBGP uint64
	for _, e := range f.destination.adjOut.routes {
		switch e.owner.source {
		case f.source:
			revEBGP = e.revision
		case f.other:
			revIBGP = e.revision
		}
	}
	f.destination.adjOut.mu.Unlock()
	require.NotZero(t, revEBGP)
	require.NotZero(t, revIBGP)
	f.conn.reset()

	// Enable drain and hold replay fence so withdrawBehindForwards() == true.
	f.r.setDrainScope(drainTestScopeOn())
	f.destination.initialUpdateOwed.Store(true)
	require.True(t, f.destination.withdrawBehindForwards(), "precondition: peer must queue behind forwards")

	api := &reactorAPIAdapter{r: f.r}
	sel := selector.ParseDefault(f.destination.Settings().Address.String())

	// Queue drain replay for reflected iBGP path -> must be withheld and counted.
	ibgpBatch := adjOutBatch("198.51.71.0/24", drainTestNextHopIPv4)
	ibgpBatch.Replay = bgptypes.ReplayDrain
	ibgpBatch.SentOwnerMessage = revIBGP
	ibgpBatch.SourcePolicyEpoch = f.other.sourcePolicyEpoch.Load()
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, ibgpBatch, plugin.OperatorSender()))

	// Queue drain replay for eBGP-learned path -> must be written tagged + LP0.
	ebgpBatch := adjOutBatch("198.51.70.0/24", drainTestNextHopIPv4)
	ebgpBatch.Replay = bgptypes.ReplayDrain
	ebgpBatch.SentOwnerMessage = revEBGP
	ebgpBatch.SourcePolicyEpoch = f.source.sourcePolicyEpoch.Load()
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, ebgpBatch, plugin.OperatorSender()))

	// Nothing emitted yet while held behind replay fence.
	assert.Empty(t, drainTestParseFrames(t, f.conn.written()))

	// Release replay fence -> forward worker drains both queued drain replays.
	f.destination.initialUpdateOwed.Store(false)
	f.destination.wakeForwardOverflow()

	lowEventually(t, func() bool {
		return f.destination.drainReadvertised.Load() == 1 && f.destination.drainWithheld.Load() == 1
	}, "queued drain replays processed by forward worker")

	frames := drainTestParseFrames(t, f.conn.written())
	require.Len(t, frames, 1, "only the changed eBGP-learned path must reach the wire; reflected path withheld")
	assert.Equal(t, 1, drainTestCountGShut(t, frames[0]))
	gotLP, hasLP := drainTestLocalPref(t, frames[0])
	require.True(t, hasLP)
	assert.Equal(t, uint32(0), gotLP)
}

// TestBGPDrainWalkCut verifies AC-27 (c)/(d): the message-ID cut M separates
// pre-cut writes (<= M, replayed by the walk) from post-cut live writes (> M,
// already written under the new drain scope and skipped by the walk), and
// fwdBucketMerge preserves receivedPeer and never merges items of different
// sources.
//
// VALIDATES: AC-27 (c), (d); redesign 2026-10-14.
// PREVENTS: Duplicate re-advertisement of post-cut live writes or mixing
// provenances across sources in fwdBucketMerge.
func TestBGPDrainWalkCut(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	t.Run("message-ID cut separates pre-cut and post-cut writes", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "cut-ebgp", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
		}, ctxID)

		var receipts []uint64
		sess.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, _ []byte, wu *wireu.WireUpdate, _ bgpctx.ContextID, _ rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
			if wu != nil {
				receipts = append(receipts, wu.MessageID())
			}
			return false
		}

		// Write 1: BEFORE drain flag and cut.
		pPre := []byte{24, 198, 51, 1}
		require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil,
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pPre)))
		require.Len(t, receipts, 1)
		preMsgID := receipts[0]

		// Publish drain scope, take-and-release writeMu, read cut M.
		r.setDrainScope(drainTestScopeOn())
		sess.drainWriteBarrier()
		cut := currentMsgID()

		// Write 2: AFTER cut M -> already goes out tagged once!
		pPost := []byte{24, 198, 51, 2}
		require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil,
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pPost)))
		require.Len(t, receipts, 2)
		postMsgID := receipts[1]

		assert.LessOrEqual(t, preMsgID, cut, "pre-cut write receipt must be <= cut M (eligible for replay)")
		assert.Greater(t, postMsgID, cut, "post-cut write receipt must be > cut M (skipped by walk)")

		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 2)
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "pre-cut write went out undrained")
		assert.Equal(t, 1, drainTestCountGShut(t, frames[1]), "post-cut write went out tagged once")
	})

	t.Run("fwdBucketMerge keeps receivedPeer and never merges different sources", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		srcA := drainTestSourcePeer(t, r, "src-a", drainTestSourceEBGP, 65001, ctxID)
		srcB := drainTestSourcePeer(t, r, "src-b", drainTestSourceIBGP, 65000, ctxID)
		dst, _, _ := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "bucket-dst", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000,
		}, ctxID)

		// Byte-identical attributes across all items.
		attrs := drainTestAttrBlock(nil, nil)
		b1 := drainTestIPv4Body(nil, attrs, []byte{24, 198, 51, 1})
		b2 := drainTestIPv4Body(nil, attrs, []byte{24, 198, 51, 2})
		b3 := drainTestIPv4Body(nil, attrs, []byte{24, 198, 51, 3})
		b4 := drainTestIPv4Body(nil, attrs, []byte{24, 198, 51, 4})

		items := []fwdItem{
			{peer: dst, receivedPeer: srcA, receivedGeneration: 1, sourcePolicyEpoch: 1, rawBodies: [][]byte{b1}},
			{peer: dst, receivedPeer: srcA, receivedGeneration: 1, sourcePolicyEpoch: 1, rawBodies: [][]byte{b2}},
			{peer: dst, receivedPeer: srcB, receivedGeneration: 1, sourcePolicyEpoch: 1, rawBodies: [][]byte{b3}},
			{peer: dst, receivedPeer: srcB, receivedGeneration: 1, sourcePolicyEpoch: 1, rawBodies: [][]byte{b4}},
		}
		merged := fwdBucketMerge(items, fwdBucketMaxBodySize(false))

		var nonEmpty []fwdItem
		for i := range merged {
			if len(merged[i].rawBodies) > 0 {
				nonEmpty = append(nonEmpty, merged[i])
			}
		}
		require.Len(t, nonEmpty, 2, "must produce two separate merged bodies, never merging srcA with srcB")
		assert.Same(t, srcA, nonEmpty[0].receivedPeer, "first merged item keeps srcA")
		assert.Same(t, srcB, nonEmpty[1].receivedPeer, "second merged item keeps srcB")
	})
}

// TestBGPDrainSendCommunityMask verifies Q-11 (a): when send-community excludes
// standard communities, an eBGP destination stays untouched, its drain replay is
// withheld and counted withheld, and the operator warning is logged once per
// peer; an iBGP destination still receives LOCAL_PREF 0 without 65535:0, across
// both forward rails and the gated writer.
//
// VALIDATES: AC-9, Q-11 (a), round 4 I-5.
// PREVENTS: Sending 65535:0 to a peer whose config suppresses standard
// communities, spamming per-route warnings, or skipping LOCAL_PREF 0 on iBGP.
func TestBGPDrainSendCommunityMask(t *testing.T) {
	lp100 := uint32(100)

	t.Run("eBGP standard communities suppressed: untouched, withheld, logged once", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		f.destination.settings.Name = "ebgp-no-stdcomm"
		f.destination.settings.PeerAS = 65200
		f.destination.resolvedPeerAS.Store(65200)
		f.destination.settings.LocalAddress = netip.MustParseAddr("10.0.0.254")
		f.destination.settings.SendCommunity = []string{"extended"}
		f.destination.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
		f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
		f.destination.session.negotiated.PeerASN = 65200
		f.destination.refreshForwardFacts()

		// Seed route undrained for gate drain-replay check.
		p1 := []byte{24, 198, 51, 81}
		require.NoError(t, drainTestWriteWithItem(t, f.destination.session,
			&fwdItem{peer: f.destination, session: f.destination.session, originated: true}, nil,
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), p1)))
		entry, ok := adjOutTestEntry(f.destination)
		require.True(t, ok)
		f.conn.reset()

		f.r.setDrainScope(drainTestScopeOn())
		since := time.Now()

		// 1. Forward rail (reactorForwardRS): untouched, no 65535:0.
		fwdBody := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 82})
		update := f.publish(t, f.source, f.ctxID, fwdBody)
		_, dispatched := reactorForwardRS(f.r, update, f.id, f.source.Settings().Address, f.source)
		require.Equal(t, 1, dispatched)
		f.flush(t)
		lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "masked eBGP forward")
		assert.Equal(t, 0, drainTestCountGShut(t, drainTestParseFrames(t, f.conn.written())[0]))

		// 2. Gate drain replay (called twice): withheld both times, counted withheld, warning logged ONCE.
		f.conn.reset()
		for range 2 {
			item := &fwdItem{peer: f.destination, session: f.destination.session, originated: true, authority: adjOutExpected, expectedMessage: entry.revision}
			require.NoError(t, drainTestWriteWithItem(t, f.destination.session, item,
				map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()},
				drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), p1)))
		}
		assert.Empty(t, drainTestParseFrames(t, f.conn.written()), "masked eBGP drain replay must be withheld")
		assert.Equal(t, uint64(2), f.destination.drainWithheld.Load())
		assert.Zero(t, f.destination.drainReadvertised.Load())

		warns := drainTestRecentLogsSince(since, "does not send standard communities")
		matched := 0
		for i := range warns {
			if strings.Contains(warns[i].Message, "ebgp-no-stdcomm") {
				matched++
			}
		}
		assert.Equal(t, 1, matched, "suppression warning must be logged once per peer")
	})

	t.Run("iBGP standard communities suppressed: LOCAL_PREF 0 without 65535:0 on forward and gate", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		f.destination.settings.SendCommunity = []string{"none"}
		f.destination.refreshForwardFacts()
		f.r.setDrainScope(drainTestScopeOn())

		// 1. Forward rail (forwardUpdateCore): eBGP -> masked iBGP -> LOCAL_PREF 0, NO 65535:0.
		body1 := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), []byte{24, 198, 51, 83})
		update := f.publish(t, f.source, f.ctxID, body1)
		api := &reactorAPIAdapter{r: f.r}
		srcInfo := drainTestForwardSourceInfo(f.source, false)
		require.NoError(t, api.forwardUpdateCore(update, f.id, []*Peer{f.destination}, srcInfo))
		lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "masked iBGP forward")
		frames := drainTestParseFrames(t, f.conn.written())
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "masked iBGP must not carry 65535:0")
		lp, hasLP := drainTestLocalPref(t, frames[0])
		require.True(t, hasLP)
		assert.Equal(t, uint32(0), lp, "masked iBGP must still set LOCAL_PREF 0")

		// 2. Gate write (originated): LOCAL_PREF 0, NO 65535:0.
		f.conn.reset()
		body2 := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), []byte{24, 198, 51, 84})
		require.NoError(t, drainTestWriteWithItem(t, f.destination.session,
			&fwdItem{peer: f.destination, session: f.destination.session, originated: true}, nil, body2))
		frames = drainTestParseFrames(t, f.conn.written())
		require.Len(t, frames, 1)
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]))
		lp, hasLP = drainTestLocalPref(t, frames[0])
		require.True(t, hasLP)
		assert.Equal(t, uint32(0), lp)
	})
}

// TestBGPDrainOrderingNoLockHeld verifies B-2: RunStopDrain holds neither any
// peer's Session.writeMu, nor r.mu, nor any peer's adjOut.mu while waiting
// inside bgp-rib's DrainEventsApplied barrier.
//
// VALIDATES: B-2 — no lock held across DrainEventsApplied.
// PREVENTS: Deadlock between RunStopDrain and a concurrent writer or RIB event
// handler while waiting for bgp-rib to apply queued sent events.
func TestBGPDrainOrderingNoLockHeld(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	entered := make(chan struct{})
	release := make(chan struct{})
	exited := make(chan struct{})
	runnerName := "test-drain-nolock-rib"

	require.NoError(t, registry.Register(registry.Registration{
		Name:       runnerName,
		CLIHandler: func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			defer close(exited)
			mux := rpc.NewMuxConn(rpc.NewConn(conn, conn))
			defer func() { _ = mux.Close() }()
			for req := range mux.Requests() {
				switch req.Method {
				case "ze-plugin-callback:deliver-batch":
					select {
					case <-entered:
					default:
						close(entered)
					}
					<-release
					_ = mux.SendOK(context.Background(), req.ID)
				case "ze-plugin-callback:execute-command":
					_ = rpc.WriteDocumentAnswer(mux.AnswerWriter(context.Background()), req.ID, rpc.AnswerTail{}, nil)
				default:
					_ = mux.SendError(context.Background(), req.ID, "unexpected "+req.Method)
				}
			}
			return 0
		},
	}))

	proc := process.NewProcess(plugin.PluginConfig{
		Name:     "bgp-rib",
		Run:      runnerName,
		Internal: true,
		Encoder:  plugin.EncodingJSON,
	})
	require.NoError(t, proc.StartWithContext(t.Context()))
	require.NoError(t, proc.InitConns())
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		proc.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = proc.Wait(waitCtx)
		select {
		case <-exited:
		case <-waitCtx.Done():
		}
	})

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	res := srv.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{
		Name:    drainReplayCommand,
		Timeout: 5 * time.Second,
	}})
	require.Len(t, res, 1)
	require.True(t, res[0].OK)

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	r := New(&Config{LocalAS: 65000, DrainOnShutdownSec: 1})
	r.SetPluginServer(srv)
	peer, sess, _ := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name: "lock-check-peer", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
	}, ctxID)
	peersSlice := []*Peer{peer}
	r.peerList.Store(&peersSlice)

	// Queue an event so DrainEventsApplied blocks on release.
	require.True(t, proc.Deliver(process.EventDelivery{Output: `{"event":"hold"}`}))
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("stub bgp-rib did not receive held event")
	}

	drainDone := make(chan error, 1)
	go func() {
		drainDone <- r.RunStopDrain(t.Context(), 0, 5*time.Millisecond, time.Now().Add(5*time.Second))
	}()

	// Wait until RunStopDrain has published the drain scope (so it has passed step 2 and is in DrainEventsApplied).
	lowEventually(t, func() bool { return r.DrainScope().Router }, "RunStopDrain published drain scope")
	// Exercise writeMu, r.mu, and adjOut.mu while DrainEventsApplied is blocked.
	require.True(t, sess.writeMu.TryLock(), "Session.writeMu must NOT be held across DrainEventsApplied")
	sess.writeMu.Unlock()
	require.True(t, r.mu.TryLock(), "Reactor.mu must NOT be held across DrainEventsApplied")
	r.mu.Unlock()
	require.True(t, peer.adjOut.mu.TryLock(), "adjOut.mu must NOT be held across DrainEventsApplied")
	peer.adjOut.mu.Unlock()

	close(release)
	select {
	case runErr := <-drainDone:
		require.NoError(t, runErr)
	case <-time.After(5 * time.Second):
		t.Fatal("RunStopDrain did not finish after release")
	}
}

// TestBGPDrainGateCounters verifies every per-peer NLRI drain counter rule:
// direct and queueBehindForwards drain replays count identical admitted NLRIs;
// two-pass filtering counts each admitted NLRI once; withheld counts at the
// verdict; RFC 4271 §5.1.3 next-hop withhold, moved revision, table reset,
// refresh-kind, and epoch-0 drain replays outside a stop count in neither;
// single scope load per write; and owed-refusal delta counts owed refusals.
//
// VALIDATES: round 3 N-8, round 5 I-5/N-5/N-9, round 6 I-1, round 7 I-1.
// PREVENTS: Double-counting across filter passes, miscounting refused/refresh/
// epoch-0 writes as drain re-advertisements or withholds, or loading the drain
// scope twice per write.
func TestBGPDrainGateCounters(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	t.Run("direct vs queueBehindForwards, two-pass filter, withheld, refusals, refresh, epoch-0", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		f.r.config = &Config{LocalAS: 65000}
		f.destination.settings.PeerAS = 65200
		f.destination.resolvedPeerAS.Store(65200)
		f.destination.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
		f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
		f.destination.session.negotiated.PeerASN = 65200
		f.destination.refreshForwardFacts()

		dst := f.destination
		sess := dst.session
		api := &reactorAPIAdapter{r: f.r}
		sel := selector.ParseDefault(dst.Settings().Address.String())

		revOfPrefix := func(raw []byte) uint64 {
			dst.adjOut.mu.Lock()
			defer dst.adjOut.mu.Unlock()
			var scratch [64]byte
			k, kErr := adjOutKeyFor(bgpctx.Registry.Get(f.ctxID), family.IPv4Unicast, raw, false, scratch[:])
			require.NoError(t, kErr)
			e := dst.adjOut.routes[k]
			require.NotNil(t, e)
			return e.revision
		}

		// Install two originated prefixes under one UPDATE so they share revision R1.
		p1 := []byte{24, 198, 51, 1}
		p2 := []byte{24, 198, 51, 2}
		bothNLRI := append(append([]byte(nil), p1...), p2...)
		require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil,
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), bothNLRI)))

		rev1 := revOfPrefix(p1)
		require.NotZero(t, rev1)

		// Epoch 0 (scope never changed: EqualsReplaced == true): drain-marked replay
		// outside stop sends unchanged and leaves BOTH counters at 0 (direct and queued).
		f.conn.reset()
		epoch0Batch := adjOutBatch(drainTestPrefix1, drainTestNextHopIPv4)
		epoch0Batch.Replay = bgptypes.ReplayDrain
		epoch0Batch.SentOwnerMessage = rev1
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, epoch0Batch, plugin.OperatorSender()))
		assert.Len(t, drainTestParseFrames(t, f.conn.written()), 1)
		assert.Equal(t, 0, drainTestCountGShut(t, drainTestParseFrames(t, f.conn.written())[0]))
		assert.Zero(t, dst.drainReadvertised.Load())
		assert.Zero(t, dst.drainWithheld.Load())

		// Same epoch-0 check through queueBehindForwards.
		rev1Queued := revOfPrefix(p1)
		f.conn.reset()
		dst.initialUpdateOwed.Store(true)
		epoch0Queued := adjOutBatch(drainTestPrefix1, drainTestNextHopIPv4)
		epoch0Queued.Replay = bgptypes.ReplayDrain
		epoch0Queued.SentOwnerMessage = rev1Queued
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, epoch0Queued, plugin.OperatorSender()))
		dst.initialUpdateOwed.Store(false)
		dst.wakeForwardOverflow()
		lowEventually(t, func() bool { return len(drainTestParseFrames(t, f.conn.written())) == 1 }, "epoch-0 queued drain replay")
		assert.Equal(t, 0, drainTestCountGShut(t, drainTestParseFrames(t, f.conn.written())[0]))
		assert.Zero(t, dst.drainReadvertised.Load())
		assert.Zero(t, dst.drainWithheld.Load())

		// Seed two fresh prefixes p3 and p4 in one UPDATE so holdsLocal cannot
		// suppress either and both share the exact same revision rev2.
		p3 := []byte{24, 198, 51, 3}
		p4 := []byte{24, 198, 51, 4}
		pairNLRI := append(append([]byte(nil), p3...), p4...)
		require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil,
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), pairNLRI)))
		rev2 := revOfPrefix(p3)
		require.Equal(t, rev2, revOfPrefix(p4), "p3 and p4 must share one revision before mixed two-pass test")

		// Now enable drain (epoch 1).
		f.r.setDrainScope(drainTestScopeOn())

		// Direct drain replay of [p3, p4] + pMissing (first pass removes pMissing, triggers second pass):
		// must count exactly 2 (each admitted NLRI once, NOT 4!).
		pMissing := []byte{24, 198, 51, 99}
		mixedNLRI := append(append([]byte(nil), pairNLRI...), pMissing...)
		mixedItem := &fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: rev2}
		require.NoError(t, drainTestWriteWithItem(t, sess, mixedItem,
			map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), mixedNLRI)))
		assert.Equal(t, uint64(2), dst.drainReadvertised.Load(), "two-pass filter must count each admitted NLRI once")

		// Refresh-kind write: counted in NEITHER.
		rev3 := revOfPrefix(p3)
		refreshItem := &fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: rev3}
		require.NoError(t, drainTestWriteWithItem(t, sess, refreshItem,
			map[string]any{metaKeyReplay: bgptypes.ReplayRefresh.MetaValue()},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), p3)))
		assert.Equal(t, uint64(2), dst.drainReadvertised.Load(), "refresh replay must not increment drainReadvertised")
		assert.Zero(t, dst.drainWithheld.Load())

		// Advance p3's revision with a fresh non-replay originated UPDATE
		// carrying a distinct community so holdsLocal does not suppress it,
		// then verify that a drain replay carrying stale rev2 is refused and
		// counted in NEITHER counter.
		require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil,
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, []attribute.Community{0x00640001}), p3)))
		revMoved := revOfPrefix(p3)
		require.NotEqual(t, rev2, revMoved, "non-replay update must advance p3 revision")

		movedItem := &fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: rev2}
		require.NoError(t, drainTestWriteWithItem(t, sess, movedItem,
			map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()},
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), p3)))
		assert.Equal(t, uint64(2), dst.drainReadvertised.Load(), "moved revision must not increment drainReadvertised")
		assert.Zero(t, dst.drainWithheld.Load(), "moved revision must not increment drainWithheld")

		// The worker clears its pending count after it wrote the queued replay. A
		// withdrawal sent before that is queued behind it, not written at once.
		lowEventually(t, func() bool { return !dst.withdrawBehindForwards() }, "the queued replay is settled")

		// RFC 4271 Section 5.1.3 next-hop withhold (next hop == peer's own address): counted in NEITHER.
		nhOwnBatch := adjOutBatch("198.51.3.0/24", dst.Settings().Address.String())
		nhOwnBatch.Replay = bgptypes.ReplayDrain
		nhOwnBatch.SentOwnerMessage = revMoved
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, nhOwnBatch, plugin.OperatorSender()))
		assert.Equal(t, uint64(2), dst.drainReadvertised.Load(), "RFC 4271 §5.1.3 next-hop withhold must not count re-advertised")
		assert.Zero(t, dst.drainWithheld.Load(), "RFC 4271 §5.1.3 next-hop withhold must not count withheld")

		// The version the peer held leaves it (RFC 4271 Section 9.1.3), so a replay
		// under its receipt has nothing to repeat. The route is announced again first.
		bodies := updateBodies(t, f.conn.written())
		require.NotEmpty(t, bodies)
		requireBareWithdrawal(t, p3, bodies[len(bodies)-1])
		require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil,
			drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), p3)))
		assert.Equal(t, uint64(2), dst.drainReadvertised.Load(), "a new announcement is no drain replay")

		// QueueBehindForwards drain replay counts the same 1 NLRI as a direct write.
		dst.initialUpdateOwed.Store(true)
		qBatch := adjOutBatch("198.51.3.0/24", drainTestNextHopIPv4)
		qBatch.Replay = bgptypes.ReplayDrain
		qBatch.SentOwnerMessage = revOfPrefix(p3)
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), sel, qBatch, plugin.OperatorSender()))
		dst.initialUpdateOwed.Store(false)
		dst.wakeForwardOverflow()
		lowEventually(t, func() bool { return dst.drainReadvertised.Load() == 3 }, "queued drain replay increments drainReadvertised by 1")
	})

	t.Run("single scope load per write: flag flip between write 1 and write 2 affects write 2 only", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000})
		dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
			Name: "single-load", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
		}, ctxID)
		p1 := []byte{24, 198, 51, 10}
		p2 := []byte{24, 198, 51, 11}
		item := &fwdItem{peer: dst, session: sess, originated: true}

		require.NoError(t, drainTestWriteWithItem(t, sess, item, nil, drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), p1)))
		r.setDrainScope(drainTestScopeOn())
		require.NoError(t, drainTestWriteWithItem(t, sess, item, nil, drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), p2)))

		frames := drainTestParseFrames(t, conn.written())
		require.Len(t, frames, 2)
		assert.Equal(t, 0, drainTestCountGShut(t, frames[0]), "write 1 before flag must be undrained")
		assert.Equal(t, 1, drainTestCountGShut(t, frames[1]), "write 2 after flag must be drained")
	})
}

// TestBGPDrainReplayWithholdsUnchanged verifies AC-9, AC-27 (e), and RFC 4271
// Section 9.2 duplicate suppression: a drain-marked replay whose f change under
// the current scope equals its change under the replaced scope is withheld and
// counted (untouched cells, masked eBGP, U already carrying 65535:0 toward eBGP,
// U already carrying 65535:0 + LOCAL_PREF 0 toward iBGP, 65535:0 not last kept
// in place); refresh replay without the drain marker re-sends everything.
//
// VALIDATES: AC-9, AC-27 (e), RFC 4271 Section 9.2, redesign 2026-10-14.
// PREVENTS: Sending duplicate UPDATEs during drain for paths that already hold
// their drained wire form, reordering 65535:0 when present, or withholding
// ordinary ROUTE-REFRESH replays.
func TestBGPDrainReplayWithholdsUnchanged(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	lp0 := uint32(0)
	lp100 := uint32(100)
	gshutNotLast := []attribute.Community{attribute.CommunityGracefulShutdown, 0x00640001}

	r := New(&Config{LocalAS: 65000})
	ibgpSrc := drainTestSourcePeer(t, r, "wh-ibgp-src", drainTestSourceIBGP, 65000, ctxID)
	ebgpSrc := drainTestSourcePeer(t, r, "wh-ebgp-src", drainTestSourceEBGP, 65001, ctxID)

	seedAndReplay := func(t *testing.T, settings *PeerSettings, src *Peer, body []byte, replay bgptypes.ReplayKind) (*Peer, [][]byte) {
		t.Helper()
		r.setDrainScope(drainverdict.Scope{})
		dst, sess, conn := drainTestEstablishedPeer(t, r, settings, ctxID)
		if src == nil {
			require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, body))
		} else {
			require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{
				peer: dst, session: sess, authority: adjOutForwarded,
				receivedPeer: src, receivedGeneration: src.forwardGeneration.Load(),
				sourcePolicyEpoch: src.sourcePolicyEpoch.Load(),
			}, nil, body))
		}
		entry, ok := adjOutTestEntry(dst)
		require.True(t, ok)
		conn.reset()

		r.setDrainScope(drainTestScopeOn())
		item := &fwdItem{
			peer: dst, session: sess, originated: true,
			authority: adjOutExpected, expectedMessage: entry.revision,
		}
		if src != nil {
			item.sourcePolicyEpoch = src.sourcePolicyEpoch.Load()
		}
		require.NoError(t, drainTestWriteWithItem(t, sess, item, map[string]any{metaKeyReplay: replay.MetaValue()}, body))
		return dst, drainTestParseFrames(t, conn.written())
	}

	p := []byte{24, 198, 51, 55}

	t.Run("untouched reflected iBGP->iBGP withheld", func(t *testing.T) {
		body := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), p)
		dst, frames := seedAndReplay(t, &PeerSettings{Name: "wh-rr", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000}, ibgpSrc, body, bgptypes.ReplayDrain)
		assert.Empty(t, frames)
		assert.Equal(t, uint64(1), dst.drainWithheld.Load())
	})

	t.Run("untouched RS client eBGP->RS withheld", func(t *testing.T) {
		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), p)
		dst, frames := seedAndReplay(t, &PeerSettings{Name: "wh-rs", Address: netip.MustParseAddr(drainTestPeerRSAddr), LocalAS: 65000, PeerAS: 65100, RSClient: true}, ebgpSrc, body, bgptypes.ReplayDrain)
		assert.Empty(t, frames)
		assert.Equal(t, uint64(1), dst.drainWithheld.Load())
	})

	t.Run("masked eBGP withheld", func(t *testing.T) {
		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), p)
		dst, frames := seedAndReplay(t, &PeerSettings{Name: "wh-mask", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100, SendCommunity: []string{"none"}}, nil, body, bgptypes.ReplayDrain)
		assert.Empty(t, frames)
		assert.Equal(t, uint64(1), dst.drainWithheld.Load())
	})

	t.Run("U already carrying 65535:0 (not last) toward eBGP withheld", func(t *testing.T) {
		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, gshutNotLast), p)
		dst, frames := seedAndReplay(t, &PeerSettings{Name: "wh-ebgp-has", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100}, nil, body, bgptypes.ReplayDrain)
		assert.Empty(t, frames)
		assert.Equal(t, uint64(1), dst.drainWithheld.Load())
	})

	t.Run("U already carrying 65535:0 + LOCAL_PREF 0 toward iBGP withheld", func(t *testing.T) {
		body := drainTestIPv4Body(nil, drainTestAttrBlock(&lp0, gshutNotLast), p)
		dst, frames := seedAndReplay(t, &PeerSettings{Name: "wh-ibgp-has", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000}, nil, body, bgptypes.ReplayDrain)
		assert.Empty(t, frames)
		assert.Equal(t, uint64(1), dst.drainWithheld.Load())
	})

	t.Run("U carrying 65535:0 not last + LOCAL_PREF 100 toward iBGP keeps 65535:0 in place and lowers LP to 0", func(t *testing.T) {
		body := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, gshutNotLast), p)
		dst, frames := seedAndReplay(t, &PeerSettings{Name: "wh-ibgp-lp100", Address: netip.MustParseAddr(drainTestPeerIBGPAddr), LocalAS: 65000, PeerAS: 65000}, nil, body, bgptypes.ReplayDrain)
		require.Len(t, frames, 1)
		assert.Equal(t, gshutNotLast, drainTestCommunities(t, frames[0]), "65535:0 not last must stay in place with no duplicate")
		gotLP, hasLP := drainTestLocalPref(t, frames[0])
		require.True(t, hasLP)
		assert.Equal(t, uint32(0), gotLP)
		assert.Equal(t, uint64(1), dst.drainReadvertised.Load())
	})

	t.Run("refresh replay without drain marker re-sends everything", func(t *testing.T) {
		body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, gshutNotLast), p)
		dst, frames := seedAndReplay(t, &PeerSettings{Name: "wh-refresh", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100}, nil, body, bgptypes.ReplayRefresh)
		require.Len(t, frames, 1, "refresh replay must never be withheld")
		assert.Equal(t, gshutNotLast, drainTestCommunities(t, frames[0]))
		assert.Zero(t, dst.drainWithheld.Load())
		assert.Zero(t, dst.drainReadvertised.Load())
	})
}

// TestBGPDrainReceiptWithoutProvenanceWarns verifies that a receipt write none
// of whose keys has a matching adj-out entry resolves to ProvenanceNone, logs a
// warning naming the peer, is never classed as originated, and leaves drain
// counters unchanged.
//
// VALIDATES: A-18, AC-9 — unknown receipt provenance refuses to guess origination.
// PREVENTS: Silently treating a missing adj-out owner as originated and tagging
// routes that should remain untouched.
func TestBGPDrainReceiptWithoutProvenanceWarns(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000})
	r.setDrainScope(drainTestScopeOn())
	dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name: "orphan-receipt-peer", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
	}, ctxID)

	body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 95})
	item := &fwdItem{peer: dst, session: sess, originated: true, authority: adjOutExpected, expectedMessage: 123456}

	since := time.Now()
	require.NoError(t, drainTestWriteWithItem(t, sess, item, map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()}, body))

	assert.Empty(t, drainTestParseFrames(t, conn.written()))
	assert.Zero(t, dst.drainReadvertised.Load())
	assert.Zero(t, dst.drainWithheld.Load())

	warns := drainTestRecentLogsSince(since, "unknown provenance")
	found := false
	for i := range warns {
		attrs, aErr := warns[i].Attributes()
		if aErr == nil && attrs["peer"] == "orphan-receipt-peer" {
			found = true
			break
		}
	}
	assert.True(t, found, "must log warning naming peer on unknown receipt provenance")
}

// TestBGPDrainIBGPLocalPrefZero verifies AC-9: toward both RR-client (I1) and
// non-client (I2) iBGP peers, originated and eBGP-learned paths get 65535:0 and
// LOCAL_PREF 0 (both when LOCAL_PREF was 100 and when absent), while iBGP paths
// reflected from I2 to I1 keep their LOCAL_PREF and get no 65535:0.
//
// VALIDATES: AC-9 — iBGP LOCAL_PREF 0 and route-reflection preservation.
// PREVENTS: Dropping LOCAL_PREF 0 on iBGP non-clients or rewriting reflected
// paths' LOCAL_PREF to 0.
func TestBGPDrainIBGPLocalPrefZero(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000})
	r.setDrainScope(drainTestScopeOn())
	ebgpSrc := drainTestSourcePeer(t, r, "e1", drainTestSourceEBGP, 65001, ctxID)
	i2Src := drainTestSourcePeer(t, r, "i2-src", drainTestSourceIBGP, 65000, ctxID)

	i1, i1Sess, i1Conn := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name: "i1-rr-client", Address: netip.MustParseAddr("192.0.2.61"), LocalAS: 65000, PeerAS: 65000, RouteReflectorClient: true,
	}, ctxID)
	i2, i2Sess, i2Conn := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name: "i2-non-client", Address: netip.MustParseAddr("192.0.2.62"), LocalAS: 65000, PeerAS: 65000,
	}, ctxID)

	lp100 := uint32(100)
	origWithLP := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), []byte{24, 198, 51, 1})
	origNoLP := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 2})
	ebgpPath := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), []byte{24, 198, 51, 3})
	reflPath := drainTestIPv4Body(nil, drainTestAttrBlock(&lp100, nil), []byte{24, 198, 51, 4})

	for _, target := range []struct {
		name string
		peer *Peer
		sess *Session
		conn *recordingConn
	}{
		{"I1-rr-client", i1, i1Sess, i1Conn},
		{"I2-non-client", i2, i2Sess, i2Conn},
	} {
		require.NoError(t, drainTestWriteWithItem(t, target.sess, &fwdItem{peer: target.peer, session: target.sess, originated: true}, nil, origWithLP))
		require.NoError(t, drainTestWriteWithItem(t, target.sess, &fwdItem{peer: target.peer, session: target.sess, originated: true}, nil, origNoLP))
		require.NoError(t, drainTestWriteWithItem(t, target.sess, &fwdItem{
			peer: target.peer, session: target.sess, authority: adjOutForwarded,
			receivedPeer: ebgpSrc, receivedGeneration: ebgpSrc.forwardGeneration.Load(),
			sourcePolicyEpoch: ebgpSrc.sourcePolicyEpoch.Load(),
		}, nil, ebgpPath))

		frames := drainTestParseFrames(t, target.conn.written())
		require.Len(t, frames, 3, target.name)
		for idx, frame := range frames {
			assert.Equal(t, 1, drainTestCountGShut(t, frame), "%s frame %d", target.name, idx)
			lp, hasLP := drainTestLocalPref(t, frame)
			require.True(t, hasLP, "%s frame %d", target.name, idx)
			assert.Equal(t, uint32(0), lp, "%s frame %d", target.name, idx)
		}
	}

	// Reflected iBGP path from I2 to I1 stays untouched and keeps LOCAL_PREF 100.
	i1Conn.reset()
	require.NoError(t, drainTestWriteWithItem(t, i1Sess, &fwdItem{
		peer: i1, session: i1Sess, authority: adjOutForwarded,
		receivedPeer: i2Src, receivedGeneration: i2Src.forwardGeneration.Load(),
		sourcePolicyEpoch: i2Src.sourcePolicyEpoch.Load(),
	}, nil, reflPath))
	reflFrames := drainTestParseFrames(t, i1Conn.written())
	require.Len(t, reflFrames, 1)
	assert.Equal(t, 0, drainTestCountGShut(t, reflFrames[0]))
	lp, hasLP := drainTestLocalPref(t, reflFrames[0])
	require.True(t, hasLP)
	assert.Equal(t, uint32(100), lp)
}

// TestBGPDrainSessionUpDuringDrainTagged verifies AC-21: a peer that reaches
// Established while the drain scope is already active receives its initial
// table tagged per AC-9, and receives Cease 6/2 at teardown.
//
// VALIDATES: AC-21 — late-establishing sessions during drain get tagged initial
// routes and Cease 6/2 on shutdown.
// PREVENTS: A session coming up mid-drain receiving untagged routes until Cease.
func TestBGPDrainSessionUpDuringDrainTagged(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000})
	// Drain is ALREADY active before the peer reaches Established.
	r.setDrainScope(drainTestScopeOn())

	peer, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name:    "late-up-ebgp",
		Address: netip.MustParseAddr(drainTestPeerEBGPAddr),
		LocalAS: 65000,
		PeerAS:  65100,
		StaticRoutes: []StaticRoute{{
			Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
			NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr(drainTestNextHopIPv4)),
		}},
	}, ctxID)

	// Trigger initial route sync for the newly Established session.
	sess.sendingInitialRoutes.Store(1)
	peer.sendInitialRoutes(sess)

	frames := drainTestParseFrames(t, conn.written())
	require.GreaterOrEqual(t, len(frames), 1, "initial table UPDATE must be sent")
	assert.Equal(t, 1, drainTestCountGShut(t, frames[0]), "initial table route sent during drain must carry 65535:0")

	// End of drain: teardown sends Cease 6/2 (Administrative Shutdown).
	conn.reset()
	require.NoError(t, sess.sendNotificationWithin(conn, message.NotifyCease, message.NotifyCeaseAdminShutdown, nil, time.Second))
	raw := conn.written()
	require.GreaterOrEqual(t, len(raw), message.HeaderLen+2)
	assert.Equal(t, byte(msgtype.TypeNOTIFICATION), raw[18])
	assert.Equal(t, byte(message.NotifyCease), raw[19])
	assert.Equal(t, message.NotifyCeaseAdminShutdown, raw[20])
}

// TestBGPDrainZeroWaitNoReadvertise verifies AC-10: with drain-on-shutdown at 0
// or unset, DrainOnShutdown() is 0, no drain scope is active, routes go out
// unchanged, and no re-advertisement or drain wait occurs.
//
// VALIDATES: AC-10 — zero wait disables drain re-advertisement and wait.
// PREVENTS: Unexpectedly tagging routes or delaying shutdown when
// drain-on-shutdown is 0 or unset.
func TestBGPDrainZeroWaitNoReadvertise(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000, DrainOnShutdownSec: 0})
	assert.Equal(t, time.Duration(0), r.DrainOnShutdown())
	assert.False(t, r.DrainScope().Router)
	assert.Equal(t, time.Duration(0), bgpDrainWaitDuration(0, time.Now().Add(time.Minute), time.Now()))

	dst, sess, conn := drainTestEstablishedPeer(t, r, &PeerSettings{
		Name: "zero-wait-ebgp", Address: netip.MustParseAddr(drainTestPeerEBGPAddr), LocalAS: 65000, PeerAS: 65100,
	}, ctxID)
	body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 9})
	require.NoError(t, drainTestWriteWithItem(t, sess, &fwdItem{peer: dst, session: sess, originated: true}, nil, body))

	frames := drainTestParseFrames(t, conn.written())
	require.Len(t, frames, 1)
	assert.Equal(t, body, frames[0], "with wait 0, writes must go out unchanged")
	assert.Zero(t, dst.drainReadvertised.Load())
	assert.Zero(t, dst.drainWithheld.Load())
}

// TestDrainReplayRefusedAtOwedKey verifies the Blast Radius interaction with
// spec-bgp-rs-replacement-on-withdrawal: a drain-marked receipt replay arriving
// during an owed window is refused at the owed key, increments the destination
// peer's owedRefused counter by 1, moves neither drain counter, and the
// subsequent replacement written through queueRecovery -> forwardUpdateCore is
// tagged per the drain verdict.
//
// VALIDATES: Blast Radius rs-replacement interaction; AC-9; round 5 I-6.
// PREVENTS: A drain replay re-advertising a withdrawn path during an owed
// window (black hole) or miscounting an owed refusal as re-advertised/withheld.
func TestDrainReplayRefusedAtOwedKey(t *testing.T) {
	rail := newOwedRail(t)
	other := adjOutTestOtherSource(rail.r, rail.source)
	originalOther := captureRecoveryFixtureOrigin(t, other, recoveryFixtureSession(t, other, rail.source.sendCtxID), rail.source.sendCtxID)
	attachRecoveryOwner(t, rail.r, rail.source, other)

	p := []byte{24, 192, 0, 2}
	adjOutTestForward(t, rail.destination, rail.source, p, 11)
	entry, held := adjOutTestEntry(rail.destination)
	require.True(t, held)
	rev := entry.revision

	// Owner withdraws P -> P enters the owed window; recovery worker blocks on rail.release.
	rail.forward(t, true, p)
	req := rail.request(t)
	require.Len(t, req.Keys, 1)
	require.Equal(t, p, req.Keys[0].NLRI)
	require.Len(t, rail.owed(), 1)

	// Enable drain during the owed window and snapshot counters.
	rail.r.setDrainScope(drainTestScopeOn())
	beforeWire := len(drainTestParseFrames(t, rail.conn.written()))
	owedBefore := rail.destination.owedRefused.Load()
	readvBefore := rail.destination.drainReadvertised.Load()
	withheldBefore := rail.destination.drainWithheld.Load()

	// Send a drain-marked receipt replay for the owed key P -> MUST be refused!
	sess := rail.destination.currentSession()
	replayItem := &fwdItem{
		peer:              rail.destination,
		session:           sess,
		originated:        true,
		authority:         adjOutExpected,
		expectedMessage:   rev,
		sourcePolicyEpoch: rail.source.sourcePolicyEpoch.Load(),
	}
	replayBody := ownershipRailBody(family.IPv4Unicast, false, p, 0)
	require.NoError(t, drainTestWriteWithItem(t, sess, replayItem, map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()}, replayBody))

	// Refused at owed key: nothing written, owedRefused delta == 1, neither drain counter moved.
	assert.Len(t, drainTestParseFrames(t, rail.conn.written()), beforeWire, "drain replay of owed key must emit nothing")
	assert.Equal(t, uint64(1), rail.destination.owedRefused.Load()-owedBefore, "owedRefused delta must count the refused drain replay")
	assert.Equal(t, uint64(0), rail.destination.drainReadvertised.Load()-readvBefore, "owed refusal must not increment drainReadvertised")
	assert.Equal(t, uint64(0), rail.destination.drainWithheld.Load()-withheldBefore, "owed refusal must not increment drainWithheld")

	// Release recovery with replacement from eBGP source `other` -> written via
	// queueRecovery -> forwardUpdateCore -> writeUpdateBody and tagged per verdict (eBGP -> iBGP = tag + LP0).
	rail.release <- owedSurvivorMessage(originalOther, other.sourcePolicyEpoch.Load(), p, 21)
	lowEventually(t, func() bool { return len(rail.owed()) == 0 }, "replacement round settled")

	afterFrames := drainTestParseFrames(t, rail.conn.written())[beforeWire:]
	require.Len(t, afterFrames, 1, "replacement write must reach the wire")
	assert.Equal(t, 1, drainTestCountGShut(t, afterFrames[0]), "replacement write during drain must carry 65535:0")
	gotLP, hasLP := drainTestLocalPref(t, afterFrames[0])
	require.True(t, hasLP, "eBGP->iBGP replacement during drain must carry LOCAL_PREF 0")
	assert.Equal(t, uint32(0), gotLP)
}
