// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: sockets.go -- OpenSockets and CloseSockets under test
// Related: rfc5880_silent_peer_test.go -- silentPeer, the peer that the test plays

package engine

import (
	"encoding/binary"
	"errors"
	"math"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/auth"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/statestore"
)

// errSocketClosed is the answer of a testSocket to a packet that comes after its Stop.
var errSocketClosed = errors.New("the socket is closed")

// testSocket is a transport that keeps what it sends, and knows when it was stopped. As a UDP
// socket does, its reader waits until its packet is taken, and Stop waits for the reader.
type testSocket struct {
	mu   sync.Mutex
	sent [][]byte
	late int // packets that came after Stop
	shut bool

	// flood makes the reader deliver one packet after another.
	flood  bool
	rx     chan transport.Inbound
	stop   chan struct{}
	reader sync.WaitGroup
}

func newTestSocket(flood bool) *testSocket {
	return &testSocket{flood: flood, rx: make(chan transport.Inbound), stop: make(chan struct{})}
}

func (s *testSocket) Start() error {
	if !s.flood {
		return nil
	}
	s.reader.Go(func() {
		for {
			select {
			case <-s.stop:
				return
			default:
			}
			s.rx <- transport.Inbound{Bytes: []byte{0}}
		}
	})
	return nil
}

func (s *testSocket) Stop() error {
	s.mu.Lock()
	s.shut = true
	s.mu.Unlock()
	close(s.stop)
	s.reader.Wait()
	close(s.rx)
	return nil
}

func (s *testSocket) Send(out transport.Outbound) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shut {
		s.late++
		return errSocketClosed
	}
	if !s.flood {
		s.sent = append(s.sent, append([]byte(nil), out.Bytes...))
	}
	return nil
}

func (s *testSocket) RX() <-chan transport.Inbound { return s.rx }

// packets answers how many packets were sent, and how many came too late.
func (s *testSocket) packets() (sent, late int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sent), s.late
}

// authSeqOffset is where the Sequence Number of a Keyed SHA1 packet is (RFC 5880 Section 4.4):
// after the mandatory section, and Auth Type, Auth Len, Auth Key ID and Reserved.
const authSeqOffset = packet.MandatoryLen + 4

// sequence answers the Sequence Number of packet i, counted from the end when i is negative.
func (s *testSocket) sequence(t *testing.T, i int) uint32 {
	t.Helper()
	if i < 0 {
		i += len(s.sent)
	}
	if i < 0 || i >= len(s.sent) {
		t.Fatalf("no packet %d among %d", i, len(s.sent))
	}
	return binary.BigEndian.Uint32(s.sent[i][authSeqOffset:])
}

func mustOpen(t *testing.T, l *Loop, control, echo transport.Transport) {
	t.Helper()
	if err := l.OpenSockets(control, echo); err != nil {
		t.Fatalf("OpenSockets: %v", err)
	}
}

func mustClose(t *testing.T, l *Loop) {
	t.Helper()
	if err := l.CloseSockets(); err != nil {
		t.Fatalf("CloseSockets: %v", err)
	}
}

func stopAtEnd(t *testing.T, l *Loop) {
	t.Helper()
	t.Cleanup(func() {
		if err := l.Stop(); err != nil {
			t.Errorf("Stop: %v", err)
		}
	})
}

// newSocketPeer is newSilentPeer on a loop whose sockets can change, with a
// meticulous-keyed-sha1 session and the socket it runs on. The session stores its sequence number
// when persistDir is not empty.
func newSocketPeer(t *testing.T, persistDir string) (*silentPeer, *testSocket) {
	t.Helper()
	clk := &steppedClock{now: time.Unix(1_000_000, 0)}
	l := NewReplaceableLoop(clk)
	stopAtEnd(t, l)
	socket := newTestSocket(false)
	mustOpen(t, l, socket, nil)
	req := reqFor(addrB, addrA)
	const authType = packet.AuthTypeMeticulousKeyedSHA1
	req.Auth = &api.AuthSettings{Type: authType, KeyID: 5, Secret: rfc5880Secret, Meticulous: true}
	req.PersistDir = persistDir
	if _, err := l.EnsureSession(req); err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	signer, err := auth.NewSigner(auth.Settings{Type: authType, KeyID: 5, Secret: rfc5880Secret, Meticulous: true})
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	return &silentPeer{loop: l, clk: clk, key: req.Key(), signer: signer, machine: machineFor(t, l, req.Key())}, socket
}

