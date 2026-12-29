// Design: docs/architecture/fleet-interface.md -- the parts a real hub answers over its own commands and configuration
// Related: estate.go -- the estate part this file registers
// Related: reports.go -- the inventory-health part this file registers
// Related: samples.go -- the latest-sample part this file registers
// Related: views.go -- the views part this file registers
// Related: labels.go -- the label edit part this file registers
//
// Linking this package turns the fleet routes on, because they mount only when
// an estate part is registered. cmd/ze/hub/register_fleet_ui_estate.go is the
// importer. A second estate part panics at start, so a build that links the
// sample estate MUST NOT link this package.

package estate

import "github.com/ze-software/ze/internal/component/web/fleetui"

func init() {
	fleetui.MustRegisterEstatePart(New())
	fleetui.MustRegisterInventoryHealthPart(reportsPart{})
	fleetui.MustRegisterLatestSamplePart(samplesPart{})
	fleetui.MustRegisterViewsPart(viewsPart{})
	fleetui.MustRegisterLabelEditPart(labelsPart{})
}
