# Logical Interface Names and the Shared Resolver

A ze interface name is a logical key. The kernel device name is a separate
fact. `internal/component/iface/resolve.go` maps one to the other, so
`isis { interface uplink {} }` with `interface { ethernet uplink { os-name eth0 } }`
reaches kernel device `eth0`.

<!-- source: internal/component/iface/resolve.go -- Resolve, Addresses, ReadAddressState, Subscribe, classifyAddresses -->

Before this resolver, every consumer resolved a configured name straight
against the kernel, which forced `name == kernel device`. The data model held a
hidden `os-name` leaf that nothing parsed.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The factory MAC address identifies a network card, and a name never does (planned, not yet built). Cards that share one MAC address are told apart by their position in the hardware, beside the MAC address. An entry that gives only the name of a real card is refused, with the `mac match` command to enter. Thomas agreed to these three points: "I agree the name is bad, that's why I didn't want it". The wording is the main session's | A device name that decides which real card gets a configuration, with or without a warning; a position with no MAC address as the identity of a card; guessing a card for an entry that does not identify one | plan/records/ruling-missing-network-card.md | 2027-01-01 |
| A protocol names an interface that the configuration declares, and never a name of the operating system (planned, not yet built). He was shown both forms, `ospf { interface uplink { } }` with an `ethernet uplink` that has a `mac match`, and OSPF on the name that Linux gives the card: "I do not want the second way, only the first one should be existing." The reason: "I don't want to have to rely on an OS nomenclature", because other systems name their interfaces in other ways. The wording is the main session's | Running a protocol on an interface that no `interface` entry declares; an OS interface name accepted where the configuration names an interface | plan/records/ruling-missing-network-card.md | 2027-01-01 |

## Where the resolver lives, and what it returns

The resolver lives in the iface component, not in a standalone service and not
as per-consumer translation. iface already owns interface knowledge and the
Monitor event source.

`Binding` is a pure value type exposing `OsName`, `Alias`, `OperMAC`, `PermMAC`,
`MTU`, and `State`. It keeps `ifindex` and `backend` unexported behind
`VPPIndex()`, `KernelIndex()`, `LinkIdentity()`, and `SameLink(LinkEvent)`, so
callers outside `internal/component/iface` cannot read an untyped integer index
without proving which data plane they program (preserving the single resolver of
decision D-2). It is not a `netlink.Link` and not a `*net.Interface`, so a
consumer does not couple to `vishvananda/netlink`. It carries what the older
per-consumer ioctl wrappers produced, which let those wrappers be deleted.

A `Binding` holds no address, so `Resolve`, `CheckResolvable`, and
`ResolveDevice` read the device's link alone (`GetLink`): an address dump that
fails, or keeps changing past its retries, cannot make a present device
unresolvable. `Addresses` and `ReadAddressState` read the addresses too
(`GetInterface`) and report that failure. A `mac/match` selector still scans
the full interface listing, addresses included.

<!-- source: internal/component/iface/resolve.go -- resolve, resolveCaptured, CheckResolvable, ResolveVPPIndex, addresses, osDeviceFor -->

<!-- source: internal/component/iface/iface.go -- Binding, Binding.VPPIndex, Binding.KernelIndex, LinkIdentity, Binding.LinkIdentity, Binding.SameLink, AddrInfo, LinkEvent -->

The kernel device is never renamed. The binding is a map only.

Ordinary resolver cache entries (`cachedBinding`) carry `activeBackendGeneration`
beside each `Binding`. `resolveCaptured` captures `(backend, backendName,
generation)` atomically under `backendsMu`, evicts stale-generation hits, and
verifies the generation before caching or returning across `LoadBackend` and
`CloseBackend`. `ResolveForBackend(required, name)` checks the selected backend
name, captures its owner and generation together, and bypasses the ordinary
cache to read directly from that captured owner. Both an `os-name` read and a
`mac/match` listing use the captured owner and the same selector rules as
`Resolve`. A successful backend swap or close during the read refuses the
result, including a swap back to the same owner; no stale binding is published.
`ResolveVPPIndex(name)` routes through `ResolveForBackend("vpp", name)` and
`Binding.VPPIndex()`, rejecting `0` (`local0`) and `^uint32(0)`. The check does
not extend the backend's lifetime after returning. `ResolveBackend` also returns
the captured owner for backend-specific readback, so a caller does not pair a
binding with a separate active-backend observation.

