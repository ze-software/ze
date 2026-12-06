// Design: docs/architecture/core-design.md -- Policy Filter Chain: a refresh of a received route runs the forwarding transformation over the input it first read
// Related: replay_forward.go -- replaysForwardInput, replayForwardInput
// Related: forward_prepolicy_test.go -- the forward fixture and the sent-event recorder

package reactor

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// nonMPAttributes answers attrs without MP_REACH_NLRI and MP_UNREACH_NLRI,
// the block a replay request carries as its export input.
func nonMPAttributes(t *testing.T, attrs []byte) []byte {
	t.Helper()
	kept := []byte{}
	for rest := attrs; len(rest) != 0; {
		_, code, length, header, err := attribute.ParseHeader(rest)
		require.NoError(t, err)
		end := header + int(length)
		require.LessOrEqual(t, end, len(rest))
		if code != attribute.AttrMPReachNLRI && code != attribute.AttrMPUnreachNLRI {
			kept = append(kept, rest[:end]...)
		}
		rest = rest[end:]
	}
	return kept
}

// replayedInput answers record's export input with its bytes materialized, as
// bgp-rib hands it back on a replay request.
func replayedInput(t *testing.T, record sentPrePolicyRecord) wireu.PrePolicyInput {
	t.Helper()
	input := record.input
	if !input.AttributesDistinct {
		input.Attributes = nonMPAttributes(t, record.sentAttrs)
		input.AttributesDistinct = true
	}
	return input
}

// forwardReplayBatch answers the replay request bgp-rib sends for the route
// raw of fam the fixture's destination holds, first sent as record: the sent
// view, the recorded export input, the held sent receipt and the received
// revision of the fixture's last published UPDATE.
func forwardReplayBatch(t *testing.T, f *ownershipRailFixture, fam family.Family, raw []byte, record sentPrePolicyRecord) bgptypes.NLRIBatch {
	t.Helper()
	held, err := nlri.NewWireNLRI(fam, raw, false)
	require.NoError(t, err)
	destination := f.destination.session
	destination.writeMu.Lock()
	receipt := destination.sentReceipt.MessageID()
	destination.writeMu.Unlock()
	require.NotZero(t, receipt, "the first send produced no ownership receipt")
	source := f.source.currentSession()
	require.NotNil(t, source)
	return bgptypes.NLRIBatch{
		Family:            fam,
		NLRIs:             []nlri.NLRI{held},
		NextHop:           bgptypes.NewNextHopExplicit(netip.MustParseAddr("10.0.0.1")),
		Wire:              attribute.NewAttributesWire(record.sentAttrs, bgpctx.APIContextID),
		PrePolicy:         replayedInput(t, record),
		Replay:            bgptypes.ReplayRefresh,
		SentOwnerMessage:  receipt,
		SourcePolicyEpoch: f.source.sourcePolicyEpoch.Load(),
		ReplaySource: bgptypes.ReplaySource{Peer: f.source.Settings().Address.String(), Owner: f.source.sourceOwner,
			ConnectionID: source.connectionID, Message: f.id},
	}
}

// replayForward sends batch to the fixture's destination through the real
// update-route entry of the reactor, as the operator.
func replayForward(t *testing.T, f *ownershipRailFixture, batch *bgptypes.NLRIBatch) error {
	t.Helper()
	api := &reactorAPIAdapter{r: f.r}
	var output rpc.UpdateRouteOutput
	return api.announceNLRIBatch(t.Context(), selector.Addr(f.destination.Settings().Address), *batch, plugin.OperatorSender(), &output)
}

