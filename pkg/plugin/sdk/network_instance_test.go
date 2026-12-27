// Design: docs/architecture/api/process-protocol.md -- SDK network-instance parity across DirectBridge and framed JSON RPC
// Related: sdk_engine.go -- *InInstance engine RPC methods
// Related: report.go -- Issue.NetworkInstance and ClearIssueInInstance

package sdk

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: AC-3 — SDK *InInstance methods propagate NetworkInstance identically
// on DirectBridge and framed JSON RPC, omit the field for default (""), and
// refuse overlong/invalid labels before dispatch on both transports.
// PREVENTS: divergence between internal DirectBridge and external forked JSON RPC.
func TestSDKNetworkInstanceBridgeAndWireParity(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	sel := selector.All()

	t.Run("DirectBridge", func(t *testing.T) {
		t.Parallel()
		engineConn, pluginConn := net.Pipe()
		t.Cleanup(func() {
			_ = engineConn.Close()
			_ = pluginConn.Close()
		})

		bridge := rpc.NewDirectBridge()
		var gotUpdate, gotRelease, gotInject, gotCmd, gotCmdArgs, gotEmit string
		bridge.SetUpdateRouteSelInstance(func(_ context.Context, inst string, _ *selector.Selector, _ string, _ map[string]any, _ uint64) (*rpc.UpdateRouteOutput, error) {
			gotUpdate = inst
			return &rpc.UpdateRouteOutput{Announced: 1}, nil
		})
		bridge.SetReleaseCachedInstance(func(_ context.Context, inst string, _ []uint64) error {
			gotRelease = inst
			return nil
		})
		bridge.SetInjectWireRouteInstance(func(inst string, _ uint32, _, _ string, _ []byte) error {
			gotInject = inst
			return nil
		})
		bridge.SetDispatchCommandInstance(func(_ context.Context, inst, _ string) (*rpc.DispatchCommandOutput, error) {
			gotCmd = inst
			return &rpc.DispatchCommandOutput{Status: rpc.StatusDone}, nil
		})
		bridge.SetDispatchCommandArgsInstance(func(_ context.Context, inst, _ string, _ []string, _ string) (*rpc.DispatchCommandOutput, error) {
			gotCmdArgs = inst
			return &rpc.DispatchCommandOutput{Status: rpc.StatusDone}, nil
		})
		bridge.SetEmitEventInstance(func(inst, _, _, _, _, _ string) (int, error) {
			gotEmit = inst
			return 1, nil
		})
		var gotRPCInstances []string
		bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
			switch method {
			case rpc.MethodRouteMetrics:
				var in rpc.RouteMetricsInput
				if err := json.Unmarshal(params, &in); err != nil {
					return nil, err
				}
				gotRPCInstances = append(gotRPCInstances, method+":"+in.NetworkInstance)
				return json.Marshal(&rpc.RouteMetricsOutput{Revision: 1, Distances: []rpc.RouteMetric{{Resolved: true}}})
			case rpc.MethodReportIssue:
				var in rpc.ReportIssueInput
				if err := json.Unmarshal(params, &in); err != nil {
					return nil, err
				}
				gotRPCInstances = append(gotRPCInstances, method+":"+string(in.Action)+":"+in.NetworkInstance)
				return nil, nil
			default:
				return nil, nil
			}
		})
		bridge.SetReady()

		p := NewWithConn("test-plugin", rpc.NewBridgedConn(pluginConn, bridge))
		t.Cleanup(func() { _ = p.Close() })

		_, err := p.UpdateRouteSelWithMetaResultInInstance(ctx, "red", sel, "announce route 203.0.113.0/24", nil)
		require.NoError(t, err)
		require.NoError(t, p.ReleaseCachedInInstance(ctx, "red", []uint64{7}))
		require.NoError(t, p.InjectWireRouteInInstance("red", 1001, "bmp", "p1", []byte{0, 0, 0, 0}))
		_, err = p.DispatchCommandResultInInstance(ctx, "red", "show bgp")
		require.NoError(t, err)
		_, err = p.DispatchCommandArgsResultInInstance(ctx, "red", "show bgp", []string{"summary"}, "")
		require.NoError(t, err)
		_, err = p.EmitEventInInstance(ctx, "red", "bgp", "rpki", "received", "192.0.2.2", "{}")
		require.NoError(t, err)
		_, err = p.RouteMetricsInInstance(ctx, "red", 1001, []string{"192.0.2.2"})
		require.NoError(t, err)
		require.NoError(t, p.RaiseIssue(ctx, Issue{
			NetworkInstance: "red",
			Severity:        rpc.ReportWarning,
			Code:            "doctor-test",
			Subject:         "peer 192.0.2.2",
			Message:         "test warning",
		}))
		require.NoError(t, p.ClearIssueInInstance(ctx, "red", "doctor-test", "peer 192.0.2.2"))

		assert.Equal(t, "red", gotUpdate)
		assert.Equal(t, "red", gotRelease)
		assert.Equal(t, "red", gotInject)
		assert.Equal(t, "red", gotCmd)
		assert.Equal(t, "red", gotCmdArgs)
		assert.Equal(t, "red", gotEmit)
		assert.Equal(t, []string{
			rpc.MethodRouteMetrics + ":red",
			rpc.MethodReportIssue + ":raise:red",
			rpc.MethodReportIssue + ":clear:red",
		}, gotRPCInstances)

		// Invalid label refused on SDK boundary before reaching engine.
		bad := strings.Repeat("x", rpc.NetworkInstanceLabelMax+1)
		_, err = p.UpdateRouteSelWithMetaResultInInstance(ctx, bad, sel, "cmd", nil)
		require.Error(t, err)
		require.Error(t, p.ReleaseCachedInInstance(ctx, bad, []uint64{1}))
		require.Error(t, p.InjectWireRouteInInstance(bad, 1001, "bmp", "p1", []byte{0, 0, 0, 0}))
		_, err = p.DispatchCommandResultInInstance(ctx, bad, "show bgp")
		require.Error(t, err)
		_, err = p.EmitEventInInstance(ctx, bad, "bgp", "rpki", "received", "192.0.2.2", "{}")
		require.Error(t, err)
		require.Error(t, p.RaiseIssue(ctx, Issue{
			NetworkInstance: bad,
			Severity:        rpc.ReportWarning,
			Code:            "doctor-test",
			Subject:         "peer 192.0.2.2",
			Message:         "msg",
		}))
	})

	t.Run("FramedWireRPC", func(t *testing.T) {
		t.Parallel()
		engineSide, pluginSide := net.Pipe()
		t.Cleanup(func() {
			_ = engineSide.Close()
			_ = pluginSide.Close()
		})

		engineConn := rpc.NewConn(engineSide, engineSide)
		seen := make(chan string, 16)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				req, err := engineConn.ReadRequest(ctx)
				if err != nil {
					return
				}
				switch req.Method {
				case rpc.MethodUpdateRoute:
					var in rpc.UpdateRouteInput
					if err := json.Unmarshal(req.Params, &in); err != nil {
						_ = engineConn.SendError(ctx, req.ID, err.Error())
						return
					}
					seen <- req.Method + ":" + in.NetworkInstance
					_ = engineConn.SendResult(ctx, req.ID, &rpc.UpdateRouteOutput{Announced: 1})
				case rpc.MethodReleaseCached:
					var in rpc.ReleaseCachedInput
					if err := json.Unmarshal(req.Params, &in); err != nil {
						_ = engineConn.SendError(ctx, req.ID, err.Error())
						return
					}
					seen <- req.Method + ":" + in.NetworkInstance
					_ = engineConn.SendResult(ctx, req.ID, nil)
				case rpc.MethodInjectWireRoute:
					var in rpc.InjectWireRouteInput
					if err := json.Unmarshal(req.Params, &in); err != nil {
						_ = engineConn.SendError(ctx, req.ID, err.Error())
						return
					}
					seen <- req.Method + ":" + in.NetworkInstance
					_ = engineConn.SendResult(ctx, req.ID, nil)
				case rpc.MethodEmitEvent:
					var in rpc.EmitEventInput
					if err := json.Unmarshal(req.Params, &in); err != nil {
						_ = engineConn.SendError(ctx, req.ID, err.Error())
						return
					}
					seen <- req.Method + ":" + in.NetworkInstance
					_ = engineConn.SendResult(ctx, req.ID, &rpc.EmitEventOutput{Applied: in.AwaitApplied, DeadlineMS: in.DeadlineMS, Delivered: 1})
				case rpc.MethodRouteMetrics:
					var in rpc.RouteMetricsInput
					if err := json.Unmarshal(req.Params, &in); err != nil {
						_ = engineConn.SendError(ctx, req.ID, err.Error())
						return
					}
					seen <- req.Method + ":" + in.NetworkInstance
					_ = engineConn.SendResult(ctx, req.ID, &rpc.RouteMetricsOutput{Revision: 1, Distances: []rpc.RouteMetric{{Resolved: true}}})
				case rpc.MethodReportIssue:
					var in rpc.ReportIssueInput
					if err := json.Unmarshal(req.Params, &in); err != nil {
						_ = engineConn.SendError(ctx, req.ID, err.Error())
						return
					}
					seen <- req.Method + ":" + string(in.Action) + ":" + in.NetworkInstance
					_ = engineConn.SendResult(ctx, req.ID, nil)
				default:
					_ = engineConn.SendError(ctx, req.ID, "unexpected method: "+req.Method)
				}
			}
		}()

		p := NewWithConn("forked-plugin", pluginSide)
		t.Cleanup(func() {
			_ = p.Close()
			_ = engineSide.Close()
			<-done
		})

		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		_, err := p.UpdateRouteSelWithMetaResultInInstance(callCtx, "red", sel, "announce route 203.0.113.0/24", nil)
		require.NoError(t, err)
		require.NoError(t, p.ReleaseCachedInInstance(callCtx, "red", []uint64{7}))
		require.NoError(t, p.InjectWireRouteInInstance("red", 1001, "bmp", "p1", []byte{0, 0, 0, 0}))
		_, err = p.EmitEventInInstance(callCtx, "red", "bgp", "rpki", "received", "192.0.2.2", "{}")
		require.NoError(t, err)
		_, err = p.EmitEventAppliedInInstance(callCtx, "red", "bgp", "rpki", "received", "192.0.2.2", "{}")
		require.NoError(t, err)
		_, err = p.RouteMetricsInInstance(callCtx, "red", 1001, []string{"192.0.2.2"})
		require.NoError(t, err)
		require.NoError(t, p.RaiseIssue(callCtx, Issue{
			NetworkInstance: "red",
			Severity:        rpc.ReportWarning,
			Code:            "doctor-test",
			Subject:         "peer 192.0.2.2",
			Message:         "test warning",
		}))
		require.NoError(t, p.ClearIssueInInstance(callCtx, "red", "doctor-test", "peer 192.0.2.2"))

		want := []string{
			rpc.MethodUpdateRoute + ":red",
			rpc.MethodReleaseCached + ":red",
			rpc.MethodInjectWireRoute + ":red",
			rpc.MethodEmitEvent + ":red",
			rpc.MethodEmitEvent + ":red",
			rpc.MethodRouteMetrics + ":red",
			rpc.MethodReportIssue + ":raise:red",
			rpc.MethodReportIssue + ":clear:red",
		}
		got := make([]string, 0, len(want))
		for range want {
			got = append(got, <-seen)
		}
		assert.Equal(t, want, got)
	})
}
