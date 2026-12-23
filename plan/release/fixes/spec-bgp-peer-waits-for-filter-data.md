# Spec: bgp-peer-waits-for-filter-data

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | IRR import filtering ships in the first release. A session that starts before its list is stored has its first routes rejected, and gets them back only if the peer negotiated Route Refresh. |
| RFC gaps | - |
| Depends | - |
| Phase | 6/6 |
| Handoff | - |
| Updated | 2026-12-23 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Problem.** Ze establishes a BGP session whose IRR list is not stored yet. The
filter rejects and holds every prefix the peer announces, then asks for them
again by ROUTE-REFRESH once the list arrives. A peer without Route Refresh never
gets them back. Thomas ruled that such a session must not start
(`plan/records/ruling-bgp-irr-list-before-session.md`).

**Goal 1: a peer waits for its list.** A peer filtered by IRR establishes only
once its list is stored.

- Configured peer, no stored list: Ze does not dial. If the peer connects first,
  Ze reads its OPEN and sends none of its own until the list is stored.
- Listen range, where the AS number comes from the peer's OPEN: Ze reads the
  OPEN, has the list of that AS number fetched, and replies once it is stored.
- List already stored, after a reboot for example: the peer starts at once,
  whatever the age of the list.
- Long wait: Ze waits half the hold time of the peer's OPEN, at most 30 seconds,
  then closes the TCP connection with no NOTIFICATION. The fetch carries on, so
  the peer's next attempt finds the list.
- Nothing stored, and the IRR server is down or answers nothing: the peer stays
  down, `show bgp peer` says why, and `session irr enabled false` starts it
  unfiltered.
- A running session stays up when the filter is added or its list changes.

**Goal 2: a failed refresh costs nothing but a warning.** Lists refresh at the
interval `system irr refresh-interval` sets. A refresh that fails keeps the
stored list, and shows as a warning in `ze doctor` and in the Prometheus
metrics. Most of this exists. Two gaps, found in the source on 2026-12-22:

- The IRR server answers nothing for an AS-SET whose list is stored: the list
  stays and `show irr` says `stale`, but the `irr` plugin raises no doctor
  finding. Only `firewall-irr` reports a stale list, so a router that uses the
  list for BGP alone gets no warning.
- PeeringDB does not answer: `ze doctor` warns, but no metric counts it.
  `ze_irr_refresh_outcomes_total` counts only a PeeringDB question that panics.

**The engine knows nothing about IRR.** A filter plugin declares that its peers
wait for it. The engine asks it before it starts each one. No answer from the
plugin means the peer waits.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/bgp/filter-irr.md` - the filter, its lists, its members
  → Decision: no session starts without its list; a failed refresh only warns (both rows of 2026-12-22)
  → Constraint: every writer of the configuration, members or lists holds the plugin's one lock and publishes a snapshot before releasing it. The readiness answer is taken from that state, never from the store
- [ ] `docs/architecture/irr-owner.md` - who fetches, and when
  → Constraint: a set with nothing stored is due at once. An empty answer waits a full interval, no answer waits one minute
  → Constraint: a consumer names what it needs in its interest key and learns of a stored list by the stored-dataset notice. The filter never fetches
- [ ] `docs/architecture/behavior/fsm.md` - DelayOpen
  → Decision: the wait uses the DelayOpen states. No FSM state is added
  → Constraint: `openMu` serializes OPEN receipt, timer expiry and collision retirement. The wait never blocks while holding it
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - the run loop, state reasons, dynamic members
  → Constraint: a member that never reached Established starts no idle time; its place under `max-peers` ends with the idle timer its creation started
- [ ] `docs/architecture/api/process-protocol.md` - Stage 1, callbacks, events
  → Constraint: every operation names the message it carries, and an emitted event is declared in `Sends` with a registered payload type
- [ ] `docs/architecture/core-design.md` - Policy Filter Chain, reactor locks
  → Constraint: no plugin question and no session write happens under `r.mu`; a notice reads the published peer list

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4271.md` - Section 8.2.2, read in `standards/rfc/full/rfc4271.txt`
  → Constraint: Event 20 in Connect or Active sends OPEN and KEEPALIVE and goes to OpenConfirm. Event 8 there drops TCP, increments ConnectRetryCounter and goes to Idle, with no NOTIFICATION in its action list
  → Constraint: Section 6.2 says an OPEN error MUST be answered by a NOTIFICATION. Section 8.2.2 makes it optional in Connect and Active, when SendNOTIFICATIONwithoutOPEN is TRUE. Ze behaves as if it were TRUE, today and here, so every OPEN check runs before the wait
- [ ] `standards/rfc/short/rfc4486.md` - Section 4
  → Constraint: "Connection Rejected" makes the receiver damp its retries, so the close after a long wait does not send it

