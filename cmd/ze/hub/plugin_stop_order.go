// Design: docs/architecture/plugin-manager-wiring.md -- a refused subsystem start stops the plugins through the server
// Related: main.go -- builds the engine with this manager
package hub

import (
	"context"

	"github.com/ze-software/ze/pkg/ze"
)

// serverStopsPlugins is the plugin manager the engine holds. Its StopAll stops
// the plugin server first, so the plugins stop in the order the server selects
// and each one reads registry.DaemonStopping as true.
//
// The engine calls StopAll itself when a subsystem refuses to start. The plugins
// run by then, and the manager alone would stop them all at once under a server
// that still answers that it runs. BGP would take that for its own removal, and
// withdraw the kernel state a stop of the daemon leaves to the next start.
type serverStopsPlugins struct {
	ze.PluginManager
	// stopServer MUST be safe to call again: a normal stop has already run it.
	stopServer func()
}

// StopAll stops the plugin server, then what the manager still holds.
func (m serverStopsPlugins) StopAll(ctx context.Context) error {
	m.stopServer()
	return m.PluginManager.StopAll(ctx)
}
