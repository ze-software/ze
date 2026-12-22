// Design: docs/architecture/cli/plugin-modes.md — ze install root handler registration

package install

import (
	"sync"

	"github.com/ze-software/ze/internal/component/command/registry"
)

// rootOnce registers the `install` root once, on the first action a feature
// registers under it.
var rootOnce sync.Once

// registerRoot registers the `install` root handler. It is called by Register
// and RegisterDefault, never from init: linking this package does not make
// `install` a command, because always-on code links it for the native-owner
// seam alone (internal/plugins/init calls RegisterBootstrap). A build that
// links no install action, such as ze-stripped, answers "unknown command:
// install" rather than a usage line that lists nothing.
func registerRoot() {
	rootOnce.Do(func() {
		registry.MustRegisterRootHandler("install", func(_ *registry.RuntimeContext, args []string) int {
			return Dispatch(args)
		}, registry.Meta{
			ShortHelp: "Set up a placed ze on this host, its systemd service, or remote devices",
			Mode:      "setup",
			Section:   registry.SectionSystem,
			SubsFunc:  Subcommands,
		})
	})
}
