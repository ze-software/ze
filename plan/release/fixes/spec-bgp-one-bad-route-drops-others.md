# Spec: bgp-one-bad-route-drops-others

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P0 |
| Subsystem | bgp |
| Release reason | One BGP peer can make Ze lose the routes and the withdrawals of other peers, with a route that Ze takes and cannot name. Tests of the reactor package prove it. It was not yet run on a daemon with real peers. As read, a lost withdrawal leaves a dead route at the destination for as long as its session lasts |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** Ze takes some EVPN, VPN and VPLS routes whose length is legal and whose inner octets contradict it. It can store such a route, but it cannot work out which route it is: the family has a function that makes the key of a route, and for this one the function fails. That failure comes later, while Ze writes to another peer, and there it stops more than the bad route. Six tests of the reactor package proved this on 2 January 2027. Nobody has run it on a daemon with real peers.

**An example.** `fabric-rs` is a Ze route server with the plugin `bgp-rs`. Its clients are the leaf routers `paris`, `lyon` and `nantes`. All of them have EVPN and IPv4 unicast.

| Step | What happens | What `nantes` needs | What it gets, as read |
|------|--------------|---------------------|------------------------|
| 1 | `lyon` has announced 10.0.1.0/24 | The route | The route |
| 2 | `paris` sends an EVPN IP Prefix route of 34 octets with prefix length 33. An IPv4 prefix has at most 32 bits | Nothing | Nothing |
| 3 | `lyon` withdraws 10.0.1.0/24, and the withdrawal waits behind the route of `paris` in the queue for `nantes` | The withdrawal | Nothing. `nantes` goes on sending traffic for 10.0.1.0/24 to `lyon` |

The session of `paris` stays up. The log of `fabric-rs` names `nantes`, and it does not name `paris`.

**Who can do this.** Any peer that negotiated one of these families: its operator, somebody who took the router over, or a router with a software fault. It can do it as often as it wants.

**Who cannot.**

| Who | Why |
|-----|-----|
| A peer with only IPv4 and IPv6 unicast or multicast | The RFC 7606 Section 5.3 check of these families already refuses every route that gives no key |
| A peer of `bgp-rr`, through the route reflector | `updateWithdrawalMapWire` (`plugins/rr/withdrawal.go`) makes the keys first, and the reflector then drops that one UPDATE. The same route still reaches `bgp-rib` |
| A source with ADD-PATH for the family, towards a destination that also has it, through the forward worker | `fwdPathIDMemo.framed` (`reactor/forward_path_id.go`) makes the key before the worker, and only that UPDATE fails. Towards a destination without ADD-PATH, no such step was found |

**Goal:** a route that gives no key never enters Ze. And whatever one item of a batch meets, the other items go out, and the operator can see which peer caused the loss.

### The cause, step by step (read on 2 January 2027)

Paths are under `internal/component/bgp/` unless they say otherwise.

1. **The session takes the route.** `typedNLRIEdit` (`reactor/session_validation_nlritype.go`) asks the syntax rule of the family. For EVPN, `validEVPNNLRILengths` (`message/evpn_nlri.go`) reads the Length alone, and says so. VPN and VPLS have no rule (`message/register_nlrisyntax.go`), and `validateMPNLRISyntax` (`message/rfc7606.go`) answers nil for them.
2. **The key fails.** `keyEVPN`, `keyVPN` and `keyVPLS` (`internal/core/bgp/nlri/nlrisplit`) answer `errPrefixKey`.
3. **The prefix maximum can miss it.** `prefixSetWalk.visit` (`reactor/session_prefix_set.go`) skips a route without a key. So a maximum that counts installed routes does not see it. A maximum that counts offered routes does.
4. **`bgp-rib` stores it.** `RouteKey` (`plugins/rib/storage/familyrib_opaque.go`) falls back to the raw octets.
5. **The worker stops.** `fwdBatchHandler` (`reactor/forward_pool.go`) writes up to 1024 items for one destination in one batch (`ze.fwd.batch.limit`). The bad item fails in `adjOutWrite.allow` (`reactor/session_ownership.go`), before any octet of it is written. For a forwarded item the handler then calls `failRecoveryWrites` and returns. `safeBatchHandle` releases the later items.
6. **Nobody hears of it.** `failRecoveryWrites` tells only the recovery items. The later forwarded items do not reach `recordUndeliveredForward`, so the count "not delivered" stays as it was, and no owner sends them again.
7. **The selected output stops too.** `SelectRoutes` (`reactor/reactor_api_selected.go`) returns on the first failing route. `sendBatch` (`plugins/rib/rib_selected_refresh.go`) then marks every route of the batch as uncertain, and the worker of that destination tries again each second.

