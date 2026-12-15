# Spec: firewall-dynamic-address-group

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Packet-triggered set population is an extension; the existing set flag repair has already landed. |
| Scope | config |
| Depends | `spec-address-group-consumers-1-forwarding` (closed), `plan/post-release/features/spec-firewall-remote-group.md` |
| Phase | - |
| Updated | 2026-12-15 |

## Task

A firewall term can learn a packet address for later matches in the same firewall
table. Define
`policy { address-group recent { dynamic { family ipv4; timeout 60; size 4096; } } }`.
Use `then { add-to-group { group @recent; field source; } accept; }`
and `when { source-address @recent; }` in another term. The definition
belongs to `policy`. Neither term declares a firewall set.

The firewall registers the `dynamic` source with the foundation in
`internal/core/policygroup` and augments `policy address-group` in
`internal/component/firewall/yang/ze-firewall-conf.yang` with a **`presence`
container** `dynamic` (so its mandatory children comply with `RFC7950-7.17-1`
and are required only when `dynamic` is present). A definition selects one
`family` (`ipv4` or `ipv6`), a `timeout` in seconds (`1..86400`), and a `size`
entry limit (`1..65536`). All three are required when `dynamic` is configured.
The `dynamic` source is exclusive with every other source (`cidr`, `dns`,
`url`, `country`), including `cidr [ none ]`. A group with no source is a
placeholder, never an insertion target. A `dynamic` source with zero learned
entries is valid and matches nobody until the first insertion.

