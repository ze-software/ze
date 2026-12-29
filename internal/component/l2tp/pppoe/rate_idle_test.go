// Design: docs/architecture/l2tp/bng-5-pppoe.md -- local rate installation before forwarding and handle-based idle counters
package pppoe

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/rtproto"
)

type rateMockController struct {
	mu          sync.Mutex
	steps       []string
	applyErr    error
	rollbackErr error
	checkAck    <-chan struct{}
	t           *testing.T
	lastTx      *rateMockTx
}

type rateMockTx struct {
	ctrl       *rateMockController
	rates      subscriber.Rates
	applied    bool
	committed  bool
	rolledBack bool
}

func (c *rateMockController) Prepare(_ context.Context, rates subscriber.Rates) (subscriber.RateTransaction, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.steps = append(c.steps, "prepare")
	tx := &rateMockTx{ctrl: c, rates: rates}
	c.lastTx = tx
	return tx, nil
}

func (tx *rateMockTx) Apply(_ context.Context) error {
	tx.ctrl.mu.Lock()
	defer tx.ctrl.mu.Unlock()
	tx.ctrl.steps = append(tx.ctrl.steps, "apply")
	if tx.ctrl.checkAck != nil {
		select {
		case <-tx.ctrl.checkAck:
			tx.ctrl.t.Error("assignment acknowledged before rate Apply")
		default:
		}
	}
	if tx.ctrl.applyErr != nil {
		return tx.ctrl.applyErr
	}
	tx.applied = true
	return nil
}

func (tx *rateMockTx) Commit() error {
	tx.ctrl.mu.Lock()
	defer tx.ctrl.mu.Unlock()
	tx.ctrl.steps = append(tx.ctrl.steps, "commit")
	if tx.ctrl.checkAck != nil {
		select {
		case <-tx.ctrl.checkAck:
			tx.ctrl.t.Error("assignment acknowledged before rate Commit")
		default:
		}
	}
	tx.committed = true
	return nil
}

func (tx *rateMockTx) Rollback(_ context.Context) error {
	tx.ctrl.mu.Lock()
	defer tx.ctrl.mu.Unlock()
	tx.ctrl.steps = append(tx.ctrl.steps, "rollback")
	if tx.ctrl.rollbackErr != nil {
		return tx.ctrl.rollbackErr
	}
	tx.rolledBack = true
	return nil
}

type testRateWire struct {
	id         ppp.SessionIdentity
	input      chan []byte
	output     chan []byte
	done       chan struct{}
	once       sync.Once
	countersFn func() (ppp.SessionCounters, error)
}

func newTestRateWire(ifName string, nativeIndex uint32, countersFn func() (ppp.SessionCounters, error)) *testRateWire {
	return &testRateWire{
		id:         ppp.SessionIdentity{InterfaceName: ifName, NativeIndex: nativeIndex},
		input:      make(chan []byte, 32),
		output:     make(chan []byte, 32),
		done:       make(chan struct{}),
		countersFn: countersFn,
	}
}

func (w *testRateWire) Control() io.ReadWriter { return w }
func (*testRateWire) Opened() io.Reader        { return nil }
func (w *testRateWire) Read(b []byte) (int, error) {
	select {
	case frame := <-w.input:
		return copy(b, frame), nil
	case <-w.done:
		return 0, io.EOF
	}
}
func (w *testRateWire) Write(b []byte) (int, error) {
	select {
	case w.output <- append([]byte(nil), b...):
		return len(b), nil
	case <-w.done:
		return 0, io.ErrClosedPipe
	}
}
func (w *testRateWire) InterruptRead() error {
	w.once.Do(func() { close(w.done) })
	return nil
}
func (w *testRateWire) Close() error                                              { return w.InterruptRead() }
func (w *testRateWire) Identity() ppp.SessionIdentity                             { return w.id }
func (*testRateWire) SetMTU(int) error                                            { return nil }
func (*testRateWire) Connect() error                                              { return nil }
func (*testRateWire) Disconnect() error                                           { return nil }
func (*testRateWire) SetReceiveMRU(uint16) error                                  { return nil }
func (*testRateWire) SetAdminUp() error                                           { return nil }
func (*testRateWire) AddAddressP2P(netip.Prefix, netip.Prefix) error              { return nil }
func (*testRateWire) RemoveAddress(netip.Prefix) error                            { return nil }
func (*testRateWire) AddRoute(netip.Prefix, netip.Addr, int, rtproto.Proto) error { return nil }
func (*testRateWire) RemoveRoute(netip.Prefix, netip.Addr, int, rtproto.Proto) error {
	return nil
}
func (w *testRateWire) Counters() (ppp.SessionCounters, error) {
	if w.countersFn != nil {
		return w.countersFn()
	}
	return ppp.SessionCounters{}, nil
}
func (*testRateWire) OpenIPv6Carrier(context.Context) (ppp.IPv6Carrier, error) {
	return fixtureCurrentCarrier{}, nil
}

