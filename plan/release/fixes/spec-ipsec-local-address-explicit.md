# Spec: ipsec-local-address-explicit

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | Ze dials an IPsec peer from an address the operator never stated, and says nothing. The correction makes a setting required, and a configuration form can change without conversion code only before the first release |
| RFC gaps | - |
| Depends | `spec-outbound-source-address-explicit`, which lands first. This spec uses its address-or-`auto` type, its source value and family check, its refusal text and its closed block on one leaf below a list entry. `spec-start-from-an-accepted-configuration` owns the rescue when `ze start` meets a value the YANG type refuses (such as `local-address any`); this spec has no phase-ordering dependency on it |
| Phase | 1/4 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

When Ze starts the connection to an IPsec peer, the operator must have said
which local address Ze sends from: an IP address, or `auto`. Today
`local-address` can be absent. Ze then takes the first IPv4 address of
`vpn ipsec interface`, or the address the route selects, and the configuration
says neither. The word `auto` is refused.

Thomas was shown a peer with only `remote-address` and was asked whether it
follows the source address rule of a server. He answered: "Agree. have the same
rules, be consistent". The rule for servers is his of the same day: "make auto
mandatory and explicit for source IP address. So a user must have the IP or
auto, so you cannot have it not clear" (voice-transcribed), and "yes when they
INITITATE the connection".

Everything else in this spec is an agent's design. What `auto` means beside
`vpn ipsec interface` is the main session's reading, and is Choice C-1.

The goal: validate, commit and reload refuse an initiating peer with no
`local-address`. `ze start` still starts, and holds only that peer.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/yang-config-design.md` - the IPsec row and the two server rows of 2026-12-22
  → Decision: an address or `auto` on a peer Ze connects to, refused when neither is written.
  → Constraint: nothing is required where Ze only answers.
- [ ] `docs/architecture/core-design.md` - Ze always starts
  → Constraint: one peer that cannot be served stays down, and the others serve; a reload stays refused.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - "Following a dynamic WAN address"
  → Decision: owner decision of 2026-11-20, a MOBIKE session that uses the interface's address survives an address move.
- [ ] `docs/architecture/ike/ipsec-3-data-model.md` - the parsed peer and how a change is detected
  → Constraint: `SiteToSitePeer.Equal` compares every member, so a new member that differs restarts a tunnel.
- [ ] `docs/architecture/ike/ipsec-10-cli-diag.md` - the check `ipsec-interface-address`
  → Constraint: it reports peers that wait for an address, which is not a configuration error.

### RFC Summaries
- [ ] `standards/rfc/short/rfc7296.md` - the source of a request and of an answer
  → Constraint: Section 2.11 fixes the source of an answer, and leaves the source of a first request to the initiator.
- [ ] `standards/rfc/short/rfc4555.md` - address changes
  → Constraint: Section 3.5 lets the initiator choose its new address and announce it.

**Key insights:**
- `initiate` is the default of `connection-type`. A peer that does not write it owes `local-address`.
- An initiating peer never answers a first request, today or after this spec. It answers only a reauthentication of an IKE SA that is already up (RFC 7296 Section 2.8.3). A peer held at start has no IKE SA, so it is silent in both directions.
- `vpn ipsec` is one service block. A failure reported at that path at start removes every tunnel, every SPD entry and the final discard, so traffic can leave in clear. The report must carry the path of the leaf.
- Post-parse checks (missing setting, `0.0.0.0`/`::`, family mismatch) keep the `vpn ipsec` block and hold only that peer via the closed leaf. A value the YANG type refuses (`any`, an interface name) stops the YANG parse before IPsec runs and leads to the rescue of `spec-start-from-an-accepted-configuration` (or exit 1 when no earlier configuration can run; section 5).
- The existing group of waiting peers starts when the interface gets an address. A peer with nothing written must not be in that group.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` - `local-address` is an optional text; `connection-type` defaults to `initiate`; `interface` fills the address of a peer that names none
- [ ] `internal/component/ike/ipsec/config.go` - accepts any IP literal, `0.0.0.0` included, refuses `auto` and `any`, and advises to delete the leaf
- [ ] `internal/component/ike/ipsec/outer_header.go` - reads the family of the address for the DF bit
- [ ] `internal/component/ike/ipsec/register_interface_use.go` - publishes the local addresses peers use
- [ ] `internal/component/ike/engine/dynamic_wan.go` - `planPeers` fills an absent address from the interface or makes the peer wait, whatever its `connection-type`; `restartVanishedRouteSources` restarts a session whose route-chosen address left the host
- [ ] `internal/component/ike/engine/cycle_addr.go` - with no interface, the route's source is looked up at each connection attempt; the remote is resolved over IPv4 only
- [ ] `internal/component/ike/engine/register.go` - `resolveInterfaceAddr` returns the first IPv4 address; `unbindablePeers` refuses a reload whose interface has none; `tryResponderSAInit` answers from the address the request reached; the service block and its validator
- [ ] `internal/component/ike/engine/apply.go` - opens one pair of sockets for each address, and keeps MOBIKE sessions through a move
- [ ] `internal/component/ike/engine/reconcile.go` - starts, stops and compares peer sessions
- [ ] `internal/component/ike/engine/fsm.go` - an attempt that cannot start is logged and retried with a growing delay
- [ ] `internal/component/ike/engine/reauth_receive.go` - the only request an initiating peer admits
- [ ] `internal/component/ike/engine/mobike.go` - the address a mobile session sends from
- [ ] `internal/component/ike/engine/source_guard.go` - refuses a peer whose address belongs to a bound XFRM interface
- [ ] `internal/component/ike/engine/config.go`, `internal/component/ike/engine/doctor_interface_address.go` - the block validator, and the report of waiting peers
- [ ] `internal/component/config/service_blocks.go`, `internal/component/config/tree_validators.go` - what a start removes, and the checks an owner registers
- [ ] `internal/le/interoplab/ipsec/fqdn.go` - the strongSwan scenario with no local address written

