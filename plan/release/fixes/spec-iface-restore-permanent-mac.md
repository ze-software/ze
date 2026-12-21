# Spec: iface-restore-permanent-mac

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | Removing `mac address` leaves the configured MAC on the NIC until reboot: accepted config whose removal has no effect is incorrect shipped behavior |
| RFC gaps | - |
| Depends | - |
| Phase | 3/3 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

When the operator deletes `interface ethernet <name> mac address`, or deletes the
whole ethernet entry, the NIC keeps the MAC that Ze set until reboot. The same
applies when a bond member is released with a non-permanent MAC or when a
virtual/VPP interface without `IFLA_PERM_ADDRESS` loses its `mac address` leaf.

The goal: when `mac address` is removed, an ethernet entry is deleted, or a bond
member is released, restore the device's own address (`IFLA_PERM_ADDRESS` when
reported by the backend, or a persisted boot-scoped pre-override snapshot when
absent, as on Linux veths and VPP interfaces).

Found by comparing recent VyOS fixes against Ze (VyOS T3871, commit
`2b6a744cc` in `vyos-1x`: restore the address the card came with, not the one
currently on it). Also closes the AC-9 permanent-MAC restoration handoff from
`spec-iface-bond-lacp`.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide registration, process-boundary, and persistent-state contracts
  → Constraint: persist runtime state through SDK `StateGet`/`StatePut` backed by a registered key in `pkg/zefs/keys.go`, never `os.WriteFile`; an external plugin process has no direct store
- [ ] `docs/architecture/iface/logical-name-resolution.md` - apply-path device binding once per apply
  → Constraint: the restore acts on the device `previous.bindDevices(infos)` bound to (never the logical name) so selector re-points restore the previously overridden device
- [ ] `docs/architecture/zefs-format.md` and `docs/architecture/storage-backends.md` - ZeFS key registry and Linux `boot_id` scoping
  → Decision: Linux `/proc/sys/kernel/random/boot_id` changes on every boot, so binding pre-override snapshots to `boot-id` discards stale pre-reboot entries rather than overwriting post-reboot kernel MACs
