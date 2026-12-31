# Spec: ipsec-vpp-final-entry-before-bind

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | VPP is a data plane of the first release beside the Linux kernel (Thomas, 2026-12-31), so the two IPsec windows on VPP in RFC4301-5.2-1 and RFC4301-5.2-9 are defects of the release |
| RFC gaps | RFC4301-5-1, RFC4301-5.2-1, RFC4301-5.2-9 |
| Depends | `spec-vpp-failure-lifecycle` (its phase 5 owns the IPsec replay after a VPP restart, uncommitted on 2026-12-29), `spec-ipsec-refused-commit-restores-the-spd` (a final entry on VPP stops deleting the entries that share its selector) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

On VPP, Ze puts its SPD in force on the WAN interface before that SPD holds its final entry. Make the final entry go in first, on every path that binds, and report and retry a final entry that a VPP restart left out.

This work was items 3 and 4 of `spec-ipsec-spd-final-discard-vpp-ospf-spd-i-gaps` (closed, called "the source spec" below), and phase 5 of its design. The source spec landed the 10 second retry and its refusal record, on Linux XFRM only, in `9a67a64046`; `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "The timer for a refused final SPD entry", describes them. The design judge refused that phase on 2026-12-29, and it moved here. Item numbers below are the ones that spec uses.

### The two windows

- **Item 3: VPP binds the WAN interface before the final entry is in** (found by the independent audit of 2026-12-29, read, not run). `SetPolicyInterface` binds the SPD holding the IKE BYPASS entries alone, and `assertUnmatched` installs the catch-all after it, so an inbound packet can cross in between. When `retryPolicyInterface` has the catch-all refused, it logs and the window stays open. No decision is owed: the final entry goes into the SPD before the bind, and a refused one leaves the interface unbound or is retried.
- **Item 4: a VPP restart under a running Ze** (same audit, read, not run). The committed IKE engine replays no SPD, so the new VPP holds no entry. The replay is being written under win9's spec (`vpp_restored.go`, uncommitted on 2026-12-29; `plan/post-release/features/spec-vpp-failure-lifecycle.md`). It binds before it replays the catch-all, so it owes the order of item 3, and a failed replay owes a doctor finding.

Both RFC rows keep `{gap}` while either window is open.

### Facts read in the code on 2026-12-29 (none run)

- Two paths bind, both in `internal/component/ike/dataplane/vpp_policy.go`:
  - `applyPolicyInterface` and `retryPolicyInterface` (engine) call `SetPolicyInterface`. It creates the SPD, adds the IKE BYPASS entries and binds.
  - `InstallPolicy` reaches `installSPDEntry`, which calls `ensureSPD`. `ensureSPD` calls `bindSPDToInterface`, and only then does `sendSPDEntry` send the entry. `installProtectEntry` goes through `ensureSPD` too.
- So installing the final entry on an unbound backend binds first. **Reordering the engine's calls cannot meet the order rule: the backend has to change.**
- `SetPolicyInterface` binds a new interface before it unbinds the previous one, so a failed move leaves the previous binding.
- `reconcileDesiredStateLocked` (`vpp_restored.go`, uncommitted) binds, then installs the SAs, then the policies. It logs a failure at Warn only.
- The replay runs from an event with the backend lock `b.mu` held. An apply takes `applyMu` first and `b.mu` inside each dataplane call. **A direct callback from the replay into the engine takes the two locks in the other order, so it can deadlock.**
- An interface with no bound SPD judges no traffic: VPP enables its IPsec input and output features on an interface when an SPD is bound to it. Source: the Facts row of `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` on `ipsec_set_interface_spd` (VPP v26.06, verified 2026-12-26). So clear traffic passes on an unbound interface, and a binding that waits for its final entry does not close the window by itself. The order rule stops Ze from putting in force an SPD that has no final entry.
- `ipsec-8-ikev2-child-xfrm.md`, "SPD dispositions", states the present order: "It installs explicit IKE UDP 500 and 4500 BYPASS entries before it binds the interface (`ensureIKEBypass`)", with the final entries on the bound SPD. It also states that `retryPolicyInterface` runs `assertUnmatched` once the interface binds.

### Order rule

The final entry goes into the SPD before the bind, on every path that binds: a start, a commit, a late interface, a move to another interface, the timed retry, the replay after a restart and the reconcile after an adoption.

### What the design owes

1. A backend operation that fills the SPD before it binds, for both bind paths above.
2. A channel for "a replay left a final entry out", from the backend to the engine, that takes no engine lock while `b.mu` is held. The address worker already owns the retry and takes `applyMu`, so it is the natural reader.
3. A `departs` row, and an entry under "Documents departed from", for each of two texts of `ipsec-8-ikev2-child-xfrm.md`:
   - The "SPD dispositions" text quoted above.
   - The paragraph "VPP recovery on `vpp/reconnected` and `vpp/adopted`" (uncommitted on 2026-12-29, with `vpp_restored.go`). It states a replay order that starts with the interface: after a restart, Ze replays `desiredPolicyIface`, then `desiredSAs`, then `desiredPolicies`. It also covers adoption, where Ze reconciles the same three, in the same order, with a VPP process that kept running (`reconcileDesiredStateLocked`).
4. The start with a refused final entry. The earlier design chose: record it, retry it and bind, because ruling 5c wants the tunnels up and an unbound interface carries none. A commit does not bind. The alternative set aside was to leave the interface unbound at a start.
5. The 10 second retry on VPP. The source spec keeps its timer off a backend that binds one interface, because a final entry that goes in there deletes the PROTECT entries of a tunnel that negotiated the wildcard (`supersededSPDEntries`). The timer comes here, after `spec-ipsec-refused-commit-restores-the-spd` stops that deletion. Each timed retry then installs the final entry, and the refused operator entries only after it. The refusal text says that Ze tries again.

### Acceptance criteria carried over

| AC | Was | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|----|-----|-------------------|-------------------|-----------------------------|
| AC-1 | AC-10 | VPP binds the WAN interface at start, on a commit, on a late interface or on a move to another interface | The SPD holds the IN and OUT final entries of both families before the bind request is sent. A commit whose final entry is refused fails and leaves the previous binding | At a start, a refused final entry is recorded and retried and the bind follows, so that tunnels come up (5c) |
| AC-2 | AC-11 | VPP restarts under a running Ze | The replay installs the final entries before it binds. A failed replay of a final entry is reported under `doctor-ipsec-spd-catch-all-missing` and tried again every 10 seconds | Packets that cross before the replay meet no SPD: the new VPP has none until Ze reaches it |
| AC-3 | AC-8 | VPP refuses the final entry at a start, with an operator entry refused too, while a tunnel that negotiated the wildcard is up | Ze tries again every 10 seconds. The final entry goes in, then the operator entry, and the tunnel's PROTECT entries stay | While the final entry stays refused, the operator entry stays out and reported |

### Tests carried over

- `TestVPPFinalEntryPrecedesTheBind` (AC-1), in `internal/component/ike/dataplane`.
- `TestVPPReplayInstallsTheFinalEntryFirst` (AC-2), same package: the order, and the reported failure.
- `TestVPPFinalEntryRetriedKeepsTheTunnelEntries` (AC-3), in `internal/component/ike/engine`. It replaces `TestNoTimedRetryOnABoundInterfaceBackend` of the source spec, which asserts that no timer runs on VPP.
- Real VPP evidence, in the VPP suite the replay's own test uses, and `./le test deployment vpp scenario ipsec-vpp-tunnel`.

### Assumption and limitation carried over

- The VPP replay lands in the shape read on 2026-12-29. Read the landed files first. If they differ, the edit changes and both ACs stay.
- After this work a restarted VPP still has no SPD until Ze reaches it.

### Pages to change with the code

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "SPD dispositions" and "VPP recovery on `vpp/reconnected` and `vpp/adopted`": the VPP order.
- `docs/guide/ipsec.md`, "When the entry is not there": the VPP row.
- `standards/rfc/short/rfc4301.md`: the annotations of `RFC4301-5-1`, `RFC4301-5.2-1` and `RFC4301-5.2-9`, with their audit verdicts.

### Subsystems

`internal/component/ike/dataplane` (`vpp.go`, `vpp_policy.go`, `vpp_restored.go`) and `internal/component/ike/engine`. The dataplane files hold another session's uncommitted work, so this spec starts after that work lands.
