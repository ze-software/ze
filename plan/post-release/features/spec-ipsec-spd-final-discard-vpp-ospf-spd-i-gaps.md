# Spec: ipsec-spd-final-discard-vpp-ospf-spd-i-gaps

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | `spec-ipsec-spd-final-discard-vpp-ospf` (`696a90b448`) closed `RFC4301-4.4.1-3` whole across Linux XFRM, VPP bound-WAN SPD, and OSPFv3 RFC 4552 manual-key SPDs and closed both VPP and OSPFv3 gaps in `RFC4301-5.2-1` and `RFC4301-5.2-9`. Both rows keep a `{gap}` for three windows. Only the start-up window is this spec's: under ruling 5c, a start goes on when the dataplane refuses the final entry. The two VPP windows are open in `spec-ipsec-vpp-final-entry-before-bind`. This work belongs after the first release, alongside IPsec's post-release conformance work. |
| RFC gaps | RFC4301-5-1, RFC4301-5.2-1, RFC4301-5.2-9 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Track and decide the remaining operational `{gap}` windows on `RFC4301-5.2-1` and `RFC4301-5.2-9` left open after `spec-ipsec-spd-final-discard-vpp-ospf` closed the VPP bound-WAN SPD and OSPFv3 RFC 4552 manual-key gaps:

1. **Explicit `unmatched bypass` configuration: settled 2026-12-29, not a gap.** Under `vpn ipsec unmatched bypass` Ze installs a final BYPASS entry, so every inbound packet meets an SPD-I entry and the MUST has nothing left to discard (RULINGS R28; owner decision of 2026-10-20, `efea677e61`). `696a90b448` recorded it as an open gap, and no owner decision says so. `standards/rfc/corrections/rfc4301.md`, "Correction 2026-12-29", carries the record.
2. **Open, implemented by phases 1 to 4: startup catch-all refusal window (owner ruling 5c, 2026-11-20).** During daemon startup (`assertUnmatched` / `installUnmatchedAtStart` / `recordInterfaceCatchAllAtStart`), if the dataplane refuses catch-all installation, startup logs `doctor-ipsec-spd-catch-all-missing` and stays running until a restart of Ze or a commit that changes `vpn ipsec`, leaving an operational window where an unmatched inbound packet can be delivered.
3. **Moved: VPP binds the WAN interface before the final entry is in.** `plan/post-release/features/spec-ipsec-vpp-final-entry-before-bind.md` owns it.
4. **Moved: a VPP restart under a running Ze.** The same spec owns it.
5. **Moved: a refused commit leaves its operator entries in force.** `plan/post-release/features/spec-ipsec-refused-commit-restores-the-spd.md` owns it, with everything else a refused commit or a failed backend switch leaves behind.

The startup window is a real gap in a MUST, so both rows keep their `{gap}`. Ruling 5c says a start never refuses the IPsec block. The options were:

| Option | What an operator sees when the kernel refuses the final entry at boot | Does the MUST hold? |
|--------|------------------------------------------------------------------------|---------------------|
| Keep 5c as it is | Tunnels come up, clear traffic passes until a restart, `ze doctor` says so | No, disclosed gap |
| Keep 5c and retry (decided) | As above, and Ze tries again on a timer, so the window ends without a restart once the cause is gone | No, but the window is shorter |
| Reverse 5c | The IPsec block is refused: no tunnels, and clear traffic still passes, because no entry was installed | No |
| Block by another mechanism | Traffic is dropped until the entry is in, the router's own SSH and BGP included | Yes |

**Decided 2026-12-29 (coordinator message, marked as authorized): keep 5c and retry on a timer.** The design:

- The worker that already follows interface addresses under the apply lock (`addressWorker`, `dynamic_wan.go`) owns the retry, so no second goroutine reaches the SPD and a retry never runs beside an apply.
- While the start's record says the node-wide final entry, or a bound XFRM interface's own, or an operator entry is refused, the worker tries again every 10 seconds. With nothing refused the timer is not armed.
- A retry keeps the start's rules: each entry the dataplane accepts stays in, and a refusal stops nothing else.
- When the node-wide entry goes in, the discard is recorded in force, `ze doctor` stops reporting it, and one log line says so. The operator entries the start had refused are tried in the same pass, after it and never before. An interface's own final entry recovers apart, and holds nothing else back.
- An operator entry that stays refused is tried again every 10 seconds too, once the node-wide entry is in. A refused bypass under a DISCARD in force can be the one that lets the operator in, so one try is not enough.
- The retry installs no DISCARD while an entry of the running `vpn ipsec policy` is neither installed nor recorded as refused, because that discard could cut the operator off.
- A repeated refusal with the same cause is logged once. A changed cause is logged again.
- The log line and the doctor finding say that Ze tries again by itself, beside the cause to remove. They stop naming a restart as the only way out.
- A commit that changes `vpn ipsec` behaves as today: it refuses itself when the entry cannot go in.

Both rows keep `{gap}` after this: the window is shorter, not closed.

**Scope.** This spec implements item 2 alone, in `internal/component/ike/engine`, plus one test-only backend. It changes no VPP dataplane code. The timer runs only on a backend with a node-wide SPD (Linux XFRM). On a backend that binds one interface (VPP), a final entry that goes in deletes any other entry with its selector, the PROTECT entries of a tunnel that negotiated the wildcard included. A timer there could break a running tunnel with no commit and no event. VPP keeps today's retry on address events (AC-8), and `spec-ipsec-vpp-final-entry-before-bind` owns its timer.

Other sessions hold `health.go`, `register.go` and `health_applies_test.go` of the engine, and `standards/rfc/discrimination/rfc4301`. This spec plans no edit there.

Done means the retry is built and tested, and both rows and their audit verdicts say what the code then does.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - "Following a dynamic WAN address": the address worker
  → Constraint: one goroutine drains the triggers, and every writer of `ikeEngineState` holds `applyMu`
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Decisions and "SPD dispositions"
  → Decision: a start never refuses the IPsec block over a final entry. It installs what it can, logs at Error, and `ze doctor` reports (5c)
  → Constraint: an interface's final entry goes in before its exemptions, and no exemption goes in while it is refused
- [ ] `docs/architecture/doctor-and-health-checks.md` - `ipsec-spd-install`, a runtime check
  → Constraint: `fix` is the command alone, and the message carries the rest
- [ ] `docs/guide/ipsec.md` - "When the entry is not there" and "Route-based tunnels under `discard`"
  → Constraint: both name a restart or a commit as the retry, which this work makes wrong

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md` - `RFC4301-5.2-1`, `RFC4301-5.2-9`
  → Constraint: both MUSTs stay `{gap}`, because the window is shorter and not closed

**Key insights:**
- `installUnmatchedAtStart`, `assertUnmatched` and `placeXFRMInterfaceEntries` already do one retry. Only the timer, the log rule and the order around them are missing.
- A full interface pass also logs guard and exemption refusals, so it must not run every 10 seconds.
- An entry's record must leave only when the entry is in, or when the running configuration no longer needs it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/ike/engine/dynamic_wan.go` - `addressWorker.run` is one goroutine with one select loop. `followAddress` takes `applyMu` and does nothing before the first apply. It logs an interface refusal at Error on every event and records nothing
- [ ] `internal/component/ike/engine/apply.go` - At a start, `applyConfigLocked` installs the node-wide entry, then the interface entries, then the operator entries, and kicks the worker last. On a reload the interface entries go in first, then the operator entries, then the node-wide entry. `assertUnmatched` logs at Error on each refused start-phase call. `retryPolicyInterface` acts only on a backend that binds one interface. It tries the refused operator entries even when the final entry was refused again. `shutdown` waits for the worker before `releaseSPD`
- [ ] `internal/component/ike/engine/spd_policy.go` - `reconcileSPDPolicies` puts the new form of an edited operator entry in before it removes the old one
- [ ] `internal/component/ike/engine/unmatched.go` - `installUnmatchedAtStart` tries every entry, keeps the accepted ones and joins the refusals in a fixed order. On a reload `installUnmatchedEntries` stops at the first refusal and leaves the entries it already wrote. `unmatchedStartRefusal` says that a restart installs the entry
- [ ] `internal/component/ike/engine/unmatched_xfrm_interface.go` - `planXFRMInterfaceEntries` warns on every failed read. `placeXFRMInterfaceEntries` tries what is not held, and answers for each interface the last refusal met in map order. It deletes the record of each interface this pass did not refuse
- [ ] `internal/component/ike/engine/doctor_spd_install.go` - `answerSPDInstall` reads the records under `applyMu`
- [ ] `internal/component/ike/engine/register.go` - `runEngine` starts the worker before the first apply
- [ ] `internal/component/ike/dataplane/recording_spd_refused_zetest.go` - a test-only backend that refuses one operator entry, for a `.ci`

