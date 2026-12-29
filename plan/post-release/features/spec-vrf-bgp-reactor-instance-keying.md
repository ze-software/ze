# Spec: vrf-bgp-reactor-instance-keying -- Key remaining BGP reactor, dispatch, view, graph, and metrics lookups by network instance

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Post-release multi-instance VRF BGP reactor, dispatch, view, config graph, and metrics instance-keying defects transferred from `spec-vrf-0-umbrella` at umbrella closure (VRF itself is post-release per `ai/META-DECISIONS.md`). |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Fix the three remaining classes of multi-instance VRF BGP peer keying defects recorded in `plan/journal/view-reads-one-instance-of-several.md` (`2026-12-28`, transferred from `spec-vrf-0-umbrella`):

1. **Instance-blind lookups that can answer for another instance's peer (`internal/component/bgp/reactor/`, `internal/component/plugin/dispatch/`):** congestion teardown, `emitCongestionEvent`, `resolveSourceInfo`, `SendRoutes`, `dynamic_peer_idle`, `verifyImportRelaxation`, `pre_policy_adj_out`, and `findSenderPeerRefusal` look up peers or policy by IP address or peer key without passing the owning `network-instance`. On a nearly full pool a congested VRF peer can end a default peer's session at the same address, an ended VRF dynamic member is never removed and keeps its `max-peers` slot, import checks run against the wrong instance, and a plugin granted a VRF peer by name is refused.
2. **Loops visiting only `r.peers` (`internal/component/bgp/reactor/`):** `register_process_replacement.go`, `register_peer_start.go`, `source_policy_reload.go`, `restore_admission.go`, `selected_cleanup.go`, `doctor_recovery_owner.go`, `reactor_dynamic.go`, `dissemination_snapshot.go`, and `reactor_rib_refresh.go` iterate only the default-instance peer map, omitting non-default VRF peers so restarted plugins omit them, dead owners' routes remain stale, and `clear bgp rib out` skips VRF peers with `rib from disable`.
3. **VRF views, commit checks, config graph, and metrics (`internal/component/bgp/config/graph.go` and companion view/metric files):** the implied pipe lists no VRF peers, no bus requirement check runs on a VRF `network { instance }` block at commit, `graph.go` merges same-named peers from two instances into one node, and forward/overflow metrics are keyed by IP address alone without `network_instance`.

A fourth class was found on 2026-12-29: events of IS-IS, OSPF, interfaces, and the reactor's End-of-RIB, congestion and resume state no instance in their payload, so the pin of an endpoint cannot select them (AC-4). The four DDoS attack events (`internal/core/ddosevent`) belong to it too: detected and characterized carry the instance of a local victim but do not implement `events.InstancePayload`, and ongoing and cleared carry none. Change all four together, or an endpoint pinned to `red` learns of an attack and never of its end.

A fifth was found on 2026-12-29 by reading, and no test has run it: with RPKI active, a commit that adds a network instance with a `bgp` block is refused, because `bgp-rpki` applies before `network-instance` publishes the new instance. Start with a reload test that shows it (AC-5).

## Subsystems changed

- `internal/component/bgp/reactor`
- `internal/component/bgp/config`
- `internal/component/plugin/dispatch`

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors & Why |
|---|---|---|---|
| AC-1 | Overlapping peer address across `default` and named `network { instance red }` exercising congestion teardown, `emitCongestionEvent`, `resolveSourceInfo`, `SendRoutes`, `dynamic_peer_idle`, `verifyImportRelaxation`, `pre_policy_adj_out`, and `findSenderPeerRefusal` | Every lookup resolves strictly within the caller's `(network-instance, peer)` scope without affecting or misattributing the peer in the other instance; VRF dynamic member expiry releases its `max-peers` slot cleanly | None |
| AC-2 | Non-default VRF peers present during plugin process replacement/start, source policy reload, restore admission, selected cleanup, doctor recovery owner checks, dynamic peer lifecycle, dissemination snapshot, and `clear bgp rib out` (`rib from disable`) | All loops in `internal/component/bgp/reactor/` iterate across every network instance (`forEachPeer` / per-instance maps) so VRF peers receive identical lifecycle, cleanup, and refresh operations as default peers | None |
| AC-3 | Multi-instance BGP config with overlapping peer names/addresses under `default` and `red` | Implied pipe views include VRF peers, commit validates bus requirements for VRF `network { instance }` blocks, `internal/component/bgp/config/graph.go` separates peers by `(network-instance, name)`, and forward/overflow metrics carry `network_instance` | None |
| AC-4 | An endpoint pinned to `default` and one pinned to `red`, with IS-IS, OSPF, an interface and a BGP peer in `red` that each emit an event, and an attack on an address of `red` that starts and ends | The payload states its instance (`events.InstancePayload`): the endpoint pinned to `red` receives the event and the one pinned to `default` does not. The gap row in `docs/architecture/api/process-protocol.md` is removed | An endpoint with no pin receives both, because it serves every instance |
| AC-5 | RPKI is active with a cache server, and a reload adds `network { instance red { bgp { ... } } }`; the same commit is then rolled back by a late failure in another run | The commit is accepted and routes of `red` are validated. The rollback ends validation in `red` with no refused command. A command for an instance that no configuration names is still refused | None |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `view-reads-one-instance-of-several.md` | 2026-12-28 | BGP reactor lookups that can answer for another instance's peer |
| `view-reads-one-instance-of-several.md` | 2026-12-28 | BGP reactor loops over the default instance's peers alone |
| `view-reads-one-instance-of-several.md` | 2026-12-28 | Views and checks of VRF peers: implied pipe, bus requirements at commit, config graph, forward and overflow metrics |
| `view-reads-one-instance-of-several.md` | 2026-12-29 | Event payloads that state no instance: IS-IS, OSPF, interface, and the reactor's End-of-RIB, congestion and resume |
| `announced-before-it-is-installed.md` | 2026-12-29 | Commit that adds a VRF while RPKI validates |
