---
spec: single-owner-reload-reconcile-1-tx-conformance
topic: Config
feature: configuration-reload
pages: docs/guide/config-reload.md, docs/guide/health-checks.md
compare: none: pre-start reload verification and conformance testing do not change router feature comparisons
checked: website/compare/nos/architecture.md, website/compare/nos/products.md, website/faq/faq.md
---

## Before

- Adding a previously unconfigured subsystem root on `SIGHUP` or daemon reload (for example, `traffic control` with a `tbf` qdisc that declares a `class`) auto-loaded and started the plugin before running its in-process verifier, accepting or applying invalid config that `ze config validate` already refused.
- Live reloads changing `fib kernel` settings (`flush-on-stop`, `sweep-delay`) did not update or roll back the running FIB state, and removing a network-instance routing table in the `kernel` route observer could leave a stale table follower entry behind during teardown.

## After

- Daemon reloads now run full in-process and candidate verification (`VerifyPluginConfigMapTransition`) before restarting held-down plugins or auto-loading newly added roots, refusing invalid newly added config with the exact `ze config validate` error and raising `doctor-config-reload-refused` while leaving running configuration and plugins untouched (`ze start` keeps its rescue/exclusion behavior).
- `fib kernel` now applies and rolls back `flush-on-stop` and `sweep-delay` live via transaction journals, `kernel` table-follower teardown removes stale entries for removed tables, and all 77 compiled-in non-VPP config-owning plugins pass automated apply, change, rollback, and restart parity conformance checks (`ReloadConformance`).

<!-- source: internal/component/plugin/server/reload.go -- Server.reloadConfig -->
<!-- source: internal/component/plugin/registry/reload_conformance.go -- RegisterReloadConformance, ReloadConformanceFixture -->
<!-- source: internal/component/plugin/all/reload_conformance_test.go -- TestEveryParticipantRoundTripsApplyRollbackRestart -->
<!-- source: internal/plugins/fib/kernel/register.go -- runFIBKernelPluginObserved -->
<!-- source: internal/plugins/kernel/kernel.go -- routeObserver.applyConfiguredTables -->

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
