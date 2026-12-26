# Spec: vpp-nat44-pool-ownership

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported, so this VPP work no longer holds it. It stays owed before VPP is announced as supported. Earlier release reason: Under `firewall backend vpp`, an snat pool config is accepted that VPP cannot apply, a failed apply leaves addresses pooled with no owner, a second apply of an unchanged snat term fails, and a removed term's addresses are never released: configuration and lifecycle correctness of a shipped backend. |
| RFC gaps | - |
| Depends | - |
| Phase | 6/6 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Make NAT on the VPP firewall backend do what the same configuration does on
Linux, or refuse it at commit with the reason and the fix.

The skeleton of this spec covered the snat address pool alone. The design pass
read the whole NAT path and found that no accepted NAT form does its work on VPP
today:

| Form | What happens on VPP today |
|------|---------------------------|
| `dnat` | The mapping is made for the external address 0.0.0.0, so no real packet matches it. The `destination-address` of the term is dropped. `source-address` is accepted and never applied |
| `snat` | The addresses enter the pool, every interface is marked inside and none outside, so nothing is translated |
| `masquerade` | Every interface is marked as an output interface and the pool stays empty, so VPP has no address to translate to. It drops each new connection that leaves, and forwarding stops |
| Any NAT, second commit | An unchanged `snat` or `dnat` term fails, because VPP answers that the address or the mapping already exists |
| Any NAT, last chain removed | Nothing is removed from VPP |
| Any NAT, failed commit | The undo deletes state of the earlier commit, and VPP stays half programmed |

The goal has four parts:

1. The configuration that Linux operators already write (`output-interface` with
   `masquerade` or `snat`, `input-interface` with `dnat`) translates on VPP, and
   the replies are translated back.
2. Every other NAT form is refused at commit, with its fix.
3. Ze marks its NAT state inside VPP, so it recognizes it after a Ze restart. It
   deletes only what it marked.
4. An unchanged configuration writes nothing, a removed one leaves nothing, and a
   failed one leaves VPP as it was. An orderly stop of Ze removes Ze's NAT with
   all its other tables, unless `flush-on-shutdown` is false.

The pool defects came from comparing recent VyOS fixes against Ze (2026-11-08):
VyOS T9473 (`9365e7cdc`, `036bed6e0`, `a95094379`) refuses external NAT ranges
that overlap. This design refuses the wider case, a second source NAT term.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - what every change respects
  → Constraint: "A backend that cannot apply a config exactly refuses it at verify. It never approximates."
- [ ] `docs/architecture/firewall/README.md` - backend contract, reconcile lock, error meaning
  → Constraint: a plain error of `Apply` means the dataplane holds the tables from before the call. A failed undo wraps `sdk.ErrRunningConfigLost`, and a change that got no answer wraps `ErrApplyUnconfirmed`.
  → Constraint: `ApplyAll` serializes every apply, so the backend needs no lock of its own against a second apply.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - what the VPP backend programs, the order of an apply, adoption after a restart
  → Decision: discovery, binding and deletion failures fail the apply. The NAT step follows the same rule.
  → Constraint: limits and NAT never stand together. This spec keeps that refusal.
  → Constraint: a VPP that Ze starts loads `nat_plugin.so` only for a chain of type `nat`. A VPP without the plugin has no NAT message, and an apply without NAT must succeed on it.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - who owns which table
  → Constraint: every apply carries the merged tables of all owners, so a NAT chain of any owner counts.
  → Constraint: Rule 3. An orderly stop applies an empty set of tables through the active backend, and `flush-on-shutdown` is true by default. So it removes Ze's NAT from VPP. SIGKILL, a panic and a power loss bypass it, and so does `flush-on-shutdown false`.
  → Decision: Rule 1a. An owner whose change the firewall did not take tries again, every 30 seconds for FlowSpec. The apply that an interface event starts follows this pattern.
- [ ] `docs/architecture/vpp-host-tuning.md`, `internal/component/vpp/README.md` - the VPP component
  → Constraint: nothing here changes `startup.conf`.
- [ ] `docs/research/vpp-deployment-reference.md`, "VPP Interface Role Registry and Validation"
  → Decision: a NAT chain now names one interface, so the firewall reports that interface to the role registry.
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - how fib-vpp knows its own routes
  → Decision: ownership is a mark inside VPP that a later Ze reads, never a record on Ze's side alone.
- [ ] `docs/architecture/iface/README.md`, `internal/plugins/iface/README.md` - the interface backends
  → Constraint: the interface backend owns the names and tags of interfaces. The firewall only reads them.
  → Constraint: Ze has no DHCP client on VPP. The containers `dhcp` and `dhcpv6` of `ze-iface-conf.yang` carry `ze:backend "kernel"`, so an address on VPP changes by configuration alone.
- [ ] `docs/architecture/le-tooling.md`, `internal/le/README.md` - the home of the real-VPP scenarios
  → Constraint: a scenario is one row of the table of `./le test deployment vpp`, not a second runner.
- [ ] `docs/guide/firewall.md` - "NAT rule placement in nftables", "NAT Exclude", "SNAT Address Ranges", "VPP backend: compatibility and limits"
  → Constraint: the meaning an operator reads there is the Linux one, and it is the meaning on both backends.

### RFC Summaries (Scope: protocol)
N-A: Scope is plugin. No protocol of a peer changes.

