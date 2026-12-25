// Design: docs/architecture/ospf/ospf-3-ip-transport.md -- table-filtered instance address events and vrffollow
// Design: docs/architecture/ospf/ospfv3-3-ipv6-transport.md -- named-instance IPv6 address events and vrffollow
// Design: docs/architecture/ospf/bfd-client.md -- per-VRF single-hop BFD SessionRequest.VRF
// Design: docs/architecture/ospf/ospf-ext-1-opaque-framework.md -- consumer-agnostic per-engine opaque dispatch
// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- per-VRF GR restart-fact key isolation
// Design: docs/architecture/ospf/ospf-12-auth.md -- process-wide shared RFC 7474 bootCounter
//
// VALIDATES: spec-vrf-4f Phase 3 (AC-2 / parent AC-23, AC-3 / parent AC-18, AC-6 / parent AC-10, AC-8):
//   - Named-instance OSPFv2 and OSPFv3 transports react strictly to instance-addr-added/removed
//     for their own routing table and ignore default addr-added/removed and other tables.
//   - vrffollow closes and reopens a named vrfOSPF's OSPFv2 and OSPFv3 transports when its VRF
//     device disappears or changes ifindex without disturbing the default instance, and stops
//     reacting after retire or shutdown.
//   - OSPFv2 and OSPFv3 BFD clients tag SessionRequest.VRF ("" for default, instance name for
//     named VRFs) and isolate BFD path failures per VRF even for identical neighbor addresses.
//   - Graceful Restart NVS keys stay isolated per VRF while default-instance keys remain verbatim,
//     consumer-agnostic opaque dispatch routes Grace-LSAs to the receiving VRF's engine while
//     suppressing default-only TE/RI/Ext consumers in named VRFs, and one shared bootCounter
//     increments zefs.KeyOSPFAuthBootCount once across VRFs.
//
// PREVENTS: cross-VRF address-event leakage, wedged sockets after VRF recreation, BFD sessions
// opening in the wrong VRF, GR state collisions across VRFs, default-only opaque consumers
// firing in named VRFs, and duplicate router-boot counter increments across VRFs.
package ospf

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	bfdpacket "github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/core/clock"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	ospfpacket "github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	ospftypes "github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
)

const (
	phase3IfaceRed     = "eth1"
	phase3IfaceDefault = "eth0"
	phase3VRFRed       = "red"
	phase3VRFBlue      = "blue"
	phase3TableRed     = uint32(1001)
	phase3TableBlue    = uint32(1002)
	phase3LinkLocal1   = "fe80::1"
	phase3LinkLocal2   = "fe80::2"
)

// phase3EventBus records subscriptions and dispatches events synchronously for
// deterministic unit tests. Safe for concurrent use.
type phase3EventBus struct {
	mu   sync.Mutex
	next int
	subs map[string]map[int]func(any)
}

func newPhase3EventBus() *phase3EventBus {
	return &phase3EventBus{subs: make(map[string]map[int]func(any))}
}

func (b *phase3EventBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	key := namespace + ":" + eventType
	handlers := make([]func(any), 0, len(b.subs[key]))
	for _, fn := range b.subs[key] {
		handlers = append(handlers, fn)
	}
	b.mu.Unlock()
	for _, fn := range handlers {
		fn(payload)
	}
	return len(handlers), nil
}

func (b *phase3EventBus) Subscribe(namespace, eventType string, fn func(any)) func() {
	b.mu.Lock()
	key := namespace + ":" + eventType
	if b.subs[key] == nil {
		b.subs[key] = make(map[int]func(any))
	}
	id := b.next
	b.next++
	b.subs[key][id] = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subs[key], id)
		b.mu.Unlock()
	}
}

func (b *phase3EventBus) fire(eventType, payload string) {
	_, _ = b.Emit(ifaceevents.Namespace, eventType, payload)
}

// controllableV4Backend lets tests fail/allow IPv4 socket opens and count open/close cycles.
type controllableV4Backend struct {
	mu          sync.Mutex
	failErr     error
	opens       int
	closes      int
	nextIdx     int
	failedOpens atomic.Int64
}

type controllableV4Handle struct {
	ifindex int
	recv    chan transport.RawPacket
	once    sync.Once
	onClose func()
}

func (h *controllableV4Handle) IfIndex() int                     { return h.ifindex }
func (h *controllableV4Handle) Send(netip.Addr, []byte) error    { return nil }
func (h *controllableV4Handle) Recv() <-chan transport.RawPacket { return h.recv }
func (h *controllableV4Handle) JoinAllSPFRouters() error         { return nil }
func (h *controllableV4Handle) JoinAllDRouters() error           { return nil }
func (h *controllableV4Handle) LeaveAllDRouters() error          { return nil }
func (h *controllableV4Handle) Close() error {
	h.once.Do(func() { close(h.recv); h.onClose() })
	return nil
}

func (b *controllableV4Backend) OpenInterface(_ string, _ transport.DropRecorder) (transport.InterfaceHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failErr != nil {
		b.failedOpens.Add(1)
		return nil, b.failErr
	}
	b.opens++
	b.nextIdx++
	return &controllableV4Handle{
		ifindex: b.nextIdx,
		recv:    make(chan transport.RawPacket, 4),
		onClose: func() {
			b.mu.Lock()
			b.closes++
			b.mu.Unlock()
		},
	}, nil
}

func (b *controllableV4Backend) setFail(err error) {
	b.mu.Lock()
	b.failErr = err
	b.mu.Unlock()
}

func (b *controllableV4Backend) counts() (opens, closes int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.opens, b.closes
}

// controllableV6Backend lets tests control the link-local source, fail opens, and
// count open/close cycles for OSPFv3 transports.
type controllableV6Backend struct {
	mu          sync.Mutex
	failErr     error
	src         netip.Addr
	opens       int
	closes      int
	nextIdx     int
	failedOpens atomic.Int64
}

