# A definite non-delivery is kept as an unknown outcome

A sender records the outcome of each write it hands to a lower layer, and
treats any outcome it cannot classify as unknown: the write may or may not
have reached the peer, so later work waits until someone resolves it. The
lower layer answers with a refusal that is in fact definite (the write was
never sent, because its target no longer exists), but the classifier does not
recognise that refusal, so it is stored as unknown. Nothing resolves an
unknown entry whose target is gone, and every later operation that asks
whether all output settled fails for good.

The tell is a failure that names a session or target that has already ended,
and that repeats on every retry until the process restarts.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-12-29 | spec-bgp-graceful-restart-rfc-defects | Withdrawals of a purge in `bgp-rib` (`joinPhysicalSentAttempt`, `rib_source_sent_output.go`) | `TestEndOfRIBDuringDeparture` was red: a purge withdraws a stale route also from a neighbor whose session has ended. The refusal was kept as unknown, so `release-routes` failed, `ze doctor` showed a false `doctor-bgp-gr-rib-command-failed`, and the source lease stayed until `bgp-rib` restarted | fixed: the typed cause of an ended session settles the withdrawal; `session-retired` cases of `TestGRSourceAuxiliaryOutputOwnsOriginalLease` |
| 2026-11-20 | pipe-chain-honored-on-every-command-surface | bgp-rs `plugins/rs/source_lifetime.go` | rs-control-community-strip.ci red at debda0c3dc: a withdrawal toward a gone receiver is refused as a retired session, bgp-rs keeps it in rs.unknownOutputs forever, so every settlement and quiesce fails "output completion unknown" | fixed: 2b3833fa5f types the refusal (`rpc.ErrTargetSessionRetired`), drops ended-target unknown outputs; Linux: role-incoming-open-isolation(-forked) 3/40 red at c4b6ef2926, 80/80 at 2b3833fa5f; the three community-strip tests 120/120 at f7ab8656fe |
| 2026-12-30 | - (CI handover of 2026-12-20) | `endedByWriter`, `selectedDestination` (`bgp/reactor/reactor_api_selected.go`) | Between `Session.seal` and the close of its connection, a selected route is refused with `errAdjOutSession`, so the caller reads a refusal. Read, not run | open: wait for the close, bounded by the call, then answer `ErrSelectedSessionEnded`. Not at the seal: `sessionEnded` in bgp-rib frees the sources of routes the peer still holds. The signal belongs in the teardown of `peer.go`, which the graceful restart work holds |
