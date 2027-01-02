// Design: docs/architecture/api/process-protocol.md -- a person who drives a plugin session keeps their own rights
// Related: operator_session.go -- the code under test
// Related: adhoc_test.go -- the handshake and the bus profile of such a session

package server

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	operatorTestUser   = "noc"
	operatorTestRemote = "192.0.2.10:50000"
	// operatorDoorProfile grants the reads and the opening of a session, and no
	// other command that changes state.
	operatorDoorProfile = "door-only"
)

type allowEveryCommand struct{}

func (allowEveryCommand) Authorize(string, string, string, bool) bool { return true }

// adHocTestCaller is a person who may do everything, for the tests whose
// subject is the session and not its rights.
func adHocTestCaller() plugin.CallerIdentity {
	return plugin.CallerIdentity{
		Username: "operator", RemoteAddr: operatorTestRemote, Surface: "ssh", Authorizer: allowEveryCommand{},
	}
}

// newOperatorTestServer builds a server whose daemon authorizer holds the
// built-in profiles and operatorDoorProfile, with a recording accountant.
func newOperatorTestServer(t *testing.T) (*Server, authz.StoreAuthorizer, *fakeAccountant) {
	t.Helper()
	store := authz.NewStore()
	store.InstallBuiltinProfiles()
	store.AddProfile(authz.Profile{
		Name: operatorDoorProfile,
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Deny, Entries: []authz.Entry{
			{Number: 10, Action: authz.Allow, Match: adHocSessionCommand},
		}},
	})
	daemon := authz.StoreAuthorizer{Store: store}
	records := &fakeAccountant{}
	s := newAdHocTestServer(t)
	s.dispatcher.SetAuthorizer(daemon)
	s.dispatcher.SetAccountingHook(records)
	s.procManager.Store(process.NewProcessManager(nil))
	publishPluginProfileServer(s)
	t.Cleanup(func() { withdrawPluginProfileServer(s) })
	return s, daemon, records
}

func operatorTestCaller(authorizer plugin.Authorizer) plugin.CallerIdentity {
	return plugin.CallerIdentity{
		Username: operatorTestUser, RemoteAddr: operatorTestRemote, Surface: "ssh", Authorizer: authorizer,
	}
}

// operatorTestProcess is a session past its handshake that declared sends.
// driven false gives the process of a plugin Ze manages, with the same sends.
func operatorTestProcess(t *testing.T, s *Server, caller plugin.CallerIdentity, driven bool, sends ...string) *process.Process {
	t.Helper()
	cfg := plugin.PluginConfig{Name: "cli-debug-roads", Internal: true}
	proc := process.NewProcess(cfg)
	if driven {
		proc = process.NewOperatorProcess(cfg, process.Operator{Caller: caller})
	}
	declared := make([]rpc.MessageSendDecl, 0, len(sends))
	for _, message := range sends {
		declared = append(declared, rpc.MessageSendDecl{Message: message})
	}
	proc.SetRegistration(&plugin.PluginRegistration{Name: cfg.Name, Done: true, Sends: declared})
	proc.SetStage(plugin.StageRunning)
	require.NoError(t, s.reserveAdHocProfileOwner(proc))
	t.Cleanup(func() { s.endAdHocSession(proc) })
	return proc
}

