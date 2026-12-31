package server

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestAdHocProcessHandshake verifies that HandleAdHocPluginSession completes
// the 5-stage handshake over a net.Pipe (simulating an SSH channel).
//
// VALIDATES: AC-9 -- ad-hoc plugin session completes 5-stage handshake.
// PREVENTS: Regression where coordinator != nil blocks ad-hoc sessions at barriers.
func TestAdHocProcessHandshake(t *testing.T) {
	t.Parallel()
	synctest.Test(t, testAdHocProcessHandshake)
}

func testAdHocProcessHandshake(t *testing.T) {
	pluginSide, engineSide := net.Pipe()

	// Minimal server with required fields for handshake.
	s := &Server{
		subscriptions: newSubscriptionManager(),
		dispatcher:    dispatch.NewDispatcher(),
		registry:      plugin.NewPluginRegistry(),
		capInjector:   plugin.NewCapabilityInjector(),
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	defer s.cancel()

	// Engine-side: run ad-hoc session handler in goroutine.
	handshakeDone := make(chan error, 1)
	go func() {
		handshakeDone <- s.HandleAdHocPluginSession(s.ctx, adHocTestCaller(), engineSide, engineSide)
	}()

	// Plugin-side: use SDK to drive the 5-stage handshake.
	p := sdk.NewWithConn("test-adhoc", pluginSide)
	defer p.Close() //nolint:errcheck // test cleanup

	// OnStarted runs after ready is acknowledged, but before the event loop
	// answers the engine's runtime-ready receipt. Observe entry, then wait
	// for that exchange to become quiescent before closing the transport.
	handshakeComplete := make(chan struct{})
	p.OnStarted(func(context.Context) error {
		close(handshakeComplete)
		return nil
	})

	runDone := make(chan error, 1)
	go func() {
		runDone <- p.Run(context.Background(), &sdk.Registration{})
	}()

	// Wait for the handshake to complete, then close plugin side.
	select {
	case <-handshakeComplete:
	case <-time.After(5 * time.Second):
		t.Fatal("handshake did not complete in time")
	}
	synctest.Wait()

	// Close triggers shutdown of both sides.
	require.NoError(t, p.Close())

	select {
	case err := <-runDone:
		// SDK Run returns nil or connection-closed error -- both OK.
		_ = err
	case <-time.After(5 * time.Second):
		t.Fatal("SDK Run did not return in time")
	}

	select {
	case err := <-handshakeDone:
		assert.NoError(t, err, "engine-side handshake should complete without error")
	case <-time.After(5 * time.Second):
		t.Fatal("HandleAdHocPluginSession did not return in time")
	}
}

// TestAdHocProcessRuntime verifies that after the handshake, runtime commands
// are dispatched correctly through the ad-hoc session.
//
// VALIDATES: AC-11 -- dispatch-command works after handshake.
// PREVENTS: Regression where ad-hoc sessions don't enter the runtime command loop.
func TestAdHocProcessRuntime(t *testing.T) {
	t.Parallel()

	pluginSide, engineSide := net.Pipe()

	// Server with dispatch-command support.
	s := &Server{
		subscriptions: newSubscriptionManager(),
		dispatcher:    dispatch.NewDispatcher(),
		registry:      plugin.NewPluginRegistry(),
		capInjector:   plugin.NewCapabilityInjector(),
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	defer s.cancel()

	// Engine-side handler.
	handshakeDone := make(chan error, 1)
	go func() {
		handshakeDone <- s.HandleAdHocPluginSession(s.ctx, adHocTestCaller(), engineSide, engineSide)
	}()

	// Plugin-side: SDK with OnStarted callback that sends a dispatch-command.
	p := sdk.NewWithConn("test-runtime", pluginSide)
	defer p.Close() //nolint:errcheck // test cleanup

	var dispatchStatus string
	var dispatchErr error
	var scope *rpc.BusParticipantFilter
	p.OnConfigure(func([]sdk.ConfigSection) error {
		scope = p.ParticipantFilter()
		return nil
	})

	p.OnStarted(func(ctx context.Context) error {
		// Send dispatch-command through the runtime dispatch path.
		// This will likely return "unknown command" since no commands are
		// registered, but proving the RPC round-trips is the test.
		dispatchStatus, _, dispatchErr = p.DispatchCommand(ctx, "test echo hello")
		// Close to trigger shutdown after the test.
		p.Close() //nolint:errcheck // test cleanup
		return nil
	})

	_ = p.Run(context.Background(), &sdk.Registration{
		Sends: []sdk.MessageSendDecl{{Message: "cli:test echo"}},
	})
	require.NotNil(t, scope, "the private session must receive its own Stage 2 projection")
	require.Equal(t, p.InstanceName(), scope.EndpointName)
	require.Len(t, scope.SendRules, 1, "the declared CLI prefix is the whole send surface")
	require.Equal(t, "cli:test echo", scope.SendRules[0].Message)
	require.True(t, scope.SendRules[0].Allowed)

	// The dispatch-command may return an error (unknown command) but the
	// RPC itself should complete -- proving the runtime loop is running.
	if dispatchErr != nil {
		// Error from unknown command is expected and proves the RPC worked.
		assert.Contains(t, dispatchErr.Error(), "command", "error should be about command dispatch")
	} else {
		assert.NotEmpty(t, dispatchStatus, "dispatch should return a status")
	}
}

// TestAdHocInitializerCommandProfile dispatches before OnStarted returns,
// while the engine is still waiting for the SDK's runtime-ready receipt.
func TestAdHocInitializerCommandProfile(t *testing.T) {
	for _, abort := range []bool{false, true} {
		name := "runtime disconnect"
		if abort {
			name = "initializer abort"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { testAdHocInitializerCommandProfile(t, abort) })
		})
	}
}

