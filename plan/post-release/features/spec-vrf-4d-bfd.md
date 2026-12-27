# Spec: vrf-4d-bfd -- BFD sessions that run in the network instance of their client

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bfd-vrrp |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`). This is child 4d of Phase 4: BGP (4e-2) and OSPF (4f) in an instance need the BFD sessions that it builds. |
| RFC gaps | RFC5880-6.8.1-13 |
| Depends | spec-vrf-4a-instance-base-and-static, `spec-yang-feature-opt-in-missing-build-refusal` (closed 2026-12-27) |
| Phase | 4d |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 4d of `plan/post-release/features/spec-vrf-4-protocols-and-services.md`, called "the parent" below. The parent holds the contracts (K-n), the choices (C-n) and the criteria (AC-n) of the phase. Where this spec cites one of them, it says "parent".

A network instance is a VRF. Today BFD can run a session in an instance only when the operator writes that session by hand, with the word `vrf`. A static route in an instance cannot use BFD at all: 4a refuses it there (4a, D-1). This child does three things:

1. **One word.** The configuration word `vrf` of a BFD session becomes `network-instance`, in the configuration, the JSON, the sort order, the metric label, the help, the documents and the tests. This is parent choice C-3 at its recommended option. It is not a ruling of Thomas: he has not answered yet, and it is C-1 below. Ze is not released, so the old word goes and gets no alias.
2. **A session runs in the instance of its client.** This child builds the mechanism, and the static next hop uses it. The refusal of D-1 ends. BGP follows in 4e-2 and OSPF in 4f.
3. **A client keeps its session when the VRF device is made again.** Linux gives such a device another index, and the sockets on the old one receive nothing. Today BFD then closes the subscription of each client. After this child, the client does nothing, and nobody commits.

A session that lives through such a gap needs two things that Ze does not have. It must forget the last sequence number of a silent peer (RFC5880-6.8.1-13, a known gap), or an authenticated session stays Down for ever. And BFD must learn that a device was deleted, not only that one was made. Both are part of this child.

**Order of the work.** `spec-yang-feature-opt-in-missing-build-refusal` (closed 2026-12-27) gives static routes the form `bfd { profile <name>; }` in place of `bfd-profile <name>`, by the decision of 2026-11-24. It owned that conversion across the repository as release work and has now landed ahead of this post-release child. This spec shows the new form.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/bfd.md` - the engine, its loops, the session key and the follower of VRF devices
  → Decision: the engine has one `Loop` for each instance and hop mode, and one goroutine owns all sessions of a loop.
  → Constraint: the express loop allocates nothing for a packet, and it never waits for the daemon.
- [ ] `docs/architecture/static-routes.md` - what BFD does to a next hop
  → Constraint: BFD changes the members of a group. A route is withdrawn only when each next hop is down.
- [ ] `docs/architecture/config/apply-ordering.md` - the order inside one commit
  → Constraint: a section that declares no operation applies after the last addressing operation, and a routing owner after that.
- [ ] `docs/architecture/decisions/001-pull-model-metrics.md` - how a metric gets its value
  → Constraint: a metric is pushed by the code that owns the state. Nothing runs at a scrape.
- [ ] `docs/architecture/api/json-format.md` - the keys of the JSON
  → Constraint: a key is in kebab-case, and only a listed abbreviation is a short word.
- [ ] `spec-vrf-4a-instance-base-and-static` (closed) - D-1, D-8, and the route of an instance
  → Decision: 4a refuses BFD on a route only until 4d. D-8 gave the follower a clock, so it works without an event bus.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc5880.md` - the base protocol
  → Constraint: a discriminator is unique among all BFD sessions of the system (RFC5880-6.3-1). Today each loop counts from 1 on its own.
  → Constraint: `bfd.AuthSeqKnown` goes back to zero after a silence of twice the Detection Time (RFC5880-6.8.1-13). Today nothing clears it.
  → Constraint: the state of a session stays for at least one Detection Time after the last received packet (RFC5880-6.8.1-14). Today a new VRF device ends it at once.
- [ ] `standards/rfc/short/rfc5881.md` - single-hop sessions
  → Constraint: a first packet belongs to the session of the remote system and the interface (RFC5881-3-2). The socket of the instance keeps the packets of two instances apart.
- [ ] `standards/rfc/short/rfc5882.md` - what a client does with a session
  → Constraint: a neighbor that can do BFD and has no session in Up state gets no static route (RFC5882-5-1). So an absent device holds the next hop down.
- [ ] `standards/rfc/short/rfc5883.md` - multi-hop sessions
  → Constraint: a session is found by its two addresses in one VRF.

**Key insights:** (minimal context to resume after compaction)
- `api.SessionRequest` already has a field for the instance, and `pluginService.EnsureSession` already opens the loop of that instance. No client sets the field.
- Two loops never share a session, because the key of a loop holds the instance. The parent says that a multi-hop BGP client shares a pinned session of any instance today. The code does not do that. Only a sentence of the page reads that way.
- BFD in a process of its own follows a device since 4a, on its clock.
- The simplest way to give a client its session back is never to take it away: keep the loop, and replace its sockets.
- The interface monitor publishes a deleted link as `down`, with the name of the link. No event `deleted` exists.

## Current Behavior (MANDATORY)

All of these files are equal to HEAD: `git status` shows no edit of another session in `internal/component/bfd`, `internal/plugins/static`, `internal/core/vrffollow`, `internal/plugins/iface/netlink` or `internal/component/config/transaction`. Edits that are not committed exist in `internal/plugins/ospf` (its BFD client and its doctor checks) and in `internal/component/bgp/reactor`. This child changes neither.

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/component/bfd/bfd.go` - `loopFor` opens one loop for each pair of instance and hop mode. When the device is absent it answers `errNoInstanceDevice`. `applyPinned` turns that error into a wait for a configured session. `pluginService.EnsureSession` gives the same error to a client, with no wait. `SessionDetail` walks a map of loops and answers the first session with the address.
- [ ] `internal/component/bfd/reopen.go` - `openOnDevice` compares the index of the device with the one the loop was opened on. For index 0, which means no device, it changes no open loop: `noteLostDevice` warns only for a session that is not open. For another index, `reopenLoop` stops the loop, which closes the subscription of each client, and opens a new loop for the configured sessions only. A loop that only clients used is gone, and nothing follows its device any more.
- [ ] `internal/component/bfd/problems.go` - the warning `doctor-bfd-instance-loop` counts configured sessions only (`hasClosedSession` reads the kept requests). Its subject starts with the word `vrf`.
- [ ] `internal/component/bfd/metrics.go` - `ze_bfd_sessions` has the labels `state`, `mode` and `vrf`. Only `refreshSessionsGauge` sets it, and only `pluginService.Snapshot` calls that, whose one production caller is `show bfd`. So the endpoint shows the sessions of the last time that somebody entered the command. A cell with no session any more also keeps its last value.
- [ ] `internal/component/bfd/engine/engine.go` - a loop gets one control transport and one echo transport when it is made. `allocateDiscriminatorLocked` checks the sessions of its own loop only, and each loop starts at 1. A released session keeps its number and its place until `removeEntryLocked`. `Stop` closes each subscriber channel.
- [ ] `internal/component/bfd/engine/loop.go` - the express loop reads the receive channels once, at its start. `sendLocked` signs a packet and advances and stores `bfd.XmitAuthSeq` before it gives the packet to the transport.
- [ ] `internal/component/bfd/auth/meticulous.go` - `SeqState.Check` drops a packet that is more than 3 x Detect Mult ahead of `bfd.RcvAuthSeq`. `Advance` sets `bfd.AuthSeqKnown`, and no function clears it.
- [ ] `internal/component/bfd/session/timers.go` - `CheckDetection` runs at each tick and clears `bfd.RemoteDiscr` after one Detection Time. `LastReceived` is the time of the last accepted packet.
- [ ] `internal/component/bfd/session/auth.go` - `Verify` gives the verifier the sequence state of the session.
- [ ] `internal/component/bfd/transport/socket.go` - `Transport` has four operations: start, stop, send and the receive channel.
- [ ] `internal/component/bfd/transport/dual.go` - `Dual` joins the packets of two sockets into one channel behind the same four operations.
- [ ] `internal/component/bfd/api/snapshot.go` - the row of `show bfd` has the JSON key `vrf`.
- [ ] `internal/component/bfd/cmd/bfd.go` - the columns, the two short views and the `limit address` filter of `show bfd`.
- [ ] `internal/component/bfd/register_interface_use.go` - reads the leaf `vrf` to judge an interface outside its instance.
- [ ] `internal/core/vrffollow/follower.go` - one worker reads the links once for a look, and calls each registration with the index of its device, 0 for none. With an event bus it looks only for a `created` event whose link has the type `vrf`, so a deletion starts no look. Without a bus it looks after 1 second, then after twice as long each time, up to 1 minute.
- [ ] `internal/plugins/iface/netlink/monitor_linux.go` - `handleLinkUpdate` publishes `created` for the first message about a link, and `up` or `down` for each message. For a deleted link it publishes `down`, with the name and the index: no event `deleted` exists.
- [ ] `internal/plugins/static/inject.go` - `setupBFDLocked` builds the request with the peer, the mode, the profile and the interface, and names no instance. When BFD refuses, it logs a line with no code and no fix, and the next hop stays active without BFD. A next hop starts active (`newNHState`), and leaves the route when the first state of the session, Down, is read. `endVanishedBFDSession` makes a next hop active and untracked when its subscription closes, and asks again only when the route changes.
- [ ] `internal/plugins/static/diff.go` - `routesEqual` does not compare the name of the instance.
- [ ] `internal/plugins/static/instance.go` - `refuseInstanceBFD` is the refusal of D-1.
- [ ] `internal/component/config/transaction/solver.go` - `providesAddressing` counts an operation that declares nothing as addressing. `place-interfaces` declares nothing. So the section of BFD applies after the device is made.

**Behavior to preserve:** (unless the user explicitly said to change it)
- A session with no instance in the configuration runs in `default`, with the same sockets, timers and packets as before.
- One list of profiles serves all instances, and a client names a profile only.
- `ze start` and a commit do not fail because a VRF device is absent. The session waits, and `doctor-bfd-instance-loop` says so.
- A stop of the BFD engine, at a disable or when the daemon stops, still closes each subscription. A static next hop is then active and untracked.
- A next hop with BFD can be in the route for a moment, until static reads the first state of its session. This is so in `default` today, and it is the same in an instance.
- `show bfd` with two sessions in `default` sorts and prints them as before, except for the new word.

