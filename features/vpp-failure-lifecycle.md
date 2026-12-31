# VPP Failure Lifecycle

## Meta

| Field | Value |
|-------|-------|
| Name | VPP Failure Lifecycle |
| Kind | daemon |
| Subsystem | vpp |
| Scope | complete |
| Level | stub-backed |
| Components | internal/component/vpp, internal/core/systemdunit, internal/core/vpp/events |
| Real-path tests | test/vpp/vpp-start-method-refused.ci, test/vpp/vpp-telemetry-groups.ci, test/vpp/vpp-late-probe.ci, test/vpp/vpp-loss-adopt.ci, test/vpp/vpp-loss-restart.ci, test/vpp/vpp-loss-exit.ci, test/vpp/vpp-loss-withdraw.ci, test/vpp/vpp-crash-loop.ci, test/vpp/vpp-loss-return.ci, test/vpp/vpp-not-ours.ci, test/vpp/vpp-port-after-api.ci, test/vpp/vpp-loss-doctor.ci, test/vpp/vpp-shutdown.ci, test/plugin/vpp-event-subscription.ci |
| Docs | docs/guide/vpp.md, docs/research/vpp-deployment-reference.md |
| Doc review | 2026-12-31: verified VPP start-method detection (`exec` vs `systemd`), `vpp.recovery.*` limits, `vpp/*` events, `/run/ze-vpp/start-record` identity + polkit checks, and `doctor-vpp-*` diagnostics across `docs/guide/vpp.md` and `docs/research/vpp-deployment-reference.md` against `internal/component/vpp` and `internal/core/systemdunit`. |
| Stub evidence | test/vpp/vpp-start-method-refused.ci, test/vpp/vpp-telemetry-groups.ci, test/vpp/vpp-late-probe.ci, test/vpp/vpp-loss-adopt.ci, test/vpp/vpp-loss-restart.ci, test/vpp/vpp-loss-exit.ci, test/vpp/vpp-loss-withdraw.ci, test/vpp/vpp-crash-loop.ci, test/vpp/vpp-loss-return.ci, test/vpp/vpp-not-ours.ci, test/vpp/vpp-port-after-api.ci, test/vpp/vpp-loss-doctor.ci, test/vpp/vpp-shutdown.ci, test/plugin/vpp-event-subscription.ci |
| Extra criteria | supported: 16 real-VPP deployment and FRR interop proofs verified on Docker and Debian 13 KVM (`2e6108658a`) = internal/le/test/deployment/vpplifecycle/vpplifecycle_test.go |

## Description

Manages the VPP dataplane process lifecycle across `exec` child supervision and unprivileged `systemd` (`ze-vpp@<release>.service`) hosts: automatically detects host start method (`show vpp` `start-method`), retires `vpp.external`, verifies `/run/ze-vpp/start-record` `pidfd_inode` and bundle manifest SHA-256 digests (`D-5`) without reading `/proc/<pid>/exe`, performs strict stop-before-start upgrade restarts across release units, probes `polkit` unit control cleanly even when `/etc/polkit-1/rules.d` is restricted to `root:polkitd`, monitors VPP liveness over `vpp.recovery.{alive-time,verify-time,deadline,long-read-time}` with bounded declared long reads, recovers either by same-process adoption (`vpp/adopted`) or pidfd termination and replacement (`vpp/reconnected`), withdraws VPP routes and sessions past deadline (`vpp/withdrawn` / `vpp/recovered`) until VPP returns, triggers BFD `[RFC5880-6.8.15-1]` forwarding-plane resets on replacement restarts, and exposes `doctor-vpp-recovery`, `doctor-vpp-start-method`, `doctor-vpp-port-absent`, `doctor-vpp-outside-unit`, and `doctor-vpp-not-ours` beside `ze_vpp_*` Prometheus lifecycle counters. <!-- source: internal/component/vpp/startup_lifecycle.go -- vppLifecycle, newVPPLifecycle --> <!-- source: internal/component/vpp/unit_doctor.go -- vppUsesSystemdUnit, checkVPPUnitSetup, probePolkitUnitControl --> <!-- source: internal/component/vpp/unit_restart.go -- decideUnitRestartAction, checkVPPUnitSignalPermissionForCommit --> <!-- source: internal/component/vpp/register.go -- runConfiguredVPPWithRepair, liveVPPConfigVerifyHandler --> <!-- source: internal/component/vpp/doctor_recovery.go -- vppRecoveryDoctorCheck, vppStartMethodDoctorCheck, vppPortAbsentDoctorCheck --> <!-- source: internal/component/vpp/lifecycle_metrics.go -- vppLifecycleMetrics --> <!-- source: internal/core/systemdunit/unit.go -- Show, Start, Stop, ResetFailed -->
