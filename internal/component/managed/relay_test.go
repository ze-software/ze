// Design: docs/architecture/fleet-config.md -- what a device states of the command relay
// Related: client.go -- relayAdvertisement and handleHubRequestWithDrift
// Related: alarm_relay.go -- the alarm relay-not-granted

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/audit"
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

	t.Run("completion and help require wired handlers and respect class limit", func(t *testing.T) {
		device := newRelayDevice(t)
		daemonNoInspect := device.daemon()
		daemonNoInspect.Complete = nil
		daemonNoInspect.Help = nil
		hubNo, stopNo := relayHubSession(t, granted("admin"), daemonNoInspect, newTestRelayPool(t))
		for id, kind := range []fleet.RelayKind{fleet.RelayKindComplete, fleet.RelayKindHelp} {
			request := relayAsk(uint64(id)+1, fleet.RelayClassRead, relayTestRead)
			request.Kind = kind
			assert.Equal(t, relayNotReady().Error(), relayMessage(t, hubNo, request))
		}
		stopNo()

		daemonInspect := device.daemon()
		daemonInspect.Complete = func(_ context.Context, caller plugin.CallerIdentity, line string, monitorOnly bool) ([]plugindispatch.Completion, error) {
			if line == "request reboot " {
				if !caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, "request reboot", false) {
					return nil, plugindispatch.ErrUnauthorized
				}
			}
			return []plugindispatch.Completion{{Value: "uptime", ShortHelp: "Uptime"}}, nil
		}
		daemonInspect.Help = func(_ context.Context, _ plugin.CallerIdentity, line string) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"command": line}), nil
		}
		hub, _ := relayHubSession(t, granted("admin"), daemonInspect, newTestRelayPool(t))

		compReq := relayAsk(10, fleet.RelayClassRead, "show ")
		compReq.Kind = fleet.RelayKindComplete
		compAns, compErr := hub.CallAnswer(t.Context(), fleet.VerbRelayCommand, compReq)
		require.NoError(t, compErr)
		var compItems []string
		for rec := range compAns.Records {
			compItems = append(compItems, string(rec.Item))
		}
		require.Len(t, compItems, 1)
		assert.Contains(t, compItems[0], "uptime")

		// Class limit read refuses mutating completion on request reboot.
		deniedComp := relayAsk(11, fleet.RelayClassRead, "request reboot ")
		deniedComp.Kind = fleet.RelayKindComplete
		assert.Contains(t, relayMessage(t, hub, deniedComp), "can change the device")

		// Class limit operate allows mutating completion.
		opComp := relayAsk(12, fleet.RelayClassOperate, "request reboot ")
		opComp.Kind = fleet.RelayKindComplete
		opAns, opErr := hub.CallAnswer(t.Context(), fleet.VerbRelayCommand, opComp)
		require.NoError(t, opErr)
		var opItems []string
		for rec := range opAns.Records {
			opItems = append(opItems, string(rec.Item))
		}
		require.Len(t, opItems, 1)
		assert.Contains(t, opItems[0], "uptime")

		helpReq := relayAsk(13, fleet.RelayClassRead, "")
		helpReq.Kind = fleet.RelayKindHelp
		helpAns := askRelay(t.Context(), hub, helpReq)
		require.NoError(t, helpAns.err)
		assert.Equal(t, 1, helpAns.records)
	})

	// MUTATION: judge help by the class of the request in executeHelp: the device
	// refuses it, and its fix is the line that runs the command.
	t.Run("help on a command that changes the device describes it", func(t *testing.T) {
		device := newRelayDevice(t)
		daemon := device.daemon()
		daemon.Help = func(_ context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
			if !caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, line, false) {
				return nil, plugindispatch.ErrUnauthorized
			}
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"command": line}), nil
		}
		hub, _ := relayHubSession(t, granted("admin"), daemon, newTestRelayPool(t))
		request := relayAsk(1, fleet.RelayClassRead, "request shutdown")
		request.Kind = fleet.RelayKindHelp
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, request))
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
		hubStream, stopStream := relayHubSession(t, granted("admin"), device.daemon(), newTestRelayPool(t))
		assert.Equal(t, relayNotReady().Error(), relayMessage(t, hubStream, monitorRelayAsk(1, "monitor event")), "no stream")
		stopStream()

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

		assert.Equal(t, relayBusy(0).Error(), relayMessage(t, hub, relayAsk(relaySlots+1, fleet.RelayClassRead, relayTestRead)))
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
		assert.Equal(t, relayBusy(relaySlots).Error(), relayMessage(t, second, relayAsk(1, fleet.RelayClassRead, relayTestRead)))
		device.release()
		id := uint64(1)
		require.Eventually(t, func() bool {
			id++
			return askRelay(t.Context(), second, relayAsk(id, fleet.RelayClassRead, relayTestRead)) == relayed{records: 1}
		}, holdWait, waitPingInterval, "no slot was given back")
	})

	// waits is a device whose "show relaywait" ends with its context, or with the
	// release its test calls.
	waits := func(t *testing.T) (device *relayDevice, entered <-chan struct{}, release func()) {
		t.Helper()
		device = newRelayDevice(t)
		started, held := make(chan struct{}, relaySlots), make(chan struct{})
		device.serve(t, "show relaywait", func(ctx context.Context) (*plugin.Response, error) {
			started <- struct{}{}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-held:
				return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
			}
		})
		return device, started, func() { close(held) }
	}

	// MUTATION: cancel every command of running in cancelOperation. Answer an error
	// for a number no command has. Write the cancel text under op.ctx.
	t.Run("a cancel ends the command it names only", func(t *testing.T) {
		device, entered, release := waits(t)
		pool := newTestRelayPool(t)
		hub, _ := relayHubSession(t, admin(t), device.daemon(), pool)
		first := startRelay(t, hub, 1, "show relaywait")
		second := startRelay(t, hub, 2, "show relaywait")
		<-entered
		<-entered

		require.NoError(t, cancelRelay(t, hub, 1))
		assert.Equal(t, relayed{message: errRelayCanceled.refusal(false).Error()}, <-first)
		require.NoError(t, cancelRelay(t, hub, 1), "a second cancel")
		require.NoError(t, cancelRelay(t, hub, 77), "a number no command had")
		assert.Zero(t, pool.Held(), "a command that stopped is held")

		release()
		assert.Equal(t, relayed{records: 1}, <-second, "the cancel ended another command")
		require.NoError(t, cancelRelay(t, hub, 2), "a cancel after the end")
	})

	// MUTATION: drop the op.cut check for Head/Record in takes(): a partial doc
	// leaks out before the aborted terminator.
	t.Run("a canceled record answer under the buffer limit leaks no partial document", func(t *testing.T) {
		device := newRelayDevice(t)
		entered := make(chan struct{}, 1)
		device.serve(t, "show relaycut", func(ctx context.Context) (*plugin.Response, error) {
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Records{
				Key: "rows",
				Rows: func(yield func(rpc.RowRecord) bool) {
					entered <- struct{}{}
					<-ctx.Done()
					yield(rpc.RowRecord{Item: rpc.RawRow(`{"n":1}`)})
				},
			}}, nil
		})
		pool := newShortGracePool(t)
		hub, _ := relayHubSession(t, admin(t), device.daemon(), pool)
		answer := startRelay(t, hub, 1, "show relaycut")
		<-entered
		require.NoError(t, cancelRelay(t, hub, 1))
		got := <-answer
		assert.Zero(t, got.records)
		assert.Equal(t, errRelayCanceled.refusal(false).Error(), got.message)
	})

	// MUTATION: drop the RelayFrameBytesMax guard in relayOperation.Write: the
	// oversized line tears down the whole managed session.
	t.Run("an answer line past RelayFrameBytesMax fails the command and keeps the session", func(t *testing.T) {
		device := newRelayDevice(t)
		big := strings.Repeat("a", fleet.RelayFrameBytesMax+1024)
		device.serve(t, "show relaybig", func(context.Context) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"big": big}), nil
		})
		hub, _ := relayHubSession(t, admin(t), device.daemon(), newTestRelayPool(t))
		message := relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, "show relaybig"))
		assert.Contains(t, message, "the hub takes at most ")
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(2, fleet.RelayClassRead, relayTestRead)), "the session stayed open")
	})

	// MUTATION: drop canceledResponseText from stoppedAnswer: a canceled dispatch
	// returning (failureResp, nil) exposes the raw error instead of cancellation.
	t.Run("a canceled command returning a failure response with nil err still reports cancellation", func(t *testing.T) {
		device := newRelayDevice(t)
		entered := make(chan struct{}, 1)
		daemon := device.daemon()
		daemon.Dispatch = func(ctx context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
			entered <- struct{}{}
			<-ctx.Done()
			return &plugin.Response{Status: plugin.StatusError, Error: "the command reached its deadline or its caller left"}, nil
		}
		hub, _ := relayHubSession(t, admin(t), daemon, newShortGracePool(t))
		answer := startRelay(t, hub, 1, relayTestRead)
		<-entered
		require.NoError(t, cancelRelay(t, hub, 1))
		assert.Equal(t, relayed{message: errRelayCanceled.refusal(false).Error()}, <-answer)
	})

	// MUTATION: drop CancelWithdrawn or WakePing: the running command ignores the
	// reload and the hub waits for the next periodic ping.
	t.Run("withdrawn grant cancels running commands and wakes ping", func(t *testing.T) {
		device, entered, _ := waits(t)
		pool := newShortGracePool(t)
		addr, admitted := fetchHub(t)
		cfg, _, _ := fetchClient(t, addr)
		cfg.Name = relayTestDevice
		cfg.fetchTimeout = holdWait
		cfg.pingInterval = time.Hour
		cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
		wake := make(chan struct{}, 1)
		cfg.WakePing = wake
		var grant atomic.Pointer[RelayGrant]
		initial := grantOf(t, "admin", "admin")
		grant.Store(&initial)
		cfg.RelayGrant = func() RelayGrant { return *grant.Load() }
		cfg.Relay = device.daemon()
		cfg.RelayPool = pool
		_, stop := backoffSession(t, &cfg, newBackoff(time.Second, time.Minute, 0))
		defer stop()
		hub := nextSession(t, admitted)
		answerFetchCurrent(t, hub)

		answer := startRelay(t, hub, 1, "show relaywait")
		<-entered
		removed := RelayGrantOf(nil)
		grant.Store(&removed)
		pool.CancelWithdrawn()
		select {
		case wake <- struct{}{}:
		default:
		}
		assert.Equal(t, relayed{message: errRelayGrantWithdrawn.refusal(false).Error()}, <-answer)

		ping := waitedRequest(t, hub, fleet.VerbPing, "")
		var pinged fleet.PingRequest
		require.NoError(t, json.Unmarshal(ping.Params, &pinged))
		assert.Equal(t, &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantNone}, pinged.Relay)
		require.NoError(t, hub.SendResult(t.Context(), ping.ID, fleet.ManagedReply{}))
	})

	// MUTATION: keep running in the pool, so that a number of an old session names
	// its command in the next one.
	t.Run("a number of an earlier session", func(t *testing.T) {
		device := newSlowDevice(t)
		pool := newShortGracePool(t)
		first, stop := relayHubSession(t, admin(t), device.daemon(), pool)
		lost := startRelay(t, first, 1, relayTestSlow)
		device.awaitSlowCommands(t, 1)
		stop()
		require.Error(t, (<-lost).err)

		second, _ := relayHubSession(t, admin(t), device.daemon(), pool)
		require.NoError(t, cancelRelay(t, second, 1), "no command of this session has the number")
		answer := startRelay(t, second, 1, relayTestSlow)
		device.awaitSlowCommands(t, 1)
		assert.Equal(t, 1, pool.Held(), "the command of the first session keeps its slot")
		device.release()
		assert.Equal(t, relayed{records: 1}, <-answer)
	})

	// MUTATION: drop the check of over in claim: an answer has two ends. Answer the
	// refusal in stoppedAnswer for a command that worked.
	t.Run("a cancel that meets the end", func(t *testing.T) {
		device := newRelayDevice(t)
		device.serve(t, "show relayquick", func(context.Context) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
		})
		hub, _ := relayHubSession(t, admin(t), device.daemon(), newTestRelayPool(t))
		whole := relayed{records: 1}
		canceled := relayed{message: errRelayCanceled.refusal(false).Error()}
		for id := range uint64(100) {
			answer := startRelay(t, hub, id+1, "show relayquick")
			require.NoError(t, cancelRelay(t, hub, id+1))
			assert.Contains(t, []relayed{whole, canceled}, <-answer)
		}
		requireConfigPush(t, hub)
	})

	// MUTATION: return the error of Validate from admitCancel: the session ends.
	t.Run("a cancel the device cannot read", func(t *testing.T) {
		device, entered, release := waits(t)
		hub, _ := relayHubSession(t, admin(t), device.daemon(), newTestRelayPool(t))
		answer := startRelay(t, hub, 1, "show relaywait")
		<-entered
		refusal, ok := errors.AsType[*rpc.RPCCallError](cancelRelay(t, hub, 0))
		require.True(t, ok)
		assert.Contains(t, refusal.Message, "cannot read which command its hub wants to cancel")
		release()
		assert.Equal(t, relayed{records: 1}, <-answer)
	})

	// MUTATION: drop op.startDeadline from admit: a command whose hub deadline
	// passed runs on until the session ends or the handler returns.
	t.Run("device operation deadline ends the command and keeps the session", func(t *testing.T) {
		device, entered, _ := waits(t)
		hub, _ := relayHubSession(t, admin(t), device.daemon(), newShortGracePool(t))
		req := relayAsk(1, fleet.RelayClassRead, "show relaywait")
		req.RemainingMilliseconds = 40
		gotCh := make(chan relayed, 1)
		go func() {
			gotCh <- askRelay(t.Context(), hub, req)
		}()
		<-entered
		got := <-gotCh
		assert.Contains(t, got.message, "reached its time limit")
		assert.Contains(t, got.message, "40ms")
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(2, fleet.RelayClassRead, relayTestRead)), "the session stayed open")
	})
}