**Behavior to change:** (only what the user asked for)
- The word, as item 1 of the Task says.
- A static next hop in an instance accepts `bfd { profile <name>; }`, and its session runs there.
- A new VRF device no longer ends a subscription.
- `show bfd | limit address <peer>` lists each session with that address, and not one of them.
- A session whose instance has no device is in `show bfd`, in state `down`. Today it is not listed.
- BFD learns that a VRF device was deleted, closes the sockets on it, and warns.
- `ze_bfd_sessions` is right at each scrape, with no command before it.
- A session forgets the last sequence number of its peer after a silence of twice the Detection Time, in every instance.
- Two sessions of one Ze never have the same local discriminator.
- C-2 (a): a socket of the default instance that is bound to an interface follows that interface too.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The instance in a request | `internal/component/bfd/api`, `SessionRequest`; `internal/component/bfd/bfd.go`, `pluginService.EnsureSession` | A client can name an instance, and gets the loop of it. No client does | Extends: the static next hop names its instance. No new entry point |
| The follower of VRF devices | `internal/core/vrffollow/follower.go`, `Follower` | Calls a registration with the index of its device, 0 for none. Only a `created` event of a link of type `vrf` starts a look | Extends: a `created` or a `down` event whose link has the name of a registration starts a look. The contract with a registration does not change, so each user of the follower learns of a deletion. The clock stays for a process with no bus |
| Opening a loop again | `internal/component/bfd/reopen.go`, `reopenLoop`, `restorePinned`, `awaitInstanceDevice` | Stops the loop, and asks again for the configured sessions, from requests it kept | Replaces: the loop stays, so no request has to be kept and no session restored |
| The transport of a loop | `internal/component/bfd/transport/socket.go`, `Transport`; `internal/component/bfd/transport/dual.go`, `Dual` | Four operations. `Dual` joins two sockets into one channel | Extends: a third implementation holds the sockets of the moment behind the same four operations, and can say that it has none. The engine sees one transport for its whole life |
| The replay window | `internal/component/bfd/auth/meticulous.go`, `SeqState`; `internal/component/bfd/session/timers.go`, `CheckDetection` | The window opens above the last number of the peer, and never closes again | Extends: the tick that already watches the silence of a peer also ends the window |
| Sharing of a session | `internal/component/bfd/engine/shared_session.go`, `sharesSession` | One session for one remote system, in one loop | Does not change. The key holds the instance |
| The commit check of a profile | `internal/component/bfd/api`, `CheckProfile`, `CheckOptIns`; `internal/plugins/static/register.go`, `checkBFDProfiles` | Refuses a client whose profile does not exist, or whose BFD is disabled. The message names the prefix and the next hop, and not the instance | Extends: the message names the instance of the route |
| The block `bfd` on a next hop | `internal/component/bfd/client/static/yang/ze-bfd-static-conf.yang` (`grouping static-bfd-config`, landed by `spec-yang-feature-opt-in-missing-build-refusal`) | Declares `bfd { profile <name>; }` on all three static next-hop paths (`static/table`, `routing/table/*/static`, `network/instance/*/static`), from a module of BFD | Extends: the declaration already covers the route list of an instance; Phase 5 lifts `refuseInstanceBFD` and threads the instance into `setupBFDLocked` |
| The check of an interface outside its instance | `internal/component/bfd/register_interface_use.go`; `internal/plugins/static/register_interface_use.go` | Refuses a session, or a next hop, on an interface of another instance | Does not change, except for the word |
| The refusal of an unknown word | the configuration parser | Names the word and lists the ones the block accepts | Used as it is for the old word |
| The report under `doctor-bfd-instance-loop` | `internal/component/bfd/problems.go` | One warning for each instance and hop mode | Extends: it also counts sessions of clients, because they wait in the same way |
| The hook of the engine for metrics | `internal/component/bfd/engine/engine.go`, `MetricsHook` | Tells the plugin of each change of state, with the mode and the instance | Extends: it also tells of a session that is made and one that is removed. The gauge then needs no snapshot |
| The need of a plugin for the instance list | `internal/plugins/static/register.go`, `registry.AddConfigNeed` | An instance in the configuration loads the plugin | Used as it is |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "the interface monitor publishes `created` for each new link and `down` for a link that is deleted or goes down." | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `5840137bfe`): worker watches both `created` and `down` by registered link name; page already updated |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "The same index changes nothing, so a link that goes down and still exists keeps its sockets." | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `5840137bfe`): same index keeps sockets, no device closes sockets and warns; page already updated |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "With no device, BFD closes the sockets and warns. With another index, it closes the sockets and opens new ones on the same loop." | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `5840137bfe`): loop stays and swaps `transport.Replaceable` sockets instead of stopping; page already updated |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "A session keeps its discriminator, its counters, its timers, its authentication sequence number and its clients." | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `7c17f17c4b` / `c4ea9e31a1`): static routes name their instance and default interface-bound loops follow their device; page already updated |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "A client is told that the session went Down and Up on the subscription it has, and does not ask again." | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `5840137bfe`): subscription stays open across VRF device recreation; page already updated |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "A loop can start before the VRF device exists, for a session of the configuration and for one of a protocol client. It has no socket then, and its sessions are in state Down." | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `5840137bfe`): session opens immediately in state Down with no socket and raises `doctor-bfd-instance-loop`; page already updated |
| `docs/architecture/bfd.md` | Session lookup | `internal/component/bfd` | "`(peer, network instance, mode, interface)`" | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `935e12f606`): `network-instance` replaces `vrf` (C-1); page already updated |
| `docs/architecture/bfd.md` | One session per neighbor, whatever asks for it | `internal/component/bfd` | "therefore shares the pinned `multi-hop-session` to the same peer in the same network instance, and a BGP peer with no" | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `5840137bfe`): session sharing is per network instance; page already updated |
| `docs/architecture/bfd.md` | One session per neighbor, whatever asks for it | `internal/component/bfd` | "from the VRF it names. `connectedLinks` resolves each link's VRF by walking" | agrees | A request of `red` gets a link of `red` only. The static request goes through the same function |
| `docs/architecture/bfd.md` | Discriminator allocation | `internal/component/bfd` | "Discriminators are 32-bit unsigned, must be unique among all BFD sessions on the system" | agrees | One allocator serves all loops (`engine.Discriminators`), making system-wide uniqueness true |
| `docs/architecture/bfd.md` | Express-loop runtime | `internal/component/bfd` | "mutation runs on one dedicated goroutine per `Loop` instance (typically one" | agrees | A replacement of sockets touches no session. The goroutine of the loop continues |
| `docs/architecture/bfd.md` | In-process client lookup (`api.GetService`) | `internal/component/bfd` | "This lookup is **in-process only**: `GetService` returns `nil` in a forked" | agrees | A static plugin in a process of its own gets no BFD in an instance, as in `default` |
| `docs/architecture/bfd.md` | Facts | parent C-3 | "FRR 10.7.1 names the VRF of a BFD session that the operator writes with the word `vrf` of its `peer` command." | agrees | The known cost of the new word: an operator who knows FRR has to learn it. Ze uses one word for an instance everywhere |
| `docs/architecture/bfd.md` | Facts | parent AC-18 | "FRR 10.7.1 has one list of BFD profiles for all VRFs, and finds a profile by its name." | agrees | Ze keeps one global list too |
| `docs/architecture/bfd.md` | Facts | parent AC-18 | "The BFD session that a BGP peer asks for gets the VRF of its BGP: FRR 10.7.1 takes it from the BGP instance of the peer, and BIRD 3.4.1 from the BGP protocol." | agrees | A static route follows the same rule: the client says nothing, and the session runs in its instance |
| `docs/architecture/static-routes.md` | A route of a network instance goes the same way, in its own table | `internal/plugins/static` | "A next hop with an enabled `bfd` container opens its single-hop BFD session in the route's own network instance" | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `7c17f17c4b`): D-1 refusal removed; page already updated |
| `docs/architecture/static-routes.md` | ECMP and BFD | `internal/plugins/static` | "A next hop is active only while both allow it" | agrees | A session that waits for its device is Down, so it does not allow the next hop |
| `docs/architecture/static-routes.md` | ECMP and BFD | `internal/plugins/static` | "then. When the BFD engine stops, every session's subscription closes: the next" | agrees | This stays for a stop of the engine. A new VRF device is no stop any more |
| `docs/architecture/static-routes.md` | `show rib static` is answered by the static plugin | `internal/plugins/static` | "renamed with its ID kept refreshes the name and reprograms nothing for routes without BFD, while a route with BFD returns false from `routesEqual` and reapplies so its BFD session moves to the new instance name." | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `7c17f17c4b`): `routesEqual` reapplies BFD routes on instance rename; page already updated |
| `docs/architecture/config/syntax.md` | network (network instances) | parent table, row 4d | "`single-hop-session` with `network-instance red`, or a static route of `red`, is refused on an" | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `935e12f606` + Commit A): `network-instance` replaces `vrf` and static BFD note updated; page already updated |
| `docs/architecture/config/syntax.md` | What a reader receives | parent table, row 4d | "`network-instance default` written or omitted is the same entry. The other key leaves stay" | departs | Approved departure (`1590f29577`, 2026-12-24; landed in `935e12f606`): `network-instance` replaces `vrf`; page already updated |
| `docs/architecture/api/json-format.md` | Field naming | parent table, row 4d | "`ttl`, `mtu`, `tcp`, `udp`, `bfd`, `rib`, `vrf`, `mpls`, `rpki`, `roa`, `vrp`," | agrees | The list does not change: `vrf` stays a permitted short word, because `SessionRoute` still has it (Known Limitations). BFD stops using it, for the rule of the same section that a key matches its YANG leaf |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Consequences | `internal/component/bfd` | "New Ze Prometheus metrics should follow the registry-backed push model unless this decision is explicitly reopened." | agrees | The gauge is pushed when a session is made, changes its state or is removed. Nothing runs at a scrape |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bfd` | "Every engine operation names the message it carries or `none` with a" | agrees | No engine operation is new. A client reaches BFD by a call in its own process |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bfd` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The delivery of the `created` and `down` events does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bfd` | "a plugin that only an optional dependency edge loads" | agrees | No dependency between plugins changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bfd` | "mints one internal, non-wire boolean grant" | agrees | It is about ExaBGP scripts |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/bfd` | "The token-position rule for operational commands stays unchanged." | agrees | `show bfd` and its pipes keep their words |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/bfd` | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | Both paths stay |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "or that reads only what the Linux kernel sees of the traffic, while" | agrees | A network instance is refused on VPP already (4a), so a session in one is too |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "by one verdict that is the same at each" | agrees | The profile of a route in an instance is judged by the check that serves start, commit, reload and `ze config validate` |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "BGP egress next-hop rewriting belongs exclusively in the export filter" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "are BGP engine steps compiled into `policychain.Chain` (parallel to" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "use standard last-write-wins folding" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "applies only to forwarded routes and preserves the originator-chosen" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "Every automatic filter-chain member Ze inserts" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "The configuration of one service never makes `ze start` exit or refuse" | agrees | An absent VRF device stops nothing: the sessions wait under a warning |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "is superseded for the start: ze starts, that feature stays off" | agrees | No rule about VPP changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Static routes are an essential service. No route is left out at the start: a next hop whose BFD session is Down is not used, which is the normal state of such a route |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "rows above stand with the earlier-configuration start path: a service" | agrees | The old word is refused by the parser, and the start path for a refused configuration does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "Each plugin registers its own implied entry in" | agrees | Superseded there. No plugin entry changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "ze keeps only the management plane running" | agrees | Superseded there. No plugin failure changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "Keep existing plugin failure handling." | agrees | It is kept. The apply order is the one of today (A-1) |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "reaches the peers without the reactor lock" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "The two reactor commands that write to a peer's session under the" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "is reported for the affected peers. Ze remains in service" | agrees | No BGP peer changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP peer changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "are leaf-lists, so the config editor adds, removes and places one" | agrees | No firewall leaf changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "Table-0 MPLS ingress pushes flow through" | agrees | No label route changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No profile changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "A BGP prefix-list entry may name an address group" | agrees | No prefix list changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "Ze accepts by default a second BGP session whose neighbor presents a" | agrees | No BGP session changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/static` | "Ze never starts with a policy route" | agrees | No policy route changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "The pipe wins: a command path names the subject and stops" | agrees | The narrowing to one peer stays a pipe |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "A pipe operation works on the answer of the command before it." | agrees | `limit address` narrows the rows of `show bfd` to all that match |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "a record holding scalar keys beside a nested list renders" | agrees | The renderers do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "and interface/IP migration are declarative through configuration" | agrees | No interface command is new |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "Each operational subject owns one rich, logically nested data tree." | agrees | `show bfd` keeps its rows and names the instance in each |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "are standard pipe commands across subjects" | agrees | `status` and `summary` of `show bfd` stay, with the new column |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "fits the terminal horizontally" | agrees | The renderers do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "Identity-keyed maps no longer exist in" | agrees | The answer is a list of rows, and each has its instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "Uniform route payload shape and pipe lookup" | agrees | No route row changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "keys declares one default selector" | agrees | The default selector of `show bfd` does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "When the one word typed after a command names a view that command" | agrees | The views keep their names |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "A word left over after a command's declared grammar" | agrees | The grammar does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "a word typed after the command is the value of that default key," | agrees | The key `address` keeps its type |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "the value is a registered BGP address-family name only" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "Before the first release Ze owes no backward compatibility to its own" | agrees | The old configuration word gets no alias either (C-1) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "whose name is the name of one of that command's child commands" | agrees | `show bfd` gets no child command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "A configured object whose name is the word of a child command" | agrees | `show bfd` gets no child command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "is an IP form and only an IP form, as on other routers" | agrees | An address of a peer keeps its form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "is pre-processing: it narrows the command's own data" | agrees | The service answers the matching sessions of each loop, so the narrowing stays in the command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "The BGP peers are their own subject, `show bgp peer`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "form: the session state name when the session is not established" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "Every operational JSON key and every displayed CLI table heading is" | agrees | `network-instance` is plain English in kebab-case (C-1) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "On `show bgp peer`, the default key is `name`." | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "matching one remote IPv4 or IPv6 address" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "selects peers in remote AS 65001" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "selects a configured name only. A remote address, list or address" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/static` | "A named commit holds announcements through its own action" | agrees | No BGP command changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "we should use/store the hash of the yang we pre-compiled" | agrees | The changed YANG goes through the same cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Git gets the YANG source, and no generated file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "The settings a client gives feature X" | agrees | The block on a next hop of an instance is declared by the module of BFD, as the one of the main table is after the spec this one depends on |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BGP leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Standardize all BFD clients on the BGP form" | agrees | A route of an instance gets the form `bfd { profile <name>; }` only. The spec this one depends on converts the other static routes first, so this child accepts `bfd-profile` nowhere |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "offers adoption when it opens" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "The adoption offer is by identity (account and origin)." | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Adopting requires the `config set` permission" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Only the sessions of the same user and the same origin are offered for" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "The config editor's session verbs are verb first" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "The allow and deny source lists of a service are checked by the service" | agrees | BFD has no such list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "WireGuard, whose socket the kernel holds, offers the same allow and" | agrees | WireGuard does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "is Ze's one named list of addresses and prefixes" | agrees | The peer of a session is one address and no list to match |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "a deny, drop or reject rule that names an empty address group is" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "may stand alone in any address list and means nobody" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "is accepted and blocks nobody: writing `none` is explicit" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "is superseded where it refuses a blocking rule naming a group that" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Every named definition a config references by `@name` lives under" | agrees | A BFD profile is named without `@`, as today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "An address group names each source of its members by the form of its" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "A list may name a defined empty group alongside other members." | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "A nonempty group with no address of the table’s family is refused" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "The longest matching prefix wins across service `allow-from` and" | agrees | BFD has no such list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Equal-length matches on both service lists deny access." | agrees | BFD has no such list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "A management access change that would lock out the committing session" | agrees | No management access changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | The `policy` root does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "row above stands with the earlier-configuration start path: startup" | agrees | The `policy` root does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Investigate chained set lookups and XFRM marks" | agrees | IPsec does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "An address group has at most one membership source" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Use the group-level `invert yes` modifier for the complement of" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "The two 2026-12-18 rows above are superseded" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "beside `address-group`, `port-group`, `interface-group`, `mark-group`" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "factor it into a reusable grouping or typedef and reach it through" | agrees | Both session lists take the instance leaf from one imported type, and the static route list of an instance is the grouping of 4a |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "for IS-IS and OSPF key references" | agrees | No key reference changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Every service that contacts a configured server states the source" | agrees | The remote end of a BFD session is a neighbor and no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "The source address of the row above is set on each server, not once" | agrees | The remote end of a BFD session is a neighbor and no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Ze has no built-in server." | agrees | None is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "An IPsec peer that Ze connects to follows the source address rule of a" | agrees | IPsec does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "Completion lists the well-known public DNS servers" | agrees | DNS does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/static` | "On a service that binds its own listeners" | agrees | It is about three other services |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/static` | "The RIB code the reactor code are based on the same commit compile" | agrees | No route family changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/static` | "The short form at the edge of the tree is a screen display only." | agrees | The printer does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/static` | "A list the printer groups into one multi-entry block" | agrees | The printer does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/static` | "A validation hint whose line is the line that opens a context" | agrees | Hints do not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/static` | "A deactivated list entry never shares its key with another entry of" | agrees | A session list keeps the rule, with the new name in its key |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/static` | "refuses a config name the folder's store holds as a stored config" | agrees | The store does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/static` | "The password of a configured peer is always bound to the peer's own" | agrees | No BGP password changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/static` | "A BGP configuration where the address of a single peer is inside the" | agrees | No BGP peer changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/static` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | No watchdog route changes |
| `standards/rfc/short/rfc5880.md` | Compliance Checklist | `standards/rfc/short` | "[RFC5880-6.3-1] [MUST] Each system MUST choose an opaque discriminator value that identifies each session, and which MUST be unique among all BFD sessions on the system. (§6.3)" | agrees | AC-15 proves it over two instances |
| `standards/rfc/short/rfc5880.md` | Compliance Checklist | `standards/rfc/short` | "[RFC5880-6.8.1-13] [MUST] This variable MUST be set to zero after no packets have been received on this session for at least twice the Detection Time. (§6.8.1)" | agrees | This child closes the gap that the row records, for each session (AC-20, AC-22). It counts from the last accepted packet, which is a reading of the words: "Which silence counts" gives the reason |
| `standards/rfc/short/rfc5880.md` | Compliance Checklist | `standards/rfc/short` | "[RFC5880-6.7.3-12] [MUST] Otherwise (bfd.AuthSeqKnown is 0), bfd.AuthSeqKnown MUST be set to 1, and bfd.RcvAuthSeq MUST be set to the value of the received Sequence Number field. (§6.7.3, §6.7.4)" | agrees | Owner decision D-14 (2026-09-27) stays as it is: the first packet sets the number before its digest is checked, also after a silence. Only the tick of the loop clears the number, and `Verify` never takes it back |
| `standards/rfc/short/rfc5880.md` | Compliance Checklist | `standards/rfc/short` | "[RFC5880-6.8.1-14] [MUST] Once session state is created, and at least one BFD Control packet is received from the remote end, it MUST be preserved for at least one Detection Time (see section 6.8.4) subsequent to the receipt of the last BFD Control packet, regardless of the session state. (§6.8.1)" | agrees | A kept session obeys it when the device changes. The new session of today does not |
| `standards/rfc/short/rfc5882.md` | Compliance Checklist | `standards/rfc/short` | "[RFC5882-5-1] [SHOULD] If it is known, or presumed, that the remote system is BFD capable and the BFD session is not in Up state, appropriate action SHOULD be taken (such as withdrawing a static route). (§5)" | agrees | A next hop with BFD states that its neighbor can do BFD. Static takes it out of the route while its session waits for the device |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Configuration: `network { instance red { static { route ... { next { hop ... { bfd { profile fast; } } } } } } }`, and `bfd { single-hop-session ... { network-instance red; } }`.
- The kernel: the interface component publishes `created` for a new link and `down` for a deleted one, and the follower reads the index of each link.
- The wire: a BFD packet that arrives on the socket of `red`.

