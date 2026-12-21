// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/flowexport.

package flowexport

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorFlowexportConntrackUnavailable        = "doctor-flowexport-conntrack-unavailable"
	codeDoctorFlowexportConntrackKernelUnavailable  = "doctor-flowexport-conntrack-kernel-unavailable"
	codeDoctorFlowexportConntrackKernelUnknown      = "doctor-flowexport-conntrack-kernel-unknown"
	codeDoctorFlowexportConntrackDestroyUnavailable = "doctor-flowexport-conntrack-destroy-unavailable"
	codeDoctorFlowexportSamplingSetupFailed         = "doctor-flowexport-sampling-setup-failed"
	codeDoctorFlowexportSamplingTeardownFailed      = "doctor-flowexport-sampling-teardown-failed"
	codeDoctorFlowexportSampleReadFailed            = "doctor-flowexport-sample-read-failed"
	codeDoctorFlowexportBootClockUnread             = "doctor-flowexport-boot-clock-unread"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowWarnings   = "ze show warnings"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorFlowexportConntrackUnavailable,
		Title:       "flow-export conntrack table unavailable",
		Description: "flow-export conntrack export is enabled but nf_conntrack is not loaded (nothing -- no firewall/NAT rule, no modprobe -- pulled it in), so the ctnetlink dump reads an empty table. The recent-flow ring stays empty and DDoS characterization degrades to generic-flood with no discriminating vector. Load nf_conntrack (a firewall or NAT rule does this) so per-flow records are available.",
		Examples:    []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorFlowexportConntrackUnavailable},
	},
	{
		Code:         codeDoctorFlowexportConntrackKernelUnavailable,
		Title:        "flow-export conntrack netlink protocol support unavailable",
		Description:  "flow-export conntrack export is enabled on the kernel backend, and the kernel lacks conntrack netlink protocol support (CONFIG_NF_CT_NETLINK: nf_conntrack, nf_conntrack_netlink). This is an ERROR: the daemon refuses to start. Remedy: load nf_conntrack and nf_conntrack_netlink or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorFlowexportConntrackKernelUnavailable},
		RelatedCodes: []string{codeDoctorFlowexportConntrackKernelUnknown},
	},
	{
		Code:         codeDoctorFlowexportConntrackKernelUnknown,
		Title:        "flow-export conntrack netlink protocol support could not be determined",
		Description:  "flow-export conntrack export is enabled and the probe for CONFIG_NF_CT_NETLINK gave no verdict because the kernel module and config sources could not be read. This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorFlowexportConntrackKernelUnknown},
		RelatedCodes: []string{codeDoctorFlowexportConntrackKernelUnavailable},
	},
	{
		Code:        codeDoctorFlowexportConntrackDestroyUnavailable,
		Title:       "flow-export conntrack destroy listener unavailable",
		Description: "flow-export could not subscribe to kernel NFNLGRP_CONNTRACK_DESTROY events, so conntrack export fell back to periodic table dumps only and short-lived flows ending between dumps may be missed. Verify CAP_NET_ADMIN and nf_conntrack_netlink support with `ze show doctor`.",
		Examples:    []string{exampleDoctorJSON, exampleShowWarnings, exampleShowDiagPrefix + codeDoctorFlowexportConntrackDestroyUnavailable},
	},
	{
		Code:        codeDoctorFlowexportSamplingSetupFailed,
		Title:       "flow-export does not sample an interface",
		Description: "flow-export could not install the tc sample filter on an interface named in flow-export sampling, so sFlow collectors receive no packet samples from it. The message names the interface and the cause. If the interface does not exist yet, do nothing: Ze samples it when it appears. If its link type is not supported, remove it from flow-export sampling. For any other cause, do what it says and check `ze show doctor`.",
		Examples:    []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorFlowexportSamplingSetupFailed},
	},
	{
		Code:        codeDoctorFlowexportSamplingTeardownFailed,
		Title:       "flow-export tc packet-sampling filter teardown failed",
		Description: "flow-export failed to remove an installed tc ingress sample filter when stopping or reloading packet sampling. A stale kernel tc sample filter may remain on the interface until removed manually or replaced by the next sampling configuration. Inspect the interface filters and check `ze show doctor`.",
		Examples:    []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorFlowexportSamplingTeardownFailed},
	},
	{
		Code:        codeDoctorFlowexportSampleReadFailed,
		Title:       "flow-export could not read packet samples from Linux",
		Description: "flow-export reads the packets Linux samples from the psample netlink group, and one or more reads failed, so sFlow collectors did not receive the samples those reads held. The message carries the last cause. If it is \"no buffer space available\", Linux took samples faster than Ze read them: raise the sampling rate value (flow-export sampling interface <name> rate) so that Linux takes fewer. If it names an interface, Ze read the sample and could not tell its interface or its header: do what the cause says, or remove the interface from flow-export sampling. If it says that another program took the sample, no Ze setting stops it: do what the cause says, or stop that program from sampling the traffic. For any other cause, report it to the Ze project with the kernel version.",
		Examples:    []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorFlowexportSampleReadFailed},
	},
	{
		Code:        codeDoctorFlowexportBootClockUnread,
		Title:       "flow-export cannot read the host boot clock",
		Description: "flow-export counts NetFlow v9 sysUpTime, its FIRST_SWITCHED and LAST_SWITCHED, and the sFlow v5 datagram uptime from the host's boot, read from Linux CLOCK_BOOTTIME (RFC 3954 Section 5.1, sFlow v5 Section 5). The clock could not be read, which happens on every platform but Linux, so the exporter counts from its own start instead and the uptime a collector sees restarts at every config reload and daemon restart. Run Ze on Linux, where CLOCK_BOOTTIME has been available since Linux 2.6.39.",
		Examples:    []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorFlowexportBootClockUnread},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorFlowexportConntrackDestroyUnavailable},
	{Code: codeDoctorFlowexportSamplingSetupFailed},
	{Code: codeDoctorFlowexportSamplingTeardownFailed},
	{Code: codeDoctorFlowexportSampleReadFailed},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: flowexport: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: flowexport: doctor event code registration refused: " + err.Error())
		}
	}
}
