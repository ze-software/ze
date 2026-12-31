# Spec: bgp-graceful-restart-rfc-defects-client-copies-out-of-step

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Incorrect shipped BGP behavior: a neighbor can lack a route that Ze holds, keep a route or attributes that are gone, or get a stale route as a fresh one, until the route changes or an operator acts |
| RFC gaps | RFC2918-4-3, RFC7313-4-2 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split on 2026-12-30 out of `spec-bgp-graceful-restart-rfc-defects` ("the parent"). The
parent found these seven defects, and none of its phases covers them. Each one needs a
design of its own.

They have one thing in common: what a neighbor holds and what Ze holds are not the same,
and nothing in Ze puts it right later. The word "client" means a neighbor that `bgp-rs` or
`bgp-rr` serves, unless a defect says otherwise.

All seven were found by reading the code. None was run. The code was read again on
2026-12-30, and all seven are still there. The first step of the design is a red test for
each one.

| # | Defect | What the neighbor ends up with |
|---|--------|--------------------------------|
| G-1 | A stale mark set by an operator is not known when a client connects later | A stale route, sent as a fresh one |
| G-2 | A route refused because an export filter gave no answer is not offered again | No route |
| G-3 | A new route, refused at the loss of its source, is not offered while Ze retains it | No route |
| G-4 | An ADD-PATH client is not sent the last change of a route whose source was lost | Old attributes |
| G-5 | The L3VPN resend to a neighbor that came up can overtake a withdrawal | A route that is gone |
| G-6 | With TACACS+ authorization, the question before a replay does not fit | No stored route, and a wait of 150 seconds |
| G-7 | A restarted `bgp-rib` does not know the configured and direct routes that Ze sent before | None of these routes, after the next refresh |

### G-1: an operator's stale mark and a client that connects later

**Who meets it.** An operator who marks the routes of a neighbor by hand, on a router
that runs `bgp-rr` or `bgp-rs`.

**The sequence.**

1. The operator runs `request bgp rib mark-stale <peer> <restart-time> 2`.
2. `markStaleCommand` (`internal/component/bgp/plugins/rib/rib_commands.go`) marks the
   routes that `bgp-rib` holds and the copies it recorded as sent.
3. A new client connects. `bgp-rr` or `bgp-rs` replays the routes to it from
   `bgp-adj-rib-in`, which knows nothing of the mark.

**What is wrong.** The client gets the routes without LLGR_STALE, and a client without
LLGR gets them at all. RFC 9494 Section 4.3 treats a route at the long-lived level
differently in both cases. The clients that were connected before the command are right.

**What the parent decided.** The export filter `llgr-egress` asks a record of `bgp-gr`
that names each source in its long-lived period (D21). `bgp-gr` fills it from its own
period alone, so an operator's mark is not in it. The journal row proposes that `bgp-rib`
tells `bgp-gr` about the mark and its removal. That is a proposal, not a decision.
`docs/guide/graceful-restart.md` ("Readvertising a Stale Route") now states the late client
as an exception.

**Open questions.**

- Must a mark set by hand reach a late client, or is the exception in the guide enough? No
  source has a long-lived period there, so the RFC does not name this case.
- If it must, who holds the fact, and how does it end: at `purge-stale`, at
  `release-routes`, when a route is received again, or when the neighbor is back?
- What does a mark for one family, or at a level other than 2, mean for the record?
- How does it work when `bgp-gr` does not run, or runs in its own process?

### G-2: a route refused because a filter gave no answer

**Who meets it.** An operator whose export chain asks a plugin, with `on-error reject`.
The filter `llgr-egress` is such a filter on every router with a `long-lived` neighbor.

**The sequence.**

1. The plugin of the filter stops, or misses its time limit once.
2. Ze refuses each route it would send, as `on-error reject` orders. At an election the
   client is sent the withdrawal, and its session stays up.
3. The plugin runs again, or the filter answers the next question.

**What is wrong.** Nothing offers the refused prefixes again. The neighbor lacks each one
until the prefix changes or an operator acts. This is so at an election, at a live forward,
and for a filter that failed once while its plugin ran on. The design must cover all three.

**What the parent decided.** It keeps this as a stated limit (its D22, D26 and R-50):

- An election takes a filter that gives no answer as a refusal, and does not keep the
  prefix owed. To keep it owed was set aside: `request quiesce` waits for owed prefixes,
  Ze refuses a resend of an owed prefix, and no signal says that a filter answers again.
- One election round has one allowance of 5 seconds for questions without an answer.
- A refresh with such a filter sends no End-of-RIB marker of the refresh (EoRR), names the
  filter, and does not try again by itself.
- `llgr-egress` must not accept a route when it cannot answer. A long-lived stale route
  would leave without its mark, which RFC 9494 Section 4.3 forbids.

