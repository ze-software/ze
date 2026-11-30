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
