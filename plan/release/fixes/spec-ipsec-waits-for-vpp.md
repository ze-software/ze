# Spec: ipsec-waits-for-vpp

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | An IPsec router that loses VPP at boot also loses SSH: ze exits, and systemd starts it again for ever |
| RFC gaps | - |
| Depends | `spec-ipsec-vpp-final-entry-before-bind` |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Ze is designed to run on without VPP. When VPP's first start is refused (the host forbids memory files, has too little memory, or lacks a module), when a VPP that is not Ze's answers on the socket, or when an old VPP stays silent, the vpp plugin reports that it started, and it tries again by itself.

With `vpn ipsec backend vpp`, ze exits instead. The ike plugin gets its configuration, finds no connection to VPP, loads no dataplane, and refuses the configuration. That refusal ends the daemon with `config-path plugin startup failed`. SSH goes with it, and systemd starts ze again for ever. Two runs on real VPP v26.06 on 1 January 2027 showed it (reported by the main session). The code path below was read for this spec.

In the healthy case nothing is wrong: the plugin tiers start ike after VPP has connected.

**Goal:** ze stays up, IPsec waits for VPP and says so everywhere an operator looks, and IPsec starts by itself when VPP connects.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - process boundary, registration, compile tags
  → Constraint: `internal/component/ike/dataplane` is ungated, so the new answer is declared there and the VPP file returns it under `ze_vpp`.
- [ ] `docs/architecture/core-design.md` - section "Plugin failure decisions" and the Design decisions
  → Decision: "Ze always starts" covers the additional services. IPsec is one (`config.RegisterServiceBlock` for `vpn/ipsec`). A failed config-path plugin still fails the start, so ike itself must not fail here.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - backend selection, startup order, reload, rollback, shutdown
  → Constraint: every writer of the engine state holds `applyMu`. Peers start in `OnAllPluginsReady` and not in the configure step.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - read in part: the Facts, the VPP recovery and the SPD lifetime
  → Constraint: an interface with no bound SPD judges no packet in VPP.
- [ ] `docs/architecture/ike/ipsec-10-cli-diag.md` - what show, clear and health answer with no engine
  → Constraint: no engine is a refusal, never an empty SA list. `status` and `summary` answer `engine-running: false` with zero counts.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - "Startup ordering": the rule for a VPP that is not connected
  → Decision: answer at once, record, report as pending, apply when VPP connects. Waiting in the apply was removed from firewall and traffic in `c6aeda4bfd`.
- [ ] `docs/architecture/vpp-direct-start.md` - when ze runs without VPP, and when VPP outlives ze
  → Constraint: under systemd VPP runs on when ze stops, and the next ze adopts it.
- [ ] `plan/journal/plugin-startup-barrier-deadlock.md` - the waits and engine calls inside the startup handshake
  → Constraint: a config callback that runs inside the handshake may compute and store. It may not call the engine (row of 2026-09-06).

### RFC Summaries
- [ ] `standards/rfc/short/rfc4301.md` - `RFC4301-4.4.1-2`, `RFC4301-5-1`
  → Constraint: the SPD must be consulted for all traffic that crosses the IPsec boundary, and a packet that no policy matches must be discarded. "Traffic in the clear", below, says what holds today.

**Key insights:**
- The start fails on one answer only: no dataplane loaded. With a dataplane, a start on VPP records each refusal and goes on.
- The engine state with no backend loaded already exists: a load failure leaves `loadedBackend` empty, and the reload path handles that value.
- The commit check also refuses while VPP is away, because it asks the dataplane that is not loaded.

## Current Behavior (MANDATORY)

**Source files read:** (`internal/component/ike` as it stands in the working tree, with the uncommitted edits of the spec this one depends on)
- [ ] `internal/component/ike/engine/register.go` - `runEngine`: `OnConfigure` parses, calls `ensureInitialized`, which logs a failed `dataplane.Load` at Warn and carries on, then calls `applyConfig` with the startup phase and returns its error
- [ ] `internal/component/ike/engine/apply.go` - `applyConfigLocked` calls `assertUnmatched`, which answers `errUnmatchedNoDataplane` even at a start. `applyReloadWithBackendSwitch` tears the running backend down before it loads the wanted one. `shutdown` and `releaseSPD` end the engine
- [ ] `internal/component/ike/engine/unmatched.go` - `errUnmatchedNoDataplane`, `verifyUnmatchedEnforceable`, `installUnmatchedAtStart`
- [ ] `internal/component/ike/engine/config_verify_commit.go` - `verifyIPsecCommit` asks the loaded dataplane, and refuses `unmatched discard` when none is loaded. `verifyStaticBackendCapabilities` judges a backend that is not loaded
- [ ] `internal/component/ike/engine/dynamic_wan.go` - `addressWorker`, `followAddress`: one goroutine, writes under `applyMu`
- [ ] `internal/component/ike/engine/health.go` - no engine is down. An engine with no active peer is healthy, "no peers configured"
- [ ] `internal/component/ike/engine/doctor_runtime.go` - runtime checks that the running engine answers
- [ ] `internal/component/ike/cmd/show_ipsec.go` - the refusal without an engine, `status` and `summary`
- [ ] `internal/component/ike/dataplane/dataplane.go`, `vpp.go`, `vpp_policy.go`, `vpp_restored.go` - `Load`, `newVPPBackend`, `BindPolicyInterface`, `Close`, `removeInstalled`, the backend's own follower
- [ ] `internal/component/vpp/conn.go` - `NewChannel` answers `vpp: not connected`
- [ ] `internal/component/iface/restored.go` - `FollowDataplaneRestored`
- [ ] `internal/component/traffic/register.go`, `reapply.go`, `internal/component/firewall/reapply.go` - the pending state of the two siblings
- [ ] `internal/component/vpp/link_hold.go`, `link_hold_release.go`, `startup_feature.go` - who holds links down
- [ ] `internal/plugins/ospf/ipsec_install.go` - `defaultDataplaneSource` loads the `kernel` dataplane when none is active

**Behavior to preserve:**
- A start where VPP is connected: same calls, same order, same log lines.
- Every other load failure still refuses the start.
- The kernel backend, in every path.
- A running IPsec whose VPP restarts or is lost: the backend's own recovery owns it.
- `engine-running: false` with zero counts in `status` and `summary` while no tunnel can run.

