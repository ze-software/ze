# Config Schema Stamp

## Meta

| Field | Value |
|-------|-------|
| Name | Config Schema Stamp |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | internal/component/config/stamp.go |
| Real-path tests | test/ui/config-schema-stamp-recovers.ci |
| Docs | docs/architecture/config/syntax.md |
| Doc review | 2026-12-31: `RecoverConfig` still walks the rollback versions newest first, skips those of a newer release, keeps the failing config in history and publishes the first that loads, stamped again. Earlier, 2026-11-29: The level is experimental. The 2026-11-28 review stands: `RecoverConfig` checks release ordering, preserves the failing bytes with `WriteVersion` and passes the first usable rollback to the publication callback. The syntax page describes candidate promotion. |
| Defect review | 2026-10-07: no open spec or journal row found naming the schema stamp |
| Extra criteria | supported: a functional test loading a config stamped by a newer release = test/ui/config-schema-stamp-recovers.ci |

## Description

Config files carry a schema version stamp. When a config written by a newer release fails to load at startup, recovery keeps it in history, walks the rollback versions newest first, skips those a newer release wrote, loads the first that parses, and re-stamps it with this release. No field is pruned. Downgrade recovery runs before the earlier-configuration start path (`features/config-rescue.md`), which takes over when a `ze:validate` refusal or another text refusal stops startup. <!-- source: internal/component/config/stamp.go -- RecoverConfig -->
