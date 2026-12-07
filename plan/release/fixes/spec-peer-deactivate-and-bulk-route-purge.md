# Spec: peer-deactivate-and-bulk-route-purge

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | `delete bgp peer` removes a configured peer behind the configuration's back, so the reactor and the file disagree until a reload, and no surface tells a peer `create bgp peer` built from one the configuration declares. |
| Scope | protocol |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Topic | Decision |
|-------|----------|
| `create bgp peer` and `delete bgp peer` scope | Strictly for ephemeral peers. `delete bgp peer` on a peer not created with `create bgp peer` MUST fail and name the config command to delete or deactivate it. `create bgp peer` for a peer that already exists (configured or ephemeral) MUST fail. |
| `deactivate` semantics vs read-loop `pause`/`resume` | Keep `deactivate` uniform with `docs/guide/config-deactivate.md`: it marks the config node `inactive:`, sends an RFC 4271 Cease NOTIFICATION, tears the session down, bulk-purges its routes, and removes the peer from the reactor (no BGP-only `Idle (Admin)` exception in `PruneInactive`). Leave read-loop `pause`/`resume` as-is. |
| Ephemeral peer origin and config commit interaction | Ephemeral peers carry an origin marker and survive unrelated config commits. If a config commit configures that same peer, the configured peer takes over from the ephemeral peer. |

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `cdec009461` (the draft was researched at `ab1b1789a4`; no commit between the two touches the reactor, the peer command plugin, the RIB plugin, `ribevents`, the guide page or the functional test this spec names) |
| Verdict | REWORK: most of the original Task landed; two defects, one page, two proofs and one feature remain |
| Landed: Cease on removal | `81d93cf30e` "BGP: send Cease before a config change stops a session". `Peer.stopWithCease` (`internal/component/bgp/reactor/peer.go`) marks the peer stopping, sends the Cease on the live session, refuses a held inbound connection, then stops the peer. `doRemovePeer` (`internal/component/bgp/reactor/reactor_peers.go`) passes `message.NotifyCeasePeerDeconfigured`, RFC 4486 subcode 3, and `completeRemovals` runs the stop outside the reactor lock. The original Task's "the socket closes with no NOTIFICATION" is false at HEAD |
| Landed: created-peer marker and reload survival | `3b9366fa72` and `4ddd3c3914` "a reload keeps the peers create bgp peer built". `Reactor.createdPeers` (`reactor.go`) records each peer `create bgp peer` built (`AddDynamicPeerWithGrant`); `reconcilePeersJournaled` keeps a created peer the candidate does not name; `ReloadRunning` hides it from the diff; `SetConfigTree` drops the mark once a new tree declares the peer by name or address, so the configuration takes it over (`reactor_api.go`). The original Task's "no peer carries an origin marker" and "an ephemeral peer does not survive the next commit" are false at HEAD |
| Landed: administrative hold | YANG revision 2026-10-21 added `container shutdown` on the peer (`ze-bgp-conf.yang`: "The peer is held administratively down", Cease subcode 2 with the RFC 9003 message on a commit that adds it), moved live by `Peer.applyAdminShutdownChange`, with `request peer <selector> disable` and `enable`. `show bgp peer` reports it in the `administrative-down` field (`summary.go`). This is the pause the original Task said does not exist |
| Landed: purge with re-election | `RIBManager.emitPurgedWithdraws` (`internal/component/bgp/plugins/rib/rib_bestchange.go`) re-elects each route the departed peer was best for and publishes an Update when another path survives, a Withdraw otherwise. `test/plugin/api-peer-create-delete-rib.ci` proves that a created peer's route reaches the Adj-RIB-In, the RIB and the best path, that an unrelated commit and a reload keep the peer, and that `delete bgp peer` withdraws its route from a configured neighbour and tells a subscribed plugin |
| Owner decision satisfied by what landed | `deactivate` stays uniform: `PruneInactive` drops the node, the diff emits a removal, and the removal sends Cease subcode 3 and purges the routes. No `Idle (Admin)` exception exists, and no producer in the tree prints `Idle (Admin)` |
| Remains: defect 1 | `handleBgpPeerDelete` (`internal/component/bgp/plugins/cmd/peer/peer.go`) resolves one peer and calls `RemovePeer` on the lifecycle adapter for ANY peer. The adapter (`reactorAPIAdapter.RemovePeer`, `reactor_api.go`) also drops the peer from the running configuration. On a configured peer the file still declares it, so the next reload adds it back, and `update bgp config` would instead write the deletion into the file. Four functional tests assert this behaviour (Changed-Wire Census). The owner decided on 2026-11-24 that it MUST fail and name the config command |
| Remains: defect 2 | No operational surface says whether a peer is configured, created at runtime or built from a listen-range group: `PeerInfo` (`internal/component/plugin/types_bgp.go`) carries no such field, and the peer command plugin's columns hold no such key |
| Remains: defect 3 | `docs/guide/config-deactivate.md` promised that an administratively disabled peer shows as `Idle (Admin)`, a state nothing prints, and named a generic `enabled` / `admin-state` leaf the BGP peer does not have. Fixed in the commit that lands this design. The `delete bgp peer` YANG description (`ze-peer-cmd.yang`) still says it deletes "the peer from the running configuration", with no word that it serves created peers only |
| Remains: feature | The bulk purge. `emitPurgedWithdraws` publishes ONE best-change batch per purged route ("one batch per route, the way an UPDATE publishes its own election"), so a peer that was best for a full table emits one bus event per prefix. The original Task's "the bus already carries one event per family" is false at HEAD: `purgeBestPrevSlot` collects per family, the publication is per route |
| Remains: proof | No test deactivates a peer and reads the RIBs; no interop scenario shows a neighbour receiving Cease subcode 3. `test/interop/scenarios/shutdown-cease-frr` covers the daemon stop only |
| Would overturn it | A refusal in the delete path for a peer absent from `createdPeers`; a peer-origin key in `show bgp peer`; a peer-scoped purge event in `internal/core/bgp/ribevents` |

The original Task (2026-09-06) described a tree in which deactivate dropped the
session without a NOTIFICATION, no peer carried an origin, and a created peer
died at the next commit. Three commits since fixed those, and the owner's
2026-11-24 rulings settled the questions it left open: deactivate stays removal,
`shutdown` is the pause, and `delete bgp peer` serves created peers only. What
is left is small and well bounded, except the bulk purge, which is a separable
saving rather than a defect (choice C-1).

## Task

The operator has three ways to stop a peer, and after this spec each has one
meaning.

- `deactivate bgp peer <name>` in the config editor, then `commit`: the peer is
  removed, as every deactivated node is. The neighbour receives Cease subcode 3
  (Peer De-configured), the peer's routes leave the RIBs, and it leaves
  `show bgp peer`. `activate` and a commit bring it back as a new peer.
- `set bgp peer <name> shutdown`, then `commit` (or `request peer <selector>
  disable` at runtime): the peer stays configured and visible, held
  administratively down. This is the pause.
- `delete bgp peer <selector>` at runtime: removes a peer `create bgp peer`
  built, and nothing else.

What is still wrong:

1. `delete bgp peer` also removes a configured peer, and leaves the running
   configuration disagreeing with the file. The owner ruled it MUST fail and
   name the config commands.
2. Nothing shows which kind a peer is.
3. A guide page promised `Idle (Admin)` for a disabled peer (fixed with this
   design), and the delete command's YANG description promises a deletion it
   will refuse.
4. No test proves deactivation purges the RIBs, and no interop scenario proves a
   neighbour receives Cease subcode 3.
5. The bulk purge: the owner asked for one message meaning "drop every route
   from this peer", so a peer holding a full table does not emit one bus event
   per prefix on teardown. Choice C-1 decides whether it is built here or in a
   spec of its own.