**Behavior to change:**
- A start, a commit, a rollback and a stop while VPP is not connected (table "The rules").
- What show, clear, health and the doctor say during that time.

### Traffic in the clear

What RFC 4301 asks: Section 4.4.1 says that the SPD "must be consulted during the processing of all traffic (inbound and outbound), including traffic not protected by IPsec, that traverses the IPsec boundary". Section 5 says "If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded."

| Question | Answer, by reading |
|----------|--------------------|
| Can traffic pass in the clear between the connection and the bind? | Yes. The interface pass sets the links up and signals the followers only when it ends. The static routes and IPsec follow the same signal, in no order. VPP judges no packet on an interface with no SPD, so a packet for a protected prefix leaves by any route that takes it, a default route included |
| Is that new? | No. The healthy boot has the same window: the interfaces come up before ike is configured |
| What holds links down today? | `LinkHold`, for the VPP firewall only. `firewall-acl` is the one startup feature with a `StartupLinkHold`. With that firewall, a link waits for its ACLs and not for the SPD |
| Can a second holder register? | Not as it stands. `LinkHold` keeps one `filtered` mark for each link, so the first holder that marks a link releases it for all |
| What does this spec do about it? | It keeps the window as short as in the healthy boot: the SPD is bound with its final entries in the first pass after the interface pass, before any IKE socket opens. It does not close the window. See Known Limitations |
| What does `spec-ipsec-vpp-final-entry-before-bind` do? | It makes sure that the SPD holds its final entry when it is bound. This spec calls that bind and adds none of its own, so it waits for that spec |

### What a normal stop leaves in VPP

Read, not run. This is a fact about today's code, and another defect than the one of this spec.

| Step | Producer | Effect |
|------|----------|--------|
| 1 | `ikeEngineState.shutdown`, `stopAllPeers` | Every Child SA and its PROTECT entries go |
| 2 | `ikeEngineState.releaseSPD`, `removeUnmatchedWithAction` | The operator's entries go, then the final entry |
| 3 | `dataplane.CloseBackend`, `vppBackend.Close`, `removeInstalled`, `unbindSPD` | The SPD leaves the WAN interface and is deleted |
| 4 | `vppBackendImpl.Close` in `internal/plugins/iface/vpp/ifacevpp.go` | Closes its channel. The links stay up |
| 5 | `fib-vpp` at a stop | No flush: "A VPP that runs on without Ze keeps its FIB" (`docs/architecture/fib/fib-vpp-route-ownership.md`) |
| 6 | `endVPPLeftByManager` in `internal/component/vpp/runningvpp.go`, since eee697bec2 | VPP ends too, with systemd and without. Only a planned restart (`ze request restart`) under systemd leaves it running |