// requireSameSend fails unless the refresh put the first send's attributes on
// the wire, AS_PATH included, and its forward read the first send's input.
func requireSameSend(t *testing.T, first, again sentPrePolicyRecord) {
	t.Helper()
	_, _, firstPath, found := attribute.AttrFind(first.sentAttrs, attribute.AttrASPath)
	require.True(t, found, "the first send carried no AS_PATH: % x", first.sentAttrs)
	_, _, againPath, found := attribute.AttrFind(again.sentAttrs, attribute.AttrASPath)
	require.True(t, found, "the refresh carried no AS_PATH: % x", again.sentAttrs)
	require.True(t, bytes.Equal(firstPath, againPath), "refresh AS_PATH % x, want the path first sent % x", againPath, firstPath)
	require.True(t, bytes.Equal(first.sentAttrs, again.sentAttrs), "refresh attributes % x, want the ones first sent % x", again.sentAttrs, first.sentAttrs)
	require.Equal(t, wireu.PrePolicyRailForward, again.input.Rail, "the refresh left through another producer than the forward rail")
	requireSamePrePolicy(t, replayedInput(t, first), replayedInput(t, again))
	require.Equal(t, true, again.meta[metaKeyReplay], "the refresh's sent event does not say it restates a held route")
}

// TestRefreshForwardedRouteKeepsRailOrder forwards a received route to the
// fixture's destination on each forward rail, then refreshes it twice through
// the update-route entry with the request bgp-rib builds from the sent event.
//
// VALIDATES: AC-1, AC-4 -- a refresh of a received route leaves through the
// forwarding transformation over the received input, so the wire carries the
// AS_PATH and attributes of the first send however often it is refreshed:
// with an export member that prepends and with one that edits nothing, from a
// four-octet source and from a two-octet one whose section ingest reconciled.
// PREVENTS: the refresh passing the originate gate over the sent view, where
// the prepend member lengthens the path on every refresh and the forwarding
// transformation of the source never runs.
func TestRefreshForwardedRouteKeepsRailOrder(t *testing.T) {
	raw := []byte{24, 198, 51, 41}
	for _, width := range []struct {
		name string
		asn4 bool
		path []byte
	}{
		{name: "four-octet source", asn4: true, path: prePolicyRailPath},
		{name: "two-octet source", asn4: false, path: prePolicyRailPathTwo},
	} {
		for _, member := range []string{"prepends", "edits nothing"} {
			for _, rail := range []string{"general", "route-server"} {
				t.Run(width.name+"/"+member+"/"+rail, func(t *testing.T) {
					transport := prePolicyRailAccepting()
					if member == "prepends" {
						transport = aspathEditTransport(t, "as-path-prepend 2")
					}
					f := newPrePolicyRailFixture(t, transport)
					body := prePolicyRailBody(raw, prePolicyRailOrigin, width.path, prePolicyRailNextHop, prePolicyOpaque)
					if !width.asn4 {
						dispatched, _ := prePolicyRailIngest(t, f.source, false, bytes.Clone(body))
						body = bytes.Clone(dispatched.Payload())
						f.ctxID = dispatched.SourceCtxID()
					}
					records := recordSentPrePolicy(f.destination.session)
					forwardPrePolicyRail(t, f, rail, body, nil)
					first := awaitSentPrePolicy(t, records)
					require.Equal(t, wireu.PrePolicyRailForward, first.input.Rail)
					if member == "prepends" {
						require.True(t, first.input.AttributesDistinct, "the prepend left the input marked as the sent block")
					}

					batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
					for refresh := range 2 {
						require.NoError(t, replayForward(t, f, &batch), "refresh %d", refresh)
						requireSameSend(t, first, awaitSentPrePolicy(t, records))
					}
				})
			}
		}
	}
}