**Behavior to preserve:**
- A stated address is the source of the peer's IKE and ESP packets, and no interface event restarts that peer.
- The interface's address is followed: peers start when it appears, move when it changes, and wait when it leaves. A MOBIKE session survives the move.
- With no interface, the route is asked again at each attempt.
- A `respond` peer needs no `local-address` and behaves as today, written or not.
- A reload is refused when the interface has no IPv4 address and a peer depends on it.

**Behavior to change:**
- An initiating peer with no `local-address` is refused at validate, commit and reload, and held at start.
- `local-address auto` is accepted, on every peer.
- `local-address 0.0.0.0` and `::` are refused: they are a second spelling of `auto`.
- An address whose family differs from a `remote-address` written as an address is refused.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Address-or-`auto` type, source value, family check | `spec-outbound-source-address-explicit.md`, sections 1 and 2 | Not built yet; owned there | Uses them. The leaf takes the type and not the grouping, because its name is `local-address`, as BGP `local ip` does there |
| Entry check | `internal/component/config/tree_validators.go`, `RegisterEntryTreeValidator` | An owner refuses one list entry | Uses it, reporting at the path of the leaf |
| Closed block | `internal/component/config/service_blocks.go`, `RegisterClosedBlock` | Keeps a block at start and reports it. The shared spec extends it to one leaf below a list entry | Registers `local-address` of the peer list |
| Peer plan | `internal/component/ike/engine/dynamic_wan.go`, `planPeers` | Decides which peers run, from which address, and which wait | Extends: `auto` takes the path of today's absent value, and a peer with nothing usable is held apart from the waiting ones |
| Address following | the same file, `followAddress` | Moves peers with the interface | Does not change |
| Waiting report | `internal/component/ike/engine/doctor_interface_address.go` | Names each peer that waits | Changes its text only: the peer has `local-address auto` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | The design implements it. What the row forbids concerns an absent setting. Under C-1 option (a) the interface's address is used when the operator wrote `auto` |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Every service that contacts a configured server states the source address of its packets" | agrees | Same refusal and same start behavior. The row says that `auto` "lets the operating system choose": that is what happens with no interface written, and Choice C-1 asks about the other case |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The source address of the row above is set on each server, not once for the service" | agrees | The leaf is on each peer, and a peer that only answers does not owe it |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | The leaf uses the shared type |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Ze has no built-in server" | agrees | A peer is always written by the operator |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "outbound `source-address` also accepts `listener` to send from the listener's binding address without duplicating it" | agrees | Not touched: IPsec uses one `local-address` leaf for both listening and dialing, and `interface` for following a dynamic WAN address |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | Not touched: post-parse IPsec failures hold only that peer via the closed leaf, and parse-refused values follow the earlier-configuration rescue without pruning policy |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Only the peer that lacks the setting, carries `0.0.0.0`/`::`, or has a family mismatch stays down and is reported with its fix. A value the YANG type refuses (such as `local-address any`) stops the parse before service blocks run and leads to the rescue of `spec-start-from-an-accepted-configuration.md` (or exits 1 when no earlier configuration can run) |
| docs/architecture/core-design.md | Design decisions | ike/engine | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Post-parse failures (missing local-address, 0.0.0.0/::, family mismatch) keep vpn ipsec and hold only that peer via the closed leaf; parse-refused values (such as local-address any) stop the parse and follow the earlier-configuration rescue (doctor-config-rescue) or exit 1 when no earlier version can run |
| docs/architecture/core-design.md | Design decisions | ike/engine | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | IPsec is an additional service. Its SPD entries stay in force |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | ike/engine | "runs inside the daemon only, for now, and a process of its own" | agrees | Not touched |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Following a dynamic WAN address | ike/engine | "survives an address move" | agrees | A peer with `auto` beside an interface is the session that decision is about |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Following a dynamic WAN address | ike/engine | "`interface`, no `local-address`, or the interface's own address" | departs | The row describes an absent leaf. For an initiating peer it becomes `local-address auto`; the socket pair does not change |
| docs/architecture/testing/interop.md | Design decisions | interoplab/ipsec | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The new scenario needs what `psk-site-to-site` needs |
| docs/architecture/testing/interop.md | Design decisions | interoplab/ipsec | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| docs/architecture/testing/interop.md | Design decisions | interoplab/ipsec | "Repair the scoped VPN helper startup race in spec #4" | agrees | Not touched |
| docs/architecture/le-tooling.md | Design decisions | interoplab/ipsec | "Publish development documentation under `release/master/`" | agrees | Not touched |
| docs/architecture/le-tooling.md | Design decisions | interoplab/ipsec | "Use the feature catalogue for discovery, a primary operator guide for instructions" | agrees | The instructions stay in the IPsec guide |
| docs/architecture/le-tooling.md | Design decisions | interoplab/ipsec | "Validate rendered examples using the checkout's daemon" | agrees | The converted examples are valid for the daemon that ships them |
| docs/architecture/le-tooling.md | Design decisions | interoplab/ipsec | "For Codex CLI, use the in-process adapter and verified reads" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "we should use/store the hash of the yang we pre-compiled" | agrees | The changed YANG has a new hash |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is committed |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The interactive CLI and config editor follow shell key conventions" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The settings a client gives feature X" | agrees | The leaf stays in the IPsec module |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "offers adoption when it opens" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The adoption offer is by identity (account and origin)" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Adopting requires the `config set` permission" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The config editor's session verbs are verb first" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The allow and deny source lists of a service are checked by the service itself" | agrees | Those lists concern who may reach Ze |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "is Ze's one named list of addresses and prefixes" | agrees | The setting is one address, not a list |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "may stand alone in any address list and means nobody" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "A deny, drop or reject rule whose own address list is the literal" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "is superseded where it refuses a blocking rule naming a group" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Every named definition a config references by `@name` lives under `policy`" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "An address group names each source of its members by the form of its entries" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "A list may name a defined empty group alongside other members" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "A nonempty group with no address of the table" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The longest matching prefix wins across service" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Equal-length matches on both service lists deny access" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "A management access change that would lock out the committing session" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Investigate chained set lookups and XFRM marks" | agrees | No SPD entry changes |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "An address group has at most one membership source among" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "Refuse inversion on an empty placeholder" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "address-pair-group <name>" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | ike/ipsec | "for the fixed MSS in firewall and policy routing rules" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Every data-plane selector names the plane it programs" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "are BGP engine steps compiled into" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "explicit next-hop sets" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Explicit next-hop addresses in" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Each plugin registers its own implied entry in" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "ze keeps only the management plane running" | agrees | The missing setting never fails the plugin: it receives the peer and holds it |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Keep existing plugin failure handling" | agrees | Kept |
| docs/architecture/core-design.md | Design decisions | ike/engine | "reaches the peers without the reactor lock" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Not touched: BGP only |
| docs/architecture/core-design.md | Design decisions | ike/engine | "An accepted configuration commit retries every BGP neighbour" | agrees | Not touched: BGP only |
| docs/architecture/core-design.md | Design decisions | ike/engine | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | ike/engine | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | A `local-address` value the YANG type refuses (such as `any`) is refused at parse time and leads to the rescue of `spec-start-from-an-accepted-configuration.md`, never to a left-out block; a missing setting, `0.0.0.0`/`::` and a family mismatch are post-parse checks that hold the one peer without touching policy routes |
| docs/architecture/api/process-protocol.md | Design decisions | ike/engine | "Every engine operation names the message it carries" | agrees | Not touched |
| docs/architecture/api/process-protocol.md | Design decisions | ike/engine | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Not touched |
| docs/architecture/api/process-protocol.md | Design decisions | ike/engine | "a plugin that only an optional dependency edge loads" | agrees | Not touched |
| docs/architecture/api/process-protocol.md | Design decisions | ike/engine | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| docs/architecture/cli/command-namespacing.md | Design decisions | ike/engine | "The token-position rule for operational commands stays unchanged" | agrees | No command changes |
| docs/architecture/cli/command-namespacing.md | Design decisions | ike/engine | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "Static policy groups hold values without per-entry expiry" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "Preserve learned `dynamic` group entries" | agrees | Not touched |
| standards/rfc/short/rfc7296.md | Compliance Checklist | ike/engine | "[RFC7296-2.11-3] [MUST] It MUST specify the address and port at which the request was received as the source address and port in the response (§2.11)" | agrees | A `respond` peer with nothing written keeps answering from the address the request reached |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration text `local-address` of a `vpn ipsec site-to-site peer`: an address, `auto`, or nothing.

