// Design: docs/architecture/ospf/ospf-3-ip-transport.md -- OSPFv2 raw IPv4 transport orchestrator
// Related: backend_linux.go -- Linux AF_INET/SOCK_RAW backend

package transport

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/plugins/ospf/wire"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	rescanInterval = 30 * time.Second
	// addrQueueDepth bounds the address events waiting for the worker. A full
	// queue drops the event with a warning; the periodic rescan still re-opens
	// an interface whose address came back.
	addrQueueDepth      = 64
	socketsPerInterface = 2
	dropMalformedIPv4   = "malformed-ipv4"
	familyIPv4          = "ipv4"
)

var loggerPtr atomic.Pointer[slog.Logger]

func init() { loggerPtr.Store(slogutil.DiscardLogger()) }

func logger() *slog.Logger { return loggerPtr.Load() }

func SetLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// RawPacket is the AF-neutral received OSPF datagram, shared via the wire leaf so the
// OSPFv2 and OSPFv3 transports return the same type to the engine. The transport
// retains the IP source, destination and hop limit; Payload is owned by the receiver
// (the Linux backend copies out of its shared receive buffer before queueing).
type RawPacket = wire.RawPacket

func packetTypeLabel(payload []byte) string {
	if len(payload) < 2 {
		return "short"
	}
	switch payload[1] {
	case 1:
		return "hello"
	case 2:
		return "dbdesc"
	case 3:
		return "lsreq"
	case 4:
		return "lsupdate"
	case 5:
		return "lsack"
	default:
		return "unknown"
	}
}

// InterfaceHandle is one open per-interface OSPF raw IPv4 socket.
type InterfaceHandle interface {
	IfIndex() int
	Send(dst netip.Addr, payload []byte) error
	Recv() <-chan RawPacket
	JoinAllSPFRouters() error
	JoinAllDRouters() error
	LeaveAllDRouters() error
	Close() error
}

type dropRecorder func(reason string)

// DropRecorder is passed to test backends so they can report receive drops
// through the transport-owned metrics. It aliases the internal callback type so
// production backends do not expose metrics internals.
type DropRecorder = dropRecorder

// Backend opens per-interface raw sockets. Tests substitute a fake backend.
type Backend interface {
	OpenInterface(name string, recordDrop dropRecorder) (InterfaceHandle, error)
}

// controlIndexResolver is an optional Backend capability that resolves the
// current Linux control-device kernel ifindex for a logical interface name
// without opening a socket, so HandleLinkUp and RescanInterfaces can detect
// recreated control devices (e.g. VPP LCP TAPs) and rebind in place.
type controlIndexResolver interface {
	ControlIndex(name string) (int, error)
}

type ifaceState struct {
	name    string
	handle  InterfaceHandle
	ifindex int
	stop    chan struct{}
}

// Transport is the OSPFv2 raw IPv4 transport orchestrator.
type Transport struct {
	backend Backend

	mu          sync.Mutex
	enabled     map[string]struct{}
	interfaces  map[string]*ifaceState
	allDRouters map[string]bool
	// openFailures records the last non-down open/resolve failure per interface
	// so periodic rescans log a lasting failure once rather than repeating it.
	openFailures map[string]string
	closed       bool

	// lifecycle serializes open, rebind, and teardown per transport without
	// being held across backend.OpenInterface or JoinAllDRouters/LeaveAllDRouters.
	lifecycle sync.Mutex

	deliver chan RawPacket
	onDown  func(ifindex int, name string)
	onUp    func(ifindex int, name string)
	signer  func(name string, payload []byte) []byte

	subscribe   func(name string) (<-chan iface.LinkEvent, func())
	ifaceSubs   map[string]func()
	eventsWired bool
	teardown    []func()

	metrics         *transportMetrics
	networkInstance string
	wg              sync.WaitGroup
}

