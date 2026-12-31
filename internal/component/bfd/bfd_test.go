// Design: docs/architecture/bfd.md -- forwarding plane reset on VPP restart
// Related: bfd.go -- runtimeState.startVPPWatcher, handleVPPReconnected, defaultIsVPPBacked

package bfd

import (
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

type busTopic struct {
	namespace string
	eventType string
}

// testEventBus is a thread-safe in-memory ze.EventBus supporting multiple
// subscribers per (namespace, eventType) for bfd package tests.
type testEventBus struct {
	mu     sync.Mutex
	nextID int
	subs   map[busTopic]map[int]func(any)
}

var _ ze.EventBus = (*testEventBus)(nil)

func newTestEventBus() *testEventBus {
	return &testEventBus{subs: make(map[busTopic]map[int]func(any))}
}

func (b *testEventBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	topic := busTopic{namespace: namespace, eventType: eventType}
	handlers := make([]func(any), 0, len(b.subs[topic]))
	for _, h := range b.subs[topic] {
		handlers = append(handlers, h)
	}
	b.mu.Unlock()
	for _, h := range handlers {
		h(payload)
	}
	return len(handlers), nil
}

func (b *testEventBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if handler == nil {
		return func() {}
	}
	b.mu.Lock()
	topic := busTopic{namespace: namespace, eventType: eventType}
	if b.subs[topic] == nil {
		b.subs[topic] = make(map[int]func(any))
	}
	id := b.nextID
	b.nextID++
	b.subs[topic][id] = handler
	b.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			if m := b.subs[topic]; m != nil {
				delete(m, id)
				if len(m) == 0 {
					delete(b.subs, topic)
				}
			}
			b.mu.Unlock()
		})
	}
}

func (b *testEventBus) subscriberCount(namespace, eventType string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs[busTopic{namespace: namespace, eventType: eventType}])
}

// fakeLoopTransport is an in-memory transport that lets tests inject BFD
// Control packets for multiple peers and interfaces on one Loop.
type fakeLoopTransport struct {
	mu      sync.Mutex
	stopped bool
	rx      chan transport.Inbound
	sent    chan transport.Outbound
}

func newFakeLoopTransport() *fakeLoopTransport {
	return &fakeLoopTransport{
		rx:   make(chan transport.Inbound, 32),
		sent: make(chan transport.Outbound, 64),
	}
}

func (f *fakeLoopTransport) Start() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped {
		return transport.ErrLoopbackStopped
	}
	return nil
}

func (f *fakeLoopTransport) Stop() error {
	f.mu.Lock()
	if f.stopped {
		f.mu.Unlock()
		return nil
	}
	f.stopped = true
	close(f.rx)
	f.mu.Unlock()
	return nil
}

func (f *fakeLoopTransport) Send(out transport.Outbound) error {
	f.mu.Lock()
	stopped := f.stopped
	f.mu.Unlock()
	if stopped {
		return transport.ErrLoopbackStopped
	}
	copied := transport.Outbound{
		To:        out.To,
		Local:     out.Local,
		VRF:       out.VRF,
		Interface: out.Interface,
		Mode:      out.Mode,
		Bytes:     append([]byte(nil), out.Bytes...),
	}
	select {
	case f.sent <- copied:
	default:
	}
	return nil
}

func (f *fakeLoopTransport) RX() <-chan transport.Inbound { return f.rx }

func (f *fakeLoopTransport) injectControl(t *testing.T, from, local netip.Addr, iface string, ctrl packet.Control) {
	t.Helper()
	pb := packet.Acquire()
	n := ctrl.WriteTo(pb.Data(), 0)
	payload := append([]byte(nil), pb.Data()[:n]...)
	packet.Release(pb)
	in := transport.Inbound{
		From:      from,
		Local:     local,
		VRF:       api.DefaultVRF,
		Interface: iface,
		Mode:      api.SingleHop,
		TTL:       255,
		Bytes:     payload,
	}
	f.mu.Lock()
	stopped := f.stopped
	f.mu.Unlock()
	require.False(t, stopped, "injectControl on stopped transport")
	f.rx <- in
}