**Three things are worse or different from what was first reported.**

| What | Where | Effect |
|------|-------|--------|
| A source that sends the bad route and then closes its session ends the session of the **destination** | `writeEndedWithdrawals` (`reactor/ended_source_withdrawal.go`) reads the routes of the waiting item, gets the key error, and calls `retireWrite` | `paris` can take the session of `nantes` down |
| The selected output is not lost for ever. A batch has no fixed order (`itemsForKeysLocked`), and what was written before the bad route stays written | `plugins/rib/rib_selected_refresh.go` | Each good route gets through after some seconds of luck, and so does each withdrawal. It stays slow for as long as the bad route is selected |
| At the start of a session the End-of-RIB is late, and not absent | `bgp-rib` never reports, because the bad first key is never answered. `expireReplayFence` (`reactor/peer.go`) gives up after 150 seconds without progress, sends the End-of-RIB, and warns that routes can be missing | The routes that other peers forward to this destination wait for that long |

**Another family has the same gap.** A labeled unicast withdrawal that counts fewer than 24 bits frames (`splitVPN`), and `keyLabeled` refuses it. Read only.

**Other errors reach the same return.** They do not need a bad peer.

| Error of a forwarded item | Comes from |
|---------------------------|------------|
| `ErrAttributesTooLarge` | `writeUpdateGated`, when the re-encoded UPDATE does not fit |
| `wire.ErrUpdateTruncated` | `writeUpdateBodyWithOptions` and `adjOutWrite.filter` |
| `errAdjOutProvenance`, `errAdjOutPolicy`, and the errors of `fwdItem.writePath` | `adjOutWrite.allow` |
| `errPathsLimitNLRI` | The PATHS-LIMIT filter |
| `errPolicyRemovalBodies` | `writePolicyRemovals`. `prepareFwdPolicyRemovals` has the same bound, so nothing was found that reaches it here |

The branch of the handler for `writePolicyRemovals` returns without a log line.

**The direct write is not affected in the same way.** `tryDirectWriteNoFlush` (`reactor/forward_rs_direct.go`) holds one item, so only that one is lost. Its caller counts it, and its log names both peers.

### What is known, and what is not

"Run" means the six tests of Phase 1, on macOS on 2 January 2027, on HEAD with the uncommitted EVPN Length work of that day. The test file was added through a Go overlay and is not in the tree. Every control was green. Every bad route was red at the line that asserts the loss.

| Statement | How sure |
|-----------|----------|
| The session takes each of the four bad routes, announced, and withdrawn where the withdrawal is wrong too (step 1) | **Run** (P-6) |
| The worker does not send the later item of another source, be it a route or a withdrawal (step 5) | **Run** (P-1, P-2), with two items given to `fwdBatchHandler` directly |
| A source that ends while its bad route waits ends the session of the destination | **Run** (P-3), the same way |
| `SelectRoutes` fails as a whole with `nlrisplit: malformed route key`, and a later route or withdrawal is not sent (steps 2 and 7) | **Run** (P-4, P-5), with the call made directly |
| `bgp-rib` stores the route and tries again each second, and the good routes get through with luck (steps 4 and 7) | Read only |
| The prefix maximum can miss the route (step 3) | Read only |
| What the operator sees: the log that names the destination alone, and the count that stays as it was (step 6) | Read only. No test looks at a log or a counter |
| The End-of-RIB leaves after 150 seconds without progress | Read only |
| `bgp-rs` on a running daemon hands the bad route to the worker, and both items meet in one batch | Read only: `processForward` (`plugins/rs/server_withdrawal.go`) forwards before it looks at the key |
| `bgp-rr` drops that one UPDATE. ADD-PATH on both sides stops it before the worker | Read only |
| The other errors in the table above, and the labeled unicast withdrawal | Read only |
| What FRR, BIRD and GoBGP do with these routes | Not known (R-1) |

