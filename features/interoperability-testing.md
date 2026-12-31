# Interoperability Testing

## Meta

| Field | Value |
|-------|-------|
| Name | Interoperability Testing |
| Page | docs/features/interoperability-testing.md |
| Kind | test-infra |
| Subsystem | evidence |
| Scope | complete |
| Level | experimental |
| Components | internal/le/interoplab, test/interop |
| Docs | docs/features/interoperability-testing.md |
| Doc review | 2026-12-31: `countInterop`, the suite catalogs, the peers of the shared suite, the freeRtr image and the benchmark configurations match this page and the feature page. No scheduled workflow names the topology, RSVP-TE or RADIUS subscriber suites, as the feature page says. |
| Defect review | 2026-10-07: plan/post-release/features/spec-rfcgate-2-deferred-unrun-interop-trees.md ready (execution evidence unreviewed); journal 2026-09-04 interop image staleness rows unfixed |
| Extra criteria | supported: a dated record of each interop suite's pass count = test/interop/RESULTS.md |

## Description

{{ze:interop.scenarios_display}} scenarios across the interop suites. The shared BGP suite exercises FRR, BIRD, GoBGP and Teraplane. The RSVP-TE suite also exchanges signaling with freeRtr. OpenBGPD, freeRtr and Rust implementations have performance-benchmark configurations. <!-- source: internal/le/site/facts/sitefacts.go -- countInterop --> <!-- source: internal/le/interoplab/rsvpte/register_images.go -- freeRtr image -->
