// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn
// Related: forward_refused_paths_test.go -- the same refusal with no split buffer held

package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestForwardRefusalKeepsHeldSplitBuffer refuses a section whose bytes live in
// the pooled buffer of the split that made it. The source UPDATE carries AIGP,
// so the policy output, which holds an IPv4 and an IPv6 field, is judged field
// by field. The edit of the IPv6 field drops it, so one field is left and its
// section aliases the edited buffer instead of a copy. The source receipt is
// gone, so the rebuilt section is refused after its own rebuild. Every buffer that
// is free is overwritten while the withdrawal waits for its worker.
//
// VALIDATES: RFC 4271 Section 9.1.3: the withdrawal is read from the held
// buffer and names the route the peer holds, and every pooled buffer goes back.
// PREVENTS: the buffer going back before the conversion has read it, or never.
func TestForwardRefusalKeepsHeldSplitBuffer(t *testing.T) {
	fam := family.IPv4Unicast
	gate := ownershipRailNewGate()
	f := ownershipRailNew(t, gate)
	ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{fam: true})
	ctxID, err := bgpctx.Registry.Register(ctx)
	require.NoError(t, err)
	f.destination.negotiated.Load().families[family.IPv6Unicast] = true
	refusedUpdateNegotiate(f.destination, ctx, ctxID, fam, false)
	key := fwdKey{peerAddr: f.destination.Settings().PeerKey()}
	f.r.fwdPool.registerOutgoingPool(key, message.MaxMsgLen)
	accepting := f.destination.settings.ExportPolicy

	raw := ownershipRailNative(fam, 7, 1, false, 0)
	f.send(t, "cached", f.source, ctxID, ownershipRailBody(fam, false, raw, 1))
	f.await(t, 1, raw[4:])

	second := ownershipRailBody(fam, false, raw, 2)
	// A Link-Local address off the peer's link is trimmed from the pair, which
	// records the edit of MP_REACH_NLRI the handler below answers.
	pair := append(netip.MustParseAddr("2001:db8::1").AsSlice(), netip.MustParseAddr("fe80::1").AsSlice()...)
	mixed := refusedPathAddAttr(t, second, mixedReach(1, pair, mixedV6Prefix))
	exportLibraryAnswer(t, f.r, func(string) rpc.FilterUpdateOutput {
		return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: mixed}
	}, f.destination)
	dropped := 0
	f.r.attrModHandlers[uint8(attribute.AttrMPReachNLRI)] = func(p *filterapi.AttrPlan) {
		dropped++
		p.Drop()
	}

	aigp := mixedAttr(byte(attribute.AttrAIGP), []byte{1, 0, 11, 0, 0, 0, 0, 0, 0, 0, 5})
	update := f.publish(t, f.source, ctxID, refusedPathAddAttr(t, second, aigp))
	info, err := originalCachedSource(update)
	require.NoError(t, err)
	update.SourceReceipt = 0
	gate.armed.Store(true)
	got := (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, f.id, []*Peer{f.destination}, info)
	require.NotZero(t, dropped, "setup: the edit left one field, so the section aliases the edited buffer")
	require.ErrorIs(t, got, errForwardWithdrawn)
	assert.Equal(t, uint64(1), refusedPathCount(f.destination, forwardPathOriginMissing))
	assert.Zero(t, overwriteReturnedBuffers(t, gate, f.r.fwdPool.outgoingPool(key)), "the withdrawal borrows no edit buffer")
	gate.release()

	f.destination.settings.ExportPolicy = accepting
	f.destination.refreshForwardFacts()
	f.markerWithContext(t, "cached", ctxID, 90)

	events := refusedUpdateEvents(t, f.conn.written(), ctx, fam, message.MaxMsgLen)
	require.Len(t, events, 2, "the first version, then its withdrawal: %+v", events)
	assert.True(t, events[1].withdraw)
	assert.Equal(t, events[0].key, events[1].key)
	assert.Equal(t, events[0].path, events[1].path)

	pool := f.r.fwdPool.outgoingPool(key)
	require.Eventually(t, func() bool { return pool.available() == pool.size() },
		5*time.Second, 5*time.Millisecond, "every pooled buffer goes back")
}
