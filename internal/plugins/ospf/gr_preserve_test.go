// VALIDATES: the RFC 5187 sec 3.1 / sec 3.2 OSPFv3 preservation across a restart -- the
// LSA-ID -> prefix correspondence for redistributed External LSAs (AC-10) and the OSPFv3
// Interface ID per interface (AC-9) are captured, persisted, and restored so re-originated
// LSAs carry the same identifiers as before the restart.
// PREVENTS: network churn (a prefix re-originated under a different LSA-ID) or a silently
// terminated restart (a renumbered Interface ID mismatching neighbor adjacency state).
package ospf

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	ospftypes "github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

// TestLSAIDPrefixCorrespondencePreserved (AC-10, A-12, R-7): a redistributed IPv6 prefix's
// arbitrary 32-bit LSA ID survives capture -> persist form -> restore into a fresh engine.
func TestLSAIDPrefixCorrespondencePreserved(t *testing.T) {
	src := newEngineWithCodecAF(nil, v6Codec{}, afIPv6Unicast)
	pfx := netip.MustParsePrefix("2001:db8:1::/48")
	src.redistV6[pfx] = v6SummaryLSID(77)

	captured := src.capturePrefixLSIDs()
	if captured[pfx.String()] != 77 {
		t.Fatalf("capturePrefixLSIDs: got %v want lsid 77 for %s", captured, pfx)
	}

	// Simulate the restart: a fresh engine restores the map.
	dst := newEngineWithCodecAF(nil, v6Codec{}, afIPv6Unicast)
	dst.restorePrefixLSIDs(captured)
	if got := dst.redistV6[pfx]; got != v6SummaryLSID(77) {
		t.Fatalf("restorePrefixLSIDs: prefix %s got LSID %v want %v", pfx, got, v6SummaryLSID(77))
	}
}

type grHelloTransport struct {
	Transport
	hellos chan []byte
}

func (r *grHelloTransport) SendPacket(name string, dst netip.Addr, payload []byte) error {
	if header, err := (v6Codec{}).DecodeHeader(payload); err == nil && header.Type == PacketTypeHello {
		select {
		case r.hellos <- append([]byte(nil), payload...):
		default:
		}
	}
	return r.Transport.SendPacket(name, dst, payload)
}