- [ ] `docs/features/interfaces.md` - declarative interface mutation model
  → Decision: MAC address changes and removals remain declarative through config edit and `commit`; no `request interface` mutation command is added

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/iface/config_apply.go` (`applyConfigPass`, Phase 2 lines ~1545–1566, `applyAndPublish`) - calls `b.SetMACAddress(device, e.MACAddress)` through `applyBackendStep` only when `e.MACAddress != ""`; its undo puts back `oldMAC` read right before writing. Nothing runs when `e.MACAddress` becomes empty, when the ethernet entry is deleted, or on startup after an offline removal
- [ ] `internal/component/iface/config_bond_apply.go` (`releaseRemovedAggregatorMembers`) - releases removed bond and bridge members via `BondDelMember` / `BridgeDelPort`, without verifying or restoring a released member's permanent or pre-override MAC
- [ ] `internal/component/iface/iface.go` (`InterfaceInfo.PermanentMAC`) - populated from `IFLA_PERM_ADDRESS` on Linux netlink (`internal/plugins/iface/netlink/show_linux.go`) and empty on Linux virtual devices (such as veths)
- [ ] `internal/plugins/iface/vpp/query.go` (`ListInterfaces`, `GetInterface`, `GetLink`, `SetMACAddress`) - VPP `SwInterfaceDetails` exposes only `L2Address` and carries no separate permanent MAC field, so `PermanentMAC` is always empty on VPP
- [ ] `internal/plugins/iface/netlink/bond_linux.go` (`BondDelMember`) - calls `netlink.LinkSetNoMaster(port)` and returns without restoring permanent MAC
- [ ] `internal/component/iface/backend.go` (`Backend.SetMACAddress`) - single write path across kernel and VPP
- [ ] `internal/plugins/traffic/netlink/snapshot_linux.go` (`currentBootID`, `loadTCSnapshots`, `saveTCSnapshots`) - existing pattern storing boot-scoped original device state in ZeFS under `zefs.KeyTrafficTCSnapshot`
- [ ] `pkg/zefs/keys.go` - centralized runtime state key declarations; no interface original-MAC key exists yet
- [ ] `internal/component/iface/register.go` (`init`, `OnConfigure`, reload rollback) - `iface` runs as a plugin with `sdk.Plugin` access to `StateGet`/`StatePut`; currently registers no state key grant

**Behavior to preserve:**
- An explicit `mac address` is still written only when it differs from the device's current MAC, and a failed commit rolls it back via `applyBackendStep`.
- Changing `mac address` from A to B keeps writing B directly without flashing through the permanent MAC.
- Devices with no permanent MAC whose MAC Ze never changed are never touched when deleted or released.
- `mac match` continues resolving hardware devices by `PermanentMAC`.

**Behavior to change:**
- Before Ze overrides a device's MAC for the first time on a device without `PermanentMAC` (Linux veths and VPP interfaces), record the pre-override MAC and current `boot-id` under `meta/iface/original-mac` (`zefs.KeyIfaceOriginalMAC`).
- When `mac address` is removed from an ethernet entry, when the whole ethernet entry is deleted, or when a bond member is released with a non-original MAC, restore `PermanentMAC` (when non-empty) or the matching-`boot-id` snapshot MAC as a journaled `applyBackendStep`.
- On startup (when `previous == nil`), restore any device present in the snapshot store for the current `boot-id` that no longer carries an explicit `mac address` in the config, and prune stale entries from prior boots.
- Remove a device's snapshot entry once its original MAC is restored (or when the snapshot store detects a different `boot-id`).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Permanent address read | `internal/component/iface/iface.go` (`InterfaceInfo.PermanentMAC`) | Carries `IFLA_PERM_ADDRESS` for links that report one (empty on veths and VPP) | Extends: primary target value to restore when present |
| Per-step rollback journal | `internal/component/iface/config_apply.go` (`applyBackendStep`) | Records an undo closure for each backend write inside one apply | Extends: MAC restore runs as a journaled `applyBackendStep` so a later commit failure restores the overridden MAC |
| Previous-config device binding | `internal/component/iface/config_apply.go` (`bindDevices`, `applyAndPublish`) | Maps previous-config logical names to the physical devices they configured | Extends: identifies the exact device whose `mac address` leaf or entry was removed |
| MAC write | `internal/component/iface/backend.go` (`Backend.SetMACAddress`) | Writes L2 address on both kernel and VPP backends | Does not replace: reused directly with no new backend method |
| Boot-scoped ZeFS snapshot | `pkg/zefs/keys.go` (`KeyTrafficTCSnapshot`), `internal/plugins/traffic/netlink/snapshot_linux.go` (`currentBootID`, `loadTCSnapshots`, `saveTCSnapshots`) | Persists original kernel qdisc state scoped by Linux `/proc/sys/kernel/random/boot_id` | Extends pattern: adds `zefs.KeyIfaceOriginalMAC` (`meta/iface/original-mac`) accessed via SDK `StateGet`/`StatePut` for process-boundary safety |
| Aggregator member release | `internal/component/iface/config_bond_apply.go` (`releaseRemovedAggregatorMembers`) | Releases removed bond and bridge members before enslaving new ones | Extends: restores permanent or snapshot MAC for released bond members when current MAC differs (closes AC-9 from `spec-iface-bond-lacp`) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| docs/architecture/iface/logical-name-resolution.md | The config apply path translates, and does not go through the resolver | Required Reading | "The prune step resolves the PREVIOUS config with the previous config's own selectors, so it names the devices that config actually made." | agrees | Restore resolves removed `mac address` leaves and deleted ethernet entries through `previous.bindDevices(infos)`, never logical names |
| docs/architecture/storage-backends.md | Facts | Required Reading | "Linux exposes `/proc/sys/kernel/random/boot_id`, a read-only random string the running kernel generates once, so a value that differs from a recorded one shows the kernel has booted again since the record was written." | agrees | Pre-override MAC snapshots store `boot-id` and discard stale entries after a reboot |
| docs/features/interfaces.md | Design decisions | `internal/component/iface` | "`ze init` claims every discovered device by default, including the ones another program owns. `ze init --confirm` asks about each discovered device and writes only the ones the operator confirms" | agrees | Unchanged `ze init` discovery behavior |
| docs/features/interfaces.md | Design decisions | `internal/component/iface` | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`. Anything else, an empty line included, is not accepted, and the same device is asked again" | agrees | Unchanged `ze init --confirm` behavior |
| docs/features/interfaces.md | Design decisions | `internal/component/iface` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` mutation command (`migrate`, `up`, `down`, `mtu`, `mac`) or `MigrateInterface` RPC exists" | agrees | Restoring the permanent/original MAC happens purely via declarative config edits (`delete ... mac address` or entry removal) and `commit` |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | MAC restore uses `Backend.SetMACAddress` on whichever backend (`kernel` or `vpp`) is active; no kernel-only feature runs on VPP |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Narrowed by 2026-11-26 always-starts row; unrelated to MAC restoration |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Unrelated firewall verifier rule; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | No backend selector name added or changed |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "standard last-write-wins folding while the auto-appended trailing `next-hop:auto`" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Unrelated BGP policy; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "published through one queryable implied-filter seam" | agrees | Unrelated BGP implied-filter seam; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | A missing or corrupt original-MAC snapshot logs a warning and never prevents `ze start` |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "superseded for the start: ze starts, that feature stays off, and `ze doctor` reports" | agrees | Unrelated non-essential start-time mismatch rule |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | Interface plugin failure handling stays unchanged |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Superseded by 2026-12-14 row; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "ze keeps only the management plane running" | agrees | Superseded by 2026-12-14 row; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30" | agrees | Uses existing interface plugin failure handling unchanged |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "reaches the peers without the reactor lock `r.mu`" | agrees | Unrelated BGP reactor lock; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "choose their peers under the lock, release it, and then write" | agrees | Unrelated BGP reactor lock; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "incomplete BGP peer definition, an undecodable peer family or a dynamic group" | agrees | Unrelated BGP peer failures; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "accepted configuration commit retries every BGP neighbour" | agrees | Unrelated BGP peer retry; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "`source-address` and `destination-address` are leaf-lists" | agrees | Unrelated firewall leaf-lists; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Unrelated MPLS/FIB routing; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "built-in `admin` and `read-only` authorization profiles" | agrees | Unrelated authz profiles; untouched |
| docs/architecture/core-design.md | Design decisions | `internal/component/iface` | "BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | Unrelated BGP prefix-list; untouched |
| docs/architecture/plugin/plugin-system.md | Design decisions | `internal/component/iface` | "starts each declared external program in query mode, never its run loop" | agrees | No external plugin query-mode change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 on `docs/architecture/api/commands.md` | "The pipe wins: a command path names the subject and stops; scope" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 on `docs/architecture/api/commands.md` | "A pipe operation works on the answer of the command before it. It may" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 on `docs/architecture/api/commands.md` | "When BGP graceful restart is enabled, reserve storage for its restart" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 on `docs/architecture/api/commands.md` | "In `\| text` and `\| table` output, a record holding scalar keys beside a" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 on `docs/architecture/api/commands.md` | "`show bgp peer` and `show bgp family` are retired into `show bgp` (`\| limit peer <sel>`, `\| limit family <afi/safi>`, `\| peers`), so BGP peer `capabilities` and" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 on `docs/architecture/api/commands.md` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP" | agrees | MAC restoration happens purely via declarative config edits and `commit`; no `request interface` mutation command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 on `docs/architecture/api/commands.md` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they" | agrees | Shell `ze interface up/down/mtu/mac` stay unchanged; CLI remains declarative |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 on `docs/architecture/api/commands.md` | "Each operational subject owns one rich, logically nested data tree. Its" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 on `docs/architecture/api/commands.md` | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 on `docs/architecture/api/commands.md` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 on `docs/architecture/api/commands.md` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 on `docs/architecture/api/commands.md` | "`peer` vs `address` field names across all five `show bgp` peer-row" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 on `docs/architecture/api/commands.md` | "Uniform route payload shape and pipe lookup: every BGP route row, `\| best` included, is one row" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 on `docs/architecture/api/commands.md` | "Every command that has `\| limit` keys declares one default selector: one" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 on `docs/architecture/api/commands.md` | "When the one word typed after a command names a view that command" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 on `docs/architecture/api/commands.md` | "A word left over after a command's declared grammar, and after the" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 on `docs/architecture/api/commands.md` | "Every command declares, for each of its `\| limit` keys, the type of the" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 on `docs/architecture/api/commands.md` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 on `docs/architecture/api/commands.md` | "Before the first release Ze owes no backward compatibility to its own" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 on `docs/architecture/api/commands.md` | "A command may not register a view (a pipe operation or a pipe alias of" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 on `docs/architecture/api/commands.md` | "A configured object whose name is the word of a child command, below a" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/api/commands.md` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/api/commands.md` | "`\| limit` is pre-processing: it narrows the command's own data, in the" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 on `docs/architecture/api/commands.md` | "The BGP peers are their own subject, `show bgp peer`, singular as every" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 on `docs/architecture/api/commands.md` | "`show bgp peer` answers the peer rows themselves, a list, not the overview" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 on `docs/architecture/api/commands.md` | "`show bgp \| summary` answers the BGP summary as the summary command of" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 on `docs/architecture/api/commands.md` | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 on `docs/architecture/api/commands.md` | "A transition row of `show bgp peer \| history` names the configured peer" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 on `docs/architecture/api/commands.md` | "Every operational JSON key and every displayed CLI table heading is plain" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 on `docs/architecture/api/commands.md` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 on `docs/architecture/api/commands.md` | "Thomas said (voice-transcribed) “we also want to be able to filter per the" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 on `docs/architecture/api/commands.md` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 on `docs/architecture/api/commands.md` | "On `show bgp peer`, `name` selects a configured name only. A remote" | agrees | Unrelated CLI command/pipe/BGP display rule |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 on `docs/architecture/api/process-protocol.md` | "Every engine operation names the message it carries or `none` with a" | agrees | No engine operation, event queue, plugin boot policy, or ExaBGP AS_SET grant changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 on `docs/architecture/api/process-protocol.md` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No engine operation, event queue, plugin boot policy, or ExaBGP AS_SET grant changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 on `docs/architecture/api/process-protocol.md` | "At boot, a plugin that only an optional dependency edge loads (one the" | agrees | No engine operation, event queue, plugin boot policy, or ExaBGP AS_SET grant changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 on `docs/architecture/api/process-protocol.md` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No engine operation, event queue, plugin boot policy, or ExaBGP AS_SET grant changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 on `docs/architecture/config/yang-config-design.md` | "we should use/store the hash of the yang we pre-compiled and check against" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 on `docs/architecture/config/yang-config-design.md` | "A fresh download generates the built-in YANG cache on its first build. Git" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 on `docs/architecture/config/yang-config-design.md` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 on `docs/architecture/config/yang-config-design.md` | "The settings a client gives feature X (the BFD timers or the BFD profile a" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 on `docs/architecture/config/yang-config-design.md` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 on `docs/architecture/config/yang-config-design.md` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 on `docs/architecture/config/yang-config-design.md` | "A session editor (SSH, attached console) offers adoption when it opens: it" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 on `docs/architecture/config/yang-config-design.md` | "The adoption offer is by identity (account and origin). It does not check" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 on `docs/architecture/config/yang-config-design.md` | "Adopting requires the `config set` permission, the one typing the same" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 on `docs/architecture/config/yang-config-design.md` | "Only the sessions of the same user and the same origin are offered for" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 on `docs/architecture/config/yang-config-design.md` | "The config editor's session verbs are verb first: `show sessions` lists" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 on `docs/architecture/config/yang-config-design.md` | "The allow and deny source lists of a service are checked by the service" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 on `docs/architecture/config/yang-config-design.md` | "WireGuard, whose socket the kernel holds, offers the same allow and deny" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 on `docs/architecture/config/yang-config-design.md` | "`policy { address-group <name> }` is Ze's one named list of addresses and" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 on `docs/architecture/config/yang-config-design.md` | "Refuse the commit: a deny, drop or reject rule that names an empty address" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 on `docs/architecture/config/yang-config-design.md` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 on `docs/architecture/config/yang-config-design.md` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 on `docs/architecture/config/yang-config-design.md` | "The row above that begins "One keyword, `none`" is superseded where it" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "Every named definition a config references by `@name` lives under" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "An address group names each source of its members by the form of its" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "A list may name a defined empty group alongside other members. With" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "A nonempty group with no address of the table’s family is refused even" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "The longest matching prefix wins across service `allow-from` and" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "Equal-length matches on both service lists deny access. This applies to" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "A management access change that would lock out the committing session" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "Investigate chained set lookups and XFRM marks before setting any" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "An address group has at most one membership source among `cidr`, `dns`" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "Use the group-level `invert yes` modifier for the complement of" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 on `docs/architecture/config/yang-config-design.md` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 on `docs/architecture/config/yang-config-design.md` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 on `docs/architecture/config/yang-config-design.md` | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }` beside" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 on `docs/architecture/config/yang-config-design.md` | "Add `external` as a 6th mutually exclusive firewall-augmented membership" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 on `docs/architecture/config/yang-config-design.md` | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | No YANG schema, policy group, session verb, or config editor behavior changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 on `docs/architecture/fleet-config.md` | "A reload that changes the certificate a serving hub's managed listener" | agrees | Unrelated fleet managed-config listener or offline web editing rule |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 on `docs/architecture/fleet-config.md` | "Thomas chose “Allow first provisioning and later edits from the device’s" | agrees | Unrelated fleet managed-config listener or offline web editing rule |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "Ze refuses to run VPP unmanaged. When VPP is external, the operator" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "Ze knows how to manage and restart an external VPP: through a systemd" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "After a failure, when the VPP process is alive, forwarding continued, and" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "One timer: the alive test and the loss declaration use the same time, and" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "As soon as a loss is declared, Ze makes sure the process is terminal (kill" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | ""Recovered" has exactly two forms. (1) Inside the single timer Ze" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "systemd configuration: Ze cannot be sure that an OS update will not change" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "Two limits. The alive test and the loss declaration use the same time: a" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "Form (1) adopts on the presence of data ("We should take the presence of" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "A recovery deadline and a crash-loop limit (N restarts inside a window)" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "After a withdrawal Ze keeps retrying recovery with a growing backoff. When" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | "A process on VPP's API socket whose pidfd does not resolve to the" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 on `docs/research/vpp-deployment-reference.md` | "Ze's own VPP build is always installed with Ze: no installation of Ze is" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 on `docs/research/vpp-deployment-reference.md` | "Ze starts only its own VPP, the one installed with Ze. When Ze finds no" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 on `docs/research/vpp-deployment-reference.md` | "Every Ze patch is ported to VPP version 26, and that one version is used" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 on `docs/research/vpp-deployment-reference.md` | "Every appliance image carries Ze's VPP, test images included, by one path" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 on `docs/research/vpp-deployment-reference.md` | "The DEB "built the usual Debian way" of the row "Ze's own VPP build is" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 on `docs/research/vpp-deployment-reference.md` | "VPP is post-release. The first release ships the Linux kernel data plane" | agrees | Uses existing `Backend.SetMACAddress` on VPP with boot-scoped snapshot fallback; no VPP lifecycle, build, or packaging change |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 on `docs/architecture/update-building.md` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an" | agrees | Unrelated BGP UPDATE/FlowSpec rule |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 on `docs/architecture/update-building.md` | "A condition-flip rebuild of a direct row (`refeed-local`) is a" | agrees | Unrelated BGP UPDATE/FlowSpec rule |
| `docs/features/dns-resolver.md` | Design decisions | decision of 2026-12-14 on `docs/features/dns-resolver.md` | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains" | agrees | Unrelated DNS resolver rule |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 on `docs/architecture/address-group-owner.md` | "Replace `firewall domain-group` with an address group: a list fed by DNS" | agrees | Unrelated address-group rule |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 on `docs/architecture/address-group-owner.md` | "Move the bounded change log for sourced address groups from" | agrees | Unrelated address-group rule |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 on `docs/architecture/fleet-alarms.md` | "For a declared device that has never connected, Thomas chose “After the" | agrees | Unrelated fleet alarm rule |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 on `docs/architecture/storage-backends.md` | "Configuration restore uses the active saved filter records in an existing" | agrees | Unrelated backup/restore or BGP GR marker rule; original-MAC snapshot is a boot-scoped runtime key `meta/iface/original-mac` |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 on `docs/architecture/storage-backends.md` | "During a live configuration restore, stage the selected configuration with" | agrees | Unrelated backup/restore or BGP GR marker rule; original-MAC snapshot is a boot-scoped runtime key `meta/iface/original-mac` |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 on `docs/architecture/storage-backends.md` | "Keep the BGP graceful-restart marker beside the database: a private" | agrees | Unrelated backup/restore or BGP GR marker rule; original-MAC snapshot is a boot-scoped runtime key `meta/iface/original-mac` |
| `standards/rfc/short/rfc1661.md` | Compliance Checklist | derived governing standard (`internal/component/iface`) | "[RFC1661-2-1] [MUST] All Protocols MUST be odd; the least significant bit of the least significant octet" | agrees | Unrelated PPP protocol-field rule derived from `internal/component/iface` |
| `standards/rfc/short/rfc2516.md` | Compliance Checklist | derived governing standard (`internal/component/iface`) | "[RFC2516-x-1] [MUST] The VER field is four bits and MUST be set to 0x1 for this version of the PPPoE specification." | agrees | Unrelated PPPoE version rule derived from `internal/component/iface` |
| `standards/rfc/short/rfc4861.md` | Compliance Checklist | derived governing standard (`internal/component/iface`) | "[RFC4861-2.3-1] [MUST] All interfaces on routers MUST have a link-local address." | agrees | Unrelated IPv6 ND link-local rule; restoring original MAC preserves normal interface addressing |
| `standards/rfc/short/rfc7084.md` | Compliance Checklist | derived governing standard (`internal/component/iface`) | "[RFC7084-4.1-1] [MUST] G-2: The IPv6 CE router MUST implement ICMPv6 according to [RFC4443]." | agrees | Unrelated IPv6 CE router ICMPv6 rule derived from `internal/component/iface` |
| `standards/rfc/short/rfc8106.md` | Compliance Checklist | derived governing standard (`internal/component/iface`) | "[RFC8106-1.2-1] [MUST] Hosts conforming to this specification MUST extract DNS information from RA messages, unless static DNS configuration has been specified by the user." | agrees | Unrelated RA RDNSS rule derived from `internal/component/iface` |
| `standards/rfc/short/rfc9915.md` | Compliance Checklist | derived governing standard (`internal/component/iface`) | "[RFC9915-6.3-1] [MUST] If the client uses a delegated prefix to configure addresses on interfaces on itself or other nodes behind it, the preferred and valid lifetimes of those addresses MUST be no longer than the remaining preferred and valid lifetimes, respectively, for the delegated prefix at any time." | agrees | Unrelated DHCPv6 delegated-prefix lifetime rule derived from `internal/component/iface` |