The repair by hand, read and not run, once the filter answers (after a stop:
`request plugin restart <plugin>`):

| The client | Command |
|------------|---------|
| Of `bgp-rr` or `bgp-rs`, and the source is up and sent the Route Refresh capability | `request peer <source> refresh <family>` |
| Of `bgp-rr`, or of `bgp-rs` while `bgp-adj-rib-in` runs, and the row above does not apply | `request peer <client> teardown 4` |
| Of `bgp-rs` without `bgp-adj-rib-in`, and the source is down | None until the source is back |
| One that `bgp-rib` itself feeds | `clear bgp rib out <client>` |

**Open questions.**

- What tells Ze that a filter answers again: the start of its plugin, its next answer, or
  both?
- What does Ze remember of a refusal: each prefix, or that a neighbor and a family owe a
  resend? A full table can be refused, so the memory needs a limit.
- Which existing resend carries the repair for each kind of client, and does it reach a
  route that Ze only retains?
- How does a filter that fails again and again not cause a resend each time?

### G-3: a new route refused at the loss of its source

**Who meets it.** A client that reads slowly, behind a neighbor with graceful restart that
is lost just after it announced a new prefix.

**The sequence.**

1. The neighbor announces a prefix that it did not announce before.
2. Its session is lost before the client is sent the route.
3. Ze refuses the forward, because the session is over, and retains the route.

**What is wrong.** `endedWithdrawals`
(`internal/component/bgp/reactor/ended_source_withdrawal.go`) owes an election only for a
prefix that the client already holds. The client holds none here, so no election runs. The
client can lack the route until the neighbor is back and announces it. Other clients have it.
RFC 4724 Section 4.2 has Ze keep the route in use.

**What the parent decided.** When the client holds an earlier version, an election sends
the retained route, another neighbor's route, or the withdrawal (`8ac2dce559`). An election
may choose a retained route (D22). The journal row proposes to owe the prefix also where the
client holds nothing.

**Open questions.**

- How is the prefix owed for a client that has no entry for it, and what does an election
  write when it finds no route: nothing, or a withdrawal that the client does not need?
- What happens when no process answers elections for this source?
- What does an ADD-PATH client get? No election runs for it (G-4).

### G-4: an ADD-PATH client and a route changed just before the loss

**Who meets it.** A client of `bgp-rs` or `bgp-rr` that negotiated ADD-PATH and reads
slowly.

**The sequence.**

1. The neighbor changes the attributes of a route, and its session is lost before the
   client is sent the change.
2. Ze refuses the forward and retains the new version.
3. No election runs for an ADD-PATH client, so `endedWithdrawals` leaves the path as it is.

**What is wrong.** The client keeps the replaced attributes until the neighbor announces or
withdraws the route, or until the retention ends. The resend at the start of the long-lived
period reads the row of what was sent, so it repeats the old attributes.
`docs/guide/graceful-restart.md` ("A neighbor changes a route and is lost at once") states
this today.

**What the parent decided.** A withdrawal is not the answer, because Ze can still retain
the path. The journal row proposes to send the retained version under the same Path
Identifier.

**Open questions.**

- Who sends the retained version, and under which right to send a route of an ended
  session? D22 gives that right to an election alone.
- Must the resend at the start of the long-lived period read the retained route in place of
  the sent row?
- Does a client with a PATHS-LIMIT, which has elections, need anything here?
- Can one mechanism repair G-3 and G-4 for an ADD-PATH client?

### G-5: the L3VPN resend and a withdrawal

**Who meets it.** A PE neighbor, or a CE neighbor in a VRF, that comes up while a customer
route is withdrawn or changed. It is more likely with a large table.

**The sequence.**

1. The neighbor comes up. `handlePeerUpResync`
   (`internal/component/bgp/plugins/rib/rib_l3vpn_export.go`), or
   `resyncVRFCEOriginations` (`rib_l3vpn_import.go`) for a CE, copies every route under the
   lock.
2. It releases the lock and sends the copies one by one, on a worker of its own.
3. A route is withdrawn during the loop. The best-path change sends the withdrawal at once,
   on another goroutine.
4. The loop reaches the copy of that route and sends it.

**What is wrong.** The neighbor keeps a route that is gone until that route changes. A
changed route can go back to its old attributes in the same way. A copy that was not
originated yet when it was taken goes through `exportCustomerRoute`, which announces it to
every PE and records it as originated. A copy for a CE that was not sent yet goes to every
CE of the VRF. So the defect is not always limited to the neighbor that came up.

**What the parent decided.** Nothing. The journal row proposes to take the route again
before each send and to leave it out when it is gone or changed. The change itself reaches
the new neighbor.

**Open questions.**

- A check before the send leaves a gap between the check and the write. What puts the two
  in order, given that the lock is not held during a send?
- Does the same order hold for the other loops of this file that copy first and send later,
  such as the export evaluation after a reload?

