// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: cmd_fleet.go -- handleFleetDisable, which refuses a command of the hub
// Related: relay_command.go -- isRelayedCall

package managed

import (
	"bytes"
	"context"
	"io"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	_ "github.com/ze-software/ze/internal/component/managed/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: AC-19 on the device: `request fleet disable` sent by the hub is
// refused by the command's own handler under an admin grant, with the reason and
// the command to run on the device, the flag and the hub client are left as they
// were, and the same command typed on the device still leaves the fleet.
// PREVENTS: a hub that cuts the connection its answer needs, and a device it can
// then not reach.
//
// MUTATION: answer false from isRelayedCall: the relayed form stops the client.
// Answer true from it: the local form is refused.
func TestRelayedFleetDisableRefused(t *testing.T) {
	store := fleetOpenStore(t,
		map[string]string{zefs.KeyInstanceManaged.Pattern: "true\n"},
		map[string]string{fleetStatusConfigName: fleetStatusConfig})
	statestore.SetStore(store)
	t.Cleanup(func() { statestore.SetStore(nil) })

	stops := 0
	prev := fleetTarget.Swap(&FleetTarget{
		StartClient: neverStarts(t),
		StopClient: func(storeFlag func() error) (ClientState, error) {
			stops++
			return ClientState{Running: true, Connected: true}, storeFlag()
		},
		ClientState: func() ClientState { return ClientState{Running: true, Connected: true} },
	})
	t.Cleanup(func() { fleetTarget.Store(prev) })

	dispatcher := plugindispatch.NewDispatcher()
	require.NoError(t, dispatcher.RegisterWithOptions(pathFleetDisable, handleFleetDisable, "leave the fleet", plugindispatch.RegisterOptions{}))
	admitted, refusal := AdmitRelayCommand(relayRequest(RelayClassOperate, pathFleetDisable), grantOf(t, "admin", "admin"), relayAdmin, dispatcher)
	require.Nil(t, refusal)
	caller := admitted.Caller()

	resp, err := dispatcher.Dispatch(&plugindispatch.CommandContext{
		Username: caller.Username, RemoteAddr: caller.RemoteAddr, Surface: caller.Surface, Authorizer: caller.Authorizer,
	}, pathFleetDisable)

	err = admitted.Refusal(err)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "it would end the connection between this device and its hub")
	assert.Contains(t, err.Error(), "fix: log in to the device, then run: ze request fleet disable")
	require.NotNil(t, resp)
	assert.Equal(t, err.Error(), resp.Error)
	assert.Zero(t, stops, "the hub ended its own connection")
	assert.Equal(t, "true\n", storedManagedFlag(t, store))

	// Each of the two facts is enough alone.
	for _, relayed := range []*plugindispatch.CommandContext{{Surface: managedhub.RelaySurface}, {Username: relayIdentity}} {
		_, err = handleFleetDisable(relayed, command.ValidatedArgs{})
		assert.Error(t, err)
	}
	assert.Zero(t, stops)

	_, err = handleFleetDisable(&plugindispatch.CommandContext{Username: "alice", Surface: "ssh"}, command.ValidatedArgs{})
	require.NoError(t, err)
	assert.Equal(t, 1, stops)
	assert.Equal(t, "false\n", storedManagedFlag(t, store))
}

