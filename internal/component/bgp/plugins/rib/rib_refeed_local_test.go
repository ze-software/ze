// Design: docs/architecture/plugin/rib-storage-design.md -- sent-receipt scalars and unbracketed direct-row refeed.
// RFC: standards/rfc/short/rfc2545.md -- Section 3 next-hop re-advertisement on condition flip.
// Related: rib_commands.go -- refeedLocalCommand, parseBoundFamilyCommand.
// Related: rib_replay.go -- refeedLocal, collectDirectRefeedRowsLocked.
package rib

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func buildIPv6SentUpdate(t *testing.T, ctxID bgpctx.ContextID, nextHop netip.Addr, pfx netip.Prefix) (*wireu.WireUpdate, *attribute.AttributesWire, []byte) {
	t.Helper()
	nlriWire, err := prefixToWire(family.IPv6Unicast.String(), pfx.String(), 0, false)
	require.NoError(t, err)
	ab := attribute.NewBuilder()
	ab.SetOrigin(uint8(attribute.OriginIGP))
	ab.SetASPath([]uint32{65001})
	baseAttrs := ab.Build()

	mpReach := attribute.NewMPReachNLRI(attribute.AFI(family.AFIIPv6), attribute.SAFI(family.SAFIUnicast), []netip.Addr{nextHop}, nlriWire)
	mpBuf := make([]byte, 4+mpReach.Len())
	mpLen := attribute.WriteAttrTo(mpReach, mpBuf, 0)
	allAttrs := make([]byte, 0, len(baseAttrs)+mpLen)
	allAttrs = append(allAttrs, baseAttrs...)
	allAttrs = append(allAttrs, mpBuf[:mpLen]...)

	body := make([]byte, 4+len(allAttrs))
	binary.BigEndian.PutUint16(body[2:4], uint16(len(allAttrs)))
	copy(body[4:], allAttrs)

	wu := wireu.NewWireUpdate(body, ctxID)
	aw, err := wu.Attrs()
	require.NoError(t, err)
	return wu, aw, nlriWire
}