// RFC requirement: RFC5880-6.8.1-14 positive -- the sockets of a session go and others come, and
// its state is kept: the discriminator, the number of the last packet it sent, and the state Up
// for two of the three intervals of the Detection Time.
//
// VALIDATES: spec-vrf-4d AC-20 and AC-21. The peer sends a packet at each interval and counts each
// one, while the sockets are closed. Absent for less than one Detection Time, the session stays
// Up. Between one and two, it goes Down, and the next number of the peer is still in the window.
// After more than two, and more than 3 * Detect Mult packets, that number is outside the window,
// and it is accepted because the old one was forgotten. Each time the session is Up at the end,
// and the first packet of Ze has the number that follows its last one.
// PREVENTS: a session that is down for good after its device was made again, at this end because
// the number of the peer is too far ahead, or at the peer because the number of Ze jumped.
// MUTATION: drop the hasControlSocketLocked guard of sendLocked (the number of Ze moves on, all
// rows), or the ForgetSilentPeer call of tick ("more than two": the session stays Down).
func TestAuthenticatedSessionOutlivesItsDevice(t *testing.T) {
	for name, tc := range map[string]struct {
		lost   int // packets of the peer that arrive at no socket
		absent packet.State
	}{
		"less than one Detection Time": {lost: 2, absent: packet.StateUp},
		"between one and two":          {lost: 5, absent: packet.StateDown},
		"more than two":                {lost: 12, absent: packet.StateDown},
	} {
		t.Run(name, func(t *testing.T) {
			p, old := newSocketPeer(t, "")
			p.bringUp(t, 5_000)
			discriminator := p.machine.LocalDiscriminator()
			interval := p.machine.DetectionInterval() / 3
			at, seq := p.clk.now, uint32(5_001)
			for range 4 {
				at = at.Add(interval)
				p.tickAt(at)
				seq++
				p.send(packet.StateUp, seq)
			}
			p.requireState(t, packet.StateUp, "before the device goes")
			last := old.sequence(t, -1)
			sent, _ := old.packets()

			mustClose(t, p.loop)
			for range tc.lost {
				at = at.Add(interval)
				p.tickAt(at)
				seq++
			}
			p.requireState(t, tc.absent, "with no device")
			if now, late := old.packets(); now != sent || late != 0 {
				t.Errorf("%d packets left and %d were refused with no device, want none", now-sent, late)
			}

			replaced := newTestSocket(false)
			mustOpen(t, p.loop, replaced, nil)
			seq++
			if tc.absent == packet.StateUp {
				p.send(packet.StateUp, seq)
				p.requireState(t, packet.StateUp, "after the device is back")
			} else {
				p.bringUp(t, seq)
			}
			if got := p.machine.LocalDiscriminator(); got != discriminator {
				t.Errorf("local discriminator = %d, want %d as before", got, discriminator)
			}
			for range 8 {
				at = at.Add(interval / 2)
				p.tickAt(at)
			}
			if got := replaced.sequence(t, 0); got != last+1 {
				t.Errorf("the first packet on the new socket has number %d, want %d", got, last+1)
			}
		})
	}
}

// VALIDATES: spec-vrf-4d AC-9: the stored sequence number of an authenticated session does not move
// while its loop has no socket, so a start of Ze after that goes on from the last packet sent.
// PREVENTS: a number that jumped while no packet left, which the peer refuses after the start.
// MUTATION: drop the hasControlSocketLocked guard of sendLocked.
func TestStoredSequenceWaitsForASocket(t *testing.T) {
	store, err := storage.Create(t.TempDir())
	if err != nil {
		t.Fatalf("storage.Create: %v", err)
	}
	statestore.SetStore(store)
	t.Cleanup(func() {
		statestore.SetStore(nil)
		if err := store.Close(); err != nil {
			t.Errorf("close the store: %v", err)
		}
	})
	p, socket := newSocketPeer(t, "enabled")
	pass := func() {
		for range 20 {
			p.tickAt(p.clk.now.Add(time.Second))
		}
	}
	pass()
	last := socket.sequence(t, -1)
	mustClose(t, p.loop)
	pass()
	// The stop writes the number of the session to the store.
	if err := p.loop.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	stored, err := auth.NewSeqPersister(p.key.Peer.String()+"-"+p.key.VRF+"-"+p.key.Mode.String(), nil)
	if err != nil {
		t.Fatalf("NewSeqPersister: %v", err)
	}
	defer func() {
		if err := stored.Close(); err != nil {
			t.Errorf("close the persister: %v", err)
		}
	}()
	if got := stored.Start(); got != last+1 {
		t.Errorf("the stored number is %d, want %d, the one after the last packet", got, last+1)
	}
}

