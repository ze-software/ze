# Spec: firewall-follows-the-interface-name

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | A firewall rule on a card that Linux names differently matches no packet |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A firewall rule on a declared interface follows the card of that interface, whatever the operating system calls it. Ze finds the card when it loads the rules, and loads them again when a card arrives.

This is the first of three specs that were one until 2027-01-01. An independent judge refused the one spec, and found this part sound apart from two points, D-5 and I-1, which are answered here. `plan/release/fixes/spec-cards-wait-for-their-rules.md` keeps a card off until its rules are in. `plan/release/fixes/spec-firewall-address-list-never-stored.md` is about a rule on an address list that was never stored. This spec waits for neither.

What Thomas was shown (`plan/records/ruling-firewall-follows-the-interface-name.md`): that a rule on `input-interface uplink` matches no packet when Linux calls the card something else, and a table of what Ze does when the card has another name, is missing, or arrives. Asked whether he approves the plan, with an unprotected card staying off, he answered: "Okay, you can do it." That condition is the work of `plan/release/fixes/spec-cards-wait-for-their-rules.md`, and nothing here keeps a card off. The plan had a list in the kernel for each interface. It was dropped after he asked how a card would change on a running machine. Ze looks the card up at each load instead, and what an operator sees stays the same.

The defect, by reading: the configured name goes into the rule. `lowerIfaceMatch` (`internal/plugins/firewall/nft/lower_linux.go`) writes `uplink`, and no card of Linux has that name when `ethernet uplink` finds its card by `mac match`. The rule then matches nothing. The same holds for `output-interface` and so for NAT, for the IRR plugin, for interface groups, for the devices of a flowtable, for the members of a network instance (`isEnslavedMember`), and on VPP for the lookup of the outside port of NAT and of a member.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-firewall-follows-the-interface-name.md` - what Thomas saw, his words, and the order of the work
  → Decision: Ze finds the card at the load of the rules, and loads again when a card arrives. No list for each interface. "Before it switches the card on" is the work of `spec-cards-wait-for-their-rules.md`.
- [ ] `plan/records/ruling-missing-network-card.md` - a card that is not there is left out, and a card is its MAC address
  → Constraint: a rule on an absent card never refuses the load, and never matches another card that took the name.
- [ ] `docs/architecture/firewall/README.md` - the model, the registry, the backends, `LastApplied`
  → Constraint: `show`, the trace and the web page read `LastApplied`, so the model has to keep the name of the configuration.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - one writer, differential apply, filter-input restore
  → Constraint: the kernel backend skips a table that equals the applied one. What a name is bound to has to be a part of that comparison, or the second load writes nothing.
  → Constraint: a restore merges and applies the tables itself, beside `applyMerged`.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - "Read-merge-write ACL bindings", "Read phase, foreign-state refusals, and pending interface", "Interface events"
  → Constraint: VPP takes an interface match in NAT terms only. Its firewall finds a port by the tag `ze:<name>`, then by the name that VPP gives it.
- [ ] `docs/architecture/iface/logical-name-resolution.md` - `ResolveDevice`, and the mapping published before each apply
  → Constraint: a name with a selector that answers nothing is refused, and never falls back to the name itself. An error means "could not answer now", and running state stays.
- [ ] `docs/architecture/policyroute/policy-routing.md` - "The device of an interface"
  → Decision: the same answers for a name, and the same worker: it looks after an event, at the end of a commit, and every 5 seconds.
- [ ] `docs/architecture/config/transaction-protocol.md` - `OnConfigComplete`
  → Constraint: a plugin that took part in a commit hears of its end, when the new configuration runs, or when the whole undo is done. A plugin has one handler for it, and the firewall uses it for a restore.
- [ ] `docs/guide/ze-install.md` - "Linux Packages", `docs/guide/ubuntu-build-install.md`, `docs/guide/vpp.md` - "System prerequisites"
  → Constraint: Ze is packaged for systems whose kernel is older than Linux 6.16 (see "A flowtable and a missing device").

**Key insights:**
- The binding needs one field on a table: a map from a name of the configuration to a device. The matches, sets, flowtables and the topology keep the names of the operator.
- A rule needs no device to exist. A flowtable does, on the older kernels that Ze supports.
- A device that Ze creates under its own name needs no second load for a rule: a rule on a PPPoE client or on a bridge holds from the moment the device has that name.
- An empty device name is not "no card". Linux compares a packet that has no input device, such as one that the router sends, as if its device name were empty.

## Current Behavior (MANDATORY)

**Source files read (by reading, nothing run):**
- [ ] `internal/plugins/firewall/nft/lower_linux.go` - `lowerIfaceMatch`, `lowerInputInterfaceBranches`, `isEnslavedMember`, `lowerIfaceInclusion`: names go in as they are
- [ ] `internal/plugins/firewall/nft/backend_linux.go` - `applyFlowtable` gives the configured names to the kernel as devices. `Apply` skips a table for which `Table.Equal` is true
- [ ] `internal/component/firewall/config.go` - `resolveTopologyDevices` translates `os-name` for the members of an instance, and keeps the configured name for `mac match`
- [ ] `internal/component/firewall/registry.go` - `applyMerged` merges the tables of all owners, calls the verifier and the backend, and stores `LastApplied`
- [ ] `internal/component/firewall/restore.go` - `TableRestore.Prepare` merges the tables of all owners itself (`merge`), verifies them, and gives `LastApplied` and the merged set to `PrepareTableRestore`. `Settle` stores the merged set as `LastApplied`
- [ ] `internal/component/firewall/equal.go`, `internal/component/firewall/accessor.go` - `Table.Equal`, and `deepCopyTables`, which copies a table field by field
- [ ] `internal/component/firewall/reapply.go` - `ReapplyBackendWithCause`: one more load of every owner's tables, with the report of a failure left to the caller. The text of `ReapplyBackend` speaks of a dataplane that restarted
- [ ] `internal/component/firewall/engine.go` - the configuration reads the `interface` root (`ConfigReads` in `register.go`), so a commit that changes `interface` alone runs a pass too
- [ ] `internal/component/firewall/plugins/irr/sets.go` - `buildIfaceTables` matches `ib.Interface`, a name of the configuration
- [ ] `internal/component/iface/dispatch.go` - `ResolveDevice`. Its answers are in "What the resolver says"
- [ ] `internal/component/iface/resolve.go` - `matchByMACFrom`: no card wraps `ErrInterfaceNotFound`, several wrap an error that the package does not export. `onLinkEvent` drops what is cached. A failed lookup is never cached
- [ ] `internal/plugins/iface/vpp/query.go` - `detailsToInfo` gives the name of VPP as `OsName`
- [ ] `internal/plugins/firewall/vpp/backend_linux.go`, `internal/plugins/firewall/vpp/nat_read_linux.go` - `resolveVPPInterfaceByMember` and `resolveOutsideInterface` look for the tag, then for the name of VPP. A DPDK port has no such tag, so `uplink` with a `mac match` is not found
- [ ] `internal/plugins/firewall/vpp/nat_events_linux.go` - `classify` compares the name in an interface event, which is the one of VPP, with the configured outside names
- [ ] `internal/plugins/firewall/vpp/nat_plan.go`, `internal/plugins/firewall/vpp/interface_roles.go`, `internal/plugins/firewall/vpp/tree_check.go` - `interfaceInstanceInfo` looks an interface up in the members by its text. `collectTreeEthernetAliases` adds the configured name again that `resolveTopologyDevices` translated away
- [ ] `internal/plugins/firewall/nft/cmd_show.go`, `internal/component/firewall/audit.go` - `show` reads the elements of an interface group from `LastApplied`, and from the kernel only those of dynamic and external sets, which hold addresses. The drift check compares no element and no flowtable device
- [ ] `internal/component/firewall/cli/main.go` - `ze firewall show` runs in a process of its own and prints what the kernel holds
- [ ] `internal/plugins/policyroute/device.go`, `internal/plugins/policyroute/repair.go` - `bindDevice`, and the worker that looks again

**Behavior to preserve:**
- A name that no entry declares is written as it is, until `plan/release/fixes/spec-interface-names-are-declared.md` ends it.
- A pattern such as `l2tp*` or `ppp*` is compared with the names of the kernel.
- Tables of other owners that already hold the name of a device (policy routing, VRRP, the IPsec guard, GTSM, control-plane protection) are written as they are.
- An unchanged table is not written again, and keeps its counters and learned entries.
- On VPP, the hold of links, the retries and the recovery conditions.

**Behavior to change:**
- A rule is written with the device of its interface, and is written again when that device changes.
- A device of a flowtable that does not exist is left out, and the flowtable is written again when it appears.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Resolver of an interface name | `internal/component/iface/dispatch.go` `ResolveDevice` | The device of a name, or a refusal | reuses, at one place in the firewall component |
| `bindDevices` of policy routing | `internal/plugins/policyroute/device.go` | Binds the names of a policy to devices | the same answers, for tables. Its own tables hold devices, so they are not bound a second time |
| The worker that looks at devices again | `internal/plugins/policyroute/repair.go` `startRepairWorker` | Looks after an interface event and every 5 seconds | the same shape in the firewall component. It is not shared: what each one compares and writes is different |
| The end of a commit | `internal/component/firewall/sourced_restore.go` `registerRestore`, its `Complete` | The firewall hears of the end of each commit that it took part in, accepted or refused, and acts on it for a restore alone | extends: the same handler also wakes the worker, for every commit. A second handler would replace this one |
| One more load of every owner's tables | `internal/component/firewall/reapply.go` `ReapplyBackendWithCause` | One pass, and the caller reports a failure | reuses |
| The same after an event on VPP | `internal/plugins/firewall/vpp/nat_events_linux.go` `natEventFollower` | Loads again when the outside port of NAT appears | stays, for a port that comes back with its name. It gets the device in place of the configured name |
| Translation of `os-name` for members of an instance | `internal/component/firewall/config.go` `resolveTopologyDevices` | Half an answer: `mac match` stays a name | replaces: deleted. The topology keeps names, and the binding covers them |
| Differential load | `internal/component/firewall/equal.go` `Table.Equal` | Skips an equal table | extends: compares the binding too |
| A rule that no packet fulfils | `internal/plugins/firewall/nft/lower_linux.go` `lowerIfaceInclusion` | For an instance with no member, compares with an empty device name | does not apply: a packet with no device fulfils it. See "An absent card" |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | door | "A plain Go call into another component's package is the classic defect." | agrees | `interface` and `firewall` both declare `RunsInProcessOnly`, so neither can run in another process |
| `ai/doors/system.md` | The core knows nothing, and everything registers | door | "Always-on code MUST NOT import a gated package." | agrees | The firewall component imports the interface component, which is always on |
| `plan/records/ruling-firewall-follows-the-interface-name.md` | Asked after the approval | owner ruling | "the card when it loads the rules, and loads them again when a card arrives" | agrees | Both halves are here. The sentence goes on with "before it switches the card on", which is `spec-cards-wait-for-their-rules.md`, and "Known Limitations" says so |
| `plan/records/ruling-missing-network-card.md` | Settled | owner ruling | "Ze accepts it and warns, naming the card. It sets up nothing for that card" | agrees | A rule on a missing card does not refuse the commit, and matches nothing. The warning is the one of `spec-iface-apply-on-device-appear.md` |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | decision of 2027-01-01 | "The factory MAC address identifies a network card, and a name never does" | agrees | The rule follows the card that the `mac match` selects |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | decision of 2027-01-01 | "A protocol names an interface that the configuration declares, and never a name of the operating system" | agrees | No answer of the daemon shows a Linux name for a declared interface (AC-12). An undeclared name ends with another spec |
| `docs/architecture/iface/logical-name-resolution.md` | The plugin-facing registries take the resolved device too | page of `internal/component/iface` | "A binding outcome may CREATE a virtual router and may MOVE one; it may not" | agrees | The same for a rule: an error that is not "no such card" keeps the device of the running table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | "A flowtable and a missing device" rests on it | "Linux v5.14, v6.1, v6.8, v6.12 and v6.15 refuse a flowtable that names a network device that does not exist, with `ENOENT`. Linux v6.16 and v7.3 accept it." | agrees | A device that does not exist is left out on every kernel |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | the same section | "Ze's nftables backend submits the desired table changes in one netlink batch. nftables commits that batch as one ruleset change." | agrees | So one refused flowtable refuses every table of the load |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | the same section | "The list of devices of a flowtable is optional in Linux v5.14, v6.1, v6.8, v6.12, v6.15, v6.16 and v7.3, and a flowtable with no device is accepted." | agrees | A flowtable whose devices are all missing is written with none |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | the index in the binding, and what the loss of a device writes | "When a network device is deleted, Linux v5.14, v6.1, v6.8, v6.12, v6.15, v6.16 and v7.3 take it out of each flowtable that holds it. Up to v6.15, a new device of the same name is not put back. In v6.16 and v7.3 it is." | agrees | The loss of a device writes nothing, and its return writes the table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | "An absent card" rests on it | "An nftables match on the name of the input or output device compares text, and looks for no device when the rule is added. A packet that has no such device is compared as if the name were empty. This holds in Linux v5.14, v6.1, v6.8, v6.12, v6.15, v6.16 and v7.3." | agrees | A rule needs no device to exist, and an absent card is never an empty name |
| `docs/architecture/iface/management.md` | Facts | the name that stands for an absent card | "The name of a network device of Linux v5.14 and v7.3 holds 1 to 15 bytes: `IFNAMSIZ` is 16 and counts the terminating zero byte. The names `.` and `..`, and a name that holds `/`, `:` or white space, are refused." | agrees | A rule on an absent card compares with `/`, which no device can have |
| `docs/architecture/iface/management.md` | Facts | the index in the binding | "Linux v5.14 and v7.3 give a new network device the next free index after the last one that they gave in its network namespace, unless whoever makes the device asks for an index. So a device that is deleted and made again with the same name gets another index." | agrees | The index shows that `isp` is a new device |
| `docs/architecture/iface/management.md` | Facts | "How long the pass can wait" | "The vendored `vishvananda/netlink` waits at most 60 seconds for each message of an answer, when a request has no socket of its caller. An answer of several messages has no limit as a whole." | agrees | It is the limit of the address lists that a `mac match` reads. The section states it |
| `standards/rfc/short/rfc4787.md` | Compliance Checklist | derived standard (`internal/plugins/firewall/nft`) | "[RFC4787-7-1] [SHOULD] To eliminate interference with UNSAF NAT traversal mechanisms and allow integrity protection of UDP communications, NAT ALGs for UDP-based protocols SHOULD be turned off. (§7)" | agrees | The tables of the conntrack helpers name no interface, and are written as today. A NAT rule gets another device name and no other behavior |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Differential per-table apply | page of `internal/component/firewall` | "deleted nor re-added, preserving its kernel handles, packet/byte counters, and" | agrees | Only a table whose binding changed is written. AC-7 reads the counter of another table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry" | agrees | An interface group keeps its values. Only the device behind a name changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share" | agrees | No dynamic group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | No expiry changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "restrict each `dynamic` address group to at most one firewall table" | agrees | No table is split or merged |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "across unrelated firewall reloads via in-place chain and rule updates" | agrees | A new binding goes through the same in-place update, so learned entries stay |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | Both plugins run in the daemon only |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | One firewall serves all instances, as today |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-01 | "A commit or a reload that fails leaves everything as it was" | agrees | AC-21. The tables go back with the undo of the commit, and the end of the refused commit starts a look that puts the device of each name right. Until then a rule can point at the card of the refused configuration. The pattern is refused in the check, before anything changes |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2026-04-07 | "A plugin starts to apply only after the plugins it depends on have finished" | agrees | The order of a commit is not changed. When the firewall applies before the interfaces, the load at the end of the commit corrects the device |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "rule must declare an explicit disposition" | agrees | Policy routing is not touched |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert is done" | agrees | Policy routing is not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "with an address group: a list fed by DNS names becomes a member source" | agrees | No address group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | No stored data changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | The interval stays |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "drift checks compare `missing`, `extra`, and `mismatch`" | agrees | No route check changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | The firewall check keeps its name, and finds no drift in a bound table (AC-12) |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2027-01-01 | "Drift is checked periodically, and by hand once at any time" | agrees | The checks stay |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | The worker reads the state again at each wake, and counts no events |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | The firewall is loaded by its configuration |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged" | agrees | No command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The mismatch check stays |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is refused at daemon start as well as at commit, reload and" | agrees | The same |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | The verifier judges names, as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes" | agrees | The row of 2026-11-29 takes the firewall out of this rule |
| `docs/architecture/core-design.md` | Design decisions | decision of 2027-01-01 | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it" | agrees | No tunnel and no route changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | The mismatch check stays |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "when one fails at boot, ze does not start in service" | agrees | A start that the kernel refuses ends as today. A missing card or flowtable device is no longer such a refusal (AC-3, AC-18) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | Superseded there on 2026-12-14. Nothing is built on it |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | Superseded there on 2026-12-14. Nothing is built on it |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | The failure of the firewall is handled as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member" | agrees | No address setting changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | No route changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | No authorization changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | Policy routing is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "A plugin that fails while it starts still stops startup as before." | agrees | As today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld" | agrees | No BGP change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | No BGP change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above and each nested list full-width below" | agrees | The layout of `show firewall` stays |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "so BGP peer `capabilities` and `statistics` views live on" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`; no `request interface` command" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "stay: they change the machine's state directly, in place of the Unix commands" | agrees | The shell commands stay |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | The tree of `show firewall` stays |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in" | agrees | The binding is not a part of any answer |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "field names across all five" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No route answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "declares one default selector: one of its" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names a view that command registers" | agrees | No view changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | No grammar changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the type of the key's value, and has its default key" | agrees | No key changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "key has the BGP address family as its type" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | No spelling changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the session state name when the session is not established" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "The key still accepts peer selectors, including addresses" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip (ip)" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | No BGP command changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | No setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | The table of its plugin is written as today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No address group changes. A missing card is settled by another record: it never refuses a commit |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | No address list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address list is the literal" | agrees | No address list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group" | agrees | No address list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by" | agrees | Interface groups stay under `policy` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`interface-group` with `interface`" | agrees | The fix of AC-13 uses these words |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s family is refused" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | The check of a commit stays. It reads names, so a rule that now works on the card of the operator is judged by it as before |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "root against data-plane pruning at startup. Refuse startup if that pruning would change policy" | agrees | Nothing is pruned |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "modifier for the complement of membership" | agrees | An interface group has no complement |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Empty or unavailable source data must never yield a universal match" | agrees | The same rule for a card: absent matches nothing, and never everything |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "is narrowed under the Linux `nf_tables` limit: refuse" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Correlated `(source, destination)` 2-tuples stay separate" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | External sets stay in place when a table is written again |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded where they add" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "for the fixed MSS in firewall and policy routing rules" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on each server" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | No completion changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "startup never cuts or prunes `policy`" | agrees | Nothing is pruned |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the session editor keeps the full text" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague had saved an edit" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "clears a shared draft that Ze cannot read" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that Ze stopped" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current one" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2027-01-01 | "exchanges heartbeats over the SSH connection of the session" | agrees | No commit command changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration, at a start and at a commit: `input-interface`, `output-interface`, an interface group, the devices of a flowtable, the members of a network instance, the `interface` of the IRR plugin.
- A `created`, `up` or `down` event of an interface. A device that is deleted comes as `down`.
- The end of a commit, accepted or refused.

