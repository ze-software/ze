// Design: docs/architecture/update-building.md -- local duplicate evidence in the shared Adj-RIB-Out.
// Related: selected_origin_writer_test.go -- issuer, selected-route API and recording session.
package reactor

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a replacement origin receipt keeps a local IPv4 advertisement
// installed at its new selected revision without repeating its final UPDATE.
// PREVENTS: counting a duplicate as newly sent or suppressing a changed ORIGIN.
func TestSelectedOriginDuplicateIPv4Unicast(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	input := selectedOriginBuildInput()
	first, _ := f.issue(t, input, 1)
	answer, err := f.send(t, t.Context(), first)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 1)
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.18.7.0/24")}, updatePrefixes(t, bodies[0], false))

	requireSelectedOriginRepeat(t, f, input, first, 2)

	input.attributes[3] = 2 // ORIGIN changes from IGP to INCOMPLETE.
	changed, _ := f.issue(t, input, 3)
	answer, err = f.send(t, t.Context(), changed)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 2)
	origin, found := bodyPathAttr(t, bodies[1], byte(attribute.AttrOrigin))
	require.True(t, found)
	require.Equal(t, []byte{2}, origin)
}

// VALIDATES: the two old-4.2/api-flow native rules survive independent
// duplicate submissions. A changed traffic-rate is sent, and retiring A
// withdraws its exact native rule while B stays installed at its new revision.
// PREVENTS: treating a replacement receipt as a wire change, losing a rate
// change, or retiring the retained slot during the selected writer's cleanup.
func TestSelectedOriginDuplicateIPv4FlowSpec(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	negotiateForwardTestFamilies(f.peer, family.IPv4Unicast, fam)
	f.peer.refreshForwardFacts()
	ruleA := selectedOriginBuildInput()
	ruleA.family = fam
	ruleA.native = mustHex(t, "1301200000000002200000000003810605910c38")
	ruleA.attributes = mustHex(t, "40010100400200c010088006000000000000")
	ruleB := ruleA
	ruleB.native = mustHex(t, "0c0120ffffffff0220ffffffff")
	ruleB.attributes = mustHex(t, "40010100400200c0100880060000477fff00")
	firstA, _ := f.issue(t, ruleA, 1)
	firstB, _ := f.issue(t, ruleB, 2)
	for _, route := range []rpc.SelectedRoute{firstA, firstB} {
		answer, err := f.send(t, t.Context(), route)
		require.NoError(t, err)
		require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	}
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 2)
	for i, rule := range []originBuildInput{ruleA, ruleB} {
		reach, found := bodyPathAttr(t, bodies[i], byte(attribute.AttrMPReachNLRI))
		require.True(t, found)
		require.Equal(t, append([]byte{0, 1, 133, 0, 0}, rule.native...), reach)
		rate, found := bodyPathAttr(t, bodies[i], byte(attribute.AttrExtCommunity))
		require.True(t, found)
		require.Equal(t, rule.attributes[len(rule.attributes)-8:], rate)
	}
	requireSelectedOriginRepeat(t, f, ruleA, firstA, 3)
	retainedB := requireSelectedOriginRepeat(t, f, ruleB, firstB, 4)

	ruleA.attributes = mustHex(t, "40010100400200c01008800600003f800000")
	changedA, _ := f.issue(t, ruleA, 5)
	answer, err := f.send(t, t.Context(), changedA)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 3)
	reach, found := bodyPathAttr(t, bodies[2], byte(attribute.AttrMPReachNLRI))
	require.True(t, found)
	require.Equal(t, append([]byte{0, 1, 133, 0, 0}, ruleA.native...), reach)
	action, found := bodyPathAttr(t, bodies[2], byte(attribute.AttrExtCommunity))
	require.True(t, found)
	require.Equal(t, mustHex(t, "800600003f800000"), action)

	absent := rpc.SelectedRoute{Kind: rpc.SelectedRouteAbsent, Family: fam.String(), KeyNLRI: ruleA.native, Revision: 6}
	answer, err = f.send(t, t.Context(), absent)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedAbsent, answer.Results[0].Outcome)
	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 4)
	unreach, found := bodyPathAttr(t, bodies[3], byte(attribute.AttrMPUnreachNLRI))
	require.True(t, found)
	require.Equal(t, append([]byte{0, 1, 133}, ruleA.native...), unreach)
	require.Len(t, f.peer.adjOut.routes, 1)
	require.Len(t, f.peer.adjOut.selectedPaths, 1)
	require.Equal(t, retainedB, selectedOriginInstalledAttempt(t, f, firstB, 4))
	readmitted, _ := f.issue(t, ruleA, 7)
	answer, err = f.send(t, t.Context(), readmitted)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 5)
	require.Equal(t, bodies[2], bodies[4], "reannouncing the withdrawn rule owes its complete advertisement")
	require.Equal(t, retainedB, selectedOriginInstalledAttempt(t, f, firstB, 4))
}

