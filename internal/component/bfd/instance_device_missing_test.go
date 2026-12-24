// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance

package bfd

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

// twoInstanceSessions holds three sessions of the default instance and one of red.
const twoInstanceSessions = `{"bfd":{"enabled":"true","multi-hop-session":{` +
	`"192.0.2.7":{"local":"192.0.2.1","network-instance":"red"},` +
	`"192.0.2.8":{"local":"192.0.2.1"},"192.0.2.9":{"local":"192.0.2.1"},"192.0.2.10":{"local":"192.0.2.1"}}}}`

// newMissingDeviceFixture is a runtime with no loop and no VRF device red.
func newMissingDeviceFixture(t *testing.T) *instanceFixture {
	t.Helper()
	f := newInstanceFixture(t, "")
	f.apply(t, `{"bfd":{"enabled":"true"}}`)
	// The loop of red has no session left, so a look ends it.
	if err := f.look(); err != nil {
		t.Fatalf("setup: %v", err)
	}
	delete(f.indexes, "red")
	f.opened = 0
	return f
}

// downSessions answers how many sessions `show bfd` lists in state Down in the default
// instance and in red. A session in another state fails the test.
func (f *instanceFixture) downSessions(t *testing.T) (defaults, red int) {
	t.Helper()
	sessions := (&pluginService{state: f.state}).Snapshot()
	for i := range sessions {
		if sessions[i].State != packet.StateDown.String() {
			t.Errorf("session %s in %s is %s, want down", sessions[i].Peer, sessions[i].VRF, sessions[i].State)
		}
		if sessions[i].VRF == "red" {
			red++
		} else {
			defaults++
		}
	}
	return defaults, red
}

// captureLog sends the log of the plugin to the answer for the time of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	saved := logger()
	t.Cleanup(func() { useLogger(saved) })
	var log bytes.Buffer
	useLogger(slog.New(slog.NewTextHandler(&log, nil)))
	return &log
}

// VALIDATES: AC-22: while the VRF device of red does not exist, a commit opens every session of
// the default instance, warns about red, and lists the session of red in state Down with no
// socket. The look after the device appears opens the sockets of red.
// PREVENTS: one missing device that leaves an unpredictable part of the other
// sessions closed, and a session that nobody opens later.
// MUTATION: make waits false in loopFor (sockets of red are opened with no device), or drop the
// settleWaitingLoops call of applyPinned (no log line).
func TestMissingInstanceDeviceKeepsTheOtherSessions(t *testing.T) {
	f := newMissingDeviceFixture(t)
	log := captureLog(t)

	f.apply(t, twoInstanceSessions)
	if defaults, red := f.downSessions(t); defaults != 3 || red != 1 {
		t.Fatalf("with no device: %d default sessions and %d of red, want 3 and 1", defaults, red)
	}
	if f.opened != 1 {
		t.Errorf("sockets opened %d times with no device, want 1: those of the default instance", f.opened)
	}
	for _, want := range []string{"level=WARN", "code=" + instanceLoopCode, "mode=multi-hop", "network-instance=red"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log does not hold %q: %s", want, log)
		}
	}

	f.indexes["red"] = 11
	if err := f.look(); err != nil {
		t.Fatalf("look after the device appeared: %v", err)
	}
	if defaults, red := f.downSessions(t); defaults != 3 || red != 1 {
		t.Errorf("with the device: %d default sessions and %d of red, want 3 and 1", defaults, red)
	}
	if f.opened != 2 {
		t.Errorf("sockets opened %d times with the device, want 2", f.opened)
	}
}

// VALIDATES: AC-103: with no event bus, a commit whose VRF device does not exist opens every
// session of the default instance and lists the one of red in state Down. The look after the
// device appears opens the sockets of red, on the clock alone.
// PREVENTS: a commit that fails in a process of its own, and a session closed for good.
// MUTATION: make waits false in loopFor (sockets of red are opened with no device), or drop the
// followDevices call of startReopener (no look comes).
func TestMissingInstanceDeviceWaitsWithNoEventBus(t *testing.T) {
	f := newMissingDeviceFixture(t)
	want := func(when string, opened int) {
		t.Helper()
		if defaults, red := f.downSessions(t); defaults != 3 || red != 1 {
			t.Fatalf("%s: %d default sessions and %d of red, want 3 and 1", when, defaults, red)
		}
		if f.opened != opened {
			t.Fatalf("%s: sockets opened %d times, want %d", when, f.opened, opened)
		}
	}

	f.apply(t, twoInstanceSessions)
	want("after the commit", 1)
	clk := newStepClock()
	stop := f.state.startReopener(nil, clk)
	defer stop()
	clk.awaitLook(t)
	want("after a look with no device", 1)

	f.indexes["red"] = 11
	clk.tick(t)
	want("after a look with the device", 2)
}