type controllableV6Handle struct {
	ifindex int
	src     netip.Addr
	recv    chan ospfv3transport.RawPacket
	once    sync.Once
	onClose func()
}

func (h *controllableV6Handle) IfIndex() int                           { return h.ifindex }
func (h *controllableV6Handle) LinkLocalSource() netip.Addr            { return h.src }
func (h *controllableV6Handle) Send(_, _ netip.Addr, _ []byte) error   { return nil }
func (h *controllableV6Handle) Recv() <-chan ospfv3transport.RawPacket { return h.recv }
func (h *controllableV6Handle) JoinAllSPFRouters() error               { return nil }
func (h *controllableV6Handle) JoinAllDRouters() error                 { return nil }
func (h *controllableV6Handle) LeaveAllDRouters() error                { return nil }
func (h *controllableV6Handle) Close() error {
	h.once.Do(func() { close(h.recv); h.onClose() })
	return nil
}

func (b *controllableV6Backend) OpenInterface(_ string, _ ospfv3transport.DropRecorder) (ospfv3transport.InterfaceHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failErr != nil {
		b.failedOpens.Add(1)
		return nil, b.failErr
	}
	b.opens++
	b.nextIdx++
	return &controllableV6Handle{
		ifindex: b.nextIdx,
		src:     b.src,
		recv:    make(chan ospfv3transport.RawPacket, 4),
		onClose: func() {
			b.mu.Lock()
			b.closes++
			b.mu.Unlock()
		},
	}, nil
}

func (b *controllableV6Backend) setState(src netip.Addr, err error) {
	b.mu.Lock()
	b.src = src
	b.failErr = err
	b.mu.Unlock()
}

func (b *controllableV6Backend) counts() (opens, closes int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.opens, b.closes
}