// New constructs a Transport over backend. Production passes NewBackend(); tests
// pass a fake. Nil backend is allowed for tests that exercise pure helpers only.
func New(backend Backend) *Transport {
	return &Transport{
		backend:      backend,
		enabled:      make(map[string]struct{}),
		interfaces:   make(map[string]*ifaceState),
		allDRouters:  make(map[string]bool),
		openFailures: make(map[string]string),
		ifaceSubs:    make(map[string]func()),
		subscribe:    iface.Subscribe,
		deliver:      make(chan RawPacket, 256),
		metrics:      nopTransportMetrics(),
	}
}

// SetNetworkInstance records the network_instance Prometheus label value for
// every metric emitted by this transport ("default" for the default instance,
// VRF name for a named instance).
func (t *Transport) SetNetworkInstance(name string) {
	t.mu.Lock()
	t.networkInstance = name
	t.mu.Unlock()
}

func (t *Transport) metricInstanceLocked() string {
	if t.networkInstance == "" {
		return ni.DefaultName
	}
	return t.networkInstance
}

func (t *Transport) metricInstance() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.metricInstanceLocked()
}

// DeleteInstanceGauges removes the open-socket gauge series for this
// transport's network instance when a named VRF is removed.
func (t *Transport) DeleteInstanceGauges() {
	t.mu.Lock()
	m := t.metrics
	inst := t.metricInstanceLocked()
	t.mu.Unlock()
	m.socketsOpen.Delete(inst)
}

func (t *Transport) SetMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	receivePanics().guard.SetMetricsRegistry(reg)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.metrics = newTransportMetrics(reg)
}

// EnableInterface marks an interface as OSPF-enabled. It is opened only when a
// link-up event or rescan says the interface is up. The OSPFv2 transport keeps
// no Instance ID: RFC 6549's per-instance discard runs in the engine's
// dispatcher, so instanceID is accepted for the shared Transport interface only.
func (t *Transport) EnableInterface(name string, _ uint8) {
	t.mu.Lock()
	t.enabled[name] = struct{}{}
	wired := t.eventsWired
	t.mu.Unlock()
	if wired {
		t.subscribeIface(name)
	}
}

func (t *Transport) DisableInterface(name string) {
	t.mu.Lock()
	delete(t.enabled, name)
	cancel := t.ifaceSubs[name]
	delete(t.ifaceSubs, name)
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if err := t.HandleLinkDown(name); err != nil {
		logger().Warn("ospf/transport: close on disable", "interface", name, "err", err)
	}
}

// SetSigner installs a hook that authenticates (signs) every outgoing OSPF packet
// just before it is sent. The hook returns the wire bytes to transmit (the original
// payload when no auth is configured for the interface). A nil result refuses
// transmission; both send paths MUST discard it. ospf-12 owns the signer.
func (t *Transport) SetSigner(fn func(name string, payload []byte) []byte) {
	t.mu.Lock()
	t.signer = fn
	t.mu.Unlock()
}

func (t *Transport) OnInterfaceDown(fn func(ifindex int, name string)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onDown = fn
}

func (t *Transport) OnInterfaceUp(fn func(ifindex int, name string)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onUp = fn
}

func (t *Transport) Receive() <-chan RawPacket { return t.deliver }

func (t *Transport) SubscribeIfaceEvents(eb ze.EventBus) func() {
	return t.subscribeIfaceEventsForTableWithRescan(eb, ni.DefaultTableID, rescanInterval)
}

// SubscribeIfaceEventsForTable wires link and address events for one routing
// table. The default table (0 or 254) subscribes to default-instance
// addr-added/addr-removed; a named instance table (1000..1999) subscribes
// strictly to instance-addr-added/instance-addr-removed filtered by table.
func (t *Transport) SubscribeIfaceEventsForTable(eb ze.EventBus, table uint32) func() {
	return t.subscribeIfaceEventsForTableWithRescan(eb, table, rescanInterval)
}

func (t *Transport) subscribeIfaceEventsWithRescan(eb ze.EventBus, interval time.Duration) func() {
	return t.subscribeIfaceEventsForTableWithRescan(eb, ni.DefaultTableID, interval)
}

