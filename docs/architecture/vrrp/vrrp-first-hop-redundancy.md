# VRRP: First-Hop Redundancy

First-hop redundancy for ze interfaces. RFC 9568 (VRRPv3) is the default and
RFC 3768 (VRRPv2) is opt-in for keepalived interop. IPv4 and IPv6 are both
supported, with virtual-MAC failover: a per-group macvlan carrying
`00:00:5e:00:01:{vrid}` for IPv4 and `00:00:5e:00:02:{vrid}` for IPv6.

Config lives under the interface unit, in Junos and Nokia style:
`interface <type> <name> unit <u> ipv4|ipv6 vrrp group <name> { vrid ...; ... }`.

The dataplane recipe that makes the virtual MAC own the VIP is a separate page:
[VRRP virtual-MAC dataplane](vrrp-macvlan-vmac-dataplane.md).

## Why the codec was written from the RFC tables alone

VRRP is a wire protocol, so RFC correctness and keepalived interop both had to be
right. Two reference implementations were read for architecture shape, holo-vrrp
and uvrrpd. Each gets v3 interval adoption, skew arithmetic, or checksum details
wrong, and they get them wrong independently. The FSM and the codec were
therefore written from the `standards/rfc/short/` tables only, and every verified reference
bug became a negative test.

## Layers

<!-- source: internal/plugins/vrrp/vrrp.go -- plugin package layout -->
<!-- source: internal/plugins/vrrp/yang/self_containment_test.go -- TestVRRPConfSchemaInheritsParentBackendGates -->

| Layer | Package | Content |
|-------|---------|---------|
| Packet codec | `internal/plugins/vrrp/packet` | value-type `Advertisement`, `WriteTo(buf, off) int` plus `FillChecksum`, IHL-aware `StripIPv4Header`, a 13-row ordered receive-validation ladder, typed `Err*` mapped by `Reason(err)` to the `ze_vrrp_packet_errors_total{reason}` labels, zero-allocation decode on the happy path, a fuzz target. No sockets. The BFD packet package was the in-repo shape model |
| FSM | `internal/plugins/vrrp/fsm` | pure, single-threaded, actions-as-values over a closed set of 11 actions. It emits ordered action slices. Injected `clock.Clock`, `sim.FakeClock` in tests. Timer generations reject a stale fire |
| Dataplane | `internal/plugins/vrrp/dataplane_linux.go` | the macvlan ARP-ownership recipe. iface holds a generic owned-macvlan registry (`RegisterOwnedMacvlan`, `MacvlanSpec`) parallel to its address-owner registry, and the kernel backend creates the device |
| Transport | `internal/plugins/vrrp/transport` | per-instance raw proto-112 sockets, plus the gratuitous ARP and unsolicited NA announcers that move traffic on promotion. Owns `doctor-vrrp-raw-socket` and five `ze_vrrp_*` wire-counter series |
| Plugin | `internal/plugins/vrrp` | registration, YANG augments, extract-only config walk with a cross-leaf verifier, instance manager, show and clear, engine-owned state telemetry, events, `doctor-vrrp-config-invalid` |

The engine is the sole executor of FSM actions and the sole owner of
`clock.Timer`s. Nothing in core and nothing in iface holds the string "vrrp".

FSM state values come from local transitions, not advertisements. State dispatch,
string rendering and telemetry treat unnamed states as internal BUGs. Zero
remains Initialize; stale-event handling and named state output are unchanged.

<!-- source: internal/plugins/vrrp/fsm/fsm.go -- New, setState, Handle, State.String -->
<!-- source: internal/plugins/vrrp/vrrp.go -- ViewState -->
<!-- source: internal/plugins/vrrp/telemetry.go -- stateValue -->

## Decisions

### The v3 IPv4 checksum form is a per-group setting

<!-- source: internal/plugins/vrrp/packet/checksum.go -- ChecksumMode, pseudoSumFor, FillChecksum, verifyReceived -->
<!-- source: internal/plugins/vrrp/groups.go -- parseChecksumMode, validateGroup -->

RFC 9568 Section 5.2.8: "For the IPv4 address family, the checksum calculation
only includes the VRRP message starting with the Version field and ending after
the last IPv4 address (refer to Section 5.2)." RFC 5798 Section 5.2.8 also
covered an IPv4 pseudo-header (source, destination, zero, protocol 112, VRRP
length).

A VRRPv3 IPv4 group computes the RFC 9568 message-only checksum by default. The
`checksum rfc5798-compatible` leaf switches the group to the RFC 5798
pseudo-header form. keepalived 2.3.1 computes and requires that form and
rejects the message-only one with "Invalid VRRPv3 checksum", as does the rest of
the pre-RFC 9568 deployed base, so a group that shares a segment with them
needs the leaf. The `vrrp-mastership-keepalived` interop scenario and the QEMU
keepalived lab both run with it.

Receive accepts only the configured form. An advertisement carrying the other
form fails the checksum row of the receive ladder and is counted under the
`checksum` packet-error reason. An earlier design sent the pseudo-header form
and accepted both, so a message-only advertisement whose checksum was wrong was
kept whenever its pseudo-header sum matched; one form per group removes that.

The mode travels with the group spec into the advertisement parameters
(`AdvertParams.Checksum`) and the receive lookup (`packet.Local.Checksum`), so a
reconfigure changes both sides on the next advertisement. The zero value
`ChecksumUnspecified` is never produced by the parser: `FillChecksum` panics on
it and receive refuses every v3 IPv4 packet under it.

