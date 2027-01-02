# VPP Data Plane

**Release:** the first release supports two data planes, the Linux kernel and
VPP. Every standard build of Ze has the VPP code this page describes. Only a
custom build without the `ze_vpp` tag leaves it out.
<!-- source: feature-gates.txt -- ze_vpp -->

**Status:** the VPP component manages the VPP process lifecycle (startup,
crash recovery, DPDK NIC binding, GoVPP connection), the `fib-vpp` plugin
programs routes from ze's system RIB directly into VPP's FIB via the
GoVPP binary API, and the stats segment is polled for selectable stat groups
(`interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, `memory`, and
opt-in `workers`) exported to Prometheus and reported by `show vpp`.
<!-- source: internal/component/vpp/vpp.go -- VPPManager lifecycle -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- processEvent installs, updates, withdraws -->
<!-- source: internal/component/vpp/telemetry.go -- statGroupRegistry, statsPoller.poll -->
<!-- source: internal/component/vpp/show_status.go -- handleShowVPP -->

The FIB plugin also programs MPLS label stacks on IP routes. The VPP-native
interface backend is registered as `vpp`. The
[SRv6 path](https://github.com/ze-software/ze/blob/main/docs/architecture/fib/fib-depth-4-srv6.md#vpp-backend) creates a
single-Service-SID encapsulation policy before installing prefix steering.
<!-- source: internal/plugins/fib/vpp/register.go -- runFibVPPPlugin backend construction -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- processEvent, processMPLSChange -->
<!-- source: internal/plugins/fib/vpp/mpls.go -- addMPLSRoute, delMPLSRoute -->
<!-- source: internal/plugins/iface/vpp/register.go -- iface.RegisterBackend -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- acquirePolicy, addSRv6Steer -->

[Features by data plane](../dataplane-features/index.md) lists each forwarding feature
and says whether it works on the Linux kernel, on VPP, or on both.

## Why VPP is in Ze

Ze is a router. Its routing protocols and static routes produce forwarding
decisions; something else has to carry the packets. The default answer on Linux is the kernel route
table, programmed via netlink by the `fib-kernel` plugin. That works,
but it puts every packet through the kernel's software forwarding path,
which tops out at a few Mpps on commodity hardware and starts dropping
under bursty load.

VPP (the FD.io Vector Packet Processor) is a user-space software router
built on DPDK. It takes the NICs away from the kernel, batches packets
into vectors, and walks each vector through a graph of forwarding nodes
with hot caches. On the same hardware where the kernel loses packets,
VPP forwards at line rate: roughly 35 Mpps on a 4-core Xeon D-1518, with
numbers like 18 Mpps per thread for MPLS and around 14 Mpps per thread
for VXLAN. IPng Networks has run this stack in production on AS8298 for
several years.
<!-- source: docs/research/vpp-deployment-reference.md -- IPng production performance table -->

Adding VPP to ze is not about replacing BGP. It gives ze a
forwarding-plane answer for IXP route servers, production edge routers,
and gokrazy appliances on small Intel-based hardware such as a mini PC. The
control plane stays in ze (BGP, RIB, config, CLI, web UI).
The forwarding plane becomes VPP. The two talk through a small, typed
interface (GoVPP over a Unix socket).
<!-- source: internal/component/vpp/conn.go -- Connect -->

## How the two halves fit together

```
┌──────────────────────────────────────────────────────────┐
│                          ze                              │
│                                                          │
│   BGP reactor ──▶ protocol RIB ──▶ sysRIB                │
│                                     │                    │
│                              ┌──────┴──────┐             │
│                              │             │             │
│                         fib-kernel     fib-vpp           │
│                         (netlink)      (GoVPP)           │
│                              │             │             │
│                              ▼             ▼             │
│                       Linux FIB       VPP FIB            │
│                        (local)        (transit)          │
│                                                          │
│   vpp component: starts VPP, binds NICs, watches health  │
└──────────────────────────────────────────────────────────┘
```

Ze has two FIB writers, and each one runs only when it is loaded. With
no `fib` block, Ze loads the one writer for the data plane that
`interface backend` selects: `fib-vpp` on a VPP deployment, and
`fib-kernel` is then not loaded. To run both, write both `fib kernel`
and `fib vpp` blocks. A `fib kernel` block with no `fib vpp` block is
refused under `interface backend vpp`, with `set fib vpp` as the fix,
because VPP's FIB would otherwise receive no routes. `fib-kernel` then
programs the Linux route table for local services (SSH, the web UI, BGP
TCP sessions), and `fib-vpp` pushes the same best routes into VPP's FIB
via the GoVPP binary API, so transit packets are forwarded by VPP at
DPDK speed. Each loaded writer subscribes to the
`(system-rib, best-change)` event on the EventBus and reacts
independently. A `sysctl` block is accepted under `interface backend
vpp` as well and its keys are applied to the Linux kernel whatever the
data plane, so a setting about kernel behavior works the same on a VPP
box, while a key about packet forwarding, such as `rp_filter`, acts
only on the packets that reach Linux, not on the packets VPP forwards.
<!-- source: internal/component/plugin/server/startup_autoload.go -- appendDataPlaneWriterWithReason -->
<!-- source: internal/component/plugin/registry/dataplane_writer.go -- JudgeDataPlaneWriter -->
<!-- source: internal/plugins/fib/vpp/register.go -- Dependencies: ["rib", "vpp"] -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- Subscribe to BestChangeBatch -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- parallel backend for the kernel -->

BGP sessions themselves still use Linux sockets. With VPP's Linux Control
Plane (LCP) plugin, Ze gives the ports, VLANs and tunnels of VPP a Linux device
that holds their addresses ([Linux devices of VPP
interfaces](#linux-devices-of-vpp-interfaces)). Ze's BGP reactor `bind()`s and
`connect()`s there exactly as it does on a kernel NIC. VPP is invisible to the BGP
code path.

BGP binds in the network namespace the ze process runs in, so the TAPs
must be in that namespace. `vpp.lcp.netns` is empty by default: ze names
no namespace, and VPP creates the TAPs in its own. A VPP that ze starts
runs in ze's namespace, so BGP can bind on the TAP addresses.

When `vpp.lcp.netns` holds a name, VPP creates the TAPs in the namespace
`/var/run/netns/<name>`, which must exist. BGP can then bind on them only
when ze itself runs in that namespace. The names `host` and `root` have no
special meaning: `host` asks VPP for a namespace literally called `host`,
which normally does not exist.

`ze doctor` reports `doctor-vpp-lcp-netns` when `vpp.lcp.netns` names a
namespace ze does not run in, or one ze cannot compare with its own. `host`
and `root` get one warning of their own, with or without a BGP stanza,
because creating the pair is what fails. On Linux the check also reports a
namespace that is absent, separately from a probe that could not answer.
`ze doctor config <file>` compares the name with the namespace the command
runs in, so run it where ze will run.

An empty leaf does not prove where the TAPs are, because a file that VPP
reads at its start can give VPP a default namespace: `default netns` in a
`startup.conf` ze does not write, or `lcp default netns` in the file that
`vpp startup-cli-file` names. The running daemon therefore asks VPP. When
VPP holds TAPs in a namespace ze does not run in, one warning names each TAP
and its namespace, or says that ze cannot tell. Run
`ze show diagnostic doctor-vpp-lcp-netns` for the detail.
<!-- source: internal/plugins/iface/vpp/lcp_netns.go -- compareNetns -->
<!-- source: internal/plugins/iface/vpp/doctor_lcp_netns.go -- checkVPPLCPNetnsObserved -->
<!-- test: internal/plugins/iface/vpp/doctor_lcp_netns_test.go TestDoctorLCPNetnsObserved -->

The accepted character set for the leaf is what VPP can carry through: printable,
no whitespace, no path separator, under 256 characters. VPP's own parser reads the
leaf with `unformat(line_input, "netns %s", &ns)`, and `%s` ends at a space, tab,
newline, or carriage return rather than refusing the input. So `netns my ns` would
reach VPP as `my`, VPP would build `/var/run/netns/my`, that namespace would not
exist, and LCP pair creation would fail at apply on a config ze had accepted.
Config verify refuses the value instead.
<!-- source: internal/component/vpp/config.go -- ValidateLCPNetns -->

A second check covers the plugin rather than the namespace. Enabling `vpp.lcp`
makes ze write a `startup.conf` that loads `tap_plugin.so`, `linux_cp_plugin.so`,
and `linux_nl_plugin.so`. On a VPP built
without it, no interface gets a Linux device. A port, a VLAN or a tunnel still
forwards, but BGP cannot use its addresses. A dummy or a bond fails the WHOLE
apply at the binary-API layer, with a raw VPP error that names the failing message
rather than the missing plugin. `ze doctor` reports `doctor-vpp-lcp-plugin` first. The probe
connects to the RUNNING VPP over its binary API socket (`probeVPPLCPPluginAPI`)
and queries its live message table via `channel.CheckCompatiblity` for
`linux_cp` messages without invoking `vppctl`, rather than scanning the
filesystem: what matters is what the loaded VPP serves, not whether a copy
exists on disk. An absent `enabled` leaf reads as on, matching the YANG
default.

Severity follows what the probe proved. A `*api.CompatibilityError` answer
proving VPP loaded without `linux_cp` is an ERROR, and `ze doctor` reports the
host as not ready. Any socket or connection failure degrades to a WARNING and
never claims the plugin is missing, because an unreachable or wedged VPP yields
no evidence about which plugins VPP loaded.
<!-- source: internal/plugins/iface/vpp/doctor.go -- checkVPPLCPPlugin, lcpEnabled, lcpPluginSO, probeVPPLCPPluginAPI -->
<!-- source: internal/plugins/iface/vpp/register_doctor_codes.go -- doctor-vpp-lcp-plugin -->
<!-- test: internal/plugins/iface/vpp/doctor_test.go TestLCPPluginCheckReadsAPITable -->

<!-- source: internal/component/vpp/yang/ze-vpp-conf.yang -- lcp container netns, empty default -->
<!-- source: internal/core/network/network.go -- RealListenerFactory.Listen binds via net.ListenConfig, no netns awareness -->
<!-- source: internal/component/vpp/startupconf.go -- linux-cp section: b.kv("default netns", s.LCP.Netns) -->
<!-- source: internal/plugins/iface/vpp/doctor.go -- checkVPPLCPNetns, lcpNetnsIsRootMarker (host, root) -->

### Linux devices of VPP interfaces

With `interface backend vpp` and `vpp lcp enabled`, which is the default, Ze asks
VPP for a Linux device for each enabled interface of the configuration in this
table. `ip address` then shows the device with the addresses of the interface.

| Interface | Name of its Linux device |
|-----------|--------------------------|
| Ethernet port | the name of the interface in the configuration, also when `os-name` selects the port |
| VLAN | the name of its parent, a dot and the VLAN id, such as `wan0.100` |
| Tunnel, WireGuard | the name of the interface |
| Dummy, bond | the name of the interface |

BGP over GRE, IPIP, VXLAN, and WireGuard tunnels comes up on VPP v26.06 with TTL 1,
proven by `bgp-over-tunnel` in `./le test deployment vpp-iface`.
<!-- source: internal/le/test/deployment/vppifacebgptunnel.go -- proveOverTunnel -->

BGP needs nothing else for a neighbor on the subnet of the port:

```ze
vpp { enabled true; }
interface {
  backend vpp;
  ethernet wan0 {
    unit default { ipv4 { address [ 192.0.2.1/30 ]; } }
  }
}
bgp {
  filter {
    import { final accept; }
    export { final accept; }
  }
  router-id 192.0.2.1;
  session { asn { local 65000; } }
  peer transit {
    connection {
      local { ip 192.0.2.1; }
      remote { ip 192.0.2.2; }
    }
    session {
      asn { remote 65001; }
      family { ipv4/unicast { prefix { maximum 10000; } } }
    }
  }
}
```

SSH, the web interface and every other service that listens on all addresses are
reachable through these devices too, as through a Linux port. Restrict them with
their logins and source lists.

Control-plane protocols that bind Linux sockets directly -- OSPFv2, OSPFv3,
IS-IS, LDP, IPv6 Router Advertisement, and DHCPv6 -- resolve their configured
interfaces through `iface.ResolveLinuxControl`. On VPP, that binds the settled
`placeOwn` LCP TAP device in Ze's network namespace; when no LCP pair exists in
Ze's namespace, the protocol refuses cleanly with a fix naming
`set vpp lcp enabled true` and `ze show doctor` rather than binding an unrelated
Linux device.
<!-- source: internal/component/iface/resolve_kernel.go -- ResolveLinuxControl -->
<!-- source: internal/plugins/ospf/transport/backend_linux.go -- resolveOSPFInterface -->
<!-- source: internal/plugins/ospf/v3/transport/backend_linux.go -- resolveOSPFv3Interface -->
<!-- source: internal/plugins/isis/transport/backend_linux.go -- resolveInterface -->
<!-- source: internal/plugins/ldp/register.go -- resolveDiscoveryInterface -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- resolveRAInterface -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v6_linux.go -- v6Worker.openOnce -->

Kernel-only dataplane features -- including `traffic usage`, which registers
kernel-only `DataPlaneFeatures` -- are refused at commit, reload, and
`ze config validate` while `interface backend vpp` is selected, and fail closed
at runtime when a non-kernel backend is active.
<!-- source: internal/plugins/trafficusage/register.go -- trafficUsageDataPlaneInUse -->
<!-- source: internal/plugins/trafficusage/monitor.go -- resolveBinding -->

With `firewall backend vpp`, a chain on `forward` also filters the packets for the
router itself, because VPP has [one chain for everything that
arrives](../firewall/index.md#chains-on-vpp). If the chain drops by default, it blocks BGP and
SSH to the router until it accepts them. VPP keeps no connection state, so the chain
also needs a term for the answers to the BGP sessions the router opens. This chain
accepts BGP and SSH only, so add terms for the traffic the router forwards:

```ze
vpp { enabled true; }
interface { backend vpp; }
firewall {
  backend vpp;
  table wan {
    family inet;
    chain forward {
      type filter;
      hook forward;
      priority 0;
      policy drop;
      term bgp-in {
        when { source-address 192.0.2.2/32; protocol tcp; destination-port 179; }
        then { accept; }
      }
      term bgp-answers {
        when { source-address 192.0.2.2/32; protocol tcp; source-port 179; }
        then { accept; }
      }
      term ssh-in {
        when { source-address 198.51.100.0/24; protocol tcp; destination-port 22; }
        then { accept; }
      }
    }
  }
}
```
<!-- source: internal/plugins/firewall/vpp/verify.go -- refuseHiddenChains, verifyNetworkInstanceTerm -->
<!-- source: internal/plugins/firewall/vpp/instance_acl.go -- expandChainACLTargets, aclInstanceTag -->

To filter individual network instances separately under `firewall backend vpp`,
match `input-network-instance` on arriving hooks (`ingress`, `prerouting`,
`input`, or `forward`) and `output-network-instance` on leaving hooks (`output`,
`postrouting`, or `egress`). Ze compiles each instance's terms into a stateless
per-instance ACL (`ACL_ACTION_API_PERMIT`/`ACL_ACTION_API_DENY` only) and binds
it solely to that instance's member interfaces (or unassigned `default`
interfaces), allowing one filter chain per direction in each network instance.
`connection-state`, `ct zone`, and all `system conntrack` settings (`ze:backend
"kernel"`) remain refused on VPP.

**Some interfaces get no Linux device.** A port, a VLAN or a tunnel without one
still forwards, but BGP and SSH cannot use its addresses. Ze tries again at each
commit and each time it connects to VPP.

| Reason | What to do |
|--------|------------|
| The interface is a member of a bond or the destination of a mirror | Nothing. It holds no address |
| It is a VLAN and `vpp lcp auto-subint` is `false` | Set it to `true` |
| The name has more than 15 characters, or one that is not a letter, a digit or one of `-_%@:.` | Give the interface a shorter name, and select an Ethernet port with `os-name` |
| Linux already has a device with that name, such as a `dummy0` of its own | Rename the interface in the configuration, or remove a Linux device that nothing uses |
| Its parent has none | Correct the parent |
| The namespace of `vpp lcp netns` does not open | `ip netns add <name>`, or remove the leaf |
| VPP runs in another network namespace than Ze and names none | Run both in one: remove `PrivateNetwork=` and `NetworkNamespacePath=` from the systemd unit of VPP |
| VPP does not load `linux_cp_plugin.so` | Use a VPP that has the plugin |
| VPP reports the device in a namespace where Ze does not find it, because VPP has its own file system with a namespace of the same name | Run both in one network namespace |
| Ze cannot turn off `accept_ra` and `autoconf` on the device, so Linux could learn an address or a route there | Make `/proc/sys` writable for Ze |
| VPP refuses the device for another reason | Correct what the finding says |

`ze show doctor` names the interface and the reason under `doctor-vpp-lcp-pair`,
and a missing plugin or another namespace under `doctor-vpp-lcp-plugin` or
`doctor-vpp-lcp-netns`.

In three cases the commit fails:

- The name of a dummy or a bond is too long, or VPP refuses its device.
- The commit adds a VLAN to a port that has its Linux device, and Linux already has a
  device with the name of the VLAN. VPP would take that device.
- VPP does not answer.
<!-- source: internal/plugins/iface/vpp/host_side.go -- EnsureHostSide, settleNewPair -->
<!-- source: internal/component/iface/host_side_settings.go -- writeHostSideLeaf -->
<!-- source: internal/plugins/iface/vpp/lcp.go -- checkHostName -->
<!-- source: internal/plugins/iface/vpp/doctor_lcp_pair.go -- checkVPPLCPPairs -->
<!-- source: internal/plugins/iface/vpp/doctor_lcp_config.go -- checkVPPLCPNames -->
<!-- test: internal/plugins/iface/vpp/register_test.go TestLCPNameLimit, TestDoctorLCPPairNamesTheReason -->

Linux takes no address and no route from an IPv6 router advertisement on these
interfaces. VPP v26.06 keeps the advertisements that a port receives. Ze also turns
off `accept_ra` and `autoconf` on each device that it asked for, in case one arrives.
<!-- source: internal/component/iface/host_side_settings.go -- hostSideSettings.write -->

### IPv6 Duplicate Address Detection and DHCPv6

When the VPP interface monitor starts (`StartMonitor`), Ze enables VPP v26.06's
built-in core IPv6 Duplicate Address Detection API (`ip6_dad` v1.0.0, requiring
no additional VPP plugin) with RFC 4862 defaults (1 transmit, 1.0 s retransmit
delay) and subscribes to `ip6_dad_event` notifications. Newly installed unicast
IPv6 addresses are pre-marked tentative until VPP reports `PREFERRED` or
`DUPLICATE`. On conflict, Ze marks the address `DADFailed`, logs an error, and
removes the duplicate address from VPP (RFC 4862 Section 5.4.5) on a dedicated
monitor worker so VPP does not leave a conflicting address configured. On a `dummy`
interface and on the address of a `bridge`, both loopbacks in VPP, Ze ignores a
reported conflict and keeps the address: a loopback needs no detection, and the
Linux device of one echoes the probes that VPP sends. While DAD
monitoring is inactive or if VPP refuses `ip6_dad` setup, `DADReported` remains
false so the DHCPv6 client never treats unverified addresses as unique, and
while VPP is connected and monitoring, `ze show doctor` warns under
`doctor-iface-vpp-dad-inactive` (`iface-vpp-dad`, fix
`ze request plugin restart interface`), staying silent while `ip6_dad` is active
or while VPP is stopped or unreachable.

DHCPv6 (`ipv6 { dhcpv6 { enabled true; } }`) is accepted on VPP-capable
interface kinds (`ethernet`, `bond`, `dummy`, `bridge`, `wireguard`, `vxlan`,
`cross-connect` ports, and VLAN units) while kernel-only interface kinds
(`pppoe-client`, `veth`, `xfrm`, `sit`/`ip6tnl` tunnels) and IPv4 DHCP remain
kernel-only (`cross-connect` on VPP uses dedicated internal `pipe` pairs per
port and `vlan-id` unit, supports `bridge` attachment for ports on distinct
cross-connects, and promotes unbridged ports/VLANs to private BVIs when host
LCP mirroring is active).
The DHCPv6 client binds its UDP socket on the settled LCP TAP returned by
`iface.ResolveLinuxControl`, registers live leases with `iface.RegisterLeasedAddresses`
so commits spare zero-lifetime VPP leases, refreshes existing leases idempotently
on VPP, and sends an RFC 9915 Decline when VPP reports a duplicate address.
<!-- source: internal/plugins/iface/vpp/dad.go -- dadTracker, startDAD, handleDADEvent, runDuplicateRemoval, isLoopbackInterfaceLocked -->
<!-- source: internal/plugins/iface/vpp/doctor_runtime.go -- checkIfaceVPPDAD -->
<!-- source: internal/plugins/iface/vpp/register_doctor_codes.go -- codeDoctorIfaceVPPDADInactive -->
<!-- source: internal/plugins/iface/vpp/monitor.go -- startMonitor, stop -->
<!-- source: internal/plugins/iface/vpp/query.go -- fillAddresses -->
<!-- source: internal/plugins/iface/vpp/ifacevpp.go -- AddAddress, ReplaceAddressWithLifetime, RemoveAddress -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v6_linux.go -- v6Worker.openOnce -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- container dhcpv6 -->

**Before an upgrade,** run two checks on the router:

1. `ze doctor config <file>`, in the network namespace where Ze will run. It reports
   each name that VPP refuses. That is an error when a BGP neighbor has its local
   address on the interface, and a warning otherwise.
2. `ip link show <name>`, for the name of each interface in the table. When Linux
   shows a device, the name is in use.

Then look at two settings:

- SSH, the web interface and the other services become reachable through the ports of
  VPP. Set their source lists first.
- With no `vpp lcp netns` in the configuration, the Linux devices of dummies and bonds
  move from the namespace `dataplane` to the one VPP runs in, unless a startup file of
  VPP names another. To keep them in `dataplane`, write `netns dataplane`. BGP then
  binds on them only when Ze runs there.

**After the upgrade,** VPP must start again once. It keeps the place of Ze's routes
behind those of Linux until then, and the Linux devices stay where they are. Where Ze
starts VPP as its own child process, VPP stops and starts with Ze. When `ze` died and left
its VPP running there, the next `ze` uses that VPP, and replaces it only when it belongs to another Ze release. On a systemd host
a planned restart of Ze (`ze request restart`) keeps the VPP of `ze-vpp@<release>.service`
running, and Ze replaces it only when the new release ships another VPP. If an earlier VPP process remained running,
[restart it](#restarting-vpp-by-hand) so it forwards with Ze's route priority. While the restart is owed,
`ze show doctor` reports `doctor-fib-vpp-source-priority`.
<!-- source: internal/component/vpp/config.go -- LCPNetnsDefault -->
<!-- source: internal/component/vpp/lifecycle.go -- stopAndCleanupActive, stopOtherReleaseUnit -->
<!-- source: internal/component/vpp/vpp.go -- waitVPPConnection -->
<!-- source: internal/plugins/fib/vpp/doctor_source_order.go -- sourcePriorityDoctorFindings -->

### Routes that Linux needs and routes that Linux adds

Linux sends the packets of BGP. It reaches a neighbor on the subnet of a port
through the address on the Linux device. A neighbor further away, such as the
loopback address of an iBGP peer, needs a route in Linux, and by default Ze gives
its routes to VPP only. Linux then uses its default route, such as the one of the
management port, and the session does not come up. Write both `fib` blocks. The
`fib vpp` block needs `interface backend vpp`:

```ze
vpp { enabled true; }
interface { backend vpp; }
fib {
  kernel { }
  vpp { }
}
```

`ze doctor` names each such neighbor under `doctor-vpp-host-routes`.
<!-- source: internal/plugins/iface/vpp/doctor_lcp_config.go -- checkVPPHostRoutes -->
<!-- test: internal/plugins/iface/vpp/register_test.go TestDoctorVPPHostRoutes -->

VPP also copies routes from Linux. A route of Ze wins over one that Linux learned,
from DHCP or another routing daemon. A route typed by hand wins over Ze's when it
leads through one of these devices. So does every `blackhole`, `unreachable` or
`prohibit` route, even one written to protect the host only: VPP then drops the
traffic it forwards for that prefix.

| Code | What it reports | Fix |
|------|-----------------|-----|
| `doctor-fib-vpp-linux-route` | a route typed by hand in Linux that hides a route of Ze in VPP | `ip route del <prefix>`. Remove the route from netplan or systemd-networkd too when one of them writes it |
| `doctor-fib-vpp-source-priority` | a VPP that kept running while Ze was upgraded, so routes that Linux learned still hide Ze's | [restart VPP](#restarting-vpp-by-hand), which stops its forwarding until it is ready again |
<!-- source: internal/plugins/fib/vpp/doctor_source_order.go -- sourcePriorityDoctorFindings, linuxRouteDoctorFindings -->

## What ze does for you

When `vpp.enabled` is true, ze takes ownership of the whole VPP
lifecycle. You do not run `systemd start vpp`; you do not edit
`/etc/vpp/startup.conf`; you do not `dpdk-devbind` your NICs by hand.
Ze does the following, in order, every time it starts or VPP crashes:
<!-- source: internal/component/vpp/vpp.go -- Run sequence and runOnce -->

| Step | What ze does | Code |
|------|--------------|------|
| 1 | Parses the `vpp { ... }` YANG section into `VPPSettings` | `internal/component/vpp/config.go` |
| 2 | Validates PCI addresses, socket paths, netns names, size strings | `config.go: Validate` |
| 3 | Renders `startup.conf` (unix, api-segment, socksvr, cpu, buffers, dpdk, plugins, linux-cp, linux-nl, memory, statseg sections, some conditional) | `startupconf.go: GenerateStartupConf` |
| 4 | Loads `vfio`, `vfio_pci`, `vfio_iommu_type1` kernel modules | `dpdk.go: loadVFIOModules` |
| 5 | For each configured PCI address: saves its original driver and driver override, selects vfio-pci for that device and binds that exact address. A device already using vfio-pci keeps its existing ownership. | `dpdk.go: bindPCI` |
| 6 | Starts VPP with the generated `startup.conf`: through `ze-vpp@<release>.service` on a host with systemd, as its own child elsewhere. Both run `ze vpp bundle exec` ([How VPP runs from memory](#how-vpp-runs-from-memory)) | `lifecycle.go: startVPPInstance` |
| 7 | Connects one non-reconnecting GoVPP transport to the configured API socket (one try each second, for 30 s at most, and none once the process of VPP ended), retaining its actual Unix peer. Managed mode matches that peer to the child's atomic process descriptor. Ze then checks that VPP loaded every plugin, crypto engine and driver it was given, and only after that waits for the configured original startup CLI file on the same generation. | `conn.go: Connect`, `process_exit.go: bindManagedProcess`, `startup_cli.go: activateManagedRuntime` |
| 8 | Opens the configured statistics mapping and checks that its actual Unix peer is the same live physical API process before reading or publishing counters. Starts optional telemetry. | `runtime_stats.go`, `process_peer.go` |
| 9 | Checks selected plugin APIs, then emits `("vpp", "connected")` and completes service readiness. | `runtime_stats.go: activateRuntimeStatsGeneration` |
| 10 | Runs the D-4/D-5/D-6 failure lifecycle: waits on alive-test silence (`vpp.recovery.alive-time`, default 10 s), declared long reads (`long-read-time`, default 60 s), transport loss, or process exit. On loss: emits `("vpp", "lost")` then `("vpp", "disconnected")`; verifies for `verify-time` (default 20 s) to adopt the same pidfd-proven VPP (`("vpp", "adopted")`) without killing or dumping; otherwise kills via retained pidfd, awaits exit proof, restarts (sliding crash-loop window + capped 60 s backoff), emits `("vpp", "reconnected")`, and reconfigures ([After VPP restarts](#after-vpp-restarts)). Past `deadline` (120 s) or `crash-loop.count` (3 restarts in 600 s), emits `("vpp", "withdrawn")` and withdraws VPP interfaces until recovery (plus 60 s–600 s stability wait after crash loop) and `("vpp", "recovered")` | `lifecycle.go`, `conn_health.go`, `unit_restart.go`, `fibvpp.go`, `restored.go` |
| 11 | On shutdown: kills the exact supervised VPP child and joins its wait, then restores each owned NIC's original driver and driver override. A NIC that originally had no driver returns to that state. | `vpp.go: waitVPPConnection`, `dpdk.go: UnbindAll` |

The point is that VPP's system-level prerequisites (vfio module load,
NIC unbind, original driver and override restoration) are part of ze's job, not
the operator's. This matters on a gokrazy appliance where there is no
systemd and ze is PID 1 for the data plane.
<!-- source: internal/plugins/init/main.go -- gokrazy PID-1 appliance lifecycle -->

### When Ze restarts and VPP does not

VPP stops when Ze stops, with systemd and without:

| What happens to Ze | What happens to VPP |
|--------------------|---------------------|
| It stops: `systemctl stop ze`, `ze request shutdown`, or a failure that makes Ze end itself | VPP stops, and so does the traffic through it |
| `systemctl restart ze`, which the upgrade of a package also does | VPP stops and starts again with Ze. systemd sends Ze the same signal as for a stop |
| `ze request restart` | With systemd, VPP runs on. Without systemd, it stops and starts again with Ze |
| The restart at the end of a [self-update](../self-update/index.md) | VPP runs on, until the new Ze finds that its release carries another VPP |
| It is killed or crashes | VPP runs on |

To restart Ze on a systemd host without a pause in the traffic, use `ze request restart`.
<!-- source: internal/component/vpp/runningvpp.go -- endVPPLeftByManager, endVPPOfUnit -->
<!-- source: internal/component/vpp/register.go -- runVPPEngineWithOptions -->

When VPP ran on, the next Ze finds it and uses it again, with the same process, so packets
keep flowing. It ends that VPP and starts another one in these cases alone:

| Ze ends the VPP that it finds | Why |
|-------------------------------|-----|
| It comes from a Ze release that carries another VPP | It is replaced once, after an upgrade |
| It lacks a plugin that the firewall needs | Ze does not run VPP without its firewall. This happens when the firewall was configured while no Ze ran |
| It gives no answer for `vpp.recovery.alive-time` and then `verify-time`, 30 seconds by default | Ze treats a running VPP that stops answering in the same way |
| An earlier check found that a file of it was missing | See [the check after each start](#how-vpp-runs-from-memory) |

Each of them stops the traffic through VPP until the new one is ready, and the log says
why. When Ze cannot end that VPP, it starts no second one. `ze doctor` then reports
`doctor-vpp-process` with the command that ends it.

For any other plugin that this VPP lacks, VPP stays in use without it. `ze doctor` warns
under `doctor-vpp-module-missing`, and the plugin is there after the next restart of VPP.

**If you raise `alive-time` and `verify-time`:** Ze waits that long for a VPP that does not
answer, also at boot. When the two add up to about 60 seconds or more, Ze stops waiting
after 60 seconds, starts without VPP, and logs a warning. Interfaces and routes of VPP
come when that VPP answers, or when Ze has ended it and started another one.

**`vpp.startup-cli-file` runs once in each VPP process.** A new Ze that uses a VPP which
runs does not run it again. When you changed the file in between, the change takes effect
after the next [restart of VPP](#restarting-vpp-by-hand), and the log says so. When a command
of the file fails and that VPP goes on running, as it does in its systemd unit, Ze does not
run the file again either. It uses that VPP and logs a warning, because VPP may lack some of
the commands. Correct the file, then restart VPP with the command that the warning gives.

**If the start record of a running VPP cannot be read,** Ze neither uses nor ends that VPP,
and packets keep flowing by the routes it has. `ze doctor` reports `doctor-vpp-process`.
Restart VPP with the command that the message gives, at a quiet time.
<!-- source: internal/component/vpp/runningvpp.go -- settleOldVPP, reachOldVPP, replaceForPlugins, cannotEnd -->
<!-- source: internal/component/vpp/startup_lifecycle.go -- oldVPPWaitMax -->
<!-- source: internal/component/vpp/startupclionce.go -- runStartupCLIOnce -->
<!-- source: internal/component/vpp/runningvpp.go -- unrecordedVPP -->
<!-- test: internal/component/vpp/startupclionce_test.go TestStartupCLIRunsOnceInAVPP, TestStartupCLIThatFailedRunsNoMoreInThatVPP -->
<!-- test: internal/component/vpp/runningvpp_test.go TestVPPWithoutAReadableRecordIsStillOurs -->
<!-- test: internal/component/vpp/runningvpp_test.go TestOwnerlessVPPIsAdopted, TestSilentVPPIsEndedAfterTheLimits, TestOldVPPTakesNoTimeFromTheStart -->

**IPsec comes back by itself when VPP ran on.** This concerns `vpn ipsec backend vpp`, after a Ze
that was killed or crashed, after `ze request restart` with systemd, and after
`ze request plugin restart ike` or a failure of that plugin. VPP keeps the IPsec rules and keys of
the earlier Ze, so the tunnels carry traffic until the next IPsec engine starts. That engine then
does this:

1. It leaves the rules in force, and adds an entry that drops the traffic of each tunnel.
2. It removes the old rules and keys.
3. It brings the tunnels up again. Each dropping entry goes when its tunnel is up.

Traffic of a tunnel is lost for those seconds. It does not leave in the clear. In our test on
a real VPP, after a kill, the tunnel was back 3 and 4 seconds after the start of Ze.

When Ze stops, it leaves the rules in VPP too, because VPP ends at the same stop and forwards
nothing afterwards. If VPP still runs after a stop of Ze with systemd, its rules go on dropping
traffic. End it with `sudo systemctl stop ze-vpp@<release>.service`.
<!-- source: internal/component/ike/dataplane/vpp_leave_rules.go -- LeaveRules, StopLeavesRules -->
<!-- source: internal/component/ike/engine/engine_end.go -- rulesAtEnd -->

| `ze show doctor` reports | What it means |
|--------------------------|---------------|
| `doctor-ipsec-tunnel-hold` | The tunnel of a peer is not back, and its traffic is dropped. It is information for 2 minutes, and a warning after that. When the peer never comes back, delete it from the configuration |
| `doctor-ipsec-takeover-waits` | VPP refused a step or gave no answer. The old rules stay in force and no tunnel starts. Ze tries again every 10 seconds |
| `doctor-ipsec-spd-undo-incomplete` | VPP did not remove an old rule or key. The tunnels work beside it, and the finding gives the command that removes it |

**When the tunnel of a peer covers every address on both sides,** its dropping entry also
blocks your own access through the WAN until the tunnel is back. An entry in
`vpn ipsec policy` with `action bypass` for SSH, and an `order` below the `policy-priority` of
the peer, keeps that access. When `remote-address` is a DNS name, give the DNS server such an
entry too, or Ze cannot look up the name.

**If you delete `vpn ipsec`, or choose another `backend`, while no Ze runs,** the old rules
stay in VPP. The same happens when Ze starts without `vpn ipsec` because of a mistake in it.
The rules go on judging every packet on the interface that they were made for. The traffic of
the old tunnels does not leave in the clear, and other traffic there can be dropped.
`ze show doctor` reports `doctor-ipsec-old-rules-kept`:

| What you want | What to do |
|---------------|------------|
| The tunnels on VPP | Correct `vpn ipsec` and commit, or edit the file and run `ze signal reload`. Ze then takes the rules over. Do not restart Ze or VPP before that: it ends the rules, and the traffic of the tunnels can leave in the clear |
| No IPsec on VPP | [Restart VPP](#restarting-vpp-by-hand) with the command of the finding. This removes the rules, and ends the traffic through VPP until it is back |
<!-- source: internal/component/ike/dataplane/vpp_leftovers.go -- checkOldVPPRules -->
<!-- test: internal/component/ike/dataplane/vpp_leftovers_test.go TestDoctorReportsRulesThatNobodyUses -->
<!-- source: internal/component/ike/dataplane/vpp_takeover.go -- findOldRulesLocked, SettleOldRules -->
<!-- source: internal/component/ike/dataplane/vpp_holds.go -- HoldTunnels, TunnelInForce -->
<!-- source: internal/component/ike/engine/doctor_takeover.go -- takeoverFindings, holdFinding -->
<!-- test: internal/component/ike/dataplane/vpp_takeover_test.go TestTakeoverUsesZesOwnSPD, TestKilledTakeoverIsRepeated -->

VPP forwards by the routes it has until Ze is back. Ze then
announces its routes again and removes the old ones that nobody announced, for each
network instance on its own:

| In the network instance | The old routes go |
|-------------------------|-------------------|
| BGP does not run, or waits for no neighbor | 30 seconds after Ze has connected to VPP, or once Ze has sent VPP all its routes if that takes longer |
| BGP waits for its neighbors before it chooses its routes, up to 120 seconds by default (`bgp update-delay max-delay`) | When BGP has chosen and Ze has sent VPP the routes it chose |

The old MPLS label entries go after the routes of the last network instance. When BGP
never says that it has chosen, the old routes go 30 seconds after the longest wait that
BGP announced. When Ze does not finish sending its routes, the old ones go 5 minutes
after BGP has chosen, or 5 minutes after Ze has connected to VPP where BGP waits for no
neighbor. Ze then logs a warning.
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- newSweepSchedule -->
<!-- source: internal/component/sysrib/stalesweep/schedule.go -- Schedule, ReplayWait -->
<!-- test: internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go TestVPPStaleRouteOutlivesTheSelectionDeferral, TestVPPStaleSweepIsBounded, TestVPPSweepsEachInstanceAlone, TestVPPFirstReplayIsAskedUntilAnswered -->

### Restarting VPP by hand

Ze has no command made for restarting VPP alone. What to run depends on [how Ze starts
VPP](#how-ze-starts-vpp-exec-vs-systemd), which `ze show vpp` answers as
`start-method`:

| `start-method` | Command |
|----------------|---------|
| `systemd` | `sudo systemctl restart ze-vpp@<release>.service`. `systemctl list-units 'ze-vpp@*'` shows the release |
| `exec` | `ze request restart`. It restarts Ze too, because VPP is a child process of Ze. A Ze that you started in the foreground stops, and you start it again |

VPP forwards nothing until it is ready again, and Ze then puts back what it had
configured ([After VPP restarts](#after-vpp-restarts)).

**Do not use the command `restart` of VPP's own CLI**, such as `vppctl restart`. It
closes the sockets of VPP, those Ze uses among them, and then starts nothing
([facts about VPP v26.06](https://github.com/ze-software/ze/blob/main/docs/architecture/vpp-direct-start.md#facts), read in its
source).
<!-- source: internal/component/vpp/process_identity.go -- formatOutsideUnitDiagnostic -->
<!-- source: internal/component/vpp/unit_restart.go -- decideUnitRestartAction -->
<!-- source: internal/component/vpp/lifecycle.go -- stopAndCleanupActive -->
<!-- source: internal/component/plugin/server/daemon_restart.go -- handleDaemonRestart -->

### After VPP restarts

A new VPP process starts empty. Ze puts back what it had configured, in this
order:

1. The interfaces: loopbacks, tunnels, the Linux devices, MTU, state and addresses.
   The Linux devices go with the old VPP process, so BGP closes its listeners on
   them and opens them again when the addresses are back.
2. The firewall, the traffic control, and the static routes in named tables. Each
   waits for the interfaces, because it uses them.

The routes of the main table do not wait: `fib-vpp` sends them as soon as VPP
answers.

On VPP, an interface is `up` when it is turned on (`ADMIN_UP`) and has link
(`LINK_UP`), and `down` otherwise. VLAN sub-interfaces follow their parent's
link state and share its transition events (`interface/down` and
`interface/up`). During a brief VPP restart Ze keeps its prior interface state
silent for routing protocols while links come back; after repeated crashes
(`vpp/withdrawn`), Ze withdraws every interface down and announces `up` again
only after the recovery stability wait (`vpp/recovered`), never from an event
received while withdrawn.

With `firewall backend vpp`, the recreated VPP links stay admin down (and
waiting tunnels carry the `ze-hold/deny` deny-all ACL) until the firewall
applies again and binds their ACLs, so VPP does not forward unfiltered traffic
over them during recovery. Tunnels of `vpn ipsec` are not put back by this.

While VPP leaves a firewall apply or link raise unanswered, the waiting links
stay down, Ze tries again every 30 seconds, `doctor-firewall-reapply` reports
the unanswered try and the waiting links, and routing protocols are not told so
their routes stay in place during recovery. When the finding stays because VPP
never answers the firewall again, [restart VPP](#restarting-vpp-by-hand). If VPP refuses the rules (or
refuses to raise a filtered link), Ze stops retrying on a timer, publishes
`interface/down` once for each waiting link that was never announced up (leaving
an already-up link untouched if VPP still holds link up), and `ze show doctor`
names the part that is missing and the fix:

If you commit a `firewall` or `traffic control` change while VPP is not
connected, the commit succeeds immediately without waiting: Ze records the
tables or QoS configuration, applies them automatically once VPP connects, and
reports the pending state in `ze show doctor`. `show firewall ruleset` does not
claim VPP holds queued rules until they apply. If VPP still runs while
disconnected, it continues filtering or policing with the previous rules. When
VPP reconnects and refuses a queued firewall commit, Ze restores the previous
firewall so waiting links come up with the previous rules and reports
`doctor-firewall-late-refusal` (naming the refused tables, the links, and the
fix to correct the configuration and commit before Ze restarts).

| Code | What it reports |
|------|-----------------|
| `doctor-vpp-recovery` | active failure recovery (loss cause, since when, D-4 state, next step, including `ops.runOnce` crash-loop restarts), withdrawal (`recovery-deadline` or `crash-loop`, restarts inside window, next attempt), remaining crash-loop stability hold after return, or `interface backend vpp` configured while `vpp` is not running |
| `doctor-vpp-stats` | VPP statistics socket or connection failure, degraded `vpp-stats` health probe, telemetry poll failure (single-group read failure or `ze_vpp_stats_up == 0`), or all stat groups disabled (silent before the first poll or while VPP is stopped or unreachable; fix `show warnings` or `set vpp stats groups interfaces`) |
| `doctor-vpp-start-method` | detected start-method prerequisites (`CAP_NET_ADMIN`/`CAP_NET_RAW` or `RLIMIT_MEMLOCK < 256 MiB` without `CAP_IPC_LOCK` under `exec`; `ze-vpp@<release>.service` `User=` mismatch or signal-0 pidfd failure, `RestartUSec > deadline`, or `ze.service` coupling under `systemd`) |
| `doctor-vpp-port-absent` | configured Ethernet port (by `os-name` or `match mac`) absent in VPP and since when; Ze binds it automatically when it appears |
| `doctor-vpp-outside-unit` | Ze's own VPP (matching `/run/ze-vpp/start-record` and manifest digest) running outside `ze-vpp@<release>.service`, with PID, cgroup/unit, and the command that ends it and then starts the unit. Until then, a commit that disables VPP or changes a setting that VPP reads at its start is refused with the same command, and changes nothing |
| `doctor-vpp-not-ours` | foreign VPP answering on `/run/ze-vpp/api.sock` without matching `/run/ze-vpp/start-record` or digest, with PID, cgroup/unit, and stop fix (never programmed or signaled) |
| `doctor-iface-vpp-restore` | the interfaces Ze made, a config committed before VPP connected, the Linux device of a dummy or a bond, or the earlier interfaces after a refused commit ([When VPP does not answer](#when-vpp-does-not-answer)) |
| `doctor-iface-vpp-name-map-empty` | connected VPP whose interface name map (`sw_interface_dump`) failed to populate or stayed empty while interfaces are configured (silent while VPP is stopped or unreachable; fix `ze request plugin restart interface`) |
| `doctor-iface-vpp-dad-inactive` | connected VPP interface monitor whose `ip6_dad` setup failed or is inactive (silent when active or while VPP is stopped or unreachable; fix `ze request plugin restart interface`) |
| `doctor-firewall-pending` | the committed firewall is queued because VPP is not connected (listing any waiting links that stay down until VPP connects), or VPP holds the rules but refused to set a filtered link admin up (`ze show diagnostic doctor-firewall-pending`) |
| `doctor-firewall-reapply` | the firewall, or waiting links held down after an unanswered or refused apply (fix: correct what the error names, then commit — do not restart the firewall plugin, which flushes rules on links that are already up) |
| `doctor-firewall-late-refusal` | a firewall commit queued while VPP was not connected was refused (or went unanswered) after VPP connected; Ze applied the previous firewall so waiting links came up with it (or left links down when no earlier firewall was accepted). Correct the configuration and commit before Ze restarts |
| `doctor-firewall-vpp-orphan-nat` | surviving Ze-tagged (`ze/` or `ze-nat/`) NAT44 static mappings left in VPP after failed orphan cleanup while VPP is connected, ignoring untagged mappings |
| `doctor-traffic-pending` | the committed `traffic control` configuration is recorded and waiting for VPP to connect (`ze show diagnostic doctor-traffic-pending`) |
| `doctor-traffic-reapply` | the traffic control |
| `doctor-traffic-vpp-orphan` | surviving Ze-owned policers (`ze/<iface>/<class>`) or classify tables (`0x5a655443`) left in VPP after failed cleanup or deleted-interface retention while VPP is connected, ignoring untagged objects |
| `doctor-static-route-skipped` | a static route |
| `doctor-fib-vpp-no-writer` | running `fib-vpp` plugin with no open VPP FIB writer for non-socket, non-FIB-source causes (such as `vpp` not running or missing event bus); silent when `fib-vpp-stale-routes` or `doctor-vpp-unreachable` owns the fault |
| `doctor-fib-vpp-route-failed` | a route of `fib vpp`, including how long it has stayed failed (`firstFailed`) ([When VPP does not answer](#when-vpp-does-not-answer)) |
<!-- source: internal/component/vpp/doctor_recovery.go -- vppRecoveryDoctorCheck -->
<!-- source: internal/component/vpp/runtime_stats_doctor.go -- checkRuntimeStats, telemetryStatsDoctorFinding -->
<!-- source: internal/plugins/iface/vpp/doctor_runtime.go -- checkIfaceVPPNameMap, checkIfaceVPPDAD -->
<!-- source: internal/plugins/fib/vpp/doctor_no_writer.go -- noWriterCheckDecl, noWriterDoctorFindings -->
<!-- source: internal/plugins/fib/vpp/doctor_reply_timeout.go -- codeRouteFailed -->
<!-- source: internal/plugins/fib/vpp/route_failure.go -- routeFailure -->
<!-- source: internal/plugins/firewall/vpp/nat_doctor_linux.go -- firewallVPPOrphanNATDoctorCheck, checkFirewallVPPOrphanNAT -->
<!-- source: internal/plugins/traffic/vpp/doctor_linux.go -- trafficVPPOrphanDoctorCheck, checkTrafficVPPOrphan -->

Turning `vpp` off (`delete vpp` or `vpp enabled false`) stops VPP, with systemd in its
unit too. A restart of Ze does not. While Ze's VPP runs outside
`ze-vpp@<release>.service`, Ze refuses to turn `vpp` off, and the message gives the
command that moves VPP into its unit.
<!-- source: internal/component/vpp/stopforcommit.go -- prepareVPPStopForCommit -->

If you turn `vpp` off while links are still waiting for the firewall and a VPP process
remains running, Ze disconnects without raising them and leaves them admin down.
To bring a waiting link up by hand on that running VPP, run `vppctl set interface state <name> up`. For a waiting tunnel that still
carries Ze's `ze-hold/deny` deny-all ACL, find its index with
`vppctl show acl-plugin acl`, detach it with
`vppctl set acl-plugin interface <name> input acl <index> del`, delete the ACL
object once no interface binds it with `vppctl delete acl-plugin acl index <index>`,
and then run `vppctl set interface state <name> up`.

When a VPP process keeps running while Ze restarts, or loses only its
connection to Ze, the interfaces are still there and Ze does not make them again.
Ze recognizes them by the tag it writes on each interface it makes, for example
`ze:tun0` for the tunnel `tun0`. `vppctl show interface tag gre0` prints it. Do
not change these tags. An interface with no tag, or with another tag, is not
Ze's, and Ze keeps the name VPP gave it. If your configuration gives a tunnel
that name, Ze uses the interface only when it is a tunnel of the same kind with
the same endpoints. Otherwise Ze refuses the tunnel and says why.

An interface that you remove from the configuration while Ze is stopped stays in
VPP, as it does in Linux: Ze deletes only what a commit removes. Put it back in
the configuration, commit, then remove it and commit again.

Do not rename a tunnel while Ze is stopped. VPP still holds the tunnel under its
old name and refuses a second one of the same kind with the same endpoints, so
the new Ze cannot apply its interfaces (`Interface already exists`). Put the old
name back and start Ze. Then remove the tunnel, commit, add it under the new
name, and commit again.
<!-- source: internal/plugins/iface/vpp/kept.go -- madeName, finishCreateLocked, keepTunnelLocked -->
<!-- source: internal/component/iface/restored.go -- FollowDataplaneRestored, notifyDataplaneRestored -->
<!-- source: internal/component/iface/config_apply.go -- reconcileOnVPPReady -->
<!-- source: internal/component/firewall/reapply.go -- ReapplyBackend -->
<!-- source: internal/component/traffic/reapply.go -- ReapplyBackend -->
<!-- source: internal/plugins/static/restored.go -- reinstallAfterVPPRestart -->

### Where the VPP program comes from

Ze runs only its own patched VPP v26.06 bundle
(`third_party/vpp-patches-v26.06/README.md`) and never falls back to `/usr/bin/vpp`.
- **Appliance images** carry the bundle by default. `./le build vpp bundle arch
  <arch>` prepares it, and `ze appliance build` refuses to make an image without
  it, unless the appliance's build file sets `"vpp": false` under `"image"`
  ([An image without VPP](../appliance/index.md#an-image-without-vpp)).
- **A `ze` you build with `./ze` on Linux** embeds the bundle when your cache
  holds the one for your checkout. If not, the build succeeds without VPP. It
  says so, with the command that gets VPP and the command that builds `ze` again.
  `./le setup install` downloads a ready-built bundle when the checkout names
  one, and `./le build vpp bundle` compiles it.
- **To see whether a `ze` has VPP**, run `ze version --extended`. Its `vpp` line
  gives the version, and says whether VPP is inside the program or in Ze's
  installation folder. Without VPP it says `none`. When the configuration of such a
  `ze` enables VPP, VPP does not start, and `ze doctor` reports
  `doctor-vpp-bundle-missing`.
- **Linux hosts:** The Linux downloads of a Ze release and of a nightly build carry
  the bundle inside `ze`, with the SHA-256 digest of each file. Ze starts VPP from
  those bytes, in memory, and writes no VPP file to the disk
  ([How VPP runs from memory](#how-vpp-runs-from-memory)).
- **Files in a folder:** The appliance keeps VPP as files in its read-only image. On
  another host, `ZE_FOLDER` can name a folder that holds a matching bundle in `vpp`.
  Ze then uses that folder and never the VPP inside `ze`, and refuses when the folder
  holds none. It checks the files before each start.
- **Systemd supervision:** On systemd hosts, VPP runs under the unprivileged
  template unit `ze-vpp@<release>.service` (`User=ze`, `Group=ze`,
  `CAP_NET_ADMIN CAP_NET_RAW`) generated by `sudo ze install systemd`,
  which also installs the root-owned card helper (`/usr/local/libexec/ze-vpp-cards`
  on standalone installs, `/usr/lib/ze/vpp-cards` in packages) and a polkit rule
  allowing `ze` to manage only valid `ze-vpp@<YY.WW.DR>.service` units. Before
  starting VPP, Ze writes configured DPDK PCI addresses to `/run/ze-vpp/cards`
  (up to 256 addresses), and `ExecStartPre=+` runs the card helper as root to
  verify IOMMU group isolation, rebind each card to `vfio-pci`, record its original
  driver state under root-only `/run/ze-vpp-cards`, and grant `u:ze:rw` ACLs on
  `/dev/vfio/vfio` and that card's `/dev/vfio/<group>` node. The unit executes
  `ze vpp bundle exec`, which verifies every file in the bundle, writes
  `/run/ze-vpp/start-record` with its pidfs inode and manifest digest, and becomes
  VPP, with runtime state in `/run/ze-vpp` and logs in `/var/log/ze-vpp`. On
  stop, `ExecStopPost=+` revokes the `/dev/vfio/<group>` ACL and restores each
  card's original driver unless `/dev/vfio/<group>` is still held open by another
  process (`EBUSY`), in which case it fails without deleting `/run/ze-vpp-cards/<pci>`
  so a retry or `ze uninstall all` can return the card once released. Run
  `ze vpp bundle info` (or `ze vpp bundle info --json`) to see the version, source
  commit and patch digest of the VPP inside `ze` without starting it.
- **Process identity:** On connect, Ze verifies the API peer's `SO_PEERPIDFD`
  inode and bundle manifest digest against `/run/ze-vpp/start-record` (and
  its cgroup/unit when readable, never reading `/proc/<pid>/exe`). A foreign VPP
  on Ze's socket is reported under `doctor-vpp-not-ours` (naming PID, socket path,
  cgroup/unit, start-record/digest status, and fix) and never programmed or
  signaled; a Ze VPP running outside `ze-vpp@<release>.service` is reported under
  `doctor-vpp-outside-unit` with PID and cgroup/unit, used while healthy, and
  terminated via its retained pidfd on failure so `ze-vpp@<release>.service` can
  take over; a VPP belonging to an older Ze release in `ze-vpp@<other>.service`
  with a differing manifest digest is stopped cleanly before `ze-vpp@<release>.service` starts.
<!-- source: internal/component/vpp/register.go -- runVPPEngine, runConfiguredVPP -->
<!-- source: internal/component/vpp/bundle.go -- resolveVPPSource, resolveVPPBundle, vppBundleDoctorCheck -->
<!-- source: internal/component/vpp/startcommand.go -- startVPPCommand.run, writeRecords, runVPPRuntimeInfo, StartRecord -->
<!-- source: internal/component/vpp/unit_doctor.go -- vppUnitDoctorCheck, checkVPPUnitSetup -->
<!-- source: internal/component/vpp/register_version.go -- describeCarriedVPP -->
<!-- source: launcher-lib -- launcher_find_vpp -->
<!-- source: internal/component/vpp/doctor_recovery.go -- vppRecoveryDoctorCheck, vppStartMethodDoctorCheck, vppPortAbsentDoctorCheck -->
<!-- source: internal/component/vpp/process_identity.go -- classifyPeerIdentity, formatOutsideUnitDiagnostic, formatNotOursDiagnostic, runOnceSystemdUnit -->
<!-- source: internal/component/vpp/vpp.go -- VPPManager.syncCardsFile, VPPManager.removeCardsFile -->
<!-- source: internal/plugins/systemd/vppunit.go -- BuildVPPUnitFile, BuildVPPCardHelper, BuildVPPPolkitRule, BuildVPPTmpfiles -->
<!-- source: internal/plugins/systemd/cmd_uninstall.go -- serviceRuntime.returnRecordedVPPCards -->

### How VPP runs from memory

One program is on the disk, `ze`, and on a host with systemd two services run it:

| Service | What it runs |
|---------|--------------|
| `ze.service` | The router |
| `ze-vpp@<release>.service` | `ze vpp bundle exec`, which becomes VPP |

`ze vpp bundle exec` copies the files of VPP that your configuration needs from `ze` into
memory, seals them so that nothing can change them, compares each one with the SHA-256
that `ze` holds, and then becomes VPP. It needs no root for this. Where there is no
systemd, Ze runs the same command as its own child. [The design
page](https://github.com/ze-software/ze/blob/main/docs/architecture/vpp-direct-start.md) explains the mechanism.
<!-- source: internal/component/vpp/startcommand.go -- startVPPCommand.run, loadVPP -->
<!-- source: internal/component/vpp/register.go -- runConfiguredVPP -->
<!-- source: internal/core/programbundle/memory_load.go -- LoadMemory -->

**Memory.** The files stay in memory while VPP runs, beside the heap, the buffers and the
statistics that you configure:

| | amd64 | arm64 |
|---|---|---|
| With the DPDK plugin, the default | about 79 MB | about 65 MB |
| With `vpp plugins dpdk false` | about 54 MB | about 47 MB |

The start command prints the real figure, such as `vpp: 23 files in memory, 78 MB`. With
systemd, `journalctl -u 'ze-vpp@*'` shows it. Without systemd it is in `/run/ze-vpp/vpp-output`,
with everything else that VPP prints. `vpp-output.before` beside it holds what the VPP
before this one printed. Ze keeps `vpp-output` small, because `/run` is memory: when it
passes 1 MiB, only the last 256 KiB stay. The lines of the start, the memory figure among
them, are then gone.
<!-- source: internal/component/vpp/vppoutput.go -- openVPPOutput, limitVPPOutput -->
<!-- source: internal/component/vpp/register_doctor_codes.go -- doctorVPPMemoryShortCode -->
<!-- source: internal/component/vpp/startcommand.go -- startVPPCommand.loadVPP -->

**What the host shows.** These names look wrong and are right:

| Where | What you see | Why |
|-------|--------------|-----|
| `ps -e` | `vpp_main` | VPP gives itself this name |
| `/proc/<pid>/exe` | `/memfd:vpp (deleted)` | Linux adds `(deleted)` to every file that was never on a disk. Nobody deleted VPP |
| `/proc/<pid>/maps` | `/memfd:lib/... (deleted)` | The libraries and plugins of VPP, also in memory |
| `vppctl show plugins` | `Plugin path is: /ze-memory/lib/vpp_plugins` | This folder does not exist on the host. Ze answers VPP's questions about it from memory. You cannot put a plugin there |
<!-- source: internal/component/vpp/memorystart.go -- vppMemoryName -->
<!-- source: internal/component/vpp/bundle.go -- vppBundle.pluginDir -->
<!-- source: internal/core/programbundle/memory.go -- MemoryRoot -->

VPP uses no library of the host, with one exception: the C library of VPP can load
`libgcc_s.so.1` from the host, for a crash report or when a thread ends.

**The check after each start.** VPP says nothing when a file does not load, and IPsec or
WireGuard could then have nothing to encrypt with. So Ze asks VPP which plugins, crypto
engines and drivers it loaded, before it programs anything. When one is missing, Ze does
not use that VPP: it stops it, reports `doctor-vpp-module-missing` and tries again. A
crypto engine that refuses an older CPU is no failure. Ze logs a warning with the reason
and uses VPP without that engine.
<!-- source: internal/component/vpp/modulecheck.go -- settleModuleCheck, checkVPPModules, refusedEngines -->

**Upgrades.** There is no VPP folder to fill, to clean up or to wait for. A running VPP
does not need the `ze` file that it came from, so it goes on when an upgrade deletes
that file. The upgrade of a package then restarts Ze with `systemctl restart`, which stops
VPP and starts it again. After a self-update the new Ze keeps that VPP, or replaces it once
when the new release carries another VPP ([When Ze restarts and VPP does not](#when-ze-restarts-and-vpp-does-not)).
<!-- source: internal/component/vpp/lifecycle.go -- startSystemdVPPInstance, probeExistingVPPSocket -->

**Security tools.** Some tools raise an alert for a program that runs from memory, or
stop it, because malware does the same. Tell the tool to allow Ze and its VPP. To see that
the process is Ze's, compare its PID with the one of the service:
`systemctl show --property=MainPID 'ze-vpp@*.service'`.

**Crashes.** Look in VPP's own log, `/var/log/ze-vpp/vpp.log`. The crash collector of
Ubuntu (Apport) ignores the crash, because the program is not on the disk. With systemd,
`journalctl -u 'ze-vpp@*'` also shows that VPP crashed. A core file refers to memory
files that are gone: to read it, use the files of the VPP bundle of the same version.
<!-- source: internal/component/vpp/startupconf.go -- vppLogPath, GenerateStartupConf -->

**What is proven.** These were tested on amd64, with VPP v26.06 started from memory:

| Where | What was shown |
|-------|----------------|
| A Debian 13 guest with systemd | After the installation from the package, `ze-vpp@<release>.service` starts VPP. A VPP runs on, with the same process, when the `ze` file that it came from is deleted. The unit of the next release starts VPP from the new `ze`. VPP stops with `systemctl stop ze`, starts again with `systemctl restart ze`, and runs on, as the same process, through `ze request restart` and when Ze is killed |
| A container without systemd | The encryption engines are loaded. IPsec with AES-GCM and WireGuard carry packets both ways, and no protected packet is on the cable in the clear. Ze was killed under traffic: VPP answered every packet of both tunnels, as the same process. The next Ze had the IPsec tunnel up again after 3 and 4 seconds, and no protected packet was on the cable in the clear. Ze refuses a VPP without its engines |
| Debian 13 with the DEB package | VPP runs in its systemd unit with an IPsec tunnel to strongSwan. Over `ze request restart`, and over a Ze that was killed, VPP carried the tunnel on as the same process, and no protected packet was on the cable in the clear |

These are not proven yet:

- arm64, beyond a start in a container
- a Red Hat system with SELinux
- a physical network card
<!-- source: internal/le/test/qemu/vppunit.go -- upgradeCmd, nextReleaseCmd -->
<!-- source: internal/le/test/deployment/vppevidencememory.go -- runMemoryTunnels -->

If VPP does not start on such a host, [report it](https://github.com/ze-software/ze/issues)
with the output of `ze doctor` and the log of VPP.

### When VPP does not start

Ze runs on without VPP, and never writes VPP to the disk instead. `ze doctor` gives the
cause and the fix, and `ze show diagnostic <code>` explains it:

| Code | What happened | What to do |
|------|---------------|------------|
| `doctor-vpp-memory-refused` | The host does not let programs run from memory: `vm.memfd_noexec` is 2, a security policy such as one of SELinux or AppArmor forbids it, or the kernel is too old. The message says which | See below |
| `doctor-vpp-memory-short` | The host has no memory left for the files of VPP | Free memory. When no DPDK card is configured, `set vpp plugins dpdk false` saves about 25 MB on amd64. With systemd, `MemoryMax` of `ze-vpp@<release>.service` can be the limit |
| `doctor-vpp-module-missing`, "VPP is not used" | VPP did not load a file that Ze gave it, so Ze does not use this VPP | This is a defect of the Ze release. Go back to [the previous one](../self-update/index.md#rollback) and report the names in the message |
| `doctor-vpp-module-missing`, "VPP runs without" | A warning. VPP was started before the configuration enabled this plugin. VPP stays in use without it | Run the command that the message gives, at a quiet time. It restarts VPP, and stops its traffic until VPP is back |
| `doctor-vpp-not-checked` | A warning. Ze restarted, found VPP running, and cannot tell what that VPP was given. VPP stays in use, because it may be forwarding | `sudo systemctl restart ze-vpp@<release>.service`, or `ze request restart` without systemd, at a quiet time. It checks VPP, and stops its traffic until VPP is back |
| `doctor-vpp-bundle-damaged` | A file of VPP is not the one Ze was built with. For the VPP inside `ze`, the `ze` file itself is damaged or was changed | For the VPP inside `ze`, run the command that the message gives: it installs the same release again. For a folder, put the matching bundle there again, or build the appliance image again |
| `doctor-vpp-bundle-mismatch` | The bundle in a folder belongs to another build of Ze, or the VPP inside `ze` lacks a plugin or a library | For a folder, install the matching bundle. For the VPP inside `ze`, remove the feature that needs the plugin or go back to the previous release |
| `doctor-vpp-bundle-missing` | This `ze` carries no VPP, or `ZE_FOLDER` names a folder without one | Install a Ze that carries VPP |
| `doctor-vpp-process` | Ze cannot read or store its records in `/run/ze-vpp`, the kernel is older than Linux 6.9, Ze cannot tell the state of the VPP that an earlier Ze left running, Ze cannot read the start record of its own VPP, or Ze cannot end that VPP, for example because another user started it. Also when the user of Ze may not write `/run/ze-vpp/start.lock`, for example after somebody ran `sudo ze vpp bundle exec` | `df -h /run` shows if it is full. For the kernel, see [System prerequisites](#system-prerequisites). In the other cases, run the command that the message gives, and Ze goes on by itself. Do not delete `start.lock` while a VPP runs: it keeps Ze from starting a second one |
<!-- source: internal/component/vpp/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- source: internal/component/vpp/memorystart.go -- memoryStartRefusal, memoryShortRefusal, reinstallZeCommand -->
<!-- source: internal/component/vpp/modulecheck.go -- notCheckedNotice -->

**A host that forbids programs in memory.** When `vm.memfd_noexec` is 2, Ze refuses a
commit that enables VPP:

```text
VPP cannot start: this host does not let programs run from memory
vm.memfd_noexec is 2, and Ze runs VPP from memory, not from a folder
fix: sudo sysctl -w vm.memfd_noexec=1
```

The values 0 and 1 both let VPP start. To keep the setting after a reboot, write this line to
`/etc/sysctl.d/90-ze.conf`:

```text
vm.memfd_noexec = 1
```

When a security policy is the cause, `sudo ausearch -m avc -ts recent` shows what it
denied. Where no audit daemon runs, use `sudo journalctl -k`. The policy has to allow Ze.

When Ze itself is starting and the host refuses VPP, Ze tries again by itself, with at
most 60 seconds between two tries, so VPP starts soon after the correction. A refused
commit changes nothing, and Ze goes on trying with the configuration before it: correct
the host and commit again.
<!-- source: internal/component/vpp/memorystart.go -- checkVPPMemoryStartForCommit, memoryStartRefusal -->
<!-- source: internal/component/vpp/startup_lifecycle.go -- vppLifecycle.replace -->

### Binding the network cards

Binding changes only the configured PCI device. Ze uses its `driver_override`
and the driver's exact-address `bind` file, without adding a vendor/device-wide
VFIO registration or rescanning the bus. Cleanup keeps the original state until
both driver and override restoration succeed. Retrying the same binder resumes
from the observed native state, so a confirmed detach or driver bind is not
repeated. These receipts belong to the running manager; they are not an on-disk
recovery journal.
<!-- source: internal/component/vpp/dpdk.go -- bindPCIWithOps, restoreDPDKDevice, setDPDKOverride -->

Ze reads `driver_override_raw` when the kernel provides it. Only its absence
permits the legacy getter; a legacy `(null)` is ambiguous and is refused by both
Ze and the root card helper before changing the NIC. Debian 13 (Linux 6.12) does
not expose `driver_override_raw`, so unset devices report `(null)` and are refused.
On such a kernel, pre-bind the NIC to
`vfio-pci`, set an explicit `driver_override` value matching its kernel driver,
or run a kernel that provides `driver_override_raw`. The stock kernel of Ubuntu
24.04 (Linux 6.8) does not expose it either, and is [too old for
VPP](#system-prerequisites) in any case. Captured spaces, tabs and
carriage returns are preserved; only the final framing newline is removed, and
nonempty restoration writes gain no extra newline.
<!-- source: internal/component/vpp/dpdk.go -- readDriverOverrideAt, setDriverOverrideAt, readSysfsValue -->
<!-- source: internal/plugins/systemd/vppunit.go -- BuildVPPCardHelper -->

The `vpp-dpdk` doctor check reads the same original-state prerequisite for each
configured, present PCI device without binding it. Its diagnostic retains the
failed native path and cause. A device already using VFIO remains borrowed and
does not require an unused original override snapshot.
<!-- source: internal/component/vpp/doctor_dpdk_linux.go -- checkVPPDPDK, dpdkOriginalStateDiagnostic -->
<!-- source: internal/component/vpp/dpdk.go -- readDPDKOriginalState -->

An ordinary requested child kill is clean only after the original command has
been reaped with its expected exit status. A separate cleanup failure remains
an error even when shutdown was requested. The manager returns that cause and
stops before starting another child if native child cleanup is unresolved;
failed NIC restoration is also returned, with its original receipt retained.
Physical process-exit proof and successful NIC restoration are separate facts.
Configuration replacement keeps that joined manager until its original cleanup
receipt confirms restoration. A failed bind rollback also retains the same
binder. A later configuration retry first retries that exact cleanup; it cannot
start a fresh manager while the original native cleanup is unresolved.
<!-- source: internal/component/vpp/vpp.go -- runWithOps, runOnce, waitVPPConnection -->
<!-- source: internal/component/vpp/cleanup_outcome.go -- expectedVPPKill, managedChildCleanup -->
<!-- source: internal/component/vpp/startup_lifecycle.go -- Install, stop -->

The generator targets upstream VPP v26.06 grammar. In particular, it writes
`buffers { default data-size 2048 ... }`, `linux-nl { nl-rx-buffer-size 67108864 }`
(driven by one constant shared with VPP's automatic `net.core.rmem_max >= 67108864`
sysctl floor and `vpp-sysctl-floors` commit guard when LCP is enabled), and
`memory { main-heap-size ... }`. The
<!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf, nlRxBufferSize -->
<!-- source: internal/component/vpp/sysctl_floor.go -- verifyVPPSysctlFloors -->
[deployment reference](../../architecture/vpp-deployment/index.md#generated-grammar-and-upstream-consumers)
maps every emitted directive to its release-pinned consumer. Grammar matching
and unit tests are not proof of native startup: the installed VPP plugins,
hugepage reservation, CPU affinity and device/namespace permissions must also
support the selected configuration.
<!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf -->


Managed VPP consumes the startup file Ze generates. To select an AF_PACKET
profile, set `vpp.plugins.dpdk false` with no DPDK interfaces, explicitly enable
`vpp.plugins.af-packet`, and select `vpp.memory.hugepage-size default` when the
profile uses native base pages. uRPF remains enabled for configured IPv4 reverse
path policy; the selected image must contain it. Omitted settings retain the
existing DPDK-enabled, AF_PACKET-disabled, `2M` startup bytes. No unavailable
plugin or failed hugepage allocation selects another configuration.
<!-- source: internal/component/vpp/managed_startup.go -- startupPluginChoice, VPPSettings.managedStartupPlugins -->
<!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf, pageSize -->

An optional `vpp.startup-cli-file` names the original command file. After the
retained API socket peer matches the supervised child's atomic process descriptor, the manager sends one
synchronous native `exec <path>` request on that exact connector generation. Statistics activation
and service readiness wait for its correctly typed successful reply, stream
close, live context and unchanged generation. A native command or transport
failure follows the existing child kill, completed wait and original transport
closure path. The independent retained pidfd observer alone proves physical
death; its notification can precede the child's reap. The manager still joins
the original child before returning or restarting.
The generator omits asynchronous unix exec for this setting, which prevents a
second execution. Pure configuration verification rejects a path that is
relative or could escape its native token. Managed startup checks the
original file before configuration/binding and before each child exec: it must
be readable and regular. The check opens without waiting for a FIFO peer,
reads one byte, and closes that same file while retaining original filesystem
errors. It does not parse or rewrite the native command program. Empty files
are permitted by the file preflight; native VPP still decides whether their
command program can execute. External supervision owns its own startup and
neither inspects nor executes this file. `doctor-vpp-startup-cli-file` reports the exact path and its repair.
<!-- source: internal/component/vpp/managed_startup.go -- validateStartupCLIPath, checkManagedStartupCLI, managedStartupCLIDoctorCheck -->
<!-- source: internal/component/vpp/managed_startup_file_unix.go -- openStartupCLIFile -->
<!-- source: internal/component/vpp/startup_cli.go -- ExecuteStartupCLI, VPPManager.activateManagedRuntime -->
<!-- source: internal/component/vpp/vpp.go -- VPPManager.Run, VPPManager.runOnce -->

These controls do not create an AF_PACKET interface or its Linux Control Plane
pair. The declared managed bootstrap must provide those before PPPoE accesses
can prepare. The native acceptance scenario must observe the actual executable,
its generated `-c` path and config hash, the declared image's loaded plugins,
real API/statistics readiness and original connector/process identities. An exec
wrapper that replaces the generated configuration or a unit rendering result
cannot supply that managed-startup evidence. The complete restart, accounting,
pool and productive fresh-session checks remain required.
<!-- source: internal/component/vpp/vpp.go -- VPPManager.runOnce -->
<!-- source: internal/component/l2tp/plugins/pppoe-vpp/startup.go -- registerStartup, startupRequired -->

## How Ze starts VPP (`exec` vs `systemd`)

Ze always owns and starts VPP itself; configuring the deleted `external` leaf under
`vpp` is refused at parse and validate with `Delete the external line from the vpp block, then run ze config validate <file>.`
<!-- source: internal/component/vpp/register.go -- MustRegisterDeletedLeaf external -->

Ze detects the start method automatically from the host at commit and startup:

- **`systemd`:** On Linux hosts running systemd (`/run/systemd/system` and
  `systemctl`), Ze verifies at commit that `ze-vpp@.service`, the polkit rule
  `50-ze-vpp.rules`, and `polkitd >= 0.106` are installed (`sudo ze install
  systemd`), then starts and supervises VPP through `ze-vpp@<release>.service`.
  `ze doctor` reports a missing unit as `doctor-vpp-unit-missing`, and a missing
  rule or an older `polkitd` as `doctor-vpp-unit-control`.
- **`exec`:** On the gokrazy appliance, inside containers, or on Linux hosts
  without systemd, Ze verifies `CAP_NET_ADMIN` and `CAP_NET_RAW`, binds DPDK
  NICs, and spawns VPP directly as a child process.
<!-- source: internal/component/vpp/unit_doctor.go -- vppUsesSystemdUnit, checkVPPStartMethodForCommit, checkExecVPPCapabilities, checkVPPUnitSetup -->
<!-- source: internal/component/vpp/vpp.go -- StartMethod, StartMethodExec, StartMethodSystemd, GetActiveVPPStartMethod -->

**BGP needs Ze and VPP in one network namespace.** Remove `PrivateNetwork=` and
`NetworkNamespacePath=` from the systemd unit of VPP if customized. When VPP
runs in another namespace and names none:

| What | Works |
|------|-------|
| Forwarding over the ports, VLANs, tunnels, dummies and bonds of VPP | yes |
| A Linux device for a port, a VLAN or a tunnel | no: Ze asks for none |
| A Linux device for a dummy or a bond | yes, in the namespace of VPP |
| BGP and SSH on the addresses of these interfaces | no |

After a start, BGP runs with its other peers. A commit that adds a neighbor on such an
address is refused. `ze show doctor` reports `doctor-vpp-lcp-netns`, also
when Ze cannot tell where VPP runs, and `doctor-bgp-listener-down` for a BGP neighbor
that connects to one of these addresses.
<!-- source: internal/plugins/iface/vpp/host_netns.go -- decidePairPlace -->
<!-- source: internal/plugins/iface/vpp/host_side.go -- makePair -->
<!-- source: internal/plugins/iface/vpp/doctor_lcp_netns.go -- lcpNetnsProcessDiagnostic -->

For functional tests, `./le test functional vpp` drives the compiled Go VPP
stub instead of a real VPP. See `docs/functional-tests.md` for the harness.
<!-- source: internal/test/cli/cmd_vpp_stub.go -- CmdVPPStub -->
<!-- source: internal/test/vppstub/vppstub.go -- RunCLI, runVPPStub -->

The real-VPP deployment action, `./le test deployment vpp`, stops each Ze
daemon by signalling its exact command inside the container, not the host
`docker exec` client. Each replacement must reach its own startup marker before
the harness inspects retained VPP state. A policer or ACL left by the previous
daemon therefore cannot make a failed replacement look like a successful restart.
A stop returns only once the daemon has exited, because a stopping ze still owns
its config store while it finishes recording its boot configuration, which on a
slow disk takes seconds. It waits up to two minutes after SIGTERM, then sends
SIGKILL. A daemon that needed SIGKILL, or that is still running after it, fails
the run with its command named, and no further daemon starts, since it may still
own the store the next one would open.
<!-- source: internal/le/test/deployment/vppevidence.go -- startEvidenceDaemon, stopVPPProcess, vppDaemonStopWait -->
<!-- source: internal/le/test/deployment/deployment.go -- running.stopAwaitingExit -->

`vpp` and `vpp-iface` start their container through the lab Docker
wrapper, which labels it with the run that owns it. Ctrl-C or SIGTERM ends the
run and still removes the container. A scenario the interruption caught ends at
once with the interruption as the run's error, never a FAIL for a feature the
run did not finish probing. When the removal fails, the report's
`container-removal-error` names the reason and the verb exits 1; run
`./le test integration clean` to remove it. A run killed outright leaves a
labeled container that the next lab start or that cleanup removes.
<!-- source: internal/le/test/deployment/actions.go -- signalRooted -->
<!-- source: internal/le/test/deployment/deployment.go -- removeContainer -->
<!-- source: internal/le/test/deployment/vppiface.go -- awaitFeature -->

## Configuring VPP

PPPoE access follows `interface backend`. When a VPP PPPoE provider is installed
and access interfaces are configured, its registration selects
`pppoe_plugin.so` (`doctor-vpp-pppoe-plugin`), `policer_plugin.so`
(`doctor-vpp-pppoe-policer-plugin`), and the `enable-pass-nd-and-dhcpv6`
startup flag automatically. The candidate must enable both VPP and LCP; a missing
provider or disabled prerequisite is refused before apply. No separate plugin
toggle is required. VPP PPPoE sessions use per-session `mode policer` rate
limits and RADIUS CoA via `request pppoe rate`, hold data traffic until
`firewall backend vpp` ACLs attach, and follow Form 1 hold/adopt and Form 2
loss drain (`doctor-pppoe-backend-lost`) across VPP restarts; see
[PPPoE Access Concentrator](../pppoe/index.md) for the full configuration and lifecycle.
<!-- source: internal/component/l2tp/pppoe/backend_gate.go -- validateBackendGate -->
<!-- source: internal/component/l2tp/plugins/pppoe-vpp/startup.go -- registerStartup, registerPolicerStartup, startupRequired -->
<!-- source: internal/component/l2tp/plugins/pppoe-vpp/lifecycle.go -- subscribeVPPLifecycle -->

### Plugins loaded for the firewall and tunnels

Ze loads five more VPP plugins only when the config uses them. There is no
setting for them:

| The config has | VPP plugin | `ze doctor` code when it is missing |
|----------------|------------|-------------------------------------|
| `firewall backend vpp` | `acl_plugin.so` | `doctor-vpp-acl-plugin` |
| a firewall chain of `type nat` on VPP | `nat_plugin.so` | `doctor-vpp-nat-plugin` |
| a `vxlan` tunnel under `interface backend vpp` | `vxlan_plugin.so` | `doctor-vpp-vxlan-plugin` |
| a `gre` or `gretap` tunnel under `interface backend vpp` | `gre_plugin.so` | `doctor-vpp-gre-plugin` |
| `vrrp` groups under `ethernet`/`bond`/`dummy` on `interface backend vpp` | `vrrp_plugin.so` | `doctor-vpp-vrrp-plugin` |
| a firewall term with [a `limit-rate` that VPP accepts](../firewall/index.md#rate-limits-on-vpp) | `policer_plugin.so` | `doctor-vpp-firewall-policer-plugin` |
| `traffic control backend vpp` | `policer_plugin.so` | `doctor-vpp-traffic-policer-plugin` |
| PPPoE access under `interface backend vpp` | `policer_plugin.so` | `doctor-vpp-pppoe-policer-plugin` |

Ze loads `vrrp_plugin.so` automatically when IPv4 (`checksum rfc5798-compatible`)
or IPv6 VRRPv3 groups exist on `ethernet`, `bond`, or `dummy` interfaces (or
VLAN units) under `interface backend vpp`; see [VRRP on VPP](../vrrp/index.md#vpp-data-plane).

Ze loads `nat_plugin.so` for a chain of `type nat` and supports per-`network-instance`
IPv4 NAT44-ED (`masquerade`, `snat`, and `dnat` on one outside interface per
instance across `default` VRF `0` and named instances `1000..1999`, using
`Nat44EdAddDelVrfTable` and `Nat44EdAddDelVrfRoute` to isolate overlapping
subnets). See [NAT on VPP](../firewall/index.md#nat-on-vpp) for accepted forms, warnings,
and limits. Multiple NAT outside interfaces inside the same `network-instance`,
cross-instance NAT mismatches, `system conntrack`, or unsupported NAT forms
require `firewall backend kernel` and `interface backend kernel` in one commit.
<!-- source: internal/plugins/firewall/vpp/nat_plan.go -- planNAT -->
<!-- source: internal/plugins/firewall/vpp/nat_linux.go -- writeNAT -->

VPP loads plugins only when it starts. A commit that uses one of these for the
first time, or removes the last use, therefore restarts the VPP that Ze
started, and **VPP forwards nothing until it is ready again**. A commit of any
other setting that VPP reads only at its start does the same. With systemd, Ze first
stops `ze-vpp@<release>.service` and waits up to 45 seconds for its end. If it cannot
stop VPP, it refuses the commit, and VPP goes on with the previous settings. If the new
VPP is not ready within 45 seconds, Ze starts VPP with the previous settings and
refuses the commit. Later changes to the same feature restart nothing, and
neither does a commit that needs a plugin another feature already loaded.
<!-- source: internal/plugins/traffic/vpp/register_startup.go -- policerPluginRequired -->
<!-- source: internal/component/vpp/startup_requirements.go -- startsSameVPP -->
<!-- source: internal/component/vpp/stopforcommit.go -- prepareVPPStopForCommit, stopVPPUnit -->

Ze programs the interfaces, the firewall and the traffic control again after such
a restart ([After VPP restarts](#after-vpp-restarts)).

A later commit that adds an interface or tunnel without restarting VPP holds
the new link admin down (and binds `ze-hold/deny` on a new tunnel) until Ze
reapplies the firewall after the commit ends, binds its ACLs, and sets the link
up — no separate firewall commit is needed. For a tunnel named as the NAT
outside interface, `natEventFollower` also watches `interface/created` and
`interface/up` to reapply NAT and filter rules if the interface appears or is
recreated later.
<!-- source: internal/plugins/firewall/vpp/restored_linux.go -- restoredFollower, followRestoredInterfaces -->
<!-- source: internal/plugins/firewall/vpp/nat_events_linux.go -- natEventFollower, followNATInterfaceEvents -->

Ze writes the required plugin entries into `startup.conf` automatically and
restarts VPP when needed. A VPP that ran already when Ze started can lack one of
them: Ze replaces it when the firewall needs the plugin, and otherwise uses it with a
warning ([When Ze restarts and VPP does not](#when-ze-restarts-and-vpp-does-not)).
<!-- source: internal/component/vpp/runningvpp.go -- replaceForPlugins -->
<!-- source: internal/plugins/firewall/vpp/register_startup.go -- init, aclPluginRequired, natPluginRequired -->
<!-- source: internal/plugins/iface/vpp/register_startup.go -- init, vxlanPluginRequired, grePluginRequired -->
<!-- source: internal/component/vpp/startup_lifecycle.go -- vppLifecycle.Install, startupReadyTimeout -->
<!-- test: internal/component/vpp/startup_lifecycle_test.go TestVPPFirstFeatureUseReplacesRunningVPP -->

### A minimal configuration

The `vpp { ... }` container lives in the main ze config. Minimal example:

```ze
vpp {
  enabled true;
  dpdk {
    interface 0000:03:00.0 {
      name xe0;
    }
    interface 0000:03:00.1 {
      name xe1;
    }
  }
}
```

This selects the default heap, buffer count, stats segment and LCP settings.
Starting native VPP also requires the host prerequisites below and the selected
plugins. Add cores, tune memory, or change the stats poll interval when the
defaults do not fit the workload.

### Every leaf, what it does, what it defaults to

| Path | Type | Default | What it controls |
|------|------|---------|------------------|
| `vpp.enabled` | boolean | `false` | Master switch. `false` means ze does not start VPP at all. |
| `vpp.api-socket` | string | `/run/ze-vpp/api.sock` | GoVPP Unix socket. Ze validates it is absolute, has no `..`, and fits in 108 characters. |
| `vpp.startup-cli-file` | absolute path | unset | Optional original VPP CLI file. After the retained API Unix peer matches the supervised child's atomic process descriptor, Ze waits for native command completion on that same API generation before statistics and service readiness. Failure kills and reaps that child before runOnce returns; the independent retained pidfd observer alone proves physical death. The generator omits asynchronous unix exec for this setting. Invalid paths and missing/unreadable or nonregular files are refused before child startup; the doctor names the original path and repair. <!-- source: internal/component/vpp/startup_cli.go -- ExecuteStartupCLI, VPPManager.activateManagedRuntime --> <!-- source: internal/component/vpp/managed_startup.go -- checkManagedStartupCLI, managedStartupCLIDoctorCheck --> |
| `vpp.cpu.main-core` | uint8 | auto | CPU core pinned to the VPP main thread. The core is excluded from the worker set. Omit for VPP default. A core the host does not hold online is refused at commit. |
| `vpp.cpu.workers` | uint8 | auto | Number of worker threads. Ze takes the cores from the kernel's isolated set (`/sys/devices/system/cpu/isolated`), lowest first, `main-core` excluded and any CPU no longer online excluded, and writes them as `corelist-workers`. On a host that isolated nothing, the list falls back to `main-core+1 .. main-core+workers` and `ze doctor` reports `doctor-vpp-cpu-isolation`. A count the host cannot satisfy is refused at commit. <!-- source: internal/component/vpp/cpuset.go -- resolveWorkerCores --> |
| `vpp.cpu.worker-cores` | CPU list | unset | Explicit worker cores in the kernel's `isolcpus` syntax (`2-4`, `2,4,6`). Names the cores instead of deriving them, and MUST NOT be set beside `workers`. A core off the host, a core that is also `main-core`, and a core listed twice are each refused at commit. <!-- source: internal/core/cpulist/cpulist.go -- Parse --> |
| `vpp.cpu.poll-sleep` | `Nms` (0ms–100ms) | unset | Fixed sleep between VPP main-loop polls, expressed in whole milliseconds (`ms` is the only accepted unit, e.g. `10ms`), emitted as `unix { poll-sleep-usec N }` (1ms = 1000µs). Omit for lowest latency (workers busy-poll at 100% CPU); set a non-zero value on shared or dev hosts to trade latency for idle CPU. An explicit `0ms` is emitted and equals VPP's default. <!-- source: internal/component/vpp/config.go -- parsePollSleep --> |
| `vpp.memory.main-heap` | size string | `1G` | Emitted as `memory { main-heap-size ... }`. Ze leaves the heap page size at VPP's OS-page default. Use `1536M` for a full DFZ (approximately 958k IPv4 + 198k IPv6 routes). |
| `vpp.memory.hugepage-size` | `2M`, `1G` or `default` | `2M` | `2M` emits `default-hugepage`; `1G` emits `1G`. Explicit `default` emits native base pages for buffers and statistics, without a hugepage reservation. The kernel determines the base-page size. Hugepage failure never changes this choice. <!-- source: internal/component/vpp/startupconf.go -- pageSize --> |
| `vpp.memory.buffers` | uint32 | `128000` | `buffers-per-numa`, beside fixed `default data-size 2048`. 128k is proven for full DFZ at 10G; packet data needs 250 MiB per NUMA node plus metadata and alignment. |
| `vpp.dpdk.interface[pci-address].name` | string | (required) | Short interface name used in ze (e.g. `xe0`). Must start with a letter, max 15 chars. |
| `vpp.dpdk.interface[pci-address].rx-queues` | uint8 | VPP default | Receive queues (0 writes `num-rx-queues 0` and stays valid). While bound to a kernel driver, `ze config validate`/commit refuse counts above `ETHTOOL_GCHANNELS` (`config-host-backend`); at VPP startup, over-maximum counts are skipped with a warning (`doctor-vpp-dpdk-queues-skipped`) so boot still succeeds. <!-- source: internal/component/vpp/queue_check.go -- verifyVPPDPDKQueues --> |
| `vpp.dpdk.interface[pci-address].tx-queues` | uint8 | VPP default | Transmit queues (same `ETHTOOL_GCHANNELS` validate/commit check and startup warn-and-skip). <!-- source: internal/component/vpp/doctor_queue_linux.go -- vppDPDKQueuesDoctorCheck --> |
| `vpp.stats.segment-size` | size string | `512M` | Stats segment shared memory size. Changing it changes `startup.conf` and restarts managed VPP. |
| `vpp.stats.socket-path` | string | `/run/ze-vpp/stats.sock` | Stats Unix socket path. Separate from the API socket. Changing it changes `startup.conf` and restarts managed VPP. |
| `vpp.stats.poll-interval` | uint16 seconds, 1..3600 | `30` | How often ze reads the stats segment for Prometheus metrics. Changes hot-reload in place without restarting managed VPP. |
| `vpp.stats.groups` | leaf-list (`interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, `memory`, `workers`) | `[interfaces, nodes, system, errors, buffer-pools, memory]` | Stat-segment groups polled into Prometheus. Selecting any group replaces the default six; `workers` is opt-in. Changes hot-reload in place without restarting managed VPP. Any explicit `vpp stats` setting is refused at validate, boot, commit, and reload when `vpp.enabled` is `false` (fix: `set vpp enabled true`). <!-- source: internal/component/vpp/config.go -- StatsSettings, parseStats, VPPSettings.Validate --> <!-- source: internal/component/vpp/startup_requirements.go -- startsSameVPP --> |
| `vpp.stats.per-node-counters` | boolean | `false` | When `true`, writes `per-node-counters on` inside `statseg { ... }` in `startup.conf` so VPP populates `/sys/node/` graph-node counters (`ze_vpp_node_*`). Omitted from `startup.conf` when `false`. Changing this leaf restarts managed VPP. Explicitly selecting `nodes` in `vpp.stats.groups` while this leaf is `false` commits with a non-blocking `info` warning and raises the post-config `vpp-stats-per-node-counters` check (`doctor-vpp-stats-per-node-counters`, fix: `set vpp stats per-node-counters true`). <!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf --> <!-- source: internal/component/vpp/register_telemetry.go -- needsPerNodeCountersWarning, verifyVPPWarnings --> <!-- source: internal/component/vpp/runtime_stats_doctor.go -- checkStatsPerNodeCounters --> |
| `vpp.lcp.enabled` | boolean | `true` | Whether ze asks VPP to load `tap_plugin.so`, `linux_cp_plugin.so`, and `linux_nl_plugin.so`. Leave on when BGP uses VPP-owned NICs. `ze doctor` reports `doctor-vpp-lcp-plugin` when this is on and the running VPP does not load the plugin. |
| `vpp.lcp.sync` | boolean | `true` | Mirror VPP state changes (link, MTU, IP) into the Linux TAPs. When `false`, no address reaches Linux, so BGP cannot use the interfaces of VPP. |
| `vpp.lcp.auto-subint` | boolean | `true` | Give each VLAN a Linux device of its own. When `false`, a VLAN has none and BGP cannot use its addresses. |
| `vpp.lcp.netns` | string | empty | Network namespace where LCP TAPs appear. Empty means that ze names none, and VPP creates the TAPs in its own namespace unless a file it reads at its start gives it another default. Ze writes a name as VPP's `default netns`. A name must be printable, carry no whitespace and no path separator, and stay under 256 characters. VPP resolves it under `/var/run/netns/`, so it must be a namespace that exists: `host` and `root` are not special to VPP and do **not** mean "the host namespace". BGP cannot bind on a TAP in a namespace ze does not run in, and `ze doctor` reports `doctor-vpp-lcp-netns` for such a name. See ["How the two halves fit together"](#how-the-two-halves-fit-together). |
| `vpp.recovery.alive-time` | uint16 seconds, 2..300 | `10` | Silence on `control_ping` / API socket before declaring `vpp/lost` (`alive-test`). Must leave room under `deadline` (`alive-time + verify-time < deadline`) and not exceed `long-read-time`. <!-- source: internal/component/vpp/config.go -- RecoverySettings, parseRecovery, VPPSettings.Validate --> |
| `vpp.recovery.verify-time` | uint16 seconds, 1..300 | `20` | Reconnect-and-verify window to adopt the same pidfd-proven VPP (`vpp/adopted`) before killing and restarting. |
| `vpp.recovery.deadline` | uint16 seconds, 30..3600 | `120` | Total recovery time before declaring `vpp/withdrawn` (`recovery-deadline`) and withdrawing VPP interfaces. Must exceed `alive-time + verify-time`. |
| `vpp.recovery.long-read-time` | uint16 seconds, 10..3600 | `60` | Alive-test bound while an owner declares a blocking VPP read (such as a FIB mark dump), and while VPP runs the `startup-cli-file`; must be `>= alive-time`. <!-- source: internal/component/vpp/startup_cli.go -- ExecuteStartupCLI --> |
| `vpp.recovery.crash-loop.count` | uint16, 2..20 | `3` | Restarts inside `crash-loop.window` that trigger immediate `vpp/withdrawn` (`crash-loop`) and crash-loop stability hold (`60s` doubling to `600s`, reset after 10 min up) on return. |
| `vpp.recovery.crash-loop.window` | uint32 seconds, 60..86400 | `600` | Sliding window over which restarts count toward `crash-loop.count` and exponential retry backoff (capped at `60s`). |
| `vpp.plugins.dpdk` | boolean | `true` | Load DPDK. Explicit false is refused with configured DPDK interfaces. An absent installed plugin never changes this selection. <!-- source: internal/component/vpp/managed_startup.go -- startupPluginChoice, VPPSettings.managedStartupPlugins --> |
| `vpp.plugins.af-packet` | boolean | `false` | Load AF_PACKET for an explicitly configured host-interface access path. It does not create interfaces or their LCP pairs. uRPF remains enabled independently. <!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf --> |
| `vpp.plugins.wireguard` | boolean | `false` | Load `wireguard_plugin.so` so the vpp interface backend can program WireGuard tunnels (`interface { backend vpp; wireguard ...; }`). `ze doctor` warns (`doctor-vpp-wireguard`) if a wireguard interface is configured under vpp with this off. <!-- source: internal/component/vpp/yang/ze-vpp-conf.yang -- every leaf above --> <!-- source: internal/component/vpp/config.go -- defaults and validation --> <!-- source: internal/plugins/iface/vpp/doctor.go -- doctor-vpp-lcp-netns, doctor-vpp-lcp-plugin, doctor-vpp-wireguard --> |
| `vpp.plugins.lacp` | boolean | `false` | Load `lacp_plugin.so`, which an `802.3ad` bond under `interface backend vpp` needs. The other bond modes do not need it. A commit refuses an `802.3ad` bond with this off, and `ze doctor` reports `doctor-vpp-lacp`. <!-- source: internal/plugins/iface/vpp/verify_lacp.go -- verifyLACPPluginTree --> |