So after a stop nothing forwards, apart from the moment between step 3 and step 6. During a planned restart under systemd VPP goes on forwarding with no SPD. A packet for a protected prefix leaves in the clear when a route takes it, until the next ze binds its SPD. When that ze waits for a silent VPP, the window lasts as long as that wait. The release at a stop is an owner decision of 2026-10-20 (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`), and `docs/guide/ipsec.md` describes its effect for the Linux kernel. Known Limitations says where this goes.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Not-ready answer of a backend | `firewall.ErrBackendNotReady`, `traffic.ErrBackendNotReady`, `iface.ErrBackendNotReady` | The backend answers at once, the component records the configuration | Extends the pattern: `internal/component/ike/dataplane` gets the same sentinel. The load answers it, because that is where the IPsec backend meets the connection |
| Recorded configuration with a pending finding | `internal/component/traffic/register.go` `OnConfigure`, `raisePendingTraffic` | Stores the configuration as active, raises `doctor-traffic-pending`, answers success | Extends the pattern to ike |
| Signal that VPP is connected and the interface pass has run | `iface.FollowDataplaneRestored` | One worker for each follower, requests coalesce | Extends: one more follower, alive only while IPsec waits |
| Recovery of a loaded VPP backend | `vppBackend.AttachEventBus`, `onDataplaneRestored` | Replays what the backend already holds after a restart or an adoption | Does not apply while IPsec waits: no backend exists. It takes over once the backend is loaded |
| Start rules for the SPD | `applyConfigLocked` with the startup phase, `installUnmatchedAtStart`, `applyPolicyInterface` | Installs what it can, records the rest, never refuses | Extends: the apply after the wait runs under the same rules |
| Deferred start of the peers | `startupCfg`, `OnAllPluginsReady` in `register.go` | Peers start when all plugins are ready | Extends: the engine remembers that this moment has passed |
| Check of a commit against a backend that is not loaded | `verifyStaticBackendCapabilities` | Used by `ze config validate` and by a switch | Extends: also used while IPsec waits |
| Switch of the backend | `applyReloadWithBackendSwitch`, `restoreBackendLocked` | Tears down, loads, applies, restores on failure | Extends: it can start from a waiting configuration and puts it back |
| Runtime doctor checks | `engineDoctorChecks` | The running engine answers them | Extends: one more check |
| Links that wait for a filter | `vpp.LinkHold`, `StartupLinkHold` | Holds links for the VPP firewall | Does not apply here: it has one mark for each link, so a second holder needs its own design |
| A wait inside the configure step | `waitConnector`, deleted in `c6aeda4bfd` | Nothing, it is gone | Does not apply: see Alternatives set aside |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | covering door | "Always-on code MUST NOT import a gated package." | agrees | The sentinel is declared in the ungated dataplane package, and the VPP file answers it |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/engine` | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | The waiting state is memory of the daemon, which show, clear, health and the doctor read |
| `docs/architecture/ike/ipsec-10-cli-diag.md` | Decisions | `internal/component/ike/cmd` | "a configured engine that does not run reads down." | agrees | The health row is down while IPsec waits, with the reason |
| `docs/architecture/ike/ipsec-10-cli-diag.md` | Decisions | `internal/component/ike/cmd` | "A stopped IKEv2 engine is an operator error, never an empty SA table." | agrees | The refusal stays. Its text names the wait |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Startup ordering | added: the rule this spec follows | "is not connected does not refuse the apply and does not wait under" | agrees | IPsec gets the same rule |
| `docs/architecture/vpp-direct-start.md` | When a ze finds its VPP running | added: when ze starts without VPP | "Then `ze` starts without VPP, and the manager" | agrees | With this spec that is also true with `vpn ipsec` |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The sweep | added: what a stop of ze leaves | "VPP keeps its FIB when Ze stops, and `fib-vpp` does not flush on stop" | agrees | The reason why a VPP without an SPD forwards after a stop |
| `docs/guide/ipsec.md` | The catch-all entry | `internal/component/ike/engine` | "Refused at commit, and a start fails: the configure step returns the error" | departs | True for a load that fails for another reason. A VPP that is not connected gets a row of its own: accepted, and it waits |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Decisions | `internal/component/ike/engine` | "and a start with no dataplane loaded is still" | departs | The page goes on: "refused, because nothing can hold any entry." For a VPP that is not connected the start is accepted, IPsec waits, and nothing of it runs. Any other load failure still refuses the start |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike/engine` | "Only a start with no dataplane loaded is" | departs | The page goes on: "refused." The same change, and a commit during the wait is judged by the declared abilities of `vpp`, where the page says that `unmatched discard` is refused with no dataplane loaded |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Decisions | `internal/component/ike/dataplane` | "step loads the kernel backend only when none is active, so OSPFv3 never replaces" | departs | While IPsec waits, none is active, and OSPFv3 still loads no kernel backend. The aim of the sentence holds: OSPFv3 takes no place that is IPsec's |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | derived | "[RFC4301-5-1] [MUST] If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded (§5)" | agrees | The bind comes first, with the final entries in the SPD, before any IKE socket opens. The gap that this row records for a VPP interface before its bind stays open and is not made longer than at a healthy boot ("Traffic in the clear", Known Limitations) |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route " | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4. Thomas cho" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang we pre-compiled and che" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first " | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventio" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X (the BFD timers or the BFD" | agrees | No setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them t" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes:" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin). It does " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission, the one typing th" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offer" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first: `show sessions`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`policy { address-group <name> }` is Ze's one named list of addr" | agrees | The same parser resolves the groups while IPsec waits |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an emp" | agrees | The commit check still refuses it while IPsec waits |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list and mea" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list is the litera" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule naming a group th" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by `@name` lives unde" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members. W" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address of the table’s family is refuse" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service `allow-from` and" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access. This app" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing se" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root against data-plane pruning at s" | agrees | Nothing is pruned: the configuration waits whole |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks before setting an" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source among `cidr`," | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group `url` accepts HTTP and HTTPS without a scheme w" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier for the complement of " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 row above is narrowed under the Linux `nf_tables`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Add `external` as a 6th mutually exclusive firewall-augmented me" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When the same YANG structure or type is needed in two places, fa" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use `tcp-mss` for the fixed MSS in firewall and policy routing r" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every service that contacts a configured server states the sourc" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The source address of the row above is set on each server, not o" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Ze has no built-in server. It contacts no outside service, a DNS" | agrees | A waiting IPsec contacts nobody |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rul" | agrees | The same parser and the same plan hold such a peer after the wait |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Completion lists the well-known public DNS servers (Google, Clou" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "outbound `source-address` also accepts `listener` to send from the listener's binding address" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 `policy` root protection row above stands with th" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The shared draft of the session editor keeps the full text of ev" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Pending changes carry no numbers: a change is new when its line " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant, or a commit would o" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again shows as two pending " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague had saved an edit," | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`discard saved all` clears a shared draft that Ze cannot read. I" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`discard force <path>` confirms a discard that Ze stopped. Thoma" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes with the current one saves the d" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config starts ea" | agrees | `ze config validate` is unchanged |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries or `none` wi" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue over" | agrees | The follower asks VPP again after each signal, so signals that coalesce lose nothing |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency edge loads (o" | agrees | The configuration names `vpn`, so ike stays fail-closed for a real failure. A wait is no failure |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry. This " | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group share its" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address on each successfu" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed under the Linux" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts " | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only t" | agrees | The check of the planes runs before ike sees the configuration, and is unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon " | agrees | Unchanged, as above |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides whethe" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs, `kernel` " | agrees | A wait for `vpp` never falls back to `kernel` |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export " | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one un" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | IPsec is such a service. Today it breaks this row. The service now stays down, is logged under a code and is reported with its fix |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional service" | agrees | IPsec is not on the list of essential services, so it must not hold the boot |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No declaration changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at boot, ze" | agrees | ike does not fail here, so no recovery mode is needed |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling. This supersedes both plug" | agrees | The failure handling is unchanged. Only what counts as a failure of ike changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two reactor commands that write to a peer's session under th" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour who" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` i" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization p" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze accepts by default a second BGP session whose neighbor presen" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze never starts with a policy route (`policy route`) left out be" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two 2026-11-26 and 2026-11-29 rows above stand with the earl" | agrees | The configuration text is not refused, so no earlier one runs. A plugin that fails still stops the start |
| `docs/architecture/core-design.md` | Design decisions | derived | "By default a long-lived stale route is to be withheld from every" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configure step of the ike plugin, a commit, a rollback, or a stop.
- The signal of `iface.FollowDataplaneRestored`.

### Transformation Path
1. The configure step parses the configuration and asks for the backend, as today.
2. The VPP backend answers that VPP is not connected. The engine keeps the whole configuration as owed, subscribes to the signal, and asks once more, because VPP can connect between the first question and the subscription.
3. Still not connected: the engine is waiting. It opens no socket, starts no peer and answers success.
4. The signal arrives. Under `applyMu` the engine loads the backend, attaches it to the event bus, and applies the owed configuration under the rules of a start: the final entries, the bind, the other entries, the sockets, and then the peers.
5. The engine ends its own subscription. From there the follower of the backend serves every later signal.

### The rules

"Waiting" is: `vpn ipsec` is configured for a backend whose dataplane is not connected, and no backend is loaded.

| State | Event | What ze does |
|-------|-------|--------------|
| Start | The backend loads | As today |
| Start | The dataplane is not connected | Waiting. The start goes on |
| Start | The load fails for any other reason | The start is refused, as today |
| Waiting | A signal, and the backend loads | Applies the owed configuration, clears the finding, starts the peers. When not all plugins are ready yet, the peers start at that moment, as at any start |
| Waiting | A signal, and the dataplane is not connected (it connected and was lost again) | Stays waiting, and writes no second log line |
| Waiting | A signal, and the load fails for another reason | Stays waiting, logs each cause once at Error, and puts the cause in the finding. It tries again at the next signal and at the next commit that reaches ike |
| Waiting | A commit that keeps `backend vpp` | Judged by the declared abilities of the backend, as `ze config validate` does. Accepted: it replaces the owed configuration, and the commit succeeds without a wait. Refused: the owed configuration stays |
| Waiting | A commit that removes `vpn ipsec` | Nothing is owed any more. No backend is loaded, the subscription ends, the finding clears |
| Waiting | A commit to `backend kernel` | Loads the kernel backend, applies, starts the peers, clears the finding. When that fails, the commit is refused and the configuration of before is owed again |
| Waiting | The rollback of a commit | The configuration of before that commit is owed again, or nothing when it had no `vpn ipsec` |
| Waiting | VPP connects while a commit runs | One of the two comes first under `applyMu`. Both orders end with the committed configuration applied |
| Waiting | ze stops, or the ike plugin restarts | The subscription ends first and its worker is waited for, without holding `applyMu`. Nothing is applied or removed, and the finding clears |
| Running on `kernel` | A commit to `backend vpp` while VPP is not connected | Refused, and the running tunnels are not touched. Ze asks for the connection before it stops anything |
| Running on `vpp` | VPP restarts or is lost | As today: the recovery of the backend |
| Waiting | While IPsec waits, OSPFv3 asks for the kernel dataplane | It gets the answer that the dataplane is not ready, and no backend is loaded. An OSPFv3 interface with an `ipsec` block stays down and says why, as beside a connected VPP. One without that block opens, with the Warn line it has today when it cannot look for old entries. When the wait ends, OSPFv3 gets its answer as today |
| No backend of IPsec is loaded | OSPFv3 loaded the kernel backend first, and a commit then adds `vpn ipsec backend vpp` | When that backend holds no entry, it is closed and replaced, and nothing is lost. When it holds entries of OSPFv3, it is not replaced: with VPP connected the commit is refused, and while IPsec waits it stays waiting. Both name OSPFv3 and the fix |

IPsec is waiting because of the answer of its own load, and never because "no dataplane is active". The active one can be the kernel backend that OSPFv3 loaded. So nothing that serves a wait reads `dataplane.Get()`: the check of a commit uses the declared abilities, and no entry of IPsec goes into that kernel backend.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ dataplane package | `dataplane.Load` answers an error that wraps the new sentinel | No |
| Interface component → engine | `iface.FollowDataplaneRestored`, in the daemon | No |
| Engine → daemon | Runtime doctor check, and the plugin's `report-issue` request after the startup handshake | No |

### Changed-Wire Census

One answer gets one more key: `show vpn ipsec | status` and `| summary` carry `waiting-for` while IPsec waits. Nothing else changes: no protocol message, no VPP message, no YANG, no plugin request.

**Search evidence:** searched `engine-running` in `internal`, `pkg`, `cmd`, `test`, `docs` and `website` on 2027-01-01. Positive control: the writer `showVPNIPsecStatus` is found by the same term. `internal/test/runner/engine_steps_test.go` uses the word in made-up answers and reads none.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| JSON of the status and summary views | writer | `internal/component/ike/cmd/show_ipsec.go`, `showVPNIPsecStatus` | Builds the map with `engine-running`, `configured-peers`, `active-ike-sas`, `established-sas` | Adds `waiting-for` with the value `vpp`, only while IPsec waits. The other keys and values stay |
| JSON of the status and summary views | writer | `internal/component/ike/cmd/show_ipsec.go`, `showVPNIPsecSummary` | The same, and `child-sas` | The same |
| JSON of the status and summary views | reader | `internal/le/site/terminaldemo/validate_topic_ipsec.go`, `checkTopicIPsecAbsentStatus` | Needs `engine-running` and `active-ike-sas`; a key it does not know changes nothing | Preserved: both keys stay |
| JSON of the status and summary views | reader | Operators and API clients outside the repository | The command registry serves it on every interface | A new key, only while IPsec waits. Ze is not released |

### Integration Points
- `dataplane.Load` and `newVPPBackend` - answer "not connected" as a value that the engine can tell apart.
- `OnConfigure`, `verifyIPsecCommit`, `applyReloadWithBackendSwitch`, `ikeConfigStaging` - follow "The rules".
- `checkIPsecHealth`, `engineDoctorChecks`, `showVPNIPsecAllSAs`, `showVPNIPsecPeerDetail`, `showVPNIPsecStatus`, `showVPNIPsecSummary`, `TerminateAllSAs`, `TerminatePeerSA` - read the waiting state.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The apply after the wait is `applyConfigLocked`, the one apply |
| No unintended coupling (components stay isolated) | Yes | The engine knows a sentinel and a backend name. It imports no VPP package |
| No duplicated functionality (extends existing, does not recreate) | Yes | One follower of an existing signal. No timer and no poll |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | One entry in `engineDoctorChecks`, one code registered by its package |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Read `engineDoctorChecks`, and the calls of `RegisterFailures` and `RegisterCapabilities`. The texts take the backend name from the configuration, so the engine holds no new literal `vpp` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The signal comes after every first connection of a VPP that was refused, foreign or silent at boot | The comment of `FollowDataplaneRestored`, and `reconcileOnVPPConnectedWith` in the interface component, which notifies after its pass | IPsec would wait for ever | `bundle-memory-forbidden-ipsec.ci`, and the run on real VPP | unvalidated |
| A-2 | With a VPP dataplane loaded, an apply under the start rules returns no error | Read: `assertUnmatched` answers only a missing dataplane there, and VPP has no override guard to attach | The late apply needs a rule for a refusal: stay waiting with that cause | `TestOwedApplyFollowsTheStartRules` | unvalidated |
| A-3 | The declared abilities of `vpp` cover what the live check of a commit would refuse | `register_vpp.go` declares them, and `verifyIPsecCommit` uses them for a switch | A commit is accepted that VPP then refuses, and the finding says it late | `TestCommitWhileWaitingIsJudged` compares both on one set of configurations | unvalidated |
| A-4 | The test stand-in for VPP serves the IPsec messages in the memory-start rig | `internal/test/vppstub/vppstub_ipsec_pppoe_vrrp.go` handles the SPD and SAD messages | The functional test needs more work in the stand-in | The functional test itself | unvalidated |
| A-5 | OSPFv3 can load the kernel dataplane while IPsec waits, and a late load of VPP would replace it | Read on 2027-01-01. `defaultDataplaneSource` calls `GetOrLoad("kernel")` each time an OSPFv3 interface opens, also without an `ipsec` block (`freeOfLeftovers`), and OSPF has no check for the data plane. It opens its interfaces in `OnRoutingActivate`, after every configure step, so during the wait. `Load` then replaces the active backend and closes nothing | The rules "While IPsec waits, OSPFv3 …" and "OSPFv3 loaded the kernel backend first" would have no case | `TestOSPFDoesNotTakeThePlaceOfAWaitingBackend`, `TestLoadDoesNotReplaceABackendWithEntriesOfAnother` | confirmed by reading |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | VPP connects between the first question and the subscription, and nobody hears it | IPsec waits beside a connected VPP | Subscribe first, then ask once more (AC-3) |
| R-2 | The stop waits for the follower's worker while that worker waits for `applyMu` | The stop hangs | The stop ends the subscription and waits without holding `applyMu`. The worker ends its own subscription without waiting for itself |
| R-3 | The finding is sent to the daemon from inside the startup handshake, which refuses the start | `expected ready, got` in the log | The configure step stores the state only. The request goes out after the handshake (AC-5) |
| R-4 | The WAN interface does not exist yet when the second question succeeds at once | A finding about the WAN interface at boot that clears by itself | As at a healthy start: `retryPolicyInterface` binds when the interface appears |
| R-5 | The parts of the waiting state are read at different times, so a command says "waiting" for an IPsec that runs | A flapping answer | One atomic value holds the state, set and cleared under `applyMu`. Readers ask it only when no SA table is published |
| R-6 | The edits collide with the uncommitted edits of `spec-ipsec-vpp-final-entry-before-bind` | A conflict in `apply.go`, `register.go`, `vpp.go` | This spec starts after that one has landed |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | IPsec on VPP does not start after a late connection, or a commit reports success for a configuration that never runs |
| How is it reverted? | One commit. No configuration changes form |
| Who else touches this path? | `spec-ipsec-vpp-final-entry-before-bind` in the same files, `spec-vpp-runs-from-the-ze-binary` in the VPP plugin |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with `vpn ipsec backend vpp` on a host that forbids programs in memory | → | The configure step, the waiting state, the apply after the signal | `test/vpp/bundle-memory-forbidden-ipsec.ci` |
| A commit while IPsec waits | → | `verifyIPsecCommit`, the owed configuration | `test/vpp/bundle-memory-forbidden-ipsec.ci`, `TestCommitWhileWaitingIsJudged` |
| `ze show vpn ipsec`, `ze show doctor`, `ze show health` | → | The reader of the waiting state | `test/vpp/bundle-memory-forbidden-ipsec.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | ze starts with `vpn ipsec backend vpp` and VPP's first start is refused | ze reaches `Ze running.` and still runs 30 seconds later with the same PID. SSH and the other plugins serve. The log holds one Warn line with `doctor-ipsec-pending` | A start that fails for another load error still ends ze, because nothing would ever repair it by itself |
| AC-2 | The same, with a foreign VPP on the socket, and with an old VPP that stays silent | The same as AC-1. The foreign VPP receives no IPsec message | The VPP plugin's own messages to an old VPP of Ze, which it must settle |
| AC-3 | VPP connects at any moment: before the first question, between it and the subscription, or later | The owed configuration is applied, without a commit and without a restart of ze. VPP holds one SPD of Ze | A later reconnect replays through the backend, as today |
| AC-4 | VPP connects after a wait | VPP receives the SPD, the IKE bypass entries and the final entries, then the bind. IKE sockets open after the bind was tried, and the first IKE packet leaves after that. The tunnel comes up | A final entry that VPP refuses is recorded and the bind goes on, by the start rule of the other spec |
| AC-5 | IPsec waits | `ze show doctor` and `ze show warnings` name `doctor-ipsec-pending`, with the number of peers, and VPP's own finding stands beside it with the cause. `doctor-ipsec-pending` clears when the configuration is applied | VPP's own findings, which say why VPP is away |
| AC-6 | `show vpn ipsec`, `show vpn ipsec \| limit peer <name>`, `clear vpn ipsec sa all` and `clear vpn ipsec sa peer <name>` while IPsec waits | Each is refused with the text "IPsec waits for VPP", the reason, and a command to run. `\| status` and `\| summary` answer `engine-running: false`, zero counts and `waiting-for: vpp` | The text "ipsec engine not running" for an engine that is absent for another reason |
| AC-7 | The health check while IPsec waits | The row `ipsec` is down with the text `waiting for vpp, no tunnel runs` | No row when the configuration holds no `vpn`, as today |
| AC-8 | A commit that changes a peer while IPsec waits | It succeeds without waiting for VPP. After VPP connects, the changed peer runs, and the former one never sent a packet | A commit that the declared abilities of `vpp` refuse, such as a missing `vpn ipsec interface`, is refused with today's text |
| AC-9 | A commit that removes `vpn ipsec` while IPsec waits | It succeeds, the finding clears, and VPP receives no IPsec message when it connects | VPP itself may still connect: another block can need it |
| AC-10 | A commit to the kernel planes while IPsec waits | The tunnels come up on the kernel, the finding clears, and a later connection of VPP changes nothing in IPsec | The refusal of a commit that leaves the planes mixed, which is made before ike is asked |
| AC-11 | A commit is accepted by ike while it waits, and another participant refuses it | The rollback owes the configuration of before. After VPP connects, that one runs | None: two owed configurations would be a defect |
| AC-12 | A commit to `backend vpp` while the kernel tunnels run and VPP is not connected | It is refused with the reason and the fix. Every tunnel keeps its SAs, and no Delete leaves | A commit that starts VPP itself and finds it connected goes on as today |
| AC-13 | ze stops while IPsec waits, also at the moment VPP connects | ze ends within its normal stop time. VPP holds no SPD and no SA of this ze | None: an entry left behind would have no owner |
| AC-14 | VPP connects, and the load fails for a reason other than "not connected" | ze stays up. The log holds one Error line for each cause. The finding holds the cause, and the next signal or commit tries again | The wait goes on, because ending ze would take SSH away |
| AC-16 | An OSPFv3 interface opens while IPsec waits, and VPP connects later | No kernel backend is loaded, and the kernel holds no SPD entry of IPsec. IPsec starts on VPP as in AC-3. An interface with an `ipsec` block is down with the reason, and one without it runs | The sockets of OSPF, which are not IPsec's |
| AC-17 | OSPFv3 protects an interface with the kernel dataplane, and a commit adds `vpn ipsec backend vpp` | With VPP connected the commit is refused, and while VPP is away the finding holds the cause. Both name OSPFv3 and the fix. The entries of OSPFv3 stay in the kernel, and its adjacencies stay up | The entries of OSPFv3: they protect a running protocol |
| AC-15 | ze starts with VPP connected, and with `backend kernel` | The order of messages, log lines and sockets is the one of before this work | None: these paths must not change |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Boots a router with IPsec on VPP on a host that forbids programs in memory, logs in, reads `ze show doctor`, runs the printed command | configure step, waiting state, doctor, VPP's next try, signal, apply, peers | `test/vpp/bundle-memory-forbidden-ipsec.ci` |
| 2 | Corrects a peer while VPP is away | commit check, owed configuration, apply | `test/vpp/bundle-memory-forbidden-ipsec.ci` |
| 3 | Gives up on VPP and commits the kernel planes | commit check, switch from the waiting state | `TestSwitchToKernelWhileWaiting` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestVPPLoadWithoutAConnectionIsNotReady` (`dataplane`) | No connector and a connector without a connection answer the sentinel. A channel that fails on a live connection does not | |
| `TestStartWaitsForTheDataplane` (`engine`) | AC-1, AC-2: the configure step answers success, opens no socket and starts no peer | |
| `TestStartStillRefusesAnotherLoadFailure` (`engine`) | AC-1, the survivor | |
| `TestConnectionBesideTheSubscriptionIsNotMissed` (`engine`) | AC-3: the fake connects between the two questions | |
| `TestOwedApplyFollowsTheStartRules` (`engine`) | AC-4, A-2: order of final entries, bind, sockets, peers, before and after all plugins are ready | |
| `TestCommitWhileWaitingIsJudged` (`engine`) | AC-8, A-3 | |
| `TestRemovedWhileWaitingOwesNothing` (`engine`) | AC-9 | |
| `TestSwitchToKernelWhileWaiting` (`engine`) | AC-10, and the refused switch that owes the former configuration again | |
| `TestRollbackWhileWaitingOwesThePrevious` (`engine`) | AC-11 | |
| `TestSwitchToADataplaneThatIsAwayKeepsTheTunnels` (`engine`) | AC-12 | |
| `TestStopWhileWaiting` (`engine`, under the race detector) | AC-13: a stop beside a signal | |
| `TestLateLoadFailureKeepsWaiting` (`engine`) | AC-14 | |
| `TestHealthWhileWaiting` (`engine`) | AC-7 | |
| `TestPendingFindingIsSentAfterTheHandshake` (`engine`) | AC-5, R-3 | |
| `TestShowAndClearWhileWaiting` (`cmd`) | AC-6 | |
| `TestOSPFDoesNotTakeThePlaceOfAWaitingBackend` (`dataplane`) | AC-16, A-5: the kernel backend is asked for during a wait, and after it | |
| `TestLoadDoesNotReplaceABackendWithEntriesOfAnother` (`dataplane`, `engine`) | AC-17: with and without entries, with VPP connected and away | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| None: the work takes no numeric input | N/A | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bundle-memory-forbidden-ipsec` | `test/vpp/bundle-memory-forbidden-ipsec.ci`, modelled on `bundle-memory-forbidden.ci`: a pid namespace of its own with `vm.memfd_noexec` at 2, and the build tags `ze_vpp` and `ze_ike` | ze stays up with `vpn ipsec`, says that IPsec waits, accepts a changed peer, and after the printed command the stand-in for VPP records the SPD, the final entries and the bind in that order, and ze tries the changed peer. Red before the work: ze exits | |

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipsec-vpp-late` (new) of `./le test deployment vpp` | `internal/le/test/deployment/` | The peer of `ipsec-vpp-tunnel` | On real VPP v26.06, a tunnel comes up after VPP's first start was refused, and traffic for the protected prefix is then encrypted | |

## Subsystems changed
- `internal/component/ike/dataplane` - the sentinel for a dataplane that is not connected, the VPP backend that answers it, and who may load or replace a backend beside a waiting one
- `internal/component/ike/engine` - the waiting state and "The rules", the doctor check and its code, the health text
- `internal/component/ike/cmd` - the texts of show and clear, and `waiting-for`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No configuration and no request is added |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | Existing commands answer another text |
| CLI grammar (keyword before value) | N-A | No new word is typed |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | Yes | `test/vpp/bundle-memory-forbidden-ipsec.ci` |
| Pipe completeness | No | `status` and `summary` keep their path |
| Env var registration | No | None |
| Doctor check for runtime dependencies | Yes | `internal/component/ike/engine`: the runtime check `ipsec-pending` in `engineDoctorChecks` |
| Doctor code per problem class | Yes | `doctor-ipsec-pending`, a warning, for both classes: VPP is not connected, and the load failed after VPP connected. Registered with its description and as an event code, as `doctor-traffic-pending` is |
| Prometheus counters/metrics | No | The health row and the finding carry the state |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ikev2-engine.md`, `features/ipsec-cli-and-diagnostics.md` |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, when it lists the keys of the status view |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | The registration is unchanged |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md`: the table of `unmatched` ("No dataplane loaded"), "CLI", "Health and metrics". `docs/guide/vpp.md`: the table of doctor codes, "IPsec on VPP" |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4301.md`: the notes of `RFC4301-5.2-1` and `RFC4301-5.2-9` say "a start with no dataplane loaded is refused (TestUnmatchedWithNoDataplaneRefusesTheStart)". That becomes wrong for a VPP that is not connected, and stays right for any other load failure. The notes are corrected in the phase that changes the code. Both gaps stay, and the wait is one more time without an SPD entry |
| 10 | Test infrastructure changed? | No | A new fixture beside the others |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See "Public Pages" |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-7-ikev2-engine.md` (backend selection, "The rules"), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` ("Decisions" and "SPD dispositions": a start and a commit with no dataplane loaded, and OSPFv3 beside a waiting IPsec), `docs/architecture/ike/ipsec-10-cli-diag.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` (how OSPFv3 gets its dataplane) |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registration changes |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` and `docs/architecture/ike/ipsec-10-cli-diag.md` hold the anchors. The other pages that `./le doc pages list` prints anchor other symbols |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The status example of `docs/guide/ipsec.md`, "CLI" |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md`, `features/ipsec-cli-and-diagnostics.md` | That IPsec waits for VPP, and what the commands say | 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/guide/vpp.md` | A start "fails" with no dataplane. The code table lacks `doctor-ipsec-pending` | 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/site-to-site-vpn/index.md`, not read yet | Nothing known: `./le doc pages list` names it for other symbols | 4 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | Not searched yet | Nothing known: a wait at boot is no listed feature | 4 |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md`, `../wiki/vpp.md` | They follow the two guides | wiki sync |

## Design presentation

### What changes

A router with IPsec on VPP stays up when VPP is not there. IPsec does not run, says that it waits for VPP, and starts by itself when VPP connects. Commits work during the wait. The VPP firewall and VPP traffic control have behaved like this since 26 December 2026.

| Part | Role in the wait |
|------|------------------|
| VPP plugin | Starts VPP, and tries again. Unchanged |
| Interface plugin | Puts the interfaces in VPP, then signals. Unchanged |
| IPsec engine | Keeps the configuration, hears the signal, applies it: SPD, final entries, bind, sockets, peers |
| Show, clear, health, doctor | Read the state of the engine |

### Before and after

The texts of "after" are the intended ones.

1. The log at a boot where VPP is refused.

| Before | After |
|--------|-------|
| `WARN ike: dataplane load failed, SA installation disabled backend=vpp error="... vpp: not connected"`, then an error that no dataplane is loaded, then `config-path plugin startup failed`. Ze exits, and systemd starts it again | `WARN ike: IPsec waits for vpp, because vpp is not connected. Ze starts 2 peers when it connects. backend=vpp peers=2 code=doctor-ipsec-pending fix="ze show doctor"`, then `Ze running.` |

2. The log when VPP connects.

| Before | After |
|--------|-------|
| Never reached | `INFO ike: vpp is connected, the waiting IPsec configuration is applied`, then `ike engine configured` and `ike peers started`, as at any start |

3. `ze show doctor` during the wait.

| Before | After |
|--------|-------|
| No daemon answers | `doctor-vpp-memory-refused` with the command that repairs the host, and `doctor-ipsec-pending`: "The committed IPsec configuration is not in VPP, because VPP is not connected. No tunnel runs. Ze applies it when VPP connects. The VPP findings say why VPP is not connected." |

`ze doctor`, which runs in a process of its own and cannot see the engine, reports the VPP cause as it does today.

4. `ze show vpn ipsec` during the wait.

| Before | After |
|--------|-------|
| No daemon answers | The problem "IPsec waits for VPP", the reason "VPP is not connected, so no tunnel can run. Ze starts IPsec when VPP connects", and the command `ze show doctor` |

5. A commit that changes a peer during the wait.

| Before | After |
|--------|-------|
| No daemon to commit to | The commit succeeds. The changed peer starts when VPP connects |

6. A commit that adds `vpn ipsec backend vpp` on a router where OSPFv3 protects an interface with the kernel's IPsec, with VPP connected.

| Before | After |
|--------|-------|
| The commit succeeds. VPP replaces the kernel backend without a word, and OSPFv3 can no longer change or remove its own entries in the kernel | The commit is refused: "OSPFv3 protects interface eth1 with the IPsec of the Linux kernel, and Ze uses one IPsec dataplane at a time." The fix is to remove the `ipsec` block of that interface first |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Wait for VPP inside the configure step | It holds the boot of every later plugin while VPP is away, which has no limit here, and then fails the same way. Firewall and traffic control had this wait and lost it in `c6aeda4bfd` |
| Report the plugin as failed and let ze run on without it | It changes the failure handling of all plugins, which the ruling of 2026-12-14 keeps. Nothing would start IPsec later |
| Load an empty stand-in dataplane until VPP connects | Every install would report success for entries that exist nowhere, and a command would show tunnels that protect nothing |
| Fall back to the kernel dataplane | The traffic is in VPP, so the kernel would protect none of it |
| Ask on a timer whether VPP is connected | The signal exists, and it also says that the interfaces are there |
| Accept a switch from running kernel tunnels to an absent VPP | It would end tunnels that work for one that cannot start |

### Documents departed from

- `docs/guide/ipsec.md`, section "The catch-all entry": the table says for "No dataplane loaded" that a commit is refused "and a start fails: the configure step returns the error". After this work that row holds for a load that failed for another reason. A new row says for a VPP that is not connected: accepted at commit and at start, IPsec waits, and nothing is enforced until VPP connects.
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, section "Decisions". Before: "a start with no dataplane loaded is still refused, because nothing can hold any entry." After: that holds for a load that fails for another reason. When VPP is not connected, the start goes on and IPsec waits: no socket, no peer, no entry, and a finding.
- The same page, section "SPD dispositions". Before: "Only a start with no dataplane loaded is refused", and `unmatched discard` is refused at commit when no dataplane is loaded. After: a start is refused when the load fails for a reason other than a VPP that is not connected. During a wait, a commit is judged by what the backend declares.
- The same page, section "Decisions", on OSPFv3. Before: OSPFv3 loads the kernel backend when none is active. After: not while IPsec waits for another backend. OSPFv3 then gets the answer that the dataplane is not ready, and an OSPFv3 interface with an `ipsec` block stays down. It is down beside a connected VPP too, because VPP refuses its entries.

### Choices for Thomas

None. The departures from `ipsec-8-ikev2-child-xfrm.md` need no new question, because two of his decisions ask for them:

| Decision | What it says | Why it covers this |
|----------|--------------|--------------------|
| 20 November 2026, the start-up rule | The start installs what it can, logs at Error, `ze doctor` reports, and "start-up never refuses the IPsec block" | The sentence on a start with no dataplane was the one case left out. A VPP that is not connected is a state that ends by itself, and not a configuration that nothing can hold |
| 26 November 2026, "Ze always starts" | The configuration of one service never makes `ze start` exit. The service stays down and is reported with its fix | IPsec is such a service. This decision is later than the sentence it overrules |

A stop of ze ends VPP (`plan/records/ruling-vpp-stops-with-ze.md`), so it leaves no question here. What a planned restart (`ze request restart`) leaves in the VPP that runs on is C-1 of `spec-ipsec-rules-outlive-ze-in-vpp`, which is open and which this spec does not need.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None | - | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)**. Add the sentinel, the waiting state, the two rules for OSPFv3 in the dataplane package, and the functional test.
   - Tests: `bundle-memory-forbidden-ipsec`, `TestVPPLoadWithoutAConnectionIsNotReady`, `TestStartWaitsForTheDataplane`, `TestStartStillRefusesAnotherLoadFailure`, `TestOSPFDoesNotTakeThePlaceOfAWaitingBackend`, `TestLoadDoesNotReplaceABackendWithEntriesOfAnother`
   - Verify: the functional test is red because ze exits, and then gets past the boot
