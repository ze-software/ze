# Crash Capture

## Meta

| Field | Value |
|-------|-------|
| Name | Crash Capture |
| Kind | daemon |
| Subsystem | daemon |
| Scope | complete |
| Level | experimental |
| Components | internal/core/crashlog, internal/plugins/crashes, internal/appliance/kernelargs.go |
| Real-path tests | test/ui/cli-crashes-offline-show.ci, test/ui/cli-crashes-readiness.ci, test/ui/cli-crashes-kernel-kind.ci, test/plugin/support-crashes-kernel.ci |
| Docs | docs/guide/operations.md, docs/guide/appliance.md |
| Doc review | 2026-11-28: `armCrashOutput` installs the Go runtime file and `harvestPendingCrashes` recovers it at startup. `HandlePanic` separately writes a report with ring context and optional syslog summary. Appliance boot harvest uses the pstore reservation. |
| Defect review | 2026-10-07: plan/release/fixes/spec-crash-capture.md in progress (QEMU kernel-panic and warm-reboot labs unwritten); journal 2026-09-13 crashdump test row unfixed |
| Extra criteria | supported: a kernel panic in a QEMU guest is harvested into show crashes after warm reboot = test/appliance/crash-kernel-panic-harvest.ci |

## Description

When a panic escapes recovery, Go writes its fatal output to stderr and a pending file in the crash directory. Ze harvests that file on its next start. Ze's own panic handler writes a report with up to 64 recent log entries, version, build date and uptime, and sends a summary to a configured syslog destination. Crash dir autodetected (`/perm/ze/crash/` on gokrazy, fallback chain for other platforms). CLI: `show crashes`, `show crashes \| latest`. Env vars: `ze.crash.dir`, `ze.crash.keep`. **Kernel panics are captured too**: `system crash-dump enabled true` plus an appliance built with `image.crash-dump` reserves a named memory region the kernel writes its own panic message and backtrace into, which a warm reboot does not clear. Ze harvests the record on the next boot as a `kernel`-kind report in the same directory, under the same retention count, listed by the same `show crashes`. No Ze code runs at the moment of the fault. `show crashes` reports `configured` and `armed` separately, because a reservation is a boot argument: three `ze doctor` checks report the reservation, the record store and the crash directory. A full memory image is a separate opt-in and is amd64-only. Prometheus: `ze_crashes_artifacts` and `ze_crashes_kernel_capture_armed`, so a fleet can alert on capture being silently unarmed. <!-- source: internal/core/crashlog/kernel.go -- HarvestKernelCrashes, CrashReadiness --> <!-- source: internal/plugins/crashes/readiness.go -- bindMetrics, the two gauges --> <!-- source: internal/appliance/kernelargs.go -- crashDumpKernelArgs --> <!-- source: internal/core/crashlog/ -- Init, HandlePanic, redirectStderr, stderrReader --> <!-- source: internal/plugins/crashes/crashes.go -- ShowAnswer, listAnswer --> <!-- source: internal/plugins/crashes/doctor.go -- checkCrashCaptureArmed, checkCrashCapturePstore, checkCrashDirectory -->
