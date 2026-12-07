# Spec: Daemon runtime one-off defects (5) - MCP tools/list byte stability, readiness, and plugin/LG functional tests

| Field | Value |
|-------|-------|
| Status | design |
| Scope | api |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Fixes four open external-API-surface and functional-test defects: non-deterministic bytes in MCP `tools/list`, readiness race in `mcp-header-mismatch-rejected.ci` (`wait-tool ze_execute`), and seven failing `test/plugin` LG/BMP/RIB functional tests |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`. This child owns the four open MCP and `test/plugin` (LG/BMP/RIB) journal rows routed from the umbrella.

## Task

Fix four external-API-surface defects, verified open at HEAD on 2026-11-26 and re-checked at the source on 2026-12-07:

1. **MCP `tools/list` byte-for-byte determinism (`output-not-byte-stable`, 2026-08-10).** `test/plugin/mcp-tools-list-deterministic-order.ci` failed with `tools-order stable=false calls=8 diverged-on-call=7 names=identical byte-offset=22848`. Audit every producer that feeds `Streamable.allTools` (the MCP tool derivation in `internal/component/mcp` and the command metadata built in `cmd/ze/hub`): ensure `buildParamMeta` (`wireToPaths` -> `pathToWire`, `defsByPath`, `inputs`), `groupCommands`, `addYANGParams` (`requiredParams`), `buildToolDef`, and any dynamic command registration ordering produce byte-identical JSON across consecutive `tools/list` calls once startup is ready, and prove both with an isolated unit test repeating `tools/list` serialization and with `test/plugin/mcp-tools-list-deterministic-order.ci` passing repeatedly.
2. **MCP `tools/list` readiness race (`unwired-feature`, 2026-08-15 x2).** `test/plugin/mcp-header-mismatch-rejected.ci` failed on its first line (`wait-tool ze_execute`) under both working-tree and clean `git archive HEAD` runs because `wait-tool` polled `tools/list` while the MCP server or command metadata readiness raced daemon startup. Trace what delays or rejects `tools/list` for `ze_execute` during startup in `Streamable.allTools` and `startMCPServer`, ensure `ze_execute` is served as soon as the MCP listener accepts requests (or emit an explicit daemon readiness line and wait on it in `mcp-header-mismatch-rejected.ci` through the MCP `.ci` runner's `wait-tool` step), and prove `mcp-header-mismatch-rejected.ci` passes cleanly across repeated runs.
3. **Seven `test/plugin` LG/BMP/RIB functional tests (`test-against-broken-path`, 2026-08-23).** Reproduce and fix the root cause (producing code or stale fixture expectation with `ze-test-judge` approval if a fixture expectation itself is wrong) for each of the seven `.ci` tests named in the journal row: `test/plugin/lg-graph-lab.ci`, `test/plugin/task-no-extension.ci`, `test/plugin/task-rib-routes.ci`, `test/plugin/show-rib-under-load.ci`, `test/plugin/bmp-lg-disconnect.ci`, `test/plugin/bmp-lg-ingest.ci`, and `test/plugin/bmp-lg-bestpath-isolation.ci`. Note: all looking-glass `.ci` tests stay in `test/plugin/*.ci`, never `test/web/` (`ai/doors/api-surfaces.md`).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, one command registry behind every interface
  → Constraint: MCP derives its tools from the command registry at call time; the fix sorts what the derivation reads and hardcodes no tool.
- [ ] `ai/doors/api-surfaces.md` - MCP 2026-07-28 profile, LG birdwatcher contract, LG `.ci` suite placement in `test/plugin/`
  → Constraint: MCP and the looking glass are thin adapters; LG `.ci` tests stay in `test/plugin/` because they drive a real `bgp-rib`.
- [ ] `docs/architecture/mcp/overview.md` - Streamable HTTP transport, tool derivation, caching
  → Constraint: the `2026-07-28` profile is the only one accepted; header validation answers `-32020` and stays unchanged.
- [ ] `docs/guide/mcp/overview.md` - MCP tool auto-generation from command registry
  → Constraint: no operator-visible MCP option changes.
- [ ] `docs/architecture/api/commands.md` - command registry, pipe list schema, `## Design decisions`
  → Constraint: the pipe list parameter of every derived tool is preserved; only its serialization order is made stable.
- [ ] `docs/architecture/api/birdwatcher-compat.md` - LG JSON contract and BMP-LG route keys
  → Constraint: any LG fix found by reproducing the seven tests keeps the birdwatcher envelope and keys of this normative page.
- [ ] `docs/architecture/core-design.md` - `## Design decisions`, the rows of 2026-11-26 and 2026-11-29 that ze always starts and that only the essential services hold the boot
  → Constraint: MCP is an additional service; a readiness change keeps `startMCPServer`'s non-fatal disable (logged, `nil` handle) and never makes `ze start` exit or wait on MCP.

## Current Behavior (MANDATORY)

Re-verified at the source at HEAD `ab1b1789a4` on 2026-12-07, and again at `0e52627e11` the same day (no commit since `ab1b1789a4` touches `internal/component/mcp`, `cmd/ze/hub/command_meta.go`, `cmd/ze/hub/service_mcp.go`, the MCP `.ci` runner or `mcp-header-mismatch-rejected.ci`; no test was run in this phase; the reproduction is Implementation Step 1):

- [ ] `internal/component/mcp/tools.go` & `internal/component/mcp/streamable_tools.go` - `allTools` (L233) calls `s.cfg.Commands()`, `groupCommands(infos)` (L172) and `generateTools`; `groupCommands` sorts its groups and actions (L263, L271) but builds them from Go maps, and `addYANGParams` (L533) appends `requiredParams` in parameter-slice order without sorting `required`. `ze_execute` is a handcrafted tool, so `tools/list` omits it only when `allTools` returns an error (`command metadata unavailable`, or a `generateTools` failure), never by leaving it out of a successful list.
- [ ] `cmd/ze/hub/command_meta.go` - `buildParamMeta` (L309) ranges over the `wireToPaths` map (L317) and the `pathToWire` map (L342) to build its result; `buildCommandMeta` sorts `infos` by name (L270), while `test/plugin/mcp-tools-list-deterministic-order.ci` failed after that sort landed (`695447fec7`).
- [ ] `cmd/ze/hub/service_mcp.go` & `test/plugin/mcp-header-mismatch-rejected.ci` - the test runs `wait-tool ze_execute` (L28) against `ze --mcp $PORT -` without waiting on a daemon-emitted MCP readiness signal; the runner's own `waitReady` (`internal/test/cli/cmd_mcp_client.go` L251) waits only for a TCP accept, and `waitTool` (`internal/test/cli/cmd_mcp_calls.go` L92) treats an error answer as absence and polls every 200 ms until its deadline. `startMCPServer` (L258) binds all listeners or none and prints `MCP server listening on ...` after each `serveMCP` goroutine starts (L324).
- [ ] `test/plugin/{lg-graph-lab,task-no-extension,task-rib-routes,show-rib-under-load,bmp-lg-disconnect,bmp-lg-ingest,bmp-lg-bestpath-isolation}.ci` - all seven `.ci` files still exist under `test/plugin/` (last touched together in `ba35271b64`, the 2026-12-03 `secret` rename) and must be run at HEAD, with root causes documented and repaired if still red.

**Behavior to preserve:**
- MCP 2026-07-28 Streamable HTTP header validation (`Mcp-Method`, `Mcp-Name`, `MCP-Protocol-Version`) continues to reject every mismatch with HTTP 400 and JSON-RPC `-32020`.
- MCP `allTools` continues to return an error (never a truncated list) if command metadata or schema generation fails.
- An MCP service that cannot be built or bound stays down with its warning, and `ze start` goes on without it.
- All LG `.ci` tests remain under `test/plugin/*.ci`, never moved to `test/web/`.
- No test assertions are weakened without an independent `ze-test-judge` approval.

**Behavior to change:**
- Every slice and map-derived collection inside `buildParamMeta`, `groupCommands`, `addYANGParams`, and `buildToolDef` is canonically sorted so `tools/list` output is byte-identical across consecutive calls.
- MCP startup readiness is deterministic so `wait-tool ze_execute` / `mcp-header-mismatch-rejected.ci` never loses a startup race.
- Any still-failing test among the seven `test/plugin/` tests has its underlying producer defect fixed (or verified green and closed with evidence).

## Existing Mechanisms (MANDATORY)

Verified at HEAD on 2026-12-07.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| MCP tool grouping and schema generation | `internal/component/mcp/tools.go` `groupCommands`, `generateTools`, `buildToolDef`, `addYANGParams`; `internal/component/mcp/streamable_tools.go` `allTools`; `cmd/ze/hub/command_meta.go` `buildCommandMeta`, `buildParamMeta` | Derives MCP tool JSON schemas from live command metadata; `buildCommandMeta` sorts `infos` by name, `groupCommands` sorts groups and actions, but map-backed parameter/required/subgroup paths can still diverge across calls or mid-startup | Extends: canonically sorts every slice derived from map iteration (`required`, `byOne`/`byTwo` traversal, parameter lists) and removes startup tool-list instability |
| MCP Streamable HTTP server startup | `cmd/ze/hub/service_mcp.go` `buildMCPService`, `startMCPServer`; `test/plugin/mcp-header-mismatch-rejected.ci` | Starts MCP listener and logs listening line while `mcp-header-mismatch-rejected.ci` polls `wait-tool ze_execute` | Extends: binds MCP readiness so `tools/list` serves `ze_execute` deterministically on first accept and `mcp-header-mismatch-rejected.ci` awaits daemon readiness cleanly |
| MCP `.ci` runner readiness and tool waits | `internal/test/cli/cmd_mcp_client.go` `waitReady`; `internal/test/cli/cmd_mcp_calls.go` `waitTool` | `waitReady` returns on the first TCP accept; `waitTool` polls `tools/list` until the tool is named or its deadline passes | Extends, only if the readiness signal needs a runner step: the wait reads the daemon's readiness state instead of a time budget |
| LG and BMP functional test suite | `test/plugin/{lg-graph-lab,task-no-extension,task-rib-routes,show-rib-under-load,bmp-lg-disconnect,bmp-lg-ingest,bmp-lg-bestpath-isolation}.ci`; `internal/component/lg/` | Exercises real `bgp-rib`, BMP, MCP tasks, and looking glass over HTTP in `test/plugin/` | Extends: diagnoses and fixes any remaining red producer defect among the seven tests while keeping LG `.ci` files in `test/plugin/` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "MCP derives its tools from it at call time, so a new command appears with no edit to the interface packages" | agrees | Fixes byte-order stability and readiness inside the shared command-metadata and MCP tool derivation pipeline without hardcoding tools. |
| `ai/doors/api-surfaces.md` | Where it sits | the door covering `internal/component/mcp` and `internal/component/lg` | "They are thin adapters." | agrees | Keeps MCP and LG as thin adapters over the shared command dispatcher and keeps all LG `.ci` tests under `test/plugin/`. |
| `ai/doors/hub-engine.md` | Where it sits | the door covering `cmd/ze/hub` | "`cmd/ze` is one program with several personalities." | agrees | Repairs deterministic parameter ordering in `buildParamMeta` and MCP startup readiness in `startMCPServer`, adding no gated import to always-on hub code. |
| `ai/doors/le-tooling.md` | Where it sits | relied on for the placement of the `.ci` tests this spec changes and runs | "Functional `.ci` files live under `test/<suite>/` and run through `./le test <suite>` on the functional runner" | agrees | Updates `mcp-header-mismatch-rejected.ci` to wait on daemon readiness and verifies the seven `test/plugin/*.ci` tests in place. |
| `ai/rules/plugins.md` | Directives | `// Design:` page of files under `cmd/ze/hub` | "The mechanism behind every directive here is documented, and the page MUST be read before the plugin work it" | agrees | Keeps command metadata derivation registration-driven across all builtin and plugin commands. |
| `docs/architecture/mcp/overview.md` | Protocol Profile | `// Design:` page of files under `internal/component/mcp`; anchored to files under `cmd/ze/hub` | "`ProtocolVersion` is `2026-07-28` and `supportedProtocolVersions` holds exactly" | agrees | Enforces the MCP `2026-07-28` `tools/list` deterministic-order SHOULD requirement and preserves `-32020` header validation. |
| `docs/architecture/api/commands.md` | Overview | `// Design:` page of files under `internal/component/mcp`; anchored to files under `cmd/ze/hub` | "Ze uses verb-first command paths with JSON or text encoding." | agrees | Sorts command metadata and derived tool schemas canonically without altering any command path or answer format. |
| `docs/architecture/config/yang-config-design.md` | 1. Key Principle | anchored to files under `cmd/ze/hub` | "**YANG defines format. Extensions declare behavior. Implementation executes behavior.**" | agrees | Preserves YANG as the single source of MCP command parameter metadata while sorting extracted parameter slices canonically. |
| `docs/architecture/api/birdwatcher-compat.md` | Status of this document | relied on by the looking-glass fix that reproducing the seven tests may need | "It is normative for Ze: an implementation change" | agrees | A looking-glass fix keeps every endpoint, envelope member and key this page specifies; a test expectation that disagrees with the page is fixed only with `ze-test-judge` approval. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane feature, backend or commit verdict is touched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | No start, commit, reload or validate verdict on a data-plane mismatch changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | No firewall verifier or `ze:backend` annotation changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No backend selector value changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No next-hop rewriting surface is added or changed. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No export-chain authoring form changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into" | agrees | No built-in chain step changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No next-hop folding changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No explicit next-hop handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No route origination or forwarding path changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | No filter-chain member or `\| implied` display changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "a service whose configuration cannot be served is not started, ze runs with its other services" | agrees | MCP is one such service: the readiness change keeps `startMCPServer`'s warning and `nil` handle when the service cannot be built, bound or given its TLS material, so `ze start` never exits or waits on MCP. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No data-plane mismatch handling at start changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | MCP stays an additional service and holds no boot; the readiness signal reports MCP's own state and gates no essential service. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No plugin boot-failure handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | No reactor locking changes; a BMP or RIB fix found by reproduction takes no reactor lock on that subscriber's path. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP peer failure reporting changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No commit retry of BGP neighbours changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No firewall YANG changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS or system-RIB path changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | Preserves the pipe list parameter on every derived MCP tool while making its surrounding schema serialization byte-stable. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | Pipe execution semantics are untouched; only `tools/list` byte ordering, MCP readiness, and the seven `test/plugin` tests are repaired. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | No restart marker changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No text or table rendering changes; MCP tool schemas are structured data and keep their shape. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declared command-owned pipe operations" | agrees | Derived tools keep each command's declared pipe operations; sorting changes only their order in the bytes, never which ones a tool carries. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | No command is added; MCP derives tools only from registered commands. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | This spec does not touch `\| implied` formatting. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | Bus participant registrations are unchanged; MCP reads the registered command catalog as before. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the destinations its messages have by registration" | agrees | Bus send-destination rules are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant." | agrees | Bus receive-source rules are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | Bus allow-list enforcement is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant." | agrees | Bus filter compilation is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No bus arbitration is introduced. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | Bus display commands are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI or MCP listener exposure rule changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No RIB bus setting changes; an LG or BMP fix found by reproduction keeps reading the RIB through the dispatcher. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | The managed listener and its certificate handling are untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "An authorized operator can commit the first or a later version of a declared device" | agrees | No fleet configuration editing changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "refuse to start Looking Glass unless auth-mode" | agrees | A looking-glass fix found by reproduction keeps the mandatory `auth-mode`. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | Looking-glass login and header authentication are untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | A looking-glass JSON fix keeps the JSON API behind the same authentication as the pages. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | A looking-glass fix keeps dispatching each query with the authenticated user's identity. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | Browser redirects to the login page are untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "bearer and token are both bad words" | agrees | No `auth-mode` value, secret leaf or operator-visible field of the looking glass or MCP is renamed or aliased. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Looking-glass transport and authentication rules are untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "This replaces the last sentence of the row above" | agrees | The RFC 8522 API transport rule is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "store the hash of the yang we pre-compiled" | agrees | `buildParamMeta` reads the resolved schema it is given; no compiled schema or cache check changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG file is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | No CLI key handling changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | No config printer changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No grouped-list printing changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "is not shown in the view under that context's path" | agrees | No editor validation hint changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No config parser or editor keying changes. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup." | agrees | No configuration restore changes. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | No live restore staging changes. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | No graceful-restart marker storage changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "a plugin identity is authorized by a profile compiled from its filter" | agrees | No engine operation declaration or plugin authorization changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery changes; a BMP or RIB fix found by reproduction adds no drop-on-full policy. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | No plugin boot-failure policy changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No plugin grant changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Looking-glass listener protocols are untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared" | agrees | Listener certificate selection is untouched; MCP's TLS loading is unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | MCP TLS material that cannot be loaded keeps disabling MCP alone, with its warning; the readiness signal is never emitted for a service that did not start. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "This supersedes the last clause of the" | agrees | The RFC 8522 API transport rule is untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | No fleet alarm changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Show a new alarm only if fresh samples qualify." | agrees | No fleet alarm changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "show its toast to an authorized viewer of the affected device" | agrees | No fleet notification changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Leave unstarted devices on their prior version" | agrees | No staged rollout changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The post-release device page offers the same authorized alarm rows" | agrees | No fleet device page changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | No build tag or fleet UI linkage changes. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- MCP `POST` JSON-RPC `tools/list` and `tools/call` against `Streamable`.
- `ze --mcp $PORT -` startup in `test/plugin/mcp-header-mismatch-rejected.ci` and `mcp-tools-list-deterministic-order.ci`.
- HTTP requests against the looking glass (`internal/component/lg`) and MCP task endpoints in the seven `test/plugin/*.ci` files.

### Transformation Path
1. `commandMetaSource` -> `buildParamMeta` (canonically sorted) -> `buildCommandMeta` (deduped, sorted by name) -> `groupCommands` (deterministic traversal) -> `buildToolDef` (sorted `required` and parameter lists) -> `json.Marshal` -> byte-identical `tools/list` response across repeated calls.
2. Daemon binds MCP listener only after `Streamable` and command lister are wired and emits readiness signal -> `mcp-header-mismatch-rejected.ci` waits on readiness -> `wait-tool ze_execute` succeeds immediately on first call.
3. Each of the seven `test/plugin/*.ci` tests drives the real daemon and verifies expected LG/BMP/MCP-task output.

### Boundaries Crossed
- External MCP 2026-07-28 HTTP JSON-RPC contract (`tools/list` determinism SHOULD requirement and `-32020` header validation).
- Looking-glass birdwatcher HTTP JSON contract (`docs/architecture/api/birdwatcher-compat.md`).

### Integration Points
- `internal/component/mcp`: `groupCommands`, `buildToolDef`, `addYANGParams`, `Streamable.allTools`.
- `cmd/ze/hub`: `buildParamMeta`, `buildCommandMeta`, `startMCPServer`.
- `internal/component/lg` (only if a looking-glass producer defect remains open on reproduction).
- `test/plugin/*.ci`, and the MCP `.ci` runner's `wait-tool` step in `internal/test/cli` if the readiness wait needs it.

### Changed-Wire Census

**Search evidence:** Searched `internal/component/mcp/`, `cmd/ze/hub/`, `internal/test/cli/`, and `test/plugin/mcp-*.ci` (excluding `*_test.go`) for `methodToolsList|allTools|buildParamMeta|groupCommands|addYANGParams|wait-tool|tools/list`. Positive controls re-confirmed at HEAD on 2026-12-07: `internal/component/mcp/streamable_tools.go` `allTools` (L233) behind `methodToolsList`, `internal/component/mcp/tools.go` `groupCommands` (L172) and `addYANGParams` (L533), `cmd/ze/hub/command_meta.go` `buildParamMeta` (L309), `internal/test/cli/cmd_mcp.go` and `internal/test/cli/cmd_mcp_calls.go` (`wait-tool`, `toolsList`, `toolsOrderStable`), and `test/plugin/mcp-header-mismatch-rejected.ci` (L28) / `test/plugin/mcp-tools-list-deterministic-order.ci`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `mcp:tools/list` | writer | `internal/component/mcp/streamable_tools.go` `allTools`; `internal/component/mcp/tools.go` `groupCommands`, `buildToolDef`, `addYANGParams`; `cmd/ze/hub/command_meta.go` `buildParamMeta` | `streamable_tools.go` dispatches `methodToolsList` via `allTools` -> `groupCommands` -> `addYANGParams`, fed by `buildParamMeta` | Change: canonically sort every map-derived slice (`required`, `byOne`/`byTwo` traversal, parameter lists) and eliminate startup readiness races so `tools/list` emits byte-identical JSON across consecutive calls |
| `mcp:tools/list` | reader | `internal/test/cli/cmd_mcp.go` + `internal/test/cli/cmd_mcp_calls.go` (`wait-tool`, `toolsList`, `toolsOrderStable`); `test/plugin/mcp-tools-list-deterministic-order.ci`; `test/plugin/mcp-header-mismatch-rejected.ci` | The test client sends `methodToolsList` and asserts raw byte stability and tool presence for the `.ci` scripts | Change / preserve: update `mcp-header-mismatch-rejected.ci` to wait on the daemon readiness signal while preserving raw byte-stability and `-32020` mismatch assertions unchanged |
| `mcp:tools/list` | reader | External MCP `2026-07-28` Streamable HTTP clients (outside repository) | `ai/doors/api-surfaces.md` and `docs/architecture/mcp/overview.md` define the external `2026-07-28` Streamable HTTP client contract | Preserve: wire schema and JSON-RPC envelope stay unchanged; response bytes become deterministically ordered as MCP `2026-07-28` recommends |

### Architectural Verification
- [ ] `tools/list` produces byte-identical JSON across 100 consecutive calls under randomized Go map iteration
- [ ] `mcp-header-mismatch-rejected.ci` awaits a daemon-emitted readiness signal and passes 3/3 consecutive runs
- [ ] All seven named `test/plugin/*.ci` tests pass serially and in the plugin suite, with all LG `.ci` tests kept under `test/plugin/`

## Risks & Assumptions

### Assumptions
- `test/plugin/mcp-tools-list-deterministic-order.ci` byte divergence at offset 22848 may stem from either an unsorted slice in the MCP tool derivation or the hub's command metadata, or a late-arriving plugin command mutating `Registry().All()` between calls 1 and 7; both causes must be checked by reproducing the test first.
- Some of the seven `test/plugin/*.ci` tests may already pass after `b1eba99cf9`, `b243c9221b` and `ba35271b64`; each must be run to confirm pass vs fail before modifying code. A test found green closes its part of the journal row only with the run that showed it green recorded here.
- Because `ze_execute` is handcrafted, the `wait-tool ze_execute` failure means `tools/list` answered an error (most likely `command metadata unavailable` while the command lister was not yet ready) for the whole wait; Implementation Step 1 confirms which error from the daemon's answer before the readiness fix is chosen.

### Risks
- Never weaken assertions in any of the nine `.ci` files to turn a red green; any test expectation change requires proving the old expectation wrong against the spec/producer and obtaining `ze-test-judge` approval.
- A readiness fix that holds `ze start` until MCP is ready would break the rule that ze always starts; the signal reports MCP's own readiness and never blocks the boot.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Repeated `POST` `tools/list` over MCP Streamable HTTP | → | `Streamable.allTools` -> `groupCommands` / `buildToolDef` | `TestToolsListByteIdenticalAcrossMapOrders` (`internal/component/mcp/tools_determinism_test.go`) + `test/plugin/mcp-tools-list-deterministic-order.ci` |
| Startup + `wait-tool ze_execute` | → | `startMCPServer` + `Streamable.allTools` | `test/plugin/mcp-header-mismatch-rejected.ci` |
| LG / BMP / RIB / MCP-task functional paths | → | `internal/component/lg`, `internal/component/mcp`, `bgp-rib` | Seven named `test/plugin/*.ci` tests |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Repeated MCP `POST tools/list` calls against an unchanged command set under randomized Go map iteration (`output-not-byte-stable`, 2026-08-10) | `Streamable.allTools` emits byte-identical JSON across consecutive calls with canonically sorted tool groups, actions, parameter definitions, and `required` arrays, passing `TestToolsListByteIdenticalAcrossMapOrders` and `test/plugin/mcp-tools-list-deterministic-order.ci` | Legitimate runtime changes to registered plugins or commands may update subsequent `tools/list` results once registration changes settle |
| AC-2 | Starting `ze --mcp $PORT -` and running `test/plugin/mcp-header-mismatch-rejected.ci` across 3 consecutive runs (`unwired-feature`, 2026-08-15 x2) | The daemon emits its readiness signal after wiring `Streamable` and the command lister, `mcp-header-mismatch-rejected.ci` awaits that signal, `wait-tool ze_execute` succeeds immediately on first poll, and mismatched headers continue returning HTTP 400 with JSON-RPC `-32020` across 3/3 runs | None; startup readiness must be deterministic with zero polling-timeout reliance |
| AC-3 | Running the seven named `test/plugin/*.ci` tests (`lg-graph-lab`, `task-no-extension`, `task-rib-routes`, `show-rib-under-load`, `bmp-lg-disconnect`, `bmp-lg-ingest`, `bmp-lg-bestpath-isolation`) under `./le test functional plugin` (`test-against-broken-path`, 2026-08-23) | All seven `.ci` tests pass cleanly in `test/plugin/` after fixing each reproduced producer defect (and recording `ze-test-judge` approval if any stale fixture expectation is proven wrong against its contract) | None; all seven named tests stay under `test/plugin/` and must pass with full assertions intact |

## 🧪 TDD Test Plan

### Unit Tests

| Test | File | AC |
|------|------|----|
| `TestToolsListByteIdenticalAcrossMapOrders` | `internal/component/mcp/tools_determinism_test.go` | AC-1 |
| `TestStreamableToolsListServesExecuteOnFirstCall` | `internal/component/mcp/streamable_test.go` | AC-2 |

### Functional Tests

| Test | AC |
|------|----|
| `test/plugin/mcp-tools-list-deterministic-order.ci` | AC-1 |
| `test/plugin/mcp-header-mismatch-rejected.ci` | AC-2 |
| `test/plugin/lg-graph-lab.ci`, `task-no-extension.ci`, `task-rib-routes.ci`, `show-rib-under-load.ci`, `bmp-lg-disconnect.ci`, `bmp-lg-ingest.ci`, `bmp-lg-bestpath-isolation.ci` | AC-3 |

## Subsystems changed
- `internal/component/mcp` - canonical ordering of every map-derived collection in `groupCommands`, `buildToolDef` and `addYANGParams` (the `required` array and the parameter lists); `Streamable.allTools` serves `ze_execute` on the first `tools/list` the listener accepts; and any MCP-task producer defect that reproducing `task-no-extension.ci` or `task-rib-routes.ci` exposes.
- `cmd/ze/hub` - `buildParamMeta` builds its result in canonical order instead of `wireToPaths` and `pathToWire` map order; `startMCPServer` makes the MCP service ready (command lister wired) before it reports the listener, and emits the readiness signal AC-2 names.
- `internal/component/lg` - only a looking-glass producer defect that reproducing `lg-graph-lab.ci`, `show-rib-under-load.ci` or the three `bmp-lg-*.ci` tests exposes, keeping the birdwatcher envelope and keys of `docs/architecture/api/birdwatcher-compat.md`.

The `.ci` tests named in the TDD Test Plan, and a change to the MCP `.ci` runner's `wait-tool` step should the readiness wait need one (`internal/test/cli`, test infrastructure only), carry no bullet here. A reproduced cause that lies in another directory (the `bgp-rib` or BMP plugin) widens this list by its directory before that fix is written.

### Integration Checklist
- [ ] `mcp-tools-list-deterministic-order.ci` green 3/3
- [ ] `mcp-header-mismatch-rejected.ci` green 3/3 with readiness signal
- [ ] All seven `test/plugin/*.ci` tests green under `./le test functional plugin`

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/architecture/mcp/overview.md` - confirm deterministic `tools/list` ordering and readiness behavior are accurately described

## Design presentation

### What changes
- Canonically sorts all map-derived slices in MCP tool generation (`groupCommands`, `buildToolDef`, `addYANGParams` in `internal/component/mcp`; `buildParamMeta` in `cmd/ze/hub`) and eliminates startup race windows between MCP listener bind and `tools/list` readiness (`startMCPServer` in `cmd/ze/hub`, and `test/plugin/mcp-header-mismatch-rejected.ci`).
- Diagnoses and repairs any remaining failures across the seven named `test/plugin/*.ci` tests (keeping all LG `.ci` tests under `test/plugin/`).

### Before and after
- **Before:** `mcp-tools-list-deterministic-order.ci` diverged on repeated `tools/list` bytes; `mcp-header-mismatch-rejected.ci` raced `wait-tool ze_execute` during daemon startup; seven `test/plugin` LG/BMP/RIB tests were recorded red without confirmed fixes.
- **After:** `tools/list` is byte-stable across repeated calls; MCP startup readiness is explicit and race-free; all nine functional `.ci` tests pass cleanly.

### Alternatives set aside
- **Extending the `wait-tool` timeout in `mcp-header-mismatch-rejected.ci` without fixing the readiness race:** Rejected under `ai/rules/testing.md` (assert on state/readiness rather than arbitrary time).
- **Moving LG `.ci` tests to `test/web/`:** Rejected per `ai/doors/api-surfaces.md` (`test/plugin/*.ci` owns LG HTTP tests driving real `bgp-rib`).

### Documents departed from
None.

### Choices for Thomas
none

## Implementation Steps
1. Reproduce `mcp-tools-list-deterministic-order.ci`, `mcp-header-mismatch-rejected.ci`, and the seven named `test/plugin/*.ci` tests at HEAD (recording exact red outputs or confirming which already pass).
2. Write unit tests `TestToolsListByteIdenticalAcrossMapOrders` and `TestStreamableToolsListServesExecuteOnFirstCall`, then fix canonical ordering in `groupCommands`, `buildToolDef`, `addYANGParams` and `buildParamMeta`, and startup readiness in `startMCPServer` + `mcp-header-mismatch-rejected.ci`.
3. Fix each reproduced producer defect behind any still-red test among the seven `test/plugin/*.ci` tests.
4. Verify all unit tests and all nine `.ci` tests pass cleanly and mark the four owned journal rows `fixed:` in `plan/journal/`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `output-not-byte-stable` | 2026-08-10 | mcp tools list |
| `unwired-feature` | 2026-08-15 | mcp `tools/list` first line fails |
| `unwired-feature` | 2026-08-15 | mcp `tools/list` readiness, rerun from `git archive HEAD` |
| `test-against-broken-path` | 2026-08-23 | seven `test/plugin` tests red |

## Work Not Done

Sibling runtime defects routed from `plan/release/fixes/spec-daemon-runtime-one-off-defects.md` live in Children 1 through 4 and 6.

## Review Gate

- [ ] Code review clean (`/ze-review`)
- [ ] Spec compliance verified (`/ze-review-spec`)
- [ ] All four owned journal rows marked `fixed:` in `plan/journal/`

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (red recorded per AC)
- [ ] Tests PASS
- [ ] Scoped runs: `./le job run label api-surfaces-fixes command go test -race ./internal/component/mcp/... ./internal/component/lg/... ./cmd/ze/hub/...`, `./le test functional plugin`

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `ab1b1789a4` |
| Verdict | CURRENT |
| Evidence | `cmd/ze/hub/command_meta.go` `buildParamMeta` still builds its result by ranging over the `wireToPaths` and `pathToWire` maps (L317, L342); `internal/component/mcp/tools.go` `addYANGParams` (L533) still appends `required` in slice order |
| Evidence | `test/plugin/mcp-header-mismatch-rejected.ci` still opens with `wait-tool ze_execute` (L28) and waits on no readiness signal |
| Evidence | The seven named tests still exist; their last change (`ba35271b64`, the `secret` rename) did not record a run that shows them green |
| Evidence | Commits since the baseline in the MCP files (`7f24798334`, `bb18cacad0`, `7273f8838b`, `82cc3c2c10`) touch pipe `limit`, TLS groups and RFC tests, and add no ordering or readiness fix |

The producers named by the first two defects are unchanged at HEAD, so both stay open. The third defect is a set of test runs that only the main thread can make; this phase runs no test, so the verdict for it rests on no fix having landed, and Implementation Step 1 records each test's state at HEAD before any code changes. Line numbers and census controls are updated, the stale decision rows of `commands.md` are replaced with the current ones, and the `silent` row of a page with no decision is dropped.

The same day, `## Files to Modify` and `## Files to Create` were replaced by `## Subsystems changed` (`ai/META-DECISIONS.md`, "A spec does not name the files its implementation will change"); the wider directories derive the decision rows of `core-design.md`, `fleet-config.md`, `web-interface.md`, `config/syntax.md`, `storage-backends.md`, `process-protocol.md`, `pki/tls-listeners.md` and `fleet-interface.md`, each given its verdict, and the `silent` row of `docs/guide/mcp/overview.md` is dropped.
