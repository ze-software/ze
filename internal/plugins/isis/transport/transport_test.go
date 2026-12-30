// Design: docs/architecture/isis/isis-3-l2-transport.md -- transport orchestrator + lifecycle

package transport

import (
	"bytes"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
)

// fakeIfaceSub is an injectable stand-in for iface.Subscribe so the event path
// can be driven without a live resolver. emit pushes a LinkEvent to the reader
// goroutine of a subscribed interface.
type fakeIfaceSub struct {
	mu  sync.Mutex
	chs map[string]chan iface.LinkEvent
}

func newFakeIfaceSub() *fakeIfaceSub {
	return &fakeIfaceSub{chs: make(map[string]chan iface.LinkEvent)}
}

func (f *fakeIfaceSub) subscribe(name string) (<-chan iface.LinkEvent, func()) {
	ch := make(chan iface.LinkEvent, 8)
	f.mu.Lock()
	f.chs[name] = ch
	f.mu.Unlock()
	return ch, func() {
		f.mu.Lock()
		if c, ok := f.chs[name]; ok {
			delete(f.chs, name)
			close(c)
		}
		f.mu.Unlock()
	}
}

func (f *fakeIfaceSub) emit(name string, kind iface.LinkEventKind) {
	f.mu.Lock()
	ch := f.chs[name]
	f.mu.Unlock()
	if ch != nil {
		ch <- iface.LinkEvent{Name: name, Kind: kind}
	}
}

// fakeCircuit is an in-memory CircuitHandle for orchestrator tests. It records
// sends and lets a test push received frames, with no real socket.
type fakeCircuit struct {
	name    string
	ifindex int
	hwaddr  [MACLen]byte
	mtu     int

	mu     sync.Mutex
	sent   []sentFrame
	recvCh chan RawFrame
	closed bool
}

type sentFrame struct {
	dst, src [MACLen]byte
	pdu      []byte
}

func newFakeCircuit(name string, ifindex, mtu int) *fakeCircuit { //nolint:unparam // fake circuit constructor takes explicit MTU; current tests use standard Ethernet 1500
	return &fakeCircuit{
		name:    name,
		ifindex: ifindex,
		mtu:     mtu,
		hwaddr:  [MACLen]byte{0x02, 0x00, 0x00, 0x00, 0x00, byte(ifindex)},
		recvCh:  make(chan RawFrame, 16),
	}
}

func (c *fakeCircuit) IfIndex() int          { return c.ifindex }
func (c *fakeCircuit) HWAddr() [MACLen]byte  { return c.hwaddr }
func (c *fakeCircuit) MTU() int              { return c.mtu }
func (c *fakeCircuit) Recv() <-chan RawFrame { return c.recvCh }

func (c *fakeCircuit) Send(dst, src [MACLen]byte, pdu []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := append([]byte(nil), pdu...)
	c.sent = append(c.sent, sentFrame{dst: dst, src: src, pdu: cp})
	return nil
}

func (c *fakeCircuit) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.recvCh)
	}
	return nil
}

func (c *fakeCircuit) sends() []sentFrame {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]sentFrame(nil), c.sent...)
}

func (c *fakeCircuit) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// fakeBackend hands out fakeCircuits keyed by interface name.
type fakeBackend struct {
	mu       sync.Mutex
	circuits map[string]*fakeCircuit
	nextIdx  int
	openErr  error
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{circuits: make(map[string]*fakeCircuit), nextIdx: 10}
}

func (b *fakeBackend) OpenCircuit(name string) (CircuitHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.openErr != nil {
		return nil, b.openErr
	}
	b.nextIdx++
	c := newFakeCircuit(name, b.nextIdx, 1500)
	b.circuits[name] = c
	return c, nil
}

func (b *fakeBackend) circuit(name string) *fakeCircuit { //nolint:unparam // generic lookup helper; tests open multiple named circuits
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.circuits[name]
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition not met within deadline")
}

func TestISISTransportOpenOnLinkUp(t *testing.T) {
	// VALIDATES: AC-1 / wiring "interface/up -> transport opens circuit, starts RX".
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level2)

	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	waitFor(t, func() bool { return be.circuit("eth0") != nil })

	if !tr.CircuitOpen("eth0") {
		t.Fatal("circuit eth0 not open after link up")
	}
}