// TestAdHocSessionRefusesWithoutAGrant opens the stream for each caller that
// nobody grants the session.
//
// VALIDATES: opening a plugin debug session needs a yes from the authorizer of
// the login, and the attempt is accounted under the login name.
// PREVENTS: a read-only user entering the plugin protocol, because the line
// that opens it names no registered command.
// MUTATION: make mayOpenAdHocSession answer true.
func TestAdHocSessionRefusesWithoutAGrant(t *testing.T) {
	s, daemon, _ := newOperatorTestServer(t)
	for name, caller := range map[string]plugin.CallerIdentity{
		"read-only profile":       operatorTestCaller(daemon.BindProfiles([]string{authz.ReadOnlyProfile})),
		"no authorizer":           operatorTestCaller(nil),
		"no user name":            {RemoteAddr: operatorTestRemote, Authorizer: allowEveryCommand{}},
		"name reserved for Ze":    {Username: aaa.ReservedInternalRPCIdentity, Authorizer: allowEveryCommand{}},
		"plugin name, no profile": {Username: internalPluginIdentity("bgp-rs"), Authorizer: allowEveryCommand{}},
	} {
		t.Run(name, func(t *testing.T) {
			records := &fakeAccountant{}
			s.dispatcher.SetAccountingHook(records)
			// A session that opened would fail its handshake on this closed stream.
			client, engine := net.Pipe()
			require.NoError(t, client.Close())
			defer engine.Close() //nolint:errcheck // test cleanup

			err := s.HandleAdHocPluginSession(t.Context(), caller, engine, engine)

			require.ErrorIs(t, err, dispatch.ErrUnauthorized)
			assert.ErrorContains(t, err, "\nfix: ze bgp plugin cli --user ")
			assert.Equal(t, []string{adHocSessionCommand}, records.starts)
			assert.Equal(t, []string{adHocSessionCommand}, records.stops)
			assert.Equal(t, []string{caller.Username}, records.startUsers)
			assert.Equal(t, []string{caller.RemoteAddr}, records.startRemotes)
		})
	}
}

// TestAdHocSessionGrantedByProfile covers the yes: the built-in admin profile
// and a profile entry that names the session.
//
// VALIDATES: an administrator, and a user whose profile allows "plugin
// protocol", may open the session.
// PREVENTS: a door that refuses everybody.
func TestAdHocSessionGrantedByProfile(t *testing.T) {
	s, daemon, _ := newOperatorTestServer(t)
	for _, profile := range []string{"admin", operatorDoorProfile} {
		caller := operatorTestCaller(daemon.BindProfiles([]string{profile}))
		assert.NoError(t, s.admitAdHocSession(t.Context(), &caller), profile)
	}
}

// TestAdHocSessionCommandsAreTheOperators drives a whole session of a user whose
// profile grants the session and the reads.
//
// VALIDATES: a command runs only when the user's authorizer and the bus profile
// of the session both allow it, and each one is accounted under the login name
// with the user's address, a refused one included.
// PREVENTS: a user declaring cli:request and running a command their profile
// denies; the commands of a person missing from the TACACS+ records.
// MUTATION: make identifyCommand set the plugin identity for every process.
func TestAdHocSessionCommandsAreTheOperators(t *testing.T) {
	const (
		read       = "show session summary"
		change     = "request session stop"
		undeclared = "show session totals"
	)
	synctest.Test(t, func(t *testing.T) {
		// The server belongs to the bubble: a channel made outside it never lets
		// synctest.Wait return.
		s, daemon, records := newOperatorTestServer(t)
		var ranRead, ranChange, ranUndeclared bool
		var seen dispatch.CommandContext
		var origin sourceaccess.CommitOrigin
		readOnly := dispatch.RegisterOptions{ReadOnly: true}
		require.NoError(t, s.dispatcher.RegisterWithOptions(read, func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			ranRead = true
			seen = *ctx
			origin, _ = sourceaccess.CommitOriginFromContext(ctx.Context())
			return plugin.NewResponse(plugin.StatusDone, nil), nil
		}, "", readOnly))
		require.NoError(t, s.dispatcher.RegisterWithOptions(change, handlerMarking(&ranChange), "", dispatch.RegisterOptions{}))
		require.NoError(t, s.dispatcher.RegisterWithOptions(undeclared, handlerMarking(&ranUndeclared), "", readOnly))

		stated := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", operatorTestRemote, false, false)
		caller := operatorTestCaller(daemon.BindProfiles([]string{operatorDoorProfile}))
		client, engine := net.Pipe()
		sessionDone := make(chan error, 1)
		go func() {
			err := s.HandleAdHocPluginSession(sourceaccess.WithCommitOrigin(s.ctx, stated), caller, engine, engine)
			_ = engine.Close() // The caller of a session closes its stream.
			sessionDone <- err
		}()
		p := sdk.NewWithConn("client-supplied-label", client)
		var readErr, changeErr, undeclaredErr error
		called := make(chan struct{})
		p.OnStarted(func(ctx context.Context) error {
			defer close(called)
			_, _, readErr = p.DispatchCommand(ctx, read)
			_, _, changeErr = p.DispatchCommand(ctx, change)
			_, _, undeclaredErr = p.DispatchCommand(ctx, undeclared)
			return nil
		})
		runDone := make(chan error, 1)
		go func() {
			runDone <- p.Run(s.ctx, &sdk.Registration{Sends: []sdk.MessageSendDecl{
				{Message: "cli:" + read}, {Message: "cli:request"},
			}})
		}()
		<-called
		synctest.Wait() // The engine is still owed the runtime-ready receipt.
		require.NoError(t, p.Close())
		require.NoError(t, <-runDone)
		require.NoError(t, <-sessionDone)

		require.NoError(t, readErr)
		assert.True(t, ranRead)
		assert.Equal(t, operatorTestUser, seen.Username)
		assert.Equal(t, operatorTestRemote, seen.RemoteAddr)
		assert.True(t, seen.Sender.IsOperator(), "a handler reads the bus rules of a plugin for the user: %+v", seen.Sender)
		assert.Equal(t, stated, origin, "a commit of the session has lost where the user is")

		assert.ErrorContains(t, changeErr, plugin.UnauthorizedMessage, "the session declared it, the user may not run it")
		assert.False(t, ranChange)
		assert.ErrorContains(t, undeclaredErr, "does not declare sending", "the user may run it, the session did not declare it")
		assert.False(t, ranUndeclared)

		assert.Equal(t, []string{adHocSessionCommand, read, change, undeclared}, records.starts)
		assert.Equal(t, []string{read, change, undeclared, adHocSessionCommand}, records.stops, "the session ends last")
		for i := range records.startUsers {
			assert.Equal(t, operatorTestUser, records.startUsers[i], records.starts[i])
			assert.Equal(t, operatorTestRemote, records.startRemotes[i], records.starts[i])
		}
	})
}

