// Design: docs/architecture/api/commands.md -- the instance form of a command
// Related: instance_command.go -- the refusals and the second look these tests go through

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	instanceOwner    = "test-instance-owner"
	instanceBareLine = "show testrib"
	instanceRedLine  = "show network instance red testrib"
	instanceBlueLine = "show network instance blue testrib"
	instanceUser     = "operator"
	instanceProfile  = "instance-test"
)

// knownInstances puts the instances default, blue and red in place for one test.
func knownInstances(t *testing.T) {
	t.Helper()
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{{Name: "default", TableID: 254}, {Name: "blue", TableID: 1002}, {Name: "red", TableID: 1001}}
	}))
}

// declareInstance declares, as Stage 1 does, that path answers in an instance.
func declareInstance(t *testing.T, path string) {
	t.Helper()
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(instanceOwner) })
	require.NoError(t, command.RegisterPluginCommandDeclarations(instanceOwner,
		command.PluginCommandDeclarationsFromDecls([]rpc.CommandDecl{{Name: path, Instance: true}})))
}

// onlyStream registers one streaming command for one test, on an empty registry.
func onlyStream(t *testing.T, prefix string, handler dispatch.StreamingHandler) {
	t.Helper()
	dispatch.RegisterStreamingHandler(prefix, dispatch.OneShotStreamingOnly, handler)
	t.Cleanup(func() { dispatch.UnregisterStreamingHandler(prefix) })
}

// emptyDocument is the answer of a test plugin command.
func emptyDocument() *rpc.ExecuteCommandOutput {
	return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: json.RawMessage(`{}`)}
}

// VALIDATES: spec-vrf-4a AC-39 and AC-2: a plugin command under each verb of the
// command grammar, and one that streams, reaches its owner with the instance and
// its table, and the bare form with none. The owner gets the bare command name.
// PREVENTS: a list of verbs in the dispatcher, and an instance form answered as
// the bare command.
//
// MUTATION: remove `Instance: instance` from routeToProcessWithEvents, or
// `ctx.Instance = line.Instance()` from dispatchLine. For the stream, remove
// `.WithInstance(line.Instance())` from GetStreamingHandlerRendered.
func TestInstanceFormForEachVerb(t *testing.T) {
	knownInstances(t)
	for _, verb := range command.VerbList() {
		t.Run(verb, func(t *testing.T) {
			path := verb + " testproto table"
			declareInstance(t, path)
			d := dispatch.NewDispatcher()
			var received []rpc.ExecuteCommandInput
			done := registerExecuteCommandTarget(t, d, path, 2, func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
				received = append(received, *input)
				return emptyDocument(), nil
			})
			for _, line := range []string{verb + " network instance red testproto table", path} {
				_, err := d.Dispatch(operatorContext(), line)
				require.NoError(t, err, line)
			}
			require.NoError(t, <-done)
			require.Len(t, received, 2)
			assert.Equal(t, path, received[0].Command, "the owner gets the bare command")
			assert.Equal(t, rpc.CommandInstance{Name: "red", TableID: 1001}, received[0].NamedInstance())
			assert.Equal(t, path, received[1].Command)
			assert.Zero(t, received[1].NamedInstance(), "the bare command names no instance")
		})
	}

	t.Run("stream", func(t *testing.T) {
		const prefix = "monitor testproto"
		declareInstance(t, prefix)
		var received []string
		onlyStream(t, prefix, func(_ context.Context, _ dispatch.Runtime, _ io.Writer, _ string, args command.ValidatedArgs) error {
			received = append(received, args.Instance())
			return nil
		})
		d := dispatch.NewDispatcher()
		for _, line := range []string{"monitor network instance red testproto", prefix} {
			assert.True(t, dispatch.IsStreamingCommand(line), line)
			stream, err := d.ReadStreamLine(line, command.StreamRenderingEngine)
			require.NoError(t, err)
			handler, args, err := dispatch.GetStreamingHandlerRendered(&stream)
			require.NoError(t, err)
			require.NotNil(t, handler)
			require.NoError(t, handler(t.Context(), nil, &bytes.Buffer{}, instanceUser, args))
		}
		assert.Equal(t, []string{"red", ""}, received)
	})
}

