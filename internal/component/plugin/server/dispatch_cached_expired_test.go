// Design: docs/architecture/api/process-protocol.md -- cached-write errors and joined output
// Related: dispatch_cached_bound.go -- refusedStoredRelay, cachedWriteScope, boundWriteReceipt
package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// expiredCachedReactor records the cached UPDATEs that were released.
type expiredCachedReactor struct {
	*instanceCachedReactor
	released []uint64
}

func (r *expiredCachedReactor) ReleaseUpdates(ids []uint64, _ string) error {
	r.released = append(r.released, ids...)
	return nil
}

// lateCachedReactor ends the context of a bound call before it answers with result.
type lateCachedReactor struct {
	*instanceCachedReactor
	end    context.CancelFunc
	result error
}

func (r *lateCachedReactor) late() error {
	r.end()
	return r.result
}

func (r *lateCachedReactor) ForwardUpdatesBound(context.Context, []uint64, []rpc.ForwardTarget, string, plugin.Sender, plugin.SelectedOwner) error {
	return r.late()
}

func (r *lateCachedReactor) ForwardUpdatesBoundInInstance(context.Context, string, []uint64, []rpc.ForwardTarget, string, plugin.Sender, plugin.SelectedOwner) error {
	return r.late()
}

func (r *lateCachedReactor) RelayStoredRouteBound(context.Context, netip.Addr, []rpc.StoredRoute, plugin.Sender, plugin.SelectedOwner) error {
	return r.late()
}

func (r *lateCachedReactor) RelayStoredRouteBoundInInstance(context.Context, string, netip.Addr, []rpc.StoredRoute, plugin.Sender, plugin.SelectedOwner) error {
	return r.late()
}

// TestLateCachedWriteKeepsItsOutcome ends the time of a bound forward and a bound relay
// while the reactor works, in the default network instance and in a named one.
//
// VALIDATES: a write that the reactor ended without an error has a receipt without a
// failure, because each change was written or waits in the queue of its client. A write
// that failed has a receipt with the failure and with the end of its time as the cause.
// PREVENTS: a refusal reported for a change that the client gets a moment later.
func TestLateCachedWriteKeepsItsOutcome(t *testing.T) {
	refused := errors.New("the client did not take the write")
	for _, method := range []string{rpc.MethodForwardCached, rpc.MethodRelayStoredRoute} {
		for _, instance := range []string{"", "red"} {
			for _, result := range []error{nil, refused} {
				name := method + "/instance " + instance + "/written"
				if result != nil {
					name = method + "/instance " + instance + "/refused"
				}
				t.Run(name, func(t *testing.T) {
					work, end := context.WithCancel(t.Context())
					defer end()
					reactor := &lateCachedReactor{instanceCachedReactor: &instanceCachedReactor{mockReactor: &mockReactor{}}, end: end, result: result}
					host := &Server{ctx: t.Context(), reactor: reactor}
					proc := nativeOwnerProcess(t, host)
					deadline := time.Now().Add(10 * time.Second).UnixMilli()
					var output *rpc.CachedWriteOutput
					var err error
					if method == rpc.MethodForwardCached {
						output, err = host.forwardCachedRequest(work, proc, rpc.ForwardCachedInput{NetworkInstance: instance,
							IDs: []uint64{17}, DeadlineMS: deadline,
							Targets: []rpc.ForwardTarget{{Destination: "192.0.2.7", DestinationOwner: 3, DestinationSession: 5}}})
					} else {
						output, err = host.relayStoredRouteRequest(work, proc, rpc.RelayStoredRouteInput{NetworkInstance: instance,
							Destination: "192.0.2.7", DestinationOwner: 3, DestinationSession: 5, DeadlineMS: deadline,
							Routes: []rpc.StoredRoute{{SourcePeer: "10.0.0.1", Family: "ipv4/unicast", NLRI: []byte{0x18, 0x0a, 0x00, 0x00}}}})
					}
					require.NoError(t, err)
					require.ErrorIs(t, work.Err(), context.Canceled, "control: the reactor was asked, and the time ended meanwhile")
					receipt := output.Validate(deadline)
					if result == nil {
						require.NoError(t, receipt)
						return
					}
					require.ErrorIs(t, receipt, context.Canceled)
					require.ErrorContains(t, receipt, refused.Error())
				})
			}
		}
	}
}