**Confirmed defects:**
- An interface that a pass could not read is not in that pass's refusals, so its record is deleted and the doctor finding goes, although the entry is not in.
- A kernel that answers "no XFRM" to an operator entry is read as "nothing to do": the start, and a commit then refused at the final entry, record every entry as installed although none is in. The hold and the retry both trust that record, so if the kernel then accepts, the retry would put the DISCARD in with the bypass entries missing and unreported.
- A commit whose candidate no longer binds the interface deletes the record in its install pass. A later refusal of that commit leaves the old configuration running with no finding.

**Behavior to preserve:**
- A refused final entry refuses a commit that changes `vpn ipsec`, with today's text. Where the kernel answers "no XFRM", an operator entry of that commit is now refused before the final entry is tried, so its error is the one shown (AC-15).
- The `Fix` value of both start refusals, the doctor code `doctor-ipsec-spd-catch-all-missing` and the check `ipsec-spd-install`.
- A start with no dataplane loaded is refused.
- An address event still moves peers, exemptions and guards as today.

**Behavior to change:**
- On Linux XFRM, a refused final entry is tried again every 10 seconds until it is in.
- One cause makes one line, on the timer and on address events alike.
- Both start refusals say that Ze tries again, on a backend where the timer runs. The record survives a pass that did not install the entry.
- A timed retry that installs the node-wide final entry then tries the refused operator entries, in the same pass. On Linux XFRM, an operator entry the start refused is tried again every 10 seconds while the node-wide entry is in, whichever apply or retry put it in. Its text says so.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Address worker | `dynamic_wan.go` `addressWorker.run` | One goroutine: address triggers, a watch retry timer, a name refresh ticker | Extends: one more timer in the same select loop |
| Start-phase install of the node-wide entry | `apply.go` `assertUnmatched`, `unmatched.go` `installUnmatchedAtStart` | Installs what goes in, records or clears `unmatchedRefused`, answers whether it is in force | Extends: the retry calls it, and it logs only a new or changed cause |
| Bind retry | `apply.go` `retryPolicyInterface` | On address events, for a backend that binds one interface: binds, asserts the final entry, tries operator entries | Does not apply: the timer is not armed on such a backend, and its address event keeps today's order. `spec-ipsec-vpp-final-entry-before-bind` owns both |
| Interface entry pass | `unmatched_xfrm_interface.go` `planXFRMInterfaceEntries`, `placeXFRMInterfaceEntries` | Reads the bound interfaces, places final entries, then guards and exemptions | Extends: the same pass with a filter for the final entries of the recorded interfaces |
| Refusal records | `apply.go` `unmatchedRefused`, `interfaceCatchAllRefused`, `spdRefused` | Hold what the start could not install, for the doctor | Extends: they also arm the timer and hold the last logged cause |
| Operator entry retry | `apply.go` `retryRefusedSPDPolicies` | Tries each refused operator entry once | Extends: also called on Linux by each timed pass that finds or puts the node-wide final entry in, and it logs only a new or changed cause |
| Runtime doctor check | `doctor_spd_install.go` `answerSPDInstall` | Reports each record | Extends: text only, no new code or check |
| Test-only recording backends | `dataplane/recording_spd_refused_zetest.go` | Refuse one install for a `.ci`, absent from a shipped build | Extends: one more backend, which refuses final entries at first |
| Reconcile and undo of the operator entries on a reload | `spd_policy.go` `reconcileSPDPolicies`, `undoSPDInstall` | Installs the new forms, removes the old ones, and takes back its own writes when one is refused | Extends in one point: an answer of "no XFRM" is a refusal like any other, on a start and on a reload (AC-15). `spec-ipsec-refused-commit-restores-the-spd` owns what a refused commit leaves in place |
| VPP restart replay and bind order | `dataplane/vpp_policy.go`, `dataplane/vpp_restored.go` | Bind, then install | Does not apply: `spec-ipsec-vpp-final-entry-before-bind` owns both |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Following a dynamic WAN address | `// Design:` page of `dynamic_wan.go`, changed by this spec | "`dynamic_wan.go` holds the address worker." | agrees | The timer is a case of the same loop, and no goroutine is added |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | Same page | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now" | agrees | The retry runs in the engine, inside the daemon |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Decisions | `// Design:` page of the SPD files, changed by this spec | "**A catch-all that fails to install at boot follows the start-up rule.**" | agrees | The start still installs what it can, logs, reports and refuses nothing. The retry follows it |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | Same page | "tries the entry again every 10 seconds" | agrees | The design departed from the earlier sentence ("Documents departed from"). Phase 4 corrected the page |
| `docs/architecture/doctor-and-health-checks.md` | Every finding names the command that fixes it | Page of the check this spec rewords | "A doctor diagnostic carries `fix`: the command or config statement the operator runs to clear the problem, alone and with no label" | agrees | `Fix` is unchanged. The retry is stated in the message |
| `docs/architecture/doctor-and-health-checks.md` | The phase decides what a check may read | Same page | "On Linux XFRM a timed retry clears it too" | agrees | The design departed from the earlier sentence ("Documents departed from"). Phase 4 corrected the page |
| `docs/guide/ipsec.md` | When the entry is not there | `// Design:` page of engine files, changed by this spec | "On the Linux kernel backend Ze then tries the catch-all again every 10 seconds" | agrees | The design departed from the earlier sentence ("Documents departed from"). Phase 4 corrected the page |
| `docs/guide/ipsec.md` | Route-based tunnels under `discard` | Same page | "as it does for the node-wide catch-all, and logs one line when" | agrees | The design departed from the earlier sentence ("Documents departed from"). Phase 4 corrected the page |
| `docs/guide/ipsec.md` | Security Policy Database entries | Same page | "On the Linux kernel backend Ze also tries the entry again by itself" | agrees | The design departed from the earlier sentence ("Documents departed from"). Phase 4 corrected the page |
| `docs/architecture/system-architecture.md` | Facts | The Linux proof relies on it | "`golang.org/x/sys/unix.Capset` and `unix.Prctl` invoke single-thread `RawSyscall`/`Syscall6` on Linux, whereas Go's `syscall.Setgroups`, `syscall.Setgid`, and `syscall.Setuid` apply across all OS threads through `syscall.AllThreadsSyscall`." | agrees | The test changes the capabilities of its own locked thread only |
| `docs/architecture/system-architecture.md` | Facts | same | "Linux's `cap_capset` requires `new->cap_inheritable` to be a subset of `old->cap_inheritable \| old->cap_bset` unconditionally (even with `CAP_SETPCAP`), requires `new->cap_inheritable` to be a subset of `old->cap_inheritable \| old->cap_permitted` without `CAP_SETPCAP`, requires `new->cap_permitted` to be a subset of `old->cap_permitted`, and requires `new->cap_effective` to be a subset of `new->cap_permitted`." | agrees | The test drops the effective bit and keeps the permitted one, so it can raise the effective bit again |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | Governing standard of the SPD code | "[RFC4301-5.2-1] [MUST] Since the SPD-I is just a part of the SPD, if a packet that is looked up in the SPD-I cannot be matched to an entry there, then the packet MUST be discarded. (§4.4.1)" | agrees | The retry installs the entry that discards. Until it is in, the row keeps its disclosed `{gap}` |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | same | "[RFC4301-5.2-9] [MUST] (No SAs are created in response to receipt of a packet that requires IPsec protection; only BYPASS or DISCARD cache entries can be created this way.) If there is no match, discard the traffic. (§5.2)" | agrees | Same as the row above |
| `docs/architecture/core-design.md` | Design decisions | Anchored to engine files | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | A refused final entry still refuses no start, and the log and `ze doctor` still name it |
| `docs/architecture/core-design.md` | Design decisions | same | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No commit check changes. The retry uses the dataplane that is loaded |
| `docs/architecture/core-design.md` | Design decisions | same | "by one verdict that is the same at each" | agrees | No verdict changes |
| `docs/architecture/core-design.md` | Design decisions | same | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | same | "Every data-plane selector names the plane it programs" | agrees | No selector changes. The test backend is not in a shipped build |
| `docs/architecture/core-design.md` | Design decisions | same | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "are BGP engine steps compiled into" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "use standard last-write-wins folding" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "Every automatic filter-chain member Ze inserts" | agrees | No filter change |
| `docs/architecture/core-design.md` | Design decisions | same | "is superseded for the start: ze starts, that feature stays off" | agrees | No start mismatch handling changes |
| `docs/architecture/core-design.md` | Design decisions | same | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No boot rule changes |
| `docs/architecture/core-design.md` | Design decisions | same | "Each plugin registers its own implied entry in" | agrees | The registration of `ike` is not edited |
| `docs/architecture/core-design.md` | Design decisions | same | "ze keeps only the management plane running" | agrees | No boot failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | same | "Keep existing plugin failure handling." | agrees | It is kept |
| `docs/architecture/core-design.md` | Design decisions | same | "reaches the peers without the reactor lock" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | same | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | same | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | same | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS or RIB change |
| `docs/architecture/core-design.md` | Design decisions | same | "Built-in profiles that exist only in tests." | agrees | No authorization change |
| `docs/architecture/core-design.md` | Design decisions | same | "A BGP prefix-list entry may name an address group" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "Ze accepts by default a second BGP session" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | same | "Ze never starts with a policy route" | agrees | No policy route change |
| `docs/architecture/core-design.md` | Design decisions | same | "stand with the earlier-configuration start path: a service that fails a post-parse check" | agrees | A refused install is not a refused configuration text, so no earlier configuration runs |
| `docs/architecture/core-design.md` | Design decisions | same | "By default a long-lived stale route is to be withheld" | agrees | No BGP change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Anchored to `health.go` | "starts each declared external program in query mode, never its run loop" | agrees | No configuration parse changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | same | "runs as one VRF-aware process serving all network instances" | agrees | No routing plugin changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | Anchored to `register.go` | "Every engine operation names the message it carries" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Event delivery does not change. The worker's one-slot trigger carries no event content |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "At boot, a plugin that only an optional dependency edge loads" | agrees | No plugin boot rule changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant changes |
| `docs/architecture/testing/interop.md` | Design decisions | Page of the test trees | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop scenario is added |
| `docs/architecture/testing/interop.md` | Design decisions | same | "End the historical 4.2 api-flow comparison" | agrees | No ExaBGP test changes |
| `docs/architecture/testing/interop.md` | Design decisions | same | "Repair the scoped VPN helper startup race in spec #4." | agrees | That helper does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Anchored to engine files | "Static policy groups hold values without per-entry expiry." | agrees | No firewall set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | same | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | No firewall set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | same | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | No firewall set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | same | "The 2026-12-13 cross-table row above is narrowed" | agrees | No firewall set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | same | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | No firewall set changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Anchored to engine files | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "A fresh download generates the built-in YANG cache on its first build." | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The YANG node that holds them MUST be defined by X's module" | agrees | No setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Standardize all BFD clients on the BGP form" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "offers adoption when it opens" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The adoption offer is by identity (account and origin)." | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "A separate permission string for adoption" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Only the sessions of the same user and the same origin are offered" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The config editor's session verbs are verb first" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The allow and deny source lists of a service are checked by the service itself" | agrees | No source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "WireGuard, whose socket the kernel holds" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "is Ze's one named list of addresses and prefixes" | agrees | Operator entries keep their group expansion. A retry installs what the start expanded |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No commit check changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "may stand alone in any address list and means nobody" | agrees | No address list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "A deny, drop or reject rule whose own address list is the literal" | agrees | No address list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | No address list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Every named definition a config references by" | agrees | No named definition is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "An address group names each source of its members by the form of its entries" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "A list may name a defined empty group alongside other members." | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Alternate names for these lists or their literal entries" | agrees | No group leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Silently dropping an incompatible group from a mixed match" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The longest matching prefix wins across service" | agrees | No source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Equal-length matches on both service lists deny access." | agrees | No source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "A management access change that would lock out the committing session" | agrees | No commit confirmation changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "root against data-plane pruning at startup" | agrees | No pruning changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Investigate chained set lookups and XFRM marks" | agrees | The retry adds no limit on operator entries |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "An address group has at most one membership source among" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "accepts HTTP and HTTPS without a scheme warning" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "modifier for the complement of membership" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Refuse inversion on an empty placeholder or explicit" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The 2026-12-12 row above is narrowed under the Linux" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "2-tuples stay separate from unary" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The two 2026-12-18 rows above are superseded where they add" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "for the fixed MSS in firewall and policy routing rules" | agrees | No leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Every service that contacts a configured server states the source address of its packets" | agrees | No source address changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The source address of the row above is set on each server" | agrees | No source address changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Ze has no built-in server." | agrees | No server is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | `local-address` does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Completion lists the well-known public DNS servers" | agrees | No completion changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "On a service that binds its own listeners" | agrees | No listener changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "root protection row above stands with the earlier-configuration start path" | agrees | No startup configuration choice changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The shared draft of the session editor keeps the full text of every saved change" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Pending changes carry no numbers" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "When Ze cannot tell what the operator meant" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "An entry renamed, saved, and renamed again shows as two pending changes." | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "When you delete an entry in which a colleague had saved an edit" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "clears a shared draft that Ze cannot read" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "confirms a discard that Ze stopped" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "Resuming a session that clashes with the current one" | agrees | No editor change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration the daemon starts with (`OnConfigure`, start phase), whose final entry the dataplane refuses.
- After that, the worker's 10 second timer. An address event and a commit stay entry points as today.

