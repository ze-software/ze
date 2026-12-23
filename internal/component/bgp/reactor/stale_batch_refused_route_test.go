// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn
// Related: stale_refused_withdrawn_test.go -- one refused route at each place that can find it out
// Related: stale_export_change_test.go -- newStaleChangeFixture

package reactor

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// staleBatchRoutes are the NLRIs of a three-route stale batch.
var staleBatchRoutes = [][]byte{{24, 10, 60, 1}, {24, 10, 60, 2}, {24, 10, 60, 3}}

// newStaleBatchFixture returns a peer that takes one route per UPDATE and holds
// the three routes of f.batch under the batch's own receipt.
func newStaleBatchFixture(t *testing.T) *staleChangeFixture {
	t.Helper()
	f := newStaleChangeFixture(t, true, "med")
	f.peer.settings.GroupUpdates = false
	staleBatchThreeRoutes(t, f)
	f.batch.SentOwnerMessage = f.seedOwner(t)
	require.Equal(t, 3, f.heldRoutes(), "setup: the peer holds the three routes")
	return f
}

func staleBatchThreeRoutes(t *testing.T, f *staleChangeFixture) {
	t.Helper()
	f.batch.NLRIs = nil
	for _, raw := range staleBatchRoutes {
		route, err := nlri.NewWireNLRI(family.IPv4Unicast, bytes.Clone(raw), false)
		require.NoError(t, err)
		f.batch.NLRIs = append(f.batch.NLRIs, route)
	}
}

// refuse makes the filter's edit of the route named by raw unbuildable, and
// leaves the edit of every other route buildable. also, when set, runs on each
// question first.
func (f *staleChangeFixture) refuse(raw []byte, also func(rpc.FilterUpdateInput)) {
	code := uint8(attribute.AttrMED)
	handler := f.a.r.attrModHandlers[code]
	f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
		if also != nil {
			also(in)
		}
		if bytes.HasSuffix(in.Raw, raw) {
			delete(f.a.r.attrModHandlers, code)
		} else {
			f.a.r.attrModHandlers[code] = handler
		}
		return answerSet("med", "200"), true
	}
}

func (f *staleChangeFixture) readvertise(t *testing.T) (int, error) {
	t.Helper()
	return f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
		&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
}

func staleBatchPrefix(raw []byte) netip.Prefix {
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{raw[1], raw[2], raw[3], 0}), int(raw[0]))
}

// TestStaleBatchContinuesPastRefusedRoute re-advertises three stale routes, one
// per UPDATE, and refuses one of them.
//
// VALIDATES: the refused route is withdrawn, the routes on both sides of it are
// re-advertised, and the caller still gets the refusal.
// PREVENTS: the routes behind a refused one staying with the peer as fresh.
func TestStaleBatchContinuesPastRefusedRoute(t *testing.T) {
	for position, name := range []string{"first", "middle", "last"} {
		t.Run(name, func(t *testing.T) {
			f := newStaleBatchFixture(t)
			f.refuse(staleBatchRoutes[position], nil)

			before := len(f.conn.written())
			sent, err := f.readvertise(t)
			require.ErrorIs(t, err, errStaleReadvertiseBuildFailed)
			require.Equal(t, 2, sent, "the two other routes are sent")

			bodies := updateBodies(t, f.conn.written()[before:])
			require.Len(t, bodies, 3, "one message per route")
			for i, body := range bodies {
				want := []netip.Prefix{staleBatchPrefix(staleBatchRoutes[i])}
				if i == position {
					assert.Equal(t, want, updatePrefixes(t, body, true), "the refused route is withdrawn")
					assert.False(t, bodyIsReachable(body), "and not announced")
					continue
				}
				assert.Equal(t, want, updatePrefixes(t, body, false), "route %d is re-advertised", i)
				med, present := decodeMEDValue(body)
				assert.True(t, present)
				assert.Equal(t, uint32(200), med, "with the filter's answer")
			}
			assert.Equal(t, 2, f.heldRoutes(), "only the refused route leaves the Adj-RIB-Out")
		})
	}
}

// TestStaleBatchWithoutFilterContinuesPastRefusedRoute refuses every route of a
// received batch on the rail that runs no readvertise filter.
//
// VALIDATES: each of the three routes is judged, and withdrawn.
// PREVENTS: that rail stopping at the first refused route.
func TestStaleBatchWithoutFilterContinuesPastRefusedRoute(t *testing.T) {
	f := newStaleChangeFixture(t, true, "med")
	f.peer.settings.GroupUpdates = false
	staleBatchThreeRoutes(t, f)
	target := staleRefusedReceived(t, f)
	require.Equal(t, 3, f.heldRoutes(), "setup: the peer holds the three routes")

	before := len(f.conn.written())
	sent, err := f.a.sendStaleForwardWithoutOptedRail(t.Context(), target, &f.batch,
		netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
	require.ErrorIs(t, err, errReplayInputBlock)
	require.Zero(t, sent)

	bodies := updateBodies(t, f.conn.written()[before:])
	require.Len(t, bodies, 3, "one withdrawal per route")
	for i, body := range bodies {
		assert.Equal(t, []netip.Prefix{staleBatchPrefix(staleBatchRoutes[i])}, updatePrefixes(t, body, true))
	}
	assert.Zero(t, f.heldRoutes())
}

// TestStaleBatchStopsOnSharedFailure refuses the first route, then meets a
// failure on the second that the third would meet too.
//
// VALIDATES: the batch stops there, the caller gets both errors, and the routes
// not reached stay with the peer.
// PREVENTS: a dead session, or a policy still changing, being asked once per
// route that is left.
func TestStaleBatchStopsOnSharedFailure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fail  func(*staleChangeFixture)
		want  error
		calls int
	}{
		{name: "session", want: ErrNotConnected, calls: 2, fail: func(f *staleChangeFixture) {
			s := f.peer.session
			s.writeMu.Lock()
			defer s.writeMu.Unlock()
			s.mu.Lock()
			defer s.mu.Unlock()
			s.conn = nil
		}},
		{name: "export policy generation", want: errStaleReadvertiseRetryExhausted, calls: 1 + staleExportRetryMax,
			fail: func(f *staleChangeFixture) {
				f.peer.mu.Lock()
				defer f.peer.mu.Unlock()
				f.peer.noteExportPolicyChangeLocked()
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStaleBatchFixture(t)
			f.refuse(staleBatchRoutes[0], func(in rpc.FilterUpdateInput) {
				if bytes.HasSuffix(in.Raw, staleBatchRoutes[1]) {
					tc.fail(f)
				}
			})

			before := len(f.conn.written())
			sent, err := f.readvertise(t)
			require.ErrorIs(t, err, tc.want)
			require.ErrorIs(t, err, errStaleReadvertiseBuildFailed, "the earlier refusal is not lost")
			require.Zero(t, sent)

			f.callMu.Lock()
			calls := len(f.calls)
			f.callMu.Unlock()
			assert.Equal(t, tc.calls, calls, "the third route is never judged")
			bodies := updateBodies(t, f.conn.written()[before:])
			require.Len(t, bodies, 1, "only the first route's withdrawal")
			assert.Equal(t, []netip.Prefix{staleBatchPrefix(staleBatchRoutes[0])}, updatePrefixes(t, bodies[0], true))
			assert.Equal(t, 2, f.heldRoutes())
		})
	}
}
