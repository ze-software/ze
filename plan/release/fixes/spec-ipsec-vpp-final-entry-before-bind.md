# Spec: ipsec-vpp-final-entry-before-bind

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | VPP is a data plane of the first release beside the Linux kernel (Thomas, 2026-12-31), so the two IPsec windows on VPP in RFC4301-5.2-1 and RFC4301-5.2-9 are defects of the release |
| RFC gaps | RFC4301-5-1, RFC4301-5.2-1, RFC4301-5.2-9 |
| Depends | `spec-vpp-failure-lifecycle` (Phase 5 landed in `7ccb495c5c` on 2026-12-30: `vpp_restored.go` and desired-state replay are on `HEAD`), `spec-ipsec-refused-commit-restores-the-spd` (a final entry on VPP stops deleting the entries that share its selector) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

On VPP, Ze puts its SPD in force on the WAN interface before that SPD holds its final entry. Make the final entry go in first, on every path that binds, and report and retry a final entry that a VPP restart left out.

This work was items 3 and 4 of `spec-ipsec-spd-final-discard-vpp-ospf-spd-i-gaps` (closed, called "the source spec" below), and phase 5 of its design. The source spec landed the 10 second retry and its refusal record, on Linux XFRM only, in `9a67a64046`; `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "The timer for a refused final SPD entry", describes them. The design judge refused that phase on 2026-12-29, and it moved here. Item numbers below are the ones that spec uses.

### The two windows

- **Item 3: VPP binds the WAN interface before the final entry is in** (found by the independent audit of 2026-12-29, read, not run). `SetPolicyInterface` binds the SPD holding the IKE BYPASS entries alone, and `assertUnmatched` installs the catch-all after it, so an inbound packet can cross in between. When `retryPolicyInterface` has the catch-all refused, it logs and the window stays open. No decision is owed: the final entry goes into the SPD before the bind, and a refused one leaves the interface unbound or is retried.
- **Item 4: a VPP restart under a running Ze** (same audit, read, not run; landed code verified against `HEAD` on 2026-12-31). The Phase 5 VPP replay landed in commit `7ccb495c5c` (`internal/component/ike/dataplane/vpp_restored.go`, `plan/release/fixes/spec-vpp-failure-lifecycle.md`). As written there, `reconcileDesiredStateLocked` binds `desiredPolicyIface` BEFORE it replays `desiredSAs` and `desiredPolicies`, and logs failures at Warn only with no engine refusal record or retry. So it owes the order of item 3, and a failed replay owes a doctor finding and retry.

Both RFC rows keep `{gap}` while either window is open.

### Facts reconciled against HEAD on 2026-12-31

All 2026-12-29 readings match `HEAD` (`986a9291df`), and the previously uncommitted Phase 5 VPP recovery work is now landed (`7ccb495c5c`):

- Two paths bind, both in `internal/component/ike/dataplane/vpp_policy.go`:
  - `applyPolicyInterface` and `retryPolicyInterface` (engine, `internal/component/ike/engine/apply.go`) call `SetPolicyInterface` (`setPolicyInterfaceLocked`). It creates the SPD (`ensureSPDCreated`), adds the WAN IKE UDP 500/4500 BYPASS entries (`addWANIKEBypass`), and immediately calls `bindSPDToInterface`. Only later in `applyConfigLocked` or `retryPolicyInterface` does `assertUnmatched` install the final entries.
  - `InstallPolicy` reaches `installSPDEntry` or `installProtectEntry`, both of which call `ensureSPD`. `ensureSPD` calls `bindSPDToInterface`, and only then does `sendSPDEntry` send the entry.
- So installing the final entry on an unbound backend binds first. **Reordering the engine's calls cannot meet the order rule: the backend has to change.**
- `SetPolicyInterface` binds a new interface before it unbinds the previous one (reusing the same `b.spdID`), so a failed move leaves the previous binding intact.
- Landed `reconcileDesiredStateLocked` (`internal/component/ike/dataplane/vpp_restored.go`, `7ccb495c5c`) runs on `vpp/reconnected` (`onDataplaneRestored` after `resetVPPHandlesLocked`) and `vpp/adopted` (`reconcileAdoptedLocked`). On restart, it binds `desiredPolicyIface` first, then replays `desiredSAOrder`, then replays `desiredPolicies` in slice append order. Failures are logged at Warn under `CodeDoctorIPsecVPPRecovery` with `vppRecoveryFix` alone, raising no `doctor-ipsec-spd-catch-all-missing` finding and triggering no 10 second retry. Note that on `vpp/adopted` (`reconcileAdoptedLocked`), `resetVPPHandlesLocked` is NOT called: existing VPP state stays bound if already bound (`spdBound[swIfIndex]` and `spdEntryPresent` skip redundant RPCs), while any missing entries are replayed.
- The replay runs from an `iface.FollowDataplaneRestored` callback with the backend lock `b.mu` held (`onDataplaneRestored`). An apply takes `applyMu` first and `b.mu` inside each dataplane call. **A direct callback from the replay into the engine takes the two locks in the opposite order, so it can deadlock.**
- `finalEntryRetryDue` (`internal/component/ike/engine/final_entry_retry.go`) still returns `false` whenever `dp.RequiresPolicyInterface()` is true, and `unmatchedBoundInterfaceRefusal` (`internal/component/ike/engine/unmatched.go`) still promises no timer on VPP.
- An interface with no bound SPD judges no traffic: VPP enables its IPsec input and output features on an interface when an SPD is bound to it (`ipsec_interface_add_del_spd`; source row in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`). Clear traffic passes on an unbound interface, so holding off the bind without filling the SPD before binding does not close the window by itself. The order rule stops Ze from putting in force an SPD that has no final entry.
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` ("SPD dispositions" and the committed `"VPP recovery on vpp/reconnected and vpp/adopted"` section from `7ccb495c5c`) both state the bind-before-final-entry order.

### Live VPP verification (2026-12-31)

Verified live on patched VPP v26.06 (`ze-vpp-deployment:latest`, Docker unprivileged container on `Rex Claude`) against `HEAD` (`986a9291df`) using `vppBackend` over GoVPP `/run/vpp/api.sock` and `packet-generator` traces:

1. **Current RPC sequence confirms bind before final entry on all three paths:**
   - `SetPolicyInterface("pg10")` sent `IpsecSpdAddDel(spd=3)` -> 4x IKE UDP 500/4500 `IpsecSpdEntryAddDelV2(prio=2147483647 BYPASS)` -> `IpsecInterfaceAddDelSpd(sw=7 spd=3)` with zero final entries in SPD 3 (`ike_bypass=4 entries=[]`).
   - Lazy `ensureSPD` via `InstallPolicy(PolicyRoleCatchAll)` with `policyIface="pg11"` sent `IpsecSpdAddDel(spd=3)` -> 4x IKE BYPASS -> `IpsecInterfaceAddDelSpd(sw=8 spd=3)` BEFORE `IpsecSpdEntryAddDelV2(DISCARD prio=-2147483648)`.
   - `reconcileDesiredStateLocked("reconnect")` after `resetVPPHandlesLocked()` sent `IpsecSpdAddDel(spd=3)` -> 4x IKE BYPASS -> `IpsecInterfaceAddDelSpd(sw=9 spd=3)` -> `IpsecSadEntryAddDelV3(sad=1)` -> `IpsecSpdEntryAddDelV2(DISCARD prio=-2147483648)`.
2. **Packet trace confirms the live inbound window on an IKE-bypass-only bound SPD:**
   - Binding `pg0` to SPD 1 holding only the 4 WAN IKE BYPASS entries enabled `ipsec4-input-feature`, `ipsec4-output-feature`, `ipsec6-input-feature`, and `ipsec6-output-feature` (`show interface features pg0`).
   - An inbound unmatched ICMP packet (`100.64.51.10 -> 100.64.45.1`) hit `ipsec4-input-feature` (`IPSec pkts received: 1`, `IPSec policy not matched: 1`) and crossed into `ip4-lookup -> ip4-receive` in the clear. (Outbound unmatched cleartext routed out `pg0` hit `ipsec4-output-feature` `IPSec policy (no match): 1` and dropped in `null-node`.) Thus inbound unmatched traffic leaks in clear throughout the window between `SetPolicyInterface` bind and `assertUnmatched` install.
3. **Pre-bind SPD population and rebind confirmed on real VPP v26.06:**
   - VPP v26.06 accepted `IpsecSpdEntryAddDelV2` for IN/OUT IPv4 and IPv6 final DISCARD entries (`priority -2147483648`), IKE UDP 500/4500 BYPASS entries (`priority 2147483647`), and an inbound `PROTECT` entry (`priority -2000`, `sa=1`) into an **unbound** SPD (`IpsecSpdDump` confirmed all entries present prior to `IpsecInterfaceAddDelSpd`).
   - Binding `pg1` (`set interface ipsec spd pg1 2`) to that pre-filled SPD activated IPsec features so the very first inbound packet was immediately dropped by `ipsec4-input-feature` (`IPSec policy discard`, `policy 4`).
   - Binding `pg2` to the same already-filled SPD while `pg1` stayed bound (`set interface ipsec spd pg2 2`) immediately dropped the first inbound packet on `pg2` (`IPSec policy discard`), and `set interface ipsec spd pg1 2 del` then detached `pg1` leaving SPD 2 bound solely to `pg2`.

### Order rule

The final entry goes into the SPD before the bind, on every path that binds: a start, a commit, a late interface, a move to another interface, the timed retry, the replay after a restart and the reconcile after an adoption.

### What the design owes (and proposed answers)

1. **A backend operation that fills the SPD before it binds, for both bind paths above.**
   - *Proposed design:* Extend the per-interface SPD backend interface (alongside `SetPolicyInterface` in `dataplane.go` and `vppBackend` in `vpp_policy.go` / `vpp_restored.go`) with an explicit pre-bind set or staged final-entry fill (for example `BindPolicyInterface(name string, finals []SPParams) error`, keeping `desiredFinals` on `vppBackend`, and making lazy `ensureSPD` install any stored `desiredFinals` or fail closed if none are recorded before `bindSPDToInterface`):
     - On **initial bind** (start, first commit, late interface via `retryPolicyInterface`): create `b.spdID`, install WAN IKE BYPASS entries, install the provided `finals` (IN/OUT IPv4/IPv6 `PolicyRoleCatchAll`), and only **then** send `IpsecInterfaceAddDelSpd` (`bindSPDToInterface`). On reload, any refusal in `finals` fails before `bindSPDToInterface` and rolls back the newly created SPD; on start/retry, ruling 5c applies (see item 4 below).
     - On **interface move** (`<a> -> <b>`): `b.spdID` already holds the running `finals` (or applies the updated `finals` first if changed), so binding `<b>` before unbinding `<a>` already attaches `<b>` to an SPD holding its final entries, and a failed bind on `<b>` leaves `<a>` bound.
     - On **VPP restart replay** (`reconcileDesiredStateLocked` in `vpp_restored.go`): create `b.spdID` and install WAN IKE BYPASS entries -> install `desiredSAs` -> install `desiredPolicies` prioritizing `PolicyRoleCatchAll` final entries ahead of non-final policies (plus `desiredFinals` if not already in `desiredPolicies`) -> call `bindSPDToInterface(b.desiredPolicyIface, swIfIndex)` LAST. On `vpp/adopted` (`reconcileAdoptedLocked`), if VPP still holds the bound SPD (`spdEntryPresent` confirms finals are in place), keep the binding; if any final entry was lost in VPP, re-install it idempotently during reconciliation.
2. **A channel for "a replay left a final entry out", from the backend to the engine, that takes no engine lock while `b.mu` is held.**
   - *Proposed design:* Follow the existing sink registration pattern in `register.go` (`RegisterXFRMRollbackFailed`, `RegisterESPFormReaderStopped`): add a backend callback/state reporter (e.g. `RegisterVPPRecoveryCatchAllSink` or `FinalEntryReplayReporter` on `vppBackend`), **called strictly after `b.mu.Unlock()` returns** in `onDataplaneRestored` (never while `b.mu` is held!), plus an `atomic.Pointer` / latched error stored under `b.mu` cleanly. The sink calls `s.kickAddressWorker()`, which wakes `addressWorker.run` (`dynamic_wan.go`). Under `applyMu`, `followAddress` consumes the latched replay refusal: if VPP replay left any final entry out, it calls `s.recordUnmatchedRefusal(unmatchedStartRefusal(s.applied.Unmatched, replayErr))` (raising `doctor-ipsec-spd-catch-all-missing`), stores `s.discardInForce.Store(false)`, and `finalEntries.arm(s)` arms the 10-second timer to retry `assertUnmatched` (and then `retryRefusedSPDPolicies`). When replay succeeds whole and had a prior refusal recorded, clearing `s.unmatchedRefused = nil` clears the doctor finding cleanly.
3. **A `departs` row, and an entry under "Documents departed from", for each of two texts of `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (and `docs/guide/ipsec.md` / `docs/architecture/ike/ipsec-7-ikev2-engine.md`):**
   - `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, section `"SPD dispositions"`: currently states `SetPolicyInterface` "installs explicit IKE UDP 500 and 4500 BYPASS entries before it binds the interface (`ensureIKEBypass`)" with final entries added afterward (`assertUnmatched`). Depart to: IN/OUT IPv4/IPv6 `PolicyRoleCatchAll` final entries go into the SPD before `bindSPDToInterface` on every binding path.
   - `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, section `"VPP recovery on vpp/reconnected and vpp/adopted"` (committed in `7ccb495c5c`): currently states Form (2) restart replays `desiredPolicyIface`, `desiredSAs` in installation order, and `desiredPolicies` in installation order (`reconcileDesiredStateLocked`). Depart to: Form (2) restart creates the SPD, adds WAN IKE bypass entries, replays SAs and `desiredPolicies` (`PolicyRoleCatchAll` final entries first), binds `desiredPolicyIface` last, and notifies the IKE engine outside `b.mu` if any final entry fails replay.
   - `docs/guide/ipsec.md` (`"When the entry is not there"`) and `docs/architecture/ike/ipsec-7-ikev2-engine.md` (`"The timer for a refused final SPD entry"`): depart from "On the VPP backend Ze does not try again on a timer" once Item 5 enables the 10 second timer on VPP.
