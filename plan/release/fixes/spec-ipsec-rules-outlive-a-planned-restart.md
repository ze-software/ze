# Spec: ipsec-rules-outlive-a-planned-restart

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | At `ze request restart` and `ze request plugin restart ike` Ze takes its IPsec rules out, and the traffic of each tunnel leaves in the clear until they are back |
| RFC gaps | - |
| Depends | `spec-ipsec-hold-before-delivery` (the holds, on `main` since `67e2b236cf`) |
| Split from | `spec-ipsec-tunnel-traffic-never-in-clear` |
| Phase | 1 written on 2027-01-01. A-1 is confirmed on Ze's kernel 7.4 on 2027-01-02 (`TestPolicyIndexSurvivesInTheKernel`), and the other runs of phase 1 are owed. 2: the code is written and not run. Its pages and its two `.ci` tests are left |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** Each end of the IPsec engine takes every rule out of the kernel or VPP (`shutdown` and `releaseSPD` in `internal/component/ike/engine/apply.go`, `Close` in `internal/component/ike/dataplane/vpp.go`). At a planned restart the kernel forwards on, and so does a VPP in its systemd unit. At a restart of the plugin `ike` both do. So a packet that belongs in a tunnel leaves in the clear until the next engine has its rules in. It was read in the code and not run.

Thomas was asked about exactly this restart beside VPP, and answered (voice-transcribed, `plan/records/ruling-ipsec-drops-rather-than-leaks.md`): "Yes, we should drop if required because we do not want to leak information. [...] If you must go through the tunnel, you must go through the tunnel."

**Goal:** at a planned restart of Ze or of `ike`, the traffic of a tunnel goes through it or is dropped, on the Linux kernel and on VPP.

**How:** an end that nobody announced as a stop leaves the rules where they are. The next engine takes them over: on VPP as it does today after a kill, on Linux in the same way. Before that, an operator gets a command that takes the rules of IPsec out of the kernel, because from now on they can be there without an engine.

**Words.** A *tunnel entry* sends packets into a tunnel. A *hold* drops the traffic of a tunnel that is down (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "The holds"). An *operator entry* comes from `vpn ipsec policy`, and the *final entry* from `vpn ipsec unmatched`. *Old* is what an earlier engine left.

**Siblings of the same split:** a later `bypass`, unnamed tunnels, the boot, holds on VPP and refused commits are in `spec-ipsec-tunnel-traffic-never-in-clear`. A stop on Linux and route-based tunnels are in `spec-ipsec-stop-and-route-based-tunnels`.

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
  → Constraint: OSPFv3 shares the dataplane package, and its entries stay as they are.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - the table of moments, "The settlement between the first apply and the peers"
  → Constraint: every writer of the engine state holds `applyMu`. Peers start after the settlement.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, "The holds", "The rules that outlive ze", "Rules that no IPsec of this ze uses"
  → Constraint: the kernel holds one policy for each selector, direction and `if_id`. A new rule with an old selector replaces the old one in one request.
  → Decision: outside first apply and exit, Ze holds no SPD entry (Thomas, 2026-10-20, Q6 B). This spec departs from it at every end but an announced stop.
  → Decision: rules that no IPsec of this Ze uses stay, and `ze doctor` reports them (Thomas, 2027-01-01, "1 A").
- [ ] `docs/architecture/vpp-direct-start.md` - "How Ze tells a stop from a planned restart"
  → Constraint: `ze request restart` and a reboot of the host send the drain kind `restart`. `SIGTERM`, so `systemctl restart ze` too, sends `stop`.
- [ ] RFC 4301 Sections 4.4.1 and 4.4.2
  → Constraint: the operator orders the entries. The RFC asks nothing of a host whose IPsec does not run.

## Current Behavior

**Source files read:** (on 1 January 2027, at `0dc5f45b98`)
- [ ] `internal/component/ike/engine/apply.go` - `shutdown`: the sessions end with their SAs and tunnel entries, then the sockets, then `releaseSPD` takes all else out
- [ ] `internal/component/ike/engine/register.go` - `runEngine` calls it at every end. It reads no drain and no `bye`
- [ ] `internal/component/ike/engine/child.go` - `removeChildSAKeeping` removes the SAs and the policies of a tunnel in one step
- [ ] `internal/component/ike/engine/takeover.go`, `internal/component/ike/dataplane/takeover.go` - the contract `TunnelTakeover`: hold, settle, and wait when the dataplane does not answer. VPP alone has it
- [ ] `internal/component/ike/dataplane/xfrm_linux.go`, `internal/component/ike/dataplane/policy_owner.go` - the kernel backend. Its ledger is empty in a new process, and nothing looks for old rules
- [ ] `internal/component/ike/dataplane/xfrm_forward_default_linux.go` - the forwarding default of the network namespace is given back at the exit. After a kill, the next engine takes the blocked value for that of the host
- [ ] `internal/component/ike/dataplane/vpp_leftovers.go` - the check `ipsec-old-rules`, for VPP
- [ ] `internal/component/vpp/register.go` - reads the kind of the drain and drains nothing

