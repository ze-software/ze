# Spec: refused-commit-changes-nothing-3-start-on-the-running-config

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | The first `firewall` block of a router filters traffic before the other plugins check the commit, and no warning says that it can lock the operator out. The owner ruled on 2027-01-01 that a commit that fails leaves everything as it was. |
| RFC gaps | - |
| Depends | spec-refused-commit-changes-nothing-1-apply-order.md, spec-refused-commit-changes-nothing-2-plugins-that-act-because-they-run.md |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Every statement about the code was read on 2027-01-01. Nothing was run. Phase 1 is the run that shows the defects.

## Task

Thomas ruled on 2027-01-01 (`plan/records/ruling-refused-commit-changes-nothing.md`):

> "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required"

Three readings of it here are the author's, not his words:

1. A plugin that a commit starts gets the running config first. It gets the new one through the checks and the apply, as a plugin that runs does.
2. The first commit of a feature gets the full checks. "We should check things beforehand" makes no exception for it.
3. A plugin that was down, and that a refused commit restarted, goes down again.

| Defect | Producing function | What happens |
|---|---|---|
| A started plugin applies the candidate before the checks | `startsOnRunning` (`internal/component/plugin/server/reload_started.go`) answers false for a plugin that applies whole sections, so Stage 2 gives it the candidate | `firewall`, `copp`, `firewall-wireguard`, `traffic`, `routing-table`, `ike` and the DHCP, TFTP and image servers act on a commit that can still be refused |
| Its start hides the refusal that the operator has to read | `configureAtStart` (`internal/component/firewall/engine.go`) answers an error for a rule the kernel does not take | A new network instance starts the firewall. Without the capability to write rules, the operator reads that error and not the one of the interface check |
| The first `firewall` block gives no lockout warning | `firewallRiskWarnings` (`internal/component/firewall/verify_risk.go`) compares with the running tables, and the start has made the candidate the running one | A remote operator can lock himself out with no warning |
| A stop of a firewall that applied nothing writes to the kernel | `flushOnStop` applies an empty set, and the apply loads the default backend when old tables can be there | A refused commit can remove tables that were there, on a router that forwards with VPP too |
| `ike` replaces the certificates of the daemon | `parseIPsecSections` (`internal/component/ike/engine/config.go`) calls `pki.Load` at Stage 2 | With the running config, that would put the old certificates in place of the new ones |
| A plugin that was down stays up after a refusal | `restoreHeldDown` (`internal/component/plugin/server/startup_optional.go`) skips each plugin that `restartDownPluginsForReload` started, because its record says `started` false | The commit failed and the router does not run what it ran |
| A commit that is rejected late does not go back | `restoreReload` (`internal/component/plugin/server/reload_compensation.go`) first calls `restoreOriginalJournals`. Its `runRecoverySchedule` starts each plugin that the rejected commit had stopped, and gives it the earlier config (`startAutoLoaded`) | One commit removes `control-plane-protection` and moves the firewall to VPP. Every plugin accepts it, and then the hub rejects it. `copp` applies its rules at its start, while the firewall is still on VPP, which refuses them. `restoreReload` returns there, before the transaction that moves the firewall back. The router stays on VPP with no control-plane protection |

`test/plugin/ni-vpp-refused.ci` shows the second defect, as read in the code. It waits for the refusal that `refuseInstanceBackend` gives. Its text stays as it is, and it goes green.

Goal: a commit that is refused has started plugins, and no started plugin has changed anything. A commit that is rejected after every plugin accepted it goes back whole.

## Required Reading

- [ ] `docs/architecture/config/apply-ordering.md` - "Phases 2 and 5, for BGP": which config a started plugin gets
  → Decision: a plugin with operations already starts on the running config, and its start makes nothing. This spec makes that the rule.
  → Constraint: a plugin that waits for `routing-activate` gets the candidate, because the activation carries no config.
