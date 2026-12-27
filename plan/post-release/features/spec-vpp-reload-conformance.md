# Spec: vpp-reload-conformance

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | testing |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (`docs/research/vpp-deployment-reference.md`: VPP is post-release). Covers reload/reconcile transaction conformance for the two `ze_vpp`-gated participants (`vpp` and `fib-vpp`) once real VPP conformance is promoted. |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

## Task

Add single-owner reload/reconcile transaction conformance fixtures for the two
`ze_vpp`-gated participants (`vpp` in `internal/component/vpp` and `fib-vpp` in
`internal/plugins/fib/vpp`), exercising their reload transactions against the
compiled Go VPP binary-API emulator (`le test vpp stub` completed under
`spec-finish-vpp-stub`) and removing the `ze_vpp` participant exemption once
those fixtures exist (moved from
`plan/release/fixes/spec-single-owner-reload-reconcile-1-tx-conformance.md`
AC-5).

## Required Reading

- `plan/release/fixes/spec-single-owner-reload-reconcile-1-tx-conformance.md`
- `internal/plugins/fib/vpp/` (`internal/plugins/fib/README.md`, `docs/architecture/fib/README.md`)
- `internal/component/vpp/` (`internal/component/vpp/README.md`, `docs/research/vpp-deployment-reference.md`)
- `internal/component/plugin/all/` (`internal/component/plugin/README.md`, `docs/architecture/plugin/plugin-system.md`)