### Transformation Path

```
 static route of red        single-hop-session          BGP (4e-2), OSPF (4f)
   bfd { profile fast }     network-instance red          name their instance
         |                          |                             |
         +------------ request with the name "red" --------------+
                                    |
                              BFD service
                                    |
             +----------------------+----------------------+
             |                                             |
      loop of default                                loop of red
      sessions, clients                     sessions, clients  <-- stay
             |                                             |
      sockets, no device                     sockets on device red  <-- closed when it goes,
                                                           |           opened when it is there
                                              follower: "red has index 12"
                                                        "red has no device"
                                                           |
                                              interface events created and down,
                                              or a clock where no event bus is
```

1. The commit check of static reads the routes of each instance, and checks the profile and the switch of BFD. The refusal of D-1 is gone.
2. The commit applies. The interface component makes the device of `red`, then BFD applies its section, then static applies its routes.
3. Static asks BFD for one session for each next hop with BFD, and names the instance of the route.
4. BFD completes the request with the links of `red`, and finds or opens the loop of `red` and its hop mode.
5. When the device of `red` exists, the loop has sockets on it. When it does not, the loop has none. In both cases the client gets its handle and the state of the session, which is Down.
6. The follower gives BFD the index of the device. For no device, BFD closes the sockets and warns. For another index, it closes the old sockets and opens new ones. The loop and its sessions stay in both cases.
7. The session goes Up. Static gets the change, and puts the next hop into its route.

**What a session does while its loop has no socket.** Its timers run. It builds no packet, so it signs none, and its own sequence number does not move and is not stored. It hears nothing, so three times matter:

| The device is absent for | The session | The sequence number of an authenticated peer |
|--------------------------|-------------|----------------------------------------------|
| less than one Detection Time | stays Up | The next packet is inside the window of 3 x Detect Mult |
| one to two Detection Times | goes Down, then Up again | Still inside the window. In two Detection Times a peer sends at most 2 x Detect Mult packets, or 2.7 x with the largest jitter |
| more than two Detection Times | goes Down, then Up again | Ze forgot the number (`bfd.AuthSeqKnown` is 0), and the next packet of the peer sets it again |

The first packet of Ze after the gap has the number that follows its last one, so the peer finds it inside its own window, or has forgotten the old one.

**Which silence counts.** The two Detection Times count from the last packet that Ze accepted. This is a reading of RFC 5880 §6.8.1, whose words are "no packets have been received on this session". The section gives the purpose: "This ensures that the sequence number can be resynchronized if the remote system restarts." If dropped packets counted, a restarted peer that sends outside the window would keep the old number alive with its own packets, and one forged packet in each two Detection Times would do the same. The session would then stay Down for ever.

**A forged packet after the silence.** The first packet sets the number before its digest is checked (RFC5880-6.7.3-12, owner decision D-14), so a forged one sets a wrong number, and the packets of the real peer are outside the window. Only the tick of the loop clears it. A packet that fails its digest is not accepted, so the silence goes on, and each tick clears the number again. A tick comes every 5 milliseconds.

- One forged packet keeps the real peer out until the next tick, so at most 5 milliseconds. The peer sends about one packet a second while it is Down, so it loses one packet at the most.
- Forged packets that arrive faster than the ticks set the number again after each clear. A real packet gets in only when it is the first one after a tick. With n forged packets in each tick, evenly spread, that is about 1 real packet in 2n, so the real peer waits about 2n seconds: 20 seconds against 2,000 forged packets a second, and half an hour against 200,000. This is an average and no limit, and the attack can last as long as the packets do.
- The first real packet that gets in ends the attack. The number is then the real one, a forged packet no longer moves it, and nothing is cleared while the peer is heard.

The clear at each tick is the choice inside D-14 that makes this shortest. If Ze cleared once and then waited two Detection Times again, one forged packet in that time would be enough. To set the number only after the digest would end the attack, but it leaves the order that the RFC gives and changes D-14. This spec does not ask for that. The sender must be on the link of a single-hop session, because the TTL must be 255, and must know the key ID and reach the session. Somebody on the link who can send that much can also disturb BFD without it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Configuration to BFD and to static | The section of the plugin as JSON; the section of an instance has its name and its table (4a) | Yes |
| Interface component to the follower | The events `created` and `down` with the name of the link; the clock where no bus is | Yes |
| Client to BFD | `api.GetService`, in one process only | Yes |
| BFD to the kernel | UDP sockets bound to the VRF device (`vrfnet`) | Yes |
| BFD to the operator | `show bfd`, `show warnings`, the Prometheus endpoint | Yes |

### Changed-Wire Census

No BFD packet changes. Three formats that Ze writes or reads change their word: the BFD configuration, the row of `show bfd`, and one metric label.

**Search evidence:** scope: `internal`, `cmd`, `pkg`, `test`, `docs`, `features`, `website`, `deploy`, `scripts` and `../wiki`. Terms: the quoted key `vrf`, `vrf` in files that also hold `single-hop-session` or `multi-hop-session`, `ze_bfd_sessions`, and the callers of `SessionDetail`. Positive control: the search finds the writer in `internal/component/bfd/api/snapshot.go` and the reader in `internal/test/fixture/plugin_fixture_03_bfd.go`, which the census of the parent names. Three hits are other formats and stay: `internal/le/interoplab/bgp/check_bfd_shared_addresses_test.go` holds the JSON of FRR, `internal/component/config/value_refusal_test.go` has a schema of its own, and `SessionRoute` in `pkg/plugin/rpc/types.go` is a message between the hub and a plugin (Known Limitations).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| BFD configuration, leaf `vrf` of both session lists | writer | Files of operators; the examples in `docs/guide/bfd.md`; `test/plugin/ni-bfd-session.ci`, `test/plugin/ni-bfd-start-refused.ci` and their drafts | The leaf is in the key of both lists | The word becomes `network-instance`. An entry without the leaf does not change |
| BFD configuration, leaf `vrf` of both session lists | reader | `internal/component/bfd/config.go`, the parser of both lists; `internal/component/bfd/register_interface_use.go` | Each reads the field by its name | Renamed. No second name is read |
| BFD configuration, leaf `vrf` of both session lists | reader | `internal/component/gnmi/get_multikey_test.go`; `internal/component/config/serialize_set_multikey_test.go` | Tests of the editor and of gNMI that use the key names of the real schema | Renamed with the schema. The code takes the key names from the schema |
| Row of `show bfd`, key `vrf` | writer | `internal/component/bfd/api/snapshot.go`, `SessionState`; `internal/component/bfd/cmd/bfd.go`, the columns and the two short views | The JSON tag, and the field constant | The key becomes `network-instance` |
| Row of `show bfd`, key `vrf` | reader | `internal/test/fixture/plugin_fixture_03_bfd.go`; `test/plugin/ni-bfd-session.ci`; `test/reload/bgp-bfd-pinned-source-keeps-sibling.ci` | They look for the key or for its text | Renamed |
| Metric `ze_bfd_sessions`, label `vrf` | writer | `internal/component/bfd/metrics.go`, `bindMetricsRegistry`, `refreshSessionsGauge` | The list of labels | The label becomes `network_instance`, the spelling of parent P-5: Prometheus accepts no hyphen in a label |
| Metric `ze_bfd_sessions`, label `vrf` | reader | `internal/component/bfd/metrics_test.go`; `internal/test/fixture/plugin_fixture_03_bfd.go` with `test/plugin/bfd-metrics.ci`; the Prometheus server of the operator | Tests, and a reader outside the repository | Renamed. A dashboard that uses the label has to change, and the news says so. The fixture no longer enters `show bfd` before it reads the endpoint |