<!-- source: internal/component/iface/resolve_backend.go -- ResolveForBackend, ResolveBackend -->
<!-- source: internal/component/iface/backend.go -- captureActiveBackend, loadBackendLocked, CloseBackend -->
<!-- source: internal/component/iface/resolve.go -- cachedBinding, resolveCaptured, ResolveVPPIndex, selectedDeviceFor, matchByMACFrom -->

Untyped `ResolveIndex` is deleted; existence-only checks call
`CheckResolvable(name)`. Callers that bind Linux control-plane sockets (OSPFv2,
OSPFv3, IS-IS, LDP, Router Advertisement, and DHCPv6) call
`ResolveLinuxControl(name)`,
which returns `LinuxControlDevice{Name, Index}` in Ze's network namespace: on
`"kernel"` it validates `Binding.KernelIndex()` (`> 0`) and non-empty `OsName`;
on non-kernel backends it queries `LinuxControlBackend.LinuxControlDevice(index)`
(which VPP answers from `hostSideState.ownLinuxDevice` only for settled
`placeOwn` LCP TAP pairs in Ze's network namespace, refusing with an
`*opererr.Error` naming `vpp lcp enabled true` and `ze show doctor` when absent).
Callers that need only the Linux kernel ifindex (`fib kernel`, which can run
beside `fib vpp`, and RA default-route inspection) call
`ResolveLinuxIndex(name)`, which validates `Binding.KernelIndex()` (`> 0`) on
`"kernel"`, delegates to `LinuxControlBackend` on non-kernel backends, and fails
closed when no `LinuxControlBackend` exists or the returned index is `<= 0`.

<!-- source: internal/component/iface/resolve_kernel.go -- LinuxControlDevice, LinuxControlBackend, ResolveLinuxControl, ResolveLinuxIndex -->
<!-- source: internal/plugins/iface/vpp/host_side.go -- LinuxControlDevice -->
<!-- source: internal/plugins/iface/vpp/host_side_state.go -- ownLinuxDevice -->

## The config apply path translates, and does not go through the resolver

The apply path is the one consumer that does NOT call `Resolve`. It takes one
interface listing per apply and binds every ethernet entry from it, so each
logical name resolves once and Phase 2, Phase 2c and the address reconcile all
key their work by the same kernel device. Two properties come out of that
choice and neither comes free from the dispatch wrappers:

- The apply resolves against the config it is applying, including the rollback
  re-apply, rather than against whatever mapping happens to be published.
- The prune step resolves the PREVIOUS config with the previous config's own
  selectors, so it names the devices that config actually made.

The sites the wrappers cannot reach were the other half of the reason. The
per-interface sysctl keys and the ethtool offload ioctls take a device string
and make no backend call, so a translation that lives in the dispatch layer
never touches them.

<!-- source: internal/component/iface/config_apply.go -- bindDevices, deviceFor, unitOSName -->

Two sites name a SECOND interface rather than the entry's own, and each resolves
through the same map. A bridge member is enslaved in Phase 2a, after the map
exists, rather than beside the bridge create in Phase 1: enslaving by the
logical name put whatever device carried that name into the bridge. A mirror
destination is resolved when the mirror spec is built, so the tc filter points
at the capture port's kernel device. Either one, when its selector has no answer
yet, is left undone with a warning and the commit still succeeds, exactly as
every other unbound setting defers.

A mirror destination that is a VLAN unit, written `<interface>.<vlan-id>`, is
not in the map, because only entries are. It is bound through its parent entry:
the VLAN's kernel device is named after the device the parent resolved to, so
`ethernet capture { mac { match ... } unit 100 { vlan-id 100 } }` makes
`capture.100` the device `<selected device>.100`, and the unit is unbound, and
the mirror deferred, when the parent is. Passing the unit name through
unchanged pointed traffic control at whatever device carried the logical name, or at none.
The mirrors are installed after the loop that creates every VLAN, because traffic control
resolves the destination when it installs the filter, and the destination may
be a VLAN of an entry the loop reaches after the mirroring one.

