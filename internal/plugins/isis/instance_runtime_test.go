// Design: docs/architecture/isis/isis-4-component-config.md -- multi-VRF IS-IS runtime, Loc-RIB/forked route install, redistribution, vrffollow, and report scoping.
// Related: instance.go -- vrfISIS container, isisRuntime, and vrffollow wiring.
// Related: register.go -- runISISPluginWithOptions lifecycle and multi-VRF ConfigTx.
// Related: events.go -- R-6 report subject and fix command scoping.

package isis

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginmanager "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/internal/core/locatororigin"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	isisredistribute "github.com/ze-software/ze/internal/plugins/isis/redistribute"
	isisredistevents "github.com/ze-software/ze/internal/plugins/isis/redistribute/events"
	"github.com/ze-software/ze/internal/plugins/isis/spf"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	phase3RedTable  uint32 = 1001
	phase3BlueTable uint32 = 1002
	phase3SharedNET        = "49.0001.0000.0000.0001.00"
)

// multiVRFTestBus is a synchronous ze.EventBus recording every emitted event
// (deep-copying pooled RouteChangeBatch payloads before ReleaseBatch runs) and
// dispatching to registered subscribers.
type multiVRFTestBus struct {
	mu      sync.Mutex
	subs    map[string][]func(any)
	batches []recordedRedistBatch
	bgpls   []linkstateevents.Snapshot
}

type recordedRedistBatch struct {
	protocol redistevents.ProtocolID
	afi      uint16
	replayID uint64
	entries  []redistevents.RouteChangeEntry
}

func newMultiVRFTestBus() *multiVRFTestBus {
	return &multiVRFTestBus{subs: make(map[string][]func(any))}
}

func (b *multiVRFTestBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	if rb, ok := payload.(*redistevents.RouteChangeBatch); ok {
		b.batches = append(b.batches, recordedRedistBatch{
			protocol: rb.Protocol,
			afi:      rb.AFI,
			replayID: rb.ReplayID,
			entries:  slices.Clone(rb.Entries),
		})
	}
	if snap, ok := payload.(*linkstateevents.Snapshot); ok {
		cp := *snap
		cp.Nodes = slices.Clone(snap.Nodes)
		cp.Prefixes = slices.Clone(snap.Prefixes)
		cp.Links = slices.Clone(snap.Links)
		b.bgpls = append(b.bgpls, cp)
	}
	handlers := slices.Clone(b.subs[namespace+"/"+eventType])
	b.mu.Unlock()
	for _, h := range handlers {
		if h != nil {
			h(payload)
		}
	}
	return len(handlers), nil
}

func (b *multiVRFTestBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := namespace + "/" + eventType
	b.subs[key] = append(b.subs[key], handler)
	idx := len(b.subs[key]) - 1
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.subs[key][idx] = nil
	}
}

func (b *multiVRFTestBus) redistBatches() []recordedRedistBatch {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.batches)
}

func (b *multiVRFTestBus) bgplsSnapshots() []linkstateevents.Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.bgpls)
}

// multiVRFHarness runs the real multi-VRF IS-IS plugin over a bridged pipe
// with injectable per-instance backends, EventBus, vrffollow Links reader, and
// captured EmitEvent RPCs.
type multiVRFHarness struct {
	rt      *isisRuntime
	call    func(method string, input any) error
	bus     *multiVRFTestBus
	backend func(instance string) *countingBackend

	eventsMu      sync.Mutex
	emittedEvents []rpc.EmitEventInput
}

type multiVRFHarnessConfig struct {
	sections []rpc.ConfigSection
	bus      *multiVRFTestBus
	links    func() (map[string]int, error)
	clk      clock.Clock
	tables   *locrib.TableSet
}

func startMultiVRFHarness(t *testing.T, hcfg multiVRFHarnessConfig) *multiVRFHarness {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)

	prevRoute := routeInstallPtr.Load()
	prevBus := eventBusPtr.Load()
	prevConsumers := snapshotConsumersForTest(ni.DefaultTableID, phase3RedTable, phase3BlueTable)

	bus := hcfg.bus
	if bus == nil {
		bus = newMultiVRFTestBus()
	}
	setEventBus(bus)

	var backendsMu sync.Mutex
	backends := make(map[string]*countingBackend)
	backendFor := func(instance string) *countingBackend {
		if !isNamedInstanceName(instance) {
			instance = ni.DefaultName
		}
		backendsMu.Lock()
		defer backendsMu.Unlock()
		b := backends[instance]
		if b == nil {
			b = &countingBackend{}
			backends[instance] = b
		}
		return b
	}

	h := &multiVRFHarness{
		bus:     bus,
		backend: backendFor,
	}

	pluginEnd, engineEnd := net.Pipe()
	control := &isisRollbackEngine{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)), seen: make(chan string, 64)}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		control.serve(ctx)
	}()

	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodStateIncrement:
			return json.Marshal(rpc.StateOutput{Status: rpc.StateOK, Value: 1})
		case rpc.MethodStateGet:
			return json.Marshal(rpc.StateOutput{Status: rpc.StateAbsent})
		case rpc.MethodEmitEvent:
			var in rpc.EmitEventInput
			if err := json.Unmarshal(params, &in); err == nil {
				h.eventsMu.Lock()
				h.emittedEvents = append(h.emittedEvents, in)
				h.eventsMu.Unlock()
			}
			return json.RawMessage(`{}`), nil
		default:
			return json.RawMessage(`{}`), nil
		}
	})

	p := sdk.NewWithConn(componentName, rpc.NewBridgedConn(pluginEnd, bridge))
	rtCh := make(chan *isisRuntime, 1)
	tables := hcfg.tables
	if tables == nil {
		tables = locrib.NewTableSet()
	}

	pluginDone := make(chan struct{})
	go func() {
		defer close(pluginDone)
		runISISPluginWithOptions(ctx, p, isisRuntimeOptions{
			buildEngine: func(instance string, table uint32) (*engine, error) {
				return newEngineForTableSet(transport.New(backendFor(instance)), instance, table, tables)
			},
			clock: hcfg.clk,
			links: hcfg.links,
			onRuntime: func(rt *isisRuntime) {
				rtCh <- rt
			},
		})
	}()

	t.Cleanup(func() {
		cancel()
		bridge.CloseCallbacks()
		_ = p.Close()
		_ = control.mux.Close()
		_ = engineEnd.Close()
		_ = pluginEnd.Close()
		for _, done := range []<-chan struct{}{serveDone, pluginDone} {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("multi-VRF IS-IS harness worker did not exit")
			}
		}
		routeInstallPtr.Store(prevRoute)
		eventBusPtr.Store(prevBus)
		restoreConsumersForTest(prevConsumers, ni.DefaultTableID, phase3RedTable, phase3BlueTable)
	})

	control.waitFor(t, ctx, rpc.MethodDeclareRegistration)
	control.callback(t, ctx, "ze-plugin-callback:configure", rpc.ConfigureInput{Sections: hcfg.sections})
	control.waitFor(t, ctx, "ze-plugin-engine:declare-capabilities")
	control.callback(t, ctx, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{})
	control.waitFor(t, ctx, "ze-plugin-engine:ready")

	call := func(method string, input any) error {
		params, err := json.Marshal(input)
		if err != nil {
			return err
		}
		raw, err := bridge.SendCallback(ctx, method, params)
		if err != nil {
			return err
		}
		if len(raw) == 0 {
			return nil
		}
		var out struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return err
		}
		if out.Status == rpc.StatusError {
			return errors.New(out.Error)
		}
		return nil
	}
	h.call = call

	require.NoError(t, call(rpc.MethodRoutingActivate, struct{}{}))
	require.NoError(t, call("ze-plugin-callback:config-rollback", map[string]string{"transaction-id": "startup-barrier"}))

	select {
	case h.rt = <-rtCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for isisRuntime initialization")
	}
	return h
}

func (h *multiVRFHarness) emitted() []rpc.EmitEventInput {
	h.eventsMu.Lock()
	defer h.eventsMu.Unlock()
	return slices.Clone(h.emittedEvents)
}

func snapshotConsumersForTest(tables ...uint32) map[uint32]configredist.RedistConsumer {
	saved := make(map[uint32]configredist.RedistConsumer, len(tables))
	for _, table := range tables {
		if c, ok := configredist.LookupConsumer(table, isisredistribute.ConsumerName); ok {
			saved[table] = c
		}
	}
	return saved
}

func restoreConsumersForTest(saved map[uint32]configredist.RedistConsumer, tables ...uint32) {
	for _, table := range tables {
		if c, ok := configredist.LookupConsumer(table, isisredistribute.ConsumerName); ok {
			configredist.UnregisterConsumer(table, c)
		}
		if prev, ok := saved[table]; ok {
			configredist.ReregisterConsumer(table, prev)
		}
	}
}

func defaultSection(data string) rpc.ConfigSection {
	return rpc.ConfigSection{Root: configRoot, Data: data}
}

func redSection(ifaces []string, data string) rpc.ConfigSection {
	return rpc.ConfigSection{
		Root:            instanceRoot,
		NetworkInstance: "red",
		Table:           phase3RedTable,
		Interfaces:      ifaces,
		Data:            data,
	}
}

