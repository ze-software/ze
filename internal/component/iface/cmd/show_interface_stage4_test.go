package cmd

import (
	"encoding/json"
	"errors"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

type stage4StubBackend struct {
	iface.Backend
	ifs        []iface.InterfaceInfo
	routes     []iface.KernelRoute
	neighbors  []iface.NeighborInfo
	lookupResp map[string]any
}

func (b *stage4StubBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	return append([]iface.InterfaceInfo(nil), b.ifs...), nil
}

func (b *stage4StubBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	for i := range b.ifs {
		if b.ifs[i].Name == name {
			info := b.ifs[i]
			return &info, nil
		}
	}
	return nil, errors.New("interface not found: " + name)
}

func (b *stage4StubBackend) ListKernelRoutes(_ networkinstance.Ref, filterPrefix string, limit int) ([]iface.KernelRoute, error) {
	out := make([]iface.KernelRoute, 0, len(b.routes))
	for _, r := range b.routes {
		if filterPrefix != "" && filterPrefix != "default" && r.Destination != filterPrefix {
			continue
		}
		if filterPrefix == "default" && r.Destination != "0.0.0.0/0" && r.Destination != "::/0" && r.Destination != "default" {
			continue
		}
		out = append(out, r)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (b *stage4StubBackend) RouteLookup(_ networkinstance.Ref, _ netip.Addr) (map[string]any, error) {
	return b.lookupResp, nil
}

func (b *stage4StubBackend) ListNeighbors(family int) ([]iface.NeighborInfo, error) {
	out := make([]iface.NeighborInfo, 0, len(b.neighbors))
	for _, n := range b.neighbors {
		switch family {
		case iface.NeighborFamilyIPv4:
			if n.Family != "ipv4" {
				continue
			}
		case iface.NeighborFamilyIPv6:
			if n.Family != "ipv6" {
				continue
			}
		}
		out = append(out, n)
	}
	return out, nil
}

func (b *stage4StubBackend) Close() error { return nil }

var (
	stage4BackendOnce sync.Once
	stage4BackendStub *stage4StubBackend
)

func installStage4StubBackend(t *testing.T, stub *stage4StubBackend) {
	t.Helper()
	const name = "iface-stage4-contract-test"
	stage4BackendStub = stub
	stage4BackendOnce.Do(func() {
		if err := iface.RegisterBackend(name, func() (iface.Backend, error) {
			return stage4BackendStub, nil
		}); err != nil {
			panic("BUG: register stage4 stub backend: " + err.Error())
		}
	})
	prev := iface.ActiveBackendName()
	require.NoError(t, iface.LoadBackend(name))
	t.Cleanup(func() {
		if prev == "" {
			assert.NoError(t, iface.CloseBackend())
			return
		}
		assert.NoError(t, iface.LoadBackend(prev))
	})
}

func stage4SampleBackend() *stage4StubBackend {
	return &stage4StubBackend{
		ifs: []iface.InterfaceInfo{
			{
				Name:  "eth0",
				Index: 2,
				Type:  "ethernet",
				State: iface.LinkStateUp,
				MTU:   1500,
				MAC:   "02:00:00:00:00:01",
				Alias: "ze:owned:container",
				Addresses: []iface.AddrInfo{
					{Address: "192.0.2.1", PrefixLength: 24, Family: "ipv4"},
				},
				Stats: &iface.InterfaceStats{
					RxPackets: 100,
					TxPackets: 200,
					RxErrors:  3,
					TxDropped: 1,
				},
			},
			{
				Name:  "br0",
				Index: 3,
				Type:  "bridge",
				State: iface.LinkStateDown,
				MTU:   1500,
				MAC:   "02:00:00:00:00:02",
				Addresses: []iface.AddrInfo{
					{Address: "198.51.100.1", PrefixLength: 24, Family: "ipv4"},
				},
				Stats: &iface.InterfaceStats{
					RxPackets: 50,
					TxPackets: 40,
				},
			},
		},
		routes: []iface.KernelRoute{
			{Destination: "0.0.0.0/0", NextHop: "192.0.2.254", Device: "eth0", Protocol: "ze-static", Metric: 10, Family: "ipv4"},
			{Destination: "10.0.0.0/8", NextHop: "192.0.2.2", Device: "eth0", Protocol: "bgp", Metric: 20, Family: "ipv4"},
			{Destination: "198.51.100.0/24", NextHop: "192.0.2.3", Device: "eth0", Protocol: "ze-fib", Metric: 30, Family: "ipv4"},
		},
		neighbors: []iface.NeighborInfo{
			{Address: "192.0.2.2", MAC: "02:00:00:00:00:10", Device: "eth0", Family: "ipv4", State: "reachable"},
			{Address: "2001:db8::2", MAC: "02:00:00:00:00:11", Device: "eth0", Family: "ipv6", State: "stale"},
		},
		lookupResp: map[string]any{
			"destination": "10.1.2.3",
			"prefix":      "10.0.0.0/8",
			"next-hop":    "192.0.2.2",
			"interface":   "eth0",
			"protocol":    "bgp",
			"metric":      20,
			"table":       254,
		},
	}
}

func marshalRespJSON(t *testing.T, resp *plugin.Response) []byte {
	t.Helper()
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusDone, resp.Status, "unexpected error response: %s", resp.Error)
	raw, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	return raw
}

// TestIfaceStage4DisplayGates verifies Gate 1 (M1/M2 display metadata) and
// Gate 3 (N1 pipe naming) across every surviving iface display command, and
// verifies child boundaries keep parent pipes from leaking to subcommands.
func TestIfaceStage4DisplayGates(t *testing.T) {
	commands := []string{
		cmdShowInterface,
		cmdShowInterfaceScan,
		cmdShowInterfaceRate,
		cmdMonitorInterfaceRate,
		cmdShowInterfacePPPoEClient,
		cmdShowInterfaceDelegatedPrefix,
		cmdShowRoute,
		cmdShowRouteLookup,
		cmdShowNeighbor,
		cmdShowArp,
	}

	metaEntries := make([]grammar.DisplayMetadataEntry, 0, len(commands))
	pipeEntries := make([]grammar.PipeNamingEntry, 0, len(commands))
	for _, cmdPath := range commands {
		decl := command.DeclaredForCommand(cmdPath)
		metaEntries = append(metaEntries, grammar.DisplayMetadataEntry{
			Command:          cmdPath,
			PipeLayerReached: true,
			ShapeDeclared:    decl.ShapeDeclared,
			Shape:            decl.Shape,
			ColumnOrders:     len(decl.Columns),
		})
		pipeEntries = append(pipeEntries, grammar.PipeNamingEntry{
			Command:    cmdPath,
			Operations: command.PipeFiltersForCommand(cmdPath),
		})
	}

	assert.Empty(t, grammar.CheckDisplayMetadata(metaEntries), "every surviving iface display command must pass Gate 1 M1/M2")
	assert.Empty(t, grammar.CheckPipeNaming(pipeEntries), "every surviving iface display command must pass Gate 3 N1")

	// Child boundaries isolate subcommands from parent pipe declarations.
	assert.Empty(t, command.PipeFiltersForCommand(cmdShowInterfaceScan))
	assert.Empty(t, command.PipeFiltersForCommand(cmdShowInterfacePPPoEClient))
	assert.Empty(t, command.PipeFiltersForCommand(cmdShowInterfaceDelegatedPrefix))
	assert.Empty(t, command.PipeFiltersForCommand(cmdShowRouteLookup))
	assert.Empty(t, command.PipeFiltersForCommand(cmdShowArp))

	ratePipes := command.PipeFiltersForCommand(cmdShowInterfaceRate)
	require.Len(t, ratePipes, 1)
	assert.Equal(t, pipeOpLimit, ratePipes[0].Name)
	assert.Equal(t, []string{fieldName}, ratePipes[0].Keys)

	// Retired wire methods must be absent from the builtin RPC table.
	for _, rpc := range plugindispatch.AllBuiltinRPCs() {
		switch rpc.WireMethod {
		case "ze-iface:show-interface-brief",
			"ze-iface:show-interface-errors",
			"ze-iface:show-interface-counters":
			t.Errorf("retired wire method %q must not remain registered", rpc.WireMethod)
		}
	}
}

// TestIfaceStage4PayloadContracts verifies Gate 4 (CheckCommandPayloadContract)
// on realistic live payloads for every surviving iface display command.
func TestIfaceStage4PayloadContracts(t *testing.T) {
	installStage4StubBackend(t, stage4SampleBackend())

	// show interface (bare, limit name, limit type, extensive, recursive).
	for _, tc := range []struct {
		name string
		ops  []command.PipeOperation
	}{
		{name: "bare"},
		{name: "limit-name", ops: []command.PipeOperation{{Name: pipeOpLimit, Args: []string{fieldName, "eth0"}}}},
		{name: "limit-type", ops: []command.PipeOperation{{Name: pipeOpLimit, Args: []string{limitKeyType, "ethernet"}}}},
		{name: "extensive", ops: []command.PipeOperation{{Name: pipeOpExtensive}}},
		{name: "recursive", ops: []command.PipeOperation{{Name: pipeOpRecursive}}},
	} {
		t.Run("show-interface/"+tc.name, func(t *testing.T) {
			resp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations(tc.ops))
			require.NoError(t, err)
			commandtest.AssertCommandPayloadContract(t, cmdShowInterface, marshalRespJSON(t, resp))
		})
	}

	// show interface scan.
	scanResp, err := handleShowInterfaceScan(nil, commandtest.Args())
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowInterfaceScan, marshalRespJSON(t, scanResp))

	// show interface rate & monitor interface rate.
	sampleRates := []iface.InterfaceRate{
		{Name: "eth0", RxBps: 1000, TxBps: 2000, RxPps: 10, TxPps: 20},
	}
	standInPlugin(t, func(_ string, args []string) *plugin.Response {
		if len(args) == 1 {
			return &plugin.Response{Status: plugin.StatusDone, Data: rawJSON(t, sampleRates[0])}
		}
		return &plugin.Response{Status: plugin.StatusDone, Data: rawJSON(t, sampleRates)}
	})
	rateResp, err := handleShowInterfaceRateCmd(&plugindispatch.CommandContext{}, commandtest.Args())
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowInterfaceRate, marshalRespJSON(t, rateResp))

	rateOneResp, err := handleShowInterfaceRateCmd(&plugindispatch.CommandContext{}, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{fieldName, "eth0"}},
	}))
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowInterfaceRate, marshalRespJSON(t, rateOneResp))

	monResp, err := handleMonitorInterfaceRate(&plugindispatch.CommandContext{}, commandtest.Args())
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdMonitorInterfaceRate, marshalRespJSON(t, monResp))

	// show interface pppoe-client.
	savedPPPoE := forwardPPPoEClients
	t.Cleanup(func() { forwardPPPoEClients = savedPPPoE })
	samplePPPoE := []iface.PPPoEClientStatus{
		{
			Name:              "pppoe0",
			State:             "up",
			SourceInterface:   "eth0",
			PPPInterface:      "ppp0",
			SessionID:         42,
			LocalIP:           netip.MustParseAddr("192.0.2.2"),
			PeerIP:            netip.MustParseAddr("192.0.2.1"),
			Uptime:            "5m0s",
			DNSServers:        []string{"192.0.2.53"},
			DelegatedPrefixes: []iface.DelegatedPrefixStatus{},
		},
	}
	forwardPPPoEClients = func(_ *plugindispatch.CommandContext) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone, Data: rawJSON(t, samplePPPoE)}, nil
	}
	pppoeResp, err := handleShowInterfacePPPoEClient(&plugindispatch.CommandContext{}, commandtest.Args())
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowInterfacePPPoEClient, marshalRespJSON(t, pppoeResp))

	// show interface delegated-prefix.
	valid, preferred := uint32(3000), uint32(1200)
	sampleDP := []iface.DelegatedUnitStatus{
		{
			Interface:         "lan0",
			Unit:              "0",
			Source:            "pppoe0",
			SubnetID:          1,
			State:             "installed",
			Device:            "lan0",
			Address:           netip.MustParsePrefix("2001:db8:aa00:1::1/64"),
			Prefix:            netip.MustParsePrefix("2001:db8:aa00:1::/64"),
			Delegated:         netip.MustParsePrefix("2001:db8:aa00::/56"),
			ValidLifetime:     &valid,
			PreferredLifetime: &preferred,
		},
	}
	standInDelegatedPrefixes(t, &plugin.Response{Status: plugin.StatusDone, Data: rawJSON(t, sampleDP)}, nil)
	dpResp, err := handleShowInterfaceDelegatedPrefix(&plugindispatch.CommandContext{}, commandtest.Args())
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowInterfaceDelegatedPrefix, marshalRespJSON(t, dpResp))

	// show route & show route lookup.
	routeResp, err := handleShowRoute(nil, commandtest.Args())
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowRoute, marshalRespJSON(t, routeResp))

	lookupResp, err := handleRouteLookup(nil, commandtest.Args("10.1.2.3"))
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowRouteLookup, marshalRespJSON(t, lookupResp))

	// show neighbor & show arp.
	neighResp, err := handleShowNeighbor(nil, commandtest.Args())
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowNeighbor, marshalRespJSON(t, neighResp))

	arpResp, err := handleShowArp(nil, commandtest.Args())
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowArp, marshalRespJSON(t, arpResp))
}

