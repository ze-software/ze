// Design: docs/architecture/plugin/rib-storage-design.md — BGP stop-drain RIB replay and undrained U storage
// RFC: standards/rfc/short/rfc8326.md — Section 4.2 graceful shutdown re-advertisement
// RFC: standards/rfc/short/rfc4271.md — Section 9.2 duplicate suppression (cut skip)
// Related: rib_drain.go — drainReplayCommand, drainReplayWalk, collectGroupedRibOutRoutesForDrainLocked
package rib

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	bgpformat "github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func buildDrainTestBody(attrs, nlri []byte) []byte {
	body := make([]byte, 4+len(attrs)+len(nlri))
	binary.BigEndian.PutUint16(body[2:4], uint16(len(attrs)))
	copy(body[4:], attrs)
	copy(body[4+len(attrs):], nlri)
	return body
}

func makeDrainTestAttrs(localPref uint32) []byte {
	var lp [4]byte
	binary.BigEndian.PutUint32(lp[:], localPref)
	return []byte{
		0x40, 1, 1, 0, // ORIGIN IGP
		0x40, 2, 0, // AS_PATH empty
		0x40, 3, 4, 192, 0, 2, 1, // NEXT_HOP 192.0.2.1
		0x40, 5, 4, lp[0], lp[1], lp[2], lp[3], // LOCAL_PREF
	}
}

// TestRIBDrainReplayCommand verifies the hidden command declaration, write-lock
// epoch snapshot checks, cut M filtering, replay:drain metadata, answer shape,
// and absence of follow-up writes from handleSent.
//
// VALIDATES: request bgp rib drain-replay is declared, hidden by the ze:hidden
// of its node, and handled;
// older epochs are refused naming the command, carried epoch, and stored epoch;
// equal and newer epochs (generation first, then counter) are accepted; entries
// with MsgID > cut are skipped; both ordinary and non-ordinary up peers are
// walked; down peers are skipped; every replay command carries meta["replay"] =
// "drain" and sent-owner-message without BoRR/EoRR; handleSent queues no follow-up.
// PREVENTS: Reordered drain walks running out of order, duplicate re-sends of
// routes written above cut M, or BoRR/EoRR purging withheld paths during drain.
func TestRIBDrainReplayCommand(t *testing.T) {
	// 1. Verify the declaration, the hidden node and dispatch registration.
	foundDecl := false
	for _, decl := range commandDecls() {
		if decl.Name == cmdDrainReplay {
			foundDecl = true
			assert.Equal(t, shapeMap, decl.Shape)
		}
	}
	require.True(t, foundDecl, "request bgp rib drain-replay must be in commandDecls()")
	assertHiddenCommandNode(t, ribCommandTree(t), cmdDrainReplay)
	require.NotNil(t, registeredCommands[cmdDrainReplay], "request bgp rib drain-replay must be registered")

	r := newTestRIBManager(t)
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))

	// Peer 1: up, ordinary destination (refreshOrdinary = true).
	peer1 := netip.MustParseAddr("192.0.2.10")
	r.peerMeta[1] = &peerMetadata{Address: peer1, Session: 101, refreshOwner: 1, refreshSession: 101, refreshOrdinary: true}
	r.peerUp[1] = true

	// Peer 2: up, non-ordinary destination (RS/RR style).
	peer2 := netip.MustParseAddr("192.0.2.20")
	r.peerMeta[2] = &peerMetadata{Address: peer2, Session: 202, refreshOwner: 2, refreshSession: 202}
	r.peerUp[2] = true

	// Peer 3: down destination (must be skipped).
	peer3 := netip.MustParseAddr("192.0.2.30")
	r.peerMeta[3] = &peerMetadata{Address: peer3, Session: 303, refreshOwner: 3, refreshSession: 303}
	r.peerUp[3] = false

	var recorded []struct {
		cmd  string
		meta map[string]any
	}
	var markers []string
	r.dispatchHook = func(cmd string) { markers = append(markers, cmd) }
	r.updateHook = func(cmd string, meta map[string]any) {
		if cmd == "update cursor done" {
			return
		}
		recorded = append(recorded, struct {
			cmd  string
			meta map[string]any
		}{cmd: cmd, meta: meta})
	}

	sendEvent := func(owner, session, msgID uint64, peer netip.Addr, prefixByte byte) {
		body := buildDrainTestBody(makeDrainTestAttrs(100), []byte{24, 198, 51, prefixByte})
		wu := wireu.NewWireUpdate(body, ctxID)
		aw, err := wu.Attrs()
		require.NoError(t, err)
		r.handleSentStructured(&rpc.StructuredEvent{
			PeerAddress: peer.String(), PeerOwner: owner, DestinationSession: session,
			MessageID:  msgID,
			RawMessage: &bgptypes.RawMessage{WireUpdate: wu, AttrsWire: aw},
		})
	}

	// Seed ribOut: MsgIDs 5 and 10 (<= cut 10), MsgID 15 (> cut 10), and a down peer entry.
	sendEvent(1, 101, 5, peer1, 1)
	sendEvent(1, 101, 15, peer1, 2)
	sendEvent(2, 202, 10, peer2, 3)
	sendEvent(3, 303, 4, peer3, 4)

	// handleSentStructured must queue zero follow-up replay commands.
	assert.Empty(t, recorded, "handleSentStructured must queue no follow-up commands")

	// First walk: generation 0 epoch 1 cut 10 -> replays MsgID 5 (peer 1) and MsgID 10 (peer 2),
	// skips MsgID 15 (> cut 10) and peer 3 (down).
	status, answer, err := r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "1", "cut", "10"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	assert.Empty(t, markers, "drain replay must emit no BoRR/EoRR markers")

	ansMap, ok := answer.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 2, ansMap["resent"])
	assert.Equal(t, 0, ansMap["refused"])
	assert.Equal(t, 2, ansMap["peers"])
	require.Len(t, recorded, 2)
	for _, rec := range recorded {
		assert.Equal(t, metaReplayDrain, rec.meta[metaKeyReplay])
		assert.NotEmpty(t, rec.meta[bgptypes.SentOwnerMessageMeta])
		assert.NotContains(t, rec.meta, bgptypes.PrePolicyRailMeta, "drain replay sends U directly without pre-policy metadata")
	}

	// Equal epoch (generation 0 epoch 1) with cut 0 is accepted and replays all 3 up-peer entries.
	recorded = nil
	status, answer, err = r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "1", "cut", "0"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok = answer.(map[string]any)
	require.True(t, ok, "drain replay answer is %T, want map[string]any", answer)
	assert.Equal(t, 3, ansMap["resent"])
	assert.Equal(t, 2, ansMap["peers"])

	// Newer epoch (generation 0 epoch 2) is accepted and advances snapshot epoch.
	recorded = nil
	status, _, err = r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "2", "cut", "0"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	// Older epoch (generation 0 epoch 1) is refused, naming command, carried epoch, and stored epoch.
	recorded = nil
	status, _, err = r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "1", "cut", "0"})
	require.Error(t, err)
	assert.Equal(t, statusError, status)
	assert.Contains(t, err.Error(), cmdDrainReplay)
	assert.Contains(t, err.Error(), "generation 0 epoch 1")
	assert.Contains(t, err.Error(), "generation 0 epoch 2")
	assert.Contains(t, err.Error(), "ze show rib bgp | status")
	assert.Empty(t, recorded, "refused older epoch must dispatch no commands")

	// Higher generation (generation 1 epoch 0) beats (generation 0 epoch 2).
	recorded = nil
	status, _, err = r.handleCommand(cmdDrainReplay, "", []string{"generation", "1", "epoch", "0", "cut", "0"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	// Lower generation with higher counter (generation 0 epoch 99) is older than (1, 0) and refused.
	recorded = nil
	status, _, err = r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "99", "cut", "0"})
	require.Error(t, err)
	assert.Equal(t, statusError, status)
	assert.Contains(t, err.Error(), "generation 0 epoch 99")
	assert.Contains(t, err.Error(), "generation 1 epoch 0")
	assert.Empty(t, recorded)

	// Invalid arguments are refused.
	status, _, err = r.handleCommand(cmdDrainReplay, "", []string{"generation", "0"})
	require.Error(t, err)
	assert.Equal(t, statusError, status)
}

