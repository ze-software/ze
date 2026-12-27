# Spec: Daemon runtime one-off defects (5) - MCP tools/list byte stability, readiness, and plugin/LG functional tests

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | api |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Fixes four open external-API-surface and functional-test defects: non-deterministic bytes in MCP `tools/list`, readiness race in `mcp-header-mismatch-rejected.ci` (`wait-tool ze_execute`), and seven failing `test/plugin` LG/BMP/RIB functional tests |
| Depends | - |
| Phase | 3/3 |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`. This child owns the four open MCP and `test/plugin` (LG/BMP/RIB) journal rows routed from the umbrella.

## Task

Fix four external-API-surface defects, verified open at HEAD on 2026-11-26 and re-checked at the source on 2026-12-07:

1. **MCP `tools/list` byte-for-byte determinism (`output-not-byte-stable`, 2026-08-10).** `test/plugin/mcp-tools-list-deterministic-order.ci` failed with `tools-order stable=false calls=8 diverged-on-call=7 names=identical byte-offset=22848`. Audit every producer that feeds `Streamable.allTools` (the MCP tool derivation in `internal/component/mcp` and the command metadata built in `cmd/ze/hub`): ensure `buildParamMeta` (`wireToPaths` -> `pathToWire`, `defsByPath`, `inputs`), `groupCommands`, `addYANGParams` (`requiredParams`), `buildToolDef`, and any dynamic command registration ordering produce byte-identical JSON across consecutive `tools/list` calls once startup is ready, and prove both with an isolated unit test repeating `tools/list` serialization and with `test/plugin/mcp-tools-list-deterministic-order.ci` passing repeatedly.
2. **MCP `tools/list` readiness race (`unwired-feature`, 2026-08-15 x2).** `test/plugin/mcp-header-mismatch-rejected.ci` failed on its first line (`wait-tool ze_execute`) under both working-tree and clean `git archive HEAD` runs because `wait-tool` polled `tools/list` while the MCP server or command metadata readiness raced daemon startup. Trace what delays or rejects `tools/list` for `ze_execute` during startup in `Streamable.allTools` and `startMCPServer`, ensure `ze_execute` is served as soon as the MCP listener accepts requests (or emit an explicit daemon readiness line and wait on it in `mcp-header-mismatch-rejected.ci` through the MCP `.ci` runner's `wait-tool` step), and prove `mcp-header-mismatch-rejected.ci` passes cleanly across repeated runs.
3. **Seven `test/plugin` LG/BMP/RIB functional tests (`test-against-broken-path`, 2026-08-23).** Reproduce and fix the root cause (producing code or stale fixture expectation with `ze-test-judge` approval if a fixture expectation itself is wrong) for each of the seven `.ci` tests named in the journal row: `test/plugin/lg-graph-lab.ci`, `test/plugin/task-no-extension.ci`, `test/plugin/task-rib-routes.ci`, `test/plugin/show-rib-under-load.ci`, `test/plugin/bmp-lg-disconnect.ci`, `test/plugin/bmp-lg-ingest.ci`, and `test/plugin/bmp-lg-bestpath-isolation.ci`. Note: all looking-glass `.ci` tests stay in `test/plugin/*.ci`, never `test/web/` (`internal/component/lg/README.md`, `docs/architecture/api/birdwatcher-compat.md`).

## Required Reading

### Architecture Docs
- [x] `ai/doors/system.md` - platform contracts, one command registry behind every interface
  → Constraint: MCP derives its tools from the command registry at call time; the fix sorts what the derivation reads and hardcodes no tool.
- [x] `internal/component/mcp/README.md` & `internal/component/lg/README.md` - MCP and Looking Glass subsystem boundaries, primary design docs, and test placement
  → Constraint: MCP and the looking glass are thin adapters; LG `.ci` tests stay in `test/plugin/` because they drive a real `bgp-rib`.
- [x] `docs/architecture/mcp/overview.md` - Streamable HTTP transport, tool derivation, caching
  → Constraint: the `2026-07-28` profile is the only one accepted; header validation answers `-32020` and stays unchanged.
- [x] `docs/guide/mcp/overview.md` - MCP tool auto-generation from command registry
  → Constraint: no operator-visible MCP option changes.
- [x] `docs/architecture/api/commands.md` - command registry, pipe list schema, `## Design decisions`
  → Constraint: the pipe list parameter of every derived tool is preserved; only its serialization order is made stable.
- [x] `docs/architecture/api/birdwatcher-compat.md` - LG JSON contract and BMP-LG route keys
  → Constraint: any LG fix found by reproducing the seven tests keeps the birdwatcher envelope and keys of this normative page.
- [x] `docs/architecture/core-design.md` - `## Design decisions`, the rows of 2026-11-26 and 2026-11-29 that ze always starts and that only the essential services hold the boot
  → Constraint: MCP is an additional service; a readiness change keeps `startMCPServer`'s non-fatal disable (logged, `nil` handle) and never makes `ze start` exit or wait on MCP.

## Current Behavior (MANDATORY)

Re-verified at the source at HEAD on 2026-12-27 (and fixed/verified in `c902afa801` + closure runs):

- [x] `internal/component/mcp/tools.go`, `internal/component/mcp/streamable_tools.go`, & `internal/component/mcp/tools_determinism_test.go` - `allTools` (L233) calls `s.cfg.Commands()`, `groupCommands(infos)` (L172) and `generateTools`; `groupCommands` sorts its groups and actions (L256, L263, L271) but builds them from Go maps, and `addYANGParams` (L533) appends `requiredParams` in parameter-slice order without sorting `required`. `tools_determinism_test.go` currently has `TestToolOrderDeterministic` (generation-level JSON check on `orderProbeCommands`) and `TestToolsListOrderStableAcrossRequests` (which checks tool names across requests, not full JSON bytes or YANG parameter slices). `ze_execute` is a handcrafted tool, so `tools/list` omits it only when `allTools` returns an error (`command metadata unavailable`, or a `generateTools` failure), never by leaving it out of a successful list.
- [x] `cmd/ze/hub/command_meta.go` - `buildParamMeta` (L299) ranges over the `wireToPaths` map (L307) and the `pathToWire` map (L332) to build its result; `buildCommandMeta` (L150) sorts `infos` by name, while `test/plugin/mcp-tools-list-deterministic-order.ci` failed after that sort landed (`695447fec7`).
- [x] `cmd/ze/hub/service_mcp.go` & `test/plugin/mcp-header-mismatch-rejected.ci` - the test runs `wait-tool ze_execute` (L28) against `ze --mcp $PORT -` without waiting on a daemon-emitted MCP readiness signal; the runner's own `waitReady` (`internal/test/cli/cmd_mcp_client.go` L251) waits only for a TCP accept, and `waitTool` (`internal/test/cli/cmd_mcp_calls.go` L123) treats an error answer as absence and polls every 200 ms until its deadline. `startMCPServer` (L370) binds all listeners or none and prints `MCP server listening on ...` after each `serveMCP` goroutine starts (L464-465).
- [x] `test/plugin/{lg-graph-lab,task-no-extension,task-rib-routes,show-rib-under-load,bmp-lg-disconnect,bmp-lg-ingest,bmp-lg-bestpath-isolation}.ci` - all seven `.ci` files exist under `test/plugin/` and must be run at HEAD, with root causes documented and repaired if still red.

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

Verified at HEAD on 2026-12-27.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| MCP tool grouping and schema generation | `internal/component/mcp/tools.go` `groupCommands`, `generateTools`, `buildToolDef`, `addYANGParams`; `internal/component/mcp/streamable_tools.go` `allTools`; `cmd/ze/hub/command_meta.go` `buildCommandMeta`, `buildParamMeta` | Derives MCP tool JSON schemas from live command metadata; `buildCommandMeta` sorts `infos` by name, `groupCommands` sorts groups and actions, but map-backed parameter/required/subgroup paths can still diverge across calls or mid-startup | Extends: canonically sorts every slice derived from map iteration (`required`, `byOne`/`byTwo` traversal, parameter lists) and removes startup tool-list instability |
| MCP Streamable HTTP server startup | `cmd/ze/hub/service_mcp.go` `buildMCPService`, `startMCPServer`; `test/plugin/mcp-header-mismatch-rejected.ci` | Starts MCP listener and logs listening line while `mcp-header-mismatch-rejected.ci` polls `wait-tool ze_execute` | Extends: binds MCP readiness so `tools/list` serves `ze_execute` deterministically on first accept and `mcp-header-mismatch-rejected.ci` awaits daemon readiness cleanly |
| MCP `.ci` runner readiness and tool waits | `internal/test/cli/cmd_mcp_client.go` `waitReady`; `internal/test/cli/cmd_mcp_calls.go` `waitTool` | `waitReady` returns on the first TCP accept; `waitTool` polls `tools/list` until the tool is named or its deadline passes | Extends, only if the readiness signal needs a runner step: the wait reads the daemon's readiness state instead of a time budget |
| LG and BMP functional test suite | `test/plugin/{lg-graph-lab,task-no-extension,task-rib-routes,show-rib-under-load,bmp-lg-disconnect,bmp-lg-ingest,bmp-lg-bestpath-isolation}.ci`; `internal/component/lg/` | Exercises real `bgp-rib`, BMP, MCP tasks, and looking glass over HTTP in `test/plugin/` | Extends: diagnoses and fixes any remaining red producer defect among the seven tests while keeping LG `.ci` files in `test/plugin/` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "derives its tools from it at call time, so a new command appears with no" | agrees | Fixes byte-order stability and readiness inside the shared command-metadata and MCP tool derivation pipeline without hardcoding tools. |
| `ai/rules/plugins.md` | Directives | `// Design:` page of files under `cmd/ze/hub` | "**Plugins own their full surface:** removing a plugin removes all its features while core and siblings keep working." | agrees | Keeps command metadata derivation registration-driven across all builtin and plugin commands. |
| `docs/architecture/mcp/overview.md` | Protocol Profile | `// Design:` page of files under `internal/component/mcp`; anchored to files under `cmd/ze/hub` | "`ProtocolVersion` is `2026-07-28` and `supportedProtocolVersions` holds exactly" | agrees | Enforces the MCP `2026-07-28` `tools/list` deterministic-order SHOULD requirement and preserves `-32020` header validation. |
| `docs/architecture/api/commands.md` | Overview | `// Design:` page of files under `internal/component/mcp`; anchored to files under `cmd/ze/hub` | "Ze uses verb-first command paths with JSON or text encoding." | agrees | Sorts command metadata and derived tool schemas canonically without altering any command path or answer format. |
| `docs/architecture/config/yang-config-design.md` | 1. Key Principle | anchored to files under `cmd/ze/hub` | "**YANG defines format. Extensions declare behavior. Implementation executes behavior.**" | agrees | Preserves YANG as the single source of MCP command parameter metadata while sorting extracted parameter slices canonically. |
| `docs/architecture/api/birdwatcher-compat.md` | Status of this document | relied on by the looking-glass fix that reproducing the seven tests may need | "It is normative for Ze: an implementation change" | agrees | A looking-glass fix keeps every endpoint, envelope member and key this page specifies; a test expectation that disagrees with the page is fixed only with `ze-test-judge` approval. |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | MCP readiness and `tools/list` determinism changes keep every request authenticated; `auth-mode none` stays absent. |
| `standards/rfc/short/rfc9728.md` | Compliance Checklist | derived governing standard (`internal/component/mcp`) | "[RFC9728-3-2] [MUST] Protected resources supporting metadata MUST make a JSON document containing metadata as specified in Section 2 available at a URL formed by inserting a well-known URI string into the protected resource's resource identifier between the host component and the path and/or query components, if any. (§3)" | agrees | MCP readiness and `tools/list` ordering fixes leave the RFC 9728 protected-resource metadata endpoint and challenges untouched. |
| `standards/rfc/short/rfc8522.md` | Compliance Checklist | derived governing standard (`internal/component/lg`) | "[RFC8522-2.3-1] [MUST] The response text must comply with the JSON syntax specification JSend, which is briefly explained in Appendix A. (§2.3)" | agrees | Any looking-glass fix found by AC-3 preserves JSend envelopes and RFC 8522 endpoint contracts. |
| `standards/rfc/short/rfc7235.md` | Compliance Checklist | derived governing standard (`internal/component/mcp`, `internal/component/lg`) | "[RFC7235-3.1-1] [MUST] The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource. (§3.1)" | agrees | MCP and looking-glass 401 authentication challenges remain untouched. |
| `standards/rfc/short/rfc9110.md` | Compliance Checklist | obsoletes derived standard `rfc7235` | "[RFC9110-15.5.2-1] [MUST] The server generating a 401 response MUST send a WWW-Authenticate header field (Section 11.6.1) containing at least one challenge applicable to the target resource. (§15.5.2)" | agrees | MCP and looking-glass 401 responses continue carrying `WWW-Authenticate` challenges per RFC 9110 Section 15.5.2 (superseding RFC 7235). |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | No plugin mandatory registration or boot-failure policy changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Keeps existing plugin failure handling and apply ordering untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | Any RIB or BGP fix found during AC-3 preserves releasing `r.mu` before peer writes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No built-in authorization profile definition or resolution changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | No BGP prefix-list or address-group matching changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | No shared router-id acceptance or warning changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | No startup rescue behavior or policy-route refusal handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "a service that fails a post-parse check (other than a policy route) is still left out alone" | agrees | MCP stays an additional service left out alone on post-parse/bind failure; no essential service or config-rescue path changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR, internal neighbors included." | agrees | No LLGR stale-route export or `advertise-llgr-stale` handling changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | Preserves the pipe list parameter on every derived MCP tool while making its surrounding schema serialization byte-stable. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | Pipe execution semantics are untouched; only `tools/list` byte ordering, MCP readiness, and the seven `test/plugin` tests are repaired. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | No restart marker changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No text or table rendering changes; MCP tool schemas are structured data and keep their shape. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | No command is added; MCP derives tools only from registered commands. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "BGP peer `capabilities` and `statistics` views live on `show bgp` alone" | agrees | MCP derives tools from registered commands without restoring retired `show bgp` subcommands. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No CLI or shell interface command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | MCP tool derivation preserves each command's registered data tree and pipe parameters. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Generic row filtering and shaping follow a simpler Nushell-inspired set" | agrees | Pipe operations and filtering syntax are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Ze uses horizontal columns when they fit and switches to transposed layout" | agrees | Human table rendering and structured JSON payloads are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Every operational answer uses lists of rows carrying identity fields" | agrees | Any LG or RIB fix found during AC-3 preserves row-list answers with identity fields. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | Preserves `name` and `address` distinction as amended by the 2026-12-14 row. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "the fourteen core keys at the top level and BGP's path attributes under `attributes`" | agrees | Any `show-rib-under-load` or `task-rib-routes` fix keeps the unified route payload shape. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "The plugin declares it where it registers its pipe filters." | agrees | Default pipe selectors remain plugin-declared. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names a view that command registers" | agrees | View-word rewrites in the dispatcher are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher" | agrees | Dispatcher leftover-word refusal is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "The type belongs to the command's key, so the same key name has a different type on another command" | agrees | Per-command pipe key types are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "The short forms `ipv4`, `ipv6` and `l2vpn` are accepted nowhere and named by no message" | agrees | No BGP family shorthand expansion is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No compatibility aliases for retired command spellings are added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Command/view registration clash checks are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command, below a command that selects that object" | agrees | Child-command name collision warnings are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | `show bgp rib` IP-only selector grammar is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "always refused when the pipeline is built, with a problem, a why and the reordered line as its fix" | agrees | Pre/post pipe ordering checks are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | `show bgp peer` subject structure is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The field holding the configured peer name is `name`, not `peer`, on every peer-row answer" | agrees | Peer-row `name` field and `show bgp` data shape are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the speaker header (the router id, the local AS, the table version, the RIB entries, and the peers configured, established and down) above a compact table" | agrees | `show bgp` summary layout and per-peer views are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the session state name when the session is not established, in lower case" | agrees | `show bgp` summary state-cell format and `routes-received` count are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "the row carries no `peer` field, neither beside `name` nor in its place" | agrees | `show bgp peer` history `name` field is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | Any AC-3 producer fix keeps lowercase kebab-case operational JSON keys. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default key is `name`." | agrees | `show bgp peer` default selector key is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "matching one remote IPv4 or IPv6 address. A peer must match every limit on the line. The default key stays `name`." | agrees | `show bgp peer` `ip` filter key is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001." | agrees | `show bgp peer` `asn` filter key is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name` selects a configured name only. A remote address, list or address pattern belongs to `ip`." | agrees | `show bgp peer` `name` vs `ip` separation is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | Named commit announcement path is untouched. |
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
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in, on loopback too, as MCP does not." | agrees | REST, gRPC, gNMI, and MCP authentication requirements remain untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information` (Path Identifier 0 included) goes to a destination peer on the direct rail" | agrees | Direct-rail ADD-PATH origin routing is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | Dissemination role-graph caching is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot." | agrees | API config session delta-commit behavior is untouched. |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | No YANG module feature ownership or augment structure changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BGP BFD augment leaves change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No BFD client config grammar changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No config session adoption prompt changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin). It does not check whether the earlier session's connection is still open" | agrees | No session adoption identity rules change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission, the one typing the same changes needs" | agrees | No session adoption permission rules change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered for adoption or can be adopted." | agrees | No session adoption origin scope changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | No config editor session verb changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself, on the connection or datagram it receives." | agrees | MCP and LG socket-level `allow-from`/`deny-from` checks stay untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists, and the firewall enforces them" | agrees | No WireGuard or firewall source-list changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Every config leaf where an operator writes addresses or prefixes to match" | agrees | No `policy address-group` reference type changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No empty address-group commit validation changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | No `none` address-list sentinel changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address list is the literal" | agrees | No literal `none` blocking rule validation changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | No `none`-group blocking rule validation changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own" | agrees | No policy group registry or firewall set schema changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | No `cidr`/`dns` address-group leaf naming changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | No mixed empty-group reference validation changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No policy group sub-leaf naming changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | No family-compatibility group checks change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | MCP and LG `allow-from`/`deny-from` prefix precedence stays untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | Service ACL tie-break deny behavior stays untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | Confirmed-commit lockout protection is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | No `policy` root startup pruning behavior changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks before setting any expansion limit" | agrees | No IPsec bypass/discard expansion changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among" | agrees | No address-group source exclusivity rules change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | No `url` address-group transport checks change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | No `invert yes` address-group modifier changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | No `invert yes` empty/none refusal changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit" | agrees | No `dynamic` group inversion refusal changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group`" | agrees | No address-pair-group schema changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Follow Linux `nf_tables` limits matching `dynamic`: single-table scoped" | agrees | No `external` address-group rules change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "firewall rules match unary `policy address-group` definitions via separate `source-address` and `destination-address` terms." | agrees | No unary `policy address-group` firewall matching changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | No new duplicated YANG structures are introduced. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules" | agrees | No `tcp-mss` or `key-chain` leaf names change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address of its packets" | agrees | No outbound `source-address` validation changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on each server, not once for the service" | agrees | No per-server `source-address` placement changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server. It contacts no outside service, a DNS or whois server for example" | agrees | No built-in external server default is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | No IPsec `local-address` validation changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers (Google, Cloudflare and others) and the known whois servers" | agrees | No DNS/whois completion entries change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "also accepts `listener` to send from the listener's binding address without duplicating it" | agrees | No `environment mcp` `source-address listener` or `source-listener` validation changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | No `policy` startup rescue fallback changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | No config printer changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No grouped-list printing changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "is not shown in the view under that context's path" | agrees | No editor validation hint changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No config parser or editor keying changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | No `ze config edit -f` store-name refusal changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | No BGP `connection md5` schema or validation changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | No BGP dynamic-group range overlap checks change. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | No BGP watchdog route startup/commit validation changes. |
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
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing priority order." | agrees | MCP startup readiness only gates MCP's own listener/lister wiring and never alters interface, SSH, or routing startup order. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | Routing protocol startup order by configured `rib distance` is untouched. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH startup and VPP firewall independence are untouched. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | Routing protocol startup stagger is untouched. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | Configuration apply ordering on boot, recovery, and live commits is untouched. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence by `rib distance ebgp` (default 20) when any eBGP peer is configured" | agrees | BGP apply-sequence distance ordering is untouched. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | MCP tool derivation reads existing registered commands without changing operational token positions or `show bgp` paths. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | No BGP EPE or link-state configuration path changes. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it, with nothing to configure." | agrees | No RADIUS/TACACS+ server health tracking or login fallback changes. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`: the ExaBGP plugin and its `ze exabgp` dispatch root are linked only when both tags are set" | agrees | No `ze_exabgp`/`ze_bgp` build-tag dependency or manifest entry changes. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able: it lives in `feature-gates.txt` under its own `ze_<feature>` build tag" | agrees | `ze_mcp` and all other gated features keep their `feature-gates.txt` compile-out tags. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Every registered environment setting automatically exposes a matching GNU `--<kebab>` command-line option derived from its name rather than wiring flags one by one." | agrees | No environment variable or `--mcp` flag precedence changes. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration blocks rather than being placed under `environment { ... }` solely to expose an environment variable" | agrees | No configuration setting is moved into or out of `environment { ... }`. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the first 2026-12-24 row above is superseded: precedence is strictly (1) command-line option, (2) environment variable, (3) configuration" | agrees | `CLI > env > config` precedence and overlap logging are untouched. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable (with its automatic matching command-line option under `CLI > env` precedence, beside existing `ze.config.dir`) selects which configuration file Ze uses by default." | agrees | No bootstrap config-file environment variable or CLI flag changes. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses (resolving them through Ze's own DNS client once available, never via `/etc/resolv.conf`)." | agrees | No syslog buffering or hostname resolution changes. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under `system { log { ... } }` (outside `environment { ... }`), organized by output type" | agrees | No `system { log }` configuration or subsystem naming changes. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "`system { log { syslog { ... } } }` supports multiple syslog hosts (each with its own address or hostname and `source-address`)" | agrees | No multi-host syslog or ExaBGP log compatibility changes. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform: the daemon obtains DNS servers from configured `name-server` entries" | agrees | No DNS resolver source or `resolv.conf` behavior changes. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS" | agrees | No CLI DNS resolution changes. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf` (using `system { name-server ...; }`), not in a separate client-only file" | agrees | No CLI `ze.conf` DNS configuration layout changes. |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "Tab in the value position offers the values that type accepts, enumerated from the registry its check reads and filtered by the typed prefix" | agrees | Command completion and `\| limit` key value enumeration are untouched. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address group: a list fed by DNS names becomes a member source of `policy address-group`" | agrees | No `policy address-group` or DNS member source changes. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups from `<config-dir>/firewall-domain-group.dns.jsonl` into managed `statestore`" | agrees | No address-group change log persistence changes. |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR: the two-digit ISO 8601 week-numbering year, the two-digit ISO week, the ISO weekday D" | agrees | No release version naming changes. |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "R in YY.WW.DR is the build's number within its UTC day, and the day's nightlies (named nightly-YY.WW.DR) and releases share these digits." | agrees | No build numbering changes. |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on, one or several, and Ze refuses the configuration when it names none." | agrees | No image server interface binding changes. |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "Every `policy route` rule must declare an explicit disposition (`accept`, `drop`, or `continue`), separating rule termination (`accept`, `continue`) from optional routing targets (`table`, `next-hop`)" | agrees | No policy-route disposition or firewall action generation changes. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | `collectPaths` sorts child-name traversal in YANG command metadata only; external plugin query-mode validation is untouched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | `collectPaths` sorts child-name traversal in YANG command metadata only; single-process VRF routing plugins are untouched. |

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

**Search evidence:** Searched `internal/component/mcp/`, `cmd/ze/hub/`, `internal/test/cli/`, and `test/plugin/mcp-*.ci` (excluding `*_test.go`) for `methodToolsList|allTools|buildParamMeta|groupCommands|addYANGParams|wait-tool|tools/list`. Positive controls re-confirmed at HEAD on 2026-12-27: `internal/component/mcp/streamable_tools.go` `allTools` (L233) behind `methodToolsList`, `internal/component/mcp/tools.go` `groupCommands` (L172) and `addYANGParams` (L533), `cmd/ze/hub/command_meta.go` `buildParamMeta` (L299), `internal/test/cli/cmd_mcp.go` and `internal/test/cli/cmd_mcp_calls.go` (`wait-tool`, `toolsList`, `toolsOrderStable`), and `test/plugin/mcp-header-mismatch-rejected.ci` (L28) / `test/plugin/mcp-tools-list-deterministic-order.ci`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `mcp:tools/list` | writer | `internal/component/mcp/streamable_tools.go` `allTools`; `internal/component/mcp/tools.go` `groupCommands`, `buildToolDef`, `addYANGParams`; `cmd/ze/hub/command_meta.go` `buildParamMeta` | `streamable_tools.go` dispatches `methodToolsList` via `allTools` -> `groupCommands` -> `addYANGParams`, fed by `buildParamMeta` | Change: canonically sort every map-derived slice (`required`, `byOne`/`byTwo` traversal, parameter lists) and eliminate startup readiness races so `tools/list` emits byte-identical JSON across consecutive calls |
| `mcp:tools/list` | reader | `internal/test/cli/cmd_mcp.go` + `internal/test/cli/cmd_mcp_calls.go` (`wait-tool`, `toolsList`, `toolsOrderStable`); `test/plugin/mcp-tools-list-deterministic-order.ci`; `test/plugin/mcp-header-mismatch-rejected.ci` | The test client sends `methodToolsList` and asserts raw byte stability and tool presence for the `.ci` scripts | Change / preserve: update `mcp-header-mismatch-rejected.ci` to wait on the daemon readiness signal while preserving raw byte-stability and `-32020` mismatch assertions unchanged |
| `mcp:tools/list` | reader | External MCP `2026-07-28` Streamable HTTP clients (outside repository) | `internal/component/mcp/README.md` and `docs/architecture/mcp/overview.md` define the external `2026-07-28` Streamable HTTP client contract | Preserve: wire schema and JSON-RPC envelope stay unchanged; response bytes become deterministically ordered as MCP `2026-07-28` recommends |

### Architectural Verification
- [x] `tools/list` produces byte-identical JSON across 100 consecutive calls under randomized Go map iteration
- [x] `mcp-header-mismatch-rejected.ci` awaits a daemon-emitted readiness signal and passes 3/3 consecutive runs
- [x] All seven named `test/plugin/*.ci` tests pass serially and in the plugin suite, with all LG `.ci` tests kept under `test/plugin/`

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
| `TestBuildParamMetaDeterministic` | `cmd/ze/hub/command_meta_test.go` | AC-1 |
| `TestStreamableToolsListServesExecuteOnFirstCall` | `internal/component/mcp/streamable_test.go` | AC-2 |

### Functional Tests

| Test | AC |
|------|----|
| `test/plugin/mcp-tools-list-deterministic-order.ci` | AC-1 |
| `test/plugin/mcp-header-mismatch-rejected.ci` | AC-2 |
| `test/plugin/lg-graph-lab.ci`, `task-no-extension.ci`, `task-rib-routes.ci`, `show-rib-under-load.ci`, `bmp-lg-disconnect.ci`, `bmp-lg-ingest.ci`, `bmp-lg-bestpath-isolation.ci` | AC-3 |

## Subsystems changed
- `internal/component/config/yang` - canonical child-name iteration order in `collectPaths` so `WireMethodToPaths` alias slices stay deterministic across runs.
- `internal/component/mcp` - canonical ordering of every map-derived collection in `groupCommands`, `sortActions`, `buildToolDef` and `addYANGParams` (the `required` array and the parameter lists); `Streamable.allTools` serves `ze_execute` on the first `tools/list` the listener accepts; and any MCP-task producer defect that reproducing `task-no-extension.ci` or `task-rib-routes.ci` exposes.
- `cmd/ze/hub` - `buildParamMeta` builds its result in canonical order instead of `wireToPaths` and `pathToWire` map order; `startMCPServer` makes the MCP service ready (command lister wired) before it reports the listener, and emits the readiness signal AC-2 names.
- `internal/component/lg` - only a looking-glass producer defect that reproducing `lg-graph-lab.ci`, `show-rib-under-load.ci` or the three `bmp-lg-*.ci` tests exposes, keeping the birdwatcher envelope and keys of `docs/architecture/api/birdwatcher-compat.md`.

The `.ci` tests named in the TDD Test Plan, and a change to the MCP `.ci` runner's `wait-tool` step should the readiness wait need one (`internal/test/cli`, test infrastructure only), carry no bullet here. A reproduced cause that lies in another directory (the `bgp-rib` or BMP plugin) widens this list by its directory before that fix is written.

### Integration Checklist
- [x] `mcp-tools-list-deterministic-order.ci` green 3/3
- [x] `mcp-header-mismatch-rejected.ci` green 3/3 with readiness signal
- [x] All seven `test/plugin/*.ci` tests green under `./le test functional plugin`

### Documentation Update Checklist (BLOCKING)
- [x] `docs/architecture/mcp/overview.md` - confirm deterministic `tools/list` ordering and readiness behavior are accurately described (updated Mount Point and Auto-Generated Tools sections)
- [x] `features/mcp-integration.md` - updated `Defect review` row to close the 2026-08-15 `tools/list` readiness race and note `c902afa801`

### Public Pages (BLOCKING when an operator sees the change)

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/mcp-integration.md`, `features/looking-glass.md` | Updated `features/mcp-integration.md` `Defect review` in Commit A (`c902afa801` closed the 2026-08-15 readiness race); `features/looking-glass.md` untouched and verified accurate | Closure |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/mcp/overview.md`, `docs/guide/mcp/tasks.md`, `docs/guide/looking-glass.md`, `docs/features/mcp-integration.md`, `docs/features/looking-glass.md` | Read and verified accurate against `c902afa801`; `docs/guide/mcp/overview.md` already instructs waiting on `MCP server listening on` | Closure |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/faq/faq.md`, `website/project/index.md` (tied to `internal/component/mcp/tools.go`) | Both read against `c902afa801` and verified accurate (`checked` in news fragment) | Closure |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/nos/management.md` (tied to `internal/component/mcp/tools.go`); `docs/comparison.md`, `website/compare/nos.md`, `website/compare/nos/services.md` | Read and verified accurate (`checked` in news fragment) | Closure |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | Follows `docs/guide/mcp/overview.md`, `docs/guide/looking-glass.md`, `docs/features/` | Syncs from `docs/` via wiki sync (`../wiki` unreadable from sandbox; listed in Owed commands/report) | wiki sync |

## Design presentation

### What changes
- Canonically sorts all map-derived slices in MCP tool generation (`groupCommands`, `buildToolDef`, `addYANGParams` in `internal/component/mcp`; `buildParamMeta` in `cmd/ze/hub`) and eliminates startup race windows between MCP listener bind and `tools/list` readiness (`startMCPServer` in `cmd/ze/hub`, and `test/plugin/mcp-header-mismatch-rejected.ci`).
- Diagnoses and repairs any remaining failures across the seven named `test/plugin/*.ci` tests (keeping all LG `.ci` tests under `test/plugin/`).

### Before and after
- **Before:** `mcp-tools-list-deterministic-order.ci` diverged on repeated `tools/list` bytes; `mcp-header-mismatch-rejected.ci` raced `wait-tool ze_execute` during daemon startup; seven `test/plugin` LG/BMP/RIB tests were recorded red without confirmed fixes.
- **After:** `tools/list` is byte-stable across repeated calls; MCP startup readiness is explicit and race-free; all nine functional `.ci` tests pass cleanly.

### Alternatives set aside
- **Extending the `wait-tool` timeout in `mcp-header-mismatch-rejected.ci` without fixing the readiness race:** Rejected under `ai/rules/testing.md` (assert on state/readiness rather than arbitrary time).
- **Moving LG `.ci` tests to `test/web/`:** Rejected per `internal/component/lg/README.md` (`test/plugin/*.ci` owns LG HTTP tests driving real `bgp-rib`).

### Documents departed from
None.

### Choices for Thomas
none

## Implementation Steps
1. Reproduce `mcp-tools-list-deterministic-order.ci`, `mcp-header-mismatch-rejected.ci`, and the seven named `test/plugin/*.ci` tests at HEAD (recording exact red outputs or confirming which already pass).
2. Write unit tests `TestToolsListByteIdenticalAcrossMapOrders` and `TestStreamableToolsListServesExecuteOnFirstCall`, then fix canonical ordering in `groupCommands`, `buildToolDef`, `addYANGParams` and `buildParamMeta`, and startup readiness in `startMCPServer` + `mcp-header-mismatch-rejected.ci`.
3. Fix each reproduced producer defect behind any still-red test among the seven `test/plugin/*.ci` tests.
4. Verify all unit tests and all nine `.ci` tests pass cleanly and mark the four owned journal rows `fixed:` in `plan/journal/`.

## Critical Review Checklist

| Done | Check | What to verify for this spec |
|------|-------|------------------------------|
| [x] | Completeness (AC-1..AC-3) | Every AC-1..AC-3 requirement has a producer fix at `file:line` or a recorded green run at HEAD |
| [x] | Byte determinism (`tools/list`) | Every map-derived slice in `buildParamMeta`, `groupCommands`, `addYANGParams`, and `buildToolDef` is canonically sorted; `TestToolsListByteIdenticalAcrossMapOrders` tests randomized map/input order across 100 calls |
| [x] | Startup readiness (`startMCPServer`) | Command lister and `Streamable` are wired before binding/announcing MCP readiness; `ze start` never exits or blocks essential services if MCP fails to bind or load TLS |
| [x] | Test integrity (AC-2, AC-3) | No `.ci` assertion was weakened or deleted; any fixture expectation update has a recorded `ze-test-judge` approval |
| [x] | Looking-glass contract (`birdwatcher-compat.md`) | Any AC-3 looking-glass fix preserves `/api/looking-glass/` `snake_case` keys, JSend envelopes, and `test/plugin/` placement |

## Deliverables Checklist

| Done | Deliverable | Verification method |
|------|-------------|---------------------|
| [x] | Canonical MCP metadata & tool schema ordering | `go test -race -run TestToolsListByteIdenticalAcrossMapOrders ./internal/component/mcp/...` |
| [x] | Deterministic MCP `tools/list` functional proof | `./le test mcp-tools-list-deterministic-order` (3/3 consecutive passes) |
| [x] | Deterministic MCP startup readiness & header check | `go test -race -run TestStreamableToolsListServesExecuteOnFirstCall ./internal/component/mcp/...` and `./le test mcp-header-mismatch-rejected` (3/3 passes) |
| [x] | Seven `test/plugin/*.ci` LG/BMP/RIB tests green | `./le test functional plugin` covering all seven named `.ci` files |
| [x] | Journal bookkeeping | Four owned rows in `plan/journal/` marked `fixed:` before closure |

## Security Review Checklist

| Done | Check | What to look for |
|------|-------|------------------|
| [x] | Header validation fail-closed (`-32020`) | `Mcp-Method`, `Mcp-Name`, and `MCP-Protocol-Version` mismatches still reject with HTTP 400 / JSON-RPC `-32020` before dispatch and never reflect unvalidated header values |
| [x] | Mandatory MCP & LG authentication | MCP `tools/list` readiness and any AC-3 LG fixes keep auth required (`auth-mode none` stays absent on MCP; LG keeps configured `auth-mode` and RBAC dispatch) |
| [x] | Error and schema integrity | `Streamable.allTools` still returns an error (never a partial tool list missing `ze_execute` or generated tools) when command metadata or schema encoding fails |
| [x] | Non-fatal service isolation | MCP startup failure continues returning `nil` handle with warning without exposing half-bound listeners or blocking `ze start` |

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

- [x] Code review clean (`/ze-review`)
- [x] Spec compliance verified (`/ze-review-spec`)
- [x] All four owned journal rows marked `fixed:` in `plan/journal/`

## Checklist

### TDD
- [x] Tests written
- [x] Tests FAIL (red recorded per AC)
- [x] Tests PASS
- [x] Scoped runs: `./le test unit pkg path ./internal/component/mcp/`, `./le test unit pkg path ./cmd/ze/hub/ run "TestBuildParamMeta|TestBuildCommandMeta|TestServicesBindAfterCommandRegistryFreeze"`, `./le test unit pkg path ./internal/component/config/yang/ run "TestCommand|TestWireMethod|TestBuildCommand"`, `./le test bgp plugin -v -p 1 -c 3 mcp-tools-list-deterministic-order mcp-header-mismatch-rejected`, `./le test bgp plugin -v -p 1 bmp-lg-bestpath-isolation bmp-lg-disconnect bmp-lg-ingest show-rib-under-load task-no-extension task-rib-routes`, `./le test qemu ci test test/plugin/lg-graph-lab.ci`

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

---

## Implementation Summary

### What Was Implemented
- `c902afa801` (`internal/component/config/yang/command.go:collectPaths`): iterates `node.Children` in sorted key order (`slices.Sorted(maps.Keys(node.Children))`) so `WireMethodToPaths` alias slices stay deterministic across runs.
- `c902afa801` (`cmd/ze/hub/command_meta.go:buildParamMeta`): iterates `wireToPaths` in sorted key order, sorts a cloned `paths` slice before assigning `pathToWire`, and iterates `pathToWire` in sorted key order while preserving YANG AST leaf declaration order within each command's `params` slice.
- `c902afa801` (`internal/component/mcp/tools.go:groupCommands,sortActions,addYANGParams`): iterates `byOne` and `byTwo` in sorted key order, sorts `groups` with `slices.SortStableFunc`, breaks ties in `sortActions` by `a.full`, and sorts `requiredParams` via `slices.Sort` while `buildToolDef` keeps `"action"` first in multi-action `required` lists.
- `c902afa801` (`test/plugin/mcp-header-mismatch-rejected.ci`, `cmd=background:seq=1`): added `:ready=MCP server listening on` to the `ze --mcp` line matching `cmd/ze/hub/service_mcp.go:startMCPServer` emission after `WaitForStartupComplete` + `NewStreamable` + bind, without altering `wait-tool ze_execute` or any assertion.
- `c902afa801` (unit tests): added `TestBuildParamMetaDeterministic` (`cmd/ze/hub/command_meta_test.go`), `TestToolsListByteIdenticalAcrossMapOrders` (`internal/component/mcp/tools_determinism_test.go`), and `TestStreamableToolsListServesExecuteOnFirstCall` (`internal/component/mcp/streamable_test.go`).
- Closure updates (Commit A): updated `features/mcp-integration.md` (`Defect review` row), cleared stale spec path citers in `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`, `plan/release/fixes/spec-daemon-runtime-one-off-defects-1-core.md`, and `plan/records/release-user-defects-by-impact.md`, marked all four owned rows `fixed:` in `plan/journal/{output-not-byte-stable,test-against-broken-path,unwired-feature}.md`, and added `website/changes/fragments/daemon-runtime-one-off-defects-5-api-surfaces.md`.

### Bugs Found/Fixed
- Stale `features/mcp-integration.md` `Defect review` row still stated `tools/list readiness race fails mcp-header-mismatch-rejected.ci, unfixed` after `c902afa801` landed; repaired in Commit A and recorded in the Mistake Log below.

### Documentation Updates
- `docs/architecture/mcp/overview.md` (`Mount Point`, `Auto-Generated Tools`): updated in `c902afa801` with `<!-- source: ... -->` anchors for `startMCPServer`, `collectPaths`, `buildParamMeta`, `groupCommands`, `sortActions`, and `addYANGParams`; `./le doc ste check` passed (`OK -- no habit grew in 1 changed document(s)`).
- `features/mcp-integration.md` (`Defect review`): updated in Commit A to close the 2026-08-15 `tools/list` readiness race and cite `c902afa801`.
- `./le doc check all`: verified zero stale references or symbol anchor errors in any MCP/LG doc (checked 8262 code paths, 1076 packages, 535 website source links; 15 pre-existing unrelated anchor issues and 1 unrelated `catalog.go` row mismatch for `show fleet audit` remain outside this spec).
- Public pages (`docreach` / `git grep` over `docs/`, `features/`, `website/`): `docs/features/mcp-integration.md`, `website/compare/nos/management.md`, `website/faq/faq.md`, and `website/project/index.md` read against `c902afa801` and verified accurate (`checked` in news fragment). `./le doc pages list` failed inside sandbox on `stat .../wiki/.git: operation not permitted` and is listed under `Owed commands` for main-thread verification.
- Wiki pages behind until next wiki sync: pages following `docs/features/mcp-integration.md` and `docs/guide/mcp/overview.md` (unverified from sandbox due to `../wiki` sandbox boundary).

### Deviations from Plan
- All seven `test/plugin/*.ci` tests named in AC-3 (`lg-graph-lab`, `task-no-extension`, `task-rib-routes`, `show-rib-under-load`, `bmp-lg-disconnect`, `bmp-lg-ingest`, `bmp-lg-bestpath-isolation`) passed as-is at HEAD (`c902afa801` / `16476a1bf5` verification on `Rex Claude`), confirming earlier repairs (`b1eba99cf9`, `b243c9221b`, `ba35271b64`) already resolved their root causes with zero new code edits required in `internal/component/lg/`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 2-3 updated `docs/architecture/mcp/overview.md` but left `features/mcp-integration.md` `Defect review` stating the 2026-08-15 `tools/list` readiness race was `unfixed` | `c902afa801` fixed the readiness race in `mcp-header-mismatch-rejected.ci` and `features/mcp-integration.md` needed its `Defect review` row reconciled | Step 4 documentation and public-page audit during `/ze-close` | Repaired `features/mcp-integration.md` in Commit A before closing |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Req 1: MCP `tools/list` byte-for-byte determinism (`output-not-byte-stable`, 2026-08-10) | Done | `internal/component/config/yang/command.go:collectPaths`, `cmd/ze/hub/command_meta.go:buildParamMeta`, `internal/component/mcp/tools.go:groupCommands,sortActions,addYANGParams` | Sorted map keys and derived slices while keeping AST leaf order and `"action"` first |
| Req 2: MCP `tools/list` readiness race (`unwired-feature`, 2026-08-15 x2) | Done | `cmd/ze/hub/service_mcp.go:startMCPServer`, `test/plugin/mcp-header-mismatch-rejected.ci` (`cmd=background:seq=1`) | Awaits `:ready=MCP server listening on` emitted after `WaitForStartupComplete` -> `NewStreamable` -> bind |
| Req 3: Seven `test/plugin` LG/BMP/RIB functional tests (`test-against-broken-path`, 2026-08-23) | Done | `test/plugin/{lg-graph-lab,task-no-extension,task-rib-routes,show-rib-under-load,bmp-lg-disconnect,bmp-lg-ingest,bmp-lg-bestpath-isolation}.ci` | All 7 verified green on Linux `Rex Claude`; LG `.ci` tests remain in `test/plugin/` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestToolsListByteIdenticalAcrossMapOrders`, `TestBuildParamMetaDeterministic`, `./le test bgp plugin -v -p 1 -c 3 mcp-tools-list-deterministic-order` | 100-call unit HTTP byte equality + 50-run metadata check + 3/3 Linux `.ci` PASS (`1042`, 946ms-971ms) |
| AC-2 | Done | `TestStreamableToolsListServesExecuteOnFirstCall`, `./le test bgp plugin -v -p 1 -c 3 mcp-header-mismatch-rejected` | First `tools/list` serves `ze_execute`; `-32020` rejections preserved; 3/3 Linux `.ci` PASS (`1025`, 736ms-1.2s) |
| AC-3 | Done | `./le test bgp plugin -v -p 1 bmp-lg-bestpath-isolation bmp-lg-disconnect bmp-lg-ingest show-rib-under-load task-no-extension task-rib-routes` + `./le test qemu ci test test/plugin/lg-graph-lab.ci` | 6/6 PASS (`15.4s`) + QEMU `942 lg-graph-lab` PASS (`9.0s`, `ALL PHASES PASSED`) |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestToolsListByteIdenticalAcrossMapOrders` | Done | `internal/component/mcp/tools_determinism_test.go`, `TestToolsListByteIdenticalAcrossMapOrders` | 100 consecutive `tools/list` calls byte-identical under shuffled inputs |
| `TestBuildParamMetaDeterministic` | Done | `cmd/ze/hub/command_meta_test.go`, `TestBuildParamMetaDeterministic` | 50 consecutive `WireMethodToPaths` + `buildParamMeta` calls preserving AST leaf order |
| `TestStreamableToolsListServesExecuteOnFirstCall` | Done | `internal/component/mcp/streamable_test.go`, `TestStreamableToolsListServesExecuteOnFirstCall` | First `tools/list` serves `ze_execute` + 3 `-32020` mismatch subtests |
| `test/plugin/mcp-tools-list-deterministic-order.ci` | Done | `test/plugin/mcp-tools-list-deterministic-order.ci` | 3/3 PASS on Linux `Rex Claude` |
| `test/plugin/mcp-header-mismatch-rejected.ci` | Done | `test/plugin/mcp-header-mismatch-rejected.ci` | 3/3 PASS on Linux `Rex Claude` |
| Seven `test/plugin/*.ci` LG/BMP/RIB tests | Done | `test/plugin/{lg-graph-lab,task-no-extension,task-rib-routes,show-rib-under-load,bmp-lg-disconnect,bmp-lg-ingest,bmp-lg-bestpath-isolation}.ci` | 6/6 plugin + 1/1 QEMU PASS on Linux `Rex Claude` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/config/yang/command.go` | Done | `collectPaths` sorts `node.Children` keys (`c902afa801`) |
| `cmd/ze/hub/command_meta.go` | Done | `buildParamMeta` sorts `wireToPaths`/`pathToWire` iteration (`c902afa801`) |
| `cmd/ze/hub/command_meta_test.go` | Done | `TestBuildParamMetaDeterministic` (`c902afa801`) |
| `internal/component/mcp/tools.go` | Done | `groupCommands`, `sortActions`, `addYANGParams` sorted (`c902afa801`) |
| `internal/component/mcp/tools_determinism_test.go` | Done | `TestToolsListByteIdenticalAcrossMapOrders` (`c902afa801`) |
| `internal/component/mcp/streamable_test.go` | Done | `TestStreamableToolsListServesExecuteOnFirstCall` (`c902afa801`) |
| `test/plugin/mcp-header-mismatch-rejected.ci` | Done | Added `:ready=MCP server listening on` (`c902afa801`) |
| `docs/architecture/mcp/overview.md` | Done | Updated `Mount Point` and `Auto-Generated Tools` (`c902afa801`) |
| `features/mcp-integration.md` | Done | Updated `Defect review` row (Commit A) |
| `website/changes/fragments/daemon-runtime-one-off-defects-5-api-surfaces.md` | Done | Added closure news fragment (Commit A) |

### Audit Summary
- **Total items:** 10 requirements/ACs/tests/files groups
- **Done:** 10
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Goal 1: Byte-identical MCP `tools/list` JSON across repeated calls (`output-not-byte-stable`, 2026-08-10) | Unit + functional test | `TestToolsListByteIdenticalAcrossMapOrders` (`internal/component/mcp/` unit suite PASS), `TestBuildParamMetaDeterministic` (`cmd/ze/hub/` PASS), and `./le test bgp plugin -v -p 1 -c 3 mcp-tools-list-deterministic-order` on `Rex Claude`: `3/3` PASS (`1042`, `946ms-971ms`) |
| Goal 2: Race-free MCP startup readiness for `wait-tool ze_execute` (`unwired-feature`, 2026-08-15 x2) | Unit + functional test | `TestStreamableToolsListServesExecuteOnFirstCall` (`internal/component/mcp/` PASS) and `./le test bgp plugin -v -p 1 -c 3 mcp-header-mismatch-rejected` on `Rex Claude`: `3/3` PASS (`1025`, `736ms-1.2s`) with all four `-32020` probes + `ze_execute` control intact |
| Goal 3: Verify/repair the seven `test/plugin` LG/BMP/RIB tests (`test-against-broken-path`, 2026-08-23) | Functional + QEMU guest test | `./le test bgp plugin -v -p 1 bmp-lg-bestpath-isolation bmp-lg-disconnect bmp-lg-ingest show-rib-under-load task-no-extension task-rib-routes` on `Rex Claude`: `6/6` PASS (`15.4s`); `./le test qemu ci test test/plugin/lg-graph-lab.ci` on `Rex Claude`: `PASS` (`942 lg-graph-lab 9.0s`, `ALL PHASES PASSED`) |

## Work Not Done

Sibling runtime defects routed from `plan/release/fixes/spec-daemon-runtime-one-off-defects.md` live in Children 1 through 4 and 6:
| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Core logging, Loc-RIB metrics, `textbuf`, and `resolve.StoreDir` defects | Routed to Child 1 in the umbrella split | `plan/release/fixes/spec-daemon-runtime-one-off-defects-1-core.md` |
| `TreeFromPluginMap` unordered multi-entry list defect | Routed to Child 2 in the umbrella split | `plan/release/fixes/spec-daemon-runtime-one-off-defects-2-config-plugin-map.md` |
| Plugin dispatch error preservation, SDK goroutines, `Completable` RPC, `ipc.Authenticate` removal | Routed to Child 3 in the umbrella split | `plan/release/fixes/spec-daemon-runtime-one-off-defects-3-plugin-infra.md` |
| Hub `ze.mcp.enabled`, managed `readLine`, SIGHUP queueing, `ServesClient` data RPC readiness | Routed to Child 4 in the umbrella split | `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` |
| `provision` iPXE 28-byte placeholder refusal | Routed to Child 6 in the umbrella split | `plan/release/fixes/spec-daemon-runtime-one-off-defects-6-provision-ipxe.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/daemon-runtime-one-off-defects-5-api-surfaces-7ac6227b-0a8b-4039-926e-a224b10d7773.md` |
| `./le spec review check` | `review_gate: OK (7 code files, clean, hashes match tmp/review/daemon-runtime-one-off-defects-5-api-surfaces-7ac6227b-0a8b-4039-926e-a224b10d7773.md)` |
| Rounds | 1 |
| Reviewer lenses used | `logic+wiring+style`, `security+edge-cases`, `docs+design-documents`, `spec-completeness` (independent `/ze-close` pass over `c902afa801` + working tree) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | `Defect review` row still said 2026-08-15 `tools/list` readiness race fails `mcp-header-mismatch-rejected.ci`, `unfixed` | `features/mcp-integration.md`, `Defect review` | Updated `Defect review` in Commit A to cite `c902afa801` and closed race |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/{mcp-tools-list-deterministic-order,mcp-header-mismatch-rejected,lg-graph-lab,task-no-extension,task-rib-routes,show-rib-under-load,bmp-lg-disconnect,bmp-lg-ingest,bmp-lg-bestpath-isolation}.ci` | Yes | `ls -la` verified all 9 `.ci` files present in `test/plugin/` |
| `website/changes/fragments/daemon-runtime-one-off-defects-5-api-surfaces.md` | Yes | Written and verified in Commit A |
| `tmp/review/daemon-runtime-one-off-defects-5-api-surfaces-7ac6227b-0a8b-4039-926e-a224b10d7773.md` | Yes | `./le spec review record` + `./le spec review check` verified 17 files, 7 code files clean |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Sorted map keys & required slice produce byte-identical `tools/list` | Inspected `collectPaths`, `buildParamMeta`, `groupCommands`, `sortActions`, `addYANGParams`; `TestToolsListByteIdenticalAcrossMapOrders` + `TestBuildParamMetaDeterministic` + `3/3` Linux `.ci` PASS (`1042`) |
| AC-2 | Explicit MCP readiness line before `wait-tool ze_execute` | Inspected `service_mcp.go:startMCPServer` + `mcp-header-mismatch-rejected.ci` `cmd=background:seq=1`; `TestStreamableToolsListServesExecuteOnFirstCall` + `3/3` Linux `.ci` PASS (`1025`) |
| AC-3 | Seven `test/plugin/*.ci` tests green without weakening | `./le test weakened check base origin/main` clean (174 files); Linux `Rex Claude` `6/6` plugin PASS (`15.4s`) + QEMU `lg-graph-lab` PASS (`9.0s`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `POST /mcp` (`tools/list` x8) -> `Streamable.allTools` -> `groupCommands` / `buildParamMeta` | `test/plugin/mcp-tools-list-deterministic-order.ci` | Yes — verified `tools-order-stable 8` asserts raw JSON byte digest stability; 3/3 PASS |
| `ze --mcp $PORT` -> `startMCPServer` (`MCP server listening on`) -> `wait-tool ze_execute` -> `-32020` probes | `test/plugin/mcp-header-mismatch-rejected.ci` | Yes — verified `:ready=MCP server listening on` gates `seq=2` `le test mcp`; 3/3 PASS |
| Looking Glass + BMP + RIB + MCP Tasks end-to-end | `test/plugin/{lg-graph-lab,task-no-extension,task-rib-routes,show-rib-under-load,bmp-lg-disconnect,bmp-lg-ingest,bmp-lg-bestpath-isolation}.ci` | Yes — verified all 7 `.ci` files present in `test/plugin/` and green on Linux `Rex Claude` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 (`tools/list` divergence cause) | confirmed | Divergence stemmed from unsorted map iteration across `collectPaths`, `buildParamMeta`, `groupCommands`, `sortActions`, and `requiredParams` in `addYANGParams`; fixed in `c902afa801` |
| A-2 (seven `test/plugin/*.ci` status at HEAD) | confirmed | All 7 passed at HEAD (`6/6` via `./le test bgp plugin -v -p 1` in `15.4s` + `lg-graph-lab.ci` PASS `9.0s` in QEMU) due to earlier `b1eba99cf9`, `b243c9221b`, `ba35271b64` fixes |
| A-3 (`wait-tool ze_execute` startup failure) | confirmed | Startup race before `MCP server listening on`; awaiting `:ready=MCP server listening on` in `mcp-header-mismatch-rejected.ci` resolved the race cleanly (`3/3` PASS, `736ms-1.2s`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/mcp/overview.md` (`Mount Point`, `Auto-Generated Tools`) | Anchored to `startMCPServer`, `collectPaths`, `buildParamMeta`, `groupCommands`, `sortActions`, `addYANGParams`; `./le doc ste check` OK; `./le doc check all` 0 MCP/LG anchor errors | Yes |
| `features/mcp-integration.md` (`Defect review`) | Updated `Defect review` row in Commit A to close the 2026-08-15 readiness race (`c902afa801`) | Yes |
| Tied public pages (`docs/features/mcp-integration.md`, `website/compare/nos/management.md`, `website/faq/faq.md`, `website/project/index.md`) | Read all 4 pages against `c902afa801`; all remain accurate (`checked` in news fragment) | Yes |