func phase3WaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestOSPFFollowsAddressesOfItsInstance validates AC-2 (parent AC-23) and AC-6
// (parent AC-10): named-instance OSPFv2 and OSPFv3 transports react strictly to
// instance-addr-added/removed matching their own routing table, and vrffollow
// closes and reopens a named VRF's transports on VRF device index changes
// without disturbing the default instance.
func TestOSPFFollowsAddressesOfItsInstance(t *testing.T) {
	t.Run("ospfv2 instance follows only its own table address events", func(t *testing.T) {
		bus := newPhase3EventBus()

		defaultBackend := &controllableV4Backend{}
		defaultEng, err := newEngineForInstance(transport.New(defaultBackend), v4Codec{}, afIPv4Unicast, ni.DefaultName, ni.DefaultTableID)
		if err != nil {
			t.Fatalf("newEngineForInstance default: %v", err)
		}
		defer defaultEng.shutdown()
		defaultEng.transport.EnableInterface(phase3IfaceDefault, 0)
		if err := defaultEng.transport.HandleLinkUp(phase3IfaceDefault); err != nil {
			t.Fatalf("default HandleLinkUp: %v", err)
		}
		defaultEng.subscribeIfaceEvents(bus)

		redBackend := &controllableV4Backend{}
		redEng, err := newEngineForInstance(transport.New(redBackend), v4Codec{}, afIPv4Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("newEngineForInstance red: %v", err)
		}
		defer redEng.shutdown()
		redEng.transport.EnableInterface(phase3IfaceRed, 0)
		if err := redEng.transport.HandleLinkUp(phase3IfaceRed); err != nil {
			t.Fatalf("red HandleLinkUp: %v", err)
		}
		redEng.subscribeIfaceEvents(bus)

		// Default addr-removed, another VRF's table-id, and IPv6 events MUST NOT touch red.
		redBackend.setFail(errors.New("no ipv4 address"))
		bus.fire(ifaceevents.EventAddrRemoved, `{"name":"eth1","address":"192.0.2.1","prefix-length":24,"family":"ipv4"}`)
		bus.fire(ifaceevents.EventInstanceAddrRemoved, `{"name":"eth1","address":"192.0.2.1","prefix-length":24,"family":"ipv4","table-id":1002}`)
		bus.fire(ifaceevents.EventInstanceAddrRemoved, `{"name":"eth1","address":"2001:db8::1","prefix-length":64,"family":"ipv6","table-id":1001}`)
		time.Sleep(25 * time.Millisecond)
		if !redEng.transport.InterfaceOpen(phase3IfaceRed) {
			t.Fatal("red OSPFv2 closed eth1 on unrelated default/other-table/ipv6 address event")
		}

		// Matching table-1001 IPv4 removal takes red's eth1 out of OSPF while default stays open.
		// Wait for addrWorker's follow-up HandleLinkUp retry to observe the failed open before
		// clearing failErr, otherwise clearing it races with the removal worker's reopen call.
		beforeV4Fails := redBackend.failedOpens.Load()
		bus.fire(ifaceevents.EventInstanceAddrRemoved, `{"name":"eth1","address":"192.0.2.1","prefix-length":24,"family":"ipv4","table-id":1001}`)
		phase3WaitFor(t, "red OSPFv2 eth1 to close and finish failed reopen on table-1001 addr removal", func() bool {
			return !redEng.transport.InterfaceOpen(phase3IfaceRed) && redBackend.failedOpens.Load() > beforeV4Fails
		})
		if !defaultEng.transport.InterfaceOpen(phase3IfaceDefault) {
			t.Fatal("default OSPFv2 eth0 closed on red's table-1001 address removal")
		}

		// Restore IPv4 on red backend: default addr-added and table-1002 MUST NOT reopen red.
		redBackend.setFail(nil)
		bus.fire(ifaceevents.EventAddrAdded, `{"name":"eth1","address":"192.0.2.1","prefix-length":24,"family":"ipv4"}`)
		bus.fire(ifaceevents.EventInstanceAddrAdded, `{"name":"eth1","address":"192.0.2.1","prefix-length":24,"family":"ipv4","table-id":1002}`)
		time.Sleep(25 * time.Millisecond)
		if redEng.transport.InterfaceOpen(phase3IfaceRed) {
			t.Fatal("red OSPFv2 reopened eth1 on default or table-1002 addr-added event")
		}

		// Matching table-1001 IPv4 addition reopens red's eth1.
		bus.fire(ifaceevents.EventInstanceAddrAdded, `{"name":"eth1","address":"192.0.2.1","prefix-length":24,"family":"ipv4","table-id":1001}`)
		phase3WaitFor(t, "red OSPFv2 eth1 to reopen on table-1001 addr addition", func() bool {
			return redEng.transport.InterfaceOpen(phase3IfaceRed)
		})
	})

	t.Run("ospfv3 instance follows only its own table IPv6 address events", func(t *testing.T) {
		bus := newPhase3EventBus()

		redBackend := &controllableV6Backend{failErr: ospfv3transport.ErrNoLinkLocal}
		redEng, err := newEngineForInstance(ospfv3transport.New(redBackend), v6Codec{}, afIPv6Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("newEngineForInstance red v6: %v", err)
		}
		defer redEng.shutdown()
		redEng.transport.EnableInterface(phase3IfaceRed, 0)
		redEng.subscribeIfaceEvents(bus)

		// Link-local becomes ready, but unrelated events MUST NOT open red.
		redBackend.setState(netip.MustParseAddr(phase3LinkLocal1), nil)
		bus.fire(ifaceevents.EventAddrAdded, `{"name":"eth1","address":"fe80::1","prefix-length":64,"family":"ipv6"}`)
		bus.fire(ifaceevents.EventInstanceAddrAdded, `{"name":"eth1","address":"fe80::1","prefix-length":64,"family":"ipv6","table-id":1002}`)
		bus.fire(ifaceevents.EventInstanceAddrAdded, `{"name":"eth1","address":"192.0.2.1","prefix-length":24,"family":"ipv4","table-id":1001}`)
		time.Sleep(25 * time.Millisecond)
		if redEng.transport.InterfaceOpen(phase3IfaceRed) {
			t.Fatal("red OSPFv3 opened eth1 on unrelated default/other-table/ipv4 address event")
		}

		// Matching table-1001 IPv6 addition opens red's eth1.
		bus.fire(ifaceevents.EventInstanceAddrAdded, `{"name":"eth1","address":"fe80::1","prefix-length":64,"family":"ipv6","table-id":1001}`)
		phase3WaitFor(t, "red OSPFv3 eth1 to open on table-1001 ipv6 addition", func() bool {
			return redEng.transport.InterfaceOpen(phase3IfaceRed)
		})

		// Removing a global unicast address leaves the link-local socket open.
		bus.fire(ifaceevents.EventInstanceAddrRemoved, `{"name":"eth1","address":"2001:db8::1","prefix-length":64,"family":"ipv6","table-id":1001}`)
		time.Sleep(25 * time.Millisecond)
		if !redEng.transport.InterfaceOpen(phase3IfaceRed) {
			t.Fatal("red OSPFv3 closed eth1 when an unrelated global unicast address was removed")
		}

		// Removing the socket's link-local source closes eth1 when no link-local remains.
		// Wait for addrWorker's follow-up HandleLinkUp retry to observe ErrNoLinkLocal before
		// restoring a link-local address so the removal worker cannot race the next step.
		beforeV6Fails := redBackend.failedOpens.Load()
		redBackend.setState(netip.Addr{}, ospfv3transport.ErrNoLinkLocal)
		bus.fire(ifaceevents.EventInstanceAddrRemoved, `{"name":"eth1","address":"fe80::1","prefix-length":64,"family":"ipv6","table-id":1001}`)
		phase3WaitFor(t, "red OSPFv3 eth1 to close and finish failed reopen when its link-local is removed", func() bool {
			return !redEng.transport.InterfaceOpen(phase3IfaceRed) && redBackend.failedOpens.Load() > beforeV6Fails
		})

		// Adding a new link-local in table 1001 reopens eth1.
		redBackend.setState(netip.MustParseAddr(phase3LinkLocal2), nil)
		bus.fire(ifaceevents.EventInstanceAddrAdded, `{"name":"eth1","address":"fe80::2","prefix-length":64,"family":"ipv6","table-id":1001}`)
		phase3WaitFor(t, "red OSPFv3 eth1 to reopen on new table-1001 link-local", func() bool {
			return redEng.transport.InterfaceOpen(phase3IfaceRed)
		})
	})

	t.Run("vrffollow reopens red transports on VRF index change without disturbing default", func(t *testing.T) {
		var linksMu sync.Mutex
		links := map[string]int{phase3VRFRed: 10}
		readLinks := func() (map[string]int, error) {
			linksMu.Lock()
			defer linksMu.Unlock()
			out := make(map[string]int, len(links))
			maps.Copy(out, links)
			return out, nil
		}

		prevBus := getEventBus()
		bus := newPhase3EventBus()
		setEventBus(bus)
		t.Cleanup(func() { setEventBus(prevBus) })

		rt := newOSPFRuntimeWithOptions(nil, ospfRuntimeOptions{
			vrfLinks: readLinks,
			vrfClock: clock.RealClock{},
		})
		defer rt.shutdownAll()

		defV4Backend := &controllableV4Backend{}
		defV4, err := newEngineForInstance(transport.New(defV4Backend), v4Codec{}, afIPv4Unicast, ni.DefaultName, ni.DefaultTableID)
		if err != nil {
			t.Fatalf("newEngineForInstance default v4: %v", err)
		}
		defV4.transport.EnableInterface(phase3IfaceDefault, 0)
		if err := defV4.transport.HandleLinkUp(phase3IfaceDefault); err != nil {
			t.Fatalf("default v4 HandleLinkUp: %v", err)
		}
		defV6Backend := &controllableV6Backend{src: netip.MustParseAddr("fe80::10")}
		defV6, err := newEngineForInstance(ospfv3transport.New(defV6Backend), v6Codec{}, afIPv6Unicast, ni.DefaultName, ni.DefaultTableID)
		if err != nil {
			t.Fatalf("newEngineForInstance default v6: %v", err)
		}
		defV6.transport.EnableInterface(phase3IfaceDefault, 0)
		if err := defV6.transport.HandleLinkUp(phase3IfaceDefault); err != nil {
			t.Fatalf("default v6 HandleLinkUp: %v", err)
		}
		defV6Set := newV6EngineSet()
		defV6Set.engines[afIPv6Unicast] = defV6
		defVRF := &vrfOSPF{
			name:      ni.DefaultName,
			table:     ni.DefaultTableID,
			base:      defV4,
			instances: newInstanceManager(defV4, nil, nil),
			v6set:     defV6Set,
		}

		redV4Backend := &controllableV4Backend{}
		redV4, err := newEngineForInstance(transport.New(redV4Backend), v4Codec{}, afIPv4Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("newEngineForInstance red v4: %v", err)
		}
		redV4.transport.EnableInterface(phase3IfaceRed, 0)
		if err := redV4.transport.HandleLinkUp(phase3IfaceRed); err != nil {
			t.Fatalf("red v4 HandleLinkUp: %v", err)
		}
		redV6Backend := &controllableV6Backend{src: netip.MustParseAddr("fe80::11")}
		redV6, err := newEngineForInstance(ospfv3transport.New(redV6Backend), v6Codec{}, afIPv6Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("newEngineForInstance red v6: %v", err)
		}
		redV6.transport.EnableInterface(phase3IfaceRed, 0)
		if err := redV6.transport.HandleLinkUp(phase3IfaceRed); err != nil {
			t.Fatalf("red v6 HandleLinkUp: %v", err)
		}
		redV6Set, err := newV6EngineSetForInstance(phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("newV6EngineSetForInstance red: %v", err)
		}
		redV6Set.engines[afIPv6Unicast] = redV6
		redVRF := &vrfOSPF{
			name:      phase3VRFRed,
			table:     phase3TableRed,
			base:      redV4,
			instances: newInstanceManager(redV4, nil, nil),
			v6set:     redV6Set,
		}

		rt.mu.Lock()
		rt.instances[ni.DefaultName] = defVRF
		rt.instances[phase3VRFRed] = redVRF
		rt.mu.Unlock()

		// Register red on vrffollow; initial look at index 10 must not bounce already-open sockets.
		redVRF.attachFollower(rt.registerFollow(redVRF))
		phase3WaitFor(t, "initial vrffollow observation of red index 10", func() bool {
			redVRF.vrfFollowMu.Lock()
			defer redVRF.vrfFollowMu.Unlock()
			return redVRF.vrfIndexKnown && redVRF.vrfIndex == 10
		})
		if opens, closes := redV4Backend.counts(); opens != 1 || closes != 0 {
			t.Fatalf("initial red v4 counts = (%d,%d), want (1,0)", opens, closes)
		}
		if opens, closes := redV6Backend.counts(); opens != 1 || closes != 0 {
			t.Fatalf("initial red v6 counts = (%d,%d), want (1,0)", opens, closes)
		}

		// Delete VRF device red: red's v4 & v6 sockets close, default stays completely untouched.
		linksMu.Lock()
		delete(links, phase3VRFRed)
		linksMu.Unlock()
		rt.triggerFollowLook()
		phase3WaitFor(t, "red transports to close when VRF device disappears", func() bool {
			return redV4.transport.OpenInterfaceCount() == 0 && redV6.transport.OpenInterfaceCount() == 0
		})
		if opens, closes := defV4Backend.counts(); opens != 1 || closes != 0 {
			t.Fatalf("default v4 disturbed on red delete: counts = (%d,%d), want (1,0)", opens, closes)
		}
		if opens, closes := defV6Backend.counts(); opens != 1 || closes != 0 {
			t.Fatalf("default v6 disturbed on red delete: counts = (%d,%d), want (1,0)", opens, closes)
		}

		// Recreate VRF device red with new ifindex 17: both red transports reopen automatically.
		linksMu.Lock()
		links[phase3VRFRed] = 17
		linksMu.Unlock()
		rt.triggerFollowLook()
		phase3WaitFor(t, "red transports to reopen on recreated VRF index 17", func() bool {
			return redV4.transport.OpenInterfaceCount() == 1 && redV6.transport.OpenInterfaceCount() == 1
		})
		if opens, closes := redV4Backend.counts(); opens != 2 || closes != 1 {
			t.Fatalf("reopened red v4 counts = (%d,%d), want (2,1)", opens, closes)
		}
		if opens, closes := redV6Backend.counts(); opens != 2 || closes != 1 {
			t.Fatalf("reopened red v6 counts = (%d,%d), want (2,1)", opens, closes)
		}

		// Direct index change 17 -> 23 (without observing 0) closes stale sockets and reopens.
		linksMu.Lock()
		links[phase3VRFRed] = 23
		linksMu.Unlock()
		rt.triggerFollowLook()
		phase3WaitFor(t, "red transports to close+reopen on direct index jump 17->23", func() bool {
			v4Opens, v4Closes := redV4Backend.counts()
			v6Opens, v6Closes := redV6Backend.counts()
			return v4Opens == 3 && v4Closes == 2 && v6Opens == 3 && v6Closes == 2
		})
		if opens, closes := defV4Backend.counts(); opens != 1 || closes != 0 {
			t.Fatalf("default v4 disturbed on red index jump: counts = (%d,%d), want (1,0)", opens, closes)
		}

		// Retiring red unregisters it from vrffollow so later VRF events never reopen it.
		rt.mu.Lock()
		delete(rt.instances, phase3VRFRed)
		rt.mu.Unlock()
		redVRF.retire()
		linksMu.Lock()
		links[phase3VRFRed] = 29
		linksMu.Unlock()
		rt.triggerFollowLook()
		time.Sleep(25 * time.Millisecond)
		if opens, _ := redV4Backend.counts(); opens != 3 {
			t.Fatalf("retired red v4 reopened after retire: opens = %d, want 3", opens)
		}
		if opens, _ := redV6Backend.counts(); opens != 3 {
			t.Fatalf("retired red v6 reopened after retire: opens = %d, want 3", opens)
		}
	})
}