// TestRIBDrainWalkIncludesIneligible proves A-13: the drain walk skips NO entry
// for RPKI eligibility or ConfigStatic, because every entry in ribOut is
// already advertised on the peer and the drain only re-tags it.
//
// VALIDATES: A-13 — both an RPKI-refused forwarded entry and a ConfigStatic
// entry are replayed by request bgp rib drain-replay, even while validation
// refuses the forwarded entry on ordinary outboundResend and peer-up replay
// skips ConfigStatic.
// PREVENTS: Leaving an advertised route untagged during stop drain because its
// RPKI status changed or it came from static config.
func TestRIBDrainWalkIncludesIneligible(t *testing.T) {
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
	ribevents.RegisterValidationLookup(func(route ribevents.ValidationRoute, _ uint64) bool {
		// Refuse 198.51.100.0/24 from source 192.0.2.50.
		return route.Prefix != netip.MustParsePrefix("198.51.100.0/24")
	}, func(ribevents.ValidationRoute) bool { return true })

	r := newTestRIBManager(t)
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	peer := netip.MustParseAddr("192.0.2.10")
	r.peerMeta[1] = &peerMetadata{Address: peer, Session: 11}
	r.peerUp[1] = true

	// Entry 1: RPKI-ineligible forwarded route.
	body1 := buildDrainTestBody(makeDrainTestAttrs(100), []byte{24, 198, 51, 100})
	wu1 := wireu.NewWireUpdate(body1, ctxID)
	aw1, err := wu1.Attrs()
	require.NoError(t, err)
	r.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: peer.String(), PeerOwner: 1, DestinationSession: 11,
		MessageID: 1, SourcePeerStr: "192.0.2.50",
		RawMessage: &bgptypes.RawMessage{
			WireUpdate: wu1, AttrsWire: aw1, SourceOwner: 50, SourceConnectionID: 500, SourceMessageID: 9,
			PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true},
		},
	})

	// Entry 2: ConfigStatic route.
	body2 := buildDrainTestBody(makeDrainTestAttrs(100), []byte{24, 203, 0, 113})
	wu2 := wireu.NewWireUpdate(body2, ctxID)
	aw2, err := wu2.Attrs()
	require.NoError(t, err)
	r.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: peer.String(), PeerOwner: 1, DestinationSession: 11,
		MessageID: 2,
		RawMessage: &bgptypes.RawMessage{
			WireUpdate: wu2, AttrsWire: aw2, SourceLocal: true, ConfigStatic: true,
			PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true},
		},
	})

	// Control: normal collectGroupedRibOutRoutes skips the RPKI-ineligible entry (keeps only ConfigStatic),
	// and collectPeerUpReplay skips both (RPKI-ineligible and ConfigStatic).
	r.peerMu.RLock()
	normalGroups := r.collectGroupedRibOutRoutes(1)
	peerUpGroups := r.collectPeerUpReplay(1, true)
	r.peerMu.RUnlock()
	require.Len(t, normalGroups, 1, "control: normal outboundResend skips RPKI-refused entry")
	assert.Equal(t, []string{"203.0.113.0/24"}, normalGroups[0].Prefixes)
	assert.Empty(t, peerUpGroups, "control: peer-up replay skips both RPKI-refused and ConfigStatic")

	// Drain replay MUST include both entries.
	var replayedCmds []string
	var replayedMetas []map[string]any
	r.updateHook = func(cmd string, meta map[string]any) {
		if cmd == "update cursor done" {
			return
		}
		replayedCmds = append(replayedCmds, cmd)
		replayedMetas = append(replayedMetas, meta)
	}

	status, answer, err := r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "1", "cut", "0"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok := answer.(map[string]any)
	require.True(t, ok, "drain replay answer is %T, want map[string]any", answer)
	assert.Equal(t, 2, ansMap["resent"])
	require.Len(t, replayedCmds, 2)
	for _, meta := range replayedMetas {
		assert.Equal(t, metaReplayDrain, meta[metaKeyReplay])
	}
}

