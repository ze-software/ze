# Spec: vrrp-follows-a-commit

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | bfd-vrrp |
| Release reason | A VRRP group that a commit adds does not start, and the hosts of that network have no gateway. VRRP also keeps the groups of a commit that failed, against the ruling of the owner of 2027-01-01. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Every statement about the code was read on 2027-01-02. One thing was run that day, and it proves defect 1. On kernel 7.4.0-ze, `test/draft/vrrp/vrrp-group-added-by-commit.ci` is red at its step 6. A reload adds the group, the log says "macvlan zv4-10-10 did not appear within 10s: iface reconcile did not create it", and the group never starts. The other defects are read, not run.

## Task

Thomas was asked whether to write the spec for a proposal that checks the whole commit before anything is changed. He answered (typed, `plan/records/ruling-refused-commit-changes-nothing.md`):

> "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required"

A group of VRRP on Linux has a device of its own, a macvlan, which carries the virtual MAC address. VRRP asks the interface component for it. Below, "the card" is the device under an interface, and "the virtual device" is the macvlan.

| # | Defect | Producing function | What happens |
|---|---|---|---|
| 1 | A group that a commit adds does not start | `macvlanCreator.create` (`internal/plugins/vrrp/register.go`) waits up to 10 seconds for the virtual device, inside the apply of VRRP. The pass that makes it is `reconcileRegistry` (`internal/component/iface/register.go`), and that one waits for the end of the commit | The commit takes 10 seconds longer for each group. Ze accepts it, and the group does not run until a later commit. A reload has 30 seconds in all (`runReloadContext`), so a commit that adds three groups is refused. The apply has a limit too, the sum of what its plugins ask for, so two groups can be enough |
| 2 | While VRRP waits, the other groups hear nothing | `engine.apply` (`internal/plugins/vrrp/engine.go`) holds the lock that `dispatchRx` needs for each advertisement | A group in Backup gets no advertisement for 10 seconds. At the default interval it declares itself Active after less than 4, beside the router that is Active |
| 3 | VRRP has no undo | `OnConfigRollback` in `runVRRPEngine` only drops the config that waits for its apply | After a failed commit VRRP runs the groups of the refused config. A group that the commit removed has resigned, and stays away |
| 4 | A group does not follow a card that was replaced by another of the same name | `evaluateReadiness` (`internal/plugins/vrrp/instance.go`) starts the group again on the sockets of the old virtual device. Only `engine.apply` makes new ones, and only a commit calls it | The group hears no peer on the new card, and declares itself Active. This happens when VPP stops and gives the card back to Linux, and when a driver is loaded again |
| 5 | An interface that is gone blocks commits while a group is on it | `reconcileOwnedDevices` (`internal/component/iface/config_apply.go`) fails when it cannot make a virtual device because the card is missing | A commit that deletes a bridge and its group is refused: the bridge goes first, and VRRP still has its device registered. So is every commit that changes an interface while the card of a group is missing |
| 6 | In VPP one bad group holds back all the others | `Driver.Apply` (`internal/plugins/vrrp/vpp/driver.go`) takes the groups as one set. `prepareDesired` stops at the first group that it cannot resolve, before anything is removed. `unwindCreatedLocked` takes the new groups back when one of them fails | Today the commit is refused. When VRRP acts after the acceptance, no new group would start, and a group that the commit removed could go on serving its address |
| 7 | A commit that moves the interfaces from the kernel to VPP can be refused because a group runs | `reconcileOwnedDevices` still has the virtual device of the group, and `CreateMacvlanDevice` of the VPP backend (`internal/plugins/iface/vpp/ifacevpp.go`) always answers an error | The pass fails, and the commit with it. "VPP, and the virtual devices of the kernel" has the trace |
| 8 | A group can be deaf after its interface got another name in the config | The old and the new group have one name for the virtual device, because that name holds the number of the card and the VRID. `engine.apply` gives the registration back and takes it again. A pass of the interface component that read the registry in between deletes the device after the new group opened its sockets on it | The new group has sockets on a device that is gone. It hears no peer, and declares itself Active |

Defects 2 and 5 to 8 were found while this spec was written and judged.