Uncommitted work in the tree on 2 January 2027 makes the session refuse an EVPN route of a wrong **Length**. It does not close this: every EVPN route here has a Length that it accepts.

## The proof

The six tests ran on 2 January 2027 and showed the last column. They are not in the tree, because they stay red until the repair. Phase 1 of "Implementation Steps" says how to write each one again.

Each row ran with four bad routes: EVPN type 5 of 34 octets with prefix length 33, VPN with 56 bits after the label, VPN with no bottom-of-stack bit, and VPLS with 16 octets. Each has a control with a good route in its place.

| Row | What is done | Owed | What happened |
|-----|--------------|------|---------------|
| P-1 | One batch of the worker: the bad route of one source, then a good IPv4 route of another | The good route is on the socket | It is not |
| P-2 | The same, with a withdrawal in second place, of a route the destination holds | The withdrawal is on the socket | It is not |
| P-3 | As P-1, and the first source ends its session before the worker runs | The session of the destination stays, and the good route is on its socket | The session ends |
| P-4 | `SelectRoutes` with the bad route, then a good one | The good route is on the socket, and the call answers for both | It is not on the socket, and the call answers an error |
| P-5 | `SelectRoutes` with the bad route, then the end of a route the destination holds | The withdrawal is on the socket | It is not |
| P-6 | The session receives the bad route, announced and withdrawn | Session reset | The session takes it |

P-1 to P-5 give the routes to the writer directly. So they do not show that a running daemon brings them there. The design adds one proof from socket to socket, in which `paris` sends the octets and `nantes` misses the route of `lyon`. It has to hold the worker, so that both items are in one batch.

## The two repairs, and why both are needed

| Repair | What it stops | What it leaves, alone |
|--------|---------------|------------------------|
| **1. The session refuses a route that has no key** | The route enters neither the RIB nor a queue. It names the peer that sent it, at the time it sent it | Every other error of the table above still empties a batch |
| **2. An item that fails costs only itself** | One item cannot take another with it, whatever the cause | The bad route is still stored, still uncounted, and still offered each second. Every later user of the key needs its own care |

**Repair 1: one rule, and no second table.** After the recognizer and the syntax rule of the family have run, the session asks the key function of the family (`nlrisplit.GetPrefixKey`) for each route that is left. A route that gives no key makes the attribute incorrect. The function exists for every family, so the rule names none, and EVPN, VPN, VPLS and labeled unicast all get it at once. A table of lengths and fields beside it would be a second copy, and the two would differ one day.

- The answer is the session reset with NOTIFICATION 3/9 and the whole attribute, as for every other MP NLRI that cannot be read. RFC 7606 Section 5.3 calls the attribute incorrect when the length of an NLRI is inconsistent with its AFI/SAFI. Section 3(j) requires the reset when the NLRI cannot be parsed. Treat-as-withdraw has to name the route it withdraws, and this one has no name.
- BGP-MUP keeps its own answer. Its recognizer runs first, and `RetainUpdate` already discards a route without a key.
- A withdrawal is judged as a withdrawal. A VPN withdrawal with no bottom-of-stack bit is correct (RFC 8277 Section 2.4).
- IPv4 and IPv6 unicast and multicast need no second walk. Their check already covers every case in which `keyCIDR` fails.

**What repair 1 cannot see.** The label walk of a VPN route without a bottom-of-stack bit goes on into the Route Distinguisher. An odd octet there ends it, and the function answers a key, for a wrong route. Those octets are also a correct route with more labels, so no receiver can tell. `keyVPN` also gives a key for a VPN-IPv4 prefix of more than 32 bits, and `keyVPLS` for a VPLS body of more than 17 octets. Neither stops a batch. The design says whether the key function refuses them too.

**Repair 2: the worker.** `fwdBatchHandler` ends the batch only when the session of the destination is over: a write failed, or it is closing. Every other error belongs to its item, and the worker goes on.

