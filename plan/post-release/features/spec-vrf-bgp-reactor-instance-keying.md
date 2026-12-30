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
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Fix the three remaining classes of multi-instance VRF BGP peer keying defects recorded in `plan/journal/view-reads-one-instance-of-several.md` (`2026-12-28`, transferred from `spec-vrf-0-umbrella`):

1. **Instance-blind lookups that can answer for another instance's peer (`internal/component/bgp/reactor/`, `internal/component/plugin/dispatch/`):** congestion teardown, `emitCongestionEvent`, `resolveSourceInfo`, `SendRoutes`, `dynamic_peer_idle`, `verifyImportRelaxation`, `pre_policy_adj_out`, and `findSenderPeerRefusal` look up peers or policy by IP address or peer key without passing the owning `network-instance`. On a nearly full pool a congested VRF peer can end a default peer's session at the same address, an ended VRF dynamic member is never removed and keeps its `max-peers` slot, import checks run against the wrong instance, and a plugin granted a VRF peer by name is refused.
2. **Loops visiting only `r.peers` (`internal/component/bgp/reactor/`):** `register_process_replacement.go`, `register_peer_start.go`, `source_policy_reload.go`, `restore_admission.go`, `selected_cleanup.go`, `doctor_recovery_owner.go`, `reactor_dynamic.go`, `dissemination_snapshot.go`, and `reactor_rib_refresh.go` iterate only the default-instance peer map, omitting non-default VRF peers so restarted plugins omit them, dead owners' routes remain stale, and `clear bgp rib out` skips VRF peers with `rib from disable`.
3. **VRF views, commit checks, config graph, and metrics (`internal/component/bgp/config/graph.go` and companion view/metric files):** the implied pipe lists no VRF peers, no bus requirement check runs on a VRF `network { instance }` block at commit, `graph.go` merges same-named peers from two instances into one node, and forward/overflow metrics are keyed by IP address alone without `network_instance`.

A fourth class was found on 2026-12-29: events of IS-IS, OSPF, interfaces, and the reactor's End-of-RIB, congestion and resume state no instance in their payload, so the pin of an endpoint cannot select them (AC-4). The four DDoS attack events (`internal/core/ddosevent`) belong to it too: detected and characterized carry the instance of a local victim but do not implement `events.InstancePayload`, and ongoing and cleared carry none. Change all four together, or an endpoint pinned to `red` learns of an attack and never of its end.

A fifth was found on 2026-12-29 by reading, and no test has run it: with RPKI active, a commit that adds a network instance with a `bgp` block is refused, because `bgp-rpki` applies before `network-instance` publishes the new instance. Start with a reload test that shows it (AC-5).

A sixth was found on 2026-12-30 by reading, and no test has run it: two readers of the best-change event of `bgp-rib` do not read the instance or the table that each batch names (AC-6). `bgp-bmp` runs for the default instance alone, but its Loc-RIB monitoring (`handleBestChange`) sends the routes of every VRF under the header of the default Loc-RIB. Flow export (`applyBatch`) keeps one table by prefix, so the same prefix in two instances has the AS data of the last change, and a withdrawal in one removes it for the other. `plan/release/fixes/spec-bmp-late-attach-and-forked.md` gives a forked `bgp-bmp` the same event as JSON, so the two specs meet in that handler.

A seventh was found on 2026-12-29, and a unit test showed its first half: `import { from <instance> }` passes on a route that its source instance took by route target from a VPN neighbor (`gatherLeakedCandidatesLocked`), without the label and with the next hop resolved in the table of the source (AC-7). The route never arrives, or, when that table has a default route, it is installed without the label. The VPN export passes over such a route already.

## Subsystems changed

