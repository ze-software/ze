# Spec: refused-commit-changes-nothing-1-apply-order

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A commit that fails while it is applied is undone in no order, and LDP undoes nothing. The owner ruled on 2027-01-01 that a commit that fails leaves everything as it was. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Every statement about the code was read on 2027-01-01. Nothing was run.

## Task

Thomas ruled on 2027-01-01 (`plan/records/ruling-refused-commit-changes-nothing.md`):

> "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required"

The author's reading for this spec, not his words: a failure that comes after the checks, during the apply, is undone to the same state. So the undo has to run in the reverse order of the applies.

| Defect | Producing function | What happens |
|---|---|---|
| Plugins that apply whole sections apply in the order of their names | `participantsWithoutOperations` (`internal/component/config/transaction/orchestrator.go`) sorts the names | A commit that changes `firewall backend` and `control-plane-protection` applies `copp` first. Its new table goes to the backend that the same commit then replaces |
| The undo has no order | `subscribeRollback` (`internal/component/plugin/server/config_tx_bridge.go`) sends `config-rollback` in the order of the participant list. `collectRollbackAcks` then reads the answers by tier, when every undo has already run | `firewall` can go back before `copp`, which then puts its earlier table on the wrong backend |
| Broken plugins restart dependents first | `handleRollbackAck`, called by `collectRollbackAcks` (`orchestrator.go`), restarts each plugin whose undo failed while it reads the answers, deepest tier first | When both failed, `copp` restarts on a `firewall` that is still broken, and the restart of `firewall` comes after it |
| LDP has no undo | `runLDPEngine` (`internal/plugins/ldp/register.go`) registers no `OnConfigRollback` | A failed commit leaves LDP sending Hellos on the interfaces of the refused config |
| LDP does not start from an apply | The same function: the start returns early without an `lsr-id`, and the apply only changes a discovery manager that exists | A commit that adds `lsr-id` to a running `ldp` block is accepted, and LDP stays silent |

Goal: plugins that apply whole sections apply in the order of their dependencies. After a failure they go back in the reverse of that order: a plugin that the config keeps goes back before the plugins it depends on, and a plugin that the commit removed goes back after them. A plugin that has to restart does so after the plugins it depends on. LDP starts and stops with the config of a commit, and after a failed commit it is what it was before, its entries in the kernel or VPP included.

Not in this spec, because it concerns commits that succeed: LDP gives no label to the prefixes of an interface that a commit adds, and changes no Hello timer on an interface that already runs (`discoveryManager.reconcile`).

## Required Reading

- [ ] `docs/architecture/config/transaction-protocol.md` - phases, rollback, dependency waiting
  → Constraint: a handler whose apply fails undoes its own part before it answers. The SDK calls `OnConfigRollback` only for an apply that was accepted.
- [ ] `docs/architecture/config/apply-ordering.md` - where a section apply sits
  → Constraint: interfaces, management, section applies, then routing by distance. This spec orders only the section applies among themselves.
- [ ] `docs/architecture/plugin/plugin-system.md` - "Dependencies"
  → Decision: the graph of `Dependencies`, `OptionalDependencies` and `StartAfter`, with the labels of the processes, already orders starts and stops.
- [ ] `docs/architecture/ldp/mpls-ldp.md` - "LDP names no forwarding writer", "local label exhaustion refuses the FEC", "reconcile discovery, do not restart the engine"
  → Constraint: the kernel or VPP holds entries of LDP. At its start LDP asks the FIB writer for one MPLS pop for each prefix it gives a label (`ldpFIB.programPop`), and the labels of its neighbors go to `sysrib`. Its undo has to take out both.
  → Constraint: a local label is never freed, so that no label means two prefixes. An undo stops giving the label out, and keeps it for the same prefix.
  → Constraint: a commit that only adds or removes an interface leaves the sessions of the others up. So the engine restarts only for another `lsr-id` or transport address.

## Current Behavior

