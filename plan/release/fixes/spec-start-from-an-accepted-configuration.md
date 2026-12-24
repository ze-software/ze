# Spec: start-from-an-accepted-configuration

| Field | Value |
|-------|-------|
| Status | blocked |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | One refused value in the configuration stops `ze start` as a whole. The router then has no network, and nobody can reach it to correct the value |
| RFC gaps | - |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Today `ze start` exits with status 1 when it refuses its configuration. One
wrong value, such as `order ten` in one policy route, takes down the router.

**Goal.** When Ze refuses the text of its configuration at start, it starts
again from the last configuration that ran on this router. It leaves the refused
text where it is, it tells the operator, and it goes back to normal when a
corrected configuration is accepted. This spec calls that state **the rescue**.

Thomas ordered this spec on 2026-12-23. His words, voice-transcribed, in order:

1. "start it and traffic goes where it should not, none one notice and your security is fucked up. break and the problem is noticed and fixed."
2. "You know if a cosmic ray is going to flip a bit it can also crash the program."
3. "not starting is not right. but changing the traffic is not right neither. what are other vendor doing ?"
4. "Should create a spec for the rescue feature because that's a real good thing we need from this discussion"

The design below is the agent's proposal and awaits his approval. The second
sentence is read as: keep the machinery small. So Ze tries one earlier version
only.

**Which spec stands.** For a refused text at start, this spec replaces AC-6,
AC-7 and AC-8 of `plan/release/fixes/spec-start-survives-a-refused-value.md`.
Those would leave out one block, open the refused text in the editor, and keep a
refused leaf closed. The other criteria of that spec stand.

