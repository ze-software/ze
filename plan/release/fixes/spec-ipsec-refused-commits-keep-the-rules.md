# Spec: ipsec-refused-commits-keep-the-rules

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | A commit that deletes or changes a tunnel, and that Ze then refuses, sends the traffic of the tunnel in the clear until the earlier configuration is back |
| RFC gaps | - |
| Depends | - |
| Split from | `spec-ipsec-tunnel-traffic-never-in-clear` |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas ruled on 1 January 2027 (voice-transcribed, `plan/records/ruling-ipsec-drops-rather-than-leaks.md`): "If you must go through the tunnel, you must go through the tunnel." A commit that is not accepted yet can still be refused. Today the IPsec engine takes rules out before that is decided.

**Goal:** no rule goes while a commit can still be refused, and none stays once a deletion stands.

| # | Moment | Today | After |
|---|--------|-------|-------|
| 1 | A commit that deletes or changes a tunnel is refused, by another plugin or after every plugin applied | Linux: no, by reading. VPP: no with a `bypass` in the way, and always in the second case | Closed on Linux. On VPP closed but for a `bypass` that the packet meets once its tunnel ended: VPP has no hold of the configuration before phase 4 of `spec-ipsec-tunnel-traffic-never-in-clear` |
| 2 | A commit adds the first `vpn ipsec` beside the rules of an earlier Ze, and is refused after `ike` applied it | No, on both: the old rules go too | Closed, on both |
| 3 | The same two, while a second commit is open | The same | Closed, but for two open commits that both fail at the publication |

**Words.** A commit is *open* from its apply until Ze says whether it is accepted. Ze says so after it has published the configuration. That answer is the *receipt* (`config-complete`, with `accepted` true or false). The *bye* is the message that ends a plugin. Its reason is `removed` when the configuration has no place for the plugin any more.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - registration
  → Constraint: nothing outside IPsec may name IPsec. So what the plugin server learns here holds for every plugin.
- [ ] `docs/architecture/ike/README.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md` - "What an end of the engine does with the rules", "The release of the old interface"
  → Constraint: every writer of the engine state holds `applyMu`.
  → Constraint: the rules stay unless somebody said that they have to go.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - "The rules that outlive ze", "The holds"
  → Constraint: `LeaveOldRules` puts back what was there before this engine.
- [ ] `docs/architecture/plugin/plugin-system.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/api/process-protocol.md` - the end of a reload, and the `bye`
  → Constraint: an apply carries no transaction ID. `config-committed` or `config-rollback` gives it before the next apply can start.
  → Constraint: the receipts of two commits can come in both orders.
  → Constraint: the server waits 500 ms for the answer to a `bye`. So no rule is removed inside it.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md`
  → Constraint: a packet that matches no entry is discarded. The final entry does that, so it stays until all other rules are out.

**Key insights:** (minimal context to resume after compaction)
- A commit that deletes `vpn ipsec` ends the engine before anybody knows whether the commit is accepted. So the engine cannot be the one that takes the rules out.
- Two commits can be open at once, and a receipt says nothing about another commit. So "what the engine heard last" is not enough.

## Current Behavior (MANDATORY)

**Source files read:** (on 2 January 2027, after `e3f93d3c31`, and nothing was run)
- [ ] `internal/component/ike/engine/register.go` - registers no `OnConfigComplete`. `OnConfigCommitted` and `OnConfigRollback` both call `endTransaction`
- [ ] `internal/component/ike/engine/apply.go` - `applyConfigLocked` takes the hold of a deleted peer out at once (`pruneHolds`), and on Linux also the operator entries of a deleted `vpn ipsec`. `endApply` releases the old interface of VPP at `config-committed`
- [ ] `internal/component/ike/engine/engine_end.go` - `rulesAtEnd` takes every rule out at the `bye` `removed`
- [ ] `internal/component/ike/dataplane/leave_rules_linux.go` - `LeaveRules`, `LeaveOldRules`
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig` releases the transaction lock before its caller has published. So a second commit can apply, and its receipt can come first
- [ ] `internal/component/plugin/server/reload_tx.go` - `finishWithLock`, `completeBatches`, `sendTransactionReceipt`, `removedParticipant`, `seedReloadTransactions`. A removal is known by the one reload that made it (`isRemovedForScope`)
- [ ] `internal/component/plugin/server/reload_compensation.go` - `compensateReload` undoes a commit only when no later one owns the configuration. `restoreReload` runs a reverse transaction
- [ ] `internal/component/plugin/server/startup_removal.go` - `notifyPluginRemoval` sends the `bye`
- [ ] `internal/plugins/vrrp/groupkeeper.go` - keeps the open commits by ID
- [ ] `internal/component/l2tp/plugins/authradius/register.go` - the one subscriber of `(config, accepted)` today

