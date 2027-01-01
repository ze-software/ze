# Config Apply Ordering: the operation graph

This page keeps three things apart. The REQUIREMENT is the owner's, and it is
quoted. The DESIGN is what the requirement asks the core to do. The CURRENT
STATE is what the code does today, and each claim names the function that
produces the behavior.

## The requirement

The owner stated it on 2026-09-11. The words below are his, unedited.

> Yes, BGP need an IP to bind. So adding IP must be done before dealing with peers, however if an IP is deleted to move, the move require BGP for the peer to be stopped, then the move then readded.
> so the order is:
> - stop all BGP deconfigured
> - stop all BGP which IP needs to move
> - remove all IP deconfigured
> - add all IP moved or added
> - setup BGP for new IPs
> if the change for the IP is like an MTU change, then the IP does not need to be removed. If the IP is changed from interface then it does. If it is not easy to establish what action will lead to what, be safe and deconf/reconf

He then wrote:

> The same can be said from all protocol which need to use IP.

Two refinements followed on the same day. The first covers a socket that binds
the wildcard address:

> if you binded to 0.0.0.0 moving the IP is then a non-issue but you have to assume the binding will be specific

The second covers the routing context, and it looks forward to VRF support that
Ze does not have:

> Also changing the binding with VRF - down the line - will change what can speak with the IP and may cause issue too

BGP is the instance the owner used. The requirement binds every component that
binds a local IP address.

## The design

### Binder and provider

A BINDER is a component that binds a local IP address. The list today is bgp,
ike, l2tp, dhcp, ntp, gnmi, tftp, and any listener a plugin opens. The interface
layer is the PROVIDER of the addresses they bind. This page uses one word for
each role and never a second one.

### The five phases

A commit applies in this order:

1. Stop the binders the new config removes.
2. Stop the binders whose bound address is DISTURBED.
3. Remove the addresses that are removed or disturbed.
4. Add the addresses that are new or moved.
5. Start the binders against the new addresses.

Phases 2 and 5 are the two halves of one move. A binder that holds a disturbed
address is stopped before its address leaves, and started after the new address
arrives.

### Management and routing

