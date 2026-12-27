// Design: docs/architecture/api/process-protocol.md -- mandatory table-id and per-bucket routing-activate wire contract
// Related: dispatch_route_metrics.go -- opRouteMetrics per-table resolution
// Related: dispatch_registry.go -- opInjectWireRoute per-table and AC-51 enforcement
// Related: routing_activate.go -- ActivateRouting per-bucket activation

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRouteMetricsPerTable validates mandatory table-id bounds (254, 1000..1999)
// and per-table locrib.Table(tableID) isolation across socket and direct rails.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-6 and boundary table (table-id).
// PREVENTS: Missing or out-of-range table-id falling back to table 254, or one
// VRF table's next-hop costs leaking into another table's route-metrics answer.
func TestRouteMetricsPerTable(t *testing.T) {
	const proto = "vrf-metrics-table-test"
	redistevents.RegisterProtocol(proto)

	for _, direct := range []bool{false, true} {
		name := "socket"
		if direct {
			name = "direct"
		}
		t.Run(name, func(t *testing.T) {
			client := stateRPCClient(t, direct)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			// Invalid boundary table IDs MUST fail closed naming table-id and range.
			for _, badTable := range []uint32{0, 253, 255, 999, 2000} {
				out, err := client.RouteMetrics(ctx, badTable, []string{"198.19.245.1"})
				require.Error(t, err, "table-id %d must be refused", badTable)
				require.Nil(t, out)
				assert.Contains(t, err.Error(), "table-id")
				assert.Contains(t, err.Error(), "254 or 1000..1999")
			}

			// Install the same next-hop prefix with distinct metrics in tables 254 and 1000,
			// leaving table 1999 empty.
			const prefix = "198.19.245.1/32"
			const addr = "198.19.245.1"
			routes := []rpc.RouteInstallEntry{
				{TableID: rpc.DefaultRouteTableID, Protocol: proto, AFI: 1, SAFI: 1, Prefix: prefix, Metric: 10},
				{TableID: rpc.VRFRouteTableMin, Protocol: proto, AFI: 1, SAFI: 1, Prefix: prefix, Metric: 77},
			}
			_, err := client.RouteInstall(ctx, routes)
			require.NoError(t, err)
			t.Cleanup(func() {
				cleanupCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
				defer done()
				_, _ = client.RouteRemove(cleanupCtx, []rpc.RouteRemoveEntry{
					{TableID: rpc.DefaultRouteTableID, Protocol: proto, AFI: 1, SAFI: 1, Prefix: prefix},
					{TableID: rpc.VRFRouteTableMin, Protocol: proto, AFI: 1, SAFI: 1, Prefix: prefix},
				})
			})

			mainBefore, err := client.RouteMetrics(ctx, rpc.DefaultRouteTableID, []string{addr})
			require.NoError(t, err)
			require.Equal(t, []rpc.RouteMetric{{Cost: 10, Resolved: true}}, mainBefore.Distances)

			vrf1000, err := client.RouteMetrics(ctx, rpc.VRFRouteTableMin, []string{addr})
			require.NoError(t, err)
			require.Equal(t, []rpc.RouteMetric{{Cost: 77, Resolved: true}}, vrf1000.Distances)

			vrf1999, err := client.RouteMetrics(ctx, rpc.VRFRouteTableMax, []string{addr})
			require.NoError(t, err)
			require.Equal(t, []rpc.RouteMetric{{Resolved: false}}, vrf1999.Distances)

			// Updating table 1000 changes only table 1000's revision and cost; table 254 stays unchanged.
			routes[1].Metric = 88
			_, err = client.RouteInstall(ctx, routes[1:])
			require.NoError(t, err)

			vrf1000After, err := client.RouteMetrics(ctx, rpc.VRFRouteTableMin, []string{addr})
			require.NoError(t, err)
			assert.Greater(t, vrf1000After.Revision, vrf1000.Revision)
			assert.Equal(t, []rpc.RouteMetric{{Cost: 88, Resolved: true}}, vrf1000After.Distances)

			mainAfter, err := client.RouteMetrics(ctx, rpc.DefaultRouteTableID, []string{addr})
			require.NoError(t, err)
			assert.Equal(t, mainBefore.Revision, mainAfter.Revision)
			assert.Equal(t, []rpc.RouteMetric{{Cost: 10, Resolved: true}}, mainAfter.Distances)

			// Prospective route in VRF table 1000 succeeds when matching table-id 1000,
			// and refuses a prospective entry naming another table (254).
			proposal1000 := rpc.RouteInstallEntry{
				TableID: rpc.VRFRouteTableMin, Protocol: proto, AFI: 1, SAFI: 1,
				Prefix: "203.0.113.0/24", Instance: 1, NextHop: addr, IsBGP: true,
			}
			prospOK, err := client.RouteMetricsProspective(ctx, rpc.VRFRouteTableMin, []string{addr}, []rpc.RouteInstallEntry{proposal1000})
			require.NoError(t, err)
			require.Equal(t, []rpc.RouteMetric{{Cost: 88, Resolved: true}}, prospOK.Distances)

			proposalWrongTable := proposal1000
			proposalWrongTable.TableID = rpc.DefaultRouteTableID
			_, err = client.RouteMetricsProspective(ctx, rpc.VRFRouteTableMin, []string{addr}, []rpc.RouteInstallEntry{proposalWrongTable})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "names route table 254")
		})
	}
}

