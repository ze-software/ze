# The system door: what every change in Ze must respect

<!-- door-base: pkg cmd internal -->

Read this before the door of the subsystem you work in. Every subsystem door
assumes it. It names the design facts that code written from habit breaks, and
the page that owns each one. Where this page and its source differ, the source
wins and this page is the defect.

## Ze is a platform, and other people's code runs against it

Ze is not a closed program whose every caller sits in this repository. Five
kinds of outside party depend on it, and none of them can be fixed by editing
`internal/`.

| Outside party | What they hold | The contract they rely on |
|---------------|----------------|---------------------------|
| A third-party plugin, in Go or any other language | A process Ze forks from `bus { endpoint <name> { external { run ...; } } }`, or one built on `pkg/plugin/sdk` | The process protocol: YANG RPC over one connection (request lines newline-framed, answer lines width-framed), the five-stage startup, the JSON event format (`docs/architecture/api/process-protocol.md`, `docs/plugin-development/`) |
| An ExaBGP script an operator migrated | A script written against ExaBGP's process API, run as a bus endpoint through `ze exabgp plugin` | The ExaBGP wrapper and the text command grammar (`docs/architecture/exabgp-bridge.md`, `docs/architecture/api/commands.md`) |
| An API client: REST, gRPC, gNMI, MCP, birdwatcher | A program speaking to a listener | The command registry and its declared answer shapes, the YANG schema, the JSON format (`docs/architecture/api/`) |
| An operator | A config file and their muscle memory at the CLI | The YANG schema, the command grammar, the error text (`ai/rules/config.md`, `ai/rules/cli.md`, `ai/rules/user-facing-errors.md`) |
| A protocol peer | Another router | The RFC, then ExaBGP API compatibility, then ExaBGP's behavior, in that order (`ai/rules/rfc-compliance.md`) |

**`pkg/` is the public API.** `pkg/plugin/sdk`, `pkg/plugin/rpc`, `pkg/ze`,
`pkg/zefs`, `pkg/fleet` and `pkg/updatesig` are imported by code outside this repository. The
engine interfaces (`ze.Engine`, `ze.ConfigProvider`, `ze.PluginManager`,
`ze.Subsystem`, `ze.EventBus`) live there rather than in `internal/` because
external plugins depend on them (`docs/architecture/plugin/component-boundaries.md`).

A change under `pkg/` is a change to a published contract. A type, a field, a
callback name and the bytes on the wire all count. Core types that appear in
`pkg/` signatures (such as `*selector.Selector` in `sdk.Plugin.UpdateRouteSel`)
are de facto public API too: Go forbids external modules from importing
`internal/`, so outside plugins reach those types only through what `pkg/`
exposes. The SDK stays generic and
carries no plugin-specific code (`docs/architecture/plugin/plugin-system.md`,
"The SDK stays generic"). Ze is pre-release, so a contract can still change.
It changes on purpose, with its page, never as a side effect.
<!-- source: pkg/plugin/sdk/sdk_engine.go -- Plugin.UpdateRouteSel -->

## A plugin can run in another process

Every plugin, ours included, runs either internal (a goroutine in the daemon) or
external (a forked subprocess that talks only over TLS and RPC). The SDK hides
which. Code that only works internal is broken.

- **A plain Go call into another component's package is the classic defect.** It
  works internal because memory is shared. Run external, it mutates the
  subprocess's own disconnected copy, with no error and no log line, so the
  feature silently never works (`docs/architecture/plugin/plugin-system.md`, "The process boundary").
  `./le plugin boundary check` catches the known calls. It is a heuristic, not
  a proof.
- **Reach another unit through the boundary that survives a process split:**
  - the EventBus for one-to-many notification with no answer
  - DirectBridge for a typed request and response
  - the text command dispatcher for the slow path an external caller uses
    (`docs/architecture/plugin/plugin-system.md`, "Communication patterns")

  DirectBridge is an in-process optimization of the same protocol, not a second
  protocol: an external plugin gets the same behavior over RPC.
  A per-route callback reaches DirectBridge as a typed slot of that
  protocol, as `filter-update` does: the same evaluator answers the batched
  message when the plugin runs forked.
