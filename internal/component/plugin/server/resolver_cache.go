// Design: docs/architecture/resolve.md -- Clearing a resolver cache
// Related: startup.go -- onRegistration validates the declaration at Stage 1
//
// The engine side of the resolver-cache-clear callback: which plugins own a
// resolver cache, and the call that asks one of them to clear it.

package server

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errResolverCacheNoProcessManager = errors.New("resolver-cache-clear: no process manager")

// ResolverCacheOwners returns, sorted, the names of the plugins currently at
// plugin.StageRunning that declared cache at Stage 1. Processes still in their
// startup or restart handshake are omitted. Safe for concurrent use.
func (s *Server) ResolverCacheOwners(cache string) []string {
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	var owners []string
	for _, proc := range pm.RunningProcesses() {
		reg := proc.Registration()
		if reg == nil {
			continue
		}
		if !slices.Contains(reg.ResolverCaches, cache) {
			continue
		}
		owners = append(owners, proc.Name())
	}
	slices.Sort(owners)
	return owners
}

// CallResolverCacheClear asks the running plugin pluginName to clear one of its
// resolver caches and returns how many entries it removed. It returns an error
// when the plugin is absent, still in its handshake, not connected, or the call
// fails, so a plugin that did not answer is never read as one that held nothing.
func (s *Server) CallResolverCacheClear(ctx context.Context, pluginName string, input *rpc.ResolverCacheClearInput) (*rpc.ResolverCacheClearOutput, error) {
	pm := s.procManager.Load()
	if pm == nil {
		return nil, errResolverCacheNoProcessManager
	}
	proc := pm.GetRunning(pluginName)
	if proc == nil {
		return nil, fmt.Errorf("resolver-cache-clear: plugin %q is not running", pluginName)
	}
	conn := proc.Conn()
	if conn == nil {
		return nil, fmt.Errorf("resolver-cache-clear: plugin %q is not connected", pluginName)
	}
	return conn.SendResolverCacheClear(ctx, input)
}
