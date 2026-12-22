// Design: docs/architecture/doctor-and-health-checks.md -- doctor codes owned by internal/plugins/kernel
// Related: doctor.go -- the faults and the event reported under these codes
// Related: register.go -- declares the check and answers it

package kernel

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	codeRoutewatchDown   = "doctor-kernel-routewatch-down"
	codeRoutesUnreadable = "doctor-kernel-routes-unreadable"
	codeRouteEventsLost  = "doctor-kernel-route-events-lost"

	routeImportCheckName = "kernel-route-import"
)

// routeImportCheckDecl declares the check routeObserver.findings answers. Lost
// events are no part of it: they are over once read for, so they are an event on
// the report bus.
var routeImportCheckDecl = rpc.DoctorCheckDecl{
	Name:  routeImportCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeRoutewatchDown, codeRoutesUnreadable},
}

var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeRoutewatchDown,
		Title: "Kernel routes are not followed",
		Description: "The kernel plugin cannot follow the main routing table of Linux, so the kernel routes Ze " +
			"redistributes can be out of date. The routes it announced stay announced. It opens the table again by " +
			"itself, at most 32 seconds apart, and the finding goes once it has read the table. The finding carries " +
			"the cause, and the fix for that cause: a limit of open files, or a lack of memory. On a system with no " +
			"such table the plugin imports nothing and does not try again: delete the kernel section and commit.",
		Examples: []string{"ze show doctor", "ze show diagnostic " + codeRoutewatchDown},
	},
	{
		Code:  codeRoutesUnreadable,
		Title: "Kernel routes cannot be read",
		Description: "Linux refused, or did not finish, a read of the main routing table. The kernel plugin still " +
			"receives route events, but a route that Linux dropped without an event stays announced until a read " +
			"succeeds. The plugin reads again by itself, and the finding goes once it has read every route it was " +
			"in doubt about. The finding carries the cause, and the fix for that cause.",
		Examples: []string{"ze show doctor", "ze show diagnostic " + codeRoutesUnreadable},
	},
	{
		Code:  codeRouteEventsLost,
		Title: "Kernel route events were lost",
		Description: "Linux had more route events for the kernel plugin than its queue holds, and dropped some. The " +
			"plugin reads the whole main table again by itself, so one such event needs no action. Until those reads " +
			"end, the kernel routes Ze redistributes can be out of date. Ze raises at most one event in ten minutes. " +
			"When they keep coming, a program changes routes faster than Ze can follow: the command ip monitor route " +
			"shows the changes with the protocol of the program that makes them.",
		Examples: []string{fixEventsLost, "ze show diagnostic " + codeRouteEventsLost},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: kernel: doctor code registration refused: " + err.Error())
		}
	}
	// The daemon refuses a raise whose code is not registered as an event code.
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeRouteEventsLost}); err != nil {
		panic("BUG: kernel: doctor event code registration refused: " + err.Error())
	}
}