### Transformation Path

**From a name to a device, once for each load** (`internal/component/firewall`, one function, after the merge of all owners and before the verifier and the backend). Two places call it: `applyMerged`, and `TableRestore.Prepare`, which merges the tables of a live restore itself.

1. The parser of the firewall and the IRR plugin mark their tables: the interface names in them are names of the configuration. No other owner sets the mark. The mark and the binding survive the merge (`mergeSameNameTables`) and the copy (`deepCopyTables`), which both build a table field by field.
2. For each marked table, the pass collects the names that are not patterns and asks `iface.ResolveDevice`.

### What the resolver says

| `ResolveDevice` answers | It means | In the binding | What the rule does |
|---|---|---|---|
| a device | the `os-name` or the `mac match` found its card. On VPP this is the name that VPP gives the port, also for an interface with no selector | that device | matches it |
| the name itself | the name has no selector: a bridge, a PPPoE client, or a name that no entry declares | the name itself | as today |
| an error that wraps `ErrInterfaceNotFound` | the interfaces were read, and no card fits | "absent" | the rule stays at its place and matches nothing |
| any other error | several cards have that MAC address, or the interfaces cannot be read now, or no interface backend is loaded | the device that any running table has for this name, whichever table that is, or "absent" when none has one | as before. A warning names the interface and the error |

