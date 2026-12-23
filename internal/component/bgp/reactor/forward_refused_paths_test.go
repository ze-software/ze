// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn
// Related: rfc8654_refused_update_withdrawn_test.go -- the same refusal for one family and one context
// Related: forward_withdrawal_ownership_test.go -- the two-rail fixture and its wire reader

package reactor

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refusedPathCount returns how many routes peer lost for reason.
func refusedPathCount(peer *Peer, reason refusalReason) uint64 {
	peer.refusals.mu.Lock()
	defer peer.refusals.mu.Unlock()
	if peer.refusals.data == nil {
		return 0
	}
	return peer.refusals.data.counts[reason]
}

// refusedPathAddAttr returns body, an UPDATE with an empty Withdrawn Routes
// field, with attr added at the end of its path attributes.
func refusedPathAddAttr(t *testing.T, body, attr []byte) []byte {
	t.Helper()
	require.Zero(t, binary.BigEndian.Uint16(body), "setup: the body has no Withdrawn Routes")
	attrEnd := 4 + int(binary.BigEndian.Uint16(body[2:]))
	out := make([]byte, 0, len(body)+len(attr))
	out = append(out, body[:attrEnd]...)
	out = append(out, attr...)
	out = append(out, body[attrEnd:]...)
	binary.BigEndian.PutUint16(out[2:], uint16(attrEnd-4+len(attr))) //nolint:gosec // every fixture body is under 65,516 octets
	return out
}

// TestForwardMissingPathOriginWithdraws relays a route, then a second version of
// it whose original source receipt is gone, to a peer that frames IPv6 with Path
// Identifiers.
//
// VALIDATES: RFC 4271 Section 9.1.3: the IPv6 version the peer holds is
// withdrawn under the Path Identifier it was announced with, on both rails, and
// counted once. An IPv4 route, whose family carries no identifier on that
// session, is announced as usual and counts nothing.
// PREVENTS: a missing origin leaving the peer on the old route, and a session
// with ADD-PATH for one family refusing the routes of another.
func TestForwardMissingPathOriginWithdraws(t *testing.T) {
	for _, rail := range refusedUpdateRails {
		for _, fam := range []family.Family{family.IPv6Unicast, family.IPv4Unicast} {
			t.Run(rail+"/"+fam.String(), func(t *testing.T) {
				f := ownershipRailNew(t, nil)
				ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv6Unicast: true})
				ctxID, err := bgpctx.Registry.Register(ctx)
				require.NoError(t, err)
				refusedUpdateNegotiate(f.destination, ctx, ctxID, fam, false)
				raw := ownershipRailNative(fam, 7, 1, false, 0)
				framed := fam == family.IPv6Unicast
				if !framed {
					raw = raw[4:]
				}

				f.send(t, rail, f.source, ctxID, ownershipRailBody(fam, false, raw, 1))

				update := f.publish(t, f.source, ctxID, ownershipRailBody(fam, false, raw, 2))
				info, err := originalCachedSource(update)
				require.NoError(t, err)
				update.SourceReceipt = 0
				if rail == "cached" {
					got := (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, f.id, []*Peer{f.destination}, info)
					if framed {
						require.ErrorIs(t, got, errForwardWithdrawn, "the caller learns that the route was not announced")
					} else {
						require.NoError(t, got)
					}
				} else {
					skipped, _ := reactorForwardRS(f.r, update, f.id, f.source.Settings().Address, f.source)
					require.Empty(t, skipped, "setup: the fast rail judges the UPDATE itself")
					f.flush(t)
				}
				f.markerWithContext(t, rail, ctxID, 90)

				got := refusedUpdateEvents(t, f.conn.written(), ctx, fam, message.MaxMsgLen)
				require.Len(t, got, 2, "the first version, then what replaces it: %+v", got)
				assert.Equal(t, byte(1), got[0].origin)
				assert.Equal(t, got[0].key, got[1].key)
				if framed {
					assert.True(t, got[1].withdraw, "the version the peer holds is withdrawn")
					assert.Equal(t, got[0].path, got[1].path, "under the identifier it was announced with")
					assert.Equal(t, uint64(1), refusedPathCount(f.destination, forwardPathOriginMissing))
					return
				}
				assert.False(t, got[1].withdraw, "a family without identifiers needs no origin")
				assert.Equal(t, byte(2), got[1].origin)
				assert.Zero(t, refusedPathCount(f.destination, forwardPathOriginMissing))
			})
		}
	}
}

// TestForwardRefusedAcrossContexts relays a route, then a version of it too
// large for the peer, from a source without ADD-PATH to a peer with it.
//
// VALIDATES: RFC 8654 Section 4 when the body is re-encoded for the peer's own
// context: the held route is withdrawn under the identifier Ze generated for it,
// on both rails, and the size refusal counts one route.
// PREVENTS: the re-encoding branch refusing the UPDATE without withdrawing, and
// a refusal retried as a withdrawal counting the route twice.
func TestForwardRefusedAcrossContexts(t *testing.T) {
	for _, rail := range refusedUpdateRails {
		t.Run(rail, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			fam := family.IPv6Unicast
			ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{fam: true})
			ctxID, err := bgpctx.Registry.Register(ctx)
			require.NoError(t, err)
			require.NotEqual(t, f.ctxID, ctxID, "setup: the peer encodes differently from the source")
			refusedUpdateNegotiate(f.destination, ctx, ctxID, fam, false)
			raw := ownershipRailNative(fam, 0, 1, false, 0)[4:]

			f.send(t, rail, f.source, f.ctxID, ownershipRailBody(fam, false, raw, 1))
			f.send(t, rail, f.source, f.ctxID, refusedUpdatePad(t, ownershipRailBody(fam, false, raw, 2), 1100))
			f.markerWithContext(t, rail, f.ctxID, 90)

			got := refusedUpdateEvents(t, f.conn.written(), ctx, fam, message.MaxMsgLen)
			require.Len(t, got, 2, "the announcement that fits, then its withdrawal: %+v", got)
			assert.Equal(t, byte(1), got[0].origin)
			assert.True(t, got[1].withdraw)
			assert.Equal(t, got[0].key, got[1].key)
			assert.Equal(t, got[0].path, got[1].path)
			assert.Equal(t, uint64(1), refusedPathCount(f.destination, forwardSizeExceeded))
		})
	}
}