func adminRelayGrant(t *testing.T) func() RelayGrant {
	t.Helper()
	grant := grantOf(t, "admin", "admin")
	return func() RelayGrant { return grant }
}

// TestRelayAnswerBounds covers the output byte caps and typed failure
// propagation on the device relay path.
//
// VALIDATES: spec-fleet-9 AC-7 on the device -- cumulative output past
// RelayOutputBytesMax (4 MiB) preserves earlier records and stops the command
// cleanly while keeping the session open; a single line past RelayFrameBytesMax
// (1 MiB) fails that command alone; and an operation-level error propagates.
func TestRelayAnswerBounds(t *testing.T) {
	t.Run("cumulative output past 4 MiB keeps earlier records and stops cleanly", func(t *testing.T) {
		device := newRelayDevice(t)
		// 300 > AnswerBufferThreshold (256) so rows stream instead of buffering
		// into one document; 257 * 15 KiB = 3.85 MiB < 4 MiB, 300 * 15 KiB = 4.5 MiB > 4 MiB.
		payload := rpc.RawRow(`{"data":"` + strings.Repeat("b", 15_000) + `"}`)
		device.serve(t, "show relay4m", func(context.Context) (*plugin.Response, error) {
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Records{
				Key: "rows",
				Rows: func(yield func(rpc.RowRecord) bool) {
					for range 300 {
						if !yield(rpc.RowRecord{Item: payload}) {
							return
						}
					}
				},
			}}, nil
		})
		hub, _ := relayHubSession(t, adminRelayGrant(t), device.daemon(), newTestRelayPool(t))
		got := askRelay(t.Context(), hub, relayAsk(1, fleet.RelayClassRead, "show relay4m"))
		assert.GreaterOrEqual(t, got.records, rpc.AnswerBufferThreshold+1, "earlier records before the 4 MiB cap were delivered")
		assert.Less(t, got.records, 300, "stream stopped before writing all 4.5 MiB")
		require.NoError(t, got.err)
		assert.Contains(t, got.message, "4 MiB")
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(2, fleet.RelayClassRead, relayTestRead)), "the session stayed open")
	})

	t.Run("single frame past 1 MiB fails the command and propagates refusal", func(t *testing.T) {
		device := newRelayDevice(t)
		big := strings.Repeat("x", fleet.RelayFrameBytesMax+512)
		device.serve(t, "show relayframe", func(context.Context) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"big": big}), nil
		})
		hub, _ := relayHubSession(t, adminRelayGrant(t), device.daemon(), newTestRelayPool(t))
		message := relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, "show relayframe"))
		assert.Contains(t, message, "the hub takes at most ")
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(2, fleet.RelayClassRead, relayTestRead)))
	})
}