func defaultDiffSection(data string) rpc.ConfigDiffSection {
	return rpc.ConfigDiffSection{Root: configRoot, Changed: data}
}

func redDiffSection(ifaces []string, data string) rpc.ConfigDiffSection {
	return rpc.ConfigDiffSection{
		Root:            instanceRoot,
		NetworkInstance: "red",
		Table:           phase3RedTable,
		Interfaces:      ifaces,
		Changed:         data,
	}
}

func policySection(data string) rpc.ConfigSection {
	return rpc.ConfigSection{Root: policy.RootName, Data: data}
}

func policyDiffSection(data string) rpc.ConfigDiffSection {
	return rpc.ConfigDiffSection{Root: policy.RootName, Changed: data}
}

func receivePeerL2LSP(t *testing.T, eng *engine, sys types.SystemID, tlvs ...packet.TLV) {
	t.Helper()
	lsp := packet.LSP{
		PDUType:           packet.PDUTypeL2LSP,
		RemainingLifetime: 1200,
		LSPID:             types.NewLSPID(types.NewSourceID(sys, 0), 0),
		SequenceNumber:    1,
		TypeBlock:         0x03,
		TLVs:              tlvs,
	}
	raw := make([]byte, lsp.EncodedLen())
	lsp.WriteTo(raw, 0)
	decoded, err := packet.DecodePDU(raw)
	require.NoError(t, err, "decoding built peer LSP failed")
	defer packet.ReleaseTLVs(decoded.LSP.TLVs)
	res := eng.lsdb.Receive(lsdb.Level2, decoded.LSP, raw, false)
	require.True(t, res.Stored, "peer LSP not stored: %+v", res)
}

// buildDualStackP2PHello builds a legacy P2P IIH carrying both IPv4 (TLV 132)
// and IPv6 link-local (TLV 232) addresses so dual-stack SPF resolves both AFIs.
func buildDualStackP2PHello(t *testing.T, sys types.SystemID, area types.AreaID, ipv4, ipv6LL netip.Addr) []byte {
	t.Helper()
	var areaScratch [13]byte
	an := area.WriteTo(areaScratch[:], 0)
	areaVal := append([]byte{byte(an)}, areaScratch[:an]...)

	hello := &packet.P2PHello{
		CircuitType:    packet.CircuitL1L2,
		SystemID:       sys,
		HoldingTime:    30,
		LocalCircuitID: 1,
		TLVs: []packet.TLV{
			{Type: packet.TLVAreaAddresses, Value: areaVal},
			{Type: packet.TLVProtocolsSupported, Value: []byte{packet.NLPIDIPv4, packet.NLPIDIPv6}},
			testTLV132(ipv4),
			testTLV232(ipv6LL),
		},
	}
	buf := make([]byte, hello.EncodedLen())
	n := hello.WriteTo(buf, 0)
	require.Greater(t, n, 0)
	return buf[:n]
}

// encodeWideReachTLV encodes a single TLV 22 Extended IS Reachability entry.
func encodeWideReachTLV(t *testing.T, neighbor types.SourceID, metric uint32) packet.TLV {
	t.Helper()
	m, err := types.NewMetric(metric)
	require.NoError(t, err)
	val := make([]byte, types.SourceIDLen+types.MetricLen+1)
	off := neighbor.WriteTo(val, 0)
	m.WriteTo(val, off)
	return packet.TLV{Type: packet.TLVExtendedISReach, Value: val}
}

// encodeExtIPv4ReachTLV encodes a single TLV 135 Extended IP Reachability entry.
func encodeExtIPv4ReachTLV(prefix netip.Prefix) packet.TLV {
	return testTLV135(testTLV135Entry(prefix, false))
}

// encodeIPv6ReachTLV encodes a single TLV 236 IPv6 Reachability entry.
func encodeIPv6ReachTLV(prefix netip.Prefix) packet.TLV {
	return testTLV236(testTLV236Entry(prefix, false))
}

func ownL2LSPPrefixesV4(t *testing.T, eng *engine) map[netip.Prefix]uint32 {
	t.Helper()
	eng.mu.Lock()
	sysID := eng.cfg.SystemID
	eng.mu.Unlock()
	entry := eng.lsdb.Lookup(lsdb.Level2, types.NewLSPID(types.NewSourceID(sysID, 0), 0))
	require.NotNil(t, entry, "own LSP missing at L2")
	lsp, err := entry.Decode()
	require.NoError(t, err)
	defer packet.ReleaseTLVs(lsp.TLVs)

	out := make(map[netip.Prefix]uint32)
	for _, tlv := range lsp.TLVs {
		if tlv.Type != packet.TLVExtendedIPReach {
			continue
		}
		reach, err := packet.DecodeExtendedIPReachTLV(tlv.Value)
		require.NoError(t, err)
		for _, e := range reach.Entries {
			out[e.Prefix.Masked()] = e.Metric.Value()
		}
	}
	return out
}

func ownL2LSPPrefixesV6(t *testing.T, eng *engine) map[netip.Prefix]packet.IPv6ReachEntry {
	t.Helper()
	eng.mu.Lock()
	sysID := eng.cfg.SystemID
	eng.mu.Unlock()
	entry := eng.lsdb.Lookup(lsdb.Level2, types.NewLSPID(types.NewSourceID(sysID, 0), 0))
	require.NotNil(t, entry, "own LSP missing at L2")
	lsp, err := entry.Decode()
	require.NoError(t, err)
	defer packet.ReleaseTLVs(lsp.TLVs)

	out := make(map[netip.Prefix]packet.IPv6ReachEntry)
	for _, tlv := range lsp.TLVs {
		if tlv.Type != packet.TLVIPv6Reachability {
			continue
		}
		reach, err := packet.DecodeIPv6ReachabilityTLV(tlv.Value)
		require.NoError(t, err)
		for _, e := range reach.Entries {
			out[e.Prefix.Masked()] = e
		}
	}
	return out
}

// TestISISInstanceSameSystemIDAllowed proves default and named instances run
// concurrently inside one plugin process with the identical System ID and
// isolated LSDBs, that named-only IS-IS runs without a top-level `isis` block,
// and that OnDrain fans out across all active instances concurrently.
//
// VALIDATES: spec-vrf-4g AC-1 / AC-24 -- default and red run concurrently with
// the identical System ID (`0000.0000.0001`), separate transports/circuits,
// isolated LSDBs, named-only startup without top-level `isis`, and concurrent
// multi-VRF OnDrain.
// PREVENTS: System ID collisions across VRFs, shared LSDB leakage, or named-
// instance IS-IS failing when no top-level `isis` block exists.
func TestISISInstanceSameSystemIDAllowed(t *testing.T) {
	t.Run("default and red share identical System ID with isolated LSDBs", func(t *testing.T) {
		useOnLinkBackend(t)
		defaultData := `{"isis":{"net":"` + phase3SharedNET + `","level":"l2","drain-on-shutdown":"1","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","hello-interval":"3600"}}}}}`
		redData := `{"network":{"instance":{"red":{"isis":{"net":"` + phase3SharedNET + `","level":"l2","drain-on-shutdown":"1","interfaces":{"interface":{"eth1":{"circuit-type":"point-to-point","hello-interval":"3600"}}}}}}}}`

		h := startMultiVRFHarness(t, multiVRFHarnessConfig{
			sections: []rpc.ConfigSection{
				defaultSection(defaultData),
				redSection([]string{"eth1"}, redData),
			},
			links: func() (map[string]int, error) { return map[string]int{"red": 7}, nil },
		})

		defVRF := h.rt.instance(ni.DefaultName)
		redVRF := h.rt.instance("red")
		require.NotNil(t, defVRF)
		require.NotNil(t, redVRF)
		assert.NotSame(t, defVRF.eng, redVRF.eng)
		assert.Equal(t, defVRF.eng.cfg.SystemID, redVRF.eng.cfg.SystemID, "both VRFs must run the identical System ID")
		assert.Equal(t, 1, defVRF.eng.transport.OpenCircuitCount())
		assert.Equal(t, 1, redVRF.eng.transport.OpenCircuitCount())
		assert.True(t, defVRF.eng.transport.CircuitOpen("eth0"))
		assert.True(t, redVRF.eng.transport.CircuitOpen("eth1"))

		peerDefault := types.SystemID{0, 0, 0, 0, 0, 2}
		peerRed := types.SystemID{0, 0, 0, 0, 0, 3}
		receivePeerL2LSP(t, defVRF.eng, peerDefault, encodeExtIPv4ReachTLV(netip.MustParsePrefix("10.1.0.0/24")))
		receivePeerL2LSP(t, redVRF.eng, peerRed, encodeExtIPv4ReachTLV(netip.MustParsePrefix("10.2.0.0/24")))

		defPeerID := types.NewLSPID(types.NewSourceID(peerDefault, 0), 0)
		redPeerID := types.NewLSPID(types.NewSourceID(peerRed, 0), 0)
		assert.NotNil(t, defVRF.eng.lsdb.Lookup(lsdb.Level2, defPeerID), "default LSDB must hold peerDefault")
		assert.Nil(t, defVRF.eng.lsdb.Lookup(lsdb.Level2, redPeerID), "default LSDB must NOT hold red's peer")
		assert.NotNil(t, redVRF.eng.lsdb.Lookup(lsdb.Level2, redPeerID), "red LSDB must hold peerRed")
		assert.Nil(t, redVRF.eng.lsdb.Lookup(lsdb.Level2, defPeerID), "red LSDB must NOT hold default's peer")

		// Concurrent multi-VRF OnDrain: deadline already passed so drain floods
		// immediately without sleeping, setting draining on both engines.
		err := h.call(rpc.MethodDrain, rpc.DrainInput{
			Kind:     rpc.DrainKindStop,
			Deadline: time.Now().Add(-time.Second),
		})
		require.NoError(t, err)
		assert.True(t, defVRF.eng.draining.Load(), "default engine must enter drain")
		assert.True(t, redVRF.eng.draining.Load(), "red engine must enter drain concurrently")
	})

	t.Run("named-instance IS-IS starts with no top-level isis block", func(t *testing.T) {
		useOnLinkBackend(t)
		redData := `{"network":{"instance":{"red":{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth1":{"circuit-type":"point-to-point","hello-interval":"3600"}}}}}}}}`

		h := startMultiVRFHarness(t, multiVRFHarnessConfig{
			sections: []rpc.ConfigSection{
				redSection([]string{"eth1"}, redData),
			},
			links: func() (map[string]int, error) { return map[string]int{"red": 7}, nil },
		})

		_, hasDefault := h.rt.defaultEngine()
		assert.False(t, hasDefault, "no top-level isis block means no default engine")
		redVRF := h.rt.instance("red")
		require.NotNil(t, redVRF, "named instance red must start cleanly without top-level isis")
		assert.True(t, redVRF.eng.transport.CircuitOpen("eth1"))
		_, defaultConsumerExists := configredist.LookupConsumer(ni.DefaultTableID, isisredistribute.ConsumerName)
		assert.False(t, defaultConsumerExists, "no default redistribution consumer when top-level isis is absent")
		_, redConsumerExists := configredist.LookupConsumer(phase3RedTable, isisredistribute.ConsumerName)
		assert.True(t, redConsumerExists, "red redistribution consumer must register on table 1001")
	})
}

