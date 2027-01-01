# Spec: ipsec-links-wait-for-the-spd

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | An IPsec router on VPP sends protected traffic in the clear at each boot |
| RFC gaps | RFC4301-5-1, RFC4301-5.2-1, RFC4301-5.2-9 |
| Depends | `spec-ipsec-vpp-final-entry-before-bind` (its edits in the IPsec component are uncommitted and belong to another session. This spec starts after they land) |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

With `vpn ipsec backend vpp`, Ze binds its IPsec rules (the SPD) to one VPP interface, the one of `vpn ipsec interface`. This spec calls it the WAN link. VPP judges no packet on an interface without an SPD.

At a boot, Ze sets the WAN link up before IPsec binds the SPD. Until the bind, a packet for a protected network leaves in the clear when a route takes it, and VPP accepts every clear packet that arrives. The same happens after each restart of VPP. This was found by reading the code on 1 January 2027. It was not run.

**Goal:** the WAN link goes up only when VPP holds the IPsec rules on it. Nobody is locked out of a router by a link that waits for ever, and an operator can read why a link is down.

**How:** the VPP firewall already holds links down until its ACLs are bound (`vpp.LinkHold`). That hold knows one holder. It learns to know several, and IPsec becomes the second one.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - registration, compile tags
  → Constraint: the VPP component may not name IPsec. The holder registers with its name and its words.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - "Links wait for their ACLs", "After a VPP restart"
  → Decision: a pass takes a ticket, marks only what it bound, and then releases. IPsec does the same.
  → Constraint: the VPP firewall is the only owner of interface ACLs. IPsec writes none.
- [ ] `docs/research/vpp-deployment-reference.md` - `StartupLinkHold`, the startup features, the Design decisions
  → Constraint: selected settings hold immutable facts only, so that equal candidates compare equal.
  → Constraint: Ze takes no VPP interface down in its model while VPP recovers. A link that waits stays silent in the monitor.
- [ ] `docs/architecture/vpp-direct-start.md` - "When a ze finds its VPP running"
  → Constraint: a returning ze adopts its VPP, whose links are up and forward.
- [ ] `docs/architecture/vpp-host-tuning.md` - read for its decision on resources
  → Constraint: none for this work.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - the one writer, `addressWorker`, the 10 second timer
  → Constraint: every writer of the engine state holds `applyMu`. Peers start in `OnAllPluginsReady`.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Decisions, "SPD dispositions", "VPP recovery"
  → Decision: a start never refuses the IPsec block. Ze installs what it can, logs each problem and reports it (2026-11-19). It covers a catch-all that VPP refuses (2026-11-20) and a WAN bind that VPP refuses.
- [ ] `docs/guide/ipsec.md` - "The catch-all entry", "When the entry is not there", "A WAN address that comes and goes"
  → Constraint: a WAN without an address is normal. The bind may not wait for an address.
- [ ] `docs/architecture/iface/management.md` - "The Linux side of a data-plane interface"
  → Constraint: a waiting link still has its Linux device and its addresses.