- [ ] `docs/architecture/config/transaction-protocol.md` - sections 2, 5 and 13
  → Constraint: a boot, a restart after a crash and the restart of a broken plugin have no transaction after the start. They give the one config that they have.
  → Constraint: the way back of a commit that is rejected late has one. `restoreReload` starts the plugins that the commit had stopped, and then runs a transaction from the rejected config to the earlier one. So "a recovery" under "Behavior to preserve" means the restart of a broken plugin, and not this.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - Rules 1, 2a and 3
  → Constraint: the backend loads on demand, and a stop removes the tables of every owner only when the daemon stops.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - start and reload
  → Constraint: a reload refuses a peer that cannot bind, to protect running tunnels. A boot lets it wait for the address.
- [ ] `plan/post-release/features/spec-ipsec-refused-commit-restores-the-spd.md` - `ready`
  → Decision: it owns what an IKE that already runs leaves behind after a refused apply. This spec does not repeat it.

## Current Behavior

**Source files read:**
- [ ] `internal/component/plugin/server/reload_started.go` - `startsOnRunning`, `configureOnRunning`
- [ ] `internal/component/plugin/server/reload_dataplane_writer.go` - `partitionReloadAutoLoad`
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig`, `restartDownPluginsForReload`
- [ ] `internal/component/plugin/server/startup_optional.go` - `holdDownOnReject`, `restoreHeldDown`
- [ ] `internal/component/plugin/server/reload_started_test.go` - `TestWhichStartedPluginRunsTheOldConfigFirst` states the rule of today
- [ ] `internal/component/firewall/engine.go` - `configureAtStart`, the verify, the apply, `flushOnStop`
- [ ] `internal/component/firewall/verify_risk.go` - `firewallRiskWarnings`
- [ ] `internal/component/ike/engine/register.go` - `ensureInitialized`, `OnConfigure`
- [ ] `internal/component/ike/engine/config.go` - `parseIPsecSections`
- [ ] `internal/component/ike/engine/apply.go` - `applyConfigLocked`
- [ ] `internal/plugins/dhcpserver/config_tx.go` - `configureAtBoot`, `install`

**Behavior to preserve:**
- A boot, a restart after a crash and a recovery
- The state after an accepted commit
- A reload of a running IKE with a peer that cannot bind is refused

**Behavior to change:**
- What Stage 2 gives a plugin that a reload starts, and what that plugin does with it
- What the stop of a restarted plugin does

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| A start on the running config | `internal/component/plugin/server/reload_started.go` `startsOnRunning` | For plugins with planned operations | Extends: for each plugin that is not held until later |
| The second reason of a late start | `internal/component/plugin/server/reload_dataplane_writer.go` `partitionReloadAutoLoad` | Starts a plugin after the applies when a dependency has to apply an added root first | Replaced: deleted. The apply order of spec 1 gives that order. A plugin that starts late is not checked |
| Undo of an apply | `OnConfigRollback` of each plugin, in the order of spec 1 | Takes back an apply that was accepted | Reused: the first config of a plugin gets the same undo |
| Warnings of the verify | `OnConfigVerifyWithContext`; the risk gate of the commit | Asks the operator to confirm | Reused: the first `firewall` block now reaches it |
| Plugins held down | `internal/component/plugin/server/startup_optional.go` `holdDownOnReject` | Puts a plugin down again, when the reload started it for the candidate | Extends: also one that the reload restarted |
| Reasons of a `bye` | spec 2 of this set | `removed`, `undone` | Extends: `down` |
| Reload conformance | `internal/component/plugin/all/reload_conformance_test.go` | Runs each registration through apply, rollback and restart | Extends: a start without the root, then two checks |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-01 | "A commit or a reload that fails leaves everything as it was" | agrees | No started plugin acts on a config that can still be refused |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | `internal/component/plugin/server` | "other plugin starts on the candidate:" | departs | Only a plugin that waits for its activation, or that starts after the transaction, gets the candidate |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | `internal/component/plugin/server` | "Applies whole sections, or only restores filters" | departs | It starts on the running config |
| `docs/architecture/config/apply-ordering.md` | A lost VRF device | `internal/component/iface` | "The order also holds for an engine that the commit starts." | departs | The order holds. The reason given there is only true for a plugin that waits for its activation |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin/server` | "the new config at Stage 2" | departs | The running config, except for the two kinds above |
| `docs/architecture/config/transaction-protocol.md` | 5. Plugin Load/Unload During Reload | `internal/component/plugin/server` | "A plugin that applies whole sections started on the candidate" | departs | It started on the running config, so its apply has an undo |
| `docs/architecture/config/transaction-protocol.md` | 13. Recovery | `internal/component/plugin/server` | "enabled runtime receives the complete candidate" | departs | It receives it through the verify and the apply |
| `docs/architecture/config/transaction-protocol.md` | 5. Plugin Load/Unload During Reload | `internal/component/plugin/server` | "Plugin must be running to participate in verify" | agrees | It still starts before the transaction |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 3: teardown belongs to the firewall engine, gated by config | `internal/component/firewall` | "What narrows the flush is why the engine stops, never" | departs | One thing more narrows it: an engine that applied nothing withdraws nothing |
| `docs/architecture/pki/pki-store.md` | Consequences worth knowing | `internal/component/pki` | "The IKE engine calls `Load` after the config parse." | departs | The hub alone loads the store. IKE reads it |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve." | agrees | A started plugin no longer serves the refused config |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | A started plugin applies at the same place as a running one |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC4301-5-1] [MUST] If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded (§5)" | agrees | It holds from the apply of the first `vpn ipsec` block. Before that the router has no IPsec config, as before the commit |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | The activation order does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | A started plugin applies after interfaces and management |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2027-01-01 | "A Ze that runs as root on its own store refuses a change that sets" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP" | agrees | Management applies before the section applies, as today |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by" | agrees | The stagger does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply" | agrees | The distance of BGP does not change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | No process is added |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses" | agrees | The daemon runs in every path of this spec |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "the code should only import subsystem/plugin which are used" | agrees | The engine names no plugin and imports none for this |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | It is about a boot, which does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | Event delivery does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | No grant changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | The dependency stays |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Its process does not change |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2027-01-01 | "The traffic of a configured tunnel goes through" | agrees | An idle IKE has no configured tunnel. One that goes down again leaves its entries, so its traffic is not sent in clear |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | An idle start applies no table, so a refused commit touches no learned entry |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | No set changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | No plugin declares anything new, and a plugin that fails in a reload refuses it as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2027-01-01 | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | A refused first `vpn ipsec` commit has no tunnel in the config that runs |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable" | agrees | Such a peer is reported at the activation, as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | An accepted commit still restarts the plugins that are down, and they stay up |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | No config word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib`" | agrees | The route path does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only`" | agrees | No permission changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address" | agrees | No config word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose" | agrees | Session admission does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be" | agrees | No route advertisement changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving" | agrees | The hub step that does it does not change |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and later" | agrees | A pushed config takes the path of a commit, as today |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "Every `policy route` rule must declare an explicit" | agrees | Only the reading of the `bye` reason changes |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert" | agrees | Only the reading of the `bye` reason changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until" | agrees | The wait comes after the activation, as today |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval. A" | agrees | The refresh does not change |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "we should treat process creating routes like" | agrees | The End-of-RIB marker does not change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time" | agrees | No route path changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to an IPv6 address" | agrees | No route path changes |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN" | agrees | No message changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes" | agrees | No message changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit compile" | agrees | No address family changes |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "When a primary link fails, fib-kernel itself" | agrees | Only the stop of a writer that goes down again changes |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "Fast-reroute metrics are split by layer: OSPF" | agrees | No metric changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "`fib-kernel` `AF_MPLS` and `fib-vpp` (IP + MPLS)" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2027-01-01 | "Drift is checked periodically, and by hand once" | agrees | The drift check does not change |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`:" | agrees | No build tag changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on" | agrees | No build tag changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved" | agrees | A restore keeps its own startup section, whatever config Stage 2 has |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the" | agrees | The firewall switches its rules in the cutover of the restore, as today |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside" | agrees | The marker does not change |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering" | agrees | No login changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-31 | "Nothing goes to a TACACS+ server for a command" | agrees | No login changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "An object that exists has every metric of its" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "Every metric of Ze's own has one form:" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The Netdata-compatible metrics keep the names" | agrees | No metric changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address" | agrees | No address group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address" | agrees | No address group changes |
| `docs/architecture/container/runtime.md` | Design decisions | decision of 2026-12-29 | "Container workloads ship in the first release" | agrees | The release scope does not change |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in" | agrees | No interop suite changes |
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
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-31 | "An install of Ze that is not a package lives" | agrees | No install path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version," | agrees | No install path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes" | agrees | No install path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version" | agrees | No install path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI" | agrees | No command changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh. The Linux tarball holds" | agrees | No install path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run. It runs as" | agrees | A Ze without the capability to write rules now gives the refusal of the commit, and not that of its start (AC-5) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone:" | agrees | No install path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated ze.service" | agrees | No install path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-30 | "VPP is supported in the first release alongside" | agrees | AC-6 is release work for that reason |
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
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "has exactly two forms. (1) Inside the single" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted." | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "systemd configuration: Ze cannot be sure that" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal:" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "and used while it works; any VPP that is not Ze's own on" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "Ze's own VPP build is always shipped with Ze:" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26," | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "test images included, by one path and with no setting that leaves it out. In Thomas's words" | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships" | agrees | The decision of 2026-12-30 replaced it, and this spec covers VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only in a way that it controls:" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions." | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "program carries Ze's VPP and the hashes of its files" | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM and every other package carry" | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles," | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "After a withdrawal for repeated crashes, the" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "Ze detects how to start VPP, and no configuration" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "When a new Ze finds the VPP that an older Ze" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "Every appliance image carries Ze's VPP unless" | agrees | No build changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | The gate now sees the first `firewall` block (AC-4) |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers" | agrees | The firewall still enforces the list, now from the apply of an accepted commit |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the" | agrees | The refusal of a peer with no `local-address` comes at a check. AC-8 is about a written `auto` |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2027-01-01 | "exchanges heartbeats over the SSH connection of the session" | agrees | Its rollback is a reload to the earlier config, and a plugin that it starts is checked too |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a config name the" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and" | agrees | No config word changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route" | agrees | It is about a boot, which does not change |

