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
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/events"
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

// gatedConn reads nothing until its gate opens. net.Pipe has no buffer, so the
// engine then stays inside the write of its first answer, the one to Stage 1.
type gatedConn struct {
	net.Conn
	gate <-chan struct{}
}

func (c *gatedConn) Read(p []byte) (int, error) {
	<-c.gate
	return c.Conn.Read(p)
}

// startAdHocTestSession opens an ad-hoc session over a pipe and runs an SDK
// plugin on it, which reads the engine's answers once gate is closed. The
// channels carry what the SDK's Run and the engine's session handler returned.
func startAdHocTestSession(s *Server, gate <-chan struct{}, declared *sdk.Registration, prepare func(*sdk.Plugin)) (p *sdk.Plugin, runDone, sessionDone chan error) {
	pluginSide, engineSide := net.Pipe()
	sessionDone = make(chan error, 1)
	go func() {
		err := s.HandleAdHocPluginSession(s.ctx, adHocTestCaller(), engineSide, engineSide)
		_ = engineSide.Close() // The caller of a session closes its stream.
		sessionDone <- err
	}()

	p = sdk.NewWithConn("client-supplied-label", &gatedConn{Conn: pluginSide, gate: gate})
	if prepare != nil {
		prepare(p)
	}
	runDone = make(chan error, 1)
	go func() {
		err := p.Run(s.ctx, declared)
		_ = p.Close() // A session that gives up disconnects.
		runDone <- err
	}()
	return p, runDone, sessionDone
}

// runHeldAdHocSession drives an ad-hoc session that the engine is expected to
// refuse. It calls held with the session's name while the engine still writes
// its answer to Stage 1: the engine has judged the declaration and the session
// has not ended, so what that declaration registered is there to read. A
// session the engine did not refuse disconnects from its runtime loop. MUST be
// called inside a synctest bubble.
func runHeldAdHocSession(t *testing.T, s *Server, declared *sdk.Registration, prepare func(*sdk.Plugin), held func(name string)) (runErr, sessionErr error) {
	t.Helper()
	gate := make(chan struct{})
	p, runDone, sessionDone := startAdHocTestSession(s, gate, declared, prepare)
	synctest.Wait()

	var names []string
	s.adHocOwners.Range(func(key, _ any) bool {
		if name, ok := key.(string); ok {
			names = append(names, name)
		}
		return true
	})
	if assert.Len(t, names, 1, "one session is open, and it holds its name") {
		held(names[0])
	}

	close(gate)
	synctest.Wait()
	_ = p.Close() // A refused session has closed already.
	return <-runDone, <-sessionDone
}