- [ ] `docs/architecture/core-design.md` - Design decisions, "Plugin failure decisions"
  → Constraint: ze always starts, and its management must stay reachable.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md`, and RFC 4301 Sections 4.4.1, 5, 5.1 and 5.2 in full text
  → Constraint: Section 4.4.1: the SPD "must be consulted during the processing of all traffic (inbound and outbound), including traffic not protected by IPsec, that traverses the IPsec boundary".
  → Constraint: Section 5: "If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded."
  → Constraint: Section 5.2: "IKE traffic MUST have an explicit BYPASS entry in the SPD". The bind already brings these entries.

**Key insights:**
- The defect holds. At a first boot the order comes from the plugin tiers, and not from a signal. After a restart of VPP, or a late connection, it comes from one signal that has no order among its followers.
- A bind needs the interface and not an interface that is up. So nothing waits in a circle.
- The hold has one `filtered` mark for each link. The first holder that marks a link releases it for all.
- A protected packet has no PROTECT entry until its tunnel is negotiated. Until then the final entry decides: `unmatched discard`, the default, drops it. `unmatched bypass` lets it out, and the operator asked for that.

## Current Behavior (MANDATORY)

**Source files read:** (the IPsec component at `HEAD`, and `vpp_restored.go` also as it stands uncommitted)
- [ ] `internal/component/vpp/link_hold.go` - the hold: one wish for all links, one `filtered` mark for each link, waiting links, tickets. `link_hold_release.go` beside it raises them
- [ ] `internal/component/vpp/startup_feature.go` - `StartupFeature`, `StartupLinkHold`, `HoldsLinks`. A feature must name a `.so` file, and a link hold must bring three ACL callbacks. `startsSameVPP` in `startup_requirements.go` decides whether a commit restarts VPP
- [ ] `internal/plugins/iface/vpp/link_hold.go` - `requestAdminUpLocked` asks the hold before it sets a link up. `ReleaseWaitingLinksWhenHoldOff` raises all when nobody holds
- [ ] `internal/plugins/firewall/vpp/link_hold_linux.go` - the one holder of today
- [ ] `internal/component/iface/restored.go` - `FollowDataplaneRestored`, the signal after an interface pass and after a commit that left links waiting
- [ ] `internal/component/ike/engine/register.go` - the first apply in `OnConfigure`, the start of the peers
- [ ] `internal/component/ike/engine/apply.go` - `applyPolicyInterface`, `assertUnmatched`, the operator's entries, `retryPolicyInterface`. `dynamic_wan.go` and `final_entry_retry.go` hold the worker and its timer
- [ ] `internal/component/ike/dataplane/vpp_policy.go` - the bind
- [ ] `internal/component/ike/dataplane/vpp_restored.go` - the replay after a restart
- [ ] `internal/component/vpp/lifecycle.go` - `checkRecoveryEnd` keeps a recovery open while links wait
- [ ] `internal/le/test/deployment/vppevidencememory.go` - the lab that captures the cable

### The order of events

| Moment | First | Then | Producer |
|--------|-------|------|----------|
| Boot, and VPP connects in its own step | The interface plugin makes the links and sets them up | The firewall, and after it ike. Static routes need only the interface plugin, so nothing orders them and ike | The tiers from `Dependencies` and `OptionalDependencies` in each `register.go`. One tier ends before the next begins. ike depends on `firewall` |
| Boot, and VPP connects later | The interface pass (`reconcileOnVPPConnectedWith`) sets the links up | `notifyDataplaneRestored` wakes static routes, traffic control, the firewall and the IPsec backend, each in a worker of its own | `internal/component/iface/restored.go` |
| VPP restarts under a running ze | The interface pass (`settleVPPReconnect`) | The same signal. `fib-vpp` sends the main table as soon as VPP answers | The same |

So at a healthy first boot ike does not follow the signal: its tier comes after the one of the interfaces. Both orders end the same way, with the links up first and the rules later.

### The window

| Question | Answer, by reading |
|----------|--------------------|
| Which links? | The WAN link alone. Ze has one SPD on VPP, and binds it to `vpn ipsec interface`. Every other link is outside the IPsec boundary by configuration |
| How long at a boot? | From the "up" of the WAN link to the bind: the rest of the interface step, the whole firewall step, and the IPsec step. Nobody measured it. One apply of the firewall may take up to 60 seconds (`MaxBackendDeadline`) |
| How long after a restart of VPP? | From the "up" to the bind in the worker of the IPsec backend. The bind comes last, after every SA and entry, so it grows with the number of tunnels |
| How long at most? | Without end, when VPP refuses the bind. `ze doctor` reports that today |
| Does `firewall backend vpp` close it? | No. The link waits for its ACLs, and goes up when they are bound, which is before ike |
| What holds a link today, and for how long? | `vpp.LinkHold`, until the firewall applied. No answer from VPP: a new try every 30 seconds. An answered refusal: the link stays down until a commit repairs the firewall. There is no time limit |
| What happens when the holder never answers? | The link stays down, `doctor-firewall-reapply` names it, and the recovery of VPP stays open |

### The Linux kernel backend

| Question | Answer, by reading |
|----------|--------------------|
| Is the same window there at a boot? | Yes. The interfaces are up before ike applies, and can be up before ze runs. Linux accepts what no XFRM policy matches |
| What closes it? | The first apply: `assertUnmatched` installs the final entries, for the whole host, before any other entry. Nothing holds a link or the forwarding back before |
| How long? | The same steps of the start. It was not measured |
| Is it this mechanism? | No. On VPP, Ze decides when a link goes up. In Linux the host can set a device up without Ze. So this spec does not design for it. See Known Limitations |

**Behavior to preserve:**
- The firewall as the only holder: same messages, same order, same findings.
- A link that is up is never set down by a hold. That is true today: a link that the hold keeps gets no message.
- The start rules of IPsec: a refusal is recorded, tried again, and ends nothing.
- The monitor sends no `interface/down` for a link that waits, so routing protocols keep their routes while VPP recovers.
- The kernel backend.

**Behavior to change:**
- The WAN link stays down until the SPD is bound and the entries of the configuration were tried.
- The hold knows who holds which link, and says it.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The hold of VPP links | `internal/component/vpp/link_hold.go`, `LinkHold` | Keeps every link down until the firewall marked it | Extends: one mark for each holder and link. A link goes up when each holder that wants it has marked it |
| The declaration of a holder | `internal/component/vpp/startup_feature.go`, `StartupLinkHold` | Belongs to a feature that loads a VPP plugin, and holds all links | Extends: a feature may hold links without a plugin, and may name the links it holds |
| Tickets | `LinkHold.TakeTicket`, `MarkFiltered` | A mark never lands on another VPP process or on a reused number | Extends: the same ticket, with the holder's name |
| Deny ACL on a waiting tunnel | `deny_acl_linux.go` in `internal/plugins/firewall/vpp` | Blocks a tunnel, which passes packets while it is down | Does not apply to IPsec: only the firewall writes ACLs. It stays on a tunnel until the last holder is done |
| The bind with its final entries first | `spec-ipsec-vpp-final-entry-before-bind` | The SPD holds its final entries when it is bound | Extends: the mark comes after it |
| Start rules for the SPD | `applyPolicyInterface`, `installSPDPoliciesAtStart` | Installs what it can, and records the rest | Extends: the end of these steps is the end of the hold |
| The address worker | `addressWorker`, `retryPolicyInterface` | Binds again when an interface appears or an address changes, and runs the 10 second timer | Extends: also runs when the interface pass left the WAN link waiting |
| The signal after an interface pass | `iface.FollowDataplaneRestored` | Runs after a connection, and after a commit that left links waiting | Extends: it reaches the address worker too |
| The worker that asks VPP each second whether it is alive | `internal/component/vpp/lifecycle.go` | Supervises VPP, and limits `vpp-output` | Extends: it also looks at the time limit of a hold. No new goroutine |
| Recovery end check | `checkRecoveryEnd` | Keeps a recovery open with the words "waiting for firewall rules" | Extends: it names the holder |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | covering door | "Always-on code MUST NOT import a gated package." | agrees | The declaration of IPsec lives in the `ze_vpp` file of the dataplane package. The VPP component reads names from registrations |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Links wait for their ACLs | `internal/plugins/firewall/vpp` | "To close that window, the `firewall-acl` startup feature declares" | agrees | The firewall keeps its declaration and its way to mark. IPsec becomes a second holder of the same hold |
| `docs/research/vpp-deployment-reference.md` | startup.conf Syntax | `internal/component/vpp` | "Registration requires all three deny-ACL callbacks" | departs | A holder that can block no tunnel has no such callbacks. The page then says: all three or none |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | ICMP error messages carried by a Child SA | `internal/component/ike/engine` | "**Owner decision, 2026-11-19: start-up never refuses the IPsec block.**" | agrees | When VPP refuses the rules, the link goes up, and the finding stands. A link that stays down would refuse the block in another way |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike/dataplane` | "On VPP, Ze binds its one SPD to the WAN interface named by" | agrees | So the hold of IPsec names one link |
| `docs/architecture/vpp-direct-start.md` | When a ze finds its VPP running | `internal/component/vpp` | "VPP outlives a `ze` that died, on every host, and with systemd also one that stopped." | agrees | The links of an adopted VPP are up, and stay up |
| `docs/architecture/vpp-direct-start.md` | Facts | `internal/component/vpp` | "VPP v26.06 takes one IPsec SPD (the list of IPsec policies) for each interface. While one is bound, the API message `ipsec_interface_add_del_spd` refuses to add any SPD, also the same one, and answers -12 (`VNET_API_ERROR_SYSCALL_ERROR_2`)." | agrees | This is the refusal that AC-7 uses |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike` | "[RFC4301-5-1] [MUST] If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded (§5)" | agrees | No packet crosses the WAN link before the SPD is there. The other paths of the row stay |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derived | "When Ze does not believe the host has enough resources" | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "Ze starts VPP directly from the bytes in the ze binary." | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "A preloaded wrapper answers the file calls" | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "A build of Ze without VPP needs no C compiler" | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "One program is on the disk" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze refuses to run VPP unmanaged." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze knows how to manage and restart an external VPP" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a failure, when the VPP process is alive, forwarding continued" | agrees | The same process keeps its marks, and its links stay up |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "One timer: the alive test and the loss declaration" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "has exactly two forms. (1) Inside the single timer" | agrees | Both forms are rows of "The rules" |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Blackholing during the restart is accepted." | agrees | The WAN link stays down a little longer after a restart, and no route is withdrawn for it |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "systemd configuration: Ze cannot be sure" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Two limits. The alive test and the loss declaration" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Form (1) adopts on the presence of data" | agrees | An adopted VPP loses no link to a hold |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A recovery deadline and a crash-loop limit" | agrees | A link that waits keeps the recovery open, as with the firewall. The time limit of 120 seconds ends that wait |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a withdrawal Ze keeps retrying recovery" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The VPP loss itself triggers no withdrawal" | agrees | The monitor says nothing about a link that waits |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "is reported under `doctor-vpp-outside-unit` and used while it works" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze's own VPP build is always shipped with Ze" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze starts only its own VPP, the one installed with Ze." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Every Ze patch is ported to VPP version 26" | agrees | No patch is added |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "asked whether every image carries VPP, test images included, (a) yes" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "built the usual Debian way" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "VPP is post-release. The first release ships" | agrees | The page itself says that this row no longer holds |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze starts VPP only in a way that it controls" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Who starts VPP and which VPP runs are two questions." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "On a Linux server the `ze` program carries Ze's VPP" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A DEB, an RPM and every other package" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze does not work with a VPP that is not its own" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The time between two tries to start VPP doubles" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a withdrawal for repeated crashes" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze detects how to start VPP" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "When a new Ze finds the VPP that an older Ze release started" | agrees | The new VPP starts as at a boot, with the hold |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Every appliance image carries Ze's VPP unless" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events" | agrees | The IPsec worker reads the state again after each signal, so signals that coalesce lose nothing |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency edge loads" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1, a VPP API loss with the process alive" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "When Ze adopts the VPP, retained owners" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "a reconnect to the same pidfd-proven process whose full readback matches" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "resolves on the VPP lifecycle's two recovery forms" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "E-1 (unknown-outcome PPPoE session creation" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "C-1 (configured subscriber rate for PPPoE" | agrees | A subscriber session is no WAN link, so IPsec never holds one (AC-4) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | The holder's predicate reads the candidate only, so `ze config validate` works without a daemon |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "runs as one VRF-aware process serving all network instances" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject and stops" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the command before it." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When BGP graceful restart is enabled, reserve storage" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a record holding scalar keys beside a nested list" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are retired into `show bgp`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Interface admin state" | agrees | A held link is no command of the operator. Its way out is a commit |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`" | agrees | `ze interface wan0 up` is no way out: it would skip the hold. No message names it |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are standard pipe commands across subjects." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "fits the terminal horizontally." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "field names across all five" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "keys declares one default selector" | agrees | The texts of this spec use `ze show interface wan0` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command declares, for each of its" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "key has the BGP address family as its type" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility" | agrees | The Go contract of the hold changes with all its users in one commit |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a child command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is an IP form and only an IP form" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the peer rows themselves, a list, not the overview record" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the state cell of each peer of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "names the configured peer in `name`, not `peer`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the default key is `name`." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "we also want to be able to filter per the destination ip (ip)" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "selects peers in remote AS 65001" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "selects a configured name only." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A named commit holds announcements through its own action" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | IPsec holds a link only under `vpn ipsec backend vpp` |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "applies only to forwarded routes and preserves" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes" | agrees | A hold that ends by itself keeps the router reachable |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | The firewall is essential and holds without an end. IPsec is an additional service, so its hold ends |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "fails at boot, ze keeps only the management plane running" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling." | agrees | No plugin failure changes |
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
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "Proactive dataplane drift sweep interval" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "drift checks compare `missing`, `extra`, and `mismatch`" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "Dataplane drift checks use one subsystem name" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities" | agrees | The new scenario names the capabilities of the peer, as its siblings do |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | The engine and the hold share one process, so a plain call reaches the hold |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache" | agrees | No YANG changes |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out" | agrees | No commit takes an up link down. A link that a commit makes new carries no session yet |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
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
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry." | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | derived | "`ze init` claims every discovered device by default" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | derived | "takes only an explicit answer" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | derived | "Interface admin state" | agrees | No command raises a held link |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration that the VPP plugin reads: who holds which links.
- The interface backend, when it wants to set a link up.
- The end of the SPD steps of IPsec: a start, a commit, the address worker, the timer, and the replay after a restart.