**Source files read:**
- [ ] `internal/component/config/transaction/orchestrator.go` - `operationNodes`, `participantsWithoutOperations`, `rollBackWithin`, `collectRollbackAcks`, `tierFn`
- [ ] `internal/component/config/transaction/solver.go` - `appendSectionNodes` keeps the order in which the section nodes arrive
- [ ] `internal/component/plugin/server/config_tx_bridge.go` - `subscribeRollback`, `dispatchRollback`
- [ ] `internal/component/plugin/server/reload.go` - `affected` follows `AllProcesses`
- [ ] `internal/component/plugin/server/reload_compensation.go` - `restoreReload` runs the way back as a transaction
- [ ] `internal/component/plugin/server/startup.go` - `selectedPluginGraph`
- [ ] `internal/component/firewall/engine.go` - `resolveReloadBackend`, the apply and its undo
- [ ] `internal/plugins/ldp/register.go` - the handlers, what the start does, and the stop at the end of `runLDPEngine`
- [ ] `internal/plugins/ldp/fib.go` - `programPop`, `removePop`, `withdrawAllPeerBindings`, `replay`
- [ ] `internal/plugins/ldp/discovery_manager.go` - `reconcile`
- [ ] `internal/plugins/ldp/register_reload_conformance.go` - a fixture that holds a copy of them

**Behavior to preserve:**
- The place of the section applies between management and the routing protocols, and the one-second stagger
- Sessions of LDP that a commit does not change stay up
- One `config-rollback` for each participant, and the `Rollback:` lines of the answer