// VALIDATES: spec-vrf-4d AC-9: a loop with no socket signs, sends, counts, captures and refuses
// no packet: the periodic Control packet, the answer to a Poll, the Echo packet and the echo of
// the peer that it returns. Its timers run, and the session goes Down after the Detection Time.
// The next Echo packet and the next Control packet are sent when there is a socket again.
// PREVENTS: a doctor-bfd-send-failed warning for each session of an instance with no device, and
// counters that say that packets left.
// MUTATION: drop the guard of sendLocked, of sendEchoLocked or of reflectEchoLocked.
func TestLoopWithoutSocketIsQuiet(t *testing.T) {
	clk := &steppedClock{now: time.Unix(1_000_000, 0)}
	l := NewReplaceableLoop(clk)
	stopAtEnd(t, l)
	hook := newFailureHook()
	l.SetMetricsHook(hook)
	l.EnableRawCapture()
	control, echo := newTestSocket(false), newTestSocket(false)
	mustOpen(t, l, control, echo)
	req := echoReqFor(addrB, addrA)
	if _, err := l.EnsureSession(req); err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	key := req.Key()
	m := machineFor(t, l, key)
	inbound := func(state packet.State, poll bool) {
		l.handleInbound(rfc5880Inbound(key.Peer, key.Local, key.Interface, m.LocalDiscriminator(), func(c *packet.Control) {
			c.State = state
			c.Poll = poll
			c.RequiredMinEchoRxInterval = 50_000
		}))
	}
	echoOfPeer := func() {
		buf := make([]byte, packet.EchoLen)
		packet.WriteEcho(buf, 0, packet.Echo{LocalDiscriminator: 0x99999999, Sequence: 1})
		l.handleEchoInbound(transport.Inbound{
			From: key.Peer, Local: key.Local, Interface: key.Interface,
			Mode: api.SingleHop, TTL: 255, Bytes: buf,
		})
	}
	// The peer returns each Echo packet of Ze at once, so no Echo packet is outstanding when
	// the sockets are closed.
	pass := func(d time.Duration) {
		returned := len(echo.sent)
		for end := clk.now.Add(d); clk.now.Before(end); {
			clk.now = clk.now.Add(10 * time.Millisecond)
			l.tick()
			for _, sent := range echo.sent[returned:] {
				l.handleEchoInbound(transport.Inbound{
					From: key.Peer, Local: key.Local, Interface: key.Interface,
					Mode: api.SingleHop, TTL: 255, Bytes: sent,
				})
			}
			returned = len(echo.sent)
		}
	}
	// A session with echo sends a Control packet each second (RFC 5880 Section 6.8.9).
	bringUp := func() {
		inbound(packet.StateDown, false)
		inbound(packet.StateInit, false)
		for range 3 {
			pass(400 * time.Millisecond)
			inbound(packet.StateUp, false)
		}
	}
	bringUp()
	echoOfPeer()
	if m.State() != packet.StateUp {
		t.Fatalf("setup: state %v, want Up", m.State())
	}
	controls, _ := control.packets()
	echoes, _ := echo.packets()
	if controls == 0 || echoes < 2 {
		t.Fatalf("setup: %d Control and %d Echo packets were sent, want some of both", controls, echoes)
	}

	mustClose(t, l)
	counted := l.Snapshot()[0].TxPackets
	// The echo of the peer below is received, so only the packets of Ze are counted here.
	outgoing := func() (n int) {
		for _, entry := range l.RawCaptureSnapshot(0) {
			if entry.Direction == "out" {
				n++
			}
		}
		return n
	}
	captured := outgoing()
	nextEcho := m.NextEchoSequence()
	inbound(packet.StateUp, true)
	echoOfPeer()
	detection := m.DetectionInterval()
	pass(detection / 2)
	if m.State() != packet.StateUp {
		t.Fatalf("state %v inside the Detection Time, want Up", m.State())
	}
	if got := m.NextEchoSequence(); got != nextEcho+1 {
		t.Errorf("the next Echo number is %d, want %d: one was used with no socket", got, nextEcho+1)
	}
	pass(detection)
	if m.State() != packet.StateDown {
		t.Errorf("state %v after the Detection Time, want Down", m.State())
	}
	if got := l.Snapshot()[0].TxPackets; got != counted {
		t.Errorf("tx-packets = %d, want %d as before", got, counted)
	}
	if got := outgoing(); got != captured {
		t.Errorf("%d packets captured, want %d as before", got, captured)
	}
	hook.mu.Lock()
	if len(hook.sendFailures) != 0 {
		t.Errorf("refused sends = %v, want none", hook.sendFailures)
	}
	hook.mu.Unlock()

	control, echo = newTestSocket(false), newTestSocket(false)
	mustOpen(t, l, control, echo)
	bringUp()
	controls, _ = control.packets()
	echoes, _ = echo.packets()
	if controls == 0 || echoes == 0 {
		t.Errorf("%d Control and %d Echo packets on the new sockets, want some of both", controls, echoes)
	}
}