// TestRIBOutInternsUndrainedAttrs verifies that both handleSentStructured and
// handleSent (JSON format=full) intern RawMessage.UndrainedAttrs (U) into
// ribOut when present, while leaving the wire bytes untouched for BMP and MRT,
// and that replay feedback ("replay": "drain") does not overwrite ribOut.
//
// VALIDATES: AC-27 (b) / Sent event and ribOut design — ribOut holds U without
// drain-added 65535:0 or LOCAL_PREF 0, while wire RawBytes/raw.attributes carry
// the drained wire attributes.
// PREVENTS: ribOut storing drained wire attributes and keeping 65535:0 forever
// on subsequent undrain or refresh replays.
func TestRIBOutInternsUndrainedAttrs(t *testing.T) {
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	uAttrs := makeDrainTestAttrs(100)
	nlri := []byte{24, 198, 51, 100}
	uBody := buildDrainTestBody(uAttrs, nlri)

	// Produce the drained wire body f(U) with 65535:0 and LOCAL_PREF 0.
	g, ok := drainverdict.Growth(uBody, drainverdict.ActionTagLocalPref0)
	require.True(t, ok)
	drainedBody := make([]byte, len(uBody)+g)
	n, ch, ok := drainverdict.Rewrite(drainedBody, uBody, drainverdict.ActionTagLocalPref0)
	require.True(t, ok)
	require.True(t, ch.TagAdded && ch.LocalPrefReplaced)
	drainedBody = drainedBody[:n]

	drainedSec, err := wire.ParseUpdateSections(drainedBody)
	require.NoError(t, err)
	drainedAttrs := drainedSec.Attrs(drainedBody)
	_, _, _, hasGShutOnWire := attribute.AttrFind(drainedAttrs, attribute.AttrCommunity)
	require.True(t, hasGShutOnWire, "wire body must carry GRACEFUL_SHUTDOWN")

	peerAddr := netip.MustParseAddr("192.0.2.10")
	pfx := netip.MustParsePrefix("198.51.100.0/24")

	t.Run("structured delivery interns U and preserves wire bytes", func(t *testing.T) {
		r := newTestRIBManager(t)
		r.peerMeta[1] = &peerMetadata{Address: peerAddr, Session: 11}
		r.peerUp[1] = true

		wu := wireu.NewWireUpdate(drainedBody, ctxID)
		aw, err := wu.Attrs()
		require.NoError(t, err)
		msg := &bgptypes.RawMessage{
			Type:           msgtype.TypeUPDATE,
			Direction:      rpc.DirectionSent,
			MessageID:      42,
			RawBytes:       drainedBody,
			WireUpdate:     wu,
			AttrsWire:      aw,
			UndrainedAttrs: uAttrs,
		}
		r.handleSentStructured(&rpc.StructuredEvent{
			PeerAddress: peerAddr.String(), PeerOwner: 1, DestinationSession: 11,
			MessageID: 42, RawMessage: msg,
		})

		// Verify wire bytes on RawMessage are untouched (for BMP/MRT).
		assert.Equal(t, drainedBody, msg.RawBytes)
		assert.Equal(t, drainedAttrs, msg.AttrsWire.Packed())

		// Verify ribOut interned U (LOCAL_PREF 100, NO COMMUNITIES).
		r.peerMu.RLock()
		entry, exists := r.ribOut.Get(1, family.IPv4Unicast, ribOutKey{Prefix: pfx})
		r.peerMu.RUnlock()
		require.True(t, exists)
		stored, err := pool.RibOut.Get(entry.AttrHandle)
		require.NoError(t, err)
		assert.Equal(t, uAttrs, stored, "ribOut must hold undrained U attributes")
		_, _, _, hasComm := attribute.AttrFind(stored, attribute.AttrCommunity)
		assert.False(t, hasComm, "ribOut must not contain drain-added GRACEFUL_SHUTDOWN")

		// Verify drain replay feedback ("replay": "drain") does NOT overwrite ribOut.
		r.handleSentStructured(&rpc.StructuredEvent{
			PeerAddress: peerAddr.String(), PeerOwner: 1, DestinationSession: 11,
			MessageID: 43, Meta: map[string]any{metaKeyReplay: metaReplayDrain},
			RawMessage: &bgptypes.RawMessage{WireUpdate: wu, AttrsWire: aw},
		})
		r.peerMu.RLock()
		entryAfter := testRibOutGet(&r.ribOut, 1, family.IPv4Unicast, ribOutKey{Prefix: pfx})
		r.peerMu.RUnlock()
		assert.Equal(t, uint64(42), entryAfter.MsgID, "drain replay feedback must not overwrite ribOut")
	})

	t.Run("JSON format=full delivery round-trips undrained-attributes into ribOut", func(t *testing.T) {
		r := newTestRIBManager(t)
		r.peerMeta[1] = &peerMetadata{Address: peerAddr, Session: 11}
		r.peerUp[1] = true

		wu := wireu.NewWireUpdate(drainedBody, ctxID)
		aw, err := wu.Attrs()
		require.NoError(t, err)
		peerInfo := &plugin.PeerInfo{
			Address:   peerAddr,
			PeerOwner: 1,
			PeerAS:    rpc.RemoteASOf(65001),
			LocalAS:   65000,
		}
		msg := bgptypes.RawMessage{
			Type:           msgtype.TypeUPDATE,
			Direction:      rpc.DirectionSent,
			MessageID:      77,
			RawBytes:       drainedBody,
			WireUpdate:     wu,
			AttrsWire:      aw,
			UndrainedAttrs: uAttrs,
		}
		content := bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: plugin.FormatFull}
		line := bgpformat.AppendSentMessage(nil, peerInfo, &msg, content)

		// Verify JSON carries drained bytes in raw.update and raw.attributes, and U in raw.undrained-attributes.
		var outer struct {
			BGP struct {
				Raw struct {
					Update              string `json:"update"`
					Attributes          string `json:"attributes"`
					UndrainedAttributes string `json:"undrained-attributes"`
				} `json:"raw"`
			} `json:"bgp"`
		}
		require.NoError(t, json.Unmarshal(line, &outer))
		assert.Equal(t, hex.EncodeToString(drainedBody), outer.BGP.Raw.Update)
		assert.Equal(t, hex.EncodeToString(drainedAttrs), outer.BGP.Raw.Attributes)
		assert.Equal(t, hex.EncodeToString(uAttrs), outer.BGP.Raw.UndrainedAttributes)

		ev, err := parseEvent(line)
		require.NoError(t, err)
		r.handleSent(ev)

		r.peerMu.RLock()
		entry, exists := r.ribOut.Get(1, family.IPv4Unicast, ribOutKey{Prefix: pfx})
		r.peerMu.RUnlock()
		require.True(t, exists)
		stored, err := pool.RibOut.Get(entry.AttrHandle)
		require.NoError(t, err)
		assert.Equal(t, uAttrs, stored, "JSON handleSent must intern undrained U attributes")
		_, _, _, hasComm := attribute.AttrFind(stored, attribute.AttrCommunity)
		assert.False(t, hasComm)
	})
}