- **The report bus is process-local.** A plugin raises or clears issues through
  SDK `RaiseIssue` or `ClearIssue`, whose `report-issue` RPC reaches the
  daemon's store. A forked plugin that imports `internal/core/report` directly
  mutates only its own subprocess store, so its warnings never reach
  `show warnings`.
  <!-- source: pkg/plugin/sdk/report.go -- Plugin.RaiseIssue, Plugin.ClearIssue -->
  <!-- source: internal/component/plugin/server/dispatch_report.go -- Server.opReportIssue -->
- **What crosses a boundary is a self-contained value.** No pointer into data
  another plugin or component allocated, even when its package is shared core
  (`docs/architecture/plugin/plugin-system.md`, "Cross-boundary value types").
- **A declaration is a pure value.** A plugin queried in declare mode
  (`ze.plugin.mode=declare`, spelled `ZE_PLUGIN_MODE` in the environment)
  starts nothing (`ai/rules/plugins.md`).

## The core knows nothing, and everything registers

- **BGP is a subsystem, and the engine has no BGP knowledge.** The BGP
  subsystem owns TCP, the FSM and the wire. Its plugins (`bgp-rib`, `bgp-rs`,
  `bgp-gr` and the rest under `internal/component/bgp/plugins`) extend it, and
  each one can be removed. The whole subsystem and its plugins compile out
  with `ze_bgp`. A subsystem is not a plugin, and a plugin is not a subsystem
  (`docs/architecture/plugin/component-boundaries.md`). The mechanism today: the BGP reactor attaches to
  the coordinator from `internal/component/bgp/plugin/register.go`, and only
  L2TP and PPPoE go through `Engine.RegisterSubsystem`
  (`docs/architecture/hub-architecture.md`).
- **Shipped `ze` never links `internal/le` or `internal/test/fixture/...`.**
  The `ze`/`le` boundary is directional: `le` may link product composition
  roots (`internal/component/plugin/all`), while every shipped `ze` flavor
  links zero development tooling or test fixtures, enforced by
  `TestNormalZeLinksNoInternalLe` (`cmd/ze/ze_le_personality_test.go`). Only
  the non-shipped `ze_le` build tag links `le` into `cmd/ze`.
  <!-- source: cmd/ze/ze_le_personality_test.go -- TestNormalZeLinksNoInternalLe -->
- **A compile tag is a boundary, and code MUST NOT reach across it.** A
  `ze_<feature>` tag in `feature-gates.txt` removes a package and everything
  only it imports.

  - Always-on code MUST NOT import a gated package.
  - Code reaches a gated feature only through a registry or a seam that the
    feature fills from its own `init()`. A build without the tag then still
    compiles, and it answers that the feature is absent.
  - A gate that depends on another gate (BMP needs `ze_bgp`) declares it.
    Read "Dependent gates and dependent files" in
    `docs/architecture/plugin/feature-gates.md` before you add one.
  - `./le arch tier check` refuses the import. The generated
    `plugin/all/all_ze_<tag>.go` files own the blank imports
    (`docs/architecture/module-tiers.md`, "Compile-out").
  - An untagged test does not link a gated package. Run it with its tag.
- `internal/component/plugin/` imports nothing from `internal/component/bgp/`
  (`docs/architecture/plugin/component-boundaries.md`), apart from the blank imports in the generated
  composition root `plugin/all`.
- **A feature registers from `init()` in its own `register.go` and is
  discovered.** It never needs an edit to a switch, a factory, a field list, a
  help string or a completion table elsewhere (`ai/rules/principles.md`,
  `ai/patterns/registration.md`). The composition root
  `internal/component/plugin/all/all.go` is generated by `./le repo update`.
  A blank import is the only coupling.
- **A plugin owns its whole surface, and removing it removes every feature it
  provides while the rest keeps working** (`ai/rules/plugins.md`). A
  compile-out-able feature is declared once in `feature-gates.txt`, and
  always-on code never imports it (`docs/architecture/module-tiers.md`).
- **Where a package lives follows dependency direction**:
  - a config-driven engine others depend on is a component (`internal/component/`)
  - one nothing depends on is an edge plugin (`internal/plugins/`, or
    `<subsystem>/plugins/` for a sub-plugin)
  - a package with no config lifecycle and no registry side effect is core
    (`internal/core/`)

  `./le arch tier check` enforces it
  (`ai/rules/architecture.md`). Allowed imports between components are the
  table in `docs/architecture/core-design.md`, section 19.

## One schema, one command registry, every interface

