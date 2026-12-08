# Spec: bgp-dynamic-group-md5-listener

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P0 |
| Subsystem | bgp |
| Release reason | Shipped-daemon defect in a feature Ze ships (BGP dynamic groups with TCP-MD5, RFC 2385): the password of a dynamic group is bound on no listen socket, so a neighbor in the group's range that sends no password is accepted and runs its session unauthenticated, while a neighbor configured with the password can never connect. `plan/README.md` defines P0 as "Security, data loss or a fail-open boundary", and this is an authentication boundary that fails open: the operator wrote a password and Ze admits a neighbor without it. The same listener options miss a group's GTSM `ttl` (RFC 5082), so a group with `ttl` never establishes a session |
| RFC gaps | - |
| Depends | `spec-bgp-add-peer-listener-defects` (P1, Status `design`; a dependency takes precedence over priority, `plan/README.md`, so it is worked first). This spec extends four things its Part 4 builds: the option set a listener was bound with, carried with each accepted connection; the adoption predicate, which skips dynamic members until this spec lands; the port sweep that rebinds a listener whose bound set differs from its wanted set; the `ENOMEM` arm of `network.ListenError` and the `doctor-bgp-inbound-refused` record |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A dynamic group states its neighbors by range, and a member exists only after its connection was accepted. Ze sets a listen socket's TCP-MD5 keys and its TTL from the peers that exist, so nothing a dynamic group states about the listen socket reaches it. This spec makes a listener carry what the dynamic groups it serves require, and makes the admission of a member check it.

The defect was Part 5 of `plan/release/fixes/spec-bgp-add-peer-listener-defects.md` until 2026-12-08. Its first design was refused by a design judge on five findings, which the second table below answers. The GTSM row was found while the part was moved.

