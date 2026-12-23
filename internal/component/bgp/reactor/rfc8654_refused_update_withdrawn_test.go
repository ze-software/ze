// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn
// RFC: standards/rfc/short/rfc8654.md -- Section 4, an UPDATE too big for the neighbor
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out
// RFC naming: untagged -- rfc8654.md has no requirement row for the Section 4 withdrawal
// Related: forward_withdrawal_ownership_test.go -- the two-rail fixture and its wire reader

package reactor

import (
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

// refusedUpdateRails names the two forward rails: "cached" is forwardUpdateCore
// and "direct" is reactorForwardRS (ownershipRailFixture.send).
var refusedUpdateRails = []string{"cached", "direct"}

// refusedUpdatePad returns body, an UPDATE that withdraws nothing in its
// Withdrawn Routes field, with a COMMUNITIES attribute of count communities
// added at the end of its path attributes.
func refusedUpdatePad(t *testing.T, body []byte, count int) []byte {
	t.Helper()
	require.Zero(t, binary.BigEndian.Uint16(body), "setup: the body has no Withdrawn Routes")
	attrEnd := 4 + int(binary.BigEndian.Uint16(body[2:]))
	extra := communitiesAttr(count)
	out := make([]byte, 0, len(body)+len(extra))
	out = append(out, body[:attrEnd]...)
	out = append(out, extra...)
	out = append(out, body[attrEnd:]...)
	binary.BigEndian.PutUint16(out[2:], uint16(attrEnd-4+len(extra))) //nolint:gosec // every fixture body is under 65,516 octets
	return out
}

// refusedUpdateNegotiate gives peer the send context ctx, the family fam and the
// Extended Message answer extended, on the peer and on its session alike. The
// session's write buffer takes the size that answer allows, as publishNegotiation
// sizes it. MUST NOT be called with the session's writeMu held.
func refusedUpdateNegotiate(peer *Peer, ctx *bgpctx.EncodingContext, ctxID bgpctx.ContextID, fam family.Family, extended bool) {
	peer.sendCtx.Store(ctx)
	peer.sendCtxID = ctxID
	peer.session.setSendCtxID(ctxID)
	peer.negotiated.Load().families[fam] = true
	peer.negotiated.Load().ExtendedMessage = extended
	negotiated := forwardFixtureNegotiation(peer)
	peer.session.writeMu.Lock()
	peer.session.negotiated = negotiated
	peer.session.writeBuf.Resize(negotiated.ExtendedMessageSend)
	peer.session.writeMu.Unlock()
	peer.refreshForwardFacts()
}

// refusedUpdateEvents returns what frames announced and withdrew for fam, in
// wire order, and fails when a frame is longer than limit.
func refusedUpdateEvents(t *testing.T, frames []byte, ctx *bgpctx.EncodingContext, fam family.Family, limit int) []ownershipRailEvent {
	t.Helper()
	for rest := frames; len(rest) >= message.HeaderLen; {
		n := int(binary.BigEndian.Uint16(rest[16:18]))
		require.GreaterOrEqual(t, n, message.HeaderLen, "a frame carries its header")
		require.LessOrEqual(t, n, limit, "no message is longer than the peer accepts")
		if n > len(rest) {
			break
		}
		rest = rest[n:]
	}
	var out []ownershipRailEvent
	for _, event := range ownershipRailRead(t, frames, ctx) {
		// The 90s are the fixture's fences (markerWithContext).
		if event.family == fam && event.origin < 90 {
			out = append(out, event)
		}
	}
	return out
}

// TestRFC8654RefusedUpdateWithdrawsTheRoute relays one prefix with attributes
// that fit, then again with attributes past 4,096 octets, to two peers: one
// without the Extended Message capability and one with it.
//
// VALIDATES: RFC 8654 Section 4: "if the NLRI was previously advertised to that
// peer, it must be withdrawn from service". On both rails, for a legacy NLRI and
// for MP_REACH_NLRI, with and without ADD-PATH, the peer limited to 4,096 octets
// receives the first announcement and then the withdrawal of it, under the Path
// Identifier it was announced with, while the other peer receives the new route
// and no withdrawal.
// PREVENTS: the refused UPDATE leaving the limited peer on the old route.
func TestRFC8654RefusedUpdateWithdrawsTheRoute(t *testing.T) {
	for _, rail := range refusedUpdateRails {
		for _, fam := range []family.Family{family.IPv4Unicast, family.IPv6Unicast} {
			for _, addPath := range []bool{false, true} {
				name := rail + "/" + fam.String()
				if addPath {
					name += "/add-path"
				}
				t.Run(name, func(t *testing.T) {
					f := ownershipRailNew(t, nil)
					ctx := bgpctx.EncodingContextForASN4(true)
					raw := ownershipRailNative(fam, 7, 1, false, 0)
					if addPath {
						ctx = bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{fam: true})
					} else {
						raw = raw[4:]
					}
					ctxID, err := bgpctx.Registry.Register(ctx)
					require.NoError(t, err)

					wide, wideConn := newSyncOrderDest(t, ctx, ctxID)
					wide.settings.Address = netip.MustParseAddr("10.0.0.9")
					wide.SetReactor(f.r)
					wide.testInitialSync().sendingInitialRoutes.Store(0)
					f.r.peers[wide.Settings().PeerKey()] = wide
					publishTestBusGraph(t, f.r)
					refusedUpdateNegotiate(f.destination, ctx, ctxID, fam, false)
					refusedUpdateNegotiate(wide, ctx, ctxID, fam, true)

					send := func(body []byte) {
						if rail != "cached" {
							f.send(t, rail, f.source, ctxID, body)
							wide.session.writeMu.Lock()
							defer wide.session.writeMu.Unlock()
							require.NoError(t, wide.session.flushWrites())
							return
						}
						f.publish(t, f.source, ctxID, body)
						api := &reactorAPIAdapter{r: f.r}
						require.NoError(t, api.ForwardUpdatesDirect([]uint64{f.id},
							[]netip.AddrPort{f.destination.Settings().PeerKey(), wide.Settings().PeerKey()},
							"route-server", plugin.OperatorSender()))
					}

					send(ownershipRailBody(fam, false, raw, 1))
					large := refusedUpdatePad(t, ownershipRailBody(fam, false, raw, 2), 1100)
					require.Greater(t, message.HeaderLen+len(large), message.MaxMsgLen, "setup: the second UPDATE does not fit")
					send(large)
					f.markerWithContext(t, rail, ctxID, 90)

					got := refusedUpdateEvents(t, f.conn.written(), ctx, fam, message.MaxMsgLen)
					require.Len(t, got, 2, "the announcement that fits, then its withdrawal: %+v", got)
					assert.False(t, got[0].withdraw)
					assert.Equal(t, byte(1), got[0].origin)
					assert.True(t, got[1].withdraw, "the refused route is withdrawn")
					assert.Equal(t, got[0].key, got[1].key, "the withdrawal names the announced prefix")
					assert.Equal(t, got[0].path, got[1].path, "the withdrawal names the announced Path Identifier")

					var wideGot []ownershipRailEvent
					require.Eventually(t, func() bool {
						wideGot = refusedUpdateEvents(t, wideConn.written(), ctx, fam, message.ExtMsgLen)
						return len(wideGot) >= 2
					}, 5*time.Second, 5*time.Millisecond, "the peer with Extended Message receives both announcements")
					require.Len(t, wideGot, 2)
					assert.False(t, wideGot[1].withdraw)
					assert.Equal(t, byte(2), wideGot[1].origin, "the peer with Extended Message holds the new route")
				})
			}
		}
	}
}

