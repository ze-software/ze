# API Architecture

> **ARCHITECTURE:** API programs own ALL RIB data and logic.
> The Ze engine is a minimal BGP speaker - no RIB, no best-path, no policy.
> See `docs/architecture/rib-transition.md` for the full architecture.

## Implementation Status

| Feature | Status | Code Location |
|---------|--------|---------------|
| Process management | ✅ Done | `internal/component/plugin/process/process.go` |
| Backpressure (1000/100) | ✅ Done | `internal/component/plugin/process/process.go` |
| Respawn limits (5/60s) | ✅ Done | `internal/component/plugin/process/process.go` |
| Command dispatch | ✅ Done | `internal/component/plugin/dispatch/command.go`, `internal/component/plugin/server/dispatch.go` |
| YANG API schema | ✅ Done | `internal/component/bgp/yang/`, `internal/core/ipc/yang/`, `internal/component/bgp/plugins/rib/yang/` |
| Plugin commands | ✅ Done | `internal/component/plugin/registration.go`, `internal/component/plugin/server/server.go` |
| Route injection | ✅ Done | `internal/component/bgp/plugins/rib/` |
| BGP cache commands | ✅ Done | `internal/component/plugin/server/subsystem.go` |
| Session sync | ✅ Done | `internal/component/plugin/server/session.go` |
| JSON/text encoding | ✅ Done | `internal/component/bgp/format/json.go` |
| RR plugin | ✅ Done | `internal/component/bgp/plugins/rs/` |
| RIB plugin | ✅ Done | `internal/component/bgp/plugins/rib/` |
| Adj-RIB-In plugin | ✅ Done | `internal/component/bgp/plugins/adj_rib_in/` |
| Shared BGP types | ✅ Done | `internal/component/bgp/` |
| borr/eorr markers | ✅ Done | RFC 7313 full support |
| Peer-to-process delivery index | ✅ Done | `internal/component/plugin/busgraph/delivery_graph.go` |
| Send permission per peer | ✅ Done | `internal/component/bgp/reactor/send_permission.go` |
<!-- source: internal/component/plugin/server/server.go -- Server -->
<!-- source: internal/component/plugin/process/process.go -- Process -->

---

## Command parameter values

REST, gRPC and MCP preserve an explicitly supplied empty string. The shared
command writer quotes it as one empty token, distinct from an omitted argument.
The command model then accepts or refuses that value. HTML forms omit blank
optional controls before command composition. REST and gRPC retain their existing
refusal of whitespace in parameter keys and values.
The shared API engine resolves structured parameters against one current
command declaration before authorization and dispatch. A structured flag value
of `false` omits that flag; it never becomes the words `force false`, which
would enable a presence-only flag. Ordinary boolean data remains a value.
Existing raw command text is retained, including terminal, declared ancestor
and implicit selectors, while extra parameters form a keyword suffix of the
command part: on a line with a pipe chain they are written before the first
pipe, so the chain stays the one the caller typed and the dispatcher applies
it to the answer. The optional ordered `pipe` list of REST execute and of the
gRPC `CommandRequest` is written after them, and after the typed chain, each
name judged against the command's pipe operations
(`docs/architecture/api/commands.md`); the authorizer and the accounting
record see the whole line, list included.
Declaration matching reuses the dispatcher's matcher with its original typed
definitions. The API's private definitions are excluded from JSON metadata.
<!-- source: internal/component/api/invocation.go -- prepareCommand, buildInvocation -->
<!-- source: internal/component/command/invocation_match.go -- MatchInvocationPath -->
<!-- source: internal/component/command/invocation_flags.go -- NormalizeInvocationFlags -->
<!-- source: internal/component/command/arguments.go -- WriteInvocation -->
<!-- source: internal/component/api/requests.go -- ValidateParams -->
<!-- source: internal/component/api/rest/convert.go -- fromRESTExecuteRequest -->
<!-- source: internal/component/api/grpc/convert.go -- fromProtoExecuteRequest, fromProtoStreamRequest -->
<!-- source: internal/component/mcp/tools.go -- generatedCommand -->
<!-- source: internal/component/web/handler_admin.go -- commandArguments -->

## TL;DR (Read This First)

| Concept | Description |
|---------|-------------|
| **Engine Role** | FSM, parsing, wire I/O, BGP cache |
| **API Role** | RIB storage, policy, best-path, GR state |
| **Communication** | YANG RPC wire format (`#<id> <verb> [json]`) with JSON events and DirectBridge for in-process hot paths |
| **Key Types** | `Server`, `Client`, `Process`, `Dispatcher` |
| **RIB** | Owned by API program (use `internal/component/bgp/rib/` as reference) |
| **Polyglot** | API programs can be Go, Python, Rust, etc. |
| **Cache Control** | API controls cache via `bgp cache` commands |
| **Who gets what** | Compiled bus filters per participant. Every participant registers what it sends and receives (running by default with nothing written); operators narrow or redirect via `bus { ... }` on the participant or under `bus { endpoint | participant }` |

**When to read full doc:** Writing API programs, understanding engine/API split.

---

## RIB Ownership

**API programs own all RIB data and logic.** The engine is a minimal BGP speaker.

### Engine Responsibilities

| Component | Description |
|-----------|-------------|
| FSM | Per-peer state machine (Connect, OpenSent, etc.) |
| Parsing | Parse on demand (for API output) |
| Wire I/O | Read/write BGP messages |
| Capabilities | Negotiate with peers |
| BGP Cache | Store wire bytes, lifetime controlled by API via `bgp cache` commands |

### API Program Responsibilities

| Component | Description |
|-----------|-------------|
| RIB | Route storage (use `internal/component/bgp/rib/` as reference) |
| Pool | Attribute deduplication (see `POOL_ARCHITECTURE.md`) |
| Policy | Import/export filters, route manipulation |
| Best-path | Selection algorithm (if needed) |
| GR/RR | Graceful restart, route refresh handling |
| Cache Control | Retain/release/expire via `bgp cache retain/release/expire <id>` commands |

### Wire Bytes in Events

Engine sends wire bytes to API in IPC Protocol format (when `format full` is configured):

```json
{
  "type": "bgp",
  "bgp": {
    "type": "update",
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "update": {
      "message": {"id": 123, "direction": "received"},
      "attr": {"origin": "igp", "as-path": [65001]},
      "nlri": {"ipv4/unicast": [{"action": "add", "next-hop": "10.0.0.1", "nlri": ["10.0.0.0/24"]}]},
      "raw": {
        "attr": "40010100400200040001fde8",
        "nlri": {"ipv4/unicast": "180a0000"},
        "withdrawn": {}
      }
    }
  }
}
```

API decodes and stores in pool for deduplication.
<!-- source: internal/component/bgp/format/text_human.go -- appendFilterResultText -->

### BGP Cache Control (✅ IMPLEMENTED)

API controls cache lifetime via `bgp cache` commands:

```
bgp cache retain 123    # Keep until released
bgp cache release 123   # Allow eviction
bgp cache expire 123    # Remove immediately
bgp cache list          # List cached msg-ids
send bgp !10.0.0.1 cached 123  # Forward to all except source
```

---

## Message Bus and Participant Wiring

### The model

```
Participant = any party on the bus, named by its configuration path
              (/bgp/peer/<name>, /bgp/group/<group>, /network/instance/<vrf>/bgp/peer/<name>,
               /network/instance/<vrf>/bgp/group/<group>, /bgp/route-server, /bus/endpoint/<name>)
Filter      = one compiled filter per participant combining its registration,
              its own bus { } block, and any central bus { endpoint | participant } block
```

Everything that takes part in the bus is a participant: a BGP peer, a BGP group,
a compiled-in plugin, a third-party external program, or an ExaBGP script.
Events and commands are one thing: messages in a namespace (`bgp:state`,
`bgp:update`, `system-rib:route-install`, `"cli:show bgp"`), each carrying
content and tags with a mandatory bus-stamped `sender` tag.

A participant registers what it sends and receives at compile time
(`registry.Registration`) or Stage 1 (`declare-registration`). With nothing
written by the operator, what the participants registered is what runs. The
operator narrows or redirects traffic through a direction-grouped `bus { }`
block on the participant's own configuration, inside `bus { endpoint <name> }`,
or centrally in `bus { participant <path> }`:

| Direction | Fields | Meaning |
|-----------|--------|---------|
| Inbound | `receive { allow; from; message <name> { from; tag; } }` | which message names, senders, and tag values this participant accepts (`none` means nothing/nobody; absent `allow` means all declared; absent `from` means everybody) |
| Outbound | `send { allow; to; message <name> { to; tag; } }` | which message names, destinations, and tag values this participant may emit (`none` means nothing/nobody; a written `to` list replaces the registered destinations whole) |

Every message is judged at the bus when received from its sender against both
participants' compiled filters (sender declared + send allow-list + `send > to`
+ receiver declared + receive allow-list + `receive > from` + inbound/outbound
tag filters). Writing conflicting rules for the same participant in its own
section and in the central `bus` section, or writing a per-message `to`/`from`
for a message excluded by the same direction's allow-list, is refused at commit
naming both lines.

A plugin with bus scope receives its compiled projection at Stage 2. Before
post-startup, the server checks the receipt from that same process and
connection against the installed graph. If resolved targets or other rules
changed, it sends the new projection and waits for the plugin to apply it.
Further changes use the same per-connection delivery order. Peer startup and
other plugins proceed independently.
<!-- source: internal/component/plugin/server/participant_filter_delivery.go -- configureParticipantFilter, settleParticipantFilter -->

A plugin whose registration declares several participant nodes hosts those
participants and is no endpoint itself: BGP declares its peers and groups, and
they are the participants. Such a plugin has no projection of its own, so
Stage 2 hands it none and post-startup expects none. Its registration decides
this, not the namespace of the installed graph alone: the compiled-in
registration, or for an external program the participant nodes of its Stage 1
declaration. That namespace is empty until the host publishes its first
graph, which its own Stage 2 configure triggers. The plugin a published
namespace is named after is left out as well, whatever it declares. A plugin
that declares one node is the singleton participant at that path, and a
plugin that declares none is the endpoint `/bus/endpoint/<name>`.