func requireSelectedOriginRepeat(t *testing.T, f *selectedOriginFixture, input originBuildInput, prior rpc.SelectedRoute, revision uint64) uint64 {
	t.Helper()
	previousAttempt := selectedOriginInstalledAttempt(t, f, prior, prior.Revision)
	beforeWire := f.conn.written()
	beforeCounts := f.peer.session.updateSendTotals
	repeat, _ := f.issue(t, input, revision)
	require.NotEqual(t, prior.OriginReceipt, repeat.OriginReceipt)
	answer, err := f.send(t, t.Context(), repeat)
	require.NoError(t, err)
	require.Equal(t, beforeWire, f.conn.written(), "a fresh receipt for the same final advertisement repeated the wire UPDATE")
	require.Equal(t, beforeCounts, f.peer.session.updateSendTotals, "a retained advertisement earns no new wire credit")
	require.Equal(t, rpc.SelectedUnchanged, answer.Results[0].Outcome)
	require.Equal(t, revision, answer.Results[0].CurrentRevision)
	attempt := selectedOriginInstalledAttempt(t, f, repeat, revision)
	require.Greater(t, attempt, previousAttempt)
	return attempt
}

func selectedOriginInstalledAttempt(t *testing.T, f *selectedOriginFixture, route rpc.SelectedRoute, revision uint64) uint64 {
	t.Helper()
	_, key, err := selectedNativeKey(route)
	require.NoError(t, err)
	slots, found := f.peer.adjOut.selectedPaths[key]
	require.True(t, found, "the original selected key must still own an advertised slot")
	require.Empty(t, slots.rest)
	entry := f.peer.adjOut.routes[slots.first]
	require.NotNil(t, entry)
	require.Nil(t, entry.owner.source, "this advertisement is locally originated")
	require.True(t, f.owner.SameIncarnation(entry.selection.owner))
	require.Equal(t, key, entry.selection.key)
	require.Equal(t, revision, entry.selection.revision)
	return entry.selection.attempt
}

// A basic-only peer requests and receives the installed route on its original
// connection. Neither marker call may turn the absent capability into a marker.
func TestSelectedOriginRefreshWithoutEnhancedCapability(t *testing.T) {
	checkSelectedOriginRefresh(t, false)
}

// An ordinary reoffer during a negotiated enhanced refresh still needs no
// UPDATE. Only the explicitly marked replay earns the second sent receipt.
func TestSelectedOriginRefreshWithEnhancedCapability(t *testing.T) {
	checkSelectedOriginRefresh(t, true)
}

