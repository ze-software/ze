// Design: docs/architecture/api/process-protocol.md -- what a person's plugin session may do is a short list
// Related: operator_session.go -- the code under test
// Related: operator_session_test.go -- whose the commands of such a session are

package server

import (
	"context"
	"encoding/json"
	"net"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// switchedAuthorizer grants everything until a reload takes the grant away.
type switchedAuthorizer struct{ granted bool }

func (a *switchedAuthorizer) Authorize(string, string, string, bool) bool { return a.granted }

// TestOperatorOperationVerdicts reads the operation table for what a person's
// session may do.
//
// VALIDATES: the operations open to such a session are these and no others,
// owner operations included.
// PREVENTS: an operation reaching a person because nobody judged it.
// MUTATION: give route-install operatorUseOwnSession.
func TestOperatorOperationVerdicts(t *testing.T) {
	open := map[string]operatorUse{
		rpc.MethodUpdateRoute:     operatorUseRunsCommand,
		rpc.MethodDispatchCommand: operatorUseRunsCommand,
		rpc.MethodCancelRequest:   operatorUseOwnSession,
	}
	seen := 0
	for _, op := range allEngineOps() {
		want, listed := open[op.method]
		if listed {
			seen++
		}
		assert.Equal(t, want, op.operatorUse, op.method)
	}
	assert.Equal(t, len(open), seen, "the table lost an operation this test names")
}

// TestOperatorOperationRefused asks the gate for every operation a person's
// session may not use, as an administrator who may run every command.
//
// VALIDATES: each is refused with its name, whatever the user may run, and
// leaves one record under the login name. A managed plugin is not refused by it.
// PREVENTS: route-install, state-put or a firewall table from a debug session.
// MUTATION: drop refuseOperatorOperation from gateEngineOp.
func TestOperatorOperationRefused(t *testing.T) {
	for _, op := range allEngineOps() {
		if op.operatorUse != operatorUseUnspecified {
			continue
		}
		t.Run(operationName(op.method), func(t *testing.T) {
			s, daemon, records := newOperatorTestServer(t)
			caller := operatorTestCaller(daemon.BindProfiles([]string{"admin"}))
			var sends []string
			if op.BusMessage != "" && !isDynamicBusMessage(op.BusMessage) {
				sends = append(sends, op.BusMessage)
			}

			err := s.gateEngineOp(operatorTestProcess(t, s, caller, true, sends...), op)

			require.ErrorIs(t, err, dispatch.ErrUnauthorized)
			assert.ErrorContains(t, err, "may not use "+operationName(op.method)+" in a plugin debug session")
			assert.ErrorContains(t, err, "\nfix: set bus endpoint ")
			line := adHocSessionCommand + " " + operationName(op.method)
			assert.Equal(t, []string{line}, records.starts)
			assert.Equal(t, []string{line}, records.stops)
			assert.Equal(t, []string{operatorTestUser}, records.startUsers)
		})
		t.Run(operationName(op.method)+" managed", func(t *testing.T) {
			s, _, records := newOperatorTestServer(t)
			var sends []string
			if op.BusMessage != "" && !isDynamicBusMessage(op.BusMessage) {
				sends = append(sends, op.BusMessage)
			}
			proc := operatorTestProcess(t, s, plugin.CallerIdentity{}, false, sends...)

			assert.NoError(t, s.gateEngineOp(proc, op))
			assert.Empty(t, records.starts, "a managed plugin entered nothing")
		})
	}
}

// TestOperatorOperationAddedLater serves an operation whose author said nothing
// about a person's session.
//
// VALIDATES: the zero value of the property refuses, and the handler never runs.
// PREVENTS: a list of refused names, which a new operation is not on.
// MUTATION: refuse in refuseOperatorOperation by method name.
func TestOperatorOperationAddedLater(t *testing.T) {
	for _, driven := range []bool{true, false} {
		s, _, _ := newOperatorTestServer(t)
		ran := false
		op := &engineOp{
			method: "ze-plugin-engine:added-later", BusExemptReason: "test operation",
			handle: func(*Server, context.Context, *process.Process, json.RawMessage) (any, error) {
				ran = true
				return nil, nil //nolint:nilnil // no result payload; (nil,nil) is success-with-no-content
			},
		}
		proc := operatorTestProcess(t, s, adHocTestCaller(), driven)

		_, err := s.serveEngineOpDirect(t.Context(), proc, op, nil)

		if driven {
			assert.ErrorContains(t, err, "may not use added-later")
			assert.False(t, ran)
			continue
		}
		assert.NoError(t, err)
		assert.True(t, ran)
	}
}

// TestOperatorCannotGiveRedistributionARoute emits the event that hands a route
// to redistribution, from a session that declared it.
//
// VALIDATES: a user denied "send bgp" cannot reach the peers through an event.
// PREVENTS: emit-event as a side door around the command of the same effect.
// MUTATION: give emit-event operatorUseOwnSession.
func TestOperatorCannotGiveRedistributionARoute(t *testing.T) {
	const namespace, eventType, message = "connected", "route-change", "connected:route-change"
	if _, known := events.LookupMessage(message); !known {
		require.NoError(t, events.RegisterMessageDef(events.MessageDef{Namespace: namespace, Name: eventType}))
	}
	params, err := json.Marshal(rpc.EmitEventInput{Namespace: namespace, EventType: eventType, Event: "{}"})
	require.NoError(t, err)
	for _, driven := range []bool{true, false} {
		s, daemon, _ := newOperatorTestServer(t)
		s.engineSubscribers = newEngineEventSubscribers()
		received := 0
		t.Cleanup(s.SubscribeEngineEvent(namespace, eventType, func(any) { received++ }))
		caller := operatorTestCaller(daemon.BindProfiles([]string{operatorDoorProfile}))
		proc := operatorTestProcess(t, s, caller, driven, message)

		_, err := s.dispatchPluginRPCDirect(t.Context(), proc, rpc.MethodEmitEvent, params)

		if driven {
			assert.ErrorContains(t, err, "may not use emit-event")
			assert.Zero(t, received)
			continue
		}
		assert.NoError(t, err)
		assert.Equal(t, 1, received, "a managed plugin emits what it declared")
	}
}

// TestOperatorCodecs calls the codecs that need no command.
//
// VALIDATES: a person's session decodes NLRI, and a codec outside its list is
// refused and accounted. A managed plugin has them all.
// PREVENTS: the codec registry as a road that skips the gate.
// MUTATION: make codecFor answer the registered handler for every process.
func TestOperatorCodecs(t *testing.T) {
	const other = "ze-plugin-engine:decode-update"
	answer := func(json.RawMessage) (any, error) { return "decoded", nil }
	for _, driven := range []bool{true, false} {
		s, _, records := newOperatorTestServer(t)
		s.rpcHandlers = map[string]func(json.RawMessage) (any, error){operatorCodecs[0]: answer, other: answer}
		proc := operatorTestProcess(t, s, adHocTestCaller(), driven)

		_, err := s.dispatchPluginRPCDirect(t.Context(), proc, operatorCodecs[0], nil)
		assert.NoError(t, err)
		_, err = s.dispatchPluginRPCDirect(t.Context(), proc, other, nil)

		if driven {
			assert.ErrorContains(t, err, "may not use decode-update")
			assert.Equal(t, []string{"plugin protocol decode-update"}, records.starts)
			continue
		}
		assert.NoError(t, err)
		assert.Empty(t, records.starts)
	}
}

// TestOperatorSessionWantsNoConfiguration opens a session that asks for a
// configuration root in Stage 1.
//
// VALIDATES: the handshake ends before any configuration is sent, and both the
// client and the person read why.
// PREVENTS: a user reading shared keys and password hashes that no command shows
// them.
// MUTATION: drop refuseOperatorDeclaration from onRegistration.
func TestOperatorSessionWantsNoConfiguration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newAdHocTestServer(t)
		configured, started := false, false
		runErr, sessionErr := runAdHocTestSession(t, s, &sdk.Registration{WantsConfig: []string{"bgp"}},
			func(p *sdk.Plugin) {
				p.OnConfigure(func([]sdk.ConfigSection) error {
					configured = true
					return nil
				})
			}, func(string) error {
				started = true
				return nil
			})

		require.ErrorContains(t, runErr, "may not declare wants-config in a plugin debug session")
		require.ErrorContains(t, sessionErr, "may not declare wants-config in a plugin debug session")
		assert.False(t, configured)
		assert.False(t, started)
	})
}

