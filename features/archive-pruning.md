# Archive Pruning

## Meta

| Field | Value |
|-------|-------|
| Name | Archive Pruning |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | internal/component/config/archive |
| Real-path tests | test/ui/config-archive-prune.ci |
| Docs | docs/guide/config-archive.md |
| Doc review | 2026-11-28: `pruneAfterWrite` runs after a successful archive write. `PruneFileArchives` limits file destinations to names accepted by `ArchiveMatcher`, oldest first. The guide and the `commit-revisions` YANG range agree. |
| Defect review | 2026-12-03: No open archive defects. `spec-config-archive-location-credentials` landed (`9177f87969`, `0c41a281ea`): credentials moved to `username` and `ze:sensitive` `password` leaves, `ValidateArchiveLocation` refuses URL userinfo and non-loopback `http://` (`secret-echoed-to-the-client`, `guard-added-to-one-half-of-a-pair`, 2026-11-08), and `Scheduler.fireAll`/`fireByTrigger` record `ChangeTracker.Record` only after `archiveToLocation` succeeds (`record-written-before-the-operation-succeeds`, 2026-11-10). |
| Extra criteria | supported: a functional test asserting the retained file count = test/ui/config-archive-prune.ci; supported: a user page documenting commit-revisions = docs/guide/config-archive.md |

## Description

`commit-revisions` (0 to 1000, default 0) caps the config archive files kept at each `file://` archive location, pruning the oldest after each archive write; 0 keeps every file, and an HTTP archive is never pruned. Only files whose whole name matches the archive block's filename format are counted or removed. <!-- source: internal/component/config/system/yang/ze-system-conf.yang -- leaf commit-revisions --> <!-- source: internal/component/config/archive/archive.go -- ArchiveMatcher -->