Under [Decision 13](../../records/ruling-policy-address-group-everywhere.md#dynamic-group-linux-nf_tables-limits-and-reload-preservation-2026-12-14),
**`invert yes` is refused on any `dynamic` address group** at commit, reload,
start, and `ze config validate`. Linux `nf_tables` negated set lookup
(`NFT_LOOKUP_F_INV`) matches every packet on an empty set and exposes no
packet-path expression to test `set->nelems > 0` atomically against live
expiries, which conflicts with Decision 10a's rule that empty source data must
never match everyone. The refusal is an `opererr` naming the group, explaining
the Linux `nf_tables` limit, and giving the fix (remove `invert yes` from the
dynamic group, or use a non-dynamic source such as `cidr`, `dns`, `url`, or
`country`). `invert yes` remains supported on `cidr`, `dns`, `url`, and
`country` groups.

Extend remote-group's schema capability in `internal/component/config/yang` and
`internal/component/policy` with a distinct packet-set capability for matches
and a target-only mode for insertion. A stored-feed reader gets neither
implicitly. Extend `internal/core/policygroup` lookup with a typed result for
capable readers containing the ordinary prefix union, stored dependencies, and
deduplicated packet-set descriptors (name, family, size, timeout). The
prefixes-only API refuses packet sets. Never serialize a kernel handle into
plugin configuration.

Only firewall address matches and the `add-to-group` insertion action can use
the `dynamic` source. Declare support on those leaves through the source
capability check in the reference walk. A reader of stored feeds alone is
insufficient. A service, route-policy, or BGP prefix-list reference fails with
the leaf, group name, and fix to use a literal or stored group. Keep the action
target a typed policy group reference that requires a name. Reject a literal, a
different group kind, an unknown name, a family mismatch, a non-dynamic target,
and an inverted dynamic group before applying anything.

### Shared learned membership within one firewall table

Under [Decision 14](../../records/ruling-policy-address-group-everywhere.md#dynamic-group-linux-nf_tables-limits-and-reload-preservation-2026-12-14)
(narrowing [Decision 11](../../records/ruling-policy-address-group-everywhere.md#shared-learned-membership-2026-12-13)
under the Linux `nf_tables` limit that every kernel set belongs strictly to one
`struct nft_table`), **each `dynamic` address group may be referenced by at most
one firewall table**, preserving Ze's 1:1 logical-to-kernel table model.
Referencing the same `dynamic` group (whether as a match or as an `add-to-group`
target) from two firewall tables is refused at commit, reload, start, and
`ze config validate` with an `opererr` naming the group, the conflicting tables,
the Linux table-scoped set limit, and the fix to place the sharing chains in one
`inet` table.

Within that single table, every chain referencing the group shares one kernel
set: a successful insertion from any writer chain is immediately visible to the
next lookup in every other chain in that table (including read-only match chains
that perform no insertion). Require at least one writer term in the referring
table for a referenced dynamic group. Deduplicate equal addresses from different
writer chains and enforce one capacity (`size`) and one sliding expiry
(`timeout`) per key for the group. An expired key disappears from all chains in
the table immediately.

### Sliding expiry

[Decision 12](../../records/ruling-policy-address-group-everywhere.md#sliding-expiry-2026-12-13)
sets the deadline to the time of the latest successful `add-to-group` plus the
configured `timeout`. Any writer chain in the table can refresh the same key. A
read-only lookup, a failed insertion, or a packet that misses the term leaves
the deadline unchanged. A refresh of an existing key uses no additional slot and
succeeds even when the set is at capacity (`size`). After expiry, a new
insertion creates a fresh entry.

The [existing experiment](../../../docs/architecture/firewall/table-ownership-and-shutdown-flush.md#packet-learning-at-capacity)
rules out plain `NFT_DYNSET_OP_ADD` because `add` does not renew an existing
key's timeout and stops rule evaluation on a full set. Lower `add-to-group` to
`expr.Dynset` with `NFT_DYNSET_OP_UPDATE` and the configured timeout, and place
the insertion rule in its own step ahead of the terminal verdict rule in the
action helper chain so full-set saturation can never skip `accept`, `drop`, or
`reject`. Prove renewal, saturation verdict preservation, and multi-chain
visibility in the Linux packet fixture.

### Membership during a reload

Under [Decision 15](../../records/ruling-policy-address-group-everywhere.md#dynamic-group-linux-nf_tables-limits-and-reload-preservation-2026-12-14)
(Choice C-3), **unrelated firewall reloads preserve learned entries and their
remaining timeouts**. When rules, chains, or non-dynamic sets change around an
unchanged `dynamic` group (or a stored feed refreshes), the nftables backend
updates the table's chains, rules, and non-dynamic sets **in place** inside one
atomic netlink batch without deleting the table or its unchanged dynamic sets. A
60-second key with 40 seconds left before an unrelated commit still expires at
its original deadline, and any insertion or refresh racing the reload is
retained.

For changes to the dynamic group itself:
- Changing `timeout` updates per-rule `expr.Dynset.Timeout` (`NFTA_DYNSET_TIMEOUT`)
  on writer rules without flushing existing entries (whether Linux
  `nf_tables_newset` also mutates set-level `NFTA_SET_TIMEOUT` in place is
  verified by `TestDynamicRebuild`); existing keys keep their remaining
  deadlines and future insertions and refreshes use the new timeout.
- Changing `size` or `family` recreates and flushes that dynamic set in the
  same atomic batch because Linux `nf_tables` makes `set->size` and key type
  immutable after set creation.
- Filter-input restore and rollback (`PrepareTableRestore` / `stageNftRestoreBatch`)
  use the same in-place preservation path for tables carrying surviving dynamic
  sets instead of deleting those tables whole.
- Removing the last reference to the dynamic group from the table (or deleting
  the group) deletes that kernel set once the transaction commits; a subsequent
  new definition starts empty.
- Membership is runtime state and does not persist across reboot or daemon
  shutdown.

## Current Behavior

- `internal/component/firewall/model.go` defines `firewall.Set` with `Name`,
  `Type`, `Flags` (`SetFlagDynamic`, `SetFlagTimeout`, `SetFlagConstant`,
  `SetFlagInterval`), `RawIntervals`, and `Elements`. It has **no `Size` field**
  and **no set-level `Timeout` field**.
- `internal/component/firewall/config.go` (`parseThenBlock`) emits modifiers
  before the terminal verdict. `internal/component/firewall/validate.go`
  (`validateAction`) validates actions in their table and chain. There is no
  `add-to-group` action today.
- `internal/plugins/firewall/nft/lower_linux.go` (`lowerSet`) already lowers
  `SetFlagDynamic`, `SetFlagTimeout`, and `SetFlagConstant` onto
  `nftables.Set`, and attaches an automatic anonymous `expr.Counter` and
  `Rule.UserData` (term name) to every rule it lowers. There is no `expr.Dynset`
  lowering today.
- `internal/plugins/firewall/nft/backend_linux.go` (`Apply`) currently deletes
  every existing `ze_*` table it is about to program and re-adds the table whole
  in one netlink batch. Likewise, `internal/plugins/firewall/nft/restore_linux.go`
  (`PrepareTableRestore`, `buildNftRestoreBatch`, `stageNftRestoreBatch`) and
  `internal/component/firewall/restore.go` (`TableRestore`) collect replaced
  tables into `deletes` and emit `conn.DelTable(table)`. Both whole-table paths
  would destroy runtime-learned dynamic set elements on reload or restore.
- `internal/component/firewall/audit.go` (`AuditTables`, lines 36–111) and
  `internal/component/firewall/drift.go` (`checkFirewallDrift`, lines 32–169)
  compare `LastApplied()` against `Backend.ListTables()` by table presence,
  chain count (`len(at.Chains) != len(dt.Chains)`), and per-chain term count
  (`len(ac.Terms) != len(dc.Terms)`) — they do **not** compare set elements.
  Consequently, the real drift hazard is generated synthetic helper chains and
  rules inflating kernel chain or term counts relative to `LastApplied()`.
- `internal/plugins/firewall/nft/cmd_show.go` (`handleShowFirewallRuleset`,
  lines 121–289, and `handleShowFirewallGroup`, lines 295–385) currently reads
  tables and sets from `firewall.LastApplied()` (plus `b.GetCounters` for
  ruleset term counters), **not** from `internal/plugins/firewall/nft/readback_linux.go`
  (`ListTables` / `fillSets`). Because packet-learned elements exist only in
  the kernel and never in `LastApplied()`, `cmd_show.go` must query live kernel
  set elements via `readback_linux.go` for `SetFlagDynamic` sets.

## Existing Mechanisms

| Mechanism | Where | Current behavior | Extension |
|---|---|---|---|
| Policy group source registry | `internal/core/policygroup`, `internal/component/policy`, `internal/component/config/yang` | Source exclusivity, `ze:reference` walk, stored-feed capability | Register `dynamic` source with packet-set and target-only capabilities; augment `policy address-group` with a `presence` `dynamic` container; refuse `invert yes` on `dynamic` groups; return typed packet-set descriptors for capable readers. |
| Firewall set model & validation | `internal/component/firewall/model.go`, `config.go`, `validate.go` | `Set` lacks `Size` and set-level `Timeout`; `parseThenBlock` / `validateAction` handle existing modifiers and verdicts | Add `Size` and `Timeout` to `firewall.Set`; parse and validate `add-to-group`; enforce single-table-per-dynamic-group, writer-present, family, jump-depth, and allowed-companion action rules. |
| Kernel lowering & in-place reload | `internal/plugins/firewall/nft/lower_linux.go`, `backend_linux.go` | Whole-table delete+re-add; automatic `expr.Counter` + `UserData` on every rule | Lower `Set.Size` and `Set.Timeout` in `lowerSet`; lower `add-to-group` to `expr.Dynset` with `unix.NFT_DYNSET_OP_UPDATE`; suppress automatic counters/`UserData` on synthetic helper dispatch and insertion rules; use `Conn.FlushChain` and in-place chain/rule/non-dynamic-set updates inside one atomic batch to preserve surviving dynamic sets. |
| Filter-input restore & rollback | `internal/plugins/firewall/nft/restore_linux.go` (`PrepareTableRestore`, `buildNftRestoreBatch`, `stageNftRestoreBatch`), `internal/component/firewall/restore.go` (`TableRestore`) | Emits `conn.DelTable(table)` for every replaced table in both candidate and compensation batches | Update tables carrying surviving dynamic sets in place during filter-input restore and rollback so stored-feed restores and rollbacks preserve learned entries and remaining timeouts (AC-13). |
| Drift audit & operational readback | `internal/component/firewall/audit.go` (`AuditTables`), `drift.go` (`checkFirewallDrift`), `internal/plugins/firewall/nft/readback_linux.go` (`readTables`, `fillSets`), `cmd_show.go` (`handleShowFirewallRuleset`, `handleShowFirewallGroup`) | `AuditTables`/`checkFirewallDrift` compare table presence, `len(at.Chains)`, and `len(ac.Terms)` against `LastApplied()`; `cmd_show.go` reads `LastApplied()` (never `readback_linux.go`) | Prefix synthetic helper chains with a reserved internal prefix (`_ze_dyn_`) and filter them in `readback_linux.go` so `ListTables()` aligns with `LastApplied()` chain/term counts; extend `fillSets` for `Set.Size`/`Set.Timeout`/`Expires` and query live kernel elements in `cmd_show.go` for `SetFlagDynamic` sets. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/firewall/nft` | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | AC-3 and AC-8 use `NFT_DYNSET_OP_UPDATE` so every successful insertion renews the deadline even at capacity; read-only lookups leave it unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/firewall/nft` | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | Narrowed by the 2026-12-14 Decision 14 row below: sharing holds across all chains of the single referring table; two-table references are refused. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/firewall/nft` | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table, keeping Ze's 1:1 kernel table model. Chains sharing a dynamic group sit in one `inet` table." | agrees | AC-9 and AC-14 enforce at most one firewall table per `dynamic` group at commit, reload, start, and validate, and share one kernel set across all chains in that table. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/firewall/nft` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via in-place chain and rule updates; flush and recreate a dynamic set only when its own `size` or `family` changes." | agrees | AC-13 updates chains, rules, and non-dynamic sets in place inside one atomic netlink batch, recreating a dynamic set only when its `size` or `family` changes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/firewall/nft` | "Static policy groups hold values without per-entry expiry." | agrees | Timeout applies only to `dynamic` packet-learned sets; static alternatives in the same match retain their configured lifetime. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "is Ze's one named list of addresses and prefixes" | agrees | Uses the shared `policy address-group` type and reference walk for `dynamic`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`" | agrees | The shared address type and forwarding group types retain the selected names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | Forwarding checks each group's declared family against the table before merging alternatives. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | Service lists cannot reference `dynamic` groups; service longest-prefix matching is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Equal-length matches on both service lists deny access" | agrees | Service equal-length deny tie-breaking is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback" | agrees | Management commit guard behavior is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | The `policy` root remains protected at startup; invalid `dynamic` definitions fail startup rather than being pruned. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies" | agrees | IPsec bypass and discard policies do not accept `dynamic` groups and are unaffected. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The source registry enforces exclusivity between `dynamic` and every other source. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | URL source behavior is unaffected. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No alternate inversion syntax is introduced. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Narrowed by the 2026-12-14 Decision 13 row below; empty source data never yields a universal match. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit, while keeping `invert yes` on `cidr`, `dns`, `url` and `country`. Linux `NFT_LOOKUP_F_INV` matches every packet on an empty set and has no packet-path check for non-empty sets." | agrees | AC-12 refuses `invert yes` on any `dynamic` group at commit, reload, start, and `ze config validate` with the Linux limit and fix. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | A list of only empty placeholder definitions is still refused; a configured `dynamic` source is a valid live source even while empty. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | `none` remains a standalone literal and cannot be combined with `dynamic`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Literal `[ none ]` on a blocking rule remains valid. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | A group holding `cidr [ none ]` remains valid on a blocking rule and is refused as an `add-to-group` target. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Every named definition a config references by `@name` lives under `policy`" | agrees | `dynamic` definitions live under `policy address-group`; the firewall builds the kernel set inside the referring table. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "An address group names each source of its members by the form of its entries" | agrees | The `dynamic` container is distinct from `cidr`, `dns`, `url`, and `country`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A list may name a defined empty group alongside other members" | agrees | An empty placeholder alongside a `dynamic` group or literal adds no alternative and remains valid. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "we should use/store the hash of the yang we pre-compiled" | agrees | The `dynamic` augment uses normal YANG compilation and cache hashing. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A fresh download generates the built-in YANG cache on its" | agrees | Generated YANG cache artifacts stay untracked in git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The interactive CLI and config editor follow shell key conventions" | agrees | Interactive key bindings are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The settings a client gives feature X (the BFD timers" | agrees | Firewall augments `policy address-group` with `dynamic` so binaries without firewall do not carry `dynamic`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with" | agrees | BFD leaves are unaffected. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize" | agrees | BFD client grammar is unaffected. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A session editor (SSH, attached console) offers adoption when it" | agrees | Session adoption behavior is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The adoption offer is by identity (account and origin). It" | agrees | Session adoption identity rules are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Adopting requires the `config set` permission, the one typing the" | agrees | Session adoption permissions are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Only the sessions of the same user and the same" | agrees | Session adoption scoping is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The config editor's session verbs are verb first: `show sessions`" | agrees | Session verbs are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The allow and deny source lists of a service are" | agrees | Service source lists reject `dynamic` groups and keep socket-level checking. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "WireGuard, whose socket the kernel holds, offers the same allow" | agrees | WireGuard source lists keep their existing enforcement path and reject `dynamic` groups. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Keep existing plugin failure handling" | agrees | Group validation changes neither plugin selection nor startup failure outcomes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Each plugin registers its own implied entry" | agrees | Superseded on 2026-12-14. No additional implied plugin registration is added. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | VPP backend refuses `dynamic` groups and `add-to-group` at verify/commit. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "by one verdict that is the same at each" | agrees | Validation checks agree at `ze config validate`, commit, reload, and start. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The VPP firewall verifier refuses `dynamic` / `add-to-group`; no YANG backend annotation is added. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Every data-plane selector names the plane it programs" | agrees | No new data-plane selector is added. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP export step changes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No change to export policy compilation. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "are BGP engine steps compiled into" | agrees | No change to automatic BGP filters. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "use standard last-write-wins folding" | agrees | No next-hop assignment changes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Explicit next-hop addresses in" | agrees | No change to next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No change to forwarded routes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Every automatic filter-chain member Ze inserts" | agrees | No new export step. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Ze always starts. The configuration of one service never makes" | agrees | Firewall is an essential service; invalid rules fail startup rather than being omitted. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "is superseded for the start: ze starts, that feature stays off" | agrees | No optional service acquires a kernel-only configuration. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | Invalid firewall `dynamic` rules fail startup; no rule is pruned. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "ze keeps only the management plane running" | agrees | Superseded on 2026-12-14. Existing startup refusals remain in force. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "reaches the peers without the reactor lock" | agrees | No change to BGP peer iteration. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP peer definition is changed. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP retry behavior changes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "This was chosen over comma text such as the port leaves use" | agrees | Group references remain members of the shared leaf-list. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS changes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "may name them with no definition" | agrees | Firewall registers its `dynamic` source via the generic registry; no source-specific lookup is added to the config engine. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A BGP prefix-list entry may name an address group" | agrees | BGP prefix-lists do not declare packet-set capability and reject `dynamic` groups. |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | `internal/component/firewall` | "Replace `firewall domain-group` with an address group" | agrees | `dynamic` lives under `policy address-group`; no table-local set definition is introduced. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "The pipe wins: a command path names the subject and stops" | agrees | Dynamic set occupancy and elements extend the existing `show firewall group` and `show firewall ruleset` payloads without new command paths. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Every pipe operation has a generic implementation that works on any answer" | agrees | Extended `show firewall group` / `ruleset` fields remain standard structured records usable by every pipe verb. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "reserve storage for its restart marker before it is needed" | agrees | No restart-marker storage changes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Dynamic set metadata (`size`, `timeout`, `count`) sits as scalar keys beside the nested `elements` list. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "continues to confine" | agrees | No confinement changes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "are declarative through configuration editing and" | agrees | Dynamic group definitions are declarative in config; learned entries are runtime kernel state. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "they change the machine's state directly, in place of the Unix commands" | agrees | No imperative mutation command is added here. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Each operational subject owns one rich, logically nested data tree" | agrees | Dynamic set readback extends the existing `firewall group` and `firewall ruleset` data trees. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "are standard pipe commands across subjects" | agrees | No custom pipe verbs are added. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "fits the terminal horizontally" | agrees | Table output for dynamic set elements stays within terminal width conventions. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Identity-keyed maps no longer exist" | agrees | Set lists and element lists use slice records, not identity-keyed maps. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Carry both fields with distinct meanings on all five commands" | agrees | Existing command fields are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Uniform route payload shape and pipe lookup" | agrees | Route payloads are unaffected. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "declares one default selector" | agrees | Existing `show firewall` selectors are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "names a view that command registers" | agrees | No undeclared view names are introduced. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "is refused by the dispatcher with a problem, a why and a fix" | agrees | Dispatcher refusal behavior is unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "the type of the key's value, and has its default key" | agrees | Existing command key metadata is unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "is a registered BGP address-family name only" | agrees | BGP family command keys are unaffected. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | Uses canonical `policy address-group` and `add-to-group` spellings only. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "A command may not register a view" | agrees | No conflicting view registration is added. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "A configured object whose name is the word of a child command" | agrees | Config command disambiguation is unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is an IP form and only an IP form" | agrees | Learned host keys and show element addresses are IP forms. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is pre-processing: it narrows the command's own data" | agrees | Pre-processing behavior is unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Every engine operation names the message it carries or" | agrees | Dynamic address-group runs in-process inside the firewall component and kernel backend; no new IPC message is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No change to engine-to-plugin event delivery. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "a plugin that only an optional dependency edge loads" | agrees | No optional dependency edge change. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No bus-filter profile change. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "On the Linux test server, a full dynamic set stops evaluation of the rule that tries to add a new key. A drop in that rule is skipped. A separate drop rule after the insertion in a dedicated chain still runs. Adding an existing key does not renew its timeout." | agrees | Rules out plain `add` and same-rule verdicts: AC-3 and AC-8 use `NFT_DYNSET_OP_UPDATE` in a separate rule ahead of the verdict rule in the action helper chain. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "Ze's nftables backend submits the desired table changes in one netlink batch. nftables commits that batch as one ruleset change." | agrees | In-place chain/rule updates and set lifecycle changes commit in one atomic netlink batch so batch rejection preserves prior tables and learned entries. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "At each apply the nftables backend deletes every Ze table it is about to program that the kernel already holds, and adds it again in the same batch with its sets and their elements, so every named set is programmed whole from the configuration at every firewall apply." | agrees | Accurately describes the current whole-table backend behavior that Decision 15 (AC-13) updates to in-place chain/rule/non-dynamic-set updates inside one atomic batch in `backend_linux.go` (`Apply`) and `restore_linux.go` (`PrepareTableRestore`/`stageNftRestoreBatch`) whenever a table holds surviving dynamic sets (that Facts row will be updated when Phase 4 lands). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "`flags-dynamic` and `flags-constant` are lowered to the kernel set's dynamic and constant flags and change nothing else in Ze: no rule the firewall lowers adds or updates a set element from the packet path, so the elements of a dynamic set come only from the configuration, and Ze never changes a constant set's elements after creation because it adds the whole table again at each apply." | agrees | Retains existing flag lowering, adds `Set.Size` and `Set.Timeout` lowering, and adds `expr.Dynset` with `unix.NFT_DYNSET_OP_UPDATE`. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "Because each apply adds a set's elements again, a configured element timeout counts from the last firewall apply rather than from the commit that wrote it, and an element the kernel expired is programmed again at the next apply." | agrees | Packet-learned dynamic sets have no configured elements to reinstall; in-place reload preserves their kernel-managed remaining timeouts. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "Negated set lookup (`NFT_LOOKUP_F_INV`) in Linux `nf_tables` matches every packet when the referenced set is empty, and `nf_tables` exposes no packet-path expression to check `set->nelems > 0` atomically." | agrees | Grounds Decision 13 / AC-12: refuse `invert yes` on `dynamic` groups at every validation door. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "Every `nf_tables` set belongs strictly to one table (`Set.Table`) and cannot be referenced by rules in another kernel table." | agrees | Grounds Decision 14 / AC-14: restrict each `dynamic` group to at most one firewall table while preserving Ze's 1:1 table model. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "The vendored `google/nftables` client exposes `Set.Size`, `Set.Timeout`, `SetElement.Expires`, `Conn.FlushChain`, and `expr.Dynset` with `unix.NFT_DYNSET_OP_UPDATE` (there is no `expr.DynsetOpUpdate` constant)." | agrees | Lowering uses `unix.NFT_DYNSET_OP_UPDATE`, `nftables.Set.Size`/`Timeout`, `Conn.FlushChain`, and `SetElement.Expires` directly from the vendored packages. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "In Linux `nf_tables`, a set's maximum size (`set->size`) and key type are immutable after set creation; per-rule `expr.Dynset.Timeout` carries the timeout applied to future insertions and refreshes without deleting the set." | agrees | Grounds Decision 15 / AC-13: recreate and flush only on `size` or `family` change; carry `timeout` edits on `expr.Dynset.Timeout` while preserving live entries (verified by `TestDynamicRebuild`). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "Linux `nf_tables` enforces a maximum chain jump stack depth of 16 (`NFT_JUMP_STACK_SIZE = 16`) and rejects deeper nested jumps with `EMLINK`." | agrees | Validation bounds worst-case jump depth (including generated `_ze_dyn_` helper chains) to `1..16` before apply. |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config/yang` | "completes its value from that declaration" | agrees | Dynamic address-group names and `show firewall` pipe keys continue to complete from their declared registries. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config/yang` | "Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing priority order." | agrees | Firewall dynamic groups do not alter interface, SSH, or routing startup order. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config/yang` | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | Routing protocol startup ordering is unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config/yang` | "Start configured SSH without waiting for VPP firewall programming. Enforce service access rules from the first connection." | agrees | SSH startup and service access rules are unchanged; VPP refuses `dynamic` groups at verify. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config/yang` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | Routing protocol start staggering is unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config/yang` | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | Firewall remains in its existing apply tier ahead of routing protocols; in-place reload does not alter global apply order. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config/yang` | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | BGP apply ordering is unaffected. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "The short form at the edge of the tree is a screen display only" | agrees | `policy address-group <name> { dynamic { ... } }` prints and saves by the standard YANG screen/file rules. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "A list the printer groups into one multi-entry block" | agrees | Grouped list printing is unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "A validation hint whose line is the line that opens a context" | agrees | Context validation hint placement is unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | `address-group` remains a standard keyed list; deactivated groups keep unique names. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "refuses a config name the folder's store holds as a stored config" | agrees | `ze config edit -f` behavior is unchanged. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config/yang` | "starts each declared external program in query mode, never its run loop" | agrees | Offline `ze config validate` checks all `dynamic` group rules without running daemon loops. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "it keeps the line intact and places an inline" | agrees | `| implied` inline comment formatting is unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "Everything on the bus is a participant named by its configuration path" | agrees | Dynamic groups run in-process in the firewall and add no new bus participant. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "replaces the destinations its messages have by registration" | agrees | Bus `send > to` rules are unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "limits who may address a participant" | agrees | Bus `receive > from` rules are unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "A send and a receive allow-list of message names" | agrees | Bus allow-lists are unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "compile into one filter per participant" | agrees | Bus participant filters are unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "The bus does not arbitrate between participants" | agrees | Bus non-arbitration is unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "One display shows every registered default beside what the operator wrote" | agrees | Bus default display is unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI transport rules are unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Route distribution is unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "goes to a destination peer on the direct rail" | agrees | Direct-rail ADD-PATH forwarding is unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "The dissemination role graph is compiled once per input generation" | agrees | Dissemination role graph compilation is unaffected. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration)" | agrees | API config session delta and conflict handling are unaffected. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Different subject; `show firewall group` and `show firewall ruleset` are unaffected. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Different subject; BGP peer row answers are unaffected. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Different subject; BGP summary and peer view splits are unaffected. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | Different subject; `show bgp \| summary` state-cell formatting is unaffected. |
| `standards/rfc/short/rfc4787.md` | Compliance Checklist | `internal/plugins/firewall/nft` | "[RFC4787-4.3-2] [MUST] REQ-6: The NAT mapping Refresh Direction MUST have a "NAT Outbound refresh behavior" of "True"." | agrees | `add-to-group` is refused on NAT actions and non-filter chains, so UDP NAT conntrack refresh behavior in `lowerMasquerade`/`lowerSNAT`/`lowerDNAT` is unaffected. |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | `internal/component/config/yang` | "[RFC7950-8.1-3] [MUST] All leaf data values MUST match the type constraints for the leaf, including those defined in the type's "range", "length", and "pattern" properties. (§8.1)" | agrees | `dynamic` `timeout` (`1..86400`), `size` (`1..65536`), `family`, and `add-to-group` group references enforce all YANG type and reference constraints at every validation door. |

## Data Flow

1. **Resolution & validation (identical at `ze config validate`, commit, reload, and start):**
   - Resolve `@recent` from the delivered `policy` section via
     `internal/core/policygroup` and the `ze:reference` capability walk in
     `internal/component/config/yang` and `internal/component/policy`.
   - Enforce Decision 13: refuse `invert yes` on any `dynamic` address group
     with an `opererr` naming the group, explaining Linux `NFT_LOOKUP_F_INV`
     empty-set match-all behavior, and giving the fix (remove `invert yes` or
     use a non-dynamic source).
   - Enforce Decision 14: verify across all firewall tables in the candidate
     config that each `dynamic` group is referenced by **at most one** firewall
     table. If two tables reference the same `dynamic` group (for reading or
     writing), refuse before apply with the group name, conflicting table names,
     Linux table-scoped set limit, and fix to put the sharing chains in one
     `inet` table.
   - Verify that every referenced `dynamic` group has at least one `add-to-group`
     writer term in its table; a chain in that table may read the group without
     inserting.
   - Verify `add-to-group` target validity (named `policy address-group`,
     `dynamic` source only, family compatible with the table/rule family, valid
     `field` selector `source` or `destination`).
   - Verify allowed companion actions in the same `then` block:
     * **Allowed:** terminal verdicts `accept`, `drop`, `reject`; non-terminal
       modifiers `log`, `mark-set`, `connmark-set`, `dscp-set`, `counter`; and
       fall-through (no terminal verdict — action helper chain returns to
       continue evaluating the next term).
     * **Refused (with exact fix):** `limit-rate` (AC-11 — fix: move the rate
       decision to a preceding chain so packets failing the rate limit are never
       learned), `return` (helper `goto` would change return target — fix: split
       into a separate term), `jump`, `goto`, and NAT actions (`snat`, `dnat`,
       `masquerade`, `redirect`, `notrack`) or non-filter chains (fix: place
       `add-to-group` in a filter chain).
   - The existing backend verifier (`vpp/verify.go`) rejects `dynamic` sets and
     `add-to-group` on non-kernel planes. The firewall holds boot on invalid
     rules.
   - The container network destination check reports packet-dependent dynamic
     destinations as indeterminate because learned keys change per packet.

2. **Model & kernel set allocation (`firewall.Set` and `lowerSet`):**
   - Extend `firewall.Set` in `internal/component/firewall/model.go` with
     `Size uint32` and set-level `Timeout uint32` (seconds).
   - Allocate one kernel set in the single referring table per `dynamic` group
     before emitting rules, with `SetFlagDynamic | SetFlagTimeout`, host key
     type (`ipv4_addr` or `ipv6_addr`), `Size`, and `Timeout` lowered onto
     `nftables.Set` (`Dynamic: true`, `HasTimeout: true`, `Size`, `Timeout`).
   - Select only the configured packet family in an `inet` table. A
     `destination` selector reads the destination address (`ip daddr` /
     `ip6 daddr`), never the source.
   - For a mixed match leaf such as `[ @recent @standby 10.0.0.0/8 ]`, retain
     the ordinary prefix union (including any stored feeds under remote-group
     limits) alongside every applicable dynamic set handle in the table. A
     placeholder adds no alternative.
   - Per family, jump once from the term to a generated source helper chain.
     Each matching source alternative uses `goto` to the destination helper
     chain; each matching destination alternative uses `goto` to the common
     action helper chain. An absent side transfers unconditionally; a present
     side with no match returns to the next term. Using `goto` ensures
     overlapping alternatives cannot execute the action twice.
   - **Single-counter rule (no double counting):** Suppress the automatic
     anonymous `expr.Counter` and `Rule.UserData` on synthetic dispatch rules
     and on the synthetic `expr.Dynset` insertion rule in the action helper
     chain. Attach `expr.Counter` and `Rule.UserData` (the operator's term name)
     **once** on the final action rule in the common action helper chain so each
     matched packet increments the operator term's counter exactly once and
     readback reports one counter per term.
   - Generate collision-checked helper chain names using a reserved internal
     prefix (`_ze_dyn_`, disallowed for operator chain names) per term and
     family inside the same netlink batch, and validate that generated chains
     stay within the kernel jump-depth budget (`1..16`, `NFT_JUMP_STACK_SIZE`)
     before publication.

3. **Packet-path insertion (`lowerAction` -> `expr.Dynset`):**
   - In the common action helper chain (jumped to directly when a term has no
     live match alternatives), emit a first rule containing only the family
     payload load (`ip saddr`/`ip daddr` or `ip6 saddr`/`ip6 daddr`) and
     `expr.Dynset` with `Operation: unix.NFT_DYNSET_OP_UPDATE`, the target set
     name/ID, and the configured `Timeout`.
   - Emit a second rule in the common action helper chain carrying the single
     term `expr.Counter`, `Rule.UserData`, original non-terminal modifiers
     (`log`, `mark-set`, `connmark-set`, `dscp-set`), and terminal verdict
     (`accept`, `drop`, `reject`, or fall-through return).
   - Separating `expr.Dynset` from the verdict rule guarantees that full-set
     saturation (where nftables aborts the insertion rule) never skips `drop`,
     `reject`, `accept`, or counter accounting, and avoids re-evaluating
     stateful match predicates.

4. **In-place atomic reload & restore, drift audit alignment, and operational visibility:**
   - **In-place reload & filter-input restore (Decision 15):** When `Apply` in
     `internal/plugins/firewall/nft/backend_linux.go` OR
     `PrepareTableRestore`/`buildNftRestoreBatch`/`stageNftRestoreBatch` in
     `internal/plugins/firewall/nft/restore_linux.go` updates an existing table
     that holds one or more surviving `dynamic` sets (same name, `family`, and
     `size`), do **not** emit `conn.DelTable(table)`. Instead, in one atomic
     netlink batch: call `Conn.FlushChain` on surviving chains to remove old
     rules before deleting unreferenced helper chains or non-dynamic sets, add
     new chains, replace non-dynamic sets, create newly added dynamic sets,
     recreate a dynamic set **only** when its `size` or `family` changed
     (carrying `timeout` edits on `expr.Dynset.Timeout` without flushing live
     elements), emit the updated rules, and delete removed chains and removed
     dynamic sets.
   - A pre-apply refusal or confirmed netlink batch rejection leaves the
     previous rules and all live learned entries untouched. On post-apply
     compensation/rollback (`restore_linux.go`), restore the prior rules in
     place over retained dynamic state. After an ambiguous netlink receive
     overflow, reconcile via readback without ever flushing a dynamic set.
   - **Drift audit alignment (`audit.go`, `drift.go`, `readback_linux.go`):**
     `AuditTables` (`internal/component/firewall/audit.go`) and
     `checkFirewallDrift` (`internal/component/firewall/drift.go`) compare
     `LastApplied()` against `Backend.ListTables()` by table presence,
     `len(at.Chains) != len(dt.Chains)`, and `len(ac.Terms) != len(dc.Terms)`
     (they do not diff set elements). To prevent synthetic helper chains and
     rules from triggering false drift, `readback_linux.go` (`readTables`)
     filters out synthetic `_ze_dyn_` helper chains when building the returned
     operator `Table` view and keeps each operator chain's term count aligned
     with `LastApplied()` (each operator term emits one jump rule in its
     operator chain), while runtime-learned kernel elements in `SetFlagDynamic`
     sets remain ignored by drift checks.
   - **Operational visibility (`cmd_show.go` + `readback_linux.go`):** Extend
     `internal/plugins/firewall/nft/readback_linux.go` (`fillSets`) to populate
     `Set.Size`, `Set.Timeout`, and per-element remaining `Expires` from
     netlink readback. Because `handleShowFirewallGroup` and
     `handleShowFirewallRuleset` (`internal/plugins/firewall/nft/cmd_show.go`)
     currently read from `firewall.LastApplied()` (which never contains
     packet-learned kernel elements), extend both handlers to query live kernel
     set elements via `readback_linux.go` for any set carrying `SetFlagDynamic`,
     surfacing `size`, `timeout`, live occupancy `count`, and `elements` (each
     with address and remaining `expires`) across CLI, SSH, REST, gRPC, MCP,
     and Web.

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `pkg/`, `cmd/`, `test/`, and `docs/` for `add-to-group`, `flags-dynamic`, `lowerAction`, `AuditTables`, `checkFirewallDrift`, `PrepareTableRestore`, and `fillSets`. Positive controls: `internal/plugins/firewall/nft/lower_linux.go` (`lowerAction`, `lowerSet`), `internal/plugins/firewall/nft/restore_linux.go` (`PrepareTableRestore`), `internal/component/firewall/audit.go` (`AuditTables`), `internal/component/firewall/drift.go` (`checkFirewallDrift`), and `internal/plugins/firewall/nft/cmd_show.go` (`handleShowFirewallRuleset`, `handleShowFirewallGroup`). The new fields have no existing carriers.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|---|---|---|---|---|
| `policy address-group dynamic` and `add-to-group` | writer | operator config, CLI/API clients, `test/firewall/firewall-dynamic-group.ci`, `test/parse/firewall-dynamic-group.ci` | AC-1 through AC-14 | New optional YANG `presence` container under `policy address-group` (augmented by firewall) and firewall `then`; existing static groups and verdicts preserved. |
| `policy address-group dynamic` and `add-to-group` | reader | `internal/core/policygroup`, `internal/component/config/yang`, `internal/component/policy`, `internal/component/firewall/config.go` (`parseThenBlock`), `validate.go` (`validateAction`) | AC-1 through AC-14 | Validates exclusivity, Decision 13 invert refusal, Decision 14 single-table limit, bounds, family, jump depth, and allowed companion actions identically at every door. |
| Kernel dynamic set & `expr.Dynset` | writer | `internal/plugins/firewall/nft/lower_linux.go` (`lowerSet`, `lowerAction`), `backend_linux.go` (`Apply`), `restore_linux.go` (`PrepareTableRestore`, `stageNftRestoreBatch`) | AC-1, AC-3, AC-8, AC-13 | Lowers `Size`, `Timeout`, `Dynamic`, `HasTimeout`, and `unix.NFT_DYNSET_OP_UPDATE`; updates chains/rules in place via `Conn.FlushChain` in both `Apply` and restore batches to preserve surviving dynamic sets. |
| Kernel dynamic set & `expr.Dynset` | reader | Linux `nf_tables`, `internal/plugins/firewall/nft/readback_linux.go` (`readTables`, `fillSets`), `cmd_show.go` (`handleShowFirewallGroup`, `handleShowFirewallRuleset`), `internal/component/firewall/audit.go` (`AuditTables`), `drift.go` (`checkFirewallDrift`) | AC-1, AC-3, AC-8, AC-13, AC-15 | Filters `_ze_dyn_` helper chains in readback so `AuditTables`/`checkFirewallDrift` chain and term counts stay clean; `cmd_show.go` queries live kernel readback for `SetFlagDynamic` sets to expose `size`, `timeout`, occupancy `count`, and remaining `expires`. |

## Risks & Assumptions

### Assumptions

| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|---|---|---|---|---|---|
| A-1 | Vendored `google/nftables` and `golang.org/x/sys/unix` expose `expr.Dynset` with `unix.NFT_DYNSET_OP_UPDATE`, `Set.Size`, `Set.Timeout`, `SetElement.Expires`, and `Conn.FlushChain` | Verified in `vendor/github.com/google/nftables/set.go`, `chain.go`, `expr/dynset.go`, and `vendor/golang.org/x/sys/unix/ztypes_linux.go` (recorded in `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` Facts) | Would require raw netlink attribute encoding | Source read complete | validated (source read) |
| A-2 | Linux `nf_tables` supports `Conn.FlushChain` and replacing chains/rules inside an existing table in one netlink batch without disturbing an unchanged dynamic set | Netlink batch atomicity verified in `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Need fallback chain-swap strategy (create replacement chains, rebind base chains, delete old chains) in one batch | Linux kernel fixture test `TestDynamicRebuild` (AC-13) | validated (`TestDynamicRebuild` passed in isolated Linux netns and `test/firewall/firewall-dynamic-group.ci` passed in QEMU Linux 7.3.0-ze) |
| A-3 | Updating per-rule `expr.Dynset.Timeout` on writer rules applies the new timeout to subsequent insertions and refreshes while preserving live entries (and settles whether `nf_tables_newset` mutates set-level timeout in place) | `vendor/github.com/google/nftables/expr/dynset.go` (`NFTA_DYNSET_TIMEOUT`) | Set per-rule `expr.Dynset.Timeout` unconditionally and leave set-level default timeout unchanged if kernel rejects set-level mutation | Linux kernel fixture test `TestDynamicRebuild` (AC-13) | validated (`TestDynamicRebuild` proved `expr.Dynset.Timeout` updates timeout for future insertions/refreshes without flushing live entries) |

### Risks

| ID | Risk | Early signal | Mitigation / fallback |
|---|---|---|---|
| R-1 | Full dynamic set aborts the rule containing `expr.Dynset`, skipping a terminal `drop` in the same rule | `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` capacity experiment | Always emit `expr.Dynset` in a dedicated rule ahead of the separate counter/modifier/verdict rule in the common action helper chain (AC-8). |
| R-2 | Automatic per-rule `expr.Counter` / `UserData` on synthetic dispatch and insertion helper rules double-counts matched packets or emits phantom counters | Readback shows 2x packet count or unnamed counter entries | Explicitly suppress automatic `expr.Counter` and `UserData` on all synthetic `_ze_dyn_` helper dispatch and insertion rules, attaching them once on the final action rule (AC-8, AC-10). |
| R-3 | In-place chain flush/replace fails mid-batch if a deleted set or helper chain is still referenced by an old rule before the flush takes effect | Netlink `EBUSY` on batch commit | Order batch operations strictly: `Conn.FlushChain` on existing chains first, then add new/recreated sets, then add new chains/rules, then delete unreferenced `_ze_dyn_` helper chains and removed sets. |
| R-4 | Synthetic `_ze_dyn_` helper chains or split rules inflate kernel chain or term counts and cause `AuditTables` (`len(at.Chains)`) or `checkFirewallDrift` (`len(ac.Terms)`) to report false drift | `AuditTables` or `checkFirewallDrift` reports chain/term count mismatch on a table with dynamic groups | Filter synthetic `_ze_dyn_` helper chains out of the operator table view in `readback_linux.go` (`readTables`) and keep each operator chain to one jump rule per operator term (AC-15). |
| R-5 | Jump-depth limit (`1..16`, `NFT_JUMP_STACK_SIZE`) exceeded when a rule with mixed dynamic groups is nested inside deep user jump chains | Kernel rejects batch with `EMLINK` | Compute worst-case jump depth during validation (accounting for source/dest/action `_ze_dyn_` helper chains) and refuse with a clear error before apply. |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|---|---|---|---|
| Matching packet on a term naming `add-to-group { group @recent; field source; }` | → | `parseThenBlock`, `validateAction`, `lowerSet`, `lowerAction` (`expr.Dynset`), in-place `Apply` | `test/firewall/firewall-dynamic-group.ci` |
| `show firewall group` / `show firewall ruleset` after packet learning | → | `readback_linux.go` (`fillSets`), `cmd_show.go` | `test/firewall/firewall-dynamic-group.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|---|---|---|---|
| AC-1 | Source insertion on a matching packet | The packet source appears in the table's dynamic kernel set and the configured verdict (`accept`, `drop`, `reject`, or fall-through) is observed. | A packet missing the match keeps its ordinary verdict and is not inserted. |
| AC-2 | Later packet from that source | Another chain or later term in the same table matching `@recent` applies its verdict. | Other senders keep their treatment. |
| AC-3 | Timeout 60 seconds in one `inet` table. Writer chain A inserts at 0, writer chain C refreshes at 50, read-only chain B matches at 90. | All chains in the table match at 60 and 109. At 110 the address expires everywhere and the fallback verdict applies. | A second address inserted only at 0 expires at 60. Read-only matches in B never extend either deadline. |
| AC-4 | Unknown target `@missing` | Validation, commit, reload, and start refuse with an `opererr` naming the missing group and suggesting defining it under `policy`. | Valid references in running rules stay active. |
| AC-5 | Literal, `cidr`, `cidr [ none ]`, placeholder, `dns`, `url`, or `country` target | Validation, commit, reload, and start identify the target and suggest a `dynamic` address group. | Static and stored matches still work. |
| AC-6 | IPv4-only action/table targeting an IPv6 dynamic group (or vice versa) | Verification names both families and suggests a matching definition. | Compatible family rules remain usable. |
| AC-7 | `field destination` selector | Only the packet destination address appears in the dynamic set and matches later packets. | The source address is unaffected because it was not selected. |
| AC-8 | Full set (`size` reached) or duplicate key, with both `accept` and `drop` verdicts | Term packet counter increments **exactly once** per matched packet, actual verdict matches the configured action even when the set is full, and a duplicate key refreshes its timeout in place without consuming a slot. A new key cannot displace an existing entry. | Other live entries keep their deadlines. |
| AC-9 | Single `inet` table with writer chain A, read-only match chain B, and writer chain C. Exercise learning, duplicate refresh, expiry, in-place reload, and rejected reload. | A packet learned in A immediately matches in B without a local insertion rule in B. A duplicate in C refreshes one shared slot. A new address in C matches in A and B. Expiry and reload outcomes agree across all chains. A pre-apply refusal or confirmed batch rejection preserves all learned entries. | Unrelated dynamic groups retain their own membership. |
| AC-10 | Overlapping literals, placeholders, stored feeds, and multiple dynamic groups on both source and destination sides | Either alternative per side suffices; both sides must match. Operator term counter increments **once** and modifiers/verdict execute **once** (no helper-chain double counting). A miss continues to the next term. | Verify both IPv4 and IPv6 and a source-only hit. |
| AC-11 | `add-to-group` combined with `limit-rate`, `return`, `jump`, `goto`, or NAT actions / non-filter chains | Refused at every door before apply with the exact fix (preceding chain for `limit-rate`; split term for `return`/`jump`/`goto`; filter chain for NAT). | `limit-rate` on read-only matches without insertion still runs once; `accept`, `drop`, `reject`, `log`, `mark-set`, `connmark-set`, `dscp-set`, `counter`, and fall-through work alongside `add-to-group`. |
| AC-12 | `invert yes` on a `dynamic` address group (alone or beside a literal) | Refused at `ze config validate`, commit, reload, and start with an `opererr` naming the group, explaining Linux `NFT_LOOKUP_F_INV` empty-set match-all behavior, and giving the fix (remove `invert yes` or use a non-dynamic source). | `invert yes` on `cidr`, `dns`, `url`, and `country` groups continues to work. |
| AC-13 | Learn key 1 at second 0 with `timeout 60`. At second 20 commit an unrelated rule change, refresh a stored feed, and edit `timeout` to 90 while racing a second key insertion; then change `size` or `family`. | Unrelated reload and stored-feed refresh preserve key 1 with its original remaining deadline (~40s left) and retain racing insertions. `timeout` edit keeps key 1's remaining deadline and applies 90s to new insertions/refreshes. Changing `size` or `family` recreates and flushes that dynamic set cleanly in one atomic batch. Rollback restores prior rules over retained dynamic state; ambiguous netlink overflow triggers readback without flushing. | A group deleted and later recreated starts empty. |
| AC-14 | Same `dynamic` address group referenced (for match or insertion) by two distinct firewall tables | Refused at `ze config validate`, commit, reload, and start with an `opererr` naming the group, both conflicting tables, the Linux table-scoped set limit, and the fix to put the sharing chains in one `inet` table. | Two tables may each reference their own distinct `dynamic` groups. |
| AC-15 | Dynamic group with synthetic `_ze_dyn_` helper chains and learned entries during `AuditTables` / `checkFirewallDrift` and `show firewall group` / `show firewall ruleset` | `AuditTables` and `checkFirewallDrift` report zero drift (synthetic `_ze_dyn_` helper chains are filtered in `readback_linux.go` so chain and term counts match `LastApplied()`, and learned elements never trigger drift). `show firewall group` and `show firewall ruleset` query live kernel readback for `SetFlagDynamic` sets and display `size`, `timeout`, current occupancy `count`, and learned `elements` with remaining `expires`. | Non-dynamic sets continue to read from `LastApplied()` and existing structural drift checks remain unchanged. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|---|---|---|
| 1 | Defines `policy address-group scanners { dynamic { family ipv4; timeout 60; size 4096; } }`, adds a learning term in chain `detect` and a drop term in chain `filter` of one `inet` table | `policy address-group` → `parseThenBlock` → `lowerSet` + `expr.Dynset` (`NFT_DYNSET_OP_UPDATE`) → kernel set → `@scanners` match in read-only chain | `test/firewall/firewall-dynamic-group.ci` |
| 2 | Edits an unrelated firewall rule while offenders are active in `@scanners`, then inspects `show firewall group` | `Apply` in-place netlink batch preserves dynamic set & remaining deadlines → `readback_linux.go` / `cmd_show.go` displays `size`, `timeout`, `count`, and remaining `expires` → `AuditTables` reports clean | `test/firewall/firewall-dynamic-group.ci` |
| 3 | Accidentally writes `invert yes` on a `dynamic` group or references `@scanners` from two separate firewall tables | `policygroup` + firewall validator refuses at `ze config validate` and commit with exact problem, Linux `nf_tables` reason, and fix | `test/parse/firewall-dynamic-group.ci` |

## TDD Test Plan

### Unit Tests

| Test | File | Validates | Status |
|---|---|---|---|
| `TestDynamicGroupValidation` | `internal/component/firewall/validate_test.go` | AC-4, AC-5, AC-6, AC-11: unknown/non-dynamic/family-mismatch targets, missing writer in table, refused companion actions (`limit-rate`, `return`, `jump`, `goto`, NAT/non-filter), allowed companion actions (`accept`, `drop`, `reject`, `log`, `mark-set`, `connmark-set`, `dscp-set`, `counter`, fall-through), and numeric bounds (`timeout` 0/1/86400/86401, `size` 0/1/65536/65537). | |
| `TestDynamicInvertRefused` | `internal/core/policygroup/resolve_test.go` and `internal/component/firewall/validate_test.go` | AC-12 (Decision 13): `invert yes` on a `dynamic` group is refused with `opererr` naming the group, Linux `NFT_LOOKUP_F_INV` limit, and fix at validate, commit, reload, and start; `invert yes` on `cidr`/`dns`/`url`/`country` remains valid. | |
| `TestDynamicSingleTableEnforced` | `internal/component/firewall/validate_test.go` | AC-14 (Decision 14): referencing the same `dynamic` group from two firewall tables (match+match, match+write, write+write) is refused with the group, tables, and single-`inet`-table fix; multiple chains in one table succeed. | |
| `TestLowerActionDynset` | `internal/plugins/firewall/nft/lower_linux_test.go` | AC-1, AC-7: `lowerSet` wires `Size`, `Timeout`, `Dynamic`, `HasTimeout`; `lowerAction` emits `expr.Dynset` with `NFT_DYNSET_OP_UPDATE`, saddr/daddr payload offsets, family guards, and separated verdict rule. | |
| `TestDynamicHelperChainSingleCounter` | `internal/plugins/firewall/nft/lower_linux_test.go` | AC-8, AC-10: synthetic dispatch and `expr.Dynset` insertion rules carry no automatic `expr.Counter` or `Rule.UserData`; the final action rule carries exactly one `expr.Counter` and `Rule.UserData`. | |
| `TestDynamicMixedMatches` | `internal/plugins/firewall/nft/lower_linux_test.go` | AC-10: overlapping literals, placeholders, stored feeds, and multiple dynamic groups on source and destination sides lower with `goto` chains and respect jump-depth bounds (`1..16`). | |
| `TestDynamicSlidingExpiry` | `internal/plugins/firewall/nft/dynamic_integration_linux_test.go` | AC-3, AC-8 (Decision 12): writer A inserts at 0, writer C refreshes at 50, read-only chain B reads at 90; entry survives past 60, expires at 110; refresh works at full capacity (`size`) without consuming a slot; plain `add` would fail. | |
| `TestDynamicRebuild` | `internal/plugins/firewall/nft/dynamic_integration_linux_test.go` | AC-13 (Decision 15): in-place `Apply` and `PrepareTableRestore` / rollback preserve learned entries and remaining deadlines across unrelated rule edits, stored-feed refreshes, racing insertions, rejected batches, and rollbacks; `timeout` edit preserves live deadlines via `expr.Dynset.Timeout`; `size` or `family` edit recreates and flushes cleanly. | |
| `TestDynamicAuditSyntheticHelperChainsClean` | `internal/component/firewall/audit_test.go` and `internal/plugins/firewall/nft/readback_linux_test.go` | AC-15: synthetic `_ze_dyn_` helper chains are filtered in `readback_linux.go` so `AuditTables` (`len(at.Chains)`) and `checkFirewallDrift` (`len(ac.Terms)`) report zero drift while real missing tables/chains/terms still trigger drift. | |
| `TestShowFirewallGroupDynamicReadback` | `internal/plugins/firewall/nft/cmd_show_test.go` and `readback_linux_test.go` | AC-15: `fillSets` decodes `Size`, `Timeout`, and `Expires`; `handleShowFirewallGroup` and `handleShowFirewallRuleset` query live kernel readback for `SetFlagDynamic` sets and expose `size`, `timeout`, occupancy `count`, and learned elements with remaining `expires`. | |

### Boundary Tests

| Field | Range | Last Valid | Invalid Below | Invalid Above |
|---|---|---|---|---|
| `dynamic timeout` (seconds) | `1..86400` | `1` and `86400` | `0` refused | `86401` refused |
| `dynamic size` (entries) | `1..65536` | `1` and `65536` | `0` refused | `65537` refused |
| Generated helper chain jump depth | `1..16` | `16` accepted | — | `17` refused at verify before apply |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|---|---|---|---|
| `firewall-dynamic-group` | `test/firewall/firewall-dynamic-group.ci` | AC-1..AC-3, AC-7..AC-10, AC-13, AC-15: multi-chain learning in one `inet` table, source and destination selectors, sliding expiry, full-set verdict & single-counter check, in-place reload retention, drift-clean audit, and `show firewall group` readback. | |
| `firewall-dynamic-group` (parse/refusal) | `test/parse/firewall-dynamic-group.ci` | AC-4..AC-6, AC-11, AC-12, AC-14: offline `ze config validate` and refused commit checks for unknown target, non-dynamic target, family mismatch, `limit-rate`/`return`/NAT companions, `invert yes` on `dynamic`, and two-table sharing refusal. | |

## Subsystems changed
- `internal/core/policygroup` - typed live packet-set descriptors, capability check, and Decision 13 `invert yes` refusal on `dynamic` groups.
- `internal/component/config/yang` - packet-set and target-only reference capability enforcement in the `ze:reference` walk.
- `internal/component/policy` - dynamic source capability integration and validation under `policy address-group`.
- `internal/component/firewall` - `dynamic` YANG augment, `Set.Size`/`Set.Timeout` model fields, `add-to-group` parsing and validation (Decisions 13 & 14, companion actions), drift-audit exclusion for dynamic elements, and transient destination explanation.
- `internal/plugins/firewall/nft` - `lowerSet` `Size`/`Timeout`, `expr.Dynset` (`NFT_DYNSET_OP_UPDATE`), helper-chain single-counter lowering, in-place atomic reload preserving dynamic sets (Decision 15), and `show firewall group`/`ruleset` dynamic readback.
- `test/firewall` - Linux packet, sliding-expiry, reload-preservation, and operational readback proofs.

## Integration Checklist

| Integration Point | Needed? | File |
|---|---|---|
| YANG schema (`dynamic` augment + `add-to-group` action) | [ ] yes | `internal/component/firewall/yang/ze-firewall-conf.yang` |
| Source & capability registration | [ ] yes | `internal/core/policygroup`, `internal/component/config/yang`, `internal/component/policy`, `internal/component/firewall` |
| Kernel lowering, in-place reload, restore, readback, and show output | [ ] yes | `internal/plugins/firewall/nft/lower_linux.go`, `backend_linux.go`, `restore_linux.go`, `readback_linux.go`, `cmd_show.go` |
| Drift audit helper-chain alignment | [ ] yes | `internal/plugins/firewall/nft/readback_linux.go`, `internal/component/firewall/audit.go`, `drift.go`, `restore.go` |
| VPP backend verifier check | [ ] verify existing | `internal/plugins/firewall/vpp/verify.go` (confirm `dynamic` sets and `add-to-group` are rejected cleanly) |
| Functional & parse tests | [ ] yes | `test/firewall/firewall-dynamic-group.ci`, `test/parse/firewall-dynamic-group.ci` |

## Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|---|---|---|
| 1 | New user-facing firewall feature & config syntax? | [ ] yes | `docs/guide/firewall.md`, `docs/guide/configuration.md`, `docs/features.md` |
| 2 | Operational show output changed (`show firewall group` / `ruleset`)? | [ ] yes | `docs/reference/commands.md` (or `docs/guide/firewall.md` show examples) |
| 3 | Architecture / backend reload behavior changed (in-place update preserving dynamic sets)? | [ ] yes | `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/firewall/README.md` |

## Security Review Checklist

| Check | What to look for |
|---|---|
| Resource bounds | `timeout` (`1..86400`) and `size` (`1..65536`) are mandatory; full sets cannot grow unboundedly and cannot evict existing entries on saturation. |
| Fail-closed verdict enforcement | `expr.Dynset` runs in its own rule ahead of the verdict rule so a saturated set can never skip `drop` or `reject` (AC-8). |
| No silent match-all on empty set | `invert yes` on `dynamic` groups is refused at every validation door (Decision 13 / AC-12) so an empty kernel set can never invert into matching all traffic. |
| Input & cross-table validation | Target group existence, `dynamic` source exclusivity, family match, single-table ownership (Decision 14), and jump-depth bounds (`1..16`) are verified before any kernel batch is submitted. |

## Design presentation

### What changes

An operator can ask a firewall filter term to learn a matched packet's source
or destination address into a bounded, timed `policy address-group` (`dynamic`),
share that learned set immediately across every chain in one firewall table,
preserve active entries and remaining timeouts across unrelated firewall
reloads, and inspect live occupancy and remaining expiry via `show firewall group`.

### Before and after

1. Today a configured firewall set does not learn from packets, and every reload
   deletes and re-adds the whole table. With this change, define
   `policy address-group recent { dynamic { family ipv4; timeout 60; size 4096; } }`
   and add `then { add-to-group { group @recent; field source; } accept; }` in
   chain `detect` of an `inet` table.
2. A matching packet adds its source address to the kernel set; a read-only
   chain `filter` in the same table immediately matches `source-address @recent`.
   A second insertion 50 seconds later extends the deadline to second 110, while
   read-only lookups never extend it. An unrelated firewall reload updates
   chains and rules in place so the learned entry keeps its exact remaining
   timeout.
3. Invalid combinations—such as `invert yes` on a `dynamic` group or referencing
   the same `dynamic` group from two separate firewall tables—are refused before
   apply with the exact Linux `nf_tables` reason and operator fix.

### Alternatives set aside

- **Collapsing multiple logical firewall tables into one kernel `inet` table:**
  Set aside in Decision 14; it would break Ze's 1:1 logical-to-kernel table
  ownership model and blast radius. Operators put sharing chains in one `inet`
  table instead.
- **Userspace polling to simulate `invert yes` on `dynamic` sets:** Set aside in
  Decision 13; a poll can race packet-path expiry and transiently match every
  packet when the last key expires.
- **In-place resizing of `size`:** Impossible in Linux `nf_tables` (`set->size`
  is immutable after creation), so Decision 15 explicitly recreates and flushes
  only when `size` or `family` changes while preserving entries on all unrelated
  reloads.

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|---|---|---|
| C-1 | Where learned addresses apply | Shared across tables (collapsing tables) or restricted to one firewall table (all chains in that table share one set) | **Decided 2026-12-14 (Decision 14):** Restrict each `dynamic` group to at most one firewall table, keeping Ze's 1:1 kernel table model; chains sharing a dynamic group sit in one `inet` table (narrowing Decision 11 of 2026-12-13). |
| C-2 | When the timeout starts | First insertion or most recent insertion | **Decided 2026-12-13 (Decision 12):** Most recent successful insertion (`unix.NFT_DYNSET_OP_UPDATE`). Read-only matches do not refresh. |
| C-3 | What a firewall reload does to learned addresses | Clear membership on every reload or preserve unexpired entries with their remaining time | **Decided 2026-12-14 (Decision 15):** Preserve learned entries and remaining timeouts across unrelated reloads via in-place chain and rule updates; recreate and flush a dynamic set only when its own `size` or `family` changes. |
| C-4 | `invert yes` on `dynamic` groups | Attempt userspace empty-set tracking or refuse at commit | **Decided 2026-12-14 (Decision 13):** Refuse `invert yes` on `dynamic` groups at commit/validate/reload/start with the Linux `NFT_LOOKUP_F_INV` limit and fix, keeping `invert yes` on `cidr`, `dns`, `url`, and `country`. |
| F-1 | Unverified kernel fact on `timeout` edits | Rest on the unverified fact until Phase 4 Linux netns proof or run a kernel probe first | Unverified fact cited from `table-ownership-and-shutdown-flush.md`: "In Linux `nf_tables`, a set's maximum size (`set->size`) and key type are immutable after set creation; per-rule `expr.Dynset.Timeout` carries the timeout applied to future insertions and refreshes without deleting the set." Settled by kernel test `TestDynamicRebuild` in an isolated Linux netns (verifying whether `nf_tables_newset` also mutates set-level timeout in place or only per-rule `expr.Dynset.Timeout` carries timeout edits). |
| F-2 | Unverified kernel fact on jump stack depth | Rest on the unverified fact until Phase 3 Linux netns proof or run a kernel probe first | Unverified fact cited from `table-ownership-and-shutdown-flush.md`: "Linux `nf_tables` enforces a maximum chain jump stack depth of 16 (`NFT_JUMP_STACK_SIZE = 16`) and rejects deeper nested jumps with `EMLINK`." Settled by a kernel test in an isolated Linux netns confirming exact jump-depth acceptance at 16 and `EMLINK` refusal at 17 with generated `_ze_dyn_` helper chains. |

## Implementation Steps

1. **Phase 1: Wiring & schema** — add `dynamic` YANG augment and `add-to-group`
   action, `Set.Size`/`Set.Timeout` model fields, packet-set/target-only
   capabilities in `policygroup`/`config/yang`/`policy`, and initial failing
   `test/firewall/firewall-dynamic-group.ci` and `test/parse/firewall-dynamic-group.ci`.
2. **Phase 2: Validation (Decisions 13 & 14)** — enforce `invert yes` refusal on
   `dynamic`, single-table-per-dynamic-group limit, writer-present check, family
   match, numeric bounds (`timeout` `1..86400`, `size` `1..65536`), jump-depth
   bound (`1..16`), and allowed/refused companion actions.
3. **Phase 3: Kernel lowering & single-counter helpers** — wire `Set.Size` and
   `Set.Timeout` in `lowerSet`, lower `add-to-group` to `expr.Dynset`
   (`NFT_DYNSET_OP_UPDATE`) in the dedicated insertion rule ahead of the single
   counter/modifier/verdict rule, suppress automatic counters/`UserData` on
   synthetic helper rules, and lower mixed matches with `goto` chains.
4. **Phase 4: In-place atomic reload & restore (Decision 15), drift alignment & live show readback**
   — update `Apply` in `backend_linux.go` and `PrepareTableRestore`/`stageNftRestoreBatch`
   in `restore_linux.go` to perform atomic in-place chain/rule/non-dynamic-set
   updates via `Conn.FlushChain` while preserving surviving dynamic sets,
   recreating a dynamic set only on `size` or `family` change; filter synthetic
   `_ze_dyn_` helper chains in `readback_linux.go` so `AuditTables` and
   `checkFirewallDrift` stay clean; query live kernel readback in `cmd_show.go`
   for `SetFlagDynamic` sets to expose `size`, `timeout`, occupancy `count`,
   and remaining `expires`.
5. **Phase 5: Integration, functional proofs & docs** — prove all unit,
   Linux integration, parse, and functional tests; update `docs/guide/firewall.md`,
   `docs/guide/configuration.md`, `docs/features.md`, and
   `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`.

## Checklist

### Pre-Spec Verification
- [x] Decisions 12, 13, 14, and 15 recorded in `plan/records/ruling-policy-address-group-everywhere.md`, `docs/architecture/config/yang-config-design.md`, and `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`
- [ ] Independent `ze-design-judge` pass and `./le spec design check spec plan/post-release/features/spec-firewall-dynamic-address-group.md` exits 0

### Goal Gates (MUST pass)
- [ ] AC-1..AC-15 all demonstrated
- [ ] End-to-End User Stories: all 3 stories have working paths and passing tests
- [ ] Wiring Test table complete
- [ ] Scoped Go tests pass: `go test ./internal/core/policygroup/... ./internal/component/config/yang/... ./internal/component/policy/... ./internal/component/firewall/... ./internal/plugins/firewall/nft/...`
- [ ] Scoped functional tests pass: `./le test firewall/firewall-dynamic-group` and `./le test parse/firewall-dynamic-group`
- [ ] `/ze-review` and `/ze-review-spec` gates clean (0 BLOCKER, 0 ISSUE)
- [ ] Documentation Update Checklist completed

### Quality Gates (SHOULD pass)
- [ ] Implementation Audit complete
- [ ] Security Review Checklist verified

### TDD
- [ ] Unit tests written and verified failing before implementation, passing after
- [ ] Boundary tests (`timeout` 1..86400, `size` 1..65536, jump depth 1..16) passing
- [ ] Linux kernel integration tests (`TestDynamicSlidingExpiry`, `TestDynamicRebuild`) passing
- [ ] Functional tests (`test/firewall/firewall-dynamic-group.ci`, `test/parse/firewall-dynamic-group.ci`) passing

### Closure
- [ ] Deliver two-commit closure via `/ze-close` once implemented and reviewed

## Work Not Done and Split Ownership

The 2026-10-22 portfolio split separated existing flag lowering from packet-triggered insertion. Ownership is retained as follows:

| Work | Implementation owner |
|---|---|
| Packet-triggered insertion (`add-to-group`, `expr.Dynset`), `policy address-group dynamic`, validation (Decisions 12–14), in-place reload preservation (Decision 15), drift exclusion, and operational readback | `plan/post-release/features/spec-firewall-dynamic-address-group.md` |
| Existing `flags-dynamic`, `flags-timeout`, and `flags-constant` parsing-to-apply fidelity | `spec-firewall-dynamic-set-config-fidelity` (closed) |

Work assigned to `spec-firewall-dynamic-set-config-fidelity` is already closed and is not re-done here. (The pre-split historical combined specification citing table-local `list set` and superseded verification commands was retired when this spec was revised for Decisions 13–15 on 2026-12-14.)

---

## Implementation Summary

### What Was Implemented
- **Core packet-set registry and capability gating** (`internal/core/policygroup/packetset.go`, `source.go`, `resolve.go`; `internal/component/config/yang/coreyang/ze-extensions.yang`, `metadata_extensions.go`, `reference_context.go`; `internal/component/policy/address_group.go`): added `PacketSetSpec`, `RegisterPacketSetSource`, `IsPacketSetSource`, `ParsePacketSet`, `ResolveWithPacketSets`, `DynamicInvertError`, `PacketSetUnsupportedError`, and YANG extensions `ze:packet-set-address-group-reader` and `ze:packet-set-address-group-target`.
- **Firewall YANG augment, model, parser, validator, audit, and surfaces** (`internal/component/firewall/yang/ze-firewall-conf.yang`, `register.go`, `model.go`, `accessor.go`, `dynamic_group.go`, `policy_group.go`, `sourced_group.go`, `config.go`, `validate.go`, `audit.go`, `drift.go`, `explain.go`, `applied_destinations.go`, `cmd/show.go`; `internal/component/web/page_firewall.go`; `internal/plugins/container/network/policy.go`; `internal/plugins/firewall/vpp/verify.go`): added `policy address-group dynamic` (`family`, `timeout 1..86400`, `size 1..65536`), `add-to-group` filter action, `_ze_dyn_` helper-chain synthesis for `expr.Dynset` isolation and mixed multi-alternative matches with single-counter accounting, Decisions 12–14 enforcement, jump-depth validation (`1..16` stack frames), VPP refusal, web/CLI helper-chain hiding, and container `port-blocked` dynamic indeterminate diagnosis.
- **Linux `nf_tables` lowering, in-place atomic reload/restore, drift alignment, and live readback** (`internal/plugins/firewall/nft/lower_linux.go`, `backend_linux.go`, `restore_linux.go`, `readback_linux.go`, `cmd_show.go`, `health.go`): wired `Set.Size`/`Set.Timeout`, lowered `add-to-group` to `expr.Dynset` with `unix.NFT_DYNSET_OP_UPDATE`, suppressed automatic counters and `UserData` on synthetic helper dispatch/insertion rules, preserved surviving dynamic sets in place across reloads and filter-input restores/rollbacks via `Conn.FlushChain` in one atomic netlink batch, filtered `_ze_dyn_` helper chains in `readTables`, and extended `show firewall group` and `show firewall ruleset` with live occupancy `count` and remaining `expires`.
- **Fixtures, tests, and documentation**: added unit and live Linux kernel netns tests (`TestDynamicSlidingExpiry`, `TestDynamicRebuild`, `TestDynamicJumpDepthKernelLimit`), promoted `test/parse/firewall-dynamic-group.ci` (26 cases) and `test/firewall/firewall-dynamic-group.ci` (proven in QEMU Linux 7.3.0-ze), updated `positional_list_order_test.go`, updated user/architecture/feature docs, and created `website/changes/fragments/firewall-dynamic-address-group.md`.

### Bugs Found/Fixed
- `NFT_JUMP_STACK_SIZE = 16` counts stack frames (`base chain + hops <= 16`, so 16 hops = 17 frames returns `EMLINK`); fixed `validateTableJumpDepth` to count `hops + 1`, proven against Linux `nf_tables` in `TestDynamicJumpDepthKernelLimit`.
- Populating `SetElement.Expires` unconditionally broke struct equality on non-dynamic timed sets (`TestNftIntegration_IntervalCIDRSetAndTCPFlags`); scoped `Expires` readback to `if ks.Dynamic`.
- Multi-alternative dynamic match dispatch through jumped `_ze_dyn_` helper chains did not refuse `Return` and `Goto`; fixed in `validateDynamicDispatchActions` and `validateDynamicHelperTermActions` with `TestDynamicMultiBranchDispatchRefusesReturnAndGoto`.
- `dynamicSetCompatible`, `findSurvivingDynamicSets`, and `chainMatchesKernel` dropped lowering errors silently; fixed to propagate errors (`go style check` OK).
- `config.go` formatted an empty leaf placeholder on `icmp-type`/`icmpv6-type` vs `add-to-group` family conflict; fixed with dedicated `*opererr.Error` and `TestDynamicAddToGroupICMPFamilyConflictError`.
- Web UI firewall pages (`page_firewall.go`) and `cmd/show.go` `formatTable` exposed `_ze_dyn_` helper chains; filtered them out and added `TestFirewallWebHidesDynamicHelperChains`.
- Container `port-blocked` doctor check mislabeled dynamic indeterminate groups as sourced and suggested `update policy address-group`; fixed to label `(dynamic address-group <name>)` with `show firewall group <name>` and added `TestPortBlockedDynamicAddressGroupIndeterminateFix`.
- `TestPositionalListOrderChangesInFullBuild` flagged `policy/address-group` slot ordering after adding the `dynamic` augment; added the reviewed entry to `positionalMeaningChangesReviewed`.

### Documentation Updates
- `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (updated Facts rows for in-place reload, `lowerAddToGroup`/`expr.Dynset`, `TestDynamicRebuild`, and `TestDynamicJumpDepthKernelLimit`)
- `docs/architecture/firewall/README.md` (documented dynamic address groups and in-place reload preservation)
- `docs/guide/firewall.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md` (documented `policy address-group dynamic`, `add-to-group`, `show firewall group`/`ruleset` occupancy and `expires`)
- `features/policy-address-group.md` (updated scope gaps, components, real-path tests, and escaped `ipv4\|ipv6`)
- `website/changes/fragments/firewall-dynamic-address-group.md` (added changelog news fragment)
- Doc gates: `./bin/le-spec8/le doc ste check` OK, `./bin/le-spec8/le doc check hierarchy` OK, `./bin/le-spec8/le doc yang-contract help-shape` OK, `./bin/le-spec8/le feature check` clean for `policy-address-group`, zero broken links in Spec 8 docs.

### Deviations from Plan
- Added `internal/component/plugin/all/positional_list_order_test.go`, `internal/component/web/page_firewall.go`, `internal/plugins/container/network/policy.go`, and `internal/plugins/firewall/nft/health.go` to the change set to cover positional YANG order review, web helper-chain filtering, container doctor dynamic-group reporting, and clean package-wide lint.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Initial `validateTableJumpDepth` allowed 16 jumps (17 stack frames) | Linux `NFT_JUMP_STACK_SIZE = 16` counts base chain + jumps (`<= 16` stack frames, 16 jumps = `EMLINK`) | Live Linux kernel netns test `TestDynamicJumpDepthKernelLimit` | Fixed `depth := hops + 1` in `validateTableJumpDepth` and verified 15 jumps accepted / 16 jumps `EMLINK` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|---|---|---|---|
| Packet-learned `policy address-group dynamic` (`family`, `timeout`, `size`) | Done | `internal/component/firewall/yang/ze-firewall-conf.yang`, `internal/core/policygroup/packetset.go` | YANG augment, registry, bounds enforced |
| `add-to-group` filter action (`source`/`destination`, `NFT_DYNSET_OP_UPDATE`) | Done | `internal/component/firewall/dynamic_group.go`, `internal/plugins/firewall/nft/lower_linux.go` | Dedicated `_add` rule ahead of single-counted verdict rule |
| Decision 12 sliding expiry and full-set saturation safety | Done | `internal/plugins/firewall/nft/lower_linux.go`, `dynamic_integration_linux_test.go` | Proven by `TestDynamicSlidingExpiry` and QEMU `.ci` test |
| Decision 13 `invert yes` refusal on `dynamic` groups | Done | `internal/core/policygroup/resolve.go`, `internal/component/firewall/validate_test.go` | Refused at validate, commit, reload, and start |
| Decision 14 single-table-per-dynamic-group limit | Done | `internal/component/firewall/dynamic_group.go`, `validate_test.go` | Refused across two tables; shared across chains in one table |
| Decision 15 in-place atomic reload & restore preservation | Done | `internal/plugins/firewall/nft/backend_linux.go`, `restore_linux.go` | `Conn.FlushChain` in one atomic batch; flush only on `size`/`family` change |
| Drift audit helper-chain alignment & live `show` readback | Done | `internal/plugins/firewall/nft/readback_linux.go`, `cmd_show.go`, `internal/component/firewall/audit.go`, `drift.go` | `_ze_dyn_` hidden from drift/CLI/web; live `count` and `expires` shown |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|---|---|---|---|
| AC-1 | Done | `TestLowerActionDynset`, `test/firewall/firewall-dynamic-group.ci` | Source insertion + verdict observed on Linux 7.3.0-ze |
| AC-2 | Done | `TestDynamicSlidingExpiry`, `test/firewall/firewall-dynamic-group.ci` | Cross-chain match in same table |
| AC-3 | Done | `TestDynamicSlidingExpiry`, `test/firewall/firewall-dynamic-group.ci` | Sliding refresh extends deadline; read-only match does not |
| AC-4 | Done | `TestDynamicGroupValidation`, `test/parse/firewall-dynamic-group.ci` | Unknown target refused with `*opererr.Error` |
| AC-5 | Done | `TestDynamicGroupValidation`, `test/parse/firewall-dynamic-group.ci` | Literal/cidr/none/placeholder/dns/url/country target refused |
| AC-6 | Done | `TestDynamicGroupValidation`, `TestDynamicAddToGroupICMPFamilyConflictError`, `test/parse/firewall-dynamic-group.ci` | Family mismatch refused with both families named |
| AC-7 | Done | `TestLowerActionDynset`, `test/firewall/firewall-dynamic-group.ci` | Destination selector inserts `daddr` only |
| AC-8 | Done | `TestDynamicHelperChainSingleCounter`, `TestDynamicSlidingExpiry`, `test/firewall/firewall-dynamic-group.ci` | Full-set saturation preserves verdict & single counter; duplicate refreshes in place |
| AC-9 | Done | `TestDynamicSlidingExpiry`, `TestDynamicRebuild`, `test/firewall/firewall-dynamic-group.ci` | Writer A, reader B, writer C share one kernel set in one `inet` table |
| AC-10 | Done | `TestDynamicMixedMatches`, `TestDynamicHelperChainSingleCounter`, `TestDynamicMultiBranchDispatchRefusesReturnAndGoto`, `test/firewall/firewall-dynamic-group.ci` | Mixed dynamic + static + placeholder single-counted dispatch |
| AC-11 | Done | `TestDynamicGroupValidation`, `test/parse/firewall-dynamic-group.ci` | `limit-rate`/`return`/`jump`/`goto`/NAT refused beside `add-to-group` |
| AC-12 | Done | `TestDynamicInvertRefused`, `test/parse/firewall-dynamic-group.ci` | `invert yes` on `dynamic` refused; `cidr` still works |
| AC-13 | Done | `TestDynamicRebuild`, `test/firewall/firewall-dynamic-group.ci` | In-place reload, `timeout` edit, restore/rollback preserve entries; `size`/`family` recreates |
| AC-14 | Done | `TestDynamicSingleTableEnforced`, `test/parse/firewall-dynamic-group.ci` | Two-table sharing refused; single-table multi-chain accepted |
| AC-15 | Done | `TestDynamicAuditSyntheticHelperChainsClean`, `TestShowFirewallGroupDynamicReadback`, `test/firewall/firewall-dynamic-group.ci` | Zero drift; live `size`, `timeout`, `count`, `expires` readback |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|---|---|---|---|
| `TestDynamicGroupValidation` | Done | `internal/component/firewall/validate_test.go` | PASS |
| `TestDynamicInvertRefused` | Done | `internal/core/policygroup/resolve_test.go`, `internal/component/firewall/validate_test.go` | PASS |
| `TestDynamicSingleTableEnforced` | Done | `internal/component/firewall/validate_test.go` | PASS |
| `TestLowerActionDynset` | Done | `internal/plugins/firewall/nft/lower_linux_test.go` | PASS + revert-red walk confirmed |
| `TestDynamicHelperChainSingleCounter` | Done | `internal/plugins/firewall/nft/lower_linux_test.go` | PASS |
| `TestDynamicMixedMatches` | Done | `internal/plugins/firewall/nft/lower_linux_test.go` | PASS |
| `TestDynamicSlidingExpiry` | Done | `internal/plugins/firewall/nft/dynamic_integration_linux_test.go` | PASS on Linux netns |
| `TestDynamicRebuild` | Done | `internal/plugins/firewall/nft/dynamic_integration_linux_test.go` | PASS on Linux netns |
| `TestDynamicJumpDepthKernelLimit` | Done | `internal/plugins/firewall/nft/dynamic_integration_linux_test.go` | PASS on Linux netns (16 frames ok, 17 `EMLINK`) |
| `TestDynamicAuditSyntheticHelperChainsClean` | Done | `internal/component/firewall/audit_test.go`, `internal/plugins/firewall/nft/readback_linux_test.go` | PASS |
| `TestShowFirewallGroupDynamicReadback` | Done | `internal/plugins/firewall/nft/cmd_show_test.go`, `readback_linux_test.go` | PASS |
| `test/firewall/firewall-dynamic-group.ci` | Done | `test/firewall/firewall-dynamic-group.ci` | PASS in QEMU Linux 7.3.0-ze (8.7s) |
| `test/parse/firewall-dynamic-group.ci` | Done | `test/parse/firewall-dynamic-group.ci` | PASS (26 cases, 3.5s) |

### Files from Plan
| File | Status | Notes |
|---|---|---|
| `internal/core/policygroup/{packetset.go,source.go,resolve.go,resolve_test.go}` | Done | Core packet-set registry and Decision 13 enforcement |
| `internal/component/config/yang/{coreyang/ze-extensions.yang,metadata_extensions.go,reference_context.go,reference_typedef_test.go}` | Done | Packet-set YANG capability extensions |
| `internal/component/policy/{address_group.go,address_group_test.go}` | Done | Capability gating & target-only validation |
| `internal/component/firewall/{yang/ze-firewall-conf.yang,register.go,model.go,accessor.go,dynamic_group.go,policy_group.go,sourced_group.go,config.go,validate.go,audit.go,drift.go,explain.go,applied_destinations.go,cmd/show.go,validate_test.go,audit_test.go}` | Done | Schema, parser, validation, helper synthesis, audit, show |
| `internal/plugins/firewall/nft/{lower_linux.go,backend_linux.go,restore_linux.go,readback_linux.go,cmd_show.go,health.go,cthelper_linux_test.go,lower_linux_test.go,readback_linux_test.go,cmd_show_test.go,dynamic_integration_linux_test.go}` | Done | Kernel lowering, in-place reload/restore, live readback, integration tests |
| `internal/plugins/firewall/vpp/verify.go`, `internal/component/web/{page_firewall.go,page_firewall_test.go}`, `internal/plugins/container/network/{policy.go,policy_test.go}`, `internal/component/plugin/all/positional_list_order_test.go` | Done | VPP refusal, web helper hiding, container doctor dynamic diagnosis, positional order review |
| `internal/test/fixture/{register_firewall_dynamic_group.go,netfilter_fixture_firewall_dynamic_group.go}`, `test/firewall/firewall-dynamic-group.ci`, `test/parse/firewall-dynamic-group.ci` | Done | Promoted functional and parse `.ci` tests |
| `docs/architecture/firewall/{README.md,table-ownership-and-shutdown-flush.md}`, `docs/guide/{firewall.md,configuration.md,command-reference.md}`, `features/policy-address-group.md`, `website/changes/fragments/firewall-dynamic-address-group.md` | Done | Architecture, user guide, feature, and changelog updates |

### Audit Summary
- **Total items:** 35
- **Done:** 35
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 4 extra touchpoints recorded in Deviations

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|---|---|---|
| Packet-learned dynamic address groups with sliding expiry and full-set verdict safety (AC-1..AC-3, AC-7..AC-10) | Linux kernel netns + QEMU functional test | `TestDynamicSlidingExpiry` PASS (`internal/plugins/firewall/nft`, 31.8s), `test/firewall/firewall-dynamic-group.ci` PASS in QEMU Linux 7.3.0-ze (8.7s), revert-red walk confirmed `NFT_DYNSET_OP_UPDATE` -> `NFT_DYNSET_OP_ADD` fails `TestLowerActionDynset` |
| Validation of Decisions 13 & 14, companion actions, bounds, and family/jump-depth limits (AC-4..AC-6, AC-11, AC-12, AC-14) | Unit + kernel netns + functional parse test | `TestDynamicGroupValidation`, `TestDynamicInvertRefused`, `TestDynamicSingleTableEnforced`, `TestDynamicMultiBranchDispatchRefusesReturnAndGoto`, `TestDynamicAddToGroupICMPFamilyConflictError`, `TestDynamicJumpDepthKernelLimit` PASS; `test/parse/firewall-dynamic-group.ci` PASS (26 cases, 3.5s) |
| In-place atomic reload & restore preserving learned entries and remaining timeouts (AC-13) | Linux kernel netns + QEMU functional test | `TestDynamicRebuild` PASS on Linux netns; `test/firewall/firewall-dynamic-group.ci` PASS in QEMU Linux 7.3.0-ze (8.7s) |
| Drift-clean audit and live operational readback via `show firewall group` / `ruleset` (AC-15) | Unit + QEMU functional test | `TestDynamicAuditSyntheticHelperChainsClean`, `TestShowFirewallGroupDynamicReadback`, `TestFirewallWebHidesDynamicHelperChains`, `TestPortBlockedDynamicAddressGroupIndeterminateFix` PASS; `test/firewall/firewall-dynamic-group.ci` PASS in QEMU |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|---|---|---|
| None | All in-scope items (AC-1..AC-15) implemented and verified | None |

## Review Gate

| Field | Value |
|---|---|
| Artifact | `tmp/review/firewall-dynamic-address-group-07c24f72-a2e3-454a-bd90-05a536518ff9.md` |
| `./le spec review check` | clean (54 files, verdict=clean) |
| Rounds | 2 |
| Reviewer lenses used | Independent `research` subagent `ca9bc830-bf65-47d3-a0f5-7bbba7906634` (logic+wiring, security+edge-cases, spec AC completeness, docs/STE/lint) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|---|---|---|---|
| 1 | BLOCKER | Multi-alternative dynamic match dispatch did not refuse `Return` or `Goto` inside jumped `_ze_dyn_` helper chains | `internal/component/firewall/dynamic_group.go`, `validate.go` | Added `validateDynamicDispatchActions`, `validateDynamicHelperTermActions`, and `TestDynamicMultiBranchDispatchRefusesReturnAndGoto` |
| 2 | BLOCKER | `dynamicSetCompatible`, `findSurvivingDynamicSets`, and `chainMatchesKernel` dropped lowering errors silently | `internal/plugins/firewall/nft/backend_linux.go` | Propagated errors as `(..., error)`; `go style check` passes |
| 3 | BLOCKER | Unescaped `ipv4\|ipv6` pipe in `features/policy-address-group.md` broke table formatting | `features/policy-address-group.md` | Escaped `ipv4\|ipv6`; `le feature check` passes cleanly |
| 4 | ISSUE | Empty leaf placeholder formatted on `icmp-type`/`icmpv6-type` vs `add-to-group` conflict | `internal/component/firewall/config.go` | Dedicated `*opererr.Error` and `TestDynamicAddToGroupICMPFamilyConflictError` |
| 5 | ISSUE | Web UI firewall pages exposed `_ze_dyn_` helper chains | `internal/component/web/page_firewall.go` | Filtered `firewall.IsDynamicHelperChain` in `collectTables`, `collectChains`, `collectRules`; added `TestFirewallWebHidesDynamicHelperChains` |
| 6 | ISSUE | Container `port-blocked` doctor check mislabeled dynamic groups as sourced with `update policy address-group` fix | `internal/plugins/container/network/policy.go` | Separated `sourcedGroups` vs `dynamicGroups` with `show firewall group` fix; added `TestPortBlockedDynamicAddressGroupIndeterminateFix` |
| 7 | ISSUE | `sources.RLock()` held across `d.parsePacketSet` | `internal/core/policygroup/source.go` | Explicit `sources.RUnlock()` before `d.parsePacketSet` |
| 8 | ISSUE | Stale Facts row claimed no firewall rule lowers `expr.Dynset` | `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Updated Facts row to reflect `lowerAddToGroup` (`NFT_DYNSET_OP_UPDATE`) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|---|---|---|
| `internal/core/policygroup/packetset.go` | yes | Present in `git status --short` and built/tested by `le test unit pkg path ./internal/core/policygroup` |
| `internal/component/firewall/dynamic_group.go` | yes | Present in `git status --short` and built/tested by `le test unit pkg path ./internal/component/firewall/...` |
| `internal/plugins/firewall/nft/dynamic_integration_linux_test.go` | yes | Present in `git status --short` and passed in `le test unit pkg path ./internal/plugins/firewall/nft` (40.1s) |
| `internal/test/fixture/netfilter_fixture_firewall_dynamic_group.go` | yes | Present in `git status --short` and exercised by `test/firewall/firewall-dynamic-group.ci` in QEMU |
| `internal/test/fixture/register_firewall_dynamic_group.go` | yes | Present in `git status --short` and registered fixture helper |
| `test/firewall/firewall-dynamic-group.ci` | yes | Promoted and passed in QEMU Linux 7.3.0-ze (`PASS 20 firewall-dynamic-group`, 8.7s) |
| `test/parse/firewall-dynamic-group.ci` | yes | Promoted and passed (`PASS 217 firewall-dynamic-group`, 3.5s) |
| `website/changes/fragments/firewall-dynamic-address-group.md` | yes | Present in `git status --short` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|---|---|---|
| AC-1..AC-3, AC-7..AC-10, AC-13, AC-15 | End-to-end packet learning, sliding expiry, full-set safety, single counter, in-place reload, drift-clean audit, and `show firewall group` readback | `./bin/le-spec8/le test unit pkg path ./internal/plugins/firewall/nft` exit 0 (40.1s, `TestDynamicSlidingExpiry`, `TestDynamicRebuild`, `TestDynamicJumpDepthKernelLimit`); `./bin/le-spec8/le test qemu ci test test/firewall/firewall-dynamic-group.ci` exit 0 (`PASS 20 firewall-dynamic-group`, 8.7s, Linux 7.3.0-ze) |
| AC-4..AC-6, AC-11, AC-12, AC-14 | Validation, Decision 13 `invert yes` refusal, Decision 14 single-table refusal, companion action refusal, bounds, and family/ICMP conflict errors | `./bin/le-spec8/le test unit pkg path ./internal/core/policygroup` exit 0 (17.8s); `./bin/le-spec8/le test unit pkg path ./internal/component/firewall/...` exit 0 (5 packages, 103.7s); `./bin/le-spec8/le test bgp parse firewall-dynamic-group` exit 0 (`PASS 217`, 3.5s) |
| Web, container doctor, YANG positional order, lint, style | Helper chains hidden in web, dynamic indeterminate fix accurate, YANG positional review passes, 0 lint/style issues | `./bin/le-spec8/le test unit pkg path ./internal/component/web run TestFirewall` exit 0; `./bin/le-spec8/le test unit pkg path ./internal/plugins/container/network` exit 0; `./bin/le-spec8/le test unit pkg path ./internal/component/plugin/all run "TestWireMethodsSnapshot\|TestPositionalListOrderChangesInFullBuild"` exit 0 (29.2s); `le go lint run` 0 issues; `le go style check` OK |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|---|---|---|
| Matching packet on a term naming `add-to-group { group @recent; field source; }` | `test/firewall/firewall-dynamic-group.ci` | yes (exercised live packet learning, multi-chain visibility, sliding refresh, full-set verdict, and in-place reload in QEMU Linux 7.3.0-ze, 8.7s) |
| `show firewall group` / `show firewall ruleset` after packet learning | `test/firewall/firewall-dynamic-group.ci` | yes (verified live `size`, `timeout`, occupancy `count`, and remaining `expires` in QEMU Linux 7.3.0-ze, 8.7s) |
| Offline `ze config validate` and commit refusals (AC-4..AC-6, AC-11, AC-12, AC-14) | `test/parse/firewall-dynamic-group.ci` | yes (26 parse/validation cases PASS, 3.5s) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|---|---|---|
| A-1 | validated | Vendored `google/nftables` and `golang.org/x/sys/unix` symbols compiled and tested in `internal/plugins/firewall/nft` |
| A-2 | validated | `TestDynamicRebuild` (Linux netns) and `test/firewall/firewall-dynamic-group.ci` (QEMU Linux 7.3.0-ze) proved `Conn.FlushChain` atomic in-place updates preserve surviving dynamic sets |
| A-3 | validated | `TestDynamicRebuild` proved per-rule `expr.Dynset.Timeout` applies edited timeouts to new insertions/refreshes without flushing existing entries |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---|---|---|
| Architecture & backend in-place reload / `expr.Dynset` / jump depth | `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/firewall/README.md`; `le doc ste check` OK; `le doc check hierarchy` OK | yes |
| User guide & command reference for `dynamic`, `add-to-group`, and `show firewall group`/`ruleset` | `docs/guide/firewall.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`; zero broken links in `le doc check links` | yes |
| Feature declaration and changelog fragment | `features/policy-address-group.md` (`le feature check` clean), `website/changes/fragments/firewall-dynamic-address-group.md` | yes |
