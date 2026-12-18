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
| Doc review | 2026-11-28: The peer YANG restricts teardown, pause, resume and deletion to one matching peer. Peer and RIB handlers register the listed command families; the API guide now distinguishes one-peer selectors. |
| Defect review | 2026-10-07: open: the two Scope gaps specs |

## Description

Peer management, route updates, RIB operations, event subscription
