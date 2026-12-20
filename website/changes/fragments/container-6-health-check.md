---
spec: container-6-health-check
topic: Appliance
feature: containers
---

## Before

Ze tracked only container process lifecycle (`running`, `waiting-image`,
`restarting`, `stopped`, `disabled`, `failed`), so a running container whose
workload stopped serving requests showed no health status in
`show container list`, `ze show doctor`, or Prometheus metrics. Operators had
no way to run periodic in-container health probes without opening shell
sessions.

## After

`container instance <name>` now supports an optional `health-check` presence
container (`command`, `interval` default `30` s, `timeout` default `5` s with
`timeout <= interval`, `retries` default `3`, optional `start-period`). Probes
enter running containers through the existing A1 piped second-process path
(`startPipedProcess`) without consuming operator shell session slots, audit
records, or `ze_container_shell_*` metrics, refusing trace-capable containers
(`CAP_SYS_PTRACE` or `all`). Each probe caps output capture at 4 KiB per stream
(sanitized and truncated to 200 bytes), kills timed-out or canceled probe
process groups with `SIGKILL` to `-pgid`, and bounds pipe draining to `250 ms`
so detached grandchildren cannot stall container stop or daemon drain. Health
checks are report-only and live-reconfigure on reload without restarting the
running container. `show container list` adds optional `health` (`starting`,
`healthy`, `unhealthy`), `| extensive` adds the 11-field `health-check` object,
spanning runtime doctor check `container-unhealthy` (order `811`, code
`doctor-container-unhealthy`, warning, fix
`ze show container list | limit name NAME | extensive`) raises and clears on the
report bus, and Prometheus exports `ze_container_instance_healthy` and
`ze_container_instance_health_checks_total` (deleted on container or
`health-check` removal). Health state stays in memory and resets to `starting`
after a daemon restart.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