// TestRIBOutCoversAdjRIBOut verifies A-13: every advertised route recorded in
// ribOut (originated and forwarded, across IPv4 unicast, IPv6 unicast, EVPN,
// labeled IPv4, and ADD-PATH with path ID 0 and non-zero, excluding withdrawn
// paths) is preserved with its exact key, attributes, and provenance, and is
// covered by request bgp rib drain-replay.
//
// VALIDATES: A-13 — ribOut tracks the complete advertised Adj-RIB-Out set
// across families and ADD-PATH, and the drain walk replays every entry.
// PREVENTS: Multi-family, ADD-PATH, or forwarded/originated routes being
// missed by the stop-drain Adj-RIB-Out walk.
func TestRIBOutCoversAdjRIBOut(t *testing.T) {
	r := newTestRIBManager(t)
	peerAddr := netip.MustParseAddr("192.0.2.10")
	const destOwner = uint64(1)
	const destSession = uint64(101)
	r.peerMeta[destOwner] = &peerMetadata{
		Address:        peerAddr,
		Session:        destSession,
		refreshOwner:   destOwner,
		refreshSession: destSession,
	}
	r.peerUp[destOwner] = true

	evpnFam := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}
	labeledFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}

	feedSent := func(msgID uint64, fam family.Family, raw []byte, addPath, withdraw, local bool, srcPeer string) {
		ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{fam: addPath}))
		require.NoError(t, err)
		var body []byte
		if fam == family.IPv4Unicast {
			if withdraw {
				body = make([]byte, 4+len(raw))
				binary.BigEndian.PutUint16(body[0:2], uint16(len(raw)))
				copy(body[2:], raw)
			} else {
				body = buildDrainTestBody(makeDrainTestAttrs(100), raw)
			}
		} else {
			mp := []byte{byte(fam.AFI >> 8), byte(fam.AFI), byte(fam.SAFI)}
			code := attribute.AttrMPUnreachNLRI
			if !withdraw {
				code = attribute.AttrMPReachNLRI
				if fam == family.IPv6Unicast {
					nh6 := netip.MustParseAddr("2001:db8::1").As16()
					mp = append(mp, 16)
					mp = append(mp, nh6[:]...)
					mp = append(mp, 0)
				} else {
					mp = append(mp, 4, 192, 0, 2, 1, 0)
				}
			}
			mp = append(mp, raw...)
			baseAttrs := nativeSentAttrs()
			if withdraw {
				baseAttrs = nil
			}
			attrs := appendAttr(bytes.Clone(baseAttrs), byte(code), 0x80, mp)
			body = buildDrainTestBody(attrs, nil)
		}
		wu := wireu.NewWireUpdate(body, ctxID)
		aw, err := wu.Attrs()
		require.NoError(t, err)
		rail := wireu.PrePolicyRailForward
		if local {
			rail = wireu.PrePolicyRailAnnounce
		}
		rawMsg := &bgptypes.RawMessage{
			WireUpdate:  wu,
			AttrsWire:   aw,
			SourceLocal: local,
			PrePolicy:   wireu.PrePolicyInput{Rail: rail, ASN4: true},
		}
		if !local {
			rawMsg.SourceOwner = 50
			rawMsg.SourceMessageID = msgID
		}
		se := &rpc.StructuredEvent{
			PeerAddress:        peerAddr.String(),
			PeerOwner:          destOwner,
			DestinationSession: destSession,
			MessageID:          msgID,
			SourcePeerStr:      srcPeer,
			RawMessage:         rawMsg,
		}
		r.handleSentStructured(se)
	}

	// 1. Originated IPv4 unicast (plain).
	feedSent(1, family.IPv4Unicast, []byte{24, 198, 51, 1}, false, false, true, "")
	// 2. Forwarded IPv4 unicast (plain).
	feedSent(2, family.IPv4Unicast, []byte{24, 198, 51, 2}, false, false, false, "192.0.2.50")
	// 3. Announced then withdrawn IPv4 unicast -> must NOT remain in ribOut or be replayed.
	feedSent(3, family.IPv4Unicast, []byte{24, 198, 51, 3}, false, false, true, "")
	feedSent(4, family.IPv4Unicast, []byte{24, 198, 51, 3}, false, true, true, "")
	// 4. ADD-PATH IPv4 unicast with PathID 0 and PathID 7 for the same prefix.
	feedSent(5, family.IPv4Unicast, []byte{0, 0, 0, 0, 24, 203, 0, 113}, true, false, false, "192.0.2.50")
	feedSent(6, family.IPv4Unicast, []byte{0, 0, 0, 7, 24, 203, 0, 113}, true, false, false, "192.0.2.51")
	// 5. Originated IPv6 unicast (MP_REACH).
	feedSent(7, family.IPv6Unicast, []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0, 1, 0, 0}, false, false, true, "")
	// 6. Forwarded EVPN (opaque native key).
	evpnRaw := nativeEVPNRoute()
	feedSent(8, evpnFam, evpnRaw, false, false, false, "192.0.2.50")
	// 7. Forwarded Labeled IPv4 with ADD-PATH PathID 3.
	labeledRaw := []byte{0, 0, 0, 3, 48, 0, 6, 0x41, 192, 0, 2}
	feedSent(9, labeledFam, labeledRaw, true, false, false, "192.0.2.50")

	// Verify exact ribOut key inventory (7 active routes across 4 families; withdrawn route absent).
	r.peerMu.RLock()
	totalStored := r.ribOut.PeerLen(destOwner)
	_, withdrawnStillPresent := r.ribOut.Get(destOwner, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.3.0/24")})
	eOrig := testRibOutGet(&r.ribOut, destOwner, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.1.0/24")})
	eFwd := testRibOutGet(&r.ribOut, destOwner, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.2.0/24")})
	eAP0 := testRibOutGet(&r.ribOut, destOwner, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("203.0.113.0/24"), PathID: 0})
	eAP7 := testRibOutGet(&r.ribOut, destOwner, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("203.0.113.0/24"), PathID: 7})
	r.peerMu.RUnlock()

	assert.Equal(t, 7, totalStored, "ribOut must hold exactly the 7 live advertised routes")
	assert.False(t, withdrawnStillPresent, "withdrawn route must not remain in ribOut")
	assert.True(t, eOrig.LocalOrigin)
	assert.False(t, eFwd.LocalOrigin)
	assert.Equal(t, "192.0.2.50", eFwd.SourcePeer)
	assert.True(t, eAP0.AddPath)
	assert.True(t, eAP7.AddPath)

	// Drive request bgp rib drain-replay and verify all 7 entries are covered with replay:drain.
	var replayed []struct {
		cmd  string
		meta map[string]any
	}
	r.updateHook = func(cmd string, meta map[string]any) {
		if cmd == "update cursor done" {
			return
		}
		replayed = append(replayed, struct {
			cmd  string
			meta map[string]any
		}{cmd: cmd, meta: meta})
	}

	status, answer, err := r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "1", "cut", "0"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok := answer.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 7, ansMap["resent"], "drain walk must replay all 7 advertised routes across families and ADD-PATH")
	assert.Equal(t, 0, ansMap["refused"])

	seenMsgIDs := make(map[string]bool)
	for _, item := range replayed {
		assert.Equal(t, metaReplayDrain, item.meta[metaKeyReplay])
		msgIDStr, _ := item.meta[bgptypes.SentOwnerMessageMeta].(string)
		seenMsgIDs[msgIDStr] = true
		assert.NotContains(t, item.cmd, "198.51.3.0/24", "withdrawn prefix must never be replayed")
	}
	for _, wantID := range []string{"1", "2", "5", "6", "7", "8", "9"} {
		assert.True(t, seenMsgIDs[wantID], "drain walk must cover ribOut entry with MsgID %s", wantID)
	}
}