### Transformation Path
1. The start records each refused final entry and kicks the worker, as today.
2. After each trigger and each timed retry, the worker reads the records under `applyMu`. With a refusal recorded and the timer not armed, it arms the timer for 10 seconds. On a backend that binds one interface (`RequiresPolicyInterface`) it never arms it. An armed timer is never reset, so frequent address events cannot hold it off.
3. The timer fires. The worker takes `applyMu` for the whole pass and does the steps below. Before the first apply, with nothing recorded, or on a backend that binds one interface (a switch can happen while the timer is armed), it does nothing.
4. Node-wide entry, if recorded as refused and not held (below): the pass calls `assertUnmatched` with the start phase, and `discardInForce` takes the answer.
5. When step 4 put the node-wide entry in, the same pass writes one Info line and tries the refused operator entries. With no node-wide refusal recorded, each later pass tries those still refused. An entry that goes in leaves `spdRefused`, with one Info line. While the node-wide entry is refused or held, no pass tries them. If `unmatched` is unset, the start's line about the implicit discard follows, because the discard now cuts the router's own clear traffic. None of this waits for an interface.
6. Interface final entries, for the recorded interfaces only. The pass reads each one and tries its final entries. It touches no exemption and no guard.
7. When an interface's final entries all went in, one Info line names the interface, and one full interface pass places its guard and exemptions in the existing order.
8. The next `ze doctor` reads the records and reports only what is still refused.

An address event on Linux tries the interface entries, never the node-wide one, and ends with step 7 when an interface leaves the record. On a backend that binds one interface, `retryPolicyInterface` keeps its own order and recovery.

**Hold after a refused commit.** A commit refused at the node-wide final entry has already replaced `installedSPD` and cleared `spdRefused`. A running bypass entry can then be neither in the dataplane nor in a record. A DISCARD installed by the timer would cut its traffic, SSH included, with nothing left to restore it.

- Before step 4 installs a DISCARD, the pass compares `applied.Policies` with the two records. Each running entry must be in `installedSPD` in its running form, or be named in `spdRefused`.
- When one is not, the pass installs no node-wide entry. The refusal stays recorded and the timer stays armed. The finding and one log line name the first such entry, say that a refused commit removed it, and give a restart of Ze as the way out.
- The next accepted commit that changes `vpn ipsec` ends the hold, because it installs its own operator entries and then the final entry.
- A BYPASS final entry is never held: it cuts nothing.

When nothing is held, the retry also writes again, with the running disposition, any node-wide final entry the refused commit had rewritten. With no node-wide refusal recorded, those entries stay as the refused commit left them. `spec-ipsec-refused-commit-restores-the-spd` owns that, and it removes the need for the hold.

**Timer states.** "A refusal recorded" means the node-wide entry, an interface's final entry, or an operator entry (`spdRefused`):

| State | Event | Next state |
|-------|-------|------------|
| Not armed | A trigger ends with a refusal recorded | Armed, 10 seconds |
| Not armed | A trigger ends with nothing recorded, or on a backend that binds one interface | Not armed |
| Armed | A trigger ends, whatever is recorded | Armed, same deadline |
| Armed | The timer fires and a refusal stays recorded | Armed, 10 seconds |
| Armed | The timer fires and nothing is recorded | Not armed |
| Any | Stop | The loop ends, and the timer is stopped |

**Record rules:**

| Record | Written | Removed |
|--------|---------|---------|
| Node-wide refusal | The start phase and each retry, with the last cause | The whole final entry is in, by a retry or a commit |
| Interface refusal | The start, each retry and each address event that meets a refusal | All final entries of that interface are in, or an adopted configuration no longer binds it |

The record of the refused operator entries (`spdRefused`) keeps today's rules, and a timed pass that installs an entry removes it. The last read failure of an interface (kept for the log rule) goes when the interface reads again, or when an apply ends, refused or accepted, and the running configuration does not bind the interface. A backend switch clears every record with the SPD it releases. Known Limitations covers a restore that then fails.

A failed read removes nothing. The last read failure of each interface is kept to log one line for each cause.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine to dataplane | `dataplane.Dataplane` `InstallPolicy` and `RemovePolicyParams`, unchanged | No |
| Engine to doctor | The existing runtime check answer, under `applyMu` | No |

### Changed-Wire Census

No wire format changes. The retry sends the XFRM requests the start already sends, with the same content. The doctor answer keeps its fields and its code, and only the message text changes.

**Search evidence:** `catch-all-missing`, `restart of Ze installs` and `when the daemon started` searched in `internal/`, `test/`, `docs/`, `website/` and `features/`. Positive control: the producers `unmatchedStartRefusal` and `interfaceCatchAllStartRefusal` were found. No reader parses the message: the tests compare the `Fix` value and the "NOT in force" clause, which stay.

