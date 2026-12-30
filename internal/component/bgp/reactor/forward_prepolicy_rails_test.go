// Design: docs/architecture/bgp/replay-cursor.md -- what a held forward retains for its refresh
// Related: forward_prepolicy_test.go -- recordSentPrePolicy and forwardPrePolicyRail, the rails these tests drive
// Related: sent_prepolicy.go -- sentPrePolicyInput, the sent callback's input
// Related: forward_prepolicy.go -- newForwardPrePolicy, the forward rail's input
// Related: as4_ingest_collapse_test.go -- collapseRecvSession and collapseReceive, the ingest prePolicyRailIngest drives

package reactor

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	// prePolicyRailOrigin is ORIGIN IGP; prePolicyRailPath is the four-octet
	// AS_PATH [65001]; prePolicyRailPathTwo is the same path two octets wide,
	// as a session that negotiated two-octet AS numbers receives it.
	prePolicyRailOrigin  = []byte{0x40, 0x01, 0x01, 0x00}
	prePolicyRailPath    = []byte{0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9}
	prePolicyRailPathTwo = []byte{0x40, 0x02, 0x04, 0x02, 0x01, 0xfd, 0xe9}
	// prePolicyRailNextHop is NEXT_HOP 10.0.0.1.
	prePolicyRailNextHop = []byte{0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01}
)

// prePolicyRailMED answers a MULTI_EXIT_DISC of value, the fingerprint that
// tells one forwarded route from another on the sent side.
func prePolicyRailMED(value byte) []byte {
	return []byte{0x80, 0x04, 0x04, 0x00, 0x00, 0x00, value}
}

// prePolicyRailBody answers an UPDATE body with no withdrawn routes, the
// concatenated attributes and the body NLRI nlri.
func prePolicyRailBody(nlri []byte, attributes ...[]byte) []byte {
	var attrs []byte
	for _, attribute := range attributes {
		attrs = append(attrs, attribute...)
	}
	body := []byte{0, 0, byte(len(attrs) >> 8), byte(len(attrs))}
	body = append(body, attrs...)
	return append(body, nlri...)
}

// prePolicyRailMPReach answers an MP_REACH_NLRI attribute of fam with the
// next-hop octets nextHop, the reserved octet and nlri (RFC 4760 Section 3),
// and the next-hop field the sent event names for it: AFI, SAFI, length and
// next hop.
func prePolicyRailMPReach(fam family.Family, nextHop, nlri []byte) (attribute, field []byte) {
	field = append([]byte{byte(fam.AFI >> 8), byte(fam.AFI), byte(fam.SAFI), byte(len(nextHop))}, nextHop...)
	value := append(bytes.Clone(field), 0)
	value = append(value, nlri...)
	attribute = append([]byte{0x90, 14, byte(len(value) >> 8), byte(len(value))}, value...)
	return attribute, field
}

// prePolicyRailAccepting answers a filter transport that accepts every route
// unchanged.
func prePolicyRailAccepting() *answerTransport {
	return &answerTransport{reads: []string{rpc.FilterFieldRaw}, answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	}}
}

// newPrePolicyRailFixture answers the forward fixture with an export chain of
// one operator filter answered by transport on the destination.
func newPrePolicyRailFixture(t *testing.T, transport *answerTransport) *ownershipRailFixture {
	t.Helper()
	f := ownershipRailNew(t, nil)
	f.r.filterTransportSeam = transport
	f.r.orderedEgressSteps = buildOrderedEgressSteps()
	f.destination.settings.ExportPolicy = answerPolicyAt(t, libraryIntentExport, routepolicy.FinalAccept, "prepolicy-rail")
	f.destination.refreshForwardFacts()
	return f
}

// receivedAttributes answers a copy of body's path-attribute section.
func receivedAttributes(t *testing.T, body []byte) []byte {
	t.Helper()
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	return bytes.Clone(sections.Attrs(body))
}

