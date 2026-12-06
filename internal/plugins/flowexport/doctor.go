// Design: register.go -- DoctorChecks registration (flow-export-conntrack-tracking).
// Related: conntrack_worker.go -- the periodic dump that feeds the recent-flow ring.
// Related: exporter.go -- exportEpoch, whose boot clock read bootClockDoctorCheck repeats.
//
// flow-export conntrack export reads the kernel nf_conntrack table over ctnetlink.
// If nf_conntrack is not loaded (nothing else pulled it in -- no firewall/NAT rule,
// no explicit modprobe), the table read returns nothing, the recent-flow ring
// stays empty, and the DDoS characterizer silently degrades to generic-flood with
// no discriminating vector. `ze doctor` surfaces that instead of leaving it silent.

package flowexport

import (
	"os"
	"runtime"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// nfConntrackAvailable reports whether the kernel conntrack table is available to
// read. A package var so the doctor test can stub it.
var nfConntrackAvailable = nfConntrackAvailableImpl

// nfConntrackAvailableImpl reports whether nf_conntrack is loaded:
// /proc/sys/net/netfilter/nf_conntrack_max exists only once the module is loaded
// (a firewall/NAT rule, or an explicit modprobe, pulls it in). Its absence means
// the ctnetlink dump the conntrack worker uses returns an empty table. The check
// is registered for linux only; on other platforms /proc is absent so it reports
// false, but the check never runs there.
func nfConntrackAvailableImpl() bool {
	if runtime.GOOS != "linux" {
		return true // nf_conntrack is a linux concept; do not warn elsewhere
	}
	_, err := os.Stat("/proc/sys/net/netfilter/nf_conntrack_max")
	return err == nil
}

// checkConntrackTracking warns when flow-export conntrack export is enabled but
// nf_conntrack is not available, so operators learn why DDoS characterization
// degrades to generic-flood (empty recent-flow ring) rather than hitting it blind.
func checkConntrackTracking(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	fe := tree.GetContainer(configRootFlowExport)
	if fe == nil {
		return nil
	}
	ct := fe.GetContainer("conntrack")
	if ct == nil {
		return nil
	}
	enabled, ok := ct.Get("enabled")
	// refuse-by-default: guards startFlowSubsystems -- an unset flow-export conntrack enabled leaf keeps its YANG default false, so startFlowSubsystems starts no conntrack worker
	if !ok {
		return nil
	}
	if enabled != configBoolTrue {
		return nil
	}
	if nfConntrackAvailable() {
		return nil
	}
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorFlowexportConntrackUnavailable,
		Fix:      "sudo modprobe nf_conntrack",
		Severity: "warning",
		Message:  "flow-export conntrack export is enabled but the kernel nf_conntrack table is unavailable (module not loaded -- e.g. no firewall/NAT rule pulled it in); the recent-flow ring stays empty and DDoS characterization degrades to generic-flood with no target vector",
	}}
}

const (
	// bootClockCheckName is the registered name of the post-config doctor check
	// reporting a host boot clock flow-export cannot read.
	bootClockCheckName = "flow-export-boot-clock"

	// bootClockCheckOrder places the check beside flow-export-conntrack-tracking (761).
	bootClockCheckOrder = 762

	// bootClockFixOffLinux clears the finding off Linux: Ze reads the host
	// boot clock only there (boottime_other.go).
	bootClockFixOffLinux = "run ze on Linux, the one platform where flow-export reads the host boot clock (CLOCK_BOOTTIME)"

	// bootClockFixLinux clears the finding on Linux: clock_gettime(2) knows
	// CLOCK_BOOTTIME from Linux 2.6.39, so a refusal there is an older kernel
	// or a policy that confines the system call.
	bootClockFixLinux = "run ze on Linux 2.6.39 or later, and let the seccomp or container policy that confines ze allow clock_gettime"
)

// bootClockDoctorCheck is registered in register.go. The clock is the host's,
// so the operator's process and the daemon read the same answer, and the check
// takes a config phase (docs/architecture/doctor-and-health-checks.md, "The
// phase decides what a check may read").
var bootClockDoctorCheck = registry.DoctorCheckDef{
	Name:         bootClockCheckName,
	Phase:        rpc.DoctorPhasePostConfig,
	Order:        bootClockCheckOrder,
	Dependencies: []string{"config-loaded"},
	Platforms:    []string{"any"},
	Codes:        []string{codeDoctorFlowexportBootClockUnread},
	Check:        checkBootClock,
}

// checkBootClock warns when flow-export sends to a collector but the host boot
// clock cannot be read. exportEpoch then counts from the exporter's start, so
// the NetFlow v9 sysUpTime and the sFlow v5 uptime a collector receives restart
// at every config reload and daemon restart. It reads the clock through the
// same readHostBootClock exportEpoch reads, so the finding and the Warn line
// exportEpoch logs report one fact under one code.
func checkBootClock(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards bootClockDoctorCheck -- a context holding a non-*Tree carries no parsed config
	if !ok {
		return nil
	}
	// refuse-by-default: guards bootClockDoctorCheck -- missing-config phase supplies a nil tree
	if tree == nil {
		return nil
	}
	fe := tree.GetContainer(configRootFlowExport)
	// refuse-by-default: guards bootClockDoctorCheck -- no flow-export section builds no exporter, so no uptime is sent
	if fe == nil {
		return nil
	}
	// refuse-by-default: guards bootClockDoctorCheck -- an uptime reaches only a collector, so none configured sends none
	if len(fe.GetList("collector")) == 0 {
		return nil
	}
	_, err := readHostBootClock()
	if err == nil {
		return nil
	}
	fix := bootClockFixOffLinux
	if runtime.GOOS == "linux" {
		fix = bootClockFixLinux
	}
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorFlowexportBootClockUnread,
		Fix:      fix,
		Severity: "warning",
		Message: "flow-export cannot read the host boot clock (" + err.Error() + "), so the NetFlow v9 sysUpTime and the sFlow v5 uptime " +
			"its collectors receive count from the exporter's start and restart at every config reload and daemon restart",
	}}
}