// TestOperatorDeclarationIsAShortList sets each key of a Stage 1 declaration in
// turn, as the type of the declaration lists them.
//
// VALIDATES: a person's session may set the keys of operatorDeclarations and no
// other one, and a managed plugin is not judged by the list.
// PREVENTS: a key added to the declaration later that is open to a person.
// MUTATION: return nil from the loop of refuseOperatorDeclaration.
func TestOperatorDeclarationIsAShortList(t *testing.T) {
	person := process.NewOperatorProcess(plugin.PluginConfig{Name: "cli-debug-keys", Internal: true},
		process.Operator{Caller: adHocTestCaller()})
	managed := process.NewProcess(plugin.PluginConfig{Name: "managed", Internal: true})
	declaration := reflect.TypeFor[rpc.DeclareRegistrationInput]()
	for i := range declaration.NumField() {
		field := declaration.Field(i)
		key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		require.NotEmpty(t, key, field.Name)
		input := &rpc.DeclareRegistrationInput{}
		value := reflect.ValueOf(input).Elem().Field(i)
		switch {
		case value.Kind() == reflect.Slice:
			value.Set(reflect.MakeSlice(field.Type, 0, 0))
			assert.NoError(t, refuseOperatorDeclaration(person, input), "an empty %s asks for nothing", key)
			value.Set(reflect.MakeSlice(field.Type, 1, 1))
			if key == "sends" { // TestOperatorDeclaresOnlySendsItCanUse judges the messages.
				input.Sends[0].Message = adHocSend
			}
		case value.Kind() == reflect.Map:
			value.Set(reflect.MakeMap(field.Type))
			assert.NoError(t, refuseOperatorDeclaration(person, input), "an empty %s asks for nothing", key)
			elemKey := reflect.New(field.Type.Key()).Elem()
			setTestScalar(t, elemKey)
			elemVal := reflect.New(field.Type.Elem()).Elem()
			setTestScalar(t, elemVal)
			value.SetMapIndex(elemKey, elemVal)
		default:
			setTestScalar(t, value)
		}

		err := refuseOperatorDeclaration(person, input)
		// Written out, so that a key added to operatorDeclarations is judged here first.
		if slices.Contains([]string{"protocol-version", "sends", "started-handler"}, key) {
			assert.NoError(t, err, key)
		} else {
			assert.ErrorContains(t, err, "may not declare "+key+" in a plugin debug session")
		}
		assert.NoError(t, refuseOperatorDeclaration(managed, input), key)
	}
}