func TestISISTransportOpenIgnoresUnconfigured(t *testing.T) {
	// VALIDATES: an interface that is not IS-IS-enabled does not open a circuit.
	be := newFakeBackend()
	tr := New(be)
	if err := tr.HandleLinkUp("eth9"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	if tr.CircuitOpen("eth9") {
		t.Fatal("unconfigured interface should not open a circuit")
	}
}

func TestISISTransportSendFrame(t *testing.T) {
	// VALIDATES: AC-2/AC-3/AC-5 engine PDU -> frame built (802.3+LLC, multicast
	// MAC by level, no pad) -> sent via the circuit byte-for-byte.
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level2)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}

	pdu := samplePDU()
	if err := tr.SendPDU("eth0", Level2, pdu); err != nil {
		t.Fatalf("SendPDU: %v", err)
	}

	c := be.circuit("eth0")
	sends := c.sends()
	if len(sends) != 1 {
		t.Fatalf("got %d sends, want 1", len(sends))
	}
	if sends[0].dst != AllL2ISs {
		t.Errorf("dst = %x, want AllL2ISs %x", sends[0].dst, AllL2ISs)
	}
	if sends[0].src != c.HWAddr() {
		t.Errorf("src = %x, want hwaddr %x", sends[0].src, c.HWAddr())
	}
	if !bytes.Equal(sends[0].pdu, pdu) {
		t.Errorf("PDU altered on send: got %x want %x", sends[0].pdu, pdu)
	}
}

func TestISISTransportSendBothLevels(t *testing.T) {
	// VALIDATES: AC-5 a dual-level send goes to BOTH AllL1ISs and AllL2ISs.
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level1)
	_ = tr.HandleLinkUp("eth0")

	pdu := samplePDU()
	if err := tr.SendPDUBothLevels("eth0", pdu); err != nil {
		t.Fatalf("SendPDUBothLevels: %v", err)
	}
	sends := be.circuit("eth0").sends()
	if len(sends) != 2 {
		t.Fatalf("got %d sends, want 2 (one per level)", len(sends))
	}
	got := map[[MACLen]byte]bool{sends[0].dst: true, sends[1].dst: true}
	if !got[AllL1ISs] || !got[AllL2ISs] {
		t.Errorf("dst groups = %v, want both AllL1ISs and AllL2ISs", got)
	}
}

func TestISISTransportSendRejectOversize(t *testing.T) {
	// VALIDATES: AC-3 / R-5 a PDU larger than the circuit MTU is rejected
	// (the engine must size padding to MTU; transport refuses to over-send).
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level2)
	_ = tr.HandleLinkUp("eth0")

	big := make([]byte, 1501) // > MTU 1500
	if err := tr.SendPDU("eth0", Level2, big); err == nil {
		t.Fatal("expected oversize PDU to be rejected, got nil")
	}
}

func TestISISTransportSendMTUBoundary(t *testing.T) {
	// VALIDATES: AC-3 / R-5 boundary -- LLC plus PDU exactly fills the MTU;
	// one byte more is rejected. The fake circuit reports MTU 1500.
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level2)
	_ = tr.HandleLinkUp("eth0")
	const mtu = 1500

	// Last valid: LLC + PDU length == MTU.
	if err := tr.SendPDU("eth0", Level2, make([]byte, mtu-LLCHeaderLen)); err != nil {
		t.Errorf("LLC + PDU at MTU (%d) rejected: %v", mtu, err)
	}
	// Invalid above: LLC + PDU == MTU+1.
	if err := tr.SendPDU("eth0", Level2, make([]byte, mtu-LLCHeaderLen+1)); err == nil {
		t.Errorf("LLC + PDU at MTU+1 (%d) accepted, want rejection", mtu+1)
	}
}

func TestISISTransportReceiveDelivers(t *testing.T) {
	// VALIDATES: AC-1 a frame arriving on a circuit is delivered as (ifindex, pdu).
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level2)
	_ = tr.HandleLinkUp("eth0")

	c := be.circuit("eth0")
	pdu := samplePDU()
	c.recvCh <- RawFrame{IfIndex: c.IfIndex(), DstMAC: AllL2ISs, SrcMAC: [MACLen]byte{0x02, 0x09}, PDU: pdu}

	select {
	case rx := <-tr.Receive():
		if rx.IfIndex != c.IfIndex() {
			t.Errorf("ifindex = %d, want %d", rx.IfIndex, c.IfIndex())
		}
		if !bytes.Equal(rx.PDU, pdu) {
			t.Errorf("PDU = %x, want %x", rx.PDU, pdu)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no PDU delivered to the engine")
	}
}

func TestISISTransportCloseOnLinkDown(t *testing.T) {
	// VALIDATES: AC-6 / wiring "interface/down -> close socket, signal teardown".
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level2)
	_ = tr.HandleLinkUp("eth0")
	c := be.circuit("eth0")

	var teardownIfIndex int
	tr.OnCircuitDown(func(ifindex int, name string, _ CircuitID) { teardownIfIndex = ifindex })

	if err := tr.HandleLinkDown("eth0"); err != nil {
		t.Fatalf("HandleLinkDown: %v", err)
	}
	waitFor(t, func() bool { return c.isClosed() })
	if tr.CircuitOpen("eth0") {
		t.Fatal("circuit still open after link down")
	}
	if teardownIfIndex != c.IfIndex() {
		t.Errorf("teardown ifindex = %d, want %d", teardownIfIndex, c.IfIndex())
	}
}