func (t *Transport) subscribeIfaceEventsForTableWithRescan(eb ze.EventBus, table uint32, interval time.Duration) func() {
	if eb == nil {
		return func() {}
	}
	t.mu.Lock()
	t.eventsWired = true
	names := make([]string, 0, len(t.enabled))
	for n := range t.enabled {
		names = append(names, n)
	}
	t.mu.Unlock()
	for _, n := range names {
		t.subscribeIface(n)
	}

	// The queue is never closed, only stopAddr is: a handler racing the
	// unsubscribe can still send without panicking, and nobody drains it.
	addrQueue := make(chan addrEvent, addrQueueDepth)
	stopAddr := make(chan struct{})
	t.wg.Go(func() { t.addrWorker(addrQueue, stopAddr) })
	named := table != 0 && table != ni.DefaultTableID
	var unsubAddr []func()
	if named {
		unsubAddr = []func(){
			eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventInstanceAddrRemoved, events.AsString(func(data string) {
				enqueueInstanceAddrEvent(addrQueue, table, data, true)
			})),
			eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventInstanceAddrAdded, events.AsString(func(data string) {
				enqueueInstanceAddrEvent(addrQueue, table, data, false)
			})),
		}
	} else {
		unsubAddr = []func(){
			eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventAddrRemoved, events.AsString(func(data string) {
				enqueueAddrEvent(addrQueue, data, true)
			})),
			eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventAddrAdded, events.AsString(func(data string) {
				enqueueAddrEvent(addrQueue, data, false)
			})),
		}
	}

	stopRescan := make(chan struct{})
	if interval > 0 {
		t.wg.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-stopRescan:
					return
				case <-ticker.C:
					t.RescanInterfaces()
				}
			}
		})
	}

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			t.mu.Lock()
			t.eventsWired = false
			cancels := make([]func(), 0, len(t.ifaceSubs))
			for n, c := range t.ifaceSubs {
				cancels = append(cancels, c)
				delete(t.ifaceSubs, n)
			}
			t.mu.Unlock()
			for _, c := range cancels {
				c()
			}
			for _, u := range unsubAddr {
				u()
			}
			close(stopAddr)
			close(stopRescan)
		})
	}
	t.mu.Lock()
	t.teardown = append(t.teardown, cleanup)
	t.mu.Unlock()
	return cleanup
}

func (t *Transport) subscribeIface(name string) {
	ch, cancel := t.subscribe(name)
	t.mu.Lock()
	if _, dup := t.ifaceSubs[name]; dup || !t.eventsWired {
		t.mu.Unlock()
		cancel()
		return
	}
	t.ifaceSubs[name] = cancel
	t.mu.Unlock()

	t.wg.Go(func() {
		for ev := range ch {
			var err error
			if ev.Kind == iface.LinkDown {
				err = t.HandleLinkDown(ev.Name)
			} else {
				err = t.HandleLinkUp(ev.Name)
			}
			if err != nil {
				logger().Warn("ospf/transport: iface event handling", "interface", ev.Name, "kind", string(ev.Kind), "err", err)
			}
		}
	})
}

// addrEvent is one IPv4 address change on a device, as the iface monitor
// reports it.
type addrEvent struct {
	name    string
	removed bool
}

// enqueueAddrEvent decodes an iface address event and queues the IPv4 ones.
// It runs on the event bus, so it does no socket work and never blocks.
func enqueueAddrEvent(queue chan<- addrEvent, data string, removed bool) {
	var p iface.AddrPayload
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		logger().Warn("ospf/transport: undecodable interface address event", "err", err)
		return
	}
	if p.Name == "" {
		logger().Warn("ospf/transport: interface address event names no device")
		return
	}
	if p.Family != familyIPv4 {
		return
	}
	select {
	case queue <- addrEvent{name: p.Name, removed: removed}:
	default:
		logger().Warn("ospf/transport: address event queue full, event dropped; the periodic rescan re-opens the interface", "interface", p.Name)
	}
}