// TestExpiredCachedWriteGetsItsReceipt sends a bound forward and a bound relay that reach
// the engine after their deadline, over the socket of a forked plugin and in process.
//
// VALIDATES: the answer is the completion receipt of that request, with the deadline as
// the cause. The reactor was asked for no write, and the engine released the cached
// UPDATE of the forward once.
// PREVENTS: a plain refusal, which leaves the caller with a write of unknown outcome:
// bgp-rr then refuses every purge and every repeat until the source's session ends.
func TestExpiredCachedWriteGetsItsReceipt(t *testing.T) {
	expired := time.Now().Add(-time.Second).UnixMilli()
	forward := rpc.ForwardCachedInput{IDs: []uint64{17}, DeadlineMS: expired,
		Targets: []rpc.ForwardTarget{{Destination: "192.0.2.7", DestinationOwner: 3, DestinationSession: 5}}}
	relay := rpc.RelayStoredRouteInput{Destination: "192.0.2.7", DestinationOwner: 3, DestinationSession: 5, DeadlineMS: expired,
		Routes: []rpc.StoredRoute{{SourcePeer: "10.0.0.1", Family: "ipv4/unicast", NLRI: []byte{0x18, 0x0a, 0x00, 0x00}}}}
	for _, method := range []string{rpc.MethodForwardCached, rpc.MethodRelayStoredRoute} {
		for _, socket := range []bool{false, true} {
			name := method + "/in process"
			if socket {
				name = method + "/socket"
			}
			t.Run(name, func(t *testing.T) {
				work, stop := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
				defer stop()
				reactor := &expiredCachedReactor{instanceCachedReactor: &instanceCachedReactor{mockReactor: &mockReactor{}}}
				host := &Server{ctx: work, reactor: reactor}
				proc := nativeOwnerProcess(t, host)
				require.NoError(t, host.UpdateDeliveryGraphWithEndpoints(graphNS,
					[]busgraph.DeliveryPeer{{Addr: "192.0.2.7", Name: "p7", Path: "/" + graphNS + "/entry/p7"}},
					[]busgraph.BusParticipantInput{{Path: plugin.EndpointPath(proc.Name()), EndpointName: proc.Name(),
						Sends: []rpc.MessageSendDecl{{Message: graphMsg(graphUpdate)}, {Message: busMsgBGPUpdate}}}}))

				var output *rpc.CachedWriteOutput
				var err error
				if socket {
					var input any = relay
					if method == rpc.MethodForwardCached {
						input = forward
					}
					client, engine := net.Pipe()
					served := make(chan struct{})
					go func() {
						host.serveRuntimeRequests(proc, plugipc.NewPluginConn(engine, engine))
						close(served)
					}()
					mux := rpc.NewMuxConn(rpc.NewConn(client, client))
					var raw json.RawMessage
					raw, err = mux.CallCachedWrite(work, method, input)
					require.NoError(t, err)
					require.NoError(t, json.Unmarshal(raw, &output))
					require.NoError(t, mux.Close())
					select {
					case <-served:
					case <-work.Done():
						t.Fatal("the engine did not end with the connection")
					}
				} else {
					if method == rpc.MethodForwardCached {
						output, err = host.forwardCachedRequest(work, proc, forward)
					} else {
						output, err = host.relayStoredRouteRequest(work, proc, relay)
					}
					require.NoError(t, err)
				}

				receipt := output.Validate(expired)
				require.ErrorIs(t, receipt, context.DeadlineExceeded)
				_, joined := errors.AsType[*rpc.CachedWriteJoinedError](receipt)
				require.True(t, joined, "the answer proves nothing: %v", receipt)
				require.Empty(t, reactor.entered, "a write was asked for after the deadline")
				if method == rpc.MethodForwardCached {
					require.Equal(t, []uint64{17}, reactor.released)
				}
			})
		}
	}
}
