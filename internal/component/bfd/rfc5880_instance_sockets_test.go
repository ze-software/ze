// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: reopen.go -- openOnDevice under test
// Related: reopen_test.go -- instanceFixture

package bfd

import (
	"errors"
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
)

// redRequest is the request of a protocol client in red, for the session of redSession.
func redRequest() api.SessionRequest {
	return api.SessionRequest{
		Peer: netip.MustParseAddr("192.0.2.7"), Local: netip.MustParseAddr("192.0.2.1"),
		VRF: "red", Mode: api.MultiHop,
		DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
	}
}

// answer starts the other end of the session on the sockets that red has now. The function it
// answers makes that end silent, as the end of the test does.
func (f *instanceFixture) answer(t *testing.T) (silence func()) {
	t.Helper()
	runtimeStateGuard.Lock()
	far := f.far[redLoop]
	runtimeStateGuard.Unlock()
	end := engine.NewLoop(far, clock.RealClock{})
	require.NoError(t, end.Start())
	silence = func() { require.NoError(t, end.Stop()) }
	t.Cleanup(silence)
	request := redRequest()
	request.Peer, request.Local = request.Local, request.Peer
	_, err := end.EnsureSession(request)
	require.NoError(t, err)
	return silence
}

// awaitState waits until the one session of `show bfd` is in state, and answers it.
func (f *instanceFixture) awaitState(t *testing.T, state packet.State) api.SessionState {
	t.Helper()
	require.Eventually(t, func() bool {
		sessions := (&pluginService{state: f.state}).Snapshot()
		return len(sessions) == 1 && sessions[0].State == state.String()
	}, 20*time.Second, 5*time.Millisecond, "the session never reached %s", state)
	return f.onlySession(t)
}

// awaitChange reads the subscription of a client until it tells of state.
func awaitChange(t *testing.T, changes <-chan api.StateChange, state packet.State) {
	t.Helper()
	limit := time.After(20 * time.Second)
	for {
		select {
		case change, open := <-changes:
			if !open {
				t.Fatalf("the subscription of the client was closed before it told of %s", state)
			}
			if change.State == state {
				return
			}
		case <-limit:
			t.Fatalf("the client was never told of %s", state)
		}
	}
}

// RFC requirement: RFC5880-6.8.1-14 positive -- a session that is Up loses its sockets with the
// VRF device of its network instance. Its discriminator, its counters and its clients are kept,
// and it is Up again on the sockets of the next device.
//
// VALIDATES: spec-vrf-4d AC-7 and AC-8. A protocol client and the config share the session. The
// device is deleted: the session goes Down, stays in `show bfd`, and the warning names red. The
// device is made again with another index: the session goes Up with the discriminator it had, and
// the warning ends. The client is told of each step on the subscription it had from the start.
// PREVENTS: a client that keeps a dead handle, and with it a route that never comes back.
// MUTATION: call dropInstanceLoop for the closeSockets call of openOnDevice (the session is
// gone), or drop the openSockets call of openOnDevice (it never comes Up again).
func TestInstanceLoopKeepsItsClients(t *testing.T) {
	f := newInstanceFixture(t, "")
	bus := f.report()
	service := &pluginService{state: f.state}
	handle, err := service.EnsureSession(redRequest())
	require.NoError(t, err)
	changes := handle.Subscribe()
	f.answer(t)
	awaitChange(t, changes, packet.StateUp)
	before := f.awaitState(t, packet.StateUp)
	require.Equal(t, 2, before.Refcount, "the client and the config share the session")

	f.indexes = map[string]int{}
	require.NoError(t, f.look())
	warnings, _ := bus.standing()
	require.Contains(t, warnings, redSubject, "the warning comes with the look, not with the Detection Time")
	require.Equal(t, instanceFix, warnings[redSubject].fix)
	awaitChange(t, changes, packet.StateDown)
	absent := f.awaitState(t, packet.StateDown)
	require.Equal(t, before.LocalDiscr, absent.LocalDiscr)

	f.indexes = map[string]int{"red": 9}
	require.NoError(t, f.look())
	warnings, _ = bus.standing()
	require.Empty(t, warnings)
	reopened := f.onlySession(t)
	require.GreaterOrEqual(t, reopened.RxPackets, absent.RxPackets, "no packet is forgotten")
	require.GreaterOrEqual(t, reopened.TxPackets, absent.TxPackets, "no packet is forgotten")
	f.answer(t)
	awaitChange(t, changes, packet.StateUp)
	after := f.awaitState(t, packet.StateUp)
	require.Equal(t, before.LocalDiscr, after.LocalDiscr)
	require.Equal(t, before.CreatedAt, after.CreatedAt)
	require.Equal(t, before.Refcount, after.Refcount)
	require.Greater(t, after.RxPackets, before.RxPackets)
	require.Greater(t, after.TxPackets, before.TxPackets)
	require.NoError(t, service.ReleaseSession(handle))
	require.Equal(t, 1, f.onlySession(t).Refcount, "the handle of the client is still the one it holds")
}