// TestOperatorRoadsAskTheOperatorsAuthorizer takes both roads into the dispatcher
// that a person's session has, for a user who may open the session and nothing
// more, for an administrator, and for a plugin Ze manages.
//
// VALIDATES: each road refuses what the user may not do and accounts it under
// their name; a managed plugin keeps its identity on each of them.
// PREVENTS: a second road, update-route first, that still runs under an
// identity of Ze.
// MUTATION: make identifyCommand set the internal identity for every process.
func TestOperatorRoadsAskTheOperatorsAuthorizer(t *testing.T) {
	const update = "update text origin igp"
	roads := []struct {
		name    string
		sends   []string
		line    string
		managed string // The identity of a managed plugin.
		run     func(s *Server, proc *process.Process) error
	}{
		{
			name: "update-route", sends: []string{"bgp:update"}, line: "send bgp * " + update,
			managed: aaa.ReservedInternalRPCIdentity,
			run: func(s *Server, proc *process.Process) error {
				params, err := json.Marshal(rpc.UpdateRouteInput{Command: update})
				if err != nil {
					return err
				}
				result, err := s.opUpdateRoute(s.ctx, proc, params)
				if err != nil {
					return err
				}
				output, ok := result.(*rpc.UpdateRouteOutput)
				if ok && output.Failure != "" {
					return &rpc.RPCCallError{Message: output.Failure}
				}
				return nil
			},
		},
		{
			name: "dispatch-command", sends: []string{"cli:send bgp"}, line: "send bgp * " + update,
			managed: internalPluginIdentity("cli-debug-roads"),
			run: func(s *Server, proc *process.Process) error {
				_, err := s.dispatchCommand(s.ctx, proc, "send bgp * "+update)
				return err
			},
		},
	}
	for _, road := range roads {
		for _, who := range []string{operatorDoorProfile, "admin", "managed"} {
			t.Run(road.name+" "+who, func(t *testing.T) {
				s, daemon, records := newOperatorTestServer(t)
				var ran bool
				require.NoError(t, s.dispatcher.RegisterWithOptions("send bgp", handlerMarking(&ran), "",
					dispatch.RegisterOptions{ArgDefs: freeTextArgs()}))
				caller := operatorTestCaller(daemon.BindProfiles([]string{who}))
				proc := operatorTestProcess(t, s, caller, who != "managed", road.sends...)

				err := road.run(s, proc)

				if who == operatorDoorProfile {
					require.ErrorContains(t, err, plugin.UnauthorizedMessage)
					assert.False(t, ran)
				} else {
					assert.NoError(t, err)
					assert.True(t, ran)
				}
				wantUser := operatorTestUser
				if who == "managed" {
					wantUser = road.managed
				}
				assert.Equal(t, []string{road.line}, records.starts)
				assert.Equal(t, []string{wantUser}, records.startUsers)
			})
		}
	}
}

