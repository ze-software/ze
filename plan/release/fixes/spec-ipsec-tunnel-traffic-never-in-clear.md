# Spec: ipsec-tunnel-traffic-never-in-clear

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | Ze sends the traffic of a tunnel that is down in the clear when a later `bypass` names it, at a boot, and on VPP under `unmatched bypass` |
| RFC gaps | - |
| Depends | `spec-ipsec-rules-outlive-a-planned-restart` (the index, the command, the takeover on Linux) |
| Split from | `spec-ipsec-tunnel-traffic-never-in-clear` |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas ruled on 1 January 2027 (voice-transcribed, `plan/records/ruling-ipsec-drops-rather-than-leaks.md`): "If you must go through the tunnel, you must go through the tunnel." `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "Tunnel traffic goes through the tunnel or is dropped", lists the moments where Ze does not do that. This spec was split on the same day, and its name stays with the part that is here.

**Built already** (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "The holds"): on the Linux kernel each policy-based tunnel that names its networks has a permanent entry that drops its traffic, the *hold*, at rank 4294967291, behind every tunnel and every operator entry.

**Goal:** close these moments:

| # | Moment | Today | After | Phase |
|---|--------|-------|-------|-------|
| 1 | The tunnel is down, and a later `bypass` names the packet | No, on both dataplanes | Closed: Linux, then VPP | 1, 5 |
| 2 | A commit that deletes or changes a tunnel is refused, by another plugin or after every plugin applied | Linux: no, by reading. VPP: no, with a `bypass` in the way | Closed: Linux, then VPP | 2, 5 |
| 3 | An unnamed tunnel is down: nothing says which networks are behind it | No, on both | The commit is refused when the traffic could leave | 3 |
| 4 | The machine starts, on Linux | Not checked, no by reading | Closed | 4 |
| 5 | The tunnel is down, `unmatched bypass`, on VPP | No | Closed | 5 |

**With another owner:**

| Moment | Owner |
|--------|-------|
| A planned restart of Ze or of `ike` | `spec-ipsec-rules-outlive-a-planned-restart`, the first part of the split |
| A stop on Linux, and a route-based tunnel whose route is withdrawn | `spec-ipsec-stop-and-route-based-tunnels`, which waits for Thomas |
| A tunnel in transport mode | `spec-ipsec-transport-mode-hold` |
| A commit that changes the dataplane, or adds a tunnel with its way out | `spec-ipsec-holds-before-the-interfaces` |
| The links of VPP at a boot | `spec-ipsec-links-wait-for-the-spd`. It lets the WAN link go up without rules after 120 seconds, or when VPP refuses the bind. The ruling forbids both, and that spec has to answer it |

**Words.** An *operator entry* comes from `vpn ipsec policy`, and the *final entry* from `vpn ipsec unmatched`. The *rank* is an `order` or a `policy-priority`: the lower number is tried first. A *way in* is a `bypass` that the operator ranked before a tunnel.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - registration
  → Constraint: nothing outside IPsec may name IPsec. What runs before the plugins is a registration.
- [ ] `docs/architecture/core-design.md` - Design decisions
  → Constraint: Ze always starts. A hold that cannot go in is reported, and ends nothing.
- [ ] `docs/architecture/ike/README.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md` - the moments, the settlement, the release of the old interface
  → Constraint: every writer of the engine state holds `applyMu`.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, "The holds", "One selector and several entries"
  → Constraint: the kernel holds one policy for each selector, direction and `if_id`, whatever the rank. An operator entry and a hold cannot share one.
  → Constraint: no rank may follow from which other peers exist, or a commit that adds a peer touches a running tunnel.
- [ ] `docs/architecture/config/transaction-protocol.md` - the end of a reload
  → Constraint: `config-complete` comes after the publication, with `accepted` true or false. `config-committed` comes before it.
- [ ] `docs/architecture/cli/plugin-modes.md` - the units of `ze install systemd`, and the removal
  → Constraint: no unit starts a program as root that the user `ze` can write.
- [ ] `ai/META-DECISIONS.md` - "Code and dependencies"
  → Decision: "When an omission would expose the router or leave behaviour to chance, refuse the config and name what to set". So phase 3 refuses.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md`, and RFC 4301 Section 4.4.1
  → Constraint: the operator orders the entries. An entry that he ranks before a tunnel wins with the tunnel up and down.

**Key insights:** (minimal context to resume after compaction)
- While a tunnel is up, its packets go into it. So a hold closes nothing that the tunnel left open.
- A hold needs the configuration alone. So it can go in before the network is up.

## Current Behavior (MANDATORY)