A mirror destination must be an interface the config declares, and the commit
refuses any other name. The `ingress` and `egress` leaves are references
(`ze:reference "configured-interface"`), so the whole-tree reference check
(`Validator.ValidateReferences`) judges them at `ze config validate`, at boot
and at every commit, whatever order the entries are written in. A declared name
is an entry of any interface kind, the peer end of a veth, a port of a
cross-connect (whose entry is no interface), or a VLAN unit written
`<interface>.<vlan-id>`. Each kind registers its further names in
`internal/core/iface/ifacekind`, for the readers outside the interface component
too (`Names`, `Register`, `Devices` in `names.go`). The check reads the config and compiled schema,
never the kernel, so a mistyped target, and a target the same commit deletes, are refused
with the set command that declares them, while a declared target whose
selector has no device still defers as above. Supported interface kinds come
from list nodes in the current compiled schema, including registered additions.
If the schema cannot be read, completion offers no unverified names and
validation returns the schema failure with `ze doctor` as the next step.

<!-- source: internal/component/iface/config_apply.go -- the Phase 2a bridge member loop -->
<!-- source: internal/component/iface/config_mirror.go -- mirrorSpecFor, mirrorDestination, applyMirror -->
<!-- source: internal/component/iface/interface_reference.go -- configuredInterfaceReference, configuredInterfaceKinds, configuredInterfaceNames, checkConfiguredInterface -->

Which names must be declared follows what the leaf does with the name. A leaf
that configures an interface Ze owns must name an interface the config
declares: a mirror target, a bridge member, a tunnel's local interface, a PPPoE
client's source interface, a PPPoE server's interface and an unnumbered donor.
Each of those leaves except the donor is a `configured-interface` reference. The
donor keeps its own check, because its usual donor is the `loopback` block,
which is not a list entry and which a mirror must not name. A VRRP group needs
no reference: it sits inside an interface entry's unit, so its interface is
declared by construction. Every other leaf that names an interface, such as an
OSPF, IS-IS, LDP or BFD interface, a server's `listen-interface`, a firewall
match or VRRP `track interface`, may name a kernel device that no `interface`
entry declares, because a config that runs a protocol with no `interface` tree
is accepted today (`iface.EnsureBackend`, below). The second row under "Design
decisions" ends that mode.

A device that a lab, a container or a test fixture creates is declared as a
bare `ethernet <name> { }` entry. With no unit the entry adds no address to
reconcile, so none of the device's addresses is removed, and with no `mtu` or
offload leaf ze makes no kernel call for them: the entry claims the device's
admin state only, and a device already administratively up gets no call at
all (`docs/features/interfaces.md`, "Writing only what differs").

Every reference leaf binds its name through one binder
(`interfaceTargets`): an ethernet entry through its selector, and a VLAN unit
through its parent's, as `<parent device>.<vlan-id>`. A bridge member that is a
VLAN unit is enslaved after the loop that creates the VLANs. A tunnel's local
interface is bound before the tunnel is created; an unbound one fails the
apply, naming the tunnel and the entry, because no later step can configure a
tunnel that was never created. A tunnel whose underlay is a VLAN unit of the
same config is still created before that VLAN exists, so its first apply fails;
`plan/release/fixes/spec-iface-apply-on-device-appear.md` owns that case.

<!-- source: internal/component/iface/interface_reference.go -- configuredInterfaceReference -->
<!-- source: internal/component/iface/interface_targets.go -- interfaceTargets, newInterfaceTargets, tunnelSpecOnDevices -->
<!-- source: internal/component/iface/config_bridge_members.go -- enslaveBridgeMembers -->
<!-- source: internal/component/iface/config_apply.go -- desiredState -->
<!-- source: internal/component/iface/unnumbered.go -- resolveUnnumbered, pickDonorAddress -->
<!-- source: internal/component/iface/backend.go -- EnsureBackend -->

An entry whose selector names no present device is UNBOUND, and every phase
skips it. No phase falls back to the logical name: that fallback is what let an
aliased entry configure whatever else carried its name, and it is the same
fallback `ResolveDevice` now refuses for a name that HAS a selector. A `mac/match`
that names more than one device refuses the apply, because nothing
distinguishes the candidates.

## The plugin-facing registries take the resolved device too

A registry a plugin fills is a second entry point holding a name nobody
translated, and fixing the apply path does not reach it.
`iface.MacvlanSpec.Parent` is documented as an OS device name and lands in
`netlink.LinkByName`, so a plugin that fills it from a configured interface name
builds on whatever wears that name. VRRP did exactly that until 2026-08-23.