func TestISISTransportSocketsOpenGauge(t *testing.T) {
	// VALIDATES: open/close keeps the open-circuit count consistent (no leak,
	// AC-6). Drives the ze_isis_sockets_open gauge.
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level2)
	tr.EnableInterface("eth1", Level2)

	_ = tr.HandleLinkUp("eth0")
	_ = tr.HandleLinkUp("eth1")
	if got := tr.OpenCircuitCount(); got != 2 {
		t.Fatalf("open count = %d, want 2", got)
	}
	_ = tr.HandleLinkDown("eth0")
	if got := tr.OpenCircuitCount(); got != 1 {
		t.Fatalf("open count after down = %d, want 1", got)
	}
}

// sharedBufCircuit reproduces, in a platform-neutral way, the linuxCircuit
// hazard the B3 fix addresses: a single reusable send buffer written then read
// inside Send. If the transport orchestrator lets two goroutines enter Send
// concurrently without the circuit serializing itself, the race detector flags
// the unsynchronized buffer access and the torn-frame check fails. The real fix
// lives in backend_linux.go (linuxCircuit.sendMu); this fake guards the
// orchestrator-level contract (SendPDU releases t.mu before handle.Send) on
// every platform, including darwin under `go test -race`.
type sharedBufCircuit struct {
	ifindex int
	hwaddr  [MACLen]byte
	mtu     int

	mu       sync.Mutex // mirrors linuxCircuit.sendMu
	guard    bool       // serialize BuildFrame+Sendto under mu, as the fix does
	buf      [256]byte  // the shared reusable buffer (linuxCircuit.sendBuf analog)
	tornSeen bool       // set if a frame read back from buf was not internally consistent
}

func (c *sharedBufCircuit) IfIndex() int          { return c.ifindex }
func (c *sharedBufCircuit) HWAddr() [MACLen]byte  { return c.hwaddr }
func (c *sharedBufCircuit) MTU() int              { return c.mtu }
func (c *sharedBufCircuit) Recv() <-chan RawFrame { return nil }
func (c *sharedBufCircuit) Close() error          { return nil }

func (c *sharedBufCircuit) Send(_, _ [MACLen]byte, pdu []byte) error {
	if c.guard {
		c.mu.Lock()
		defer c.mu.Unlock()
	}
	// "Build" the frame: write a marker byte from this PDU across the shared
	// buffer, then "send": read it back and verify it is internally consistent.
	// Without serialization a concurrent Send overwrites the buffer between the
	// write and the read, so the read sees a torn (mixed) buffer.
	marker := pdu[0]
	for i := range c.buf {
		c.buf[i] = marker
	}
	for i := range c.buf {
		if c.buf[i] != marker {
			c.tornSeen = true
			break
		}
	}
	return nil
}