// recordingRouteInstallClient implements routeinstall.Client to capture every
// forked route-install and route-remove RPC batch.
type recordingRouteInstallClient struct {
	mu       sync.Mutex
	installs []rpc.RouteInstallEntry
	removes  []rpc.RouteRemoveEntry
}

var _ routeinstall.Client = (*recordingRouteInstallClient)(nil)

func (c *recordingRouteInstallClient) RouteInstall(_ context.Context, routes []rpc.RouteInstallEntry) (uint32, error) {
	c.mu.Lock()
	c.installs = append(c.installs, routes...)
	c.mu.Unlock()
	return uint32(len(routes)), nil
}

func (c *recordingRouteInstallClient) RouteRemove(_ context.Context, routes []rpc.RouteRemoveEntry) (uint32, error) {
	c.mu.Lock()
	c.removes = append(c.removes, routes...)
	c.mu.Unlock()
	return uint32(len(routes)), nil
}

func (c *recordingRouteInstallClient) Close() error { return nil }

func (c *recordingRouteInstallClient) snapshot() ([]rpc.RouteInstallEntry, []rpc.RouteRemoveEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.installs), slices.Clone(c.removes)
}

// setupDualStackPeerEngine configures eng with a point-to-point IPv4+IPv6
// adjacency and a peer LSP advertising both prefixV4 and prefixV6.
func setupDualStackPeerEngine(
	t *testing.T,
	eng *engine,
	ifName string,
	peerSys types.SystemID,
	peerV4, peerV6LL netip.Addr,
	prefixV4, prefixV6 netip.Prefix,
) {
	t.Helper()
	rawCfg := `{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"` + ifName + `":{"circuit-type":"point-to-point","hello-interval":"3600","metric":"10","address-family":["ipv6-unicast"]}}}}}`
	cfg, err := parseISISConfig(sec(rawCfg))
	require.NoError(t, err)
	eng.setConfig(cfg)
	require.NoError(t, eng.openCircuits())

	eng.circuitsMu.RLock()
	c := eng.circuitByName[ifName]
	eng.circuitsMu.RUnlock()
	require.NotNil(t, c, "circuit %s not built", ifName)

	tr := c.Receive(adjacency.SNPA{}, buildDualStackP2PHello(t, peerSys, cfg.NETs[0].AreaID(), peerV4, peerV6LL))
	require.True(t, tr.SessionUp, "dual-stack P2P adjacency did not come Up")

	// Inject reciprocal peer LSP linking back to our System ID and advertising both prefixes.
	receivePeerL2LSP(t, eng, peerSys,
		encodeWideReachTLV(t, types.NewSourceID(cfg.SystemID, 0), 10),
		encodeExtIPv4ReachTLV(prefixV4),
		encodeIPv6ReachTLV(prefixV6),
	)
}

// TestISISInstanceSPFUsesOwnLocRIBAndForkedSink proves each VRF's SPF installs
// IPv4 and IPv6 routes strictly into its own Loc-RIB table in-process and over
// routeinstall.NewForTable(ctx, client, table) when forked.
//
// VALIDATES: spec-vrf-4g AC-1 / K-9 -- in-process engines write Table(254) vs
// Table(1001) for IPv4 & IPv6 with zero leakage, and forked engines emit
// RouteInstall/RouteRemove RPC entries stamped with TableID 254 vs 1001 for
// both AFI 1 and AFI 2.
// PREVENTS: named-instance SPF routes leaking into locrib.Default() or sending
// forked route-install RPCs stamped with table 254.
func TestISISInstanceSPFUsesOwnLocRIBAndForkedSink(t *testing.T) {
	v4Prefix := netip.MustParsePrefix("198.51.100.0/24")
	v6Prefix := netip.MustParsePrefix("2001:db8:50::/48")
	peerDef := types.SystemID{0, 0, 0, 0, 0, 2}
	peerRed := types.SystemID{0, 0, 0, 0, 0, 3}
	nhDefV4 := netip.MustParseAddr("192.0.2.2")
	nhRedV4 := netip.MustParseAddr("192.0.2.3")
	nhDefV6 := netip.MustParseAddr("fe80::2")
	nhRedV6 := netip.MustParseAddr("fe80::3")

	t.Run("in-process TableSet", func(t *testing.T) {
		tables := locrib.NewTableSet()
		defEng, err := newEngineForTableSet(transport.New(&fakeBackend{}), "", ni.DefaultTableID, tables)
		require.NoError(t, err)
		t.Cleanup(defEng.shutdown)
		redEng, err := newEngineForTableSet(transport.New(&fakeBackend{}), "red", phase3RedTable, tables)
		require.NoError(t, err)
		t.Cleanup(redEng.shutdown)

		setupDualStackPeerEngine(t, defEng, "eth0", peerDef, nhDefV4, nhDefV6, v4Prefix, v6Prefix)
		setupDualStackPeerEngine(t, redEng, "eth1", peerRed, nhRedV4, nhRedV6, v4Prefix, v6Prefix)

		defEng.spf.Run()
		redEng.spf.Run()

		mainRIB := tables.Main()
		redRIB, ok := tables.Lookup(phase3RedTable)
		require.True(t, ok, "table 1001 Loc-RIB must exist")

		defV4Best, hasDefV4 := mainRIB.Best(family.IPv4Unicast, v4Prefix)
		require.True(t, hasDefV4, "default table must hold IPv4 SPF route")
		assert.Equal(t, nhDefV4, defV4Best.NextHop)
		assert.Equal(t, "eth0", defV4Best.Interface)

		defV6Best, hasDefV6 := mainRIB.Best(family.IPv6Unicast, v6Prefix)
		require.True(t, hasDefV6, "default table must hold IPv6 SPF route")
		assert.Equal(t, nhDefV6, defV6Best.NextHop)
		assert.Equal(t, "eth0", defV6Best.Interface)

		redV4Best, hasRedV4 := redRIB.Best(family.IPv4Unicast, v4Prefix)
		require.True(t, hasRedV4, "table 1001 must hold red IPv4 SPF route")
		assert.Equal(t, nhRedV4, redV4Best.NextHop)
		assert.Equal(t, "eth1", redV4Best.Interface)

		redV6Best, hasRedV6 := redRIB.Best(family.IPv6Unicast, v6Prefix)
		require.True(t, hasRedV6, "table 1001 must hold red IPv6 SPF route")
		assert.Equal(t, nhRedV6, redV6Best.NextHop)
		assert.Equal(t, "eth1", redV6Best.Interface)

		// Shutting down red withdraws table 1001 routes while leaving table 254 intact.
		redEng.shutdown()
		_, hasRedV4 = redRIB.Best(family.IPv4Unicast, v4Prefix)
		_, hasRedV6 = redRIB.Best(family.IPv6Unicast, v6Prefix)
		assert.False(t, hasRedV4, "red IPv4 route must be withdrawn on shutdown")
		assert.False(t, hasRedV6, "red IPv6 route must be withdrawn on shutdown")
		_, hasDefV4 = mainRIB.Best(family.IPv4Unicast, v4Prefix)
		_, hasDefV6 = mainRIB.Best(family.IPv6Unicast, v6Prefix)
		assert.True(t, hasDefV4, "default IPv4 route must survive red shutdown")
		assert.True(t, hasDefV6, "default IPv6 route must survive red shutdown")
	})

	t.Run("forked routeinstall.NewForTable", func(t *testing.T) {
		prevRoute := routeInstallPtr.Load()
		t.Cleanup(func() { routeInstallPtr.Store(prevRoute) })

		recorder := &recordingRouteInstallClient{}
		runCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		setRouteInstallTarget(runCtx, recorder)

		defEng, err := newEngineForTableSet(transport.New(&fakeBackend{}), "", ni.DefaultTableID, nil)
		require.NoError(t, err)
		t.Cleanup(defEng.shutdown)
		redEng, err := newEngineForTableSet(transport.New(&fakeBackend{}), "red", phase3RedTable, nil)
		require.NoError(t, err)
		t.Cleanup(redEng.shutdown)

		setupDualStackPeerEngine(t, defEng, "eth0", peerDef, nhDefV4, nhDefV6, v4Prefix, v6Prefix)
		setupDualStackPeerEngine(t, redEng, "eth1", peerRed, nhRedV4, nhRedV6, v4Prefix, v6Prefix)

		defEng.spf.Run()
		redEng.spf.Run()

		installs, _ := recorder.snapshot()
		seen := make(map[[2]uint32]string)
		for _, e := range installs {
			seen[[2]uint32{e.TableID, uint32(e.AFI)}] = e.NextHop
		}
		assert.Equal(t, nhDefV4.String(), seen[[2]uint32{ni.DefaultTableID, uint32(family.AFIIPv4)}], "default IPv4 forked install must stamp table 254")
		assert.Equal(t, nhDefV6.String(), seen[[2]uint32{ni.DefaultTableID, uint32(family.AFIIPv6)}], "default IPv6 forked install must stamp table 254")
		assert.Equal(t, nhRedV4.String(), seen[[2]uint32{phase3RedTable, uint32(family.AFIIPv4)}], "red IPv4 forked install must stamp table 1001")
		assert.Equal(t, nhRedV6.String(), seen[[2]uint32{phase3RedTable, uint32(family.AFIIPv6)}], "red IPv6 forked install must stamp table 1001")

		// Shutting down red flushes RouteRemove stamped with table 1001 only.
		redEng.shutdown()
		_, removes := recorder.snapshot()
		removedTables := make(map[[2]uint32]bool)
		for _, r := range removes {
			removedTables[[2]uint32{r.TableID, uint32(r.AFI)}] = true
		}
		assert.True(t, removedTables[[2]uint32{phase3RedTable, uint32(family.AFIIPv4)}], "red IPv4 forked remove must stamp table 1001")
		assert.True(t, removedTables[[2]uint32{phase3RedTable, uint32(family.AFIIPv6)}], "red IPv6 forked remove must stamp table 1001")
		assert.False(t, removedTables[[2]uint32{ni.DefaultTableID, uint32(family.AFIIPv4)}], "red shutdown must not remove default IPv4 route")
		assert.False(t, removedTables[[2]uint32{ni.DefaultTableID, uint32(family.AFIIPv6)}], "red shutdown must not remove default IPv6 route")
	})
}