// TestRFC8654RefusedUpdateNeverSentStaysSilent relays only the UPDATE that does
// not fit.
//
// VALIDATES: a peer that was never advertised the prefix is sent neither the
// route nor a withdrawal of it, on both rails.
// PREVENTS: the conversion withdrawing a route the peer never received.
func TestRFC8654RefusedUpdateNeverSentStaysSilent(t *testing.T) {
	for _, rail := range refusedUpdateRails {
		t.Run(rail, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			body := refusedUpdatePad(t, ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 2), 1100)
			f.send(t, rail, f.source, f.ctxID, body)
			f.markerWithContext(t, rail, f.ctxID, 90)
			assert.Empty(t, refusedUpdateEvents(t, f.conn.written(), f.destination.sendCtx.Load(), family.IPv4Unicast, message.MaxMsgLen))
		})
	}
}

// TestRebuildOverflowWithdrawsTheRoute gives the destination an export next hop
// of self and relays, after a route that fits, an UPDATE three octets under the
// 65,535-octet message ceiling that carries no NEXT_HOP. Adding one passes the
// ceiling, so the rebuild fails.
//
// VALIDATES: RFC 4271 Section 9.1.3: "the previously advertised route in that
// Adj-RIB-Out MUST be withdrawn from service", when the destination's own policy
// makes the UPDATE too large to build, on both rails.
// PREVENTS: the rebuild failure leaving the destination on the old route.
func TestRebuildOverflowWithdrawsTheRoute(t *testing.T) {
	for _, rail := range refusedUpdateRails {
		t.Run(rail, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			f.destination.settings.LocalAddress = netip.MustParseAddr("10.0.0.254")
			f.destination.settings.ExportPolicy = setExportNextHopSelf(f.destination.settings.ExportPolicy)
			f.destination.negotiated.Load().ExtendedMessage = true
			f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
			f.destination.refreshForwardFacts()
			require.Equal(t, nhModeSelf4, f.destination.forwardFacts().nhMode, "setup: the destination rewrites the next hop")

			f.send(t, rail, f.source, f.ctxID, ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 1))
			f.await(t, 1, syncOrderPrefixWire)

			// ORIGIN and one AS_PATH segment (13 octets), the length fields (4), the
			// NLRI (4) and the COMMUNITIES header (4) leave 65,491 octets: 16,372
			// communities and 3 octets, under the 7 a NEXT_HOP takes.
			attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xE9}
			body := refusedUpdatePad(t, buildUpdatePayload(attrs, syncOrderPrefixWire), 16372)
			require.LessOrEqual(t, len(body), maxUpdateBody, "setup: the received UPDATE is legal")
			require.Greater(t, len(body)+7, maxUpdateBody, "setup: a NEXT_HOP does not fit beside it")
			f.send(t, rail, f.source, f.ctxID, body)
			f.markerWithContext(t, rail, f.ctxID, 90)

			got := refusedUpdateEvents(t, f.conn.written(), f.destination.sendCtx.Load(), family.IPv4Unicast, message.ExtMsgLen)
			require.Len(t, got, 2, "the announcement that fits, then its withdrawal: %+v", got)
			assert.Equal(t, byte(1), got[0].origin)
			assert.True(t, got[1].withdraw, "the route the policy could not be applied to is withdrawn")
			assert.Equal(t, got[0].key, got[1].key)
		})
	}
}