func checkSelectedOriginRefresh(t *testing.T, enhanced bool) {
	t.Helper()
	f := newSelectedOriginFixture(t, false)
	session := f.peer.session
	localCaps := []capability.Capability{&capability.ASN4{ASN: f.peer.settings.LocalAS}, &capability.RouteRefresh{}, &capability.EnhancedRouteRefresh{}}
	remoteCaps := []capability.Capability{&capability.ASN4{ASN: f.peer.settings.PeerAS}, &capability.RouteRefresh{}}
	if enhanced {
		remoteCaps = append(remoteCaps, &capability.EnhancedRouteRefresh{})
	}
	localOpen, err := message.UnpackOpen(encodeOpenBodyWithCaps(4, 65000, 0, 1, localCaps...))
	require.NoError(t, err)
	session.proposal = preparedOpenForTest(session, localOpen)
	session.peerOpen, err = message.UnpackOpen(encodeOpenBodyWithCaps(4, 65001, 0, 2, remoteCaps...))
	require.NoError(t, err)
	localCaps, err = capability.ParseFromOptionalParams(localOpen.OptionalParams, localOpen.ExtendedParams)
	require.NoError(t, err)
	remoteCaps, err = capability.ParseFromOptionalParams(session.peerOpen.OptionalParams, session.peerOpen.ExtendedParams)
	require.NoError(t, err)
	session.negotiateWith(localCaps, remoteCaps)
	f.peer.negotiated.Store(NewNegotiatedCapabilities(session.negotiated))
	f.peer.refreshForwardFacts()
	require.Equal(t, f.peer.asn4(), session.negotiated.ASN4, "the OPEN and the route encoder must agree on AS_PATH width")
	require.True(t, f.peer.negotiated.Load().RouteRefresh)
	require.Equal(t, enhanced, f.peer.negotiated.Load().EnhancedRouteRefresh)
	require.True(t, f.peer.negotiated.Load().Has(family.IPv4Unicast))

	var sent []uint64
	var requested *message.RouteRefresh
	session.onMessageReceived = func(captured *Session, _ netip.Addr, kind msgtype.MessageType, body []byte, update *wireu.WireUpdate,
		_ bgpctx.ContextID, direction rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		require.Same(t, session, captured)
		if direction == rpc.DirectionReceived && kind == msgtype.TypeROUTEREFRESH {
			requested, err = message.UnpackRouteRefresh(body)
			require.NoError(t, err)
		}
		if direction == rpc.DirectionSent && kind == msgtype.TypeUPDATE {
			sent = append(sent, update.MessageID())
		}
		return false
	}
	input := selectedOriginBuildInput()
	first, _ := f.issue(t, input, 1)
	answer, err := f.send(t, t.Context(), first)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	current, _ := f.issue(t, input, 2)
	answer, err = f.send(t, t.Context(), current)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedUnchanged, answer.Results[0].Outcome)
	require.Len(t, sent, 1)
	before := session.updateSendTotals
	beforeWire := f.conn.written()
	require.Len(t, updateBodies(t, beforeWire), 1)

	refreshFrame := message.PackTo(&message.RouteRefresh{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}, nil)
	require.NoError(t, session.readAndProcessMessage(f.conn, bufio.NewReader(bytes.NewReader(refreshFrame))))
	require.NotNil(t, requested)
	require.Equal(t, message.RouteRefreshNormal, requested.Subtype)
	marker := rpc.SelectRefreshInput{Destination: f.peer.addrString, PeerOwner: f.peer.sourceOwner,
		DestinationSession: session.initialReplay.Load(), Family: (family.Family{AFI: requested.AFI, SAFI: requested.SAFI}).String(),
		Action: rpc.SelectedRefreshBegin, DeadlineMS: time.Now().Add(5 * time.Second).UnixMilli()}
	expectedMarker := rpc.SelectedRefreshNotNegotiated
	if enhanced {
		expectedMarker = rpc.SelectedRefreshWritten
	}
	require.Equal(t, expectedMarker, selectedRefreshCall(t, f.selectedWriterFixture, marker).Outcome)
	answer, err = f.send(t, t.Context(), current)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedUnchanged, answer.Results[0].Outcome)
	require.Len(t, sent, 1)
	batch, err := plugin.NewSelectedBatch(rpc.SelectRoutesInput{Destination: marker.Destination, DestinationSession: marker.DestinationSession,
		Refresh: true, Routes: []rpc.SelectedRoute{current}})
	require.NoError(t, err)
	answer, err = f.api.SelectRoutes(t.Context(), batch, f.owner)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	marker.Action = rpc.SelectedRefreshEnd
	require.Equal(t, expectedMarker, selectedRefreshCall(t, f.selectedWriterFixture, marker).Outcome)
	labels := []string{"route"}
	if enhanced {
		labels = []string{"borr", "route", "eorr"}
	}
	after := f.conn.written()[len(beforeWire):]
	require.Equal(t, labels, refreshWireLabels(t, after))
	for _, frame := range splitWireMessages(t, after) {
		if frame[18] == byte(msgtype.TypeUPDATE) {
			require.Equal(t, beforeWire, frame)
		}
	}
	require.Len(t, sent, 2)
	require.NotEqual(t, sent[0], sent[1])
	require.Equal(t, before.updates+1, session.updateSendTotals.updates)
	require.Equal(t, before.announcedRoutes+1, session.updateSendTotals.announcedRoutes)
	require.Equal(t, before.withdrawnRoutes, session.updateSendTotals.withdrawnRoutes)
}