// TestISISInstanceRedistributionIsolation proves IS-IS redistribution sets
// InstanceRoutes: true, registers isolated per-table consumers, stamps Table:
// table on IPv4 and IPv6 Source deltas, and replays per-table routes cleanly.
//
// VALIDATES: spec-vrf-4g AC-2 / AC-21 / K-9 -- RouteSource.InstanceRoutes is
// true, default (254) and red (1001) get distinct consumers, overlapping
// IPv4/IPv6 routes stay isolated per VRF (with TLV 236 X-bit set), and IPv4/IPv6
// SPF producer batches and replays carry the owning table ID.
// PREVENTS: cross-VRF redistribution leakage or missing InstanceRoutes flag.
func TestISISInstanceRedistributionIsolation(t *testing.T) {
	isisredistribute.RegisterISISSources()
	srcDecl, ok := configredist.LookupSource(isisredistribute.ConsumerName)
	require.True(t, ok, "isis redistribute source must be registered")
	assert.True(t, srcDecl.InstanceRoutes, "isis redistribute source must set InstanceRoutes: true")

	useOnLinkBackend(t)
	defaultData := `{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","hello-interval":"3600","address-family":["ipv6-unicast"]}}}}}`
	redData := `{"network":{"instance":{"red":{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth1":{"circuit-type":"point-to-point","hello-interval":"3600","address-family":["ipv6-unicast"]}}}}}}}}`

	h := startMultiVRFHarness(t, multiVRFHarnessConfig{
		sections: []rpc.ConfigSection{
			defaultSection(defaultData),
			redSection([]string{"eth1"}, redData),
		},
		links: func() (map[string]int, error) { return map[string]int{"red": 7}, nil },
	})

	defConsumerRaw, ok := configredist.LookupConsumer(ni.DefaultTableID, isisredistribute.ConsumerName)
	require.True(t, ok, "default IS-IS consumer must be registered on table 254")
	redConsumerRaw, ok := configredist.LookupConsumer(phase3RedTable, isisredistribute.ConsumerName)
	require.True(t, ok, "red IS-IS consumer must be registered on table 1001")
	assert.NotSame(t, defConsumerRaw, redConsumerRaw, "each VRF must hold its own consumer instance")

	v4Pfx := netip.MustParsePrefix("198.51.100.0/24")
	v6Pfx := netip.MustParsePrefix("2001:db8:10::/48")

	defConsumerRaw.InjectRoute(t.Context(), family.IPv4Unicast, configredist.RouteEntry{
		Prefix: v4Pfx.String(), Source: "static", Table: ni.DefaultTableID, Metric: 22, HasMetric: true,
	})
	defConsumerRaw.InjectRoute(t.Context(), family.IPv6Unicast, configredist.RouteEntry{
		Prefix: v6Pfx.String(), Source: "static", Table: ni.DefaultTableID, Metric: 22, HasMetric: true,
	})
	redConsumerRaw.InjectRoute(t.Context(), family.IPv4Unicast, configredist.RouteEntry{
		Prefix: v4Pfx.String(), Source: "static", Table: phase3RedTable, Metric: 77, HasMetric: true,
	})
	redConsumerRaw.InjectRoute(t.Context(), family.IPv6Unicast, configredist.RouteEntry{
		Prefix: v6Pfx.String(), Source: "static", Table: phase3RedTable, Metric: 77, HasMetric: true,
	})

	defEng := h.rt.instance(ni.DefaultName).eng
	redEng := h.rt.instance("red").eng

	assert.Equal(t, uint32(22), ownL2LSPPrefixesV4(t, defEng)[v4Pfx], "default TLV 135 must carry metric 22")
	assert.Equal(t, uint32(77), ownL2LSPPrefixesV4(t, redEng)[v4Pfx], "red TLV 135 must carry metric 77")

	defV6 := ownL2LSPPrefixesV6(t, defEng)[v6Pfx]
	assert.Equal(t, uint32(22), defV6.Metric.Value())
	assert.True(t, defV6.External, "default redistributed IPv6 prefix must set X-bit")

	redV6 := ownL2LSPPrefixesV6(t, redEng)[v6Pfx]
	assert.Equal(t, uint32(77), redV6.Metric.Value())
	assert.True(t, redV6.External, "red redistributed IPv6 prefix must set X-bit")

	// Exercise producer deltas + replay for both IPv4 and IPv6 on default (254) and red (1001).
	defSrc := h.rt.instance(ni.DefaultName).redistSource
	redSrc := h.rt.instance("red").redistSource
	require.NotNil(t, defSrc)
	require.NotNil(t, redSrc)
	assert.Equal(t, ni.DefaultTableID, defSrc.Table())
	assert.Equal(t, phase3RedTable, redSrc.Table())

	defRouteV4 := spf.RouteEntry{Prefix: netip.MustParsePrefix("10.254.0.0/24"), Metric: 10, NextHops: []spf.NextHop{{Addr: netip.MustParseAddr("192.0.2.2")}}}
	redRouteV4 := spf.RouteEntry{Prefix: netip.MustParsePrefix("10.101.0.0/24"), Metric: 15, NextHops: []spf.NextHop{{Addr: netip.MustParseAddr("192.0.2.3")}}}
	defRouteV6 := spf.RouteEntry{Prefix: netip.MustParsePrefix("2001:db8:254::/48"), Metric: 10, NextHops: []spf.NextHop{{Addr: netip.MustParseAddr("fe80::2")}}}
	redRouteV6 := spf.RouteEntry{Prefix: netip.MustParsePrefix("2001:db8:101::/48"), Metric: 15, NextHops: []spf.NextHop{{Addr: netip.MustParseAddr("fe80::3")}}}

	defSrc.OnSPFChange(spf.RouteDelta{Added: []spf.RouteEntry{defRouteV4}})
	defSrc.OnSPFChangeV6(spf.RouteDelta{Added: []spf.RouteEntry{defRouteV6}})
	redSrc.OnSPFChange(spf.RouteDelta{Added: []spf.RouteEntry{redRouteV4}})
	redSrc.OnSPFChangeV6(spf.RouteDelta{Added: []spf.RouteEntry{redRouteV6}})

	// Emit a replay request and confirm every entry carries its owning table ID.
	_, err := redistevents.ReplayRequestEvent.Emit(h.bus, &redistevents.ReplayRequest{ReplayID: 99})
	require.NoError(t, err)

	replayEntriesByTable := make(map[uint32][]netip.Prefix)
	for _, b := range h.bus.redistBatches() {
		assert.Equal(t, isisredistevents.ProtocolID, b.protocol)
		if b.replayID != 99 {
			continue
		}
		for _, e := range b.entries {
			replayEntriesByTable[e.Table] = append(replayEntriesByTable[e.Table], e.Prefix)
		}
	}
	assert.ElementsMatch(t, []netip.Prefix{defRouteV4.Prefix, defRouteV6.Prefix}, replayEntriesByTable[ni.DefaultTableID],
		"default replay entries must carry Table 254 only")
	assert.ElementsMatch(t, []netip.Prefix{redRouteV4.Prefix, redRouteV6.Prefix}, replayEntriesByTable[phase3RedTable],
		"red replay entries must carry Table 1001 only")
}