**Key insights:** (minimal context to resume after compaction)
- VPP's NAT44 output feature on ONE interface does what Linux does with `masquerade` in `postrouting` and `dnat` in `prerouting` on that interface. No inside interface is needed.
- The pool of VPP is global, so one source NAT term is all VPP can hold exactly.
- A pool address and an interface feature carry no tag in VPP. A static mapping carries one of 64 octets. Two mappings that no packet can match are therefore Ze's ownership records.
- Forwarding must be on, or VPP drops every TCP and UDP packet to the router itself that has no NAT session.
- NAT lets no packet in that arrives with TTL 1, also not one for the router itself, and an outside host that opens a connection with it gets no message. A directly connected eBGP neighbour that sends TTL 1 loses its session. No mode of NAT44-ED or `nat44-ei` avoids it. The plugin `cnat` has no such test, but it cannot hold this design ("Alternatives set aside"). So it is a stated limitation.
- VPP takes the output feature away with a deleted interface. A tunnel whose endpoints change is deleted and made again, so a commit without a firewall change can end NAT. Each `created` or `up` of the outside interface starts an apply.
- VPP answers -6 when it deletes an interface-bound pool entry whose address the pool does not hold, although the entry is gone. The list of entries says what happened, not the answer.
- VPP takes no interface-bound entry while the pool holds the address of that interface, and it takes the address away with the entry. So a change between `masquerade` and an `snat` range that holds this address ends the connections on it.
- Changing the firewall backend alone to `kernel` is refused while VPP carries the interfaces. The fix in a message names both backends (`kernelFix` in `classify.go`).

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/plugins/firewall/vpp/verify.go` - `verifyNATChain` checks each term alone and never reads the hook or the policy of the chain. `verifyNATTerm` accepts `drop` and `flow-offload` beside a NAT action, a port on `snat`, and `masquerade` in a table of family `inet` or `ip6`. `verifyNATDestMatches` accepts `source-address` and any protocol with `dnat`. `output-interface` and `input-interface` are refused everywhere.
- [ ] `internal/plugins/firewall/vpp/nat_linux.go` - `applyNATChains` returns at once with no NAT chain. `buildDNATMapping` leaves the external address empty, takes the first port of a range and ignores the end of the target address and port. `applySNAT` adds the whole range and marks every interface inside. `applyMasquerade` marks every interface as output and adds no address. `cleanupNATOrphans` compares the tag alone, so a changed `dnat` term keeps its old mapping, and a failed delete is a warning.
- [ ] `internal/plugins/firewall/vpp/backend_linux.go` - `reconcileWithOps` runs the NAT step after the ACLs on every apply. The error of the NAT step always reports the running configuration as lost.
- [ ] `internal/plugins/firewall/vpp/reconcile_linux.go`, `internal/plugins/firewall/vpp/answer_linux.go` - the plan, write and undo of ACLs and limits, and what a failed request can have done.
- [ ] `internal/plugins/firewall/vpp/ops.go` - the seam to VPP. It dumps static mappings and NAT interfaces, and no pool address.
- [ ] `internal/plugins/firewall/vpp/interface_roles.go` - answers no usage, because NAT was global.
- [ ] `internal/plugins/firewall/vpp/restored_linux.go`, `internal/component/firewall/reapply.go` - the reapply after a VPP restart. `ReapplyBackend` reports each failure as a restarted dataplane whose traffic is not filtered, with `ze request plugin restart firewall` as fix, and nothing tries again.
- [ ] `internal/plugins/firewall/vpp/register_startup.go` - loads `nat_plugin.so` for a chain of type `nat` and declares each message the backend sends.
- [ ] `internal/component/firewall/validate_nft_nat.go` - the hooks that the kernel accepts for each NAT action.
- [ ] `internal/plugins/firewall/nft/lower_linux.go` - `lowerNAT`, `lowerMasquerade`: the Linux meaning of each form.
- [ ] `internal/component/firewall/config.go` - `parseNATSpec`, `parseMasquerade`: every form the configuration can hold.
- [ ] `internal/plugins/iface/vpp/kept.go` - the tag `ze:<name>` on each interface Ze makes, and the `created` event. `keepTunnel` deletes a tunnel whose endpoints changed, and it is then made again.
- [ ] `internal/component/iface/config_apply.go`, `internal/component/iface/operation.go` - the order in which an address is replaced. `reconcileOnReadyWithJournal`, which a start runs, adds the new one first. The operations of a commit remove the old one first.
- [ ] `internal/component/plugin/server/routing_activate.go` - `partitionBootStages`: at a start the interfaces are applied in Stage 1, and the firewall in Stage 3.
- [ ] `internal/component/config/tree_validators.go`, `internal/plugins/iface/vpp/verify_lacp.go` - a check of the whole configuration tree, run at commit and `ze config validate`.
- [ ] `internal/component/vpp/verify_refs.go` - the interface role registry.
- [ ] `internal/le/test/deployment/vppevidence.go` - the table of twelve real-VPP scenarios, `firewall-acl` among them.

**The Linux meaning, which is the meaning on both backends:**

| Form | On Linux today |
|------|----------------|
| `masquerade` with `output-interface` | A new connection that leaves by that interface gets the address the interface has. Replies are translated back |
| `snat { to A-B; }` with `output-interface` | The same, with an address of the range |
| `dnat { to H:P; }` with `input-interface`, address, protocol and port | A new connection that arrives there goes to host H, port P. Its replies leave with the original address |
| A packet that no NAT term matches | It passes untranslated, traffic to the router itself included |
| A packet the router sends | `postrouting` translates it too |
| Ze stops | An orderly stop removes Ze's tables, NAT included. With `flush-on-shutdown false`, and after a crash, they stay and keep translating |

**Behavior to preserve:** (unless the user explicitly said to change it)
- NAT state in VPP that Ze did not make is never deleted.
- A limit beside a NAT chain is refused.
- `source-address` with `snat` or `masquerade` stays refused.
- The kernel backend does not change.

**Behavior to change:** (only what the user asked for)
- The three NAT forms of the table above work on VPP, and all others are refused at commit.
- A reload, a removal, a failed apply and a Ze restart each leave exactly Ze's configured NAT in VPP. An orderly stop with the default `flush-on-shutdown` leaves none of it.
- `snat` and `masquerade` with a match other than `output-interface` stay refused, and so does `dnat` with a match that a VPP mapping cannot hold. Each message gains a fix that works.
- `snat` with no `output-interface`, accepted today, is refused. It translated nothing.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| VPP firewall verifier | `internal/plugins/firewall/vpp/verify.go` `Verify`, `verifyNATChain` | Checks NAT terms one by one | Extends: chain checks, and one check over the NAT of all tables |
| Shared plan of verifier and apply | `internal/plugins/firewall/vpp/classify.go` `planTerm` | The verifier and the apply ask one function, so they cannot disagree | Extends the pattern: one NAT planner answers the wanted NAT state or the refusal, and both ask it |
| ACL read, write, undo | `internal/plugins/firewall/vpp/reconcile_linux.go` `planACLs`, `programACLs`, `undoApply` | Reads everything before the first write, and undoes each write | Extends: the NAT read joins the read phase, and each NAT write registers its undo |
| ACL ownership tag | `docs/architecture/firewall/fw-6-firewall-vpp.md`, "Startup adoption and orphan cleanup" | The tag in VPP says which ACL is Ze's | Extends the pattern: `dnat` mappings keep their tag, and two record mappings do it for the pool and the interface |
| Static mapping sweep | `internal/plugins/firewall/vpp/nat_linux.go` `cleanupNATOrphans` | Deletes tagged mappings no term names | Replaces: whole mappings are compared, and a failed delete fails the apply |
| Interface name tag | `internal/plugins/iface/vpp/kept.go` `madeTagPrefix`, `madeName` | VPP holds the Ze name of an interface Ze made | Extends: the firewall reads the same tag to find the outside interface. The reader moves to the VPP component, which both import |
| Interface role registry | `internal/component/vpp/verify_refs.go` `RegisterInterfaceRoleProvider` | Refuses incompatible uses and the deletion of a used interface | Extends: the firewall reports the outside interface as `RoleFeature` |
| Whole-tree check | `internal/component/config/tree_validators.go` `RegisterTreeValidator` | Runs a check over the full configuration at commit and validate | Extends: one check for a masquerade interface with several addresses |
| Reapply after a VPP restart | `internal/plugins/firewall/vpp/restored_linux.go` `followRestoredInterfaces` | Applies all tables again once the interfaces are back | Extends: the same reapply runs when the outside interface appears, or is deleted and made again |
| Report of a failed reapply | `internal/component/firewall/reapply.go` `ReapplyBackend`, `doctor-firewall-reapply` | Says for every caller that VPP restarted and that traffic is not filtered. Its fix restarts the firewall plugin | Extends: the caller names its cause. The report after a VPP restart does not change. After an interface event the report is `doctor-firewall-vpp-nat-reapply` |
| Another try after a change that the firewall did not take | `internal/plugins/flowspec-firewall/apply.go` `retryInterval`, `retryRules` | Tries again every 30 seconds, and a success stops it | Extends the pattern: the apply of an interface event does the same |
| Flush at an orderly stop | `internal/component/firewall/engine.go` `flushOnStop`, `internal/component/firewall/registry.go` `FlushAllTables` | Applies an empty set of tables through the active backend when `flush-on-shutdown` is true | Does not change. The empty set reaches the NAT removal of this spec, so no code for the stop is added |
| The fix text for a form VPP cannot hold | `internal/plugins/firewall/vpp/classify.go` `kernelFix` | Names both backends, because Ze refuses the kernel firewall while VPP carries the interfaces | Extends: the NAT refusals use it |
| Refusal of limits beside NAT | `internal/plugins/firewall/vpp/limit_neighbors.go` `refuseLimitsBesideNAT` | Refuses them at verify and apply | Does not change |
| Real-VPP scenarios | `internal/le/test/deployment/vppevidence.go` `scenarioRuns` | Runs each scenario against one VPP container | Extends: one more scenario |
| VPP stub | `plan/post-release/features/spec-finish-vpp-stub.md` | Answers no NAT message | Does not apply: the proof runs on a real VPP and in unit tests, so this spec does not wait for the stub |
| Subscriber NAT with ports per customer | `plan/post-release/features/spec-nat44-customer-napt.md` | A skeleton with its own owner questions | Does not apply: another feature |

## Design documents

Read on 2026-12-24. Many rows concern BGP, MPLS, packaging, PPPoE or the tools.
They are listed because their pages are derived for this spec. The design does not
touch their subjects.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door of every change | "A backend that cannot apply a config exactly refuses it at verify. It never" | agrees | Each NAT form is either exact or refused at commit |
| `docs/architecture/firewall/README.md` | Backend abstraction, concurrency, and deadlines | the parent page of the backend | "An error of `Apply` MUST say what the dataplane holds." | agrees | The NAT step undoes its writes and says so. Today it always reports the configuration as lost |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | NAT does not translate yet | the `// Design:` page of the backend | "every VPP interface is marked inside, and none is marked outside" | agrees | The page names this as the defect, and the design repairs it: the one interface the term names gets the output feature. Until 2026-12-24 the page presented the marking as working NAT ("marks every VPP interface as inside"), and this row said `departs`. The page was corrected because the marking translates nothing |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | NAT does not translate yet | the `// Design:` page of the backend | "The destination and source address matches of the term are accepted and not applied" | agrees | The page names this as the defect. The design refuses the source match, and the destination match becomes the external address and is required. Until 2026-12-24 the page said that both matches "are accepted with it" and not that they do nothing, and this row said `departs`. The page was corrected because the backend never applied them |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | One filter chain in each direction | the `// Design:` page of the backend | "VPP filters a packet where it arrives" | agrees | The rule for filter chains beside NAT rests on it |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | The order of an apply | the `// Design:` page of the backend | "The NAT step deletes mappings that it does not put back, and its undo can remove what an earlier commit added" | agrees | The page names this as what a failure leaves today. The design undoes each NAT write, so step 4 answers as steps 2 and 3 do. Until 2026-12-24 the page said "A NAT apply deletes mappings and keeps no record of them", and this row said `departs`. The page was corrected because the undo also removes addresses of an earlier commit |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Startup adoption and orphan cleanup | the `// Design:` page of the backend | "Discovery, binding and deletion failures fail the apply rather than reporting" | agrees | NAT follows the same rule |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | After a VPP restart | the `// Design:` page of the backend | "The backend waits until the interface component has put the interfaces back" | agrees | NAT binds to an interface too, and uses the same signal |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Limits and NAT | the `// Design:` page of the backend | "the verifier and the apply refuse every limit while any table has a chain of type" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Incompatible Role Matrix | a page this spec modifies | "because the backend marks every interface for it" | agrees | The page gives this as the reason why a NAT chain reports no interface, and says that the marking translates nothing. With this design a NAT chain names one interface and reports it. Filter ACLs stay on every interface and report none. Until 2026-12-24 the page said that the "provider intentionally emits no usages" for NAT44 chains, and this row said `departs`. The page was corrected because that presented the marking as intended |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-1 | "The NAT44-ED output feature of VPP v26.06, on one interface alone, runs NAT on what arrives there and on what leaves there. A leaving packet with no session gets one from the address pool, and an arriving packet that matches a static mapping gets one from the mapping. Each session holds both directions, so replies are translated back. No interface has to be marked inside." | agrees | The design marks the outside interface alone |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-2 | "With NAT44-ED forwarding on in VPP v26.06 and the output feature on an interface, a connection from outside to the router's own address, with no static mapping, reaches the router when its packets arrive with a TTL above 1, and its answers leave untranslated." | agrees | AC-4 rests on it, and states the same TTL. It was measured on 2026-12-24 |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-3 | "VPP v26.06 accepts a NAT44-ED static mapping of any IP protocol number, and looks up the mapping of a packet that is not TCP, UDP or ICMP with port 0. So a mapping of protocol 255 with a port other than 0 matches no packet." | agrees | The two ownership records use such mappings |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-4 | "The VPP v26.06 binary API lists the NAT44-ED pool addresses, the interfaces whose address follows into the pool, the static mappings with their tag, the inside and outside interfaces, and the output interfaces, each with a request of its own. Identity mappings and load-balanced mappings are not in the static mapping list: each has a list of its own." | agrees | The read phase sends each request. Ze writes no identity and no load-balanced mapping |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-5 | "When a VPP v26.06 interface is bound to the NAT44-ED pool, the pool takes one address of it. VPP ignores an address that is added while the pool holds one, and takes no other address when that one is removed. So removing the old address before adding the new one moves the pool, and adding the new one first leaves the pool empty." | agrees | The apply repairs an entry whose pool address is gone. This happens at a start whose configuration holds a new address (AC-20) |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-5 | "When a VPP v26.06 interface is bound to the NAT44-ED pool and has an address that the pool does not hold, the request that deletes the binding answers -6 (`NO_SUCH_ENTRY`) although it removes the binding. Binding the interface again puts its address into the pool." | agrees | The repair meets this answer each time. The apply reads the entries back before it judges it (AC-21) |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-6 | "On VPP v26.06 with the NAT44-ED output feature on an interface, a TCP connection that the router itself opens through that interface works when the answers arrive with a TTL above 1, from VPP's own TCP stack and from a Linux TAP paired by linux-cp." | agrees | AC-4 rests on it, and states the same TTL. It was measured on 2026-12-24 |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-7 | "The VPP v26.06 static mapping list gives both addresses, both ports, the protocol, the table, the flags and the tag of a mapping. A mapping bound to an interface that has an address is listed twice with the same tag: once with the interface index, and once with the address in its place. The entry with the interface index does not say whether the mapping is for arriving connections only." | agrees | The apply compares whole `dnat` mappings. For the outside record it reads the entry with the interface index and skips the other |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does with an empty pool or with forwarding off | "In VPP v26.06, a new connection that leaves through a NAT44-ED output interface while the address pool is empty is dropped. With forwarding off, which is the state after NAT44 is enabled, a TCP or UDP packet that arrives there with no session and no mapping is dropped, one to the router's own address included. Only DHCP answers pass, and a ping to the address of that interface." | agrees | The write phase turns forwarding on and fills the pool before the interface gets the feature |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, filter chains beside NAT | "On VPP v26.06 with the NAT44-ED output feature on an interface, NAT translates an arriving packet after the ACLs on arriving packets have read it, and a leaving packet before the ACLs on leaving packets read it." | agrees | AC-16 refuses the filter terms that would read another address than on Linux |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, R-6 and A-10 | "When an address is removed from the NAT44-ED pool of VPP v26.06, VPP deletes each session that uses this address, except the sessions that a static mapping made." | agrees | AC-6 and AC-22 say which connections end |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, the undo of a range | "A VPP v26.06 request that adds a range of NAT44-ED pool addresses stops at the first address that the pool already holds and answers an error. The addresses before it stay in the pool. A request that deletes a range stops the same way at the first address that the pool does not hold." | agrees | Ze asks only for addresses that the pool list says it can add or delete, and the undo reads the pool again |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-10 and A-11 | "VPP v26.06 refuses to bind an interface to the NAT44-ED pool while the pool holds the first address of that interface, and then keeps no binding. When a binding is deleted, VPP also removes the first address of the interface from the pool." | agrees | A change between `snat` and `masquerade` on the address of the interface has an order of its own (AC-22) |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-15 | "VPP v26.06 refuses to delete the binding of an interface to the NAT44-ED pool while no interface has that index. The binding stays when VPP deletes the interface, and it applies to a later interface that gets the same index." | agrees | The outside record stays as long as the entry, and the next new interface starts an apply (AC-24) |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-12 | "VPP v26.06 holds one NAT44-ED static mapping for each external address, external port and protocol. It refuses a second one with the same three values." | agrees | The records have ports that cannot meet (AC-23), and two `dnat` terms of one address, protocol and port are refused |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, R-7 and A-13 | "On VPP v26.06 with the NAT44-ED output feature on an interface, a leaving TCP packet with no session is dropped unless it opens a connection (SYN without ACK). An arriving TCP packet with no session is dropped when it matches a static mapping and does not open a connection. One that matches no mapping passes when forwarding is on." | agrees | A difference from Linux that the guide states |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-14 | "VPP v26.06 answers ARP requests for each NAT44-ED pool address and for the external address of each static mapping, on an interface with the output feature, when the asker is on the subnet of that interface." | agrees | A difference from Linux that the guide states |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-16 and A-17 | "With NAT44-ED forwarding on in VPP v26.06, the output feature on an interface, and the address of that interface as the only pool address, packets for the router's own address that arrive with a TTL above 1 reach it: UDP is answered from that address, GRE arrives, and ESP reaches VPP's own IPsec input. UDP that the router starts is answered when the answer arrives with a TTL above 1, and ESP and GRE that it sends leave with its own address." | agrees | AC-4 rests on it for UDP. With `masquerade`, and with `snat` to the address of the interface alone, NAT needs no exception for the router's own UDP, ESP and GRE. Beside `snat` to other addresses, ESP and GRE can leave with one of them (A-24) |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-21 | "With NAT44-ED forwarding on in VPP v26.06 and the output feature on an interface, a TCP or UDP connection from outside to a host behind the router that no static mapping matches works, with both addresses unchanged." | agrees | A packet that no NAT term matches passes untranslated, as on Linux |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-18 | "On VPP v26.06 with the NAT44-ED output feature on an interface, an ICMP packet that is not an echo request, an echo reply or an ICMP error is dropped, whether it arrives or leaves there. A leaving ICMP error that belongs to no session is dropped too." | agrees | A difference from Linux that AC-4 permits and the guide states |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does at its session limit | "VPP v26.06 limits the NAT44-ED sessions of each worker thread, to 64512 when NAT44 is enabled without a number. At the limit it drops a new leaving connection when it finds no expired session to delete, and it drops a new arriving connection for a static mapping. An arriving packet that matches no mapping still passes when forwarding is on, and gets no session." | agrees | A difference from Linux that the guide states (R-14). Ze enables NAT44 without a number, as today |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-19 | "VPP v26.06 accepts a NAT44-ED static mapping whose local and external address are the same, lists it with both addresses, and deletes it." | agrees | The pool record of a range of one address is such a mapping |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-20 | "When VPP v26.06 deletes an interface, a NAT44-ED static mapping bound to it stays. The mapping can be deleted while no interface has that index." | agrees | The outside record outlives its interface, and Ze can always delete it |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-22 | "When VPP v26.06 deletes an interface, it removes the NAT44-ED features of that interface. An interface that is made later has none, also when it gets the same index." | agrees | An outside interface that is made again starts an apply (AC-25) |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-23 | "On VPP v26.06 with the NAT44-ED output feature on an interface, a unicast packet that arrives there with TTL 1 goes no further, also when it is for the router's own address. When the packet belongs to no NAT session, its sender gets no ICMP time exceeded message: VPP makes one, and NAT drops it on its way out. Without NAT, VPP lets a packet with TTL 1 in for its own address." | agrees | A difference from Linux. AC-4 permits it, "Known Limitations" and the guide state it, and R-15 holds what it does to a neighbour |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what VPP does, A-24 | "On VPP v26.06 with the NAT44-ED output feature on an interface and an address pool that does not hold the router's own address, ESP, GRE and UDP that the router starts through that interface leave with a pool address when no session with the same far host exists. The answer to that UDP comes back to the router." | agrees | On Linux, `snat` in `postrouting` translates what the router sends too. The far end of an IPsec or GRE tunnel then sees another address than the one it expects, and so does a BGP neighbour when the router opens the TCP session. The guide warns about both beside `snat` (R-16) |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | the alternatives for TTL 1 | "In VPP v26.06, no mode of NAT44-ED or of the plugin `nat44-ei` lets an arriving packet with TTL 1 through. The inside, outside and output features of both plugins test the TTL of arriving packets, with no exception for the router's own address." | agrees | Another mode of these plugins would not help, so the limitation of A-23 stays |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | the alternatives for TTL 1 | "The plugin `cnat` of VPP v26.06 does not test the TTL of a packet. It can give leaving connections one source address, which can follow the address of an interface, and it can send arriving connections to another address and port. It translates TCP, UDP, SCTP, ICMP echo and ICMP errors, and lets a packet of another protocol, ESP and GRE included, pass untranslated." | agrees | `cnat` would let TTL 1 in. ESP and GRE from hosts behind the router would leave with their inside address, which Linux translates. This is one reason to set it aside |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | the alternatives for TTL 1 | "The binary API and the command line of the VPP v26.06 plugin `cnat` set one IPv4 source address for each forwarding table, and take no range of addresses." | agrees | AC-2 needs a range, so `cnat` alone cannot hold this design |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | the alternatives for TTL 1 | "The VPP v26.06 plugin `cnat` gives a leaving connection a source address only when its lookup node saw the packet on the interface where it arrived. So each inside interface needs the `cnat` feature too." | agrees | No configuration names the inside interfaces. The output feature of NAT44-ED needs none |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | the alternatives for TTL 1 | "The VPP v26.06 binary API gives no object of the plugin `cnat` a tag. Its list of source addresses does not give the policy, the interfaces or the excluded prefixes that belong to them, and its list of translations leaves out their flags." | agrees | A later Ze could not tell its own `cnat` state from that of others, nor compare all of it |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | the alternatives for TTL 1 | "VPP v26.06 declares the plugin `cnat` as in development, and the NAT and `abf` plugins as production." | agrees | The design uses the NAT plugin |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | the alternatives for TTL 1 | "A policy of the VPP v26.06 plugin `abf` selects packets by an ACL, and an ACL rule cannot match a TTL. A selected packet goes to the path of the policy and skips the input features that come later. VPP declares no order between `abf` and NAT44-ED for arriving packets." | agrees | Policy forwarding cannot take the packets with TTL 1 alone past NAT, so it is set aside |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what a BGP neighbour sends, R-15 | "FRR 10.7.1 sends TTL 1 to an eBGP neighbour by default, and TTL 255 to an iBGP neighbour. `neighbor X ebgp-multihop 2` makes it send TTL 2. `neighbor X ttl-security hops N` makes it send TTL 255 and refuse packets that arrive with a TTL below 256 minus N, and FRR refuses it beside `ebgp-multihop`." | agrees | The guide names `ebgp-multihop 2` as the fix on an FRR neighbour |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Facts | what a BGP neighbour sends, R-15 | "BIRD 3.4.1 sends TTL 1 to an eBGP neighbour by default. `multihop 2` makes it send TTL 2 and changes the default of `gateway` from `direct` to `recursive`, and BIRD refuses a configured `gateway direct` beside it. `ttl security yes` makes it send TTL 255 and refuse packets that arrive with a TTL below 255." | agrees | The guide names `multihop 2` as the fix on a BIRD neighbour, and says that it changes the gateway mode too |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 3: teardown belongs to the firewall engine, gated by config | anchored to `backend_linux.go`, and it decides what a stop leaves | "An orderly stop now removes every ze-owned nftables" | agrees | The flush goes through the active backend, so on VPP it removes Ze's NAT. AC-10 and AC-11 state the orderly stop on its own |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 3: teardown belongs to the firewall engine, gated by config | anchored to `backend_linux.go`, and it decides what a stop leaves | "SIGKILL, a panic and a power loss all bypass it, so the tables persist." | agrees | After a crash the records tell the next Ze what is its own |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The mark: a VPP FIB source of fib-vpp's own | the ownership precedent | "proves nothing about who installed a route" | agrees | The same reasoning: a pool address proves nothing about who added it, so Ze adds a record that does |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | NAT forms that only the kernel backend can hold are refused on VPP |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "by one verdict that is the same at each" | agrees | The refusals live in the verifier and in one tree check, which run at each |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The verifier decides each NAT form. No annotation is added |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "are BGP engine steps compiled into" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "use standard last-write-wins folding" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Explicit next-hop addresses in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Ze always starts. The configuration of one service never makes" | agrees | The firewall is an essential service, which the row of 2026-11-29 excepts |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "is superseded for the start: ze starts, that feature stays off" | agrees | The same exception holds |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | A refused NAT form fails the firewall at start. It is never left out alone |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Each plugin registers its own implied entry in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "ze keeps only the management plane running" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Keep existing plugin failure handling." | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "reaches the peers without the reactor lock" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "An accepted configuration commit retries every BGP neighbour" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "This was chosen over comma text such as the port leaves use" | agrees | `destination-address` stays a leaf-list. NAT on VPP refuses more than one member |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "may name them with no definition" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Ze accepts by default a second BGP session" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "Ze never starts with a policy route" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `verify.go` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | A stored configuration with a NAT form that is now refused takes that start path. See R-5 |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `verify.go` and `backend_linux.go` | "Static policy groups hold values without per-entry expiry." | agrees | NAT on VPP reads no group |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `verify.go` and `backend_linux.go` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `verify.go` and `backend_linux.go` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `verify.go` and `backend_linux.go` | "restrict each `dynamic` address group to at most one firewall table" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `verify.go` and `backend_linux.go` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | NAT sessions get the same care: an unrelated commit writes no NAT message |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "Ze refuses to run VPP unmanaged." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "Ze knows how to manage and restart an external VPP: through a systemd unit" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "when the VPP process is alive, forwarding continued, and Ze reconnects" | agrees | The records let a new connection read Ze's NAT back, and an unchanged configuration writes nothing |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "and a probe missed inside it is not a loss. This narrows the row" | agrees | No loss timer here |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "has exactly two forms. (1) Inside the single timer" | agrees | NAT is read back in the first form and written anew in the second |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "Two limits. The alive test and the loss declaration" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "adopts on the presence of data" | agrees | A NAT object that differs is repaired by the reapply, not treated as a loss |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "A recovery deadline and a crash-loop limit (N restarts" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "After a withdrawal Ze keeps retrying recovery" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "The VPP loss itself triggers no withdrawal" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "A process on VPP's API socket whose pidfd does not resolve" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "no installation of Ze is without it" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "Ze starts only its own VPP" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "Every Ze patch is ported to VPP version 26" | agrees | The design reads v26.06 and patches nothing |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "Every appliance image carries Ze's VPP, test images included, by one path" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "means this: nFPM stays the tool" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the page of the VPP packages | "VPP is post-release. The first release ships" | agrees | This spec is post-release |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | the primary page of the VPP component | "When Ze does not believe the host has enough resources for VPP to remain stable" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to `internal/component/vpp` | "D-1, a VPP API loss with the process alive, is resolved" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to `internal/component/vpp` | "over the new connection of the same pidfd-proven process" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to `internal/component/vpp` | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to `internal/component/vpp` | "resolves on the VPP lifecycle's two recovery forms" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | the page of the interface backends | "claims every discovered device by default" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | the page of the interface backends | "takes only an explicit answer" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | the page of the interface backends | "Interface admin state" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | the `// Design:` page of `internal/le/test/deployment` | "checks only the kernel capabilities it actually requires" | agrees | The scenario needs network namespaces and TAP devices, and no special kernel feature |
| `docs/architecture/testing/interop.md` | Design decisions | the `// Design:` page of `internal/le/test/deployment` | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | the `// Design:` page of `internal/le/test/deployment` | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `internal/component/firewall` | "a list fed by DNS names becomes a member source of `policy address-group`" | agrees | Not touched. `ReapplyBackend` is the one change in that component |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `internal/component/firewall` | "Move the bounded change log for sourced address groups" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "The pipe wins: a command path names the subject and stops" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "A pipe operation works on the answer of the command before it." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "a record holding scalar keys beside a nested list renders its scalar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | The address of the outside interface changes by configuration alone, and the design rests on it |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched. An `up` from any cause starts at most an apply that writes nothing |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "Each operational subject owns one rich, logically nested data tree." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "are standard pipe commands across subjects. Server-side indexed narrowing uses" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "fits the terminal horizontally. Ze uses horizontal columns when they fit" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | No answer is added |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "Carry both fields with distinct meanings on all five commands" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "keys declares one default selector: one of its" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "When the one word typed after a command names a view that command registers" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "A word left over after a command's declared grammar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "keys, the type of the key's value, and has its default key" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "the value is a registered BGP address-family name only" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "whose name is the name of one of that command's child commands" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "A configured object whose name is the word of a child command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "`show bgp peer` answers the peer rows themselves, a list" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "an administratively disabled peer reads `disabled`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key is added |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "On `show bgp peer`, the default key is `name`." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "we also want to be able to filter per the destination ip (ip)" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "selects peers in remote AS 65001." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "On `show bgp peer`, `name` selects a configured name only." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived from `internal/component/firewall` | "A named commit holds announcements through its own action" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The token-position rule for operational commands stays unchanged." | agrees | No command is added |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG file changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The interactive CLI and config editor follow shell key conventions" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The settings a client gives feature X" | agrees | No setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Standardize all BFD clients on the BGP form" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The adoption offer is by identity (account and origin)." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Adopting requires the `config set` permission" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The config editor's session verbs are verb first" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The allow and deny source lists of a service are checked by the service itself" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "is Ze's one named list of addresses and prefixes." | agrees | The YANG leaf still takes `@name`. The VPP verifier refuses a group match in every term today (`MatchInSet`), and NAT keeps that: a mapping needs one fixed /32, and a group can gain or lose members. No list of another kind is made |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "may stand alone in any address list and means nobody" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Every named definition a config references by `@name` lives under `policy`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "An address group names each source of its members by the form of its entries" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "A list may name a defined empty group alongside other members." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "`interface-group` with `interface`, `mark-group` with `mark`" | agrees | The names stay. NAT on VPP needs one interface, so it refuses an interface-group with a fix |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "A nonempty group with no address of the table’s family is refused" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Equal-length matches on both service lists deny access." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "A management access change that would lock out the committing session" | agrees | Source NAT takes no management access to the router away: connections to it keep passing when their packets arrive with a TTL above 1 (A-2), and SSH and HTTPS clients send a higher one unless somebody sets TTL 1. A `dnat` term for the SSH port of the router takes that port, as on Linux, and this design does not change what a commit asks for then |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "An address group has at most one membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "stay separate from unary `address-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "When the same YANG structure or type is needed in two places" | agrees | No YANG file changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Every service that contacts a configured server states the source address" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "The source address of the row above is set on each server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Ze has no built-in server." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the `// Design:` page of files in `internal/component/firewall` | "root protection row above stands with the earlier-configuration start path" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from the plugin packages | "Every engine operation names the message it carries" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from the plugin packages | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The interface events reach the backend by the same delivery |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from the plugin packages | "a plugin that only an optional dependency edge loads" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from the plugin packages | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | the page of `internal/le` | "Publish development documentation under" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | the page of `internal/le` | "Use the feature catalogue for discovery" | agrees | The guide holds the instructions, and the feature page links to it |
| `docs/architecture/le-tooling.md` | Design decisions | the page of `internal/le` | "Validate rendered examples using" | agrees | The example in the guide is a complete configuration |
| `docs/architecture/le-tooling.md` | Design decisions | the page of `internal/le` | "For Codex CLI, use the in-process adapter" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A commit, reload or start with `firewall backend vpp`. Every apply of another table owner enters the same path.
- The reapply after a VPP restart, and the reapply when the outside interface appears or is made again.
- An orderly stop with `flush-on-shutdown` true, which applies an empty set of tables.