### Integration Points
- `pluginService.EnsureSession` and `ReleaseSession` - no new method. The static plugin sets one more field of the request.
- `Follower.Register` - the same contract. BFD keeps one registration for each loop of an instance, also when only clients use the loop, and now acts on index 0.
- `MetricsHook` - told of a session that is made and one that is removed, beside the changes of state.
- `SessionDetail` of the service - it answers a list. Its callers are `internal/component/bfd/cmd` and the doubles of the tests in static, OSPF and BGP.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | `internal/plugins/static/inject.go`, `setupBFDLocked` reaches BFD exclusively via `bfdapi.GetService()` |
| No unintended coupling (components stay isolated) | Yes | `internal/plugins/static` imports only `internal/component/bfd/api`; `internal/component/bfd` has zero imports of `static` or client-specific logic |
| No duplicated functionality (extends existing, does not recreate) | Yes | `restorePinned`, kept pinned requests, `refreshSessionsGauge`, and `refuseInstanceBFD` are deleted; no client retries BFD session creation |
| Zero-copy preserved where applicable (refs, not copies) | Yes | `internal/component/bfd/transport/replaceable.go` forwards `transport.Inbound` buffers without copying; `internal/component/bfd/engine/loop.go` checks socket presence before packet build/sign |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `internal/core/vrffollow/follower.go` has zero BFD imports or names; `doctor-static-bfd-untracked` registers via `internal/plugins/static/register_doctor_codes.go` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | `network-instance` completion derives from YANG `network-instance-name` ref (`internal/component/bfd/yang/ze-bfd-conf.yang`); `bfd` on static instance next-hop derives from `ze-bfd-static-conf.yang` augment; `rg` confirmed zero hardcoded switch/table additions |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | One commit that adds an instance and its session makes the device before BFD applies | `internal/component/config/transaction/solver.go`: `providesAddressing` counts an operation that declares nothing as addressing, and `place-interfaces` declares nothing | The session waits for a moment and the follower opens it. Nothing is lost | `TestBFDSectionAppliesAfterInstanceDevice` (`internal/component/plugin/server/reload_bfd_instance_order_test.go`) PASS; `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS | confirmed |
| A-2 | A device that exists only as a new index gets its members back before the Detection Time matters, or the session goes Down and Up | The interface component makes the device and then puts the members in | No other result is possible: the state machine of BFD decides | `test/plugin/ni-static-bfd-clients.ci` (3/3 PASS), `test/plugin/ni-bfd-session.ci` (PASS), `bfd-network-instance-frr` (PASS) | confirmed |
| A-3 | The engine never keeps a reference to a transport other than the two of the loop | `internal/component/bfd/engine/engine.go`, `Loop`, and `internal/component/bfd/engine/loop.go` | The replacement would miss a socket | Audited `Loop.transport` and `Loop.echoTransport` (`internal/component/bfd/engine/engine.go`, `sockets.go`); no other transport reference exists | confirmed |
| A-4 | A test program that links the BFD schema and not the package of the `network-instance` plugin refuses each value of the leaf, `default` too, as it does today | `yang_schema.go`: "the leaf refuses every value here" | A test fails with that text. The rename changes nothing about it | `internal/component/bfd/vrf_instance_test.go` and `network_instance_word_test.go` import `networkinstance` and pass | confirmed |
| A-5 | The kernel of the interop lab has VRF devices | The parent plans `ni-bgp-frr` in the same lab | The scenario runs in the virtual machine of the functional tests | `bfd-network-instance-frr` PASS (1m27s) on Linux Docker interop lab (`32c8f69fd4`) | confirmed |
| A-6 | The BIRD of the interop lab can authenticate with Meticulous Keyed SHA1 | The lab runs BIRD with BFD authentication today (`bfd-simple-password-bird`). Nobody read this for the meticulous kind | The scenario uses another kind that counts, Keyed SHA1 | `bfd-network-instance-auth-bird` PASS (2m13s) with real BIRD 3.4.1 Meticulous Keyed SHA1 (`32c8f69fd4`) | confirmed |
| A-7 | When the kernel has published the deletion of a link, a list of the links no longer has it | Linux sends the message after it took the link out | The look finds the old index and changes nothing. The sockets then stay until the device is made again | `TestFollowerLearnsOfADeletedDevice` (`internal/core/vrffollow/follower_test.go`) PASS; `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS on Linux QEMU | confirmed |
| A-8 | A session that was made while the device was absent, and so names no link, works when the device is there | `keyRelaxations` in `internal/component/bfd/engine/engine.go`: a field that the session did not set does not take part in the match. The configured sessions of today wait with the request they had | The first packet of the peer finds no session | `TestClientGetsSessionWithoutDevice` (`internal/component/bfd/rfc5880_instance_sockets_test.go`) PASS with live first packet | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A deadlock. Closing a socket waits for its receiver, the receiver can wait for the express loop, and the express loop can wait for the transport to send | A test that sends while the sockets change does not end | The replacement takes the old sockets out under its lock and closes them after it released the lock |
| R-2 | A packet of the old socket is delivered after the new one is open | A session gets a packet with old values | It is a valid packet of the same session. The rules of RFC 5880 for a received packet judge it, as for two packets that change their order |
| R-3 | Refused sends between the deletion and the look | `doctor-bfd-send-failed` beside `doctor-bfd-instance-loop` | BFD withdraws the send warnings of a loop when it closes its sockets. After that no packet is built, so none is refused |
| R-4 | A loop stays after its last session | `doctor-bfd-instance-loop` for an instance that the configuration does not have | BFD ends the loop of a named instance with its last session, and the warning ends too (AC-12) |
| R-5 | A next hop is held down for ever, because nothing makes the device again | `show warnings` keeps the warning | This is the wanted result: the instance has no device, so the route could not forward either. The warning names the device and the fix |
| R-6 | A test loses strength with the rename or with the new behaviour | A changed expectation in `reopen_test.go`, `instance_device_missing_test.go`, `follower_test.go`, `metrics_test.go` or `ni-bfd-session.ci` | `ze-test-judge` judges each changed expectation. The new one is stronger: the same handle and the same discriminator |
| R-7 | A flapping interface starts many looks | The worker is busy while a link changes | One wake is held at most, and only the name of a registration counts. A look with the same index changes nothing |
| R-8 | The count of the gauge drifts from `show bfd` | The two disagree in a test | One place in the loop puts a session in and one takes it out, both under the lock of the loop. `TestSessionsGaugeFollowsEachChange` compares both after each step |
| R-9 | Replay. A recorded packet has a right digest. After two Detection Times of silence, a recorded handshake that is played in order can bring the session Up with a dead peer, because its packets name the discriminator that Ze kept. While it runs, the number follows the recording, and the real peer is outside the window | A session is Up and its peer is known to be off | Accepted: RFC 5880 §9 says "There is still a window of attack at the beginning of the session while the sequence number is being determined", and the rule of §6.8.1 opens that window again after each long silence. The session goes Down one Detection Time after the recording ends. Before the silence is over, the window refuses the recording |
| R-10 | Forged packets that arrive faster than the ticks keep the real peer out after a silence | `ze_bfd_auth_failures_total` grows fast, and the session stays Down | The number is cleared at each tick, which is the shortest hold inside D-14. "A forged packet after the silence" in Data Flow gives the time |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A BFD session that stays Down takes routes away. A session that is wrongly Up keeps a dead route. The configuration of an operator who uses `vrf` today is refused, on purpose |
| How is it reverted? | One commit for each phase can be reverted. After Phase 2 a configuration with the new word needs the old word back |
| Who else touches this path? | 4e-2 and 4f use the mechanism. `spec-yang-feature-opt-in-missing-build-refusal` (closed 2026-12-27) converted the BFD setting of static routes ahead of Phase 5. `plan/post-release/features/spec-doctor-coverage-13-routing-protocols.md` owns the reload that wants another interface or another address family for a running loop. Another session edits the OSPF client of BFD now |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A commit with `bfd { profile fast; }` on a static route of `red` | → | static `setupBFDLocked`, BFD `EnsureSession`, the loop of `red` | `ni-bfd-clients` |
| The configuration word `network-instance` of a session | → | BFD parser, `applyPinned`, the loop of `red` | `ni-bfd-session` |
| The kernel deletes the device of `red`, and makes it again | → | the interface monitor, `Follower`, BFD `openOnDevice`, the sockets below the same loop | `ni-bfd-clients` |
| An authenticated peer that counts on while Ze hears nothing | → | the tick of the loop, `SeqState` | `bfd-auth-silent-peer` |
| `show bfd \| limit address <peer>` | → | `handleShowBFD`, `SessionDetail` over all loops | `ni-bfd-clients` |
| A scrape of the Prometheus endpoint | → | `MetricsHook`, `ze_bfd_sessions` | `bfd-metrics` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A `single-hop-session` and a `multi-hop-session` with `network-instance red` | Each commits and runs in `red`. `show bfd \| json` has `"network-instance":"red"` in each row | An entry without the leaf runs in `default`, as before |
| AC-2 | A session with the old word `vrf red` | `ze config validate` exits 1. The message names `vrf` and lists the accepted words, with `network-instance` among them | None. Ze is not released, so no converter exists |
| AC-3 | `show bfd` as a table, `\| status`, `\| summary` and `\| json`, with sessions in `default` and `red` | The column and the key are `network-instance`. The rows are in the order of mode, instance, peer | The order of rows with one instance is the order of today |
| AC-4 | The Prometheus endpoint is read and nobody enters `show bfd`. One session is Up in `red`, and then goes Down | `ze_bfd_sessions` has a series with `network_instance="red"`, `state="up"` and the value 1. The next scrape after the session went Down has 0 there, and 1 in the series with `state="down"` | A BFD plugin in a process of its own publishes at the interval of the plugin protocol. The other metrics of BFD keep their labels, because they have no instance today |
| AC-5 | The same peer address has a session in `red` and one in `default`, and the operator enters `show bfd \| limit address <peer>` | The answer lists both rows, in the same order as `show bfd` | An address with no session gets the refusal of today |
| AC-6 | (parent AC-18) A static next hop in `red` has `bfd { profile fast; }`. The same address is the peer of a session in `default` | The commit is accepted. `show bfd` lists one row in `red` and one in `default`. When the link of `red` fails, the session of `red` goes Down and the route leaves table 1001. The session of `default` stays Up with the same number of transitions | Profiles stay in one list, used by name. The next hop can be in the table for a moment before the first state of its session is read, as in `default` today |
| AC-7 | (parent AC-10 (b)) The device of `red` is deleted by hand while the daemon runs | Ze stays up. The sessions of `red`, of the configuration and of static, go to `down` and stay in `show bfd`. Their next hops leave the routes. `show warnings` has `doctor-bfd-instance-loop` with `red` and the fix, with no wait for a clock | The sessions of `default` stay Up, because their sockets do not change |
| AC-8 | (parent AC-10 (b)) The device is then made again by hand, with the same table and another index, and its members are put back | With no commit, each session of `red` goes Up with the local discriminator it had. The routes are back, and the warning is gone | One transition to Down and back can be in the history. It is absent when the device is back inside the Detection Time |
| AC-9 | The device of `red` is absent for longer than one minute | The only warning of BFD about `red` is `doctor-bfd-instance-loop`. The `tx-packets` of its sessions keep their value, and the stored sequence number of an authenticated one does too | A refused send on a socket that is open still gives `doctor-bfd-send-failed` |
| AC-10 | The device exists, and the kernel refuses the new sockets on it | The sessions stay in state Down, and `show warnings` names the refusal. Ze tries again after 1 second, then after twice as long, up to 1 minute, and the sessions go Up when a try succeeds | The first opening of a loop on a device that exists still refuses the commit, as today |
| AC-11 | One commit adds the instance `red`, its interface, a static route with BFD and the session at the other end | The commit is accepted, and the session of `red` goes Up with no second commit | A wait of the follower inside this commit is permitted. The result is the same |
| AC-12 | A commit removes `red` with its routes and sessions | `show bfd` lists the sessions of the other instances only, each still Up, and `show warnings` lists nothing about `red` | A released session stays in state `admin-down` for its Detection Time, as RFC 5880 asks |
| AC-13 | A commit changes the name of `red` to `blue` and keeps the table. A route has BFD | The session of that route runs in `blue`, and `show bfd` has the row in `blue` alone | A route without BFD keeps its install, and only its name changes, as today |
| AC-14 | A session in `red` is configured, and a static next hop of `red` asks for the same peer. A multi-hop session to the same peer is configured in `blue` | `show bfd` has one row in `red` with `refcount` 2, and one in `blue` with `refcount` 1 | A client that names another local address than a pinned one gets its own session, as today |
| AC-15 | Sessions run in `default` and in `red`, single-hop and multi-hop. One was just released and still waits for its Detection Time | Each row of `show bfd` has another `local-discriminator`, the released one included | None. RFC 5880 §6.3 has no exception |
| AC-16 | A static route of `red` names a profile that does not exist, or BFD is disabled | The commit is refused, and the message starts the path with `network instance red static route` | The message of a route of the main table keeps its text |
| AC-17 | BFD refuses the session of a next hop when the route applies, for example a peer with IPv6 while `bind-v6` is false | The route is active without BFD, and one warning names the instance, the route, the next hop, the reason and the command that corrects it, under `doctor-static-bfd-untracked` | The next hop stays active: that is the behaviour of today in `default`, and this child does not change it |
| AC-18 | BFD runs in a process of its own, with no event bus. The device of `red` is deleted, and later made again | The warning of AC-7 is there within 1 minute of the deletion. The configured sessions of `red` go Up within 1 minute after the device is back, with no commit | Until the look, `doctor-bfd-send-failed` can stand for `red`. A client cannot use BFD there, in any instance, because the service is in one process only |
| AC-19 | (C-2 (a)) Each session of the default instance names `eth0`, and `eth0` is deleted and made again | Each session reaches state `up` on the new `eth0`, and its `rx-packets` in `show bfd` grows again. The operator enters no command | A default loop that is bound to no interface keeps its sockets, because they still receive |
| AC-20 | A session of `red` uses `meticulous-keyed-sha1`. Its peer sends on and counts each packet while the device of `red` is absent, for more than two Detection Times and more than 3 x Detect Mult packets. The device is then made again | The row of the session in `show bfd` reaches state `up`, and its `rx-packets` grows with each packet of the peer. The operator enters no command | The history keeps the transition to Down, because the peer was silent for longer than the Detection Time |
| AC-21 | The same, and the device is absent for more than one Detection Time and less than two | The session goes Up again. The first packet of Ze has the sequence number that follows the last one it sent | The session stays Up when the device is back inside one Detection Time |
| AC-22 | A session of any instance, single-hop or multi-hop, with each kind of authentication that counts, accepts no packet for two Detection Times. The peer then sends an authentic packet with a number far outside the old window | The packet is accepted, and the session goes Up | Before that time a packet outside the window is still dropped, because the window protects a peer that is heard. After it, a forged first packet still sets the number (D-14), and a real packet outside that window is dropped until the next tick clears it |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Gives a customer in `red` two gateways, and lets BFD choose the one that works | configuration, static, BFD in `red`, Loc-RIB of table 1001, the kernel | `ni-bfd-clients` |
| 2 | Looks for the session of that customer, whose address a second customer also has | `show bfd \| limit address`, all loops, two rows | `ni-bfd-clients` |
| 3 | Deletes the device of `red` by mistake, and makes it again | the kernel, the interface events, the follower, new sockets, the same sessions | `ni-bfd-clients` |
| 4 | Loads a file with the old word | the parser, the refusal with the accepted words | `ni-bfd-old-word-refused` |
| 5 | Watches the sessions of each customer in Prometheus, and never opens the CLI | the change of a session, the hook of the engine, the endpoint | `bfd-metrics` |
| 6 | Pulls the cable of an authenticated peer for a minute, and puts it back | silence, the number is forgotten, the first authentic packet | `bfd-auth-silent-peer` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestClientSessionFollowsInstance` | AC-6 and parent AC-18, the static case: the request of a route of `red` names `red`. 4e-2 and 4f add a case each | PASS (`7c17f17c4b`) |
| `TestBFDSectionAppliesAfterInstanceDevice` | AC-11, A-1: the plan of a commit has the device before BFD and BFD before static | PASS (`935e12f606`) |
| `TestBFDSessionNamesNetworkInstance` | AC-1, AC-2: the new word is read, and the old one is refused with the accepted words | PASS (`935e12f606`) |
| `TestSessionsGaugeFollowsEachChange` | AC-4, R-8: made, Up, Down, released, removed, and a stop of the loop. No snapshot is taken. It takes the place of `TestRefreshSessionsGauge` | PASS (`935e12f606`) |
| `TestSnapshotSortsByInstance` | AC-3 | PASS (`935e12f606`) |
| `TestLimitAddressListsEachSession` | AC-5: two loops, and two links of one loop | PASS (`935e12f606`) |
| `TestAuthSeqKnownEndsAfterSilence` | AC-22, RFC5880-6.8.1-13: positive for each kind that counts. Negative: just before two Detection Times a packet outside the window is dropped | PASS (`34f1a5540f`) |
| `TestDroppedPacketsDoNotHoldTheWindow` | AC-22: packets outside the window, and forged ones, arrive all the time, and the number is forgotten | PASS (`34f1a5540f`) |
| `TestFollowerLearnsOfADeletedDevice` | AC-7, A-7: a `down` event of a registered name starts a look that gives index 0. A look on the clock does the same with no bus | PASS (`5840137bfe`) |
| `TestOnlyARegisteredLinkStartsALook` | R-7. It takes the place of `TestOnlyAVRFDeviceStartsALook` | PASS (`5840137bfe`) |
| `TestInstanceLoopKeepsItsClients` | AC-7, AC-8, RFC5880-6.8.1-14: the subscription of a client stays open, and the handle, the discriminator and the counters are the same after the index changes | PASS (`5840137bfe`) |
| `TestAuthenticatedSessionOutlivesItsDevice` | AC-20, AC-21: the three rows of the table in Data Flow, with a peer that counts each packet | PASS (`5840137bfe`) |
| `TestClientGetsSessionWithoutDevice` | AC-7, A-8: a client that asks while the device is absent gets a handle in state Down, and Up after the device is there | PASS (`5840137bfe`) |
| `TestLoopWithoutSocketIsQuiet` | AC-9: no packet is built, signed, counted or refused, control and echo. The sequence number and its stored value do not move | PASS (`5840137bfe`) |
| `TestSocketReplacementWhileSending` | R-1: sends and packets run while the sockets change, with the race detector | PASS (`5840137bfe`) |
| `TestFailedReplacementIsTriedAgain` | AC-10 | PASS (`5840137bfe`) |
| `TestLastSessionEndsInstanceLoop` | AC-12: the loop, its registration and its warning end | PASS (`5840137bfe`) |
| `TestDiscriminatorsAreUniqueOverLoops` | AC-15, RFC5880-6.3-1: positive, a counter that starts again, and a released session whose number is still taken | PASS (`5840137bfe`) |
| `TestInstanceRenameMovesBFDSession` | AC-13, with the control of a route that has no BFD | PASS (`7c17f17c4b`) |
| `TestInstanceProfileRefusalNamesInstance` | AC-16. It takes the place of `TestStaticInstanceBFDProfileRefused`, whose refusal ends | PASS (`7c17f17c4b`) |
| `TestRefusedBFDSessionIsReported` | AC-17 | PASS (`7c17f17c4b`) |
| `TestOwnProcessFollowsTheDevice` | AC-18: exists, and gets the new expectation and the deletion | PASS (`5840137bfe`) |
| `TestDefaultLoopFollowsItsInterface` | AC-19, and a default loop with no interface keeps its sockets | PASS (`c4ea9e31a1`) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Local discriminator | 1 to 4294967295 | 4294967295 | 0, which the counter skips | N/A: the counter starts again at 1 |
| Silence before the sequence number is forgotten | from 2 x Detection Time | N/A: each longer silence too | one tick less keeps the number | N/A |

No other numeric input is new.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-static-bfd-clients` (planned as `ni-bfd-clients`; see Deviations) | `test/plugin/ni-static-bfd-clients.ci` | AC-5 to AC-9, AC-11, AC-14, AC-15: a customer in `red` has a static route with BFD, and the same peer address has a session in `default`. The link fails, the device is deleted and made again, and the test reads the kernel table, `show bfd` and `show warnings`. It runs on Linux with real devices | 3/3 PASS (`74baae8619`) |
| `ni-bfd-session` | `test/plugin/ni-bfd-session.ci` | AC-1, AC-8 for a configured session: exists, gets the new word. After the new table, the row of `red` has the same local discriminator and more received packets | PASS (`32c8f69fd4`) |
| `ni-bfd-auth-device` | `test/plugin/ni-bfd-auth-device.ci` | AC-20: `meticulous-keyed-sha1` in `red`, and a device that is absent while the peer counts on | PASS (`5840137bfe`; regression rerun in progress on Rex Claude) |
| `bfd-auth-silent-peer` | `test/plugin/bfd-auth-silent-peer.ci` | AC-22 in `default`: the path of an authenticated peer is cut for longer than the window, and comes back | PASS (`34f1a5540f`; regression rerun in progress on Rex Claude) |
| `ni-bfd-start-refused` | `test/plugin/ni-bfd-start-refused.ci` | An instance that does not exist is refused: exists, gets the new word | PASS (`935e12f606`; regression rerun in progress on Rex Claude) |
| `ni-bfd-old-word-refused` | `test/parse/ni-bfd-old-word-refused.ci` | AC-2 | PASS (`935e12f606`; regression rerun in progress on Rex Claude) |
| `ni-static-refused` | `test/parse/ni-static-refused.ci` | AC-16: the case of BFD on a route becomes an accepted route and a refused profile name | PASS (3.6s on `32c8f69fd4`) |
| `ni-bfd-rename` | `test/reload/ni-bfd-rename.ci` | AC-12, AC-13 | 3/3 PASS (`74baae8619`) |
| `bfd-metrics` + `ni-bfd-metrics` | `test/plugin/bfd-metrics.ci`, `test/plugin/ni-bfd-metrics.ci` | AC-4: exists, gets the label. It reads the endpoint alone, before and after the session fails | PASS (`935e12f606`; regression rerun in progress on Rex Claude) |
| `bfd-default-interface-remade` | `test/plugin/bfd-default-interface-remade.ci` | AC-19 | PASS (`c4ea9e31a1`; regression rerun in progress on Rex Claude) |

