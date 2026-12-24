// Design: docs/architecture/bfd.md -- a loop follows the device its sockets are bound to
// Related: reopen.go -- openOnDevice and boundLoopKeys under test
// Related: reopen_test.go -- instanceFixture

package bfd

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// defaultLoop is the single-hop loop of the default instance, the one that an interface can bind.
var defaultLoop = loopKey{vrf: api.DefaultVRF, mode: api.SingleHop}

// defaultSubject is the subject of the reports about defaultLoop.
const defaultSubject = "network instance default single-hop"

const (
	// eth0Session has one single-hop session, which names eth0.
	eth0Session = `{"bfd":{"enabled":"true","single-hop-session":{"192.0.2.7":{"local":"192.0.2.1","interface":"eth0"}}}}`
	// eth1Session is the same session on eth1.
	eth1Session = `{"bfd":{"enabled":"true","single-hop-session":{"192.0.2.7":{"local":"192.0.2.1","interface":"eth1"}}}}`
	// noSessions has BFD enabled and no session.
	noSessions = `{"bfd":{"enabled":"true"}}`
)

// openedSockets is one pair of sockets that a loop asked for.
type openedSockets struct {
	device        string
	control, echo *transport.Loopback
}

// defaultFixture is an instanceFixture that keeps each pair of sockets, with an Echo one as a
// single-hop loop has it. The guard protects pairs.
type defaultFixture struct {
	*instanceFixture
	pairs []openedSockets
}

// newDefaultFixture is a runtime with no loop, on a host with the links of indexes.
func newDefaultFixture(t *testing.T, indexes map[string]int) *defaultFixture {
	t.Helper()
	f := &defaultFixture{instanceFixture: &instanceFixture{
		state: newRuntimeState(), indexes: indexes, far: map[loopKey]*transport.Loopback{},
	}}
	f.state.linkIndexes = func() (map[string]int, error) { return f.indexes, nil }
	f.state.newSockets = func(key loopKey, device string, _ bool) (control, echo transport.Transport) {
		local, peer := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.7")
		near, far := transport.Pair(key.mode, local, peer)
		nearEcho, _ := transport.Pair(key.mode, local, peer)
		f.far[key] = far
		f.pairs = append(f.pairs, openedSockets{device: device, control: near, echo: nearEcho})
		if f.refuse {
			return refusedTransport{near}, nearEcho
		}
		return near, nearEcho
	}
	t.Cleanup(func() {
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		f.state.stopAll()
	})
	return f
}

// sockets answers each pair of sockets that was asked for.
func (f *defaultFixture) sockets() []openedSockets {
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	return append([]openedSockets(nil), f.pairs...)
}

// requireOpen fails the test unless both sockets of pair are open, or both are closed.
func requireOpen(t *testing.T, pair openedSockets, open bool) {
	t.Helper()
	for name, socket := range map[string]*transport.Loopback{"control": pair.control, "echo": pair.echo} {
		err := socket.Send(transport.Outbound{})
		if open {
			require.NoError(t, err, "the %s socket on %s is closed", name, pair.device)
			continue
		}
		require.ErrorIs(t, err, transport.ErrLoopbackStopped, "the %s socket on %s is open", name, pair.device)
	}
}

// follow starts the follower on an event bus. tell publishes event for eth0 and waits until the
// worker read the links. stop waits for the end of the last look.
func (f *defaultFixture) follow(t *testing.T) (tell func(event string), stop func()) {
	t.Helper()
	reads := make(chan struct{}, 8)
	f.state.linkIndexes = func() (map[string]int, error) {
		indexes := f.indexes
		reads <- struct{}{}
		return indexes, nil
	}
	links := newLinkBus()
	stop = f.state.startReopener(links, newStepClock())
	awaitLook(t, reads, "the look at the start")
	return func(event string) {
		t.Helper()
		links.publish(t, event, `{"name":"eth0","unit":0,"type":"device","index":7,"mtu":1500}`)
		awaitLook(t, reads, "the look after eth0 was "+event)
	}, stop
}

// eth0Request is the request of a protocol client for the session of eth0Session.
func eth0Request() api.SessionRequest {
	return api.SessionRequest{
		Peer: netip.MustParseAddr("192.0.2.7"), Local: netip.MustParseAddr("192.0.2.1"),
		Interface: "eth0", VRF: api.DefaultVRF, Mode: api.SingleHop,
		DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
	}
}

// answer starts the other end of the session on the sockets that the loop has now.
func (f *defaultFixture) answer(t *testing.T) {
	t.Helper()
	runtimeStateGuard.Lock()
	far := f.far[defaultLoop]
	runtimeStateGuard.Unlock()
	end := engine.NewLoop(far, clock.RealClock{})
	require.NoError(t, end.Start())
	t.Cleanup(func() { require.NoError(t, end.Stop()) })
	request := eth0Request()
	request.Peer, request.Local = request.Local, request.Peer
	_, err := end.EnsureSession(request)
	require.NoError(t, err)
}