// TestOSPFClientBFDSessionFollowsInstance validates AC-3 (parent AC-18): OSPFv2
// and OSPFv3 BFD session requests populate VRF="" for the default instance and
// VRF="<instance>" for named network instances, isolating BFD path failures
// across VRFs even for identical neighbor IP addresses.
func TestOSPFClientBFDSessionFollowsInstance(t *testing.T) {
	t.Run("request builders tag VRF for OSPFv2 and OSPFv3", func(t *testing.T) {
		bfdCfg := bfdInterfaceConfig{Enabled: true, MinTxUs: 300_000, MinRxUs: 300_000, Multiplier: 3}
		peerV4 := netip.MustParseAddr("192.0.2.2")
		peerV6 := netip.MustParseAddr(phase3LinkLocal2)

		defV4, err := newEngineForInstance(transport.New(&controllableV4Backend{}), v4Codec{}, afIPv4Unicast, ni.DefaultName, ni.DefaultTableID)
		if err != nil {
			t.Fatalf("default v4 engine: %v", err)
		}
		defer defV4.shutdown()
		if got := defV4.bfdRequestForFamily(phase3IfaceDefault, peerV4, bfdCfg).VRF; got != "" {
			t.Fatalf("default OSPFv2 SessionRequest.VRF = %q, want empty", got)
		}

		redV4, err := newEngineForInstance(transport.New(&controllableV4Backend{}), v4Codec{}, afIPv4Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("red v4 engine: %v", err)
		}
		defer redV4.shutdown()
		if got := redV4.bfdRequestForFamily(phase3IfaceRed, peerV4, bfdCfg).VRF; got != phase3VRFRed {
			t.Fatalf("red OSPFv2 SessionRequest.VRF = %q, want %q", got, phase3VRFRed)
		}

		defV6, err := newEngineForInstance(ospfv3transport.New(&controllableV6Backend{src: netip.MustParseAddr(phase3LinkLocal1)}), v6Codec{}, afIPv6Unicast, ni.DefaultName, ni.DefaultTableID)
		if err != nil {
			t.Fatalf("default v6 engine: %v", err)
		}
		defer defV6.shutdown()
		if got := defV6.bfdRequestForFamily(phase3IfaceDefault, peerV6, bfdCfg).VRF; got != "" {
			t.Fatalf("default OSPFv3 SessionRequest.VRF = %q, want empty", got)
		}

		redV6, err := newEngineForInstance(ospfv3transport.New(&controllableV6Backend{src: netip.MustParseAddr(phase3LinkLocal1)}), v6Codec{}, afIPv6Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("red v6 engine: %v", err)
		}
		defer redV6.shutdown()
		if got := redV6.bfdRequestForFamily(phase3IfaceRed, peerV6, bfdCfg).VRF; got != phase3VRFRed {
			t.Fatalf("red OSPFv3 SessionRequest.VRF = %q, want %q", got, phase3VRFRed)
		}

		// Passing "default" explicitly still normalizes to empty string for the BFD API.
		if got := bfdRequestForNeighborInVRF(peerV4, netip.Addr{}, phase3IfaceDefault, ni.DefaultName, bfdCfg).VRF; got != "" {
			t.Fatalf("bfdRequestForNeighborInVRF(default) VRF = %q, want empty", got)
		}
	})

	t.Run("end-to-end BFD sessions and path failures stay isolated per VRF", func(t *testing.T) {
		svc := newFakeBFDService()
		bfdapi.SetService(svc)
		t.Cleanup(func() { bfdapi.SetService(nil) })

		bfdCfg := bfdInterfaceConfig{Enabled: true, MinTxUs: 100_000, MinRxUs: 100_000, Multiplier: 3}
		peerRID := ospftypes.RouterID{10, 0, 0, 2}
		peerV4 := netip.MustParseAddr("192.0.2.2")
		peerV6 := netip.MustParseAddr(phase3LinkLocal2)

		setupV4 := func(instance string, table uint32, ifname string) *engine {
			t.Helper()
			e, err := newEngineForInstance(transport.New(&controllableV4Backend{}), v4Codec{}, afIPv4Unicast, instance, table)
			if err != nil {
				t.Fatalf("newEngineForInstance %s: %v", instance, err)
			}
			t.Cleanup(e.shutdown)
			e.mu.Lock()
			e.running[ifname] = interfaceConfig{
				Name:        ifname,
				AreaID:      ospftypes.BackboneArea,
				Enabled:     true,
				NetworkType: networkType(ospftypes.NetworkPointToPoint),
				BFD:         bfdCfg,
			}
			e.mu.Unlock()
			e.neighbors.SetEventSink(e.neighborEventSinkValue())
			e.neighbors.ConfigureInterface(ospfneighbor.InterfaceConfig{
				Name:         ifname,
				AreaID:       ospftypes.BackboneArea,
				RouterID:     ospftypes.RouterID{10, 0, 0, 1},
				NetworkType:  ospftypes.NetworkPointToPoint,
				Options:      ospftypes.OptionE,
				DeadInterval: 40,
				InterfaceMTU: 1500,
			})
			grIdentityNeighborFull(t, e, ifname, ospftypes.NetworkPointToPoint, peerRID, peerV4)
			phase3WaitFor(t, instance+" BFD client open on Full", func() bool {
				_, open := e.bfdSessionState(bfdClientKey{iface: ifname, router: peerRID})
				return open
			})
			return e
		}

		defV4 := setupV4(ni.DefaultName, ni.DefaultTableID, phase3IfaceDefault)
		redV4 := setupV4(phase3VRFRed, phase3TableRed, phase3IfaceRed)

		// Also verify OSPFv3 EnsureSession in default vs red.
		defV6, err := newEngineForInstance(ospfv3transport.New(&controllableV6Backend{src: netip.MustParseAddr(phase3LinkLocal1)}), v6Codec{}, afIPv6Unicast, ni.DefaultName, ni.DefaultTableID)
		if err != nil {
			t.Fatalf("default v6 engine: %v", err)
		}
		t.Cleanup(defV6.shutdown)
		defV6.startBFDSession(phase3IfaceDefault, peerRID, ospftypes.BackboneArea.String(), peerV6, bfdCfg)

		redV6, err := newEngineForInstance(ospfv3transport.New(&controllableV6Backend{src: netip.MustParseAddr(phase3LinkLocal1)}), v6Codec{}, afIPv6Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("red v6 engine: %v", err)
		}
		t.Cleanup(redV6.shutdown)
		redV6.startBFDSession(phase3IfaceRed, peerRID, ospftypes.BackboneArea.String(), peerV6, bfdCfg)

		svc.mu.Lock()
		reqs := slices.Clone(svc.requests)
		svc.mu.Unlock()
		if len(reqs) != 4 {
			t.Fatalf("EnsureSession called %d times, want 4", len(reqs))
		}
		if reqs[0].VRF != "" || reqs[0].Peer != peerV4 {
			t.Fatalf("req[0] (default v4) = %+v, want VRF=\"\" Peer=%s", reqs[0], peerV4)
		}
		if reqs[1].VRF != phase3VRFRed || reqs[1].Peer != peerV4 {
			t.Fatalf("req[1] (red v4) = %+v, want VRF=%q Peer=%s", reqs[1], phase3VRFRed, peerV4)
		}
		if reqs[2].VRF != "" || reqs[2].Peer != peerV6 {
			t.Fatalf("req[2] (default v6) = %+v, want VRF=\"\" Peer=%s", reqs[2], peerV6)
		}
		if reqs[3].VRF != phase3VRFRed || reqs[3].Peer != peerV6 {
			t.Fatalf("req[3] (red v6) = %+v, want VRF=%q Peer=%s", reqs[3], phase3VRFRed, peerV6)
		}

		// Bring both v4 BFD sessions Up, then fail ONLY red's session.
		defHandle := svc.handleFor(t, reqs[0].Key())
		redHandle := svc.handleFor(t, reqs[1].Key())
		defHandle.emit(t, bfdpacket.StateUp, bfdpacket.DiagNone)
		redHandle.emit(t, bfdpacket.StateUp, bfdpacket.DiagNone)
		phase3WaitFor(t, "both v4 BFD subscribers to observe Up", func() bool {
			ds, dok := defV4.bfdSessionState(bfdClientKey{iface: phase3IfaceDefault, router: peerRID})
			rs, rok := redV4.bfdSessionState(bfdClientKey{iface: phase3IfaceRed, router: peerRID})
			return dok && ds == bfdapi.StateUp.String() && rok && rs == bfdapi.StateUp.String()
		})

		redHandle.ch <- bfdapi.StateChange{
			Key:      reqs[1].Key(),
			State:    bfdpacket.StateDown,
			Previous: bfdapi.PreviousStateOf(bfdpacket.StateUp),
			Diag:     bfdpacket.DiagControlDetectExpired,
			When:     time.Now(),
		}
		phase3WaitFor(t, "red OSPFv2 neighbor to drop on red BFD failure", func() bool {
			return !redV4.hasFullNeighbor(phase3IfaceRed, peerRID)
		})
		if !defV4.hasFullNeighbor(phase3IfaceDefault, peerRID) {
			t.Fatal("default OSPFv2 neighbor dropped when only red's BFD session failed")
		}
		if _, open := defV4.bfdSessionState(bfdClientKey{iface: phase3IfaceDefault, router: peerRID}); !open {
			t.Fatal("default OSPFv2 BFD client closed when only red's BFD session failed")
		}
	})
}

// TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal validates AC-8:
//   - Per-VRF zefs.KeyOSPFGRFact keys stay isolated while default keys remain verbatim.
//   - Consumer-agnostic opaque dispatch routes Grace-LSAs (Opaque Type 3) to the
//     receiving VRF's own engine while suppressing default-only TE/RI/Ext consumers
//     in named instances.
//   - One shared process-wide bootCounter increments zefs.KeyOSPFAuthBootCount once
//     across VRFs and unblocks every waiting engine.
func TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal(t *testing.T) {
	t.Run("GR fact keys are isolated per VRF and default keys stay verbatim", func(t *testing.T) {
		defV4, err := newEngineForInstance(nil, v4Codec{}, afIPv4Unicast, ni.DefaultName, ni.DefaultTableID)
		if err != nil {
			t.Fatalf("default v4: %v", err)
		}
		defer defV4.shutdown()

		defV4Inst5, err := newEngineForInstance(nil, v4Codec{}, afIPv4Unicast, ni.DefaultName, ni.DefaultTableID)
		if err != nil {
			t.Fatalf("default v4 inst 5: %v", err)
		}
		defer defV4Inst5.shutdown()
		defV4Inst5.cfg.InstanceID = 5

		defV6, err := newEngineForInstance(nil, v6Codec{}, afIPv6Unicast, ni.DefaultName, ni.DefaultTableID)
		if err != nil {
			t.Fatalf("default v6: %v", err)
		}
		defer defV6.shutdown()

		redV4, err := newEngineForInstance(nil, v4Codec{}, afIPv4Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("red v4: %v", err)
		}
		defer redV4.shutdown()

		redV4Inst5, err := newEngineForInstance(nil, v4Codec{}, afIPv4Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("red v4 inst 5: %v", err)
		}
		defer redV4Inst5.shutdown()
		redV4Inst5.cfg.InstanceID = 5

		redV6, err := newEngineForInstance(nil, v6Codec{}, afIPv6Unicast, phase3VRFRed, phase3TableRed)
		if err != nil {
			t.Fatalf("red v6: %v", err)
		}
		defer redV6.shutdown()

		blueV4, err := newEngineForInstance(nil, v4Codec{}, afIPv4Unicast, phase3VRFBlue, phase3TableBlue)
		if err != nil {
			t.Fatalf("blue v4: %v", err)
		}
		defer blueV4.shutdown()

		cases := []struct {
			name string
			eng  *engine
			want string
		}{
			{"default v4-0", defV4, "meta/ospf/gr-fact-v4-0"},
			{"default v4-5", defV4Inst5, "meta/ospf/gr-fact-v4-5"},
			{"default v6", defV6, "meta/ospf/gr-fact-v6-ipv6-unicast"},
			{"red v4-0", redV4, "meta/ospf/gr-fact-red-v4-0"},
			{"red v4-5", redV4Inst5, "meta/ospf/gr-fact-red-v4-5"},
			{"red v6", redV6, "meta/ospf/gr-fact-red-v6-ipv6-unicast"},
			{"blue v4-0", blueV4, "meta/ospf/gr-fact-blue-v4-0"},
		}
		for _, tc := range cases {
			if got := tc.eng.grFactKey(); got != tc.want {
				t.Errorf("%s grFactKey() = %q, want %q", tc.name, got, tc.want)
			}
		}

		// Writing and clearing red's restart fact in the shared store leaves default's untouched.
		store := newFakeGRStore()
		now := time.Unix(2_000_000, 0)
		fact := restartFact{Restarting: true, GraceEndUnix: now.Add(120 * time.Second).Unix(), Reason: grReasonSoftwareRestart}
		if err := writeRestartFact(context.Background(), store, defV4.grFactKey(), fact); err != nil {
			t.Fatalf("write default fact: %v", err)
		}
		if err := writeRestartFact(context.Background(), store, redV4.grFactKey(), fact); err != nil {
			t.Fatalf("write red fact: %v", err)
		}
		if err := clearRestartFact(context.Background(), store, redV4.grFactKey()); err != nil {
			t.Fatalf("clear red fact: %v", err)
		}
		gotDefault, found, err := readRestartFact(context.Background(), store, defV4.grFactKey())
		if err != nil || !found || !gotDefault.active(now) {
			t.Fatalf("default restart fact after clearing red: found=%v err=%v active=%v", found, err, gotDefault.active(now))
		}
		gotRed, found, err := readRestartFact(context.Background(), store, redV4.grFactKey())
		if err != nil || !found || gotRed.active(now) {
			t.Fatalf("red restart fact after clear: found=%v err=%v active=%v", found, err, gotRed.active(now))
		}
	})

	t.Run("consumer-agnostic opaque dispatch isolates Grace-LSA per VRF and suppresses default-only consumers in named VRFs", func(t *testing.T) {
		resetOpaqueConsumers()
		t.Cleanup(resetOpaqueConsumers)

		makeHelperEngine := func(instance string, table uint32) *engine {
			t.Helper()
			e, err := newEngineForInstance(nil, v4Codec{}, afIPv4Unicast, instance, table)
			if err != nil {
				t.Fatalf("newEngineForInstance %s: %v", instance, err)
			}
			t.Cleanup(e.shutdown)
			e.gr.configure(grTestConfig())
			e.mu.Lock()
			e.cfg = ospfConfig{
				RouterID: grIdentityLocalRID,
				Areas:    []areaConfig{{AreaID: ospftypes.BackboneArea}},
				Opaque:   true,
			}
			e.running[phase3IfaceRed] = interfaceConfig{
				Name:        phase3IfaceRed,
				AreaID:      ospftypes.BackboneArea,
				Enabled:     true,
				NetworkType: networkType(ospftypes.NetworkPointToPoint),
			}
			e.mu.Unlock()
			e.neighbors.ConfigureInterface(ospfneighbor.InterfaceConfig{
				Name:         phase3IfaceRed,
				AreaID:       ospftypes.BackboneArea,
				RouterID:     grIdentityLocalRID,
				NetworkType:  ospftypes.NetworkPointToPoint,
				Options:      ospftypes.OptionE | ospftypes.OptionO,
				DeadInterval: 40,
				InterfaceMTU: 1500,
			})
			grIdentityNeighborFull(t, e, phase3IfaceRed, ospftypes.NetworkPointToPoint, grIdentityRIDA, grIdentityAddrA)
			return e
		}

		defEng := makeHelperEngine(ni.DefaultName, ni.DefaultTableID)
		redEng := makeHelperEngine(phase3VRFRed, phase3TableRed)

		if err := registerGraceConsumer(defEng); err != nil {
			t.Fatalf("registerGraceConsumer: %v", err)
		}
		if err := registerTEConsumer(defEng); err != nil {
			t.Fatalf("registerTEConsumer: %v", err)
		}
		if err := registerRIConsumer(defEng); err != nil {
			t.Fatalf("registerRIConsumer: %v", err)
		}
		if err := registerExtConsumers(defEng); err != nil {
			t.Fatalf("registerExtConsumers: %v", err)
		}

		// Delivering a Grace-LSA to red starts help ONLY in red, never in default.
		graceBody := grV4Body(120, grReasonSoftwareRestart, [4]byte{}, false)
		graceLSA := ospfpacket.LSA{
			Header: ospfpacket.LSAHeader{
				Options:           ospftypes.OptionO,
				Type:              ospftypes.LSTypeOpaqueLink,
				LinkStateID:       ospftypes.LinkStateID{ospfpacket.GraceOpaqueType, 0, 0, 0},
				AdvertisingRouter: grIdentityRIDA,
				Sequence:          ospftypes.InitialSequenceNumber,
			},
			Body: graceBody,
		}
		grReceiveLSA(t, redEng, phase3IfaceRed, graceLSA)
		if !redEng.gr.isHelping(phase3IfaceRed, grIdentityRIDA) {
			t.Fatal("Grace-LSA delivered to red did not start helper session in red")
		}
		if defEng.gr.isHelping(phase3IfaceRed, grIdentityRIDA) {
			t.Fatal("Grace-LSA delivered to red leaked into default engine's GR helper")
		}

		// Delivering a default-only TE Router-Address Opaque Type 1 LSA to red MUST be suppressed.
		teBody := ospfpacket.TELSA{IsRouterAddress: true, RouterAddress: [4]byte{10, 255, 0, 1}}.Encode()
		redEng.deliverOpaque(ospflsdb.OpaqueDelivery{
			OpaqueType:        ospfpacket.TEOpaqueType,
			OpaqueID:          1,
			Scope:             ospftypes.LSTypeOpaqueArea,
			Area:              ospftypes.BackboneArea,
			AdvertisingRouter: grIdentityRIDA,
			Body:              teBody,
		})
		if got := len(redEng.ted.Snapshot().RouterAddresses); got != 0 {
			t.Fatalf("red TED received %d routers from default-only TE consumer, want 0", got)
		}
		if got := len(defEng.ted.Snapshot().RouterAddresses); got != 0 {
			t.Fatalf("default TED received %d routers when TE LSA arrived on red, want 0", got)
		}

		// Delivering the same TE LSA to default DOES populate default's TED (and never red's).
		defEng.deliverOpaque(ospflsdb.OpaqueDelivery{
			OpaqueType:        ospfpacket.TEOpaqueType,
			OpaqueID:          1,
			Scope:             ospftypes.LSTypeOpaqueArea,
			Area:              ospftypes.BackboneArea,
			AdvertisingRouter: grIdentityRIDA,
			Body:              teBody,
		})
		if got := len(defEng.ted.Snapshot().RouterAddresses); got != 1 {
			t.Fatalf("default TED routers = %d, want 1", got)
		}
		if got := len(redEng.ted.Snapshot().RouterAddresses); got != 0 {
			t.Fatalf("red TED routers = %d after default delivery, want 0", got)
		}

		// Default-only custom consumer must also be skipped during red.originateOpaqueLSAs.
		var origCalled atomic.Int32
		if err := registerOpaqueConsumer(250, OpaqueScopeArea, func(ospftypes.RouterID) []opaqueOrigination {
			origCalled.Add(1)
			return nil
		}, nil); err != nil {
			t.Fatalf("register custom default-only opaque consumer: %v", err)
		}
		redEng.originateOpaqueLSAs(grIdentityLocalRID)
		if got := origCalled.Load(); got != 0 {
			t.Fatalf("default-only opaque consumer OnOriginate ran %d times on red, want 0", got)
		}
		defEng.originateOpaqueLSAs(grIdentityLocalRID)
		if got := origCalled.Load(); got != 1 {
			t.Fatalf("default-only opaque consumer OnOriginate ran %d times on default, want 1", got)
		}
	})

	t.Run("shared bootCounter increments global boot count once across VRFs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			client := newSlowStateClient(t)
			shared := newSharedBootCounter(client)
			defer shared.stop()

			makeKeyed := func(instance string, table uint32) (*engine, *linkAuthBackend) {
				t.Helper()
				backend := &linkAuthBackend{}
				eng, err := newEngineForInstance(transport.New(backend), v4Codec{}, afIPv4Unicast, instance, table)
				if err != nil {
					t.Fatalf("newEngineForInstance %s: %v", instance, err)
				}
				eng.state = client
				eng.bootCounter.stop()
				eng.bootCounter = shared
				eng.setConfig(parsedConfig(t, keyedConfig))
				addressedTopology(eng)
				return eng, backend
			}

			defEng, defBackend := makeKeyed(ni.DefaultName, ni.DefaultTableID)
			defer defEng.shutdown()
			redEng, redBackend := makeKeyed(phase3VRFRed, phase3TableRed)
			defer redEng.shutdown()

			if err := defEng.openInterfaces(); err != nil {
				t.Fatalf("default openInterfaces: %v", err)
			}
			if err := redEng.openInterfaces(); err != nil {
				t.Fatalf("red openInterfaces: %v", err)
			}

			// Both VRFs wait silently while the single global boot count write is in flight.
			requireSilent(t, defBackend)
			requireSilent(t, redBackend)
			client.requireWrites(t, 1)

			// Grant the single increment: both default and red unblock and sign with boot count 1.
			client.grants <- nil
			synctest.Wait()
			requireSignedHello(t, defEng, defBackend)
			requireSignedHello(t, redEng, redBackend)
			client.requireWrites(t, 1)

			// A third VRF added after the boot count is held immediately receives boot count 1
			// without issuing another global increment.
			blueEng, blueBackend := makeKeyed(phase3VRFBlue, phase3TableBlue)
			defer blueEng.shutdown()
			if err := blueEng.openInterfaces(); err != nil {
				t.Fatalf("blue openInterfaces: %v", err)
			}
			requireSignedHello(t, blueEng, blueBackend)
			client.requireWrites(t, 1)
		})
	})
}
