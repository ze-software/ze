// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/iface/vpp.

package ifacevpp

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorVPPLCPNetns          = "doctor-vpp-lcp-netns"
	codeDoctorVPPLCPPlugin         = "doctor-vpp-lcp-plugin"
	codeDoctorVPPWireguard         = "doctor-vpp-wireguard" //nolint:gosec // G101: a doctor code name; the credential pattern matched "PW" in VPPWireguard
	codeDoctorVPPLACP              = "doctor-vpp-lacp"
	codeDoctorVPPMonitorEmit       = "doctor-vpp-monitor-emit"
	codeDoctorVPPIdentity          = "doctor-vpp-process-unidentified"
	codeDoctorVPPLCPPair           = "doctor-vpp-lcp-pair"
	codeDoctorVPPHostRoutes        = "doctor-vpp-host-routes"
	codeDoctorIfaceVPPNameMapEmpty = "doctor-iface-vpp-name-map-empty"
	codeDoctorIfaceVPPDADInactive  = "doctor-iface-vpp-dad-inactive"
	exampleShowDoctor              = fixVPPDAD
	exampleShowInterface           = "ze show interface"
	exampleDoctorJSON              = "ze doctor '|' json"

	// fixShowLCPNetns is the command that prints the long explanation of
	// codeDoctorVPPLCPNetns: every lcp-netns finding names it as its fix.
	fixShowLCPNetns = "ze show diagnostic " + codeDoctorVPPLCPNetns

	// fixShowLCPPair is the same for codeDoctorVPPLCPPair, where no one command
	// clears the finding.
	fixShowLCPPair = "ze show diagnostic " + codeDoctorVPPLCPPair
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorVPPLCPNetns,
		Title: "LCP netns will not carry the TAPs ze needs",
		Description: "The Linux Control Plane TAPs of VPP are not in the network namespace ze runs in, or ze cannot tell. ze binds BGP in its own namespace only, so BGP cannot bind on their addresses. " +
			"When vpp.lcp.netns holds a name, VPP opens /var/run/netns/<name> for the TAPs. The names host and root are no exception: netns=host asks for a namespace literally called host. When that namespace is absent from this host, LCP pair creation fails at apply with a raw VPP error. A probe that cannot answer is reported as a probe failure and never as absence. A name of the namespace ze runs in is not reported. `ze doctor config <file>` compares the name with the namespace of its own process, so run it where ze will run. " +
			"Remedy: leave vpp.lcp.netns empty, which is the default and keeps the TAPs in VPP's own namespace, or run ze in the namespace the leaf names so BGP binds where the TAPs are. " +
			"When the leaf is empty, the running daemon reports a TAP that VPP holds in another namespace. Something else gave VPP that namespace: `default netns` in a startup.conf ze does not write, `lcp default netns` in the file `vpp startup-cli-file` names, or a pair made by hand. Remedy: remove that line and restart VPP, or run ze in the namespace the finding names.",
		Examples: []string{exampleDoctorJSON, fixShowLCPNetns},
	},
	{
		Code:        codeDoctorVPPLCPPlugin,
		Title:       "VPP linux_cp plugin not loaded",
		Description: "vpp.lcp is enabled, so ze writes a startup.conf that enables linux_cp_plugin.so, but the running VPP does not report the linux_cp binary APIs in its live API message table. The linux_cp API is therefore unavailable, and no interface gets a Linux device. A port, a VLAN or a tunnel forwards without it, but nothing on this host can bind its addresses, BGP and ssh included. A dummy or a bond fails the config apply at the binapi layer, with a raw VPP error that names the failing message rather than the missing plugin. Remedy: run Ze's bundled VPP 26.06 (which ships linux_cp_plugin.so and linux_nl_plugin.so), or disable vpp.lcp. When the API socket cannot be reached, this is reported as a WARNING instead, because an unavailable socket is not evidence about which plugins VPP loaded.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-vpp-lcp-plugin"},
	},
	{
		Code:  codeDoctorVPPLCPPair,
		Title: "A VPP interface has no Linux device, or one ze cannot use as it should",
		Description: "The interface forwards in VPP. Without a Linux device in the network namespace ze runs in, nothing on this host can bind its addresses: a BGP neighbor cannot connect to them, and ssh does not listen on them. ze tries again at each commit and each time it connects to VPP, and the finding goes when the device is there. " +
			"The finding names the reason. A name VPP cannot give a Linux device: the device has the name of the interface in the configuration, and that of a VLAN is the name of its parent, a dot and the VLAN id. VPP takes 1 to 15 characters, each a letter, a digit or one of - _ % @ : and a dot. Give the interface a shorter name, for an Ethernet port with `os-name` for its device. ze reads this fault from the configuration, so `ze doctor config <file>` shows it before an upgrade, and it is an error when a BGP neighbor has its local address on the interface. " +
			"A network namespace that ze cannot open: create it with `ip netns add <name>`, or leave vpp.lcp.netns empty. " +
			"A Linux device already has the name: give the interface another name in the configuration, for an Ethernet port with `os-name` for its device, or remove the Linux device when nothing uses it. ze never touches that device. " +
			"A device that is not where VPP reports it: ze and VPP each have a namespace of that name, so run both in one: remove PrivateNetwork= and NetworkNamespacePath= from the systemd unit of VPP. " +
			"A kernel setting that could not be written: ze removes the device of a port, a VLAN or a tunnel, because it could learn an address or a route from a router advertisement. The device of a dummy or a bond stays, and can learn them. Make /proc/sys writable for ze. " +
			"Any other reason is the answer of VPP.",
		Examples: []string{exampleDoctorJSON, fixShowLCPPair},
	},
	{
		Code:  codeDoctorVPPHostRoutes,
		Title: "Linux has no route through VPP to a BGP neighbor",
		Description: "Linux sends the packets of BGP. It knows the prefix of each address on the Linux devices of VPP's interfaces, so it reaches a neighbor on such a prefix. A neighbor further away, such as the loopback address of an iBGP peer, needs a route, and with no `fib` block ze gives its routes to VPP only. Linux then uses its default route, such as the one of the management port, and the session does not come up. " +
			"Remedy: write both blocks, `set fib vpp` and `set fib kernel`, and commit. ze then gives Linux the routes it selects too. A `fib kernel` block alone is refused on VPP. " +
			"The finding reads the configuration only: it does not see an address from DHCP or a route typed by hand in Linux.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic " + codeDoctorVPPHostRoutes},
	},
	{
		Code:        codeVPPUnreachable,
		Title:       "VPP socket unreachable",
		Description: "The VPP API socket could not be reached. VPP may not be running.",
		Examples:    []string{exampleDoctorJSON},
	},
	{
		Code:        codeVPPVersion,
		Title:       "VPP version check failed or unsupported",
		Description: "Ze queried VPP's version over the configured VPP binary API socket (show_version) and either could not reach VPP or found a version outside Ze's supported VPP release (26.06). Remedy: run Ze's bundled VPP 26.06, verify `vpp.api-socket` points at Ze's VPP, or inspect `ze show doctor`.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + codeVPPVersion},
		HostVerdict: true,
	},
	{
		Code:        codeDoctorVPPWireguard,
		Title:       "VPP wireguard plugin not enabled",
		Description: "A wireguard interface is configured under the vpp backend, but the VPP wireguard plugin is not enabled (vpp.plugins.wireguard) or not loaded in the running VPP. VPP cannot program wireguard tunnels without it, so the interface will fail at apply.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-vpp-wireguard"},
	},
	{
		Code:        codeDoctorVPPLACP,
		Title:       "VPP lacp plugin not enabled",
		Description: "An 802.3ad bond interface is configured under the vpp backend, but the VPP LACP plugin is not enabled (vpp.plugins.lacp). VPP leaves lacp_plugin.so disabled unless vpp.plugins.lacp is true, so 802.3ad bonds cannot be programmed without it. Static bond modes do not require lacp_plugin.so.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-vpp-lacp"},
	},
	{
		Code:        codeDoctorVPPMonitorEmit,
		Title:       "VPP interface monitor could not publish an EventBus notification",
		Description: "The VPP interface monitor failed to marshal or emit a link or address notification on the EventBus. Downstream subscribers (such as connected routes, OSPF, or BGP link tracking) may have missed the VPP interface state change. Inspect interface state with `ze show interface` and VPP readiness with `ze show doctor`.",
		Examples:    []string{exampleShowDoctor, "ze show errors", exampleShowInterface, "ze show diagnostic " + codeDoctorVPPMonitorEmit},
	},
	{
		Code:        codeDoctorVPPIdentity,
		Title:       "Ze cannot tell which VPP process it is connected to",
		Description: "Ze connected to VPP and could not identify the process at the other end, so after the next reconnect it cannot tell whether VPP restarted. It then applies the whole interface config again, as after a restart. No interface is lost by it, and the interfaces work now. The event holds the reason. Look at the state of VPP with `ze show doctor`.",
		Examples:    []string{exampleShowDoctor, "ze show errors", "ze show diagnostic " + codeDoctorVPPIdentity},
	},
	{
		Code:        codeDoctorIfaceVPPNameMapEmpty,
		Title:       "VPP interface name map is empty or failed to populate",
		Description: "The VPP interface backend connected to VPP, but reading VPP's interface table (sw_interface_dump) failed or returned no mapped interfaces. Subsequent interface lookups and reconciliations cannot resolve VPP interface indices until the name map populates. Inspect VPP interface state with `ze show interface` or restart the interface plugin.",
		Examples:    []string{exampleShowDoctor, exampleShowInterface, "ze show diagnostic " + codeDoctorIfaceVPPNameMapEmpty},
	},
	{
		Code:        codeDoctorIfaceVPPDADInactive,
		Title:       "VPP IPv6 Duplicate Address Detection monitoring is inactive",
		Description: "The VPP interface backend is connected and monitoring VPP, but VPP core ip6_dad event setup failed or IPv6 DAD monitoring is inactive. Duplicate IPv6 address conflicts (RFC 4862 Section 5.4) cannot be observed or removed automatically while DAD monitoring is inactive. Inspect VPP interfaces or restart the interface plugin.",
		Examples:    []string{exampleShowDoctor, exampleShowInterface, "ze show diagnostic " + codeDoctorIfaceVPPDADInactive},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: ifacevpp: doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorVPPMonitorEmit}); err != nil {
		panic("BUG: ifacevpp: monitor-emit event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorVPPIdentity}); err != nil {
		panic("BUG: ifacevpp: process-unidentified event code registration refused: " + err.Error())
	}
}