// VALIDATES: spec-vrf-4d R-1 and R-3: the sockets are replaced 200 times while the loop sends and
// while each socket delivers packets without end. No packet goes to a socket that was stopped, no
// send is refused, no warning is raised, and no close waits for the loop.
// PREVENTS: a warning about a refused send at each new device, and a daemon that stops at a close.
// MUTATION: move the two Detach calls of CloseSockets above its l.mu.Lock (a send finds no socket:
// refused), or drop the `<-from.detached` case of Replaceable.forward (a close can wait for ever
// after Stop ended the loop).
func TestSocketReplacementWhileSending(t *testing.T) {
	l := NewReplaceableLoop(clock.RealClock{})
	hook, reporter := newFailureHook(), &fakeReporter{}
	l.SetMetricsHook(hook)
	l.SetIssueReporter(reporter)
	if _, err := l.EnsureSession(reqFor(addrB, addrA)); err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	if err := l.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	done := make(chan struct{})
	var sender sync.WaitGroup
	sender.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
			}
			l.mu.Lock()
			l.sendLocked(l.entries[0], l.entries[0].machine.Build())
			l.mu.Unlock()
		}
	})

	var sockets []*testSocket
	for range 200 {
		socket := newTestSocket(true)
		sockets = append(sockets, socket)
		mustOpen(t, l, socket, nil)
		mustClose(t, l)
	}
	last := newTestSocket(true)
	mustOpen(t, l, last, nil)
	close(done)
	sender.Wait()
	if err := l.Stop(); err != nil {
		t.Errorf("Stop: %v", err)
	}

	for i, socket := range append(sockets, last) {
		if _, late := socket.packets(); late != 0 {
			t.Errorf("socket %d got %d packets after its Stop", i, late)
		}
	}
	hook.mu.Lock()
	defer hook.mu.Unlock()
	if len(hook.sendFailures) != 0 {
		t.Errorf("refused sends = %v, want none", hook.sendFailures)
	}
	reporter.mu.Lock()
	defer reporter.mu.Unlock()
	if len(reporter.warnings) != 0 {
		t.Errorf("warnings = %+v, want none", reporter.warnings)
	}
}

// VALIDATES: spec-vrf-4d AC-10: an echo socket that does not start leaves the loop with no
// socket, stops the control socket, and answers the cause with the failure of that stop. The next
// sockets are taken.
// PREVENTS: a loop with half of its sockets, which refuses each later try, and a control socket
// that stays open with no report.
// MUTATION: attach control before echo.Start in OpenSockets (the second opening is refused), or
// answer err alone there (the failure of the stop is lost).
func TestHalfOpenedSocketsAreGivenBack(t *testing.T) {
	l := NewReplaceableLoop(clock.RealClock{})
	stopAtEnd(t, l)
	control := newTestSocket(false)
	if err := l.OpenSockets(control, stubTransport{startErr: errEchoBind}); !errors.Is(err, errEchoBind) {
		t.Fatalf("OpenSockets = %v, want %v", err, errEchoBind)
	}
	if !control.shut {
		t.Error("the control socket stays open")
	}
	err := l.OpenSockets(stubTransport{stopErr: errControlClose}, stubTransport{startErr: errEchoBind})
	if !errors.Is(err, errEchoBind) || !errors.Is(err, errControlClose) {
		t.Errorf("OpenSockets = %v, want %v and %v", err, errEchoBind, errControlClose)
	}
	mustOpen(t, l, newTestSocket(false), newTestSocket(false))
}