**Behavior to change:**
- The order of the section applies, of each `config-rollback`, and of the restart of broken plugins
- What an apply and a rollback do in LDP

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The startup graph | `internal/component/plugin/server/startup.go` `selectedPluginGraph`; `registry.TopologicalGraphTiers` | Orders starts, stops and restarts | Extends: it also orders the section applies and their undo |
| The order by name | `internal/component/config/transaction/orchestrator.go` `participantsWithoutOperations` | Sorts the names | Replaced. The name decides only inside one tier |
| The tiers of the rollback answers | The same file, `tierFn`, `collectRollbackAcks` | Computes tiers from registration names, and waits by tier | Replaced: deleted, because the undo itself now runs in order. A second order could disagree with the first |
| `Produces` and `Consumes` | `docs/architecture/config/transaction-protocol.md`, "Derived edges: produces and consumes" | Orders operations by the resources they declare | Does not apply: a section apply names no resource, and `Dependencies` already says that `copp` needs the firewall |
| The way back of a rejected reload | `internal/component/plugin/server/reload_compensation.go` `restoreReload` | Runs a transaction from the new config to the old one | Reused: it builds its participants with the same function, so it gets the order of its own target |
| Restart of a broken plugin | `internal/component/config/transaction/orchestrator.go` `handleRollbackAck` | Restarts it between two tiers of answers | Replaced: it records the answer, and the restarts come after the last one, in the order that the config from before the commit asks for |
| The stop of LDP | `internal/plugins/ldp/register.go`, the function that `runLDPEngine` defers; `OnBye` | Ends the sessions and the replay subscription, withdraws the labels of the neighbors, and removes each pop (`removePop`) | Extends: the apply and the rollback call it too. It also gains what an engine that runs on needs: the end of discovery and of the connects that run, and an empty neighbor table |
| LDP discovery manager | `internal/plugins/ldp/discovery_manager.go` `reconcile` | Starts and stops discovery per interface | Reused by the apply and by the rollback |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-01 | "A commit or a reload that fails leaves everything as it was" | agrees | A failed apply is undone in the reverse order, and LDP takes part |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | `internal/component/config/transaction` | "The engine does not manage per-plugin dependency graphs at runtime." | departs | The engine orders the section applies by the graph it already has for starts and stops |
| `docs/architecture/config/transaction-protocol.md` | Phase 2: Apply | `internal/component/config/transaction` | "the engine does not track inter-plugin" | departs | The same |
| `docs/architecture/config/transaction-protocol.md` | Phase 3: Rollback (conditional) | `internal/component/config/transaction` | "Drains rollback acks in reverse dependency-tier order" | departs | The plugins also get the event in that order |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | `internal/component/config/transaction` | "The engine drains rollback acks in reverse dependency-tier order." | departs | It sends the rollback in that order, one plugin after the other, so the answers come in it |
| `docs/architecture/config/transaction-protocol.md` | Phase 3: Rollback (conditional) | `internal/component/config/transaction` | "CodeBroken restarts happen between tiers so a plugin marked broken is" | departs | The restarts come after every undo, and a plugin restarts after the plugins it depends on |
| `docs/architecture/config/transaction-protocol.md` | 14. Failure Modes | `internal/component/config/transaction` | "Engine restarts plugin once via 5-stage protocol between rollback tiers." | departs | The same |
| `docs/architecture/config/transaction-protocol.md` | Rollback ordering | `internal/component/config/transaction` | "Rollback acks are collected in reverse" | departs | The rollback itself goes out in that order. Operations still go back before sections |
| `docs/architecture/ldp/mpls-ldp.md` | Decision: local label exhaustion refuses the FEC | `internal/plugins/ldp` | "1048575, and local labels are never freed." | agrees | An undo keeps the label for its prefix, and only stops giving it out |
| `docs/architecture/ldp/mpls-ldp.md` | Decision: reconcile discovery, do not restart the engine | `internal/plugins/ldp` | "alternative, restarting the whole engine, was rejected because it disturbs" | agrees | A change of interfaces still uses `reconcile`. Only another `lsr-id` or transport address restarts the engine, because a session keeps the old one |
| `docs/architecture/ldp/mpls-ldp.md` | Decision: LDP names no forwarding writer | `internal/plugins/ldp` | "`mplsfib.ApplyReplay`, so a writer that opens after LDP started, or after VPP" | agrees | The stop ends this replay before it removes the pops, as the stop of the engine does today |
| `docs/architecture/config/transaction-protocol.md` | 9. Dependency Waiting | `internal/component/config/transaction` | "Dependency TIERS still decide the order" | departs | The order decides the applies too. A plugin can still wait for an event of another one |
| `docs/architecture/config/transaction-protocol.md` | Decomposition ownership | `internal/component/config/transaction` | "ordered by participant name" | departs | Ordered by the graph, then by name |
| `docs/architecture/config/apply-ordering.md` | The decisions | `internal/component/config/transaction` | "Two coarse nodes are ordered against each other by participant name." | departs | The page's reason is that nothing ordered them. The dependency of `copp` on the firewall does |
| `docs/architecture/plugin/plugin-system.md` | Dependencies | `internal/component/plugin/server` | "drives cycle preflight, phase promotion, per-phase handshakes, and reverse-order" | agrees | The same graph, with one more use |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | The section applies keep their place |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The same |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | Routing nodes are not reordered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | No plugin declares anything new |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve." | agrees | The running services get back what they served |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "the code should only import subsystem/plugin which are used" | agrees | The transaction package is given the order, and drops its use of the registry |
| `standards/rfc/short/rfc5036.md` | Compliance Checklist | `internal/plugins/ldp` | "[RFC5036-3.5.2-1] [MUST] A value of 0 means use the default, which is 15 seconds for Link Hellos and 45 seconds for Targeted Hellos. (§3.5.2)" | agrees | Hellos keep their content and their timers. Only the interfaces they go out on follow the config |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2027-01-01 | "A Ze that runs as root on its own store refuses a change that sets" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP" | agrees | Management applies before the section applies, as today |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by" | agrees | The stagger does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply" | agrees | The distance of BGP does not change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | The order is one for each process, and no process is added |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses" | agrees | The daemon runs in every path of this spec |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | It is about a boot, which does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | Event delivery does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | No grant changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | The dependency stays |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Its process does not change |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2027-01-01 | "The traffic of a configured tunnel goes through" | agrees | What IPsec applies does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | How the firewall applies does not change, only when |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | No set changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2027-01-01 | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | What IPsec applies does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Requiring new declarations or a management-only recovery mode for policy groups, source lists or configuration ordering." | agrees | The order comes from declarations that exist |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature" | agrees | The general checks give that refusal first, as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is" | agrees | The verdict does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation," | agrees | The verifier does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes`" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | The subscriber and its list do not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's" | agrees | The reactor lock is used as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable" | agrees | How BGP reads its peers does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | An accepted commit does what it does today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | No config word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib`" | agrees | LDP gives its labels away as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only`" | agrees | No permission changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address" | agrees | No config word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose" | agrees | Session admission does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be" | agrees | No route advertisement changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving" | agrees | The hub step that does it does not change |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and later" | agrees | A pushed config takes the path of a commit, as today |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "Every `policy route` rule must declare an explicit" | agrees | No config word changes |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert" | agrees | No config word changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until" | agrees | The wait comes after the activation, as today |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval. A" | agrees | The refresh does not change |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "we should treat process creating routes like" | agrees | The End-of-RIB marker does not change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time" | agrees | No route path changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to an IPv6 address" | agrees | No route path changes |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN" | agrees | No message changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes" | agrees | No message changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit compile" | agrees | No address family changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "`fib-kernel` `AF_MPLS` and `fib-vpp` (IP + MPLS)" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2027-01-01 | "Drift is checked periodically, and by hand once" | agrees | The drift check does not change |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`:" | agrees | No build tag changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on" | agrees | No build tag changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved" | agrees | What a restore reads does not change |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the" | agrees | The firewall switches its rules in the cutover of the restore, as today |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside" | agrees | The marker does not change |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering" | agrees | No login changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-31 | "Nothing goes to a TACACS+ server for a command" | agrees | No login changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "An object that exists has every metric of its" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "Every metric of Ze's own has one form:" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The Netdata-compatible metrics keep the names" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The first row above is narrowed for a feature" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The name from the configuration says which BGP peer" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "A label holds only values that Ze or its configuration lists." | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "beside a total, because Prometheus works it out" | agrees | No metric changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address" | agrees | No address group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address" | agrees | No address group changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`)" | agrees | The bridge does not change |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf`" | agrees | No name lookup changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from" | agrees | No name lookup changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard" | agrees | No name lookup changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands" | agrees | No command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state" | agrees | No config word changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "key that declares a value check completes" | agrees | No command changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "modifies an existing config line (such as" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the destinations" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants:" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No login and no listener of the API changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller" | agrees | No login and no listener of the API changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit" | agrees | No message to a peer changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once" | agrees | The graph and its compile do not change |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits" | agrees | The session gives the same candidate to the same reload |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | The gate comes before the first apply, as today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission," | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first:" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service" | agrees | Who checks a list does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers" | agrees | The firewall still enforces the list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone in any" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group`" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "root against data-plane pruning at startup" | agrees | It is about a boot, which does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts HTTP and HTTPS" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`, `url`," | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "2-tuples stay separate from unary" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS in firewall" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server. It contacts no outside" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "stands with the earlier-configuration start path: startup never cuts" | agrees | It is about a boot, which does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the session editor keeps" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers: a change is" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant," | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again shows" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "clears a shared draft that Ze cannot read" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that Ze stopped" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2027-01-01 | "exchanges heartbeats over the SSH connection of the session" | agrees | Its rollback is a reload to the earlier config, which gets the order of that config |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a config name the" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and" | agrees | No config word changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route" | agrees | It is about a boot, which does not change |

