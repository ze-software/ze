// Design: docs/architecture/api/commands.md -- a plugin's refused command reaches its observer
// Related: dispatch.go -- the two forms a plugin runs a command in
// Related: server.go -- wrapHandler, the wire calls

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	refusedPath   = "request kiosk"
	refusedSecret = "sesame"
)

// refusedServer answers a server whose one command declares observe.
func refusedServer(t *testing.T, observe dispatch.RefusalObserver) *Server {
	t.Helper()
	d := dispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(refusedPath, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Act on the kiosk", dispatch.RegisterOptions{
		ObserveRefusal: observe,
		ArgDefs:        []command.ArgDef{commandtest.Must(command.NewStringArg("line", nil, nil, command.ArgOptions{Rest: true}))},
	}))
	return &Server{ctx: context.Background(), dispatcher: d}
}

// refusedCaller answers a plugin that may run the test command when granted.
func refusedCaller(granted bool) *process.Process {
	caller := process.NewProcess(plugin.PluginConfig{Name: "caller-plugin"})
	registration := &plugin.PluginRegistration{}
	if granted {
		registration.Sends = []rpc.MessageSendDecl{{Message: busCLIPrefix + refusedPath}}
	}
	caller.SetRegistration(registration)
	return caller
}

// TestServerRefusedLineObserver asks what a command is told of the refusals the
// server makes outside the dispatcher.
//
// VALIDATES: spec-fleet-9 AC-8: a plugin's refused command is reported once,
// whether it is typed as a line or with its arguments apart, and so is each
// refusal of a wire call. A request that is not valid is not reported.
// PREVENTS: a plugin that tries a command it may not run and leaves no trace, and
// its arguments in a record.
// MUTATION: drop the report beside checkEngineOpBusSend, the deferred one of
// dispatchCommandArgsResponseInInstance, or the one of wrapHandler. Report after
// Dispatch too, and the policy case has two.
func TestServerRefusedLineObserver(t *testing.T) {
	deny := func(s *Server) { s.dispatcher.SetAuthorizer(&captureCommandArgsAuthorizer{allow: false}) }
	line := func(granted bool) func(*Server) error {
		return func(s *Server) error {
			_, err := s.dispatchCommand(context.Background(), refusedCaller(granted), refusedPath+" "+refusedSecret)
			return err
		}
	}
	apart := func(granted bool) func(*Server) error {
		return func(s *Server) error {
			_, err := s.dispatchCommandArgs(context.Background(), refusedCaller(granted), refusedPath, []string{refusedSecret}, "")
			return err
		}
	}
	wire := func(params string) func(*Server) error {
		return func(s *Server) error {
			_, err := s.wrapHandler(func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}, refusedPath, false)("ze-test:kiosk", json.RawMessage(params))
			return err
		}
	}
	stream := func(t *testing.T) {
		onlyStream(t, refusedPath, func(context.Context, dispatch.Runtime, io.Writer, string, command.ValidatedArgs) error { return nil })
	}
	const wireUser = internalRPCIdentity
	pluginUser := internalPluginIdentity("caller-plugin")

	for _, tt := range []struct {
		name  string
		setup func(*testing.T)
		serve func(*Server)
		run   func(*Server) error
		user  string
		kinds []dispatch.RefusalKind
	}{
		{"line without the bus permission", nil, nil, line(false), pluginUser, []dispatch.RefusalKind{dispatch.RefusalAuthorization}},
		{"line the policy denies", nil, deny, line(true), pluginUser, []dispatch.RefusalKind{dispatch.RefusalAuthorization}},
		{"arguments apart without the bus permission", nil, nil, apart(false), pluginUser, []dispatch.RefusalKind{dispatch.RefusalAuthorization}},
		{"arguments apart the policy denies", nil, deny, apart(true), pluginUser, []dispatch.RefusalKind{dispatch.RefusalAuthorization}},
		{"arguments apart, both allow", nil, nil, apart(true), pluginUser, []dispatch.RefusalKind{dispatch.RefusalEndpoint}},
		{"instance that is no name", nil, nil, func(s *Server) error {
			_, err := s.dispatchCommandInInstance(context.Background(), refusedCaller(true), "no such/name", refusedPath)
			return err
		}, pluginUser, nil},
		{"wire call the policy denies", nil, deny, wire(`{}`), wireUser, []dispatch.RefusalKind{dispatch.RefusalAuthorization}},
		{"wire call with a flag", nil, nil, wire(`{"args":["--` + refusedSecret + `"]}`), wireUser, []dispatch.RefusalKind{dispatch.RefusalLine}},
		{"wire call of a monitor", stream, nil, wire(`{}`), wireUser, []dispatch.RefusalKind{dispatch.RefusalEndpoint}},
		{"wire call that cannot be read", nil, nil, wire(`{`), wireUser, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setup != nil {
				tt.setup(t)
			}
			var got []dispatch.RefusedCommand
			synctest.Test(t, func(t *testing.T) {
				s := refusedServer(t, func(refused dispatch.RefusedCommand) { got = append(got, refused) })
				if tt.serve != nil {
					tt.serve(s)
				}
				require.Error(t, tt.run(s))
				synctest.Wait()
			})
			assert.NotContains(t, fmt.Sprintf("%+v", got), refusedSecret, "an argument reached the observer")
			var kinds []dispatch.RefusalKind
			for i := range got {
				kinds = append(kinds, got[i].Kind)
				assert.Equal(t, refusedPath, got[i].Path)
				assert.Equal(t, tt.user, got[i].Username)
			}
			assert.Equal(t, tt.kinds, kinds)
		})
	}

	t.Run("wire call that ran", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := refusedServer(t, func(refused dispatch.RefusedCommand) { t.Errorf("a call that ran was reported: %+v", refused) })
			require.NoError(t, wire(`{}`)(s))
			synctest.Wait()
		})
	})
}
