# PPPoE VPP Form 1: unknown-outcome session creation cleanup (E-1)

Thomas Mangin, 2026-12-30, answering E-1 in
`plan/post-release/features/spec-pppoe-vpp-dataplane.md`.

## Question put to Thomas

On a Form 1 reconnect to the same live VPP process when an in-flight PPPoE
session creation (PADR) is found in VPP, should Ze:

- **(A)** Keep that MAC blocked until VPP exits/restarts, or
- **(B)** Adopt/clean it up if all session fields match Ze's owned control
  mapping?

## Decision

Thomas selected **B** (he wrote no words of his own, so there is nothing to
quote).

## What was settled

- **Cleanup ownership on full match (Option B).** When an in-flight PADR
  session creation had an unknown outcome and a Form 1 reconnect returns to the
  same live VPP process, Ze adopts cleanup ownership and deletes the orphaned
  VPP session instead of leaving the subscriber MAC blocked until VPP exits.
- **"Adopt" means cleanup and deletion, never resuming a live session.** PADS
  was never sent and no PPP state machine or `AF_PPPOX` socket exists, so Ze
  never promotes the orphaned VPP interface into a live subscriber session; it
  quarantines and removes it so the subscriber's next PADI/PADR succeeds.
- **Required guards before deletion.** `Reconcile` deletes the visible
  unknown-creation session only when all of the following hold on a completed
  `PppoeSessionDump`:
  1. Same pidfd-proven VPP process (`old.lease.SameProcess(current.lease)` is
     `true`).
  2. Ze holds an owned (neither borrowed nor unconfirmed) `controlMapLeaseState`
     for `EncapIfIndex` (`p.access`).
  3. Exactly one `PppoeSessionDetails` row matches `(ClientMac, SessionID)`
     with a valid `SwIfIndex` (neither `0` nor `^uint32(0)`), and all of
     `EncapIfIndex == p.access`, `LocalMac == p.local`,
     `DecapVrfID == p.table`, and zero/unset `ClientIP` match Ze's pending
     creation (matching `PppoeAddDelSession` with `DisableFib: true`).
  4. Quarantine first: set admin down and close both IPv4 and IPv6 receive
     gates on `SwIfIndex`, then delete `(SessionID, ClientMac, DecapVrfID)`.
  5. Release the MAC reservation and clear `doctor-pppoe-vpp-reconcile` only
     after deletion is confirmed.
- **Fail-closed on any discrepancy.** Any field mismatch, duplicate row,
  incomplete dump, non-owned or unconfirmed control mapping, different or
  unprovable process, or failed quarantine/deletion refuses deletion and retains
  the MAC reservation and `doctor-pppoe-vpp-reconcile` warning.
- **Why the earlier shared-API-client concern no longer blocks this.** E-1 was
  opened on 2026-11-23 when `vpp external true` still allowed Ze to share a
  VPP instance with another API client. On 2026-12-24
  (`plan/records/ruling-vpp-control-and-recovery.md`), `vpp external` was
  removed and Ze exclusively owns and runs its own patched VPP on
  `/run/ze-vpp/api.sock`, refusing any non-Ze VPP under `doctor-vpp-not-ours`.