The last row is what policy routing does (`bindDevice`). When a second card with the MAC address of `uplink` appears, the rules stay on the first one, so that a port which the configuration closes stays closed. They are not kept there because the card goes on working: once `plan/release/fixes/spec-iface-apply-on-device-appear.md` has landed (its AC-16), Ze takes the configuration of `uplink` off that card, and sets it down when there was something to take. The rules then hold for a card that is off, and hold at once when somebody switches it on.

A restart gives another answer. No table runs then, so no name has a device, and Ze does not guess: the rules on `uplink` are absent and match nothing. Ze sets up neither card, and the one from before stays off unless something other than Ze switches it on. Its packets then pass by the other rules (AC-3).

### How long the pass can wait

The pass asks while it holds `reconcileMu`, so each other load waits for it, and so does a commit. The resolver keeps the devices that it found, so a pass asks for the names that have none, and for more of them after a commit or an event. Whether a device of a flowtable exists (step 6) it asks each time. A look of the worker asks without the lock. Only the pass that it starts asks again under it.

| Backend | The limit of a read | Where |
|---|---|---|
| kernel, the list of links, or one link | 5 seconds. The list is read again at most 3 times, when a link changed while it was read | `internal/plugins/iface/netlink/counter_linux.go` `counterDumpTimeout`, `snapshot` |
| kernel, the addresses, which the listing for a `mac match` reads for each link | 60 seconds for each message, the default of the library | `internal/plugins/iface/netlink/show_linux.go` `addrList` |
| VPP | 10 seconds for each answer. `ze.vpp.reply-timeout` changes it, between 1 and 60 seconds | `internal/component/vpp/reply_timeout.go` `ReplyTimeout` |

No limit covers the pass as a whole (R-14). A read that meets its limit is "any other error": the name keeps its device.

3. The table carries the binding beside its chains. Every match, set and topology keeps the name of the configuration. `Table.Equal` compares the binding, which holds only the names that the table uses. So a changed device writes that table again and no other.
4. Each backend asks the table for the device when it writes an interface name. A table with no mark answers the name itself. A set and a flowtable get each device once, also when two names lead to it.
5. Two names are compared by their devices: `isEnslavedMember` and `interfaceInstanceInfo` ask whether an interface is a member of an instance.

### An absent card

An absent device leaves a set, a flowtable and the members of an instance. A single match compares with a device name that Linux refuses for every device (`/`), and not with an empty one. A packet with no input device is compared as an empty name, so a rule that accepts on an absent card in the chain `output` or `postrouting` would accept what the router itself sends. Both facts are under "Design documents".

### A flowtable and a missing device

Linux refuses a flowtable that names a missing device up to v6.15, and the whole ruleset with it. v6.16 and v7.3 accept it. The facts, each with its versions and how it is known, are rows of the page that "Design documents" cites.

Ze supports kernels that refuse it. The packages are for Debian 12, Ubuntu 24.04, Rocky Linux 9 and Fedora 41, and later ones (`docs/guide/ze-install.md`). The pages give a kernel for two systems: 6.8 for Ubuntu 24.04 (`docs/guide/ubuntu-build-install.md`) and 6.12 for Debian 13 (`docs/guide/vpp.md`). Linux 6.9 is the oldest for VPP alone, which has no flowtable.

So, on every kernel in the same way:

6. For a device of a flowtable, the pass asks after step 2 whether it exists (`iface.GetLink`), and keeps its kernel index in the binding. A device that does not exist is left out, whatever its kind: a card, a PPPoE client whose session is down, a tunnel. When the question cannot be answered, what any running table has for this device stays, and a new device is left out. A configuration with no `interface` block has no interface backend, so the pass loads the default one first, as OSPF does (`iface.EnsureBackend`).
7. The index is compared with the rest of the binding. An older kernel does not put a device back when one with the same name appears. With the name alone the two tables would be equal, and the flowtable would stay without its device.
8. The loss of such a device alone writes nothing. The kernel has taken it out of the flowtable by itself, so the binding keeps the index that it had, and the two tables stay equal. When the table is written for another reason meanwhile, the missing device is left out of what the kernel gets. The device that comes back has another index, and that writes the table.

So a PPPoE session that drops and returns costs one write: the counters of that table start again once, at the return, and not at the loss. This is for a name with no selector. When the card of a `mac match` or an `os-name` goes, the table is written at once, because another card can take its Linux name, and written again when the card comes back.

A flowtable with no device left is accepted. Its connections take the ordinary path through the rules until a device is back.

### The second load

One worker of the firewall engine, which starts with it and stops with it, looks at the devices:

| It looks | Why |
|---|---|
| after `created`, `up` and `down` of an interface | a card came, got another name, or went |
| at the end of each commit, accepted or refused | the firewall can have applied before the interface component published the new selectors, and a refused commit has published the old ones again by then. The `Complete` handler of `registerRestore` wakes the worker, one line, before it looks whether the commit was a restore |
| every 5 seconds | the resolver drops what it knew at the same event, and can do so after this look. The interface component hears of the end of a commit after the firewall, because the plugins are told in the order of their names, and can still change a card then. It also finds the right card after a restore |

A look asks for the devices of the tables that run, and compares them with their binding. A device of a flowtable that is gone counts as the same (step 8). When all are the same it ends, and writes nothing. When one differs it runs one pass of every owner's tables (`ReapplyBackendWithCause`), which binds again. It does not look while tables are queued (`LastQueuedReason`): the pass that ends the queue binds them.

A pass that the dataplane refuses leaves the tables of before, as each pass does. The worker then raises `doctor-firewall-reapply` with a text of its own, which names the interface, and says that its rules still point at the card of before. It tries again after 30 seconds, or at once when a device changes again. The next load that succeeds clears the finding.

At a start, the interfaces are set up in an earlier stage, so the first load finds the cards. At a commit the firewall reads `interface` and runs a pass. When the new selectors are published after it, the rules have the old answer until the commit ends: a name that is new has no selector yet, so its rule is written with the name itself. The look at the end of the commit corrects it.

### On VPP

| Place | Today | After |
|---|---|---|
| `resolveOutsideInterface` (NAT), `resolveVPPInterfaceByMember` (the instance of a port) | The tag, then the name of VPP, both compared with `uplink` | The same lookup with the bound device. An absent device is not found, and the alarm `doctor-firewall-vpp-nat-pending` names `uplink` |
| `natEventFollower.classify` | Compares the name of VPP in an event with `uplink`, so it never sees a port with a `mac match` | Compares with the device, and its alarm names `uplink` |
| `collectTreeEthernetAliases` | Gives back the configured name that `resolveTopologyDevices` took away | The members are names, so it adds the `os-name` beside each, for a rule that is written with it |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Firewall to interface component | In-process call. Both plugins are `RunsInProcessOnly` | Yes: `firewall-follows-mac-match`, and `TestVPPIsAskedForEachInterface` |
| Firewall to kernel, and to VPP | One nftables batch, and the binary API, as today | Yes: `TestBoundNamesReachTheKernelRule`, and `TestVPPFirewallFollowsMACMatchDeployment` |

