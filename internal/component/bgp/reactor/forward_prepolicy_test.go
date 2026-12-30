// Design: docs/architecture/bgp/replay-cursor.md -- what a held forward retains for its refresh
// Related: forward_prepolicy.go -- newForwardPrePolicy, forwardPrePolicy.own
// Related: session_write.go -- writeUpdateBody names a forwarded item's input
// Related: forward_body.go -- ownOverflowBodies detaches the input

package reactor

import (
	"bytes"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// prePolicyOpaque is an optional transitive attribute Ze does not recognize
// (code 254, value 0xabcd): the input keeps it byte for byte.
var prePolicyOpaque = []byte{0xc0, 0xfe, 0x02, 0xab, 0xcd}

// sentPrePolicyRecord is one sent announcement as the sent callback saw it:
// the structured input, the same input after a full-JSON round trip, the sent
// attribute section and the route metadata the writer handed over.
type sentPrePolicyRecord struct {
	input     wireu.PrePolicyInput
	decoded   wireu.PrePolicyInput
	sentAttrs []byte
	meta      map[string]any
	err       error
}

// recordSentPrePolicy installs a sent callback on session that records every
// sent UPDATE announcing a route. It runs on the writer's goroutine, so it
// reports a failure in the record rather than failing the test there.
func recordSentPrePolicy(session *Session) <-chan sentPrePolicyRecord {
	records := make(chan sentPrePolicyRecord, 8)
	session.writeMu.Lock()
	defer session.writeMu.Unlock()
	session.onMessageReceived = func(_ *Session, addr netip.Addr, typ msgtype.MessageType, body []byte, wu *wireu.WireUpdate, ctxID bgpctx.ContextID, direction rpc.MessageDirection, _ BufHandle, meta map[string]any, _ string, _ uint64) bool {
		if typ != msgtype.TypeUPDATE || direction != rpc.DirectionSent || wu == nil {
			return false
		}
		sentBody := bytes.Clone(body)
		sent := wireu.NewWireUpdate(sentBody, ctxID)
		announces, err := sentAnnounces(sent)
		if err != nil || !announces {
			return false
		}
		record := sentPrePolicyRecord{input: sentPrePolicyInput(wu.SentOrigin(), sent, "", addr), meta: meta}
		sections, err := wire.ParseUpdateSections(sentBody)
		if err != nil {
			record.err = err
			records <- record
			return false
		}
		record.sentAttrs = bytes.Clone(sections.Attrs(sentBody))
		attrsWire, err := sent.Attrs()
		if err != nil {
			record.err = err
			records <- record
			return false
		}
		msg := bgptypes.RawMessage{Type: msgtype.TypeUPDATE, RawBytes: sentBody, AttrsWire: attrsWire,
			WireUpdate: sent, Direction: rpc.DirectionSent, MessageID: 1, PrePolicy: record.input}
		peer := plugin.PeerInfo{Address: addr, PeerAS: rpc.RemoteASOf(65001)}
		content := bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: plugin.FormatFull}
		event, err := bgp.ParseEvent(bytes.TrimSpace(format.AppendSentMessage(nil, &peer, &msg, content)))
		if err != nil {
			record.err = err
		} else {
			record.decoded = event.PrePolicy
		}
		records <- record
		return false
	}
	return records
}

// awaitSentPrePolicy answers the next recorded announcement, or fails.
func awaitSentPrePolicy(t *testing.T, records <-chan sentPrePolicyRecord) sentPrePolicyRecord {
	t.Helper()
	select {
	case record := <-records:
		require.NoError(t, record.err)
		return record
	case <-time.After(2 * time.Second):
		t.Fatal("the destination was sent no announcement")
		return sentPrePolicyRecord{}
	}
}

// requireSamePrePolicy fails unless the JSON reader decoded what the
// structured reader holds.
func requireSamePrePolicy(t *testing.T, want, got wireu.PrePolicyInput) {
	t.Helper()
	require.Equal(t, want.Rail, got.Rail, "rail")
	require.Equal(t, want.ASN4, got.ASN4, "asn4")
	require.Equal(t, want.AttributesDistinct, got.AttributesDistinct, "attributes distinct")
	require.True(t, bytes.Equal(want.Attributes, got.Attributes), "attributes % x, decoded % x", want.Attributes, got.Attributes)
	require.True(t, bytes.Equal(want.MPNextHop, got.MPNextHop), "MP next hop % x, decoded % x", want.MPNextHop, got.MPNextHop)
}

