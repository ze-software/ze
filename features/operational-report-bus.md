# Operational Report Bus

## Meta

| Field | Value |
|-------|-------|
| Name | Operational Report Bus |
| Kind | daemon |
| Subsystem | daemon |
| Scope | partial |
| Scope gaps | functional coverage of most named sources, empty-bus shutdown observation (plan/release/validation/spec-finish-report-bus.md) |
| Level | experimental |
| Components | internal/core/report |
| Real-path tests | test/plugin/warnings-show.ci, test/plugin/warnings-filter-show.ci, test/plugin/errors-sent-show.ci, test/plugin/errors-received-show.ci, test/plugin/errors-config-abort-show.ci |
| Docs | docs/guide/operational-reports.md |
| Doc review | 2026-12-31: the filter is the pipe `\| limit source <name>`, which the description now says, and the guide lists the codes with their current names. Earlier, 2026-11-28: `RaiseWarning` and `RaiseError` keep different issue lifecycles. `handleShowWarnings` and `handleShowErrors` expose the active warning and recent error views and their source selectors. |
| Defect review | 2026-10-07: open: plan/release/validation/spec-finish-report-bus.md (empty-bus shutdown hang not reproduced, coverage unfinished) |

## Description

Cross-subsystem `ze show warnings` and `ze show errors` commands with `\| limit source <name>` filtering: single place to surface prefix-threshold crossings, stale route data, BGP NOTIFICATIONs sent/received, unexpected session drops, session-stuck/flap/EOR-timeout, route-count-anomaly (>50% drop), FIB sync failures/orphans/programming-lag, firewall stale-table/drift, plugin crashes, interface error counters. State-based warnings + event-based error ring, login banner reads the same source. <!-- source: internal/core/report/report.go -- Issue, RaiseWarning, RaiseError, Warnings, Errors --> <!-- source: internal/component/cmd/show/show.go -- handleShowWarnings, handleShowErrors --> <!-- source: internal/component/bgp/reactor/session_prefix.go -- raisePrefixThreshold, raisePrefixStale, raiseNotificationError, raiseSessionDropped --> <!-- source: internal/component/bgp/config/loader.go -- collectPrefixWarnings reads from report bus for login banner -->
