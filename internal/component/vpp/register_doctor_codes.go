// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/vpp.
// Design: docs/research/vpp-deployment-reference.md -- VPP ownership and lifecycle doctor codes (`doctor-vpp-not-ours`, `doctor-vpp-outside-unit`, `doctor-vpp-unit-control`).

package vpp

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorVPPProcess              = "doctor-vpp-process"
	codeDoctorVPPStats                = "doctor-vpp-stats"
	codeDoctorVPPStatsPerNodeCounters = "doctor-vpp-stats-per-node-counters"
	exampleDoctorJSON                 = "ze doctor '|' json"
	exampleShowWarnings               = "ze show warnings"

	// doctorVPPDPDKCode names a missing VFIO module or PCI device, or original NIC
	// state that cannot be captured. doctorDiagnosticCodes below registers it, so
	// `ze show diagnostic doctor-vpp-dpdk` answers.
	doctorVPPDPDKCode = "doctor-vpp-dpdk"

	doctorVPPDPDKLeftBoundCode = "doctor-vpp-dpdk-left-bound"

	doctorVPPCPUIsolationCode = "doctor-vpp-cpu-isolation"

	doctorVPPHugepagesCode = "doctor-vpp-hugepages"

	doctorVPPInterfaceInUseCode = "doctor-vpp-interface-in-use"

	doctorVPPNUMAAlignmentCode = "doctor-vpp-numa-alignment"

	doctorVPPSMTSiblingsCode = "doctor-vpp-smt-siblings"

	doctorVPPDPDKQueuesUnreadableCode = "doctor-vpp-dpdk-queues-unreadable"

	doctorVPPDPDKQueuesSkippedCode = "doctor-vpp-dpdk-queues-skipped"

	doctorVPPBundleMissingCode = "doctor-vpp-bundle-missing"

	doctorVPPBundleMismatchCode = "doctor-vpp-bundle-mismatch"

	doctorVPPBundleDamagedCode = "doctor-vpp-bundle-damaged"

	doctorVPPFilesWriteCode = "doctor-vpp-files-write"

	doctorVPPUnitMissingCode = "doctor-vpp-unit-missing"

	doctorVPPUnitControlCode = "doctor-vpp-unit-control"

	doctorVPPOutsideUnitCode = "doctor-vpp-outside-unit"

	doctorVPPNotOursCode = "doctor-vpp-not-ours"

	doctorVPPStartMethodCode = "doctor-vpp-start-method"

	doctorVPPRecoveryCode = "doctor-vpp-recovery"

	doctorVPPPortAbsentCode = "doctor-vpp-port-absent"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
const vppNotOursTitle = "VPP API socket belongs to a process Ze did not start"