// vppMockIfaceBackend is a minimal iface.Backend for testing defaultIsVPPBacked
// and BFD VPP Linux control device resolution.
type vppMockIfaceBackend struct {
	ifcomp.Backend
	links map[string]*ifcomp.InterfaceInfo
	lcp   map[int]ifcomp.LinuxControlDevice
}

var testVPPMock = &vppMockIfaceBackend{}

func (*vppMockIfaceBackend) Close() error { return nil }

func (b *vppMockIfaceBackend) GetLink(name string) (*ifcomp.InterfaceInfo, error) {
	info, ok := b.links[name]
	if !ok {
		return nil, ifcomp.ErrInterfaceNotFound
	}
	copyInfo := *info
	return &copyInfo, nil
}

func (b *vppMockIfaceBackend) ListInterfaces() ([]ifcomp.InterfaceInfo, error) {
	out := make([]ifcomp.InterfaceInfo, 0, len(b.links))
	for _, info := range b.links {
		out = append(out, *info)
	}
	return out, nil
}

func (b *vppMockIfaceBackend) LinuxControlDevice(index int) (ifcomp.LinuxControlDevice, error) {
	if dev, ok := b.lcp[index]; ok {
		return dev, nil
	}
	return ifcomp.LinuxControlDevice{}, ifcomp.ErrInterfaceNotFound
}

func loadVPPMockBackend(t *testing.T, links map[string]*ifcomp.InterfaceInfo, lcp map[int]ifcomp.LinuxControlDevice) {
	t.Helper()
	testVPPMock.links = links
	testVPPMock.lcp = lcp
	if !slices.Contains(ifcomp.RegisteredBackends(), vppBackendName) {
		require.NoError(t, ifcomp.RegisterBackend(vppBackendName, func() (ifcomp.Backend, error) {
			return testVPPMock, nil
		}))
	}
	require.NoError(t, ifcomp.LoadBackend(vppBackendName))
}

func setupVPPTestRuntime(t *testing.T) (*runtimeState, *fakeLoopTransport, *testEventBus, *pluginService) {
	t.Helper()
	state := newRuntimeState()
	ctrl := newFakeLoopTransport()
	state.linkIndexes = func() (map[string]int, error) { return map[string]int{}, nil }
	state.newSockets = func(_ loopKey, _ string, _ bool) (transport.Transport, transport.Transport) {
		return ctrl, nil
	}
	bus := newTestEventBus()
	stopWatcher := state.startVPPWatcher(bus)
	t.Cleanup(func() {
		stopWatcher()
		runtimeStateGuard.Lock()
		state.stopAll()
		runtimeStateGuard.Unlock()
	})

	cfg, err := parseSections([]sdk.ConfigSection{{
		Root: configRoot,
		Data: `{"bfd":{"enabled":"true"}}`,
	}})
	require.NoError(t, err)
	runtimeStateGuard.Lock()
	require.NoError(t, state.applyConfig(cfg))
	runtimeStateGuard.Unlock()

	return state, ctrl, bus, &pluginService{state: state}
}

func snapshotForPeer(t *testing.T, svc *pluginService, peer netip.Addr) api.SessionState {
	t.Helper()
	snap := svc.Snapshot()
	for i := range snap {
		if snap[i].Peer == peer.String() {
			return snap[i]
		}
	}
	t.Fatalf("no session snapshot for peer %s", peer)
	return api.SessionState{}
}

func awaitStateChange(t *testing.T, ch <-chan api.StateChange, wantState packet.State, wantDiag packet.Diag) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case sc, ok := <-ch:
			require.True(t, ok, "subscription channel closed while waiting for %v", wantState)
			if sc.Initial {
				continue
			}
			if sc.State == wantState && sc.Diag == wantDiag {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for state=%v diag=%v", wantState, wantDiag)
		}
	}
}

