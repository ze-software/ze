// Design: docs/architecture/fleet-interface.md -- the live activity part of a hub over its own commands
// Related: source.go -- implements fleetui.ActivityPart over show/request fleet alarm and task commands
//
// Linking this package registers ActivityPart for a real hub build.
// cmd/ze/hub/register_fleet_ui_activity.go is the importer under
// ze_web && ze_fleet_ui && !ze_fleet_ui_sample.

package activity

import "github.com/ze-software/ze/internal/component/web/fleetui"

func init() {
	fleetui.MustRegisterActivityPart(New())
}
