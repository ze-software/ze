// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/iface.

package iface

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorIfaceSelectorUnmatched = "doctor-iface-selector-unmatched"
	codeDoctorIfaceSelectorAmbiguous = "doctor-iface-selector-ambiguous"
	// CodeDoctorIfaceBackendClose is the doctor diagnostic code "doctor-iface-backend-close".
	CodeDoctorIfaceBackendClose = "doctor-iface-backend-close"
	// CodeDoctorIfaceOwnedDeviceCleanup is the doctor diagnostic code "doctor-iface-owned-device-cleanup".
	CodeDoctorIfaceOwnedDeviceCleanup = "doctor-iface-owned-device-cleanup"
	// CodeDoctorIfaceOwnedDeviceReconcile is the doctor diagnostic code "doctor-iface-owned-device-reconcile".
	CodeDoctorIfaceOwnedDeviceReconcile = "doctor-iface-owned-device-reconcile"
	// CodeDoctorIfaceStateUnread is the doctor diagnostic code "doctor-iface-state-unread".
	CodeDoctorIfaceStateUnread       = "doctor-iface-state-unread"
	codeDoctorIfaceStateUnread       = CodeDoctorIfaceStateUnread
	codeDoctorIfaceAddressAdd        = "doctor-iface-address-add"
	codeDoctorIfaceSysctlEmit        = "doctor-iface-sysctl-emit"
	codeDoctorIfaceVPPRestore        = "doctor-iface-vpp-restore"
	codeDoctorIfaceMonitor           = "doctor-iface-monitor"
	codeDoctorIfaceRollbackEmit      = "doctor-iface-rollback-emit"
	codeDoctorIfaceStaleRouteCleanup = "doctor-iface-stale-route-cleanup"
	codeDoctorIfaceNotGivenBack      = "doctor-iface-not-given-back"
	codeDoctorIfaceDefaultRoute      = "doctor-iface-default-route"
	codeDoctorIfaceSysctlProfile     = "doctor-iface-sysctl-profile"
	codeDoctorIfaceUndoStep          = "doctor-iface-undo-step"
	exampleDoctorJSON                = "ze doctor '|' json"
	exampleShowDoctor                = "ze show doctor"
	exampleShowWarnings              = "ze show warnings"
	exampleShowErrors                = "ze show errors"
	exampleShowInterface             = "ze show interface"
	reportKeyError                   = "error"
)

// The codes the check emits. internal/core/diagnostic/codes.go declares each
// one, so `ze show diagnostic <code>` answers. Each is its own declaration: one code
// is one fact, and a block of them reads as a second list of the code
// registry (./le arch enumeration check).

// codeIfaceMissing names a configured ethernet device sysfs does not hold.
const codeIfaceMissing = "doctor-iface-missing"

// codeIfaceDown names a configured ethernet device whose operstate is down.
const codeIfaceDown = "doctor-iface-down"

// codeIfaceMACOverrideByName names an entry that overrides a MAC on a device it
// reaches by name.
const codeIfaceMACOverrideByName = "doctor-iface-mac-override-by-name"

