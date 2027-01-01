---
spec: fleet-ui-9-tasks-notifications-and-alarm-pages
topic: Fleet
feature: fleet-management
pages: docs/features/fleet-management.md, docs/guide/fleet-interface.md, docs/guide/fleet-config.md, docs/guide/command-reference.md, docs/guide/authorization.md, docs/guide/monitoring.md, docs/guide/health-checks.md
compare: none: fleet management UI tasks, notifications, live streams, and alarm views are not covered in docs/comparison.md or website/compare/nos.md
checked: docs/guide/audit.md, website/use-cases/fleet-management/index.md, website/compare/nos.md, website/quality/browser-editor.md, website/use-cases/appliance-lifecycle/index.md
---

## Before

On the Fleet web interface and hub CLI, configuration pushes and divergence decisions created no hub task tracking their targets across connected or offline devices; task action buttons answered prototype toasts; pages did not update live or emit filtered operator notifications; the device page lacked an Alarms tab and hidden-alarm cause filtering (`has:cause`); and long-running streams could not check `login-service`, session revocation, or remote authorization changes cleanly.

## After

The managed hub keeps a bounded, durable task store (`ManagedTaskStore`, `meta/fleet/task/`) with monotonic high-water block reservations (`task-<N>` and `task-x<128-bit>` fallback), a priority FIFO push notice queue (`ManagedNotifyQueue`), commit-writer attribution (`CommitDeviceConfig`), and waiting push/divergence state across hub restarts and device reconnects. Operators can inspect tasks via `show fleet task` (per-device scoped, paginated at 128 rows, with `AnswerVisibility`), cancel or retry via `request fleet task id <id> cancel|retry` (checking per-kind local and remote rights on each device), run read-only registered diagnostics over up to 200 ticked devices via **Run diagnostic** and `request fleet tool id <tool> run <devices>`, and link tasks bidirectionally with `show fleet audit | limit task <id>`. Live SSE streams (`/fleet/events`) filter device/task/hub events per viewer, enforce `bus hub live-streams` (default 64, 16 per account), push the 5th stale region `notifications` backed by an encrypted 256-transition collector (`ManagedChangeCollector`), and stop promptly on sign-out, local/login-service revocation, lost authorization (`StandingRight`, at most once per 5 minutes for remote TACACS+), or the 15-minute ceiling. Estate, group, and device Alarms tabs, the device side panel, tree badges, and dashboard cards reflect `fleet-ui-8` cause hiding, `has:cause` filtering, hub-scope `This hub` alarms, degraded banners at every count, and `ze_web_fleet_streams_open` / `ze_web_fleet_render_failures_total`.

## Corrects

`docs/architecture/fleet-interface.md` (`Live events` Limit row, `The live event stream` Scope/Bounds/Ending rows, `Device tabs` adding `Alarms`), `docs/features/fleet-management.md`, `docs/guide/fleet-interface.md`, `docs/guide/fleet-config.md`, `docs/guide/command-reference.md` (removing stale notes that retrying a relayed command sends nothing yet, and documenting `diagnostic-run` / `request fleet tool`), and `features/live-credential-revocation.md` (noting that fleet event streams end when their login is removed).

## Exposure

Every stream, fragment, notification batch, task command, tool run, and retry evaluates the authenticated caller's effective device scope (`FleetDeviceScope`, `AllowsHubScope`), per-device local or request authorizer rights (`aaa.AuthorizeLocalScope`, `Dispatcher.IsAuthorized`), `read` relay class on answers and typed label lines, constant-length encrypted notification cursors bound to no identity, and bounded target/answer/refusal-audit limits (`200` devices, `1,024` JSON line bytes, `24` refused tool starts/retries per account per hour).

## Upstream

none

## Asked by

none