### Enabling FIB programming

The VPP component starts VPP, but it does not program routes. That is
`fib-vpp`'s job. The `fib { vpp { } }` block loads it, and its settings live
there:

```ze
interface { backend vpp; }
vpp { enabled true; }
fib {
  vpp {
    table-id 0;
  }
}
```

| Path | Type | Default | What it controls |
|------|------|---------|------------------|
| `fib.vpp.table-id` | uint32 | `0` | The VPP table that holds the routes of the main (`default`) instance. `0` is the default VRF. `1000` to `1999` are refused, because Ze keeps these numbers for named [network instances](../network-instances/index.md), which create and bind VPP IPv4/IPv6 FIB tables `1000..1999` via `ip_table_add_del` and `sw_interface_set_table`. A new `fib.vpp.table-id` takes effect when VPP next connects or Ze restarts. |
| `fib.vpp.batch-size` | uint16 (`1..65535`) | `256` | Maximum number of coalesced route changes dispatched to VPP per writer lock hold. Rapid updates to the same prefix and table collapse within `batch-interval-ms`, and chunks of up to `batch-size` routes release the lock between chunks so `show fib vpp`, doctor checks, and synchronous MPLS label entries do not starve. Setting `1` dispatches each change immediately with no cross-emission accumulation. Changes apply live on commit without restarting VPP. |
| `fib.vpp.batch-interval-ms` | uint16 (`1..60000` ms) | `10` | Maximum time in milliseconds to coalesce incoming route changes before dispatching a partial batch. The timer starts when the queue becomes non-empty and never resets on later arrivals. Ignored when `batch-size` is `1` and the queue is empty. Changes apply live on commit without restarting VPP. |
| `fib.vpp.srv6.locator` | leafref (`/routing/segment/srv6/locator/name`) | unset | Optional selector naming which configured `routing segment srv6 locator` prefix supplies local VPP binding SIDs. Optional when one locator is configured (auto-selected); required when multiple locators are configured. Changes apply live on commit without restarting VPP. <!-- source: internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang -- augments /fib:fib --> <!-- source: internal/plugins/fib/vpp/batcher.go -- routeBatcher, coalesceChange --> <!-- source: internal/plugins/fib/vpp/srv6.go -- resolveActiveLocator --> |

