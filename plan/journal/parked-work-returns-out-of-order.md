# Parked work returns out of order

Work that was admitted in order is set aside (parked, held, moved to an
overflow) and comes back in a different order than it went in.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-11-13 | deployment-user-journeys | BGP reactor forward pool, policy replay hold | `TestPolicyFinalReplayPreservesPreAdmittedBatchOrder` failed 1 of 20 under `-race`, no race report: handler order was withdraw 9201 then announce 9202, the wire had the announce first, so the peer loses the route. | fixed: the hold could end while `takeOverflowReleased` read it once per parked item, so 9201 stayed and 9202 left. An item that can wait now stays behind a held one (2026-12-19). 56 of 2000 runs failed before, 0 of 4000 after; `TestHoldThatEndsDuringTheScanKeepsTheOrder` pins it. |