// TestRelayCommandGrantAndHubScope exercises the full single-device relay
// command path from the hub's dispatcher (`request fleet command device`)
// through `ManagedServer.RelayExecute`, over a live device `relaySession`, to
// the device's dispatcher and back.
//
// VALIDATES: spec-fleet-9 AC-1 (identical device data and hub pipes), AC-2
// (device profile refusal preserved word for word), AC-3 (no grant refused
// with grant line), AC-4 (hub policy denies before reaching device), AC-15
// (state-changing command under run refused naming operate), AC-18
// (`relay-profile read-only` without system authorization runs read and
// refuses operate), AC-25 (HandlerTimeout > RelayDurationMax), `AnswersCallerAtOnce`,
// device-name leaf refusing `run`/`operate`/`help`, streaming-only refusal on
// finite path, and `NewServerDeviceDispatcher`.
func TestRelayCommandGrantAndHubScope(t *testing.T) {
	root := testRoot(t)
	installCA(t, root)
	hubSrv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: root,
		Listeners: []managedhub.ManagedListener{{
			Addr:    "127.0.0.1:0",
			Clients: map[string]string{relayTestDevice: testHubToken},
		}},
		ReadConfig: func(string) ([]byte, error) { return []byte("/* cfg */"), nil },
	})
	require.NoError(t, err)
	require.NoError(t, hubSrv.Start(t.Context()))
	t.Cleanup(hubSrv.Stop)

	// Device dispatcher & sample read/operate commands.
	deviceDisp := plugindispatch.NewDispatcher()
	const (
		devReadCmd   = "show relay sample"
		devWriteCmd  = "request relay sample reset"
		devStreamCmd = "monitor relay stream test"
	)
	var deviceOps atomic.Int32
	require.NoError(t, deviceDisp.RegisterWithOptions(devReadCmd,
		func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			deviceOps.Add(1)
			return plugin.NewResponse(plugin.StatusDone, plugin.Slice[plugin.Map]{
				{"iface": "eth0", "up": true},
				{"iface": "eth1", "up": false},
			}), nil
		}, "sample read", plugindispatch.RegisterOptions{ReadOnly: true}))
	require.NoError(t, deviceDisp.RegisterWithOptions(devWriteCmd,
		func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			deviceOps.Add(1)
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"reset": true}), nil
		}, "sample write", plugindispatch.RegisterOptions{ReadOnly: false}))

	plugindispatch.RegisterStreamingHandler(devStreamCmd, plugindispatch.OneShotStreamingOnly,
		func(context.Context, plugindispatch.Runtime, io.Writer, string, command.ValidatedArgs) error {
			return nil
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(devStreamCmd) })

	// Hub server (loaded with ze-managed-cmd.yang) and policy store.
	hubServer, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(hubServer.Stop)
	hubDisp := hubServer.Dispatcher()

	// Verify AnswersCallerAtOnce and HandlerTimeout > RelayDurationMax.
	for _, cmdPath := range []string{pathFleetCommandDeviceRun, pathFleetCommandDeviceOperate} {
		reg := hubDisp.Lookup(cmdPath)
		require.NotNil(t, reg, cmdPath)
		assert.True(t, reg.AnswersCallerAtOnce, "%s must declare AnswersCallerAtOnce", cmdPath)
		assert.Greater(t, hubDisp.ResolveHandlerTimeout(nil, reg, command.ValidatedArgs{}), fleet.RelayDurationMax, cmdPath)
	}

	// Mutable device grant + local authorizer (nil Store simulates no system authorization block for AC-18).
	var deviceGrant atomic.Pointer[RelayGrant]
	initialGrant := grantOf(t, "admin", "admin", "read-only")
	deviceGrant.Store(&initialGrant)
	var deviceAuth atomic.Pointer[aaa.Authorizer]
	var adminAuth aaa.Authorizer = relayAdmin
	deviceAuth.Store(&adminAuth)

	// Connect simulated managed device session with startRelaySession to hubSrv.
	addr := hubSrv.Addrs()[0].String()
	mc := connectReportCommandClient(t, addr, relayTestDevice)
	t.Cleanup(func() { _ = mc.Close() }) //nolint:errcheck // test teardown

	pool := newTestRelayPool(t)
	cfg := ClientConfig{
		Name:       relayTestDevice,
		RelayPool:  pool,
		RelayGrant: func() RelayGrant { return *deviceGrant.Load() },
		Relay: RelayDaemon{
			Dispatcher: func() *plugindispatch.Dispatcher { return deviceDisp },
			Dispatch: func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
				return deviceDisp.Dispatch(&plugindispatch.CommandContext{
					RequestContext: ctx, Username: caller.Username, RemoteAddr: caller.RemoteAddr,
					Surface: caller.Surface, Authorizer: caller.Authorizer,
				}, line)
			},
			LocalAuthorizer: func() aaa.Authorizer { return *deviceAuth.Load() },
		},
	}
	stopRelay, err := startRelaySession(t.Context(), mc, &cfg, addr)
	require.NoError(t, err)
	t.Cleanup(stopRelay)
	callResyncFetch(t, mc, fleet.ConfigFetchRequest{
		Relay: &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: "admin"},
	})

	// Hub RBAC profiles: full-op (allows both classes on edge-01) and reader-only (only read on edge-01).
	hubStore := authz.NewStore()
	hubStore.AddProfile(authz.Profile{
		Name: "hub-full",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "show fleet device | limit name edge-01"},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "request fleet command device edge-01"},
			},
		},
	})
	hubStore.AddProfile(authz.Profile{
		Name: "hub-reader",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "show fleet device | limit name edge-01"},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "request fleet command device edge-01 run"},
			},
		},
	})
	hubStore.AddProfile(authz.Profile{
		Name: "hub-admin",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Allow},
	})
	hubStore.AssignProfiles("full-user", []string{"hub-full"})
	hubStore.AssignProfiles("read-user", []string{"hub-reader"})
	hubStore.AssignProfiles("admin-user", []string{"hub-admin"})
	hubAuth := authz.StoreAuthorizer{Store: hubStore}

	dispatchHub := func(user string, auth aaa.Authorizer, line string) (*plugin.Response, error) {
		return hubDisp.Dispatch(&plugindispatch.CommandContext{
			Server:         hubServer,
			RequestContext: t.Context(),
			Username:       user,
			Surface:        "ssh",
			Authorizer:     auth,
		}, line)
	}

	// AC-1: run answers device data identically to local device command, and outer hub pipes apply.
	localResp, err := deviceDisp.Dispatch(&plugindispatch.CommandContext{RequestContext: t.Context(), Username: "local", Authorizer: relayAdmin}, devReadCmd)
	require.NoError(t, err)
	localJSON, err := plugin.ResponseJSON(localResp, nil)
	require.NoError(t, err)

	hubResp, err := dispatchHub("full-user", hubAuth, `request fleet command device edge-01 run "`+devReadCmd+`"`)
	require.NoError(t, err)
	hubJSON, err := plugin.ResponseJSON(hubResp, nil)
	require.NoError(t, err)
	assert.JSONEq(t, localJSON, hubJSON)

	countResp, err := dispatchHub("full-user", hubAuth, `request fleet command device edge-01 run "`+devReadCmd+`" | count`)
	require.NoError(t, err)
	countJSON, err := plugin.ResponseJSON(countResp, nil)
	require.NoError(t, err)
	assert.Contains(t, countJSON, "2")

	// Outer | limit is refused because relay commands declare no limit key.
	limitResp, limitErr := dispatchHub("full-user", hubAuth, `request fleet command device edge-01 run "`+devReadCmd+`" | limit name eth0`)
	require.Error(t, limitErr)
	assert.NotNil(t, limitResp)

	// AC-15: state-changing command under `run` is refused naming `operate`; `operate` runs it.
	classResp, err := dispatchHub("full-user", hubAuth, `request fleet command device edge-01 run "`+devWriteCmd+`"`)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, classResp.Status)
	assert.Contains(t, classResp.Error, relayOperateFix+`"`+devWriteCmd+`"`)

	opResp, err := dispatchHub("full-user", hubAuth, `request fleet command device edge-01 operate "`+devWriteCmd+`"`)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, opResp.Status)
	opJSON, err := plugin.ResponseJSON(opResp, nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{"reset":true}`, opJSON)

	// AC-4: hub user without operate class cannot reach device on operate.
	beforeOps := deviceOps.Load()
	deniedHubResp, deniedHubErr := dispatchHub("read-user", hubAuth, `request fleet command device edge-01 operate "`+devWriteCmd+`"`)
	require.ErrorIs(t, deniedHubErr, plugindispatch.ErrUnauthorized)
	require.Equal(t, plugin.StatusError, deniedHubResp.Status)
	assert.Equal(t, beforeOps, deviceOps.Load(), "hub policy denial must not reach device")

	// Streaming-only inner command refused on finite path naming monitor fleet command.
	streamRefused, err := dispatchHub("full-user", hubAuth, `request fleet command device edge-01 run "`+devStreamCmd+`"`)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, streamRefused.Status)
	assert.Contains(t, streamRefused.Error, "monitor fleet command device edge-01 run")
	assert.Equal(t, beforeOps, deviceOps.Load())

	// Device-name leaf refuses run, operate, and help in any letter case.
	for _, reservedLine := range []string{
		`request fleet command device run operate "show fleet"`,
		`request fleet command device operate run "show fleet"`,
		`request fleet command device help run "show fleet"`,
		`request fleet command device run run "show fleet"`,
		`request fleet command device RUN operate "show fleet"`,
		`request fleet command device run operate show fleet`,
	} {
		beforeReserved := deviceOps.Load()
		resp, reservedErr := dispatchHub("admin-user", hubAuth, reservedLine)
		require.Error(t, reservedErr, reservedLine)
		require.NotNil(t, resp, reservedLine)
		assert.Contains(t, resp.Error, "run", reservedLine)
		assert.Contains(t, resp.Error, "operate", reservedLine)
		assert.Contains(t, resp.Error, "help", reservedLine)
		assert.Contains(t, resp.Error, "rename the device", reservedLine)
		assert.Equal(t, beforeReserved, deviceOps.Load(), reservedLine)
	}

	// AC-18 & AC-2: relay-profile read-only with NO system authorization block
	// (StoreAuthorizer{Store: nil} -> built-in SessionStore) runs reads and
	// refuses operate word-for-word as local built-in read-only.
	roGrant := ResolveRelayGrant([]plugin.HubClientConfig{{Name: relayTestDevice, RelayProfile: authz.ReadOnlyProfile}},
		[]string{"admin", authz.ReadOnlyProfile})
	deviceGrant.Store(&roGrant)
	noRBACAuth := authz.StoreAuthorizer{Store: nil}
	var noRBACInterface aaa.Authorizer = noRBACAuth
	deviceAuth.Store(&noRBACInterface)

	roReadResp, err := dispatchHub("full-user", hubAuth, `request fleet command device edge-01 run "`+devReadCmd+`"`)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, roReadResp.Status)

	localDenial, localDenialErr := deviceDisp.Dispatch(&plugindispatch.CommandContext{
		Username: "local-ro", Authorizer: noRBACAuth.BindProfiles([]string{authz.ReadOnlyProfile}),
	}, devWriteCmd)
	require.ErrorIs(t, localDenialErr, plugindispatch.ErrUnauthorized)

	roWriteResp, err := dispatchHub("full-user", hubAuth, `request fleet command device edge-01 operate "`+devWriteCmd+`"`)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, roWriteResp.Status)
	assert.Equal(t, localDenial.Error, roWriteResp.Error)

	// AC-3: device with no relay grant refuses every command naming relay-profile.
	noGrant := ResolveRelayGrant([]plugin.HubClientConfig{{Name: relayTestDevice}}, []string{"admin", authz.ReadOnlyProfile})
	deviceGrant.Store(&noGrant)
	noGrantResp, err := dispatchHub("full-user", hubAuth, `request fleet command device edge-01 run "`+devReadCmd+`"`)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, noGrantResp.Status)
	assert.Contains(t, noGrantResp.Error, "set bus hub client "+relayTestDevice+" relay-profile ")

	// NewServerDeviceDispatcher enforces hub class and works as plugin.CommandDispatcher.JSON.
	deviceGrant.Store(&initialGrant)
	deviceAuth.Store(&adminAuth)
	perDeviceRead := NewServerDeviceDispatcher(hubSrv, relayTestDevice, managedhub.FleetRelayClassRead, nil)
	rendered, err := perDeviceRead.JSON(t.Context(), plugin.CallerIdentity{
		Username:   "full-user",
		Surface:    "web",
		Authorizer: hubAuth,
	}, devReadCmd)
	require.NoError(t, err)
	assert.JSONEq(t, localJSON, rendered.Output)

	perDeviceOp := NewServerDeviceDispatcher(hubSrv, relayTestDevice, managedhub.FleetRelayClassOperate, nil)
	_, err = perDeviceOp.JSON(t.Context(), plugin.CallerIdentity{
		Username:   "read-user",
		Surface:    "web",
		Authorizer: hubAuth,
	}, devWriteCmd)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "permission denied")
}

// VALIDATES: spec-fleet-9 WP8b: relay run and operate registrations attach
// ObserveRefusal and pre-dispatch refusals emit one denied command.relay audit
// entry carrying device, command, class, refusal-kind, and no inner text.
func TestRelayCommandObserverAndRefusalAudit(t *testing.T) {
	root := testRoot(t)
	installCA(t, root)
	hubSrv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: root,
		Listeners: []managedhub.ManagedListener{{
			Addr:    "127.0.0.1:0",
			Clients: map[string]string{relayTestDevice: testHubToken},
		}},
		ReadConfig: func(string) ([]byte, error) { return []byte("/* cfg */"), nil },
	})
	require.NoError(t, err)
	require.NoError(t, hubSrv.Start(t.Context()))
	t.Cleanup(hubSrv.Stop)

	hubServer, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(hubServer.Stop)
	hubDisp := hubServer.Dispatcher()

	runCmd := hubDisp.Lookup(pathFleetCommandDeviceRun)
	require.NotNil(t, runCmd)
	require.NotNil(t, runCmd.ObserveRefusal)
	opCmd := hubDisp.Lookup(pathFleetCommandDeviceOperate)
	require.NotNil(t, opCmd)
	require.NotNil(t, opCmd.ObserveRefusal)

	store := authz.NewStore()
	store.AssignProfiles("ro-user", []string{authz.ReadOnlyProfile})
	roAuth := authz.StoreAuthorizer{Store: store}

	const secretInner = "show secret-arg-never-audited"
	_, dispErr := hubDisp.Dispatch(&plugindispatch.CommandContext{
		Server:     hubServer,
		Username:   "ro-user",
		Surface:    "ssh",
		Authorizer: roAuth,
	}, `request fleet command device `+relayTestDevice+` run "`+secretInner+`"`)
	require.Error(t, dispErr)

	// Invalid device name triggers line refusal and omits Device from audit.
	_, lineErr := hubDisp.Dispatch(&plugindispatch.CommandContext{
		Server:   hubServer,
		Username: "ro-user",
		Surface:  "web",
	}, `request fleet command device run operate "`+secretInner+`"`)
	require.Error(t, lineErr)

	require.NoError(t, hubDisp.WaitRefusals(t.Context()))
	require.NoError(t, hubSrv.Audit().Flush(t.Context()))

	entries, qErr := managedhub.ManagedAuditQuery(managedhub.ResolveFleetDeviceScope(&plugindispatch.CommandContext{}), managedhub.FleetAuditQuery{
		Type: managedhub.FleetAuditCommandRelay,
	})
	require.NoError(t, qErr)
	require.Len(t, entries, 2)

	var foundAuth, foundLine bool
	for _, entry := range entries {
		assert.Equal(t, managedhub.FleetAuditOutcomeDenied, entry.Outcome)
		assert.Equal(t, "ro-user", entry.Actor)
		assert.NotContains(t, entry.Summary, secretInner)
		switch entry.Metadata["refusal-kind"] {
		case "authorization":
			foundAuth = true
			assert.Equal(t, relayTestDevice, entry.Device)
			assert.Equal(t, pathFleetCommandDeviceRun, entry.Metadata["command"])
			assert.Equal(t, "read", entry.Metadata["class"])
			assert.Equal(t, "ssh", entry.Surface)
		case "line":
			foundLine = true
			assert.Empty(t, entry.Device)
			assert.Equal(t, "web", entry.Surface)
		}
	}
	assert.True(t, foundAuth)
	assert.True(t, foundLine)
}

// VALIDATES: spec-fleet-9 WP9: monitor fleet command registers StreamingOnlyRPC
// with ObserveRefusal, enforces session CallerAuthorizer when authorization is
// active, and streams live monitor events over a real session.
func TestRelayMonitorCommand(t *testing.T) {
	root := testRoot(t)
	installCA(t, root)
	hubSrv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: root,
		Listeners: []managedhub.ManagedListener{{
			Addr:    "127.0.0.1:0",
			Clients: map[string]string{relayTestDevice: testHubToken},
		}},
		ReadConfig: func(string) ([]byte, error) { return []byte("/* cfg */"), nil },
	})
	require.NoError(t, err)
	require.NoError(t, hubSrv.Start(t.Context()))
	t.Cleanup(hubSrv.Stop)

	hubServer, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(hubServer.Stop)
	hubDisp := hubServer.Dispatcher()

	monCmd := hubDisp.Lookup(pathMonitorFleetCommandDeviceRun)
	require.NotNil(t, monCmd)
	require.NotNil(t, monCmd.ObserveRefusal)

	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "hub-admin",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Allow},
	})
	store.AssignProfiles("full-user", []string{"hub-admin"})
	fullAuth := authz.StoreAuthorizer{Store: store}
	hubDisp.SetAuthorizer(fullAuth)

	// One-shot dispatch on monitor fleet command returns StreamingOnlyError and
	// invokes ObserveRefusal -> denied command.relay audit entry.
	_, oneShotErr := hubDisp.Dispatch(&plugindispatch.CommandContext{
		Server:     hubServer,
		Username:   "full-user",
		Surface:    "rest",
		Authorizer: fullAuth,
	}, `monitor fleet command device `+relayTestDevice+` run "monitor test cmd"`)
	var streamOnly *plugindispatch.StreamingOnlyError
	require.ErrorAs(t, oneShotErr, &streamOnly)

	// Finite path refuses monitor fleet command inner lines too.
	resp, finiteErr := hubDisp.Dispatch(&plugindispatch.CommandContext{
		Server:     hubServer,
		Username:   "full-user",
		Surface:    "ssh",
		Authorizer: fullAuth,
	}, `request fleet command device `+relayTestDevice+` run "monitor fleet command device `+relayTestDevice+` run \"x\""`)
	require.NoError(t, finiteErr)
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "streaming monitor")

	// Missing stream CallerAuthorizer fails closed while Dispatcher has an authorizer.
	missingLine, readErr := hubDisp.ReadStreamLine(`monitor fleet command device `+relayTestDevice+` run "monitor test cmd"`, command.StreamRenderingEngine)
	require.NoError(t, readErr)
	missingHandler, missingArgs, gErr := plugindispatch.GetStreamingHandlerRendered(&missingLine)
	require.NoError(t, gErr)
	require.NotNil(t, missingHandler)
	var buf bytes.Buffer
	missingAuthErr := missingHandler(t.Context(), hubServer, &buf, "full-user", missingArgs)
	require.Error(t, missingAuthErr)
	assert.Contains(t, missingAuthErr.Error(), "no caller authorizer")
	assert.Empty(t, buf.String())

	require.NoError(t, hubDisp.WaitRefusals(t.Context()))
	require.NoError(t, hubSrv.Audit().Flush(t.Context()))
	entries, qErr := managedhub.ManagedAuditQuery(managedhub.ResolveFleetDeviceScope(&plugindispatch.CommandContext{}), managedhub.FleetAuditQuery{
		Type: managedhub.FleetAuditCommandRelay,
	})
	require.NoError(t, qErr)
	assert.GreaterOrEqual(t, len(entries), 3)

	// With CallerAuthorizer on ctx and a live device monitor registered, events stream end-to-end.
	const monPrefix = "monitor test cmd relay"
	plugindispatch.RegisterStreamingHandler(monPrefix, plugindispatch.OneShotStreamingOnly,
		func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ command.ValidatedArgs) error {
			_, writeErr := io.WriteString(w, "live-chunk\n")
			return writeErr
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(monPrefix) })

	deviceDisp := plugindispatch.NewDispatcher()
	addr := hubSrv.Addrs()[0].String()
	mc := connectReportCommandClient(t, addr, relayTestDevice)
	t.Cleanup(func() { _ = mc.Close() }) //nolint:errcheck // test teardown

	grant := grantOf(t, "admin", "admin")
	stopRelay, err := startRelaySession(t.Context(), mc, &ClientConfig{
		Name:       relayTestDevice,
		RelayPool:  newTestRelayPool(t),
		RelayGrant: func() RelayGrant { return grant },
		Relay: RelayDaemon{
			Dispatcher: func() *plugindispatch.Dispatcher { return deviceDisp },
			Dispatch: func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
				return deviceDisp.Dispatch(&plugindispatch.CommandContext{
					RequestContext: ctx, Username: caller.Username, RemoteAddr: caller.RemoteAddr,
					Surface: caller.Surface, Authorizer: caller.Authorizer,
				}, line)
			},
			Stream:          testStreamDispatcher(deviceDisp),
			LocalAuthorizer: func() aaa.Authorizer { return relayAdmin },
		},
	}, addr)
	require.NoError(t, err)
	t.Cleanup(stopRelay)
	callResyncFetch(t, mc, fleet.ConfigFetchRequest{
		Relay: &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: "admin"},
	})

	streamLine, readErr := hubDisp.ReadStreamLine(`monitor fleet command device `+relayTestDevice+` run "`+monPrefix+`"`, command.StreamRenderingEngine)
	require.NoError(t, readErr)
	streamHandler, streamArgs, gErr := plugindispatch.GetStreamingHandlerRendered(&streamLine)
	require.NoError(t, gErr)
	require.NotNil(t, streamHandler)
	streamCtx := plugin.WithCallerAuthorizer(t.Context(), fullAuth)
	require.NoError(t, streamHandler(streamCtx, hubServer, &buf, "full-user", streamArgs))
	assert.Equal(t, "live-chunk\n", buf.String())

	// Explicit policy-free daemon (!HasAuthorizer()) allows streaming without CallerAuthorizer.
	buf.Reset()
	hubDisp.SetAuthorizer(nil)
	require.False(t, hubDisp.HasAuthorizer())
	require.NoError(t, streamHandler(t.Context(), hubServer, &buf, "full-user", streamArgs))
	assert.Equal(t, "live-chunk\n", buf.String())
}