**Behavior to preserve:**
- An announced stop on Linux takes everything out, and a commit that deletes `vpn ipsec` leaves nothing.
- A start, a commit and a change of the backend work as today.
- An end of the engine sends no Delete to a peer.

**Behavior to change:**
- Every other end leaves the rules. The next engine on Linux takes them over.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The exit | `shutdown`, `releaseSPD` | Takes all out, always | Extends: asks first how the engine ends |
| The kind of a stop | `OnDrain`, as `internal/component/vpp/register.go` uses it. `OnBye` with the reason `removed` | `ike` uses neither | Extends: `ike` reads both |
| The takeover | `TunnelTakeover`, `holdOldTunnels`, `settleOldRules` | VPP alone | Extends: the kernel backend has it too |
| The 10 second retry, and `ErrTakeoverWaits` | `internal/component/ike/engine/final_entry_retry.go` | Goes on with a takeover that waits, on VPP | Extends: Linux |
| Fixed numbers that say whose an SPD is | `VPPSPDID` | The next Ze finds its rules in VPP | Extends the idea: an index for each kernel policy |
| The finding for rules that nobody uses | `checkOldVPPRules`, code `doctor-ipsec-old-rules-kept` | VPP | Extends: the kernel |
| The holds | `internal/component/ike/engine/tunnel_hold.go` | In the kernel while the engine runs | Does not change. They stay with the rest |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike` | "not acting as an IPsec implementation then (owner decision 2026-10-20)." | departs | After an end that is no announced stop, the rules stay |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | The settlement between the first apply and the peers | `internal/component/ike` | "Both backends have that contract. A dataplane without it skips them." | agrees | The Linux kernel has the contract since phase 2. Before, this section said that it skips the calls |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The rules that outlive ze | `internal/component/ike` | "Removes each old entry that nobody asked for: what lets packets pass first, then the tunnel entries, then what drops." | agrees | The same order on Linux |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Rules that no IPsec of this ze uses | `internal/component/ike` | "Ze does not remove them, because it cannot be certain that the operator wants no tunnel any" | agrees | The same on Linux. A person removes them with the command |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "On Linux v7.3 an outbound XFRM policy with a template and without an SA drops the packet, and counts XfrmOutNoStates." | agrees | So the SAs can go at the exit, and the tunnel entries then drop |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "Linux v7.3 gives a new XFRM policy the index that its writer asks for, and another one when that index is in use. A policy that replaces another one keeps the index of the first. The kernel refuses an index whose low bits name another direction." | agrees | The mark. Read in v7.3, and confirmed by a test on Ze's kernel 7.4 (A-1) |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "XFRM policies of Linux v7.3 belong to the network namespace and not to the process that wrote them, so they stay when it ends. A policy that is set on a socket goes with the socket." | agrees | The rules stay without an engine |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "On Linux v7.3 a UNIX socket with an abstract name belongs to its network namespace. One socket of a type can have the name there, and the name is free when that socket closes. The bind asks for no privilege, and a program that connects to a listening one can read the user and the process that listen." | agrees | The sign that an engine uses the rules |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "In VPP v26.06, `ipsec_add_del_policy` enforces `ipsec_sa_find_and_lock(policy->sa_id)` on a `PROTECT` add (returning `VNET_API_ERROR_SYSCALL_ERROR_1`, -11, when the referenced SA is absent) and returns `VNET_API_ERROR_UNIMPLEMENTED` (-9) on an `IPSEC_API_SPD_ACTION_RESOLVE` add." | agrees | In VPP a tunnel entry needs its SA, so there the SAs stay with the rules |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike` | "[RFC4301-4.4.1-4] [MUST] Thus, a user or administrator MUST be able to order the entries to express a desired access control policy. (§4.4.1)" | agrees | No rank changes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | Its row forbids to take the rules out of a VPP that forwards on. Both restarts do that today |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | Dropping is what happens when nobody said how the engine ends. What stays open has an owner |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts." | agrees | A takeover that waits is reported, and ends nothing |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | `ike` ends then, and its rules stay, the operator's way in among them |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling." | agrees | The plugin server does not change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "applies only to forwarded routes and preserves" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Not touched |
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
| `docs/architecture/core-design.md` | Design decisions | derived | "rows above stand with the earlier-configuration start path" | agrees | The takeover asks the configuration that runs |
| `docs/architecture/core-design.md` | Design decisions | derived | "By default a long-lived stale route" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | The new scenario names those of its siblings |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | The command reads no configuration |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "runs as one VRF-aware process serving all network instances" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | No operation is added. The drain and `bye` exist |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency edge loads" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry." | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The token-position rule for operational commands stays unchanged." | agrees | The new command is fixed words |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | No entry is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "follow shell key conventions" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No setting is added |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse inversion on an empty placeholder" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "stay separate from unary `address-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "for the fixed MSS in firewall" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every service that contacts a configured server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is set on each server, not once for the service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Ze has no built-in server." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "root protection row above stands with" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The shared draft of the session editor" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Pending changes carry no numbers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant" | agrees | Rules that nobody uses stay until a person decides |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "clears a shared draft that Ze cannot read" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "confirms a discard that Ze stopped" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "exchanges heartbeats over the SSH connection" | agrees | Not touched |