### Transformation Path
1. The YANG type refuses anything but an address or `auto`. At start, that refusal stops the parse before any service block runs and leads to the rescue of `spec-start-from-an-accepted-configuration` (or exits 1 when no earlier configuration can run; section 5).
2. The entry check of the IPsec component reads `connection-type`, with an absent value as `initiate`, and refuses an initiating peer with no `local-address`. It also refuses an unspecified address and a family that differs from the remote.
3. The parser stores the shared source value: not stated, `auto`, or an address. On a `respond` peer, nothing written is stored as `auto`, so both mean the same.
4. The plan turns the value into the address and the sockets of the peer. `auto` takes the interface's address, or none when no interface is written. A value not stated holds the peer.
5. Each connection attempt with no address asks the route.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config to the `ike` plugin | The delivered section carries the text as written, also for a peer held at start | No |

### Changed-Wire Census

**Search evidence:** searched `internal/component/ike` for `LocalAddress`, `cycleLocal` and `local-address`. Positive control: `resolveCyclePair` and `tryResponderSAInit` were found as the two writers of the address an IKE SA runs on. No IKE, ESP or plugin message changes its format or its content for a given address. Only the configuration text gains a word.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `vpn ipsec` section, `local-address` | writer | the configuration loader, from the operator's file | the leaf in `ze-ipsec-conf.yang` | Changes: `auto` is a new value |
| `vpn ipsec` section, `local-address` | reader | `internal/component/ike/ipsec/config.go` (peer parser) | refuses `auto` today | Changes: three states |
| `vpn ipsec` section, `local-address` | reader | `internal/component/ike/ipsec/register_interface_use.go` (`peerLocalAddresses`) | skips a value that is not an address | Preserved: `auto` names no address |