func setTestScalar(t *testing.T, value reflect.Value) {
	t.Helper()
	switch {
	case value.Kind() == reflect.Bool:
		value.SetBool(true)
	case value.CanInt():
		value.SetInt(1)
	case value.CanUint():
		value.SetUint(1)
	case value.Kind() == reflect.String:
		value.SetString("x")
	default:
		t.Fatalf("a declaration key has the kind %s: teach this test to set one", value.Kind())
	}
}

// TestOperatorReceivesNoCommit declares a reception of the events of a commit,
// and one of the events of a protocol.
//
// VALIDATES: both are refused to a person's session. The first carries the
// changed configuration, and Ze delivers neither to a session.
// PREVENTS: the keys of a commit read by the road wants-config closed; a
// subscription that fails each emitter that waits for its receivers.
// MUTATION: put "receives" back into operatorDeclarations.
func TestOperatorReceivesNoCommit(t *testing.T) {
	person := process.NewOperatorProcess(plugin.PluginConfig{Name: "cli-debug-commit", Internal: true},
		process.Operator{Caller: adHocTestCaller()})
	receives := func(message string) *rpc.DeclareRegistrationInput {
		return &rpc.DeclareRegistrationInput{Receives: []rpc.MessageReceiveDecl{{Message: message}}}
	}

	for _, message := range []string{"config:verify-bgp", "bgp:update"} {
		err := refuseOperatorDeclaration(person, receives(message))
		assert.ErrorContains(t, err, "may not declare receives in a plugin debug session", message)
		assert.ErrorContains(t, err, `ze cli -c "monitor event" shows`, message)
	}
}