func testAdHocInitializerCommandProfile(t *testing.T, abort bool) {
	const allowed = "show session summary"
	const undeclared = "show session totals"
	s := &Server{
		subscriptions: newSubscriptionManager(),
		dispatcher:    dispatch.NewDispatcher(),
		registry:      plugin.NewPluginRegistry(),
		capInjector:   plugin.NewCapabilityInjector(),
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	defer s.cancel()
	publishPluginProfileServer(s)
	defer withdrawPluginProfileServer(s)
	s.procManager.Store(process.NewProcessManager(nil))
	s.dispatcher.SetAuthorizer(authz.StoreAuthorizer{Store: authz.NewStore()})
	var ranAllowed, ranUndeclared bool
	opts := dispatch.RegisterOptions{ReadOnly: true}
	require.NoError(t, s.dispatcher.RegisterWithOptions(allowed, handlerMarking(&ranAllowed), "", opts))
	require.NoError(t, s.dispatcher.RegisterWithOptions(undeclared, handlerMarking(&ranUndeclared), "", opts))

	client, engine := net.Pipe()
	defer engine.Close() //nolint:errcheck // test cleanup
	sessionDone := make(chan error, 1)
	go func() { sessionDone <- s.HandleAdHocPluginSession(s.ctx, adHocTestCaller(), engine, engine) }()
	p := sdk.NewWithConn("client-supplied-label", client)
	defer p.Close() //nolint:errcheck // test cleanup
	var endpoint string
	var earlyProfile bool
	var configureScope *rpc.BusParticipantFilter
	p.OnConfigure(func(_ []sdk.ConfigSection) error {
		endpoint = p.InstanceName()
		configureScope = p.ParticipantFilter()
		_, earlyProfile = aaa.LookupPluginCommandProfile(endpoint)
		return nil
	})

	var profile aaa.PluginCommandProfile
	var allowedErr, undeclaredErr, restrictedErr error
	called := make(chan struct{})
	p.OnStarted(func(ctx context.Context) error {
		profile, _ = aaa.LookupPluginCommandProfile(endpoint)
		_, _, allowedErr = p.DispatchCommand(ctx, allowed)
		_, _, undeclaredErr = p.DispatchCommand(ctx, undeclared)
		s.SetBusConfig(plugin.BusConfig{Endpoints: map[string]plugin.BusBlock{
			endpoint: {Send: plugin.BusDirectionBlock{AllowPresent: true, AllowNone: true}},
		}})
		_, _, restrictedErr = p.DispatchCommand(ctx, allowed)
		close(called)
		if abort {
			return errors.New("initializer aborted")
		}
		return nil
	})
	runDone := make(chan error, 1)
	go func() {
		err := p.Run(s.ctx, &sdk.Registration{Sends: []sdk.MessageSendDecl{{Message: "cli:" + allowed}}})
		_ = p.Close() // An initializer that aborts disconnects before acknowledging runtime-ready.
		runDone <- err
	}()

	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("initializer did not finish dispatching")
	}
	require.True(t, strings.HasPrefix(endpoint, "cli-debug-"), "engine-assigned name = %q", endpoint)
	require.NotNil(t, configureScope, "a private SSH endpoint has its own projection outside the managed process table")
	require.Equal(t, endpoint, configureScope.EndpointName)
	require.Len(t, configureScope.SendRules, 1)
	require.Equal(t, "cli:"+allowed, configureScope.SendRules[0].Message)
	require.True(t, configureScope.SendRules[0].Allowed)
	assert.False(t, earlyProfile, "Stage 2 exposed a command profile")
	assert.Equal(t, endpoint, profile.Endpoint)
	assert.Equal(t, []string{allowed}, profile.AllowedPrefixes)
	assert.NoError(t, allowedErr)
	assert.True(t, ranAllowed)
	assert.ErrorContains(t, undeclaredErr, "does not declare sending")
	assert.False(t, ranUndeclared)
	assert.ErrorContains(t, restrictedErr, "send allow-list")
	if !abort {
		synctest.Wait()
		restricted, found := aaa.LookupPluginCommandProfile(endpoint)
		assert.True(t, found, "runtime lost the accepted profile")
		assert.True(t, restricted.AllowNone, "AAA kept permissions removed by the endpoint's bus policy")
		require.NoError(t, p.Close())
	}
	runErr := <-runDone
	sessionErr := <-sessionDone
	if abort {
		assert.ErrorContains(t, runErr, "initializer aborted")
		assert.ErrorContains(t, sessionErr, "handshake incomplete")
	} else {
		assert.NoError(t, sessionErr)
	}
	_, found := aaa.LookupPluginCommandProfile(endpoint)
	assert.False(t, found, "ended session kept its profile")
	_, reserved := s.adHocOwners.Load(endpoint)
	assert.False(t, reserved, "ended session kept its name")
}