**Key insights:**
- The peer's OPEN is checked, then kept unanswered. The FSM stays in Connect or Active until Ze answers
- One question, one notice, and one slow repeat of the question cover a lost notice, a restarted plugin and a silent plugin. The same question is asked once more just before Established, which covers a commit or a lost list while the session comes up
- Ze holds a received OPEN only when the AS number is unknown or the peer connected first

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/irr/owner.go` - `refreshSet` keeps the stored list when the server does not answer, retries in one minute, raises `doctor-irr-refresh-overdue` and counts `error`. On an empty answer it keeps the list, counts `empty`, and clears the finding
- [ ] `internal/plugins/irr/metrics.go` - `ze_irr_refresh_outcomes_total`, `ze_irr_data_age_seconds`
- [ ] `internal/plugins/irr/doctor.go` - the four codes of the owner; none covers a stale list
- [ ] `internal/component/bgp/server/validate.go` - `validate-open`: a plugin accepts or refuses a received OPEN within 5 seconds. It cannot answer "wait"
- [ ] `internal/component/bgp/reactor/session_connection.go` - `connectionEstablished` is the one gate every connection passes before Ze sends its OPEN. With DelayOpen set, it prepares the OPEN and sends nothing
- [ ] `internal/component/bgp/reactor/session_delay_open.go` - `delayOpenExpired` sends the held OPEN; `closeHeldForCollision` retires a held connection with no NOTIFICATION
- [ ] `internal/component/bgp/reactor/session_handlers.go` - `validateOpenLocked` checks version, hold time, AS number, identifier, plugin policy and capabilities, and returns an admission without advancing the FSM
- [ ] `internal/component/bgp/reactor/session_open_admission.go` - `openAdmission.advance` answers the OPEN. All four OPEN paths end in it
- [ ] `internal/component/bgp/reactor/peer_run.go` - `Peer.run` parks an administratively down peer (`holdAdminDown`) before it dials
- [ ] `internal/component/bgp/reactor/incoming_candidate.go` - a second connection gets its own session, whose OPEN also ends in `advance`
- [ ] `internal/component/bgp/reactor/reactor_filter_events.go` - a filter plugin's notice reaches the peers without `r.mu`
- [ ] `internal/component/bgp/plugins/filter_irr/members.go` - a listen-range member is recorded at its first UPDATE, at most 4096 of them, and dropped once no established session shows it
- [ ] `internal/component/bgp/plugins/filter_irr/state.go` - lists are published as one snapshot; `interest` names what the `irr` plugin must fetch

**Behavior to preserve:**
- A stored list survives a restart and is enforced at once, with no query sent
- A refresh that fails never removes or replaces a stored list
- A running session gets newly admitted prefixes by ROUTE-REFRESH when its list changes
- A peer whose chains name no waiting filter starts exactly as today, with no question asked
- `timer delay-open` keeps its meaning. On a peer that waits, Ze sends its OPEN no sooner than that delay unless the peer's OPEN arrives first, and the wait can only add to it

**Behavior to change:**
- A session establishes only once the list it needs is stored
- Both gaps of goal 2

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| DelayOpen | `docs/architecture/behavior/fsm.md`, "DelayOpen Timer" | Holds a connected socket with no OPEN sent, and answers the peer's OPEN | extends: the wait holds the OPEN the same way, with no new FSM state |
| OPEN admission | `internal/component/bgp/reactor/session_open_admission.go`, `openAdmission` | Separates checking the peer's OPEN from answering it | extends: the wait sits between the two, once, for all four OPEN paths |
| Filter declaration | `pkg/plugin/rpc/types.go`, `FilterDecl` | A plugin declares its filters at Stage 1 | extends: one more field says that peers running the filter wait for it |
| Filter definition notice | `internal/component/bgp/reactor/reactor_filter_events.go`, `onFilterDefinitionChanged` | A plugin tells the reactor that a filter's definition changed | extends the pattern with a second notice. The existing one is not reused: it moves export watermarks and re-advertises routes |
| `validate-open` | `internal/component/bgp/server/validate.go` | A plugin accepts or refuses a received OPEN | does not apply: it cannot say "wait", it needs an OPEN, and it accepts when a plugin with no per-peer policy does not answer, where this must wait |
| Administrative hold | `internal/component/bgp/reactor/peer_run.go`, `holdAdminDown` | Parks a peer before it dials | extends: a configured peer waits at the same place |
| State reason | `internal/component/bgp/reactor/peer_reason.go`, `stateReasonLocked` | Says why a peer is down | extends: one more reason, with the plugin's text as detail |
| Reject, hold and re-admit | `docs/architecture/bgp/filter-irr.md`, "The decisions" | Recovers routes refused before a list arrived | extends: it stays for a list that changes under a running session, and stops being the way first routes arrive |
| Listen-range members | `internal/component/bgp/plugins/filter_irr/members.go` | Follows the AS number of each member, at most 4096 | extends: a member is recorded when the engine asks about it, not at its first UPDATE |
| Interest key and stored-dataset notice | `docs/architecture/irr-owner.md`, "Stored keys and notices" | The filter names the lists it needs, the `irr` plugin fetches them and tells it | extends: the AS number of a waiting OPEN enters the interest key |
| Refresh findings and metrics | `docs/architecture/irr-owner.md`, "Doctor" | Reports a server that did not answer | extends: covers the two gaps of goal 2 |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| docs/architecture/bgp/filter-irr.md | Design decisions | filter_irr | "A peer filtered by IRR does not start until its list is downloaded." | agrees | Goal 1 implements it |
| docs/architecture/bgp/filter-irr.md | Design decisions | filter_irr | "Lists refresh at the configured interval." | agrees | Goal 2 implements it: the list stays, and both missing warnings are added |
| docs/architecture/behavior/peer-lifecycle.md | Facts | reactor | "When the other side closes TCP before it answers FRR's OPEN, FRR moves from OpenSent to Active and dials again when its connect timer expires, with no jitter. With `neighbor <x> timers connect 1` that is 1 second after each close. Without the command the timer is 30 seconds in the traditional profile, and each expiry doubles the next one up to 120 seconds, until the session establishes. A hold timer expiry in OpenSent moves FRR to Idle instead" | agrees | Ze closes before the peer's hold timer can expire, so FRR dials again by itself. Its first retry comes after 30 seconds by default, and no later than 120 |
| docs/architecture/behavior/peer-lifecycle.md | Facts | reactor | "When the other side closes TCP before it answers BIRD's OPEN, BIRD dials again after its connect delay time, 5 seconds by default, less a random part of up to a quarter of it, and does not apply the longer delay it keeps for protocol errors. With `connect delay time 1` that is 0.75 to 1 second after each close, and it does not grow" | agrees | The close sends no NOTIFICATION, so BIRD sees no protocol error |
| docs/architecture/behavior/fsm.md | DelayOpen Timer | reactor | "retain the socket in Connect or Active, and write no OPEN" | agrees | The wait keeps the socket the same way, with the same timer running |
| docs/architecture/behavior/fsm.md | DelayOpen Timer | reactor | "send OPEN, start the OPEN-wait HoldTimer, enter OpenSent" | agrees | Event 12 keeps this meaning. The wait has a timer of its own, which always ends before the DelayOpen timer of a held connection can expire |
| docs/architecture/behavior/fsm.md | DelayOpen Timer | reactor | "validate and negotiate against the prepared local" | agrees | Event 20 takes the same actions in the same order. Ze delivers it when the list is stored, as Thomas's decision of 2026-12-22 requires. The page gains that sentence |
| standards/rfc/short/rfc4271.md | Compliance Checklist | reactor | "[RFC4271-8.2.2-15] [MUST] In response to any other events (Events 8, 10-11, 13, 19, 23, 25-28), the local system: - if the ConnectRetryTimer is running, stops and resets the ConnectRetryTimer (sets to zero), - if the DelayOpenTimer is running, stops and resets the DelayOpenTimer (sets to zero), - releases all BGP resources, - drops the TCP connection, - increments the ConnectRetryCounter by 1 (§8.2.2)" | agrees | The end of a long wait in Connect is Event 8, with these actions |
| standards/rfc/short/rfc4271.md | Compliance Checklist | reactor | "[RFC4271-8.2.2-21] [MUST] In response to any other event (Events 8, 10-11, 13, 19, 23, 25-28), the local system: - sets the ConnectRetryTimer to zero, - releases all BGP resources, - drops the TCP connection, - increments the ConnectRetryCounter by one (§8.2.2)" | agrees | The end of a long wait in Active is Event 8, with these actions |
| standards/rfc/short/rfc4271.md | Compliance Checklist | reactor | "[RFC4271-8.2.2-40] [MUST] In response to the AutomaticStop event initiated by the system (Event 8), the local system: - sends the NOTIFICATION message with a Cease, - sets the ConnectRetryTimer to zero, - releases all BGP resources, - drops the TCP connection, - increments the ConnectRetryCounter by 1 (§8.2.2)" | agrees | When the last question in OpenConfirm gets no `ready`, Ze itself ends the session, which is Event 8, with these actions |
| standards/rfc/full/rfc4271.txt | 8.2.2 | reactor | "If the local system receives a KEEPALIVE message (KeepAliveMsg" | agrees | Event 26 in OpenConfirm restarts the HoldTimer and changes the state to Established. Ze restarts the timer when the KEEPALIVE arrives and delivers the event when the filters answer `ready`, as Thomas's decision of 2026-12-22 requires. A strict BFD hold-down already holds the same KEEPALIVE the same way |
| standards/rfc/short/rfc4271.md | Compliance Checklist | reactor | "[RFC4271-6.2-3] [MUST] All errors detected while processing the OPEN message MUST be indicated by sending the NOTIFICATION message with the Error Code OPEN Message Error. (§6.2)" | agrees | A bad OPEN is refused before the wait starts |
| docs/architecture/plugin/plugin-system.md | Design decisions | pkg/plugin | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | The new field is part of the declaration a query answers |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "we should use/store the hash of the yang we pre-compiled" | agrees | The two YANG edits go through the generator; the cache check is untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated file is added to git |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "The interactive CLI and config editor follow shell key conventions" | agrees | No key handling changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "The settings a client gives feature X" | agrees | No configuration leaf is added |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BFD configuration is untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | BFD configuration is untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No edit session changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "The adoption offer is by identity (account and origin)." | agrees | No edit session changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Adopting requires the `config set` permission" | agrees | No edit session changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No edit session changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "The config editor's session verbs are verb first" | agrees | No command is added |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source list changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No service source list changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "is Ze's one named list of addresses and prefixes" | agrees | An IRR list is fetched data, and no address leaf is added |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No group or rule changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "may stand alone in any address list and means nobody" | agrees | No group or rule changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "A deny, drop or reject rule whose own address list is the literal" | agrees | No group or rule changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | No group or rule changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Every named definition a config references by" | agrees | No named definition is added |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "An address group names each source of its members by the form of its entries" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "A list may name a defined empty group alongside other members." | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Keep `address-group` with `cidr`" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "is refused even beside usable literals or groups" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "The longest matching prefix wins across service" | agrees | No service source list changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Equal-length matches on both service lists deny access." | agrees | No service source list changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "A management access change that would lock out the committing session" | agrees | No management access changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "root against data-plane pruning at startup" | agrees | No pruning changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "An address group has at most one membership source among" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "accepts HTTP and HTTPS without a scheme warning" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "modifier for the complement of membership" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Refuse inversion on an empty placeholder or explicit" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "address groups at commit, while keeping" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "so BGP prefix-lists and service ACLs never encounter pairs" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "The two 2026-12-18 rows above are superseded where they add" | agrees | No group changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "When the same YANG structure or type is needed in two places" | agrees | The declaration field exists once, in the plugin protocol model |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "for the fixed MSS in firewall and policy routing rules" | agrees | No such leaf changes |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Every service that contacts a configured server states the source address of its packets" | agrees | This work adds no server and no server setting, and changes neither how the `irr` plugin reaches the IRR server nor what its configuration accepts |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "is set on each server, not once for the service" | agrees | No server setting changes |
| docs/architecture/update-building.md | Design decisions | reactor | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No UPDATE building changes |
| docs/architecture/update-building.md | Design decisions | reactor | "A condition-flip rebuild of a direct row" | agrees | No UPDATE building changes |
| docs/architecture/bgp/structural-forwarding.md | Design decisions | reactor | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | A waiting peer has no routes to refuse, and the record is untouched |
| docs/architecture/core-design.md | Design decisions | reactor | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Nothing here programs a data plane |
| docs/architecture/core-design.md | Design decisions | reactor | "by one verdict that is the same at each" | agrees | No configuration verdict changes |
| docs/architecture/core-design.md | Design decisions | reactor | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall is untouched |
| docs/architecture/core-design.md | Design decisions | reactor | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| docs/architecture/core-design.md | Design decisions | reactor | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No next-hop handling changes |
| docs/architecture/core-design.md | Design decisions | reactor | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No next-hop handling changes |
| docs/architecture/core-design.md | Design decisions | reactor | "are BGP engine steps compiled into" | agrees | No built-in chain step is added |
| docs/architecture/core-design.md | Design decisions | reactor | "Within an export chain, explicit next-hop sets" | agrees | No next-hop handling changes |
| docs/architecture/core-design.md | Design decisions | reactor | "Explicit next-hop addresses in" | agrees | No next-hop handling changes |
| docs/architecture/core-design.md | Design decisions | reactor | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No next-hop handling changes |
| docs/architecture/core-design.md | Design decisions | reactor | "Every automatic filter-chain member Ze inserts" | agrees | No chain member is inserted; the chain is only read |
| docs/architecture/core-design.md | Design decisions | reactor | "Ze always starts. The configuration of one service never makes" | agrees | Only the filtered peer waits. Ze and every other peer start |
| docs/architecture/core-design.md | Design decisions | reactor | "is superseded for the start: ze starts" | agrees | No start refusal is added |
| docs/architecture/core-design.md | Design decisions | reactor | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | BGP itself starts; one neighbor's wait is not a failure of the engine |
| docs/architecture/core-design.md | Design decisions | reactor | "Each plugin registers its own implied entry in" | agrees | No mandatory declaration is added: the new field says peers wait, not that Ze needs the plugin |
| docs/architecture/core-design.md | Design decisions | reactor | "ze keeps only the management plane running" | agrees | No recovery mode is added |
| docs/architecture/core-design.md | Design decisions | reactor | "Keep existing plugin failure handling." | agrees | A stopped plugin is handled as today. Its peers that are not up wait, and running sessions keep today's filter failure behavior |
| docs/architecture/core-design.md | Design decisions | reactor | "reaches the peers without the reactor lock" | agrees | The new notice follows the same rule |
| docs/architecture/core-design.md | Design decisions | reactor | "choose their peers under the lock, release it, and then write" | agrees | The question and every session write run outside `r.mu` |
| docs/architecture/core-design.md | Design decisions | reactor | "An incomplete BGP peer definition, an undecodable peer family" | agrees | A waiting peer is reported by name and the others run |
| docs/architecture/core-design.md | Design decisions | reactor | "An accepted configuration commit retries every BGP neighbour" | agrees | A commit wakes a waiting peer, which asks again under the new configuration |
| docs/architecture/core-design.md | Design decisions | reactor | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The firewall is untouched |
| docs/architecture/core-design.md | Design decisions | reactor | "Table-0 MPLS ingress pushes flow through" | agrees | MPLS is untouched |
| docs/architecture/core-design.md | Design decisions | reactor | "Ze provides the built-in" | agrees | Authorization is untouched |
| docs/architecture/core-design.md | Design decisions | reactor | "A BGP prefix-list entry may name an address group" | agrees | Prefix lists are untouched |
| docs/architecture/core-design.md | Design decisions | reactor | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | The router-id is judged with the other OPEN checks, before the wait, and its rule is unchanged |
| docs/architecture/provisioning/image-server.md | Design decisions | plugin | "An enabled image server names the interfaces it listens on" | agrees | The image server is untouched |
| docs/architecture/plugin/rib-storage-design.md | Design decisions | reactor | "The RIB owes no order between different prefixes it sends together" | agrees | The RIB is untouched |
| docs/architecture/route-selection.md | Design decisions | reactor | "The BGP RIB resolves next hops against directly connected networks" | agrees | Route selection is untouched |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "it keeps the line intact and places an inline" | agrees | No implied configuration is added |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "Everything on the bus is a participant named by its configuration path." | agrees | The filter registers the new notice it sends, and the engine registers that it receives it |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "list written on a participant replaces the destinations its messages have by registration" | agrees | An operator who cuts the notice off is covered by the repeated question |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "list limits who may address a participant" | agrees | The bus filters the notice like any other message |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "A send and a receive allow-list of message names" | agrees | The notice has a name both lists accept |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "compile into one filter per participant" | agrees | No second filter is built |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "The bus does not arbitrate between participants" | agrees | Two waiting filters on one chain are both asked, and the peer waits for both |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "One display shows every registered default beside what the operator wrote" | agrees | The notice is registered, so the display shows it |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI is untouched |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | API login is untouched |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution setting is added |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "An origin NLRI that carries an explicit" | agrees | Route rails are untouched |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "The dissemination role graph is compiled once per input generation" | agrees | No graph compile is added; the wait ends before Established |
| docs/architecture/api/architecture.md | Design decisions | reactor, plugin | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | API sessions are untouched |
| docs/architecture/api/process-protocol.md | Design decisions | plugin, pkg/plugin | "Every engine operation names the message it carries or" | agrees | The new question names itself and the new notice is a declared message |
| docs/architecture/api/process-protocol.md | Design decisions | plugin, pkg/plugin | "never drops events on queue overflow" | agrees | Event delivery is unchanged |
| docs/architecture/api/process-protocol.md | Design decisions | plugin, pkg/plugin | "At boot, a plugin that only an optional dependency edge loads" | agrees | Plugin loading is unchanged |
| docs/architecture/api/process-protocol.md | Design decisions | plugin, pkg/plugin | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant outside the declaration is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "The pipe wins: a command path names the subject and stops" | agrees | No command is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "A pipe operation works on the answer of the command before it." | agrees | No pipe operation is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | The restart marker is untouched |
| docs/architecture/api/commands.md | Design decisions | plugin | "a record holding scalar keys beside a nested list renders" | agrees | Rendering is untouched |
| docs/architecture/api/commands.md | Design decisions | plugin | "are retired into `show bgp`" | agrees | No view is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "MTU, MAC address, and interface/IP migration are declarative" | agrees | Interfaces are untouched |
| docs/architecture/api/commands.md | Design decisions | plugin | "The shell commands `ze interface up`" | agrees | Interfaces are untouched |
| docs/architecture/api/commands.md | Design decisions | plugin | "Each operational subject owns one rich, logically nested data tree." | agrees | The new reason is a value of an existing field of the peer row |
| docs/architecture/api/commands.md | Design decisions | plugin | "are standard pipe commands across subjects" | agrees | No pipe operation is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "fits the terminal horizontally" | agrees | Rendering is untouched |
| docs/architecture/api/commands.md | Design decisions | plugin | "Identity-keyed maps no longer exist in" | agrees | The answer shape is unchanged |
| docs/architecture/api/commands.md | Design decisions | plugin | "field names across all five" | agrees | The field names are unchanged |
| docs/architecture/api/commands.md | Design decisions | plugin | "Uniform route payload shape and pipe lookup" | agrees | Route rows are untouched |
| docs/architecture/api/commands.md | Design decisions | plugin | "keys declares one default selector" | agrees | No command is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "When the one word typed after a command names a view that command registers" | agrees | No view is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "A word left over after a command's declared grammar" | agrees | No grammar changes |
| docs/architecture/api/commands.md | Design decisions | plugin | "the type of the key's value, and has its default key" | agrees | No key is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "the value is a registered BGP address-family name only" | agrees | No key is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No spelling changes |
| docs/architecture/api/commands.md | Design decisions | plugin | "A command may not register a view" | agrees | No view is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "A configured object whose name is the word of a child command" | agrees | No command is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "is an IP form and only an IP form" | agrees | No grammar changes |
| docs/architecture/api/commands.md | Design decisions | plugin | "is pre-processing: it narrows the command's own data" | agrees | No pipe operation is added |
| docs/architecture/api/commands.md | Design decisions | plugin | "The BGP peers are their own subject" | agrees | The reason is shown there, in the existing field |
| docs/architecture/api/commands.md | Design decisions | plugin | "answers the peer rows themselves, a list, not the overview record" | agrees | The rows keep their shape |
| docs/architecture/api/commands.md | Design decisions | plugin | "answers the BGP summary as the summary command of the other NOSes does" | agrees | The summary keeps its shape |
| docs/architecture/api/commands.md | Design decisions | plugin | "the state cell of each peer of" | agrees | The cell prints the new reason as it prints any other |
| docs/architecture/api/commands.md | Design decisions | plugin | "A transition row of" | agrees | The history row is unchanged |
| docs/architecture/api/commands.md | Design decisions | plugin | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | `filter-data-wait` is plain English in kebab-case |
| docs/architecture/api/commands.md | Design decisions | plugin | "the default key is `name`" | agrees | No key changes |
| docs/architecture/api/commands.md | Design decisions | plugin | "we also want to be able to filter per the destination ip (ip)" | agrees | No key changes |
| docs/architecture/api/commands.md | Design decisions | plugin | "selects peers in remote AS 65001" | agrees | No key changes |
| docs/architecture/api/commands.md | Design decisions | plugin | "selects a configured name only" | agrees | No key changes |
| docs/architecture/api/commands.md | Design decisions | plugin | "A named commit holds announcements through its own action" | agrees | No command changes |
| docs/architecture/config/syntax.md | Design decisions | plugin | "The short form at the edge of the tree is a screen display only." | agrees | No configuration text changes |
| docs/architecture/config/syntax.md | Design decisions | plugin | "A list the printer groups into one multi-entry block" | agrees | No configuration text changes |
| docs/architecture/config/syntax.md | Design decisions | plugin | "A validation hint whose line is the line that opens a context" | agrees | No configuration text changes |
| docs/architecture/config/syntax.md | Design decisions | plugin | "A deactivated list entry never shares its key" | agrees | No configuration text changes |
| docs/architecture/config/syntax.md | Design decisions | plugin | "refuses a config name the folder's store holds" | agrees | No configuration text changes |
| docs/architecture/config/syntax.md | Design decisions | plugin | "of a BGP peer, a group and a dynamic group holds" | agrees | The TCP-MD5 configuration is untouched |
| docs/architecture/config/syntax.md | Design decisions | plugin | "A BGP configuration where the address of a single peer is inside the" | agrees | A peer waits as a configured peer or as a member of a range, and no design step or test configures both for one address |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Ze has no built-in server." | agrees | No server is added: the wait uses the fetch from the IRR server Ze already uses |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is untouched |
| docs/architecture/config/yang-config-design.md | Design decisions | coreyang | "Completion lists the well-known public DNS servers" | agrees | No completion changes |
| docs/architecture/core-design.md | Design decisions | reactor | "Ze never starts with a policy route" | agrees | Policy routes are untouched, and a missing list refuses no configuration |
| docs/architecture/meta/role.md | Design decisions | reactor, server | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | The role plugin still judges the OPEN, before the wait |
| docs/architecture/exabgp-bridge.md | Design decisions | plugin | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is untouched |
| docs/architecture/exabgp-bridge.md | Design decisions | plugin | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The format is unchanged |
| docs/architecture/exabgp-bridge.md | Design decisions | plugin | "An ExaBGP script is an ordinary bus endpoint" | agrees | The bridge is untouched |
| docs/architecture/exabgp-bridge.md | Design decisions | plugin | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The bridge is untouched |
| docs/architecture/exabgp-bridge.md | Design decisions | plugin | "ExaBGP wrapper endpoints request" | agrees | The bridge is untouched |
| docs/architecture/aaa-tacacs.md | Design decisions | plugin | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | Login servers are untouched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | reactor | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | No damping is added |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | reactor | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Re-advertisement is untouched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | reactor | "The unit of an interface or neighbor change re-advertisement" | agrees | Re-advertisement is untouched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | reactor | "A peer's link scope is published by the watch fan-out" | agrees | Establishment still publishes it, later |
| docs/guide/graceful-restart.md | Design decisions | reactor | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | The configuration is untouched |
| docs/guide/graceful-restart.md | Design decisions | reactor | "Preserve LLGR_STALE on every further advertisement" | agrees | Export is untouched |
| docs/guide/graceful-restart.md | Design decisions | reactor | "Toward an IBGP neighbour without LLGR" | agrees | Export is untouched |
| docs/architecture/testing/interop.md | Design decisions | reactor | "checks only the kernel capabilities it actually requires" | agrees | The new scenarios need no kernel capability beyond their containers |
| docs/architecture/testing/interop.md | Design decisions | reactor | "End the historical 4.2 api-flow comparison" | agrees | That comparison is untouched |
| docs/architecture/testing/interop.md | Design decisions | reactor | "Repair the scoped VPN helper startup race in spec #4." | agrees | That helper is untouched |
| docs/architecture/rib/unified-locrib.md | Design decisions | reactor | "The RIB code the reactor code are based on the same commit compile" | agrees | Families are untouched |
| docs/architecture/resolve.md | Design decisions | irr | "Ze itself never reads or uses" | agrees | Name resolution is untouched |
| docs/architecture/cli/command-completion.md | Design decisions | plugin | "key that declares a value check completes its value from that declaration" | agrees | Completion is untouched |
| docs/architecture/fleet-config.md | Design decisions | plugin | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Fleet listeners are untouched |
| docs/architecture/fleet-config.md | Design decisions | plugin | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | Fleet editing is untouched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin | "An install of Ze that is not a package lives under /usr/local" | agrees | Installation is untouched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin | "The launcher runs the latest installed version" | agrees | Installation is untouched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Installation is untouched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin | "Old versions are kept: installing a version removes no other." | agrees | Installation is untouched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin | "The version commands take the spelling the CLI grammar requires" | agrees | Installation is untouched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin | "There is no install.sh." | agrees | Installation is untouched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin | "Ze does not require root to run." | agrees | No privilege is needed |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin | "A first-release version directory holds ze alone" | agrees | Installation is untouched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin | "On vendor Linux kernels, the generated ze.service unit" | agrees | Installation is untouched |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | plugin | "runs inside the daemon only, for now" | agrees | IPsec is untouched |
| docs/architecture/fleet-alarms.md | Design decisions | plugin | "After the configured offline grace period from declaration" | agrees | Fleet alarms are untouched |
| docs/architecture/hub-architecture.md | Design decisions | plugin | "Start interfaces first, then configured SSH independently of BGP" | agrees | The order is unchanged: only a filtered peer starts later |
| docs/architecture/hub-architecture.md | Design decisions | plugin | "Start eligible routing protocols in ascending order of configured" | agrees | The order is unchanged |
| docs/architecture/hub-architecture.md | Design decisions | plugin | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH waits for nothing new |
| docs/architecture/hub-architecture.md | Design decisions | plugin | "Stagger eligible routing protocol starts by one second" | agrees | A waiting peer does not hold the next protocol |
| docs/architecture/hub-architecture.md | Design decisions | plugin | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | The BGP apply returns without waiting for a list |
| docs/architecture/hub-architecture.md | Design decisions | plugin | "Order BGP in the routing configuration apply sequence by" | agrees | The order is unchanged |
| docs/architecture/plugin/feature-gates.md | Design decisions | plugin | "is a dependent gate of `ze_bgp`" | agrees | No gate changes |
| docs/architecture/plugin/feature-gates.md | Design decisions | plugin | "Every shipped optional feature is default-on and compile-out-able" | agrees | With `filter_irr` compiled out, no filter declares the wait and no peer waits |
| docs/architecture/address-group-owner.md | Design decisions | plugin | "with an address group: a list fed by DNS names" | agrees | Address groups are untouched |
| docs/architecture/address-group-owner.md | Design decisions | plugin | "Move the bounded change log for sourced address groups" | agrees | Address groups are untouched |
| docs/architecture/web-interface.md | Design decisions | plugin | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass access is untouched |
| docs/architecture/web-interface.md | Design decisions | plugin | "Login form + session cookie (matching the web UI)" | agrees | Looking-glass access is untouched |
| docs/architecture/web-interface.md | Design decisions | plugin | "Gate the JSON API under the same per-user authentication" | agrees | Looking-glass access is untouched |
| docs/architecture/web-interface.md | Design decisions | plugin | "Enforce each authenticated user's RBAC profile" | agrees | Looking-glass access is untouched |
| docs/architecture/web-interface.md | Design decisions | plugin | "A browser that presents no credential to the web UI" | agrees | Web login is untouched |
| docs/architecture/web-interface.md | Design decisions | plugin | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Web login is untouched |
| docs/architecture/web-interface.md | Design decisions | plugin | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | The reason text names the peer's AS-SET, AS number and a command, and no secret |
| docs/architecture/web-interface.md | Design decisions | plugin | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Looking-glass access is untouched |
| docs/features/interfaces.md | Design decisions | plugin | "claims every discovered device by default" | agrees | Interfaces are untouched |
| docs/features/interfaces.md | Design decisions | plugin | "takes only an explicit answer" | agrees | Interfaces are untouched |
| docs/features/interfaces.md | Design decisions | plugin | "MTU, MAC address, and interface/IP migration are declarative" | agrees | Interfaces are untouched |
| docs/architecture/cli/command-namespacing.md | Design decisions | plugin | "The token-position rule for operational commands stays unchanged." | agrees | No command is added |
| docs/architecture/cli/command-namespacing.md | Design decisions | plugin | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | No configuration path changes |
| docs/architecture/mcp/overview.md | Design decisions | plugin | "MCP gives no access to a caller that did not log in." | agrees | MCP is untouched |
| docs/architecture/pki/tls-listeners.md | Design decisions | plugin | "The looking glass may serve plain HTTP" | agrees | TLS is untouched |
| docs/architecture/pki/tls-listeners.md | Design decisions | plugin | "The web and looking glass use the shared" | agrees | TLS is untouched |
| docs/architecture/pki/tls-listeners.md | Design decisions | plugin | "A certificate that cannot be presented never stops ze from starting." | agrees | TLS is untouched |
| docs/architecture/pki/tls-listeners.md | Design decisions | plugin | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | TLS is untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | plugin | "Static policy groups hold values without per-entry expiry." | agrees | The firewall is untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | plugin | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | The firewall is untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | plugin | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | The firewall is untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | plugin | "The 2026-12-13 cross-table row above is narrowed" | agrees | The firewall is untouched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | plugin | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | The firewall is untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Configuration: a peer or group whose import chain names a filter that declared `peers-wait`
- Wire: the OPEN of a peer that connects before the list is stored, or from a listen range
- Bus: the notice of a filter plugin that some of its waiting peers may start

### Transformation Path
1. At Stage 1 the filter plugin declares `peers-wait` on its filter. The plugin server records it with the running plugin.
2. Before a configured peer dials, the reactor finds the waiting filters of its chains and asks each plugin whether the peer may start. The question carries the peer name, its group, its address, the filter references of the chain, and the remote AS number when it is known.
3. The plugin answers `ready`, `wait` with a reason and a fix, or `needs-as`. No answer within 5 seconds, no connection or no running plugin counts as `wait`.
4. On `wait`, the peer parks where an administratively down peer parks. It asks again on the notice, on a commit, and every 10 seconds. An inbound connection leaves the park.
5. On `needs-as`, or when the peer connected first, the session prepares its OPEN, sends nothing and stays in Connect or Active with the DelayOpen timer running, so every check that recognises a held connection recognises this one. A separate wait timer bounds the hold: the open-wait time (120 seconds by default) until the peer's OPEN arrives. The DelayOpen timer of a held connection is set longer than the first bound of the wait, and is armed again, longer than the second, when the peer's OPEN arrives and before any plugin is asked. Its margin covers the time the plugins may take to answer, so Event 12 cannot send the OPEN while the peer waits. If the answer becomes `ready` before the peer's OPEN, the DelayOpen timer is set to what is left of the configured `timer delay-open`, which is nothing by default, and Event 12 sends the OPEN as today.
6. The peer's OPEN arrives and passes every OPEN check, `validate-open` included. A bad OPEN gets its NOTIFICATION at once.
7. The admission asks again, now with the AS number, before it answers the OPEN and before it takes `openMu`. On `wait`, the wait timer restarts at half the peer's hold time, at most 30 seconds. A hold time of 0 gives 30 seconds. The wait also ends when the session's own context (`sessionCtx`) or the peer's context ends, which covers a teardown and a replacement by a newer connection. Two OPEN paths reach the admission before the session loop runs: an adopted incoming connection and an OPEN read before the session existed. They hand the admission to the session loop, which answers it first, so its cancel watcher is running and the collision reservation is released before the wait.
8. The filter records the member, which puts its AS number in the interest key. The `irr` plugin fetches the list, stores it and announces it. The filter publishes the list and names the waiting peers that are now ready.
9. The admission checks that the OPEN it prepared still matches what the plugins offer (`pluginCapabilitiesKept`), under `openMu` and with the answer, so the offer cannot change in between. It does not use `refuseStalePluginOffer`, which sends "Connection Rejected". It then answers as Event 20: OPEN and KEEPALIVE, then OpenConfirm. If the offer changed during the wait, the connection ends as in step 10 and the next attempt carries the new offer.
10. When the wait timer expires first, the session takes Event 8: TCP closes, no NOTIFICATION, Idle. The peer parks again with no backoff, and an inbound connection is accepted at once.

11. The KEEPALIVE that would move the session from OpenConfirm to Established is held while the filters are asked once more. It restarts the hold timer (Event 26). Only a `ready` about the configuration then in force lets the session establish. After any other answer the session takes Event 8: Cease, Other Configuration Change, Idle, and the peer waits as in step 4. A commit made while a session comes up, or a list the filter lost meanwhile, therefore cannot establish a session without its list, and no commit waits for a plugin.

An Established session is never asked again. A second inbound connection
whose OPEN arrives while the first is held replaces it through the existing
collision path (Event 23).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin → Engine | `peers-wait` on the Stage 1 filter declaration, JSON boolean, omitted when false | Yes: `filter-wire-peers-wait`, `TestFilterPeersWaitReadsACompiledRegistration` |
| Engine → Plugin | new callback `ze-plugin-callback:peer-ready`, JSON request and answer, in-process and forked | Yes: `TestPeerReadyReachesCompiledInAndForkedPlugins`, `filter-wire-peers-wait` |
| Plugin → Engine | new bus event `bgp:peer-readiness-changed` naming peers | Yes: `TestPeerParkedBeforeDial`, `filter-wire-peers-wait` |
| Filter → `irr` plugin | the interest key, format unchanged, with the AS number of a waiting OPEN | Yes: `TestPeerReadyRecordsMember`, `filter-irr-dynamic-waits` |
| Engine → operator | new value `filter-data-wait` of `state-reason`, doctor finding, gauge | Yes: `filter-irr-peer-waits-unreachable`, `TestPeerAwaitsFilterDataFinding`, `TestPeerFilterDataWaitGauge` |

### Changed-Wire Census

**Search evidence:** searched the whole tree except `vendor/` and `plan/` on
2026-12-22 with `git grep`, every language. Terms: `judges-final` and
`JudgesFinal` (the closest existing boolean of a filter declaration),
`validate-open` (the closest existing callback), `filter-definition-changed`
(the closest existing notice), `state-reason`, `bfd-wait` and `PeerStateReason`.
Positive controls: `validate-open` found its writer
`internal/component/plugin/ipc/rpc.go` and its reader
`pkg/plugin/sdk/sdk_dispatch.go`; `state-reason` found its writer
`internal/component/bgp/plugins/cmd/peer/fields.go` and its reader
`internal/component/lg/handler_api.go`. Outside Go, the filter declaration is
written by `examples/plugin/python/ze_plugin.py` users and by the Python bodies
of `.ci` tests. No non-Go program answers `validate-open`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Filter declaration, `peers-wait` | writer | `internal/component/bgp/plugins/filter_irr`, its Stage 1 registration | `FilterDecl` in `pkg/plugin/rpc/types.go` is encoded by the SDK | change: sets the field |
| Filter declaration, `peers-wait` | writer | every other filter plugin: `filter_community`, `gr` and the others under `internal/component/bgp/plugins` | `git grep judges-final` | preserve: the field is omitted when false |
| Filter declaration, `peers-wait` | writer | Python and shell Stage 1 speakers in `test/plugin/*.ci` and `examples/plugin/python/ze_plugin.py` | they write their own JSON | preserve: an absent field means the peer does not wait |
| Filter declaration, `peers-wait` | reader | `internal/component/plugin/server/startup.go`, `internal/component/plugin/registry/filter_declaration.go` | where `judges-final` is decoded and checked | change: decode, and refuse it on an export-only filter |
| Filter declaration, `peers-wait` | reader | `internal/core/ipc/yang/ze-plugin-engine.yang` | the leaf `judges-final` at the filter list | change: one boolean leaf, and the generated file follows |
| Callback `peer-ready`, request | writer | `internal/component/plugin/ipc/rpc.go`, beside `SendValidateOpen` | `CallRPC` with the method name | change: new method |
| Callback `peer-ready`, request | reader | `pkg/plugin/sdk/sdk_dispatch.go` and `pkg/plugin/sdk/sdk_callbacks.go` | the callback table | change: new handler. The SDK refuses to start a plugin that declares `peers-wait` with no handler. A plugin that writes its own JSON and never answers makes its peers wait, and the reason names it |
| Callback `peer-ready`, answer | writer | `internal/component/bgp/plugins/filter_irr` | new handler | change: answers from its published lists |
| Callback `peer-ready`, answer | reader | `internal/component/bgp/server`, beside `validate.go` | the reactor asks through the server as for `validate-open` | change: anything but a valid `ready` or `needs-as` is `wait` |
| Event `bgp:peer-readiness-changed` | writer | `internal/component/bgp/plugins/filter_irr`, when a list is published | same emit call as `filter-definition-changed` | change: new event, declared in `Sends` |
| Event `bgp:peer-readiness-changed` | reader | `internal/component/bgp/reactor/reactor_filter_events.go` | `subscribeFilterDefinitions` | change: new subscriber beside it |
| `state-reason` value `filter-data-wait` | writer | `internal/component/plugin/types_bgp.go` `String`, `internal/component/bgp/plugins/cmd/peer/fields.go` and `session_facts.go` | the enum and its two printers | change: one value at the end of the enum |
| `state-reason` value `filter-data-wait` | reader | `internal/component/bgp/plugins/cmd/peer/state_cell.go`, `internal/component/cli/model_dashboard.go`, `model_dashboard_render.go` and `model_dashboard_sort.go`, `internal/component/lg/handler_api.go`, `internal/exabgp/bridge/bridge_show_neighbor.go` and `bridge_show_neighbor_render.go` | each reads the field as text | preserve: they print or pass on any value; the implementation proves each with the new one |
| `state-reason` value `filter-data-wait` | reader | `internal/component/config/yang/coreyang/ze-types.yang`, leaf `state-reason` | its description lists every value | change: the list gains the value |
| Gauge `ze_peer_filter_data_wait` | writer | `internal/component/bgp/reactor/reactor_metrics.go` | where the `ze_peer_` metrics are registered | change: new gauge with label `peer`, removed with the peer's other metrics |
| Gauge `ze_peer_filter_data_wait` | reader | an operator's Prometheus server, outside the repository | scrape of the metrics endpoint | preserve: a new series changes none |
| Doctor codes `doctor-bgp-peer-awaits-filter-data` and `doctor-irr-list-stale` | writer | `internal/component/bgp/reactor/doctor_codes.go`, `internal/plugins/irr/doctor.go` | where each package registers its codes | change: one code each |
| Doctor codes `doctor-bgp-peer-awaits-filter-data` and `doctor-irr-list-stale` | reader | `internal/core/diagnostic`, the registry `ze doctor` prints from | codes are registered, not listed | preserve: it discovers them |
| `ze_irr_refresh_outcomes_total`, result `discovery-failed` | writer | `internal/plugins/irr/metrics.go` `countOutcome` | the outcome constants | change: one more result |
| `ze_irr_refresh_outcomes_total`, result `discovery-failed` | reader | an operator's Prometheus server, outside the repository | scrape of the metrics endpoint | preserve: a new label value adds a series and changes none |

### Integration Points
- `openAdmission.advance` - the one place an OPEN is answered, so the wait is written once
- `Peer.run` - the park before a dial, beside the administrative hold
- `publishedPeers` - how the notice reaches the peers without `r.mu`
- `stateReasonLocked` - the reason shown while the peer waits
- The member record of `filter_irr` - the AS number of the question enters it

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The filter names what it needs and the `irr` plugin fetches it, as today |
| No unintended coupling (components stay isolated) | Yes | The engine reads a declared field and an answer. Neither names IRR |
| No duplicated functionality (extends existing, does not recreate) | Yes | DelayOpen, the OPEN admission, the administrative hold and the member record are extended |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Nothing runs on the UPDATE path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Any filter plugin may declare `peers-wait` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `validate-open`, `judges-final`, `state-reason`. The reason is a property of the engine, not of IRR, and its enum already holds the engine's reasons |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | FRR and BIRD dial again after a TCP close with no NOTIFICATION, at the versions the labs run (FRR 10.7.1, BIRD 3.4.1) | read in both sources at the lab versions, `docs/architecture/behavior/peer-lifecycle.md` `## Facts` | the close after a long wait needs another form | both sources read at the lab versions on 2026-12-22, then `bgp-filter-data-wait-frr` and `bgp-filter-data-wait-bird` | confirmed |
| A-2 | Every OPEN path ends in `openAdmission.advance` | read `session_handlers.go`, `session_connection.go`, `incoming_candidate.go`, `peer_run.go` | one path would answer without waiting | `TestPeerWaitEveryOpenPath` | confirmed |
| A-3 | Blocking the read loop between the OPEN check and the answer loses nothing: the peer sends nothing useful before it has Ze's OPEN | RFC 4271 Section 8.2.2 | a KEEPALIVE or NOTIFICATION is read late | `TestPeerWaitPeerLeavesDuringWait` | confirmed |
| A-4 | Event 8 in Connect and Active already takes the actions of RFC 4271 Section 8.2.2 | `internal/component/bgp/fsm/fsm.go` | the FSM package changes too | `TestPeerWaitExpiryIsAutomaticStop` | confirmed |
| A-5 | The readers of `state-reason` accept a value they do not know | read as text in each reader | one of them needs an edit | the four reader tests named in the test plan | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A lost notice leaves a peer down for ever | a peer in `filter-data-wait` whose list `show irr` shows as stored | the engine asks again every 10 seconds |
| R-2 | A remote opens many connections from a listen range with invented AS numbers and makes Ze fetch each list | the member count nears 4096 | `max-peers` bounds the connections, the 4096-member cap bounds the AS numbers, and over the cap the answer is `wait` with that reason. A member nobody asked about for 10 minutes, with no established session, is dropped |
| R-3 | The plugin asks the engine something while the engine waits for its answer | both sides time out after 5 seconds | the question runs outside `r.mu` and `openMu`, and the plugin answers from its published state |
| R-4 | A teardown, reload or stop during the wait hangs on it | a stop that takes the whole wait | the wait ends on `sessionCtx` (teardown, and replacement by a newer connection, which stops every timer), the peer's context, the notice and the wait timer |
| R-9 | The wait timer and the DelayOpen timer drift apart, and Event 12 sends an OPEN without a list | an OPEN on the wire while the peer shows `filter-data-wait` | the DelayOpen timer is derived from the bounds of the wait and the plugin answer times, and `TestPeerWaitDelayOpenOutlastsWait` proves it with plugins that answer as late as they may and an OPEN that arrives at the end of the first bound |
| R-10 | An adopted incoming connection waits while it still holds the collision reservation, so a newer connection is refused | a refusal logged for a handoff in progress during the wait | the session loop answers the admission after the reservation is released |
| R-5 | A test that relied on a session with no list passes for the wrong reason or goes red | the reds named under Functional Tests | each changed test goes to an independent `ze-test-judge` |
| R-6 | Many peers wait and each question costs a call every 10 seconds | plugin call rate with thousands of waiting peers | one question per waiting peer per 10 seconds is bounded by the peer count, and stops when the peer starts |
| R-7 | An empty answer for a set with nothing stored keeps its peer down for a whole refresh interval | the reason text says the server answered nothing | the text names `update irr` for that set, which asks at once |
| R-8 | The filter plugin is replaced or crashes while peers wait | the peers stay in `filter-data-wait` | the repeated question reaches the new process |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A peer filtered by IRR stays down, or starts without its list. Other peers ask nothing and are not reached |
| How is it reverted? | Reverting the commits. Nothing stored changes format, and no configuration changes |
| Who else touches this path? | The session and OPEN code of the reactor is shared with BFD strict mode, collision handling and DelayOpen. Other sessions hold uncommitted edits in the reactor |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Configured peer with an IRR filter and no stored list | → | the park before the dial | `test/plugin/filter-irr-peer-waits.ci` |
| OPEN from a listen-range peer | → | the wait in the OPEN admission | `test/plugin/filter-irr-dynamic-waits.ci` |
| The stored-dataset notice | → | the readiness notice and the reactor's subscriber | `test/plugin/filter-irr-peer-waits.ci` |
| An external filter that declares `peers-wait` | → | the callback over a forked plugin connection | `test/plugin/filter-wire-peers-wait.ci` |
| A due refresh with an empty answer | → | the stale finding of the `irr` plugin | `test/plugin/irr-stale-list-doctor.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Configured peer, no stored list, slow IRR server | Ze opens no TCP connection, `show bgp peer` shows `idle-hold` with `filter-data-wait` and the plugin's reason. Once the list is stored the session establishes, and its first UPDATE is accepted for every listed prefix | Peers whose chains name no waiting filter start at once: they need no list |
| AC-2 | Configured peer, no stored list, the peer connects first | Ze reads its OPEN, sends its own only after the list is stored, and the session establishes on that same connection | None: every connection of the peer waits |
| AC-3 | Listen-range peer whose AS number has no stored list | The list of the AS number in the OPEN is fetched, Ze then sends its OPEN, and the session establishes | A group that states its AS-SET, with that list stored, is answered at once: the AS number is not needed |
| AC-4 | The list takes longer than half the hold time of the peer's OPEN, at most 30 seconds | Ze closes TCP with no NOTIFICATION. FRR and BIRD connect again and establish once the list is stored | The fetch continues after the close: the next attempt needs it |
| AC-5 | List stored, IRR server unreachable at boot | The session establishes at once and the stored list judges its routes, whatever its age | None beyond the stored list: nothing newer exists |
| AC-6 | Nothing stored, server unreachable or answering nothing | The peer stays down and its reason names the AS-SET, what the server did, and the command that asks again. `session irr enabled false` establishes it unfiltered | Peers sharing no such list stay up |
| AC-7 | A bad OPEN (wrong AS number, bad identifier, hold time 1) while the list is missing | Ze sends the NOTIFICATION of RFC 4271 Section 6.2 at once, without an OPEN of its own, as Section 8.2.2 permits | None: the OPEN checks run before the wait |
| AC-8 | The filter is added to a running session, or the list of a running session changes | The session stays up, and prefixes the list now admits are asked for again by ROUTE-REFRESH | Routes refused under the older list stay refused until the refresh answers, as today |
| AC-9 | The filter plugin does not answer, is not running, or restarts while peers wait | Its peers that are not up wait with that reason, and start within 10 seconds of the plugin answering | Running sessions keep today's behavior when a filter fails |
| AC-10 | A peer is shut down, removed or changed by a commit, or Ze stops, during the wait | The connection closes at once as for any peer in Connect or Active, and a changed peer is asked about again under its new configuration | None: no wait outlives its peer |
| AC-11 | A second connection of the same peer delivers its OPEN while the first is held, the first being itself a connection that replaced another | The newer connection is kept and establishes once the list is stored | One connection only: RFC 4271 Section 6.8 |
| AC-12 | A due refresh gets no answer | The stored list still judges routes, the session stays up, `ze doctor` warns, and the outcome counter rises | The list may be of any age: Thomas ruled that a failure only warns |
| AC-13 | A due refresh gets an empty answer, the list used by BGP alone | As AC-12, and the `irr` plugin's own finding names the AS-SET and since when it is stale. A later good answer clears it | `firewall-irr` keeps its own finding for its rules |
| AC-14 | PeeringDB does not answer | The AS-SET chosen before stays enforced, `ze doctor` warns, and `ze_irr_refresh_outcomes_total` counts `discovery-failed` | A first question with nothing chosen before still falls back to the AS number itself, as today |
| AC-15 | More than 4096 AS numbers are followed on listen ranges | The next new member waits with that reason, and starts when room is made | Members already followed keep their sessions and lists |
| AC-16 | A peer has waited more than one minute | `ze doctor` reports the peer with the plugin's reason and fix, and the gauge for that peer reads 1, then 0 once it starts | A shorter wait shows only in `show bgp peer` and the gauge: it is normal at first start |
| AC-17 | After Ze's OPEN and before Established, a commit gives the peer a filter whose list is not stored, or the filter loses the list | The session does not establish. It ends with Cease, Other Configuration Change, and the peer waits with the plugin's reason until the list is stored | A session already Established stays up (AC-8) |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Commits a new peer with an IRR filter | commit → peer parks → list fetched and stored → notice → dial → Established | `filter-irr-peer-waits` |
| 2 | Runs an exchange-style listen range and a new member connects | OPEN → checks → wait → fetch → OPEN and KEEPALIVE → Established | `filter-irr-dynamic-waits` |
| 3 | Asks why a peer is down | waiting peer → `show bgp peer` → reason and fix | `filter-irr-peer-waits-unreachable` |
| 4 | Reboots with the IRR server down | stored list → `ready` → dial → Established | `irr-restart-keeps-bgp-list` |
| 5 | Checks a router whose list went stale | empty answer → finding → `ze doctor` | `irr-stale-list-doctor` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestFilterDeclPeersWaitRefusedOnExportOnly` | The declaration is refused on a filter that never runs on import | |
| `TestPeersWaitWithoutHandlerRefused` | A plugin that declares the wait with no handler is refused by the SDK before it starts | |
| `TestPeerReadyNoAnswerWaits` | No answer, no connection and a malformed answer all mean wait | |
| `TestPeerParkedBeforeDial` | A waiting configured peer opens no connection and leaves the park on the notice | |
| `TestPeerParkedAsksAgain` | With no notice, the repeated question starts the peer | |
| `TestPeerWaitEveryOpenPath` | Each of the four OPEN paths waits before it answers | |
| `TestPeerWaitBadOpenNotified` | A bad OPEN gets its NOTIFICATION without waiting | |
| `TestPeerWaitExpiryIsAutomaticStop` | Expiry closes with no NOTIFICATION, increments ConnectRetryCounter and goes to Idle | |
| `TestPeerWaitPeerLeavesDuringWait` | A peer that closes during the wait leaves no session behind | |
| `TestPeerWaitTeardown` | Shutdown, reload and stop end the wait at once | |
| `TestPeerWaitStrictBFD` | After the wait, a strict BFD session still withholds its KEEPALIVE | |
| `TestPeerWaitSecondConnectionReplaces` | A newer connection with an OPEN replaces the held one, whether that one was dialed in first or adopted from an earlier replacement | |
| `TestPeerWaitDelayOpenOutlastsWait` | Event 12 sends no OPEN during the longest wait, with `delay-open` 0, 5 and 240 | |
| `TestPeerWaitReadyBeforeOpen` | An answer that becomes ready before the peer's OPEN sends Ze's OPEN at once, or when the configured `delay-open` has passed | |
| `TestPeerWaitOfferChanged` | A plugin offer that changed during the wait closes the connection with no NOTIFICATION, and the next one carries the new offer | |
| `TestPeerLastQuestion` | On each path into Established, a filter that lost its data keeps the session from establishing | |
| `TestPeerLastQuestionAfterCommit` | An answer about the configuration before a commit does not establish the session | |
| `TestPeerRecheckLeavesEstablished` | A running session stays up when its filter has no data | |
| `TestPeerDisableEndsCandidateHoldingKeepalive` | A shutdown closes at once a second connection that waits for the last answer | |
| `TestStateReasonFilterDataWait` | The reason and the plugin's text appear, and clear when the peer starts | |
| `TestPeerAwaitsFilterDataFinding` | `ze doctor` reports a peer that has waited more than a minute, with the plugin's reason and fix | |
| `TestPeerFilterDataWaitGauge` | The gauge reads 1 while the peer waits and 0 once it starts | |
| `TestPeerReadyAnswers` | `filter_irr` answers ready, wait and needs-as for each kind of reference | |
| `TestPeerReadyRecordsMember` | The question puts the AS number in the interest key, and an unused one leaves after 10 minutes | |
| `TestPeerReadyNamesOnlyReadyPeers` | A stored list wakes the peers it completes and no other | |
| `TestIRRStaleFindingRaisedAndCleared` | An empty answer over a stored list raises the finding, a good one clears it | |
| `TestIRRDiscoveryFailedCounted` | A PeeringDB failure counts `discovery-failed` once | |
| `TestDashboardUnknownStateReason`, `TestStateCellFilterDataWait`, `TestLookingGlassFilterDataWait`, `TestBridgeNeighborFilterDataWait` | Each reader of the reason prints or passes on the new value | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Wait from the peer's hold time | 1.5 to 30 seconds | hold 60 gives 30 | hold 1 and 2 are refused by the OPEN check | hold 61 and 65535 give 30 |
| Hold time 0 | 30 seconds | 0 gives 30 | N/A | N/A |
| Followed AS numbers | 0 to 4096 | 4096 | N/A | 4097 waits |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `filter-irr-peer-waits` | `test/plugin/` | A new peer starts when its list arrives, and its first routes are accepted | |
| `filter-irr-dynamic-waits` | `test/plugin/` | A listen-range member gets Ze's OPEN after its list is stored | |
| `filter-irr-peer-waits-unreachable` | `test/plugin/` | The peer stays down and says why; `session irr enabled false` starts it | |
| `filter-wire-peers-wait` | `test/plugin/` | A forked third-party filter makes its peers wait | |
| `irr-stale-list-doctor` | `test/plugin/` | A stale list used by BGP alone shows in `ze doctor` | |
| `filter-irr-dynamic-member`, `filter-irr-readmit`, `filter-irr-fail`, `filter-wire-irr-unresolved` | `test/plugin/` | Existing tests that rely on a session with no list. Each keeps what it proves under a running session whose list changes, or proves that the peer waits. An independent `ze-test-judge` judges each change | |
| `bgp-filter-irr-added-live`, `irr-restart-keeps-bgp-list` and the other IRR tests | `test/plugin/`, `test/reload/` | Behavior kept: run unchanged | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-filter-data-wait-frr` | `test/interop/scenarios/` | FRR | Configured and listen-range peers establish with a fast IRR server, connect again and establish with a slow one, and stay down with an unreachable one | |
| `bgp-filter-data-wait-bird` | `test/interop/scenarios/` | BIRD | The same three cases | |

## Subsystems changed

- `internal/component/bgp/reactor` - the wait before a dial and before Ze's OPEN, the notice, the reason, the finding and the gauge
- `internal/component/bgp/server` - the question to the plugin
- `internal/component/bgp/plugins/filter_irr` - the declaration, the answer, the notice, and the AS number of a waiting OPEN in the interest key
- `internal/plugins/irr` - the two gaps of goal 2
- `internal/component/plugin` - the declared field of a filter, which running plugin declared it, the question on the plugin connection, the new state reason
- `internal/component/config/yang/coreyang` - the list of state reasons `show bgp peer` documents
- `internal/core/bgp/events` - the notice that a peer may start
- `internal/core/ipc/yang` - the declared field in the plugin protocol model
- `pkg/plugin/rpc` - the declaration field and the messages
- `pkg/plugin/sdk` - the callback

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/core/ipc/yang/`: one boolean leaf on the filter declaration. No configuration leaf |
| YANG validation constraints | Yes | The leaf is a boolean; the refusal on an export-only filter is in the declaration check |
| YANG custom validators | N-A | No operator-written leaf |
| CLI commands/flags | N-A | No command is added |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | N-A | No configuration leaf is added |
| Functional test for new RPC/API | Yes | `test/plugin/filter-wire-peers-wait.ci` |
| Pipe completeness | N-A | The reason is a value of an existing field |
| Env var registration | N-A | None is added |
| Doctor check for runtime dependencies | N-A | No new file, socket, port or program |
| Doctor code per problem class | Yes | `doctor-bgp-peer-awaits-filter-data` in the reactor for a peer waiting over a minute; `doctor-irr-list-stale` in the `irr` plugin. Both run against the live daemon |
| Prometheus counters/metrics | Yes | `ze_peer_filter_data_wait` with label `peer`; `ze_irr_refresh_outcomes_total` with result `discovery-failed` |
| BGP family surface (new SAFI / capability / attribute) | N-A | None is added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/irr-bgp-import-filtering.md` |
| 2 | Config syntax changed? | No | No leaf changes |
| 3 | CLI command added/changed? | No | No command changes |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` where it lists the state reasons |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` if its `filter_irr` entry describes the first routes |
| 6 | Has a user guide page? | Yes | `docs/guide/irr-filtering.md`, `docs/guide/bgp-peering.md` for the reason |
| 7 | Wire format changed? | No | No BGP message changes |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/plugin-development/handlers.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4271.md`, the tests of the three Event 8 rows (Connect, Active and OpenConfirm), and the SendNOTIFICATIONwithoutOPEN attribute, which the summary does not mention today |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: the scenarios run the mock IRR and PeeringDB servers |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | The comparison lists IRR filtering, not the order it starts in |
| 12 | Internal architecture changed? | Yes | `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/behavior/fsm.md`, `docs/architecture/bgp/filter-irr.md`, `docs/architecture/irr-owner.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/monitoring.md`, `docs/plugin-development/metrics.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md` for the new event |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Listed by `./le spec citation anchors` once the files are known |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/irr-filtering.md`: examples that show a session up with its prefixes held |
| 18 | Does a page written only for the website cover this area? | Yes | `website/use-cases/route-server/index.md`, checked for what it says of a new member |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/irr-bgp-import-filtering.md`, `features/bgp-protocol.md` | The peer starts once its list is stored. The closure added the three wait tests and renewed the document review | 4, closure |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/irr-filtering.md`, `docs/guide/bgp-peering.md`, `docs/guide/monitoring.md`, `docs/guide/plugins.md`, `docs/guide/configuration.md` | The first routes, the new reason, the gauge, the metric result and the two doctor codes | 4, 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/route-server/index.md` | It did not say that a new member waits for its list | closure |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: the three pages were read for IRR filtering and session start; they list the filter and say nothing of when a session starts | nothing | - |
| Wiki (`../wiki/`) | `bgp-filter-irr.md`, `monitoring.md`, `external-plugins.md`, `feature-inventory.md` | `bgp-filter-irr.md` says a peer without its list has its routes rejected, which is now wrong. The others are silent | the next wiki sync |

## Design presentation

### What changes

A peer filtered by IRR comes up only once Ze holds its list. Until then the peer
is down and says why. Its first routes are then judged by the right list, so a
peer that cannot do Route Refresh loses nothing. A list that is already stored is
used at once, and a refresh that fails never touches a session: it shows as a
warning.

### Before and after

1. **A new configured peer, IRR server slow.** Before: the session comes up, every
   route is refused, then asked for again. After: Ze does not dial. `show bgp peer`
   shows `idle-hold`, `filter-data-wait`, and which AS-SET is being fetched. The
   session comes up when the list is stored.
2. **A new member of a listen range.** Before: the session comes up with every route
   refused. After: Ze reads the member's OPEN, fetches the list of that AS number,
   then answers.
3. **The list takes too long.** Before: not applicable. After: Ze closes the TCP
   connection after half the member's hold time, at most 30 seconds, with no error
   message. The fetch goes on, and the member's next attempt succeeds.
4. **IRR server down, nothing stored.** Before: the session is up with no route.
   After: the peer is down, `show bgp peer` and `ze doctor` say why, and
   `session irr enabled false` starts it unfiltered.
5. **A list that goes stale, used by BGP alone.** Before: only `show irr` says so.
   After: `ze doctor` warns too. A PeeringDB failure is also counted in Prometheus.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Establish, and hold the peer's routes inside Ze until the list arrives | Thomas ruled that the session does not start. It also needs memory for a full table per peer |
| Refuse the OPEN with a NOTIFICATION and let the peer retry | RFC 4486 asks a peer that receives "Connection Rejected" to damp its retries, so it could stay away long after the list is stored |
| Let the engine read the IRR store itself | The engine would name one feature. Another filter could not use it |
| Extend `validate-open` with a "wait" answer | It needs an OPEN, so a configured peer would dial first, and it accepts when a plugin does not answer |
| Send Ze's OPEN and withhold only the KEEPALIVE | The peer would have an OPEN whose hold time runs, and Ze would have promised a session it may not start |

### Documents departed from

none

### Choices for Thomas

None. He approved this design on 2026-12-22 ("Look good to me"), and set the
refresh rule of goal 2 the same day.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the declared field, the callback, the event and the reactor's subscriber, with a filter that always answers `ready`
   - Tests: `filter-wire-peers-wait`, `TestFilterDeclPeersWaitRefusedOnExportOnly`, `TestPeersWaitWithoutHandlerRefused`, `TestPeerReadyNoAnswerWaits`
   - Verify: the question reaches a compiled-in and a forked plugin, and the wiring tests of the wait itself fail
2. **Phase: Before the dial** -- the park, the notice, the repeated question, the reason
   - Tests: `TestPeerParkedBeforeDial`, `TestPeerParkedAsksAgain`, `TestStateReasonFilterDataWait`, the four reader tests
   - Verify: tests fail → implement → tests pass
3. **Phase: Before Ze's OPEN** -- the held session, the wait in the admission, its bound and its end
   - Tests: every other `TestPeerWait*` test
   - Verify: tests fail → implement → tests pass
4. **Phase: The filter's answer** -- readiness, the member record, the notice, the cap
   - Tests: `TestPeerReadyAnswers`, `TestPeerReadyRecordsMember`, `TestPeerReadyNamesOnlyReadyPeers`, `filter-irr-peer-waits`, `filter-irr-dynamic-waits`, `filter-irr-peer-waits-unreachable`
   - Verify: the functional tests pass, and the four existing tests that relied on a session with no list are changed and judged
5. **Phase: Goal 2, findings and metrics** -- the stale finding, the PeeringDB count, the finding and the gauge of a waiting peer
   - Tests: `TestIRRStaleFindingRaisedAndCleared`, `TestIRRDiscoveryFailedCounted`, `irr-stale-list-doctor`
   - Verify: tests fail → implement → tests pass
6. **Phase: Interop** -- both scenarios, after reading FRR 10.7.1 and BIRD 3.4.1
   - Tests: `bgp-filter-data-wait-frr`, `bgp-filter-data-wait-bird`
   - Verify: each goes red with the wait removed, then green

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | The OPEN checks run before the wait; the close after a long wait sends no NOTIFICATION; every path into Established asks the waiting filters once more, and an Established session is never asked again |
| Naming | `peers-wait`, `peer-ready`, `peer-readiness-changed`, `filter-data-wait` are spelled the same on every surface |
| Data flow | No engine package names IRR, and the filter fetches nothing |
| Operator errors and doctor codes | The reason names the AS-SET, what the server did and the command that asks again; both doctor codes carry a fix |
| Rule: locks | The question, the wait and the notice never run under `r.mu` or `openMu` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| A configured peer waits | run `filter-irr-peer-waits` |
| A listen-range peer waits | run `filter-irr-dynamic-waits` |
| FRR and BIRD recover from a long wait | run both interop scenarios |
| No engine package names IRR | `git grep -il irr -- internal/component/bgp/reactor internal/component/bgp/server` lists no file this work added it to |
| A stale list and a PeeringDB failure warn | run `irr-stale-list-doctor` and `TestIRRDiscoveryFailedCounted` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The AS number of an OPEN enters the interest key only after every OPEN check passed |
| Resource exhaustion | Held connections count under `max-peers`, followed AS numbers under 4096, and every wait has a timer |
| Fail open | No answer, a bad answer or a stopped plugin never starts a peer |
| Leakage | The reason text carries no address of an internal server beyond what `show irr` shows |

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

- The peer's OPEN must be checked before the wait. Otherwise a peer with the wrong AS number would make Ze fetch a list and would learn of its error 30 seconds late.
- `update-delay` stays as it is. A waiting peer counts like any peer not yet up, and `max-delay` bounds it.
- Graceful restart needs nothing. A peer that waits is a peer that is down.
- During a live restore of the plugin the answer is `wait`, so no peer starts against lists that are about to change.
- The four existing tests that rely on a session with no list were found by their headers on 2026-12-22. The remaining IRR tests are checked when they run.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Reuse the DelayOpen states | A new FSM state | RFC 4271 already describes a connection whose OPEN is held, and strict BFD works after it |
| A wait timer beside the DelayOpen timer | Give the DelayOpen timer's expiry a second meaning | Event 12 sends an OPEN in RFC 4271, and it must keep doing only that |
| Wait inside the OPEN admission | Wait in each of the four OPEN paths | One place cannot be forgotten |
| A question, a notice and a 10-second repeat | A notice alone | A lost notice would leave a peer down for ever |
| Half the hold time, at most 30 seconds | A setting | The peer's own hold time says how long it will wait. Nothing needs configuring |
| Event 8 at the end of the wait | A NOTIFICATION | RFC 4271 asks for none in Connect and Active, and RFC 4486 asks a peer that receives "Connection Rejected" to damp its retries |
| One last question at the KEEPALIVE that would establish the session | Track every commit and withdrawn answer while the session comes up | One place on every path into Established, and no commit waits for a plugin |

## Known Limitations

- An empty answer for a set with nothing stored is asked again only after `system irr refresh-interval` (one hour by default), or by `update irr`. The reason text names the command. Asking a server every minute for a set it says is empty would load it for nothing.
- A peer in a listen range is held for at most 30 seconds per attempt. A fetch that takes longer is met on a later attempt.

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code: the
end of the wait (Event 8), the OPEN checks before it (Section 6.2), and the
answer to a held OPEN (Event 20).

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Section 8.2.2, Events 8 and 20 in Connect and Active | A peer with no waiting filter sends its OPEN at once. A waiting peer holds it, then sends OPEN and KEEPALIVE, or closes with no NOTIFICATION | `timer delay-open`, strict BFD, `session irr enabled false` | `TestPeerWaitExpiryIsAutomaticStop`, `TestPeerWaitEveryOpenPath` | the existing DelayOpen tests, `TestPeerWaitStrictBFD`, `filter-irr-peer-waits-unreachable` |
| RFC 4271 Section 8.2.2, Events 8 and 26 in OpenConfirm | A peer with no waiting filter establishes at its KEEPALIVE. A waiting peer restarts its HoldTimer, asks once more, then establishes or ends with a Cease and one more in ConnectRetryCounter | strict BFD hold-down | `TestPeerLastQuestion`, `TestPeerLastQuestionAfterCommit`, `TestPeerLastQuestionOnlyForWaitingFilters`, `TestSessionLastQuestionRestartsHoldTimer` | `TestPeerRecheckCountsHoldDownFromNewUp` |
| RFC 4271 Sections 6.2 and 8.2.2 | A bad OPEN gets its NOTIFICATION even before Ze sent an OPEN: Section 6.2 requires it, and Section 8.2.2 permits it with SendNOTIFICATIONwithoutOPEN, which Ze behaves as if set | none: Ze has no setting for the attribute | `TestPeerWaitBadOpenNotified` | none |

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
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/bgp/reactor/`, the same for each other directory of Subsystems changed, `./le test functional plugin` for the tests named above, `./le test integration` for the two scenarios, the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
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
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Implementation Summary

### What Was Implemented
- A filter plugin declares `peers-wait`. The engine asks it `peer-ready` before it dials, before it answers an OPEN, and once more at the KEEPALIVE that would establish the session.
- While the answer is "wait", the peer is down with the reason `filter-data-wait`. The plugin's notice `bgp:peer-readiness-changed` wakes it, and the engine asks again every 10 seconds.
- A held connection is closed with no NOTIFICATION after half the hold time of the peer's OPEN, at most 30 seconds.
- `bgp-filter-irr` answers from its stored lists and puts the AS number of a waiting OPEN in its interest key.
- `ze doctor` reports a peer that waits over a minute and an enforced stale list. Prometheus has the gauge `ze_peer_filter_data_wait` and the result `discovery-failed`.
- Commits: every commit from 4d9e9b1c17 to d16a540bd9 that carries `Spec-work: bgp-peer-waits-for-filter-data`, 22 in all.

### Bugs Found/Fixed
- A second connection that waited for its last answer survived a shutdown. Test: `TestPeerDisableEndsCandidateHoldingKeepalive`.
- The closure found no defect in the code. It fixed five documentation gaps, listed under Findings fixed.

### Documentation Updates
- By the work: the guide pages and `features/bgp-protocol.md` of the Public Pages table, `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `handlers.md` and `metrics.md`, `docs/plugin-overview.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/behavior/fsm.md`, `docs/architecture/bgp/filter-irr.md`, `docs/architecture/irr-owner.md`.
- By the closure: `features/irr-bgp-import-filtering.md`, `website/use-cases/route-server/index.md`, `plan/records/ruling-bgp-irr-list-before-session.md`, `docs/architecture/behavior/peer-lifecycle.md`, and the change fragment `website/changes/fragments/bgp-peer-waits-for-filter-data.md`.
- `./le doc check all` fails on one row, row 37 of the wiki command catalog. An uncommitted edit of another session to `internal/component/bgp/yang/ze-bgp-api.yang` causes it.
- Read and still right: `website/compare/bgp.md`, `website/compare/nos.md`, `website/developers/index.md`, `website/use-cases/igp-edge/index.md`, `website/use-cases/transit-edge-rpki/index.md`.
- Wiki pages behind until the next sync: `bgp-filter-irr.md` (wrong), `monitoring.md`, `external-plugins.md`, `feature-inventory.md` (silent).

### Deviations from Plan
- Commit 932fd85581 was made from whole files, so it also carries strict BFD work of another session. That work is not part of this spec and has no news in this fragment.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Commit 932fd85581 took whole files | Some of those files held another session's strict BFD edits | Reading the commit at closure | Recorded in Deviations |
| approach | Commit 932fd85581 moved the failed header read out of `Session.readFrame` | That made the audit row RFC8654-5-1 stale | Comparing the stale rows with the commits at closure | The session that owns the RFC review has the row |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Goal 1: a peer filtered by IRR does not start before its list is stored | Done | `internal/component/bgp/reactor/peer_readiness.go`, `internal/component/bgp/reactor/session_filter_wait.go`, `internal/component/bgp/plugins/filter_irr/readiness.go` | AC-1 to AC-11, AC-15 to AC-17 |
| Goal 2: a refresh that fails keeps the list and shows in `ze doctor` and Prometheus | Done | `internal/plugins/irr/doctor.go`, `internal/plugins/irr/owner.go` | AC-12 to AC-14 |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestPeerParkedBeforeDial`, `TestPeerParkedAsksAgain`, `filter-irr-peer-waits` | `Peer.awaitFilterData`, `parkForFilterData` |
| AC-2 | Done | `TestPeerWaitEveryOpenPath`, both interop scenarios | `openAdmission.advance`, `awaitFilterHold` |
| AC-3 | Done | `TestPeerWaitListenRange`, `TestPeerReadyRecordsMember`, `filter-irr-dynamic-waits` | `irrPlugin.answerPeerReady`, `askMember` |
| AC-4 | Done | `TestPeerWaitExpiryIsAutomaticStop`, both interop scenarios | `filterHoldBound`, `filterHoldExpired` |
| AC-5 | Done | `TestPeerReadyAnswers`, `irr-restart-keeps-bgp-list` | `irrSnapshot.readyUnder` |
| AC-6 | Done | `TestPeerReadyReasonSaysWhatTheServerDid`, `filter-irr-peer-waits-unreachable` | `irrPlugin.explainMissing` |
| AC-7 | Done | `TestPeerWaitBadOpenNotified` | `validateOpenLocked` runs before the wait |
| AC-8 | Done | `TestPeerRecheckLeavesEstablished`, `irr-first-add-readmits`, `filter-irr-dynamic-member-readmits` | `endUnfiltered` |
| AC-9 | Done | `TestPeerReadyNoAnswerWaits`, `TestDynamicPeerUndeclaredPluginWaits`, `TestFilterPeersWaitOutlivesTheProcess`, `filter-wire-peers-wait` | `Server.CallPeerReady` |
| AC-10 | Done | `TestPeerWaitTeardown`, `TestPeerDisableEndsHeldCandidate` | `shutDownHeldCandidate` |
| AC-11 | Done | `TestPeerWaitSecondConnectionReplaces` | `incoming_candidate.go` |
| AC-12 | Done | `TestStaleFindingBesideOverdue` | `owner.refreshSet` |
| AC-13 | Done | `TestIRRStaleFindingRaisedAndCleared`, `irr-stale-list-doctor` | `owner.staleFindings` |
| AC-14 | Done | `TestIRRDiscoveryFailedCounted` | `owner.discoverASN` |
| AC-15 | Done | `TestPeerReadyWaitsPastTheMemberCap` | `memberMax` |
| AC-16 | Done | `TestPeerAwaitsFilterDataFinding`, `TestPeerAwaitsFilterDataFindingSpansConnections`, `TestPeerFilterDataWaitGauge` | `filterWaitFinding` |
| AC-17 | Done | `TestPeerLastQuestion`, `TestPeerLastQuestionAfterCommit`, `TestSessionLastQuestionRestartsHoldTimer` | `holdKeepaliveForFilterLocked`, `recheckSession` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| The reactor tests of the unit table | Done | `peer_readiness_test.go`, `peer_wait_test.go`, `peer_filter_recheck_test.go`, `peer_filter_last_question_test.go`, `peer_filter_wait_report_test.go` in `internal/component/bgp/reactor/` | 20 of 20 under race |
| The filter tests | Done | `internal/component/bgp/plugins/filter_irr/readiness_test.go` | green |
| The `irr` plugin tests | Done | `internal/plugins/irr/stale_finding_test.go` | the evidence file names no run of this package, so its run is owed before commit A |
| The declaration, SDK and server tests | Done | `internal/component/plugin/registry/filter_declaration_test.go`, `pkg/plugin/sdk/peer_ready_test.go`, `internal/component/bgp/server/peer_ready_test.go` | green |
| The four reader tests | Done | `model_dashboard_test.go`, `state_cell_test.go`, `internal/component/lg/handler_api_test.go`, `bridge_show_neighbor_test.go` | the evidence file names no run of `plugins/cmd/peer`, so its run is owed before commit A |
| The functional tests | Done | `test/plugin/`, `test/reload/` | seven passed 80 of 80 under load |
| The two interop scenarios | Done | `test/interop/scenarios/bgp-filter-data-wait-frr`, `bgp-filter-data-wait-bird` | green, and red with the wait removed |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The ten directories of Subsystems changed | Done | Each has a change in the commits |

### Audit Summary
- **Total items:** 17 criteria, 2 goals, 5 user stories
- **Done:** all
- **Partial:** none
- **Skipped:** none
- **Changed:** one, in Deviations

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A peer filtered by IRR starts only once its list is stored | interop | `bgp-filter-data-wait-frr` green in 2m48s and `bgp-filter-data-wait-bird` in 2m9s. With the wait removed both fail with "ze sent <peer> a BGP message of type 1 ..., before its list was stored" |
| The same, inside Ze | functional | `filter-irr-peer-waits`, `filter-irr-dynamic-waits` and `filter-wire-peers-wait` pass 80 of 80 under load and fail with the wait removed |
| A failed refresh keeps the list and shows | functional and unit | `irr-stale-list-doctor` fails with the finding removed. `TestIRRDiscoveryFailedCounted` covers the counter |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | every in-scope item is done | none |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-peer-waits-for-filter-data-5050f968-e0f5-4d40-a840-6100bf850d77.md` |
| `./le spec review check` | clean over the files whose working copy equals HEAD; the 16 that other sessions are editing are pinned at their HEAD content |
| Rounds | 1 |
| Reviewer lenses used | logic and locks, wiring, security, style, design documents, spec completeness. One closing agent that did not write the work read the commits |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | The ruling still said "Not implemented" | `plan/records/ruling-bgp-irr-list-before-session.md` | closure edit |
| doc-2 | ISSUE | The feature declaration named none of the wait tests | `features/irr-bgp-import-filtering.md` | closure edit |
| doc-3 | ISSUE | The route-server page was silent about a new member's wait | `website/use-cases/route-server/index.md` | closure edit |
| doc-4 | ISSUE | A lasting page cited this spec by path, which commit B removes | `docs/architecture/behavior/peer-lifecycle.md` | closure edit |
| spec-1 | ISSUE | The spec had no Public Pages table and the work had no change fragment | this spec, `website/changes/fragments/` | closure edit |

NOTE, not fixed: many tests of this work carry a `MUTATION:` comment that names a break nobody ran. The reds that were observed are the four overlay builds, the removed-wait interop runs, the expiry test and four `./le rfc record` runs.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/filter-irr-peer-waits.ci` | Yes | `ls -l`: 3.3K |
| `test/plugin/filter-irr-peer-waits-unreachable.ci` | Yes | `ls -l`: 5.0K |
| `test/plugin/filter-irr-dynamic-waits.ci` | Yes | `ls -l`: 2.9K |
| `test/plugin/filter-wire-peers-wait.ci` | Yes | `ls -l`: 6.4K |
| `test/plugin/irr-stale-list-doctor.ci` | Yes | `ls -l`: 2.1K |
| `test/plugin/filter-irr-dynamic-member-readmits.ci` | Yes | `git diff --diff-filter=A` lists it |
| `test/reload/irr-first-add-readmits.ci` | Yes | `ls -l`: 4.0K |
| `test/interop/scenarios/bgp-filter-data-wait-frr/`, `bgp-filter-data-wait-bird/` | Yes | `git ls-files` lists five and four files |
| `peer_readiness.go`, `peer_filter_recheck.go`, `session_filter_wait.go` in the reactor, `peer_ready.go` in `bgp/server`, `plugin/server` and `pkg/plugin/rpc`, `readiness.go` and `peer_waits.go` in `filter_irr` | Yes | `git diff --diff-filter=A` lists each |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | parks before the dial | grep finds `TestPeerParkedBeforeDial` in `peer_readiness_test.go`; functional red with the wait removed |
| AC-2 | every OPEN path waits | grep finds `TestPeerWaitEveryOpenPath` in `peer_wait_test.go`, four paths |
| AC-3 | a listen-range member waits | grep finds `TestPeerWaitListenRange` in `peer_wait_test.go`; functional red with the wait removed |
| AC-4 | silent close at the bound | `TestPeerWaitExpiryIsAutomaticStop` covers holds 0, 3, 60, 61 and 65535, and was seen red |
| AC-5 | a stored list is enough | grep finds `TestPeerReadyAnswers` in `readiness_test.go` |
| AC-6 | the reason says what the server did | grep finds `TestPeerReadyReasonSaysWhatTheServerDid` in `readiness_test.go` |
| AC-7 | a bad OPEN is refused at once | `TestPeerWaitBadOpenNotified` compares the exact NOTIFICATION bytes |
| AC-8 | a running session stays up | grep finds `TestPeerRecheckLeavesEstablished` in `peer_filter_recheck_test.go` |
| AC-9 | silence means wait | grep finds `TestPeerReadyNoAnswerWaits` in `internal/component/bgp/server/peer_ready_test.go` |
| AC-10 | no wait outlives its peer | grep finds `TestPeerWaitTeardown` in `peer_wait_test.go` and `TestPeerDisableEndsHeldCandidate` in `peer_filter_recheck_test.go` |
| AC-11 | the newer connection is kept | grep finds `TestPeerWaitSecondConnectionReplaces` in `peer_wait_test.go` |
| AC-12 | an unanswered refresh only warns | grep finds `TestStaleFindingBesideOverdue` in `stale_finding_test.go` |
| AC-13 | the stale list is a finding | read `owner.staleFindings`; functional red with the finding removed |
| AC-14 | `discovery-failed` is counted | read `owner.discoverASN`, which calls `countOutcome(outcomeDiscoveryFailed)` |
| AC-15 | member 4097 waits | read `memberMax`, 4096; grep finds `TestPeerReadyWaitsPastTheMemberCap` |
| AC-16 | finding and gauge | grep finds both tests in `peer_filter_wait_report_test.go` |
| AC-17 | the last question | grep finds both tests in `peer_filter_last_question_test.go` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Configured peer, no stored list, and the stored-dataset notice | `test/plugin/filter-irr-peer-waits.ci` | Yes: red with the wait removed |
| OPEN from a listen-range peer | `test/plugin/filter-irr-dynamic-waits.ci` | Yes: red with the wait removed |
| External filter that declares `peers-wait` | `test/plugin/filter-wire-peers-wait.ci` | Yes: a forked plugin, red with the wait removed |
| A due refresh with an empty answer | `test/plugin/irr-stale-list-doctor.ci` | Yes: red with the finding removed |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | both interop scenarios green |
| A-2 | confirmed | `TestPeerWaitEveryOpenPath` |
| A-3 | confirmed | `TestPeerWaitPeerLeavesDuringWait` |
| A-4 | confirmed | `TestPeerWaitExpiryIsAutomaticStop` |
| A-5 | confirmed | the four reader tests |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 1, 6, 17: feature and guide pages | `irrPlugin.answerPeerReady`, `Peer.awaitFilterData` | Yes |
| 4, 14: the reason, the gauge, the metric result | `filter-data-wait` in `types_bgp.go`, `outcomeDiscoveryFailed` in `metrics.go` | Yes |
| 5, 8, 15: plugin protocol, event and inventory | `pkg/plugin/rpc/peer_ready.go`, `bgpevents.EventPeerReadinessChanged` | Yes |
| 9: RFC 4271 summary | the Event 8 and SendNOTIFICATIONwithoutOPEN rows | Yes |
| 10, 12: interop and architecture pages | `prepare_registry_servers.go`, `session_filter_wait.go` | Yes |
| 18: website-only page | `Peer.awaitFilterData`, `Peer.holdsForFilterData` | Yes |
| 2, 3, 7, 13: No | the commits add no configuration leaf, command, BGP wire format or route metadata key | Yes |
| 11: No | the comparison pages say nothing of when a session starts | Yes |