// TestRelayDispatcherLimit verifies that when a builtin handler limit or plugin
// declared limit expires below the relay deadline, the device answers naming
// that limit, preserves already-sent streamed rows, and tracks hung slots.
//
// VALIDATES: spec-fleet-9 AC-7, AC-25.
func TestRelayDispatcherLimit(t *testing.T) {
	t.Run("handler returning at dispatcher limit names the limit", func(t *testing.T) {
		device := newRelayDevice(t)
		device.dispatcher.SetHandlerTimeout(30 * time.Millisecond)
		device.serve(t, "show relaycoop", func(ctx context.Context) (*plugin.Response, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
		pool := newShortGracePool(t)
		hub, _ := relayHubSession(t, adminRelayGrant(t), device.daemon(), pool)
		msg := relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, "show relaycoop"))
		assert.Contains(t, msg, "handler limit")
		assert.Contains(t, msg, "30ms")
		assert.Zero(t, pool.Held(), "a cooperative handler releases its slot")
	})

	t.Run("handler ignoring dispatcher limit names the limit and holds a slot until returned", func(t *testing.T) {
		device := newSlowDevice(t)
		device.dispatcher.SetHandlerTimeout(30 * time.Millisecond)
		pool := newShortGracePool(t)
		hub, _ := relayHubSession(t, adminRelayGrant(t), device.daemon(), pool)
		gotCh := make(chan relayed, 1)
		go func() {
			gotCh <- askRelay(t.Context(), hub, relayAsk(1, fleet.RelayClassRead, relayTestSlow))
		}()
		device.awaitSlowCommands(t, 1)
		got := <-gotCh
		assert.Contains(t, got.message, "handler limit")
		assert.Contains(t, got.message, "30ms")
		assert.Contains(t, got.message, "has not stopped")
		require.Equal(t, 1, pool.Held())

		device.release()
		require.Eventually(t, func() bool {
			return pool.Held() == 0
		}, holdWait, 10*time.Millisecond)
	})

	t.Run("streamed rows already sent are kept and cut when handler limit fires mid-walk", func(t *testing.T) {
		device := newRelayDevice(t)
		device.dispatcher.SetHandlerTimeout(60 * time.Millisecond)
		row := rpc.RowRecord{Item: rpc.RawRow(`{"row":1}`)}
		device.serve(t, "show relaystreamlimit", func(ctx context.Context) (*plugin.Response, error) {
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Records{
				Key: "rows",
				Rows: func(yield func(rpc.RowRecord) bool) {
					for range rpc.AnswerBufferThreshold + 2 {
						if !yield(row) {
							return
						}
					}
					<-ctx.Done()
				},
			}}, nil
		})
		hub, _ := relayHubSession(t, adminRelayGrant(t), device.daemon(), newShortGracePool(t))
		got := askRelay(t.Context(), hub, relayAsk(1, fleet.RelayClassRead, "show relaystreamlimit"))
		assert.GreaterOrEqual(t, got.records, rpc.AnswerBufferThreshold+2)
		require.NoError(t, got.err)
		assert.Contains(t, got.message, "handler limit")
		assert.Contains(t, got.message, "60ms")
	})

	t.Run("plugin declared limit names the plugin and its limit", func(t *testing.T) {
		device := newRelayDevice(t)
		device.dispatcher.SetHandlerTimeout(5 * time.Second)
		engineSide, pluginSide := net.Pipe()
		t.Cleanup(func() { _ = engineSide.Close() })
		t.Cleanup(func() { _ = pluginSide.Close() })
		mux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
		t.Cleanup(func() { _ = mux.Close() })
		pconn := ipc.NewMuxPluginConn(mux)
		bridge := rpc.NewDirectBridge()
		t.Cleanup(bridge.CloseCallbacks)
		bridge.SetReady()
		pconn.SetBridge(bridge)

		const testPluginName = "plug-limit-test"
		const testPluginLimit = 30 * time.Millisecond
		proc := process.NewProcess(plugin.PluginConfig{Name: testPluginName})
		proc.SetConn(pconn)
		proc.SetRunning(true)
		cmd := &plugindispatch.RegisteredCommand{
			Name:    "show plugin slow",
			Timeout: testPluginLimit,
			Process: proc,
		}
		require.NoError(t, device.dispatcher.RegisterWithOptions("show relayplugin",
			func(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
				return device.dispatcher.RouteToProcess(ctx, cmd, nil, "*")
			}, "test plugin proxy", plugindispatch.RegisterOptions{ReadOnly: true}))

		pool := newShortGracePool(t)
		hub, _ := relayHubSession(t, adminRelayGrant(t), device.daemon(), pool)
		msg := relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, "show relayplugin"))
		assert.Contains(t, msg, testPluginName)
		assert.Contains(t, msg, testPluginLimit.String())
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

	// MUTATION: omit command.relay auditing or record raw command arguments in Detail.
	t.Run("device records command.relay audit entries without command arguments", func(t *testing.T) {
		memAudit, err := audit.NewMemory(audit.DefaultMaxEntries)
		require.NoError(t, err)
		device := newRelayDevice(t)
		daemon := device.daemon()
		daemon.Audit = func() audit.Recorder { return memAudit }
		const secretArg = "super-secret-arg-do-not-audit"

		grantActive := grantOf(t, "admin", "admin")
		grantReadOnly := grantOf(t, "read-only", "admin", "read-only")
		grantEmpty := RelayGrantOf(nil)
		var grantPtr atomic.Pointer[RelayGrant]
		grantPtr.Store(&grantActive)

		hub, _ := relayHubSession(t, func() RelayGrant { return *grantPtr.Load() }, daemon, newShortGracePool(t))

		// 101: Success under admin grant.
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(101, fleet.RelayClassRead, relayTestRead)))

		// 102: Class denial (mutating command sent with RelayClassRead).
		_ = relayMessage(t, hub, relayAsk(102, fleet.RelayClassRead, relayTestWrite))

		// 103: Bad quotes (refused before dispatch, secretArg must never appear in audit).
		_ = relayMessage(t, hub, fleet.RelayCommandRequest{
			ID: 103, Kind: fleet.RelayKindRun, Class: fleet.RelayClassRead, Actor: "carol",
			Command: `show "` + secretArg, RemainingMilliseconds: 5000,
		})

		// 104: Admission refusal (empty command).
		_ = relayMessage(t, hub, fleet.RelayCommandRequest{
			ID: 104, Kind: fleet.RelayKindRun, Class: fleet.RelayClassRead, Actor: "dave",
			Command: "", RemainingMilliseconds: 5000,
		})

		// 105: Profile denial (mutating command under read-only grant).
		grantPtr.Store(&grantReadOnly)
		_ = relayMessage(t, hub, relayAsk(105, fleet.RelayClassOperate, relayTestWrite))

		// 106: No grant refusal.
		grantPtr.Store(&grantEmpty)
		_ = relayMessage(t, hub, relayAsk(106, fleet.RelayClassRead, relayTestRead))

		entries := memAudit.Query(audit.Filter{Action: audit.ActionCommandRelay})
		require.Len(t, entries, 6)
		for _, entry := range entries {
			assert.Equal(t, managedhub.RelaySurface, entry.Surface)
			assert.Equal(t, audit.ActionCommandRelay, entry.Action)
			assert.NotContains(t, entry.Detail, secretArg, "audit detail must never retain command arguments")
		}
		byOp := make(map[string]audit.Entry, len(entries))
		for _, e := range entries {
			byOp[e.OpID] = e
		}
		assert.Equal(t, audit.OutcomeSuccess, byOp["101"].Outcome)
		assert.Equal(t, audit.OutcomeDenied, byOp["102"].Outcome)
		assert.Equal(t, audit.OutcomeDenied, byOp["103"].Outcome)
		assert.Equal(t, audit.OutcomeError, byOp["104"].Outcome)
		assert.Equal(t, audit.OutcomeDenied, byOp["105"].Outcome)
		assert.Equal(t, audit.OutcomeDenied, byOp["106"].Outcome)
	})
}