// TestOperatorDeclaresOnlySendsItCanUse declares, as a person, sends that the
// session cannot use, and then those it can.
//
// VALIDATES: a send that is no command and no message of an operation open to a
// person is refused, and registers no namespace and no message. A managed plugin
// still declares a new message.
// PREVENTS: one session taking every namespace number, which no plugin gets back
// before the daemon restarts.
// MUTATION: make operatorMaySend answer true.
func TestOperatorDeclaresOnlySendsItCanUse(t *testing.T) {
	declare := func(message string) *rpc.DeclareRegistrationInput {
		return &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion, Sends: []rpc.MessageSendDecl{{Message: message}},
		}
	}
	for _, message := range []string{adHocReceive, busMsgSystemRIBInstall, busMsgBGPUpdate, busMsgBGPRefresh, busMsgBGPRaw} {
		if _, known := events.LookupMessage(message); !known {
			namespace, name, valid := events.SplitMessageName(message)
			require.True(t, valid, message)
			require.NoError(t, events.RegisterMessageDef(events.MessageDef{Namespace: namespace, Name: name}))
		}
	}
	s := newAdHocTestServer(t)
	person := &engineStartupSink{s: s, proc: process.NewOperatorProcess(
		plugin.PluginConfig{Name: "cli-debug-sends", Internal: true}, process.Operator{Caller: adHocTestCaller()})}
	before := len(events.AllEventTypes())

	for _, message := range []string{"debug-session-new:thing", "bgp:debug-session-new", adHocReceive, busMsgSystemRIBInstall, busMsgBGPRefresh, busMsgBGPRaw, "nothing"} {
		_, knownBefore := events.LookupMessage(message)
		err := person.onRegistration(declare(message))
		require.ErrorIs(t, err, dispatch.ErrUnauthorized, message)
		assert.ErrorContains(t, err, `may not declare the send "`+message+`" in a plugin debug session`)
		_, knownAfter := events.LookupMessage(message)
		assert.Equal(t, knownBefore, knownAfter, "the refused send %s changed what Ze knows", message)
		assert.False(t, busCatalogHolds(s, "cli-debug-sends"), message)
	}
	assert.Len(t, events.AllEventTypes(), before, "a refused send took a namespace")

	for _, message := range []string{adHocSend, busMsgBGPUpdate} {
		assert.NoError(t, refuseOperatorDeclaration(person.proc, declare(message)), message)
	}

	managed := process.NewProcess(plugin.PluginConfig{Name: "managed-sends", Internal: true})
	require.NoError(t, (&engineStartupSink{s: s, proc: managed}).onRegistration(declare("managed-sends-new:thing")))
	t.Cleanup(func() { s.releasePluginRegistrationsWithOpenPolicy(managed, false) })
	_, known := events.LookupMessage("managed-sends-new:thing")
	assert.True(t, known, "a managed plugin may name a message of its own")
}