**Behavior to preserve:**
- A commit that is accepted ends with the rules that it ends with today.
- A planned restart, a stop, a kill and a restart of the plugin treat the rules as today.
- A plugin that fails while a commit is open is still an error of that commit.

**Behavior to change:** the column "After" of the Task.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The open commits of VRRP | `groupKeeper.applyCommit`, `commitApplied`, `commitUndone`, `endCommit` in `internal/plugins/vrrp/groupkeeper.go` | Keeps each commit from its apply to its receipt. An accepted one ends those before it. Nothing changes while one is open | Extends to IPsec in the same way. The code stays apart: VRRP keeps groups and a worker with it, and IPsec needs the ID and whether the commit has `vpn ipsec` |
| The end of a transaction in the engine | `endTransaction`, `endApply`, `deletionOpen` in `internal/component/ike/engine/apply.go` | Releases at `config-committed`, on VPP alone | Replaces its moment: when no commit is open, and for both dataplanes |
| What an end of the engine does with the rules | `rulesAtEnd` in `internal/component/ike/engine/engine_end.go` | The `bye` `removed` takes all rules out | Extends: that `bye` has two meanings |
| How rules are left, taken over and removed | `RulesLeaver`, `TunnelTakeover`, `releaseSPD` | See the page | Uses them. No new way is added |
| The bus event `(config, accepted)` | `finishWithLock` in `internal/component/plugin/server/reload_tx.go` | Names each accepted transaction, also after a plugin of it ended | Extends: names the older transactions that stand with it |
| The processes that owe no receipt | `retired` of `reloadAcceptance` in the same file | Filled by a restoration | Extends: also filled when a later reload removes the plugin |
| The doctor finding for rules that nobody uses | `doctor-ipsec-old-rules-kept` | See the page | Uses it |

## Design documents

