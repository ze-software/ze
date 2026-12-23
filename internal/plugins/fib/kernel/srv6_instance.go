// Design: docs/architecture/fib/fib-depth-4-srv6.md -- an SRv6 route in the table of a network instance
// Related: srv6_instance_linux.go -- buildInstallRoute, which refuses the route
// Related: fibkernel.go -- programRouteLocked and processEvent keep the set below
// Related: register.go -- the init() that registers the code below

package fibkernel

import (
	"errors"
	"strconv"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// codeDoctorSRv6InstanceRoute is the report-bus code of the warning, and
// srv6InstanceSubject the one subject it is raised under.
const (
	codeDoctorSRv6InstanceRoute = "doctor-srv6-instance-route"
	srv6InstanceSubject         = "srv6-instance"
	keySRv6InstanceRoutes       = "routes"
)

// errSRv6InstanceRoute is the refusal of an SRv6 route in the table of a network
// instance on a kernel that does not answer that it carries patch 0014.
var errSRv6InstanceRoute = errors.New("the kernel does not answer that it has Ze's SRv6 patch 0014-seg6-forward-ttl")

// srv6InstanceDiagnosticCode describes the code for `ze show diagnostic`. The
// event-code registration in register.go requires it to be registered first.
var srv6InstanceDiagnosticCode = diagnostic.CodeMeta{
	Code:  codeDoctorSRv6InstanceRoute,
	Title: "SRv6 routes of a network instance are not installed",
	Description: "One or more routes with an SRv6 Service SID are in the table of a network instance (1000 to 1999), " +
		"and the kernel does not answer that it carries the Ze patch 0014-seg6-forward-ttl " +
		"(CONFIG_IPV6_SEG6_FORWARD_TTL). Without that patch the kernel looks for the SID in the table of the " +
		"instance, where it is not, so fib-kernel does not install these routes. The answer is also missing " +
		"when the probe could not run. SRv6 routes in the main table are not affected. Run Ze's appliance " +
		"kernel, or a Linux kernel built with that patch. `ze doctor` run as root says what the kernel answers. " +
		"The warning clears when no such route is left.",
	Examples: []string{exampleShowWarnings, "ze show diagnostic " + codeDoctorSRv6InstanceRoute},
}

// trackSRv6InstanceLocked records whether programming key ended in
// errSRv6InstanceRoute. Caller MUST hold f.mu.
func (f *fibKernel) trackSRv6InstanceLocked(key routeKey, err error) {
	if !errors.Is(err, errSRv6InstanceRoute) {
		delete(f.srv6Refused, key)
		return
	}
	if f.srv6Refused == nil {
		f.srv6Refused = make(map[routeKey]struct{})
	}
	f.srv6Refused[key] = struct{}{}
}

// reportSRv6InstanceLocked raises the warning while a refused route is still
// wanted, and clears it when none is. A withdrawn route is no longer in
// pendingChanges. Caller MUST hold f.mu.
func (f *fibKernel) reportSRv6InstanceLocked() {
	for key := range f.srv6Refused {
		if _, wanted := f.pendingChanges[key]; !wanted {
			delete(f.srv6Refused, key)
		}
	}
	held := len(f.srv6Refused)
	if held == f.srv6RefusedReported {
		return
	}
	f.srv6RefusedReported = held
	if held == 0 {
		report.ClearWarning(reportSourceFIB, codeDoctorSRv6InstanceRoute, srv6InstanceSubject)
		return
	}
	first := sortedRouteKeys(f.srv6Refused)[0]
	report.RaiseWarningFix(reportSourceFIB, codeDoctorSRv6InstanceRoute, srv6InstanceSubject,
		report.FitMessage(strconv.Itoa(held)+" SRv6 routes in the table of a network instance are not installed, first "+
			first.String()+": "+errSRv6InstanceRoute.Error()),
		"ze doctor", map[string]any{keySRv6InstanceRoutes: held})
}