// TestForwardRefusedTwoFamiliesWithdrawsBoth relays an IPv6 and an IPv4 route,
// then one UPDATE too large for the peer that announces the first in
// MP_REACH_NLRI and withdraws the second in MP_UNREACH_NLRI. No single
// withdrawal can carry the two families, so each is sent in its own message. The
// "handed-back" case has an export chain on the peer, so the route-server rail
// hands the UPDATE back and the general rail sends it.
//
// VALIDATES: RFC 4271 Section 9.1.3: the peer ends up without either route, each
// withdrawn exactly once, on each path.
// PREVENTS: the restart by section, or the hand-back, losing the withdrawal the
// UPDATE carried or the one that replaces its announcement.
func TestForwardRefusedTwoFamiliesWithdrawsBoth(t *testing.T) {
	for _, path := range []string{"cached", "direct", "handed-back"} {
		t.Run(path, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			ctx := f.destination.sendCtx.Load()
			refusedUpdateNegotiate(f.destination, ctx, f.ctxID, family.IPv6Unicast, false)
			raw6 := ownershipRailNative(family.IPv6Unicast, 0, 1, false, 0)[4:]
			raw4 := syncOrderPrefixWire
			rail := path
			if path == "handed-back" {
				rail = "cached"
			}
			f.send(t, rail, f.source, f.ctxID, ownershipRailBody(family.IPv6Unicast, false, raw6, 1))
			f.send(t, rail, f.source, f.ctxID, ownershipRailBody(family.IPv4Unicast, false, raw4, 1))

			body := refusedPathAddAttr(t, ownershipRailBody(family.IPv6Unicast, false, raw6, 2),
				mixedAttr(byte(attribute.AttrMPUnreachNLRI), mixedUnreachValue(1, 1, raw4)))
			body = refusedUpdatePad(t, body, 1100)
			if path == "handed-back" {
				f.r.filterTransportSeam = &answerTransport{reads: []string{"prefix"}, answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
					return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
				}}
				f.destination.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, "refused-paths")
				f.destination.refreshForwardFacts()
				update := f.publish(t, f.source, f.ctxID, body)
				skipped, _ := reactorForwardRS(f.r, update, f.id, f.source.Settings().Address, f.source)
				require.Len(t, skipped, 1, "the fast rail hands the destination back")
				require.NoError(t, (&reactorAPIAdapter{r: f.r}).ForwardUpdatesDirect([]uint64{f.id},
					[]netip.AddrPort{f.destination.Settings().PeerKey()}, "route-server", plugin.OperatorSender()))
			} else {
				f.send(t, rail, f.source, f.ctxID, body)
			}
			f.markerWithContext(t, rail, f.ctxID, 90)

			for _, fam := range []family.Family{family.IPv6Unicast, family.IPv4Unicast} {
				got := refusedUpdateEvents(t, f.conn.written(), ctx, fam, message.MaxMsgLen)
				require.Len(t, got, 2, "%s: the announcement, then its withdrawal: %+v", fam, got)
				assert.False(t, got[0].withdraw, "%s", fam)
				assert.True(t, got[1].withdraw, "%s", fam)
				assert.Equal(t, got[0].key, got[1].key, "%s", fam)
			}
			assert.NotZero(t, refusedPathCount(f.destination, forwardSizeExceeded))
		})
	}
}

// TestForwardSplitRefusalNamesItsCause refuses one UPDATE for a division that
// failed on size and one for a division that failed on something else.
//
// VALIDATES: only a size error counts as a size refusal, both are withdrawn, and
// the operator is told to change the maximum message size only where the peer's
// maximum can still grow.
// PREVENTS: a malformed attribute reported as an UPDATE that does not fit.
func TestForwardSplitRefusalNamesItsCause(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		count refusalReason
		other refusalReason
	}{
		{"size", message.ErrAttributesTooLarge, forwardSizeExceeded, forwardBadAttributes},
		{"not size", errors.New("malformed attribute"), forwardBadAttributes, forwardSizeExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			wire := wireu.NewWireUpdate(ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 1), f.ctxID)
			var result fwdBodyResult
			result.refuseSplit(wire, message.MaxMsgLen, f.destination, f.destination.Settings().Address, tc.err)
			assert.True(t, result.withdraw, "the earlier version is withdrawn")
			assert.Equal(t, uint64(1), refusedPathCount(f.destination, tc.count))
			assert.Zero(t, refusedPathCount(f.destination, tc.other))
		})
	}
	assert.NotEqual(t, fixForwardAttributes, fixForwardSize(message.MaxMsgLen))
	assert.Equal(t, fixForwardAttributes, fixForwardSize(message.ExtMsgLen), "65,535 octets is already the largest maximum")
}