The first rows are those that this design rests on. The pages of the plugin server carry many decisions about other subjects. Their rows say "Not touched".

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | What an end of the engine does with the rules | `internal/component/ike/engine` | "The rules stay unless somebody said that they have to go" | agrees | The `bye` `removed` alone does not say it any more |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | The release of the old interface | `internal/component/ike/engine` | "keeps its rules until nothing can refuse the commit any more" | agrees | The moment is the receipt, because a publication can still fail after `config-committed` |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | An open deletion drops, and a refused one gives the tunnel back |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | So what waits for the end of the commit can live in the daemon after the engine ended |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC4301-5-1] [MUST] If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded (§5)" | agrees | While a commit is open the final entry stays with the rest. When all goes, it goes last, and Ze's IPsec is then not in use |
| `docs/architecture/config/transaction-protocol.md` | Completion | `internal/component/plugin/server` | "The receipts of two commits can arrive in both orders" | agrees | The engine finds its commit by the ID |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | derived | "A commit or a reload that fails leaves everything as it was" | agrees | The rules of IPsec now do too. Known Limitations names the one case that is left, two open commits that both fail at the publication |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | derived | "Plugins apply a configuration change in the order they depend on each other" | agrees | No order changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | "not when a step fails" is what this spec carries out |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts." | agrees | No start changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling." | agrees | A failed plugin is handled as today, and so are the other rows: none is touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | Not touched, and so is the other row |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | No operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events" | agrees | The wait relies on it. The other two rows are not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path." | agrees | The wait subscribes inside the daemon, as the engine does. The other rows are not touched |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | derived | "the code should only import subsystem/plugin which are used" | agrees | No import is added |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | No order changes, and the other rows are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | The check of today stays. While a deletion is open, the rules are those that let the session in before. The other rows are not touched: no YANG and no editor changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | Not touched, and so are the other rows |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The new scenario names those of its siblings. The other rows are not touched |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived | "the check is the type of the command's key" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The token-position rule for operational commands stays unchanged." | agrees | Not touched, and so is the other row: no command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject and stops" | agrees | Not touched, and so are the other rows: no command is added |
| `docs/architecture/route-selection.md` | Design decisions | derived | "The BGP RIB resolves next hops against directly connected networks" | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | derived | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | Not touched, and so is the other row |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Keep the BGP graceful-restart marker beside the database" | agrees | Not touched, and so are the other rows |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only." | agrees | Not touched, and so are the other rows |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Not touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together" | agrees | Not touched |
| `docs/plugin-development/metrics.md` | Design decisions | derived | "An object that exists has every metric of its kind, always." | agrees | No metric changes, and the other rows are not touched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | derived | "external plugin which may need what the RIB need are out of scope ATM." | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "a list fed by DNS names becomes a member source of `policy address-group`" | agrees | Not touched, and so is the other row |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Not touched, and so are the other rows |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Not touched, and so is the other row |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | derived | "A peer filtered by IRR does not start until its list is downloaded." | agrees | Not touched, and so is the other row |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | derived | "the rules of a `policy route` run in the order they are written" | agrees | Not touched, and so is the other row |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | derived | "we should treat process creating routes like peers when looking at the EOR marker." | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | derived | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | Not touched, and so are the other rows |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Not touched, and so is the other row |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry." | agrees | Not touched, and so are the other rows |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derived | "Every shipped optional feature is default-on and compile-out-able" | agrees | The wait is in the code of `ze_ike`. The other row is not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "runs as one VRF-aware process serving all network instances" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency edge loads" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "reserve storage for its restart marker before it is needed" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "renders its scalar key-value block above and each nested list full-width below" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are retired into `show bgp`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "interface/IP migration are declarative through configuration editing" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "they change the machine's state directly, in place of the Unix commands" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are standard pipe commands across subjects" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "fits the terminal horizontally" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "field names across all five `show bgp` peer-row commands" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "keys declares one default selector" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names a view that command registers" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the type of the key's value, and has its default key" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the value is a registered BGP address-family name only" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a child command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is an IP form and only an IP form" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the peer rows themselves, a list, not the overview record" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the state cell of each peer of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The key still accepts peer selectors, including addresses" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "we also want to be able to filter per the destination ip (ip)" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "selects peers in remote AS 65001" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A remote address, list or address pattern belongs to `ip`." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A named commit holds announcements through its own action" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "it keeps the line intact and places an inline" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "replaces the destinations its messages have by registration" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "list limits who may address a participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "compile into one filter per participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator wrote" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit `path-information`" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "commits its recorded changes (delta against its starting configuration)" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start interfaces first, then configured SSH independently of BGP" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start eligible routing protocols in ascending order" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start configured SSH without waiting for VPP firewall programming." | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Stagger eligible routing protocol starts by one second" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "A Ze that runs as root on its own store" | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | derived | "Nothing goes to a TACACS+ server for a command that no operator gave" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "drift checks compare `missing`, `extra`, and `mismatch`" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "Drift is checked periodically, and by hand once at any time." | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Configuration restore uses the active saved filter records" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "stage the selected configuration with its filter inputs" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "refuses a config name the folder's store holds as a stored config" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "holds `password` alone" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "where the address of a single peer is inside the `range`" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A duplicate watchdog route" | agrees | Not touched |
| `docs/plugin-development/metrics.md` | Design decisions | derived | "Every metric of Ze's own has one form" | agrees | Not touched |
| `docs/plugin-development/metrics.md` | Design decisions | derived | "The Netdata-compatible metrics keep the names" | agrees | Not touched |
| `docs/plugin-development/metrics.md` | Design decisions | derived | "The first row above is narrowed for a feature that an object does not use." | agrees | Not touched |
| `docs/plugin-development/metrics.md` | Design decisions | derived | "The name from the configuration says which BGP peer a metric is about" | agrees | Not touched |
| `docs/plugin-development/metrics.md` | Design decisions | derived | "A label holds only values that Ze or its configuration lists." | agrees | Not touched |
| `docs/plugin-development/metrics.md` | Design decisions | derived | "Ze publishes no value" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Move the bounded change log for sourced address groups" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "applies only to forwarded routes and preserves" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Not touched |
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
| `docs/architecture/core-design.md` | Design decisions | derived | "rows above stand with the earlier-configuration start path" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "By default a long-lived stale route" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "A peer with `rib from disable` answers a route refresh" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request `base64`" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "An authorized operator can commit the first or a later version" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | derived | "Lists refresh at the configured interval." | agrees | Not touched |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | derived | "Every `policy route` rule must declare an explicit disposition" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | derived | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | derived | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "When next-hop self resolves to an IPv6 address for an IPv4 nlri add route" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derived | "is a dependent gate of `ze_bgp`" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "follow shell key conventions" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "offers adoption when it opens" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "may stand alone in any address list and means nobody" | agrees | Not touched |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse inversion on an empty placeholder" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "stay separate from unary `address-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When the same YANG structure or type is needed in two places" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "for the fixed MSS in firewall" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every service that contacts a configured server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is set on each server, not once for the service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Ze has no built-in server." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "root protection row above stands with" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The shared draft of the session editor" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Pending changes carry no numbers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "clears a shared draft that Ze cannot read" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "confirms a discard that Ze stopped" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "exchanges heartbeats over the SSH connection" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The messages of the plugin server to the `ike` plugin: verify, apply, `config-committed`, `config-rollback`, `config-complete`, `bye`. And the bus event `(config, accepted)`.

