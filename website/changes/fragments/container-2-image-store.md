---
spec: container-2-image-store
topic: Appliance
feature: containers
---

## Before
Ze could run a container from a prepared root directory, but had no built-in image store or registry client. Operators could not fetch OCI container images from a registry, verify digests before unpacking, manage update generations and rollback, clear writable layers, track persistent volumes, configure private registry mirrors or trust anchors, or inspect store health and space usage from Ze.

## After
Ze now ships the container image store and pull-only OCI registry client inside the `container` plugin. Operators can fetch images with `create container image reference` (with short names completed against `docker.io` and `latest`), list images and in-flight or failed fetches with `show container image list`, update and roll back a container's image with `update container image name` and `update container image rollback name` (keeping one previous generation and its writable layer), clear a writable layer with `clear container layer name`, delete unused images with `delete container image digest` or `delete container image all` (refusing images held as a current or previous generation), manage persistent volumes that survive updates and rollbacks with `show container volume list` and `delete container volume name`, and inspect store paths and space with `show container store`.

Under `container registry HOST`, operators must configure an explicit entry with `source-address` (`auto` or a local IP) before fetching from any registry (including `docker.io` for short image names); Ze contacts no registry that the configuration does not name, and containers whose images are already stored still run without a registry entry. Each entry also supports `transport` (`https` by default, or `http`), a `mirror` (with its own required `source-address` and optional path prefix, tried first without registry credentials and skipped at start if its `source-address` is missing), a `trust-anchor` referencing a `pki ca` entry (validated at config commit), and `authentication` credentials whose password is obfuscated in config display output. Under `container store`, `largest-image` caps expanded image size (1 MiB to 64 GiB, default 1 GiB). Every downloaded manifest, image configuration, and layer blob is verified by SHA-256 digest and declared size before parsing or decompression, layers (uncompressed tar, gzip, and zstd) are applied through descriptor-relative in-root operations with whiteout, opaque directory, file capability, and entry/path/size bounds, and images are published atomically by non-replacing rename with a completion mark. Store health and fetch failures are reported through the `container-store` doctor check and eight registered `doctor-container-*` codes (`store-unwritable`, `store-full`, `registry-unreachable`, `registry-auth-refused`, `image-not-found`, `image-digest-mismatch`, `image-refused`, `fetch-no-space`). Writable layers and volumes are currently uncapped (`caps-enforced: false` in `show container store`); enforced ext4 project-quota caps remain pending appliance persistent-partition support.

## Corrects
none

## Exposure
none

## Upstream
none

## Asked by
none
