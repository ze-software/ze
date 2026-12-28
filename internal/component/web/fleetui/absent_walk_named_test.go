// Design: docs/architecture/fleet-interface.md -- the places the registry walk must judge for each part
// Related: absent_walk_test.go -- the walk, which compares this list with the places it judged
// Related: absent_walk_places_test.go -- the names of the places

package fleetui_test

import (
	"slices"
	"strings"
)

// walkNamed is a place that shows a fact of a part, so the walk must judge it
// for that part.
type walkNamed struct {
	part string
	// on is part of the address of the answers that draw the place. Empty is
	// every address.
	on string
	// within is part of the name of the place, or of a place inside it.
	within string
}

// The addresses of the cards of one kind of dashboard. A card two dashboards
// have needs a row for each: a row without an address is met by either.
const (
	walkEstateCard = "/dashboard-card/estate/"
	walkGroupCard  = "/dashboard-card/group/"
	walkDeviceCard = "/dashboard-card/device/"
)

// walkUnknownInfo is the explanation of the Unknown state in the Devices card.
const walkUnknownInfo = `card "Devices" > legend "Unknown" > explanation`

// walkNamedPlaces is the list of the places that show each part. A page that
// starts to show a part at another place adds a row. The walk finds a place by
// what changes in it, so without this list a part that reached none of its
// places but one would pass.
//
// A place with no row is one the walk cannot tell apart: a term of the filter
// and a level of the tree. The event part shows nowhere.
var walkNamedPlaces = []walkNamed{
	{part: "views", within: `table "Tree views"`},
	{part: "views", within: `table "Saved filters"`},
	{part: "views", within: `menu "Saved filters"`},
	{part: "views", within: `menu "Tree view"`},
	{part: "views", on: "sub=new", within: `page > card`},

	{part: "label-edit", on: "/fleet/estate/devices/", within: `confirm "Add label"`},
	{part: "label-edit", on: "/fleet/estate/devices/", within: `confirm "Remove label"`},
	{part: "label-edit", on: "/fleet/group/", within: `confirm "Add label"`},
	{part: "label-edit", on: "/fleet/group/", within: `confirm "Remove label"`},

	{part: "inventory-health", on: walkEstateCard, within: `card "Software"`},
	{part: "inventory-health", on: walkGroupCard, within: `card "Software"`},
	{part: "inventory-health", on: walkEstateCard, within: `card "Needs attention" > attention-line "device more than one version behind"`},
	{part: "inventory-health", on: walkGroupCard, within: `card "Needs attention"`},
	{part: "inventory-health", on: walkEstateCard, within: walkUnknownInfo},
	{part: "inventory-health", on: walkGroupCard, within: walkUnknownInfo},
	{part: "inventory-health", within: `cell "Version"`},
	{part: "inventory-health", within: `menu "Version"`},
	{part: "inventory-health", within: `sort "Version"`},
	{part: "inventory-health", within: `card "Details" > card "Identity"`},
	{part: "inventory-health", within: `card "Details" > card "Health"`},
	{part: "inventory-health", on: "/system/", within: `card "Identity"`},
	{part: "inventory-health", on: "/system/", within: `card "Hardware"`},
	{part: "inventory-health", on: "/system/", within: `card "Health"`},
	{part: "inventory-health", on: "/system/", within: `card "Management"`},
	{part: "inventory-health", within: `card "Quick info" > value "Model"`},
	{part: "inventory-health", within: `card "Quick info" > value "Serial number"`},
	{part: "inventory-health", within: `card "Quick info" > value "Software version"`},
	{part: "inventory-health", within: `card "Quick info" > value "Management address"`},
	{part: "inventory-health", on: "/version=", within: ` > title`},
	{part: "inventory-health", on: "/version=", within: ` > document`},
	{part: "inventory-health", on: "/version=", within: ` > crumb`},
	{part: "inventory-health", on: "/version=", within: `card "Group"`},

	{part: "latest-sample", on: walkEstateCard, within: `card "Busiest devices"`},
	{part: "latest-sample", on: walkGroupCard, within: `card "Busiest devices"`},
	{part: "latest-sample", on: walkEstateCard, within: `card "Busiest devices" > sort`},
	{part: "latest-sample", on: walkGroupCard, within: `card "Busiest devices" > sort`},
	{part: "latest-sample", within: `card "Estate" > figure "Peers up"`},
	{part: "latest-sample", within: `card "Group" > figure "Peers up"`},
	{part: "latest-sample", within: `cell "CPU"`},
	{part: "latest-sample", within: `cell "Memory"`},
	{part: "latest-sample", within: `cell "Uptime"`},
	{part: "latest-sample", within: `sort "CPU"`},
	{part: "latest-sample", within: `sort "Memory"`},
	{part: "latest-sample", within: `sort "Uptime"`},
	{part: "latest-sample", within: `card "Details" > card "Now"`},
	{part: "latest-sample", within: `card "Peers"`},
	{part: "latest-sample", within: `card "Interfaces"`},
	{part: "latest-sample", within: `card "Memory"`},
	{part: "latest-sample", within: `card "Storage"`},
	{part: "latest-sample", within: `card "Quick info" > value "Uptime"`},
	{part: "latest-sample", on: "/system/", within: `value "Uptime"`},

	{part: "relay-grant", within: `card "Details" > card "Connection"`},
	{part: "relay-grant", within: `value "Relay profile granted"`},
	{part: "relay-grant", on: "/console/", within: ` > console-head`},

	{part: "assignment", on: walkDeviceCard, within: `card "Configuration" > value "Template"`},
	{part: "assignment", on: "/config/", within: `value "Source"`},
	{part: "assignment", within: `value "Configuration group"`},
	{part: "assignment", on: "/admin/devices/", within: `cell "Group"`},
	{part: "assignment", on: "/admin/devices/", within: `value "Group"`},
	{part: "assignment", on: "/admin/templates/", within: `card "Preview"`},
	{part: "assignment", on: "/admin/templates/", within: `confirm "Change"`},
	{part: "assignment", on: "/group=", within: ` > title`},
	{part: "assignment", on: "/group=", within: ` > document`},
	{part: "assignment", on: "/group=", within: ` > crumb`},
	{part: "assignment", on: "/group=", within: `card "Group"`},

	{part: "history", on: "/dashboard-chart/estate/", within: "page"},
	{part: "history", on: "/dashboard-chart/group/", within: "page"},
	{part: "history", on: "/dashboard-chart/device/", within: "page"},
	{part: "history", on: walkEstateCard, within: `card "Devices connected"`},
	{part: "history", on: walkEstateCard, within: `card "Traffic, estate total"`},
	{part: "history", on: walkGroupCard, within: `card "Devices connected"`},
	{part: "history", on: walkGroupCard, within: `card "Traffic, group total"`},
	{part: "history", on: walkDeviceCard, within: `card "CPU"`},
	{part: "history", on: walkDeviceCard, within: `card "Memory use"`},
	{part: "history", on: walkDeviceCard, within: `card "Traffic"`},
	{part: "history", on: walkDeviceCard, within: `card "Load"`},
	{part: "history", within: `card "Metric history"`},
	{part: "history", within: `table "Devices using most"`},

	{part: "activity", on: walkEstateCard, within: `card "Alarms"`},
	{part: "activity", on: walkGroupCard, within: `card "Alarms"`},
	{part: "activity", on: walkDeviceCard, within: `card "Alarms"`},
	{part: "activity", within: `card "Estate" > figure "Open alarms"`},
	{part: "activity", within: `card "Group" > figure "Open alarms"`},
	{part: "activity", within: `cell "Alarms"`},
	{part: "activity", within: `sort "Alarms"`},
	{part: "activity", on: "/fleet/estate/alarms/", within: `table "Open alarms"`},
	{part: "activity", on: "/fleet/group/", within: `table "Open alarms"`},
	{part: "activity", within: `header-tasks`},
	{part: "activity", within: `task-panel`},
	{part: "activity", within: `task-panel > count`},
	{part: "activity", within: `card "Tasks" > count`},
	{part: "activity", on: "/fleet/tasks/", within: `card "Tasks"`},
	{part: "activity", within: `card "Details" > card "Open alarms"`},
	{part: "activity", on: "/estate/alarms/", within: `card "Details"`},
	{part: "activity", on: "/fleet/tasks/", within: `card "Details"`},

	{part: "device-config", within: `card "config-text"`},
	{part: "config-history", within: `card "config-history"`},
	{part: "config-history", within: `card "Recent changes"`},
	{part: "config-history", within: `table "Audit trail"`},
	{part: "config-history", on: "/admin/audit/", within: `card "Details"`},
	{part: "config-history", on: "/config/", within: `card "Details"`},
	{part: "divergence", within: `card "config-divergence"`},
	{part: "divergence", on: "/dashboard/", within: `card "Configuration" > callout`},

	{part: "rollout", on: walkEstateCard, within: `card "Needs attention" > attention-line "rollout paused"`},
	{part: "rollout", on: "/dashboard/", within: `card "Rollouts"`},
	{part: "rollout", within: `table "Rollouts"`},
	{part: "rollout", within: `card "Rollout"`},

	{part: "template", within: `table "Templates"`},
	{part: "template", on: "/admin/templates/", within: `card "Details"`},
	{part: "access", within: `table "Access by authorization profile"`},
	{part: "settings", within: `table "Fleet settings"`},

	{part: "device-view", on: "/system/", within: `card "Resources"`},
	{part: "device-view", on: "/interfaces/", within: "page"},
	{part: "device-view", on: "/routing/", within: "page"},
	{part: "device-view", on: "/logs/", within: "page"},
	{part: "device-view", on: "/console/", within: "page"},
}