func TestAdHocProfileReservationKeepsOwner(t *testing.T) {
	s := &Server{}
	cfg := plugin.PluginConfig{Name: "cli-debug-owner", Internal: true}
	owner, other := process.NewProcess(cfg), process.NewProcess(cfg)
	require.NoError(t, s.reserveAdHocProfileOwner(owner))
	defer s.endAdHocSession(owner)
	require.ErrorContains(t, s.reserveAdHocProfileOwner(other), "already in use")
	s.endAdHocSession(other)
	got, reserved := s.adHocOwners.Load(cfg.Name)
	require.True(t, reserved)
	assert.Same(t, owner, got)

	owner.SetStage(plugin.StageRunning)
	_, found := s.lookupPluginCommandProfile(cfg.Name)
	assert.False(t, found, "a fresh process has no accepted registration")
	owner.SetRegistration(&plugin.PluginRegistration{Name: cfg.Name})
	_, found = s.lookupPluginCommandProfile(cfg.Name)
	assert.False(t, found, "a matching name alone cannot complete Stage 1")
	owner.SetRegistration(&plugin.PluginRegistration{Name: cfg.Name, Done: true})
	profile, found := s.lookupPluginCommandProfile(cfg.Name)
	require.True(t, found)
	assert.True(t, profile.AllowNone, "an accepted registration with no cli: sends must deny every command")

	// A reload can configure the same name before its managed process starts.
	// Neither caller may inherit the other's declaration while both claim it.
	owner.SetRegistration(&plugin.PluginRegistration{Name: cfg.Name, Done: true, Sends: []sdk.MessageSendDecl{{Message: "cli:show summary"}}})
	pm := process.NewProcessManager([]plugin.PluginConfig{cfg})
	s.procManager.Store(pm)
	_, found = s.lookupPluginCommandProfile(cfg.Name)
	assert.False(t, found, "a configured owner already holds this name")
	other.SetRegistration(&plugin.PluginRegistration{Name: cfg.Name, Done: true, Sends: []sdk.MessageSendDecl{{Message: "cli:show totals"}}})
	require.NoError(t, pm.Add(cfg.Name, other))
	_, found = s.lookupPluginCommandProfile(cfg.Name)
	assert.False(t, found, "a managed process cannot lend its profile to the session")
	s.endAdHocSession(owner)
	profile, found = s.lookupPluginCommandProfile(cfg.Name)
	require.True(t, found, "ending the session removed the managed owner's profile")
	assert.Equal(t, []string{"show totals"}, profile.AllowedPrefixes)
	require.ErrorContains(t, s.reserveAdHocProfileOwner(owner), "already in use")
}