- `internal/component/bgp/reactor`
- `internal/component/bgp/config`
- `internal/component/plugin/dispatch`
- `internal/component/bgp/plugins/bmp`
- `internal/component/bgp/plugins/rib`
- `internal/plugins/flowexport`

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors & Why |
|---|---|---|---|
| AC-1 | Overlapping peer address across `default` and named `network { instance red }` exercising congestion teardown, `emitCongestionEvent`, `resolveSourceInfo`, `SendRoutes`, `dynamic_peer_idle`, `verifyImportRelaxation`, `pre_policy_adj_out`, and `findSenderPeerRefusal` | Every lookup resolves strictly within the caller's `(network-instance, peer)` scope without affecting or misattributing the peer in the other instance; VRF dynamic member expiry releases its `max-peers` slot cleanly | None |
| AC-2 | Non-default VRF peers present during plugin process replacement/start, source policy reload, restore admission, selected cleanup, doctor recovery owner checks, dynamic peer lifecycle, dissemination snapshot, and `clear bgp rib out` (`rib from disable`) | All loops in `internal/component/bgp/reactor/` iterate across every network instance (`forEachPeer` / per-instance maps) so VRF peers receive identical lifecycle, cleanup, and refresh operations as default peers | None |
| AC-3 | Multi-instance BGP config with overlapping peer names/addresses under `default` and `red` | Implied pipe views include VRF peers, commit validates bus requirements for VRF `network { instance }` blocks, `internal/component/bgp/config/graph.go` separates peers by `(network-instance, name)`, and forward/overflow metrics carry `network_instance` | None |
| AC-4 | An endpoint pinned to `default` and one pinned to `red`, with IS-IS, OSPF, an interface and a BGP peer in `red` that each emit an event, and an attack on an address of `red` that starts and ends | The payload states its instance (`events.InstancePayload`): the endpoint pinned to `red` receives the event and the one pinned to `default` does not. The gap row in `docs/architecture/api/process-protocol.md` is removed | An endpoint with no pin receives both, because it serves every instance |
| AC-5 | RPKI is active with a cache server, and a reload adds `network { instance red { bgp { ... } } }`; the same commit is then rolled back by a late failure in another run | The commit is accepted and routes of `red` are validated. The rollback ends validation in `red` with no refused command. A command for an instance that no configuration names is still refused | None |
| AC-6 | One prefix is best in `default` and in `red`, with different next hops and origin AS numbers. BMP monitors the Loc-RIB, and flow export has BGP enrichment on. Then `red` withdraws the prefix | A collector never receives a route of `red`, or its withdrawal, as one of the default Loc-RIB. The design decides whether `red` is left out or has its own Loc-RIB peer (RFC 9069). Flow export keeps the AS data of `default` after the withdrawal in `red`, and never gives a flow the AS data of an instance it does not belong to | None |
| AC-7 | `blue` has `import { from red }`, and `red` took a route by route target from a VPN neighbor, with a label. One run has a default route in `red`, one has none | In both runs `blue` either installs the route with its label and with its next hop resolved in the table it belongs to, or does not take it and the guide says so. The design decides which. The route is never installed without its label | None |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `view-reads-one-instance-of-several.md` | 2026-12-28 | BGP reactor lookups that can answer for another instance's peer |
| `view-reads-one-instance-of-several.md` | 2026-12-28 | BGP reactor loops over the default instance's peers alone |
| `view-reads-one-instance-of-several.md` | 2026-12-28 | Views and checks of VRF peers: implied pipe, bus requirements at commit, config graph, forward and overflow metrics |
| `view-reads-one-instance-of-several.md` | 2026-12-29 | Event payloads that state no instance: IS-IS, OSPF, interface, and the reactor's End-of-RIB, congestion and resume |
| `announced-before-it-is-installed.md` | 2026-12-29 | Commit that adds a VRF while RPKI validates |
| `view-reads-one-instance-of-several.md` | 2026-12-30 | BMP Loc-RIB monitoring and flow export mix the best changes of all instances (AC-6) |
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-29 | `import { from <instance> }` of a route its source took by route target (AC-7) |