func TestISISTransportConcurrentSendSerialised(t *testing.T) {
	// VALIDATES: B3 transport race -- SendPDU releases the orchestrator lock
	// before CircuitHandle.Send, so the circuit alone must serialize its shared
	// send buffer. With the per-circuit lock engaged (guard=true, mirroring the
	// linuxCircuit.sendMu fix) concurrent Hello/flood/DIS-style sends never tear
	// and `go test -race` is clean. Runs on every platform, including darwin.
	c := &sharedBufCircuit{ifindex: 11, mtu: 1500, guard: true}

	tr := New(newFakeBackend())
	tr.EnableInterface("eth0", Level2)
	// Install our shared-buffer circuit directly so all sends hit the same buffer.
	tr.mu.Lock()
	tr.circuits["eth0"] = &circuit{name: "eth0", level: Level2, handle: c, stop: make(chan struct{})}
	tr.mu.Unlock()

	const goroutines = 8
	const iterations = 500
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for g := range goroutines {
		pdu := []byte{byte('A' + g)} // a distinct marker per goroutine
		go func() {
			defer wg.Done()
			for range iterations {
				if err := tr.SendPDU("eth0", Level2, pdu); err != nil {
					t.Errorf("SendPDU: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()

	c.mu.Lock()
	torn := c.tornSeen
	c.mu.Unlock()
	if torn {
		t.Fatal("torn send buffer: the circuit did not serialize concurrent sends (B3 regression)")
	}
}

// fakeBus is a minimal in-process EventBus that records subscriptions and lets a
// test emit an iface event to the registered handler.
type fakeBus struct {
	mu       sync.Mutex
	handlers map[string]func(any)
}

func newFakeBus() *fakeBus { return &fakeBus{handlers: make(map[string]func(any))} }

func (b *fakeBus) key(ns, et string) string { return ns + "/" + et }

func (b *fakeBus) Emit(ns, et string, payload any) (int, error) {
	b.mu.Lock()
	h := b.handlers[b.key(ns, et)]
	b.mu.Unlock()
	if h != nil {
		h(payload)
	}
	return 0, nil
}

func (b *fakeBus) Subscribe(ns, et string, handler func(any)) func() {
	b.mu.Lock()
	b.handlers[b.key(ns, et)] = handler
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.handlers, b.key(ns, et))
		b.mu.Unlock()
	}
}

func TestISISTransportRescanRecoversDroppedUp(t *testing.T) {
	// VALIDATES: B8 -- a missed `interface/up` (the bounded event queue dropped it)
	// self-heals via the rescan fallback: RescanInterfaces re-opens any enabled
	// interface that has no open circuit, so the circuit is not stranded closed.
	// PREVENTS: an IS-IS-enabled interface staying permanently dark because one
	// up-event was lost under load.
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level2)

	// No up-event was ever delivered (the queue "dropped" it): the circuit is
	// closed. A rescan must open it.
	if tr.CircuitOpen("eth0") {
		t.Fatal("circuit unexpectedly open before any event/rescan")
	}
	tr.RescanInterfaces()
	waitFor(t, func() bool { return tr.CircuitOpen("eth0") })

	// Rescan is idempotent: a second rescan must not open a duplicate or error.
	tr.RescanInterfaces()
	if got := tr.OpenCircuitCount(); got != 1 {
		t.Fatalf("after repeated rescan, open count = %d, want 1", got)
	}
}

func TestISISTransportRescanSkipsUnenabled(t *testing.T) {
	// VALIDATES: the rescan opens circuits ONLY for IS-IS-enabled interfaces, so a
	// rescan never opens a socket on an interface the operator did not configure.
	be := newFakeBackend()
	tr := New(be)
	tr.RescanInterfaces()
	if tr.OpenCircuitCount() != 0 {
		t.Fatal("rescan opened a circuit with no enabled interface")
	}
}

func TestISISTransportPeriodicRescanRecovers(t *testing.T) {
	// VALIDATES: the periodic rescan goroutine started by SubscribeIfaceEvents
	// re-opens an enabled-but-closed interface without any further event, so a
	// dropped up-event recovers on its own. A short interval keeps the test fast.
	be := newFakeBackend()
	tr := New(be)
	tr.EnableInterface("eth0", Level2)

	bus := newFakeBus()
	stop := tr.subscribeIfaceEventsWithRescan(bus, 5*time.Millisecond)
	t.Cleanup(stop)
	t.Cleanup(tr.Close)

	// No event is emitted at all; only the periodic rescan can open the circuit.
	waitFor(t, func() bool { return tr.CircuitOpen("eth0") })
}

func TestISISTransportEventOpensAndCloses(t *testing.T) {
	// VALIDATES: wiring -- subscribing to the iface resolver (iface.Subscribe)
	// drives circuit open on an up/appeared event and close on a down event for
	// an enabled interface. The resolver delivers events under the logical name.
	// PREVENTS: regressing the circuit lifecycle when the event source moved from
	// the raw EventBus to the logical-name-aware resolver.
	// the bus.Emit("interface","up"/"down") assertions are removed
	// because IS-IS no longer subscribes to the raw EventBus for link events; the
	// open/close lifecycle they covered is now driven (and asserted) through the
	// injected resolver subscription (fake.emit) below -- replaced coverage, same
	// behavior. The resolver's own EventBus subscription is covered by the iface
	// component's resolve_test.go.
	be := newFakeBackend()
	tr := New(be)
	fake := newFakeIfaceSub()
	tr.subscribe = fake.subscribe
	tr.EnableInterface("eth0", Level2)

	bus := newFakeBus() // non-nil availability gate; the resolver is the source
	stop := tr.SubscribeIfaceEvents(bus)
	t.Cleanup(stop)
	t.Cleanup(tr.Close)

	fake.emit("eth0", iface.LinkUp)
	waitFor(t, func() bool { return tr.CircuitOpen("eth0") })

	fake.emit("eth0", iface.LinkDown)
	waitFor(t, func() bool { return !tr.CircuitOpen("eth0") })
}

// TestISISTransportLateEnableSubscribes verifies an interface enabled AFTER the
// event path is wired still gets a resolver subscription and opens on up.
func TestISISTransportLateEnableSubscribes(t *testing.T) {
	be := newFakeBackend()
	tr := New(be)
	fake := newFakeIfaceSub()
	tr.subscribe = fake.subscribe

	bus := newFakeBus()
	stop := tr.SubscribeIfaceEvents(bus)
	t.Cleanup(stop)
	t.Cleanup(tr.Close)

	// Enable after wiring: EnableInterface must subscribe immediately.
	tr.EnableInterface("eth1", Level2)
	fake.emit("eth1", iface.LinkUp)
	waitFor(t, func() bool { return tr.CircuitOpen("eth1") })
}

// TestISISTransportOnCircuitUpFiresOnLinkUpAndRescan verifies that OnCircuitUp
// fires outside t.mu with an open CircuitID on HandleLinkUp, RescanInterfaces,
// and resolver LinkUp events, and stays silent for unconfigured or already-open
// interfaces.
func TestISISTransportOnCircuitUpFiresOnLinkUpAndRescan(t *testing.T) {
	// VALIDATES: OnCircuitUp delivers (name, open CircuitID) on link-up, rescan,
	// and resolver LinkUp, without holding t.mu during the callback.
	// PREVENTS: a reopened raw socket staying detached from the IS-IS engine.
	const ifaceName = "eth0"
	be := newFakeBackend()
	tr := New(be)
	fake := newFakeIfaceSub()
	tr.subscribe = fake.subscribe

	type upEvent struct {
		name      string
		id        CircuitID
		open      bool
		infoMatch bool
	}
	var mu sync.Mutex
	var events []upEvent
	tr.OnCircuitUp(func(name string, id CircuitID) {
		// Calling CircuitInfo inside the callback also proves t.mu is not held.
		_, _, _, infoID, ok := tr.CircuitInfo(name)
		mu.Lock()
		events = append(events, upEvent{
			name:      name,
			id:        id,
			open:      id.IsOpen(),
			infoMatch: ok && infoID == id,
		})
		mu.Unlock()
	})
	eventCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(events)
	}

	// Unconfigured interface must not fire OnCircuitUp.
	if err := tr.HandleLinkUp("eth9"); err != nil {
		t.Fatalf("HandleLinkUp unconfigured: %v", err)
	}
	if got := eventCount(); got != 0 {
		t.Fatalf("unconfigured HandleLinkUp fired OnCircuitUp %d times, want 0", got)
	}

	// Initial HandleLinkUp fires once; redundant HandleLinkUp does not fire again.
	tr.EnableInterface(ifaceName, Level2)
	if err := tr.HandleLinkUp(ifaceName); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	if err := tr.HandleLinkUp(ifaceName); err != nil {
		t.Fatalf("redundant HandleLinkUp: %v", err)
	}
	if got := eventCount(); got != 1 {
		t.Fatalf("HandleLinkUp fired OnCircuitUp %d times, want 1", got)
	}

	// Link down followed by RescanInterfaces fires a second time with a new ID;
	// a second RescanInterfaces while open is a no-op.
	if err := tr.HandleLinkDown(ifaceName); err != nil {
		t.Fatalf("HandleLinkDown before rescan: %v", err)
	}
	tr.RescanInterfaces()
	tr.RescanInterfaces()
	if got := eventCount(); got != 2 {
		t.Fatalf("RescanInterfaces fired OnCircuitUp total %d times, want 2", got)
	}

	// Link down followed by resolver LinkUp fires a third time.
	stop := tr.subscribeIfaceEventsWithRescan(newFakeBus(), 0)
	t.Cleanup(stop)
	t.Cleanup(tr.Close)

	if err := tr.HandleLinkDown(ifaceName); err != nil {
		t.Fatalf("HandleLinkDown before resolver LinkUp: %v", err)
	}
	fake.emit(ifaceName, iface.LinkUp)
	waitFor(t, func() bool { return eventCount() == 3 })

	mu.Lock()
	gotEvents := append([]upEvent(nil), events...)
	mu.Unlock()
	for i, ev := range gotEvents {
		if ev.name != ifaceName {
			t.Errorf("event[%d] name = %q, want %q", i, ev.name, ifaceName)
		}
		if !ev.open {
			t.Errorf("event[%d] CircuitID was not open in callback", i)
		}
		if !ev.infoMatch {
			t.Errorf("event[%d] CircuitID did not match CircuitInfo in callback", i)
		}
	}
	if gotEvents[0].id == gotEvents[1].id || gotEvents[1].id == gotEvents[2].id {
		t.Error("reopened circuits reused a prior CircuitID")
	}
}

// rebindBackend is a fake Backend implementing ControlIndexResolver so tests can
// move an interface's resolved kernel ifindex between link-up / rescan events.
type rebindBackend struct {
	mu         sync.Mutex
	ifindex    map[string]int
	resolveErr map[string]error
	openErr    map[string]error
	handles    map[string][]*heldOpenCircuit
	hwaddr     [MACLen]byte
}

func newRebindBackend() *rebindBackend {
	return &rebindBackend{
		ifindex:    make(map[string]int),
		resolveErr: make(map[string]error),
		openErr:    make(map[string]error),
		handles:    make(map[string][]*heldOpenCircuit),
		hwaddr:     [MACLen]byte{0x02, 0x11, 0x22, 0x33, 0x44, 0x55},
	}
}

func (b *rebindBackend) setIndex(idx int) {
	b.mu.Lock()
	b.ifindex["eth0"] = idx
	b.mu.Unlock()
}

func (b *rebindBackend) setResolveErr(name string, err error) {
	b.mu.Lock()
	b.resolveErr[name] = err
	b.mu.Unlock()
}

func (b *rebindBackend) setOpenErr(name string, err error) {
	b.mu.Lock()
	b.openErr[name] = err
	b.mu.Unlock()
}

func (b *rebindBackend) ResolveControlIndex(name string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.resolveErr[name]; err != nil {
		return 0, err
	}
	idx := b.ifindex[name]
	if idx <= 0 {
		return 0, errors.New("missing control device")
	}
	return idx, nil
}

func (b *rebindBackend) OpenCircuit(name string) (CircuitHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.openErr[name]; err != nil {
		return nil, err
	}
	idx := b.ifindex[name]
	if idx <= 0 {
		return nil, errors.New("missing control device")
	}
	c := &heldOpenCircuit{fakeCircuit: newFakeCircuit(name, idx, 1500)}
	c.hwaddr = b.hwaddr
	b.handles[name] = append(b.handles[name], c)
	return c, nil
}

func (b *rebindBackend) opened(name string) []*heldOpenCircuit {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]*heldOpenCircuit(nil), b.handles[name]...)
}

