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

// VALIDATES: a full waiter pool never prevents a new source from evicting a
// source that holds more slots or a slot past loginGrace.
// PREVENTS: an attacker filling loginWaitersMax silent connections to lock out
// legitimate logins even when slots are evictable.
func TestAttackerWaitersDoNotBlockLegitimateEviction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slots := NewLoginSlots(2)
		first, _, _ := enter(t, slots, "192.0.2.1:1")
		_, _, _ = enter(t, slots, "192.0.2.1:2")
		slots.waiting = loginWaitersMax

		_, leave, ok := enter(t, slots, "192.0.2.2:1")
		if !ok || !first.closed {
			t.Fatalf("eviction blocked by waiter cap: ok=%v first.closed=%v", ok, first.closed)
		}
		leave()

		single := NewLoginSlots(1)
		stale, _, _ := enter(t, single, "192.0.2.10:1")
		time.Sleep(loginGrace)
		single.waiting = loginWaitersMax

		_, leaveSingle, ok := enter(t, single, "192.0.2.20:1")
		if !ok || !stale.closed {
			t.Fatalf("stale slot eviction blocked by waiter cap: ok=%v stale.closed=%v", ok, stale.closed)
		}
		leaveSingle()
	})
}

// VALIDATES: one source IP may hold at most 32 waiting connections, leaving
// the rest of the global waiter pool available to other sources.
// PREVENTS: one attacker IP exhausting all 256 global login waiters.
func TestWaitersAreCappedPerSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const perSourceCap = 32
		slots := NewLoginSlots(1)
		_, leaveHeld, ok := enter(t, slots, "192.0.2.1:1")
		if !ok {
			t.Fatal("initial slot not granted")
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		attackerIP := netip.MustParseAddr("192.0.2.2")
		done := make(chan bool, perSourceCap)
		for i := range perSourceCap {
			peer := netip.AddrPortFrom(attackerIP, uint16(1000+i)).String()
			go func() {
				leave, entered := slots.Enter(ctx, &loginConn{peer: peer}, nil)
				if entered {
					leave()
				}
				done <- entered
			}()
		}
		synctest.Wait()

		// The 33rd waiter from the same source must be refused immediately.
		extraCtx, extraCancel := context.WithTimeout(ctx, time.Millisecond)
		defer extraCancel()
		extraStart := time.Now()
		if leaveExtra, extraOK := slots.Enter(extraCtx, &loginConn{peer: "192.0.2.2:9999"}, nil); extraOK {
			leaveExtra()
			t.Fatal("source exceeded per-source waiter cap of 32")
		}
		if waited := time.Since(extraStart); waited != 0 {
			t.Fatalf("33rd waiter waited %s instead of immediate refusal", waited)
		}

		// Another source must still be allowed to wait and claim the freed slot.
		otherEntered := make(chan bool, 1)
		go func() {
			leave, entered := slots.Enter(t.Context(), &loginConn{peer: "192.0.2.3:1"}, nil)
			if entered {
				leave()
			}
			otherEntered <- entered
		}()
		synctest.Wait()

		leaveHeld()
		cancel()
		for range perSourceCap {
			<-done
		}
		if !<-otherEntered {
			t.Fatal("second source was blocked from waiting")
		}
		synctest.Wait()
		if slots.waiting != 0 || len(slots.waitingBySource) != 0 {
			t.Errorf("waiter leak: waiting=%d bySource=%d", slots.waiting, len(slots.waitingBySource))
		}
	})
}