4. **The start with a refused final entry.**
   - *Proposed design:* Preserve the earlier decision for start (ruling 5c): keep any final entries VPP accepted, record `unmatchedStartRefusal` (`doctor-ipsec-spd-catch-all-missing`), arm the 10 second timer, and still send `bindSPDToInterface` so IKE bypasses and tunnels come up (a commit/reload continues to refuse without binding). For `vpp/reconnected` restart replay, recommend matching start posture: if any final entry fails during restart replay, bind the SPD after recording the refusal and alerting the engine (outside `b.mu`) so live peers can re-establish while the 10 second timer retries the missing final entry. (See Choice 1 below.)
5. **The 10 second retry on VPP.**
   - *Proposed design:* Enabled directly after `spec-ipsec-refused-commit-restores-the-spd` stops final-entry deletion on VPP. Remove the `dp.RequiresPolicyInterface()` early `return false` from `finalEntryRetryDue` (`internal/component/ike/engine/final_entry_retry.go`), use `unmatchedStartRefusal` instead of `unmatchedBoundInterfaceRefusal` (`internal/component/ike/engine/unmatched.go`), and unify `spdStartRetryClause` (`internal/component/ike/engine/spd_policy.go`) so both XFRM and VPP promise and run the 10 second retry (`retryNodeWideFinalEntry` before `retryRefusedSPDPolicies`). Replace `TestNoTimedRetryOnABoundInterfaceBackend` with `TestVPPFinalEntryRetriedKeepsTheTunnelEntries`.