// VALIDATES: spec-vpp-failure-lifecycle Phase 6a (AC-39) and RFC 5880 Section 6.8.15 --
// on vpp/reconnected (form-2 restart), every VPP-backed BFD session still in Up
// or Init moves to Down (never AdminDown) with DiagForwardingPlaneReset (4) and
// notifies subscribed clients, while AdminDown and non-VPP sessions stay untouched.
// PREVENTS: stale VPP-backed sessions staying Up across a forced VPP restart until
// their detection timers expire, or resetting AdminDown or kernel-backed sessions.
func TestBFDForwardingPlaneResetOnFormTwoRestart(t *testing.T) {
	t.Run("vpp/reconnected resets only VPP-backed Up and Init sessions", func(t *testing.T) {
		state, ctrl, bus, svc := setupVPPTestRuntime(t)
		state.isVPPBacked = func(k api.Key) bool {
			return k.Interface != "kern0"
		}

		reqUp := api.SessionRequest{
			Peer: netip.MustParseAddr("192.0.2.10"), Local: netip.MustParseAddr("192.0.2.1"),
			Interface: "vpp0", VRF: api.DefaultVRF, Mode: api.SingleHop,
			DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
		}
		reqInit := api.SessionRequest{
			Peer: netip.MustParseAddr("192.0.2.11"), Local: netip.MustParseAddr("192.0.2.2"),
			Interface: "vpp1", VRF: api.DefaultVRF, Mode: api.SingleHop,
			DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
		}
		reqAdmin := api.SessionRequest{
			Peer: netip.MustParseAddr("192.0.2.12"), Local: netip.MustParseAddr("192.0.2.3"),
			Interface: "vpp2", VRF: api.DefaultVRF, Mode: api.SingleHop,
			DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
		}
		reqNonVPP := api.SessionRequest{
			Peer: netip.MustParseAddr("192.0.2.13"), Local: netip.MustParseAddr("192.0.2.4"),
			Interface: "kern0", VRF: api.DefaultVRF, Mode: api.SingleHop,
			DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
		}

		hUp, err := svc.EnsureSession(reqUp)
		require.NoError(t, err)
		hInit, err := svc.EnsureSession(reqInit)
		require.NoError(t, err)
		hAdmin, err := svc.EnsureSession(reqAdmin)
		require.NoError(t, err)
		hNonVPP, err := svc.EnsureSession(reqNonVPP)
		require.NoError(t, err)

		chUp := hUp.Subscribe()
		chInit := hInit.Subscribe()
		chAdmin := hAdmin.Subscribe()
		chNonVPP := hNonVPP.Subscribe()

		upSnap := snapshotForPeer(t, svc, reqUp.Peer)
		nonVPPSnap := snapshotForPeer(t, svc, reqNonVPP.Peer)

		ctrl.injectControl(t, reqUp.Peer, reqUp.Local, reqUp.Interface, packet.Control{
			Version: packet.Version, State: packet.StateInit, DetectMult: 3, Length: packet.MandatoryLen,
			MyDiscriminator: 0x1001, YourDiscriminator: upSnap.LocalDiscr,
			DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000,
		})
		awaitStateChange(t, chUp, packet.StateUp, packet.DiagNone)

		ctrl.injectControl(t, reqInit.Peer, reqInit.Local, reqInit.Interface, packet.Control{
			Version: packet.Version, State: packet.StateDown, DetectMult: 3, Length: packet.MandatoryLen,
			MyDiscriminator: 0x1002, YourDiscriminator: 0,
			DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000,
		})
		awaitStateChange(t, chInit, packet.StateInit, packet.DiagNone)

		require.NoError(t, hAdmin.Shutdown())
		awaitStateChange(t, chAdmin, packet.StateAdminDown, packet.DiagAdminDown)

		ctrl.injectControl(t, reqNonVPP.Peer, reqNonVPP.Local, reqNonVPP.Interface, packet.Control{
			Version: packet.Version, State: packet.StateInit, DetectMult: 3, Length: packet.MandatoryLen,
			MyDiscriminator: 0x1004, YourDiscriminator: nonVPPSnap.LocalDiscr,
			DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000,
		})
		awaitStateChange(t, chNonVPP, packet.StateUp, packet.DiagNone)

		_, err = bus.Emit(vppevents.Namespace, vppevents.EventReconnected, nil)
		require.NoError(t, err)

		awaitStateChange(t, chUp, packet.StateDown, packet.DiagForwardingPlaneReset)
		awaitStateChange(t, chInit, packet.StateDown, packet.DiagForwardingPlaneReset)

		upAfter := snapshotForPeer(t, svc, reqUp.Peer)
		assert.Equal(t, packet.StateDown.String(), upAfter.State)
		assert.Equal(t, packet.DiagForwardingPlaneReset.String(), upAfter.Diag)

		initAfter := snapshotForPeer(t, svc, reqInit.Peer)
		assert.Equal(t, packet.StateDown.String(), initAfter.State)
		assert.Equal(t, packet.DiagForwardingPlaneReset.String(), initAfter.Diag)

		adminAfter := snapshotForPeer(t, svc, reqAdmin.Peer)
		assert.Equal(t, packet.StateAdminDown.String(), adminAfter.State)
		assert.Equal(t, packet.DiagAdminDown.String(), adminAfter.Diag)

		nonVPPAfter := snapshotForPeer(t, svc, reqNonVPP.Peer)
		assert.Equal(t, packet.StateUp.String(), nonVPPAfter.State)
		assert.Equal(t, packet.DiagNone.String(), nonVPPAfter.Diag)

		select {
		case sc := <-chAdmin:
			t.Fatalf("AdminDown session emitted unexpected change: %+v", sc)
		default:
		}
		select {
		case sc := <-chNonVPP:
			t.Fatalf("non-VPP session emitted unexpected change: %+v", sc)
		default:
		}
	})

	t.Run("defaultIsVPPBacked checks active iface backend", func(t *testing.T) {
		prevBackend := ifcomp.ActiveBackendName()
		t.Cleanup(func() {
			_ = ifcomp.CloseBackend()
			if prevBackend != "" {
				_ = ifcomp.LoadBackend(prevBackend)
			}
		})
		require.NoError(t, ifcomp.CloseBackend())

		keyWithIface := api.Key{Peer: netip.MustParseAddr("192.0.2.10"), Interface: "vpp0", Mode: api.SingleHop}
		keyWithoutIface := api.Key{Peer: netip.MustParseAddr("192.0.2.11"), Mode: api.MultiHop}

		assert.False(t, defaultIsVPPBacked(keyWithIface), "absent iface backend must not match as VPP-backed")
		assert.False(t, defaultIsVPPBacked(keyWithoutIface), "absent iface backend must not match as VPP-backed")

		kernName := t.Name() + "-kernel"
		if !slices.Contains(ifcomp.RegisteredBackends(), kernName) {
			require.NoError(t, ifcomp.RegisterBackend(kernName, func() (ifcomp.Backend, error) {
				return &vppMockIfaceBackend{links: map[string]*ifcomp.InterfaceInfo{
					"vpp0": {Name: "vpp0", OsName: "vpp0", Index: 3, State: ifcomp.LinkStateUp},
				}}, nil
			}))
		}
		require.NoError(t, ifcomp.LoadBackend(kernName))
		assert.False(t, defaultIsVPPBacked(keyWithIface), "non-vpp backend must not match as VPP-backed")
		assert.False(t, defaultIsVPPBacked(keyWithoutIface), "non-vpp backend must not match as VPP-backed")

		testVPPMock.links = map[string]*ifcomp.InterfaceInfo{
			"vpp0": {Name: "vpp0", OsName: "vpp0", Index: 7, State: ifcomp.LinkStateUp},
		}
		testVPPMock.lcp = nil
		if !slices.Contains(ifcomp.RegisteredBackends(), vppBackendName) {
			require.NoError(t, ifcomp.RegisterBackend(vppBackendName, func() (ifcomp.Backend, error) {
				return testVPPMock, nil
			}))
		}
		require.NoError(t, ifcomp.LoadBackend(vppBackendName))
		assert.True(t, defaultIsVPPBacked(keyWithoutIface), "empty interface under active vpp backend must reset")
		assert.True(t, defaultIsVPPBacked(keyWithIface), "VPP-resolved interface must reset")
		assert.True(t, defaultIsVPPBacked(api.Key{Peer: netip.MustParseAddr("192.0.2.12"), Interface: "pending-vpp0", Mode: api.SingleHop}),
			"unresolved interface during VPP reconnect must still reset")
	})
}

