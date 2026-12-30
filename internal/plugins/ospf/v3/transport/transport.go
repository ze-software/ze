// Design: docs/architecture/ospf/ospfv3-3-ipv6-transport.md -- OSPFv3 raw IPv6 transport orchestrator
// RFC: standards/rfc/short/rfc5340.md (§2.9 transport, §A.3.1 checksum, §4.2.1 Instance ID demux)

package transport

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/v3/types"
	"github.com/ze-software/ze/internal/plugins/ospf/wire"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	rescanInterval = 30 * time.Second
	// addrQueueDepth bounds named-instance IPv6 address events waiting for the
	// worker. A full queue drops the event with a warning; the periodic rescan
	// still re-opens an interface whose link-local address came back.
	addrQueueDepth = 64
	// One raw IPv6 PacketConn per interface (the OSPFv2 sibling used two FDs for a
	// separate RX/TX split; the ipv6.PacketConn serves both directions).
	socketsPerInterface = 1

	dropShort            = "short"
	dropInstanceMismatch = "instance-mismatch"
	dropSendError        = "send-error"
)

var loggerPtr atomic.Pointer[slog.Logger]

func init() { loggerPtr.Store(slogutil.DiscardLogger()) }

func logger() *slog.Logger { return loggerPtr.Load() }

// SetLogger installs the package logger (production wires the daemon logger).
func SetLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// RawPacket is one received OSPFv3 datagram. Unlike the OSPFv2 sibling there is no
// IP header to strip: an IPv6 raw socket delivers the upper-layer payload, and
// Src/Dst/HopLimit come from the ancillary control message. Payload is owned by
// the receiver (the backend copies out of its shared receive buffer before
// queueing) and is the FULL received datagram. RFC 5340 §A.3.1 binds the checksum
// to the OSPF packet length, so the ospfv3-4 dispatcher MUST verify the checksum
// over Payload[:Header.Length], not the whole Payload (a datagram may carry
// trailing bytes such as an LLS block).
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

// InterfaceHandle is one open per-interface OSPFv3 raw IPv6 socket. Send takes the
// explicit source address (the interface link-local) so the on-wire source equals
// the address fed to the checksum pseudo-header (RFC 5340 §A.3.1); LinkLocalSource
// reports that address so the orchestrator can finalize the checksum.
//
// LinkLocalSource stays exported even though its only cross-package callers are test
// backends (internal/plugins/ospf/instance_v6_test.go fakeV6Handle): InterfaceHandle is
// the transport's pluggable-backend seam, so an interface method cannot be unexported
// without making the interface un-implementable from other packages. This is the spec's
// "keep + justify (public API used by tests)" outcome for ze-repository-check's heuristic.
type InterfaceHandle interface {
	IfIndex() int
	LinkLocalSource() netip.Addr
	Send(dst, src netip.Addr, payload []byte) error
	Recv() <-chan RawPacket
	JoinAllSPFRouters() error
	JoinAllDRouters() error
	LeaveAllDRouters() error
	Close() error
}

// DropRecorder reports a backend-level receive drop (e.g. a socket read error)
// through the transport-owned metrics; the orchestrator owns short/Instance-ID
// drop accounting. It is exported (like ospf/transport.DropRecorder) so an
// out-of-package fake Backend can satisfy the interface in tests.
type DropRecorder func(reason string)

// Backend opens per-interface raw sockets. Tests substitute a fake backend.
type Backend interface {
	OpenInterface(name string, recordDrop DropRecorder) (InterfaceHandle, error)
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
	// source is the link-local the interface was secured with. The handle's own can change
	// later, while the kernel checks an address for a duplicate (moved).
	source netip.Addr
}

// moved reports whether the interface uses, or has to use, another link-local than the one
// it was secured with. The handle changes its own source while the kernel still checks the
// first one for a duplicate, and both addresses can then be on the interface.
func (st *ifaceState) moved() (bool, error) {
	if st.handle.LinkLocalSource() != st.source {
		return true, nil
	}
	if watcher, ok := st.handle.(sourceWatcher); ok {
		return watcher.SourceGone(st.source)
	}
	return false, nil
}