// TestInjectWireRoutePerTable validates mandatory table-id bounds (254,
// 1000..1999) and AC-51 cross-table refusal for VRF-pinned external endpoints
// over both JSON RPC and DirectBridge typed dispatch.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-5, AC-51, and boundary table.
// PREVENTS: Missing/invalid table-id defaulting to 254, or a VRF-pinned
// external plugin injecting routes into table 254 or another VRF's table.
//
// Not parallel: swaps the process-global route injector and network-instances provider.
func TestInjectWireRoutePerTable(t *testing.T) {
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{
			{Name: networkinstance.DefaultName, TableID: networkinstance.DefaultTableID},
			{Name: "red", TableID: 1001},
			{Name: "blue", TableID: 1002},
		}
	}))

	s := &Server{}
	s.ctx, s.cancel = context.WithCancel(t.Context())
	defer s.cancel()

	prev := rpc.GetRouteInjector()
	t.Cleanup(func() { rpc.RegisterRouteInjector(prev) })

	type recordedCall struct {
		tableID uint32
		proto   string
		peer    string
		body    []byte
	}
	var calls []recordedCall
	rpc.RegisterRouteInjector(func(tableID uint32, protocol, peerKey string, updateBody []byte) error {
		calls = append(calls, recordedCall{tableID: tableID, proto: protocol, peer: peerKey, body: append([]byte(nil), updateBody...)})
		return nil
	})

	injectOp := lookupEngineOp(rpc.MethodInjectWireRoute)
	require.NotNil(t, injectOp)
	require.NotNil(t, injectOp.typedWire)

	unpinned := process.NewProcess(plugin.PluginConfig{Name: "shared-injector"})
	unpinned.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{{Message: busMsgBGPRaw}}})
	unpinnedBridge := rpc.NewDirectBridge()
	injectOp.typedWire(s, unpinned, unpinnedBridge)
	unpinnedBridge.SetReady()

	// Valid boundary table IDs succeed for an unpinned/shared plugin on both JSON and DirectBridge.
	for _, validTable := range []uint32{rpc.DefaultRouteTableID, rpc.VRFRouteTableMin, rpc.VRFRouteTableMax} {
		raw, err := json.Marshal(rpc.InjectWireRouteInput{
			TableID:    validTable,
			Protocol:   "bmp",
			PeerKey:    "peer-1",
			UpdateBody: []byte{0x00, 0x00, 0x00, 0x00},
		})
		require.NoError(t, err)
		_, err = s.opInjectWireRoute(t.Context(), unpinned, raw)
		require.NoError(t, err, "JSON inject-wire-route must accept valid table-id %d", validTable)
		require.NoError(t, unpinnedBridge.InjectWireRoute(validTable, "bmp", "peer-2", []byte{0x00, 0x00, 0x00, 0x00}),
			"DirectBridge inject-wire-route must accept valid table-id %d", validTable)
	}
	require.Len(t, calls, 6)
	assert.Equal(t, uint32(254), calls[0].tableID)
	assert.Equal(t, uint32(254), calls[1].tableID)
	assert.Equal(t, uint32(1000), calls[2].tableID)
	assert.Equal(t, uint32(1000), calls[3].tableID)
	assert.Equal(t, uint32(1999), calls[4].tableID)
	assert.Equal(t, uint32(1999), calls[5].tableID)

	// Invalid boundary table IDs fail closed without invoking the injector.
	calls = nil
	for _, badTable := range []uint32{0, 253, 255, 999, 2000} {
		raw, err := json.Marshal(rpc.InjectWireRouteInput{
			TableID:    badTable,
			Protocol:   "bmp",
			PeerKey:    "peer-1",
			UpdateBody: []byte{0x00, 0x00, 0x00, 0x00},
		})
		require.NoError(t, err)
		_, err = s.opInjectWireRoute(t.Context(), unpinned, raw)
		require.Error(t, err, "JSON inject-wire-route must refuse table-id %d", badTable)
		_, isOper := errors.AsType[*opererr.Error](err)
		assert.True(t, isOper, "refusal must be *opererr.Error, got %T: %v", err, err)
		assert.Contains(t, err.Error(), "table-id")
		assert.Contains(t, err.Error(), "254 or 1000..1999")

		err = unpinnedBridge.InjectWireRoute(badTable, "bmp", "peer-1", []byte{0x00, 0x00, 0x00, 0x00})
		require.Error(t, err, "DirectBridge inject-wire-route must refuse table-id %d", badTable)
		assert.Contains(t, err.Error(), "table-id")
	}
	assert.Empty(t, calls, "invalid table-id must never invoke the route injector")

	// AC-51: external endpoint pinned to "red" (table 1001) targeting table 254 or 1002
	// is refused naming "red", 1001, and the forbidden table, leaving both RIBs unchanged.
	pinned := process.NewProcess(plugin.PluginConfig{
		Name:            "ext-red",
		NetworkInstance: "red",
	})
	pinned.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{{Message: busMsgBGPRaw}}})
	pinnedBridge := rpc.NewDirectBridge()
	injectOp.typedWire(s, pinned, pinnedBridge)
	pinnedBridge.SetReady()

	for _, tc := range []struct {
		table uint32
		label string
	}{
		{table: rpc.DefaultRouteTableID, label: "254"},
		{table: 1002, label: "1002"},
	} {
		raw, err := json.Marshal(rpc.InjectWireRouteInput{
			TableID:    tc.table,
			Protocol:   "bmp",
			PeerKey:    "192.0.2.2",
			UpdateBody: []byte{0x00, 0x00, 0x00, 0x00},
		})
		require.NoError(t, err)
		_, err = s.opInjectWireRoute(t.Context(), pinned, raw)
		require.Error(t, err)
		_, isOper := errors.AsType[*opererr.Error](err)
		assert.True(t, isOper, "AC-51 refusal must be *opererr.Error, got %T: %v", err, err)
		assert.Contains(t, err.Error(), "red")
		assert.Contains(t, err.Error(), "1001")
		assert.Contains(t, err.Error(), tc.label)

		err = pinnedBridge.InjectWireRoute(tc.table, "bmp", "192.0.2.2", []byte{0x00, 0x00, 0x00, 0x00})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "red")
		assert.Contains(t, err.Error(), "1001")
		assert.Contains(t, err.Error(), tc.label)
	}
	assert.Empty(t, calls, "AC-51 refusal must leave both RIBs unchanged")

	// Pinned endpoint targeting its own table (1001) succeeds.
	rawOwn, err := json.Marshal(rpc.InjectWireRouteInput{
		TableID:    1001,
		Protocol:   "bmp",
		PeerKey:    "192.0.2.2",
		UpdateBody: []byte{0x00, 0x00, 0x00, 0x00},
	})
	require.NoError(t, err)
	_, err = s.opInjectWireRoute(t.Context(), pinned, rawOwn)
	require.NoError(t, err)
	require.Len(t, calls, 1)
	assert.Equal(t, uint32(1001), calls[0].tableID)
}