func acceptIdleTestAuth(t *testing.T, driver *ppp.Driver) {
	t.Helper()
	select {
	case authEv := <-driver.AuthEventsOut():
		authReq, ok := authEv.(ppp.EventAuthRequest)
		if !ok {
			t.Fatalf("got %T, want EventAuthRequest", authEv)
		}
		if err := driver.AuthResponse(authReq, true, "test", nil); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for EventAuthRequest")
	}
}

func driveIPCPAssigned(t *testing.T, srv *InterfaceServer, sid uint16, wire *testRateWire, policy subscriber.RatePolicy) (*ppp.Driver, ppp.EventSessionIPAssigned) {
	t.Helper()
	opened, err := dataplane.NewOpenedSessionWithRatePolicy(wire, wire, wire, policy)
	if err != nil {
		t.Fatal(err)
	}
	mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, byte(sid)}
	sess := &Session{SID: sid, MAC: mac, IfName: "eth0", State: StateSession}
	if err := srv.sessions.Add(sess); err != nil {
		t.Fatal(err)
	}
	if !fixtureCurrentOpened(t, srv, sess, opened) {
		t.Fatal("failed to bind opened session")
	}
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(sess.SubscriberID) })

	driver := ppp.NewProductionDriver(slog.Default())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sess.Attempt.Cancel()
		driver.Stop()
	})
	if srv.sessions.takePPPLease(sess) == nil {
		t.Fatal("failed to take PPP lease")
	}
	lcp, err := ppp.NewLCPConfig(3*time.Second, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	driver.SessionsIn() <- ppp.StartSession{
		LCP: lcp, SubscriberID: sess.SubscriberID, Attempt: sess.Attempt,
		TunnelID: uint16(srv.ifIndex), SessionID: sid, Frames: wire, Dataplane: wire,
		LNSMode: true, MaxMRU: 1492, AuthMethod: ppp.AuthMethodNone,
		DisableIPCP: false, DisableIPv6CP: true, AuthTimeout: time.Minute, IPTimeout: time.Minute,
		ProxyLCPInitialRecv: []byte{1, 4, 5, 220},
		ProxyLCPLastRecv:    []byte{1, 4, 5, 220},
		ProxyLCPLastSent:    []byte{1, 4, 5, 212},
	}

	ev, ok := <-driver.EventsOut()
	if !ok {
		t.Fatal("missing LCPUp")
	}
	if _, isUp := ev.(ppp.EventLCPUp); !isUp {
		t.Fatalf("got %T, want EventLCPUp", ev)
	}
	acceptIdleTestAuth(t, driver)

	select {
	case ipReqEv := <-driver.IPEventsOut():
		req, ok := ipReqEv.(ppp.EventIPRequest)
		if !ok {
			t.Fatalf("got %T, want EventIPRequest", ipReqEv)
		}
		if err := driver.IPResponse(req, ppp.IPResponseArgs{
			Accept: true, Family: ppp.AddressFamilyIPv4,
			Local: netip.MustParseAddr("192.0.2.1"),
			Peer:  netip.MustParseAddr("192.0.2.50"),
		}); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for EventIPRequest")
	}

	readProto := func(code uint8) ppp.LCPPacket {
		for range 16 {
			select {
			case frame := <-wire.output:
				proto, payload, _, err := ppp.ParseFrame(frame)
				if err != nil {
					t.Fatal(err)
				}
				if proto != ppp.ProtoIPCP {
					continue
				}
				pkt, err := ppp.ParseLCPPacket(payload)
				if err != nil {
					t.Fatal(err)
				}
				if pkt.Code == code {
					return pkt
				}
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for IPCP packet")
			}
		}
		t.Fatal("no matching IPCP packet")
		return ppp.LCPPacket{}
	}
	sendIPCP := func(code, id uint8, data []byte) {
		var buf [128]byte
		off := ppp.WriteFrame(buf[:], 0, ppp.ProtoIPCP, nil)
		off += ppp.WriteLCPPacket(buf[:], off, code, id, data)
		wire.input <- append([]byte(nil), buf[:off]...)
	}

	reqPkt := readProto(ppp.LCPConfigureRequest)
	sendIPCP(ppp.LCPConfigureAck, reqPkt.Identifier, reqPkt.Data)
	peerIP := netip.MustParseAddr("192.0.2.50").As4()
	sendIPCP(ppp.LCPConfigureRequest, 0x21, append([]byte{3, 6}, peerIP[:]...))
	readProto(ppp.LCPConfigureAck)

	ev2 := <-driver.EventsOut()
	assigned, ok := ev2.(ppp.EventSessionIPAssigned)
	if !ok {
		t.Fatalf("got %T, want EventSessionIPAssigned", ev2)
	}
	return driver, assigned
}