// VALIDATES: spec-vrf-4d AC-7 and A-8: a protocol client asks for a session while the device of
// red does not exist. It gets a handle and a session in state Down, and the warning names red.
// The session goes Up on the same handle after the device is made.
// PREVENTS: a route or a peer with no liveness check for as long as Ze runs, because its one
// request came too early.
// MUTATION: make waits false in loopFor (sockets are opened with no device), or drop the
// settleWaitingInstances call of pluginService.EnsureSession (no warning).
func TestClientGetsSessionWithoutDevice(t *testing.T) {
	f := newMissingDeviceFixture(t)
	bus := f.report()
	service := &pluginService{state: f.state}
	handle, err := service.EnsureSession(redRequest())
	require.NoError(t, err)
	changes := handle.Subscribe()
	require.Equal(t, packet.StateDown.String(), f.onlySession(t).State)
	require.Zero(t, f.opened, "sockets opened with no device")
	warnings, _ := bus.standing()
	require.Contains(t, warnings, redSubject)

	f.indexes["red"] = 9
	require.NoError(t, f.look())
	f.answer(t)
	awaitChange(t, changes, packet.StateUp)
	warnings, _ = bus.standing()
	require.Empty(t, warnings)
}

// VALIDATES: spec-vrf-4d AC-10: the device of red is there again, and its sockets are refused. The
// sessions stay in state Down, the warning names the refusal and no warning says that the device
// is absent. The follower tries again on its clock, and the sockets are open after a try that
// succeeds. The first opening of a loop on a device that exists still refuses the request.
// PREVENTS: a session that is down for good after one refused bind, and a warning that sends the
// operator to look for a device that exists.
// MUTATION: drop the delete(r.loopIndexes, key) line of openOnDevice (the warning about the
// absent device stays), or answer nil in place of its error (no warning about the refusal).
func TestFailedReplacementIsTriedAgain(t *testing.T) {
	f := newMissingDeviceFixture(t)
	bus := f.report()
	f.apply(t, redSession)
	clk := newStepClock()
	stop := f.state.startReopener(nil, clk)
	defer stop()
	clk.awaitLook(t)
	warnings, _ := bus.standing()
	require.Contains(t, warnings, redSubject, "setup: the device does not exist")

	f.indexes["red"] = 9
	f.refuse = true
	for try := range 2 {
		clk.tick(t)
		warnings, _ = bus.standing()
		require.NotContains(t, warnings, redSubject, "try %d: the device exists", try)
		require.Contains(t, warnings[lookSubject].message, errNoSuchDevice.Error(), "try %d", try)
		require.Equal(t, packet.StateDown.String(), f.onlySession(t).State)
		require.Equal(t, try+1, f.opened)
	}

	f.refuse = false
	clk.tick(t)
	require.Equal(t, 3, f.opened)
	warnings, _ = bus.standing()
	require.Empty(t, warnings)

	t.Run("first opening", func(t *testing.T) {
		f := newMissingDeviceFixture(t)
		f.indexes["red"] = 9
		f.refuse = true
		_, err := (&pluginService{state: f.state}).EnsureSession(redRequest())
		require.ErrorIs(t, err, errNoSuchDevice)
		require.Empty(t, f.state.loops, "a loop with no client is left")
	})
}

