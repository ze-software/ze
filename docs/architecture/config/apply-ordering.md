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
Phase 5b. `RoutingPrioritiesFromParticipants` maps each routing participant to
its configured `rib distance` priority (using `rib distance ebgp` when any eBGP
peer is configured, or `rib distance ibgp` when only iBGP peers are configured).
`TopologicalSortWithPriorities` and `placeZone3Nodes` place non-routing binders
in Phase 5a and sort routing protocol groups in Phase 5b by ascending
`(RoutingPriority, ownerName)`.

A non-routing operation that depends on a routing one cannot run in Phase 5a.
`zone3Groups` places it with the last routing protocol it waits for, after the
operations it depends on and before the next protocol, whether the dependency is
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
distinct routing owners. The first routing owner starts immediately. Each later
routing owner waits only for the remaining portion of one second since the
previous owner started, with zero intra-owner wait. `computeApplyDeadline` adds
`RoutingStaggerAllowance` to the base apply deadline. Rollback runs unstaggered
under `computeRollbackDeadline` and undoes Zone 3 operations, the management
hook, Zone 1 and Zone 2 operations, and coarse sections in reverse order.
<!-- source: plan/records/ruling-essential-services-hold-boot.md -- requirements 13 through 17 -->
<!-- source: internal/component/config/transaction/solver.go -- RoutingPrioritiesFromParticipants, TopologicalSortWithPriorities, ManagementBoundaryIndex, placeZone3Nodes, zone3Groups -->
<!-- test: internal/component/config/transaction/routing_order_test.go TestSolverPlacesDependentsOfRoutingOperations -->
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

Ze has no VRF support today. This is a constraint on the design. It is not a
claim about the code.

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

**Phases 2 and 5 are out of reach for a binder nobody decomposes.** Both phases
need one binder to take TWO steps in one commit, a stop before the addresses
move and a start after. A participant with no decomposer gets one coarse
section-apply node, and one node cannot be split in two. Two roots register a
decomposer, `interface` and `bgp`, so every other binder has one lump.
<!-- source: internal/component/config/transaction/operation.go -- RegisterOperationDecomposer -->
<!-- source: internal/component/config/transaction/solver.go -- placeZone3Nodes, appendSectionNodes -->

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

**A peer whose source address the kernel picks is stopped too.** A peer with
`connection.local.ip` absent or `auto` binds an address Ze did not choose. Ze
cannot say whether this commit takes that address away. The fail-safe default
answers it: the session is stopped and started as soon as any address is
disturbed. Its two operations declare every disturbed address, so the ordering
still holds. Ze binds specific addresses everywhere else, so the wildcard
carve-out frees no BGP session.
<!-- source: internal/component/bgp/plugin/operation.go -- peerAddressConsumes -->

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
reads no listing and is unaffected.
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

One rule survives, in `iface`, and it states a fact about two operations over
DIFFERENT resources, which no pair of declarations can carry: every address the
commit removes leaves the host before any address the commit adds arrives
(`iface-remove-address-before-add-address`). That is phases 3 and 4, in the
order the requirement gives them. A root that adds a rule today is almost
certainly describing a produce and consume fact instead.

Two rules became that one. The first ordered a removal before the addition of
the SAME address, which is one address living on one interface. The second held
the new address on an interface until the old one left, so no interface was ever
bare: that was make-before-break. Deleting only the second would have left a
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

Two coarse nodes are ordered against each other by participant name. Nothing in
the requirement orders one uncovered participant against another, and the order
the orchestrator is handed comes from a map walk, so the name is what makes one
commit apply its sections the same way twice.

One node still cannot carry phases 2 and 5 both, so a coarse binder is started
against the new addresses and never stopped before the old ones go. That is the
limit "What is not built" above states.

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
the one surviving constraint rule states it as an edge. A rung would state it a
second time, and the edge is the one that holds against a rule pointing the
other way.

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
each produce a create beside the destroy of the old one. The surviving rule puts
the destroy first, so an address create never meets the address it replaces.
<!-- source: internal/component/iface/operation.go -- decomposeIfaceOperations -->

A root outside `iface` that declares an address in `Produces` would be a second
producer of one resource. Nothing does today, and the derivation gives two
producers of one resource no edge between them: what orders them is the
uniqueness rule above.