## Data Flow

### Entry Point
- The end of the engine, and what the daemon announced about it. At the next start: what the kernel lists.

### How the engine ends (phase 2)

| What the engine heard before its connection closed | When | Linux kernel | VPP |
|----------------------------------------------------|------|--------------|-----|
| The drain kind `restart` | `ze request restart`, a reboot of the host | Rules stay | Rules stay |
| The `bye` with the reason `removed` | A commit deletes `vpn ipsec` | All goes, as today | All goes, as today |
| The drain kind `stop` | `ze request shutdown`, `SIGTERM`, `systemctl stop ze` and `systemctl restart ze`, so each upgrade of a package | All goes, as today. `spec-ipsec-stop-and-route-based-tunnels` waits for Thomas on this row | Rules stay. VPP ends with Ze, and until then it drops |
| Nothing, and the engine was never in service (`OnAllPluginsReady` did not run) and found no old rules | A failed start, a refused commit that adds the first `vpn ipsec` | All goes, as today | All goes, as today |
| Nothing, and the engine was never in service and found old rules | The same, after a kill with no start since | The old rules stay, and the new ones go | The old rules stay, and the new ones go |
| Nothing | `ze request plugin restart ike`, a failure of the plugin, a second signal that skips the drain, a stop whose drain is skipped because its 60 seconds are used up | Rules stay | Rules stay |

So dropping is what happens when nobody said otherwise, and the plugin server needs no change. An engine whose listing of the old rules failed counts as one that found old rules. It put nothing in, so everything stays as it was. When a later listing finds none, all of its own goes.

**"The old rules stay, and the new ones go."** The rules are again those of before this engine, also the ones that round 1 or the settlement removed. The engine writes every old rule back, first what drops, then the tunnel entries, and last what lets packets pass. Then it takes out each entry that it put where no rule of Ze was before. On Linux the old forwarding default comes back too. The old SAs do not, so an old tunnel drops its traffic. VPP takes no tunnel entry without its SA, so there an old tunnel comes back as an entry that drops, at the same rank. An old `bypass` cannot pass the traffic of a tunnel then: the old entry that stood before it is back first.

**A stop that leaves no rule** tries the old rules once more first. When the kernel still does not list them, or keeps one, a warning names `sudo ze ipsec hold remove`. An end that no drain announced, and after which perhaps no engine follows, is a warning too: it says what the rules do meanwhile, and names the start of the plugin and that command.

**What "rules stay" means.** The sessions and sockets end. On Linux the SAs go and every policy stays: a tunnel entry without an SA drops, and no key outlives its engine. In VPP the SAs stay too, because a tunnel entry needs one there, and VPP carries the traffic on. The entries of an XFRM interface go on Linux as today, because an IPv6 one among them depends on a firewall table that leaves with Ze. The interface itself drops a packet without an SA.

### Whose a policy is (phase 1)

Each policy of the IPsec engine gets an index in a range of its own, and the kernel keeps it. OSPFv3 entries keep the index that the kernel gives. The next index is above the highest one that the kernel lists in the range. An SA carries no mark: it is an old one when a tunnel entry in the range names its endpoints, its protocol and its reqid.

**The sign.** An engine with the kernel backend listens on a UNIX socket with an abstract name, which the kernel keeps for each network namespace, as it keeps the policies. The command takes the same socket and holds it until it is done. An engine that finds it taken waits up to 5 seconds. When another Ze has it, the takeover waits (see "What goes wrong"). Beside any other holder the engine goes on without it and logs it, so that no other user of the host can stop IPsec with that name. From then on it tries every second until it has it, and logs that too. The doctor asks for the sign alone. Beside a holder that is neither root nor the user of Ze, the command refuses too, and names that process and its user. The doctor then says that it cannot tell whether an engine uses the rules, and names the same two.

**The command.** `sudo ze ipsec hold remove` removes every policy and SA of Ze's IPsec from the kernel, in the order of the settlement below, sets the forwarding default to accept, and lists what went. The SAs go before the tunnel entries that name them, and the forwarding default changes before the last round, so that a run that the kernel stops half way leaves something that the next run finds. Without a policy in the range the default stays as it is, because nothing then says that the value is Ze's. It works with Ze stopped, and beside a Ze whose IPsec does not run on the kernel. When the sign is taken, it changes nothing, and names the process. For an engine it also names the commit to make. When the kernel has rules and nobody holds the sign, the command first watches the name for 5 seconds, and says so before. Only when nobody takes it in that time does it take the sign itself, and list the rules again. The reason: an engine can run without the sign for a moment, when another program had the name at its start and has just ended. Without rules the command answers at once. Once it has the sign, the command works for at most 4 seconds, which is less than the 5 for which a starting engine waits. So it never takes out a rule of an engine that started meanwhile. When the time is over, it stops half way, says what went and that the rest still drops, and gives the sign back. The same command then goes on with the rest. The removal of the package runs it after it stopped `ze.service`, as one line of its script.

### The takeover on Linux (phase 2)