### G-6: TACACS+ and the list of sources before a replay

**Who meets it.** An operator with TACACS+ command authorization on a router that runs
`bgp-rs` or `bgp-rr` with three or more sources.

**The sequence.**

1. A client comes up. Before the replay, `askReplaySourceBatch`
   (`internal/core/bgp/ribevents/replay_sources.go`) asks the store about up to 1024 sources
   in one JSON argument.
2. Ze asks the TACACS+ server whether the plugin may run this command. An argument on that
   wire has at most 255 bytes, which is a limit of RFC 8907.
3. The argument does not fit, so Ze refuses the command, whatever the server allows.

**What is wrong.** The replay fails. The client gets no stored route, and its End-of-RIB and
live changes wait 150 seconds. `bgp-rpki` asks in the same way, and starts validation
unconfirmed after 2 seconds.

**What the parent decided.** Nothing. It waited for an answer of Thomas.
`docs/guide/tacacs.md` ("Commands of Ze's own plugins") says today that the server is asked
about these commands, and states this limit.

**The question for Thomas (open).** Does the TACACS+ server judge the commands that Ze's own
plugins send to each other?

| Choice | What follows |
|--------|--------------|
| (a) No. The profile that Ze compiles from the bus filter of the plugin decides alone | G-6 ends with no change to the question. An operator needs no server policy for Ze's plugins, and the server can no longer delay an End-of-RIB. The section of the guide goes |
| (b) Yes, as today | The argument is cut into pieces that fit. The operator keeps the server policy that the guide lists |

What is on record: the decision of 2026-11-23 in `docs/architecture/api/process-protocol.md`
("Design decisions") says that "a plugin identity is authorized by a profile compiled from
its filter". It forbids the authorization of a plugin by prefix. It does not name TACACS+,
and its source spec left the TACACS+ code as it was. So it points to (a) and does not settle
the question.

**Open questions, whatever the answer.**

- Is a program that Ze did not ship judged like Ze's own plugins?
- Does accounting go on for these commands? Accounting cuts a long argument and does not
  refuse it.
- With (b): which other command of a plugin can exceed 255 bytes?

### G-7: a restarted `bgp-rib` and the routes that Ze itself sent

**Who meets it.** An operator who restarts `bgp-rib`, on a router with configured or direct
routes toward a neighbor for which `bgp-rib` chooses the routes. The restart is the fix that
Ze names for a stopped plugin. The neighbor has enhanced route refresh.

**The sequence.**

1. The reactor writes the configured and direct routes to the neighbor. `bgp-rib` learns of
   each one from its sent event, and records a row.
2. `bgp-rib` is started again while the session stays up: by `request plugin restart
   bgp-rib`, or by a reload that starts a stopped one. The new process has no rows.
3. `attachReplacedProcess`
   (`internal/component/bgp/reactor/register_process_replacement.go`) tells it that the
   session is up and asks the neighbor for the routes that the neighbor sends. It calls
   `feedDirectionsCatchUp` for the received routes alone, so nothing tells `bgp-rib` what Ze
   sent.
4. The neighbor sends a ROUTE-REFRESH. `bgp-rib` answers with BoRR, the selected routes and
   EoRR. Its Configured phase (`replayConfiguredSent`,
   `internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go`) reads the rows
   and finds none.

**What is wrong.** At the EoRR the neighbor removes every configured and direct route of the
family (RFC 7313 Section 4). It lacks each one until the reactor writes it again or the
session restarts. `clear bgp rib out` does the same for a family with a selected route,
because it queues the same refresh (`requestLocalRefresh`). For a family without one it
sends nothing, because it knows of no route there.

A reload that newly gives `bgp-rib` the sent routes is right: the reactor cannot catch up on
them (`feedCatchUpImpossible`), so it restarts the session.

**What the parent decided.** Nothing. In the parent a refresh at the start of a session
waits for the sent events, because an EoRR must not leave before `bgp-rib` knows these
routes. That wait does not apply to a session that was up before `bgp-rib` joined it.

**Open questions.**

- Does the engine publish the sent rows again to a replacement, or does the reactor write
  the configured and direct routes again after it told the replacement of the session?
- For the second: is `runOrdinaryReadvertisePass`
  (`internal/component/bgp/reactor/reactor_readvertise.go`) a base? It writes the configured,
  default and direct routes of a family, waits until `bgp-rib` applied the events, and then
  asks for the refresh.
- What does a refresh do until then: wait, or leave out the EoRR?
- A neighbor for which `bgp-rib` does not choose the routes is answered from the same rows.
  What does it lose?

## Required Reading

- `ai/doors/system.md`, `internal/component/bgp/README.md`; for G-6 also
  `internal/component/aaa/README.md`
- `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/update-building.md`,
  `docs/architecture/bgp/structural-forwarding.md`
