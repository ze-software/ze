# Spec: refused-commit-changes-nothing-4-pki-and-bus-before-the-checks

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | While Ze checks a commit, an IKE peer can authenticate with the certificates of that commit, and a BGP session can take its sending rules, also when the commit is then refused. The owner ruled on 2027-01-01 that a commit that fails leaves everything as it was. |
| RFC gaps | - |
| Depends | spec-refused-commit-changes-nothing-3-start-on-the-running-config.md |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Every statement about the code was read on 2027-01-01. Nothing was run. Phase 1 is the run that shows the defects.

## Task

Thomas ruled on 2027-01-01 (`plan/records/ruling-refused-commit-changes-nothing.md`):

> "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required"

The author's reading for this spec, not his words: a check reads the new config without making it the one that the router uses. An effect that lasts only during the checks is an effect too, because a session that starts then keeps what it read.

Two parts of the config are in use before the first check, and for longer than they should be after a failure:

| Part | Producing function | Who reads it live | What goes wrong |
|---|---|---|---|
| Certificates and CAs (`pki`) | The reload in `cmd/ze/hub/main_reload.go` calls `zepki.Load` before `ReloadConfigWithSelection` | `computeX509Auth` in `internal/component/ike/engine/auth.go` and the CA lookups of IKE, and the TLS client of a managed device (`internal/component/managed/tls.go`) | An IKE peer that authenticates during the checks gets the new certificate. With a removed CA its authentication fails |
| The same, after a failed apply | The transaction takes the plugins back first (`rollbackApplied` in `executor.go`, `rollBackWithManagementUndo` in `orchestrator.go`, both in `internal/component/config/transaction`). The hub puts the old store back later | The same | IKE restarts a peer in its rollback, with the certificates of the refused config |
| The same, when the reload fails after the transaction committed | `reloadConfig` calls `compensateReload` itself when a late stop, start or activation fails. The hub puts the old store back when that call has returned | The same | The same. A failure in the hub has the right order: `rollbackReload` puts the store back before `AbortReload` |
| Bus configuration (who can send to which peer) | `reloadConfig` (`internal/component/plugin/server/reload.go`) sets it around the check of the reactor, and again before the verify of the transaction. `VerifyConfig` (`internal/component/plugin/server/verify_only.go`) does both too | `ResolveDisseminationOwnerWithRIB`, from `buildDisseminationSnapshot` when a session comes up; `participant_filter_delivery.go` and `bus_op_gate.go` in `internal/component/plugin/server` | A session that comes up during the checks takes the new sending rules. `commit verify`, which applies nothing, does it too |
| The same, after a failed apply | `reloadConfig` puts it back after the transaction returns | The same, and the rollback of BGP | BGP takes its peers back with the rules of the refused config |
| The same, when the hub refuses after the transaction committed | `restoreReload` (`internal/component/plugin/server/reload_compensation.go`) undoes the BGP operations with `restoreOriginalJournals`, and calls `SetBusConfig` after that. A failure inside `reloadConfig` has the right order: it puts the bus configuration back before `compensateReload` | The same | The same |

So each of the two late failures gets one of the two parts wrong.

Goal: the checks get the candidate as an argument. The live store and the live bus configuration change once, after the last check. After a failure, wherever it comes, both are back before the first plugin goes back.

## Required Reading

- [ ] `docs/architecture/pki/pki-store.md` - "Decisions"
  → Decision: the checks read a parsed candidate and never install it. The hub does not keep this rule today.
  → Constraint: the store is one pointer that is swapped. A reader during the swap gets the old or the new store, whole.
- [ ] `docs/architecture/pki/tls-listeners.md` - certificate at start and at reload
  → Constraint: a commit that adds a certificate and names it has to be accepted, so its check reads the new certificates.
- [ ] `docs/architecture/fleet-config.md` - the managed listener at a reload
  → Constraint: its certificate is prepared before anything is applied, and a name that does not resolve refuses the commit.
- [ ] `docs/architecture/config/transaction-protocol.md` - phases, risk gate, rollback
  → Constraint: the point after all checks and before the first change exists: the pre-teardown hook. It also runs in a commit that no plugin takes part in.
- [ ] `docs/architecture/api/architecture.md` - the delivery graph
  → Constraint: the graph that is published is a snapshot. Reading the bus configuration again is what makes a session see the candidate.

## Current Behavior

