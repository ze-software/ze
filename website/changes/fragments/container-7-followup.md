---
spec: container-7-followup
topic: Appliance
feature: containers
---

## Before

Container layer application tracked same-layer entries by logical archive path,
so an entry written through a directory symlink could be removed by an opaque
marker on the real directory (or vice versa). No automated check verified that
every container, image-store, and network doctor fix line and example parsed
against Ze's YANG schemas. The container test seed command only read
`test/interop-container/redis.pin`, the test registry fixture only served
`library/redis` from `cache/container-seed/redis`, and nightly QEMU CI fetched
the pinned Redis image cold on every run without caching it.

## After

Layer application tracks same-layer applied children by resolved parent
directory identity (`(dev, ino)`) and child basename so opaque markers keep
same-layer entries written across symlink aliases while still removing
lower-layer entries and hardlinks under other names. A schema-parsing guard
checks container, image-store, and network doctor fix lines and examples against
the YANG config and command schemas. `./le test container-seed fetch [name...]`
discovers all `test/interop-container/*.pin` files in sorted order (or fetches
only named pins) into `cache/container-seed/<name>`, the `container/registry`
test fixture accepts repeatable `seed:<name>` arguments alongside `redis` and
`v2` (deriving each repository from `index.json`'s `io.containerd.image.name`
annotation), and `qemu-nightly.yml` restores and saves `cache/container-seed`
keyed on `hashFiles('test/interop-container/*.pin')` while still verifying
digests locally on cache hits.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