// Transport is the OSPFv3 raw IPv6 transport orchestrator.
type Transport struct {
	backend Backend

	mu          sync.Mutex
	enabled     map[string]types.InstanceID
	interfaces  map[string]*ifaceState
	allDRouters map[string]bool

	deliver       chan RawPacket
	onDown        func(ifindex int, name string)
	onUp          func(ifindex int, name string)
	onRebinding   func(name string, oldIfIndex int)
	onMoved       func(name string, oldIfIndex, newIfIndex int)
	onRebindAbort func(newIfIndex int, name string)
	secure        func(ifindex int, name string) error
	signer        func(name string, payload []byte) []byte

	// lifecycle is held while an opened socket is secured and published, and while an
	// interface is closed, so a close and the open that follows it never overlap. It is
	// taken before mu and never under it. opening is the interface being secured, and mu
	// guards it.
	lifecycle sync.Mutex
	opening   *ifaceState
	// closed is set by Close. No interface opens after it, so Close waits only for tasks it
	// stopped itself.
	closed bool
	// openFailures holds why each interface did not open the last time, so a rescan logs a
	// lasting failure once.
	openFailures map[string]string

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
		enabled:      make(map[string]types.InstanceID),
		interfaces:   make(map[string]*ifaceState),
		allDRouters:  make(map[string]bool),
		openFailures: make(map[string]string),
		ifaceSubs:    make(map[string]func()),
		subscribe:    iface.Subscribe,
		deliver:      make(chan RawPacket, 256),
		metrics:      nopTransportMetrics(),
	}
}

// SetMetrics installs the telemetry registry; the four transport series register
// against it.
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

// EnableInterface enables name with the engine's configured Instance ID, the one the
// receive filter keeps (RFC 5340 §4.2.1).
func (t *Transport) EnableInterface(name string, instanceID uint8) {
	t.enableInterfaceInstance(name, types.InstanceID(instanceID))
}

// enableInterfaceInstance marks an interface as OSPFv3-enabled with a specific Instance
// ID (RFC 5340 §4.2.1). It is opened only when a link-up event or rescan says the
// interface is up and a link-local source is available.
func (t *Transport) enableInterfaceInstance(name string, instanceID types.InstanceID) {
	t.mu.Lock()
	t.enabled[name] = instanceID
	wired := t.eventsWired
	t.mu.Unlock()
	if wired {
		t.subscribeIface(name)
	}
}

// DisableInterface unmarks an interface and closes it if open.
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
		logger().Warn("ospfv3/transport: close on disable", "interface", name, "err", err)
	}
}

// SetSigner installs a hook that authenticates (signs) every outgoing OSPFv3
// packet just before it is sent. The hook returns the wire bytes to transmit. When
// a signer is set the transport does NOT finalize the packet checksum: RFC 7166
// §2.2 leaves the checksum zero and the Authentication Trailer covers integrity.
// ospfv3-12 owns the signer.
func (t *Transport) SetSigner(fn func(name string, payload []byte) []byte) {
	t.mu.Lock()
	t.signer = fn
	t.mu.Unlock()
}

// OnInterfaceDown registers the engine teardown callback for a closed interface.
func (t *Transport) OnInterfaceDown(fn func(ifindex int, name string)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onDown = fn
}

// OnInterfaceUp registers the engine callback for a newly-opened interface.
func (t *Transport) OnInterfaceUp(fn func(ifindex int, name string)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onUp = fn
}

// OnInterfaceRebinding registers a hook called before an open interface is
// rebound to a recreated control device, so the engine can preserve its active
// OSPFv3 Interface ID before the swap.
func (t *Transport) OnInterfaceRebinding(fn func(name string, oldIfIndex int)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onRebinding = fn
}

// OnInterfaceMoved registers a post-retire callback invoked once after an open
// interface rebinds to a new control device ifindex and its old socket has been
// closed (without calling OnInterfaceDown).
func (t *Transport) OnInterfaceMoved(fn func(name string, oldIfIndex, newIfIndex int)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onMoved = fn
}

// OnRebindFailed registers a cleanup hook called if rebind fails after
// SetSecurer succeeded on the new socket, so the caller can remove newIfIndex
// IPsec entries without disturbing oldIfIndex.
func (t *Transport) OnRebindFailed(fn func(newIfIndex int, name string)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onRebindAbort = fn
}

// SetSecurer registers what protects an interface before OSPFv3 uses it. fn runs when the
// socket exists, has joined no group and is read by nothing. InterfaceSource and
// InterfaceSocket answer for the interface while fn runs. An error closes the socket and
// keeps the interface down, and the rescan tries again. The OnInterfaceDown callback
// undoes what fn did. The caller MUST set fn before the first interface opens.
func (t *Transport) SetSecurer(fn func(ifindex int, name string) error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.secure = fn
}