// walkJudged is a place the walk judged, and the address of its answer.
type walkJudged struct {
	address string
	place   string
}

// names reports whether the row is about a place of the answer of address.
func (row walkNamed) names(address, place string) bool {
	return strings.Contains(address, row.on) && strings.Contains(place, row.within)
}

// finding answers the row as something the walk refuses.
func (row walkNamed) finding(run, problem string) walkFinding {
	return walkFinding{part: row.part, run: run, address: row.on, place: row.within, problem: problem}
}

// undrawn answers a finding for each named place that no answer of the first
// whole run draws. collect MUST run first.
func (walk *absentWalk) undrawn() []walkFinding {
	findings := []walkFinding{}
	for _, row := range walk.named {
		if !slices.ContainsFunc(walk.addresses, func(address string) bool {
			for place := range walk.whole[address].places {
				if row.names(address, place) {
					return true
				}
			}

			return false
		}) {
			findings = append(findings, row.finding(walkRunWhole, "no answer draws this named place"))
		}
	}

	return findings
}

// unjudged answers a finding for each named place of part that is not among
// judged.
func (walk *absentWalk) unjudged(part string, judged map[walkJudged]bool) []walkFinding {
	findings := []walkFinding{}
	for _, row := range walk.named {
		if row.part != part {
			continue
		}

		found := false
		for held := range judged {
			found = found || row.names(held.address, held.place)
		}
		if !found {
			findings = append(findings, row.finding(walkRunLeftOut, "the walk judged no such place, so nothing shows that it came from the part"))
		}
	}

	return findings
}