// enqueueInstanceAddrEvent decodes a named-instance iface address event and
// queues IPv4 changes belonging strictly to table. It runs on the event bus, so
// it does no socket work and never blocks.
func enqueueInstanceAddrEvent(queue chan<- addrEvent, table uint32, data string, removed bool) {
	var p ifaceevents.InstanceAddrPayload
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		logger().Warn("ospf/transport: undecodable instance interface address event",
			"code", diagnostic.CodeDoctorInternalDefect, "table", table, "err", err)
		return
	}
	if p.TableID != table {
		return
	}
	if p.Name == "" {
		logger().Warn("ospf/transport: instance interface address event names no device",
			"code", diagnostic.CodeDoctorInternalDefect, "table", table)
		return
	}
	if p.Family != familyIPv4 {
		return
	}
	select {
	case queue <- addrEvent{name: p.Name, removed: removed}:
	default:
		logger().Warn("ospf/transport: instance address event queue full, event dropped; the periodic rescan re-opens the interface",
			"code", codeDoctorOSPFRawSocket, "interface", p.Name, "table", table)
	}
}

// addrWorker applies queued address changes until stop closes.
//
// The OSPF socket of an interface is bound to an IPv4 source chosen at open.
// When an IPv4 address leaves an open interface the worker closes it and opens
// it again: the open fails when no IPv4 address remains, which takes the link
// out of OSPF (InterfaceDown), and otherwise re-binds to an address the device
// still holds. This is how an unnumbered link leaves OSPF when its donor goes
// down: iface withdraws the borrowed /32. An added address opens an enabled
// interface that is not open yet.
func (t *Transport) addrWorker(queue <-chan addrEvent, stop <-chan struct{}) {
	for {
		var ev addrEvent
		select {
		case ev = <-queue:
		case <-stop:
			return
		}
		t.mu.Lock()
		_, enabled := t.enabled[ev.name]
		_, open := t.interfaces[ev.name]
		t.mu.Unlock()
		if !enabled {
			continue
		}
		if ev.removed && open {
			if err := t.HandleLinkDown(ev.name); err != nil {
				logger().Warn("ospf/transport: close after address removal", "interface", ev.name, "err", err)
			}
		}
		// A failed open is how a link with no IPv4 address left leaves OSPF, so going on is
		// right. The rescan this worker starts with retries the open every rescanInterval
		// and logs each failure at WARN, which is where the operator reads it.
		// refuse-by-default: guards RescanInterfaces -- the periodic rescan retries this open and reports its failure at WARN
		if err := t.HandleLinkUp(ev.name); err != nil {
			logger().Info("ospf/transport: interface stays out of OSPF until it holds an IPv4 address", "interface", ev.name, "err", err)
		}
	}
}

func (t *Transport) RescanInterfaces() {
	t.mu.Lock()
	names := make([]string, 0, len(t.enabled))
	for name := range t.enabled {
		names = append(names, name)
	}
	t.mu.Unlock()
	for _, name := range names {
		known := t.openFailure(name)
		err := t.HandleLinkUp(name)
		if err == nil {
			continue
		}
		if err.Error() != known {
			logger().Warn("ospf/transport: rescan open interface", "interface", name, "err", err)
		}
	}
}

