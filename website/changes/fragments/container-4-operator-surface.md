---
spec: spec-container-4-operator-surface
topic: CLI
feature: containers
---

## Before

Ze had the container runtime, image store, and networking packages, but no
unified operator surface to inspect detailed container state, read or stream
stdout/stderr logs, complete container names, alert on missing images or
restart loops, or export container state metrics to Prometheus.

## After

`show container list` now reports `restart-count` and `last-exit-status`,
supports `| limit name <name>` (or positional `<name>`), and adds `| extensive`
for full detail (PID, previous digest, limits, storage used, capabilities,
environment variable names only, attachments, ports, and volumes).
`show container log` reads sanitized rows from the bounded in-memory buffer,
and `monitor container log` streams new rows live over SSH/CLI with a one-shot
sample on REST, gRPC, MCP, and web.

Three spanning runtime doctor checks join `show doctor`:
`container-image-absent` (`doctor-container-image-absent`, order `806`),
`container-restarting` (`doctor-container-restarting`, order `807`), and
`container-store-orphan` (`doctor-container-store-orphan`, order `808`). Four
Prometheus state metrics join `ze_container_instance_oom_kills_total`:
`ze_container_instances`, `ze_container_instance_running`,
`ze_container_instance_restarts_total`, and
`ze_container_instance_last_exit_status`.

## Corrects

none

## Exposure

Container log output (`show container log` and `monitor container log`)
captures whatever a workload writes to stdout and stderr, including secrets if
the workload prints them. Detail output lists environment variable names only.

## Upstream

none

## Asked by

none
