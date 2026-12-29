// Design: docs/architecture/api/process-protocol.md -- VRF-pinned external endpoints, the typed instance form
// Related: vrf_pinned_endpoint_network_instance_test.go -- the same pin on the network-instance field of an RPC
// Related: instance_command_test.go -- the instance form for a caller with no pin

package server

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	typedSessionPath = "show test interactive typed"
	typedNestedPath  = "system dispatch"
	// typedUnknownInstance is a name knownInstances does not hold.
	typedUnknownInstance = "green"
)

// typedInstanceLine is `show testrib` typed for instance.
func typedInstanceLine(instance string) string {
	return dispatch.InstanceCommandName(instanceBareLine, instance)
}

// typedRoute is one way the text of a command reaches the daemon from a plugin.
type typedRoute struct {
	// bare is the command the route runs, without an instance.
	bare string
	// raises says the route is an RPC whose refusal raises
	// doctor-plugin-request-refused.
	raises bool
	// answersOnly says an accepted line runs no handler that records its
	// instance.
	answersOnly bool
	// prepare answers the function that sends the line for one instance as
	// proc. Each handler that runs sends the instance it ran in to ran.
	prepare func(t *testing.T, proc *process.Process, ran chan<- string) func(instance string) error
}

// typedServer is a server whose dispatcher allows every command.
func typedServer(t *testing.T) *Server {
	t.Helper()
	d := dispatch.NewDispatcher()
	d.SetAuthorizer(&secondLookAuthorizer{})
	s := &Server{dispatcher: d}
	s.ctx, s.cancel = context.WithCancel(t.Context())
	t.Cleanup(s.cancel)
	return s
}

// typedBuiltin registers `show testrib` as a builtin that records its instance.
func typedBuiltin(t *testing.T, d *dispatch.Dispatcher, ran chan<- string) {
	t.Helper()
	require.NoError(t, d.RegisterWithOptions(instanceBareLine, func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		ran <- ctx.Instance
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
	}, "the test table", dispatch.RegisterOptions{ReadOnly: true, AcceptsPeerConnection: true}))
}

// typedPluginCommand registers `show testrib` as the command of another plugin,
// which answers one request and records its instance.
func typedPluginCommand(t *testing.T, d *dispatch.Dispatcher, ran chan<- string) {
	t.Helper()
	registerExecuteCommandTarget(t, d, instanceBareLine, 1, func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
		ran <- input.NamedInstance().Name
		return emptyDocument(), nil
	})
}

// typedDispatchCommand sends line as the dispatch-command RPC of proc, with no
// network-instance field.
func typedDispatchCommand(t *testing.T, s *Server, proc *process.Process, line string) error {
	t.Helper()
	params, err := json.Marshal(map[string]string{"command": line})
	require.NoError(t, err)
	_, err = s.opDispatchCommand(t.Context(), proc, params)
	return err
}