### Integration Points
- `planPeers` - receives the source value; the only place that decides which peers run.
- `resolveCyclePair` - never sees a peer whose value is not stated.
- `followAddress`, `unbindablePeers`, `peersWithoutLocalAddress` - count a peer with `auto`, never a held one.
- The operator's `clear vpn ipsec sa` - starts no held peer.
- `ikeLocalAddresses`, `validatePeerDFBit` - `auto` is no address and is skipped, as an absent value is today.
- `plan/post-release/features/spec-ike-ipv6-transport.md` - owns IKE over IPv6 and the refusal of IPv6 addresses until then.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Verified at implementation: every reader of the text goes through the source value |
| No unintended coupling (components stay isolated) | No | The IPsec component imports `internal/core/network` only |
| No duplicated functionality (extends existing, does not recreate) | No | Type, value, family check and closed block are the shared ones |
| Zero-copy preserved where applicable (refs, not copies) | No | No packet path changes |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | The component registers its check and its closed leaf |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | Searched `service_blocks.go` and `tree_validators.go`: both are registries. `auto` completes from the type |

## The design

### 1. Which peers owe it

| Peer | `local-address` |
|------|-----------------|
| `connection-type initiate`, or no `connection-type` | Required |
| `connection-type respond` | Optional |
| `remote-access` | No such setting: Ze starts nothing there |

The condition is `connection-type` alone. A commit that changes `respond` to
`initiate`, or deletes `connection-type respond`, must also hold
`local-address`. A commit that changes `initiate` to `respond` asks for nothing,
and a written value stays valid.

### 2. The configuration

```text
vpn {
    ipsec {
        interface pppoe0;
        site-to-site {
            peer hq { remote-address 198.51.100.9; local-address auto; }
            peer dc { remote-address 198.51.100.20; local-address 192.0.2.1; }
            peer branch { connection-type respond; remote-address 198.51.100.30; }
        }
    }
}
```

`hq` sends from the address of `pppoe0` and follows it. `dc` always sends from
192.0.2.1. `branch` starts nothing and needs no address.

### 3. The refusal

The words are those of the shared spec, at validate, commit and reload:

```text
error: vpn ipsec site-to-site peer hq: local-address is not set
  why: Ze opens this connection, so the configuration states the address it sends from
  fix: set vpn ipsec site-to-site peer hq local-address auto
```

### 4. What `auto` means

This is the main session's reading, tested against the code by this agent, and
Choice C-1.

| Written | Address Ze sends from |
|---------|-----------------------|
| `interface` and `auto` | The first IPv4 address of that interface |
| `auto` alone | The source of the route to the remote, looked up at each attempt |

The reason: Thomas ruled that a setting must never have an effect its operator
would not expect. An operator who writes `interface pppoe0` expects IKE to use
`pppoe0`. The code agrees: the owner decision of 2026-11-20 keeps a MOBIKE
session on the address of that interface when it moves.

| Case | Result |
|------|--------|
| Several IPv4 addresses on the interface | The first one the interface lists. The operator writes an address to use another |
| Only IPv6 addresses | The peer waits, and `ze doctor` says so. IKE runs over IPv4 only today |
| The address changes | A MOBIKE session moves to the new address (RFC 4555 Section 3.5). Another session starts again from it |
| The address leaves | The peer stops and waits. A reload in that state is refused, as today |
| No interface, and the route's address leaves the host | The session starts again from the new route. A MOBIKE session moves |

### 5. `ze start` with an old file

Ze starts. The peer stays in the configuration and is held:

- Ze sends it no IKE packet, and a request from its address gets no answer. An initiating peer never answers a first request, so this is not new.
- The other peers run, and every SPD entry and the final discard are in force. The entries of an XFRM interface the held peer binds are in force too.
- An address that appears on the interface does not start it, and `clear vpn ipsec sa` does not either.
- The log and `ze doctor` report it under `doctor-service-not-started`, with the text of section 3. It is not reported as waiting for an address.
- The commit that writes the setting starts it. The other tunnels keep their SAs.

`0.0.0.0`, `::`, and an address of the wrong family for `remote-address` pass
the YANG type and are caught by the entry check, so at start they have the same
result: the leaf is registered as a closed block, the failure never removes the
`vpn ipsec` block, and only that peer is held.

**A value the YANG type refuses leads to the rescue.** Examples are `any` and an
interface name. `loadConfig` returns the error of `parseTreeWithYANG` before any
service block runs, in start mode too. Under
`spec-start-from-an-accepted-configuration`, that refusal
runs the last configuration that ran on this router, leaves the refused text
untouched, and reports the line to correct, or exits 1 when no earlier
configuration can run. Before that spec lands, `ze start` exits 1 as for any
parse refusal today. Every other error in the block has the result it has today.