// instanceDispatcher answers a dispatcher whose builtin `show testrib` answers in
// an instance and counts its calls.
func instanceDispatcher(t *testing.T) (*dispatch.Dispatcher, *int) {
	t.Helper()
	knownInstances(t)
	declareInstance(t, instanceBareLine)
	d := dispatch.NewDispatcher()
	calls := 0
	require.NoError(t, d.RegisterWithOptions(instanceBareLine, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		calls++
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
	}, "the test table", dispatch.RegisterOptions{ReadOnly: true, AuditAction: "test-table"}))
	return d, &calls
}

// secondLookAuthorizer allows every command on the first look, and answers the
// second one from denies. It records both.
type secondLookAuthorizer struct {
	denies bool
	first  []string
	second []string
}

func (a *secondLookAuthorizer) Authorize(_, _, line string, _ bool) bool {
	a.first = append(a.first, line)
	return true
}

func (a *secondLookAuthorizer) DeniesFullLine(_ string, _, full []string, _ bool) bool {
	a.second = append(a.second, strings.Join(full, " "))
	return a.denies
}

// VALIDATES: spec-vrf-4a AC-13 and D-4: the profiles of a user judge the bare
// command, then a deny entry that matches the full line alone refuses the
// instance form unless an earlier allow entry matches the full line.
// PREVENTS: an entry for `show testrib` that `show network instance red testrib`
// gets around, and an allow entry for one instance that grants the command.
//
// MUTATION: judge `tokens` in place of `bare` in Dispatcher.isAuthorized (the
// refusing rows and the default-deny row turn red). Answer `true` in place of
// `!deniesInstance(...)` (the rows that deny one instance). Remove the `continue`
// of Section.judgeFullLine for a deny that matches the bare command (the rows
// whose broad deny is skipped).
func TestInstanceCommandUsesBareAuthorization(t *testing.T) {
	allow := func(match string) authz.Entry { return authz.Entry{Action: authz.Allow, Match: match} }
	deny := func(match string) authz.Entry { return authz.Entry{Action: authz.Deny, Match: match} }
	denyAll := authz.Entry{Action: authz.Deny, Match: ".*", Regex: true}
	const redPrefix = "show network instance red"
	for name, tc := range map[string]struct {
		byDefault authz.Action
		entries   []authz.Entry
		red, blue bool
	}{
		"bare denied, broad allow before":      {authz.Allow, []authz.Entry{allow("show network"), deny(instanceBareLine)}, false, false},
		"bare denied, broad allow after":       {authz.Deny, []authz.Entry{deny(instanceBareLine), allow("show")}, false, false},
		"allow of the instance alone":          {authz.Deny, []authz.Entry{allow(redPrefix)}, false, false},
		"one instance denied":                  {authz.Allow, []authz.Entry{deny(redPrefix)}, false, true},
		"one instance denied after broad deny": {authz.Deny, []authz.Entry{allow(instanceBareLine), deny("show"), deny(redPrefix)}, false, true},
		"default deny, bare allowed":           {authz.Deny, []authz.Entry{allow(instanceBareLine)}, true, true},
		"broad deny after the allow":           {authz.Deny, []authz.Entry{allow(instanceBareLine), deny("show")}, true, true},
		"last regex denies the rest":           {authz.Deny, []authz.Entry{allow(instanceBareLine), denyAll}, true, true},
		"earlier allow of the full line":       {authz.Deny, []authz.Entry{allow("show"), deny(redPrefix)}, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			d, calls := instanceDispatcher(t)
			store := authz.NewStore()
			for i := range tc.entries {
				tc.entries[i].Number = uint32(10 * (i + 1))
			}
			store.AddProfile(authz.Profile{Name: instanceProfile, Run: authz.Section{Default: tc.byDefault, Entries: tc.entries}})
			store.AssignProfiles(instanceUser, []string{instanceProfile})
			d.SetAuthorizer(authz.StoreAuthorizer{Store: store})
			for line, allowed := range map[string]bool{instanceRedLine: tc.red, instanceBlueLine: tc.blue} {
				*calls = 0
				_, err := d.Dispatch(operatorContext(), line)
				assert.Equal(t, allowed, d.IsAuthorized(operatorContext(), line, true), "stream: %s", line)
				if allowed {
					require.NoError(t, err, line)
					assert.Equal(t, 1, *calls, line)
					continue
				}
				require.ErrorIs(t, err, dispatch.ErrUnauthorized, line)
				assert.Zero(t, *calls, line)
			}
		})
	}

	t.Run("accounting and audit get the full line", func(t *testing.T) {
		d, _ := instanceDispatcher(t)
		policy := &secondLookAuthorizer{}
		accountant := &fakeAccountant{}
		log, err := audit.NewMemory(audit.MinMaxEntries)
		require.NoError(t, err)
		d.SetAuthorizer(policy)
		d.SetAccountingHook(accountant)
		d.SetAuditRecorder(log)
		_, err = d.Dispatch(operatorContext(), instanceRedLine)
		require.NoError(t, err)
		assert.Equal(t, []string{instanceBareLine}, policy.first)
		assert.Equal(t, []string{instanceRedLine}, policy.second)
		assert.Equal(t, []string{instanceRedLine}, accountant.starts)
		assert.Equal(t, []string{instanceRedLine}, accountant.stops)
		entries := log.Query(audit.Filter{Action: "test-table"})
		require.Len(t, entries, 1)
		assert.Equal(t, instanceRedLine, entries[0].Detail)
	})

	t.Run("a bare command has one look", func(t *testing.T) {
		d, _ := instanceDispatcher(t)
		policy := &secondLookAuthorizer{denies: true}
		d.SetAuthorizer(policy)
		_, err := d.Dispatch(operatorContext(), instanceBareLine)
		require.NoError(t, err)
		assert.Empty(t, policy.second)
	})

	t.Run("an authorizer without the second look refuses", func(t *testing.T) {
		d, calls := instanceDispatcher(t)
		d.SetAuthorizer(&captureAuthorizer{allow: true})
		_, err := d.Dispatch(operatorContext(), instanceRedLine)
		require.ErrorIs(t, err, dispatch.ErrUnauthorized)
		assert.Zero(t, *calls)
	})
}