## Design

### What a started plugin gets

| Plugin | Stage 2 in a reload | The candidate |
|---|---|---|
| Waits for `routing-activate` | The candidate. It acts at the activation alone (spec 2) | Stage 2 |
| Starts after the transaction: FIB writers, the replacement of a process with the same name | The candidate | Stage 2, after the checks |
| Every other one | The running config, in which its root is absent | Verify, then apply |

At Stage 2 with no config of its own, a plugin does nothing outside its process. Its first apply does what its start did, and its rollback takes that back. The stop then finds nothing to release.

A plugin that a third party wrote gets the same. A reload cannot add one (`RefuseChangedDeclarations`), but it restarts one that was down. Ze cannot see what such a plugin does at Stage 2, so the protocol pages state it as a rule for its author.

### The three plugins that change most

| Plugin | At Stage 2 without its root | At its first apply | At its stop |
|---|---|---|---|
| `firewall` | No backend, no table: `configureAtStart` already has that branch | Loads the backend, applies, and can be undone | If it applied nothing in this run: no write, and no backend is loaded |
| `ike` | Returns before it loads the dataplane or writes an entry. It no longer loads certificates: the hub does, at the boot and in each reload | Loads the dataplane and applies | As today |
| DHCP, TFTP and image servers | No socket | Binds each interface, or refuses the commit. Today the first commit logs an interface that it cannot bind, as a boot does | As today |

