// Design: docs/architecture/fleet-config.md -- what a device states of the command relay
// Related: client.go -- relayAdvertisement and handleHubRequestWithDrift
// Related: alarm_relay.go -- the alarm relay-not-granted

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// relayTestSlow is a command that ends when its test says so, whatever its
// context says.
const relayTestSlow = "show relayslow"

// slowDevice is a relayDevice whose relayTestSlow waits.
type slowDevice struct {
	*relayDevice
	// entered has one value for each relayTestSlow that started.
	entered chan struct{}
	// release ends every relayTestSlow. The cleanup calls it too.
	release func()
}

func newSlowDevice(t *testing.T) *slowDevice {
	t.Helper()
	held := make(chan struct{})
	device := &slowDevice{
		relayDevice: newRelayDevice(t),
		entered:     make(chan struct{}, 2*relaySlots),
		release:     sync.OnceFunc(func() { close(held) }),
	}
	t.Cleanup(device.release)
	require.NoError(t, device.dispatcher.RegisterWithOptions(relayTestSlow,
		func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			device.entered <- struct{}{}
			<-held
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
		}, "a test command", plugindispatch.RegisterOptions{ReadOnly: true}))
	return device
}

// daemon is what a daemon with this dispatcher, and with no authorization
// configured, lends its hub client.
func (d *relayDevice) daemon() RelayDaemon {
	return RelayDaemon{
		Dispatcher: func() *plugindispatch.Dispatcher { return d.dispatcher },
		Dispatch: func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
			return d.dispatcher.Dispatch(&plugindispatch.CommandContext{
				RequestContext: ctx, Username: caller.Username, RemoteAddr: caller.RemoteAddr,
				Surface: caller.Surface, Authorizer: caller.Authorizer,
			}, line)
		},
		LocalAuthorizer: func() aaa.Authorizer { return relayAdmin },
	}
}

// newTestRelayPool answers a pool that ends with the test.
func newTestRelayPool(t *testing.T) *RelayPool {
	t.Helper()
	pool := NewRelayPool()
	t.Cleanup(pool.Close)
	return pool
}

// relayHubSession connects a device that relays to a test hub, answers its
// first fetch, and answers the hub's side of the session and the function that
// ends it.
func relayHubSession(t *testing.T, grant func() RelayGrant, daemon RelayDaemon, pool *RelayPool) (hub fetchSession, stop func()) {
	t.Helper()
	addr, admitted := fetchHub(t)
	cfg, _, _ := fetchClient(t, addr)
	cfg.Name = relayTestDevice
	cfg.fetchTimeout = holdWait
	cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
	cfg.RelayGrant, cfg.Relay, cfg.RelayPool = grant, daemon, pool
	_, stop = backoffSession(t, &cfg, newBackoff(time.Second, time.Minute, 0))
	hub = nextSession(t, admitted)
	answerFetchCurrent(t, hub)
	return hub, stop
}

// relayAsk is a request to run line once.
func relayAsk(id uint64, class fleet.RelayClass, line string) fleet.RelayCommandRequest {
	return fleet.RelayCommandRequest{
		ID: id, Kind: fleet.RelayKindRun, Class: class, Actor: "alice", Command: line, RemainingMilliseconds: 60_000,
	}
}

// relayed is what the hub got for one command.
type relayed struct {
	records int
	message string
	err     error
}

// askRelay sends request to the device, and reads its whole answer. It fails no
// test, so a goroutine may call it.
func askRelay(ctx context.Context, hub fetchSession, request any) relayed {
	ctx, cancel := context.WithTimeout(ctx, holdWait)
	defer cancel()
	answer, err := hub.CallAnswer(ctx, fleet.VerbRelayCommand, request)
	if err != nil {
		return relayed{err: err}
	}
	var got relayed
	for range answer.Records {
		got.records++
	}
	got.message, got.err = answer.Message(), answer.Err()
	return got
}