func testStreamDispatcher(d *plugindispatch.Dispatcher) plugin.CommandStreamDispatcher {
	return func(ctx context.Context, caller plugin.CallerIdentity, input string, output io.Writer) (bool, error) {
		if !plugindispatch.IsStreamingCommand(input) {
			return false, nil
		}
		line, readErr := d.ReadStreamLine(input, command.StreamRenderingEngine)
		if readErr != nil {
			return true, readErr
		}
		cmdCtx := &plugindispatch.CommandContext{
			Username:       caller.Username,
			RemoteAddr:     caller.RemoteAddr,
			Surface:        caller.Surface,
			Authorizer:     caller.Authorizer,
			Sender:         plugin.OperatorSender(),
			RequestContext: ctx,
		}
		if !d.IsAuthorized(cmdCtx, line.Text(), true) {
			return true, plugin.ErrStreamUnauthorized
		}
		handler, args, err := plugindispatch.GetStreamingHandlerRendered(&line)
		if err != nil {
			return true, err
		}
		if handler == nil {
			return true, errors.New("monitor command not registered")
		}
		return true, handler(ctx, nil, output, caller.Username, args)
	}
}

func registerTestMonitor(t *testing.T, prefix string, h plugindispatch.StreamingHandler) {
	t.Helper()
	plugindispatch.RegisterStreamingHandler(prefix, plugindispatch.OneShotStreamingOnly, h)
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(prefix) })
}