`create bgp peer` for an address or derived name that already exists stays
refused, as it is at HEAD (`ErrPeerExists` and the name-collision check in
`AddDynamicPeerWithGrant`); its message is brought to the what, why and fix
shape.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress. -->

### Architecture Docs
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - `Peer.Stop`, the teardown table, and the inbound-connection table
  → Constraint: the page already says a peer leaving the configuration is refused with Cease, Connection Rejected, and stopped through `stopWithCease`; the `cleanup()` step no longer claims a NOTIFICATION. The journal row that tracked the stale claim is owned below and resolves at closure.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - how `bgp-rib` stores best records and keys them by `bestPeer` (owner, address)
  → Constraint: a best record names its source by the interned `bestPeer` slot; a bulk purge event can only name a source the consumer stored with each route, so every consumer that holds per-route state must store it.
- [ ] `docs/architecture/api/process-protocol.md` - the event contract external plugin processes decode
  → Constraint: a new event type is a new subscription; a plugin subscribed to best-change and not to the purge event keeps purged routes, so the page must say so in the same change.
- [ ] `docs/guide/config-deactivate.md` - what deactivate does at apply time
  → Decision: deactivate stays removal (owner, 2026-11-24); the page names `shutdown` for the hold.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4271.md` - Section 8.2.2, Established State, ManualStop
  → Constraint: "sends the NOTIFICATION message with a Cease" and "deletes all routes associated with this connection" are both owed on an operator-initiated stop; both are implemented at HEAD, and this spec adds their proof.
- [ ] `standards/rfc/short/rfc4486.md` - the Cease subcodes
  → Constraint: subcode 3 Peer De-configured on removal or deactivation, subcode 2 Administrative Shutdown on `shutdown`, subcode 6 Other Configuration Change on a settings restart; the subcode 3 row gains its interop evidence here.
- [ ] `standards/rfc/short/rfc9069.md` - BMP Loc-RIB monitoring
  → Constraint: a collector receives per-prefix Route Monitoring only, so a bulk purge must be expanded to per-prefix withdrawals before it reaches BMP.

**Key insights:** (minimal context to resume after compaction)
- Deactivate, config removal and `delete bgp peer` already share one removal path with Cease subcode 3 and the purge. Only `delete bgp peer`'s reach is wrong.
- The created-peer marks (`createdPeers`) already exist and are the origin record; the listen-range marker is `PeerSettings.IsDynamic`. No new marker is needed.
- The purge publishes one batch per route on purpose (ordering against later elections). A bulk event can replace only the routes left with no path, and needs the source on every add and update entry.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/component/bgp/plugins/cmd/peer/peer.go` - `handleBgpPeerDelete` resolves one peer with `ResolveSinglePeer` and calls `RemovePeer` on the lifecycle for any peer, answering "peer removed"; the column order and labels of `show bgp peer` are registered in `registerColumns` and `registerAliases`
- [ ] `internal/component/bgp/plugins/cmd/peer/create.go` - `handleBgpPeerCreate` parses the address, refuses an unknown bus endpoint with a what, why and fix refusal, then calls `AddDynamicPeerWithGrant`; any reactor error is answered as "create peer failed: " and the error text
- [ ] `internal/component/bgp/reactor/reactor_peers.go` - `RemovePeer` and `doRemovePeer` remove any peer by address with Cease subcode 3; `AddDynamicPeerWithGrant` refuses an existing peer key (`ErrPeerExists`) and a name collision, then marks the peer in `createdPeers` in the same critical section that publishes it
- [ ] `internal/component/bgp/reactor/reactor_api.go` - `reactorAPIAdapter.RemovePeer` removes the peer, drops its created mark and drops its entry from the running configuration; `SetConfigTree` hands a created peer to the configuration once a tree declares it; `ReloadRunning` hides created peers from a reload's diff; `peerSnapshots` builds every `PeerInfo` under the reactor read lock; `reconcilePeersJournaled` keeps created and listen-range peers the candidate does not name
- [ ] `internal/component/bgp/reactor/operation.go` - `removePeerForOperation` removes the peer a config operation names (the deactivate and config-removal path)
- [ ] `internal/component/bgp/reactor/peer.go` - `Peer.stopWithCease` sends the Cease on the live session before stopping the peer
- [ ] `internal/component/bgp/reactor/peer_settings.go` - `PeerSettings.IsDynamic` marks a peer built from a listen-range group template
- [ ] `internal/component/config/prune.go` - `PruneInactive` removes inactive containers and list entries before any consumer reads the tree
- [ ] `internal/component/plugin/types.go` - `ReactorConfigurator.CreatedPeers` answers a copy of the marks
- [ ] `internal/component/plugin/types_bgp.go` - `PeerInfo` carries `AdministrativeDown`, `GroupName` and `PeerOwner` ("the immutable engine Peer incarnation") and no origin
- [ ] `internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang` - `delete bgp peer` is described as tearing down the session and deleting the peer from the running configuration
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - `container shutdown` holds the peer administratively down
- [ ] `internal/component/bgp/plugins/rib/rib_bestchange.go` - `purgeBestPrevSlot` collects per-family withdraw entries for one `bestPeer` slot; `emitPurgedWithdraws` re-elects each and publishes one batch per route; `publishBestChangesWithIssues` emits `ribevents.BestChange` and then `bgpredist.EmitBestChange`
- [ ] `internal/component/bgp/plugins/rib/rib.go` - `handleStructuredState` releases the departed peer's Adj-RIB-In and runs the purge, unless Graceful Restart retains the peer
- [ ] `internal/core/bgp/ribevents/ribevents.go` - `BestChangeEntry` and `BestChangeBatch` carry no contributing source; the action vocabulary is add, update, withdraw
- [ ] `internal/component/bgp/plugins/bmp/bmp_locrib.go` - `handleBestChange` turns each batch into Loc-RIB Route Monitoring messages and holds no per-route table
- [ ] `internal/plugins/flowexport/enrichbgp.go` - `bgpEnrichBuilder.applyBatch` keeps a table keyed by prefix, deleting on withdraw and setting on add or update
- [ ] `internal/component/bgp/redistribute/producer.go` - `EmitBestChange` converts each best-change batch into a redistribution route-change batch, copying no peer
- [ ] `test/plugin/api-peer-create-delete-rib.ci` - its last two steps assert that deleting a configured peer leaves the file and that a reload and a fresh start bring the peer back
- [ ] `internal/test/fixture/plugin_fixture_01_save.go` - `plugin01SaveDeletesAPeer` deletes the configured peer 127.0.0.1 at runtime and asserts `update bgp config` writes the deletion into the file
- [ ] `docs/guide/config-deactivate.md` - before this design, promised `Idle (Admin)` for an administratively disabled peer

**Behavior to preserve:** (unless the user explicitly said to change it)
- Everything the Disposition lists as landed, with its tests.
- Read-loop `request peer <selector> pause` and `resume` (flow control): the session stays Established and no route is purged.
- Graceful Restart retention: a retained peer's routes are not purged at session down (`RIBManager.handleStructuredState`, the retained-peer branch).
- A route another peer still holds passes to the survivor in one Update, never a Withdraw followed by an Add (`emitPurgedWithdraws`).
- `send bgp <selector> withdraw all` keeps acting on the announce registry.
- Every field the best-change JSON carries today keeps its key and meaning.
- `delete bgp peer` on a created peer keeps removing it, its routes and its running-configuration entry.