// TestForwardRejectedRouteRecordsNoInput forwards a route the destination's
// export filter rejects, then one it accepts, on both forward rails.
//
// VALIDATES: AC-3 -- a route export policy denied is never sent, so no sent
// event names an input for it; the next accepted route is the first sent
// announcement and carries its own forward input.
// PREVENTS: a denied route's input reaching bgp-rib, which would then hold
// and refresh a route the peer was never sent.
func TestForwardRejectedRouteRecordsNoInput(t *testing.T) {
	for _, rail := range []string{"general", "route-server"} {
		t.Run(rail, func(t *testing.T) {
			f := newPrePolicyRailFixture(t, &answerTransport{reads: []string{rpc.FilterFieldRaw},
				answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
					return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
				}})
			records := recordSentPrePolicy(f.destination.session)

			rejected := prePolicyRailBody([]byte{24, 198, 51, 21}, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyRailMED(21))
			forwardPrePolicyRail(t, f, rail, rejected, nil)
			f.r.filterTransportSeam = prePolicyRailAccepting()
			accepted := prePolicyRailBody([]byte{24, 198, 51, 22}, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyRailMED(22))
			forwardPrePolicyRail(t, f, rail, accepted, nil)

			first := awaitSentPrePolicy(t, records)
			require.True(t, bytes.Contains(first.sentAttrs, prePolicyRailMED(22)),
				"the first sent announcement is the accepted route, so the rejected one was sent nothing: % x", first.sentAttrs)
			require.False(t, bytes.Contains(first.sentAttrs, prePolicyRailMED(21)), "the rejected route's attributes were sent")
			require.Equal(t, wireu.PrePolicyRailForward, first.input.Rail)
			requireSamePrePolicy(t, first.input, first.decoded)
		})
	}
}

// TestForwardSplitUpdateCarriesInputOnEveryPiece forwards one received UPDATE
// that fits a 4096-octet message, through an export filter that prepends two
// ASNs to its AS_PATH, so the edited route no longer fits and is split, on
// both forward rails.
//
// VALIDATES: AC-3 -- every sent UPDATE the split writes names the same
// forward input: the whole received attribute section, distinct from the
// prepended sent one.
// PREVENTS: the routes of a later piece stored with no input, or with the
// export chain's output as their input, so their refresh is refused or
// prepends twice.
func TestForwardSplitUpdateCarriesInputOnEveryPiece(t *testing.T) {
	// 1011 /24 routes: a 4094-octet UPDATE as received, 4102 after the
	// prepend's eight AS_PATH octets.
	nlri := make([]byte, 0, 4044)
	for route := range 1011 {
		nlri = append(nlri, 24, 10, byte(route>>8), byte(route))
	}
	body := prePolicyRailBody(nlri, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyRailMED(23))
	received := receivedAttributes(t, body)
	for _, rail := range []string{"general", "route-server"} {
		t.Run(rail, func(t *testing.T) {
			f := newPrePolicyRailFixture(t, aspathEditTransport(t, "as-path-prepend 2"))
			maxMsgSize := f.destination.forwardFacts().maxMsgSize
			require.LessOrEqual(t, len(body)+19, maxMsgSize, "the received UPDATE fits one message")
			require.Greater(t, len(body)+19+8, maxMsgSize, "the prepended UPDATE does not")
			records := recordSentPrePolicy(f.destination.session)

			forwardPrePolicyRail(t, f, rail, body, nil)
			for piece := range 2 {
				record := awaitSentPrePolicy(t, records)
				require.Equal(t, wireu.PrePolicyRailForward, record.input.Rail, "piece %d", piece)
				require.True(t, record.input.AttributesDistinct, "piece %d: the prepend left the input marked as the sent block", piece)
				require.Equal(t, received, record.input.Attributes, "piece %d: the input is the received section", piece)
				requireSamePrePolicy(t, record.input, record.decoded)
			}
		})
	}
}

// TestForwardKeepsReceivedMPNextHop forwards a received IPv6 route whose
// MP_REACH_NLRI carries a global and a link-local next hop, on both forward
// rails.
//
// VALIDATES: AC-3, AC-4 -- the forward input names the received next-hop
// field complete, 32 octets, whatever next hop the destination is sent, and
// the full-JSON event carries the same octets.
// PREVENTS: a refresh of a forwarded IPv6 route judging the next hop Ze
// emitted, or losing the link-local address.
func TestForwardKeepsReceivedMPNextHop(t *testing.T) {
	nextHop := append(netip.MustParseAddr("2001:db8::1").AsSlice(), netip.MustParseAddr("fe80::1").AsSlice()...)
	reach, field := prePolicyRailMPReach(family.IPv6Unicast, nextHop, []byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x25})
	body := prePolicyRailBody(nil, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailMED(25), reach)
	for _, rail := range []string{"general", "route-server"} {
		t.Run(rail, func(t *testing.T) {
			f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
			f.destination.negotiated.Load().families[family.IPv6Unicast] = true
			f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
			f.destination.refreshForwardFacts()
			records := recordSentPrePolicy(f.destination.session)

			forwardPrePolicyRail(t, f, rail, body, nil)
			record := awaitSentPrePolicy(t, records)
			require.Equal(t, wireu.PrePolicyRailForward, record.input.Rail)
			require.Equal(t, field, record.input.MPNextHop, "the input is the received next-hop field")
			requireSamePrePolicy(t, record.input, record.decoded)
		})
	}
}

