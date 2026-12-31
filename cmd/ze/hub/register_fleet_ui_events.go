// Design: docs/architecture/fleet-interface.md -- registers the live hub EventPart when web and fleet UI are built without the sample
//
// Linking this package turns on live hub event streams in fleetui. A build
// with ze_fleet_ui_sample uses the sample event stream instead, and shipped
// ze builds leave ze_fleet_ui unset so neither links.

//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

import (
	"github.com/ze-software/ze/internal/component/web/fleetui"
)

func init() {
	fleetui.MustRegisterEventPart(newHubEventPart())
}