### Integration Points
- `addressWorker.run` - one more timer case
- `followAddress` - shares the interface record rule, the log rule and the recovery step with the timed pass
- `applyConfigLocked` - already kicks the worker after each adopted configuration, so `register.go` needs no edit

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every install goes through the `Dataplane` interface |
| No unintended coupling (components stay isolated) | Yes | One package changes, plus a test-only backend |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms, above |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound | Yes | The test backend registers as its siblings do. Nothing else registers |
| Registration over hardcoding, inbound | Yes | No new name, code, command or leaf in a shipped build |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Installing an accepted final entry again changes nothing | `xfrm_linux.go` `InstallPolicy` upserts; `ApplyForwardDefault` keeps its lease | A retry would disturb entries in force | `TestFinalEntryRetryInstallsAgainstTheKernel` | confirmed |
| A-2 | A Linux thread without the effective `CAP_NET_ADMIN` has its XFRM policy install refused with EPERM | The drop and the raise on one thread rest on the two Facts rows of `system-architecture.md`, and `dropResourceCapability` (`internal/core/projquota/quota_integration_linux_test.go`) already drops a capability that way. That the kernel checks the calling thread at each XFRM request is recalled, not read | The Linux proof needs another refusal | The same test settles it: it fails unless the start is refused with EPERM before the capability is raised again | confirmed |
| A-3 | The apply's kick always reaches the worker after the first apply | `applyConfigLocked` kicks last, and a full slot holds an equal trigger | The timer would not be armed | `TestFinalEntryRetriedAfterStart`, through the worker | confirmed |
### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A line is repeated every 10 seconds | More than one Error or Warn line in the AC-2 test | One cause, one line. The timed pass touches only recorded entries, and the line of a failed undo of a half-installed operator entry follows the same rule |
| R-2 | The cause compares as changed because refusals are met in map order | The AC-2 test fails on some runs | The entries of an interface are tried, and its cause kept, in a fixed order |
| R-3 | Address events hold the retry off | An event every second, and no retry | An armed timer is not reset |
| R-4 | A discard goes in long after the start and cuts the router's clear traffic with nothing said | The router loses BGP or SSH minutes after boot | The recovery line, and the implicit-discard line when `unmatched` is unset |
| R-5 | A slow name lookup in the same loop delays a retry | A retry later than 10 seconds | Accepted: the interval is a minimum, and the lookup ends on stop |
| R-6 | An interface deleted for good keeps its finding | The finding stays with no interface | Accepted: Ze cannot tell that its SPD has the entry. Unbinding the interface removes the finding. It holds back no operator entry (AC-12) |
| R-7 | The retry installs a DISCARD while a running bypass entry is missing, and cuts the operator off | SSH is lost some seconds after a refused commit | The hold (AC-13) |
| R-9 | The kernel accepts after a start it answered with "no XFRM", and the DISCARD goes in with the bypass entries missing and unreported | SSH is lost some seconds later | Every entry the kernel did not take is recorded as refused (AC-15) |
| R-8 | An operator discard goes in minutes after boot, while a bypass that overlaps it is still refused | Traffic of that bypass stops | Accepted: a start does the same today, and the bypass is tried again every 10 seconds (AC-14) |

## Blast Radius
| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A final entry stays missing with no finding, or an operator bypass goes in above no final entry |
| How is it reverted? | One commit revert for each phase. No configuration or stored state changes |
| Who else touches this path? | `spec-ipsec-vpp-final-entry-before-bind` and `spec-ipsec-refused-commit-restores-the-spd`, which build on this retry, and the RFC 4301 discrimination work of another session |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Daemon start with a refused final entry | → | The worker's timer case and the timed pass | `test/ipsec/ipsec-start-final-entry-retried.ci` |
| Start-phase apply with a running worker | → | The same, over a fake dataplane | `TestFinalEntryRetriedAfterStart` |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Start with a dataplane that refuses the final entry, then accepts it | With no commit, event or restart, the entry is installed, the discard is in force, one Info line says so and the doctor finding is gone | Under `unmatched bypass` the entry is a bypass, so `discardInForce` stays false |
| AC-2 | The dataplane keeps refusing with one cause, over several retries and address events | One Error line, the finding stays, tunnels stay up. A changed cause writes a second line. An interface that cannot be read writes one Warn line for each cause | Entries the dataplane accepted stay in: ruling 5c |
| AC-3 | A bound XFRM interface's final entry is refused at start, then accepted | Same as AC-1 for that interface, its exemptions placed after its final entry | Other interfaces keep their entries and are not touched |
| AC-4 | A commit or the engine's stop while a retry is due | No retry runs beside the apply or after the stop. The commit completes whole, and the retry runs after it on the new records. A stop returns after the worker ended, and the SPD is then released | A retry that already holds the lock finishes first: the lock orders them |
| AC-5 | A start with every entry accepted | No retry runs: the start's installs are the only ones, and the timer stays unarmed | Address events still run their own pass |
| AC-6 | A recorded interface cannot be read, or a commit that unbinds it is refused later in its apply | The record and the finding stay, and the retry goes on | An adopted configuration that no longer binds the interface removes both, because its SPD is no longer Ze's |
| AC-7 | An address event meets a refused interface final entry (the interface came back under a new `if_id`) | The refusal is recorded, reported by the doctor and retried as in AC-3. Its text does not say "when the daemon started" | The event's other work goes on |
| AC-8 | A backend that binds one interface refuses the final entry at start, then accepts it | No timed retry runs. The finding stays, and its text names the restart as today, not a retry. The next address event binds, installs the entry and clears the finding, as today | The window there is as long as today: `spec-ipsec-vpp-final-entry-before-bind` shortens it |
| AC-9 | A commit that changes `vpn ipsec` while the dataplane still refuses | The commit is refused with today's text, the finding of the final entry stays and the retry goes on | What the refused commit leaves in place, its operator entries included: `spec-ipsec-refused-commit-restores-the-spd` owns it |
| AC-12 | The start refused the node-wide entry, an interface's final entry and an operator bypass. The dataplane then accepts the first and the third, and the interface stays refused or cannot be read | One pass installs the node-wide entry, then the bypass. The Info line and, with `unmatched` unset, the implicit-discard line are written | The interface's finding stays, and its retry goes on |
| AC-13 | The node-wide DISCARD is recorded as refused. A commit that sets `unmatched bypass` and deletes a running bypass entry is refused at the final entry. The dataplane then accepts everything | No timed pass installs the DISCARD. `ze doctor` keeps the finding, names the missing entry and gives the restart as its fix. The next accepted commit that changes `vpn ipsec` installs the final entry and clears the finding | Clear traffic passes until then, as today: the hold prefers that to cutting the operator off |
| AC-14 | The node-wide DISCARD is in, from the start or from a timed pass, and an operator bypass stays refused. The dataplane then accepts the bypass | The timer stays armed. The bypass goes in on the next pass, one Info line names it, and its finding goes. One unchanged cause makes one Error line over several passes | On VPP no timer runs, and the entry waits as today |
| AC-15 | A start whose dataplane answers every install with EPROTONOSUPPORT, the answer Ze reads as "no XFRM", alone or followed by a commit refused for that cause. The dataplane then accepts | Each running operator entry is recorded as refused, with one Error line and one finding beside the final entry's. The commit is refused with the operator error of the first entry it could not install. One timed pass then installs the DISCARD and the entries after it, and every finding goes | A refused commit that holds no `policy` entry is refused at the final entry and clears the record, so the hold of AC-13 applies. Whether a running kernel ever changes this answer is not claimed: the record must be true whatever the kernel does next |

AC-10 and AC-11 are not used here: the two follow-up specs quote those numbers from an earlier draft.

## End-to-End User Stories
| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Boots a router whose kernel refuses the final entry for a moment | Config, start apply, record, timer, install, doctor clear | `ipsec-start-final-entry-retried.ci` |
| 2 | Reads `ze doctor` while the entry is missing | Record, runtime check, message with the retry and the cause | `TestFinalEntryRefusalSaysZeTriesAgain` |
## 🧪 TDD Test Plan

### Unit Tests
All are in `internal/component/ike/engine`. They use the existing fakes (`refusingSPDDP`, `failInterfaceCatchAllInstallDP`, `policyIfaceDP`, `stubXFRMInterfaceReads`). The interval is behind a test seam as `watchAddressTableFn` is, so no test waits 10 seconds. None carries an RFC requirement tag: both rows stay `{gap}`, and the discrimination records are held by another session.