### What the engine hears

C is the commit, and R is the reverse transaction that Ze runs to put the earlier configuration back. C+ is the receipt with `accepted` true, and C- the one with false. All of it is read and not run.

| # | The commit | What `ike` hears, in this order |
|---|------------|---------------------------------|
| 1 | Changes or deletes peers, and is accepted | Verify, apply, committed C, C+ |
| 2 | Is refused at a check, whatever it changes | Verify, or nothing. **No receipt** |
| 3 | Changes peers or deletes `vpn ipsec`, and another plugin cannot apply it | Verify, apply, rollback C, C- |
| 4 | Changes peers, and the publication fails | Verify, apply, committed C, then verify, the apply of the earlier configuration, committed R, **R+, and C- after it** |
| 5 | Deletes `vpn ipsec`, and is accepted | Verify, the apply of an empty configuration, committed C, the `bye`. Its process ends, and no receipt comes. Then `(config, accepted)` for C on the bus |
| 6 | Deletes `vpn ipsec`, and the publication fails | As 5 up to the end of the process. A new `ike` gets Configure with the earlier configuration, a verify, its apply, committed R, R+. It hears nothing about C |
| 7 | Adds the first `vpn ipsec`, and is accepted | Configure, verify, apply, committed C, C+ |
| 8 | Adds it, and is refused at a check | Configure, maybe verify, the `bye`. **No apply** |
| 9 | Adds it, and another plugin cannot apply it | Configure, verify, apply, rollback C, C-, the `bye` |
| 10 | Adds it, and the publication fails | Configure, verify, apply, committed C, then **the apply of an empty configuration, committed R**, C-, the `bye`. R+ never comes |

`OnAllPluginsReady` comes after Configure in 6 to 10. So "in service" does not say that a commit was accepted. `spec-refused-commit-changes-nothing-3-start-on-the-running-config` will give a started plugin the running configuration at Configure, so in 7 to 10 the engine will have touched no rule before its apply. The rules below hold before and after it.

### The open commits

**The engine keeps the open commits by transaction, as `groupKeeper` of VRRP does.** A receipt ends its own commit, and an acceptance also ends the older ones. Rules go only when no commit is open.

| Step | What the engine does |
|------|----------------------|
| Apply | Opens a commit, and keeps whether it has `vpn ipsec`. The rules that it asks for go in. No rule goes out. The peers that it changes or deletes stop, and their tunnel entries go with them: the hold behind each one drops. An apply without `vpn ipsec` ends the tunnels and changes nothing else, on Linux as on VPP today |
| `config-committed`, `config-rollback` | Gives the commit its ID. A rollback also applies the earlier configuration again |
| A receipt of an open commit | Ends it, and with `accepted` true all older ones. When none is open any more, everything goes that the configuration in force does not ask for: holds, operator entries and the old interface of VPP. When that configuration has no `vpn ipsec`, the next row decides |
| The same, and the configuration in force has no `vpn ipsec` | Accepted: all rules go. Refused: no rule changes, and the `bye` decides. That is sequence 10, and a rollback that was refused too |
| A receipt of a commit that is not open | Nothing |

In sequence 4, R+ ends R and C, because C is older. C- then finds nothing.

### The `bye` `removed`

| The commit whose apply came last | What it means | The rules |
|----------------------------------|---------------|-----------|
| It is open, has no `vpn ipsec`, and no refusal came after its apply (5, 6) | `vpn ipsec` is deleted, and the commit can still be refused | They stay, as at a restart. The engine leaves a *wait* in the daemon |
| Anything else, or no apply at all (8, 9, 10) | The commit that started this engine is refused | The old rules come back (`LeaveOldRules`), and without old rules all goes |

### The wait after a deletion

It is a record with the transaction of the deletion, a subscription on the bus of the daemon, and one worker. The bus calls a subscriber inside the reload, where nothing may wait for the kernel or VPP. So the subscriber only wakes the worker.

| What happens | What the wait does |
|--------------|--------------------|
| The deletion stands: `(config, accepted)` names its transaction | The worker loads the backend again, and ends it as an end where all goes, on Linux with the forwarding default. When the kernel or VPP refuses, the log and `ze doctor` name the rules (`doctor-ipsec-old-rules-kept`), with the command that removes them. The worker uses a backend instance of its own and never replaces or closes the active one: OSPFv3 with manual keys can have loaded one between the end of `ike` and the acceptance (`GetOrLoad`) |
| A new engine starts to use the backend | The engine pauses the wait before `awaitRulesSignFn` and `loadBackend`, in `ensureInitialized`. When the worker is removing rules already, the engine waits for the end of that |
| A commit of the new engine is accepted, and the configuration in force has `vpn ipsec` | The wait ends, and no rule goes for it |
| The new engine is refused, and the deletion is not decided | The old rules come back, and the wait goes on |
| The new engine is refused, and the deletion was accepted meanwhile | All goes, the old rules too |
| A later commit deletes `vpn ipsec` again | The new wait takes the place of this one. Its deletion is the later one, so its acceptance covers both |
| Ze is killed or stops | The wait is gone, and the rules drop on. The next start treats them as those of any killed Ze |