// Receive returns the channel of received OSPFv3 datagrams.
func (t *Transport) Receive() <-chan RawPacket { return t.deliver }

// SubscribeIfaceEvents wires interface up/down (and addr-added, surfaced as a
// non-down event) to per-interface open/close, with a periodic rescan backstop.
func (t *Transport) SubscribeIfaceEvents(eb ze.EventBus) func() {
	return t.subscribeIfaceEventsForTableWithRescan(eb, ni.DefaultTableID, rescanInterval)
}

// SubscribeIfaceEventsForTable wires link and address events for one routing
// table. The default table (0 or 254) keeps link subscriptions unchanged; a
// named instance table (1000..1999) also subscribes strictly to
// instance-addr-added/instance-addr-removed filtered by table.
func (t *Transport) SubscribeIfaceEventsForTable(eb ze.EventBus, table uint32) func() {
	return t.subscribeIfaceEventsForTableWithRescan(eb, table, rescanInterval)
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

	named := table != 0 && table != ni.DefaultTableID
	var (
		unsubAddr []func()
		stopAddr  chan struct{}
	)
	if named {
		// The queue is never closed, only stopAddr is: a handler racing the
		// unsubscribe can still send without panicking, and nobody drains it.
		addrQueue := make(chan addrEvent, addrQueueDepth)
		stopAddr = make(chan struct{})
		t.wg.Go(func() { t.addrWorker(addrQueue, stopAddr) })
		unsubAddr = []func(){
			eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventInstanceAddrRemoved, events.AsString(func(data string) {
				enqueueInstanceAddrEvent(addrQueue, table, data, true)
			})),
			eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventInstanceAddrAdded, events.AsString(func(data string) {
				enqueueInstanceAddrEvent(addrQueue, table, data, false)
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
			if stopAddr != nil {
				close(stopAddr)
			}
			close(stopRescan)
		})
	}
	t.mu.Lock()
	t.teardown = append(t.teardown, cleanup)
	t.mu.Unlock()
	return cleanup
}

// addrEvent is one named-instance IPv6 address change reported by the iface monitor.
type addrEvent struct {
	name    string
	address netip.Addr
	removed bool
}

// enqueueInstanceAddrEvent decodes a named-instance iface address event and
// queues IPv6 changes belonging strictly to table. It runs on the event bus, so
// it does no socket work and never blocks.
func enqueueInstanceAddrEvent(queue chan<- addrEvent, table uint32, data string, removed bool) {
	var p ifaceevents.InstanceAddrPayload
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		logger().Warn("ospfv3/transport: undecodable instance interface address event",
			"code", diagnostic.CodeDoctorInternalDefect, "table", table, "err", err)
		return
	}
	if p.TableID != table {
		return
	}
	if p.Name == "" {
		logger().Warn("ospfv3/transport: instance interface address event names no device",
			"code", diagnostic.CodeDoctorInternalDefect, "table", table)
		return
	}
	if p.Family != "ipv6" {
		return
	}
	var addr netip.Addr
	if p.Address != "" {
		if parsed, err := netip.ParseAddr(p.Address); err == nil {
			addr = parsed.Unmap()
		}
	}
	select {
	case queue <- addrEvent{name: p.Name, address: addr, removed: removed}:
	default:
		logger().Warn("ospfv3/transport: instance address event queue full, event dropped; the periodic rescan re-opens the interface",
			"code", codeDoctorOSPFv3RawSocket, "interface", p.Name, "table", table)
	}
}