// runAdHocTestSession drives one whole ad-hoc session over a pipe: prepare sets
// the SDK callbacks, started runs as OnStarted, and the session then
// disconnects. It answers what the SDK's Run and the engine's session handler
// returned. MUST be called inside a synctest bubble: the wait for the
// runtime-ready receipt is the bubble becoming idle, never a sleep.
func runAdHocTestSession(t *testing.T, s *Server, declared *sdk.Registration, prepare func(*sdk.Plugin), started func(name string) error) (runErr, sessionErr error) {
	t.Helper()
	open := make(chan struct{})
	close(open)
	startedDone := make(chan struct{})
	p, runDone, sessionDone := startAdHocTestSession(s, open, declared, func(p *sdk.Plugin) {
		if prepare != nil {
			prepare(p)
		}
		p.OnStarted(func(context.Context) error {
			defer close(startedDone)
			return started(p.InstanceName())
		})
	})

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

const (
	// adHocSend is the command a test session declares it sends.
	adHocSend = "cli:show session"
	// adHocReceive is a message the tests register, so that a declared receive
	// becomes a subscription.
	adHocReceive = "connected:route-change"
)

// adHocOwnDeclaration is a Stage 1 declaration of all that a person's session may
// declare: its sends.
func adHocOwnDeclaration() *sdk.Registration {
	return &sdk.Registration{Sends: []sdk.MessageSendDecl{{Message: adHocSend}}}
}

// adHocRegistrations says what the engine holds of a session. family and
// subscription stay false for a person's session, which may declare neither.
type adHocRegistrations struct {
	row, family, sends, reserved bool
	profile, subscription        bool // A profile exists once the session is ready.
	stopHooks                    int
}

// readAdHocRegistrations reads what s holds of the session named name, and
// whether familyName is registered.
func readAdHocRegistrations(s *Server, name, familyName string) adHocRegistrations {
	var held adHocRegistrations
	held.row = s.registry.LookupRegistration(name) != nil
	_, held.family = family.LookupFamily(familyName)
	held.sends = busCatalogHolds(s, name)
	_, held.reserved = s.adHocOwners.Load(name)
	_, held.profile = s.lookupPluginCommandProfile(name)
	held.subscription = s.subscriptions.processNamed(name) != nil
	held.stopHooks = stopHookCount(s)
	return held
}

func busCatalogHolds(s *Server, name string) bool {
	holds := false
	s.busCatalog.forEach(func(owner string, _ []rpc.MessageSendDecl) {
		if owner == name {
			holds = true
		}
	})
	return holds
}

func stopHookCount(s *Server) int {
	s.stopHooks.mu.Lock()
	defer s.stopHooks.mu.Unlock()
	return len(s.stopHooks.hooks)
}

// assertNothingRegistered checks that s holds nothing that the plugin named
// name declared for path and familyName, and no capability or OPEN policy of
// any plugin. when says at what moment it reads.
func assertNothingRegistered(t *testing.T, s *Server, name, path, familyName, when string) {
	t.Helper()
	assert.Nil(t, s.registry.LookupRegistration(name), "%s: its registry row is held", when)
	assert.Empty(t, s.registry.LookupCommand(path), "%s: its command name is taken", when)
	_, declared := command.ShapeForCommand(path)
	assert.False(t, declared, "%s: its declared shape is held", when)
	_, known := family.LookupFamily(familyName)
	assert.False(t, known, "%s: its runtime family is held", when)
	assert.Zero(t, stopHookCount(s), "%s: its daemon stop hook is held", when)
	driftCount := s.drift.count()
	assert.Zero(t, driftCount, "%s: its drift subsystems are held", when)
	assert.False(t, busCatalogHolds(s, name), "%s: its declared sends are held", when)
	assert.Nil(t, s.subscriptions.processNamed(name), "%s: its subscriptions are held", when)
	s.openPolicyOwed.mu.RLock()
	owedMap := s.openPolicyOwed.names
	s.openPolicyOwed.mu.RUnlock()
	assert.Nil(t, owedMap, "%s: openPolicyOwed was written", when)
	assert.Empty(t, s.capInjector.AllCapabilities(), "%s: its capability is injected", when)
}

// requireNoAdHocRegistration checks that nothing the ended session named name
// declared for path and familyName is left, its name and its command profile
// included.
func requireNoAdHocRegistration(t *testing.T, s *Server, name, path, familyName string) {
	t.Helper()
	require.NotEmpty(t, name, "the session never learned its name, so this test proves nothing")
	assertNothingRegistered(t, s, name, path, familyName, "after the end of the session")
	_, reserved := s.adHocOwners.Load(name)
	assert.False(t, reserved, "the ended session kept its name")
	_, profiled := s.lookupPluginCommandProfile(name)
	assert.False(t, profiled, "the ended session kept its command profile")
}

// TestAdHocSessionsInTurnDeclareTheSameCommand runs ad-hoc sessions one after
// the other over one server. Two declare the same command and family, each with
// its own answer shape and a drift subsystem, and one declares the drift
// subsystem alone. The test reads what the engine holds while each session
// still waits for its answer, and after its end.
//
// The other turns declare a family in each mode, and a receive.
//
// VALIDATES: a person's session declares no command, drift subsystem, family or
// receive, and the refusal takes the whole declaration: nothing of it is
// registered while the session is open or after it.
// PREVENTS: a command an SSH plugin session declared being taken, under a
// random name that never returns; a plugin that a commit starts being refused
// with "family conflict" while a session is open; a subscription that no event
// queue serves.
// MUTATION: return nil at the top of refuseOperatorDeclaration.
func TestAdHocSessionsInTurnDeclareTheSameCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const (
			path       = "show adhoc turns"
			familyName = "ipv4/adhoc-turns"
			driftName  = "adhoc-turns-drift"
		)
		s := newAdHocTestServer(t)
		if _, known := events.LookupMessage(adHocReceive); !known {
			require.NoError(t, events.RegisterMessageDef(events.MessageDef{Namespace: "connected", Name: "route-change"}))
		}
		// The first key that Ze refuses names the refusal, and families is the
		// first key of a declaration, so it has turns of its own.
		families := func(mode string) *sdk.Registration {
			return &sdk.Registration{
				Families: []rpc.FamilyDecl{{Name: familyName, Mode: mode, AFI: uint16(family.AFIIPv4), SAFI: 207}},
				Sends:    []sdk.MessageSendDecl{{Message: adHocSend}},
			}
		}
		turns := []struct {
			declared *sdk.Registration
			refused  string
		}{
			{refused: "commands", declared: &sdk.Registration{
				Commands: []rpc.CommandDecl{{Name: path, Shape: rpc.AnswerTypeTable}}, DriftSubsystems: []string{driftName},
			}},
			{refused: "commands", declared: &sdk.Registration{
				Commands: []rpc.CommandDecl{{Name: path, Shape: rpc.AnswerTypeMap}}, DriftSubsystems: []string{driftName},
			}},
			{refused: "drift-subsystems", declared: &sdk.Registration{DriftSubsystems: []string{driftName}}},
			{refused: "families", declared: families("both")},
			{refused: "families", declared: families("decode")},
			{refused: "families", declared: families("encode")},
			{refused: "receives", declared: &sdk.Registration{
				Sends:    []sdk.MessageSendDecl{{Message: adHocSend}},
				Receives: []sdk.MessageReceiveDecl{{Message: adHocReceive}},
			}},
		}
		names := make(map[string]bool, len(turns))
		for _, turn := range turns {
			var name string
			runErr, sessionErr := runHeldAdHocSession(t, s, turn.declared, nil, func(session string) {
				name = session
				assertNothingRegistered(t, s, name, path, familyName, "while the session is open")
			})
			refusal := "may not declare " + turn.refused + " in a plugin debug session"
			require.ErrorContains(t, runErr, refusal)
			require.ErrorIs(t, sessionErr, dispatch.ErrUnauthorized)
			require.ErrorContains(t, sessionErr, refusal)
			requireNoAdHocRegistration(t, s, name, path, familyName)
			names[name] = true
		}
		assert.Len(t, names, len(turns), "the sessions shared a name, so the later ones prove nothing")
	})
}

