// Design: docs/guide/graceful-restart.md -- actual GR command completion.
package gr

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Actual source command production preserves original actor and keywords;
// only completed removal operations produce passive validation cleanup.
func TestGRSourceCleanupAfterAppliedCommand(t *testing.T) {
	source, err := newGRSource("192.0.2.50", 1701, 41)
	require.NoError(t, err)
	gp := &grPlugin{}
	var order []string
	gp.dispatchHook = func(command string, args ...string) {
		order = append(order, "command")
		require.Equal(t, []string{"owner", "1701", "connection", "41"}, args[:4])
	}
	var cleanups []retention.Cleanup
	gp.cleanupHook = func(payload string) {
		order = append(order, "cleanup")
		cleanup, err := retention.DecodeCleanup(rpc.EventEnvelope{Payload: json.RawMessage(payload)})
		require.NoError(t, err)
		cleanups = append(cleanups, cleanup)
	}
	gp.dispatchSource(source, "request bgp rib source mark-stale", "restart-time", "3600")
	require.Empty(t, cleanups)
	gp.dispatchSource(source, "request bgp rib source purge-stale", "family", "ipv4/unicast")
	require.Len(t, cleanups, 1)
	require.Equal(t, uint64(1701), cleanups[0].Owner())
	require.Equal(t, uint64(41), cleanups[0].Connection())
	require.True(t, cleanups[0].MatchesFamily(family.IPv4Unicast))
	require.False(t, cleanups[0].MatchesFamily(family.IPv6Unicast))
	gp.dispatchSource(source, "request bgp rib source delete-with-community", "family", "ipv4/unicast", "community", "ffff0007")
	require.Len(t, cleanups, 2)
	require.True(t, cleanups[1].NoLLGROnly())
	gp.dispatchSource(source, "request bgp rib source release-routes")
	require.Len(t, cleanups, 3)
	require.True(t, cleanups[2].MatchesFamily(family.IPv6Unicast))
	require.Equal(t, []string{"command", "cleanup", "command", "cleanup", "command", "cleanup", "command"}, order)
	gp.dispatchHook = nil
	gp.dispatchSource(source, "request bgp rib source release-routes")
	require.Len(t, cleanups, 3, "an unapplied command cannot claim metadata cleanup")
}

func grJSONLLGROpenEnvelope(t *testing.T, direction, peer string, owner, conn uint64) string {
	t.Helper()
	ev := map[string]any{
		"type": "bgp",
		"bgp": map[string]any{
			"peer": map[string]any{
				"remote": map[string]any{"address": peer},
			},
			"peer-owner":    owner,
			"connection-id": jsonNumberString(conn),
			"message": map[string]any{
				"type":      "open",
				"direction": direction,
			},
			"open": map[string]any{
				"capabilities": []any{
					// GR (code 64): restart-time=0 (immediate LLGR entry), ipv4/unicast (AFI 1, SAFI 1, flags 0).
					map[string]any{"code": int(grCapCode), "value": "000000010100"},
					// LLGR (code 71): ipv4/unicast (AFI 1, SAFI 1, flags 0, stale-time 600s = 0x000258).
					map[string]any{"code": int(llgrCapCode), "value": "00010100000258"},
				},
			},
		},
	}
	raw, err := json.Marshal(ev)
	require.NoError(t, err)
	return string(raw)
}