// TestOperatorSessionKeepsTheBusLimit asks for a command the user may run and
// the bus took from the session after its handshake.
//
// VALIDATES: the authorizer of a person's command reads the bus profile too, on
// the command as Ze resolved it.
// PREVENTS: the person's yes replacing the bus rules.
// MUTATION: drop the bus side of operatorBusAuthorizer.AuthorizeCommandArgs.
func TestOperatorSessionKeepsTheBusLimit(t *testing.T) {
	s, daemon, _ := newOperatorTestServer(t)
	caller := operatorTestCaller(daemon.BindProfiles([]string{"admin"}))
	proc := operatorTestProcess(t, s, caller, true, "cli:show session")
	cmdCtx := &dispatch.CommandContext{Server: runtimeOf(s), Process: proc, RequestContext: s.ctx}
	s.identifyCommand(cmdCtx, proc, internalPluginIdentity(proc.Name()))

	assert.True(t, s.dispatcher.IsAuthorized(cmdCtx, "show session summary", true))
	assert.False(t, s.dispatcher.IsAuthorized(cmdCtx, "request session stop", false))
	assert.False(t, s.dispatcher.IsAuthorizedCommandArgs(cmdCtx, "request session stop", nil, "*", false))
}

// TestOperatorCommandIsNoPluginCommand types commands that Ze keeps for its own
// plugins, in a session that declared no send, and gives them from a managed plugin.
//
// VALIDATES: a person gets the refusal of the CLI for an internal-only command, and a
// managed plugin runs it.
// PREVENTS: a debug session as the way around the refusal of a hidden command.
// MUTATION: drop the operator Sender from identifyCommand.
func TestOperatorCommandIsNoPluginCommand(t *testing.T) {
	const internalOnly = "request session internal"
	t.Cleanup(command.EmptyInternalOnlyCommandsForTest())
	command.RegisterInternalOnlyCommand(internalOnly, "ze show session")
	for _, driven := range []bool{true, false} {
		s, _, _ := newOperatorTestServer(t)
		var ran bool
		require.NoError(t, s.dispatcher.RegisterWithOptions(internalOnly, handlerMarking(&ran), "", dispatch.RegisterOptions{}))
		var sends []string
		if !driven {
			sends = []string{"cli:" + internalOnly}
		}
		proc := operatorTestProcess(t, s, adHocTestCaller(), driven, sends...)
		_, err := s.dispatchCommand(s.ctx, proc, internalOnly)
		if driven {
			assert.ErrorContains(t, err, "is an internal plugin command and cannot be run directly")
			assert.False(t, ran)
			continue
		}
		assert.NoError(t, err)
		assert.True(t, ran, "a managed plugin keeps its internal commands")
	}
}