// Restored protocol identity must reach the wire and native SPF even when the
// transport uses another kernel index, including after restart suppression ends.
func TestInterfaceIDPreservedAcrossRestart(t *testing.T) {
	const iface = "gr-test"
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"gr-test":{"area":"0","network-type":"point-to-point"}}}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	backend := &fakeV6Backend{nextIdx: 40}
	recorder := &grHelloTransport{Transport: ospfv3transport.New(backend), hellos: make(chan []byte, 2)}
	eng := newEngineWithCodecAF(recorder, v6Codec{}, afIPv6Unicast)
	t.Cleanup(eng.shutdown)
	// Keep installation local to this fixture; the production engine still drives
	// enrollment, packet dispatch, neighbor events and native LSA origination.
	eng.spf.Stop()
	eng.setConfig(cfg)
	eng.state = newFakeGRStore()
	protocolID := interfaceIndex(iface) + 1000
	peer := ospftypes.RouterID{10, 0, 0, 2}
	fact := restartFact{
		Restarting: true, GraceEndUnix: time.Now().Add(5 * time.Minute).Unix(),
		Reason: grReasonReload, Expected: []string{peer.String()},
		InterfaceIDs: map[string]uint32{iface: protocolID},
	}
	if err := writeRestartFact(context.Background(), eng.state, eng.grFactKey(), fact); err != nil {
		t.Fatal(err)
	}
	if err := eng.openInterfaces(); err != nil {
		t.Fatal(err)
	}
	if !eng.gr.inRestart() {
		t.Fatal("active restart fact did not suppress origination")
	}
	eng.mu.Lock()
	runtime := eng.interfaces[iface]
	eng.mu.Unlock()
	checkHello := func() {
		t.Helper()
		if runtime == nil {
			t.Fatal("configured interface was not enrolled")
		}
		if err := runtime.SendHello(); err != nil {
			t.Fatal(err)
		}
		select {
		case payload := <-recorder.hellos:
			hello, err := (v6Codec{}).DecodeHello(payload)
			if err != nil || hello.InterfaceID != protocolID {
				t.Fatalf("emitted Hello identity = %d, want restored %d: %v", hello.InterfaceID, protocolID, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no native Hello emitted")
		}
	}
	checkHello()
	backend.mu.Lock()
	kernelID := backend.handles[iface].ifindex
	backend.mu.Unlock()
	if uint32(kernelID) == protocolID {
		t.Fatal("fixture must use distinct kernel and protocol identifiers")
	}
	area := ospftypes.BackboneArea
	src, dst := netip.MustParseAddr("fe80::2"), netip.MustParseAddr("ff02::5")
	opts := ospfv3types.OptE | ospfv3types.OptV6 | ospfv3types.OptR
	dispatchHelloV6(t, eng, kernelID, peer, area, src, dst, ospfv3packet.Hello{
		InterfaceID: 22, Priority: 1, Options: opts,
		HelloInterval: DefaultHelloInterval, RouterDeadInterval: DefaultDeadInterval,
		Neighbors: []ospfv3types.RouterID{ospfv3types.RouterID(cfg.RouterID)},
	})
	dispatchDBDescV6(t, eng, kernelID, peer, area, src, dst, ospfv3packet.DBDesc{
		InterfaceMTU: 1500, Options: opts, DDSequence: 7,
		Flags: ospfv3packet.DDFlagInit | ospfv3packet.DDFlagMore | ospfv3packet.DDFlagMaster,
	})
	dispatchDBDescV6(t, eng, kernelID, peer, area, src, dst, ospfv3packet.DBDesc{
		InterfaceMTU: 1500, Options: opts, DDSequence: 8, Flags: ospfv3packet.DDFlagMaster,
	})
	if row, ok := eng.neighbors.Lookup(iface, peer); !ok || row.State != neighborStateFull {
		t.Fatalf("neighbor through kernel index did not reach Full: %+v", row)
	}
	if eng.gr.inRestart() {
		t.Fatal("Full adjacency did not end restart suppression")
	}
	// The local Router-LSA comes from the production exit/origination path, not
	// a fixture whose Interface ID could accidentally match the neighbor config.
	remote := v6SelfLSA(ospfv3packet.LSA{
		Header: v6OriginHeader(ospfv3types.LSTypeRouter, ospfv3types.LinkStateID{}, peer, ospftypes.InitialSequenceNumber, false),
		Router: &ospfv3packet.RouterLSA{Options: opts, Links: []ospfv3packet.RouterLink{{
			Type: ospfv3packet.RouterLinkTypeP2P, Metric: 10, InterfaceID: 22,
			NeighborInterfaceID: ospfv3types.InterfaceID(protocolID), NeighborRouterID: ospfv3types.RouterID(cfg.RouterID),
		}}},
	})
	if !eng.lsdb.Install(area, remote) {
		t.Fatal("install remote Router-LSA")
	}
	prefix := netip.MustParsePrefix("2001:db8:42::/64")
	installV6IntraPrefix(t, eng.lsdb, area, peer, prefix.String())
	loc := locrib.NewRIB()
	computer := ospfspf.NewComputer(ospfspf.Config{
		Source: eng.lsdb, Root: cfg.RouterID, Areas: []ospftypes.AreaID{area},
		Strategy: v6Strategy{eng: eng}, Installer: ospfspf.NewInstallerFamily(loc, family.IPv6Unicast),
	})
	t.Cleanup(computer.Stop)
	computer.Run()
	if route, ok := loc.Best(family.IPv6Unicast, prefix); !ok || route.NextHop != src || route.Interface != iface || !route.OnLink {
		t.Fatalf("native route lost restored adjacency scope after restart: %+v", route)
	}
	checkHello()
}

// TestLSIDRoundTrip guards the uint32 <-> LinkStateID conversion the preservation maps use.
func TestLSIDRoundTrip(t *testing.T) {
	for _, v := range []uint32{0, 1, 77, 0xFFFFFFFF} {
		if got := lsidToUint32(v6SummaryLSID(v)); got != v {
			t.Fatalf("lsidToUint32(v6SummaryLSID(%d)) = %d", v, got)
		}
	}
	_ = ospftypes.LinkStateID{}
}

func TestGRHelperContentChangeReleasesManagerLock(t *testing.T) {
	eng := newEngineWithCodecAF(nil, v6Codec{}, afIPv6Unicast)
	eng.gr.configure(gracefulRestartConfig{StrictLSAChecking: true})
	eng.running["gr-test"] = interfaceConfig{Name: "gr-test", AreaID: ospftypes.BackboneArea}
	key := helperKey{iface: "gr-test", router: ospftypes.RouterID{10, 0, 0, 2}}
	eng.gr.helperEnter(key, graceReceived{gracePeriod: 120}, false, netip.MustParseAddr("fe80::2"), 22)
	done := make(chan struct{})
	go func() {
		eng.gr.onContentChange(ospftypes.BackboneArea, ospftypes.LSType(ospfv3types.LSTypeRouter))
		close(done)
	}()
	select {
	case <-done:
		t.Cleanup(eng.shutdown)
	case <-time.After(5 * time.Second):
		eng.cancel()
		t.Fatal("helper content-change callback deadlocked during topology lookup")
	}
	if eng.gr.isHelping(key.iface, key.router) {
		t.Fatal("topology change did not terminate the affected helper session")
	}
}

func TestGRHelperStaleExitPreservesReplacement(t *testing.T) {
	eng := newEngineWithCodecAF(nil, v6Codec{}, afIPv6Unicast)
	t.Cleanup(eng.shutdown)
	key := helperKey{iface: "gr-test", router: ospftypes.RouterID{10, 0, 0, 2}}
	eng.gr.helperEnter(key, graceReceived{gracePeriod: 120}, false, netip.MustParseAddr("fe80::2"), 22)
	eng.gr.mu.Lock()
	old := eng.gr.helping[key]
	eng.gr.mu.Unlock()
	eng.gr.helperExit(key, old, grExitFlushed)
	eng.gr.helperEnter(key, graceReceived{gracePeriod: 120}, false, netip.MustParseAddr("fe80::2"), 22)
	// An already-computed topology-change decision belongs to the old session.
	eng.gr.helperExit(key, old, grExitTopologyChange)
	if !eng.gr.isHelping(key.iface, key.router) {
		t.Fatal("stale topology-change exit removed a new helper session")
	}
}

type rebindEngineDataplane struct {
	mu       sync.Mutex
	steps    []string
	policies map[sharedPolicyKey]dataplane.SPParams
	sas      map[sharedStateKey]dataplane.SAParams
}

func newRebindEngineDataplane() *rebindEngineDataplane {
	return &rebindEngineDataplane{
		policies: make(map[sharedPolicyKey]dataplane.SPParams),
		sas:      make(map[sharedStateKey]dataplane.SAParams),
	}
}

func (d *rebindEngineDataplane) record(s string) {
	d.mu.Lock()
	d.steps = append(d.steps, s)
	d.mu.Unlock()
}

func (d *rebindEngineDataplane) clearSteps() {
	d.mu.Lock()
	d.steps = nil
	d.mu.Unlock()
}

func (d *rebindEngineDataplane) snapshotSteps() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.steps)
}