**Source files read:** (on 1 January 2027, at `0dc5f45b98`)
- [ ] `internal/component/ike/engine/tunnel_hold.go` - `trafficOf`, `peerHolds`, `tunnelHolds`. VPP has none
- [ ] `internal/component/ike/engine/tunnel_hold_commit.go`, `internal/component/ike/engine/tunnel_hold_session.go` - the warning about an unnamed tunnel, its doctor check, and the check for a commit that cuts its own session
- [ ] `internal/component/ike/engine/apply.go` - `applyConfigLocked` takes the hold of a deleted peer out at once (`pruneHolds`). `endTransaction` runs at `config-committed` and serves VPP alone
- [ ] `internal/component/ike/dataplane/vpp_holds.go` - a hold made from an old entry, which ends with the tunnel. Ze guesses whose entry it was
- [ ] `internal/component/ike/dataplane/vpp_policy.go` - `vppPriority` negates a rank, and maps each one above 2147483647 to one number
- [ ] `internal/component/ike/dataplane/vpp.go` - `vppUnsupportedSA` refuses transport mode and an `if_id`. No commit does
- [ ] `internal/component/kernelcap/loader/loader.go` - `LoadForStart` runs before any plugin starts
- [ ] `internal/plugins/systemd/unit.go` - `ze.service` starts after `network-online.target`

**Behavior to preserve:**
- A tunnel that is up carries what it carries today, at the same rank against every operator entry.
- An operator entry that ranks before a tunnel wins, with the tunnel up or down.
- A second tunnel, or a route-based one, carries the traffic of the first while that is down.
- Traffic that no tunnel names follows the operator entries and `unmatched`.

**Behavior to change:** the column "After" of the Task.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The holds on Linux, and the ledger of one selector | `tunnelHolds` in `internal/component/ike/engine/tunnel_hold.go`, `policyPlace` in `internal/component/ike/dataplane/policy_final.go` | See "Built already" | Extends: VPP, and the time of their removal. Ranks and ledger stay |
| The holds on VPP | `internal/component/ike/dataplane/vpp_holds.go` | Guessed from an old entry, and ends with the tunnel | Replaces: the holds of the configuration. The guess and `TunnelInForce` go |
| The end of a transaction | `endTransaction` | Releases at `config-committed`, on VPP | Extends: both dataplanes, at `config-complete` |
| The warning about an unnamed tunnel | `unnamedTunnelWarnings` | Warns, and the doctor reports it | Replaces the warning by a refusal with the same condition. The doctor check stays, for a start |
| Static capabilities of a backend | `BackendCapabilities`, `verifyStaticBackendCapabilities` | Refuses at commit what VPP cannot do | Extends: no route-based tunnel and no transport mode |
| The 10 second retry | `retryRefusedFinalEntries` | Tries a refused hold again | Extends: a refused part too |
| The mark, the sign and the command | `spec-ipsec-rules-outlive-a-planned-restart` | Find and remove the rules of IPsec in the kernel | Extends: the boot and the removal of Ze use them |
| Kernel preparation before the plugins | `LoadForStart` | Loads the modules of each enrolled feature | Extends: an enrolled feature can give a step that runs after them |
| The units that Ze writes | `internal/plugins/systemd` | `ze.service`, `ze-vpp@.service` | Extends: one more unit, before the network |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The hold of a tunnel that is away | `internal/component/ike` | "**A hold ends when the tunnel of its own peer is in force**" | departs | On VPP too a hold stays behind the tunnel, and ends with its configuration |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The holds | `internal/component/ike` | "A peer with `vti bind`, one in transport mode and VPP have no hold." | departs | VPP gets them. The other two are in specs of their own |
| `docs/guide/ipsec.md` | Traffic of a tunnel that is down | `internal/component/ike` | "unless a `bypass` of yours passes it" | departs | A `bypass` counts only when it ranks before the tunnel |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The holds | `internal/component/ike` | "Every hold has one fixed rank, and so has every delivery entry." | agrees | A part follows from the rank of a `bypass`, and never from another peer |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "In VPP v26.06, `ipsec_add_del_policy` puts a new SPD entry ahead of the entries of its type with the same priority, so of two outbound entries of one priority the one added last is tried first. Inbound, with Ze patches `0106` and `0109`, DISCARD wins at equal priority." | agrees | So each kind of entry gets a number of its own on VPP |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "Of two XFRM policies with one priority that match a packet, Linux v7.3 takes the older one." | agrees | So a part never shares a rank with an entry that it overlaps |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "On Linux v7.3 an XFRM interface drops a packet whose lookup at its if_id gives no SA." | agrees | So an exemption for such an interface opens nothing |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "XFRM policies of Linux v7.3 belong to the network namespace and not to the process that wrote them, so they stay when it ends. A policy that is set on a socket goes with the socket." | agrees | What a unit puts in before the network is there when Ze starts |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike` | "[RFC4301-4.4.1-4] [MUST] Thus, a user or administrator MUST be able to order the entries to express a desired access control policy. (§4.4.1)" | agrees | A `bypass` before the tunnel passes, one behind it does not take what the tunnel names, and a tie is refused |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | This spec carries the row out, and names who owns what stays open |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | The unit before the network starts no engine |
| `docs/architecture/core-design.md` | Design decisions | derived | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | Dropping is what happens when nothing else was decided |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts." | agrees | A start refuses nothing of this |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | `ike` stops then. The rules of the boot stay and hold the way in |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling." | agrees | Unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | The holds follow `vpn ipsec backend` |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | `vti bind` and `mode transport` with `backend vpp` are such features |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "applies only to forwarded routes and preserves" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | A start with `vti bind` and `backend vpp` runs, and the doctor reports it |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two reactor commands that write to a peer's session" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "are leaf-lists, so the config editor adds" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze accepts by default a second BGP session" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze never starts with a policy route" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "rows above stand with the earlier-configuration start path" | agrees | The holds come from the configuration that runs |
| `docs/architecture/core-design.md` | Design decisions | derived | "By default a long-lived stale route" | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "VPP stops when Ze stops, with systemd too." | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "Ze starts VPP directly from the bytes in the ze binary." | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "A preloaded wrapper answers the file calls" | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "A build of Ze without VPP needs no C compiler" | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "One program is on the disk" | agrees | The unit before the network runs `ze` |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The systemd unit that ze install systemd writes runs the launcher." | agrees | The new unit runs the launcher too |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Ze does not require root to run." | agrees | The new unit runs as the user `ze` with `CAP_NET_ADMIN` alone |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged" | agrees | The new unit has no step as root |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Old versions are kept: installing a version removes no other." | agrees | `ze uninstall all` also removes the new unit and the rules. Removing one version leaves both |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "An install of Ze that is not a package lives under /usr/local" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The launcher runs the latest installed version" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The version commands take the spelling the CLI grammar requires" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "There is no install.sh." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "A first-release version directory holds ze alone" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "VPP is supported in the first release alongside the Linux kernel dataplane" | agrees | Both dataplanes are in this spec |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | The new scenarios name the capabilities of their siblings |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | The command of the new unit reads the configuration in the same way |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "runs as one VRF-aware process serving all network instances" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | No operation is added. `config-complete` exists |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency edge loads" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry." | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The token-position rule for operational commands stays unchanged." | agrees | The new command is fixed words |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | The check of today stays. A part drops nothing that the tunnel would not take |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | A part is a flat policy for each pair, as an operator entry is |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "follow shell key conventions" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "offers adoption when it opens" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | A selector with an `@group` has a part for each pair it stands for |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "may stand alone in any address list and means nobody" | agrees | A selector that stands for nobody has no hold and no part |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse inversion on an empty placeholder" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "stay separate from unary `address-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "for the fixed MSS in firewall" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every service that contacts a configured server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is set on each server, not once for the service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Ze has no built-in server." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "root protection row above stands with" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The shared draft of the session editor" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Pending changes carry no numbers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant" | agrees | Ze does not guess the networks of an unnamed tunnel: it refuses, and says what to write |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "clears a shared draft that Ze cannot read" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "confirms a discard that Ze stopped" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "exchanges heartbeats over the SSH connection" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration: each policy-based `vpn ipsec site-to-site peer` in tunnel mode, and the operator entries.