// TestRIBRefeedLocalNextHopSelfAndExplicit proves receipt scalar ingest on both
// DirectBridge and JSON transports, spoof rejection from policy Meta, unchanged
// show output, unbracketed bound non-replay direct-row refeed on both ordinary
// and non-ordinary destinations, and strict argument/tuple/warning refusals.
//
// VALIDATES: AC-6, AC-7, AC-10, AC-12 — DirectBridge reads ConfigStatic,
// NextHopSelf, and Selected from *types.RawMessage (never se.Meta); JSON reads
// config-static, next-hop-self, and selected from route-meta; show rib bgp | advertised
// stays unchanged; request bgp rib refeed-local selects only LocalOrigin &&
// !ConfigStatic && !Selected rows for the captured session and family, sends
// bound Expected writes with no replay marker and no BoRR/EoRR/EoR markers,
// maps NextHopSelf to "nhop set self" and explicit next hops to hex, and fails
// cleanly on invalid arguments, stale sessions, warnings, and writer errors.
// PREVENTS: Policy metadata spoofing sent-receipt flags, refeed-local touching
// selected or config-static rows, dropping next-hop self intent on hex rebuild,
// or emitting BoRR/EoRR on the direct rail.
func TestRIBRefeedLocalNextHopSelfAndExplicit(t *testing.T) {
	family.RegisterTestFamilies()

	// 1. Declaration and dispatch table checks.
	foundDecl := false
	for _, decl := range commandDecls() {
		if decl.Name == ribevents.RefeedLocalCommand {
			foundDecl = true
			assert.Equal(t, shapeMap, decl.Shape)
		}
	}
	require.True(t, foundDecl, "refeed-local must be declared in commandDecls()")
	assertHiddenCommandNode(t, ribCommandTree(t), ribevents.RefeedLocalCommand)
	require.NotNil(t, registeredCommands[ribevents.RefeedLocalCommand])

	r := newTestRIBManager(t)
	t.Cleanup(r.shutdownReceivedSources)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	peerDirect := netip.MustParseAddr("2001:db8:1::2")
	const ownerDirect uint64 = 10
	const sessionDirect uint64 = 100
	r.peerUp[ownerDirect] = true
	r.peerMeta[ownerDirect] = &peerMetadata{
		Address:         peerDirect,
		Session:         sessionDirect,
		refreshOwner:    ownerDirect,
		refreshSession:  sessionDirect,
		refreshOrdinary: false,
	}

	selfNH := netip.MustParseAddr("2001:db8:1::1")
	explicitNH := netip.MustParseAddr("2001:db8:1::3")
	pfxSelf := netip.MustParsePrefix("2001:db8:10::/48")
	pfxExplicit := netip.MustParsePrefix("2001:db8:20::/48")
	pfxSelected := netip.MustParsePrefix("2001:db8:30::/48")
	pfxConfig := netip.MustParsePrefix("2001:db8:40::/48")
	pfxLearned := netip.MustParsePrefix("2001:db8:50::/48")
	pfxOldSession := netip.MustParsePrefix("2001:db8:60::/48")

	// DirectBridge ingest: NextHopSelf=true direct row.
	wuSelf, awSelf, _ := buildIPv6SentUpdate(t, ctxID, selfNH, pfxSelf)
	r.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: peerDirect.String(), PeerOwner: ownerDirect,
		DestinationSession: sessionDirect, MessageID: 501,
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: 501,
			WireUpdate: wuSelf, AttrsWire: awSelf,
			SourceLocal: true, NextHopSelf: true,
			PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true},
		},
	})

	// DirectBridge ingest: explicit next-hop direct row WITH spoofed se.Meta keys!
	// Policy se.Meta MUST NOT set ConfigStatic, NextHopSelf, or Selected.
	wuExplicit, awExplicit, _ := buildIPv6SentUpdate(t, ctxID, explicitNH, pfxExplicit)
	r.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: peerDirect.String(), PeerOwner: ownerDirect,
		DestinationSession: sessionDirect, MessageID: 502,
		Meta: map[string]any{
			bgptypes.ConfigStaticMeta: true,
			bgptypes.NextHopSelfMeta:  true,
			bgptypes.SelectedMeta:     true,
		},
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: 502,
			WireUpdate: wuExplicit, AttrsWire: awExplicit,
			SourceLocal: true, ConfigStatic: false, NextHopSelf: false, Selected: false,
			PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true},
		},
	})

	// Selected row (must be skipped by refeed-local).
	wuSel, awSel, _ := buildIPv6SentUpdate(t, ctxID, selfNH, pfxSelected)
	r.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: peerDirect.String(), PeerOwner: ownerDirect,
		DestinationSession: sessionDirect, MessageID: 503,
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: 503,
			WireUpdate: wuSel, AttrsWire: awSel,
			SourceLocal: true, NextHopSelf: true, Selected: true,
			PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true},
		},
	})

	// Config-static row (must be skipped by refeed-local).
	wuCfg, awCfg, _ := buildIPv6SentUpdate(t, ctxID, selfNH, pfxConfig)
	r.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: peerDirect.String(), PeerOwner: ownerDirect,
		DestinationSession: sessionDirect, MessageID: 504,
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: 504,
			WireUpdate: wuCfg, AttrsWire: awCfg,
			SourceLocal: true, ConfigStatic: true, NextHopSelf: true,
			PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true},
		},
	})

	// Learned (non-local) row (must be skipped by refeed-local).
	wuLrn, awLrn, _ := buildIPv6SentUpdate(t, ctxID, explicitNH, pfxLearned)
	r.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: peerDirect.String(), PeerOwner: ownerDirect,
		DestinationSession: sessionDirect, MessageID: 505,
		SourcePeerStr: "2001:db8:1::9",
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: 505,
			WireUpdate: wuLrn, AttrsWire: awLrn,
			SourceLocal: false, SourceOwner: 99, SourceConnectionID: 990, SourceMessageID: 9900,
			PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true},
		},
	})

	// Old-session direct row (must be skipped by refeed-local).
	wuOld, awOld, _ := buildIPv6SentUpdate(t, ctxID, selfNH, pfxOldSession)
	r.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: peerDirect.String(), PeerOwner: ownerDirect,
		DestinationSession: sessionDirect - 1, MessageID: 506,
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: 506,
			WireUpdate: wuOld, AttrsWire: awOld,
			SourceLocal: true, NextHopSelf: true,
			PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true},
		},
	})

	// Verify stored scalars on DirectBridge ingest, including spoof rejection.
	r.peerMu.RLock()
	entrySelf := testRibOutGet(&r.ribOut, ownerDirect, family.IPv6Unicast, ribOutKey{Prefix: pfxSelf})
	entryExplicit := testRibOutGet(&r.ribOut, ownerDirect, family.IPv6Unicast, ribOutKey{Prefix: pfxExplicit})
	entrySelected := testRibOutGet(&r.ribOut, ownerDirect, family.IPv6Unicast, ribOutKey{Prefix: pfxSelected})
	entryConfig := testRibOutGet(&r.ribOut, ownerDirect, family.IPv6Unicast, ribOutKey{Prefix: pfxConfig})
	r.peerMu.RUnlock()

	assert.True(t, entrySelf.LocalOrigin)
	assert.True(t, entrySelf.NextHopSelf)
	assert.False(t, entrySelf.ConfigStatic)
	assert.False(t, entrySelf.Selected)

	assert.True(t, entryExplicit.LocalOrigin)
	assert.False(t, entryExplicit.ConfigStatic, "se.Meta config-static must not spoof RawMessage.ConfigStatic")
	assert.False(t, entryExplicit.NextHopSelf, "se.Meta next-hop-self must not spoof RawMessage.NextHopSelf")
	assert.False(t, entryExplicit.Selected, "se.Meta selected must not spoof RawMessage.Selected")

	assert.True(t, entrySelected.Selected)
	assert.True(t, entryConfig.ConfigStatic)

	// Verify `show rib bgp | advertised` shows the resolved next-hop IP, never "self".
	showStatus, showData, showErr := r.handleCommand(cmdShowRIB, "", nil, sdk.PipeOperation{Name: "advertised"})
	require.NoError(t, showErr)
	require.Equal(t, statusDone, showStatus)
	records, ok := showData.(sdk.Records)
	require.True(t, ok)
	showMap := drainShowRecords(t, records)
	rows, ok := showMap[showRowsEnvelopeKey].([]any)
	require.True(t, ok)
	foundSelfShow := false
	for _, rawRow := range rows {
		row, isMap := rawRow.(map[string]any)
		require.True(t, isMap)
		if row[rowKeyPrefix] == pfxSelf.String() {
			foundSelfShow = true
			attrs, hasAttrs := row[rowKeyAttributes].(map[string]any)
			require.True(t, hasAttrs, "an advertised row must nest attributes")
			assert.Equal(t, selfNH.String(), row["next-hop"], "an advertised row must preserve the actual sent IP next hop")
			_, hasNHSelf := row[bgptypes.NextHopSelfMeta]
			assert.False(t, hasNHSelf)
			assert.NotContains(t, attrs, bgptypes.NextHopSelfMeta)
			// `selected` is a core key: the entry's recorded fact, false on a
			// route sent outside the election (C-3 of spec-show-rib-5-bgp-rib).
			assert.Equal(t, false, row["selected"])
		}
	}
	require.True(t, foundSelfShow)

	// 2. Run refeed-local via command handler on non-ordinary destination.
	var markers []string
	var sent []rpc.UpdateRouteInput
	r.dispatchHook = func(cmd string) { markers = append(markers, cmd) }
	r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
		sent = append(sent, in)
		return &rpc.UpdateRouteOutput{Announced: 1}, nil
	}

	status, answer, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{
		peerDirect.String(), "owner", "10", "session", "100", "family", family.IPv6Unicast.String(),
	})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	require.Equal(t, map[string]any{
		rowKeyPeer:   peerDirect.String(),
		"owner":      ownerDirect,
		"session":    sessionDirect,
		rowKeyFamily: family.IPv6Unicast.String(),
		"rebuilt":    2,
	}, answer)
	require.Empty(t, markers, "refeed-local must emit NO BoRR, EoRR, or EoR markers")
	require.Len(t, sent, 2)

	// Sorted order: 2001:db8:10::/48 (self), then 2001:db8:20::/48 (explicit).
	assert.Equal(t, peerDirect.String(), sent[0].PeerSelector)
	assert.Equal(t, ownerDirect, sent[0].DestinationOwner)
	assert.Equal(t, sessionDirect, sent[0].DestinationSession)
	assert.NotZero(t, sent[0].DeadlineMS)
	assert.Empty(t, sent[0].PeerMarker)
	assert.Contains(t, sent[0].Command, "nhop set self")
	assert.Equal(t, "501", sent[0].Meta[bgptypes.SentOwnerMessageMeta])
	_, hasReplay0 := sent[0].Meta[metaKeyReplay]
	assert.False(t, hasReplay0, "refeed-local write must NOT carry replay marker")
	_, hasPrePolicy0 := sent[0].Meta[bgptypes.PrePolicyRailMeta]
	assert.False(t, hasPrePolicy0, "non-replay refeed-local write must NOT carry pre-policy-* metadata")

	assert.Equal(t, ownerDirect, sent[1].DestinationOwner)
	assert.Equal(t, sessionDirect, sent[1].DestinationSession)
	assert.Contains(t, sent[1].Command, "nhop set "+hex.EncodeToString(explicitNH.AsSlice()))
	assert.NotContains(t, sent[1].Command, "nhop set self")
	assert.Equal(t, "502", sent[1].Meta[bgptypes.SentOwnerMessageMeta])
	_, hasReplay1 := sent[1].Meta[metaKeyReplay]
	assert.False(t, hasReplay1)

	// Other family has zero direct rows -> returns rebuilt: 0 without error.
	sent = nil
	status, answer, err = r.handleCommand(ribevents.RefeedLocalCommand, "", []string{
		peerDirect.String(), "owner", "10", "session", "100", "family", family.IPv4Unicast.String(),
	})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	rebuiltAnswer, ok := answer.(map[string]any)
	require.True(t, ok, "refeed-local answer is %T, want map[string]any", answer)
	assert.Equal(t, 0, rebuiltAnswer["rebuilt"])
	assert.Empty(t, sent)

	// 3. JSON (forked transport) ingest on an ORDINARY destination (`refreshOrdinary: true`),
	// covering both RawNLRI and FamilyOps paths, plus refeed-local succeeding on an ordinary destination.
	peerOrd := netip.MustParseAddr("2001:db8:2::2")
	const ownerOrd uint64 = 20
	const sessionOrd uint64 = 200
	r.peerUp[ownerOrd] = true
	r.peerMeta[ownerOrd] = &peerMetadata{
		Address:         peerOrd,
		Session:         sessionOrd,
		refreshOwner:    ownerOrd,
		refreshSession:  sessionOrd,
		refreshOrdinary: true,
	}
	_, awOrdSelf, nlriOrdSelf := buildIPv6SentUpdate(t, ctxID, selfNH, pfxSelf)
	r.handleSent(&Event{
		PeerOwner:          ownerOrd,
		DestinationSession: sessionOrd,
		Message:            &MessageInfo{Type: rpc.EventKindSent, ID: 601},
		Peer:               mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: peerOrd.String(), AS: 65002}}),
		RawAttributes:      hex.EncodeToString(awOrdSelf.Packed()),
		RawNLRI:            map[family.Family]string{family.IPv6Unicast: hex.EncodeToString(nlriOrdSelf)},
		FamilyOps:          map[family.Family][]FamilyOperation{family.IPv6Unicast: {{Action: routeaction.Add, NextHop: selfNH.String()}}},
		RouteMeta: map[string]any{
			bgptypes.SourceLocalMeta: true,
			bgptypes.NextHopSelfMeta: true,
		},
		PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true},
	})
	// FamilyOps-only JSON ingest (no RawNLRI): selected row + config-static row + direct explicit row.
	r.handleSent(&Event{
		PeerOwner:          ownerOrd,
		DestinationSession: sessionOrd,
		Message:            &MessageInfo{Type: rpc.EventKindSent, ID: 602},
		Peer:               mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: peerOrd.String(), AS: 65002}}),
		FamilyOps: map[family.Family][]FamilyOperation{
			family.IPv6Unicast: {{Action: routeaction.Add, NextHop: explicitNH.String(), NLRIs: []any{pfxExplicit.String()}}},
		},
		RouteMeta: map[string]any{
			bgptypes.SourceLocalMeta: true,
		},
	})
	r.handleSent(&Event{
		PeerOwner:          ownerOrd,
		DestinationSession: sessionOrd,
		Message:            &MessageInfo{Type: rpc.EventKindSent, ID: 603},
		Peer:               mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: peerOrd.String(), AS: 65002}}),
		FamilyOps: map[family.Family][]FamilyOperation{
			family.IPv6Unicast: {{Action: routeaction.Add, NextHop: selfNH.String(), NLRIs: []any{pfxSelected.String()}}},
		},
		RouteMeta: map[string]any{
			bgptypes.SourceLocalMeta: true,
			bgptypes.NextHopSelfMeta: true,
			bgptypes.SelectedMeta:    true,
		},
	})
	r.handleSent(&Event{
		PeerOwner:          ownerOrd,
		DestinationSession: sessionOrd,
		Message:            &MessageInfo{Type: rpc.EventKindSent, ID: 604},
		Peer:               mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: peerOrd.String(), AS: 65002}}),
		FamilyOps: map[family.Family][]FamilyOperation{
			family.IPv6Unicast: {{Action: routeaction.Add, NextHop: selfNH.String(), NLRIs: []any{pfxConfig.String()}}},
		},
		RouteMeta: map[string]any{
			bgptypes.SourceLocalMeta:  true,
			bgptypes.ConfigStaticMeta: true,
		},
	})

	r.peerMu.RLock()
	ordSelf := testRibOutGet(&r.ribOut, ownerOrd, family.IPv6Unicast, ribOutKey{Prefix: pfxSelf})
	ordExp := testRibOutGet(&r.ribOut, ownerOrd, family.IPv6Unicast, ribOutKey{Prefix: pfxExplicit})
	ordSel := testRibOutGet(&r.ribOut, ownerOrd, family.IPv6Unicast, ribOutKey{Prefix: pfxSelected})
	ordCfg := testRibOutGet(&r.ribOut, ownerOrd, family.IPv6Unicast, ribOutKey{Prefix: pfxConfig})
	r.peerMu.RUnlock()
	assert.True(t, ordSelf.NextHopSelf)
	assert.False(t, ordSelf.Selected)
	assert.False(t, ordExp.NextHopSelf)
	assert.False(t, ordExp.Selected)
	assert.True(t, ordSel.Selected)
	assert.True(t, ordSel.NextHopSelf)
	assert.True(t, ordCfg.ConfigStatic)

	sent = nil
	status, answer, err = r.handleCommand(ribevents.RefeedLocalCommand, "", []string{
		peerOrd.String(), "owner", "20", "session", "200", "family", family.IPv6Unicast.String(),
	})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	rebuiltAnswer, ok = answer.(map[string]any)
	require.True(t, ok, "refeed-local answer is %T, want map[string]any", answer)
	assert.Equal(t, 2, rebuiltAnswer["rebuilt"], "refeed-local must rebuild direct rows on an ordinary destination too")
	require.Len(t, sent, 2)
	assert.Contains(t, sent[0].Command, "nhop set self")
	assert.Equal(t, "601", sent[0].Meta[bgptypes.SentOwnerMessageMeta])
	assert.Contains(t, sent[1].Command, "nhop "+explicitNH.String())
	assert.Equal(t, "602", sent[1].Meta[bgptypes.SentOwnerMessageMeta])

	// 4. Warning (overtaken receipt) and error handling.
	r.replaySendHook = func(_ context.Context, _ rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
		return &rpc.UpdateRouteOutput{
			Announced: 1,
			Warnings:  []string{"sent receipt overtaken by a newer advertisement"},
		}, nil
	}
	status, _, err = r.handleCommand(ribevents.RefeedLocalCommand, "", []string{
		peerDirect.String(), "owner", "10", "session", "100", "family", family.IPv6Unicast.String(),
	})
	require.Error(t, err)
	assert.Equal(t, statusError, status)
	_, isOper := errors.AsType[*opererr.Error](err)
	assert.True(t, isOper, "overtaken-receipt warning must return *opererr.Error")
	assert.Contains(t, err.Error(), "was not rebuilt")

	r.replaySendHook = func(_ context.Context, _ rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
		return nil, errors.New("transport disconnected")
	}
	status, _, err = r.handleCommand(ribevents.RefeedLocalCommand, "", []string{
		peerDirect.String(), "owner", "10", "session", "100", "family", family.IPv6Unicast.String(),
	})
	require.Error(t, err)
	assert.Equal(t, statusError, status)
	_, isOper = errors.AsType[*opererr.Error](err)
	assert.True(t, isOper)

	// 5. Argument and tuple refusals.
	badCases := [][]string{
		{},
		{peerDirect.String(), "owner", "10"},
		{"not-an-ip", "owner", "10", "session", "100", "family", "ipv6/unicast"},
		{peerDirect.String(), "wrong", "10", "session", "100", "family", "ipv6/unicast"},
		{peerDirect.String(), "owner", "abc", "session", "100", "family", "ipv6/unicast"},
		{peerDirect.String(), "owner", "0", "session", "100", "family", "ipv6/unicast"},
		{peerDirect.String(), "owner", "10", "wrong", "100", "family", "ipv6/unicast"},
		{peerDirect.String(), "owner", "10", "session", "abc", "family", "ipv6/unicast"},
		{peerDirect.String(), "owner", "10", "session", "0", "family", "ipv6/unicast"},
		{peerDirect.String(), "owner", "10", "session", "100", "wrong", "ipv6/unicast"},
		{peerDirect.String(), "owner", "10", "session", "100", "family", "ipv99/bogus"},
		// Stale/mismatched live session tuple:
		{peerDirect.String(), "owner", "10", "session", "999", "family", "ipv6/unicast"},
		{peerDirect.String(), "owner", "99", "session", "100", "family", "ipv6/unicast"},
	}
	for _, args := range badCases {
		st, _, cmdErr := r.handleCommand(ribevents.RefeedLocalCommand, "", args)
		require.Error(t, cmdErr, "args=%v must fail", args)
		assert.Equal(t, statusError, st)
		_, isOperErr := errors.AsType[*opererr.Error](cmdErr)
		assert.True(t, isOperErr, "args=%v must return *opererr.Error", args)
	}
}
