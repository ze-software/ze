# Spec: ipsec-vpp-final-entry-before-bind

| Field | Value |
|-------|-------|
| Status | blocked |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | VPP is a data plane of the first release beside the Linux kernel (Thomas, 2026-12-31), so the two IPsec windows on VPP in RFC4301-5.2-1 and RFC4301-5.2-9 are defects of the release |
| RFC gaps | RFC4301-5-1, RFC4301-5.2-1, RFC4301-5.2-9 |
| Depends | `spec-vpp-failure-lifecycle` (Phase 5 landed in `7ccb495c5c` on 2026-12-30: `vpp_restored.go` and desired-state replay are on `HEAD`), `spec-ipsec-refused-commit-restores-the-spd` (Option 1C stops VPP final entries and overlapping rules from deleting each other) |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Blocker

Closure cannot complete while required deliverables and real-VPP proofs remain absent (`ai/skills/ze-close.md` Precondition and Rules; `ai/rules/completion.md`):

1. **Missing functional `.ci` test (`test/ipsec/ipsec-vpp-final-entry-before-bind.ci`).** Named in End-to-End User Stories (#1), TDD Test Plan (Functional Tests), Integration Checklist, Deliverables Checklist, and RFC Documentation, but absent from `test/ipsec/` (only `test/ipsec/ipsec-vpp-unmatched-discard.ci` from `spec-ipsec-spd-final-discard-vpp-ospf` exists, and it only runs `ze config validate`).
2. **Real-VPP packet and restart-replay proof not added or run.** Commit `f153abcc31` explicitly left `"Not yet run on a real VPP. The gaps of RFC4301-5-1, RFC4301-5.2-1 and RFC4301-5.2-9 stay open until it is."` In `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`, `TestVPPRealCleartextProbe` still calls `b.SetPolicyInterface(ifaceName)` (`finals=nil`) and `TestVPPRealCleartextCatchAllProbe` installs `PolicyRoleCatchAll` afterward rather than exercising `BindPolicyInterface` (`internal/component/ike/dataplane/vpp_policy.go`) and `reconcileDesiredStateLocked` (`internal/component/ike/dataplane/vpp_restored.go`) on a real VPP. `standards/rfc/short/rfc4301.md` on `HEAD` (`RFC4301-5.2-1`, `RFC4301-5-1`, `RFC4301-5.2-9`) still records the VPP WAN bind path as unverified with a packet on a real VPP (`./le test deployment vpp scenario ipsec-vpp-tunnel` tests `unmatched bypass` policy state via `ipsecTunnelFinalEntriesFault` in `internal/le/test/deployment/vppevidenceipsec_policy.go`, not `unmatched discard` packet drop on bind or `vpp/reconnected` replay).
3. **Unvalidated `A-3` and unexecuted scoped tests.** Assumption `A-3` (`TestVPPFinalEntryRetriedKeepsTheTunnelEntries` keeping wildcard tunnel `PROTECT` entries under Option 1C) remains `unvalidated` in the spec.

**What clears it:** Return to `/ze-implement` to create `test/ipsec/ipsec-vpp-final-entry-before-bind.ci` and add/run real-VPP pre-bind (`BindPolicyInterface`) and restart-replay (`reconcileDesiredStateLocked`) packet verification in `vpp_real_cleartext_integration_test.go` / `vppevidencecleartext.go` (then update `standards/rfc/short/rfc4301.md`, validate `A-3`, and run `./le rfc check`), OR obtain explicit owner approval to narrow the Deliverables / TDD Plan if `ipsec-vpp-tunnel` plus the unit tests in `vpp_final_entry_bind_test.go` and `final_entry_bind_test.go` are sufficient.

## Task

On VPP, Ze puts its SPD in force on the WAN interface before that SPD holds its final entry. Make the final entry go in first, on every path that binds, and report and retry a final entry that a VPP restart left out.

This work was items 3 and 4 of `spec-ipsec-spd-final-discard-vpp-ospf-spd-i-gaps` (closed, called "the source spec" below), and phase 5 of its design. The source spec landed the 10 second retry and its refusal record, on Linux XFRM only, in `9a67a64046`; `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "The timer for a refused final SPD entry", describes them. The design judge refused that phase on 2026-12-29, and it moved here. Item numbers below are the ones that spec uses.

### The two windows

- **Item 3: VPP binds the WAN interface before the final entry is in** (found by the independent audit of 2026-12-29, read, not run; proved live on VPP v26.06 on 2026-12-31). `SetPolicyInterface` binds the SPD holding the IKE BYPASS entries alone, and `assertUnmatched` installs the catch-all after it, so an inbound packet can cross in between. When `retryPolicyInterface` has the catch-all refused, it logs and the window stays open. The final entry goes into the SPD before the bind, and a start refusal binds alongside `doctor-ipsec-spd-catch-all-missing` and the 10-second retry (while a commit refusal fails before binding).
- **Item 4: a VPP restart under a running Ze** (same audit, read, not run; landed code verified against `HEAD` on 2026-12-31). The Phase 5 VPP replay landed in commit `7ccb495c5c` (`internal/component/ike/dataplane/vpp_restored.go`, `spec-vpp-failure-lifecycle`). As written there, `reconcileDesiredStateLocked` binds `desiredPolicyIface` BEFORE it replays `desiredSAs` and `desiredPolicies`, and logs failures at Warn only with no engine refusal record or retry. So it owes the order of item 3, and a failed replay owes a doctor finding and retry.

Both RFC rows keep `{gap}` while either window is open.

### Facts reconciled against HEAD on 2026-12-31

All 2026-12-29 readings match `HEAD`, and the previously uncommitted Phase 5 VPP recovery work is now landed (`7ccb495c5c`):

- Two paths bind, both in `internal/component/ike/dataplane/vpp_policy.go`:
  - `applyPolicyInterface` and `retryPolicyInterface` (`internal/component/ike/engine/apply.go`) call `SetPolicyInterface` (`setPolicyInterfaceLocked`). It creates the SPD (`ensureSPDCreated`), adds the WAN IKE UDP 500/4500 BYPASS entries (`addWANIKEBypass`), and immediately calls `bindSPDToInterface`. Only later in `applyConfigLocked` or `retryPolicyInterface` does `assertUnmatched` install the final entries.
  - `InstallPolicy` reaches `installSPDEntry` or `installProtectEntry`, both of which call `ensureSPD`. `ensureSPD` calls `bindSPDToInterface`, and only then does `sendSPDEntry` send the entry.
- So installing the final entry on an unbound backend binds first. **Reordering the engine's calls cannot meet the order rule: the backend has to change.**
- `SetPolicyInterface` binds a new interface before it unbinds the previous one (reusing the same `b.spdID`), so a failed move leaves the previous binding intact.
- Landed `reconcileDesiredStateLocked` (`internal/component/ike/dataplane/vpp_restored.go`, `7ccb495c5c`) runs on `vpp/reconnected` (`onDataplaneRestored` after `resetVPPHandlesLocked`) and `vpp/adopted` (`reconcileAdoptedLocked`). On restart, it binds `desiredPolicyIface` first, then replays `desiredSAOrder`, then replays `desiredPolicies` in slice append order. Failures are logged at Warn under `CodeDoctorIPsecVPPRecovery` with `vppRecoveryFix` alone, raising no `doctor-ipsec-spd-catch-all-missing` finding and triggering no 10 second retry. On `vpp/adopted` (`reconcileAdoptedLocked`), `resetVPPHandlesLocked` is NOT called: existing VPP state stays bound if already bound (`spdBound[swIfIndex]` and `spdEntryPresent` skip redundant RPCs), while any missing entries are replayed.
- The replay runs from an `iface.FollowDataplaneRestored` callback with the backend lock `b.mu` held (`onDataplaneRestored`). An apply takes `applyMu` first and `b.mu` inside each dataplane call. **A direct callback from the replay into the engine takes the two locks in the opposite order, so it can deadlock.**
- `finalEntryRetryDue` (`internal/component/ike/engine/final_entry_retry.go`) still returns `false` whenever `dp.RequiresPolicyInterface()` is true, and `unmatchedBoundInterfaceRefusal` (`internal/component/ike/engine/unmatched.go`) still promises no timer on VPP.
- An interface with no bound SPD judges no traffic: VPP enables its IPsec input and output features on an interface when an SPD is bound to it (`ipsec_interface_add_del_spd`; source row in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`). Clear traffic passes on an unbound interface, so holding off the bind without filling the SPD before binding does not close the window by itself. The order rule stops Ze from putting in force an SPD that has no final entry.
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` ("SPD dispositions" and "VPP recovery on `vpp/reconnected` and `vpp/adopted`") both state the bind-before-final-entry order today.

### Live VPP verification (2026-12-31)

Verified live on patched VPP v26.06 (`ze-vpp-deployment:latest`, Docker unprivileged container on `Rex Claude`) against `HEAD` (`986a9291df`) using `vppBackend` over GoVPP `/run/vpp/api.sock` and `packet-generator` traces:

1. **Current RPC sequence confirms bind before final entry on all three paths:**
   - `SetPolicyInterface("pg10")` sent `IpsecSpdAddDel(spd=3)` -> 4x IKE UDP 500/4500 `IpsecSpdEntryAddDelV2(prio=2147483647 BYPASS)` -> `IpsecInterfaceAddDelSpd(sw=7 spd=3)` with zero final entries in SPD 3 (`ike_bypass=4 entries=[]`).
   - Lazy `ensureSPD` via `InstallPolicy(PolicyRoleCatchAll)` with `policyIface="pg11"` sent `IpsecSpdAddDel(spd=3)` -> 4x IKE BYPASS -> `IpsecInterfaceAddDelSpd(sw=8 spd=3)` BEFORE `IpsecSpdEntryAddDelV2(DISCARD prio=-2147483648)`.
   - `reconcileDesiredStateLocked("reconnect")` after `resetVPPHandlesLocked()` sent `IpsecSpdAddDel(spd=3)` -> 4x IKE BYPASS -> `IpsecInterfaceAddDelSpd(sw=9 spd=3)` -> `IpsecSadEntryAddDelV3(sad=1)` -> `IpsecSpdEntryAddDelV2(DISCARD prio=-2147483648)`.
2. **Packet trace confirms the live inbound window on an IKE-bypass-only bound SPD:**
   - Binding `pg0` to SPD 1 holding only the 4 WAN IKE BYPASS entries enabled `ipsec4-input-feature`, `ipsec4-output-feature`, `ipsec6-input-feature`, and `ipsec6-output-feature` (`show interface features pg0`).
   - An inbound unmatched ICMP packet (`100.64.51.10 -> 100.64.45.1`) hit `ipsec4-input-feature` (`IPSec pkts received: 1`, `IPSec policy not matched: 1`) and crossed into `ip4-lookup -> ip4-receive` in the clear. (Outbound unmatched cleartext routed out `pg0` hit `ipsec4-output-feature` `IPSec policy (no match): 1` and dropped in `null-node`.) Inbound unmatched traffic leaks in clear throughout the window between `SetPolicyInterface` bind and `assertUnmatched` install.
3. **Pre-bind SPD population and rebind confirmed on real VPP v26.06:**
   - VPP v26.06 accepted `IpsecSpdEntryAddDelV2` for IN/OUT IPv4 and IPv6 final DISCARD entries (`priority -2147483648`), IKE UDP 500/4500 BYPASS entries (`priority 2147483647`), and an inbound `PROTECT` entry (`priority -2000`, `sa=1`) into an **unbound** SPD (`IpsecSpdDump` confirmed all entries present prior to `IpsecInterfaceAddDelSpd`).
   - Binding `pg1` (`set interface ipsec spd pg1 2`) to that pre-filled SPD activated IPsec features so the very first inbound packet was immediately dropped by `ipsec4-input-feature` (`IPSec policy discard`, `policy 4`).
   - Binding `pg2` to the same already-filled SPD while `pg1` stayed bound (`set interface ipsec spd pg2 2`) immediately dropped the first inbound packet on `pg2` (`IPSec policy discard`), and `set interface ipsec spd pg1 2 del` then detached `pg1` leaving SPD 2 bound solely to `pg2`.

### Order rule

The final entry goes into the SPD before the bind, on every path that binds: a start, a commit, a late interface, a move to another interface, the timed retry, the replay after a restart and the reconcile after an adoption.

### Design architecture (Thomas approved all recommended options on 2026-12-31)

1. **Pre-bind SPD final-entry population for all bind paths (`vpp_policy.go`, `vpp_restored.go`, `dataplane.go`, `apply.go`, settled under C-2 Option A):**
   - Extend the per-interface SPD backend contract (alongside `SetPolicyInterface` in `dataplane.go` and `vppBackend` in `vpp_policy.go`) with explicit pre-bind final-entry parameters (e.g., `BindPolicyInterface(name string, finals []SPParams) error` / storing `desiredFinals` on `vppBackend` alongside `desiredPolicyIface`):
     - On **initial bind** (start, first commit, late interface via `retryPolicyInterface`): create `b.spdID`, install WAN IKE BYPASS entries, install the four IN/OUT IPv4/IPv6 `PolicyRoleCatchAll` final entries, and only **then** send `IpsecInterfaceAddDelSpd` (`bindSPDToInterface`). On reload, any refusal in `finals` fails before `bindSPDToInterface` and rolls back the newly created SPD; on start/retry, ruling 5c keeps accepted entries and proceeds to bind while recording `unmatchedStartRefusal`.
     - On **interface move** (`<a> -> <b>`): `b.spdID` already holds the running `finals` (or updates `finals` first if changed), so binding `<b>` before unbinding `<a>` attaches `<b>` to an SPD holding its final entries, and a failed bind on `<b>` leaves `<a>` bound.
     - On **lazy `ensureSPD` fallback in `InstallPolicy` (settled C-2 Option A):** before `bindSPDToInterface`, `ensureSPD` installs any stored `desiredFinals` (and WAN IKE BYPASS entries), refusing closed if no `desiredFinals` are recorded when an active interface configuration exists, providing defense-in-depth beside explicit pre-bind calls from `applyPolicyInterface` and `retryPolicyInterface`.
     - On **VPP restart replay (`reconcileDesiredStateLocked`)**: create `b.spdID` and install WAN IKE BYPASS entries -> replay `desiredSAs` -> replay `desiredPolicies` prioritizing `PolicyRoleCatchAll` final entries ahead of non-final entries (plus stored `desiredFinals` if absent from `desiredPolicies`) -> call `bindSPDToInterface(b.desiredPolicyIface, swIfIndex)` LAST. On `vpp/adopted` (`reconcileAdoptedLocked`), keep existing bound SPDs when `spdEntryPresent` confirms finals are held, or re-install any missing final entry idempotently.
2. **Lock-safe replay refusal reporting from backend to engine (`vpp_restored.go`, `register.go`, `dynamic_wan.go`):**
   - Following the sink registration pattern in `register.go` (`RegisterXFRMRollbackFailed`, `RegisterESPFormReaderStopped`), record any `PolicyRoleCatchAll` replay failure in an atomic/latched backend error field under `b.mu` (or clear it when replay succeeds whole), and invoke a registered callback (`RegisterVPPRecoveryCatchAllSink`) **strictly after `b.mu.Unlock()` returns** in `onDataplaneRestored`. The sink calls `s.kickAddressWorker()`, avoiding `b.mu -> applyMu` lock inversion. Under `applyMu`, `followAddress` consumes the latched replay state: if non-nil, it records `unmatchedStartRefusal(s.applied.Unmatched, replayErr)` (raising `doctor-ipsec-spd-catch-all-missing`), sets `s.discardInForce.Store(false)`, and `finalEntries.arm(s)` arms the 10-second retry timer; when replay succeeds whole and had a prior refusal, clearing `s.unmatchedRefused = nil` clears the doctor finding and updates `discardInForce`.
3. **Start and restart replay with refused final entry (settled C-1 Option A):**
   - Preserve owner ruling 5c for startup and match it on `vpp/reconnected` restart replay: retain any final entries VPP accepted, send `bindSPDToInterface` even if one of the four `PolicyRoleCatchAll` entries was refused during start or restart replay (so IKE bypasses and tunnels recover instead of blackholing peers), surface `doctor-ipsec-spd-catch-all-missing`, and retry every 10 seconds until installed.
4. **10-second timed retry enabled on VPP (`final_entry_retry.go`, `unmatched.go`, `spd_policy.go`):**
   - Enabled cleanly once `spec-ipsec-refused-commit-restores-the-spd` (Option 1C) ensures final entries and overlapping operator/child rules do not delete each other on VPP. Remove `if dp.RequiresPolicyInterface() { return false }` from `finalEntryRetryDue`, route VPP start/replay refusals through `unmatchedStartRefusal` instead of `unmatchedBoundInterfaceRefusal`, and unify `spdStartRetryClause` so XFRM and VPP use identical 10-second retry wording (`retryNodeWideFinalEntry` then `retryRefusedSPDPolicies`). Replace `TestNoTimedRetryOnABoundInterfaceBackend` with `TestVPPFinalEntryRetriedKeepsTheTunnelEntries`.

## Required Reading

### Platform and Subsystem Doors
- [ ] `ai/doors/system.md` - always-on boundaries, `ze_vpp`/`ze_ike` compile gates, in-process engine contracts
  → Constraint: `internal/component/ike/dataplane` stays ungated outside `ze_ike`, with VPP code isolated under `ze_vpp` build tags; callbacks between dataplane and engine enter via sink registration without import cycles.
- [ ] `internal/component/ike/README.md` - `dataplane` and `engine` package boundaries (`RunsInProcessOnly`)
  → Constraint: `engine` runs inside the daemon and drives `dataplane` via `applyMu`; VPP restart recovery callbacks cannot take `applyMu` under `b.mu`.
- [ ] `docs/architecture/ike/README.md` - IKE architecture overview and `ze_ike` / `ze_vpp` feature-gate rules
  → Constraint: Pre-bind interface methods in `dataplane.go` must compile identically with and without `ze_vpp`.

### Architecture Docs
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` ("SPD dispositions", "VPP recovery on `vpp/reconnected` and `vpp/adopted`") - current VPP SPD bind flow, `SetPolicyInterface`, `ensureSPD`, and VPP restart replay
  → Decision: Departs from both sections to populate `PolicyRoleCatchAll` final entries before `bindSPDToInterface` on initial bind, move, lazy fallback, and restart replay, and to report replay refusals outside `b.mu`.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` ("Design decisions", "The timer for a refused final SPD entry") - `addressWorker` single-writer serialization and `finalEntryRetry`
  → Decision: Departs from "The timer runs on the Linux kernel backend only" so VPP arms the same `addressWorker` 10-second timer for refused node-wide final and operator entries.
- [ ] `docs/guide/ipsec.md` ("When the entry is not there") - operator explanation of `discard`/`bypass` startup refusals and 10-second retry
  → Constraint: Must be updated alongside code to document VPP 10-second retry behavior and pre-bind SPD order.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md` (`RFC4301-5-1`, `RFC4301-5.2-1`, `RFC4301-5.2-9`) - unmatched traffic discard requirements and documented VPP bind/restart windows
  → Constraint: Closing Item 3 (bind-before-final-entry) and Item 4 (restart replay bind order + doctor/retry) closes two of the remaining `{gap}` windows in `RFC4301-5-1`, `RFC4301-5.2-1`, and `RFC4301-5.2-9`.