## Design

### One order

The server puts the participants of a transaction in the order below and gives that list to the coordinator. The applies and their undo use it. The restarts use a second list, which the server makes with the same function for the config from before the commit:

| What | How |
|---|---|
| The applies of whole sections | In the order of the list. Routing protocols do not follow it: they apply after all of these, by distance, as today |
| `config-rollback` | Backwards through the whole list, routing protocols included. For sections that is the reverse of the apply. A routing protocol goes back at its place in the list, which its distance does not change |
| The restart of a plugin whose undo failed | In the order of the second list, after the last plugin has answered. So a plugin restarts on one that already runs again |

Operations keep their own undo, which runs before all of this, as today.

The list:

1. Each plugin that keeps a root in the config the transaction goes to, after every plugin that its registration names in `Dependencies`, `OptionalDependencies` or `StartAfter`. Inside one tier, by name.
2. Then each plugin whose roots are all absent from that config, in the reverse of that order.

Rule 2 is for a removal. When a commit removes `vpp` and the `firewall` that is on it, the firewall has to take its rules out while VPP still runs. The order by name gives this by luck today. A plugin of rule 2 comes before another one only when that one leaves too, so the two rules cannot contradict each other.

The restarts cannot use this list, because of rule 2. A commit that removes `vpp` and the `firewall`, and then fails, would restart the firewall before the VPP that it needs. The config from before the commit keeps both, so in the second list each one falls under rule 1, and `vpp` comes first. A plugin that the commit started is not in that config, so it comes last. Its place matters to no other plugin, because Ze stops it when the rollback is over (`autoStopPluginNames`).