### Two commits at once

Commit A is not published yet when commit B applies:

| Order | What goes wrong without the rules above | After |
|-------|-----------------------------------------|-------|
| 1. A changes peers. B deletes `vpn ipsec`, and `ike` applied it. Then A is accepted | The engine takes A+ for the receipt of B, and takes the rules out while B can still be refused | A+ ends A. B is open, so nothing goes. At the `bye` the wait is for B |
| 2. A deletes `vpn ipsec`. B was built on A, and is accepted. The publication of A fails | B owns the configuration, so Ze puts nothing back and the deletion stands. B names only its own transactions, and `ike` is not in them. So nobody names A, and the rules stay for good | The server names A with B (below). The rules go when B is accepted |
| 3. A deletes it. B adds it again. A is accepted, and B is refused | The rules of before A come back, with nobody to remove them | The engine of B pauses the wait. A is accepted meanwhile. So at the end of that engine all goes |

### What changes in the plugin server

The server has to change, in three places. All hold for every plugin, and no message gets another form.

| Change | Why |
|--------|-----|
| An accepted reload emits `(config, accepted)` also for the transactions of the older reloads that it was built on and that are still open | Order 2. `finishWithLock` already walks these reloads and sends their receipts as accepted. An older one that Ze put back is not among them. When the older one is accepted later too, its event comes twice, and both subscribers ignore the second. RADIUS accounting of L2TP misses the event in the same order today |
| When Ze puts a refused commit B back, `finishWithLock` emits `(config, accepted)` for the reverse transaction R alone | R also carries the transaction of an older commit A that is still open (`seedReloadTransactions`), so today the event names A, which can still be refused. The wait would take the rules of A out. RADIUS accounting gets the same false acceptance today, by reading |
| When a reload removes a plugin, each older open reload notes that this process owes it no receipt (`retire`). It does so only after the process has stopped (`attempt.stopped`): a plugin that refused its `bye` still owes its receipt | Order 1. The engine now answers receipts. Without this, A is accepted after the end of `ike`, finds no process, and tells the operator "candidate is active but config finalization failed", with the advice to restart Ze. Each plugin with a receipt has this defect today, by reading |

No other signal serves order 2. B can change something that no plugin reads, and then it has no transaction at all that the wait could see.

### Transformation Path
1. A message of the plugin server to the record of the open commits, under `applyMu`.
2. The record to one answer: nothing goes, or what the configuration in force does not ask for goes.
3. The `bye` and the record to `rulesAtEnd`, and for a deletion to the wait.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin server ↔ engine | `config-complete`, which exists | No |
| Plugin server ↔ the wait of an ended engine | The bus event `(config, accepted)`. Both are in the process of the daemon | No |

### Changed-Wire Census

No message and no key changes its form. The event `(config, accepted)` is sent in one more case, and no longer for an open commit when Ze puts a later one back.

**Search evidence:** searched `EventAccepted` and `"accepted"` in all Go files of `internal`, without tests, on 2027-01-02. Positive control: `internal/component/config/transaction/events/events.go` defines it.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `(config, accepted)` | writer | `finishWithLock` in `internal/component/plugin/server/reload_tx.go` | The one place | Names the older transactions too |
| `(config, accepted)` | reader | `internal/component/l2tp/plugins/authradius/register.go` | Compares the ID with the one that it waits for, and ignores every other | No change |
| `(config, accepted)` | reader | A third-party plugin that subscribes to the `config` namespace | `docs/architecture/config/transaction-protocol.md`, "Event Types in the `config` Namespace" | The page says what the event means then |