func TestUpUnderNewIndexRebindsOpenCircuit(t *testing.T) {
	// VALIDATES: D-8 rebind -- HandleLinkUp (and resolver LinkAppeared/LinkUp)
	// for an already-open circuit whose control device moved to a new kernel
	// ifindex opens a new handle, invokes OnCircuitMoved with (oldIfIndex,
	// newIfIndex, name, oldID, newID), closes the old handle, and never calls
	// OnCircuitDown.
	const ifaceName = "eth0"
	be := newRebindBackend()
	be.setIndex(11)

	tr := New(be)
	t.Cleanup(tr.Close)

	var upCount, downCount atomic.Int32
	var upMu sync.Mutex
	var initialID CircuitID
	tr.OnCircuitUp(func(_ string, id CircuitID) {
		upCount.Add(1)
		upMu.Lock()
		initialID = id
		upMu.Unlock()
	})
	tr.OnCircuitDown(func(int, string, CircuitID) {
		downCount.Add(1)
	})

	type movedEvent struct {
		oldIdx, newIdx int
		name           string
		oldID, newID   CircuitID
	}
	var movedMu sync.Mutex
	var moved []movedEvent
	tr.OnCircuitMoved(func(oldIfIndex, newIfIndex int, name string, oldID, newID CircuitID) {
		movedMu.Lock()
		moved = append(moved, movedEvent{
			oldIdx: oldIfIndex,
			newIdx: newIfIndex,
			name:   name,
			oldID:  oldID,
			newID:  newID,
		})
		movedMu.Unlock()
	})

	tr.EnableInterface(ifaceName, Level2)
	if err := tr.HandleLinkUp(ifaceName); err != nil {
		t.Fatalf("initial HandleLinkUp: %v", err)
	}
	upMu.Lock()
	oldID := initialID
	upMu.Unlock()
	if upCount.Load() != 1 || !oldID.IsOpen() {
		t.Fatalf("initial open failed: upCount=%d open=%v", upCount.Load(), oldID.IsOpen())
	}

	// Same ifindex on HandleLinkUp changes nothing.
	if err := tr.HandleLinkUp(ifaceName); err != nil {
		t.Fatalf("same-index HandleLinkUp: %v", err)
	}
	if got := len(be.opened(ifaceName)); got != 1 {
		t.Fatalf("same-index HandleLinkUp opened %d handles, want 1", got)
	}

	// Move control device to new kernel ifindex 27 and fire HandleLinkUp.
	be.setIndex(27)
	if err := tr.HandleLinkUp(ifaceName); err != nil {
		t.Fatalf("rebind HandleLinkUp: %v", err)
	}

	handles := be.opened(ifaceName)
	if len(handles) != 2 {
		t.Fatalf("opened %d handles, want 2 (old and new)", len(handles))
	}
	oldH, newH := handles[0], handles[1]
	waitFor(t, func() bool { return oldH.closes.Load() == 1 })
	if newH.closes.Load() != 0 {
		t.Fatalf("new handle closed %d times, want 0", newH.closes.Load())
	}
	if downCount.Load() != 0 {
		t.Fatalf("OnCircuitDown called %d times on rebind, want 0", downCount.Load())
	}
	if upCount.Load() != 1 {
		t.Fatalf("OnCircuitUp called %d times, want 1 (only initial open)", upCount.Load())
	}

	movedMu.Lock()
	gotMoved := append([]movedEvent(nil), moved...)
	movedMu.Unlock()
	if len(gotMoved) != 1 {
		t.Fatalf("OnCircuitMoved called %d times, want 1", len(gotMoved))
	}
	ev := gotMoved[0]
	if ev.oldIdx != 11 || ev.newIdx != 27 || ev.name != ifaceName {
		t.Errorf("moved = (%d, %d, %q), want (11, 27, %q)", ev.oldIdx, ev.newIdx, ev.name, ifaceName)
	}
	if ev.oldID != oldID {
		t.Error("moved oldID did not match initial CircuitID")
	}
	if ev.newID == oldID || !ev.newID.IsOpen() || oldID.IsOpen() {
		t.Errorf("moved CircuitID state invalid: oldOpen=%v newOpen=%v same=%v",
			oldID.IsOpen(), ev.newID.IsOpen(), ev.newID == oldID)
	}

	idx, _, _, infoID, ok := tr.CircuitInfo(ifaceName)
	if !ok || idx != 27 || infoID != ev.newID {
		t.Errorf("CircuitInfo = (%d, %v, ok=%v), want (27, %v, ok=true)", idx, infoID, ok, ev.newID)
	}

	// Sends and receives flow through the new handle.
	pdu := samplePDU()
	if err := tr.SendPDU(ifaceName, Level2, pdu); err != nil {
		t.Fatalf("SendPDU after rebind: %v", err)
	}
	if len(oldH.sends()) != 0 || len(newH.sends()) != 1 {
		t.Errorf("send counts old=%d new=%d, want 0 and 1", len(oldH.sends()), len(newH.sends()))
	}
	newH.recvCh <- RawFrame{IfIndex: 27, DstMAC: AllL2ISs, SrcMAC: [MACLen]byte{0x02, 0x09}, PDU: pdu}
	select {
	case rx := <-tr.Receive():
		if rx.IfIndex != 27 || !bytes.Equal(rx.PDU, pdu) {
			t.Errorf("received frame (%d, %x), want (27, %x)", rx.IfIndex, rx.PDU, pdu)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no frame delivered from rebound circuit")
	}
}

func TestRescanRebindsMovedInterface(t *testing.T) {
	// VALIDATES: RescanInterfaces rebinds an already-open interface whose
	// control device moved to a new ifindex when an up event was dropped.
	const ifaceName = "eth0"
	be := newRebindBackend()
	be.setIndex(5)

	tr := New(be)
	t.Cleanup(tr.Close)

	var downCount, movedCount atomic.Int32
	tr.OnCircuitDown(func(int, string, CircuitID) { downCount.Add(1) })
	tr.OnCircuitMoved(func(int, int, string, CircuitID, CircuitID) { movedCount.Add(1) })

	tr.EnableInterface(ifaceName, Level2)
	if err := tr.HandleLinkUp(ifaceName); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}

	be.setIndex(9)
	tr.RescanInterfaces()

	if movedCount.Load() != 1 {
		t.Fatalf("RescanInterfaces moved count = %d, want 1", movedCount.Load())
	}
	if downCount.Load() != 0 {
		t.Fatalf("RescanInterfaces down count = %d, want 0", downCount.Load())
	}
	idx, _, _, _, ok := tr.CircuitInfo(ifaceName)
	if !ok || idx != 9 {
		t.Fatalf("CircuitInfo after rescan = (%d, ok=%v), want (9, true)", idx, ok)
	}
}