An external program has no registration in Ze. Its edges are those of its Stage 1 declaration, as they already are for the delivery of state events (`sortByReverseDependencyTier`, `internal/component/bgp/server/events.go`).

`restoreReload` goes from the new config to the old one, so the function computes the order for the old one. Nothing special is needed.

A graph with a cycle gives no order. Such a transaction is refused before its verify. A startup refuses the cycle earlier, so the case needs a Ze defect.

### LDP

One function takes LDP from the config it runs to another one. The start, the apply and the rollback call it.

| It runs | It gets | It does |
|---|---|---|
| nothing | an `lsr-id` | The start: what the start does today |
| an `lsr-id` | none, or no `ldp` block | The stop: takes out all that the start and the sessions made, as the next table says |
| an `lsr-id` | another `lsr-id` or transport address | The stop, then the start, because a running session keeps the old one |
| an `lsr-id` | the same, with other interfaces | `reconcile`, as today |

What the stop takes out, in this order:

| What the start or a session made | How it goes |
|---|---|
| Discovery, and the connects that run | Ended first, so that no new session opens |
| The answer to a FIB writer that asks for the pops again | Ended before the pops go, so that no writer gets an entry that is about to leave |
| The sessions, and the labels of the neighbors in `sysrib` | Closed and withdrawn |
| The egress pops in the kernel or VPP, one for each local prefix | Removed through the FIB writer, which answers each removal |
| The local labels and addresses that LDP gives to its neighbors | No longer given out or shown. Each label stays reserved for its prefix |
| The neighbor table and the waits after a failed connect | Emptied |

The apply keeps the config it replaced, and the prefixes and addresses it stopped giving out, until the commit ends. The rollback goes back to them. It does not read the interfaces again, so the prefixes get the pops they had, with the same labels.

A removal that the FIB writer refuses makes the apply or the rollback answer an error, unless no writer ever took the pop (`ldpFIB.refusals` has those). An undo that answers an error makes Ze restart LDP, as it does today for each plugin.

## Data Flow

### Entry Point
- Each path that reaches `reloadConfig`: a commit from any client, SIGHUP, `request reload`, the end of a confirm window, and `restoreReload`

### Transformation Path
1. `reloadConfig` collects the affected plugins, and the order function sorts them with both configs and the graph
2. The coordinator verifies, applies operations and management, then the section nodes in order, then the routing protocols by distance
3. After a failure: the operations are undone, and `config-rollback` goes from the last participant to the first. When all have answered, broken plugins restart in the order of the second list

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | `config-apply`, `config-rollback`: the same messages in another order | No |