// TestIfaceStage4PipeComposition verifies server-side pipe view and filter
// composition on `show interface`, `show route`, and `show neighbor`.
func TestIfaceStage4PipeComposition(t *testing.T) {
	installStage4StubBackend(t, stage4SampleBackend())

	// Bare `show interface` omits nested stats while preserving alias (`ze:owned:container`).
	bareResp, err := handleShowInterface(nil, commandtest.Args())
	require.NoError(t, err)
	bareMap, ok := bareResp.Data.(plugin.Map)
	require.True(t, ok)
	bareIfaces, ok := bareMap[fieldInterfaces].([]iface.InterfaceInfo)
	require.True(t, ok)
	require.Len(t, bareIfaces, 2)
	assert.Nil(t, bareIfaces[0].Stats, "bare show interface must omit nested stats")
	assert.Equal(t, "ze:owned:container", bareIfaces[0].Alias, "bare show interface must keep alias visible")

	// `| extensive` and `| recursive` retain nested stats.
	for _, op := range []string{pipeOpExtensive, pipeOpRecursive} {
		expResp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: op}}))
		require.NoError(t, err)
		expMap, ok := expResp.Data.(plugin.Map)
		require.True(t, ok)
		expIfaces, ok := expMap[fieldInterfaces].([]iface.InterfaceInfo)
		require.True(t, ok)
		require.Len(t, expIfaces, 2)
		require.NotNil(t, expIfaces[0].Stats, "| %s must include stats", op)
		assert.Equal(t, uint64(100), expIfaces[0].Stats.RxPackets)
	}

	// `| summary` composes with `| limit name` and keeps compact rows without stats/index.
	sumResp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{fieldName, "eth0"}},
		{Name: pipeOpSummary},
	}))
	require.NoError(t, err)
	sumMap, ok := sumResp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 1, sumMap[fieldCount])
	sumRows, ok := sumMap[fieldInterfaces].([]map[string]any)
	require.True(t, ok)
	require.Len(t, sumRows, 1)
	assert.Equal(t, "eth0", sumRows[0][fieldName])
	assert.NotContains(t, sumRows[0], "stats")
	assert.NotContains(t, sumRows[0], fieldIndex)

	// `| status` reports total/up/down counts.
	statusResp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpStatus}}))
	require.NoError(t, err)
	statusMap, ok := statusResp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 2, statusMap["total"])
	assert.Equal(t, 1, statusMap["up"])
	assert.Equal(t, 1, statusMap["down"])

	// `| errors` reports only interfaces with non-zero errors or drops.
	errResp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpErrors}}))
	require.NoError(t, err)
	errMap, ok := errResp.Data.(plugin.Map)
	require.True(t, ok)
	errRows, ok := errMap[fieldInterfaces].([]map[string]any)
	require.True(t, ok)
	require.Len(t, errRows, 1)
	assert.Equal(t, "eth0", errRows[0][fieldName])
	assert.Equal(t, uint64(3), errRows[0]["rx-errors"])

	// Combining mutually exclusive view pipes is refused.
	conflictResp, err := handleShowInterface(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpSummary},
		{Name: pipeOpErrors},
	}))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, conflictResp.Status)

	// `show route | limit prefix` + `| first`.
	routePrefixResp, err := handleShowRoute(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPrefix, "10.0.0.0/8"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, routePrefixResp.Status)
	routePrefixMap, ok := routePrefixResp.Data.(plugin.Map)
	require.True(t, ok)
	prefixRoutes, ok := routePrefixMap["routes"].([]iface.KernelRoute)
	require.True(t, ok)
	require.Len(t, prefixRoutes, 1)
	assert.Equal(t, "10.0.0.0/8", prefixRoutes[0].Destination)

	routeFirstResp, err := handleShowRoute(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpFirst, Args: []string{"1"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, routeFirstResp.Status)
	routeFirstMap, ok := routeFirstResp.Data.(plugin.Map)
	require.True(t, ok)
	firstRoutes, ok := routeFirstMap["routes"].([]iface.KernelRoute)
	require.True(t, ok)
	require.Len(t, firstRoutes, 1)
	assert.Equal(t, true, routeFirstMap["truncated"])
	assert.Equal(t, 1, routeFirstMap["limit"])

	// `show neighbor | limit family ipv6` narrows to IPv6 only.
	v6Resp, err := handleShowNeighbor(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyFamily, "ipv6"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, v6Resp.Status)
	v6Map, ok := v6Resp.Data.(plugin.Map)
	require.True(t, ok)
	v6Rows, ok := v6Map["neighbors"].([]iface.NeighborInfo)
	require.True(t, ok)
	require.Len(t, v6Rows, 1)
	assert.Equal(t, "ipv6", v6Rows[0].Family)
}