var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorVPPProcess,
		Title:       "VPP process ownership is unavailable",
		Description: "VPP API and statistics ownership requires a supported 64-bit Linux runtime kernel with SO_PEERPIDFD and pidfs. Install and boot Ze's runtime kernel when the capability probe fails. A retained process observation failure remains unknown and cannot release subscriber resources. Inspect ze show warnings for the exact process and descriptor failure; resolve the host or descriptor condition before reconnecting.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-vpp-process", exampleShowWarnings},
	},
	{
		Code:        codeDoctorVPPStats,
		Title:       "VPP runtime statistics unavailable",
		Description: "The running VPP statistics connection or a statistics read failed. Interface counters used by subscriber accounting and idle detection cannot be treated as zero. Inspect show warnings for the retained socket or read failure, then check the configured VPP statistics socket and its permissions. A successful read clears only its own statistics category from the same live API owner; an unrelated read cannot hide the failure.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-vpp-stats"},
	},
	{
		Code:        codeDoctorVPPStatsPerNodeCounters,
		Title:       "VPP nodes stats group selected without per-node-counters",
		Description: "The vpp stats groups setting explicitly selects the nodes group while vpp stats per-node-counters is false. Without per-node-counters on in startup.conf, VPP publishes no /sys/node/ entries, so ze_vpp_node_* Prometheus metrics stay empty. Enable per-node-counters to populate per-node graph counters (toggling per-node-counters restarts managed VPP).",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + codeDoctorVPPStatsPerNodeCounters},
	},
	{
		Code:        doctorVPPDPDKCode,
		Title:       "VPP DPDK readiness failure",
		Description: "VPP DPDK is configured but a required VFIO module or PCI device is missing, or the device's original driver and override cannot be captured for restoration. An ambiguous legacy override requires a kernel providing driver_override_raw before binding.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-vpp-dpdk"},
	},
	{
		Code:        doctorVPPDPDKLeftBoundCode,
		Title:       "VPP DPDK NIC still bound to vfio-pci while VPP is stopped",
		Description: "A configured VPP DPDK PCI interface remains bound to vfio-pci while VPP is not running (for example after an unclean VPP stop or a failed DPDK unbind). The NIC cannot carry Linux traffic until VPP starts and adopts it or vfio-pci is unbound.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPDPDKLeftBoundCode},
	},
	{
		Code:        doctorVPPHugepagesCode,
		Title:       "VPP hugepage reservation problem",
		Description: "VPP is enabled but the host's boot-time hugepage reservation is missing, smaller than VPP needs, clamped by the kernel, or (for 1G pages) unsupported by the CPU. Reserve hugepages via image.hugepages or the boot cmdline.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-vpp-hugepages"},
	},
	{
		Code:        doctorVPPCPUIsolationCode,
		Title:       "VPP worker CPUs are not isolated",
		Description: "VPP pins worker threads to CPUs the Linux scheduler still owns, or the host does not report which CPUs are isolated, or every online CPU is isolated and the Linux control plane has none. A VPP worker busy-polls, so a CPU it shares with Linux costs both. Isolate the worker cores with isolcpus on the boot cmdline, or with image.isolated-cpus on an appliance.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-vpp-cpu-isolation"},
	},
	{
		Code:        doctorVPPInterfaceInUseCode,
		Title:       "VPP interface role conflict",
		Description: "An interface or VLAN sub-interface is configured in incompatible VPP dataplane roles at the same time (for example, a bridge or bond member or SPAN mirror destination paired with a VPP forwarding feature or LCP host pair). Remove one of the conflicting references and re-validate with ze config validate.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPInterfaceInUseCode},
	},
	{
		Code:        doctorVPPNUMAAlignmentCode,
		Title:       "VPP DPDK NIC and workers span NUMA nodes or NUMA balancing is active",
		Description: "A configured DPDK PCI device sits on a NUMA node that hosts no VPP worker core, VPP workers span other NUMA nodes than the NIC, or Linux automatic NUMA balancing (kernel.numa_balancing) is enabled on a multi-node VPP host. Cross-NUMA polling adds interconnect latency and automatic NUMA balancing migrates VPP hugepage-backed memory across nodes. Pin VPP workers on the NIC's NUMA node with set vpp cpu worker-cores or set vpp cpu workers alongside isolcpus, and disable automatic NUMA balancing via set sysctl setting kernel.numa_balancing value 0 or numa_balancing=disable on the boot cmdline.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPNUMAAlignmentCode},
	},
	{
		Code:        doctorVPPSMTSiblingsCode,
		Title:       "VPP worker core shares an SMT physical core with an unisolated sibling",
		Description: "A VPP worker busy-polls on a logical CPU whose SMT sibling hardware thread is neither another VPP worker nor isolated by the kernel. Linux scheduler tasks on the sibling share execution units and L1/L2 caches with the VPP worker. Isolate the SMT sibling with isolcpus on the boot cmdline (or image.isolated-cpus on an appliance), or assign it as a VPP worker via set vpp cpu worker-cores or set vpp cpu workers.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPSMTSiblingsCode},
	},
	{
		Code:        doctorVPPDPDKQueuesUnreadableCode,
		Title:       "VPP DPDK NIC channel limits could not be read",
		Description: "A configured DPDK PCI device has explicit rx-queues or tx-queues while still on its kernel driver (or unbound), and Ze could not read ETHTOOL_GCHANNELS to verify the queue count.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPDPDKQueuesUnreadableCode},
		HostVerdict: true,
	},
	{
		Code:        doctorVPPDPDKQueuesSkippedCode,
		Title:       "VPP startup skipped over-maximum DPDK queue directive",
		Description: "At VPP startup, a configured rx-queues or tx-queues count exceeded the kernel driver's ETHTOOL_GCHANNELS maximum, so Ze omitted that directive from startup.conf instead of blocking boot.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPDPDKQueuesSkippedCode},
		HostVerdict: true,
	},
	{
		Code:        doctorVPPBundleMissingCode,
		Title:       "VPP bundle missing from Ze installation folder",
		Description: "VPP is enabled in managed mode, but no VPP runtime bundle was found in the Ze installation folder and this binary carries no embedded VPP bundle. Install the packaged Ze release carrying the VPP bundle or place a matching bundle in the Ze folder; Ze never falls back to /usr/bin/vpp.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPBundleMissingCode},
	},
	{
		Code:        doctorVPPBundleMismatchCode,
		Title:       "Installed VPP bundle does not match Ze build identity",
		Description: "The VPP bundle present in the Ze installation folder was built from a different VPP version, commit, or patch series than this Ze binary expects. Reinstall or rebuild so the image and Ze share the same pinned VPP bundle.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPBundleMismatchCode},
	},
	{
		Code:        doctorVPPBundleDamagedCode,
		Title:       "VPP runtime bundle files failed integrity verification",
		Description: "One or more files under the VPP bundle runtime directory are missing, unlisted, group/world-writable, or fail checksum or size verification (including after an automatic repair attempt).",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPBundleDamagedCode},
	},
	{
		Code:        doctorVPPFilesWriteCode,
		Title:       "Cannot write VPP runtime files into Ze installation folder",
		Description: "Unpacking Ze's embedded VPP bundle failed due to insufficient free disk space or a read-only installation filesystem (such as /usr mounted read-only). Free disk space or use a /usr/local installation.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPFilesWriteCode},
	},
	{
		Code:        doctorVPPUnitMissingCode,
		Title:       "VPP systemd template unit is not installed",
		Description: "VPP is enabled on a systemd host, but ze-vpp@.service is missing. Install the systemd units and polkit rule with sudo ze install systemd.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPUnitMissingCode},
	},
	{
		Code:        doctorVPPUnitControlCode,
		Title:       "User ze cannot control VPP systemd unit via polkit",
		Description: "The polkit rule 50-ze-vpp.rules is missing or polkit is absent or older than 0.106, so user ze cannot start or stop ze-vpp@<release>.service without root.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPUnitControlCode},
	},
	{
		Code:        doctorVPPOutsideUnitCode,
		Title:       "Ze VPP process is running outside ze-vpp systemd unit",
		Description: "The running VPP matches Ze's /run/ze-vpp/start-record and bundle manifest digest but runs outside ze-vpp@<release>.service (identified by PID and cgroup/unit when readable, never /proc/<pid>/exe). Its running configuration may be out of date; Ze continues using it while healthy and ends it through its retained pidfd on failure so ze-vpp@<release>.service can start.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPOutsideUnitCode, exampleShowWarnings},
	},
	{
		Code:        doctorVPPNotOursCode,
		Title:       vppNotOursTitle,
		Description: "A VPP process answered on Ze's API socket whose SO_PEERPIDFD identity or bundle manifest digest does not match Ze's /run/ze-vpp/start-record (identified by PID, socket path, cgroup/unit when readable, and start-record status, never /proc/<pid>/exe). The VPP backend does not run, and Ze never programs or signals a foreign VPP.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPNotOursCode, exampleShowWarnings},
	},
	{
		Code:        doctorVPPStartMethodCode,
		Title:       "VPP start method prerequisites failed",
		Description: "The detected VPP start method has a configuration or privilege problem that checkVPPUnitSetup does not cover (under exec: missing CAP_NET_ADMIN or CAP_NET_RAW, or RLIMIT_MEMLOCK below 256 MiB without CAP_IPC_LOCK; under systemd: ze-vpp@<release>.service User= mismatch or failed pidfd signal-0 probe, RestartUSec exceeding vpp.recovery.deadline, or ze.service Requires/BindsTo/PartOf coupling on ze-vpp@<release>.service).",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPStartMethodCode},
	},
	{
		Code:        doctorVPPRecoveryCode,
		Title:       "VPP dataplane failure recovery active or withdrawn",
		Description: "Ze declared VPP API or process loss and is verifying, terminating, restarting, reconfiguring, backing off, stabilizing after a crash-loop return, or has withdrawn dataplane readiness after passing the recovery deadline or crash-loop limit. Inspect the reported cause, start time, D-4 lifecycle state, and next recovery step.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPRecoveryCode, exampleShowWarnings},
	},
	{
		Code:        doctorVPPPortAbsentCode,
		Title:       "Configured VPP interface port is absent in VPP",
		Description: "One or more configured Ethernet ports (identified by os-name or match mac selector) are absent from VPP. Ze polls sw_interface_dump periodically and binds and brings each port up automatically when it appears.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + doctorVPPPortAbsentCode, "show interface"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: vpp: doctor code registration refused: " + err.Error())
		}
	}
}