### Changed-Wire Census

No wire changes. `SendConfigApply` and `SendConfigRollback` keep their fields, and only the order of the calls moves.

### Integration Points
- `buildTxInputsWithDeferred` (`internal/component/plugin/server/reload_tx.go`) - builds the participant list of every transaction

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The solver keeps the order in which it gets the section nodes | `appendSectionNodes` walks the sorted list, and those nodes have no edge | `TestSectionAppliesKeepTheOrderTheyAreGiven` | unvalidated |
| A-2 | Nothing else reads `tierFn` | A search of `internal/` found `collectRollbackAcks` and its tests | The package test | unvalidated |
| R-1 | A pair of plugins worked only because of its names | A reload suite turns red | The pair lacks an edge in its registration. Add the edge | open |
| R-2 | The process of a participant is gone when the undo runs | The answer names the plugin as broken, as today | Its place in the list stays, so the others keep their order | open |
| A-3 | A FIB writer that removed a pop and gets it again ends with the entry it had | The writer keys the entry by the label, and the label is the same | AC-8 in `TestLDPRollbackRestoresItsLabels` | unvalidated |
| R-4 | The writer is not connected when the pops are removed, for example a VPP that restarts | `removePop` logs the refusal and forgets the pop today | The stop returns the error. A writer that opens later asks LDP for its pops, and gets none | open |
| R-3 | A new `lsr-id` drops sessions that today stay up with the old one | The LDP suite | Wanted: today the commit is accepted and has no effect | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `reloadConfig` with two plugins, one a dependency of the other | → | the order function, the coordinator and the bridge | `TestReloadAppliesDependencyFirstAndUndoesItLast` |
| A commit that adds `lsr-id` | → | the LDP apply | `test/ldp/commit-of-lsr-id-starts-ldp.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A commit changes the sections of `vpp`, `firewall` and `copp` | They get `config-apply` in that order | Plugins with no edge between them keep the order of their names, because nothing orders them |
| AC-2 | A commit removes `vpp`, `firewall` and `copp` together | They get `config-apply` in the order `copp`, `firewall`, `vpp`, and each one can still reach the plugin it depends on | None: each of the three is removed |
| AC-3 | The apply of a plugin after `copp` fails | `config-rollback` reaches `copp`, then `firewall`. The firewall registry then holds the tables from before the commit | Tables that the commit did not touch |
| AC-4 | A commit is accepted by every plugin, and the hub then rejects it | The way back applies in the order that the earlier config asks for, and the answer says what it says today | A plugin that could not go back, which the answer names as today |
| AC-5 | A plugin runs under another process name than its registration | It has the same place in both orders | None: the name of a process is no reason for another place |
| AC-6 | `ldp` runs without `lsr-id`. A commit adds it with one interface | LDP sends Hellos on that interface after the commit, and `show ldp neighbor` lists the neighbor that answers | None: LDP was silent before |
| AC-7 | `ldp` runs on `eth0`. A commit adds `eth1`, and a later apply fails | LDP sends Hellos on `eth0` alone, and the session on `eth0` is the one from before | The session and the bindings of `eth0`, because the commit did not change them |
| AC-8 | The same, with a commit that removed `lsr-id` and failed later | LDP runs with the earlier `lsr-id` and its neighbors come back. Each local prefix has its MPLS pop again, with the label it had | New sessions in place of the ended ones, because the failed apply had ended those |
| AC-9 | `ldp` runs without `lsr-id`. A commit adds it, LDP applies and has its pops in the data plane, and a later apply fails | The MPLS entries of the data plane are the ones from before the commit. `show ldp binding` and `show ldp neighbor` answer empty lists, and LDP sends no Hello | The MPLS entries of other protocols, because the commit did not change them |
| AC-10 | `ldp` runs with its pops. An accepted commit changes `lsr-id` | The pop of the prefix of the old `lsr-id` is gone, the one of the new is there, and the prefixes of the interfaces keep their labels | Pops of those interface prefixes, because both configs have the interfaces |
| AC-11 | The apply of a plugin after `copp` fails, and the undo of `copp` and of `firewall` both answer that they are broken | `firewall` restarts first, then `copp`, and the tables of both are those from before the commit | None: both restart with the earlier config |
| AC-12 | An external program that declares a dependency on `ldp` and `ldp` are in one commit | `ldp` applies before it, and goes back after it | Programs that declare nothing keep the order of their names among the plugins that depend on nothing |
| AC-13 | A commit removes `vpp` and `firewall`, and both apply. The apply of a routing protocol then fails, and the undo of `vpp` and of `firewall` both answer that they are broken | `vpp` restarts first, then `firewall`. VPP then has the tables from before the commit | None: both restart with the earlier config |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestReloadAppliesDependencyFirstAndUndoesItLast` (`internal/component/plugin/server`) | AC-1, AC-3, AC-5 through a real reload with recording plugins | |
| `TestRemovedPluginsApplyAfterTheirDependents` (`internal/component/plugin/server`) | AC-2, and a table of mixed removals and changes | |
| `TestWayBackUsesTheOrderOfItsTarget` (`internal/component/plugin/server`) | AC-4 | |
| `TestSectionAppliesKeepTheOrderTheyAreGiven` (`internal/component/config/transaction`) | A-1 | |
| `TestBrokenPluginsRestartDependencyFirst` (`internal/component/config/transaction`) | AC-11 | |
| `TestBrokenRemovedPluginsRestartDependencyFirst` (`internal/component/plugin/server`) | AC-13, through a real reload. Red when the restarts use the order of the applies. A second case has a broken plugin that the commit started: it comes last, and is stopped | |
| `TestExternalProgramTakesItsPlaceByItsDeclaration` (`internal/component/plugin/server`) | AC-12 | |
| `TestLDPRollbackGoesBackToTheEarlierConfig` (`internal/plugins/ldp`) | AC-7, AC-8: Hellos, sessions and neighbors | |
| `TestLDPRollbackRestoresItsLabels` (`internal/plugins/ldp`) | AC-8, AC-9 and AC-10 as cases, with a FIB writer that records the entries it holds | |
| `TestLDPApplyStartsAnIdleEngine` (`internal/plugins/ldp`) | AC-6, on the real engine and not on a copy | |

