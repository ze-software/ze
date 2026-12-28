// Design: docs/architecture/fleet-interface.md -- the hub's own data source for the fleet interface
//
// Links the estate part of a real hub, which reads the devices from the hub's
// own commands and so turns the fleet routes on. A build has one estate part:
// the sample registers its own (register_fleet_ui_sample.go), so this file
// leaves a build with ze_fleet_ui_sample alone. TestShippedZeLinksNoFleetSample
// (cmd/ze) proves that no shipped ze links the fleet interface or this part.

//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

import (
	_ "github.com/ze-software/ze/internal/component/web/fleetui/estate"
)