func (d *rebindEngineDataplane) ListSAs(uint32) ([]dataplane.SAInfo, error) {
	return nil, dataplane.ErrNotSupported
}

func (d *rebindEngineDataplane) ListPolicies() ([]dataplane.PolicyInfo, error) {
	return nil, nil
}

func (d *rebindEngineDataplane) InstallSA(p dataplane.SAParams) error {
	d.mu.Lock()
	d.sas[newSharedStateKey(p.SPI, p.Dst, p.Proto)] = p
	d.steps = append(d.steps, fmt.Sprintf("install-sa:%s", p.Dst))
	d.mu.Unlock()
	return nil
}

func (d *rebindEngineDataplane) RemoveSA(spi uint32, dst net.IP, proto uint8) error {
	d.mu.Lock()
	delete(d.sas, newSharedStateKey(spi, dst, proto))
	d.steps = append(d.steps, fmt.Sprintf("remove-sa:%s", dst))
	d.mu.Unlock()
	return nil
}

func (d *rebindEngineDataplane) InstallPolicy(p dataplane.SPParams) error {
	d.mu.Lock()
	d.policies[sharedPolicyKey{dir: p.Dir, ifindex: p.IfIndex, role: p.Role}] = p
	d.steps = append(d.steps, fmt.Sprintf("install-policy:%d:%d", p.IfIndex, p.Role))
	d.mu.Unlock()
	return nil
}

func (d *rebindEngineDataplane) RemovePolicyParams(p dataplane.SPParams) error {
	d.mu.Lock()
	delete(d.policies, sharedPolicyKey{dir: p.Dir, ifindex: p.IfIndex, role: p.Role})
	d.steps = append(d.steps, fmt.Sprintf("remove-policy:%d:%d", p.IfIndex, p.Role))
	d.mu.Unlock()
	return nil
}