### A `bypass` behind a tunnel (phase 1)

Each hold gets a *part* before every operator `bypass` that overlaps it outbound and ranks behind its peer. The part drops what the two have in common, one number before the `bypass`. The rest of the `bypass` passes. One number before the part stand the entries that pass what the part must not take:

| Passes before a part | When |
|----------------------|------|
| The same selector out of an XFRM interface, as before the holds | A peer binds one |
| ICMPv6 types 135 and 136 of the same addresses | The part covers ICMPv6. Without them no neighbor on the link is found, when a network of the tunnel holds an address of that link |

Both pass only what the `bypass` passes today, so no operator entry loses its place. A part goes in before its `bypass`, and out after it. Its role is `tunnel-hold`.

| Peers for 10.2.0.0/16, all down unless said | What happens |
|---------------------------------------------|--------------|
| A has 2000, a `bypass` for all ICMP has 3000 | A ping to 10.2.0.7 is dropped at 2999. A ping to the Internet passes |
| A has 1000, the ICMP `bypass` 1500, B 2000 and is up | B carries the TCP traffic. The ping is dropped at 1499, because behind that number the `bypass` would let it out |
| The same with B as a route-based tunnel | B carries both |

| The commit refuses | Why | The fix in the message |
|--------------------|-----|------------------------|
| A `bypass` whose part, or what stands before it, has no free number: an entry or a tunnel that overlaps it is there | Two entries of one rank have no order | The next `order` that keeps its place among the entries that it overlaps. When the numbers behind it are taken too, the name of the entry to move, and its new `order` |
| An operator entry with the selector of a part, above all a `bypass` that lies inside the tunnel | The kernel holds one policy for it. Such a `bypass` could pass nothing but the traffic of a tunnel that is down | Remove it, or give it an `order` before the tunnel, which sends this traffic in the clear all the time |

A start refuses nothing. It installs the part, leaves the operator entry out, and reports it.

### A commit that is refused (phase 2)