**An IKE peer without an address.** A reload refuses a peer whose interface has no address, because the peers that run would stop. At the first commit no peer runs. So that commit is accepted, the peer waits, and Ze raises the warning `doctor-ipsec-interface-address`, as at a boot. This is no exception to the full checks. The check ran, and a peer that waits for a DHCP address is a correct state. The test is whether a peer runs, not whether IKE was just started. Every other refusal of a reload also holds for the first commit.

**The lockout warning.** The firewall compares the candidate with what runs, and now that is nothing. So the first block gives the warning `firewall-mgmt-rule-change`, which a change of a running block gives today.

### A plugin that was down

A reload restarts each plugin that is down before the checks, with the running config. When the commit is refused, all of them go down again, also when the restart of a later one is the reason of the refusal.

The stop says `down` in its `bye`. Such a plugin leaves everything outside its process, as a crash does: tables, routes and policy entries stay. Two things are left that a crash did not have. An object of the running config that somebody deleted since the crash is back. A session that the plugin opened ends.

### Diagram

```
before   start firewall(candidate): rules in the kernel > checks: interface refuses > stop: flush
after    start firewall(running): nothing > checks: firewall warns, interface refuses > stop: nothing
                                          > all accept > apply: rules in the kernel > a later failure > undo
```

## Data Flow

