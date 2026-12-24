// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance

package bfd

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
)

// twoInstanceSessions holds three sessions of the default instance and one of red.
const twoInstanceSessions = `{"bfd":{"enabled":"true","multi-hop-session":{` +
	`"192.0.2.7":{"local":"192.0.2.1","network-instance":"red"},` +
	`"192.0.2.8":{"local":"192.0.2.1"},"192.0.2.9":{"local":"192.0.2.1"},"192.0.2.10":{"local":"192.0.2.1"}}}}`

// newMissingDeviceFixture is a runtime with no loop and no VRF device red. A loop
// of red cannot be opened until the test makes the device.
func newMissingDeviceFixture(t *testing.T) *instanceFixture {
	t.Helper()
	f := newInstanceFixture(t, "")
	f.apply(t, `{"bfd":{"enabled":"true"}}`)
	f.indexes["red"] = 9
	if err := f.look(); err != nil {
		t.Fatalf("setup: %v", err)
	}
	delete(f.indexes, "red")
	build := f.state.newLoop
	f.state.newLoop = func(key loopKey, device string, bindV6 bool) *engine.Loop {
		f.refuse = key.vrf != api.DefaultVRF && f.indexes[key.vrf] == 0
		return build(key, device, bindV6)
	}
	return f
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

// VALIDATES: AC-22: while the VRF device of red does not exist, a commit opens every
// session of the default instance, warns about the one of red and keeps it, and the
// look after the device appears opens it.
// PREVENTS: one missing device that leaves an unpredictable part of the other
// sessions closed, and a session that nobody opens later.
// MUTATION: return err in place of the awaitInstanceDevice branch of applyPinned
// (the commit fails), or drop the pinnedRequests line of awaitInstanceDevice (the
// second count is 3).
func TestMissingInstanceDeviceKeepsTheOtherSessions(t *testing.T) {
	f := newMissingDeviceFixture(t)
	log := captureLog(t)
	count := func() (defaults, red int) {
		for _, session := range (&pluginService{state: f.state}).Snapshot() {
			if session.VRF == "red" {
				red++
			} else {
				defaults++
			}
		}
		return defaults, red
	}

	f.apply(t, twoInstanceSessions)
	if defaults, red := count(); defaults != 3 || red != 0 {
		t.Fatalf("with no device: %d default sessions and %d of red, want 3 and 0", defaults, red)
	}
	for _, want := range []string{"level=WARN", "code=" + instanceLoopCode, "peer=192.0.2.7", "network-instance=red"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log does not hold %q: %s", want, log)
		}
	}

	f.indexes["red"] = 11
	if err := f.look(); err != nil {
		t.Fatalf("look after the device appeared: %v", err)
	}
	if defaults, red := count(); defaults != 3 || red != 1 {
		t.Errorf("with the device: %d default sessions and %d of red, want 3 and 1", defaults, red)
	}
}

// VALIDATES: AC-103: with no event bus, a commit whose VRF device does not exist opens every
// session of the default instance and keeps the one of red. The look after the device appears
// opens it, on the clock alone.
// PREVENTS: a commit that fails in a process of its own, and a session closed for good.
// MUTATION: return err in place of the awaitInstanceDevice branch of applyPinned (the commit
// fails), or drop the followInstances call of startReopener (no look comes).
func TestMissingInstanceDeviceWaitsWithNoEventBus(t *testing.T) {
	f := newMissingDeviceFixture(t)
	want := func(when string, defaults, red int) {
		t.Helper()
		open := map[string]int{}
		for _, session := range (&pluginService{state: f.state}).Snapshot() {
			open[session.VRF]++
		}
		if open[api.DefaultVRF] != defaults || open["red"] != red {
			t.Fatalf("%s: open sessions = %v, want %d default and %d of red", when, open, defaults, red)
		}
	}

	f.apply(t, twoInstanceSessions)
	want("after the commit", 3, 0)
	clk := newStepClock()
	stop := f.state.startReopener(nil, clk)
	defer stop()
	clk.awaitLook(t)
	want("after a look with no device", 3, 0)

	f.indexes["red"] = 11
	clk.tick(t)
	want("after a look with the device", 3, 1)
}

// VALIDATES: AC-103: BFD in a process of its own opens the loops of two named instances again
// when their devices are made again, as the daemon does, and no line says that it cannot. A
// loop of the default instance is not followed.
// PREVENTS: sessions that stay down after a device was made again, until Ze restarts.
// MUTATION: drop the followInstances call of startReopener (both processes), give the follower
// no Bus (daemon), or drop the DeleteFunc of instanceLoopKeys (default instance).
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
			f.indexes = map[string]int{"blue": 3, "green": 4}
			f.apply(t, twoNamedInstances)
			// Each look reads the links once, and each loop it opens reads them again.
			reads := make(chan struct{}, 64)
			f.state.linkIndexes = func() (map[string]int, error) {
				indexes := f.indexes
				reads <- struct{}{}
				return indexes, nil
			}

			clk := newStepClock()
			var stop, look func()
			if daemon {
				bus := &createdBus{}
				stop = f.state.startReopener(bus, clk)
				look = func() { bus.handler(`{"name":"blue","unit":0,"type":"vrf","index":13,"mtu":65575}`) }
				awaitLook(t, reads, "the look at the start")
			} else {
				stop = f.state.startReopener(nil, clk)
				look = func() { clk.tick(t) }
				clk.awaitLook(t)
				awaitLook(t, reads, "the look at the start")
			}

			f.indexes = map[string]int{"blue": 13, "green": 14}
			look()
			for _, what := range []string{"the next look", "the first loop", "the second loop"} {
				awaitLook(t, reads, what)
			}
			// The last read is made under the guard, so stop waits for the loop it is for.
			stop()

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
		// The loop of red has no session left. A look that finds its device made again drops it.
		f.indexes["red"] = 9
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