// VALIDATES: spec-vrf-4d AC-19. Each session of the default instance names eth0. eth0 is deleted:
// the "down" event closes the Control and the Echo socket, the session goes Down, and the warning
// names eth0. eth0 is made again with another index: the "created" event opens both sockets on it,
// and the same session is Up again, with its discriminator, its counters and its client.
// PREVENTS: sessions that are deaf until Ze restarts, because their socket is bound to an
// interface that is gone.
// MUTATION: compare key.vrf with api.DefaultVRF in boundLoopKeys in place of the device (nothing
// looks), register key.vrf in followDevices in place of the device (the event starts no look), or
// open the sockets on key.vrf in openOnDevice (the device of the second pair is "default").
func TestDefaultLoopFollowsItsInterface(t *testing.T) {
	f := newDefaultFixture(t, map[string]int{"eth0": 7})
	bus := f.report()
	f.apply(t, eth0Session)
	service := &pluginService{state: f.state}
	handle, err := service.EnsureSession(eth0Request())
	require.NoError(t, err)
	changes := handle.Subscribe()
	tell, stop := f.follow(t)
	defer stop()
	f.answer(t)
	awaitChange(t, changes, packet.StateUp)
	before := f.awaitState(t, packet.StateUp)
	require.Equal(t, 2, before.Refcount, "the client and the config share the session")
	require.Len(t, f.sockets(), 1)

	f.indexes = map[string]int{}
	tell(ifaceevents.EventDown)
	require.Eventually(t, func() bool {
		warnings, _ := bus.standing()
		return len(warnings) == 1
	}, 10*time.Second, time.Millisecond, "the deleted interface gave no warning")
	warnings, _ := bus.standing()
	warning := warnings[defaultSubject]
	require.Equal(t, instanceLoopCode, warning.code)
	require.Equal(t, instanceFix, warning.fix)
	require.Contains(t, warning.message, "interface eth0")
	require.NotContains(t, warning.message, "VRF", "eth0 is no VRF device")
	requireOpen(t, f.sockets()[0], false)
	awaitChange(t, changes, packet.StateDown)
	absent := f.awaitState(t, packet.StateDown)

	f.indexes = map[string]int{"eth0": 9}
	tell(ifaceevents.EventCreated)
	require.Eventually(t, func() bool {
		warnings, _ := bus.standing()
		return len(warnings) == 0
	}, 10*time.Second, time.Millisecond, "the warning stays on the new interface")
	pairs := f.sockets()
	require.Len(t, pairs, 2)
	require.Equal(t, "eth0", pairs[1].device)
	requireOpen(t, pairs[1], true)
	f.answer(t)
	awaitChange(t, changes, packet.StateUp)
	after := f.awaitState(t, packet.StateUp)
	require.Equal(t, before.LocalDiscr, after.LocalDiscr)
	require.Equal(t, before.CreatedAt, after.CreatedAt)
	require.Equal(t, before.Refcount, after.Refcount)
	require.Greater(t, after.RxPackets, absent.RxPackets)
	require.Greater(t, after.TxPackets, absent.TxPackets)
}

// VALIDATES: spec-vrf-4d AC-19: eth0 goes down and still exists, so it has the index it had. The
// "down" event starts a look, and the look replaces no socket and gives no warning.
// PREVENTS: sockets that are opened again each time a cable is pulled.
// MUTATION: drop the index comparison of openOnDevice.
func TestInterfaceThatGoesDownKeepsTheSockets(t *testing.T) {
	f := newDefaultFixture(t, map[string]int{"eth0": 7})
	bus := f.report()
	f.apply(t, eth0Session)
	tell, stop := f.follow(t)
	tell(ifaceevents.EventDown)
	stop()

	pairs := f.sockets()
	require.Len(t, pairs, 1)
	requireOpen(t, pairs[0], true)
	_, raises := bus.standing()
	require.Zero(t, raises)
}

