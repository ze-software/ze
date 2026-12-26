// Design: docs/architecture/cli/command-completion.md -- builtin argument completion
// Related: ../dispatch/arg_completion.go -- ArgCompleter, WireArgCompletion, WithArgCompletion
// Related: system.go -- handleArgComplete, the RPC every caller outside the daemon asks

package server

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// WireArgCompletion hangs the shared RPC producer of every completable command on
// its node in tree, as argument hints, so Tab after the command offers
// what the running daemon holds. A nil server or dispatcher wires nothing.
func (s *Server) WireArgCompletion(tree *command.Node, query command.ArgumentQuery) {
	if s == nil {
		return
	}
	dispatch.WireArgCompletion(s.Dispatcher(), tree, query)
}

// WithArgCompletion returns a request-owned overlay carrying live builtin/plugin
// argument producers. Only paths WireArgCompletion writes are copied; unrelated
// subtrees stay immutable and shared. Safe for concurrent completion requests.
func (s *Server) WithArgCompletion(tree *command.Node, query command.ArgumentQuery) *command.Node {
	if s == nil {
		return tree
	}
	return dispatch.WithArgCompletion(s.Dispatcher(), tree, query)
}