**Behavior to change:** (only what the user asked for)
- `delete bgp peer` on a configured or listen-range peer is refused, and changes nothing.
- `create bgp peer` on an existing peer keeps being refused, with a what, why and fix message.
- `show bgp peer` names each peer's origin.
- The pages and the YANG description say what the code does.
- (C-1, option A) A departed peer's routes left with no path are announced to consumers in one event.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Created-peer marks | `internal/component/bgp/reactor/reactor.go` `Reactor.createdPeers`; `reactor_peers.go` `AddDynamicPeerWithGrant`; `reactor_api.go` `SetConfigTree`, `ReloadRunning`, `CreatedPeers` | Records which peers `create bgp peer` built, keeps them across a reload, hands one to the configuration when a tree declares it | Extends: the delete refusal and the origin field read the same marks under the same lock. No second marker is added |
| Listen-range marker | `PeerSettings.IsDynamic` (`peer_settings.go`), set by `ParseDynamicGroupTemplate` and `buildDynamicPeerSettings`; `PeerInfo.GroupName` | Marks a peer built from a listen-range group template, with its group | Extends: it is the `dynamic` value of the origin, and the refusal names the group |
| Removal with Cease | `Reactor.RemovePeer`, `doRemovePeer`, `removePeerLocked`, `Peer.stopWithCease`, `completeRemovals`; `removePeerForOperation` on the config path | Sends Cease subcode 3, stops the peer, releases its router-id claim and Path Identifiers, publishes one down with `rpc.ReasonPeerRemoved` | Does not apply as a change: deactivate, config removal and the created-peer delete already share it. This spec adds its interop proof |
| Lifecycle removal with running-config drop | `reactorAPIAdapter.RemovePeer` (`reactor_api.go`), reached through `plugin.ReactorLifecycle` | Removes any peer and its running-configuration entry | Replaces: the command reaches a removal that refuses a peer the marks do not hold, decided under the reactor lock. The unconditional form leaves the lifecycle interface (no-layering) |
| Administrative hold | `container shutdown` (`ze-bgp-conf.yang`), `Peer.applyAdminShutdownChange`, `request peer <selector> disable` / `enable`, `PeerInfo.AdministrativeDown` | Holds a configured peer down and visible, with Cease subcode 2 | Does not apply as a change: it is the pause; the refusal and the guide point to it |
| Deactivate pruning | `config.PruneInactive` (`internal/component/config/prune.go`) | Removes an inactive node before any consumer reads the tree | Does not apply: the owner kept it uniform, with no BGP exception |
| Operator refusal shape | `opererr.New` and `plugin.OperatorErrorResponse`, as `handleBgpPeerCreate` uses for an unknown bus endpoint | Answers a refusal with problem, reason and fix | Extends by use: the delete refusal and the create collision answer through it |
| Peer table columns | `registerColumns` and `registerAliases` (`peer.go`), `command.RegisterColumns` | Orders and labels the fields of `show bgp peer` | Extends: the origin field registers its column and label there |
| Peer purge and re-election | `RIBManager.purgeBestPrevForOwner`, `purgeBestPrevSlot`, `emitPurgedWithdraws`, `withdrawIfUnheld` (`rib_bestchange.go`) | Drops the departed source's best records, re-elects each route, publishes one batch per route | Extends (C-1 option A): a route with no survivor is no longer published one by one; one peer-scoped event covers them |
| Best-change event | `internal/core/bgp/ribevents` `BestChangeBatch`, `BestChangeEntry`, handle `BestChange` | Per-family batch of add, update and withdraw entries; no entry names the source that contributed it | Extends (option A): add and update entries gain the contributing source |
| Frame bound | `ribevents.FrameEntriesMax` | Bounds entries per emitted frame of a split batch | Does not apply: framing a purge would publish a route's outcome after a later election of the same route, the hazard `emitPurgedWithdraws` documents, and the payload still grows with the table |

## Design documents