// VALIDATES: spec-vrf-4d AC-19: a default loop that is bound to no interface keeps its sockets when
// the interfaces of its sessions are deleted, because they still receive. It is not followed.
// PREVENTS: sockets of every interface that are closed because one is gone.
// MUTATION: drop the comparison with the empty device in boundLoopKeys.
func TestUnboundDefaultLoopKeepsItsSockets(t *testing.T) {
	for name, section := range map[string]string{
		"no interface": `{"bfd":{"enabled":"true","single-hop-session":{"192.0.2.7":{"local":"192.0.2.1"}}}}`,
		"two interfaces": `{"bfd":{"enabled":"true","single-hop-session":{"192.0.2.7":{"local":"192.0.2.1","interface":"eth0"},` +
			`"198.51.100.7":{"local":"198.51.100.1","interface":"eth1"}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newDefaultFixture(t, map[string]int{"eth0": 7, "eth1": 8})
			bus := f.report()
			f.apply(t, section)
			stop := f.state.startReopener(newLinkBus(), newStepClock())
			defer stop()
			f.indexes = map[string]int{}
			require.NoError(t, f.look())

			pairs := f.sockets()
			require.Len(t, pairs, 1)
			require.Empty(t, pairs[0].device)
			requireOpen(t, pairs[0], true)
			_, raises := bus.standing()
			require.Zero(t, raises)
			runtimeStateGuard.Lock()
			defer runtimeStateGuard.Unlock()
			require.Empty(t, f.state.followed)
		})
	}
}

// VALIDATES: a later commit moves the session to eth1. The loop stays bound to eth0, as before,
// so it follows eth0: the warning names eth0 when it is gone, and the sockets come back on it.
// PREVENTS: a warning that names an interface the sockets are not on.
// MUTATION: write device into r.loopDevices in the branch of loopFor for a loop that runs.
func TestDefaultLoopFollowsTheInterfaceItWasMadeWith(t *testing.T) {
	f := newDefaultFixture(t, map[string]int{"eth0": 7, "eth1": 8})
	bus := f.report()
	f.apply(t, eth0Session)
	f.apply(t, eth1Session)

	f.indexes = map[string]int{"eth1": 8}
	require.NoError(t, f.look())
	warnings, _ := bus.standing()
	require.Contains(t, warnings[defaultSubject].message, "interface eth0")

	f.indexes = map[string]int{"eth0": 9, "eth1": 8}
	require.NoError(t, f.look())
	pairs := f.sockets()
	require.Len(t, pairs, 2)
	require.Equal(t, "eth0", pairs[1].device)
	warnings, _ = bus.standing()
	require.Empty(t, warnings)
}

// VALIDATES: eth0 does not exist when the commit comes. The kernel refuses the sockets, and the
// commit is refused with that, as before: only a named instance waits for its device. When eth0
// appears between the read of the links and the opening, the commit is accepted with no warning,
// and the next look puts the sockets on the index it finds.
// PREVENTS: a commit that starts to accept an interface that does not exist, and a warning about
// an interface that does.
// MUTATION: make waits `index == 0` in loopFor (the first case is accepted), or drop the condition
// before its write of r.loopIndexes (the second case warns).
func TestDefaultLoopWithNoInterfaceAtTheCommit(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		f := newDefaultFixture(t, map[string]int{})
		f.refuse = true
		cfg, err := parseSections([]sdk.ConfigSection{{Root: configRoot, Data: eth0Session}})
		require.NoError(t, err)
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		require.ErrorIs(t, f.state.applyConfig(cfg), errNoSuchDevice)
		require.Empty(t, f.state.loops)
	})
	t.Run("appears meanwhile", func(t *testing.T) {
		f := newDefaultFixture(t, map[string]int{})
		bus := f.report()
		f.apply(t, eth0Session)
		f.indexes = map[string]int{"eth0": 7}
		require.NoError(t, f.look())
		require.Len(t, f.sockets(), 2)
		require.NoError(t, f.look())
		require.Len(t, f.sockets(), 2, "the sockets are on index 7 already")
		_, raises := bus.standing()
		require.Zero(t, raises)
	})
}

// VALIDATES: a default loop with no session left stays, as before, and gives no warning while its
// interface is gone. Its sockets come back with the interface, for the next session.
// PREVENTS: a warning about an interface that nothing uses, and a loop that ends although AC-12 is
// about named instances.
// MUTATION: drop the comparison with api.DefaultVRF in openOnDevice (the loop ends), or the
// HasClients call of waitsForDevice (a warning).
func TestEmptyDefaultLoopStays(t *testing.T) {
	f := newDefaultFixture(t, map[string]int{"eth0": 7})
	bus := f.report()
	f.apply(t, eth0Session)
	loop := f.state.loops[defaultLoop]
	f.apply(t, noSessions)
	require.False(t, loop.HasSessions(), "setup: a session is left")

	f.indexes = map[string]int{}
	require.NoError(t, f.look())
	require.Same(t, loop, f.state.loops[defaultLoop])
	_, raises := bus.standing()
	require.Zero(t, raises)

	f.indexes = map[string]int{"eth0": 9}
	require.NoError(t, f.look())
	pairs := f.sockets()
	require.Len(t, pairs, 2)
	requireOpen(t, pairs[1], true)
}
