# Development Activity

## Meta

| Field | Value |
|-------|-------|
| Name | Development Activity |
| Kind | dev-tool |
| Subsystem | evidence |
| Scope | complete |
| Level | experimental |
| Components | internal/le/site/activity.go, internal/le/site/activitygrowth.go, internal/le/repo/rewrite/activitymeasure.go |
| Real-path tests | internal/le/site/activity_test.go::TestTheActivityPageReadsAsThePublishedPage, internal/le/site/activity_growth_integration_test.go::TestActivitySizeChartFollowsTheHistoryFile |
| Doc review | 2026-11-28: `activityPageBody` renders Repository size from the committed size history and the commit calendar from the activity window. `TestActivitySizeChartFollowsTheHistoryFile` covers both history-driven size charts and the calendar's cumulative counts. |
| Defect review | 2026-10-07: plan/journal/helper-bypassed-by-an-open-coded-copy.md 2026-08-31 row (activitystyle.go near-white surfaces under the dark theme): open, a display defect in this feature, so the level stays experimental |

## Description

The Repository size tab plots the line count of each selected section on every
recorded day and the lines those sections gained or lost. The Commit calendar
tab covers up to a year of commits, lines added and lines deleted. It includes
cumulative commits and net lines over that window, and the Go composition
from the latest recorded size measurement.
