# Spec: bgp-dynamic-group-md5-listener

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Shipped-daemon defect in a feature Ze advertises (a dynamic group's member inherits MD5, `docs/guide/bgp-peering.md`): a dynamic group's TCP-MD5 password is bound on no listen socket, so a key-less neighbor in the group's range gets an unauthenticated session, which RFC 2385 exists to prevent, while a neighbor configured with the password can never connect |
| RFC gaps | - |
| Depends | `spec-bgp-add-peer-listener-defects` (its Part 4: the option set a listener was bound with, carried with each accepted connection; the adoption predicate, which judges configured peers only and skips dynamic members until this spec lands; the port sweep; `doctor-bgp-inbound-refused`; the `ENOMEM` answer of `network.ListenError`). This spec extends that predicate and bound set to dynamic members |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This defect was Part 5 of `plan/release/fixes/spec-bgp-add-peer-listener-defects.md` until 2026-12-08. Its design there (bind each password-carrying group's key on the group's own listener as a Linux prefix key per range, split around the key-less peers and ranges inside it) was refused by the third design judge (digest `6dcd89163736`), and the main session moved it here whole, because a problem that needs a design of its own is not fixed inside the work in hand (`ai/META-DECISIONS.md`, "How agents work"). Everything Part 5 carried is below: its Current Behavior, the FRR precedent, the prefix-key mechanism and the Facts rows it rests on, its ACs (AC-8 and AC-9 there, AC-1 and AC-2 here), their tests, the `bgp-md5-dynamic-group-frr` scenario, its assumption (A-7 there, A-1 here) and risks (R-10 to R-12 there, R-3 to R-5 here), and the judge's five findings as open design questions this spec must answer before it leaves `skeleton`.

| Producer | What the operator meets today | Intended observable fix (the refused design, the starting point) |
|----------|-------------------------------|-------------------------------------------------------------------|
| `md5PeersForListener` (`reactor.go`), `setTCPMD5Sig` (`internal/core/network/md5_linux.go`), `buildDynamicPeerSettings`, `tryCreateDynamicPeerAt` and `planDynamicGroupsLocked` (`reactor_dynamic.go`) | A member inherits its group's `MD5Key` (`buildDynamicPeerSettings` copies the whole template), and nothing refuses a password on a dynamic group, but the listen socket's key set is built from `r.peers` alone and installed one address at a time, so no listen socket carries a group's key before a member exists. A neighbor in the group's range that has no password is accepted, built as a member and runs its session unauthenticated (`[RFC2385-2.0-6]`); a neighbor that has the password can never connect, because Linux drops a signed SYN from an address its listen socket holds no key for. A pre-start reload that adds or changes the group's password updates an unstarted member in place (`*dst = *src`), with no hand-off, so the member's held key-less connection is adopted when the barrier lifts | Ze binds each password-carrying dynamic group's key on the listen socket of the group's local address and listen port as a Linux prefix key, one per range (`TCP_MD5SIG_EXT` with `TCP_MD5SIG_FLAG_PREFIX`, as FRR does for a listen range), carving out the key-less peers and key-less group ranges inside it so Linux resolves every address to the key Ze expects; those entries join the bound set the adoption predicate reads; a member is built only when the predicate holds for the group's key at the remote address, and the in-place swap of an unstarted member runs the predicate on its held connection. A neighbor with the group's password connects and gets OPEN; one without it is dropped by the kernel, or refused with Cease 6/5 when an older listen socket accepted it |

### Open design questions (the third judge's findings 1 to 5, copied with their evidence)

Each must be answered, and the answer verified at the producer, before this spec moves to `design`. Findings 1 to 4 below quote the judge; the bracketed notes are the move's.

1. **A keyed dynamic group with `local ip auto` or a wildcard local address gets no key anywhere.** `applyLocalAddress` (reactor/config_nexthop_form.go) accepts `auto` and leaves `LocalAddress` invalid; `dynamicPeerAcceptsPort` (reactor_dynamic.go) serves such a group on the global listener `r.listener`; docs/architecture/config/syntax.md, "connection (transport-level)": "An `auto` local address accepts any local address on the group's listen port. Explicit wildcard addresses `0.0.0.0` and `::` retain TCP wildcard binding semantics". `resolveDynamicGroup` (bgp/config/resolve.go) requires no local address. The refused design puts a group's entries "on its own local-address listener only, never on a wildcard listener" (its Behavior to change; Data Flow step 5 "whose local address and listen port are that listener's"; R-12). For an `auto` group no listener matches, so after the change: the keyed neighbor's signed SYN is still dropped on `r.listener` (the defect unchanged) and every key-less neighbor is accepted and refused by the predicate with Cease 6/5 forever, under a fix ("configure the group's password on the neighbor") that makes the kernel drop it. The group can never work, and no AC covers it. For an explicit `0.0.0.0` group the "own listener" IS a wildcard listener, which the text forbids. Fix the design: say where an auto-local or wildcard group's prefix entries go (the listener its members are accepted on, with the contention rule for two groups), or refuse the configuration at verify with its reason; add the AC row and test.
2. **The split corrupts a more specific keyed range.** The refused design: "A keyed entry ... is split around every key-less address or range strictly inside it on that listener". Take group G1 10.0.0.0/16 key A, nested group G2 10.0.1.0/24 key B on the same listener (`findDynamicGroupEligible` chooses the longest range, syntax.md), and a key-less static peer 10.0.1.5. Splitting G1 around 10.0.1.5 yields 10.0.1.4/32, 10.0.1.6/31, 10.0.1.0/30, ..., 10.0.1.128/25: all inside G2 and longer than /24, so `better_md5_match` gives them key A. A G2 neighbor at 10.0.1.4 with key B is dropped by the kernel; one with key A is accepted and refused by the predicate (expects B). The same holds for a key-less group range nested inside G2. A hole must be cut only from the most specific keyed entry that encloses it (no piece of an entry may extend into a more specific keyed entry). `TestDynamicGroupMD5RangeIsSplitAroundKeylessPeers` has no nested-keyed-ranges row.
3. **Member host entries make every sweep rebind every listener on the port.** The refused set is `md5PeersForListener(port)` as host entries plus group prefix entries. `md5PeersForListener` (reactor.go) adds every peer in `r.peers` with an `MD5Key`, and `createDynamicPeer` puts each keyed-group member there with the inherited key (`buildDynamicPeerSettings`), without passing through `addPeerLocked`. So once one member exists, the bound set of every listener on the port differs from `newListenerFactory`'s, and every later sweep (AddPeer on the port, removal with claimants, `installDynamicGroupsLocked` on any dynamic reconcile) rebinds all of them, resetting their accept backlogs for no kernel-visible change, and installs one redundant host key per member on every listener (max-peers defaults to 1000, resolve.go), which the option-memory budget (R-3) does not count. Define a member's contribution (a member covered by its group's prefix entry with the same key adds no host entry, or compare resolutions rather than entry lists), and say when stale member entries leave the socket. [`spec-bgp-add-peer-listener-defects` now keeps dynamic members out of `md5PeersForListener` and `listenTTLForListener` altogether; this spec decides what a member contributes once group entries exist.]
4. **The `ENOMEM` refusal names no working fix.** The refused R-10: "The refusal is a bind refusal like any other: `listenRefusal` names the endpoint and owner". `network.ListenError` (internal/core/network/listen_error.go) maps anything not EACCES/EPERM/EADDRINUSE/EADDRNOTAVAIL to "the kernel refused to open the listening socket" with fix `ze doctor`; the doctor bind probe (doctor/checks_listener.go) binds with no TCP-MD5 keys, so it cannot reproduce or explain the failure, and the `doctor-bgp-listener-down` fix (`ze show interface` / the log) does not either. ai/rules/user-facing-errors.md requires the exact fix. State the why and fix for a key set the kernel refuses for memory (the per-socket option memory, `net.core.optmem_max`, and the key-less peers or ranges that multiply the entries), and the count the design bounds itself to. [`spec-bgp-add-peer-listener-defects` adds the `ENOMEM` arm of `ListenError` with the key count and the `set sysctl setting net.core.optmem_max value <M>` fix for host keys; this spec owes the count its prefix pieces add, and a why that names the key-less peers or ranges multiplying them.]
5. **Technical facts with no Facts row.** The design rests on three kernel facts: (a) "Linux delivers a connection to the most specific bound socket" (the refused Behavior to change; R-5 here), not verified by the judge and still with no Facts row: it owes its row with source and status, IPv4 and IPv6 (read the listener lookup and its scoring, and their IPv6 counterparts, at the tag the other rows cite); (b) the child socket gets the key the listener's lookup returns for the remote address, as a host entry (A-1 here), now a row of `docs/architecture/behavior/peer-lifecycle.md`, Facts, read at v6.12 in `tcp_v4_syn_recv_sock` and `tcp_v6_syn_recv_sock`; (c) each key is charged to the socket's option memory (R-3 here), now a row of the same Facts, read at v6.12 in `__tcp_md5_do_add`, `sock_kmalloc` and `preinit_net_sysctl` (default 128 KiB). The judge did not read `tcp_v6_parse_md5_keys` (the IPv6 prefix length up to 128); the existing prefix-key Facts row cites it.

Found while moving, to verify at the producer during research: `listenTTLForListener` (reactor.go) takes the highest `OutTTL` of the peers in `r.peers` only, so a passive dynamic group with GTSM (`ttl`) gets no listen TTL on its listener either, and its SYN-ACK leaves with the default TTL, which a GTSM neighbor's TTL floor drops. The group's listen options (key and TTL) are one question.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - "When a passive peer gets its listener", "What a refused listener tells the operator", and `## Facts` (the TCP-MD5 rows)
  → Constraint: a listen socket's key set decides which SYNs reach accept; an accepted socket gets the key its listen socket held for the remote address.
- [ ] `docs/architecture/config/syntax.md` - "connection (transport-level)": `auto` and wildcard local addresses of a dynamic group, the longest-range choice among groups
  → Constraint: an `auto` group accepts on any local address of its listen port (finding 1).
- [ ] `docs/architecture/testing/interop.md` - "Scenario Structure", "Prove a scenario discriminates"
  → Constraint: the scenario is proven red with the fix reverted.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2385.md` - `[RFC2385-2.0-6]` (every segment of a protected connection is signed), `[RFC2385-2.0-3]` (a failing segment is dropped with no response)
  → Constraint: a group with a password protects its members' connections.

**Key insights:**
- A dynamic group's password can only be on its listener as a prefix key: Linux sets a key for an address prefix only through `TCP_MD5SIG_EXT` with `TCP_MD5SIG_FLAG_PREFIX`, resolves a remote address to its longest matching key, holds one key per address and prefix length, and drops an unsigned SYN from an address it holds a key for and a signed one from an address it holds none for (`docs/architecture/behavior/peer-lifecycle.md`, Facts). There is no "no key" entry, so a key-less peer inside a keyed range is served only by splitting that range around it (finding 2 bounds how). FRR 10.7.1 binds a listen-range password the same way (same Facts).

## Current Behavior (MANDATORY)

**Source files read:** moved from `spec-bgp-add-peer-listener-defects` as verified there on 2026-12-08 (`applyLocalAddress` and `resolveDynamicGroup` re-read on 2026-12-08 for the move); re-verify at HEAD when research starts.
- [ ] `internal/component/bgp/reactor/reactor_dynamic.go` - `buildDynamicPeerSettings` copies the whole group template into a member, its `MD5Key` included, and no configuration check refuses a password on a dynamic group (the `bgp-md5` doctor check, `internal/component/bgp/config/doctor_checks.go` `doctorCheckBGPMD5`, reports only a host that cannot use TCP-MD5). `installDynamicGroupsLocked` opens a listener for a group only when its pair has none (`startListenerForAddressPort` returns at once for a pair already listening) and never rebinds one, so a group's password changing on reload changes nothing on any socket. `tryCreateDynamicPeerAt` chooses the group by the connection's local endpoint and the longest matching range (`findDynamicGroupEligible`, the first group in configuration order among equal ranges) and calls `createDynamicPeer`, which publishes the member (peer map, `ActivePeers`, forward weights and pool, `peersConfigured`, `peersAddedTotal`) before `acceptOrReject` sees the connection; a group that cannot build its member records the refusal on `DynamicGroupConfig.Refusals` and logs it under `doctor-bgp-dynamic-peer-refused`, which `Reactor.doctorSnapshot` (`doctor_snapshot.go`) reports with its fix and `register_doctor_runtime.go` declares. When a group's change costs a restart and the member is unstarted (`!r.peersStarted && !peer.releasedAfterRefusal`), `planDynamicGroupsLocked` queues a swap whose apply is `*dst = *src`; `swapPeerJournaled` applies it to the same `*Peer`, so a key-less connection the member holds stays in its inbound slot and is accepted when the barrier lifts, whatever the group's new password. `dynamicPeerAcceptsPort` decides which listen port serves a group.
- [ ] `internal/component/bgp/reactor/reactor.go` - `md5PeersForListener` builds a listener's key set from every peer in `r.peers` on the port (key at `MD5IP`, else `Address`), and from nothing else: no dynamic group's password is in it until a member exists, and a member exists only after the kernel accepted its connection (after `spec-bgp-add-peer-listener-defects` lands, members are skipped too). `listenTTLForListener` reads the same peers.
- [ ] `internal/core/network/network.go`, `md5_linux.go` - `MD5Peer` holds one address and a key, and `setTCPMD5Sig` installs it with plain `TCP_MD5SIG`, which takes no prefix length, so a key always covers one address (/32 or /128).
- [ ] `internal/component/bgp/reactor/config_nexthop_form.go` - `applyLocalAddress` refuses an absent `local ip`, and for `auto` returns with `LocalAddress` left invalid (finding 1).
- [ ] `internal/component/bgp/config/resolve.go` - `resolveDynamicGroup` checks the connection block, the ranges and `connect false`, and nothing about the local address; `max-peers` defaults to 1000 (findings 1 and 3).

**Behavior to preserve:**
- A dynamic group with no password stays unauthenticated as configured; a static peer's own password (host entry) and a key-less static peer inside a keyed range keep their own behaviour.
- Static-peer precedence over a dynamic group (`test/plugin/dynamic-group-static-peer-wins.ci`).

**Behavior to change (the refused design, kept as the starting point; each bullet is open to the questions above):**
- A listener's bound MD5 set gains dynamic group entries. For the listener bound on a dynamic group's local address and listen port (the alias-aware pair `listenerForAddressPort` matches), each range of a group with a password is an entry holding that password at the range's prefix length; a range claimed by two groups on that listener takes the key of the group `findDynamicGroupEligible` chooses for it (the first in configuration order). A keyed entry, a peer's per-address key or a group range, is split around every key-less address or range strictly inside it on that listener: each key-less peer on the port (static or dynamic member, at its MD5 address) and each key-less group range on that listener. The pieces are the shortest prefixes that cover the entry's range minus those holes, so Linux, which has no "no key" entry, resolves every address to the key Ze expects (finding 2: cut only from the most specific enclosing keyed entry). A group's entries go on its own local-address listener only, never on a wildcard listener: Linux delivers a connection to the most specific bound socket (finding 5a), so a group's neighbor reaches its own listener whenever that listener runs, and when it does not (its bind was refused and reported under `doctor-bgp-listen`) the predicate refuses the key-less connection the wildcard listener accepted (finding 1: an `auto` or wildcard group has no own listener).
- `MD5Peer` (`internal/core/network`) gains a prefix length, and `setTCPMD5Sig` installs an entry shorter than a host prefix with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX` (`tcpm_prefixlen`), a host entry exactly as today. A kernel refusal of the option fails the bind and reaches the operator through `listenRefusal` (finding 4).
- `tryCreateDynamicPeerAt` evaluates the predicate's MD5 half with the group's key at the remote address before `createDynamicPeer`, so a member is never published for a connection it may not take: on a miss no member is built, the connection gets Cease 6/5, and the refusal is recorded on the group (`DynamicGroupConfig.Refusals`) and logged under `doctor-bgp-dynamic-peer-refused` with the fix (configure the group's password on the neighbor), which `ze show doctor` already reports.
- The in-place swap of an unstarted dynamic member (`planDynamicGroupsLocked`, applied by `swapPeerJournaled`) runs the predicate on the member's held connection against the member's new settings after the apply; on a miss the held connection is taken from the slot and refused with Cease 6/5 outside `r.mu`, and the member stays unstarted with an empty slot until its neighbor connects again.
- `installDynamicGroupsLocked`, after installing the group set, runs the port sweep of `spec-bgp-add-peer-listener-defects` for every port a group listens on, so a password or range added, changed or removed rebinds the listener (refusals logged under `doctor-bgp-listen` with the restore rule).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Listen-socket option binding (TCP-MD5 keys, listen TTL) | `internal/component/bgp/reactor/reactor.go` (`md5PeersForListener`, `listenTTLForListener`, `newListenerFactory`); `internal/core/network/network.go` (`RealListenerFactory`) | Computes the MD5 key set and listen TTL from the peers when a listener is bound; after `spec-bgp-add-peer-listener-defects`, configured peers only, carried with each accepted connection and swept on change | Extends (proposed): the set gains each password-carrying group's ranges as prefix entries, split around key-less peers and ranges; open questions 1 to 3 |
| TCP-MD5 socket option | `internal/core/network/md5_linux.go` (`setTCPMD5Sig`, `ipToSockaddrStorage`); `network.go` (`MD5Peer`) | Installs one key per address with `TCP_MD5SIG` on the listen socket (and on the dialing socket) | Extends (proposed): `MD5Peer` carries a prefix length, and an entry shorter than a host prefix is installed with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX`; the dialing path and host entries are unchanged |
| Adoption predicate and `doctor-bgp-inbound-refused` | `plan/release/fixes/spec-bgp-add-peer-listener-defects.md`, Behavior to change (`acceptOrReject`, held hand-offs) | Judges a configured peer's connection against the bound set its listen socket carried; skips dynamic members | Extends: members are judged against their group's key, before a member is built and on the in-place swap |
| Dynamic group refusal record | `internal/component/bgp/reactor/reactor_dynamic.go` (`DynamicPeerRefusals`, `tryCreateDynamicPeerEligible`); `doctor_snapshot.go` (`Reactor.doctorSnapshot`); `register_doctor_runtime.go` | Records the count, last cause, fix and time of the connections a group could not build a member for, logs each under `doctor-bgp-dynamic-peer-refused`, and `ze show doctor` reports the last one with its fix | Extends: a member refused by the predicate before it is built is recorded and reported here with its case's fix |
| Option-memory refusal | `internal/core/network/listen_error.go` (`ListenError`, its `ENOMEM` arm added by `spec-bgp-add-peer-listener-defects`) | Names the key count of a refused keyed socket and the `net.core.optmem_max` fix | Extends: counts the prefix pieces and names what multiplies them (open question 4) |
| MD5 interop lab | `test/interop/scenarios/bgp-md5-auth-frr`; `internal/le/interoplab/bgp` (bespoke `register_*.go` checkers) | Runs Ze against FRR 10.7.1 with TCP-MD5 | Extends: `bgp-md5-dynamic-group-frr` proves a dynamic group's password on Ze's listener against FRR |

## Design documents

To derive with `./le spec design documents spec plan/release/fixes/spec-bgp-dynamic-group-md5-listener.md` when the design starts. The rows the refused design already carried for its facts and contract:

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the Current Behavior rests on | "A BGP listen socket carries TCP-MD5 keys only for single addresses: `md5PeersForListener` builds the key set from the peers in `r.peers` alone, and `setTCPMD5Sig` installs each with `TCP_MD5SIG`, which takes no prefix length, so no dynamic group's password is on any listen socket before a member exists" | agrees | The defect this spec fixes: a member's key reaches the socket only after the kernel accepted it, so the group's neighbors are either unauthenticated or never accepted. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the design rests on | "Linux binds a TCP-MD5 key to an address prefix when it is set with `TCP_MD5SIG_EXT` (32) and the flag `TCP_MD5SIG_FLAG_PREFIX` (0x1) in `tcpm_flags`, the prefix length in `tcpm_prefixlen` (at most 32 for IPv4, 128 for IPv6); a key set with plain `TCP_MD5SIG` always covers one address (/32 or /128)" | agrees | `setTCPMD5Sig` installs a group range with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX`, and a host entry with `TCP_MD5SIG` as today. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the design rests on | "For a remote address, Linux uses the matching key with the longest prefix (`better_md5_match`), and setting a key for an address and prefix length the socket already holds overwrites that key rather than adding a second one" | agrees | The predicate resolves the bound set by the same longest match; a range two groups claim on one listener gets one entry. Finding 2 constrains the split by the same rule. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact the design rests on | "Linux drops an unsigned segment from an address its socket holds a TCP-MD5 key for (`TCPMD5NOTFOUND`), and a signed segment from an address it holds no key for (`TCPMD5UNEXPECTED`), so a listen socket's key set decides which SYNs reach accept" | agrees | A key-less neighbor of a keyed group never reaches accept once the prefix key is bound, a keyed one does, and a key-less static peer inside a keyed range is served only because the range is split around it. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | fact A-1 rests on | "When a listen socket completes a handshake, Linux looks up the TCP-MD5 key the listen socket holds for the remote address (`tcp_md5_do_lookup` for IPv4, `tcp_v6_md5_do_lookup` for IPv6) and, when there is one, copies it to the accepted socket as a host key (/32 or /128) with `tcp_md5_key_copy`" | agrees | A member accepted under a prefix entry gets the group key as a host key on its socket, so the predicate's resolution describes the socket. |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | interop reference for what a dynamic group's listener owes | "FRR binds the password of a peer group with a `bgp listen range` on its listen socket as a prefix key: `bgp_md5_set_prefix` passes the range's prefix length to `bgp_md5_set_socket`, and `sockopt_tcp_signature_ext` sets it with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX` when the length is above zero" | agrees | Ze binds a dynamic group's password the same way. Where FRR puts the key for a listen range with no local address is the precedent finding 1 should read. |
| `standards/rfc/short/rfc2385.md` | Compliance Checklist | contract requirement the design rests on | "[RFC2385-2.0-6] [MUST] Every segment sent on a TCP connection to be protected against spoofing will contain the 16-byte MD5 digest produced by applying the MD5 algorithm to these items in the following order: 1. the TCP pseudo-header (in the order: source IP address, destination IP address, zero-padded protocol number, and segment length) 2. the TCP header, excluding options, and assuming a checksum of zero 3. the TCP segment data (if any) 4. an independently-specified key or password, known to both TCPs and presumably connection-specific (§2.0)" | agrees | A dynamic group with a password configures its members' connections as protected; binding the group key on the listener makes the kernel sign and check every segment of an accepted member connection. |
| `standards/rfc/short/rfc2385.md` | Compliance Checklist | contract requirement the AC-1 survivor rests on | "[RFC2385-2.0-3] [MUST] A failing comparison must result in the segment being dropped and must not produce any response back to the sender. (§2.0)" | agrees | A key-less or wrongly signed SYN to a group's listener is dropped by the kernel with no response; Ze adds no answer to it. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The startup bind of a dynamic group's listener (`startMultiListeners`, after `CreateReactorFromTree` called `SetDynamicGroups`), a group installed or changed by a reload (`SetDynamicGroups`, `ReconcilePeersWithJournal`, `ApplyConfigDiff`, `Reload`, entering `installDynamicGroupsLocked`), a connection a group's listener accepts (`handleListenerConnection` -> `peerForConnection` -> `tryCreateDynamicPeerAt`), and the in-place swap of an unstarted member (`planDynamicGroupsLocked` -> `swapPeerJournaled`).

### Transformation Path
1. (Refused design, open to questions 1 to 3.) `newListenerFactory`, computing the set for a listener at `(addr, port)`, takes the configured peers' host entries, adds one prefix entry per range of each dynamic group with a password whose local address and listen port are that listener's (the key of the group `findDynamicGroupEligible` would choose where two groups claim one range), and splits each keyed entry around the key-less peers on the port and the key-less group ranges on the listener inside it; `RealListenerFactory.Listen` installs host entries with `TCP_MD5SIG` and prefix entries with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX`. At startup `startMultiListeners` binds the group listeners with that set because the groups are installed before `StartWithContext`.
2. `installDynamicGroupsLocked`, after installing the group set, runs the port sweep for every port a group listens on, so a password or range added, changed or removed rebinds the listener (refusals logged under `doctor-bgp-listen` with the restore rule).
3. On accept, `tryCreateDynamicPeerAt` resolves the bound set carried with the connection at the remote address and compares it with the chosen group's key: on a match it builds the member as today and `acceptOrReject` runs the full predicate; on a miss it builds nothing, records the refusal on `dg.Refusals`, logs it under `doctor-bgp-dynamic-peer-refused` with the case's fix, and the handler writes Cease 6/5 and closes.
4. In the dynamic reconcile, after `swapPeerJournaled` applied an in-place swap to an unstarted member, the step evaluates the predicate on the member's held slot against its new settings and, on a miss, takes the connection from the slot and refuses it with Cease 6/5 after releasing `r.mu`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Reactor → kernel listen socket | `RealListenerFactory.Listen` `Control` callback, `TCP_MD5SIG` / `TCP_MD5SIG_EXT` | No |

### Changed-Wire Census

**Search evidence:** to do at design. The TCP-MD5 option is written and checked by the kernel; Ze changes which keys the listen socket holds. A neighbor of a dynamic group with a password completes a signed handshake and gets an OPEN where its SYNs were dropped, and a key-less one has its SYNs dropped where it got an unauthenticated session.

### Integration Points
- The adoption predicate, bound set and port sweep of `spec-bgp-add-peer-listener-defects`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An accepted socket inherits the key a listen socket's prefix entry gave its remote address, as it does for a host entry (A-7 of `spec-bgp-add-peer-listener-defects` before the move) | The kernel copies to the child socket the key its lookup returns for the remote address (`docs/architecture/behavior/peer-lifecycle.md`, Facts, `tcp_v4_syn_recv_sock`, `tcp_v6_syn_recv_sock`), and that lookup is the longest-prefix match over host and prefix entries alike (same Facts); FRR 10.7.1 serves its listen ranges on that behaviour (same Facts) | A member connection would run unsigned after a signed handshake, and the predicate's resolution would not describe the socket | Proven on Linux by `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped` (a session exchanges KEEPALIVEs signed with the group key over the accepted socket) and by the interop scenario `bgp-md5-dynamic-group-frr` | to validate in implementation |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-3 | (R-10 before the move) Splitting a keyed range around many key-less addresses produces many prefix entries on one socket (at most the range's free bits per hole), and Linux charges each key to the socket's option memory (`net.core.optmem_max`) | The bind of a group listener fails with `ENOMEM` on a configuration with many key-less peers inside a keyed range | Refused text: "the refusal is a bind refusal like any other". Open question 4: name the count and its multipliers in the `ENOMEM` arm; `TestDynamicGroupMD5RangeIsSplitAroundKeylessPeers` asserts the exact pieces |
| R-4 | (R-11 before the move) Two dynamic groups on one listener claim the same range with different passwords | Linux holds one key per address and prefix length, so the second set overwrites the first | The set takes one entry per range, the key of the group `findDynamicGroupEligible` already chooses for that range on that listener (the first in configuration order), so the kernel and the member build agree; the other group never gets a member for that range today either |
| R-5 | (R-12 before the move) A dynamic group's listener cannot bind (its bind refused), so its neighbors reach a wildcard listener that holds no group entry | A key-less neighbor of a keyed group is accepted on the wildcard listener | Refused text: the group entries are never on a wildcard listener, so the predicate in `tryCreateDynamicPeerAt` refuses it before a member is built (Cease 6/5, `doctor-bgp-dynamic-peer-refused`), and the refused bind is already reported under `doctor-bgp-listen` and `doctor-bgp-listener-down`. Open questions 1 and 5a: the most-specific-socket fact needs a Facts row, and an `auto` or wildcard group has no own listener |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Keyed dynamic groups: neighbors dropped by the kernel, or accepted unauthenticated; static peers inside a keyed range keyed wrongly |
| How is it reverted? | Single commit revert; no config or state migration |
| Who else touches this path? | `spec-bgp-add-peer-listener-defects` (the predicate, bound set and sweep this spec extends) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `Reactor.SetDynamicGroups` then `StartWithContext` with a password-carrying passive dynamic group, a real `Listener` and two dialers | → | `newListenerFactory` (group prefix entries, carve-out) → `RealListenerFactory.Listen` (`TCP_MD5SIG_EXT`) → `tryCreateDynamicPeerAt` (predicate) → `createDynamicPeer` | `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped` |
| `reactorAPIAdapter.ApplyConfigDiff` before `StartPeers`, adding a password to a dynamic group whose unstarted member holds a key-less connection | → | `planDynamicGroupsLocked` in-place swap → `swapPeerJournaled` → predicate on the held slot → Cease 6/5; `installDynamicGroupsLocked` port sweep rebind | `TestDynamicMemberInPlaceSwapRechecksHeldInbound` |
| Daemon with a dynamic group with a password and FRR configured with the same password | → | the whole path through the `ze` binary | interop `bgp-md5-dynamic-group-frr` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | (AC-8 before the move) A passive dynamic group with a password and a range is configured on a local address, (a) at load and (b) added by a reload; neighbors in the range dial the group's endpoint: (c) one with the password, (d) one without; (e) a key-less static peer and a static peer with its own password inside the range on the same port, and a key-less group range nested inside the keyed one; (f) a reload adds the password to a key-less group while a member it accepted without a key is unstarted and holds its connection (the in-place swap), and while a key-less connection accepted by the old socket is still in its accept goroutine; (g) a reload changes or removes the group's password | The group's listener holds one prefix entry per range with the group's password, split around the key-less peers and ranges inside it (the exact pieces asserted). (c) completes a signed handshake, is built as a member, and gets OPEN once the barrier lifts, its session exchanging signed KEEPALIVEs. (d) reaches no accept (the kernel drops its SYNs), no member is built and no counter moves. (e) the key-less static peer connects without a key, the keyed static peer connects with its own key, and a member of the nested key-less group connects without one. (f) the held connection is refused with exactly one Cease 6/5 and taken from the slot, the member stays unstarted with an empty slot, and after the barrier the neighbor's next, signed connection is adopted; the in-flight connection is refused with Cease 6/5 before any member is built, and the group's refusal record and `ze show doctor` (`doctor-bgp-dynamic-peer-refused`) name the group, the neighbor and the fix (configure the group's password on the neighbor). (g) the listener is rebound with the new set: after a change only the new password connects, after a removal only a key-less neighbor connects | The kernel drop of (d) is the one silent outcome, and it is permitted because it is the RFC 2385 behaviour (`[RFC2385-2.0-3]`: a failing segment is dropped with no response) and Ze never sees the SYN. Otherwise none: a member is never built for a connection the predicate refuses, and a matched neighbor is never refused. Open questions 1 and 2 add rows: an `auto` or wildcard group, and nested keyed ranges |
| AC-2 | (AC-9 before the move) Ze runs against FRR 10.7.1 in `bgp-md5-dynamic-group-frr`: Ze has a passive dynamic group whose range covers FRR's address, with a password; FRR has a neighbor toward Ze with the same password | The session reaches Established and the configured route is exchanged. The checker then removes FRR's password over vtysh: FRR does not reach Established again while it has none, and Ze builds no member for it (its log shows no `dynamic peer created` for FRR's address after the change) | None: before the fix the kernel drops FRR's signed SYNs and the session never reaches Established, so the scenario is red on today's code |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures a dynamic group with a TCP-MD5 password for a range of route-server clients, then gives the clients the password | config load → `SetDynamicGroups` → `startMultiListeners` binds the group listener with its prefix key → client's signed SYN accepted → `tryCreateDynamicPeerAt` predicate holds → member built → OPEN after the barrier | `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped`, interop `bgp-md5-dynamic-group-frr` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped` | AC-1 (a), (c), (d), A-1, tagged `RFC requirement: RFC2385-2.0-6`: on Linux loopback, a group with a password binds a prefix key; a dialer with the key completes the handshake, becomes a member and exchanges signed KEEPALIVEs after the barrier; a dialer without it gets no accept, and no member, counter or refusal record appears | |
| `TestDynamicGroupMD5RangeIsSplitAroundKeylessPeers` | AC-1 (e) and R-3, R-4: the set `newListenerFactory` computes for a group listener, as a table: a keyed range with a key-less static peer inside (exact pieces), a keyed static peer inside (host entry kept), a nested key-less group range, two groups claiming one range (one entry, the chosen group's key), a group on another local address (no entry on this listener); open question 2 adds a nested keyed range row | |
| `TestDynamicGroupMD5KeylessStaticPeerInsideKeyedRangeConnects` | AC-1 (e) on a real socket: the key-less static peer inside the keyed range completes an unsigned handshake on the group's listener, and the nested key-less group's member too | |
| `TestDynamicGroupPredicateRefusesBeforeMemberIsBuilt` | AC-1 (f) second half: a key-less connection accepted by the socket bound before the group's password was added reaches `tryCreateDynamicPeerAt` after the reload; it gets one Cease 6/5, no member is built, `ActivePeers`, `peersConfigured` and `peersAddedTotal` do not move, and the group's refusal record holds the cause and the fix | |
| `TestDynamicMemberInPlaceSwapRechecksHeldInbound` | AC-1 (f) first half: a pre-start reload that adds the password to the group refuses the unstarted member's held key-less connection with one Cease 6/5, leaves the member unstarted with an empty slot, and a later signed connection is adopted and answered with OPEN after the barrier | |
| `TestDynamicGroupPasswordChangeRebindsItsListener` | AC-1 (b), (g): a group added by a reload binds its prefix key; changing the password rebinds so only the new password connects; removing it rebinds so only a key-less dialer connects; a refused rebind restores the previous socket and logs `doctor-bgp-listen` | |
| `TestSetTCPMD5SigInstallsAPrefixKey` | The network half: an `MD5Peer` with a prefix length shorter than a host prefix is installed with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX`, and a dialer from an address inside the prefix with the key completes a handshake on loopback while one outside it without a key also does; a host entry is installed as today | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| prefix length of a group range on the socket | 0-32 (IPv4), 0-128 (IPv6) | 32 / 128 | N/A | 33 / 129 (refused by the kernel) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `dynamic-group-static-peer-wins` (existing) | `test/plugin/dynamic-group-static-peer-wins.ci` | Static-peer precedence over a dynamic group stays intact | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-md5-dynamic-group-frr` (new, bespoke checker in `internal/le/interoplab/bgp` with its pure predicate beside it; `ze.conf` with a passive dynamic group whose range covers FRR's address and a password, and `frr.conf` with a neighbor toward Ze carrying the same password, on the MD5 lab addresses of `bgp-md5-auth-frr`) | `test/interop/scenarios/bgp-md5-dynamic-group-frr/` | FRR 10.7.1 | AC-2: FRR, dialing with the password, reaches Established and exchanges the configured route with the member Ze builds; after the checker removes FRR's password over vtysh, FRR stays short of Established and Ze builds no member for it. The checker asserts on state (FRR's `bgpState`, the route in FRR's table, Ze's member log line) with a bound, never on elapsed time; the implementer reads FRR's neighbor password handling at the pinned tag (`bgp_md5_set_connect` and the `neighbor password` path of `bgpd/bgpd.c`) before writing the assertion. Red before the fix: FRR's signed SYNs are dropped by Ze's listen socket, which holds no key for FRR's address | |

## Subsystems changed
- `internal/component/bgp/reactor` - `newListenerFactory` adds the prefix entries of the password-carrying dynamic groups and splits keyed entries around the key-less peers and ranges inside them; `installDynamicGroupsLocked` runs the port sweep; `tryCreateDynamicPeerAt` runs the predicate's MD5 half before building a member; the dynamic reconcile re-checks a held connection after an in-place swap.
- `internal/core/network` - `MD5Peer` gains a prefix length, and the Linux socket option installs an entry shorter than a host prefix with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX`; the other platforms keep their current behaviour (outside the release).
- `internal/le/interoplab/bgp` - the bespoke checker of `bgp-md5-dynamic-group-frr` and its pure predicate.
- `test/interop/scenarios/bgp-md5-dynamic-group-frr` - the scenario's `ze.conf` and `frr.conf`, described in `docs/architecture/testing/interop.md`.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No new config |
| YANG validation constraints | | Open question 1 may refuse an `auto`-local keyed group at verify |
| YANG custom validators | | Open question 1 |
| CLI commands/flags | N-A | No command |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No schema change |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | N-A | No output |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | | To decide at design |
| Doctor code per problem class | Yes | `doctor-bgp-dynamic-peer-refused` for a member refused before it is built; `doctor-bgp-listen` and `doctor-bgp-listener-down` for a refused group listener bind |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `docs/guide/bgp-peering.md` lists MD5 among what a dynamic group's member inherits, which no listen socket honours today: the claim is corrected at once (`ai/rules/rfc-compliance.md`: a false public support claim is corrected immediately) and restated when this spec lands |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc2385.md`: `[RFC2385-2.0-6]` gains the dynamic-group listener as an enforcement site and the tagged `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped`, whose discrimination record `./le rfc record` takes in the same change |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` describes `bgp-md5-dynamic-group-frr` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/behavior/peer-lifecycle.md` (a dynamic group's prefix keys); `docs/architecture/core-design.md` (the TCP MD5 authentication section that `md5_linux.go` names, for the prefix key) |

## Design presentation

### What changes

A dynamic group's TCP-MD5 password is bound on the listen socket its neighbors reach, as a Linux prefix key per range, as FRR does for a listen range, so a neighbor with the password connects and one without it is dropped by the kernel instead of getting an unauthenticated session (to be finalised against open questions 1 to 5).

### Before and after

1. **Operator configures `group rs-clients` with `ip dynamic` over `192.0.2.0/24`, a local address, and `connection { md5 { password s3cret123; } }`:**
   - **Before:** no listen socket holds the password. Client `192.0.2.7` configured with the password sends signed SYNs that Linux drops, and never connects; client `192.0.2.8` with no password is accepted, built as `dyn-192.0.2.8`, and runs its session unauthenticated.
   - **After:** the group's listener holds the password as a prefix key for `192.0.2.0/24`. `192.0.2.7` connects, becomes a member and gets OPEN; `192.0.2.8`'s SYNs are dropped by the kernel. A static peer `192.0.2.50` configured with no password on the same port still connects without one, because the range is split around it.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Refuse a TCP-MD5 password on a dynamic group | The configuration is valid and RFC 2385 serves it; FRR serves the same configuration with a prefix key on its listen socket, and Linux provides the primitive (`TCP_MD5SIG_EXT`), so refusing it would remove a feature Ze advertises with no Linux limit to name (open question 1 may still refuse the `auto` case alone, with its reason) |
| Bind the group's key only once a member exists, through the member's host entry | A member exists only after the kernel accepted its connection, which it never does for a signed SYN from an address it holds no key for: this is today's defect |
| Put a group's prefix entries on every listener of its port, as host entries are | The refused design's reason: a wildcard listener would then key a range for a group whose neighbors reach it only when the group's own listener is down, and two groups on different local addresses claiming one range would contend for one entry. Open question 1 reopens it for `auto` and wildcard groups |
| Refuse a key-less static peer inside a keyed group range instead of splitting the range | Both configurations are valid and serve today's peers; Linux has no "no key" entry, but the longest-prefix rule serves both once the range is split correctly (open question 2), so a refusal would remove working configurations |

### Documents departed from

none

### Choices for Thomas

none yet

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the failing tests of the Wiring Test table.
2. **Phase: Dynamic group password on its listener** -- add the prefix length to `MD5Peer` and the `TCP_MD5SIG_EXT` path in `internal/core/network` with an `// RFC 2385 Section 2.0:` quote of `[RFC2385-2.0-6]`; extend `newListenerFactory` with the group prefix entries and the split around key-less peers and ranges (as the answers to questions 1 to 3 fix them); run the port sweep from `installDynamicGroupsLocked`; run the predicate's MD5 half in `tryCreateDynamicPeerAt` before `createDynamicPeer`, recording a miss on the group's refusal record; re-check a held connection after the in-place swap of an unstarted member; then add `bgp-md5-dynamic-group-frr` with its checker, after reading FRR 10.7.1's neighbor password path.
   - Tests: the Unit Tests above
   - Verify: each test red on HEAD, green after; `./le rfc record` for the `RFC2385-2.0-6` tag; the main thread runs the scenario green, reverts the group prefix entries, rebuilds the lab image, observes red, restores, observes green.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Dynamic group password | The group's prefix entries are on the listener its neighbors reach, split only from the most specific enclosing keyed entry; a range two groups claim takes the key `findDynamicGroupEligible` chooses; `tryCreateDynamicPeerAt` builds no member for a connection the predicate refuses; the in-place swap re-checks a held connection; no log line, record or doctor finding prints a key |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Dynamic group password on its listener | `./le test unit pkg path ./internal/component/bgp/reactor/ run "TestDynamicGroupMD5\|TestDynamicGroupPredicate\|TestDynamicMemberInPlaceSwap\|TestDynamicGroupPasswordChange"`, `./le test unit pkg path ./internal/core/network/ run "TestSetTCPMD5SigInstallsAPrefixKey"`, and `./le test integration interop` selecting `bgp-md5-dynamic-group-frr` with its recorded red |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| TCP-MD5 bypass through a dynamic group | A neighbor in a password-carrying group's range without the password never gets a member or a session: its SYNs are dropped by the kernel on the group's listener, and a connection any other socket accepted without the key is refused before a member is built; the split around key-less peers never leaves an address of the group's range key-less unless a key-less peer or range is configured for it |
| Secret in logs | The group password appears in no log line, refusal record, report-bus warning or doctor finding |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| (Refused design, to revisit) Bind a dynamic group's password on its own listener as a Linux prefix key per range, split around the key-less peers and ranges inside it, and check it before a member is built | Refuse MD5 on dynamic groups; key only members; group entries on every listener of the port; refuse key-less static peers inside a keyed range | RFC 2385 requires the protected connection to be signed; FRR 10.7.1 binds a listen-range password the same way; the kernel's longest-prefix match makes the split exact when it is cut from the most specific keyed entry |

## Known Limitations
- To be written at design.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 2385 Section 2.0 (every segment of a protected connection carries the digest, `[RFC2385-2.0-6]`; a failing segment is dropped with no response, `[RFC2385-2.0-3]`) | A dynamic group with a password protects its members' connections: the group's listener holds the password as a prefix key, the kernel signs and checks every segment of an accepted member connection, drops an unsigned or wrongly signed SYN with no response, and a connection accepted without the key is refused before a member is built | A dynamic group with no password stays unauthenticated as configured; a static peer's own password (host entry) and a key-less static peer inside a keyed range keep their own behaviour | `TestDynamicGroupMD5KeyedNeighborConnectsAndKeylessIsDropped`, `TestDynamicGroupPredicateRefusesBeforeMemberIsBuilt`, `TestDynamicMemberInPlaceSwapRechecksHeldInbound`, interop `bgp-md5-dynamic-group-frr` | `TestDynamicGroupMD5KeylessStaticPeerInsideKeyedRangeConnects`, `TestDynamicGroupMD5RangeIsSplitAroundKeylessPeers` |

## Checklist

### Goal Gates (MUST pass)
- [ ] Open design questions 1 to 5 answered and verified at the producer before Status `design`
- [ ] AC-1 and AC-2 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Interop test `bgp-md5-dynamic-group-frr` green, and red with the group prefix entries reverted (main thread)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/fixes/spec-bgp-dynamic-group-md5-listener.md` only, in the same `./le commit create` script