// addrWorker applies queued named-instance IPv6 address changes until stop closes.
//
// When a removed IPv6 address matches the open socket's link-local source (or
// closeMoved detects the source changed), the socket closes and HandleLinkUp
// retries against any remaining usable link-local (leaving the interface out of
// OSPFv3 if none remains). Removing an unrelated global unicast address leaves
// the link-local socket untouched. An added IPv6 address retries HandleLinkUp
// for an interface that was waiting for its link-local source (IPv6 DAD).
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
		st, open := t.interfaces[ev.name]
		t.mu.Unlock()
		if !enabled {
			continue
		}
		if ev.removed && open {
			switch {
			case t.controlIndexChangedOrMissing(ev.name, st):
				// The control device moved or is recreating; let HandleLinkUp rebind when ready.
			case ev.address.IsValid() && st.source == ev.address:
				if err := t.linkDown(ev.name, st); err != nil {
					logger().Warn("ospfv3/transport: close after link-local address removal",
						"code", codeDoctorOSPFv3RawSocket, "interface", ev.name, "err", err)
				}
			default:
				t.closeMoved(ev.name)
			}
		} else if open {
			t.closeMoved(ev.name)
		}
		// A failed open is how a link with no usable link-local stays out of OSPFv3
		// until DAD completes or a new link-local is assigned; RescanInterfaces retries.
		// refuse-by-default: guards RescanInterfaces -- the periodic rescan retries this open and reports its failure at WARN
		if err := t.HandleLinkUp(ev.name); err != nil {
			logger().Info("ospfv3/transport: interface stays out of OSPFv3 until it holds a usable IPv6 link-local address",
				"interface", ev.name, "err", err)
		}
	}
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
				// Link-up and addr-added both retry the open; HandleLinkUp is
				// idempotent, so an addr-added after a pending open (IPv6 DAD) now
				// completes it. An address event can also mean that the open socket's
				// address is gone.
				t.closeMoved(ev.Name)
				err = t.HandleLinkUp(ev.Name)
			}
			if err != nil {
				logger().Warn("ospfv3/transport: iface event handling", "interface", ev.Name, "kind", string(ev.Kind), "err", err)
			}
		}
	})
}

// RescanInterfaces re-attempts an open for every enabled-but-not-open interface, and opens
// an interface again whose socket has an address the interface no longer has.
// This backstops a pending open whose link-local source was not yet ready at
// link-up (IPv6 DAD).
//
// The caller of the first open got its error, so a rescan logs a failure only when it is
// not the one of the attempt before.
func (t *Transport) RescanInterfaces() {
	t.mu.Lock()
	names := make([]string, 0, len(t.enabled))
	for name := range t.enabled {
		names = append(names, name)
	}
	t.mu.Unlock()
	for _, name := range names {
		t.closeMoved(name)
		known := t.openFailure(name)
		err := t.HandleLinkUp(name)
		if err == nil {
			continue
		}
		if err.Error() != known {
			logger().Warn("ospfv3/transport: rescan open interface", "interface", name, "err", err)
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

// noteOpen keeps how an attempt to open an interface ended.
func (t *Transport) noteOpen(name string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.openFailures, name)
	if err != nil {
		t.openFailures[name] = err.Error()
	}
}

// sourceWatcher is the optional capability of an InterfaceHandle to tell that the
// interface no longer has the address source. A test backend without it keeps its address.
type sourceWatcher interface {
	SourceGone(source netip.Addr) (bool, error)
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
		return 0, true, errors.New("ospfv3/transport: resolved control device index must be positive")
	}
	return idx, true, nil
}

func (t *Transport) controlIndexChangedOrMissing(name string, st *ifaceState) bool {
	newIdx, supported, err := t.resolveControlIndex(name)
	if !supported {
		return false
	}
	if err != nil {
		return true
	}
	return newIdx != st.ifindex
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
		logger().Warn("ospfv3/transport: resolve control device for open interface; keeping old socket", "code", codeDoctorOSPFv3RawSocket, "interface", name, "err", err)
	}
}

// closeMoved closes an open interface that has another link-local than the one it was
// secured with on the same control device. When the control device itself moved to a
// new kernel ifindex (or is temporarily missing while recreating), closeMoved leaves
// the old socket open so HandleLinkUp can rebind in place without OnInterfaceDown.
func (t *Transport) closeMoved(name string) {
	t.mu.Lock()
	st, open := t.interfaces[name]
	t.mu.Unlock()
	if !open {
		return
	}
	if t.controlIndexChangedOrMissing(name, st) {
		return
	}
	moved, err := st.moved()
	if err != nil {
		logger().Warn("ospfv3/transport: cannot tell whether the interface has a new link-local address, so OSPFv3 keeps its socket",
			"code", codeDoctorOSPFv3RawSocket, "interface", name, "err", err)
		return
	}
	if !moved {
		return
	}
	logger().Info("ospfv3/transport: the interface has a new link-local address, so OSPFv3 opens it again", "interface", name)
	if err := t.linkDown(name, st); err != nil {
		logger().Warn("ospfv3/transport: close an interface whose link-local changed",
			"code", codeDoctorOSPFv3RawSocket, "interface", name, "err", err)
	}
}