// TestOperatorSessionWithoutSends gives commands from a session that declared no
// send, as the shell of "ze bgp plugin cli" does.
//
// VALIDATES: such a session runs what its user may run and nothing else. One
// declared send, and a plugin Ze manages with none, are limited by the bus.
// PREVENTS: a shell whose every command is refused, and a managed plugin that
// gains commands because it declared none.
// MUTATION: make operatorDeclaredNoSend answer false (the first case), or drop
// its question whether a person drives the process (the last).
func TestOperatorSessionWithoutSends(t *testing.T) {
	const read, change = "show session summary", "request session stop"
	for _, session := range []struct {
		name    string
		driven  bool
		sends   []string
		refusal string // What the bus says, "" when the user's rights decide.
	}{
		{name: "nothing declared", driven: true},
		{name: "another send declared", driven: true, sends: []string{busMsgBGPUpdate}, refusal: "does not declare sending"},
		{name: "managed", refusal: "does not declare sending"},
	} {
		t.Run(session.name, func(t *testing.T) {
			s, daemon, records := newOperatorTestServer(t)
			var ranRead, ranChange bool
			require.NoError(t, s.dispatcher.RegisterWithOptions(read, handlerMarking(&ranRead), "", dispatch.RegisterOptions{ReadOnly: true}))
			require.NoError(t, s.dispatcher.RegisterWithOptions(change, handlerMarking(&ranChange), "", dispatch.RegisterOptions{}))
			caller := operatorTestCaller(daemon.BindProfiles([]string{operatorDoorProfile}))
			proc := operatorTestProcess(t, s, caller, session.driven, session.sends...)

			_, readErr := s.dispatchCommand(s.ctx, proc, read)
			_, changeErr := s.dispatchCommand(s.ctx, proc, change)

			assert.False(t, ranChange, "the user may not run it")
			if session.refusal != "" {
				assert.False(t, ranRead)
				for _, err := range []error{readErr, changeErr} {
					assert.ErrorContains(t, err, session.refusal)
				}
				return
			}
			assert.NoError(t, readErr)
			assert.True(t, ranRead)
			assert.ErrorContains(t, changeErr, plugin.UnauthorizedMessage)
			assert.Equal(t, []string{read, change}, records.starts)
			assert.Equal(t, []string{operatorTestUser, operatorTestUser}, records.startUsers)
		})
	}
}

// TestOperatorDeclaresNoCapability answers Stage 3 with a capability.
//
// VALIDATES: a person's session puts nothing into the OPEN of a peer, and may
// answer Stage 3 with an empty list. A managed plugin declares as before.
// PREVENTS: a debug session that resets or refuses a neighbor.
// MUTATION: drop refuseOperatorCapabilities from onCapabilities.
func TestOperatorDeclaresNoCapability(t *testing.T) {
	declared := func() *rpc.DeclareCapabilitiesInput {
		return &rpc.DeclareCapabilitiesInput{Capabilities: []rpc.CapabilityDecl{{
			Code: openPolicyRoleCode, Encoding: sdk.CapEncodingHex, Payload: openPolicyRoleProv, Peers: []string{openPolicyPeerA},
		}}}
	}
	s, _, _ := newOperatorTestServer(t)
	person := &engineStartupSink{s: s, proc: operatorTestProcess(t, s, adHocTestCaller(), true)}

	assert.NoError(t, person.onCapabilities(&rpc.DeclareCapabilitiesInput{}))
	assert.ErrorContains(t, person.onCapabilities(declared()), "may not declare capabilities")
	assert.Empty(t, s.capInjector.AllCapabilities())

	s, _, _ = newOperatorTestServer(t)
	managed := &engineStartupSink{s: s, proc: operatorTestProcess(t, s, plugin.CallerIdentity{}, false)}
	assert.NoError(t, managed.onCapabilities(declared()))
	assert.NotEmpty(t, s.capInjector.AllCapabilities())
}