## Data Flow (MANDATORY)

### Entry Point
- Config apply/reload (`applyAndPublish` -> `applyConfigPass`) when `mac address` is removed from an `ethernet` entry, an `ethernet` entry is deleted, a bond member is released (`releaseRemovedAggregatorMembers`), or the daemon starts after an offline removal (`previous == nil` with existing snapshot entries matching `boot-id`).

### Transformation Path
1. **Before override (Phase 2, `e.MACAddress != ""`):** read `oldMAC` and `info.PermanentMAC` for `device`. When `info.PermanentMAC == ""` and no snapshot exists for `device` under the current `boot-id`, persist `{device -> {mac: oldMAC, boot-id: currentBootID}}` via SDK `StatePut` (falling back to `statestore.Put` when running in-process without a plugin handle) under `zefs.KeyIfaceOriginalMAC` (`meta/iface/original-mac`). Only proceed after recording when `e.MACAddress` differs from `oldMAC`.
2. **Identify restore candidates:**
   - **Removed leaf or entry (`previous != nil`):** for each `previous.Ethernet` entry whose `MACAddress != ""` bound via `previous.bindDevices(infos)` to `device`, if the candidate config has no enabled entry binding `device` with a non-empty `MACAddress`, add `device` to the restore list.
   - **Offline removal on startup (`previous == nil`):** for each snapshot entry matching the current `boot-id`, if no enabled entry in `cfg` binds that device with a non-empty `MACAddress`, add it to the restore list.
   - **Bond member release (`releaseRemovedAggregatorMembers`):** when releasing a member from a bond, if no enabled entry in `cfg` sets an explicit `MACAddress` on that member device, add it to the restore list after `BondDelMember`.
