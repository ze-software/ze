// Design: docs/architecture/api/process-protocol.md — what an ad-hoc session's end clears
// Related: adhoc.go — HandleAdHocPluginSession, releaseAdHocRegistrations
// Related: restart.go — releasePluginRegistrationsWithOpenPolicy, releaseOpenPolicyCapabilitiesImmediately

package server

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// errAdHocAbort is what a test session's callback answers to end its own
// handshake.
var errAdHocAbort = errors.New("the session gave up")

func newAdHocTestServer(t *testing.T) *Server {
	t.Helper()
	s := &Server{
		subscriptions: newSubscriptionManager(),
		dispatcher:    dispatch.NewDispatcher(),
		registry:      plugin.NewPluginRegistry(),
		capInjector:   plugin.NewCapabilityInjector(),
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	t.Cleanup(s.cancel)
	return s
}

// runAdHocTestSession drives one whole ad-hoc session over a pipe: prepare sets
// the SDK callbacks, started runs as OnStarted, and the session then
// disconnects. It answers what the SDK's Run and the engine's session handler
// returned. MUST be called inside a synctest bubble: the wait for the
// runtime-ready receipt is the bubble becoming idle, never a sleep.
func runAdHocTestSession(t *testing.T, s *Server, declared *sdk.Registration, prepare func(*sdk.Plugin), started func(name string) error) (runErr, sessionErr error) {
	t.Helper()
	pluginSide, engineSide := net.Pipe()
	sessionDone := make(chan error, 1)
	go func() {
		err := s.HandleAdHocPluginSession(engineSide, engineSide)
		_ = engineSide.Close() // The caller of a session closes its stream.
		sessionDone <- err
	}()

	p := sdk.NewWithConn("client-supplied-label", pluginSide)
	if prepare != nil {
		prepare(p)
	}
	startedDone := make(chan struct{})
	p.OnStarted(func(context.Context) error {
		defer close(startedDone)
		return started(p.InstanceName())
	})
	runDone := make(chan error, 1)
	go func() {
		err := p.Run(s.ctx, declared)
		_ = p.Close() // A session that gives up disconnects.
		runDone <- err
	}()

	select {
	case <-startedDone:
		// The engine is still owed the runtime-ready receipt.
		synctest.Wait()
		_ = p.Close()
		runErr = <-runDone
	case runErr = <-runDone:
	}
	return runErr, <-sessionDone
}

// requireNoAdHocRegistration checks that nothing the session named name
// declared for path and familyName is left.
func requireNoAdHocRegistration(t *testing.T, s *Server, name, path, familyName string) {
	t.Helper()
	require.NotEmpty(t, name, "the session never learned its name, so this test proves nothing")
	assert.Nil(t, s.registry.LookupRegistration(name), "the ended session left its registry row")
	assert.Empty(t, s.registry.LookupCommand(path), "the ended session left its command name taken")
	_, declared := command.ShapeForCommand(path)
	assert.False(t, declared, "the ended session left its declared shape")
	_, known := family.LookupFamily(familyName)
	assert.False(t, known, "the ended session left its runtime family")
	s.stopHooks.mu.Lock()
	hooks := len(s.stopHooks.hooks)
	s.stopHooks.mu.Unlock()
	assert.Zero(t, hooks, "the ended session left its daemon stop hook")
	s.driftMu.Lock()
	driftCount := len(s.driftSubsystems)
	s.driftMu.Unlock()
	assert.Zero(t, driftCount, "the ended session left its drift subsystems")
	_, reserved := s.adHocOwners.Load(name)
	assert.False(t, reserved, "the ended session kept its name")
}

// TestAdHocSessionsInTurnDeclareTheSameCommand runs two ad-hoc sessions one
// after the other over one server. Both declare the same command and family,
// each with its own answer shape, and each reads what the engine holds while it
// runs.
//
// VALIDATES: spec-show-rib-3-sysrib AC-21 for an ad-hoc session: its end takes
// back what it declared.
// PREVENTS: a command an SSH plugin session declared staying taken, under a
// random name that never returns, until the daemon stops.
func TestAdHocSessionsInTurnDeclareTheSameCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const (
			path       = "show adhoc turns"
			familyName = "ipv4/adhoc-turns"
			driftName  = "adhoc-turns-drift"
		)
		s := newAdHocTestServer(t)
		turns := []struct {
			wire  string
			shape command.AnswerShape
		}{
			{wire: rpc.AnswerTypeTable, shape: command.ShapeTab},
			{wire: rpc.AnswerTypeMap, shape: command.ShapeMap},
		}
		names := make(map[string]bool, len(turns))
		for _, turn := range turns {
			var name, owner string
			var shape command.AnswerShape
			var driftRegistered int
			runErr, sessionErr := runAdHocTestSession(t, s, &sdk.Registration{
				Commands:        []rpc.CommandDecl{{Name: path, Shape: turn.wire}},
				Families:        []rpc.FamilyDecl{{Name: familyName, Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 207}},
				DriftSubsystems: []string{driftName},
			}, nil, func(session string) error {
				name = session
				owner = s.registry.LookupCommand(path)
				shape, _ = command.ShapeForCommand(path)
				s.driftMu.Lock()
				driftRegistered = len(s.driftSubsystems)
				s.driftMu.Unlock()
				return nil
			})
			require.NoError(t, runErr, "the session declaring %q was refused", turn.wire)
			require.NoError(t, sessionErr, "the session declaring %q never reached its runtime loop", turn.wire)
			assert.Equal(t, name, owner, "the command belongs to another session")
			assert.Equal(t, turn.shape, shape, "the command carries another session's shape")
			assert.Equal(t, 1, driftRegistered, "Stage 1 never registered the drift subsystem, so this test proves nothing")
			requireNoAdHocRegistration(t, s, name, path, familyName)
			names[name] = true
		}
		assert.Len(t, names, len(turns), "the sessions shared a name, so the second proves nothing")
	})
}