The holds and parts of the new configuration go in with the apply, beside those of the running one. What the new one does not ask for goes when the whole reload has ended, at `config-complete`. So do the old interface and the operator entries of a deleted `vpn ipsec` on VPP. After a refusal, the holds of the refused configuration go once the earlier one is applied again.

### An unnamed tunnel (phase 3)

The warning of today becomes a refusal. The commit is refused when something lets the traffic out while the tunnel is down:

| Way out | Linux | VPP |
|---------|-------|-----|
| `unmatched bypass` | Yes | Yes |
| Another policy-based tunnel that can bring its packets | Yes | No: VPP has no delivery entry |
| A `bypass` behind the peer that covers every address of its remote side, as the ICMP entries of the guide do | Yes | Yes |

The fix is a `traffic-selector` that names both sides, or `set vpn ipsec unmatched discard` when that is the one way out. A `bypass` for a part of the remote side is accepted: Ze cannot know that it belongs to the tunnel. `vti bind` and `mode transport` with `backend vpp` are refused too, because VPP has neither, and such a tunnel never comes up. A start refuses nothing, and `ze doctor` names the peer.

### The boot on Linux (phase 4)

One function answers from the configuration which rules stand in the kernel before the engine runs:

| Entry | Why |
|-------|-----|
| The holds | They drop |
| Each way in that overlaps a hold, each part before it with what passes before the part, and each `discard` that ranks before it and overlaps it | A person reaches the router when IPsec does not start, and no `bypass` passes more than it does while Ze runs |
| For an unnamed tunnel that the commit accepted: one entry for each family that drops all that is forwarded, at the rank of the final entry | Ze cannot tell its packets from others. The router itself stays in reach |

Everything else passes. The engine removes the last entry once its first apply has set the forwarding default: beside an engine it would stop the check of ICMP errors. Two callers put the rules in, in the order of their ranks, the ways in first:

1. A unit that systemd runs before the network is configured: `ze ipsec hold load`, as the user `ze`. `ze.service` wants it, and nothing else does.
2. A step of `ze start` before any plugin starts, for the appliance and for a Ze that a person starts. IPsec registers it with its kernel modules.

**When the kernel already has a rule of Ze's IPsec, or an engine uses it, both change nothing.** After a kill or a planned restart the old rules drop already, and a hold put over a tunnel entry would take away the one policy that names an old SA. The takeover of the engine settles all of it.

Both read the configuration as it is written, so a mistake elsewhere in it takes no hold away. When `vpn ipsec` is not there, has `backend vpp` or cannot be read, they change nothing. `ze uninstall all`, `ze uninstall systemd` and the removal of the package run `ze ipsec hold remove` and remove the unit.

### Holds on VPP (phase 5)

`vppPriority` gives every number above 2147483647 one value, and VPP tries the newer of two equal ones first. So the mapping changes: a rank up to 2147483647 becomes 2147483646 minus it, and the ranks at the end keep their distance to the final entry, which stays last. The IKE entries stay first. `show vpn ipsec dataplane policy` turns the numbers back, so an operator reads the same ranks on both dataplanes.

The holds and parts of the configuration then go into VPP before the operator entries, outbound and, as today, inbound. They replace those that Ze guesses from old entries.

### Transformation Path
1. Configuration to peers, in the parser of today.
2. Peers and operator entries to holds, parts and the rules of the boot, in pure functions. The commit check, the unit, the start step and the engine call the same ones.
3. Entries to the dataplane, through `InstallPolicy`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Daemon ↔ engine | `config-complete` in place of `config-committed` | No |
| `ze start` ↔ IPsec | The enrolment of IPsec in `kernelcap` | No |
| systemd ↔ `ze` | One unit, and `ze ipsec hold load` | No |

### Changed-Wire Census

No protocol message and no JSON key changes. Two values change: the priority of an entry in VPP, and which entries have the role `tunnel-hold`.

**Search evidence:** searched `PolicyRoleTunnelHold`, `vppPriority` and `MinInt32` in `internal/component/ike` on 2027-01-01. Positive control: `policyRoleNames` is found.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Priority of a VPP entry | writer | `internal/component/ike/dataplane/vpp_policy.go`, `vppPriority` | The one place | The new mapping |
| Priority of a VPP entry | reader | `policyInfoFromVPP` in `internal/component/ike/dataplane/vpp_readback.go`, `isVPPFinalEntry`, the stand-in of the tests, `internal/le/test/deployment/` | Each compares with the old numbers | They change with it. What an older Ze left differs and goes in the settlement |
| `role` of `show vpn ipsec dataplane policy` | writer | `policyRoleNames` in `internal/component/ike/dataplane/policy_role.go` | The one list | No new name |
| `role` of `show vpn ipsec dataplane policy` | reader | The tests and lab checks that count policies, operators and API clients | `test/ipsec/`, `internal/le/interoplab/ipsec/` | Each phase lists and changes those that it reaches |