### 6. An address that cannot work

| Written | Result |
|---------|--------|
| An address the router does not hold | Accepted at commit, because an interface can receive it later. Each attempt fails, and the log names the peer and the address. The peer comes up when the router holds the address. Other peers run |
| An IPv4 address with an IPv6 `remote-address`, or the reverse | Refused at commit, naming both addresses |
| An IPv6 address with a DNS name | Accepted by the shared rule. The attempt fails, because Ze resolves the name to IPv4 only. The IPv6 spec owns the refusal |
| `0.0.0.0` or `::` | Refused, with `auto` as the fix |
| `any`, an interface name | Refused, naming an address and `auto` |

### 7. Conversion

A search of the tracked files for `site-to-site` blocks found 29 initiating
peers without the setting:

| Where | Peers |
|-------|-------|
| `test/reload` (six files) | 12 |
| `docs/guide/ipsec.md`, `docs/guide/configuration.md` | 7 |
| `test/interop-ipsec` (`fqdn-remote-dynamic-local`, `mobike-initiator`, `ipsec-bgp-redistribute-frr`) | 3 |
| `test/parse` | 3 |
| Go tests with embedded text | 2 |
| `test/ipsec/ipsec-follows-wan-address.ci`, `test/interop-topology/cpe` | 2 |

Each gets `local-address auto`, which keeps the address it uses today. Go tests
that build the configuration tree in code are found by running their packages.
Ten `respond` peers without it stay as they are: they prove that it is optional.

The CPE file of `test/interop-topology/cpe` is produced by a conversion with a
record. The record's row for the VyOS `local-address` changes from "none" to
`local-address auto`, and the file follows it. The two rows of
`docs/guide/migrating-from-vyos.md` change in the same way.

The guide section "A WAN address that comes and goes" states the table of
section 4 for `auto`, and no longer says to leave the setting out. The YANG
descriptions of `interface` and `local-address` do the same. The parser's advice
to delete the leaf goes.