// VALIDATES: AC-103, and spec-vrf-4d AC-18: BFD in a process of its own warns about two named
// instances when their devices are deleted, and opens their sockets again when the devices are
// made again, as the daemon does. No line says that it cannot. A loop of the default instance
// that is bound to no interface is not followed.
// PREVENTS: sessions that stay down after a device was made again, until Ze restarts.
// MUTATION: drop the followDevices call of startReopener (both processes), give the follower
// no Bus (daemon), or drop the comparison of boundLoopKeys (default instance).
func TestOwnProcessFollowsTheDevice(t *testing.T) {
	const twoNamedInstances = `{"bfd":{"enabled":"true","multi-hop-session":{` +
		`"192.0.2.8":{"local":"192.0.2.1","network-instance":"blue"},"192.0.2.9":{"local":"192.0.2.1","network-instance":"green"}}}}`
	blue := loopKey{vrf: "blue", mode: api.MultiHop}
	green := loopKey{vrf: "green", mode: api.MultiHop}

	for _, daemon := range []bool{false, true} {
		name := "own process"
		if daemon {
			name = "daemon"
		}
		t.Run(name, func(t *testing.T) {
			f := newInstanceFixture(t, "")
			log := captureLog(t)
			bus := f.report()
			f.indexes = map[string]int{"blue": 3, "green": 4}
			f.apply(t, twoNamedInstances)
			// Each look reads the links once.
			reads := make(chan struct{}, 64)
			f.state.linkIndexes = func() (map[string]int, error) {
				indexes := f.indexes
				reads <- struct{}{}
				return indexes, nil
			}

			clk := newStepClock()
			var stop func()
			var look func(event string)
			if daemon {
				links := newLinkBus()
				stop = f.state.startReopener(links, clk)
				look = func(event string) {
					links.publish(t, event, `{"name":"blue","unit":0,"type":"vrf","index":13,"mtu":65575}`)
				}
			} else {
				stop = f.state.startReopener(nil, clk)
				look = func(string) { clk.tick(t) }
				clk.awaitLook(t)
			}
			awaitLook(t, reads, "the look at the start")

			f.indexes = map[string]int{}
			look(ifaceevents.EventDown)
			awaitLook(t, reads, "the look after the deletion")
			// The bus of the test tells when the look has ended: the second warning is its last act.
			require.Eventually(t, func() bool {
				warnings, _ := bus.standing()
				return len(warnings) == 2
			}, 10*time.Second, time.Millisecond, "the two deleted devices gave no two warnings")

			f.indexes = map[string]int{"blue": 13, "green": 14}
			look(ifaceevents.EventCreated)
			awaitLook(t, reads, "the look after the devices were made")
			// stop waits for the end of that look.
			stop()

			if warnings, _ := bus.standing(); len(warnings) != 0 {
				t.Errorf("warnings left: %+v", warnings)
			}
			if got := f.state.loopIndexes[blue]; got != 13 {
				t.Errorf("the loop of blue is on index %d, want 13", got)
			}
			if got := f.state.loopIndexes[green]; got != 14 {
				t.Errorf("the loop of green is on index %d, want 14", got)
			}
			if sessions := (&pluginService{state: f.state}).Snapshot(); len(sessions) != 2 {
				t.Errorf("%d open sessions, want 2: %+v", len(sessions), sessions)
			}
			if strings.Contains(log.String(), "cannot follow") {
				t.Errorf("a line says that BFD cannot follow the device: %s", log)
			}
		})
	}

	t.Run("default instance", func(t *testing.T) {
		f := newInstanceFixture(t, "")
		f.indexes = map[string]int{api.DefaultVRF: 3}
		f.apply(t, `{"bfd":{"enabled":"true","multi-hop-session":{"192.0.2.8":{"local":"192.0.2.1"}}}}`)
		// The loop of red has no session left, so a look ends it.
		if err := f.look(); err != nil {
			t.Fatalf("setup: %v", err)
		}
		stop := f.state.startReopener(nil, newStepClock())
		defer stop()
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		if len(f.state.followed) != 0 {
			t.Errorf("%d loops are followed, want none", len(f.state.followed))
		}
	})
}
