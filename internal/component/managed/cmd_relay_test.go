// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: cmd_fleet.go -- handleFleetDisable, which refuses a command of the hub
// Related: relay_command.go -- isRelayedCall

package managed

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	"github.com/ze-software/ze/internal/core/opererr"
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

// VALIDATES: spec-fleet-9 AC-12 & AC-26 (WP12d): group read across label
// targets with offline/denied resilience, read-only enforcement, 4 MiB group
// output cap, 8-in-flight concurrency limit, AnswersCallerAtOnce declarations,
// device help, device/label path-value completion with zero device RPCs and
// reserved-name filtering, label completion first-connected-granting selection
// + `<device>: ` summary prefix, 2-second completion timeout, class limits on
// run vs operate completion, monitor completion, and candidate sanitization.
func TestRelayGroupResult(t *testing.T) {
	root := testRoot(t)
	installCA(t, root)

	// Declare 10 labeled devices (d01..d10) + offline/nogrant/reserved devices.
	clients := make(map[string]string, 14)
	labels := make(map[string]map[string]string, 14)
	var groupDevices []string
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("grp-%02d", i)
		clients[name] = testHubToken
		labels[name] = map[string]string{"rack": "r1"}
		groupDevices = append(groupDevices, name)
	}
	clients["grp-00-offline"] = testHubToken
	labels["grp-00-offline"] = map[string]string{"rack": "r1", "role": "edge"}
	clients["grp-00-nogrant"] = testHubToken
	labels["grp-00-nogrant"] = map[string]string{"rack": "r1"}
	clients["grp-silent"] = testHubToken
	clients["grp-nosupp"] = testHubToken
	clients["run"] = testHubToken
	labels["run"] = map[string]string{"rack": "bad"}
	clients["RUN"] = testHubToken
	clients["operate"] = testHubToken
	labels["operate"] = map[string]string{"rack": "bad"}
	clients["Operate"] = testHubToken
	clients["help"] = testHubToken
	labels["help"] = map[string]string{"rack": "bad"}
	clients["Help"] = testHubToken

	hubSrv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: root,
		Listeners: []managedhub.ManagedListener{{
			Addr:         "127.0.0.1:0",
			Clients:      clients,
			ClientLabels: labels,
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

	// AnswersCallerAtOnce: run, operate, help are true; label run & monitor are false.
	for _, p := range []string{pathFleetCommandDeviceRun, pathFleetCommandDeviceOperate, pathFleetCommandDeviceHelp} {
		reg := hubDisp.Lookup(p)
		require.NotNil(t, reg, p)
		assert.True(t, reg.AnswersCallerAtOnce, "%s must answer caller at once", p)
		assert.True(t, reg.CompleteOnRequest, p)
		assert.True(t, reg.ArgumentCommandLine, p)
		assert.Equal(t, []string{leafRelayDeviceName}, reg.CompletePathValues, p)
	}
	labelReg := hubDisp.Lookup(pathFleetCommandLabelRun)
	require.NotNil(t, labelReg)
	assert.False(t, labelReg.AnswersCallerAtOnce, "group label command creates a task")
	assert.True(t, labelReg.CompleteOnRequest)
	assert.True(t, labelReg.ArgumentCommandLine)
	assert.Equal(t, []string{leafRelayLabel}, labelReg.CompletePathValues)

	monReg := hubDisp.Lookup(pathMonitorFleetCommandDeviceRun)
	require.NotNil(t, monReg)
	assert.False(t, monReg.AnswersCallerAtOnce)
	assert.True(t, monReg.CompleteOnRequest)
	assert.True(t, monReg.ArgumentCommandLine)
	assert.Equal(t, []string{leafRelayDeviceName}, monReg.CompletePathValues)

	// Shared device dispatcher with read, write, streaming, and heavy commands.
	deviceDisp := plugindispatch.NewDispatcher()
	const (
		cmdGroupShow   = "show relay group"
		cmdGroupWrite  = "request relay group reset"
		cmdGroupBig    = "show relay big"
		cmdGroupSlow   = "show relay slow"
		cmdGroupStream = "monitor relay group"
	)
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	var slowGate = make(chan struct{})
	var rpcCalls atomic.Int32
	var candidateMode atomic.Pointer[string]
	defaultMode := "normal"
	candidateMode.Store(&defaultMode)

	require.NoError(t, deviceDisp.RegisterWithOptions(cmdGroupShow,
		func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			// sleep(load-model): synthetic handler latency so concurrent group-read requests overlap and exercise the concurrency bound
			time.Sleep(35 * time.Millisecond)
			inFlight.Add(-1)
			rpcCalls.Add(1)
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"ok": true}), nil
		}, "group show read", plugindispatch.RegisterOptions{ReadOnly: true}))
	require.NoError(t, deviceDisp.RegisterWithOptions(cmdGroupWrite,
		func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			rpcCalls.Add(1)
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"mutated": true}), nil
		}, "group mutating command", plugindispatch.RegisterOptions{ReadOnly: false}))
	bigPayload := strings.Repeat("A", 512*1024)
	require.NoError(t, deviceDisp.RegisterWithOptions(cmdGroupBig,
		func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			rpcCalls.Add(1)
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"blob": bigPayload}), nil
		}, "large read", plugindispatch.RegisterOptions{ReadOnly: true}))
	require.NoError(t, deviceDisp.RegisterWithOptions(cmdGroupSlow,
		func(c *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			rpcCalls.Add(1)
			<-slowGate
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"slow": c != nil}), nil
		}, "slow read", plugindispatch.RegisterOptions{ReadOnly: true}))
	plugindispatch.RegisterStreamingHandler(cmdGroupStream, plugindispatch.OneShotStreamingOnly,
		func(context.Context, plugindispatch.Runtime, io.Writer, string, command.ValidatedArgs) error {
			return nil
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(cmdGroupStream) })

	addr := hubSrv.Addrs()[0].String()
	adminGrant := grantOf(t, "admin", "admin")
	noGrant := ResolveRelayGrant([]plugin.HubClientConfig{{Name: "grp-00-nogrant"}}, []string{"admin"})

	connectDevice := func(name string, grant *RelayGrant, silentComplete bool) {
		mc := connectReportCommandClient(t, addr, name)
		t.Cleanup(func() { _ = mc.Close() })
		pool := newTestRelayPool(t)
		cfg := ClientConfig{
			Name:       name,
			RelayPool:  pool,
			RelayGrant: func() RelayGrant { return *grant },
			Relay: RelayDaemon{
				Dispatcher: func() *plugindispatch.Dispatcher { return deviceDisp },
				Dispatch: func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
					return deviceDisp.Dispatch(&plugindispatch.CommandContext{
						RequestContext: ctx, Username: caller.Username, RemoteAddr: caller.RemoteAddr,
						Surface: caller.Surface, Authorizer: caller.Authorizer,
					}, line)
				},
				Complete: func(ctx context.Context, caller plugin.CallerIdentity, line string, monitor bool) ([]plugindispatch.Completion, error) {
					rpcCalls.Add(1)
					if silentComplete {
						<-ctx.Done()
						return nil, ctx.Err()
					}
					mode := *candidateMode.Load()
					switch mode {
					case "too-many":
						many := make([]plugindispatch.Completion, 1025)
						for i := range many {
							many[i] = plugindispatch.Completion{Value: fmt.Sprintf("cand-%04d", i)}
						}
						return many, nil
					case "dirty":
						return []plugindispatch.Completion{
							{Value: "", ShortHelp: "empty-dropped"},
							{Value: strings.Repeat("x", 257), ShortHelp: "too-long-dropped"},
							{Value: "bad\nline", ShortHelp: "ctrl-dropped"},
							{Value: string([]byte{0xff, 0xfe}), ShortHelp: "utf8-dropped"},
							{Value: "kept-bad-help", ShortHelp: "bad\x00summary"},
							{Value: "kept-good", ShortHelp: "healthy summary"},
						}, nil
					}
					var cands []plugindispatch.Completion
					if monitor {
						if caller.Authorizer == nil || caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, cmdGroupStream, true) {
							cands = append(cands, plugindispatch.Completion{Value: cmdGroupStream, ShortHelp: "stream monitor"})
						}
						return cands, nil
					}
					if caller.Authorizer == nil || caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, cmdGroupShow, true) {
						cands = append(cands, plugindispatch.Completion{Value: cmdGroupShow, ShortHelp: name + " read"})
					}
					if caller.Authorizer == nil || caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, cmdGroupWrite, false) {
						cands = append(cands, plugindispatch.Completion{Value: cmdGroupWrite, ShortHelp: "mutating op"})
					}
					return cands, nil
				},
				Help: func(_ context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
					rpcCalls.Add(1)
					trimmed := strings.TrimSpace(line)
					if trimmed == "" {
						return plugin.NewResponse(plugin.StatusDone, plugin.Map{"commands": []string{cmdGroupShow, cmdGroupWrite}}), nil
					}
					if trimmed == cmdGroupStream || strings.HasPrefix(trimmed, "request fleet command") {
						return plugin.OperatorErrorResponse(opererr.New("unavailable", "forbidden", "show")), nil
					}
					if cmd := deviceDisp.Lookup(trimmed); cmd != nil {
						if caller.Authorizer != nil && !caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, cmd.Name, cmd.ReadOnly) {
							return nil, plugindispatch.ErrUnauthorized
						}
						return plugin.NewResponse(plugin.StatusDone, plugin.Map{"name": cmd.Name, "source": "built-in"}), nil
					}
					return plugin.NewResponse(plugin.StatusDone, plugin.Map{"command": trimmed, "commands": []string{cmdGroupShow}}), nil
				},
				LocalAuthorizer: func() aaa.Authorizer { return relayAdmin },
			},
		}
		stopRelay, sErr := startRelaySession(t.Context(), mc, &cfg, addr)
		require.NoError(t, sErr)
		t.Cleanup(stopRelay)
		adv := fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantNone}
		if grant.profile != "" {
			adv.Grant = fleet.RelayGrantGranted
			adv.Profile = "admin"
		}
		callResyncFetch(t, mc, fleet.ConfigFetchRequest{Relay: &adv})
	}

	// Connect grp-01..grp-10.
	for _, name := range groupDevices {
		connectDevice(name, &adminGrant, false)
	}
	connectDevice("grp-00-nogrant", &noGrant, false)
	// grp-00-offline intentionally not connected.

	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "full-op",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Allow},
	})
	store.AssignProfiles("full-user", []string{"full-op"})
	store.AddProfile(authz.Profile{
		Name: "edge-ro",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Deny},
	})
	store.AssignProfiles("ro-user", []string{"edge-ro"})
	fullAuth := authz.StoreAuthorizer{Store: store}

	// 1. Device & label path-value completion perform 0 device RPCs and exclude reserved names.
	rpcCalls.Store(0)
	fullScope := managedhub.ResolveFleetDeviceScope(&plugindispatch.CommandContext{Username: "full-user", Authorizer: fullAuth})
	devNames, dErr := hubSrv.CompleteRelayDevices(fullScope, managedhub.FleetRelayClassRead)
	require.NoError(t, dErr)
	assert.Zero(t, rpcCalls.Load(), "device name completion must send zero RPCs")
	assert.Contains(t, devNames, "grp-01")
	assert.Contains(t, devNames, "grp-00-offline")
	for _, reserved := range []string{"run", "operate", "help"} {
		assert.NotContains(t, devNames, reserved)
	}

	labelCands, lErr := hubSrv.CompleteRelayLabels(fullScope)
	require.NoError(t, lErr)
	assert.Zero(t, rpcCalls.Load(), "label completion must send zero RPCs")
	assert.Contains(t, labelCands, "rack=r1")
	assert.Contains(t, labelCands, "role=edge")
	// Reserved device label "rack=bad" must also wait on reserved devices? Resolved device checks visibility;
	// verify selected label device picks first CONNECTED GRANTING device (skipping grp-00-nogrant and grp-00-offline):
	picked, selErr := hubSrv.SelectRelayDeviceForLabel(fullScope, "rack=r1")
	require.Nil(t, selErr)
	assert.Equal(t, "grp-01", picked)

	// 2. SanitizeRelayCompletions unit bounds (>1024 refused, bad Value dropped, bad ShortHelp cleared).
	tooMany := make([]plugindispatch.Completion, 1025)
	for i := range tooMany {
		tooMany[i] = plugindispatch.Completion{Value: fmt.Sprintf("v-%d", i)}
	}
	_, tooManyErr := SanitizeRelayCompletions(tooMany)
	require.NotNil(t, tooManyErr)
	assert.Contains(t, tooManyErr.Error(), "1025")

	// 3. Label inner-line completion via Registered dispatcher hits grp-01, sanitizes, and prepends `grp-01: `.
	dirtyMode := "dirty"
	candidateMode.Store(&dirtyMode)
	labelCompItems, compErr := labelReg.CompleteWithContext(&plugindispatch.CommandContext{
		Username:   "full-user",
		Surface:    "ssh",
		Authorizer: fullAuth,
		Selectors:  map[string]string{leafRelayLabel: "rack=r1"},
	}, plugindispatch.ArgCompletionRequest{InnerLine: "kept"})
	candidateMode.Store(&defaultMode)
	require.NoError(t, compErr)
	require.Len(t, labelCompItems, 2)
	assert.Equal(t, plugindispatch.Completion{Value: "kept-bad-help", ShortHelp: "grp-01"}, labelCompItems[0])
	assert.Equal(t, plugindispatch.Completion{Value: "kept-good", ShortHelp: "grp-01: healthy summary"}, labelCompItems[1])

	tooManyMode := "too-many"
	candidateMode.Store(&tooManyMode)
	_, manyCompErr := labelReg.CompleteWithContext(&plugindispatch.CommandContext{
		Username:   "full-user",
		Surface:    "ssh",
		Authorizer: fullAuth,
		Selectors:  map[string]string{leafRelayLabel: "rack=r1"},
	}, plugindispatch.ArgCompletionRequest{InnerLine: ""})
	candidateMode.Store(&defaultMode)
	require.Error(t, manyCompErr)

	// 4. Completion class enforcement: run hides write command, operate includes it, monitor returns monitor-only.
	runReg := hubDisp.Lookup(pathFleetCommandDeviceRun)
	opReg := hubDisp.Lookup(pathFleetCommandDeviceOperate)
	runCands, rErr := runReg.CompleteWithContext(&plugindispatch.CommandContext{
		Username: "full-user", Surface: "ssh", Authorizer: fullAuth,
		Selectors: map[string]string{leafRelayDeviceName: "grp-01"},
	}, plugindispatch.ArgCompletionRequest{InnerLine: ""})
	require.NoError(t, rErr)
	assert.Len(t, runCands, 1)
	assert.Equal(t, cmdGroupShow, runCands[0].Value)

	opCands, oErr := opReg.CompleteWithContext(&plugindispatch.CommandContext{
		Username: "full-user", Surface: "ssh", Authorizer: fullAuth,
		Selectors: map[string]string{leafRelayDeviceName: "grp-01"},
	}, plugindispatch.ArgCompletionRequest{InnerLine: ""})
	require.NoError(t, oErr)
	assert.Len(t, opCands, 2)

	monCands, mErr := monReg.CompleteWithContext(&plugindispatch.CommandContext{
		Username: "full-user", Surface: "ssh", Authorizer: fullAuth,
		Selectors: map[string]string{leafRelayDeviceName: "grp-01"},
	}, plugindispatch.ArgCompletionRequest{InnerLine: ""})
	require.NoError(t, mErr)
	require.Len(t, monCands, 1)
	assert.Equal(t, cmdGroupStream, monCands[0].Value)

	// 5. Device help over hub server.
	helpResp, hErr := hubSrv.RelayHelp(t.Context(), &managedhub.RelayExecuteRequest{
		Scope: fullScope, Actor: "full-user", Surface: "ssh",
		CommandPath: pathFleetCommandDeviceHelp, Device: "grp-01",
		Class: managedhub.FleetRelayClassRead, Command: "",
	})
	require.NoError(t, hErr)
	require.NotNil(t, helpResp)
	assert.Equal(t, plugin.StatusDone, helpResp.Status)

	helpExactResp, heErr := hubSrv.RelayHelp(t.Context(), &managedhub.RelayExecuteRequest{
		Scope: fullScope, Actor: "full-user", Surface: "ssh",
		CommandPath: pathFleetCommandDeviceHelp, Device: "grp-01",
		Class: managedhub.FleetRelayClassRead, Command: cmdGroupShow,
	})
	require.NoError(t, heErr)
	assert.Equal(t, plugin.StatusDone, helpExactResp.Status)

	// 6. ExecuteRelayGroupRead: sorted order (12 targets: grp-00-nogrant, grp-00-offline, grp-01..grp-10),
	//    max 8 concurrent, offline/nogrant keep individual refusals while healthy targets succeed.
	inFlight.Store(0)
	maxInFlight.Store(0)
	grpRes, grpErr := ExecuteRelayGroupRead(t.Context(), hubSrv, fullScope, "full-user", "ssh", "rack=r1", cmdGroupShow)
	require.Nil(t, grpErr)
	require.Len(t, grpRes.Devices, 12)
	assert.Equal(t, "grp-00-nogrant", grpRes.Devices[0].Device)
	assert.Equal(t, plugin.StatusError, grpRes.Devices[0].Status)
	assert.Equal(t, "grp-00-offline", grpRes.Devices[1].Device)
	assert.Equal(t, plugin.StatusError, grpRes.Devices[1].Status)
	for i := 2; i < 12; i++ {
		assert.Equal(t, fmt.Sprintf("grp-%02d", i-1), grpRes.Devices[i].Device)
		assert.Equal(t, plugin.StatusDone, grpRes.Devices[i].Status)
		assert.Contains(t, string(grpRes.Devices[i].Data), `"ok":true`)
	}
	assert.LessOrEqual(t, maxInFlight.Load(), int32(8), "group fan-out must cap concurrency at 8")

	// 7. Read-only enforcement: mutating command under label run is refused per-device.
	mutRes, mutErr := ExecuteRelayGroupRead(t.Context(), hubSrv, fullScope, "full-user", "ssh", "rack=r1", cmdGroupWrite)
	require.Nil(t, mutErr)
	require.Len(t, mutRes.Devices, 12)
	assert.Equal(t, plugin.StatusError, mutRes.Devices[0].Status)
	assert.Contains(t, mutRes.Devices[0].Error, "relay-profile")
	assert.Equal(t, plugin.StatusError, mutRes.Devices[1].Status)
	assert.Contains(t, mutRes.Devices[1].Error, "not connected")
	for _, row := range mutRes.Devices[2:] {
		assert.Equal(t, plugin.StatusError, row.Status)
		assert.Contains(t, row.Error, "operate")
	}

	// 8. 4 MiB total cap across group read truncates overflow device rows cleanly.
	bigRes, bigErr := ExecuteRelayGroupRead(t.Context(), hubSrv, fullScope, "full-user", "ssh", "rack=r1", cmdGroupBig)
	require.Nil(t, bigErr)
	assert.True(t, bigRes.Truncated)
	var sawTruncatedRow bool
	for _, row := range bigRes.Devices {
		if row.Truncated {
			sawTruncatedRow = true
			assert.Empty(t, row.Data)
		}
	}
	assert.True(t, sawTruncatedRow)

	// 9. 2s completion timeout on silent device, plus no-grant, unsupported, and busy refusals.
	connectDevice("grp-silent", &adminGrant, true)

	mcNosupp := connectReportCommandClient(t, addr, "grp-nosupp")
	t.Cleanup(func() { _ = mcNosupp.Close() })
	callResyncFetch(t, mcNosupp, fleet.ConfigFetchRequest{})
	noSuppResp, nsErr := hubSrv.RelayComplete(t.Context(), &managedhub.RelayExecuteRequest{
		Scope: fullScope, Actor: "full-user", Surface: "ssh",
		CommandPath: pathFleetCommandDeviceRun, Device: "grp-nosupp",
		Class: managedhub.FleetRelayClassRead, Command: "sh",
	}, false)
	require.NoError(t, nsErr)
	assert.Equal(t, plugin.StatusError, noSuppResp.Status)
	assert.Contains(t, noSuppResp.Error, "does not support command relay")

	// Reserved device name collides with child verbs in any letter case; never offered or reachable.
	for _, reserved := range []string{"run", "RUN", "Run", "operate", "Operate", "OPERATE", "help", "Help", "HELP"} {
		assert.True(t, managedhub.IsReservedRelayDeviceName(reserved), "expected reserved: %s", reserved)
	}
	assert.False(t, managedhub.IsReservedRelayDeviceName("grp-01"))
	filteredDevNames, filteredErr := hubSrv.CompleteRelayDevices(fullScope, managedhub.FleetRelayClassRead)
	require.NoError(t, filteredErr)
	for _, reserved := range []string{"run", "RUN", "operate", "Operate", "help", "Help"} {
		assert.NotContains(t, filteredDevNames, reserved)
	}

	// Pre-canceled ExecuteRelayGroupRead marks every target canceled cleanly without blocking.
	canceledCtx, cancelGroup := context.WithCancel(t.Context())
	cancelGroup()
	canceledGroupRes, canceledGroupErr := ExecuteRelayGroupRead(canceledCtx, hubSrv, fullScope, "full-user", "ssh", "rack=r1", cmdGroupShow)
	require.Nil(t, canceledGroupErr)
	require.NotNil(t, canceledGroupRes)
	assert.Len(t, canceledGroupRes.Devices, len(groupDevices)+2)
	for _, row := range canceledGroupRes.Devices {
		assert.Equal(t, plugin.StatusError, row.Status)
		assert.Contains(t, row.Error, "canceled before reaching device")
	}

	startTimeout := time.Now()
	silentResp, sErr := hubSrv.RelayComplete(t.Context(), &managedhub.RelayExecuteRequest{
		Scope: fullScope, Actor: "full-user", Surface: "ssh",
		CommandPath: pathFleetCommandDeviceRun, Device: "grp-silent",
		Class: managedhub.FleetRelayClassRead, Command: "sh",
	}, false)
	elapsed := time.Since(startTimeout)
	require.NoError(t, sErr)
	require.NotNil(t, silentResp)
	assert.Equal(t, plugin.StatusError, silentResp.Status)
	assert.Contains(t, silentResp.Error, "grp-silent")
	assert.Contains(t, silentResp.Error, "2s")
	assert.Contains(t, silentResp.Error, "request fleet command device grp-silent help")
	assert.Less(t, elapsed, 4*time.Second)

	noGrantResp, ngErr := hubSrv.RelayComplete(t.Context(), &managedhub.RelayExecuteRequest{
		Scope: fullScope, Actor: "full-user", Surface: "ssh",
		CommandPath: pathFleetCommandDeviceRun, Device: "grp-00-nogrant",
		Class: managedhub.FleetRelayClassRead, Command: "sh",
	}, false)
	require.NoError(t, ngErr)
	assert.Equal(t, plugin.StatusError, noGrantResp.Status)
	assert.Contains(t, noGrantResp.Error, "relay-profile")

	// Occupy all 4 hub device slots on grp-01, then verify completion sees busy refusal.
	rpcCalls.Store(0)
	busyCtx, busyCancel := context.WithCancel(t.Context())
	var busyWG sync.WaitGroup
	busyWG.Add(4)
	runSlow := func() {
		defer busyWG.Done()
		_, _ = hubSrv.RelayExecute(busyCtx, &managedhub.RelayExecuteRequest{
			Scope: fullScope, Actor: "full-user", Surface: "ssh",
			CommandPath: pathFleetCommandDeviceRun, Device: "grp-01",
			Class: managedhub.FleetRelayClassRead, Command: cmdGroupSlow,
		})
	}
	for range 4 {
		go runSlow()
	}
	require.Eventually(t, func() bool { return rpcCalls.Load() >= 4 }, 2*time.Second, 10*time.Millisecond)
	busyCompResp, bErr := hubSrv.RelayComplete(t.Context(), &managedhub.RelayExecuteRequest{
		Scope: fullScope, Actor: "full-user", Surface: "ssh",
		CommandPath: pathFleetCommandDeviceRun, Device: "grp-01",
		Class: managedhub.FleetRelayClassRead, Command: "sh",
	}, false)
	require.NoError(t, bErr)
	assert.Equal(t, plugin.StatusError, busyCompResp.Status)
	assert.Contains(t, busyCompResp.Error, "hub relay busy")
	busyCancel()
	close(slowGate)
	busyWG.Wait()
}