| # | Producer | What the operator meets today | Observable fix |
|---|----------|-------------------------------|----------------|
| 1 | `md5PeersForListener` (`reactor.go`), `setTCPMD5Sig` (`internal/core/network/md5_linux.go`), `tryCreateDynamicPeerEligible` and `planDynamicGroupsLocked` (`reactor_dynamic.go`) | A dynamic group with a TCP-MD5 password: a neighbor in its range with no password is accepted, built as a member and runs unauthenticated; a neighbor with the password never connects, because Linux drops a signed SYN from an address the listen socket holds no key for | Every listener a group's neighbors can reach carries the group's password as a Linux prefix key per range. A neighbor with the password connects and gets OPEN; one without it is dropped by the kernel, or refused with Cease / Connection Rejected when an older socket accepted it |
| 2 | `listenTTLForListener` (`reactor.go`) | A dynamic group with a GTSM `ttl`: the SYN-ACK to its neighbor leaves with the default TTL, which a neighbor that enforces GTSM drops, so no session establishes | The listener carries the TTL the group's members send with, so the SYN-ACK leaves with it |
| 3 | `setTCPMD5Sig`, `ipToSockaddrStorage` (`md5_linux.go`), `md5PeersForListener` | (Inferred from the kernel source, proven by this spec's red test.) A port that serves peers of both address families with a password: the listener of one family is asked to hold the other family's key in a form Linux answers `EINVAL` for, and its bind is refused | A listener holds only the keys its socket can match, and an IPv6 socket holds an IPv4 key as an IPv4-mapped address |
| 4 | `parsePeerSettings` (`config.go`), through `ParseDynamicGroupTemplate` | `md5 { ip <address>; }` on a dynamic group is accepted and does nothing | The group is refused with the line to delete |

### The five findings and their answers

| Finding (the judge's) | Answer | Where it is designed |
|-----------------------|--------|----------------------|
| 1. A keyed group with `local ip auto` or a wildcard local address gets its key on no socket | A listener carries the entries of every group that admission lets accept at the listener's own endpoint. An `auto` or wildcard group is admitted on every listener of its listen port, so its entries are on every one of them. A group with a local address is admitted on the listener bound on that address only. One function answers both the admission of a connection and the entries of a listener, so they cannot disagree | Behavior to change, "Which groups a listener serves"; AC-2 |
| 2. The split cuts pieces of an outer keyed range into a more specific keyed range | A key-less address or range cuts a hole only in the keyed range that is its nearest enclosing decision. A range nested in another is its own entry, never a piece of the outer one | Behavior to change, "The entries of a listener"; AC-3 |
| 3. Member host keys make every sweep rebind every listener | A member contributes nothing to any listener. The group's prefix entry covers it, and the kernel copies the key to the accepted socket (Facts). The bound set stays a function of the configuration alone | Behavior to change, "A member contributes nothing"; AC-7 |
| 4. The `ENOMEM` refusal names no working fix | The `ENOMEM` arm the dependency adds counts every entry of the set, and its why names how many are pieces of a group range and how many key-less peers or ranges caused them. The fix line is the dependency's `set sysctl setting net.core.optmem_max value <M>` | Behavior to change, "A key set the kernel refuses"; AC-8 |
| 5. Three kernel facts with no Facts row | Each is a row of `docs/architecture/behavior/peer-lifecycle.md`, Facts, read at Linux v6.12: the listener a connection reaches (IPv4 and IPv6), the key an accepted socket gets, and option memory. Four more rows carry what this design found: the address family of a key, a key of zero length, the TTL of a SYN-ACK, and where FRR puts a range's key | `## Design documents` |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/bgp-engine.md`, `ai/doors/core.md`, `ai/doors/le-tooling.md`
  → Constraint: every message a user sees names the problem, why and the exact fix; `internal/core/network` imports no component; a wire-visible change owes a named interop scenario.
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - "When a passive peer gets its listener", "What a refused listener tells the operator", and `## Facts`
  → Constraint: a listen socket's key set is read only when the socket is created, so a changed set needs a new socket. A listen socket's key set decides which SYNs reach accept, and an accepted socket gets the key its listen socket held for the remote address.
- [ ] `docs/architecture/config/syntax.md` - "connection (transport-level)"
  → Constraint: an `auto` local address accepts any local address on the group's listen port; a wildcard address keeps TCP wildcard semantics; among admitted groups the longest matching range is chosen.
- [ ] `docs/architecture/testing/interop.md` - "Scenario Structure", "Prove a scenario discriminates"
  → Constraint: a scenario is a named directory with its checks in `internal/le/interoplab/bgp`, and it is proven red with the fix reverted and the image rebuilt.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2385.md` - `[RFC2385-2.0-6]`, `[RFC2385-2.0-3]`
  → Constraint: every segment of a protected connection is signed, and a failing segment is dropped with no response.
- [ ] `standards/rfc/short/rfc5082.md` - `[RFC5082-3-1]`
  → Constraint: every packet of a GTSM-enabled session is sent with TTL 255. The SYN-ACK is such a packet.
- [ ] `standards/rfc/short/rfc4486.md` - `[RFC4486-4-5]`
  → Decision: a connection Ze disallows after accepting it gets Cease / Connection Rejected (6/5). The RFC text answers the subcode, as it does in the dependency.

**Key insights:**
- Linux has a prefix key (`TCP_MD5SIG_EXT` with `TCP_MD5SIG_FLAG_PREFIX`), resolves a remote address to its longest matching key, and has no entry that means "no key". So a keyed range is one entry, a more specific keyed range or peer is another entry that wins by length, and only a key-less address inside a keyed range needs the range split around it.
- The admission of a member already decides which groups a connection's local endpoint admits (`tryCreateDynamicPeerAt`). The same decision, asked of a listener's bound endpoint, says which groups' entries the listener carries.
- In the shipped daemon no global listener exists: nothing outside tests sets `Config.ListenAddr`. An `auto` group is accepted on the listeners that peers and groups with a local address open on its listen port.
- A member's settings carry the group's key, and its accepted socket carries the key the kernel copied from the listen socket. A member needs no entry of its own on any listen socket.

## Current Behavior (MANDATORY)

**Source files read:** at HEAD on 2026-12-08. Citations name symbols, never line numbers.
- [ ] `internal/component/bgp/reactor/reactor.go` - `md5PeersForListener` builds a listener's key set from every peer in `r.peers` whose listen port is the listener's and that has a key, at `MD5IP` when set, else `Address`. It reads no dynamic group, and it does not look at the address family of the listener or of the peer. `listenTTLForListener` takes the highest `OutTTL` of the same peers. `newListenerFactory` takes a port and returns `network.RealListenerFactory` with both, so every listener on one port gets one set. `startListenerForAddressPort` is the one place a per-address listener is born; `listenerSpecs` gives a passive peer or a dynamic group with a valid local address a pair of its own, and gives an `auto` group none. The global listener `r.listener` exists only when `Config.ListenAddr` is set, which no code outside tests does.
- [ ] `internal/component/bgp/reactor/reactor_dynamic.go` - `tryCreateDynamicPeerAt` admits a group for a connection when the group's local address is invalid (`auto`), unspecified (a wildcard), or the same transport address as the connection's local address, and `dynamicPeerAcceptsPort` holds for the connection's local port. `findDynamicGroupEligible` chooses, among admitted groups, the one with the longest range that contains the remote address, and the first in `r.dynamicGroups` among equal lengths. `tryCreateDynamicPeerEligible` then calls `createDynamicPeer`, which publishes the member (peer map, `ActivePeers`, forward weights and pool, `peersConfigured`, `peersAddedTotal`) before anything looks at the connection's keys; a nil result makes the caller close the connection. `buildDynamicPeerSettings` copies the whole template, `MD5Key`, `MD5IP`, `OutTTL` and `MinTTL` included. `planDynamicGroupsLocked` restarts a member whose built settings changed in a field its session cannot take (`peerSettingsSwapPlan`; `MD5Key` is such a field), except an unstarted member, which it updates in place with a whole copy, so a connection that member holds stays in its inbound slot. `installDynamicGroupsLocked` opens a listener for a group whose pair has none and never rebinds one. A group that cannot build a member records the refusal on `DynamicGroupConfig.Refusals` and logs it under `doctor-bgp-dynamic-peer-refused`.
- [ ] `internal/component/bgp/reactor/reactor_connection.go` - `peerForConnection` gives a connection to a configured peer at its remote address first, and only then asks `tryCreateDynamicPeerAt`. `handleListenerConnection` receives the listener's address and port.
- [ ] `internal/core/network/network.go`, `md5_linux.go` - `MD5Peer` holds one address and a key. `RealListenerFactory.Listen` installs each with `setTCPMD5Sig` in the `Control` callback before the bind, and wraps a refusal as `md5 for peer <address>`. `setTCPMD5Sig` uses plain `TCP_MD5SIG`, and `ipToSockaddrStorage` writes an IPv4 address as `AF_INET` and an IPv6 address as `AF_INET6`, whatever the socket's family.
- [ ] `internal/core/network/listen_error.go` - `ListenError` answers `EACCES`/`EPERM`, `EADDRINUSE` and `EADDRNOTAVAIL` with their own why and fix, and every other cause with "the kernel refused to open the listening socket" and `ze doctor`.
- [ ] `internal/component/bgp/reactor/config.go` - `parsePeerSettings`, the one parser behind a peer and `ParseDynamicGroupTemplate`, reads `connection > md5 > password` and `ip`, and refuses `ip` without `password`. Nothing refuses `ip` on a dynamic group.
- [ ] `internal/component/bgp/reactor/config_nexthop_form.go` - `applyLocalAddress` leaves `LocalAddress` invalid for `auto`.
- [ ] `internal/component/bgp/config/resolve.go` - `resolveDynamicGroup` requires a range and `connect false` and checks nothing about the local address or `md5`.
- [ ] `internal/component/bgp/config/doctor_checks.go` - `doctorCheckBGPMD5` reports a peer or a group that asks for TCP-MD5 on a host that cannot sign, and nothing else about a group's password.

**Behavior to preserve:**
- A dynamic group with no password and no `ttl` is served as today.
- A configured peer keeps the key the kernel resolves for its addresses today: its password at its MD5 address, and no key at its own address when it has no password or names another `md5 ip`.
- A configured peer wins a connection from its address over any group range (`test/plugin/dynamic-group-static-peer-wins.ci`).
- A member arriving or leaving rebinds no listener (the dependency's AC-10, kept by AC-7 here).
- The admission of a member by local endpoint and longest range is unchanged.

**Behavior to change:**

*Which groups a listener serves.* One function answers whether a dynamic group is admitted at a local endpoint: the group's listen port is the endpoint's (`dynamicPeerAcceptsPort`), and the group's local address is `auto`, a wildcard, or the same transport address as the endpoint's address. `tryCreateDynamicPeerAt` asks it of a connection's local endpoint, as today. The listener's option set asks it of the listener's bound endpoint. A listener bound on a wildcard address therefore serves `auto` and wildcard groups only, and a listener bound on an address serves those and the groups with that local address.

*The entries of a listener.* The TCP-MD5 set of a listener is a function of the configuration and the listener's bound endpoint. It is built from decisions, each a prefix with a key or with none:

| Decision | Prefix | Key |
|----------|--------|-----|
| A configured peer on the listener's port with a password | The host prefix of its MD5 address (`md5 ip`, else its address) | Its password. This is today's entry |
| A configured peer on the listener's port that accepts connections, and has no password or names another address as `md5 ip` | The host prefix of its own address | None |
| A range of a dynamic group the listener serves | The range | The group's password, or none |

A decision of a configured peer replaces a group range of the same prefix. Where two served groups state the same range, the first in configuration order decides, as `findDynamicGroupEligible` chooses it. The key of an address is the key of the longest decision that contains it, or none: this is the key admission expects, because a configured peer takes its address before any group and the longest range wins among groups.

The set then holds:
1. One entry for each decision with a key, at the decision's prefix, when no decision without a key has it as its nearest enclosing decision.
2. For a decision with a key that is the nearest enclosing decision of one or more decisions without a key: the shortest prefixes that together cover the decision's prefix less those key-less prefixes, each with the decision's key. They replace the entry of step 1.
3. Nothing for a decision without a key.

No piece of step 2 lies inside a more specific decision with a key: a key-less decision inside that more specific decision has it, and not the outer one, as its nearest enclosing decision, so the outer range is never cut there. Linux then resolves every address to its decision's key by longest match (Facts).

A listener bound on an IPv4 address holds the IPv4 entries only, and one bound on an IPv6 address the IPv6 entries only; a listener bound on the IPv6 wildcard holds both, because it can receive IPv4 connections. `MD5Peer` gains a prefix length. The Linux setter installs a host entry with `TCP_MD5SIG` as today and a shorter one with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX`, and on an IPv6 socket it writes an IPv4 entry as an IPv4-mapped address.

*The listen TTL of a listener* is the highest outgoing TTL among the configured peers on its port, as today, and the dynamic groups it serves, read as a member of the group gets it.

*A member contributes nothing.* `md5PeersForListener` and `listenTTLForListener` skip dynamic members, as the dependency leaves them. The group's entry covers the member's address, and the accepted socket holds the key the kernel copied from it.

*The predicate judges members.* The dependency's adoption predicate compares the key the bound set holds for a peer with the key the peer requires, and skips a dynamic member. Here it stops skipping, and the bound set is resolved by longest match at the address looked up: the peer's MD5 address for a configured peer, as in the dependency, and the connection's remote address for a member or a group. It runs at three places:

| Place | Key required | On a miss |
|-------|--------------|-----------|
| `tryCreateDynamicPeerEligible`, before `createDynamicPeer`, for the group admission chose | The group's password | No member is built and nothing is published; the handler answers Cease 6/5 and closes; the refusal is recorded on the group (`DynamicGroupConfig.Refusals`) and logged under `doctor-bgp-dynamic-peer-refused` |
| The same function, when a member already exists at the address | The member's inherited password | The connection is not handed to the member; Cease 6/5; recorded for the member under the dependency's `doctor-bgp-inbound-refused` |
| After the in-place swap of an unstarted member (`planDynamicGroupsLocked`, applied by `swapPeerJournaled`), on the connection the member holds | The member's new password | The connection is taken from the slot and answered Cease 6/5 outside `r.mu`; the member stays unstarted with an empty slot; recorded as the row above |

Each refusal names the group, the neighbor address and the local endpoint, never a key, and ends with the fix of its case:

| Case | Key the listen socket held for the neighbor | Key required | Why | Fix line |
|------|---------------------------------------------|--------------|-----|----------|
| Wrong listener (judged first) | differs from the required key | any | Group `<name>` listens on `<address>:<port>`, and that listener is not running, so the connection arrived on `<listener endpoint>`, which does not carry the group's settings | `fix: ze show doctor` (its `doctor-bgp-listener-down` finding for `<address>:<port>` names the cause and its fix) |
| Password added | none | a key | The listen socket that accepted the connection was bound before group `<name>` had a TCP-MD5 password, so the connection is not authenticated; the listener now carries the password | `fix: configure the TCP-MD5 password of group <name> on the neighbor <address>` |
| Password changed | a key | another key | The connection was authenticated with a password group `<name>` no longer uses | `fix: configure the new TCP-MD5 password of group <name> on the neighbor <address>` |
| Password removed | a key | none | Group `<name>` no longer authenticates its sessions, and the listener now drops the neighbor's signed connections | `fix: remove the TCP-MD5 password for this session on the neighbor <address>` |

The wrong-listener case exists only for a group with a local address whose own listener is down: its neighbor's connection then reaches a wildcard listener (Facts), which does not serve the group.

*A reload rebinds before it removes.* The dynamic step of a reload (`planDynamicGroupsLocked`, then `installDynamicGroupsLocked`) runs the dependency's port sweep for the next group set, on every port a group of the old or the next set listens on, before it removes or restarts any member. A listener whose bound set differs from the set the next configuration wants is rebound. When the kernel refuses a rebind, the sweep restores every listener it rebound, as the dependency's restore rule says, and the step is refused with the listen refusal: the reload fails with the previous groups, members and sockets in place. The journal undo of the step runs the same sweep for the group set it puts back. `SetDynamicGroups` at load runs none, because no listener exists yet, and `startMultiListeners` binds each listener with its full set.

*A key set the kernel refuses.* `network.ListenSite` carries, beside the dependency's key count, how many of the keys are pieces of dynamic group ranges and how many key-less peers and ranges those pieces were cut around. When the second number is above zero, the why of the `ENOMEM` arm adds: `<R> of them are the pieces of dynamic group ranges, cut around <K> peers or ranges inside them that have no TCP-MD5 password`. A key-less prefix adds at most as many pieces as its length exceeds its enclosing range's, so at most 32 for IPv4 and 128 for IPv6. The fix line stays the dependency's sysctl. A refused prefix entry is wrapped as `md5 for prefix <prefix>`.

*`md5 ip` on a dynamic group is refused.* `ParseDynamicGroupTemplate` refuses a group whose `connection > md5` states `ip`, beside the parser's other `md5` refusals and by their route: `bgp/group <name>: md5 ip names one address and a dynamic group authenticates its ranges`, with `fix: delete bgp group <name> connection md5 ip`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Listen-socket option binding (TCP-MD5 keys, listen TTL) | `internal/component/bgp/reactor/reactor.go` (`md5PeersForListener`, `listenTTLForListener`, `newListenerFactory`); `internal/core/network/network.go` (`RealListenerFactory`) | Computes one key set and one TTL per port from the peers in `r.peers`; after the dependency, from configured peers only, kept on the listener and carried with each accepted connection | Extends: the set is computed for a listener's endpoint, gains the entries of the groups the listener serves and the family rule, and the TTL gains those groups' TTL |
| Dynamic group admission by local endpoint | `internal/component/bgp/reactor/reactor_dynamic.go` (`tryCreateDynamicPeerAt`, `dynamicPeerAcceptsPort`, `findDynamicGroupEligible`) | Decides which groups a connection's local endpoint admits, and chooses the longest range | Extends: the admission test becomes one function, asked also of a listener's bound endpoint; the choice by longest range is the rule the entries follow |
| TCP-MD5 socket option | `internal/core/network/md5_linux.go` (`setTCPMD5Sig`, `ipToSockaddrStorage`); `network.go` (`MD5Peer`) | Installs one key per address with `TCP_MD5SIG`, the address written in its own family | Extends: `MD5Peer` carries a prefix length, a shorter entry uses `TCP_MD5SIG_EXT`, and an IPv4 entry on an IPv6 socket is written IPv4-mapped. The dialing path is unchanged |
| Adoption predicate and `doctor-bgp-inbound-refused` | `plan/release/fixes/spec-bgp-add-peer-listener-defects.md`, Behavior to change (`acceptOrReject`, held hand-offs) | Judges a configured peer's connection against the bound set its listen socket carried; skips dynamic members | Extends: members are judged, the bound set is resolved by longest match, and a group is judged before its member is built |
| Port sweep and restore rule | `plan/release/fixes/spec-bgp-add-peer-listener-defects.md`, Behavior to change (`ensurePeerListenerLocked`, the removal path) | Rebinds every listener on a port whose bound set differs from its wanted set, and restores on a refusal | Extends: the dynamic step of a reload runs it for the next group set before removing a member |
| Dynamic group refusal record | `internal/component/bgp/reactor/reactor_dynamic.go` (`DynamicPeerRefusals`, `tryCreateDynamicPeerEligible`); `doctor_snapshot.go` (`Reactor.doctorSnapshot`) | Records the count, last cause, fix and time of the connections a group could not build a member for, logs each under `doctor-bgp-dynamic-peer-refused`, and `ze show doctor` reports the last one | Extends: a connection the predicate refuses before a member is built is recorded here with its case's fix |
| Unstarted member updated in place | `internal/component/bgp/reactor/reactor_dynamic.go` (`planDynamicGroupsLocked`); `swapPeerJournaled` | Copies the next settings into an unstarted member so its held connection survives a pre-start reload | Extends: the held connection is judged against the new settings after the copy |
| Option-memory refusal | `internal/core/network/listen_error.go` (`ListenError`, `ListenSite`; the `ENOMEM` arm is the dependency's) | Names the key count of a refused keyed socket and the `net.core.optmem_max` fix | Extends: the site also carries the piece count and the key-less count, and the why names them |
| Peer and group `md5` parse refusals | `internal/component/bgp/reactor/config.go` (`parsePeerSettings`, `ParseDynamicGroupTemplate`, `groupTemplateError`) | Refuses `md5 ip` without `md5 password` | Extends: refuses `md5 ip` on a dynamic group |
| MD5 and GTSM interop labs | `test/interop/scenarios/bgp-md5-auth-frr`, `test/interop/scenarios/bgp-gtsm-frr`; `internal/le/interoplab/bgp` (the step table of `checkers.go`) | Run Ze against FRR 10.7.1 with a peer's password, and with a peer's GTSM | Extends: two scenarios with a dynamic group on Ze's side |

## Design documents

Derived with `./le spec design documents spec plan/release/fixes/spec-bgp-dynamic-group-md5-listener.md` on 2026-12-08.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Every message a user sees names the problem, why, and the exact fix" | agrees | Each refusal of a member's connection names the group, the neighbor and the endpoint with the fix of its case; the `ENOMEM` why names what multiplied the keys; the `md5 ip` refusal names the line to delete. |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A backend that cannot apply a config exactly refuses it at verify." | agrees | Linux can hold every decision exactly (a prefix key, longest match, a split around a key-less address), so the design applies the configuration exactly and refuses only `md5 ip` on a group, which no socket can honor. |
| `ai/doors/bgp-engine.md` | Gates | the door covering `internal/component/bgp/reactor` | "Any wire-visible change owes it" | agrees | Two named scenarios against FRR 10.7.1 carry the wire-visible changes: `bgp-md5-dynamic-group-frr` and `bgp-gtsm-dynamic-group-frr`. |
| `ai/doors/core.md` | Boundaries | the door covering `internal/core/network` | "Never import upward." | agrees | `internal/core/network` gains a prefix length on `MD5Peer`, the extended option and two counts on `ListenSite`; the reactor computes the set and hands it down. The package imports no component. |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `internal/le/interoplab/bgp` and `test/interop/scenarios` | "A bare `go test` omits the feature tags" | agrees | The deliverables name `./le test unit pkg path` for every package test. |
| `docs/architecture/config/syntax.md` | connection (transport-level) | anchored to `reactor_dynamic.go`; the admission rule the entries follow | "An `auto` local address accepts any local address on the group's listen port." | agrees | An `auto` group's entries are on every listener of its listen port, which is where its members are accepted. |
| `docs/architecture/config/syntax.md` | connection (transport-level) | anchored to `reactor_dynamic.go`; the admission rule the entries follow | "Dynamic groups first qualify the accepted socket's actual local address and" | agrees | Admission is unchanged, and the same qualification, asked of a listener's bound endpoint, selects the groups whose entries the listener carries; the longest-range choice is the rule a listener's entries resolve by. |
| `docs/architecture/behavior/peer-lifecycle.md` | When a passive peer gets its listener | `// Design:` page of the listener code | "set is read only when the socket is created (`newListenerFactory`)" | agrees | The design changes a group's entries by rebinding (the dependency's sweep), never by setting an option on a live listen socket. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the defect rests on | "A BGP listen socket carries TCP-MD5 keys only for single addresses: `md5PeersForListener` builds the key set from the peers in `r.peers` alone, and `setTCPMD5Sig` installs each with `TCP_MD5SIG`, which takes no prefix length, so no dynamic group's password is on any listen socket before a member exists" | agrees | The defect of Task row 1. The row is corrected when this spec lands. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the design rests on | "Linux binds a TCP-MD5 key to an address prefix when it is set with `TCP_MD5SIG_EXT` (32) and the flag `TCP_MD5SIG_FLAG_PREFIX` (0x1) in `tcpm_flags`, the prefix length in `tcpm_prefixlen` (at most 32 for IPv4, 128 for IPv6); a key set with plain `TCP_MD5SIG` always covers one address (/32 or /128)" | agrees | A range entry is installed with the extended option and its prefix length, a host entry with the plain one. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the design rests on | "For a remote address, Linux uses the matching key with the longest prefix (`better_md5_match`), and setting a key for an address and prefix length the socket already holds overwrites that key rather than adding a second one" | agrees | The entries resolve by the same longest match admission uses, a nested keyed range is its own entry, and one prefix gets one entry (the first group in configuration order, or the configured peer). |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the design rests on | "Linux drops an unsigned segment from an address its socket holds a TCP-MD5 key for (`TCPMD5NOTFOUND`), and a signed segment from an address it holds no key for (`TCPMD5UNEXPECTED`), so a listen socket's key set decides which SYNs reach accept" | agrees | A key-less neighbor of a keyed group reaches no accept, a keyed one does, and a key-less configured peer inside a keyed range is served because the range is split around it. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact A-1 rests on | "When a listen socket completes a handshake, Linux looks up the TCP-MD5 key the listen socket holds for the remote address (`tcp_md5_do_lookup` for IPv4, `tcp_v6_md5_do_lookup` for IPv6) and, when there is one, copies it to the accepted socket as a host key (/32 or /128) with `tcp_md5_key_copy`" | agrees | A member accepted under a range entry gets the group key on its own socket, which is why a member needs no entry on the listen socket and why the predicate's resolution describes the socket. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the `ENOMEM` answer rests on | "Linux allocates each TCP-MD5 key a socket holds with `sock_kmalloc`, which charges `sizeof(struct tcp_md5sig_key)` to the socket's option memory and fails once the charge would reach `net.core.optmem_max`, so the setsockopt answers `ENOMEM`; IPv4 and IPv6 keys both go through `tcp_md5_do_add`. The sysctl is per network namespace and defaults to 128 KiB (131072 bytes). The key structure holds a two-pointer list node, a two-pointer RCU head, a 16-byte address, the 80-byte key buffer and eight bytes of small fields, under 256 bytes on a 64-bit kernel" | agrees | Every entry, a piece of a split range included, is one key charged to the socket, so the count the refusal names is the number of entries, and its why names the pieces. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | interop reference | "FRR binds the password of a peer group with a `bgp listen range` on its listen socket as a prefix key: `bgp_md5_set_prefix` passes the range's prefix length to `bgp_md5_set_socket`, and `sockopt_tcp_signature_ext` sets it with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX` when the length is above zero" | agrees | Ze binds a group's password with the same kernel option. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact finding 1 and R-5 rest on | "With no BPF socket-lookup program attached, Linux gives an incoming TCP connection to a listen socket bound on the connection's destination address and port when there is one, and to a socket bound on the wildcard address only when there is none: the listener lookup searches the sockets hashed on the destination address first and returns a match before it searches the wildcard address, for IPv4 (`INADDR_ANY`) and for IPv6 (`in6addr_any`)" | agrees | A neighbor of a group with a local address reaches that group's own listener whenever it runs, so a wildcard listener need not carry that group's entries; when it does not run, the predicate refuses what the wildcard listener accepted (the wrong-listener case). |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact Task row 3 and AC-4 rest on | "Linux sets a TCP-MD5 key on an IPv4 socket only from an `AF_INET` address and on an IPv6 socket only from an `AF_INET6` address, and answers `EINVAL` for the other family; an IPv6 socket takes the key of an IPv4 neighbor as an IPv4-mapped address, with a prefix length of at most 32, and stores it as an IPv4 key" | agrees | A listener holds the entries of its own family, and an IPv6 wildcard listener holds IPv4 entries written IPv4-mapped. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact Task row 3 rests on | "`setTCPMD5Sig` writes an IPv4 address as an `AF_INET` socket address whatever the family of the socket it sets the key on, and `md5PeersForListener` gives every listener on a port the key of every peer on that port, whatever the address family of the listener and of the peer" | agrees | The defect of Task row 3; that the bind is then refused is an inference from the kernel row above, proven red by `TestListenerOptionsFollowTheSocketFamily` (A-2). |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the split rests on | "A TCP-MD5 key set with a key length of zero deletes the key the socket holds for that address and prefix length, so a socket holds no entry that means "no key": an address inside a keyed prefix is free of a key only when no entry of the socket covers it" | agrees | A key-less address inside a keyed range is served by splitting the range around it, the only way Linux offers. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact Task row 2 rests on | "The SYN-ACK a listen socket answers a SYN with carries the TTL or hop limit of the listen socket: for IPv4 `tcp_v4_send_synack` hands the listen socket to `ip_build_and_send_pkt`, which takes the TTL with `ip_select_ttl` on that socket, and for IPv6 `tcp_v6_send_synack` hands it to `ip6_xmit`, which takes that socket's `hop_limit` when it is set" | agrees | The listener's TTL is where a group's `ttl` must be for the SYN-ACK to carry it. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact Task row 2 rests on | "`listenTTLForListener` takes a listener's TTL from the highest `OutTTL` of the peers in `r.peers` on its port and reads no dynamic group, so the `ttl` of a dynamic group is on no listen socket before one of its members exists" | agrees | The defect of Task row 2. The row is corrected when this spec lands. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | interop reference for finding 1 and for the split | "FRR sets the password of a listen range on the first listen socket of the range's address family that serves the group's BGP instance, whatever address that socket is bound on, as one key for the whole range, and sets no key for a part of a range" | agrees | Like FRR, Ze puts a range's key on the socket the group's neighbors reach whatever its bound address. Unlike FRR, Ze splits a range around a key-less configured peer, because Ze's configured peer takes its address before the group and Linux can serve both. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | what the two scenarios expect of FRR | "FRR prepares the socket it dials a neighbor with before it connects: `bgp_connect` calls `bgp_set_socket_ttl`, which for a neighbor with `ttl-security hops` sets the outgoing TTL to 255 and the minimum TTL the socket accepts to 256 less the hop count (`sockopt_minttl`), and calls `bgp_md5_set_connect` to set the neighbor's password on that socket. `peer_password_unset` notifies the neighbor of the configuration change, or resets the session, and removes the key" | agrees | FRR dials signed when it has the password and unsigned after `no neighbor ... password`, and its dialing socket drops a SYN-ACK below its floor: the three things the scenarios' steps rest on. |
| `standards/rfc/short/rfc2385.md` | Compliance Checklist | contract requirement the design rests on | "[RFC2385-2.0-6] [MUST] Every segment sent on a TCP connection to be protected against spoofing will contain the 16-byte MD5 digest produced by applying the MD5 algorithm to these items in the following order: 1. the TCP pseudo-header (in the order: source IP address, destination IP address, zero-padded protocol number, and segment length) 2. the TCP header, excluding options, and assuming a checksum of zero 3. the TCP segment data (if any) 4. an independently-specified key or password, known to both TCPs and presumably connection-specific (§2.0)" | agrees | A dynamic group with a password configures its members' connections as protected; with the key on the listener the kernel signs and checks every segment of a member's connection. |
| `standards/rfc/short/rfc2385.md` | Compliance Checklist | contract requirement the AC-1 survivor rests on | "[RFC2385-2.0-3] [MUST] A failing comparison must result in the segment being dropped and must not produce any response back to the sender. (§2.0)" | agrees | A key-less or wrongly signed SYN to a keyed range is dropped by the kernel with no response, and Ze adds none. |
| `standards/rfc/short/rfc5082.md` | Compliance Checklist | contract requirement Task row 2 rests on | "[RFC5082-3-1] [MUST] The TTL field in all IP packets used for transmission of messages associated with GTSM-enabled protocol sessions MUST be set to 255 (§3)" | agrees | The SYN-ACK of a GTSM group's session is sent from the listen socket, which now carries the group's TTL. |
| `standards/rfc/short/rfc4486.md` | Compliance Checklist | contract requirement the refusals rest on | "[RFC4486-4-5] [SHOULD] If a BGP speaker decides to disallow a BGP connection (e.g., the peer is not configured locally) after the speaker accepts a transport protocol connection, then the BGP speaker SHOULD send a NOTIFICATION message with the Error Code Cease and the Error Subcode "Connection Rejected" (§4)" | agrees | A connection the predicate refuses was accepted by TCP and is disallowed, so it gets Cease / Connection Rejected. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The design adds no feature and no data-plane check; TCP-MD5 and the TTL are options of the daemon's own sockets. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Touches no data-plane mismatch verdict. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Touches no firewall verifier or annotation. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Adds no selector. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Touches no next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Touches no policy chain. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Touches no chain compilation. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Touches no next-hop folding. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Touches no next-hop validation. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Touches no route forwarding or origination. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | Inserts no filter member. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | The design adds no start verdict. A group whose key set the kernel refuses is a listener bind refusal and takes the route every refused BGP listener takes today. A reload whose rebind is refused stays refused as a whole with the running sockets kept, which is what the row says of a reload. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix" | agrees | Touches no data-plane mismatch. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Changes no boot verdict and no `HoldsBoot` declaration; the group's parse refusal of `md5 ip` takes the route the group's other parse refusals take. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Touches no plugin boot handling. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor publishes a read-only peer list, an atomic pointer to an immutable slice of its peers" | agrees | A member the predicate refuses is never put in `r.peers`, and a member that is built goes through `createDynamicPeer` and `putPeerLocked` as today, so the published list still equals `r.peers`. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | A connection a group cannot take is refused for that connection alone and reported on the group under `doctor-bgp-dynamic-peer-refused`; a group that states `md5 ip` is refused as a group definition by the route its other parse refusals take. Neither is treated as an engine failure. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | A started member whose group's password changed is restarted by the existing plan (`peerSettingsSwapPlan`), and the rebound listener authenticates its next connection; an unrelated member keeps its session, because an accepted socket keeps its own key. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall configuration. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Touches no RIB or MPLS path. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline `# implied: ...` comment on the same line" | agrees | Touches no config rendering. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | A member is built by `createDynamicPeer` as today, with its bus path and delivery graph; a refused connection builds no participant. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | Touches no bus list. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant." | agrees | Touches no bus list. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | Touches no bus allow-list. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Touches no bus filter. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | Touches no bus arbitration. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | Touches no display. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Touches no gNMI listener. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Adds no setting on a peer or a group. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason" | agrees | Adds no engine operation. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | A refused connection builds no member, so no event exists for it; a member that is built delivers its events as today. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | Touches no plugin boot policy. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Touches no process grant. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | Adds no command and no pipe. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer." | agrees | Touches no pipe operation. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Touches no graceful-restart marker. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Touches no output layout. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations" | agrees | Touches no `show bgp` view. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | Adds no command; the fix lines name `ze show doctor`, a config `delete` and the dependency's `set sysctl`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Removes and adds no shell or CLI command. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | Changes no operational subject or data tree: the refusals are log lines and findings of the existing `ze show doctor` answer, under codes that exist or that the dependency adds. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | Adds, renames or removes no pipe and no subcommand. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Touches no renderer. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Keep the raw IP address as the map key and inject `<key>-name` / `<key>-origin` inside each row object." | agrees | Touches no decoration and no identity-keyed answer. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` holds the configured peer name" | agrees | Changes no `show bgp` peer row; a refusal names the group by its name and the neighbor by its address, as two facts. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Nest `show bgp rib` path attributes under `attributes`" | agrees | Touches no route payload. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | Touches no config printer. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Touches no config printer. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Touches no editor hint. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Adds no list and no key; refusals name the group the operator wrote. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "store the hash of the yang we pre-compiled" | agrees | Changes no YANG. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | Changes no YANG. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | Touches no CLI key handling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | Adds no YANG node; `md5` and `ttl` are BGP's own `connection` leaves, and the new refusal is in BGP's own group parse. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | Touches no BFD leaf. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | Touches no BFD grammar. |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Touches no OTC Attribute or egress path. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | Touches no route-refresh answer. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Touches no neighbor inspection output. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Adds no config section or runner. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | Adds no setting on a peer or a group. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery" | agrees | Touches no UPDATE delivery. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Touches no offline config parse; the `md5 ip` refusal is in BGP's own group parse, which that parse already runs. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | Adds no dampening. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Touches no re-advertisement. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | Touches no re-advertisement. A listener that `handleAddressAdded` starts is born in `startListenerForAddressPort`, so it gets the set of its endpoint like every other listener. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | Touches no link-scope publication. |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | Touches no graceful-restart configuration. |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | Touches no community handling. |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | Touches no GR egress filter. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The two scenarios name no kernel capability, like `bgp-md5-auth-frr` and `bgp-gtsm-frr`, which have no entry in `scenarioKernelCapabilities` (`internal/le/interoplab/bgp/prepare.go`): TCP-MD5 and a socket TTL between two containers need none of the enrolled ones. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Touches no api-flow comparison. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no VPN helper. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default" | agrees | Touches no `ze init`; the change to `internal/core/network` is the TCP-MD5 setter, `MD5Peer` and `ListenSite`, beside the readers that page anchors. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | Touches no `ze init --confirm`. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "no `request interface` mutation command (`migrate`, `up`, `down`, `mtu`, `mac`) or `MigrateInterface` RPC exists" | agrees | Adds no interface command or RPC. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | Touches no UPDATE encoding. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | Touches no rebuild or replay. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | The refusal of a connection before a member is built is recorded on the group's `DynamicPeerRefusals`, whose count is an atomic add and whose last cause, fix and time are one value stored by one atomic swap; an accepted connection does no work for it. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | Touches no RIB output. |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | Touches no next-hop resolution and loads no plugin. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The bind of a listener: `startMultiListeners` at start (after `CreateReactorFromTree` called `SetDynamicGroups`), `startListenerForAddressPort` for a listener a reload or an address event adds, and the dependency's port sweep.
- A reload that changes a dynamic group: `ReconcilePeersWithJournal`, `ApplyConfigDiff` or `Reload`, entering the dynamic step.
- A connection a listener accepts: `handleListenerConnection` -> `peerForConnection` -> `tryCreateDynamicPeerAt`.
- The parse of a group: `ParseDynamicGroupTemplate`.

### Transformation Path
1. `newListenerFactory` computes the option set for a listener's bound endpoint: the decisions of the configured peers on the port and of the groups admitted at the endpoint, turned into entries (Behavior to change), filtered by the socket's family, and the listen TTL. The `Listener` keeps the set, as the dependency has it.
2. `RealListenerFactory.Listen` installs each entry in the `Control` callback before the bind: a host entry with `TCP_MD5SIG`, a shorter one with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX`, an IPv4 entry on an IPv6 socket as an IPv4-mapped address; then the listen TTL. A refusal fails the bind and reaches `listenRefusal`.
3. On a reload, the dynamic step computes the wanted set of every listener on the ports the old and the next groups listen on, from the next group set, and rebinds each listener whose bound set differs, before it removes a member. A refusal restores the rebound listeners and refuses the step.
4. On accept, the handler passes the bound set it received with the connection to `tryCreateDynamicPeerAt`. Under `r.mu`, `tryCreateDynamicPeerEligible` resolves the set at the remote address by longest match and compares it with the key of the existing member, or of the group admission chose. On a match it proceeds as today. On a miss it returns the refusal, builds nothing, and the handler writes Cease 6/5 and closes.
5. After an in-place swap of an unstarted member, the dynamic step resolves the set stored with the member's held connection against the member's new key, and on a miss takes the connection from the slot and refuses it after releasing `r.mu`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Reactor → `internal/core/network` | `RealListenerFactory` fields: entries with a prefix length, the listen TTL; `ListenSite` counts | No |
| `internal/core/network` → kernel listen socket | `Control` callback, `TCP_MD5SIG`, `TCP_MD5SIG_EXT`, `IP_TTL`, `IPV6_UNICAST_HOPS` | No |

### Changed-Wire Census

**Search evidence:** searched `internal/core/network` for every caller of `setTCPMD5Sig`, `setListenIPTTL` and `setIPTTL` (the listener factory, the dialer, `SetIPTTL`), and `internal/component/bgp/reactor` for every writer of a NOTIFICATION on a connection no session owns (`rejectPendingConnection`, `rejectConnectionAdmissionWithSettings`, `rejectHeldInbound`). Positive control: `RealListenerFactory.Listen` is the one caller that sets a key on a listen socket. No BGP message encoding, event, RPC or YANG changes. Ze writes none of the three wires below byte by byte; it changes which keys and which TTL the kernel uses, and when the existing Cease is sent.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| TCP-MD5 signature option (RFC 2385) | writer | The Linux kernel on Ze's side, under the key `setTCPMD5Sig` (`internal/core/network/md5_linux.go`) set on the listen socket and the kernel copied to the accepted socket | Facts: the key an accepted socket gets | Changes: a member of a keyed group now gets signed segments where it got unsigned ones; a configured peer is unchanged |
| TCP-MD5 signature option (RFC 2385) | reader | The Linux kernel on Ze's listen and accepted sockets | Facts: which SYNs reach accept | Changes: an unsigned SYN from a keyed range is dropped where it was accepted |
| TCP-MD5 signature option (RFC 2385) | writer | The neighbor: FRR `bgp_connect` / `bgp_md5_set_connect` | Facts: what FRR does with a dialed socket | Preserved: FRR needs no change; it is the peer of `bgp-md5-dynamic-group-frr` |
| TCP-MD5 signature option (RFC 2385) | reader | The neighbor: the kernel under FRR's dialing socket, keyed by `bgp_md5_set_connect` | Facts: what FRR does with a dialed socket | Preserved |
| TTL or hop limit of the SYN-ACK | writer | The Linux kernel, from the listen socket option `setListenIPTTL` (`internal/core/network/ttl_linux.go`) set | Facts: the TTL of a SYN-ACK | Changes: 255 for a listener that serves a GTSM group, where it was the default |
| TTL or hop limit of the SYN-ACK | reader | The neighbor's GTSM floor: FRR `bgp_set_socket_ttl` / `sockopt_minttl` | Facts: what FRR does with a dialed socket | Preserved: FRR needs no change; it is the peer of `bgp-gtsm-dynamic-group-frr` |
| Cease / Connection Rejected NOTIFICATION | writer | `rejectPendingConnection` (`internal/component/bgp/reactor/reactor_connection.go`) | The existing writer, reused unchanged | Preserved encoding; sent in one new situation, a connection the predicate refuses for a group or a member |
| Cease / Connection Rejected NOTIFICATION | reader | The neighbor (FRR `bgp_notify_receive`, cited by the dependency) | `docs/architecture/testing/interop.md`, "FSM error subcodes read by FRR" | Preserved |

### Integration Points
- The dependency's bound option set on the `Listener`, its carriage with a connection and with a held slot, its predicate, its port sweep and restore rule, and its `ENOMEM` arm.
- `findDynamicGroupEligible`: the choice by longest range that the entries resolve by.
- `DynamicPeerRefusals` and `Reactor.doctorSnapshot`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The set is computed in the reactor and applied by `RealListenerFactory`, the existing path of a listener's options |
| No unintended coupling (components stay isolated) | Yes | `internal/core/network` learns a prefix length and two counts, never a group or a peer |
| No duplicated functionality (extends existing, does not recreate) | Yes | One admission function serves connections and listeners; the predicate, sweep and refusal record are the dependency's and the group's own |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No hot path: the set is computed at a bind and resolved once per accepted connection |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Adds no command, view, family or handler |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Introduces no name: the doctor codes exist (`doctor-bgp-dynamic-peer-refused`, `doctor-bgp-listener-down`) or are the dependency's (`doctor-bgp-inbound-refused`); the two scenarios are discovered by directory name (`interoplab.Discover`) and add their steps to the step table of `checkers.go`, the registry every BGP scenario uses |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An accepted socket inherits the key a range entry of its listen socket gave its remote address, as it does for a host entry | Facts: the kernel copies to the accepted socket the key its lookup returns, and that lookup is the longest match over host and prefix entries alike; FRR 10.7.1 serves its listen ranges on it | A member's connection would run unsigned after a signed handshake | `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped` (signed KEEPALIVEs over the accepted socket) and `bgp-md5-dynamic-group-frr` | to validate in implementation |
| A-2 | Today a listener's bind is refused with `EINVAL` when its port serves a keyed peer of the other address family | Inferred from two Facts rows (the family a socket takes a key from; what `setTCPMD5Sig` writes). Not run | Task row 3 would describe no live defect; the family rule is still needed for a group with ranges of both families | `TestListenerOptionsFollowTheSocketFamily`, red at HEAD on its mixed-family row | to validate in implementation |
| A-3 | A neighbor that enforces GTSM drops a SYN-ACK sent with the default TTL | Facts: the TTL of a SYN-ACK; FRR sets a minimum TTL on its dialing socket. `bgp-gtsm-frr` passes today because Ze also dials in it | Task row 2 would describe no live defect | `TestDynamicGroupTTLIsOnItsListener` (a dialer with a floor of 255) and `bgp-gtsm-dynamic-group-frr`, both red at HEAD | to validate in implementation |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The entries and admission disagree on which group owns an address, so the kernel expects one key and Ze another | A neighbor with its group's password is dropped, or accepted and refused by the predicate | One admission function and the longest-range rule serve both; `TestListenerEntriesResolveLikeAdmission` compares, for a table of configurations and probe addresses, the key the entries resolve with the key of the group `findDynamicGroupEligible` chooses |
| R-2 | The split leaves an address of a keyed range without a key that no configured peer or key-less range covers | A key-less neighbor of a keyed group is accepted | The same test resolves every probe address; the predicate refuses before a member is built whatever the socket held |
| R-3 | Many key-less peers inside keyed ranges produce many entries on one socket | A listener bind fails with `ENOMEM` | The `ENOMEM` arm names the count, the pieces and the key-less peers that caused them, with the sysctl fix (AC-8). At the default limit a socket holds at least 512 keys (Facts) |
| R-4 | A rebind for a group change resets the accept backlog of a listener other peers share | A neighbor's SYN in flight during a reload is lost and retried | The sweep rebinds only a listener whose set differs, and a member never changes a set (AC-7); the dependency carries the same risk for its own rebinds |
| R-5 | A group with a local address whose own listener is down, with a wildcard listener on the port | A key-less neighbor of the keyed group is accepted on the wildcard listener | The predicate refuses it before a member is built (the wrong-listener case), and the down listener is reported under `doctor-bgp-listener-down` |
| R-6 | The dependency's removal sweep is refused and leaves a listener bound with an older set (its named survivor) | A member's connection accepted by that socket carries a key the configuration no longer wants | The predicate judges the set the socket was bound with, so the connection is refused; the stale socket is the dependency's reported survivor |
| R-7 | The dependency's test `TestDynamicMemberKeepsTodaysAdmissionAndCausesNoRebind` asserts that a key-less neighbor of a keyed group and a GTSM group's member are accepted "as today" | It goes red when this spec lands | Its keyed-group and GTSM rows state the defect this spec fixes. The implementation rewrites those rows to AC-1 and AC-9 and keeps the no-rebind half (AC-7), through the `ze-test-judge` route, because the old expectation is wrong against this spec |
| R-8 | Concurrent accepts and a reload: a connection accepted by the old socket is judged after the new set is installed | A connection is admitted against a set it was not accepted under | The set travels with the connection, and the judgment runs under `r.mu` in `tryCreateDynamicPeerEligible`, where the group set is read |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Dynamic groups with a password or a `ttl`: neighbors dropped by the kernel, or accepted unauthenticated. Configured peers inside a keyed range keyed wrongly. A listener bind refused for a set the kernel will not take |
| How is it reverted? | Revert of the implementing commits; no config or state migration |
| Who else touches this path? | `spec-bgp-add-peer-listener-defects` (the predicate, bound set and sweep this spec extends) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `Reactor.SetDynamicGroups` then `StartWithContext` with a keyed passive dynamic group, a real `Listener` and two dialers | → | `newListenerFactory` (group entries) → `RealListenerFactory.Listen` (`TCP_MD5SIG_EXT`) → `tryCreateDynamicPeerAt` (predicate) → `createDynamicPeer` | `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped` |
| `reactorAPIAdapter.ApplyConfigDiff` on a running reactor, changing a dynamic group's password | → | the dynamic step → port sweep for the next group set → rebind | `TestDynamicGroupPasswordChangeRebindsItsListeners` |
| `Reactor.SetDynamicGroups` then `StartWithContext` with a GTSM passive dynamic group, a real `Listener` and a dialer with a TTL floor | → | `newListenerFactory` (listen TTL of the served groups) → `RealListenerFactory.Listen` | `TestDynamicGroupTTLIsOnItsListener` |
| `ze config validate` on a configuration whose dynamic group states `md5 ip` | → | `ParseDynamicGroupTemplate` | `test/parse/bgp-dynamic-group-md5-ip-refused.ci` |
| The `ze` daemon with a keyed dynamic group, and FRR with the password | → | the whole path | interop `bgp-md5-dynamic-group-frr` |
| The `ze` daemon with a GTSM dynamic group, and FRR with `ttl-security hops 1` | → | the whole path | interop `bgp-gtsm-dynamic-group-frr` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A passive dynamic group with a password, a local address and a range, (a) at load and (b) added by a reload; neighbors in the range dial its endpoint, (c) one with the password and (d) one without | The group's listener holds one entry per range with the password. (c) completes a signed handshake, is built as a member, gets OPEN once the barrier lifts, and its session exchanges signed KEEPALIVEs. (d) reaches no accept: no member, counter or refusal record appears | The kernel's silent drop of (d) only: it is the RFC 2385 behavior (`[RFC2385-2.0-3]`) and Ze never sees the SYN |
| AC-2 | (a) A keyed group with `local ip auto`, on a port where a peer and another group each open a listener on their own address; (b) a keyed group with a wildcard local address; (c) two keyed groups with different local addresses, the same range and different passwords; (d) a keyed group with a local address whose own listener is not running, while a wildcard listener serves the port | (a) and (b): every listener of the group's listen port holds the group's entries; a neighbor with the password connects through each and becomes a member, and one without it reaches no accept on any. (c): each listener holds its own group's password for the range, and a neighbor connects to each address with that address's password. (d): the wildcard listener holds no entry of that group; a connection it accepts for the group is answered Cease 6/5 before a member is built, and the group's refusal record and `ze show doctor` name the wrong-listener case with its fix | (d) is the one survivor: the group cannot serve while its own listener is down, which `doctor-bgp-listener-down` reports with its cause and fix. No neighbor gets a session without the group's password |
| AC-3 | The entries computed for a listener, as a table of configurations: a keyed range alone; a key-less configured peer inside it; a keyed configured peer inside it; a configured peer inside it whose `md5 ip` is another address; a key-less group range nested in it; a keyed group range nested in it with another password, and a key-less configured peer inside the nested range; a keyed configured peer inside a nested key-less range; two groups stating one range; a group range equal to a configured peer's host prefix; an IPv6 range with a key-less peer inside; an active-only key-less configured peer inside a keyed range | The exact entries are asserted for each row, and for a set of probe addresses per row the key the entries resolve by longest match equals the key admission expects (the configured peer's, else the chosen group's, else none). In the nested keyed row no entry with the outer password lies inside the nested range. The active-only peer cuts no hole. On real sockets, the key-less configured peer inside the keyed range completes an unsigned handshake, and a member of the nested key-less group does too | None: an address resolves to exactly the key of its decision |
| AC-4 | One listen port serving (a) a keyed IPv4 peer and a listener bound on an IPv6 address, (b) a keyed IPv6 peer and a listener bound on an IPv4 address, (c) a listener bound on the IPv6 wildcard with keyed IPv4 and IPv6 peers and a group with ranges of both families | (a) and (b): the bind succeeds; the listener holds the entries of its own family only. (c): the listener holds both families' entries, the IPv4 ones written as IPv4-mapped addresses; an IPv4 dialer with the password and an IPv6 dialer with the password both complete a handshake | None |
| AC-5 | A connection reaches a dynamic group or member whose password the accepting listen socket did not hold for it: (a) accepted by the socket bound before a reload added the group's password, still in its accept goroutine when the reload ends; (b) held by an unstarted member when a pre-start reload adds the group's password (the in-place swap); (c) the same two with the password changed and with it removed; (d) arriving for a member that already exists | Each connection is answered with exactly one Cease 6/5 and closed. (a): no member is built, and `ActivePeers`, `peersConfigured` and `peersAddedTotal` do not move; the group's refusal record and `ze show doctor` (`doctor-bgp-dynamic-peer-refused`) carry the case and its fix line. (b): the connection is taken from the slot, the member stays unstarted with an empty slot, and after the barrier the neighbor's next signed connection is adopted and answered with OPEN. (d): the member keeps its state, and the refusal is recorded for it under `doctor-bgp-inbound-refused`. No refusal line, record or finding prints a key | None: a connection whose socket lacks the required key never becomes a session. A connection whose socket holds the required key is never refused |
| AC-6 | A reload on a running reactor (a) adds, (b) changes or (c) removes a group's password; (d) adds or removes a range; (e) removes the group; (f) adds, then removes, a key-less configured peer inside a keyed range; (g) makes a change whose rebind the kernel refuses | (a) to (e): every listener whose wanted set changed is rebound before any member is removed, under its original stored key; after (a) and (b) only the new password connects, after (c) and (e) only a key-less neighbor reaches accept, and a started member of the group is restarted with Cease 6/6 by the existing plan. (f): the range is split around the peer after the add and whole again after the removal, through the dependency's sweep. (g): the reload is refused with the listen refusal, and the previous sockets, group set and members are in place, sessions included | (g) only when the restore is refused too: the dependency's survivor, the endpoint down and reported under `doctor-bgp-listener-down` |
| AC-7 | A member of a keyed group is built, and later leaves | No listener is rebound: the listeners are the same objects before and after. No entry for the member's address is in any bound set. The member's accepted socket signs its segments with the group's password | None |
| AC-8 | A listener bind or rebind is refused with `ENOMEM` while its set holds N keys, R of them pieces of group ranges cut around K key-less peers or ranges | The refusal is the dependency's (`AC-11` there), with N counting every entry, and its why adds the sentence naming R and K when R is above zero. The last line is the sysctl fix. With R zero the text is the dependency's | None |
| AC-9 | A passive dynamic group with `ttl { max 1; }`, (a) at load, (b) with the `ttl` added by a reload, (c) removed by a reload; a dialer whose socket accepts only TTL 255 | (a) and (b): every listener that serves the group is bound with listen TTL 255; the dialer completes the handshake, is built as a member and gets OPEN. (c): the listener is rebound with the TTL its remaining claimants require | None |
| AC-10 | A dynamic group whose `connection > md5` states `ip`, with and without `password` | The group is refused by the route its other parse refusals take, with `bgp/group <name>: md5 ip names one address and a dynamic group authenticates its ranges` and the line `fix: delete bgp group <name> connection md5 ip`. A peer with `md5 ip` is accepted as today | None |
| AC-11 | Ze runs against FRR 10.7.1 in `bgp-md5-dynamic-group-frr`: Ze has a passive dynamic group whose range covers FRR's address, with a password; FRR has a neighbor toward Ze with the same password | FRR reaches Established and holds the route Ze announces. The steps then remove FRR's password over vtysh: FRR leaves Established and does not reach it again within the bound, and Ze holds no member for FRR's address. The steps then set the password again: FRR reaches Established again | None: the last step shows the absence in the middle is the missing password and not a broken lab |
| AC-12 | Ze runs against FRR 10.7.1 in `bgp-gtsm-dynamic-group-frr`: Ze has a passive dynamic group whose range covers FRR's address, with `ttl { max 1; }`; FRR has a neighbor toward Ze with `ttl-security hops 1` | FRR reaches Established | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures a dynamic group with a TCP-MD5 password for a range of route-server clients, and gives the clients the password | config load → `SetDynamicGroups` → `startMultiListeners` binds the listener with the range entry → client's signed SYN accepted → predicate holds → member built → OPEN after the barrier | `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped`, interop `bgp-md5-dynamic-group-frr` |
| 2 | Rotates the group's password by a reload | `ApplyConfigDiff` → dynamic step → sweep rebinds → started members restarted with Cease 6/6 → clients reconnect with the new password | `TestDynamicGroupPasswordChangeRebindsItsListeners` |
| 3 | Configures a dynamic group with GTSM | config load → listener bound with TTL 255 → SYN-ACK passes the client's floor → member built | `TestDynamicGroupTTLIsOnItsListener`, interop `bgp-gtsm-dynamic-group-frr` |
| 4 | Writes `md5 ip` on a dynamic group | `ze config validate` → `ParseDynamicGroupTemplate` → refusal with the line to delete | `test/parse/bgp-dynamic-group-md5-ip-refused.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped` | AC-1 (a), (c), (d), A-1, tagged `RFC requirement: RFC2385-2.0-6`: on Linux loopback, a keyed group binds a range entry; a dialer with the key completes the handshake, becomes a member and exchanges signed KEEPALIVEs after the barrier; a dialer without it gets no accept, and no member, counter or refusal record appears | |
| `TestListenerEntriesResolveLikeAdmission` | AC-3, R-1, R-2: the table of AC-3, asserting the exact entries of each row and, per probe address, that the entries resolve to the key of the configured peer or of the group `findDynamicGroupEligible` chooses | |
| `TestListenerServesTheGroupsAdmittedAtItsEndpoint` | AC-2 (a), (b), (c) and the wildcard half of (d): for listeners bound on an address, on the IPv4 wildcard and on the IPv6 wildcard, the groups whose entries the set holds are the groups the admission function admits at that endpoint | |
| `TestDynamicGroupAutoLocalIsKeyedOnEveryListenerOfItsPort` | AC-2 (a), (b) on real sockets: a neighbor with the password connects through two listeners of the port and one without it reaches no accept on either | |
| `TestDynamicGroupMD5KeylessStaticPeerInsideKeyedRangeConnects` | AC-3 on real sockets: the key-less configured peer inside the keyed range completes an unsigned handshake, and a member of the nested key-less group too | |
| `TestListenerOptionsFollowTheSocketFamily` | AC-4, A-2: the three rows of AC-4 on real sockets; the mixed-family rows are red at HEAD with `EINVAL` | |
| `TestSetTCPMD5SigInstallsAPrefixKey` | The network half of AC-1 and AC-4: an entry shorter than a host prefix is installed with the extended option, and a dialer inside the prefix with the key completes a handshake while one outside it without a key also does; an IPv4 entry on an IPv6 socket is accepted; a host entry is installed as today | |
| `TestDynamicGroupPredicateRefusesBeforeMemberIsBuilt` | AC-5 (a), (c), (d) and AC-2 (d), tagged `RFC requirement: RFC4486-4-5`: each case gets one Cease 6/5; no member is built and no counter moves; the refusal record holds the case's why and fix; an existing member keeps its state | |
| `TestDynamicGroupRefusalNamesTheCaseAndItsFix` | The refusal text, as a table over the four cases: the group, the neighbor, the endpoint and the fix line of the case, and no key | |
| `TestDynamicMemberInPlaceSwapRechecksHeldInbound` | AC-5 (b): a pre-start reload that adds the password refuses the unstarted member's held key-less connection with one Cease 6/5, leaves the member unstarted with an empty slot, and a later signed connection is adopted and answered with OPEN after the barrier | |
| `TestDynamicGroupPasswordChangeRebindsItsListeners` | AC-6 (a) to (f): each change rebinds exactly the listeners whose wanted set changed, before a member is removed; the connecting neighbors are as AC-6 says | |
| `TestDynamicStepRebindRefusalRefusesTheReload` | AC-6 (g): with the listen factory seam refusing the rebind, the reload returns the listen refusal, and the sockets, group set, members and sessions equal their pre-call snapshot | |
| `TestDynamicMemberCausesNoRebind` | AC-7: the listeners are the same objects before a member arrives and after it leaves, and no bound set holds an entry at the member's address | |
| `TestListenErrorOptionMemoryNamesTheRangePieces` | AC-8: the why with pieces and key-less counts above zero, and the dependency's text with them at zero | |
| `TestDynamicGroupTTLIsOnItsListener` | AC-9, A-3, tagged `RFC requirement: RFC5082-3-1`: on Linux loopback, a dialer whose socket accepts only TTL 255 completes the handshake with a GTSM group's listener and becomes a member; adding and removing the group's `ttl` by a reload rebinds | |
| `TestParseDynamicGroupTemplateRefusesMD5IP` | AC-10: the refusal text and fix for a group, and a peer with `md5 ip` still parses | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Prefix length of an entry on an IPv4 socket, and of an IPv4 entry on an IPv6 socket | 0-32 | 32 | N/A | 33 (never produced: a range is a parsed IPv4 prefix; the kernel answers `EINVAL`) |
| Prefix length of an IPv6 entry | 0-128 | 128 | N/A | 129 (never produced; the kernel answers `EINVAL`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bgp-dynamic-group-md5-ip-refused` | `test/parse/bgp-dynamic-group-md5-ip-refused.ci` | An operator validates a configuration whose dynamic group states `md5 ip` and reads the refusal with the line to delete | |
| `dynamic-group-static-peer-wins` (existing) | `test/plugin/dynamic-group-static-peer-wins.ci` | A configured peer inside a group's range keeps its own session | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-md5-dynamic-group-frr` | `test/interop/scenarios/bgp-md5-dynamic-group-frr/` | FRR 10.7.1 | AC-11. `ze.conf` has a passive dynamic group with a local address, a range covering FRR's lab address, a password and a route to announce; `frr.conf` has a neighbor toward Ze with the same password, on the addresses of `bgp-md5-auth-frr`. Steps in the step table of `checkers.go`: FRR's session Established; FRR holds Ze's route; vtysh `no neighbor <ze> password`; FRR's neighbor state leaves Established; after the bound, FRR's state is still not Established and Ze's peer list holds no member at FRR's address; vtysh `neighbor <ze> password <password>`; FRR's session Established. Each step reads a state (FRR's neighbor JSON, FRR's route table, Ze's peer list). FRR's side rests on `bgp_connect`, `bgp_md5_set_connect` and `peer_password_unset` (Facts). Red before the fix at the first step: Ze's listen socket holds no key for FRR's address and drops its signed SYNs | |
| `bgp-gtsm-dynamic-group-frr` | `test/interop/scenarios/bgp-gtsm-dynamic-group-frr/` | FRR 10.7.1 | AC-12. `ze.conf` has a passive dynamic group with `ttl { max 1; }`; `frr.conf` has `neighbor <ze> ttl-security hops 1`. One step: FRR's session Established. FRR's side rests on `bgp_connect` and `bgp_set_socket_ttl` (Facts). Red before the fix: Ze's SYN-ACK leaves with the default TTL and FRR's dialing socket drops it | |

## Subsystems changed
- `internal/component/bgp/reactor` - the option set of a listener is computed for its bound endpoint and gains the entries and the TTL of the dynamic groups it serves; one admission function serves a connection and a listener; the predicate judges a group before its member is built, an existing member, and a held connection after an in-place swap; the dynamic step of a reload runs the port sweep before it removes a member; the group template parse refuses `md5 ip`.
- `internal/core/network` - an MD5 entry carries a prefix length; the Linux setter uses the extended option for an entry shorter than a host prefix and writes an IPv4 entry on an IPv6 socket as an IPv4-mapped address; `ListenSite` and the `ENOMEM` why carry the piece and key-less counts. The other platforms keep their behavior (outside the release).
- `internal/le/interoplab/bgp` - the steps of the two scenarios.
- `test/interop/scenarios/bgp-md5-dynamic-group-frr` - the scenario's `ze.conf` and `frr.conf`.
- `test/interop/scenarios/bgp-gtsm-dynamic-group-frr` - the scenario's `ze.conf` and `frr.conf`.
- `test/parse` - the functional test of the `md5 ip` refusal.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No new leaf or RPC |
| YANG validation constraints | N-A | The `md5 ip` refusal depends on the group being dynamic, which the group parse knows and a leaf constraint does not |
| YANG custom validators | N-A | Same reason; the refusal sits beside the parser's other `md5` refusals |
| CLI commands/flags | N-A | No command |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No schema change |
| Functional test for new RPC/API | N-A | No RPC; the refusal has `test/parse/bgp-dynamic-group-md5-ip-refused.ci` |
| Pipe completeness | N-A | No output |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | No | No new dependency: TCP-MD5 on the host is already checked by `bgp-md5` (`doctorCheckBGPMD5`), which reads groups too, and the extended option is in every kernel Ze supports |
| Doctor code per problem class | Yes | A connection refused before a member is built: `doctor-bgp-dynamic-peer-refused` (runtime, the group's record). A connection refused for an existing member: `doctor-bgp-inbound-refused` (runtime, the dependency's record). A refused bind or rebind: `doctor-bgp-listen` in the log and `doctor-bgp-listener-down` in `ze show doctor` |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/dynamic-peer-groups.md`: TCP-MD5 and GTSM on a dynamic group, with the two scenarios as evidence |
| 2 | Config syntax changed? | Yes | `docs/architecture/config/syntax.md`, "connection (transport-level)": `md5 ip` is refused on a dynamic group |
| 3 | CLI command added/changed? | No | No command |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/bgp-peering.md`: replace the two "not enforced yet" paragraphs (added on 2026-12-08 to correct the claim) with what a group's password and `ttl` do, the split around a key-less configured peer, and the `md5 ip` refusal |
| 7 | Wire format changed? | No | No message encoding |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc2385.md` (`[RFC2385-2.0-6]`: the dynamic group's listener as an enforcement site), `standards/rfc/short/rfc5082.md` (`[RFC5082-3-1]`: the SYN-ACK of a group's listener), `standards/rfc/short/rfc4486.md` (`[RFC4486-4-5]`: a group's refused connection); each tagged test with its discrimination record from `./le rfc record` in the same change |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: the two scenarios |
| 11 | Affects daemon comparison? | No | `docs/comparison.md` already answers Yes for TCP MD5 and GTSM, with no row for dynamic groups |
| 12 | Internal architecture changed? | Yes | `docs/architecture/behavior/peer-lifecycle.md`: "When a passive peer gets its listener" (the set of a listener, the groups it serves, the family rule, the sweep of the dynamic step, the judgment of a member), "What a refused listener tells the operator" (the `ENOMEM` why), and the two Facts rows on today's defect corrected; `docs/architecture/core-design.md` (the TCP MD5 section `md5_linux.go` names, for the prefix key) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/release/fixes/spec-bgp-dynamic-group-md5-listener.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/bgp-peering.md`, the dynamic group example: verify it against the parser after the `md5 ip` refusal |

## Design presentation

### What changes

A listener carries what the dynamic groups it serves require: each group's TCP-MD5 password as a Linux prefix key per range, and the TTL its members send with. A neighbor with the password connects; one without it is dropped by the kernel. A connection whose listen socket did not hold the group's password is refused before a member is built.

### Before and after

1. **Operator configures `group rs-clients` with `ip dynamic`, range `192.0.2.0/24`, `local ip 192.0.2.1` and `md5 { password s3cret123; }`.**
   - **Before:** no listen socket holds the password. Client `192.0.2.7`, configured with the password, never connects. Client `192.0.2.8`, with no password, is accepted, built as `dyn-192.0.2.8` and runs unauthenticated.
   - **After:** the listener on `192.0.2.1:179` holds the password for `192.0.2.0/24`. `192.0.2.7` connects, becomes a member and gets OPEN. The SYNs of `192.0.2.8` are dropped by the kernel.
2. **The same group, with a configured peer `192.0.2.50` that has no password.**
   - **After:** the range is bound as the prefixes that cover `192.0.2.0/24` less `192.0.2.50` (eight entries), so `192.0.2.50` connects without a password and every other address needs the group's.
3. **The same group with `local ip auto`, on a port where two peers listen on `192.0.2.1` and `198.51.100.1`.**
   - **After:** both listeners hold the group's password for the range. A client connects to either address with the password.
4. **A reload changes the group's password while `192.0.2.7` is Established.**
   - **After:** the listener is rebound with the new password, the member is told Cease / Other Configuration Change as today, and it reconnects once its router has the new password.
5. **Operator configures `group fabric` with `ip dynamic` and `ttl { max 1; }`.**
   - **Before:** no session establishes with a neighbor that enforces GTSM: Ze's SYN-ACK leaves with the default TTL.
   - **After:** the SYN-ACK leaves with TTL 255 and the session establishes.
6. **Operator writes `md5 { password x; ip 192.0.2.9; }` on a dynamic group.**
   - **Before:** accepted, and `ip` does nothing.
   - **After:** refused: `bgp/group fabric: md5 ip names one address and a dynamic group authenticates its ranges`, then `fix: delete bgp group fabric connection md5 ip`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Refuse a TCP-MD5 password on a dynamic group | RFC 2385 serves the configuration, FRR serves it with the same kernel option, and Linux provides the primitive: there is no Linux limit to name, so a refusal would remove a capability Ze ships |
| Put a group's entries only on the listener bound on the group's local address (the refused design) | An `auto` or wildcard group has no such listener, so its password would be on no socket (finding 1) |
| Put every group's entries on every listener of the port, as host keys are today | Two groups on different local addresses with one range and different passwords would contend for one entry on each socket; the admission rule already says which listener serves which group |
| Refuse a key-less configured peer or range inside a keyed range, as FRR's behavior implies (it sets one key for the whole range) | Ze gives a configured peer its address before any group, and Linux can serve both by splitting the range; a refusal would reject a configuration the kernel can apply exactly |
| Give each member a host key on the listen socket | A member exists only after its connection was accepted, and its key would make every sweep rebind every listener (finding 3); the range entry already covers it |
| Split an outer range around every key-less address inside it, whatever lies between (the refused design) | Its pieces override a more specific keyed range (finding 2) |
| Log a refused rebind in the dynamic step and keep the reload | The listener would carry the previous configuration's keys under the new configuration; a reload that cannot be served is refused as a whole |
| Fix the GTSM `ttl` in a spec of its own | It is one more field of the same per-listener option set, computed from the same served groups, rebound by the same sweep: a second spec would change the same function twice |

### Documents departed from

none

### Choices for Thomas

none. Every question the design met is answered by RFC 2385, RFC 5082, RFC 4486, the admission rule of `docs/architecture/config/syntax.md`, the exact-or-refuse rule of `ai/doors/system.md`, or the decision row of 2026-11-26 on a reload that cannot be served. No cited fact is `unverified`; the three inferences the design draws from verified facts are assumptions A-1 to A-3, each with the red test that settles it.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the failing tests of the Wiring Test table.
   - Tests: `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped`, `TestDynamicGroupPasswordChangeRebindsItsListeners`, `TestDynamicGroupTTLIsOnItsListener`, `test/parse/bgp-dynamic-group-md5-ip-refused.ci`
   - Verify: each is red at HEAD for the reason its row names
2. **Phase: The network half** -- the prefix length on an MD5 entry, the extended option, the IPv4-mapped form on an IPv6 socket, with an `// RFC 2385 Section 2.0:` quote of `[RFC2385-2.0-6]` above the setter; the two counts on `ListenSite` and the `ENOMEM` why.
   - Tests: `TestSetTCPMD5SigInstallsAPrefixKey`, `TestListenErrorOptionMemoryNamesTheRangePieces`
   - Verify: red, then green
3. **Phase: The set of a listener** -- the one admission function; the decisions, the entries and the family rule; the listen TTL of the served groups, with an `// RFC 5082 Section 3:` quote of `[RFC5082-3-1]`.
   - Tests: `TestListenerEntriesResolveLikeAdmission`, `TestListenerServesTheGroupsAdmittedAtItsEndpoint`, `TestDynamicGroupAutoLocalIsKeyedOnEveryListenerOfItsPort`, `TestDynamicGroupMD5KeylessStaticPeerInsideKeyedRangeConnects`, `TestListenerOptionsFollowTheSocketFamily`, `TestDynamicGroupTTLIsOnItsListener`, `TestDynamicMemberCausesNoRebind`
   - Verify: red, then green; the dependency's `TestDynamicMemberKeepsTodaysAdmissionAndCausesNoRebind` rewritten through `ze-test-judge` (R-7)
4. **Phase: The judgment of a member** -- the predicate before a member is built, for an existing member and after an in-place swap, with an `// RFC 4486 Section 4:` quote of `[RFC4486-4-5]`; the refusal cases and their record.
   - Tests: `TestDynamicGroupPredicateRefusesBeforeMemberIsBuilt`, `TestDynamicGroupRefusalNamesTheCaseAndItsFix`, `TestDynamicMemberInPlaceSwapRechecksHeldInbound`
   - Verify: red, then green
5. **Phase: The reload** -- the sweep of the dynamic step before removals, its refusal and its undo.
   - Tests: `TestDynamicGroupPasswordChangeRebindsItsListeners`, `TestDynamicStepRebindRefusalRefusesTheReload`
   - Verify: red, then green
6. **Phase: The `md5 ip` refusal** -- in the group template parse.
   - Tests: `TestParseDynamicGroupTemplateRefusesMD5IP`, `test/parse/bgp-dynamic-group-md5-ip-refused.ci`
   - Verify: red, then green
7. **Phase: Interop and pages** -- the two scenarios and their steps; the pages of the Documentation checklist.
   - Verify: the main thread runs each scenario green, reverts the group entries (for the MD5 scenario) and the group TTL (for the GTSM one), rebuilds the lab image, observes red, restores and observes green; `./le rfc record` for the three tags

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| One admission function | The groups a listener's set holds and the groups a connection's endpoint admits come from one function; no second copy of the local-address or port test exists |
| Entries | No piece of a split range lies inside a more specific keyed decision; a decision of a configured peer replaces a range of the same prefix; an address resolves to the key admission expects |
| Members | No member contributes an entry or a TTL; no member is built for a connection the predicate refuses; the in-place swap judges the held connection |
| Reload | The sweep of the dynamic step runs before any member is removed, and a refused rebind leaves the reload refused with nothing changed |
| Operator errors and doctor codes | Every refusal ends with the fix of its case; every `Warn` or `Error` line names its doctor code; no line, record or finding prints a key |
| Rule: `ai/rules/rfc-compliance.md` | The three RFC quotes sit above the code that enforces them, and each tagged test has its discrimination record |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The set of a listener, the judgment of a member, the reload | `./le test unit pkg path ./internal/component/bgp/reactor/ run "TestDynamicGroup\|TestDynamicMember\|TestDynamicStep\|TestListenerEntries\|TestListenerServes\|TestListenerOptions\|TestParseDynamicGroupTemplateRefusesMD5IP"` |
| The network half | `./le test unit pkg path ./internal/core/network/ run "TestSetTCPMD5SigInstallsAPrefixKey\|TestListenErrorOptionMemoryNamesTheRangePieces"` |
| The `md5 ip` refusal through the binary | `./le test functional parse` selecting `bgp-dynamic-group-md5-ip-refused` |
| The two scenarios | `./le test integration interop` selecting `bgp-md5-dynamic-group-frr`, then `bgp-gtsm-dynamic-group-frr`, each with its recorded red |
| RFC records | `./le rfc check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| TCP-MD5 bypass through a dynamic group | A neighbor in a keyed group's range without the password gets no member and no session on any listener: the kernel drops its SYNs where the group is served, and the predicate refuses it wherever else it was accepted. No address of a keyed range is free of a key unless a key-less configured peer or a more specific key-less range is configured for it |
| Wrong key accepted | A connection authenticated with another password (a previous one, another group's, a configured peer's) never becomes a session of the group |
| Secret in logs | A password appears in no log line, refusal record, report-bus warning or doctor finding |
| Resource exhaustion | The number of entries follows the configuration, never the number of members or of connections |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A-1, A-2 or A-3 breaks | The Facts row it rests on is wrong or misread: correct the row with its source, then → DESIGN |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The admission of a connection already held the answer to "which listener carries which group": the refused design looked for the group's "own" listener, and an `auto` group has none.
- "No key" cannot be written on a Linux socket, so only a key-less decision costs entries. A keyed decision inside a keyed range costs one.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| A listener carries the entries of the groups admission admits at its bound endpoint | The group's own listener only; every listener of the port for every group | One rule for the kernel and for admission; it covers `auto` and wildcard groups and keeps two groups on two addresses apart |
| A key-less decision cuts only its nearest enclosing keyed decision | Cut every enclosing keyed range | The other form overrides a nested keyed range (finding 2) |
| A member contributes nothing to a listen socket | A host key per member | The range entry covers it, the accepted socket holds the key, and the bound set stays a function of the configuration |
| The dynamic step rebinds before it removes, and a refused rebind refuses the reload | Log the refusal and apply the reload | A reload that cannot be served is refused as a whole (`docs/architecture/core-design.md`, decision of 2026-11-26), and nothing is torn down for it |
| The GTSM `ttl` of a group is fixed here | A spec of its own | Same option set, same served groups, same sweep |
| `md5 ip` on a dynamic group is refused | Ignore it as today | A leaf that is accepted and does nothing is a silent wrong answer; no socket can honor one address for a range |

## Known Limitations
- The TCP-MD5 and TTL setters of the other platforms (`md5_freebsd.go`, `md5_darwin.go`) are unchanged: production is Linux (`ai/META-DECISIONS.md`).
- A group with a local address whose own listener is down serves no neighbor until that listener runs (AC-2 (d)); the down listener is reported with its fix.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 2385 Section 2.0 (`[RFC2385-2.0-6]`, `[RFC2385-2.0-3]`) | A dynamic group with a password: every listener that serves it holds the password for its ranges, the kernel signs and checks every segment of a member's connection and drops an unsigned or wrongly signed SYN with no response, and a connection accepted without the key is refused before a member is built | A dynamic group with no password stays unauthenticated as configured; a configured peer keeps its own key, or none, inside a keyed range | `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped`, `TestDynamicGroupPredicateRefusesBeforeMemberIsBuilt`, `TestDynamicMemberInPlaceSwapRechecksHeldInbound`, interop `bgp-md5-dynamic-group-frr` | `TestDynamicGroupMD5KeylessStaticPeerInsideKeyedRangeConnects`, `TestListenerEntriesResolveLikeAdmission` |
| RFC 5082 Section 3 (`[RFC5082-3-1]`) | A dynamic group with `ttl { max <n>; }`: the SYN-ACK to its neighbor leaves with TTL 255 | A group with no `ttl` sends with the default TTL; `ttl { set <n>; }` sends with that value | `TestDynamicGroupTTLIsOnItsListener`, interop `bgp-gtsm-dynamic-group-frr` | `TestDynamicGroupTTLIsOnItsListener` (the listener's TTL is the highest its claimants require, and none when no claimant states one) |
| RFC 4486 Section 4 (`[RFC4486-4-5]`) | A connection Ze accepted and disallows for a dynamic group or member gets Cease / Connection Rejected | None | `TestDynamicGroupPredicateRefusesBeforeMemberIsBuilt` | None: no option changes the subcode |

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
- [ ] AC-1 to AC-12 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] A-1, A-2 and A-3 confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests `bgp-md5-dynamic-group-frr` and `bgp-gtsm-dynamic-group-frr` green, and each red with its fix reverted (main thread)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-bgp-dynamic-group-md5-listener.md` only, in the same `./le commit create` script