// TestAdHocFailedHandshakeLeavesNoRegistration ends an ad-hoc session's
// handshake after its Stage 1 was accepted: once by refusing its
// configuration, which makes the engine stop the process itself, and once by
// failing its initializer. TestAdHocSessionEndTakesBackItsDeclaration ends the
// same session from its runtime loop.
//
// VALIDATES: spec-show-rib-3-sysrib AC-21 for an ad-hoc session that never
// reached its runtime loop: the send, the registry row, the stop hook, the
// command profile and the name it held are gone. A session holds no family and no
// subscription, and TestReleaseWithoutSuccessorLeavesNothing releases a family.
// PREVENTS: the registry row and declarations of a failed handshake staying
// until the daemon stops.
// MUTATION: drop the deferred releaseAdHocRegistrations from
// HandleAdHocPluginSession.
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
				const familyName = "ipv4/adhoc-failure"
				s := newAdHocTestServer(t)
				var name string
				var configured, initialized adHocRegistrations
				runErr, sessionErr := runAdHocTestSession(t, s, adHocOwnDeclaration(), func(p *sdk.Plugin) {
					p.OnConfigure(func([]sdk.ConfigSection) error {
						name = p.InstanceName()
						configured = readAdHocRegistrations(s, name, familyName)
						if stage.refuses {
							return errAdHocAbort
						}
						return nil
					})
				}, func(string) error {
					initialized = readAdHocRegistrations(s, name, familyName)
					return errAdHocAbort
				})
				// A refused configuration is answered to the engine, so Run itself
				// ends on the connection the engine then closes.
				require.Error(t, runErr)
				require.ErrorContains(t, sessionErr, "handshake incomplete")
				held := adHocRegistrations{row: true, sends: true, reserved: true, stopHooks: 1}
				require.Equal(t, held, configured, "Stage 1 never registered the session, so this test proves nothing")
				if !stage.refuses {
					held.profile = true
					require.Equal(t, held, initialized, "the session never became ready, so this test proves nothing")
				}
				requireNoAdHocRegistration(t, s, name, "show adhoc failure", familyName)
			})
		})
	}
}

