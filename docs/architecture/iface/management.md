# Interface Management

ze creates, deletes and configures its own interfaces through netlink. The
config model is YANG, the operator surface is `ze interface`, and the monitor
sees every management change with no extra wiring.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- interface-physical, interface-unit -->
<!-- source: internal/component/iface/cli/main.go -- CLI dispatch -->
<!-- source: internal/plugins/iface/netlink/manage_linux.go -- link create, delete, address management -->

## Two layers, not one flat list

The schema separates physical properties from logical ones, which mirrors the
JunOS IFD and IFL model:

| Layer | Holds |
|-------|-------|
| interface | MTU, description, disable |
| unit | addresses, VLAN, sysctl |

A unit does not say which network instance it is in: the instance lists its interfaces. The
word `vrf` in a unit is refused, and the message names `network instance <name> interface
<interface>`.
<!-- source: internal/component/iface/register_unit_vrf.go -- unitVRFRefusal -->
<!-- test: internal/component/iface/register_unit_vrf_test.go TestUnitVRFLeafRefusedInTree, TestUnitVRFWordRefusedInText -->

Interface kinds are grouped type-first (ethernet, dummy, veth, bridge,
loopback), aligned with VyOS. Each kind is its own YANG list, so a kind can
carry its own constraint. A veth requires a peer name, and a flat interface
list cannot state that. A `cross-connect` has exactly two ports
([below](#the-ports-of-a-cross-connect-are-one-veth-pair)).
<!-- source: internal/component/iface/register_kind_cross_connect.go -- parseCrossConnect -->

A VLAN unit creates a real OS subinterface named `<parent>.<vlan-id>`. A
non-VLAN unit above 0 is logical grouping only: its addresses go on the parent.

Validation happens at the YANG layer, so an invalid MTU, an out-of-range VLAN
ID or an unknown interface kind is rejected before any netlink call.

The resolved schema includes only kinds available on the running OS. For
example, `xfrm` and `pppoe-client` are declared by the interface module with
`ze:os "linux"`, so they are absent on macOS. The MTU regression test walks
every interface list in that resolved schema, requires an MTU leaf without a
default on each, and fails if it finds no lists. A newly registered kind is
therefore covered without adding its name to a test inventory. The test also
checks that `parseIfaceEntry` leaves an omitted MTU at zero.

## Name validation is a security control, not a length check

An interface name reaches a `/proc/sys/net/ipv4/conf/<name>/` path, so a name
is restricted to alphanumeric characters, hyphen and dot. Length alone
(IFNAMSIZ is 15) does not stop path traversal.

<!-- source: internal/component/iface/config_sysctl.go -- name validation and sysctl writes -->

The VLAN composite name can exceed IFNAMSIZ when the parent name is long.
Validation checks the combined name, not the parent alone.

## Sysctl writes go through an overridable root

The sysctl root is a variable, not the literal `/proc/sys`. A unit test
redirects writes to a temporary directory, so it needs neither root nor
`/proc`.

`accept_ra` must be `2`, not `1`, when `forwarding` is true. With `1` the
kernel ignores Router Advertisements on a forwarding interface. Neither setting
states this on its own.

## Partial creation is cleaned up

If `LinkSetUp` fails after `LinkAdd` succeeded, the created interface is
deleted. Without that, a failed apply leaves a down interface behind and they
accumulate. A VLAN is the exception: it stays, down, until the next creation.

## A device made for a network instance never is up outside it

`iface.InstanceBackend` is an optional capability beside `Backend` for the Linux kernel backend: the VRF devices, their members, the routing rules and the routes of a table. Beside it, `iface.TableInstanceBackend` provides VPP's FIB-table instance lifecycle (`SetMainTableID`, `EnsureInstanceTable`, `DeleteInstanceTable`, `ListInstanceTables`, `ListInterfaceTableBindings`, `SetInterfaceTable`, and `TableCreatorIn`). A caller asks for either capability by type assertion: `placeInterfaces` calls `placeTableInstances` on `TableInstanceBackend` for VPP (creating IPv4+IPv6 tables `1000..1999` via `ip_table_add_del`, removing existing addresses before `sw_interface_set_table` on live rebinds and restoring them during Phase 3, updating WireGuard peer route tables, and deleting retired tables only after detaching interfaces), and calls the Linux `InstanceBackend` path on `kernel` (and for conditional LCP VRF mirroring in `hostSidePass` when `vpp.lcp.enabled`, empty `vpp.lcp.netns`, `fib kernel`, and an LCP-shadowed interface hold).

On `kernel`, `InstanceBackend.CreatorIn` answers a `DeviceCreator`, which has the `Create` methods of
`Backend`. On `vpp`, `TableInstanceBackend.TableCreatorIn` answers a `DeviceCreator` (`vppTableCreator`)
that binds each newly created VPP interface (`dummy`, `vlan`, `tunnel`, `wireguard`, `bond`, and
`pipe` cross-connect ends) via `sw_interface_set_table` for both AFs before addresses are added. It asks its caller for the instance of each new device by kernel name, each end
of a veth or pipe pair by itself. On `kernel`, every kind goes the same way: the kernel makes the device down,
it joins, and only then is it set up. A device that is down takes no packet and has no
address, so none gets the routes of the default instance first. With no instance the calls
to the kernel are those of `Backend`.

| Kind | When the join fails |
|---|---|
| dummy, veth, bridge, tunnel, WireGuard, XFRM, bond | the device is deleted again |
| VLAN | the device stays down, and the next creation joins it and sets it up |

A VLAN can also join and then fail to come up, over a parent that is down for example. The
next creation can be for another instance. So before it sets the VLAN up, it takes it out
of the VRF device it is in, or moves it to the right one.

A bond joins and stays down, because its caller sets it up after it has its ports.

`JoinInstance` refuses a device that has another master. The kernel would move it from its
bridge, bond or instance without an error. `LeaveInstance` leaves a port of a bridge or a
bond as it is.
<!-- source: internal/component/iface/instance_backend.go -- InstanceBackend, DeviceCreator -->
<!-- source: internal/plugins/iface/netlink/instance_create_linux.go -- placement, placedCreator -->
<!-- source: internal/plugins/iface/netlink/native_access_linux.go -- startLocked, setMasterLocked -->
<!-- source: internal/plugins/iface/netlink/instance_linux.go -- JoinInstance, LeaveInstance -->
<!-- test: internal/plugins/iface/netlink/instance_create_linux_test.go TestCreatedDeviceIsNeverUpOutsideItsInstanceNetNS, TestCreationWithNoInstanceDeviceNetNS, TestStartMovesTheVLANFirst -->
<!-- test: internal/plugins/iface/netlink/instance_linux_test.go TestInstanceDeviceNetNS -->

## The ports of a cross-connect are one veth pair

Each port is an `ifaceEntry` of its own, so addresses, VLANs and every other service of a
unit work on it as on a dummy. The entry itself is no device. The kernel calls a port a
veth, and that link type stays with the `veth` kind. `FurtherDevices` of the kind registry
says that the second port comes and goes with the first, as it does for the peer of a veth.

`applyCrossConnects` runs before any other interface is made. It deletes the pairs that the
config does not have any more, then makes the new ones through the `DeviceCreator`, which
puts each port in its instance before the port is up. On `backend vpp`, `vppBackendImpl.CreateVeth`
creates dedicated internal `pipe` pairs (`pipe_create` with `UserInstance >= 1`, `pipe_dump`) for
untagged ports and each `vlan-id` unit (`createXCVLANLocked`), promotes unbridged ports/VLANs to
private BVI loopbacks (`ze-xc-bvi:<port>`) when host LCP mirroring runs (`EnsureHostSide`), and
removes both ends atomically via `deletePipeLocked` (`pipe_delete`). `verifyCrossConnectVPP` accepts
`vlan-id` units and distinct-cross-connect `bridge` membership on VPP while refusing `qos-map` on VPP
`cross-connect` VLAN units, same-cross-connect bridge loops, and `bridge stp true` (`validateBGPVPPCrossConnect`
and `refuseNonLCPAddressListener` admit unbridged VPP `cross-connect` ports/VLANs when host LCP
mirroring is active).

The kernel cannot give a veth another peer. So a pair with one new port name is another
pair, and the port that kept its name is another device too. `remadeDevices` names such
ports and their VLANs for two readers:

| Reader | What it does with them |
|---|---|
| the plan of the commit | each of their addresses leaves the host and comes back, so a BGP peer bound to one stops and starts |
| `placeInterfaces` | it does not count them as devices that stay, so its undo puts the old ones back in their instances |

| What the kernel has at a commit | Result |
|---|---|
| both ports as one pair | taken over, and left there when the commit is refused later |
| another device with the name of a port, or a pair with another end | refused at the verify, with the command that removes it. The one exception is the next row |
| an interface that a commit made with the name of a port, when the config from before that commit comes back | deleted, and then the pair is made again ([a config that comes back](../config/apply-ordering.md#a-config-that-comes-back)) |
| a device that another component of Ze made | refused at the verify, but for a macvlan that it made in the window that a returning config ends: that one is deleted |
| at the undo of a refused commit: an interface that the commit made with the name of a port | deleted, and then the old pair is made again |

At a start there is no config before, so Ze cannot tell whose an old pair is. If one port
got another name while Ze was stopped, the start refuses the port and deletes nothing.
<!-- source: internal/component/iface/cross_connect_apply.go -- applyCrossConnects, remadeDevices, refuseHeldPorts -->
<!-- source: internal/component/iface/freed_names.go -- freeNames -->
<!-- source: internal/component/iface/kind_registry.go -- furtherDevice, furtherDevices -->
<!-- test: internal/component/iface/cross_connect_apply_test.go TestCrossConnectJoinsInstances, TestCrossConnectPortsAreMadeAgain, TestCrossConnectPlanMovesTheAddressesOfAPortMadeAgain, TestRefusedCommitLeavesTheHeldPair, TestVerifyRefusesHalfACrossConnect, TestStartRefusesHalfAPair -->
<!-- test: internal/component/iface/freed_names_test.go TestARevertTakesTheNamesOfTheWindowBack -->

## The kernel is brought to the network instances in one order

`placeInterfaces` takes a config and the one before it, reads the kernel once, and writes
what differs. A second run writes nothing. With no named instance in either config it reads
nothing. At a start it has no config before, so it also takes away what a crash left.

| Step | Write | Why it is there |
|---|---|---|
| 1 | `raw_l3mdev_accept`, `tcp_l3mdev_accept` and `udp_l3mdev_accept` at 0, each read back | a socket of the default instance would receive the packets of every VRF. A value that does not hold stops the run |
| 2 | the local rule at its new place, then the delete of the one at its old place | one of the two is there at every moment, or the router does not reach its own addresses |
| 3 | each device that moves loses the addresses that the new config does not give it. Then every device that has to be down is set down, a VLAN before its parent, and members leave an instance that is not theirs any more | an address must not go with its device to another instance. A member that goes to another instance, or to a bridge or a bond, must not run in the default one. The kernel takes a running parent down and up when its master changes, and sets up each VLAN over it |
| 4 | devices of Ze that are not wanted, or have another table: each is set down, loses its unreachable default routes, and is deleted | the kernel cannot change the table of a VRF device, and keeps the routes when the device goes. A crash in between leaves a device with Ze's mark, which the next start takes away. All deletes come before all creations, so two instances can exchange tables |
| 5 | new devices, the l3mdev rules if they are absent, the unreachable default routes, and then each device up | a lookup that finds nothing would go on in the main table. The kernel adds the l3mdev rules only once for each network namespace |
| 6 | members join, then the devices of step 3 are set up again, a parent before its VLANs. A VLAN that was down before is set down again | the kernel refuses to set up a VLAN over a parent that is down, and sets up every VLAN over one that goes up |
| 7 | after the last instance: the l3mdev rules, the local rule at 1001, the socket values | the local rule at 1001 goes after the l3mdev rules, because it tells the next start that the work is not finished |

In step 3 a parent is set down too when it joins or leaves an instance while a VLAN over it
goes from one instance to another. This holds for a parent that goes to the default instance,
or comes from it: it carries no traffic until step 6. A parent with no such VLAN is not set
down by Ze, and the kernel takes it down and up for a moment.

A device that the new config does not have must not run in the default instance on its way
out, because no config puts it there. Step 3 sets it down and step 6 leaves it down. The
apply deletes it later when Ze made it, and a network card stays down. A VLAN is deleted in
step 3 itself: the kernel would set it up again with its parent. This holds for each VLAN in a
VRF device of Ze that the config does not have, because at a start Ze no longer knows which
ones it made. The undo makes the VLAN again from what the kernel said of it.

So a device that somebody puts in a VRF device of Ze by hand is taken out at the next apply,
loses its addresses and stays down, and a VLAN is deleted. Ze leaves a VLAN down, and does not
delete it, when it could not make it again: its name is not `<parent>.<vlan-id>`, or its parent
is in another network namespace. In step 3 Ze also makes that VLAN loose
(`VLAN_FLAG_LOOSE_BINDING`), so the kernel does not set it up with its parent, now or at any
later time. The undo of the run takes the flag away once the VLAN is back in its instance. One
that could not go back stays down and loose, and the log gives the commands. After a commit that fails, the VLAN is
back in its instance, up or down as it was, and the apply of the earlier config leaves it
there. The same holds for any other device that somebody put in a VRF device of Ze before that
commit. A rollback that has only the previous
config to go by, after a step 1 that failed or a section apply, leaves the VLAN down, loose and
in the default instance: no config says where it was. The operator puts it back with
`ip link set dev <vlan> master <instance>`, `ip link set dev <vlan> type vlan loose_binding off`
and `ip link set dev <vlan> up`.

Down and loose together are the mark of such a VLAN, so it holds after a restart. When a config
takes the VLAN, the apply takes the flag away before it sets the VLAN up. A loose VLAN that is
up is the choice of an operator, and keeps its flag.
<!-- source: internal/component/iface/instance_vlan.go -- isRetired, tightenVLANs, setVLANLoose -->
<!-- source: internal/component/iface/instance_moves.go -- leaves -->
<!-- source: internal/component/iface/instance_moves.go -- tightenAtHome -->
<!-- test: internal/component/iface/already_gone_test.go TestVLANOfSomebodyElseIsBackAfterARefusedCommit -->
<!-- test: internal/component/iface/given_back_test.go TestOnlyADeviceInItsPlaceIsSetUp -->
<!-- source: internal/plugins/iface/netlink/instance_vlan_linux.go -- SetVLANLoose -->
<!-- test: internal/component/iface/instance_vlan_test.go TestVLANOfSomebodyElseStaysDown, TestConfigTakesALeftVLAN -->
<!-- test: internal/plugins/iface/netlink/instance_vlan_integration_linux_test.go TestNetlinkLooseVLANStaysDown -->

A commit has removed the addresses of step 3 in operations of its own. At a start, and for a
card that comes later, nothing has. Three kinds of address stay: the IPv6 link-local one of the
kernel, a DHCP lease when only the table of the instance changes, and those of a PPPoE session
that runs. A session that changes its instance has ended before this run, with its device. When
a config comes back while the cleanup of an ended session is pending, its device can still be
there. The addresses of that session go before the device joins its instance, and no undo gives
them back.
<!-- source: internal/component/iface/pppoe_pending.go -- endedSessions -->
<!-- test: internal/component/iface/pppoe_pending_test.go TestTheAddressOfAPendingSessionDoesNotJoin -->

A port of a bridge or a bond has no place of its own in the default instance, so it is up only
in its bridge or bond:

| The device goes | Who sets it down, and who up |
|---|---|
| from an instance to a bridge or a bond | step 3 sets it down, and step 6 leaves it down, with a parent that would set it up. The config apply sets it up in the bridge. A bond sets up its ports itself |
| from a bridge or a bond to an instance | the config apply sets it down before the bridge or the bond frees it, and up in the instance |
| from a bridge or a bond that an earlier run left it in to an instance, at a start | the same as the row before. No config says that the port was Ze's, so `releaseLeft` goes by the kernel: it frees each member that has a bridge or a bond as its master, unless the config has it as a port. The undo puts it back |
| from a bridge that the commit deletes to an instance | `remove-interface` sets it down before the delete. The undo of `remove-interface` gives the bridge its ports back |
| from a bridge or a bond in an instance, because the commit deletes that holder, changes it to another kind, or gives the port another holder or none | whoever deletes the holder or takes the port out sets the port down first. The config apply sets it up in its new place: another bridge or bond, or the default instance. A port that the new config does not name stays down |
<!-- source: internal/component/iface/instance_ports.go -- joiningPorts, portMoves, releaseLeft, lowerPort, restorePorts -->
<!-- test: internal/component/iface/remade_device_test.go TestAPortOfABridgeInAnInstanceIsDownOnItsWay, TestTheUndoOfAPortAndItsBridgeGivesBothBack, TestAParentThatWasDownComesBackWithItsVLAN -->
<!-- test: internal/component/iface/cross_connect_apply_test.go TestAPairThatGoesWithItsInstanceComesBackWhole -->
<!-- source: internal/component/iface/instance_remake.go -- clearAddresses, staleAddresses, remakeDeleted, rebuildVLAN -->
<!-- source: internal/component/iface/instance_operation.go -- applyResourceOperation, removeBridge -->
<!-- test: internal/component/iface/instance_ports_test.go TestDroppedVLANIsBackAsItWas, TestStartRaisesAMemberVLAN, TestMovingDeviceLeavesItsAddresses, TestRemoveInterfaceReadsOneInterface -->

Only the local rule at 1001 with the protocol of the interface component counts as Ze's in
steps 2 and 7, and only an l3mdev rule at 1000 with the protocol of the kernel in steps 5
and 7. One that another program put there stays, and Ze adds its own beside it: that
program can remove its rule at any time. The l3mdev rules stay while a VRF device is there
that Ze did not make.

An unreachable default route that is there already stays as it is, whoever wrote it.

A kernel without IPv6 (`ipv6.disable=1`) has no IPv6 rules and routes. Every step leaves that
family out, and an instance has IPv4 only.

A write records its undo. A run that fails undoes what it did, and one that succeeds gives
its caller one undo for all of it. The undo goes on after a part of it failed, so each part
looks for itself whether it is safe:

- the undo of a local rule adds the other one before it deletes;
- a device of step 3 is set up only when it, and each VLAN over it that moved, is back in the
  instance it was in. Otherwise it stays down, and the error says how to set it up;
- a device of an instance is set up only after its unreachable default routes are written;
- the device of a new instance stays while an interface that moved still runs in it;
- an address goes back only to a device that is where it was;
- an interface that the apply deleted is made again last, inside its instance, with all that it
  had: its ports, MTU, state, addresses and the VLANs over it, one in the default instance too.
  When the deletion itself is undone and the instance is not back yet, the interface waits for
  that;
- a bridge or a bond that is back before one of its ports leaves that port out. The port joins it
  when it is made again itself;
- a parent that was down is up while its VLANs are made, and is then set down again.

| The kernel has a device with the name of the instance | Ze |
|---|---|
| a VRF device with Ze's mark and the right table | uses it |
| a VRF device with Ze's mark and another table | makes it again |
| a VRF device with no alias and the right table | takes it over and marks it |
| any other device | refuses the config, and says how to delete it |

A VRF device with another name and the table of an instance is refused too, unless it has
Ze's mark: its interfaces and those of the instance would share their routes. One with the
mark is of an instance that is gone, and is deleted.

The kernel drops the global IPv6 addresses of an interface that goes down, unless
`keep_addr_on_down` is set. The apply adds the configured ones again after the move. One that
somebody added by hand to a member, or to a VLAN over it, is lost when the member moves.

A member with no device is no failure when no apply makes it: a missing network card, a
VLAN over one, or a PPPoE client with no session. `placeInterfaces` answers it with that
reason. A member whose device the apply has still to create, or that is still a port of a
bridge or a bond, has a reason of its own, and is an error once the apply is through. After a
start only a port that somebody else put in a bridge or a bond is one: the config before says
that Ze did not.

When the network card of such a member appears, Ze puts it in its instance with no commit.
The `created` event wakes the worker, and so does the interface list of each second, which
finds a card whose event was lost. The worker applies the running config again: it sets the
card down when another program set it up, joins it, and then sets it up with its addresses
and its VLANs. The session of a PPPoE client puts its own device in, so the worker leaves
that one alone.

| Case | What the worker does |
|---|---|
| a reload has changed an interface and is not complete | nothing, also between two of its operations. The first list after the completion wakes it. An undo that never ran does not hold it back |
| another component registers or withdraws an address or a device while such a reload is open. A link or address event asks for the borrowed /32 of an unnumbered unit, or VPP connects for the first time | it waits for the end of the reload, which wakes it. The running config is the old one until then, and a pass would write its addresses and devices back |
| the card is taken out and put back | it joins again, because the kernel gives it a new index |
| somebody takes a member out of its instance by hand | it sets the member down, and reports `doctor-instance-member` with the command that puts it back. It does not put it back itself, because the index is the same: the next apply does. Once the member is in its instance, the worker sets it up. A PPPoE session outside its instance is set down too, and ends, and the next session joins |
| a reload was undone, and a member is outside its instance | it puts the member back, although the index is the same: the undo can have failed |
| a VLAN that the worker sees for the first time is in its instance, and down over a parent that is up | it sets the VLAN up: an apply can have ended before its last step. The first apply after a start does the same. One that is set down later stays down |
| the card cannot join | it leaves the card down, reports `doctor-instance-member` at most once a minute for each interface, and tries again after 5 seconds, then after twice as long each time, up to a minute. A new card or a new config is tried at once |
| no named instance | nothing, and it reads nothing |

One apply places every card that is due, so a card that cannot join also holds back the
others that came with it. A card that appears in the middle of an apply joins in that apply
before it is set up. A member outside its instance gets no address from any reconcile.
<!-- source: internal/component/iface/instance_taken.go -- lowerTaken, reportTaken -->
<!-- source: internal/component/iface/register.go -- reconcileRegistry, reconcileBorrowed, OnConfigComplete -->
<!-- test: internal/component/iface/engine_give_back_test.go TestARegisteredAddressWaitsForTheEndOfAReload, TestABorrowedAddressWaitsForTheEndOfAReload -->
<!-- source: internal/component/iface/instance_owed.go -- memberKeeper, openReloads, placeArrivals, strayMembers, cameSince -->
<!-- test: internal/component/iface/instance_owed_test.go TestMemberWithoutDeviceIsOwed, TestOwedVLANComesWithItsCard, TestWorkerWaitsForReloadCompletion, TestFailedPlacementWaits, TestStrayMemberGetsNoAddress, TestCardThatComesDuringAnApply, TestKeeperLeavesOthersAlone, TestKeeperRaisesAVLANLeftDown, TestKeeperPutsAMemberBackAfterAnUndo, TestMemberTakenOutIsSetDown -->
<!-- source: internal/component/iface/instance_place.go -- placeInterfaces, instancePlacer.run, instancePlacer.plan -->
<!-- source: internal/component/iface/instance_moves.go -- planMoves, releaseMembers, raiseMembers, raiseAtHome, requireEmpty -->
<!-- source: internal/component/iface/instance_sockets.go -- holdInstanceSockets, guardInstanceSocket -->
<!-- source: internal/component/iface/instance_config.go -- instanceMembers -->
<!-- test: internal/component/iface/instance_place_test.go TestInstanceStepsOrderAndUndo, TestInstanceFailureUndoesEachStep, TestInstanceUndoThatFails, TestInstanceVLANStaysDown, TestInstanceTableOfAForeignDevice, TestInstanceWithoutIPv6, TestInstanceDeviceAdoption, TestInstanceMemberLeftOut -->
<!-- test: internal/component/iface/instance_moves_linux_test.go TestIntegrationVLANNeverRunsBetweenInstances -->
<!-- test: internal/component/iface/instance_kernel_linux_test.go TestIntegrationInstanceSockets, TestIntegrationInstanceLife, TestIntegrationUnreachableDefaultOfTheOperator, TestIntegrationCommitMovesParentAndVLAN, TestIntegrationLeftoverInstanceAtStart, TestIntegrationUndoBesideOperatorRules -->
<!-- test: internal/component/iface/instance_commands_linux_test.go TestIntegrationPlacementRefusalCommands, TestIntegrationUndoCommands -->
<!-- test: internal/plugins/iface/netlink/instance_linux_test.go TestDeletedInstanceDeviceNetNS -->

## A config apply places the interfaces around the creation of the devices

| When, in one apply | Call |
|---|---|
| before the first device is made | `placeInterfaces`. Each device after it comes from the `DeviceCreator` of the config, so a member is made inside its instance |
| after the ports that leave a bridge or a bond are free | `placeInterfaces` again, when the first call left such a port out |
| once every device is there, before any address | `placeMembers`: `placeInterfaces`, and then an error for each member that is still out and is not owed |

A commit runs `placeInterfaces` in an operation of its own first, `place-interfaces`, with
every address off the interfaces that move. [Apply ordering](../config/apply-ordering.md)
has its place in the plan. A DHCP client whose interface leaves the default instance stops
before that operation, and so does the DHCPv6 client of a PPPoE session that changes its
instance: the lease would go with the device. A PPPoE client that changes its instance, or whose
instance changes its table, stops there too, and its session device goes with it. So does a
client whose name the config gives to an interface that Ze makes. When the reload is undone,
they start again at its end.

While the kernel can still have the device of an ended session, Ze sets that device down and
refuses the commit: the address would go to the new instance. A rollback cannot refuse, so it
logs that and goes on, with the device down. A config that comes back goes on too, and warns
with the name of the client and the command that helps. `pppoeRetry` asks such a cleanup
again, after 5 seconds at first and then after a wait that doubles up to a minute. Once it is
over, the client starts in the instance of the running config.
<!-- source: internal/component/iface/pppoe_pending.go -- pppoeRetry, onPendingSession -->
<!-- test: internal/component/iface/pppoe_pending_test.go TestARevertGoesOnWithoutAPendingClient, TestACommitIsRefusedForAPendingClient, TestPPPoERetryWaitsLonger, TestEngineStartsAStoppedClientAgain -->
<!-- source: internal/component/iface/pppoe_instance.go -- stopMovedPPPoEClients -->
<!-- test: internal/component/iface/engine_learned_test.go TestLeaseEndsBeforeItsCardMoves, TestSessionEndsBeforeItsDeviceMoves -->
<!-- test: internal/component/iface/instance_vlan_test.go TestPendingSessionRefusesTheMove -->

A rollback undoes the configure operation first, and that applies the whole previous
config, its instances included. No interface may run outside its instance meanwhile, so the
undo goes in this order (`configUndo`):

| Step | What it does | Why |
|---|---|---|
| 1 | each member of either config that the two have in different places loses the addresses of the refused config, also when that one has it in the default instance. A member of the refused config that the previous one does not have, or has as a port of a bridge or a bond, is set down, and a new VLAN is deleted. A VLAN that was down and loose before is so again | the next step takes the members out, or deletes the device they are in, and the kernel then puts them in the default instance as they are |
| 2 | the undo of `place-interfaces`, once, and only when step 1 succeeded | after step 3 it would take the interfaces out of the instances that the previous config brought back. After a step 1 that failed it would take out a member that is still up. Step 3 moves the members then |
| 3 | the apply of the previous config | it brings back the rest |
| 4 | the undo of every other interface operation of the transaction is dropped | the previous config is whole, and such an undo would take an address away for a moment |
| 5 | a network card that the previous config does not have is set up, when it was up before the commit | the operator had it up |
| 6 | at the end of the reload, each interface that the refused config changed gets back what no undo writes: its addresses, its routes, its bridge, bond or instance, its MAC address and its admin state (`giveBackHeld`). So does a device of somebody else that was in a VRF device of Ze. One that is not back in its instance is not set up | an undo writes only what its own operation changed, and a config does not know the device of somebody else |

A commit that changed the backend is undone in another way: `switchBack` loads the backend
before, applies the previous config to it, and drops the undo of every other operation. Those
would write to a backend that is closed.
<!-- source: internal/component/iface/backend_switch.go -- switchBack, leaveBackend -->

On VPP, one thing comes before step 1, and before Ze settles a restart of VPP that waits: the
previous config becomes the running one, and is owed to VPP until step 3 succeeds. A new VPP
process then gets the previous config and never the refused one. When step 3 fails, the undo of
the other operations is dropped too, because the owed apply covers what they did
([When VPP does not answer](../../guide/vpp.md#when-vpp-does-not-answer)).
<!-- source: internal/component/iface/instance_undo.go -- configUndo.begin -->
<!-- source: internal/component/iface/commit_hold.go -- commitHold.finishUndo -->
<!-- test: internal/component/iface/restored_test.go TestRefusedCommitIsNotPutBackAfterVPPRestart -->

On Linux, when step 3 fails, the other operations keep their undo. Such an undo accepts that its result
is there already. An interface counts as back only when it is of the same kind and in the
same instance. A failure in step 1 or 2 is logged when step 3 succeeds, and raised as the
error `doctor-iface-undo-step`, because step 3 does
the same work again: an interface that became a port of a bridge cannot go back to its
instance in step 2, and does in step 3. A VLAN that such a failure left down is set up then.

A config with a named instance is refused when `sysctl` sets one of the three socket values
to anything but 0, and a runtime write of one is refused while an instance exists. After a
crash Ze no longer knows the values from before the first instance, so they stay at 0 when
the last one goes. A clean stop restores them.

The `network` root reaches this component as a read root. A commit with no `interface`
section is still one for it when it brings a named instance or takes the last one away.
`ze config validate` with no daemon judges such a config too, with the default backend.

A config with a named instance is accepted on both `kernel` and `vpp` backends (`placeTableInstances`
on VPP, `instancePlacer` on Linux). A commit that has a named
instance and also changes the backend (`kernel` <-> `vpp`) is refused: `place-interfaces` runs before the
new backend is loaded. The operator changes the backend first, in a commit of its own. This
second check needs the running config, so `ze config validate` does not make it. A
[config that comes back](../config/apply-ordering.md#a-config-that-comes-back) is not refused:
its plan has no `place-interfaces`, and `configure-interfaces` makes the instances once it
loaded the backend.

On VPP, when `vpp.lcp.enabled` is true, `vpp.lcp.netns` is empty, and `fib kernel` is enabled,
`hostSidePass` (`reconcileMirroredVRFs` and `enslaveMirroredHostSide`) mirrors each named instance
that holds LCP-shadowed interfaces onto a Linux `netlink.Vrf` device and enslaves each TAP/TUN
shadow into its instance's Linux VRF right after pair creation and before address sync (`FinishHostSides`).
Without those prerequisites, VPP runs with zero host Linux VRF, `ip rule`, or `l3mdev` sysctl mutations.

A plain commit from a remote session is refused when it newly puts the interface of that
session in a named instance: see the commit lockout guard in
[the config design](../config/yang-config-design.md).
<!-- source: internal/component/iface/config_apply.go -- applyConfigPass -->
<!-- source: internal/component/iface/instance_operation.go -- applyPlaceInterfaces, placeMembers, undoPlacement -->
<!-- source: internal/component/iface/instance_undo.go -- configUndo, otherOperations, remakeInterface, readRemoved -->
<!-- source: internal/component/iface/instance_validate.go -- concernsInterfaces, refuseInstanceBackend, verifyWithoutInterfaces -->
<!-- source: internal/component/iface/instance_lockout.go -- refuseSessionInterfaceMove -->
<!-- test: internal/component/iface/instance_undo_test.go TestMemberIsNeverUpOutsideItsInstance, TestSectionApplyKeepsMembersInside, TestStartKeepsMembersInside, TestUndoThatFailsKeepsMembersInside, TestConfigUndoForgetsTheOtherOperations, TestRemovedInterfaceIsBackAsItWas, TestInstanceWithANewBackendRefused, TestVerifyWithoutAnInterfaceSection -->
<!-- source: internal/component/iface/register_instance_sockets.go -- refuseOpenInstanceSockets -->
<!-- source: internal/component/iface/learned_state.go -- releaseDepartedState, takesDevice -->
<!-- test: internal/component/iface/engine_learned_test.go TestLeaseEndsBeforeItsCardMoves -->
<!-- test: internal/component/iface/instance_operation_test.go TestApplyPassMakesAMemberInItsInstance, TestApplyPassMovesAPortToItsInstance, TestApplyPassJudgesTheMembersLeftOut, TestPlacementIsUndoneOnce, TestOperationUndoAfterThePreviousConfig, TestConfiguredSocketValueRefused -->

## What a member of an instance cannot do

Some settings work in the default instance only, and some tie two interfaces together. Ze
refuses the config where the instance makes such a setting useless.

| The setting | Refused when |
|---|---|
| `local interface` or `local ip` of a tunnel, `dev` of an XFRM interface | it names a member, or an address that only members hold. The outer packets leave from the default instance. The tunnel interface itself can be a member |
| `ipv4 dhcp` or `ipv6 dhcpv6` of a unit | the unit is a member. The DHCPv6 client of a PPPoE client is accepted, because it runs over the session, which is in the instance |
| `dns-source received-interface` of a Router Advertisement | it names a member |
| `ipv4 unnumbered` of a unit | the unit and the interface that lends the address are in two instances. The VLAN of the donor that holds the address counts, not the donor |
| `ipv6 delegated-prefix` of a unit | the unit and the PPPoE client are in two instances |
| `member` of a bridge or a bond | the port is itself a member of an instance. The bridge or the bond can be one |

The first three rows are registered uses, which the check of the `network` block judges. The
others need the parsed config, so `verifyInstancePairs` judges them, in `ze config validate`
and at each commit. A commit with no `network` section is judged with the running instances.
<!-- source: internal/component/iface/register_interface_use.go -- dhcpClientUses, tunnelLocalUses, xfrmParentUses, raReceivedInterfaceUses -->
<!-- source: internal/component/iface/instance_pairs.go -- verifyInstancePairs, refuseInstancePorts -->
<!-- test: internal/component/iface/register_interface_use_test.go TestInterfaceUsesOfAMember -->
<!-- test: internal/component/iface/instance_pairs_test.go TestInstancePairsStayTogether, TestInstancePairOverTwoInstances, TestVerifyIfaceConfigJudgesInstancePairs -->

## A read of the routes names its instance

`ListKernelRoutes`, `RouteLookup` and `AddressIsLocal` take a `networkinstance.Ref`, whose
zero value is the default instance. `Registry.Ref` gives one for a name and refuses an
unknown name. On `vpp`, `resolveInstanceTables` (`fib_instance.go`) maps `default` (`254`) to
`MainTableID()` (`fib vpp table-id`, `0` by default) and named instances (`1000..1999`) to
their matching VPP FIB table, verifying table existence via `ip_table_dump` and refusing with an
`opererr` when VPP does not hold the table.

| Read | Default instance | Named instance, kernel backend |
|---|---|---|
| `ListKernelRoutes` | the main table | the table of the instance, without its local, broadcast, anycast and multicast routes. The kernel keeps those of the default instance in the local table, so both lists have the same kinds of route |
| `RouteLookup`, `AddressIsLocal` | the lookup of the kernel | the lookup of the kernel out of the VRF device. An answer from another table is no answer: with its unreachable default route missing, the kernel goes on to the main table |

An address that no route reaches is not local in either kind of instance. `AddressIsLocal`
answers that, and gives an error only for a read that failed.

`ze interface network instance <name> routes` runs without the daemon, so it has no
registry. `kernelInstance` builds one from the VRF devices that have Ze's mark.
<!-- source: internal/core/networkinstance/ref.go -- Ref, Registry.Ref, Registry.NamedRefs -->
<!-- source: internal/component/iface/dispatch.go -- ListKernelRoutes, RouteLookup, AddressIsLocal -->
<!-- source: internal/plugins/iface/netlink/route_instance_linux.go -- listInstanceRoutes, routesTo -->
<!-- source: internal/plugins/iface/vpp/fib_instance.go -- resolveInstanceTables -->
<!-- source: internal/plugins/iface/vpp/vrf.go -- EnsureInstanceTable, DeleteInstanceTable, SetInterfaceTable, TableCreatorIn -->
<!-- source: internal/plugins/iface/vpp/pipe.go -- CreateVeth, deletePipeLocked, dumpPipes -->
<!-- source: internal/component/iface/host_side_apply.go -- reconcileMirroredVRFs, enslaveMirroredHostSide -->
<!-- source: internal/component/iface/cross_connect_vpp.go -- verifyCrossConnectVPP, verifyBridgeSTPVPP -->
<!-- source: internal/component/iface/cli/routes_instance.go -- kernelInstance -->
<!-- test: internal/component/iface/readers_instance_test.go TestReadersAnswerInstanceTable -->

## A learned route goes to the table of its instance

Ze learns default routes and DNS servers on an uplink. When the uplink is in a named
network instance, the route belongs to that instance alone, and the router itself, which
runs in the default instance, uses none of the servers.

| Learned on a member | What Ze does |
|---|---|
| an IPv6 router (Router Advertisement) | writes `::/0` in the table of the instance |
| the gateway of a PPPoE session | writes `0.0.0.0/0` in the table of the instance |
| RDNSS servers, and the servers of a PPPoE session | does not use them for the router's own name lookups |
| a DHCP lease | nothing to learn: DHCP on a member is refused |

Before it writes a router's route, Ze reads where the kernel has the device and compares it
with the running config. When the two differ, the route waits: a commit is moving the
device, and in either table the route would send the packets of another instance. Ze reads
the place again after the write, and takes the route back when the device moved meanwhile.

A device that joins or leaves an instance loses its routes in the kernel. So Ze writes them
again, in the table the device is in now, after each apply and at the end of each reload
(`OnConfigComplete`), one that was undone included. The same call asks each PPPoE session to
look at its device. On a router that never had a named instance, this moves only the IPv6
routes whose `route-priority` a commit changed, and writes those that a commit gave to Ze.

A PPPoE session device joins the instance before it is up and before it has an address, and
the session ends when the join fails. A client whose instance or table changes stops and
starts again.

A LAN in an instance that numbers from a delegated prefix tells its hosts to use Ze as
their default router only while the table of that instance has an IPv6 default route
through the uplink. The table goes to its Router Advertisement sender with each spec, so a
move reaches a running sender ([Send loop](../../features/interfaces.md#send-loop)).

**Which routers Ze uses.** Any host on the link can send a Router Advertisement. So
Ze writes a default route only on an interface where one unit has both `route-priority` and
`accept-ra 2` (`writtenRoutePriorities`, `acceptsRAForwarding`). With 1 the kernel keeps the
route, because it stops accepting as soon as the interface forwards. The DNS servers of the
advertisement need `accept-ra` 1 or 2 (`acceptsRA`).

On such an interface the kernel keeps its own default route for each router, and that route
tells Ze which routers there are. Ze sets `ra_defrtr_metric` to 4278198271, so its own route
always wins (`demoteKernelDefault`). That is one below the unreachable default route of a VRF
device, which would win over the kernel's route otherwise. A `route-priority` above it would
lose to the kernel's route. The setting acts at the next advertisement. Until then Ze removes
a kernel route that would win over its own, after it read the lifetime (`displace`).

The monitor reads the route events of the kernel for the IPv6 default routes with protocol
`ra`, and the list of these routes when it starts and after lost events. For each event Ze
reads the list again and decides from the list (`followRouters`). A change of the metric is a
deletion and then an addition, so a route that is missing is looked for in a second reading.
A commit that gives an interface to Ze reads the list too (`learnRouters`). Ze uses at most 16
routers of one interface, so a host that invents routers cannot fill the memory.

The kernel's copy is no second default route for the rest of Ze. The Router Advertisement
sender does not count it (`isDefaultIn`), and the import of kernel routes leaves it out
(`importable`). `show` commands of the kernel table print it, because it is there.

**When a router is lost.** Ze removes its route in these cases, and the event names the first
four in its `cause`:

| Case | How Ze learns it |
|------|------------------|
| The router advertises a Router Lifetime of 0 (`route-deleted`) | The kernel deletes its route |
| The router is a host now (`became-host`, RFC 4861 Section 7.3.3) | Its neighbor entry loses the router flag, or it answers a solicitation of the kernel without the flag |
| The address of the router does not resolve (`unreachable`) | The neighbor entry fails (`NUD_FAILED`) with the link up |
| The interface is deleted (`device-deleted`) | The link message |
| The Router Lifetime ends | The time that was left at the last reading |

The kernel deletes a route up to 30 seconds after its lifetime ended, and sends no event when
an advertisement refreshes the lifetime. So when the time is over, the link worker reads the
list again (`followDueRouters`), at the look that it takes at the links each second. It
removes the route of Ze unless the lifetime was refreshed. There is no other timer.

The monitor follows the neighbor entry of each router it announced, also while the kernel has
no route through it, because Ze can still have one (below). The first failure after the link
came back does not count, because that resolution can have begun while the link was down.

A carrier loss deletes the neighbor entry and keeps the route of the kernel. The new entry
never had the router flag, so the kernel does not see that a router came back as a host. The
monitor sees it when the entry becomes `NUD_REACHABLE` with no flag, after `NUD_PROBE` or as a
new entry. An entry that a packet of the neighbor made (`NUD_STALE`) can become `NUD_REACHABLE`
without an answer, so that one says nothing until the next `NUD_PROBE`.

The kernel announces routes and neighbor entries apart from each other, so a message of the entry
can be handled after that of a newer route. So a missing flag is a loss only when the entry was
seen with the flag, or for the answers above. The route does not say that the flag was there.
Nor does a message: when an advertisement makes the kernel write a new route, Linux sets the flag
of an entry that had lost it, and says nothing until the next change of the entry. If such a router
sends a Router Solicitation before that change, Ze keeps its route, as the kernel keeps its own.

For a router that became a host, Ze removes its own route and leaves that of the kernel, at its
losing metric. A living router that sends a Router Solicitation loses its flag too. Without the
route of the kernel it would then carry nothing until its next advertisement, which can take 1800
seconds. With it, traffic goes on when there is no other router, and the flag that comes back,
from a Neighbor Advertisement or the next advertisement, gives Ze its route back. A route of Ze
through another router always wins over the one that is left. Until the flag is back, no reading
of the list and no commit uses the router again, although the kernel lists it (`silent`). Ze
forgets this when a commit takes the default routes of the interface from it.

The monitor remembers at most 16 routers of a link (`rememberRouter`). A new one takes the place
of a router that has no route in the kernel, and never that of one that has. When all 16 have a
route, a new one is announced and not remembered: only the deletion of its route shows its loss.

The router flag alone makes no router, because Linux also sets it for a Router Lifetime of 0.
Only while the kernel has a route through the router do these two end a loss: the flag comes
back on the entry, and a router that did not answer is heard. Without that route, only a new
route of the kernel ends a loss.

The kernel also deletes its route when the link is set down or moves to another instance,
and Ze when it displaces it. This says nothing about the router. Ze keeps its route, or
writes it when the link is back, until the last lifetime that it read ends (`doubt`). Until
the next advertisement, a Router Lifetime of 0 has no kernel route to delete, so Ze does not
see it.

When the list cannot be read, Ze changes nothing, tries again each second and warns with the
code `doctor-iface-default-route`.

**When a router is announced again.** A route that the kernel adds again announces the router
again. So does the router flag when it comes back on the neighbor entry of a router that the
kernel has a route through: an advertisement after a carrier loss causes no route event. For a
router that Ze follows already, Ze then compares the route with the kernel. It writes the route
when no router of the interface has it, and it moves the route when the `route-priority` changed. The routers of one interface share one kernel route, so an
announcement never takes it from the router that has it. The loss of a router that does not
have it changes nothing either.

The kernel deletes the routes of a link that is set down. When the down and the up arrive
during a commit, the queue below keeps only the up, and the recorded metric says that nothing
changed. So the queue marks an up that replaced a down, and Ze reads the kernel's routes at
that up and writes the missing ones: the IPv6 route of a router, and the IPv4 route of a DHCP
lease. A failed write of the DHCP route is logged at debug level and has no doctor code.

A write of an IPv6 route that fails is reported with the code `doctor-iface-default-route` when
the router was announced, when the link or its device came back, when a commit changed the
`route-priority` or gave the routes to Ze,
and when another router of the interface was lost. It is not reported when the device is gone,
because its routes went with it. The link worker tries the write again at a later look
(`writeMissing`): in the next second when the link went down or came back, and otherwise after
ten seconds.
<!-- source: internal/plugins/iface/netlink/monitor_router_linux.go -- startRouterRoutes, handleRouterRoutes, rememberRouter, routeDeleted, handleNeighUpdate, routerFlagged, routerUnflagged, routerFailed, recordCarrier -->
<!-- source: internal/plugins/iface/netlink/default_routes_linux.go -- ListDefaultRoutes -->
<!-- source: internal/component/iface/router_lifetime.go -- followRouters, followDueRouters, writeMissing, learnRouters, displace, doubt, admit -->
<!-- source: internal/core/rtproto/demoted.go -- DemotedRAMetric, IsDemotedRA -->
<!-- source: internal/plugins/iface/ra/wan_defaults.go -- isDefaultIn -->
<!-- source: internal/plugins/kernel/kernel.go -- importable -->
<!-- source: internal/component/iface/instance_route.go -- settleRouter, settleRoutersOf, settleDHCPRoutesOf, refreshRouterRoutes, reportRouteUnlessGone -->
<!-- source: internal/component/iface/register.go -- writtenRoutePriorities, handleRouterDiscovered, handleRouterLost, writeRemainingRouter, handleLinkUpIPv6, demoteKernelDefault, restoreKernelDefault -->
<!-- source: internal/component/iface/ra_rdnss.go -- acceptsRA -->
<!-- source: internal/component/iface/link_queue.go -- linkEventQueue.push, applyLinkEvent -->
<!-- test: internal/plugins/iface/netlink/monitor_router_linux_test.go TestCarrierLossLosesNoRouter, TestRouterHeardAfterTheLinkCameBack, TestRouterThatBecomesAHost, TestRouterThatReturnsAsAHost, TestRoutersKeptAreBounded, TestLostRouterNamesItsCause, TestCompleteListLosesTheRoutersItLacks, TestCompleteListKeepsWhatIsKnown, TestSilentRouterIsHeardAgain, TestLossAfterAnAdminDown, TestRouteOvertakesTheNeighborMessages -->
<!-- test: internal/plugins/iface/netlink/router_routes_integration_linux_test.go TestRouterRoutesFollowTheKernel -->
<!-- test: internal/component/iface/router_lifetime_test.go TestRouterThatSaysLifetimeZeroIsLeft, TestRouterLifetimeEnds, TestNewMetricOfTheKernelMovesNothing, TestKernelRouteThatWouldWinIsRemoved, TestBounceKeepsTheRouterForItsLifetime, TestMoveKeepsTheRouterForItsLifetime, TestRoutesThatCannotBeRead, TestRouterThatIsAHostNow, TestRouterLostAfterAnAdminDown, TestRefusedRouteAtLinkUpIsTriedAgain -->
<!-- test: internal/component/iface/router_announced_again_test.go TestAnnouncedAgainWritesTheMissingRoute, TestCommitMovesTheLearnedRouteToItsNewPriority, TestSecondRouterAnnouncedAgainLeavesTheGateway, TestCoalescedBounceWritesTheRouteTheKernelDeleted, TestCoalescedBounceWritesTheDHCPRoute, TestUnacceptedAdvertisementWritesNoRoute, TestCommitWritesTheRouteOfARouterKnownBefore, TestLostRouterLeavesTheGatewayThatIsThere, TestLinkUpThatWritesNoRouteIsReported, TestRemainingRouterNotWrittenIsReported -->

**A card that comes back.** Ze sets `ra_defrtr_metric` to 4278198271 and
`accept_ra_defrtr` to 1 on an interface with a `route-priority` and `accept-ra 2`. The second
undoes the 0 of a former Ze. Both are defaults of the sysctl component with a source of their
own. Ze clears that source when the configuration no longer asks for them and when it stops,
and the values from before Ze return. A 0 that a former Ze left when it crashed cannot be
told from one that an operator wrote, so it returns too.

A card that is unplugged and comes back is a new device with a new index, and the values are
lost. Each second Ze compares the index with the one it read before it wrote them. When they
differ it writes them again, and writes its own route. A card that arrives between a commit
and the first of these looks is found the same way. When a write fails, Ze tries it again
each second. Only the first failure is a warning.
<!-- source: internal/component/iface/instance_route.go -- tableFor, deviceRoute.add, refreshRouterRoutes, refreshDHCPRoutes, raDevices.suppressForConfig, raDevices.suppressReturned, raDevices.retryFailed -->
<!-- source: internal/component/iface/pppoe_instance.go -- joinInstance, pppoeNeedsRestart, recheckInstance -->
<!-- source: internal/component/iface/reconcile_ra.go -- reconcileRA, RASenderSpec -->
<!-- source: internal/plugins/iface/ra/wan_defaults.go -- defaultsWatch -->
<!-- source: internal/component/iface/register.go -- runEngine, OnConfigComplete and the link worker -->
<!-- test: internal/component/iface/engine_learned_test.go TestReloadEndRefreshesLearnedRoutes, TestResyncSuppressesReturnedCard -->
<!-- test: internal/component/iface/instance_route_test.go TestLearnedRouteTakesUnitTable, TestFailedSuppressionTriedAgain, TestCommitSuppressesAfterFailure -->

## The doctor compares the kernel with the applied config

The check `iface-network-instances` runs in the daemon at each `ze show doctor`, and writes
nothing. It reads what another program can change after an apply: the VRF devices, the
masters of the interfaces, the routing rules, the unreachable default routes and the three
socket values. It takes the members from `instanceMembers`, as `placeInterfaces` does, so
both have one answer to which interface belongs where.

The config it compares with is `runningConfig`: the one `applyAndPublish` applied last, or
the one before it when an apply failed. The saved config can hold a change that no apply has
seen, and a finding on that would be false.

| The kernel | The finding |
|---|---|
| gives no answer to one of the reads | a warning that Ze cannot tell, for that part only. The other parts are still judged |
| holds no device for a member that Ze does not make | a warning that the member is not in its instance yet |
| has a rule of another program at 1000 or 1001 that does the same as the one an instance needs | none, because the lookup works |
| runs without IPv6 (`ipv6.disable=1`) | none on the IPv6 rules and routes |
| has a VRF device that Ze did not make, with the table of an instance | an error, because its interfaces take the routes of that instance |
| holds no VRF device, and the config names no instance | none, after that one read |

A reload applies nothing when the config did not change, so no fix is a reload. It is the
`ip` or `sysctl` command that puts the one thing back, or `ze request restart` where Ze has
to make a device again. A commit that changes `network` or `interface` also makes the lost VRF
device of an instance again
([a lost VRF device](../config/apply-ordering.md#a-lost-vrf-device)). The restart is the fix
that needs no change of the config. Five fixes need care:

| The fix | What it takes care of |
|---|---|
| for the local rule | it adds the rule at 1001 first, and joins the delete of the one at 0 with `&&`. When the add fails, the router keeps the rule it has |
| that deletes a device with interfaces under it | it sets down each one that is up first, and the finding names them. The kernel would put them in the default instance as they are. The refusal of a config does the same |
| of two commands | `&&` joins them. After a first one that failed, the second would set up a parent, and the kernel a VLAN over it that is not in its instance |
| for a rule or a route that is missing | the command names the protocol that Ze looks for, so Ze removes it with the last instance |
| for a rule of another program | the kernel deletes the first rule that has everything the command names. When that would be another rule, the fix is the command that lists both, and the operator chooses |

For a VRF device made by hand, the fix is the config lines that make it a network instance,
with every interface the device holds: Ze takes out an interface that no line names. When
Ze cannot take the device over, a finding on an interface gives the command that takes that
interface out, and one on the rules gives the command that lists the VRF devices.
<!-- source: internal/component/iface/doctor_instance.go -- checkInstances, instanceInspection, readFamilies, configureForeign, judgeLocalRule, deleteRuleFix -->
<!-- test: internal/component/iface/doctor_instance_test.go TestInstanceDoctorChecks, TestInstanceDoctorUnread, TestInstanceDoctorWithoutIPv6, TestInstanceDoctorWithNoInstance -->
<!-- test: internal/component/iface/instance_commands_linux_test.go TestIntegrationInstanceDoctorCommands -->
<!-- source: internal/component/iface/running_config.go -- runningConfig, policyInterfaces -->
<!-- source: internal/component/iface/resolve.go -- setResolverConfig -->

## A host address is an address of the default network instance

A feature that runs in the default instance only chooses or checks addresses of
the default network instance, whereas a VRF-aware feature such as BGP evaluates
each instance against that instance's own addresses (`network.InterfaceAddrsInInstance`,
`network.InterfacePrefixesInInstance`, `network.AddressInDetectionInInstance`,
and `network.AddressOwedInInstance`, backed by `iface`'s per-instance
`owedAddresses.owesInInstance`). An address that only a member of a named
instance holds is not reached from the default instance, so default-only
features MUST NOT read the plain list of the host. A member is a link whose
master is a VRF device with Ze's mark. The members of a VRF device that Ze did
not make count as interfaces of the default instance. One rule decides it,
`vrfnet.LinksInside`, and the reader takes the entry that fits what it reads:

| The reader needs | It calls |
|---|---|
| addresses only (default instance): LDP, IKE, default-instance BGP | `network.InterfaceAddrs`, in place of `net.InterfaceAddrs` |
| addresses, DAD, or owed addresses of one named network instance: multi-VRF BGP | `network.InterfaceAddrsInInstance`, `network.InterfacePrefixesInInstance`, `network.AddressInDetectionInInstance`, `network.AddressOwedInInstance` |
| the interface list of the backend: default-instance OSPF, sFlow, `dhcp-auto` | `iface.ListDefaultInstanceInterfaces`. It reads membership from the list itself, because an index of the VPP backend is not a kernel index |
| the interface list of one named network instance: named-instance OSPF | `iface.ListInstanceInterfaces(name)`. Returns only links whose master is Ze's VRF device for `name`, so named-instance router-id derivation reads strictly its own instance's interfaces |
| `net.Interfaces`: the self-signed certificate, the container doctor | `vrfnet.InstanceLinks` |
| links it has listed already: RSVP-TE | `vrfnet.InstanceLinksIn`, because its netlink handle can be in another network namespace than the calling thread |
| VRF device startup found-vs-created state (RFC 4724 F-bit) | `iface.InstanceDeviceStartup` / `iface.InstanceForwardingPreserved`, recorded on the first startup `placeInterfaces` pass. A reload that makes the device again changes it to created, and so does the undo of a `placeInterfaces` run that had deleted the device |
<!-- source: internal/component/iface/address_owed.go -- owedAddresses.owesInInstance, owedBy -->
<!-- source: internal/component/iface/instance_startup_state.go -- InstanceDeviceStartupState, InstanceDeviceStartup, InstanceForwardingPreserved -->
<!-- test: internal/component/iface/address_owed_test.go TestOwedAddressesInInstance -->
<!-- source: internal/component/iface/instance_place.go -- instancePlacer.deleteDevices -->
<!-- test: internal/component/iface/instance_startup_state_test.go TestForwardingStatePerInstance -->
<!-- test: internal/component/iface/instance_startup_undo_test.go TestUndoneDeleteOfAVRFDeviceIsNoSurvivor -->

`InstanceLinks` asks the kernel as little as it can, because the BGP aggregate reads the
addresses for each route change:

| What the process knows (`vrfnet.CurrentPresence`) | `InstanceLinks` |
|---|---|
| it has an instance, or had one | lists the links, even when somebody deleted the l3mdev rule |
| the interface monitor watches the links, and saw no instance | answers "none", with no request to the kernel |
| nobody watches the links | lists the policy rules, and stops there when no l3mdev rule exists |

The monitor says that it watches (`vrfnet.Watching`) after its first complete list of the
links, which comes after its subscription. A VRF device that an earlier run left is in that
list and is marked first. The monitor takes its word back when it stops, or when it can
have missed a link message. A router with no interface block runs no monitor, so there each
read lists the rules.

A kernel built without policy rules answers "not supported" to that list. A VRF device
needs them, so this too means that there is no instance. Any other failed read is an error, never an empty list. A reader that asks about one named
interface, or about an address it was given, needs none of these.
<!-- source: internal/core/vrfnet/members.go -- LinksInside -->
<!-- source: internal/core/vrfnet/links_linux.go -- InstanceLinks, InstanceLinksIn, hasNoRuleSupport -->
<!-- source: internal/core/vrfnet/inuse.go -- CurrentPresence, Watching -->
<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- seedLinkNames, linkMessageLost -->
<!-- test: internal/core/vrfnet/vrfnet_linux_test.go TestInstanceLinksFollowThePresence, TestInstanceLinksWithNoRuleSupport -->
<!-- test: internal/plugins/iface/netlink/instance_use_linux_test.go TestMonitorSaysThatItWatches -->
<!-- source: internal/core/network/connected_linux.go -- InterfaceAddrs -->
<!-- source: internal/component/iface/instance_members.go -- ListDefaultInstanceInterfaces, ListInstanceInterfaces -->
<!-- test: internal/component/iface/host_address_test.go TestHostAddressReadersLeaveOutMembers -->

## A socket is named by its instance and its address

Two network instances can hold the same address, and TCP can have the same port open in
both. So the address alone does not name a listening socket. `vrfnet.Endpoint` is the pair of
an instance and an address. It is comparable, so a comparison of two lists of sockets sees a
move between two instances.

Its text is the address alone for the default instance (`192.0.2.1:22`), and the instance
follows the address for a named one (`192.0.2.1:22 in network instance mgmt`). An endpoint
whose instance nobody stated is refused, and never read as the default instance.

The hub moves the listeners of SSH, the web interface, the looking glass, REST, gRPC and MCP by
these pairs, so an entry that changes only its instance is a move. SSH opens each listener in
the instance of its endpoint. The other five servers open listeners in the default instance
only. Each of them refuses an endpoint of a named instance with an error that names the address
and the instance, and opens nothing.
<!-- source: internal/component/ssh/listener_open.go -- openListener -->
<!-- source: cmd/ze/hub/listener_migrate.go -- Reconfigurable, listenerDiff, detectConflicts -->
<!-- source: internal/core/network/instance_endpoints.go -- DefaultInstanceAddresses -->
<!-- test: cmd/ze/hub/listener_named_instance_test.go TestServersRefuseANamedInstanceListener -->

A socket that is bound to a VRF device is lost with the device. The listener that waits for the
device and opens again is described in
[BFD](../bfd.md#a-listener-follows-the-vrf-device-of-its-instance), beside the follower it uses.
<!-- source: internal/core/vrfnet/endpoint.go -- Endpoint, NewEndpoint, Validate, String -->
<!-- test: internal/core/vrfnet/endpoint_test.go TestEndpointText, TestEndpointIsAKey -->

## Address origin comes from the kernel

ze does not run a Router Advertisement client. `addrOrigin()` maps the
`IFA_F_*` flags the kernel reports to `AddrInfo.Origin`, which is one of
static, slaac, temporary or dynamic. ze classifies what the kernel
autoconfigured and rides the existing coalesced netlink monitor. `AddrInfo`
also carries the valid and preferred lifetimes, and both reach `show interface`
JSON and the address event stream with no new surface.

<!-- source: internal/plugins/iface/netlink/slaac_linux.go -- addrOrigin -->
<!-- source: internal/component/iface/iface.go -- AddrInfo -->

`InterfaceInfo.DADReported` says whether a flagless IPv6 address completed
DAD: it is true from the kernel backend and from the VPP backend while its
monitor has enabled VPP core `ip6_dad` (`dadTracker.active()`), and false
whenever VPP DAD monitoring is inactive or `ip6_dad` setup failed, on any
backend that reads addresses without DAD state, and wherever `AddressesRead` is
false. A reader MUST NOT take a flagless address as unique where it is false. A
nil `Stats` means the counters were not read, never zero counters.
<!-- source: internal/component/iface/iface.go -- InterfaceInfo -->
<!-- source: internal/plugins/iface/vpp/query.go -- fillAddresses -->
<!-- source: internal/plugins/iface/vpp/dad.go -- dadTracker -->

A manually added IPv6 address with a finite valid and preferred lifetime has
`IFA_F_PERMANENT` clear, so it is flag-equivalent to a SLAAC address. An
integration test classifies `origin=slaac` against the real kernel with no
radvd and no RA daemon.

## RA options the kernel hands up

The netlink monitor also joins `RTNLGRP_ND_USEROPT`. For every Router
Advertisement the kernel accepts (its `accept_ra` lets it process the RA,
`ndisc_router_discovery` in `net/ipv6/ndisc.c`), the kernel sends each option
it does not consume itself (RDNSS, DNSSL, Prefix Information, PREF64) as one
`RTM_NEWNDUSEROPT` message. The monitor emits each as an
`(interface, nd-user-option)` event carrying the device name, the RA's source
address and the option bytes as received. It reads that socket on a goroutine
of its own, apart from the link, address and neighbor loop, so the subscriber
may do its one registry write on it.

The interface component consumes the RDNSS options: a unit with `accept-ra`
set above 0, and an enabled pppoe-client whose `ipv6 accept-ra` is above 0
(matched by its session device, which the dialer names after the client),
gets an `ra` resolver record (`docs/features/dns-resolver.md`,
"Where the router's servers come from"). A unit or a client in a named network
instance gets none. The other option types have no
consumer yet.
<!-- source: internal/plugins/iface/netlink/nduseropt_linux.go -- decodeNDUserOpt, readNDUserOpts, handleNDUserOpt -->
<!-- source: internal/component/iface/ra_rdnss.go -- raRDNSS.handle, raRDNSS.setTargets, raRDNSS.targetFor -->

## Carrier events are queued per interface, never dropped

The event bus dispatches a subscriber synchronously on the emitter's goroutine,
and for a link event that goroutine is the netlink monitor's own read loop. A
subscriber that does netlink API work there stops the loop, and the kernel-side
subscription queue overflows behind it. So the `up`, `down`, `router-discovered`
and `router-lost` subscribers do no route work at all: each pushes onto a queue, and
one worker goroutine does every route call. The push also counts the event in the
metrics, and gives a device that nobody configured its lines there. For that it waits
only for the locks of the metrics, which are held for work in memory and never while
the kernel or VPP is asked.
<!-- source: internal/component/iface/metric_link.go -- noteLinkDevice, countLinkEvent -->

The queue holds ONE pending entry per subject: an interface for a carrier
transition, an (interface, router) pair for a router transition. A second push
for a subject that is still pending replaces the first. The consumers act on the
state a subject ended in, and the memory it costs is bounded by the number of
subjects with an unconsumed event. A carrier entry also says that the carrier
changed while it waited, because the kernel can have deleted the default
routes in between.

The replaced design was a 16-deep channel with a `default:` branch that dropped
the event when the buffer was full. A config commit was exactly when it filled,
because the commit holds the lock the worker takes across DHCP client stop and
start. The route handlers are idempotent by their recorded metric state, which
is what makes them safe against a duplicate event and helpless against a missing
one: a dropped `up` after an applied `down` left the default route at
`route-priority + 1024` with the link up, and nothing read live carrier state
afterwards to repair it.

Two things read live carrier state now. The worker applies the queued final
state, and a resync compares the recorded metric state against the interface
list the rate tracker already dumps every second, moving a route only where the
two definitely contradict each other. A recorded state of "unknown" is not a
contradiction: a DHCP lease sets it on every renewal, and repairing it would
re-install the route the client has just installed.

## The Linux side of a data-plane interface

VPP keeps its interfaces outside Linux, and BGP listens on a Linux address. So
with the `vpp` backend each interface that can hold an address gets a Linux
device, its Linux side. The backend offers this as the optional capability
`HostSideBackend`. The kernel backend does not have it, and every step below then
does nothing.

An enabled Ethernet port, a VLAN, a tunnel (VXLAN included), a WireGuard
interface, a dummy and a bond get one. A bond member and a mirror destination get
none, because they carry the traffic of another interface, and VPP takes neither
while it has a pair. A bridge gets none. The device has the configured name. A
VLAN has the device name of its parent, a dot and the VLAN id.

One apply does this in order:

1. It reads the pairs VPP holds.
2. A dummy or a bond gets its Linux side as soon as it is made, before it goes up.
3. A port that must have no Linux side any more loses it: it is now a bond member
   or a mirror destination, it is disabled, or it left the config. The VLANs lose
   theirs first. Linux deletes a VLAN device with the device of its parent, and
   VPP would then delete its own VLAN.
4. Members are added and VLANs are made. Before a VLAN is made on a parent that has
   a Linux side, the backend refuses a name that another Linux device has. VPP
   would take that device.
   A new VLAN is set up at once: VPP makes it down, and gives its Linux side the
   state it has then. The first apply after a start also sets up a VLAN that was
   there and is down. A later apply leaves it as it is.
5. The ports, tunnels and VLANs get their Linux sides, each parent before its VLANs.
6. The backend copies the addresses that VPP held before the pair. An operation of
   the same commit can have added one, and so can an earlier Ze.
7. The addresses are added. VPP copies each to its Linux side.

A port, VLAN or tunnel that can have no Linux side goes on without one, and
`ze doctor` says why. A pair that VPP refuses for a dummy or a bond fails the
commit. When VPP does not answer, the commit fails too. BGP waits for an address
while a commit brings it (`docs/architecture/bgp/interface-event-reactions.md`).
It does not wait for one whose interface has no Linux side in Ze's own namespace.

The undo removes only the pairs that this apply made, and makes again only those
that it removed. An interface that the undo makes again gets its Linux side with it.

Ze turns off two kernel settings on each Linux side it made, `accept_ra` and
`autoconf` of `net.ipv6.conf.<device>`. They are a guard. VPP v26.06 keeps the router
advertisements that a port receives, so the Linux side gets none. If one did reach it,
the kernel could learn a default route from it. In Ze's own namespace the sysctl component
writes them as defaults, so a value of the operator wins. The backend writes them
in another namespace, and where no sysctl component runs. When one cannot be
written, a port, a VLAN or a tunnel loses its Linux side, with those of the VLANs
over it, and keeps forwarding. A dummy and a bond keep theirs, and the next commit
tries again. A second commit of one config makes no pair and writes no setting.
A kernel with no IPv6 (`ipv6.disable=1`) has neither setting and ignores router
advertisements, so there Ze writes nothing and keeps every Linux side.

A connection to a VPP that kept its interfaces also asks for the Linux sides that
are missing, because no commit may come after the cause is gone. Under
`vpp/adopted`, `iface` reconciles without a config reload, while absent VPP
ports reported via `AbsentPortTracker` are watched by `iface-vpp`'s late-port
worker (`pollAbsentPorts`) and applied automatically when VPP exposes them.
`ResolveLinuxControl` refuses to treat a control device belonging to another
network namespace as living in Ze's namespace unless that namespace is configured.

<!-- source: internal/component/iface/host_side.go -- HostSideBackend, HostSideKind, HostSidePlace -->
<!-- source: internal/component/iface/host_side_apply.go -- openHostSides, hostSidePass, hostSideCreator, giveHostSide, remakeHostSide, giveHostSidesOnConnect -->
<!-- source: internal/component/iface/host_side_settings.go -- hostSideSettings, writeHostSideLeaf, kernelIPv6Off -->
<!-- source: internal/component/iface/config_apply.go -- applyConfigPass, recreateManagedInterface, reconcileOnVPPEvent -->
<!-- test: internal/component/iface/host_side_apply_test.go TestApplyPairsPortsBeforeAddresses, TestApplySkipsPairForMembersAndMirrors, TestApplyMovesPairWithBondMembership, TestApplyRemovesPairOfDroppedPort, TestApplyUndoKeepsEarlierPairs, TestPortPairRefusalKeepsForwarding, TestApplyRemovesPairWhenSettingFails, TestApplyStopsRouterAdvertisementsOnPair, TestReconnectMakesTheMissingPair -->

## Restoring configured IPv6 addresses

Linux can remove IPv6 addresses when a device is taken administratively down.
Once the device is back up, Ze uses the rate tracker's existing interface scan
to find missing static IPv6 addresses on enabled units. The worker rechecks
the device before adding the missing addresses and waits until any reload that
changed an interface is complete. A member that is not in its network instance
gets no address. DHCPv6 and SLAAC still manage their own
addresses. An administrative bounce needs no configuration reload.

<!-- source: internal/component/iface/static_ipv6.go -- restoreStaticIPv6, restoreIPv6Prefixes -->
<!-- test: internal/component/iface/instance_owed_test.go TestStrayMemberGetsNoAddress, TestStaticIPv6RestoreChecksTheMaster -->

## The resolver fan-out discards the oldest, never the newest

A second subscriber reads the same three events: the logical-name resolver. It
invalidates its cached binding for every logical name the device backs, then
fans a `LinkEvent` out to that name's subscribers. Among them are the IS-IS, OSPF,
OSPFv3, LDP and VRRP transports, the router-advertisement sender, and the
flow-export sampling worker, which resolves the name again at each event.

It does no I/O either, for the same reason. Until 2026-08-22 it asked the
backend for the device's hardware MAC on every `up` and `appeared` event, so a
freshly appeared device could reach a mac/match binding it had never been bound
to. That was a plugin round-trip on the read loop wherever the backend is not
the kernel. It now reaches those bindings without the MAC: an appearing device
wakes every mac/match name that does not currently know its device, and each
woken consumer re-resolves and gets the same answer. The set is empty in the
steady state, because a successful resolve caches its binding.

Its per-subscriber sends stay non-blocking, so a subscriber that falls behind
loses an event rather than stalling the read loop. WHICH event it loses is the
guarantee. `sendLatest` discards the OLDEST event buffered for that subscriber
and delivers the new one, so the state an interface ENDED in always arrives.

Both link-event paths (`onLinkEvent` and the `EventCreated` subscriber that
wakes late-port reconciliation) read the active backend, its name, and its
generation from one atomic state value without acquiring `backendsMu`, so a
link event waits for no backend reload.
The subscriber is then late by the middle of a burst, and never left believing
the wrong final state. Each discard is counted in `ze_interface_events_total`
with `about="link"` and `result="resolver-dropped"`. A subscriber of a unit, such
as `wan0.100`, counts for the interface `wan0`, because a link has no label `unit`.
<!-- source: internal/component/iface/metric_link.go -- countLinkEventByName -->

The direction is load-bearing, and a per-consumer audit is what it replaces.
Three consumers re-attempt on a timer (30 seconds for the IS-IS, OSPF and
OSPFv3 rescans, 5 seconds for the LDP discovery retry) and VRRP recomputes
readiness on every wake-up, so for those four a lost event costs latency. The
router-advertisement sender does not: `Sender.onLinkEvent` records a down in
`state.linkDown`, and its timer branch returns without rearming while that flag
is set, so the next `up` is the only thing that can restart advertisements.
Discarding the newest stopped advertisements on that interface for the life of
the process. Note also what the audit missed: it counted five subscribers when
the tree held six. One guarantee at the producer is what the next subscriber
inherits without anyone re-deriving it.

The two rescans are also narrower than "recompute from a full listing".
`RescanInterfaces` re-opens an enabled circuit that is closed. It never closes
one, and it reads no carrier state, so it repairs a lost `up` and not a lost
`down`. A circuit left open on a down link is then closed by the protocol's own
adjacency timer, which is the same outcome as a link that dies with no
notification at all.

<!-- source: internal/component/iface/link_queue.go -- the queue, the worker and the carrier resync -->
<!-- source: internal/component/iface/register.go -- the subscribers that push and the handlers the worker calls -->
<!-- source: internal/component/iface/resolve.go -- onLinkEvent, sendLatest, logicalsForLocked and the discard counter -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- Sender.onLinkEvent, state.linkDown and the timer branch that does not rearm -->
<!-- source: internal/plugins/isis/transport/transport.go -- rescanInterval, RescanInterfaces -->
<!-- source: internal/plugins/ldp/register.go -- ldpInterfaceRetry, waitForInterface -->
<!-- source: internal/component/plugin/server/engine_event.go -- EmitEngineEvent dispatches subscribers on the caller's goroutine -->

## When an interface on VPP is up

On VPP, `SwInterfaceEvent.Flags` reports what changed rather than the current
interface state, and sub-interface link changes arrive on the parent port's
index alone. An interface is operationally `up` (`detailsIsUp`) only when a
fresh `SwInterfaceDetails` carries both `ADMIN_UP` and `LINK_UP` (`AdminState`
keeps `ADMIN_UP` alone).

The VPP monitor handles `Deleted=true` notifications synchronously on its event
goroutine (evicting stale reused-index records or draining retained addresses
before `interface/down`) and turns every non-deletion event or adoption into a
coalesced single-slot request for an asynchronous `runLook` worker. The worker
reads `SwInterfaceDump` (and `PipeDump` when pipes exist) over a connection-bound
request (`allowConn`) outside `publicationMu`, excludes hidden pipe-internal
indexes and any index mutated by create/delete during the read (`indexMutSeq`),
and compares each live `detailsIsUp` result against `m.announced` under
`publicationMu`. Only changes from `m.announced` emit `interface/up` or
`interface/down`, leaving unannounced ports without a cable silent during
startup/restarts and omitting absent indexes so deletions order addresses first.

The same `runLook` worker orders `vpp/withdrawn` and `vpp/recovered` queues,
draining a queued withdrawal on monitor shutdown even if `m.stopped` closes
while a VPP read is in flight, and retries unanswered `vpp/recovered` reads
with addresses intact until both interfaces and addresses succeed. Both monitor
startup and `lookOnce` consult `vpp.IsWithdrawn()` (which clears before
`vpp/recovered` fires) so a monitor restarted during crash-loop stabilization
emits neither `up` nor `down` prematurely.
<!-- source: internal/plugins/iface/vpp/query.go -- detailsIsUp, detailsToInfo -->
<!-- source: internal/plugins/iface/vpp/monitor_look.go -- runLook, lookOnce, allowConn, vppIsWithdrawn -->
<!-- source: internal/plugins/iface/vpp/monitor.go -- startMonitor, stop, handleEvent, publishWithdrawn, publishRecovered -->
<!-- source: internal/component/vpp/doctor_recovery.go -- IsWithdrawn -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| In `ba1a94c8be`, the schema accepted `interface monitor loopback`, but the interface plugin read only the separate `interface loopback` container for loopback units. No registered interface kind consumed `monitor`. | ba1a94c8be, internal/component/iface/config.go parseIfaceConfigWithOptions, internal/component/iface/kind_registry.go registerKind | verified: read ze-iface-conf.yang and checked the parser and every register_kind_*.go registration at that commit | 2026-12-28 |
| Vendored `vishvananda/netlink` `Bond` and `BondSlave` expose `Mode`, `XmitHashPolicy`, `LacpRate`, `MinLinks`, `AdSelect`, `AdActorSysPrio`, `Primary`, `PrimaryReselect`, `FailOverMac`, `Miimon`, `UpDelay`, `DownDelay`, `BondSlave.State`, `MiiStatus`, `LinkFailureCount`, `PermHardwareAddr`, `AggregatorId`, `AdActorOperPortState`, and `AdPartnerOperPortState`, while omitting `IFLA_BOND_AD_LACP_ACTIVE` and leaving `parseBondData` `IFLA_BOND_AD_INFO` as an unimplemented `TODO`. | vendor/github.com/vishvananda/netlink/link.go NewLinkBond, vendor/github.com/vishvananda/netlink/link_linux.go addBondAttrs, vendor/github.com/vishvananda/netlink/link_linux.go parseBondData, vendor/github.com/vishvananda/netlink/link_linux.go parseBondSlaveData | verified: read vendored netlink link.go and link_linux.go in this checkout | 2026-12-21 |
| Ze's runtime kernel profile (`deploy/kernel/runtime/runtime.config` and `deploy/kernel/runtime/runtime.require`) currently omits `CONFIG_BONDING` (built kernel `7.3.0-ze` records `# CONFIG_BONDING is not set`), whereas `CONFIG_BRIDGE`, `CONFIG_VETH`, `CONFIG_DUMMY`, `CONFIG_VLAN_8021Q`, `CONFIG_WIREGUARD`, and `CONFIG_XFRM_INTERFACE` are built in (`=y`). | deploy/kernel/runtime/runtime.config, deploy/kernel/runtime/runtime.require | verified: inspected deploy/kernel/runtime/ and /boot/config-7.3.0-ze | 2026-12-21 |
| Linux 7.3 UAPI (`include/uapi/linux/if_link.h`) defines `IFLA_BOND_AD_LACP_ACTIVE` (29, `u8`: `0`=passive, `1`=active), `IFLA_BOND_AD_INFO_*` (aggregator, num_ports, actor_key, partner_key, partner_mac), and `IFLA_BOND_SLAVE_*` (state, mii_status, link_failure_count, perm_hwaddr, queue_id, ad_aggregator_id, ad_actor_oper_port_state `u8`, ad_partner_oper_port_state `u16`, prio, actor_port_prio, ad_churn_actor_state, ad_churn_partner_state), and defines no netlink attribute for per-member LACPDU packet counters. | https://github.com/torvalds/linux v7.3 include/uapi/linux/if_link.h | verified: read /usr/include/linux/if_link.h lines 1490-1557 on kernel 7.3.0-ze | 2026-12-21 |
| In Linux bonding (`drivers/net/bonding/`), `bond_enslave` copies the first slave's MAC onto a bond whose address type is `NET_ADDR_RANDOM` (`bond_set_dev_addr` -> `NET_ADDR_STOLEN`), preserves the bond MAC when subsequent slaves are appended or an explicit MAC is set (`NET_ADDR_SET`), and sets `IFF_NO_ADDRCONF` after `dev_close` so enslaved slaves carry no active IPv6 link-local; `bond_3ad_set_carrier` checks `__agg_active_ports(active) < bond->params.min_links` so carrier-up non-collecting slaves do not satisfy `min_links`; `bond_options.c` permits live updates to `xmit_hash_policy`, `min_links`, `ad_actor_sys_prio`, `primary`, `primary_reselect`, and `miimon`, requires `BOND_OPTFLAG_IFDOWN` for `lacp_rate`, `lacp_active`, and `ad_select`, and requires `BOND_OPTFLAG_NOSLAVES` for `mode` and `fail_over_mac`. | https://github.com/torvalds/linux v7.3 drivers/net/bonding/bond_main.c bond_enslave, https://github.com/torvalds/linux v7.3 drivers/net/bonding/bond_3ad.c bond_3ad_set_carrier, https://github.com/torvalds/linux v7.3 drivers/net/bonding/bond_options.c bond_opts | verified: proven on rebuilt Ze runtime kernel 7.3.0-ze (CONFIG_BONDING=y) in QEMU via TestBondKernelCapProbeIntegration, TestBondLACPPeerAndMinLinksIntegration, TestBondStaticModesAndReloadFlagsIntegration, and TestBondMACAndLinkLocalIntegration | 2026-12-21 |
| On Linux 7.3.0-ze (`CONFIG_BONDING=y`), `bond_changelink` accepts live `IFLA_BOND_AD_ACTOR_SYS_PRIO` (attr 24) updates with ACK 0, while `bond_fill_info` omits `IFLA_BOND_AD_ACTOR_SYS_PRIO` (24), `IFLA_BOND_AD_USER_PORT_KEY` (25), and `IFLA_BOND_AD_ACTOR_SYSTEM` (26) from `RTM_NEWLINK` `IFLA_INFO_DATA` dumps. | internal/plugins/iface/netlink/bond_integration_linux_test.go TestBondStaticModesAndReloadFlagsIntegration | verified: observed raw RTM_NEWLINK IFLA_INFO_DATA attrs in QEMU on kernel 7.3.0-ze | 2026-12-21 |
| Linux v7.3 adds the l3mdev routing rule at priority 1000 when the first VRF device of a network namespace is created: for IPv4 and IPv6, and for the IPv4 and IPv6 multicast rules when the kernel is built with several multicast tables for that family. It never adds the rule again in that namespace, and the deletion of a VRF device never removes it. | https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_add_fib_rules, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_newlink, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_dellink | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 takes a running interface down and up again when it joins or leaves a VRF device, and the deletion of a VRF device does so to every member. The master is set or cleared first, while the interface still runs, and only then is the interface taken down. It refuses `lo`, another VRF device, and an interface that is already in a VRF. | https://github.com/torvalds/linux v7.3 drivers/net/vrf.c cycle_netdev, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_add_slave | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| When an interface joins a VRF, Linux v7.3 moves the local and connected routes of its addresses to the VRF table and drops every other route over the interface. Its global IPv6 addresses are lost when it goes down, unless `keep_addr_on_down` is set. | https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst, https://github.com/torvalds/linux v7.3 net/ipv6/addrconf.c addrconf_ifdown | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 accepts a new IPv4 route through a gateway only when it finds the gateway on a connected network. It looks in the table of the route first, unless that is the main table, and then by the routing rules. When the route names a member of a VRF, the lookup by the rules uses the table of the VRF, and both lookups accept only a route over that member. When the route names the VRF device, that lookup also uses the table of the VRF, but a miss can go on to the main table. When the route names no device, the lookup by the rules ends in the main table. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_semantics.c fib_check_nh_v4_gw, https://github.com/torvalds/linux v7.3 net/ipv4/fib_trie.c fib_lookup_good_nhc, https://github.com/torvalds/linux v7.3 net/ipv4/fib_rules.c __fib_lookup, https://github.com/torvalds/linux v7.3 net/l3mdev/l3mdev.c l3mdev_update_flow | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 looks up the gateway of a new IPv6 route in the table of the route first, and then by the routing rules with the device the route names. A route it finds over another device is refused with "no route to host". | https://github.com/torvalds/linux v7.3 net/ipv6/route.c ip6_route_check_nh, https://github.com/torvalds/linux v7.3 net/ipv6/fib6_rules.c fib6_lookup | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| When an interface goes down, Linux v7.3 deletes the IPv4 routes over it. When it comes up again the kernel adds the routes of its addresses, and no other route. Loss of carrier alone deletes no route. The kernel also deletes the routes over an interface that joins or leaves a VRF, and over one that loses its last IPv4 address. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c fib_netdev_event, https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c fib_inetaddr_event, https://github.com/torvalds/linux v7.3 net/ipv4/fib_semantics.c fib_sync_down_dev | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Once Linux v7.3 has found the gateway of a new IPv4 route on a connected network, it accepts the route when the interface is up. When that interface has lost its carrier, it accepts the route too and marks it link-down (`RTNH_F_LINKDOWN`). When the interface is not up, it refuses the route with "network is down". `fib_check_nh_v4_gw` is the same in v6.12. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_semantics.c fib_check_nh_v4_gw, https://github.com/torvalds/linux v6.12 net/ipv4/fib_semantics.c fib_check_nh_v4_gw | verified: read in the Linux v6.12 and v7.3 sources, not run | 2026-12-22 |
| For a packet received on a member of a VRF, Linux v7.3 compares the input interface of a routing rule with the VRF device, not with the member. The netfilter prerouting hook sees the packet twice, first with the member and then with the VRF device, and the input hook sees the VRF device. For an IPv6 packet, the input hook of Linux v6.12 sees the VRF device too. | https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_ip_rcv, https://github.com/torvalds/linux v7.3 net/core/fib_rules.c fib_rule_match, https://github.com/torvalds/linux v6.12 drivers/net/vrf.c vrf_ip6_rcv | verified: read in the Linux v7.3 source, and for IPv6 in the v6.12 source (`docs/architecture/gtsm.md`, "Rules of a link-local peer"), not run | 2026-12-22 |
| The nftables match `fib daddr type` with no interface flag treats a packet of a VRF member by kernel version. In Linux v6.12 and v6.15 it knows no VRF, and finds the addresses of the default instance only. From v6.16, and in v7.3, it looks in the table of the VRF. With the flag for the input interface, all of them find an address of the VRF only when that interface holds it, and not when another member does. For a packet of an interface in no VRF, all of them read the local table. | https://github.com/torvalds/linux v6.12 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type, https://github.com/torvalds/linux v6.12 net/ipv6/netfilter/nft_fib_ipv6.c __nft_fib6_eval_type, https://github.com/torvalds/linux v6.15 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type, https://github.com/torvalds/linux v6.16 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type, https://github.com/torvalds/linux v6.16 net/ipv6/netfilter/nft_fib_ipv6.c __nft_fib6_eval_type, https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c __inet_dev_addr_type | verified: read in the Linux v6.12, v6.15, v6.16 and v7.3 sources, not run | 2026-12-22 |
| In Linux v7.3 `raw_l3mdev_accept` is 1 by default, so a raw socket bound to no device receives the packets of every VRF. `tcp_l3mdev_accept` and `udp_l3mdev_accept` are 0 by default. | https://github.com/torvalds/linux v7.3 net/ipv4/raw.c, https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| A TCP MD5 key set in Linux v7.3 without an interface index matches a peer in any VRF, so a socket bound to a VRF device needs no other form of the option. | https://github.com/torvalds/linux v7.3 net/ipv4/tcp_ipv4.c __tcp_md5_do_lookup | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 cannot change the table of a VRF device: the VRF driver has no change operation, and the kernel answers such a request with "operation not supported". | https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_link_ops, https://github.com/torvalds/linux v7.3 net/core/rtnetlink.c rtnl_changelink | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| In Linux v7.3 a socket bound to a device holds the index of that device, and the deletion of the device does not change it. A device made again with the same name gets a new index, so the socket stays bound to the device that is gone. | https://github.com/torvalds/linux v7.3 net/core/sock.c sock_bindtoindex_locked, https://github.com/torvalds/linux v7.3 net/core/dev.c dev_index_reserve | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| When an interface joins or leaves a VRF, Linux v7.3 keeps its IPv4 addresses and sends no netlink address message for them. | https://github.com/torvalds/linux v7.3 net/ipv4/devinet.c inetdev_event, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c cycle_netdev | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| A VLAN device of Linux v7.3 follows the state of its parent in deferred work, which reads the state of the parent when it runs. A parent that is down and up again before the work runs leaves the VLAN device up. A parent that stays down takes the VLAN device down with it, and up again when the parent is up. The VLAN device keeps its own master when its parent joins a VRF. | https://github.com/torvalds/linux v7.3 net/8021q/vlan.c vlan_device_event, https://github.com/torvalds/linux v7.3 net/8021q/vlan_dev.c vlan_dev_work | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| A VLAN with `VLAN_FLAG_LOOSE_BINDING` does not follow its parent up or down, in Linux v6.12 and v7.3. The kernel reads the flag when the parent changes, and v7.3 reads it in the deferred work. A netlink request for a VLAN that is there sets only the flags of its mask, whether the VLAN is up or down. | https://github.com/torvalds/linux v7.3 net/8021q/vlan_dev.c vlan_dev_work, https://github.com/torvalds/linux v7.3 net/8021q/vlan_dev.c vlan_dev_change_flags, https://github.com/torvalds/linux v7.3 net/8021q/vlan_netlink.c vlan_changelink, https://github.com/torvalds/linux v6.12 net/8021q/vlan.c vlan_device_event | verified: read in the Linux v6.12 and v7.3 sources, not run | 2026-12-22 |
| In Linux v7.3 a network device has at most one master, whatever its kind (a bridge, a bond or a VRF device). A second one is refused with "device or resource busy". | https://github.com/torvalds/linux v7.3 net/core/dev.c __netdev_upper_dev_link | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| The rule for the local table that Linux v7.3 adds at priority 0, for IPv4 and IPv6, is not a permanent rule. It can be deleted, and added again at another priority. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_rules.c fib_default_rules_init, https://github.com/torvalds/linux v7.3 net/ipv6/fib6_rules.c fib6_rules_net_init, https://github.com/torvalds/linux v7.3 net/core/fib_rules.c fib_delrule | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| A lookup of Linux v7.3 that finds no route in the table of one routing rule continues with the next rule. An unreachable route ends the lookup, and the sender of a forwarded packet gets an ICMP unreachable message. The kernel's VRF guide gives an unreachable default route at metric 4278198272 for this purpose: any other default route of the table wins over it. | https://github.com/torvalds/linux v7.3 net/core/fib_rules.c fib_rules_lookup, https://github.com/torvalds/linux v7.3 net/ipv4/route.c ip_error, https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| In Linux v7.3 `CONFIG_NET_VRF` can be built in or be the module `vrf`. It depends on `CONFIG_NET_L3_MASTER_DEV`, on `CONFIG_IP_MULTIPLE_TABLES` and, in a kernel with IPv6, on `CONFIG_IPV6_MULTIPLE_TABLES`. | https://github.com/torvalds/linux v7.3 drivers/net/Kconfig NET_VRF, https://github.com/torvalds/linux v7.3 net/l3mdev/Kconfig NET_L3_MASTER_DEV | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| A VRF of Linux v7.3 acts on layer 3 and above only. Programs and protocols of layer 2, such as LLDP, work on a member as on any other interface. | https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| In Linux v7.3 a socket bound to a member of a VRF, or to the VRF device, receives a packet that arrives on that member. A socket bound to no device receives it only when the l3mdev value of its protocol is 1. For TCP, the same address and port can be open once in a VRF and once outside it. For UDP they cannot: the second bind fails with "address already in use", in both orders, unless both sockets set `SO_REUSEADDR`. Two sockets bound to two VRF devices can have the same UDP port. IPv6 neighbour discovery (router and neighbour solicitations and advertisements, and redirects) is the exception: the packet stays on the member, so a raw socket bound to no device receives it whatever the value, and a socket bound to the VRF device does not. | https://github.com/torvalds/linux v7.3 include/net/inet_sock.h inet_bound_dev_eq, https://github.com/torvalds/linux v7.3 net/ipv4/inet_connection_sock.c inet_csk_get_port, https://github.com/torvalds/linux v7.3 net/ipv4/udp.c udp_lib_lport_inuse, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_ip6_rcv, https://github.com/torvalds/linux v7.3 include/linux/ipv6.h inet6_sdif, https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| In Linux v7.3 a raw IPv6 socket bound to a member of a VRF receives the packets that arrive on that member, neighbour discovery included, with `raw_l3mdev_accept` 0. | https://github.com/torvalds/linux v7.3 net/ipv6/raw.c raw_v6_match, https://github.com/torvalds/linux v7.3 include/linux/ipv6.h inet6_iif, https://github.com/torvalds/linux v7.3 include/net/inet_sock.h inet_bound_dev_eq | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 sends a link message (`RTM_NEWLINK`) when a device gets or loses its master. | https://github.com/torvalds/linux v7.3 net/core/rtnetlink.c rtnetlink_event, https://github.com/torvalds/linux v7.3 net/core/dev.c NETDEV_CHANGEUPPER | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 looks the outer packet of a GRE, GRETAP, IPIP, SIT or IPv6 tunnel up by the underlay device and the mark the tunnel names, that of a WireGuard interface by no device but its mark, and that of a VXLAN interface by its underlay device and the mark of the inner packet. A VRF the tunnel or WireGuard interface itself is in has no part in that lookup. | https://github.com/torvalds/linux v7.3 include/net/ip_tunnels.h ip_tunnel_init_flow, https://github.com/torvalds/linux v7.3 net/ipv4/ip_tunnel.c ip_tunnel_xmit, https://github.com/torvalds/linux v7.3 net/ipv6/sit.c ipip6_tunnel_xmit, https://github.com/torvalds/linux v7.3 net/ipv6/ip6_tunnel.c ip6_tnl_xmit, https://github.com/torvalds/linux v7.3 net/ipv6/ip6_gre.c, https://github.com/torvalds/linux v7.3 net/ipv4/udp_tunnel_core.c udp_tunnel_dst_lookup, https://github.com/torvalds/linux v7.3 drivers/net/wireguard/socket.c send4 | verified: read in the Linux v7.3 source, not run. An IPv6 tunnel with the flag `IP6_TNL_F_USE_ORIG_FWMARK`, which Ze does not set, takes the inner packet's mark too | 2026-12-22 |
| Linux v6.12 and v7.3 look the outer packet of a tunnel-mode IPsec SA up with mark 0 when the SA has no output mark, whatever the mark of the inner packet. An SA with an output mark uses that mark, with the bits of the inner packet's mark outside its mask. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_policy.c xfrm_bundle_create, https://github.com/torvalds/linux v6.12 net/xfrm/xfrm_policy.c xfrm_bundle_create, https://github.com/torvalds/linux v7.3 net/ipv4/xfrm4_policy.c __xfrm4_dst_lookup, https://github.com/torvalds/linux v6.12 net/ipv4/xfrm4_policy.c __xfrm4_dst_lookup, https://github.com/torvalds/linux v7.3 net/ipv6/xfrm6_policy.c xfrm6_dst_lookup, https://github.com/torvalds/linux v6.12 net/ipv6/xfrm6_policy.c xfrm6_dst_lookup, https://github.com/torvalds/linux v7.3 include/net/xfrm.h xfrm_smark_get | verified: read in the Linux v6.12 and v7.3 sources, not run. Ze sets no output mark (`internal/component/ike/dataplane/xfrm_linux.go`, `xfrmStateFromParams`) | 2026-12-22 |
| Linux v6.12 and v7.3 keep the mark of a packet that a virtual device passes back into the receive path of the same network namespace: over a veth pair, from a bridge, a macvlan, a VRF device or the loopback device, and for the inner packet of a GRE, IPIP, IPv6 or VXLAN tunnel or of IPsec. The mark goes when the packet crosses to another network namespace, and always when it leaves a WireGuard interface. | https://github.com/torvalds/linux v7.3 net/core/skbuff.c skb_scrub_packet, https://github.com/torvalds/linux v6.12 net/core/skbuff.c skb_scrub_packet, https://github.com/torvalds/linux v7.3 include/linux/netdevice.h ____dev_forward_skb, https://github.com/torvalds/linux v6.12 include/linux/netdevice.h ____dev_forward_skb, https://github.com/torvalds/linux v7.3 net/core/dev.c __dev_forward_skb, https://github.com/torvalds/linux v7.3 drivers/net/veth.c veth_forward_skb, https://github.com/torvalds/linux v6.12 drivers/net/veth.c veth_forward_skb, https://github.com/torvalds/linux v7.3 net/bridge/br_input.c br_pass_frame_up, https://github.com/torvalds/linux v7.3 drivers/net/macvlan.c macvlan_handle_frame, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_ip_rcv, https://github.com/torvalds/linux v7.3 drivers/net/loopback.c loopback_xmit, https://github.com/torvalds/linux v7.3 net/ipv4/ip_tunnel.c ip_tunnel_rcv, https://github.com/torvalds/linux v7.3 net/ipv4/ip_tunnel_core.c __iptunnel_pull_header, https://github.com/torvalds/linux v7.3 net/ipv6/ip6_tunnel.c __ip6_tnl_rcv, https://github.com/torvalds/linux v7.3 drivers/net/vxlan/vxlan_core.c vxlan_rcv, https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_input.c xfrm_input, https://github.com/torvalds/linux v7.3 drivers/net/wireguard/queueing.h wg_reset_packet | verified: read in the Linux v6.12 and v7.3 sources, not run. `skb_scrub_packet` clears the mark only when the two devices are in different namespaces, and WireGuard calls it as if they were. A VXLAN interface with group policy takes the mark from the VXLAN header, and an IPsec SA can set one | 2026-12-22 |
| The nftables match on the kind of the input device (`meta iifkind`) of Linux v6.12 and v7.3 finds `vrf` for every VRF device. For a device with no link operations, such as many network cards, the match fails. It needs no kernel option of its own. | https://github.com/torvalds/linux v7.3 net/netfilter/nft_meta.c nft_meta_get_eval_kind, https://github.com/torvalds/linux v6.12 net/netfilter/nft_meta.c nft_meta_get_eval_kind, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_link_ops, https://github.com/torvalds/linux v6.12 drivers/net/vrf.c vrf_link_ops | verified: read in the Linux v6.12 and v7.3 sources, not run | 2026-12-22 |
| When a link loses its carrier, Linux v7.3 deletes every IPv6 neighbor entry of it except the permanent ones and those with the flag `NTF_EXT_VALIDATED`, unless `ndisc_evict_nocarrier` is 0 for the interface or for `all`. It sends `RTM_DELNEIGH` for each, with no `NUD_FAILED` before it, and sends the `RTM_NEWLINK` of the change after them. When a link is set down, all entries go, and the `RTM_NEWLINK` comes first. | https://github.com/torvalds/linux v7.3 net/ipv6/ndisc.c ndisc_netdev_event, https://github.com/torvalds/linux v7.3 net/core/neighbour.c neigh_flush_dev, https://github.com/torvalds/linux v7.3 net/core/neighbour.c neigh_cleanup_and_release, https://github.com/torvalds/linux v7.3 net/core/dev.c netif_state_change, https://github.com/torvalds/linux v7.3 net/core/dev.c __dev_notify_flags | verified: read in the Linux v7.3 source, not run | 2026-12-24 |
| `ip neigh del` on Linux v7.3 first sets a valid entry to `NUD_FAILED`, which sends `RTM_NEWNEIGH`, and then removes it, which sends `RTM_DELNEIGH`. The periodic clean-up of unused entries sends `RTM_DELNEIGH` alone. It runs only when the table holds at least `gc_thresh1` entries, 128 by default for IPv6. | https://github.com/torvalds/linux v7.3 net/core/neighbour.c neigh_delete, https://github.com/torvalds/linux v7.3 net/core/neighbour.c neigh_periodic_work, https://github.com/torvalds/linux v7.3 net/ipv6/ndisc.c nd_tbl | verified: read in the Linux v7.3 source, not run | 2026-12-24 |
| Linux 7.4 deletes its default route with protocol `ra` at the Router Advertisement with a Router Lifetime of 0, in the main table and in the table of a VRF, with forwarding on and `accept_ra` 2 too, and only that of the router that sent it. When a lifetime ends it stops using the route at once and deletes it, with an event, up to 30 s later (22.6 s seen). An advertisement that refreshes the lifetime sends no route event, and the route list has the time that is left. `ra_defrtr_metric` sets the metric of the route from the next advertisement on: the old route is deleted, and the new one added 0.1 ms later. A carrier loss keeps the route. Setting the link down deletes it after the link message. The times are of one run by hand. | `internal/plugins/iface/netlink/router_routes_integration_linux_test.go` TestRouterRoutesFollowTheKernel | verified: run on Linux 7.4 | 2026-12-24 |
| Linux v7.3 sets the router flag of a neighbor entry at each Router Advertisement, one with a Router Lifetime of 0, one on an interface with `accept_ra_defrtr` 0, and one that it does not accept because `accept_ra` is off included. A Neighbor Advertisement sets or clears the flag from its R bit, but not that of a failed entry, nor when it carries another link-layer address without the override bit, and a Router Solicitation clears it on an interface that forwards. A Neighbor Solicitation leaves it, so an entry that one makes has no flag. | https://github.com/torvalds/linux v7.3 net/ipv6/ndisc.c ndisc_router_discovery, https://github.com/torvalds/linux v7.3 net/ipv6/ndisc.c ndisc_recv_na, https://github.com/torvalds/linux v7.3 net/ipv6/ndisc.c ndisc_recv_rs, https://github.com/torvalds/linux v7.3 net/ipv6/ndisc.c ndisc_recv_ns | verified: read in the Linux v7.3 source, not run | 2026-12-24 |
| On Linux 7.4 an advertisement that makes the kernel write a new route sets the router flag of an entry that had none with no RTM_NEWNEIGH. One that refreshes an existing route, and a Router Solicitation, each send one. | `internal/plugins/iface/netlink/router_routes_integration_linux_test.go` TestRouterRoutesFollowTheKernel | verified: measured with `ip monitor` on Linux 7.4 | 2026-12-24 |
| On Linux v7.3 an entry goes from `NUD_DELAY` to `NUD_REACHABLE`, with a message, when upper-layer traffic confirmed the neighbor, and no Neighbor Advertisement is needed. The change from `NUD_STALE` to `NUD_DELAY` sends no message. The change to `NUD_PROBE` sends one. | https://github.com/torvalds/linux v7.3 net/core/neighbour.c neigh_timer_handler, https://github.com/torvalds/linux v7.3 net/core/neighbour.c __neigh_event_send | verified: read in the Linux v7.3 source, not run | 2026-12-24 |
| When a link is set down, Linux v7.3 deletes the IPv6 routes over it. When it only loses its carrier, the routes stay. | https://github.com/torvalds/linux v7.3 net/ipv6/route.c rt6_disable_ip, https://github.com/torvalds/linux v7.3 net/ipv6/route.c fib6_ifdown | verified: read in the Linux v7.3 source, not run | 2026-12-24 |
| When a match of an nftables rule fails, Linux v7.3 leaves that rule and evaluates the next rule of the chain. A packet that meets `return` in a chain it reached by `jump` goes on with the rule after the jump. | https://github.com/torvalds/linux v7.3 net/netfilter/nf_tables_core.c nft_do_chain | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| For an address on an interface that is up, Linux v7.3 also takes as its own the IPv4 broadcast address of the prefix, when the prefix is shorter than /31, and, on an interface that forwards, the IPv6 subnet-router anycast address of a prefix shorter than /127. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c fib_add_ifaddr, https://github.com/torvalds/linux v7.3 net/ipv6/addrconf.c addrconf_join_anycast | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| For an IPv6 multicast address (`ff00::/8`) the nftables match `fib daddr type` of Linux v6.12 and v7.3 gives the type multicast, never local. Both versions look a received IPv6 multicast packet up by the routing rules with its mark, and accept only a route over the interface it arrived on. So a marked neighbour solicitation can take a default route of the table of its mark, and is then forwarded and not received. For a packet of a VRF member the kernel sets the route from the table of the VRF before it reads the routing rules, so a mark has no part in it. It reads the rules only when that table has no route for the group over the member; the kernel puts `ff00::/8` over each multicast-capable member in that table. An IPv4 multicast packet is handled before the routing rules. | https://github.com/torvalds/linux v6.12 net/ipv6/netfilter/nft_fib_ipv6.c __nft_fib6_eval_type, https://github.com/torvalds/linux v7.3 net/ipv6/netfilter/nft_fib_ipv6.c __nft_fib6_eval_type, https://github.com/torvalds/linux v7.3 net/ipv6/route.c ip6_route_input, https://github.com/torvalds/linux v7.3 net/ipv6/route.c ip6_rt_init_dst, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_ip6_input_dst, https://github.com/torvalds/linux v7.3 net/ipv4/route.c ip_route_input_rcu | verified: read in the Linux v6.12 and v7.3 sources, not run | 2026-12-22 |
| Vendored `vishvananda/netlink` `Rule` has no field for the l3mdev attribute of a routing rule, and `RuleList` drops the attribute, so a listed l3mdev rule reads as a rule with no table. | vendor/github.com/vishvananda/netlink/rule.go Rule, vendor/github.com/vishvananda/netlink/rule_linux.go RuleList | verified: read in the vendored source of this checkout | 2026-12-22 |
| The name of a network device of Linux v5.14 and v7.3 holds 1 to 15 bytes: `IFNAMSIZ` is 16 and counts the terminating zero byte. The names `.` and `..`, and a name that holds `/`, `:` or white space, are refused. | https://github.com/torvalds/linux v5.14 include/uapi/linux/if.h IFNAMSIZ, https://github.com/torvalds/linux v5.14 net/core/dev.c dev_valid_name, https://github.com/torvalds/linux v7.3 include/uapi/linux/if.h IFNAMSIZ, https://github.com/torvalds/linux v7.3 net/core/dev.c dev_valid_name | verified: read in the Linux v5.14 and v7.3 sources, not run. `dev_valid_name` has the same text in v6.1, v6.8, v6.12, v6.15 and v6.16 | 2027-01-01 |
| Linux v5.14 and v7.3 give a new network device the next free index after the last one that they gave in its network namespace, unless whoever makes the device asks for an index. So a device that is deleted and made again with the same name gets another index. | https://github.com/torvalds/linux v5.14 net/core/dev.c dev_new_index, https://github.com/torvalds/linux v7.3 net/core/dev.c dev_index_reserve | verified: read in the Linux v5.14 and v7.3 sources, not run. The count starts again at 1 after 2147483647 | 2027-01-01 |
| The vendored `vishvananda/netlink` waits at most 60 seconds for each message of an answer, when a request has no socket of its caller. An answer of several messages has no limit as a whole. | vendor/github.com/vishvananda/netlink/nl/nl_linux.go SocketTimeoutTv, vendor/github.com/vishvananda/netlink/nl/nl_linux.go Receive | verified: read in the vendored source of this checkout, not run. Ze changes the limit for the handle of the PPPoE access on VPP alone | 2027-01-01 |
| Linux v7.3 makes the loopback device `lo` with each network namespace, so every namespace has one. A netlink request to delete it is refused with "operation not supported", because the device has no link operations, and it cannot move to another namespace. | https://github.com/torvalds/linux v7.3 drivers/net/loopback.c loopback_net_init, https://github.com/torvalds/linux v7.3 drivers/net/loopback.c gen_lo_setup, https://github.com/torvalds/linux v7.3 net/core/rtnetlink.c rtnl_delete_link | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v6.12 and v7.4 refuse to bring a macvlan up, with "address already in use", while another macvlan on the same parent is up with the same MAC address, or while the parent has that address itself. The creation of the second macvlan does not fail for this reason: only the step that brings it up does. A macvlan in passthru mode has no such check. | https://github.com/torvalds/linux v7.4 drivers/net/macvlan.c macvlan_open, https://github.com/torvalds/linux v7.4 drivers/net/macvlan.c macvlan_addr_busy, https://github.com/torvalds/linux v6.12 drivers/net/macvlan.c macvlan_open, https://github.com/torvalds/linux v6.12 drivers/net/macvlan.c macvlan_addr_busy | verified: read in the Linux v6.12 and v7.4 sources, not run | 2027-01-02 |
| The main route table of Linux v7.3 is table 254 (`RT_TABLE_MAIN`). | https://github.com/torvalds/linux v7.3 include/uapi/linux/rtnetlink.h RT_TABLE_MAIN | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| The kernel of Linux v7.3 creates the UDP sockets of a WireGuard interface itself and binds them to every address. Its netlink API has no attribute for a source address: a device takes a listen port and a mark, and a peer takes its remote endpoint. | https://github.com/torvalds/linux v7.3 drivers/net/wireguard/socket.c wg_socket_init, https://github.com/torvalds/linux v7.3 include/uapi/linux/wireguard.h | verified: read in the Linux v7.3 source, through extracts of the fetched files, not run | 2026-12-22 |
