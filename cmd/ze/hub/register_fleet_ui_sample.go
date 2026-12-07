// Design: docs/architecture/fleet-interface.md -- ze_fleet_ui_sample review-build import
//
// Links the registration of the fleet interface's sample data source, which
// makes the sample estate the build's source and so turns the fleet routes
// on. Neither ze_fleet_ui nor ze_fleet_ui_sample is a row of feature-gates.txt,
// because every tag in that file is set by every shipped ze build: ze_fleet_ui
// is off by default in ze (on in ./zem and ./zem-demo, and opt-in for any ze
// build), and ze_fleet_ui_sample is set only by review builds such as
// ./zem-demo. TestShippedZeLinksNoFleetSample (cmd/ze) proves no shipped flavor
// links the sample package or its registration.

//go:build ze_web && ze_fleet_ui && ze_fleet_ui_sample

package hub

import (
	_ "github.com/ze-software/ze/internal/component/web/fleetui/sample/register"
)