// prePolicyRailIngest drives body through processMessage on a session that
// negotiated the AS number width asn4 with source's peer, and answers the
// UPDATE ingest dispatched (the payload and context every forward rail is
// handed) and the session's own receive context.
func prePolicyRailIngest(t *testing.T, source *Peer, asn4 bool, body []byte) (*wireu.WireUpdate, bgpctx.ContextID) {
	t.Helper()
	settings := &PeerSettings{
		Connection:    ConnectionBoth,
		Address:       source.Settings().Address,
		LocalAS:       source.Settings().LocalAS,
		GlobalLocalAS: source.Settings().LocalAS,
		PeerAS:        source.Settings().PeerAS,
		RouterID:      source.Settings().RouterID,
	}
	session, recvCtxID := collapseRecvSession(t, settings, asn4)
	collapseEstablish(t, session)
	return collapseReceive(t, session, body), recvCtxID
}

// recordedInputAttributes answers the non-MP attributes record's input names:
// its own block when it is distinct, else the sent block it shares. Callers
// forward no MP_REACH_NLRI, so the whole sent section is non-MP.
func recordedInputAttributes(t *testing.T, record sentPrePolicyRecord) []byte {
	t.Helper()
	if record.input.AttributesDistinct {
		require.NotEqual(t, record.sentAttrs, record.input.Attributes, "a distinct input differs from the sent block")
		return record.input.Attributes
	}
	return record.sentAttrs
}

// TestForwardTwoOctetSourceRecordsReconciledInput receives a route on a
// session that negotiated two-octet AS numbers, through the real ingest, and
// forwards what ingest dispatched to a four-octet destination, on both
// forward rails.
//
// VALIDATES: AC-3, AC-4 -- ingest reconciles a two-octet UPDATE to four-octet
// form and relabels its context (RFC 6793 Section 4.2.3; as4.md, "Where it
// runs"), so the forward input names a four-octet width, true on both
// transports, and holds the reconciled section rather than the two-octet one
// the peer sent: the destination's export chain judged the reconciled one.
// PREVENTS: a refresh judging the two-octet wire bytes, which no export member
// read, or reading the reconciled four-octet AS_PATH at two octets.
func TestForwardTwoOctetSourceRecordsReconciledInput(t *testing.T) {
	body := prePolicyRailBody([]byte{24, 198, 51, 26}, prePolicyRailOrigin, prePolicyRailPathTwo, prePolicyRailNextHop, prePolicyRailMED(26))
	for _, rail := range []string{"general", "route-server"} {
		t.Run(rail, func(t *testing.T) {
			f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
			dispatched, recvCtxID := prePolicyRailIngest(t, f.source, false, bytes.Clone(body))
			recvCtx := bgpctx.Registry.Get(recvCtxID)
			require.NotNil(t, recvCtx)
			require.False(t, recvCtx.ASN4(), "the source session negotiated two-octet AS numbers")
			reconciledCtx := bgpctx.Registry.Get(dispatched.SourceCtxID())
			require.NotNil(t, reconciledCtx, "ingest labels its payload with a registered context")
			require.True(t, reconciledCtx.ASN4(), "ingest relabels the reconciled payload four-octet")
			reconciledBody := bytes.Clone(dispatched.Payload())
			path, ok := bodyPathAttr(t, reconciledBody, byte(attribute.AttrASPath))
			require.True(t, ok)
			require.Equal(t, prePolicyRailPath[3:], path, "ingest widened the AS_PATH [65001] to four octets")
			reconciled := receivedAttributes(t, reconciledBody)
			require.NotEqual(t, receivedAttributes(t, body), reconciled, "the reconciled section is not the two-octet wire section")

			// forwardPrePolicyRail publishes under f.ctxID, which is here the
			// context ingest labeled its payload with.
			f.ctxID = dispatched.SourceCtxID()
			records := recordSentPrePolicy(f.destination.session)
			forwardPrePolicyRail(t, f, rail, reconciledBody, nil)
			record := awaitSentPrePolicy(t, records)
			require.Equal(t, wireu.PrePolicyRailForward, record.input.Rail)
			require.True(t, record.input.ASN4, "the forward input is the reconciled four-octet section")
			require.Equal(t, reconciled, recordedInputAttributes(t, record), "the input is the reconciled section")
			requireSamePrePolicy(t, record.input, record.decoded)
		})
	}
}