The [owner’s clarification](../../../plan/records/ruling-essential-services-hold-boot.md#startup-order-2026-12-13)
orders configuration on boot, recovery and live commits. Keep the stop and
removal steps above. Apply interface changes first, then SSH access and
listener settings, then routing configuration. Skip unchanged work. A move
still restores affected bindings even when their configuration is unchanged.

On live commits, the transaction solver splits Phase 5 into Phase 5a and
Phase 5b. `RoutingPrioritiesFromParticipants` and
`InstanceRoutingPrioritiesFromParticipants` map each routing participant (and,
for a multi-VRF routing owner, each configured network instance) to its
configured `rib distance` priority (using `rib distance ebgp` when any eBGP
peer is configured in that instance, or `rib distance ibgp` when only iBGP peers
are configured). `TopologicalSortWithInstancePriorities` (and
`TopologicalSortWithPriorities`) and `placeZone3Nodes` place non-routing
binders in Phase 5a and sort Phase 5b routing groups by `(owner, distance)`
bucket in ascending `(Distance, Owner)` order. This allows one multi-VRF `bgp`
process to apply eBGP VRFs at `rib distance ebgp` and iBGP VRFs at
`rib distance ibgp` independently while keeping zero stagger across VRFs
sharing one `(owner, distance)` bucket.

A non-routing operation that depends on a routing one cannot run in Phase 5a.
`zone3Groups` places it with the last routing bucket it waits for, after the
operations it depends on and before the next bucket, whether the dependency is
direct or passes through other operations. For example, an operation that
consumes a BGP peer runs after the operation that modifies that peer. It takes
no stagger of its own. An operation that depends on no routing protocol stays in
Phase 5a.

Between Zone 2 (addressing) and Zone 3 (binders), `OperationExecutor.Execute`
runs the hub's `ManagementApplyHook` at `ManagementBoundaryIndex`. That hook
applies changed AAA, SSH, and local-user settings atomically and returns a
rollback callback stored on `TxResult.ManagementUndo`.

Inside Phase 5b, `OperationExecutor.Execute` enforces a one-second start-to-start
stagger (`DefaultRoutingStagger`) through an injected `clock.Clock` across
distinct `(owner, distance)` routing buckets. The first routing bucket starts
immediately. Each later distinct bucket waits only for the remaining portion of
one second since the previous bucket started, with zero intra-bucket wait across
multiple operations or VRFs sharing one `(owner, distance)` bucket. When a
newly auto-loaded routing owner spans multiple distance buckets, `operationNodes`
synthesizes one `SectionApplyBucketNode` per bucket carrying sorted
`network-instances` (keeping a single `SectionApplyNode` and exact `{}` on
`routing-activate` for default and single-bucket routers). `computeApplyDeadline`
adds `RoutingStaggerAllowance` (counting distinct `(owner, distance)` buckets)
to the base apply deadline. Rollback runs unstaggered under
`computeRollbackDeadline` and undoes Zone 3 operations, the management hook,
Zone 1 and Zone 2 operations, and coarse sections in reverse order.
<!-- source: plan/records/ruling-essential-services-hold-boot.md -- requirements 13 through 17 -->
<!-- source: internal/component/config/transaction/solver.go -- RoutingBucket, RoutingPrioritiesFromParticipants, InstanceRoutingPrioritiesFromParticipants, TopologicalSortWithInstancePriorities, TopologicalSortWithPriorities, ManagementBoundaryIndex, placeZone3Nodes, routingBucketGroups, zone3Groups -->
<!-- test: internal/component/config/transaction/routing_order_test.go TestSolverPlacesDependentsOfRoutingOperations -->
<!-- test: internal/component/config/transaction/vrf_transaction_test.go TestPerVRFRoutingDistanceOrdering -->
<!-- source: internal/component/config/transaction/executor.go -- DefaultRoutingStagger, ManagementApplyHook, OperationExecutor.Execute, waitRoutingStagger, rollbackApplied -->
<!-- source: internal/component/config/transaction/orchestrator_budget.go -- RoutingStaggerAllowance, computeApplyDeadline, computeRollbackDeadline -->

### When an address is disturbed

An address is disturbed when the commit removes it, when it changes interface,
or when its prefix length changes. Each of those needs the address to be removed
and added again.

A change that leaves the address row intact does not disturb it. An MTU edit and
a description edit on the interface are the cases the owner named.

### When a binder is disturbed

Disturbance is a property of the pair of one binder and one address. It is not a
property of the address alone. The rule above answers whether the ADDRESS is
disturbed. How the binder bound answers whether the BINDER is.

| The binder is bound to | Its address is disturbed | Phases 2 and 5 |
|------------------------|--------------------------|----------------|
| A specific address | Yes | Apply. Stop the binder, then start it |
| The wildcard, `0.0.0.0` or `::` | Yes | Do not apply. The binder keeps running |

A wildcard socket was never tied to the address, so an address that arrives,
moves or leaves does not invalidate it.

### The binding context

A binder is disturbed when the BINDING CONTEXT it holds stops meaning what it
meant. The address is one part of that context. The routing context is another.
The three disturbances above are an instance of that rule, and the list is not
closed.

VRF is the case that proves the list is not closed. The same address in two VRFs
is reachable by different peers. A change of VRF therefore changes who can speak
to the binder, with the address, the prefix length and the interface all
unchanged. A VRF change is a disturbance of its own.

VRF cuts across the wildcard rule above, and the two read as a contradiction
until you state it. A wildcard binder is undisturbed by an address that moves
inside its own VRF. It is disturbed by a change of the VRF it binds in, because
a socket bound to `0.0.0.0` in one VRF does not serve another.

The `interface` root applies this rule to a named network instance, in "A change of
the network instances" below. The config checks accept such an instance on Linux with the
kernel backend.

### The fail-safe default

Where the core cannot establish whether a binding context still means what it
meant, it treats the binder as disturbed. It stops it. One rule answers two
questions. The first is a change whose effect on an address is not established.
The second is a binder whose bind is not known to be the wildcard.

The owner's words for it are "If it is not easy to establish what action will
lead to what, be safe and deconf/reconf", and "you have to assume the binding
will be specific".

The default is not symmetric, and the cost of each error is the reason:

| The core assumes | The truth | The cost |
|------------------|-----------|----------|
| Specific | The bind is the wildcard | One stop and one start of a session that would have survived |
| Wildcard | The bind is specific | A binder holds an address that is gone |

The second is the failure the requirement exists to prevent. The first costs the
operator one session restart. Make the cheap error. `ai/rules/principles.md`
states the general form: a value that is silently wrong must not be reachable.

### What dual presence becomes

Make-before-break keeps the old address on the host while the new one arrives,
so that nothing bound to it loses its binding. With the binder stopped across
the move, there is no binding to protect, and the window has no work to do.

A move of ONE address can carry no such window at all. One address cannot sit on
two interfaces at the same time, which is what the uniqueness rule states.

Remove, then add, with the binder stopped, is correct under the requirement and
carries less machinery. The design asks for no dual-presence window.

## Registry fixtures

Tests that register operation decomposers, constraint rules or settlement rules
save `SnapshotOperationRegistry` before registering fixtures and restore it in
`t.Cleanup`. Register that cleanup before creating a server, so the server's
later cleanup stops its users before the registry is restored. These tests must
not run in parallel: the registry lock protects individual reads and writes,
not the whole test's save, use and restore interval. A snapshot copies registry
entries, not mutable state captured by a decomposer closure. Restoring its zero
value installs an empty registry that still accepts registrations.
<!-- source: internal/component/config/transaction/operation_snapshot.go -- SnapshotOperationRegistry, RestoreOperationRegistry -->

## What is not built

The three entries below are the distance between the design above and the code.
The rest of this page describes the code.

**Phase 2 reaches a binder that decomposes.** BGP is the only one. What it does
for BGP is in "Phases 2 and 5, for BGP" below. For every other binder it does
nothing, and the next entry says why.

**Phases 2 and 5 require either decomposition or `OperationSectionRetire`.**
Both phases need a participant to take TWO steps in one commit: a pre-teardown
withdraw before Zone 2 moves addresses or tears down VRF devices, and an apply
after Zone 2 for surviving or added config. A participant with no decomposer
gets one coarse `SectionApplyNode` placed at Phase 5 for surviving/added config;
that node alone cannot sit in both phases. For non-decomposed participants whose
instances disappear or change kernel table ID (`RemovedOrTableChangedInstances`),
Stage-1 `ConfigOperations` may declare `OperationSectionRetire`
(`section-retire`), for which the planner synthesizes one `SectionRetireNode`
(`VerbDestroy` on `ResourceNetworkInstance`) carrying `[]rpc.ConfigDiffSection`
with old `Table`, `Interfaces`, and `Removed: "{}"` in `phaseStopBinder` ahead
of Zone 2 while preserving the participant's Phase 5 `SectionApplyNode` for
surviving config. Non-decomposed participants that do not declare
`OperationSectionRetire` still receive only their Phase 5 `SectionApplyNode`.
The `interface` root registers a decomposer for addressing itself, and `sysctl`
registers one when `*_l3mdev_accept` changes alongside a named network
instance (`apply-sysctl-settings-last` when only running has an instance).
Every other `sysctl` change is a section apply after the interfaces.
<!-- source: internal/core/networkinstance/config.go -- RemovedOrTableChangedInstances -->
<!-- source: internal/component/sysctl/operation.go -- decomposeSysctl, instanceSocketsChanged, registerLastOperationRules -->
<!-- source: internal/component/config/transaction/operation.go -- RegisterOperationDecomposer, SectionRetireNode, OperationSectionRetire -->
<!-- source: internal/component/config/transaction/solver.go -- placeZone3Nodes, appendSectionNodes -->
<!-- source: internal/component/plugin/server/reload_tx.go -- buildPreTeardownRetireOps -->

**The wildcard carve-out is verified for BGP only.** Ze's BGP binds specific
addresses. `CreateReactorFromTree` sets no global listen address.
`startMultiListeners` opens one listener for each passive peer's local address,
through `startListenerForAddressPort`. The carve-out therefore frees no BGP
listener today.

Whether another binder binds the wildcard is not established here. `listenDHCP`
binds `:67` and ties the socket to a device with `SO_BINDTODEVICE`. That is a
wildcard ADDRESS bind whose context is the device. Reading each remaining
binder's own listen call settles the rest.
<!-- source: internal/component/bgp/config/loader_create.go -- CreateReactorFromTree, the reactor.Config with no ListenAddr -->
<!-- source: internal/component/bgp/reactor/reactor.go -- startMultiListeners, startListenerForAddressPort -->
<!-- source: internal/plugins/dhcpserver/socket_linux.go -- listenDHCP -->

## The current state

Every section below describes the code as it is today. Read it against "What is
not built" above, which names the places where the code and the requirement
disagree.

Config reload applied changes surface by surface with no cross-surface order.
Dependent operations could run in the wrong order. One example is an interface
added after the BGP peer that binds it. Another is an address removed while a
peer still binds it. The operation graph replaced that ad-hoc order.

## Phases 2 and 5, for BGP

A commit that disturbs an address stops the BGP sessions bound to it before the
address leaves the host and starts them after it arrives. The peer's own config
does not have to change, and in the case the requirement is written for it does
not change at all.

Three steps produce that, and each is owned by the layer that can answer it.

**The core computes WHICH addresses are disturbed.** `DisturbedAddresses` reads
the planned operations. It returns every address named by an operation whose
verb is destroy and whose `Produces` names an address. That is the removal, the
move between interfaces and the prefix-length change. Each of the three is
applied by removing the address. An MTU edit emits no address operation, so
it disturbs nothing.
<!-- source: internal/component/config/transaction/operation.go -- DisturbedAddresses -->

**The planner carries the set to every root that decomposes.** It decomposes
the roots that have a diff and computes the set from that plan. Where the set
is not empty it decomposes again, with the set on
`DecomposeRequest.DisturbedAddresses`. The second pass asks every root that
registered a decomposer, not only the roots with a diff: the binder the
requirement is about has no diff of its own. A commit that disturbs no address
makes one pass and asks nobody extra. A plugin that declares its decomposition
receives the set on the same event as its diff.
<!-- source: internal/component/plugin/server/reload_tx.go -- operationPlannerFromTrees, bindingRoots -->

The first pass can also ask a decomposer whose own root has no diff, for the
reason in "A decomposer that plans from further roots" below.

A binder with no diff is not an affected plugin. It would be outside the
transaction, where nothing can ask it and nothing can send it the operations it
answers with. So every running plugin that declares a decomposition joins, with
no section. `filterDiffs` then finds it no diff, so it receives no verify event,
no section apply and no coarse node. A commit that disturbs nothing costs it
nothing.

A routing protocol that the same reload started does not join this way. It
received the candidate at Stage 2 and waits for its activation, so the planner
drops the operations an in-process decomposer answers for it
(`splitActivateOnly`) and it takes one coarse node in Phase 5b, whose apply is
`routing-activate`. BGP added by a reload starts its peers there. That node
declares what the dropped operations produce, which no other coarse node does,
so an operation of another owner that consumes one of those peers runs after
the activation and not in Phase 5a. A consumer that cannot wait that long, one
that adds addressing or that belongs to a protocol ordered earlier, gets the
reload refused (`verifyEdgeOrder`).

Only an in-process decomposer gives the planner those operations. The planner
does not ask a started plugin that declares its own decomposition, because an
activate-only participant joins with no config root. An external routing plugin
that a reload starts therefore has a coarse node that names no resource, and an
operation that consumes what its activation creates earns no edge: it runs in
Phase 5a, before that activation, and nothing is logged.
<!-- source: internal/component/plugin/server/reload.go -- appendDecomposingPlugins, appendDeferredRoutingNames -->
<!-- source: internal/component/plugin/server/reload_tx.go -- runTxCoordinatorWithDeferred, splitActivateOnly -->
<!-- source: internal/component/config/transaction/operation.go -- SectionApplyNode -->
<!-- test: internal/component/plugin/server/routing_activate_consumer_test.go TestReloadRunsAPeerConsumerAfterTheStartedProtocol -->
<!-- test: internal/component/plugin/server/routing_activate_test.go TestReloadActivatesAutoLoadedRoutingProtocolThatDecomposes -->

**A plugin whose changes are operations starts on the running config.** A
decomposer plans the difference between the running config and the candidate. The
plugin therefore has to run the first one when the transaction begins. When a
reload starts such a plugin, Stage 2 gives it the running config, in which its
root is absent. Its startup makes nothing. The transaction then takes it to the
candidate as it does any running plugin: a verify, its operations, the commit and
the completion. Each object is made once, and the operation of another plugin that
needs the object is ordered after the one that makes it.

This is so for a plugin that declares a config operation and whose root is
planned, by a decomposer in Ze or by the plugin itself (`startsOnRunning`). Every
other plugin starts on the candidate:

| Started plugin | Config at Stage 2 | Reason |
|---|---|---|
| Declares operations for a planned root | running | The plan is the difference from it |
| Defers its routing activation | candidate | `routing-activate` carries no config |
| Applies whole sections, or only restores filters | candidate | It repeats its startup, and releases what it holds when it stops |

A boot, a restart after a crash and a recovery have no transaction after the
startup, so they give every plugin the one config they have.
<!-- source: internal/component/plugin/server/reload_started.go -- startsOnRunning, configureOnRunning -->
<!-- source: internal/component/plugin/server/reload_dataplane_writer.go -- autoLoadForReload -->
<!-- test: internal/component/plugin/server/reload_started_test.go TestReloadMakesTheObjectsOfAStartedPluginOnce -->
<!-- test: internal/component/plugin/server/reload_started_test.go TestWhichStartedPluginRunsTheOldConfigFirst -->
<!-- test: internal/component/plugin/server/reload_started_test.go TestReloadKeepsTheOperationsOfAPluginThatRanBefore -->

**The plan of the `interface` root makes only what the kernel does not have.** An
address or a device can be there before Ze names it, such as the address the
installer gave a network card. The kernel refuses to make it again, and no event settles
an operation that made nothing. The decomposer therefore plans no `add-address`
and no `add-interface` for it, and `configure-interfaces` takes it over. Some
objects are not taken over:

| The kernel has | The commit is refused |
|---|---|
| a device of another kind, a veth with another peer, or an address that a lease or a router advertisement gives | when the kernel refuses the operation that makes it |
| a device that another component of Ze made (alias `ze:owned:`) | at the verify |
| a WireGuard device with other keys, port or peers than the config | at the verify, because Ze keeps no copy of its keys to give back |

The verify reads what the kernel has, and refuses the commit when it cannot. When
the commit fails later, the undo of `configure-interfaces` leaves what the verify
found:

| What was there | The undo |
|---|---|
| a device, an address, or a port in its bridge or bond, that the commit names too | leaves it in place, with no moment of absence |
| an address or a port that the commit took away | gives it back, so it was absent for a moment |
| the MAC address, the admin state, the spanning tree state, the VLAN priority maps | gives them back. The running config decides them for a device it names |
| the MTU | gives it back ([Restoring the original MTU](../../features/interfaces.md#restoring-the-original-mtu)) |
| the mode and the options of a bond | does not give them back. A commit that changes the mode also frees the ports for a moment |

It does so for a device of the running config too, for example one that got an
address by hand. It also gives back what it can when the apply of the running
config fails.

Once the commit is accepted Ze manages the device and the address, so a later
commit that removes them from the config deletes them. That is so also right
after the commit that took them over, and in an open `commit confirmed` window.

<a id="a-config-that-comes-back"></a>
A reload that brings an earlier config back is different. It releases what the
commits after that config took over, and leaves it as the table above says:

| Reload | What it releases |
|--------|------------------|
| the end of a `commit confirmed` window, at the deadline or on an abort | what every commit of the window took over |
| the return to the old config after a rejected commit whose interface process was replaced meanwhile | what the rejected commit took over |

What those commits made themselves is removed. An address or a route that was still
there after a commit, and that somebody removed in the window, does not come back.
`DecomposeRequest.Origin` says why a reload runs, and has the number of the open
window. A section apply does not get it, so it adds to the record while a window is
open. The interface component keeps the record in memory, above one run of its plugin.

An interface that those commits made can have a name that the earlier config gives to
another device: a port of a cross-connect, the other end of a veth, a network instance
or an interface of another kind. Ze then deletes that interface before it makes a device
of the earlier config. It deletes only what the commits made. A device that was there
before them, or that no config describes, stays. When it has the name of a port of a
cross-connect, the reload is refused.

The devices that the interface section did not make itself go too:

| What the commits of the window left | What the reload does |
|---|---|
| a macvlan of another component of Ze (VRRP), made in the window, with a name of the earlier config | deletes it, and makes no device for that registration until the component registers or unregisters it again |
| a PPPoE client with a name of the earlier config | ends its session, and then makes the interface. A session whose cleanup is pending still has the name, so the reload fails and says `ze request restart` |
| an ended PPPoE session whose cleanup is pending, for a client that goes back to its instance | goes on, warns with the name of the client, and starts the client once the cleanup is over |
| another interface backend | loads the earlier backend, and makes the network instances there |

A commit of the operator can give a name to another kind of interface too: a dummy
becomes a veth, a bridge becomes a bond. The same step deletes the old device, and the
`configure-interfaces` operation makes the new one with its ports, VLANs, addresses and
instance. The undo gives the old one back whole: its instance, its ports, the bridge or bond it
was a port of, its VLANs, MTU, MAC address, STP, mirrors, addresses and admin state. An address
that a lease or a router gave is not among them. The address of a delegated prefix comes back at
the end of the reload, when its worker sees that the device lost it. An undo that cannot make the device again
answers an error. The undo of the prune step, of `remove-interface`, of a deleted
cross-connect pair and of an interface that goes with its instance do the same, but leave the mirrors to the undo of `configure-interfaces`.
<!-- source: internal/component/iface/remade_device.go -- wholeDevices -->
<!-- source: internal/component/iface/delegated_consumer.go -- holdsDelegated -->
<!-- test: internal/component/iface/remade_device_test.go TestAFailedChangeOfKindGivesTheWholeDeviceBack, TestTheUndoMakesAnXFRMInterfaceAgain, TestTheUndoOfARemovedInterfaceGivesTheWholeDeviceBack -->

The verify refuses these commits, with the
command to type:

| Change of the name | Why no commit makes it |
|---|---|
| to the port of a cross-connect, or to a network instance | the kernel has a device of that name |
| from a network card | Ze neither makes nor deletes one |
| from a device of Ze to a network card | Ze cannot make one |
| from a PPPoE client | its session makes and deletes the device, so it goes in a commit of its own |
| from a macvlan of another component | that component has the device |
| the device in the kernel is neither the old kind nor the new one | Ze did not make it, so the operator renames or deletes it by hand. A VLAN counts as the old one only over the same parent |
| on the `vpp` backend, when it does not list the old device | Ze cannot tell that it is gone |

These refusals hold while a window is open too.
<!-- source: internal/component/iface/name_takeover.go -- takenNames, namesOfOthers, takeOwnedMacvlan, refuseKindChange -->
<!-- test: internal/component/iface/name_takeover_test.go TestACommitChangesTheKindOfAName, TestAChangeOfKindIsRefused, TestAnInterfaceDoesNotBecomeAnInstance, TestAVLANIsKnownByItsKindAndItsParent, TestARevertTakesTheNameOfAPPPoEClient, TestARevertTakesTheNameOfAnOwnedMacvlan, TestARevertThatFailsGivesTheOwnedMacvlanBack, TestACommitIsRefusedTheNameOfAnOwnedMacvlan -->

The verify of a section does not learn why the reload runs. So when only a config that
comes back can take the name, that verify keeps the refusal, and the verify of
`configure-interfaces` settles it with the origin in the operation. Every operation is
verified before the first one is applied, so a refused commit has changed nothing.
<!-- source: internal/component/iface/freed_names.go -- freedNames, freeNames, judgeNames, settleNames, verifyPendingOperation -->
<!-- test: internal/component/iface/freed_names_test.go TestARevertTakesTheNamesOfTheWindowBack, TestTheRestoreOfARejectedCommitTakesTheNamesBack, TestACommitOfTheOperatorIsStillRefusedTheName, TestARevertLeavesADeviceTheWindowDidNotMake, TestARevertExchangesAnInstanceAndAnInterface, TestARevertThatFailsLeavesTheInterfaceOfTheWindow -->
<!-- source: internal/component/iface/settled.go -- settle, settled, withoutRemoved -->
<!-- test: internal/component/iface/settled_test.go TestWhatSomebodyRemovedInTheWindowStaysRemoved -->

What somebody removed by hand counts as removed, in every reload and in every undo. When the
kernel refuses a removal, Ze reads it again. An interface, an address, a mirror or a port
whose device is not there any more is no failure, and the undo of that removal gives
nothing back. When it is still there, or nobody can read it, the failure stands. An interface
that was there right before Ze deleted it, and is gone after a delete that answered an error,
counts as deleted by Ze: the undo makes it again. No
operation that removes something waits for an event, so one that did nothing delays nothing.
<!-- source: internal/component/iface/already_gone.go -- takenAway, deviceGone, portReturned -->
<!-- source: internal/component/iface/operation.go -- applyIfaceOperation, unlessUndone -->
<!-- test: internal/component/iface/already_gone_test.go TestWhatIsAlreadyGoneCountsAsRemoved, TestRemovalIsJudgedByAFreshRead, TestApplyGoesOnWhenSomebodyIsFirst -->

The addresses that go back are written before the others are removed: the plan has
`return-address` before each removal and before `configure-interfaces`. Linux
deletes the routes of a device with its last IPv4 address, so a device never waits
for its address without one. A route that the commit cost in another way, and that
no part of Ze writes again, is put back as the kernel had it. That is so for IPv4
and IPv6 and in every table. A route over a kernel nexthop object that went with its
device comes back over the gateway of that object. Ze holds the routes of a device
that loses an address or a DHCP client of Ze, that changes its instance or its bridge,
or that the commit makes again or sets down. A route that needs an address of the DHCP
client of Ze waits for the lease. The next commit ends the wait, with a warning. A VRF
device that an instance took over loses the mark of Ze, and keeps the interfaces that
were in it.
<!-- source: internal/component/iface/adopted.go -- disturbedDevices, replacedDevices -->
<!-- source: internal/component/iface/lease_routes.go -- leaseRoutes -->
<!-- test: internal/component/iface/lease_routes_test.go TestACardThatLosesItsLeaseIsDisturbed, TestADeviceThatIsMadeAgainIsDisturbed, TestARouteWaitsForTheLease -->

While a `commit confirmed` window is open, the record is also in the state store
(`meta/iface/open-window`). The end of the window deletes it: the daemon publishes
`trial-ended` in the `config` namespace after an accept, a revert, or a first commit
that failed. The record of a commit that was cut off stays for the next start or commit.
Ze that stops in the window starts on the earlier config, releases by the
stored record, and deletes it. It releases nothing when the kernel restarted since, or
when the config that starts is not the one from before the window. An interface plugin
that starts again while Ze runs releases nothing and keeps the record. A device that
the commit made can stay after a start in the window, because a start deletes no device
that its config does not name.
<!-- source: internal/component/iface/window_end.go -- watchWindowEnd, windowEnded, dropEndedWindow -->
<!-- source: cmd/ze/hub/confirm_window.go -- announcingRecorder -->
<!-- test: internal/component/iface/window_end_test.go TestTheEndOfAWindowDeletesItsRecord, TestTheEndOfAWindowKeepsTheRecordOfTheNextOne, TestAPluginThatStartsAgainInTheWindowKeepsTheRecord -->
<!-- test: cmd/ze/hub/config_upload_window_test.go TestTheEndOfAWindowIsPublished -->
<!-- source: internal/component/iface/adoption_store.go -- store, storedAdoption, applyAtStart, fingerprint -->
<!-- source: internal/component/iface/held_routes.go -- RouteHolder, readRoutes, returnRoutes -->
<!-- source: internal/component/iface/instance_operation.go -- operationReturnAddress, returnAddressOperations -->
<!-- test: internal/component/iface/adoption_store_test.go TestAStartInTheWindowGivesBack, TestAStartInTheWindowKeepsAnAdoptedInstance, TestTheStoredRecordEndsWithTheWindow -->
<!-- test: internal/component/iface/held_routes_test.go TestTheDefaultRouteStaysWithTheDevice, TestARouteThatTheCommitCostIsBack -->

When a device cannot get back all that it had, Ze logs a warning and keeps the
earlier config. The warning has the code `doctor-iface-not-given-back` and the command
that gives the rest back. It also names a device that is gone or in another instance,
and an address that is back without its label, peer, scope or `noprefixroute`, which Ze
does not write. A failure to give something back does not fail the reload. When Ze stops
in the middle of a commit, or an undo runs out of time, Ze gives back what it can and
warns. A second commit of the window that removes an address removes it
for good when the running config is then equal to the earlier one: the end of the
window has nothing to apply.
<!-- source: internal/component/iface/given_back.go -- displaced, bareAddresses, logNotGivenBack -->
<!-- source: internal/component/iface/commit_hold.go -- end, cutOff -->
<!-- test: internal/component/iface/engine_give_back_test.go TestAReloadIsAcceptedAfterOneThatLostARoute -->
<!-- source: internal/component/iface/adoption.go -- adoptions, released, after, applyFor -->
<!-- source: internal/component/config/transaction/reload_origin.go -- ReloadOrigin -->
<!-- source: cmd/ze/hub/confirm_window.go -- confirmRevertContext, withOpenWindow -->
<!-- test: internal/component/iface/adoption_test.go TestConfigThatComesBackLeavesWhatTheCommitTookOver, TestSecondCommitOfAWindowAddsToWhatIsReleased, TestRestoreOfARejectedCommitLeavesWhatItTookOver, TestAConfigTheOperatorChoseRemovesWhatWasTakenOver -->

A commit that also changes the interface backend reads nothing, so it takes nothing
over and releases nothing. Its plan removes addresses and interfaces on the backend that
goes. `configure-interfaces` loads the other backend and makes everything there. The undo
loads the backend before and applies the old config to it. It deletes nothing on the other
backend, so the devices that the commit made there stay.

A window that changes the backend and changes it back ends as any other: the earlier config
takes its device names back. Its end releases nothing from before the backend changed, because
nobody read that.
<!-- test: internal/component/iface/backend_switch_test.go TestARevertAfterTheBackendWentAndCameBack -->
<!-- source: internal/component/iface/backend_switch.go -- judgeBackend, settleBackend, backendFor, switchBack -->
<!-- test: internal/component/iface/backend_switch_test.go TestARevertBringsTheBackendAndItsInstancesBack, TestARevertThatFailsKeepsTheBackendOfTheWindow, TestTheUndoOfABackendChangeLoadsTheOldBackend -->
<!-- source: internal/component/iface/adopted.go -- heldForPlan, takesOver, readHeld, refuseTakeOver, refuseOwnedDevices, sparesDevice, sparesAddress, sparesPort, giveBackHeld -->
<!-- test: internal/component/iface/adopted_test.go TestPlanMakesNothingTheKernelHas -->
<!-- test: internal/component/iface/adopted_test.go TestRefusedCommitLeavesWhatWasThereBefore, TestRefusedCommitLeavesAnAddressAddedByHand, TestRefusedCommitLeavesThePortsOfAHeldDevice, TestRefusedCommitGivesTheLinkSettingsBack, TestAFailedUndoGivesBackWhatWasHeld -->
<!-- test: internal/component/iface/adopted_test.go TestLaterCommitRemovesATakenOverDevice, TestVerifyRefusesADeviceAnotherComponentOwns, TestVerifyRefusesAWireguardDeviceWithOtherSettings -->

**The owning component decides what STOPPING means.** `decomposeBGPOperations`
emits a remove-peer and an add-peer for each peer whose local address is in the
set. That is beside the pair it already emitted for a peer whose address value
changed. The core never reads the `bgp` root, and `bgp` never reads the
`interface` root.
<!-- source: internal/component/bgp/plugin/operation.go -- decomposeBGPOperations, peerBindingDisturbed -->

**The ordering is derived, not declared.** The pair consumes the address. The
remove-peer therefore runs before the destroy that produces that address, and
the add-peer after the create that produces it. Those are the two derived edges
a peer with a changed address has always earned, so phase 2 added no rule.

A commit that DELETES an address has no create to hold the start back, and the
start is owed all the same: the peer is still configured, so it is started
again and it binds what the host has. A third derived edge carries it. A
destroy runs before every create and modify that consumes what it takes away,
so the restart happens in the world the removal leaves. Without it the start
earned no edge at all, sorted first, and the session came up on an address the
same commit was about to remove.

A commit that deletes an address which a BGP value still names does not reach this
plan: `verifyLocalAddressKept` refuses it first. The third edge therefore serves a peer
with `auto` or no local address, and a return to an earlier configuration, which that
check does not judge.
<!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept -->

**A peer whose source address the kernel picks is stopped too.** A peer with
`connection.local.ip` absent or `auto` binds an address Ze did not choose. Ze
cannot say whether this commit takes that address away. The fail-safe default
answers it: the session is stopped and started as soon as any address is
disturbed. Its two operations declare every disturbed address, so the ordering
still holds. Ze binds specific addresses everywhere else, so the wildcard
carve-out frees no BGP session.
<!-- source: internal/component/bgp/plugin/operation.go -- peerAddressConsumesInInstance -->

What phase 2 does NOT cover is in "What is not built" above: a binder nobody
decomposes.

**Every interface commit answers the address question.** The disturbed set is
computed from the address operations the plan carries, so a root that produces
none reads as quiet. `decomposeIfaceOperations` used to produce none whenever
ANY key in its diff was one it had no primitive for, which made a commit that
edited an MTU AND moved an address look like a commit that disturbed nothing:
the binder stayed up while the coarse section apply moved the address under it.
An MTU edit on its own took the same path and was correct there, and the two
cannot be told apart from outside the decomposer.

It now decomposes the whole root on every call. An address and an interface of
a type it can create become one operation each, and every other key rides one
`configure-interfaces` operation, which applies the interface config as a
whole. Four constraint rules place that operation after every operation that
moves an address or an interface, so the end state it applies is the state the
plan has already reached and only the keys no operation carries are left for it.
No key is classified, so nothing in the root can be dropped by misreading one.

Two cases stay with that operation rather than becoming operations of their
own. An interface whose type this package has no create primitive for (a
tunnel, a wireguard device, an xfrm device) is created and deleted by it, and
an address arriving on an interface it creates waits for it, because an
add-address operation would name a device that does not exist yet. Every
address LEAVING the host still becomes an operation, whatever carries the
interface, because that operation is what the core reads the disturbance out
of.

The configure operation DECLARES those two cases in `Produces`: the devices it
creates, and the addresses that arrive on them. That declaration is what orders
a binder after them, because the graph derives an edge from a producer and a
consumer pair and reads no label. An operation that declared nothing could be
ordered by nothing, so a peer bound to an address arriving on a new xfrm device
sorted ahead of the operation that creates it, the bind failed on an address
the host did not have, and the transaction rolled back. It declares nothing for
the devices it DELETES: a produced resource is one the operation makes
available, which is the wrong direction for a deletion, and the four placement
rules are what keep it behind every destroy.
<!-- source: internal/component/iface/operation.go -- decomposeIfaceOperations, ifaceConfigureOperation -->

**A commit it cannot resolve is refused, not answered.** An ethernet entry
carries a hardware selector, which the decomposer resolves against one interface
listing. Without that listing every entry reads as unbound, and its addresses
leave BOTH sides of the comparison. The plan then states that the commit
disturbs nothing. The core reads that for every binder in the transaction.

`decomposeIfaceListing` answers an error instead. The transaction aborts before
the executor runs, so the running config is what it was. The fail-safe default
stops a binder where Ze cannot establish the binding context. Here Ze cannot
establish the DEVICE, so there is no stop to emit. An operation for an entry
with no device would name a device Ze guessed. A config with no ethernet entry
and no named network instance reads no such listing and is unaffected. With a
named instance, the commit can also be refused for the list of the VRF devices
([a lost VRF device](#a-lost-vrf-device)).
<!-- source: internal/component/iface/operation.go -- decomposeIfaceListing -->

**The refusal covers the commits the listing decides, and no others.** The loss
of an unbound entry's addresses is SYMMETRIC: an entry identical on both sides
loses the same addresses from both, so the difference the operations are derived
from is unchanged, and the plan the refusal would have blocked is the correct
one. `listingDecidesTheAnswer` reads the keys the diff names and asks for the
listing on three of them: a key naming the ethernet kind, a key whose entry name
an ethernet entry also carries (the device map is keyed by the LOGICAL name, so
an entry of another kind that shares one is unbound with it), and a key too
short to name an entry, whose names sit in a value this gate does not read.

The breadth matters because a backend that cannot list is a designed state, not
a fault. `ifacevpp` answers `ErrBackendNotReady` until the GoVPP handshake
completes. A gate keyed on "the config carries an ethernet entry" refused every
commit for that whole window, on every box that configures an ethernet
interface.
<!-- source: internal/component/iface/operation.go -- listingDecidesTheAnswer -->
<!-- source: internal/component/iface/backend.go -- ErrBackendNotReady -->

The kernel-driven path is still there and is not a substitute.
`handleAddressRemoved` stops the LISTENER bound to a removed address and
`handleAddressAdded` starts it again, both run by the reactor's address table
watch. Neither stops a peer, and neither is ordered against the commit.
<!-- source: internal/component/bgp/reactor/reactor_iface.go -- handleAddressAdded, handleAddressRemoved -->

BGP keeps prospective scoped endpoint spellings distinct while constructing a
configuration. A current numeric fallback cannot merge future device names such
as `3` and `03`. The physical duplicate/self check runs at the binder boundary:
before startup resources open, and before a live addition is published. The
startup path orders BGP after a selected interface plugin's startup handshake
through its registration's `StartAfter` edge. Synchronous kernel apply creates
devices and addresses during that handshake; a deferred VPP apply can remain
owed after it. Reload additions follow the address provider operations in the
graph above, and the startup edge itself provides no deferred VPP settlement
guarantee. Neither path rewrites configured peer keys. Local listener declarations
likewise retain both names until actual bound sockets can establish whether they
are aliases.
<!-- source: internal/component/bgp/reactor/transport_scope.go -- validatePeerTransportsLocked -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- addPeerLocked -->
<!-- source: internal/component/bgp/reactor/reactor.go -- StartWithContext, listenerSpecs, startListenerForAddressPort -->
<!-- source: internal/component/bgp/plugin/register.go -- StartAfter -->

## A decomposer that plans from further roots

The work a component owes can follow from a root it does not own. The network
instance an interface is in, for example, is written under `network`, and the
interface component moves the device. A decomposer therefore names, when it
registers, the further roots it plans from:

```go
RegisterOperationDecomposer(root, fn, further...)
```

The planner asks it when one of them changed, whether or not its own root did.
It is asked once, however many of its roots changed. When its own root did not
change, the diff in the request is empty, as it is for a binder.
`DecomposeRequest.Further` holds the active and the candidate side of every
further root, in the encoding of `ActiveRoot` and `CandidateRoot`: the plugin's
view of the config, with `{}` for a side that does not hold the root. The sides
are there in every request, so a decomposer can plan its own change against
them.

| Question | Answer |
|----------|--------|
| When did a further root change? | When its two sides differ. The transaction's diff is not read for this, because it is grouped by the roots the participants declared, and a further root needs no plugin that declares it |
| Do both passes see the same input? | Yes. The sides are read once, before the first pass. A decomposer that disturbs an address because of a further root plans the same thing in the second pass, so `checkDisturbanceSettled` holds |
| What does the reader's plugin receive? | Its operations. It joins with no section, as a binder does, so naming a further root gives it no verify and no section apply. A plugin that must check a relation across the roots at verify also lists the root in `ConfigReads`, which is a separate declaration |
| Whose operations may it answer? | Those of its own root. The owner of the further root applies that root |
| What if the reader's plugin does not run? | Its decomposer is asked all the same, as for a disturbed address. An operation it answers has no owner in the transaction, so the commit is refused, naming the plugin. When no running plugin takes part in the commit at all, there is no transaction, and the reload asks the decomposers by itself, with the same outcome |
| What if no plugin declares the changed further root? | The reload starts a transaction when the reader's plugin runs. The change of that root is for the reader, but every running plugin that decomposes joins the transaction |
| What happens when a whole reload is rejected? | A reader that keeps its operation journal is not asked to plan the reverse, whether its plugin declares `Decompose` or a registered decomposer answered its operations. The journal restores it, and the owner of the further root restores that root. A plugin that only declares the root, and had no such operation in the commit, does not stop the question |

Registration refuses a further root that is empty, that is the decomposer's own
root, or that is named twice.

Only a decomposer registered in process can name further roots. The
`config-operations` entry of a plugin that declares its own decomposition has no
key for them, and Stage 1 refuses an entry that carries a key Ze does not know,
so the request is never dropped in silence. The `config-operation-decompose`
message carries the plugin's own root. The `sysctl` and `interface` decomposers
name `network` as a further root. The `policy/route` decomposer names `policy`,
`interface` and `network`.
<!-- source: internal/plugins/policyroute/operation.go -- operationFurtherRoots -->
<!-- source: internal/component/config/transaction/operation.go -- RegisterOperationDecomposer, OperationDecomposerFurtherRoots, DecomposeRequest, RootSides -->
<!-- source: internal/component/plugin/server/reload_further_roots.go -- readFurtherRoots, readersOfChangedRoots -->
<!-- source: internal/component/plugin/server/reload_tx.go -- operationPlannerFromTrees, decomposeRoots -->
<!-- source: internal/component/plugin/server/reload.go -- reloadConfig, appendDecomposingPlugins -->
<!-- source: pkg/plugin/rpc/declaration.go -- DecodeDeclaration -->
<!-- test: internal/component/plugin/server/reload_further_roots_test.go TestPlannerAsksReaderOfChangedRoot -->
<!-- test: internal/component/plugin/server/reload_further_roots_test.go TestPlannerGivesBothPassesTheFurtherSides -->
<!-- source: internal/component/plugin/server/reload_further_roots.go -- planWithoutParticipants -->
<!-- test: internal/component/plugin/server/reload_further_roots_test.go TestReloadCompensationAsksNoRetainedReader, TestReloadPlansAFurtherRootNobodyTakesPartIn -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- registeredOperationRoots -->
<!-- test: internal/component/plugin/server/reload_policyroute_test.go TestReloadCompensationWithTheDeclarationOfPolicyRouting -->

## A change of the network instances

The `interface` decomposer reads the instances from `network` and compares where each
device is before and after the commit. When nothing moves and each named instance has its VRF
device, the plan is the one of a router with no instance. When something moves, the plan holds `place-interfaces`, and each address
of a device that moves is removed before it and added again after it, although the address
itself did not change:

`apply-sysctl-settings`, address removals, `remove-interface`, `place-interfaces`,
`add-interface`, address additions, `configure-interfaces`,
`apply-sysctl-settings-last`

A plan holds one of the two `sysctl` operations, or none.

| The device goes | Its addresses | Disturbed |
|---|---|---|
| from the default instance to a named one | `remove-address`, `add-instance-address` | each address in the default instance |
| from a named instance to the default one | `remove-instance-address`, `add-address` | each address in its old named instance and in the default instance (a binder of the default instance has to bind it now) |
| from one named instance to another, or to another table | `remove-instance-address`, `add-instance-address` | each address in the departing named instance only |

An address in a named instance has operation labels of its own
(`add-instance-address`, `remove-instance-address`) and populates `Produces`
with a `ResourceRef` carrying `NetworkInstance: <instance>` (likewise on
`configure-interfaces` when that operation adds a named-instance address).
Because `resourceIdentity` and `DisturbedAddressesInInstance` scope resources
by `NetworkInstance`, disturbed-address ordering stops and restarts BGP peers
bound to that address strictly within that VRF without disturbing the default
instance or any other VRF. An added one settles on
`(interface, instance-addr-added)`. When a removal also brings the same IP to
the default instance, it additionally declares the default-instance address in
`Produces` so default-instance binders rebind.
<!-- test: internal/component/config/transaction/vrf_transaction_test.go TestDisturbedAddressStaysInItsInstance -->
<!-- test: internal/component/bgp/plugin/vrf_operation_test.go TestBGPDisturbedAddressStaysInItsInstance -->

A port of a bridge or a bond that goes to an instance cannot move at `place-interfaces`.
The configure operation takes it out first, so it also adds its addresses, and the plan
holds no operation for them. When the commit deletes the bridge, `remove-interface` frees the
port, and `place-interfaces` puts it in the instance. The port is down from before the release
until it is in its instance.

When an operation after `configure-interfaces` fails, the undo of `configure-interfaces`
brings the whole previous config back and drops the undo of the other `interface` operations
of the transaction, so their rollback does nothing
([the order of that undo](../iface/management.md#a-config-apply-places-the-interfaces-around-the-creation-of-the-devices)).
<!-- source: internal/component/iface/instance_undo.go -- configUndo.run, otherOperations.drop -->

When a policy route steers an interface that moves, or reaches a next hop over it, the
`policy/route` decomposer adds two operations. `hold-policy` drops the packets of the policy
and runs with the stops, before the first address goes. `install-policy` runs in Phase 5a,
after the coarse sections, so the firewall has its section by then. Their resource kind is
one the planner does not know, and the phases alone give this order
([policy routing](../policyroute/policy-routing.md#the-two-operations-of-a-commit)).
<!-- source: internal/plugins/policyroute/operation.go -- decomposePolicyOperations -->
<!-- test: internal/plugins/policyroute/operation_test.go TestPolicyHeldWhileInterfaceChangesInstance -->
<!-- source: internal/component/iface/instance_operation.go -- registerInstanceRules, instanceLayout, heldPorts -->
<!-- source: internal/component/iface/operation.go -- decomposeIfaceOperations -->
<!-- test: internal/component/iface/instance_operation_test.go TestInstanceChangeMovesAddresses, TestPlaceInterfacesRunsBeforeAddresses, TestEachInstanceRuleAlone, TestInstanceAddressSettles, TestInstancePortGetsItsAddressLast, TestNoInstancePlansAsBefore -->

### A lost VRF device

Somebody can delete the VRF device of an instance by hand, and the two sides of the config do
not show it. So when nothing moves, the `interface` decomposer asks the kernel for its VRF
devices. It does so for each commit that changes `network` or `interface` and whose new config
has a named instance.

| The kernel has | The plan |
|---|---|
| the VRF device of each instance, with its table | as without the look |
| no device of the name | `place-interfaces` and `configure-interfaces`. The first makes the device again and puts the interfaces back |
| a device of the name with another type or another table | the same two operations. `place-interfaces` replaces a VRF device that Ze made, and refuses the commit for any other one |
| no answer, or no backend is loaded | none. The commit is refused, because no answer does not mean that the device is absent |

Both operations are addressing, so they run before the management boundary and before each
section apply. A commit that adds only a block of a protocol to an instance therefore has the
device before a running engine of the protocol applies.
The order also holds for an engine that the commit starts. Its startup gives it the config before
the interface operations, and it opens no socket there: it registers `OnRoutingActivate`, and
`routing-activate` comes after the interfaces. An engine that opens a socket in an instance MUST
register it.
No address operation is in the plan for the lost device: an address that went with it comes
back in `configure-interfaces`.
<!-- test: internal/component/plugin/server/reload_instance_device_test.go TestInstanceEngineAppliesAfterInterfaces -->

The kernel is not asked in three cases:

- The new config has no named instance.
- Something moves. The plan then holds `place-interfaces` already, which reads the devices
  itself.
- A revert goes back to another interface backend. The devices are those of a backend that is
  not loaded yet, and `configure-interfaces` places the interfaces.

A return to the earlier config (an abort, the end of a confirm window, the undo of a refused
reload) looks at the kernel too, so it brings back a device that was lost in the meantime. The
look never refuses a return. In two cases the plan is the one without the look, and Ze raises the
warning `doctor-instance-device` with the command that ends the problem:

- Nothing answers for the VRF devices.
- `place-interfaces` would refuse a device that Ze did not make.

This holds for the plan only. When the interface component then applies `network` or `interface`,
it reads the devices again. A return still fails there on a device that Ze did not make, or on a
list that fails for another reason than a backend that is not ready.
<!-- source: internal/component/iface/instance_validate.go -- lostInstance, lostInstanceOnReturn, placedByConfigure -->
<!-- source: internal/component/iface/instance_place.go -- refusedDevice, reportLostInstanceKept, placeInterfaces -->
<!-- source: internal/component/iface/operation.go -- decomposeIfaceOperations -->
<!-- test: internal/component/iface/instance_lost_test.go TestLostDevicePlansPlaceInterfaces, TestUnreadDevicesRefuseTheCommit, TestBlockCommitMakesLostDevice, TestRevertMakesLostDevice, TestReturnGoesOnWithoutTheDevices -->

## The pipeline

`BuildOperationGraph` builds the graph. `TopologicalSortWithPriorities` (and
`TopologicalSort` when no routing priorities apply) orders it by taking the
ready operation of the lowest phase first. Stops, addressing changes,
non-routing starts (Phase 5a), and distance-ordered routing starts (Phase 5b)
therefore run in that order across the commit. The executor runs `Verify`, then
`Execute` (invoking `ManagementApplyHook` at `ManagementBoundaryIndex` and
staggering distinct Phase 5b routing owners), then `Commit`.

<!-- source: internal/component/config/transaction/operation.go -- Operation, the graph foundation -->
<!-- source: internal/component/config/transaction/depgraph.go -- BuildOperationGraph -->
<!-- source: internal/component/config/transaction/solver.go -- TopologicalSort, TopologicalSortWithPriorities, kahnSort, operationPhase, ManagementBoundaryIndex -->
<!-- source: internal/component/config/transaction/executor.go -- Verify, Execute, Commit, rollbackApplied -->

When an inverse operation fails, the executor preserves the operation’s
original error and marks the rollback incomplete. The reload coordinator
carries that result to native owners that decide whether to start work from
the restored configuration.
<!-- source: internal/component/config/transaction/executor.go -- IncompleteRollbackError, rollbackApplied -->
<!-- test: internal/component/plugin/server/config_prepare_test.go TestConfigPreparationInnerRollbackOutcome -->

## The decisions

**Decomposition and constraint rules live in the owning component, never in a
central switch.** `iface` and `bgp` each register their own decomposition
through `init()`. Remove a component and its operation handling goes with it.

**An ordering fact is DECLARED by the operation, and only what no declaration
can state is written as a rule.** Each operation names the resources it owns in
`Produces` and the resources it needs in `Consumes`, and the graph derives one
edge per producer and consumer pair over the same resource identity: whatever
produces a resource runs before what consumes it, and a destroy runs after every
destroy that consumes it. Nine hand-written rules said exactly that for two
roots, and each one had to spell the other root's operation labels to say it.
They are deleted.

The declaration decides that, and the verb does not. A modify that produces a
resource is ordered exactly as a create is, because one operation can apply a
whole section and bring a device or an address into existence while it does so,
which is what the `interface` root's configure operation does.

Five rules order the commits of every router, all in `iface`, and each states what no pair of
declarations can carry. One is a fact about two operations over DIFFERENT
resources: every address the commit removes leaves the host before any address
the commit adds arrives (`iface-remove-address-before-add-address`). That is
phases 3 and 4, in the order the requirement gives them. The other four place
the `configure-interfaces` operation after each of `add-address`,
`remove-address`, `add-interface` and `remove-interface`
(`interface-<operation>-before-configure`): it applies the end state of the
whole root and targets no resource. The rules that place `place-interfaces` and the two
address operations of a named instance come beside them (`registerInstanceRules`). A root
that adds a rule today is almost
certainly describing a produce and consume fact instead.
<!-- source: internal/component/iface/operation.go -- init -->

Two earlier rules became the first of the five. The first ordered a removal
before the addition of the SAME address, which is one address living on one
interface. The second held the new address on an interface until the old one
left, so no interface was ever bare: that was make-before-break. Deleting only the second would have left a
renumber unordered, because the old address and the new one are two different
addresses and the planner emits its additions first.
<!-- source: internal/component/config/transaction/depgraph.go -- addDerivedEdges -->

**A declared resource that names nothing orders nothing.** An entry carrying no
identifying value has an empty identity, `ValidateOperations` refuses the
operation that declares one, and the graph index leaves it out. An operation
crosses a JSON boundary from a plugin process, so an entry read as "any
resource" would let a hostile plugin order itself against every operation in the
transaction.

**Every participant with a diff is a node, decomposer or not.** A participant
the planner produced no operation for gets one COARSE node, synthesized by
`operationNodes`, which the executor applies through that participant's section
apply. So a root nobody decomposes is ordered against the operations the other
roots emit, and applied by the `config-apply` callback every plugin implements.

Coverage is what makes the ordering unconditional. Until 2026-09-08 the
orchestrator abandoned the operation path for the WHOLE transaction as soon as
one participant could not be decomposed, and fell back to the unordered section
apply, so the operations that were ordered correctly lost their order with it.
Every reload took that fallback in practice: a dozen plugins declare the `bgp`
root and none of them decomposes. The fallback is deleted, and a coarse node is
what replaced it.
<!-- source: internal/component/config/transaction/orchestrator.go -- operationNodes -->
<!-- source: internal/component/config/transaction/executor.go -- applySection -->

**A coarse node is placed between phase 4 and phase 5.** It runs after the
addresses and the interfaces the commit adds, and before the first operation
that creates or modifies something which binds them. The core knows nothing
about a root nobody decomposes, so the fail-safe default reads that participant
as a binder, and a binder belongs in phase 5. Inside phase 5 it runs before the
decomposed starts, because a binder has to find the subsystems it uses already
configured: the `bgp` root's peers start after the plugins that configure the
RIB, the graceful-restart state and the filters have applied their sections.

That order is derived from the verb and the resource kinds every operation
already declares. `providesAddressing` is the only place the engine reads a kind
for anything but identity: a root that PROVIDES addressing declares `address` or
`interface`, as the kind it targets or as a kind it produces, and a root that
BINDS it declares its own kind and lands on the phase 5 side with no edit to the
engine.

An operation that declares NOTHING, neither a target kind nor a produced
resource, is read as PROVIDING addressing, which is the fail-safe default
applied to the engine's own reading. The two errors cost what "The fail-safe
default" above says they cost: reading a provider as a binder puts every coarse
section before the addresses, which is the failure the requirement exists to
prevent, and reading a binder as a provider costs one session restart.

Two coarse nodes are ordered against each other by their dependencies: a plugin
applies after the plugins it depends on
([transaction-protocol.md](transaction-protocol.md#design-decisions)). **The code
does not do this yet.** It orders them by participant name, so that one commit
applies its sections the same way twice.

A single `SectionApplyNode` still carries only Phase 5 for surviving and added
config, while non-decomposed participants that declare `OperationSectionRetire`
receive a separate synthesized `SectionRetireNode` (`VerbDestroy` targeting
`ResourceNetworkInstance`) in `phaseStopBinder` ahead of Zone 2 whenever
named instances are removed or reassigned to a new routing table. In addition,
`TxCoordinator.SetPreTeardownHook` executes hub-owned pre-teardown work (scoped
instance drain and removed-instance listener closure) strictly after Zone 1
verification passes and before any Phase 2 retire or Zone 2 operation runs; on
rollback, Zone 2 VRF restoration and `SectionRetireNode` undo finish before the
hook's undo closure restores closed instance listeners.
<!-- source: internal/component/config/transaction/orchestrator.go -- TxCoordinator.SetPreTeardownHook -->

The position is a placement rather than an edge, and `placeZone3Nodes` takes
it once the sort is done. A coarse node stands for a whole participant section,
so it names no resource and nothing in the graph can state where it goes. An
edge invented for it would join cycles the operator never wrote.
The node of a routing protocol the same reload started is the exception: it
names what its activation creates, so its consumers earn real edges, and
`zone3Groups` runs them in its group.

`placeZone3Nodes` places non-routing coarse sections and decomposed operations
in Phase 5a ahead of Phase 5b routing protocols. Inside Phase 5b, it groups
operations by routing owner and orders groups by ascending
`(RoutingPriority, ownerName)`. A decomposed non-routing operation that waits
for a routing one joins the group of the last routing owner it waits for
(`zone3Groups`). `verifyEdgeOrder` then refuses the one order this placement
cannot give: a routing protocol that waits, directly or through other
operations, for one its configured distance places later.

One insertion point can satisfy both bounds only because the sort puts every
addressing addition ahead of every binder start. The graph orders what one
resource relates and says nothing about the rest, so a peer whose hold-time
changed used to sort ahead of an address another interface was gaining, and
therefore ahead of every coarse section placed after that address. The phase the
sort takes its next operation by is what closed that. `operationPhase` puts an
operation on one of three rungs, a stop, the addressing, and a start, and
`kahnSort` drains the lowest rung that has a ready operation. An operation joins
its rung only once every edge into it has run, so a rung never overrides a
dependency and never closes a cycle.

Phases 3 and 4 share the addressing rung, because which removal precedes which
addition is a fact about two addresses on one host rather than about a verb, and
the constraint rule `iface-remove-address-before-add-address` states it as an
edge. A rung would state it a second time, and the edge is the one that holds
against a rule pointing the other way.

The two bounds can still cross where an EDGE holds a binder start ahead of an
address the commit adds, which no first-party declaration produces. The
addressing bound wins there, because a binder started before its address is the
failure the requirement exists to prevent.
<!-- source: internal/component/config/transaction/solver.go -- placeZone3Nodes, verifyEdgeOrder, sectionNodePosition -->
<!-- source: internal/component/iface/operation.go -- iface-owned decomposition -->
<!-- source: internal/component/bgp/plugin/operation.go -- BGP-owned decomposition -->
<!-- source: internal/component/bgp/reactor/operation.go -- peer add, remove and modify primitives -->

**`verify -> execute -> commit` with rollback, not best-effort apply.** A later
operation-commit failure still reverses every successfully applied operation.
The coordinator first replays operation journals in reverse actual apply order,
then restores coarse section-owned configuration. A service installer may bind
to an interface that an original inverse recreates, so section restoration cannot
be a blanket prerequisite for operation undo. Each inverse keeps the original
transaction ID and captured owner lifetime. Undo attempts continue after an
error, preserving all errors, under a fresh rollback budget rather than the
expired apply deadline; section restoration shares that bounded context.

Source eligibility and advertisement restoration are separate from generic
infrastructure undo. Their source lifecycle must keep visibility fenced until
old filters have been restored and acknowledged; generic rollback ordering does
not supply that lifecycle.

BGP and interface journals remain reversible through the outer hub reload:
operation commit does not discard them. Whole-reload rejection invokes the
original inverses before restoring dependent sections, restarting owners the
reload removed between those inverses by their declared dependencies and the
coarse-node placement above, all under one rollback deadline; acceptance uses
acknowledged `config-complete` callbacks after durable publication. A cleanup
failure there reports that the candidate is active, never that it rolled back.
<!-- source: internal/component/config/transaction/orchestrator.go -- runOperationPath -->
<!-- source: internal/component/config/transaction/executor.go -- rollbackApplied -->
<!-- source: internal/component/plugin/server/reload_recovery_schedule.go -- planRecoverySchedule, runRecoverySchedule -->
<!-- source: internal/component/config/transaction/solver.go -- InverseSectionPosition -->

**A remove-peer's inverse restores the peer the reactor was running.** The
settings come from that peer, not from the config subtree the operation carries.
The routes a peer originates, its filter chains, its loop-detection policy and
its redistribution bindings are added by the full config loader after the
reactor's own config parser has run, so a peer rebuilt from the subtree comes
back with a session and no routes.
<!-- source: internal/component/bgp/reactor/operation.go -- runningPeerSettings -->
<!-- source: internal/component/bgp/config/peers.go -- peersAndDynamicGroups -->

**Verify applies no dynamic group.** The reload loaders return the peers, the
globals and the dynamic groups, and install none of them, so verify and the
budget estimate leave the running reactor as it was. The two share one
pipeline. Every reactor the config loader builds holds the TreeReloadFunc,
which reads no file: it loads the tree the coordinator hands ApplyConfigDiff,
and it builds a peer `create bgp peer` adds, from the running configuration
with the new entry joined, so that peer inherits the bgp-level policy whether
the daemon's config came from a file or from stdin. Only a file-configured
reactor also holds the ReloadFunc, which re-reads the file; verify keeps the
file. A reactor built without the TreeReloadFunc, which only a reactor package
test builds, refuses ApplyConfigDiff: it holds no pipeline that can build a
peer from the tree. On a daemon started from stdin, verify runs the tree
loader on the complete candidate, including its dynamic groups. During the
transaction the coordinator lends that same tree to BGP. Section checks and
named operations share one resolved population, with its group defaults,
filter policies and routes. The loan ends when the transaction finishes,
including a failure during verify. A late peer operation carries its original
transaction ID and fails once that transaction no longer owns the candidate.
<!-- source: internal/component/bgp/config/loader_create.go -- createReloadFunc, createTreeReloadFunc, reloadPeersFromTree -->
<!-- source: internal/component/bgp/reactor/reload_tree.go -- loadPeersFromConfig -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- createdPeerSettings, createdPeerFromRunning -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- dynamicGroupsLoad -->

**Dynamic peers are reconciled by their own journaled step, the first one after
the globals.** No configuration names a dynamic peer, so the peer diff skips it.
The step compares what the old and the next template build for each dynamic
peer's address: a peer whose group is gone or whose range no longer covers it is
stopped with Cease subcode 3, a peer the swap plan cannot keep is stopped with
Cease subcode 6, and the rest swap in place through the configured peer's
copier. Its inverse reinstalls the previous group set and undoes the swaps in
reverse order. It does not rebuild a dynamic peer the step stopped, which is the
one exception to the remove-peer rule above: nothing names that peer, so it is
accepted again under the restored group when it reconnects.
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- reconcileDynamicGroupsJournaled -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- planDynamicGroupsLocked -->

**A modify-peer swaps the running session's settings in place where the change
allows it.** The decision is `peerSettingsSwapPlan`, the same one the section
apply's reconcile takes, so which path a reload travels does not decide whether
the operator's session bounces. Peers exchanging remote endpoints release
their old connections before either replacement starts. A third peer changing
only its description updates in place. The configuration loader requires a
unique remote IP for each configured peer. The reactor indexes live sessions
by remote IP and port. Each named removal and its inverse use that complete
key, so they preserve other runtime connections sharing the address. A local address inherited from a group carries the same ordering
dependency as one set on the peer.

A name in the running configuration can belong to a peer skipped at startup
for a missing required field. A commit completing that definition adds the
peer. If the commit rolls back, the journal removes precisely the peer it added.
<!-- source: internal/component/bgp/reactor/operation.go -- runningPeerSettings, swapPeerForOperation, removePeerForOperation -->
<!-- source: internal/component/bgp/plugin/operation.go -- decomposeBGPOperations -->

**A transaction resolves its candidate peers once.** An add-peer or
modify-peer takes its peer from the loaded candidate. The loader reads the
configuration file or, for a daemon started from stdin, the coordinator's tree. A bgp-level change on N peers would cost 2N of
those, one per operation in verify and again in apply, so the reactor keeps the
candidate of the current transaction, keyed by its transaction ID (verify
receives it, apply reads it from the operation's journal), and hands each
operation its own copy of its peer, because `AddPeer` keeps the pointer it is
given. The transaction's `config-complete` receipt drops the candidate, and a
resolution for any other transaction replaces it, so at most one transaction's
candidate is held.
<!-- source: internal/component/bgp/reactor/operation_candidate.go -- operationCandidateSlot, operationCandidatePeer -->
<!-- source: internal/component/bgp/reactor/operation.go -- VerifyConfigOperation, reloadCandidatePeer -->
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- peerSettingsSwapPlan -->

**A reconcile-peers carries the rest of a bgp diff the peer operations leave.**
A root that owns operations gets no section apply, so a change no operation
names, such as another group's hold-time, the `router-id` or a dynamic group
beside a group's import-layer change, would be dropped. The bgp decomposer
emits one `reconcile-peers` when the bgp root without its static peer bodies
changed, or when a peer no other operation names resolves differently, and it
consumes every peer those
operations produce, so it runs after them. The reactor applies it as the
section apply's reconcile over the candidate root, under the operation's own
journal: a later failure undoes it with the rest of the commit.
<!-- source: internal/component/bgp/plugin/operation.go -- bgpResidualOperation -->
<!-- source: internal/component/bgp/reactor/operation.go -- ApplyConfigOperation, operationBGPTree -->

**A test that reaches a plugin: `test/reload/config-apply-ordering-coarse-root.ci`.**
It changes one root nothing decomposes and asserts the line the receiving plugin
prints from its own `config-apply` handler.

**The engine orders by a verb and a resource kind, never by an operation
label.** An operation carries `create`, `destroy` or `modify` plus the kind of
the resource it targets, and that pair is the whole vocabulary the graph and the
solver read. The label stays on the operation as the emitting component's own
word for the work, and the owner dispatches on it. So a root joins the ordering
by declaring a verb, not by adding a constant to a list the engine owns: the
list is gone, and `interface` and `bgp` now spell their own labels.
<!-- source: pkg/plugin/rpc/types.go -- OperationVerb, ConfigOperation -->
<!-- source: internal/core/bgp/configop/configop.go -- the bgp root's labels -->

**An operation with no verb aborts the transaction.** It is refused at planning,
with an error naming the plugin, the root and the operation id, and never read
as `modify`: a default would give a create the dependencies of a change in
place, which is the silently wrong value `ai/rules/principles.md` bans. Ze is
pre-release with no shipped external plugin, so no compatibility shim accepts a
payload without one.
<!-- source: internal/component/config/transaction/operation.go -- ValidateOperations -->

**Every cycle is rejected.** A swap of two addresses between interfaces used to
be a cycle by construction, and the solver relaxed it by removing the
cross-interface edges, which left both addresses present for the duration of the
swap. That window was make-before-break. With the rule that closed the cycle
deleted, a swap carries one destroy and one create for each address with a single
edge between them, so there is no cycle to break and nothing relaxes one.
`TopologicalSort` answers `ErrOperationCycle` for any graph it cannot order.

The readiness event comes from the interface backend. The kernel backend's
monitor reports each kernel address change. VPP sends no notification for an
interface address, so the VPP backend emits `addr-added` and `addr-removed`
itself once the synchronous binary API reply reports success.
<!-- source: internal/plugins/iface/vpp/monitor.go -- emitAddress -->

An `add-interface` operation settles on `(interface, created)`. The kernel
backend's monitor reports each new kernel link. VPP sends no
`sw_interface_event` for a create, so each VPP create path (loopback, VLAN
sub-interface, gre, gretap, ipip, vxlan, wireguard) emits `created` itself,
after the last step of the create has succeeded. The payload carries the full
interface name, the `sw_if_index` and the interface type, and omits the MTU
that no create reply carries. Removal needs no VPP emit: no settlement rule
waits on it, and VPP reports a deleted interface in a `sw_interface_event`,
which the monitor turns into `down`, as the kernel backend does.
<!-- source: internal/plugins/iface/vpp/monitor.go -- emitCreated -->
<!-- source: test/plugin/vpp-loopback-reload-create.ci -- the reload that creates a VPP interface -->

**Settlement waiters are armed before the apply**, so a readiness event that
arrives fast is not missed.

The graph is reached from the real reload path: `runTxCoordinator` calls
`SetOperationPlanner`, and the orchestrator runs the operation path.
<!-- source: internal/component/plugin/server/reload_tx.go -- runTxCoordinator -->
<!-- source: internal/component/plugin/server/reload_tx.go -- SetOperationPlanner wiring -->
<!-- source: internal/component/config/transaction/orchestrator.go -- the operation path -->

The external contract is mandatory for v1 plugins: SDK types in
`pkg/plugin/sdk/sdk_types.go`, RPC transport in `internal/component/plugin/ipc/rpc.go`
(`config-operation-decompose`, `verify`, `apply`, `rollback`, `commit`), bridge in
`internal/component/plugin/server/config_tx_bridge.go`. The contract carries the
kebab-case keys `verb`, `produces` and `consumes` beside `type`, and a payload
that carries no `verb` is refused rather than ordered. The SDK re-exports the
three verb values and no operation label: a label belongs to the plugin that
emits it.

## What the tests do not reach

The applied ORDER is read on the real path from the kernel's own notifications.
`test/reload/config-apply-ordering-address-swap.ci` gives two interfaces each
other's address in one commit and reads the notifications back through `ip
monitor`. It asserts what the requirement asks for: each address leaves the
interface that held it before it arrives on the one that takes it, and no
interface ever holds both.
`test/reload/config-apply-ordering-mixed-root.ci` proves the same ordering with a
second root in the transaction, using a static route whose gateway resolves only
against the new address. Both carry `option=needs-linux:caps=net-admin`, so they
run in the QEMU VM and skip on a host without CAP_NET_ADMIN.

Both were walked in the QEMU guest on 2026-09-11, under this policy and against
Ze's own runtime kernel. `mixed-root` passes, and it reddens under each of two
reverts: unregister the constraint rule `iface-remove-address-before-add-address`
and the new address arrives before the old one leaves; make `sectionNodePosition`
answer 0 and the static section applies before its gateway's prefix exists, so
the kernel refuses the route. Phases 3 and 4 therefore hold on a real kernel,
and so does the placement of a coarse root at the phase 4 to phase 5 boundary.

`address-swap` proves phases 3 and 4 the same way, and since 2026-09-11 it
proves phases 2 and 5 as well, against the same kernel. The session is what
observes them, so the check peer holds its connection open for the whole reload
(`option=linger`) and never closes one itself. A second connection then exists
only because the daemon stopped the session and started it again: ze dials again
on its retry timer whoever closed, so a connection COUNT fences nothing unless
the peer cannot close first. The peer marks the return by copying a file, and
the driver waits for that file before it signals the daemon, which is what lets
the reload finish and print `sighup reload complete`.

The file reddens under one revert for each half. Restore the pre-`284620ac2`
early return in `decomposeBGPOperations` and the peer is never stopped: the held
connection stays up, no second connection comes, and the driver reports "the
check peer never wrote session-returned.txt". Unregister
`iface-remove-address-before-add-address` and the swap lands make-before-break.
Both walks and the green run are in the file's DISCRIMINATION header with their
log paths.

Until that walk, phases 2 and 5 were asserted by unit tests only
(`internal/component/bgp/plugin/operation_disturbed_test.go`,
`internal/component/plugin/server/reload_disturbed_test.go`), and the file could
not pass on any build: its driver killed the daemon at the end of phase 4, so
`reloadComplete()` (`cmd/ze/hub/main_reload.go`) never ran, and its
two-connection expectation was reached by a daemon emitting no peer operation at
all.

The rotation, swap and reip tests reach none of that. They rotate BGP
router-ids, so they emit peer operations only, two peers changing router-id
share no resource, and the graph gives them no edge to make a cycle from. Each
of their headers now says so and points at the address test that carries the
claim its own file name suggests. The create and delete tests emit real iface
interface operations and are Linux-only.

The operation-count warning at 10000 and the cycle-depth rejection at 100 are
named in the design and not enforced in the graph builder. Config is operator
supplied and bounded, so neither is a security boundary.

The step-3 owner state check is not implemented in `armSettlementWaiters`, which
subscribes and nothing more.

The `configure-interfaces` operation is applied by the same function the
section apply calls, so what a reload applies does not depend on which of the
two paths it travels. The operation path used to apply neither, since a
participant that owns operations receives no section apply: an interface reload
through it never republished the name mapping, never reconciled the DHCP
clients and never reconciled the router advertisements.
<!-- source: internal/component/iface/register.go -- applyPendingConfig, OnConfigApply, OnConfigOperationApply -->

The iface decomposer skips an address that the ACTIVE config already gives to
the SAME interface with the same prefix length, and skips nothing else: an
address moving to another interface, and an address whose prefix length changes,
each produce a create beside the destroy of the old one.
`iface-remove-address-before-add-address` puts the destroy first, so an address create never meets the address it replaces.
<!-- source: internal/component/iface/operation.go -- decomposeIfaceOperations -->

A root outside `iface` that declares an address in `Produces` would be a second
producer of one resource. Nothing does today, and the derivation gives two
producers of one resource no edge between them: what orders them is the
uniqueness rule above.