// TestPPPoELocalRatePolicyInstallsBeforeAcknowledge proves initial Filter-Id
// rate installation runs via LocalRatePolicy before EventSessionIPAssigned is
// acknowledged, and rolls back + cancels without acknowledging on failure.
func TestPPPoELocalRatePolicyInstallsBeforeAcknowledge(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		bus := newRecordBus()
		sub := newTestSubsystem(t, bus, 41)
		srv := sub.servers[41]
		cmd, err := subscriber.NewRateOwnerCommand("request pppoe rate")
		if err != nil {
			t.Fatal(err)
		}
		ctrl := &rateMockController{t: t}
		policy, err := subscriber.NewLocalRatePolicy(cmd, ctrl)
		if err != nil {
			t.Fatal(err)
		}
		wire := newTestRateWire("pppoe_session41", 410, nil)
		id := pppoeSessionID(41, 71)
		l2tp.StoreSessionMetadata(id, &l2tp.AuthMetadata{FilterID: "rate:10mbit/5mbit"})
		t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })

		_, assigned := driveIPCPAssigned(t, srv, 71, wire, policy)
		ctrl.checkAck = assigned.Acknowledged()

		sub.handlePPPEvent(assigned)

		select {
		case <-assigned.Acknowledged():
		default:
			t.Fatal("EventSessionIPAssigned was not acknowledged after successful rate install")
		}
		if len(ctrl.steps) != 3 || ctrl.steps[0] != "prepare" || ctrl.steps[1] != "apply" || ctrl.steps[2] != "commit" {
			t.Fatalf("unexpected rate install steps: %v", ctrl.steps)
		}
		regSess, ok := subscriber.DefaultRegistry.Get(id)
		if !ok {
			t.Fatal("session missing from subscriber registry")
		}
		if regSess.RateOwner != "request pppoe rate" {
			t.Fatalf("RateOwner = %q, want %q", regSess.RateOwner, "request pppoe rate")
		}
		if regSess.DownloadRate != 10_000_000 || regSess.UploadRate != 5_000_000 {
			t.Fatalf("rates = %d/%d, want 10000000/5000000", regSess.DownloadRate, regSess.UploadRate)
		}
	})

	t.Run("apply failure rolls back and cancels", func(t *testing.T) {
		bus := newRecordBus()
		sub := newTestSubsystem(t, bus, 42)
		srv := sub.servers[42]
		cmd, err := subscriber.NewRateOwnerCommand("request pppoe rate")
		if err != nil {
			t.Fatal(err)
		}
		ctrl := &rateMockController{t: t, applyErr: errors.New("policer rejected")}
		policy, err := subscriber.NewLocalRatePolicy(cmd, ctrl)
		if err != nil {
			t.Fatal(err)
		}
		wire := newTestRateWire("pppoe_session42", 420, nil)
		id := pppoeSessionID(42, 72)
		l2tp.StoreSessionMetadata(id, &l2tp.AuthMetadata{FilterID: "rate:10mbit/5mbit"})
		t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })

		driver, assigned := driveIPCPAssigned(t, srv, 72, wire, policy)
		ctrl.checkAck = assigned.Acknowledged()

		sub.handlePPPEvent(assigned)

		select {
		case <-assigned.Acknowledged():
			t.Fatal("EventSessionIPAssigned was acknowledged despite rate install failure")
		default:
		}
		if len(ctrl.steps) != 3 || ctrl.steps[0] != "prepare" || ctrl.steps[1] != "apply" || ctrl.steps[2] != "rollback" {
			t.Fatalf("unexpected rollback steps: %v", ctrl.steps)
		}
		ev := <-driver.EventsOut()
		if _, isDown := ev.(ppp.EventSessionDown); !isDown {
			t.Fatalf("expected EventSessionDown after canceled assignment, got %T", ev)
		}
	})
}