// TestOperatorRefusalsAreAccountedOnce makes the requests that Ze refuses before
// the dispatcher reads a command.
//
// VALIDATES: each leaves one START and one STOP that name the command, for a
// person alone.
// PREVENTS: a person probing the session with no trace on the TACACS+ server.
// MUTATION: drop accountRefusedCommand from handleUpdateRoute, opDispatchCommand or
// dispatchCommandPeerResponseInInstance.
func TestOperatorRefusalsAreAccountedOnce(t *testing.T) {
	for _, refused := range []struct {
		name, method, params, line string
		sends                      []string
	}{
		{
			name: "bus refuses update-route", method: rpc.MethodUpdateRoute, sends: []string{"cli:show"},
			params: `{"command":"update text origin igp"}`, line: "send bgp * update text origin igp",
		},
		{
			// With no send declared the bus would not judge the command at all.
			name: "bus refuses dispatch-command", method: rpc.MethodDispatchCommand, sends: []string{busMsgBGPUpdate},
			params: `{"command":"show session summary"}`, line: "show session summary",
		},
		{
			name: "update-route of no route", method: rpc.MethodUpdateRoute, sends: []string{busMsgBGPUpdate},
			params: `{"command":"raw 00"}`, line: "send bgp * raw 00",
		},
		{
			name: "update-route in no instance", method: rpc.MethodUpdateRoute, sends: []string{busMsgBGPUpdate},
			params: `{"command":"update text origin igp","peer-selector":"192.0.2.1","network-instance":""}`,
			line:   "send bgp 192.0.2.1 update text origin igp",
		},
		{
			name: "dispatch-command in no instance", method: rpc.MethodDispatchCommand, sends: []string{"cli:show"},
			params: `{"command":"show session summary","network-instance":""}`, line: "show session summary",
		},
	} {
		for _, driven := range []bool{true, false} {
			name := refused.name
			if !driven {
				name += " managed"
			}
			t.Run(name, func(t *testing.T) {
				s, daemon, records := newOperatorTestServer(t)
				caller := operatorTestCaller(daemon.BindProfiles([]string{"admin"}))
				proc := operatorTestProcess(t, s, caller, driven, refused.sends...)

				_, err := s.dispatchPluginRPCDirect(t.Context(), proc, refused.method, json.RawMessage(refused.params))

				require.Error(t, err)
				if !driven {
					assert.Empty(t, records.starts, "a managed plugin entered nothing")
					return
				}
				assert.Equal(t, []string{refused.line}, records.starts)
				assert.Equal(t, []string{refused.line}, records.stops)
				assert.Equal(t, []string{operatorTestUser}, records.startUsers)
			})
		}
	}
}

// TestOperatorRefusalAtAdmissionIsAccounted sends, over the connection, a request
// that its operation refuses before a handler starts.
//
// VALIDATES: the reader of the connection leaves the same one record.
// PREVENTS: the cancellation scope of an operation as a refusal with no trace.
// MUTATION: drop accountRefusedRequest from serveRuntimeRequests.
func TestOperatorRefusalAtAdmissionIsAccounted(t *testing.T) {
	s, daemon, records := newOperatorTestServer(t)
	caller := operatorTestCaller(daemon.BindProfiles([]string{"admin"}))
	proc := operatorTestProcess(t, s, caller, true, busMsgBGPUpdate)
	client, engine := net.Pipe()
	served := make(chan struct{})
	go func() {
		defer close(served)
		s.serveRuntimeRequests(proc, ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engine, engine))))
	}()
	calls := rpc.NewMuxConn(rpc.NewConn(client, client))

	// A marker needs a deadline, and this one has none.
	_, err := calls.CallRPC(t.Context(), rpc.MethodUpdateRoute, json.RawMessage(`{"command":"update text origin igp","peer-marker":"borr"}`))

	require.ErrorContains(t, err, "deadline-ms")
	require.NoError(t, calls.Close())
	<-served
	assert.Equal(t, []string{"send bgp * update text origin igp"}, records.starts)
	assert.Equal(t, []string{"send bgp * update text origin igp"}, records.stops)
}