// HandleLinkUp opens the per-interface socket, secures it (SetSecurer), joins ff02::5,
// and starts the RX loop. For an already-open interface whose control device moved to a
// new kernel ifindex, it rebinds in place without calling OnInterfaceDown. A backend
// error (including ErrNoLinkLocal while the link-local source is still tentative) or a
// refusal to secure leaves the interface in its previous state for the rescan to retry.
func (t *Transport) HandleLinkUp(name string) error {
	t.mu.Lock()
	closed := t.closed
	_, enabled := t.enabled[name]
	st, open := t.interfaces[name]
	t.mu.Unlock()
	if closed {
		return nil
	}
	// refuse-by-default: guards EnableInterface -- link-up events for interfaces OSPFv3 has not enabled are ignored
	if !enabled {
		return nil
	}
	if open {
		err := t.rebindIfMoved(name, st)
		return err
	}
	err := t.open(name)
	t.noteOpen(name, err)
	return err
}

func (t *Transport) open(name string) error {
	if t.backend == nil {
		return ErrNoBackend
	}
	handle, err := t.backend.OpenInterface(name, t.dropRecorder(name))
	if err != nil {
		return err
	}
	st := &ifaceState{name: name, handle: handle, ifindex: handle.IfIndex(), stop: make(chan struct{}), source: handle.LinkLocalSource()}
	published, err := t.publish(st)
	if err != nil {
		return err
	}
	if !published {
		return nil
	}

	t.wg.Go(func() { t.rxLoop(st) })
	t.mu.Lock()
	onUp := t.onUp
	t.mu.Unlock()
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

	t.mu.Lock()
	onRebinding := t.onRebinding
	t.mu.Unlock()
	if onRebinding != nil {
		onRebinding(name, st.ifindex)
	}

	newHandle, err := t.backend.OpenInterface(name, t.dropRecorder(name))
	if err != nil {
		t.noteOpen(name, err)
		return err
	}
	newSt := &ifaceState{
		name:    name,
		handle:  newHandle,
		ifindex: newHandle.IfIndex(),
		stop:    make(chan struct{}),
		source:  newHandle.LinkLocalSource(),
	}

	rebound, err := t.publishRebind(st, newSt)
	if err != nil {
		t.noteOpen(name, err)
		return err
	}
	if !rebound {
		return nil
	}

	t.mu.Lock()
	onMoved := t.onMoved
	t.mu.Unlock()
	if onMoved != nil {
		onMoved(name, st.ifindex, newSt.ifindex)
	}
	return nil
}

func (t *Transport) rebindTargetActiveLocked(name string, oldSt *ifaceState) bool {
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
	return cur == oldSt
}

func (t *Transport) publishRebind(oldSt, newSt *ifaceState) (bool, error) {
	t.lifecycle.Lock()
	defer t.lifecycle.Unlock()

	t.mu.Lock()
	if !t.rebindTargetActiveLocked(newSt.name, oldSt) {
		t.mu.Unlock()
		t.closeUnpublished(newSt)
		return false, nil
	}
	wantDR := t.allDRouters[newSt.name]
	secure, onRebindAbort := t.secure, t.onRebindAbort
	t.opening = newSt
	t.mu.Unlock()

	if secure != nil {
		if err := secure(newSt.ifindex, newSt.name); err != nil {
			t.endOpening()
			t.closeUnpublished(newSt)
			return false, err
		}
	}
	err := joinSecured(newSt)
	if err == nil && wantDR {
		err = newSt.handle.JoinAllDRouters()
	}
	if err != nil {
		t.endOpening()
		t.closeUnpublished(newSt)
		if secure != nil && onRebindAbort != nil {
			onRebindAbort(newSt.ifindex, newSt.name)
		}
		return false, err
	}

	t.mu.Lock()
	if !t.rebindTargetActiveLocked(newSt.name, oldSt) {
		t.opening = nil
		t.mu.Unlock()
		t.closeUnpublished(newSt)
		if secure != nil && onRebindAbort != nil {
			onRebindAbort(newSt.ifindex, newSt.name)
		}
		return false, nil
	}
	if nowDR := t.allDRouters[newSt.name]; nowDR != wantDR {
		t.mu.Unlock()
		var syncErr error
		if nowDR {
			syncErr = newSt.handle.JoinAllDRouters()
		} else {
			syncErr = newSt.handle.LeaveAllDRouters()
		}
		if syncErr != nil {
			t.endOpening()
			t.closeUnpublished(newSt)
			if secure != nil && onRebindAbort != nil {
				onRebindAbort(newSt.ifindex, newSt.name)
			}
			return false, syncErr
		}
		t.mu.Lock()
		if !t.rebindTargetActiveLocked(newSt.name, oldSt) {
			t.opening = nil
			t.mu.Unlock()
			t.closeUnpublished(newSt)
			if secure != nil && onRebindAbort != nil {
				onRebindAbort(newSt.ifindex, newSt.name)
			}
			return false, nil
		}
	}

	t.opening = nil
	t.interfaces[newSt.name] = newSt
	delete(t.openFailures, newSt.name)
	t.metrics.socketsOpen.With(t.metricInstanceLocked()).Set(float64(len(t.interfaces) * socketsPerInterface))
	t.mu.Unlock()

	// Retire the old state and close the old socket before starting the new
	// reader and before OnInterfaceMoved runs post-retire IPsec cleanup.
	close(oldSt.stop)
	if cerr := oldSt.handle.Close(); cerr != nil {
		logger().Warn("ospfv3/transport: close old handle on rebind", "code", codeDoctorOSPFv3RawSocket, "interface", newSt.name, "err", cerr)
	}
	t.wg.Go(func() { t.rxLoop(newSt) })
	return true, nil
}