- The failed item still owes its withdrawals. For each of its routes that has a key, the destination loses the version that this source sent before: RFC 4271 Section 9.1.3 and Section 9.2. The withdrawals that the item itself carried go out as well. Originated items have this already (`withdrawRefusedBodies`), and a forwarded item is left out on purpose today (`refusalWithdrawalOwner`).
- A route without a key owes nothing. Ze has never advertised anything under it.
- When a withdrawal that is owed cannot be written, the session of the destination ends, as `writeEndedWithdrawals` does now. The peer would otherwise keep a route that nothing can remove. A route without a key is not such a case, and it must not end a session.
- The same holds for an item whose source has ended (P-3), and for the branch that has no log line.
- An End-of-RIB that waits behind the item goes out. A recovery item behind it gets its own answer, and not the error of its neighbour in the batch.

**Repair 2: `SelectRoutes`.** The call answers for every route. A failing route gets `SelectedRefused` with a cause, which `bgp-rib` already settles without a retry (`completeLocked`), and which ends a first key. Only an ended session, an ended owner or a cancelled request ends the call. The errors that a second try can cure, such as a stale receipt, must stay unsettled, or a good route is lost for good. The design lists which is which. An ended route (`absent`) cannot be answered as refused today (`selectedResultRevision`), so a failing one needs its own answer.

## A MAC address length other than 48

An EVPN route of type 2 says how long its MAC address is. RFC 7432 Section 7.2: "it is set to 48", and "MAC address length values other than 48 bits are outside the scope of this document". `keyEVPN` gives no key for another value. So the text does not order a reset for it, and a reset here is a choice.

**Recommendation: the session reset, like every other route without a key.**

| Option | For | Against |
|--------|-----|---------|
| **Reset** | One rule without an exception. Nobody is left with an old version of a route that the sender has just replaced. The sender hears about it | It ends a session over a value that the RFC leaves open |
| Discard that one route | The session stays | The version that the peer sent before stays in the RIB, because nobody can say which one it was. The peer hears nothing |
| Take it, with a key that holds the length | Nothing is lost | Ze would relay, and might use, a format that no document defines |

If R-1 finds that FRR and BIRD both keep the session, discard is the better answer, because Ze has to work beside them. The same goes for an IP address length other than 0, 32 and 128, which the RFC also calls outside its scope. Most of these do not fit the Length either.

## The risk: a route reflector that only relays

`lyon` takes its EVPN routes from `spine-rr`, a reflector of another maker. A leaf behind it sends the bad route, and the reflector passes it on unread. With repair 1, Ze resets its session with `spine-rr`. `lyon` then loses **every** route of that reflector. When the session is up again, the reflector sends the same route again, and the session falls again, until somebody removes the route. Today `lyon` would lose far less.

- RFC 7606 Section 3(j) leaves two answers, the session reset and "AFI/SAFI disable". Ze does not have the second (`docs/architecture/wire/nlri.md`).
- The operator has to see at once that it is one route, which one, and that it came through `spine-rr`. AC-7 asks for that.
- The way out is to remove the family from that peer, or to remove the route at its origin. The guide says so.
- The design measures how fast the session comes back and falls, and says whether the waiting time of today is enough.
- The design answers whether this risk makes discard the better rule for every route without a key. The cost is the same as in the table above: a version that the sender has replaced stays. This spec recommends the reset, because the text asks for it and a wrong route is worse than a missing one.

## What the operator must see

| Event | Today | Owed |
|-------|-------|------|
| The session refuses the route | It is taken | A warning and an event that name the peer, the family, the octets of the route and the reason in plain words. `ze show system bad-packets` holds the UPDATE |
| A forwarded item fails | `doctor-bgp-forward-write-refused`: "BGP forwarding could not write for the destination peer". The destination is its subject | It also names the **source**, the family and the number of routes. The destination counts them as "not delivered" |
| A withdrawal of policy fails | Nothing | The same |
| A selected route fails | `bgp-rib` reports a failure for the destination | The refused route and its source |

