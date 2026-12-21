---
spec: container-8-capped-storage
topic: Storage
feature: containers
pages: docs/guide/containers.md
compare: none: docs/comparison.md and website/compare/nos.md do not track per-container ext4 project-quota storage caps separately from OCI container resource limits
---

## Before
Container writable layers and persistent volumes had no disk-space enforcement. Operators could configure a volume `size` leaf, but neither writable layers nor volumes were bounded on disk, `show container store` always reported `caps-enforced: false`, and usage figures came from recursive directory walks. Hosts whose data directory filesystem lacked ext4 project quotas still accepted and started enabled containers uncapped, and a full layer or volume gave no doctor finding until the entire filesystem filled.

## After
Operators can now bound each container's writable layer with `container instance <name> storage <MiB>` (range `1..1048576` MiB, default `256` MiB) alongside persistent volumes (default `64` MiB). On ext4 filesystems enforcing project quotas, Ze allocates a non-zero project ID for each layer and volume from `meta/container/project-id` (starting at `1000` and skipping IDs that already hold usage or a limit), reads project IDs directly from disk, applies the configured hard block limit on resolve and layer clear, and refuses pre-existing non-empty uncapped folders with an operator error naming the clear or remove command.

`show container store` now reports `caps-enforced: true` when the store filesystem enforces project quotas, and `show container store`, `show container volume list`, and `show container list | extensive` report kernel quota usage for capped folders. The `container-quota` kernel capability (order `791`, `CONFIG_QUOTA`) probes the data directory whenever an enabled container is configured, refusing hosts that cannot enforce project quotas under `doctor-container-kernel-quota-unavailable` (warning under `doctor-container-kernel-quota-unknown` when the state cannot be determined) with `export ZE_DATA_DIR=<ext4-with-prjquota>`. The runtime doctor check `container-storage-usage` (order `812`) warns under `doctor-container-storage-full` when a capped layer or volume reaches its hard limit, naming the instance or volume, usage, limit, and remediation command.

## Corrects
none

## Exposure
none

## Upstream
none

## Asked by
none
