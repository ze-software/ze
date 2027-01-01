// Design: docs/architecture/plugin-manager-wiring.md -- the plugin startup owns its own limits
// Related: main_reload.go -- the configuration changes that wait for the plugins
// Related: filter_restore.go -- the live restore that waits for the plugins

package hub

import (
	"context"

	"github.com/ze-software/ze/internal/core/opererr"
)

// waitStartedForChange holds a configuration change until every plugin has
// started, because the plugins apply it. ready is the startup's own answer
// (pluginserver.Server.WaitForStartupComplete). The hub adds no limit: the
// plugin server bounds each wait on a plugin by what the plugin declared, and a
// limit here would refuse a change during a start that the server still allows.
// ctx ends the wait with the caller, or when the gate stands the change down
// (reloadGate.standDown).
func waitStartedForChange(ctx context.Context, ready func(context.Context) error) error {
	err := ready(ctx)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return opererr.Wrap(err,
			"the configuration change was not applied: ze had not finished starting its plugins",
			"a change waits until every plugin has started, and this request ended before that. Make the change again when ze has started. What ended the wait",
			zeDoctorCommand)
	}
	return opererr.Wrap(err,
		"the configuration change was not applied: ze could not start its plugins",
		"the plugins apply the change, so ze needs them. What ended the start",
		zeDoctorCommand)
}
