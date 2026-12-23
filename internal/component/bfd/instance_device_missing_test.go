// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance

package bfd

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// twoInstanceSessions holds three sessions of the default instance and one of red.
const twoInstanceSessions = `{"bfd":{"enabled":"true","multi-hop-session":{` +
	`"192.0.2.7":{"local":"192.0.2.1","vrf":"red"},` +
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
	f.state.followsDevices = true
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
	for _, want := range []string{"level=WARN", "code=" + instanceLoopCode, "peer=192.0.2.7", "vrf=red"} {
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

// VALIDATES: AC-22: in a process with no worker, a missing VRF device still fails the
// commit, because nothing would open the session later.
// PREVENTS: a commit that succeeds and leaves a session closed for good.
// MUTATION: drop the followsDevices condition of applyPinned.
func TestMissingInstanceDeviceFailsWithNoWorker(t *testing.T) {
	f := newMissingDeviceFixture(t)
	cfg, err := parseSections([]sdk.ConfigSection{{Root: configRoot, Data: twoInstanceSessions}})
	if err != nil {
		t.Fatalf("parseSections: %v", err)
	}
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	if err := f.state.applyConfig(cfg); !errors.Is(err, errNoInstanceDevice) {
		t.Errorf("applyConfig = %v, want %v", err, errNoInstanceDevice)
	}
}

// VALIDATES: AC-22: BFD in a process of its own warns once when it opens a loop of a
// named instance. It does not warn for the default instance, and the daemon, which
// follows the device, never does.
// PREVENTS: sessions that stay down after a device was made again, with nothing in the
// log to say why.
// MUTATION: drop the warnUnfollowed call from loopFor (own process), its followsDevices
// return (daemon), or its DefaultVRF return (default instance).
func TestOwnProcessWarnsThatItFollowsNoDevice(t *testing.T) {
	for name, tc := range map[string]struct {
		follows bool
		vrfs    []string
		want    int
	}{
		"own process":      {vrfs: []string{"blue", "green"}, want: 1},
		"daemon":           {follows: true, vrfs: []string{"blue"}},
		"default instance": {vrfs: []string{api.DefaultVRF}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newInstanceFixture(t, "")
			state := newRuntimeState()
			state.linkIndexes = func() (map[string]int, error) { return map[string]int{"blue": 3, "green": 4}, nil }
			state.newLoop = f.state.newLoop
			state.followsDevices = tc.follows
			log := captureLog(t)
			runtimeStateGuard.Lock()
			defer runtimeStateGuard.Unlock()
			defer state.stopAll()
			for _, vrf := range tc.vrfs {
				if _, err := state.loopFor(loopKey{vrf: vrf, mode: api.MultiHop}, vrf); err != nil {
					t.Fatalf("loopFor %s: %v", vrf, err)
				}
			}
			if got := strings.Count(log.String(), "cannot follow the VRF device"); got != tc.want {
				t.Errorf("%d warnings, want %d: %s", got, tc.want, log)
			}
		})
	}
}