type rebindEngineHandle struct {
	ifindex  int
	src      netip.Addr
	recv     chan ospfv3transport.RawPacket
	recvOnce sync.Once
	closed   bool
	dp       *rebindEngineDataplane
	sendsMu  sync.Mutex
	sends    [][]byte
}

func (h *rebindEngineHandle) IfIndex() int                { return h.ifindex }
func (h *rebindEngineHandle) LinkLocalSource() netip.Addr { return h.src }
func (h *rebindEngineHandle) JoinAllDRouters() error      { return nil }
func (h *rebindEngineHandle) LeaveAllDRouters() error     { return nil }
func (h *rebindEngineHandle) DiscardQueued() error {
	h.dp.record(fmt.Sprintf("discard:%d", h.ifindex))
	return nil
}
func (h *rebindEngineHandle) JoinAllSPFRouters() error {
	h.dp.record(fmt.Sprintf("join:%d", h.ifindex))
	return nil
}
func (h *rebindEngineHandle) Recv() <-chan ospfv3transport.RawPacket {
	h.recvOnce.Do(func() {
		h.dp.record(fmt.Sprintf("recv:%d", h.ifindex))
	})
	return h.recv
}
func (h *rebindEngineHandle) Send(_, _ netip.Addr, payload []byte) error {
	h.sendsMu.Lock()
	h.sends = append(h.sends, append([]byte(nil), payload...))
	h.sendsMu.Unlock()
	return nil
}
func (h *rebindEngineHandle) Close() error {
	if !h.closed {
		h.closed = true
		h.dp.record(fmt.Sprintf("close:%d", h.ifindex))
		close(h.recv)
	}
	return nil
}

type rebindEngineBackend struct {
	mu      sync.Mutex
	idx     int
	handles []*rebindEngineHandle
	dp      *rebindEngineDataplane
}

func (b *rebindEngineBackend) ControlIndex(string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.idx, nil
}

func (b *rebindEngineBackend) OpenInterface(string, ospfv3transport.DropRecorder) (ospfv3transport.InterfaceHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dp.record(fmt.Sprintf("open:%d", b.idx))
	h := &rebindEngineHandle{
		ifindex: b.idx,
		src:     netip.MustParseAddr("fe80::1"),
		recv:    make(chan ospfv3transport.RawPacket, 4),
		dp:      b.dp,
	}
	b.handles = append(b.handles, h)
	return h, nil
}