| Test | Validates | Status |
|------|-----------|--------|
| `TestFinalEntryRetriedAfterStart` | AC-1, for discard and bypass, through the worker | |
| `TestFinalEntryRefusalLoggedOncePerCause` | AC-2, node-wide, interface and failed read, with a changed cause | |
| `TestInterfaceFinalEntryRetriedAfterStart` | AC-3, with the install order | |
| `TestFinalEntryRetryWaitsForTheApplyAndTheStop` | AC-4 | |
| `TestNoFinalEntryRetryWhenNothingIsRefused` | AC-5 | |
| `TestUnreadInterfaceKeepsItsFinalEntryFinding` | AC-6, both cases, and the removal on an adopted unbind | |
| `TestAddressEventRecordsARefusedInterfaceFinalEntry` | AC-7 | |
| `TestNoTimedRetryOnABoundInterfaceBackend` | AC-8: no timed install, the text with no retry in it, and recovery on an address event | |
| `TestCommitStillRefusedWhileTheRetryRuns` | AC-9 | |
| `TestOperatorEntriesFollowTheNodeWideEntry` | AC-12, with an interface refused and with one unreadable | |
| `TestRetryHoldsTheDiscardWhileARunningEntryIsMissing` | AC-13: no DISCARD install, the finding and its text, the end of the hold; and a BYPASS final entry that is not held | |
| `TestRefusedOperatorEntryRetriedUnderTheDiscard` | AC-14, with the DISCARD in from the start and from a timed pass, the log rule and the VPP exclusion | |
| `TestStartWithoutXFRMRecordsEachOperatorEntry` | AC-15, after the start alone and after a refused commit | |
| `TestVPPOperatorSPDRefusalsFailApply` (existing, one control changed) | AC-15: a node-wide backend with no XFRM refuses the entry, where the control expected silence | |
| `TestAddressEventsDoNotHoldTheRetryOff` | R-3 | |
| `TestFinalEntryRefusalSaysZeTriesAgain` | The text of both start refusals; `Fix` unchanged | |
### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| None | The interval is a constant, and no input is numeric | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-start-final-entry-retried` | `test/ipsec/ipsec-start-final-entry-retried.ci` | The daemon starts, logs the refusal, installs the entry by itself after one real interval, lists it in `show vpn ipsec dataplane policy`, and `show doctor` no longer reports it | |
| `TestFinalEntryRetryInstallsAgainstTheKernel` | `internal/component/ike/engine`, Linux, own user and network namespace | The real kernel refuses the final entry at the start, then takes it on a timed pass | |

**What each one can prove.** No operator configuration makes the real kernel refuse the final entry at start and accept it later: the entry is a fixed wildcard, the backend upserts it, and no existing `.ci` or `_linux_test.go` does this. A process that lacks `CAP_NET_ADMIN` cannot be given it while it runs. So the proof has two halves:

- The `.ci` drives the real daemon over a new test-only recording backend. It refuses the first install of each inbound final entry and accepts the next.
- The Linux test drives the real kernel with the engine's own start and timed pass on one locked thread. The thread gives up its effective `CAP_NET_ADMIN`, the start is refused with EPERM, the thread takes the capability back, and the pass installs the entry. The worker goroutine is not in this test, because capabilities are per thread.

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | - | - | Nothing on the wire changes | |