### Transformation Path
1. The firewall component parses the configuration into tables. It checks the placement of NAT chains for every backend.
2. The VPP verifier calls the NAT planner over all tables. The planner answers the wanted NAT state or the refusals.
3. The tree check reads the addresses configured on the outside interface of a `masquerade` term.
4. The apply calls the same planner. Then it reads the interfaces and the NAT state of VPP, before any ACL or limit is written.
5. The apply compares wanted and present state. It refuses foreign state that would mix with Ze's.
6. After the ACLs, it writes the difference: new objects first, departed ones last.

#### The wanted NAT state

At most one source NAT action (`snat` or `masquerade`) exists over all tables. One
term can hold both, so the planner counts actions and not terms. The term of that
action is the source NAT term, and it names one outside interface.

| Object in VPP | From the configuration |
|---------------|------------------------|
| NAT44 enabled, forwarding on | Any NAT chain with a term |
| Outside record: a static mapping tagged `ze-nat/outside`, bound to the outside interface | The source NAT term |
| The output feature on the outside interface | The source NAT term |
| For `masquerade`: the interface-bound pool entry of the outside interface, and the address of that interface in the pool. VPP puts it there, and the apply repairs it when VPP does not | The source NAT term |
| For `snat`: the pool record tagged `ze-nat/pool`, then each address of the range in the pool | The source NAT term |
| For each `dnat` term: one static mapping, for arriving connections only, tagged `ze/<table>/<chain>/<term>`, from the term's destination address, protocol and port to the target | The `dnat` term |

The output feature handles both directions of its interface. It translates what
leaves and translates the replies back. It also applies the static mappings to
what arrives, and translates the replies of those connections on their way out.
An arriving packet that has no session and matches no mapping passes, because
forwarding is on. There are two exceptions. VPP drops every ICMP type except echo and
errors. And a packet that arrives with TTL 1 goes no further, also when it is for the
router itself (A-23). A neighbour that opens a connection with TTL 1 sees that it does
not open, and gets no message that says why.

#### The ownership records

A pool address and an interface feature carry no tag in VPP, and a static mapping
does. So Ze writes two static mappings that say what is Ze's and can match no
packet. They use IP protocol 255 and a port that is not zero. VPP looks up every
protocol except TCP, UDP and ICMP with port zero, so no lookup finds them. Both
records are for arriving connections only. VPP then keeps no entry of them for
leaving packets, so two records with one local address do not collide there.

| Record | Holds |
|--------|-------|
| `ze-nat/outside` | The interface index, in the field that binds a mapping to an interface. Its port is always 65535 |
| `ze-nat/pool` | The first address of the range as external address, the last one as local address. Its port is the lowest one from 1 to 65534 that no mapping of protocol 255 in VPP's list has for that first address |

VPP holds one mapping for each external address, port and protocol. The external
address of the outside record is the address of the interface, and an `snat` range
can start at that address. The two kinds of record never have the same port, so
they never meet. A `dnat` mapping is TCP or UDP, so it meets neither.

A record is written before the objects it covers and deleted after them. When Ze
stops in the middle, the records cover more than exists, never less.

An interrupted replacement leaves more than one record of a kind. The next apply
resolves them, whatever the configuration then says:

1. The addresses of Ze are those in the ranges of all pool records together. The
   interfaces of Ze are those of all outside records together.
2. A record that already says what is wanted is used again. When there is none, Ze
   writes one. A third range with the same first address takes the next free port,
   for example port 3 beside leftovers with ports 1 and 2.
3. The final step deletes the addresses and entries that are not wanted, and then
   every record except the wanted ones.

#### The read phase and its refusals

The read phase reads the interfaces with their tags, the running NAT44 options,
the pool, the interface-bound pool entries, the static mappings, and the NAT and
output interfaces. The outside interface is the one tagged `ze:<name>`, or else
the one VPP calls `<name>`.

| Found in VPP | Result |
|--------------|--------|
| A pool address, an interface-bound pool entry or a NAT interface that no record covers | The apply is refused before any write. The message names the object and the command that removes it. VPP has one pool, so it would hand a foreign address to Ze's connections |
| A static mapping without Ze's tag | It stays. The apply is refused only when it holds the external address, protocol and port of a wanted mapping |
| NAT44 enabled with a mode other than the default one, or with inside or outside tables other than 0 | The apply is refused |
| A `masquerade` interface with several IPv4 addresses | The apply is refused, as the tree check does at commit |
| No interface of the configured name | See below |

VPP lists the outside record twice when its interface has an address: once with the
interface index, and once with the address in its place. Both carry the tag. The
entry with the interface index is the record, and the other one is ignored.

With no NAT chain wanted, foreign NAT state is no reason to refuse: Ze then only
removes what its records and tags name. A VPP that has no NAT message, or has
NAT44 off, holds nothing to remove, and nothing is written. This is the common
case of a firewall without NAT.

An outside interface that does not exist yet, such as a tunnel that a later commit
makes, is accepted, as on Linux. No packet can leave through it. Ze writes no NAT
for it, raises `doctor-firewall-vpp-nat-pending`, and applies the tables again when
the interface component reports `created` or `up` for that name.

Each interface that Ze makes in VPP is reported as `created` under its configured
name, before it gets an address. PPPoE adds no other case. The PPPoE client
(`pppoe-client`) exists on the kernel backend alone: its YANG list carries
`ze:backend "kernel"`. On VPP, Ze is the access concentrator, and its PPPoE
interfaces face the customers.

#### When the address of a `masquerade` interface changes

VPP takes one address of the interface into the pool, and does not look for another
one when that address goes. A commit removes old addresses before it adds new ones,
and VPP then follows.

The address reconcile of a start (`reconcileOnReadyWithJournal` in
`internal/component/iface/config_apply.go`) adds the new address first. This matters
when the address changed in the configuration while Ze was away and VPP ran on with
Ze's NAT. The pool is then empty, and VPP drops every new connection. The firewall
apply of that start follows the interfaces: they are applied in Stage 1 of the start,
and the firewall in Stage 3. Its read phase finds the interface-bound entry, an
address on the interface and none of it in the pool, and its write phase makes the
entry again.

An interface with no address left is no error: VPP takes the next one that is added.
No address event is needed. Ze has no DHCP client on VPP (`dhcp` and `dhcpv6` carry
`ze:backend "kernel"`).

#### The write phase

1. Enable NAT44 when it is off, and turn forwarding on.
2. Write the records that are missing.
3. Delete a present object whose place a new one takes:
   - a mapping with the same external address, protocol and port as a new one
   - the interface-bound entry, when the new `snat` range contains the address of that interface
   - the address of the interface in the pool, when a new interface-bound entry will bring it back
   - an interface-bound entry that lost its pool address while the interface has another one
4. Add the missing pool addresses, or the interface-bound entry.
5. Turn the output feature on for the outside interface.
6. Add the missing mappings.
7. Delete the departed mappings, features, entries and pool addresses, then their records. An address that a wanted interface-bound entry brought is not departed.

An object that is wanted and present gets no message, so its sessions live. The one
exception is the address of the interface, in the next section. Step 7 runs in the
final step of the apply, beside the removal of old ACLs, and it runs when no NAT
chain is left.

A request that adds or deletes a range stops at the first address that does not
fit. So Ze asks for the runs of addresses that the pool list shows as absent, or as
present, and never for a range that it knows VPP will refuse.

#### When `snat` and `masquerade` replace each other

VPP refuses an interface-bound entry while the pool holds the address of that
interface. And when Ze deletes the entry, VPP takes that address out of the pool. So
when the `snat` range contains the address of the outside interface, the old object
must go before the new one comes:

| Change | Order |
|--------|-------|
| `snat` to a range with that address, then `masquerade` | Delete that address from the pool (step 3). Add the entry, which brings the address back (step 4). Delete the other addresses of the range and the pool record (step 7) |
| `masquerade`, then `snat` to a range with that address | Write the pool record (step 2). Delete the entry, which takes the address away (step 3). Add the range (step 4) |
| Either change, with a range that does not contain that address | The new object is added first (step 4), and the old one goes in step 7 |

In the first two rows the address is kept, but VPP deletes its sessions when the
address leaves the pool. The translated connections on it end, and the hosts behind
the router must open them again. Connections that a `dnat` term made live. Between
the two requests the pool can be empty, and VPP then drops a new connection. No
order of VPP's requests avoids either effect. An undo restores the address or the
entry, and not the sessions.

#### The answer to the delete of an entry

VPP answers -6 (`NO_SUCH_ENTRY`) when Ze deletes an interface-bound entry of an
interface whose address is not in the pool, and removes the entry all the same. The
repair in step 3 always meets this answer. Step 7 and the undo can meet it too. So
after a -6 to this one request, Ze reads the interface-bound entries back:

| The entries read back | The delete |
|-----------------------|------------|
| The entry is gone | Succeeded, and the apply goes on with no error logged |
| The entry is still there | Failed |
| VPP does not answer | Failed, as for any lost answer |

Each write registers its undo. When adding a range fails, VPP may hold the first
part of it. The undo then reads the pool again and deletes the addresses of the
range that were absent before the apply. A complete undo reports the previous
configuration as kept. An incomplete one reports it as lost, and so does a failure
in step 7, as it does for ACLs today.

Today the NAT undo (`undoNAT` in `internal/plugins/firewall/vpp/nat_linux.go`) discards
the errors of its own requests. After this work it joins them to the error of the
apply, which then says that VPP's NAT is not as it was before. The next apply reads
VPP again and repairs it.

#### An entry whose interface is gone

An outside interface that VPP deleted leaves its interface-bound entry behind, and
VPP refuses to delete that entry while no interface has the index. The entry then
follows the next interface that gets the index, and puts the address of that
interface into the pool.

Ze keeps the outside record for as long as the entry is there. While it holds such
a record, it applies the tables again on every `created` or `up` event, whatever the
name. The first apply that finds an interface at that index deletes the entry and
the record, unless the wanted NAT is `masquerade` on that same interface. `created`
comes before the new interface gets its address. When the address is faster than the
apply, VPP takes it out of the pool again with the entry.

An outside record without such an entry, as beside `snat`, waits for nothing. VPP
deletes it while no interface has its index.

#### When the outside interface is deleted and made again

A commit can do this without a firewall change. When the endpoints of a tunnel
change, Ze deletes the tunnel in VPP and makes it again (`keepTunnel` in
`internal/plugins/iface/vpp/kept.go`). VPP removes the output feature with the
interface, so nothing that leaves by the new tunnel is translated.

So `created` or `up` for the name of the outside interface always starts an apply,
and not only while Ze waits for that interface. The apply compares as always:

| Index of the new interface | What the apply does |
|----------------------------|---------------------|
| The same | Only the output feature is missing. The apply adds it |
| Another one | The apply writes a new outside record, the entry for `masquerade`, and the feature. The old record and entry follow "An entry whose interface is gone" |

Until that apply, packets can leave untranslated (R-2). An `up` of an interface that
lost nothing costs one read of VPP and writes nothing.

#### When the apply after an interface event fails

`ReapplyBackend` reports every failure in the same words today: VPP restarted, and its
traffic is not filtered. Its fix restarts the firewall plugin. After an interface
event this is wrong. VPP did not restart, the filters are in place, and the restart
of the plugin would remove all of Ze's NAT first. So the caller names its cause:

| Cause | Finding | What it says | Fix |
|-------|---------|--------------|-----|
| VPP restarted | `doctor-firewall-reapply` | As today | As today |
| An event of the outside interface | `doctor-firewall-vpp-nat-reapply` | The interface, VPP's answer, "traffic leaving by it is not translated", and that Ze tries again every 30 seconds | The fix of that error. When it has none: correct what the answer names, then commit. Never a restart of the plugin |
| An event of another interface, while Ze holds a record whose interface is gone | `doctor-firewall-vpp-nat-reapply` | The interface, VPP's answer, that the pool can hold an address of it, and that Ze tries again every 30 seconds | The same |

Ze tries again every 30 seconds, as FlowSpec does under Rule 1a of the table ownership
page. Each try takes its turn with the commits. The next apply that succeeds, a commit
included, clears the finding and ends the tries. The stop of the backend ends them too.

#### When Ze stops

| Stop | What VPP then holds | The next start |
|------|---------------------|----------------|
| Orderly, with `flush-on-shutdown` true (the default). `request plugin restart firewall` does the same | No NAT of Ze. The engine applied an empty set, which is step 7 for every object. Translated connections end, and traffic leaves with its own addresses | Writes the configured NAT anew |
| Orderly, with `flush-on-shutdown false` | All of Ze's NAT, which keeps translating | Reads it back. Writes nothing when the configuration is the same |
| SIGKILL, a panic | The same | The same. Leftovers of an interrupted apply are resolved as above |

The last two rows matter for a VPP that keeps running while Ze is away. When VPP
ends too, its NAT is gone, and the next start writes it anew.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Ze to VPP | GoVPP binary API, `nat44_ed` messages of v26.06 | No |
| Interface component to firewall backend | The event bus, events `interface/created` and `interface/up`, as the VPP restore signal already uses it | No |

### Changed-Wire Census

**Search evidence:** searched `internal/`, `cmd/` and `test/` for `ze-nat/`, `nat44` and `StaticMapping`. The known control is the ACL tag `ze/<table>/<chain>`, found at its writer and at `discoverACLs`. The binary messages are VPP's own and do not change. The new formats are the two record tags and their fields. Ze writes and reads them; no code uses the names today.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Record mappings `ze-nat/outside` and `ze-nat/pool` | writer | the NAT write phase in `internal/plugins/firewall/vpp` | new | New. No Ze wrote them before |
| Record mappings `ze-nat/outside` and `ze-nat/pool` | reader | the NAT read phase in `internal/plugins/firewall/vpp`, in this and any later Ze | new | New. Proved by the Ze restart check of the real-VPP scenario |
| Mapping tag `ze/<table>/<chain>/<term>` | writer | `internal/plugins/firewall/vpp/nat_linux.go` `buildDNATMapping` | writes the tag today | Preserved. The fields beside it become correct |
| Mapping tag `ze/<table>/<chain>/<term>` | reader | `internal/plugins/firewall/vpp/nat_linux.go` `cleanupNATOrphans` | compares the tag alone today | Preserved. The reader compares the whole mapping, so a mapping of an earlier Ze, with external address 0.0.0.0, is deleted at the first apply |
| Interface tag `ze:<name>` | writer | `internal/plugins/iface/vpp/kept.go` `finishCreate` | writes the tag today | Preserved |
| Interface tag `ze:<name>` | reader | `internal/plugins/iface/vpp/kept.go` `madeName`, and now the firewall read phase | reads the tag today | Preserved. One shared function reads it |

### Integration Points
- `reconcileWithOps` - the NAT read joins its first step, the NAT write stays its fourth, the NAT removal joins its fifth.
- `Verify` - calls the NAT planner once over all tables.
- `interfaceRoleUsages` of the firewall - answers the outside interface.
- `followRestoredInterfaces` - gains the subscription for the outside interface and for a record whose interface is gone, and the next try after a failure. Both end with the backend.
- `ReapplyBackend` - takes the cause from its caller, and reports the failure of that cause.
- `flushOnStop` - unchanged. Its empty set reaches the NAT removal through `Apply`.
- `register_startup.go` - declares each new message, so a VPP without one is refused at start.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Configuration, verifier, `Apply`, GoVPP, as today |
| No unintended coupling (components stay isolated) | Yes | The firewall backend reads the interface tag through the VPP component and hears the event bus. It imports no other plugin |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: read, write, undo and reapply are the existing ones |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet passes through Ze here |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The tree check, the role provider and the doctor code register from the package of the backend |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The names are two VPP tags, two doctor codes and one lab scenario. The codes go through `diagnostic.Register`. The scenario joins the scenario table of its package, as each one does |

## Risks & Assumptions

### Assumptions

The VPP statements were read in the VPP v26.06 source (`c3200b88dc46bd380f00a49ca3392a102cc1980b`,
`src/plugins/nat/nat44-ed/`) and are the rows of 2026-12-24 under "Facts" on
`docs/architecture/firewall/fw-6-firewall-vpp.md`. A probe then measured A-1 to A-7
on 2026-12-24, on the Linux server (Linux 7.4), with one VPP v26.06 from the image
`ze-vpp-deployment` and at most one worker thread. All seven hold.

A-10 to A-15 were read in the same source after that probe. A second probe measured
them on 2026-12-24, on the same server and VPP v26.06. All six hold. It did not
measure that the sessions of a static mapping live when their address leaves the
pool; the scenario check `snat-masquerade-swap` does.

A third probe ran on 2026-12-24 for A-16 to A-22, on the same server and VPP v26.06.
Each check of traffic first ran without NAT, as a control. All seven hold. In a first
run one control of A-16 and one of A-17 failed, because of the probe and not of VPP.
The probe was changed, and the second run of that day passed all seven.

A fourth probe measured A-23 and A-24 on 2026-12-24, on the same server and VPP
v26.06, each after a control without NAT. Both hold. It did not measure a TCP
connection that the router opens while the pool holds only another address. By reading,
VPP gives it an address in the same way as UDP. The scenario check `snat-reply` opens
such a connection with Ze.

The probes did not measure VPP with several worker threads, the throughput, or an
address change under load.

| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The output feature on one interface translates leaving packets, their replies, and arriving packets that match a static mapping, with no inside interface | `nat44_ed_add_output_interface` sets both directions and enables both nodes | The lowering changes | Probe of 2026-12-24, with the feature on the outside TAP alone: TCP, UDP and ping from inside left as the outside address and were answered. An arriving TCP connection to the port of a static mapping reached the inside host, and the answer came back | confirmed |
| A-2 | With forwarding on, a packet to the router with a TTL above 1, no session and no mapping reaches it, and the answer leaves untranslated | `create_bypass_for_fwd` in `nat44_ed_out2in.c`, `nat_not_translate_output_feature_fwd` in `nat44_ed_in2out.c` | BGP and SSH to the router stop. The design does not land | Probe of 2026-12-24, with TCP: a connection to the router's own address reached VPP's own stack, and an SSH-like session reached a Linux listener behind linux-cp, which saw the client's real address. A ping to the router was not measured; the scenario check `router-reachable` sends one | confirmed |
| A-3 | A mapping with protocol 255 and a port other than zero is accepted, listed with its tag, and matched by no packet | `nat44_ed_is_unk_proto`: other protocols are looked up with port 0. `nat44_ed_add_static_mapping_internal` checks no protocol | The records need another carrier | Probe of 2026-12-24: a mapping of protocol 255 port 1 was accepted and listed. A packet of protocol 255 to its address made no session and arrived nowhere, while a control mapping of protocol 253 port 0 delivered its packet | confirmed |
| A-4 | The pool dump, the interface-bound dump and the mapping dump together list all NAT state that Ze writes | `nat44_ed_api.c`: `nat44_address_dump`, `nat44_interface_addr_dump`, `nat44_static_mapping_dump` | Ownership cannot be read back | Probe of 2026-12-24: each kind of object was listed by its own dump. The static mapping dump showed neither identity nor load-balanced mappings, and Ze writes none | confirmed |
| A-5 | An interface-bound pool entry follows the address of its interface when the old address goes first. When the new one comes first the pool stays empty, and making the entry again fills it | `nat44_ed_add_del_interface_address_cb` and `nat44_ed_add_interface_address` in `nat44_ed.c`. The first form of this assumption said that the entry always follows, and reading showed that it was wrong | The apply must write the address of the interface into the pool itself | Probe of 2026-12-24, in both orders. Old address removed first: the pool followed. New address added first: the pool was empty and a new connection failed, and deleting the entry and adding it again filled the pool. That delete answered -6 although it removed the entry (AC-21). The scenario check `address-follow` repeats both orders with Ze | confirmed |
| A-6 | A connection that the router itself opens through the outside interface works | `lcp_xc_inline` in `src/plugins/linux-cp/lcp_node.c` runs the output features on what Linux sends, so by reading it is translated like any other. Reading does not settle the whole path | The router's own BGP sessions would need an exception | Probe of 2026-12-24: a connection from VPP's own stack and one from the Linux TAP of linux-cp both worked, seen as the outside address | confirmed |
| A-7 | The fields of a mapping for arriving connections only are listed well enough to compare a whole mapping | `nat44_static_mapping_details` carries both addresses, both ports, protocol, flags and tag. An interface-bound mapping is listed twice, and its own entry omits one flag. Only the record uses that kind | Unchanged terms would be rewritten | Probe of 2026-12-24: a mapping was listed with every field. An interface-bound one was listed twice: with the interface index, external address 0.0.0.0 and flags `NAT_IS_NONE`, and with the resolved address, index 4294967295 and `NAT_IS_OUT2IN_ONLY` | confirmed |
| A-8 | An interface that appears later is reported as `created` or `up` under the name of the configuration | `finishCreate` in `internal/plugins/iface/vpp/kept.go` emits `created` | A late interface needs another signal | Grep of 2026-12-24: loopback, VLAN, both tunnel kinds, VXLAN, bond and WireGuard each end in `finishCreate`. The `pppoe-client` list in `ze-iface-conf.yang` carries `ze:backend "kernel"`, so no PPPoE session is an outside interface on VPP. The scenario check `late-interface` proves it with Ze | confirmed |
| A-10 | `snat` to `masquerade` on the address of the interface: VPP refuses the entry while the pool holds the address and keeps no entry. After the address is deleted, the entry works, and the sessions on the address are gone | `nat44_ed_add_interface_address`, `nat44_ed_del_address` in `nat44_ed.c` | The order in "When `snat` and `masquerade` replace each other" changes | Second probe of 2026-12-24: the entry was refused and not listed. After the address was deleted, the entry worked and brought it back, and a new connection carried it. The open connection ended. As a control, a connection on another pool address lived when this one was deleted | confirmed |
| A-11 | `masquerade` to `snat` on that address: VPP refuses the range while the entry is there. Deleting the entry removes the address and its sessions, and the range then works | `nat44_ed_del_interface_address`, `nat44_ed_add_address` in `nat44_ed.c` | The same | Second probe of 2026-12-24: the range was refused, and nothing after the held address was added. Deleting the entry took the address out of the pool, and the range then worked for a new connection. The open connection ended | confirmed |
| A-12 | Two mappings of protocol 255 with one external address need two ports, and the outside record with port 65535 stands beside a pool record of the same address | `nat44_ed_add_static_mapping_internal` in `nat44_ed.c` | The records need another scheme | Second probe of 2026-12-24: beside a pool record with port 1 on the address of the interface, a second one with port 1 answered -81, and ports 2 and 3 were taken. An outside record with port 1 answered -81, and one with port 65535 was taken. VPP listed all four | confirmed |
| A-13 | A TCP packet that opens no connection and has no session is dropped when it leaves, and when it arrives for a static mapping. It passes when it arrives for the router | The error `NON_SYN` in `nat44_ed_in2out.c` and `nat44_ed_out2in.c`, and `create_bypass_for_fwd` | The guide states another difference | Second probe of 2026-12-24: a leaving ACK was dropped, and a leaving SYN arrived, as a control. An arriving ACK for a mapping was dropped. One for the router reached it, and its RST came back | confirmed |
| A-14 | VPP answers ARP for a pool address and for the external address of a mapping on the outside subnet | `nat44_ed_add_fib_entry_reg` in `nat44_ed.c`, `arp_reply` in `src/vnet/arp/arp.c` | An address of the outside subnet needs another way to attract its packets, and the guide says so | Second probe of 2026-12-24: VPP answered for one pool address and for the external address of one mapping, and a connection to the mapping reached the inside host | confirmed |
| A-15 | An entry survives the deletion of its interface, cannot be deleted while the index is free, and follows the next interface with that index | `vl_api_nat44_add_del_interface_addr_t_handler`, `nat44_ed_sw_interface_add_del` | The record of a deleted interface can go at once | Second probe of 2026-12-24: the entry stayed after its interface was deleted, and its delete answered -2. A new interface with the same index got its address into the pool. The entry could then be deleted, and the address left the pool with it | confirmed |
| A-9 | No interface on VPP can be in a network instance today | `docs/features/interfaces.md` lists the network instance support of the VPP backend as absent | NAT must refuse an outside interface of an instance. VPP looks mappings up in table 0 alone | Source audit of 2026-12-25: `internal/plugins/networkinstance/dataplane.go` (`networkInstanceDataPlane`, `namedInstanceInUse`) declares `network/instance` as `Planes: []string{"kernel"}` and `register.go` (`init`) registers it in `DataPlaneFeatures` and `BootHoldRoots`; `internal/plugins/iface/vpp/fib_instance.go` (`refuseNamedInstance`) refuses named instances on VPP | confirmed |
| A-16 | UDP, ESP and GRE that arrive for the router's own address reach it with the output feature on | `create_bypass_for_fwd` and `nat44_ed_out2in_slowpath_unknown_proto` in `nat44_ed_out2in.c` | Services of the router over that protocol stop beside NAT. For ESP, NAT beside IPsec on the outside interface is refused | Third probe of 2026-12-24: UDP was answered from the router's own address, and GRE arrived (3 of 3). VPP takes ESP itself, so Linux does not see it: VPP's IPsec input counted 3 of 3 ESP packets to the router without NAT, and 3 with it. No tunnel was configured, so decryption beside NAT was not measured | confirmed |
| A-17 | UDP, ESP and GRE that the router sends through the outside interface leave with its own address when that address is the pool | `lcp_xc_inline` in `src/plugins/linux-cp/lcp_node.c`, `nat44_ed_in2out_slowpath_unknown_proto` in `nat44_ed_in2out.c` | The router's own traffic over that protocol needs an exception | Third probe of 2026-12-24: UDP that the router starts was answered, and the outside host saw the router's address. ESP and GRE arrived with that address (3 of 3 each) | confirmed |
| A-18 | VPP drops every ICMP type except echo and errors, in both directions | The error `BAD_ICMP_TYPE` in both fast paths | The guide states one difference fewer | Third probe of 2026-12-24: a leaving and an arriving ICMP timestamp request were dropped, and echo passed both ways | confirmed |
| A-19 | A pool record whose first and last address are equal is accepted and listed | `nat44_ed_add_static_mapping_internal` in `nat44_ed.c` | A range of one address needs another record | Third probe of 2026-12-24: a record from 198.18.77.1 to 198.18.77.1 was taken, listed with both addresses, and deleted | confirmed |
| A-20 | The outside record outlives its interface, and can be deleted while no interface has the index | `nat44_ed_sw_interface_add_del`, `nat44_ed_del_static_mapping` in `nat44_ed.c` | Ze could not remove its own record after the interface is gone | Third probe of 2026-12-24: the record was still listed after its interface was deleted, and its delete was accepted | confirmed |
| A-21 | A connection from outside to a routed inside host that no NAT term matches passes with both addresses unchanged | `create_bypass_for_fwd`, `nat_not_translate_output_feature_fwd` | Routed hosts beside NAT are cut off, and the guide must say so | Third probe of 2026-12-24: TCP and UDP worked, and both sides saw the real addresses | confirmed |
| A-22 | An interface that is deleted and made again has no output feature, also with the same index | `nat44_ed_sw_interface_add_del` | An interface with the same index would need no apply | Third probe of 2026-12-24: the new interface had the same index and was not in the list of NAT interfaces | confirmed |
| A-23 | A packet that arrives with TTL 1 on the outside interface does not reach the router, and without NAT it does | Both paths of `nat44_ed_out2in.c` test the TTL first, with no exception for a local address. `src/vnet/ip/ip4_input.h` refuses only a TTL below 1 | The limitation, R-15 and the TTL in AC-4 go away | Fourth probe of 2026-12-24: a TCP connection to the router with TTL 1, and one from it whose answers have TTL 1, worked without NAT and failed with it. With TTL 2 both worked with NAT. The outside host got no ICMP time exceeded message for its own connection. The scenario check `router-reachable` repeats it with Ze | confirmed |
| A-24 | When the pool does not hold the router's own address, ESP, GRE and UDP that the router starts leave with a pool address, and the UDP is answered | `nat44_ed_in2out_slowpath_unknown_proto` and `nat_ed_alloc_addr_and_port` in `nat44_ed_in2out.c` have no exception for the router's own packets | The guide drops its warnings about BGP sessions and about IPsec and GRE tunnels beside `snat` | Fourth probe of 2026-12-24, with one pool address that is not the router's: ESP and GRE from the router arrived with the pool address (3 of 3 each), and UDP left with it and was answered. After UDP from another outside host to the router, ESP to that host left with the router's own address (3 of 3). TCP that the router opens was not measured; the scenario check `snat-reply` does | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Forwarding is off for a moment while NAT44 is enabled, and VPP drops packets to the router | The scenario sees a lost packet during the first commit | Forwarding is turned on before any interface has the feature. With no interface marked, NAT44 sees no packet |
| R-2 | Packets leave untranslated between the creation of the outside interface, late or made again, and the reapply | The scenario counts untranslated packets on the wire | The window ends with one apply. When that apply fails, `doctor-firewall-vpp-nat-reapply` says so and Ze tries again every 30 seconds. The guide states it. Linux has no such window |
| R-3 | A FlowSpec rule that matches a destination arrives while NAT is configured. Its ACL would see another address than on Linux | The apply of the FlowSpec table is refused, and the other tables stay | The refusal names the FlowSpec table and the NAT chain. The guide states it |
| R-4 | Ze stops between two writes | The next start finds records with missing objects | The record covers a superset, and the next apply completes or removes it |
| R-5 | A stored configuration holds a NAT form that is accepted today and refused after this work | The start takes the path of a refused configuration | Those forms translate nothing today. The refusal names the fix. VPP is not supported in a release yet |
| R-6 | VPP ends the sessions of a deleted pool address, and Linux keeps them | A range is shrunk under traffic | Recorded in the guide. Only the sessions on the departed addresses end |
| R-7 | VPP differs from Linux where a connection already ran before NAT was enabled: it drops a leaving TCP packet of an unknown connection that carries no SYN | Long sessions through the router break at the first NAT commit, and at the start that follows an orderly stop | Recorded in the guide. A connection of the router itself recovers when the far side sends a packet |
| R-8 | An operator uses NAT44 of the same VPP by hand | The apply is refused | The message names each foreign object and the command that removes it |
| R-9 | The address of a `masquerade` interface changes in the configuration while Ze is away and VPP runs on. The start adds the new address first, and the pool is empty | The scenario check `address-follow` counts connections that fail during that start | The window ends with the firewall apply of that start. The guide states it |
| R-10 | A change between `snat` and `masquerade` on the address of the interface ends the connections on it, and Linux keeps them | The scenario check `snat-masquerade-swap` sees the open connection end | VPP offers no other order. "Before and after" and the guide say it. Hosts open their connections again |
| R-11 | An entry whose interface is gone puts the address of another interface into the pool, until the reapply | `ze-nat/outside` names an index that no interface has, or another interface has | The reapply starts at `created`, before the address is there. Deleting the entry takes the address out |
| R-12 | An orderly stop of Ze ends every translated connection on a VPP that keeps running | The scenario check `ze-restart`, first run | This is the stop on Linux too: the tables go. `flush-on-shutdown false` keeps the NAT, and the guide says so |
| R-13 | VPP refuses, each time, the apply that an interface event starts | `doctor-firewall-vpp-nat-reapply` stays | Each try undoes its writes, so the filters and the earlier NAT stay. The finding names VPP's answer and its fix |
| R-14 | A worker thread of VPP reaches its session limit, and new connections fail. By reading, new TCP connections to the router itself fail too: their packets arrive, and VPP drops the answers | `MAX_SESSIONS_EXCEEDED` in `show errors` of VPP | Recorded in the guide. Open connections continue. Ze keeps VPP's default number, as today |
| R-15 | A neighbour on the outside interface sends TTL 1 and loses its session with the router when NAT comes on. FRR 10.7.1 and BIRD 3.4.1 send TTL 1 to a directly connected eBGP peer unless they are told otherwise (their two rows under "Facts" of `fw-6-firewall-vpp.md`) | The BGP session ends when its hold time runs out after the first NAT commit, and does not come back. A neighbour that connects again gets no message that says why. IPv6 sessions continue | Recorded in the guide, with the fix on the neighbour: `ebgp-multihop 2` in FRR, `multihop 2` in BIRD, which also changes BIRD's default gateway mode from direct to recursive. No mode of NAT44-ED or `nat44-ei` avoids the loss, and `cnat`, which would, cannot hold this design ("Alternatives set aside"). Ze's own packets leave with the default TTL of the kernel, so nothing changes in Ze's configuration |
| R-16 | Beside `snat` to other addresses than the router's own, a BGP session that the router opens leaves with one of them (A-24). A neighbour configured for the address of the interface refuses it. IPsec and GRE tunnels of the router fail for the same reason | The neighbour sees a connection from the pool address, and the session comes up only when the neighbour opens it | Recorded in the guide, with the fix: `masquerade`, or `snat` to the address of the interface alone. `snat` in `postrouting` on Linux translates these packets too |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | On VPP only: traffic through the outside interface is not translated, or traffic to the router is dropped |
| How is it reverted? | One commit revert, then `vppctl nat44 plugin disable` or a VPP restart to remove the NAT state |
| Who else touches this path? | `spec-firewall-vpp-apply-before-connect.md` (when the apply runs), `spec-finish-vpp-stub.md` (the stub), `spec-nat44-customer-napt.md` (subscriber NAT), `spec-vrf-vpp-advanced.md` (network instances on VPP) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A daemon start with a `masquerade` term and an outside interface | → | the NAT planner, read and write phases against a real VPP | `./le test deployment vpp scenario firewall-nat44`, check `masquerade-reply` |
| `ze config validate` with each refused NAT form | → | the NAT planner in the verifier | `test/parse/firewall-vpp-nat-exact.ci` |
| `ze config validate` with a `masquerade` interface of two addresses | → | the tree check | `test/parse/firewall-vpp-nat-exact.ci` |
| `ze config validate` with a bond member as outside interface, and a commit that deletes the outside interface | → | the role provider of the firewall | `test/plugin/vpp-interface-in-use.ci`, extended |
| SIGTERM, SIGKILL and a new start of the daemon | → | the flush through `Apply`, then the read phase | `./le test deployment vpp scenario firewall-nat44`, check `ze-restart` |
| A commit that changes the endpoints of the outside tunnel and no firewall line | → | the event `created`, then `ReapplyBackend` | `./le test deployment vpp scenario firewall-nat44`, check `interface-remade` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `masquerade` with `output-interface`, and a host behind the router opens a TCP and a UDP connection and sends a ping | The far host sees the address of the outside interface as source, and the inside host receives the answers | The source port may differ from Linux. Both backends choose it freely |
| AC-2 | `snat` to a range with `output-interface`, same traffic | The far host sees an address of the range, and the answers reach the inside host | Which address of the range is used is free, as on Linux |
| AC-3 | `dnat` with `input-interface`, destination address, protocol and port, and an outside host connects | The inside server receives the connection on the target port, and the outside host receives answers from the address it called | Connections to another port of that address reach the router, as on Linux |
| AC-4 | NAT configured, and an outside host pings the router, opens a TCP connection to it and sends it UDP; the router opens a TCP connection through the outside interface | All four work when the packets that reach the router have a TTL of 2 or more, and each side sees the addresses it used | A packet that arrives with TTL 1 does not reach the router, and an outside host that opens a connection with it gets no message (A-23). Beside `snat` to other addresses than the router's own, the far host of a connection that the router opens sees one of them, as on Linux (A-24). VPP's NAT drops ICMP types other than echo and errors, in both directions, and a leaving ICMP error that belongs to no session (A-18). The guide lists each |
| AC-5 | A second commit with the same NAT, and a commit that changes an ACL only | Both succeed, an open translated connection continues, and VPP receives read messages alone for NAT | Read messages are permitted, because every apply reads VPP |
| AC-6 | A range is shrunk, or moved to overlap its old place | VPP holds exactly the new addresses, new connections use them, and open connections on kept addresses continue | Sessions on removed addresses end. A change between `snat` and `masquerade` is AC-22 |
| AC-7 | A `dnat` term keeps its name and changes its target or its port | New connections reach the new target | None for the old mapping: two mappings of one address and port cannot stand together |
| AC-8 | The last NAT chain is removed | Traffic passes with its own addresses, and the listing of VPP's NAT state holds foreign objects alone | NAT44 stays enabled with no interface, which touches no packet. Ze cannot prove that no other program uses it |
| AC-9 | VPP refuses a write in the middle of a NAT change, for example the third address of a range | The commit fails with VPP's answer, VPP holds the NAT of the previous commit, and the error reports the previous configuration as active | When the undo fails too, the error reports the configuration as lost and holds the error of the undo beside the one of the write. The next apply repairs VPP. The undo of the changes of AC-22 restores the addresses and not the sessions |
| AC-10 | Ze stops while VPP runs on, and starts again with the same configuration. (a) An orderly stop with `flush-on-shutdown` true, the default. (b) An orderly stop with `flush-on-shutdown false`. (c) A crash (SIGKILL) | (a) While Ze is stopped, VPP lists no NAT object of Ze, and a new connection leaves with its own address. After the start a new connection is translated. (b) and (c) VPP keeps translating while Ze is away. The start sends read messages alone for NAT, and an open translated connection continues throughout | (a) Translated connections end, as Rule 3 of the table ownership page removes every table. NAT44 stays enabled, as in AC-8. Foreign objects stay |
| AC-11 | The same three stops, and the next start has a `firewall` block with less NAT, or none | (a) Nothing of Ze is left to delete, and VPP holds the configured NAT alone. (b) and (c) Ze deletes exactly the departed objects that its records and tags name, and then VPP holds the configured NAT alone | A foreign static mapping stays, because Ze did not make it. After (b) or (c), a start with no `firewall` block and no other table owner loads no firewall backend, so nothing is deleted until one is loaded. The guide says this for every table already |
| AC-12 | VPP restarts while Ze runs | New connections are translated in both directions once the interfaces are back. The operator commits nothing | Sessions of the old VPP are gone with it |
| AC-13 | NAT is configured, and VPP holds a pool address or a NAT interface that no record covers | The commit is refused before any write. The message names the object and the `vppctl` command that removes it | Foreign static mappings stay accepted, unless they hold the external address, protocol and port of a wanted mapping |
| AC-14 | A source NAT term without exactly one `output-interface`, a second `snat` or `masquerade` action in the same term or in another one, or a `dnat` term whose `input-interface` is not the outside interface of the source NAT term | The commit is refused. The message names the terms, the reason and the fix | One source NAT term with any number of `dnat` terms on the same interface is accepted |
| AC-15 | Any other form of "Refused at commit" below | The commit is refused, naming table, chain and term, with the reason and the fix. A match of any kind that VPP cannot honour is among them, and so is a kind that this backend does not know | The same firewall with both `firewall backend` and `interface backend` set to `kernel` is accepted wherever it is today |
| AC-16 | A filter chain beside NAT whose terms would read another address than on Linux | The commit is refused, and the fix names the hook and priority that mean the same on both backends | Terms without a translated address or port are accepted, and so is the chain that the fix names |
| AC-17 | The outside interface does not exist at commit and appears later | The commit succeeds, `ze doctor` reports `doctor-firewall-vpp-nat-pending`, and translation starts after the interface appears | The finding stays while the interface is absent, because NAT is not active |
| AC-18 | The outside interface is a bridge or bond member, or a commit deletes it while NAT names it | The interface role check refuses it and names the interface and the NAT term. `ze config validate` answers "has conflicting roles" for the member, and the commit that deletes the interface answers "cannot delete VPP interface" | A commit that removes both the interface and the NAT term is accepted |
| AC-19 | A firewall without NAT on a VPP that did not load the NAT plugin | The commit succeeds and the filter chains work | None: this is what happens today, and it stays |
| AC-20 | The `masquerade` interface gets another address. (a) By a commit, which removes the old one first. (b) In the configuration while Ze is away with its NAT left in VPP, so the next start adds the new one first | New connections carry the new address, and VPP's pool holds it alone. After the start of (b) the operator commits nothing | Sessions on the old address end. In (b) new connections can fail until the firewall apply of that start |
| AC-21 | Ze deletes the interface-bound pool entry while the pool does not hold the address of the interface, and VPP answers -6 | Ze reads the entries back. When the entry is gone, the apply goes on, and no error or finding is reported. When it is still listed, or the read gets no answer, the delete counts as failed: the outcome is that of AC-9, or the configuration is reported as lost when this happens in the final removal | Any other error answer to this delete is a failure |
| AC-22 | `snat` to a range that contains the address of the outside interface is replaced by `masquerade`, or the reverse | The commit succeeds, VPP holds exactly the new addresses and entry, and new connections use them. An open connection that a `dnat` term made continues | Connections that the pool gave the address of the interface end, although the address is kept. A connection opened between the two requests can fail. VPP has no order that avoids either |
| AC-23 | Ze was stopped in the middle of the replacement of one range by another, and starts with a third range that has the same first address. The first address is also the address of the outside interface | The start succeeds. VPP then holds exactly the third range, one pool record and one outside record | None |
| AC-24 | A commit removes the outside interface of a `masquerade` term together with the term, and a new interface gets its index | Ze deletes the entry and its record without a commit, and the pool does not hold the address of the new interface | Until the reapply, the entry can put that address into the pool. Nothing is translated then, because no interface has the output feature |
| AC-25 | A commit changes the endpoints of the tunnel that is the outside interface, and no firewall line. Ze deletes the tunnel in VPP and makes it again | A new connection through the tunnel is translated, with no firewall commit. This holds when the new tunnel has the old index and when it has another one | Packets that leave between the creation of the tunnel and the apply can be untranslated (R-2) |
| AC-26 | VPP refuses the apply that an interface event started, or does not answer it | `doctor-firewall-vpp-nat-reapply` names the interface, VPP's answer and the fix of that error, and says that traffic leaving by the interface is not translated. It names no VPP restart, no unfiltered traffic and no plugin restart. Ze tries again every 30 seconds, and the first apply that succeeds clears the finding | The finding stays while VPP refuses. A failure after a VPP restart is reported as today |

