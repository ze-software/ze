// Design: docs/architecture/diagnostics/production-diagnostics.md -- fixture registration for show system diagnostics
// Related: plugin_system_diagnostics_show.go -- scenario body

package fixture

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/system-diagnostics-show", func(ctx context.Context, _ []string) error {
		return Observe(ctx, "system-diagnostics-show-test", &sdk.Registration{}, plugin16AfterEOR(pluginSystemDiagnostics))
	}, StopsDaemon)
}