## Subsystems changed
- `internal/component/ike/engine` - the timer, the timed pass, the record and log rules, the refusal texts
- `internal/component/ike/dataplane` - one test-only recording backend and its registration, in files no session holds
- `test/ipsec` - the functional test

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No leaf: the interval is a constant of this design |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | None |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | N-A | No RPC. The `.ci` above covers the behavior |
| Pipe completeness | N-A | No output added |
| Env var registration | No | The seam is a test variable, not an environment value |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | Existing `doctor-ipsec-spd-catch-all-missing`, check `ipsec-spd-install`, runtime phase, for each refusal line. The recovery line is Info and carries no code. The Warn line of a failed interface read names the same code, because the final entry is what is missing. The registered descriptions of `doctor-ipsec-spd-catch-all-missing` and `doctor-ipsec-spd-install-refused` (`internal/component/ike/engine/register_doctor_codes.go`) name only a commit and a restart today: phase 4 adds the retry on Linux XFRM to both, and a refusal on an address event and the hold to the first |
| Prometheus counters/metrics | No | The doctor finding carries the state |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Recovery of an existing feature. The level stays |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md`: "When the entry is not there" and "Route-based tunnels under `discard`". The VPP row there still calls `unmatched bypass` an open RFC 4301 gap, which item 1 settled: correct it. Two paragraphs there put the final entry before the operator entries, which is wrong for a reload today: "The catch-all is installed before the `policy` entries, the peers and the cookie threshold of the same configuration, so a refused apply leaves the previous entries and threshold in place", and the paragraph after it on the cost of that order. State the order of a start and of a reload apart, say that a refused commit can leave its `policy` entries in force, and keep the cost for the start. Limit the 10 second retry to the Linux kernel backend: on VPP the page says that an address event, a commit or a restart installs the entry. Describe the hold of AC-13 and its way out. "Security Policy Database entries" names a restart or a commit as the retry of a refused `policy` entry: add that on the Linux kernel backend Ze tries it again every 10 seconds while the catch-all is in (AC-14) |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4301.md`: the gap text of `RFC4301-5.2-1` and `RFC4301-5.2-9`, with their audit verdicts. The text limits the retry to Linux XFRM, and stops naming `ze signal restart`, which starts no new process |
| 10 | Test infrastructure changed? | No | The test backend is described in its own file |
| 11 | Adds, completes or removes something a comparison lists? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-7-ikev2-engine.md` (the worker's timer), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (Decisions, "SPD dispositions"), `docs/architecture/doctor-and-health-checks.md` (`ipsec-spd-install`). "SPD dispositions" also says that a refused discard install "fails a reload before the operator's entries, the cookie threshold or any peer change". That is wrong today for the operator entries, which a reload reconciles first, as a later paragraph of the same section says. Correct it: only the cookie threshold and the peers are unchanged. Each of the three pages limits the timer to Linux XFRM and says what VPP waits for. For AC-14, also on Linux XFRM only: "SPD dispositions" says that the next accepted reload installs a refused operator entry, and the timed retry does too; the `ipsec-7` section on the timer names the operator entries where it says what arms it, what a pass does and what the records are; the `ipsec-spd-install` paragraph of the doctor page says that a timed retry clears an operator entry's finding. For AC-15, "SPD dispositions" loses "A platform with no XFRM (`isXFRMUnsupported`) refuses nothing", and says that this answer refuses an entry as any other does |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The pages of rows 6 and 12; run `./le spec citation anchors` at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No example changes |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | none: `catch-all` in `features/ikev2-engine.md` and `features/ipsec-cli-and-diagnostics.md` is in review notes only | Nothing | - |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md` | A restart or a commit is named as the retry, and the VPP row calls `unmatched bypass` a gap. Wrong before this work: the install order of a reload | 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: `catch-all` and `unmatched` searched | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: `ipsec-spd-install`, `address worker` and `catch-all` searched | Nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/ipsec.md` | Follows `docs/guide/ipsec.md` | wiki sync |

## Design presentation

### What changes

A router that boots while the kernel refuses its final IPsec entry now repairs itself. Ze tries again every 10 seconds, installs the entry when the cause is gone, and says so once. Until then `ze doctor` keeps the finding and says that Ze tries again. Tunnels stay up throughout, as ruling 5c requires. The configuration does not change. On VPP nothing changes yet: `spec-ipsec-vpp-final-entry-before-bind` adds the retry there.

The retry is one more timer in the worker that already follows interface addresses:

| Step | Who | What |
|------|-----|------|
| 1 | Start | Installs what it can and records the refused final entry |
| 2 | Address worker, every 10 seconds | Takes the apply lock and tries the recorded entries |
| 3 | Dataplane | Accepts or refuses |
| 4 | Address worker | When the node-wide entry goes in, clears its record, and logs once. While it is in, tries the refused operator entries at each pass |
| 5 | `ze doctor` | Reads the record |

A commit refused in that state can still leave its own `vpn ipsec policy` entries behind, as today. `spec-ipsec-refused-commit-restores-the-spd` owns that. When such a commit took a running entry out, the retry holds the discard back, because the missing entry may be the one that lets SSH in. `ze doctor` names the entry and gives a restart as the fix.

### Before and after

1. The end of the "why" text in the log and in `ze doctor`, for a refused `unmatched discard`:
   - Before: "Once it is gone, a restart of Ze installs the catch-all"
   - After: "Ze tries again every 10 seconds, and installs the catch-all once the cause is gone"
2. The `fix` line of the same finding: unchanged, for example `sudo systemctl restart ze`. A missing capability or kernel feature does need the restart.
3. The log when the entry goes in:
   - Before: nothing, because only a restart, or a commit that changes `vpn ipsec`, installed it
   - After, at Info: "ike: the SPD catch-all is now installed, `vpn ipsec unmatched discard` is in force"
4. `ze doctor` after the cause is gone:
   - Before: `doctor-ipsec-spd-catch-all-missing` until the restart or the commit
   - After: no finding, at most about 10 seconds later
5. A `vpn ipsec policy` entry the kernel refused at the start:
   - Before: the finding ends "Remove the cause the dataplane names, then retry", and one restart or commit is the retry
   - After: it ends "Ze tries again every 10 seconds while the SPD catch-all is installed, and installs the entry once the cause is gone". When it goes in, one Info line: "ike: operator SPD policy let-in is now installed, `vpn ipsec policy let-in` is in force"
6. A kernel that answers "protocol not supported" to a `vpn ipsec policy` entry:
   - Before: nothing in the log or in `ze doctor` names the entry. A commit is refused with the catch-all's error
   - After: a start logs and reports each entry under `doctor-ipsec-spd-install-refused`, as for any other cause. A commit is refused with the error of the first entry it could not install

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep 5c as it is, reverse 5c, or block by another mechanism | The decision of 2026-12-29; the table in Task gives the effects |
| A goroutine of its own for the retry | A second writer of the SPD, with its own stop order |
| Run the whole address pass every 10 seconds | It reads the WAN, re-checks sessions, and logs guard and exemption refusals each time |
| Reset the timer on each address event | Frequent events would hold the retry off |
| Run the timer on VPP too | The entry it installs would delete the PROTECT entries of a tunnel that negotiated the wildcard, with no commit and no event. The fix belongs to the VPP dataplane, which another session holds |
| A supervisor that filters system calls, to make the real kernel path refuse under the real daemon | A large harness for what the two tests already prove together |

### Documents departed from

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "SPD dispositions": "The address worker has no commit to refuse, so it logs the error, and the next apply retries." After this work the page says that the worker records the refusal, logs one cause once and retries every 10 seconds.
- `docs/architecture/doctor-and-health-checks.md`, "The phase decides what a check may read": "the reload whose catch-all goes in clears it." After this work the page says that a timed retry, an address event or a reload whose catch-all goes in clears it.
- `docs/guide/ipsec.md`, "When the entry is not there": "kernel's answer and a restart of Ze (...) as the retry." After this work the page says that Ze tries again every 10 seconds, and that the restart is the fix for a missing capability or kernel feature.
- `docs/guide/ipsec.md`, "Route-based tunnels under `discard`": "An interface address change meets the same failure with no commit to refuse, so the daemon logs it as an error and the next commit fails until the entry goes in." After this work the page adds that `ze doctor` reports it and that Ze tries again every 10 seconds.
- `docs/guide/ipsec.md`, "Security Policy Database entries": a refused entry has "a restart of Ze (...) as the retry; any commit that changes `vpn ipsec` retries it too." After this work the page adds that Ze tries it again every 10 seconds while the catch-all is in.
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "SPD dispositions": "the next accepted reload installs it, because it is absent from `installedSPD`." After this work the page adds the timed retry.

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "SPD dispositions": "A platform with no XFRM (`isXFRMUnsupported`) refuses nothing, since no dataplane exists to hold an entry." After this work the page says that such an answer refuses an operator entry as any other refusal does: the start records it, and a reload fails. "Before and after", item 6, shows it.

The first four follow from the retry decided on 2026-12-29, the next two from AC-14, which the independent code review asked for, and the last from AC-15. Each new sentence is limited to the Linux kernel backend, and says that on VPP an address event, a commit or a restart installs the entry.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None open: the behavior was decided on 2026-12-29 | - | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the test-only backend, the timer case and an empty timed pass
   - Tests: `ipsec-start-final-entry-retried.ci`, `TestFinalEntryRetriedAfterStart`
   - Verify: both fail because the pass installs nothing
2. **Phase: Node-wide entry** -- the pass, the guard that keeps the timer off a backend that binds one interface, the log rule, the operator order, the hold and the recovery line
   - Tests: AC-1, AC-2 (node-wide), AC-4, AC-5, AC-8, AC-9, AC-12 (with a fake interface refusal), AC-13, AC-14, AC-15, R-3
   - Verify: tests fail → implement → tests pass, and the `.ci` passes
3. **Phase: Bound XFRM interfaces** -- the filtered pass, the record rules, the fixed order, the read-failure line, address events
   - Tests: AC-2 (interface), AC-3, AC-6, AC-7
   - Verify: tests fail → implement → tests pass
4. **Phase: Texts, pages and the kernel proof** -- both start refusals, the pages of the documentation rows, the gap text of both RFC rows, the Linux test
   - Tests: `TestFinalEntryRefusalSaysZeTriesAgain`, `TestFinalEntryRetryInstallsAgainstTheKernel`
   - Verify: the existing `Fix` comparisons pass with no edit

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation, named by file and symbol |
| Correctness | A record leaves only by the record rules. On Linux the timed retry installs a refused operator entry only with the node-wide entry in, and an address event installs none. The timed retry installs no DISCARD while a running operator entry is missing from both records. The start does install them (ruling 5c), and a commit does so before its node-wide final entry, both as today |
| Data flow | Every retry runs in the worker goroutine under `applyMu` |
| Operator errors and doctor codes | Every refusal line of a final entry names `doctor-ipsec-spd-catch-all-missing`, and of an operator entry `doctor-ipsec-spd-install-refused`. `Fix` is unchanged |
| Rule: `ai/rules/stale-comments.md` | The comments on `unmatchedRefused`, `interfaceCatchAllRefused`, `unmatchedStartRefusal`, `followAddress` and `addressWorker` describe the retry. The comment on `installUnmatched` ("ahead of the operator's entries") and the one on `reconcileSPDPolicies` ("which the apply installs first") are true of a start only: correct them with the pages |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The retry through the real daemon | `test/ipsec/ipsec-start-final-entry-retried.ci` |
| The retry against the real kernel | `TestFinalEntryRetryInstallsAgainstTheKernel` |
| Pages and gap text | The start refusals say "Ze tries again every 10 seconds" on Linux XFRM, and keep "a restart of Ze installs the catch-all" on a backend that binds one interface. Every page sentence about the retry names that limit. Both rows still carry `{gap}` and name the retry. Both pages give the install order of a reload |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open state hidden | No path clears a finding while the entry is missing |
| Resource use | One pass for each 10 seconds at most, and no log growth with one cause |
| Order | On a retry, no bypass or exemption goes in ahead of the final entry it stands on |
| Lockout | No timed pass puts a DISCARD in force while a running operator entry is missing with no record |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Taking back one part of a refused commit can cut traffic that the whole refused commit would not cut. That is why the undo is a spec of its own. This one only makes sure that the timer does no harm after a refused commit: it holds the DISCARD back.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The timed pass tries only the recorded entries, final and operator, and one full interface pass follows a success | The full pass each time | The full pass repeats guard and exemption lines, which AC-2 forbids |
| Refused operator entries follow the node-wide entry, in the same pass | Wait until no final entry is refused | They stand on the node-wide entry alone. An interface that never comes back would hold them back for good, with the DISCARD in force |
| A refused operator entry keeps the timer armed | One try after the node-wide entry | With the DISCARD in force, a bypass refused twice would cut SSH until a restart. The independent review of the code found it |
| Record an entry refused for "no XFRM" as refused | Try every running entry again when the node-wide entry goes in | The false record is the defect. Trying entries recorded as installed would rewrite entries in force, and one refused then could not be told from one that never went in |
| Hold the DISCARD while a running operator entry is missing with no record | Install the missing entries in the pass; or wait for `spec-ipsec-refused-commit-restores-the-spd` | Installing them is a partial undo, which can leave the refused commit's forms beside them. The hold needs no undo, and that spec removes it |
| An address event records its refusal in the start's record | A second record for events | The state is the same, so the finding and the retry must be too |
## Known Limitations
- Both RFC rows keep `{gap}`: until the entry goes in, the kernel delivers unmatched inbound packets. The two VPP windows are open in `spec-ipsec-vpp-final-entry-before-bind`.
- A refused commit leaves in place what it changed before the refusal, its operator entries included. `spec-ipsec-refused-commit-restores-the-spd` owns it. This spec changes two points only, while the node-wide refusal is recorded: the timed retry writes the node-wide final entries again with the running disposition, and it holds a DISCARD back while a running operator entry is missing. During a hold, clear traffic passes and `ze doctor` says so.
- A failed backend switch can leave no final entry with no finding and no retry. The same spec owns it, with the reason a record alone would do harm.
- On VPP no timer runs, so the start-up window there lasts until an address event, a commit or a restart, as today. A final entry that goes in there deletes any other entry with its selector: an operator wildcard entry, or the PROTECT entries of a peer that negotiated the wildcard (`supersededSPDEntries`, read, not run). A commit and today's address event already do this. `spec-ipsec-refused-commit-restores-the-spd` owns that fix, and `spec-ipsec-vpp-final-entry-before-bind` adds the timer after it.
- A bound interface that could not be read at the start was never refused, so no timer runs for it. The address worker reads it again on the next address or interface event, as today.
- A refused exemption alone does not arm the timer: it fails closed, and it has its own finding.

## RFC Documentation (Scope: protocol)

The enforcing comments on `installUnmatchedEntries` and `placeXFRMInterfaceEntries` stay. The timed pass quotes RFC 4301 Section 5: "If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded."

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Sections 4.4.1 and 5.2 | `unmatched` unset or `discard`: an unmatched inbound packet is discarded. A start that cannot install the entry retries it | `unmatched bypass`: the packet meets a BYPASS entry | `TestFinalEntryRetriedAfterStart`, discard case | The same test, bypass case |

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
- [ ] AC-1..AC-9 and AC-12..AC-15 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the package tests of `internal/component/ike/engine` and `internal/component/ike/dataplane`, and `./le test functional ipsec`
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
- [ ] Boundary tests for all numeric inputs (N-A: none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: nothing on the wire changes)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented

Commit `9a67a64046` holds the code, unit tests, pages, RFC rows and verdicts. Commit `9fc678f1a8` holds the functional test. The gap text of `RFC4301-5.2-1` and `RFC4301-5.2-9` first landed in `0744650221`, before the code it described.

- The address worker owns one more timer (`finalEntryTimer`, `final_entry_retry.go`; `addressWorker.run`, `dynamic_wan.go`). It arms while `finalEntryRetryDue` finds a refusal on a backend with a node-wide SPD.
- One pass (`retryRefusedFinalEntries`) holds `applyMu`. It tries the node-wide final entry, then the refused operator entries, then the final entries of the recorded XFRM interfaces.
- The pass holds a DISCARD back while a running operator entry is missing with no record (`missingRunningEntry`, `unmatchedHeldRefusal`).
- An interface refusal is recorded from an address event too, and leaves the record only by the record rules (`placeXFRMInterfaceFinalEntries`, `forgetUnboundXFRMInterfaces`).
- One cause makes one line (`recordUnmatchedRefusal`, `recordInterfaceCatchAllRefusals`, `sameSPDRefusalCause`, `readBoundXFRMInterface`).
- A kernel that answers "no XFRM" to an operator entry refuses it as any other answer does (`installEachSPDPolicy`, `reconcileSPDPolicies`). `spdPlatformUnavailable` is deleted.
- A test-only backend, `recording-final-entry-refused-once`, refuses each inbound final entry once.

### Bugs Found/Fixed

| Defect | Test that covers it |
|--------|---------------------|
| An interface that could not be read lost its record, so its finding went while the entry was missing | `TestUnreadInterfaceKeepsItsFinalEntryFinding`, "unreadable" |
| A commit refused later in its apply deleted the record of an interface it unbinds | The same test, "refused commit" |
| "No XFRM" recorded an operator entry as installed, so a later DISCARD could cut the operator off | `TestStartWithoutXFRMRecordsEachOperatorEntry` |
| An operator bypass refused once more after the DISCARD went in was not tried again (first version of this work) | `TestRefusedOperatorEntryRetriedUnderTheDiscard` |

### Documentation Updates

- Landed in `9a67a64046`, with their source anchors: `docs/guide/ipsec.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/doctor-and-health-checks.md`.
- Added at closure: the `Doc review` of `features/ikev2-engine.md`, and the news fragment.
- `docs/guide/ipsec.md` is the one published page this work made wrong. `./le doc pages list spec ipsec-spd-final-discard-vpp-ospf-spd-i-gaps` ties no website-only or comparison page to the change. Its other owed pages belong to the address group feature, whose behavior did not change.
- Searched `docs/`, `website/`, `features/` and the wiki for `catch-all`, `unmatched discard`, `final entry` and `ipsec-spd-install`. `docs/guide/vpp.md` stays right: it states the install on VPP and names no retry.
- Behind until the next wiki sync: `../wiki/ipsec.md`.

### Deviations from Plan

- None from the approved design. AC-14 and AC-15 were added while implementing, and the design was judged again with them (digest `e07ae22483dd`).
- `adff5491e7` carries this spec's `Spec-work:` trailer and shortens one help text in `internal/le/commit/actions.go`. It lies outside `## Subsystems changed`. It was needed because `le` did not start.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | The first version tried a refused operator entry once, after the final entry went in | A bypass refused again under a DISCARD in force cuts the operator off until a restart | Independent code review | AC-14 |
| assumption | "No XFRM" was read as "nothing to do" for an operator entry | The start then recorded as installed an entry the kernel did not hold | Check of the lockout case while implementing | AC-15 |
| approach | The gap text landed before the code it cites | `0744650221` cited a retry that was not committed until `9a67a64046` | Reading HEAD | Code committed next |
| approach | The body of `9a67a64046` says that `ipsec-start-holds-peer-without-local-address`, run alone, "times out the same way" on main | See "Functional runs" below | Main thread, before closure | Corrected here and in the body of commit A |
| approach | The text named three paths with no final entry, and `RFC4301-5-1` read as met | There are five paths, and 5-1 is partial | Independent RFC audit | Rows and verdicts corrected in `9a67a64046` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Item 1, `unmatched bypass` is not a gap | Done | `standards/rfc/corrections/rfc4301.md`, "Correction 2026-12-29" | Landed in `60ad1a71e8` |
| Item 2, keep 5c and retry on a timer | Done | `final_entry_retry.go`, `retryRefusedFinalEntries` | Linux XFRM only |
| Items 3 and 4, the VPP windows | Moved | `spec-ipsec-vpp-final-entry-before-bind` | See "Work Not Done" |
| Item 5, a refused commit | Moved | `spec-ipsec-refused-commit-restores-the-spd` | See "Work Not Done" |
| Both rows and their verdicts say what the code does | Done | `standards/rfc/short/rfc4301.md`, `standards/rfc/audit/rfc4301/` | `RFC4301-5-1` joined them as partial |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestFinalEntryRetriedAfterStart`, `ipsec-start-final-entry-retried.ci`, `TestFinalEntryRetryInstallsAgainstTheKernel` | `retryNodeWideFinalEntry` |
| AC-2 | Done | `TestFinalEntryRefusalLoggedOncePerCause` | `recordUnmatchedRefusal`, `recordInterfaceCatchAllRefusals` |
| AC-3 | Done | `TestInterfaceFinalEntryRetriedAfterStart` | `retryInterfaceFinalEntries` |
| AC-4 | Done | `TestFinalEntryRetryWaitsForTheApplyAndTheStop` | `applyMu`, `addressWorker.Stop` |
| AC-5 | Done | `TestNoFinalEntryRetryWhenNothingIsRefused` | `finalEntryRetryDue` |
| AC-6 | Done | `TestUnreadInterfaceKeepsItsFinalEntryFinding` | `placeXFRMInterfaceFinalEntries`, `forgetUnboundXFRMInterfaces` |
| AC-7 | Done | `TestAddressEventRecordsARefusedInterfaceFinalEntry` | `followXFRMInterfaces` |
| AC-8 | Done | `TestNoTimedRetryOnABoundInterfaceBackend` | `unmatchedBoundInterfaceRefusal`. A fake backend, not a real VPP |
| AC-9 | Done | `TestCommitStillRefusedWhileTheRetryRuns` | `assertUnmatched`, reload phase |
| AC-12 | Done | `TestOperatorEntriesFollowTheNodeWideEntry` | `retryRefusedFinalEntries` |
| AC-13 | Done | `TestRetryHoldsTheDiscardWhileARunningEntryIsMissing` | `missingRunningEntry` |
| AC-14 | Done | `TestRefusedOperatorEntryRetriedUnderTheDiscard` | `retryRefusedSPDPolicies` |
| AC-15 | Done | `TestStartWithoutXFRMRecordsEachOperatorEntry`, `TestVPPOperatorSPDRefusalsFailApply` | `installEachSPDPolicy` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestFinalEntryRetriedAfterStart` | Done | `final_entry_retry_test.go` | |
| `TestFinalEntryRetryInstallsAgainstTheKernel` | Done | `final_entry_retry_kernel_linux_test.go` | |
| The node-wide tests: AC-2, AC-4, AC-5, AC-8, AC-9, AC-12, AC-13, R-3, and the refusal texts | Done | `final_entry_retry_node_test.go` | Names as planned |
| The interface tests: AC-3, AC-6, AC-7 | Done | `final_entry_retry_interface_test.go` | Three more than planned: `TestInterfaceRetriedWhateverTheNodeWideEntryMeets`, `TestInterfaceRecoversAfterTheNodeWideEntry`, `TestRefusedCommitForgetsTheReadOfAnInterfaceItBinds` |
| The operator tests: AC-14, AC-15 | Done | `final_entry_retry_operator_test.go` | Names as planned |
| `TestVPPOperatorSPDRefusalsFailApply` | Changed | `policy_interface_test.go` | One control reversed, approved by an independent test judge (trailer in `9a67a64046`) |
| `ipsec-start-final-entry-retried` | Done | `test/ipsec/ipsec-start-final-entry-retried.ci` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/ike/engine` | Done | `final_entry_retry.go` is new |
| `internal/component/ike/dataplane` | Done | One test-only backend, with its registration and tests. No VPP file |
| `test/ipsec` | Done | One test |

### Audit Summary
- **Total items:** 13 acceptance criteria, 5 task items
- **Done:** 13 acceptance criteria, task items 1 and 2
- **Partial:** none
- **Skipped:** none. Task items 3, 4 and 5 moved to their own specs before the implementation
- **Changed:** one test control, above

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| The start-up window ends by itself on Linux once the cause is gone | functional | `ipsec-start-final-entry-retried.ci`: the real daemon and its real 10 second timer, over a test backend. PASS in its final place (test 57 of 67, 14.0 s), and 80 repeats with no failure as a draft |
| The same against a real kernel | Linux integration | `TestFinalEntryRetryInstallsAgainstTheKernel`: EPERM to every part of the start's final entry, then the timed pass installs it and the kernel's own dump shows it. PASS, and FAIL with its producer broken |
| Ruling 5c is kept: a start refuses nothing | unit | `TestFinalEntryRetriedAfterStart`, `TestStartWithoutXFRMRecordsEachOperatorEntry` |
| The retry never cuts the operator off | unit | `TestRetryHoldsTheDiscardWhileARunningEntryIsMissing`, `TestRefusedOperatorEntryRetriedUnderTheDiscard`, `TestStartWithoutXFRMRecordsEachOperatorEntry` |
| Both rows and verdicts say what the code does | independent audit | `RFC4301-5.2-1` and `RFC4301-5.2-9` unimplemented with `{gap}`, `RFC4301-5-1` partial, five paths named |

No interop scenario is owed: nothing on the wire changes. The start-up window is shorter, not closed.

### Functional runs

All on the Linux server, by the main thread.

| Run | Result |
|-----|--------|
| IPsec suite with this work, twice | 46 passed, 20 skipped, each time |
| One more run on a loaded server, 67 tests | 46 passed, 20 skipped, `ipsec-start-holds-peer-without-local-address` failed after 64.2 s. Its editor step ran past 60 seconds of the run, and the runner reported "process group still has live members after 2s" |
| That test inside the suite | Main without this work and an older main: 30.8 to 32.6 s, PASS. With this work: 17.2 and 54.2 s, PASS |
| That test alone | Stops at the runner's 20 second limit on all three trees |

The time of that test varies widely, and no run shows why. Its daemons use the `noop` dataplane, which accepts every install, so `finalEntryRetryDue` answers false and this work's timer does not run in it.

**Unverified: the `needs-linux` IPsec functional tests.** 19 of them have not run with this work, because no development machine holds the guest image. They are among the skipped tests above. No claim here rests on them.

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| VPP binds the WAN interface before the final entry is in, a VPP restart, and the timer on VPP | The VPP dataplane has to change, and another session holds it | `plan/post-release/features/spec-ipsec-vpp-final-entry-before-bind.md` |
| What a refused commit or a failed backend switch leaves in place, and a final entry on VPP that another entry deleted | An undo needs its own design | `plan/post-release/features/spec-ipsec-refused-commit-restores-the-spd.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | Recorded with `./le spec review record` after this text; the closing report names the path |
| `./le spec review check` | In the closing report |
| Rounds | 1 |
| Reviewer lenses used | logic and wiring; security, lockout and edge cases; test proof, RFC 4301 and pages |

