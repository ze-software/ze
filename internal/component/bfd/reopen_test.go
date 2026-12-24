// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance

package bfd

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// redLoop is the loop every session of these tests runs on.
var redLoop = loopKey{vrf: "red", mode: api.MultiHop}

// errNoSuchDevice is what the fixture's transport answers while it refuses.
var errNoSuchDevice = errors.New("no such device")

// refusedTransport is a transport whose socket cannot be opened.
type refusedTransport struct{ *transport.Loopback }

func (refusedTransport) Start() error { return errNoSuchDevice }

// instanceFixture is a runtime whose loops open no socket and whose VRF device
// is a number the test changes. The guard protects all of it.
type instanceFixture struct {
	state   *runtimeState
	indexes map[string]int
	refuse  bool
	opened  int
}

// newInstanceFixture applies one multi-hop session in the instance red.
func newInstanceFixture(t *testing.T, sessionBody string) *instanceFixture {
	t.Helper()
	f := &instanceFixture{state: newRuntimeState(), indexes: map[string]int{"red": 7}}
	f.state.linkIndexes = func() (map[string]int, error) { return f.indexes, nil }
	f.state.newLoop = func(key loopKey, _ string, _ bool) *engine.Loop {
		f.opened++
		near, _ := transport.Pair(key.mode, netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.7"))
		if f.refuse {
			return engine.NewLoop(refusedTransport{near}, clock.RealClock{})
		}
		return engine.NewLoop(near, clock.RealClock{})
	}
	t.Cleanup(func() {
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		f.state.stopAll()
	})
	f.apply(t, `{"bfd":{"enabled":"true","multi-hop-session":{"192.0.2.7":{`+
		`"local":"192.0.2.1","network-instance":"red"`+sessionBody+`}}}}`)
	return f
}

// apply commits section as the plugin does.
func (f *instanceFixture) apply(t *testing.T, section string) {
	t.Helper()
	cfg, err := parseSections([]sdk.ConfigSection{{Root: configRoot, Data: section}})
	if err != nil {
		t.Fatalf("parseSections: %v", err)
	}
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	if err := f.state.applyConfig(cfg); err != nil {
		t.Fatalf("applyConfig: %v", err)
	}
}

// look gives each loop of a named instance the index of its device, as a look of the
// follower does.
func (f *instanceFixture) look() error {
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	indexes, err := f.state.linkIndexes()
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range f.state.instanceLoopKeys() {
		errs = append(errs, f.state.openOnDevice(key, indexes[key.vrf]))
	}
	return errors.Join(errs...)
}

// stepClock is a clock whose waits end only when the test ends them. It is for a
// follower with no event bus, which asks for one wait after each look.
type stepClock struct {
	clock.RealClock
	waits   chan chan time.Time
	current chan time.Time
}

func newStepClock() *stepClock { return &stepClock{waits: make(chan chan time.Time, 64)} }

func (c *stepClock) After(time.Duration) <-chan time.Time {
	fire := make(chan time.Time, 1)
	c.waits <- fire
	return fire
}

// awaitLook waits for the end of a look.
func (c *stepClock) awaitLook(t *testing.T) {
	t.Helper()
	select {
	case c.current = <-c.waits:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the end of a look")
	}
}

// tick ends the wait after the last look, and waits for the end of the next one.
func (c *stepClock) tick(t *testing.T) {
	t.Helper()
	c.current <- time.Time{}
	c.awaitLook(t)
}

// onlySession answers the one session `show bfd` prints.
func (f *instanceFixture) onlySession(t *testing.T) api.SessionState {
	t.Helper()
	sessions := (&pluginService{state: f.state}).Snapshot()
	if len(sessions) != 1 {
		t.Fatalf("show bfd holds %d sessions, want 1: %+v", len(sessions), sessions)
	}
	return sessions[0]
}

// VALIDATES: AC-22: the VRF device of red is made again with another index, and
// the pinned session runs on a new loop, under the same key, with no commit.
// The next commit finds that session and opens no other.
// PREVENTS: a session that stays down until ze restarts, because its socket is
// bound to a device that is gone.
// MUTATION: drop the r.reopenLoop call from openOnDevice, and the old
// loop stays.
func TestInstanceLoopReopensOnANewDevice(t *testing.T) {
	f := newInstanceFixture(t, "")
	old := f.state.loops[redLoop]
	before := f.onlySession(t)

	f.indexes["red"] = 9
	if err := f.look(); err != nil {
		t.Fatalf("look: %v", err)
	}
	if f.state.loops[redLoop] == old {
		t.Fatal("the loop is still the one bound to the device that is gone")
	}
	after := f.onlySession(t)
	if after.Peer != before.Peer || after.VRF != "red" {
		t.Errorf("session after = %s in %s, want %s in red", after.Peer, after.VRF, before.Peer)
	}
	if got := f.state.loopDevices[redLoop]; got != "red" {
		t.Errorf("bound device = %q, want red", got)
	}

	f.apply(t, `{"bfd":{"enabled":"true","multi-hop-session":{"192.0.2.7":{"local":"192.0.2.1","network-instance":"red"}}}}`)
	if got := f.onlySession(t); got.Refcount != 1 {
		t.Errorf("refcount after a commit = %d, want 1", got.Refcount)
	}
	if f.opened != 2 {
		t.Errorf("%d loops opened, want 2: the first and the one on the new device", f.opened)
	}
}

// VALIDATES: a look that finds the same device, or no device, leaves the loop
// and its sessions alone, and a loop of the default instance is never opened
// again.
// PREVENTS: a BFD session that flaps, and takes BGP with it, each time some
// other VRF device is made.
// MUTATION: drop the index comparison, the `index == 0` guard or the DeleteFunc on
// api.DefaultVRF, and one case opens a loop.
func TestInstanceLoopStaysWhileItsDeviceDoes(t *testing.T) {
	f := newInstanceFixture(t, "")
	defaultLoop := loopKey{vrf: api.DefaultVRF, mode: api.MultiHop}
	runtimeStateGuard.Lock()
	_, err := f.state.loopFor(defaultLoop, "")
	runtimeStateGuard.Unlock()
	if err != nil {
		t.Fatalf("loopFor default: %v", err)
	}
	red, def := f.state.loops[redLoop], f.state.loops[defaultLoop]

	for name, indexes := range map[string]map[string]int{
		"same device":  {"red": 7, "default": 3},
		"other device": {"red": 7, "blue": 12, "default": 4},
		"device gone":  {"default": 5},
	} {
		f.indexes = indexes
		if err := f.look(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if f.state.loops[redLoop] != red {
			t.Errorf("%s: the loop of red was opened again", name)
		}
		if f.state.loops[defaultLoop] != def {
			t.Errorf("%s: the loop of the default instance was opened again", name)
		}
	}
}

// VALIDATES: a session the operator shut down is still shut down on its new
// loop.
// PREVENTS: a session that comes up against the config when a device returns.
// MUTATION: drop the stored.shutdown branch of restorePinned.
func TestReopenedSessionStaysShutDown(t *testing.T) {
	f := newInstanceFixture(t, `,"shutdown":"true"`)
	want := packet.StateAdminDown.String()
	if got := f.onlySession(t).State; got != want {
		t.Fatalf("setup: state = %s, want %s", got, want)
	}
	f.indexes["red"] = 9
	if err := f.look(); err != nil {
		t.Fatalf("look: %v", err)
	}
	if got := f.onlySession(t).State; got != want {
		t.Errorf("state on the new loop = %s, want %s", got, want)
	}
}

// VALIDATES: a loop that cannot be opened is reported, and the next look opens
// it with its session, although no loop is left to compare.
// PREVENTS: a session lost for good by one failed bind.
// MUTATION: drop the pinnedRequests loop from instanceLoopKeys, and the second
// look finds nothing to open.
func TestFailedReopenIsTriedAgain(t *testing.T) {
	f := newInstanceFixture(t, "")
	f.indexes["red"] = 9
	f.refuse = true
	if err := f.look(); !errors.Is(err, errNoSuchDevice) {
		t.Fatalf("look = %v, want %v", err, errNoSuchDevice)
	}
	f.refuse = false
	if err := f.look(); err != nil {
		t.Fatalf("second look: %v", err)
	}
	f.onlySession(t)
}

// VALIDATES: a loop whose sessions left the config is stopped and forgotten
// when a device of that name returns, and none is opened for it.
// PREVENTS: a socket kept for an instance nobody uses.
// MUTATION: drop the len(sessions) == 0 return of reopenLoop.
func TestLoopWithoutSessionsIsDropped(t *testing.T) {
	f := newInstanceFixture(t, "")
	f.apply(t, `{"bfd":{"enabled":"true"}}`)
	f.indexes["red"] = 9
	if err := f.look(); err != nil {
		t.Fatalf("look: %v", err)
	}
	if _, open := f.state.loops[redLoop]; open {
		t.Error("the loop of red is still open with no session")
	}
	if f.opened != 1 {
		t.Errorf("%d loops opened, want 1", f.opened)
	}
}

// createdBus is an event bus that hands the test the handler of the one
// subscription the worker makes.
type createdBus struct {
	topic   string
	handler func(any)
	ended   bool
}

func (b *createdBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *createdBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	b.topic = namespace + "/" + eventType
	b.handler = handler
	return func() { b.ended = true }
}

// VALIDATES: AC-22: the worker looks once at the start, and again after the
// "created" event of a VRF device. It ends when it is stopped.
// PREVENTS: a worker that nothing wakes.
// MUTATION: give the follower no Bus in startReopener, or drop its followInstances
// call.
func TestVRFDeviceEventWakesTheReopener(t *testing.T) {
	f := newInstanceFixture(t, "")
	looks := make(chan struct{}, 8)
	f.state.linkIndexes = func() (map[string]int, error) {
		looks <- struct{}{}
		return f.indexes, nil
	}
	bus := &createdBus{}
	stop := f.state.startReopener(bus, clock.RealClock{})
	awaitLook(t, looks, "the look at the start")

	if want := ifaceevents.Namespace + "/" + ifaceevents.EventCreated; bus.topic != want {
		t.Fatalf("subscribed to %q, want %q", bus.topic, want)
	}
	bus.handler(`{"name":"red","unit":0,"type":"vrf","index":9,"mtu":65575}`)
	awaitLook(t, looks, "the look after the VRF device was made")
	stop()

	if !bus.ended {
		t.Error("the subscription outlives the worker")
	}
}

// awaitLook waits until the worker read the links of the host.
func awaitLook(t *testing.T, looks <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-looks:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}
