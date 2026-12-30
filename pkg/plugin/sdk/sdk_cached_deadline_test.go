// Design: docs/architecture/api/process-protocol.md -- cached-write errors and joined output.
// Related: sdk_cached_bound.go -- cachedWriteCall, under test
package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a plugin in another process whose context ends while the engine still writes
// gets the receipt that the writers ended, because the engine answers a request before it
// acknowledges the cancellation. A receipt of another request, and a refusal in place of
// a receipt, prove nothing, and the caller keeps its own cause.
// PREVENTS: one slow write that leaves its plugin with a write of unknown outcome, for
// which bgp-rr stops the relay of validation changes to every client.
// METHOD: cancel the call when the engine has the request, then answer the request and
// the cancellation in the order of the engine.
func TestCachedWriteReceiptOutlivesItsCaller(t *testing.T) {
	for _, method := range []string{rpc.MethodForwardCached, rpc.MethodRelayStoredRoute} {
		for _, test := range []struct {
			name    string
			receipt func(deadline int64) *rpc.CachedWriteOutput // nil when the engine refuses
			joined  bool
			written bool // the receipt names no failure, so nothing is owed
		}{
			{name: "the writers were canceled", joined: true, receipt: func(deadline int64) *rpc.CachedWriteOutput {
				return rpc.CompletedCachedWrite(deadline, context.Canceled)
			}},
			{name: "every client was written", written: true, receipt: func(deadline int64) *rpc.CachedWriteOutput {
				return rpc.CompletedCachedWrite(deadline, nil)
			}},
			{name: "the receipt of another request", receipt: func(deadline int64) *rpc.CachedWriteOutput {
				return rpc.CompletedCachedWrite(deadline+1, context.Canceled)
			}},
			{name: "a refusal"},
		} {
			t.Run(method+"/"+test.name, func(t *testing.T) {
				p, engine := newTestPair(t)
				work, stop := context.WithTimeout(t.Context(), 5*time.Second)
				defer stop()
				ctx, cancel := context.WithCancel(work)
				defer cancel()
				result := make(chan error, 1)
				go func() {
					if method == rpc.MethodForwardCached {
						result <- p.ForwardCached(ctx, rpc.ForwardCachedInput{IDs: []uint64{17}, Targets: []rpc.ForwardTarget{{Destination: "192.0.2.7", DestinationOwner: 91, DestinationSession: 71}}})
						return
					}
					result <- p.RelayStoredRoute(ctx, rpc.RelayStoredRouteInput{Destination: "192.0.2.7", DestinationOwner: 91, DestinationSession: 71})
				}()
				original := readEngineRequest(t, work, engine.mux)
				require.Equal(t, method, original.Method)
				var input struct {
					DeadlineMS int64 `json:"deadline-ms"`
				}
				require.NoError(t, json.Unmarshal(original.Params, &input))
				cancel()
				cancellation := readEngineRequest(t, work, engine.mux)
				require.Equal(t, rpc.MethodCancelRequest, cancellation.Method)
				if test.receipt == nil {
					require.NoError(t, engine.mux.SendError(work, original.ID, "no writer receipt"))
				} else {
					require.NoError(t, engine.mux.SendResult(work, original.ID, test.receipt(input.DeadlineMS)))
				}
				select {
				case err := <-result:
					t.Fatalf("the call returned before the engine acknowledged its cancellation: %v", err)
				default:
				}
				require.NoError(t, engine.mux.SendResult(work, cancellation.ID, &rpc.CancelRequestOutput{RequestID: original.ID, Outcome: rpc.CancelRequestSettled}))

				err := <-result
				if test.written {
					require.NoError(t, err)
					return
				}
				_, joined := errors.AsType[*rpc.CachedWriteJoinedError](err)
				require.Equal(t, test.joined, joined, "%v", err)
				if test.joined {
					require.ErrorIs(t, err, context.Canceled)
				}
				if test.receipt == nil {
					require.ErrorIs(t, err, context.Canceled)
					require.ErrorContains(t, err, "no writer receipt")
				}
			})
		}
	}
}