### What a holder declares

A holder is a startup feature of the VPP component with a link hold, as today. New or changed facts:

| Fact | Type | `firewall-acl` | `ipsec-spd` (new) |
|------|------|----------------|-------------------|
| VPP plugin | `.so` name, or none | `acl_plugin.so` | None. VPP has IPsec in its core. A feature without a plugin must hold links, and brings no section, no flag and no message |
| Enabled | predicate over the candidate | `firewall backend vpp` | `vpn ipsec` is not empty, its backend is `vpp`, and `interface` is set |
| Which links | all, or names from the candidate | All | The one of `vpn ipsec interface` |
| Word for the operator | text | `firewall` | `ipsec` |
| Time limit | duration, or none | None | 120 seconds |
| Callbacks that block a waiting tunnel | all three, or none | All three | None |

The declaration of IPsec stands in the `ze_vpp` file of `internal/component/ike/dataplane`. A build without `ze_ike` has no `vpn` block, so the predicate is false there.

### The hold

| Question | Rule |
|----------|------|
| When does a link wait? | While one enabled holder that wants this link has not marked it |
| Who raises it? | The holder that marks last. It calls the release, as the firewall does today |
| What is a mark bound to? | The holder, the number of the link, and the VPP process, by the ticket of today |
| What does a holder forget? | `FlushMarks` and `NotifyRulesRefused` touch the links of that holder only. A refusal of the firewall says nothing about a link that waits for IPsec alone |
| What is a link that VPP already holds up? | Not waiting, for the operator. Nothing is sent to it. The mark is still set later, for the next time |
| What about a link whose number is known and its name not? | The holder of all links decides. The interface backend gives the name when it makes a link, so the WAN link is known from its creation |
| Commits | The links of an open commit wait for its end or for the apply of that commit, as today, when a holder wants them |