### Integration Points
- `pruneHolds`, `endTransaction` - the time of the removal.
- `unnamedTunnelWarnings` - its condition is that of the refusal.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The step, the unit and the engine use the dataplane contract |
| No unintended coupling (components stay isolated) | Yes | No start code names IPsec |
| No duplicated functionality (extends existing, does not recreate) | Yes | One projection and one ledger. The guess of `vpp_holds.go` is deleted |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The step is a general part of an enrolment. The command registers |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | `policyRoleNames` has the role already |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The leaks are as read | The code. None of these moments was run | There is nothing to close at that moment | Each phase first runs its lab check red | unvalidated |
| A-2 | The kernel asks the policies for a neighbor message that it sends itself, so a part or a hold can drop it | The judge's reading. Not run | The two ICMPv6 entries are not needed | `TestPartLeavesNeighborDiscovery`, which also asks the built holds for a network with an address of the link. When a hold drops them, the same two entries go before the holds | unvalidated |
| A-3 | An accepted commit that deletes `vpn ipsec` gives the engine `config-complete` before its process ends | The order in `finishWithLock` of the plugin server. Not followed to the end | The holds stay, the doctor reports them, and AC-4 needs another end | `TestDeletedIPsecLeavesNoHold` | unvalidated |
| A-4 | The unit can read the configuration before the network is configured | It is on the local file system | The unit waits for a mount, and the network with it | `ipsec-hold-before-network` | unvalidated |
| A-5 | VPP orders entries by the new numbers as by the old ones, and finds its neighbors without a rule for them | It sorts a signed 32-bit number, and negative ones work today. The second was not read | The mapping changes again, in phase 5 alone. VPP has no ICMP type in a rule, so a part there leaves ICMPv6 alone | `TestVPPRanksStayApart` on a real VPP | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A part or a hold stops a tunnel that is up, or its backup | A tunnel carries nothing | The part is behind its tunnel, and the exemption before it (AC-1, AC-2) |
| R-2 | A person is locked out of a router whose IPsec does not start | SSH does not answer | The ways in (AC-8), and the command of the first part |
| R-3 | Commits are refused that are accepted today, and many test configurations name no networks | Red tests in phase 3 | The message has the fix, a start is never refused. Every configuration of the repository that the rule reaches changes in that phase |
| R-4 | Tests expect a guessed hold, or the old numbers of VPP | Red tests | Each such change goes to the test judge, with this spec as its source |
| R-5 | Many selectors and many `bypass` entries multiply the parts | A slow commit | Measured: milliseconds for hundreds of policies (Facts of `ipsec-8`, 2026-12-14) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The traffic of a tunnel stops while it is up, or a router whose IPsec does not start drops what it should pass |
| How is it reverted? | `sudo ze ipsec hold remove` with Ze stopped, then a revert of the phase. Each phase is one revert |
| Who else touches this path? | The specs of "With another owner", OSPFv3 in the dataplane package, `spec-cards-wait-for-their-rules`, which keeps a card off until its firewall rules are in, and `plan/post-release/features/spec-ipsec-refused-commit-restores-the-spd.md`, which changes the undo inside one apply |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A commit with a `bypass` behind a tunnel | → | The parts | `test/ipsec/ipsec-bypass-behind-a-tunnel.ci` |
| `ze config validate` with an unnamed tunnel | → | The refusal | `test/parse/ipsec-unnamed-tunnel-refused.ci` |
| `ze start` with `vpn ipsec` | → | The start step | `test/ipsec/ipsec-hold-before-interfaces.ci` |

## Acceptance Criteria

