// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: login_slots.go -- LoginSlots

package sourceaccess

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"
)

type loginConn struct {
	net.Conn
	peer   string
	closed bool
}

func (c *loginConn) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(c.peer))
}

func (c *loginConn) Close() error {
	c.closed = true
	return nil
}

func enter(t *testing.T, s *LoginSlots, peer string) (*loginConn, func(), bool) {
	t.Helper()
	conn := &loginConn{peer: peer}
	leave, ok := s.Enter(t.Context(), conn, nil)
	return conn, leave, ok
}

// VALIDATES: when one host holds every slot, a new source gets one at once, and the
// host loses its oldest.
// PREVENTS: a host that connects and stays silent keeping the fleet out of its hub.
func TestASilentHostKeepsNobodyOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slots := NewLoginSlots(3)
		first, leaveFirst, _ := enter(t, slots, "192.0.2.1:1")
		second, _, _ := enter(t, slots, "192.0.2.1:2")
		_, _, _ = enter(t, slots, "192.0.2.1:3")
		start := time.Now()
		_, leave, ok := enter(t, slots, "192.0.2.2:1")
		if !ok || time.Since(start) != 0 {
			t.Fatalf("a new source got a slot %v after %s", ok, time.Since(start))
		}
		if !first.closed || second.closed {
			t.Errorf("closed: first %v, second %v", first.closed, second.closed)
		}
		leaveFirst()
		if held := slots.Held(); held != 3 {
			t.Errorf("%d slots held: the leave of a lost slot freed another one", held)
		}
		leave()
		leave()
		if held := slots.Held(); held != 2 {
			t.Errorf("%d slots held after one left twice", held)
		}
	})
}

// VALIDATES: when no source holds more than the others, a connection waits until a
// slot frees or the oldest passes loginGrace.
// PREVENTS: many silent hosts holding the slots for their whole login time, and a
// login that runs losing its slot at once.
func TestAConnectionWaitsForASlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slots := NewLoginSlots(2)
		oldest, _, _ := enter(t, slots, "192.0.2.1:1")
		_, leaveSecond, _ := enter(t, slots, "192.0.2.2:1")
		start := time.Now()
		if _, _, ok := enter(t, slots, "192.0.2.3:1"); !ok || !oldest.closed {
			t.Fatalf("slot %v, oldest closed %v", ok, oldest.closed)
		}
		if waited := time.Since(start); waited != loginGrace {
			t.Errorf("waited %s, want %s", waited, loginGrace)
		}

		start = time.Now()
		go func() {
			time.Sleep(time.Second / 2)
			leaveSecond()
		}()
		slots.held[0].since = time.Now()
		if _, _, ok := enter(t, slots, "192.0.2.4:1"); !ok {
			t.Fatal("a freed slot went to nobody")
		}
		if waited := time.Since(start); waited != time.Second/2 {
			t.Errorf("waited %s for a slot that freed after 500ms", waited)
		}
	})
}

// VALIDATES: a waiting connection gives up when the server stops, and one past the
// bound of waiters is refused at once.
// PREVENTS: a stop that waits for connections, and waiters without limit.
func TestWaitersAreBoundedAndStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slots := NewLoginSlots(1)
		_, _, _ = enter(t, slots, "192.0.2.1:1")
		stopping, stop := context.WithCancel(t.Context())
		refused := make(chan bool, 1)
		called := 0
		go func() {
			_, ok := slots.Enter(stopping, &loginConn{peer: "192.0.2.2:1"}, func() { called++ })
			refused <- !ok
		}()
		synctest.Wait()
		stop()
		if !<-refused {
			t.Error("a slot was given after the stop")
		}
		if called != 1 || slots.waiting != 0 {
			t.Errorf("full called %d times, %d still wait", called, slots.waiting)
		}
		slots.waiting = loginWaitersMax
		if _, _, ok := enter(t, slots, "192.0.2.3:1"); ok {
			t.Error("a waiter past the bound got a slot")
		}
	})
}