### Run 1

Reviewer: the closing agent, which wrote none of the code. It read whole every changed engine file except `apply.go`, where it read the apply, retry and backend-switch functions and the diff. It also read the test backend, the five new engine test files, the `.ci` and the page changes. **0 BLOCKER, 0 ISSUE.**

- Wiring: `runEngine` starts the worker, `applyConfigLocked` kicks it last, and `addressWorker.run` arms and serves the timer.
- Fail-open: the node-wide record is cleared by a whole install, a backend switch, or the teardown of an empty VPP block. An interface leaves its record in `placeXFRMInterfaceFinalEntries` once its entry is in, in `forgetUnboundXFRMInterfaces`, on a backend switch, and on a backend that keeps no SPD for each `if_id`.
- Lockout: `retryNodeWideFinalEntry` asks `missingRunningEntry` before each DISCARD, and compares forms, not names.
- Locks: the worker takes `applyMu` in `wantsFinalEntryRetry` and in the pass, one after the other. `addressWorker.Stop` waits for it before the SPD is released.
- Style pass run on the changed Go. No peer input reaches a new path, and no `panic` is added on one.

NOTEs, none blocking:

| # | Note |
|---|------|
| note-1 | The body of `9a67a64046` overstates the comparison of `ipsec-start-holds-peer-without-local-address`. "Functional runs" has the accurate version |
| note-2 | `adff5491e7` lies outside the declared subsystems ("Deviations from Plan") |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | No BLOCKER and no ISSUE in Run 1 | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/ike/engine/final_entry_retry.go` | Yes | `ls`: 11K |
| `internal/component/ike/engine/final_entry_retry_test.go` | Yes | `ls`: 6.2K |
| `internal/component/ike/engine/final_entry_retry_node_test.go` | Yes | `ls`: 33K |
| `internal/component/ike/engine/final_entry_retry_interface_test.go` | Yes | `ls`: 23K |
| `internal/component/ike/engine/final_entry_retry_operator_test.go` | Yes | `ls`: 14K |
| `internal/component/ike/engine/final_entry_retry_kernel_linux_test.go` | Yes | `ls`: 13K |
| `internal/component/ike/dataplane/recording_final_entry_refused_once_zetest.go` | Yes | `ls`: 3.0K |
| `internal/component/ike/dataplane/recording_final_entry_refused_once_zetest_test.go` | Yes | `ls`: 2.7K |
| `test/ipsec/ipsec-start-final-entry-retried.ci` | Yes | `ls`: 4.4K |

### AC Verified (grep/test)

The main thread ran the engine package under the race detector: green on the final tree, except for comment-only edits in two test files after it. 37 break checks were red. 36 were red in one run. The break for AC-1 did not compile there, and was red in a later run once its text was corrected.

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Installed with no commit, event or restart | Break "AC-1": RED; the `.ci` PASS; the kernel test PASS |
| AC-2 | One cause, one line | Breaks "AC-2", "AC-2 if cause", "AC-2 order", "AC-2 read", "AC-2 tunnels": RED |
| AC-3 | The interface recovers, exemptions after its entry | Breaks "P3 step", "P3 step late", "P3 no full pass", "P3 full pass each time", "P3 always": RED |
| AC-4 | No retry beside an apply or after a stop | Breaks "AC-4 lock", "AC-4 stop": RED |
| AC-5 | No refusal, no timer | Break "AC-5": RED |
| AC-6 | A failed read or a refused commit keeps the record | Breaks "AC-6 unread", "AC-6 adopted", "read failure": RED |
| AC-7 | An address event records, reports and is retried | Breaks "AC-7 record", "AC-7 text", "AC-7 recovery": RED |
| AC-8 | No timer on a backend that binds one interface | Breaks "AC-8 timer", "AC-8 text": RED |
| AC-9 | A commit is still refused | Break "AC-9": RED |
| AC-12 | Node-wide entry, then operator entries, whatever the interface does | Breaks "AC-12 order", "AC-12 line": RED |
| AC-13 | The hold | Breaks "AC-13 hold", "AC-13 form", "AC-13 bypass": RED |
| AC-14 | A refused operator entry is tried at each pass | Breaks "AC-14 not retried", "AC-14 one line", "AC-14 half", "AC-14 put back": RED |
| AC-15 | "No XFRM" is a refusal | Breaks "AC-15 start", "AC-15 commit", "AC-15 stub": RED |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Daemon start with a refused final entry | `test/ipsec/ipsec-start-final-entry-retried.ci` | Read: it starts `ze`, waits for the listed inbound discard of both families, then reads `show doctor`, which still reports the entry the backend refuses for good. PASS |
| Start-phase apply with a running worker | none: `TestFinalEntryRetriedAfterStart` | Read: it runs `startAddressWorker` and fires the timer by hand. PASS |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestFinalEntryRetryInstallsAgainstTheKernel` installs the accepted entry again, and the kernel's dump and forwarding default do not change |
| A-2 | confirmed | The same test fails unless the kernel answers EPERM to all five parts of the start's final entry |
| A-3 | confirmed | `TestFinalEntryRetriedAfterStart` sees the worker arm the timer after the first apply |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| User guide (row 6): the retry, the hold, the two install orders, the limit to the Linux kernel backend | `retryRefusedFinalEntries`, `missingRunningEntry`, `applyConfigLocked`, `finalEntryRetryDue` | Yes |
| RFC rows (row 9) | `standards/rfc/short/rfc4301.md`, with the audit verdicts of the three rows | Yes, by the independent audit |
| Architecture (row 12): timer states, record rules, "no XFRM", what VPP waits for | `finalEntryTimer.arm`, `placeXFRMInterfaceFinalEntries`, `installEachSPDPolicy`, `retryPolicyInterface` | Yes |
| Source anchors (row 16) | `./le doc check all` | It names no anchor of this work. It fails on other work, `internal/component/config/listen_override.go` among it |
| Rows answered No | `./le doc pages list spec ipsec-spd-final-discard-vpp-ospf-spd-i-gaps`, and the diff: no YANG module, command, metric, event or comparison page changed | Yes |

## Core Insight

A record of what is installed must hold only what the dataplane accepted. One answer read as "nothing to do" made that record false, and both the hold and the retry trust it.
