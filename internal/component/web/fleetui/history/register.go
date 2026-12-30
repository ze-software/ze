// Design: docs/architecture/fleet-interface.md -- the live history part of a hub over its own commands
// Related: history.go -- implements fleetui.HistoryPart over show fleet sample series and storage
//
// Linking this package registers HistoryPart for a real hub build.
// cmd/ze/hub/register_fleet_ui_history.go is the importer under
// ze_web && ze_fleet_ui && !ze_fleet_ui_sample.

package history

import "github.com/ze-software/ze/internal/component/web/fleetui"

func init() {
	fleetui.MustRegisterHistoryPart(New())
}