Goal: a group starts, changes and stops with the config that Ze accepted, and only then. It follows its card without a commit.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` - the instance manager, the binding to a device, the VPP backend
  → Constraint: a failure to find the card never stops a group that runs. Only a config without the group does.
  → Constraint: a group whose card was replaced under the same name releases the old sockets before it opens new ones, because both have one key.
- [ ] `docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md` - the sysctl recipe and the three filters
  → Constraint: the interface component can overwrite the recipe in an apply, so VRRP writes it again after each.
  → Constraint: one worker already publishes the filters that wait. An instance worker cannot carry such a retry, because its advertisements would stop.
- [ ] `docs/architecture/config/transaction-protocol.md` - "Design decisions", "Completion"
  → Decision: a commit that fails leaves everything as it was.
  → Constraint: `config-complete` comes after the config is saved, or after everything was undone. An error there no longer refuses the commit.
- [ ] `docs/features/interfaces.md` - "Plugin-Owned Devices (Macvlan)"
  → Constraint: a registered device whose parent is absent is made when the parent appears.

### RFC Summaries
- [ ] `standards/rfc/short/rfc9568.md` - Sections 6.4, 8.1.2 and 8.2.2
  → Constraint: no gratuitous ARP and no Neighbor Advertisement before the virtual device and the address are there.

**Key insights:**
- The receipts of a commit go out one after the other, in the order of the names (`sendTransactionReceipt`), so the interface component gets its receipt before VRRP. This design does not need that order.
- The SDK gives `OnConfigApply` no transaction ID. It gives one to `OnConfigCommitted`, `OnConfigRollback` and `OnConfigComplete`.
- Two commits can be open at once, and their receipts can come in both orders. "Two commits at the same time" has the trace.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/vrrp/register.go` - the handlers, the wait for the device, the seams to the interface component
- [ ] `internal/plugins/vrrp/engine.go` - `apply` compares the wanted groups with the ones that run. It handles a replaced card already. It logs a group that fails and answers no error
- [ ] `internal/plugins/vrrp/backend.go` - `backendHost.apply` chooses between the kernel engine and the VPP driver. Only the VPP driver answers errors
- [ ] `internal/plugins/vrrp/instance.go` - the worker of one group, its link watch and its readiness
- [ ] `internal/plugins/vrrp/filterretry.go` - the worker that publishes waiting filters again
- [ ] `internal/plugins/vrrp/vpp/driver.go` - `Apply`, and the return of the groups after a restart of VPP
- [ ] `internal/plugins/vrrp/register_reload_conformance.go` - a fixture that holds a copy of the handlers
- [ ] `internal/component/iface/register.go` - `reconcileRegistry`, the handlers that open and close a reload
- [ ] `internal/component/iface/instance_owed.go` - `openReloads`
- [ ] `internal/component/iface/config_apply.go` - `reconcileOnReadyWithJournal`, `reconcileOwnedDevices`
- [ ] `internal/component/iface/operation.go` - each change under `interface` gives the operation `configure`, which opens the reload
- [ ] `internal/component/plugin/server/reload_tx.go` - who gets `config-complete`, when, and in which order
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig` releases the lock before it accepts
- [ ] `internal/component/plugin/server/reload_compensation.go` - `restoreReload`, which puts a refused commit back, and its early returns
- [ ] `internal/component/config/transaction/orchestrator.go` - `publishCommitted`, inside the transaction
- [ ] `pkg/plugin/sdk/config_tx_gate.go` - a plugin gets the commit or the undo only for an apply that it accepted
- [ ] `cmd/ze/hub/main_reload.go` - `runReloadContext` saves the candidate, and then accepts
- [ ] `internal/component/iface/device_owner.go` - the registry of virtual devices

How a commit that adds a group runs today:

1. Each change under `interface` gives the interface component at least the operation `configure`. The first operation opens the reload (`members.reloads.open`).
2. That operation makes the registered devices, and the one of the new group is not registered yet.
3. The section of `vrrp` applies after the operations. VRRP registers the device and waits.
4. The worker of the interface component sees the open reload, and notes that the pass is owed (`registryWaits`).
5. After 10 seconds VRRP logs `vrrp: instance create failed; the group will not start until the configuration is applied again`, and its apply succeeds.
6. Ze saves the config and sends `config-complete`. The interface component runs the pass, and makes a virtual device that no group uses.

Commit `e2204e092f` of 2026-12-23 brought step 4, so that no pass writes the old config back between two operations.

**Behavior to preserve:**
- A group that a commit does not change keeps its state and its sockets
- At the start of Ze, the groups of the config start before the plugin reports that it is ready
- A group that runs is never stopped because its card could not be read
- The order of a replaced card: release first, then build
- What `show vrrp`, the metrics and the events contain

**Behavior to change:**
- When VRRP applies a commit, and what wakes an apply
- What the interface component does with a virtual device whose card is missing, and with one that its backend cannot make
- In which order the interface component deletes and makes virtual devices
- What the VPP driver does with the other groups when one fails

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The end of a commit | `pkg/plugin/sdk/sdk_callbacks.go` `OnConfigComplete` | Tells a plugin that the commit was accepted, or was undone. `policy-routes` holds its repair from its apply until then (`beginReload`, `endReload`) | Extends: VRRP registers it, and applies on it |
| The transaction ID of an apply | `pkg/plugin/sdk/sdk_callbacks.go` `OnConfigCommitted` | Comes to every plugin whose apply succeeded, before `reloadConfig` releases the lock. `connected`, `static` and `ospf` use it | Extends: VRRP registers it, and learns which commit its new groups are from. The SDK does not change |
| The list of open commits | `internal/component/iface/instance_owed.go` `openReloads.complete` | Ends a commit by its ID. An accepted one also ends each one before it, because it was built on their result | The same rule, in VRRP. That list holds only IDs, and VRRP needs the groups beside each ID, so it has a list of its own |
| The comparison of wanted and running groups | `internal/plugins/vrrp/engine.go` `engine.apply` | Starts, changes, moves, rebuilds and stops groups. A second call with the same groups changes nothing. It answers nothing | The comparison stays. It gets more callers, answers a result for each group, and no longer holds the lock while it waits for a device |
| The VPP driver | `internal/plugins/vrrp/vpp/driver.go` `Driver.Apply` | Brings VPP to one set of groups, or answers one error for the set | Extends: it judges each group alone, and answers a result for each |
| The worker for waiting filters | `internal/plugins/vrrp/filterretry.go` `filterRetryLoop` | Tries again after 1 second, and then at a delay that doubles to 30 seconds | A model. It does not take this work too: a publish and a wait for a device would hold each other up |
| Link events by interface name | `internal/component/iface/resolve.go` `Subscribe`; `internal/plugins/vrrp/register.go` `watchLinks` | Wake a reader when the card of a name comes, goes or changes, also for a card that was never there | Reused: one more watch, over the interfaces of all groups |
| The registry of virtual devices | `internal/component/iface/device_owner.go` `RegisterOwnedMacvlan`; `internal/component/iface/config_apply.go` `reconcileOwnedDevices` | Makes the registered devices at the next pass, and when their card appears | Extends: a device whose card is missing, or that the backend cannot make, waits and does not fail the pass. Macvlans that nobody registers go first |
| The return after a restart of VPP | `internal/plugins/vrrp/vpp/driver.go` `reapplyAfterRestore` | Gives a new VPP the groups of the last apply that succeeded | Extends: the driver keeps the groups that it was given also when one of them failed, and wakes the worker when one fails in the return. Until a commit is accepted, these are the groups from before it |
| The finding for a waiting filter | `internal/plugins/vrrp/doctor.go` `doctorFilterWaitingFindings` | Names the router and the last answer | A model for a group that waits |

## Design documents

The rows on VRRP, on the transaction and on the virtual devices carry the design. The other rows are owed because the changed directories link those pages.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-01 | "A commit or a reload that fails leaves everything as it was" | agrees | VRRP changes no group before the commit is accepted. In the apply it only writes the recipe of the running groups again, with the values that they had |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2026-04-07 | "Plugins apply a configuration change in the order they depend on each other" | agrees | VRRP acts after every plugin it depends on, and no plugin depends on VRRP |
| `docs/architecture/config/transaction-protocol.md` | Phase 2: Apply | `internal/component/plugin/server` | "Plugins apply their changes from the candidate diffs." | departs | VRRP only keeps the new groups in this phase, and applies them when the commit is accepted |
| `docs/architecture/config/transaction-protocol.md` | Completion | `internal/component/plugin/server` | "Consumers MUST avoid retiring newer tentative state when an older completion arrives" | agrees | VRRP keeps the groups of each open commit beside its ID. A receipt accepts the groups of its own commit alone, and one that comes late changes nothing |
| `docs/architecture/iface/management.md` | Facts | Linux v6.12 and v7.4 | "Linux v6.12 and v7.4 refuse to bring a macvlan up, with "address already in use", while another macvlan on the same parent is up with the same MAC address, or while the parent has that address itself. The creation of the second macvlan does not fail for this reason: only the step that brings it up does. A macvlan in passthru mode has no such check." | agrees | The pass deletes the old virtual device before it makes the new one, because both have the MAC address of the VRID |
| `docs/features/interfaces.md` | Plugin-Owned Devices (Macvlan) | `internal/component/iface` | "Then the orphan scan deletes any macvlan, bridge or veth carrying the `ze:owned:` alias that no registration or link record names" | departs | The macvlans that nobody registers go before the new ones are made, and not after. Bridges and veths keep the order of the page |
| `docs/features/interfaces.md` | Plugin-Owned Devices (Macvlan) | `internal/component/iface` | "mode is always bridge (no field)." | departs | The page is wrong today: the specification has a mode, and VRRP asks for private mode. Phase 2 corrects the page, and the code stays |
| `docs/features/interfaces.md` | Plugin-Owned Devices (Macvlan) | `internal/component/iface` | "Non-kernel backends (VPP, non-Linux) reject `CreateMacvlanDevice` fail-closed (exact-or-reject)." | departs | The backend still refuses. The pass of a commit no longer fails for it: it leaves the device out, and the group that asked for it reports |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | VPP data plane and exact-or-reject backend dispatch | `internal/plugins/vrrp/vpp` | "unwinds partial batch failures" | departs | A group that fails takes back only what it made itself. The other groups stay |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | The virtual router lives on the RESOLVED device | `internal/plugins/vrrp` | "`apply` runs only on a config event" | departs | The comparison also runs when a card comes and when a group failed. The rule that this sentence supports stays: a failed read destroys no group |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | The virtual router lives on the RESOLVED device | `internal/plugins/vrrp` | "only the config removing a group tears its instance down" | agrees | The worker stops a group only when the accepted config does not have it |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | The virtual router lives on the RESOLVED device | `internal/plugins/vrrp` | "One move is the exception, and it releases first." | agrees | The order stays. The card event now leads to it, and not only a commit |
| `docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md` | The iface component overwrites the recipe | `internal/plugins/vrrp` | "The engine re-asserts the recipe on every config apply" | agrees | VRRP writes it in the apply, and again at the end of the commit |
| `docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md` | A filter the firewall did not take waits, and is tried again | `internal/plugins/vrrp` | "One worker for the whole plugin (`filterRetryLoop`) publishes the waiting changes" | agrees | That worker stays as it is |
| `docs/features/interfaces.md` | Plugin-Owned Devices (Macvlan) | `internal/component/iface` | "A registered device whose parent is absent is retried when the parent appears" | agrees | Today the pass also fails for it. After this work it only waits |
| `standards/rfc/short/rfc9568.md` | Compliance Checklist | `internal/plugins/vrrp` | "[RFC9568-8.1.2-2] [MUST] * At system boot, when initializing interfaces for VRRP operation, gratuitous ARP messages MUST be delayed until both the IPv4 address and the Virtual Router MAC address are configured. (§8.1.2)" | agrees | A group still starts only when its virtual device is there |
| `standards/rfc/short/rfc9568.md` | Compliance Checklist | `internal/plugins/vrrp` | "[RFC9568-8.2.2-4] [MUST] * At system boot, when initializing interfaces for VRRP operation, all ND Router Advertisements, ND Neighbor Advertisements, and ND Neighbor Solicitation messages MUST be delayed until both the IPv6 address and the Virtual Router MAC address are configured. (§8.2.2)" | agrees | The same |
| `standards/rfc/short/rfc9568.md` | Compliance Checklist | `internal/plugins/vrrp` | "[RFC9568-8.1.2-1] [MUST NOT] The Active Router MUST NOT respond with its physical MAC address in the ARP response. (§8.1.2)" | agrees | The recipe is written again right after the interfaces applied, and not only at the end of the commit. One case breaks the rule for some seconds, today and after: a commit that gives the card the virtual address itself ("Known Limitations") |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | decision of 2027-01-01 | "The factory MAC address identifies a network card, and a name never does" | agrees | VRRP takes the card that the interface component answers |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | decision of 2027-01-01 | "A protocol names an interface that the configuration declares" | agrees | A group is written inside its interface |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default" | agrees | `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`; no `request interface` mutation command" | agrees | No command is added |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry" | agrees | No firewall set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share" | agrees | The same |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | The same |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | The same |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | The same |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands" | agrees | No command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state" | agrees | No config word changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | The same |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race" | agrees | The same |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | Event delivery does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | The boot does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | No grant changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve" | agrees | The restart marker does not change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "MAC address, and interface/IP migration are declarative" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "they change the machine's state directly, in place of the Unix commands" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Ze uses horizontal columns when they fit" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup:" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "The plugin declares it where it registers its pipe filters" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "You should have a default key for each limit for each command" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "it is judged by that type's check, the address-family registry lookup" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form, as on other routers" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp peer` answers the peer rows themselves," | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default key is `name`." | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "matching one remote IPv4 or IPv6 address" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name` selects a configured" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its" | agrees | It is about route announcements, and no config commit |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged" | agrees | How VPP starts and stops does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "(1) Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted." | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A second, separate limit then bounds the reconnect-and-verify attempt" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal" | agrees | VRRP in VPP keeps its own return after a restart |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "is reported under `doctor-vpp-outside-unit` and used while it works" | agrees | How VPP starts and stops does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "Ze's own VPP build is always shipped with Ze" | agrees | No package changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed with Ze" | agrees | How VPP starts and stops does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26" | agrees | No patch of VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out. In" | agrees | No image changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | No package changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships the Linux kernel data plane" | agrees | The page says that this row no longer holds. AC-7 and AC-11 treat VPP as part of the release |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only in a way that it controls" | agrees | How VPP starts and stops does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | No package changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the VPP backend" | agrees | The check of the backend does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | No package changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its own" | agrees | How VPP starts and stops does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "Ze detects how to start VPP, and no configuration setting chooses it" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "When a new Ze finds the VPP that an older Ze release started" | agrees | The same |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "Every appliance image carries Ze's VPP unless its appliance.json says" | agrees | No image changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | BGP does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | BGP does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "is the candidate family toward the peer whose answer changed" | agrees | BGP does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | BGP does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused" | agrees | VRRP still states its virtual addresses from the config, and the check reads them there |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established session" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | VRRP runs on both, and its check stays |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as" | agrees | The check stays |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | No firewall check changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | A group that fails at the start waits, and Ze runs |
| `docs/architecture/core-design.md` | Design decisions | decision of 2027-01-01 | "Traffic that the configuration sends through a tunnel goes through the tunnel" | agrees | No tunnel changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | The start does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | The start does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | The start does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | The start does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling. This supersedes both plugin proposals" | agrees | No plugin failure is handled in another way |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock `r.mu`" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "choose their peers under the lock, release it, and then write" | agrees | BGP does not change. VRRP follows the same idea for its own lock |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS entry changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No profile changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "left out because its configuration was refused, and refusing to start is not the answer either" | agrees | Policy routing does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | The start does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld" | agrees | BGP does not change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program" | agrees | VRRP is no external program |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | VRRP stays one process |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | No drift check changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "drift checks compare `missing`, `extra`, and `mismatch`" | agrees | The same |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | The same |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2027-01-01 | "Drift is checked periodically, and by hand once at any time" | agrees | The same |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | No listener changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits from the device" | agrees | The fleet does not change |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "An object that exists has every metric of its kind, always" | agrees | No metric changes here. Today a group that does not run has no series, and the metrics specs own that |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "Every metric of Ze's own has one form" | agrees | No metric is added |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The Netdata-compatible metrics keep the names and the labels of Netdata" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The first row above is narrowed for a feature that an object does not use" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The name from the configuration says which BGP peer a metric is about" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "A label holds only values that Ze or its configuration lists" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "beside a total, because Prometheus works it out from the total" | agrees | No metric changes |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on" | agrees | The image server does not change |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | BGP does not change |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row" | agrees | BGP does not change |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | BGP does not change |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Toward an IBGP neighbour without LLGR" | agrees | BGP does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and a dynamic group" | agrees | BGP does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single peer is inside" | agrees | BGP does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route of an address family" | agrees | BGP does not change |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "rule must declare an explicit disposition" | agrees | Policy routing does not change |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert is done" | agrees | Policy routing does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "offers adoption when it opens: it lists the other sessions" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | No source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and deny" | agrees | No source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "rule that names an empty address group is refused at commit, and the refusal carries the fix" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "rule whose own address list is the literal `[ none ]` is accepted" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s family is refused" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | No source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | No commit command changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | The start does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | IPsec does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Empty or unavailable source data must never yield a universal match" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "2-tuples stay separate from unary" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded where they add" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "for the fixed MSS in firewall and policy routing rules" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | VRRP contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on each server" | agrees | VRRP contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server." | agrees | VRRP contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule" | agrees | IPsec does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | No completion changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | No listener changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "root protection row above stands with the earlier-configuration start path" | agrees | The start does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the session editor keeps the full text" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague had saved an edit" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "`discard saved all` clears a shared draft that Ze cannot read" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "`discard force <path>` confirms a discard that Ze stopped" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current one" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2027-01-01 | "exchanges heartbeats over the SSH connection of the session" | agrees | The commit window does not change. Its end is a commit, and VRRP follows it as any other |

## Design

VRRP keeps two things it did not have: the groups of the config that Ze accepted last, and a list of the commits that are open, the oldest first. One worker brings the running groups to the accepted ones. It waits while the list holds a commit.

| Moment | What VRRP does |
|---|---|
| Start of Ze | Applies the groups in place, as today, and keeps them as the accepted ones. A group that fails is left to the worker |
| Check of a commit | Reads and checks the new groups, as today |
| Apply of a commit | Puts the new groups at the end of the list, with no ID yet. Writes the sysctl recipe of the running groups again, because the interface component can have overwritten it |
| The plugins have applied (`OnConfigCommitted`) | Puts the transaction ID on that last entry |
| The undo (`OnConfigRollback`) | Drops the groups of that last entry, and puts the transaction ID on it. The entry stays, so the worker still waits: other plugins have not put their config back yet |
| The commit was accepted (`config-complete`, true) | Finds the entry by its ID. Its groups become the accepted ones. The entry goes, and so does each one before it |
| The commit failed (`config-complete`, false) | Takes the entry out, and writes the recipe again: the interfaces have their old config back by now, and that can have overwritten it once more |
| A receipt with an ID that is not in the list | No group changes. It is for a commit that a later one replaced, or for one that failed before VRRP applied |

When the list gets empty, VRRP wakes the worker. Each of these handlers answers at once, and none of them waits for a device.

The worker calls `backendHost.apply` with the accepted groups when:
- the last open commit ended
- the card of an interface that has a group comes or changes
- a group failed: after 1 second, then at a delay that doubles to 30 seconds

It needs no new comparison. `engine.apply` finds a replaced card already, because the name of the virtual device has the kernel number of the card in it.

Five things change around it.

1. **The wait for the device holds no lock.** The worker is the only one that changes the set of groups after the start. So the lock of the engine, and the one of `backendHost`, cover the change of the set and not the wait. The other groups go on, `show vrrp` answers, and a stop of Ze ends the wait.
2. **A group that gave up leaves nothing.** When the device does not come in time, VRRP takes its registration back.
3. **Each apply answers for each group**, on the kernel and on VPP: it runs, it waits for its card, or it failed with this reason. The worker repeats for the ones that failed, and the doctor finding reads the same result. A group that ran and lost its card keeps its instance, and counts as one that waits for its card.
4. **Two groups that share a virtual device hand it over.** This is the case of an interface that got another name on the same card, with the same VRID. The registration stays from the old group to the new one, so no pass can delete the device in between. The old sockets close before the new ones open, as today.
5. **The interface component changes its pass over the virtual devices**, in three points:
   - It leaves out a virtual device whose card is missing, and the addresses on it. The event of the card already asks for the pass again.
   - It leaves out a virtual device that its backend cannot make. The backend says so with an error of its own kind. Any other error still fails the pass.
   - It deletes the macvlans that nobody registers before it makes the new ones. After a card was replaced, the event of the new card can come to this pass before VRRP acts. The pass then makes the old virtual device again, on the new card. When VRRP registers the right one, both have the MAC address of the VRID, and Linux refuses to bring the second one up. The pass fails there, before it comes to the deletions, and so does each later one.

### Two commits at the same time

Ze runs one transaction at a time, but a commit is not finished when its transaction is. This is the order, read in the code:

1. The plugins apply commit A. `publishCommitted` sends `config-committed` with the ID of A to each of them, still inside the transaction.
2. `reloadConfig` releases the transaction lock. Then the hub moves its listeners, saves the config (`promoteReloadCandidate`) and accepts A (`acceptReload`). It holds no lock for that.
3. `sendTransactionReceipt` sends `config-complete` for A, to one plugin after the other.

Commit B can check and apply between step 2 and the receipt that VRRP gets in step 3.

| What happens | What VRRP does |
|---|---|
| A is accepted while B is applied | The groups of A become the accepted ones. The worker waits for B |
| B fails after that | The worker starts the groups of A |
| B is accepted first | `finishWithLock` sends the receipt of B, and then the one of A. The groups of B become the accepted ones, and A leaves the list with it. The receipt of A finds no entry, so it does not bring A back |
| B is refused after every plugin applied it | `restoreReload` runs a transaction of its own, with the config from before B. VRRP gets it as any other. It is accepted, and the entry of B goes with it |

The rule for the last entry needs no guess. VRRP gets `OnConfigCommitted` or `OnConfigRollback` for each apply that it accepted (`configTxGate`), and both come before the next transaction can start. So at most one entry has no ID, and it is the last.

### When Ze cannot put a refused commit back

`restoreReload` has returns before it sends the receipts, for example when the undo of an interface fails. The refused commit then stays open. The error of the commit says that the running state is not restored.

The worker goes on waiting, without a time limit. The groups from before the commit keep running, and each still follows the link of its card. What stops is the start of a group and the move to a replaced card. A limit would gain nothing: the interface component has the same commit open (`openReloads`), so it makes no virtual device either.

It ends with the next commit or reload. `reloadConfig` does the restoration again before anything else (`retryReloadCompensation`), and the receipts come when it works. Until then, the finding for a group that waits says that a refused commit is not undone yet, and that the next commit tries it again.

### One bad group in VPP

`Driver.Apply` takes three steps, and none of them stops at a group that fails:

1. It removes from VPP each group that the accepted config does not have. This needs no name to be resolved, because the driver kept what it gave to VPP.
2. It resolves each group of the config. One that cannot be resolved is left out with its reason. When such a group runs, it stays as it is, as on the kernel.
3. It adds or changes each of the others. One that fails takes back only its own parts.

Only a VPP that does not answer stops all of it, and then each group has that reason.

This stays as it is, and the page of VRRP says so:
- A group that VPP refuses to remove serves its address until a later attempt works. The worker repeats, and the finding names it.
- A change of a group in VPP is a removal and an addition. When the addition fails, the group is gone until a later attempt works. The driver cannot change a group in place, and this work does not add that.

### VPP, and the virtual devices of the kernel

In a commit from the kernel to VPP, VRRP gives its virtual devices back only after the acceptance. So the pass of the interface component still has them, on the backend of VPP. "The card is missing" skips such a device only when VPP has no interface with the Linux name of the card. `ListInterfaces` of the VPP backend answers the names that VPP has, and those come from the config. A card that Linux calls `enp3s0` is then not found, and the device is left out. But an interface whose Linux name is its name in the config is found, such as a dummy or a bond that Ze made. There the pass asks for the device, the backend refuses, and the commit is refused. It is so today too. Point 5 above cures it: the pass leaves out what the backend cannot make.

After the acceptance the worker stops the groups of the kernel, and then starts them in VPP (`backendHost.apply`).

### What it costs

| Case | Answer |
|---|---|
| A group fails to start after the commit was accepted | The commit stays. Ze logs a warning with the code `doctor-vrrp-group-waiting`, `ze doctor` names the group and the last answer, and Ze tries again by itself. On Linux a failed group does not refuse a commit today either |
| VPP refuses a group, or does not answer | Today this refuses the commit. After: the warning, and the retry. The other groups start. What the config alone decides is still refused by the check (`internal/plugins/vrrp/vpp/verify.go`). This is C-1 |
| A commit gives the card an address that is also the virtual one | See "Known Limitations": the router can answer ARP with the MAC address of the card until the commit is accepted |
| The order of the receipts | Not needed. VRRP answers at once, and its worker waits. When the interface component gets its receipt later, the device comes later, within the 10 seconds |
| A start, and a return to the config from before | The start is as today. The end of a confirm window is a commit of its own. A commit that Ze rejects after the plugins applied it is undone by a second transaction, which brings the old groups, and the running groups never changed |
| A group that leaves with its interface | The interface goes first, today and after. So the group cannot tell its peers that it leaves, and a peer takes over after its own timer. A group that leaves alone still tells them |
| The filters in the firewall | The workers of the groups publish them, as today. They now do so only after the commit was accepted, so the firewall applies with the filters of the running groups |
| A group that the commit removes | It serves its address until the commit is accepted. With several routing protocols that is some seconds, because these apply one second apart |

### Compared with the interface component making the device earlier

| Question | VRRP applies when the commit is accepted | The interface component makes registered devices once its own sections are applied |
|---|---|---|
| Defect 1, the group that does not start | Cured | Cured |
| Defect 2, the other groups hear nothing | Cured by the wait without a lock | The same change is needed |
| Defect 3, no undo | Cured: nothing was changed | Needs an undo in VRRP. A group that was removed and comes back has told its peers that it left, so the gateway moves for a commit that failed |
| Defect 4, a replaced card | The worker is needed | The worker is needed |
| A commit that takes VPP away | VPP has stopped, and the card is back | VRRP can meet the TAP device that VPP has under the name of the interface |
| The rule that no pass runs inside a commit | Kept | Gets an exception |

## Data Flow

### Entry Point
- Each path that reaches `reloadConfig`: a commit from any client, SIGHUP, `request reload`, the end of a confirm window
- The link events of the interface component

### Transformation Path
1. `OnConfigVerify` parses the groups and checks them
2. `OnConfigApply` puts them in the list of open commits, and that holds the worker
3. `OnConfigCommitted` or `OnConfigRollback` puts the transaction ID on them
4. `OnConfigComplete` finds them by that ID and makes them the accepted ones, or takes them out. The worker goes on when the list is empty
5. The worker calls `backendHost.apply`, which calls the kernel engine or the VPP driver, and gets a result for each group
6. The engine registers the virtual device. The interface component makes it in its next pass, and the group starts

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | `config-committed` and `config-complete`, which exist. VRRP gets the first as a participant, and declares the second by registering the handler | No |
| VRRP → interface component | The registry of virtual devices, in the same process, unchanged (`RunsInProcessOnly`) | No |

### Changed-Wire Census

No wire changes. VRRP sends the same advertisements, and `config-complete` keeps its fields. VRRP becomes one more plugin that gets it, and the SDK declares that from the handler.

### Integration Points
- `sdk.Plugin.OnConfigCommitted` and `sdk.Plugin.OnConfigRollback` - the transaction ID of an apply
- `sdk.Plugin.OnConfigComplete` - the accepted or the failed commit
- `iface.Subscribe` through `watchLinks` - the events of the cards
- `sdkRegistration` (`internal/plugins/vrrp/register.go`) - one more doctor check

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | The device still comes from the interface component |
| No unintended coupling | Yes | The interface component learns nothing about VRRP |
| No duplicated functionality | Yes | One comparison, `engine.apply`, for every caller |
| Zero-copy preserved where applicable | N-A | No packet path changes |
| Registration over hardcoding, outbound | Yes | The doctor check is declared by the plugin |
| Registration over hardcoding, inbound | No | Not searched yet for the new code. The phase searches every list for the name of the new doctor code |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Each apply that VRRP accepted is followed by `OnConfigCommitted` or by `OnConfigRollback` before the next apply, and both carry the transaction ID | Read: `publishCommitted`, `configTxGate`, and `reloadConfig`, which releases the lock last. An earlier text of this row said that no second commit applies while the first waits for its receipt. That is false ("Two commits at the same time") | A receipt would not find its entry | `TestVRRPReceiptsOfTwoCommits` | unvalidated |
| A-2 | Each apply of VRRP is followed by `config-complete`, or by a restoration that failed and that the next commit does again | `runTxCoordinatorWithDeferred`, `completeBatches` and `retryReloadCompensation`. The check of a commit can fail without a receipt, and VRRP has not applied then | The worker would wait for good | `TestVRRPWorkerGoesOnAfterEachEndOfACommit`, `TestVRRPWaitsWhileARefusedCommitIsNotUndone` | unvalidated |
| A-3 | An event of a new card reaches a watch on the name of its interface, and for a unit with a VLAN a watch on the VLAN device | `logicalsForLocked` wakes names by `os-name` and by MAC address | The retry of a failed group still finds it. A running group would not be rebuilt | AC-5, with a VLAN unit as a second case | unvalidated |
| A-4 | Linux refuses to bring up a second macvlan with the same MAC address on one card | Read in Linux v6.12 and v7.4, not run. The row is in `docs/architecture/iface/management.md`, "Facts" | The new order of the pass is harmless, and not needed | AC-5 | unvalidated |
| A-5 | After a commit to VPP no virtual device of a group stays in Linux | A card that VPP takes away from Linux takes its macvlans with it. Not traced for a card that stays visible in Linux. The pass runs on the backend of VPP, and does not list the devices of Linux | The old device holds the virtual address in Linux beside the group in VPP | AC-16. If it is false, the interface component deletes its macvlans before it leaves the kernel backend, and that goes to the design | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A wanted group and the running one differ for the length of a commit, and somebody reads `show vrrp` in between | A test that reads at once after a commit | The worker starts within milliseconds of the answer. Tests wait for the state |
| R-2 | The worker repeats a warning every 30 seconds for a card that is missing for days | The log | It waits for the event alone when the card is missing. It repeats only for a group that failed with the card there |
| R-3 | `register_reload_conformance.go` holds a copy of the handlers, and goes on testing the old ones | The fixture stays green when the real handler is broken | The fixture uses the real handlers, over its fake platform |
| R-4 | The pass leaves out a virtual device and nobody notices that the group has none | A group without a device | The group waits, and the doctor finding names it |
| R-5 | `config-committed` does not reach VRRP. The engine waits 5 seconds for the answer, logs the loss as `doctor-plugin-config-unapplied`, and does not send it again | The entry has no ID when its receipt comes | The handlers of VRRP wait for nothing, so the answer comes at once. The next accepted commit ends the entry, and brings the groups of its own config |
| R-6 | A commit B is refused while A is saved but not accepted yet. The restoration brings the config of A back and is accepted, so the groups of A start before A is. When A is then refused too, they stop again | Two commits within the same moment, both refused | The interface component has the same rule (`openReloads.complete`) and then runs the config of A too. A second restoration puts the older groups back |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A router keeps or loses the gateway address of a network. Two routers can both be Active |
| How is it reverted? | One commit, with no change of the config |
| Who else touches this path? | `plan/release/fixes/spec-refused-commit-changes-nothing-1-apply-order.md` orders the applies. Its R-10 is about VRRP and a TAP device of VPP, and this spec removes that case. `plan/release/fixes/spec-iface-apply-on-device-appear.md` applies the config of a card that appears |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A reload that adds a group | → | `OnConfigComplete` of VRRP, its worker, `engine.apply` | `test/vrrp/vrrp-group-added-by-commit.ci` |
| A card that comes back under the same name | → | the watch of the worker, `engine.apply` | `test/vrrp/vrrp-card-replaced.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Ze runs with `lan` and no group. A commit adds the group `gateway` with one virtual address, and no other router is there | The commit is accepted. Within 10 seconds the kernel has a macvlan with the MAC address `00:00:5e:00:01:0a` for VRID 10, and the virtual address on it | None: there was no group |
| AC-2 | A commit adds three groups | The commit is accepted, and its apply waits for no device. All three get their device and their address | None: there was no group |
| AC-3 | `gateway` is Active. A commit removes it and adds `guests`, and a later plugin fails its apply | `gateway` stays Active and goes on sending advertisements with its priority. The kernel has its virtual device alone | The device, the address and the filters of `gateway`, because that config still runs |
| AC-4 | The same commit, rejected by Ze after every plugin applied it | `gateway` stays Active and goes on sending advertisements with its priority. The kernel has its virtual device alone | The device, the address and the filters of `gateway`, because that config still runs |
| AC-5 | A group runs as Backup of a peer. Its card goes, and another card with the same name comes, with no commit | Within 5 seconds of the arrival the group has a virtual device on the new card. It hears the peer and is Backup | None: the old device went with the old card |
| AC-6 | A commit adds a group on an interface whose card is missing. The card comes later | The commit is accepted, and `ze doctor` shows `doctor-vrrp-group-waiting` with the name of the group. After the card came, the group runs and the finding is gone, with no commit | The groups on other cards, because nothing changed for them |
| AC-7 | The interfaces are in VPP with a group. One commit moves them to the kernel, and VPP gives the card back | When that commit has ended, the group runs on the card in Linux, with a virtual device on it. The operator makes no second commit | None: the group in VPP went with VPP |
| AC-8 | One group is Backup of a peer. The virtual device of another group does not come | The first group hears each advertisement of the peer and stays Backup. `show vrrp` answers during the wait | The first group and its device, because its config did not change |
| AC-9 | A commit deletes the bridge `office` together with its group. In another run, the card of a group is missing and a commit changes an address of another interface | Both are accepted. The bridge and the virtual device are gone in the first, and the address is changed in the second | In the second, the group in the config, because it waits for its card |
| AC-10 | A group runs, and its unit sets one of the ARP settings that VRRP needs to another value. A commit changes the description of that interface | The card has the values that VRRP needs after the apply, and after the commit | The group with its state, because its config did not change |
| AC-11 | VPP refuses to add a group of an accepted commit, and takes it later | The commit is accepted, the finding names the group and the answer of VPP, and the group runs after a later attempt | The other groups in VPP, because they did not change |
| AC-12 | A commit removes an Active group and is accepted | The group sends an advertisement with priority 0, and its device and its address are gone | The address of the card itself, because the commit did not change it |
| AC-13 | Commit A adds `gateway` and is saved. Before VRRP has its receipt, commit B adds `guests` beside it and applies. Four runs: the receipt of A comes first; the receipt of B comes first; B fails and then the receipt of A comes; the receipt of A comes and then B fails | While B is open, neither group starts. In the first two runs both groups run at the end, and the receipt of A after the one of B changes nothing. In the last two `gateway` runs, and `guests` never had a device | The groups from before A while a commit is open, because Ze has not accepted another config |
| AC-14 | A group runs. A commit gives its interface another name in the config, on the same card and with the same VRID | The commit is accepted. The group of the new name runs, its virtual device has the same kernel number as before, and it hears a peer | The virtual device, because the card and the VRID are the same |
| AC-15 | VPP has the groups `gateway` and `guests`. A commit removes `gateway` and adds `printers` and `cameras`, and VPP refuses `cameras` | VPP no longer has `gateway`. `guests` and `printers` are in VPP. The finding names `cameras` with the answer of VPP | `guests`, because its config did not change |
| AC-16 | A group runs on the kernel. A commit moves the interfaces to VPP. In one run the Linux name of the card is the name of the interface, in the other it is not | The commit is accepted in both. The group runs in VPP, and Linux has no device with its virtual MAC address | None: the group on the kernel went with the kernel backend |
| AC-17 | A group runs, and its card is pulled out | `ze doctor` shows `doctor-vrrp-group-waiting` with the name of the group, and that its interface has no network card. The finding is gone when the group runs on the card again | The group in the config and its instance, because only a config without it ends it |
| AC-18 | A commit is refused, and the undo of an interface fails, so Ze could not put the running state back. A group of the config from before the commit is waiting for a retry. Then the operator commits again, and the undo works | In between, the groups that run go on, no group starts, and the finding says that a refused commit is not undone yet. After the second commit the waiting group starts | The running groups, because their config is the accepted one |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Adds a gateway address for a network and commits | commit -> check -> accepted -> worker -> virtual device -> election -> address | `vrrp-group-added-by-commit` |
| 2 | Commits a change that Ze refuses | commit -> check -> apply -> failure -> nothing changed in VRRP | `vrrp-refused-commit-keeps-the-gateway` |
| 3 | Replaces a card, or loads its driver again | card event -> watch -> worker -> new virtual device | `vrrp-card-replaced` |
| 4 | Deletes a bridge that has a group | commit -> bridge gone -> virtual device left out -> accepted -> group stopped | `vrrp-bridge-deleted-with-its-group` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestVRRPAppliesWhenTheCommitIsAccepted` (`internal/plugins/vrrp`) | AC-1, AC-2: nothing before the receipt, and the receipt does not wait. Over the real handlers | |
| `TestVRRPFailedCommitChangesNoGroup` (`internal/plugins/vrrp`) | AC-3, AC-4: no priority 0, no new device | |
| `TestVRRPWorkerGoesOnAfterEachEndOfACommit` (`internal/plugins/vrrp`) | A-2: accepted, failed, undone, stopped. After the undo the worker still waits, and the receipt lets it go and writes the recipe again | |
| `TestVRRPReceiptsOfTwoCommits` (`internal/plugins/vrrp`) | AC-13 and A-1: the four runs, over the real handlers and through the callbacks of the SDK, so that the IDs come as the engine sends them | |
| `TestVRRPWaitsWhileARefusedCommitIsNotUndone` (`internal/plugins/vrrp`) | AC-18 | |
| `TestVRRPHandsTheDeviceToARenamedInterface` (`internal/plugins/vrrp`) | AC-14: the registration of the device is there at every moment | |
| `TestVRRPDoctorNamesARunningGroupWithoutACard` (`internal/plugins/vrrp`) | AC-17 | |
| `TestVPPDriverJudgesEachGroupAlone` (`internal/plugins/vrrp/vpp`) | AC-15, and a name that does not resolve: the removal still happens. A removal that VPP refuses does not stop the others | |
| `TestVRRPRebuildsOnAReplacedCard` (`internal/plugins/vrrp`) | AC-5, without and with a VLAN | |
| `TestVRRPGroupWaitsForItsCard` (`internal/plugins/vrrp`) | AC-6, and the delay of the retry | |
| `TestVRRPHearsPeersWhileADeviceIsMissing` (`internal/plugins/vrrp`) | AC-8 | |
| `TestVRRPWritesItsRecipeInAndAfterACommit` (`internal/plugins/vrrp`) | AC-10 | |
| `TestVRRPRetriesAGroupThatVPPRefused` (`internal/plugins/vrrp`) | AC-11, with a fake driver | |
| `TestOwnedMacvlanWaitsForItsParent` (`internal/component/iface`) | AC-9: the pass goes on, and the addresses wait too | |
| `TestOwnedPassDeletesBeforeItMakes` (`internal/component/iface`) | AC-5: the old device on the new card. The fake backend refuses a second macvlan with the same MAC address, as Linux does | |
| `TestOwnedPassOnABackendWithoutMacvlans` (`internal/component/iface`) | AC-16: the pass goes on. An error of another kind still fails it | |

`TestEngineWaitsForALateVirtualMACDevice` and `TestEngineAnnouncesNothingBeforeTheVirtualMACDevice` carry RFC tags. They stay as they are.

### Boundary Tests (numeric inputs)
No numeric input is added.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vrrp-group-added-by-commit` | `test/vrrp/vrrp-group-added-by-commit.ci`, a draft in `test/draft/vrrp/` today | AC-1 | drafted, and red at step 6 on kernel 7.4.0-ze (2027-01-02) |
| `vrrp-refused-commit-keeps-the-gateway` | `test/vrrp/vrrp-refused-commit-keeps-the-gateway.ci` | AC-3 | |
| `vrrp-card-replaced` | `test/vrrp/vrrp-card-replaced.ci` | AC-5, AC-6 and AC-17 | |
| `vrrp-interface-renamed` | `test/vrrp/vrrp-interface-renamed.ci` | AC-14 | |
| `vrrp-bridge-deleted-with-its-group` | `test/vrrp/vrrp-bridge-deleted-with-its-group.ci` | AC-9 | |
| `TestVRRPFollowsTheCardBackToLinux` | `internal/plugins/vrrp/vpp`, a Go test with a real VPP, beside `TestVPPVRRPDeployment`. It runs Ze and makes the one commit of AC-7. A test that calls the driver alone does not prove it | AC-7 | |
| `TestVRRPMovesToVPPInOneCommit` | the same place and the same way | AC-16, and A-5 | |