2. **Phase: The apply after the wait**. The subscription, the second question, the apply, the peers, a late load failure, the stop.
   - Tests: `TestConnectionBesideTheSubscriptionIsNotMissed`, `TestOwedApplyFollowsTheStartRules`, `TestLateLoadFailureKeepsWaiting`, `TestStopWhileWaiting`
3. **Phase: Commits**. The check, the replacement, the removal, the switches, the rollback.
   - Tests: `TestCommitWhileWaitingIsJudged`, `TestRemovedWhileWaitingOwesNothing`, `TestSwitchToKernelWhileWaiting`, `TestRollbackWhileWaitingOwesThePrevious`, `TestSwitchToADataplaneThatIsAwayKeepsTheTunnels`
4. **Phase: What the operator reads**. Finding, health, show, clear, and the pages above.
   - Tests: `TestHealthWhileWaiting`, `TestPendingFindingIsSentAfterTheHandshake`, `TestShowAndClearWhileWaiting`, and the functional test green
5. **Phase: Real VPP**. The scenario `ipsec-vpp-late`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Each row of "The rules" has code and a test |
| Correctness | Once the backend is loaded, its own follower is the only one that replays |
| Locks | No wait for the follower's worker while `applyMu` is held, and no engine request from inside the handshake |
| Security | No text says or suggests that traffic is protected while IPsec waits |
| Operator errors and doctor codes | Both causes of the wait carry `doctor-ipsec-pending`, and the fix is a command that can be pasted |
| Stale comments | The comments that say a start fails without a dataplane (`unmatched.go`, `apply.go`, `register.go`) are corrected |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| ze survives the boot without VPP | `test/vpp/bundle-memory-forbidden-ipsec.ci` green |
| The engine rules | `./le test unit pkg path ./internal/component/ike/engine path ./internal/component/ike/dataplane path ./internal/component/ike/cmd` |
| The code is registered | `ze show diagnostic doctor-ipsec-pending` prints its description |
| Real VPP | `./le test deployment vpp scenario ipsec-vpp-late` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail open | No path reports success for a protection that is not in force without the finding beside it |
| Order | No IKE socket and no peer before the bind was tried |
| Window | The apply runs in the first signal after the interface pass, with nothing slow before the bind |