The tests of `collectRollbackAcks` that replace `tierFn` state the tiers. They change to state the order, with the approval of `ze-test-judge`.

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `commit-of-lsr-id-starts-ldp` | `test/ldp/commit-of-lsr-id-starts-ldp.ci` | AC-6 | |
| `refused-commit-leaves-no-ldp-label` | `test/ldp/refused-commit-leaves-no-ldp-label.ci` | AC-9 on the kernel: its MPLS routes before the commit, while LDP has applied, and after. A test endpoint that depends on `ldp` refuses its apply | |

## Subsystems changed
- `internal/component/plugin/server` - the order of the participants, and `config-rollback` sent backwards
- `internal/component/config/transaction` - applies in the order it is given; the tiers of the rollback answers go; broken plugins restart after the last answer, in the second order it is given
- `internal/plugins/ldp` - one function for start, apply and rollback; the conformance fixture runs the real engine

### Integration Checklist
- [ ] YANG, CLI grammar, doctor check, metrics: N-A, no config word, command, dependency or state is added

### Documentation Update Checklist
- [ ] `docs/architecture/config/transaction-protocol.md`, sections 1, 2, 9, 14 and 15, and `docs/architecture/config/apply-ordering.md`, "The decisions": the sentences of the `departs` rows, in the commit that changes the order
- [ ] `docs/architecture/ldp/mpls-ldp.md`: what an apply, a stop and a rollback do, the pops and the labels included
- [ ] `./le spec citation anchors spec <path>` at the start of the phase

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | none: no capability is added | nothing known |
| User documentation (`docs/guide/`, `docs/features/`) | not searched yet: phase 3 searches `docs/guide` for `lsr-id` | nothing known |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | not searched yet: phase 3, the same search | nothing known |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: a correction | nothing known |
| Wiki, updated by the wiki sync | follows `docs/` | nothing known |