// publish secures st and makes it the open state of its interface. It answers false when
// the interface was disabled, or opened by another caller, while the backend opened st.
// It closes the handle in every case but success.
func (t *Transport) publish(st *ifaceState) (bool, error) {
	t.lifecycle.Lock()
	defer t.lifecycle.Unlock()

	t.mu.Lock()
	secure, onDown := t.secure, t.onDown
	wanted := t.wantedLocked(st.name)
	if wanted {
		t.opening = st
	}
	t.mu.Unlock()
	if !wanted {
		t.closeUnpublished(st)
		return false, nil
	}

	if secure != nil {
		if err := secure(st.handle.IfIndex(), st.name); err != nil {
			t.endOpening()
			t.closeUnpublished(st)
			return false, err
		}
	}
	err := joinSecured(st)
	if err == nil && t.publishSecured(st) {
		return true, nil
	}
	t.endOpening()
	// The interface is secured and OSPFv3 will not use it. The socket closes first, and
	// then the down callback takes the protection off.
	t.closeUnpublished(st)
	if secure != nil && onDown != nil {
		onDown(st.handle.IfIndex(), st.name)
	}
	return false, err
}

// wantedLocked reports whether the interface is enabled and not open, on a transport that
// is not closed. The caller holds t.mu.
func (t *Transport) wantedLocked(name string) bool {
	if t.closed {
		return false
	}
	if _, enabled := t.enabled[name]; !enabled {
		return false
	}
	_, open := t.interfaces[name]
	return !open
}

// publishSecured makes st the open state of its interface, unless the interface was
// disabled while st was secured. The caller holds t.lifecycle.
func (t *Transport) publishSecured(st *ifaceState) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.wantedLocked(st.name) {
		return false
	}
	t.opening = nil
	t.interfaces[st.name] = st
	t.metrics.socketsOpen.With(t.metricInstanceLocked()).Set(float64(len(t.interfaces) * socketsPerInterface))
	return true
}

func (t *Transport) endOpening() {
	t.mu.Lock()
	t.opening = nil
	t.mu.Unlock()
}

func (t *Transport) closeUnpublished(st *ifaceState) {
	if err := st.handle.Close(); err != nil {
		logger().Warn("ospfv3/transport: close an interface that did not open",
			"code", codeDoctorOSPFv3RawSocket, "interface", st.name, "err", err)
	}
}

// queueDiscarder is the optional capability of an InterfaceHandle to drop what its socket
// received so far. A test backend without a socket does not have it.
type queueDiscarder interface {
	DiscardQueued() error
}

// joinSecured starts the reception of a secured socket. The socket received from the
// moment the backend created it, so a packet it holds now can have come in before the
// interface was secured, and is dropped unread.
//
// RFC 4552 Section 3: "OSPFv3 packets that are not protected with AH or ESP MUST be
// silently discarded."
func joinSecured(st *ifaceState) error {
	if queue, ok := st.handle.(queueDiscarder); ok {
		if err := queue.DiscardQueued(); err != nil {
			return err
		}
	}
	return st.handle.JoinAllSPFRouters()
}

// HandleLinkDown stops RX, leaves groups (via Close), closes the socket, and
// signals the engine to tear down adjacencies on the interface.
func (t *Transport) HandleLinkDown(name string) error {
	return t.linkDown(name, nil)
}