### Interop Tests (Scope: protocol)

No BFD packet changes, so each scenario of today proves the same as before: `bfd-frr`, `bfd-link-local-two-links-frr`, `bfd-shared-two-addresses-frr`, `bfd-simple-password-bird` and `ospf-bfd-frr` run again after Phase 4, because one allocator then gives the discriminators of every loop. Two scenarios are new. All functional tests above have Ze at both ends, so a mistake that both ends make would pass them. That matters most for the sequence numbers.

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bfd-network-instance-frr` | `test/interop/scenarios/bfd-network-instance-frr` | FRR | FRR is Up with a session of Ze that a static route of `red` asked for. FRR counts one session, and it stays the same one after the VRF device of Ze is made again. Control: without BFD on the route FRR stays Down | PASS (1m27s on `32c8f69fd4`, real FRR 10.7.1) |
| `bfd-network-instance-auth-bird` | `test/interop/scenarios/bfd-network-instance-auth-bird` | BIRD | AC-20 with a peer that is not Ze: Meticulous Keyed SHA1, the VRF device of Ze is absent for longer than the window, and both ends are Up again. The peer also accepts the first number of Ze | PASS (2m13s on `32c8f69fd4`, real BIRD 3.4.1) |

## Subsystems changed

- `internal/component/bfd` - the word, the loop that keeps its sessions, the transport with replaceable sockets, the end of the replay window, one allocator of discriminators, `show bfd` with all matches, the gauge, the reports
- `internal/core/vrffollow` - a look also starts when a registered link is deleted. The name of the link decides, so with C-2 (a) a registration can be an interface that is no VRF device
- `internal/plugins/static` - the instance in the request, the end of the D-1 refusal, the rename, the messages with the instance, one doctor code

### Integration Checklist

| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/bfd/yang/`: the leaf and both list keys, with a new revision. The block `bfd` of a static next hop, which the module of BFD declares by then, also covers the route list of an instance, and its description loses the sentence about the default instance. The compiled schema is generated again |
| YANG validation constraints | Yes | The leaf keeps the type `network-instance-name` and its reference |
| YANG custom validators | No | The reference already checks and completes the name |
| CLI commands/flags | No | No command is new |
| CLI grammar (keyword before value) | No | `limit address <peer>` stays as it is |
| Editor autocomplete | Yes | Comes from the reference. A test completes `network-instance` in a session, and `bfd` on a next hop of an instance |
| Functional test for new RPC/API | Yes | `test/plugin/ni-bfd-clients.ci` |
| Pipe completeness | Yes | `status`, `summary`, `json`, `raw` and `limit address` of `show bfd` keep working with more than one match |
| Env var registration | N-A | No leaf under `environment/` |
| Doctor check for runtime dependencies | No | The sockets and the device are the ones of today, under `doctor-bfd-instance-loop` |
| Doctor code per problem class | Yes | `doctor-bfd-instance-loop` also covers sessions of clients. New: `doctor-static-bfd-untracked`, for a next hop that runs without the BFD it asked for (AC-17) |
| Prometheus counters/metrics | Yes | `ze_bfd_sessions{state,mode,network_instance}`, pushed at each change |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP family |

### Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md` (its scope gap "BFD for static routes"), `features/bfd-liveness-detection.md`, `features/static-routes.md` |
| 2 | Config syntax changed? | Yes | `docs/architecture/config/syntax.md`: the refusal with `vrf red`, and the part about a list with several keys, whose example has `peer vrf interface`. `docs/guide/configuration.md` only if it shows the leaf: the search found none |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, if it shows a row of `show bfd` |
| 4 | API/RPC added/changed? | No | The list of short words in `docs/architecture/api/json-format.md` stays, because another message still uses `vrf` |
| 5 | Plugin added/changed? | No | No plugin is new |
| 6 | Has a user guide page? | Yes | `docs/guide/bfd.md`, `docs/guide/network-instances.md`, `docs/guide/static-routes.md`, `docs/guide/health-checks.md` |
| 7 | Wire format changed? | No | No packet changes |
| 8 | Plugin SDK/protocol changed? | No | The service of BFD is no part of the SDK |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc5880.md`: the gap of RFC5880-6.8.1-13 ends, and RFC5880-6.3-1 and RFC5880-6.8.1-14 get a new test. `standards/rfc/short/rfc5882.md`: "share one session in every VRF" gets clear words. The published conformance ledger comes from these rows |
| 10 | Test infrastructure changed? | No | The fixtures of today are enough |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | See `### Public Pages` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/bfd.md`, `docs/architecture/static-routes.md`, `docs/architecture/doctor-and-health-checks.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/bfd.md`, the table of the metrics, whose row says "updated on every `show bfd` scrape" |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None. The event `down` exists |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The pages above. `docs/architecture/ospf/bfd-client.md` stays: OSPF still names no instance until 4f |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The examples in `docs/guide/bfd.md` with `"vrf":"default"`; `docs/research/bfd-implementation-guide.md` is a study of other software and stays |

### Public Pages (BLOCKING when an operator sees the change)

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/static-routes.md` | "BFD for static routes" is no gap any more, and the new tests are evidence | 5 |
| Feature declaration (`features/`) | `features/bfd-liveness-detection.md` | The new interop scenarios are evidence | 4, 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/bfd.md` | The word in the configuration, the JSON, the sort order and the metric label, and when the gauge changes | 2 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/bfd.md` | "Authentication", lines 206 to 212: "Ze does not yet clear the floor after two Detection Times without a packet" and "such a floor stays until the session is recreated" become false. The page then says when the number is cleared, that a forged first packet holds it until the next tick, and that a recording can be played after a long silence | 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/bfd.md` | "`show bfd` does not list them until then", and what a deleted and a new device do to a client. "One case needs a restart of Ze" ends with C-2 (a) | 4, 6 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/network-instances.md` | "with `vrf red`" (Phase 2). The list of what runs in the default instance only, and the row that refuses BFD on a route (Phase 5) | 2, 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/static-routes.md` | The first of its three differences refuses BFD | 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/health-checks.md` | `doctor-bfd-instance-loop` covers clients, and the new code of static | 4, 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: a search for `bfd` in `website/faq`, `website/use-cases` and `website/guides` found no page | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/nos.md` | "Ze has connected and static routes" in a VRF: it can add that BFD protects such a route | 5 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/bfd.md`, `../wiki/static-routes.md`, `../wiki/health-checks.md` | They follow the pages above | wiki sync |

## Design presentation

### What changes

You write `network-instance red` in a BFD session where you wrote `vrf red`, and `show bfd` uses the same word. A static route in a VRF can have BFD, and you do not say where the session runs: it runs in the VRF of the route. When the VRF device of Linux disappears, the BFD sessions of that VRF go down, `show warnings` says why, and Ze takes the next hops that depend on them out of the routes. When the device is back, the same sessions come up by themselves, authenticated ones too. Inside Ze, the part that holds the sessions of a VRF is not replaced any more. Only its sockets are.

### Before and after

**1. A session that you configure.**

Before:

```
bfd {
    single-hop-session 192.0.2.254 {
        vrf red;
    }
}
```

After:

```
bfd {
    single-hop-session 192.0.2.254 {
        network-instance red;
    }
}
```

The old word is refused, as each unknown word is. The message lists the words that a session accepts.

**2. A static route with BFD in a VRF.**

```
bfd {
    profile fast { detect-multiplier 3; }
}
network {
    instance red {
        table 1001;
        interface [ eth1 ];
        static {
            route 0.0.0.0/0 {
                next {
                    hop 192.0.2.254 { bfd { profile fast; } }
                }
            }
        }
    }
}
```

Before, a route of `red` cannot have BFD. Today this is the refusal of `bfd-profile fast`, the form that static routes have until the spec this one depends on lands:

```
network instance red static route 0.0.0.0/0 next hop 192.0.2.254 bfd-profile: a BFD session of a static route runs in the default instance only
```

After, it is accepted, and the session runs in `red`.

**3. One peer address in two VRFs.** The operator enters `show bfd | limit address 192.0.2.254 | status`.

Before, one of the two sessions, and not always the same one:

```
peer         state  mode        vrf
192.0.2.254  up     single-hop  default
```

After, both:

```
peer         state  mode        network-instance
192.0.2.254  up     single-hop  default
192.0.2.254  down   single-hop  red
```

**4. The VRF device is deleted and made again by hand.**

| Moment | Before, a configured session | After, a configured session and one of a static route |
|--------|------------------------------|-------------------------------------------------------|
| The device is gone | The session goes down. No warning names the device. After a restart of Ze `show bfd` does not list the session | Down, and listed. The next hop leaves the route. `show warnings` names `red` and the fix |
| The device is back | A new session with new counters and a new discriminator | The same session comes up. The next hop is used again |

**5. Prometheus.** `ze_bfd_sessions{state="up",mode="single-hop",vrf="red"}` becomes `ze_bfd_sessions{state="up",mode="single-hop",network_instance="red"}`. Prometheus accepts no hyphen in the name of a label. Today the numbers change only when somebody enters `show bfd`, and the `up` line of a session that failed keeps the value 1. After this child each scrape has the numbers of that moment.

**6. An authenticated peer, in any VRF, that was silent for a while.** Before, a peer that counted on during the silence is refused for ever, and only a change of the configuration helps. After, Ze takes its next authentic packet once it was silent for two Detection Times.

### Keep the session, or make a new one

Both were compared again with the two problems above in view.

| Question | Keep the session, replace the sockets (chosen) | A new session, and the client asks again |
|----------|------------------------------------------------|------------------------------------------|
| What does RFC 5880 say? | The state of a session stays for a Detection Time after the last packet (RFC5880-6.8.1-14). It does | The state is thrown away at once |
| The number of an authenticated peer | Needs the reset after a silence. RFC 5880 asks for that reset in every session, so it is owed in both designs | A new session has no number yet, so the gap is hidden here. A cut cable still shows it |
| The number of Ze itself | Goes on after the last one | Starts at 0 again when it is not stored, so the peer refuses Ze until it forgets |
| Old recordings of the peer | The cost of this choice: the session keeps its discriminator, so a recording from before the gap still names it, and can be played after a long silence (R-9). RFC 5880 §9 names a changed discriminator as something that "may also help mitigate attacks" | The new session has another discriminator, so an old recording cannot bring it Up. A cut cable gives no new session, so the recording works there in both designs |
| The deletion of the device | BFD has to learn of it | The same: today the sockets stay and nobody is warned |
| The route while the device is absent | The client has a session that is Down, so it takes the next hop out | The client has no session. A static next hop then counts as untracked, and is used. Each client would need a state "I wait for a session" |
| Work in a client | None | A timer and a retry in static, BGP and OSPF |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Each client asks for its session again when its subscription closes. The page and the parent say this today | The table above |
| BFD keeps the request of each client, and asks for it on the new loop | The handle and the channel that the client holds would have to point to another session. That is a second registry beside the sessions, only to rebuild what the first one had |
| BFD binds the open sockets to the new device | A socket of Linux stays on the index of its device. `docs/architecture/bfd.md` records it |
| One socket for all instances, which reads the device from each packet | It needs `udp_l3mdev_accept`, which Ze refuses to set, because the services of the default instance would then get packets of a VRF |
| The follower always looks on its clock, also with an event bus | A deletion would be seen up to one minute late, and the host would read its links every minute for nothing |
| A new event `deleted` of the interface component | `down` already carries the deletion with the name of the link. A second event for it would change each reader of links |
| Clear the number of the peer when the sockets are replaced | It hides the gap in this one case, and leaves it for a cut cable |
| The gauge is computed at a scrape | Ze pushes its metrics (`docs/architecture/decisions/001-pull-model-metrics.md`), and a plugin in its own process has no scrape |
| A word `network-instance` at the client, for example on the next hop | The route is in the block of its instance already. Two statements can differ |
| Keep `vrf` as a second name for the leaf | Ze has no released version, so there is nobody to protect, and two names have to be tested for ever |

### Documents departed from

- `docs/architecture/bfd.md`, "A loop follows the VRF device of its instance": the worker also looks when a device is deleted, and no device closes the sockets. The loop stays and gets new sockets, a static route names its instance, a client does not ask again, and a session that waits for its device is listed as Down.
- `docs/architecture/bfd.md`, "Session lookup": the field has the name `network-instance`.
- `docs/architecture/bfd.md`, "One session per neighbor, whatever asks for it": two clients share a session inside one instance. The code does this already, and the sentence did not say it clearly.
- `docs/architecture/static-routes.md`, "A route of a network instance goes the same way, in its own table": the refusal of BFD ends.
- `docs/architecture/static-routes.md`, "`show rib static` is answered by the static plugin": a route with BFD is applied again when its instance gets another name.
- `docs/architecture/config/syntax.md`, "network (network instances)": the example of the refusal has the new word.
- `docs/architecture/config/syntax.md`, "What a reader receives": the example of a list with several keys has the new word.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The word for the VRF of a BFD session. This is parent C-3 | (a) `network-instance`, the word of the rest of Ze (recommended); (b) keep `vrf`, the word of FRR | (a) `network-instance` |
| C-2 | Today a BFD socket of the default instance that is bound to an interface is deaf after that interface is deleted and made again, until Ze restarts. The guide says so | (a) correct it here, as the last phase: the new mechanism does it with one more registration (recommended); (b) leave it, with a spec of its own | (a) correct it here (Phase 6) |

## Implementation Steps

Each phase is one commit, and Ze works after each of them.

1. **Phase: Wiring (MANDATORY FIRST)** -- the test of the whole path, and the order in a commit
   - Tests: `ni-bfd-clients` as a draft, `TestClientSessionFollowsInstance`, `TestBFDSectionAppliesAfterInstanceDevice`
   - Verify: `ni-bfd-clients` fails because the parser does not know the word `bfd` on a next hop of an instance, and `TestClientSessionFollowsInstance` fails because the request names no instance. The third passes, and proves A-1. The two red tests land with Phase 5
2. **Phase: the word, and what the operator reads** -- the leaf, both list keys, the JSON key, the columns, the label, the gauge that is pushed at each change, the texts of the reports and logs, the interface check, and all matches of `show bfd | limit address` (AC-1 to AC-5)
   - Tests: `TestBFDSessionNamesNetworkInstance`, `TestSessionsGaugeFollowsEachChange`, `TestSnapshotSortsByInstance`, `TestLimitAddressListsEachSession`, `ni-bfd-old-word-refused`, `ni-bfd-session`, `ni-bfd-start-refused`, `bfd-metrics`
   - Verify: a search for the leaf, the key and the label with the old word finds only the three other formats that the census names
3. **Phase: a silent peer** -- the sequence number is forgotten after two Detection Times, in every session (AC-22). It needs nothing of the other phases, and Phase 4 needs it
   - Tests: `TestAuthSeqKnownEndsAfterSilence`, `TestDroppedPacketsDoNotHoldTheWindow`, `bfd-auth-silent-peer`
   - Verify: the gap of RFC5880-6.8.1-13 is gone from the summary, and its tests have a discrimination record
4. **Phase: the loop keeps its sessions** -- the look at a deletion, the transport with replaceable sockets, the loop with no socket, the end of the kept requests, the end of an empty loop, one allocator of discriminators (AC-7 to AC-10, AC-12, AC-15, AC-18, AC-20, AC-21)
   - Tests: `TestFollowerLearnsOfADeletedDevice`, `TestOnlyARegisteredLinkStartsALook`, `TestInstanceLoopKeepsItsClients`, `TestAuthenticatedSessionOutlivesItsDevice`, `TestClientGetsSessionWithoutDevice`, `TestLoopWithoutSocketIsQuiet`, `TestSocketReplacementWhileSending`, `TestFailedReplacementIsTriedAgain`, `TestLastSessionEndsInstanceLoop`, `TestDiscriminatorsAreUniqueOverLoops`, `TestOwnProcessFollowsTheDevice`, `ni-bfd-session`, `ni-bfd-auth-device`, `bfd-network-instance-auth-bird`
   - Verify: the interop scenarios of BFD that exist are green. `ze-test-judge` judged each changed expectation
5. **Phase: the static next hop** -- the block `bfd` in the route list of an instance, the instance in the request, the end of D-1, the rename, the messages, the new code, the public pages (AC-6, AC-11, AC-13, AC-14, AC-16, AC-17). Its prerequisite `spec-yang-feature-opt-in-missing-build-refusal` closed 2026-12-27
   - Tests: the red tests of Phase 1, `TestInstanceRenameMovesBFDSession`, `TestInstanceProfileRefusalNamesInstance`, `TestRefusedBFDSessionIsReported`, `ni-static-refused`, `ni-bfd-rename`, `bfd-network-instance-frr`
   - Verify: `ni-bfd-clients` is green on Linux
6. **Phase: an interface of the default instance that is made again** -- only with C-2 (a) (AC-19)
   - Tests: `TestDefaultLoopFollowsItsInterface`, `bfd-default-interface-remade`
   - Verify: a default loop with no interface has the same sockets before and after

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | The key and the discriminator of a session are the same before and after the device changes. The request is not completed again from the links of that moment |
| Naming | `network-instance` in the configuration and the JSON, `network_instance` in the metrics, "network instance red" in a sentence |
| Data flow | No client has a retry. BFD does not know which client asked |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, and every warning names `doctor-bfd-instance-loop` or `doctor-static-bfd-untracked` |
| Rule: locks | No socket is closed while a lock is held that a send or a receiver needs (R-1). The lock of the allocator is a leaf: a loop takes it while it holds its own lock, and nothing is locked under it |
| Rule: a number of a session | The allocator gets a discriminator back when the session is removed, or when its loop ends, and not when its last client releases it |
| Rule: no socket, no signature | The loop asks its transport for a socket before it builds a packet, control and echo. Otherwise the sequence number moves without a packet |
| Rule: default instance | A configuration with no instance opens the same sockets and sends the same packets as before |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| The new word everywhere | a search for the leaf, the key and the label with the old word in `internal/component/bfd`, `test` and `docs` |
| D-1 is gone | a search for `refuseInstanceBFD` finds nothing |
| The sessions stay | `TestInstanceLoopKeepsItsClients`, and `ni-bfd-session` with the same discriminator |
| A silent peer comes back | `bfd-auth-silent-peer`, `bfd-network-instance-auth-bird` |
| Prometheus without the CLI | `bfd-metrics`, and a search for `refreshSessionsGauge` finds nothing |
| Static in an instance has BFD | `ni-bfd-clients`, `bfd-network-instance-frr` |
| The pages | each row of `### Public Pages` changed in its phase |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Separation of instances | A packet that arrives in `red` can never change a session of `default` with the same peer address. The socket decides, and also for a packet with the discriminator of the other session |
| Never a fall back | When the device of `red` is absent, no socket of `red` opens without a device. It has no socket at all |
| Replay | The window ends only after two Detection Times with no accepted packet. While a peer is heard, an old packet is still refused. After the silence two attacks are possible, and RFC 5880 §9 allows this window. A recording has right digests: played in order, it can bring the session Up with a dead peer and keep the real peer out while it runs (R-9). A forged packet can set a wrong number, which each tick clears again (R-10, D-14). Check that `Verify` never clears the number, and that a packet that fails its digest never counts as heard |
| Resource use | A device that is made again many times leaves no socket and no goroutine behind |
| Fail open | A next hop leaves the route when static reads that its session is not Up. Two cases use it without a session that is Up: the moment before the first state is read, as in `default` today, and AC-17, which warns |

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