### Changed-Wire Census

**Search evidence:** `MatchInputInterface`, `MatchOutputInterface`, `SetFieldInputIface`, `Devices` and `Topology` in the Go files of `internal/` outside the tests, and the callers of `ListTables`, on 2027-01-01. Positive control: the search finds `internal/plugins/firewall/nft/lower_linux.go` and the IRR plugin. No message between processes changes: the contribution RPC of a forked plugin carries no mark, so its tables are written as they are. The wire of this table is the model in memory, and the device names that the kernel holds.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Interface name in a firewall table | writer | `internal/component/firewall/policy_group.go` `ResolveInterfaceMatch`, `BuildInterfaceGroupSet`; `internal/component/firewall/config.go` `parseFlowtable`, `networkTopologyFromSections`; `internal/component/firewall/conntrack_zones.go` `vrfZoneSetElements` | names of the configuration | marked, so bound |
| Interface name in a firewall table | writer | `internal/component/firewall/plugins/irr/irr.go` `buildIfaceBindingShapeTables`, `internal/component/firewall/plugins/irr/sets.go` `buildIfaceTables` | `ib.Interface`, a name of the configuration | the second is marked, so bound. The first is for the check of a commit and is never applied |
| Interface name in a firewall table | writer | `internal/plugins/policyroute/translate.go`, `internal/plugins/policyroute/hold.go`, `internal/plugins/policyroute/guard.go`, `internal/plugins/vrrp/ownerfilter.go`, `internal/plugins/vrrp/backupfilter.go`, `internal/plugins/copp/translate.go`, `internal/component/ike/engine/source_guard.go`, `internal/component/gtsm/instance.go`, `internal/component/gtsm/gtsm.go` | devices | not marked, preserved. `A-7` checks each one |
| Interface name in a firewall table | reader | `internal/plugins/firewall/nft/lower_linux.go`, `internal/plugins/firewall/nft/backend_linux.go` `applyFlowtable` | writes the name | asks the table for the device |
| Interface name in a firewall table | reader | `internal/plugins/firewall/vpp/nat_plan.go` `interfaceInstanceInfo`, `internal/plugins/firewall/vpp/backend_linux.go` `interfaceInstanceMap`, `internal/plugins/firewall/vpp/nat_read_linux.go` `resolveOutsideAndAddrs`, `internal/plugins/firewall/vpp/nat_events_linux.go` `classify` | looks a port up, or compares a name | asks the table for the device first |
| Interface name in a firewall table | reader | `internal/plugins/firewall/vpp/verify.go`, `internal/plugins/firewall/vpp/interface_roles.go`, `internal/plugins/firewall/vpp/tree_check.go`, `internal/component/firewall/validate.go` | judges the configuration | preserved: they judge names |
| Interface name in a firewall table | reader | `internal/component/firewall/explain.go`, `internal/component/firewall/cmd/show.go`, `internal/plugins/firewall/nft/cmd_show.go`, `internal/component/web/page_firewall.go` | prints or compares the name of `LastApplied` | preserved: they see the name of the operator |
| Interface name in a firewall table | reader | `internal/component/firewall/equal.go`, `internal/component/firewall/accessor.go` `deepCopyTables`, `internal/component/firewall/registry.go` `mergeSameNameTables` | compares, copies and merges | changes: the mark and the binding go with the table |
| Device name that the kernel holds | writer | `internal/plugins/firewall/nft/lower_linux.go` `lowerIfaceMatch`, `lowerSet`; `internal/plugins/firewall/nft/backend_linux.go` `applyFlowtable` | the batch of a load | changes: the bound device in place of the configured name |
| Device name that the kernel holds | reader | `internal/plugins/firewall/nft/readback_linux.go`, read by `internal/component/firewall/cli/main.go` `cmdShow`, and by the drift checks, which compare no name | prints set elements and flowtable devices | preserved: `ze firewall show` is a view of the kernel, and its help says that it prints the names of the system |

### Integration Points
- `applyMerged` and `TableRestore.Prepare` call the one binding function. After a restore is taken, `LastApplied` holds the bound tables, so the undo of a restore writes the devices of before.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The backend stays the only writer |
| No unintended coupling (components stay isolated) | Yes | The firewall imports the interface component for its resolver. By its import lines, the interface component imports no firewall |
| No duplicated functionality (extends existing, does not recreate) | Yes | One resolver, and `resolveTopologyDevices` goes |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound | N-A | Nothing registers |
| Registration over hardcoding, inbound | Yes | The mark is set by the owner of a table. The registry has no list of owners |

## Risks & Assumptions

The numbers are those of the spec before the split. Those of the other two specs are not used here.

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-3 | A kernel before v6.16 refuses a flowtable that names a missing device, and each supported kernel takes one with no device | The source of Linux, read ("A flowtable and a missing device"). Measured on 7.4 alone, where a missing device is accepted | When an old kernel accepts it too, leaving the device out is harmless. When a kernel refuses an empty flowtable, it and the rule that offloads to it are left out | `TestIntegrationFlowtableWithoutItsCard`, on the kernel of Ze and in the Debian 13 guest (v6.12, `docs/architecture/testing/qemu-integration.md`) | confirmed |
| A-7 | The owners that are not marked hold devices, and not names of the configuration | Reading of the fields that their matches take. Only policy routing was followed to its source | That owner has the same defect | Phase 1 reads each one. One that holds a name sets the mark | confirmed |
| A-8 | The import of the interface component by the firewall makes no cycle | The import lines of `internal/component/iface` name no firewall package | The resolver is registered instead of imported | `go vet` of both packages | confirmed |
| A-10 | The VPP interface backend gives a DPDK port the name of VPP that the firewall then finds | Read: `detailsToInfo` fills `OsName` from the name of VPP, `ResolveDevice` answers it, and both lookups compare that name with the one VPP lists | The lookup takes the index from `ResolveVPPIndex` | `TestVPPFindsThePortOfAMacMatch`, and a run on real VPP | confirmed for AF_PACKET ports |
| A-13 | No table without the mark carries a topology, whose members would then stay names | A search for `Topology` in the other owners found none | That table needs the mark | The search again in phase 2 | confirmed |
| A-17 | No device of Linux has `/` in its name, and a rule that compares with it matches no packet | `dev_valid_name`, read in v5.14 and v7.3 | Another value that the kernel refuses | `TestBoundNamesReachTheKernelRule`, with a packet that the router sends | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The second load compares equal and writes nothing | A card that came back under another name passes what its rule drops | The binding is part of `Table.Equal`, and has its own test |
| R-4 | An error of the interface listing is read as "no card", and a drop rule stops working on a card that is on | A drop counter stops while traffic runs | Only `ErrInterfaceNotFound` means absent. Every other error keeps the device of the running table |
| R-5 | An undo, or a look in the middle of a commit, loads the rules while the candidate names are published | A rule points at the card of the refused configuration | The look at the end of the refused commit finds the right card, and the one every 5 seconds when the end was not heard (AC-21) |
| R-8 | A table that is written again loses its counters | Counters start at 0 after a card returned, and for a flowtable on a PPPoE client once after each new session | Only the tables whose binding changed are written, and the loss of a session writes nothing (step 8). The guide says so |
| R-12 | A device of a flowtable goes between the question and the load, and an old kernel refuses the ruleset | A commit or a start that fails with "no such file or directory" | The time is that of one load. At a commit the operator commits again, and the worker tries again by itself. A start ends, as with every refusal |
| R-13 | The look every 5 seconds lists all interfaces when a card is missing | A load on a router with very many interfaces | Policy routing does the same today. What was found is cached, so a router with all its cards lists nothing |
| R-14 | VPP gives no answer, and a pass waits 10 seconds for each name while it holds `reconcileMu` | A commit that runs into its time limit, with a warning for each interface | The rules go to the same VPP, so the load would fail without these reads too. Each name keeps its device |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A rule matches nothing, as today, or a rule acts on the wrong card |
| How is it reverted? | The commits are reverted. No configuration changes, except a pattern that AC-13 refuses |
| Who else touches this path? | `spec-cards-wait-for-their-rules.md` (the release of a card after the load), `spec-iface-apply-on-device-appear.md` (sets up a card that arrives), `spec-refused-commit-changes-nothing-1-apply-order.md` (the order of sections), `spec-iface-resolution-across-the-plugin-boundary.md` (the resolver) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A configuration with a `mac match` and a rule on that interface, at a start | → | the binding in `applyMerged`, `lowerIfaceMatch` | `test/firewall/firewall-follows-mac-match.ci` |
| A card that arrives under another name | → | the worker, `ReapplyBackendWithCause` | `test/firewall/firewall-card-arrives.ci` |

## Acceptance Criteria