// TestISISInstanceExportChainIsolation proves distinct `filter export` chains
// in default and red judge each VRF's redistributed routes independently with
// zero cross-VRF leakage, and that reloading one VRF's chain rejudges only it.
//
// VALIDATES: spec-vrf-4g AC-2 / R-1 -- deleting the package-level exportChain
// global and storing exportChain on each *Consumer isolates default and red
// export policies on startup and live reload.
// PREVENTS: one VRF's `isis filter export` chain overwriting another VRF's.
func TestISISInstanceExportChainIsolation(t *testing.T) {
	useOnLinkBackend(t)
	policyData := `{"policy":{"statement":{` +
		`"allow-198":{"rule":{"r1":{"when":{"prefix":{"198.51.100.0/24":{}}},"set":{"metric":"33"},"action":"accept"}}},` +
		`"allow-203":{"rule":{"r1":{"when":{"prefix":{"203.0.113.0/24":{}}},"set":{"metric":"44"},"action":"accept"}}}` +
		`}}}`
	defaultData := `{"isis":{"net":"` + phase3SharedNET + `","level":"l2","filter":{"export":{"filters":["allow-198"],"final":"deny"}}}}`
	redData := `{"network":{"instance":{"red":{"isis":{"net":"` + phase3SharedNET + `","level":"l2","filter":{"export":{"filters":["allow-203"],"final":"deny"}}}}}}}`

	h := startMultiVRFHarness(t, multiVRFHarnessConfig{
		sections: []rpc.ConfigSection{
			policySection(policyData),
			defaultSection(defaultData),
			redSection(nil, redData),
		},
		links: func() (map[string]int, error) { return map[string]int{"red": 7}, nil },
	})

	defConsumer, ok := configredist.LookupConsumer(ni.DefaultTableID, isisredistribute.ConsumerName)
	require.True(t, ok)
	redConsumer, ok := configredist.LookupConsumer(phase3RedTable, isisredistribute.ConsumerName)
	require.True(t, ok)

	pfx198 := netip.MustParsePrefix("198.51.100.0/24")
	pfx203 := netip.MustParsePrefix("203.0.113.0/24")
	injectBoth := func(c configredist.RedistConsumer, table uint32) {
		for _, pfx := range []netip.Prefix{pfx198, pfx203} {
			entry := configredist.RouteEntry{Prefix: pfx.String(), Source: "static", Table: table}
			entry.Route.Prefix = pfx
			c.InjectRoute(t.Context(), family.IPv4Unicast, entry)
		}
	}
	injectBoth(defConsumer, ni.DefaultTableID)
	injectBoth(redConsumer, phase3RedTable)

	defEng := h.rt.instance(ni.DefaultName).eng
	redEng := h.rt.instance("red").eng

	defPrefixes := ownL2LSPPrefixesV4(t, defEng)
	assert.Equal(t, uint32(33), defPrefixes[pfx198], "default must advertise 198.51.100.0/24 at metric 33")
	_, has203InDef := defPrefixes[pfx203]
	assert.False(t, has203InDef, "default export chain must reject 203.0.113.0/24")

	redPrefixes := ownL2LSPPrefixesV4(t, redEng)
	assert.Equal(t, uint32(44), redPrefixes[pfx203], "red must advertise 203.0.113.0/24 at metric 44")
	_, has198InRed := redPrefixes[pfx198]
	assert.False(t, has198InRed, "red export chain must reject 198.51.100.0/24")

	// Reload red's export chain to final accept while keeping default unchanged.
	redWide := `{"network":{"instance":{"red":{"isis":{"net":"` + phase3SharedNET + `","level":"l2","filter":{"export":{"filters":["allow-203"],"final":"accept"}}}}}}}`
	require.NoError(t, h.call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{
			policySection(policyData),
			defaultSection(defaultData),
			redSection(nil, redWide),
		},
	}))
	require.NoError(t, h.call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{
			policyDiffSection(policyData),
			defaultDiffSection(defaultData),
			redDiffSection(nil, redWide),
		},
	}))

	redAfter := ownL2LSPPrefixesV4(t, redEng)
	assert.Equal(t, uint32(44), redAfter[pfx203])
	assert.Equal(t, isisredistribute.DefaultRedistMetric, redAfter[pfx198], "red reload must rejudge and accept 198.51.100.0/24")

	defAfter := ownL2LSPPrefixesV4(t, defEng)
	assert.Equal(t, uint32(33), defAfter[pfx198])
	_, has203InDef = defAfter[pfx203]
	assert.False(t, has203InDef, "reloading red's export chain must never alter default's export chain")
}

// TestISISInstanceNoSRv6LocatorPublication proves named-instance IS-IS engines
// never start locator-origin or bgpls and never publish locator-origin:snapshot
// or BGP-LS events, even when TLV 27 SRv6 locators arrive in their LSDB (P-11).
//
// VALIDATES: spec-vrf-4g AC-3 / P-11 -- default publishes its TLV 27 locator
// and BGP-LS snapshot while red never starts locator-origin or bgpls and never
// leaks its TLV 27 locator into locator-origin:snapshot or isis:link-state.
// PREVENTS: a named customer VRF overwriting or polluting the default SRv6
// locator-originator table or BGP-LS feed.
func TestISISInstanceNoSRv6LocatorPublication(t *testing.T) {
	useOnLinkBackend(t)
	defaultData := `{"isis":{"net":"` + phase3SharedNET + `","level":"l2"}}`
	redData := `{"network":{"instance":{"red":{"isis":{"net":"` + phase3SharedNET + `","level":"l2"}}}}}`

	h := startMultiVRFHarness(t, multiVRFHarnessConfig{
		sections: []rpc.ConfigSection{
			defaultSection(defaultData),
			redSection(nil, redData),
		},
		links: func() (map[string]int, error) { return map[string]int{"red": 7}, nil },
	})

	defEng := h.rt.instance(ni.DefaultName).eng
	redEng := h.rt.instance("red").eng

	// Defense in depth: direct calls on a named-instance engine stay no-ops.
	directEmitCalled := false
	redEng.startLocatorOriginWithEmit(func(context.Context, string, string, string, string, string) (int, error) {
		directEmitCalled = true
		return 1, nil
	})
	redEng.startBGPLS()
	assert.False(t, redEng.locatorOrigin.live, "named-instance engine must never activate locator-origin")
	assert.False(t, redEng.bgpls.live, "named-instance engine must never activate bgpls")

	defLocator := netip.MustParsePrefix("2001:db8:beef::/48")
	redLocator := netip.MustParsePrefix("2001:db8:cafe::/48")
	flagsZero := testSubTLV(subTLVPrefixAttrFlags, []byte{0x00})

	receivePeerL2LSP(t, defEng, types.SystemID{0, 0, 0, 0, 0, 2},
		testTLV140(netip.MustParseAddr("2001:db8::2")),
		testTLV27(testTLV27Entry(defLocator, flagsZero)),
	)
	receivePeerL2LSP(t, redEng, types.SystemID{0, 0, 0, 0, 0, 3},
		testTLV140(netip.MustParseAddr("2001:db8::3")),
		testTLV27(testTLV27Entry(redLocator, flagsZero)),
	)
	redEng.publishLocatorOrigin()
	redEng.publishBGPLS()
	assert.False(t, directEmitCalled, "named-instance publishLocatorOrigin must never emit")

	// Trigger a locator-origin:snapshot-request replay via OnEvent.
	envelope, err := json.Marshal(rpc.EventEnvelope{
		Namespace: locatororigin.Namespace,
		Event:     locatororigin.EventSnapshotRequest,
		Payload:   json.RawMessage("null"),
	})
	require.NoError(t, err)
	require.NoError(t, h.call("ze-plugin-callback:deliver-event", map[string]string{"event": string(envelope)}))

	var lastSnap locatororigin.Snapshot
	sawSnap := false
	for _, ev := range h.emitted() {
		if ev.Namespace != locatororigin.Namespace || ev.EventType != locatororigin.EventSnapshot {
			continue
		}
		var snap locatororigin.Snapshot
		require.NoError(t, json.Unmarshal([]byte(ev.Event), &snap))
		lastSnap = snap
		sawSnap = true
		for _, entry := range snap.Entries {
			assert.NotEqual(t, redLocator, entry.Prefix, "red VRF SRv6 locator must NEVER appear in locator-origin:snapshot")
		}
	}
	require.True(t, sawSnap, "default engine must publish locator-origin:snapshot")
	foundDefLocator := slices.ContainsFunc(lastSnap.Entries, func(e locatororigin.LocatorEntry) bool {
		return e.Prefix == defLocator && e.Known
	})
	assert.True(t, foundDefLocator, "default engine must publish its own SRv6 locator %s", defLocator)

	// Trigger BGP-LS replay and confirm only default's nodes appear.
	_, err = linkstateevents.Request.Emit(h.bus)
	require.NoError(t, err)
	snaps := h.bus.bgplsSnapshots()
	require.NotEmpty(t, snaps, "default engine must publish BGP-LS snapshots")
	redPeerBytes := []byte{0, 0, 0, 0, 0, 3}
	for _, snap := range snaps {
		for _, node := range snap.Nodes {
			assert.NotEqual(t, redPeerBytes, node.ID.RouterID, "red VRF LSDB node must NEVER appear in BGP-LS export")
		}
	}
}