// VALIDATES: VPP LCP integration (AC-36 / AC-39) -- canonicalRequest on the VPP
// backend resolves a logical interface to its Linux LCP TAP device name via
// iface.ResolveLinuxControl rather than VPP's OsName (e.g. host-eth1), and
// refuses interfaces lacking an LCP pair.
func TestBFDCanonicalRequestResolvesVPPLinuxControl(t *testing.T) {
	prevBackend := ifcomp.ActiveBackendName()
	t.Cleanup(func() {
		_ = ifcomp.CloseBackend()
		if prevBackend != "" {
			_ = ifcomp.LoadBackend(prevBackend)
		}
	})
	loadVPPMockBackend(t,
		map[string]*ifcomp.InterfaceInfo{
			"port0": {Name: "port0", OsName: "host-eth1", Index: 2, State: ifcomp.LinkStateUp},
			"port1": {Name: "port1", OsName: "host-eth2", Index: 3, State: ifcomp.LinkStateUp},
		},
		map[int]ifcomp.LinuxControlDevice{
			2: {Name: "port0", Index: 42},
		},
	)

	req, err := canonicalRequest(api.SessionRequest{
		Peer:      netip.MustParseAddr("10.100.1.3"),
		Local:     netip.MustParseAddr("10.100.1.10"),
		Interface: "port0",
		Mode:      api.SingleHop,
	}, nil)
	require.NoError(t, err)
	assert.Equal(t, "port0", req.Interface, "must resolve to Linux LCP TAP name, not VPP OsName host-eth1")

	_, err = canonicalRequest(api.SessionRequest{
		Peer:      netip.MustParseAddr("10.100.2.3"),
		Local:     netip.MustParseAddr("10.100.2.10"),
		Interface: "port1",
		Mode:      api.SingleHop,
	}, nil)
	require.Error(t, err, "VPP interface without an LCP pair must be refused instead of falling back to VPP OsName")
}