3. **Choose target MAC:** prefer `info.PermanentMAC` when non-empty; otherwise look up the matching-`boot-id` snapshot MAC. If neither exists, skip (nothing to restore).
4. **Journaled restore:** if `!sameMAC(currentMAC, restoreMAC)`, execute `b.SetMACAddress(device, restoreMAC)` inside `applyBackendStep`, with undo `b.SetMACAddress(device, currentMAC)` so a failed later step rolls the configured MAC back. On commit completion (or when `restoreMAC` already matches `currentMAC`), drop the device's snapshot entry so it cannot fire spuriously later.
5. **Reboot pruning:** when loading snapshots, any entry whose `boot-id` differs from the current Linux `boot-id` is discarded without touching the kernel device.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `iface` component to backend | `Backend.SetMACAddress` (existing) | No |
| `iface` plugin to ZeFS state store | SDK `StateGet`/`StatePut` on `zefs.KeyIfaceOriginalMAC` (`statestore.RegisterPluginKey`) | No |

### Changed-Wire Census

No network wire format, RPC message, CLI command, or YANG leaf changes in this spec.

**Search evidence:** Searched `internal/component/iface/` and `pkg/zefs/keys.go` for `SetMACAddress`, `PermanentMAC`, `KeyTrafficTCSnapshot`, and `StatePut`. Positive controls matched `internal/component/iface/backend.go` (`SetMACAddress`), `internal/component/iface/iface.go` (`PermanentMAC`), and `pkg/zefs/keys.go` (`KeyTrafficTCSnapshot`). The only new persisted shape is the private ZeFS runtime key `meta/iface/original-mac`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `meta/iface/original-mac` ZeFS key | writer / reader (new, internal) | `pkg/zefs/keys.go` (`KeyIfaceOriginalMAC`), `internal/component/iface/mac_restore.go` (new) | Mirrors `KeyTrafficTCSnapshot` (`internal/plugins/traffic/netlink/snapshot_linux.go`) | New versioned JSON map (`version: 1`, `boot-id`, `devices`) scoped per daemon store; absent key means no recorded overrides |