func TestFailedRebindKeepsOldHandle(t *testing.T) {
	// VALIDATES: failed resolve or open during rebind keeps the old handle open,
	// fires no OnCircuitDown, and recovers on a later HandleLinkUp.
	const ifaceName = "eth0"
	be := newRebindBackend()
	be.setIndex(11)

	tr := New(be)
	t.Cleanup(tr.Close)

	var downCount, movedCount atomic.Int32
	tr.OnCircuitDown(func(int, string, CircuitID) { downCount.Add(1) })
	tr.OnCircuitMoved(func(int, int, string, CircuitID, CircuitID) { movedCount.Add(1) })

	tr.EnableInterface(ifaceName, Level2)
	if err := tr.HandleLinkUp(ifaceName); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	_, _, _, oldID, _ := tr.CircuitInfo(ifaceName)

	// 1. Resolve error keeps old handle.
	be.setResolveErr(ifaceName, errors.New("tap absent"))
	if err := tr.HandleLinkUp(ifaceName); err == nil {
		t.Fatal("expected resolve error, got nil")
	}
	if !oldID.IsOpen() || downCount.Load() != 0 || movedCount.Load() != 0 {
		t.Fatalf("resolve failure disturbed old circuit: open=%v down=%d moved=%d",
			oldID.IsOpen(), downCount.Load(), movedCount.Load())
	}

	// 2. Open error keeps old handle.
	be.setResolveErr(ifaceName, nil)
	be.setIndex(19)
	be.setOpenErr(ifaceName, errors.New("socket failed"))
	if err := tr.HandleLinkUp(ifaceName); err == nil {
		t.Fatal("expected open error, got nil")
	}
	if !oldID.IsOpen() || downCount.Load() != 0 || movedCount.Load() != 0 {
		t.Fatalf("open failure disturbed old circuit: open=%v down=%d moved=%d",
			oldID.IsOpen(), downCount.Load(), movedCount.Load())
	}

	// 3. Recovery succeeds on the next HandleLinkUp.
	be.setOpenErr(ifaceName, nil)
	if err := tr.HandleLinkUp(ifaceName); err != nil {
		t.Fatalf("recovery HandleLinkUp: %v", err)
	}
	if movedCount.Load() != 1 || downCount.Load() != 0 {
		t.Fatalf("recovery counts moved=%d down=%d, want 1 and 0", movedCount.Load(), downCount.Load())
	}
	idx, _, _, _, ok := tr.CircuitInfo(ifaceName)
	if !ok || idx != 19 {
		t.Fatalf("CircuitInfo after recovery = (%d, ok=%v), want (19, true)", idx, ok)
	}
}