// VALIDATES: spec-vpp-failure-lifecycle Phase 6a (AC-39) -- vpp/adopted (form-1
// adoption of the same VPP process) preserves forwarding and does NOT subscribe
// to or reset live VPP-backed BFD sessions.
// PREVENTS: spurious BFD teardowns when Ze adopts a healthy VPP process.
func TestBFDAdoptedDoesNotResetForwardingPlane(t *testing.T) {
	state, ctrl, bus, svc := setupVPPTestRuntime(t)
	state.isVPPBacked = func(api.Key) bool { return true }

	assert.Zero(t, bus.subscriberCount(vppevents.Namespace, vppevents.EventAdopted),
		"startVPPWatcher must never subscribe to vpp/adopted")

	req := api.SessionRequest{
		Peer: netip.MustParseAddr("192.0.2.20"), Local: netip.MustParseAddr("192.0.2.1"),
		Interface: "vpp0", VRF: api.DefaultVRF, Mode: api.SingleHop,
		DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
	}
	h, err := svc.EnsureSession(req)
	require.NoError(t, err)
	ch := h.Subscribe()

	snap := snapshotForPeer(t, svc, req.Peer)
	ctrl.injectControl(t, req.Peer, req.Local, req.Interface, packet.Control{
		Version: packet.Version, State: packet.StateInit, DetectMult: 3, Length: packet.MandatoryLen,
		MyDiscriminator: 0x2001, YourDiscriminator: snap.LocalDiscr,
		DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000,
	})
	awaitStateChange(t, ch, packet.StateUp, packet.DiagNone)

	delivered, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, nil)
	require.NoError(t, err)
	assert.Zero(t, delivered, "no BFD handler should be subscribed to vpp/adopted")

	after := snapshotForPeer(t, svc, req.Peer)
	assert.Equal(t, packet.StateUp.String(), after.State)
	assert.Equal(t, packet.DiagNone.String(), after.Diag)
	select {
	case sc := <-ch:
		t.Fatalf("vpp/adopted emitted unexpected state change: %+v", sc)
	default:
	}
}