// linkDown closes the open interface name. With only non-nil it closes the
// interface only while only is still its open state, so receiveEnded never
// closes an interface a link-down and link-up already replaced. The socket closes before
// the down callback takes the interface's protection off, so no packet meets a socket
// whose protection is gone.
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

func (t *Transport) dropRecorder(name string) DropRecorder {
	return func(reason string) {
		t.metrics.packetsDropped.With(name, reason, t.metricInstance()).Inc()
	}
}

// RecordDrop increments the dropped-packets counter for an interface and reason.
func (t *Transport) RecordDrop(name, reason string) {
	t.metrics.packetsDropped.With(name, reason, t.metricInstance()).Inc()
}

func (t *Transport) interfaceInstance(name string) (types.InstanceID, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	id, ok := t.enabled[name]
	return id, ok
}

// rxLoop is the fan-in task of one open interface: it filters and counts each
// packet the backend's reader queues and hands it to the engine, until
// HandleLinkDown closes st.stop. A panic here, or a reader that ended on its
// own, takes the interface down through receiveEnded.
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
			// Drop a datagram too short to carry the 16-byte OSPFv3 common header
			// before any field is read (RFC 5340 §A.3.1).
			if len(pkt.Payload) < packet.CommonHeaderLen {
				t.metrics.packetsDropped.With(st.name, dropShort, t.metricInstance()).Inc()
				continue
			}
			// RFC 5340 §4.2.1: discard a packet whose Instance ID does not match the
			// Instance ID configured for the receiving interface. This is the only
			// header field the transport reads.
			if want, known := t.interfaceInstance(st.name); known {
				if got, ok := packet.PeekInstanceID(pkt.Payload); !ok || got != want {
					t.metrics.packetsDropped.With(st.name, dropInstanceMismatch, t.metricInstance()).Inc()
					continue
				}
			}
			t.metrics.packetsReceived.With(st.name, packetTypeLabel(pkt.Payload), t.metricInstance()).Inc()
			// The queue outlives the socket. The packet says when its socket closed, and
			// the engine drops it then.
			pkt.Closed = st.stop
			select {
			case t.deliver <- pkt:
			case <-st.stop:
				return
			}
		}
	}
}

// Transport error sentinels.
var (
	ErrNoBackend          = errors.New("ospfv3/transport: no backend")
	ErrInterfaceNotOpen   = errors.New("ospfv3/transport: interface not open")
	ErrInvalidDestination = errors.New("ospfv3/transport: invalid destination")
	ErrNoSocket           = errors.New("ospfv3/transport: the backend has no kernel socket")
	// ErrNoLinkLocal is always wrapped with the interface name by its producer
	// (interfaceLinkLocal), so the sentinel itself carries only the condition.
	// Unwrapped it named no subject, and the ospfv3-vlink QEMU failure logged
	// "opening ipv6 interfaces: ... has no usable link-local source" with no way
	// to tell WHICH of the configured interfaces had none (ai/rules/cli.md).
	ErrNoLinkLocal = errors.New("no usable link-local source")
)

// SendPacket finalizes the IPv6 upper-layer checksum (unless a signer owns it) and
// sends final OSPFv3 bytes to dst on name. The egress link-local source is bound
// explicitly (Send's src argument / ControlMessage.Src) so the on-wire source
// equals the checksum pseudo-header source (RFC 5340 §A.3.1). Packet construction
// is not a transport concern; the transport changes only the checksum field.
func (t *Transport) SendPacket(name string, dst netip.Addr, payload []byte) error {
	if !dst.Is6() {
		return ErrInvalidDestination
	}
	t.mu.Lock()
	st, open := t.interfaces[name]
	signer := t.signer
	t.mu.Unlock()
	if !open {
		return ErrInterfaceNotOpen
	}
	src := st.handle.LinkLocalSource()
	if signer != nil {
		payload = signer(name, payload)
	} else {
		// RFC 5340 §A.3.1: finalize the IPv6 upper-layer checksum from the egress
		// source and destination before sending.
		packet.FinalizePacketChecksum(src, dst, payload)
	}
	if err := st.handle.Send(dst, src, payload); err != nil {
		t.metrics.packetsDropped.With(name, dropSendError, t.metricInstance()).Inc()
		return err
	}
	t.metrics.packetsSent.With(name, packetTypeLabel(payload), t.metricInstance()).Inc()
	return nil
}