// TestOperatorRequestSaysNoMoreThanTheCLI sends, as an administrator, the fields of a
// route update and the bindings of a command that no line of the CLI can say.
//
// VALIDATES: each is refused with its name and accounted once under the login name,
// nothing runs, and the same update without the field runs. A managed plugin is not
// refused by it.
// PREVENTS: a person whose route skips the export filters that a plugin runs.
// MUTATION: drop refuseOperatorRouteFields from handleUpdateRoute, or
// refuseOperatorBoundCommand from dispatchCommandPeerResponseInInstance.
func TestOperatorRequestSaysNoMoreThanTheCLI(t *testing.T) {
	const update = "update text origin igp"
	fields := map[string]rpc.UpdateRouteInput{
		"":                    {},
		"meta":                {Meta: map[string]any{"skip-plugin-filters": true}},
		"source-policy-epoch": {SourcePolicyEpoch: 1},
		"origin-admission-id": {OriginAdmissionID: 1},
		"destination-owner":   {DestinationOwner: 1, DestinationSession: 1, DeadlineMS: 1000},
		"destination-session": {DestinationSession: 1},
		"peer-marker":         {PeerMarker: "borr"},
	}
	for field, input := range fields {
		t.Run("update-route "+field, func(t *testing.T) {
			s, _, records := newOperatorTestServer(t)
			var ran bool
			require.NoError(t, s.dispatcher.RegisterWithOptions("send bgp", handlerMarking(&ran), "",
				dispatch.RegisterOptions{ArgDefs: freeTextArgs()}))
			input.Command = update
			managed := process.NewProcess(plugin.PluginConfig{Name: "managed", Internal: true})
			require.NoError(t, refuseOperatorRouteFields(managed, &input))
			proc := operatorTestProcess(t, s, adHocTestCaller(), true, busMsgBGPUpdate)

			_, err := s.handleUpdateRoute(s.ctx, proc, &input)

			assert.Len(t, records.starts, 1)
			if field == "" {
				assert.NoError(t, err)
				assert.True(t, ran)
				return
			}
			assert.ErrorContains(t, err, "may not set "+field+" on a route update")
			assert.False(t, ran)
		})
	}

	s, _, records := newOperatorTestServer(t)
	var ran bool
	require.NoError(t, s.dispatcher.RegisterWithOptions("show session", handlerMarking(&ran), "", dispatch.RegisterOptions{ReadOnly: true}))
	proc := operatorTestProcess(t, s, adHocTestCaller(), true)
	for _, bound := range [][4]uint64{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}} {
		_, err := s.dispatchCommandPeerResponseInInstance(s.ctx, proc, "", "show session", bound[0], bound[1], bound[2], bound[3])
		assert.ErrorContains(t, err, "may not bind a command to one BGP session")
	}
	assert.False(t, ran)
	assert.Equal(t, []string{"show session", "show session", "show session", "show session"}, records.starts)
}

// TestOperatorNamesTheInstanceInTheCommand denies a user one network instance, and
// asks for it in the field of each request that has one.
//
// VALIDATES: the field is refused on every road, nothing runs, and the refusal says
// where the instance belongs. The name of the default instance is no refusal, and a
// managed plugin names its instance as before.
// PREVENTS: a user who reads, or sends routes to, an instance that a deny entry
// keeps from them.
// MUTATION: drop refuseOperatorInstance from unpinnedNetworkInstance.
func TestOperatorNamesTheInstanceInTheCommand(t *testing.T) {
	const refused = "may not set network-instance on a request in a plugin debug session"
	for _, road := range []struct{ method, params, line string }{
		{rpc.MethodDispatchCommand, `{"command":"show session","network-instance":"red"}`, "show session"},
		{rpc.MethodUpdateRoute, `{"command":"update text origin igp","network-instance":"red"}`, "send bgp * update text origin igp"},
	} {
		t.Run(road.method, func(t *testing.T) {
			s, _, records := newOperatorTestServer(t)
			var ran bool
			require.NoError(t, s.dispatcher.RegisterWithOptions("show session", handlerMarking(&ran), "", dispatch.RegisterOptions{ReadOnly: true}))
			require.NoError(t, s.dispatcher.RegisterWithOptions("send bgp", handlerMarking(&ran), "",
				dispatch.RegisterOptions{ArgDefs: freeTextArgs()}))
			proc := operatorTestProcess(t, s, adHocTestCaller(), true, "cli:show session", busMsgBGPUpdate)

			_, err := s.dispatchPluginRPCDirect(t.Context(), proc, road.method, json.RawMessage(road.params))

			assert.ErrorContains(t, err, refused)
			assert.False(t, ran)
			assert.Equal(t, []string{road.line}, records.starts)
			assert.Equal(t, []string{road.line}, records.stops)
		})
	}

	person := process.NewOperatorProcess(plugin.PluginConfig{Name: "cli-debug-instance", Internal: true},
		process.Operator{Caller: adHocTestCaller()})
	instance, err := enforceEndpointNetworkInstance(person, "default")
	require.NoError(t, err)
	assert.Empty(t, instance)
	managed := process.NewProcess(plugin.PluginConfig{Name: "managed", Internal: true})
	instance, err = enforceEndpointNetworkInstance(managed, "red")
	require.NoError(t, err)
	assert.Equal(t, "red", instance)
}