// TestISISInstanceRollbackAndRemoval proves removing a named VRF's `isis` block
// and rolling back an added or removed VRF cleanly shuts down its engine,
// unregisters its redistribution consumer via UnregisterConsumer, unsubscribes
// replay, and withdraws its vrffollow registration without disturbing default.
//
// VALIDATES: spec-vrf-4g R-3 -- removal and rollback leave zero leaked engines,
// consumers, replay subscriptions, or vrffollow registrations.
// PREVENTS: stale consumers, leaked replay listeners, or zombie engines after
// a reload removes a VRF's IS-IS config or rolls back an added VRF.
func TestISISInstanceRollbackAndRemoval(t *testing.T) {
	useOnLinkBackend(t)
	defaultData := `{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","hello-interval":"3600"}}}}}`
	redData := `{"network":{"instance":{"red":{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth1":{"circuit-type":"point-to-point","hello-interval":"3600"}}}}}}}}`

	t.Run("commit removal tears down engine, consumer, replay, and vrffollow", func(t *testing.T) {
		var linksMu sync.Mutex
		curLinks := map[string]int{"red": 7}
		h := startMultiVRFHarness(t, multiVRFHarnessConfig{
			sections: []rpc.ConfigSection{
				defaultSection(defaultData),
				redSection([]string{"eth1"}, redData),
			},
			links: func() (map[string]int, error) {
				linksMu.Lock()
				defer linksMu.Unlock()
				return maps.Clone(curLinks), nil
			},
		})

		redVRF := h.rt.instance("red")
		require.NotNil(t, redVRF)
		redEng := redVRF.eng
		redSrc := redVRF.redistSource
		redSrc.OnSPFChange(spf.RouteDelta{
			Added: []spf.RouteEntry{{Prefix: netip.MustParsePrefix("10.101.0.0/24"), Metric: 10, NextHops: []spf.NextHop{{Addr: netip.MustParseAddr("192.0.2.3")}}}},
		})

		// Remove red (deliver default only) and commit.
		require.NoError(t, h.call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
			Sections: []rpc.ConfigSection{defaultSection(defaultData)},
		}))
		require.NoError(t, h.call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
			Sections: []rpc.ConfigDiffSection{defaultDiffSection(defaultData)},
		}))
		require.NoError(t, h.call("ze-plugin-callback:config-committed", map[string]string{"transaction-id": "remove-red"}))

		assert.Nil(t, h.rt.instance("red"), "red must be removed from isisRuntime")
		assert.True(t, redEng.closed.Load(), "removed red engine must be shut down")
		assert.Zero(t, redEng.transport.OpenCircuitCount(), "removed red circuits must be closed")
		_, hasRedConsumer := configredist.LookupConsumer(phase3RedTable, isisredistribute.ConsumerName)
		assert.False(t, hasRedConsumer, "removed red consumer must be unregistered via UnregisterConsumer")
		_, hasDefConsumer := configredist.LookupConsumer(ni.DefaultTableID, isisredistribute.ConsumerName)
		assert.True(t, hasDefConsumer, "default consumer must remain registered")

		// Replay after removal must emit zero batches for table 1001.
		_, err := redistevents.ReplayRequestEvent.Emit(h.bus, &redistevents.ReplayRequest{ReplayID: 77})
		require.NoError(t, err)
		for _, b := range h.bus.redistBatches() {
			if b.replayID != 77 {
				continue
			}
			for _, e := range b.entries {
				assert.NotEqual(t, phase3RedTable, e.Table, "removed red Source must not answer replay requests")
			}
		}

		// A subsequent vrffollow device-index change for red must not reopen old red circuits.
		redOpensBefore := h.backend("red").openCount()
		linksMu.Lock()
		curLinks["red"] = 19
		linksMu.Unlock()
		h.rt.triggerFollowLook()
		assert.Equal(t, redOpensBefore, h.backend("red").openCount(), "withdrawn vrffollow must never reopen a removed VRF")
	})

	t.Run("rollback of added VRF tears it down cleanly", func(t *testing.T) {
		h := startMultiVRFHarness(t, multiVRFHarnessConfig{
			sections: []rpc.ConfigSection{defaultSection(defaultData)},
			links:    func() (map[string]int, error) { return map[string]int{"red": 7}, nil },
		})
		require.Nil(t, h.rt.instance("red"))

		require.NoError(t, h.call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
			Sections: []rpc.ConfigSection{
				defaultSection(defaultData),
				redSection([]string{"eth1"}, redData),
			},
		}))
		require.NoError(t, h.call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
			Sections: []rpc.ConfigDiffSection{
				defaultDiffSection(defaultData),
				redDiffSection([]string{"eth1"}, redData),
			},
		}))
		addedRed := h.rt.instance("red")
		require.NotNil(t, addedRed, "red must exist after apply")
		_, hasRed := configredist.LookupConsumer(phase3RedTable, isisredistribute.ConsumerName)
		require.True(t, hasRed, "red consumer must be registered after apply")

		require.NoError(t, h.call("ze-plugin-callback:config-rollback", map[string]string{"transaction-id": "rollback-add-red"}))
		assert.Nil(t, h.rt.instance("red"), "rollback must remove newly added red")
		assert.True(t, addedRed.eng.closed.Load(), "rollback must shut down newly added red engine")
		_, hasRed = configredist.LookupConsumer(phase3RedTable, isisredistribute.ConsumerName)
		assert.False(t, hasRed, "rollback must unregister newly added red consumer")
		assert.NotNil(t, h.rt.instance(ni.DefaultName), "default must stay running after rollback")
	})

	t.Run("rollback of removed VRF restores it cleanly", func(t *testing.T) {
		h := startMultiVRFHarness(t, multiVRFHarnessConfig{
			sections: []rpc.ConfigSection{
				defaultSection(defaultData),
				redSection([]string{"eth1"}, redData),
			},
			links: func() (map[string]int, error) { return map[string]int{"red": 7}, nil },
		})
		require.NotNil(t, h.rt.instance("red"))

		require.NoError(t, h.call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
			Sections: []rpc.ConfigSection{defaultSection(defaultData)},
		}))
		require.NoError(t, h.call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
			Sections: []rpc.ConfigDiffSection{defaultDiffSection(defaultData)},
		}))
		require.Nil(t, h.rt.instance("red"))

		require.NoError(t, h.call("ze-plugin-callback:config-rollback", map[string]string{"transaction-id": "rollback-remove-red"}))
		restoredRed := h.rt.instance("red")
		require.NotNil(t, restoredRed, "rollback must restore removed red")
		assert.True(t, restoredRed.eng.transport.CircuitOpen("eth1"), "restored red must reopen eth1")
		_, hasRed := configredist.LookupConsumer(phase3RedTable, isisredistribute.ConsumerName)
		assert.True(t, hasRed, "restored red must re-register table 1001 consumer")
	})
}

func (b *countingBackend) openCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.opened)
}

