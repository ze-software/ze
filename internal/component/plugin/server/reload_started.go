// Design: docs/architecture/config/apply-ordering.md -- the config a plugin that a reload starts runs first
// Related: reload_dataplane_writer.go -- autoLoadForReload, which starts plugins before the transaction
// Related: startup_removal.go -- the Configure scope that holds both configs
// Related: startup.go -- Stage 2, which selects one of them

package server

import (
	"context"
	"slices"

	"github.com/ze-software/ze/internal/component/config/transaction"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// runningBeforeReloadKey carries the running config to the startup of the plugins a reload
// loads before its transaction. A startup with no transaction after it has none: the config
// it selects is then the only one its plugins get.
type runningBeforeReloadKey struct{}

// withRunningBeforeReload MUST wrap only the startup that the transaction of the same reload
// follows.
func withRunningBeforeReload(ctx context.Context, running map[string]any) context.Context {
	if running == nil {
		running = map[string]any{}
	}
	return context.WithValue(ctx, runningBeforeReloadKey{}, running)
}

func runningBeforeReload(ctx context.Context) map[string]any {
	running, _ := ctx.Value(runningBeforeReloadKey{}).(map[string]any)
	return running
}

// startsOnRunning reports whether a plugin that a reload starts gets the running config at
// Stage 2, and the candidate from the transaction alone.
//
// It is so for a plugin whose changes are planned as operations. A plan is the difference
// between the running config and the candidate, so the plugin has to run the first one. The
// transaction then makes each object once, and its rollback takes back what it made and
// nothing else. A startup keeps no undo, and what it makes can outlive the plugin.
//
// Every other plugin gets the candidate. A routing protocol waits for its activation, which
// carries no config. A plugin that applies whole sections repeats its startup, and releases
// what it holds when it stops.
func startsOnRunning(reg *plugin.PluginRegistration) bool {
	if reg.DeferRoutingActivate {
		return false
	}
	return slices.ContainsFunc(reg.ConfigOperations, func(decl transaction.ConfigOperationDecl) bool {
		if decl.Decompose {
			return true
		}
		if _, registered := transaction.OperationDecomposerFor(decl.Root); !registered {
			return false
		}
		// The caller of a transaction passes in the restore of a filter. No decomposer plans it.
		return slices.ContainsFunc(decl.Operations, func(operation transaction.ConfigOperationType) bool {
			return operation != transaction.OperationRestoreFilterInputs
		})
	})
}

// configureOnRunning makes the running config the one that the Configure scope of proc
// selects, and answers the scope. proc MUST have a scope with a running config.
func (s *Server) configureOnRunning(proc *process.Process) configureConfig {
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	selected := s.configureConfigs[proc]
	selected.tree = selected.running
	s.configureConfigs[proc] = selected
	return selected
}