Until the host publishes, its participants are not in the graph, so a
reception of a message only they send compiles dormant ("no sender registered
for message"), as it does while the host has no participant configured. No
participant exists to send it, and the host itself sends nothing as an
endpoint. The host's first publication adds its participants as senders, and
the push that follows each publication (`enqueueParticipantFilterPush`) hands
every running receiver its new scope.
<!-- source: internal/component/plugin/server/delivery_graph.go -- busEndpointInputs, hostsParticipants, singletonParticipantPath -->
<!-- source: internal/component/plugin/busgraph/bus_filter.go -- recordDormantReception -->
<!-- source: internal/component/plugin/server/participant_filter_delivery.go -- enqueueParticipantFilterPush -->

Peer-output ownership can be declared separately from bus filters.
`DisseminationDecl` names an event namespace, an opaque role and the source
receive and destination receive/send sets one process needs. The bus itself
performs no exclusive-role arbitration: forwarders limit themselves by session
type (`bgp-rs` serves `rs-client` peers per RFC 7947; `bgp-rr` targets internal
peers per RFC 4456). `DeliveryGraph.ResolveDisseminationOwner` evaluates
eligibility against the compiled bus filters of the same configured endpoint.
Each participant's `bus { endpoint <name> }` or `bus { participant <path> }`
entry may also carry a `rib { to enable|disable; from enable|disable; }` block
(default `enable` for both directions; forbidden on BGP nodes themselves):

- `rib to disable` on a peer removes the ordinary dissemination role holder's
  source-only reception (`bgp:update` received) while keeping `bgp:state`,
  `bgp:refresh`, and `bgp:update` sent intact, and without cutting explicit
  role claimants or other subscribed endpoints. `ValidateDisseminationBindings`
  treats `rib to disable` on a node as a stated opt-out of the source half for
  the ordinary role holder (passing over the "no complete source" and
  "incomplete source grants" refusals on that node while still refusing
  narrowed bus rules without `rib to disable` and explicit role claimants).
- `rib from disable` on a peer causes ordinary owner resolution to answer none
  while preserving any explicit role claimant; on an endpoint it blocks
  messages whose sender holds the ordinary dissemination role while keeping
  messages from peers and explicit claimants.
- `DeliveryPeer.SourceOnly` lets dynamic-group template nodes sit in the live
  published `DeliveryGraph` as dissemination sources without becoming live
  delivery targets, so load, reload, process-start validation, and live owner
  resolution (`ResolveDisseminationOwnerWithRIB`,
  `ResolveDisseminationOwnersWithRIB`) walk one node set.

A feature's required relationships are declared and checked against the compiled
filters at validate, commit, reload, and start; an override that removes a
required relationship (such as cutting `bgp-rib` from a peer when `redistribute`
imports BGP, FlowSpec authorization, or explicit `aigp` requires it) is refused
with the completing bus line.

A peer that sends an endpoint some messages of its dissemination role and not
all of them is refused too ("incomplete destination grants", "incomplete source
grants"). A `send > to` list written for one message does that. With
`message bgp:update { to [ /bus/endpoint/bgp-rs ]; }` a peer still sends
`bgp:state` and `bgp:refresh` to `bgp-rib`. Such a list on a route-server client
keeps the UPDATEs from `bgp-adj-rib-in` as well, so one commit prints two
refusals, the other one for peer-up replay. The lines of both make the
configuration load. Validation and commit find the `to`, `from` or `allow` list
at fault, name the missing messages and the block that holds the list, and print
the editor lines that mend it. When no such list is at fault
(a tag filter, for example), or when a running endpoint declares its role at
Stage 1, the fix names the endpoint's own allow lists. One refusal names every
such peer, and gives each fix line once. A `to` list for all
messages that omits `bgp-rib` is not refused: that peer does not use the
endpoint at all.
<!-- source: internal/component/bgp/config/dissemination.go -- withListFixes -->
<!-- source: internal/component/plugin/busgraph/dissemination_validate.go -- DisseminationGrantError, peerOptedOutOfProcessKey -->
<!-- source: internal/component/plugin/busgraph/bus_filter_rib.go -- ordinarySourceOnlyDirections, isOrdinaryDisseminationHolder, resolveRIBFromLayers -->
<!-- source: internal/component/plugin/busgraph/dissemination_validate.go -- ValidateDisseminationBindings, validateDisseminationProcess -->
<!-- source: internal/component/bgp/config/dissemination.go -- validateDisseminationOnGraph -->
<!-- source: internal/component/bgp/config/bus_requirements.go -- validateBGPBusRequirements -->
<!-- source: internal/component/bgp/config/peers.go -- peersAndDynamicGroups -->
<!-- source: pkg/plugin/rpc/dissemination.go -- DisseminationDecl -->
<!-- source: internal/component/plugin/busgraph/dissemination.go -- DisseminationOwner, ResolveDisseminationOwner -->
<!-- source: internal/component/plugin/server/dissemination.go -- ResolveDisseminationOwnerWithRIB, ResolveDisseminationOwnersWithRIB, disseminationForPlugin -->
<!-- source: internal/component/bgp/reactor/delivery_graph.go -- deliveryPeersFromSettings -->

The selected writer reads an immutable dissemination snapshot from the exact
destination peer's forwarding facts. It records the session and configured
owner, resolved from the complete declared grants at a lifecycle boundary.
The final writer rechecks the authenticated process incarnation and that same
publication, without consulting the process manager under the socket lock.
Rebuilding interface or next-hop facts preserves that publication when the
exact peer, session and resolved owner class still match and all required
grants remain complete. A BGP-section reload that reads no dynamic groups
includes the retained group templates when checking source eligibility; each
template has its own graph node before a remote endpoint exists.
Cold role resolution keeps each original peer node, including peers with the
same address and different TCP ports. The role graph over the published node
set is compiled once per input generation (the published delivery graph, the
central bus configuration and the endpoint declarations, compared by content)
and shared by every per-peer resolution: callers of one generation wait on its
one compile, and a caller of another generation compiles without waiting
behind it. A destination that is exactly one published node, a reload
candidate equal to its published node included, reads the shared graph under
its own label, so a session reaching Established costs a lookup, not a
compile. A destination that is not (an unpublished dynamic peer, a candidate
or peer whose settings differ from its published node, a template, peers
sharing an address whose shared secondary path the published set strips)
compiles an isolated graph of its own. Both answer the same, except for
siblings of one group carrying different group bus blocks, where the build
takes the first sibling's: the shared graph keeps the published order, so its
answer is the live graph's. A refusal names the peer by its name, else its bus
path. A changed effective owner joins the
existing session-restart decision even when the raw grant lists stay equal.
Per-peer config operations cache the pure candidate population, including dynamic
group sources, once per transaction. Each verify or apply resolves an isolated
copy against the current runtime declarations before classification. Running
settings are compared using the owner captured in their live forwarding snapshot;
a final-only edit therefore compares the same ownership authority on both sides.
Residual reconciliation operations run that same candidate ownership check before
import-relaxation preflight, matching whole-section verify and apply.
<!-- source: internal/component/bgp/reactor/dissemination_snapshot.go -- disseminationSnapshot, buildDisseminationSnapshot, resolveDisseminationSettings -->
<!-- source: internal/component/plugin/server/dissemination.go -- sharedRoleGraph, roleGraph, resolveIsolatedDisseminationOwner -->
<!-- source: internal/component/plugin/busgraph/dissemination.go -- DisseminationNodeIndex, peerDisplayNameKey -->
<!-- source: internal/component/bgp/reactor/operation_candidate.go -- operationCandidateSlot, copyOperationCandidate -->
<!-- source: internal/component/bgp/reactor/operation.go -- reloadCandidatePeer, swapPeerForOperation, verifyConfigOperation -->

State delivery projects that cached ordinary owner separately for each actual
recipient. `selected-destination` is true only for the complete ordinary owner,
and `destination-session` names the captured connection through UP, DOWN and
attachment after initial synchronization. A late DOWN cannot refer to whichever
connection currently occupies the peer's address. Typed and JSON delivery carry
the same values; an observer sharing an encoding does not share the owner's
cached state body.
The separate `ordinary-replay-owned` advisory reaches every state recipient on
UP when that captured connection has an ordinary owner. It stands auxiliary
automatic replay down without granting the observer selected-output authority.
<!-- source: internal/component/bgp/server/selected_state.go -- selectedStatePeer, selectedStateFormatKey -->
<!-- source: internal/component/bgp/reactor/peer_selected_state.go -- selectedStateDestination -->

Removing a complete source grant first publishes the changed attachment, then
revokes and joins that exact peer's leases held by the cached selecting-process
incarnation before the reload can acknowledge it. Other processes' retained
leases and unrelated source peers remain usable. This join runs outside the
peer and reactor locks.
<!-- source: internal/component/bgp/reactor/dissemination_revoke.go -- revokeRemovedSourceGrants -->

An original source receipt does not replace these permissions. Source-lease
acquisition checks the exact source Peer's resolved attachment and the live
process's declared source receive set. It reuses the complete-grant evaluator
on that one peer, so another peer at the same IP address and a different port
cannot supply a missing grant. The same configured process must hold the whole
set; another instance of the same plugin supplies no part of it. Acquire and
retain hold the exact Peer's attachment snapshot through the leaf authority
mutation. Releasing an existing owned lease remains allowed after its receive
grant is removed so cleanup can finish.
<!-- source: internal/component/plugin/server/dissemination_source.go -- CheckDisseminationSource -->
<!-- source: internal/component/bgp/reactor/source_lease.go -- sourceLeaseAdmission, sourceLeaseWithGrant -->

A refused send answers the process with an operator error naming the participant,
the refused message type and target peers, the reason the compiled bus filter
refused it, and a `fix:` line in bus syntax showing the `bus { send { ... } }`
or `bus { receive { ... } }` change that permits it.
<!-- source: internal/component/bgp/reactor/send_permission.go -- sendNotPermitted -->

### Owner ruling: registered defaults, overrides, and `| implied`

On 2026-11-23, Thomas superseded the earlier silence-by-default (`attach
process`) and named-flow designs with a single participant bus model:

1. **Registered defaults run when nothing is written.** Every participant
   registers what it sends and receives at compile time (`registry.Registration`)
   or Stage 1 (`declare-registration`). With nothing written by the operator,
   that registration is what runs; there is no default of silence.
2. **Overrides sit near the emitter or centrally in `bus { }`.** A `bus { }`
   grouping defined once by the bus module is augmented onto every registered
   participant node (`bgp { group }`, `bgp { peer }`, `bgp { route-server }`,
   and so on) and is available on `bus { endpoint <name> }` and
   `bus { participant <path> }`. `send > to` replaces registered destinations
   whole (`none` means nobody); `receive > from` limits senders (absent means
   everybody, `none` means nobody); `send > allow` and `receive > allow` narrow
   message names (absent means all declared, `none` means nothing).
3. **One display shows everything implied.** `show config running | implied`
   renders every registered default under `# implied by:` comments, places
   inline `# implied:` comments on modified lines, and shows beside each
   written list the defaults it replaced and the line that produced each
   effective entry.
4. **Feature requirements are checked, never silently widened.** An override
   that removes a relationship a configured feature requires is refused at
   commit naming the feature, the participant, and the completing bus line.
<!-- source: internal/component/bgp/config/bus_requirements.go -- validateBGPBusRequirements -->
<!-- source: internal/component/plugin/server/delivery_reconcile.go -- reconcileDelivery -->

### Configuration Syntax

```
# The program, declared once as a bus endpoint. One process runs, whatever
# number of peers exchange messages with it.
bus {
    endpoint looking-glass {
        external {
            run ./looking-glass.py;
        }
        encoding json;
        receive {
            allow [ bgp:update bgp:state ];
            from [ /bgp/peer/edge1 ];
            message bgp:update {
                tag direction [ received ];
            }
        }
        send {
            allow [ bgp:update ];
            to [ /bgp/peer/edge1 ];
        }
    }
}

# Or override from the participant's own section:
bgp {
    peer edge1 {
        connection { remote { ip 198.51.100.1; } }
        bus {
            send {
                to [ /bus/endpoint/looking-glass ];
            }
        }
    }
}
```

Messages are named in their subsystem namespace (`bgp:update`, `bgp:state`,
`bgp:refresh`, `bgp:raw`, `system-rib:route-install`, `"cli:show bgp"`).
Direction for BGP UPDATEs is carried as a tag (`tag direction [ received ]` or
`[ sent ]`) rather than a separate token name. Every list uses `none` for
"present and empty" (combining `none` with other entries is refused at commit).

### Groups and Dynamic Peers

A group's `bus` block reaches every peer that group produces, inherited per
item: a line a member writes (`send > to`, `receive > from`, `send > allow`,
`receive > allow`, or a `message <name>` / `tag <t>` entry) replaces the
group's line of that same item whole, while items the member omits continue to
come from its group. Four cases and one rule:

| The peer | What it gets |
|----------|--------------|
| A member that states no `bus` line for an item | its group's line for that item (or registered default if the group omits it) |
| A member that writes a line for an item | its own line, replacing the group's line for that item whole (`none` replaces it with nothing) |
| A peer created by a dynamic group | its group's `bus` block, plus any central `bus { participant /bgp/ip/<address> }` rule matching its remote address |
| A peer created at run time (`create bgp peer`) | any central `bus { participant <path> }` rule matching its path; for any `rib` direction no rule matches, its creator endpoint's `rib` line (or `enable` for an operator command). Its path is added to the effective send targets (target only, preserving `send > allow`, `rib`, and receive rules) of its creator and of each endpoint named at creation, ending when the peer is removed, and surfaced in `BuildImpliedParticipants` with the peer creation as its origin |

A dynamic member has no static peer stanza in config: ze creates the peer when
its connection arrives and applies its group's compiled filter plus any dormant
`/bgp/ip/<address>` rule accepted under a configured dynamic group's range.
<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- recordCreatedPeerSendGrants -->
<!-- source: internal/component/plugin/server/autoload_reasons.go -- BuildImpliedParticipants, resolveSendRuleOriginAndSource -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- buildDynamicPeerSettings -->
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree -->

### Feature Requirements (Replacing Derived Bindings)

Derived `ProcessBinding` entries are deleted. With nothing written by the
operator, `bgp-rib` and `redistribute-orchestrator` receive and send by their
own participant registrations, and `show config running | implied` makes those
registered defaults visible.

When an operator writes a `bus` override that removes a relationship a
configured feature requires, commit validation refuses it naming the feature,
the participant, and the completing bus line:

| Configured feature | Required relationship | Why |
|--------------------|-----------------------|-----|
| `redistribute` importing BGP (`import bgp` or any BGP-protocol source) | `bgp-rib` receives `bgp:update`, `bgp:state`, and `bgp:refresh` from the peer | the Loc-RIB is the redistribution source and reads peer UPDATEs through the bus (a peer with `rib { to disable; }` is refused, naming the `rib { to disable; }` line to remove) |
| `redistribute` with `destination bgp` | `redistribute-orchestrator` receives `bgp:state` and may send `bgp:update` to the peer | redistributed routes reach the peer's wire through the orchestrator |
| FlowSpec family | `bgp-rib` receives `bgp:update` and `bgp:state` from the peer, unless the peer opts out with `rib { to disable; }` | FlowSpec validation reads the Loc-RIB for peers that feed the RIB; peers with `rib { to disable; }` do not feed the RIB (so FlowSpec announcements from direct script endpoints remain allowed alongside them) |
| Explicit `aigp` | `bgp-rib` receives `bgp:update` and `bgp:state` from the peer | explicit AIGP selection reads the Loc-RIB (default iBGP AIGP without explicit `aigp` activates no requirement; a peer with `rib { to disable; }` is refused, naming the `rib { to disable; }` line to remove) |
| Peer import/export filter chain holding a plugin's filter member | that filter owner receives `bgp:state` from the peer | the plugin needs `bgp:state` (including `removed`) to free per-peer filter state; Ze never silently widens an operator's `bus` override to add it |
| Peer-up replay (`bgp-rs` or `bgp-rr`, found by the `bgp-peer-up-replay` claim) | the store that replay reads (`bgp-adj-rib-in`, found by the command it serves) receives `bgp:update`, and `bgp:state` when the owner does, from each peer whose UPDATEs the replay needs (`Registration.ReplaySourceScope`) | a new client is sent the routes the store holds and no others, and the store drops a source's routes on its down event |

<!-- source: internal/component/bgp/config/bus_requirement_replay.go -- checkReplayStoreRequirements -->
<!-- source: internal/component/bgp/config/bus_requirements.go -- validateBGPBusRequirements -->
<!-- source: internal/component/plugin/server/delivery_reconcile.go -- edgeDisagreements -->

Peer-removal delivery to OPEN validators (`wants-validate-open`) is likewise a
registered reception governed by the compiled bus filter rather than a bypass
around it. It appears in `show event delivery` with origin `registered`, and is
excluded if the operator's `receive > allow` omits it.
<!-- source: internal/component/bgp/server/validate.go -- askOpenValidators -->
<!-- source: internal/component/bgp/server/events.go -- onPeerStateChange -->

### Key Differences from ExaBGP

| Aspect | ExaBGP | Ze |
|--------|--------|-------|
| Keyword | `neighbor {` | `peer {` |
| Wiring | `api { processes [foo]; }` | Registered participant defaults; overrides via `bus { endpoint foo { ... } }` or `bgp { peer ... { bus { ... } } }` |
| Direction | `receive { parsed; packets; }` | Direction tag on `bgp:update`: `message bgp:update { tag direction [ received ]; }` |
| Output syntax | `neighbor X announce route ...` | `update text nlri ...` or `update text mp <family> ...` |

### Data Flow: Config to Delivery

```
the config document (bus { } + participant bus { } blocks) + participant registrations
        │
        ▼ ResolveBGPTree + CompileBus: per-item group inheritance, conflict check, one filter per participant
PeerSettings.Bus + CompiledBus
        │
        ▼ deliveryPeersFromSettings -> BuildDeliveryGraph
Server.UpdateDeliveryGraph -> DeliveryGraph, swapped under one atomic pointer
        │
        ▼ Server.PeerScopedProcs
the peer-scoped delivery sites in bgp/server/events.go
```

The reactor pushes a new index after every peer change: `AddPeer`,
`createDynamicPeer`, `completeRemovals`, the end of a journaled config apply,
and once inside `StartWithContext` before any peer starts. `completeRemovals`
finishes every removal (`delete bgp peer`, a dynamic member the reactor drops,
a reload's removal, the undo of a reload's add). While holding the removal
lock, it captures the actual state recipients, the removed session's identity
and the delivery graph's role permissions. It then releases the lock, sends
the Cease and delivers `down` with reason `removed` to that captured set,
in reverse dependency order. A concurrent peer change may publish another
graph while Cease blocks; it cannot erase the old recipients or grant the
removed lifetime to a replacement at the same address. The completed removal
publishes the current peer set afterward. A reader takes a pointer snapshot,
so no reader sees a half-built index.

The locked removal also joins that Peer's protocol capture inputs before a
replacement can be added. Session factories recheck exact Peer membership
when they register capture, under the same reactor lock; a factory that was
still constructing its input cannot retain the removed lifetime afterward.
<!-- source: internal/component/bgp/reactor/peer_removal.go -- removalLocked -->
<!-- source: internal/component/bgp/reactor/capture_pending.go -- prepareSessionCapture -->

The lookup is one index read and it allocates nothing per event. It replaced a
scan of every process and every subscription on every delivered message.
`DeliveryGraph` keys `peers`, `sourceOnlyPeers`, and `pathToAddr` by
`peerKey{instance, addr}` so identical peer IP addresses in `default` and named
VRFs never collide, and recognizes both top-level (`/bgp/peer/<name>`,
`/bgp/group/<g>/peer/<name>`) and VRF (`/network/instance/<vrf>/bgp/peer/<name>`,
`/network/instance/<vrf>/bgp/group/<g>/peer/<name>`) participant paths.
`Dissemination` likewise resolves peers by `peerKey{instance, addr}` and
restricts source/destination matching strictly to the same `network-instance`
while keeping `roleGraph` compiled once per input generation and
`DisseminationProcess.Name` single-name. For a VRF-pinned external endpoint
(`bus { endpoint <name> { network-instance <vrf>; external { ... } } }`),
`BusParticipantInput.NetworkInstance` / `CompiledParticipantFilter.NetworkInstance`
restricts outbound event delivery strictly to `<vrf>` and
`RecipientOmitInstance` signals `omitInstance = true` to event formatting.
<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- DeliveryGraph, peerKey, EndpointNetworkInstance, RecipientOmitInstance -->
<!-- source: internal/component/plugin/server/delivery_graph.go -- PeerScopedProcs -->
<!-- source: internal/component/plugin/server/dissemination.go -- roleGraph, sharedRoleGraph -->
<!-- source: internal/component/plugin/busgraph/dissemination.go -- ResolveDisseminationOwner -->
<!-- source: internal/component/plugin/busgraph/bus_filter.go -- BusParticipantInput, CompiledParticipantFilter -->
<!-- source: internal/component/bgp/reactor/delivery_graph.go -- deliveryPeersFromSettings, publishDeliveryGraphLocked -->
<!-- source: internal/component/bgp/reactor/peer_removal.go -- completeRemovals, removalLocked -->

The outbound half is enforced at the bus when a message or engine operation
arrives from a participant: each destination peer is checked against the
sender's and destination's compiled bus filters (`DeliveryGraph.MaySend`). A
peer the command names and the compiled filter refuses is dropped and reported.
A command whose every peer refuses fails. Both halves read the same compiled
filter, so `show event delivery` and `show config running | implied` cannot
disagree with what the daemon does.

Ten commands reach a peer's wire and every one applies that check, but they do
not all get there the same way, and reading "the selector resolver" as the whole
guard is what left four of them open until the review that found it. Six resolve
their peers through `getMatchingPeersSel`: announce, withdraw, End-of-RIB,
commit, route refresh and soft clear. Four do not. `send bgp <sel> cached <id>`
matches its selector inside `ForwardUpdate`; the `forward-cached`
and `relay-stored-route` plugin RPCs and `send bgp <selector> raw` name their
destinations directly, as an address list, one address, or one peer. All ten
share one filter, `filterPermittedPeers`.

A relay is judged on the sender's compiled filter, and on nothing else: no
process lends its compiled filter permissions to another. `bgp-rr` and `bgp-rs`
own the peer-up replay for the peers they serve (`rs-client` peers for `bgp-rs`,
internal peers for `bgp-rr`), and the engine treats them as owning it for a
peer only when their compiled filter allows sending `bgp:update` to that peer.
The routes are held by `bgp-adj-rib-in`, which registers to receive updates, so
the owner reads them from the store (`request bgp adj-rib-in replay routes`, one
page per call, each page bounded to half the transport frame so the answer and
the owner's relay of it each fit one frame) and sends each page with its own
`relay-stored-route` call. A validation change takes the same route: the owner
reads the path's current state (`request bgp adj-rib-in replay path`, a
one-route page) and relays it itself. A relay `bgp-adj-rib-in` sends itself (its
own self-replay, or the operator's `request bgp adj-rib-in replay peer`) is judged
on its own compiled filter and refused toward a peer its filter does not admit
for `bgp:update`.

An ordinary destination's export-final transition targets its captured selecting
process and Session. That owner reoffers current learned selections and settles
their final output receipts; optional receive-store candidates are not replayed.
A learned-only transition neither withdraws nor resends local, API, static,
default or plugin origins. When the local disposition changes too, rejection withdraws
recorded advertisements and acceptance regenerates configured local routes.
Retained API originals keep their receipts. The rejected route of a direct API
producer stays recorded and is offered again when the policy accepts it, so the
producer does not reannounce.
<!-- source: internal/component/bgp/reactor/origin_direct.go -- offerWithheldOrigins -->
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds -->
<!-- source: internal/component/bgp/reactor/policy_final_kinds.go -- reconcileSelectedExport -->

Explicit RS/RR forwarding and authorized Adj-RIB-In self-replay retain the
legacy replay path described above. For their non-FlowSpec families, the receive
store must first apply its queued UPDATE events. During retained-source replay,
the live session holds source updates until the last page reaches the writer.
A concurrent source withdrawal therefore follows an older page, including an
ADD-PATH withdrawal from the same source session. Their FlowSpec restoration
reads the selecting RIB's authorized keys and current paths through the actual
owner's send grant, so a FlowSpec-only destination needs no optional receive
store. Required reconciliation errors propagate through the reload transaction
and its inverse.

During apply and rollback, an egress filter plugin tells the reactor with
`bgp:filter-definition-changed` (`phase: "apply"` or `"rollback"`) before it
acknowledges (`process-protocol.md`, "Export filter definition change"). That
notice advances each matching peer's export watermark synchronously and sends
no UPDATEs. A held route re-judges whole-chain when next reoffered, and a
rolled-back reload sends nothing.

Once the reload commits (`config-committed` or
`config-complete(accepted=true)`), BGP drains its staged export-policy peers
(`CompleteExportReconcileTx`). Egress filter plugins emit
`bgp:filter-definition-changed` with `phase: "commit"` (optionally narrowed by
`"peers"` or `"groups"`). The reactor enqueues each affected established peer
onto its single long-lived coalescing worker (`runExportReconcileWorker`). That
enqueue returns at once and never takes `r.mu`. The worker reconciles
configured local routes, ordinary selected destinations (`bgp-rib`),
non-selected RS/RR destinations (`bgp-adj-rib-in` plus FlowSpec), and
non-selected local `bgp-rib` `ribOut` entries (`request bgp rib
reconcile-export-local`).
<!-- source: internal/component/bgp/reactor/reactor_filter_events.go -- onFilterDefinitionChanged -->
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds, replayNonSelectedRoutes, policyReplayOwner, flushPolicyReplay -->
<!-- source: internal/component/bgp/reactor/policy_final_kinds.go -- reconcileSelectedExport -->
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- runExportReconcileWorker, reconcilePeerExportPolicy, reconcileLocalRIBOutExport, CompleteExportReconcileTx -->
<!-- source: internal/component/bgp/server/export_policy_event.go -- OnPeerExportPolicy -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- requeueForwardHold -->
<!-- source: internal/core/bgp/ribevents/replay.go -- ReplayRoutesCommand, RelayReplay, ReplayPathCommand, RelayReplayPath, ReconcileExportLocalCommand -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/replay_page.go -- replayRoutesCommand, buildReplayPage -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- replayForPeer -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- replayForPeer -->
<!-- source: internal/component/bgp/reactor/send_permission.go -- maySend -->

Raw is gated on `bgp:raw` (`send { allow [ bgp:raw ]; }`), a message of its own.
It carries a whole BGP message the caller chose, so no other message describes
it and `bgp:update` does not imply it. `Peer.initialUpdateReporters` reads the
compiled bus filter (`MayPushRoutes`). The set names the processes whose
session-ready report counts. Those that also declare `FencesLiveForwards` own the
replay fence, which keeps back the peer's live forwards and its automatic
End-of-RIB. Every other process holds neither (owner ruling, 2026-09-18)
(`docs/architecture/plugin/plugin-system.md`, "Session-ready reports";
[what the marker orders](../behavior/peer-lifecycle.md#what-the-end-of-rib-marker-orders-and-what-it-does-not)).
<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.initialUpdateReporters, Peer.replayFenceOwners -->

The compiled filter does not bypass export policy. Both raw UPDATE forms meet the
session's final admission before ownership or socket writes. With a rejecting
final, only accountable explicit withdrawals and EOR survive; opaque diagnostic
frames are suppressed because they can conceal announcements. Recognized,
complete non-UPDATE control packets retain their diagnostic contract.
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBody, SendRawMessage, rawControlPacket -->
<!-- source: internal/component/bgp/reactor/send_permission.go -- Peer.maySend, sendOrigin, filterPermittedPeers -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- getMatchingPeersSel, SendRawMessage -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- ForwardUpdate -->

### What the Plugin Declares and What the Compiled Filter Admits

A plugin declares what it sends and receives in its registration
(`registry.Registration` for compiled-in plugins, Stage 1 `declare-registration`
for external programs). That registration becomes the default wiring when the
operator writes nothing. Any `bus` block on the participant, on the endpoint, or
under `bus { participant <path> }` compiles with the registration into one
filter per participant. A dormant reception (whose sender is not loaded) is
valid and is reported as dormant by `show config running | implied` and
`show doctor`.
<!-- source: internal/component/plugin/server/delivery_reconcile.go -- deliveryDisagreements -->

A `request subscribe` typed at a running daemon is bounded by the participant's
registered receptions and compiled receive filter. It cannot widen the
configured receive authorization, and the next config apply discards it.
<!-- source: internal/component/plugin/server/delivery_graph.go -- (*Server).PeerScopedProcs, (*Server).DiscardRuntimeSubscriptions -->

### Encoding

Encoding belongs to the endpoint. It comes from the `encoding` leaf
(`json` or `text`, default `json`) in `bus { endpoint <name> { encoding ...; } }`,
and the ready RPC can set it. One endpoint therefore has one encoding for every
peer it serves.
<!-- source: internal/component/config/loader.go -- ExtractPluginsFromTree -->
<!-- source: internal/component/plugin/process/process.go -- Process.SetEncoding -->

---

## Overview

The Ze API system enables external route injection and daemon control via:
- SSH connections (CLI tools)
- Subprocess management (external route generators)

## Package Structure

```
internal/component/plugin/
├── registration.go        # Runtime registration types for the 5-stage protocol
├── resolve.go             # Config-to-plugin resolution helpers
├── inprocess.go           # Internal plugin runner lookup
├── registry/registry.go   # Compile-time plugin registry
├── registry/setup.go      # What each plugin's init() recorded about its setup
├── process/process.go     # Internal and external process lifecycle
├── process/delivery.go    # Event queue and batch delivery
├── server/server.go       # Plugin server lifecycle
├── server/startup.go      # Five startup phases and 5-stage handshake
├── server/dispatch.go     # Plugin-to-engine RPC dispatch
├── server/rpc_register.go # Built-in RPC handler registry
├── server/events.go       # Event and NLRI routing
├── ipc/rpc.go             # Engine-side PluginConn wrapper
├── ipc/tls.go             # External TLS connect-back transport
├── schema/                # ze-plugin-conf.yang
└── all/all.go             # Generated blank imports for internal plugins

pkg/plugin/
├── rpc/conn.go            # Newline-framed RPC connection
├── rpc/mux.go             # Bidirectional request/response multiplexer
├── rpc/bridge.go          # DirectBridge for in-process plugins
└── sdk/                   # Callback-based SDK for plugin authors

internal/core/ipc/
├── dispatch.go            # RPCDispatcher (wire-method exact-match dispatch)
├── message.go             # Request/Response/Error types
└── schema/                # ze-system, ze-plugin, and command YANG API modules

internal/component/config/yang/
├── rpc.go                 # Extract RPCs/notifications from YANG Entry tree
└── loader.go              # YANG module loader
```

### Plugin Auto-Loading

Internal plugins are discovered at compile time through Go's `init()` mechanism, not runtime scanning. The chain has three layers:

```
cmd/ze/main.go
  │  _ "internal/component/plugin/all"     (blank import)
  ▼
internal/component/plugin/all/all.go       (generated)
  │  _ "internal/component/bgp/plugins/rib"
  │  _ "internal/component/bgp/plugins/gr"
  │  _ "internal/plugins/fib/kernel"
  │  _ "internal/component/iface"
  │  _ ...                                  (one blank import per plugin)
  ▼
internal/component/bgp/plugins/<name>/register.go or internal/plugins/<name>/register.go
  │  func init() { registry.Register(Registration{...}) }
  ▼
internal/component/plugin/registry/registry.go
      plugins map[string]*Registration     (global, query at runtime)
```

**Why the blank import lives in `cmd/ze/main.go`:** Placing it deeper (e.g., in `internal/component/plugin/`) would create import cycles, because some plugins depend on packages like `format` that themselves depend on `plugin`.

**Registry is a leaf package:** `registry/` has zero dependencies on plugin implementations. Plugins import the registry to register; consumers import the registry to query. This one-directional flow prevents cycles.
<!-- source: internal/component/plugin/registry/registry.go -- Registration, FatalOnConfigError, Lookup, All -->

**Code generation keeps `all.go` in sync:** `internal/le/plugin/imports.Write` (invoked via `./le repo update`) walks plugin implementation roots such as `internal/component/bgp/plugins/`, `internal/component/`, and `internal/plugins/` for `register.go` files that import the plugin registry, and separately discovers infrastructure `schema/register.go` files that import `config/yang`. It writes the sorted blank-import list to `all.go`.

**Adding a new plugin:**

1. Create the plugin near its domain, for example `internal/component/bgp/plugins/<name>/register.go` for BGP plugins or `internal/plugins/<name>/register.go` for generic infrastructure plugins, with an `init()` calling `registry.Register()`
2. Run `./le repo update` to regenerate `all.go`
3. The plugin is now auto-loaded in every binary that imports `plugin/all`

No other wiring is needed. The engine discovers it through registry queries, the CLI dispatches via `CLIHandler`, YANG schemas are picked up automatically, and dependency resolution handles startup ordering.

**Registration struct fields:** Each plugin provides its name, handlers (`RunEngine`, and `CLIHandler` unless it declares `RunsInProcessOnly`), and optional metadata: address families, capability codes, dependencies, YANG schema, event types, declared commands, and in-process codec functions. A plugin that the configuration names, or that such a plugin needs, ends the start when it fails. `FatalOnConfigError` extends that to a plugin that only an optional dependency loads: its REFUSAL of its own config then ends the start too. The field is keyed on the plugin answering with an error RESPONSE, so a transport failure delivering Stage 2 does not count: a dead pipe is not a statement about the configuration. See `registry/registry.go` for the full `Registration` type, and `docs/architecture/plugin/plugin-system.md` for the field-by-field table.

`InProcessNLRIDecoder` is `func(family, hex string, addPath, withdraw bool) (any, error)`, and `DecodeNLRIByFamily` passes the same four arguments on. RFC 7911 Section 3 puts a 4-octet Path Identifier ahead of each NLRI once ADD-PATH is negotiated for the family, including when the identifier is zero. The hex octets do not say whether that field is there, so the negotiation result travels beside them. `withdraw` selects MP_UNREACH withdrawal semantics; false retains announcement semantics. Callers supply the enclosing message's action rather than infer it from bytes. This matters for RFC 8277 Section 2.4, where the withdrawal Compatibility field is not a label stack and its value must be ignored. Both RPC directions carry these facts in `rpc.DecodeNLRIInput.AddPath` and `.Withdraw`, under JSON keys `add-path` and `withdraw`. An absent boolean means false; an absent `withdraw` therefore means announcement. Standalone NLRI callers pass false explicitly.
<!-- source: internal/component/plugin/registry/registry.go -- Registration, DecodeNLRIByFamily -->
<!-- source: pkg/plugin/rpc/types.go -- DecodeNLRIInput -->

`Commands` is the one field a running plugin also sends over the wire. It holds the same `[]rpc.CommandDecl` the runner passes to `p.Run` at Stage 1, taken from the plugin's one `commandDecls()` function, so a reader that links the composition root sees what a plugin serves without starting its engine.

**Key registry queries used at runtime:**

| Function | Consumer | Purpose |
|----------|----------|---------|
| `Lookup(name)` | Engine startup | Get a specific plugin's registration |
| `All()` | CLI help, inventory | All registered plugins (sorted) |
| `FamilyMap()` | Config loader | Map address families to plugin names |
| `CapabilityMap()` | Wire decoder | Map capability codes to plugin names |
| `DecodeNLRIByFamily(family, hex, addPath, withdraw)` | `ze bgp decode` | Fast-path NLRI decoding (no RPC) |
| `YANGSchemas()` | YANG loader | All YANG schemas for CLI generation |
| `ResolveDependencies()` | Engine startup, config load, reload | Expand dependency graph (with cycle detection). An optional dependency that a `ConfigNeeds` entry names is pulled only when the config being resolved holds that need, so every caller passes the `NeedHolds` of its config (`config.ConfigNeedHolds`); a nil one is refused |
| `TopologicalTiers()` | Engine startup | Order plugins for startup (Kahn's algorithm) |
| `SetupResults()` | `show plugin list` | Every plugin and the setup outcome it recorded |
| `HardSetupFailures()` | `hub.run` first statement | The plugins whose recorded failure stops the daemon |
<!-- source: internal/component/plugin/registry/registry.go -- FamilyMap, CapabilityMap, YANGSchemas, ResolveDependencies, TopologicalTiers -->

**The setup record is a SECOND map, keyed by plugin name, under the same
mutex.** `RecordSetup(plugin, outcome, reason)` is a plugin's other declaration
from `init()`, beside `Register`. Neither write reads the other, so a plugin
author never has to know that Go initializes the files of one package in
filename order. `SetupResults` returns every registered plugin UNION every
plugin that recorded, so a plugin that recorded nothing is `unknown` rather
than missing, and a plugin that recorded and then failed to register keeps its
row. `Reset`, `Snapshot` and `Restore` carry the record with the registry it
belongs to.
<!-- source: internal/component/plugin/registry/setup.go -- RecordSetup, SetupResults, HardSetupFailures -->

### YANG API Modules

Each YANG module defines RPCs and notifications for a domain. Every RPC maps 1:1 to a handler function via `RPCRegistration`:

| Module | Location | Contains |
|--------|----------|----------|
| `ze-bgp-api` | `internal/component/bgp/yang/` | BGP daemon, peer, monitor, and decode RPCs |
| `ze-bgp-cmd-log-api` | `internal/component/cmd/log/yang/` | Log command RPCs |
| `ze-bgp-cmd-metrics-api` | `internal/component/cmd/metrics/yang/` | Metrics command RPCs |
| `ze-system-api` | `internal/core/ipc/yang/` | System RPCs |
| `ze-plugin-api` | `internal/core/ipc/yang/` | Plugin lifecycle RPCs |
| `ze-rib-api` | `internal/component/bgp/plugins/rib/yang/` | RIB RPCs and notifications |
| `ze-plugin-engine` | `internal/core/ipc/yang/` | Engine RPCs served to plugins |
| `ze-plugin-callback` | `internal/core/ipc/yang/` | Callback RPCs served by plugins |

An rpc carries no wire method of its own. A `ze:command` node declares the method and points at the rpc that documents it with `ze:rpc` (e.g., a `ze-peer-cmd` node declares `ze-bgp:peer-list` and points at `ze-bgp-api:peer-list`), and the rpc is published under that method. The plugin IPC rpcs and the notifications, which no command node reaches, declare theirs with `ze:method`. `PublishedRPCs` in `internal/component/config/yang/rpc_publish.go` reads both, and no method is built from a module's file name. The prefix of a builtin command method is derived from the package that registers its handler (`OwnerPrefix` in `internal/component/plugin/dispatch/rpc_register.go`, rule in `wire-format.md`, "Method Naming"), so `ze-bgp:` is BGP's and `ze-ospf:` OSPF's, and no subsystem can declare under another's prefix.
<!-- source: internal/component/config/yang/rpc_publish.go -- PublishedRPCs -->
<!-- source: internal/component/plugin/dispatch/rpc_register.go -- OwnerPrefix -->

### Handler Registration

Handlers are organized by domain, each file providing a `*RPCs()` function:

| File | Function | Module |
|------|----------|--------|
| `bgp.go` | `PeerOpsRPCs()` + `IntrospectionRPCs()` | ze-bgp |
| `bgp_summary.go` | `SummaryRPCs()` | ze-bgp |
| `system.go` | `systemRPCs()` | ze-system |
| `rib_handler.go` | `ribRPCs()` | ze-rib |
| `session.go` | `sessionRPCs()` | ze-plugin |
| `plugin.go` | `pluginRPCs()` | ze-plugin |

`AllBuiltinRPCs()` in `command.go` aggregates all registered handlers into a flat `[]RPCRegistration` slice.
<!-- source: internal/component/plugin/dispatch/command.go -- AllBuiltinRPCs -->
<!-- source: internal/component/plugin/dispatch/handler.go -- RPCRegistration -->

## Monitor Streaming

The `ze-bgp:monitor` RPC provides live BGP event streaming over SSH sessions. Unlike request/response RPCs, monitor keeps the SSH session open and writes events line-by-line as they occur.

| Component | Location | Purpose |
|-----------|----------|---------|
| `StreamingExecutorFactory` | SSH server | Detects monitor commands and returns a streaming executor instead of a one-shot executor; the exec channel hands it the line as typed, chain included, and the session's rendering (`StreamRequest`) |
| `MonitorManager` | `internal/component/plugin/` (Server) | Manages active monitor clients (add, remove, broadcast) |
| Event delivery | All 6 event functions | After delivering events to plugins, each event function also delivers to active monitor clients |

Monitor supports filtering by peer address, event type, and direction. Pipe operators (`| json`, `| table`, `| match`) are applied server-side, by the one streaming lookup (`GetStreamingHandlerRendered`), before streaming to the client. A `ze cli` client that sets the session key `ZE_CLI_RENDER=client` receives the events after every operation before the presentation suffix and applies the suffix (formats, paging, `| save`) itself (`docs/architecture/api/commands.md`, "The stream route partitions in one lookup").
<!-- source: internal/component/plugin/server/monitor.go -- MonitorManager -->
<!-- source: internal/component/ssh/ssh.go -- StreamingExecutorFactory -->

SSH's `environment ssh idle-timeout` limits connection inactivity, including a
monitor channel. `Server.Start` sets Wish's idle timeout: both reads and writes
restart the period. It sets no absolute connection lifetime, so a monitor that
continues delivering events remains connected.
<!-- source: internal/component/ssh/ssh.go -- Server.Start -->

## Buffered command outcomes

REST and gRPC buffer command responses. `APIEngine.Execute` consumes a record
walk once before either transport reads its status, failure text or warnings.
The completed document replaces the generator in the same response envelope;
ordinary built payloads remain typed and unchanged. This keeps late command
outcomes with their data without decoding the document into a second model.
The transport still completes the response only after delivery. An answer that
cannot be encoded becomes a refusal carrying that same delivery action.

A command can fail and still give data or warnings. The response then holds all
three: `status` is `error`, `error` is the failure, and `data` and `warnings`
are what the command gave beside it. A caller who may not run the command gets
the refusal alone.
<!-- source: internal/component/api/engine.go -- APIEngine.Execute -->
<!-- source: internal/component/api/rest/server.go -- writeExecResult -->
<!-- source: internal/component/api/grpc/server.go -- zeServiceImpl.Execute -->

### REST convenience routes

The convenience routes in `internal/component/api/rest/server.go` (`handleConvenience`
and the peer/RIB handlers) dispatch fixed command strings (`show bgp peer`,
`show version`, `request reload`, `show bgp peer | limit name ...` /
`show bgp peer | limit ip ...`,
`show rib | limit protocol bgp | limit family ...`)
through `APIEngine.Execute`. Any command rename must update those route handlers
and pass `./le cli dispatch check`.
<!-- source: internal/component/api/rest/server.go -- handleConvenience -->

## Transport shutdown

The hub joins built REST and gRPC transports before releasing their borrowed
configuration store, including a later startup failure. REST closes its
listeners and waits for active requests. Both transports first cancel their
active request contexts, so monitor streams end while the plugin server is
still available. Each request keeps its caller's metadata and cancellation.
REST, MCP and the looking glass close a connection that has sent no request as
soon as they stop, so a client that connects and says nothing delays no stop.
<!-- source: internal/core/network/unread_connections.go -- CloseUnreadOnShutdown -->
If REST's shutdown grace expires, it retains that error and continues waiting
for those requests before returning;
the hub then reports an unclean stop and refuses pending full-store recovery.
gRPC's graceful Stop also joins its active requests before returning.
Canceling a shared API stream also joins its registered producer and accounting
cleanup before returning to the transport, so the request's shutdown covers
that worker as well as the response handler.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/api.go -- apiStreamSource -->
<!-- source: internal/component/api/rest/server.go -- RESTServer.Shutdown -->
<!-- source: internal/component/api/grpc/server.go -- GRPCServer.Stop -->

## Identity and Authorization

### REST and gRPC authentication flow

At boot, `runYANGConfig` loads the managed-store user snapshot once. It creates
`liveLocalUsers` after the config provider contains the running tree.
`liveLocalUsers` merges that snapshot with `system.authentication.user`.
A config user replaces a same-name stored user. Only surviving stored users retain
their recovery profile.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/main_servers.go -- liveLocalUsers, mergeAuthUsers, usersFromStore -->

`runYANGConfig` calls the live source once to produce the shared boot snapshot.
A source error stops startup before AAA installation or management listener
construction.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig boot user resolution -->

The first BGP or no-BGP construction builds and publishes one boot-owned AAA
bundle before command dispatch. A later BGP infrastructure hook reuses that
bundle, so open sessions and in-flight accounting never cross a backend close.
Each accepted API generation binds its local policy store as the bundle's local
fallback. External authorizers keep registry priority, and TACACS+ receives the
same local fallback.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/infra_setup.go -- boot-owned bundle construction and reuse -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- claimAAABundleBoot, acceptedLocalGenerationAuthorizer -->
<!-- source: internal/component/aaa/types.go -- Bundle.AuthorizerWithLocalFallback -->
<!-- source: internal/component/tacacs/authorizer.go -- TacacsAuthorizer.BindLocalFallback -->

`newAcceptedLocalIdentity` calls `buildAPIAuthentication` once for each
candidate generation. The builder wraps that generation's fixed users with
`WithProfileAuthorizer`. A successful result carries the same generation's
authorization view in `AuthResult.Authorizer`, beside the authenticated
username. REST and gRPC obtain the accepted `api.Authentication` snapshot once
for each request.

`acceptedLocalIdentityState` also carries `loginSets` extracted from
`system.authorization.login-service` and publishes them atomically through
`aaa.SetAcceptedLoginSets` in `publishAcceptedLocalIdentity`.
`api.Authentication.Authenticate(authHeader, service string)` takes the calling
transport's registered service name (`"rest"` from `RESTServer.withAuth` or
`"grpc"` from `GRPCServer.checkAuth`) and passes it into `AuthRequest.Service`.
`WithProfileAuthorizer` then runs `aaa.CheckLoginService` against the accepted
login sets before it returns an identity. The shared token carries no user
account and bypasses the login-service check.
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- newAcceptedLocalIdentity, publishAcceptedLocalIdentity, liveAcceptedAPIAuthentication -->
<!-- source: cmd/ze/hub/api.go -- buildAPIAuthentication -->
<!-- source: internal/component/api/types.go -- Authentication, AuthenticationProvider -->
<!-- source: internal/component/api/rest/register_login_service.go -- loginServiceREST -->
<!-- source: internal/component/api/grpc/register_login_service.go -- loginServiceGRPC -->
<!-- source: internal/component/aaa/login_profiles.go -- WithProfileAuthorizer, AuthorizerForResult, CheckLoginService, SetAcceptedLoginSets -->

REST, gRPC, and gNMI use the same authentication precedence and authorization
identities:

| Mode | Transport producer | Authorization identity | Authority |
|------|--------------------|------------------------|-----------|
| Per-user | REST `withAuth`, gRPC `checkAuth`, gNMI `checkAuth` (`auth-mode user`) | Authenticated username and result authorizer | Assigned or authentication-resolved profiles |
| Shared token | REST `withAuth`, gRPC `checkAuth`, gNMI `checkAuth` (`auth-mode secret`) | `ReservedSharedAPIUsername` | Read and write |

No mode serves a caller that did not log in, on loopback too, reads included.
REST answers HTTP 401, and gRPC and gNMI answer `Unauthenticated`. The zero
`api.Authentication` refuses every request, and `api.RequireCredential` makes
both API constructors refuse to build with no user and no token.
<!-- source: internal/component/api/types.go -- Authentication, RequireCredential -->

REST `callerIdentity` publishes the trusted request identity and its authorizer.
gRPC and gNMI return the same classification from their `checkAuth`
interceptors. All three transports attach that identity to the request context
before command or config dispatch. Concurrent requests with the same username
cannot replace each other's authorization view. A REST or gRPC handler reached
with no login gets `api.UnauthenticatedCaller`, whose authorizer refuses every
command.
<!-- source: internal/component/api/types.go -- UnauthenticatedCaller -->
<!-- source: internal/component/api/rest/auth.go -- RESTServer.withAuth, RESTServer.callerIdentity -->
<!-- source: internal/component/api/grpc/server.go -- GRPCServer.checkAuth -->
<!-- source: internal/component/gnmi/auth.go -- Server.checkAuth -->
<!-- source: internal/component/plugin/dispatch.go -- WithCallerAuthorizer, CallerAuthorizer -->
<!-- source: internal/component/aaa/reserved.go -- ReservedSharedAPIUsername -->
<!-- source: internal/component/authz/authz.go -- Store.Authorize, Store.AuthorizeWithProfiles -->

On reload, `runReloadContext` applies the candidate tree to the config provider.
It resolves candidate users through the accepted generation's resolver. It then
passes those users, the candidate authorization store, and the API token to
`newAcceptedLocalIdentity`. The new state stays unpublished while remaining
steps can fail.

During listener migration, REST and gRPC use a fail-closed staging view.
`apiAuthReloader` only classifies whether the candidate exposure is
authenticated. It does not build or publish an authenticator. After every reload
step succeeds, `runReloadContext` atomically publishes the complete state. A
failed listener migration restores the prior API generation after rollback. A
failed listener rollback leaves API authentication fail closed.
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- newAcceptedLocalIdentity, stageAPIAuthentication, publishAcceptedLocalIdentity -->
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- apiAuthReloader -->

REST constructors and reconfiguration reject every non-loopback address. gRPC
permits a non-loopback address only with TLS. Both need a credential on every
address, and a reload that would leave a running server without one is refused.

`config.ValidateAPICredential` judges the same rule before a restart, for the
transports the configuration enables. It counts the configured token,
`ze.api-server.token` and the `system authentication user` list. A user in the
store counts only where the daemon recorded one (`SetDaemonStoredUser`, at
boot), so its answer follows the `ValidationContext`: a daemon refuses the
commit with an error, and a check outside the daemon gives a warning, both under
`config-api-credential`. The commit hook of the REST, gRPC and gNMI sessions,
the SSH and web editors, `ze config validate` and `ze doctor` all call it. The
editor keeps the errors only (`credentialErrors`): a warning would make each
offline commit need `commit force` on a router whose user comes from `ze init`.
A transport that only an environment variable starts is judged at start.
<!-- source: internal/component/config/api_credential.go -- ValidateAPICredential, SetDaemonStoredUser -->
<!-- source: internal/component/cli/validator.go -- ConfigValidator.credentialErrors -->
<!-- source: cmd/ze/hub/api.go -- configValidationHookWithStore -->
<!-- source: cmd/ze/hub/listener_migrate.go -- checkServiceExposure -->
<!-- source: internal/component/api/rest/server.go -- NewRESTServer, RESTServer.Reconfigure -->
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer, checkGRPCListenAddr -->

With no `server` entry, both transports bind loopback: `127.0.0.1:8081` for REST
and `127.0.0.1:50051` for gRPC. An enabled transport with a credential
therefore starts, and gRPC reaches the network only on an address the operator
wrote.
<!-- source: internal/component/config/loader_extract.go -- APIDefaultRESTListen, APIDefaultGRPCListen -->

**A gRPC or gNMI login is checked before the request is read.** grpc-go decodes a
unary request before it runs the interceptors, so a login check in an interceptor
alone would let a caller with no login keep a goroutine and a message buffer for
each call it opens and never finishes. Both servers register their services
through `rpcguard.InterceptBeforeDecode`, which runs the interceptors first and
gives them no request. Both servers also limit the metadata of a call to 16 KiB and
one connection to 256 calls at once, and close a connection that runs no call for
15 minutes. A connection has five seconds to open. A stop waits five seconds for
running calls, then ends them, and an opening connection does not make it longer.
<!-- source: internal/component/api/rpcguard/rpcguard.go -- InterceptBeforeDecode, ServerOptions, StopServer -->

gRPC limits refused logins through `internal/core/authlimit`: 10 per minute for
each client. An attempt takes a slot before its credential is checked
(`Limiter.Begin`) and keeps it only if the credential is refused (`Attempt.Fail`),
so attempts that overlap share one budget; every other end gives the slot back
(`Attempt.Release`, deferred by the caller). Past the limit `checkAuth` answers `ResourceExhausted` with the time
to wait and checks no credential. A call with no `authorization` metadata is
refused before it takes a slot. An IPv4 client is one address, and an IPv6
client is one /64 prefix, because a host chooses its own address inside it. An
address under the NAT64 prefix `64:ff9b::/96` is the IPv4 client it carries. A
link-local address counts alone. A loopback client is never limited, so REST,
which accepts loopback only, has no limiter. A client is the peer address of the
socket: behind a reverse proxy it is the proxy, so the proxy must limit logins
for each of its own clients.

An attempt that finds only attempts in flight in its way waits in `Begin` for a
slot, up to `slotWait` (2 seconds) or until its context ends, and holds no lock
while it waits. Slots go to the oldest waiter under the limiter's lock, so
refused logins and attempts in flight together never pass the budget. A refusal
that spends the budget refuses every waiter of that client at once. At most
`maxClientWaiters` (64) attempts of one client and `maxWaiters` (1,024) in all
wait; one more is refused with a retry after `InFlightWait` (1 second).

A refused login is one that `aaa.Refused` calls a judgement. When a remote
backend does not answer, `ChainAuthenticator` asks the local user list, and its
refusal counts. A login that no backend could judge gives its slot back. The
slot is held while the remote backend is waited for, so slow logins fill the
budget as refused ones do. gRPC, MCP and Prometheus ask no remote backend.

Every surface with a limiter reports a refusal through `Limiter.LogRefusal`: one
`doctor-login-limited` line per client in a window, and one report bus event per
surface. Prometheus calls `LogUnauditedRefusal`, because it writes no audit
record that the fix could list.

One gRPC call may carry at most 16 KiB of metadata, which a client sends before
its credential is checked (`grpc.MaxHeaderListSize`). The gRPC library refuses a
larger call before `checkAuth` runs. The limit covers the gRPC API server alone:
the gNMI server sets none.
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer -->
<!-- source: internal/core/authlimit/report.go -- LogRefusal, LogUnauditedRefusal -->
<!-- source: internal/core/authlimit/wait.go -- await, queueLocked, grantLocked, refuseWaitersLocked, giveUpLocked -->
<!-- source: internal/component/aaa/aaa.go -- Refused -->
<!-- source: internal/component/api/grpc/server.go -- checkAuth, grpcRateLimitRefusal -->
<!-- source: internal/core/authlimit/limiter.go -- Begin, Fail, Release, NewRemoteOnly, ipv6ClientBits, nat64Prefix -->

Shared local users belong to `acceptedLocalIdentityState`.
`SSHExtractedConfig` contains only SSH listener settings. An `environment.ssh`
block does not produce API users or API AAA.
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- acceptedLocalIdentityState -->
<!-- source: internal/component/config/infra/hook.go -- SSHExtractedConfig -->

### Other command transports

User identity for authorization is injected by the transport layer and is
never accepted from the client payload:

| Transport | Identity source |
|-----------|----------------|
| SSH session | SSH authenticated username |
| Plugin (in-daemon) | Compiled registration identity (authorized through an `authz` profile compiled from its participant bus filter) |
| Plugin (separate / external) | TLS connect-back auth token bound to the endpoint's registration identity (for `internal ...; process separate;`) or endpoint name (for `external`), authorized through the same `authz` profile compiled from its participant bus filter |
| Unix socket | OS peer credentials |

Every plugin identity — compiled-in or external, in-daemon or forked — is
authorized through an ordinary `authz` profile compiled from its participant
bus filter (`send > allow` `cli:` prefixes) on either transport; no plugin
identity bypasses authorization profiles by prefix.

The `RPCParams` struct does not carry a username field. Authorization checks use
the `CommandContext.Username` that the server sets from the transport session.
<!-- source: internal/component/plugin/dispatch/command.go -- CommandContext -->

### Config permission strings

A configuration change is authorized with a config permission string, judged
against the edit section of the caller's profile. The nine strings are declared
once, as the `ConfigAuth*` constants of `internal/component/plugin/types.go`,
and every surface that changes configuration asks with them:

| String | Asked by |
|--------|----------|
| `config edit` | REST, gRPC, and gNMI (`Set`), opening a config session |
| `config set` | REST, gRPC, and gNMI (`Set` update/replace); the web editor; `set` and `activate` in the web terminal and the SSH session editor |
| `config delete` | REST, gRPC, and gNMI (`Set` delete); the web editor; `delete` and `deactivate` in the terminal and the editor |
| `config commit` | REST, gRPC, and gNMI (`Set`); the web editor; `commit` in the terminal and the editor; the SSH config upload |
| `config discard` | REST and gRPC discard; the web editor; `discard` and `discard session` in the terminal and the editor |
| `config add` | The web editor's new entry; `copy` and `insert` in the terminal and the editor |
| `config rename` | The web editor's rename; `rename` in the terminal and the editor |
| `config rollback` | `rollback` in the terminal and the editor |
| `config save` | The web graphical import; `save` and `load` in the terminal and the editor |

The four strings the web alone used to spell (`config add`, `config rename`,
`config rollback`, `config save`) are now declared beside the five the API
used, byte for byte unchanged, so an operator's profile entries and a TACACS+
server's command authorization see the same strings from every surface. The
verb-to-string mapping of the terminal and the session editor is the editor's
own table, `cli.ConfigPermission`. A session editor working on a named stored
configuration appends a space and the configuration name
(`config commit client-edge.conf`), which an entry for the bare string still
covers by prefix.
<!-- source: internal/component/plugin/types.go -- ConfigAuthEdit, ConfigAuthAdd, ConfigAuthSave -->
<!-- source: internal/component/cli/config_permission.go -- ConfigPermission, authorizeConfigVerb -->
<!-- source: internal/component/api/rest/auth.go -- requireWriteAccess -->
<!-- source: internal/component/web/handler_config.go -- webCommandConfigSet -->

## Connection Types

### Socket Clients

`Server` itself owns no listener: plugin processes reach it over their own
pipes (see Subprocess below). The socket path in this package is
`ManagedServer`, which serves managed fleet clients over TLS.

```go
type ManagedServer struct {
    svc       *ManagedConfigService
    addrs     []string
    cert      tls.Certificate
    conns     map[string]*rpc.MuxConn // Connected client name -> mux
    listeners []net.Listener
    // ... plus lookup, mu, notifyCh, sem, wg, ctx
}
```

Flow: `acceptLoop()` → `handleConn()` → `serve()` → `handleRequest()`. One
goroutine per connection, bounded by `managedMaxConns`.
<!-- source: internal/component/plugin/server/server.go -- Server, NewServer -->
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedServer, acceptLoop, handleConn, handleRequest -->

### Subprocess (Process)

```go
type Process struct {
    config ProcessConfig
    cmd    *exec.Cmd
    stdin  io.WriteCloser
    stdout io.ReadCloser

    // Session state
    syncEnabled atomic.Bool    // Wait for wire transmission

    // Backpressure
    writeQueue   chan []byte
    queueDropped atomic.Uint64
}
```

Features:
- Per-process session state (sync mode)
- Write queue with backpressure (high: 1000, low: 100)
- Respawn limits (max 5 per 60 seconds)
- **ACK controlled by serial prefix** (`#N` in command)
<!-- source: internal/component/plugin/process/process.go -- Process -->

### Plugin IPC Protocol (YANG RPC)

The plugin IPC layer replaces stdin/stdout text pipes with YANG RPC calls over a single bidirectional connection per plugin. MuxConn multiplexes plugin-initiated and engine-initiated RPCs by distinguishing responses (verb=ok/error) from requests (verb=method name).

```
pkg/plugin/rpc/
├── conn.go           # rpc.Conn -- newline-framed RPC connection
├── mux.go            # MuxConn -- bidirectional RPC multiplexer
└── types.go          # Canonical wire-format types (DeclareRegistrationInput, etc.)

pkg/plugin/sdk/
└── sdk.go            # Plugin SDK -- callback-based API for plugin authors

internal/component/plugin/ipc/
├── tls.go            # TLS transport, auth, PluginAcceptor (external)
└── rpc.go            # PluginConn (typed stage methods, MuxConn shadowing)

internal/core/ipc/yang/
├── ze-plugin-engine.yang    # RPCs engine serves (startup, routes, dispatch, subscriptions, decode/encode)
└── ze-plugin-callback.yang  # RPCs plugin serves (configure, deliver-event, bye, etc.)
```

**Transport:**

| Plugin Type | Transport | Connection Model |
|-------------|-----------|------------------|
| Internal (goroutine) | net.Pipe + DirectBridge | Single MuxConn (bidirectional) |
| External (subprocess) | TLS connect-back | Single MuxConn (bidirectional) |
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn -->
<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge -->
<!-- source: internal/component/plugin/ipc/tls.go -- TLS transport -->

**5-stage startup preserved as typed RPCs:**
1. Plugin calls `declare-registration`
2. Engine calls `configure`
3. Plugin calls `declare-capabilities`
4. Engine calls `share-registry`
5. Plugin calls `ready`
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput -->
<!-- source: internal/component/plugin/ipc/rpc.go -- PluginConn -->

### The reactor's startup barrier

A standalone BGP reactor hosts its own plugin server. Before family validation
and peer start, `Reactor.StartWithContext` calls `WaitForPluginStartupComplete`
for the end of startup and `WaitForAPIReady` for the counted plugins' ready
signals. Both waits retain their timeout and context-cancel exits.
<!-- source: internal/component/bgp/reactor/reactor.go -- Reactor.StartWithContext -->
<!-- source: internal/component/bgp/reactor/api_sync.go -- WaitForPluginStartupComplete, WaitForAPIReady -->

Only a standalone reactor calls `SetAPIProcessCount`, immediately before its
server's `StartWithContext`. This creates `startupComplete` and, with explicit
plugins, `apiReady` before the server can signal them. `SignalPluginStartupComplete`
closes `startupComplete` once. A repeated call, including an auto-load reload,
does not close it again.

A borrow-mode reactor never calls `SetAPIProcessCount` and skips both waits.
The hub starts the server before its BGP plugin constructs the reactor, so
waiting for all plugins inside reactor startup would wait for itself.
`startupComplete` stays nil: an early, late, or repeated
`SignalPluginStartupComplete` closes nothing. Readiness bookkeeping is separate:
`AddAPIProcessCount` can still create `apiReady` for a positive count, and
`SignalAPIReady` can close it. Borrow-mode startup does not wait on that channel.
<!-- source: internal/component/bgp/reactor/reactor.go -- Reactor.startAPIServer -->
<!-- source: internal/component/bgp/reactor/api_sync.go -- SetAPIProcessCount, AddAPIProcessCount, SignalAPIReady, SignalPluginStartupComplete -->

The hub's coordinator drops reactor-directed startup signals before
`AttachReactor` publishes the prepared reactor and forwards later signals.
`DetachReactor` removes only the expected owner and keeps its latest running
map. Attachment order alone does not prove that the server signals completion
during reactor startup. In borrow mode that signal starts no peer. After it, the
server activates the routing plugins, and the BGP plugin's `OnRoutingActivate`
callback resolves the peers' filter insertions and then calls `StartPeers`.
<!-- source: internal/component/plugin/coordinator.go -- Coordinator.AttachReactor, Coordinator.DetachReactor, Coordinator.SignalPluginStartupComplete -->
<!-- source: internal/component/plugin/server/startup.go -- signalStartupComplete -->
<!-- source: internal/component/bgp/plugin/register.go -- runBGPEngine -->

Calling `SetAPIProcessCount` during borrow-mode startup would rewrite
`startupComplete` and its `sync.Once` while an attached server can signal them.
The live borrowed-server tests reproduced that race through `reactorAPIAdapter`.
Their adapter forwards from server construction, earlier than the hub's
coordinator. `TestBorrowModeStartArmsNoStartupBarrier` also drives repeated
signals across reactor startup under the race detector.
<!-- source: internal/component/bgp/reactor/reactor_shutdown_ownership_test.go -- newBorrowedPluginServer, startBorrowedPeers -->
<!-- source: internal/component/bgp/reactor/reactor_borrow_startup_barrier_test.go -- TestBorrowModeStartArmsNoStartupBarrier -->

## Route Injection Flow

### Unicast Routes

```
API Client
    │ "update text next-hop 1.2.3.4 nlri add 10.0.0.0/24"
    ▼
Dispatcher.handleUpdate()
    │ Parse attributes, validate keywords
    ▼
Reactor.AnnounceRoute(peerSelector, RouteSpec)
    │ getMatchingPeers(), build NLRI
    ▼
Per Peer:
    ├─ Established?   → SendUpdate()
    └─ Down?          → opQueue (send when up)
```

### Labeled-Unicast Routes (SAFI 4)

```
API Client
    │ "announce ipv4/nlri-mpls 10.0.0.0/24 label 100 next-hop 1.2.3.4 path-id 42"
    ▼
Dispatcher.announceLabeledUnicastImpl()
    │ parseLabeledUnicastAttributes() - validates MPLSKeywords
    ▼
Reactor.AnnounceLabeledUnicast(peerSelector, LabeledUnicastRoute)
    │
    ├─ buildLabeledUnicastRIBRoute()
    │      Creates rib.Route with:
    │      - nlri.LabeledUnicast (prefix + labels + pathID)
    │      - ALL attributes (Origin, MED, LocalPref, Communities, etc.)
    │      - AS_PATH (empty for iBGP, LocalAS prepend for eBGP)
    ▼
Per Peer:
    ├─ Established?   → buildLabeledUnicastParams() → BuildLabeledUnicast()
    │                   SendUpdate()
    │                   The bgp-rib plugin records the sent route and
    │                   replays it on reconnect
    │
    └─ Down?          → peer.QueueAnnounce(ribRoute)
                        Sent when session establishes
```

### LabeledUnicastRoute Structure

```go
type LabeledUnicastRoute struct {
    Prefix  netip.Prefix  // IP prefix
    NextHop netip.Addr    // Next-hop address
    Labels  []uint32      // MPLS label stack
    PathID  uint32        // ADD-PATH identifier (RFC 7911)
    PathAttributes        // Origin, MED, Communities, etc.
}
```

### Key Differences from UnicastRoute

| Feature | UnicastRoute | LabeledUnicastRoute |
|---------|--------------|---------------------|
| SAFI | 1 (Unicast) | 4 (MPLS Label) |
| NLRI type | `nlri.INET` | `nlri.LabeledUnicast` |
| Labels | None | `[]uint32` (RFC 8277) |
| PathID | Not in API type | `uint32` (RFC 7911) |
| Attribute storage | Only OriginIGP ⚠️ | ALL attributes ✅ |
| Keyword set | UnicastKeywords | MPLSKeywords |

**Note:** The unicast route flow has a bug where only OriginIGP is stored in rib.Route.
Labeled-unicast correctly stores ALL attributes for proper queue replay.
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- handleUpdateText -->

## RouteSpec Structure

```go
type RouteSpec struct {
    Prefix  netip.Prefix
    NextHop RouteNextHop  // Encapsulates next-hop policy (explicit or self)
    PathAttributes
}

// RouteNextHop encapsulates next-hop policy for route origination.
// Resolution happens at peer level where negotiated capabilities are known.
type RouteNextHop struct {
    Policy NextHopPolicy  // NextHopUnset, NextHopExplicit, or NextHopSelf
    Addr   netip.Addr     // Valid only when Policy == NextHopExplicit
}

type PathAttributes struct {
    Origin              *uint8
    LocalPreference     *uint32
    MED                 *uint32
    ASPath              []uint32
    Communities         []uint32
    LargeCommunities    []LargeCommunity
    ExtendedCommunities []attribute.ExtendedCommunity
}
```
<!-- source: internal/component/bgp/types/types.go -- RouteSpec -->
<!-- source: internal/component/bgp/types/nexthop.go -- RouteNextHop -->

### Next-Hop Resolution

`RouteNextHop` is resolved at **peer level** in `internal/component/bgp/reactor/peer.go` via `resolveNextHop()`:
<!-- source: internal/component/bgp/reactor/peer.go -- resolveNextHop, ErrNextHopUnset, ErrNextHopSelfNoLocal, ErrNextHopIncompatible -->
<!-- source: internal/component/bgp/reactor/peer_nexthop_refusal.go -- nextHopIncompatible, nextHopRefusal -->

| Policy | Behavior |
|--------|----------|
| `NextHopExplicit` | Returns the given address. An IPv6 address for a family RFC 8950 extends needs the negotiated Extended Next Hop pair |
| `NextHopSelf` | Returns the local address of the connected session (`connectedLocalAddress`), not the configured one. An address of another family than the route needs the negotiated Extended Next Hop pair |
| `NextHopUnset` | Returns `ErrNextHopUnset` |

**Errors:**
- `ErrNextHopUnset` - zero value `RouteNextHop`. `AnnounceNLRIBatch` refuses a batch that names no next hop before any peer is tried, established or still coming up, with an operator error caused by it (`announceNextHopMissing`)
- `ErrNextHopSelfNoLocal` - Self policy but the session has no usable local address (not connected, or an unspecified or multicast address)
- `ErrNextHopIncompatible` - the self or explicit next hop is incompatible with the NLRI family (no Extended NH). The returned error is an operator error with `ErrNextHopIncompatible` as its cause (`errors.Is` matches): it names the next hop, the route family, the session's address family and the peer, and the fix line offers a next hop of the route's family (IPv4-mapped, `::ffff:<IPv4>`, for an IPv6 route on an IPv4 session), or next hop self on a session of the route's family, each in its `update text` form (`next-hop <address>`, `next-hop self`) and its `update hex`/`b64` form (`nhop set` with the address encoded, `nhop set self`), because the refusal does not know which command carried the route and `update text` refuses `nhop set`; or `set bgp peer <name> session capability nexthop <family> nhafi <afi>`
<!-- source: internal/component/bgp/reactor/peer_nexthop_refusal.go -- operatorError -->

**Extended Next Hop (RFC 5549/8950):** Cross-family next-hop (e.g., IPv6 next-hop for IPv4 NLRI) allowed when `peer.sendCtx.ExtendedNextHopFor(family) != 0`.

Ordinary route sends (API batches, queued initial/drain routes and named commits)
apply the recipient's export policy at the Session write gate, then normalize the
effective IPv6 next-hop field using its family's scope condition. For a plain
field, RFC 2545 Section 3 applies. This also runs
when no export filters are active. A speaker-owned global address gains the
configured speaker link-local address only when one connected subnet contains
both the global next-hop entity and the recipient. A valid supplied global plus
link-local pair stays intact on that common subnet; otherwise only its global
half is sent, with the NLRI unchanged. A third party's global can gain only
that router's link-local address from the captured neighbor table; an unavailable
entry leaves the global alone.

Normalization does not repair invalid address roles or field widths: those bytes
remain subject to the ordinary writer's final admission. Standalone link-local
and IPv4-mapped forms, capability 77, RFC 8950 negotiation and peer-own next-hop
refusal retain their existing rules. VPN and independently defined next-hop
layouts are not converted into plain IPv6 fields. A 24- or 48-octet
RD-prefixed VPN field takes the same shared scope decision
(`applyEgressNextHopScope`, RFC 4659 Section 3.2.1.1). That section asks only
that the speaker share a connected subnet with the recipient, wherever the
global is, so a loopback global still qualifies: a 24-octet field naming the
speaker's global is raised to the 48-octet RD+global, RD+link-local pair when
the speaker shares a subnet with the recipient, and a 48-octet pair is cut to
24 octets when it does not. End-of-RIB and already-filtered
forward/route-server/replay writes bypass this ordinary callback and apply that
shared scope decision on their forwarding rail. The profile supplies complete
field decoding, admission and framing for both paths.
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- egressGate, normalizeOrdinaryNextHop -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateGated, writeUpdatePreFiltered -->

RFC 8212 Section 3 applies at this gate before any EBGP announcement can enter
Adj-RIB-Out, including before forwarding facts are published. Policy and session
type come from one coherent snapshot. An absent IBGP direction still accepts.
Pure withdrawals and EOR survive a rejecting final. Mixed UPDATEs retain only
their explicit withdrawals. Automatic references do not establish operator policy.
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- egressGate -->
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- policyWithdrawals -->

The final writer applies the same scalar decision to raw injection, without
rerunning the external filter chain. Raw's AS_SET exception is independent of
this admission check and remains available only when export permits the route.
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBody -->

Graceful-shutdown stop drain (RFC 8326) also runs at this single final writer,
never as a step in `orderedEgressSteps` or on per-rail forward paths. Inside
`writeMu`, `Session.writeUpdateBody` loads the reactor's immutable drain scope
once (zero extra work and zero pool buffers when undrained) and evaluates
`drainverdict.Judge` inside the open `beginAdjOut` ownership section from the
path's provenance (forwarded `writePath`, `adjOutExpected` Adj-RIB-Out owner,
`adjOutInitial`, or local origination), the destination class (`PeerSettings`
`isIBGPWith` and `RSClient`), and `sendCommunitySuppression`. When `f(U, scope)`
changes attributes, the writer copies the undrained egress body `U` into a
pooled read buffer, rewrites `f(U, scope)` back into `writeBuf` before
`ownership.filter`, and passes `U`'s non-MP attributes on `SentOrigin.UndrainedAttrs`
so `notifyOneMessage` copies both wire and undrained attributes in one
allocation. `bgp-rib` interns `UndrainedAttrs` into `ribOut` while BMP and MRT
continue to observe the drained wire bytes. On daemon stop with
`bgp drain-on-shutdown` above 0, `Reactor.RunStopDrain` publishes the drain
scope, fences every Established peer's `writeMu`, reads the message-ID cut `M`,
waits for `bgp-rib` to apply queued sent events (`DrainEventsApplied`),
dispatches `request bgp rib drain-replay` with the epoch and cut, waits up to
the drain deadline, and logs per-peer NLRI deltas.
<!-- source: internal/component/bgp/reactor/drain.go -- RunStopDrain, drainProvenance, splitAndWriteDrainUpdate -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBodyWithDrain -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyOneMessage -->
<!-- source: internal/component/bgp/plugin/drain.go -- handleBGPDrain, verifyBGPDrainOnShutdown -->

Named-commit announcement and withdrawal results count the final writer's accepted
UPDATEs and route directions, not the offered input families. Export policy can
replace a withdrawal with announcements or grow one input into several messages.
If a later split section is refused, earlier accepted messages remain in both
the peer row and aggregate totals. The withdrawals of a family that do not fit one
build buffer together are refused whole with `withdraw-refused`; errors sending a
built withdrawal retain `send-failed`.
Announcement shortfall is judged against its own send results, not announcements
produced by the withdrawal half.

That paragraph is about `SendRoutes`. `request commit end` and `eor` send through
`DispatchNLRIGroups` and `AnnounceEORReport`, and hand both one `PeerReport`. The
reactor opens a row for each matched peer, and settles each withdrawal in it as
sent, waiting, decided by the RIB, not owed, or lost. When a send fails, the row
counts none of that message as sent and lists its routes as lost, because the
flush can fail after the writer accepted the message. A send nobody asks about
passes no report, and pays one nil test.
<!-- source: internal/component/bgp/types/peer_report.go -- PeerReport, Offer, Close, Unwrite -->
<!-- source: internal/component/bgp/types/reactor.go -- EORReportReactor -->

The batch API retains final splitter encoding refusals (NLRI, attributes or MP
overhead too large). They are not the soft warning that no peer negotiated the
family; unrelated transport and soft-error classification is unchanged.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- AnnounceNLRIBatch, commitToPeer, sendWithdrawals -->
<!-- source: internal/component/bgp/reactor/session_paths_limit.go -- commitUpdateSender -->
<!-- test: internal/component/bgp/reactor/ordinary_withdraw_result_test.go TestOrdinaryWithdrawalFinalResult -->
<!-- test: internal/component/bgp/reactor/ordinary_withdraw_result_test.go TestOrdinaryBatchRetainsFinalSplitRefusal -->

## Update Text Parser

The `ParseUpdateText` function parses the "update text" command format for batch route operations:
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- ParseUpdateText -->

```
<section>*
<section>     := <scalar-attr> | <list-attr> | <nlri-section> | <wire-attr>

<scalar-attr> := <scalar-name> (set <value> | del [<value>])
<scalar-name> := origin | med | local-preference | nhop | path-information | rd | label

<list-attr>   := <list-name> (set <list> | add <list> | del [<list>])
<list-name>   := as-path | community | large-community | extended-community

<nlri-section> := nlri <nlri-op>+ | nlri eor                # IPv4 unicast, NLRI and Withdrawn Routes fields
               | mp <family> <nlri-op>+ | mp <family> eor  # MP_REACH_NLRI and MP_UNREACH_NLRI
<nlri-op>      := add <prefix>+ [watchdog set <name>] | del <prefix>+

<wire-attr>    := attr (set <bytes> | del [<bytes>])   # hex/b64 mode only
```

Standalone watchdog commands (separate from update text):
```
request bgp watchdog announce <name> [med <N>] [peer <peer>] [if-exists]   # send all routes in pool to peers
request bgp watchdog withdraw <name> [peer <peer>] [if-exists]             # withdraw all routes in pool from peers
```

### Result Types

```go
type UpdateTextResult struct {
    Groups       []NLRIGroup  // Each nlri section produces a group
    WatchdogName string       // Optional watchdog pool name
}

type NLRIGroup struct {
    Family   family.Family    // ipv4/unicast, ipv6/unicast, etc.
    Announce []nlri.NLRI    // Prefixes to announce
    Withdraw []nlri.NLRI    // Prefixes to withdraw
    Attrs    PathAttributes // Snapshot of attributes at this point
    NextHop  RouteNextHop   // Encapsulates next-hop policy (explicit or self)
}
```
<!-- source: internal/component/bgp/types/types.go -- UpdateTextResult, NLRIGroup -->

### YANG-Driven Attribute Validation

Attribute values in the update text parser are validated against the YANG schema (`ze-bgp-conf.yang`), making YANG the single source of truth for data validation. The `ValueValidator` interface provides the validation, set via `SetYANGValidator()`.
<!-- source: internal/component/plugin/validator.go -- ValueValidator, SetYANGValidator -->

| Attribute | YANG Path | YANG Type | Validation |
|-----------|-----------|-----------|------------|
| `origin` | `bgp.peer.update.attribute.origin` | `enumeration {igp, egp, incomplete}` | Enum check |
| `med` | `bgp.peer.update.attribute.med` | `uint32` | Range check |
| `local-preference` | `bgp.peer.update.attribute.local-preference` | `uint32` | Range check |

The CLI decode path (`ze bgp decode --nlri`) also validates family strings against known AFI/SAFI combinations and hex inputs before dispatching to plugin decoders.

### Key Semantics

- **Attribute accumulation:** Attribute sections accumulate; each `nlri` section captures a snapshot
- **Deep copy:** Each group gets independent copies of attributes (slices AND pointers)
- **Supported families:** `ipv4/unicast`, `ipv6/unicast`, `ipv4/multicast`, `ipv6/multicast`
- **Case-sensitive:** Family strings must be lowercase

### Example

```
origin set igp
nhop set 192.0.2.1
community set [65000:100]
nlri add 10.0.0.0/24 10.0.1.0/24 del 10.0.2.0/24
community add [65000:200]
mp ipv6/unicast add 2001:db8::/32
watchdog pool1
```

Produces 2 groups:
1. IPv4 group with community `[65000:100]`, 2 announce, 1 withdraw
2. IPv6 group with communities `[65000:100, 65000:200]`, 1 announce

### FlowSpec NLRI (RFC 8955)

FlowSpec uses a different syntax than prefix-based families. Instead of prefixes,
it uses match components that describe traffic flows.

**Grammar:**
```
<nlri-section>     := mp <flowspec-family> [rd <value>] <flowspec-op>+
<flowspec-op>      := add <component>+ | del <component>+

<flowspec-family>  := ipv4/flowspec | ipv6/flowspec
                    | ipv4/flowspec-vpn | ipv6/flowspec-vpn

<component>        := destination <prefix>
                    | source <prefix>
                    | protocol <proto-match>+
                    | port <numeric-match>+
                    | destination-port <numeric-match>+
                    | source-port <numeric-match>+
                    | icmp-type <numeric-match>+
                    | icmp-code <numeric-match>+
                    | tcp-flags <bitmask-match>+
                    | packet-length <numeric-match>+
                    | dscp <numeric-match>+
                    | fragment <bitmask-match>+

<numeric-match>    := [&]<op><value>[&<op><value>...]
<op>               := = | != | > | >= | < | <=    # default is =
<proto-match>      := [&]<op><proto>[&<op><proto>...]
<proto>            := tcp | udp | icmp | gre | <number>

<bitmask-match>    := [&][!][=]<flag>[&<flag>...]
<flag>             := syn | ack | fin | rst | psh | push | urg | ece | cwr  # tcp-flags
                    | dont-fragment | is-fragment | first-fragment | last-fragment  # fragment
```

**Successive values are alternatives.** Each value after a keyword is ORed
with the one before it, and `&` ANDs a term with the one before it, written
inside one value (`>8080&<8088`) or leading the next (`>8080 &<8088`). This is
RFC 8955 Section 4.2.1.1: "If unset, the result of the previous {operator,
value} pair is ORed with the current one. If set, it is ANDed." A plain value
leaves the `a` bit clear, and `&` sets it. Numeric and bitmask components read
the same way. Protocol is a numeric component too (`protocol >=tcp&<=udp !=47`),
so a range or a negation survives the JSON-to-text conversion of `encode json`
rather than collapsing to a list of equalities. The same reading holds for Ze's config (`destination-port [ >8080&<8088 =3128 ]`)
and ExaBGP 6.0, whose list text the ExaBGP bridge passes through. Repeating
the keyword (`port >80&<100 port >443&<500`) adds another OR group to the same
component. A leading `&` on the first value, or an `&` with no term after it, is
refused.

<!-- source: internal/component/bgp/plugins/nlri/flowspec/plugin_encode_text.go -- parseNumericComponentText, parseNumericTermsText, parseBitmaskTermsText -->
<!-- source: internal/component/bgp/plugins/nlri/flowspec/plugin_decode.go -- jsonToTextComponents, normalizeJSONValue -->

**Value Ranges (validated at parse time):**

| Component | Range | Bits |
|-----------|-------|------|
| protocol, icmp-type, icmp-code | 0-255 | 8 |
| port, destination-port, source-port, packet-length | 0-65535 | 16 |
| dscp | 0-63 | 6 |

**Bitmask Operators (RFC 8955 Section 4.2.1.2):**

| Syntax | Meaning | Wire Op |
|--------|---------|---------|
| `flag` | match if ANY of the operand's bits is set | 0x00 (INCLUDE) |
| `=flag` | match if ALL of the operand's bits are set; other bits may be set too, `(data AND value) == value` | 0x01 (Match) |
| `!flag` | match if NONE of the operand's bits is set | 0x02 (Not) |
| `!=flag` | match if NOT all of the operand's bits are set | 0x03 (Not+Match) |
| `flag1+flag2` | one operand holding both bits: `syn+ack` is SYN or ACK set, `=syn+ack` is SYN and ACK set | combined value |
| `term1&term2` | two terms, the second ANDed with the first: `syn&ack` is SYN set AND ACK set, `=syn&!rst` is SYN set AND RST clear | 0x40 (And bit) on the second |
| `term1 term2` | two terms ORed: `syn ack` is SYN set OR ACK set | And bit clear |
| `&term` | as its own token, AND with the previous token's last term; refused with no term before it | 0x40 (And bit) |

**Examples:**
```
# Basic FlowSpec: match TCP port 80 to destination
mp ipv4/flowspec add destination-ipv4 10.0.0.0/24 protocol tcp destination-port =80

# Multiple components (AND logic)
mp ipv4/flowspec add destination-ipv4 10.0.0.0/24 source 192.168.0.0/16 protocol tcp

# FlowSpec VPN with RD
mp ipv4/flowspec-vpn rd 65000:100 add destination-ipv4 10.0.0.0/24

# Port range (>=1024 AND <=65535)
mp ipv4/flowspec add destination-port >=1024&<=65535

# Alternatives (80 OR 443), and a range OR a port ((>8080 AND <8088) OR 3128)
mp ipv4/flowspec add destination-port =80 =443
mp ipv4/flowspec add destination-port >8080&<8088 =3128

# TCP flags with operators
mp ipv4/flowspec add tcp-flags syn          # SYN is set (any)
mp ipv4/flowspec add tcp-flags =syn         # SYN is set (all of the operand's bits)
mp ipv4/flowspec add tcp-flags !rst         # RST is NOT set
mp ipv4/flowspec add tcp-flags syn&ack      # SYN is set AND ACK is set
mp ipv4/flowspec add tcp-flags =syn+ack     # the same, as one operand of two bits
mp ipv4/flowspec add tcp-flags syn+ack      # SYN or ACK is set
mp ipv4/flowspec add tcp-flags =syn&!ack    # SYN set AND ACK clear

# Fragment matching
mp ipv4/flowspec add fragment !is-fragment  # NOT a fragment
mp ipv4/flowspec add fragment dont-fragment # DF bit set

# Withdraw
mp ipv4/flowspec del destination 10.0.0.0/24 protocol tcp
```

**FlowSpec Extended Community Actions (RFC 5575 Section 7):**

Actions are specified via extended-community with function syntax:

```
extended-community set traffic-rate <asn> <rate>   # Rate limit (bytes/sec)
extended-community set discard                      # Drop traffic (rate=0)
extended-community set redirect <asn> <target>      # Redirect to VRF
extended-community set traffic-marking <dscp>       # Set DSCP value
```

**Complete FlowSpec Rule Example:**
```
extended-community set traffic-rate 65000 1000000
mp ipv4/flowspec add destination-ipv4 10.0.0.0/24 protocol tcp destination-port =80
```

## Transaction Support

```
request commit start <name>
request commit announce <name> peer <selector> text <update text>
request commit withdraw <name> route <prefix>
request commit eor <name>              # or end, which sends no End-of-RIB
request commit rollback <name>         # discards what the commit holds
```

Transaction flow:
1. `start` opens a named transaction in `CommitManager`
2. `announce` and `withdraw` hold routes in it (nothing is sent)
3. `end` or `eor` sends the withdrawals, then the announcements in the order typed;
   `eor` then sends one End-of-RIB for each family and selector
<!-- source: internal/component/bgp/transaction/commit_manager.go -- CommitManager, Transaction -->

## The Reactor Interface

The seam between a command handler and the BGP engine is `BGPReactor`. Read the
declaration rather than a copy of it: a copy here goes stale on the next method
added, and this one did.

Most methods that reach a peer take the peer selector the command carried;
`SendRawMessage` takes one peer address instead. Every method that puts a
message on a peer's wire also takes the issuer: the attached process that asked,
or the operator who typed the command at the CLI, SSH or REST surface. The issuer
is what the send permission is checked against. Two further wire-writing rails
are not on this interface and carry the issuer the same way,
`ReactorCacheCoordinator.ForwardUpdatesDirect` and
`ReactorRelayCoordinator.RelayStoredRoute`.

A method that carries a `pluginName` beside the issuer is not naming a second
identity. That string is cache accounting, it names the consumer whose acks are
tracked, and it is empty for a caller that is not one. Nothing checks a
permission against it.
<!-- source: internal/component/bgp/types/reactor.go -- BGPReactor -->
<!-- source: internal/component/plugin/types_bgp.go -- ReactorCacheCoordinator, ReactorRelayCoordinator -->

The issuer is a `plugin.Sender`. A process is known by its single plugin name.
A command that Ze's engine issues itself, for no process, has the engine as its
issuer: no configured plugin is that issuer, not even one named `engine`, and
the engine has no authority of the operator.

The zero value means no dispatch path said who issued the command, and the
reactor refuses such a command instead of reading it as the operator. A new
dispatch path therefore sets `CommandContext.Sender`, or every send it makes is
denied and logged.
<!-- source: internal/component/plugin/sender.go -- Sender, SenderOf, EngineSender, SameIssuer -->
<!-- test: internal/component/plugin/sender_issuer_test.go TestEngineIsNotAPluginNamedEngine, TestSenderDestinationPreservesIssuer -->

## Output Format: UPDATE Events

### JSON Format (Command Style)

UPDATE events use the IPC Protocol format with a top-level wrapper and nested structure.
Each address family contains a list of operations grouped by next-hop.

**Announcements:**
```json
{
  "type": "bgp",
  "bgp": {
    "type": "update",
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "update": {
      "message": {"id": 1, "direction": "received"},
      "attr": {
        "origin": "igp",
        "as-path": [65001]
      },
      "nlri": {
        "ipv4/unicast": [
          {"action": "add", "next-hop": "10.0.0.1", "nlri": ["192.168.1.0/24", "192.168.2.0/24"]}
        ]
      }
    }
  }
}
```

**Withdrawals:**
```json
{
  "type": "bgp",
  "bgp": {
    "type": "update",
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "update": {
      "message": {"id": 2, "direction": "received"},
      "nlri": {
        "ipv4/unicast": [{"action": "del", "nlri": ["192.168.1.0/24"]}]
      }
    }
  }
}
```

**Mixed (announce + withdraw in same UPDATE):**
```json
{
  "type": "bgp",
  "bgp": {
    "type": "update",
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "update": {
      "message": {"id": 3, "direction": "received"},
      "attr": {"origin": "igp"},
      "nlri": {
        "ipv4/unicast": [
          {"action": "add", "next-hop": "10.0.0.1", "nlri": ["10.0.0.0/24"]},
          {"action": "del", "nlri": ["172.16.0.0/16"]}
        ]
      }
    }
  }
}
```

### Text Format

```
peer 10.0.0.1 remote as 65001 received update 1 origin igp path 65001 next 10.0.0.1 nlri ipv4/unicast add 192.168.1.0/24
```
<!-- source: internal/component/bgp/format/text_human.go -- appendFilterResultText -->

### NLRI Format by Family

| Family | Simple NLRI | Complex NLRI |
|--------|-------------|--------------|
| ipv4/unicast | `["10.0.0.0/24"]` | `[{"prefix": "10.0.0.0/24", "path-id": 1}]` (ADD-PATH) |
| ipv4/labeled-unicast | - | `[{"prefix": "10.0.0.0/24", "labels": [[100, 1601]]}]` |
| ipv4/mpls-vpn | - | `[{"prefix": "10.0.0.0/24", "rd": "2:65000:1", "labels": [[100, 1601]]}]` |
| l2vpn/evpn | - | `[{"route-type": "mac-ip", "rd": "2:65000:1", "esi": "00:...", ...}]` |
| ipv4/flowspec | - | String representation of FlowSpec rule |

**RD (Route Distinguisher) format:** `<type>:<value>` where:
- Type 0: `0:<asn2>:<assigned>` (e.g., `0:65000:100`)
- Type 1: `1:<ipv4>:<assigned>` (e.g., `1:192.0.2.1:100`)
- Type 2: `2:<asn4>:<assigned>` (e.g., `2:65536:100`)

### Format Options

| Option | Description |
|--------|-------------|
| `format parsed` | Decoded fields only (default) |
| `format raw` | Wire bytes only (hex) |
| `format full` | Both parsed AND raw bytes |

---

## Route Encoding

Routes are encoded using peer's context:

```go
func buildAnnounceUpdate(route RouteSpec, localAS uint32,
                         isIBGP bool, ctx *nlri.PackContext) *message.Update {
    // ctx.ASN4 → 2-byte vs 4-byte AS encoding
    // ctx.AddPath → path ID in NLRI
    // IPv6 → MP_REACH_NLRI (RFC 4760)
}
```

## Session Commands

| Command | Effect |
|---------|--------|
| `plugin session ready` | Signal plugin init complete |
| `plugin session ping` | Health check |
| `plugin session bye` | Disconnect |

### BGP Plugin Configuration

| Command | Effect |
|---------|--------|
| `bgp plugin encoding json` | Set event encoding to JSON (default) |
| `bgp plugin encoding text` | Set event encoding to human-readable text |
| `bgp plugin format hex` | Wire bytes as hex string |
| `bgp plugin format base64` | Positional counted base64 UPDATE lines (`upd ...`); JSON with `raw.message` for control events |
| `bgp plugin format parsed` | Decoded fields only (default) |
| `bgp plugin format full` | Both parsed AND wire bytes |
| `bgp plugin ack sync` | Wait for wire transmission |
| `bgp plugin ack async` | Return immediately (default) |

### Command Serial (ACK Control)

ACK is controlled by serial prefix, not session commands:

```
# No serial = fire-and-forget (no response)
update text next-hop 1.2.3.4 nlri add 10.0.0.0/24

# With serial = get response
#1 update text next-hop 1.2.3.4 nlri add 10.0.0.0/24
→ {"serial":"1","status":"done"}

# Error response
#2 bad command
→ {"serial":"2","status":"error","data":"unknown command"}
```

Response format:
```go
type Response struct {
    Serial  string `json:"serial,omitempty"`  // Correlation ID
    Status  string `json:"status"`            // "done", "error", "warning", or streaming
    Partial bool   `json:"partial,omitempty"` // True for streaming chunks
    Data    any    `json:"data,omitempty"`    // Payload
}
```
<!-- source: internal/component/plugin/types.go -- Response -->

### Response Status Values

| Status | Meaning |
|--------|---------|
| `done` | Command succeeded |
| `error` | Command failed |
| `warning` | Partial success or non-fatal issue (e.g., no peers accepted family) |
| `ack` | Streaming: more data coming |

## Plugin Commands

An external plugin names each command in the `commands` list of
`ze-plugin-engine:declare-registration` at Stage 1. Each name is the path of
a `ze:command` node. The node supplies the summary, explanation, visibility
and argument definitions. The registration can also declare the answer
shape, completion support and timeout.

### Registration

For example, the Python monitor in `examples/plugin/python/acme_monitor.py`
supplies a command module in `schemas`. One entry in its `commands` list is
`{"name":"show acme-monitor target"}`. The node for that path declares a
mandatory `name` leaf, so help shows `show acme-monitor target <name>`.
See [the plugin protocol](../../plugin-development/protocol.md) for a full
Stage 1 message.

<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput, CommandDecl -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- CommandRegistry, Register, UsageLine -->

### Execution Flow

For `show acme-monitor target web`, the dispatcher looks up the registered
path and checks `web` against the node's argument definition. It sends
`ze-plugin-callback:execute-command` to the process that registered the
command. The request carries `"args":["web"]`, the actual argument supplied
by the operator. Any pipe operations the plugin handles travel separately
in `pipe`.

<!-- source: internal/component/plugin/dispatch/command.go -- routeToProcessWithEvents, modelJudgedArgs -->
<!-- source: pkg/plugin/rpc/types.go -- ExecuteCommandInput -->

### Lifecycle

The default timeout is 30 seconds. A command can declare its own timeout
in seconds. The deadline covers the entire answer, including a stream. When
the process exits, Ze removes its commands and cancels its pending requests.

<!-- source: internal/component/plugin/server/dispatch.go -- cleanupProcess -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- DefaultCommandTimeout, unregisterAll -->

See [the process protocol](process-protocol.md) for details.

## Adj-RIB-Out (Plugin Owned)

> **Note:** the engine holds no Adj-RIB-Out. It stores no route at all.

The Adj-RIB-Out that Ze itself keeps belongs to the `bgp-rib` plugin, which
records what each peer was sent and replays it when the session comes back up.
An API program that wants its own view builds it in its own process from the
events the plugin publishes.

`internal/component/bgp/rib/` is not that store and is not a reference
implementation of one. It carries `rib.Route`, a 96-byte transient value the
reactor's `SendRoutes` hands to `CommitService`, and nothing retains it. Its
Adj-RIB-In and Adj-RIB-Out types were deleted once every symbol they declared
was shown to have no non-test caller.

<!-- source: internal/component/bgp/plugins/rib/ribout_entry.go -- ribOutEntry, the per-peer sent-route record -->
<!-- source: internal/component/bgp/rib/route.go -- Route, the transient `SendRoutes` takes -->
<!-- source: internal/component/bgp/transaction/commit_manager.go -- Transaction -->
<!-- source: internal/component/bgp/transaction/announcement.go -- QueueAnnounce -->

See `docs/architecture/pool-architecture.md` for the per-route byte model and
`docs/architecture/bgp/replay-cursor.md` for the replay.

## Route Reflection via API (Cache Pattern)

> **Design history:** summary 148 was retired on 2026-08-01 and was not carried
> into `plan/learned/DESIGN-HISTORY.md`. That file's header gives the
> git-recovery route. What survives of the cache pattern is in its "BGP engine:
> wire encoding and RIB" > Load-bearing invariants: cache `Ack` and `Retain`
> are independent refcount axes, and engine cache ack is cumulative.

Ze implements route reflection through the API, not internally. This enables
external policy engines to make routing decisions.

### Architecture

```
Peer A → Receive UPDATE → Store (wire + msg-id) → API output (partial parse)
                                                            ↓
                                                   External process decides
                                                            ↓
                          API command: "send bgp !<ip> cached 123"
                                                            ↓
Peer B,C ← Send wire bytes directly ← Lookup cache by ID
```

### Key Concepts

| Concept | Description |
|---------|-------------|
| **Message ID** | Unique identifier per message, stored in `WireUpdate.MessageID()` for UPDATEs |
| **JSON Format** | `{"message":{"type":"update","id":N},...}` - common fields in `message` wrapper |
| **Direction** | `"sent"` or `"received"` indicator at top level for all messages |
| **Time-based cache** | Recent updates cached for fast lookup (TTL configurable) |
| **Partial parsing** | Only parse attributes needed for API output |
| **Forward by ID** | API references updates by ID via `send bgp <sel> cached <id>` |
| **`!<ip>`** | Negated selector for "all except this peer" |

### Flow Details

1. **Receive:** Assign msg-id, cache UPDATE, store NLRIs in RIB
2. **API output:** Parse only configured attributes, include msg-id
3. **External decision:** Policy engine decides destinations
4. **Forward command:** `send bgp !<source-ip> cached <id>`
5. **Send:** Lookup cached update, use wire bytes (zero-copy if contexts match)

### API Output with Message ID and Direction

```json
{
  "type": "bgp",
  "bgp": {
    "type": "update",
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "update": {
      "message": {"id": 12345, "direction": "received"},
      "attr": {"as-path": [65001, 65002]},
      "nlri": {
        "ipv4/unicast": [
          {"action": "add", "next-hop": "10.0.0.1", "nlri": ["192.168.1.0/24"]}
        ]
      }
    }
  }
}
```

### Cache Forward Command

```
# Forward update to all peers except source
send bgp !10.0.0.1 cached 12345

# Forward to specific peer
send bgp 10.0.0.2 cached 12345
```

### Attribute and Family Selection

An event carries every path attribute and every address family of its
message. Nothing lets a process ask for a subset: `subscribe` takes event names
only, a `bus { endpoint <name> }` entry sets the event encoding only, and the
ready message carries format, encoding and envelope only. Rendering a subset
would cost less CPU and leave the wire bytes whole for forwarding, but it needs
a selection surface and its wiring to be designed first.
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- rpc subscribe -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- bus endpoint encoding -->

Bus filters on peers select deliveries. Event format, encoding and envelope
are set once for the receiving process in its ready message. Configure those
on the plugin when its events need a different representation.
<!-- source: pkg/plugin/rpc/types.go -- ReadyInput -->
<!-- source: internal/component/plugin/server/bus_catalog.go -- registerReceiveDeclarations -->
<!-- source: internal/component/bgp/types/contentconfig.go -- ContentConfig -->

This selection is not what a policy filter reads. A plugin filter is sent the
route fields it declared in `reads`, independently of the process’s event format
("The Route Fields of filter-update" in `docs/plugin-development/protocol.md`).
<!-- source: internal/component/bgp/policyview/fields_json.go -- AppendFields -->

### RFC 9234 Role Tagging (Planned)

RFC 9234 (BGP Role) enables route decisions **without parsing attributes**:

```
Peer A (Role: Customer) → Receive → Tag with role → API output (role + update-id)
                                                            ↓
                                      External process decides based on ROLE
                                                            ↓
                             API command: "send bgp !<ip> cached 123"
```

Each route carries a `RouteTag`:
- `SourceRole` - RFC 9234 role (Provider/RS/RS-Client/Customer/Peer)
- `SourcePeerIP` - for `!<ip>` selector
- `HasOTC` / `OTCValue` - Only To Customer attribute (RFC 9234 Section 5)

With role tagging, decisions can be made without parsing AS_PATH, communities, etc.

### Wire Cache Value

Unlike locally-originated API routes, **received updates** benefit from wire caching:

| Route Type | Wire Cache | Reason |
|------------|------------|--------|
| API-originated | ❌ | Built from command, per-peer encoding |
| Received | ✅ | Forward by ID uses original wire bytes |

### Zero-Copy Forwarding

When forwarding by update-id:
1. Lookup cached update by ID
2. Check context compatibility (`sourceCtxID == destCtxID`)
3. If compatible: return `wireBytes` directly (zero-copy)
4. If not: re-encode with destination context

---

## Design Note: API Routes and Encoding

API routes are **locally originated** - they have no source wire bytes to cache.
This is correct behavior, not a limitation:

- **Zero-copy** is for route reflection (forwarding received routes)
- **API routes** are created from text commands, then encoded per-peer
- **Per-peer encoding** is required anyway (iBGP vs eBGP AS_PATH, next-hop-self, ADD-PATH)

The current flow builds UPDATEs with each peer's `PackContext`, which is RFC-correct.

## Peer Lifecycle Callbacks

The reactor notifies observers when peers change state via the unexported
`peerLifecycleObserver` interface:

```go
type peerLifecycleObserver interface {
    OnPeerEstablished(peer *Peer)
    OnPeerClosed(peer *Peer, closed sessionClose)
}
```
<!-- source: internal/component/bgp/reactor/reactor.go -- peerLifecycleObserver -->

`sessionClose` carries the close reason the plugins read and the RFC 4271
Section 8.1 number of the FSM event that closed the session (zero when no
event applies). The external callback below receives the reason alone.
<!-- source: internal/component/bgp/reactor/peer_close.go -- sessionClose, sessionCloseFor -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- callbackAdapter -->

### Registration

An observer outside the reactor package cannot name `*Peer`, so it registers
the any-typed `registry.PeerLifecycleCallback` instead. `callbackAdapter`
wraps it as a `peerLifecycleObserver` and `addPeerObserver` appends it.

```go
reactor.AddPeerLifecycleCallback(callback)
```
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- AddPeerLifecycleCallback, callbackAdapter, addPeerObserver -->
<!-- source: internal/component/plugin/registry/interfaces.go -- PeerLifecycleCallback -->

Observers are called synchronously in registration order. Implementations MUST NOT block.

### API State Observer

The `apiStateObserver` is automatically registered when API server starts. It emits state messages to all configured processes:

**Text format:**
```
peer 192.0.2.1 remote as 65001 state up
peer 192.0.2.1 remote as 65001 state down
```

**JSON format:**
```json
{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"local":{"address":"192.0.2.2","as":65000},"name":"","remote":{"address":"192.0.2.1","as":65001}},"state":"up"}}
{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"local":{"address":"192.0.2.2","as":65000},"name":"","remote":{"address":"192.0.2.1","as":65001}},"state":"down","reason":"notification"}}
```
<!-- source: internal/component/bgp/format/text_human.go -- appendStateChangeText -->
<!-- source: internal/component/bgp/format/text_json.go -- appendStateChangeJSON -->

### Close Reasons

The reactor derives the reason once per session, in the down, after every
UPDATE the session buffered was published or failed: from whether a
NOTIFICATION crossed the wire, from whether the session's received UPDATEs
could all be published, and from the FSM event of the transition that left
Established. A NOTIFICATION decides first, a failed publication second.

| Reason | Trigger |
|--------|---------|
| `notification` | A NOTIFICATION was sent to, or received from, the peer on this session |
| `adj-rib-in-invalid` | No NOTIFICATION, and ze could not publish some UPDATE the peer sent on this session: the Cease ze sends for it was not written, or the session had already ended |
| `tcp-failure` | No NOTIFICATION, and the transport ended (RFC 4271 Section 8.1 Event 18) |
| `local-close` | No NOTIFICATION reached the peer, and ze closed the session on any other event |
| `removed` | The peer was removed from the configuration (no FSM event) |

Graceful Restart retains a GR-capable peer's routes on every close except
`notification`, `adj-rib-in-invalid` and `removed` (RFC 4724 Section 4). A
plugin asks `rpc.ReasonForbidsRetention` rather than comparing reasons. BMP
maps the reason to its Peer Down reason code (RFC 7854 Section 4.9);
`adj-rib-in-invalid` is a local close with no NOTIFICATION, reason 2.
<!-- source: internal/component/bgp/plugins/gr/gr.go -- handleStructuredState, handleStateEvent -->
<!-- source: internal/component/bgp/reactor/peer_close.go -- sessionCloseFor -->
<!-- source: internal/component/bgp/reactor/peer_session_end.go -- sessionDown, sessionLeave.close -->
<!-- source: pkg/plugin/rpc/enums.go -- ReasonNotification, ReasonAdjRIBInInvalid, ReasonTCPFailure, ReasonLocalClose, ReasonPeerRemoved, ReasonForbidsRetention -->

### Flow

```
FSM callback (peer_run.go)
    │ State changes from/to Established; a close derives sessionClose
    ▼
Peer.reactor.notifyPeerEstablished/Closed()
    │ Copy observers, iterate
    ▼
apiStateObserver.OnPeerEstablished/Closed()
    │ Build PeerInfo, call Server
    ▼
api.Server.OnPeerStateChange(peer, "up"/"down")
    │ appendStateChangeText or appendStateChangeJSON per process encoding
    ▼
Process stdin
```

---

## RIB Plugin and Route Replay

The RIB plugin (`internal/component/bgp/plugins/rib/`) tracks routes received from peers (Adj-RIB-In) and sent to peers (Adj-RIB-Out), replaying outgoing routes on session re-establishment.

### RIB Plugin Features

| RIB | Purpose | Events |
|-----|---------|--------|
| Adj-RIB-In | Routes received FROM peers | `update` (received) |
| Adj-RIB-Out | Routes sent TO peers | `sent` |

### RIB Flow

```
Session A established
    │ API sends route1
    ▼
Engine sends UPDATE to peer
    │ RIB receives "sent" event with route1
    ▼
RIB stores: ribOut[peerAddr][prefix] = route1
    │
    ▼ Session A teardown
    │
    ▼ Session B establishes
    │
RIB receives "state up"
    │ Looks up ribOut[peerAddr]
    ▼
RIB replays: "send bgp <selector> update text next-hop <nh> (nlri | mp <family>) add <prefix>"
    │
    ▼
RIB signals: "request peer <addr> plugin session ready session <captured-token>"
```

### API Sync Protocol

Named processes report the end of their peer-up replay for the captured Session.
Reporters that declare `FencesLiveForwards` hold the destination's replay fence. The
live forwards and Ze's automatic End-of-RIB wait behind it. A process that only
creates routes holds neither (owner ruling, 2026-09-18).

1. **Session establishment:** `enterEstablished` closes the session's queueing
   gate (`Session.sendingInitialRoutes`) and marks its marker owed
   (`Session.initialSyncEOROwed`) before it publishes Established. Both facts
   belong to the session, so a sync can only clear its own session's facts,
   never those of the session that replaced it.
2. **Engine names the processes that report:** `Peer.initialUpdateReporters`
   keeps an endpoint from the peer's compiled bus filter (`DeliveryGraph`) when
   three facts hold together. The compiled filter admits a route-push rail
   (`bgp:update` or `bgp:raw`, `MayPushRoutes`). The plugin DECLARES
   `Registration.SignalsSessionReady`. The compiled filter admits `bgp:state`
   delivery from this peer (`ReceivesPeerState`).
3. **resetAPISync(names):** the peer stores those NAMES as the reports it
   expects for this session, and credits each report to the process that sent
   it. Names rather than a count, because a count is fungible: a process the
   peer attaches for events alone would answer for one that still owes routes.
4. **Plugins do their peer-up work:** bgp-rib replays the routes it stored for
   this peer after "state up", retaining that event's `initial-replay` token.
5. **Each named process reports ready:**
   `"request peer <addr> plugin session ready session <captured-token>"`.
   A plugin with nothing to send reports too. It must use the original UP
   event's nonzero token, never fetch the replacement session's token at completion.
6. **SignalPeerAPIReady:** under the peer's session lock, the engine validates
   that token against the current, non-retired Session before crediting the
   sending process. Missing, stale and retired receipts return an error without
   releasing queued work. A credited report is recorded in the expectation
   set, and nothing waits on the set itself. The last `FencesLiveForwards` reporter
   lowers the replay fence (`Peer.creditAPIReadyContext`, `Peer.lowerReplayFence`),
   and the marker of step 9 waits for that.
   Explicit operator readiness remains a no-op and cannot credit a process.
7. **sendInitialRoutes writes what it owns:** config static routes,
   default-originate, the peer-up barrier, then the family routes. It runs on
   the session's one sync goroutine, started through the session's latch
   (`spawnInitialSync`), and writes only to that session. The FSM callback
   starts that goroutine before the peer-up notification of step 4, and the
   sync waits for the notification to return before it writes
   (`Session.awaitInitialSyncStart`). It goes ahead of the notification only
   when a writer the engine joins is parked behind the session's gate, as a
   replay `bgp-adj-rib-in` joins from its peer-up handler is: that sync reads
   the barrier, and sends its End-of-RIB, once the notification has returned
   (`docs/architecture/plugin/plugin-system.md`, "Peer-up barrier"). The runOnce
   session-end defer joins the goroutine before it clears `Peer.session`.
8. **drainAndCloseQueueGate:** the opQueue is drained and new work no longer
   joins the engine's initial-sync queue. An announce or withdrawal that read
   `shouldQueue()` before this point and reaches `QueueAnnounce`,
   `queueAnnounceBatch` or `queueWithdrawBatch` after it is refused with
   `errQueueGateOpen`, because nothing drains the queue again, and the batch
   rail sends the whole command directly instead (`queueGateClosedLocked`,
   `reactor_api_batch.go`). A queued withdrawal keeps the command it came from
   (`queuedWithdrawal`) and the drain frames the command's run of withdrawals
   at send time through `writeBatchWithdrawUpdate`, so it is the same UPDATE,
   attributes included, that the direct write would have sent: one command
   never reaches the wire in two shapes chosen by timing. The separate live-forward replay fence
   remains held until its named reporters finish. A teardown queued during this
   drain's sends stops it as it stops the first drain (`runQueuedTeardown`: the
   End-of-RIB when no fence owner still owes first routes, then the NOTIFICATION,
   then the gate opens), and steps 9 and 10
   do not run. A teardown that names an earlier session is dropped. A
   peer-level teardown that finds the session already gone is kept at the
   head of the opQueue for the next session, which it ends (logged at Info
   naming the peer). The routes queued behind it are cleared then, unsent.
9. **End-of-RIB, then the marker fact clears:** the sync waits until the replay
   fence is down (`Peer.awaitFirstRoutes`), sends one marker per negotiated family,
   and the session's `initialSyncEOROwed` goes false. The wait holds no lock and no
   route, and ends with the session. A session with fence owners gets its marker
   through the peer's forward queue, behind what they left there. One without gets it
   at once. No process outside the fence is waited for: one that only creates routes
   is treated like a peer (owner ruling, 2026-09-18).
   [What the marker orders](../behavior/peer-lifecycle.md#what-the-end-of-rib-marker-orders-and-what-it-does-not)
   has the rule and its RFC ground.
10. **AnnounceEOR guard:** a marker from another producer (a plugin, the route
    server) is suppressed while `shouldQueue()` is true OR the current session's
    marker is owed (`initialSyncMarkerOwed`).
    The caller is told the marker was handled, the suppression is logged, and
    the peer's own `sendInitialRoutes` marker covers the family.
11. **Route refresh markers queue with the routes:** a BoRR or EoRR sent while
    `shouldQueue()` is true joins the opQueue (`sendRefreshMarker`) instead of
    leaving at once, and both drains write it in its place. A route refresh
    answered during the sync therefore reaches the wire as BoRR, the routes,
    EoRR, so the peer never purges a route that was still queued (RFC 7313
    Section 4). A queued marker is counted in `PeerStats.RefreshSent` and
    published as a sent `bgp:refresh` event when it is written, and one left
    from an earlier session is neither: it is dropped.
The declaration in step 2 is VOLUNTARY (owner directive, 2026-09-02). A plugin
declares it when its routes belong to the peer's initial routing update and it
reports when they are out. A plugin that pushes routes on its own schedule
declares nothing and is never waited for. An external plugin makes the same two
declarations at Stage 1. One that declares `FencesLiveForwards` as well as
`SignalsSessionReady` holds the fence, and the End-of-RIB waits for its report. One
that does not is never waited for. The in-tree declarers of `SignalsSessionReady` are
`bgp-rib`, `bgp-rs`, `bgp-adj-rib-in`, `bgp-watchdog` and `bgp-rr`; each
replays into an establishing peer and reports at the end of that replay.
<!-- source: internal/component/plugin/registry/registry.go -- FencesLiveForwards -->

Declaring is not enough on its own, which is why the peer-state grant is the
third fact. A process reports FROM the peer-up event, the only moment it can
know an initial routing update started, so a binding with no state grant leaves
its plugin unable to push into that update and unable to report it. Naming such
a binding used to hold the peer's End-of-RIB for a fixed 2s on every
establishment, which is one of the two reasons the wait was removed: a barrier
whose only failure mode is a timeout teaches nothing when it fires, and every
report it was still waiting for is a route that arrives after the marker
instead of before it.

**The declaration is looked up under the plugin's registration identity, never
an endpoint alias or `run` spelling.** An endpoint such as
`bus { endpoint rs { internal bgp-rs; } }` runs under endpoint name `rs`, while
its compiled registration identity is `bgp-rs`. `registry.SignalsSessionReady`
reads the registration identity directly, and the runtime seam on the plugin
server (`(*Server).declaresSessionReady`) resolves any endpoint name to its
authenticated registration identity (for compiled-in plugins, from the
`internal` leaf; for external programs, from its Stage 1 declaration). Identity
and transport are separate: running `internal bgp-rs; process separate;` keeps
the same registration identity as running in-daemon, while a foreign `external`
endpoint named `bgp-rs` takes nothing from the compiled registration.

<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.initialUpdateReporters at Established -->
<!-- source: internal/component/plugin/registry/registry.go -- Registration.SignalsSessionReady, registry.SignalsSessionReady -->
<!-- source: internal/component/plugin/server/events.go -- (*Server).declaresSessionReady -->
<!-- source: internal/component/plugin/resolve.go -- RegistryNames, RegistryName -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- spawnInitialSync, sendInitialRoutes, drainAndCloseQueueGate -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- enterEstablished -->
<!-- source: internal/component/bgp/reactor/api_sync.go -- peerUpBarrierTimeout -->
<!-- source: internal/component/bgp/reactor/peer.go -- Peer.resetAPISync, Peer.SignalAPIReady, Peer.initialSyncMarkerOwed -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- AnnounceEOR -->

**The queueing gate and the owed marker are two facts, and steps 8 to 10 are
where the difference shows.** `sendingInitialRoutes` says the initial sync is
still writing the routes it owns, and it gates queueing and the forwarding
rails. `initialSyncEOROwed` says the marker is still owed, and it gates the
marker alone. One flag carried both until 2026-08-30, so any hold taken before
the marker also held the queueing window open: measured on 2026-08-08, a 500ms
hold made `test/plugin/role-otc-rs-withdraw-eor.ci` deliver the same relayed
route to the destination peer TWICE. Splitting the facts is what lets the
barrier cover every route-pushing binding without widening that window.
<!-- source: internal/component/bgp/reactor/session.go -- Session.sendingInitialRoutes, Session.initialSyncEOROwed -->

```go
// In sendInitialRoutes(session), once the routes this goroutine owns are on the wire.
if p.drainAndCloseQueueGate(session, addr, opMaxMsgSize) { // Queueing gate opens HERE.
	return // A queued teardown ended the session.
}
wakeFirst := start == initialSyncStartGateWaiter || p.firstRoutesOwned()
if wakeFirst {
	p.wakeForwardOverflow() // The parked UPDATEs can hold the replay of a fence owner.
}

// The wait for a peer-up notification that still runs, and the case of
// manual-eor, which sends no marker and waits for nothing, are left out here.

// Waits until the replay fence is down, and for no process outside the fence.
place := p.awaitFirstRoutes(session)
if place == markerSessionEnded {
	session.initialSyncEOROwed.Store(false)
	return // The session ended, so it gets no marker.
}
// One End-of-RIB per negotiated family. With fence owners the markers go through
// the peer's forward queue. Without any they are written at once.
p.sendInitialMarkers(session, addr, nc.Families(), place)
session.initialSyncEOROwed.Store(false)
if !wakeFirst {
	p.wakeForwardOverflow() // The parked UPDATEs go out after the markers.
}
```
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendInitialRoutes -->
<!-- source: internal/component/bgp/reactor/initial_sync_marker.go -- awaitFirstRoutes, sendInitialMarkers -->

---

## API Config Session Delta Commits

`api.ConfigSessionManager` orchestrates configuration editing sessions shared by
REST (`/api/v1/config/sessions`), gRPC (`ZeConfigService`), and gNMI
(`Server.Set`). Opening a session (`ConfigSessionManager.Enter`) switches the
underlying `*cli.Editor` into in-memory delta-tracking mode
(`Editor.EnableDeltaTracking`), which snapshots the opening committed tree and
records leaf edits, deletions, leaf-list member operations, and structural
operations in memory without writing `.change.<user>` files on disk (keeping
`aaa.ReservedSharedAPIUsername` safe and avoiding filesystem session-ID
collisions or abandoned-draft deadlocks).

At commit (`ConfigSessionManager.Commit`), work is serialized inside
`confirm.WriteOutside` (or `ConfigSessionManager.commitMu` when no confirm
window is installed). Inside that critical section, `Editor.StageDeltaCandidate`
(stored mode) or `Editor.CommitDelta` (storeless mode) reloads the latest
committed configuration, checks STALE committed overlaps against the session's
recorded delta (ignoring uncommitted interactive drafts and never allowing
`Origin.Force` to bypass stale conflicts), masks conflicting values fail-closed
through `config.DisplayValueAtPath`, and returns `*contract.ConflictError`
(wrapped into `*api.ConfigConflictError`) without staging anything when an
overlap exists. When edits are disjoint, the editor replays the delta onto the
latest committed tree, runs `RejectMaskedSecretLeaves`, password hashing, the
caller's `validate(latestCommitted, mergedCandidate)` hook, and
`sourceaccess.CheckCommitLockout` against the actual merged candidate before
staging. `ConfigSessionManager.commitSession` invokes `onCommitWithOrigin` ahead
of `onCommit` and calls `Editor.ClearCandidate` on reload failure from either
hook so no dangling staged candidate pointer remains.

`ConfigSessionManager.Verify` asks `Editor.VerifyDelta`, which makes the same merge
with the same checks over the configuration that is committed now, and writes
nothing. So a verify gives the refusal that the commit would give, and the live
verify of the daemon gets the merged text, never the session's own candidate.

Each transport maps `*api.ConfigConflictError` to its native conflict contract:
REST `writeSessionError` answers HTTP `409 Conflict` with JSON `status`, a
3-part operator `error`, and a kebab-case `conflicts` array (keeping the session
open); gRPC `sessionStatusError` answers `codes.Aborted` with a 3-part operator
error (keeping the session open); and gNMI `Server.Set` answers `codes.Aborted`
with a 3-part operator error directing `Get` + retry `Set` while its deferred
`discardSession` cleans up the ephemeral session.
<!-- source: internal/component/api/config_session.go -- ConfigSessionManager, ConfigEditor, ConfigConflictError, ConfigConflictItem, ConfigSessionManager.Enter, ConfigSessionManager.Commit, ConfigSessionManager.Verify, ConfigSessionManager.commitSession -->
<!-- source: internal/component/cli/editor_delta.go -- Editor.EnableDeltaTracking, Editor.StageDeltaCandidate, Editor.CommitDelta, Editor.VerifyDelta, Editor.ClearCandidate -->
<!-- source: internal/component/cli/editor_delta_conflicts.go -- deltaStaleConflicts -->
<!-- source: internal/component/cli/editor_delta_record.go -- deltaSet, deltaDelete -->
<!-- source: internal/component/cli/contract/contract.go -- Conflict, ConflictError, ConflictStale -->
<!-- source: internal/component/api/rest/server.go -- RESTServer.handleConfigCommit, writeSessionError, configConflictResponse -->
<!-- source: internal/component/api/grpc/server.go -- zeConfigServiceImpl.CommitSession, sessionStatusError -->
<!-- source: internal/component/gnmi/set.go -- Server.Set, discardSession -->

## gNMI Transport

Ze implements a gNMI (gRPC Network Management Interface) server as an independent component (`internal/component/gnmi/`). gNMI provides industry-standard YANG-modeled device management, making Ze addressable by the same tooling used for Cisco, Juniper, and Arista devices (gnmic, Ansible, controllers).

The gNMI transport is default-on but compile-out-able behind `ze_gnmi`. The hub reaches it through `gnmi_infra.go`; with the tag absent, the service hook is nil and the generated plugin imports drop `internal/component/gnmi`, `internal/component/gnmi/yang`, and `internal/plugins/gnmi-cmd/yang`, so `show gnmi` and `environment { gnmi {} }` are absent rather than partially registered.
<!-- source: feature-gates.txt -- ze_gnmi -->
<!-- source: cmd/ze/hub/gnmi_infra.go -- gnmiBuild, gnmiReloadNotify -->
<!-- source: internal/component/plugin/all/all_ze_gnmi.go -- gated gNMI imports -->

The gNMI server runs on a separate port (default 9339) with independent TLS and auth configuration. It supports Capabilities, Get, Set, and Subscribe (ONCE + STREAM) RPCs. REST, gRPC, and gNMI all pass path words through `ConfigSessionManager.SetSegments`/`DeleteSegments` to preserve IP addresses in list keys (the former dot-separated `splitPath` was removed because it broke on addresses). An update the session refuses (a list key outside its type, a path the schema does not hold, or a set on the name of a list or plain container) ends the Set with `InvalidArgument`, its message the operator error unchanged so its fix stays the last line (`updateRefusal`); a value refusal surfaces at commit, through the validation hook REST and gRPC share (`ValidateContent`), as `Aborted` (`commit: config validation failed: ...`); and a stale concurrent overlap surfaces as `Aborted` with a 3-part operator error while discarding the ephemeral session. The refusal's shape is "Value refusals" in `docs/architecture/config/yang-config-design.md`.
<!-- source: internal/component/gnmi/set.go -- Server.Set, applyUpdate, updateRefusal, discardSession -->

Configuration is YANG-modeled under `environment { gnmi { enabled; auth-mode; secret; tls { cert; key; } server <name> { ip; port; network-instance; } } }` with env var overrides (`ze.gnmi.enabled`, `ze.gnmi.listen`, `ze.gnmi.auth-mode`, `ze.gnmi.secret`, `ze.gnmi.tls.cert`, `ze.gnmi.tls.key`). The shared-secret leaf is `secret` with no `token` alias. `Server.Serve` opens every configured `server` entry (each in its declared `network-instance`, defaulting to `default`) via `vrffollow.Listen`/`vrfnet.Listen`, and `Server.Reconfigure` adds, moves, or closes listeners live on reload (an empty endpoint list closes every open listener while keeping the server alive so re-enabling or rollback reopens them). `auth-mode` selects one of two modes (default `user`):

- **`user` (default)**: authenticates each RPC or stream through the live AAA chain (`Service: "gnmi"`, registered via `internal/component/gnmi/register_login_service.go`) using lowercase `username` and `password` gRPC metadata keys (what `gnmic --username --password` sends). Missing metadata, unknown users, wrong passwords, and `login-service` exclusions all answer one uniform `Unauthenticated` message so accounts and policies cannot be enumerated.
- **`secret`**: requires `authorization: Bearer <secret>` metadata (case-insensitive `Bearer` scheme, constant-time SHA-256 comparison against `environment gnmi secret`) and attaches `ReservedSharedAPIUsername` with read/write authority.

Both modes authenticate every RPC, on loopback too. A `user`-mode listener opens with no local user, because the login server may be remote, and refuses every call until a login succeeds. Non-loopback listeners also require TLS (`cert` and `key`), enforced in `Server.Serve` (`checkGNMIListenAddrs`) as defense in depth alongside the boot-time management-listener guard (`cmd/ze/hub/mgmt_guard.go`), matching gRPC's `checkGRPCListenAddr`. Per design decision D-5, plaintext gNMI remains permitted on loopback (`127.0.0.0/8`, `::1`) only; non-loopback listeners always require TLS. Naming either TLS file asks for TLS: `Server.Serve` loads the pair before it listens (`internal/component/gnmi/tls.go`), and a half-named pair, an unreadable file or an invalid pair returns an operator error and binds nothing, so gNMI never serves clear text over a config that named TLS. The hub then starts no gNMI and the daemon keeps running.

Every RPC enforces per-operation authorization against the authenticated caller's authorizer before reading or editing configuration: `Get` and `Subscribe` require `show config running` (`api.CommandShowConfigRunning`), and `Set` checks every required `plugin.ConfigAuth*` permission (`config edit`, `config set` for updates/replaces, `config delete` for deletes, and `config commit`) through shared `api.AuthorizeConfigWrite` before opening a session with `Sessions.Enter`. Open `Subscribe` STREAM subscriptions for local users (and remote users carrying a `LoginSet`) periodically and before each notification re-verify `LocalUsers`, `UserGeneration`, and `aaa.CheckLoginSet(..., "gnmi")`, ending the stream with `Unauthenticated` when the local user is removed or edited or `"gnmi"` is withdrawn from its login-service set.

Both `user` and `secret` modes apply refused-login rate limiting for each client (`internal/core/authlimit`, default 10 failures per minute, attempts in flight included), answering `ResourceExhausted` once exceeded and incrementing `ze_gnmi_login_refused_total{reason}` (`reason` in `{"credential", "limit"}`). A request that offers no credential is refused without taking a slot, and a loopback client is limited like any other. A refusal at the limit is logged under `doctor-login-limited` and writes no audit entry. Rejected credentials record `auth-fail` audit entries (naming the attempted username in `user` mode and never logging passwords or secrets), and committed `Set` operations record `config-commit` entries under surface `gnmi` with the authenticated caller's `Username` as actor.
<!-- source: internal/component/gnmi/server.go -- checkGNMIListenAddrs, Server.Reconfigure -->
<!-- source: internal/component/gnmi/auth.go -- Server.checkAuth, Server.authorizeConfigRead, Server.streamCallerAllowed, Server.recordAuthFailure -->
<!-- source: internal/component/gnmi/set.go -- requiredConfigWriteOps, Server.Set -->
<!-- source: internal/component/gnmi/register_login_service.go -- loginServiceGNMI -->
<!-- source: internal/component/api/config_auth.go -- AuthorizeConfigWrite -->

Ze serialises config one way, as JSON, and answers in either JSON encoding: Capabilities advertises JSON and JSON_IETF. The gNMI specification puts no constraint on `JSON` beyond being valid JSON, and Section 2.3.1 says "Both the client and target MUST support the `JSON` encoding as a minimum." So one serialisation serves both, and only the TypedValue member differs: `json_val` for JSON, `json_ietf_val` for JSON_IETF. JSON is the proto3 zero value, so a request that leaves `encoding` unset is answered in JSON (Section 3.3.1: "If the encoding is not specified, JSON MUST be used."), and gnmic's default `--encoding json` works with no flag. A STREAM subscriber in JSON receives a copy of each shared change notification with its values rewrapped as `json_val`, never a mix of the two. A Get or a Subscribe that asks for BYTES, PROTO, ASCII or an encoding number this build does not name is refused with `Unimplemented` naming the requested encoding and the fix, as Section 3.3.1 requires.
<!-- source: internal/component/gnmi/capabilities.go -- answerEncodingFor, supportedEncodings, answerEncoding.typedValue, answerEncoding.notification -->

Subscribe STREAM delivers change notifications from both gNMI Set operations and external config commits (web, CLI, managed). External commits trigger a generic config-reload notification via the `ChangeNotifier`, which is wired into the hub's `reloadAfterCommit` hook.

A `ze:sensitive` leaf reaches a gNMI client only in its `$9$` form. The running tree holds every sensitive key decoded, so Get and Subscribe ONCE read the copy `config.EncodeSecrets` returns, in which each such leaf carries the `$9$` text it was parsed from, or a fresh encoding when it had none. The STREAM notification that echoes a Set goes to every subscriber, so `publishedUpdate` replaces a value written at a sensitive leaf with its `$9$` form (`config.SecretValueAtPath`) before it is broadcast, and falls back to the mask placeholder should the path or value fail to convert. Set accepts `$9$`: `Editor.SetValue` decodes it to the key (`config.DecodeSecretText`) and records the text as the leaf's stored spelling, so every writer prints it back as written.
<!-- source: internal/component/gnmi/get.go -- Get -->
<!-- source: internal/component/gnmi/subscribe.go -- handleSubscribeOnce -->
<!-- source: internal/component/gnmi/set.go -- notifySetResults, publishedUpdate -->
<!-- source: internal/component/cli/editor_commands.go -- decodeSecretValue, keepStoredSecret -->
<!-- source: internal/component/config/secret_text.go -- EncodeSecrets, SecretValueAtPath, DecodeSecretText -->

Prometheus counters: `ze_gnmi_requests_total{rpc}`, `ze_gnmi_subscribe_active`, `ze_gnmi_errors_total{rpc,code}`, `ze_gnmi_login_refused_total{reason}` (`reason` in `{"credential", "limit"}`).

`Serve` installs one unary and one stream interceptor chain regardless of `auth-mode`, and the panic boundary is the first link of each, outside `authUnaryInterceptor`/`authStreamInterceptor`: grpc-go recovers nothing, and a plain `grpc.UnaryInterceptor` would sit outside any chain. A Ze defect met in one call or stream ends that call with `Internal` and a plain message; the panic is logged, counted in `ze_task_panics_total{component="gnmi",task="rpc"}` and crash-recorded, and the listener and every other call keep running. Every Subscribe mode runs on the stream handler's goroutine, so the boundary covers the whole stream. Set discards its config session on every way out but a commit, the contained panic included.
<!-- source: internal/component/gnmi/panic_guard.go -- containUnaryPanic, containStreamPanic -->
<!-- source: internal/component/gnmi/server.go -- Serve -->
<!-- source: internal/component/gnmi/metrics.go -- initGNMIMetrics -->

CLI: when `ze_gnmi` is compiled in, `show gnmi` returns server status (`enabled`, `listeners` with `name`, `address`, `network-instance`, and `state`, `auth-mode`, `secret-set`, `tls-configured`, `subscribers`).
<!-- source: internal/component/gnmi/show.go -- handleShowGNMI -->
<!-- source: internal/component/gnmi/server.go -- ServerStatus, Server.Status -->

## Files

| File | Purpose |
|------|---------|
| `internal/component/plugin/server/server.go` | Plugin server lifecycle and client handling |
| `internal/component/plugin/server/startup.go` | Five startup phases and 5-stage handshake |
| `internal/component/plugin/process/process.go` | Internal and external plugin process lifecycle |
| `internal/component/plugin/process/delivery.go` | Event queue and batched delivery |
| `internal/component/plugin/server/dispatch.go` | Plugin-to-engine RPC dispatch |
| `internal/component/plugin/dispatch/rpc_register.go` | Built-in RPC registration |
| `internal/component/plugin/server/events.go` | Event and NLRI routing |
| `internal/component/plugin/server/session.go` | Session handlers (ready, ping, bye) |
| `internal/component/plugin/stage1/schema.go` | SchemaRegistry (YANG RPC/notification indexing) |
| `internal/component/plugin/ipc/rpc.go` | Engine-side PluginConn wrapper |
| `internal/component/plugin/ipc/tls.go` | External TLS connect-back transport |
| `internal/component/plugin/registry/registry.go` | Compile-time plugin registry |
| `internal/component/bgp/route/route.go` | Route attribute/NLRI parsing |
| `internal/component/plugin/types.go` | ReactorInterface, RouteSpec |
| `internal/core/ipc/dispatch.go` | RPCDispatcher (wire-method exact-match) |
| `internal/component/config/yang/rpc.go` | YANG RPC/notification extraction |
| `pkg/plugin/rpc/conn.go` | Newline-framed RPC connection |
| `pkg/plugin/rpc/mux.go` | Bidirectional RPC multiplexer |
| `pkg/plugin/rpc/bridge.go` | DirectBridge in-process hot path |
| `pkg/plugin/sdk/` | Callback-based SDK for plugin authors |
| `internal/component/bgp/plugins/rib/rib.go` | RIB plugin (Adj-RIB-In/Out, route replay) |
| `internal/component/bgp/reactor/reactor.go` | AnnounceRoute, PeerLifecycleObserver |
| `internal/component/bgp/reactor/peer.go` | FSM callback, reactor notification, API sync |
| `internal/component/bgp/reactor/session.go` | Session lifecycle, teardown handling |
<!-- source: internal/component/plugin/server/ -- server, command, handler packages -->
<!-- source: internal/core/ipc/dispatch.go -- RPCDispatcher -->

## Facts

Three kinds of fact. What the gNMI clients the transport is tested against do,
read at the version named. What the bus does with a central
`bus { participant <path> }` entry, read in Ze's code at the date given. And what
the libraries under REST and gRPC do with a request before Ze sees it, read at
the version `go.mod` names.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| gnmic sends a target's username and password as outgoing gRPC metadata under the lowercase keys `username` and `password`, each key only when its configured value is non-empty. It attaches them to Capabilities, Get and Set, and to a Subscribe stream when the stream is opened; a poll reuses the open stream and attaches nothing. A target takes the global username and password (the `--username` and `--password` flags) only when it sets none of its own. Exception: when the target's `auth-scheme` is set, gnmic sends neither key. It sends per-RPC credentials instead, built as a static token whose type is the scheme and whose value is the base64 encoding of `username:password`. The two key names are gnmic's choice: the OpenConfig gNMI authentication document says only "credentials (username/password) in the metadata" and names no key (`standards/rfc/full/openconfig-gnmi-authentication.txt`). | https://github.com/openconfig/gnmic v0.49.1 pkg/api/target/target.go, https://github.com/openconfig/gnmic v0.49.1 pkg/api/target/subscribe.go, https://github.com/openconfig/gnmic v0.49.1 pkg/config/targets.go, internal/component/gnmi/gnmic_docker_test.go gnmicImage | verified: read raw source at tag `v0.49.1` of `github.com/openconfig/gnmic` (`target.go`, `subscribe.go`, `targets.go`) and observed on the wire via `TestGnmicInterop/auth-mode_user_over_TLS` (`gnmic` v0.49.1 `--username`/`--password` over CA-verified TLS passing `capabilities`, `get`, `subscribe --mode once`, `set` with real-actor audit, and wrong-password `Unauthenticated` refusal; 2026-12-03, `spec-login-identity-for-looking-glass-and-gnmi`). | 2026-12-03 |
| When the delivery graph is compiled, a participant takes the central `bus { participant <path> }` entry written on its own path, else the entry on the first of its secondary paths that has one, such as `/bgp/ip/<address>` for a BGP peer. Where the compilation applies a parent's entry, the participant takes as its parent's block the entry on its parent's path, else the entry on the nearest ancestor of its own path. A member of a dynamic group, whose path is `/bgp/group/<name>/peer/<peer>`, therefore takes the entry on the group's path `/bgp/group/<name>`, which is the path of the group's template. | internal/component/plugin/busgraph/delivery_graph.go ApplyCentralOverrideToInput, internal/component/bgp/reactor/delivery_graph.go deliveryPeerPathForSettings | verified: read the lookup order of `applyCentralOverrideToInput`, its own path, its secondary paths, its parent's path, then each ancestor of its path, and the paths `deliveryPeerPathForSettings` gives a peer inside and outside a group. Not read: which callers ask for the parent's entry | 2026-12-05 |
| The bus validation keeps a central `bus { participant <path> }` entry only on a path it resolves when the configuration is checked. A `/bgp/ip/<address>` path resolves to the configured peers with that address, else, marked dormant, to the path `/bgp/group/<name>` of each dynamic group whose range holds the address, and is refused when neither holds it. Any other path resolves to the configured participants it covers on a segment boundary, and is refused when it covers none. A peer that `create bgp peer` builds is named `peer-` and its address with each colon written as a hyphen, and joins the configuration as a standalone peer under that name, so an entry on its own path names no configured participant when the configuration is checked. | internal/component/config/bus_validate.go applyCentralParticipantOverrides, internal/component/config/bus_validate_rules.go resolveTargetPath, internal/component/bgp/config/bus_participants.go resolveBGPSecondaryIPPath, internal/component/plugin/bus_path.go PathCovers, internal/component/bgp/reactor/reactor_peers.go createdPeerSettings, internal/component/bgp/reactor/reactor_api.go peerConfigNameFor | verified: read `resolveTargetPath` and the doc comment and address walk of `resolveBGPSecondaryIPPath`, the call from `applyCentralParticipantOverrides`, the head of `PathCovers`, and the name `createdPeerSettings` gives a created peer. Not read: the body of `applyCentralParticipantOverrides` past that call, and the tail of `PathCovers` | 2026-12-05 |
| Under the registered defaults every BGP peer has a compiled delivery edge to every other BGP peer for `bgp:update` and `bgp:refresh`. The BGP subsystem declares both messages as sends and as receptions, with no default destinations and no `from`; the send names and the event names are the same strings (`update`, `refresh`); and the compile tries every sender's send rule against the receive rule of every other participant. No page says whether these edges are intended. | internal/core/bgp/events/events.go EventUpdate, internal/core/bgp/events/events.go SendUpdate, internal/core/bgp/events/events.go EventRefresh, internal/core/bgp/events/events.go SendRefresh, internal/component/bgp/plugin/register.go bgpBusSends, internal/component/bgp/plugin/register.go bgpBusReceives, internal/component/plugin/busgraph/bus_filter.go compileDeliveryAndSendIndices | verified: read the four constants, both declaration functions (fields `Message` and `Tags` only) and the pairwise loop of `compileDeliveryAndSendIndices`, which skips only the pair of a participant with itself. Not read: the branch of `compileParticipantFilter` that turns an absent destination list into `ToAll`. Not run: a test that compiles two default peers | 2026-12-08 |
| `compileBus` takes one `BusParticipantInput` per participant. For a BGP peer, `buildDeliveryGraph` fills `Path`, `SecondaryPaths`, `ParentPath`, `Sends`, `Receives`, `OwnBlock`, `OwnOrigin`, `OwnSource`, `InheritedRIB`, `InheritedRIBSource` and `SourceOnly`, and `applyCentralOverrideToInput` fills the bus-side and parent bus-side blocks and their sources. Of these, the values that name the peer itself are its paths (`Path`, `SecondaryPaths`), its `ParentPath` and its source strings; the blocks, the declarations and `SourceOnly` are content. An endpoint's `ExtraSendTargets` names a created peer by its exact path. The offline compile behind the implied view builds one input per participant node a plugin declares, with `OwnerEndpoint` set to the name of the plugin that declared the node and that plugin's whole sends and receptions; `compileParticipantFilter` copies `OwnerEndpoint` (else `EndpointName`) into the filter, and `ResolveAuthenticatedSender` lets an endpoint stamp a sender path only when the filter of that path names it as owner. No non-test code sets the input's `RIB` field, and `DisseminationExplicit` is set and read only for endpoints. The input has no field for a peer's address, name, dynamic flag or session facts: `NewDeliveryGraphFromCompiled` keeps those per peer, outside the compile. | internal/component/plugin/busgraph/bus_filter.go BusParticipantInput, internal/component/plugin/busgraph/bus_filter.go compileBus, internal/component/plugin/busgraph/bus_filter.go compileParticipantFilter, internal/component/plugin/busgraph/bus_filter.go ResolveAuthenticatedSender, internal/component/plugin/server/autoload_reasons.go collectOfflineNodeTemplates, internal/component/plugin/server/autoload_reasons.go CompileOfflineBusFromTree, internal/component/plugin/busgraph/delivery_graph.go BuildDeliveryGraphWithHeldTags, internal/component/plugin/busgraph/delivery_graph.go ApplyCentralOverrideToInput, internal/component/plugin/busgraph/delivery_graph.go recordCreatedPeerSendGrants, internal/component/plugin/busgraph/delivery_graph.go NewDeliveryGraphFromCompiled | verified: read every field of `BusParticipantInput`, the literal `buildDeliveryGraph` builds for a peer, the source assignments of `applyCentralOverrideToInput` (listed by grep), the call of `recordCreatedPeerSendGrants`, `NewDeliveryGraphFromCompiled`, where `Addr`, `Name`, `Dynamic` and `SessionFacts` are read, the offline input literal (`OwnerEndpoint: tmpl.ownerKind`) and the `ownerKind` that `collectOfflineNodeTemplates` records, the `ownerEP` lines of `compileParticipantFilter`, the owner test of `ResolveAuthenticatedSender`, every non-test `RIB:` and `.RIB =` in files naming `BusParticipantInput` (none on an input), and every use of `DisseminationExplicit` (endpoint inputs in `autoload_reasons.go` and `delivery_graph.go`, read in the endpoint loop of `buildDeliveryGraph`) | 2026-12-08 |
| A central `bus { participant <path> }` entry carries the source string `bus > participant <path>`, with the path the entry is written on. A participant's own `bus` block carries `<path> > bus`, with its own path: `buildDeliveryGraph` writes it for a group member's own block, `buildSelfRankLayers` writes it when the input names no source, and the configuration check and the reactor write the same form from the peer's bus path. An inherited `rib` layer whose input names no source carries the bare participant path (`buildFullLayerStack`); the reactor names a created peer's inherited lines `peer creation by <endpoint path>`. The compile copies these strings into the origins of the compiled rules (`BusRuleOrigin.Sources`), which the delivery display, the implied view, the doctor fixes and the refusals print. One more string names a created peer: the send grant `recordCreatedPeerSendGrants` records on its creator and on each granted endpoint, an exact-path extra send target whose source is `peer creation of <peer path>`, followed by ` by <endpoint path>` when the peer has a creator. It is no origin: `matchExtraSendTarget` returns it for that peer alone, and the compile stores it in the endpoint's send rule as the `ExtraTargetSources` value keyed by the peer's path. | internal/component/plugin/bus_config.go ParseBusConfig, internal/component/plugin/busgraph/delivery_graph.go BuildDeliveryGraphWithHeldTags, internal/component/plugin/busgraph/delivery_graph.go recordCreatedPeerSendGrants, internal/component/plugin/busgraph/bus_filter_rib.go matchExtraSendTarget, internal/component/plugin/busgraph/bus_filter.go compileDeliveryAndSendIndices, internal/component/plugin/busgraph/bus_filter.go populateCLISendDestinations, internal/component/plugin/busgraph/bus_filter.go buildSelfRankLayers, internal/component/plugin/busgraph/bus_filter.go buildFullLayerStack, internal/component/bgp/reactor/delivery_graph.go computeCreatedPeerMeta, internal/component/bgp/config/bus_requirements.go, internal/component/bgp/reactor/config.go, internal/component/plugin/busgraph/delivery_graph.go InspectEdges, internal/component/plugin/server/autoload_reasons.go, internal/component/plugin/server/bus_op_gate.go firstOriginSource, internal/component/bgp/config/bus_requirements.go formatRuleSources, internal/component/bgp/reactor/doctor_refusal_bus.go, internal/component/bgp/reactor/doctor_recovery_owner.go | verified: read the `src` line of `ParseBusConfig`, the `ownSource` line of `buildDeliveryGraph`, the defaults at the head of `buildSelfRankLayers`, and each reader's use of `Sources` listed by grep, the `InheritedRIBSource` default of `buildFullLayerStack` and the origin `computeCreatedPeerMeta` sets; `recordCreatedPeerSendGrants` whole, `matchExtraSendTarget` whole and the two `ExtraTargetSources[dInput.Path] = extraSrc` writes (2026-12-08). Not read: whether `parseBusDirectionFromMap` keeps the location past its errors | 2026-12-08 |
| `ze exabgp migrate` writes, for each script endpoint, a `send { to [ ... ] }` list naming the exact path of every peer the script feeds, and a `receive { from [ ... ] }` list naming every fed peer whose `api` block grants it a message, with an `allow` list of those messages and a per-message `from` list or direction tag where a message reaches only some of those peers or one direction. When no fed peer's `api` block grants a message, it writes `receive { from [ none ]; }` and no `allow` list. For every converted peer it writes a central `bus { participant <peer path> }` entry holding `rib { to disable; from enable; }`, one per peer, in sorted order. | internal/exabgp/migration/migrate_bus.go populateEndpointBusFilters, internal/exabgp/migration/migrate_bus.go writeConvertedPeerParticipants | verified: read both functions whole | 2026-12-08 |
| The `ServeMux` of Go 1.27.5's `net/http` cleans the escaped path of each request, `CONNECT` excepted, before it calls a handler. When the clean path differs, it answers 307 Temporary Redirect with the clean path in `Location`, and the handler does not run. Cleaning removes each empty word, resolves the words `.` and `..`, and keeps one last slash. So `/a//b` is redirected to `/a/b`, and `/a//` to `/a/`. The path `/a/` is already clean, and so is a path with `%2F` inside a word. | https://github.com/golang/go go1.27.5 src/net/http/server.go cleanPath, https://github.com/golang/go go1.27.5 src/net/http/server.go findHandler | verified: read both functions in the source of an installed go1.27.5, not run | 2026-12-23 |
| In Go's protobuf library v1.36.12, a message field declared `repeated string` takes each text sent under its field number as one element. A proto3 client built when the field was a plain `string` sends a text that is not empty once, under that number, so the server reads a list with that one text. | https://github.com/protocolbuffers/protobuf-go v1.36.12 internal/impl/codec_gen.go consumeStringSliceValidateUTF8, https://github.com/protocolbuffers/protobuf-go v1.36.12 internal/impl/codec_gen.go appendStringNoZeroValidateUTF8 | verified: read both functions in `vendor/google.golang.org/protobuf` at that version, not run | 2026-12-23 |

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added". | Modifying an existing config line under `\| implied` without a same-line trailing comment naming what was added, or expanding an existing single-line list into multi-line entries to annotate implied members. | plan/release/fixes/spec-bus-2-implied-display-and-grant-refusals.md | 2026-11-23 |
| Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs | A default of silence; a second vocabulary for commands; a participant with no path name | plan/release/fixes/spec-explicit-plugin-and-attach-config.md | 2026-11-23 |
| A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody | An add or remove form; merging a member's list into its group's | plan/release/fixes/spec-explicit-plugin-and-attach-config.md | 2026-11-23 |
| A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody | A default of nobody; a deny form | plan/release/fixes/spec-explicit-plugin-and-attach-config.md | 2026-11-23 |
| A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message | A deny list; enforcement left to the sender | plan/release/fixes/spec-explicit-plugin-and-attach-config.md | 2026-11-23 |
| What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines | Two filters for one participant; a silent precedence between the two places | plan/release/fixes/spec-explicit-plugin-and-attach-config.md | 2026-11-23 |
| The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself | A role registry in the bus that picks one plugin | plan/release/fixes/spec-explicit-plugin-and-attach-config.md | 2026-11-23 |
| One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry | An implied relationship that no display shows | plan/release/fixes/spec-explicit-plugin-and-attach-config.md | 2026-11-23 |
| Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners. | Requiring TLS on a loopback gNMI listener; serving gNMI without TLS on a non-loopback listener | 0969ff2894 | 2026-11-24 |
| REST, gRPC and gNMI give no access to a caller that did not log in, on loopback too, as MCP does not. Asked whether those three should also refuse anyone without a login, Thomas answered: "yes" | A no-auth mode on any of the three, read-only access included; a listener that opens with no credential configured | plan/records/ruling-no-unauthenticated-api-and-aaa-failover.md | 2026-12-22 |
| Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer. Each bus participant says, in a `rib` block of its `bus { endpoint <name> }` or `bus { participant <path> }` entry, whether it sends to the RIB (`to`) and whether it receives from the RIB (`from`), each `enable` or `disable`, both `enable` by default. A producer with `to disable` sends its commands to the peer as written, outside the RIB's election; a peer with `to disable` keeps what it receives out of the RIB; `from disable` means the RIB sends the participant nothing. Thomas: "You just decide if something goes to the rib or from the rib. The default being on" (voice-transcribed) | A RIB or distribution setting in the `bgp` block or on a BGP peer's own configuration, the `bus` block augmented onto a BGP node included; one direction implying the other; a default of `disable` | plan/release/fixes/spec-exabgp-origin-intake-compatibility.md | 2026-12-04 |
| An origin NLRI that carries an explicit `path-information` (Path Identifier 0 included) goes to a destination peer on the direct rail, outside the RIB's election, when that peer advertises ADD-PATH send for the NLRI's family, so two paths of one prefix reach it as two (RFC 7911 Section 5). Every other NLRI of the same command, and the same NLRI toward any other peer, keeps the rail the `rib` row above gives it. The rail is chosen per NLRI and per destination peer, and a withdrawal takes the rail of its announcement. Thomas (typed): "Choose Option B — specifically the narrowed version (send an NLRI on the direct rail when it carries an explicit path-information and the target peer enables ADD-PATH send for that family; otherwise keep it in the RIB)." | Choosing the rail per command, so that one NLRI with a Path Identifier moves a whole batch out of the RIB or keeps its paths in it; reading Path Identifier 0 as no identifier; taking a route out of the RIB toward a peer that does not advertise ADD-PATH send for its family | plan/release/validation/spec-interop-suite-red.md | 2026-12-08 |
| The dissemination role graph is compiled once per input generation (the published node set, the central bus configuration and the endpoint declarations) and shared by every per-peer resolution, so a session reaching Established costs a lookup, not a compile. The compile itself is then to be keyed on the distinct peer configurations rather than on the peers, so its cost does not grow with the peer count (planned, not yet built). Thomas (voice-transcribed): "yes, do both in that order" | Compiling a delivery graph per session, per peer or per interface event while the node set, bus configuration and declarations are unchanged; a role graph whose compile cost grows with the number of peers sharing one configuration | plan/post-release/engineering/spec-bus-graph-peer-classes.md | 2026-12-08 |
| An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot. When no edited key or section overlaps with changes committed since the session started, the delta merges onto the latest committed configuration and applies; when an edited key or section overlaps, interactive UIs (SSH, Web) show the difference and ask the operator for confirmation, while automation surfaces (REST, gRPC, gNMI) refuse the commit explaining what changed since the start of the edit. In Thomas's words: "The solution is never to commit the configuration but commit the change to the configuraiton. if no section overlap (no same key/section edit) then the change can be applied, if there is overlap, then the ui should ask for confirmation after showing the difference. for automation tool, the tool should refuse the change explaining that the configuration change since the start of the edit." | Staging or writing an API config session's full candidate snapshot over the running configuration; silently overwriting a key or section committed after an API session opened; refusing disjoint concurrent API edits solely because an unrelated path changed; forcing an overlapping automation commit without refusal. | plan/release/fixes/spec-api-config-session-commit-conflicts.md | 2026-12-14 |