Derived by `./le spec design documents` from the subsystems below: 95 decision
rows on 22 pages. No row departs. Most pages are reached only because the peer
command plugin, the plugin infrastructure package or the core design page is
broad; their rows govern surfaces this design does not touch, and the verdict
says so.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/api/commands.md` | Design decisions | peer command plugin | "a command path names the subject and stops" | agrees | `peer-origin` is a field of the existing answer; no subcommand is added |
| `docs/architecture/api/commands.md` | Design decisions | peer command plugin | "it never changes what the command does" | agrees | No pipe operation changes; the field is chosen so it does not collide with the `origin` pipe |
| `docs/architecture/api/commands.md` | Design decisions | peer command plugin | "reserve storage for its restart marker before it is needed" | agrees | The graceful-restart marker is not touched |
| `docs/architecture/api/commands.md` | Design decisions | peer command plugin | "renders its scalar key-value block above" | agrees | The new field is a scalar key of the peer row and renders with the others; structured formats keep their shape |
| `docs/architecture/api/commands.md` | Design decisions | peer command plugin | "are declared command-owned pipe operations" | agrees | No view becomes a subcommand; `peer-origin` joins the plain row |
| `docs/architecture/api/commands.md` | Design decisions | peer command plugin | "MTU, MAC address, and interface/IP migration are declarative" | agrees | Interfaces are untouched; the BGP equivalent holds too: a configured peer changes only through the editor and `commit` |
| `docs/architecture/api/process-protocol.md` | Design decisions | plugin infrastructure, RIB plugin | "Every engine operation names the message it carries" | agrees | The lifecycle removal is an engine call, not a new engine operation; option A's event is declared by its sender |
| `docs/architecture/api/process-protocol.md` | Design decisions | plugin infrastructure, RIB plugin | "never drops events on queue overflow" | agrees | Option A replaces per-route events by one event that carries the same outcome; nothing is dropped on overflow |
| `docs/architecture/api/process-protocol.md` | Design decisions | plugin infrastructure | "is dropped when it fails, and ze starts without it" | agrees | Boot failure handling is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | plugin infrastructure | "so only migrated ExaBGP scripts may originate" | agrees | No grant changes |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure | "rather than placing a comment only above the line" | agrees | No implied display changes |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure, RIB plugin | "Everything on the bus is a participant named by its configuration path" | agrees | Option A's event is registered by bgp-rib as a message it sends, and each consumer registers receiving it |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure | "it never adds to them" | agrees | No destination list changes |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure | "limits who may address a participant" | agrees | No receive list changes |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure | "The bus enforces them when it receives the message" | agrees | Option A's event passes through the same allow-lists as best-change |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure | "compile into one filter per participant" | agrees | No participant filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure | "The bus does not arbitrate between participants" | agrees | No arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure | "One display shows every registered default beside what the operator wrote" | agrees | Option A's registration appears in that display like any other message |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | plugin infrastructure, RIB plugin | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No RIB switch is added to a peer; the delete refusal and the origin are not distribution settings |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | reactor | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | No dampening |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | reactor | "coalesces bursts behind a per-peer cooldown" | agrees | Re-advertisement is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | reactor | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Re-advertisement is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | reactor | "A peer's link scope is published by the watch fan-out" | agrees | Link scope is untouched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | reactor | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Route refusal accounting is untouched; a removed peer's records leave with it as today |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | peer command plugin | "BGP family selection uses" | agrees | No command token is added |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | peer command plugin | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | No configuration path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | plugin infrastructure | "An install of Ze that is not a package lives under /usr/local" | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | plugin infrastructure | "The launcher runs the latest installed version" | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | plugin infrastructure | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | plugin infrastructure | "Old versions are kept: installing a version removes no other" | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | plugin infrastructure | "The version commands take the spelling the CLI grammar requires" | agrees | No version command changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | plugin infrastructure | "There is no install.sh." | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | plugin infrastructure | "Ze does not require root to run." | agrees | No privilege changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | plugin infrastructure | "A first-release version directory holds ze alone" | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | plugin infrastructure | "On vendor Linux kernels, the generated ze.service unit" | agrees | The service unit is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | plugin infrastructure | "The short form at the edge of the tree is a screen display only" | agrees | Config printing is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | plugin infrastructure | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Config printing is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | plugin infrastructure | "is not shown in the view under that context's path" | agrees | Editor hints are untouched |
| `docs/architecture/config/syntax.md` | Design decisions | plugin infrastructure | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Deactivation keeps its rules; a deactivated peer is still pruned and removed, and its key stays unique |
| `docs/architecture/config/yang-config-design.md` | Design decisions | plugin infrastructure | "we should use/store the hash of the yang we pre-compiled" | agrees | Only two YANG descriptions change; the cache regenerates from the source as the row requires |
| `docs/architecture/config/yang-config-design.md` | Design decisions | plugin infrastructure | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | plugin infrastructure | "The interactive CLI and config editor follow shell key conventions" | agrees | Key handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane check changes |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "by one verdict that is the same at each" | agrees | No data-plane check changes |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Firewall untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Next-hop handling untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Next-hop handling untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "are BGP engine steps compiled into" | agrees | Filter chain untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "use standard last-write-wins folding" | agrees | Filter chain untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Filter chain untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Filter chain untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "is published through one queryable implied-filter seam" | agrees | No implied member is added |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "Ze always starts. The configuration of one service never makes" | agrees | The refusal is a runtime command answer; no start path changes |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "is superseded for the start" | agrees | No start path changes |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Boot policy untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "ze keeps only the management plane running" | agrees | Boot policy untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor | "reaches the peers without the reactor lock" | agrees | The created-only removal removes the peer through the existing locked removal, which replaces the published peer list under the same hold; the filter-definition subscriber is untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Peer configuration failures are untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor | "An accepted configuration commit retries every BGP neighbour" | agrees | A commit that declares a created peer takes it over as today; the refusal leaves configured peers to the commit path |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Firewall untouched |
| `docs/architecture/core-design.md` | Design decisions | reactor, plugin infrastructure | "Table-0 MPLS ingress pushes flow through" | agrees | MPLS untouched; option A's consumers do not include sysrib |
| `docs/architecture/exabgp-bridge.md` | Design decisions | peer command plugin | "answers a route refresh the way ExaBGP does" | agrees | Route refresh untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | peer command plugin | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The bridge's neighbor inspection keeps its format; `peer-origin` is an added key it does not read |
| `docs/architecture/exabgp-bridge.md` | Design decisions | plugin infrastructure | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The bridge sends no `delete bgp peer` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | RIB plugin | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Option A acts only on routes that entered the RIB |
| `docs/architecture/exabgp-bridge.md` | Design decisions | plugin infrastructure | "ExaBGP wrapper endpoints request" | agrees | UPDATE delivery format untouched |
| `docs/architecture/fleet-alarms.md` | Design decisions | plugin infrastructure | "After the configured offline grace period from declaration" | agrees | Fleet untouched |
| `docs/architecture/fleet-config.md` | Design decisions | plugin infrastructure | "installs it on the running listener at that reload" | agrees | Fleet untouched |
| `docs/architecture/fleet-config.md` | Design decisions | plugin infrastructure | "can commit the first or a later version of a declared device" | agrees | Fleet untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | plugin infrastructure | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Listeners untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | plugin infrastructure | "Independent certificate selection at startup and reload" | agrees | Listeners untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | plugin infrastructure | "A certificate that cannot be presented never stops ze from starting" | agrees | Listeners untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | plugin infrastructure | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | Listeners untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | plugin infrastructure | "starts each declared external program in query mode, never its run loop" | agrees | Declarations untouched; option A's new message is declared statically |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | RIB plugin | "The RIB owes no order between different prefixes it sends together" | agrees | Option A keeps the order of one prefix: a route's survivor Update precedes the purge, and a later state of a prefix is never sent before an earlier one (AC-15, AC-16) |
| `docs/architecture/route-selection.md` | Design decisions | RIB plugin | "resolves next hops against directly connected networks" | agrees | Next-hop resolution untouched |
| `docs/architecture/testing/interop.md` | Design decisions | reactor | "checks only the kernel capabilities it actually requires" | agrees | The new FRR scenario declares no kernel capability |
| `docs/architecture/testing/interop.md` | Design decisions | reactor | "End the historical 4.2 api-flow comparison" | agrees | Untouched |
| `docs/architecture/testing/interop.md` | Design decisions | reactor | "Repair the scoped VPN helper startup race" | agrees | Untouched |
| `docs/architecture/update-building.md` | Design decisions | reactor | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Untouched |
| `docs/architecture/update-building.md` | Design decisions | reactor | "A condition-flip rebuild of a direct row" | agrees | Untouched |
| `docs/architecture/web-interface.md` | Design decisions | plugin infrastructure | "No default: refuse to start Looking Glass" | agrees | Web untouched; `peer-origin` reaches the web through the command registry |
| `docs/architecture/web-interface.md` | Design decisions | plugin infrastructure | "Login form + session cookie" | agrees | Web untouched |
| `docs/architecture/web-interface.md` | Design decisions | plugin infrastructure | "Gate the JSON API under the same per-user authentication" | agrees | Web untouched |
| `docs/architecture/web-interface.md` | Design decisions | plugin infrastructure | "Enforce each authenticated user's RBAC profile" | agrees | The delete command keeps its authorization; the refusal happens after it |
| `docs/architecture/web-interface.md` | Design decisions | plugin infrastructure | "is sent to the login page and returned to the page it asked for" | agrees | Web untouched |
| `docs/architecture/web-interface.md` | Design decisions | plugin infrastructure | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Web untouched |
| `docs/architecture/web-interface.md` | Design decisions | plugin infrastructure | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Web untouched |
| `docs/architecture/web-interface.md` | Design decisions | plugin infrastructure | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Web untouched |
| `docs/features/interfaces.md` | Design decisions | plugin infrastructure | "claims every discovered device by default" | agrees | Interfaces untouched |
| `docs/features/interfaces.md` | Design decisions | plugin infrastructure | "takes only an explicit answer" | agrees | Interfaces untouched |
| `docs/features/interfaces.md` | Design decisions | plugin infrastructure | "MTU, MAC address, and interface/IP migration are declarative through configuration editing" | agrees | Interfaces untouched |
| `docs/guide/graceful-restart.md` | Design decisions | RIB plugin | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | GR configuration untouched; AC-14 relies on retention as it is |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Runtime: `delete bgp peer <selector>` and `create bgp peer <address> ...`, from any interface the command registry serves (CLI, SSH, REST, gRPC, MCP, a plugin over the dispatcher). Format: command tokens typed by `ze-peer-cmd.yang`.
- Configuration: `deactivate`, `activate`, `delete` or `set ... shutdown` on `bgp peer <name>` in the editor, then `commit`.
- Read: `show bgp peer [<selector>] [detail]`.

### Transformation Path
1. The dispatcher types the tokens and calls `handleBgpPeerDelete` (peer command plugin).
2. `ResolveSinglePeer` turns the selector into one address, refusing the wildcard and a multi-peer match.
3. NEW: the handler asks the lifecycle to remove a CREATED peer at that address. Under the reactor lock the reactor reads `createdPeers` and the peer's settings: a marked peer is removed exactly as today (adapter removal, running-configuration drop, Cease subcode 3, purge); an unmarked peer is refused with a typed reason, `configured` or `dynamic` with its group, and nothing changes.
4. The handler maps the typed refusal to an operator refusal naming the peer, why, and the config commands.
5. Read path: `peerSnapshots` fills each `PeerInfo` under the same read lock with its origin (`created` when the marks hold its address, `dynamic` when `IsDynamic`, `configured` otherwise); the summary and detail rows carry it as `peer-origin`.
6. (Option A) A removal's peer-down reaches `RIBManager.handleStructuredState`; the purge publishes the survivor Updates per route as today, the Loc-RIB removals as today, then one peer-purge event naming the source; every consumer drops the routes that name it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Command plugin ↔ reactor | `plugin.ReactorLifecycle` (the created-only removal) and the peer introspection (`PeerInfo`), through the coordinator. The peer command plugin never imports the reactor | No |
| Daemon ↔ API client | The `show bgp peer` answer shape and the delete refusal, on every interface | No |
| Ze ↔ BGP peer | Cease subcode 3 NOTIFICATION, then UPDATE withdrawals to other neighbours | No |
| (Option A) BGP RIB ↔ Loc-RIB consumers | The best-change batch and the new peer-purge event, as a pointer in process and JSON to an external subscriber | No |

### Changed-Wire Census

**Search evidence:** scope `internal/`, `pkg/`, `cmd/`, `test/`, `scripts/`, `docs/plugin-development/`; terms `delete bgp peer`, `peer-delete`, `.RemovePeer(`, `administrative-down`, `ribevents.BestChange`, `EventBestChange`, `best-change`, `EmitBestChange(`, and the route-change subscribers reached through `redistevents.Producers()`. Positive controls: the `administrative-down` key is written by the summary row builder and read by the column registry; the BMP subscription in `bmp_locrib.go` is found by `ribevents.BestChange`. `internal/exabgp` sends no `delete bgp peer`. The kernel and VPP FIBs read sysrib's own best-change (`internal/component/sysrib/events`), not this one. `.RemovePeer(` outside the reactor has two callers: the peer command handler and the coordinator, which only forwards.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `delete bgp peer` answer | writer | `internal/component/bgp/plugins/cmd/peer/peer.go` `handleBgpPeerDelete` | Answers done with "peer removed" for any peer | Change: refusal for configured and listen-range peers |
| `delete bgp peer` answer | reader | `internal/test/fixture/plugin_fixture_13_peer_lifecycle.go`, run by `test/plugin/api-peer-create-delete-rib.ci` | Deletes the configured `dest-peer` and asserts a reload and a fresh start bring it back | Convert: assert the refusal, the peer still Established with its routes, the file unchanged. Test-judge (R-1) |
| `delete bgp peer` answer | reader | `internal/test/fixture/plugin_fixture_01_api.go` `plugin01APIPeerRemove`, run by `test/plugin/api-peer-remove.ci` ("removes a config-defined peer") | `delete bgp peer 127.0.0.1` on a configured peer | Convert: the configured peer is refused; a created peer is removed. Test-judge (R-1) |
| `delete bgp peer` answer | reader | `internal/test/fixture/role_learned_cleared_fixture.go`, run by `test/plugin/role-learned-cleared-on-peer-delete.ci` and its `-forked` sibling | Deletes the configured `role-peer` to prove bgp-role forgets its learned role | Convert: remove the peer by a commit, which reaches the same removal path; the role assertion is unchanged. Test-judge (R-1) |
| `delete bgp peer` answer | reader | `internal/test/fixture/plugin_fixture_01_save.go` `plugin01SaveDeletesAPeer`, run by `test/plugin/api-peer-save.ci` | Deletes the configured 127.0.0.1 and asserts `update bgp config` writes the deletion | Convert: delete the peer the same fixture created and saved (still marked created until a reload), and assert the file loses it. Test-judge (R-1) |
| `delete bgp peer` answer | reader | `test/plugin/exabgp-script-send-narrowed.ci` | Lists `cli:delete bgp peer` in an allow list only; sends none | Preserve: authorisation of the command name is unchanged |
| `show bgp peer` answer | writer | `internal/component/bgp/reactor/reactor_api.go` `peerSnapshots` fills `PeerInfo`; the peer command plugin's summary and detail rows write each key | `PeerInfo` holds no origin today | Change: one added key, `peer-origin`; no existing key moves |
| `show bgp peer` answer | reader | The column registry (`registerColumns`, `registerAliases`), the table renderer, every command-registry interface (REST, gRPC, MCP, SSH, web), API clients outside the repository | Readers select keys by name | Preserve: an added key changes no existing key; the column order gains `peer-origin` after `peer-state` |
| BGP NOTIFICATION Cease subcode 3 | writer | `internal/component/bgp/reactor/peer.go` `Peer.stopWithCease`, chosen by `doRemovePeer` and the reconcile removal loop | Landed in `81d93cf30e` | Preserve; proven by the new interop scenario |
| BGP NOTIFICATION Cease subcode 3 | reader | FRR in `test/interop/scenarios/bgp-peer-deconfigure-cease-frr` (planned) | FRR records the received NOTIFICATION as the last reset reason; the implementation reads the exact function and strings in FRR's source at the lab version before writing the check (`ai/rules/interop-and-goal-validation.md`) | New proof |
| (Option A) bgp-rib best-change | writer | `internal/component/bgp/plugins/rib/rib_bestchange.go` `publishBestChangesWithIssues`, the replay emit, and the election that builds an add or update entry | No source on an entry today | Change: added fields `source-peer` and `source-owner` on add and update entries |
| (Option A) bgp-rib best-change | reader | `internal/component/bgp/plugins/bmp/bmp_locrib.go` `handleBestChange` | Stateless: encodes each entry as Route Monitoring | Change: keeps a per-route source table to expand a purge into per-prefix withdrawals (RFC 9069) |
| (Option A) bgp-rib best-change | reader | `internal/plugins/flowexport/enrichbgp.go` `applyBatch` | Prefix-keyed table | Change: stores the source with each prefix and drops by source on a purge |
| (Option A) bgp-rib best-change | reader | `internal/component/bgp/redistribute/producer.go` `EmitBestChange`, read in turn by the orchestrator `internal/plugins/redistribute` through `redistevents.Producers()` | Converts per route; carries no peer | Change: expands the purge into route-change withdrawals from a source index it keeps, so the redistribution consumers and their contract are unchanged (A-3) |
| (Option A) bgp-rib best-change | reader | `internal/component/bgp/reactor/source_policy_reload.go` drain list | Names the event to drain it | Preserve: the peer-purge event joins the drain list |
| (Option A) bgp-rib best-change | reader | External plugins subscribed to (bgp-rib, best-change); `test/plugin/bmp-locrib.ci` and the `.ci` files that name `best-change` | JSON through `BestChangeBatch.MarshalJSON` | Change on purpose with the page; the conformance mock gains the purge case |
| (Option A) bgp-rib peer-purge | writer | `internal/component/bgp/plugins/rib` purge path | New | New: emitted once per departed source after its per-route events |
| (Option A) bgp-rib peer-purge | reader | The BMP, flow export and redistribution consumers above, the reactor drain list, and external subscribers | New | New subscription in each |

### Integration Points
- `plugin.ReactorLifecycle` (`internal/component/plugin`) - the removal the delete command reaches becomes the created-only removal, with typed refusals the handler maps to operator text.
- `plugin.PeerInfo` (`internal/component/plugin/types_bgp.go`) - gains the origin, typed with three named values and a string form.
- (Option A) `internal/core/bgp/ribevents` - the source fields and the peer-purge event register here, beside `BestChange`, so the consumer side stays compiled when BGP is compiled out.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The command plugin reaches the reactor through the lifecycle and introspection interfaces only |
| No unintended coupling (components stay isolated) | Yes | No new import between components; the origin crosses as a value in `PeerInfo` |
| No duplicated functionality (extends existing, does not recreate) | Yes | `createdPeers` and `IsDynamic` are the only origin record; the removal path is the one deactivate uses |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Not a wire path; option A adds two scalar fields per entry and one event per departed source |
| Registration over hardcoding, outbound | Yes | The column registers through `command.RegisterColumns`; the option A event registers through `events.Register` |
| Registration over hardcoding, inbound | Yes | Searched: the column order and label maps in the peer command plugin (extended by registration), the event drain list in `source_policy_reload.go` (built from the registered handles) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `createdPeers` holds exactly the runtime-created peers no configuration has taken over, at the moment the delete is decided | `AddDynamicPeerWithGrant` marks under the lock that publishes the peer; `SetConfigTree` and the adapter removal drop the mark under the same lock | A taken-over peer could be deleted, or a created one refused | Unit tests: refused for a configured, a taken-over and a listen-range peer; accepted for a created one | unvalidated |
| A-2 | The BMP plugin holds no per-route Loc-RIB table | `handleBestChange` read: it encodes each entry and keeps nothing keyed by prefix | Option A costs BMP less than stated | Read at HEAD; re-read at implementation | validated by reading |
| A-3 | The redistribution orchestrator and its consumers key routes by protocol and prefix and hold no BGP source | `convertBestChange` copies no peer; the orchestrator subscribes through `redistevents.Producers()` | The purge could be carried as an event instead of expanded | Read each consumer of the BGP route-change at implementation and add a census row per reader | unvalidated |
| A-4 | The source identity a purge names is unique to the session that contributed the routes | `PeerInfo.PeerOwner` is "the immutable engine Peer incarnation", so a replacement session of the same Peer shares the owner; `purgeBestPrevForPeer` admits that a replacement can publish during the scan | A consumer applying the purge would drop a route a replacement session already re-added | Broken as stated: option A's source must name the session (owner and connection identifier), or the RIB must hold the replacement's publications until the purge is out. The option A design decides which, and AC-16 proves it (R-3) | broken |
| A-5 | A created peer `update bgp config` wrote to the file stays marked until the next commit or reload | `SetConfigTree` is the only place a declaring tree drops the mark | `peer-origin` could read `configured` earlier, which is harmless | Unit test on the origin after save, then after reload | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Converting the four functional tests that delete a configured peer lowers what they prove | The weakening gate refuses the edit | Each conversion keeps the property its test exists for (route withdrawal, role release, save of a deletion) on a path the owner kept, and adds the refusal assertion; `ze-test-judge` judges each against the owner decision recorded above |
| R-2 | The check and the removal race a commit that takes the peer over | A configured peer deleted between the mark check and the removal | The decision and the removal run under one hold of the reactor lock; no check in the handler |
| R-3 | (Option A) A consumer applies a purge after a replacement session re-added a route under the same source | A flapping peer loses routes at a consumer | The source names the session (A-4); ordering test with a reconnect between purge and publication (AC-16) |
| R-4 | (Option A) A third-party plugin subscribed to best-change and not to peer-purge keeps a removed peer's routes | Stale routes in an external consumer | Page edit, conformance mock case, release note |
| R-5 | The refusal is read as a failure by scripts that relied on deleting configured peers | A script error after upgrade | The message gives the exact config commands; Ze is pre-release, and the owner ruled the behaviour |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A created peer refused by `delete bgp peer`, or a configured peer still removable at runtime; with option A, routes left at a consumer after their peer left |
| How is it reverted? | Single commit revert for the refusal and the field; option A reverts with its consumers in one commit |
| Who else touches this path? | `create bgp peer` grants and the dissemination owners (`reconcileRunningDisseminationOwners`), reload compensation (`RestoreCreatedPeers`), bgp-role, the save command |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `delete bgp peer <configured peer>` over the plugin dispatcher | → | the created-only removal refusing a configured peer | `test/plugin/api-peer-delete-refuses-configured.ci` |
| `delete bgp peer <created peer>` | → | the created-only removal removing it | `test/plugin/api-peer-create-delete-rib.ci` (converted) |
| `show bgp peer` | → | `peerSnapshots` origin and the `peer-origin` row key | `test/plugin/api-peer-origin.ci` |
| `deactivate bgp peer <name>` and `commit` | → | `PruneInactive`, the removal path, the RIB purge | `test/plugin/peer-deactivate-purges-rib.ci` |
| (Option A) peer removal with an external best-change subscriber | → | the peer-purge emission | `test/plugin/peer-purge-one-event-forked.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An operator deactivates a configured, Established peer that announced routes, and commits | The neighbour receives a Cease NOTIFICATION with subcode 3; `show bgp peer` lists the other peers and not this one; the Adj-RIB-In and the RIB answer every route the other peers contributed and none from this peer | A shared prefix stays, passed to the surviving path in one Update: another peer still holds it |
| AC-2 | The operator activates the same peer and commits | A new session reaches Established under the configured name, address and AS, and the routes it announces are in the RIB again | Path Identifiers are assigned anew: removal releases them by design, and the owner kept deactivate equal to removal |
| AC-3 | A configured peer is removed from the configuration, or a created peer is deleted, while Established with an FRR neighbour | FRR records a received Cease, Peer De-configured, as the session's last reset reason, and a third daemon that learned the peer's routes through Ze loses exactly those prefixes | A peer restarted by a settings change receives subcode 6 instead: a different decision, unchanged |
| AC-4 | `set bgp peer <name> shutdown` and commit on an Established peer | The peer stays in `show bgp peer` with its name, address and AS, `administrative-down` reads true, and the neighbour receives Cease subcode 2 | The hold is released only by removing the container or `request peer <selector> enable`, as today |
| AC-5 | `delete bgp peer <selector>` names a configured peer | Refused. The message names the peer, says it is in the configuration, and gives `delete bgp peer <name>` then `commit` in the config editor to remove it, and `set bgp peer <name> shutdown` then `commit` to hold it down. The peer stays Established with the same uptime, its routes stay in the RIB, and the running configuration and the file are unchanged | A created peer is still deleted by the same command: it has no config node to edit |
| AC-6 | `delete bgp peer <selector>` names a listen-range peer | Refused. The message names the peer and its group and says the group's ranges decide its presence; the session stays up | None: a listen-range peer leaves when its group or range changes in the configuration |
| AC-7 | `delete bgp peer` on a created peer holding routes | The session drops with Cease subcode 3, the RIBs hold the other peers' routes and none of its own, a configured neighbour receives the withdrawal, and `show bgp peer` no longer lists it | None for its own routes: the peer is gone |
| AC-8 | `create bgp peer <address>` where a configured or created peer already has that address or derived name | Refused with what is wrong, why, and the command to use instead (`show bgp peer <address>` to see it, the config editor to change a configured one); the existing peer and its session are unchanged | A new address is still created |
| AC-9 | `show bgp peer`, summary and detail, on every interface the command registry serves | Each peer carries `peer-origin`: `configured`, `created` or `dynamic`, and the value is the same while the session is down and after it comes back | A created peer saved by `update bgp config` reads `created` until the next commit or reload hands it to the configuration (A-5) |
| AC-10 | A created peer exists; an unrelated commit, then a reload | The peer keeps its session, its routes and `peer-origin created` on both paths | A commit that declares the same address or name takes it over: `peer-origin` reads `configured`, and a later commit that drops it removes it with Cease subcode 3 |
| AC-11 | `request peer <selector> pause`, then `resume` | The session stays Established throughout, the routes stay in the RIB, reading stops and resumes | The administrative hold is reachable only as `shutdown` or `disable` |
| AC-12 | (Option A of C-1) A peer that is the only source of N routes is removed, with N = 10 and N = 100000; an external best-change subscriber records what it receives | For those routes it receives one `peer-purge` naming the source and no per-route withdrawal; the number and total size of the events it receives for them is the same for both N | Wire withdrawals to BGP neighbours stay per prefix (AC-1), and a route with a surviving path still gets its own Update: its content differs per route |
| AC-13 | (Option A) A consumer receives a `peer-purge` for a source none of its routes name | It keeps every route it held and reports no error | All routes: none names the source |
| AC-14 | (Option A) A peer under Graceful Restart retention goes down | No `peer-purge` is emitted; the retained routes stay in every consumer under the Graceful Restart rules | The stale routes, until the restart timer or End-of-RIB ends them on their existing path |
| AC-15 | (Option A) Two peers announce one shared prefix and each a prefix of its own; the best one is removed | Every consumer ends holding the shared prefix with the survivor as source, and the survivor's own prefix, and has dropped the departed peer's own prefix | The shared prefix: the survivor holds it |
| AC-16 | (Option A) The departed peer's session is replaced by a new session of the same peer before the purge is published | Every consumer ends holding the routes the new session announced | The new session's routes: they were announced after the departure |

The original ACs map as follows: old 1 is AC-1 reversed by the owner, old 2 is
AC-2, old 3 and 4 are AC-3, old 5, 6, 10 and 11 are covered by AC-1, AC-7 and
the existing `.ci`, old 7 to 9 are AC-12 to AC-14, old 12 is AC-7, old 13 is
AC-9, old 14 is AC-5 and AC-6, old 15 is AC-10, old 16 is AC-11, old 17 is
AC-15.

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Deactivates a peer and commits | editor → PruneInactive → diff → removal → Cease 3 → peer down → RIB purge → withdrawals | `peer-deactivate-purges-rib.ci`, `bgp-peer-deconfigure-cease-frr` |
| 2 | Tries `delete bgp peer` on a configured peer | dispatcher → handler → created-only removal → refusal | `api-peer-delete-refuses-configured.ci` |
| 3 | Reads which peers are created | `show bgp peer` → `peerSnapshots` → `peer-origin` | `api-peer-origin.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRemoveCreatedPeerRefusesConfigured` (reactor) | A configured peer and a taken-over created peer are refused with the configured reason and stay running (AC-5, A-1) | to write |
| `TestRemoveCreatedPeerRefusesDynamic` (reactor) | A listen-range peer is refused with its group (AC-6) | to write |
| `TestRemoveCreatedPeerRemovesCreated` (reactor) | A created peer is removed with its mark and running entry (AC-7) | to write |
| `TestDeleteAnswersOperatorRefusal` (peer command plugin, mock reactor) | The typed refusals become a problem, why and fix answer naming both config commands (AC-5, AC-6) | to write |
| `TestCreateExistingPeerRefusal` (peer command plugin) | A create on an existing address or name answers what, why and fix (AC-8) | to write |
| `TestPeerOriginInSnapshot` (reactor) | `configured`, `created`, `dynamic`, and `configured` after a takeover (AC-9, AC-10, A-5) | to write |
| `TestPeerOriginColumn` (peer command plugin) | `peer-origin` is in the summary and detail rows and in the column order (AC-9) | to write |
| (Option A) `TestPurgeEmitsOnePeerPurgeForUnheldRoutes` (rib) | One purge for routes with no survivor, no per-route withdraw for them (AC-12) | to write |
| (Option A) `TestPurgePublishesSurvivorUpdatesBeforeThePurge` (rib) | Survivor Updates precede the purge (AC-15) | to write |
| (Option A) `TestRetainedPeerEmitsNoPeerPurge` (rib) | GR retention suppresses the purge (AC-14) | to write |
| (Option A) `TestBestChangeEntryNamesItsSource` (rib) | Add and update entries carry the source; withdraws do not (contract) | to write |
| (Option A) `TestPeerPurgeAfterReplacementKeepsNewRoutes` (rib) | A replacement session's routes survive the purge of its predecessor (AC-16) | to write |
| (Option A) `TestPeerPurgeForUnknownSourceKeepsRoutes`, `TestPeerPurgeKeepsOtherSourcesRoutes` in flow export, BMP and redistribution | AC-13, AC-15 per consumer | to write |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | The change adds no numeric input | N/A | N/A | N/A |

### Functional Tests

The converted tests change their fixtures under `internal/test/fixture`
(`plugin_fixture_13_peer_lifecycle.go`, `plugin_fixture_01_api.go`,
`role_learned_cleared_fixture.go`, `plugin_fixture_01_save.go`), and the new
ones add fixtures there through `/ze-test`.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `peer-deactivate-purges-rib` | `test/plugin/` | Deactivate a configured peer, read the Adj-RIB-In and the RIB, activate it, read them again (AC-1, AC-2) | to write |
| `peer-shutdown-holds-down` | `test/plugin/` | `shutdown` keeps the peer listed with `administrative-down` true and the neighbour gets subcode 2 (AC-4); search first for an existing `.ci` that already asserts it and extend that instead | to write |
| `api-peer-delete-refuses-configured` | `test/plugin/` | Delete refused on a configured and on a listen-range peer, peer still Established, file unchanged (AC-5, AC-6) | to write |
| `api-peer-create-delete-rib` | `test/plugin/` | Converted: the last steps assert the refusal instead of the removal (AC-5, AC-7) | to convert, test-judge |
| `api-peer-remove` | `test/plugin/` | Converted: removal of a created peer, refusal of a configured one | to convert, test-judge |
| `role-learned-cleared-on-peer-delete` and `-forked` | `test/plugin/` | Converted: the peer leaves by a commit; the role assertion stays | to convert, test-judge |
| `api-peer-save` | `test/plugin/` | Converted: the deleted-and-saved peer is a created one | to convert, test-judge |
| `api-peer-origin` | `test/plugin/` | `peer-origin` for a configured, a created and a taken-over peer, across a commit and a reload (AC-9, AC-10) | to write |
| `peer-flow-control-pause-keeps-the-session` | `test/plugin/` | pause and resume keep the session and the routes (AC-11) | to write |
| (Option A) `peer-purge-one-event` and `peer-purge-one-event-forked` | `test/plugin/` | An external subscriber sees one purge for a single-homed peer at two table sizes, and the survivor case (AC-12, AC-13, AC-15) | to write |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-peer-deconfigure-cease-frr` | `test/interop/scenarios/` | FRR | Ze removes, then deactivates, an Established FRR neighbour; FRR records a received Cease, Peer De-configured, and a third FRR that learned the routes through Ze loses exactly those prefixes (AC-1, AC-3). Red proof: revert the Cease in `stopWithCease`, rebuild the image, and FRR reports a reset connection | to write |

## Subsystems changed
- `internal/component/bgp/plugins/cmd/peer` - the delete refusal and its operator text, the create collision text, the `peer-origin` row key and column, the YANG descriptions of `delete bgp peer` and `create bgp peer`
- `internal/component/bgp/reactor` - the created-only removal decided under the reactor lock, the origin in each `PeerInfo` snapshot
- `internal/component/plugin` - `PeerInfo` gains the origin; the lifecycle removal the command reaches becomes the created-only removal
- `internal/component/bgp/plugins/rib` - (option A) the purge publication and the source on each add and update entry
- `internal/core/bgp/ribevents` - (option A) the source fields and the `peer-purge` event
- `internal/component/bgp/plugins/bmp` - (option A) expands a purge into per-prefix Loc-RIB withdrawals
- `internal/plugins/flowexport` - (option A) drops a purged source's prefixes
- `internal/component/bgp/redistribute` - (option A) expands a purge into route-change withdrawals

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new node; only the descriptions of the two command nodes change |
| YANG validation constraints | N-A | No new leaf |
| YANG custom validators | N-A | No new leaf |
| CLI commands/flags | No | Same commands; changed answers |
| CLI grammar (keyword before value) | N-A | No grammar change |
| Editor autocomplete | N-A | No new value |
| Functional test for new RPC/API | Yes | The `.ci` files in the Functional Tests table |
| Pipe completeness | Yes | `peer-origin` is a row field, so every pipe sees it; the key avoids the name of the `origin` pipe |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | No runtime dependency |
| Doctor code per problem class | N-A | The refusal is a command answer with its fix; no log line or report-bus event is added. Option A adds none either: a failed emit already reports through `reportEventNotEmitted` |
| Prometheus counters/metrics | No | None added |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The BGP peer lifecycle feature file under `features/` (found with `./le feature report`): created peers are deleted at runtime, configured ones in the editor |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (`delete bgp peer` serves created peers; `peer-origin`) |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (the delete refusal and the answer shape) |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/config-deactivate.md` (fixed with this design) |
| 7 | Wire format changed? | No | Cease subcode 3 already sent |
| 8 | Plugin SDK/protocol changed? | Yes, option A | `docs/architecture/api/process-protocol.md`, `docs/architecture/api/json-format.md`, `docs/plugin-development/` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4486.md` subcode 3 row gains the interop evidence |
| 10 | Test infrastructure changed? | No | Fixtures only |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/behavior/peer-lifecycle.md` (delete reach); option A `docs/architecture/plugin/rib-storage-design.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes, option A | The new `peer-purge` event type in `docs/plugin-overview.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Derived at implementation | `./le spec citation anchors spec plan/release/fixes/spec-peer-deactivate-and-bulk-route-purge.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every page that shows `delete bgp peer` on a configured peer is converted |

## Design presentation

### What changes

`delete bgp peer` stops removing configured and listen-range peers: it answers
with the config commands that do, and touches nothing. `show bgp peer` says
where each peer came from: the configuration, `create bgp peer`, or a
listen-range group. The deactivate guide stops promising a state that does not
exist and points to `shutdown` for a peer that must stay visible. Deactivation
gains a functional test over the RIBs and an interop scenario proving the
neighbour receives Peer De-configured. Under option A of C-1, a departing
peer's routes that no other peer holds reach the consumers in one event instead
of one per route.

### Before and after

1. `delete bgp peer edge1`, where `edge1` is in the configuration.
   Before: "peer removed"; the file still holds `edge1`, the next reload brings
   it back, and `update bgp config` would erase it from the file.
   After: refused: "edge1 is in the configuration, so a runtime delete would
   leave the file and the daemon disagreeing. Remove it with `delete bgp peer
   edge1` then `commit` in the config editor, or hold it down with `set bgp
   peer edge1 shutdown` then `commit`." The session stays up.
2. `show bgp peer` with `peer-192.0.2.9` built by `create bgp peer`.
   Before: nothing tells it from a configured peer.
   After: its row reads `peer-origin created`; `edge1` reads `configured`; a
   peer accepted from a listen range reads `dynamic`.
3. The deactivate guide.
   Before: "BGP peer in `Idle (Admin)` for example", and an `enabled` /
   `admin-state` leaf.
   After: `set bgp peer <name> shutdown`, shown in `show bgp peer` with
   `administrative-down` true.
4. (Option A) Removing a single-homed customer that announced 800000 prefixes.
   Before: 800000 best-change events to each subscriber.
   After: one `peer-purge` event.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Route `delete bgp peer` on a configured peer to deactivate | The owner ruled against it: a runtime command that edits the configuration behind the operator is a second way to change the file |
| A BGP-only administrative state for a deactivated peer | The owner ruled against it; `shutdown` is that state |
| Check the origin in the handler, then call the existing removal | A commit can take the peer over between the check and the removal (R-2); the decision belongs under the reactor lock |
| Keep the unconditional removal on the lifecycle beside the created-only one | Nothing else reaches it through the lifecycle (the coordinator only forwards), and two removals with different reach is layering |
| Name the field `origin` | It collides with the `origin` pipe that acts on address fields of a row, and reads as the BGP ORIGIN attribute in a BGP table |
| Frame the purge (bounded entries per event) | A framed outcome can be published after a later election of the same route, and the payload still grows with the table |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Where the bulk purge is built. It can cover only routes no other peer holds; it adds the source to every best-change add and update entry and a new event every subscriber must handle; BMP must keep a per-route table to expand it for the collector; and the source must name the session, not only the Peer, or a reconnecting peer loses routes at consumers (A-4). No existing spec in `plan/` can take it: the specs that touch the best-change event change other properties of it | (a) recommended: split it into its own spec, carrying AC-12 to AC-16, the option A tests, the option A census rows and the last five subsystems, and close this one on the defects. The purge works correctly today; what is missing is a saving, and a release fix covers what does not work as advertised. Operator example: nothing changes until the split spec lands. (b) build it here as designed above; this fix spec then changes the RIB plugin, the event contract, BMP, flow export and redistribution, and waits on that work to close. Operator example: a plugin subscribed to best-change must also subscribe to `peer-purge`, or it keeps a removed peer's routes | |

## Implementation Steps

1. **Phase: Wiring** - the created-only removal on the lifecycle with its typed refusals, the origin on `PeerInfo`, and the handler mapping, each with a failing unit test (`TestRemoveCreatedPeerRefusesConfigured`, `TestPeerOriginInSnapshot`). Verify: the refusal test is red before the reactor change, green after.
2. **Phase: Refusal and messages** - the delete refusal text, the create collision text, the YANG descriptions; `TestDeleteAnswersOperatorRefusal`, `TestCreateExistingPeerRefusal`.
3. **Phase: Origin field** - the row key, the column order and label; `TestPeerOriginColumn`, `api-peer-origin.ci`.
4. **Phase: Test conversions** - the four `.ci` files and their fixtures in the census, each through `/ze-test` and `ze-test-judge` before the edit lands.
5. **Phase: Proofs** - `peer-deactivate-purges-rib.ci`, `peer-shutdown-holds-down.ci`, `peer-flow-control-pause-keeps-the-session.ci`, and the interop scenario with its red proof.
6. **Phase: Pages** - `command-reference.md`, `commands.md`, `peer-lifecycle.md`, `rfc4486.md`, the feature file.
7. **Phase (option A only)** - the ribevents contract, the RIB emission, then each consumer, then the plugin protocol pages and the conformance mock.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation and a test |
| Correctness | The refusal is decided under the reactor lock; a created peer taken over by a commit is refused |
| Naming | `peer-origin` kebab-case; values `configured`, `created`, `dynamic` |
| Data flow | The command plugin reaches the reactor only through the lifecycle and introspection interfaces |
| Rule: user-facing errors | The refusal names the problem, why, and both exact config commands |
| Rule: testing | Each converted `.ci` carries its judge approval line |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Delete refusal | `api-peer-delete-refuses-configured.ci` |
| Origin field | `api-peer-origin.ci` |
| Deactivate purge proof | `peer-deactivate-purges-rib.ci` |
| Cease subcode 3 interop proof | `./le test integration interop bgp-peer-deconfigure-cease-frr` with its recorded red |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | The delete refusal reveals nothing beyond the peer's name and kind, which `show bgp peer` already reveals to the same caller |
| Input validation | The selector still resolves to exactly one peer before any decision |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The adapter removal the command reaches drops the peer from the running configuration, so `delete bgp peer` followed by `update bgp config` was, until this spec, a way to delete a configured peer from the file. `api-peer-save.ci` asserted it. The owner's ruling removes that route; the config editor is the one way to change the file.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/comment-describes-superseded-behaviour.md` | 2026-09-06 | `peer-lifecycle.md`, `cleanup()` step 3: both halves landed (`81d93cf30e` sends the Cease; the page no longer claims one in `cleanup()`), resolved at closure |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The created-only removal is decided in the reactor | A handler-side check | One lock hold covers the decision and the removal (R-2) |
| `peer-origin` with three values | A boolean `created` | The listen-range peer is a third kind the refusal must name |

## Known Limitations

- None decided. C-1 decides where the bulk purge lives; if split, `Work Not Done` names the new spec by path.

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code.
The removal path already quotes RFC 4486 Section 4 for subcode 3.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] A `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/session/review.go`
- [ ] **Commit A:** code + tests + docs + spec
- [ ] **Commit B:** remove the spec only
