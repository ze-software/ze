// Design: docs/architecture/fleet-config.md -- what the hub knows of the command relay of a device
// Related: managed_relay_state.go -- the state under test
// Related: managed_alarms_wiring_test.go -- startAlarmWiringTestServer and findOpenAlarm

package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config/storage"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// relayTestProfile is the profile the device of these tests grants.
const relayTestProfile = "noc"

func relayGranted() *fleet.RelayAdvertisement {
	return &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: relayTestProfile}
}

func relayNone() *fleet.RelayAdvertisement {
	return &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantNone}
}

// callRelayTestRPC sends one request as a device and answers the hub's error.
func callRelayTestRPC(t *testing.T, mc *rpc.MuxConn, verb string, payload any) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err := mc.CallRPC(ctx, verb, payload)
	return err
}

// relayStateOfDevice reads what s keeps for the first test device.
func relayStateOfDevice(t *testing.T, s *ManagedServer) ManagedRelayState {
	t.Helper()
	device, err := s.registryDevice(testClientName)
	require.NoError(t, err)
	return device.Relay
}

// relayTestSession admits the first test device over a pipe nobody reads.
func relayTestSession(t *testing.T, s *ManagedServer) *rpc.MuxConn {
	t.Helper()
	hubEnd, deviceEnd := net.Pipe()
	mc := rpc.NewMuxConn(rpc.NewConn(hubEnd, hubEnd))
	t.Cleanup(func() {
		_ = mc.Close()        //nolint:errcheck // test teardown
		_ = hubEnd.Close()    //nolint:errcheck // test teardown
		_ = deviceEnd.Close() //nolint:errcheck // test teardown
	})
	require.NoError(t, s.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), mc))
	return mc
}