// TestRoutingActivatePerBucketAndDefaultBytes proves that empty
// network-instances emits byte-identical "{}" on the wire while distinct
// network-instances buckets activate independently on one multi-VRF Process.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-25 and AC-47 wire parity.
// PREVENTS: Single-shot routingActivationBegun blocking a second distance
// bucket on the same bgp Process, or adding a key to empty "{}" frames.
func TestRoutingActivatePerBucketAndDefaultBytes(t *testing.T) {
	t.Parallel()

	newConnectedProcess := func(name string) (*process.Process, <-chan json.RawMessage) {
		engineSide, pluginSide := net.Pipe()
		t.Cleanup(func() {
			_ = engineSide.Close()
			_ = pluginSide.Close()
		})
		pluginConn := rpc.NewConn(pluginSide, pluginSide)
		received := make(chan json.RawMessage, 8)
		go func() {
			for {
				req, err := pluginConn.ReadRequest(t.Context())
				if err != nil {
					return
				}
				if req.Method == rpc.MethodRoutingActivate {
					received <- append(json.RawMessage(nil), req.Params...)
					_ = pluginConn.SendOK(t.Context(), req.ID)
					continue
				}
				_ = pluginConn.SendError(t.Context(), req.ID, "unexpected method: "+req.Method)
			}
		}()

		proc := process.NewProcess(plugin.PluginConfig{Name: name})
		pconn := plugipc.NewPluginConn(engineSide, engineSide)
		t.Cleanup(func() { _ = pconn.Close() })
		proc.SetConn(pconn)
		return proc, received
	}

	s := &Server{}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// 1. Empty network-instances produces exact "{}" bytes and activates only once.
	defaultProc, defaultRx := newConnectedProcess("ospf")
	require.NoError(t, s.ActivateRouting(ctx, defaultProc, nil))
	rawDefault := <-defaultRx
	assert.Equal(t, "{}", string(rawDefault), "empty network-instances must send byte-identical {}")

	// Second call (whole-process or bucket) on already-activated defaultProc is a no-op.
	require.NoError(t, s.ActivateRouting(ctx, defaultProc, nil))
	require.NoError(t, s.ActivateRouting(ctx, defaultProc, []string{"red"}))
	assert.Empty(t, defaultRx, "already whole-activated process must not receive a second callback")

	// 2. One multi-VRF Process activates eBGP and iBGP buckets independently.
	bgpProc, bgpRx := newConnectedProcess("bgp")

	// Hold prevents any bucket activation until released.
	bgpProc.HoldRuntimeRestoration()
	require.Error(t, s.ActivateRouting(ctx, bgpProc, []string{"default", "red"}))
	assert.Empty(t, bgpRx)
	bgpProc.AdmitRoutingActivation()

	// Bucket 1: eBGP VRFs ("default", "red").
	require.NoError(t, s.ActivateRouting(ctx, bgpProc, []string{"default", "red"}))
	rawBucket1 := <-bgpRx
	assert.JSONEq(t, `{"network-instances":["default","red"]}`, string(rawBucket1))

	// Bucket 2: iBGP VRFs ("blue") activates independently on the SAME Process.
	require.NoError(t, s.ActivateRouting(ctx, bgpProc, []string{"blue"}))
	rawBucket2 := <-bgpRx
	assert.JSONEq(t, `{"network-instances":["blue"]}`, string(rawBucket2))

	// Duplicate bucket sends nothing.
	require.NoError(t, s.ActivateRouting(ctx, bgpProc, []string{"default", "red"}))
	assert.Empty(t, bgpRx)

	// Partially overlapping bucket activates ONLY the unclaimed instance ("green").
	require.NoError(t, s.ActivateRouting(ctx, bgpProc, []string{"red", "green"}))
	rawBucket3 := <-bgpRx
	assert.JSONEq(t, `{"network-instances":["green"]}`, string(rawBucket3))
}
