// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance

package bfd

import (
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/clock"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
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
	// far is the other end of the last transport that was built for each loop.
	far map[loopKey]*transport.Loopback
}

// newInstanceFixture applies one multi-hop session in the instance red.
func newInstanceFixture(t *testing.T, sessionBody string) *instanceFixture {
	t.Helper()
	f := &instanceFixture{state: newRuntimeState(), indexes: map[string]int{"red": 7}, far: map[loopKey]*transport.Loopback{}}
	f.state.linkIndexes = func() (map[string]int, error) { return f.indexes, nil }
	f.state.newSockets = func(key loopKey, _ string, _ bool) (control, echo transport.Transport) {
		f.opened++
		near, far := transport.Pair(key.mode, netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.7"))
		f.far[key] = far
		if f.refuse {
			return refusedTransport{near}, nil
		}
		return near, nil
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

// look gives each loop that is bound to a device the index of that device, as a look of
// the follower does.
func (f *instanceFixture) look() error {
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	indexes, err := f.state.linkIndexes()
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range f.state.boundLoopKeys() {
		errs = append(errs, f.state.openOnDevice(key, indexes[f.state.loopDevices[key]]))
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

// VALIDATES: AC-22, and spec-vrf-4d AC-8: the VRF device of red is made again with another index,
// and the pinned session runs on new sockets, on the same loop, under the same key and
// discriminator, with no commit. The next commit finds that session and opens no other.
// PREVENTS: a session that stays down until ze restarts, because its socket is
// bound to a device that is gone, and a peer that sees another discriminator.
// MUTATION: drop the openSockets call from openOnDevice (one opening), or call dropInstanceLoop
// for the closeSockets call in it (the loop is another one, or none).
func TestInstanceLoopReopensOnANewDevice(t *testing.T) {
	f := newInstanceFixture(t, "")
	old := f.state.loops[redLoop]
	before := f.onlySession(t)

	f.indexes["red"] = 9
	if err := f.look(); err != nil {
		t.Fatalf("look: %v", err)
	}
	if f.state.loops[redLoop] != old {
		t.Fatal("the loop is another one: its sessions and their clients did not stay")
	}
	after := f.onlySession(t)
	if after.Peer != before.Peer || after.VRF != "red" {
		t.Errorf("session after = %s in %s, want %s in red", after.Peer, after.VRF, before.Peer)
	}
	if after.LocalDiscr != before.LocalDiscr {
		t.Errorf("local discriminator = %d, want %d as before", after.LocalDiscr, before.LocalDiscr)
	}
	if got := f.state.loopDevices[redLoop]; got != "red" {
		t.Errorf("bound device = %q, want red", got)
	}
	if got := f.state.loopIndexes[redLoop]; got != 9 {
		t.Errorf("the sockets are on index %d, want 9", got)
	}

	f.apply(t, `{"bfd":{"enabled":"true","multi-hop-session":{"192.0.2.7":{"local":"192.0.2.1","network-instance":"red"}}}}`)
	if got := f.onlySession(t); got.Refcount != 1 {
		t.Errorf("refcount after a commit = %d, want 1", got.Refcount)
	}
	if f.opened != 2 {
		t.Errorf("sockets opened %d times, want 2: the first and the ones on the new device", f.opened)
	}
}

// VALIDATES: a look that finds the same device leaves the sockets alone, one that finds no
// device opens none and keeps the loop, and the sockets of the default instance are never
// opened again.
// PREVENTS: a BFD session that flaps, and takes BGP with it, each time some
// other VRF device is made.
// MUTATION: drop the index comparison or the `index == 0` branch of openOnDevice (sockets of red
// are opened), or the comparison with the empty device in boundLoopKeys (the sockets of the
// default instance are closed).
func TestInstanceLoopStaysWhileItsDeviceDoes(t *testing.T) {
	f := newInstanceFixture(t, "")
	defaultLoop := loopKey{vrf: api.DefaultVRF, mode: api.MultiHop}
	f.apply(t, twoInstanceSessions)
	red, def := f.state.loops[redLoop], f.state.loops[defaultLoop]
	opened := f.opened

	// The order counts: after "device gone" the sockets of red are closed.
	for _, step := range []struct {
		name    string
		indexes map[string]int
	}{
		{"same device", map[string]int{"red": 7, "default": 3}},
		{"other device", map[string]int{"red": 7, "blue": 12, "default": 4}},
		{"device gone", map[string]int{"default": 5}},
	} {
		f.indexes = step.indexes
		if err := f.look(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if f.state.loops[redLoop] != red {
			t.Errorf("%s: the loop of red is another one", step.name)
		}
		if f.state.loops[defaultLoop] != def {
			t.Errorf("%s: the loop of the default instance is another one", step.name)
		}
		if f.opened != opened {
			t.Errorf("%s: sockets were opened %d times more, want none", step.name, f.opened-opened)
		}
		// The other end can send only while the socket of the loop is open.
		if err := f.far[defaultLoop].Send(transport.Outbound{}); err != nil {
			t.Errorf("%s: the socket of the default instance is closed: %v", step.name, err)
		}
	}
}

// VALIDATES: a session the operator shut down is still shut down on its new
// sockets.
// PREVENTS: a session that comes up against the config when a device returns.
// MUTATION: call dropInstanceLoop for the closeSockets call of openOnDevice.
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
		t.Errorf("state on the new sockets = %s, want %s", got, want)
	}
}

// VALIDATES: sockets that cannot be opened are reported, and the next look opens
// them, although the device has the same index.
// PREVENTS: a session lost for good by one failed bind.
// MUTATION: set r.loopIndexes[key] = index before the openSockets call of openOnDevice, and
// the second look opens nothing.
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
	if f.opened != 3 {
		t.Errorf("sockets opened %d times, want 3: the first, the refused and the last", f.opened)
	}
}

// VALIDATES: a loop whose sessions left the config is stopped and forgotten at the next look,
// and no socket is opened for it.
// PREVENTS: a socket kept for an instance nobody uses.
// MUTATION: drop the HasSessions branch of openOnDevice.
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
		t.Errorf("sockets opened %d times, want 1", f.opened)
	}
}

// linkBus is an event bus that hands the test the handler of each subscription the
// worker makes, by event type of the interface namespace.
type linkBus struct {
	handlers map[string]func(any)
	ended    int
}

func newLinkBus() *linkBus { return &linkBus{handlers: map[string]func(any){}} }

func (b *linkBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *linkBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if namespace == ifaceevents.Namespace {
		b.handlers[eventType] = handler
	}
	return func() { b.ended++ }
}

// publish gives payload to the subscriber of eventType, which MUST exist.
func (b *linkBus) publish(t *testing.T, eventType, payload string) {
	t.Helper()
	handler, subscribed := b.handlers[eventType]
	if !subscribed {
		t.Fatalf("nothing is subscribed to the interface event %q", eventType)
	}
	handler(payload)
}

// VALIDATES: AC-22, and spec-vrf-4d AC-7: the worker looks once at the start, and again after
// the "created" and the "down" event of a VRF device. It ends when it is stopped.
// PREVENTS: a worker that nothing wakes.
// MUTATION: give the follower no Bus in startReopener, or drop its followDevices
// call.
func TestVRFDeviceEventWakesTheReopener(t *testing.T) {
	f := newInstanceFixture(t, "")
	looks := make(chan struct{}, 8)
	f.state.linkIndexes = func() (map[string]int, error) {
		looks <- struct{}{}
		return f.indexes, nil
	}
	bus := newLinkBus()
	stop := f.state.startReopener(bus, clock.RealClock{})
	awaitLook(t, looks, "the look at the start")

	for _, event := range []string{ifaceevents.EventCreated, ifaceevents.EventDown} {
		bus.publish(t, event, `{"name":"red","unit":0,"type":"vrf","index":9,"mtu":65575}`)
		awaitLook(t, looks, "the look after the VRF device was "+event)
	}
	stop()

	if bus.ended != len(bus.handlers) {
		t.Errorf("%d of %d subscriptions ended with the worker", bus.ended, len(bus.handlers))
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

// VALIDATES: spec-vpp-failure-lifecycle Phase 6a (AC-39) -- a default-VRF
// single-hop loop bound to a recreated VPP TAP device (ifindex 10 -> 42 via
// linkIndexes and interface/down + interface/created events on the EventBus)
// closes its stale sockets, opens new sockets on the new device index, and
// preserves the loop, local discriminator, session identity, and client
// subscription.
// PREVENTS: bound single-hop BFD sockets remaining pinned to a vanished VPP
// TAP ifindex after a form-2 VPP restart.
func TestBoundLoopReopensOnRecreatedDevice(t *testing.T) {
	f := newDefaultFixture(t, map[string]int{"tap-eth0": 10})
	looks := make(chan struct{}, 8)
	f.state.linkIndexes = func() (map[string]int, error) {
		indexes := f.indexes
		looks <- struct{}{}
		return indexes, nil
	}

	f.apply(t, `{"bfd":{"enabled":"true","single-hop-session":{"192.0.2.7":{"local":"192.0.2.1","interface":"tap-eth0"}}}}`)
	svc := &pluginService{state: f.state}
	req := api.SessionRequest{
		Peer: netip.MustParseAddr("192.0.2.7"), Local: netip.MustParseAddr("192.0.2.1"),
		Interface: "tap-eth0", VRF: api.DefaultVRF, Mode: api.SingleHop,
		DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
	}
	handle, err := svc.EnsureSession(req)
	require.NoError(t, err)
	changes := handle.Subscribe()

	bus := newTestEventBus()
	stop := f.state.startReopener(bus, clock.RealClock{})
	defer stop()
	awaitLook(t, looks, "the look at start")

	startPeer := func() *engine.Loop {
		runtimeStateGuard.Lock()
		far := f.far[defaultLoop]
		runtimeStateGuard.Unlock()
		peerLoop := engine.NewLoop(far, clock.RealClock{})
		require.NoError(t, peerLoop.Start())
		t.Cleanup(func() { _ = peerLoop.Stop() })
		peerReq := req
		peerReq.Peer, peerReq.Local = peerReq.Local, peerReq.Peer
		_, ensureErr := peerLoop.EnsureSession(peerReq)
		require.NoError(t, ensureErr)
		return peerLoop
	}

	firstPeer := startPeer()
	awaitChange(t, changes, packet.StateUp)
	before := f.onlySession(t)
	runtimeStateGuard.Lock()
	oldLoop := f.state.loops[defaultLoop]
	startIdx := f.state.loopIndexes[defaultLoop]
	runtimeStateGuard.Unlock()
	require.Equal(t, 10, startIdx)
	require.Len(t, f.sockets(), 1)
	requireOpen(t, f.sockets()[0], true)

	// Recreate the VPP TAP device: first deleted (down), then created at index 42.
	require.NoError(t, firstPeer.Stop())
	f.indexes = map[string]int{}
	_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventDown, `{"name":"tap-eth0","unit":0,"type":"tap","index":10,"mtu":1500}`)
	require.NoError(t, err)
	awaitLook(t, looks, "the look after interface/down")
	require.Eventually(t, func() bool {
		runtimeStateGuard.Lock()
		idx := f.state.loopIndexes[defaultLoop]
		runtimeStateGuard.Unlock()
		return idx == 0
	}, 10*time.Second, time.Millisecond, "loop index did not clear after interface/down")
	requireOpen(t, f.sockets()[0], false)
	awaitChange(t, changes, packet.StateDown)

	f.indexes = map[string]int{"tap-eth0": 42}
	_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventCreated, `{"name":"tap-eth0","unit":0,"type":"tap","index":42,"mtu":1500}`)
	require.NoError(t, err)
	awaitLook(t, looks, "the look after interface/created")
	require.Eventually(t, func() bool {
		runtimeStateGuard.Lock()
		idx := f.state.loopIndexes[defaultLoop]
		runtimeStateGuard.Unlock()
		return idx == 42
	}, 10*time.Second, time.Millisecond, "loop index did not reopen after interface/created")

	pairs := f.sockets()
	require.Len(t, pairs, 2)
	require.Equal(t, "tap-eth0", pairs[1].device)
	requireOpen(t, pairs[1], true)
	runtimeStateGuard.Lock()
	gotIdx := f.state.loopIndexes[defaultLoop]
	gotLoop := f.state.loops[defaultLoop]
	runtimeStateGuard.Unlock()
	require.Equal(t, 42, gotIdx)
	require.Same(t, oldLoop, gotLoop, "loop must survive device recreation")

	startPeer()
	awaitChange(t, changes, packet.StateUp)
	after := f.onlySession(t)
	require.Equal(t, before.LocalDiscr, after.LocalDiscr)
	require.Equal(t, before.Refcount, after.Refcount)
}

// VALIDATES: spec-vpp-failure-lifecycle Phase 8B (AC-38) -- when VPP restarts
// (vpp/reconnected) and recreates a TAP control device (ifindex 10 -> 42)
// without emitting EventBus interface/down or interface/created, BFD still
// reopens its bound sockets via vpp/reconnected + iface.Subscribe(LinkUp)
// and recovers the session to Up.
func TestBoundLoopReopensOnVPPReconnectedAndLinkUpWithoutDownOrCreated(t *testing.T) {
	f := newDefaultFixture(t, map[string]int{"port0": 10})
	looks := make(chan struct{}, 16)
	f.state.linkIndexes = func() (map[string]int, error) {
		indexes := f.indexes
		looks <- struct{}{}
		return indexes, nil
	}
	linkCh := make(chan ifcomp.LinkEvent, 4)
	var closeSub sync.Once
	f.state.subscribeLink = func(name string) (<-chan ifcomp.LinkEvent, func()) {
		require.Equal(t, "port0", name)
		return linkCh, func() { closeSub.Do(func() { close(linkCh) }) }
	}
	f.state.isVPPBacked = func(api.Key) bool { return true }

	f.apply(t, `{"bfd":{"enabled":"true","single-hop-session":{"192.0.2.7":{"local":"192.0.2.1","interface":"port0"}}}}`)
	svc := &pluginService{state: f.state}
	req := api.SessionRequest{
		Peer: netip.MustParseAddr("192.0.2.7"), Local: netip.MustParseAddr("192.0.2.1"),
		Interface: "port0", VRF: api.DefaultVRF, Mode: api.SingleHop,
		DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
	}
	handle, err := svc.EnsureSession(req)
	require.NoError(t, err)
	changes := handle.Subscribe()

	bus := newTestEventBus()
	stopReopener := f.state.startReopener(bus, clock.RealClock{})
	defer stopReopener()
	stopWatcher := f.state.startVPPWatcher(bus)
	defer stopWatcher()
	awaitLook(t, looks, "initial look at start")

	startPeer := func() *engine.Loop {
		runtimeStateGuard.Lock()
		far := f.far[defaultLoop]
		runtimeStateGuard.Unlock()
		peerLoop := engine.NewLoop(far, clock.RealClock{})
		require.NoError(t, peerLoop.Start())
		t.Cleanup(func() { _ = peerLoop.Stop() })
		peerReq := req
		peerReq.Peer, peerReq.Local = peerReq.Local, peerReq.Peer
		_, ensureErr := peerLoop.EnsureSession(peerReq)
		require.NoError(t, ensureErr)
		return peerLoop
	}

	firstPeer := startPeer()
	awaitChange(t, changes, packet.StateUp)
	before := f.onlySession(t)
	require.NoError(t, firstPeer.Stop())

	// Simulate VPP restart recreating TAP port0 (10 -> 42) with ZERO EventBus interface/down|created.
	f.indexes = map[string]int{"port0": 42}
	_, err = bus.Emit(vppevents.Namespace, vppevents.EventReconnected, `{}`)
	require.NoError(t, err)
	linkCh <- ifcomp.LinkEvent{Kind: ifcomp.LinkUp, Name: "port0"}

	require.Eventually(t, func() bool {
		runtimeStateGuard.Lock()
		idx := f.state.loopIndexes[defaultLoop]
		runtimeStateGuard.Unlock()
		return idx == 42
	}, 10*time.Second, time.Millisecond, "loop index did not reopen to 42 on vpp/reconnected + LinkUp")

	startPeer()
	awaitChange(t, changes, packet.StateUp)
	after := f.onlySession(t)
	require.Equal(t, before.LocalDiscr, after.LocalDiscr)
}
