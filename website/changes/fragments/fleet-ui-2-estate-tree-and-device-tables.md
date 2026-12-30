---
spec: fleet-ui-2-estate-tree-and-device-tables
topic: Fleet
feature: fleet-management
pages: docs/features/fleet-management.md, docs/features/cli-commands.md, docs/guide/command-reference.md, docs/guide/fleet-interface.md, docs/guide/fleet-config.md, docs/guide/web-interface.md, website/guides/index.md
compare: none: no comparison page or comparison data file was changed by this spec
checked: docs/features/web-interface.md, website/compare/bgp/api.md, website/compare/bgp/management.md, website/compare/bgp/projects.md, website/compare/nos.md, website/compare/nos/architecture.md, website/compare/nos/management.md, website/compare/nos/observability.md, website/compare/nos/products.md, website/compare/nos/security.md, website/faq/faq.md, website/project/index.md, website/quality/browser-editor.md, website/quality/quality.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/fleet-management/index.md
---

## Before

The fleet web interface (`internal/component/web/fleetui`) ran only against an in-memory sample estate (`ze_fleet_ui_sample`), coupled every page to one monolithic `Source` interface, and had no live hub back end. Operators on a real hub could not browse declared managed devices in configurable label trees, filter or sort paginated device tables from live registry/report/sample data, save per-account filters in persistent storage, stage bulk label edits into the web candidate editor, open staged-group rollouts from Push config, reach Fleet from the web mode switch, sign out of a browser cookie session (`POST /logout`), or rely on a hub with zero declared devices withholding fleet pages (`404`). Hub device inventory and health commands (`show fleet device inventory`, `show fleet device health`) also refused without `| limit name <name>`.

## After

`fleetui` now splits its data source into 18 independently registered parts in `Parts` (`EstatePart`, `ViewsPart`, `LabelEditPart`, `InventoryHealthPart`, `LatestSamplePart`, plus 13 slots for device-view, history, activity, config/rollout/audit/admin, and live-event parts), each answering facts tagged with source provenance (`Fact[T]` / `Shown[T]`) under the authenticated request `Viewer` so absent, failing, or unauthorized parts render explicit state heroes or dashes instead of zero or empty results, verified across every registered page and fragment by `TestEveryAbsentPartRendersNotAvailable` and `TestAbsentPartWalkJudgesTheWholePlace`.

In opt-in `ze_fleet_ui` builds (`zem` and `zem-demo`), a hub declaring at least one managed client mounts `/fleet/` backed by `internal/component/web/fleetui/estate` implementing `EstatePart`, `InventoryHealthPart`, `LatestSamplePart`, `ViewsPart`, and `LabelEditPart` over the hub dispatcher and state store (`show fleet devices`, `show fleet device`, `show fleet device inventory`, `show fleet device health`, `show fleet sample latest`, `bus hub tree-view` declarations in `fleetui/yang/ze-fleet-ui-conf.yang`, per-account saved filters under `meta/fleet/saved-filters/{account}` via `KeyFleetSavedFilters`, bulk `bus hub server <server> client <device> label <key>` edits staged in `EditorManager`, and single-staged-group Push config targeting). Hubs declaring zero managed devices (or started with `--web-only`) answer `404` on `/fleet/` and omit the **Fleet** mode switch. All web shells expose **Fleet** in the mode switch when available and cookie **Sign out** (`POST /logout`), documented in `docs/guide/fleet-interface.md` and `docs/guide/web-interface.md`, with 2,000-device P95 latency measured under 60 ms (`TestFleetPagesP95At2000Devices`) and browser coverage in `./le test functional fleet-web` (`TestRunFleetWeb`) and `test/web/fleet-*.wb`.

## Corrects

`show fleet device inventory` and `show fleet device health` now list all readable managed devices when unnarrowed (with `| limit name <name>` optional), matching `show fleet devices` and documented in `docs/features/fleet-management.md`, `docs/guide/fleet-interface.md`, `docs/guide/status.md`, and `docs/guide/fleet-config.md`.

## Exposure

Every `/fleet/` route binds the authenticated `Viewer` before checking declared-device availability and refuses requests lacking an account (`withViewer` / `ViewerOf`); `EstatePart`, `ViewsPart`, `InventoryHealthPart`, `LatestSamplePart`, and `LabelEditPart` dispatch and authorize as that account (`CallerIdentity`), `POST /logout` requires mutation wrap (`WrapMutation`) and clears only the session cookie, and staged label/push controls check edit and `request fleet rollout prepare` permissions.

## Upstream

none

## Asked by

none