### Integration Points
- `OnConfigApply`, `OnConfigCommitted`, `OnConfigRollback`, `OnConfigComplete`, `OnBye` in `internal/component/ike/engine/register.go`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The engine and the wait use the dataplane contract |
| No unintended coupling (components stay isolated) | Yes | No change of the plugin server names IPsec |
| No duplicated functionality (extends existing, does not recreate) | Yes | See "Existing Mechanisms" |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The engine registers a callback that exists |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | No name is introduced |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The ten sequences are as read | `reload.go`, `reload_tx.go`, `reload_compensation.go`, `startup_removal.go` | The table changes, and maybe the `bye` table | `TestWhatIKEHearsOfACommit`, which records the messages of the real server. It is written first | unvalidated |
| A-2 | While Ze puts a refused deletion back, no event names its transaction | `restoreReload` starts from the running transactions without plugins that ended, and each plugin that goes back gets R. Read | The wait takes rules out too early | `TestDeletionRefusedAtThePublication` | unvalidated |
| A-3 | A subscription and a worker outlive the engine that made them | The bus is that of the daemon (`ConfigureEventBus`), and a subscription ends only by its own function | The wait needs another home | `TestDeletedIPsecLeavesNoRule` | unvalidated |
| A-4 | `LeaveOldRules` also works once the peers of the engine have started | It reads the list of before, which the backend keeps. Its comment says that no peer has started. After a commit peers have started when it runs, so this stays open until the test has run | An entry of the new engine stays beside the old rules | `TestRefusedFirstCommitGivesTheOldRulesBack`, with a tunnel that is up | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The wait removes the rules of a running engine | The new engine has a sign and no rules | The engine pauses the wait before it loads its backend, and waits for a removal that runs (AC-3) |
| R-2 | Rules stay after an accepted deletion, and a `discard` locks the operator out | `doctor-ipsec-old-rules-kept` | AC-2 and order 2 of AC-3. `sudo ze ipsec hold remove` with Ze stopped |
| R-3 | A commit never gets a receipt, and the rules of a deleted peer stay | A hold of a peer that is not configured | The next accepted commit ends all older ones |
| R-4 | The second event of an accepted transaction disturbs a subscriber | RADIUS accounting stops or goes on wrongly | `TestAcceptedNamesOlderCommits` runs with the RADIUS handler in place |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The traffic of a deleted tunnel is still dropped, or that of a refused commit leaves in the clear |
| How is it reverted? | `sudo ze ipsec hold remove` with Ze stopped, then a revert of the phase. Each phase is one revert |
| Who else touches this path? | `spec-refused-commit-changes-nothing` and its children (the order of apply and undo, and the configuration at Configure), `spec-ipsec-tunnel-traffic-never-in-clear` (its parts are rules like the holds), and `plan/post-release/features/spec-ipsec-refused-commit-restores-the-spd.md` (the undo inside one apply) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A commit that deletes `vpn ipsec` | → | The open commit, the `bye`, the wait | `test/ipsec/ipsec-deleted-and-accepted.ci` |
| A commit that deletes a peer, and that another plugin cannot apply | → | The open commit, the receipt | `refused-commit-never-clear` |

## Acceptance Criteria

"Dropped" means: the capture of the WAN shows no packet with an address of the protected networks outside ESP, and the sender gets no answer. "Refused" stands for two runs: another plugin cannot apply the commit, and the publication fails after every plugin applied.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A commit deletes a peer, or changes its selectors, and is refused | Its traffic is dropped or carried throughout, and the tunnel is back afterwards. The same commit accepted leaves no entry of the deleted peer, and the other tunnels lose no packet | What a new `bypass` of the refused commit passes until the earlier configuration is back |
| AC-2 | A commit deletes `vpn ipsec`, and is refused | As AC-1. The same commit accepted leaves no rule of Ze's IPsec, and the kernel forwards by default | After an accepted deletion the traffic passes, because no tunnel is configured. That holds for `commit confirmed` too, from the start of the trial |
| AC-3 | The three orders of "Two commits at once", with the real plugin server. In order 1, B accepted and B refused. In order 2, the publication of A fails before B is accepted, and after it. And A open, B refused at the publication, then A accepted, and in another run refused | Order 1: the rules stand until B is decided, and then AC-2 holds for B. Order 2: the kernel forwards by default and has no rule left once both have ended. Order 3: the same once B is undone. A open and B refused: no event says that A is accepted before it is, and once A is decided the rules are those of the configuration that runs | Where A and B are both refused, the traffic that Known Limitations names, until A is put back. Otherwise none: after each order the rules are those of the configuration that runs |
| AC-4 | A Ze was killed, and the next one starts without `vpn ipsec`. A commit then adds it, and is refused at a check, by another plugin and at the publication | Each old rule is in force again, and no rule of the refused commit is left. The same commit without old rules leaves no rule | The old SAs do not come back, so an old tunnel drops its traffic |
| AC-5 | Order 1, and A is accepted after `ike` has ended | The commit of A answers that it succeeded, with no error line | A plugin that crashed while A was open still makes A answer with an error |
| AC-6 | The kernel or VPP refuses a removal after an accepted deletion | The commit stays accepted. The log and `ze doctor` name the rules that are left, and the command that removes them | The rules that are left drop or pass as before |
| AC-7 | Ze is killed between the `bye` and the end of the commit | The traffic is dropped until the next Ze has applied the configuration that it starts with | The traffic of a tunnel that this configuration does not have |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Deletes a tunnel, and the commit is refused | Apply, the earlier configuration, tunnel | `refused-commit-never-clear` |
| 2 | Deletes `vpn ipsec` for good | Apply, `bye`, the wait, no rule | `ipsec-deleted-and-accepted` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestAcceptedNamesOlderCommits` (`internal/component/plugin/server`) | Order 2: the older open transaction is named, one that was put back is not, and RADIUS ignores a second event. A commit that is put back names its reverse transaction alone, and not an older open one | |
| `TestRemovedPluginOwesNoOlderReceipt` (`internal/component/plugin/server`) | AC-5, and that a crash stays an error. A plugin that refused its `bye` still owes its receipt. One case for `ownsInverse`: a plugin that restarted meanwhile is restored from its configuration, and not from a dead journal | |
| `TestWhatIKEHearsOfACommit` (`engine`, with the real plugin server) | A-1: the ten sequences | |
| `TestRulesGoWhenNoCommitIsOpen` (`engine`) | AC-1: one case for each row of "The open commits", for both backends | |
| `TestHowTheEngineEnds` (`engine`, exists) | The two meanings of the `bye` `removed` | |
| `TestDeletedIPsecLeavesNoRule` (`engine`, with the real plugin server) | AC-2 and AC-6 | |
| `TestDeletionRefusedAtThePublication` (`engine`, with the real plugin server) | AC-2, A-2, R-1: the rules stand at each step, and the new engine keeps its own | |
| `TestTwoOpenCommits` (`engine`, with the real plugin server) | AC-3, one case for each order and end | |
| `TestRefusedFirstCommitGivesTheOldRulesBack` (`engine`, integration, with the real plugin server) | AC-4, A-4 | |
| `TestKilledWhileADeletionIsOpen` (`engine`, integration) | AC-7 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| None | N/A | N/A | N/A | N/A: no numeric input |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-deleted-and-accepted` | `test/ipsec/ipsec-deleted-and-accepted.ci` | `vpn ipsec` is deleted, and the kernel has no rule of Ze after the commit | |