// forwardPrePolicyRail forwards body from the fixture's source to its
// destination on rail ("general": forwardUpdateCore through the forward
// pool; "route-server": reactorForwardRS), with meta as its route metadata.
func forwardPrePolicyRail(t *testing.T, f *ownershipRailFixture, rail string, body []byte, meta map[string]any) {
	t.Helper()
	update := f.publish(t, f.source, f.ctxID, body)
	update.Meta = meta
	switch rail {
	case "general":
		api := &reactorAPIAdapter{r: f.r}
		if err := api.ForwardUpdatesDirect([]uint64{f.id}, []netip.AddrPort{f.destination.Settings().PeerKey()}, "route-server", plugin.OperatorSender()); err != nil {
			t.Fatal(err)
		}
	case "route-server":
		reactorForwardRS(f.r, update, f.id, f.source.Settings().Address, f.source)
		f.flush(t)
	default:
		t.Fatalf("no rail %q", rail)
	}
}

// TestSentEventCarriesPrePolicyAttributes forwards a received route on both
// forward rails, once through an export filter that prepends to its AS_PATH
// and once through one that edits nothing, and reads each sent event the way
// both bgp-rib readers do: the structured RawMessage input, and the same
// input written as full JSON and parsed back.
//
// VALIDATES: AC-3, A-1 -- a forwarded announcement names the forward rail and
// the source's AS_PATH width; an edited route carries the received attribute
// section, its unrecognized optional attribute included, distinct from the
// sent one; with no filter edit the input shares the sent block exactly when
// the forward's own transformation left it equal; the route metadata the
// export chain read reaches the sent event; JSON and the structured value say
// the same thing.
// PREVENTS: a refresh of a forwarded route replaying the export chain's
// output, or a route recorded with no input at all.
func TestSentEventCarriesPrePolicyAttributes(t *testing.T) {
	for _, rail := range []string{"general", "route-server"} {
		t.Run(rail, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			f.r.filterTransportSeam = aspathEditTransport(t, "as-path-prepend 2")
			f.r.orderedEgressSteps = buildOrderedEgressSteps()
			f.destination.settings.ExportPolicy = answerPolicyAt(t, libraryIntentExport, routepolicy.FinalAccept, "aspath-edit")
			f.destination.refreshForwardFacts()
			records := recordSentPrePolicy(f.destination.session)

			body := withAppendedAttribute(t, ownershipRailBody(family.IPv4Unicast, false, []byte{24, 198, 51, 7}, 7), prePolicyOpaque)
			sections, err := wire.ParseUpdateSections(body)
			require.NoError(t, err)
			received := bytes.Clone(sections.Attrs(body))
			meta := map[string]any{"pre-policy-test": "kept"}
			forwardPrePolicyRail(t, f, rail, body, meta)

			edited := awaitSentPrePolicy(t, records)
			require.Equal(t, wireu.PrePolicyRailForward, edited.input.Rail)
			require.True(t, edited.input.ASN4, "the source context is four-octet")
			require.True(t, edited.input.AttributesDistinct, "the prepend left the input marked as the sent block")
			require.Equal(t, received, edited.input.Attributes, "the input is the received section")
			require.True(t, bytes.Contains(edited.input.Attributes, prePolicyOpaque), "the unrecognized attribute is kept")
			require.NotEqual(t, edited.sentAttrs, edited.input.Attributes, "the input equals the sent attributes")
			require.Nil(t, edited.input.MPNextHop, "a legacy section has no MP next hop")
			require.Equal(t, "kept", edited.meta["pre-policy-test"], "the route metadata reaches the sent event")
			requireSamePrePolicy(t, edited.input, edited.decoded)

			// The same destination with a filter that edits nothing.
			f.r.filterTransportSeam = &answerTransport{reads: []string{rpc.FilterFieldRaw}, answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
			}}
			// The forward's own transformation (RFC 4271 Section 5.1.4 MED
			// removal toward another AS, the Section 9.1.2 local-AS prepend,
			// next-hop:auto) can change the sent block with no filter edit, so
			// the classification follows the bytes actually sent: a shared
			// input only when the sent section equals the received one.
			plain := syncOrderAnnounceBody
			plainSections, err := wire.ParseUpdateSections(plain)
			require.NoError(t, err)
			plainReceived := bytes.Clone(plainSections.Attrs(plain))
			forwardPrePolicyRail(t, f, rail, plain, nil)
			unedited := awaitSentPrePolicy(t, records)
			require.Equal(t, wireu.PrePolicyRailForward, unedited.input.Rail)
			if bytes.Equal(plainReceived, unedited.sentAttrs) {
				require.False(t, unedited.input.AttributesDistinct, "an input equal to the sent block shares it")
				require.Nil(t, unedited.input.Attributes)
			} else {
				require.True(t, unedited.input.AttributesDistinct, "sent % x differs from received % x", unedited.sentAttrs, plainReceived)
				require.Equal(t, plainReceived, unedited.input.Attributes, "the input is the received section")
			}
			requireSamePrePolicy(t, unedited.input, unedited.decoded)
		})
	}
}