// TestISISInstanceVRFFollowReopensCircuits proves external deletion and
// recreation of a named VRF device under a new ifindex closes and reopens that
// VRF's IS-IS circuits automatically via vrffollow without disturbing default.
//
// VALIDATES: spec-vrf-4g AC-4 / AC-10 -- VRF device deletion (index 0) closes
// red's circuits, VRF device recreation (index 12) and direct ifindex jump
// (12 -> 19) reopen red's circuits automatically, while default's circuits stay
// open with zero reopens throughout.
// PREVENTS: stale raw circuits after external VRF device deletion/recreation or
// vrffollow disturbing default-instance IS-IS.
func TestISISInstanceVRFFollowReopensCircuits(t *testing.T) {
	useOnLinkBackend(t)
	defaultData := `{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","hello-interval":"3600"}}}}}`
	redData := `{"network":{"instance":{"red":{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth1":{"circuit-type":"point-to-point","hello-interval":"3600"}}}}}}}}`

	var linksMu sync.Mutex
	curLinks := map[string]int{"red": 7}
	readLinks := func() (map[string]int, error) {
		linksMu.Lock()
		defer linksMu.Unlock()
		return maps.Clone(curLinks), nil
	}
	setRedIndex := func(idx int) {
		linksMu.Lock()
		if idx == 0 {
			delete(curLinks, "red")
		} else {
			curLinks["red"] = idx
		}
		linksMu.Unlock()
	}

	h := startMultiVRFHarness(t, multiVRFHarnessConfig{
		sections: []rpc.ConfigSection{
			defaultSection(defaultData),
			redSection([]string{"eth1"}, redData),
		},
		links: readLinks,
		clk:   clock.RealClock{},
	})

	defEng := h.rt.instance(ni.DefaultName).eng
	redEng := h.rt.instance("red").eng
	require.Equal(t, 1, h.backend(ni.DefaultName).openCount(), "default eth0 opened once at startup")
	require.Equal(t, 1, h.backend("red").openCount(), "red eth1 opened once at startup")

	// Wait for the initial vrffollow look to observe red at index 7 without flapping.
	require.Eventually(t, func() bool {
		v := h.rt.instance("red")
		v.mu.Lock()
		defer v.mu.Unlock()
		return v.vrfSeen && v.lastVRFIfIndex == 7
	}, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, 1, h.backend("red").openCount(), "initial vrffollow look must not flap freshly-opened circuits")

	// Simulate external deletion of VRF device `red`.
	setRedIndex(0)
	_, err := h.bus.Emit(ifaceevents.Namespace, ifaceevents.EventDown, `{"name":"red"}`)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return redEng.transport.OpenCircuitCount() == 0
	}, 2*time.Second, 5*time.Millisecond, "red circuits must close when VRF device red disappears")
	assert.Equal(t, 1, defEng.transport.OpenCircuitCount(), "default circuit must stay open when red vanishes")
	assert.Equal(t, 1, h.backend(ni.DefaultName).openCount(), "default circuit must not reopen when red vanishes")

	// Simulate VRF device `red` recreated under a new ifindex (12).
	setRedIndex(12)
	_, err = h.bus.Emit(ifaceevents.Namespace, ifaceevents.EventCreated, `{"name":"red"}`)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return redEng.transport.OpenCircuitCount() == 1 && h.backend("red").openCount() == 2
	}, 2*time.Second, 5*time.Millisecond, "red circuits must reopen automatically when VRF device red returns")
	assert.Equal(t, 1, h.backend(ni.DefaultName).openCount(), "default circuit must remain undisturbed")

	// Simulate rapid delete+recreate jumping directly to ifindex 19 without observing 0.
	setRedIndex(19)
	_, err = h.bus.Emit(ifaceevents.Namespace, ifaceevents.EventCreated, `{"name":"red"}`)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return redEng.transport.OpenCircuitCount() == 1 && h.backend("red").openCount() == 3
	}, 2*time.Second, 5*time.Millisecond, "red circuits must reopen on direct ifindex change")
	assert.Equal(t, 1, h.backend(ni.DefaultName).openCount(), "default circuit must remain undisturbed after direct ifindex change")
}

// TestISISInstanceReportSubjectScoped proves R-6: warnSessionEventRefused and
// noteLSPChangeRefused prefix report subjects with "<instance>: " and emit
// instance-scoped fix commands for named network instances, while keeping
// default-instance subjects and fixes verbatim.
//
// VALIDATES: spec-vrf-4g R-6 -- two VRFs sharing the identical System ID and
// LSP ID raise distinct report subjects (`0000.0000.0002 l2` vs
// `red: 0000.0000.0002 l2`, and `0000.0000.0002.00-00` vs
// `red: 0000.0000.0002.00-00`) with matching default vs instance-scoped fixes.
// PREVENTS: refused-event warnings in two VRFs colliding on report.warningKey.
func TestISISInstanceReportSubjectScoped(t *testing.T) {
	_ = captureISISLogger(t)
	publisher := useRecordingPublisher(t)
	prevBus := eventBusPtr.Load()
	setEventBus(refusingBus{})
	t.Cleanup(func() { eventBusPtr.Store(prevBus) })

	neighbor := adjacency.NeighborSnapshot{SystemID: "0000.0000.0002", Level: "l2", State: "up"}
	newEventSink(refusingBus{}).SessionUp(neighbor)
	newInstanceEventSink(refusingBus{}, "red").SessionUp(neighbor)

	tables := locrib.NewTableSet()
	defEng, err := newEngineForTableSet(transport.New(&fakeBackend{}), "", ni.DefaultTableID, tables)
	require.NoError(t, err)
	defer defEng.shutdown()
	redEng, err := newEngineForTableSet(transport.New(&fakeBackend{}), "red", phase3RedTable, tables)
	require.NoError(t, err)
	defer redEng.shutdown()

	defEng.log = slog.New(slog.NewTextHandler(&lockedBuffer{}, &slog.HandlerOptions{Level: slog.LevelInfo}))
	redEng.log = slog.New(slog.NewTextHandler(&lockedBuffer{}, &slog.HandlerOptions{Level: slog.LevelInfo}))
	defEng.mu.Lock()
	defEng.lspChangesRefused = &tallyCounter{}
	defEng.mu.Unlock()
	redEng.mu.Lock()
	redEng.lspChangesRefused = &tallyCounter{}
	redEng.mu.Unlock()

	const lspID = "0000.0000.0002.00-00"
	defEng.publishLSPChange("l1", lspID, 1, "add")
	redEng.publishLSPChange("l1", lspID, 1, "add")

	raised := publisher.raised()
	require.Len(t, raised, 4, "expected 4 distinct report raises (2 session + 2 lsp-change)")

	// Default session refusal: verbatim subject and fix.
	assert.Equal(t, diagnostic.CodeDoctorInternalDefect, raised[0].Code)
	assert.Equal(t, "0000.0000.0002 l2", raised[0].Subject)
	assert.Equal(t, showNeighborsCommand, raised[0].Fix)

	// Named-instance session refusal: scoped subject and fix.
	assert.Equal(t, diagnostic.CodeDoctorInternalDefect, raised[1].Code)
	assert.Equal(t, "red: 0000.0000.0002 l2", raised[1].Subject)
	assert.Equal(t, "ze show network instance red isis neighbor", raised[1].Fix)

	// Default LSP refusal: verbatim subject and fix.
	assert.Equal(t, diagnostic.CodeDoctorInternalDefect, raised[2].Code)
	assert.Equal(t, lspID, raised[2].Subject)
	assert.Equal(t, showDatabaseCommand, raised[2].Fix)

	// Named-instance LSP refusal: scoped subject and fix.
	assert.Equal(t, diagnostic.CodeDoctorInternalDefect, raised[3].Code)
	assert.Equal(t, "red: "+lspID, raised[3].Subject)
	assert.Equal(t, "ze show network instance red isis database", raised[3].Fix)
}

// ---- TestISISInstanceAppliesAfterInterfaces support ----

const (
	isisOrderBackendName = "test-isis-lost-device"
	isisOrderIfacePlace  = "interface-place-interfaces"
	isisOrderIfaceCfg    = "interface-configure"
)

type isisLostDeviceKernel struct {
	iface.Backend
	iface.InstanceBackend
	devices []iface.InstanceDevice
}

func (k *isisLostDeviceKernel) ListInterfaces() ([]iface.InterfaceInfo, error) {
	return []iface.InterfaceInfo{{Name: "dum0", Type: "dummy", Index: 4}}, nil
}

func (k *isisLostDeviceKernel) ListInstanceDevices() ([]iface.InstanceDevice, error) {
	return k.devices, nil
}

func (k *isisLostDeviceKernel) Close() error { return nil }

var isisLostDevices []iface.InstanceDevice

func loadISISLostDeviceKernel(t *testing.T, devices ...iface.InstanceDevice) {
	t.Helper()
	if !slices.Contains(iface.RegisteredBackends(), isisOrderBackendName) {
		require.NoError(t, iface.RegisterBackend(isisOrderBackendName, func() (iface.Backend, error) {
			return &isisLostDeviceKernel{devices: isisLostDevices}, nil
		}))
	}
	isisLostDevices = devices
	require.NoError(t, iface.LoadBackend(isisOrderBackendName))
	t.Cleanup(func() { require.NoError(t, iface.CloseBackend()) })
}

type isisOrderRecorder struct {
	mu   sync.Mutex
	seen []string
}

func (r *isisOrderRecorder) record(item string) {
	r.mu.Lock()
	r.seen = append(r.seen, item)
	r.mu.Unlock()
}

func (r *isisOrderRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.seen)
}

type isisOrderReactor struct {
	plugin.ReactorLifecycle
	mu   sync.Mutex
	tree map[string]any
}

func (r *isisOrderReactor) GetConfigTree() map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tree
}

func (r *isisOrderReactor) ReloadRunning(map[string]any) map[string]any { return r.GetConfigTree() }

func (r *isisOrderReactor) SetConfigTree(tree map[string]any) {
	r.mu.Lock()
	r.tree = tree
	r.mu.Unlock()
}