// RFC requirement: RFC5880-6.3-1 positive -- sessions of two loops that share one allocator
// do not have the same discriminator. The counter starts again at 1 and
// passes each number in use, the one of a session that its last client released included.
// RFC requirement: RFC5880-6.8.1-3 positive -- bfd.LocalDiscr is that number, unique over the
// loops and nonzero.
//
// VALIDATES: spec-vrf-4d AC-15. A number is free again when its loop is stopped, and a client that
// releases its session after that frees no number of another loop.
// PREVENTS: a packet that two sessions of one router could claim.
// MUTATION: drop the map lookup of Discriminators.take (a number is given twice), the owner
// comparison of giveBack (the last part), or the giveBack call of Loop.Stop (the number stays taken).
func TestDiscriminatorsAreUniqueOverLoops(t *testing.T) {
	numbers := NewDiscriminators()
	inUse := map[uint32]string{}
	newLoop := func() *Loop {
		l := NewLoop(&captureTransport{}, clock.RealClock{})
		l.SetDiscriminators(numbers)
		return l
	}
	ask := func(l *Loop, name, peer string) (api.SessionHandle, api.Key, uint32) {
		t.Helper()
		req := reqFor(peer, addrA)
		h, err := l.EnsureSession(req)
		if err != nil {
			t.Fatalf("%s: EnsureSession: %v", name, err)
		}
		number := machineFor(t, l, req.Key()).LocalDiscriminator()
		if number == 0 {
			t.Fatalf("%s has the reserved discriminator 0", name)
		}
		if other, taken := inUse[number]; taken {
			t.Fatalf("%s has discriminator %d, which %s has", name, number, other)
		}
		inUse[number] = name
		return h, req.Key(), number
	}

	inDefault, inRed := newLoop(), newLoop()
	first, key, freed := ask(inDefault, "default 1", "203.0.113.11")
	ask(inRed, "red 1", "203.0.113.11")
	held, _, heldNumber := ask(inDefault, "default 2", "203.0.113.12")

	// The peer was heard, so the released session is kept for its Detection Time.
	inDefault.handleInbound(rfc5880Inbound(key.Peer, key.Local, key.Interface, 0, nil))
	if err := inDefault.ReleaseSession(first); err != nil {
		t.Fatalf("ReleaseSession: %v", err)
	}
	if kept := len(inDefault.Snapshot()); kept != 2 {
		t.Fatalf("setup: default has %d sessions, want 2 with the released one", kept)
	}
	numbers.next = math.MaxUint32
	ask(inRed, "red 2, at the largest number", "203.0.113.12")
	ask(inRed, "red 3, after the counter started again", "203.0.113.13")

	if err := inDefault.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	delete(inUse, freed)
	delete(inUse, heldNumber)
	numbers.next = freed
	_, _, again := ask(inRed, "red 4, on a number that is free again", "203.0.113.14")
	if again != freed {
		t.Fatalf("red 4 has discriminator %d, want %d, which the stop made free", again, freed)
	}
	numbers.next = heldNumber
	if _, _, again := ask(inRed, "red 5, on the other free number", "203.0.113.15"); again != heldNumber {
		t.Fatalf("red 5 has discriminator %d, want %d, which the stop made free", again, heldNumber)
	}
	if err := inDefault.ReleaseSession(held); err != nil {
		t.Fatalf("ReleaseSession after the stop: %v", err)
	}
	numbers.giveBack(inDefault, freed)
	for _, number := range []uint32{freed, heldNumber} {
		numbers.next = number
		ask(inRed, "red, after a late release in default", netip.AddrFrom4([4]byte{203, 0, 113, byte(20 + number)}).String())
	}
}