// VALIDATES: spec-vrf-4a D-4 on the routes that do not pass through Dispatch: the
// completion of an argument, an interactive session and a command that one plugin
// sends to another each ask the authorizer about the bare command, then for the
// second look, and a deny there refuses.
// PREVENTS: a route that reads the words itself and skips the entry for one
// instance.
//
// MUTATION: return `allowed` before deniesInstance in isAuthorizedCommandArgs
// (completion, plugin) or in isAuthorized (session). Hand `command` in place of
// `full` to isAuthorizedCommandArgs in dispatchCommandArgsResponse.
func TestInstanceCommandUsesBareAuthorizationOnEachRoute(t *testing.T) {
	const (
		bare = "request testproto echo"
		red  = "request network instance red testproto echo"
	)
	routes := map[string]func(t *testing.T, d *dispatch.Dispatcher) error{
		"argument completion": func(t *testing.T, d *dispatch.Dispatcher) error {
			t.Helper()
			ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: instanceUser}
			_, err := handleArgComplete(ctx, red, nil, "")
			return err
		},
		"plugin": func(t *testing.T, d *dispatch.Dispatcher) error {
			t.Helper()
			s := &Server{dispatcher: d}
			s.ctx, s.cancel = context.WithCancel(t.Context())
			defer s.cancel()
			caller := process.NewProcess(plugin.PluginConfig{Name: "caller-plugin"})
			caller.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{{Message: "cli:" + bare}}})
			_, err := s.dispatchCommandArgs(t.Context(), caller, red, nil, "")
			return err
		},
	}
	for name, run := range routes {
		for _, denies := range []bool{true, false} {
			t.Run(name+map[bool]string{true: " denied", false: " allowed"}[denies], func(t *testing.T) {
				knownInstances(t)
				declareInstance(t, bare)
				d := dispatch.NewDispatcher()
				policy := &secondLookAuthorizer{denies: denies}
				d.SetAuthorizer(policy)
				accountant := &fakeAccountant{}
				d.SetAccountingHook(accountant)
				err := run(t, d)
				if denies {
					require.ErrorIs(t, err, dispatch.ErrUnauthorized)
				} else {
					// No plugin serves the command here, so an allowed line ends
					// after the authorizer, for another reason or for none.
					assert.NotErrorIs(t, err, dispatch.ErrUnauthorized)
				}
				require.NotEmpty(t, policy.first)
				assert.Equal(t, bare, policy.first[0])
				assert.Equal(t, []string{red}, policy.second)
				if name == "plugin" {
					assert.Equal(t, []string{red}, accountant.starts)
				}
			})
		}
	}

	t.Run("interactive session", func(t *testing.T) {
		const prefix = "show test interactive instance"
		const redSession = "show network instance red test interactive instance"
		knownInstances(t)
		declareInstance(t, prefix)
		var opened []string
		require.NoError(t, dispatch.RegisterInteractiveHandler(prefix, dispatch.InteractiveOneShotBounded, func(_ context.Context, _ dispatch.Runtime, req dispatch.InteractiveRequest, output dispatch.InteractiveSessionIO) (dispatch.InteractiveSessionHandle, error) {
			opened = append(opened, req.Instance)
			return newFakeInteractiveHandle(dispatch.DefaultInteractiveLimits(), output), nil
		}))
		t.Cleanup(func() { dispatch.UnregisterInteractiveHandler(prefix) })
		srv, err := NewServer(&ServerConfig{}, nil)
		require.NoError(t, err)
		t.Cleanup(srv.Stop)
		policy := &secondLookAuthorizer{denies: true}
		srv.Dispatcher().SetAuthorizer(policy)
		ctx := &dispatch.CommandContext{Server: srv, Username: instanceUser, Surface: audit.SSH, Sender: plugin.OperatorSender()}
		assert.True(t, dispatch.IsInteractiveCommand(redSession))
		_, err = srv.Sessions().Open(ctx, dispatch.InteractiveOpenOptions{CommandLine: redSession})
		require.ErrorIs(t, err, dispatch.ErrUnauthorized)
		assert.Empty(t, opened)
		policy.denies = false
		session, err := srv.Sessions().Open(ctx, dispatch.InteractiveOpenOptions{CommandLine: redSession})
		require.NoError(t, err)
		require.NoError(t, session.Close(dispatch.InteractiveEndExited))
		assert.Equal(t, []string{"red"}, opened)
		assert.Equal(t, []string{prefix, prefix}, policy.first)

		// The words of the form reach the second look as Ze spells them, so a
		// regex entry, which compares letters, covers whatever was typed.
		// MUTATION: hand `tokens` in place of `command.WithInstance(bare,
		// instance)` to aaa.DeniesFullLine in deniesInstance.
		policy.denies = true
		_, err = srv.Sessions().Open(ctx, dispatch.InteractiveOpenOptions{CommandLine: "show NETWORK Instance red test interactive instance"})
		require.ErrorIs(t, err, dispatch.ErrUnauthorized)
		assert.Equal(t, []string{redSession, redSession, redSession}, policy.second)
	})
}