// TestRelayAuditAndCapabilities covers what the hub keeps of the relay of a
// device, and the alarm it derives from it.
//
// VALIDATES: spec-fleet-9 AC-9 -- the state is read from a fetch and from a
// ping, an absent one leaves the device without the relay and its configuration
// channel intact, and the last state survives a disconnect and a restart.
// AC-13 -- relay-not-granted opens only on a stated absence, stays open and
// shown while the device is offline and after a restart, and clears on a grant.
// PREVENTS: a hub that shows a grant an older device cannot serve, one that
// writes a record on each ping, and an alarm on every device of an older build.
func TestRelayAuditAndCapabilities(t *testing.T) {
	// MUTATION: skip recordRelayState on either verb, or record a ping that
	// carries no state.
	t.Run("a fetch and a ping state it", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		require.Equal(t, ManagedRelayState{}, relayStateOfDevice(t, srv), "a device that never connected")

		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		served := fetch(t, mc, "")
		assert.NotEmpty(t, served.Version, "a device without the relay still gets its configuration")
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayUnsupported}, relayStateOfDevice(t, srv))

		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))
		granted := ManagedRelayState{Grant: ManagedRelayGranted, Version: fleet.RelayVersion, Profile: relayTestProfile}
		assert.Equal(t, granted, relayStateOfDevice(t, srv))

		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{}))
		assert.Equal(t, granted, relayStateOfDevice(t, srv), "a ping that states nothing changes nothing")

		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{Relay: relayNone()}))
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayNotGranted, Version: fleet.RelayVersion}, relayStateOfDevice(t, srv))

		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{}))
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayUnsupported}, relayStateOfDevice(t, srv),
			"a fetch that states nothing is one of a device that cannot relay")
	})

	// MUTATION: answer an advertisement that Validate refuses with an error, or
	// keep the state before it.
	t.Run("a state this hub cannot read", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))

		later := map[string]any{"relay": map[string]any{"version": 9, "grant": "later"}}
		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, later), "the device keeps its session")
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayUnsupported}, relayStateOfDevice(t, srv))
	})

	// MUTATION: move the call in handleRequest below the answer of a failed read.
	t.Run("a fetch the hub cannot serve", func(t *testing.T) {
		srv, err := NewManagedServer(ManagedServerConfig{
			Authority:  newTestCA(t),
			Listeners:  []ManagedListener{{Addr: "127.0.0.1:0", Clients: map[string]string{testClientName: testClientSecret}}},
			ReadConfig: func(string) ([]byte, error) { return nil, errors.New("disk failure") },
		})
		require.NoError(t, err)
		require.NoError(t, srv.Start(t.Context()))
		t.Cleanup(srv.Stop)
		mc := dialTestClient(t, srv.Addrs()[0].String(), testClientName, testClientSecret)

		require.Error(t, callRelayTestRPC(t, mc, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{Relay: relayGranted()}))

		srv.mu.Lock()
		defer srv.mu.Unlock()
		assert.Equal(t, ManagedRelayGranted, srv.devices[testClientName].Relay.Grant)
	})

	// MUTATION: call dirtyDeviceLocked for an unchanged state, or drop the check
	// of the active session.
	t.Run("the record", func(t *testing.T) {
		store := heldTestStore(t)
		srv := registryWithHistory(t, store)
		mc := recordTestSession(t, srv)
		pending := func() int {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			return len(srv.recordIO.pending)
		}

		require.NoError(t, srv.recordRelayState(testClientName, mc, "ping", relayGranted()))
		require.Equal(t, 1, pending())
		srv.drainDeviceRecords()
		require.NoError(t, srv.recordRelayState(testClientName, mc, "ping", relayGranted()))
		require.Zero(t, pending(), "a ping that repeats the state writes no record")
		require.ErrorContains(t, srv.recordRelayState(testClientName, &rpc.MuxConn{}, "ping", relayNone()), "superseded")

		restarted := registryWithHistory(t, store)
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayGranted, Version: fleet.RelayVersion, Profile: relayTestProfile}, relayStateOfDevice(t, restarted))
	})

	// MUTATION: drop the call of validate in decodeDeviceRecord.
	t.Run("a stored state", func(t *testing.T) {
		for relay, valid := range map[string]bool{
			``:                                 true,
			`,"relay":{"grant":"unsupported"}`: true,
			`,"relay":{"grant":"not-granted","version":1}`:           true,
			`,"relay":{"grant":"granted","version":1,"profile":"a"}`: true,
			`,"relay":{"grant":"granted","version":1}`:               false,
			`,"relay":{"grant":"not-granted"}`:                       false,
			`,"relay":{"grant":"unsupported","version":1}`:           false,
			`,"relay":{"version":1}`:                                 false,
			`,"relay":{"grant":"later","version":1}`:                 false,
		} {
			_, err := decodeDeviceRecord(testClientName, []byte(`{"name":"`+testClientName+`"`+relay+`}`))
			assert.Equal(t, valid, err == nil, "%s: %v", relay, err)
		}
	})

	// MUTATION: open the kind on ManagedRelayUnsupported or ManagedRelayUnknown,
	// give it device-offline as a cause, or drop dev.relay from ReconcileStartup.
	t.Run("the alarm", func(t *testing.T) {
		const kind = "relay-not-granted"
		clk := sim.NewFakeClock(time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC))
		store := storage.CreateMemory()
		clients := map[string]string{testClientName: testClientSecret}
		start := func() *ManagedServer {
			return startAlarmWiringTestServer(t, store, clk, plugin.DefaultHubHistoryConfig(), alarmWiringTestConfig(), clients)
		}
		find := func(kind string) (AlarmOccurrence, bool) {
			t.Helper()
			page, err := ManagedAlarmList(allowAllFleetScope(), AlarmListQuery{Device: testClientName})
			require.NoError(t, err)
			return findOpenAlarm(page.Alarms, kind, testClientName, "")
		}
		requireClosed := func(why string) {
			t.Helper()
			_, open := find(kind)
			require.False(t, open, why)
		}

		srv := start()
		requireClosed("before the device said anything")
		mc := relayTestSession(t, srv)
		require.NoError(t, srv.recordRelayState(testClientName, mc, "config-fetch", nil))
		requireClosed("a device that cannot relay")

		require.NoError(t, srv.recordRelayState(testClientName, mc, "config-fetch", relayNone()))
		opened, open := find(kind)
		require.True(t, open)
		assert.Equal(t, AlarmSeverityInformational, opened.Severity)
		assert.Contains(t, opened.Detail, "on the hub: ze config edit client-edge-01.conf, then set bus hub client edge-01 relay-profile read-only, then commit")

		srv.disconnectDevice(testClientName, mc)
		clk.Add(2 * time.Minute)
		srv.Alarms().Tick(clk.Now())
		_, offline := find(AlarmKindDeviceOffline)
		require.True(t, offline)
		shown, open := find(kind)
		require.True(t, open, "the alarm stays open while the device is offline")
		assert.Equal(t, opened.ID, shown.ID)
		assert.Empty(t, shown.HiddenBehind)
		srv.Stop()

		restarted := start()
		kept, open := find(kind)
		require.True(t, open, "the alarm stays open over a restart of the hub")
		assert.Equal(t, opened.ID, kept.ID)

		mc = relayTestSession(t, restarted)
		require.NoError(t, restarted.recordRelayState(testClientName, mc, "config-fetch", relayGranted()))
		requireClosed("the device grants a profile")
		require.NoError(t, restarted.recordRelayState(testClientName, mc, "ping", relayNone()))
		again, open := find(kind)
		require.True(t, open)
		assert.NotEqual(t, opened.ID, again.ID)
		require.NoError(t, restarted.recordRelayState(testClientName, mc, "config-fetch", nil))
		requireClosed("the device went back to software without the relay")
		restarted.disconnectDevice(testClientName, mc)
	})

	// MUTATION: omit recordRelayAudit in RelayExecute or admitHubRelayCaller, or
	// include req.Command text in Summary/Metadata.
	t.Run("the hub audit", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))

		worker := startHubRelayFakeDevice(t, mc, func(ctx context.Context, req *rpc.Request) error {
			if req.Method == fleet.VerbRelayCommand {
				doc := json.RawMessage(`{"uptime":"42s"}`)
				return rpc.WriteDocumentAnswer(mc.AnswerWriter(ctx), req.ID, rpc.AnswerTail{}, doc)
			}
			return mc.SendOK(ctx, req.ID)
		})
		defer worker.stop()

		const secretInnerCmd = "show system uptime secret-token"
		resp, err := srv.RelayExecute(t.Context(), &RelayExecuteRequest{
			Scope:       allowAllFleetScope(),
			Actor:       "alice",
			Surface:     "ssh",
			CommandPath: "request fleet command device run",
			Device:      testClientName,
			Class:       FleetRelayClassRead,
			Command:     secretInnerCmd,
		})
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)

		// Denied by hub policy: writes denied command.relay entry with zero inner line and sends nothing.
		denyStore := authz.NewStore()
		denyStore.AddProfile(authz.Profile{
			Name: "ro",
			Run:  authz.Section{Default: authz.Allow},
			Edit: authz.Section{Default: authz.Deny},
		})
		denyStore.AssignProfiles("bob", []string{"ro"})
		denyCtx := &testFleetScopeCtx{auth: authz.StoreAuthorizer{Store: denyStore}, username: "bob"}
		resp, err = srv.RelayExecute(t.Context(), &RelayExecuteRequest{
			Scope:       ResolveFleetDeviceScope(denyCtx),
			Actor:       "bob",
			Surface:     "web",
			CommandPath: "request fleet command device operate",
			Device:      testClientName,
			Class:       FleetRelayClassOperate,
			Command:     "request reload secret-password",
		})
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Zero(t, worker.callsForActor("bob"), "denied attempt must reach nothing on device")

		require.NoError(t, srv.Audit().Flush(t.Context()))
		entries := srv.Audit().Query(allowAllFleetScope(), FleetAuditQuery{Type: FleetAuditCommandRelay})
		require.Len(t, entries, 2)
		// Query returns newest first.
		denied := entries[0]
		allowed := entries[1]
		assert.Equal(t, "bob", denied.Actor)
		assert.Equal(t, FleetAuditOutcomeDenied, denied.Outcome)
		assert.Equal(t, testClientName, denied.Device)
		assert.NotContains(t, denied.Summary, "secret-password")
		assert.NotContains(t, denied.Summary, "request reload")
		for _, v := range denied.Metadata {
			assert.NotContains(t, v, "secret-password")
			assert.NotContains(t, v, "request reload")
		}

		assert.Equal(t, "alice", allowed.Actor)
		assert.Equal(t, FleetAuditOutcomeSuccess, allowed.Outcome)
		assert.NotEmpty(t, allowed.Metadata["op-id"])
		assert.NotContains(t, allowed.Summary, "secret-token")
		for _, v := range allowed.Metadata {
			assert.NotContains(t, v, "secret-token")
			assert.NotContains(t, v, "uptime")
		}
	})
}