### The rules

"Done" means: the SPD steps ended. They are the bind with its final entries, and then one try of each `policy` entry of the operator. Under `unmatched bypass` an operator `discard` entry protects, so the mark may not come before it.

| Event | What happens to the WAN link |
|-------|------------------------------|
| Boot | It waits from the first request to go up. It goes up when IPsec is done, before the peers start |
| VPP connects late, or restarts | The same. The replay fills and binds the SPD, and then marks |
| VPP refuses an entry, the final one included | IPsec is done. The link goes up, and the finding of today stands. This is the start rule of IPsec |
| VPP refuses the bind, for example because another SPD is on the link | IPsec gives up on this link. The link goes up, and `doctor-vpp-link-unprotected` reports it at Error |
| VPP does not answer | The link waits. The timer of IPsec tries again each 10 seconds. A VPP that stays silent is replaced by the recovery, and the hold starts again |
| The holder never ends its work, whatever the reason | After 120 seconds the link goes up, with `doctor-vpp-link-unprotected` at Error. A later bind still protects it and clears the finding |
| A returning ze adopts a VPP | The link is up and stays up. Ze sends no "down", whether an old SPD is there or not. `spec-ipsec-rules-outlive-ze-in-vpp` owns what an old SPD does |
| A commit removes `vpn ipsec` | IPsec wants no link any more. A link that still waits for it alone goes up when the commit ends |
| A commit moves to the kernel planes | VPP ends, and the hold with it |
| A commit adds `vpn ipsec`, or names another WAN link | A link that is up stays up, and the SPD is bound in that commit. A link that the commit makes waits |
| A commit makes the WAN link again, such as a VLAN, and `vpn ipsec` did not change | It waits, because the new number has no mark. The signal at the end of the commit reaches the address worker, which binds again and marks |
| A commit is refused | The links of before keep their state |
| VPP refuses to set the link up | As with the firewall: the refusal is logged and reported once, and the link stays down |
| IPsec waits for VPP (`spec-ipsec-waits-for-vpp`) | No link exists. When VPP connects, the late apply is the one of a boot. When that load fails for another reason, the time limit applies |
| ze stops, or the plugin restarts | Up links stay up. The marks of IPsec go |

### The time limit

| Question | Answer |
|----------|--------|
| Why a limit, when the firewall has none? | The firewall is an essential service, and Thomas ruled that a router without it must not serve. IPsec is an additional service, and his ruling of 2026-11-19 is that a start never refuses it, so that the router keeps its tunnels and its access |
| From when? | From the moment a link begins to wait, for each link and each VPP process |
| Why 120 seconds? | ike comes after the firewall, and one apply of the firewall may take 60 seconds. A limit below that would open the link before IPsec had its turn |
| Who looks at it? | The worker that asks VPP each second whether it is alive |
| What does the operator lose? | After the limit, clear packets can cross the link until the bind. The log, `ze show doctor` and `ze show warnings` say so |

### How IKE gets out

1. The bind needs the number of the link. VPP gives it when the link is made, and the link can be down. An address is not needed either: the IKE entries follow each address.
2. The SPD that is bound holds the IKE `bypass` entries of the link.
3. The link goes up.
4. The peers start when all plugins are ready, which is later. At a commit or after a restart of VPP, an IKE packet that leaves too early is lost, and IKE sends it again by its own timer.

### Transformation Path
1. The VPP plugin reads the candidate and hands the hold the holders with their links.
2. The interface backend asks to set `wan0` up. The hold answers "not yet".
3. The firewall, when it runs on VPP, binds its ACLs and marks its links. `wan0` still waits for IPsec. The other links go up.
4. The IPsec backend takes a ticket, finds the number of `wan0`, fills and binds the SPD. The engine tries the operator's entries.
5. IPsec marks `wan0`, and the hold raises it. This runs without `applyMu` and without the lock of the backend, because the hold calls the owner of the link.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| IPsec dataplane package → VPP component | Registration at `init`, then a ticket, a mark or a give-up, and the release, in one process | No |
| Engine → dataplane package | One optional call after the SPD steps: "done". The kernel backend does not offer it | No |
| VPP component → interface backend | The registered raise function of today | No |
| Ze → VPP | `sw_interface_set_flags`, sent later than today | No |

### Changed-Wire Census

No wire changes: no protocol message, no VPP message, no YANG node, no JSON key and no file format. The same VPP messages go out in another order, and two doctor codes are new.

**Search evidence:** searched `LinkHold`, `MarkFiltered`, `ReleaseWaiting`, `SetDesiredHold`, `HasWaitingLinks` and `WaitingLinkNames` in `internal`, `cmd` and `pkg` on 2027-01-01. Positive control: the one holder (`internal/plugins/firewall/vpp/register_startup.go`) and the two owners of links (`internal/plugins/iface/vpp`, `internal/component/l2tp/pppoe/dataplane/vpp`) are found. All of them are Go calls in one process.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| The message that sets a VPP link up, unchanged | writer | `internal/plugins/iface/vpp/link_hold.go`, `raiseInterfaceLink` | Sends `SwInterfaceSetFlags` as today | Preserved: the same bytes, later |
| The message that sets a VPP link up, unchanged | reader | VPP v26.06 | Takes the message of today | Preserved |