IPv6 includes the RFC 8200 Section 8.1 pseudo-header in both RFCs, so the leaf
exists only for IPv4 groups. VRRPv2 uses no pseudo-header, per RFC 3768 Section
5.3.7, and refuses `checksum rfc5798-compatible`.

### GTSM on receive

<!-- source: internal/plugins/vrrp/transport/backend_linux.go -- TTL and hop-limit checks -->

Adverts are sent and checked with TTL or hop limit 255. Each instance opens a
multicast receive socket bound to the MACVLAN (joined to `224.0.0.18` or
`ff02::12`, because Linux redirects same-VMAC peer multicast frames to the
PRIVATE macvlan and consumes the parent's copy) plus a unicast receive socket
bound to the PARENT without a multicast join (delivering non-multicast adverts
addressed to the parent's primary address, such as keepalived `unicast_peer`).
The transmit socket is bound to the MACVLAN, so frames leave with the virtual
MAC.

### Owner auto-detection forces the effective values

<!-- source: internal/plugins/vrrp/groups.go -- owner detection, effective priority -->

RFC 9568 Section 5.2.4 mandates priority 255 for the address owner. Ze forces
priority 255 and `accept-mode true` when it detects an owner, rather than
rejecting an operator-set priority. A group stanza is then portable between the
owner box and the backup box. Show output reports priority and effective priority
separately, so the forcing is visible.

### VIP address-owner strings are per-instance

<!-- source: internal/plugins/vrrp/instance.go -- owner string per macvlan device -->
<!-- source: internal/component/iface/address_owner.go -- UnregisterOwnedAddresses, staleIfaces -->

The owner string is `vrrp:<macvlan-device>`, not a single shared `vrrp` owner.
`UnregisterOwnedAddresses(owner)` drops the owner from EVERY interface, and it is
the only populator of `staleIfaces`, which is the only kernel-prune path for a
device with no YANG desired state. A shared owner could therefore not drop one
instance's VIPs without dropping every instance's.

### Metric labels are `{device,group,vrid,family}`

<!-- source: internal/plugins/vrrp/telemetry.go -- metric label set -->

A logical interface is not unique per virtual router. `uplink` and `uplink.100` can
each host vrid 10 in one family, and `{interface,vrid,family}` collapses them
onto one series. `device` is the unit's OS device. Kernel-facing state hangs off
the device, never off the bare parent.

### The virtual router lives on the RESOLVED device

<!-- source: internal/plugins/vrrp/groups.go -- parentDevice, UnitDeviceName, unitVLANID -->
<!-- source: internal/plugins/vrrp/engine.go -- apply, the binding step -->

An operator pins an interface to a NIC with `mac/match`, or aliases it with
`os-name`, and the virtual router belongs on the device that selector answers.
RFC 9568 Section 7.3 puts the virtual MAC on the interface the virtual router
protects, so building it on a device that merely shares the interface's name is
not a degraded VRRP: the protected address fails over to a router that cannot
carry it.

Binding happens in `engine.apply`, once per group per apply, through
`iface.ResolveDevice`. That is the same answer the by-name dispatch ops take, so
VRRP is a consumer of the shared resolution rather than a second route to it.
The macvlan parent, the per-device sysctls, the transport's parent and the
readiness probe all read `GroupSpec.ParentDevice` afterwards, so one resolution
feeds every kernel-facing value.

Extraction stays pure and leaves `ParentDevice` empty: `ze config validate` and
`ze doctor` judge the configuration and must not need the selected NIC to be
present. `GroupSpec` therefore carries the unit's `VLANID` as the config fact it
is, and the VLAN suffix is composed onto the resolved device at binding, because
both backends name a VLAN netdev after the parent they are handed.

A binding outcome MAY create a virtual router and MAY move one. It MUST NOT
destroy one: only the config removing a group tears its instance down.
`ResolveDevice` refuses on any resolution failure once the name carries a
selector, and "the backend is not loaded" and "the interface listing failed" are
among them, so an error does not mean the device is gone. Acting on it as though
it did turns one transient netlink read into an outage, because the resolver cache
is dropped on every iface apply: the group resigns, and it is down until a later
attempt of the worker ([below](#a-group-starts-when-the-commit-has-ended)) finds the
device. The device actually disappearing is handled by `parentReady` and
`watchLinks`, which stand the router down and start it again with no commit. The
worker watches the same card, and rebuilds the group when another device took its place
([A group follows its network card](#a-group-follows-its-network-card)).

So a selector that answers no device, or more than one, keeps a group that is
NOT running out of the desired set, and no macvlan, socket or sysctl of it
reaches any device. A group that IS running keeps the device it is bound to, and
the rest of the operator's edit still lands on it.

A group whose device CHANGES between applies is rebuilt rather than reconfigured
in place, because its macvlan, its sockets and its sysctls all hang off the old
device and reconfigure touches none of them. The rebuild BUILDS the replacement
before it releases the predecessor: `create` splits into `build`, which makes
everything and stores nothing, and `start`. That ordering is load-bearing rather
than tidy. `reconcileOwnedDevices` fails fast on the first owned device that the
kernel refuses, so one unrelated device times this group's `waitDevicePresent` out, and
releasing first would let that destroy a working virtual router -- the same
outage the rule above forbids, arriving through the one path that
still calls `teardown` for a binding reason. The replacement's macvlan is named
from the NEW parent's ifindex, so it cannot collide with the one still in place.

One move is the exception, and it releases first. A transport instance is keyed
`{parent name, vrid, family}` while the macvlan is named from the parent's
ifindex, so a netdev REPLACED under a name that did not change -- a card that
re-enumerates, a driver that reloads, a VLAN device an iface apply recreates --
moves the macvlan and leaves the transport key where it was. A replacement built
first would open over the running instance's key, and the transport overwrites
that entry without shutting the displaced sockets down, so the teardown that
follows closes the replacement instead. The group would then hold sockets that
are shut while every surface reported it running. Releasing first destroys
nothing that still works there: the netdev the running instance is bound to no
longer wears that name.

<!-- source: internal/plugins/vrrp/engine.go -- apply, build, start, teardown -->

**Two groups can want one macvlan**, because its name holds the number of the card and the
VRID. This is the case when an interface gets another name on the same card, when a group
gets another name, and when two groups exchange their VRIDs. The registration of the macvlan
then goes from the old group to the new one and is never given back in between
(`deviceHandover`): a pass of the interface component that misses it deletes the macvlan
under the sockets of the new group, which hears no peer then and declares itself Active. The
old group runs until Ze builds the new one, and its sockets close before the new ones open. A
registration that no group took goes at the end of the apply. When two interfaces of the
configuration are one card and both ask for one VRID, the group that runs keeps the macvlan
and the other one waits with the reason.

An apply leaves a group alone whose settings did not change. The state machine takes each
configuration that it gets as a change, so a retry for one group would start the
Active_Down_Timer and the preempt delay of every other Backup again, and a Backup would never
take over.

<!-- source: internal/plugins/vrrp/engine.go -- deviceHandover, claimDevice, reconfigure -->
<!-- source: internal/plugins/vrrp/groups.go -- GroupSpec.Equal -->
<!-- test: internal/plugins/vrrp/devicehandover_test.go -- TestVRRPHandsTheDeviceToARenamedInterface -->
<!-- test: internal/plugins/vrrp/groupretry_test.go -- TestVRRPRetryLeavesABackupAlone, TestVRRPRetryLeavesThePreemptDelayAlone -->

### A group starts when the commit has ended

<!-- source: internal/plugins/vrrp/groupkeeper.go -- groupKeeper, registerGroupHandlers, run, pass -->
<!-- source: internal/plugins/vrrp/backend.go -- applyGroups, groupResult -->
<!-- test: internal/plugins/vrrp/groupkeeper_test.go -- TestVRRPAppliesWhenTheCommitIsAccepted, TestVRRPReceiptsOfTwoCommits -->

What a virtual router does is seen by other routers. A group that resigns hands the
address to a peer, and no undo takes that back. Its device also cannot come inside a
commit, because the interface component makes registered devices when no commit is open.
So VRRP changes no group before Ze accepted the commit, on the kernel and in VPP alike.

`groupKeeper` holds the groups of the configuration that Ze accepted last, and a list of
the commits that are open, the oldest first.

| Callback | What VRRP does |
|----------|----------------|
| `OnConfigure` | Starts the groups in place, and keeps them as the accepted ones |
| `OnConfigApply` | Adds the new groups to the list, with no ID yet |
| `OnConfigCommitted` | Puts the transaction ID on the last entry |
| `OnConfigRollback` | Puts the ID on the last entry and drops its groups. The entry stays, because other plugins have not put their configuration back yet |
| `OnConfigComplete`, accepted | The groups of that entry become the accepted ones. The entry goes, with each one before it |
| `OnConfigComplete`, refused | The entry goes |

A receipt finds its entry by the ID, because two commits can be open: a commit B can
apply before the receipt of a commit A arrives, and the receipt of A can come last. A
receipt with an ID that is not in the list changes no group.

One worker brings the running groups to the accepted ones, and it does nothing while the
list has an entry. It starts when the list becomes empty and when the network card of a group
comes or goes, and for a group that failed it
tries again after 1 second, then at a delay that doubles to 30 seconds. When Ze could not
undo a refused commit, its entry stays. The running groups go on, no group starts, and the
next commit tries the undo again.

The set of groups has one writer. The engine holds the lock that the receive path needs
only while it changes the map, and never while it waits for a device or for an instance
to stop. The other groups hear their peers meanwhile, `show vrrp` answers, and a stop of Ze
or a new commit ends the wait. A group whose device did not come gives its registration back.

Each pass answers for each group. `doctor-vrrp-group-waiting` names an accepted group that
does not run as the configuration says, with the last answer. It also names a group that the
configuration no longer has and that can still serve its address. A commit is not refused for
such a group. In VPP this holds too: a VPP that refuses a group does not refuse the commit,
and the worker repeats. While Ze has lost its connection to VPP, the interface component refuses
a commit that changes an interface, and a group is a part of one. So such a commit reaches VRRP
only when Ze has had no connection to VPP yet, or when VPP goes after the interfaces applied.

### A group follows its network card

<!-- source: internal/plugins/vrrp/cardwatch.go -- cardWatch, groupCards -->
<!-- source: internal/plugins/vrrp/groupkeeper.go -- run, cardMissing, owesRetry -->
<!-- test: internal/plugins/vrrp/cardwatch_test.go -- TestVRRPRebuildsOnAReplacedCard, TestVRRPGroupWaitsForItsCard, TestVRRPCardEventsLeaveAHealthyGroupAlone -->

An instance watches its card only to stand down and to start again. It cannot rebuild itself,
because its macvlan and its sockets belong to the engine. So the worker has one more watch,
over the interfaces of all accepted groups and the names of their VLAN devices. An event only
starts a look (`cardsMoved`): where does each group belong now, and is its macvlan still the
device that its sockets are on? When one answer is another than at the last pass, the same pass
runs as at the end of a commit. The name of the macvlan has the kernel number of the card in it,
so another card under the same name composes another macvlan.

| What the look finds | What the pass does |
|-----------|--------------------|
| The card is another device | Rebuilds the group on it, old sockets first when the name is the same |
| The macvlan was made again under its name | Rebuilds the group on it. The kernel index of the macvlan says so |
| The card is gone | Keeps the instance, which stands down by itself, and gives the finding |
| The card comes for a group that never ran | Creates the group |
| Nothing changed | No pass: no timer starts again, and no advertisement goes out |

The look is a step of its own because Linux reports the card for each macvlan that comes or
goes. A group whose sockets do not open makes and deletes its macvlan at each attempt, so a pass
for each event would try it every second without end. Its retry keeps its own delay.

An instance MUST NOT run on sockets whose device is gone (`instance.misplaced`). Its own watch
finds a new card by name before the worker looks, and it would hear nobody there and declare
itself Active, within a third of a second at an interval of 100 ms. It stays in Initialize until
the worker builds the group again, also while an open commit holds the worker.

The worker rests for 1 second after a look that an event started (`cardLookRest`), and the events
of that second get one look together. A router that gets thousands of devices, or whose links
flap, so compares its groups once a second at most. The end of a commit does not wait for the
rest. Every 30 seconds it looks with no event (`cardLookInterval`), because the link monitor of
the kernel can lose messages.

A group whose card is missing waits for a look, and arms no retry. A card that could not be read
is another case: the worker tries it again after a delay. `ErrInterfaceNotFound` of the interface
component tells the two apart. A registered driver finds its interfaces in each `Apply`, so in
VPP each event starts a pass.

Two parts of this belong to the interface component. Its pass deletes the macvlan of the old
card before it makes the new one, and leaves out a macvlan whose card is missing
([Plugin-Owned Devices](../../features/interfaces.md#plugin-owned-devices-macvlan)). And
switching a new card on is not the work of VRRP: a group on a card that is down waits for it
as for any link that is down.

### A commit that moves the interfaces between the kernel and VPP interrupts a group

<!-- source: internal/component/iface/backend_switch.go -- takeBackend, switchBack -->
<!-- source: internal/plugins/vrrp/backend.go -- applyGroups -->
<!-- test: internal/le/test/deployment/vppvrrp_enters_vpp_integration_linux_test.go -- TestVRRPMovesToVPPInOneCommit -->
<!-- test: internal/le/test/deployment/vppvrrp_leaves_vpp_integration_linux_test.go -- TestVRRPFollowsTheCardBackToLinux -->

One commit moves a group to the other data plane, and the operator makes no second one. The
group is away in between, because nothing of it can run on both sides:

| The commit goes | What ends the group | When it runs again |
|-----------------|---------------------|--------------------|
| From the kernel to VPP | The interface component deletes its macvlan before it leaves the kernel backend ([why](../../features/interfaces.md#plugin-owned-devices-macvlan)) | The worker gives it to VPP when the commit has ended |
| From VPP to the kernel | VPP stops | The worker builds it on the card in Linux when the commit has ended |

On the way to VPP the macvlan goes before VRRP stops the group. So the advertisement with
priority 0 has no device to leave by, and a peer takes over after its Active_Down_Interval. The
group can only be stopped first by a resignation inside the commit, and no undo takes that back.

A commit that changes the backend and is then refused interrupts the group too. The interface
component makes the macvlan again on its way back, and the worker rebuilds the group on it when
the receipt comes.

### The YANG group list is keyed by operator name

<!-- source: internal/plugins/vrrp/register.go -- config verifier, duplicate vrid rule -->

The list key is the operator's name and `vrid` is a mandatory leaf. This matches
ze's `list peer { key "name" }` convention and lets a vrid be renumbered without
the tree seeing a new object. The cost is one rule that a keyed-by-vrid shape got
for free: two groups on one unit and family MUST NOT share a vrid. The plugin
verifier enforces it.

### Milliseconds internally, wire units only in the codec

<!-- source: internal/plugins/vrrp/fsm/timers.go -- skew and master-down arithmetic -->

Every internal interval is milliseconds. The conversion to v3 centiseconds and v2
whole seconds happens only in the codec. That kills the seconds/centiseconds/
milliseconds confusion class, which is the source of holo-vrrp's 100x bug.

Computed durations are `time.Duration` nanoseconds, not integer milliseconds. A
valid v3 skew is sub-millisecond: priority 254 at a 10 ms interval gives
78.125 us, and an integer-millisecond field truncates it to zero. Multiply before
you divide, and divide last.

### One FSM goroutine per instance

<!-- source: internal/plugins/vrrp/engine.go -- per-instance dispatcher -->

The manager keys instances by (parent, unit, family, vrid). One multiplexed loop
was rejected: the injected-clock and per-instance-timer contract wants one
goroutine per instance. The instance count is bounded by config.

Two more goroutines serve all instances. One publishes the dataplane filters that the
firewall did not take ([why it is not the instance's own](vrrp-macvlan-vmac-dataplane.md#a-filter-the-firewall-did-not-take-waits-and-is-tried-again)).
The other starts, changes and stops the groups ([when](#a-group-starts-when-the-commit-has-ended)).
They are two, because a publish and a wait for a device would hold each other up.

### The macvlan lives for the instance, not for mastership

<!-- source: internal/plugins/vrrp/instance.go -- create and delete of the macvlan -->

The macvlan is created at instance CREATE and deleted at instance DELETE. VIP
install is the only kernel action on the transition to Master, together with the
gratuitous ARP and unsolicited NA burst. Failover latency is therefore one
address-registry call.

### The virtual addresses are stated by registration

<!-- source: internal/plugins/vrrp/register_interface_use.go -- init, writtenGroups, virtualAddressValues -->
<!-- source: internal/core/networkinstance/address_source.go -- AddressSource, RegisterAddressSource -->
<!-- test: internal/plugins/vrrp/address_source_test.go TestVRRPStatesItsVirtualAddresses -->

A `virtual-address` is an address of this router that no interface section holds. VRRP
registers a `networkinstance.AddressSource`, which answers each virtual address of a
configuration with its interface, its unit and the path of its group. A check that asks
which addresses the router has therefore finds them, and names no feature. The commit
check of BGP is the reader today
([a commit that removes an address BGP uses](../bgp/interface-event-reactions.md#a-commit-that-removes-an-address-bgp-uses)).

VRRP registers no operation decomposer, so the plan of a commit holds no operation for
a virtual address. A commit that moves one from a group to another is accepted, and it
stops no session that is bound to the address.

### VPP data plane and exact-or-reject backend dispatch

<!-- source: internal/plugins/vrrp/backend.go -- RegisterBackend, validateForBackend, backendHost -->
<!-- source: internal/plugins/vrrp/yang/ze-vrrp-conf.yang -- vrrp containers inheriting parent ze:backend gates -->
<!-- source: internal/component/config/backend_gate.go -- walkBackendFeaturesTree -->
<!-- source: internal/plugins/vrrp/vpp/register.go -- VPP VRRP backend and RoleFeature registration -->
<!-- source: internal/plugins/vrrp/vpp/verify.go -- Verify -->
<!-- source: internal/plugins/vrrp/vpp/translate.go -- TranslateGroup, VPPStateToFSM -->
<!-- source: internal/plugins/vrrp/vpp/register_startup.go -- vrrp_plugin.so startup feature and doctor-vpp-vrrp-plugin -->
<!-- source: internal/plugins/vrrp/vpp/interface_roles.go -- interfaceRoleUsages -->
<!-- source: internal/plugins/vrrp/vpp/ops.go -- vrrpOps, goVPPvrrpOps -->
<!-- source: internal/plugins/vrrp/vpp/driver.go -- Driver, VrrpVrEvent monitor, VrrpVrDump readback -->
<!-- test: internal/plugins/vrrp/backend_test.go -- TestBackendRegistrationAndHostDispatch -->
<!-- test: internal/plugins/vrrp/vpp/driver_test.go -- TestVPPVRRPDriverApplyUpdateDeleteUndo, TestVPPVRRPEventsAndShowReadback -->
<!-- test: internal/plugins/vrrp/vpp/vrrp_deployment_integration_linux_test.go -- TestVPPVRRPDeployment -->
<!-- source: test/vrrp/vrrp-doctor-fires.ci -- VRRP config-sanity and dataplane mismatch doctor checks -->

`ze-vrrp-conf.yang` attaches `container vrrp` with no `ze:backend` override of
its own, so `walkBackendNode` inherits each enclosing parent interface list's
gate (`ethernet`, `bond`, and `dummy` accept both `kernel` and `vpp`; `veth` and
`bridge` remain kernel-only under `vpp`).

`internal/plugins/vrrp` exposes a package-local backend seam (`RegisterBackend`,
`Driver`, `VerifierFn`, `BackendDeps`) with zero `vpp` or `govpp` imports and
keeping `internal/component/iface` and `internal/plugins/iface/vpp` free of VRRP
code. When built with both `ze_vrrp` and `ze_vpp` (`feature-gates.txt` emits the
compound `ze_vrrp && ze_vpp` import), `internal/plugins/vrrp/vpp` registers:

- **Exact-or-reject verifier (`verify.go`):** Refuses `version 2` (VPP
  implements VRRPv3 only), IPv4 `checksum rfc9568` (VPP `vrrp_adv_csum` computes
  RFC 5798 pseudo-header checksums on both IPv4 and IPv6, requiring explicit
  `checksum rfc5798-compatible`), and `preempt-delay-seconds > 0` (`vrrp.api` has
  no hold-down timer). When built without `ze_vpp`, `validateForBackend("vpp")`
  fails closed naming `interface backend vpp` and `ze_vpp`.
- **Startup feature and roles (`register_startup.go`, `interface_roles.go`):**
  Declares `vrrp_plugin.so` and all 11 used `binapi/vrrp` messages (verified by
  `TestBackendPluginAPIsAreDeclared` and live `CheckCompatiblity`) plus
  `doctor-vpp-vrrp-plugin` and `vpp.RoleFeature` protection for active VRRP
  units.
- **Scripted `vrrpOps` driver (`ops.go`, `driver.go`, `translate.go`):** Keys
  virtual routers by `(SwIfIndex, VrID, IsIPv6)`, judges each group alone (below),
  handles VPP restarts via `incarnation.Tracker` +
  `iface.FollowDataplaneRestored`, drains `WantVrrpVrEvents` on one long-lived
  goroutine to drive `ze_vrrp_state` / `ze_vrrp_transitions_total` /
  `vrrp:state-change`, and answers `show vrrp` / `show vrrp | statistics` from
  live `VrrpVrDump`.

#### VPP gets each group alone

<!-- source: internal/plugins/vrrp/vpp/driver.go -- Apply, reconcileLocked, addLocked, deleteVR, goneFromVPP, restoreAccepted -->
<!-- source: internal/plugins/vrrp/backend.go -- ApplyError, driverReport -->
<!-- test: internal/plugins/vrrp/vpp/driver_groups_test.go -- TestVPPDriverJudgesEachGroupAlone, TestVPPDriverRemovalIsDoneWhenVPPHasNoGroup -->
<!-- test: internal/plugins/vrrp/backend_groups_test.go -- TestVRRPRetriesAGroupThatVPPRefused -->

`Driver.Apply` takes three steps, and a group that fails stops none of them:

1. It removes each group that the configuration no longer has. That resolves no name.
2. It resolves each group of the configuration. One that cannot be resolved is left out
   with its reason, and when it runs, it stays as it is.
3. It adds or replaces each of the others. One that fails takes back its own parts alone.

So a commit that edits `gateway` and adds `cameras` leaves `gateway` running with its new
values when VPP refuses `cameras`. The driver answers with an `ApplyError`, which names
each group that VPP did not take or did not remove, and `driverReport` gives each group
its own result. The worker repeats the apply, and the repeat does not touch a group that
runs as configured.

A VPP that does not answer is the exception. Each request to it costs the full time limit
(`ze.vpp.reply-timeout`), so the apply ends at the first one, and every group gets that
reason. The same holds while Ze has no connection to VPP. The driver forgets nothing then:
the process can be the same one on the next connection, and its groups never stopped. It
gives every group again only to another process, or to one that it cannot identify.

A removal is done when VPP no longer has the virtual router or its interface. The
interface component acts first in a commit, so a bond that is deleted together with its
group is gone when the driver removes the group, and a bond that is made again has
another `sw_if_index`. What VPP answers to the removal there is not documented. After any
refusal the driver therefore asks VPP which virtual routers and which interfaces it has.
A removal stops the virtual router first. So when it fails, the driver no longer counts the
group as running, and it starts the group again when the configuration takes it back.

The driver removes virtual routers that it does not know: on its first apply to a VPP
process, and after VPP did not confirm that the part of a failed group is gone.

A VPP that restarts gets every group that Ze accepted last, also one that the earlier VPP
refused. When a group fails in that return, the driver calls `BackendDeps.RetryGroups`.

Two things stay as VPP makes them. A group that VPP refuses to remove serves its address
until a later attempt works. And VPP cannot change a virtual router in place, so a change
is a removal and an addition: when the addition fails, the group is gone until a later
attempt works.

VPP reports a change of state only to a subscription that is open. So after each new one the
driver reads the virtual routers once (`readStatesLocked`), and a state that differs takes the
path of an event, to `ze_vrrp_state` and the event bus. An event that came meanwhile wins.

### Priority tracking reads one state, and dispatches only on a change

<!-- source: internal/plugins/vrrp/instance.go -- evaluateTracking, watchDevices -->
<!-- source: internal/plugins/vrrp/groups.go -- EffectivePriority -->

`track interface <name> priority-decrement <n>` lowers the priority a group
advertises while that interface is down. Four properties carry it.

**One watch covers the parent and every tracked interface.** `watchDevices`
derives the sorted, deduplicated device set from the spec, and `watchLinks`
subscribes to all of them and fans their events into one channel. The parent and
the tracked interfaces are watched for the same reason, and a tracked interface
CAN be the parent, so a merged watch removes a second select arm and a double
subscription. `reconfigure` compares the set before and after a commit and
signals `rewatch` when they differ, so an interface a commit starts tracking is
watched from that commit.

**The decrement enters at one point.** `EffectivePriority` takes the summed
decrement and returns the priority the FSM runs with. Its owner branch runs
first and returns 255 unchanged (RFC 9568 Section 5.2.4), so tracking can never
lower an address owner even for a spec built without passing the verifier. Its
floor is 1, never 0: the same section keeps a Backup in 1-254 and reserves 0 for
the Active router that stopped participating. The argument is a `uint16` because
16 entries of 254 do not fit a `uint8`.

**Only a CHANGED down set dispatches.** `evaluateTracking` re-reads every
tracked interface and rebuilds the set that is down. It dispatches
`fsm.ConfigUpdated` only when that set moved, because `masterConfigUpdated`
sends an advertisement at once, and the watch fires for every event on every
watched device. Dispatching unconditionally would put an advertisement on the
wire for each link event the segment produces. The FSM takes no new event and no
new action: a tracked change is an ordinary config change.

**A name that resolves to no device counts as DOWN.** `linkUp` returns the
resolver's error rather than folding it into false, and the instance applies the
decrement and logs the error at Warn. An uplink Ze cannot find is not carrying
traffic, so reading the failure as "up" would be a zero value that looks like an
answer (`ai/rules/principles.md`). The cost is that a typo lowers this router's
priority for good, which is why the log line names the tracked interface.

Tracking is refused on the address-owner group at verify (`validateGroup`)
rather than accepted and ignored: a group that reports tracking in `show
configuration` and never lowers its priority reads to an operator as a failover
that silently never happens.

### A panic costs one advertisement or one virtual router

<!-- source: internal/plugins/vrrp/transport/backend_linux.go -- linuxInstance.receive -->
<!-- source: internal/plugins/vrrp/transport/panic_guard.go -- receiveGuard -->
<!-- source: internal/plugins/vrrp/panic_guard.go -- rxLoop, serveAdvertisements, restartAfterDefect, newAdvertPanicTasks -->

Advertisements are input a peer controls, and two goroutines handle them. Each
runs its work as a task under a `taskguard` boundary, so a panic there, which
is always a Ze defect, is logged at ERROR with the virtual router it hit,
counted in `ze_task_panics_total{component="vrrp"}`, crash-recorded, and the
goroutine enters its task again. The process keeps running.

Both guards log through the logger the plugin installs at each start
(`slogutil.Follow`), never through one of their own, so
`request log level vrrp <level>` governs their lines as it does every other
VRRP line. Each `slogutil.Logger("vrrp")` call registers a new level for the
subsystem, and a guard that kept its own logger sat on a level the command no
longer reached.

| Task | Goroutine | What the panic costs |
|------|-----------|----------------------|
| `receive` | Each instance's socket reader (`linuxInstance.readLoop`) | The datagram being read. The reader takes the next one, and the virtual router's state is unchanged, since the reader holds none |
| `advertisement` | The plugin's one dispatcher (`rxLoop`), which decodes and runs the FSM | The virtual router whose advertisement it was: Shutdown, then Startup |

The dispatcher is shared by every virtual router, so before the guard a defect
in one advertisement stopped all of them hearing their peers. The restart uses
the instance's own Shutdown and Startup, the pair it already runs when its
parent device goes away and comes back. The state the defect interrupted can
no longer be trusted, and RFC 9568 Section 6.4.3 makes Shutdown an exit that
leaves nothing behind: an Active router sends its Priority 0 advertisement, so
its Backups take over at once, and a Backup cancels its Active_Down_Timer.
Startup then enters the router as Backup, or as Active when it owns the
address. Every other virtual router is untouched. `onPacket` releases the
instance's lock by a deferred unlock, so it is free when the restart runs.

The timer and link-event goroutine of each instance (`instance.run`) carries no
boundary: it reads no network input.

### Not implemented in this design

No VRRPv2 authentication: auth type 0 only, since RFC 9568 deprecates the others.
No sync groups and no unicast peers. Tracking watches an interface's operational
state; a tracked route and a health-check script are not implemented.

## Consequences

<!-- source: internal/plugins/vrrp/register.go -- YANG augments and auto-load -->

- `ze-vrrp-conf.yang` augments 5 interface kinds (`ethernet`, `veth`, `bridge`,
  `bond`, `dummy`), each for `ipv4` and `ipv6` (10 grafts), carrying no `ze:backend`
  override so each inherits its parent list's backend gate. `extractGroupSpecs`
  (`groups.go`) walks every interface list generically and `backendHost`
  dispatches `"kernel"` vs registered `"vpp"` drivers. With zero groups either
  backend stays idle.
- vrrp declares `RunsInProcessOnly`. It creates its macvlans and virtual
  addresses through the daemon's interface registries and its filters through
  the daemon's firewall registry, and a process of its own fills copies of them
  that the daemon never reads. Config validation refuses `process separate;`,
  and `ze plugin vrrp` says why it stops.
  <!-- source: internal/plugins/vrrp/register.go -- registerVRRP, livePlatform, liveDeps -->
- The owned-macvlan registry is generic iface infrastructure and survives the
  deletion of vrrp. Orphan cleanup is driven by a kernel-side `IFLA_IFALIAS`
  marker (`ze:owned:<owner>`), so it works after a crash with no in-memory
  history. Deleting a marked macvlan removes its addresses with it.
- Cross-leaf config rules need sibling context, so they live in the plugin's
  `InProcessConfigVerifier` and `OnConfigVerify`, not in per-leaf `ze:validate`.
  The rules are version-versus-interval, v3 10 ms granularity, accept-mode under
  v2, IPv6 first-VIP link-local, duplicate VIP, duplicate vrid, and the backend
  gate. `ze config validate` therefore works offline.
- Metric ownership is split. The transport owns the five wire-counter series and
  the per-instance `CounterSnapshot` and `ResetCounters` used by show and clear.
  The engine owns `ze_vrrp_state` and `ze_vrrp_transitions_total`, because a state
  series belongs next to the transition that produces it.

## Traps

<!-- source: internal/plugins/vrrp/transport/transport.go -- RxItem.Key per-instance routing -->
<!-- source: internal/plugins/vrrp/instance.go -- parentReady -->

- `accept-mode false` IS enforced in the dataplane: in the `ze_vrrp` firewall
  table the Active router installs the ICMPv6 135/136 carve-out RFC 9568
  Section 6.1 requires FIRST, and a drop for each virtual address after it,
  because a packet takes the verdict of the first term it matches. The virtual
  addresses are still ordinary kernel addresses on the macvlan, because ARP and
  Neighbor Discovery follow from their presence. So an interop scenario that
  needs a pingable VIP still has to set `accept-mode true`.
- Transport metrics were once silently dead: `ConfigureMetrics` installed the
  engine registry and never forwarded it to the shared transport, so the five
  `ze_vrrp_*` series sat on a no-op registry. `sharedTransport.SetMetrics(reg)`
  in the plugin's `ConfigureMetrics` fixes it. A registered counter that nothing
  increments, and a registered registry that nothing forwards, are both invisible
  failures. Assert the production wiring, not the unit-level registration.
- Each instance opens its own macvlan-bound multicast receive socket and
  parent-bound unicast receive socket. Packets received on either socket belong
  to the configured parent (multicast is skipped on the parent socket to avoid
  duplicate delivery); routing receive by VRID alone hands every copy to one
  instance, which gives duplicate FSM events and counters inflated by the
  instance count. The per-instance receive sink stamps `transport.RxItem.Key`
  and routing keys on that.
- A bool leaf can arrive from the config tree as the STRING "true". A `.(bool)`
  assertion drops it silently, which let a `version 2` plus accept-mode config
  validate clean. Use a helper that accepts both shapes and rejects anything else.
- macvlan create does not persist `IFLA_IFALIAS` (Linux limitation
  `LL-RTNL-NEWLINK-NO-ALIAS`, `docs/architecture/linux-limitations.md`). The fallback is LinkAdd, LinkSetAlias, LinkSetUp,
  with LinkDel as rollback. The reconcile pass adopts and re-marks an unmarked
  macvlan that holds a registered name.
- Parent admin-down does not propagate to the macvlan's oper-state. The kernel
  sets an M-DOWN flag and leaves the macvlan UP and LOWER_UP, immediately and
  after linkwatch ticks. There is no eventual propagation. VRRP readiness
  therefore keys on the PARENT's state, through `iface.Subscribe`, and treats the
  macvlan as existence-only. The macvlan's oper-state is never a liveness signal.
- Sending a v6 advert from a still-tentative macvlan link-local, inside the DAD
  window, fails `sendmsg` with EINVAL. Resolve the source through the iface seam
  and skip tentative and non-link-local addresses. A residual EINVAL is counted as
  `{reason=no-link-local}` and retries naturally.
- The IPv4 source has the same rule and the same shape. RFC 5798 Section 7.2 and
  RFC 9568 Section 7.2 make the advertisement source the sending interface's
  primary IPv4 address, so a parent carrying no IPv4 address has no conformant
  source. `encodeLocked` builds no advertisement in that state, `UpdateAdvert`
  counts `{reason=no-primary-v4}` and returns no upward error, and the next
  `UpdateAdvert` re-resolves. Writing the zero address instead put a source on the
  wire the RFC does not allow, and it panicked in the IPv4 pseudo-header sum (now
  `pseudoSumV4`), which calls `As4` on the address. When the parent loses its last IPv4 address the cached
  source is cleared and the prepared frame dropped with it, so no advertisement
  leaves from an address the interface no longer holds.
- The equal-priority tie-break compares the sender with the source the transport
  writes, never with a configured address. RFC 3768 Section 6.4.3 compares "the
  primary IP Address of the sender" with "the local primary IP Address", and the
  peer on the other side reads ours from our advertisement, so both sides have to
  compare the same address. Ze once used the first virtual address: a Master at
  equal priority with a peer whose address fell between its source and its
  virtual address believed it won while the peer believed the same, and both
  stayed Master. The engine now reads `Transport.AdvertSource` on every received
  advertisement and every readiness pass, and hands a change to the FSM as
  `SourceAddressChanged`. No known source is a named state: the transport sends
  nothing, and the FSM yields every tie.
- A netlink request binds to the CALLING thread's netns. Resolving the link-local
  lazily on the announcer goroutine made the device invisible in a netns test.
  Warm the source cache on the engine's goroutine and leave the worker socket I/O
  only. For the same reason, `/proc/net/igmp` reports the thread-group leader's
  netns: read `/proc/thread-self/net/igmp` to observe a `setns`ed thread's
  multicast joins.
- `go test -update` on the plugin-name golden without the feature build tags
  deletes other plugins' methods from the snapshot. Regenerate with
  `./le repo update`, which supplies the feature tags.

## Interop evidence

<!-- source: internal/le/test/qemu/actions.go -- Answer -->

`./le test qemu vrrp-keepalived` runs against keepalived 2.3.4 (the Alpine 3.24 package) in a QEMU netns
lab and covers v3 IPv4 election, node-death failover by priority 0 and by
timeout, preempt, and virtual-MAC ownership, where the observer resolves the VIP
to `00:00:5e:00:01:{vrid}`.

v3 IPv6 was proven in the same lab by hand: adverts in both directions, election,
node-death failover, the unsolicited NA burst, and the VIP resolving to
`00:00:5e:00:02:{vrid}`.

Wire format is golden-byte tested against the RFC diagrams and cross-checked
against live keepalived captures. Functional `.ci` coverage under QEMU covers
instance-up (macvlan, virtual MAC, VIP install, teardown), show, and doctor.
