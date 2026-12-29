# A definite refusal is retried as if it could pass

A callee answers "never" in the same form as "not now". The caller cannot tell
them apart, so it tries again forever, and the work queued behind the retry
never runs.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-12-29 | spec-bgp-graceful-restart-rfc-defects | `clear bgp rib out-excluding-owner`, `clear bgp rib out` (`bgp-rib` refresh worker) | A resend of a family the neighbor had not negotiated was retried each second ahead of its routes: no more routes until DOWN, and the command waited 30 s | fixed: outcome 3 drops the refresh; `TestOwnerExcludedResendDropsFamilyNeighborDidNotNegotiate`, `TestLocalRefreshGoesOnPastFamilyNeighborDidNotNegotiate`, `TestSelectedRefreshAnswersFamilyNotNegotiated` |
| 2026-12-29 | spec-bgp-graceful-restart-rfc-defects | `SelectRefresh` (`internal/component/bgp/reactor/selected_refresh.go`), a neighbor in a network instance | The engine's receipt did not name the instance, so the check of the receipt refused each one and `bgp-rib` tried every refresh there again for ever, ahead of the neighbor's routes. Seen in a router: the resend hung. Read only: a neighbor with enhanced refresh is sent the Begin marker each time | fixed: the receipt names the instance; `TestSelectedRefreshReceiptNamesNetworkInstance` |
