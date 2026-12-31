# A normal state logged at Error

A caller that classifies an RPC failure by its shape (shutting down,
connection lost, everything else) logs the "everything else" arm at Error.
A refusal that only reports a legitimate state of the network, such as no peer
being up to receive a forward, then reaches the operator as an Error with no
fix to apply, and buries the Errors that need one.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-10-22 | - (handover 19) | bgp-rr `updateRouteWithMeta` (`rr/rr.go`) | With every other client down, `update-route failed` logs at ERROR for `no established peers to forward to`: `isConnectionError` does not match `errNoEstablishedPeersToForwardTo` (`reactor_api_forward.go`). Seen in `bgp-rr-rpki-revalidate-relay.ci` stderr | fixed: `isNoEstablishedPeersError` in `rr/rr.go` logs empty-destination failures at Debug with no report-bus raise (`TestReportUpdateFailureNoEstablishedPeersLogsAtDebug`) |
| 2026-10-23 | spec-exabgp-6-api-compatibility (OD-2 part 2) | bgp-adj-rib-in `applyDecision` (`adj_rib_in/rib_validation.go`) | A verdict for a route withdrawn while pending is buffered by `storeEarlyDecision` as if it preceded its UPDATE, and expires a minute later with a WARN its comment calls a bug. The wire is right; only the log is wrong | fixed: 8a20a5d4d8 & 458dad4254 (expired early decision logged at Info; applyDecision drops unversioned decisions without buffering) |
| 2026-11-10 | spec-doctor-coverage-1-audit-and-gate | `l2tp-pool` ipv6-pd parsing (`internal/component/l2tp/plugins/pool/register.go`) | An `ipv6-pd` block with no `delegation-length` logs "ipv6-pd delegation-length not set, defaulting to /56" at Warn, though /56 is the applied default and nothing is wrong, so a correct config shows a warning | open: log the applied default at Info |
| 2026-12-19 | spec-irr-policy-per-session | `bgp-gr` after an operator runs `request bgp rib purge-stale` | The purge can remove the last stale path before the GR timer ends. If the old connection is gone when the timer asks for its release, `bgp-rib` refuses and `bgp-gr` raises `doctor-bgp-gr-rib-command-failed` for an already completed purge | fixed: 43f7bec26a. `purgeStaleCommand` leaves a cycle that `bgp-gr` opened to `bgp-gr`, for one family or all. A real refusal is still reported (`gr-manual-purge-before-end-of-rib.ci`) |
