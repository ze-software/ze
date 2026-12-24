---
kind: note
level:
stage:
---
**Live-state doctor checks belong to the plugin's `runtime` phase** — declared in `DoctorChecks` on `sdk.Registration` and answered by `OnDoctorCheck` (works internal and forked alike). `registry.DoctorCheckDef` runs in the caller's process, so keep it config-phase only (`docs/architecture/doctor-and-health-checks.md`).