// TestAdHocFailedHandshakeLeavesNoRegistration ends an ad-hoc session's
// handshake after its Stage 1 was accepted: once by refusing its
// configuration, which makes the engine stop the process itself, and once by
// failing its initializer.
//
// VALIDATES: spec-show-rib-3-sysrib AC-21 for an ad-hoc session that never
// reached its runtime loop.
// PREVENTS: the registry row and declarations of a failed handshake staying
// until the daemon stops.
func TestAdHocFailedHandshakeLeavesNoRegistration(t *testing.T) {
	for _, stage := range []struct {
		name    string
		refuses bool // The session refuses Stage 2, rather than failing OnStarted.
	}{
		{name: "configuration refused", refuses: true},
		{name: "initializer failed"},
	} {
		t.Run(stage.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const (
					path       = "show adhoc failure"
					familyName = "ipv4/adhoc-failure"
					driftName  = "adhoc-failure-drift"
				)
				s := newAdHocTestServer(t)
				var name, owner string
				var driftRegistered int
				runErr, sessionErr := runAdHocTestSession(t, s, &sdk.Registration{
					Commands:        []rpc.CommandDecl{{Name: path, Shape: rpc.AnswerTypeTable}},
					Families:        []rpc.FamilyDecl{{Name: familyName, Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 208}},
					DriftSubsystems: []string{driftName},
				}, func(p *sdk.Plugin) {
					p.OnConfigure(func([]sdk.ConfigSection) error {
						name = p.InstanceName()
						owner = s.registry.LookupCommand(path)
						s.driftMu.Lock()
						driftRegistered = len(s.driftSubsystems)
						s.driftMu.Unlock()
						if stage.refuses {
							return errAdHocAbort
						}
						return nil
					})
				}, func(string) error { return errAdHocAbort })
				// A refused configuration is answered to the engine, so Run itself
				// ends on the connection the engine then closes.
				require.Error(t, runErr)
				require.ErrorContains(t, sessionErr, "handshake incomplete")
				require.Equal(t, name, owner, "Stage 1 never registered the command, so this test proves nothing")
				require.Equal(t, 1, driftRegistered, "Stage 1 never registered the drift subsystem, so this test proves nothing")
				requireNoAdHocRegistration(t, s, name, path, familyName)
			})
		})
	}
}

// TestAdHocOpenValidatorEndLeavesNoPolicy ends an ad-hoc session that validates
// OPENs and declared a capability for one peer, from its runtime loop and from
// a failed initializer.
//
// VALIDATES: spec-show-rib-3-sysrib AC-21: the end of an ad-hoc session is a
// final stop, so it leaves no capability and no OPEN-policy record.
// PREVENTS: ze refusing every OPEN of that peer for the life of the daemon,
// waiting for a validator whose random name never returns.
func TestAdHocOpenValidatorEndLeavesNoPolicy(t *testing.T) {
	for _, end := range []struct {
		name   string
		answer error
	}{
		{name: "runtime disconnect"},
		{name: "initializer failed", answer: errAdHocAbort},
	} {
		t.Run(end.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newAdHocTestServer(t)
				var name string
				var declared, validates, owedDuringPublish bool
				s.setCapabilityRestartPreparation(func([]plugin.InjectedCapability) {
					if name != "" && s.openPolicyOwed.owed(name) {
						owedDuringPublish = true
					}
				}, func(context.Context, []plugin.InjectedCapability, string) error {
					return nil
				})
				_, sessionErr := runAdHocTestSession(t, s, &sdk.Registration{}, func(p *sdk.Plugin) {
					p.DeclareCapabilitiesFrom(func([]sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
						return sdk.CapabilityDeclaration{Capabilities: []sdk.CapabilityDecl{{
							Code:     openPolicyRoleCode,
							Encoding: sdk.CapEncodingHex,
							Payload:  openPolicyRoleProv,
							Peers:    []string{openPolicyPeerA},
						}}}, nil
					})
					p.OnValidateOpen(func(*sdk.ValidateOpenInput) *sdk.ValidateOpenOutput {
						return &sdk.ValidateOpenOutput{Accept: true}
					})
				}, func(session string) error {
					name = session
					declared = s.pluginHasPerPeerCapabilities(session)
					if reg := s.registry.LookupRegistration(session); reg != nil {
						validates = reg.WantsValidateOpen
					}
					return end.answer
				})
				if end.answer == nil {
					require.NoError(t, sessionErr)
				} else {
					require.ErrorContains(t, sessionErr, "handshake incomplete")
				}
				require.True(t, declared, "the session declared no per-peer capability, so this test proves nothing")
				require.True(t, validates, "the session validates no OPEN, so this test proves nothing")

				assert.False(t, owedDuringPublish, "release inserted the ad-hoc session into openPolicyOwed before removing its capabilities")
				s.openPolicyOwed.mu.RLock()
				owedMap := s.openPolicyOwed.names
				s.openPolicyOwed.mu.RUnlock()
				assert.Nil(t, owedMap, "ad-hoc session release must never insert into openPolicyOwed")
				assert.False(t, s.openPolicyOwed.owed(name), "the ended session still owes OPEN validation")
				assert.Empty(t, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA),
					"the peer's OPENs wait for a session that never returns")
				assert.Empty(t, s.capInjector.AllCapabilities(), "the ended session left its capability")
			})
		})
	}
}