type hubRelayFakeDevice struct {
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	reqs   []fleet.RelayCommandRequest
}

func startHubRelayFakeDevice(t *testing.T, mc *rpc.MuxConn, handle func(ctx context.Context, req *rpc.Request) error) *hubRelayFakeDevice {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	f := &hubRelayFakeDevice{
		cancel: cancel,
		done:   make(chan struct{}),
	}
	go f.serve(ctx, mc, handle)
	t.Cleanup(f.stop)
	return f
}

func (f *hubRelayFakeDevice) serve(ctx context.Context, mc *rpc.MuxConn, handle func(ctx context.Context, req *rpc.Request) error) {
	defer close(f.done)
	var handlers sync.WaitGroup
	defer handlers.Wait()
	for {
		select {
		case req, ok := <-mc.Requests():
			if !ok {
				return
			}
			if req.Method == fleet.VerbRelayCommand {
				var parsed fleet.RelayCommandRequest
				if json.Unmarshal(req.Params, &parsed) == nil {
					f.mu.Lock()
					f.reqs = append(f.reqs, parsed)
					f.mu.Unlock()
				}
			}
			handlers.Go(func() {
				_ = handle(ctx, req)
			})
		case <-mc.Done():
			return
		case <-ctx.Done():
			return
		}
	}
}