"Dropped" means: the capture of the WAN shows no packet with an address of the protected networks outside ESP, and the sender gets no answer.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A tunnel is up, on Linux and on VPP, with a `bypass` behind it, and narrowed by the far end. And IPv6 networks of a tunnel that hold an address of the link | It carries packets both ways, and a rekey loses none. What the far end narrowed away is dropped. Hosts on the link answer with the tunnel down | Neighbor messages, because they stay on the link |
| AC-2 | The three examples of "A `bypass` behind a tunnel", on Linux and on VPP (without the route-based one) | As the table says. With every tunnel down all of it is dropped | The traffic of the `bypass` that no tunnel names, and a `bypass` that ranks before the tunnel |
| AC-3 | Each row of "The commit refuses" in that section, and one where the numbers before and behind the `bypass` are taken | The commit and `ze config validate` are refused. What the message names is then accepted, and a ping of a tunnel that is down is dropped. A start with that file runs, and `ze doctor` names the entry | Entries with neighboring orders that no packet can both match are accepted |
| AC-4 | A commit deletes `vpn ipsec` or a peer, or changes its selectors. Another plugin refuses it, or the publication fails after every plugin applied | The traffic is dropped or carried throughout, and the tunnel is back afterwards. The same commit accepted leaves no entry of the deleted peer | What a new `bypass` of the refused commit passes until the earlier configuration is back |
| AC-5 | An unnamed tunnel with each way out of "An unnamed tunnel", on Linux and on VPP | The commit and `ze config validate` are refused, and name the peer, the way out and each fix. Each fix is then accepted. A start runs, and `ze doctor` names the peer | Accepted as it is: the peer under `unmatched discard`, without such a `bypass`, and on Linux without another policy-based tunnel that can bring its packets |
| AC-6 | `vti bind`, and `mode transport`, with `vpn ipsec backend vpp` | The commit is refused, and says that VPP has no such tunnel, and to use a `traffic-selector` in tunnel mode or `backend kernel` | None: such a tunnel never comes up today |
| AC-7 | A Linux machine boots with systemd, with forwarding on in `sysctl.conf` and `unmatched bypass`. And the appliance boots | The traffic of each tunnel is dropped from the first link that is up until the tunnel carries it | The router's own packets for an unnamed tunnel, see Known Limitations |
| AC-8 | The same boot, and IPsec does not start, or the start leaves `vpn ipsec` out because of a mistake in it. Order 50 discards Telnet, order 100 is a `bypass` for the management network, and a tunnel names both | SSH from the management network answers, Telnet from there is dropped, and so is the other traffic of the tunnel. The log and `ze doctor` say so | The two operator entries, because they rank before the tunnel. Traffic that no tunnel names passes |
| AC-9 | `ze start` after a kill and after a planned restart, and the unit beside a running engine | The step and the unit change nothing in the kernel. The engine then finds every old SA by its tunnel entry, and settles | The old rules, until the settlement |
| AC-10 | The three removals of Ze | No rule of Ze's IPsec, and no unit of it, is left | The policies of other programs |
| AC-11 | VPP with `unmatched bypass`, a tunnel that is down, never was up, or was up before a kill, and VPP restarts under Ze | The traffic is dropped until the tunnel carries it. `show vpn ipsec dataplane policy` lists the hold at 4294967291, before the final entry | Traffic that no tunnel names passes |
| AC-12 | The kernel or VPP refuses a part or a hold | A commit is refused, and the running rules stay. A start runs on, reports `doctor-ipsec-spd-install-refused`, and tries again every 10 seconds | The traffic of that peer can leave until the retry succeeds |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Keeps the ICMP entries of the guide, and a far end goes down | Parts, kernel | `tunnel-traffic-never-clear` |
| 2 | Reboots the router | Unit, start step, first apply, tunnel | `ipsec-hold-before-network` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPartsOfAHold` (`engine`) | AC-2: the examples, two peers with one selector, what passes before a part, and no part for a `bypass` before the peer or for a gate | |
| `TestPartStopsTheBypassOfADownTunnel` (`engine`, integration) | AC-2 with packets, IPv4 and IPv6 | |
| `TestPartLeavesNeighborDiscovery` (`engine`, integration) | AC-1, A-2, for a part and for a hold | |
| `TestPartRefusals` (`engine`) | AC-3, and that each named fix is accepted | |
| `TestReleaseWaitsForThePublication` (`engine`) | AC-4: nothing goes at `config-committed`, for both backends | |
| `TestDeletedIPsecLeavesNoHold` (`engine`) | AC-4, A-3 | |
| `TestUnnamedTunnelIsRefusedWhenItCanLeak` (`engine`) | AC-5, one case for each way out and backend | |
| `TestVPPRefusesTunnelsItDoesNotHave` (`engine`) | AC-6 | |
| `TestRulesOfTheBoot` (`engine`) | AC-7, AC-8: which entries, and their order in time | |
| `TestStartStepLeavesOldRulesAlone` (`engine`, integration) | AC-9 | |
| `TestStartStepRunsAfterTheModules` (`kernelcap/loader`) | The registration, on a vendor kernel and on Ze's own | |
| `TestUnitBeforeTheNetwork` (`internal/plugins/systemd`) | The unit, its order, its user, and AC-10 | |
| `TestVPPRanksStayApart` (`dataplane`, and on a real VPP) | A-5, AC-11: the order of each kind, and the way back to Ze's numbers | |
| `TestVPPHoldsOfTheConfiguration` (`dataplane`) | AC-11: a start, a commit and a replay, with the hold before the bind | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `order` of a `bypass` behind a peer of 2000, when nothing passes before its part | 2002 and up | 2147483647 | 2001 | N/A, the YANG range ends there |
| The same with an XFRM interface bound, or for ICMPv6 | 2003 and up | 2147483647 | 2002 | N/A, as above |
| A rank on VPP | 0 to 2147483647, and 4294967290 to 4294967295 | 4294967295 | -1 | N/A, the largest number that Ze uses |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-bypass-behind-a-tunnel` | `test/ipsec/ipsec-bypass-behind-a-tunnel.ci` | The part is listed. A `bypass` without a free number is refused, and the named fix accepted | |
| `ipsec-unnamed-tunnel-refused` | `test/parse/ipsec-unnamed-tunnel-refused.ci` | The refusal, and each fix | |
| `ipsec-hold-before-interfaces` | `test/ipsec/ipsec-hold-before-interfaces.ci` | The rules are in before the first interface is configured | |

### Interop Tests (Scope: protocol)