// TestGRReportsRefusedOwnerExcludedResend proves AC-11's bgp-gr caller half
// over the real SDK dispatch path (both DirectBridge and external wire): when
// readvertiseLLGR dispatches clear bgp rib out-excluding-owner and the engine
// returns an error answer (surfaced by the SDK as a Go error into
// dispatchCommandAnswer's err != nil branch), bgp-gr raises its report under
// doctor-bgp-gr-rib-command-failed and dispatches no second resend.
//
// VALIDATES: AC-11 (gr.go dispatchCommandAnswer, gr_consecutive.go readvertiseLLGR,
// doctor_runtime.go reportRIBCommandFailed).
// PREVENTS: a refused owner-excluded resend failing silently or retrying in a loop.
func TestGRReportsRefusedOwnerExcludedResend(t *testing.T) {
	refusedErr := opererr.New(
		"The owner-excluded route replay failed for 1 destination (ipv4/unicast)",
		"- 192.0.2.70 (ipv4/unicast): overtaken row 198.51.101.0/24 did not settle; the bracket was left open with no EoRR",
		"ze clear bgp rib out 192.0.2.70 ipv4/unicast",
	)

	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			logs := captureGRDoctorLogs(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			prevState := egressState.Load()
			prevMissing := egressStateMissingWarned.Load()
			t.Cleanup(func() {
				egressState.Store(prevState)
				egressStateMissingWarned.Store(prevMissing)
			})

			engine := pluginengine.Start(t, transport, runGRPlugin)

			var mu sync.Mutex
			var reported []rpc.ReportIssueInput
			var resendCalls [][]string
			engine.SetRPCHandler(func(_ context.Context, method string, params json.RawMessage) (any, error) {
				switch method {
				case rpc.MethodDispatchCommandArgs:
					var in rpc.DispatchCommandArgsInput
					if err := json.Unmarshal(params, &in); err != nil {
						return nil, err
					}
					if in.Command == "clear bgp rib out-excluding-owner" {
						mu.Lock()
						resendCalls = append(resendCalls, slices.Clone(in.Args))
						mu.Unlock()
						return &rpc.DispatchCommandOutput{
							Status: rpc.StatusError,
							Error:  refusedErr.Error(),
						}, nil
					}
					return &rpc.DispatchCommandOutput{
						Status: rpc.StatusDone,
						Data:   json.RawMessage(`{}`),
					}, nil
				case rpc.MethodEmitEvent:
					var in rpc.EmitEventInput
					if err := json.Unmarshal(params, &in); err != nil {
						return nil, err
					}
					return &rpc.EmitEventOutput{
						Delivered:  1,
						Applied:    in.AwaitApplied,
						DeadlineMS: in.DeadlineMS,
					}, nil
				case rpc.MethodReportIssue:
					var in rpc.ReportIssueInput
					if err := json.Unmarshal(params, &in); err == nil {
						mu.Lock()
						reported = append(reported, in)
						mu.Unlock()
					}
					return struct{}{}, nil
				default:
					return nil, pluginengine.ErrUnhandledRPC
				}
			})

			const (
				peerAddr = "192.0.2.52"
				ownerID  = uint64(1702)
				connID   = uint64(42)
			)
			require.NoError(t, engine.Deliver(ctx, grJSONLLGROpenEnvelope(t, "sent", peerAddr, ownerID, connID)))
			require.NoError(t, engine.Deliver(ctx, grJSONLLGROpenEnvelope(t, "received", peerAddr, ownerID, connID)))
			require.NoError(t, engine.Deliver(ctx, grJSONStateEnvelope(t, peerAddr, ownerID, connID, "up", "")))
			require.NoError(t, engine.Deliver(ctx, grJSONStateEnvelope(t, peerAddr, ownerID, connID, "down", rpc.ReasonTCPFailure)))

			ev := waitForReportedIssue(t, func() []rpc.ReportIssueInput {
				mu.Lock()
				defer mu.Unlock()
				return slices.Clone(reported)
			}, codeDoctorBGPGRRIBCommandFailed)

			assert.Equal(t, rpc.ReportError, ev.Severity)
			assert.Equal(t, fixShowDoctor, ev.Fix)
			assert.Contains(t, ev.Subject, peerAddr)
			assert.Contains(t, ev.Subject, "clear bgp rib out-excluding-owner")
			assert.Contains(t, ev.Message, "clear bgp rib out-excluding-owner")
			assert.Contains(t, ev.Message, "198.51.101.0/24")

			mu.Lock()
			calls := slices.Clone(resendCalls)
			mu.Unlock()
			require.Len(t, calls, 1, "bgp-gr must not dispatch a second owner-excluded resend after refusal")
			require.Equal(t, []string{"owner", "1702", "family", "ipv4/unicast"}, calls[0])

			assert.Contains(t, logs.String(), "code="+codeDoctorBGPGRRIBCommandFailed)
			assert.Contains(t, logs.String(), "clear bgp rib out-excluding-owner")
		})
	}
}