// CloseOpenInterfaces closes every currently-open interface socket while
// leaving interfaces enabled so OpenPendingInterfaces or RescanInterfaces can
// reopen them (for example when a named VRF device disappears or returns with
// a new ifindex).
func (t *Transport) CloseOpenInterfaces() error {
	t.mu.Lock()
	names := make([]string, 0, len(t.interfaces))
	for name := range t.interfaces {
		names = append(names, name)
	}
	t.mu.Unlock()
	var errs []error
	for _, name := range names {
		if err := t.HandleLinkDown(name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// OpenPendingInterfaces attempts to open every enabled interface that is not
// currently open, returning any open errors joined so callers such as
// vrffollow can retry with backoff.
func (t *Transport) OpenPendingInterfaces() error {
	t.mu.Lock()
	pending := make([]string, 0, len(t.enabled))
	for name := range t.enabled {
		if _, open := t.interfaces[name]; !open {
			pending = append(pending, name)
		}
	}
	t.mu.Unlock()
	var errs []error
	for _, name := range pending {
		if err := t.HandleLinkUp(name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (t *Transport) openFailure(name string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.openFailures[name]
}

func (t *Transport) noteOpen(name string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.openFailures, name)
	if err != nil {
		t.openFailures[name] = err.Error()
	}
}

func (t *Transport) noteControlFailure(name string, err error) {
	if err == nil {
		return
	}
	t.mu.Lock()
	prev := t.openFailures[name]
	msg := err.Error()
	t.openFailures[name] = msg
	t.mu.Unlock()
	if prev != msg {
		logger().Warn("ospf/transport: resolve control device for open interface; keeping old socket", "code", codeDoctorOSPFRawSocket, "interface", name, "err", err)
	}
}

func (t *Transport) resolveControlIndex(name string) (int, bool, error) {
	resolver, ok := t.backend.(controlIndexResolver)
	if !ok {
		return 0, false, nil
	}
	idx, err := resolver.ControlIndex(name)
	if err != nil {
		return 0, true, err
	}
	if idx <= 0 {
		return 0, true, errors.New("ospf/transport: resolved control device index must be positive")
	}
	return idx, true, nil
}

func (t *Transport) HandleLinkUp(name string) error {
	t.mu.Lock()
	closed := t.closed
	_, enabled := t.enabled[name]
	st, open := t.interfaces[name]
	t.mu.Unlock()
	if closed {
		return nil
	}
	// refuse-by-default: guards EnableInterface -- link-up events for interfaces OSPF has not enabled are ignored
	if !enabled {
		return nil
	}
	if open {
		return t.rebindIfMoved(name, st)
	}
	err := t.openNew(name)
	t.noteOpen(name, err)
	return err
}

func (t *Transport) openNew(name string) error {
	if t.backend == nil {
		return ErrNoBackend
	}
	handle, err := t.backend.OpenInterface(name, t.dropRecorder(name))
	if err != nil {
		return err
	}
	if err := handle.JoinAllSPFRouters(); err != nil {
		if cerr := handle.Close(); cerr != nil {
			logger().Warn("ospf/transport: close after join failure", "interface", name, "err", cerr)
		}
		return err
	}

	st := &ifaceState{name: name, handle: handle, ifindex: handle.IfIndex(), stop: make(chan struct{})}
	t.lifecycle.Lock()
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		t.lifecycle.Unlock()
		if cerr := handle.Close(); cerr != nil {
			logger().Warn("ospf/transport: close interface after transport close", "code", codeDoctorOSPFRawSocket, "interface", name, "err", cerr)
		}
		return nil
	}
	if _, stillEnabled := t.enabled[name]; !stillEnabled {
		t.mu.Unlock()
		t.lifecycle.Unlock()
		if cerr := handle.Close(); cerr != nil {
			logger().Warn("ospf/transport: close disabled interface", "interface", name, "err", cerr)
		}
		return nil
	}
	if _, dup := t.interfaces[name]; dup {
		t.mu.Unlock()
		t.lifecycle.Unlock()
		if cerr := handle.Close(); cerr != nil {
			logger().Warn("ospf/transport: close duplicate interface", "interface", name, "err", cerr)
		}
		return nil
	}
	t.interfaces[name] = st
	delete(t.openFailures, name)
	t.metrics.socketsOpen.With(t.metricInstanceLocked()).Set(float64(len(t.interfaces) * socketsPerInterface))
	onUp := t.onUp
	t.wg.Go(func() { t.rxLoop(st) })
	t.mu.Unlock()
	t.lifecycle.Unlock()

	if onUp != nil {
		onUp(handle.IfIndex(), name)
	}
	return nil
}

func (t *Transport) rebindIfMoved(name string, st *ifaceState) error {
	newIdx, supported, err := t.resolveControlIndex(name)
	// refuse-by-default: guards HandleLinkUp -- backends without ControlIndex do not support control-device rebind
	if !supported {
		return nil
	}
	// refuse-by-default: guards HandleLinkUp -- unresolved control device keeps the active handle until the next event or rescan
	if err != nil {
		t.noteControlFailure(name, err)
		return nil
	}
	if newIdx == st.ifindex {
		t.noteOpen(name, nil)
		return nil
	}
	if t.backend == nil {
		return ErrNoBackend
	}
	newHandle, err := t.backend.OpenInterface(name, t.dropRecorder(name))
	if err != nil {
		t.noteOpen(name, err)
		return err
	}
	if err := newHandle.JoinAllSPFRouters(); err != nil {
		if cerr := newHandle.Close(); cerr != nil {
			logger().Warn("ospf/transport: close after rebind join failure", "code", codeDoctorOSPFRawSocket, "interface", name, "err", cerr)
		}
		t.noteOpen(name, err)
		return err
	}
	t.mu.Lock()
	wantDR := t.allDRouters[name]
	t.mu.Unlock()
	if wantDR {
		if err := newHandle.JoinAllDRouters(); err != nil {
			if cerr := newHandle.Close(); cerr != nil {
				logger().Warn("ospf/transport: close after rebind AllDRouters join failure", "code", codeDoctorOSPFRawSocket, "interface", name, "err", cerr)
			}
			t.noteOpen(name, err)
			return err
		}
	}

	newSt := &ifaceState{
		name:    name,
		handle:  newHandle,
		ifindex: newHandle.IfIndex(),
		stop:    make(chan struct{}),
	}

	t.lifecycle.Lock()
	t.mu.Lock()
	if !t.rebindTargetActiveLocked(name, st) {
		t.mu.Unlock()
		t.lifecycle.Unlock()
		t.closeUnusedRebind(name, newHandle)
		return nil
	}
	if nowDR := t.allDRouters[name]; nowDR != wantDR {
		t.mu.Unlock()
		var syncErr error
		if nowDR {
			syncErr = newHandle.JoinAllDRouters()
		} else {
			syncErr = newHandle.LeaveAllDRouters()
		}
		if syncErr != nil {
			t.lifecycle.Unlock()
			t.closeUnusedRebind(name, newHandle)
			t.noteOpen(name, syncErr)
			return syncErr
		}
		t.mu.Lock()
		if !t.rebindTargetActiveLocked(name, st) {
			t.mu.Unlock()
			t.lifecycle.Unlock()
			t.closeUnusedRebind(name, newHandle)
			return nil
		}
	}
	t.interfaces[name] = newSt
	delete(t.openFailures, name)
	t.metrics.socketsOpen.With(t.metricInstanceLocked()).Set(float64(len(t.interfaces) * socketsPerInterface))
	t.wg.Go(func() { t.rxLoop(newSt) })
	t.mu.Unlock()

	// Retire the old state before closing the old socket so receiveEnded sees
	// both the closed stop channel and the replaced map entry and never calls onDown.
	close(st.stop)
	if cerr := st.handle.Close(); cerr != nil {
		logger().Warn("ospf/transport: close old handle on rebind", "code", codeDoctorOSPFRawSocket, "interface", name, "err", cerr)
	}
	t.lifecycle.Unlock()
	return nil
}

func (t *Transport) rebindTargetActiveLocked(name string, st *ifaceState) bool {
	if t.closed {
		return false
	}
	if _, enabled := t.enabled[name]; !enabled {
		return false
	}
	cur, open := t.interfaces[name]
	if !open {
		return false
	}
	return cur == st
}

func (t *Transport) closeUnusedRebind(name string, handle InterfaceHandle) {
	if cerr := handle.Close(); cerr != nil {
		logger().Warn("ospf/transport: close unused rebind handle", "code", codeDoctorOSPFRawSocket, "interface", name, "err", cerr)
	}
}

func (t *Transport) HandleLinkDown(name string) error {
	return t.linkDown(name, nil)
}

// linkDown closes the open interface name. With only non-nil it closes the
// interface only while only is still its open state, so receiveEnded never
// closes an interface a link-down and link-up already replaced.
func (t *Transport) linkDown(name string, only *ifaceState) error {
	t.lifecycle.Lock()
	defer t.lifecycle.Unlock()
	t.mu.Lock()
	st, open := t.interfaces[name]
	// refuse-by-default: guards HandleLinkDown -- closing an already-closed interface is an idempotent no-op
	if !open {
		t.mu.Unlock()
		return nil
	}
	if only != nil && st != only {
		t.mu.Unlock()
		return nil
	}
	delete(t.interfaces, name)
	delete(t.allDRouters, name)
	t.metrics.socketsOpen.With(t.metricInstanceLocked()).Set(float64(len(t.interfaces) * socketsPerInterface))
	onDown := t.onDown
	t.mu.Unlock()

	close(st.stop)
	ifindex := st.ifindex
	err := st.handle.Close()
	if onDown != nil {
		onDown(ifindex, name)
	}
	return err
}
func (t *Transport) dropRecorder(name string) dropRecorder {
	return func(reason string) {
		t.metrics.packetsDropped.With(name, reason, t.metricInstance()).Inc()
	}
}

func (t *Transport) RecordDrop(name, reason string) {
	t.metrics.packetsDropped.With(name, reason, t.metricInstance()).Inc()
}

// rxLoop is the fan-in task of one open interface: it counts each packet the
// backend's reader queues and hands it to the engine, until HandleLinkDown
// closes st.stop. A panic here, or a reader that ended on its own, takes the
// interface down through receiveEnded.
func (t *Transport) rxLoop(st *ifaceState) {
	defer receivePanics().fanIn.Contain(st.describe, func(*taskguard.Panic) { t.receiveEnded(st) })

	recv := st.handle.Recv()
	for {
		select {
		case <-st.stop:
			return
		case pkt, ok := <-recv:
			if !ok {
				t.receiveEnded(st)
				return
			}
			t.metrics.packetsReceived.With(st.name, packetTypeLabel(pkt.Payload), t.metricInstance()).Inc()
			pkt.Closed = st.stop
			select {
			case t.deliver <- pkt:
			case <-st.stop:
				return
			}
		}
	}
}

var (
	ErrNoBackend          = errors.New("ospf/transport: no backend")
	ErrInterfaceNotOpen   = errors.New("ospf/transport: interface not open")
	ErrInvalidDestination = errors.New("ospf/transport: invalid destination")
	errSigningRefused     = errors.New("ospf/transport: packet signing refused")
)

// SendPacket sends final OSPF bytes to dst on name. The payload is sent
// byte-for-byte; packet construction and validation are not transport concerns.
func (t *Transport) SendPacket(name string, dst netip.Addr, payload []byte) error {
	if !dst.Is4() {
		return ErrInvalidDestination
	}
	t.mu.Lock()
	st, open := t.interfaces[name]
	signer := t.signer
	t.mu.Unlock()
	if !open {
		return ErrInterfaceNotOpen
	}
	if signer != nil {
		payload = signer(name, payload)
		if payload == nil {
			t.metrics.packetsDropped.With(name, "send-error", t.metricInstance()).Inc()
			return errSigningRefused
		}
	}
	if err := st.handle.Send(dst, payload); err != nil {
		t.metrics.packetsDropped.With(name, "send-error", t.metricInstance()).Inc()
		return err
	}
	t.metrics.packetsSent.With(name, packetTypeLabel(payload), t.metricInstance()).Inc()
	return nil
}

// routedSender is the optional capability of an InterfaceHandle to send a unicast packet
// ROUTED (TTL > 1) instead of on the TTL-1 link-local socket. The Linux backend implements
// it; a handle without it falls back to the ordinary Send.
type routedSender interface {
	SendRouted(dst netip.Addr, payload []byte) error
}

// SendPacketRouted sends OSPF bytes to a unicast dst on name with a routed TTL (> 1), for
// virtual links whose packets must traverse a transit area rather than a single link (RFC
// 2328 section 8.1 / section 15). src is unused for IPv4 (the kernel selects the source
// from the routed egress); it exists so the engine's address-family-neutral Transport
// interface can also carry the OSPFv3 global source.
func (t *Transport) SendPacketRouted(name string, dst, _ netip.Addr, payload []byte) error {
	if !dst.Is4() {
		return ErrInvalidDestination
	}
	t.mu.Lock()
	st, open := t.interfaces[name]
	signer := t.signer
	t.mu.Unlock()
	if !open {
		return ErrInterfaceNotOpen
	}
	if signer != nil {
		payload = signer(name, payload)
		if payload == nil {
			t.metrics.packetsDropped.With(name, "send-error", t.metricInstance()).Inc()
			return errSigningRefused
		}
	}
	var err error
	if rs, ok := st.handle.(routedSender); ok {
		err = rs.SendRouted(dst, payload)
	} else {
		err = st.handle.Send(dst, payload)
	}
	if err != nil {
		t.metrics.packetsDropped.With(name, "send-error", t.metricInstance()).Inc()
		return err
	}
	t.metrics.packetsSent.With(name, packetTypeLabel(payload), t.metricInstance()).Inc()
	return nil
}

func (t *Transport) JoinAllDRouters(name string) error {
	t.mu.Lock()
	st, open := t.interfaces[name]
	if !open {
		t.mu.Unlock()
		return ErrInterfaceNotOpen
	}
	t.allDRouters[name] = true
	t.mu.Unlock()

	err := st.handle.JoinAllDRouters()
	t.mu.Lock()
	cur, stillOpen := t.interfaces[name]
	wantDR := t.allDRouters[name]
	t.mu.Unlock()
	if stillOpen && cur != st && wantDR {
		return cur.handle.JoinAllDRouters()
	}
	if err != nil {
		t.mu.Lock()
		if cur, ok := t.interfaces[name]; ok && cur == st {
			delete(t.allDRouters, name)
		}
		t.mu.Unlock()
		return err
	}
	return nil
}

func (t *Transport) LeaveAllDRouters(name string) error {
	t.mu.Lock()
	st, open := t.interfaces[name]
	if !open {
		t.mu.Unlock()
		return ErrInterfaceNotOpen
	}
	delete(t.allDRouters, name)
	t.mu.Unlock()

	err := st.handle.LeaveAllDRouters()
	t.mu.Lock()
	cur, stillOpen := t.interfaces[name]
	wantDR := t.allDRouters[name]
	t.mu.Unlock()
	if stillOpen && cur != st && !wantDR {
		return cur.handle.LeaveAllDRouters()
	}
	return err
}

func (t *Transport) InterfaceOpen(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.interfaces[name]
	return ok
}

func (t *Transport) OpenInterfaceCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.interfaces)
}

func (t *Transport) InterfaceNameByIfIndex(ifindex int) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for name, st := range t.interfaces {
		if st.ifindex == ifindex {
			return name, true
		}
	}
	return "", false
}

func (t *Transport) Close() {
	t.mu.Lock()
	t.closed = true
	teardown := t.teardown
	t.teardown = nil
	names := make([]string, 0, len(t.interfaces))
	for name := range t.interfaces {
		names = append(names, name)
	}
	t.mu.Unlock()
	for _, fn := range teardown {
		fn()
	}
	for _, name := range names {
		if err := t.HandleLinkDown(name); err != nil {
			logger().Warn("ospf/transport: close interface", "interface", name, "err", err)
		}
	}
	t.wg.Wait()
}

// StripIPv4Header removes the IPv4 header delivered by a raw socket and returns
// the OSPF payload and source address from the IP header. It rejects short
// datagrams, illegal IHL values, and IHL overruns before slicing.
func StripIPv4Header(data []byte) ([]byte, netip.Addr, bool) {
	if len(data) < 20 {
		return nil, netip.Addr{}, false
	}
	ihl := int(data[0]&0x0f) * 4
	if ihl < 20 || ihl > len(data) {
		return nil, netip.Addr{}, false
	}
	src := netip.AddrFrom4([4]byte{data[12], data[13], data[14], data[15]})
	return data[ihl:], src, true
}