// TestRIBDrainReplayAfterFlag proves A-14 and AC-27 (a) deterministically:
// bgp-rib's event application is held (via peerMu), a route's sent event is
// queued before the drain flag is set, the drain ordering sequence calls
// DrainEventsApplied before dispatching request bgp rib drain-replay, the
// dispatch stays blocked until the held event is released, and once released
// the route is re-advertised with meta["replay"] = "drain" and tagged with
// 65535:0 under the active drain scope.
//
// VALIDATES: A-14, AC-27 (a), round 3 B-2 — DrainEventsApplied orders queued
// sent-event application ahead of the drain-replay snapshot.
// PREVENTS: A route written just before the drain flag being missed by the
// drain walk because its sent event was still queued for bgp-rib.
func TestRIBDrainReplayAfterFlag(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)

	pluginEnd, engineEnd := net.Pipe()
	connection := ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)))
	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib", Encoder: "json"})
	proc.SetConn(connection)
	proc.StartDelivery(ctx)
	proc.SetRunning(true)

	runtimeCtx, stopRuntime := context.WithCancel(ctx)
	pluginDone := make(chan int, 1)
	go func() { pluginDone <- runRIBPlugin(pluginEnd) }()

	var workers sync.WaitGroup
	var peerMuHeld atomic.Bool
	var r *RIBManager
	t.Cleanup(func() {
		if peerMuHeld.Swap(false) && r != nil {
			r.peerMu.Unlock()
		}
		stopRuntime()
		proc.Stop()
		_ = connection.Close()
		_ = pluginEnd.Close()
		workers.Wait()
		select {
		case <-pluginDone:
		case <-time.After(5 * time.Second):
			t.Error("bgp-rib did not exit on teardown")
		}
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer waitCancel()
		_ = proc.Wait(waitCtx)
	})

	declaration := quiesceRIBStartup(t, ctx, connection, nil)
	proc.SetRegistration(&plugin.PluginRegistration{EventSettlement: declaration.EventSettlement})
	r = activeManager.Load()
	require.NotNil(t, r)

	var drainFlag atomic.Bool
	var replayedMu sync.Mutex
	var replayed []rpc.UpdateRouteInput

	workers.Go(func() {
		for {
			req, reqErr := connection.ReadRequest(runtimeCtx)
			if reqErr != nil {
				return
			}
			if req.Method == rpc.MethodUpdateRoute {
				var in rpc.UpdateRouteInput
				if err := json.Unmarshal(req.Params, &in); err != nil {
					t.Errorf("decode update-route: %v", err)
					return
				}
				if in.Command != "update cursor done" && in.PeerMarker == "" {
					replayedMu.Lock()
					replayed = append(replayed, in)
					replayedMu.Unlock()
				}
				if err := connection.SendResult(runtimeCtx, req.ID, &rpc.UpdateRouteOutput{Announced: 1}); err != nil {
					if runtimeCtx.Err() == nil {
						t.Errorf("answer update-route: %v", err)
					}
					return
				}
				continue
			}
			if err := quiesceRIBAnswerRequest(runtimeCtx, connection, req); err != nil {
				if runtimeCtx.Err() == nil {
					t.Errorf("answer engine op %s: %v", req.Method, err)
				}
				return
			}
		}
	})

	// 1. Bring peer 1 UP and wait until bgp-rib has applied the state-up event.
	stateUp := `{"type":"state","peer-owner":1,"destination-session":"101","peer":{"address":"192.0.2.10","remote":{"address":"192.0.2.10","as":65100}},"state":"up","reason":"attached"}`
	require.True(t, proc.Deliver(process.EventDelivery{Output: stateUp}))
	require.NoError(t, proc.DrainEventsApplied(ctx))

	// 2. Hold bgp-rib's event application deterministically via r.peerMu.
	r.peerMu.Lock()
	peerMuHeld.Store(true)

	// 3. Write a route just BEFORE the drain flag is set (sent event queued while held).
	uAttrs := makeDrainTestAttrs(100)
	sentJSON := `{"type":"sent","peer-owner":1,"destination-session":"101","msg-id":10,"peer":{"address":"192.0.2.10","remote":{"address":"192.0.2.10","as":65100}},"route-meta":{"source-local":true},"origin":"igp","raw":{"attributes":"` + hex.EncodeToString(uAttrs) + `","pre-policy-rail":"announce","pre-policy-asn4":true},"ipv4/unicast":[{"next-hop":"192.0.2.1","action":"add","nlri":["198.51.100.0/24"]}]}`
	require.True(t, proc.Deliver(process.EventDelivery{Output: sentJSON}))

	// 4. Set the drain flag and start the ordering sequence: DrainEventsApplied -> drain-replay.
	drainScope := drainverdict.Scope{Router: true, Epoch: drainverdict.Epoch{Counter: 1}}
	drainFlag.Store(true)
	var dispatched atomic.Bool
	walkDone := make(chan error, 1)
	go func() {
		if err := proc.DrainEventsApplied(ctx); err != nil {
			walkDone <- err
			return
		}
		dispatched.Store(true)
		out, err := connection.SendExecuteCommand(ctx, &rpc.ExecuteCommandInput{
			Command: cmdDrainReplay,
			Args:    []string{"generation", "0", "epoch", "1", "cut", "10"},
			Peer:    "*",
		})
		if err != nil {
			walkDone <- err
			return
		}
		if out != nil && out.Status == statusError {
			walkDone <- errors.New("drain-replay returned status error: " + string(out.Data))
			return
		}
		walkDone <- nil
	}()

	// 5. While event application is held, DrainEventsApplied MUST block and dispatch MUST NOT run.
	probeCtx, probeCancel := context.WithTimeout(ctx, 120*time.Millisecond)
	probeErr := proc.DrainEventsApplied(probeCtx)
	probeCancel()
	require.Error(t, probeErr)
	assert.True(t, errors.Is(probeErr, context.DeadlineExceeded), "barrier must wait on held sent event: %v", probeErr)
	assert.False(t, dispatched.Load(), "drain-replay must not dispatch while sent event is still held")

	// 6. Release the held event application; drain-replay now runs and re-advertises the route.
	if peerMuHeld.Swap(false) {
		r.peerMu.Unlock()
	}

	select {
	case err := <-walkDone:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("drain replay did not complete after releasing held event")
	}

	assert.True(t, dispatched.Load())
	replayedMu.Lock()
	got := append([]rpc.UpdateRouteInput(nil), replayed...)
	replayedMu.Unlock()

	require.Len(t, got, 1, "the held pre-flag route must be re-advertised once by drain-replay")
	assert.Equal(t, metaReplayDrain, got[0].Meta[metaKeyReplay])
	assert.Equal(t, "10", got[0].Meta[bgptypes.SentOwnerMessageMeta])
	assert.True(t, strings.Contains(got[0].Command, "198.51.100.0/24") || strings.Contains(got[0].Command, "18c63364"),
		"replayed command must carry 198.51.100.0/24: %s", got[0].Command)

	// Verify that applying the active drain scope to the replayed route's U produces 65535:0.
	require.True(t, drainFlag.Load())
	uBody := buildDrainTestBody(uAttrs, []byte{24, 198, 51, 100})
	action := drainverdict.Judge(drainverdict.ProvenanceOriginated, drainverdict.DestEBGP, false, drainScope)
	require.Equal(t, drainverdict.ActionTag, action)
	g, ok := drainverdict.Growth(uBody, action)
	require.True(t, ok)
	dst := make([]byte, len(uBody)+g)
	n, ch, ok := drainverdict.Rewrite(dst, uBody, action)
	require.True(t, ok)
	assert.True(t, ch.TagAdded)
	sec, err := wire.ParseUpdateSections(dst[:n])
	require.NoError(t, err)
	_, _, commVal, hasComm := attribute.AttrFind(sec.Attrs(dst[:n]), attribute.AttrCommunity)
	require.True(t, hasComm)
	assert.Equal(t, attribute.CommunityGracefulShutdown, attribute.Community(binary.BigEndian.Uint32(commVal)))
}