`ResolveDevice` is exported for those callers. It is the same function the
by-name dispatch ops use, so a plugin takes the one answer rather than composing
`Resolve` with a selector check of its own: a name with NO selector is its own
kernel device, a name WITH one that resolves gives the device, and a name with
one that answers nothing or several is refused. VRRP binds each group's parent
through it once per apply and hands the result to its macvlan, its per-device
sysctls, its transport and its readiness probe.

A binding outcome may CREATE a virtual router and may MOVE one; it may not
destroy one. `ResolveDevice` refuses on any resolution failure once the name
carries a selector, and "the backend is not loaded" and "the interface listing
failed" are among them, so an error here does not mean the device is gone. A
consumer that tears state down on it converts one transient netlink read into a
permanent outage, because the per-name cache is dropped on every iface apply and
nothing re-runs the consumer until its own config changes. Take the error as
"could not ask this pass" and keep what is already running.

<!-- source: internal/component/iface/macvlan.go -- MacvlanSpec.Parent -->
<!-- source: internal/plugins/vrrp/engine.go -- apply, the binding step -->
<!-- source: internal/plugins/vrrp/cardwatch.go -- cardWatch, a link event binds the groups again -->
<!-- source: internal/plugins/vrrp/groups.go -- parentDevice, deviceResolver -->

BFD also binds at its component boundary, before a session enters the engine.
Both pinned configuration and runtime protocol clients call `canonicalRequest`,
which resolves a supplied single-hop interface through `ResolveDevice` before
deriving its local address and canonical key. The engine's interface is then a
kernel name, matching received packet metadata; the same name reaches the
Control and Echo transports. Binding only in the transport would leave session
sharing, ingress matching and the pinned socket's device wrong. A failed
selector refuses the request before a pinned apply publishes candidate profiles
or loop settings, or releases existing sessions.

<!-- source: internal/component/bfd/session_identity.go -- canonicalRequest -->
<!-- source: internal/component/bfd/bfd.go -- applyPinned, pluginService.EnsureSession, resolveLoopDevices -->