### Entry Point
- Each path that reaches `reloadConfig`, when the candidate needs a plugin that does not run, or when a plugin is down

### Transformation Path
1. Restart of the plugins that are down, then start of the new ones, all on the running config
2. Verify of every plugin, the started ones included, and the risk gate
3. Apply in the order of spec 1
4. After a refusal: rollback, stop of the started ones, and `down` for the restarted ones

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | `configure` with the running sections; `bye` with the reason `down` | No |

### Changed-Wire Census

**Search evidence:** searched `OnBye(` and `"removed"` in the Go files of `internal/`. Positive control: `policyroute` and `flowspec-firewall` compare with `removed`. Spec 2 changes those readers first, so an unknown reason already means that the daemon goes on. The fields of `configure` do not change, only which of the two configs they hold, so that message has no row.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `bye` reason | writer | `internal/component/plugin/server/startup_optional.go` `restoreHeldDown` | stops the process with no `bye` today | Changes: sends `down` |
| `bye` reason | reader | `internal/component/firewall/engine.go` `runEngine` | no `bye` is a daemon stop, which flushes every owner's tables | Changes: `down` removes nothing and leaves the backend loaded |
| `bye` reason | reader | `internal/plugins/policyroute/register.go`, `internal/plugins/flowspec-firewall/engine.go` | withdraw their tables for `removed` | Changes: `down` withdraws nothing |
| `bye` reason | reader | `internal/component/ike/engine/register.go`, `internal/plugins/fib` | no handler in `ike`; spec 2 adds one to the writers | Changes: `down` leaves entries and routes |
| `bye` reason | reader | a plugin of a third party | the protocol page calls it optional | Preserved, and the page lists the word |