// VALIDATES: a repeated local identifier zero remains held and uncounted under
// PATHS-LIMIT. Updating that path or replacing its identifier still emits the
// actual announcement and the displaced identifier's withdrawal.
// PREVENTS: disabling duplicate comparison on every session that has a limit.
func TestSelectedOriginDuplicateWithPathsLimit(t *testing.T) {
	for _, limited := range []family.Family{family.IPv4Unicast, family.IPv6Unicast} {
		t.Run(limited.String(), func(t *testing.T) {
			f := newSelectedOriginFixture(t, true)
			f.peer.session.pathsLimit = newPathsLimitAdmission(map[family.Family]uint16{limited: 2},
				map[family.Family]capability.AddPathMode{limited: capability.AddPathSend}, capability.AddPathSend)
			input := selectedOriginBuildInput()
			input.hasPathID = true
			first, _ := f.issue(t, input, 1)
			answer, err := f.send(t, t.Context(), first)
			require.NoError(t, err)
			require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
			requireSelectedOriginRepeat(t, f, input, first, 2)
			input.attributes[3] = 2
			changed, _ := f.issue(t, input, 3)
			answer, err = f.send(t, t.Context(), changed)
			require.NoError(t, err)
			require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
			input.pathID = 7
			replace, _ := f.issue(t, input, 4)
			answer, err = f.send(t, t.Context(), replace)
			require.NoError(t, err)
			require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
			bodies := updateBodies(t, f.conn.written())
			require.Len(t, bodies, 4)
			for i, id := range []uint32{0, 0, 7} {
				offset := 4 + int(binary.BigEndian.Uint16(bodies[i][2:4]))
				require.Equal(t, id, binary.BigEndian.Uint32(bodies[i][offset:]))
				require.Equal(t, first.KeyNLRI, bodies[i][offset+4:])
			}
			origin, found := bodyPathAttr(t, bodies[1], byte(attribute.AttrOrigin))
			require.True(t, found)
			require.Equal(t, []byte{2}, origin)
			require.Equal(t, uint16(4+len(first.KeyNLRI)), binary.BigEndian.Uint16(bodies[3]))
			require.Equal(t, uint32(0), binary.BigEndian.Uint32(bodies[3][2:6]))
			require.Equal(t, first.KeyNLRI, bodies[3][6:6+len(first.KeyNLRI)])
			require.Len(t, f.peer.adjOut.routes, 1)
			selectedOriginInstalledAttempt(t, f, replace, replace.Revision)
		})
	}
}