The firewall binds each interface that its tables name once in each load, through
`ResolveDevice`, and on VPP through `ResolveForBackend`, which does not hide the error
for a name with no selector. Only `ErrInterfaceNotFound` ends a rule there: every other error keeps
the device of the running table, because a drop that stops matching opens the router
([the device of an interface](../firewall/README.md#the-device-of-an-interface)). Between
two loads a worker of the firewall asks again, after an interface event, at the end of a
commit and every 5 seconds, and loads the rules when a device is another one.

<!-- source: internal/component/firewall/binding.go -- bindTables, tableBinder.ask, resolveDevice -->
<!-- source: internal/component/firewall/device_worker.go -- deviceWorker.look -->

The DHCP server binds the same way VRRP does. Each `listen-interface` is a
logical name, so `listenInterface` resolves it through `ResolveDevice` before
`SO_BINDTODEVICE`, and the request loop writes a reply's neighbor entry on the
device that answered. A failed resolution refuses the bind and never falls back
to the logical name, and a reload names the `os-name` or `mac match` selector in
its fix. Its `ze doctor` listen-interface check cannot use `ResolveDevice`:
the doctor runs in the CLI process, where no backend runs and the selector
table is empty, so every name would pass through. It calls
`SelectedNetDevice`, which reads `os-name` and `mac match` from the config tree
(mac match wins) and is the same helper the ethernet check uses, so both
report an unmatched selector as a warning and an ambiguous one as an error.
A VLAN unit named `<entry>.<vlan-id>` is the VLAN on the device its entry
selects, as in the daemon, and the unit is found by its `vlan-id`, never by its
own name.
The selector table lives in the daemon's process, so the plugin refuses to start
as an external process, as VRRP does.

<!-- source: internal/plugins/dhcpserver/register.go -- listenInterface, bindListeners, runDHCPServerPlugin -->
<!-- source: internal/plugins/dhcpserver/config_tx.go -- restore -->
<!-- source: internal/plugins/dhcpserver/doctor.go -- checkDHCPInterfaces -->
<!-- source: internal/component/iface/doctor_selector.go -- SelectedNetDevice, selectedNetDevice -->

The TFTP and image servers follow the same rule through `ListenDevice`, which
calls `ResolveDevice` and turns a failed resolution into a refusal with its fix.
The TFTP server binds its socket to the device it answers. The image server
binds the first IPv4 address of that device. Neither falls back to the logical
name: at boot the interface is not served and the others are, and a reload is
refused. A restore after a failed reload uses the device or address served
before and resolves nothing again. `ze doctor` reads their selectors with
`SelectedNetDevice`, and both plugins run in process only.

`ListenDevice` gives each cause its own reason and fix. The selector is blamed
only when the host was read and the selector names no present device or several.
A failed interface listing, or no loaded backend, says that the selector can be
correct. A device name longer than 15 bytes is refused, because Linux cuts an
`SO_BINDTODEVICE` name without an error and binds the device that carries the
shorter name. The DHCP server asks `LongListenDevice` for the same length check.

<!-- source: internal/component/iface/listen_device.go -- ListenDevice, LongListenDevice, listenLookupError -->
<!-- test: internal/component/iface/listen_device_test.go -- TestListenDeviceRefusesALongDeviceName, TestListenDeviceBlamesTheLookup -->
<!-- test: internal/component/iface/doctor_selector_test.go -- TestSelectedNetDeviceResolvesVLANUnits -->
<!-- source: internal/plugins/tftpserver/config_tx.go -- listenInterface, tftpServer.restore -->
<!-- source: internal/plugins/imageserver/register.go -- resolveInterfaceIPv4 -->
<!-- source: internal/plugins/imageserver/config_tx.go -- imageServer.restore -->
<!-- source: internal/component/doctor/checks_listener_image.go -- namedInterfaceListeners -->

PPPoE clients resolve `source-interface` through `pppoe.ResolveInterface`
into one `InterfaceBinding` with the kernel device, ifindex, MAC and MTU.
Discovery uses that ifindex, and `pppoe.PPPoECreate` takes the binding's device
for `connect(AF_PPPOX)`.

<!-- source: internal/component/l2tp/pppoe/resolve.go -- InterfaceBinding, resolveInterface -->
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dialer.Dial -->

Access concentrators prepare `pppoe interface` through the selected data-plane
backend. The kernel backend uses `iface.ResolveForBackend` to capture the
kernel device, ifindex, MAC and MTU. `newInterfaceServer` keeps that prepared
access for discovery and session setup, beside the configured name used in
reports. Its `openSession` calls that access's `Open` with the prepared devices
and namespace, so the netlink socket connects with the resolved device name.
<!-- source: internal/component/l2tp/pppoe/dataplane/kernel/prepare.go -- Prepare, prepareWithResolver -->
<!-- source: internal/component/l2tp/pppoe/subsystem_reload.go -- newInterfaceServer -->
<!-- source: internal/component/l2tp/pppoe/dataplane/kernel/socket_linux.go -- openTransportWithOps -->

Kernel preparation owns an independent kernel backend shared by its sessions.
It captures that backend's original unit creator before publishing the access,
and each child opens through the same original prepared owner even if the active
backend changes. Creation-bound counters do not resolve the child's current name.
The caller MUST stop admission and join its sessions and reads. It MUST then close that access.

<!-- source: internal/component/l2tp/pppoe/dataplane/access.go -- AccessOwner, preparedAccess.Open -->
<!-- source: internal/component/l2tp/pppoe/dataplane/kernel/prepare.go -- Prepare, prepareWithResolver -->
<!-- source: internal/component/l2tp/pppoe/server.go -- InterfaceServer, handlePADR -->
<!-- source: internal/component/l2tp/pppoe/subsystem_reload.go -- newInterfaceServer -->
<!-- source: internal/component/l2tp/pppoe/dataplane/kernel/socket_linux.go -- openTransportWithOps -->

A tracked interface is the second name VRRP resolves, and it takes the OTHER
route. `track interface <name>` names a device VRRP only READS, so it calls
`Resolve` and `Subscribe` directly rather than `ResolveDevice`: nothing is built
on the answer, and a name the interface tree does not carry must still resolve
to the kernel device wearing it (`osDeviceFor`). A resolution failure here is
NOT taken as "could not ask this pass": the tracked interface counts as DOWN and
its decrement applies, because an uplink Ze cannot find is not carrying traffic.
That reverses the rule above deliberately, and it can because nothing is torn
down: the priority moves and moves back.

<!-- source: internal/plugins/vrrp/register.go -- linkUp, watchLinks -->

A consumer that must stay PURE is the exception, and it holds no resolver at
all: VRRP's config verifier and its `ze doctor` check judge the CONFIGURATION,
so asking the kernel there would make `ze config validate` refuse a
configuration whose NIC has not enumerated yet. They read no device, and every
device-bearing value they produce stays empty until an apply binds it. That is
why VRRP's group extraction carries the unit's VLAN tag rather than a composed
device name: the tag is a config fact, and the device is not.

A device answers a MAC selector only when the address it is matched on is its
OWN. Linux gives a device an address it did not bring in two ways, and both are
excluded. A VLAN sub-interface inherits its parent's address, so leaving it in
made a parent's own selector ambiguous the moment ze created a VLAN on it. A
bridge or a bond wears a member's address, so leaving it in did the same the
moment ze put the selected hardware into a bridge the same config file asked
for. The second exclusion reads IFLA_MASTER from the members rather than the
link type, because the type says what a device is and only the membership says
whose address it wears: a bridge with no port keeps the address the kernel gave
it, and still answers for it.

`ze doctor` counts the same population, and reaches it another way. The predicate
takes the backend's interface listing, and the doctor runs on a box whose daemon
may be down, so it reads the relation from sysfs instead: the kernel writes a
`lower_<name>` link into the directory of a device standing on another one, for a
stacked device and for an aggregator that has a member alike, and writes none for
a port or a veth. A doctor that counted every device carrying the address called
a bridged port ambiguous, at error severity, while the daemon bound to it.

<!-- source: internal/component/iface/config_apply.go -- validateSelectors, devicesWithMAC, isStackedDevice, aggregatingDevices -->
<!-- source: internal/component/iface/doctor_linux.go -- netDevicesWithAddress, hasLowerDevice -->
<!-- source: internal/component/iface/dispatch.go -- ResolveDevice -->

## The mapping is published before the apply, not after

`applyAndPublish` is the single entry point every config apply goes through. It
calls `setResolverConfig` and then `applyConfig`, in that order, because the
apply is itself a consumer: the by-name dispatch ops it reaches translate
through the resolver, and so does every consumer reacting to what it does.
Publishing afterwards ran each apply against the mapping of the commit before
it, and the reload path published nothing at all, which left every consumer on
the mapping the daemon booted with until it restarted.

<!-- source: internal/component/iface/config_apply.go -- applyAndPublish -->
<!-- source: internal/component/iface/register.go -- OnConfigure, OnConfigApply and its rollback -->

## Resolution path

`Resolve(name)` translates the logical name through `effectiveOSName(name)`,
which reads the config `os-name` override and falls back to the name itself,
then looks up the OS device. The mapping is published to the resolver from the
iface config-apply path BEFORE the apply runs, together with a reverse map from
OS name to logical names, so a kernel-name monitor event reaches every logical
name bound to it.

<!-- source: internal/component/iface/resolve.go -- setResolverConfig, bindResolverEvents -->
<!-- source: internal/component/iface/config.go -- ifaceEntry.OSName, osNameMap -->

`osNameMap` emits real overrides only. It skips the identity mapping and the
absent leaf, so every configuration where `name == os-name`, and every `ze init`
output, stays a no-op.

A VLAN unit of an entry that carries a selector is published too
(`selectedUnitMap`), keyed by its `<entry>.<vlan-id>` name. The resolver binds
it as `<parent device>.<vlan-id>`, the name the apply gives the VLAN, after
resolving the parent through its own selector, and an unbound parent leaves the
unit unbound and selector-bound, so `ResolveDevice` refuses it rather than
falling back to the literal name. Looking the unit name up literally reached
whatever device carried it, or none: a PPPoE server on `access.100`, a unit of
`ethernet access { os-name veth-bng; }`, never started. Link events reach the
unit through the reverse map for an `os-name` parent, and through the same
not-yet-bound superset the `mac/match` names use for a `mac/match` parent. A
unit of an entry with no selector is not published, because its literal name
already is its device.

<!-- source: internal/component/iface/resolve.go -- selectedUnitMap, unitDeviceFor, logicalsForLocked -->

What a VLAN unit learns from the network is held under that same
`<entry>.<vlan-id>` name, never under the entry's. The DHCPv4 or DHCPv6 client
of `ethernet wan { unit isp { vlan-id 100; } }` runs on `wan.100`: it sends its
messages there, and the leased address and default route go there. The DNS
servers a unit learns, from DHCP or from a Router Advertisement, are recorded
under the name too, so `received-interface [ wan.100 ]` selects them. An
untagged unit uses the entry's own name. Changing the `vlan-id` therefore stops
one client and starts another.

A written `route-priority`, on a unit that also writes `ipv6 accept-ra 2`,
claims the IPv6 default routes of the VLAN and leaves those of the parent alone. That claim uses the logical name as the kernel's, so
it holds only for an entry with no selector.

A reload stops the clients the new config drops before it applies that config.
The apply deletes a dropped VLAN and publishes the new selectors, and a client
that stopped after it had no device to send its DHCPv6 Release from, and left
its address and route on a physical device it could no longer name. When the
apply fails, the previous config's clients start again.

<!-- source: internal/component/iface/register.go -- dhcpUnitKey, reconcileDHCP, writtenRoutePriorities -->
<!-- source: internal/component/iface/learned_state.go -- configuredDHCP, releaseDepartedState -->
<!-- source: internal/component/iface/ra_rdnss.go -- raTarget.key -->

`os-name` applies to matched kinds only. The map is built from `Ethernet`
entries, the physical kind ze matches. Created kinds such as veth, bridge,
tunnel and the `pppoe-client` session device are made by ze under the logical
name, so aliasing them would break creation. A `pppoe-client` is a created kind
that comes and goes: the dialer creates its PPP unit under the list key on each
session through an rtnetlink link of kind `ppp`, and the device disappears when
the session ends. The resolver therefore holds no mapping for it, and the name
resolves only while a session is up. The static plugin learns from the
candidate `interface` section that the name is declared and may be absent
(`iface.DeclaredDynamicNames`). A route through it then waits for the device
instead of being skipped.
<!-- source: internal/component/l2tp/ppp/kernel/devppp_linux.go -- DevPPPSetup -->
<!-- source: internal/component/l2tp/ppp/kernel/created_unit_linux.go -- createOriginalPPPUnit, originalPPPUnitRequest -->
<!-- source: internal/component/iface/declared_dynamic.go -- DeclaredDynamicNames -->

## Cache invalidation rides the monitor events

The cache is keyed by the logical name and the cached ifindex is a hint. Any
`created`, `up` or `down` event for the device drops the entry. RTM_DELLINK
arrives as `down`, so invalidate-on-down covers deletion. There is no deleted
topic to subscribe to.

A rename (`ip link set eth0 name lan0`) keeps the ifindex, and its event has the
new name alone. So an event also drops each entry that has its ifindex under
another name. A `mac/match` name then resolves to `lan0`.

Invalidation happens inside `onLinkEvent` itself, not over a subscriber
channel, so it is never subject to the discard below.

A resolve reads the device without the resolver's lock. If a link event or a
selector change comes during that read, the resolve returns what it read and
caches nothing, so the next resolve reads the device again.

<!-- source: internal/component/iface/resolve.go -- resolveCaptured, publish -->
<!-- test: internal/component/iface/resolve_test.go -- TestResolveDoesNotCacheAReadAnEventOvertook, TestOvertakenResolveKeepsTheNewerBinding -->

A `created` or `up` event also wakes every `mac/match` name that does not
currently know its device, and that set is how a freshly appeared device
reaches a binding it was never bound to. It is deliberately a superset of the
names whose selector equals the device's MAC: knowing which ones match means
reading the MAC, and the only way to read it here is a backend call on the
monitor's read loop, which the event bus forbids a subscriber to make. Each
woken name re-resolves and reaches the same answer. The set is empty in the
steady state, because a successful resolve caches its binding.

<!-- source: internal/component/iface/resolve.go -- recordBinding, cache invalidation, logicalsForLocked -->

## Event reality differs from the older prose

Events are emitted under `ifaceevents.Namespace` with the types `created`,
`up`, `down` and `addr-*`. They are not the `iface.Topic*` string constants.
The payload delivered to an in-process subscriber is a JSON string: the monitor
marshals the payload and emits the string, so a `Subscribe` handler unmarshals
it. Verify a claim about the event stream against `monitor_linux.go`.

<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- event emission and payload marshalling -->

The resolver fan-out sends non-blocking under its own mutex, the same lock
`cancel` holds when it closes a channel, so there is no send-on-closed race. A
full subscriber channel loses its OLDEST buffered event, never the one that
just arrived, so no subscriber can be left believing the wrong final state.
Each discard is logged, and counted for the interface in `ze_interface_events_total`
with `about="link"` and `result="resolver-dropped"`.
`docs/architecture/iface/management.md` carries why that direction matters. An
empty `default:` branch is refused by the pretool hook.

<!-- source: internal/component/iface/resolve.go -- sendLatest, onLinkEvent -->

## The consumer side is a standing gate, not a one-time migration

`internal/le/arch/ifaceresolution.Answer` rejects new direct kernel name resolution
outside its allowlist. It runs as a `./le verify current` stage through
`stagesForMode`, and the allowlist records every legitimate direct-resolution
site.

<!-- source: internal/le/arch/ifaceresolution/ifaceresolution.go -- Answer -->
<!-- source: internal/le/verify/engine/run.go -- RunMode, RunPart -->

The gate proved load-bearing: the VPP tunnel, mirror and LCP files had to pass
it. A consumer that needs interface identity imports iface, which is an
accepted infrastructure dependency.

## Migrating a consumer couples its tests to a backend

Once a consumer calls `iface.Resolve` or `iface.Addresses`, its Linux
integration tests fail at open with "no backend loaded" unless they call
`iface.LoadBackend("kernel")` inside the netns before the first resolve.

Production loads a backend only when the config has an `interface { }` block.
A consumer that can run without one (an OSPF-only, IS-IS-only or LDP-only
config) calls `iface.EnsureBackend` before its first read. That loads the
build-time default and does nothing when a backend is already loaded. The
daemon's `show interface` and `show interface scan` call it too, so they list
the host's interfaces on such a config, as `ze show interface` does in the
caller's own process. A backend loaded this way stays loaded until the daemon
stops or a config selects another, so every later reader finds it. A static or
kernel FIB route whose next hop names an interface is one such reader:
`iface.CheckResolvable` and `iface.ResolveLinuxIndex` refuse that name while no
backend is loaded, and resolve it when the route is next tried after one is. After a restart the name is
refused again until something loads a backend.

<!-- source: internal/component/iface/backend.go -- EnsureBackend -->
<!-- source: internal/component/iface/cmd/show_interface.go -- ensureShowBackend -->

`AddrInfo` carries `LinkLocal`, set by `classifyAddresses`, so a consumer
splits IPv4, IPv6 link-local and IPv6 global with no re-parsing.
`classifyAddresses` is pure and host-testable.

`iface.ReadAddressState` returns the same classified addresses with the
operational state (`iface.LinkStateUp` or `iface.LinkStateDown`) the backend
reported in the same call. The two are not one instant: the kernel backend reads
the link (`RTM_GETLINK`) before the addresses (`RTM_GETADDR`), so a device set
down between the two reads up with its addresses already gone. A consumer that
must judge an address change against the link uses a link state read at or after
the address read, which a second call provides, because a link event can reach a
subscriber after the kernel has already acted on the change: the DHCPv6 client
tells an address deleted by a failed DAD from one deleted with a device set down
this way. A failed address read is an error, never an empty list, and a backend
that does not read addresses answers `iface.ErrAddressesNotReported`.

The DAD outcome is a separate fact. `AddressState.DADReported` (from
`InterfaceInfo.DADReported`) is true only when the backend reports each IPv6
address's DAD state in `Tentative` and `DADFailed`. The kernel backend does,
from `IFA_F_TENTATIVE` and `IFA_F_DADFAILED`. The VPP backend reads addresses
with `ip_address_dump` per family and overlays live VPP v26.06 `ip6_dad_event`
state tracked by `dadTracker` while `StartMonitor` has enabled `ip6_dad`,
setting `DADReported` true only while DAD monitoring is active; whenever DAD
monitoring is inactive or VPP refused `ip6_dad` setup, it answers `DADReported`
false. Where `DADReported` is false, an address with neither flag says nothing
about DAD, and no consumer may read it as unique.
<!-- source: internal/plugins/iface/netlink/show_linux.go -- GetInterface, addrList -->
<!-- source: internal/plugins/iface/vpp/query.go -- GetInterface, GetLink, fillAddresses, addrInfoOf -->
<!-- source: internal/plugins/iface/vpp/dad.go -- dadTracker, startDAD, handleDADEvent -->


## Native access custody

`ResolvePreparedAccess` keeps the selected backend generation and the native
birth read with the binding. Its native VLAN capability retains the creator's
original resource and transport. It checks generation again before publication
and releases an unpublished lease if resolution crossed a backend replacement.
Unsupported physical or preexisting access remains a read-only discovery
binding, and `BorrowNativeVLAN` answers why it cannot authorize a native change.
<!-- source: internal/component/iface/native_access.go -- ResolvePreparedAccess, PreparedAccess.BorrowNativeVLAN -->
