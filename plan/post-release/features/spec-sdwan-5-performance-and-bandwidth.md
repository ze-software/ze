# Spec: sdwan-5-performance-and-bandwidth

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Child of `spec-sdwan-0-umbrella.md`; same release reason. |
| RFC gaps | - |
| Depends | `spec-sdwan-3-policy-and-paths.md`, `plan/post-release/features/spec-sla-1-engine-and-probers.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

## Task

Let a profile rank its allowed live paths by measured quality (delay, delay
variation, loss), enforce bandwidth commitments and limits per application flow
or profile, apply business-importance drop priority under congestion, and
constrain overlay reachability by virtual topology (full mesh or hub-and-leaf).

MEF 70.2 recommends these criteria and does not require them. Enterprise and
carrier RFPs commonly require performance-based steering.

Ledger rows owned: R7, R27 to R31, R47 to R51, R66 to R83, R179 to R181, D2, D4
to D6, and O1 to O5 of `docs/research/sdwan-mef-70.2-ledger.md`. R78 is a contract row.

## Scope

| Criterion | Meaning |
|-----------|---------|
| Performance | Ranks allowed live paths by delay, delay variation, or packet loss, with a switching threshold, SLA hold-down/hysteresis, and an optional refusal ceiling past which a path is disqualified |
| Bandwidth | Commitment (CIR) and limit (EIR/policer) for an application flow or profile, metered after the policy decision (R7: limit >= commitment) |
| Business importance | Drop priority deciding which application loses packets first when an underlay is congested |
| Virtual topology | Full mesh or hub-and-leaf filter restricting which remote sites a flow may reach directly |

Packet-level remediation (FEC and per-packet duplication across links), which
MEF 70.2 marks optional, is outside this child because each requires a matching
receiver at the remote edge.

## Acceptance Criteria (draft)

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Two allowed paths, and delay on the current one crosses the profile's threshold | Traffic moves to the other via O(1) nexthop update, and `show sdwan` reports the measurement that caused the switch |
| AC-2 | Both paths cross the threshold (below refusal ceiling) | The better-performing path is chosen |
| AC-3 | Every allowed path exceeds the refusal ceiling on a profile that sets one | Traffic is dropped at `zedrop-nopath` and counted with reason `sla-ceiling-exceeded` (C-5a) |
| AC-4 | Delay oscillates across the threshold | Hysteresis and hold-down from the SLA engine prevent flapping |
| AC-5 | An application with a bandwidth limit exceeds it | Excess traffic is dropped/shaped and counted for that application |
| AC-6 | A congested link carries both high-importance and low-importance applications | Low-importance traffic loses packets first |
| AC-7 | A hub-and-leaf topology and a packet from leaf to leaf | Never sent directly between leaves; routed via hub or dropped at `zedrop-nopath` if no hub path exists |

## Open questions for the design phase

1. **One-way metrics and clock synchronization (R179-R181):** MEF 70.2 defines
   one-way delay, one-way delay variation, and one-way loss. The ICMP/HTTP/DNS
   probes in `spec-sla-1-engine-and-probers.md` measure round trips. True
   one-way delay requires both RFC 8762 STAMP
   (`plan/post-release/features/spec-sla-2-stamp.md`, skeleton) *and*
   synchronized clocks (NTP/PTP) between edges; without synchronized clocks,
   only RTT, loss, and inter-packet delay variation (IPDV) are accurate. Decide
   whether to state round-trip/IPDV explicitly until STAMP + clock-sync land,
   rather than claiming false one-way delay compliance.
2. **MEF 105 walk:** MEF 105 (36 numbered MUSTs) has not been walked yet; it
   must be walked into the ledger before this child enters design approval.
3. **Flow stickiness during SLA switchover:** Whether an established TCP/UDP
   overlay flow switches mid-connection on brownout or pins until hard failure
   (and how that interacts with Child 4's breakout `connmark` pinning).
4. **Cross-link bandwidth accounting:** `internal/component/traffic` shapes per
   interface; decide how a per-application commitment/limit is enforced when a
   flow can move across multiple WAN links.
5. **SLA integration (C-6):** `spec-sla-3-policy-routing.md` is redesigned to
   use `when { sla <probe> <state>; }` for simple multi-WAN failover, while Child 5
   consumes `spec-sla-1`'s `(sla, state-change)` EventBus and
   `ze-sla:show-probe` snapshot RPC to rank SD-WAN profile paths. Ensure both
   share the exact same `spec-sla-1` event and snapshot contract.

## Mechanisms to start from

- `plan/post-release/features/spec-sla-0-umbrella.md`,
  `spec-sla-1-engine-and-probers.md`, `spec-sla-2-stamp.md`, and
  `spec-sla-3-policy-routing.md`
- `docs/architecture/traffic/README.md` for shaping, DSCP/priority queuing, and
  packet priority
