// Design: docs/architecture/plugin/rib-storage-design.md -- a withdrawal beside a refresh that cannot finish.
// Related: rib_selected_refresh_worker_test.go -- the receipts one refresh waits for.
package rib

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestWithdrawalLeavesBesideFailingRefresh keeps one step of a refresh failing,
// then removes one of the two routes the neighbor holds.
//
// VALIDATES: the withdrawal leaves as an ordinary UPDATE while the refresh still
// fails (RFC 7313 Section 4 lets a changed route entry leave at any time), the
// refresh then finishes, and it does not announce the withdrawn route again.
// PREVENTS: a neighbor that keeps a purged route for as long as an export filter
// does not answer, or as long as the engine refuses the end of the refresh.
// MUTATION: run does not call withdrawBesideRefresh; no withdrawal arrives.
func TestWithdrawalLeavesBesideFailingRefresh(t *testing.T) {
	for _, failing := range []string{"begin", "configured", "end"} {
		t.Run(failing, func(t *testing.T) {
			family.RegisterTestFamilies()
			ctx := selectedDispatchContext(t)
			peer := netip.MustParseAddr("192.0.2.206")
			held := errors.New("the refresh step is refused")
			var refuse atomic.Bool
			failed := make(chan struct{}, 1)
			step := func(name string) error {
				if name != failing || !refuse.Load() {
					return nil
				}
				select {
				case failed <- struct{}{}:
				default:
				}
				return held
			}
			writes := make(chan rpc.SelectRoutesInput, 64)
			d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				writes <- input
				return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
			}, nil, nil)
			require.NoError(t, err)
			require.NoError(t, d.setRefreshWriters(func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
				name := "begin"
				if input.Action == rpc.SelectedRefreshEnd {
					name = "end"
				}
				if err := step(name); err != nil {
					return nil, err
				}
				return selectedRefreshReceipt(input), nil
			}, func(context.Context, rpc.SelectRefreshInput, *selectedConfiguredRefresh) error {
				return step("configured")
			}))
			t.Cleanup(func() { require.NoError(t, d.stop(context.WithoutCancel(ctx))) })

			gone, kept := selectedDispatchRoute(106, 0x1060), selectedDispatchRoute(107, 0x1070)
			require.NoError(t, d.publish(&gone))
			require.NoError(t, d.publish(&kept))
			require.NoError(t, d.destinationUp(peer, 206))
			require.NoError(t, d.barrier(ctx, peer))
			refuse.Store(true)
			require.NoError(t, d.requestRefresh(peer, 206, 206, gone.key.family))
			selectedDispatchAwait(t, ctx, failed)

			require.NoError(t, d.remove(gone.key))
			withdrawn := false
			for !withdrawn {
				batch := selectedDispatchAwait(t, ctx, writes)
				for i := range batch.Routes {
					if batch.Routes[i].Kind != rpc.SelectedRouteAbsent {
						continue
					}
					require.Equal(t, gone.keyNLRI, batch.Routes[i].KeyNLRI)
					require.False(t, batch.Refresh, "the withdrawal is an ordinary UPDATE, not part of the replay")
					withdrawn = true
				}
			}
			for {
				d.mu.Lock()
				destination := d.destinations[selectedDestinationID{peer: peer, session: 206}]
				_, owed := destination.acknowledged[gone.key]
				refreshing, failure, changed := destination.refreshActive != nil, destination.failure, d.changed
				d.mu.Unlock()
				if owed {
					selectedDispatchAwait(t, ctx, changed)
					continue
				}
				require.True(t, refreshing, "control: the refresh has not finished")
				require.ErrorIs(t, failure, held, "the withdrawal hid why the refresh waits")
				break
			}

			refuse.Store(false)
			d.mu.Lock()
			d.signalLocked()
			d.mu.Unlock()
			require.NoError(t, d.barrier(ctx, peer))
			for len(writes) != 0 {
				batch := <-writes
				for i := range batch.Routes {
					require.False(t, bytes.Equal(gone.keyNLRI, batch.Routes[i].KeyNLRI), "the refresh sent the withdrawn route again")
				}
			}
		})
	}
}
