// Design: docs/architecture/doctor-and-health-checks.md -- the doctor event code of the fleet pages
// Related: source_parts.go -- partFailed, which raises the code
//
// The code registers from this package, so only a build that links the fleet
// pages knows it.

package fleetui

import "github.com/ze-software/ze/internal/core/diagnostic"

// codeDoctorFleetFactsUnreadable reports device facts the fleet pages could
// not read.
const codeDoctorFleetFactsUnreadable = "doctor-fleet-facts-unreadable"

// exampleShowDoctor is the command that lists the doctor findings.
const exampleShowDoctor = "ze show doctor"

// fleetEventCodes are the report-bus codes this package raises, which the
// recent-events doctor check reports.
var fleetEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorFleetFactsUnreadable},
}

func init() {
	meta := diagnostic.CodeMeta{
		Code:  codeDoctorFleetFactsUnreadable,
		Title: "Fleet pages cannot read some device facts",
		Description: "The hub could not read the inventory and health, the last samples, the relay grants, or the groups and templates of its devices while it built a fleet page or followed one for live updates. " +
			"The pages still list every device and show these facts as missing until the read succeeds, so a connected device can show as Unknown. " +
			"The event names the facts and the cause, once for each kind of fact in ten minutes.",
		Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-fleet-facts-unreadable"},
	}
	if err := diagnostic.Register(meta); err != nil {
		panic("BUG: fleetui: doctor code registration refused: " + err.Error())
	}

	for _, event := range fleetEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: fleetui: event code registration refused: " + err.Error())
		}
	}
}
