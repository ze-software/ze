// Design: docs/architecture/wire/attributes.md -- RFC 9774 Section 3 bridge AS_SET send exemption.
// Related: session_write.go -- writeUpdateBody, writeUpdateBodyAllowASSet, writeUpdateBodyWithOptions.
// Related: reactor_api_batch.go -- AnnounceNLRIBatch, initBatchOwner, queueBehindForwards.
// Related: rfc9774_send_test.go -- default send-guard withdrawal tests.

package reactor

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

const (
	bridgeASSetPeerAddr        = "192.0.2.2"
	bridgeASSetNextHop         = "192.0.2.1"
	bridgeASSetWithdrawnMetric = "ze_bgp_as_set_withdrawn_total"
)

// TestWriteUpdateBodySendsBridgeOriginatedSet proves AC-11's narrow send-guard
// exemption for routes originated under a verified `ze exabgp plugin` grant
// (RFC 9774 Section 3 operator-configured transition exception).
//
// RFC requirement: RFC9774-3-1 positive -- under the operator-configured
// `ze exabgp plugin` bridge exemption, writeUpdateBodyAllowASSet and
// AnnounceNLRIBatch with AllowASSet true transmit the AS_SET segment intact.
//
// VALIDATES: writeUpdateBodyAllowASSet(..., raw=false, allowASSet=true) and
// AnnounceNLRIBatch with AllowASSet=true emit the UPDATE onto the wire with its
// AS_SET segment (type 1) intact and leave ze_bgp_as_set_withdrawn_total at 0.
// PREVENTS: the RFC 9774 send guard withdrawing a route that an operator's
// migrated ExaBGP script explicitly originated with an AS_SET.
func TestWriteUpdateBodySendsBridgeOriginatedSet(t *testing.T) {
	t.Run("writeUpdateBodyAllowASSet sends bridge-originated AS_SET", func(t *testing.T) {
		peer, conn := newAnnouncePeer(t, bridgeASSetPeerAddr)
		registry := newSpyRegistry()
		peer.session.prefixMetrics = initReactorMetrics(registry, "test", bridgeASSetPeerAddr, "65001")

		prefix := []byte{24, 10, 97, 74}
		setPath := append(rfc9774Segment(rfc9774SegSequence, 2, 65001), rfc9774Segment(rfc9774SegSet, 2, 65002, 65003)...)
		body := makeUpdateBody(nil, rfc9774Attrs(setPath), prefix)

		peer.session.writeMu.Lock()
		_, err := peer.session.writeUpdateBodyAllowASSet(body, false, true)
		if err == nil {
			err = peer.session.flushWrites()
		}
		peer.session.writeMu.Unlock()
		require.NoError(t, err)

		bodies := rfc9774SentBodies(t, conn.written())
		require.Len(t, bodies, 1, "bridge-originated AS_SET UPDATE must reach the wire")
		sections, parseErr := wire.ParseUpdateSections(bodies[0])
		require.NoError(t, parseErr)
		assert.Equal(t, prefix, sections.NLRI(bodies[0]))
		assert.True(t, bytes.Contains(sections.Attrs(bodies[0]), setPath), "AS_SET segment must survive on wire")

		counter := registry.counters[bridgeASSetWithdrawnMetric]
		require.NotNil(t, counter)
		assert.Equal(t, float64(0), counter.Value(), "exempted bridge route must not increment withdrawn counter")
	})

	t.Run("AnnounceNLRIBatch with AllowASSet preserves multi-segment AS_SET on wire", func(t *testing.T) {
		cases := []struct {
			name     string
			prefix   string
			asPath   *attribute.ASPath
			wantSegs []attribute.ASPathSegment
		}{
			{
				name:   "sequence followed by set",
				prefix: "10.97.74.0/24",
				asPath: &attribute.ASPath{Segments: []attribute.ASPathSegment{
					{Type: attribute.ASSequence, ASNs: []uint32{65000}},
					{Type: attribute.ASSet, ASNs: []uint32{65002, 65003}},
				}},
				wantSegs: []attribute.ASPathSegment{
					{Type: attribute.ASSequence, ASNs: []uint32{65000}},
					{Type: attribute.ASSet, ASNs: []uint32{65002, 65003}},
				},
			},
			{
				name:   "set alone gets local AS sequence prepended on eBGP",
				prefix: "10.97.75.0/24",
				asPath: &attribute.ASPath{Segments: []attribute.ASPathSegment{
					{Type: attribute.ASSet, ASNs: []uint32{3, 4}},
				}},
				wantSegs: []attribute.ASPathSegment{
					{Type: attribute.ASSequence, ASNs: []uint32{65000}},
					{Type: attribute.ASSet, ASNs: []uint32{3, 4}},
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				peer, conn := newGroupUpdatesPeer(t, bridgeASSetPeerAddr, "absent")
				adapter := groupUpdatesReactor([]*Peer{peer}, false)

				builder := attribute.NewBuilder().SetOrigin(uint8(attribute.OriginIGP)).SetASPathAttr(tc.asPath)
				batch := bgptypes.NLRIBatch{
					Family:     family.IPv4Unicast,
					NLRIs:      []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(tc.prefix), 0, false)},
					NextHop:    bgptypes.NewNextHopExplicit(netip.MustParseAddr(bridgeASSetNextHop)),
					Wire:       attribute.NewAttributesWire(builder.Build(), bgpctx.APIContextID),
					AllowASSet: true,
				}

				require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))

				bodies := rfc9774SentBodies(t, conn.written())
				require.Len(t, bodies, 1, "bridge-granted batch must emit one UPDATE")
				sections, parseErr := wire.ParseUpdateSections(bodies[0])
				require.NoError(t, parseErr)
				require.NotEmpty(t, sections.NLRI(bodies[0]))

				_, _, rawASPath, found := attribute.AttrFind(sections.Attrs(bodies[0]), attribute.AttrASPath)
				require.True(t, found)
				decoded, decErr := attribute.ParseASPath(rawASPath, peer.asn4())
				require.NoError(t, decErr)
				assert.Equal(t, tc.wantSegs, decoded.Segments)
			})
		}
	})
}

