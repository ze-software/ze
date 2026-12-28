---
spec: config-restore-filter-inputs
topic: Storage
feature: backup-and-restore
pages: docs/guide/command-reference.md, docs/guide/config-editor.md, docs/guide/configuration.md, docs/guide/firewall.md, docs/guide/fleet-config.md, docs/guide/operations.md
compare: none: The routing and NOS comparison pages do not compare the filter records included in a configuration restore.
checked: docs/guide/web-interface.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/fleet-management/index.md
found-by: review
---

## Before

Restoring a single configuration could succeed while the destination kept its
own IRR prefix lists and firewall DNS answers. With the IRR server or DNS
resolver unreachable, the same configuration could admit different routes or
match different addresses after restore.

## After

Restoring a single configuration now brings along the saved IRR lists and
firewall DNS answers it references. An existing backup works when it contains
the required records. If a record is missing or invalid, Ze refuses the restore
before changing the destination.

On a running router, the firewall switches its rules and address sets together
while affected BGP route evaluations wait. A hub refuses a named-client restore
that needs those records because managed delivery carries configuration text
only. To recover the inputs on the client, run `ze request fleet disable`,
stop Ze, then run `ze data restore <file> config` there.

## Corrects

The September 21, 2026 update described a selected restore in terms of
configuration text and reload acceptance. A successful restore now also
requires the saved records referenced by the restored configuration.
[September 21 weekly update](../posts/2026-09-21.md)

## Exposure

none

## Upstream

none

## Asked by

none