## Design presentation

### What changes

Plugins that apply whole sections apply a commit in the order of their dependencies. When it fails, they go back in the reverse order. A plugin that cannot go back restarts after the ones it depends on. Routing protocols still apply by distance. LDP goes back too, with its labels in the kernel or VPP, and it starts when a commit gives it an `lsr-id`.

### Before and after

1. A router runs this without the line `lsr-id`, and the operator adds it:

```
ldp {
	lsr-id 10.0.0.1;
	interfaces [ eth0 ];
}
```

   Before: the commit is accepted, and LDP sends nothing until a restart. After: LDP sends Hellos on `eth0`.
2. A commit adds `eth1` to LDP and fails in another plugin. Before: LDP goes on sending Hellos on `eth1`. After: it stops.
3. A commit adds `lsr-id` and fails in another plugin. With only the start added, the MPLS entries of LDP would stay in the kernel. After: they are gone, and the kernel has the entries from before the commit.
4. A commit changes the firewall backend and the control-plane protection, and a later plugin fails:

```
before   apply: copp > firewall > X fails      undo: no fixed order      broken: copp restarts, then firewall
after    apply: firewall > copp > X fails      undo: copp > firewall     broken: firewall restarts, then copp
```

### Alternatives set aside
- Resources that `firewall` produces and `copp` consumes: they repeat in a second place what `Dependencies` says.
- A stage number for each plugin: a central list that each new plugin has to fit into.
- The graph order for removals too: `vpp` would stop before the firewall on it lets go.

### Documents departed from

These sentences are the pages' own. None is a decision of Thomas.

| Page and section | Before | After |
|---|---|---|
| `docs/architecture/config/transaction-protocol.md`, 1. Design Principles | "The engine does not manage per-plugin dependency graphs at runtime." | The engine applies and undoes sections in the order of the startup graph |
| The same page, Phase 2: Apply | The engine "does not track inter-plugin dependencies during apply" | A plugin applies after the plugins that its registration names. It can still wait for an event |
| The same page, Phase 3: Rollback (conditional) | "Drains rollback acks in reverse dependency-tier order" | Sends the rollback to each participant in the reverse order of the apply |
| The same page, 1. Design Principles | "The engine drains rollback acks in reverse dependency-tier order." | It sends the rollback in that order, one plugin after the other |
| The same page, Phase 3, and 14. Failure Modes | "CodeBroken restarts happen between tiers", and "Engine restarts plugin once via 5-stage protocol between rollback tiers." | Broken plugins restart after the last undo, dependencies first |
| The same page, Rollback ordering | "Rollback acks are collected in reverse" dependency-tier order | The rollback goes out in that order |
| The same page, 9. Dependency Waiting | "Dependency TIERS still decide the order" of the rollback answers only | One order decides the applies and their undo |
| The same page, Decomposition ownership | "ordered by participant name" | By the startup graph, then by name |
| `docs/architecture/config/apply-ordering.md`, The decisions | "Two coarse nodes are ordered against each other by participant name." | By the startup graph, then by name. `firewall` applies before `copp` |

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Wiring** -- `TestReloadAppliesDependencyFirstAndUndoesItLast` and `test/ldp/commit-of-lsr-id-starts-ldp.ci`, both red
2. **Phase: order** -- the order function, the list through the coordinator and the bridge, `tierFn` deleted, the pages
3. **Phase: LDP** -- the one function, the stop with its labels, the rollback, the fixture on the real engine

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: the package tests and the lint of each directory of `## Subsystems changed`, `./le test functional reload`, `./le test functional ldp`
- [ ] Every A-N confirmed or broken
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