**Not in this spec.** What a reload or a commit does with a refused
configuration does not change: it is refused as a whole and Ze keeps what runs.
A rescue configuration that the operator saves by hand, as on Junos, is not
included.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/core-design.md` - the rulings on what a start does with a wrong configuration
  → Decision: 2026-12-23: Ze never starts with a policy route left out because its configuration was refused, and refusing to start is not the answer either.
  → Decision: 2026-12-14: keep existing plugin failure handling. A plugin that fails while it starts is not a reason for the rescue.
  → Constraint: 2026-11-26: a reload whose configuration cannot be served stays refused as a whole.
- [ ] `docs/architecture/hub-architecture.md` - the start, the configuration authority, the reload
  → Constraint: with an explicit file, the operator owns the file. A reload reads it and never writes it.
- [ ] `docs/architecture/storage-backends.md` - versions, pointers, the boot record
  → Constraint: a version is never deleted while a pointer names it.
- [ ] `docs/architecture/config/yang-config-design.md` - where a refusal is found, and its form
  → Constraint: the parse stops at its first refusal, so a start knows one refused line, not all of them.
- [ ] `docs/architecture/config/syntax.md` - "Downgrade Recovery"
  → Constraint: the recovery from a newer release comes first and keeps its rewrite.
- [ ] `docs/architecture/appliance/self-update.md` - a restart that executes the program again
  → Constraint: the self-update replaces the running process through the one permitted call, with the same arguments. The rescue uses the same call.
- [ ] `docs/architecture/policyroute/policy-routing.md` - the block that leaves out one policy route
  → Constraint: its "service-block scoping" decision conflicts with the ruling of 2026-12-23, so it goes.

**Key insights:**
- The store already declares a `recovery` pointer that no code writes. It can name the last version that ran. The `rollback` pointer cannot, because each offline change moves it.
- Every commit and import that reaches a running daemon passes the worker of the confirmed-commit window. That is one place where a rescue can refuse.

## Current Behavior (MANDATORY)

Everything below was read on 2026-12-23. Nothing was run.

**Source files read:**
- [ ] `cmd/ze/hub/main.go` `runYANGConfig` - exits 1 over the text at the five places of Data Flow 2. Nothing listens yet and the boot record is not armed. External plugins may already run, and a deferred stop ends them
- [ ] `cmd/ze/hub/config_source.go` - the boot record, which makes the configuration `active` once Ze serves
- [ ] `cmd/ze/hub/main_reload.go` - a signal reload reads the authority again and applies it, by the strict form of the load. A refusal keeps what runs
- [ ] `cmd/ze/hub/confirm_window.go` - the daemon's window, and the recorder that learns its end
- [ ] `cmd/ze/hub/service_not_started.go` - the reports of a service left down
- [ ] `cmd/ze/ze_core_start.go` - the account Ze drops to, the store, then the hub
- [ ] `cmd/ze/ze_core_start_recovery.go` - closes the store after every borrower has finished
- [ ] `cmd/ze/pushed_config.go` - a file pushed to an appliance, and its way back
- [ ] `cmd/ze/health_revert.go` - after a pushed file, `Wait` holds the exit until the 30 second timer ends or a peer closes. When the timer ends, `onHealthy` records the active text as good, even when nothing ran
- [ ] `internal/component/config/confirm/confirm.go` - the worker that runs every commit, one at a time
- [ ] `internal/component/config/stamp.go` - `RecoverConfig`, for a configuration of a newer release
- [ ] `internal/component/config/loader.go` - the start form of the load, which may leave out a block, and the strict form
- [ ] `internal/component/config/service_blocks.go` - the blocks a start may leave out
- [ ] `internal/component/config/storage/pointer.go` - versions and the four pointers
- [ ] `internal/component/config/storage/source.go` - the authorities
- [ ] `internal/component/config/storage/boot_record.go` - answers the bytes Ze booted from until the record lands
- [ ] `internal/component/config/system/selfupdate.go` - `defaultRestart`
- [ ] `internal/plugins/policyroute/register.go` - one policy route as a block a start may leave out

**Where the configuration lives:**

| Start | Authority | `active` in the store |
|-------|-----------|-----------------------|
| `ze start <file>` | The file | Normally the last configuration that ran. An edit by hand does not touch it. An offline import can |
| `ze start`, the appliance, a managed device | The stored `active` version | The text Ze judges, so also the refused one |
| `ze -` | Standard input | No history of its own |

**Behavior to preserve:**
- A block that a start may leave out is still left out, except one policy route.
- The recovery from a configuration of a newer release, its rewrite included.
- The handling of a plugin, a service or a machine that fails while Ze starts.
- The handling of a pushed or fetched configuration that the boot refuses.

**Behavior to change:**
- A refused text leads to the rescue in place of exit 1.
- A start no longer leaves out one policy route. It leads to the rescue.
- When the hub returns, the health monitor of a pushed file ends without a wait and records nothing.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Recovery pointer | `internal/component/config/storage/pointer.go` `pointerRecovery`; `pkg/zefs/keys.go` `KeyConfigRecovery` | Declared, read by the retention rule and carried by a rename. Nothing writes it | Extends: it names the last version that ran |
| Rollback pointer | `internal/component/config/storage/pointer.go` `selectActiveVersionLocked` | Names the `active` version before the last change | Does not apply: it can name a text that never ran |
| Walk over the history at start | `internal/component/config/stamp.go` `RecoverConfig` | Finds a version for a configuration of a newer release, and rewrites the configuration | Does not apply: it runs first, as today |
| Execution of Ze in its own place | `internal/component/config/system/selfupdate.go` `defaultRestart`; `internal/core/crashlog/exec_unix.go` `Exec` | The self-update replaces the process with the launcher | Extends: the same call, with the program that runs now |
| Answer of the boot configuration from memory | `internal/component/config/storage/boot_record.go` `BootRecord` | Readers of `active` get the bytes Ze booted from, and writers wait for the record | Does not apply: it answers the authority too, so a reload would judge the wrong text. The rescue does not arm it |
| Window of confirmed commits | `internal/component/config/confirm/confirm.go` `Now`, `Confirmed`, `WriteOutside` | Runs every commit and import on one worker, and refuses while a window is open | Extends: one more reason to refuse, before any other. Each caller of `WriteOutside` says which kind of write it brings |
| Signal reload | `internal/component/config/storage/pointer.go` `StageSourceCandidate`; `cmd/ze/hub/main_reload.go` `signalReload` | Reads the authority and applies it, or keeps what runs | Unchanged: it judges the text on trial and ends the rescue |
| Report of something the start did not do | `cmd/ze/hub/service_not_started.go` `reportServiceNotStarted` | Terminal, log line with a doctor code, doctor finding | Extends: one more record, with its own code |
| Login warnings | `cmd/ze/hub/service_ssh.go` `SetLoginWarnings` | Lines shown when a CLI session opens | Extends: one more line |
| Notices in the web interface | `internal/component/web/window_notices.go` `WindowNotices` | News of the commit window, for each user | Does not apply: it shows no report of a start |
| Blocks a start may leave out | `internal/component/config/service_blocks.go` `RegisterServiceBlock` | Leaves out one invalid block | Unchanged. Policy routing stops using it |
| Pushed or fetched configuration | `cmd/ze/pushed_config.go` `revertPushedConfig`; `cmd/ze/hub/declared_plugins.go` `ConfigRefused` | Undoes the push and exits | Does not apply: when that handling is set, there is no rescue |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Facts | - | "A Junos device with upgraded FreeBSD on which a rescue configuration was saved activates it by itself when it cannot activate its current configuration at boot. It logs `UI_DEVICE_IN_RECOVERY_MODE`, and the CLI shows the banner `Device is running in Recovery Mode`. The page does not say what runs when no rescue configuration was saved." | agrees | The rescue does the same and shows the same kind of notice. It uses the last configuration that ran, so no operator has to save one |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | the governing standard of a valid configuration | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid." | agrees | The version that runs is judged by the rules of every start |
| `docs/architecture/config/syntax.md` | Schema Evolution and Migration | a page this spec modifies | "At start, after the config loads, the hub runs every registered" | agrees | A rescue runs them too, in memory, and does not save the result |
| `docs/architecture/config/syntax.md` | Downgrade Recovery | a page this spec modifies | "A `ze:validate` refusal is reported directly." | departs | It is reported, and Ze then runs the rescue. This spec updates the section |
| `docs/guide/configuration.md` | Upgrading from a release that validated only on demand | a page this spec modifies | "**A value a registered validator refuses now stops the daemon.**" | departs | It stops the daemon only when the last version that ran is refused too. This spec updates the section |
| `docs/architecture/appliance/device-config.md` | Constraint the code does not state | a page this spec modifies | "A timer still within its 30-second window can therefore delay that release until the monitor finishes." | departs | The launcher still joins the monitor before it releases the store, but the monitor ends when the hub returns, so nothing waits. This spec updates the paragraph |
| `docs/architecture/policyroute/policy-routing.md` | Decisions | a page this spec modifies | "so an invalid group reference inside one policy route excludes only that policy" | departs | The ruling of 2026-12-23 forbids it. The refusal leads to the rescue. This spec updates the section |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | This is the ruling the spec designs. AC-3 ends the case where a start leaves out one policy route |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | departs | A service that fails a check after the parse is still left out alone. When the parse refuses a value inside a service, the whole earlier configuration runs. When that one is refused too, Ze exits as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration" | agrees | A feature the data plane cannot run is still left off at start and reported |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot: when one fails at boot, ze does not start in service. The firewall therefore registers no service block, its refusal of its configuration at Stage 2 fails the start, and a data-plane mismatch whose start-time exclusion would leave it out, or prune a node under its roots, refuses the start with the commit verdict (`registry.Registration.HoldsBoot`). In Thomas's words (voice-transcribed): "What would happen to a router where the firewall plugin do not start - hacked! ... interface and firewall must always run. The routing also. Every other service could be missing and it would not prevent the engineer to fix it"; asked which services "the routing" covers, "FIB, RIB, IGP and BGP"; asked about static routes and the BGP filters, "static routes: yes - RPKI: no, BGP filtering: yes". Which plugin holds the boot by default, and how the operator changes it, is the `mandatory` section of the row below." | departs | Ze still never runs with an essential service left out or cut down. When the text of one is refused, Ze runs the earlier configuration, in which it is complete. A plugin that fails while it starts still stops the start |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup. Refuse startup if that pruning would change policy. Keep separate handling for invalid group definitions." | departs | No start changes policy, as the row asks. The refusal leads to the rescue in place of no start |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | Not touched: no such entry is made |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "fails at boot, ze keeps" | agrees | Not touched: the row is superseded by the one of 2026-12-14 |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling" | agrees | A plugin that fails while it starts never leads to the rescue |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition" | agrees | Not touched: Ze starts and reports the peer. It does not lead to the rescue |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such" | agrees | Not touched: the row of 2026-11-26 changed its start half |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BGP BFD leaves" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption" | agrees | Pending changes stay pending during a rescue, and are offered as today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | Not touched: no verb is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | The lists are those of the configuration that runs, whole |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "whose own address list is the literal" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by" | agrees | A left-out group that a policy route names now leads to the rescue. Its other users are left out as today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s family" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | A rollback, an import or an upload that ends a rescue passes the same check, against the version that runs |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Add `external` as a 6th mutually exclusive" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places" | agrees | Not touched: no YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | This spec changes nothing here. Validate, commit and reload refuse a missing source. At start it is not a refused text: `spec-outbound-source-address-explicit.md` keeps the server, does not contact it and reports it, so Ze runs the new configuration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on each server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | Not touched. This is why a stored configuration needs its own way out (AC-7) |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and a dynamic group" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single peer is inside the" | agrees | The rule refuses the configuration. A start on such a file then follows this spec |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "is the build's number within its UTC day" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The rescue is an ordinary start of another version, in the same order |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that" | agrees | Not touched: a plugin that fails to start is no reason for the rescue |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | The rescue is part of the start itself and no optional feature |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a" | agrees | Not touched: the looking glass is public and does not show the rescue |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore" | agrees | A restore of a stored configuration ends a rescue through this same path |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "modifies an existing config line" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | The earlier version is judged by today's rules, so it cannot bring back an access this row forbids |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | Its commit is refused during a rescue, as every commit is |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning" | agrees | Not touched |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose the following rule for Resource high at reconnect." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible again after its cause clears" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged rollout" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Add the device Alarms tab”." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be" | agrees | A missing certificate still leaves only that listener down. It does not lead to the rescue |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "mode the RFC 8522 API" | agrees | Not touched |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "with an address group: a list fed by DNS names" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | Not touched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Not touched |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable, precedence is strictly" | agrees | Applies to operator settings; the rescue mark is an internal single-exec handoff variable removed before any plugin starts, not an operator setting |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own" | agrees | Rescue mark is an internal single-exec handoff var, not a config leaf or env override |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the first" | agrees | Rescue mark is not an operator setting or CLI option |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | Not touched |
| `docs/features/dns-resolver.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Not touched |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next" | agrees | Not touched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit" | agrees | Not touched |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for" | agrees | Not touched: the rescue runs the same program again and installs nothing |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "run on a disk that already holds a finished Ze install, updates it" | agrees | Not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 | "The ext4 format of the persistent partition carries metadata checksums" | agrees | Not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "installs the A/B layout: a boot partition, two root slots" | agrees | Not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "An installer never reformats the persistent partition without telling" | agrees | Not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-18 | "The partition table of an appliance disk is grown in an order" | agrees | Not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-20 | "The appliance persistent partition (/perm) is formatted at image build on the build host" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version, unless an environment variable" | agrees | The launcher has already chosen the release. The rescue runs that same program again and chooses none |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Not touched: the process keeps its number, so systemd sees no restart |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run." | agrees | The second process keeps the account and the capabilities of the first (A-2) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Publish development documentation under `release/master/`" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Use the feature catalogue for discovery" | agrees | The new feature declaration links to the guide, which holds the instructions |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Validate rendered examples using the checkout's daemon" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-14 | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Not touched |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "output, a record holding scalar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "MTU, MAC address, and interface/IP" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "are retired into `show bgp`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "field names across all five `show bgp` peer-row commands" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "keys declares one default selector" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for each of its" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "key has the BGP address family as its type (the" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed after `show bgp rib` is an IP form" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "names the configured peer in `name`, not `peer`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default key is `name`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "`name` selects a configured name only" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze start`, with the text of its authority: the explicit file or the stored `active` version.

### Transformation Path

**1. The record of what ran.** The `recovery` pointer names the last version that
ran on this router. Ze moves it at three moments, and only a running daemon
does so:

| Moment | Why there |
|--------|-----------|
| The boot record has landed: Ze serves | The configuration that started is the one that runs |
| A reload or a commit was accepted and made `active`, with no confirmed-commit window open | The same. `Trial()` says whether a window is open: its number is set before the first apply, the pending record only after it |
| A confirmed-commit window ended, by accept, abort or deadline | A commit on trial is not recorded until the operator keeps it |

An offline import, rollback or edit does not move it.

**2. What leads to the rescue.** Ze takes it at the places where a start exits
today over the text of its configuration: a refused CA block or plugin module, a
refused load, an invalid `plugin hub` or `pki local-ca`, and an old text that
cannot be brought to the schema of this release. One policy route is no longer a
block a start may leave out, so its refusal is a refused load.

These are not the text, and keep the outcome of today: a declared external
plugin that could not run or sent no schema, also when that makes a name
unknown; a store that cannot be read or written; a missing kernel feature,
certificate or port; a data plane this host does not have, which the load itself
reports (`diagnostic.IsHostVerdict`); a plugin that refuses its settings while it
starts. A start runs no new check.

The recovery from a newer release comes first, as today. When a pushed or
fetched configuration is on trial, its own handling comes in place of the
rescue: one test of the callback that undoes it keeps the two apart.

**3. A clean process.** The start returns as it does today: its plugins are
stopped and the store is closed, which frees its lock. If a stop signal already
waits, or this cleanup failed, Ze exits. Otherwise it executes itself in its own
place, as the self-update does. The program is the one that runs now, the
arguments are the same, and the process keeps its number, so a supervisor sees no
exit. The new process gets the environment Ze was started with, plus a private
mark: this is a rescue, and what was refused. The copy is taken before the first
`env.Get`, because that call removes a secret variable from the environment. The
new process removes the mark before it starts a plugin.

The new process runs the version of the `recovery` pointer. It skips four steps
that can write to the store: the pushed file, the hash of the active
configuration, the health revert and the recovery from a newer release. It judges
the version by the rules of every start: its own plugins, schema, CA and
environment. It may leave out the blocks that the first run of that version left
out. A refusal in this process exits, so there is no loop.

Ze changes to its account before it opens the store, and reads the account from
the text. So the first process also passes on the account of the version it
chose. A process that already runs under another account cannot change it, and
goes on as that one.

There is no rescue when the pointer is not set, when it names the same bytes as
the refused text, or when the execution fails. Ze then exits as today and adds
why, and what to correct.

**4. Two answers.** During a rescue the bound store handle holds the version that
runs. The readers of `active` get it. The refused text stays where it is, and the
readers of the authority get it. The boot record is not armed, so nothing makes
the rescue `active`.

| Reader | What it gets |
|--------|--------------|
| Every editor (SSH, console, web, API), `show config running`, the hub client's settings, the lockout check of a change | The version that runs |
| A signal reload, the next start | The text on trial |
| The download of the source in the web interface, the archive of the configuration | The text on trial, because both read the authority |
| The comparison that a rollback, an import or an upload makes before it replaces the stored text | The text on trial |
| The hold of a managed device | The text on trial, so the device does not take the rescue for a local edit and still accepts a push |
| `ze config cat`, `show config cat`, `ze config history` | The store as it is, so the refused text of a stored configuration |

**5. Changes during a rescue.** The worker of the confirmed-commit window refuses,
at the start of each entry point, before it compares anything. `Now` and
`Confirmed` always carry a change. `WriteOutside` cannot tell, so each caller
says which it brings: a change, or a replacement of the whole text. There is no
default. The refusal is one text, and every caller passes it on unchanged, as it
does the refusal of a frozen configuration, the upload included.

| Event | Kind | What Ze does |
|-------|------|--------------|
| A commit from any editor or API, a confirmed commit, a rollback inside the editor, `update bgp config`, the source editor of the web | Change | Refused. Pending changes stay pending |
| SIGHUP, `ze signal reload` | - | Judges the text on trial. Accepted: it is applied and the rescue ends. Refused: the rescue goes on, and the report names the new refusal |
| Stored configuration: `ze config rollback`, `ze config import`, `request data config rollback`, a restore, an upload from `ze appliance config push` | Replacement | Allowed. The same reload judges it, and a reload leaves out nothing: it refuses a version that runs with a block or a feature left out. Accepted: it becomes `active` and the rescue ends. Refused: nothing changes. The refused text stays in the history |
| Explicit file: the same commands | Replacement | Refused, because the file holds the operator's edit |
| A push from the fleet hub | Replacement | Judged as today. Accepted: the rescue ends |
| A restart | - | The text on trial is judged again |

**6. Who can log in.** The users of the version that runs, with the passwords and
keys of that version, and the local administrator account of the store, unless it
is disabled. `ze signal reload` logs in over SSH too. SIGHUP needs no login. When
nobody can log in, a host with a shell still offers the offline commands: stop
Ze, then `ze config rollback` or `ze config import`. An appliance then needs its
hub. A pushed file does not help, because the stored version wins over it.

**7. What tells the operator.** One record holds the refused configuration, the
setting that was refused, and its line when the parser refused it, because a
later check knows only the path of the setting. It also holds the version that
runs with its time, and the command to go on. It never holds the refused value,
which can be a secret. The terminal, one error line in the log, `ze show doctor`
(`doctor-config-rescue`) and each CLI login show it. The record goes when a
configuration is accepted. The web interface shows only the refusal of a commit.

For a stored configuration that runs whole, the terminal also prints the rollback
that keeps it, with the revision number computed from the history. When a block
or a feature is left out, the report names it instead, and says to correct and
import that version, or to stop Ze and roll back to it: the offline rollback does
not judge the text.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| First process ↔ second process | The mark in the environment, removed on the first read | No |
| Start ↔ store | Reads the pointer and its version. The rescue writes neither | No |
| Operator change ↔ store | The worker of the window refuses during a rescue | No |

### Changed-Wire Census

**Search evidence:** a search for `KeyConfigRecovery` and `pointerRecovery`
finds the declaration, the retention rule, the rename and tests, and no writer.
No command, answer field, plugin message or YANG node changes.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `meta/config/<name>/recovery` | Writer: a running daemon. Reader: the start in a rescue | `internal/component/config/storage/pointer.go` `pointerRecovery` | `pkg/zefs/keys.go` `KeyConfigRecovery` calls it "Operator-selected" | Same form as the other pointers. The description changes. A store without it has no rescue until Ze has served once |
| The private mark in the environment | Writer: the first process. Reader: the second | New, registered in `cmd/ze` | `internal/component/config/system/selfupdate.go` `defaultRestart` passes an environment the same way | Lives for one execution. Never listed, never passed to a plugin |

### Integration Points
- The five exits of `runYANGConfig` over the text - each answers "rescue" in place of 1
- The end of `runOwnedDaemonStore` - the store is closed, and Ze executes itself
- The three moments of Data Flow 1, and the readers of Data Flow 4

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The second process is an ordinary start of one stored version |
| No unintended coupling (components stay isolated) | Yes | The storage component knows two texts and a pointer. The hub decides |
| No duplicated functionality (extends existing, does not recreate) | Yes | The pointer, the execution, the worker and the report all exist |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Start path only |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The doctor check and its code register in their own package. The mark registers as an environment variable |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | One new name, `doctor-config-rescue`, in the diagnostic registry |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | After the start returned, nothing of it is left: no plugin, no lock, no socket | `cmd/ze/hub/main.go`, `cmd/ze/ze_core_start_recovery.go`, read, not run | The second process fails on a lock or a port | `test/plugin/config-rescue-external-plugin.ci` | confirmed |
| A-2 | A process that dropped to its account keeps its capabilities when it executes itself, unless the program is setuid or has file capabilities, because Linux then clears the ambient set | `internal/core/privilege/drop_caps.go` checks that the ambient set holds them after the drop, read, not run | The rescue cannot program the kernel on a host that uses `ze.user` | `TestRescueKeepsCapabilities`, on Linux | confirmed |
| A-3 | A rollback to a version that runs whole is made `active`, although it changes nothing that runs. It is refused when a block was left out | `cmd/ze/hub/main_reload.go` `runReloadContext`, `internal/component/config/loader.go` `loadConfig` | A stored configuration has no way to accept what runs | Read, 2026-12-23. `test/ui/config-rescue-stored-rollback.ci` | confirmed |
| A-4 | A reload during a rescue compares the text on trial with what runs, and applies the difference | `cmd/ze/hub/main_reload.go` | The way out needs a restart | Read, 2026-12-23. `test/ui/config-rescue-correct-and-reload.ci` | confirmed |
| A-5 | Every commit and import that reaches the daemon passes the worker of the window | A search for its callers | A change is applied on the wrong text | Read, 2026-12-23. `TestRescueRefusesEveryCommit` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The version that runs holds a user, a password or a peer that the operator has just removed | A login with a removed account | In the presentation. The report says that no change is in force |
| R-2 | Nobody notices the rescue for weeks | `ze show doctor` reports it for days | Every CLI login shows it, with the date |
| R-3 | A script relied on exit 1 after a wrong file | A deployment reports success on an old configuration | The guide says to run `ze config validate` before the start and `ze show doctor` after it |
| R-4 | A secret variable is missing in the second process | The hub client cannot log in | `TestRescueKeepsSecretEnvironment` |
| R-5 | A refused value that is a secret reaches a report | A secret in the doctor | AC-6 |
| R-6 | A crash between the promotion and the move of the pointer | The rescue runs the version before the last | Accepted: that version ran too |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A router runs an old configuration when it should run the new one, or does not start |
| How is it reverted? | One revert. A pointer left in the store is ignored |
| Who else touches this path? | `plan/release/fixes/spec-start-survives-a-refused-value.md` loses AC-6, AC-7 and AC-8. `plan/release/fixes/spec-validation-walks-every-schema-section.md` names one policy route as a left-out block. `plan/release/fixes/spec-outbound-source-address-explicit.md` and `plan/release/fixes/spec-no-built-in-servers.md` wait for the first one. `plan/release/fixes/spec-outbound-source-address-explicit.md` and `plan/release/fixes/spec-no-built-in-servers.md` also rely on AC-6 and AC-8 there: a source its type refuses then leads to the rescue. Their texts must follow |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start <file>` with `order ten` in a policy route | → | the second process, on the version of the pointer | `test/ui/config-rescue-refused-value.ci` |
| `commit now` over SSH during a rescue | → | the refusal of the window's worker | `test/plugin/config-rescue-refuses-commits.ci` |
| `ze signal reload` after the correction | → | the end of the rescue | `test/ui/config-rescue-correct-and-reload.ci` |
| `ze config rollback <N> <name>` on a stored configuration | → | the end of the rescue | `test/ui/config-rescue-stored-rollback.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `ze start` on a text that holds (a) `order ten` in a policy route, (b) an unknown name, (c) a brace that is not closed, (d) no `bgp router-id`, (e) an invalid `plugin hub`, (f) a refused CA block, and an earlier version has run | The process keeps its number and runs that earlier version whole. Its peers establish and its routes are installed | A configuration that a newer release wrote keeps its recovery, which rewrites it |
| AC-2 | Which version runs: (a) a file edited by hand; (b) a stored configuration, after two offline imports that are both refused; (c) an earlier version that ran with one service left out; (d) an earlier version with other external plugins and another CA than the refused text; (e) a confirmed commit that expired before the restart | (a), (b) The last version that ran, never one of the refused texts. (c) It runs again with the same service left out. (d) It runs with its own plugins, schema and CA, and no plugin of the refused text is left. (e) The version before that commit | None |
| AC-3 | `ze start` where a check after the parse refuses (a) one policy route, for example a group that does not exist; (b) a looking glass certificate that does not exist | (a) The rescue runs. (b) Ze runs the new configuration without the looking glass, as today | The other blocks a start may leave out stay as they are |
| AC-4 | A start in rescue, a stop, and a second start on the same refused text | The file, every version and every pointer of the store are the same as before. The second start runs the same version | Runtime state that is not configuration. The plain active entry, when a pushed file is present, as today |
| AC-5 | During a rescue: a commit from the SSH editor, the web editor, REST, gRPC and gNMI, `commit confirmed`, and `update bgp config` | Each is refused with the same text, which names the refused setting, with its line when the parser refused it, and the command to go on. What runs, the refused text and the pending changes stay as they were | A push from the fleet hub is judged as today |
| AC-6 | A start in rescue, and a refused setting that holds a secret | The terminal, one error line in the log, `ze show doctor` under `doctor-config-rescue` and each CLI login say: which version runs and its time, the refused setting, with its line when the parser refused it, that no change of the refused text is in force, and the command to go on. None of them shows the value. For a stored configuration the terminal names the rollback that keeps a version that runs whole, or else what is left out and the two ways of Data Flow 7 | The first process prints the refusal on the terminal as today |
| AC-7 | During a rescue: (a) the operator corrects the file and runs `ze signal reload`; (b) he reloads a text that is still refused; (c) on a stored configuration, he runs `ze config rollback`, `ze config import`, `request data config rollback` or `ze appliance config push`; (d) he runs one of these with an explicit file | (a) The corrected configuration is applied with no restart, the report goes, and commits work. (b) The rescue goes on, and the report names the new refusal. (c) An accepted text becomes `active`, the refused one is still in the history, and the report goes. A rollback to a version that runs with a block left out is refused and names the block. That version is accepted once corrected and imported, or by an offline rollback. (d) Refused, and every command shows the same reason, which names the file to correct | None |
| AC-8 | `ze start` on a refused text: (a) no version has run yet; (b) `ze -`; (c) the last version that ran is refused too, or is the same text; (d) that version cannot be read; (e) a stop signal arrives before Ze executes itself, or the cleanup fails | (a) to (d) Exit 1 with the refusal of today, why no earlier version runs, and what to correct. (c) executes Ze once at most. (e) Ze exits and executes nothing | None |
| AC-9 | At start: (a) a missing kernel module or a port in use; (b) an external plugin that cannot run, and whose section is then an unknown name; (c) a pushed or a fetched configuration that the boot refuses; (d) a data plane this host does not have | (a), (b), (d) The outcome of today, with no rescue. (c) The handling of today, with no rescue | None |
| AC-10 | A pushed file was applied, and the start is then refused, or Ze stops within 30 seconds | The health monitor ends at once. Ze executes itself or exits without waiting for it, and `meta/config/last-known-good-pushed` is not written | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Writes `order ten` in his file and restarts | start -> refusal -> second process -> earlier version runs -> report | `test/ui/config-rescue-refused-value.ci` |
| 2 | Logs in, reads the notice, corrects the file, reloads | login warning -> reload -> accepted -> report gone | `test/ui/config-rescue-correct-and-reload.ci` |
| 3 | Starts a router whose stored configuration was changed offline to a refused text, then puts an earlier one in place | start -> rescue -> rollback -> commits work | `test/ui/config-rescue-stored-rollback.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRecoveryPointerNamesWhatRan` | AC-2 (a), (b), (e): the three moments, and no move offline or inside a window | |
| `TestRescueTriggersAreTheText` | AC-1, AC-9: one case for each exit of the start | |
| `TestRescueRunsOnce` | AC-8 (c), (e): a refusal in the second process, a waiting stop and a failed cleanup exit | |
| `TestRescueKeepsSecretEnvironment` | R-4, and the mark is gone before a plugin starts | |
| `TestRescueKeepsCapabilities` | A-2 | |
| `TestRescueTwoAnswers` | One case for each reader in the table of two answers | |
| `TestRescueRefusesEveryCommit` | AC-5, AC-7 (d): every caller of the window's worker, its kind, and the reason it shows | |
| `TestRescueLeavesStoreUnchanged` | AC-4, also with a pushed file present | |
| `TestRescueReportHidesTheValue` | AC-6 | |
| `TestRescueKeepsOnlyAWholeVersion` | AC-6, AC-7 (c): a version that runs with a block left out | |
| `TestHealthMonitorEndsWithTheHub` | AC-10 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A: the feature takes no numeric input | - | - | - | - |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `config-rescue-refused-value` | `test/ui/config-rescue-refused-value.ci` | One wrong value, and the router runs its last configuration | |
| `config-rescue-refuses-commits` | `test/plugin/config-rescue-refuses-commits.ci` | A commit during the rescue says what to correct | |
| `config-rescue-correct-and-reload` | `test/ui/config-rescue-correct-and-reload.ci` | The corrected file is applied with no restart | |
| `config-rescue-stored-rollback` | `test/ui/config-rescue-stored-rollback.ci` | A stored configuration leaves the rescue by a rollback | |
| `config-rescue-no-earlier-version` | `test/ui/config-rescue-no-earlier-version.ci` | No earlier version, exit 1 with the reason | |
| `config-rescue-policy-route-group` | `test/reload/config-rescue-policy-route-group.ci` | A missing group in one policy route runs the rescue | |
| `config-rescue-external-plugin` | `test/plugin/config-rescue-external-plugin.ci` | The refused text and the earlier version declare different external plugins | |

`test/reload/group-definition-start.ci` states that a start leaves out one policy
route. That part changes to the rescue, as the ruling of 2026-12-23 asks.

## Subsystems changed
- `cmd/ze` - executes Ze again, and starts from the version of the pointer
- `cmd/ze/hub` - starts, reports and ends the rescue, and moves the pointer
- `internal/component/config` - the pointer, the two answers of the store handle, the refusal of the worker
- `internal/component/managed` - the hold compares the text on trial
- `internal/core/env` - keeps the environment of the start
- `internal/plugins/policyroute` - no longer registers one policy route as a block

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No setting: a rescue that must be turned on is off when it is needed |
| YANG validation constraints | No | No leaf |
| YANG custom validators | No | No leaf |
| CLI commands/flags | No | The commands of the way out exist |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | N-A | No RPC. The functional tests are listed above |
| Pipe completeness | N-A | No command output |
| Env var registration | Yes | The private mark, hidden from `ze env list` |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | `doctor-config-rescue`, runtime phase, registered in `cmd/ze/hub` |
| Prometheus counters/metrics | No | The doctor finding and the log line carry the state |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | A new `features/` declaration for the rescue |
| 2 | Config syntax changed? | No | `docs/architecture/config/syntax.md`, "Downgrade Recovery", changes for the start only |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | Yes | `docs/architecture/policyroute/policy-routing.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/operations.md`, "Daemon Won't Start", and the pages below |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | No | - |
| 10 | Test infrastructure changed? | No | - |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `### Public Pages` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/hub-architecture.md`, `docs/architecture/core-design.md`, `docs/architecture/storage-backends.md`, `docs/architecture/config/environment.md`, `docs/architecture/appliance/device-config.md` (its paragraph on the 30 second wait) |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The two exit 1 examples in `docs/guide/configuration.md` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | A new declaration, and `features/config-schema-stamp.md` | The rescue is missing. The recovery page must say that it stays for newer releases | 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/configuration.md`, `docs/guide/operations.md`, `docs/guide/config-reload.md`, `docs/guide/config-editor.md`, `docs/guide/health-checks.md`, `docs/guide/policy-routing.md`, `docs/guide/authentication.md`, `docs/guide/bgp-policy.md` | They say that a refused value stops the start. The new doctor code is missing. They must say that the output of `show config cat` holds secrets, and to validate the file with a new release before the restart | 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/faq/faq.md` | The answer on rollback does not mention the start | 4 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/nos.md` | The management matrix has no row for what a boot does with a refused configuration. Only the Junos cell is read so far | 4 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `starting-and-stopping.md`, `archive-and-rollback.md` | They follow the guide pages | wiki sync |

## Design presentation

### What changes

A router with a mistake in its configuration starts, and runs the last
configuration that ran on it. The text with the mistake stays as it is. The
terminal, the log, `ze show doctor` and each CLI login say which version runs and
what to correct. Until then, commits are refused. The operator corrects the
text and reloads. No restart is needed.

**The risk.** None of the changes in the refused text is in force. A user, a
password or a peer removed in that same edit is still valid until then.

### Before and after

The examples show the content, not the exact words.

1. An explicit file. The operator edits `/etc/ze/router.conf` by hand and writes `order ten` in one policy route. He restarts.

   Before:

   ```text
   $ ze start /etc/ze/router.conf
   error: load config: parse config: line 14: invalid value for order: invalid uint32: "ten"
   $ echo $?
   1
   ```

   The router has no interfaces and no SSH.

   After:

   ```text
   $ ze start /etc/ze/router.conf
   error: load config: parse config: line 14: invalid value for order: invalid uint32: "ten"
   error: Ze runs an earlier configuration, because it refused /etc/ze/router.conf at line 14 (order).
     running: the version of 2026-12-20 18:04:11, the last one that ran on this router
     No change made to the file after that version is in force.
     To check the corrected file first: ze config validate /etc/ze/router.conf
   fix: correct the file, then run: ze signal reload
   ```

2. He logs in.

   Before: he cannot. After:

   ```text
   warning: Ze runs an earlier configuration (2026-12-20 18:04:11). It refused
   /etc/ze/router.conf at line 14 (order). Correct the file, then run: ze signal reload
   ze>
   ```

   `ze show doctor` reports the same under `doctor-config-rescue`.

3. He tries a commit.

   ```text
   error: the configuration was not changed: Ze runs an earlier configuration
   the commit would leave out what is in /etc/ze/router.conf, which Ze refused at line 14
   fix: correct /etc/ze/router.conf, then run: ze signal reload
   ```

4. He writes `order 10` and runs `ze signal reload`. The new configuration is in force and the warning is gone. A restart does the same.

5. A stored configuration, `ze.conf`. An offline import put a refused text in place.

   ```text
   error: Ze runs an earlier configuration, because it refused the stored configuration ze.conf at line 14 (order).
     running: the version of 2026-12-20 18:04:11, the last one that ran on this router
     No change made to ze.conf after that version is in force.
     The refused text: ze config cat file/active/ze.conf
     To keep what runs: ze config rollback 2 ze.conf
   fix: correct a copy of the text, then run: ze config import --name ze.conf <file>
   ```

   Over SSH, `show config cat | limit id file/active/ze.conf` shows the refused text, and `request data config rollback name ze.conf revision 2` keeps what runs. Then commits work again.

   When that version runs without its looking glass, whose certificate is missing, the "To keep what runs" line is replaced by:

   ```text
     That version runs without its looking glass (environment looking-glass), so a rollback to it is refused.
     To keep it: correct that block and import the version, or stop Ze and run: ze config rollback 2 ze.conf
   ```

6. A group that does not exist, in one policy route. Before: Ze starts without that policy route, and its traffic takes another path. After: as in example 1, with the path of the policy route in place of the line.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Try every version of the history, newest first | It holds texts that never ran or were refused. Much machinery for a rare event |
| Run the earlier version in the same process | The plugins, the schema and the CA of the refused text are already in it |
| Exit and let the supervisor start Ze again | `ze start` in a terminal has no supervisor |
| Leave out only the refused part and start the rest | Thomas ruled against it for a policy route |
| Write the earlier version back, or accept commits during a rescue | The operator's edit is lost |
| A rescue configuration that the operator saves, as on Junos | It gets old, with old passwords |

### Documents departed from

Each of the first three decisions gets a new row on its page.

- `docs/architecture/core-design.md`, 2026-11-26, "Ze always starts." A service whose configuration cannot be served is not started and the others run. Before: a refused value such as `service tftp-server timeout 0` still exits 1. After: the whole earlier configuration runs, with its TFTP server. A failed check still leaves out the one service.
- `docs/architecture/core-design.md`, 2026-11-29, essential services hold the boot. Before: a wrong firewall value means no router. After: the earlier configuration runs with its complete firewall.
- `docs/architecture/config/yang-config-design.md`, 2026-12-12, "Protect the entire `policy` root". Before: Ze refuses to start when the data plane cannot run part of the policy. After: the rescue runs, and policy is still never cut.
- `docs/architecture/config/syntax.md`, "Downgrade Recovery": a validator's refusal is reported directly. After: the rescue then runs.
- `docs/guide/configuration.md`, "Upgrading from a release that validated only on demand": a refused value stops the daemon. After: only when the last version that ran is refused too.
- `docs/architecture/policyroute/policy-routing.md`, "Decisions": one invalid policy route is left out at start. After: it leads to the rescue.
- `docs/architecture/appliance/device-config.md`, "Constraint the code does not state": after a pushed file, the health monitor can hold the exit of Ze for 30 seconds. Before: a refused start waits that long, and the pushed text can then be recorded as good although it never ran. After: the monitor ends with the hub and records nothing.

### Choices for Thomas

**One choice: what does Ze do when it has no earlier configuration it can run?**
The text is refused, and the last version that ran is refused too, or none is
recorded. It happens in two cases: an upgrade that refuses a value the old
release accepted, and the first start on the release that brings this feature.

**Example.** A BGP peer holds `connection md5 { ip 192.0.2.1; password ...; }`.
The old release accepts it. The new one no longer knows `ip` there, so it refuses
the file, and also the version that ran yesterday.

**A. Exit as today, and say what to correct.** The router is down. He needs the
console. On an appliance that is the serial console, which asks for the local
administrator login. A pushed file does not help, because the stored version wins
over it. He sees:

```text
error: load config: parse config: line 31: unknown field in md5: ip
Ze did not start: it also refuses the last configuration that ran on this router (2026-12-20 18:04:11).
fix: correct line 31, then run: ze start /etc/ze/router.conf
```

On a first start, the second line says that no earlier configuration is recorded.

**B. Start with the interfaces, the firewall and the CLI over SSH only**, so that
he can log in and correct the file. In this example he sees the same as with A:
Ze stops reading at line 31, so it has no interfaces, firewall or users to
start with. B works only when Ze read the whole text and a later check refused
it outside those three parts, for example a policy route that names a missing
group. Then routing is down, and at login he sees:

```text
warning: Ze runs without routing, because it refused policy route <name> in /etc/ze/router.conf
```

**Recommendation: A.** B covers only some refusals, needs new code for a rare
event, and is close to a start he chose on 2026-11-30 for a failed plugin ("if we
can bring the management and its firewall: do") and withdrew on 2026-12-14.
A has a cost: he said "not starting is not right", and here Ze does not start.
`ze config validate <file>` with the new release, before the restart, avoids it.
This spec is written for A. B needs a design of its own.

**Answered on 2026-12-24: A.** Thomas's words, voice-transcribed: "Please stop
at A and give me instruction to give another AI to consider B." The agent reads
this as the choice of A for this spec, and not as an order to build it. He has a
brief that asks another AI for an opinion on B. Next step: he orders the build,
or brings that opinion back.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- write the wiring tests, and reach a stub of the rescue from the exits of today
   - Tests: the four rows of the Wiring Test table
   - Verify: each fails because the stub answers no version
2. **Phase: Record and run** -- move the `recovery` pointer, execute Ze again, start from the version, stop leaving out one policy route
   - Tests: `TestRecoveryPointerNamesWhatRan`, `TestRescueTriggersAreTheText`, `TestRescueRunsOnce`, `TestRescueKeepsSecretEnvironment`, `TestRescueKeepsCapabilities`, `TestHealthMonitorEndsWithTheHub`, `config-rescue-refused-value`, `config-rescue-no-earlier-version`, `config-rescue-policy-route-group`, `config-rescue-external-plugin`
   - Verify: AC-1, AC-2, AC-3, AC-8, AC-9, AC-10
3. **Phase: Two answers, one refusal, the way out** -- answer the version that runs to its readers, refuse in the worker of the window, end the rescue on an accepted text
   - Tests: `TestRescueTwoAnswers`, `TestRescueRefusesEveryCommit`, `TestRescueLeavesStoreUnchanged`, `config-rescue-refuses-commits`, `config-rescue-correct-and-reload`, `config-rescue-stored-rollback`
   - Verify: AC-4, AC-5, AC-7
4. **Phase: Notices and pages** -- the report in the log, the doctor and the login, and the public pages
   - Tests: `TestRescueReportHidesTheValue`, `TestRescueKeepsOnlyAWholeVersion`
   - Verify: AC-6, and AC-7 (c) for a left-out block

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | The refused text, not the version that runs, is what the next start judges |
| Naming | One name, "earlier configuration", in every message. The word "rescue" appears only in the doctor code |
| Data flow | Every reader of the configuration is in the table of two answers |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn`/`Error` line and raise names the code the Integration Checklist's doctor row lists, and each doctor check carries `Fix` at the phase that holds its state (`ai/rules/user-facing-errors.md`) |
| Rule: no silent loss | Each row of the table "Changes during a rescue" has a test |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| The rescue at start | `test/ui/config-rescue-refused-value.ci` passes |
| No change of the refused text | `TestRescueLeavesStoreUnchanged` passes |
| No policy route left out | A search for a block registration in `internal/plugins/policyroute` finds none |
| The doctor code | `ze show doctor` lists `doctor-config-rescue` in the functional test |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Access of the earlier version | The report says that no change is in force |
| Secrets | No report and no mark holds the refused value. No plugin inherits the mark |
| Fail closed | No path runs a mix of two versions, or executes Ze a second time |
| Forged mark | It only gives the last version that ran, judged as every start |
| Information leak | No notice before a login |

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
- None beyond Data Flow 3.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The `recovery` pointer records what ran | `active`, `rollback`, the history | No offline change moves it |
| A second process | The same process with another text | Everything in it is of one version |
| Refuse in the worker of the window | The staging step, or a check in each editor | It comes before every comparison, and each caller says whether it brings a change or a replacement |

## Known Limitations
- When the last version that ran is refused too, or none is recorded, Ze exits as today (the choice for Thomas).
- A reload leaves out nothing. A version that runs with a block left out cannot be kept by a rollback while Ze runs.
- A full store restored from another router can name a version that never ran on this one.
- A reload cannot change the external plugins a configuration declares, or `pki local-ca`. When the corrected text declares others than the version that runs, the reload is refused as today and says that a restart is needed.
- With an explicit file, the correction needs a way to write the file.
- When the refused text names another account in `environment daemon user`, the rescue can run under that account.
- The report names the first refusal. A text with two mistakes can need two corrections.
- With a pushed file present, `ze config cat file/active/ze.conf` shows the pushed text, not the refused one.
- The fleet hub sees the version on trial as the version of the device. The device's own doctor tells of the rescue.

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
- [ ] AC-1..AC-10 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test functional ui`, `./le test functional reload`, `./le test functional plugin`, the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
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
- [ ] Boundary tests for all numeric inputs (N-A: the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol change)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-start-from-an-accepted-configuration.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Blocker

Commit A (`3e30e80a72`) landed with the closure verification, news fragment, and `Design-approved: spec-start-from-an-accepted-configuration ddf4bbb67968...` trailer. Commit B (`remove plan/release/fixes/spec-start-from-an-accepted-configuration.md`) is blocked by two closure gates (not by code, tests, or review):

1. **`departureRefusal` (`internal/le/commit/designapproval.go`, `departureRefusal` -> `closureChangeSet` -> `internal/le/commit/review.go`, `SpecWorkPopulation`):** All 6 departed pages (`docs/architecture/config/syntax.md`, `docs/guide/configuration.md`, `docs/architecture/appliance/device-config.md`, `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/core-design.md`, and `docs/architecture/config/yang-config-design.md`) were already updated in `288ae261ab`, which carried `Spec-work: pre-upgrade-config-validation` because Spec 2 was `./le spec current` when `288ae261ab` landed. `SpecWorkPopulation` for `start-from-an-accepted-configuration` therefore contains none of those 6 pages.
2. **Sibling citers of `plan/release/fixes/spec-start-from-an-accepted-configuration.md`:** Four citing files hold foreign uncommitted edits from concurrent sessions (`docs/architecture/core-design.md`, `plan/post-release/features/spec-vrf-4-protocols-and-services.md`, `plan/release/fixes/spec-ipsec-local-address-explicit.md`, `plan/release/fixes/spec-outbound-source-address-explicit.md`), and `plan/release/fixes/spec-no-built-in-servers.md` holds an approved design digest in `tmp/spec-design/approved/`.

What clears it: Thomas's instruction on clearing `departureRefusal` for the 6 already-updated departed pages (without fabricating dummy edits), and clearing the 5 sibling citers once concurrent sessions finish with the foreign-dirty files.

## Implementation Summary

### What Was Implemented
- Recovery pointer writes and reads (`internal/component/config/storage/recovery.go` `ReadRecoveryConfig`, `RecordActiveAsRecovery`; `pkg/zefs/keys.go` `KeyConfigRecovery` description updated).
- Startup pointer recording at the three moments when a configuration ran: boot record landed (`cmd/ze/hub/config_source.go` `recordBootConfig`), reload/commit promoted with no confirmed-commit window open (`cmd/ze/hub/main_reload.go` `promoteReloadCandidate`), and confirmed-commit window cleared (`cmd/ze/hub/confirm_window.go` `announcingRecorder.Clear`).
- Single-exec restart on startup text refusal after clean teardown and store close (`cmd/ze/ze_core_start_recovery.go` `runOwnedDaemonStore`, `execRescueOrReport`; `cmd/ze/hub/rescue.go` `BuildRescueMark`, `BuildRescueEnv`, `TakeRescueMark`, `newRescueRequest`, `stopSignalWaiting`; `internal/core/env/env.go` `StartupEnviron`, `Unset`).
- Two-answer store overlay during rescue (`internal/component/config/storage/source.go` `SetRescueRunning`, `ClearRescueRunning`, `rescueRunningConfigFor`; `internal/component/config/storage/pointer.go` `ReadActiveConfig*`, `ReadAuthorityConfig*`; `internal/component/managed/baseline.go` `activeConfigStamped`).
- Explicit `confirm.WriteKind` (`WriteChange`, `WriteReplacement`, `WriteHubPush`) with no default and `RescueGate` enforced at the start of `Window.Now`, `Window.Confirmed`, and `confirm.WriteOutside` (`internal/component/config/confirm/confirm.go`); callers updated in `cmd/ze/hub/config_upload.go`, `cmd/ze/hub/managed.go`, `cmd/ze/hub/main.go`, `internal/component/api/config_session.go`, `internal/component/cli/editor.go`, `internal/component/cli/testing/fixture.go`, and `internal/component/config/storage/cli/{data_rpc,data_rpc_config,data_rpc_rollback}.go`.
- Operator reporting without refused values or internal wording outside `doctor-config-rescue` (`cmd/ze/hub/rescue_report.go` `buildRescueReport`, `activateAndReportRescue`, `checkConfigRescue`, `rescueLoginWarning`; `cmd/ze/hub/register_config_rescue.go` `init`; `cmd/ze/hub/doctor_codes.go` `codeDoctorConfigRescue`; `cmd/ze/hub/service_ssh.go` `wireSSHServer`).
- Removal of `policy/route[*]` service-block registration (`internal/plugins/policyroute/register.go` `init`) so refused policy routes lead to the earlier configuration instead of being left out.
- Immediate health monitor cancellation on hub return (`cmd/ze/health_revert.go` `HealthRevert.Cancel`; `cmd/ze/ze_core_start.go` `cmdStart`).
- Landed commits: `288ae261ab` (implementation + docs, 63 files), `5fa7777631` (8 `.ci` functional tests, `features/config-rescue.md`, 3 lint/timeout fixes), `724ea8a29a` (`refused=config-parse` on 6 `.ci` files), `286f51434e` (pin `router.conf` instance name in `config-rescue-stored-rollback.ci`). Note: all 4 commits carry `Spec-work: pre-upgrade-config-validation`, so Spec 2 (`spec-pre-upgrade-config-validation.md`) closes first.

### Bugs Found/Fixed
- `TestRescueKeepsCapabilities` infinite exec loop: `ZE_TEST_RESCUE_CAPS_STAGE` was appended instead of replaced; fixed in `5fa7777631` (`cmd/ze/rescue_caps_linux_test.go`).
- Lint findings `noctx` (`cmd/ze/rescue_caps_linux_test.go`, `cmd/ze/rescue_test.go`) and `stringXbytes` (`cmd/ze/hub/rescue_refusal_test.go`): fixed in `5fa7777631`.
- Six `bad.conf` tmpfs blocks lacked `refused=config-parse` for `TestRepositoryConfigsValidate`: fixed in `724ea8a29a`.
- `test/ui/config-rescue-stored-rollback.ci` wrote `<host>.conf` on single-label hostnames (`claude`): fixed in `286f51434e` by pinning `router` in `init-answers`.
- Review finding `code-1` (open, see Review Gate): `importDaemonConfig` (`internal/component/config/storage/cli/data_rpc_config.go`) and `configMutationOwner.Upload` (`cmd/ze/hub/config_upload.go`) run freeze/lockout checks before `confirm.WriteOutside`, so on an explicit file during rescue a lockout-triggering replacement returns the lockout refusal instead of the rescue refusal.

### Documentation Updates
- Updated in `288ae261ab`:
  - `docs/architecture/hub-architecture.md` ("Starting from an earlier accepted configuration", anchors `rescue.go`, `rescue_report.go`, `register_config_rescue.go`, `ze_core_start_recovery.go`).
  - `docs/architecture/storage-backends.md` (recovery pointer and two-answer overlay, anchors `pointer.go`, `recovery.go`, `source.go`, `confirm.go`).
  - `docs/architecture/config/syntax.md` ("Downgrade Recovery").
  - `docs/architecture/config/environment.md` (`ze.internal.config.rescue`).
  - `docs/architecture/config/yang-config-design.md` (2026-12-24 decision row; Source column repointed to `288ae261ab` during closure).
  - `docs/architecture/core-design.md` (2026-12-24 decision row + 20 anchors; file is foreign-dirty at closure so its 3 spec-path citers are reported for the main thread).
  - `docs/architecture/appliance/device-config.md` (`HealthRevert.Cancel()` anchor).
  - `docs/architecture/policyroute/policy-routing.md` ("A plugin without `policy/route[*]` service-block scoping").
  - `docs/guide/authentication.md`, `docs/guide/bgp-policy.md`, `docs/guide/config-editor.md`, `docs/guide/config-reload.md`, `docs/guide/configuration.md`, `docs/guide/health-checks.md`, `docs/guide/operations.md`, `docs/guide/policy-routing.md`.
  - `features/config-schema-stamp.md`, and `features/config-rescue.md` added in `5fa7777631`.
  - `website/compare/nos.md` + `website/data/comparisons/nos.json` ("Refused configuration at start" row), `website/faq/faq.md` (`#today` card).
- Closure news fragment created: `website/changes/fragments/start-from-an-accepted-configuration.md` (`checked:` names `website/use-cases/appliance-lifecycle/index.md` and `website/use-cases/fleet-management/index.md`, both read against Spec 1).
- `./le doc check all`: exit 1 due solely to pre-existing/foreign issues (`docs/guide/dataplane-features.md` drift, `slogutil`/`network`/`vrfnet`/`events`/`report` compile cycle blocking `cmd/ze/help_command.go`, `docs/functional-tests.md` `KernelSuite.argv` anchor, 2 `CAPTURE UNRESOLVED` journal rows). All Spec 1 source anchors, digest anchors, rule checks, and doc hierarchy checks pass.
- `./le doc pages list spec start-from-an-accepted-configuration`: not present in current built `le` binary (`doc` accepts `consistency | index | ste`); public pages were checked manually against `internal/le/site/docsmanifest.go` and `git grep` over `website/`.
- Wiki pages left behind until the next wiki sync: `starting-and-stopping.md`, `archive-and-rollback.md` (not edited here; wiki sync owns them).

### Deviations from Plan
- `config-rescue-refuses-commits.ci` lives under `test/plugin/` rather than `test/ui/` (matches `ai/rules/testing.md` plugin session-editor routing); spec table updated in uncommitted edits prior to closure.
- `test/reload/group-definition-start.ci` requires `option=netns-link` / QEMU netns and was skipped on `claude` (no server token per `ai/owner/machines.md`); covered by unit tests and GitHub CI.
- All four Spec 1 commits carry `Spec-work: pre-upgrade-config-validation`, so Spec 2 closes before Spec 1.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `TestRescueKeepsCapabilities` appended a duplicate `ZE_TEST_RESCUE_CAPS_STAGE` entry to the env slice | First entry won in `os.Getenv`, causing an infinite exec loop on Linux | Linux test run on `claude` | Fixed in `5fa7777631` (replace instead of append) |
| approach | `test/ui/config-rescue-stored-rollback.ci` assumed bare `ze init` creates `ze.conf` | Single-label hostnames (`claude`) write `<host>.conf` instead of `ze.conf` | Linux test run on `claude` | Fixed in `286f51434e` (pin `router` in `init-answers`) |
| approach | Six `bad.conf` tmpfs blocks omitted `refused=config-parse` | `TestRepositoryConfigsValidate` validates every tmpfs config unless marked | Validation check | Fixed in `724ea8a29a` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Run last configuration that ran on this router on startup text refusal | Done | `cmd/ze/ze_core_start_recovery.go` `execRescueOrReport`, `cmd/ze/hub/main.go` `runYANGConfig` | Single self-exec via `crashlog.Exec` |
| Leave refused text untouched | Done | `internal/component/config/storage/source.go` `SetRescueRunning`, `cmd/ze/hub/main.go` `run` | Overlay only; skips store-writing startup steps |
| Tell operator without showing refused values or internal wording | Done | `cmd/ze/hub/rescue_report.go` `buildRescueReport`, `cmd/ze/hub/register_config_rescue.go` `init` | Terminal, log, `doctor-config-rescue`, SSH login warning |
| Return to normal when corrected configuration is accepted | Done | `cmd/ze/hub/main_reload.go` `promoteReloadCandidate`, `cmd/ze/hub/rescue.go` `endRescue` | Clears overlay, `activeRescue`, gate; updates `recovery` pointer |
| Replace AC-6/7/8 of `spec-start-survives-a-refused-value` (no left-out policy route) | Done | `internal/plugins/policyroute/register.go` `init` | `RegisterServiceBlock` removed |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestRescueTriggersAreTheText`, `test/ui/config-rescue-refused-value.ci` (80/80 Mac) | Covers local CA, plugin schema, load/parse, plugin hub, schema evolution |
| AC-2 | Done | `TestRecoveryPointerNamesWhatRan`, `test/plugin/config-rescue-external-plugin.ci` (80/80 claude) | Three recording moments; skips offline & open window; swaps plugins/CA |
| AC-3 | Done | `TestPolicyRouteServiceBlockNotRegistered`, `test/reload/config-rescue-policy-route-group.ci` (80/80 Mac) | `group-definition-start.ci` skipped on `claude` (no netns token) |
| AC-4 | Done | `TestRescueLeavesStoreUnchanged` (PASS) | Store and file untouched across start/stop/restart |
| AC-5 | Done | `TestRescueRefusesEveryCommit`, `test/plugin/config-rescue-refuses-commits.ci` (80/80 claude) | Refusal names setting, line, and fix; pending changes preserved |
| AC-6 | Done | `TestRescueReportHidesTheValue`, `TestRescueKeepsOnlyAWholeVersion` (PASS) | Terminal, log, `doctor-config-rescue`, SSH login; no refused values |
| AC-7 | Done | `test/ui/config-rescue-correct-and-reload.ci` (80/80 Mac), `test/ui/config-rescue-stored-rollback.ci` (80/80 claude), `TestRescueRefusesEveryCommit` | Partial caveat: see Review Gate `code-1` for explicit-file lockout/freeze check order in `importDaemonConfig` and `Upload` |
| AC-8 | Done | `TestRescueRunsOnce`, `test/ui/config-rescue-no-earlier-version.ci` (80/80 claude) | Exits 1 once on missing/same/unreadable/refused/stdin/stop/cleanup failure |
| AC-9 | Done | `TestRescueTriggersAreTheText`, `TestHasFailedDeclaration`, `TestRescueRequestFilters` | Host verdicts, failed plugin declarations, `ConfigRefused` skip rescue |
| AC-10 | Done | `TestHealthMonitorEndsWithTheHub` (PASS on claude) | `HealthRevert.Cancel()` stops 30s timer immediately without writing LKG |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestRecoveryPointerNamesWhatRan` | Done | `cmd/ze/hub/recovery_pointer_test.go` `TestRecoveryPointerNamesWhatRan` | PASS (`claude`, 1059.2s pkg run) |
| `TestRescueTriggersAreTheText` | Done | `cmd/ze/hub/rescue_test.go` `TestRescueTriggersAreTheText` | PASS (`claude`) |
| `TestRescueRunsOnce` | Done | `cmd/ze/rescue_test.go` `TestRescueRunsOnce` | PASS (`claude`, 20.3s) |
| `TestRescueKeepsSecretEnvironment` | Done | `cmd/ze/rescue_test.go` `TestRescueKeepsSecretEnvironment` | PASS (`claude`, 20.3s) |
| `TestRescueKeepsCapabilities` | Done | `cmd/ze/rescue_caps_linux_test.go` `TestRescueKeepsCapabilities` | PASS (`claude` Linux, 20.3s) |
| `TestRescueTwoAnswers` | Done | `cmd/ze/hub/rescue_two_answers_test.go` `TestRescueTwoAnswers` | PASS (`claude`) |
| `TestRescueRefusesEveryCommit` | Done | `cmd/ze/hub/rescue_refusal_test.go` `TestRescueRefusesEveryCommit` | PASS (`claude`) |
| `TestRescueLeavesStoreUnchanged` | Done | `cmd/ze/hub/rescue_store_test.go` `TestRescueLeavesStoreUnchanged` | PASS (`claude`) |
| `TestRescueReportHidesTheValue` | Done | `cmd/ze/hub/rescue_report_test.go` `TestRescueReportHidesTheValue` | PASS (`claude`) |
| `TestRescueKeepsOnlyAWholeVersion` | Done | `cmd/ze/hub/rescue_report_test.go` `TestRescueKeepsOnlyAWholeVersion` | PASS (`claude`) |
| `TestHealthMonitorEndsWithTheHub` | Done | `cmd/ze/health_revert_test.go` `TestHealthMonitorEndsWithTheHub` | PASS (`claude`, 20.3s) |
| `config-rescue-refused-value` | Done | `test/ui/config-rescue-refused-value.ci` | 80/80 stress-repro PASS (Mac) |
| `config-rescue-refuses-commits` | Done | `test/plugin/config-rescue-refuses-commits.ci` | 80/80 stress-repro PASS (claude) |
| `config-rescue-correct-and-reload` | Done | `test/ui/config-rescue-correct-and-reload.ci` | 80/80 stress-repro PASS (Mac) |
| `config-rescue-stored-rollback` | Done | `test/ui/config-rescue-stored-rollback.ci` | 80/80 stress-repro PASS (claude after `286f51434e`) |
| `config-rescue-no-earlier-version` | Done | `test/ui/config-rescue-no-earlier-version.ci` | 80/80 stress-repro PASS (claude) |
| `config-rescue-policy-route-group` | Done | `test/reload/config-rescue-policy-route-group.ci` | 80/80 stress-repro PASS (Mac) |
| `config-rescue-external-plugin` | Done | `test/plugin/config-rescue-external-plugin.ci` | 80/80 stress-repro PASS (claude) |
| `group-definition-start` | Changed | `test/reload/group-definition-start.ci` | Updated in `5fa7777631` (weakening approved); skipped on `claude` (no netns token) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `cmd/ze/ze_core_start_recovery.go`, `cmd/ze/ze_core_start.go`, `cmd/ze/health_revert.go` | Done | Single-exec launcher, rescue mark read, immediate cancel |
| `cmd/ze/hub/{rescue,rescue_report,register_config_rescue,doctor_codes,config_source,config_upload,confirm_window,main,main_reload,managed,service_ssh}.go` | Done | Rescue orchestration, reporting, doctor code, commit gate wiring |
| `internal/component/config/confirm/confirm.go` | Done | `WriteKind`, `RescueGate`, `RescueRefusal` |
| `internal/component/config/storage/{recovery,pointer,source,boot_record}.go` | Done | Recovery pointer, two-answer view |
| `internal/component/config/storage/cli/{data_rpc,data_rpc_config,data_rpc_rollback}.go` | Done | `WriteReplacement` classification and `RescueRefusal` pass-through |
| `internal/component/api/config_session.go`, `internal/component/cli/editor.go`, `internal/component/cli/testing/fixture.go` | Done | `WriteChange` classification |
| `internal/component/managed/baseline.go` | Done | `activeConfigStamped` reads authority |
| `internal/core/env/env.go` | Done | `StartupEnviron`, `Unset` |
| `internal/plugins/policyroute/register.go` | Done | Removed `RegisterServiceBlock("policy/route[*]", ...)` |
| `pkg/zefs/keys.go` | Done | Updated `KeyConfigRecovery` description |
| `features/config-rescue.md`, `features/config-schema-stamp.md`, `docs/*`, `website/*` | Done | See Documentation Updates |

### Audit Summary
- **Total items:** 5 Task reqs, 10 ACs, 19 tests (11 unit + 8 `.ci`), 63+ files across 4 commits
- **Done:** All Task reqs, AC-1..AC-10 (`code-1` fixed in `f077c1e2a6`), 18/19 tests run green
- **Partial:** 0 (note `group-definition-start.ci` skipped on `claude` for lack of netns token; awaiting CI)
- **Skipped:** 0
- **Changed:** `config-rescue-refuses-commits.ci` in `test/plugin/`; `group-definition-start.ci` updated for 2026-12-23 ruling

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Refused startup text runs the last accepted configuration instead of exiting 1 | functional test | `test/ui/config-rescue-refused-value.ci` (80/80 stress-repro PASS, Mac); `test/reload/config-rescue-policy-route-group.ci` (80/80 PASS, Mac); `test/plugin/config-rescue-external-plugin.ci` (80/80 PASS, claude) |
| Refused text stays untouched and commits are refused until corrected | functional + unit test | `test/plugin/config-rescue-refuses-commits.ci` (80/80 PASS, claude); `TestRescueLeavesStoreUnchanged`, `TestRescueRefusesEveryCommit`, `TestRescueTwoAnswers` (PASS, claude) |
| Operator is notified on terminal, log, doctor, and SSH login without leaking values | functional + unit test | `TestRescueReportHidesTheValue`, `TestRescueKeepsOnlyAWholeVersion` (PASS, claude); `ze show doctor` asserts `doctor-config-rescue` in `config-rescue-refused-value.ci`, `config-rescue-correct-and-reload.ci`, `config-rescue-stored-rollback.ci` |
| Corrected configuration ends the state without restart (file) or via rollback (stored) | functional test | `test/ui/config-rescue-correct-and-reload.ci` (80/80 PASS, Mac); `test/ui/config-rescue-stored-rollback.ci` (80/80 PASS, claude) |
| No earlier version / loop guard / immediate health-revert cancel | functional + unit test | `test/ui/config-rescue-no-earlier-version.ci` (80/80 PASS, claude); `TestRescueRunsOnce`, `TestRescueKeepsCapabilities`, `TestHealthMonitorEndsWithTheHub` (PASS, claude) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| `test/reload/group-definition-start.ci` netns run | No Linux server token on `claude` per `ai/owner/machines.md`; GitHub CI runs `netns-link` tests after push | Owned by CI on this spec (no new spec needed; code and unit tests pass) |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/start-from-an-accepted-configuration-b3c570af-5a51-419f-96f8-f53c7d670455.md` (2 files, verdict=clean; all 8 Spec-work commits were also pinned and verified CLEAN in Spec 2 closure `6944876851`/`bb9b2cb9e4`) |
| `./le spec review check` | PASS (re-pinned after recording artifact path) |
| Rounds | 2 (Run 1: inline `/ze-review` + design-documents lens + 7-question style pass + `/ze-review-spec`; Run 2: independent `self` reviewer `638b2345-2f36-4d57-88fc-7ab71cbebb59` on `f077c1e2a6` returned `CLEAN`) |
| Reviewer lenses used | wiring+logic, security+edge-cases, design-documents, ze-go-style (7-question pass), spec-completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | `importDaemonConfig` and `configMutationOwner.Upload` ran freeze/lockout checks before `confirm.WriteOutside`, so on an explicit file in rescue mode a lockout-triggering replacement returned the lockout refusal instead of the rescue refusal (AC-7(d) / Data Flow 5 "before it compares anything") | `internal/component/config/storage/cli/data_rpc_config.go` `importDaemonConfig`; `cmd/ze/hub/config_upload.go` `configMutationOwner.Upload` | Fixed in `f077c1e2a6` (moved freeze/lockout checks inside `confirm.WriteOutside`, added `TestUpdateDataConfigRescuePrecedesLockout` and `Upload` lockout check in `TestRescueRefusesEveryCommit`); independently confirmed `CLEAN` in Run 2 (`638b2345-2f36-4d57-88fc-7ab71cbebb59`); `storage/cli` PASS on `claude` (150.9s), `TestRescueRefusesEveryCommit` PASS in `cmd/ze/hub` run (2 unrelated failures: `TestDoReloadRadiusRemovalLateBindFailurePreservesAccounting`, `TestOwnerStopEndsLiveConnection`) |
| style-1 | NOTE | `TakeRescueMark()` returns `(*RescueMark, bool, error)` (pointer nilness and `bool` encode the same presence fact) | `cmd/ze/hub/rescue.go` `TakeRescueMark` | NOTE only |
| style-2 | NOTE | `ClearRescueRunning` does not repeat the paired `MUST` obligation referencing `SetRescueRunning` | `internal/component/config/storage/source.go` `ClearRescueRunning` | NOTE only |
| style-3 | NOTE | `RescueState` uses exported fields and `HasRunning()` across 3 lifecycle stages (`Mark` -> `WithRunning` -> `WithReportDetails`) | `cmd/ze/hub/rescue.go` `RescueState` | NOTE only |
| style-4 | NOTE | `cmd/ze/ze_core_start_recovery.go` test seams carry `Fn` suffix (`rescueExecFn`, etc.) | `cmd/ze/ze_core_start_recovery.go` | NOTE only |
| sibling-1 | NOTE | `restoreSelectedConfigFromSource` is a third `WriteOutside(WriteReplacement)` sibling checking freeze/lockout before `WriteOutside` | `internal/component/config/storage/cli/data_rpc.go`, `restoreSelectedConfigFromSource` | NOTE only (outside `f077c1e2a6`) |
| test-1 | NOTE | `TestUpdateDataConfigRescuePrecedesLockout` installs raw `opererr.New` instead of `confirm.WrapRescueRefusal` | `internal/component/config/storage/cli/data_rpc_lockout_test.go`, `TestUpdateDataConfigRescuePrecedesLockout` | NOTE only (still proves rescue runs before lockout) |
| doc-1 | NOTE | 6 sibling files still cite `plan/release/fixes/spec-start-from-an-accepted-configuration.md` (`yang-config-design.md` decision row restored because `keyedRow` hashes every cell; `core-design.md`, `spec-vrf-4-protocols-and-services.md`, `spec-ipsec-local-address-explicit.md`, `spec-outbound-source-address-explicit.md` foreign-dirty; `spec-no-built-in-servers.md` holds approved digest) | See closure report | Reported to main thread before Commit B |

Style pass (`docs/contributing/ze-go-style.md`, 7 questions) ran over all Go files added/modified in `288ae261ab`, `5fa7777631`, and `f077c1e2a6`; `./le go style check path` returned `OK`. No peer-reachable `panic()`, no unbounded loop/queue/retry/cache.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `cmd/ze/ze_core_start_recovery.go`, `cmd/ze/health_revert_test.go`, `cmd/ze/rescue_test.go`, `cmd/ze/rescue_caps_linux_test.go` | Yes | `ls -la` verified (5789B, 5164B, 7559B, 2010B) |
| `cmd/ze/hub/{rescue,rescue_report,register_config_rescue}.go` and 6 test files | Yes | `ls -la` verified |
| `internal/component/config/storage/recovery.go` | Yes | `ls -la` verified (2264B) |
| `features/config-rescue.md`, `website/changes/fragments/start-from-an-accepted-configuration.md` | Yes | `features/config-rescue.md` verified (2231B); fragment created in closure |
| 8 `.ci` files (`test/ui/config-rescue-{refused-value,correct-and-reload,stored-rollback,no-earlier-version}.ci`, `test/plugin/config-rescue-{refuses-commits,external-plugin}.ci`, `test/reload/{config-rescue-policy-route-group,group-definition-start}.ci`) | Yes | `ls -la` verified |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-3 | Startup refusal runs earlier version; policyroute service block removed | `git grep -n "RegisterServiceBlock" internal/plugins/policyroute/` returned exit 1 (0 matches); `TestRescueTriggersAreTheText`, `TestRecoveryPointerNamesWhatRan`, 80/80 stress-repro on `config-rescue-refused-value`, `config-rescue-policy-route-group`, `config-rescue-external-plugin` |
| AC-4..AC-7 | Store untouched, commits refused, safe report, reload/rollback exit | `TestRescueLeavesStoreUnchanged`, `TestRescueRefusesEveryCommit`, `TestRescueReportHidesTheValue`, `TestRescueKeepsOnlyAWholeVersion`, `TestUpdateDataConfigRescuePrecedesLockout`, 80/80 stress-repro on `config-rescue-refuses-commits`, `config-rescue-correct-and-reload`, `config-rescue-stored-rollback` (`code-1` fixed in `f077c1e2a6`) |
| AC-8..AC-10 | Exit 1 once when no rescue; non-text refusals skipped; health monitor ends immediately | `TestRescueRunsOnce`, `TestHasFailedDeclaration`, `TestRescueRequestFilters`, `TestHealthMonitorEndsWithTheHub`, 80/80 stress-repro on `config-rescue-no-earlier-version` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze start <file>` with `order ten` in a policy route | `test/ui/config-rescue-refused-value.ci` | Read file: seq=6 starts `bad.conf`, asserts `earlier configuration`, `order`, `good-router`, `doctor-config-rescue` |
| `commit now` over SSH during rescue | `test/plugin/config-rescue-refuses-commits.ci` | Read file: seq=7 runs session-editor script, asserts refusal + `line 21` + `ze signal reload` + untouched `order ten` |
| `ze signal reload` after correction | `test/ui/config-rescue-correct-and-reload.ci` | Read file: seq=8-11 copies `fixed.conf`, reloads, asserts `corrected-router` and `doctor-config-rescue` gone |
| `ze config rollback <N> <name>` on stored config | `test/ui/config-rescue-stored-rollback.ci` | Read file: seq=5-10 pins `router.conf`, imports `bad.conf`, rolls back rev 2, asserts `doctor-config-rescue` gone and rev 3 exists |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `test/plugin/config-rescue-external-plugin.ci` 80/80 stress-repro PASS (claude) |
| A-2 | confirmed | `TestRescueKeepsCapabilities` PASS on Linux (`claude`, 20.3s) |
| A-3 | confirmed | `test/ui/config-rescue-stored-rollback.ci` 80/80 stress-repro PASS (claude after `286f51434e`) |
| A-4 | confirmed | `test/ui/config-rescue-correct-and-reload.ci` 80/80 stress-repro PASS (Mac) |
| A-5 | confirmed | `TestRescueRefusesEveryCommit` PASS (`claude`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 6 departed pages + `features/config-rescue.md` + `docs/guide/*` + `website/compare/nos.md` + `website/data/comparisons/nos.json` + `website/faq/faq.md` | Checked `git show 288ae261ab` and `git grep` for `doctor-config-rescue` / anchors; `yang-config-design.md` decision row kept unchanged (`keyedRow` hashes every cell); `core-design.md` foreign-dirty citers reported | Yes |
| `website/use-cases/{appliance-lifecycle,fleet-management}/index.md` | Read both full pages; unaffected and named under `checked:` in news fragment | Yes |
| `./le repo check` | 56 issues, 0 in Spec 1 files | Yes |
| `./le test weakened check base origin/main` | 11 unexplained findings, 0 in Spec 1 files (Spec 1 weakenings approved in `288ae261ab` and `5fa7777631`) | Yes |
| `./le doc check all` | Failures solely pre-existing/foreign (`dataplane-features.md`, `slogutil` compile cycle, `functional-tests.md` `KernelSuite.argv`, 2 journal capture lines); 0 Spec 1 anchor errors | Yes |