- `docs/guide/graceful-restart.md`; for G-6 `docs/architecture/aaa-tacacs.md` and
  `docs/guide/tacacs.md`
- `standards/rfc/short/rfc4724.md`, `rfc9494.md` and `rfc7911.md` in the same directory
- The parent, in git history once it is closed: "D22: the design" and "D26: the design"

## Current Behavior (MANDATORY)

The sequences above say what the code does. Files read on 2026-12-30:

- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - G-1, `markStaleCommand`
- [ ] `internal/component/bgp/plugins/gr/gr_filter.go` - G-1, the record that `llgr-egress` asks
- [ ] `internal/component/bgp/reactor/ended_source_withdrawal.go` - G-3 and G-4, `endedWithdrawals`
- [ ] `internal/component/bgp/plugins/rib/rib_l3vpn_export.go` - G-5, `handlePeerUpResync`, `exportCustomerRoute`
- [ ] `internal/component/bgp/plugins/rib/rib_l3vpn_import.go` - G-5, `resyncVRFCEOriginations`
- [ ] `internal/core/bgp/ribevents/replay_sources.go` - G-6, `askReplaySourceBatch`
- [ ] `internal/component/tacacs/authorizer.go` - G-6, `AuthorizeCommandArgs`

- [ ] `internal/component/bgp/reactor/filter_library.go` - G-2, `logMemberFailures` logs a filter that gave no answer, and records no debt for the route
- [ ] `internal/component/bgp/reactor/filter_allowance.go` - G-2, the 5 seconds of one election round
- [ ] `internal/component/bgp/reactor/register_process_replacement.go` - G-7, `attachReplacedProcess`
- [ ] `internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go` - G-7, `replayConfiguredSent`

## Existing Mechanisms (MANDATORY)

To be completed at design. Known today:

| Mechanism | Where | This spec |
|-----------|-------|-----------|
| Election for a client without ADD-PATH, or with a PATHS-LIMIT | `internal/component/bgp/reactor/recovery_owed.go` | To be decided for G-2 and G-3 |
| Record of the sources in their long-lived period | `internal/component/bgp/plugins/gr/gr_filter.go`, `fromLongLivedSource` | To be decided for G-1 |
| Resend at the start of the long-lived period | `readvertiseLLGR` (`plugins/gr/gr_consecutive.go`), `plugins/rib/rib_source_readvertise.go` | To be decided for G-4 |
| Profile of a plugin, compiled from its bus filter | `internal/component/plugin/server/bus_op_gate.go`, `lookupPluginCommandProfile` | To be decided for G-6 |

Two specs change code beside this one. `spec-bgp-rs-replay-reaches-the-cut` owns when the
replay of `bgp-rs` may start and what happens when it fails, and it uses the question of G-6.
`spec-bgp-selected-path-replay-ordering` owns the order of a replay of one path. Neither
covers a defect listed here.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
Step 1 of each sequence above.

### Transformation Path
To be written at design.

### Boundaries Crossed
To be written at design.

### Integration Points
To be written at design.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| To be designed | → | To be designed | To be designed |

## Acceptance Criteria

To be written at design, at least one for each of G-1 to G-7.

## Risks & Assumptions

To be written at design. The design also decides whether the seven stay in one spec. G-5,
G-6 and G-7 share no mechanism with the others.

## 🧪 TDD Test Plan

Each defect owes a test that is red on today's code.

### Unit Tests

| Test | Validates | Status |
|------|-----------|--------|
| To be designed | To be designed | |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| To be designed | To be designed | To be designed | |

## Subsystems changed

To be decided at design.

## Implementation Steps

To be decided at design.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `announced-state-never-replayed.md` | 2026-12-27 | G-1: `markStaleCommand`, an operator's mark and a client that connects later |
| `announced-state-never-replayed.md` | 2026-12-28 | G-2: prefixes refused while an export filter gave no answer |
| `announced-state-never-replayed.md` | 2026-12-30 | G-3: `endedWithdrawals`, a new route refused at the loss of its source |
| `announced-state-never-replayed.md` | 2026-12-30 | G-4: `endedWithdrawals`, an ADD-PATH client keeps replaced attributes |
| `announced-state-never-replayed.md` | 2026-12-30 | G-5: `handlePeerUpResync`, `resyncVRFCEOriginations`, a resend after the withdrawal |
| `bound-too-small-for-its-own-burst.md` | 2026-12-30 | G-6: `askReplaySourceBatch` with TACACS+ authorization |
| `announced-state-never-replayed.md` | 2026-12-30 | G-7: `attachReplacedProcess`, `replayConfiguredSent`, a restarted `bgp-rib` and the routes that Ze itself sent |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL before the change
- [ ] Tests PASS after the change
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path` on each package the design names, and its functional tests under `./le test bgp plugin`