### Interop Tests (Scope: protocol)

No message on the wire changes. The proof is packets on a cable: a sender, a capture on the WAN, and a count of clear packets. The scenario is red before phase 2. It has another plugin that cannot apply the commit. The publication that fails is proven by the tests with the real plugin server.

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `refused-commit-never-clear` | `test/interop-ipsec/scenarios/` | strongSwan | AC-1, AC-2 on Linux, with `unmatched bypass` | |
| `planned-restart-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | What is built stays. Green before and after each phase | |

## Subsystems changed
- `internal/component/plugin/server` - the accepted event names older reloads, and a removed plugin owes them no receipt
- `internal/component/ike/engine` - the open commits, the `bye`, and the wait after a deletion

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No setting is added |
| YANG validation constraints | No | As above |
| YANG custom validators | No | As above |
| CLI commands/flags | No | None is added |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No setting |
| Functional test for new RPC/API | N-A | No RPC. The `.ci` file proves the commit |
| Pipe completeness | N-A | No command |
| Env var registration | No | None |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | No new code. `doctor-ipsec-old-rules-kept` for rules that stay after a deletion, `doctor-ipsec-spd-undo-incomplete` for a removal that is refused while the engine runs |
| Prometheus counters/metrics | No | The state of each tunnel has its metric |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ikev2-engine.md` |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/config/transaction-protocol.md`: what `(config, accepted)` names, and who owes a receipt |
| 9 | RFC behavior implemented, changed, or newly proven? | No | - |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: the new scenario |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See "Public Pages" |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-7-ikev2-engine.md`: the three rows on a refused commit in the table of moments, "What an end of the engine does with the rules", "The release of the old interface" |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The pages of rows 8 and 12. Run `./le spec citation anchors` at each phase |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No example changes |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | When tunnel traffic is dropped | 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md` | "Traffic of a tunnel that is down": what a refused commit does | 3 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/site-to-site-vpn/index.md` | To be read for what it says about a commit that is refused | 3 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: `grep -in ipsec` of the three pages finds no row on a refused commit | Nothing | - |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md` | It follows the guide | wiki sync |

## Design presentation

### What changes

When Ze refuses a commit that deletes or changes a tunnel, the traffic of that tunnel is dropped until the tunnel is back. Today it leaves in the clear. An accepted commit ends as before. Nothing in the configuration changes, and no message is new.

```text
you delete vpn ipsec
  every plugin applies   tunnels end, the rules stay and drop
  IPsec ends             the rules stay, and a small wait stays in Ze      NEW
  Ze publishes           accepted: the wait takes the rules out            NEW
                         refused:  the next IPsec takes the rules over, and the tunnels start