// VALIDATES: spec-vrf-4d AC-12 and R-4: the last session of red ends, by a commit or by the
// release of a protocol client, and the loop of red, its registration with the follower and its
// warning end with it. A released session that heard its peer stays in state admin-down for its
// Detection Time first. The loop of the default instance stays.
// PREVENTS: a warning about an instance that the config does not have, and a socket that nobody uses.
// MUTATION: drop the SetWhenEmpty call of loopFor (no look comes), or the HasSessions branch of
// openOnDevice (the loop stays).
func TestLastSessionEndsInstanceLoop(t *testing.T) {
	const defaultOnly = `{"bfd":{"enabled":"true","multi-hop-session":{"192.0.2.8":{"local":"192.0.2.1"}}}}`
	const withRed = `{"bfd":{"enabled":"true","multi-hop-session":{"192.0.2.8":{"local":"192.0.2.1"},` +
		`"192.0.2.7":{"local":"192.0.2.1","network-instance":"red"}}}}`
	for name, tc := range map[string]struct {
		device, heard, client bool
	}{
		"a commit, with a device":          {device: true},
		"a commit, with no device":         {},
		"a client, with no device":         {client: true},
		"a commit, and the peer was heard": {device: true, heard: true},
		"a client, and the peer was heard": {device: true, heard: true, client: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newMissingDeviceFixture(t)
			bus := f.report()
			f.apply(t, defaultOnly)
			if tc.device {
				f.indexes["red"] = 9
			}
			stop := f.state.startReopener(newLinkBus(), clock.RealClock{})
			defer stop()
			service := &pluginService{state: f.state}
			end := func() { f.apply(t, defaultOnly) }
			if tc.client {
				handle, err := service.EnsureSession(redRequest())
				require.NoError(t, err)
				end = func() { require.NoError(t, service.ReleaseSession(handle)) }
			} else {
				f.apply(t, withRed)
			}
			stateOfRed := func() string {
				sessions := service.Snapshot()
				for i := range sessions {
					if sessions[i].VRF == "red" {
						return sessions[i].State
					}
				}
				return ""
			}
			silence := func() {}
			if tc.heard {
				silence = f.answer(t)
				require.Eventually(t, func() bool { return stateOfRed() == packet.StateUp.String() },
					20*time.Second, 5*time.Millisecond, "setup: the session never came up")
			}
			warnings, _ := bus.standing()
			require.Equal(t, !tc.device, len(warnings) == 1, "warnings before the end: %+v", warnings)

			end()
			if tc.heard {
				require.Equal(t, packet.StateAdminDown.String(), stateOfRed())
			}
			// Each packet of the peer starts the Detection Time again (RFC 5880 Section 6.8.1).
			silence()
			warnings, _ = bus.standing()
			require.Empty(t, warnings, "the warning ends with the last client")
			require.Eventually(t, func() bool {
				runtimeStateGuard.Lock()
				defer runtimeStateGuard.Unlock()
				_, runs := f.state.loops[redLoop]
				return !runs && len(f.state.followed) == 0
			}, 20*time.Second, 5*time.Millisecond, "the loop of red or its registration stays")
			require.Empty(t, stateOfRed())
			require.Len(t, service.Snapshot(), 1, "the session of the default instance")
		})
	}
}