// TestAdHocOpenValidatorEndLeavesNoPolicy opens an ad-hoc session that
// validates OPENs and declares a capability for one peer, and one that declares
// the capability alone, which Stage 1 does not see. It records every set of
// capabilities the engine publishes while the session is open.
//
// VALIDATES: a person's session validates no OPEN and injects no capability,
// and leaves neither a capability nor an OPEN-policy record behind.
// PREVENTS: ze refusing every OPEN of that peer for the life of the daemon,
// waiting for a validator whose random name never returns.
// MUTATION: return nil at the top of refuseOperatorDeclaration (the first case)
// or of refuseOperatorCapabilities (the second).
func TestAdHocOpenValidatorEndLeavesNoPolicy(t *testing.T) {
	for _, session := range []struct {
		name      string
		validates bool
		refused   string
	}{
		{name: "OPEN validation", validates: true, refused: "declare wants-validate-open"},
		{name: "capability alone", refused: "declare capabilities"},
	} {
		t.Run(session.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newAdHocTestServer(t)
				var name string
				var registeredOpen, owedDuringPublish bool
				var published []plugin.InjectedCapability
				s.setCapabilityRestartPreparation(func(accepted []plugin.InjectedCapability) {
					published = append(published, accepted...)
					if name != "" && s.openPolicyOwed.owed(name) {
						owedDuringPublish = true
					}
				}, func(context.Context, []plugin.InjectedCapability, string) error {
					return nil
				})
				runErr, sessionErr := runHeldAdHocSession(t, s, &sdk.Registration{}, func(p *sdk.Plugin) {
					p.DeclareCapabilitiesFrom(func([]sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
						return sdk.CapabilityDeclaration{Capabilities: []sdk.CapabilityDecl{{
							Code:     openPolicyRoleCode,
							Encoding: sdk.CapEncodingHex,
							Payload:  openPolicyRoleProv,
							Peers:    []string{openPolicyPeerA},
						}}}, nil
					})
					if session.validates {
						p.OnValidateOpen(func(*sdk.ValidateOpenInput) *sdk.ValidateOpenOutput {
							return &sdk.ValidateOpenOutput{Accept: true}
						})
					}
				}, func(open string) {
					name = open
					registeredOpen = s.registry.LookupRegistration(name) != nil
				})
				refusal := "may not " + session.refused + " in a plugin debug session"
				require.ErrorContains(t, runErr, refusal)
				require.ErrorIs(t, sessionErr, dispatch.ErrUnauthorized)
				require.ErrorContains(t, sessionErr, "handshake incomplete")
				require.ErrorContains(t, sessionErr, refusal)
				assert.Equal(t, !session.validates, registeredOpen, "Stage 1 accepts the declaration that asks for no OPEN validation, and no other")

				assert.Empty(t, published, "the engine published a capability of the session")
				assert.False(t, owedDuringPublish, "release inserted the ad-hoc session into openPolicyOwed before removing its capabilities")
				s.openPolicyOwed.mu.RLock()
				owedMap := s.openPolicyOwed.names
				s.openPolicyOwed.mu.RUnlock()
				assert.Nil(t, owedMap, "ad-hoc session release must never insert into openPolicyOwed")
				assert.False(t, s.openPolicyOwed.owed(name), "the ended session still owes OPEN validation")
				assert.Empty(t, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA),
					"the peer's OPENs wait for a session that never returns")
				assert.Empty(t, s.capInjector.AllCapabilities(), "the ended session left its capability")
				requireNoAdHocRegistration(t, s, name, "show adhoc open", "ipv4/adhoc-open")
			})
		})
	}
}