AC-12 has its proof in `test/vrrp/vrrp-instance-up.ci`, which removes a group by a reload, and in the tests of the state machine.

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `vrrp-mastership-keepalived`, unchanged | `test/interop/scenarios/` | keepalived | No message and no timer changes, so it has to stay green | |

## Subsystems changed
- `internal/plugins/vrrp` - the list of open commits and its handlers, the worker, the wait without a lock, the result for each group, the shared virtual device, the finding for a group that waits, the conformance fixture
- `internal/plugins/vrrp/vpp` - the driver judges each group alone
- `internal/component/iface` - the pass over the virtual devices leaves out one whose card is missing or that the backend cannot make, and deletes macvlans before it makes them
- `internal/plugins/iface/vpp` - the error that says that this backend has no virtual devices. The backends without Linux answer the same

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No config word and no RPC |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | No command |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | N-A | No RPC. The functional tests are above |
| Pipe completeness | N-A | No output changes |
| Env var registration | N-A | No setting |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | `doctor-vrrp-group-waiting`, phase runtime, declared in `sdkRegistration`, its text in `internal/plugins/vrrp/doctor.go` |
| Prometheus counters/metrics | No | `ze_vrrp_state` has no series for a group that does not run, as today |
| BGP family surface | N-A | No BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/vrrp.md`: the new tests are evidence. Not read yet |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | No registration field that `docs/guide/plugins.md` lists |
| 6 | Has a user guide page? | Yes | `docs/guide/vrrp.md`: when a group starts, the finding, a card that comes back. It says that a group follows a moved card "on the next commit", and that a group that never started "waits for the next configuration apply". Both are wrong after this work |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | No | The tagged tests stay |
| 10 | Test infrastructure changed? | No | - |
| 11 | A comparison lists it? | No | No capability is added |
| 12 | Internal architecture changed? | Yes | `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md`, `docs/architecture/config/transaction-protocol.md` ("Phase 2: Apply", and "Completion": a plugin that applies on the receipt finds its commit by the ID that `config-committed` gave it), `docs/features/interfaces.md` ("Plugin-Owned Devices (Macvlan)": the order of the pass, what it leaves out, and the mode, which the page calls always bridge while VRRP asks for private) |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, command or inventory changed? | Yes | The list of doctor codes, which is generated |
| 16 | Changed source file referenced by doc anchors? | Yes | `./le spec citation anchors spec plan/release/fixes/spec-vrrp-follows-a-commit.md`, at the start of the phase |
| 17 | Existing docs show examples for this area? | Yes | `docs/guide/vrrp.md`. The examples stay valid |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/vrrp.md` | The evidence | 1 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vrrp.md`, `docs/features/interfaces.md` | When a group starts, what a group that waits looks like, the card that is missing, and the order of the pass and the mode of a virtual device | 2 and 3 |
| Website-only | `website/use-cases/igp-edge/index.md`, `website/guides/index.md`, `website/labs/bgp-interop/index.html` name VRRP. Not read yet | nothing known | 2 |
| Comparison | none: no capability is added | nothing | - |
| Wiki | follows `docs/guide/vrrp.md` and `docs/features/interfaces.md` | the same | wiki sync |

## Design presentation

### What changes

A VRRP group starts, changes and stops when Ze has accepted the commit, and not before. When a commit fails, no group has changed. A group also follows its card: when the card comes back or is replaced, the group runs on it, with no commit. And one group that cannot start no longer holds back the others, in VPP as on the kernel.

### Before and after

1. The operator adds this and commits:

```
interface {
	ethernet lan {
		unit 0 {
			ipv4 {
				address [ 192.0.2.251/24 ];
				vrrp {
					group gateway {
						vrid 10;
						virtual-address [ 192.0.2.1 ];
					}
				}
			}
		}
	}
}
```

   Before: the commit takes 10 seconds longer and is accepted, and nobody answers for 192.0.2.1. The log says `vrrp: instance create failed; the group will not start until the configuration is applied again`. After: the commit takes its usual time, and the router serves 192.0.2.1 after the election.
2. The same commit, on a router that is the standby for another network. Before: that standby hears nothing for 10 seconds, and declares itself Active beside the router that is. After: it stays standby.
3. A commit removes `gateway` and then fails. Before: 192.0.2.1 is gone, although the config still has the group. After: `gateway` never stopped.
4. VPP stops and gives the card of `lan` back to Linux. Before: the group hears no other router on it, and declares itself Active. After: it runs on that card.
5. The card of `lan` is missing. Before: every commit that changes an interface is refused. After: commits work, and `ze doctor` shows this until the card is back, also for a group that ran before:

```
doctor-vrrp-group-waiting: VRRP group gateway (VRID 10) on lan unit 0 does not run: lan has no network card. Ze starts it when the card is there.
fix: ze show interface
```

How the pieces fit:

```
commit > check > apply: VRRP only keeps the new groups, with the ID of the commit
                   | accepted                       | failed, and all undone
                   v                                v
               the new groups count           the new groups are dropped
                   |                                |
                   v     no other commit is open    v