```

### Before and after

Two offices, 10.1.0.0/16 and 10.2.0.0/16, with `unmatched bypass`. Seen on the WAN cable:

| # | You do | Before | After |
|---|--------|--------|-------|
| 1 | You delete `vpn ipsec`, and Ze cannot store the configuration. So it refuses the commit | Clear packets `10.1.0.5 > 10.2.0.7` until the tunnel is back | Nothing |
| 2 | You delete the peer `branch`, and another part of the commit fails | The same | Nothing |
| 3 | After a crash, the old rules still drop the traffic of `branch`. You add `vpn ipsec`, and another part of the commit fails | The old rules are gone, and the traffic leaves in the clear | The old rules drop on |
| 4 | You delete `vpn ipsec`, and the commit is accepted | The rules are gone | The same |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Decide by what the engine heard last | With two commits open, the receipt of the one says nothing about the other. This was the design that the judge refused |
| The plugin server ends a deleted plugin only after the commit is accepted | It changes the order for every plugin, and a plugin that takes the name of a deleted one has to wait |
| A new reason of the `bye` for a commit that is refused | The engine can tell it from the open commits, so no plugin has to learn a word |
| The wait takes any later acceptance for its own | A commit that no plugin reads has no transaction, so no acceptance would come |
| One record of open commits in the SDK, for VRRP and IPsec | Two users share about twenty lines, and keep different things with each commit. A third one is the reason to share |

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

Each phase lands alone, with its pages.

1. **Phase: The plugin server.** The three changes. Tests: `TestAcceptedNamesOlderCommits`, `TestRemovedPluginOwesNoOlderReceipt`, `TestWhatIKEHearsOfACommit`. AC-5. Small: two functions.
2. **Phase: The open commits.** The engine answers receipts, and no rule goes while a commit is open. Tests: `TestRulesGoWhenNoCommitIsOpen`, `refused-commit-never-clear`. AC-1, and AC-2 where another plugin refuses. Medium: the handlers of `register.go` and the moments in `apply.go`.
3. **Phase: The `bye` and the wait.** Tests: the other ones with the real plugin server, `TestHowTheEngineEnds`, `ipsec-deleted-and-accepted`. AC-2, AC-3, AC-4, AC-6, AC-7. The largest: `rulesAtEnd`, and one new file for the wait.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Correctness | No path removes a rule while a commit is open. Look for each caller of the removal |
| Order in time | The engine pauses the wait before it loads its backend |
| Goroutine | The wait has one worker, and it ends with the wait and with the daemon |
| Stale comments | `engine_end.go`, `apply.go`, `register.go` and `RulesLeaver` say today what this changes |
| Fail open | Each early return between the `bye` and the wait |

A sequence that `TestWhatIKEHearsOfACommit` shows in another order sends the `bye` table back to design.

## Known Limitations
- **No engine and no wait.** When `ike` has crashed or is disabled, and the operator then deletes `vpn ipsec`, nobody is there to take the rules out. They stay and drop. `ze doctor` reports them (`doctor-ipsec-old-rules-kept`), and `sudo ze ipsec hold remove` removes them, on VPP a restart of VPP. Thomas chose that for rules that no IPsec uses ("1 A", `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "Rules that no IPsec of this ze uses"). He was asked about VPP after a start, so it covers this case by analogy.
- **A tunnel with no hold** has none during a refused commit either: an unnamed one, one in transport mode, and on VPP each one until phase 4 of `spec-ipsec-tunnel-traffic-never-in-clear`.
- **Two open commits that both fail at the publication.** When B is put back while A is open, the rules that only A removes go then. If A is refused too, that traffic leaves in the clear until A is put back. That is a defect by the ruling. It needs two failed publications, and one full disk fails both.
- **A commit that changes `vpn ipsec backend`** takes the rules of the old backend out at once. `spec-ipsec-holds-before-the-interfaces` owns it.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 5 | `unmatched discard`: a packet that matches no entry is discarded, also while a deletion is open | `unmatched bypass` passes what no tunnel names | `TestRulesGoWhenNoCommitIsOpen` | `refused-commit-never-clear` |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-7 demonstrated, and every user story has a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run by the main thread: `./le test unit pkg path ./internal/component/ike/engine/`, `./le test unit pkg path ./internal/component/plugin/server/`, and `./le test integration` with `interop-ipsec`
- [ ] Integration and Documentation checklists answered with evidence, and `ai/rules/quality.md` satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests: N-A, no numeric input

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it, with a clean `/ze-review` gate
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-ipsec-refused-commits-keep-the-rules.md` only, in the same `./le commit create` script

## Review Gate

### Run 1
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