// relayMessage is askRelay for a command the device must answer with a text and
// no record.
func relayMessage(t *testing.T, hub fetchSession, request any) string {
	t.Helper()
	got := askRelay(t.Context(), hub, request)
	require.NoError(t, got.err)
	require.NotEmpty(t, got.message, "the device ran the command")
	assert.Zero(t, got.records)
	return got.message
}

// requireConfigPush proves that the configuration channel of a session works: the
// device acknowledges a config-changed and fetches.
func requireConfigPush(t *testing.T, hub fetchSession) {
	t.Helper()
	require.NoError(t, pushChanged(t, hub), "the device did not acknowledge the push")
	answerFetchCurrent(t, hub)
}

// awaitSlowCommands waits until count more relayTestSlow started.
func (d *slowDevice) awaitSlowCommands(t *testing.T, count int) {
	t.Helper()
	deadline := time.NewTimer(holdWait)
	defer deadline.Stop()
	for range count {
		select {
		case <-d.entered:
		case <-deadline.C:
			t.Fatal("the device did not start the command of its hub")
		}
	}
}

// TestRelayGrantAndHubScope covers whether a device runs what its hub sends, over
// a real session.
//
// VALIDATES: spec-fleet-9 AC-2 -- the text of a refusal by the profile is the one
// a user of the device with that profile reads. AC-3 and AC-14 -- a device that
// grants nothing, or that names a profile it does not have, refuses every command
// with the line that grants it, and still takes its configuration.
// PREVENTS: a command of the hub that runs on a device that never agreed to it.
func TestRelayGrantAndHubScope(t *testing.T) {
	granted := func(profile string) func() RelayGrant {
		grant := grantOf(t, profile, "admin", "read-only")
		return func() RelayGrant { return grant }
	}

	// MUTATION: drop the refusal of the grant in execute and in
	// AdmitRelayCommand. Judge the kind before the grant.
	for name, profile := range map[string]string{"no grant": "", "a grant of no profile": "nosuch"} {
		t.Run(name, func(t *testing.T) {
			device := newRelayDevice(t)
			grant := ResolveRelayGrant([]plugin.HubClientConfig{{Name: relayTestDevice, RelayProfile: profile}}, []string{"admin", "read-only"})
			hub, _ := relayHubSession(t, func() RelayGrant { return grant }, device.daemon(), newTestRelayPool(t))

			message := relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, relayTestRead))
			assert.Equal(t, grant.refusal().Error(), message)
			assert.Contains(t, message, "set bus hub client "+relayTestDevice+" relay-profile ")

			monitor := relayAsk(2, fleet.RelayClassRead, relayTestRead)
			monitor.Kind = fleet.RelayKindMonitor
			assert.Equal(t, message, relayMessage(t, hub, monitor))
			assert.Empty(t, device.ran)
			requireConfigPush(t, hub)
		})
	}

	// MUTATION: answer err.Error() in relayAnswer when resp has a text. Pass
	// relayAdmin unbound to the dispatch.
	t.Run("the profile", func(t *testing.T) {
		device := newRelayDevice(t)
		hub, _ := relayHubSession(t, granted("read-only"), device.daemon(), newTestRelayPool(t))

		got := askRelay(t.Context(), hub, relayAsk(1, fleet.RelayClassRead, relayTestRead))
		assert.Equal(t, relayed{records: 1}, got)
		assert.Equal(t, []string{relayTestRead}, device.ran)

		local, err := device.dispatcher.Dispatch(&plugindispatch.CommandContext{
			Username: "bob", Authorizer: relayAdmin.BindProfiles([]string{"read-only"}),
		}, relayTestWrite)
		require.ErrorIs(t, err, plugindispatch.ErrUnauthorized)
		assert.Equal(t, local.Error, relayMessage(t, hub, relayAsk(2, fleet.RelayClassOperate, relayTestWrite)))
		assert.Equal(t, []string{relayTestRead}, device.ran, "the device changed for a hub that may only read")
	})

	// MUTATION: answer RelayClassOperate for fleet.RelayClassRead in relayClassOf.
	t.Run("the class", func(t *testing.T) {
		device := newRelayDevice(t)
		hub, _ := relayHubSession(t, granted("admin"), device.daemon(), newTestRelayPool(t))

		message := relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, relayTestWrite))
		assert.Contains(t, message, relayOperateFix+`"`+relayTestWrite+`"`)
		assert.Empty(t, device.ran)

		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(2, fleet.RelayClassOperate, relayTestWrite)))
		assert.Equal(t, []string{relayTestWrite}, device.ran)
	})

	// MUTATION: read the grant once in startRelaySession.
	t.Run("a grant removed during a session", func(t *testing.T) {
		device := newRelayDevice(t)
		var grant atomic.Pointer[RelayGrant]
		first := grantOf(t, "admin", "admin")
		grant.Store(&first)
		hub, _ := relayHubSession(t, func() RelayGrant { return *grant.Load() }, device.daemon(), newTestRelayPool(t))
		require.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(1, fleet.RelayClassRead, relayTestRead)))

		removed := RelayGrantOf(nil)
		grant.Store(&removed)
		assert.Equal(t, removed.refusal().Error(), relayMessage(t, hub, relayAsk(2, fleet.RelayClassRead, relayTestRead)))
		assert.Equal(t, []string{relayTestRead}, device.ran)
	})

	// MUTATION: run every kind as RelayKindRun.
	t.Run("a kind this device does not serve", func(t *testing.T) {
		device := newRelayDevice(t)
		hub, _ := relayHubSession(t, granted("admin"), device.daemon(), newTestRelayPool(t))
		for id, kind := range []fleet.RelayKind{fleet.RelayKindMonitor, fleet.RelayKindComplete, fleet.RelayKindHelp} {
			request := relayAsk(uint64(id)+1, fleet.RelayClassRead, relayTestRead)
			request.Kind = kind
			assert.Equal(t, relayKindNotServed().Error(), relayMessage(t, hub, request))
		}
		assert.Empty(t, device.ran)
	})

	// MUTATION: answer d.dispatcher with no check of Dispatch in
	// RelayDaemon.dispatcher, or drop the pool check of admit: the device panics.
	t.Run("a daemon that lends nothing", func(t *testing.T) {
		device := newRelayDevice(t)
		noDispatch, noAuthorizer := device.daemon(), device.daemon()
		noDispatch.Dispatch = nil
		noAuthorizer.LocalAuthorizer = nil
		for name, daemon := range map[string]RelayDaemon{"nothing": {}, "no dispatch": noDispatch, "no authorizer": noAuthorizer} {
			hub, stop := relayHubSession(t, granted("admin"), daemon, newTestRelayPool(t))
			assert.Equal(t, relayNotReady().Error(), relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, relayTestRead)), name)
			stop()
		}
		hub, _ := relayHubSession(t, granted("admin"), device.daemon(), nil)
		assert.Equal(t, relayNotReady().Error(), relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, relayTestRead)), "no pool")
		assert.Empty(t, device.ran)
	})
}