// routedHopLimit is the hop limit for a routed OSPFv3 virtual-link packet: unlike the
// hop-limit-1 link-local path, a virtual-link packet is routed across the transit area (RFC
// 5340 §2.9), so it needs a hop limit large enough to traverse it.
const routedHopLimit = 64

// routedSenderV6 is the optional capability of an InterfaceHandle to send a routed unicast
// packet from an explicit GLOBAL source with a hop limit > 1.
type routedSenderV6 interface {
	SendRouted(dst, src netip.Addr, payload []byte, hopLimit int) error
}

// SendPacketRouted sends an OSPFv3 virtual-link packet ROUTED across a transit area (RFC
// 5340 §2.9): unicast to the neighbor's GLOBAL address dst from the local GLOBAL source src
// with a hop limit > 1 (not the link-local source / hop-limit-1 path). The IPv6 upper-layer
// checksum pseudo-header is finalized against the GLOBAL src (RFC 5340 §A.3.1), so it must
// match the on-wire source. name is a real transit egress interface (the packet is routed,
// not bound to the synthetic virtual interface).
func (t *Transport) SendPacketRouted(name string, dst, src netip.Addr, payload []byte) error {
	if !dst.Is6() || !src.Is6() {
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
	} else {
		packet.FinalizePacketChecksum(src, dst, payload)
	}
	var err error
	if rs, ok := st.handle.(routedSenderV6); ok {
		err = rs.SendRouted(dst, src, payload, routedHopLimit)
	} else {
		err = st.handle.Send(dst, src, payload)
	}
	if err != nil {
		t.metrics.packetsDropped.With(name, dropSendError, t.metricInstance()).Inc()
		return err
	}
	t.metrics.packetsSent.With(name, packetTypeLabel(payload), t.metricInstance()).Inc()
	return nil
}

// JoinAllDRouters joins ff02::6 on the interface (RFC 5340 §2.9: only the DR/BDR).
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

// LeaveAllDRouters leaves ff02::6 on the interface (on losing the DR/BDR role).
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

// stateLocked answers the interface that is being secured right now, or else
// the open interface. Checking t.opening first guarantees InterfaceSource and
// InterfaceSocket reach the new socket when SetSecurer runs during a rebind.
// The caller holds t.mu.
func (t *Transport) stateLocked(name string) (*ifaceState, bool) {
	if t.opening != nil && t.opening.name == name {
		return t.opening, true
	}
	st, open := t.interfaces[name]
	return st, open
}

// InterfaceSource returns the link-local address and the kernel ifindex that an interface
// was opened with, for an open interface and for the one the securer runs for, and ok=false
// for any other. The address is the destination of the RFC 4552 SA that verifies what the
// neighbors send to this router alone. It holds while the interface is open, because the
// transport opens the interface again when its source changes (closeMoved).
func (t *Transport) InterfaceSource(name string) (netip.Addr, int, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	st, ok := t.stateLocked(name)
	if !ok {
		return netip.Addr{}, 0, false
	}
	return st.source, st.handle.IfIndex(), true
}

// rawSocketHandle is the optional capability of an InterfaceHandle to give access to its
// kernel socket. A test backend without a socket does not have it.
type rawSocketHandle interface {
	RawSocket() (syscall.RawConn, error)
}

// InterfaceSocket returns the socket of an open interface, or of the one the securer runs
// for. The RFC 4552 IPsec installer sets on it which protection a received packet needs.
func (t *Transport) InterfaceSocket(name string) (syscall.RawConn, error) {
	t.mu.Lock()
	st, ok := t.stateLocked(name)
	t.mu.Unlock()
	if !ok {
		return nil, ErrInterfaceNotOpen
	}
	handle, ok := st.handle.(rawSocketHandle)
	if !ok {
		return nil, ErrNoSocket
	}
	return handle.RawSocket()
}

// InterfaceOpen reports whether the interface socket is currently open.
func (t *Transport) InterfaceOpen(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.interfaces[name]
	return ok
}

// OpenInterfaceCount returns the number of currently-open interfaces.
func (t *Transport) OpenInterfaceCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.interfaces)
}

// InterfaceNameByIfIndex reverse-maps a receiving ifindex to its interface name.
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

// Close tears down all subscriptions and interfaces and waits for goroutines. An interface
// that is being secured does not open any more. The transport MUST NOT be used again.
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
			logger().Warn("ospfv3/transport: close interface", "interface", name, "err", err)
		}
	}
	t.wg.Wait()
}