No message on the wire changes. The proof is packets on a cable: a sender, a capture on the WAN, and a count of clear packets. Each scenario is red before its phase.

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `tunnel-traffic-never-clear` | `test/interop-ipsec/scenarios/` | strongSwan | Linux: AC-2, AC-4 | |
| The three `hub-spoke` scenarios of `spec-ipsec-hold-before-delivery` | `test/interop-ipsec/scenarios/` | strongSwan | What is built stays. Green before and after phases 1 and 2 | |
| `ipsec-wireguard-vpp-memory`, new check `ipsec-bypass-behind-a-tunnel` | `internal/le/test/deployment/` | Ze with the kernel backend | VPP v26.06: AC-2, AC-11. Its checks after a kill stay green, with no expectation weakened | |
| `./le test qemu`, check `ipsec-hold-before-network` | `internal/le/test/qemu/` | None: a host in a network namespace sends | AC-7, AC-8, with systemd and on the appliance | |

## Subsystems changed
- `internal/component/ike` - the parts, the time of a removal, the refusals, the rules of the boot, the ranks and holds on VPP
- `internal/plugins/systemd` - the unit before the network, and its removal
- `internal/component/kernelcap` - the step that an enrolled feature runs after its modules, before the first plugin

The maintainer script of the package gains one line for the removal. It is no feature code.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No setting is added |
| YANG validation constraints | No | As above |
| YANG custom validators | No | The commit check of today gains the refusals |
| CLI commands/flags | Yes | `ze ipsec hold load` for the unit, in `internal/component/ike/cmd` |
| CLI grammar (keyword before value) | Yes | Fixed words, no value |
| Editor autocomplete | N-A | No setting |
| Functional test for new RPC/API | Yes | The `.ci` files |
| Pipe completeness | Yes | The answer is a list of what went in |
| Env var registration | No | None |
| Doctor check for runtime dependencies | Yes | The check of the installed unit asks for the new one |
| Doctor code per problem class | Yes | No new code. `doctor-ipsec-spd-install-refused`, `doctor-ipsec-tunnel-unnamed`, `config-plugin-verify` for a start with a refused configuration, `doctor-service-unit` |
| Prometheus counters/metrics | No | The state of each tunnel has its metric |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ikev2-engine.md` |
| 2 | Config syntax changed? | No | No setting changes |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | No plugin is added |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md`, `docs/guide/vpp.md`, `docs/guide/ze-install.md` |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | No | The gaps of RFC 4301 are about unmatched packets, and stay |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: the new scenario |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See "Public Pages" |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-7-ikev2-engine.md` (each phase changes its rows of the table of moments), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/cli/plugin-modes.md` (the unit) |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/architecture/doctor-and-health-checks.md`: the step of an enrolment |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The pages of row 12, and `docs/architecture/ike/ipsec-dataplane-inspection.md`. Run `./le spec citation anchors` at each phase |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The ICMP entries and the examples without a `traffic-selector` in `docs/guide/ipsec.md` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | When tunnel traffic is dropped | Each |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/guide/vpp.md`, `docs/guide/ze-install.md`, `docs/guide/command-reference.md` | "Traffic of a tunnel that is down", the ICMP entries, the unit | Each, with its code |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/site-to-site-vpn/index.md` | To be read for a peer without a `traffic-selector` | 3 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: `grep -in ipsec` of the three pages finds no row on a tunnel that is down | Nothing | - |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md`, `../wiki/vpp.md` | They follow the guides | wiki sync |

## Design presentation

### What changes

The traffic of a tunnel that is down is dropped also when a wider `bypass` of yours stands behind the tunnel, while the router boots, and when a commit is refused. VPP does the same as the Linux kernel. Only a `bypass` that you rank before the tunnel sends its traffic in the clear.

```text
packet 10.1.0.5 -> 10.2.0.7          tried in this order
  |
  +-- your entries with a lower order      a bypass here passes, tunnel up or down
  +-- the tunnel                           there while it is up
  +-- the part before a later bypass       drops what belongs to the tunnel       NEW
  +-- your later bypass                    passes the rest
  +-- the hold                             drops                                  NEW on VPP
  +-- what tunnels brought, and unmatched

boot                unit before the network -> first step of ze start -> IPsec     NEW
```

### Before and after

The peer `branch` has the local side 10.1.0.0/16, the remote side 10.2.0.0/16 and `policy-priority` 2000. Seen on the WAN cable:

| # | You do | Before | After |
|---|--------|--------|-------|
| 1 | The far end is down, and you have the ICMP entries of the guide, with `order 3000` | The clear ping `10.1.0.5 > 10.2.0.7` | Nothing. A ping to the Internet still passes |
| 2 | You reboot a router with `unmatched bypass` | Clear packets until Ze runs | Nothing until the tunnel is up |
| 3 | VPP, `unmatched bypass`, and the far end is down | The clear ping | Nothing |

4. A commit that Ze now refuses, beside `unmatched bypass`:

```text
peer branch {
    remote-address 198.51.100.7;
}
```