// codeDoctorIfaceBondDegraded names a configured bond whose operstate,
// min-links threshold, or 802.3ad member collecting/distributing state is degraded.
const codeDoctorIfaceBondDegraded = "doctor-iface-bond-degraded"

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeIfaceMissing,
		Title:       "Configured interface not found",
		Description: "An ethernet interface named in the config does not exist on the system.",
		Examples:    []string{exampleDoctorJSON},
	},
	{
		Code:        codeDoctorIfaceSelectorUnmatched,
		Title:       "Interface hardware selector matches no device",
		Description: "An ethernet interface binds to hardware by mac/match, and no device on this system carries that address. The binding stays deferred until one appears, so the interface is left unconfigured.",
		Examples:    []string{exampleDoctorJSON},
	},
	{
		Code:        codeDoctorIfaceSelectorAmbiguous,
		Title:       "Interface hardware selector matches several devices",
		Description: "An ethernet interface binds to hardware by mac/match, and more than one device carries that address. Nothing distinguishes them, so the config apply refuses rather than guessing which port the interface's addresses reach.",
		Examples:    []string{exampleDoctorJSON},
	},
	{
		Code:        codeIfaceMACOverrideByName,
		Title:       "Interface MAC override is bound by name",
		Description: "An ethernet interface overrides its hardware address with mac/address but reaches its device by name. The address is written to whichever device holds that name, so a kernel rename hands one NIC's address to another. Bind the entry with mac/match against the NIC's permanent address instead.",
		Examples:    []string{exampleDoctorJSON},
	},
	{
		Code:        codeIfaceDown,
		Title:       "Configured interface is down",
		Description: "An ethernet interface named in the config exists but its link is not up.",
		Examples:    []string{exampleDoctorJSON},
	},
	{
		Code:        CodeDoctorIfaceBackendClose,
		Title:       "Interface backend did not close cleanly",
		Description: "When the interface component stopped, closing its backend (the netlink sockets, or the connection to VPP) failed. The kernel or VPP keeps what was programmed; only the backend's own handles may not have been released. The next start opens a fresh backend. The event names the backend's answer; a repeat on every stop points at the backend itself, such as a VPP that no longer answers.",
		Examples:    []string{exampleShowDoctor, "ze show errors", "ze show diagnostic doctor-iface-backend-close"},
	},
	{
		Code:        CodeDoctorIfaceOwnedDeviceCleanup,
		Title:       "Owned interface devices of an ended plugin were not all deleted",
		Description: "A plugin that asked the interface component for owned bridges and links ended, or the interface component stopped, and the deletion of those devices failed for at least one of them. The devices carry the link alias ze:owned:<plugin>, so `ip -d link show` lists what remains. The next interface reconcile (any interface commit, or the plugin declaring its set again) deletes a marked device no registration names, and so does the next ze start; the finding clears when such a pass succeeds. The finding and the log line name the kernel's answer.",
		Examples:    []string{exampleShowDoctor, "ip -d link show", "ze show diagnostic doctor-iface-owned-device-cleanup"},
	},
	{
		Code:        CodeDoctorIfaceOwnedDeviceReconcile,
		Title:       "Owned interface devices do not match what their plugins asked for",
		Description: "A kernel step for a plugin-owned bridge or link failed and could not be undone. Either a bridge set a plugin declared was refused and the previous set could not be made again, so a bridge the plugin still counts on is missing or wrong, or a device created half-way could not be deleted, so it holds a name the plugin asked for. The finding names the plugin or the device and the kernel's answer. Restarting the plugin declares its set again, which reconciles it; a half-made device is deleted by name. The finding clears when an owned pass succeeds and the device is gone.",
		Examples:    []string{exampleShowDoctor, "ip -d link show", "ze show diagnostic doctor-iface-owned-device-reconcile"},
	},
	{
		Code:        codeDoctorIfaceStateUnread,
		Title:       "Interface state not read before its configuration was applied",
		Description: "Before it writes a link setting (MTU, admin state, bridge STP, bridge membership, VLAN QoS maps) or the keys and peers of a WireGuard device it did not just create, ze reads the device's current state and writes only what differs. For this interface the read failed, so ze wrote the configured values without knowing whether they were already in place. The warning names the interface (`<interface> wireguard` for a WireGuard read) and the backend's answer, which is the cause; on Linux a WireGuard read without CAP_NET_ADMIN is refused, as the write is. The apply itself reports any write that fails, so a configuration that applied is in place. Run `ze show interface | limit name <interface> | extensive` to read the device's state again; the warning clears when a later apply reads that interface's state, and at the next ze start. A backend that is not ready yet, or a device the read does not find by its name, raises no warning. The same warning, under `<interface> delegated address <address>`, says that ze could not read whether the address it took from a delegated prefix is still there, so it wrote the address again; it clears when ze reads that interface, or no longer holds the address. With dhcp-auto, a warning with no interface says that ze could not list the interfaces, so it started no DHCP client.",
		Examples:    []string{exampleShowDoctor, exampleShowWarnings, "ze show interface | limit name eth0 | extensive", "ze show diagnostic doctor-iface-state-unread"},
	},
	{
		Code:        codeDoctorIfaceAddressAdd,
		Title:       "Configured interface address could not be restored",
		Description: "Interface reconciliation could not install a configured address. This can happen while the backend is still connecting or when Linux drops a configured IPv6 address during an administrative down/up cycle. The event names the interface, address and backend error. Inspect the interface with `ze show interface | limit name <interface> | extensive`. Ze retries missing static IPv6 addresses while the device is up.",
		Examples:    []string{exampleShowDoctor, exampleShowErrors, "ze show interface | limit name eth0 | extensive", "ze show diagnostic " + codeDoctorIfaceAddressAdd},
	},
	{
		Code:        codeDoctorIfaceNotGivenBack,
		Title:       "Interface did not get back what it had before a commit",
		Description: "A commit was refused, or a confirmed commit ended without `commit accept`, and Ze could not give an interface back an address, a route or a setting that it had before the commit. The event names the interface, what is missing and the answer of the system. Run the command of the event to put it back.",
		Examples:    []string{exampleShowInterface, "ip address show", "ip route show table all", "ze show diagnostic " + codeDoctorIfaceNotGivenBack},
	},
	{
		Code:        codeDoctorIfaceUndoStep,
		Title:       "A step of the undo of a commit failed, and the previous config was applied over it",
		Description: "A commit was undone, and one step that puts interfaces back in their network instance failed. Ze then applied the whole previous interface config, and that succeeded, so nothing of that config is missing. The event holds the answer of the step that failed. Compare `ze show interface` with the config when an interface was changed by hand before the commit.",
		Examples:    []string{exampleShowErrors, exampleShowInterface, "ze show diagnostic " + codeDoctorIfaceUndoStep},
	},
	{
		Code:        codeDoctorIfaceMonitor,
		Title:       "Ze does not hear when a network card changes",
		Description: "A commit moved the interfaces between the Linux kernel and VPP, and Ze could not start to listen for changes of the network cards there. The interfaces of the commit are made and carry traffic. Ze does not hear when a card goes up or down, appears or goes, so VRRP does not give its address to the other router when its card fails, and routes stay on a card that is down. The finding holds the answer of the system. Restart Ze to try again. The finding clears when Ze listens.",
		Examples:    []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic " + codeDoctorIfaceMonitor},
	},
	{
		Code:        codeDoctorIfaceVPPRestore,
		Title:       "Interface config could not be applied after VPP connected",
		Description: "VPP connected, and applying the interface config that waited for it failed. After a VPP restart, the dataplane has lost every tunnel, VLAN unit, bridge, bond, loopback and address Ze had made, and holds none of these until an apply succeeds. After a commit made before VPP connected, the dataplane still runs the earlier interface config, although the commit reported success. When VPP kept its interfaces and only the Linux device of a dummy or a bond is missing, BGP and SSH cannot use the addresses of that interface, and the rest works. The finding says which of these happened and holds the answer of the step that failed. Correct the interface it names and commit again, which applies the whole interface config and not only the change. Ze also tries again when VPP reconnects. The finding clears when an apply succeeds.",
		Examples:    []string{exampleShowDoctor, exampleShowWarnings, exampleShowInterface, "ze show diagnostic " + codeDoctorIfaceVPPRestore},
	},
	{
		Code:        codeDoctorIfaceSysctlEmit,
		Title:       "Interface sysctl default could not be published to the sysctl plugin",
		Description: "The interface component failed to publish a per-interface sysctl setting or profile change on the EventBus. The sysctl plugin did not receive the tunable update, so the kernel setting on the named interface may remain at its previous value. Inspect active kernel tunables with `ze show sysctl` and reapply with `ze request reload`.",
		Examples:    []string{exampleShowDoctor, exampleShowErrors, "ze show sysctl", "ze show diagnostic " + codeDoctorIfaceSysctlEmit},
	},
	{
		Code:        codeDoctorIfaceDefaultRoute,
		Title:       "IPv6 default route through a discovered router could not be installed",
		Description: "An interface has route-priority and accept-ra 2, so Ze and not the kernel installs its IPv6 default routes. A router announced itself on that interface, and the write of the default route through it failed. The event names the interface, the router and the answer of the system. The interface has no default route through that router, and Ze tries again when the link comes up or the router is found again. Correct the cause, then run the command of the event: it makes the kernel forget the router, and Ze installs the route at the next router advertisement.",
		Examples:    []string{exampleShowDoctor, exampleShowErrors, "ip -6 route show table all default", "ze show diagnostic " + codeDoctorIfaceDefaultRoute},
	},
	{
		Code:        codeDoctorIfaceSysctlProfile,
		Title:       "Interface names a sysctl profile that does not exist",
		Description: "A unit of the interface names a sysctl-profile that is not built in and that no `sysctl profile` block defines, so Ze applies none of its settings. The other profiles and settings of the interface are applied. List the profiles that exist with `ze show sysctl profiles`, then correct the name or define the profile, and commit. The warning clears when each profile the interface names exists.",
		Examples:    []string{exampleShowDoctor, exampleShowWarnings, "ze show sysctl profiles", "ze show diagnostic " + codeDoctorIfaceSysctlProfile},
	},
	{
		Code:        codeDoctorIfaceRollbackEmit,
		Title:       "Interface rollback notification could not be published",
		Description: "After rolling back a failed interface configuration transaction, the interface component failed to emit the `interface:rollback` event on the EventBus. Downstream plugins that react to interface rollbacks did not receive the notification and may hold stale interface state. Inspect interface state with `ze show interface` and run `ze request reload` to resynchronize consumers.",
		Examples:    []string{exampleShowDoctor, exampleShowErrors, exampleShowInterface, "ze show diagnostic " + codeDoctorIfaceRollbackEmit},
	},
	{
		Code:        codeDoctorIfaceStaleRouteCleanup,
		Title:       "Stale kernel IPv6 default routes could not be listed for cleanup",
		Description: "Before suppressing kernel Router Advertisement default routes on an interface, ze attempted to list pre-existing `::/0` routes so they could be removed, and the backend lookup failed. Pre-existing kernel default routes may remain beside Ze-managed routes with different metrics. Inspect routes with `ip -6 route show default dev <interface>` and remove any stale kernel default route.",
		Examples:    []string{exampleShowDoctor, exampleShowErrors, exampleShowInterface, "ze show diagnostic " + codeDoctorIfaceStaleRouteCleanup},
	},
	{
		Code:        codeDoctorIfaceBondDegraded,
		Title:       "Bond interface is degraded",
		Description: "A configured bond interface is missing, its operational state is not up while members are configured, its active member count is below min-links, or an 802.3ad member is not collecting and distributing traffic with its LACP partner. Check partner LACP configuration and physical links with `ze show interface | limit type bond`.",
		Examples:    []string{exampleShowDoctor, "ze show interface | limit type bond", "ze show diagnostic " + codeDoctorIfaceBondDegraded},
	},
	{
		Code:        codeDoctorInstanceDevice,
		Title:       "Device of a network instance is missing or not as configured",
		Description: "Each named network instance is a Linux VRF device with the name and the table of the instance. The kernel does not hold that device, or holds one that is down, has another table or does not carry the mark of Ze, or its table has no unreachable default route, or a VRF device that Ze did not make has the table too, or a device of an instance that the running config no longer has is still there. The check runs in the daemon and changes nothing. A reload of a config that did not change does not repair a device that another program deleted: run the command of the finding. A finding that says Ze cannot read the devices is not an answer about them. A warning about the return to the earlier config says that a confirmed commit ended, or a refused reload was undone, while Ze could not read the devices or a device that Ze did not make was in the way: run the command of the warning, then make a commit that changes network or interface.",
		Examples:    []string{exampleShowDoctor, fixListVRF, "ze show diagnostic " + codeDoctorInstanceDevice},
	},
	{
		Code:        codeDoctorInstanceMember,
		Title:       "Interface is not in its network instance",
		Description: "The config puts an interface in a named network instance and the kernel has it elsewhere, or has an interface in an instance that the config does not put there, so its packets take the routes of the wrong instance. A warning that the interface is not in it yet is no fault: no such device exists now, because a network card is not in the machine or a PPPoE session is not up, and Ze puts it in the instance when it appears. A warning about a policy route names an interface in a VRF device that Ze did not make, where the policy acts only on packets that the table of that device has no route for.",
		Examples:    []string{exampleShowDoctor, exampleShowInterface, "ip -details link show", "ze show diagnostic " + codeDoctorInstanceMember},
	},
	{
		Code:        codeDoctorInstanceRules,
		Title:       "Routing rules do not fit the network instances",
		Description: "While a named network instance exists, the l3mdev rule is at priority 1000 and the rule of the local table at 1001, for IPv4 and for IPv6. The finding names a rule that is missing, a local rule that is still at 0, or a rule of another program before 1001, which can take a packet that is for this router. For a VRF device that Ze did not make, an information finding lists the rules that act only when the table of that device has no route.",
		Examples:    []string{exampleShowDoctor, "ip rule show", "ip -6 rule show", "ze show diagnostic " + codeDoctorInstanceRules},
	},
	{
		Code:        codeDoctorInstanceSockets,
		Title:       "Sockets of the default network instance receive packets of the others",
		Description: "While a named network instance exists, Ze holds net.ipv4.raw_l3mdev_accept, net.ipv4.tcp_l3mdev_accept and net.ipv4.udp_l3mdev_accept at 0, so a socket bound to no device gets the packets of the default instance only. Each covers IPv4 and IPv6. The kernel holds another value for one of them, which another program wrote. Write 0 again with the command of the finding, and find the program that changed it.",
		Examples:    []string{exampleShowDoctor, "sysctl net.ipv4.tcp_l3mdev_accept", "ze show diagnostic " + codeDoctorInstanceSockets},
	},
}

// registerDoctorCodes registers this package's doctor diagnostic codes.
func registerDoctorCodes() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: iface: doctor code registration refused: " + err.Error())
		}
	}
}