### Refused at commit

"Both backends to `kernel`" in this table stands for the text of `kernelFix`:
`set firewall backend kernel and set interface backend kernel`. The firewall
backend alone is not a fix, because Ze refuses the kernel firewall while VPP
carries the interfaces.

| Form | Reason on VPP | Fix in the message |
|------|---------------|--------------------|
| `snat` or `masquerade` without `output-interface`, or with a wildcard or an interface-group in it | VPP translates per interface, and two translated interfaces translate each other's replies | Name one interface, or both backends to `kernel` |
| `snat` or `masquerade` with any match beside `output-interface`: `source-address`, `destination-address`, `protocol`, a port, or any other | VPP translates every new connection that leaves by the interface, so the match would do nothing | Delete the match, or both backends to `kernel` |
| A second `snat` or `masquerade` action, in the same term, in another term or in another table | VPP has one address pool, and a connection of either action could get the address of the other | Keep one action, or both backends to `kernel` |
| `dnat` without a source NAT term on the same interface | With an empty pool, the output feature drops every packet that leaves | Add the source NAT term, or both backends to `kernel` |
| `dnat` without `input-interface`, without one /32 `destination-address`, without `protocol`, or without one `destination-port` | A mapping needs one interface, one address, one protocol and one port | Add the match |
| `dnat` with `source-address` | A mapping has no field for it, so the server would be open to every source | Both backends to `kernel`, or delete the match. The message says that deleting it opens the server to everyone |
| `dnat` with any other match: `source-port`, `connection-state`, `tcp-flags`, or any other | A mapping has no field for it, so the server would be open to more than the term says | Both backends to `kernel`, or delete the match. The message says that the term then takes more connections |
| `input-interface` of `dnat` with a wildcard or an interface-group | A mapping needs one interface | Name one interface, or both backends to `kernel` |
| Two `dnat` actions of one address, protocol and port, in one term or in two | VPP holds one mapping for them, and on Linux the first one decides | Remove the second one |
| `dnat` with several ports, a protocol other than TCP or UDP, or a target range of addresses or ports | A mapping has one port on each side | One term for each port, or both backends to `kernel` |
| `snat` with a port, `masquerade` with a port range or flags | VPP chooses ports by its own method | Remove the option, or both backends to `kernel` |
| `masquerade` in a table of family `inet` or `ip6`, and every IPv6 target | NAT44 translates IPv4 alone, and Linux would translate both | A table of family `ip` |
| `masquerade` on an interface with several configured IPv4 addresses | Linux chooses by next hop, VPP takes the first address | `snat` to the wanted address |
| Source NAT outside `postrouting`, `dnat` outside `prerouting` | VPP has no other place for them | The hook to use |
| `policy drop` on a NAT chain, `drop` or `flow-offload` in a NAT term | A NAT chain cannot drop in VPP | A filter chain |
| `redirect`, `exclude`, `destination-local` | VPP has no exact form that this backend writes | Both backends to `kernel` |
| `limit-rate` beside NAT | Refused today, unchanged | As today |
| Beside NAT: `destination-address` or `destination-port` in a filter chain on arriving packets | VPP filters before it translates back. Linux filters after | Hook `prerouting` with a priority below -100 |
| Beside NAT: `source-address` or `source-port` in a filter chain on leaving packets | VPP filters after it translates. Linux filters before | Hook `postrouting` with a priority above 100 |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Shares one address with a LAN, on VPP | config -> verifier -> read -> pool, output feature -> packet and reply | scenario `firewall-nat44`, checks `masquerade-reply` and `snat-reply` |
| 2 | Publishes a web server behind the router | config -> verifier -> mapping -> packet and reply | scenario `firewall-nat44`, check `dnat-reply` |
| 3 | Keeps managing the router through the same interface | outside host -> VPP -> router, and router -> VPP -> outside host | scenario `firewall-nat44`, checks `router-reachable` and `snat-reply` |
| 4 | Commits an unrelated change, then removes NAT | commit -> read, no write; commit -> removal | scenario `firewall-nat44`, checks `recommit-keeps-session` and `removed` |
| 5 | Writes a NAT form VPP cannot hold | `ze config validate` -> verifier -> message with the fix | `test/parse/firewall-vpp-nat-exact.ci` |

## 🧪 TDD Test Plan

### Unit Tests

The fake VPP of the unit tests answers as VPP does: an address or a mapping that
exists is refused, a range stops at the first address that exists and keeps the
ones before it, and each dump lists what is held. The delete of an interface-bound
entry whose address the pool does not hold removes the entry and answers -6. An
entry is refused while the pool holds the address of its interface, and its delete
takes that address away. Two mappings of one external address, port and protocol are
refused. The delete of an entry is refused while no interface has its index.

| Test | Validates | Status |
|------|-----------|--------|
| `TestNATPlanAccepted` | The wanted state of `masquerade`, `snat` and `dnat` (AC-1 to AC-3), external address, port and interface included | |
| `TestNATPlanRefused` | One case for each row of "Refused at commit" that the verifier decides (AC-14, AC-15), each with its fix. No fix names `firewall backend kernel` alone. One term with `snat` and `masquerade` is refused, an interface-group gets the fix "Name one interface", and the message for `dnat` with `source-address` says that deleting the match opens the server to everyone | |
| `TestNATPlanRefusesEveryOtherMatch` | AC-15: each match type of `internal/component/firewall/model.go`, `destination-address`, `protocol` and both ports among them, on `snat` and `masquerade`, and each type that a mapping cannot hold on `dnat`. The test fails when the model has a match type that the test does not list | |
| `TestNATPlanFilterChains` | AC-16, both the refused chains and the ones the fix names | |
| `TestNATTreeCheckMasqueradeAddresses` | A `masquerade` interface with one, several and no configured addresses | |
| `TestApplyNATUnchangedWritesNothing` | AC-5, and AC-10 (b) and (c), on a second apply and on a new backend over the same fake | |
| `TestApplyNATFlush` | AC-10 (a) and AC-11 (a): an apply of no tables deletes every object of Ze and no foreign one, and a new backend over the same fake writes the NAT anew | |
| `TestApplyNATReconcile` | AC-6, AC-7, AC-8, AC-11 (b) and (c): the exact messages of each transition | |
| `TestApplyNATSwapSourceKind` | AC-22: the exact messages of `snat` to `masquerade` and back, each with a range that has the address of the interface, one that is only this address, and one without it. A failure at each write restores the pool and the entry | |
| `TestApplyNATLeftoverRecords` | AC-23: records of A-B and A-C, then a wanted A-D, a wanted A-C, `masquerade` and no NAT, each also with A as the address of the interface | |
| `TestApplyNATFailureAtEachWrite` | AC-9: a failure injected at every write leaves the fake as it was before, and one inside a range does too. When a request of the undo fails as well, the error of the apply holds both errors and reports the configuration as lost, and the next apply on the same fake leaves exactly the wanted NAT | |
| `TestApplyNATLostAnswer` | A write with no answer is undone, and an object that is absent does not fail the undo | |
| `TestApplyNATForeignState` | AC-13, each kind of foreign object | |
| `TestApplyNATStaleInterfaceRecord` | AC-24: the record of a deleted interface stays until its index is in use again. A `created` event of any name then starts an apply, which deletes the entry, the address it brought and the record. Without such a record, an event of another name starts none | |
| `TestApplyNATPendingInterface` | AC-17: no write, the finding, the reapply on the event | |
| `TestApplyNATInterfaceRemade` | AC-25: a `created` and an `up` of the outside interface each start an apply, also when nothing is pending. With the same index the one write is the feature. With another index the new record, entry and feature are written, and the old ones wait as in AC-24. An `up` of an interface that lost nothing writes nothing | |
| `TestApplyNATReapplyFails` | AC-26, with a clock the test drives: a refusal and a lost answer after an event raise `doctor-firewall-vpp-nat-reapply` with the interface, the answer and the fix of that error, and never a plugin restart. The next try runs after 30 seconds, a success clears the finding, a commit that succeeds ends the tries, and so does the stop of the backend. A failure after a VPP restart still raises `doctor-firewall-reapply` | |
| `TestApplyNATAddressMoved` | AC-20: the first apply of a new backend makes the entry again when its pool address is gone and the interface has another, and writes nothing when the pool followed | |
| `TestApplyNATEntryDeleteAnswer` | AC-21: a -6 with the entry gone, a -6 with the entry still listed, a -6 and then no answer to the read, and another error. Each in the repair, in the removal and in the undo | |
| `TestApplyWithoutNATPlugin` | AC-19: a VPP that knows no NAT message | |
| `TestInterfaceRoleUsagesNAT` | AC-18: the outside interface is reported once | |
| `TestBackendPluginAPIsAreDeclared` (existing) | Each new message is declared for the NAT plugin | |