### Integration Points
- `startsOnRunning` - one place decides which config a start gets
- `internal/component/plugin/all` - a new plugin meets the rule without a list to add it to

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | `test/plugin/ni-vpp-refused.ci` is red because the start of the firewall fails without the capability to write rules | Read in the code. The CI log was not read | Phase 1 runs it and reads the error | unvalidated |
| A-2 | Each plugin accepts a Stage 2 without its root | A plugin with operations has to today. The others were not all read | `TestEveryParticipantStartsWithoutItsRoot` | unvalidated |
| A-3 | The apply of each plugin does all that its start does | LDP did not, and spec 1 corrects it | `TestEveryParticipantIsCheckedTwice` ends with an apply, and compares with a start on the same config | unvalidated |
| A-4 | No plugin needs the candidate of another one before the verify | `network-instance` sets a registry of the whole process at Stage 2. A router that has one instance and gets a second one has the old registry during the checks today | The network-instance suites | unvalidated |
| R-1 | The verify of a started plugin refuses what its start took | A reload suite turns red | Wanted for a fault. A state that is correct and waits is accepted, as for `ike` | open |
| R-2 | The first commit of a feature takes longer, because the apply has a deadline and the start had another one | The `ApplyBudget` of each plugin | The plugin states what its first apply needs | open |
| R-3 | A plugin that only a third party knows acts at Stage 2 | None that Ze can see | Stated in the protocol pages | open |
| R-4 | A restarted plugin that goes down again leaves an object that it changed at its restart | AC-9 compares rules and routes | It applied the running config, so the object is the one that config describes | open |
| R-5 | Open point: when the way back of a commit that is rejected late starts a plugin that applies whole sections. Cure 1: it starts on the rejected config, in which its block is absent, so it does nothing. The transaction of the way back then gives it the earlier config. Cure 2: it starts after that transaction, on the earlier config | Cure 1: the plugin is checked, applies in the order of spec 1, and has an undo. It has to become a participant of that transaction, which today holds only the plugins that the rejected commit reached (`undo.affected`). Cure 2: no participant is added. But nothing checks the plugin or undoes it, and a plugin that needs it goes back before it is there | The design chooses one before phase 2, and phase 2 builds it. A plugin that applies by operations keeps its place of today (`planRecoverySchedule`). AC-15 holds for both cures | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| SIGHUP with a first `network instance` | → | the start on the running config, then the verify of `interface` | `test/plugin/ni-vpp-refused.ci`, unchanged |
| A commit with a first `firewall` block that another plugin refuses | → | the firewall engine | `test/firewall/refused-first-commit-leaves-no-table.ci` |
| A commit that the hub rejects after every plugin accepted it, with a plugin that acts at Stage 2, as `copp` does | → | `restoreReload` | `TestRejectedCommitBringsAStoppedSectionPluginBack` (`internal/component/plugin/server`), for AC-15. The plugin stands on another one that refuses its rules until that one has gone back. Red today: the start is refused, and no transaction follows |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-15 | One commit removes `control-plane-protection`, and moves the interfaces and the firewall from the kernel to VPP. Every plugin accepts it, and then the hub rejects it | The firewall is on the kernel again, with the tables of the operator and of `copp` from before the commit. VPP has none of them. The answer names the rejection, and no return that is not complete | None: the router runs the earlier config |
| AC-1 | A router runs no firewall. A commit adds a `firewall` block, and a running plugin refuses it | `nft monitor` sees no change of a `ze_` table during the commit, and `nft list ruleset` gives the same text before and after | Tables of other programs, and the tables of `copp` when it runs |
| AC-2 | The same commit, accepted | The rules are in the kernel when the commit answers | None |
| AC-3 | The same commit. The firewall applies, and a later plugin fails | No table of this commit is left, and the backend that it loaded is closed | The same as AC-1 |
| AC-4 | A remote operator commits a first `firewall` block whose input chain drops his address | The commit asks for a confirmation with `firewall-mgmt-rule-change`, as a change of a running block does | None: nothing is applied before he confirms |
| AC-5 | `test/plugin/ni-vpp-refused.ci`, on a host without the capability to write rules | The operator reads that the commit also changes the interface backend | None: the test does not change |
| AC-6 | A router has old `ze_` tables of an earlier run and forwards with VPP. A commit that starts the firewall is refused | The tables are still there, and the kernel backend was not loaded | The old tables, because this commit did not make them |
| AC-7 | A commit adds `vpn ipsec` and is refused by another plugin | `ip xfrm policy` and the certificates of the daemon are what they were | Entries of other programs |
| AC-8 | A first `vpn ipsec` with a peer that takes its address from an interface that has none yet | The commit is accepted, Ze warns with `doctor-ipsec-interface-address`, and the peer starts when the address comes | The waiting peer, because that is its correct state |
| AC-9 | `firewall` and `fib-kernel` are down after a crash and their rules and routes are in the kernel. A commit is refused | Both are down again, `ze doctor` names them as before, and rules and routes are the same, those of `copp` included | None: the crash left them and the commit failed |
| AC-10 | Two plugins are down. A commit restarts the first one, and the second one does not start | Both are down after the refusal | The same as AC-9 |
| AC-11 | A commit adds a DHCP server on an interface that cannot be bound | The commit is refused with the name of the interface, and no socket is open | None: today it is accepted and logged |
| AC-12 | Each plugin with a config root starts in a reload without its root | It opens no socket, writes no kernel, VPP or daemon-wide state, and answers a verify twice, the second time with the candidate | The plugins that wait for their activation: they get the candidate and hold still |
| AC-13 | A router boots with each of these blocks | The result is the one of today | None: a boot does not change |
| AC-14 | Each plugin with a config root crashes, a refused commit restarts it, and it goes down again. `traffic`, `routing-table` and `ike` have no handler for a `bye` today and release what they hold when they stop | What it left outside its process at the crash is the same after the refusal | Sessions that the restart opened are ended, because their process is gone |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEveryParticipantGoesDownAsItCrashed` (`internal/component/plugin/all`) | AC-14, over the registry, so it finds each plugin that the census below does not list for `down` | |
| `TestReloadRefusedNeverReachesTheKernelOfAStartedSectionPlugin` (`internal/component/plugin/server`) | AC-1, AC-3, with the recording kernel of `reload_started_test.go` | |
| `TestWhichStartedPluginRunsTheOldConfigFirst` (`internal/component/plugin/server`) | The rule. Two of its rows change, with the approval of `ze-test-judge` | |
| `TestRefusedReloadPutsRestartedPluginsDownAgain` (`internal/component/plugin/server`) | AC-10, and the `bye` of AC-9 | |
| `TestIdleFirewallStopWritesNothing` (`internal/component/firewall`) | AC-6 | |
| `TestFirewallDownLeavesEveryTable` (`internal/component/firewall`) | AC-9 | |
| `TestFirstFirewallBlockWarnsOfALockout` (`internal/component/firewall`) | AC-4 | |
| `TestIKEIdleStartTouchesNoStoreAndNoPolicy` (`internal/component/ike/engine`) | AC-7 | |
| `TestFirstIPsecCommitWaitsForAnAddress` (`internal/component/ike/engine`) | AC-8 | |
| `TestEveryParticipantStartsWithoutItsRoot` (`internal/component/plugin/all`) | AC-12 | |
| `TestEveryParticipantIsCheckedTwice` (`internal/component/plugin/all`) | AC-12, A-3 | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `refused-first-commit-leaves-no-table` | `test/firewall/refused-first-commit-leaves-no-table.ci` | AC-1, AC-2 | |
| `ni-vpp-refused` | `test/plugin/ni-vpp-refused.ci` | AC-5 | |
| `first-dhcp-server-on-a-missing-interface-refused` | `test/reload/first-dhcp-server-on-a-missing-interface-refused.ci` | AC-11 | |

## Subsystems changed
- `internal/component/plugin/server` - which config a start gets, the late start that goes, and the plugins that go down again
- `internal/component/plugin/all` - the two conformance tests
- `internal/component/firewall` - an idle stop, and the reason `down`
- `internal/component/ike/engine` - Stage 2 without a `vpn` root, no certificate load, the wait of a first peer, and the reason `down`
- `internal/plugins/policyroute` - the reason `down`
- `internal/plugins/flowspec-firewall` - the same
- `internal/plugins/fib` - the same

A plugin that the conformance tests turn red is added here in the phase that corrects it.

### Integration Checklist
- [ ] YANG, CLI grammar, metrics: N-A, no config word, command or state is added
- [ ] Doctor: N-A, the two codes exist

### Documentation Update Checklist
- [ ] `docs/architecture/config/apply-ordering.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/api/process-protocol.md`: the sentences of the `departs` rows
- [ ] `docs/plugin-development/protocol.md`, Stage 1 and Stage 2: what a plugin gets, and that it MUST act on nothing there when its root is absent
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Rule 3: the two new stops
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` and `docs/architecture/pki/pki-store.md`: the engine loads no certificates, and the first commit waits
- [ ] `./le spec citation anchors spec <path>` at the start of each phase

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | none: no capability is added | nothing known |
| User documentation (`docs/guide/`, `docs/features/`) | not searched yet: the last phase searches `docs/guide` for `commit confirmed` and for the first commit of `firewall`, `vpn` and `dhcp-server` | `docs/guide/config-reload.md` can say that a restarted plugin stays up |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | not searched yet: the same search | nothing known |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: a correction | nothing known |
| Wiki, updated by the wiki sync | follows `docs/` | nothing known |