func (f *hubRelayFakeDevice) stop() {
	f.cancel()
	<-f.done
}

func (f *hubRelayFakeDevice) callsForActor(actor string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for i := range f.reqs {
		if f.reqs[i].Actor == actor {
			count++
		}
	}
	return count
}

// TestRelayAdmissionAndCancel validates hub-side per-device (4) and hub-wide
// (64) concurrency bounds, config-changed push while all slots are busy, fast
// failure for unsupported devices, caller cancellation sending relay-cancel,
// and disconnect cleanup releasing slots cleanly.
//
// VALIDATES: spec-fleet-9 AC-4, AC-5, AC-9, AC-11.
// PREVENTS: runaway hub relay concurrency, blocked config pushes, or leaked
// hub slots across cancellation or disconnect.
func TestRelayAdmissionAndCancel(t *testing.T) {
	t.Run("per-device bound push while full and caller cancel", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))

		entered := make(chan uint64, 8)
		canceled := make(chan uint64, 8)
		pushed := make(chan struct{}, 2)
		release := make(chan struct{})
		releaseOnce := sync.OnceFunc(func() { close(release) })

		worker := startHubRelayFakeDevice(t, mc, func(ctx context.Context, req *rpc.Request) error {
			switch req.Method {
			case fleet.VerbRelayCommand:
				var cmd fleet.RelayCommandRequest
				_ = json.Unmarshal(req.Params, &cmd)
				entered <- cmd.ID
				select {
				case <-release:
				case <-ctx.Done():
				}
				return rpc.WriteDocumentAnswer(mc.AnswerWriter(ctx), req.ID, rpc.AnswerTail{}, json.RawMessage(`{"ok":true}`))
			case fleet.VerbRelayCancel:
				var c fleet.RelayCancelRequest
				_ = json.Unmarshal(req.Params, &c)
				canceled <- c.ID
				return mc.SendOK(ctx, req.ID)
			case fleet.VerbConfigChanged:
				pushed <- struct{}{}
				return mc.SendResult(ctx, req.ID, fleet.ManagedReply{})
			}
			return mc.SendOK(ctx, req.ID)
		})
		defer func() {
			releaseOnce()
			worker.stop()
		}()

		opCtx, opCancel := context.WithCancel(t.Context())
		defer opCancel()
		var wg sync.WaitGroup
		results := make(chan *plugin.Response, 4)
		for range HubRelayMaxPerDevice {
			wg.Go(func() {
				resp, err := srv.RelayExecute(opCtx, &RelayExecuteRequest{
					Scope:       allowAllFleetScope(),
					Actor:       "alice",
					Surface:     "cli",
					CommandPath: "request fleet command device run",
					Device:      testClientName,
					Class:       FleetRelayClassRead,
					Command:     "show version",
				})
				if err == nil {
					results <- resp
				}
			})
		}

		for range HubRelayMaxPerDevice {
			<-entered
		}

		// Fifth request is refused immediately without blocking or reaching device.
		fifth, err := srv.RelayExecute(t.Context(), &RelayExecuteRequest{
			Scope:       allowAllFleetScope(),
			Actor:       "alice",
			Surface:     "cli",
			CommandPath: "request fleet command device run",
			Device:      testClientName,
			Class:       FleetRelayClassRead,
			Command:     "show fifth",
		})
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, fifth.Status)
		assert.Contains(t, fifth.Error, "already has 4 relayed commands in flight")

		// Config push completes immediately while all 4 relay slots are occupied (AC-5).
		srv.NotifyConfigChanged(testClientName)
		select {
		case <-pushed:
		case <-time.After(3 * time.Second):
			t.Fatal("config-changed push stalled behind full relay pool")
		}

		// Canceling caller context ends hub waits, sends relay-cancel, and frees slots.
		opCancel()
		wg.Wait()
		close(results)
		for range HubRelayMaxPerDevice {
			select {
			case <-canceled:
			case <-time.After(3 * time.Second):
				t.Fatal("expected relay-cancel on caller cancellation")
			}
		}

		srv.relay.mu.Lock()
		assert.Zero(t, srv.relay.total)
		assert.Zero(t, srv.relay.perDevice[testClientName])
		srv.relay.mu.Unlock()
	})

	t.Run("hub-wide 64 cap and disconnect cleanup", func(t *testing.T) {
		listeners := make(map[string]string, 20)
		for i := range 20 {
			name := fmt.Sprintf("edge-%02d", i)
			listeners[name] = testClientSecret
		}
		srv, err := NewManagedServer(ManagedServerConfig{
			Authority:  newTestCA(t),
			Listeners:  []ManagedListener{{Addr: "127.0.0.1:0", Clients: listeners}},
			ReadConfig: func(string) ([]byte, error) { return []byte(testClientConfig), nil },
		})
		require.NoError(t, err)
		require.NoError(t, srv.Start(t.Context()))
		t.Cleanup(srv.Stop)

		addr := srv.Addrs()[0].String()
		conns := make([]*rpc.MuxConn, 0, 17)
		workers := make([]*hubRelayFakeDevice, 0, 17)
		entered := make(chan struct{}, 70)
		release := make(chan struct{})
		releaseOnce := sync.OnceFunc(func() { close(release) })

		for i := range 17 {
			name := fmt.Sprintf("edge-%02d", i)
			mc := dialTestClient(t, addr, name, testClientSecret)
			conns = append(conns, mc)
			require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))
			w := startHubRelayFakeDevice(t, mc, func(ctx context.Context, req *rpc.Request) error {
				if req.Method == fleet.VerbRelayCommand {
					entered <- struct{}{}
					select {
					case <-release:
					case <-ctx.Done():
					}
					return rpc.WriteDocumentAnswer(mc.AnswerWriter(ctx), req.ID, rpc.AnswerTail{}, json.RawMessage(`{"ok":true}`))
				}
				return mc.SendOK(ctx, req.ID)
			})
			workers = append(workers, w)
		}
		defer func() {
			releaseOnce()
			for _, w := range workers {
				w.stop()
			}
		}()

		var wg sync.WaitGroup
		opCtx, opCancel := context.WithCancel(t.Context())
		defer opCancel()
		// Occupy 64 total slots across 16 devices (16 * 4 = 64).
		for i := range 16 {
			dev := fmt.Sprintf("edge-%02d", i)
			for range HubRelayMaxPerDevice {
				wg.Go(func() {
					_, _ = srv.RelayExecute(opCtx, &RelayExecuteRequest{
						Scope:       allowAllFleetScope(),
						Actor:       "alice",
						Surface:     "cli",
						CommandPath: "request fleet command device run",
						Device:      dev,
						Class:       FleetRelayClassRead,
						Command:     "show version",
					})
				})
			}
		}
		for range HubRelayMaxTotal {
			<-entered
		}

		// Device 16 (edge-16) has 0/4 per-device slots used, yet hits 64 hub-wide cap.
		capResp, execErr := srv.RelayExecute(t.Context(), &RelayExecuteRequest{
			Scope:       allowAllFleetScope(),
			Actor:       "alice",
			Surface:     "cli",
			CommandPath: "request fleet command device run",
			Device:      "edge-16",
			Class:       FleetRelayClassRead,
			Command:     "show version",
		})
		require.NoError(t, execErr)
		require.Equal(t, plugin.StatusError, capResp.Status)
		assert.Contains(t, capResp.Error, "64 relayed commands are already running on this hub")

		// Disconnect edge-00 while 4 commands are in flight on it; its hub waits return promptly.
		_ = conns[0].Close()
		opCancel()
		wg.Wait()
	})

	t.Run("unsupported device fails fast without sending", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{}))

		var sent atomic.Int32
		worker := startHubRelayFakeDevice(t, mc, func(ctx context.Context, req *rpc.Request) error {
			if req.Method == fleet.VerbRelayCommand {
				sent.Add(1)
			}
			return mc.SendOK(ctx, req.ID)
		})
		defer worker.stop()

		resp, err := srv.RelayExecute(t.Context(), &RelayExecuteRequest{
			Scope:       allowAllFleetScope(),
			Actor:       "alice",
			Surface:     "cli",
			CommandPath: "request fleet command device run",
			Device:      testClientName,
			Class:       FleetRelayClassRead,
			Command:     "show fleet",
		})
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		assert.Contains(t, resp.Error, "does not support command relay")
		assert.Zero(t, sent.Load())
	})
}