`TestApplyNATSNAT`, `TestApplyNATMasquerade`, `TestApplyNATDNAT`,
`TestBuildDNATMappingProtocol`, `TestVerifyAcceptsSNATInNATChain`,
`TestVerifyAcceptsMasqueradeInNATChain`, `TestVerifyAcceptsDNATInNATChain` and
`TestVerifyConfigVPPNATBackendKeepsItsOwnPlacement` assert the behavior this spec
calls a defect. So does the accepted `snat` case of
`test/parse/firewall-vpp-snat-source-match-refused.ci`. Each change to them goes to
`ze-test-judge` with the row of "Refused at commit" or the criterion it follows.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `dnat` destination port and target port | 1-65535 | 65535 | 0 | 65536 |
| `snat` range, number of addresses | 1 or more | a range of one address, and one that ends at .255 | the end below the start | N-A |
| `dnat` destination prefix length | 32 | 32 | 31 | N-A |
| Port of a pool record | 1-65534 | 65534 | 0, which would match packets | 65535, which is the port of the outside record |
| Priority of a filter chain on arriving packets with a destination match, beside NAT | below -100 | -101 | N-A | -100 |
| Priority of a filter chain on leaving packets with a source match, beside NAT | above 100 | 101 | 100 | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-vpp-nat-exact` | `test/parse/firewall-vpp-nat-exact.ci` | The three accepted forms validate. Each refused form names its term and its fix, a `masquerade` and an `snat` term with `destination-address`, `protocol` or `destination-port` among them. The same text with `firewall backend` and `interface backend` both set to `kernel` validates | |
| `vpp-interface-in-use` (existing, extended) | `test/plugin/vpp-interface-in-use.ci` | AC-18: `ze config validate` refuses a NAT term whose outside interface is a bond member. A commit in the SSH editor that deletes the interface a NAT term names is refused, and one that deletes both is accepted | |
| `firewall-nat44` | real-VPP scenario of `./le test deployment vpp` | The proof below | |

The scenario runs on the Linux server against the VPP v26.06 container of the
other scenarios. VPP gets two TAP interfaces, each in a network namespace of its
own: one holds the inside host, the other the outside host. Both hosts are Linux
sockets, so an answer counts only when it reaches the socket that asked.

| Check | What passes |
|-------|-------------|
| `masquerade-reply` | The outside host logs the router's address as source, and the inside host receives the answer (TCP, UDP, ping) |
| `address-follow` | The outside interface gets another address twice. The first time by a commit. The second time in the configuration while Ze is stopped with `flush-on-shutdown false` and VPP runs on. The next connection carries the new address each time. The second change makes VPP answer -6 to the delete of the entry, and no apply is reported as failed (AC-21) |
| `interface-remade` | The outside interface is a tunnel. A commit changes its endpoints and no firewall line, and the next connection through it is translated (AC-25) |
| `snat-reply` | The same with an address of the range, which does not hold the router's own address. The router also opens a TCP connection to the outside host. That host logs an address of the range as source, and the router receives the answer (AC-4, A-24) |
| `dnat-reply` | The outside host connects to the public address and port, and receives the answer of the inside server from that address |
| `router-reachable` | The outside host pings the router, opens a TCP connection to it and sends it UDP, and the router opens a TCP connection to the outside host. Each one is answered, with the default TTL of Linux and with TTL 2. A TCP connection to the router with TTL 1 is answered without the NAT term and not with it, which is what the guide says (A-23) |
| `recommit-keeps-session` | An open connection still carries data after a commit without NAT changes and one that changes an ACL |
| `range-shrunk` | `show nat44 addresses` lists exactly the new range |
| `failed-apply` | A foreign pool address inside the new range makes the commit fail. The connection of the previous configuration still works, and VPP lists the previous addresses and the foreign one |
| `snat-masquerade-swap` | `snat` to a range with the router's address is replaced by `masquerade`, and back. Each commit succeeds, VPP lists exactly the new pool, and a new connection carries the router's address. An open connection to the published server still carries data |
| `ze-restart` | Three runs. (a) SIGTERM with the default: VPP lists no object of Ze while Ze is stopped, the outside host sees the inside address, and after the start a new connection is translated. (b) SIGTERM with `flush-on-shutdown false`, and (c) SIGKILL: the open connection carries data while Ze is stopped and after the start, and VPP lists each object once |
| `vpp-restart` | VPP restarts, and a new connection is translated with no commit |
| `late-interface` | The outside interface is made after the commit, and the next connection is translated |
| `removed` | After the last NAT chain goes, the outside host sees the inside address, and VPP lists no object of Ze |

The `failed-apply` check is refused in the read phase. A failure in the middle of
the writes is injected in the unit tests, at every write, because no real VPP
fails there on demand.

AC-23, AC-24 and AC-26 are proved on the fake alone. A stop between two writes, an
interface that gets a chosen index, and a VPP that refuses one apply and takes the
next cannot be made on demand. The answers of VPP that AC-23 and AC-24 rest on were
measured (A-12, A-15, A-20), and the fake gives the same ones.

Each traffic check first runs without the NAT term and must fail. That shows that
the check sees translation and not only connectivity.

### Interop Tests (Scope: protocol)
N-A: no protocol peer. The real-VPP scenario is the proof against the other program.

## Subsystems changed
- `internal/plugins/firewall/vpp` - the NAT planner, the verifier checks, the NAT read, write and undo, the ownership records, the interface events and the next try, the tree check, the role provider, the doctor codes
- `internal/component/firewall` - `ReapplyBackend` takes the cause of the reapply from its caller
- `internal/component/vpp` - the shared reader of the interface tag
- `internal/plugins/iface/vpp` - uses that shared reader
- `internal/le/test/deployment` - the scenario `firewall-nat44`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | The design uses `output-interface`, `input-interface`, `snat`, `dnat` and `masquerade`, which exist |
| YANG validation constraints | No | No new leaf |
| YANG custom validators | No | The checks span terms and tables, so they are in the verifier and one tree check |
| CLI commands/flags | No | No command |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No new leaf |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | N-A | No output |
| Env var registration | N-A | The existing `ze.firewall.vpp.reply-timeout` bounds each new message |
| Doctor check for runtime dependencies | No | `nat_plugin.so` has its check, `doctor-vpp-nat-plugin`. No new dependency |
| Doctor code per problem class | Yes | `doctor-firewall-vpp-nat-pending`, a runtime finding of the backend: the outside interface is absent. `doctor-firewall-vpp-nat-reapply`, a runtime finding too: the apply after an interface event failed. A failed reapply after a VPP restart keeps `doctor-firewall-reapply`. A refused commit answers its error |
| Prometheus counters/metrics | No | The apply is measured by `ze_firewall_apply_duration_seconds`. NAT session counters are another feature |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/vpp-firewall-backend.md` |
| 2 | Config syntax changed? | No | No new syntax. What VPP accepts is in the guide |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | The plugin list does not describe NAT forms |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md`, the VPP compatibility section; `docs/guide/vpp.md` |
| 7 | Wire format changed? | No | VPP's messages are unchanged. The records are on the design page |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: a thirteenth scenario |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | The comparison pages list NAT for the kernel dataplane, and VPP is not in the first release |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/research/vpp-deployment-reference.md` ("Incompatible Role Matrix") |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | The backend subscribes to two more interface events, `created` and `up`: check the inventory pages in the last phase |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/firewall/README.md` (it says that NAT on VPP translates no packet yet), `docs/architecture/core-design.md` and `docs/architecture/gtsm.md` (anchored to `verify.go` for other subjects, unaffected), `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (unaffected) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/firewall.md`: one worked example that is the same on both backends |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/vpp-firewall-backend.md` | It says since 2026-12-24 that NAT does not work on VPP, which is wrong after this work, and the evidence gains a real-VPP proof | 6 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/firewall.md` (rows `snat`, `masquerade`, `dnat`, `output-interface`; differences from Linux), `docs/guide/dataplane-features.md` (its summary of the NAT limits), `docs/guide/vpp.md` | They say since 2026-12-24 that NAT does not work on VPP, and that interface matches are refused everywhere. The rows `snat` and `masquerade`, and `dnat`, give `set firewall backend kernel` and `set interface backend kernel` as the fix for all NAT. After this work that fix belongs to the refused forms alone, and it still names both backends, set in one commit. Missing: what an orderly stop, `flush-on-shutdown false` and a crash leave, that a change between `snat` and `masquerade` on the router's address ends its connections, the two findings with their fixes, and the differences of "Known Limitations". Three of these are warnings beside the example. (1) A BGP neighbour that sends TTL 1 on the NAT interface: its session does not open, no message says why, and the fix is on the neighbour: `ebgp-multihop 2` in FRR, `multihop 2` in BIRD (R-15). For BIRD the guide also says that `multihop 2` changes the default gateway mode from direct to recursive, so BIRD then resolves the next hop of a route through its routing table, and that BIRD refuses `gateway direct` beside it. (2) A BGP session of the router beside `snat` to other addresses: when the router opens it, it leaves with a pool address, and a neighbour configured for the address of the interface refuses it. The fix is `masquerade`, or `snat` to the address of the interface alone (R-16). (3) An IPsec or GRE tunnel of the router beside such an `snat`, with the same fix (A-24). In `docs/guide/vpp.md`, "does not add the firewall to that tunnel until the next firewall commit" becomes untrue for the outside interface: its events apply all tables, so the filters reach it too. For another tunnel it stays true. No page offers DHCP on VPP | 6 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: `grep -ril "masquerade\|nat44" website`; `website/use-cases/fttp-cpe/index.md` describes the kernel backend | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: `grep -ril "masquerade\|nat44"` over the three pages | Nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `firewall.md`, `vpp.md`, `dataplane-features.md`, `feature-inventory.md` | They follow the pages above | wiki sync |

## Design presentation

### What changes

NAT on VPP starts to work, with the configuration that a Linux operator already
writes. The source NAT term names the interface that faces the internet, in
`output-interface`, and the `dnat` terms name the same one in `input-interface`.
Ze programs that interface as VPP's NAT interface. Leaving connections get the
public address, arriving ones reach the published servers, and the answers are
translated back. TCP, UDP, ESP, GRE and ping to the router itself keep passing when
they arrive with a TTL above 1. VPP drops the other ICMP types, such as timestamp
requests.

**A BGP neighbour on that interface can lose its session.** VPP's NAT lets no packet
in that arrives with TTL 1, and FRR and BIRD send TTL 1 to a directly connected eBGP
peer by default. The session then does not open, and no message says why. The neighbour
must send a higher TTL. On Linux its session continues.

**Beside `snat` to other addresses, a BGP session that the router opens leaves with one
of them**, as on Linux. A neighbour configured for the address of the interface refuses
it. `masquerade`, or `snat` to the address of the interface alone, avoids this.

VPP can hold one source NAT action exactly, because it has one pool of addresses.
Every other form is refused at commit, with the reason and the fix. A second
commit, a removal, a failed commit and a restart of Ze or VPP all leave what the
configuration says. When Ze is stopped in order, its NAT goes with its other tables,
as on Linux. When Ze crashes, or `flush-on-shutdown` is false, VPP keeps translating,
and the next Ze recognizes its NAT and leaves it running.

The four questions of the design, and what answered each:

| Question | Answer | From |
|----------|--------|------|
| How are the inside and outside interfaces named? | The configuration says it already: `output-interface` and `input-interface`. The inside needs no name, on VPP as on Linux | The Linux meaning of `postrouting` and `prerouting` |
| Who owns NAT state found in VPP? | Ze owns what it marked in VPP. It never deletes the rest | The ACL tags, the interface tags and the FIB source of `fib-vpp` |
| What happens with a pool address Ze has no record of? | The commit is refused, and the message names the address and the command. Ze does not delete it, and cannot work beside it: VPP would use it for Ze's connections | Exact-or-reject, and the refusal of limits beside foreign NAT44 |
| Are the forms that are not built refused? | Yes, at commit | Exact-or-reject (`ai/rules/protocol.md`) |

### Before and after

1. A LAN behind one address, and a published web server:

   ```
   firewall {
       backend vpp;
       table wan-nat {
           family ip;
           chain srcnat {
               type nat;
               hook postrouting;
               priority 100;
               policy accept;
               term out {
                   when { output-interface wan0; }
                   then { masquerade; }
               }
           }
           chain dstnat {
               type nat;
               hook prerouting;
               priority -100;
               policy accept;
               term web {
                   when {
                       input-interface wan0;
                       destination-address 203.0.113.10/32;
                       protocol tcp;
                       destination-port 443;
                   }
                   then { dnat { to "10.0.0.5:8443"; } }
               }
           }
       }
   }
   ```

   Before: the commit is refused, because VPP takes no interface match. Without
   the two interface lines it is accepted, and nothing is translated. After: it is
   accepted and does what it does with both backends set to `kernel`.

2. A pool of addresses: `then { snat { to "203.0.113.10-203.0.113.20"; } }` in
   the term `out`. Before: the first commit succeeds without translating, and the
   second fails with "Value already exists". After: both succeed, and the second
   writes nothing.

3. A second source NAT term. Before: accepted. After: refused. The message names
   both terms, says that VPP has one address pool, and gives the fix: delete one
   term, or `set firewall backend kernel and set interface backend kernel`.

4. The last NAT chain is deleted. Before: the addresses and mappings stay in VPP.
   After: Ze removes them.

5. A pool address that somebody added with `vppctl`. Before: Ze does not notice.
   After: the commit is refused, and names the address and the command that
   removes it.

6. `snat { to "203.0.113.10"; }`, where 203.0.113.10 is the address of `wan0`, is
   replaced by `masquerade`, or the other way round. Before: neither translates.
   After: the commit works, and new connections are translated. **The connections
   that the hosts behind the router had open through that address end**, although the
   address does not change. VPP gives no way to keep them. On Linux they continue.
   Connections to a published server continue on both.

7. `then { masquerade; }` with `destination-address 192.0.2.0/24` in `when`.
   Before: refused. After: refused, and the message gives a fix: delete the match, or
   set both backends to `kernel`.

8. Ze is stopped with `flush-on-shutdown` at its default, on a VPP that keeps
   running. Before: the NAT state stays in VPP. After: Ze removes it, translated
   connections end, and the next start translates new ones.

9. The outside interface is a tunnel, and a commit changes its endpoints. Before: no
   NAT works. After: Ze makes the tunnel again and then puts NAT on it, with no
   firewall commit. When VPP refuses that, `ze doctor` names the interface, VPP's
   answer and the fix, and Ze tries again every 30 seconds.

10. `wan0` also carries an eBGP session with a directly connected FRR router that has
    FRR's default TTL. Before: the session works, and nothing is translated. After the
    `masquerade` commit: the session ends when its hold time runs out, and comes back
    once the neighbour has `ebgp-multihop 2`. The neighbour gets no message that says
    why, and Ze gives no warning, because it cannot see which TTL a neighbour sends.
    The guide says it.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Mark the outside interface as outside and all others as inside | A LAN packet to a published address would be handled by NAT on its way in, which Linux does not do with `input-interface wan0`. It also needs a list of inside interfaces that no configuration names |
| Mark every interface as a translating output, as `masquerade` does today | The answers between two such interfaces are translated again or dropped |
| Remember in Ze's own store what was added to VPP | The store is wrong after a VPP restart or a crash between two writes. ACLs, interfaces and routes are all marked in VPP |
| Disable NAT44 and program it anew at each commit | Every commit would end every translated connection, and delete what others added |
| New configuration words for inside and outside | The existing words say it, and a configuration would mean two things on two backends |
| Refuse NAT on VPP completely | It is exact and small to build, but the most common use, one address for a LAN, can be exact on VPP |
| Another mode of VPP's NAT44 plugins, for neighbours that send TTL 1 | The inside, outside and output features of NAT44-ED and of `nat44-ei` have the same test on arriving packets |
| The plugin `cnat` for every form, which lets TTL 1 in | It can hold `masquerade`, `snat` to one address, and `dnat` with a changed port. It cannot hold the rest of this design. Its API takes no range (AC-2). ESP and GRE from hosts behind the router leave with their inside address. It needs its feature on every inside interface, which no configuration names. Its objects carry no tag, and its lists leave out part of what was set, so a later Ze could not know its own (AC-10, AC-11). VPP v26.06 declares it as in development |
| `cnat` for `masquerade` and `snat` to one address, and NAT44-ED for the rest | `masquerade` keeps every gap of the row above except the range. The gain ends with the first `dnat` term, because NAT44-ED then tests the TTL on the same interface. With no address in its pool, NAT44-ED also drops each new connection that leaves there. The first `dnat` term or range would therefore move all of NAT to the other plugin, end every translated connection, and stop the BGP session that worked until then. Ze would also need two ways to own, read and undo NAT |
| Send such packets to the router before NAT sees them, with VPP's policy forwarding (`abf`) | Its rules cannot match a TTL, so all packets of the neighbour would pass NAT by. NAT then knows no session for a connection the neighbour opens, and drops the router's SYN-ACK (the Fact of A-13). VPP also declares no order between the two features |
| A finding that names each BGP neighbour on the NAT interface | The addresses can be matched, but the TTL of a neighbour is not visible to Ze. The finding would stay after the neighbour is corrected, and nothing in Ze's configuration could clear it |

### Documents departed from

None. No decision is departed from.

An earlier form of this spec named two pages here, for four sentences. Those
sentences presented the broken NAT code as working. They held no decision: the
decision is that a backend refuses what it cannot apply exactly, and this design
follows it. The pages were corrected on 2026-12-24, before this design was judged:

| Page and section | The page said | It says now |
|------------------|---------------|-------------|
| `docs/architecture/firewall/fw-6-firewall-vpp.md`, the NAT list item | `snat` "marks every VPP interface as inside" | That marking translates nothing |
| The same list item | For `dnat`, "destination and source address matches are accepted with it" | The matches are accepted and not applied |
| The same page, "The order of an apply" | "A NAT apply deletes mappings and keeps no record of them" | The undo of the NAT step can also remove what an earlier commit added |
| `docs/research/vpp-deployment-reference.md`, "Incompatible Role Matrix" | The "provider intentionally emits no usages" for NAT44 chains | It emits none because every interface is marked, which translates nothing |

The work of this spec changes these pages again, to say what NAT then does.

### Choices for Thomas

None. The four questions are answered above from the rulings, the pages and the
Linux behavior. The measurements of 2026-12-24 showed that TCP connections to the
router and from the router work beside NAT (A-2 and A-6), and so do UDP, ESP and GRE
(A-16 and A-17), when they arrive with a TTL above 1. A packet with TTL 1 does not
pass (A-23). No mode of VPP's NAT44 plugins lets it in. The plugin `cnat` would, but it
cannot hold this design. "Alternatives set aside" says what is missing.

When the pool does not hold the router's own address, what the router starts leaves with
a pool address (A-24). `snat` on Linux does the same. The last probe measured A-23 and
A-24 on 2026-12-24. Neither one is a choice: the guide states both, and no write to VPP
depends on them.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | none | - | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add the failing scenario `firewall-nat44`, which stays in the lab, and the failing `.ci`. The probes ran on 2026-12-24, before this phase, so it holds none
   - Tests: `./le test deployment vpp scenario firewall-nat44`, `test/parse/firewall-vpp-nat-exact.ci`, the new cases of `test/plugin/vpp-interface-in-use.ci`
   - Verify: the two tests are red, because NAT does not translate yet and the refusals are missing
2. **Phase: Planner and refusals** -- one planner over all tables, called by the verifier and the apply; the tree check; the role provider
   - Tests: `TestNATPlanAccepted`, `TestNATPlanRefused`, `TestNATPlanRefusesEveryOtherMatch`, `TestNATPlanFilterChains`, `TestNATTreeCheckMasqueradeAddresses`, `TestInterfaceRoleUsagesNAT`
   - Verify: both `.ci` tests turn green
3. **Phase: Read, write and undo** -- the dumps, the records, the difference, the undo of each write, the declared messages
   - Tests: `TestApplyNATUnchangedWritesNothing`, `TestApplyNATFlush`, `TestApplyNATReconcile`, `TestApplyNATSwapSourceKind`, `TestApplyNATLeftoverRecords`, `TestApplyNATFailureAtEachWrite`, `TestApplyNATLostAnswer`, `TestApplyNATForeignState`, `TestApplyNATStaleInterfaceRecord`, `TestApplyNATEntryDeleteAnswer`, `TestApplyWithoutNATPlugin`
   - Verify: the checks with traffic of the scenario turn green
4. **Phase: Interface events and moved address** -- the pending state, the reapply on `created` and `up`, the cause that `ReapplyBackend` takes, the next try after 30 seconds, the two doctor codes, the entry made again at a start with a new address
   - Tests: `TestApplyNATPendingInterface`, `TestApplyNATInterfaceRemade`, `TestApplyNATReapplyFails`, `TestApplyNATAddressMoved`, scenario checks `late-interface`, `interface-remade` and `address-follow`
   - Verify: each finding clears when NAT is active
5. **Phase: The whole scenario** -- failed apply, the three stops of Ze, VPP restart, the change between `snat` and `masquerade`, removal, each against real VPP
   - Tests: all checks of `firewall-nat44`
   - Verify: revert the write phase once and see each traffic check red
6. **Phase: Pages** -- the pages of the two documentation tables

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | The external address of a mapping is the term's destination. The fake refuses an existing address as VPP does |
| Naming | The tags fit 63 octets with the longest table, chain and term name, or the term is refused |
| Data flow | The verifier and the apply call one planner. No NAT form is decided in two places |
| Ownership | No delete is sent for an object without a record or tag, on any path, undo included |
| Order | No interface has the output feature while forwarding is off. The pool is empty beside it in two cases alone: between the two requests that replace an address or an entry (step 3 and step 4), and while a `masquerade` interface has no address |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, and `doctor-firewall-vpp-nat-pending` and `doctor-firewall-vpp-nat-reapply` carry their fix. The second never names a plugin restart |
| Rule: exact-or-reject | For each form accepted on VPP, the scenario compares with the kernel meaning in "Current Behavior" |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Translation in both directions on real VPP | `./le test deployment vpp scenario firewall-nat44` |
| Refusals with fixes | the parse suite, `firewall-vpp-nat-exact` |
| Reconcile, undo and ownership | the package tests of `internal/plugins/firewall/vpp` |
| VPP facts on the design page | `grep -n "nat44" docs/architecture/firewall/fw-6-firewall-vpp.md` shows verified rows |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| A mapping wider than its term | A match that is accepted and not applied opens an inside server. Each match of a `dnat` term is applied or refused |
| Untranslated leak | A NAT term that is accepted and inactive is reported. The window of a late or remade interface is one apply, and a failed one is reported |
| Filter bypass | A filter chain that reads another address than the operator meant is refused beside NAT |
| Foreign state | Names and tags read from VPP are printed as data, bounded in length |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| The real-VPP scenario contradicts an assumption | DESIGN: the column "If wrong" says what changes |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- A test that asserts the messages sent to a fake proves the messages, not the translation. The NAT apply tests assert messages, and by reading the code no NAT form works.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `rollback-forgets-partial-apply.md` | 2026-11-08 | overlapping snat ranges pass verify; partial range add leaks, undo deletes whole ranges |
| `apply-re-adds-what-the-data-plane-already-holds.md` | 2026-11-08 | `applySNAT` re-adds pooled addresses (VALUE_EXIST); removed term's addresses never deleted |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One outside interface with VPP's output feature | In and out features; every interface | It is the one VPP mode that has the Linux meaning without naming the inside |
| NAT44-ED holds every form | `cnat` for every form; `cnat` for `masquerade` beside NAT44-ED | `cnat` lets TTL 1 in, but has no range, no ESP or GRE and no tag. Two plugins would change how NAT behaves with the first `dnat` term |
| Every `created` or `up` of the outside interface starts an apply | Only while NAT waits for the interface | VPP takes the feature away with the interface, and Ze gets no other signal when it makes a tunnel again |
| The caller of `ReapplyBackend` names the cause | One finding for every failure | The finding of a VPP restart is false after an interface event, and its fix would remove all of Ze's NAT |
| One source NAT action | Refuse only overlapping ranges, as the skeleton said | Ranges that do not overlap still share VPP's one pool, so a connection of one term could get an address of the other |
| Forwarding is always on beside Ze's NAT | Leave VPP's default | The default drops traffic to the router itself, which Linux passes |
| Ownership records are static mappings that match nothing | Ze's own store; owning every pool address | They live and die with the state they describe |
| The outside record has port 65535, a pool record the lowest free port below it | Port 1 for both, and port 2 during a replacement | With one port, both records have the same key in VPP when the range starts at the address of the interface. With two ports, a third range after an interrupted replacement has none left |
| A change between `snat` and `masquerade` on the address of the interface deletes the old object first | Refuse the change; add the new object first | VPP refuses the new object while the old one holds the address. A refusal would force two commits with the same lost connections |
| NAT44 stays enabled after the last chain | Disable the plugin | Disabling deletes the NAT state of others, and VPP does not say who enabled it |

## Known Limitations
- One internet interface per VPP can translate. Two need both `firewall backend kernel` and `interface backend kernel`, because VPP's pool is shared by all interfaces.
- A change between `masquerade` and an `snat` range that contains the router's own address ends the translated connections on that address. Linux keeps them.
- Ze has no DHCP client on VPP, so the outside interface needs a configured address. A `dnat` term needs its public address as a number.
- A neighbour that sends TTL 1, as a directly connected eBGP peer can, loses its session when NAT is on that interface (A-23). The connection then does not open, and a peer that opens it gets no message that says why. The peer must send a higher TTL. Other protocols that send unicast packets with TTL 1 to the router, such as OSPF, lose them too. Linux accepts all of them.
- Beside `snat` to other addresses than the router's own, what the router starts can leave with one of them (A-24), as on Linux. A BGP session that the router opens then comes from a pool address, and a neighbour configured for the address of the interface refuses it. A session that the neighbour opens keeps its addresses. An IPsec or GRE tunnel of the router fails for the same reason. Both need `masquerade`, or `snat` to the address of the interface alone.
- Differences from Linux that stay, each stated in the guide: VPP answers ARP for pool addresses and for the public addresses of `dnat` terms; it ends the sessions of a removed pool address; it drops leaving TCP packets of unknown connections that carry no SYN, and arriving ones for a `dnat` term; its NAT drops ICMP types other than echo and errors, in both directions, for the router and for the hosts behind it; a leaving ICMP error that belongs to no session is dropped too (A-18); it limits the sessions of each worker thread, and at the limit new connections fail (R-14).
- Subscriber NAT with a port block for each customer is `plan/post-release/features/spec-nat44-customer-napt.md`.

## RFC Documentation (Scope: protocol)

N-A: Scope is plugin.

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
- [ ] AC-1 to AC-26 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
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
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features: N-A, no protocol peer

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Shared NAT44-ED planner, commit verifier, tree check, and interface role provider** (`5167448bf4`):
  - Added `planNAT` (`internal/plugins/firewall/vpp/nat_plan.go`) consumed identically by `Verify` (`verify.go`), `verifyVPPNATTree` (`tree_check.go`), `interfaceRoleUsages` (`interface_roles.go`), and `reconcileWithOps` (`backend_linux.go`).
  - Enforced single-outside-interface IPv4 NAT44-ED (`family ip`, `policy accept`, `postrouting` with one `masquerade`/`snat` action and exact `output-interface`, `prerouting` with non-duplicate `dnat` terms matching the same `input-interface`, `/32` `destination-address`, `protocol tcp|udp`, single `destination-port`, and IPv4 host:port target), exhaustive refusal of unsupported matches/actions, 63-byte NAT tag limit, and AC-16 filter-chain placement beside NAT with `kernelFix` (`set firewall backend kernel and set interface backend kernel`).
  - Registered `verifyVPPNATTree` (`register.go`) via `config.RegisterTreeValidator` to refuse multi-address `masquerade` outside interfaces, and updated `interfaceRoleUsages` (`interface_roles.go`) to emit `RoleFeature` for the outside interface (AC-18).
- **NAT44-ED readback, ownership records, diff-based write, rollback, and removal** (`5a0052e6d8`, `ac44a20cdf`, `f7b785b141`):
  - Extracted shared `InterfaceTagPrefix`/`InterfaceTag`/`InterfaceTagName` into `internal/component/vpp/interface_tag.go` and updated `internal/plugins/iface/vpp/kept.go`.
  - Declared all new `nat44_ed` GoVPP binary API messages in `internal/plugins/firewall/vpp/register_startup.go` and blank-imported `binapi/ip` in `binapi_imports.go`.
  - Implemented `readNATState` (`nat_read_linux.go`) reading running config (`nat44ConfigFromReply` checking `Sessions > 0`), pool, interface bindings, static mappings, interface features, and output interfaces before any write, classifying `ze-nat/outside` (proto 255 port 65535, ignoring A-7 resolved duplicate), `ze-nat/pool` (proto 255 ports `1..65534`), and `ze/<table>/<chain>/<term>` DNAT mappings, refusing incompatible modes/VRFs/multi-IP live interfaces and foreign NAT44 state with bounded labels and exact `vppctl` removal commands (AC-13), and skipping cleanly when `nat_plugin.so` is absent with no NAT wanted (AC-19).
  - Implemented `writeNAT` and `removeDepartedNAT` (`nat_linux.go`) with per-write undo closures, `undoAddedPoolRun` pool re-dump rollback (AC-9), `deleteInterfaceAddr` `-6` re-dump check (AC-21), `snat`<->`masquerade` interface-address swap ordering (AC-22), offline `masquerade` address repair (AC-20), leftover record unification (AC-23), and stale outside-record retention after interface deletion (AC-24).
- **Interface-event reapply, 30-second retry, and runtime doctor findings** (`5fc9b2ac14`, `a50c735c6a`):
  - Registered `doctor-firewall-vpp-nat-pending` and `doctor-firewall-vpp-nat-reapply` via `diagnostic.Register` and `diagnostic.RegisterEventCode` (`internal/plugins/firewall/vpp/register_doctor_codes.go`).
  - Added `ReapplyBackendWithCause`, `ReapplyCause`, and `ReapplyFinding` in `internal/component/firewall/reapply.go` so interface-event reapply failures raise `doctor-firewall-vpp-nat-reapply` while VPP restarts keep `doctor-firewall-reapply`, and `clearReapplyFailure` clears all tracked findings on any successful apply.
  - Added single-goroutine `natEventFollower` (`internal/plugins/firewall/vpp/nat_events_linux.go`) subscribed to `interface/created` and `interface/up`, triggering reapply for late/recreated outside interfaces (AC-17, AC-25) and stale outside records (AC-24) with bounded coalescing and 30-second retry (AC-26).
- **Real-VPP scenario and `.ci` suites** (`33d2ffc9fc`, `2b4301f53b`, `97871df573`, `810e7ef760`, `889b16a53c`, `9f15a10675`, `102f9c8abc`, `7d32347c14`, `66e6c4bb70`):
  - Added `firewall-nat44` (13th scenario of `./le test deployment vpp`) with 14 real-VPP checks and `TestVPPNAT44SocketProbe` (`vppevidencenat44*.go`), `test/parse/firewall-vpp-nat-exact.ci`, and AC-18 coverage in `test/plugin/vpp-interface-in-use.ci`.

### Bugs Found/Fixed
- **VPP v26.06 `Nat44ShowRunningConfigReply.Flags` always sets `NAT44_IS_ENDPOINT_DEPENDENT` even when disabled** (`ac44a20cdf`): checking `flags != 0` skipped `nat44Enable`, causing `-126` (`UNSUPPORTED`) on static mapping add. Fixed in `nat44ConfigFromReply` (`internal/plugins/firewall/vpp/backend_linux.go`) to check `reply.Sessions > 0`, recorded in `fw-6-firewall-vpp.md` `## Facts`, and covered by `TestNAT44ConfigFromReplyEnabledState`.
- **NAT pending warning cleared on unchanged re-apply / event test race** (`a50c735c6a`): preserved `doctor-firewall-vpp-nat-pending` warning text across applies and synchronized `nat_events_linux_test.go`.
- **Real-VPP deployment harness fixes** (`97871df573`, `810e7ef760`, `f7b785b141`, `889b16a53c`, `9f15a10675`, `102f9c8abc`, `7d32347c14`, `66e6c4bb70`): scoped `SYS_ADMIN` to `firewall-nat44` netns container (`TestVPPEvidenceContainerSpecScopesSysAdmin`), fixed GRE remote IP match (`dst 203.0.113.30 `) and `.ci` timeout ordering, enabled `promote_secondaries` on `rtr-out0` for offline `address-follow`, removed lingering host TAPs before VPP restart, delivered container signals to probe servers, and matched VPP command line in `stopVPPDaemon`.