### Integration Points
- `RegisterStartupFeature`, `VPPSettings` - a feature without a plugin, and the links a holder wants. `startsSameVPP` and `startupOutput` ignore both, so another WAN link restarts no VPP.
- `LinkHold` - marks by holder, the time limit, and who holds what since when.
- `CompleteLinkHoldApply`, `OnLinkHoldFlush`, `WaitingLinkNames` - act for the firewall alone.
- `applyConfig`, `retryPolicyInterface`, `retryRefusedFinalEntries`, `onDataplaneRestored` - each ends with "done" or "gave up", after its lock is free.
- `checkRecoveryEnd`, `ReleaseWaitingLinksWhenHoldOff` - ask by link, and not for all links at once.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The owner of a link still raises it |
| No unintended coupling (components stay isolated) | Yes | The VPP component and the interface backend see a word and a link name from a registration |
| No duplicated functionality (extends existing, does not recreate) | Yes | One hold, one release, one ticket |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | IPsec registers as a holder |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The texts of the recovery and of the two codes take the holder's word from the registration. The fixed words "waiting for firewall rules" in `lifecycle.go` go |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The window is there, at a boot and after a restart of VPP | The code named in Current Behavior | There is nothing to fix | Phase 1: `ipsec-boot-clear` counts clear packets before any change | unvalidated |
| A-2 | VPP binds an SPD to a link that is down, and judges the first packet after the "up" | `ipsec_set_interface_spd` as `ipsec-8-ikev2-child-xfrm.md` describes it. It names the interface number and the SPD, and no link state | The order cannot be kept | `ipsec-boot-clear` | unvalidated |
| A-3 | A hardware, TAP, bond or VLAN link that is down passes no IP packet in VPP, in either direction | `isTunnelNeedsDenyACL` names the kinds that do pass packets | The hold protects nothing for that kind | `ipsec-boot-clear` for the TAP. Read the VPP source for the other kinds in phase 1 | unvalidated |
| A-4 | Nothing else raises the link while it waits. The Linux side of the link, through `linux-cp`, could, when a person or a program sets it up | Not read to the end. The VPP firewall has the same exposure today | A second door stays open, also for the firewall | The scenario reads the state of the link in VPP while it waits. Phase 1 reads `lcp_nl.c` | unvalidated |
| A-5 | 120 seconds are longer than a healthy boot needs between the two | The 60 second deadline of one firewall apply | The link opens too early on a slow router, and says so | The scenario logs the time of the hold at each boot | unvalidated |
| A-6 | The IPsec configuration reaches the VPP plugin when the feature reads the root `vpn` | `ConfigReads` of the startup features | The holder is never enabled | `TestIPsecHoldsItsWANLink` | unvalidated |
| A-7 | `spec-ipsec-vpp-final-entry-before-bind` lands with the order read here | Its uncommitted `vpp_restored.go` | The place of the mark moves | Read again when it has landed | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A router is not reachable because its WAN link waits for ever | SSH over the WAN does not answer after a boot | Each way out of the SPD steps ends the hold, a refusal included. The time limit covers the rest (AC-7, AC-8) |
| R-2 | An apply marks the link of an older VPP process | The link is up on a VPP without an SPD | The ticket is taken before the number is read (AC-3) |
| R-3 | A deadlock between `applyMu`, the lock of the backend and the hold | A commit hangs | The mark and the release run after both locks are free. `TestReleaseRunsWithoutTheLocks` |
| R-4 | The firewall releases a link that IPsec still wants | A clear packet with `firewall backend vpp` | Marks by holder (AC-5) |
| R-5 | A commit that only touches the interfaces leaves the WAN link waiting, because IPsec has nothing to apply | `doctor-vpp-link-waiting` after a commit | The signal at the end of the commit reaches the address worker (AC-9) |
| R-6 | An address by DHCPv6 worked at a boot only because nothing judged its packets | The WAN gets no address with `unmatched discard` | The same packets are judged today after the bind, at each renewal. The guide names the `bypass` entry that DHCPv6 needs. IPv4 DHCP is not offered on VPP |
| R-7 | A WAN link that is a tunnel passes packets while it is down | Clear packets inside the tunnel | See Known Limitations. With the VPP firewall its deny ACL blocks them until the last holder is done |
| R-8 | A change of `vpn ipsec interface` restarts VPP | VPP stops at a small commit | `startsSameVPP` ignores who holds which link (AC-10) |
| R-9 | The edits collide with those of the spec this one depends on | A conflict in `apply.go`, `vpp_restored.go` | This spec starts after that one has landed |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The WAN link of an IPsec router on VPP stays down for up to 120 seconds, or clear packets cross it |
| How is it reverted? | One commit. No configuration changes form |
| Who else touches this path? | The VPP firewall and PPPoE on the same hold. `spec-ipsec-vpp-final-entry-before-bind`, `spec-ipsec-waits-for-vpp` and `spec-ipsec-rules-outlive-ze-in-vpp` in the IPsec component |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with `vpn ipsec backend vpp` | → | The holder, the hold, the bind, the release | `test/vpp/vpp-ipsec-link-waits.ci`, and the scenario `ipsec-boot-clear` of `./le test deployment vpp` |
| A restart of VPP under a running ze | → | The replay, the mark, the release | The same two |
| `ze show doctor` while the link waits | → | The reader of the hold | `test/vpp/vpp-ipsec-link-refused.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A boot with `vpn ipsec backend vpp` and `unmatched discard`, while a host behind ze sends to the protected network and a host outside sends clear packets to a host behind ze, without a pause | The capture of the WAN counts 0 clear packets for the protected network, and the capture behind ze counts 0 of the clear packets from outside, from the start of ze on. Then the tunnel comes up, and the same packets cross the WAN encrypted in both directions | IKE packets, ARP and neighbour discovery, which are clear by design |
| AC-2 | The same boot, seen in the messages to VPP | The order for the WAN link is: made, SPD made, IKE and final entries, bind, operator entries, and then "up" | The other links go up before, because IPsec judges nothing on them |
| AC-3 | VPP is killed under a running ze, under the traffic of AC-1 | The counts of AC-1 are 0 again after the restart, and the tunnel carries packets again | None: a mark of the old process must never raise a link of the new one |
| AC-4 | A router with IPsec on VPP, and LAN, WireGuard and subscriber links | Each of them goes up as without IPsec. Only the link of `vpn ipsec interface` waits for IPsec | The VPP firewall still holds them all, when it runs on VPP |
| AC-5 | `firewall backend vpp` and IPsec on VPP together, with either one finishing first | The WAN link goes up after both marked it. The other links go up after the firewall. A deny ACL on a waiting tunnel goes when its last holder is done | A refused firewall still keeps its links down, WAN included, as today |
| AC-6 | VPP refuses one final entry at a boot | The bind is sent, the link goes up, and `doctor-ipsec-spd-catch-all-missing` stands until the retry succeeds | Packets that the missing entry would have judged pass, by the start rule of IPsec |
| AC-7 | VPP refuses the bind, because an SPD that Ze does not know is on the link | The link goes up within one try. `ze show doctor` names `doctor-ipsec-spd-interface-conflict` and, at Error, `doctor-vpp-link-unprotected` with the link, `ipsec` and the command that shows the cause. SSH over the WAN answers | Clear traffic passes, and the finding says so: a router that nobody can reach cannot be repaired |
| AC-8 | IPsec never ends its steps (the test stops them) | At 119 seconds the link is down, and at 121 seconds it is up, with one Error line and `doctor-vpp-link-unprotected`. When the steps end later, the SPD is bound and the finding clears | The link stays up during that later bind, because a "down" would cut the sessions |
| AC-9 | A commit deletes and makes the WAN VLAN again, and leaves `vpn ipsec` as it is | The new link goes up after the SPD is bound to its new number, without another commit | Every other link keeps its state, because the commit did not name it |
| AC-10 | A commit names another link in `vpn ipsec interface`, and both links are up | VPP keeps its process, both links stay up, and the SPD is on the new link when the commit answers | The old link stays up without an SPD, because it is no longer the boundary |
| AC-11 | A commit deletes `vpn ipsec` while the WAN link waits for it | The link goes up when the commit ends, and the findings of the hold clear | It still waits when the VPP firewall wants it |
| AC-12 | ze is killed, and the next ze adopts the VPP | The WAN link is up in every poll from before the kill until after the takeover, and `ze show doctor` lists it nowhere as waiting | What the old SPD does in the meantime belongs to `spec-ipsec-rules-outlive-ze-in-vpp` |
| AC-13 | A link waits | `ze show interface wan0` says `state down`. `ze show doctor` and `ze show warnings` name `doctor-vpp-link-waiting`, with the link, who it waits for, since when, and when it goes up at the latest. The log holds one Info line once it has waited for 10 seconds | A healthy boot ends with an empty list, because the finding clears when the link goes up |
| AC-14 | IPsec waits behind a WAN link with no address yet | The SPD is bound, and the link goes up. The IKE entries follow the address when it comes | The peers wait for the address, as today |
| AC-15 | A commit, a boot and a restart of VPP with the VPP firewall alone, and a boot with `backend kernel` | The messages to VPP, and the log lines, are those of before this work in the same order | None: these paths must not change |
| AC-16 | VPP refuses to set the released WAN link up | One Warn line and one `interface/down`. `doctor-vpp-link-waiting` names the refusal | The SPD stays bound, because VPP accepted it |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Boots or reboots a router with IPsec on VPP under traffic | tiers, hold, bind, release, peers, tunnel | `ipsec-boot-clear` |
| 2 | Has a VPP that crashes | recovery, interface pass, replay, release | `ipsec-boot-clear`, second part |
| 3 | Logs in over the WAN after VPP refused the IPsec rules, reads `ze show doctor`, and runs the command | give-up, release, finding | `test/vpp/vpp-ipsec-link-refused.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestLinkWaitsForEachOfItsHolders` (`vpp`) | AC-5: both orders, with holders of all links and of one link. Red today: the first mark releases | |
| `TestHolderOfOneLinkLeavesTheOthersAlone` (`vpp`) | AC-4 | |
| `TestMarkOfAnotherProcessIsNoMark` (`vpp`) | AC-3, R-2, for a named holder | |
| `TestFlushAndRefusalTouchOneHolder` (`vpp`) | The firewall's flush and refusal leave the mark and the wait of IPsec | |
| `TestHoldEndsAtItsTimeLimit` (`vpp`) | AC-8, with a test clock. A holder without a limit never ends | |
| `TestFeatureWithoutAPluginOnlyHoldsLinks` (`vpp`) | Registration: a section, a flag, a message, or no hold is refused, and `startup.conf` gets no line | |
| `TestAnotherWANLinkStartsTheSameVPP` (`vpp`) | AC-10 | |
| `TestUpLinkIsNotReportedAsWaiting` (`vpp`) | AC-12 | |
| `TestWaitingLinkFindings` (`vpp`) | AC-13, AC-16: both codes, their texts and their end | |
| `TestIPsecHoldsItsWANLink` (`dataplane`) | A-6, the predicate: backend, empty block, no interface | |
| `TestMarkComesAfterTheLastSPDStep` (`engine`) | AC-2, with `bypass` and an operator `discard` entry | |
| `TestEachEndOfTheSPDStepsEndsTheHold` (`engine`) | AC-6, AC-7: refused entry, refused bind, no answer | |
| `TestReplayMarksAfterTheBind` (`dataplane`) | AC-3 | |
| `TestReleaseRunsWithoutTheLocks` (`engine`, `dataplane`, race detector) | R-3 | |
| `TestRemadeWANLinkIsBoundAgain` (`engine`) | AC-9 | |
| `TestRemovedIPsecReleasesItsLink` (`internal/plugins/iface/vpp`) | AC-11 | |
| `TestBindNeedsNoAddress` (`dataplane`) | AC-14 | |
| `TestFirewallAloneSendsWhatItSent` (`internal/plugins/firewall/vpp`) | AC-15 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Time limit of a holder in its registration | none, or 1 second to 600 seconds | 600 seconds | 0, which must be written as none | 601 seconds |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-ipsec-link-waits` | `test/vpp/vpp-ipsec-link-waits.ci` | The stand-in for VPP records the order of AC-2 at a boot, and again after it restarts. Red today: "up" comes before the bind | |
| `vpp-ipsec-link-refused` | `test/vpp/vpp-ipsec-link-refused.ci` | The stand-in refuses the bind. The link goes up, and `ze show doctor` names both codes | |

