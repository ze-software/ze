# Owner rulings from handover audit (2026-12-29)

Decisions recorded by Thomas Mangin on 2026-12-29 while resolving open items across `plan/handover/2026-11-28-homepage-countdown-and-rfc-graph.md`, `plan/handover/2026-11-22-review-fixes-remaining.md`, and `plan/handover/39-residuals-of-closed-handovers.md`.

## Decisions

1. **Containers in the first release:** Containers ship in the first release ("container go in first release"). Moved `containers` into `"release"` in `website/data/release-components.json` and updated `features/containers.md` to `Scope | complete` and `Level | experimental`. The remaining after-release strips (`fleet`, `switch-dataplane`, `multicast`) carry the note `"Planned for after the first release"`, leaving `vpp`'s `"Partial kernel parity, unsupported"` unchanged.
2. **Homepage RFC history spec (`plan/release/validation/spec-site-rfc-recorded-data.md`):** Keep on hold until Thomas says to start it.
3. **Refusal-advice commit gate (`internal/le/commit/refusal_advice.go`):** Keep the wording-based gate until its typed replacement in `plan/post-release/engineering/spec-gates-share-one-semantic-population.md` lands.
4. **RFC 9494 4.2 helper-side `Selection_Deferral_Timer` expiry:** Deferred to `plan/post-release/features/spec-gr-advanced.md` Q-1 when that post-release spec is picked up.
5. **Website VPP throughput & over-budget summaries:** Verified `website/performance/index.html` and `website/labs/vpp-dataplane/index.html` state the lab does not benchmark VPP throughput; approved shortened `<=108`-character `home-summary` lines for `website/changes/posts/2026-10-12.md` and `website/changes/posts/2026-10-25.md`.
6. **Nov 9 update report & deployment journeys:** Fixed the 5,188 MUSTs wording in `website/changes/posts/2026-11-09.md` and `website/changes/discord/2026-11-09-weekly.md` to state it counts all reviewed RFC lists (including RFCs Ze does not implement); leave deployment journeys (`01d7ee17ef`) local until the next site publish.
7. **Unified `nlri` / `mp <family>` grammar:** `update hex`, `update b64`, config `update { nlri { <family> add ... } }`, and received-event text should adopt `update text`'s `nlri` / `mp <family>` grammar (to be implemented via its own spec/change).
8. **IPv4 `nlri add` with IPv6 `next-hop self`:** When `next-hop self` resolves to an IPv6 address for an IPv4 `nlri add` route, the BGP reactor encodes it in `MP_REACH_NLRI` (RFC 8950 form) (to be implemented via its own spec/change).
9. **`./le site build` catalog and feature-freshness pass:** Reuse a daemon built once per commit for command catalog and YANG tree publication, and move the feature-freshness pass out of `./le site build` to CI and `./le feature check` (to be implemented via its own spec/change).
