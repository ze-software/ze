# A wait outlives the process whose output it waits for

The waiter polls for a file or a line that one process writes, and it does not
watch that process. When the process exits without writing it, the wait runs to
its deadline anyway, so the exit is reported late, as a timeout, or not at all.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-11-01 | filter-wire-0-umbrella (walked into) | `waitReady` (`internal/test/runner/runner_exec_util.go`) | A foreground ze that exits at startup (exit 1, refused chain) never writes daemon.ready; waitReady polls for it for 5s times the parallel headroom and never looks at the process, so `filter-wire-name-pattern` and `filter-wire-external-fields-refused` each take 15s for a ze that exited in under 1s | open: end the wait when the foreground process exits (select on its exit beside the file poll), and prove it with a runner .ci whose ze exits at once |
| 2026-11-13 | single-owner-lifecycle-5-session-end-locals | `startChildCmd` (`internal/component/plugin/process/process.go`) | A forked plugin exiting before connect-back held startup for 30 s and logged `TLS connect-back: context canceled` | fixed: `startChildCmd` watches `reaped` via `cancelOnReap` (fired by `monitorCmd` before `p.cancel`) and returns the child's exit status at once; `TestStartExternalFailsWhenChildReaped`, `TestStartExternalWaitsForLiveChild`, `plugin-exits-before-connect-back.ci` |
| 2026-11-14 | eor-treats-route-processes-as-peers, bgp-one-off-defects-1-bgp-engine (AC-23) | replay fence, `Peer.lowerReplayFence` | Only an owner's report or next session lowered the fence; a dead, removed, or unresponsive owner parked live forwards for the session. | fixed: lowers fence on `bus:participant-exit`, delivery-graph reload removal, or bounded 60s timer with `Warn` + `CodeDoctorBGPReplayFenceReleased` (`TestReplayFenceLowersOnOwnerExit`, `TestReplayFenceLowersOnReloadRemoval`, `TestReplayFenceLowersOnTimeout`). |
