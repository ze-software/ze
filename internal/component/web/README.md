# Web Interface (internal/component/web)

Owns Ze's compile-out-able (`ze_web`) HTTPS web server and HTMX UI: TLS certificate management and listener registration, session and Basic Auth middleware with RBAC, YANG-driven graphical configuration editor, per-user working-tree `EditorManager`, SSE live event and confirm-window broker, browser CLI terminal, admin command tree, Workbench pages, ASN/community/rDNS decorators, opt-in fleet manager UI (`ze_fleet_ui`), and the `.wb` browser test runner. Does not own protocol state or command implementations, which it reaches solely through `plugin.CommandDispatcher` and `ConfigProvider`.

## Primary design document (read first)

- `docs/architecture/web-interface.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, single-command-registry, and `.templ` contracts |
| `docs/architecture/web-components.md` | Templ component structure, embedded assets, and HTMX interaction flows |
| `docs/architecture/web-workbench-pages.md` | Workbench section taxonomy, generic list/detail views, and protocol pages |
| `docs/architecture/fleet-interface.md` | Fleet manager UI (`ze_fleet_ui`) page/fragment registries and sample estate |
| `docs/architecture/pki/tls-listeners.md` | Listener TLS material, certificate resolution, and doctor checks |
| `docs/architecture/api/commands.md` | Command dispatcher, argument placement, and streaming command execution |
| `docs/architecture/config/yang-config-design.md` | YANG schema metadata driving generated config forms and validation |
| `docs/architecture/doctor-and-health-checks.md` | TLS material, backup, and CLI-history diagnostic check registration |
| `docs/architecture/testing/runner-architecture.md` | Browser `.wb` test runner architecture and render-observer contracts |
| `docs/architecture/testing/ci-format.md` | `.wb` / `.ci` test file parser and expectation grammar |
| `docs/guide/web-interface.md` | Operator web interface configuration and usage guide |
| `ai/digests/web.md` | Request routing, auth, editor, and workbench code flow digest |
| `ai/patterns/web-endpoint.md` | Step-by-step pattern for adding a web page or HTMX endpoint |

## Packages here

- `.` (`internal/component/web`) -- HTTPS/TLS server, auth/RBAC middleware, YANG config editor and backup workspace, browser CLI, SSE broker, decorators, templ components, workbench views, and doctor checks
- `fleetui` -- Opt-in (`ze_fleet_ui`) fleet manager shell, page/fragment registries, estate tree, tables, alarms, rollouts, and device views
- `fleetui/estate` -- Estate, inventory-health, latest-sample, views and label edit parts of a real hub: reads the declared devices, their reports and their last samples from the `show fleet` commands as the signed-in account and the tree views from the accepted configuration, and stages label edits in that account's candidate; linked by a `ze_fleet_ui` build without the sample
- `fleetui/activity` -- Activity part of a real hub: alarms, their history, tasks and their actions, asked through the fleet commands as the signed-in account
- `fleetui/history` -- History part of a real hub: the chart series of a device or of a set of devices, and the storage usage, asked through `show fleet sample` as the signed-in account
- `fleetui/settings` -- Settings part of a real hub
- `fleetui/yang` -- `ze-fleet-ui-conf.yang` schema registration (`bus hub tree-view`), linked only by a `ze_fleet_ui` build
- `fleetui/sample` -- Deterministic in-memory sample fleet estate data source for UI review and demo builds (`zem-demo`)
- `fleetui/sample/register` -- `ze_fleet_ui_sample`-gated registration wiring the sample estate as the active fleet data source
- `serviceblock` -- Leaf registration of the `environment/web` startup service block for the composition root
- `testing` -- Headless browser `.wb` test parser, runner, render observer, capture, and expectation checker
- `yang` -- Compiled `ze-web-conf.yang` schema registration