## Design presentation

### What changes

A plugin that a commit starts first runs the config the router has, in which it has nothing to do. It then checks and applies the new config like every other plugin. So nothing is filtered, bound or encrypted before all have agreed, and a failure after that is undone.

### Before and after

A router with no firewall gets this from a remote operator, in one commit with a mistake in another block:

```
firewall {
	table filter {
		family inet;
		chain input {
			type filter;
			hook input;
			priority 0;
			policy drop;
		}
	}
}
```

| | Before | After |
|---|---|---|
| During the checks | The router drops his packets | Nothing is filtered |
| The refusal | He gets it if his session is still there | He gets it |
| The same block without the mistake | Accepted with no warning | Ze asks him to use `commit confirmed 120` or `commit now force` |

### Alternatives set aside
- Each plugin keeps its start, and its stop puts everything back: a second undo in each plugin, and the operator is filtered during the checks.
- Every new plugin starts after the transaction: no plugin would check its own first config against what runs.
- A flag for each plugin that is ready for the rule: a forgotten flag is a silent defect, and the conformance tests find the plugin today.
- A restarted plugin stays up after a refusal: the router would not be as it was.

### Documents departed from

These sentences are the pages' own. None is a decision of Thomas.

| Page and section | Before | After |
|---|---|---|
| `docs/architecture/config/apply-ordering.md`, Phases 2 and 5, for BGP | "Every other plugin starts on the candidate", and the row "Applies whole sections, or only restores filters", whose config is the candidate | Every plugin starts on the running config. A plugin that waits for its activation, or that starts after the transaction, starts on the candidate |
| The same page, A lost VRF device | "Its startup gives it the config before the interface operations, and it opens no socket there" | An engine that waits for its activation gets the config before the interface operations. Any other one gets it in its apply, after them |
| `docs/architecture/api/process-protocol.md`, 5-Stage Startup Protocol | "Any other plugin gets the new config at Stage 2" | A plugin that waits for its activation gets the new config at Stage 2. Any other one gets the config from before the reload |
| `docs/architecture/config/transaction-protocol.md`, 5. Plugin Load/Unload During Reload | "A plugin that applies whole sections started on the candidate, and releases what it holds when it stops." | It started on the running config. Its rollback takes back what its apply made |
| The same page, 13. Recovery | "A newly enabled runtime receives the complete candidate" | It receives the running config, then the candidate through the verify and the apply |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Rule 3 | "What narrows the flush is why the engine stops, never what the config holds" | Why the engine stops narrows the flush. An engine that applied no table removes none |
| `docs/architecture/pki/pki-store.md`, Consequences worth knowing | "The IKE engine calls `Load` after the config parse." | The hub loads the store, at the boot and in each reload. The IKE engine only reads it |