// VALIDATES: spec-vrf-4a AC-14: a command that does not declare the instance form
// is refused by its name and the instance, with the bare line as the fix, on the
// dispatcher, the stream and the provider of a command. An instance that is not
// in the running configuration is refused by name. The bare command answers.
// PREVENTS: the rows of the default instance given as the answer for red.
//
// MUTATION: remove an instanceRefusal call: of the builtin branch of
// dispatchLine, of its plugin branch, or of GetStreamingHandlerRendered. For the
// provider, remove the AnswersInInstance check of providerAnswer.
func TestInstanceCommandRefusedWithoutSupport(t *testing.T) {
	refusalOf := func(t *testing.T, err error) *opererr.Error {
		t.Helper()
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		return refusal
	}

	t.Run("builtin", func(t *testing.T) {
		d, calls := instanceDispatcher(t)
		command.UnregisterPluginCommandDeclarations(instanceOwner)
		_, err := d.Dispatch(operatorContext(), instanceRedLine+" | json")
		refusal := refusalOf(t, err)
		assert.Contains(t, refusal.Problem(), instanceBareLine)
		assert.Contains(t, refusal.Problem(), "red")
		assert.Equal(t, instanceBareLine+" | json", refusal.Fix(), "the chain is in the fix once")
		assert.Zero(t, *calls)
		assert.False(t, d.RecognizesCommand(instanceRedLine))
		_, err = d.Dispatch(operatorContext(), instanceBareLine)
		require.NoError(t, err)
		assert.Equal(t, 1, *calls)
	})

	t.Run("unknown instance", func(t *testing.T) {
		d, calls := instanceDispatcher(t)
		d.SetAuthorizer(&secondLookAuthorizer{})
		_, err := d.Dispatch(operatorContext(), "show network instance green testrib")
		refusal := refusalOf(t, err)
		assert.Contains(t, refusal.Problem(), "green")
		assert.Contains(t, refusal.Why(), "red")
		assert.Zero(t, *calls)
		assert.True(t, d.RecognizesCommand(instanceRedLine))
	})

	// The names can be those of customers: only a user who can run `show network
	// instance` reads them in the refusal.
	//
	// MUTATION: remove the mayListInstances check of instanceTableOf, or answer
	// true in mayListInstances for no authorizer.
	t.Run("unknown instance, by right", func(t *testing.T) {
		const unknown = "show network instance green testrib"
		d, calls := instanceDispatcher(t)
		allow := func(match string) authz.Entry { return authz.Entry{Action: authz.Allow, Match: match} }
		store := authz.NewStore()
		store.AddProfile(authz.Profile{Name: "one-command", Run: authz.Section{
			Default: authz.Deny, Entries: []authz.Entry{allow(instanceBareLine)},
		}})
		store.AddProfile(authz.Profile{Name: "and-the-list", Run: authz.Section{
			Default: authz.Deny, Entries: []authz.Entry{allow(instanceBareLine), allow(dispatch.ShowInstancesFix)},
		}})
		store.AssignProfiles("narrow", []string{"one-command"})
		store.AssignProfiles("lists", []string{"and-the-list"})
		routes := map[string]func(*dispatch.CommandContext) error{
			"dispatch": func(ctx *dispatch.CommandContext) error {
				_, err := d.Dispatch(ctx, unknown)
				return err
			},
			"completion": func(ctx *dispatch.CommandContext) error {
				_, err := handleArgComplete(ctx, unknown, nil, "")
				return err
			},
		}
		noNames := func(t *testing.T, refusal *opererr.Error) {
			t.Helper()
			assert.Equal(t, `no network instance is named "green"`, refusal.Problem())
			assert.Equal(t, "the running configuration has no instance of that name", refusal.Why())
			assert.Equal(t, instanceBareLine, refusal.Fix())
		}
		for route, run := range routes {
			t.Run(route, func(t *testing.T) {
				caller := func(user string) *dispatch.CommandContext {
					return &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: user, Sender: plugin.OperatorSender()}
				}
				d.SetAuthorizer(authz.StoreAuthorizer{Store: store})
				noNames(t, refusalOf(t, run(caller("narrow"))))
				listed := refusalOf(t, run(caller("lists")))
				assert.Contains(t, listed.Why(), "default, blue, red")
				assert.Equal(t, dispatch.ShowInstancesFix, listed.Fix())

				d.SetAuthorizer(nil)
				noNames(t, refusalOf(t, run(caller("narrow"))))
			})
		}
		assert.Zero(t, *calls)
	})

	t.Run("plugin", func(t *testing.T) {
		knownInstances(t)
		d := dispatch.NewDispatcher()
		done := registerExecuteCommandTarget(t, d, "clear testproto table", 1, func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
			assert.Zero(t, input.NamedInstance())
			return emptyDocument(), nil
		})
		_, err := d.Dispatch(operatorContext(), "clear network instance red testproto table")
		assert.Contains(t, refusalOf(t, err).Problem(), "clear testproto table")
		_, err = d.Dispatch(operatorContext(), "clear testproto table")
		require.NoError(t, err)
		require.NoError(t, <-done)
	})

	t.Run("stream", func(t *testing.T) {
		knownInstances(t)
		onlyStream(t, "monitor testproto", func(context.Context, dispatch.Runtime, io.Writer, string, command.ValidatedArgs) error { return nil })
		stream, err := dispatch.NewDispatcher().ReadStreamLine("monitor network instance red testproto", command.StreamRenderingEngine)
		require.NoError(t, err)
		handler, _, err := dispatch.GetStreamingHandlerRendered(&stream)
		assert.Contains(t, refusalOf(t, err).Problem(), "monitor testproto")
		assert.Nil(t, handler)
	})

	t.Run("provider", func(t *testing.T) {
		const redProvider = "show network instance red rib testproto"
		d, own := openForwardCommand(t)
		knownInstances(t)
		t.Cleanup(command.EmptyInstanceCommandsForTest())
		command.RegisterInstanceCommand(forwardCommand)
		registerForwardProvider(t, forwardPluginRPC)
		var received []string
		done := registerExecuteCommandTarget(t, d, forwardPluginRPC, 1, func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
			received = append(received, input.Instance)
			return emptyDocument(), nil
		})
		_, err := d.Dispatch(operatorContext(), redProvider)
		refusal := refusalOf(t, err)
		assert.Contains(t, refusal.Problem(), "testproto")
		assert.Equal(t, forwardCommand+" | limit protocol testproto", refusal.Fix(), "the fix is the bare command")
		command.RegisterInstanceCommand(forwardPluginRPC)
		_, err = d.Dispatch(operatorContext(), redProvider)
		require.NoError(t, err)
		require.NoError(t, <-done)
		assert.Equal(t, []string{"red"}, received, "the provider gets the instance of the line")
		assert.Zero(t, own.Load())
	})
}

