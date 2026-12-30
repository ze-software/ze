// Design: docs/architecture/iface/management.md -- interface reload conformance fixture

package iface

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformanceIfaceBackendName  = "conformance-fake"
	conformanceTxID              = "conformance-tx"
	ifaceKeyBackend              = "backend"
	ifaceKeyUnit                 = "unit"
	methodDeclareCapabilities    = "ze-plugin-engine:declare-capabilities"
	methodEngineReady            = "ze-plugin-engine:ready"
	callbackConfigure            = "ze-plugin-callback:configure"
	callbackShareRegistry        = "ze-plugin-callback:share-registry"
	callbackConfigVerify         = "ze-plugin-callback:config-verify"
	callbackConfigApply          = "ze-plugin-callback:config-apply"
	callbackConfigCommitted      = "ze-plugin-callback:config-committed"
	callbackConfigComplete       = "ze-plugin-callback:config-complete"
	conformancePipeTimeout       = 5 * time.Second
	conformanceReadyPollInterval = time.Millisecond
)

func init() {
	err := registry.RegisterReloadConformance("interface", registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newIfaceConformanceHarness(), nil
		},
	})
	if err != nil {
		panic("BUG: interface: register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootInterface: map[string]any{
			ifaceKeyBackend: conformanceIfaceBackendName,
			"dummy": map[string]any{
				"dum0": map[string]any{
					showIfaceFieldMTU: "1400",
					ifaceKeyUnit: map[string]any{
						"0": map[string]any{
							neighborTokenIPv4: map[string]any{
								operationIDAddress: []any{"192.0.2.1/24"},
							},
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootInterface: map[string]any{
			ifaceKeyBackend: conformanceIfaceBackendName,
			"dummy": map[string]any{
				"dum0": map[string]any{
					showIfaceFieldMTU: "1500",
					ifaceKeyUnit: map[string]any{
						"0": map[string]any{
							neighborTokenIPv4: map[string]any{
								operationIDAddress: []any{"198.51.100.1/24"},
							},
						},
					},
				},
				"dum1": map[string]any{
					showIfaceFieldMTU: "1280",
					ifaceKeyUnit: map[string]any{
						"0": map[string]any{
							neighborTokenIPv4: map[string]any{
								operationIDAddress: []any{"203.0.113.1/24"},
							},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type fakeIfaceEntry struct {
	name      string
	linkType  string
	index     int
	mtu       int
	state     string
	mac       string
	alias     string
	addresses []string
}

type fakeConformanceIfaceBackend struct {
	mu        sync.RWMutex
	ifaces    map[string]*fakeIfaceEntry
	nextIndex int
}

func newFakeConformanceIfaceBackend() *fakeConformanceIfaceBackend {
	return &fakeConformanceIfaceBackend{
		ifaces:    make(map[string]*fakeIfaceEntry),
		nextIndex: 10,
	}
}

func (b *fakeConformanceIfaceBackend) CreateDummy(name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.ifaces[name]; exists {
		return fmt.Errorf("%w: %s", ErrInterfaceExists, name)
	}
	b.nextIndex++
	b.ifaces[name] = &fakeIfaceEntry{
		name:     name,
		linkType: TypeDummy,
		index:    b.nextIndex,
		mtu:      1500,
		state:    LinkStateDown,
	}
	return nil
}

func (*fakeConformanceIfaceBackend) CreateVeth(string, string) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) CreateBridge(string) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) CreateVLAN(VLANSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) UpdateVLANQoSMap(string, map[uint32]uint32, map[uint32]uint32) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) CreateTunnel(TunnelSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) GetTunnelInfo(string) (TunnelInfo, error) {
	return TunnelInfo{}, errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) CreateWireguardDevice(string) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) ConfigureWireguardDevice(WireguardSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) GetWireguardDevice(string) (WireguardSpec, error) {
	return WireguardSpec{}, errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) CreateMacvlanDevice(MacvlanSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) CreateOwnedBridge(OwnedBridgeSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) CreateOwnedLink(OwnedLinkSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) CreateXFRM(XFRMSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) GetXFRMInfo(string) (XFRMInfo, error) {
	return XFRMInfo{}, errors.New("not supported")
}

func (b *fakeConformanceIfaceBackend) DeleteInterface(name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.ifaces[name]; !ok {
		return fmt.Errorf("%w: %s", ErrInterfaceNotFound, name)
	}
	delete(b.ifaces, name)
	return nil
}

func (b *fakeConformanceIfaceBackend) AddAddress(ifaceName, cidr string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry, ok := b.ifaces[ifaceName]
	if !ok {
		return fmt.Errorf("%w: %s", ErrInterfaceNotFound, ifaceName)
	}
	if !slices.Contains(entry.addresses, cidr) {
		entry.addresses = append(entry.addresses, cidr)
	}
	return nil
}

func (b *fakeConformanceIfaceBackend) RemoveAddress(ifaceName, cidr string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry, ok := b.ifaces[ifaceName]
	if !ok {
		return fmt.Errorf("%w: %s", ErrInterfaceNotFound, ifaceName)
	}
	entry.addresses = slices.DeleteFunc(entry.addresses, func(a string) bool {
		return a == cidr
	})
	return nil
}

func (b *fakeConformanceIfaceBackend) ReplaceAddressWithLifetime(ifaceName, cidr string, _, _ int) error {
	return b.AddAddress(ifaceName, cidr)
}

func (*fakeConformanceIfaceBackend) AddAddressP2P(string, string, string) error {
	return nil
}

func (*fakeConformanceIfaceBackend) RemoveAddressP2P(string, string, string) error {
	return nil
}

func (*fakeConformanceIfaceBackend) AddRoute(string, string, string, int, rtproto.Proto) error {
	return nil
}

func (*fakeConformanceIfaceBackend) RemoveRoute(string, string, string, int, rtproto.Proto) error {
	return nil
}

func (*fakeConformanceIfaceBackend) ListRoutes(string, string) ([]RouteInfo, error) {
	return nil, nil
}

func (b *fakeConformanceIfaceBackend) SetAdminUp(ifaceName string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry, ok := b.ifaces[ifaceName]
	if !ok {
		return fmt.Errorf("%w: %s", ErrInterfaceNotFound, ifaceName)
	}
	entry.state = LinkStateUp
	return nil
}

func (b *fakeConformanceIfaceBackend) SetAdminDown(ifaceName string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry, ok := b.ifaces[ifaceName]
	if !ok {
		return fmt.Errorf("%w: %s", ErrInterfaceNotFound, ifaceName)
	}
	entry.state = LinkStateDown
	return nil
}

func (b *fakeConformanceIfaceBackend) SetMTU(ifaceName string, mtu int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry, ok := b.ifaces[ifaceName]
	if !ok {
		return fmt.Errorf("%w: %s", ErrInterfaceNotFound, ifaceName)
	}
	entry.mtu = mtu
	return nil
}

func (b *fakeConformanceIfaceBackend) SetMACAddress(ifaceName, mac string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry, ok := b.ifaces[ifaceName]
	if !ok {
		return fmt.Errorf("%w: %s", ErrInterfaceNotFound, ifaceName)
	}
	entry.mac = mac
	return nil
}

func (b *fakeConformanceIfaceBackend) GetMACAddress(ifaceName string) (string, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	entry, ok := b.ifaces[ifaceName]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrInterfaceNotFound, ifaceName)
	}
	return entry.mac, nil
}

func (*fakeConformanceIfaceBackend) GetStats(string) (*InterfaceStats, error) {
	return nil, errors.New("stats unavailable")
}

func (*fakeConformanceIfaceBackend) LinkSpeedDuplex(string) (int, string) {
	return 0, ""
}

func (b *fakeConformanceIfaceBackend) toInfoLocked(entry *fakeIfaceEntry, withAddrs bool) InterfaceInfo {
	admin := AdminStateDown
	if entry.state == LinkStateUp {
		admin = AdminStateUp
	}
	info := InterfaceInfo{
		Name:       entry.name,
		OsName:     entry.name,
		Index:      entry.index,
		Type:       entry.linkType,
		State:      entry.state,
		MTU:        entry.mtu,
		MAC:        entry.mac,
		Alias:      entry.alias,
		AdminState: admin,
	}
	if withAddrs {
		info.AddressesRead = true
		for _, cidr := range entry.addresses {
			pfx, err := netip.ParsePrefix(cidr)
			if err != nil {
				continue
			}
			fam := "inet"
			if pfx.Addr().Is6() {
				fam = "inet6"
			}
			info.Addresses = append(info.Addresses, AddrInfo{
				Address:      pfx.Addr().String(),
				PrefixLength: pfx.Bits(),
				Family:       fam,
			})
		}
	}
	return info
}

func (b *fakeConformanceIfaceBackend) ListInterfaces() ([]InterfaceInfo, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]InterfaceInfo, 0, len(b.ifaces))
	for _, entry := range b.ifaces {
		out = append(out, b.toInfoLocked(entry, true))
	}
	slices.SortFunc(out, func(a, b InterfaceInfo) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (b *fakeConformanceIfaceBackend) GetInterface(name string) (*InterfaceInfo, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	entry, ok := b.ifaces[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrInterfaceNotFound, name)
	}
	info := b.toInfoLocked(entry, true)
	return &info, nil
}

func (b *fakeConformanceIfaceBackend) GetLink(name string) (*InterfaceInfo, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	entry, ok := b.ifaces[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrInterfaceNotFound, name)
	}
	info := b.toInfoLocked(entry, false)
	return &info, nil
}

func (*fakeConformanceIfaceBackend) ListNeighbors(int) ([]NeighborInfo, error) {
	return nil, nil
}

func (*fakeConformanceIfaceBackend) WatchNeighbors(context.Context) (<-chan struct{}, error) {
	return nil, errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) RouteLookup(networkinstance.Ref, netip.Addr) (map[string]any, error) {
	return nil, errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) AddressIsLocal(networkinstance.Ref, netip.Addr) (bool, error) {
	return false, nil
}

func (*fakeConformanceIfaceBackend) ListKernelRoutes(networkinstance.Ref, string, int) ([]KernelRoute, error) {
	return nil, nil
}

func (*fakeConformanceIfaceBackend) ResetCounters(string) error {
	return ErrCountersNotResettable
}

func (*fakeConformanceIfaceBackend) BridgeAddPort(string, string) error {
	return nil
}

func (*fakeConformanceIfaceBackend) BridgeDelPort(string) error {
	return nil
}

func (*fakeConformanceIfaceBackend) BridgeSetSTP(string, bool) error {
	return nil
}

func (*fakeConformanceIfaceBackend) CreateBond(BondSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) UpdateBond(BondSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) BondAddMember(string, string, BondSpec) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) BondDelMember(string) error {
	return errors.New("not supported")
}

func (*fakeConformanceIfaceBackend) SetupMirror(string, string, bool, bool) error {
	return nil
}

func (*fakeConformanceIfaceBackend) RemoveMirror(string) error {
	return nil
}

func (*fakeConformanceIfaceBackend) ListMirrors() ([]MirrorState, error) {
	return nil, nil
}

func (*fakeConformanceIfaceBackend) ReplaceIPv6RPF([]RPFCheck) error {
	return nil
}

func (*fakeConformanceIfaceBackend) ReplaceIPv4RPF([]RPFCheck) error {
	return nil
}

func (*fakeConformanceIfaceBackend) ReplaceMPLSInput([]string) error {
	return nil
}

func (*fakeConformanceIfaceBackend) StartMonitor(ze.EventBus) error {
	return nil
}

func (*fakeConformanceIfaceBackend) StopMonitor() {}

func (*fakeConformanceIfaceBackend) Close() error {
	return nil
}

type ifaceLinkObservation struct {
	Name      string
	Type      string
	MTU       int
	State     string
	Addresses []string
}

func (b *fakeConformanceIfaceBackend) snapshot() []ifaceLinkObservation {
	b.mu.RLock()
	defer b.mu.RUnlock()
	names := slices.Sorted(maps.Keys(b.ifaces))
	out := make([]ifaceLinkObservation, 0, len(names))
	for _, name := range names {
		entry := b.ifaces[name]
		addrs := slices.Clone(entry.addresses)
		slices.Sort(addrs)
		out = append(out, ifaceLinkObservation{
			Name:      entry.name,
			Type:      entry.linkType,
			MTU:       entry.mtu,
			State:     entry.state,
			Addresses: addrs,
		})
	}
	return out
}

type conformanceIfaceBus struct{}

var _ ze.EventBus = conformanceIfaceBus{}

func (conformanceIfaceBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (conformanceIfaceBus) Subscribe(_, _ string, _ func(any)) func() {
	return func() {}
}

type ifaceConformanceHarness struct {
	fake              *fakeConformanceIfaceBackend
	engineEnd         net.Conn
	pluginEnd         net.Conn
	mux               *rpc.MuxConn
	bridge            *rpc.DirectBridge
	done              chan int
	started           bool
	stateMu           sync.Mutex
	stateData         map[string][]byte
	origBackends      map[string]func() (Backend, error)
	origActiveBackend Backend
	origActiveName    string
	origActiveGen     uint64
	origTracker       *rateTracker
	origPPPoE         *pppoeClientSet
	origRA            *dnssource.Follower
	origBus           ze.EventBus
	origAddrTrigger   func()
	origDevTrigger    func()
	origResolverBound bool
	origResolverUnsub []func()
	closeOnce         sync.Once
	closeErr          error
}

func newIfaceConformanceHarness() *ifaceConformanceHarness {
	fake := newFakeConformanceIfaceBackend()

	backendsMu.Lock()
	origBackends := maps.Clone(backends)
	origActiveBackend := activeBackend
	origActiveName := activeBackendName
	origActiveGen := activeBackendGeneration
	backends = map[string]func() (Backend, error){
		conformanceIfaceBackendName: func() (Backend, error) {
			return fake, nil
		},
	}
	activeBackend = nil
	activeBackendName = ""
	activeBackendGeneration++
	backendsMu.Unlock()

	origTracker := globalTracker.Swap(nil)
	origPPPoE := globalPPPoEClients.Swap(nil)
	origRA := raLearned.Swap(nil)
	origBus := GetEventBus()

	addressOwnerMu.Lock()
	origAddrTrigger := addressOwnerTrigger
	addressOwnerTrigger = nil
	addressOwnerMu.Unlock()

	deviceOwnerMu.Lock()
	origDevTrigger := deviceOwnerTrigger
	deviceOwnerTrigger = nil
	deviceOwnerMu.Unlock()

	globalResolver.mu.Lock()
	origResolverBound := globalResolver.bound
	origResolverUnsub := globalResolver.unsub
	globalResolver.bound = true
	globalResolver.unsub = nil
	globalResolver.mu.Unlock()

	SetEventBus(conformanceIfaceBus{})

	engineEnd, pluginEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	h := &ifaceConformanceHarness{
		fake:              fake,
		engineEnd:         engineEnd,
		pluginEnd:         pluginEnd,
		mux:               rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:            bridge,
		done:              make(chan int, 1),
		stateData:         make(map[string][]byte),
		origBackends:      origBackends,
		origActiveBackend: origActiveBackend,
		origActiveName:    origActiveName,
		origActiveGen:     origActiveGen,
		origTracker:       origTracker,
		origPPPoE:         origPPPoE,
		origRA:            origRA,
		origBus:           origBus,
		origAddrTrigger:   origAddrTrigger,
		origDevTrigger:    origDevTrigger,
		origResolverBound: origResolverBound,
		origResolverUnsub: origResolverUnsub,
	}
	bridge.SetDispatchRPC(h.handleEngineRPC)
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h
}

func (h *ifaceConformanceHarness) handleEngineRPC(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	switch method {
	case rpc.MethodStateGet:
		var in rpc.StateInput
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, err
		}
		h.stateMu.Lock()
		val, ok := h.stateData[in.Key]
		h.stateMu.Unlock()
		if !ok {
			return json.Marshal(rpc.StateOutput{Status: rpc.StateAbsent})
		}
		return json.Marshal(rpc.StateOutput{Status: rpc.StateOK, Data: slices.Clone(val)})
	case rpc.MethodStatePut:
		var in rpc.StateInput
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, err
		}
		h.stateMu.Lock()
		h.stateData[in.Key] = slices.Clone(in.Data)
		h.stateMu.Unlock()
		return json.Marshal(rpc.StateOutput{Status: rpc.StateOK})
	case rpc.MethodStateRemove:
		var in rpc.StateInput
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, err
		}
		h.stateMu.Lock()
		delete(h.stateData, in.Key)
		h.stateMu.Unlock()
		return json.Marshal(rpc.StateOutput{Status: rpc.StateOK})
	case rpc.MethodReportIssue, rpc.MethodMetricsPublish, rpc.MethodEmitEvent,
		rpc.MethodSubscribeEvents, rpc.MethodUnsubscribeEvents:
		return json.RawMessage("{}"), nil
	default:
		return nil, fmt.Errorf("interface conformance: unexpected engine RPC %q", method)
	}
}

