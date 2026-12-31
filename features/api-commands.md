# API Commands

## Meta

| Field | Value |
|-------|-------|
| Name | API Commands |
| Page | docs/features/api-commands.md |
| Kind | daemon |
| Subsystem | bgp |
| Scope | complete |
| Level | experimental |
| Components | internal/component/bgp/plugins/cmd |
| Real-path tests | test/plugin/plugin-announce.ci, test/plugin/plugin-refresh.ci, test/plugin/plugin-notification.ci |
| Docs | docs/features/api-commands.md |
| Doc review | 2026-12-31: The RPCs registered under `internal/component/bgp/plugins/cmd`, and the subscribe and refresh YANG modules, cover the peer, update, RIB, cache, commit and subscription commands of the API page. |
| Defect review | 2026-10-07: open: the two Scope gaps specs |

## Description

Peer management, route updates, RIB operations, event subscription