// TestRefreshReceivedAttributeProvenance refreshes received routes whose
// attributes the forwarding transformation treats by where they came from.
//
// VALIDATES: AC-2, AC-4 -- the refresh hands the forwarding transformation
// the received section itself: a received MED and an attribute Ze does not
// recognize are judged again as received ones, and a received IPv6 next hop of
// two addresses is restated whole, so the destination is sent what the first
// send sent it.
// PREVENTS: the refresh judging attributes Ze emitted as if it had received
// them, and an MP next hop rebuilt from one parsed address.
func TestRefreshReceivedAttributeProvenance(t *testing.T) {
	t.Run("received MED and opaque attribute", func(t *testing.T) {
		raw := []byte{24, 198, 51, 42}
		body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyRailMED(42), prePolicyOpaque)
		received := receivedAttributes(t, body)
		for _, rail := range []string{"general", "route-server"} {
			t.Run(rail, func(t *testing.T) {
				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				records := recordSentPrePolicy(f.destination.session)
				forwardPrePolicyRail(t, f, rail, body, nil)
				first := awaitSentPrePolicy(t, records)
				require.Equal(t, received, recordedInputAttributes(t, first), "the first send's input is the received section")

				require.NoError(t, replayForward(t, f, new(forwardReplayBatch(t, f, family.IPv4Unicast, raw, first))))
				again := awaitSentPrePolicy(t, records)
				requireSameSend(t, first, again)
				require.Equal(t, received, recordedInputAttributes(t, again), "the refresh judged another section than the received one")
				require.Equal(t, true, again.meta[filterapi.MetaKeyRebuilt], "the refresh's route metadata does not say the route was rebuilt")
			})
		}
	})

	t.Run("received two-address IPv6 next hop", func(t *testing.T) {
		raw := []byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x43}
		nextHop := append(netip.MustParseAddr("2001:db8::1").AsSlice(), netip.MustParseAddr("fe80::1").AsSlice()...)
		reach, field := prePolicyRailMPReach(family.IPv6Unicast, nextHop, raw)
		body := prePolicyRailBody(nil, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailMED(43), reach)
		for _, rail := range []string{"general", "route-server"} {
			t.Run(rail, func(t *testing.T) {
				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				f.destination.negotiated.Load().families[family.IPv6Unicast] = true
				f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
				f.destination.refreshForwardFacts()
				records := recordSentPrePolicy(f.destination.session)
				forwardPrePolicyRail(t, f, rail, body, nil)
				first := awaitSentPrePolicy(t, records)
				require.Equal(t, field, first.input.MPNextHop, "the first send's input is the received next-hop field")

				require.NoError(t, replayForward(t, f, new(forwardReplayBatch(t, f, family.IPv6Unicast, raw, first))))
				again := awaitSentPrePolicy(t, records)
				requireSameSend(t, first, again)
				require.Equal(t, field, again.input.MPNextHop, "the refresh rebuilt another next-hop field than the received one")
			})
		}
	})
}

// TestRefreshForwardWithoutProvenanceWritesNothing sends the destination a
// received route, then replays it with each defect of its provenance.
//
// VALIDATES: AC-4 -- "A replay lacking a valid held/source fence writes
// nothing": a replay that names no source, a source session the engine does
// not hold, another peer than that session's, a superseded import epoch, no
// sent receipt, unregistered route metadata or another family's next-hop
// field is refused before anything is queued; and a replay under a receipt
// the destination no longer holds is admitted and written nothing.
// PREVENTS: the engine relaying a received route on the caller's word, by an
// address lookup of the current source, or over an advertisement the
// destination replaced.
func TestRefreshForwardWithoutProvenanceWritesNothing(t *testing.T) {
	raw := []byte{24, 198, 51, 44}
	body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyRailMED(44))
	f := newPrePolicyRailFixture(t, aspathEditTransport(t, "as-path-prepend 2"))
	records := recordSentPrePolicy(f.destination.session)
	forwardPrePolicyRail(t, f, "general", body, nil)
	first := awaitSentPrePolicy(t, records)
	f.flush(t)
	valid := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
	written := len(f.conn.written())

	for _, tc := range []struct {
		name   string
		mutate func(*bgptypes.NLRIBatch)
	}{
		{name: "no source", mutate: func(batch *bgptypes.NLRIBatch) { batch.ReplaySource = bgptypes.ReplaySource{} }},
		{name: "no source connection", mutate: func(batch *bgptypes.NLRIBatch) { batch.ReplaySource.ConnectionID = 0 }},
		{name: "a connection the engine does not hold", mutate: func(batch *bgptypes.NLRIBatch) { batch.ReplaySource.ConnectionID += 1 << 40 }},
		{name: "another owner", mutate: func(batch *bgptypes.NLRIBatch) { batch.ReplaySource.Owner = f.other.sourceOwner }},
		{name: "another peer than the source session's", mutate: func(batch *bgptypes.NLRIBatch) {
			batch.ReplaySource.Peer = f.other.Settings().Address.String()
		}},
		{name: "a superseded import epoch", mutate: func(batch *bgptypes.NLRIBatch) { batch.SourcePolicyEpoch++ }},
		{name: "no sent receipt", mutate: func(batch *bgptypes.NLRIBatch) { batch.SentOwnerMessage = 0 }},
		{name: "unregistered route metadata", mutate: func(batch *bgptypes.NLRIBatch) {
			batch.PrePolicyMeta = map[string]any{"replay-forward-test-unregistered": "x"}
		}},
		{name: "the next-hop field of another family", mutate: func(batch *bgptypes.NLRIBatch) {
			batch.PrePolicy.MPNextHop = []byte{0, 2, 1, 0}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch := valid
			tc.mutate(&batch)
			require.Error(t, replayForward(t, f, &batch))
			f.flush(t)
			require.Len(t, f.conn.written(), written, "a refused replay reached the wire")
		})
	}

	// A receipt the destination does not hold passes every source check, so
	// the Adj-RIB-Out fence alone withholds it. The marker route queued behind
	// it on the same worker proves the fenced replay was decided: the wire
	// gained the marker's UPDATE and no other.
	superseded := valid
	superseded.SentOwnerMessage += 1 << 40
	require.NoError(t, replayForward(t, f, &superseded))
	f.marker(t, "cached", 45)
	f.flush(t)
	require.Len(t, updateBodies(t, f.conn.written()[written:]), 1, "the replay under a superseded receipt was written")
}

