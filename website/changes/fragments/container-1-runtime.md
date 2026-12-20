---
spec: container-1-runtime
topic: Appliance
feature: containers
---

## Before
Ze had no container runtime plugin, so operators could not run OCI container images on the router or appliance under Ze supervision. There was no cgroup v2 resource limiting, syscall filtering, device allowlisting, restart supervision, leftover cleanup sweep, or host readiness checks for containers.

## After
Ze now ships the `container` runtime plugin behind the default-on `ze_container` build gate, using the vendored `runc` libcontainer library behind six focused patches with cgo disabled. Operators can configure containers under `container instance NAME` with resource limits (`memory`, `shared-memory`, `cpu`, `process-limit`), execution and privilege controls (`entrypoint`, `argument`, `environment`, `hostname`, `capability`, `capability-drop`, `host-namespace`, `user`, `group`, `sysctl`, `device`, `tmpfs`, `volume`), restart policies (`never`, `on-failure`, `always` with exponential backoff and a 5-failure cap), log modes (`buffer`, `system`, `none`), and `request container restart name NAME`. Containers run in isolated namespaces and cgroup v2 groups with 14 default capabilities, a pure-Go eBPF device allowlist, a default seccomp filter, root-scoped image user lookup, persistent state across daemon restarts, config-reload diffing that leaves unchanged containers running, drain-time shutdown, and crash-leftover sweeping. Host and runtime doctor checks (`container-privilege`, `container-cgroup`, `container-seal`, `container-out-of-memory`, `container-process-limit`, `container-stop-killed`, `container-cleanup-incomplete`, `container-failed`, `container-stopped`) and the `ze_container_instance_oom_kills_total` metric report health and limits, and non-root execution refuses enabled containers while naming the judged user.

## Corrects
none

## Exposure
none

## Upstream
none

## Asked by
none