func monitorRelayAsk(id uint64, line string) fleet.RelayCommandRequest {
	return fleet.RelayCommandRequest{
		ID: id, Kind: fleet.RelayKindMonitor, Class: fleet.RelayClassRead, Actor: "alice", Command: line, RemainingMilliseconds: 60_000,
	}
}

func startRelayEventCollector(
	t *testing.T,
	hub fetchSession,
	ackHook func(ev fleet.RelayEvent),
) (events <-chan fleet.RelayEvent, inFlightMax *atomic.Int32) {
	t.Helper()
	eventsCh := make(chan fleet.RelayEvent, 128)
	reqs := make(chan *rpc.Request, 128)
	var inFlight atomic.Int32
	inFlightMax = &atomic.Int32{}

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		for req := range reqs {
			var ev fleet.RelayEvent
			if err := json.Unmarshal(req.Params, &ev); err != nil {
				_ = hub.SendError(t.Context(), req.ID, err.Error())
				continue
			}
			if ackHook != nil && ev.End == fleet.RelayEndUnspecified {
				ackHook(ev)
			}
			inFlight.Add(-1)
			eventsCh <- ev
			_ = hub.SendOK(t.Context(), req.ID)
		}
	}()

	unregister, err := hub.RegisterIndependentRequestHandler(fleet.VerbRelayEvent, func(req *rpc.Request) error {
		cur := inFlight.Add(1)
		for {
			prev := inFlightMax.Load()
			if cur <= prev {
				break
			}
			if inFlightMax.CompareAndSwap(prev, cur) {
				break
			}
		}
		reqs <- req
		return nil
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		unregister()
		close(reqs)
		<-workerDone
	})
	return eventsCh, inFlightMax
}