// TestReplayPolicyMetadataKeepsRegisteredKinds proves how the relay types the
// route metadata a replay request carries.
//
// VALIDATES: AC-4 -- the forwarding transformation reads each registered
// metadata value in the Go type its key holds, on both transports, beside the
// rebuilt and replay markers; a value outside its kind is refused.
// PREVENTS: a JSON number reaching a filter that reads an octet, which reads
// it as an absent key and judges a stale route fresh.
func TestReplayPolicyMetadataKeepsRegisteredKinds(t *testing.T) {
	markers, err := replayPolicyMetadata(nil)
	require.NoError(t, err)
	require.Equal(t, map[string]any{filterapi.MetaKeyRebuilt: true, metaKeyReplay: true}, markers)

	_, err = replayPolicyMetadata(map[string]any{"replay-forward-test-unregistered": "x"})
	require.ErrorIs(t, err, errReplayMetadata)

	for _, tc := range []struct {
		name  string
		kind  policyview.MetadataKind
		value any
		want  any
		ok    bool
	}{
		{name: "octet from the typed transport", kind: policyview.MetadataOctet, value: uint8(2), want: uint8(2), ok: true},
		{name: "octet from JSON", kind: policyview.MetadataOctet, value: float64(2), want: uint8(2), ok: true},
		{name: "octet zero from JSON", kind: policyview.MetadataOctet, value: float64(0), want: uint8(0), ok: true},
		{name: "octet 255 from JSON", kind: policyview.MetadataOctet, value: float64(255), want: uint8(255), ok: true},
		{name: "octet past its range", kind: policyview.MetadataOctet, value: float64(256)},
		{name: "negative octet", kind: policyview.MetadataOctet, value: float64(-1)},
		{name: "fractional octet", kind: policyview.MetadataOctet, value: 1.5},
		{name: "octet as text", kind: policyview.MetadataOctet, value: "2"},
		{name: "text", kind: policyview.MetadataText, value: "customer", want: "customer", ok: true},
		{name: "text as a flag", kind: policyview.MetadataText, value: true},
		{name: "flag false", kind: policyview.MetadataFlag, value: false, want: false, ok: true},
		{name: "flag as text", kind: policyview.MetadataFlag, value: "true"},
		{name: "no kind", kind: policyview.MetadataUnspecified, value: "x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := replayMetadataValue(tc.kind, tc.value)
			require.Equal(t, tc.ok, ok)
			if tc.ok {
				require.Equal(t, tc.want, got)
			}
		})
	}
}