// twoCommandRoutes is a number of /24 routes that one group sends in two commands
// (maxNLRIBytesPerCommand).
const twoCommandRoutes = 600

// holdTwoCommandGroup makes 192.0.2.10 an up destination, owner 1 and session 101,
// that holds twoCommandRoutes routes of one sent UPDATE. raw gives the origin of the
// UPDATE, and its wire fields are filled here.
func holdTwoCommandGroup(t *testing.T, r *RIBManager, raw *bgptypes.RawMessage) {
	t.Helper()
	peer := netip.MustParseAddr("192.0.2.10")
	r.peerMeta[1] = &peerMetadata{Address: peer, Session: 101, refreshOwner: 1, refreshSession: 101}
	r.peerUp[1] = true
	r.updateHook = func(string, map[string]any) {} // Takes the cursor resets.

	nlri := make([]byte, 0, 4*twoCommandRoutes)
	for i := range twoCommandRoutes {
		nlri = append(nlri, 24, 10, byte(i>>8), byte(i))
	}
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	raw.WireUpdate = wireu.NewWireUpdate(buildDrainTestBody(makeDrainTestAttrs(100), nlri), ctxID)
	raw.AttrsWire, err = raw.WireUpdate.Attrs()
	require.NoError(t, err)
	r.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: peer.String(), PeerOwner: 1, DestinationSession: 101, MessageID: 5, RawMessage: raw,
	})
}