There is no conversion of an operator's file, as in the shared spec.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The closed leaf of the shared spec wins over the registered `vpn ipsec` block | It picks the longest matching path, by that spec | One old peer removes every tunnel at start | `TestStartHoldsOnlyThePeerWithoutLocalAddress` | unvalidated |
| A-2 | The validator of the whole block does not also report the missing setting at its own path | `validateIPsecConfigTree` leaves most parse errors to other checks (`internal/component/ike/engine/config.go`) | The same as A-1 | the same test | unvalidated |
| A-3 | An entry check sees the peer before defaults are filled in, so an absent `connection-type` reads as absent | `internal/component/config/tree_validators.go` | A peer that relies on the default is not checked | `TestLocalAddressRequiredWhenInitiating` | unvalidated |
| A-4 | Storing nothing on a `respond` peer as `auto` restarts no tunnel when the operator later writes `auto` | `SiteToSitePeer.Equal` compares members | A tunnel restarts for a word that changes nothing | `TestRespondAutoEqualsAbsent` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A router that is reached only through its IPsec tunnel is restarted on the new version with an old file, and the tunnel does not come up | `ze config validate` with the new version, on the file | The release note says to correct the file before the upgrade. `auto` keeps today's address |
| R-2 | A reader treats "not stated" as "ask the route" and the held peer dials | The start test sees a packet | The plan is the one place that starts a session, and the attempt refuses a value not stated |
| R-3 | A held peer is started by an interface event | The start test adds an address | The held peers are a list of their own |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | IPsec tunnels Ze starts do not come up, or, if the failure removes the block, traffic leaves in clear. Tunnels Ze answers are not touched |
| How is it reverted? | A revert of the commits. A file that holds `auto` is refused by the older program |
| Who else touches this path? | `spec-outbound-source-address-explicit.md` (shared parts), `spec-start-from-an-accepted-configuration.md` (owns the rescue when `ze start` meets a parse-refused `local-address` such as `any`), `spec-ike-ipv6-transport.md`, and `spec-vrf-3-linux-instances.md`, which refuses `local-address` in an instance |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` | → | the entry check | `test/parse/ipsec-local-address-required.ci` |
| `ze start` with an old file | → | closed leaf, held peer | `test/ipsec/ipsec-start-holds-peer-without-local-address.ci` |
| A connection attempt with `auto` | → | the plan and the interface's address | `test/ipsec/ipsec-follows-wan-address.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An initiating peer with no `local-address`, once with `connection-type initiate` and once with no `connection-type`, at validate, commit and reload | Refused with the text of section 3. After a refused reload the running tunnels keep their SAs | None: Ze dials both |
| AC-2 | A `respond` peer with no `local-address` | Accepted, and the tunnel comes up when the other end dials. The answer leaves from the address the request reached | The absent setting: Ze dials nobody |
| AC-3 | A commit changes `respond` to `initiate`, or deletes `connection-type`, with no `local-address`; then the same commit with `local-address auto` | The first is refused with the text of section 3. The second is accepted and Ze dials the peer | None |
| AC-4 | `interface` and `local-address auto`, on a host whose route to the remote prefers another address | strongSwan sees the request come from the first IPv4 address of the interface | None under C-1 option (a) |
| AC-5 | `local-address auto` and no `interface` | The request leaves from the source of the route to the remote | Any address of the host: the operator asked for the system's choice |
| AC-6 | `auto` with an interface that has no address at start, then gets one, changes it, and loses it | The peer waits and `ze doctor` names the interface; it comes up; it moves to the new address; it stops and waits | A MOBIKE session keeps its SAs through the move |
| AC-7 | A stated address the router holds, while the interface's address changes | The peer keeps its SAs and its source | None |
| AC-8 | A stated address the router does not hold, with and without `interface` | The commit succeeds, the log names the peer and the address, and other tunnels stay up. When the router receives the address, the peer comes up from it | Failed attempts until then |
| AC-9 | A stated address and a `remote-address` of the other family | Refused, naming both | A DNS name is accepted |
| AC-10 | `local-address` is `any`, an interface name, `0.0.0.0` or `::` | Refused, naming the two accepted forms | None |
| AC-11 | `ze start` with one initiating peer that has no setting, one that has it, and one `respond` peer | Ze starts. The second and third tunnels come up. The first sends nothing. The log and `ze doctor` give the `set` line for it | The first tunnel is down until corrected |
| AC-12 | As AC-11, and the remote of the first peer sends an IKE_SA_INIT request | The request gets no answer, and a request to the `respond` peer is answered | None |
| AC-13 | As AC-11, with `unmatched discard` and an XFRM interface bound by the first peer | The final discard and the entries of that interface are in the kernel, and traffic for the held tunnel is dropped | None |
| AC-14 | As AC-11, then an address appears on `vpn ipsec interface`, then `clear vpn ipsec sa` runs | The first peer stays held and reported, and the cleared tunnels come back | None |
| AC-15 | As AC-11, then the correcting commit | The first tunnel comes up, the other SAs are unchanged, and the report is gone | None |
| AC-16 | `ze start` on one peer with (a) `0.0.0.0`, `::`, or a family mismatch, beside a complete peer; and (b) `local-address any`, with no earlier version in the store | (a) As AC-11: Ze starts, the complete peer comes up, the affected peer stays held and is reported with its fix. (b) The YANG parser refuses the configuration before starting any service, naming `any` and the two accepted forms (an address or `auto`); Ze exits 1 and opens no socket | In (b), when an earlier configuration ran on the router and `spec-start-from-an-accepted-configuration.md` is present, the rescue runs that earlier configuration (owned by that spec's AC-1) |
| AC-17 | `local-address auto` is added to a `respond` peer whose tunnel is up | The commit succeeds and the tunnel keeps its SAs | None |
| AC-18 | Completion after `local-address` in the editor | `auto` is offered | None |

AC-2 and AC-7 hold today and are kept, and so does the silence of AC-12. AC-8
holds today except that the log does not name the address in every case. The
others fail today.

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Adds a peer and forgets the setting | commit, entry check, refusal with the line to type | `ipsec-local-address-required` |
| 2 | Dials from a PPPoE WAN | `auto`, plan, interface address, move | `ipsec-follows-wan-address` |
| 3 | Restarts a router with an old file and corrects it | start, held peer, report, commit | `ipsec-start-holds-peer-without-local-address` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestLocalAddressRequiredWhenInitiating` | Written and default `initiate` are refused, `respond` is accepted | |
| `TestLocalAddressForms` | An address and `auto` are accepted; `any`, a name, `0.0.0.0` and `::` are refused. Replaces the part of `TestLocalAddressMustBeLiteral` that refuses `auto` | |
| `TestLocalAddressFamily` | The mismatch is refused for addresses, and a name is accepted | |
| `TestRespondAutoEqualsAbsent` | Both parse to equal peers | |
| `TestPlanAuto` | Interface with an address, interface with none, no interface | |
| `TestPlanHoldsUnstatedPeer` | Held apart from the waiting peers, through an address event and a clear | |
| `TestStartHoldsOnlyThePeerWithoutLocalAddress` | The start keeps the block and the peer, and reports the leaf | |
| `TestInterfaceWaitTextNamesAuto` | The waiting report describes `auto` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | The setting takes no number | N/A | N/A | N/A |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-local-address-required` | `test/parse/` | AC-1, AC-2, AC-9, AC-10 | |
| `ipsec-local-address-type-change` | `test/reload/` | AC-3 and AC-17, and a refused reload that leaves a tunnel up | |
| `ipsec-start-holds-peer-without-local-address` | `test/ipsec/` | AC-11, AC-12, AC-14, AC-15 and AC-16, with a second Ze as the remote. The correcting commit is the control: the same remote then accepts the peer | |
| `ipsec-start-held-peer-keeps-discard` | `test/ipsec/` | AC-13, on the kernel dataplane | |
| `ipsec-follows-wan-address` (existing) | `test/ipsec/` | AC-6 and AC-7, with `auto` written | |
| `ipsec-local-address-arrives-later` | `test/ipsec/` | AC-8 | |
| `ipsec-startup-serves-bindable-peers` (existing) | `test/ipsec/` | Its two `respond` peers stay as they are | |
| `ipsec-local-address-completes-auto` | `test/editor/` | AC-18 | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `local-address-auto-uses-interface` | `test/interop-ipsec/scenarios/` | strongSwan 6.1.0 | AC-4, by the steps below | |
| `fqdn-remote-dynamic-local` (existing) | `test/interop-ipsec/scenarios/` | strongSwan 6.1.0 | AC-5, with `auto` written and no interface | |
| `mobike-initiator` (existing) | `test/interop-ipsec/scenarios/` | strongSwan 6.1.0 | `auto` beside an interface keeps the SAs through a move | |

Steps of `local-address-auto-uses-interface`: strongSwan accepts any remote
address and has MOBIKE off. The tunnel comes up from 172.28.0.2, the first
address of `eth0`. The checker adds 172.28.0.8 to `eth0`, makes it the source of
the route to strongSwan, and clears the SA in Ze. The new SA in strongSwan's own
list must name 172.28.0.2. If `auto` asked the route, it would name 172.28.0.8.
The checker first reads the route, to prove that it prefers 172.28.0.8. The lab
already uses each strongSwan behavior this needs: `mobike-initiator` accepts any
remote and reads the remote address from the SA list, and the port-translation
scenarios switch MOBIKE off.

## Subsystems changed

- `internal/component/ike/ipsec` - the leaf's type and descriptions, the parsed value, the entry check, the published local addresses
- `internal/component/ike/engine` - the closed leaf, the plan and its held peers, the connection attempt, the waiting report and its texts
- `internal/le/interoplab/ipsec` - the checker of the new scenario

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/ike/ipsec/yang` |
| YANG validation constraints | Yes | The shared address-or-`auto` type. Not `mandatory`: the need depends on `connection-type` |
| YANG custom validators | Yes | One entry check |
| CLI commands/flags | No | None |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | Yes | From the type |
| Functional test for new RPC/API | N-A | No new RPC. See Functional Tests |
| Pipe completeness | N-A | No command answer changes |
| Env var registration | N-A | Not under `environment` |
| Doctor check for runtime dependencies | No | No new file, port or service |
| Doctor code per problem class | Yes | `doctor-service-not-started` for a held peer; `doctor-ipsec-interface-address` for a waiting one, with new text; a refusal is reported by configuration validation |
| Prometheus counters/metrics | N-A | No new state |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ipsec-data-model.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md`, `docs/guide/migrating-from-vyos.md`, `docs/guide/production-diagnostics.md` |
| 7 | Wire format changed? | No | IKE and ESP do not change |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | The choice of the first source address is local policy |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: the new scenario, and the row of `fqdn-remote-dynamic-local` |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | No comparison page names the setting (see Public Pages) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `ipsec-3-data-model.md`, `ipsec-10-cli-diag.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The seven examples of section 7 |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ipsec-data-model.md` | It does not say that an initiating peer states its address | 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `ipsec.md`, `configuration.md`, `migrating-from-vyos.md`, `production-diagnostics.md` | Examples would be refused, and two pages advise to leave the setting out | 3, 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: searched `website` for `site-to-site`. The one configuration, in the VPN use case, states its address. The home router blog post is a dated record and stays | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: searched the pages for `local-address` | Nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `ipsec.md` | The same section on a WAN address | wiki sync |

## Design presentation

### What changes

A peer that Ze connects to says which local address Ze uses: an address, or
`auto`. With `vpn ipsec interface` written, `auto` is the address of that
interface. Without it, the system chooses. Ze refuses a commit that leaves the
setting out and gives the line to type. A peer that only answers does not need
it. A router with an old file still starts: that one tunnel stays down, the
others work, and `ze doctor` gives the line. A value the YANG type refuses
(such as `local-address any`) is refused by the parser at start, leading to the
rescue of `spec-start-from-an-accepted-configuration.md` (or exit 1 when none
can run; item 6).

### Before and after

1. A peer with nothing written.

```text
file:   peer hq { remote-address 198.51.100.9; }
before: accepted; Ze picks an address and does not say which rule it used
after:  error: vpn ipsec site-to-site peer hq: local-address is not set
          why: Ze opens this connection, so the configuration states the address it sends from
          fix: set vpn ipsec site-to-site peer hq local-address auto
```

2. `local-address auto`.

```text
before: refused; the message says to delete the setting
after:  accepted; with "interface pppoe0" Ze sends from the address of pppoe0
```

3. `ze start` on the file of example 1, which also holds a complete peer `dc`.

```text
before: both tunnels come up
after:  dc comes up; hq sends nothing and answers nothing;
        the log and ze doctor give the line of example 1
```

4. A peer changed from `respond` to `initiate` in one commit: Ze asks for `local-address` in that commit. Before, it did not.

5. `local-address 0.0.0.0`: accepted before, now refused with `auto` as the fix.

6. `ze start` on `local-address any`.

```text
before: Ze does not start
after:  the parser refuses the value; under spec-start-from-an-accepted-configuration.md
        Ze runs the last configuration that ran on this router and reports the line to
        correct, or exits 1 when no earlier configuration can run
```

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Require the setting on every peer | Thomas's rule is for connections Ze starts |
| `mandatory true` in YANG | It would also refuse a `respond` peer |
| Refuse `auto` beside `interface` | An operator on a changing WAN address would have no value to write |
| Rename the leaf to `source-address` | `local-address` is also the address Ze answers on, and the decision names it |
| Put the held peer in the existing waiting group | An address on the interface would start it, and the report would send the operator to the interface |
| Remove the held peer from the configuration at start | The discard entries of the XFRM interface it binds would go with it |

### Documents departed from

- `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "Following a dynamic WAN address": its table describes a peer with no `local-address`. Afterwards it describes `local-address auto`, or a `respond` peer with nothing written.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | `vpn ipsec interface pppoe0` is written, and a peer says `local-address auto`. The route to that peer goes out of `eth1`. Which address does Ze use? Your decision on servers says that `auto` lets the operating system choose | (a) recommended: the address of `pppoe0`, because the operator named that interface. This is what Ze does today for a peer with nothing written. `auto` then has one more meaning than on a server; (b) always the system's choice, here the address of `eth1`. One meaning everywhere, but the `interface` line no longer affects this peer, and a tunnel meant for `pppoe0` can leave elsewhere | Answered 2026-12-24: (a) ("Follow the recommendations." — when `vpn ipsec interface` is set and a peer writes `local-address auto`, Ze uses the first IPv4 address of that interface, keeping MOBIKE working on dynamic WANs). |

## Implementation Steps

The check becomes active in the phase that converts the repository, so every
shipped configuration is valid after each phase.

1. **Phase: Wiring (MANDATORY FIRST)** -- the shared type on the leaf, the three-state value, `auto` in the plan and in each reader
   - Tests: `ipsec-local-address-required` (red), `TestLocalAddressForms`, `TestPlanAuto`, `TestRespondAutoEqualsAbsent`
   - Verify: `auto` behaves as today's absent value, and the wiring test fails because absence is still accepted
2. **Phase: start** -- the closed leaf, the held peers, the reports
   - Tests: `TestPlanHoldsUnstatedPeer`, `TestStartHoldsOnlyThePeerWithoutLocalAddress`, `TestInterfaceWaitTextNamesAuto`
   - Verify: an absent value, `0.0.0.0`/`::`, or a family mismatch holds one peer at start, while a parse-refused value such as `any` exits 1 on a fresh store
3. **Phase: the check and the conversion** -- the entry check, and every configuration of section 7
   - Tests: `TestLocalAddressRequiredWhenInitiating`, `TestLocalAddressFamily`, and the functional tests
   - Verify: `ipsec-local-address-required` is green, and the IPsec suites start with no unexpected `doctor-service-not-started`
4. **Phase: interop and pages** -- the new scenario and the pages
   - Tests: the three interop scenarios
   - Verify: with the interface's address replaced by the route's in the plan, `local-address-auto-uses-interface` fails

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Each row of the tables in sections 4 and 6 has a test |
| Correctness | No path starts a session for a value not stated: apply, address event, clear, deferred start |
| Naming | The leaf is `local-address`, and its words are those of the shared spec |
| Data flow | One plan decides, and no reader compares the text with an empty string |
| Operator errors and doctor codes | Every refusal ends with the exact `set` line. No text advises to delete the leaf |
| Rule: `ai/rules/testing.md` | `TestLocalAddressMustBeLiteral` loses only its `auto` case, which the decision reverses |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| One old peer does not remove the block | `TestStartHoldsOnlyThePeerWithoutLocalAddress` |
| `auto` is the interface's address | the new interop scenario |
| Repository converted | the census of section 7, run again, finds no initiating peer without the setting outside a test of the refusal |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | The type refuses anything but an address or `auto` |
| Fail open | A held peer never removes an SPD entry, so its traffic is dropped under `discard` |
| Unsolicited requests | A held peer admits none |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior |
| Lint failure | Fix inline |
| Functional test fails | Check the AC |
| Audit finds a missing AC | Back to the relevant phase |
| 3 fix attempts failed | Stop, report, ask |

## Design Insights

- A `respond` peer with an interface written also takes the interface's address, and waits when there is none. The waiting group therefore holds peers of both kinds.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The owner's check holds the condition | `mandatory` in YANG | Only an initiating peer owes the setting |
| The held peers are a list of their own | Reuse the waiting list | An event must not start them |
| Nothing written on a `respond` peer equals `auto` | A fourth state | One meaning, and writing `auto` restarts no tunnel |
| The general type, not the IPv4 one | The IPv4 type of the shared spec | Tests commit an IPv6 pair today, and the IPv6 spec owns that refusal |

## Known Limitations
- IKE runs over IPv4 only. An IPv6 `local-address` beside an IPv6 `remote-address` is accepted at commit and never connects, as today. `plan/post-release/features/spec-ike-ipv6-transport.md` owns it.
- `auto` takes the first IPv4 address of the interface. There is no way to ask for the second one by position: the operator writes it.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7296 Section 2.11 | A `respond` peer with nothing written answers from the address the request reached | A stated address | `ipsec-start-holds-peer-without-local-address` (its `respond` peer) | the existing responder scenarios |
| RFC 4555 Section 3.5 | An initiating peer with `auto` announces its new address | A stated address stays fixed | `mobike-initiator` | `ipsec-follows-wan-address` (its peer with a stated address) |

## Review Gate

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
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path internal/component/ike/ipsec/`, `./le test unit pkg path internal/component/ike/engine/`, `./le test functional parse`, `./le test functional reload`, `./le test functional ipsec`, `./le test functional editor`, and `./le test integration interop-ipsec` for the scenarios named above
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (N-A: the setting takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script
