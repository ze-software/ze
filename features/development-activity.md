# Development Activity

## Meta

| Field | Value |
|-------|-------|
| Name | Development Activity |
| Kind | dev-tool |
| Subsystem | evidence |
| Scope | complete |
| Level | experimental |
| Components | internal/le/site/drawn_activity.go, internal/le/site/activity.go, internal/le/repo/rewrite/activitymeasure.go |
| Real-path tests | internal/le/site/drawn_activity_test.go::TestActivityPagePublishesSizeHistory, internal/le/site/drawn_activity_integration_test.go::TestActivitySizeChartFollowsTheHistoryFile |
| Doc review | 2026-12-27: `activitySlots` computes the sizes from the committed size history and the calendar from the commits. `TestActivitySizeChartFollowsTheHistoryFile` covers both views. |
| Defect review | 2026-10-07: plan/journal/helper-bypassed-by-an-open-coded-copy.md 2026-08-31 row (activitystyle.go near-white surfaces under the dark theme): open, a display defect in this feature, so the level stays experimental |

## Description

The What we have tab shows what each part of the repository holds, over every
recorded day, by part or by type of file. The Commit calendar tab covers up to
a year of commits, lines added and lines removed, for the whole project or one
part, and adds them up over that window.
