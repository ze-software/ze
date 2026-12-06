// Design: docs/architecture/hub-architecture.md -- when the plugins are told that the daemon started
// Overview: main.go -- runYANGConfig binds this before Engine.Start

package hub

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/engine"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// announceReadyAfterSubsystems makes the plugins' post-startup callback
// (OnAllPluginsReady) wait for the Engine's subsystems. The plugin server
// completes its startup inside Engine.Start, before any subsystem starts, and
// a subsystem registers its commands at init and answers them only once it has
// started. Fanned out from the plugin startup, the callback let a plugin
// dispatch such a command and be refused. The server therefore holds the
// fan-out, and the Engine releases it after its last subsystem started.
//
// Caller MUST call it before Engine.Start and before the plugin server starts.
// The Engine names no subsystem and no plugin here: it runs one callback.
func announceReadyAfterSubsystems(server *pluginserver.Server, eng *engine.Engine) error {
	release, err := server.HoldPostStartup()
	if err != nil {
		return fmt.Errorf("hold the post-startup callback: %w", err)
	}
	if err := eng.OnStarted(release); err != nil {
		// Nothing else would release the hold, and a held fan-out never
		// delivers: lift it so the server fans out on its own.
		release()
		return fmt.Errorf("bind its release to the engine: %w", err)
	}
	return nil
}