One peer can cause thousands of these, so they stay limited: one report for each pair of source and destination in a second, with the exact count. `plan/records/ruling-bgp-route-refusal-accounting.md` asks for the exact count, reason and time. An operator reads these words, so Thomas sees them before they are built.

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/bgp/README.md`, `docs/architecture/bgp/README.md`
- [ ] `docs/architecture/wire/nlri.md` - "NLRI Receive Validation"
  → Constraint: no receive-path file names a family
- [ ] `docs/architecture/bgp/structural-forwarding.md` - Design decisions, "Withheld routes are withdrawn"
  → Decision: the exact count, the latest reason and its time for each peer and class. An accepted route costs nothing
- [ ] `docs/architecture/update-building.md` - "Selected-route transactions", "Shared ownership admission"
- [ ] `docs/architecture/plugin/rib-storage-design.md` - "Bounded selected output", with the table of what ends a first key
- [ ] `docs/architecture/forward-congestion-pool.md` - the order of a batch
  → Constraint: a batch is written in the order it was queued
- [ ] `standards/rfc/full/rfc7606.txt` - Sections 2, 3(j), 5.3 and 6
- [ ] `standards/rfc/full/rfc4271.txt` - Sections 9.1.3 and 9.2

## Current Behavior

**Source files read:** (on 2 January 2027)
- [ ] `internal/component/bgp/reactor/forward_pool.go` - `fwdBatchHandler`, `failRecoveryWrites`, `safeBatchHandle`, `flushAcceptedBatchBeforeError`
- [ ] `internal/component/bgp/reactor/session_ownership.go` - `adjOutKeyFor`, `allow`, `section`, `filter`
- [ ] `internal/component/bgp/reactor/ended_source_withdrawal.go` - `writeEndedWithdrawals`, `namedPaths`
- [ ] `internal/component/bgp/reactor/forward_policy_removal.go` - `writePolicyRemovals`
- [ ] `internal/component/bgp/reactor/reactor_api_selected.go` and `selected_flush.go` - `SelectRoutes`, `selectRoute`, `selectedNativeKey`
- [ ] `internal/component/bgp/reactor/session_validation_nlritype.go` - `typedNLRIEdit`
- [ ] `internal/component/bgp/plugins/rib/rib_selected_dispatch.go` and `rib_selected_refresh.go` - the worker of one destination, `completeLocked`, `sendBatch`
- [ ] `internal/core/bgp/nlri/nlrisplit` - the key functions and the splitters
- [ ] `pkg/plugin/rpc/selected.go` - the answers of `SelectRoutes`

**Behavior to preserve:**
- What was written before the failing item leaves, and its AIGP receipts stand (`flushAcceptedBatchBeforeError`).
- The order of a batch, and one flush for it.
- A failed write to the socket ends the session and the batch.
- The answers of BGP-LS, SR Policy, FlowSpec and BGP-MUP to a malformed route.
- A route that is accepted costs no allocation that it does not cost today.

**Behavior to change:**
- A route without a key resets the session it came in on.
- An item or a selected route that fails costs only itself, and its owed withdrawals leave.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Route keys | `nlrisplit.GetPrefixKey` | Names a route, or refuses | Extends its use to the session, as the one rule |
| Syntax rules | `internal/core/bgp/nlri/nlrisyntax` | A family states its own rule | Stays for what a key cannot say. No rule is added for VPN or VPLS |
| Withdrawal of a refused route | `withdrawRefusedBodies` | Serves originated items | Extends the idea to forwarded ones, which have another owner |
| Refused selected route | `rpc.SelectedRefused` | Settles one route, and the batch goes on | Extends it to a route without a key |
| Undelivered count | `recordUndeliveredForward` | Counts items that find no session | Extends it to an item that fails in the writer |

## Questions for a research agent

| ID | Question |
|----|----------|
| R-1 | What do FRR, BIRD and GoBGP do on receipt of each bad route of the proof, and of an EVPN route with a MAC address length other than 48: reset, discard the route, or take it? The function that decides, in each. An agent that reads it writes no code of Ze |
| R-2 | Does a reflector of FRR or BIRD pass such a route on? That says how real the risk above is |
| R-3 | Do the other users of the key accept its failure in silence? `noteRefused`, `withheldFrom` and the replay code skip such a route or return. Are any of them reached by something other than a received route? |

## Data Flow

### Entry Point
- An UPDATE with MP_REACH_NLRI or MP_UNREACH_NLRI, from a peer that negotiated the family.

### Transformation Path
1. The session frames the NLRI and runs the rules of the family. **The question for the key is missing here.**
2. `bgp-rib` stores the route, and the forward rails queue it for each destination.
3. The worker writes a batch to one destination. **One failing item ends it here.**
4. The worker of `bgp-rib` offers the selected routes to one destination. **One failing route ends the call here.**

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Peer to Ze | The NLRI, and the NOTIFICATION | No |
| `bgp-rib` to the engine, in process or forked | One answer for each route of `SelectRoutes`. A new refusal cause changes `pkg/plugin/rpc` | No |

### Integration Points
- `typedNLRIEdit`, `fwdBatchHandler`, `SelectRoutes` and `completeLocked`.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The later items are lost | P-1 and P-2, red on 2 January 2027 | The proof from socket to socket | validated in the package, not on a daemon |
| A-2 | No honest peer sends such a route | The RFC of each family | The interop scenarios with EVPN, VPN and VPLS stay up | unvalidated |
| A-3 | The key of each received route costs little | `prefixSetWalk.visit` makes it already, when it counts | Measure a full VPN table before and after. Make the key once, if it shows | unvalidated |
| A-4 | A reset repeats behind a reflector | See the risk above | R-2, and a lab with a raw injector behind a reflector | unvalidated |
| A-5 | No error that ends the session is taken for an error of the item | The list of errors is open | The worker asks the session whether it is over, and does not read the error | unvalidated |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A peer sends the bad route | → | The question for the key in the session | P-6, and the interop scenario |
| A client of `bgp-rs` sends a route that fails in the writer | → | `fwdBatchHandler` | P-1 to P-3, and the proof from socket to socket |
| `bgp-rib` offers a batch | → | `SelectRoutes` | P-4, P-5 |

## Acceptance Criteria

`paris`, `lyon` and `nantes` are peers of one Ze, as in the example. Each row is visible on the wire or in a command.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `paris` sends an EVPN type 5 route with prefix length 33, a VPN route with fewer than 64 bits after the label or with no bottom-of-stack bit, or a VPLS route of 16 octets | `paris` receives NOTIFICATION 3/9 with the attribute. No other peer receives the route, and `ze show rib` does not hold it | A VPN route whose Route Distinguisher ends the label walk: see "What repair 1 cannot see" |
| AC-2 | `paris` withdraws such a route | The same | The VPN withdrawal with no bottom-of-stack bit, which is correct |
| AC-3 | `paris` sends the good form of each route | `nantes` receives it, and the session stays | - |
| AC-4 | Something in Ze fails for one forwarded route of `paris`, and a route and a withdrawal of `lyon` wait behind it | `nantes` receives both from `lyon` | None |
| AC-5 | As AC-4, and `nantes` holds an older version of that route of `paris` | `nantes` receives its withdrawal. It keeps the route when another source owns it | The route of the other source |
| AC-6 | As AC-4, and `paris` closes its session while the route waits | The session of `nantes` stays, and AC-4 holds | None |
| AC-7 | After AC-1 | One command of Ze shows the operator `paris`, the family, the octets of the route and the reason | - |
| AC-8 | After AC-4 | The report names `paris` as the source and `nantes` as the destination. `nantes` counts exactly the routes that it did not get | - |
| AC-9 | One selected route cannot be sent to `nantes`, and others of the same batch can | `nantes` receives each of the others in the first batch. The failing one is not offered again until it changes | A route that a later try can send, which stays owed |
| AC-10 | The same route is there when the session of `nantes` starts | `nantes` receives its other routes and then the End-of-RIB, without the wait of 150 seconds | - |
| AC-11 | The connection to `nantes` breaks in the middle of a batch | The session ends, and the batch with it, as today | - |
| AC-12 | AC-1, AC-4 and AC-9, each with its repair taken out | The check is red | - |

AC-4, AC-5, AC-6 and AC-8 need a failure that the session no longer lets in once repair 1 is there. The tests give the writer the item directly, as P-1 to P-3 do. The design looks for one that an outside peer can still cause, for example an UPDATE that no longer fits after its re-encode.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| The six tests of Phase 1 | AC-1, AC-2, AC-4, AC-6, AC-9 | red on 2 January 2027, not in the tree |
| The older version of the failing route is withdrawn | AC-5 | |
| A route that waits at the session start ends the first keys | AC-10 | |
| Each family of `nlrisplit` with a key function, each octet of a good route changed: the session refuses exactly what gives no key | AC-1, and that no second table exists | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| Three clients of a route server, one of which sends the bad route | `test/plugin/` | AC-1, AC-3, AC-7 | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| A raw injector sends a bad EVPN and a bad VPN route, and a good peer sends its own | `test/interop/scenarios/`, after the shape of `bgp-sr-policy-malformed-receive-gobgp` | FRR or GoBGP as the destination | AC-1, and that the peer loses no route of the good source | |

## Subsystems changed
- `internal/component/bgp/reactor` - the question in the session, the worker, `SelectRoutes`, the reports
- `internal/core/bgp/nlri/nlrisplit` - only if the design makes a key function stricter
- `internal/component/bgp/message` - the comments that say what the EVPN rule does not read
- `internal/component/bgp/plugins/rib` - the answer of a refused route, and the fallback of `RouteKey`, which no received route then reaches
- `pkg/plugin/rpc` - a refusal cause for a route without a key

### Documents that become wrong, or must say more

| Document | What it must say |
|----------|------------------|
| `docs/architecture/wire/nlri.md` | "NLRI Receive Validation": the rule of the key, for every family, and where it runs |
| `docs/architecture/wire/nlri-evpn.md` | "Received lengths" ends with "is not refused here". That goes. The MAC address length gets its answer |
| `docs/architecture/forward-congestion-pool.md`, `docs/architecture/core-design.md` | What ends a batch, and what does not |
| `docs/architecture/update-building.md` | What a failed forwarded item owes. What `SelectRoutes` answers for a route that fails |
| `docs/architecture/plugin/rib-storage-design.md` | The table of what ends a first key, and the sentence after it, which says that a failed write ends nothing |
| `docs/plugin-development/protocol.md` | The new refusal cause, if it lists the others |
| `docs/guide/operational-reports.md` | `doctor-bgp-forward-write-refused` names the source |
| `standards/rfc/short/rfc7606.md` | RFC7606-5.3-3 gets these families. Each new tag needs its discrimination record |
| `standards/rfc/short/rfc9136.md` | RFC9136-3.1-5 forbids a prefix length over 128. Its row is read again |

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | `features/bgp-protocol.md` | The design reads it |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/operational-reports.md`, `docs/features/bgp-protocol.md`, `docs/guide/bgp-resilience.md` | The report. What a malformed route does to a session, and the way out behind a reflector |
| Website-only and comparison | `website/compare/bgp/address-families.md` | The design reads it |
| Wiki, updated by the wiki sync | The design searches it | Follows the guide |

