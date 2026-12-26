// Design: docs/guide/l2tp.md -- the answer of an L2TP command while no service is published
// Related: service_locator.go -- LookupService, whose nil this answers
// Related: show_health.go -- a handler that answers it

package l2tp

import (
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// serviceAbsence explains an L2TP command that found no published service.
// The hub registers the subsystem only when the boot config enables it
// (cmd/ze/hub/register_l2tp.go), and the enabled leaf is restart-only
// (ze-l2tp-conf.yang), so the fix after start is the leaf plus a restart. A
// block the hub refused at start is reported under ze doctor
// (cmd/ze/hub/service_not_started.go), which the why names.
var serviceAbsence = plugindispatch.SubsystemAbsence{
	Problem:       "l2tp: subsystem not running",
	Subject:       "L2TP",
	StatusCommand: "show l2tp",
	NotRunningWhy: "ze started without the L2TP subsystem (no l2tp block, l2tp enabled false, or no listener " +
		"under environment l2tp server), ze refused the l2tp block at start, or ze is stopping. " +
		"If `ze doctor` reports the L2TP subsystem, do what it says instead of the change below. " +
		"L2TP also needs a listener: if environment l2tp has no server, also run " +
		"`set environment l2tp server main port 1701`, which listens on every IPv4 address. " +
		"If l2tp is enabled and has a server, change nothing. " +
		"Commit any change, then restart ze: L2TP starts only when ze starts",
	NotRunningFix: "set l2tp enabled true",
	Published:     func() bool { return LookupService() != nil },
}

// ServiceUnavailableResponse answers an L2TP command, reached through ctx,
// that found LookupService nil: it tells a daemon still starting its
// subsystems from one that runs without L2TP, and names the fix for each.
func ServiceUnavailableResponse(ctx *plugindispatch.CommandContext) *plugin.Response {
	return serviceAbsence.Response(ctx)
}