### Integration Points
- `internal/component/iface/config_apply.go` (`applyConfigPass`, `applyAndPublish`)
- `internal/component/iface/config_bond_apply.go` (`releaseRemovedAggregatorMembers`)
- `internal/component/iface/register.go` (`init` registers `statestore.RegisterPluginKeys` grant and wires SDK state handle)
- `pkg/zefs/keys.go` (`KeyIfaceOriginalMAC`)

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Uses existing `Backend.SetMACAddress`, `previous.bindDevices`, `applyBackendStep`, and SDK `StateGet`/`StatePut` |
| No unintended coupling | Yes | `iface` depends only on `pkg/zefs` and `internal/core/statestore`; no backend-specific code added to `iface` |
| No duplicated functionality | Yes | Reuses `currentBootID` pattern from `snapshot_linux.go` and existing `applyBackendStep` journal |
| Zero-copy preserved where applicable | Yes | Cold config-apply path only |
| Registration over hardcoding, outbound | Yes | Registers `KeyIfaceOriginalMAC` in `pkg/zefs/keys.go` and plugin key grant in `iface/register.go` `init()` |
| Registration over hardcoding, inbound | Yes | No switch, list, or parser table needs updating |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The VPP backend reports a permanent address (`PermanentMAC`) | Read `internal/plugins/iface/vpp/query.go` (`ListInterfaces`, `GetInterface`, `GetLink`, `detailsToInfo`) | VPP `SwInterfaceDetails` exposes only `L2Address` with no permanent hardware address field, so `PermanentMAC` is always empty on VPP | Source read (2026-12-21): VPP uses the exact same persisted pre-override snapshot path as Linux veths (AC-3) | broken (handled in design via C-1) |
| A-2 | A virtio NIC in the QEMU guest carries `IFLA_PERM_ADDRESS` | Linux virtio-net driver sets `perm_addr` for device-assigned MAC | AC-1 integration test needs another device with `perm_addr` or relies on snapshot | QEMU run (2026-12-21): Alpine guest `eth0` (`e1000`, `admin=1`) reports `IFLA_PERM_ADDRESS=52:54:00:12:34:56` (read-only; carries QEMU SLIRP SSH so never mutated); no free admin-down `IFLA_PERM_ADDRESS` NIC or `netdevsim` bus is exposed, so `TestIntegrationMACRestoredToPermanent` skips honestly while `TestIntegrationMACRestoredOnKernelVeth` passes on real Linux netlink (AC-3/AC-5/AC-6/AC-7) | confirmed (read-only on `eth0`; no free admin-down `perm_addr` NIC in Alpine guest) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Re-using a stale pre-reboot snapshot overwrites a newly assigned boot MAC | Wrong MAC after reboot on a veth/VPP interface | Store `boot-id` per snapshot entry and discard entries whose `boot-id` differs from current `/proc/sys/kernel/random/boot_id` |
| R-2 | Selector re-point (`mac match` or `os-name` moved) restores the wrong NIC | Wrong device MAC changes on commit | Always resolve removed `previous` entries through `previous.bindDevices(infos)`, never candidate bindings or logical names |
| R-3 | Restore runs while a device is enslaved in a bond or bridge, or before `BondDelMember` | Bond MAC changes unexpectedly or restore fails | Run bond member restore only after `BondDelMember` completes and skip currently enslaved bond members during Phase 2 |
| R-4 | Failed commit leaves snapshot deleted while overridden MAC was rolled back | Subsequent leaf removal loses original MAC | Only remove the snapshot entry after the apply succeeds (not during undo), and restore snapshot state inside rollback if needed |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Removing `mac address` fails to restore the original MAC, restores the wrong device on a selector re-point, or overwrites a post-reboot MAC |
| How is it reverted? | Revert the single commit; removing `meta/iface/original-mac` leaves devices at current MACs |
| Who else touches this path? | `applyConfigPass`, `releaseRemovedAggregatorMembers`, `Backend.SetMACAddress`, `pkg/zefs/keys.go` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| config commit deleting `mac address` or an `ethernet` entry | → | `applyConfigPass` restore step + `KeyIfaceOriginalMAC` snapshot | `test/plugin/iface-mac-address-removed-restores.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Ethernet entry bound to a NIC with a non-empty `PermanentMAC` sets `mac address`, commits, then deletes the leaf and commits | The NIC carries its `IFLA_PERM_ADDRESS` again | none |
| AC-2 | Same as AC-1, except the whole ethernet entry is deleted | The NIC carries its `IFLA_PERM_ADDRESS` again | none |
| AC-3 | Device has empty `PermanentMAC` (Linux veth or VPP interface): set `mac address`, commit, restart daemon (same `boot-id`), delete leaf, commit | The device gets back the exact MAC it held before Ze's first override | none |
| AC-4 | `mac address` removed in a commit that fails at a later step | Rollback puts the configured MAC back and retains any snapshot entry | configured MAC, because the commit rolled back |
| AC-5 | `mac address` changed directly from A to B | Device carries B; the observed `SetMACAddress` call sequence writes B directly (the original MAC is not written) | B, the new config |
| AC-6 | Bond member released from a bond (completing AC-9 of `spec-iface-bond-lacp`) with a non-permanent or overridden MAC | After `BondDelMember`, the released member carries its `PermanentMAC` (or matching-`boot-id` snapshot MAC) if no explicit `mac address` is configured on it | none |
| AC-7 | Snapshot entry carries a stale `boot-id` from a previous kernel boot (or `mac address` was removed while daemon was stopped in the same boot) | Different `boot-id` discards the snapshot without changing the device MAC; same `boot-id` restores the original MAC on startup | none |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Deletes `mac address` on a physical NIC or removes the NIC entry | Config commit → `applyConfigPass` → `previous.bindDevices` → `SetMACAddress(device, permMAC)` | `TestIntegrationMACRestoredToPermanent` |
| 2 | Deletes `mac address` on a veth (including across daemon restart) | Config commit → `KeyIfaceOriginalMAC` snapshot → `SetMACAddress(device, origMAC)` | `test/plugin/iface-mac-address-removed-restores.ci` |
| 3 | Removes a member from a bond whose MAC was altered | Config commit → `releaseRemovedAggregatorMembers` → `BondDelMember` → restore MAC | `TestApplyMACRestoreBondMemberRelease` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestApplyMACRestoreToPermanent` | `internal/component/iface/config_apply_mac_test.go` | AC-1, AC-2 (leaf removal, entry deletion, selector re-point uses previous device) | |
| `TestApplyMACRestoreFromSnapshotAndSurvivesRestart` | `internal/component/iface/config_apply_mac_test.go` | AC-3 (records before override when `PermanentMAC == ""`, persists in ZeFS, restores after reload/restart) | |
| `TestApplyMACRestoreBootIDGuard` | `internal/component/iface/config_apply_mac_test.go` | AC-7 (same `boot-id` restores on startup; different `boot-id` discards stale snapshot) | |
| `TestApplyMACRestoreRolledBack` | `internal/component/iface/config_apply_mac_test.go` | AC-4 (later failure rolls configured MAC back and keeps snapshot) | |
| `TestApplyMACRestoreBondMemberRelease` | `internal/component/iface/config_apply_mac_test.go` | AC-6 (bond member release restores permanent/snapshot MAC unless member keeps explicit `mac address`) | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `iface-mac-address-removed-restores` | `test/plugin/` | AC-3 (`option=needs-linux`, veth bound as ethernet, restart-safe restore) | |
| `iface-mac-match-address-apply` | `test/plugin/` | AC-5 (existing regression check: A -> B keeps B) | |