## Design presentation

Not written. It waits for the research and the proof from socket to socket.

### Documents departed from
none known

### Choices for Thomas
None yet. With the design he sees the words of the reports, and the answer to the risk behind a reflector.

## Implementation Steps

1. **Phase: Prove.** Write the six tests below again, in one new file of `internal/component/bgp/reactor`, and add the proof from socket to socket
   - Verify: every control is green, and every bad route is red at the assertion marked **red**. They land with the repair that turns them green

   **The routes**, in hexadecimal. The Route Distinguisher is `0000fc0000000008`. Every third octet after the label of the VPN route is even. With an odd one, the label walk would end inside the Route Distinguisher, and the route would have a key.

   | Family, and next hop of its MP_REACH_NLRI | Good route, for the control | Bad route |
   |-------------------------------------------|-----------------------------|-----------|
   | `l2vpn/evpn`, 192.0.2.1 in 4 octets | `0522`, the Route Distinguisher, 14 zero octets (ESI and Ethernet Tag), `18` (24 bits), `0a010200`, 4 zero octets (gateway), `000641` | The same with `21` (33 bits) in place of `18` |
   | `ipv4/mpls-vpn`, 192.0.2.1 after 8 zero octets | `70` (112 bits), `000641`, the Route Distinguisher, `0a0102` | 56 bits after the label: `50` (80 bits), `000641`, `0000fc00000000` |
   | `ipv4/mpls-vpn`, the same | The same | No bottom-of-stack bit: the good route with `000640` in place of `000641` |
   | `l2vpn/vpls`, 192.0.2.1 in 4 octets | `0011` (17 octets), the Route Distinguisher, `0001`, `0001`, `0008`, `000641` | `0010` (16 octets), and the good route without its last octet |

   An UPDATE that announces one of them has ORIGIN IGP, an empty AS_PATH and the MP_REACH_NLRI.

   **The fixture of P-1 to P-3.** `ownershipWriterPeer` gives an Established destination, its recording socket and one source. The destination negotiates IPv4 unicast and the family of the row, also in its session (`forwardFixtureNegotiation`): without that, the writer drops the section before it asks for a key. A second Established source has another address. `deliveryTestForwardItem` makes each item, with one raw body. The other source owns 10.0.1.0/24. The test calls `fwdBatchHandler` once with both items, the route of the row first.

   **The fixture of P-4 and P-5.** `newSelectedWriterFixture`, after `family.RegisterTestFamilies`. Its `route` makes 198.18.7.0/24. The first route of the batch is another route of the fixture, from another source, with its family, its key and its stored NLRI replaced by those of the bad route. In the control they are those of 198.18.8.0/24. Both routes go into the published current selection of the fixture, and into one `plugin.NewSelectedBatch`.

   | Row | Test | What it does | What it asserts, in this order |
   |-----|------|--------------|--------------------------------|
   | P-1 | `TestForwardWorkerDeliversTheRouteAfterABadOne` | The second item announces 10.0.1.0/24 | **red:** 10.0.1.0/24 is announced on the socket. Then: the octets of the first route are on the socket in the control, and not otherwise |
   | P-2 | `TestForwardWorkerDeliversTheWithdrawalAfterABadRoute` | A first call announces 10.0.1.0/24, and the recording is emptied. In the batch, the second item withdraws it | Setup: the announcement is on the socket. **red:** the withdrawal of 10.0.1.0/24 is on the socket |
   | P-3 | `TestForwardWorkerKeepsTheDestinationWhenTheSourceOfABadRouteEnds` | As P-1, and the state of the first source becomes Connecting after the items are made | **red:** the writer of the destination did not retire its session (`writerRetired`). Then: 10.0.1.0/24 is announced on the socket |
   | P-4 | `TestSelectRoutesDeliversTheRouteAfterABadOne` | `SelectRoutes` with the first route, then 198.18.7.0/24, both at revision 1 | **red:** 198.18.7.0/24 is announced on the socket. Then: no error, two results, and the second is `SelectedWritten` |
   | P-5 | `TestSelectRoutesDeliversTheWithdrawalAfterABadRoute` | 198.18.7.0/24 is sent alone at revision 1, and the recording is emptied. Then `SelectRoutes` with the first route, and the same key as `SelectedRouteAbsent`, both at revision 2 | Setup: the announcement is on the socket. **red:** the withdrawal of 198.18.7.0/24 is on the socket. Then: no error, two results, and the second is `SelectedAbsent` |
   | P-6 | `TestSessionRefusesARouteThatHasNoKey` | `enforceRFC7606` on `nlriTypeTestSession`, after `registerEVPNRecognizer`, with the route announced, and again withdrawn. The VPN route with no bottom-of-stack bit is not withdrawn, because its octets are then correct | **red:** an error. Then: the action is the session reset. In the control: no error and no action |