// TestPPPoEOnSessionUpIdleTimerUsesControlCounters proves onSessionUp wires
// Idle-Timeout to e.Control.Counters().RxBytes rather than sysfs, and ends the
// session with TerminateCauseIdleTimeout when counters remain static (AC-17).
func TestPPPoEOnSessionUpIdleTimerUsesControlCounters(t *testing.T) {
	bus := newRecordBus()
	sub := newTestSubsystem(t, bus, 43)
	srv := sub.servers[43]
	var counterCalls atomic.Int32
	wire := newTestRateWire("pppoe_session43", 430, func() (ppp.SessionCounters, error) {
		counterCalls.Add(1)
		return ppp.SessionCounters{RxBytes: 8192}, nil
	})
	opened, err := dataplane.NewOpenedSession(wire, wire, wire)
	if err != nil {
		t.Fatal(err)
	}
	sess := &Session{SID: 73, MAC: net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x43}, IfName: "eth0", Opened: opened}
	if err := srv.sessions.Add(sess); err != nil {
		t.Fatal(err)
	}
	id := pppoeSessionID(43, 73)
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })
	l2tp.StoreSessionMetadata(id, &l2tp.AuthMetadata{IdleTimeout: 1})
	t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })

	downs := make(chan *subevents.SessionDownPayload, 2)
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { downs <- p })

	// Drive a genuine SessionUp using fixtureCurrentStart with a non-sysfs
	// interface name and wired counters.
	driver := ppp.NewProductionDriver(slog.Default())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sess.Attempt.Cancel()
		driver.Stop()
	})
	if !fixtureCurrentOpened(t, srv, sess, opened) {
		t.Fatal("failed to bind opened session")
	}
	if srv.sessions.takePPPLease(sess) == nil {
		t.Fatal("failed to take lease")
	}
	lcp, err := ppp.NewLCPConfig(3*time.Second, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	driver.SessionsIn() <- ppp.StartSession{
		LCP: lcp, SubscriberID: id, Attempt: sess.Attempt,
		TunnelID: 43, SessionID: 73, Frames: wire, Dataplane: wire,
		LNSMode: true, MaxMRU: 1492, AuthMethod: ppp.AuthMethodNone,
		DisableIPCP: true, DisableIPv6CP: true, AuthTimeout: time.Minute, IPTimeout: time.Minute,
		ProxyLCPInitialRecv: []byte{1, 4, 5, 220},
		ProxyLCPLastRecv:    []byte{1, 4, 5, 220},
		ProxyLCPLastSent:    []byte{1, 4, 5, 212},
	}
	lcpUp := <-driver.EventsOut()
	if _, ok := lcpUp.(ppp.EventLCPUp); !ok {
		t.Fatalf("got %T, want EventLCPUp", lcpUp)
	}
	acceptIdleTestAuth(t, driver)
	sessUp, ok := (<-driver.EventsOut()).(ppp.EventSessionUp)
	if !ok {
		t.Fatal("missing EventSessionUp")
	}
	sub.handlePPPEvent(sessUp)

	select {
	case ev := <-driver.EventsOut():
		down, ok := ev.(ppp.EventSessionDown)
		if !ok {
			t.Fatalf("expected EventSessionDown on idle timeout, got %T", ev)
		}
		sub.handlePPPEvent(down)
	case <-time.After(5 * time.Second):
		t.Fatal("idle timer using handle counters did not expire")
	}
	if got := counterCalls.Load(); got < 2 {
		t.Fatalf("expected >= 2 handle Counter reads, got %d", got)
	}
	select {
	case pub := <-downs:
		if pub.Cause != l2tpevents.TerminateCauseIdleTimeout {
			t.Fatalf("down cause = %v, want Idle-Timeout (%v)", pub.Cause, l2tpevents.TerminateCauseIdleTimeout)
		}
	default:
		t.Fatal("missing SessionDown publication")
	}
}