// TestReleaseWithoutSuccessorLeavesNothing gives a plugin that Ze manages the
// declarations a person's session may not make, and releases it the way a
// session is released, with no successor to keep an OPEN policy for. It does so
// for a plugin that never became ready and then for one that ran. The second
// declares the command of the first with another answer shape.
//
// VALIDATES: releasePluginRegistrationsWithOpenPolicy with keepOpenPolicy false
// takes back the command, its shape, the family, the send, the drift subsystem,
// the stop hook and the capability, and never records an owed OPEN policy.
// PREVENTS: that release losing its proof, because no session can declare those
// things any more.
// MUTATION: call releaseOrKeepOpenPolicyCapabilities for both values of
// keepOpenPolicy, or drop withdrawPluginCommands, unregisterDeclaredBusSends,
// unregisterPluginDriftSubsystems, withdrawDeclarationStopHook or
// removePluginFamilies from releasePluginRegistrationsWithOpenPolicy.
func TestReleaseWithoutSuccessorLeavesNothing(t *testing.T) {
	const (
		path       = "show release final"
		familyName = "ipv4/release-final"
	)
	s := newAdHocTestServer(t)
	var name string
	var owedDuringPublish bool
	s.setCapabilityRestartPreparation(func([]plugin.InjectedCapability) {
		if s.openPolicyOwed.owed(name) {
			owedDuringPublish = true
		}
	}, func(context.Context, []plugin.InjectedCapability, string) error {
		return nil
	})
	for _, end := range []struct {
		name  string
		wire  string
		shape command.AnswerShape
		ran   bool
	}{
		{name: "release-final-early", wire: rpc.AnswerTypeTable, shape: command.ShapeTab},
		{name: "release-final-ran", wire: rpc.AnswerTypeMap, shape: command.ShapeMap, ran: true},
	} {
		name = end.name
		proc := process.NewProcess(plugin.PluginConfig{Name: name, Internal: true})
		sink := &engineStartupSink{s: s, proc: proc}
		require.NoError(t, sink.onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion:   rpc.ProtocolVersion,
			Commands:          []rpc.CommandDecl{{Name: path, Shape: end.wire}},
			Families:          []rpc.FamilyDecl{{Name: familyName, Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 210}},
			Sends:             []rpc.MessageSendDecl{{Message: adHocSend}},
			DriftSubsystems:   []string{"release-final-drift"},
			WantsValidateOpen: true,
		}))
		require.NoError(t, sink.onCapabilities(&rpc.DeclareCapabilitiesInput{Capabilities: []rpc.CapabilityDecl{{
			Code: openPolicyRoleCode, Encoding: sdk.CapEncodingHex, Payload: openPolicyRoleProv, Peers: []string{openPolicyPeerA},
		}}}))

		shape, declared := command.ShapeForCommand(path)
		require.True(t, declared)
		assert.Equal(t, end.shape, shape, "the command carries another plugin's shape")
		require.Equal(t, name, s.registry.LookupCommand(path))
		_, known := family.LookupFamily(familyName)
		require.True(t, known)
		require.True(t, busCatalogHolds(s, name))
		require.Equal(t, 1, s.drift.count())
		require.Equal(t, 1, stopHookCount(s))
		require.True(t, s.keepsPerPeerOpenPolicy(proc), "the plugin is no OPEN validator with a per-peer capability, so this test proves nothing")

		if end.ran {
			proc.SetStage(plugin.StageRunning)
			s.cleanupProcess(proc) // The runtime loop of the plugin does this as it ends.
		}
		s.releasePluginRegistrationsWithOpenPolicy(proc, false)

		assertNothingRegistered(t, s, name, path, familyName, "after the release of "+name)
		assert.False(t, s.openPolicyOwed.owed(name), "the released plugin still owes OPEN validation")
		assert.Empty(t, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA), "the peer's OPENs wait for a plugin that never returns")
	}
	assert.False(t, owedDuringPublish, "the release put the plugin into openPolicyOwed before it removed the capability")
}