- The instance is part of the key of a loop. So most of "a session follows its client" was there already, and only the client did not say its name.
- An absent device is a state of the socket and not of the session. When the design says it that way, the wait of a configured session, the wait of a client and the return of a device are one case.
- A session that is replaced hides what a long-lived one owes. The gap in the replay window was there for each cut cable, and the new session at a new device covered it.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/key-omits-a-fact-the-builder-uses.md` | 2026-10-13 | `SessionDetail` answers one of several sessions with one peer address |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Replace the sockets and keep the loop | Clients ask again; BFD asks for them | "Keep the session, or make a new one" above. RFC 5880 asks to keep the state, no client changes, and a client has the right state while the device is absent |
| A next hop with BFD is not used while its VRF has no device | Use it without BFD until the device is back | RFC 5882 §5 answers it (RFC5882-5-1): a session that is not Up withdraws the static route. The route could not forward either |
| The follower looks at `created` and `down` of a registered name | A clock beside the bus; a new event | One subscription more, and each user of the follower gets it. The clock of at most 1 minute stays for a process with no bus |
| The silence counts from the last accepted packet | From the last packet that arrived | A dropped packet would otherwise hold the session Down for ever, and somebody else could send it |
| The gauge is pushed when a session is made, changes or goes | At a scrape; at a snapshot | The metrics of Ze are pushed, also from a plugin in its own process |
| The names inside the Go code keep `VRF` where no operator sees them | Rename each field of the BFD API | The API is used in BGP and OSPF, where other sessions work now. An operator sees no difference |
| `show bfd \| limit address` lists all matches | Refuse as ambiguous; add `limit network-instance` | The row has the instance, so the operator can tell them apart. No new filter is needed |
| One allocator of discriminators for all loops, with a lock that is a leaf below the lock of a loop | A range for each loop | RFC 5880 asks for unique values in the system. A range needs a limit on the number of loops. A released session keeps its number until it is removed, because its peer still sends to it |
| Static routes use `bfd { profile <name>; }`, and this child waits for the spec that brings it | Convert static here; accept `bfd-profile` in an instance first | The conversion reaches some 25 files and the schema of a build without BFD, and a release spec owns it. To accept the old form in a new place would go against the decision of 2026-11-24 |
| `show network instance red bfd` is not here | Build the form for BFD now | The parent gives the command forms of BFD to no child. `show bfd` lists each instance, as `show rib static` does |

## Known Limitations

- A commit that gives a running loop another interface, or changes `bind-v6`, still needs a restart. `plan/post-release/features/spec-doctor-coverage-13-routing-protocols.md` owns that, and can use the replaceable sockets of this child.
- BGP peers and OSPF interfaces in an instance: 4e-2 and 4f of the parent.
- A static plugin or a BFD plugin in a process of its own: a client reaches BFD only in the same process, in every instance. This is the boundary of today.
- `SessionRoute`, which the hub gives to a plugin that checks a commit, keeps its key `vrf`. The field is not only the name of an instance: `resolveVRFName` in `internal/component/iface/verify_risk.go` writes the number of the routing table when no instance has it. No operator sees the field, and `spec-commit-verify-risk-protocol` (closed in 35c350435a) owns the message.
- The first `bfd.XmitAuthSeq` of a session is 0 or the stored number, and not random (RFC5880-6.8.1-11, a gap that the summary records). This design does not depend on it, because a kept session does not start again.

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code: RFC 5880 §6.3 at the allocator, RFC 5880 §6.8.1 where the sequence number is forgotten and where the sockets are replaced, and RFC 5882 §5 where a next hop is held down.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 5880 §6.3 | Any two sessions of one Ze: their local discriminators differ | None: no option chooses a discriminator | `TestDiscriminatorsAreUniqueOverLoops` | None, because there is no option |
| RFC 5880 §6.8.1, `bfd.AuthSeqKnown` | Each session with an authentication that counts: zero after a silence of two Detection Times | A simple password has no number, and the stored number of Ze for a meticulous session stays | `TestAuthSeqKnownEndsAfterSilence`, `bfd-auth-silent-peer` | The tests of the simple password and of the stored number that exist |
| RFC 5880 §6.8.1, the state of a session | A new VRF device keeps the state of each session | None | `TestInstanceLoopKeepsItsClients` | None, because there is no option |
| RFC 5882 §5 | A next hop with BFD whose session is not Up is taken out of the route | A next hop without BFD is used without a session (RFC5882-5-2) | `TestClientGetsSessionWithoutDevice`, `ni-bfd-clients` | `ni-static`, which has no BFD |
| RFC 5882 §4.4 | Two clients in one instance with one remote system share a session | A client that names another local address than a pinned one | `ni-bfd-clients` | The tests of `sharesSession` that exist |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-22 all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches, with `./le test functional plugin`, `./le test functional parse` and `./le test functional reload` for the `.ci` files above. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Phase 2 (`935e12f606`, `49dc573108`):** Renamed BFD's `vrf` leaf and session list keys to `network-instance` in `internal/component/bfd/yang/ze-bfd-conf.yang`, config parsing (`internal/component/bfd/config.go`), interface-use check (`internal/component/bfd/register_interface_use.go`), JSON/CLI columns (`internal/component/bfd/api/snapshot.go`, `internal/component/bfd/cmd/bfd.go`), and Prometheus label `network_instance` (`internal/component/bfd/metrics.go`). Replaced snapshot-driven `refreshSessionsGauge` with push-on-change `MetricsHook` callbacks (`OnSessionAdded`, `OnStateChange`, `OnSessionRemoved`). Changed `pluginService.SessionDetail` (`internal/component/bfd/bfd.go`) and `handleShowBFD` (`internal/component/bfd/cmd/bfd.go`) to return all matching sessions across loops and links for `show bfd | limit address <peer>`, closing journal row `2026-10-13` in `plan/journal/key-omits-a-fact-the-builder-uses.md`.
- **Phase 3 (`34f1a5540f`):** Closed `RFC5880-6.8.1-13` by resetting `bfd.AuthSeqKnown` in `Machine.CheckDetection` (`internal/component/bfd/session/timers.go`) via `SeqState.Clear` (`internal/component/bfd/auth/meticulous.go`) when two Detection Times elapse since the last accepted packet (dropped/forged packets do not extend the window). Added `standards/rfc/discrimination/rfc5880/RFC5880-6.8.1-13.json`, unit tests (`internal/component/bfd/engine/rfc5880_silent_peer_test.go`), and functional test `test/plugin/bfd-auth-silent-peer.ci`.
- **Phase 4 (`5840137bfe`, `14b494bc6b`):** Extended `vrffollow.Follower` (`internal/core/vrffollow/follower.go`, `Register`) to also trigger looks on `down` events for any registered link name. Added `transport.Replaceable` (`internal/component/bfd/transport/replaceable.go`), loop socket replacement (`internal/component/bfd/engine/sockets.go`), silent behavior when a loop has no socket (`internal/component/bfd/engine/loop.go`, `echo.go`), and a shared system-wide discriminator allocator (`internal/component/bfd/engine/discriminators.go`). Loops now survive VRF device deletion/recreation with their sessions, client subscriptions, and discriminators intact (`internal/component/bfd/reopen.go`, `bfd.go`, `problems.go`). Added `bfd-network-instance-auth-bird` interop scenario and `test/plugin/ni-bfd-auth-device.ci`.
- **Phase 5 (`7c17f17c4b`, `32c8f69fd4`, `74baae8619`):** Removed `refuseInstanceBFD` (`internal/plugins/static/instance.go`), threaded `rs.route.NetworkInstance` into `setupBFDLocked` (`internal/plugins/static/inject.go`), included `NetworkInstance` in `routesEqual` (`internal/plugins/static/diff.go`) when a route uses BFD so renames move BFD sessions cleanly, updated `checkBFDProfiles` (`internal/plugins/static/register.go`) to name the network instance in refusal paths, and registered `doctor-static-bfd-untracked` (`internal/plugins/static/register_doctor_codes.go`, `doctor.go`). Promoted `test/plugin/ni-static-bfd-clients.ci` and `test/reload/ni-bfd-rename.ci`, and added `bfd-network-instance-frr` interop scenario.
- **Phase 6 (`c4ea9e31a1`):** Per C-2 = (a), registered interface-bound default-instance BFD loops with `vrffollow.Follower` (`internal/component/bfd/bfd.go`, `reopen.go`) so sockets follow recreated interfaces without restarting Ze, keeping unbound default loops untouched. Added `test/plugin/bfd-default-interface-remade.ci`.

### Bugs Found/Fixed
- **Interop FRR release-state race (`32c8f69fd4`):** `bfd-network-instance-frr` control reload check initially expected FRR to show `down` immediately, while RFC 5880 Section 6.8.1 holds a released session in `admin-down` for one Detection Time. Fixed in `internal/le/interoplab/bgp/check_bfd_network_instance_frr.go` with unit coverage in `check_bfd_network_instance_frr_test.go`.
- **Shared `/run/netns` mount propagation (`14b494bc6b`):** Linux functional tests creating network namespaces needed `/run/netns` mounted shared before the first test namespace. Fixed in `internal/test/runner/netns_linux.go` with unit coverage in `netns_linux_test.go`.
- **Stale refusal prose in `docs/architecture/config/syntax.md` (Commit A):** Closure review found the `network (network instances)` section still stated "A `bfd` block and an interface outside the instance are refused." Updated to match Phase 5 (`A bfd block opens a single-hop BFD session in the instance; an interface outside the instance (or naming an instance) is refused`).

### Documentation Updates
- Architecture docs updated: `docs/architecture/bfd.md` (loop/socket replacement, `network-instance` lookup key, per-instance sharing), `docs/architecture/static-routes.md` (BFD in named instances, rename re-apply), `docs/architecture/config/syntax.md` (`network-instance` refusal and multikey examples, plus static `bfd` sentence in Commit A), `docs/architecture/doctor-and-health-checks.md` (`doctor-bfd-instance-loop`, `doctor-static-bfd-untracked`), `docs/architecture/testing/interop.md`, `docs/architecture/testing/qemu-integration.md`, `internal/core/README.md`.
- RFC summaries and artifacts updated: `standards/rfc/short/rfc5880.md` (`RFC5880-6.8.1-13` closed, `RFC5880-6.3-1` and `RFC5880-6.8.1-14` evidence added), `standards/rfc/short/rfc5882.md` (per-instance sharing), plus discrimination/audit JSON files under `standards/rfc/{audit,discrimination}/rfc588{0,1,2}/`.
- `./le doc check all`: 0 errors in any file/anchor touched by `vrf-4d-bfd` (8233 code paths, 1072 packages, 535 website source links checked; only unrelated sandbox read errors on `../wiki` and `../gh-pages`, unrelated `dataplane-features.md` drift, and 2 unrelated journal `CAPTURE UNRESOLVED` lines).
- Public pages updated (matching every row of `### Public Pages`):
  - `features/network-instance.md`, `features/static-routes.md`: updated in `7c17f17c4b` (removed static BFD gap, added evidence).
  - `features/bfd-liveness-detection.md`: updated in `5840137bfe`, `7c17f17c4b` (new interop scenarios).
  - `docs/guide/bfd.md`: updated in `935e12f606`, `34f1a5540f`, `5840137bfe`, `c4ea9e31a1`.
  - `docs/guide/network-instances.md`: updated in `935e12f606`, `7c17f17c4b`.
  - `docs/guide/static-routes.md`: updated in `7c17f17c4b`.
  - `docs/guide/health-checks.md`: updated in `5840137bfe`, `7c17f17c4b`.
  - `docs/guide/config-editor.md`: updated in `935e12f606`.
  - `website/compare/nos.md`: updated in `7c17f17c4b`.
  - Website-only (`website/use-cases/`, `website/faq/`, `website/guides/`): verified none stale (`website/use-cases/igp-edge/index.md` read in full; no BFD VRF claims).
  - Fragment `website/changes/fragments/vrf-4d-bfd.md` added in Commit A; `checked:` pages read in full and confirmed accurate: `website/compare/nos/routing.md`, `website/use-cases/igp-edge/index.md`, `docs/guide/command-reference.md`, `docs/guide/policy-routing.md`.