// VALIDATES: spec-vpp-failure-lifecycle AC-32 -- rebinding a recreated TAP
// preserves the OSPFv3 Interface ID in grInterfaceID, Hellos, and LSAs across
// the moved callback, installs RequireSocketIPsec, SAs, and policies for the new
// ifindex BEFORE starting the new socket reader, and removes the old ifindex's
// IPsec policies ONLY AFTER the old socket is retired.
func TestRebindKeepsInterfaceID(t *testing.T) {
	cfg := ipsecV6Config(t, "")
	dp := newRebindEngineDataplane()
	shared := newSharedIPsecDataplane(func() (ipsecDataplane, error) { return dp, nil })
	backend := &rebindEngineBackend{idx: 10, dp: dp}

	v6tr := ospfv3transport.New(backend)
	eng := newEngineWithCodecAF(v6tr, v6Codec{}, afIPv6Unicast)
	t.Cleanup(eng.shutdown)
	eng.spf.Stop()

	inst := newIPsecInstaller(nil, nil)
	inst.dpSource = shared.open
	inst.reqIDs = shared
	inst.setTransportSource(v6tr.InterfaceSource)
	inst.setSocketProtector(func(name string, want dataplane.SocketIPsec) error {
		_, idx, ok := v6tr.InterfaceSource(name)
		if !ok {
			t.Fatalf("InterfaceSource(%s) unavailable during SetSecurer", name)
		}
		dp.record(fmt.Sprintf("require-socket:%d:proto=%d", idx, want.Proto))
		return nil
	})
	eng.installIPsecHooks(inst)
	eng.setConfig(cfg)
	if err := eng.openInterfaces(); err != nil {
		t.Fatalf("openInterfaces: %v", err)
	}

	eng.mu.Lock()
	rt := eng.interfaces["eth0"]
	eng.mu.Unlock()
	if rt == nil {
		t.Fatal("eth0 runtime not created")
	}
	initialID := rt.DetailSnapshot().InterfaceID
	if initialID == 0 {
		t.Fatal("initial Interface ID must be non-zero")
	}
	if err := rt.SendHello(); err != nil {
		t.Fatalf("initial SendHello: %v", err)
	}
	hOld := backend.handles[0]
	hOld.sendsMu.Lock()
	if len(hOld.sends) == 0 {
		hOld.sendsMu.Unlock()
		t.Fatal("no initial Hello sent")
	}
	hOldHello, err := (v6Codec{}).DecodeHello(hOld.sends[0])
	hOld.sendsMu.Unlock()
	if err != nil || hOldHello.InterfaceID != initialID {
		t.Fatalf("initial Hello InterfaceID = %d (err=%v), want %d", hOldHello.InterfaceID, err, initialID)
	}

	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		if slices.Contains(dp.snapshotSteps(), "recv:10") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("initial socket reader did not start")
		}
	}
	dp.clearSteps()

	// Simulate VPP TAP recreation under new kernel ifindex 20.
	backend.mu.Lock()
	backend.idx = 20
	backend.mu.Unlock()
	if err := v6tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("rebind HandleLinkUp: %v", err)
	}
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		if slices.Contains(dp.snapshotSteps(), "recv:20") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rebound socket reader did not start")
		}
	}

	// 1. Interface ID stayed identical in grInterfaceID, Hello, and LSDB topology.
	if got := eng.grInterfaceID("eth0"); got != initialID {
		t.Fatalf("grInterfaceID(eth0) = %d after rebind, want %d", got, initialID)
	}
	topo := eng.lsdbTopology()
	if len(topo) != 1 || topo[0].InterfaceID != initialID {
		t.Fatalf("lsdbTopology InterfaceID = %+v, want %d", topo, initialID)
	}
	if err := rt.SendHello(); err != nil {
		t.Fatalf("post-rebind SendHello: %v", err)
	}
	hNew := backend.handles[1]
	hNew.sendsMu.Lock()
	if len(hNew.sends) == 0 {
		hNew.sendsMu.Unlock()
		t.Fatal("no Hello sent on rebound socket")
	}
	hNewHello, err := (v6Codec{}).DecodeHello(hNew.sends[0])
	hNew.sendsMu.Unlock()
	if err != nil || hNewHello.InterfaceID != initialID {
		t.Fatalf("post-rebind Hello InterfaceID = %d (err=%v), want preserved %d", hNewHello.InterfaceID, err, initialID)
	}

	// 2. Strict IPsec and socket ordering.
	steps := dp.snapshotSteps()
	idxOf := func(want string) int {
		i := slices.Index(steps, want)
		if i < 0 {
			t.Fatalf("missing step %q in %v", want, steps)
		}
		return i
	}
	iReqNew := idxOf(fmt.Sprintf("require-socket:20:proto=%d", dataplane.ProtoESP))
	iPolNewCatchAll := idxOf(fmt.Sprintf("install-policy:20:%d", dataplane.PolicyRoleOSPFCatchAll))
	iPolNewProtect := idxOf(fmt.Sprintf("install-policy:20:%d", dataplane.PolicyRoleOSPF))
	iJoinNew := idxOf("join:20")
	iRecvNew := idxOf("recv:20")
	iCloseOld := idxOf("close:10")
	iRemOldProtect := idxOf(fmt.Sprintf("remove-policy:10:%d", dataplane.PolicyRoleOSPF))
	iRemOldCatchAll := idxOf(fmt.Sprintf("remove-policy:10:%d", dataplane.PolicyRoleOSPFCatchAll))

	if iReqNew >= iPolNewCatchAll || iPolNewCatchAll >= iPolNewProtect || iPolNewProtect >= iJoinNew || iJoinNew >= iRecvNew {
		t.Fatalf("SetSecurer -> join -> reader start order broken: %v", steps)
	}
	if iCloseOld >= iRemOldProtect || iRemOldProtect >= iRemOldCatchAll {
		t.Fatalf("old socket must retire before old IPsec policies are removed: %v", steps)
	}

	// 3. Old ifindex policies are gone while new ifindex policies and SAs remain installed.
	dp.mu.Lock()
	defer dp.mu.Unlock()
	for k := range dp.policies {
		if k.ifindex == 10 {
			t.Fatalf("stale old-ifindex policy still installed: %+v", k)
		}
	}
	if len(dp.policies) == 0 || len(dp.sas) != 3 {
		t.Fatalf("active IPsec state wrong after rebind: policies=%d sas=%d", len(dp.policies), len(dp.sas))
	}
}