func (r *isisOrderReactor) VerifyConfig(map[string]any) error    { return nil }
func (r *isisOrderReactor) ApplyConfigDiff(map[string]any) error { return nil }
func (r *isisOrderReactor) SignalPluginStartupComplete() error   { return nil }
func (r *isisOrderReactor) SignalAPIReady()                      {}
func (r *isisOrderReactor) AddAPIProcessCount(int)               {}
func (r *isisOrderReactor) CreatedPeers() map[netip.Addr]string  { return nil }
func (r *isisOrderReactor) RestoreCreatedPeers(map[string]any, map[netip.Addr]string) error {
	return nil
}

func isisOrderTree(withISIS bool) map[string]any {
	red := map[string]any{
		"table":     "1001",
		"interface": []any{"dum0"},
	}
	if withISIS {
		red[configRoot] = map[string]any{"net": phase3SharedNET}
	}
	return map[string]any{
		"interface": map[string]any{
			"backend": isisOrderBackendName,
			"dummy":   map[string]any{"dum0": map[string]any{}},
		},
		ni.ConfigRoot: map[string]any{
			ni.InstanceListKey: map[string]any{"red": red},
		},
	}
}

func publishISISOrderRIBDistanceSchema(t *testing.T) {
	t.Helper()
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	if schema.LookupTokenPath([]string{"rib", "distance", componentName}) != nil {
		return
	}
	const yangText = `module test-isis-order-rib-distance-conf {
    namespace "urn:ze:test:isis-order-rib-distance:conf";
    prefix testisisrib;

    container rib {
        container distance {
            leaf connected { type uint8; default 5; }
            leaf static    { type uint8; default 10; }
            leaf ebgp      { type uint8; default 20; }
            leaf rsvp-te   { type uint8; default 100; }
            leaf ospf      { type uint8; default 110; }
            leaf isis      { type uint8; default 115; }
            leaf ibgp      { type uint8; default 200; }
        }
    }
}`
	modules := stage1.DeclaredModules("test-isis-rib-distance", []rpc.SchemaDecl{{
		Module:    "test-isis-order-rib-distance-conf",
		Namespace: "urn:ze:test:isis-order-rib-distance:conf",
		YANGText:  yangText,
	}})
	require.NoError(t, config.PublishExternalModules(modules))
}

// TestISISInstanceAppliesAfterInterfaces proves AC-4 / AC-5 (AC-25, AC-30,
// K-10): committing `network { instance red { isis } }` when VRF device `red`
// is missing runs Zone 2 interface device creation (`interface-place-interfaces`
// and `interface-configure-interfaces`) before Zone 3 `isis`, both when `isis`
// is already running and when the commit auto-loads `isis`, and still orders
// `interface` before `isis` when `red` is already present.
//
// VALIDATES: spec-vrf-4g AC-4 / AC-5 -- IS-IS's real registration
// (`ConfigRoots`, `StartAfter`, `RoutingDistance`, `AddConfigNeed`) executes
// after interface Zone 2 operations on lost VRF device recovery and on normal
// commits.
// PREVENTS: IS-IS opening circuits in a network instance before the interface
// component recreates its VRF device.
func TestISISInstanceAppliesAfterInterfaces(t *testing.T) {
	realISIS := registry.LookupWithoutYANG(componentName)
	require.NotNil(t, realISIS, "real isis registration must be present")
	assert.Contains(t, realISIS.ConfigRoots, instanceRoot)
	assert.Contains(t, realISIS.StartAfter, "interface")
	assert.Equal(t, componentName, realISIS.RoutingDistance.Key)

	realNI := registry.LookupWithoutYANG(instancePlugin)
	require.NotNil(t, realNI, "real network-instance registration must be present")

	for _, tc := range []struct {
		name    string
		started []string
		devices []iface.InstanceDevice
		want    []string
	}{
		{
			name:    "isis already running with lost VRF device",
			started: []string{"interface", componentName},
			want:    []string{isisOrderIfacePlace, isisOrderIfaceCfg, componentName},
		},
		{
			name:    "commit auto-loads isis with lost VRF device",
			started: []string{"interface", instancePlugin},
			want:    []string{isisOrderIfacePlace, isisOrderIfaceCfg, componentName},
		},
		{
			name:    "VRF device already present",
			started: []string{"interface", componentName},
			devices: []iface.InstanceDevice{{Name: "red", Index: 9, Table: phase3RedTable}},
			want:    []string{"interface", componentName},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			publishISISOrderRIBDistanceSchema(t)
			loadISISLostDeviceKernel(t, tc.devices...)

			snapshot := registry.Snapshot()
			registry.Reset()
			t.Cleanup(func() { registry.Restore(snapshot) })

			order := &isisOrderRecorder{}
			noCLI := func([]string) int { return 0 }

			require.NoError(t, registry.Register(registry.Registration{
				Name:        "interface",
				Description: "test interface stand-in for IS-IS apply-order verification",
				ConfigRoots: []string{"interface"},
				ConfigReads: []string{ni.ConfigRoot},
				CLIHandler:  noCLI,
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn("interface", conn)
					p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
					p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
						order.record("interface")
						return nil
					})
					p.OnConfigRollback(func(string) error { return nil })
					p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
					p.OnConfigOperationApply(func(in sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
						order.record(in.Operation.ID)
						return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
					})
					p.OnConfigOperationRollback(func(sdk.ConfigOperationRollbackInput) error { return nil })
					p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
					defer func() { _ = p.Close() }()
					err := p.Run(context.Background(), &sdk.Registration{
						WantsConfig: []string{"interface"},
						ConfigOperations: []sdk.ConfigOperationDecl{{
							Root:      "interface",
							Decompose: true,
							Operations: []sdk.ConfigOperationType{
								"place-interfaces",
								"configure-interfaces",
							},
						}},
					})
					if err != nil {
						return 1
					}
					return 0
				},
			}))

			// Register IS-IS with its REAL roots, StartAfter, and RoutingDistance,
			// recording activation/apply order.
			require.NoError(t, registry.Register(registry.Registration{
				Name:            realISIS.Name,
				Description:     realISIS.Description,
				ConfigRoots:     realISIS.ConfigRoots,
				StartAfter:      realISIS.StartAfter,
				RoutingDistance: realISIS.RoutingDistance,
				CLIHandler:      noCLI,
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(realISIS.Name, conn)
					var hasBlock atomic.Bool
					p.OnConfigure(func(sections []sdk.ConfigSection) error {
						hasBlock.Store(slices.ContainsFunc(sections, func(s sdk.ConfigSection) bool {
							return s.Root == instanceRoot && s.Data != "" && s.Data != "{}"
						}))
						return nil
					})
					p.OnRoutingActivate(func(context.Context) error {
						if hasBlock.Load() {
							order.record(realISIS.Name)
						}
						return nil
					})
					p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
					p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
						order.record(realISIS.Name)
						return nil
					})
					p.OnConfigRollback(func(string) error { return nil })
					p.OnDrain(func(context.Context, rpc.DrainInput) error { return nil })
					defer func() { _ = p.Close() }()
					err := p.Run(context.Background(), &sdk.Registration{
						WantsConfig:        realISIS.ConfigRoots,
						RoutingDistanceKey: realISIS.RoutingDistance.Key,
						DrainBudget:        isisDrainBudgetSeconds,
					})
					if err != nil {
						return 1
					}
					return 0
				},
			}))

			// Register network-instance with IS-IS's AddConfigNeed (excluding unrelated
			// plugins like firewall that this isolated registry does not register).
			var niNeeds []registry.ConfigNeed
			for _, need := range realNI.ConfigNeeds {
				if slices.Contains(need.Providers, realISIS.Name) {
					niNeeds = append(niNeeds, need)
				}
			}
			require.NoError(t, registry.Register(registry.Registration{
				Name:                 realNI.Name,
				Description:          realNI.Description,
				OptionalDependencies: []string{realISIS.Name},
				ConfigNeeds:          niNeeds,
				CLIHandler:           noCLI,
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(realNI.Name, conn)
					p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
					p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
					p.OnConfigRollback(func(string) error { return nil })
					defer func() { _ = p.Close() }()
					if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
						return 1
					}
					return 0
				},
			}))

			initialTree := isisOrderTree(false)
			reactor := &isisOrderReactor{tree: initialTree}
			plugins := make([]plugin.PluginConfig, 0, len(tc.started))
			for _, name := range tc.started {
				plugins = append(plugins, plugin.PluginConfig{Name: name, Internal: true, Encoder: plugin.EncodingJSON})
			}

			mgr := pluginmanager.NewManager()
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
				Plugins:         plugins,
				ConfigNeedHolds: config.ConfigNeedHolds(initialTree),
			}, reactor)
			require.NoError(t, err)
			require.NoError(t, mgr.StartAll(t.Context(), srv, nil))
			srv.SetProcessSpawner(mgr)
			t.Cleanup(func() {
				srv.Stop()
				stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer stopCancel()
				if err := srv.Wait(stopCtx); err != nil {
					t.Error(err)
				}
				if err := mgr.StopAll(stopCtx); err != nil {
					t.Error(err)
				}
			})

			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			require.NoError(t, srv.StartWithContext(t.Context()))
			require.NoError(t, srv.WaitForStartupComplete(ctx))
			require.Empty(t, order.snapshot())

			require.NoError(t, srv.ReloadConfig(ctx, isisOrderTree(true)))
			require.Equal(t, tc.want, order.snapshot())
		})
	}
}