| Before | After |
|--------|-------|
| Accepted with a warning, and the traffic can leak | Refused: "the configuration does not say which networks are behind the tunnel of peer `branch`, and `vpn ipsec unmatched bypass` lets its traffic out while the tunnel is down. Name them with `set vpn ipsec site-to-site peer branch traffic-selector 1 local prefix <the networks behind this router>` and `... remote prefix <the networks behind branch>`, or use `set vpn ipsec unmatched discard`" |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Move a later `bypass` behind the holds | An operator `discard` between the two would then win against it |
| Refuse every `bypass` behind a tunnel | The ICMP entries of the guide are such entries, and rightly so |
| All ranks doubled, so that a number is always free | Listings would show numbers that nobody wrote, and the highest ones do not fit |
| Accept an unnamed tunnel with a warning, as today | It leaves moment 3 open. The fix is one line for each side |
| The start step replaces what a killed Ze left | It takes away the policies that name the old SAs |

### Documents departed from

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "The hold of a tunnel that is away": "**A hold ends when the tunnel of its own peer is in force**". After phase 5 it ends with its configuration, on VPP too.
- The same page, "The holds": "A peer with `vti bind`, one in transport mode and VPP have no hold." After phase 5 VPP has them.
- `docs/guide/ipsec.md`, "Traffic of a tunnel that is down": "unless a `bypass` of yours passes it". After phase 1: unless a `bypass` that ranks before the tunnel passes it.

### Choices for Thomas
none

## Implementation Steps

Each phase lands alone, with its pages. The first part of the split lands before phase 4, because it has the way out.

1. **Phase: A later `bypass` (Linux).** Tests: the four of parts, `ipsec-bypass-behind-a-tunnel`, `tunnel-traffic-never-clear`. Closes moment 1 on Linux. AC-1, AC-2, AC-3, AC-12
2. **Phase: Refused commits.** Tests: `TestReleaseWaitsForThePublication`, `TestDeletedIPsecLeavesNoHold`, `tunnel-traffic-never-clear`. Closes moment 2 on Linux, and on VPP when the publication fails. AC-4
3. **Phase: Tunnels that name nothing, and tunnels that VPP does not have.** With every configuration of the repository that the refusals reach. Tests: `TestUnnamedTunnelIsRefusedWhenItCanLeak`, `TestVPPRefusesTunnelsItDoesNotHave`, `ipsec-unnamed-tunnel-refused`. Closes moment 3. AC-5, AC-6
4. **Phase: The boot (Linux).** Tests: `TestRulesOfTheBoot`, the two of the start step, `TestUnitBeforeTheNetwork`, `ipsec-hold-before-interfaces`, `ipsec-hold-before-network`. Closes moment 4. AC-7 to AC-10
5. **Phase: Holds on VPP.** `vpp_holds.go` works on a real VPP today, so its code goes only in the change that has passed the two checks after a kill and `vpp-ipsec-takeover`. Tests: `TestVPPRanksStayApart`, `TestVPPHoldsOfTheConfiguration`, and the VPP check `ipsec-bypass-behind-a-tunnel`. Closes moment 5, and 1 and 2 on VPP. AC-11, and the VPP half of AC-1, AC-2 and AC-12

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Correctness | No path removes a hold before the reload has ended. Look for each caller of the removal |
| Order in time | A part goes in before its `bypass`, and out after it |
| Stale comments | `applyConfigLocked` and `vppPriority` say today what this changes |
| Fail open | Each early return between "the tunnel goes" and "the hold is in" |
| A peer that decides what is dropped | No hold comes from what a peer negotiated |

A lab check that counts no clear packet before its phase sends that moment back to research.

## Known Limitations
- **A host without systemd where a person starts Ze.** Before `ze start` the kernel forwards as the host tells it. An interface that the initial RAM disk sets up is earlier than the unit too.
- **The router's own packets for an unnamed tunnel,** at a boot before IPsec has applied. A `traffic-selector` closes it.
- **A `bypass` for a part of the remote side of an unnamed tunnel** passes that traffic while the tunnel is down.
- **Packets that arrive in the clear for a tunnel that is down** are accepted on Linux under `unmatched bypass`, as today. Nothing of Ze leaves by that, because the answer meets the hold.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 4.4.1 | `unmatched discard`: the operator orders the entries, and a part follows that order | `unmatched bypass` passes what no tunnel names | `TestPartsOfAHold`, `TestPartRefusals` | `tunnel-traffic-never-clear` with `unmatched bypass` |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-12 demonstrated, and every user story has a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run by the main thread: `./le test unit pkg path ./internal/component/ike/...`, `./le test integration` with `interop-ipsec`, `./le test deployment vpp scenario ipsec-wireguard-vpp-memory` and `./le test qemu`
- [ ] Integration and Documentation checklists answered with evidence, and `ai/rules/quality.md` satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it, with a clean `/ze-review` gate
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-ipsec-tunnel-traffic-never-in-clear.md` only, in the same `./le commit create` script

## Review Gate

### Run 1
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