func (h *ifaceConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runEngine(conn)
}

func (h *ifaceConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := encodeConformanceSections(tree)
	if err != nil {
		return err
	}
	if !h.started {
		if err := h.performStartup(ctx, sections); err != nil {
			return err
		}
		h.started = true
		return nil
	}
	return h.performReload(ctx, sections, tree)
}

func (h *ifaceConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      "interface",
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, callbackConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, methodDeclareCapabilities); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, callbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, methodEngineReady); err != nil {
		return err
	}
	if err := h.waitBridgeReady(ctx); err != nil {
		return err
	}
	if _, err := h.bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return nil
}

func (h *ifaceConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	newRaw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal new interface section: %w", err)
	}
	diffSections := []rpc.ConfigDiffSection{
		{
			Root:    configRootInterface,
			Changed: string(newRaw),
		},
	}
	if err := h.callVerifyOrApply(ctx, callbackConfigApply, &rpc.ConfigApplyInput{Sections: diffSections}); err != nil {
		return err
	}
	commitInput := map[string]any{"transaction-id": conformanceTxID}
	if _, err := h.sendCallback(ctx, callbackConfigCommitted, commitInput); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	completeInput := &rpc.ConfigCompleteInput{
		TransactionID: conformanceTxID,
		Accepted:      true,
		DeadlineMS:    time.Now().Add(conformancePipeTimeout).UnixMilli(),
	}
	if _, err := h.sendCallback(ctx, callbackConfigComplete, completeInput); err != nil {
		return fmt.Errorf("config-complete: %w", err)
	}
	return nil
}