### Documentation Updates
- `features/vpp-firewall-backend.md`: updated `Description`, `Real-path tests`, and `Doc review` (2026-12-26) with source anchors (`planNAT`, `verifyVPPNATTree`, `interfaceRoleUsages`, `readNATState`, `writeNAT`, `removeDepartedNAT`, `deleteInterfaceAddr`, `natEventFollower`, `setNATState`, `natDoctorDiagnosticCodes`, `runFirewallNAT44`).
- `docs/guide/firewall.md`: updated backend table, VPP compatibility matrix (`snat`, `masquerade`, `dnat`, `input-interface`/`output-interface`), and added `### NAT on VPP` (worked example, TTL 1 FRR/BIRD warning, router-originated BGP/IPsec/GRE beside `snat` warnings, accepted/refused forms, shutdown/crash/swap behavior, runtime findings, Linux differences) with source anchors (`99ab601e11`).
- `docs/guide/vpp.md`: updated NAT44-ED plugin summary and outside-interface tunnel reapply exception with source anchor `nat_events_linux.go -- natEventFollower, followNATInterfaceEvents` (`99ab601e11`).
- `docs/guide/dataplane-features.md` (via `internal/le/doc/yangcontract/dataplane_page.go`): updated Firewall VPP verifier limits bullet (`99ab601e11`).
- `docs/architecture/firewall/README.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/testing/interop.md`, `docs/architecture/doctor-and-health-checks.md`: updated architecture, facts (`nat44_show_running_config` 2026-12-26 row), role matrix, 13th VPP scenario (`firewall-nat44`), and runtime doctor codes with source anchors (`99ab601e11`, `ac44a20cdf`).
- `./le doc check all`: 0 errors on any file in this spec's change set (all reported failures in the shared checkout belong to unrelated dirty sessions and commit `55a37dc792`'s rename of `finishCreate`/`keepTunnel` in `iface/vpp/kept.go`).
- Public pages:
  - `features/vpp-firewall-backend.md`: updated in `99ab601e11`.
  - `docs/guide/firewall.md`, `docs/guide/vpp.md`, `docs/guide/dataplane-features.md`, `docs/architecture/testing/interop.md`: updated in `99ab601e11`.
  - `website/labs/index.html`, `website/labs/vpp-dataplane/index.html`: read in full and verified still accurate; listed under `checked` in `website/changes/fragments/vpp-nat44-pool-ownership.md`.
  - Comparison pages (`docs/comparison.md`, `website/compare/bgp.md`, `website/compare/nos.md`): `grep -ril "masquerade\|nat44"` found no VPP NAT claim (first release excludes VPP).
- Wiki pages left behind until next wiki sync (from `./le doc pages list spec vpp-nat44-pool-ownership` and `### Public Pages`): `firewall.md`, `vpp.md`, `dataplane-features.md`, `address-groups.md`, `feature-inventory.md`.