// TestRelayAdmissionAndCancel covers what the reader of a session admits.
//
// VALIDATES: spec-fleet-9 AC-5 -- a push of the hub is acknowledged while the
// commands of the hub hold every slot. A device runs relaySlots commands at
// once, over all of its sessions, and refuses the next one at once.
// PREVENTS: a slow command that delays the configuration, and a hub that gets more
// of the device's time by connecting again.
func TestRelayAdmissionAndCancel(t *testing.T) {
	admin := func(t *testing.T) func() RelayGrant {
		t.Helper()
		grant := grantOf(t, "admin", "admin")
		return func() RelayGrant { return grant }
	}

	// MUTATION: return the error of Validate from admit: the session ends.
	t.Run("a message the device cannot read", func(t *testing.T) {
		device := newRelayDevice(t)
		hub, _ := relayHubSession(t, admin(t), device.daemon(), newTestRelayPool(t))
		noID := relayAsk(0, fleet.RelayClassRead, relayTestRead)
		noTime := relayAsk(1, fleet.RelayClassRead, relayTestRead)
		noTime.RemainingMilliseconds = 0
		for name, request := range map[string]any{"no object": "show version", "no identifier": noID, "no time left": noTime} {
			assert.Contains(t, relayMessage(t, hub, request), "this device cannot read the command its hub sent", name)
		}
		assert.Empty(t, device.ran)
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(1, fleet.RelayClassRead, relayTestRead)), "the session goes on")
	})

	// MUTATION: run a command in admit instead of the pool: the push gets no
	// answer. Drop the check of taken in submit: the fifth command blocks the
	// reader. Drop the check of running in begin.
	t.Run("every slot is held", func(t *testing.T) {
		device := newSlowDevice(t)
		hub, _ := relayHubSession(t, admin(t), device.daemon(), newTestRelayPool(t))
		answers := make(chan relayed, relaySlots)
		for id := range uint64(relaySlots) {
			go func() { answers <- askRelay(t.Context(), hub, relayAsk(id+1, fleet.RelayClassRead, relayTestSlow)) }()
		}
		device.awaitSlowCommands(t, relaySlots)

		assert.Equal(t, relayBusy().Error(), relayMessage(t, hub, relayAsk(relaySlots+1, fleet.RelayClassRead, relayTestRead)))
		assert.Equal(t, relayIdentifierInUse(1).Error(), relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, relayTestRead)))
		assert.Empty(t, device.ran)
		requireConfigPush(t, hub)

		device.release()
		for range relaySlots {
			assert.Equal(t, relayed{records: 1}, <-answers)
		}
		// A slot is free just after the answer that ended it, so the first try can
		// still find none.
		id := uint64(relaySlots + 1)
		require.Eventually(t, func() bool {
			id++
			return askRelay(t.Context(), hub, relayAsk(id, fleet.RelayClassRead, relayTestRead)) == relayed{records: 1}
		}, holdWait, waitPingInterval, "no slot was given back")
	})

	// MUTATION: make a pool for each session in startRelaySession. Release the
	// slot in serve without waiting for watch.Idle.
	t.Run("a command that outlives its session keeps its slot", func(t *testing.T) {
		device := newSlowDevice(t)
		pool := newTestRelayPool(t)
		returned := make(chan struct{}, relaySlots)
		daemon := device.daemon()
		dispatch := daemon.Dispatch
		daemon.Dispatch = func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
			resp, err := dispatch(ctx, caller, line)
			returned <- struct{}{}
			return resp, err
		}
		first, stop := relayHubSession(t, admin(t), daemon, pool)
		ended := make(chan relayed, relaySlots)
		for id := range uint64(relaySlots) {
			go func() { ended <- askRelay(t.Context(), first, relayAsk(id+1, fleet.RelayClassRead, relayTestSlow)) }()
		}
		device.awaitSlowCommands(t, relaySlots)
		stop()
		for range relaySlots {
			assert.Error(t, (<-ended).err, "the hub read an answer after the session ended")
			<-returned // the dispatcher gave up on the handler, which still runs
		}

		second, _ := relayHubSession(t, admin(t), device.daemon(), pool)
		assert.Equal(t, relayBusy().Error(), relayMessage(t, second, relayAsk(1, fleet.RelayClassRead, relayTestRead)))
		device.release()
		id := uint64(1)
		require.Eventually(t, func() bool {
			id++
			return askRelay(t.Context(), second, relayAsk(id, fleet.RelayClassRead, relayTestRead)) == relayed{records: 1}
		}, holdWait, waitPingInterval, "no slot was given back")
	})
}