### Choices for Thomas

| # | Question | Options | Recommendation |
|---|---|---|---|
| 1 | On a `vpp/reconnected` VPP restart replay, if VPP refuses one of the `PolicyRoleCatchAll` final entries before bind, should replay match start (still bind the SPD so tunnels come up, report `doctor-ipsec-spd-catch-all-missing`, and retry every 10s) or leave the WAN interface unbound? | **A:** Bind, report, and retry every 10s (matches start ruling 5c). **B:** Leave the WAN interface unbound until all 4 final entries install (breaks tunnels until recovery). | **Option A** (consistent with ruling 5c; tunnels recover and inbound packets still hit `ipsec4-input-feature` once other entries are installed). |
| 2 | Should `ensureSPD` (the lazy fallback in `InstallPolicy`) automatically install stored `desiredFinals` before binding if an unbound caller calls `InstallPolicy`, or refuse an `InstallPolicy` that reaches an unbound SPD so only explicit bind paths can bind? | **A:** Install stored `desiredFinals` (and WAN IKE bypasses) before `bindSPDToInterface` inside `ensureSPD` (plus require non-empty finals when `vpn ipsec` is non-empty). **B:** Refuse lazy binding in `ensureSPD` (`retryPolicyInterface` / `applyPolicyInterface` owns every bind). | **Option A** as defense in depth beside explicit pre-bind calls from `applyPolicyInterface` and `retryPolicyInterface`. |