There is no `enabled` setting: the block being present is the switch, as for the
other route writers. With `interface { backend vpp; }`, Ze also loads `fib-vpp`
without the block as soon as something produces routes, so removing or
deactivating the block does not stop route programming there.
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- parseFibVPPConfig, verifyFibVPPConfig -->

A commit that changes `table-id` stores the new value and moves no route. Ze uses
the new table when VPP next connects or when Ze restarts. Removing the block sets
the table back to `0` in the same way. Until then `ze show doctor` reports
`doctor-fib-vpp-table-id-pending`, which names both tables. To use the new table
now, restart Ze. Changes to `batch-size` and `batch-interval-ms` take effect
immediately on commit and rollback without restarting VPP or raising a doctor
warning; removing the `fib { vpp }` block restores their defaults (`256` and
`10`).
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- newFibVPPConfigTx, parseFibVPPSections -->
<!-- source: internal/plugins/fib/vpp/register.go -- runFibVPPWithOpener -->
<!-- source: internal/plugins/fib/vpp/doctor_table.go -- tableIDDoctorFindings -->

A restart removes the IP routes Ze left in the old table. It does not remove the
SRv6 steering entries Ze left there at once: Ze removes the one of a prefix when
the main route for that prefix is next announced or withdrawn. The replay after
the restart announces every current route, so only the entry of a prefix that no
message names stays, and VPP still forwards that prefix in the old table. Once Ze
has removed the old IP routes
([When Ze restarts and VPP does not](#when-ze-restarts-and-vpp-does-not)),
`ze show doctor` reports each one as a warning
under `doctor-fib-vpp-srv6-former-table`. If the prefix has no main route any
more, remove the entry with the command the warning gives, for example
`vppctl sr steer del l3 10.4.0.0/16 fib-table 0`, then restart Ze.
<!-- source: internal/plugins/fib/vpp/routesource.go -- markStale, sweepInstanceRoutes -->
<!-- source: internal/plugins/fib/vpp/tables.go -- removeFormerMain, finishReplayWindow -->
<!-- source: internal/plugins/fib/vpp/doctor_srv6.go -- srv6FormerTableFindings -->

`fib-vpp` depends on the `vpp` subsystem and on the RIB plugin. If VPP
is disabled or the GoVPP channel fails to open, the plugin programs no
route and logs an ERROR naming the cause; the rest of ze keeps running.
When VPP connects, the plugin opens its writer and asks the system RIB to
replay every route. Until then `show fib vpp` answers the cause as an
error, never an empty route list.

`fib-vpp` runs inside the daemon only, because it uses the daemon's connection to
VPP. A commit refuses `process separate;` on a `bus` endpoint that runs it
([plugins](../plugins/index.md)).
<!-- source: internal/plugins/fib/vpp/register.go -- init, RunsInProcessOnly with no CLIHandler -->
<!-- source: internal/plugins/fib/vpp/register.go -- Dependencies: ["rib", "vpp"] -->
<!-- source: internal/plugins/fib/vpp/register.go -- openFibVPPWriter, answerShowFibVPP -->

When OSPF `fast-reroute` (`lfa` or `ti-lfa`) supplies precomputed backup
next hops, `fib-vpp` programs them natively alongside the primary/ECMP paths in
one `ip_route_add_del_v2` update under `ze-fib-vpp`: primary paths carry
`FibPath.Preference` `0` and backup paths carry `FibPath.Preference` `1`
(including uniform-mode MPLS repair label stacks when supplied), so VPP keeps
steady-state traffic on primary paths and fails over in the data plane when
the primary path goes down with no control-plane rewrite. (`fib-kernel` keeps
kernel LFA backup rewrites without steady-state nexthop backup entries.)
`FibPath.Weight` controls ECMP load sharing only and stays independent of
route metrics.

VPP can push one label stack for each gateway of a route. When two equal-cost paths
leave through the same gateway with different labels, such as two L3VPN routers behind
one neighbor, Ze uses the first of the two stacks for all the traffic through that
gateway. The router behind the other stack gets none of it until the first path goes
away. Paths through different gateways each keep their own labels and share the traffic.
<!-- source: internal/plugins/fib/vpp/routesource.go -- oneStackPerNextHop -->
<!-- source: internal/plugins/fib/vpp/backend.go -- addRichRoute -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- singlePathPush -->

### When VPP does not answer

Ze waits at most 10 seconds for each answer from VPP. When VPP goes silent, the
request fails and Ze goes on. An
[environment variable](../environment-variables/index.md#vpp-reply-timeouts) changes this
limit, from `1s` to `60s`: `ze.fib.vpp.reply-timeout` for the routes of `fib vpp`,
and `ze.vpp.reply-timeout` for interfaces, IPsec, and static routes in a named
table. The firewall and traffic control have their own.
<!-- source: internal/plugins/fib/vpp/reply_timeout.go -- vppReplyTimeout -->
<!-- source: internal/component/vpp/reply_timeout.go -- ReplyTimeout -->

**A limit above `vpp recovery alive-time` seldom helps a slow VPP.** Each second,
Ze also asks VPP if it is alive. When VPP has answered nothing for `alive-time`, 10
seconds by default, Ze gives up the connection, and a request that still waits on it
can no longer succeed. A higher limit helps only when VPP answers that question and
is slow on the request itself. Otherwise it only delays the error. Do not set a much
lower limit either: a busy VPP can then miss a route while the connection stays up,
and no timer sends that route again.
<!-- source: internal/component/vpp/conn_health.go -- runPolicyHealthWorker, effectiveSilenceLimit -->

**Routes of `fib vpp`.** No commit fails because of a route that VPP did not take.
`show fib vpp` marks each one with `skipped` and says why in `skip-reason`:

```json
[
  {"prefix": "10.1.0.0/16", "next-hop": "192.0.2.1", "table-id": 0},
  {"prefix": "10.2.0.0/16", "next-hop": "192.0.2.1", "table-id": 0, "skipped": true,
   "skip-reason": "VPP did not answer, so Ze does not know if VPP has this route"}
]
```

| `skip-reason` starts with | What happened |
|---------------------------|---------------|
| `VPP did not answer` | The answer did not come in time, or Ze did not send the route because the connection was gone. VPP can act on a request late, so it may have the route |
| `VPP refused` | VPP answered with an error, which the reason gives |
| `fib-vpp could not carry` | Ze could not complete the change for another cause, which the reason gives |

`skipped` does not mean that VPP drops the prefix. When VPP did not take a new
version of a route, it can still forward through the old one, and the row then
shows the old next hop. A route that VPP did not remove stays in the list too.

`ze show doctor` reports the same routes as errors under
`doctor-fib-vpp-route-failed`: the first 32, and a count of the rest. It reports a
failed SRv6 route under `doctor-fib-vpp-srv6-refused` instead.

While the connection is up, Ze goes on with the next route, and can wait for the
limit again at each one. When the connection is gone, Ze does not send the rest of
the route changes it has in hand, and marks each of them. Ze sends a marked route
again when its best path changes, when VPP connects again, or when Ze restarts. To
send them now, restart Ze. If VPP refuses a route again, correct what the reason
names.
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- processEvent, showInstalled -->
<!-- source: internal/plugins/fib/vpp/route_failure.go -- failureReasonOf, routeFailure.text, noteOutcomeLocked, connectionLostLocked -->
<!-- source: internal/plugins/fib/vpp/doctor_reply_timeout.go -- routeFailureDoctorFindings -->
<!-- test: internal/plugins/fib/vpp/apply_test.go TestFibReportsWedgedDataplane, TestRejectionIsNotAWedgedDataplane, TestFibStopsBatchWhenConnectionIsGone -->

**Static routes in a named table.** Ze stops at the first route that VPP does not
answer for, so a commit waits once. The commit succeeds, `ze show warnings` lists
`doctor-static-vpp-timeout`, and `show rib static | skipped` gives the reason for
each route. Ze sends the routes again at the next commit that changes a static
route, a routing table, BFD or an interface, and when VPP connects again.
[Static routes](../static-routes/index.md#route-programming) says how to send them now. A
static route in the main table is a route of `fib vpp`.
<!-- source: internal/plugins/static/unanswered.go -- sendLocked, reprogramLocked, reportUnansweredLocked -->
<!-- test: internal/plugins/static/unanswered_test.go TestStaticStopsAskingASilentVPP -->

**Interfaces.** A commit that changes an interface fails at the first request that
VPP does not answer, and Ze then undoes what the commit did. `ze.vpp.reply-timeout`
is the limit here too. The first line of the error says what happened:

| The error says | What to do |
|----------------|------------|
| `VPP did not answer within the limit` | Run `ze show doctor`, and commit again when VPP answers |
| `Ze has no connection to VPP` | VPP stopped, or is starting again. Commit again when Ze is connected to it |

When VPP does not answer the undo either, it can still hold a part of the refused
commit. `ze show doctor` then reports `doctor-iface-vpp-restore`. Ze puts the earlier
interface configuration back when VPP connects again. To do it sooner, commit the
interface configuration again once VPP answers. A new VPP process never gets the
refused configuration.

A new commit first removes what the refused one left, and then applies its own
configuration whole, also when it is the same one again. A tunnel that the refused
commit changed can go down for a moment. If VPP does not answer the removal, or
refuses it, the new commit fails before it changes anything of its own, and the
finding stays. If the refused commit was the first interface configuration, there is no
earlier one to put back, and only a new commit removes what it left.

VPP can also make a loopback or a tunnel after Ze stopped waiting for it. Ze does not
know that interface and does not remove it. It stays under VPP's own name, such as
`loop0` or `gre0`, until VPP restarts, and VPP then refuses a second tunnel with the
same endpoints. `vppctl show interface` lists it. When a commit is refused for it,
[restart VPP](#restarting-vpp-by-hand): Ze then applies its own configuration to the new process.
<!-- source: internal/plugins/iface/vpp/kept.go -- finishCreateLocked -->
<!-- source: internal/component/iface/config_apply.go -- reconcileOnVPPEvent -->
<!-- source: internal/component/iface/commit_step.go -- missingAnswerError, oweUndo, settleOwedUndo, reportUndoOwed -->
<!-- source: internal/component/iface/instance_undo.go -- configUndo.begin -->
<!-- test: internal/component/iface/commit_step_test.go TestIfaceCommitFailsOnWedgedDataplane, TestRollbackVerdictMatchesFirewall, TestRefusedCommitCommittedAgainIsApplied, TestEveryRefusedCommitIsTakenBack, TestFirstCommitThatIsRefusedIsTakenBack -->
<!-- test: internal/component/iface/restored_test.go TestRefusedCommitIsNotPutBackAfterVPPRestart, TestRefusedOperationsAreTakenBack -->

### SRv6 service routes

The received egress Service SID is the policy's segment. Ze allocates a
deterministic local binding SID (BSID) sequentially inside the active
configured `routing segment srv6 locator` prefix starting at host offset `1`
(reserving host offset `0` and skipping the remote Service SID, owned policies,
and live VPP policies), and shares the policy across prefixes using that SID.
Replacement installs new steering before releasing the old policy; withdrawal
releases a policy only after its final reference. This does not allocate egress
Service SIDs or install remote endpoint behaviors.

Configure at least one local SRv6 locator prefix (canonical IPv6 `/16`..`/126`,
disjoint and outside `::/96`, `::ffff:0:0/96`, `fe80::/10`, and `ff00::/8`).
`fib-vpp` reads `routing/segment/srv6` via `ConfigReads`, so writing
`routing segment` on a Linux kernel router does not auto-load `fib-vpp`. The
`fib vpp` block needs `interface backend vpp`:

```ze
vpp { enabled true; }
interface { backend vpp; }

routing {
  segment {
    srv6 {
      locator local {
        prefix 2001:db8:96::/64;
      }
    }
  }
}

fib {
  vpp {
    srv6 {
      locator local;
    }
  }
}
```
<!-- source: internal/component/config/segmentrouting/yang/ze-segment-routing-conf.yang -- locator -->
<!-- source: internal/plugins/fib/vpp/register.go -- ConfigReads -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- resolveActiveLocator, allocateBSID, acquirePolicy, addSRv6Steer, delSRv6Steer, releasePolicy -->

When one locator is configured and `fib vpp srv6 locator` is unset, `fib-vpp`
selects that sole locator automatically. When zero locators are configured,
when multiple locators exist without `fib vpp srv6 locator`, or when the active
locator prefix has no free binding SIDs, `fib-vpp` fails closed before writing
durable state or calling VPP and reports the exact
`set routing segment srv6 locator ...` or `set fib vpp srv6 locator ...` fix in
`ze show doctor` under `doctor-fib-vpp-srv6-refused`. Withdrawals and
SRv6-to-IP replacements still succeed without an active locator.

Changes to `routing segment srv6 locator` and `fib vpp srv6 locator` apply live
without restarting VPP or blocking commits. Existing confirmed policies from a
former locator remain owned and keep forwarding (including across restarts),
`ze show doctor` warns under `doctor-fib-vpp-srv6-former-locator` naming each
remaining former-locator BSID, and the next announcement for each steered prefix
migrates it make-before-break onto a policy inside the active locator before
deleting the former policy once its last reference leaves.
<!-- source: internal/plugins/fib/vpp/doctor_srv6.go -- srv6RefusalFix, formerLocatorPoliciesLocked, srv6FormerLocatorFindings, codeSRv6Refused, codeSRv6FormerLocator -->

Provide the IPv6 underlay route, encapsulation source, and required tables.
`fib.vpp.table-id` selects the policy and outer IPv6 lookup table, for a route of
any table. A main route is steered in that same VPP table, and a route of a
network instance in the VPP table of the instance's number. Ze refuses an SRv6
route whose VPP table does not exist, and `ze show doctor` reports it under
`doctor-fib-vpp-srv6-refused`. Create the table with `vppctl ip table add <n>` for
an IPv4 route or `vppctl ip6 table add <n>` for an IPv6 route, then restart Ze.
The existing Service-SID resolvability check remains a prerequisite.
<!-- source: internal/plugins/fib/vpp/srv6.go -- processSRv6Change, acquirePolicy -->
<!-- source: internal/component/sysrib/sysrib.go -- SID resolvability check -->

Ownership uses durable daemon keys under `meta/fib-vpp/srv6/`. Restore validates
confirmed policy contents and live steering references before mutation.
An unconfirmed creation found live fails closed with its BSID in the error;
matching contents alone do not authorize adoption or deletion. Preserve that
state for operator reconciliation. External writers must not race Ze's live
ownership checks: VPP has no conditional steering replacement.
<!-- source: internal/plugins/fib/vpp/register.go -- srv6OwnershipKey -->
<!-- source: internal/plugins/fib/vpp/srv6_state.go -- restore -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- checkSteeringOwner -->

The ownership namespace admits at most 4,096 keys in total, not 4,096 routes.
Policy, steering, and temporary ordinary-route fallback records all count.
A transition reserves its complete growth before the first state or hardware
write; replay and withdrawal of existing keys remain possible at the limit.
<!-- source: internal/plugins/fib/vpp/srv6_fallback.go -- reserveState, checkpointSRv6Fallback -->
<!-- source: pkg/plugin/rpc/state.go -- StateListMax -->

IP/SRv6 transitions retain durable planned and confirmed ordinary-route
ownership by prefix and table. Restart restores confirmed cleanup ownership;
an uncertain IP mutation fails closed for operator reconciliation. This is
installation history, not inspection of a hidden API-source route: VPP's dump
can expose the winning SR steering source instead. Other writers must not
replace Ze-owned ordinary API-source entries, even sequentially. Matching live
routes are never adopted as proof of ownership.
<!-- source: internal/plugins/fib/vpp/srv6_fallback.go -- srv6Fallback, beginSRv6Fallback, finishSRv6Fallback -->
<!-- source: internal/plugins/fib/vpp/srv6_state.go -- loadState -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- restoreSRv6 -->

Normal Ze restart can reuse confirmed live ownership. When Ze connects to VPP
again, `fib-vpp` retires the old consumer, restores
ownership, and requests system-RIB replay. Replay is partial, not a snapshot:
omitted owned live routes remain until explicit withdrawal. The
[real VPP proof](../../architecture/testing/interop/index.md#real-vpp-srv6-service-route-proof)
defines state, packet, and restart assertions; prepared code is not observed
forwarding evidence.
<!-- source: internal/plugins/fib/vpp/register.go -- runFibVPPWithOpener -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- run -->
<!-- source: internal/component/vpp/runtime_stats.go -- activateRuntimeStatsGeneration -->

### WireGuard peers

Each WireGuard interface on VPP needs `source-address`, the address of this router
that its packets are sent from. Ze refuses the configuration without it. [Source
address on VPP](../../features/interfaces/index.md#source-address-on-vpp) has an example and
says why.
<!-- source: internal/plugins/iface/vpp/verify_wireguard_source.go -- verifyWireguardSourceTree -->

VPP needs a route to reach the tunnel address of a WireGuard peer, where Linux
needs none. Ze adds it, from the `allowed-ips` of the peer and the addresses of the
interface, in the VPP table the WireGuard interface is bound to, so you configure no
route for it. A destination outside the prefixes of the interface, such as a network
behind the peer, needs a route of yours or of a protocol, as on Linux.
Underlay peer endpoint lookups (`WireguardPeer.TableID`, `GreTunnel.OuterTableID`,
`IpipTunnel.TableID`, `VxlanAddDelTunnelV3.EncapVrfID`) always use `fib.vpp.table-id`
(`0` by default) even when the tunnel or WireGuard interface itself belongs to a
named network instance, and non-zero WireGuard `fwmark` is refused on VPP
(`ze:backend "kernel"`). [Routes to the peers on
VPP](../../features/interfaces/index.md#routes-to-the-peers-on-vpp) lists the routes.
<!-- source: internal/plugins/iface/vpp/wireguard_routes.go -- wireguardRoutesWanted, settleWireguardRoutes -->
<!-- source: internal/plugins/iface/vpp/verify_wireguard.go -- verifyWireguardFWMarkTree -->
<!-- source: internal/plugins/iface/vpp/tunnel.go -- CreateTunnel -->
<!-- source: internal/plugins/iface/vpp/vxlan.go -- createVxlanTunnel -->

### IPsec on VPP

In a `ze_vpp` build, select VPP's IPsec dataplane with
`vpn ipsec backend vpp` alongside `interface backend vpp`. Leaving
`vpn ipsec backend` at its `kernel` default under `interface backend vpp` is
refused at `ze config validate`, commit, and reload with the fix
`set vpn ipsec backend vpp` (and leaves `vpn` off at daemon start under
`doctor-dataplane-mismatch`).

Because VPP has no node-wide SPD, Ze binds its single VPP SPD to
`vpn ipsec interface`, installs the final `catch-all` disposition there
(`unmatched discard` by default, or `unmatched bypass`), and enforces VPP's
capability limits at validate, commit, and reload (`vpn ipsec interface`,
per-peer `icmp-error-check false`, no `df-bit set`, and no `esp-group` volume
lifetimes).
See [Native IKEv2 and IPsec](../ipsec/index.md#configuration) for a full VPP IPsec
configuration example and [Features by data plane](../dataplane-features/index.md) for
the full capability matrix.
<!-- source: internal/component/ike/engine/register.go -- init, DataPlaneSelector, ConfigNeeds -->
<!-- source: internal/component/ike/dataplane/register_vpp.go -- RegisterProduction, RegisterCapabilities -->

## System prerequisites

**Ze can manage VPP only on Linux 6.9 or later**, with DPDK or without it, and
whichever way VPP starts. Ze recognizes the VPP process through pidfs, which that
version of Linux added. On an older kernel Ze makes no connection to VPP, and
`ze doctor` reports the error `doctor-vpp-process`, before the first start too. The
stock kernel of Ubuntu 24.04 (Linux 6.8) is too old. Install a newer kernel there
before you enable VPP. The appliance image has a kernel that is new enough.
<!-- source: internal/component/vpp/process_peer_linux.go -- captureProcessWitness, processWitnessForPIDFD, probePhysicalProcessCapability -->
<!-- source: internal/component/vpp/process_peer_doctor.go -- checkProcessPeerWithProbe -->
<!-- source: internal/component/vpp/process_managed_linux.go -- startManagedProcess -->

VPP is not a user-space toy; DPDK needs real kernel cooperation. On a
general-purpose host Ze cannot set kernel boot parameters, so you reserve
hugepages yourself. On the gokrazy appliance Ze owns the kernel cmdline: set
`image.hugepages` (and optionally `image.memory-bytes`) in `appliance.json` and
`ze appliance build` bakes `default_hugepagesz`/`hugepagesz`/`hugepages` into the
boot cmdline for you (see the appliance guide). `ze doctor` reports
`doctor-vpp-hugepages` when VPP is enabled but the reservation is missing,
insufficient (including per-NUMA-node `buffers-per-numa` demand on multi-socket hosts),
or clamped. On multi-socket or SMT hosts, `vpp-numa-alignment` (`doctor-vpp-numa-alignment`)
flags DPDK NICs whose NUMA node has no VPP workers (or active `kernel.numa_balancing=1`),
and `vpp-smt-siblings` (`doctor-vpp-smt-siblings`) flags workers whose SMT hardware-thread
sibling is neither another VPP worker nor isolated; single-node non-SMT hosts stay silent.
While bound to a kernel driver or unbound, `vpp-dpdk-queues` warns under
`doctor-vpp-dpdk-queues-unreadable` when queue limits cannot be read (`vfio-pci` stays silent).
When a configured `vpp dpdk interface` PCI device remains bound to `vfio-pci`
while VPP is stopped (for example after an unclean stop or failed DPDK unbind),
`vpp-dpdk` warns under `doctor-vpp-dpdk-left-bound` with an explicit unbind command
(`echo <pci> | sudo tee /sys/bus/pci/drivers/vfio-pci/unbind`). Across `vpp-cpu-isolation`,
`vpp-dpdk`, `vpp-hugepages`, and `vpp-api-socket` (`doctor-vpp-unreachable`), each
finding carries its command or config leaf in `Fix` (`fix` in `ze doctor '|' json`).
<!-- source: internal/component/vpp/doctor_numa_linux.go -- checkVPPNUMAAlignment -->
<!-- source: internal/component/vpp/doctor_smt_linux.go -- checkVPPSMTSiblings -->
<!-- source: internal/component/vpp/doctor_queue_linux.go -- checkVPPDPDKQueues -->
<!-- source: internal/component/vpp/doctor_dpdk_linux.go -- checkVPPDPDK -->
<!-- source: internal/plugins/iface/vpp/doctor_api.go -- checkVPPAPISocket -->

The boot-time reservation proof is `./le test qemu vpp-hugepages`. Its invocation
root covers the native host build, appliance build and boot-time SSH assertions;
SIGINT, SIGTERM or SIGHUP ends the active owned command group and prevents a later
phase or renderable verdict payload. QEMU is joined before the work directory is
removed. Normal completion first sends QEMU SIGINT and preserves its existing
ten-second shutdown grace; cancellation or an error closes the owned group
immediately. Host process-fixture tests establish that lifetime contract only:
a hugepage reservation still needs the actual booted kernel's
`show host | kernel` and `show host | memory` answers.
<!-- source: internal/le/test/qemu/hugepages.go -- Hugepages.Run -->
<!-- source: internal/le/test/qemu/boot.go -- Hugepages.bootAndAssert, boot, ask, ssh -->

Before enabling a DPDK profile with hugepages:

| Requirement | How to provide it |
|-------------|-------------------|
| Hugepages (approximately 6 GB for production 10G, 2 GB for lab) | Appliance: `image.hugepages { page-size, count }` (or `nodes` per NUMA node, which also sets `numa_balancing=disable`) in `appliance.json`. Non-appliance host: `echo 3072 > /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages` or via `/etc/sysctl.d/`. <!-- source: internal/appliance/kernelargs.go -- hugepageKernelArgs --> |
| IOMMU enabled | BIOS: enable VT-d / AMD-Vi. Kernel cmdline: `intel_iommu=on iommu=pt` |
| CPU isolation & NUMA alignment | Appliance: `image.isolated-cpus` in `appliance.json`, which writes `isolcpus`, `nohz_full` and `rcu_nocbs` for those cores. Non-appliance host: the same three kernel cmdline arguments. On multi-socket hosts, Ze also claims `kernel.numa_balancing=0` while managed VPP runs and flags worker/NIC NUMA or SMT sibling mismatches in `ze doctor`. <!-- source: internal/appliance/kernelargs.go -- isolatedCPUKernelArgs --> <!-- source: internal/component/vpp/vpp.go -- VPPManager.ensureNUMABalancingClaim --> |
| Netlink socket buffer for route injection | Managed VPP with LCP automatically raises `net.core.rmem_max` to at least `67108864` via sysctl floor precedence (never lowering a higher host value, refusing lower `sysctl setting net.core.rmem_max` values at commit, and restoring on stop/disable); optionally also set `sysctl net.core.rmem_default=67108864`. In a container the value belongs to the host: run `sudo sysctl -w net.core.rmem_max=67108864` on the host first, or VPP does not start. <!-- source: internal/component/vpp/vpp.go -- VPPManager.ensureSysctlFloor, VPPManager.releaseVPPSysctlClaims --> |
| Minimum hardware | 4 CPU cores, 8 GB RAM, a DPDK-compatible NIC <!-- source: docs/research/vpp-deployment-reference.md -- system prerequisites table --> |

Supported NICs through DPDK include Intel i210/i350, X520/X540, X710/XL710
and E810 families, plus VirtIO for VMs. Mellanox ConnectX-5 and later use
RDMA in a bifurcated driver mode; the current ze implementation is DPDK
only and does not yet bind Mellanox NICs.
<!-- source: docs/research/vpp-deployment-reference.md -- NIC driver matrix -->

## Observing what VPP is doing

Three places expose VPP state through ze:

1. **Prometheus metrics.** The stats poller reads VPP's shared-memory stats
   segment and publishes selectable stat groups into Ze's Prometheus registry
   alongside VPP failure-lifecycle counters and state gauges
   (`ze_vpp_losses_total`, `ze_vpp_restarts_total`, `ze_vpp_adoptions_total`,
   `ze_vpp_withdrawals_total`, and `ze_vpp_lifecycle_state`;
   see [VPP Metrics](../monitoring/index.md#vpp-metrics) for the complete metric
   catalog):

   - **Default six groups (enabled when `vpp.stats.groups` is omitted):**
     `interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, and `memory`.
   - **Opt-in group:** `workers` (per-worker vector rates, excluded by default
     to bound scrape cardinality).

   Selecting any group in `vpp.stats.groups` replaces the default set. Each
   enabled group polls independently: if one group read fails, Ze sets
   `ze_vpp_stats_group_up{group="<name>"}` to `0`, clears that group's stale
   labeled series, and raises `doctor-vpp-stats` for that subject while every
   other healthy group keeps updating and `ze_vpp_stats_up` stays `1`
   (`ze_vpp_stats_up` drops to `0` only when the stats connection is down or
   every enabled group fails).

   ```ze
   vpp {
     enabled true;
     stats {
       groups [ interfaces errors buffer-pools memory system workers ];
       per-node-counters false;
       poll-interval 15;
     }
   }
   ```

   Changing `vpp.stats.groups` or `vpp.stats.poll-interval` hot-reloads the
   running poller in place without restarting managed VPP. Changing
   `vpp.stats.segment-size`, `vpp.stats.socket-path`, or
   `vpp.stats.per-node-counters` changes `startup.conf` and restarts managed
   VPP. Configuring any `vpp.stats` leaf while `vpp.enabled` is `false` is
   refused at `ze config validate`, boot, commit, and reload with fix
   `set vpp enabled true`. Explicitly selecting `nodes` while
   `vpp.stats.per-node-counters` is `false` succeeds with a non-blocking
   `info` commit warning and a `ze doctor` finding
   (`vpp-stats-per-node-counters`, code `doctor-vpp-stats-per-node-counters`,
   fix `set vpp stats per-node-counters true`); when `per-node-counters` is
   `false`, VPP leaves `/sys/node/` empty and `show vpp` reports the `nodes`
   group as `empty` while `ze_vpp_stats_up` remains `1`.
<!-- source: internal/component/vpp/telemetry.go -- newVPPMetrics, statGroupRegistry, statsPoller.poll, statsPoller.UpdateSettings -->
<!-- source: internal/component/vpp/lifecycle_metrics.go -- activeLifecycleMetrics, recordVPPLifecycleState, recordVPPLossMetric, recordVPPRestartMetric, recordVPPAdoptionMetric, recordVPPWithdrawalMetric -->
<!-- source: internal/component/vpp/runtime_stats.go -- runtimeStats.UpdateStatsSettings, probeInitialGroups -->
<!-- source: internal/component/vpp/startup_lifecycle.go -- vppLifecycle.Install -->
<!-- source: internal/component/vpp/register_telemetry.go -- needsPerNodeCountersWarning, verifyVPPWarnings -->
<!-- source: internal/component/vpp/runtime_stats_doctor.go -- checkStatsPerNodeCounters -->
2. **The `show fib vpp` command.** Dumps the routes `fib-vpp` believes
   it has installed in VPP, as JSON
   `[{"prefix": ..., "next-hop": ..., "table-id": ...}, ...]`. `table-id` is the
   VPP table, `0` included: one prefix can be in several tables. A route
   VPP did not take also has `skipped` and `skip-reason`
   ([When VPP does not answer](#when-vpp-does-not-answer)). A route that
   SRv6 steering carries is listed only when a change of it failed.
   Before the plugin has started, or when it could not connect to VPP, the
   command answers an error saying why instead. When a connection that
   worked is lost, the rows stay as they were until VPP connects again, so
   they do not show that VPP is down.
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- showInstalled -->
<!-- source: internal/plugins/fib/vpp/register.go -- answerShowFibVPP -->
3. **The `show system drift` command.** `show fib vpp` answers what Ze believes.
   `show system drift | limit subsystem fib-vpp` asks VPP, and lists each IP route,
   labeled route and label entry that is `missing`, `extra`, or has another next hop,
   interface, table, discard type or label (`mismatch`). It answers `unavailable` while
   Ze cannot tell, for example before VPP connects or while routes wait to be sent.

   Two things are not checked. SRv6 service routes are left out. So is a route for a
   prefix that VPP forwards by another route it prefers, such as a connected network or
   a route typed by hand in Linux, because VPP does not say whether it holds Ze's route
   too.

   On Ze's patched VPP (`0114`), read-only FIB dumps are MP-safe and take no worker
   barrier, so worker threads keep forwarding traffic uninterrupted both during
   periodic `fib-vpp` sweeps and during `show doctor` (`fib-vpp-linux-routes`). At
   1,000,000 routes the dump still occupies VPP's main control-plane thread for
   about 4.5 seconds (and on single-threaded `workers 0` deployments the main thread
   handles forwarding too). On a single-threaded VPP with a large table,
   `set system diagnostics drift-interval 0` stops the background runs. See
   [Background checks](../production-diagnostics/index.md#background-checks).

   A commit of `fib vpp` does not wait for a check that runs. A commit that removes a
   network instance with routes needs an answer from VPP, which gives none while it lists
   a table. If it runs out of time, the commit is rolled back: Ze installs the routes of
   that network instance that are already out of VPP again. Then commit again.
<!-- source: internal/plugins/fib/vpp/drift.go -- checkDriftWhile, compareWithVPP, hiddenRoute -->
<!-- source: internal/plugins/fib/vpp/drift_record.go -- routeForm, appendPath -->
4. **The `show vpp` commands.** `show vpp` reports structured VPP lifecycle
   and stats-segment telemetry status across CLI, SSH, web, REST, gRPC, and
   MCP; the `runtime` and `trace` subcommands run VPP CLI commands and return
   their text in `output` (requiring a running VPP).

   | Command | Purpose |
   |---------|---------|
   | `show vpp` | Structured VPP lifecycle state (`enabled`, `start-method` — `"exec"`, `"systemd"`, or `""` when inactive — `connected`, `api-socket`) and `telemetry` health (`connected`, `socket-path`, `poll-interval`, `per-node-counters`, and per-group `name`, `enabled`, `state`, `last-poll`, `last-error`) |
   | `show vpp \| telemetry` (shorthand `show vpp telemetry`) | Narrow `show vpp` to the `telemetry` subtree and per-group status table (`ok`, `empty`, `error`, `disabled`, `pending`, or `disconnected`) |
   | `show vpp \| json` | Identical structured JSON payload across CLI, SSH, web, REST, gRPC, and MCP |
   | `show vpp runtime` | Statistics for each graph node, to find the node that limits throughput |
   | `show vpp trace start [node <node>] [packets <n>]` | Trace the next `<n>` packets that enter at `<node>`: 1 to 10000, 100 by default, at `dpdk-input` by default |
   | `show vpp trace show` | Show the packets captured since the start |
   | `show vpp trace clear` | Discard them |
<!-- source: internal/component/vpp/show_status.go -- VPPStatusPayload, handleShowVPP -->
<!-- source: internal/component/vpp/register_show.go -- init -->
<!-- source: internal/component/vpp/yang/ze-vpp-status-cmd.yang -- show vpp -->
<!-- source: internal/plugins/iface/vpp/cmd_show.go -- handleVPPRuntime, handleVPPTraceStart, handleVPPTraceShow, handleVPPTraceClear -->

   A trace costs forwarding capacity while it captures, so start it for one
   problem and clear it afterward.
<!-- source: internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang -- show vpp trace -->

Direct VPP introspection (`vppctl show int`, `vppctl show ip fib`) is
still available through the CLI socket ze writes to `/run/ze-vpp/cli.sock`.
<!-- source: internal/component/vpp/startupconf.go -- unix cli-listen -->

### Health rows and doctor checks

Two runtime health rows report VPP status in `show health` and map directly to
VPP doctor checks:

| Health row | Mapped runtime doctor checks | Diagnostic codes |
|------------|------------------------------|------------------|
| `vpp-stats` | `vpp-runtime-stats` | `doctor-vpp-stats` |
| `vpp` | `vpp-api-socket`, `vpp-recovery` | `doctor-vpp-unreachable`, `doctor-vpp-recovery` |
<!-- source: internal/component/vpp/runtime_stats_doctor.go -- init, checkRuntimeStats -->
<!-- source: internal/plugins/iface/vpp/health.go -- RegisterHealthCheck, checkVPPHealth -->
<!-- source: internal/plugins/iface/vpp/doctor_api.go -- checkVPPAPISocket -->
<!-- source: internal/component/vpp/doctor_recovery.go -- vppRecoveryDoctorCheck -->

## Implementation status

Configured interface names can differ from VPP's names: a VLAN named
`qos0.100` may appear as `loop1.100` in VPP. Link and address reads resolve
the configured name through the same registered interface index used by
writes, so a reload updates the existing VLAN. If that registered index
cannot be read, the reload refuses instead of treating the VLAN as absent
and creating it again. An unregistered name is looked up as an exact VPP
interface name.
<!-- source: internal/plugins/iface/vpp/query.go -- detailsByNameLocked -->

The implementation status differs by subsystem:

| Phase | Scope | Status |
|-------|-------|--------|
| vpp-3 | MPLS label stacks on IP routes | `processMPLSChange` dispatches labeled route installs and replacements without backup paths to `addMPLSRoute`, and removals to `delMPLSRoute` (single-path labeled primary routes carrying LFA/TI-LFA `Backup` go through `addRichRoute` instead so primary `Preference = 0` and backup `Preference = 1` are installed together). A route that loses its label, or becomes a blackhole, is installed as an IP route in its place, so VPP stops pushing the label. The GoVPP backend sends `IPRouteAddDel` with a label stack for installs, every label in uniform mode, so the label TTL is copied from the IP TTL. Transit swap and pop entries from LDP and RSVP-TE arrive as `(mpls-fib, entry)` events: fib-vpp creates MPLS table 0 and installs each entry as two `MplsRouteAddDel` routes, one per value of the S bit, never in `fib.vpp.table-id`. A pop imposes the Implicit NULL label; an egress pop with no next hop looks the packet up in IP table `fib.vpp.table-id` of its FEC's family. VPP has no per-route MTU, so neither a label entry's nor a labeled ingress route's path MTU is installed and fib-vpp warns once. A push into a private table (an RSVP-TE facility-backup context) is refused, because VPP has no packet-mark context. `mpls { enabled true; }` on a unit enables MPLS input on the VPP interface. <!-- source: internal/plugins/fib/vpp/fibvpp.go -- processMPLSChange --> <!-- source: internal/plugins/fib/vpp/mpls.go -- addMPLSRoute, delMPLSRoute, addLabelRoutes, labelPath --> <!-- source: internal/plugins/fib/vpp/mplsentry.go -- handleMPLSEntry --> <!-- source: internal/plugins/iface/vpp/mplsinput.go -- ReplaceMPLSInput --> |
| vpp-4 | VPP-native `iface.Backend`: managing interfaces directly via GoVPP instead of through the kernel | **In tree.** Backend registers as `"vpp"` and loads cleanly under `interface { backend vpp; }`. Interface lifecycle (CreateDummy/Bridge/VLAN/Pipe, Delete, SetAdminUp/Down, SetMTU), named `network { instance }` VPP IPv4+IPv6 tables (`1000..1999`, `ip_table_add_del`, `sw_interface_set_table`, address-preserving live rebind, teardown, and dump reconciliation), `cross-connect` pairs (`pipe_create`/`pipe_delete` with `UserInstance >= 1` non-zero MACs, per-VLAN `pipe` pairs for `vlan-id` units, and private BVI promotion `ze-xc-bvi:<port>` for LCP host TAP mirroring on unbridged ports/VLANs while `qos-map` stays refused), `bridge` domains (`list bridge` accepts `kernel vpp`; `BridgeDomainAddDelV2` with `Learn: true` and BVI loopbacks while `stp true` and same-`cross-connect` bridge loops stay refused), conditional LCP Linux VRF mirroring (`netlink.Vrf` + TAP enslavement before address sync when `vpp.lcp.enabled`, empty `netns`, and `fib kernel` hold), query (`ListInterfaces`, `GetInterface`, `GetMACAddress`, `SetMACAddress`), and monitor (`WantInterfaceEvents` -> EventBus) all wired against vendored GoVPP. During live commit verification, `VerifyMACChange` inspects `SwInterfaceDetails` read-only and refuses MAC address changes on zero-`L2Address` VPP interfaces (such as `local0` or L3 tunnels) with a `delete <config-path> mac address` fix before apply modifies any interface; apply-time `SetMACAddress` refusals return structured `*opererr.Error` messages naming the interface, VPP device class, requested MAC address, and named VPP API error. Tunnels (GRE/GRETAP/IPIP + VXLAN, with underlay `TableID`/`OuterTableID`/`EncapVrfID` mapped to `fib.vpp.table-id`), mirror (SPAN), wireguard (with `fwmark` refused as kernel-only), bonds/LACP (`BondEthernet` + `lacp_plugin.so`), and LCP TAP pairs are implemented. GRE tunnels and wireguard interfaces are proven against real VPP 25.10 by `internal/le/test/deployment.Answer`; 802.3ad bonds, LACP readback, member detachment, and LCP pairing on a bond (with member LCP refused) are proven against real VPP v26.06 by `TestVPPBondLACPDeployment`; and `cross-connect` VLAN multiplexing, 3-instance `bridge` MAC learning, and single-hop eBGP/LCP mirroring are proven against real VPP v26.06 by `TestVPPIfaceCrossConnectVLANDeployment`, `TestVPPIfaceCrossConnectBridge3NIDeployment`, and `TestVPPIfaceCrossConnectBGPDeployment`. Enable `vpp { plugins { lacp true; } }` for `802.3ad` bonds (static bond modes do not need `lacp_plugin.so`). `doctor-vpp-lacp` and `verifyLACPPluginTree` refuse missing `vpp.plugins.lacp`, and `OnDrain` detaches `802.3ad` members only when `start-method` is `exec` (`ShouldDrainBonds`, not `systemd`). Kernel-only bond leaves (`min-links`, `primary`, `primary-reselect`, `fail-over-mac`, `miimon`, `up-delay`, `down-delay`, `lacp system-priority`, `lacp select`, and `encap2+3`/`encap3+4`/`vlan+srcmac` hash policies) are rejected under exact-or-reject. An interface apply that runs before the vpp handshake completes is deferred whole and performed when `EventConnected` fires (`docs/features/interfaces.md`, VPP backend). <!-- source: internal/component/iface/config_apply.go -- applyConfig, applyOwedConfig --> <!-- source: internal/component/iface/mac_verify.go -- verifyMACChanges --> <!-- source: internal/plugins/iface/vpp/mac_capability.go -- VerifyMACChange, macChangeRefusal --> <!-- source: internal/plugins/iface/vpp/tunnel.go -- CreateTunnel gre/gretap/ipip --> <!-- source: internal/plugins/iface/vpp/mirror.go -- SetupMirror via SPAN --> <!-- source: internal/plugins/iface/vpp/wireguard.go -- wireguard plugin binary API --> <!-- source: internal/plugins/iface/vpp/bond.go -- CreateBond, BondAddMember, BondDelMember, fillBondInfos --> <!-- source: internal/plugins/iface/vpp/verify_lacp.go -- verifyLACPPluginTree --> <!-- source: internal/plugins/iface/vpp/host_side.go -- EnsureHostSide via lcp_itf_pair_add_del --> <!-- source: internal/plugins/iface/vpp/vrf.go -- EnsureInstanceTable, SetInterfaceTable --> <!-- source: internal/plugins/iface/vpp/pipe.go -- CreateVeth, deletePipeLocked --> |
| vpp-5 | Other forwarding features: policers, ACLs, SRv6, sampling | Each has its own state. [Features by data plane](../dataplane-features/index.md) lists what works on VPP today. |
| (netns) | Named [network instances](../network-instances/index.md) on VPP and netns-aware listening | **VPP instances in tree; non-empty `lcp.netns` host listeners refused.** Named `network { instance }` tables (`1000..1999`), interface bindings, `fib-vpp` routing, per-port and per-VLAN `pipe` cross-connects, 3+ instance `bridge` learning, multi-instance NAT44-ED (`Nat44EdAddDelVrfTable`/`Route`), and table-scoped FIB readbacks work with `interface backend vpp`. `RealListenerFactory.Listen` binds host sockets in Ze's own namespace: with `vpp.lcp.enabled true`, empty `vpp.lcp.netns`, `fib kernel`, and an LCP-shadowed interface (including unbridged `cross-connect` ports/VLANs) in the instance, Ze mirrors the instance to a Linux `netlink.Vrf` and enslaves its TAP/TUN shadows so host management listeners and BGP/OSPF/IS-IS run in that instance; when `vpp.lcp.netns` names another namespace or `fib kernel` / LCP is off, named-instance host listeners are refused fail-closed (`refuseVPPListener`) and `ze doctor` reports `doctor-vpp-lcp-netns` if Ze and VPP namespaces diverge. <!-- source: internal/core/network/network.go -- RealListenerFactory.Listen, no netns awareness --> <!-- source: internal/plugins/networkinstance/listener_address.go -- refuseVPPListener --> <!-- source: internal/component/iface/host_side_apply.go -- reconcileMirroredVRFs, enslaveMirroredHostSide --> |

The three-strategy framing in
[`docs/research/ze-vpp-analysis.md`](https://github.com/ze-software/ze/blob/main/docs/research/ze-vpp-analysis.md)
explains the bigger picture: strategy 1 (IPng / VyOS style, netlink route
intermediary) is the safe default, strategy 3 (direct FIB programming,
what ze does) skips the kernel route table entirely.

## References and further reading

| Resource | What to look at |
|----------|-----------------|
| [VPP deployment reference](../../architecture/vpp-deployment/index.md) | startup.conf reference, NIC matrix, performance baselines, LCP details |
| [Ze and VPP analysis](https://github.com/ze-software/ze/blob/main/docs/research/ze-vpp-analysis.md) | Three-strategy feasibility analysis (strategy 1 / 2 / 3, LOC estimates, risks) |
| [VPP deployment notes](https://github.com/ze-software/ze/blob/main/docs/research/vpp-deployment-notes.md) | Consolidated notes from 83 IPng.ch articles (production architecture, article index by topic, key tools, upstream contributions) |
| IPng.ch blog, VPP + LCP series (2021-08 to 2021-09, 7 parts) | How the LCP plugin works, end to end |
| IPng.ch blog, VPP configuration series (2022-03 / 2022-04) | vppcfg's DAG-based declarative config (the non-ze way) |
| IPng.ch blog, VPP monitoring (2023-04) | Stats segment interpretation, vectors-per-call |
| IPng.ch blog, VPP MPLS series (2023-05, 4 parts) | MPLS label operations in VPP (context for vpp-3) |
| IPng.ch blog, VPP sFlow series (2024-09 to 2025-02, 3 parts) | Background on sFlow in VPP |
| go.fd.io/govpp documentation | Binary API client, stats client, binapi code generation |
| VPP 26.06 documentation | API reference for the modules ze targets |


## Related tasks

- [Compare data planes](https://ze-software.net/release/master/guides/dataplane-features/) — See what the kernel and VPP backends support.
- [Control the FIB](https://ze-software.net/release/master/guides/configuration-model/#fib-programming) — Select protocols to withhold from forwarding.
- [Shape traffic](https://ze-software.net/release/master/guides/traffic-control/) — Configure queues and rate limits.
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.


## Feature overview

- [VPP Data Plane](https://ze-software.net/release/master/features/#feature-vpp) — Try VPP forwarding on a lab router with a separate data plane.


## Implementation evidence

- [Route Installation](https://ze-software.net/release/master/reference/feature-status/#feature-route-installation) — This status and test coverage apply to the whole feature.
- [VPP Failure Lifecycle](https://ze-software.net/release/master/reference/feature-status/#feature-vpp-failure-lifecycle) — Check support, known limits and tests.
- [VPP Firewall Backend](https://ze-software.net/release/master/reference/feature-status/#feature-vpp-firewall-backend) — Check support, known limits and tests.
- [VPP Traffic Control Backend](https://ze-software.net/release/master/reference/feature-status/#feature-vpp-traffic-control-backend) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