| Step | What the kernel backend does |
|------|------------------------------|
| 1. Before the first apply changes anything | It lists the policies and the SAs, and deletes the old SAs, which only a kill leaves. First, because a new hold can replace the one policy that names an SA |
| 2. The first apply | It installs as today: final entry, operator entries, holds. Each new rule with an old selector replaces the old one. Between the operator entries and the holds comes round 1: each old policy that lets packets pass, and whose selector no new rule has, goes. A new hold replaces the old tunnel entry of its selector and ranks last, so an old `bypass` behind that tunnel would otherwise pass the packet |
| 3. The settlement, before the first peer starts | It removes the other old policies whose selector no new rule has: in round 2 the tunnel entries, in round 3 what drops. So no old `bypass` loses the entry that stood before it |
| 4. At its own stop | It gives the forwarding default back as `accept` when step 1 found old rules. The value that it found was that of the earlier engine |

| What goes wrong | What Ze does |
|-----------------|--------------|
| Another Ze runs IPsec in this network namespace: a holder of the sign that is root or the user of Ze | The takeover waits. Ze changes no rule of the other one, also not at its own stop, starts no peer and refuses a commit that changes `vpn ipsec`. A commit that deletes `vpn ipsec` goes through, here and in the two rows below. Until then nothing protects the traffic of the tunnels in this configuration, unless a rule of the other Ze names it. `doctor-ipsec-takeover-waits` names the process. Ze looks again every 10 seconds, and goes on when the other one has ended. It takes the sign before it lists the rules, so that an engine which comes back meanwhile does not lose its new rules. A restart of the other Ze counts as its end: this one then takes over, and the other one waits. Any other holder stops nothing, so that no other user of the host can block IPsec with the name |
| The kernel does not list the policies or the SAs | The takeover waits, as on VPP: the old rules stay in force, nothing goes in, no peer starts, a commit is refused. Ze tries again every 10 seconds, and reports `doctor-ipsec-takeover-waits` with the answer of the kernel. Ze cannot know whether old rules are there. If there are none, all traffic is in the clear until Ze can write, and the message says both. When Ze has no `CAP_NET_ADMIN`, the message names that capability and how to give it. A kernel without XFRM has no old rules, and the start goes on as today |
| The kernel does not delete an old policy or SA | The peers start. Ze reports it and tries again every 10 seconds. The exception is a policy of round 1, which lets packets pass: until it is gone, each new hold that would replace an old tunnel entry waits, and no peer starts. A hold for a tunnel that is new goes in at once. A delete that answers "not there" counts as done |

An engine without IPsec on the kernel removes nothing.

### Transformation Path
1. Drain or `bye` to a kind of end. Kind of end to what `shutdown` and the backend leave.
2. Listing of the kernel to old rules, in `internal/component/ike/dataplane`. Old rules and new ones to the three rounds.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Daemon ↔ engine | The drain and `bye`, which exist | No |
| Engine ↔ dataplane package | `TunnelTakeover` for the kernel, and a close that leaves the rules | No |
| Ze ↔ kernel | The index of a policy, in both directions | No |

### Changed-Wire Census

No message of a protocol and no JSON key changes. The index of a kernel policy, which Ze sends as 0 today, gets a value.

**Search evidence:** searched `.Index` and `xfrmPolicyFromParams` in `internal/component/ike` and `vendor/github.com/vishvananda/netlink` on 2027-01-01. Positive control: `msg.Index` in the library's `xfrm_policy_linux.go` is found, on the write and on the read side.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Index of an XFRM policy | writer | `internal/component/ike/dataplane/xfrm_linux.go`, `xfrmPolicyFromParams` | Sets none | The index of Ze's range |
| Index of an XFRM policy | reader | The takeover, the command and the doctor | New. `policyInfoFromKernel` does not read it | They find Ze's policies |