// TestRelayAuditAndCapabilities covers what a device states of the relay, and
// what it answers to a verb it does not serve.
//
// VALIDATES: spec-fleet-9 AC-9 -- each fetch and each ping of a session states
// the live grant, a client that does not relay states nothing, and an unknown
// verb gets an error at once and ends nothing. AC-13 -- the alarm reads only a
// stated absence, on a declared device.
// PREVENTS: a hub that waits out its bound on an older device, and one that
// shows the grant of the configuration before the last.
func TestRelayAuditAndCapabilities(t *testing.T) {
	// MUTATION: leave Relay out of fetchRequest or of the ping, or read the
	// grant once for the session.
	t.Run("a fetch and a ping state the live grant", func(t *testing.T) {
		addr, admitted := fetchHub(t)
		cfg, _, _ := fetchClient(t, addr)
		cfg.fetchTimeout = holdWait
		cfg.pingInterval = waitPingInterval
		cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
		var grant atomic.Pointer[RelayGrant]
		grant.Store(&RelayGrant{profile: "noc"})
		cfg.RelayGrant = func() RelayGrant { return *grant.Load() }
		_, stop := backoffSession(t, &cfg, newBackoff(time.Second, time.Minute, 0))
		hub := nextSession(t, admitted)

		first := hubRequest(t, hub)
		require.Equal(t, fleet.VerbConfigFetch, first.Method)
		var fetched fleet.ConfigFetchRequest
		require.NoError(t, json.Unmarshal(first.Params, &fetched))
		assert.Equal(t, &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: "noc"}, fetched.Relay)
		require.NoError(t, hub.SendResult(t.Context(), first.ID, fleet.ConfigFetchResponse{Status: fetchStatusCurrent}))

		// The device builds its next ping only after the answer to this one, so
		// that ping reads the grant stored here.
		ping := waitedRequest(t, hub, fleet.VerbPing, "")
		grant.Store(&RelayGrant{})
		require.NoError(t, hub.SendResult(t.Context(), ping.ID, fleet.ManagedReply{}))
		ping = waitedRequest(t, hub, fleet.VerbPing, "")
		var pinged fleet.PingRequest
		require.NoError(t, json.Unmarshal(ping.Params, &pinged))
		assert.Equal(t, &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantNone}, pinged.Relay)
		stop()
	})

	// MUTATION: state RelayGrantNone for a nil RelayGrant.
	t.Run("a client that does not relay states nothing", func(t *testing.T) {
		assert.Nil(t, (&ClientConfig{}).relayAdvertisement())
	})

	// MUTATION: drop the default case of handleHubRequestWithDrift: the call ends
	// at its deadline.
	t.Run("an unknown verb", func(t *testing.T) {
		addr, admitted := fetchHub(t)
		cfg, _, _ := fetchClient(t, addr)
		cfg.fetchTimeout = holdWait
		cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
		_, stop := backoffSession(t, &cfg, newBackoff(time.Second, time.Minute, 0))
		hub := nextSession(t, admitted)
		answerFetchCurrent(t, hub)

		ctx, cancel := context.WithTimeout(t.Context(), holdWait)
		defer cancel()
		_, err := hub.CallRPC(ctx, fleet.VerbRelayCommand, fleet.RelayCancelRequest{ID: 1})
		refusal, ok := errors.AsType[*rpc.RPCCallError](err)
		require.True(t, ok, "%v", err)
		assert.Equal(t, "unknown method: relay-command", refusal.Message)

		_, err = hub.CallRPC(ctx, fleet.VerbPing, fleet.PingRequest{})
		require.NoError(t, err, "the session goes on")
		stop()
	})

	// MUTATION: drop either guard of evaluateRelayNotGrantedAlarm.
	t.Run("the alarm reads a stated absence only", func(t *testing.T) {
		observed := evaluateRelayNotGrantedAlarm(managedhub.AlarmEvalContext{Devices: []managedhub.AlarmEvalDevice{
			{Name: "unknown", Declared: true},
			{Name: "older", Declared: true, Relay: managedhub.ManagedRelayState{Grant: managedhub.ManagedRelayUnsupported}},
			{Name: "granted", Declared: true, Relay: managedhub.ManagedRelayState{Grant: managedhub.ManagedRelayGranted, Version: 1, Profile: "noc"}},
			{Name: "removed", Relay: managedhub.ManagedRelayState{Grant: managedhub.ManagedRelayNotGranted, Version: 1}},
			{Name: "absent", Declared: true, Relay: managedhub.ManagedRelayState{Grant: managedhub.ManagedRelayNotGranted, Version: 1}},
		}})
		require.Len(t, observed, 1)
		assert.Equal(t, "absent", observed[0].Device)
		assert.Equal(t, "Device absent lets its hub run no command", observed[0].Summary)
	})
}
