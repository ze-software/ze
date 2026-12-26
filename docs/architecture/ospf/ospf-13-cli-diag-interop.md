# OSPF CLI, doctor, web and interop surface

The presentation and observability layer over the OSPF engine: `show ospf`
views, `clear ospf` actions, RFC 6987 max-metric config, doctor checks, the web
views and the FRR interop scenarios. Nothing here originates protocol state.

## Decisions

- **The CLI reuses the engine snapshots and adds RPC proxies.** The engine
  already exposed neighbor, interface, database, border-router and SPF
  snapshots. This layer added the `ze-ospf:show-*` and `ze-ospf:clear-*` builtin
  proxies and the command-tree YANG that binds them.
  <!-- source: internal/plugins/ospf/cmd_show.go -- plugindispatch.RegisterRPCs -->
  <!-- source: internal/plugins/ospf/clear.go -- clear -->
  <!-- source: internal/plugins/ospf/yang/cmd_schema_test.go -- TestOSPFCmdSchemaOwnsShowOSPF, addressFamilyDef -->
- **The proxy `PluginCommand` matches the engine command name EXACTLY.** A
  mismatch makes the builtin conflict with, or shadow, the route.
- **One transport-agnostic web view and two thin adapters.** The IS-IS and OSPF
  web surfaces are the same read-only neighbor and database views over
  dispatched snapshots. They differ in command, title, path and element id. The
  generic handlers, the SSE loop and the escaped page shell were extracted, and
  IS-IS was moved onto them.
  <!-- source: internal/component/web/snapshot_views.go -- snapshotHandlers -->
  <!-- source: internal/component/web/sse_snapshot.go -- sseSnapshotStream -->
  <!-- source: internal/component/web/page_snapshot.go -- snapshotPageHTML -->
  <!-- source: internal/component/web/handler_ospf.go -- ospfHandlers -->
- **The doctor check reuses the engine parse path across default and named
  instances.** `checkOSPFConfigSanity` and `checkOSPFGracefulRestartNVS` inspect
  top-level `ospf` and every `network { instance <name> { ospf } }` block with
  the matching router-id source (`systemRouterIDSource` vs
  `instanceRouterIDSource`) and per-VRF GR key scope (`checkGRStateForInstance`),
  emitting `network instance <name> ospf ...` paths and fixes for named
  instances while preserving default-instance paths verbatim. Runtime doctor
  checks (`interfaceAddressDoctorFindings`, `grStateDoctorFindings`) likewise
  walk every active `vrfOSPF`.
  <!-- source: internal/plugins/ospf/doctor.go -- checkOSPFConfigSanity, checkOSPFGracefulRestartNVS, checkGRStateForInstance -->
  <!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime.interfaceAddressDoctorFindings, ospfRuntime.grStateDoctorFindings -->
- **The metric namespace and `network_instance` label are asserted with a
  recording registry.** Every engine-registered metric is `ze_ospf_*` (never
  bare `ospf_*`) and declares the `network_instance` label, proven without a
  live scrape and cross-checked against `docs/plugin-development/metrics.md`.
  <!-- source: internal/plugins/ospf/metrics_test.go -- TestOSPFMetricsNamespaced -->
  <!-- source: internal/plugins/ospf/metrics_doc_test.go -- TestOSPFMetricsDocumentedAndInstanceLabeled -->

## Decision: OSPF routes are the ospf provider of `show rib`

OSPF's computed routes, OSPFv2 and OSPFv3 alike, have no `show ospf` command.
OSPF registers the `ospf` protocol provider of `show rib` from `init()`, keyed by
the name OSPF gave the redistribution protocol registry. It names the hidden
command `show ospf rib`, adds no `| limit` key and one view, `| fast-reroute`,
and supports the family of every engine it runs: `ipv4/unicast` for OSPFv2 and
the family each RFC 5838 address family of OSPFv3 installs into
(`ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast`, `ipv6/multicast`), so no
row carries a family `| limit family` refuses. `show rib ospf` and `show rib |
limit protocol ospf` are forwarded to the hidden command with the stages that
`show rib` and the provider declare, as for IS-IS; the hidden node carries
`ze:hidden`, a builtin proxy forwards it to the plugin, so the answer is the
same when OSPF runs forked, and typed directly the dispatcher refuses it.