// TestNewWithIO verifies that sdk.NewWithIO creates a functional plugin
// that can complete the 5-stage handshake.
//
// VALIDATES: NewWithIO constructor works for non-net.Conn transports.
// PREVENTS: Regression where NewWithIO creates broken MuxConn.
func TestNewWithIO(t *testing.T) {
	t.Parallel()
	synctest.Test(t, testNewWithIO)
}

func testNewWithIO(t *testing.T) {
	pluginSide, engineSide := net.Pipe()

	// Use NewWithIO on the plugin side (simulating SSH channel).
	p := sdk.NewWithIO("test-io", pluginSide, pluginSide)
	defer p.Close() //nolint:errcheck // test cleanup

	// OnStarted precedes the runtime-ready receipt. Wait for the SDK event
	// loop and engine exchange to become quiescent before disconnecting.
	handshakeComplete := make(chan struct{})
	p.OnStarted(func(context.Context) error {
		close(handshakeComplete)
		return nil
	})

	// Minimal server for handshake.
	s := &Server{
		subscriptions: newSubscriptionManager(),
		dispatcher:    dispatch.NewDispatcher(),
		registry:      plugin.NewPluginRegistry(),
		capInjector:   plugin.NewCapabilityInjector(),
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	defer s.cancel()

	// Engine-side: ad-hoc handler.
	handshakeDone := make(chan error, 1)
	go func() {
		handshakeDone <- s.HandleAdHocPluginSession(s.ctx, adHocTestCaller(), engineSide, engineSide)
	}()

	// Plugin-side: run handshake.
	runDone := make(chan error, 1)
	go func() {
		runDone <- p.Run(context.Background(), &sdk.Registration{})
	}()

	select {
	case <-handshakeComplete:
	case <-time.After(5 * time.Second):
		t.Fatal("handshake did not complete in time")
	}
	synctest.Wait()
	require.NoError(t, p.Close())

	select {
	case err := <-runDone:
		_ = err // connection-closed expected
	case <-time.After(5 * time.Second):
		t.Fatal("SDK Run did not return in time")
	}

	select {
	case err := <-handshakeDone:
		assert.NoError(t, err, "NewWithIO plugin should complete handshake")
	case <-time.After(5 * time.Second):
		t.Fatal("HandleAdHocPluginSession did not return in time")
	}
}