The numbers are shared with the other two specs, so a number has one owner.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `ethernet uplink` with a `mac match`, on a card that Linux names otherwise, and a rule that drops TCP port 23 on `input-interface uplink` | Packets to port 23 that arrive on that card are dropped and counted, and all other packets pass. At a start this holds from the first load. At a commit that adds the entry, or changes its `mac match`, it holds within 1 second after the commit has ended, whichever of the firewall and the interfaces applied first | Port 23 on another card, because the rule names one interface. Until a commit ends, see "Known Limitations" |
| AC-2 | The same entry, used by each of: an output rule, a masquerade, an interface group, a flowtable, a rule on `uplink.100`, a rule on a member of a network instance, a binding of the IRR plugin. On the kernel. On VPP: a masquerade, a port forward, and a member of a network instance | Each one acts on the traffic of that card | A flowtable and a filter rule on an interface on VPP, which are refused as today |
| AC-3 | The card of `uplink` is missing, and a second card that no entry declares has the Linux name `uplink`. One rule accepts on `uplink`, another drops on it, in an input and in an output chain. Then the same with two cards that have the MAC address of `uplink`, at a start | The load succeeds. Neither rule counts a packet of the second card, nor one that the router sends, and every other rule works. `show firewall` lists both rules at their place | Traffic of the second card passes or not by the other rules, as it would with no rule on `uplink` |
| AC-7 | A card of a declared interface arrives while Ze runs, under another Linux name than before | Within 5 seconds the rules act on the new name, with no commit. A table that does not name this interface keeps its counters | The counters of the tables that are written start again. Until the load, packets pass by the other rules (see "Known Limitations") |
| AC-12 | `show firewall ruleset`, `show firewall group`, the counters, `show firewall trace` with `uplink`, the web page and the drift check, with the configuration of AC-1 and AC-2 | Each one prints `uplink`. The trace on `uplink` finds the rule. The drift check finds no drift | A name that no entry declares is shown as it was written. `ze firewall show` runs beside the daemon and prints what the kernel holds: its help says that it gives the names of the system. The log of a failure may add the Linux name |
| AC-13 | A rule with `input-interface "up*"` while `ethernet uplink` has a `mac match` or an `os-name`, and one with `"uplink.*"` while it has a VLAN | The commit is refused. The message names the pattern and `uplink`, says that the pattern is compared with the names of the system, and gives the commands that put `uplink` in an interface group and use that group | `ppp*`, `l2tp*` and every pattern that fits no entry with a selector. They match the sessions that Ze names |
| AC-14 | The interfaces cannot be read for a moment while a pass runs, or a second card with the MAC address of `uplink` appears | The rules keep their devices, and the drop of AC-1 still works on the card that it was on, also when Ze has set that card down and somebody switches it on again | A restart while both cards are there: the rules on `uplink` are absent, as in AC-3 |
| AC-18 | A flowtable on `uplink` and on the PPPoE client `isp`, whose session is down, at a start. Then the session comes up, goes, and comes again. On the kernel of Ze, and on one before v6.16 | The load succeeds, and the flowtable holds the card of `uplink`. Each time the session is up, the flowtable holds `isp` too, within 5 seconds. When the session goes, no table is written and no counter starts again | The counters of that table start again when the session returns. Connections of `isp` take the ordinary path through the rules until then |
| AC-19 | An operator restores a backup on the running router, with a rule on `uplink` in it | From the moment the restored rules are in, they act on the card of `uplink`. When the restore is undone, the rules of before act on it again | none: a restore is one step for the whole ruleset |
| AC-20 | As AC-7, and the kernel refuses the load | The rules of before stay. `ze show warnings` has `doctor-firewall-reapply`, which names `uplink`, the cause and the fix. Ze tries again every 30 seconds, and the warning goes when a load succeeds | Traffic of the new card passes by the other rules until then |
| AC-21 | A commit moves `uplink` to another MAC address, and another part of Ze refuses the commit after the firewall applied | Within 1 second after the refused commit has ended, its undo included, the rules act on the card from before the commit | Until then the rules can follow the card of the refused configuration. When the firewall plugin did not hear of the end, because it was started again meanwhile, its own start binds the names |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Writes a rule on `uplink`, which has a `mac match`, and commits | parser, mark, binding, nftables batch | `test/firewall/firewall-follows-mac-match.ci` |
| 2 | Plugs the card in again | event, worker, binding, load | `test/firewall/firewall-card-arrives.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestTableIsBoundOnceForEachOwner` (`internal/component/firewall`) | Each row of "What the resolver says", for a marked table, AC-14 included. A table with no mark keeps its names | |
| `TestTableEqualSeesTheBinding` | Two tables that differ in the binding alone, or in the index of a flowtable device alone, are not equal. Two that differ in a flowtable device that is gone are equal. A clone and a merge keep the mark and the binding | |
| `TestEveryFirewallLeafFollowsItsInterface` | Each interface setting of the firewall and of the IRR plugin, taken from their YANG: a name with a selector is in the binding. A setting with no case fails the test | |
| `TestPatternOverASelectedInterfaceIsRefused` | AC-13, and that `ppp*` passes | |
| `TestRestoredTablesAreBound` | AC-19, both directions | |
| `TestFirewallLooksAtDevicesAgain` | A look writes nothing when all is the same. It loads after an event, at the end of an accepted and of a refused commit with no tick, after a tick alone, and 30 seconds after a refusal. It loads once for a session that drops and returns. AC-20, AC-21, the time of AC-1 at a commit in which the firewall applies first, and that it ends with the engine | |
| `TestBoundNamesReachTheKernelRule` (`internal/plugins/firewall/nft`, Linux) | AC-2 on the kernel, one case for each form, and the absent card of AC-3 with a packet that arrives and one that the router sends | |
| `TestShowPrintsConfiguredNames` (Linux) | AC-12 | |
| `TestVPPFindsThePortOfAMacMatch` (`internal/plugins/firewall/vpp`) | Each row of "On VPP" | |