- Wiki pages left behind until the next wiki sync: `../wiki/bfd.md`, `../wiki/static-routes.md`, `../wiki/health-checks.md`.

### Deviations from Plan
- **Functional test filename (`ni-static-bfd-clients.ci` vs `ni-bfd-clients.ci`):** Promoted as `test/plugin/ni-static-bfd-clients.ci` (`74baae8619`) rather than `test/plugin/ni-bfd-clients.ci` because `spec-vrf-4f-ospf-in-an-instance` (closed in `e6877b25ee`) owns `test/plugin/ni-bfd-clients.ci` for OSPF+BGP clients. Coverage of AC-5..AC-9, AC-11, AC-14, and AC-15 is unchanged and complete.
- **Linux metrics split (`test/plugin/ni-bfd-metrics.ci`):** Added `test/plugin/ni-bfd-metrics.ci` alongside `test/plugin/bfd-metrics.ci` so the Linux VRF `network_instance="red"` gauge case runs on Linux QEMU while `bfd-metrics.ci` stays portable on macOS and Linux.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 5 left one sentence in `docs/architecture/config/syntax.md` (`network (network instances)`) claiming a `bfd` block on a static next hop inside a named network instance is refused. | Phase 5 lifted `refuseInstanceBFD` and enabled `bfd { profile <name>; }` on static next hops in named network instances. | Inline `/ze-review` Design-Documents check at closure. | Repaired `docs/architecture/config/syntax.md` in Commit A. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. One word (`vrf` -> `network-instance`, no alias) | Done | `internal/component/bfd/yang/ze-bfd-conf.yang`, `config.go`, `api/snapshot.go`, `cmd/bfd.go`, `metrics.go`, `register_interface_use.go` | `935e12f606` |
| 2. Session runs in the instance of its client (static next hop; D-1 lifted) | Done | `internal/plugins/static/inject.go` (`setupBFDLocked`), `instance.go`, `diff.go` (`routesEqual`), `register.go` (`checkBFDProfiles`), `doctor.go` | `7c17f17c4b` |
| 3. Client keeps its session when VRF device is deleted/recreated | Done | `internal/core/vrffollow/follower.go` (`Register`), `internal/component/bfd/transport/replaceable.go`, `engine/sockets.go`, `reopen.go` (`openOnDevice`), `engine/discriminators.go` | `5840137bfe` |
| Silent-peer auth sequence reset (RFC5880-6.8.1-13) | Done | `internal/component/bfd/session/timers.go` (`CheckDetection`), `internal/component/bfd/auth/meticulous.go` (`SeqState.Clear`) | `34f1a5540f` |
| C-2 (a): default-instance interface-bound loop follows recreated interface | Done | `internal/component/bfd/bfd.go`, `internal/component/bfd/reopen.go` (`openOnDevice`) | `c4ea9e31a1` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestBFDSessionNamesNetworkInstance`, `test/plugin/ni-bfd-session.ci` | `935e12f606` |
| AC-2 | Done | `TestBFDSessionNamesNetworkInstance`, `test/parse/ni-bfd-old-word-refused.ci` | `935e12f606` |
| AC-3 | Done | `TestSnapshotSortsByInstance`, `internal/component/bfd/cmd/bfd_test.go` | `935e12f606` |
| AC-4 | Done | `TestSessionsGaugeFollowsEachChange`, `test/plugin/bfd-metrics.ci`, `test/plugin/ni-bfd-metrics.ci` | `935e12f606` |
| AC-5 | Done | `TestLimitAddressListsEachSession`, `test/plugin/ni-static-bfd-clients.ci` | `935e12f606`, `74baae8619` |
| AC-6 | Done | `TestClientSessionFollowsInstance`, `test/plugin/ni-static-bfd-clients.ci`, `bfd-network-instance-frr` | `7c17f17c4b`, `74baae8619` |
| AC-7 | Done | `TestFollowerLearnsOfADeletedDevice`, `TestInstanceLoopKeepsItsClients`, `TestClientGetsSessionWithoutDevice`, `test/plugin/ni-static-bfd-clients.ci` | `5840137bfe`, `74baae8619` |
| AC-8 | Done | `TestInstanceLoopKeepsItsClients`, `test/plugin/ni-bfd-session.ci`, `test/plugin/ni-static-bfd-clients.ci`, `bfd-network-instance-frr` | `5840137bfe`, `74baae8619` |
| AC-9 | Done | `TestLoopWithoutSocketIsQuiet`, `test/plugin/ni-bfd-auth-device.ci`, `test/plugin/ni-static-bfd-clients.ci` | `5840137bfe`, `74baae8619` |
| AC-10 | Done | `TestFailedReplacementIsTriedAgain` | `5840137bfe` |
| AC-11 | Done | `TestBFDSectionAppliesAfterInstanceDevice`, `test/plugin/ni-static-bfd-clients.ci` | `935e12f606`, `74baae8619` |
| AC-12 | Done | `TestLastSessionEndsInstanceLoop`, `test/reload/ni-bfd-rename.ci` | `5840137bfe`, `74baae8619` |
| AC-13 | Done | `TestInstanceRenameMovesBFDSession`, `test/reload/ni-bfd-rename.ci` | `7c17f17c4b`, `74baae8619` |
| AC-14 | Done | `test/plugin/ni-static-bfd-clients.ci`, `internal/component/bfd/rfc5882_vrf_shared_key_test.go` | `74baae8619` |
| AC-15 | Done | `TestDiscriminatorsAreUniqueOverLoops`, `test/plugin/ni-static-bfd-clients.ci` | `5840137bfe`, `74baae8619` |
| AC-16 | Done | `TestInstanceProfileRefusalNamesInstance`, `test/parse/ni-static-refused.ci` | `7c17f17c4b` |
| AC-17 | Done | `TestRefusedBFDSessionIsReported` | `7c17f17c4b` |
| AC-18 | Done | `TestOwnProcessFollowsTheDevice` | `5840137bfe` |
| AC-19 | Done | `TestDefaultLoopFollowsItsInterface`, `test/plugin/bfd-default-interface-remade.ci` | `c4ea9e31a1` |
| AC-20 | Done | `TestAuthenticatedSessionOutlivesItsDevice`, `test/plugin/ni-bfd-auth-device.ci`, `bfd-network-instance-auth-bird` | `5840137bfe` |
| AC-21 | Done | `TestAuthenticatedSessionOutlivesItsDevice` | `5840137bfe` |
| AC-22 | Done | `TestAuthSeqKnownEndsAfterSilence`, `TestDroppedPacketsDoNotHoldTheWindow`, `test/plugin/bfd-auth-silent-peer.ci` | `34f1a5540f` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestClientSessionFollowsInstance` | Done | `internal/plugins/static/instance_bfd_test.go` | PASS (Mac unit run) |
| `TestBFDSectionAppliesAfterInstanceDevice` | Done | `internal/component/plugin/server/reload_bfd_instance_order_test.go` | PASS (`935e12f606`) |
| `TestBFDSessionNamesNetworkInstance` | Done | `internal/component/bfd/network_instance_word_test.go` | PASS (`935e12f606`) |
| `TestSessionsGaugeFollowsEachChange` | Done | `internal/component/bfd/sessions_gauge_test.go` | PASS (`935e12f606`) |
| `TestSnapshotSortsByInstance` | Done | `internal/component/bfd/network_instance_word_test.go` | PASS (`935e12f606`) |
| `TestLimitAddressListsEachSession` | Done | `internal/component/bfd/network_instance_word_test.go` | PASS (`935e12f606`) |
| `TestAuthSeqKnownEndsAfterSilence` | Done | `internal/component/bfd/engine/rfc5880_silent_peer_test.go` | PASS (`34f1a5540f`) |
| `TestDroppedPacketsDoNotHoldTheWindow` | Done | `internal/component/bfd/engine/rfc5880_silent_peer_test.go` | PASS (`34f1a5540f`) |
| `TestFollowerLearnsOfADeletedDevice` | Done | `internal/core/vrffollow/follower_test.go` | PASS (`5840137bfe`) |
| `TestOnlyARegisteredLinkStartsALook` | Done | `internal/core/vrffollow/follower_test.go` | PASS (`5840137bfe`) |
| `TestInstanceLoopKeepsItsClients` | Done | `internal/component/bfd/rfc5880_instance_sockets_test.go` | PASS (`5840137bfe`) |
| `TestAuthenticatedSessionOutlivesItsDevice` | Done | `internal/component/bfd/engine/rfc5880_sockets_test.go` | PASS (`5840137bfe`) |
| `TestClientGetsSessionWithoutDevice` | Done | `internal/component/bfd/rfc5880_instance_sockets_test.go` | PASS (`5840137bfe`) |
| `TestLoopWithoutSocketIsQuiet` | Done | `internal/component/bfd/engine/rfc5880_sockets_test.go` | PASS (`5840137bfe`) |
| `TestSocketReplacementWhileSending` | Done | `internal/component/bfd/engine/rfc5880_sockets_test.go` | PASS (`5840137bfe`) |
| `TestFailedReplacementIsTriedAgain` | Done | `internal/component/bfd/rfc5880_instance_sockets_test.go` | PASS (`5840137bfe`) |
| `TestLastSessionEndsInstanceLoop` | Done | `internal/component/bfd/rfc5880_instance_sockets_test.go` | PASS (`5840137bfe`) |
| `TestDiscriminatorsAreUniqueOverLoops` | Done | `internal/component/bfd/engine/rfc5880_sockets_test.go` | PASS (`5840137bfe`) |
| `TestInstanceRenameMovesBFDSession` | Done | `internal/plugins/static/instance_bfd_test.go` | PASS (Mac unit run) |
| `TestInstanceProfileRefusalNamesInstance` | Done | `internal/plugins/static/instance_bfd_test.go` | PASS (Mac unit run; `ze-test-judge` `c9e06ea1` APPROVE) |
| `TestRefusedBFDSessionIsReported` | Done | `internal/plugins/static/instance_bfd_test.go` | PASS (Mac unit run) |
| `TestOwnProcessFollowsTheDevice` | Done | `internal/component/bfd/instance_device_missing_test.go` | PASS (`5840137bfe`) |
| `TestDefaultLoopFollowsItsInterface` | Done | `internal/component/bfd/default_loop_device_test.go` | PASS (`c4ea9e31a1`) |
| `ni-static-bfd-clients` | Changed | `test/plugin/ni-static-bfd-clients.ci` | Named distinct from 4f's `ni-bfd-clients.ci`; 3/3 PASS |
| `ni-bfd-session` | Done | `test/plugin/ni-bfd-session.ci` | PASS (29.7s on `32c8f69fd4`) |
| `ni-bfd-auth-device` | Done | `test/plugin/ni-bfd-auth-device.ci` | PASS (`5840137bfe`) |
| `bfd-auth-silent-peer` | Done | `test/plugin/bfd-auth-silent-peer.ci` | PASS (`34f1a5540f`) |
| `ni-bfd-start-refused` | Done | `test/plugin/ni-bfd-start-refused.ci` | PASS (`935e12f606`) |
| `ni-bfd-old-word-refused` | Done | `test/parse/ni-bfd-old-word-refused.ci` | PASS (`935e12f606`) |
| `ni-static-refused` | Done | `test/parse/ni-static-refused.ci` | PASS (3.6s on `32c8f69fd4`; `ze-test-judge` APPROVE) |
| `ni-bfd-rename` | Done | `test/reload/ni-bfd-rename.ci` | 3/3 PASS (`74baae8619`) |
| `bfd-metrics` + `ni-bfd-metrics` | Done | `test/plugin/bfd-metrics.ci`, `test/plugin/ni-bfd-metrics.ci` | PASS (`935e12f606`) |
| `bfd-default-interface-remade` | Done | `test/plugin/bfd-default-interface-remade.ci` | PASS (`c4ea9e31a1`) |
| `bfd-network-instance-frr` | Done | `test/interop/scenarios/bfd-network-instance-frr` | PASS (1m27s on `32c8f69fd4`) |
| `bfd-network-instance-auth-bird` | Done | `test/interop/scenarios/bfd-network-instance-auth-bird` | PASS (2m13s on `32c8f69fd4`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/bfd/...` | Done | Word rename, push metrics, replaceable sockets, shared discriminators, default interface follow |
| `internal/core/vrffollow/follower.go` | Done | Watches `created` and `down` events for any registered link name |
| `internal/plugins/static/...` | Done | Instance-scoped BFD client requests, rename move, refusal path, `doctor-static-bfd-untracked` |
| `internal/test/fixture/...` & `internal/test/runner/netns_linux.go` | Done | `bfd_row_fixture.go`, `bfd_fixture_silent_peer.go`, `plugin_fixture_03_bfd.go`, shared `/run/netns` |
| `internal/le/interoplab/bgp/...` & `test/interop/scenarios/bfd-network-instance-{frr,auth-bird}/` | Done | Both new interop scenarios registered and green |
| `docs/...`, `features/...`, `standards/rfc/...`, `website/compare/nos.md`, `website/changes/fragments/vrf-4d-bfd.md`, `plan/journal/key-omits-a-fact-the-builder-uses.md` | Done | All planned doc, RFC, comparison, journal, and news updates complete |

### Audit Summary
- **Total items:** 68 (5 task requirements + 22 ACs + 35 tests + 6 planned file areas)
- **Done:** 67
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`test/plugin/ni-static-bfd-clients.ci` naming deviation from `ni-bfd-clients.ci`, documented in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 1. One word (`network-instance` in config, JSON, CLI, Prometheus, docs; old word `vrf` refused) | functional + unit | `TestBFDSessionNamesNetworkInstance`, `TestSessionsGaugeFollowsEachChange`, `TestSnapshotSortsByInstance`, `TestLimitAddressListsEachSession` PASS; `test/parse/ni-bfd-old-word-refused.ci`, `test/plugin/bfd-metrics.ci`, `test/plugin/ni-bfd-metrics.ci`, `test/plugin/ni-bfd-session.ci` (PASS 29.7s on `32c8f69fd4`) |
| 2. A session runs in the instance of its client (static next-hop BFD in named VRF) | interop + functional + unit | `bfd-network-instance-frr` (real FRR 10.7.1, table 1001 withdrawal/recovery + control reload) PASS 1m27s on `32c8f69fd4`; `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS (22.9s, 21.4s, 21.4s); `test/reload/ni-bfd-rename.ci` 3/3 PASS (31.7s, 34.1s, 35.8s); `test/parse/ni-static-refused.ci` PASS 3.6s; `internal/plugins/static` unit suite PASS 1.5s |
| 3. A client keeps its session when the VRF device is deleted and recreated (preserving discriminator and subscription) | interop + functional + unit | `bfd-network-instance-frr` PASS 1m27s (preserves `local-discriminator` across VRF delete/recreate); `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS; `test/plugin/ni-bfd-session.ci` PASS 29.7s; `TestInstanceLoopKeepsItsClients`, `TestSocketReplacementWhileSending`, `TestDiscriminatorsAreUniqueOverLoops` PASS |
| Silent-peer auth sequence reset (RFC5880-6.8.1-13) and authenticated VRF survival | interop + functional + unit | `bfd-network-instance-auth-bird` (real BIRD 3.4.1, Meticulous Keyed SHA1 across VRF delete + >2 Detection Times + recreate) PASS 2m13s on `32c8f69fd4`; `test/plugin/bfd-auth-silent-peer.ci` and `test/plugin/ni-bfd-auth-device.ci` PASS; `TestAuthSeqKnownEndsAfterSilence` and `TestDroppedPacketsDoNotHoldTheWindow` PASS |
| C-2 (a): default-instance interface-bound loop follows recreated interface | functional + unit | `TestDefaultLoopFollowsItsInterface` PASS (`c4ea9e31a1`); `test/plugin/bfd-default-interface-remade.ci` PASS (`c4ea9e31a1`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none -- every in-scope item for `spec-vrf-4d-bfd` is complete. Out-of-scope follow-ups named in Known Limitations (BGP/OSPF BFD clients in named instances, reload interface/bind-v6 change on a running loop) are already owned by their existing specs | Out of scope for child 4d | `plan/post-release/features/spec-vrf-4e-2-bgp-vrf-engine.md`, `spec-vrf-4f-ospf-in-an-instance` (closed in `e6877b25ee`), `plan/post-release/features/spec-doctor-coverage-13-routing-protocols.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrf-4d-bfd-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` |
| `./le spec review check` | `review_gate: OK (117 code files, clean, hashes match tmp/review/vrf-4d-bfd-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents, 7-Q `docs/contributing/ze-go-style.md` pass (`./le go style check`: 19/19 OK), RFC compliance, spec audit (`/ze-review-spec`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | NOTE | Stale refusal sentence claimed a `bfd` block on a static next hop inside a named network instance is refused | `docs/architecture/config/syntax.md` (`network (network instances)`) | Updated in Commit A to state `bfd` opens a single-hop BFD session in the instance |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bfd/engine/discriminators.go`, `sockets.go`, `transport/replaceable.go` | Yes | `ls -la`: 2502 B, 4278 B, 4254 B |
| `internal/component/bfd/{default_loop_device,network_instance_word,rfc5880_instance_sockets,sessions_gauge}_test.go` | Yes | `ls -la`: 13490 B, 5883 B, 15363 B, 5881 B |
| `internal/component/bfd/engine/rfc5880_{silent_peer,sockets}_test.go` | Yes | `ls -la`: 10370 B, 19614 B |
| `internal/component/bfd/transport/udp_egress_reread{,_linux}_test.go` | Yes | `ls -la`: 3571 B, 1043 B |
| `internal/component/plugin/server/reload_bfd_instance_order_test.go` | Yes | `ls -la`: 3054 B |
| `internal/plugins/static/instance_bfd_test.go` | Yes | `ls -la`: 18790 B |
| `internal/test/fixture/{bfd_fixture_silent_peer,bfd_row_fixture,bfd_row_fixture_test}.go` | Yes | `ls -la`: 8014 B, 6860 B, 3405 B |
| `internal/le/interoplab/bgp/{check,register}_bfd_network_instance_{auth,frr}*.go` | Yes | `ls -la`: all 6 files present (440 B to 10996 B) |
| `test/interop/scenarios/bfd-network-instance-{frr,auth-bird}/*` | Yes | `ls -la`: `frr.conf` (105 B), `ze.conf` (692 B), `ze-reload.conf` (527 B); `bird.conf` (621 B), `ze.conf` (698 B) |
| `test/plugin/{ni-static-bfd-clients,ni-bfd-session,ni-bfd-auth-device,bfd-auth-silent-peer,ni-bfd-start-refused,bfd-metrics,ni-bfd-metrics,bfd-default-interface-remade}.ci`, `test/parse/{ni-bfd-old-word-refused,ni-static-refused}.ci`, `test/reload/ni-bfd-rename.ci` | Yes | `ls -la`: all 11 `.ci` files present (684 B to 9115 B) |
| `standards/rfc/discrimination/rfc5880/RFC5880-6.8.1-13.json`, `website/changes/fragments/vrf-4d-bfd.md` | Yes | `ls -la`: 1453 B; fragment created in Commit A |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-3 | `network-instance` in YANG, JSON, CLI, refusal of `vrf` | `internal/component/bfd/network_instance_word_test.go` (`TestBFDSessionNamesNetworkInstance`, `TestSnapshotSortsByInstance`); Linux QEMU `test/parse/ni-bfd-old-word-refused.ci` PASS 1.0s, `test/plugin/ni-bfd-start-refused.ci` PASS 11.1s, `test/plugin/ni-bfd-session.ci` PASS 29.7s |
| AC-4 | `ze_bfd_sessions{network_instance=...}` pushed live without `show bfd` | `rg -n "refreshSessionsGauge" internal/ cmd/ pkg/` = 0 hits; `internal/component/bfd/sessions_gauge_test.go` (`TestSessionsGaugeFollowsEachChange`); Linux QEMU `test/plugin/bfd-metrics.ci` PASS 8.9s, `test/plugin/ni-bfd-metrics.ci` PASS 8.7s |
| AC-5 | `show bfd \| limit address <peer>` returns all matching sessions | `internal/component/bfd/bfd.go` (`pluginService.SessionDetail` returns `[]api.SessionState`); `TestLimitAddressListsEachSession`; `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS |
| AC-6, AC-11, AC-14 | Static next-hop BFD in named VRF, single-commit ordering, per-instance session sharing | `rg -n "refuseInstanceBFD" internal/ cmd/ pkg/` = 0 hits; `internal/plugins/static/inject.go` (`setupBFDLocked`); `TestClientSessionFollowsInstance` PASS; `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS; `bfd-network-instance-frr` PASS 1m27s |
| AC-7..AC-10, AC-15, AC-18 | Sessions outlive VRF delete/recreate, quiet without socket, backoff retry, unique discriminators, own-process clock | `internal/core/vrffollow/follower.go` (`Register`), `internal/component/bfd/reopen.go` (`openOnDevice`), `engine/discriminators.go`, `engine/sockets.go`, `transport/replaceable.go`; `bfd-network-instance-frr` PASS 1m27s; `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS |
| AC-12, AC-13 | Instance removal ends loop/warning; rename moves BFD session | `internal/plugins/static/diff.go` (`routesEqual` compares `NetworkInstance`); `TestInstanceRenameMovesBFDSession` PASS; `test/reload/ni-bfd-rename.ci` 3/3 PASS |
| AC-16, AC-17 | Refusal names `network instance <name> static route`; untracked BFD raises `doctor-static-bfd-untracked` | `internal/plugins/static/register.go` (`checkBFDProfiles`), `doctor.go`, `register_doctor_codes.go`; `TestInstanceProfileRefusalNamesInstance` & `TestRefusedBFDSessionIsReported` PASS; `test/parse/ni-static-refused.ci` PASS 3.6s |
| AC-19 | Default-instance interface-bound loop follows recreated interface | `internal/component/bfd/default_loop_device_test.go` (`TestDefaultLoopFollowsItsInterface`); Linux QEMU `test/plugin/bfd-default-interface-remade.ci` PASS 38.3s |
| AC-20..AC-22 | Silent peer auth reset after 2 Detection Times (RFC5880-6.8.1-13) and authenticated VRF survival | `internal/component/bfd/session/timers.go` (`CheckDetection`), `auth/meticulous.go` (`SeqState.Clear`); `bfd-network-instance-auth-bird` PASS 2m13s (real BIRD 3.4.1); Linux QEMU `test/plugin/bfd-auth-silent-peer.ci` PASS 8.8s, `test/plugin/ni-bfd-auth-device.ci` PASS 26.9s |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Commit with `bfd { profile fast; }` on static route in `red` -> `setupBFDLocked` -> `EnsureSession` -> loop of `red` | `test/plugin/ni-static-bfd-clients.ci` | Yes (read in full; 3/3 PASS on Linux QEMU `32c8f69fd4`) |
| `network-instance` leaf on configured BFD session -> `applyPinned` -> loop of `red` | `test/plugin/ni-bfd-session.ci` | Yes (read in full; PASS 29.7s on Linux QEMU `32c8f69fd4`) |
| Kernel deletes & recreates VRF device -> interface `down`/`created` -> `Follower` -> `openOnDevice` -> same loop/discriminator | `test/plugin/ni-static-bfd-clients.ci`, `test/plugin/ni-bfd-session.ci` | Yes (read in full; both PASS on Linux QEMU and `bfd-network-instance-frr` PASS 1m27s) |
| Silent authenticated peer -> loop tick -> `CheckDetection` -> `SeqState.Clear` | `test/plugin/bfd-auth-silent-peer.ci`, `test/plugin/ni-bfd-auth-device.ci` | Yes (read in full; plus `bfd-network-instance-auth-bird` PASS 2m13s) |
| `show bfd \| limit address <peer>` -> `handleShowBFD` -> `SessionDetail` over all loops | `test/plugin/ni-static-bfd-clients.ci` | Yes (read in full; asserts both `default` and `red` rows returned) |
| Prometheus scrape without `show bfd` -> `MetricsHook` -> `ze_bfd_sessions{network_instance=...}` | `test/plugin/bfd-metrics.ci`, `test/plugin/ni-bfd-metrics.ci` | Yes (read in full; both scrape `/metrics` directly without calling `show bfd`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestBFDSectionAppliesAfterInstanceDevice` (`reload_bfd_instance_order_test.go`) PASS; `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS |
| A-2 | confirmed | `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS; `test/plugin/ni-bfd-session.ci` PASS; `bfd-network-instance-frr` PASS 1m27s |
| A-3 | confirmed | Audited `Loop.transport` and `Loop.echoTransport` (`internal/component/bfd/engine/engine.go`, `sockets.go`); zero other transport references |
| A-4 | confirmed | `vrf_instance_test.go` and `network_instance_word_test.go` import `networkinstance` and pass |
| A-5 | confirmed | `bfd-network-instance-frr` PASS 1m27s on Linux Docker interop lab (`32c8f69fd4`) |
| A-6 | confirmed | `bfd-network-instance-auth-bird` PASS 2m13s with real BIRD 3.4.1 Meticulous Keyed SHA1 (`32c8f69fd4`) |
| A-7 | confirmed | `TestFollowerLearnsOfADeletedDevice` PASS; `test/plugin/ni-static-bfd-clients.ci` 3/3 PASS on Linux QEMU |
| A-8 | confirmed | `TestClientGetsSessionWithoutDevice` (`rfc5880_instance_sockets_test.go`) PASS with live first packet |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Architecture docs (`docs/architecture/{bfd,static-routes,config/syntax,doctor-and-health-checks}.md`) | Verified all 7 `departs` rows updated; repaired final stale sentence in `docs/architecture/config/syntax.md` (`network (network instances)`) in Commit A | Yes |
| User guides (`docs/guide/{bfd,static-routes,network-instances,health-checks,config-editor}.md`) | Read in full; match `network-instance`, push gauge, silent-peer reset, VRF device survival, static VRF BFD, and `doctor-static-bfd-untracked` | Yes |
| Feature declarations (`features/{network-instance,bfd-liveness-detection,static-routes}.md`) | Read in full; static BFD gap removed and new interop/functional evidence linked | Yes |
| RFC summaries (`standards/rfc/short/rfc588{0,2}.md`) & `./le rfc tree` | `RFC5880-6.8.1-13` closed (100/111 MUST proven, 0 proof pending); `rfc5882.md` per-instance sharing updated; `./le rfc check` owed by main thread | Yes |
| Comparison & checked public pages (`website/compare/nos.md`, `website/compare/nos/routing.md`, `website/use-cases/igp-edge/index.md`, `docs/guide/command-reference.md`, `docs/guide/policy-routing.md`) | Read in full; `website/compare/nos.md` updated in `7c17f17c4b`; all `checked:` pages verified accurate; `website/changes/fragments/vrf-4d-bfd.md` written | Yes |
| Owned journal row (`plan/journal/key-omits-a-fact-the-builder-uses.md`, row `2026-10-13`) | Updated `open:` -> `fixed:` in Commit A with commit `935e12f606`, symbols, and tests | Yes |
| No-update categories (wire format, SDK, new plugin/command/route metadata) | `git log --grep="Spec-work: vrf-4d-bfd" --name-only` confirms zero changes under `pkg/plugin/`, `internal/component/bfd/packet/`, or route metadata | Yes |