// TestWriteUpdateBodyWithdrawsOtherSet proves that every non-raw UPDATE without
// an originated bridge AS_SET grant stays withdrawn under RFC 9774 Section 3.
//
// RFC requirement: RFC9774-3-1 positive -- writeUpdateBody with allowASSet false,
// a non-originated forwarded fwdItem carrying allowASSet true, and AnnounceNLRIBatch
// with AllowASSet false all withdraw an AS_SET UPDATE instead of advertising it.
// RFC requirement: RFC9774-3-1 negative -- the clean twin batch (AS_SEQUENCE only)
// sent through AnnounceNLRIBatch with AllowASSet false is advertised.
//
// VALIDATES: only originated bridge routes with AllowASSet=true bypass the
// RFC 9774 Section 3 send guard; default writeUpdateBody, relayed routes, and
// non-bridge batches with AllowASSet=false stay withdrawn and counted.
// PREVENTS: widening the ExaBGP bridge AS_SET exemption to relayed routes,
// static config, or non-bridge API/plugin senders.
func TestWriteUpdateBodyWithdrawsOtherSet(t *testing.T) {
	prefix := []byte{24, 10, 97, 74}
	cleanPath := rfc9774Segment(rfc9774SegSequence, 2, 65000, 65001)
	setPath := append(rfc9774Segment(rfc9774SegSequence, 2, 65000), rfc9774Segment(rfc9774SegSet, 2, 65002, 65003)...)

	t.Run("default writeUpdateBody withdraws AS_SET", func(t *testing.T) {
		peer, conn := newAnnouncePeer(t, bridgeASSetPeerAddr)
		registry := newSpyRegistry()
		peer.session.prefixMetrics = initReactorMetrics(registry, "test", bridgeASSetPeerAddr, "65001")

		require.NoError(t, peer.session.sendRawUpdateBody(makeUpdateBody(nil, rfc9774Attrs(cleanPath), prefix)))
		peer.session.writeMu.Lock()
		_, err := peer.session.writeUpdateBody(makeUpdateBody(nil, rfc9774Attrs(setPath), prefix), false)
		if err == nil {
			err = peer.session.flushWrites()
		}
		peer.session.writeMu.Unlock()
		require.NoError(t, err)

		bodies := rfc9774SentBodies(t, conn.written())
		require.Len(t, bodies, 2)
		assert.Equal(t, makeUpdateBody(prefix, nil, nil), bodies[1], "unexempted AS_SET must leave as a withdrawal")
		assert.Equal(t, float64(1), registry.counters[bridgeASSetWithdrawnMetric].Value())
	})

	t.Run("relayed non-originated fwdItem cannot use allowASSet exemption", func(t *testing.T) {
		peer, conn := newAnnouncePeer(t, bridgeASSetPeerAddr)
		sourcePeer, _ := newAnnouncePeer(t, "198.51.100.1")
		registry := newSpyRegistry()
		peer.session.prefixMetrics = initReactorMetrics(registry, "test", bridgeASSetPeerAddr, "65001")

		peer.session.writeMu.Lock()
		peer.session.sentForward = &fwdItem{
			peer:          peer,
			session:       peer.session,
			originated:    false,
			allowASSet:    true,
			authority:     adjOutForwarded,
			replayRestore: true,
			receivedPeer:  sourcePeer,
		}
		_, err := peer.session.writeUpdateBody(makeUpdateBody(nil, rfc9774Attrs(setPath), prefix), false)
		peer.session.sentForward = nil
		if err == nil {
			err = peer.session.flushWrites()
		}
		peer.session.writeMu.Unlock()
		require.NoError(t, err)

		for _, body := range rfc9774SentBodies(t, conn.written()) {
			sections, parseErr := wire.ParseUpdateSections(body)
			require.NoError(t, parseErr)
			assert.Empty(t, sections.NLRI(body), "relayed route must never advertise an AS_SET")
		}
		assert.Equal(t, float64(1), registry.counters[bridgeASSetWithdrawnMetric].Value())
	})

	t.Run("AnnounceNLRIBatch with AllowASSet false withdraws set and sends clean twin", func(t *testing.T) {
		peer, conn := newGroupUpdatesPeer(t, bridgeASSetPeerAddr, "absent")
		registry := newSpyRegistry()
		peer.session.prefixMetrics = initReactorMetrics(registry, "test", bridgeASSetPeerAddr, "65001")
		adapter := groupUpdatesReactor([]*Peer{peer}, false)

		setASPath := &attribute.ASPath{Segments: []attribute.ASPathSegment{
			{Type: attribute.ASSequence, ASNs: []uint32{65000}},
			{Type: attribute.ASSet, ASNs: []uint32{65002, 65003}},
		}}
		setBuilder := attribute.NewBuilder().SetOrigin(uint8(attribute.OriginIGP)).SetASPathAttr(setASPath)
		setBatch := bgptypes.NLRIBatch{
			Family:     family.IPv4Unicast,
			NLRIs:      []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("10.97.74.0/24"), 0, false)},
			NextHop:    bgptypes.NewNextHopExplicit(netip.MustParseAddr(bridgeASSetNextHop)),
			Wire:       attribute.NewAttributesWire(setBuilder.Build(), bgpctx.APIContextID),
			AllowASSet: false,
		}
		require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), setBatch, plugin.OperatorSender()))

		cleanBuilder := attribute.NewBuilder().SetOrigin(uint8(attribute.OriginIGP)).SetASPath([]uint32{65000, 65001})
		cleanBatch := bgptypes.NLRIBatch{
			Family:     family.IPv4Unicast,
			NLRIs:      []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("10.97.75.0/24"), 0, false)},
			NextHop:    bgptypes.NewNextHopExplicit(netip.MustParseAddr(bridgeASSetNextHop)),
			Wire:       attribute.NewAttributesWire(cleanBuilder.Build(), bgpctx.APIContextID),
			AllowASSet: false,
		}
		require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), cleanBatch, plugin.OperatorSender()))

		bodies := rfc9774SentBodies(t, conn.written())
		var advertised [][]byte
		for _, body := range bodies {
			sections, parseErr := wire.ParseUpdateSections(body)
			require.NoError(t, parseErr)
			if nlriBytes := sections.NLRI(body); len(nlriBytes) > 0 {
				advertised = append(advertised, nlriBytes)
			}
		}
		require.Len(t, advertised, 1, "only the clean twin batch may be advertised")
		assert.Equal(t, []byte{24, 10, 97, 75}, advertised[0])
		assert.Equal(t, float64(1), registry.counters[bridgeASSetWithdrawnMetric].Value())
	})
}
