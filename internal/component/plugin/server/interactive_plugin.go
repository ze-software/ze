// Design: docs/architecture/api/process-protocol.md -- interactive command session RPC messages
// Design: docs/architecture/api/commands.md -- a command that holds a session
// Related: ../dispatch/interactive_plugin.go -- SessionManager dynamic interactive and plugin session state
// Related: dispatch_registry.go -- engineOps entries for interactive-output and interactive-exit

package server

import (
	"context"
	"encoding/json"

	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Sessions returns the server's interactive session manager.
func (s *Server) Sessions() *dispatch.SessionManager {
	if s == nil {
		return nil
	}
	if s.dispatcher == nil {
		return nil
	}
	return s.dispatcher.Sessions()
}

// registerPluginInteractiveCommands registers every interactive command in
// commands on s.Sessions() for pluginName.
func (s *Server) registerPluginInteractiveCommands(pluginName string, commands []rpc.CommandDecl) error {
	return s.Sessions().RegisterPluginInteractiveCommands(pluginName, commands)
}

// opInteractiveOutput delivers one acknowledged output chunk from the plugin
// that owns session-id to the session's output sink.
func (s *Server) opInteractiveOutput(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	in, err := rpc.DecodeInteractiveMessage[rpc.InteractiveOutputInput](params)
	if err != nil {
		return nil, err
	}
	if err := s.handleInteractiveOutput(ctx, proc, in); err != nil {
		return nil, err
	}
	return nil, nil //nolint:nilnil // no result payload; (nil,nil) is success-with-no-content
}

func (s *Server) handleInteractiveOutput(_ context.Context, proc *process.Process, in rpc.InteractiveOutputInput) error {
	return s.Sessions().HandlePluginOutput(proc, in)
}

// opInteractiveExit records session termination reported by the plugin that
// owns session-id.
func (s *Server) opInteractiveExit(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	in, err := rpc.DecodeInteractiveMessage[rpc.InteractiveExitInput](params)
	if err != nil {
		return nil, err
	}
	if err := s.handleInteractiveExit(ctx, proc, in); err != nil {
		return nil, err
	}
	return nil, nil //nolint:nilnil // no result payload; (nil,nil) is success-with-no-content
}

func (s *Server) handleInteractiveExit(_ context.Context, proc *process.Process, in rpc.InteractiveExitInput) error {
	return s.Sessions().HandlePluginExit(proc, in)
}