### Acceptance criteria carried over

| AC | Was | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|----|-----|-------------------|-------------------|-----------------------------|
| AC-1 | AC-10 | VPP binds the WAN interface at start, on a commit, on a late interface or on a move to another interface | The SPD holds the IN and OUT final entries of both families before the bind request is sent. A commit whose final entry is refused fails and leaves the previous binding | At a start, a refused final entry is recorded and retried and the bind follows, so that tunnels come up (5c) |
| AC-2 | AC-11 | VPP restarts under a running Ze | The replay installs the final entries before it binds. A failed replay of a final entry is reported under `doctor-ipsec-spd-catch-all-missing` and tried again every 10 seconds | Packets that cross before the replay meet no SPD: the new VPP has none until Ze reaches it |
| AC-3 | AC-8 | VPP refuses the final entry at a start, with an operator entry refused too, while a tunnel that negotiated the wildcard is up | Ze tries again every 10 seconds. The final entry goes in, then the operator entry, and the tunnel's PROTECT entries stay | While the final entry stays refused, the operator entry stays out and reported |

### Tests carried over

- `TestVPPFinalEntryPrecedesTheBind` (AC-1), in `internal/component/ike/dataplane`.
- `TestVPPReplayInstallsTheFinalEntryFirst` (AC-2), same package (alongside `internal/component/ike/dataplane/vpp_restored_test.go`): the order, and the reported failure.
- `TestVPPFinalEntryRetriedKeepsTheTunnelEntries` (AC-3), in `internal/component/ike/engine`. It replaces `TestNoTimedRetryOnABoundInterfaceBackend` of the source spec, which asserts that no timer runs on VPP.
- Real VPP evidence, extending the replay test in `internal/component/ike/dataplane/vpp_restored_test.go`, `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`, and `./le test deployment vpp scenario ipsec-vpp-tunnel`.

### Assumption and limitation carried over

- Landed Phase 5 VPP replay (`7ccb495c5c`, `internal/component/ike/dataplane/vpp_restored.go`) matches the shape read on 2026-12-29; verify against current `HEAD` before editing.
- After this work a restarted VPP still has no SPD until Ze reaches it.

### Pages to change with the code

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "SPD dispositions" and "VPP recovery on `vpp/reconnected` and `vpp/adopted`": the VPP order.
- `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "The timer for a refused final SPD entry": VPP retry inclusion.
- `docs/guide/ipsec.md`, "When the entry is not there": the VPP row.
- `standards/rfc/short/rfc4301.md`: the annotations of `RFC4301-5-1`, `RFC4301-5.2-1` and `RFC4301-5.2-9`, with their audit verdicts.

### Subsystems

`internal/component/ike/dataplane` (`vpp.go`, `vpp_policy.go`, `vpp_restored.go`) and `internal/component/ike/engine` (`apply.go`, `dynamic_wan.go`, `final_entry_retry.go`, `spd_policy.go`, `unmatched.go`). All three VPP dataplane files are committed and clean on `HEAD` (updated from the 2026-12-29 note).