// TestRelayMonitorEvents covers device-side monitor relay event splitting,
// UTF-8 rune boundary preservation, single-in-flight acknowledgment, non-monitor
// refusals, and the device 4 MiB monitor output limit.
//
// VALIDATES: spec-fleet-9 AC-6, AC-7, AC-8.
// PREVENTS: mid-rune UTF-8 corruption across 16 KiB events, unbounded event
// queueing, or running a non-monitor via RelayKindMonitor.
func TestRelayMonitorEvents(t *testing.T) {
	// MUTATION: cut chunks at exact RelayEventTextMax without RuneStart walk or
	// trailing partial-rune buffering, or allow multiple concurrent CallRPC events.
	t.Run("UTF-8 rune boundaries and one unacknowledged event in flight", func(t *testing.T) {
		const prefix = "monitor test relay utf8"
		// Build payload exceeding 16 KiB with a 3-byte rune straddling 16384 and a
		// 4-byte rune split across two Write calls.
		part1 := strings.Repeat("a", fleet.RelayEventTextMax-1) + "€" + "🚀"[:2]
		part2 := "🚀"[2:] + strings.Repeat("b", 128)
		expected := part1 + part2

		registerTestMonitor(t, prefix, func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ command.ValidatedArgs) error {
			if _, err := io.WriteString(w, part1); err != nil {
				return err
			}
			_, err := io.WriteString(w, part2)
			return err
		})

		device := newRelayDevice(t)
		daemon := device.daemon()
		daemon.Stream = testStreamDispatcher(device.dispatcher)
		hub, _ := relayHubSession(t, relayAdminGrant(t), daemon, newShortGracePool(t))

		firstStarted := make(chan struct{})
		releaseFirst := make(chan struct{})
		var firstOnce sync.Once
		eventsCh, inFlightMax := startRelayEventCollector(t, hub, func(ev fleet.RelayEvent) {
			if ev.Ordinal == 1 {
				firstOnce.Do(func() { close(firstStarted) })
				<-releaseFirst
			}
		})

		answerDone := make(chan relayed, 1)
		go func() {
			answerDone <- askRelay(t.Context(), hub, monitorRelayAsk(1, prefix))
		}()

		select {
		case <-firstStarted:
		case <-time.After(holdWait):
			t.Fatal("first monitor event did not arrive")
		}
		// While first ack is blocked, second chunk must NOT be sent.
		assert.Never(t, func() bool {
			return len(eventsCh) > 0 || inFlightMax.Load() > 1
		}, 120*time.Millisecond, 20*time.Millisecond)
		close(releaseFirst)

		got := <-answerDone
		require.NoError(t, got.err)
		require.Empty(t, got.message)

		var gotText strings.Builder
		var lastOrd uint64
		var terminal fleet.RelayEvent
		for {
			select {
			case ev := <-eventsCh:
				require.NoError(t, ev.Validate())
				assert.Greater(t, ev.Ordinal, lastOrd)
				lastOrd = ev.Ordinal
				if ev.End != fleet.RelayEndUnspecified {
					terminal = ev
					goto done
				}
				assert.LessOrEqual(t, len(ev.Text), fleet.RelayEventTextMax)
				assert.True(t, utf8.ValidString(ev.Text))
				gotText.WriteString(ev.Text)
			case <-time.After(holdWait):
				t.Fatal("timed out waiting for terminal monitor event")
			}
		}
	done:
		assert.Equal(t, fleet.RelayEndCompleted, terminal.End)
		assert.Equal(t, expected, gotText.String())
		assert.Equal(t, int32(1), inFlightMax.Load())
	})

	// MUTATION: allow non-monitor or unknown inner lines to open or emit events.
	t.Run("non-monitor inner lines refused before opening with run fix and denied audit", func(t *testing.T) {
		memAudit, err := audit.NewMemory(audit.DefaultMaxEntries)
		require.NoError(t, err)
		device := newRelayDevice(t)
		daemon := device.daemon()
		daemon.Stream = testStreamDispatcher(device.dispatcher)
		daemon.Audit = func() audit.Recorder { return memAudit }
		hub, _ := relayHubSession(t, relayAdminGrant(t), daemon, newShortGracePool(t))

		eventsCh, _ := startRelayEventCollector(t, hub, nil)

		msgFinite := relayMessage(t, hub, monitorRelayAsk(10, relayTestRead))
		assert.Contains(t, msgFinite, "is not a streaming monitor on this device")
		assert.Contains(t, msgFinite, "request fleet command device "+relayTestDevice+" run")
		assert.Empty(t, device.ran, "finite command must not run via RelayKindMonitor")

		msgUnknown := relayMessage(t, hub, monitorRelayAsk(11, "monitor does not exist"))
		assert.Contains(t, msgUnknown, "is not a streaming monitor on this device")
		assert.Contains(t, msgUnknown, "request fleet command device "+relayTestDevice+" run")

		assert.Empty(t, eventsCh)
		entries := memAudit.Query(audit.Filter{Action: audit.ActionCommandRelay})
		require.Len(t, entries, 2)
		for _, entry := range entries {
			assert.Equal(t, audit.OutcomeDenied, entry.Outcome)
		}
	})

	// MUTATION: report every error of the last event in sendTerminalEvent.
	t.Run("a monitor the hub canceled reports no connection fault", func(t *testing.T) {
		const prefix = "monitor test relay canceled"
		registerTestMonitor(t, prefix, func(ctx context.Context, _ plugindispatch.Runtime, _ io.Writer, _ string, _ command.ValidatedArgs) error {
			<-ctx.Done()
			return ctx.Err()
		})
		logged := captureLog(t)
		device := newRelayDevice(t)
		daemon := device.daemon()
		daemon.Stream = testStreamDispatcher(device.dispatcher)
		pool := newTestRelayPool(t)
		hub, stop := relayHubSession(t, relayAdminGrant(t), daemon, pool)

		// The hub forgets a monitor when its operator stops it, so it refuses the
		// last event of that monitor.
		ends := make(chan *rpc.Request, 1)
		unregister, err := hub.RegisterIndependentRequestHandler(fleet.VerbRelayEvent, func(req *rpc.Request) error {
			ends <- req
			return nil
		})
		require.NoError(t, err)
		defer unregister()

		got := askRelay(t.Context(), hub, monitorRelayAsk(30, prefix))
		require.NoError(t, got.err)
		require.Empty(t, got.message)
		require.NoError(t, cancelRelay(t, hub, 30))
		select {
		case req := <-ends:
			require.NoError(t, hub.SendError(t.Context(), req.ID, "unknown relay monitor operation"))
		case <-time.After(holdWait):
			t.Fatal("the device did not end the monitor")
		}
		awaitReleased(t, pool) // the worker handled the refusal
		stop()
		assert.NotContains(t, logged.String(), "could not send its hub")
	})

	// MUTATION: ignore 4 MiB monitor output budget on the device.
	t.Run("device 4 MiB monitor output cap sends truncated end", func(t *testing.T) {
		const prefix = "monitor test relay cap"
		chunk := strings.Repeat("x", fleet.RelayEventTextMax)
		registerTestMonitor(t, prefix, func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ command.ValidatedArgs) error {
			for range 300 {
				if _, err := io.WriteString(w, chunk); err != nil {
					return err
				}
			}
			return nil
		})

		memAudit, err := audit.NewMemory(audit.DefaultMaxEntries)
		require.NoError(t, err)
		device := newRelayDevice(t)
		daemon := device.daemon()
		daemon.Stream = testStreamDispatcher(device.dispatcher)
		daemon.Audit = func() audit.Recorder { return memAudit }
		hub, _ := relayHubSession(t, relayAdminGrant(t), daemon, newShortGracePool(t))

		eventsCh, _ := startRelayEventCollector(t, hub, nil)
		got := askRelay(t.Context(), hub, monitorRelayAsk(20, prefix))
		require.NoError(t, got.err)
		require.Empty(t, got.message)

		var totalBytes int
		var terminal fleet.RelayEvent
		for {
			select {
			case ev := <-eventsCh:
				if ev.End != fleet.RelayEndUnspecified {
					terminal = ev
					goto capped
				}
				totalBytes += len(ev.Text)
			case <-time.After(holdWait):
				t.Fatal("timed out waiting for truncated monitor event")
			}
		}
	capped:
		assert.Equal(t, fleet.RelayEndTruncated, terminal.End)
		assert.Contains(t, terminal.Detail, "4 MiB")
		assert.LessOrEqual(t, totalBytes, fleet.RelayOutputBytesMax)

		entries := memAudit.Query(audit.Filter{Action: audit.ActionCommandRelay})
		require.Len(t, entries, 1)
		assert.Equal(t, audit.OutcomeError, entries[0].Outcome)
		assert.Contains(t, entries[0].Detail, "4 MiB")
	})
}