// TestRIBDrainGoesOnPastHeldBackRoute answers the first of the two commands of a
// group as the engine does for a route that it left alone.
//
// VALIDATES: the second command still leaves, the group counts in neither resent nor
// refused, and no doctor issue is raised.
// PREVENTS: routes that keep their old attributes through a drain, because another
// route of their group is owed by an election.
// Break: return the error of a held-back command from offerGroupCommands.
func TestRIBDrainGoesOnPastHeldBackRoute(t *testing.T) {
	for name, tc := range leftAloneCauses {
		t.Run(name, func(t *testing.T) {
			r := newTestRIBManager(t)
			issues := attachTestIssues(t, r)
			holdTwoCommandGroup(t, r, &bgptypes.RawMessage{})
			var sent []rpc.UpdateRouteInput
			r.updateAnswerHook = func(input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
				sent = append(sent, input)
				if len(sent) == 1 {
					return leftAloneAnswer(tc.cause)
				}
				return &rpc.UpdateRouteOutput{}, nil
			}

			status, answer, err := r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "1"})
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
			require.Len(t, sent, 2)
			require.NotEqual(t, sent[0].Command, sent[1].Command)
			require.Equal(t, metaReplayDrain, sent[1].Meta[metaKeyReplay])
			require.Equal(t, map[string]any{jsonKeyResent: 0, reconcileKeyRefused: 0, jsonKeyPeers: 1}, answer)
			r.issues.Flush()
			require.Empty(t, issues.issues())
		})
	}
}

// TestRIBDrainRefusalAfterHeldBackRoute refuses the second command of a group for a
// reason that no later write settles.
//
// VALIDATES: the whole group counts as refused, and one doctor issue is raised.
// PREVENTS: a real refusal hidden by a route held back earlier in the same group.
// Break: skip every error in offerGroupCommands.
func TestRIBDrainRefusalAfterHeldBackRoute(t *testing.T) {
	r := newTestRIBManager(t)
	issues := attachTestIssues(t, r)
	holdTwoCommandGroup(t, r, &bgptypes.RawMessage{})
	sent := 0
	r.updateAnswerHook = func(rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
		sent++
		if sent == 1 {
			return leftAloneAnswer(rpc.UpdateRouteFailureUnsettled)
		}
		return nil, errors.New("the engine refused the route")
	}

	_, answer, err := r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "1"})
	require.NoError(t, err)
	require.Equal(t, 2, sent)
	require.Equal(t, map[string]any{jsonKeyResent: 0, reconcileKeyRefused: twoCommandRoutes, jsonKeyPeers: 1}, answer)
	r.issues.Flush()
	raised := issues.issues()
	require.Len(t, raised, 1)
	require.Equal(t, codeDoctorBGPForwardRefused, raised[0].Code)
}