// TestRelayAnswerBounds validates the hub-side 4 MiB output cap, early detach,
// cancellation of a rogue/chatty device, preservation of pre-cap records, and
// session survival for subsequent requests.
//
// VALIDATES: spec-fleet-9 AC-7, AC-17.
// PREVENTS: a misbehaving or verbose device exhausting hub memory or stalling
// the managed session.
func TestRelayAnswerBounds(t *testing.T) {
	srv, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))

	canceled := make(chan uint64, 2)
	worker := startHubRelayFakeDevice(t, mc, func(ctx context.Context, req *rpc.Request) error {
		switch req.Method {
		case fleet.VerbRelayCancel:
			var c fleet.RelayCancelRequest
			_ = json.Unmarshal(req.Params, &c)
			canceled <- c.ID
			return mc.SendOK(ctx, req.ID)
		case fleet.VerbRelayCommand:
			var cmd fleet.RelayCommandRequest
			_ = json.Unmarshal(req.Params, &cmd)
			if strings.Contains(cmd.Command, "ok") {
				return rpc.WriteDocumentAnswer(mc.AnswerWriter(ctx), req.ID, rpc.AnswerTail{}, json.RawMessage(`{"healthy":true}`))
			}
			// Stream > 4 MiB (300 rows x 16 KiB = ~4.8 MiB) without enforcing a cap on device side.
			payload := fmt.Sprintf(`{"v":%q}`, strings.Repeat("a", 16*1024))
			return rpc.WriteRecordAnswer(mc.AnswerWriter(ctx), req.ID, rpc.AnswerTail{Key: "rows"}, func(yield func(rpc.RowRecord) bool) {
				row := rpc.RawRow(payload)
				for range 300 {
					if !yield(rpc.RowRecord{Item: &row}) {
						return
					}
				}
			})
		}
		return mc.SendOK(ctx, req.ID)
	})
	defer worker.stop()

	resp, err := srv.RelayExecute(t.Context(), &RelayExecuteRequest{
		Scope:       allowAllFleetScope(),
		Actor:       "alice",
		Surface:     "cli",
		CommandPath: "request fleet command device run",
		Device:      testClientName,
		Class:       FleetRelayClassRead,
		Command:     "show flood",
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	flat, renderErr := plugin.ResponseJSON(resp, nil)
	require.Error(t, renderErr)
	assert.Contains(t, renderErr.Error(), "4 MiB")
	// Pre-cap records were kept beside the cut fault.
	assert.Contains(t, flat, `"rows"`)
	assert.Contains(t, flat, `"errors"`)

	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("hub did not send relay-cancel when detaching past 4 MiB cap")
	}

	// Subsequent command on the same session still succeeds and sees clean slots.
	okResp, okErr := srv.RelayExecute(t.Context(), &RelayExecuteRequest{
		Scope:       allowAllFleetScope(),
		Actor:       "alice",
		Surface:     "cli",
		CommandPath: "request fleet command device run",
		Device:      testClientName,
		Class:       FleetRelayClassRead,
		Command:     "show ok",
	})
	require.NoError(t, okErr)
	require.Equal(t, plugin.StatusDone, okResp.Status)
	okJSON, err := plugin.ResponseJSON(okResp, nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{"healthy":true}`, okJSON)
}

// TestRelayMonitorEvents covers the hub-side monitor relay receiver, consumer
// backpressure, ordinal and session isolation checks, stalled-consumer
// cancellation, and the 4 MiB output cap.
//
// VALIDATES: spec-fleet-9 AC-6, AC-7, AC-8, AC-17.
// PREVENTS: out-of-order or cross-session event injection, unbounded hub buffering,
// or stalled monitor consumers hanging a managed session.
func TestRelayMonitorEvents(t *testing.T) {
	const (
		testMonitorEventCmd  = "monitor event"
		testMonitorRelayPath = "monitor fleet command device run"
	)

	t.Run("live streaming, ordinal validation, cross-session isolation, and caller cancel", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		mc1 := dialTestClient(t, addr, testClientName, testClientSecret)
		mc2 := dialTestClient(t, addr, testClient2Name, testClient2Secret)
		require.NoError(t, callRelayTestRPC(t, mc1, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))
		require.NoError(t, callRelayTestRPC(t, mc2, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))

		canceled := make(chan uint64, 4)
		ready1 := make(chan uint64, 2)
		worker1 := startHubRelayFakeDevice(t, mc1, func(ctx context.Context, req *rpc.Request) error {
			switch req.Method {
			case fleet.VerbRelayCancel:
				var c fleet.RelayCancelRequest
				_ = json.Unmarshal(req.Params, &c)
				canceled <- c.ID
				return mc1.SendOK(ctx, req.ID)
			case fleet.VerbRelayCommand:
				var cmd fleet.RelayCommandRequest
				_ = json.Unmarshal(req.Params, &cmd)
				require.Equal(t, fleet.RelayKindMonitor, cmd.Kind)
				if err := plugin.WriteAnswer(mc1.AnswerWriter(ctx), req.ID, &plugin.Response{Status: plugin.StatusOK}); err != nil {
					return err
				}
				ready1 <- cmd.ID
				return nil
			}
			return mc1.SendOK(ctx, req.ID)
		})
		defer worker1.stop()

		pr, pw := io.Pipe()
		t.Cleanup(func() {
			_ = pr.Close()
			_ = pw.Close()
		})
		streamErr := make(chan error, 1)
		go func() {
			streamErr <- srv.RelayMonitor(t.Context(), &RelayExecuteRequest{
				Scope:       allowAllFleetScope(),
				Actor:       "alice",
				Surface:     "cli",
				CommandPath: testMonitorRelayPath,
				Device:      testClientName,
				Class:       FleetRelayClassRead,
				Command:     testMonitorEventCmd,
			}, pw)
		}()

		var opID uint64
		select {
		case opID = <-ready1:
		case <-time.After(3 * time.Second):
			t.Fatal("device did not receive monitor open")
		}

		// Deliver event 1 and assert consumer receives it live before event 2 exists.
		lineDone := make(chan string, 1)
		go func() {
			buf := make([]byte, 64)
			n, _ := pr.Read(buf)
			lineDone <- string(buf[:n])
		}()
		_, err := mc1.CallRPC(t.Context(), fleet.VerbRelayEvent, fleet.RelayEvent{ID: opID, Ordinal: 1, Text: "ev-1\n"})
		require.NoError(t, err)
		select {
		case got := <-lineDone:
			assert.Equal(t, "ev-1\n", got)
		case <-time.After(3 * time.Second):
			t.Fatal("consumer did not receive live event 1 immediately")
		}

		// Duplicate ordinal, skipped ordinal, unknown opID, and wrong session are all refused.
		err = callRelayTestRPC(t, mc1, fleet.VerbRelayEvent, fleet.RelayEvent{ID: opID, Ordinal: 1, Text: "dup"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ordinal")

		err = callRelayTestRPC(t, mc1, fleet.VerbRelayEvent, fleet.RelayEvent{ID: opID, Ordinal: 3, Text: "skip"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ordinal")

		err = callRelayTestRPC(t, mc1, fleet.VerbRelayEvent, fleet.RelayEvent{ID: opID + 999, Ordinal: 1, Text: "unknown"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown")

		err = callRelayTestRPC(t, mc2, fleet.VerbRelayEvent, fleet.RelayEvent{ID: opID, Ordinal: 2, Text: "cross-session"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown")

		// Terminal event finishes the stream cleanly.
		require.NoError(t, callRelayTestRPC(t, mc1, fleet.VerbRelayEvent, fleet.RelayEvent{ID: opID, Ordinal: 2, End: fleet.RelayEndCompleted}))
		require.NoError(t, <-streamErr)

		// Second stream tests caller cancellation.
		cancelCtx, cancelStream := context.WithCancel(t.Context())
		streamErr2 := make(chan error, 1)
		go func() {
			streamErr2 <- srv.RelayMonitor(cancelCtx, &RelayExecuteRequest{
				Scope:       allowAllFleetScope(),
				Actor:       "alice",
				Surface:     "cli",
				CommandPath: testMonitorRelayPath,
				Device:      testClientName,
				Class:       FleetRelayClassRead,
				Command:     testMonitorEventCmd,
			}, io.Discard)
		}()
		select {
		case opID2 := <-ready1:
			cancelStream()
			select {
			case gotCancelID := <-canceled:
				assert.Equal(t, opID2, gotCancelID)
			case <-time.After(3 * time.Second):
				t.Fatal("hub did not send relay-cancel on caller cancel")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("device did not receive second monitor open")
		}
		require.NoError(t, <-streamErr2)
	})

	t.Run("stalled consumer cancels monitor and unblocks session", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		srv.SetRelayMonitorStallTimeout(50 * time.Millisecond)
		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))

		canceled := make(chan uint64, 2)
		ready := make(chan uint64, 1)
		worker := startHubRelayFakeDevice(t, mc, func(ctx context.Context, req *rpc.Request) error {
			switch req.Method {
			case fleet.VerbRelayCancel:
				var c fleet.RelayCancelRequest
				_ = json.Unmarshal(req.Params, &c)
				canceled <- c.ID
				return mc.SendOK(ctx, req.ID)
			case fleet.VerbRelayCommand:
				var cmd fleet.RelayCommandRequest
				_ = json.Unmarshal(req.Params, &cmd)
				if cmd.Kind == fleet.RelayKindMonitor {
					if err := plugin.WriteAnswer(mc.AnswerWriter(ctx), req.ID, &plugin.Response{Status: plugin.StatusOK}); err != nil {
						return err
					}
					ready <- cmd.ID
					return nil
				}
				return rpc.WriteDocumentAnswer(mc.AnswerWriter(ctx), req.ID, rpc.AnswerTail{}, json.RawMessage(`{"ok":true}`))
			}
			return mc.SendOK(ctx, req.ID)
		})
		defer worker.stop()

		blocked := make(chan struct{})
		releaseWrite := sync.OnceFunc(func() { close(blocked) })
		t.Cleanup(releaseWrite)
		stalledWriter := stallWriter{wait: blocked}

		monErr := make(chan error, 1)
		go func() {
			monErr <- srv.RelayMonitor(t.Context(), &RelayExecuteRequest{
				Scope:       allowAllFleetScope(),
				Actor:       "alice",
				Surface:     "cli",
				CommandPath: testMonitorRelayPath,
				Device:      testClientName,
				Class:       FleetRelayClassRead,
				Command:     testMonitorEventCmd,
			}, stalledWriter)
		}()

		opID := <-ready
		_, evErr := mc.CallRPC(t.Context(), fleet.VerbRelayEvent, fleet.RelayEvent{ID: opID, Ordinal: 1, Text: "stalled"})
		require.Error(t, evErr)
		assert.Contains(t, evErr.Error(), "stalled")

		select {
		case gotCancel := <-canceled:
			assert.Equal(t, opID, gotCancel)
		case <-time.After(3 * time.Second):
			t.Fatal("hub did not send relay-cancel when consumer stalled")
		}

		// The device and the session are free, but the write still runs, and the
		// consumer's stream may be closed as soon as RelayMonitor returns.
		select {
		case err := <-monErr:
			t.Fatalf("RelayMonitor returned while its write to the stalled consumer still ran: %v", err)
		case <-time.After(200 * time.Millisecond):
			// The write ends only with releaseWrite, so the monitor must still wait.
		}

		// Session remains usable after stall cancellation, while the write still blocks.
		resp, execErr := srv.RelayExecute(t.Context(), &RelayExecuteRequest{
			Scope:       allowAllFleetScope(),
			Actor:       "alice",
			Surface:     "cli",
			CommandPath: "request fleet command device run",
			Device:      testClientName,
			Class:       FleetRelayClassRead,
			Command:     "show ok",
		})
		require.NoError(t, execErr)
		assert.Equal(t, plugin.StatusDone, resp.Status)

		releaseWrite()
		err := <-monErr
		require.Error(t, err)
		assert.Contains(t, err.Error(), "stalled")
	})

	t.Run("hub 4 MiB cap truncates monitor stream and sends cancel", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))

		canceled := make(chan uint64, 2)
		ready := make(chan uint64, 1)
		worker := startHubRelayFakeDevice(t, mc, func(ctx context.Context, req *rpc.Request) error {
			switch req.Method {
			case fleet.VerbRelayCancel:
				var c fleet.RelayCancelRequest
				_ = json.Unmarshal(req.Params, &c)
				canceled <- c.ID
				return mc.SendOK(ctx, req.ID)
			case fleet.VerbRelayCommand:
				var cmd fleet.RelayCommandRequest
				_ = json.Unmarshal(req.Params, &cmd)
				if err := plugin.WriteAnswer(mc.AnswerWriter(ctx), req.ID, &plugin.Response{Status: plugin.StatusOK}); err != nil {
					return err
				}
				ready <- cmd.ID
				return nil
			}
			return mc.SendOK(ctx, req.ID)
		})
		defer worker.stop()

		var out bytes.Buffer
		monErr := make(chan error, 1)
		go func() {
			monErr <- srv.RelayMonitor(t.Context(), &RelayExecuteRequest{
				Scope:       allowAllFleetScope(),
				Actor:       "alice",
				Surface:     "cli",
				CommandPath: testMonitorRelayPath,
				Device:      testClientName,
				Class:       FleetRelayClassRead,
				Command:     testMonitorEventCmd,
			}, &out)
		}()

		opID := <-ready
		chunk := strings.Repeat("m", fleet.RelayEventTextMax)
		var rejected error
		for ord := uint64(1); ord <= 300; ord++ {
			rejected = callRelayTestRPC(t, mc, fleet.VerbRelayEvent, fleet.RelayEvent{ID: opID, Ordinal: ord, Text: chunk})
			if rejected != nil {
				break
			}
		}
		require.Error(t, rejected)
		assert.Contains(t, rejected.Error(), "output limit")

		err := <-monErr
		require.Error(t, err)
		assert.Contains(t, err.Error(), "4 MiB")
		assert.LessOrEqual(t, out.Len(), fleet.RelayOutputBytesMax)

		select {
		case gotCancel := <-canceled:
			assert.Equal(t, opID, gotCancel)
		case <-time.After(3 * time.Second):
			t.Fatal("hub did not send relay-cancel when hub 4 MiB monitor cap fired")
		}
	})
}

type stallWriter struct {
	wait <-chan struct{}
}

func (w stallWriter) Write(p []byte) (int, error) {
	<-w.wait
	return len(p), nil
}