2. **Phase: Research.** R-1 to R-3
3. **Phase: Design.** The list of errors that a selected route can cure, the owner of the withdrawals of a failed item, the reports, the MAC address length, and the risk
4. **Phase: The worker and `SelectRoutes`.** First, because it also stops the errors that no peer causes, and because its tests need the bad route to reach the writer
5. **Phase: The session.** The rule of the key, with the pages and the interop scenario

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7606 Sections 5.3 and 3(j) | A peer with the family: an NLRI whose length is inconsistent with its AFI/SAFI makes the attribute incorrect, and "the "session reset" approach (or the "AFI/SAFI disable" approach) MUST be followed" | none | P-6, the interop scenario | none |
| RFC 4271 Sections 9.1.3 and 9.2 | Every destination: a route that is excluded from its Adj-RIB-Out is withdrawn from service, and a withdrawal reaches it | none | P-2, P-5, the test of AC-5 | none |
| RFC 7432 Section 7.2 | The MAC address length is 48. For another value the RFC gives no rule | none | The design names it | none |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by the main thread: `./le test unit pkg path internal/component/bgp/reactor/`, `./le test unit pkg path internal/component/bgp/plugins/rib/`, and `./le go lint run scope "internal/component/bgp/reactor"`
- [ ] A change to `forward_pool.go` also owes the race run that `ai/rules/testing.md` names for it
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete the `/ze-review` gate, land Commit A and Commit B