### Integration Tests
| Test | Location | What It Proves | Status |
|------|----------|----------------|--------|
| `TestIntegrationMACRestoredToPermanent` | `internal/component/iface/config_apply_mac_integration_linux_test.go` | AC-1, AC-2 on real virtio NIC with `IFLA_PERM_ADDRESS` in QEMU `7.3.0-ze` | |

## Subsystems changed
- `internal/component/iface` - record pre-override MAC before first `SetMACAddress`, restore permanent/original MAC as a journaled step on leaf removal, entry deletion, offline startup removal (same `boot-id`), and bond member release
- `pkg/zefs` - register `KeyIfaceOriginalMAC` (`meta/iface/original-mac`) runtime state key

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No leaf or RPC changes |
| YANG validation constraints | No | No schema changes |
| YANG custom validators | No | No validator changes |
| CLI commands/flags | No | Declarative edit + commit only |
| CLI grammar | N-A | No new CLI command |
| Editor autocomplete | No | Unchanged |
| Functional test for new RPC/API | Yes | `test/plugin/iface-mac-address-removed-restores.ci` |
| Pipe completeness | N-A | No new output |
| Env var registration | No | No new env vars |
| Doctor check for runtime dependencies | No | Uses existing `statestore` / SDK state and `/proc/sys/kernel/random/boot_id` |
| Doctor code per problem class | No | Failed restore surfaces directly as a commit error and rolls back via journal |
| Prometheus counters/metrics | No | No new counters |
| BGP family surface | N-A | Not a BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Bug fix restoring expected declarative removal behavior |
| 2 | Config syntax changed? | No | No YANG change |
| 3 | CLI command added/changed? | No | No CLI change |
| 4 | API/RPC added/changed? | No | No API/RPC change |
| 5 | Plugin added/changed? | No | Existing `interface` plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/configuration.md` (document that removing `mac address` or the entry restores permanent/original MAC) |
| 7 | Wire format changed? | No | No wire format change |
| 8 | Plugin SDK/protocol changed? | No | Uses existing `StateGet`/`StatePut` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC change |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and QEMU runners |
| 11 | Affects daemon comparison? | No | Bug fix |
| 12 | Internal architecture changed? | Yes | `docs/architecture/zefs-format.md` or `docs/features/interfaces.md` (note `KeyIfaceOriginalMAC` and permanent-MAC restore behavior) |
| 13 | Route metadata keys added/changed? | No | No route metadata |
| 14 | Prometheus counters added/changed? | No | No metrics |
| 15 | Registered plugin/event/send/capability inventory changed? | No | Existing plugin and events |
| 16 | Existing doc source anchors affected? | Yes | Review anchors for `config_apply.go` and `pkg/zefs/keys.go` during implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `docs/guide/configuration.md` `mac address` section |

## Design presentation

### What changes
Removing `interface ethernet <name> mac address`, deleting the ethernet entry, or releasing a bond member now restores the device's permanent hardware MAC (`IFLA_PERM_ADDRESS`), or — on virtual/VPP devices without one — the boot-scoped pre-override MAC persisted in ZeFS under `meta/iface/original-mac`.

### Before and after
- **Before:** Deleting `mac address` or removing an `ethernet` entry left the overridden MAC on the NIC until reboot, and virtual/VPP devices had no recorded original address.
- **After:** Removing the leaf/entry or releasing a bond member restores `PermanentMAC` (or the matching-`boot-id` ZeFS snapshot MAC) inside the rollback journal, and discards stale snapshots after a kernel reboot.

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| In-memory map of original MACs only | Loses the original MAC across a daemon restart (breaks AC-3) |
| Add a new `Backend.GetPermanentMAC` method | `InterfaceInfo.PermanentMAC` already exposes `IFLA_PERM_ADDRESS` on Linux, and VPP's `SwInterfaceDetails` has no permanent MAC to query |
| Restore unconditionally on startup without `boot-id` | Would overwrite freshly assigned kernel/veth/VPP MACs after a reboot |

### Documents departed from
none

### Choices for Thomas
| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Persistence store for pre-override MACs on devices without `IFLA_PERM_ADDRESS` (Linux veths and VPP interfaces) | (a) ZeFS key `meta/iface/original-mac` (`pkg/zefs/keys.go`) via SDK `StateGet`/`StatePut`, scoped by Linux `boot-id` (recommended); (b) In-memory only (lost across daemon restart) | Option (a) approved by Thomas (2026-12-21: "LGTM") |
| C-2 | Startup offline-edit restore & bond member release scope | (a) Also restore snapshot-recorded devices on startup within the same `boot-id` and verify/restore MAC on bond member release (closes `spec-iface-bond-lacp` AC-9) (recommended); (b) Restore only on live reload transitions (`previous != nil`) for `ethernet` entries | Option (a) approved by Thomas (2026-12-21: "LGTM") |

## Implementation Steps
1. **Phase 1: Wiring & state key** -- register `KeyIfaceOriginalMAC` in `pkg/zefs/keys.go` and plugin key grant in `internal/component/iface/register.go`; add failing `TestApplyMACRestore*` tests and `test/plugin/iface-mac-address-removed-restores.ci`.
2. **Phase 2: Restore implementation & docs** -- add `internal/component/iface/mac_restore.go`, wire into `config_apply.go` (`applyConfigPass`) and `config_bond_apply.go` (`releaseRemovedAggregatorMembers`), add `TestIntegrationMACRestoredToPermanent`, update `docs/guide/configuration.md` and `docs/features/interfaces.md`.
3. **Phase 3: Verify & close** -- run scoped unit tests, lint, `.ci`, and QEMU test for `TestIntegrationMACRestoredToPermanent`, then `/ze-close`.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `removed-setting-keeps-its-kernel-value.md` | 2026-11-08 | `applyConfig` Phase 2 never restores the permanent MAC |

## Checklist
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: unit tests, lint, `.ci`, and QEMU `TestIntegrationMACRestoredToPermanent`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