**Key insights:**
- Reordering engine calls alone cannot fix Item 3 because `vpp_policy.go`'s `setPolicyInterfaceLocked` and `ensureSPD` call `bindSPDToInterface` before returning.
- `reconcileDesiredStateLocked` (`vpp_restored.go`) runs inside `onDataplaneRestored` holding `b.mu`, so reporting a missed final entry to `ikeEngineState` must defer until after `b.mu.Unlock()` and wake `addressWorker` (`kick`).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/ike/dataplane/vpp_policy.go` - `setPolicyInterfaceLocked` creates SPD and installs IKE UDP 500/4500 bypasses then immediately calls `bindSPDToInterface`; `ensureSPD` in `InstallPolicy` also calls `bindSPDToInterface` before `sendSPDEntry`; `SetPolicyInterface` binds new WAN interface before unbinding old one reusing `b.spdID`.
- [ ] `internal/component/ike/dataplane/vpp_restored.go` - `reconcileDesiredStateLocked` runs under `b.mu` on `vpp/reconnected` and `vpp/adopted`, replays `desiredPolicyIface` first, then `desiredSAOrder`, then `desiredPolicies` in insertion order, and only logs Warn (`CodeDoctorIPsecVPPRecovery`) on failure without notifying the engine.
- [ ] `internal/component/ike/dataplane/dataplane.go` - defines `Dataplane`, `SetPolicyInterface`, `SPParams`, and `SPAction`; lacks a pre-bind final-entry parameter or recovery catch-all refusal sink.
- [ ] `internal/component/ike/engine/apply.go`, `dynamic_wan.go` - `applyPolicyInterface` and `retryPolicyInterface` bind interface before `assertUnmatched`; `addressWorker.run` serializes applies, `followAddress`, and timed retries under `applyMu`.
- [ ] `internal/component/ike/engine/final_entry_retry.go`, `unmatched.go`, `spd_policy.go` - `finalEntryRetryDue` returns `false` when `dp.RequiresPolicyInterface()`; `unmatchedBoundInterfaceRefusal` and `spdStartRetryClause` suppress 10-second retry wording on VPP.

**Behavior to preserve:**
- Move semantics in `SetPolicyInterface` (bind new interface before unbinding old interface reusing `b.spdID` so failed moves leave the running binding intact).
- Empty `vpn ipsec {}` behavior on VPP (`teardownEmptyPolicyInterfaceCatchAll`, skipping catch-all when no IPsec peers or policies are configured).
- Owner ruling 5c startup continuity on refused catch-all (`doctor-ipsec-spd-catch-all-missing` + continue bringing up IKE bypass and tunnels).
- `vpp/adopted` (`incarnation.Tracker.Same`) preserving already-installed SPD entries in the running VPP without flushing handles.
- All Linux XFRM dataplane and engine retry behavior.

**Behavior to change:**
- Populate IN/OUT IPv4/IPv6 `PolicyRoleCatchAll` final entries inside VPP's SPD before calling `bindSPDToInterface` on startup, reload commit, late interface retry, interface move, lazy `ensureSPD` fallback (C-2 Option A), and `vpp/reconnected` / `vpp/adopted` replay.
- Bind SPD even when a start or `vpp/reconnected` replay final-entry install fails partially (C-1 Option A), record `unmatchedStartRefusal` safely outside `b.mu` via `addressWorker.kick()` -> `followAddress`, and run the 10-second retry timer on VPP just like XFRM.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Pre-bind WAN SPD interface setup | `vppBackend.SetPolicyInterface`, `setPolicyInterfaceLocked`, `ensureSPD`, `internal/component/ike/dataplane/vpp_policy.go` | Creates `b.spdID`, installs IKE UDP 500/4500 bypasses, immediately binds WAN interface via `bindSPDToInterface` before final entries | Extends: adds pre-bind `PolicyRoleCatchAll` population (from explicit caller list and stored `desiredFinals`) before `bindSPDToInterface` on both explicit and `ensureSPD` paths |
| VPP desired-state restart replay | `onDataplaneRestored`, `reconcileAdoptedLocked`, `reconcileDesiredStateLocked`, `internal/component/ike/dataplane/vpp_restored.go` | Under `b.mu`, binds `desiredPolicyIface` first, replays `desiredSAOrder`, replays `desiredPolicies`, and only Warn-logs failures | Extends: reorders `reconcileDesiredStateLocked` so SPD + IKE bypass + SAs + `desiredPolicies` (`PolicyRoleCatchAll` first) install before `bindSPDToInterface`, and tracks latched final-entry replay failure |
| Lock-safe dataplane-to-engine refusal sink | `RegisterXFRMRollbackFailed`, `RegisterESPFormReaderStopped`, `internal/component/ike/dataplane/espform_state.go` and `internal/component/ike/engine/register.go` | Delivers dataplane error state from async workers to engine safely via registered sink functions | Extends: adds a `RegisterVPPRecoveryCatchAllSink` invoking `s.kickAddressWorker()` strictly after `b.mu.Unlock()` so `followAddress` consumes the latched refusal under `applyMu` |
| Refused final-entry 10 s retry timer | `finalEntryRetryDue`, `retryRefusedFinalEntries`, `unmatchedStartRefusal`, `spdStartRetryClause`, `internal/component/ike/engine/` | Runs every 10 s inside `addressWorker.run` under `applyMu`, gated off when `dp.RequiresPolicyInterface()` is true | Extends: removes the `dp.RequiresPolicyInterface()` gate and `unmatchedBoundInterfaceRefusal` branch so VPP shares the 10-second retry timer with XFRM |
| XFRM kernel interface final entries | `installXFRMInterfaceEntries`, `retryInterfaceFinalEntries`, `internal/component/ike/engine/unmatched_xfrm_interface.go` | Installs final entries on bound XFRM netdevs | Does not apply: VPP uses one WAN-bound SPD with `IfIndex == 0` and refuses XFRM `IfIndex != 0` entries |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | covering door (`pkg cmd internal`) | "Always-on code MUST NOT import a gated package." | agrees | `dataplane.go` stays ungated (`!ze_vpp` and `!ze_ike`), with all VPP calls in `vpp_*.go` (`//go:build ze_vpp`) and engine callbacks registered via sinks |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/engine` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now, and a process of its own (`external { run "ze plugin ike"; }`) is refused. The main session recommended it and Thomas answered yes. The reason: an engine in a separate process installs live tunnels that show, clear, the health check and redistribution do not see." | agrees | Keeps `ike` `RunsInProcessOnly` and connects `vppBackend` replay notifications to `ikeEngineState` in-process via registered sink and `addressWorker` |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | The timer for a refused final SPD entry | `internal/component/ike/engine/final_entry_retry.go` | "The timer runs on the Linux kernel backend only. A backend that binds its SPD to one interface (`RequiresPolicyInterface`, VPP) never arms it" | departs | Departs by enabling the 10-second timer for refused `PolicyRoleCatchAll` and `spdRefused` entries on VPP too once `spec-ipsec-refused-commit-restores-the-spd` Option 1C keeps VPP final entries and wildcard rules intact |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane/vpp_policy.go` | "In VPP v26.06, `ipsec_set_interface_spd` stores one `spd_index` per `sw_if_index` in `im->spd_index_by_sw_if_index` (so one SPD may bind to multiple interfaces), refuses an add on an interface that already holds an SPD with `VNET_API_ERROR_SYSCALL_ERROR_2`, and enables `ipsec4/6-output-feature` on `ip4/6-output` (egress interface) and `ipsec4/6-input-feature` on `ip4/6-unicast` (receiving interface)." | agrees | Motivates pre-populating IN/OUT IPv4/IPv6 final entries into `b.spdID` before calling `IpsecInterfaceAddDelSpd`, and moving new interface bind ahead of old unbind |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike/dataplane/vpp_policy.go` | "It installs explicit IKE UDP 500 and 4500 BYPASS entries before it binds the interface (`ensureIKEBypass`)." | departs | Departs to state that VPP installs explicit IKE UDP 500/4500 BYPASS entries AND IN/OUT IPv4/IPv6 `PolicyRoleCatchAll` final entries before binding the WAN interface on every bind path |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike/dataplane/vpp_restored.go` | "and replays `desiredPolicyIface`, `desiredSAs` in installation order, and `desiredPolicies` in installation order (`reconcileDesiredStateLocked`)." | departs | Departs to replay SPD creation + WAN IKE bypass + `desiredSAs` + `desiredPolicies` (`PolicyRoleCatchAll` final entries first) BEFORE binding `desiredPolicyIface`, and to notify the engine outside `b.mu` if a final entry fails replay |
| `docs/guide/ipsec.md` | When the entry is not there | `internal/component/ike/engine/unmatched.go` | "On the VPP backend Ze does not try again on a timer." | departs | Departs so VPP retries refused start/replay final entries and operator entries on the same 10-second timer as Linux XFRM |
| `docs/architecture/testing/interop.md` | Design decisions | docs/architecture/testing/interop.md | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | Leaves interop test suite isolation and fixture contracts untouched |
| `docs/architecture/testing/interop.md` | Design decisions | docs/architecture/testing/interop.md | "End the historical 4.2 api-flow comparison when the first route " | agrees | Leaves interop test suite isolation and fixture contracts untouched |
| `docs/architecture/testing/interop.md` | Design decisions | docs/architecture/testing/interop.md | "Repair the scoped VPN helper startup race in spec #4. Thomas cho" | agrees | Leaves interop test suite isolation and fixture contracts untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "we should use/store the hash of the yang we pre-compiled and che" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A fresh download generates the built-in YANG cache on its first " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The interactive CLI and config editor follow shell key conventio" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The settings a client gives feature X (the BFD timers or the BFD" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them t" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes:" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A session editor (SSH, attached console) offers adoption when it" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The adoption offer is by identity (account and origin). It does " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Adopting requires the `config set` permission, the one typing th" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Only the sessions of the same user and the same origin are offer" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The config editor's session verbs are verb first: `show sessions`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The allow and deny source lists of a service are checked by the " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "WireGuard, whose socket the kernel holds, offers the same allow " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "`policy { address-group <name> }` is Ze's one named list of addr" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Refuse the commit: a deny, drop or reject rule that names an emp" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "One keyword, `none`, may stand alone in any address list and mea" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A deny, drop or reject rule whose own address list is the litera" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "is superseded where it refuses a blocking rule naming a group th" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Every named definition a config references by `@name` lives unde" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An address group names each source of its members by the form of" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A list may name a defined empty group alongside other members. W" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A nonempty group with no address of the table’s family is refuse" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The longest matching prefix wins across service `allow-from` and" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Equal-length matches on both service lists deny access. This app" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A management access change that would lock out the committing se" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Protect the entire `policy` root against data-plane pruning at s" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Investigate chained set lookups and XFRM marks before setting an" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An address group has at most one membership source among `cidr`," | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An address group `url` accepts HTTP and HTTPS without a scheme w" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Use the group-level `invert yes` modifier for the complement of " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The 2026-12-12 row above is narrowed under the Linux `nf_tables`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Add `external` as a 6th mutually exclusive firewall-augmented me" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "When the same YANG structure or type is needed in two places, fa" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Use `tcp-mss` for the fixed MSS in firewall and policy routing r" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Every service that contacts a configured server states the sourc" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The source address of the row above is set on each server, not o" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Ze has no built-in server. It contacts no outside service, a DNS" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An IPsec peer that Ze connects to follows the source address rul" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Completion lists the well-known public DNS servers (Google, Clou" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "outbound `source-address` also accepts `listener` to send from the listener's binding address" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The 2026-12-12 `policy` root protection row above stands with th" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The shared draft of the session editor keeps the full text of ev" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Pending changes carry no numbers: a change is new when its line " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "When Ze cannot tell what the operator meant, or a commit would o" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An entry renamed, saved, and renamed again shows as two pending " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "When you delete an entry in which a colleague had saved an edit," | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "`discard saved all` clears a shared draft that Ze cannot read. I" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "`discard force <path>` confirms a discard that Ze stopped. Thoma" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Resuming a session that clashes with the current one saves the d" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | docs/architecture/plugin/plugin-system.md | "With no daemon running, a command that parses a config starts ea" | agrees | Leaves query-mode plugin declaration and process architecture rules untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | docs/architecture/plugin/plugin-system.md | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Leaves query-mode plugin declaration and process architecture rules untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md | "Every engine operation names the message it carries or `none` wi" | agrees | Leaves engine operation declarations and lossless EventBus contracts untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md | "Engine-to-plugin event delivery never drops events on queue over" | agrees | Leaves engine operation declarations and lossless EventBus contracts untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md | "At boot, a plugin that only an optional dependency edge loads (o" | agrees | Leaves engine operation declarations and lossless EventBus contracts untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Leaves engine operation declarations and lossless EventBus contracts untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "Static policy groups hold values without per-entry expiry. This " | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "All firewall tables referencing a dynamic policy group share its" | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "Refresh the shared expiry of a learned address on each successfu" | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "The 2026-12-13 cross-table row above is narrowed under the Linux" | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "Preserve learned `dynamic` group entries and remaining timeouts " | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "A commit fails when it configures a feature that programs only t" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "A configuration that holds such a mismatch is refused at daemon " | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The VPP firewall verifier, not a YANG annotation, decides whethe" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Every data-plane selector names the plane it programs, `kernel` " | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "BGP egress next-hop rewriting belongs exclusively in the export " | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Egress export chains configure next-hop rewriting through one un" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Within an export chain, explicit next-hop sets" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Auto-appended trailing `next-hop:auto` applies only to forwarded" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Every automatic filter-chain member Ze inserts" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The rule of 2026-11-23 above, that a configuration which holds a" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The two rows of 2026-11-26 above hold for the additional service" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "When a plugin whose `mandatory` value is `yes` fails at boot, ze" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Keep existing plugin failure handling. This supersedes both plug" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The two reactor commands that write to a peer's session under th" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "An incomplete BGP peer definition, an undecodable peer family or" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "An accepted configuration commit retries every BGP neighbour who" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "A firewall term's `source-address` and `destination-address` are" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` i" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Ze provides the built-in `admin` and `read-only` authorization p" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Ze accepts by default a second BGP session whose neighbor presen" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Ze never starts with a policy route (`policy route`) left out be" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The two 2026-11-26 and 2026-11-29 rows above stand with the earl" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "By default a long-lived stale route is to be withheld from every" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `RFC4301-5-1` | "[RFC4301-5-1] [MUST] If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded (§5)" | agrees | Closes the VPP interface-bind and VPP restart-replay inbound cleartext windows documented in `RFC4301-5-1` and enables automatic 10-second retry on VPP |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `RFC4301-5.2-1` | "[RFC4301-5.2-1] [MUST] Since the SPD-I is just a part of the SPD, if a packet that is looked up in the SPD-I cannot be matched to an entry there, then the packet MUST be discarded. (§4.4.1)" | agrees | Eliminates paths two (VPP WAN bind before final entry) and three (VPP restart replay bind-first and missing retry/finding) of the five documented gaps |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `RFC4301-5.2-9` | "[RFC4301-5.2-9] [MUST] (No SAs are created in response to receipt of a packet that requires IPsec protection; only BYPASS or DISCARD cache entries can be created this way.) If there is no match, discard the traffic. (§5.2)" | agrees | Eliminates the same VPP bind-before-final-entry and restart-replay SPD-I gaps on inbound unmatched packets |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Configuration start, reload commit, or `addressWorker` `retryPolicyInterface` in `internal/component/ike/engine/apply.go`.
- VPP reconnect / adopt recovery callback in `internal/component/ike/dataplane/vpp_restored.go` (`onDataplaneRestored`).
- 10-second retry timer tick in `internal/component/ike/engine/dynamic_wan.go` (`addressWorker.run` -> `retryRefusedFinalEntries`).

### Transformation Path
1. **Explicit interface bind / move / late bind:** `applyPolicyInterface` / `retryPolicyInterface` calls pre-bind interface setup on `dp` with desired WAN interface name and current `unmatched` `PolicyRoleCatchAll` entries (`IN`/`OUT` IPv4/IPv6). `vppBackend` stores `desiredPolicyIface` and `desiredFinals`, creates `b.spdID`, installs WAN IKE bypasses, installs all `PolicyRoleCatchAll` entries into the unbound SPD, and then calls `bindSPDToInterface` (on reload failing before bind if any final entry fails; on start/retry binding with partial-refusal reporting under ruling 5c).
2. **Lazy fallback in `InstallPolicy` -> `ensureSPD` (C-2 Option A):** If an unbound `InstallPolicy` reaches `ensureSPD` when `b.policySwIfIndex == 0`, `ensureSPD` installs WAN IKE bypasses and stored `desiredFinals` before calling `bindSPDToInterface` and fails closed if none are recorded while IPsec is active.
3. **VPP restart / adoption replay (`onDataplaneRestored` -> `reconcileDesiredStateLocked`):** Under `b.mu`, creates SPD and installs WAN IKE bypasses -> installs `desiredSAs` -> installs `desiredPolicies` (`PolicyRoleCatchAll` entries ordered before non-final rules, plus `desiredFinals`) -> binds `desiredPolicyIface` LAST (binding even if a `PolicyRoleCatchAll` install failed per C-1 Option A, while latching the refusal error). After `b.mu.Unlock()`, invokes the registered replay refusal sink -> `s.kickAddressWorker()`. Under `applyMu`, `followAddress` consumes the latched replay refusal, updates `s.unmatchedRefused` (`doctor-ipsec-spd-catch-all-missing`) and `s.discardInForce`, and arms the 10-second timer.
4. **Timed retry on VPP:** `finalEntryRetryDue` returns `true` for VPP whenever `s.unmatchedRefused != nil` or `len(s.spdRefused) > 0`; `retryRefusedFinalEntries` runs under `applyMu` and retries `PolicyRoleCatchAll` then refused operator entries every 10 seconds until installed.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine (`ikeEngineState`) ↔ Dataplane (`vppBackend`) | Internal Go interface methods (`internal/component/ike/dataplane/dataplane.go`) plus lock-safe registered sink (`RegisterVPPRecoveryCatchAllSink`) | Design |
| Dataplane (`vppBackend`) ↔ VPP v26.06 API | GoVPP `IpsecSpdAddDel`, `IpsecSpdEntryAddDelV2`, `IpsecSadEntryAddDelV3`, `IpsecInterfaceAddDelSpd` | Live VPP v26.06 verified |

### Changed-Wire Census

**Search evidence:** Searched `IpsecSpd`, `IpsecInterfaceAddDelSpd`, `SetPolicyInterface`, `RequiresPolicyInterface`, `reconcileDesiredStateLocked`, and `RegisterXFRMRollbackFailed` across `internal/` and `pkg/`. No wire packet format, YANG schema, GoVPP `.api` schema, or external plugin RPC (`pkg/plugin/rpc`) changes; every change is Go call ordering inside `internal/component/ike/dataplane` (driving existing GoVPP messages) and in-process `internal/component/ike/engine` state tracking. No external or on-wire protocol format is modified.

### Integration Points
- `internal/component/ike/dataplane/dataplane.go` - pre-bind interface bind seam and sink registration for VPP final-entry replay refusals.
- `internal/component/ike/dataplane/vpp_policy.go` - pre-bind final-entry ordering in explicit bind (`setPolicyInterfaceLocked`) and `ensureSPD` fallback.
- `internal/component/ike/dataplane/vpp_restored.go` - replay order (`PolicyRoleCatchAll` ahead of `bindSPDToInterface`) and outside-`b.mu` sink notification in `onDataplaneRestored`.
- `internal/component/ike/engine/apply.go`, `dynamic_wan.go`, `final_entry_retry.go`, `unmatched.go`, `spd_policy.go`, `register.go` - pre-bind wiring, replay refusal consumption under `applyMu`, and VPP 10-second retry activation.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Engine drives `dataplane` interface methods under `applyMu`; VPP replay signals engine only via registered sink invoking `kickAddressWorker` -> `followAddress` under `applyMu` |
| No unintended coupling (components stay isolated) | Yes | `engine` stays decoupled from VPP internals behind `dataplane.Dataplane` and sink functions; zero GoVPP types leak into `engine` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `addressWorker`, `finalEntryTimer`, `unmatchedStartRefusal`, and `FollowDataplaneRestored` rather than spawning a second timer or worker |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane policy installation path only; ESP packet path untouched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new plugin, family, or CLI command is added; capability checks continue querying `dp.RequiresPolicyInterface()` and `BackendCapabilitiesFor` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `RegisteredBackends`, `RequiresPolicyInterface`, `spdInstallCheckDecl`, `engineDoctorChecks`; all existing registries discover `vpp` dynamically via `RegisterProduction` / `doctor-ipsec-spd-catch-all-missing` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | VPP v26.06 accepts `IpsecSpdEntryAddDelV2` (BYPASS, DISCARD, PROTECT) into an unbound SPD (`b.spdID`) prior to `IpsecInterfaceAddDelSpd`, and enforces those rules on the first packet immediately upon bind | Live VPP v26.06 GoVPP + `packet-generator` trace run on Rex Claude on 2026-12-31 | Pre-bind install would fail and prevent binding | Live VPP v26.06 verification (2026-12-31) + `TestVPPFinalEntryPrecedesTheBind` | validated |
| A-2 | Binding interface B to a pre-populated SPD while interface A stays bound succeeds before unbinding interface A on VPP v26.06 | Live VPP v26.06 trace on `pg1` -> `pg2` + `ipsec_set_interface_spd` source check (`2026-12-31`) | Move between WAN interfaces would drop old SPD before binding new | Live VPP v26.06 verification (2026-12-31) + `TestVPPFinalEntryPrecedesTheBind` | validated |
| A-3 | `spec-ipsec-refused-commit-restores-the-spd` (Option 1C) keeps VPP `PolicyRoleCatchAll` final entries intact beside overlapping operator wildcards and wildcard peer `PROTECT` entries | Live VPP v26.06 priority-order test with patch `0109` (`2026-12-31`) | 10-second final-entry retry on VPP could delete active operator/PROTECT rules | `TestVPPFinalEntryRetriedKeepsTheTunnelEntries` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Calling `engine` under `b.mu` inside `onDataplaneRestored` deadlocks against `applyMu` -> `b.mu` | `-race` deadlock between `followAddress` and `onDataplaneRestored` | Store latched refusal under `b.mu` and invoke engine sink (`kickAddressWorker`) strictly AFTER `b.mu.Unlock()` returns |
| R-2 | Partial refusal of `PolicyRoleCatchAll` on start or `vpp/reconnected` leaves tunnels dead if interface stays unbound | Peers fail to re-establish after VPP crash/restart under partial VPP refusal | Bind SPD anyway (C-1 Option A, matching ruling 5c), raise `doctor-ipsec-spd-catch-all-missing`, and retry every 10 seconds |
| R-3 | Lazy `InstallPolicy` reaching `ensureSPD` before any final entries are recorded binds an unprotected SPD | Inbound unmatched packets cross in clear during out-of-order calls | Install stored `desiredFinals` inside `ensureSPD` before bind and fail closed if `desiredFinals` is empty when IPsec is active (C-2 Option A) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Inbound packets leak in clear during VPP WAN bind or restart, or legitimate tunnels fail to come up on partial start/restart refusal, or `onDataplaneRestored` deadlocks with `applyMu` |
| How is it reverted? | Reverting the `dataplane` pre-bind change and restoring the `RequiresPolicyInterface()` early return in `finalEntryRetryDue` restores prior behavior cleanly |
| Who else touches this path? | `spec-ipsec-refused-commit-restores-the-spd` (Option 1C coexistence in `vpp_policy.go`) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `applyPolicyInterface` / `retryPolicyInterface` (`internal/component/ike/engine/apply.go`) | → | `vppBackend` pre-bind SPD final-entry population before `bindSPDToInterface` (`vpp_policy.go`) | `TestVPPFinalEntryPrecedesTheBind` |
| `onDataplaneRestored` (`internal/component/ike/dataplane/vpp_restored.go`) | → | `reconcileDesiredStateLocked` (`PolicyRoleCatchAll` before bind) -> outside-`b.mu` sink -> `kickAddressWorker` -> `followAddress` (`unmatchedStartRefusal`) | `TestVPPReplayInstallsTheFinalEntryFirst` |
| `addressWorker.run` timer (`internal/component/ike/engine/dynamic_wan.go`) | → | `finalEntryRetryDue` -> `retryRefusedFinalEntries` on VPP retrying missed catch-all and `spdRefused` entries | `TestVPPFinalEntryRetriedKeepsTheTunnelEntries` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | VPP binds the WAN interface at start, on a commit, on a late interface (`retryPolicyInterface`), or on a move to another interface | The SPD receives IN and OUT final entries (`PolicyRoleCatchAll`) of both families BEFORE `IpsecInterfaceAddDelSpd` is sent (`ensureSPD` fallback installs stored `desiredFinals` first or refuses closed if absent per C-2 Option A). A commit whose final entry is refused fails before binding and preserves any previous binding | At start/retry, a refused final entry keeps accepted entries, binds the SPD so tunnels come up (ruling 5c), records `doctor-ipsec-spd-catch-all-missing`, and retries every 10 seconds |
| AC-2 | VPP restarts (`vpp/reconnected`) or is adopted (`vpp/adopted`) under a running Ze | `reconcileDesiredStateLocked` creates SPD + WAN IKE bypasses, replays SAs and `desiredPolicies` (`PolicyRoleCatchAll` final entries before non-final entries), and binds `desiredPolicyIface` LAST. A failed final entry binds under C-1 Option A, reports `doctor-ipsec-spd-catch-all-missing` safely outside `b.mu`, and retries every 10 seconds; succeeding on recovery clears the finding | Packets arriving on the restarted VPP process before `iface` + `ike` replay finishes meet no SPD until Ze reaches the restarted VPP |
| AC-3 | VPP refuses a final entry at start with an operator entry refused too, while a wildcard tunnel is established | The 10-second timer runs on VPP (`finalEntryRetryDue` true), installs the missing final entry then retries the operator entry, and preserves the wildcard tunnel's `PROTECT` entries under Option 1C | While the final entry remains refused, the operator entry stays deferred in `spdRefused` and reported in `ze doctor` |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Enables `vpn ipsec` on VPP interface | `applyPolicyInterface` -> pre-bind SPD with `PolicyRoleCatchAll` IN/OUT IPv4/IPv6 -> `IpsecInterfaceAddDelSpd` -> first inbound packet matches final DISCARD/BYPASS | `test/ipsec/ipsec-vpp-final-entry-before-bind.ci` and `TestVPPFinalEntryPrecedesTheBind` |
| 2 | Restarts VPP under a running Ze daemon | `vpp/reconnected` -> `reconcileDesiredStateLocked` installs IKE bypass + SAs + `PolicyRoleCatchAll` + rules -> binds WAN interface last -> raises `doctor-ipsec-spd-catch-all-missing` & arms 10 s retry on partial refusal | `TestVPPReplayInstallsTheFinalEntryFirst` and `vpp_restored_test.go` |
| 3 | Clears temporary condition causing start final-entry refusal on VPP | 10 s timer (`addressWorker.run`) -> `retryRefusedFinalEntries` -> installs final entry and operator entries without disturbing live wildcard `PROTECT` SAs | `TestVPPFinalEntryRetriedKeepsTheTunnelEntries` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestVPPFinalEntryPrecedesTheBind` (`internal/component/ike/dataplane`, `engine`) | Every bind path (`SetPolicyInterface`, interface move, `retryPolicyInterface`, lazy `ensureSPD` fallback) sends `IpsecSpdEntryAddDelV2(PolicyRoleCatchAll)` before `IpsecInterfaceAddDelSpd`; commit refusal aborts pre-bind | |
| `TestVPPReplayInstallsTheFinalEntryFirst` (`internal/component/ike/dataplane`, `engine`) | `reconcileDesiredStateLocked` replays `PolicyRoleCatchAll` ahead of `bindSPDToInterface`; partial replay refusal binds per C-1 Option A, invokes sink strictly outside `b.mu` (verified under `-race`), sets `doctor-ipsec-spd-catch-all-missing`, and clears when whole replay recovers | |
| `TestVPPFinalEntryRetriedKeepsTheTunnelEntries` (`internal/component/ike/engine`) | `finalEntryRetryDue` returns `true` on VPP; 10-second retry installs refused catch-all then operator entries without deleting live wildcard tunnel `PROTECT` entries | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| VPP `PolicyRoleCatchAll` priority (`PriorityUnmatched`) | `math.MinInt32` (`-2147483648`) below operator `order` max `2147483647` | `-2147483648` | operator order `<1` refused | operator order `>2147483647` refused |
| VPP retry timer (`finalEntryRetry`) | `10s` fixed | `10s` | `0s` | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-vpp-final-entry-before-bind` | `test/ipsec/ipsec-vpp-final-entry-before-bind.ci` | Enable `vpn ipsec` on VPP (`unmatched discard` and `unmatched bypass`), move interface, and restart VPP; assert catch-all precedes bind, doctor reports refused final entries, and 10 s retry installs them | |
| Real VPP replay & cleartext integration proofs | `internal/component/ike/dataplane/vpp_restored_test.go`, `vpp_real_cleartext_integration_test.go`, `./le test deployment vpp scenario ipsec-vpp-tunnel` | Prove live VPP v26.06 SPD order, packet drop on pre-populated bound SPD, and replay after VPP restart | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipsec-vpp-tunnel` (plus VPP restart check) | `internal/le/test/deployment/` (`test/interop-ipsec/`) | strongSwan / Linux peer | VPP tunnel comes up with pre-bind catch-all intact, no cleartext leak, and recovers cleanly on VPP restart | |

## Subsystems changed
- `internal/component/ike/dataplane` - pre-bind `PolicyRoleCatchAll` population on explicit bind and `ensureSPD` fallback (C-2 Option A), replay reordering before `bindSPDToInterface` in `reconcileDesiredStateLocked`, and outside-`b.mu` replay refusal callback registration.
- `internal/component/ike/engine` - pre-bind final-entry arguments in `applyPolicyInterface`/`retryPolicyInterface`, replay refusal consumer under `applyMu` via `addressWorker.kick()` -> `followAddress` (C-1 Option A), and VPP 10-second timer activation in `final_entry_retry.go` / `unmatched.go` / `spd_policy.go`.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Uses existing `vpn ipsec` configuration schema |
| YANG validation constraints | N-A | No YANG changes |
| YANG custom validators | N-A | No YANG changes |
| CLI commands/flags | No | `show vpn ipsec` and `ze doctor` output schemas unchanged |
| CLI grammar (keyword before value) | N-A | No new CLI syntax |
| Editor autocomplete | N-A | No new config or CLI leaves |
| Functional test for new RPC/API | Yes | `test/ipsec/ipsec-vpp-final-entry-before-bind.ci` plus live VPP `vpp_real_cleartext_integration_test.go` |
| Pipe completeness | N-A | No new command output |
| Env var registration | N-A | No new `ze.*` env var |
| Doctor check for runtime dependencies | Yes | Reuses `ipsec-spd-install` and registered `codeDoctorIPsecSPDCatchAllMissing` (`doctor-ipsec-spd-catch-all-missing`) for failed VPP replay |
| Doctor code per problem class | Yes | Replay failure of final entries raises `doctor-ipsec-spd-catch-all-missing` with 10-second retry wording |
| Prometheus counters/metrics | No | Existing IPsec gauges unchanged |
| BGP family surface (new SAFI / capability / attribute) | N-A | IPsec subsystem only |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | Verify `features/ikev2-engine.md` and `standards/rfc/short/rfc4301.md` gap closure notes |
| 2 | Config syntax changed? | No | Zero YANG schema changes |
| 3 | CLI command added/changed? | No | Zero CLI changes |
| 4 | API/RPC added/changed? | No | No RPC changes |
| 5 | Plugin added/changed? | No | `ike` and `vpp` registration metadata unchanged |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` ("When the entry is not there": update VPP 10-second retry behavior) |
| 7 | Wire format changed? | No | No IKEv2 or GoVPP wire changes |
| 8 | Plugin SDK/protocol changed? | No | Internal `ike/dataplane` and `ike/engine` only |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4301.md` (`RFC4301-5-1`, `RFC4301-5.2-1`, `RFC4301-5.2-9` closing windows 2 and 3) |
| 10 | Test infrastructure changed? | No | Uses existing VPP test harnesses |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Verified `docs/comparison.md` and `website/compare/` carry no per-bind VPP timer row |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` ("SPD dispositions", "VPP recovery on `vpp/reconnected` and `vpp/adopted`") and `docs/architecture/ike/ipsec-7-ikev2-engine.md` ("The timer for a refused final SPD entry") |
| 13 | Route metadata keys added/changed? | No | Not route metadata |
| 14 | Prometheus counters added/changed? | No | None added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | `./le repo update` run if test tags update |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked via `./le spec citation anchors`: updates `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/guide/ipsec.md`; other anchored pages checked and unaffected |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/ipsec.md` retry prose aligned |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | Scope/gap summary and VPP catch-all proof description | Docs & RFC sync phase |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md` | "On the VPP backend Ze does not try again on a timer" becomes false | Docs & RFC sync phase |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -l "does not try again on a timer" website/` | No page names the VPP timer exclusion | N-A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -l "RequiresPolicyInterface\|catch-all" docs/comparison.md website/compare/` | Not listed in comparison tables | N-A |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md` (when wiki checkout is synced) | Mirrors `docs/guide/ipsec.md` | wiki sync |

## Design presentation

### What changes

Every VPP bind path (`SetPolicyInterface`, interface move, `retryPolicyInterface`, lazy `ensureSPD` fallback, and `vpp/reconnected` / `vpp/adopted` restart replay) populates `PolicyRoleCatchAll` IN and OUT IPv4/IPv6 final entries into VPP's SPD BEFORE sending `IpsecInterfaceAddDelSpd`. When a start or `vpp/reconnected` replay final entry fails, Ze still binds the SPD so peers recover (C-1 Option A), notifies the IKE engine outside `b.mu` via a registered sink and `addressWorker.kick()` to raise `doctor-ipsec-spd-catch-all-missing`, and runs the 10-second retry timer on VPP just like XFRM.

### Before and after

1. **Before:** `SetPolicyInterface`, `ensureSPD`, and `reconcileDesiredStateLocked` bound the WAN interface while VPP's SPD held only IKE bypasses, leaving an inbound cleartext leak window; `reconcileDesiredStateLocked` failed silently with Warn-only logs; and `finalEntryRetryDue` never retried on VPP.
2. **After:** Final entries enter the unbound SPD before `IpsecInterfaceAddDelSpd` on every bind and replay path; replay failures raise `doctor-ipsec-spd-catch-all-missing` safely under `applyMu`; and VPP retries refused final and operator entries every 10 seconds until installed.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Reorder calls only inside `engine/apply.go` without changing `vpp_policy.go` | `ensureSPD` and `setPolicyInterfaceLocked` still bind before returning, leaving the window intact |
| Leave WAN interface unbound on partial `vpp/reconnected` final-entry failure (Choice 1 Option B) | Breaks all tunnels until recovery; rejected by owner approval of C-1 Option A (consistent with ruling 5c) |
| Refuse lazy `ensureSPD` binding outright without installing `desiredFinals` first (Choice 2 Option B) | Less resilient than C-2 Option A defense-in-depth (install stored `desiredFinals` before bind and fail closed if empty) |
| Invoke `engine` methods directly from `onDataplaneRestored` while holding `b.mu` | Inverts lock order against `applyMu` -> `b.mu` and risks deadlock |

### Documents departed from

All departures below are part of this approved design (`C-1(a)`/`C-2(a)`, Thomas 2026-12-31):

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, section `"SPD dispositions"`: departed from `"It installs explicit IKE UDP 500 and 4500 BYPASS entries before it binds the interface (`ensureIKEBypass`)."` and `"and replays `desiredPolicyIface`, `desiredSAs` in installation order, and `desiredPolicies` in installation order (`reconcileDesiredStateLocked`)."` so `PolicyRoleCatchAll` final entries install before `bindSPDToInterface` on every bind and replay path.
- `docs/architecture/ike/ipsec-7-ikev2-engine.md`, section `"The timer for a refused final SPD entry"`: departed from `"The timer runs on the Linux kernel backend only. A backend that binds its SPD to one interface (`RequiresPolicyInterface`, VPP) never arms it"` so VPP shares the 10-second retry timer cleanly.
- `docs/guide/ipsec.md`, section `"When the entry is not there"`: departed from `"On the VPP backend Ze does not try again on a timer."` to reflect VPP's 10-second retry.

### Choices for Thomas

| # | Question | Options | Decision |
|---|---|---|---|
| C-1 | On a `vpp/reconnected` VPP restart replay, if VPP refuses one of the `PolicyRoleCatchAll` final entries before bind, should replay match start (still bind the SPD so tunnels come up, report `doctor-ipsec-spd-catch-all-missing`, and retry every 10s) or leave the WAN interface unbound? | `(a) (Recommended)` Bind, report, and retry every 10s (matches start ruling 5c); `(b)` Leave the WAN interface unbound until all 4 final entries install | Approved Option A (Thomas, 2026-12-31: "recommendations are fine") |
| C-2 | Should `ensureSPD` (the lazy fallback in `InstallPolicy`) automatically install stored `desiredFinals` before binding if an unbound caller calls `InstallPolicy`, or refuse an `InstallPolicy` that reaches an unbound SPD? | `(a) (Recommended)` Install stored `desiredFinals` (and WAN IKE bypasses) before `bindSPDToInterface` inside `ensureSPD`, failing closed when empty; `(b)` Refuse lazy binding in `ensureSPD` | Approved Option A (Thomas, 2026-12-31: "recommendations are fine") |

## Implementation Steps

1. **Phase: Pre-Bind Interface Contract & Wiring (MANDATORY FIRST)**
   - Extend `dataplane.go` with pre-bind final-entry parameters and `RegisterVPPRecoveryCatchAllSink`; wire `applyPolicyInterface`, `retryPolicyInterface`, and `runEngine` sink -> `kickAddressWorker` (`apply.go`, `register.go`, `dynamic_wan.go`).
   - Verify compilation under default, `!ze_vpp`, and `!ze_ike` build tags.
2. **Phase: VPP Pre-Bind & Restart Replay Order (`vpp_policy.go`, `vpp_restored.go`)**
   - Install `PolicyRoleCatchAll` final entries ahead of `bindSPDToInterface` on initial bind, interface move, lazy `ensureSPD` fallback (C-2 Option A), and `reconcileDesiredStateLocked` (`vpp/reconnected` + `vpp/adopted`), binding partial start/replay failures under C-1 Option A and invoking the refusal sink strictly after `b.mu.Unlock()`.
   - Prove `TestVPPFinalEntryPrecedesTheBind` and `TestVPPReplayInstallsTheFinalEntryFirst` under `-race`.
3. **Phase: Enable 10-Second Retry on VPP (`final_entry_retry.go`, `unmatched.go`, `spd_policy.go`)**
   - Depends on `spec-ipsec-refused-commit-restores-the-spd` Option 1C landing in `vpp_policy.go`.
   - Remove `dp.RequiresPolicyInterface()` suppression from `finalEntryRetryDue`, `unmatchedStartRefusal`, and `spdStartRetryClause`, and replace `TestNoTimedRetryOnABoundInterfaceBackend` with `TestVPPFinalEntryRetriedKeepsTheTunnelEntries`.
4. **Phase: Live VPP Verification, Functional Test, and Doc/RFC Sync**
   - Prove `test/ipsec/ipsec-vpp-final-entry-before-bind.ci`, `vpp_real_cleartext_integration_test.go`, and `./le test deployment vpp scenario ipsec-vpp-tunnel` on Rex Claude.
   - Update `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/guide/ipsec.md`, and `standards/rfc/short/rfc4301.md`, and run `./le doc check`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-3 all tested and passing |
| Lock safety | `onDataplaneRestored` releases `b.mu` before invoking the refusal sink; `-race` clean |
| Fail-closed safety | Reload commits abort before `bindSPDToInterface` when any final entry fails; `ensureSPD` refuses empty `desiredFinals` when active |
| Compile-tag isolation | `go test -tags '!ze_vpp'` and `go test -tags '!ze_ike'` compile cleanly |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Pre-bind and replay unit tests (`-race`) | `./le test unit pkg path ./internal/component/ike/dataplane path ./internal/component/ike/engine` |
| Functional `.ci` and Rex Claude VPP deployment proof | `test/ipsec/ipsec-vpp-final-entry-before-bind.ci`, `vpp_real_cleartext_integration_test.go`, `./le test deployment vpp scenario ipsec-vpp-tunnel` |
| Doc & RFC sync | `./le doc check`, `./le rfc check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Zero inbound cleartext window on VPP bind/move | `IpsecSpdEntryAddDelV2(PolicyRoleCatchAll)` always precedes `IpsecInterfaceAddDelSpd` |
| Operator visibility on partial start/restart refusal | `doctor-ipsec-spd-catch-all-missing` stays active whenever any catch-all entry is absent |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Lock-ordering `-race` warning between `b.mu` and `applyMu` | Audit `onDataplaneRestored` unlock boundary before engine sink call |
| VPP rejects pre-bind `IpsecSpdEntryAddDelV2` under a move or restart | Inspect `b.spdID` and `desiredFinals` lifecycle on real VPP v26.06 |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Known Limitations
- Between a VPP process crash/restart and Ze receiving `vpp/reconnected` and running `reconcileDesiredStateLocked`, the freshly started VPP process has no SPD until Ze reaches it (`RFC4301-5.2-1`).

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Sections 5, 5.2 (`RFC4301-5-1`, `RFC4301-5.2-1`, `RFC4301-5.2-9`) | Default `unmatched discard` installs IN/OUT IPv4/IPv6 `PolicyRoleCatchAll` final entries before binding WAN SPD on VPP start, commit, move, and restart replay, retrying every 10 s on start/replay refusal | Explicit `unmatched bypass`; owner ruling 5c bind-and-retry on start/replay refusal | `TestVPPFinalEntryPrecedesTheBind`, `TestVPPReplayInstallsTheFinalEntryFirst` | `TestVPPFinalEntryRetriedKeepsTheTunnelEntries`, `ipsec-vpp-final-entry-before-bind.ci` |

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
- [ ] AC-1..AC-3 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`), not library-only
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
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-ipsec-vpp-final-entry-before-bind.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