### Deviations from Plan
- Added `TestNAT44ConfigFromReplyEnabledState` (`nat_reconcile_linux_test.go`), `TestApplyNATStaleRecordEventTrigger` (`nat_events_linux_test.go`), `TestReapplyBackendWithCauseReportsAndClearsDistinctFinding` (`reapply_test.go`), `TestInterfaceTagRoundTrip` (`interface_tag_test.go`), and `TestVPPNAT44ConfigAndParsers`/`TestVPPNAT44LifecycleHelpers`/`TestVPPEvidenceContainerSpecScopesSysAdmin` (`vppevidence_test.go`) beyond the TDD Plan minimum to cover newly extracted helpers and the live VPP v26.06 `Sessions > 0` finding.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `nat44ConfigFromReply` initially treated `reply.Flags != 0` as NAT44-ED enabled | VPP v26.06 sets `NAT44_IS_ENDPOINT_DEPENDENT` in `nat44_show_running_config` even when disabled and zeroes `sessions` on disable; `reply.Sessions > 0` indicates enabled | Real-VPP `firewall-nat44` run returned `-126` (`UNSUPPORTED`) on static mapping add | Fixed in `ac44a20cdf`, recorded verified Fact row in `docs/architecture/firewall/fw-6-firewall-vpp.md`, added `TestNAT44ConfigFromReplyEnabledState` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Linux `output-interface` (`masquerade`/`snat`) and `input-interface` (`dnat`) translate on VPP in both directions | Done | `internal/plugins/firewall/vpp/nat_plan.go`, `planNAT`; `nat_linux.go`, `writeNAT` | Proved on real VPP v26.06 (`firewall-nat44`: `masquerade-reply`, `snat-reply`, `dnat-reply`, `router-reachable`) |
| 2. Every other NAT form refused at commit with reason and fix | Done | `internal/plugins/firewall/vpp/nat_plan.go`, `planNAT`; `tree_check.go`, `verifyVPPNATTree`; `interface_roles.go`, `interfaceRoleUsages` | Proved by `TestNATPlanRefused`, `TestNATPlanRefusesEveryOtherMatch`, `test/parse/firewall-vpp-nat-exact.ci`, `test/plugin/vpp-interface-in-use.ci` |
| 3. Ze marks NAT state inside VPP and deletes only what it marked | Done | `internal/plugins/firewall/vpp/nat_read_linux.go`, `readNATState`; `nat_linux.go`, `writeNATOwnershipRecords`, `removeDepartedNAT` | Proved by `TestApplyNATForeignState`, `TestApplyNATLeftoverRecords`, `TestApplyNATFlush`, `firewall-nat44` (`failed-apply`, `ze-restart`, `removed`) |
| 4. Unchanged writes nothing, removed leaves nothing, failed restores prior VPP state, orderly stop flushes unless `flush-on-shutdown false` | Done | `internal/plugins/firewall/vpp/nat_linux.go`, `writeNAT`, `removeDepartedNAT`; `reconcile_linux.go`, `undoApply` | Proved by `TestApplyNATUnchangedWritesNothing`, `TestApplyNATFailureAtEachWrite`, `TestApplyNATFlush`, `firewall-nat44` (`recommit-keeps-session`, `ze-restart`, `removed`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestNATPlanAccepted`, `firewall-nat44` (`masquerade-reply`) | TCP/UDP/ICMP -> `203.0.113.1` after no-NAT control saw `10.44.1.2` |
| AC-2 | Done | `TestNATPlanAccepted`, `firewall-nat44` (`snat-reply`) | TCP/UDP/ICMP -> `203.0.113.12`; router TCP -> `203.0.113.11` |
| AC-3 | Done | `TestNATPlanAccepted`, `firewall-nat44` (`dnat-reply`) | `203.0.113.1:8443` -> `10.44.1.2:8080` after failing in control |
| AC-4 | Done | `firewall-nat44` (`router-reachable`, `snat-reply`) | Default TTL & TTL 2 passed; TTL 1 dropped under NAT after passing in control |
| AC-5 | Done | `TestApplyNATUnchangedWritesNothing`, `firewall-nat44` (`recommit-keeps-session`) | Open TCP session survived unchanged-NAT ACL recommit; zero NAT writes in unit test |
| AC-6 | Done | `TestApplyNATReconcile`, `firewall-nat44` (`range-shrunk`) | `show nat44 addresses` exact `203.0.113.10-203.0.113.11`; new TCP -> `203.0.113.11` |
| AC-7 | Done | `TestApplyNATReconcile` (`nat_reconcile_linux_test.go`) | Changed DNAT target deletes conflicting mapping in step 3a and adds updated mapping in step 6 |
| AC-8 | Done | `TestApplyNATFlush`, `firewall-nat44` (`removed`) | Inside traffic arrived untranslated `10.44.1.2`; zero Ze NAT objects remain; NAT44 stays enabled |
| AC-9 | Done | `TestApplyNATFailureAtEachWrite`, `TestApplyNATLostAnswer`, `firewall-nat44` (`failed-apply`) | Complete undo keeps prior state without `ErrRunningConfigLost`; failed undo joins both errors with `ErrRunningConfigLost` |
| AC-10 | Done | `TestApplyNATUnchangedWritesNothing`, `TestApplyNATFlush`, `firewall-nat44` (`ze-restart`) | SIGTERM default flushed & restored; SIGTERM `flush-on-shutdown false` and SIGKILL preserved sessions with single listings |
| AC-11 | Done | `TestApplyNATFlush`, `TestApplyNATReconcile` | Partial/empty restart config deletes only departed Ze objects and keeps foreign mappings |
| AC-12 | Done | `firewall-nat44` (`vpp-restart`) | After VPP restart with no Ze commit, NAT44 reapplied and translated both in2out and DNAT |
| AC-13 | Done | `TestApplyNATForeignState`, `firewall-nat44` (`failed-apply`) | Foreign pool/binding/feature/colliding mapping refused before any write with exact `vppctl` del command |
| AC-14 | Done | `TestNATPlanRefused`, `test/parse/firewall-vpp-nat-exact.ci` | Refuses missing/wildcard/group OIF, second source NAT, mismatched/standalone DNAT |
| AC-15 | Done | `TestNATPlanRefused`, `TestNATPlanRefusesEveryOtherMatch`, `test/parse/firewall-vpp-nat-exact.ci`, `test/parse/firewall-vpp-snat-source-match-refused.ci` | AST-exhaustive over all 29 `firewall.Match` types; all fixes use two-backend `kernelFix` |
| AC-16 | Done | `TestNATPlanFilterChains`, `test/parse/firewall-vpp-nat-exact.ci` | Refuses arriving dst-match outside `prerouting` < `-100` and leaving src-match outside `postrouting` > `100` |
| AC-17 | Done | `TestApplyNATPendingInterface`, `firewall-nat44` (`late-interface`) | Raises `doctor-firewall-vpp-nat-pending`; activates on late `gretun0` without second firewall commit |
| AC-18 | Done | `TestInterfaceRoleUsagesNAT`, `test/plugin/vpp-interface-in-use.ci` | Refuses bond member conflict and interface deletion while referenced; accepts deleting both |
| AC-19 | Done | `TestApplyWithoutNATPlugin` | Non-NAT firewall succeeds when `nat_plugin.so` is absent (`UnknownMsgError`) |
| AC-20 | Done | `TestApplyNATAddressMoved`, `firewall-nat44` (`address-follow`) | Live move (`203.0.113.3`) and offline move (`203.0.113.4`) both translated with pool matching new IP |
| AC-21 | Done | `TestApplyNATEntryDeleteAnswer`, `firewall-nat44` (`address-follow`) | `-6` re-dumps `nat44InterfaceAddrDump`; succeeds cleanly when entry gone, fails when still listed or unreadable |
| AC-22 | Done | `TestApplyNATSwapSourceKind`, `firewall-nat44` (`snat-masquerade-swap`) | Swaps `203.0.113.4-203.0.113.5` <-> `masquerade` preserving open DNAT session |
| AC-23 | Done | `TestApplyNATLeftoverRecords` | Unifies leftover pool records `A-B` and `A-C` and picks lowest free port in `1..65534` |
| AC-24 | Done | `TestApplyNATStaleInterfaceRecord`, `TestApplyNATStaleRecordEventTrigger` | Retains outside record when interface deleted; deletes binding and record on next interface event |
| AC-25 | Done | `TestApplyNATInterfaceRemade`, `firewall-nat44` (`interface-remade`) | Tunnel endpoint change without firewall edit reapplies NAT; TCP -> `198.51.100.1` |
| AC-26 | Done | `TestApplyNATReapplyFails`, `TestReapplyBackendWithCauseReportsAndClearsDistinctFinding` | Raises `doctor-firewall-vpp-nat-reapply` (never plugin restart), retries every 30s, clears on next successful apply; VPP restart keeps `doctor-firewall-reapply` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestNATPlanAccepted` | Done | `internal/plugins/firewall/vpp/nat_plan_test.go`, `TestNATPlanAccepted` | PASS (Linux `-race`) |
| `TestNATPlanRefused` | Done | `internal/plugins/firewall/vpp/nat_plan_test.go`, `TestNATPlanRefused` | PASS (Linux `-race`) |
| `TestNATPlanRefusesEveryOtherMatch` | Done | `internal/plugins/firewall/vpp/nat_plan_test.go`, `TestNATPlanRefusesEveryOtherMatch` | PASS (Linux `-race`) |
| `TestNATPlanFilterChains` | Done | `internal/plugins/firewall/vpp/nat_plan_test.go`, `TestNATPlanFilterChains` | PASS (Linux `-race`) |
| `TestNATTreeCheckMasqueradeAddresses` | Done | `internal/plugins/firewall/vpp/nat_plan_test.go`, `TestNATTreeCheckMasqueradeAddresses` | PASS (Linux `-race`) |
| `TestApplyNATUnchangedWritesNothing` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATUnchangedWritesNothing` | PASS (Linux `-race`) |
| `TestApplyNATFlush` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATFlush` | PASS (Linux `-race`) |
| `TestApplyNATReconcile` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATReconcile` | PASS (Linux `-race`) |
| `TestApplyNATSwapSourceKind` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATSwapSourceKind` | PASS (Linux `-race`) |
| `TestApplyNATLeftoverRecords` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATLeftoverRecords` | PASS (Linux `-race`) |
| `TestApplyNATFailureAtEachWrite` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATFailureAtEachWrite` | PASS (Linux `-race`) |
| `TestApplyNATLostAnswer` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATLostAnswer` | PASS (Linux `-race`) |
| `TestApplyNATForeignState` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATForeignState` | PASS (Linux `-race`) |
| `TestApplyNATStaleInterfaceRecord` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATStaleInterfaceRecord` | PASS (Linux `-race`) |
| `TestApplyNATPendingInterface` | Done | `internal/plugins/firewall/vpp/nat_events_linux_test.go`, `TestApplyNATPendingInterface` | PASS (Linux `-race`) |
| `TestApplyNATInterfaceRemade` | Done | `internal/plugins/firewall/vpp/nat_events_linux_test.go`, `TestApplyNATInterfaceRemade` | PASS (Linux `-race`) |
| `TestApplyNATReapplyFails` | Done | `internal/plugins/firewall/vpp/nat_events_linux_test.go`, `TestApplyNATReapplyFails` | PASS (Linux `-race`) |
| `TestApplyNATAddressMoved` | Done | `internal/plugins/firewall/vpp/nat_events_linux_test.go`, `TestApplyNATAddressMoved` | PASS (Linux `-race`) |
| `TestApplyNATEntryDeleteAnswer` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyNATEntryDeleteAnswer` | PASS (Linux `-race`) |
| `TestApplyWithoutNATPlugin` | Done | `internal/plugins/firewall/vpp/nat_reconcile_linux_test.go`, `TestApplyWithoutNATPlugin` | PASS (Linux `-race`) |
| `TestInterfaceRoleUsagesNAT` | Done | `internal/plugins/firewall/vpp/nat_plan_test.go`, `TestInterfaceRoleUsagesNAT` | PASS (Linux `-race`) |
| `TestBackendPluginAPIsAreDeclared` | Done | `internal/le/build/vpp/`, `TestBackendPluginAPIsAreDeclared` (existing) | Verifies all `firewall-nat` messages declared in `register_startup.go` |
| `firewall-vpp-nat-exact` | Done | `test/parse/firewall-vpp-nat-exact.ci` | PASS (6.6s) |
| `vpp-interface-in-use` | Done | `test/plugin/vpp-interface-in-use.ci` | PASS (21.5s, 19/19 steps) |
| `firewall-nat44` | Done | `internal/le/test/deployment/vppevidencenat44.go`, `runFirewallNAT44` | PASS (14/14 checks on real VPP v26.06) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/firewall/vpp/{nat_plan,tree_check,interface_roles,register,register_doctor_codes,register_startup,verify,ops,reconcile_linux,backend_linux,nat_read_linux,nat_linux,nat_events_linux,binapi_imports}.go` + tests | Done | Under declared subsystem `internal/plugins/firewall/vpp` |
| `internal/component/firewall/{reapply,reapply_test}.go` | Done | Under declared subsystem `internal/component/firewall` |
| `internal/component/vpp/{interface_tag,interface_tag_test}.go` | Done | Under declared subsystem `internal/component/vpp` |
| `internal/plugins/iface/vpp/kept.go` | Done | Under declared subsystem `internal/plugins/iface/vpp` |
| `internal/le/test/deployment/{actions,vppevidence,vppevidence_test,vppevidencescenarios,vppevidencenat44,vppevidencenat44_events,vppevidencenat44_lifecycle,vppevidencenat44_probe_integration_linux_test}.go` | Done | Under declared subsystem `internal/le/test/deployment` |
| `test/parse/firewall-vpp-nat-exact.ci`, `test/parse/firewall-vpp-snat-source-match-refused.ci`, `test/plugin/vpp-interface-in-use.ci` | Done | Functional and wiring tests |
| `docs/{guide/firewall,guide/vpp,guide/dataplane-features,architecture/firewall/README,architecture/firewall/fw-6-firewall-vpp,architecture/testing/interop,architecture/doctor-and-health-checks,research/vpp-deployment-reference}.md`, `features/vpp-firewall-backend.md`, `internal/le/doc/yangcontract/dataplane_page.go` | Done | Planned docs & generated `dataplane-features.md` producer |

### Audit Summary
- **Total items:** 4 Task requirements, 26 Acceptance Criteria, 25 TDD Plan tests, 55 files across 16 `Spec-work:` commits
- **Done:** All 4 Task requirements, all 26 ACs, all 25 TDD Plan tests, all 55 files
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (additional regression tests added as noted in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 1. Linux `output-interface` (`masquerade`/`snat`) and `input-interface` (`dnat`) translate on VPP and replies translate back | Real-VPP deployment proof (`./le test deployment vpp scenario firewall-nat44` at `66e6c4bb70`) | PASS (14/14 checks, exit 0): `masquerade-reply` (TCP/UDP/ping -> `203.0.113.1` after untranslated `10.44.1.2` control), `snat-reply` (TCP/UDP/ping -> `203.0.113.12`, router TCP -> `203.0.113.11`), `dnat-reply` (`203.0.113.1:8443` -> `10.44.1.2:8080` after failing control), `router-reachable` (default TTL & TTL 2 pass; TTL 1 dropped under NAT after passing control) |
| 2. Every other NAT form is refused at commit with its fix | Functional `.ci` + unit tests | `./le test bgp parse --pattern firewall-vpp-nat-exact` PASS (6.6s); `./le test bgp plugin --pattern vpp-interface-in-use` PASS (21.5s, 19/19 steps); `./le test unit pkg path ./internal/plugins/firewall/vpp/` PASS (8.076s, Linux `-race`, including AST-exhaustive `TestNATPlanRefusesEveryOtherMatch`) |
| 3. Ze marks NAT state inside VPP, recognizes it after restart, and deletes only what it marked | Real-VPP deployment proof + realistic-fake unit tests | `firewall-nat44` checks `failed-apply` (foreign `203.0.113.12` refused reload keeping prior session & pool), `ze-restart` (`flush-on-shutdown false` and SIGKILL kept open sessions translating with single-listed VPP state), `removed` (zero Ze NAT objects left); unit tests `TestApplyNATForeignState`, `TestApplyNATLeftoverRecords`, `TestApplyNATStaleInterfaceRecord`, `TestApplyNATFlush` PASS |
| 4. Unchanged config writes nothing, removed leaves nothing, failed restores VPP, orderly stop flushes unless `flush-on-shutdown false` | Real-VPP deployment proof + realistic-fake unit tests | `firewall-nat44` checks `recommit-keeps-session`, `range-shrunk`, `snat-masquerade-swap`, `ze-restart` (SIGTERM default flushed & restored; `flush-on-shutdown false` & SIGKILL preserved), `vpp-restart`, `late-interface`, `interface-remade`, `address-follow`, `removed`; unit tests `TestApplyNATUnchangedWritesNothing`, `TestApplyNATFailureAtEachWrite`, `TestApplyNATLostAnswer`, `TestApplyNATEntryDeleteAnswer` PASS |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All 26 ACs and all 4 Task goals are implemented and verified | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-nat44-pool-ownership-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md` |
| `./le spec review check` | `review_gate: OK (45 code files, clean, hashes match tmp/review/vpp-nat44-pool-ownership-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, style+rules+spec-completeness (all 3 lenses inline in independent closure agent; `./le go style check` OK on all 16 product Go files, `./le repo check` 0 issues in spec files, `./le test weakened check base 33d2ffc9fc~1` 0 unexplained findings in spec files, `./le doc check all` 0 issues in spec files) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| - | none | Run 1 independent review found 0 BLOCKER and 0 ISSUE across all 55 files (45 code/test files + 10 doc/spec files); closure bookkeeping items (owned journal rows, sibling spec citers, news fragment, closure sections) completed in Commit A | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/firewall/vpp/{nat_plan,tree_check,interface_roles,register_doctor_codes,nat_read_linux,nat_linux,nat_events_linux,nat_plan_test,nat_fake_linux_test,nat_reconcile_linux_test,nat_events_linux_test}.go` | Yes | All 11 files verified on HEAD via `git log --grep="Spec-work: vpp-nat44-pool-ownership" --name-only` and `read_file` |
| `internal/component/vpp/{interface_tag,interface_tag_test}.go`, `internal/component/firewall/{reapply,reapply_test}.go`, `internal/plugins/iface/vpp/kept.go` | Yes | Verified on HEAD via `read_file` and `./le go style check` (`16 Go file(s): OK`) |
| `internal/le/test/deployment/{vppevidencenat44,vppevidencenat44_events,vppevidencenat44_lifecycle,vppevidencenat44_probe_integration_linux_test}.go` | Yes | Verified on HEAD via `read_file` and `TestVPP` PASS |
| `test/parse/firewall-vpp-nat-exact.ci`, `test/parse/firewall-vpp-snat-source-match-refused.ci`, `test/plugin/vpp-interface-in-use.ci` | Yes | Verified via `read_file` and green `.ci` runs |
| `website/changes/fragments/vpp-nat44-pool-ownership.md` | Yes | Created in Commit A with required front matter (`spec`, `topic`, `feature`, `pages`, `compare`, `checked`) and 6 headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-8, AC-10, AC-12, AC-17, AC-20..AC-22, AC-25 | Real-VPP translation, router reachability, recommit, shrink, failed apply, swap, restarts, late/remade interface, address-follow, removal | `./le test deployment vpp scenario firewall-nat44` at `66e6c4bb70`: PASS (14/14 checks, exit 0) |
| AC-9, AC-11, AC-13, AC-19, AC-23, AC-24, AC-26 | Partial-write undo, lost answers, foreign-state refusal, absent plugin skip, leftover record unification, stale outside record cleanup, 30s retry & distinct doctor finding | `./le test unit pkg path ./internal/plugins/firewall/vpp/` (Linux `-race`, PASS 8.076s) and `./internal/component/firewall/` (`-race`, PASS) |
| AC-14..AC-16 | Exact commit refusals for all unsupported NAT forms, all 29 `firewall.Match` types, masquerade multi-IP tree check, and filter chains beside NAT | `./le test bgp parse --pattern firewall-vpp-nat-exact` PASS (6.6s) + `TestNATPlanRefused` / `TestNATPlanRefusesEveryOtherMatch` / `TestNATPlanFilterChains` / `TestNATTreeCheckMasqueradeAddresses` |
| AC-18 | Outside interface registered as `RoleFeature`; bond conflict & referenced deletion refused | `./le test bgp plugin --pattern vpp-interface-in-use` PASS (21.5s, 19/19 steps) + `TestInterfaceRoleUsagesNAT` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Daemon start with `masquerade` and outside interface | `./le test deployment vpp scenario firewall-nat44` (`masquerade-reply`) | Yes -- verified real VPP v26.06 PASS |
| `ze config validate` with each refused NAT form & multi-IP `masquerade` | `test/parse/firewall-vpp-nat-exact.ci` | Yes -- read file (`ze config validate`), PASS (6.6s) |
| `ze config validate` bond conflict & SSH editor delete of NAT outside interface | `test/plugin/vpp-interface-in-use.ci` | Yes -- read AC-18 cases and seq 11-12, PASS (21.5s) |
| SIGTERM / SIGKILL / restart flush and adoption | `./le test deployment vpp scenario firewall-nat44` (`ze-restart`) | Yes -- read `checkNAT44ZeRestart`, PASS |
| Tunnel endpoint change without firewall edit | `./le test deployment vpp scenario firewall-nat44` (`interface-remade`) | Yes -- read `checkNAT44InterfaceRemade`, PASS |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1..A-8, A-10..A-24 | confirmed | Verified against VPP v26.06 source & four real-VPP probes (2026-12-24, recorded in `fw-6-firewall-vpp.md` `## Facts`) and re-confirmed end-to-end by `firewall-nat44` (14/14 checks PASS at `66e6c4bb70`) |
| A-9 | confirmed | Source audit (2026-12-25): `internal/plugins/networkinstance/dataplane.go` restricts `network/instance` to `kernel`; `internal/plugins/iface/vpp/fib_instance.go` `refuseNamedInstance` refuses named instances on VPP |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `features/vpp-firewall-backend.md`, `docs/guide/firewall.md`, `docs/guide/vpp.md`, `docs/guide/dataplane-features.md` | Read against `nat_plan.go`, `tree_check.go`, `interface_roles.go`, `nat_read_linux.go`, `nat_linux.go`, `nat_events_linux.go`, `register_doctor_codes.go`, `reapply.go`; all source anchors resolve in `./le doc check all` | Yes |
| `docs/architecture/firewall/{README,fw-6-firewall-vpp}.md`, `docs/architecture/{testing/interop,doctor-and-health-checks}.md`, `docs/research/vpp-deployment-reference.md` | Read in full / diff (`99ab601e11`, `ac44a20cdf`); `fw-6-firewall-vpp.md` Facts include 2026-12-26 `nat44_show_running_config` row | Yes |
| `website/labs/index.html`, `website/labs/vpp-dataplane/index.html`, comparison pages (`docs/comparison.md`, `website/compare/{bgp,nos}.md`) | Read both lab pages (still accurate, listed in fragment `checked`); `grep -ril "masquerade\|nat44"` confirmed no VPP NAT comparison claims | Yes |
| Owned journal rows & sibling spec citers | Closed 2026-11-08 rows in `rollback-forgets-partial-apply.md` and `apply-re-adds-what-the-data-plane-already-holds.md` (`./le spec journal check` valid); cleared citers in `spec-firewall-vpp-apply-before-connect.md` and `spec-ipsec-vpp-policy-interface.md` | Yes |