// typedRoutes answers every route on which the text of a plugin can name an
// instance.
func typedRoutes() map[string]typedRoute {
	return map[string]typedRoute{
		"dispatch-command, builtin": {
			bare: instanceBareLine, raises: true,
			prepare: func(t *testing.T, proc *process.Process, ran chan<- string) func(string) error {
				t.Helper()
				s := typedServer(t)
				typedBuiltin(t, s.dispatcher, ran)
				return func(instance string) error {
					return typedDispatchCommand(t, s, proc, typedInstanceLine(instance))
				}
			},
		},
		"dispatch-command, command of a plugin": {
			bare: instanceBareLine, raises: true,
			prepare: func(t *testing.T, proc *process.Process, ran chan<- string) func(string) error {
				t.Helper()
				s := typedServer(t)
				typedPluginCommand(t, s.dispatcher, ran)
				return func(instance string) error {
					return typedDispatchCommand(t, s, proc, typedInstanceLine(instance))
				}
			},
		},
		"dispatch-command-args": {
			bare: instanceBareLine, raises: true,
			prepare: func(t *testing.T, proc *process.Process, ran chan<- string) func(string) error {
				t.Helper()
				s := typedServer(t)
				typedPluginCommand(t, s.dispatcher, ran)
				return func(instance string) error {
					params, err := json.Marshal(map[string]string{"command": typedInstanceLine(instance)})
					require.NoError(t, err)
					_, err = s.opDispatchCommandArgs(t.Context(), proc, params)
					return err
				}
			},
		},
		"dispatch-command for one peer connection": {
			bare: instanceBareLine, raises: true,
			prepare: func(t *testing.T, proc *process.Process, ran chan<- string) func(string) error {
				t.Helper()
				s := typedServer(t)
				typedBuiltin(t, s.dispatcher, ran)
				return func(instance string) error {
					deadline := strconv.FormatInt(time.Now().Add(10*time.Second).UnixMilli(), 10)
					_, err := s.opDispatchCommand(t.Context(), proc, json.RawMessage(
						`{"command":`+strconv.Quote(typedInstanceLine(instance))+
							`,"peer-owner":"17","connection-id":"18","deadline-ms":`+deadline+`}`))
					return err
				}
			},
		},
		"system dispatch command": {
			bare: instanceBareLine, raises: true,
			prepare: func(t *testing.T, proc *process.Process, ran chan<- string) func(string) error {
				t.Helper()
				s := typedServer(t)
				typedBuiltin(t, s.dispatcher, ran)
				line := commandtest.Must(command.NewStringArg("command", nil, nil, command.ArgOptions{Mandatory: true, Rest: true}))
				require.NoError(t, s.dispatcher.RegisterWithOptions(typedNestedPath, handleSystemDispatch, "Dispatch a command",
					dispatch.RegisterOptions{ArgDefs: []command.ArgDef{line}}))
				return func(instance string) error {
					return typedDispatchCommand(t, s, proc, typedNestedPath+" command "+typedInstanceLine(instance))
				}
			},
		},
		"interactive session": {
			bare: typedSessionPath,
			prepare: func(t *testing.T, proc *process.Process, ran chan<- string) func(string) error {
				t.Helper()
				require.NoError(t, dispatch.RegisterInteractiveHandler(typedSessionPath, dispatch.InteractiveOneShotBounded,
					func(_ context.Context, _ dispatch.Runtime, req dispatch.InteractiveRequest, output dispatch.InteractiveSessionIO) (dispatch.InteractiveSessionHandle, error) {
						ran <- req.Instance
						return newFakeInteractiveHandle(dispatch.DefaultInteractiveLimits(), output), nil
					}))
				t.Cleanup(func() { dispatch.UnregisterInteractiveHandler(typedSessionPath) })
				srv, err := NewServer(&ServerConfig{}, nil)
				require.NoError(t, err)
				t.Cleanup(srv.Stop)
				srv.Dispatcher().SetAuthorizer(&secondLookAuthorizer{})
				return func(instance string) error {
					ctx := &dispatch.CommandContext{Server: srv, Process: proc, Username: internalPluginIdentity(proc.Name()),
						Surface: audit.SSH, Sender: plugin.SenderOf(proc.Name())}
					session, openErr := srv.Sessions().Open(ctx, dispatch.InteractiveOpenOptions{
						CommandLine: dispatch.InstanceCommandName(typedSessionPath, instance)})
					if openErr != nil {
						return openErr
					}
					return session.Close(dispatch.InteractiveEndExited)
				}
			},
		},
		"argument completion": {
			bare: instanceBareLine, answersOnly: true,
			prepare: func(t *testing.T, proc *process.Process, ran chan<- string) func(string) error {
				t.Helper()
				s := typedServer(t)
				typedBuiltin(t, s.dispatcher, ran)
				return func(instance string) error {
					ctx := &dispatch.CommandContext{Server: s, Process: proc, RequestContext: t.Context(),
						Username: internalPluginIdentity(proc.Name()), Sender: plugin.SenderOf(proc.Name())}
					_, err := handleArgComplete(ctx, typedInstanceLine(instance), nil, "")
					return err
				}
			},
		},
	}
}

// typedCaller is a process that may send the commands of typedRoutes, pinned to
// the instance pin, or to none for "".
func typedCaller(pin string) *process.Process {
	proc := process.NewProcess(plugin.PluginConfig{Name: testPinnedEndpointName, NetworkInstance: pin, Run: "/usr/local/bin/script"})
	proc.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{
		{Message: busCLIPrefix + instanceBareLine},
		{Message: busCLIPrefix + typedNestedPath},
	}})
	return proc
}

