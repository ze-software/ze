// Design: docs/architecture/api/process-protocol.md -- native DirectBridge update-route transport parity.
// Related: dispatch_registry.go, dispatch_update_result_test.go, pkg/plugin/sdk/sdk_engine.go.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestUpdateRouteRequestResultNativeAndSocketParity verifies that
// Plugin.UpdateRouteRequestResult executes through DirectBridge.DispatchNative
// without JSON marshaling when wired by wireBridgeDispatch, and produces
// identical results, metadata propagation, and error classification as the
// framed JSON socket transport.
//
// VALIDATES: update-route native DirectBridge path shares handleUpdateRoute
// with opUpdateRoute and matches the JSON socket path across ordinary routes,
// destination-bound withdrawals, retired-session failures, partial failures,
// replay markers, and invalid input refusals.
// PREVENTS: transport divergence between in-process DirectBridge and forked
// JSON socket plugins on UpdateRouteRequestResult, or falling back to JSON
// round-trip on in-process bridges.
func TestUpdateRouteRequestResultNativeAndSocketParity(t *testing.T) {
	const (
		testPeer    = "192.0.2.7"
		testSendBGP = "send bgp"
		testDelCmd  = "update text nlri del prefix 10.0.0.0/24"
	)
	family.RegisterTestFamilies()
	deadline := time.Now().Add(30 * time.Second).UnixMilli()

	type observedDispatch struct {
		peer              string
		args              []string
		meta              map[string]any
		sourcePolicyEpoch uint64
		originAdmissionID uint64
		destOwner         uint64
		destSession       uint64
	}

	cases := []struct {
		name        string
		input       rpc.UpdateRouteInput
		response    *plugin.Response
		dispatchErr error
		wantOut     *rpc.UpdateRouteOutput
		wantErrText string
		wantRetired bool
		wantCalls   int
		wantObs     observedDispatch
	}{
		{
			name: "destination-bound withdrawal",
			input: rpc.UpdateRouteInput{
				PeerSelector:       testPeer,
				Command:            testDelCmd,
				Meta:               map[string]any{"recovery-source": "192.0.2.1"},
				DestinationOwner:   17,
				DestinationSession: 71,
				DeadlineMS:         deadline,
				SourcePolicyEpoch:  9,
				OriginAdmissionID:  42,
			},
			response: &plugin.Response{
				Status: plugin.StatusDone,
				Data:   &plugin.RouteResult{Withdrawn: 1},
			},
			wantOut:   &rpc.UpdateRouteOutput{Withdrawn: 1},
			wantCalls: 1,
			wantObs: observedDispatch{
				peer:              testPeer,
				args:              []string{testPeer, "update", "text", "nlri", "del", "prefix", "10.0.0.0/24"},
				meta:              map[string]any{"recovery-source": "192.0.2.1"},
				sourcePolicyEpoch: 9,
				originAdmissionID: 42,
				destOwner:         17,
				destSession:       71,
			},
		},
		{
			name: "retired destination session failure",
			input: rpc.UpdateRouteInput{
				PeerSelector:       testPeer,
				Command:            testDelCmd,
				DestinationOwner:   17,
				DestinationSession: 71,
				DeadlineMS:         deadline,
			},
			response: &plugin.Response{
				Status: plugin.StatusError,
				Error:  rpc.ErrTargetSessionRetired.Error(),
			},
			dispatchErr: rpc.ErrTargetSessionRetired,
			wantOut: &rpc.UpdateRouteOutput{
				Failure:      rpc.ErrTargetSessionRetired.Error(),
				FailureCause: rpc.UpdateRouteFailureTargetRetired,
			},
			wantErrText: rpc.ErrTargetSessionRetired.Error(),
			wantRetired: true,
			wantCalls:   1,
			wantObs: observedDispatch{
				peer:        testPeer,
				args:        []string{testPeer, "update", "text", "nlri", "del", "prefix", "10.0.0.0/24"},
				destOwner:   17,
				destSession: 71,
			},
		},
		{
			name: "partial failure preserves counts and warnings",
			input: rpc.UpdateRouteInput{
				PeerSelector: testPeer,
				Command:      "update text nlri add prefix 10.0.0.0/24",
			},
			response: &plugin.Response{
				Status: plugin.StatusError,
				Data:   &plugin.RouteResult{Announced: 2, Withdrawn: 1, Warnings: []string{"prefix filtered"}},
				Error:  "admission refused",
			},
			dispatchErr: errors.New("admission refused"),
			wantOut: &rpc.UpdateRouteOutput{
				Announced: 2,
				Withdrawn: 1,
				Warnings:  []string{"prefix filtered"},
				Failure:   "admission refused",
			},
			wantErrText: "admission refused",
			wantCalls:   1,
			wantObs: observedDispatch{
				peer: testPeer,
				args: []string{testPeer, "update", "text", "nlri", "add", "prefix", "10.0.0.0/24"},
			},
		},
		{
			name: "bound borr replay marker",
			input: rpc.UpdateRouteInput{
				PeerSelector:       testPeer,
				PeerMarker:         "borr",
				MarkerFamily:       "ipv4/unicast",
				DestinationOwner:   17,
				DestinationSession: 71,
				DeadlineMS:         deadline,
			},
			response:  &plugin.Response{Status: plugin.StatusDone},
			wantOut:   &rpc.UpdateRouteOutput{},
			wantCalls: 1,
			wantObs: observedDispatch{
				peer:        testPeer,
				args:        []string{testPeer, "borr", "ipv4/unicast"},
				destOwner:   17,
				destSession: 71,
			},
		},
		{
			name: "bound borr names the last UPDATE before it",
			input: rpc.UpdateRouteInput{
				PeerSelector:       testPeer,
				PeerMarker:         "borr",
				MarkerFamily:       "ipv4/unicast",
				DestinationOwner:   17,
				DestinationSession: 71,
				DeadlineMS:         deadline,
			},
			// Above 2^53, where a float64 cannot hold every ID.
			response:  &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{plugin.MarkerLastUpdateKey: uint64(1<<53 + 1)}},
			wantOut:   &rpc.UpdateRouteOutput{LastUpdateID: 1<<53 + 1},
			wantCalls: 1,
			wantObs: observedDispatch{
				peer:        testPeer,
				args:        []string{testPeer, "borr", "ipv4/unicast"},
				destOwner:   17,
				destSession: 71,
			},
		},
		{
			name: "disallowed subcommand refused before dispatch",
			input: rpc.UpdateRouteInput{
				PeerSelector: testPeer,
				Command:      "teardown 192.0.2.7",
			},
			wantErrText: "update-route",
			wantCalls:   0,
		},
	}

	for _, transport := range []string{"native", "socket"} {
		t.Run(transport, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					d := dispatch.NewDispatcher()
					calls := 0
					var gotObs observedDispatch
					handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
						calls++
						destOwner, destSession := ctx.Sender.Destination()
						gotObs = observedDispatch{
							peer:              ctx.Peer,
							args:              args.Tokens(),
							meta:              ctx.Meta,
							sourcePolicyEpoch: ctx.SourcePolicyEpoch,
							originAdmissionID: plugin.OriginAdmissionID(ctx.RequestContext),
							destOwner:         destOwner,
							destSession:       destSession,
						}
						return tc.response, tc.dispatchErr
					}
					require.NoError(t, d.RegisterWithOptions(testSendBGP, handler, testSendBGP, dispatch.RegisterOptions{AcceptsDestinationSession: true, ArgDefs: freeTextArgs()}))
					require.NoError(t, d.RegisterWithOptions("request peer", handler, "request peer", dispatch.RegisterOptions{AcceptsDestinationSession: true, ArgDefs: freeTextArgs()}))

					s := &Server{subscriptions: newSubscriptionManager(), dispatcher: d}
					s.ctx, s.cancel = context.WithCancel(t.Context())
					defer s.cancel()

					proc := nativeOwnerProcess(t, s)
					client, engine := net.Pipe()
					var p *sdk.Plugin
					if transport == "native" {
						bridge := proc.Bridge()
						// Trap JSON DispatchRPC so the test proves the native
						// path ran without falling back to JSON marshaling.
						bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
							t.Error("UpdateRouteRequestResult unexpectedly fell back to JSON DispatchRPC")
							return nil, errors.New("unexpected JSON fallback")
						})
						bridge.SetReady()
						p = sdk.NewWithConn(proc.Name(), rpc.NewBridgedConn(client, bridge))
					} else {
						p = sdk.NewWithConn(proc.Name(), client)
						conn := plugipc.NewPluginConn(engine, engine)
						done := make(chan struct{})
						go func() {
							defer close(done)
							for {
								request, err := conn.ReadRequest(s.ctx)
								if err != nil {
									return
								}
								s.dispatchPluginRPC(proc, conn, request)
							}
						}()
						t.Cleanup(func() { <-done })
					}
					t.Cleanup(func() {
						if err := p.Close(); err != nil {
							t.Error(err)
						}
						if err := engine.Close(); err != nil {
							t.Error(err)
						}
					})

					gotOut, err := p.UpdateRouteRequestResult(t.Context(), tc.input)
					require.Equal(t, tc.wantCalls, calls)
					if tc.wantErrText == "" {
						require.NoError(t, err)
					} else {
						require.Error(t, err)
						require.True(t, strings.Contains(err.Error(), tc.wantErrText), "error = %q, want substring %q", err.Error(), tc.wantErrText)
					}
					if tc.wantRetired {
						require.ErrorIs(t, err, rpc.ErrTargetSessionRetired)
					}
					require.True(t, reflect.DeepEqual(tc.wantOut, gotOut), "output = %+v, want %+v", gotOut, tc.wantOut)
					if tc.wantCalls > 0 {
						require.Equal(t, tc.wantObs, gotObs)
					}
				})
			}
		})
	}
}