### Failure Routing
| Failure | Route To |
|---------|----------|
| The signal does not come for one of the three causes of AC-1 and AC-2 | Back to A-1: read the producer in the VPP plugin |
| The late apply is refused | Back to A-2: add a rule to "The rules" |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| None: the rows of `plugin-startup-barrier-deadlock.md` for firewall and traffic control are fixed | - | - |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The load answers "not ready", not the apply | A backend object without a connection, as the firewall has | The IPsec backend reads the connection, its generation and its process when it is made. An object without them would need a second life cycle |
| The health row is down, not degraded | Degraded, as for a tunnel that is not up | No tunnel can run, and the page says that a configured engine that does not run reads down |
| `engine-running` stays false while IPsec waits | A true engine with no peers | The health check would read an engine with no peers as healthy |
| The commit check uses the declared abilities | Accept every commit and judge later | The operator gets the refusal at the commit, as with VPP connected |

## Known Limitations
- **Clear traffic between the connection and the bind stays possible**, at a healthy boot as after a wait. Closing it means that the links wait for the SPD, which needs `LinkHold` to keep a mark for each holder, and a rule for an SPD that VPP refuses. RFC 4301 makes this owed work, not a choice. `plan/release/fixes/spec-ipsec-links-wait-for-the-spd.md` owns it.
- **The old SPD after a kill belongs to another spec.** `plan/release/fixes/spec-ipsec-rules-outlive-ze-in-vpp.md` owns how the next ze takes over the SPD that a killed ze left on the WAN interface. The late apply of this spec runs that takeover once it exists. A normal stop leaves no SPD, because VPP stops with ze (`plan/records/ruling-vpp-stops-with-ze.md`).
- **OSPFv3 authentication and IPsec on VPP do not run together,** during a wait and after it. Ze has one IPsec dataplane at a time, and VPP refuses the entries of OSPFv3. That is so today, and this spec does not change it.
- **The web page for IPsec** says "IKE engine is not running" and tells the operator to enable IPsec in the configuration (`internal/component/web/page_vpn_ipsec.go`). That hint is wrong today for every engine that is configured and absent, and it stays wrong during a wait. The web component is not in this spec.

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
- [ ] AC-1..AC-17 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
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
- [ ] Boundary tests for all numeric inputs: N-A, the work takes none
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests: the real VPP scenario

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-ipsec-waits-for-vpp.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