// TestSentEventKeepsAnEmptyForwardInput hands the sent callback a forward-rail
// write whose input section holds only an MP_REACH_NLRI, for a sent UPDATE
// that carries ORIGIN and AS_PATH beside it.
//
// VALIDATES: AC-3 -- the input is an empty non-MP block, distinct from the
// sent one and present (non-nil) on both transports, and keeps its MP
// next-hop field.
// PREVENTS: an empty input read as "equal to the sent block" or as no input,
// so a refresh judges attributes the input never had or refuses the route.
func TestSentEventKeepsAnEmptyForwardInput(t *testing.T) {
	nlri := []byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x27}
	inputReach, field := prePolicyRailMPReach(family.IPv6Unicast, netip.MustParseAddr("2001:db8::1").AsSlice(), nlri)
	sentReach, _ := prePolicyRailMPReach(family.IPv6Unicast, netip.MustParseAddr("2001:db8::ff").AsSlice(), nlri)
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	sentBody := prePolicyRailBody(nil, prePolicyRailOrigin, prePolicyRailPath, sentReach)
	sent := wireu.NewWireUpdate(sentBody, encoding)
	origin := &wireu.SentOrigin{PrePolicyRail: wireu.PrePolicyRailForward, PrePolicyASN4: true, PrePolicyAttributes: inputReach}

	input := sentPrePolicyInput(origin, sent, "", netip.MustParseAddr("10.0.0.2"))
	require.Equal(t, wireu.PrePolicyRailForward, input.Rail)
	require.True(t, input.AttributesDistinct, "an empty input differs from the sent ORIGIN and AS_PATH")
	require.NotNil(t, input.Attributes, "the empty block is present")
	require.Empty(t, input.Attributes)
	require.Equal(t, field, input.MPNextHop)

	attrsWire, err := sent.Attrs()
	require.NoError(t, err)
	message := bgptypes.RawMessage{Type: msgtype.TypeUPDATE, RawBytes: sentBody, AttrsWire: attrsWire,
		WireUpdate: sent, Direction: rpc.DirectionSent, MessageID: 27, PrePolicy: input}
	peer := plugin.PeerInfo{Address: netip.MustParseAddr("10.0.0.2"), PeerAS: rpc.RemoteASOf(65001)}
	content := bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: plugin.FormatFull}
	event, err := bgp.ParseEvent(bytes.TrimSpace(format.AppendSentMessage(nil, &peer, &message, content)))
	require.NoError(t, err)
	require.NotNil(t, event.PrePolicy.Attributes, "the JSON reader keeps the empty block present")
	requireSamePrePolicy(t, input, event.PrePolicy)
}

// TestUnreadableSentInputNamesTheInstance sends an UPDATE whose export input is cut
// short to the peer 10.0.0.2 of the default instance, then to the one of blue.
//
// VALIDATES: the log line and the warning of each give the reset of that peer in its
// instance, and one warning does not replace the other.
// PREVENTS: an operator who runs the printed command and resets the peer of the default
// instance at the same address, or who has to fill in an address.
// MUTATION: reportSentInputUnrecorded with instance "".
func TestUnreadableSentInputNamesTheInstance(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	sink := closeLogSink(t)
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	body := prePolicyRailBody([]byte{24, 198, 51, 100}, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop)
	origin := &wireu.SentOrigin{PrePolicyRail: wireu.PrePolicyRailForward, PrePolicyASN4: true, PrePolicyAttributes: []byte{0x40, 0x01}}
	resets := map[string]string{
		"":     "ze request peer 10.0.0.2 teardown 4",
		"blue": "ze request network instance blue peer 10.0.0.2 teardown 4",
	}
	for instance := range resets {
		input := sentPrePolicyInput(origin, wireu.NewWireUpdate(body, encoding), instance, netip.MustParseAddr("10.0.0.2"))
		require.False(t, input.Recorded(), "an input that cannot be read is not recorded")
	}

	logged := map[string]any{}
	for _, record := range closeRecordsWith(closeLogRecords(t, sink), "code", codeDoctorBGPExportInputUnusable) {
		instance, named := record["network-instance"].(string)
		require.True(t, named)
		logged[instance] = record["fix"]
	}
	raised := map[string]string{}
	for _, issue := range report.Warnings() {
		require.Equal(t, codeDoctorBGPExportInputUnusable, issue.Code)
		raised[issue.NetworkInstance] = issue.Fix
		if issue.NetworkInstance == "blue" {
			require.Contains(t, issue.Message, "sent to 10.0.0.2 of network instance blue")
		}
	}
	require.Equal(t, resets, raised)
	require.Len(t, logged, len(resets))
	for instance, reset := range resets {
		require.Equal(t, reset, logged[instance])
	}
}