func (h *ifaceConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
	var raw json.RawMessage
	if params != nil {
		encoded, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("marshal %s: %w", method, err)
		}
		raw = encoded
	}
	return h.bridge.SendCallback(ctx, method, raw)
}

func (h *ifaceConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
	raw, err := h.sendCallback(ctx, method, params)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	if len(raw) == 0 {
		return nil
	}
	var out rpc.ConfigApplyOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("%s unmarshal output: %w", method, err)
	}
	if out.Status == rpc.StatusError {
		return fmt.Errorf("%s refused: %s", method, out.Error)
	}
	return nil
}

func (h *ifaceConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected method %q, got %q", want, req.Method)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *ifaceConformanceHarness) expectOK(ctx context.Context, want string) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected method %q, got %q", want, req.Method)
		}
		return h.mux.SendOK(ctx, req.ID)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *ifaceConformanceHarness) waitBridgeReady(ctx context.Context) error {
	ticker := time.NewTicker(conformanceReadyPollInterval)
	defer ticker.Stop()
	for !h.bridge.Ready() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

// Observe returns the sorted dummy interfaces, MTUs, states, and addresses on the fake backend.
func (h *ifaceConformanceHarness) Observe(_ context.Context) (any, error) {
	return h.fake.snapshot(), nil
}

// Close shuts down runEngine and restores all package-level interface state and backends.
func (h *ifaceConformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		h.bridge.CloseCallbacks()
		if err := h.mux.Close(); err != nil {
			if !errors.Is(err, net.ErrClosed) {
				if !errors.Is(err, io.EOF) {
					h.closeErr = err
				}
			}
		}
		_ = h.engineEnd.Close()
		_ = h.pluginEnd.Close()
		timer := time.NewTimer(conformancePipeTimeout)
		defer timer.Stop()
		select {
		case <-h.done:
		case <-timer.C:
			if h.closeErr == nil {
				h.closeErr = errors.New("timed out waiting for plugin engine shutdown")
			}
		}

		globalTracker.Store(h.origTracker)
		globalPPPoEClients.Store(h.origPPPoE)
		raLearned.Store(h.origRA)
		SetEventBus(h.origBus)
		setAddressOwnerReconcileTrigger(h.origAddrTrigger)
		setDeviceOwnerReconcileTrigger(h.origDevTrigger)

		globalResolver.mu.Lock()
		globalResolver.bound = h.origResolverBound
		globalResolver.unsub = h.origResolverUnsub
		globalResolver.mu.Unlock()

		backendsMu.Lock()
		backends = h.origBackends
		activeBackend = h.origActiveBackend
		activeBackendName = h.origActiveName
		activeBackendGeneration = h.origActiveGen
		backendsMu.Unlock()
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal interface config: %w", err)
	}
	return []rpc.ConfigSection{
		{Root: configRootInterface, Data: string(raw)},
		{Root: configRootClassOfService, Data: "{}"},
		{Root: configRootPolicy, Data: "{}"},
		{Root: networkinstance.ConfigRoot, Data: "{}"},
	}, nil
}