// TestUpdateRouteNativeRejectsWrongInputType verifies that DispatchNative for
// update-route fails closed on nil pointers or wrong input types without
// invoking the command dispatcher.
//
// VALIDATES: nativeUpdateRoute validates the Go value type before dispatch.
// PREVENTS: panics or silent dispatch on malformed native inputs.
func TestUpdateRouteNativeRejectsWrongInputType(t *testing.T) {
	d := dispatch.NewDispatcher()
	calls := 0
	require.NoError(t, d.RegisterWithOptions("send bgp", func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		calls++
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "send bgp", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}))
	s := &Server{subscriptions: newSubscriptionManager(), dispatcher: d}
	s.ctx, s.cancel = context.WithCancel(t.Context())
	defer s.cancel()
	proc := nativeOwnerProcess(t, s)
	proc.Bridge().SetReady()

	for _, bad := range []any{nil, (*rpc.UpdateRouteInput)(nil), "not-an-input"} {
		result, handled, err := proc.Bridge().DispatchNative(t.Context(), rpc.MethodUpdateRoute, bad)
		require.True(t, handled)
		require.Nil(t, result)
		require.Error(t, err)
	}
	require.Zero(t, calls)
}

// TestUpdateRouteRequestResultFallbackWithoutDispatchNative verifies that a
// DirectBridge without SetDispatchNative wired still serves
// UpdateRouteRequestResult through SetDispatchRPC.
//
// VALIDATES: UpdateRouteRequestResult falls back cleanly when DispatchNative
// reports handled=false.
// PREVENTS: breaking mock DirectBridge setups that only wire SetDispatchRPC.
func TestUpdateRouteRequestResultFallbackWithoutDispatchNative(t *testing.T) {
	bridge := rpc.NewDirectBridge()
	jsonCalls := 0
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		jsonCalls++
		require.Equal(t, rpc.MethodUpdateRoute, method)
		var input rpc.UpdateRouteInput
		require.NoError(t, json.Unmarshal(params, &input))
		require.Equal(t, "192.0.2.9", input.PeerSelector)
		return json.RawMessage(`{"announced":0,"withdrawn":3}`), nil
	})
	bridge.SetReady()
	client, engine := net.Pipe()
	p := sdk.NewWithConn("fallback-test", rpc.NewBridgedConn(client, bridge))
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})

	out, err := p.UpdateRouteRequestResult(t.Context(), rpc.UpdateRouteInput{
		PeerSelector: "192.0.2.9",
		Command:      "update text nlri del prefix 10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Equal(t, 1, jsonCalls)
	require.Equal(t, uint32(3), out.Withdrawn)
}
