// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/iface/netlink.

package ifacenetlink

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorWireGuardUnavailable     = "doctor-wireguard-unavailable"
	codeDoctorWireGuardUnknown         = "doctor-wireguard-unknown"
	codeDoctorXFRMInterfaceUnavailable = "doctor-xfrm-interface-unavailable"
	codeDoctorXFRMInterfaceUnknown     = "doctor-xfrm-interface-unknown"
	codeDoctorBondUnavailable          = "doctor-bond-unavailable"
	codeDoctorBondUnknown              = "doctor-bond-unknown"
	codeDoctorIfaceMirrorUnavailable   = "doctor-iface-mirror-unavailable"
	codeDoctorIfaceMirrorUnknown       = "doctor-iface-mirror-unknown"
	codeDoctorIfaceNetlinkMonitorEmit  = "doctor-iface-netlink-monitor-emit"
	// codeDoctorIfaceNetlinkRead names a read of the kernel's interface state that failed while
	// Ze runs, or a subscription to its changes that ended.
	codeDoctorIfaceNetlinkRead = "doctor-iface-netlink-read"
	exampleDoctorJSON          = "ze doctor '|' json"
	exampleShowErrors          = "ze show errors"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeIfaceMacvlan,
		Title:       "Kernel macvlan support unavailable",
		Description: "The kernel cannot create a bridge-mode macvlan device (CONFIG_MACVLAN). ze's owned-device mechanism -- plugin-requested macvlan devices on a parent interface -- needs it; without CONFIG_MACVLAN those devices fail at apply. Enable CONFIG_MACVLAN or load the macvlan module. If the probe instead reports a permission failure, it lacked CAP_NET_ADMIN.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-iface-macvlan"},
	},
	{
		Code:  codeDoctorWireGuardUnavailable,
		Title: "WireGuard unavailable",
		Description: "The configuration uses a wireguard interface and the kernel does not provide the wireguard generic netlink family (CONFIG_WIREGUARD). " +
			"The probe asks the generic netlink controller for the family, which loads wireguard on a modular kernel and changes nothing. This is an ERROR: the daemon refuses to start, and a Docker host that runs " +
			"Ze's labs is refused on it too. Remedy: run a kernel built with CONFIG_WIREGUARD, such as Ze's own runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-wireguard-unavailable"},
		RelatedCodes: []string{codeDoctorWireGuardUnknown},
	},
	{
		Code:  codeDoctorWireGuardUnknown,
		Title: "WireGuard support could not be determined",
		Description: "The configuration uses a wireguard interface and the probe for the wireguard generic netlink family (CONFIG_WIREGUARD) gave no verdict, " +
			"usually because the process lacks a privilege the probe needs. This is a WARNING for the " +
			"daemon and a refusal for a Docker host that runs Ze's labs. The message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-wireguard-unknown"},
		RelatedCodes: []string{codeDoctorWireGuardUnavailable},
	},
	{
		Code:  codeDoctorXFRMInterfaceUnavailable,
		Title: "XFRM interface unavailable",
		Description: "The configuration uses an xfrm interface and the kernel does not provide the xfrm link kind (CONFIG_XFRM_INTERFACE). " +
			"The probe asks for an xfrm link with interface id 0 inside a throwaway network namespace, which the kernel refuses after finding the link kind; it needs CAP_SYS_ADMIN to create that namespace. This is an ERROR: the daemon refuses to start, and a Docker host that runs " +
			"Ze's labs is refused on it too. Remedy: run a kernel built with CONFIG_XFRM_INTERFACE, such as Ze's own runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-xfrm-interface-unavailable"},
		RelatedCodes: []string{codeDoctorXFRMInterfaceUnknown},
	},
	{
		Code:  codeDoctorXFRMInterfaceUnknown,
		Title: "XFRM interface support could not be determined",
		Description: "The configuration uses an xfrm interface and the probe for the xfrm link kind (CONFIG_XFRM_INTERFACE) gave no verdict, " +
			"usually because the process lacks a privilege the probe needs. This is a WARNING for the " +
			"daemon and a refusal for a Docker host that runs Ze's labs. The message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-xfrm-interface-unknown"},
		RelatedCodes: []string{codeDoctorXFRMInterfaceUnavailable},
	},
	{
		Code:  codeDoctorBondUnavailable,
		Title: "Bond interface unavailable",
		Description: "The configuration uses a bond interface and the kernel does not provide the bond link kind (CONFIG_BONDING). " +
			"The probe asks for a bond link with an invalid mode inside a throwaway network namespace, which the kernel refuses after finding the link kind; it needs CAP_SYS_ADMIN to create that namespace. This is an ERROR: the daemon refuses to start, and a Docker host that runs " +
			"Ze's labs is refused on it too. Remedy: run a kernel built with CONFIG_BONDING, such as Ze's own runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-bond-unavailable"},
		RelatedCodes: []string{codeDoctorBondUnknown},
	},
	{
		Code:  codeDoctorBondUnknown,
		Title: "Bond interface support could not be determined",
		Description: "The configuration uses a bond interface and the probe for the bond link kind (CONFIG_BONDING) gave no verdict, " +
			"usually because the process lacks a privilege the probe needs. This is a WARNING for the " +
			"daemon and a refusal for a Docker host that runs Ze's labs. The message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-bond-unknown"},
		RelatedCodes: []string{codeDoctorBondUnavailable},
	},
	{
		Code:  codeDoctorIfaceMirrorUnavailable,
		Title: "Interface traffic mirroring kernel support unavailable",
		Description: "An interface configures traffic mirroring on the kernel backend, and the kernel lacks tc mirred / clsact / matchall support (CONFIG_NET_ACT_MIRRED: act_mirred, sch_ingress, cls_matchall). " +
			"This is an ERROR: the daemon refuses to start. Remedy: load the required tc mirred modules or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-iface-mirror-unavailable"},
		RelatedCodes: []string{codeDoctorIfaceMirrorUnknown},
	},
	{
		Code:  codeDoctorIfaceMirrorUnknown,
		Title: "Interface traffic mirroring support could not be determined",
		Description: "An interface configures traffic mirroring on the kernel backend and the probe for CONFIG_NET_ACT_MIRRED gave no verdict because the kernel module and config sources could not be read. " +
			"This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-iface-mirror-unknown"},
		RelatedCodes: []string{codeDoctorIfaceMirrorUnavailable},
	},
	{
		Code:        codeDoctorIfaceNetlinkMonitorEmit,
		Title:       "Kernel interface monitor could not publish an EventBus notification",
		Description: "The netlink interface monitor failed to marshal or emit a link, address, or neighbor notification on the EventBus. Downstream subscribers (such as connected routes, OSPF, RSVP-TE, or BGP link tracking) may have missed the kernel interface change. Inspect interface state with `ze show interface` and daemon health with `ze show doctor`.",
		Examples:    []string{"ze show doctor", exampleShowErrors, "ze show interface", "ze show diagnostic " + codeDoctorIfaceNetlinkMonitorEmit},
	},
	{
		Code:  codeDoctorIfaceNetlinkRead,
		Title: "The kernel did not answer a read of its interface state",
		Description: "Ze reads the interfaces and addresses of the kernel over netlink while it runs, and one of these reads failed. The subject says which. " +
			"`address table`: the subscription to address changes closed. BGP and IPsec start a new one and read the table again, so a change is late and not lost. " +
			"`interfaces at the start`: Ze could not list the interfaces, so it asks the kernel for each one, or reads the address table again more often. No change is missed. " +
			"`removal of an address`: Ze could not ask which interface a removed address was on. It had never announced that address, so nothing is wrong. " +
			"`instance of an address`: Ze could not ask which network instance an address is in and used the last one it knew. A later link message moves the address when that was wrong. " +
			"One event needs no action. When it repeats, the kernel drops messages or refuses the requests: look for its messages with the command of the event, and raise net.core.rmem_max when the error is ENOBUFS (no buffer space available).",
		Examples:     []string{exampleShowErrors, "dmesg | grep -i netlink", "sysctl net.core.rmem_max", "ze show diagnostic " + codeDoctorIfaceNetlinkRead},
		RelatedCodes: []string{codeDoctorIfaceNetlinkMonitorEmit},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: ifacenetlink: doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceNetlinkMonitorEmit}); err != nil {
		panic("BUG: ifacenetlink: monitor-emit event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceNetlinkRead}); err != nil {
		panic("BUG: ifacenetlink: netlink-read event code registration refused: " + err.Error())
	}
}