card events >  worker of VRRP  <--------------------+
retry       >      |
                   v
        compare wanted and running groups > interface component: virtual device
                                          > VPP: its own VRRP
```

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| The interface component makes the devices once its own sections are applied | It cures the first defect alone. VRRP would still act before the commit is accepted, so an undo has to bring back a group that has already told its peers that it left. It also meets the TAP device of VPP |
| VRRP applies inside `config-complete` and waits there | It needs the receipt of the interface component to come first, and only the order of the names gives that. A device that does not come would hold the end of the commit, and give an error for a commit that runs |
| VRRP gets operations of its own | The device would still wait for the end of the commit, and the undo has the same fault with the peers |
| A longer wait, or no wait | The device cannot come before the commit ends, however long VRRP waits. Without the wait the group opens its sockets on a device that is not there |

### Documents departed from

- `docs/architecture/config/transaction-protocol.md`, "Phase 2: Apply": "Plugins apply their changes from the candidate diffs." After this work the page says that a plugin can keep its change in this phase and apply it when the commit is accepted, that VRRP does, and why: what it does is seen by other routers, and no undo takes that back.
- `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, "The virtual router lives on the RESOLVED device": "`apply` runs only on a config event". After this work the page says that it also runs when a card comes and when a group failed.
- `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, "VPP data plane and exact-or-reject backend dispatch": the driver "unwinds partial batch failures". After this work the page says that each group is judged alone, that a group that the config removed always leaves first, and what stays as it is ("One bad group in VPP").
- `docs/features/interfaces.md`, "Plugin-Owned Devices (Macvlan)", "Reconcile ordering": today registered devices are made first, and "Then the orphan scan deletes any macvlan, bridge or veth" that nobody registers. After this work macvlans that nobody registers are deleted first, and the page says why: two of them can have one MAC address, and Linux refuses to bring the second one up.
- `docs/features/interfaces.md`, the same section: "Non-kernel backends (VPP, non-Linux) reject `CreateMacvlanDevice` fail-closed (exact-or-reject)." After this work the page says that the backend still refuses, that the pass leaves the device out, and that its owner reports it.
- `docs/features/interfaces.md`, the same section: "mode is always bridge (no field)." This is wrong today. After this work the page says that the owner chooses the mode, and that VRRP uses private mode.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | VPP is restarting when you commit the group `gateway` | (a), recommended: the commit is accepted, `ze doctor` names `gateway`, and it starts when VPP answers. (b): the commit is refused. For that, VRRP has to apply to VPP before the commit is accepted, so a refused commit could change what runs in VPP | |

## Implementation Steps

1. **Phase: Wiring and the commit** -- the list of open commits, the worker, the result for each group of the kernel engine, the retry, the wait without a lock, and the recipe in the apply and at the receipt
   - Tests: `vrrp-group-added-by-commit`, `vrrp-refused-commit-keeps-the-gateway`, and the unit tests of AC-1 to AC-4, AC-8, AC-10, AC-13 and AC-18. All red first
   - Verify: the draft is red for the reason in its header, and green after
   - Pages: `docs/architecture/config/transaction-protocol.md` ("Phase 2: Apply", "Completion"), `docs/architecture/vrrp/`
2. **Phase: The card** -- the watch, the finding, the shared virtual device, and the order of the pass in the interface component
   - Tests: `vrrp-card-replaced`, `vrrp-interface-renamed`, and the unit tests of AC-5, AC-6, AC-14 and AC-17
   - Pages: `docs/features/interfaces.md` (the order of the pass, and the mode), `docs/guide/vrrp.md`
3. **Phase: A device that cannot be made** -- the pass leaves out the device whose card is missing or that the backend cannot make, and its addresses
   - Tests: `vrrp-bridge-deleted-with-its-group`, `TestOwnedMacvlanWaitsForItsParent`, `TestOwnedPassOnABackendWithoutMacvlans`
   - Pages: `docs/features/interfaces.md` (what the pass leaves out)
4. **Phase: VPP** -- the driver judges each group alone
   - Tests: `TestVPPDriverJudgesEachGroupAlone`, `TestVRRPRetriesAGroupThatVPPRefused`, `TestVRRPFollowsTheCardBackToLinux`, `TestVRRPMovesToVPPInOneCommit`
   - Pages: `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` ("VPP data plane and exact-or-reject backend dispatch")

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC has its code and its test |
| Feature completeness | Each path that ends a commit lets the worker go on |
| Correctness | No group changes between the apply and the receipt, on both backends |
| Naming | The messages name the group and the interface as the config does |
| Data flow | Only the start and the worker call `backendHost.apply` |
| Operator errors and doctor codes | The messages of `engine.go` that say "until the configuration is applied again" are gone |
| Goroutines | The worker stops and is joined before `host.stop` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| VRRP acts on the end of a commit | `grep -n OnConfigComplete internal/plugins/vrrp/register.go` |
| No message asks for another commit | `grep -rn "applied again" internal/plugins/vrrp` finds nothing |
| The draft is promoted | `ls test/vrrp/vrrp-group-added-by-commit.ci` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| A peer cannot wake the worker | Only the config, link events and its own timer do |
| No group without its filters | A group that the worker starts sets its Backup filter first, as `run` does today |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Functional test fails | Check the AC: wrong AC to the design, correct AC to the code |
| A-1 is wrong | The design: VRRP cannot tell from which commit its new groups are |
| A-5 is wrong | The design: the interface component deletes its macvlans before it leaves the kernel backend |
| 3 fix attempts failed | Stop and report all three |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

None.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One worker for the accepted commit, the card and the retry | A call in each place | Each of them needs the same comparison, and only one caller may change the set of groups |
| The wait keeps its 10 seconds | No limit | A device that the kernel refuses has to show in the log. The next attempt follows anyway |
| A list of open commits, each with its ID | One place for the groups of one commit | Two commits can be open, and the receipt of the older one can come last. With one place it would start the groups of the newer one, or bring back those of the older one |
| No time limit while a refused commit is not undone | The worker goes on after some minutes | The interface component waits for the same end, so no virtual device would come. The running groups are the right ones |
| The groups of VPP one by one | The set as a whole, with a retry of the set | With the set, one bad group holds back every new one for as long as it is bad, and a removed group stays |
| The old owner of a virtual device hands it to the new one | A pass that reads the registry again before each deletion | The registration never goes, so there is no moment to guard |

## Known Limitations
- A first `interface` block that a commit adds starts VRRP on the new config, before the commit is checked. `plan/release/fixes/spec-refused-commit-changes-nothing-3-start-on-the-running-config.md` owns plugins that a commit starts.
- A commit gives a unit a real address that is also the virtual address of its group, and the group is Active. The interface component adds the address in the commit. The filter that keeps the card from answering ARP and Neighbor Discovery for it with its own MAC address (RFC 9568, 8.1.2 and 8.2.2) needs the new config of the group, and so comes when the commit is accepted. In between, the router can answer with both MAC addresses. Today that time is there too, from the apply of the interfaces to the apply of VRRP. After this work it lasts to the acceptance, which is some seconds when several routing protocols apply. A host that learned the MAC address of the card still reaches this router, and loses its gateway at a failover until it asks again. VRRP does not set the filter earlier, because a refused commit would then have changed the firewall.
- In VPP, a group that VPP refuses to remove, and a changed group that VPP refuses to add again: "One bad group in VPP".
- A commit that removes the last group and moves the firewall to VPP is checked with the filters of that group, today and after. The operator makes two commits.

## RFC Documentation

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 9568, 8.1.2 and 8.2.2 | A group with only `vrid` and `virtual-address`: nothing is announced before the virtual device is there | `accept-mode`, `version 2`, `track`: not touched | `TestEngineWaitsForALateVirtualMACDevice`, `TestEngineAnnouncesNothingBeforeTheVirtualMACDevice` | The suite of `test/vrrp` |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by the main thread: `./le test unit pkg path <directory>` and the lint for each directory under "Subsystems changed", and `./le test qemu ci test <path>` for each `.ci` of `test/vrrp`
- [ ] Every A-N confirmed or broken
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete the `/ze-review` gate, land Commit A and Commit B