### Integration Points
- `runEngine` - reads the drain and the `bye`. `ike` declares a drain budget of 1 second, as `vpp` does.
- `stopPeerSession`, `removeChildSAKeeping` - can leave the policies and take the SAs.
- `holdOldTunnels`, `settleOldRules`, `takeoverFindings` - say "the kernel" where they say "VPP" today.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The kernel keeps a chosen index, also through a replacement | Facts of `ipsec-8`, read | `TestPolicyIndexSurvivesInTheKernel`, on Ze's kernel 7.4 on 2027-01-02 | confirmed |
| A-2 | Both restarts leak today, on both dataplanes | The code | The lab scenario and the VPP check: 67 clear packets on Linux and 2 on VPP with the code before phase 2, 2 January 2027 | validated |
| A-3 | The drain reaches `ike` before its connection closes, and a restart of the plugin sends neither drain nor `bye` | `vpp` relies on the first. The second was read in the plugin server | `TestHowTheEngineEnds` | unvalidated |
| R-1 | The next engine never comes, and a router with `unmatched discard` stays shut | SSH does not answer | The operator's own `bypass` stays too, as while Ze ran. `ze doctor` and the command | open |
| R-2 | Ze removes a policy of another program | A strongSwan beside Ze loses a rule | The range (AC-1). When Ze replaces such a policy, the kernel keeps its index. It then stays. The other direction: a program that writes over a policy of Ze's keeps the index of Ze's. The command then removes that policy (AC-1), and the settlement of phase 2 has the same effect when no new rule has its selector. So the help and the guide say to run the command before another IPsec program starts | open |
| R-3 | Tests that close the connection expect an empty SPD | Red tests | They announce the stop that they mean, or go to the test judge with this spec as the source | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze ipsec hold remove` without a daemon | → | The command | `test/ipsec/ipsec-hold-remove.ci` |
| `ze request plugin restart ike`, and `ze request restart` | → | The end that leaves the rules, and the takeover | `test/ipsec/ipsec-restart-keeps-the-rules.ci`, `test/vpp/vpp-ipsec-restart-keeps-the-rules.ci` |

## Acceptance Criteria

"Dropped" means: the capture of the WAN shows no packet with an address of the protected networks outside ESP. "A restart" is `ze request restart` and `ze request plugin restart ike`, each.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `sudo ze ipsec hold remove` after a kill, beside policies of another program and of OSPFv3 | The kernel has no policy of Ze's IPsec and no SA that one of them names, it forwards by default, and the traffic follows the routes. The answer lists what went. It can take 5 seconds longer, and the command says what it waits for. When the 4 seconds are over, the answer says what went, the rest still drops, and the same command goes on. The help and the guide say to run the command before another IPsec program starts | The policies of the others. An SA that no policy names, from a kill between two installs: nothing says whose it is. Gone as well: a policy that another program wrote over one of Ze's, with the same selector. It keeps Ze's index, and the kernel does not say who wrote it. The answer lists it |
| AC-2 | The same command while an engine uses the kernel in this network namespace, also one of another configuration folder, and one that started while another program had the name, when that program has just ended. And a start of IPsec while the command works | It changes nothing, and names the process and the commit. The start has its rules in afterwards | In another network namespace the command works: the rules there are others. Beside a program of another user that holds the name it refuses too, and names that process and its user |
| AC-3 | The kernel has rules of Ze's IPsec, and no engine uses them: Ze is stopped, or runs without IPsec on the kernel | They stay. `sudo ze doctor` and `ze show doctor` report `doctor-ipsec-old-rules-kept`, and give the start of Ze or the correction of `vpn ipsec` first, and the command second. Without `sudo`, `ze doctor` says that it cannot read them | All of them, until a person decides |
| AC-4 | A restart on Linux, with a host behind Ze sending to a tunnel that is up, under both values of `unmatched` | The traffic is dropped from the first step of the exit until the tunnel carries it again. Between the two engines `ip xfrm state` lists no SA of Ze | Traffic that no tunnel names is treated as while Ze runs. Once the next engine has applied, a tunnel without a hold is in the row of the table of moments for its kind: the sibling specs own them |
| AC-5 | A restart on VPP, `ze request restart` with systemd | The SPD stays bound, and the traffic is carried or dropped until the new tunnel carries it. Then no old SA is left | As AC-4 |
| AC-6 | A restart on Linux, and the file changed before: a peer is gone, a `bypass` of order 900 is gone, a `discard` of order 950 behind it is gone | Before the first peer starts, each of the three is out, in the order `bypass`, tunnel entries, `discard` and hold. The `bypass` is out before the first new hold is in. The other rules stand without a gap | The traffic of the deleted peer follows the other entries from then on |
| AC-7 | The kernel does not list the policies, or the SAs, at a start, once because Ze has no `CAP_NET_ADMIN`. And it refuses to delete one old policy | As the table "What goes wrong" says. Once the kernel answers, the tunnels come up with no restart | Until then the old rules decide |
| AC-8 | An announced stop on Linux, also after a restart and after a kill. And a commit that deletes `vpn ipsec`, on both dataplanes | No rule and no SA of Ze's IPsec is left, and the kernel forwards by default | On Linux the traffic is then in the clear, as today. The stop is in the sibling spec that waits for Thomas |
| AC-9 | An announced stop on VPP | Ze takes no rule out, and VPP ends with them | None: nothing forwards afterwards |
| AC-10 | A commit adds the first `vpn ipsec`, with the default `unmatched discard`, together with another new plugin that fails its start | The commit is refused. The kernel and VPP hold no rule of Ze's IPsec, and the SSH session of the person who commits goes on. Beside old rules: each of them is back, and no new one is left | None: the running configuration has no IPsec |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPolicyIndexSurvivesInTheKernel` (`dataplane`, integration) | A-1: chosen, in use, kept through a replacement | passed on Ze's kernel 7.4, 2027-01-02 |
| `TestHoldRemoveTakesZesOwnAlone` (`dataplane`, integration) | AC-1, and that a removal without rules does not wait | written |
| `TestHoldRemoveTakesAPolicyWrittenOverOneOfZe` (`dataplane`, integration) | AC-1, the opposite case: it goes, and the answer lists it | written |
| `TestRemovalAndTheForwardingDefault` (`dataplane`) | AC-1: a kernel without that request, and a refusal of it, after which the next run still finds a rule | written |
| `TestRemovalStopsAtItsLimit` (`dataplane`) | AC-1, when the 4 seconds are over: the answer has what went, nothing more changes in the kernel, and the sign is free for the next run | written |
| `TestHoldRemoveAnswersWhatWent`, `TestHoldRemoveSaysThatItWaits` (`internal/component/ike/cmd`) | AC-1: the list, and the line about the 5 seconds | written |
| `TestPackageRemovalTakesTheIPsecRulesOut` (`internal/le/build/release`) | The line in the package script | written |
| `TestHoldRemoveRefusesBesideTheEngine` (`internal/component/ike/cmd`, integration) | AC-2, with two network namespaces, and with a holder of another user, which is refused and named | written |
| `TestHoldRemoveRefusesWhenTheEngineTakesTheSignMeanwhile` (`internal/component/ike/cmd`, integration) | AC-2: the engine started beside another program with the name, which has just ended | written |
| `TestHoldRemoveSaysWhyItRefuses` (`internal/component/ike/cmd`) | AC-2: the words of each refusal | written |
| `TestEngineGetsTheSignAfterTheOtherHolder`, `TestCloseEndsTheTriesForTheSign` (`dataplane`) | AC-2: the tries of an engine without the sign, and their end | written |
| `TestEngineWaitsForTheRemoval` (`dataplane`, integration) | AC-2: a start while the command works | written |
| `TestLoadGivesTheSignToTheBackend`, `TestBackendSwitchWaitsBeforeTheOldRulesGo` (`engine`) | AC-2: the engine hands the sign on, and waits for it while the old rules stand | written |
| `TestDoctorReportsKernelRulesThatNobodyUses` (`dataplane`) | AC-3, with the sign and without, and without the right to read | |
| `TestHowTheEngineEnds` (`engine`) | Each row of "How the engine ends" for both backends, and that the SAs go on Linux. AC-10: no drain, no `bye` and never in service leaves no rule, and with old rules found they stay. A failed listing of the old rules, followed by an end before the engine was in service, leaves the old rules alone | passed on kernel 7.4, 2027-01-02 |
| `TestLinuxTakeover` (`dataplane`, integration) | AC-4, AC-8: the SAs of a kill before the first rule, a hold with the old selector, and the forwarding default | passed on kernel 7.4, 2027-01-02 |
| `TestSettlementRemovesWhatPassesFirst` (`dataplane`) | AC-6: the recorded order of the three rounds, and round 1 before the first new hold | passed on kernel 7.4, 2027-01-02 |
| `TestKernelTakeoverWaitsForTheLists`, `TestOldBypassThatStaysHoldsTheOldTunnelsBack`, `TestOldSAsGoBeforeTheFirstRule`, `TestOldEntryStaysUntilItsSuccessorIsIn` (`dataplane`) | AC-7, the part of the backend: each list and each delete refused, the words for a missing `CAP_NET_ADMIN`, and OSPFv3 beside it. An old operator entry stays while the kernel refuses its new one | passed on kernel 7.4, 2027-01-02 |
| `TestForwardingDefaultAfterATakeover` (`dataplane`) | AC-8: the forwarding default after a stop and after a refused first apply | passed on kernel 7.4, 2027-01-02 |
| `TestLinuxTakeoverWaits` (`engine`) | AC-7: no list, and an old bypass that stays: a commit meanwhile, and the retry. With the bypass, the hold of the old tunnel waits, that of the new one goes in, and no peer starts | passed on kernel 7.4, 2027-01-02 |
| `TestDeletionGoesThroughWhileTheTakeoverWaits` (`engine`) | AC-7 and AC-2: a commit that deletes `vpn ipsec` during each wait, and its rollback, after which the peers start once the kernel answers | written, not run |
| `TestRoundOneComesBeforeTheHolds`, `TestSettlementWaitsForARefusedEntry` (`engine`) | AC-6: the order of a start and of a first commit. The old rules stay while the kernel refuses the final entry or a hold | passed on kernel 7.4, 2027-01-02 |
| `TestInterfaceEntriesWaitWithTheTakeover` (`engine`) | AC-7: the entries and the guard of an XFRM interface wait too, without a finding of their own, and go in with the pass that ends the wait | passed on kernel 7.4, 2027-01-02 |
| `TestStopSaysWhichOldRulesAreLeft`, `TestUnannouncedEndIsAWarning` (`engine`) | AC-8 and AC-4: what the log says after a stop that leaves a rule, and after an end that nobody announced | passed on kernel 7.4, 2027-01-02 |
| `TestTakeoverWaitsBesideARunningZe`, `TestTakeoverDoesNotWaitForItself` (`dataplane`) | AC-2: beside another Ze nothing changes, and the takeover goes on when that one ends | passed on kernel 7.4, 2027-01-02, before the sign was taken first |
| `TestTakeoverTakesTheSignBeforeItLists` (`dataplane`) | AC-2: an engine that comes back while this one lists the rules does not get the name | written, not run |
| `TestTakeoverBesideARunningEngineInTheKernel` (`dataplane`, integration) | AC-2: the same with the real sign and in the kernel | passed on kernel 7.4, 2027-01-02, before the sign was taken first |
| `TestEngineNeverInServiceGivesBackWhatItFound` (`dataplane`), `TestVPPNeverInServiceGivesBackWhatItFound` (`dataplane`) | AC-10, beside old rules: each old rule is back, also the tunnel and the `bypass` that the commit lacked, and an entry whose action the commit turned round | written, not run in this form |
| `TestNothingStaysWithoutOldRules`, `TestVPPNothingStaysWithoutAnOldSPD` (`dataplane`), `TestRefusedFirstCommitBesideOldRules` (`engine`) | AC-10: the first answer came late and named no old rule, so all goes. The log after a refused first commit names a command that works there | written, not run |
| `TestStopTakesOutWhatCouldNotBeReadBefore` (`dataplane`) | AC-8, after a takeover that waited until the stop | passed on kernel 7.4, 2027-01-02 |
| `TestLinuxTakeoverKnowsEachSelector` (`dataplane`, integration) | AC-4: the final entries of IPv4 and IPv6, and entries with a port or an ICMP type, are known again in the kernel | passed on kernel 7.4, 2027-01-02 |
| `TestLinuxTakeoverWithAChangedFile` (`dataplane`, integration) | AC-6 in the kernel, with the order of what goes | passed on kernel 7.4, 2027-01-02 |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-hold-remove` | `test/ipsec/ipsec-hold-remove.ci` | A kill, `ze doctor`, and the command | |
| `ipsec-restart-keeps-the-rules` | `test/ipsec/ipsec-restart-keeps-the-rules.ci` | A restart, the policies in between, and after it. Then a stop that leaves none | |
| `vpp-ipsec-restart-keeps-the-rules` | `test/vpp/vpp-ipsec-restart-keeps-the-rules.ci` | The stand-in for VPP keeps the SPD bound | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `planned-restart-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | AC-4 with a capture on the WAN, `unmatched bypass`, both restarts. Red before phase 2. Negative control: the command runs, and the same capture then counts clear packets. It prints the time until the tunnel is back. An OSPFv3 entry with IPsec stands beside the tunnel and stays: both use one backend in one process | |
| `planned-restart-unmatched-discard-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | AC-4 as above, with the default `unmatched discard` | |
| `ipsec-wireguard-vpp-memory`, new check `ipsec-plugin-restart` | `internal/le/test/deployment/` | Ze with the kernel backend | AC-5 on VPP v26.06 by the restart of the plugin, which needs no systemd. The checks `ipsec-after-ze-killed` and `ipsec-after-ze-killed-beside-entries` stay green as they are | |

## Subsystems changed
- `internal/component/ike` - the index, the sign, the command, the finding, the kinds of end, and the takeover on Linux

### Integration Checklist
- [ ] YANG, environment variable, metrics: N-A. CLI: one local command of fixed words in `internal/component/ike/cmd`, after `ze kernel module load`. Its answer is a list, for every pipe
- [ ] Doctor: no new code. `doctor-ipsec-old-rules-kept`, `doctor-ipsec-takeover-waits` and `doctor-ipsec-spd-undo-incomplete` gain the kernel

### Documentation Update Checklist
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md`: the rows of both restarts and of a stop in the table of moments, a row for `ze request plugin restart ike`, and the settlement
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`: "SPD dispositions", "The rules that outlive ze", "Rules that no IPsec of this ze uses", and in "The holds" the paragraph on a killed `ze`
- [ ] `docs/architecture/doctor-and-health-checks.md`: the check of the kernel. `docs/architecture/testing/interop.md`: the scenario

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | A restart keeps tunnel traffic out of the clear |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/guide/vpp.md`, `docs/guide/command-reference.md` | What a restart and a stop do with the rules, the command, and the three `ip xfrm` commands for a host without Ze. `docs/guide/vpp.md` also names the stop of the unit of VPP, for a VPP that does not end after a stop of Ze |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: `grep -n restart website/use-cases/site-to-site-vpn/index.md` finds no line | Nothing |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: `grep -in ipsec` of the three pages finds no row on a restart | Nothing |
| Wiki, updated by the wiki sync (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md`, `../wiki/vpp.md` | They follow the guides |

## Design presentation

### What changes
- While Ze or its IPsec plugin restarts, tunnel traffic is dropped, or on VPP carried on. None leaves in the clear.
- On Linux one command takes the IPsec rules of Ze out of the kernel when no Ze uses them.

```text
ze request restart, ze request plugin restart ike
   engine 1 ends      sessions and keys go, the rules stay and drop
   engine 2 starts    lists old rules -> puts its own in -> removes the rest -> peers start
ze request shutdown, systemctl stop or restart ze
   Linux: all rules go, as today       VPP: ends with its rules
```

### Before and after

10.1.0.5 pings 10.2.0.7 through the tunnel `branch`, and you run `ze request restart` on a Linux router. Seen on the WAN cable:

| Before | After |
|--------|-------|
| ESP, then `10.1.0.5 > 10.2.0.7: ICMP echo request` for some seconds, then ESP | ESP, then nothing for some seconds, then ESP |

Ze was killed and does not come back, and you want the traffic out for now:

```text
$ sudo ze doctor
warning: the kernel still holds the IPsec rules of an earlier Ze, and no IPsec engine uses them.
  They drop the traffic of its tunnels.
  fix: sudo systemctl start ze
  or, to send this traffic without protection: sudo ze ipsec hold remove
```

Before, `ze doctor` says nothing about it, and `ip xfrm policy delete` removes one rule at a time.

### Alternatives set aside
- **The SAs stay on Linux too, as after a kill.** The tunnel would carry traffic on for the seconds of the restart. But keys would outlive each restart by design, and a Ze that does not come back would leave them working.
- **The daemon tells the engine that the plugin restarts.** It changes the plugin server for one plugin, and a failure of the plugin would still leak.
- **Ze takes the tunnels out and leaves the holds alone.** It is a second kind of exit with its own set of rules, and a tunnel without a hold would leak.
- **The old rules known by their ranks, or from a record in Ze's store.** Operator entries and tunnels have no rank of their own, and a record can disagree with the kernel.
- **A start removes rules that nobody asks for.** It can guess wrong. Thomas chose the report for VPP.

### Documents departed from
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "SPD dispositions": "not acting as an IPsec implementation then (owner decision 2026-10-20)." Before: after each exit Ze holds no entry and no SA. After: that is so after an announced stop on Linux and a deleted `vpn ipsec`. After every other end the rules stay. Thomas changed his decision for a planned restart on VPP on 1 January 2027. That Linux does the same is an agent's derivation from the rule in `core-design.md`, "not while it starts, restarts, stops or is configured". Thomas was not asked about Linux, and is told.
- `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "The settlement between the first apply and the peers": "that contract, such as the Linux kernel, skips them." After: the Linux kernel has the contract.

### Choices for Thomas
none

## Implementation Steps

Each phase lands alone, with its pages.

1. **Phase: The way out (Linux).** First `TestPolicyIndexSurvivesInTheKernel`. Then the index, the sign, the command with its line in the package script, and the finding. Until phase 2 it serves a Ze that was killed, and it also replaces the `ip xfrm` command that the page "The holds" gives for a deleted peer.
   - Verify: AC-1 to AC-3
2. **Phase: The restart.** First the lab scenario and the VPP check, red. Then the kinds of end, and the takeover on Linux.
   - Verify: AC-4 to AC-10, and the three hub scenarios of `spec-ipsec-hold-before-delivery` as they are

## Known Limitations
- **`systemctl restart ze`, and so each upgrade of a package, is an announced stop on Linux.** The rules go, and the traffic leaves in the clear until the new Ze has applied. `spec-ipsec-stop-and-route-based-tunnels` owns it.
- **A tunnel without a hold,** once the next engine has applied and until the tunnel is up: unnamed, in transport mode, route-based, or on VPP under `unmatched bypass` where no old rule tells its traffic. The sibling specs own them.
- **A commit that deletes `vpn ipsec` and is refused after the plugins committed** takes the rules out until the earlier configuration is applied again. Until then tunnel traffic can leave in the clear. That is a defect, and `spec-ipsec-tunnel-traffic-never-in-clear` owns it (phase "Refused commits", AC-4). Its A-3 assumes that the engine gets `config-complete` before its process ends. In `internal/component/plugin/server/reload.go`, `stopCollectedProcesses` runs after the transaction committed and sends `bye` with the reason `removed`, so the process ends first. The author of that spec has to check it.
- **A commit that adds the first `vpn ipsec` beside old rules, and is refused after `ike` ran.** Everything goes then, the old rules too, so traffic that they dropped before leaves in the clear. `spec-ipsec-tunnel-traffic-never-in-clear` owns it (phase "Refused commits").
- **A commit that adds the first `vpn ipsec` beside old rules, and is refused before `ike` was in service.** The old rules come back, and the old SAs do not. After a kill the old tunnels carried traffic until their keys expired. From that commit on they drop it. On Linux the old entries of XFRM interfaces can be gone too. Such an interface drops a packet without an SA.
- **`ze uninstall all` and `ze uninstall systemd` do not run the command.** They reach IPsec only through a registration that does not exist yet, and `spec-ipsec-tunnel-traffic-never-in-clear` adds it. After a kill with no start since, run `sudo ze ipsec hold remove` first. Without Ze on the host: `sudo ip xfrm policy deleteall`, `sudo ip xfrm state deleteall` and `sudo ip xfrm policy setdefault fwd accept`, which also delete what another program has there.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 4.4.1 | `unmatched discard`: the order of the operator holds through a restart | `unmatched bypass` passes what no tunnel names | `TestSettlementRemovesWhatPassesFirst` | `planned-restart-no-cleartext-leak` |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/ike/...`, `./le test integration` with `interop-ipsec`, `./le test deployment vpp scenario ipsec-wireguard-vpp-memory` and `./le go lint run scope "./internal/component/ike/..."`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove plan/release/fixes/spec-ipsec-rules-outlive-a-planned-restart.md`)

## Review Gate

### Run 1
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