// VALIDATES: `default` typed by an endpoint whose pin is `default` runs, and a
// typed red is refused.
// PREVENTS: `default` refused by its name instead of by comparison with the pin.
//
// MUTATION: read a `default` pin as no pin in pinnedInstanceRefusal (the red
// check), or refuse the name `default` whatever the pin (the first check).
func TestVRFPinnedToDefaultTypedInstance(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	knownInstances(t)
	declareInstance(t, instanceBareLine)
	s := typedServer(t)
	ran := make(chan string, 8)
	typedBuiltin(t, s.dispatcher, ran)
	proc := typedCaller(networkinstance.DefaultName)

	require.NoError(t, typedDispatchCommand(t, s, proc, typedInstanceLine(networkinstance.DefaultName)))
	require.Len(t, ran, 1)
	assert.Equal(t, networkinstance.DefaultName, <-ran)

	var refusal *opererr.Error
	require.ErrorAs(t, typedDispatchCommand(t, s, proc, typedInstanceLine(testVRFRed)), &refusal)
	assert.Contains(t, refusal.Problem(), `pinned to network-instance "default"`)
	assert.Empty(t, ran)
}

// VALIDATES: an endpoint pinned to red that types `show network instance <name>
// testrib` is refused for every name but red, `default` included, on every route
// that takes the text of a command from a plugin, and nothing runs. The refusal
// is the same for an instance that exists and for one that does not. Typed red
// runs in red. An endpoint with no pin runs in the instance it names.
// PREVENTS: a pinned endpoint that reads another instance by typing its name,
// where only the network-instance field of its request was checked, and a
// refusal that tells it which instances exist.
//
// MUTATION: remove the pinnedInstanceRefusal call of InstanceRefusal: every
// refused row turns red. Remove one caller's InstanceRefusal, and the rows of its
// route do: the builtin branch of dispatchLine (builtin, peer connection, system
// dispatch), its plugin branch (command of a plugin),
// dispatchCommandArgsResponseInInstance, openWithDispatcher (interactive session)
// and handleArgComplete. Put the pin check after InstanceTableOf: the unknown
// name gets another text. Answer a refusal for the pin itself: the red rows. Drop
// the empty-pin case: the rows with no pin. Remove refusePluginRequest from the
// refusal branch of dispatchCommandArgsResponseInInstance: its doctor assertion.
func TestVRFPinnedEndpointTypedInstance(t *testing.T) {
	const (
		wantProblem = `endpoint "exabgp-red" is pinned to network-instance "red", and the command names another network instance`
		wantWhy     = "a pinned endpoint runs a command only in its own network instance, " +
			"and `bus endpoint exabgp-red network-instance` is the setting that says which"
	)
	for name, route := range typedRoutes() {
		t.Run(name, func(t *testing.T) {
			prepare := func(t *testing.T, pin string) (func(string) error, chan string) {
				t.Helper()
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				knownInstances(t)
				declareInstance(t, route.bare)
				ran := make(chan string, 8)
				return route.prepare(t, typedCaller(pin), ran), ran
			}
			ranIn := func(t *testing.T, ran chan string, instance string) {
				t.Helper()
				if route.answersOnly {
					assert.Empty(t, ran)
					return
				}
				require.Len(t, ran, 1)
				assert.Equal(t, instance, <-ran)
			}

			for _, typed := range []string{testVRFBlue, typedUnknownInstance, networkinstance.DefaultName} {
				t.Run("pinned to red, typed "+typed, func(t *testing.T) {
					send, ran := prepare(t, testVRFRed)
					var refusal *opererr.Error
					require.ErrorAs(t, send(typed), &refusal)
					assert.Equal(t, wantProblem, refusal.Problem())
					assert.Equal(t, wantWhy, refusal.Why())
					assert.Equal(t, dispatch.InstanceCommandName(route.bare, testVRFRed), refusal.Fix())
					assert.Empty(t, ran, "the command ran")
					if !route.raises {
						return
					}
					raised := report.Errors(0)
					require.NotEmpty(t, raised)
					assert.Equal(t, diagnostic.CodeDoctorPluginRequestRefused, raised[0].Code)
					assert.Equal(t, testPinnedEndpointName, raised[0].Subject)
				})
			}

			t.Run("pinned to red, typed red", func(t *testing.T) {
				send, ran := prepare(t, testVRFRed)
				require.NoError(t, send(testVRFRed))
				ranIn(t, ran, testVRFRed)
			})

			t.Run("no pin, typed blue", func(t *testing.T) {
				send, ran := prepare(t, "")
				require.NoError(t, send(testVRFBlue))
				ranIn(t, ran, testVRFBlue)
			})
		})
	}
}