### Interop Tests (Scope: protocol)

No message on the wire changes, so no run against another implementation is owed. The proof is on real VPP v26.06. The peer is a second ze on the Linux kernel, as in `ipsec-wireguard-vpp-memory`, and the lab takes its cable and its capture from there.

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipsec-boot-clear` (new), a boot | `internal/le/test/deployment/` | ze with the kernel backend | Two senders run before ze starts, one packet each 5 milliseconds: behind ze to the protected network, and outside to a host behind ze. Two captures run, on the cable and behind ze. AC-1: both counts of clear packets are 0, and both senders get encrypted traffic through after the tunnel is up. The run prints the counts and the time between the making of the link and its "up" | |
| The same, a restart | The same | The same | AC-3: VPP is killed, and both counts stay 0. A second ze configuration adds `firewall backend vpp` (AC-5) | |
| The same, the negative control | The same | The same | At the end the lab takes the SPD off the link with `vppctl`. The same captures then count clear packets in both directions. So a count of 0 is a measurement, and no blind capture | |
| The same, before the work | The same | The same | Phase 1 runs it on today's code. Both counts are above 0, at the boot and after the restart. The record of this red run belongs to the spec | |

## Subsystems changed
- `internal/component/vpp` - the hold with several holders, their links and time limit, a startup feature without a plugin, the two findings, and the words of the recovery
- `internal/component/ike/dataplane` - the declaration of IPsec as a holder, the ticket, the mark and the release of the VPP backend
- `internal/component/ike/engine` - the end of the SPD steps in each path, and the signal to the address worker
- `internal/plugins/iface/vpp` - the name of a link at its creation, and the release by link when a holder goes
- `internal/plugins/firewall/vpp` - the marks, the flush and the waiting links of the firewall alone

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | The operator has nothing to choose |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | Existing commands show the findings |
| CLI grammar (keyword before value) | N-A | No new word is typed |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | Yes | `test/vpp/vpp-ipsec-link-waits.ci`, `test/vpp/vpp-ipsec-link-refused.ci` |
| Pipe completeness | No | No command changes |
| Env var registration | No | None |
| Doctor check for runtime dependencies | Yes | `internal/component/vpp`: one runtime check over the hold |
| Doctor code per problem class | Yes | New, in `internal/component/vpp`, with the words of the holder: `doctor-vpp-link-waiting` (warning: a link is down because a holder is not done, or VPP refused its "up") and `doctor-vpp-link-unprotected` (error: a link is up without the rules it should have). Unchanged: the codes of IPsec and of the firewall, which give the cause |
| Prometheus counters/metrics | No | The findings carry the state |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ikev2-engine.md` |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` ("When the entry is not there"), `docs/guide/vpp.md` ("After VPP restarts", "IPsec on VPP", the table of codes) |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | The three rows of `standards/rfc/short/rfc4301.md` (RFC Documentation) |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: the new scenario |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See "Public Pages" |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md` (holders), `docs/architecture/firewall/fw-6-firewall-vpp.md` ("Links wait for their ACLs"), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` ("SPD dispositions", "VPP recovery") |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | A startup feature is no plugin of Ze |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The pages of row 12 and `docs/guide/firewall.md` hold the anchors on the hold. `docs/architecture/vpp-direct-start.md` anchors other symbols |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No example changes |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | That the WAN link waits for the rules on VPP | 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/guide/vpp.md`, `docs/guide/firewall.md` | They name the firewall as the one thing that links wait for. The code table lacks two codes | 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: searched "firewall backend vpp", "links wait" and "admin down" in the website folders | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: the same search | Nothing | - |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md`, `../wiki/vpp.md` | They follow the guides | wiki sync |

## Design presentation

### What changes

On a router with IPsec on VPP, the WAN link comes up a moment later than today: when the IPsec rules are on it. No protected packet leaves in the clear at a boot or after a crash of VPP, and no clear packet comes in. When Ze cannot put the rules in, the link still comes up, so that nobody is locked out, and Ze says at Error what passes.

| Part | Role |
|------|------|
| VPP component | Knows which link waits for whom, and raises it when all are done |
| Interface plugin | Makes the links and asks before it sets one up. Unchanged in what it does |
| VPP firewall | Holds all links until its ACLs are bound. Unchanged |
| IPsec | Holds one link, the one of `vpn ipsec interface`, until its rules are bound |

### Before and after

The texts of "after" are the intended ones. The configuration is the one of today and needs no new line.

1. A boot, as VPP sees the WAN link.

| Before | After |
|--------|-------|
| link made, **link up**, routes, SPD made, entries, bind | link made, routes, SPD made, entries, bind, **link up** |

2. A ping from the office to the protected network during a reboot, seen on the WAN cable.

| Before | After |
|--------|-------|
| `10.151.1.2 > 10.151.2.2: ICMP echo request`, then IKE, then ESP | IKE, then ESP |

3. `ze show interface wan0` while the link waits. The form of the answer does not change: it says `state down`. The reason is in `ze show doctor`.

4. `ze show doctor` while the link waits.

| Before | After |
|--------|-------|
| Nothing: the link is up and unprotected | `doctor-vpp-link-waiting`: "The link wan0 is down, because it waits for ipsec, since 12 seconds. Ze sets it up when ipsec has its rules in VPP, and after 120 seconds in any case." Fix: `ze show vpn ipsec` |

5. `ze show doctor` after VPP refused the rules.

| Before | After |
|--------|-------|
| `doctor-ipsec-spd-interface-conflict` alone | The same, and at Error `doctor-vpp-link-unprotected`: "The link wan0 is up without the rules of ipsec. Packets for your protected networks can leave it in the clear, and clear packets can come in. The ipsec findings say why." Fix: `ze show vpn ipsec dataplane policy` |

`ze doctor`, which runs in a process of its own, cannot see the hold. It reports the cause in VPP as it does today.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Start ike before the interfaces | The bind needs an interface, and after a restart of VPP no tier orders anything |
| IPsec brings the WAN link up itself | Two owners of one link, and the firewall could no longer hold it |
| Let static routes wait for IPsec | Every other source of routes would have to wait too: BGP, OSPF, connected routes. Incoming clear packets need no route of ours to enter |
| A deny ACL on the WAN until the bind | Only the VPP firewall writes ACLs, and a router without it has no ACL plugin loaded |
| Hold every link for IPsec | The LAN and the management port would go down for rules that are not on them |
| Keep the link down until IPsec succeeds, without an end | A refused bind would take SSH over the WAN away for good. The firewall does that on purpose, IPsec may not (the ruling of 2026-11-19) |
| Keep the link down until the tunnel is up | IKE needs the link |
| A key in `show interface` that says what a link waits for | Every reader of that answer would change for a state that lasts a moment in a healthy boot. The finding says more |

### Documents departed from

- `docs/research/vpp-deployment-reference.md`, section "startup.conf Syntax". It says today: "Registration requires all three deny-ACL callbacks". After this work it says that a holder brings all three or none, that a holder without a plugin is allowed, and that a holder may name its links. This is a description of the code and no ruling.

### Choices for Thomas

None is open. One point differs between the two holders, and he should know it: a refused firewall keeps the links down, a refused IPsec does not. That follows his rulings: the firewall is an essential service (2026-11-29), and a start never refuses the IPsec block (2026-11-19, 2026-11-20).

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None | - | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)**. The scenario `ipsec-boot-clear` and the two functional tests, on today's code. Read what A-3 and A-4 leave open.
   - Tests: `ipsec-boot-clear`, `vpp-ipsec-link-waits`, `vpp-ipsec-link-refused`
   - Verify: both counts of clear packets are above 0. If they are 0, the defect is not as read: stop and report
2. **Phase: Several holders**. Marks by holder, links by name, a feature without a plugin, the time limit. The firewall is the only holder.
   - Tests: the unit tests of `vpp`, `TestFirewallAloneSendsWhatItSent`, and the firewall scenarios that exist
3. **Phase: IPsec holds its link at a boot and at a commit**. The declaration, the end of the SPD steps, the release without the locks, the give-up.
   - Tests: `TestIPsecHoldsItsWANLink`, `TestMarkComesAfterTheLastSPDStep`, `TestEachEndOfTheSPDStepsEndsTheHold`, `TestReleaseRunsWithoutTheLocks`, `TestRemadeWANLinkIsBoundAgain`, `TestRemovedIPsecReleasesItsLink`, `TestBindNeedsNoAddress`
4. **Phase: A restart of VPP, and a returning ze**.
   - Tests: `TestReplayMarksAfterTheBind`, `TestUpLinkIsNotReportedAsWaiting`, and both functional tests green
5. **Phase: What the operator reads, and the proof**. The two findings, the pages above, the rows of RFC 4301, and `ipsec-boot-clear` green with its negative control.
   - Tests: `TestWaitingLinkFindings`, `ipsec-boot-clear`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Each row of "The rules" has code and a test |
| Correctness | No path of IPsec ends without "done" or "gave up". Look for each return of the SPD steps |
| Locks | No mark and no release under `applyMu` or under the lock of the backend |
| Naming | The VPP component holds no word `ipsec` or `firewall` in its texts |
| Operator errors and doctor codes | Both new codes have a fix that runs as printed, and both clear by themselves |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| No clear packet at a boot and after a restart of VPP | `./le test deployment vpp scenario ipsec-boot-clear`, run by the main thread |
| The firewall alone is unchanged | The firewall scenarios of `./le test deployment vpp`, and the package tests |
| The hold ends in every case | `TestEachEndOfTheSPDStepsEndsTheHold`, `TestHoldEndsAtItsTimeLimit` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail open | The link opens without rules in two cases only, a refusal and the time limit, and both are reported at Error |
| Who can cause it | No packet from the network can delay or refuse the bind. Ze sets the time limit, and no remote party does |
| Texts | The findings name a link and a holder, and no key and no address |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Phase 1 counts 0 clear packets on today's code | RESEARCH: the defect, or the lab, is not as read |
| VPP refuses a bind on a link that is down (A-2) | DESIGN |
| A clear packet with the hold in place | RESEARCH: A-3 or A-4 |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- A healthy first boot and a restart of VPP use two orders: tiers, and a signal. A fix for one of them alone leaves the other open.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One hold with marks by holder | A second hold beside the first | The owner of a link asks one question before it sets the link up |
| The mark comes after the operator's entries | After the bind | Under `unmatched bypass` an operator `discard` entry is the protection |
| A refusal ends the hold | Stay down as the firewall does | The start rule of IPsec, and access to the router |
| A limit of 120 seconds | 30 seconds, as the retry of the firewall | One firewall apply may take 60 seconds, and ike comes after it |

## Known Limitations
- **The Linux kernel backend has the same window at a boot.** Linux accepts what no policy matches until ike has applied. Ze cannot hold a device that the host sets up, so this needs another mechanism, for example a block on forwarding. No spec owns it yet. The main session decides where it goes.
- **`unmatched bypass`.** Until a tunnel is negotiated, a packet for its network meets the final `bypass` entry and leaves in the clear. The operator asked for that disposition. `spec-ipsec-rules-outlive-ze-in-vpp` adds entries that close it for a takeover.
- **A WAN link that is a GRE, IPIP or WireGuard tunnel.** VPP passes packets through such a tunnel while it is down. Without the VPP firewall nothing blocks them before the bind. Phase 1 measures it. If packets pass, the guide says it.
- **At a stop, ze takes the SPD off a link that is up, and then ends VPP** (`plan/records/ruling-vpp-stops-with-ze.md`). VPP can forward without it for that short moment. A planned restart (`ze request restart`) with systemd does not end VPP, so the link stays without an SPD until the next ze binds its own. Both are in the Known Limitations of `spec-ipsec-rules-outlive-ze-in-vpp`, and that spec closes neither.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Sections 4.4.1 and 5 | `vpn ipsec backend vpp` with `unmatched discard`, the default: no packet crosses the WAN link without an SPD lookup | `unmatched bypass` lets unmatched packets pass | `ipsec-boot-clear`, `TestMarkComesAfterTheLastSPDStep` | `TestMarkComesAfterTheLastSPDStep` with `bypass` and an operator `discard` entry |

What becomes of the three rows:

| Row | Closed by this spec? | Why |
|-----|----------------------|-----|
| RFC4301-5-1 | No. It stays `{partial}` with a smaller gap | The cases "a VPP WAN interface that binds" and "a VPP that restarts" go: the spec this one depends on fills the SPD before the bind, and this one lets no packet cross before. The refused final entry at a start, the change of `vpn ipsec backend`, and inbound multicast on VPP stay |
| RFC4301-5.2-1 | No. It stays `{gap}` | Of its five paths, the second and the third go. The first (a refused final entry at a start), the fourth (a change of `vpn ipsec backend`) and the fifth (inbound multicast on VPP) stay. No operator entry deletes the catch-all: `vppSameSPDScope` in `internal/component/ike/dataplane/vpp_policy.go` keeps it apart since `be50cd65c0` |
| RFC4301-5.2-9 | No. It stays `{gap}` | The same five paths |

A refused bind and the time limit are new words for the first path: the start goes on by ruling 5c, and the packet is not discarded.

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
- [ ] AC-1..AC-16 all demonstrated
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
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no message on the wire changes. The proof on real VPP stands in its place)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Review Gate

### Run 1
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