// rebindBarrierBackend blocks the first handle's Close at closeEntered until
// closeRelease closes so tests can assert transport state before socket close.
type rebindBarrierBackend struct {
	mu           sync.Mutex
	ifindex      int
	handles      []*rebindBarrierHandle
	closeEntered chan struct{}
	closeRelease chan struct{}
}

func (b *rebindBarrierBackend) ResolveControlIndex(string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ifindex, nil
}

func (b *rebindBarrierBackend) OpenCircuit(name string) (CircuitHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	h := &rebindBarrierHandle{fakeCircuit: newFakeCircuit(name, b.ifindex, 1500)}
	if len(b.handles) == 0 {
		h.closeEntered = b.closeEntered
		h.closeRelease = b.closeRelease
	}
	b.handles = append(b.handles, h)
	return h, nil
}

type rebindBarrierHandle struct {
	*fakeCircuit
	closeEntered chan struct{}
	closeRelease <-chan struct{}
	enterOnce    sync.Once
}

func (h *rebindBarrierHandle) Close() error {
	if h.closeEntered != nil {
		h.enterOnce.Do(func() { close(h.closeEntered) })
	}
	if h.closeRelease != nil {
		<-h.closeRelease
	}
	return h.fakeCircuit.Close()
}

func TestRebindRetiresOldCircuitBeforeClose(t *testing.T) {
	// VALIDATES: D-8 retirement order -- during rebind, the new circuit state
	// is registered and old.stop is closed BEFORE old.handle.Close() runs, and
	// the old rxLoop exiting after socket close invokes NO OnCircuitDown.
	const ifaceName = "eth0"
	be := &rebindBarrierBackend{
		ifindex:      10,
		closeEntered: make(chan struct{}),
		closeRelease: make(chan struct{}),
	}
	tr := New(be)

	var downMu sync.Mutex
	var downIDs []CircuitID
	tr.OnCircuitDown(func(_ int, _ string, id CircuitID) {
		downMu.Lock()
		downIDs = append(downIDs, id)
		downMu.Unlock()
	})
	var movedCount atomic.Int32
	tr.OnCircuitMoved(func(int, int, string, CircuitID, CircuitID) {
		movedCount.Add(1)
	})

	tr.EnableInterface(ifaceName, Level2)
	if err := tr.HandleLinkUp(ifaceName); err != nil {
		t.Fatalf("initial HandleLinkUp: %v", err)
	}
	_, _, _, oldID, ok := tr.CircuitInfo(ifaceName)
	if !ok || !oldID.IsOpen() {
		t.Fatal("initial circuit not open")
	}

	be.mu.Lock()
	be.ifindex = 25
	be.mu.Unlock()

	rebindErr := make(chan error, 1)
	var releaseOnce sync.Once
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(be.closeRelease) })
		tr.Close()
	})
	go func() {
		rebindErr <- tr.HandleLinkUp(ifaceName)
	}()

	select {
	case <-be.closeEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("rebind did not enter old handle Close")
	}

	// While old.handle.Close() is blocked, oldID MUST already be retired and
	// the new state MUST already be registered in tr.
	if oldID.IsOpen() {
		t.Error("old CircuitID was still open when old socket Close entered")
	}
	curIdx, _, _, curID, ok := tr.CircuitInfo(ifaceName)
	if !ok || curIdx != 25 || curID == oldID || !curID.IsOpen() {
		t.Errorf("new state not active before old socket Close: idx=%d ok=%v same=%v newOpen=%v",
			curIdx, ok, curID == oldID, curID.IsOpen())
	}
	downMu.Lock()
	downsBeforeRelease := len(downIDs)
	downMu.Unlock()
	if downsBeforeRelease != 0 {
		t.Errorf("OnCircuitDown fired %d times before old Close returned", downsBeforeRelease)
	}

	releaseOnce.Do(func() { close(be.closeRelease) })
	select {
	case err := <-rebindErr:
		if err != nil {
			t.Fatalf("rebind HandleLinkUp: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("rebind HandleLinkUp did not return after Close release")
	}

	if movedCount.Load() != 1 {
		t.Fatalf("OnCircuitMoved count = %d, want 1", movedCount.Load())
	}

	// Close the transport so both old and new rxLoop goroutines are joined.
	// OnCircuitDown must fire once for curID and never for oldID.
	tr.Close()
	downMu.Lock()
	gotDowns := append([]CircuitID(nil), downIDs...)
	downMu.Unlock()
	if len(gotDowns) != 1 || gotDowns[0] != curID {
		t.Errorf("OnCircuitDown IDs = %v, want only new CircuitID %v (never oldID %v)", gotDowns, curID, oldID)
	}
}