### Choices for Thomas
none

## Known Limitations

- `commit verify` starts no plugin, so a plugin that does not run is checked only by its in-process verifier. It applies nothing, so the ruling does not cover it. It needs a spec of its own.
- What an IKE that already runs leaves after a refused apply belongs to `plan/post-release/features/spec-ipsec-refused-commit-restores-the-spd.md`.
- A plugin of a third party that acts at Stage 2 acts before the checks.

## Implementation Steps

1. **Phase: Wiring** -- `TestReloadRefusedNeverReachesTheKernelOfAStartedSectionPlugin` and `test/firewall/refused-first-commit-leaves-no-table.ci`, red. Then `test/plugin/ni-vpp-refused.ci`, and its error is compared with A-1
2. **Phase: the rule** -- the conformance tests, then `startsOnRunning` and the late start that goes, and each plugin the tests name
3. **Phase: firewall** -- the idle stop and the warning
4. **Phase: ike** -- the idle start, the certificates, the wait
5. **Phase: down again** -- the restarted plugins, and the reason `down` with its readers
6. **Phase: pages** -- the searches of `### Public Pages`

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: the package tests and the lint of each directory of `## Subsystems changed`, `./le test functional reload`, `./le test functional firewall`, and `./le test qemu ci test test/plugin/ni-vpp-refused.ci`
- [ ] Every A-N confirmed or broken
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