**Source files read:**
- [ ] `cmd/ze/hub/main_reload.go` - the order of the reload, `restorePKI`, `restorePKIAfter`, the pre-teardown hook of the instance drain
- [ ] `cmd/ze/hub/managed_server.go` - `prepareManagedReload`, and the resolver that reads the live store
- [ ] `internal/component/managed/hub/managed_apply.go` - `prepareManagedListeners`
- [ ] `internal/component/managed/hub/managed_serve.go` - `managedCertificate` keeps the pair that it resolved
- [ ] `internal/component/pki/tls.go` - `ServerTLSMaterial` and `ServerTLSMaterialFrom`, which reads a given config
- [ ] `internal/component/ike/engine/auth.go` - `computeX509Auth`
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig`
- [ ] `internal/component/plugin/server/verify_only.go` - `VerifyConfig`
- [ ] `internal/component/plugin/server/delivery_graph.go` - `SetBusConfig`, `BusConfig`, `PreviewDeliveryGraph`
- [ ] `internal/component/plugin/server/dissemination.go` - `ResolveDisseminationOwnerWithRIB`, `disseminationGraphForPeers`
- [ ] `internal/component/plugin/server/reload_compensation.go` - `compensateReload` and `restoreReload`: the BGP operations go back first, then the bus configuration, then the reverse transaction
- [ ] `internal/component/plugin/server/reload_tx.go` - the undo functions that the scope of a reload keeps (`runManagementUndo`, `runPreTeardownUndo`), `finishWithLock`, `AbortReload`
- [ ] `internal/component/config/transaction/executor.go` - `rollbackApplied`, the one undo of the operations of a transaction
- [ ] `internal/component/bgp/reactor/reactor_api.go` - `VerifyConfig`
- [ ] `internal/component/bgp/reactor/dissemination_snapshot.go` - `buildDisseminationSnapshot`, `resolveDisseminationSettingsWithRIB`
- [ ] `internal/component/bgp/reactor/operation_candidate.go` - `BindConfigTransaction`, the candidate of one transaction
- [ ] `internal/component/config/transaction/orchestrator.go` - the hook, and the order of a rollback

**Behavior to preserve:**
- A commit that adds a certificate and a service that names it is accepted
- A commit that names a certificate that does not exist is refused, with the text of today
- The checks of BGP judge the new sending rules
- A new certificate under the same name reaches IKE and the listeners after an accepted commit

**Behavior to change:**
- What a live reader sees between the start of a reload and its last check, and during a rollback

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Material from a candidate | `internal/component/pki/tls.go` `ServerTLSMaterialFrom` | The looking glass checks its certificate with it | Reused for the web server and for the managed listener |
| Plan of the managed listener | `internal/component/managed/hub/managed_apply.go` `prepareManagedListeners` | Resolves the certificate with the resolver of the live store | Extends: it takes the resolver of the candidate |
| Hook after the checks | `internal/component/config/transaction/orchestrator.go` `SetPreTeardownHook` | Drains removed instances, and its undo runs after the plugins went back | Extends: one more step before it, with an undo that runs before the plugins go back. The drain keeps its own undo, which needs the old plugins |
| Undo kept for the rest of the reload | `internal/component/plugin/server/reload_tx.go` `setManagementUndo`, `runManagementUndo` | A committed transaction hands its undo to the scope of the reload, which runs it once if the reload is refused later | Extends: the undo of the step is kept in the same scope, and runs first |
| Undo of the store in the hub | `cmd/ze/hub/main_reload.go` `restorePKI`, `restorePKIAfter` | Loads the earlier store again | Replaced by the undo of the step. Two owners of one undo is how the two late failures came to differ |
| Candidate of a transaction | `internal/component/bgp/reactor/operation_candidate.go` `BindConfigTransaction` | Lends the candidate tree to the checks of BGP, by transaction | Extends: it also lends the bus configuration |
| Certificates of the candidate in IKE | `internal/component/ike/engine/config.go` `candidatePKI` | The check of IKE reads them from its sections | Reused, no change |
| Compensation of a rejected reload | `internal/component/plugin/server/reload_compensation.go` | `compensateReload` undoes a reload that ended after its transaction committed. `restoreReload` undoes the BGP operations first (`restoreOriginalJournals`), and puts the bus configuration back after that | Extends: its first act is the undo of the step. It keeps no bus configuration of its own |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-01 | "A commit or a reload that fails leaves everything as it was" | agrees | No live reader sees a config that is refused |
| `docs/architecture/pki/pki-store.md` | Decisions | `internal/component/pki` | "The apply path alone calls `Load`, so a rejected candidate cannot replace the" | agrees | The hub does not do this today. This spec makes the sentence true |
| `docs/architecture/pki/tls-listeners.md` | Decision: a reload refuses what a start leaves down | `cmd/ze/hub` | "The reload path refuses the same two names against the just-installed store and" | departs | It refuses them against the candidate. The store is installed after the last check |
| `docs/architecture/fleet-config.md` | Hub certificate and client trust | `cmd/ze/hub` | "named chain refuses the candidate whole and restores the previous PKI store" | departs | It refuses the candidate whole. The store never changed |
| `docs/architecture/config/transaction-protocol.md` | Rollback ordering | `internal/component/config/transaction` | "rolls back all previously applied changes in reverse order with zero stagger:" | departs | The step goes back first and not last, because the rollback of IKE and BGP reads what it set |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A reload whose config cannot be served stays refused." | agrees | The checks are the same, on the candidate |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | The listeners still take their certificate from there, after the commit |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "the next handshake presents the certificate the configuration names" | agrees | It does after an accepted commit. The listener is prepared from the candidate before the apply |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve." | agrees | They also keep the certificates that they serve with |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC4271-8.2.1-2] [MUST] A BGP implementation MUST connect to and listen on TCP port 179 (§8.2.1)" | agrees | BGP takes sessions during the checks, as today, and each one gets the running rules |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | The activation order does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The step comes before all of them |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | No apply changes its place |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2027-01-01 | "A Ze that runs as root on its own store refuses a change that sets" | agrees | That refusal comes at a check, before the step |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP" | agrees | No apply changes its place |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by" | agrees | The stagger does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply" | agrees | The distance of BGP does not change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | No process is added |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses" | agrees | The daemon runs in every path of this spec |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "the code should only import subsystem/plugin which are used" | agrees | The hub gives the step as a function, so the plugin server imports no `pki` |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | It is about a boot, which does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | Event delivery does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | No grant changes, only when a new one comes into use |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | The dependency stays |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | It still reads the store in its own process |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2027-01-01 | "The traffic of a configured tunnel goes through" | agrees | What IPsec applies does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | No firewall code changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry" | agrees | No firewall code changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy" | agrees | No firewall code changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | No firewall code changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | No firewall code changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | No plugin declares anything new |
| `docs/architecture/core-design.md` | Design decisions | decision of 2027-01-01 | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | What IPsec applies does not change |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib`" | agrees | The route path does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only`" | agrees | No permission changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address" | agrees | No config word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose" | agrees | Session admission does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be" | agrees | No route advertisement changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and later" | agrees | A pushed config takes the path of a commit, as today |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | No alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | No alarm and no fleet page changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose the following rule for Resource high at reconnect." | agrees | No alarm and no fleet page changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible again after its cause clears" | agrees | No alarm and no fleet page changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged rollout" | agrees | No alarm and no fleet page changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Add the device Alarms tab”." | agrees | No alarm and no fleet page changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | No build tag changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Which listener uses TLS does not change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use. A looking glass protected" | agrees | Which listener uses TLS does not change |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Which listener uses TLS does not change |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Which listener uses TLS does not change |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "The daemon's own web editor passes on the audit text of a discard" | agrees | The editor does not change |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "`discard session <id>` writes an audit row, forced or not." | agrees | The editor does not change |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | decision of 2026-12-29 | "A configuration that no parser reads is shown with what follows a secret keyword hidden" | agrees | No display changes |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on" | agrees | No config word changes |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR" | agrees | No release name changes |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "R in YY.WW.DR is the build's number within its UTC day" | agrees | No release name changes |
| `docs/architecture/appliance/ota-push.md` | Design decisions | decision of 2026-12-31 | "An appliance that has accepted an update refuses another one until it reboots." | agrees | No update changes |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "A valid pushed file runs once and is removed, so a later commit on the device stays." | agrees | What a boot reads does not change |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "Ze runs with a fault only when it has nothing better to run." | agrees | What a boot reads does not change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "Ze starts VPP directly from the bytes in the ze binary." | agrees | How Ze starts VPP does not change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "A preloaded wrapper answers the file calls of a program that starts from memory" | agrees | How Ze starts VPP does not change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "A build of Ze without VPP needs no C compiler" | agrees | No build changes |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2027-01-01 | "VPP stops when Ze stops, with systemd too." | agrees | No stop of the daemon changes |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "One program is on the disk, `ze`. Two services may run it." | agrees | No build changes |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "Every `policy route` rule must declare an explicit" | agrees | No config word changes |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert" | agrees | No config word changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until" | agrees | The wait does not change |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval. A" | agrees | The refresh does not change |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "we should treat process creating routes like" | agrees | The End-of-RIB marker does not change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time" | agrees | No route path changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to an IPv6 address" | agrees | No route path changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439)," | agrees | No dampening is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement" | agrees | Advertisement does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change" | agrees | Advertisement does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch" | agrees | The watch and its order do not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is" | agrees | That refusal comes at a check, before the step |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop" | agrees | It is about a session that runs |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH" | agrees | No message changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`)" | agrees | No message changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | No message changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Toward an IBGP neighbour without LLGR whose" | agrees | No message changes |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart" | agrees | No config word changes |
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
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the" | agrees | The cutover of the restore comes after the step, as it comes after the checks today |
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
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in" | agrees | No interop suite changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint" | agrees | It gets its new sending rules when every other endpoint does |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`)" | agrees | The bridge does not change |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf`" | agrees | No name lookup changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from" | agrees | No name lookup changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard" | agrees | No name lookup changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands" | agrees | No command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state" | agrees | No config word changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "key that declares a value check completes" | agrees | No command changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "modifies an existing config line (such as" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named" | agrees | The rules of the bus stay. Only the moment at which new ones come into use changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the destinations" | agrees | The same |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant" | agrees | The same |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | The same |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what" | agrees | The same |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants:" | agrees | The same |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No login and no listener of the API changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller" | agrees | No login and no listener of the API changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution" | agrees | The rules of the bus stay |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit" | agrees | No message to a peer changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once" | agrees | The live graph keeps its one compile. A check compiles its own, as `resolveDisseminationSettings` does today |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | The step comes after the operator has confirmed |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule" | agrees | That refusal comes at a check, before the step |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2027-01-01 | "exchanges heartbeats over the SSH connection of the session" | agrees | Its rollback is a reload to the earlier config, which takes the same step |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a config name the" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and" | agrees | No config word changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single" | agrees | That refusal comes at a check, before the step |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route" | agrees | It is about a boot, which does not change |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable," | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the first 2026-12-24" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable (with" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "organized by output type" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "`system { log { syslog { ... } } }` supports" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2027-01-01 | "`environment { ... }` is legacy and is to be" | agrees | No setting changes |

## Design

### One point of change

```
before   PKI new | bus new, old | start plugins | bus new | checks | apply | fail > plugins back > bus old > PKI old
after    start plugins | checks(candidate) | PKI new, bus new | apply | fail > PKI old, bus old > plugins back
```

The step is the first one after the last check and after the operator has confirmed a risk. It runs before the drain of an instance, and also in a commit that no plugin takes part in. A failure inside the step is a refusal, and the part that was already done goes back.

### Where the undo of the step runs

The step returns one undo, for the store and the bus configuration together. It is the first thing of each way back:

| The reload fails | The function that takes it back | The undo runs |
|---|---|---|
| Before the step | None for this part | Not at all: nothing changed |
| In the drain that follows the step | The coordinator, which refuses there today with no rollback | Before the refusal is given |
| In the transaction | `rollbackApplied`. Without an operation planner, `rollBackWithManagementUndo` | Before the undo of the first operation, and before any `config-rollback` |
| After the transaction committed, in `reloadConfig`: a stop, a late start, an activation, or the reactor | `compensateReload`, which `reloadConfig` calls | Before `restoreReload` |
| Later, in the hub: a subsystem, a listener, or the save of the config | `rollbackReload`, then `AbortReload`, which calls `compensateReload` | The same place |

A committed transaction gives the undo to the scope of the reload, as it does for management and for the drain. So the two late failures meet in `compensateReload`, and one place serves both. The path with no participant gives it to the scope too. A scope that has nothing else to take back runs it in `finishWithLock`.

- It runs once. When it fails, in the transaction or later, the scope keeps it, the plugins still go back, and the answer says that the rollback is incomplete. The next reload starts with `retryReloadCompensation`, as today, which runs it first again. That retry has to accept a scope that owes only this undo.
- An accepted reload drops it.
- The hub and `reloadConfig` no longer put the store or the bus configuration back themselves, and the compensation keeps no bus configuration.
- The transaction that `restoreReload` runs has no step of its own. Its checks get the bus configuration of the config it returns to.

Spec 1 orders what comes after it: first this undo, then the plugins, dependents first.

### How a check gets the candidate

| Check | Today | After |
|---|---|---|
| Certificate of the web server | The live store, after the load | `ServerTLSMaterialFrom` on the parsed candidate |
| Certificate of the managed listener | The resolver of the live store | The resolver of the candidate, given to the plan |
| Certificate of the looking glass, and of IKE | The candidate | The same |
| The reactor, for its peers | The live bus configuration, which holds the candidate | The candidate as an argument |
| Operations and sections of BGP in the verify | The same | The bus configuration bound to the transaction, from `BindConfigTransaction` |

A file-backed BGP loads its candidate from the staged file and has no binding today. The bus configuration is bound for both kinds.

### Who reads what

| Reader of the bus configuration | Reads |
|---|---|
| A session that comes up, a route that a plugin sends, a filter of a participant, `RefreshDeliveryGraph`, `peer` creation | The live one |
| `resolveDisseminationSettings` and `PreviewDeliveryGraph`, when a check calls them | The one that the caller gives |
| The same two, from an apply or from a rollback | The live one. It is the new one in an apply, and the old one in a rollback |

A call without a configuration no longer means "the live one" in a check. The function for a check has no default, so a forgotten argument does not compile. An empty bus configuration is a candidate like any other: `disseminationGraphForPeers` reads the live one in its place today, and a check must not.

### What does not change

Spec 3 removes the other writer of the store, `ike` at Stage 2. It also gives a started plugin the running config, so its start reads the store that fits it. That is why this spec comes after spec 3.

After an accepted commit a running peer keeps its old certificate until IKE applies, and IKE then uses the new one. Between the two a session can read the new store with its old config. That window is inside the apply, and every check has passed.

## Data Flow

### Entry Point
- The reload of the hub, for each client and for SIGHUP; `commit verify`

### Transformation Path
1. The hub parses the candidate certificates and keeps them
2. Checks of the hub, of the reactor and of the plugins, all with the candidate as an argument
3. The step: the store and the bus configuration
4. Applies, then the listeners of the hub
5. After a failure, in the transaction or later: the step goes back, then the plugins, then the listeners of the hub

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hub ↔ plugin server | the step is given in the context of the reload, as the hook of the drain is | No |

### Changed-Wire Census

No wire changes. The candidate goes between Go functions of the daemon, and no plugin message gets a field.

### Integration Points
- `TxCoordinator` - runs the step, and its undo when the transaction fails
- `reloadConfig`, no-participant path - runs the same step
- `compensateReload` and `finishWithLock` - run the undo when the reload is refused after that

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | No check of a plugin reads the live store | A search for `ServerTLSMaterial`, `GetCertificate`, `GetCA` and `CAEntriesFor` in `internal/` and `cmd/`. `as112` and `geodns` read it when they listen, which is in their apply | AC-3 for each service that names a certificate | unvalidated |
| A-2 | The table of the readers of the bus configuration is complete | A search for `BusConfig()` and `currentBusConfigTree()` | The function without a default: a check that forgets its argument does not compile | unvalidated |
| A-3 | `commit verify` needs no step | It applies nothing | AC-5 | unvalidated |
| A-4 | The plugins that the commit started do no harm while the earlier bus configuration is back and they still run | `reloadConfig` puts it back in that state today, before each of its calls of `compensateReload` | AC-10 and AC-11, with a plugin that the commit started | unvalidated |
| R-1 | An apply of BGP reads the live configuration before the step set it | `bus-list-reload.ci` and `bus-send-allow-list-reload.ci` turn red | The step is the first thing after the checks | open |
| R-2 | A rollback of IKE finds the old certificates, and a peer of the new config is still up | The suite of IKE | The rollback stops that peer, as today | open |
| R-3 | The reload of a daemon with no config provider keeps no old store to go back to | `priorPKI` is nil there today | The step always keeps a snapshot of the store, which needs no provider | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A reload of the hub with a plugin that holds its verify | → | the store that a live reader sees | `TestReloadKeepsTheStoreUntilEveryCheckPassed` |
| The same, with a session that comes up | → | the bus configuration | `TestSessionDuringTheChecksKeepsTheRunningRules` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | IKE runs with a certificate. A commit replaces it under the same name, and a plugin refuses the commit. A peer authenticates during the checks | It gets the old certificate, and another peer after the refusal too | None: the commit failed |
| AC-2 | The same commit is accepted by the checks, IKE applies, and a later plugin fails | The peer that IKE restarts in its rollback uses the old certificate | None: the old config names that certificate |
| AC-3 | One commit adds a certificate and a web server, a looking glass, a managed listener, a DNS service or an IKE peer that names it | It is accepted, and each of them presents the certificate | None: each one is a case of the test |
| AC-4 | A plugin sends routes to a BGP peer. A commit sets `send { allow none; }` for it, and is refused. The session comes up during the checks | The routes of the plugin reach the peer, during and after the commit | None: the right was never taken away |
| AC-5 | The same change with `commit verify` | The same routes reach the peer, and the answer of `commit verify` is the one of today | None: nothing was applied |
| AC-6 | The same commit passes the checks, BGP applies, and a later plugin fails | After the rollback a route that the plugin sends reaches the peer | A session that the apply restarted is a new one, because the apply had ended the old one |
| AC-7 | The same commit, accepted | `ze_bus_send_refused_total` of the plugin rises by one for each route that it then sends, and the peer has the routes of the other senders | Routes of other senders, because their rights did not change |
| AC-8 | A commit names a certificate that `pki` does not define | The refusal has the text of today, and a peer that authenticates meanwhile gets the running certificate | None: the commit failed |
| AC-9 | A commit changes only a certificate that no plugin reads | The next connection to the web server gets the new certificate | Connections that are open, because TLS keeps their certificate |
| AC-10 | A commit replaces the certificate of AC-1 and sets the rule of AC-4. Its transaction commits. A late start inside `reloadConfig` then fails: the commit also puts another plugin behind the endpoint name of a running one, and the new one does not start | The peer that IKE restarts on the way back uses the old certificate. The routes of the sending plugin reach the BGP peer again | A session that the apply restarted is a new one, because the apply had ended the old one |
| AC-11 | The same certificate and rule. `reloadConfig` succeeds, and the hub then fails to save the config | The same two results: BGP undoes its operations with the old rule, and IKE restarts its peer with the old certificate | The same |
| AC-12 | A commit changes the certificate and removes a network instance. The checks pass, and the drain of the instance fails | The commit is refused. A peer that authenticates then gets the old certificate, and no plugin was asked to apply | What the drain had already withdrawn in the instance, because this spec does not change the drain |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestReloadKeepsTheStoreUntilEveryCheckPassed` (`cmd/ze/hub`) | AC-1, AC-8 | |
| `TestRollbackFindsTheOldStoreAndTheOldBus` (`internal/component/config/transaction`) | AC-2, AC-6: the order of the undo, with operations and without | |
| `TestFailedDrainUndoesTheStep` (`internal/component/config/transaction`) | AC-12 | |
| `TestLateFailureInTheServerUndoesTheStepFirst` (`internal/component/plugin/server`) | AC-10. One case for each late failure: stop, start, activation, reactor. Recording plugins read both parts when they go back | |
| `TestLateFailureInTheHubUndoesTheStepFirst` (`cmd/ze/hub`) | AC-11, with the same recording plugins and a store that refuses the save | |
| `TestFailedUndoOfTheStepIsRetriedFirst` (`internal/component/plugin/server`) | An undo that fails once, and the next reload | |
| `TestReloadThatAddsACertificateAndItsUser` (`cmd/ze/hub`) | AC-3 | |
| `TestReloadInstallsCertificatesThatNoPluginReads` (`cmd/ze/hub`) | AC-9 | |
| `TestSessionDuringTheChecksKeepsTheRunningRules` (`internal/component/plugin/server`) | AC-4, AC-5, as two cases | |
| `TestBGPChecksReadTheCandidateRules` (`internal/component/bgp/reactor`) | AC-4, AC-7, for a reactor with a file and one without | |

Each test of the checks holds the verify of a plugin open until the live reader has read, so the result does not depend on time. Each test of a way back records what a plugin reads in its own undo.

`TestRollbackReloadRestoresPriorPKIStore` (`cmd/ze/hub`) calls `rollbackReload` with no plugin server and expects the store back from it. It changes to reject a real reload, with the approval of `ze-test-judge`.

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `refused-commit-keeps-the-send-rules` | `test/reload/refused-commit-keeps-the-send-rules.ci` | AC-4, AC-7: refused, then accepted | |
| `pki-reference-reload`, `lg-pki-reference-reload`, `bus-send-allow-list-reload` | `test/reload/` | They stay green, unchanged | |

## Subsystems changed
- `cmd/ze/hub` - the checks read the candidate, and the load moves into the step
- `internal/component/managed` - the plan takes the resolver of the candidate
- `internal/component/plugin/server` - the candidate bus configuration is an argument, the step sets the live one, and the scope of the reload keeps the undo
- `internal/component/config/transaction` - the step after the checks, and its undo before the plugins
- `internal/component/bgp/reactor` - its checks read the bus configuration that they are given

### Integration Checklist
- [ ] YANG, CLI grammar, doctor check, metrics: N-A, no config word, command, dependency or state is added

### Documentation Update Checklist
- [ ] `docs/architecture/config/transaction-protocol.md`, sections 2 ("Completion" included) and 15: the step, and the place of its undo in the transaction and after it. Also that a reload in which nothing differs runs no step, because `reloadConfig` returns before it
- [ ] `docs/architecture/config/apply-ordering.md`, "The decisions": the sentence that the coordinator "first replays operation journals". The undo of the step comes before that
- [ ] `docs/architecture/pki/pki-store.md`: when the hub loads the store
- [ ] `docs/architecture/fleet-config.md`: the managed listener is prepared from the candidate
- [ ] `docs/architecture/api/architecture.md`: which bus configuration a check reads
- [ ] `./le spec citation anchors spec <path>` at the start of each phase

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | none: no capability is added | nothing known |
| User documentation (`docs/guide/`, `docs/features/`) | not searched yet: the last phase searches `docs/guide` for `pki certificate` near `commit` | nothing known |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | not searched yet: the same search | nothing known |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: a correction | nothing known |
| Wiki, updated by the wiki sync | follows `docs/` | nothing known |

## Design presentation

### What changes

Certificates and sending rules of a commit come into use after every check has passed, and go back first when the commit fails later.

### Before and after

An IPsec gateway runs with the certificate `gateway`. The operator replaces it, in one commit with a mistake in another block:

```
pki {
	certificate gateway {
		certificate "<new certificate>";
		private-key "<new key>";
	}
}
```

| | Before | After |
|---|---|---|
| A peer connects during the checks | Ze presents the new certificate, and the tunnel stays up with it after the refusal | Ze presents the old certificate |
| IKE goes back after a later plugin failed | It restarts its peers with the new certificate | With the old one |
| IKE goes back because a plugin did not start at the end of the commit | The same | With the old one |
| BGP goes back because the config could not be saved | It takes its peers back with the new sending rules | With the old ones |

### Alternatives set aside
- Hold new sessions back during the checks: a check can take seconds, and a peer would time out.
- Give each session its own copy of the store when it starts: it still starts with the candidate.
- Move the load after the applies: IKE and the DNS services need the new certificate when they apply.

### Documents departed from

These sentences are the pages' own. None is a decision of Thomas.

| Page and section | Before | After |
|---|---|---|
| `docs/architecture/pki/tls-listeners.md`, Decision: a reload refuses what a start leaves down | "The reload path refuses the same two names against the just-installed store", and "`restorePKIAfter` puts the prior store back on failure" | The reload path refuses the same two names against the candidate. The store is installed after the last check, and goes back first when an apply fails |
| `docs/architecture/fleet-config.md`, Hub certificate and client trust | A name that does not resolve "refuses the candidate whole and restores the previous PKI store" | It refuses the candidate whole. The store has not changed |
| `docs/architecture/config/transaction-protocol.md`, Rollback ordering | "rolls back all previously applied changes in reverse order with zero stagger" | First the certificates and the bus configuration go back. Then all applied changes go back in reverse order. A reload that fails after its transaction committed does the same |

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Wiring** -- the two wiring tests, red
2. **Phase: the step** -- in the coordinator and in the path with no participant, with its undo first in each row of "Where the undo of the step runs"
3. **Phase: certificates** -- the checks of the hub on the candidate, and the load in the step
4. **Phase: bus configuration** -- the function without a default, the binding to the transaction, `commit verify`
5. **Phase: pages** -- the searches of `### Public Pages`

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: the package tests and the lint of each directory of `## Subsystems changed`, `./le test functional reload`, and the BGP suites that `./le repo changed scope print both` names
- [ ] Every A-N confirmed or broken
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