- **Config is YANG-modeled, and `ConfigProvider` is its single authority** for
  the editor, the web UI, subsystems and plugins. A config change is a
  transaction of stream events (verify, apply, rollback) that each plugin
  answers for its own roots (`docs/architecture/config/transaction-protocol.md`).
  A backend that cannot apply a config exactly refuses it at verify. It never
  approximates (`ai/rules/architecture.md`, "Design Principles", and
  `ai/rationale/exact-or-reject.md`).
- **Every RPC carries a YANG registration.** There is no command module
  category: whatever has RPCs is a plugin (`ai/rules/plugins.md`). Dispatch is
  registration-based at every level, never a switch.
- **A command is declared once and reaches every interface.** The CLI, SSH, the
  web UI, REST, gRPC and MCP dispatch into the same command registry. MCP
  derives its tools from it at call time, so a new command appears with no
  edit to the interface packages (`ai/digests/mcp.md`,
  `docs/architecture/api/commands.md`). Adding a command to one interface by
  hand is the defect.

  A local-data command (`command.MustRegisterLocalData`) is answered in the
  caller's own process, from a registry that `init()` filled, and the daemon
  dispatcher serves the same handler under its YANG path for every other
  interface (`docs/architecture/api/commands.md`, "Served by the daemon too"). A plain local
  command (`command.MustRegisterLocal`) answers `ze <verb>` alone; where a
  remote caller needs the same answer, its owner registers a builtin RPC on
  the same path that calls the same producer (`docs/architecture/api/commands.md`, "Local commands
  already served by the daemon under the same path"). Which surfaces offer
  each kind is one predicate, `command.AnswerSurface` (`docs/architecture/api/commands.md`, "Which
  surfaces offer a command"). gNMI and the metrics exporters serve the config
  tree and the metrics registry, not commands.
- **Every message a user sees names the problem, why, and the exact fix**, on
  every interface (`ai/rules/user-facing-errors.md`).

## Shared machinery you use rather than rebuild

| Need | Use | Page |
|------|-----|------|
| Persist runtime state | In the daemon, `statestore` under a key in `pkg/zefs/keys.go`, never `os.WriteFile`. In a plugin, the SDK's `StateGet`/`StatePut`/`StateIncrement`: an external process has no store, and `statestore.Put` there answers `false, nil` and saves nothing | `ai/rules/architecture.md`, `docs/architecture/zefs-format.md`, `docs/architecture/api/process-protocol.md` "Persistent runtime state" |
| Authorize a planned BGP restart on this router | Use the live database owner's restart-marker operations. Its private record stays beside `database.lock` when configuration or backups are copied | `docs/architecture/storage-backends.md`, "BGP graceful-restart permission" |
| An address family | `family.MustRegister` in `internal/core/family` | `docs/architecture/plugin/plugin-system.md`, "Address family registration" |
| An env var or a log key | `env.MustRegister`, `slogutil.Logger` | `ai/rules/config.md`, `ai/rules/go-standards.md` |
| A pool, or memory many owners reuse | One of the pools Ze has: `bufpool` for shared bytes, `blockpool` for typed records with a limit, `BufMux` for BGP buffers. Choose by what you store | `docs/architecture/buffer-architecture.md`, "Choosing a pool" |
| Encode bytes | `WriteTo(buf, off) int` into a pooled buffer, no `make` where a pool exists | `ai/rules/performance.md`, `docs/architecture/buffer-architecture.md` |
| A goroutine | A long-lived worker on a channel, never one per event | `ai/rules/goroutine-lifecycle.md` |
| A readiness check | A doctor check registered by the package that owns the dependency | `docs/architecture/plugin/plugin-system.md`, "Proximity" |
| Markup | A `.templ` file, no inline script or style | `ai/rules/architecture.md` |

## Before you write code in a subsystem

1. Open the nearest enclosing `<subsystem>/README.md` and its dedicated
   primary `docs/architecture/` design document. The local `README.md` names
   the ownership boundary, primary design doc, cross-cutting reads, and local
   packages for that area.
2. Ask the four questions this page exists for. Who outside the repository
   reaches what I am changing? Does it still work if the plugin runs in another
   process? Am I adding a registration or editing a central list? Which page
   becomes wrong, so that I edit it in the same change?
3. Grep for the pattern that already exists before you design one
   (`ai/rules/architecture.md`).