// VALIDATES: Tab offers the names of the instances to a user who can run `show
// network instance`, after each verb, and none to a user who cannot.
// PREVENTS: the names of the instances, which can be those of customers, told to a
// user who has no right to list them.
//
// MUTATION: in instanceNames of the command package, answer NetworkInstances in
// place of the query, or remove the authorization of handleArgComplete.
func TestInstanceNamesNeedTheRightToListThem(t *testing.T) {
	const list = "show network instance"
	knownInstances(t)
	declareInstance(t, "clear testproto peer")
	d := dispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(list, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
	}, "the instances", dispatch.RegisterOptions{ReadOnly: true, Complete: func(dispatch.Runtime, []string) []dispatch.Completion {
		return []dispatch.Completion{{Value: "blue"}, {Value: "red"}}
	}}))
	require.NoError(t, d.RegisterWithOptions("system command complete", handleSystemCommandComplete, "Complete command arguments",
		dispatch.RegisterOptions{ReadOnly: true, ArgDefs: systemCompleteArgs()}))
	store := authz.NewStore()
	store.AddProfile(authz.Profile{Name: "lists", Run: authz.Section{Default: authz.Allow}})
	store.AddProfile(authz.Profile{Name: "lists-none", Run: authz.Section{
		Default: authz.Allow, Entries: []authz.Entry{{Action: authz.Deny, Match: list}},
	}})
	store.AssignProfiles("allowed", []string{"lists"})
	store.AssignProfiles("denied", []string{"lists-none"})
	d.SetAuthorizer(authz.StoreAuthorizer{Store: store})
	server := &Server{dispatcher: d}
	tree := &command.Node{Children: map[string]*command.Node{
		"show": {Children: map[string]*command.Node{"network": {Children: map[string]*command.Node{"instance": {WireMethod: "t:list"}}}}},
		"clear": {Children: map[string]*command.Node{"testproto": {Children: map[string]*command.Node{
			"peer": {WireMethod: "t:clear"},
		}}}},
	}}
	complete := func(user, line string) ([]command.Suggestion, error) {
		ctx := &dispatch.CommandContext{Server: server, RequestContext: t.Context(), Username: user, Sender: plugin.OperatorSender()}
		overlay := server.WithArgCompletion(tree, func(query string) (string, error) {
			response, err := d.Dispatch(ctx, query)
			return plugin.ResponseJSON(response, err)
		})
		return command.NewTreeCompleter(overlay).CompleteChecked(line)
	}
	for _, line := range []string{"show network instance ", "clear network instance "} {
		offered, err := complete("allowed", line)
		require.NoError(t, err, line)
		names := make([]string, 0, len(offered))
		for _, suggestion := range offered {
			names = append(names, suggestion.Text)
		}
		assert.ElementsMatch(t, []string{"blue", "red"}, names, line)

		offered, err = complete("denied", line)
		require.Error(t, err, line)
		assert.Empty(t, offered, line)
		assert.NotContains(t, err.Error(), "blue", line)
		assert.NotContains(t, err.Error(), "red", line)
	}
}

// VALIDATES: the argument completion of a plugin command carries the instance to
// the plugin.
// PREVENTS: the values of the default instance offered for red.
//
// MUTATION: remove `Instance: instance` from the request handleArgComplete builds.
func TestInstanceArgumentCompletionNamesInstance(t *testing.T) {
	const bare = "clear testproto peer"
	knownInstances(t)
	declareInstance(t, bare)
	d := dispatch.NewDispatcher()
	var received []rpc.CommandInstance
	done := registerExecuteCommandTarget(t, d, bare, 1, func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
		received = append(received, input.NamedInstance())
		return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: json.RawMessage(`{"completions":[]}`)}, nil
	})
	registered := d.Registry().Lookup(bare)
	require.NotNil(t, registered)
	registered.Completable = true
	ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context()}
	_, err := handleArgComplete(ctx, "clear network instance red testproto peer", nil, "")
	require.NoError(t, err)
	require.NoError(t, <-done)
	assert.Equal(t, []rpc.CommandInstance{{Name: "red", TableID: 1001}}, received)
}