### Boundary Tests (numeric inputs)
N-A: the change takes no number.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-follows-mac-match` | `test/firewall/firewall-follows-mac-match.ci` (`needs-linux`) | AC-1, AC-3, AC-12 | |
| `firewall-card-arrives` | `test/firewall/firewall-card-arrives.ci` (`needs-linux`) | AC-7, and AC-18 with a device that the test makes | |
| `firewall-vpp-follows-mac-match` | the folder of the VPP stub tests | AC-2 on VPP | |
| `TestIntegrationFlowtableWithoutItsCard` | `internal/plugins/firewall/nft`, on two kernels (`A-3`) | AC-18 and `A-3`. It runs first, before the phase that rests on it | |

### Interop Tests (Scope: protocol)
N-A: no protocol with a peer changes.

## Subsystems changed
- `internal/component/firewall` - the mark, the binding in the pass and in a restore, the worker, `Table.Equal`, the clone and the merge, the refusal of a pattern, the mark in its IRR plugin, and the help of `ze firewall`. `resolveTopologyDevices` goes
- `internal/plugins/firewall/nft` - interface names from the binding
- `internal/plugins/firewall/vpp` - the bound device in the lookups of a port and in the follower of NAT events

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new setting |
| YANG validation constraints | No | No new leaf |
| YANG custom validators | No | The refusal of a pattern needs the `interface` section, so it is in the verify of the firewall, which reads that root |
| CLI commands/flags | No | None |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | No | `spec-interface-names-are-declared.md` gives these settings their type |
| Functional test for new RPC/API | Yes | `test/firewall/*.ci`, above |
| Pipe completeness | No | The shape of the answers stays |
| Env var registration | No | None |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | A second load that fails: `doctor-firewall-reapply`, at run time, which is registered today. Its description gains this case. A card that is missing has the alarm of `spec-iface-apply-on-device-appear.md`, and here one log line |
| Prometheus counters/metrics | No | `ze_firewall_apply_*` count the extra passes |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | The feature does what its page says already |
| 2 | Config syntax changed? | Yes | `docs/guide/firewall.md`: a pattern over a selected interface is refused |
| 3 | CLI command added/changed? | No | No command changes |
| 4 | API/RPC added/changed? | No | No RPC changes |
| 5 | Plugin added/changed? | No | No plugin is added |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md` |
| 7 | Wire format changed? | No | No packet format changes |
| 8 | Plugin SDK/protocol changed? | No | The contribution RPC stays |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No protocol |
| 10 | Test infrastructure changed? | No | Existing suites |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | The pages were not searched yet. The phase in Public Pages does it |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/README.md` (the binding and the worker), `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (what "equal" compares, and a restore binds too. The rows under "Facts" are written), `docs/architecture/firewall/fw-6-firewall-vpp.md` (the lookups), `docs/architecture/iface/logical-name-resolution.md` (the firewall binds), `docs/architecture/core-design.md` section 19 (the firewall imports the interface component) |
| 13 | Route metadata keys added/changed? | No | No route |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors spec` for this spec at each phase |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Examples with a Linux name belong to `spec-interface-names-are-declared.md`. New examples here use `uplink` and `isp` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/firewall.md`, `features/vpp-firewall-backend.md`, `features/policy-address-group.md` | The tests that reach the real path, and the review of the changed guide. The scope and the level stay | 2, 3, closure |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/firewall.md` | That a rule follows the card, what happens while a card is missing and when it comes, the refused pattern, and the table that calls the members of an interface group "Exact Linux interface names" | 2, 3 |
| User documentation that the table did not name | `docs/guide/configuration.md`, `docs/guide/migrating-from-vyos.md` | That an interface group holds exact Linux names, and how a VyOS rule on an interface converts | 2 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: read at closure. `website/faq/faq.md` has the firewall in a list of experimental areas. `website/use-cases/fttp-cpe/index.md` has rules on a bridge and a PPPoE client, which are their own device | nothing | closure |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: read at closure. `website/compare/nos/security.md` says that a rule can match interface groups, and no page says how a rule finds its card | nothing | closure |
| Wiki (`grep -il "firewall" ../wiki/*.md`) | the pages that follow `docs/guide/firewall.md` | the same as the guide | wiki sync |

## Design presentation

### What changes

The operator writes the name of the interface, and the rule holds for its card:

    interface {
        ethernet uplink {
            mac { match a0:36:9f:12:34:56; }
        }
    }
    firewall {
        table filter {
            family inet;
            chain input {
                type filter; hook input; priority 0; policy accept;
                term no-telnet {
                    when { input-interface uplink; destination-port 23; }
                    then { drop; }
                }
            }
        }
    }

How a load works:

    the rules say uplink --> which card is uplink now? --> Linux or VPP gets the rule
            |                         ^                    with the name of that card
            |                         |
    show says uplink          a card comes, goes, or gets
                              another name: ask again

The new part is small: each firewall table carries a list "`uplink` is this card", made at each load, and a worker looks whether the list is still right.

### Before and after

What is under "before" is by reading, and was not run.

1. A rule on `uplink`, whose card Linux calls something else:

       before   port 23 is open. The rule counts nothing
       after    port 23 is closed on that card, from the end of the commit. show firewall says uplink

2. `uplink` is missing at the load, and there is a rule on it:

       before   the rule matches nothing, or another card that Linux calls uplink
       after    the rule matches nothing. Within 5 seconds after the card comes, the rule acts on it

3. `input-interface "up*"` while `uplink` has a `mac match`:

       before   accepted, and it matches nothing of uplink
       after    refused, with the commands for an interface group

4. A fast path (`flowtable`) on `uplink` and on the PPPoE client `isp`, on a server with an older Linux, while the session of `isp` is down:

       before   Linux refuses all rules, and Ze does not start
       after    Ze starts with all rules. uplink has the fast path, and isp gets it when its session is up

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A list in the kernel for each interface, changed when the card changes | Dropped after Thomas asked how a card would change on a running machine (same record) |
| Rename the card in Linux | Set aside in the same record |
| Write the device into each rule when the configuration is read | `show`, the trace and the web page would print the Linux name, and a card that arrives would need the whole configuration read again |
| Each firewall owner finds its cards, as policy routing does | The same code in the firewall, in the IRR plugin and in both backends |
| A pattern such as `up*` also covers the declared interfaces that fit | It needs a second rule for each pattern, and an answer for a card whose Linux name fits by accident |
| Leave a missing device out of a flowtable only on older kernels | Two ways, and the version of a kernel does not say what its vendor changed. One way works on all |
| Wait for the spec that keeps a card off | A rule on a renamed card matches nothing today. That spec closes a gap of a moment, and its design has open points |

### Documents departed from
none

### Choices for Thomas
none. That a pattern over a selected interface is refused (`C-2`, AC-13) was settled by the main session, and not by words of his: a pattern that silently matches nothing of `uplink` is the defect of this spec again.

## Implementation Steps

1. **Phase: Wiring and the facts (MANDATORY FIRST)** -- the two wiring tests, red. The integration test of `A-3` on both kernels. Read each owner of `A-7`
   - Tests: the Wiring Test table, `TestIntegrationFlowtableWithoutItsCard`
   - Verify: `A-3`, `A-7`, `A-8` are settled, and a broken one goes back to the design before phase 2
2. **Phase: A rule follows its interface** -- the mark, the binding in the pass and in a restore, `Table.Equal`, both backends, the refusal of a pattern. `resolveTopologyDevices` goes
   - Tests: `TestTableIsBoundOnceForEachOwner`, `TestTableEqualSeesTheBinding`, `TestEveryFirewallLeafFollowsItsInterface`, `TestPatternOverASelectedInterfaceIsRefused`, `TestRestoredTablesAreBound`, `TestBoundNamesReachTheKernelRule`, `TestShowPrintsConfiguredNames`, `TestVPPFindsThePortOfAMacMatch`, `firewall-follows-mac-match`, `firewall-vpp-follows-mac-match`
   - Verify: AC-1 without its time at a commit, AC-2, AC-3, AC-12, AC-13, AC-14, AC-19. The refusal of entries without a `mac match` in the arrival spec waits for this phase
3. **Phase: The rules are loaded again when a card changes** -- the worker, its wake at the end of a commit, and its alarm
   - Tests: `TestFirewallLooksAtDevicesAgain`, `firewall-card-arrives`
   - Verify: the time of AC-1 at a commit, AC-7, AC-18, AC-20, AC-21. The guide page is complete

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path |
| Correctness | "Absent" never lowers to the name, to an empty name, or to "no match at all", which would turn a rule on one card into a rule on all |
| Naming | No answer of the daemon shows a Linux name of a declared interface |
| Data flow | The binding is made in one function. No backend calls the resolver |
| Operator errors and doctor codes | The refused pattern carries its fix. The text of a failed second load names the interface, and does not speak of a restart |
| Rule: `ai/rules/goroutine-lifecycle.md` | One worker, which stops with the engine |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Rules that follow their interface, on both planes | The tests of phase 2 |
| Rules that follow a card that changes | `firewall-card-arrives`, seen red with the worker taken out |
| `resolveTopologyDevices` is gone | `grep -rn resolveTopologyDevices internal/` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Another card takes the name | AC-3, for input, output, a group, NAT and a member of an instance |
| A rule on an absent card matches what the router sends | AC-3, in an output chain |
| Fail open | An error that is not "no such card" never takes a device out of a running rule (AC-14) |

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

**The other specs.** `plan/release/fixes/spec-iface-resolution-across-the-plugin-boundary.md` keeps the resolver for plugins in a process of their own, and names this spec for the firewall. `plan/release/fixes/spec-interface-names-are-declared.md` depends on phase 2 here.

**The test for every setting that names an interface.** A test that goes through all such settings belongs in `plan/release/fixes/spec-interface-names-are-declared.md`. That spec gives each setting the type `configured-interface`, and the type gives the test its list. Here the list would cover the firewall alone and look complete. `TestEveryFirewallLeafFollowsItsInterface` covers that part here.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `identity-default-hides-a-mapping.md` | 2026-11-02 | `lowerIfaceMatch` takes the configured name as it is |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One map on the table | A device field on each match, set and flowtable | One place to fill, to compare and to read. Each output keeps the name with no change |
| Only "no such card" ends a rule | Several cards with one MAC address count as missing too | A second card must not open what a rule closes on the first |
| The end of a commit wakes the worker | The look every 5 seconds alone; the signal of `RestoreFollower` | The firewall is told of that end today, so it is one line, and a rule is right when the commit has ended and not up to 5 seconds later. `RestoreFollower` signals after a connection of VPP, and after a pass that left links waiting, which is not each commit. Policy routing looks at this moment too (`endReload`) |
| The look every 5 seconds beside the events | An order between two listeners of one event | One rule covers a restore, an event that comes too early, and a change that comes after the end of a commit. Policy routing has it |
| The loss of a flowtable device writes nothing | One write at the loss and one at the return | The kernel has taken the device out by itself, so the first write would only start the counters again |

## Known Limitations
- Until `plan/release/fixes/spec-cards-wait-for-their-rules.md` lands, a card that arrives is on for a moment before its rules name it: until the worker has loaded them, 5 seconds at most. A start has the gap that it has today: the cards can be on before any rule is loaded.
- When the firewall applies before the interfaces in a commit, the rules are wrong from that moment until the commit ends. A rule on a new `ethernet uplink { mac { match a0:36:9f:12:34:56; } }` misses its card, and matches another card that Linux calls `uplink`. A rule on an entry whose `mac match` changed points at the old card. When the commit is refused, a rule can follow the card of the refused configuration until the undo has ended. The load that corrects this starts when the commit ends. `plan/release/fixes/spec-refused-commit-changes-nothing-1-apply-order.md` is about the order in which the parts of Ze apply.
- After a restart with two cards that have the MAC address of `uplink`, the rules on `uplink` match nothing. Before it, they still held for the first card.
- `ze firewall show` prints the names of the system, because it reads the kernel beside the daemon. `show firewall ruleset` prints the names of the configuration for the members of an interface group, and no interface for a rule.
- The tests on a real VPP use AF_PACKET ports. A PCI card that VPP takes whole was not tested.
- On VPP, a port that arrives late and has a `mac match` gets its rules and no address. `plan/release/fixes/spec-iface-apply-on-device-appear.md` owns the address.
- The refusal of AC-13 reads `input-interface` and `output-interface`. A pattern as the `device` of a flowtable is not judged by it.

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
- [ ] AC-1, AC-2, AC-3, AC-7, AC-12, AC-13, AC-14 and AC-18 to AC-21 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path <dir>/` for each package under "Subsystems changed", and `./le test functional firewall`. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit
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
- `bindTables` (`internal/component/firewall/binding.go`) finds the device of every interface that a marked table names. `applyMerged` and `TableRestore.Prepare` call it. `Table.OnDevices` is what the kernel backend writes (142da5c3ea).
- `findVPPInterface`, `boundDevice` and `setOutsideDevices` (`internal/plugins/firewall/vpp`) use the same device on VPP (142da5c3ea).
- `deviceWorker` (`internal/component/firewall/device_worker.go`) looks after an interface event, at the end of each commit and every 5 seconds, and loads the rules when a device differs (f44e77cce4).
- `refuseSelectedPatterns` refuses a pattern over an interface with a selector at a commit. `reportSelectedPatterns` reports it at a start (142da5c3ea, 659fecd46f).
- The help and the messages ask for an interface of the configuration (0c7f7a0886).
- Tests: bedd524b52 (functional, and the VPP stub), 48429ca419 (real VPP), 1fa84794e0 (the Debian guest), ef3dc3f6b5 (the test binaries of other packages).

### Bugs Found/Fixed
- A rule on a network instance with no member compared with an empty device name, which a packet of the router itself fulfils. It compares with `/` now (`lowerIfaceInclusion`). No test has an instance without a member: `TestBatchHoldsTheDeviceOfAnInterface` and the `sent-absent` case of `TestBoundNamesReachTheKernelRule` cover the value itself.
- `iface.ResolveDevice` answers the configured name when VPP cannot be read, and a deletion by Ze leaves its cache. The firewall asks VPP through `ResolveForBackend` (`TestVPPIsAskedForEachInterface`, `TestInterfaceThatIsGoneLosesItsDevice`).
- The check of AC-13 also ran at a start, and Ze did not enter service (`TestStartReportsAPatternOverASelectedInterface`).

### Documentation Updates
- `docs/architecture/firewall/README.md`, "The device of an interface" and "The rules are loaded again when a device changes", `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/core-design.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/api/process-protocol.md`, `ai/digests/firewall.md`: 142da5c3ea, f44e77cce4 and 659fecd46f.
- `docs/guide/firewall.md` ("The card of an interface", "Interface Wildcard"), `docs/guide/configuration.md`, `docs/guide/migrating-from-vyos.md`: the same commits.
- `docs/functional-tests.md`, `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/interop.md`: bedd524b52, 1fa84794e0, 48429ca419.
- `features/firewall.md` and `features/vpp-firewall-backend.md`: a renewed `Doc review`, in commit A.
- Wiki, until the next sync: the pages that follow `docs/guide/firewall.md` and `docs/guide/configuration.md`, among them `firewall.md`, `address-groups.md`, `configuration-reference.md` and `dataplane-features.md`.

### Deviations from Plan
- A device that cannot be told has a finding of its own, `doctor-firewall-interface-device`. The Integration Checklist planned one log line.
- One call of `bindTables` asks for 10 seconds at most (`bindTimeMax`). "How long the pass can wait" and R-14 say that no limit covers the pass.
- AC-13 at a start: the rule is loaded and reported as `doctor-firewall-interface-pattern`, because a router with no firewall is worse than a rule that matches nothing.
- The loss of a flowtable device runs one pass that writes nothing (step 8 runs none). It marks the device as gone, so a device that returns with the same index is written again.
- A look that an event starts waits 1 second after the one before it. The worker does not look while VPP makes its interfaces again (`SettlingBackend`).
- After a load that got no answer, or that lost the rules, Ze loads them again also when the card of before is back.
- The members of an instance are in the binding of a kernel table only when one of its rules reads them.
- The work also reached `internal/core/policygroup`, `internal/component/policy/yang` and `internal/plugins/container/network` (texts), and the test tools in `internal/test` and `internal/le/test`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | AC-13 was checked where a start reads the configuration too | A start that refuses one rule leaves the router out of service | after phase 3 landed | fixed in 659fecd46f |
| approach | The firewall began to use the interface component, and test binaries of other packages had no interface backend | Each test binary that loads a configuration has to link one | red tests of `config`, `rpki` and `rs` | fixed in ef3dc3f6b5 |
| approach | "Public Pages" said that no page under `features/` is about the firewall | `features/firewall.md` exists | the closure, with `./le doc pages list` | the table is corrected, and the review of the page is renewed |
| approach | AC-13 was planned with unit tests alone, which hand the `interface` section to the check | The check passes when the section is missing, so a test has to come through the command | the closure review | `test/parse/firewall-pattern-over-an-interface.ci` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| A rule on a declared interface follows its card | Done | `internal/component/firewall/binding.go` `bindTables` | On the kernel and on VPP |
| Ze finds the card when it loads the rules | Done | `internal/component/firewall/registry.go` `applyMerged`, `internal/component/firewall/restore.go` `TableRestore.Prepare` | |
| Ze loads the rules again when a card arrives | Done | `internal/component/firewall/device_worker.go` `deviceWorker.look` | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `firewall-follows-mac-match` at a start, `TestEndOfACommitLoadsTheRules` at a commit | No test measures the 1 second. The look comes from the end of the commit with no rest before it, and the test has no tick and no event |
| AC-2 | Done | `TestBoundNamesReachTheKernelRule`, `TestEveryFirewallLeafFollowsItsInterface`, `TestVPPFirewallFollowsMACMatchDeployment` | The IRR binding is judged by the table that the backend gets, and not with packets |
| AC-3 | Done | `firewall-follows-mac-match`, `TestBoundNamesReachTheKernelRule`, `TestTableIsBoundOnceForEachOwner` | Two cards at a start: the unit test alone |
| AC-7 | Done | `firewall-card-arrives`, `firewall-vpp-card-arrives`, `TestVPPFirewallCardArrivesDeployment` | |
| AC-12 | Done | `TestShowPrintsConfiguredNames`, and steps 17 to 19 of `firewall-follows-mac-match` | The web page by reading: it reads `LastApplied`, which keeps the names |
| AC-13 | Done | `TestPatternOverASelectedInterfaceIsRefused`, `TestStartReportsAPatternOverASelectedInterface` | `test/parse/firewall-pattern-over-an-interface.ci` goes through `ze config validate`. No test makes a commit |
| AC-14 | Done | `TestTableIsBoundOnceForEachOwner`, `TestLookReportsWhatItCannotTell` | |
| AC-18 | Done | `TestFlowtableFollowsTheLifeOfADevice`, `TestLookLoadsOnceForASessionThatReturns`, `firewall-card-arrives`, `TestIntegrationFlowtableWithoutItsCard` | On a kernel before v6.16 the last test alone ran. A dummy device stands for the PPPoE client |
| AC-19 | Done | `TestRestoredTablesAreBound` | With a backend that records |
| AC-20 | Done | `TestRefusedLoadIsAFindingAndIsTriedAgain` | |
| AC-21 | Done | `TestEndOfACommitLoadsTheRules`, its refused case | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestTableIsBoundOnceForEachOwner`, `TestTableEqualSeesTheBinding`, `TestPatternOverASelectedInterfaceIsRefused`, `TestRestoredTablesAreBound` | Done | `internal/component/firewall/binding_test.go` | |
| `TestEveryFirewallLeafFollowsItsInterface` | Done | `internal/component/firewall/plugins/irr/interface_leaves_test.go` | |
| `TestFirewallLooksAtDevicesAgain` | Changed | `internal/component/firewall/device_worker_test.go` | Split into one test for each question |
| `TestBoundNamesReachTheKernelRule` | Done | `internal/plugins/firewall/nft/binding_integration_linux_test.go` | |
| `TestShowPrintsConfiguredNames` | Done | `internal/plugins/firewall/nft/binding_linux_test.go` | |
| `TestVPPFindsThePortOfAMacMatch` | Done | `internal/plugins/firewall/vpp/binding_linux_test.go` | |
| `firewall-follows-mac-match`, `firewall-card-arrives` | Done | `test/firewall/` | |
| `firewall-vpp-follows-mac-match` | Done | `test/vpp/` | `firewall-vpp-card-arrives` was added |
| `TestIntegrationFlowtableWithoutItsCard` | Done | `internal/plugins/firewall/nft/flowtable_device_integration_linux_test.go` | On 6.12, 6.18 and 7.4 |
| `firewall-pattern-over-an-interface` | Added | `test/parse/` | The closure review asked for it |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/firewall` | Done | `resolveTopologyDevices` is gone |
| `internal/plugins/firewall/nft` | Done | |
| `internal/plugins/firewall/vpp` | Done | |

### Audit Summary
- **Total items:** 3 requirements, 11 acceptance criteria, 13 tests, 3 directories
- **Done:** all but the one below
- **Partial:** none
- **Skipped:** none
- **Changed:** `TestFirewallLooksAtDevicesAgain` is several tests

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A rule on a declared interface follows the card, whatever the system calls it | functional, on Linux 7.4.0-ze | `firewall-follows-mac-match`: Linux calls the card `enp3s0`, telnet to it gets no answer, and the counter of the rule is not zero. 80 of 80 runs. Telnet passed before the change (commit message of 142da5c3ea) |
| The same on VPP | deployment, on VPP v26.06 | `TestVPPFirewallFollowsMACMatchDeployment`: a masquerade, a port forward and a filter act on the ports with the MAC addresses, while VPP gives their names to other ports. The main session reports it green, and red when `bindTables` gets nil in place of the tables |
| Nothing else of the firewall changed | functional, on Linux 7.4.0-ze | Each of the 58 tests of `test/firewall`, run one by one on 2027-01-02: 58 passed, 0 skipped |
| The rules are loaded again when a card arrives | functional | `firewall-card-arrives`: the card comes back as `enp9s0`, and the rule names it within 5 seconds with no commit. 80 of 80 runs. `TestVPPFirewallCardArrivesDeployment` on a real VPP, reported by the main session |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| A card stays off until its rules are in | Split from this spec on 2027-01-01 | `plan/release/fixes/spec-cards-wait-for-their-rules.md` |
| A rule on an address list that was never stored | Split from this spec on 2027-01-01 | `plan/release/fixes/spec-firewall-address-list-never-stored.md` |
| The address of a port of VPP that arrives late and has a `mac match` | It is the work of the interface component | `plan/release/fixes/spec-iface-apply-on-device-appear.md` |
| A rule or a zone with a name of the operating system | It needs the type of each setting | `plan/release/fixes/spec-interface-names-are-declared.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | written by `./le spec review record`, verdict CLEAN, before commit A |
| `./le spec review check` | run on the files of commit A |
| Rounds | 3 |
| Reviewer lenses used | logic and wiring; security and fail-open paths; tests, documents and style. Independent agents reviewed phases 2 and 3 before this |

### Run 1 (closing agent, over the nine commits)
0 BLOCKER, 1 ISSUE. The style pass ran over the new Go files and found nothing.

| # | Severity | Finding |
|---|----------|---------|
| test-1 | ISSUE | No test brings a pattern over an interface with a selector through `ze config validate` or a commit. `refuseSelectedPatterns` passes when it gets no `interface` section, and the unit test gives it one by hand. By reading, the section does arrive: `ConfigReads` in `internal/component/firewall/register.go` names it, and `VerifyPluginConfigMapTransition` (`internal/component/config/plugin_verify.go`) delivers it |
| code-1 | NOTE | A pattern as the `device` of a flowtable over an interface with a selector is accepted, and takes no packet of that interface. AC-13 is about rules |
| docs-1 | NOTE | Two examples of `docs/guide/firewall.md` use `eth0`. `plan/release/fixes/spec-interface-names-are-declared.md` owns them |

### Run 2 (an independent reader, over the new test, the record and the news fragment)
0 BLOCKER, 1 ISSUE. test-1 is resolved: the refused half needs the `interface` section at `parseAndVerifyFirewallSections`, and the accepted half loads the form that the refusal gives.

| # | Severity | Finding |
|---|----------|---------|
| frag-1 | ISSUE | The news fragment said that a chain with `policy drop` was not exposed. It was, when a later rule of the chain accepts those packets |
| frag-2 | NOTE | The fragment said that a commit refuses a pattern. It refuses a rule on a pattern |
| frag-3 | NOTE | The fragment read as if filter rules and fast paths held on VPP too |
| rec-1 | NOTE | The record still called the new test a draft |
| rec-2 | NOTE | The guide, the page of the firewall and this spec said that `show firewall ruleset` prints the interface of a rule. It prints the members of an interface group |

### Run 3 (the same reader, over the corrected texts)
0 BLOCKER, 0 ISSUE. test-1, frag-1, frag-2, frag-3 and rec-2 are resolved. CLEAN.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| test-1 | ISSUE | AC-13 has no test from its entry point | `internal/component/firewall/validate_interface_pattern.go` `refuseSelectedPatterns` | `test/parse/firewall-pattern-over-an-interface.ci`: green, red without the check, green again, 80 of 80 |
| frag-1 | ISSUE | The exposure was told too small | `website/changes/fragments/firewall-follows-the-interface-name.md` | The sentence names the chain in which no later rule accepts the packets |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/firewall/binding.go`, `binding_report.go`, `device_worker.go`, `validate_interface_pattern.go` | Yes | `ls`: 15K, 5.5K, 13K, 4.4K |
| `internal/component/firewall/binding_test.go`, `device_worker_test.go`, `plugins/irr/interface_leaves_test.go` | Yes | `ls`: 29K, 21K, 4.8K |
| `internal/plugins/firewall/nft/binding_integration_linux_test.go`, `binding_linux_test.go`, `flowtable_device_integration_linux_test.go` | Yes | `ls`: 9.5K, 4.0K, 4.9K |
| `internal/plugins/firewall/vpp/binding_linux_test.go`, `settled_linux_test.go` | Yes | `ls`: 5.3K, 2.5K |
| `test/firewall/firewall-follows-mac-match.ci`, `firewall-card-arrives.ci` | Yes | `ls`: 6.9K, 7.3K |
| `test/vpp/firewall-vpp-follows-mac-match.ci`, `firewall-vpp-card-arrives.ci` | Yes | `ls`: 2.2K, 2.1K |
| `internal/test/fixture/vpp_fixture_firewall_mac_match.go` and its test, `internal/test/vppstub/vppstub_port_log_test.go` | Yes | `ls`: 11K, 3.8K, 2.3K |
| `internal/le/test/deployment/vppfirewall_mac_match_integration_linux_test.go`, `vppfirewall_mac_match_checksum_integration_linux_test.go` | Yes | `ls`: 20K, 2.7K |
| `iface_backend_test.go` in `internal/component/config`, `internal/component/bgp/plugins/rpki` and `internal/component/bgp/plugins/rs` | Yes | `ls`: 477, 402 and 400 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | The rule acts on the card at a start and after a commit | Stress log: `firewall-follows-mac-match` completed=80, result 0. Guest log: `--- PASS: TestEndOfACommitLoadsTheRules`, both cases |
| AC-2 | Each form acts on the card | Guest log: `--- PASS: TestBoundNamesReachTheKernelRule`, `--- PASS: TestVPPFindsThePortOfAMacMatch`. The run on VPP v26.06 is reported by the main session |
| AC-3 | A missing card matches nothing | `TestBoundNamesReachTheKernelRule` requires 0 for `in-absent`, `out-absent` and `sent-absent`, and passed. Steps 14 and 15 of `firewall-follows-mac-match` |
| AC-7 | The rules follow a card that arrives | Stress logs: `firewall-card-arrives` and `firewall-vpp-card-arrives` completed=80, result 0 |
| AC-12 | Each answer prints `uplink` | Guest log: `--- PASS: TestShowPrintsConfiguredNames`. `collectTables` in `internal/component/web/page_firewall.go` reads `firewall.LastApplied` |
| AC-13 | The pattern is refused | Guest log: `--- PASS: TestPatternOverASelectedInterfaceIsRefused`. `firewall-pattern-over-an-interface` passed 80 of 80 runs under load. Without the call of `refuseSelectedPatterns` it failed: "seq 1: expected exit code 1, got 0" |
| AC-14 | A second card moves no rule | Guest log: `--- PASS: TestTableIsBoundOnceForEachOwner` |
| AC-18 | A flowtable leaves out a missing device and gets it back | Guest log: `--- PASS: TestLookLoadsOnceForASessionThatReturns`. Debian log: 6.12.122 accepts a flowtable with no device and refuses a missing one |
| AC-19 | A restore is bound in both directions | Guest log: `--- PASS: TestRestoredTablesAreBound`, `undone` and `taken` |
| AC-20 | A refused load is a finding, and is tried again | Guest log: `--- PASS: TestRefusedLoadIsAFindingAndIsTriedAgain` |
| AC-21 | A refused commit ends on the card of before | Guest log: `--- PASS: TestEndOfACommitLoadsTheRules/refused` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| A configuration with a `mac match`, at a start | `test/firewall/firewall-follows-mac-match.ci` | Read: `ze start`, a connection from another namespace to port 23 and one to port 24, then the ruleset of the kernel |
| A card that arrives under another name | `test/firewall/firewall-card-arrives.ci` | Read: the test makes the card after `ze start`, deletes it, and makes it again as `enp9s0`. No step commits |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-3 | confirmed | `TestIntegrationFlowtableWithoutItsCard`: 6.12.122 refuses a missing device with ENOENT and accepts no device. 6.18.58 accepts both (logs read). 7.4.0-ze accepts both, as the main session reports |
| A-7 | confirmed | Policy routing and VRRP resolve each name first. Control-plane protection and GTSM name VRF devices. The rule of GTSM for a link-local peer takes the zone of the address, which is a name of the kernel, and `spec-interface-names-are-declared` owns that form |
| A-8 | confirmed | Both packages are built and tested together on Linux |
| A-10 | confirmed | `TestVPPFirewallFollowsMACMatchDeployment` on VPP v26.06, with AF_PACKET ports. No PCI card was tested |
| A-13 | confirmed | A search for `Topology` in the unmarked owners finds no firewall table. The conntrack zones have the mark (`TestMembersAreBoundWhereTheyAreRead`) |
| A-17 | confirmed | `TestBoundNamesReachTheKernelRule` passed, and requires 0 packets for `in-absent`, `out-absent` and `sent-absent` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| The guide: 5 seconds, 1 second after a commit, the three states of a card | `deviceLookInterval`, `lookAfterCommit`, `tableBinder.ask` | Yes, by reading |
| The guide: the refused pattern and its commands | `refuseSelectedPattern`, `reportSelectedPatterns` | Yes |
| The README: the table of what follows a failed load | `heldAfter`, `refusedLoad.waits`, `refusedLoad.owesLoad` | Yes |
| The VPP page: a port is found by the name of VPP, then by the tag | `findVPPInterface` | Yes |
| No page for commands, metrics or RFC | The diff adds no command, no metric and no protocol behavior | Yes |

## Core Insight

The name that an operator wrote stays in the model, and the device is a separate fact that is found at each load and compared with the rest. Every output keeps the name of the operator for free, and a changed card is an ordinary difference between two tables.