// RFC requirement: RFC5880-6.3-1 positive -- the loops that the BFD plugin makes for two network
// instances and two hop modes give their first sessions four different nonzero discriminators.
// RFC requirement: RFC5880-6.8.1-3 positive -- bfd.LocalDiscr of those four sessions, as `show bfd`
// reads it, is unique over the loops and nonzero.
//
// VALIDATES: spec-vrf-4d AC-15: the sessions of the default instance and of red, single-hop and
// multi-hop, have four different discriminators in `show bfd`.
// PREVENTS: a loop that counts on its own, so that the first session of each has number 1.
// MUTATION: drop the SetDiscriminators call of loopFor.
func TestEveryLoopSharesOneAllocator(t *testing.T) {
	f := newMissingDeviceFixture(t)
	f.indexes["red"] = 9
	const sessions = `{"192.0.2.7":{"local":"192.0.2.1","network-instance":"red"},"192.0.2.8":{"local":"192.0.2.1"}}`
	f.apply(t, `{"bfd":{"enabled":"true","single-hop-session":`+sessions+`,"multi-hop-session":`+sessions+`}}`)
	rows := (&pluginService{state: f.state}).Snapshot()
	require.Len(t, rows, 4)
	names := map[uint32]string{}
	for i := range rows {
		name := rows[i].VRF + " " + rows[i].Mode
		require.NotZero(t, rows[i].LocalDiscr, name)
		require.Empty(t, names[rows[i].LocalDiscr], "%s has the number of another session", name)
		names[rows[i].LocalDiscr] = name
	}
}

// VALIDATES: spec-vrf-4d AC-7: the look that the "down" event of the device starts gives the
// warning. The clock starts none.
// PREVENTS: an instance whose sessions are down with no reason for up to a minute.
// MUTATION: drop the settleWaitingInstances call of openOnDevice.
func TestDeletedDeviceWarnsWithTheEvent(t *testing.T) {
	f := newInstanceFixture(t, "")
	bus := f.report()
	looks := make(chan struct{}, 8)
	f.state.linkIndexes = func() (map[string]int, error) {
		indexes := f.indexes
		looks <- struct{}{}
		return indexes, nil
	}
	links, clk := newLinkBus(), newStepClock()
	stop := f.state.startReopener(links, clk)
	awaitLook(t, looks, "the look at the start")
	f.indexes = map[string]int{}
	links.publish(t, ifaceevents.EventDown, `{"name":"red","unit":0,"type":"vrf","index":7,"mtu":65575}`)
	awaitLook(t, looks, "the look after the deletion")
	stop()
	warnings, _ := bus.standing()
	if _, stands := warnings[redSubject]; !stands {
		t.Errorf("warnings = %+v, want one about %q", warnings, redSubject)
	}
	if waits := len(clk.waits); waits != 0 {
		t.Errorf("%d waits on the clock, want none", waits)
	}
}

// errStaysOpen is what the socket of an unclosedTransport answers to a close.
var errStaysOpen = errors.New("the socket stays open")

// unclosedTransport is a transport whose socket cannot be closed.
type unclosedTransport struct{ *transport.Loopback }

func (u unclosedTransport) Stop() error { return errors.Join(u.Loopback.Stop(), errStaysOpen) }

// VALIDATES: a socket on the old device that does not close is raised and logged with its code and
// its fix, and the session still runs on new sockets.
// PREVENTS: a socket that stays open in silence, and a session that stays down because of it.
// MUTATION: drop the reportUnclosed call of closeSockets.
func TestUnclosedSocketIsRaised(t *testing.T) {
	f := newMissingDeviceFixture(t)
	bus := f.report()
	f.indexes["red"] = 9
	build := f.state.newSockets
	f.state.newSockets = func(key loopKey, _ string, _ bool) (control, echo transport.Transport) {
		near, far := transport.Pair(key.mode, redRequest().Local, redRequest().Peer)
		f.far[key] = far
		return unclosedTransport{near}, nil
	}
	f.apply(t, redSession)
	f.state.newSockets = build
	log := captureLog(t)

	f.indexes["red"] = 11
	require.NoError(t, f.look())
	events := bus.events()
	require.Len(t, events, 1)
	require.Equal(t, instanceLoopCode, events[0].code)
	require.Equal(t, redSubject, events[0].subject)
	require.Equal(t, showBFDCommand, events[0].fix)
	require.Contains(t, events[0].message, errStaysOpen.Error())
	require.Contains(t, log.String(), "code="+instanceLoopCode)
	f.answer(t)
	f.awaitState(t, packet.StateUp)
}