// TestAdHocSessionStopFollowsTheSession reads the records while the session runs
// and after it ended.
//
// VALIDATES: the STOP of the line that opened the session follows its end, as
// for every other stream.
// PREVENTS: a record that says the session ended when it began.
// MUTATION: call the function accountAdHocSession returns at once.
func TestAdHocSessionStopFollowsTheSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newAdHocTestServer(t)
		records := &fakeAccountant{}
		s.dispatcher.SetAccountingHook(records)
		var startsOpen, stopsOpen []string
		_, sessionErr := runAdHocTestSession(t, s, &sdk.Registration{}, nil, func(string) error {
			startsOpen, stopsOpen = slices.Clone(records.starts), slices.Clone(records.stops)
			return nil
		})

		require.NoError(t, sessionErr)
		assert.Equal(t, []string{adHocSessionCommand}, startsOpen)
		assert.Empty(t, stopsOpen, "the session is still open")
		assert.Equal(t, []string{adHocSessionCommand}, records.stops)
	})
}

// TestOperatorLosesTheGrantDuringTheSession takes every right from a user whose
// session is open.
//
// VALIDATES: the next command is judged by the rights the user has then.
// PREVENTS: the grant at the door standing for the life of the session.
// MUTATION: cache the first answer of the person's authorizer on the process.
func TestOperatorLosesTheGrantDuringTheSession(t *testing.T) {
	const change = "request session stop"
	s, _, _ := newOperatorTestServer(t)
	var ran bool
	require.NoError(t, s.dispatcher.RegisterWithOptions(change, handlerMarking(&ran), "", dispatch.RegisterOptions{}))
	rights := &switchedAuthorizer{granted: true}
	proc := operatorTestProcess(t, s, operatorTestCaller(rights), true)
	_, err := s.dispatchCommand(s.ctx, proc, change)
	require.NoError(t, err)
	require.True(t, ran)

	rights.granted, ran = false, false
	_, err = s.dispatchCommand(s.ctx, proc, change)

	assert.ErrorIs(t, err, dispatch.ErrUnauthorized)
	assert.False(t, ran)
}

// TestAdHocSessionEndTakesBackItsDeclaration ends two sessions in turn from their
// runtime loop. Each declared the same send, which is all that a person's session
// may declare. TestAdHocFailedHandshakeLeavesNoRegistration ends such a session
// earlier.
//
// VALIDATES: the send, the registry row, the stop hook, the command profile and
// the name of a session go with it, and the next session may declare the same.
// PREVENTS: a declaration held until the daemon stops, under a name that never
// returns.
// MUTATION: drop unregisterDeclaredBusSends from
// releasePluginRegistrationsWithOpenPolicy.
func TestAdHocSessionEndTakesBackItsDeclaration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const familyName = "ipv4/adhoc-own"
		s := newAdHocTestServer(t)
		names := make(map[string]bool)
		for range 2 {
			var name string
			var declared bool
			var held adHocRegistrations
			runErr, sessionErr := runAdHocTestSession(t, s, adHocOwnDeclaration(), nil, func(session string) error {
				name = session
				declared = busCatalogHolds(s, name)
				held = readAdHocRegistrations(s, name, familyName)
				return nil
			})

			require.NoError(t, runErr)
			require.NoError(t, sessionErr)
			require.True(t, declared, "Stage 1 never registered the send, so this test proves nothing")
			require.Equal(t, adHocRegistrations{
				row: true, sends: true, reserved: true, profile: true, stopHooks: 1,
			}, held, "the session never registered, so this test proves nothing")
			requireNoAdHocRegistration(t, s, name, "show adhoc own", familyName)
			names[name] = true
		}
		assert.Len(t, names, 2, "the sessions shared a name, so the second proves nothing")
	})
}