// TestPrePolicyInputSurvivesWriterReuse queues forwarded items whose export
// input borrows a pooled read buffer into the overflow queue, then recycles
// that buffer the way the recent-update cache's safety valve does.
//
// VALIDATES: A-1 -- the forward rail names its input without copying it; an
// overflow item owns it before the wait, every item of one update shares one
// copy, and an input already owned is not copied again.
// PREVENTS: a sent event, written after the wait, naming another session's
// bytes as the route's export input.
func TestPrePolicyInputSurvivesWriterReuse(t *testing.T) {
	payload := withAppendedAttribute(t, syncOrderAnnounceBody, prePolicyOpaque)
	sections, err := wire.ParseUpdateSections(payload)
	require.NoError(t, err)
	want := bytes.Clone(sections.Attrs(payload))

	h := bufMuxStd.Get()
	require.NotNil(t, h.Buf, "read buffer pool must hand out a buffer")
	defer returnReadBuffer(h)
	copy(h.Buf, payload)
	update := &ReceivedUpdate{WireUpdate: wireu.NewWireUpdate(h.Buf[:len(payload)], 0), poolBuf: h}

	borrowed := newForwardPrePolicy(update, true)
	require.Equal(t, wireu.PrePolicyRailForward, borrowed.input.rail)
	require.True(t, borrowed.input.asn4)
	require.Equal(t, want, borrowed.input.attributes)
	require.Same(t, &update.WireUpdate.Payload()[4], &borrowed.input.attributes[0], "the rail borrows the section, it copies nothing")

	owned := []byte{0x40, 0x01, 0x01, 0x00}
	already := forwardPrePolicy{input: prePolicyWrite{rail: wireu.PrePolicyRailForward, attributes: owned}}

	fp, key := blockedOverflowPool(t, nil)
	for _, input := range []forwardPrePolicy{borrowed, borrowed, already} {
		require.True(t, fp.dispatchOverflow(key, &fwdItem{peer: &Peer{}, rawBodies: [][]byte{{0x00, 0x00, 0x00, 0x00}}, prePolicy: input}))
	}
	for i := range h.Buf {
		h.Buf[i] = 0xAA
	}

	fp.mu.RLock()
	w := fp.workers[key]
	fp.mu.RUnlock()
	require.NotNil(t, w)
	w.overflowMu.Lock()
	defer w.overflowMu.Unlock()
	require.Len(t, w.overflow, 3)
	first, second, third := w.overflow[0].prePolicy, w.overflow[1].prePolicy, w.overflow[2].prePolicy
	require.Equal(t, want, first.input.attributes, "the overflow item's input survived the recycled buffer")
	require.Nil(t, first.source, "an owned input borrows from no update")
	require.Same(t, &first.input.attributes[0], &second.input.attributes[0], "items of one update share one copy")
	require.Equal(t, wireu.PrePolicyRailForward, second.input.rail)
	require.True(t, second.input.asn4)
	require.Same(t, &owned[0], &third.input.attributes[0], "an owned input is not copied again")
}