The answer is `show rib`'s routes envelope, built as `ribrows.Row` rows from
the route set each engine's last SPF run installed: every OSPFv2 instance
(RFC 6549) and every running OSPFv3 address family, OSPFv2 and OSPFv3 together,
ordered by table, family, then prefix. Bare `show rib ospf` aggregates every
configured network instance (`default` and every named VRF), while
`show network instance <name> rib ospf` answers strictly for `<name>` (refusing
a named instance that has no `ospf` block configured rather than falling back
to default). Each equal-cost next hop of a route is one row:

- `protocol` is `ospf`; `family` is the canonical name of the engine's family.
- `prefix`, `next-hop`, `interface` and `metric` come from the route and its
  next hop.
- `route-type` is the name the `rib import` filter and bare `show rib` give the
  type the installer writes onto the route's Loc-RIB path (`intra-area`,
  `inter-area`, `external-1`, `external-2`, `nssa-1`, `nssa-2`).
- `selected` is true on every row, because SPF keeps one route per prefix and
  merges the next hops of equal-preference candidates into it.
- `ecmp-paths` is the route's next-hop count when it has two or more, and null
  otherwise.
- `distance`, `age` and `hidden-reason` are null; `hidden` is false; `table` is
  `default` for default-instance routes or `<instance>` for named-instance
  routes.

The OSPF fields go under `attributes`: `area`, `origin`, `version` (2 or 3,
which tells an OSPFv2 IPv4 route from an IPv4-over-OSPFv3 one), `instance-id`
(the RFC 6549 or RFC 5838 Instance ID of the engine), `table-id` (the kernel
routing table number `1000..1999`, present on named-instance rows and omitted
on default-instance rows), and `tag` on an external route that carries one.
Under `| fast-reroute` every primary next hop's row also carries `protected`,
and a protected one `backup`, `backup-class` (the RFC 5286 Section 3.6 class)
and, for TI-LFA, `repair-labels`: the backup SPF computed, never a claim that
it is installed. The shared keys and views of `show rib` narrow or replace the
rows through `internal/core/rib/ribrows`, as on bare `show rib`.

<!-- source: internal/plugins/ospf/show_rib_provider.go -- ribProvider, ribProviderFamilies, showRIBProvider, parseRIBProviderQuery, ribRouteSourcesForScope, ribProviderAnswer, appendRIBRows, addRIBBackup -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime.executeCommand -->
<!-- source: internal/plugins/ospf/cmd_show.go -- forwardShowRIBProvider -->
<!-- source: internal/plugins/ospf/register.go -- registerOSPF, commandDecls -->
<!-- source: internal/plugins/ospf/spf/install.go -- RouteEntry.RIBRouteType -->

## Traps

- **A shared YANG command-tree container copies the description of the existing
  one verbatim.** `show > ip` is contributed by several modules, and a differing
  description warns at merge time.
- **`dupl` attributes a two-file clone to the package line.** A function-level
  `//nolint:dupl` does not suppress the parallel-adapter clone. The directive
  goes on the `package web` line.
- **Config JSON in a test needs the nested list key and the explicit key leaf.**
  `areas:{area:{"0.0.0.0":{area-id:"0.0.0.0"}}}` parses. A flat
  `areas:{"0.0.0.0":{}}` parses to zero areas.
- **`max-metric router-lsa on-startup` is parsed and armed nowhere.**
  `max-metric router-lsa on-shutdown` was removed and replaced by top-level
  `ospf drain-on-shutdown`. Origination reads `max-metric router-lsa always`
  and active stop-drain state (`engine.draining`), so the `show ospf`
  `stub-router.active` field is true for both and `drain-on-shutdown-seconds`
  reports the configured drain wait. Only the `on-startup` timed window remains
  an unimplemented engine feature.
  <!-- source: internal/plugins/ospf/show_summary.go -- stubRouterView, processSummary -->
  <!-- source: internal/plugins/ospf/instance.go -- originateSelfLSAs -->
- **SSE frames are split on newlines defensively.** A valid JSON payload holding
  an embedded newline would otherwise split the `data:` frame.
- The daemon CLI test and the FRR interop scenarios need Linux with raw sockets,
  and Docker for interop. The config-sanity doctor test runs anywhere.
