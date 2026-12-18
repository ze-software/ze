# Spec: show-rib-12-bgp-product-senders

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | api-web |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers` (provider registry, `show rib <p>` sugar), `spec-show-rib-2-plugin-declaration` (canonical-line authorization, provider dispatch), `spec-show-rib-3-sysrib` (`show rib`, its shared keys and views, envelope rules E-1..E-5). Lands in one implementation commit with `spec-show-rib-4-bgp-commands` (the `bgp` provider, the deletion of `show bgp rib` and `\| sent`), `spec-show-rib-5-bgp-rib` (the rows), `spec-show-rib-6-bmp` (the `bmp` provider), `spec-show-rib-11-bgp-received`, `spec-show-rib-13-bgp-tooling-senders` and `spec-show-rib-14-bgp-example-rename` (A-1). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | 3 of 3 (closure ready) |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 12 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. The main session split it off child 4 (`spec-show-rib-4-bgp-commands`) on 2026-12-15, because one spec could not carry the reading every sender directory of `show bgp rib` owes. Child 4 deletes `show bgp rib`, `show bgp rib rpf` and the `| sent` view; this child converts, in the same implementation commit, every product surface outside BGP's own packages that sends, shows or names those spellings: the Looking Glass (its BGP route endpoints and pages, and its BMP route endpoint `cmdRIBBMPPeer`, which child 6's D-5 assigns here), the REST server's RIB routes, the MCP server's `ze_execute` description and comments, the flowspec-firewall's table reference, and the example names in the unit tests of `api`, `api/rest`, `api/grpc` and `mcp`, with the functional tests of these surfaces and the page sentences that state what they send. Code senders send the canonical `show rib | limit protocol <p> ...` line with every `| limit` before every view (child 4 D-3); texts an operator reads show the sugar `show rib bgp ...`. The rows these surfaces read are reshaped by child 5, which converts the Looking Glass's row readers (`best-path`, `best-peer`, the top-level row keys) itself (its AC-9); this child converts only what each surface sends and names. Two rulings since the approval bind it. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed, as quoted in Depends): no surface keeps, translates or names a deleted spelling. Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no authorization-profile migration is owed for the lines these surfaces dispatch.

| Surface | Sends or names today | After this child |
|---------|----------------------|------------------|
| Looking Glass, routes learned from a peer (API `routes/protocol`, `routes/peer`, `routes/count/protocol`; UI peer page rows, histogram, download) | `show bgp rib \| received \| limit peer <a>` [`\| count`, `\| histogram`] | `show rib \| limit protocol bgp \| limit peer <a> \| received` [`\| count`, `\| histogram`] |
| Looking Glass, routes sent to a peer (API `routes/export`, UI sent count) | `show bgp rib \| sent \| limit peer <a>` [`\| count`] | `show rib \| limit protocol bgp \| limit peer <a> \| advertised` [`\| count`] |
| Looking Glass, prefix search, route detail, graph | `show bgp rib \| received \| limit exact <p>` or `\| limit covering <a>`, then `\| limit path <run>` when given | `show rib \| limit protocol bgp \| limit exact <p>` (or `covering`) [`\| limit path <run>`] `\| received` |
| Looking Glass, best-path table of a family | `show bgp rib \| best \| limit family <f>` | `show rib \| limit protocol bgp \| limit family <f> \| best` |
| Looking Glass, BMP routes of one monitored peer (`routes/bmp/{name}`, `cmdRIBBMPPeer`) | `show bgp rib \| limit protocol bmp \| limit peer <name>` | `show rib \| limit protocol bmp \| limit peer <name>` |
| REST `GET /api/v1/rib/{family}` and `/best` | `show bgp rib \| limit family <f>` (no scope, so `bgp-rib` answers `sent-received`), `show bgp rib \| best \| limit family <f>` | `show rib \| limit protocol bgp \| limit family <f> \| sent-received` (D-7), and `show rib \| limit protocol bgp \| limit family <f> \| best` |
| flowspec-firewall table reference (`TableControl.Command`) | `show bgp rib \| best \| limit family ipv4/flow` | `show rib bgp \| limit family ipv4/flow \| best` |
| MCP `ze_execute` command description | example `'show bgp rib'` | example `'show rib bgp'` |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`.
  -> Constraint: a command is declared once and reaches every interface; adding a command to one interface by hand is the defect ("One schema, one command registry, every interface").
- [ ] `internal/component/lg/README.md`, `docs/architecture/web-interface.md` (primary design document of `lg`), "Looking Glass", "LG Data Access", and its Design decisions.
  -> Constraint: all BGP data is queried through `CommandDispatcher` under the request's identity, and the dispatcher evaluates the caller's RBAC profile (D-4 of that page; the 2026-11-24 row).
- [ ] `internal/component/api/README.md`, `docs/architecture/api/architecture.md` (primary design document of `api`, `api/rest`, `api/grpc`), "REST convenience routes".
  -> Constraint: the REST convenience routes dispatch fixed command strings through `APIEngine.Execute`; any command rename updates those handlers and passes `./le cli dispatch check`.
- [ ] `internal/component/mcp/README.md`, `docs/architecture/mcp/overview.md`, "Auto-Generated Tools".
  -> Constraint: tools are derived from the command registry at every `tools/list`; a derived tool takes the reserved `pipe` argument.
- [ ] `internal/plugins/flowspec-firewall/README.md`, `docs/architecture/firewall/README.md`.
  -> Constraint: a producer reserves its table names from `init()`, naming what decides the table's rules.
- [ ] `docs/architecture/api/commands.md`, Design decisions.
  -> Constraint: `| limit` is pre-processing before an answer-replacing view (2026-12-12).
  -> Constraint: no backward compatibility to earlier command spellings (2026-12-13).
- [ ] `plan/release/features/spec-show-rib-4-bgp-commands.md` - D-3 (canonical code senders, `| limit` before views), the `bgp` provider's keys and views (AC-2, AC-3), the deletion of `| sent` (AC-4).
- [ ] `plan/release/features/spec-show-rib-6-bmp.md` - D-5 (the Looking Glass BMP endpoint is this child's), the `bmp` provider's `| limit peer` (user story 1).
- [ ] `plan/release/features/spec-show-rib-5-bgp-rib.md` - AC-9 (the Looking Glass row readers are child 5's).

**Key insights:**
- Every line these surfaces dispatch is built from a few constants and builders (`cmdRIB*`, `pipePeer`, `pipeCount`, `pipeHistogram`, `prefixLookup.appendTo` in the Looking Glass, one handler in REST), so the conversion is the constants and the order the builders append in, not new logic.
- The views `received`, `advertised`, `sent-received`, `best` and the keys `peer`, `exact`, `covering`, `path`, `family` are the `bgp` provider's or `show rib`'s shared ones (child 4 AC-2, AC-3), and `peer` is the `bmp` provider's (child 6), so every converted line names only keys and views its provider declares.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/lg/handler_api.go` - constants `cmdRIBReceived` (`show bgp rib | received`), `cmdRIBSent` (`show bgp rib | sent`), `cmdRIBBestFamily` (`show bgp rib | best | limit family `), `cmdRIBBMPPeer` (`show bgp rib | limit protocol bmp | limit peer `), `pipePeer` (` | limit peer `), `pipeCount`, `pipeHistogram`; `serveRoutesForPeer`, the export handler and `handleAPIRoutesCount` append `pipePeer` and an address after the scope constant, so the scope view precedes the `| limit`; the best-table handler writes the family after `cmdRIBBestFamily`; `handleAPIBMPRoutes` checks the name with `isValidBMPPeerKey` and writes it after `cmdRIBBMPPeer`. The block comment above the constants states that with no scope the plugin answers `sent-received`.
- [ ] `internal/component/lg/handler_ui.go` - the search builds `cmdRIBReceived`, then the prefix lookup, then `| limit path <run>`; `handleUIPeerRoutes` asks `cmdRIBReceived` with `| limit peer` and `| histogram`, the sent count `cmdRIBSent` with `| limit peer` and `| count` (a refused count is shown as unknown, never 0), the route rows `cmdRIBReceived` with `| limit peer`; `handleUIPeerDownload` the same received line.
- [ ] `internal/component/lg/prefix_lookup.go` - `prefixLookup.appendTo` writes ` | limit <exact|covering> <value>` after the scope operation; `receivedCommand` writes `cmdRIBReceived` then the lookup; the value is only text `net/netip` wrote.
- [ ] `internal/component/lg` tests naming the lines: `handler_api_dispatch_test.go`, `handler_api_test.go`, `handler_ui_test.go`, `handler_ui_refusal_test.go`, `prefix_lookup_test.go`, `graph_test.go`, `graph_trace_mode_test.go`, `graph_trace_test.go`, `received_sent_test.go`, `routes_table_test.go`, `extract_routes_test.go`, `handler_api_pagination_test.go`, `validate_test.go`, `server_test.go` (`mockDispatch` matches `show bgp rib` prefixes), `ribfake_test.go` (a test double that splits a `show bgp rib` line the way the engine does and refuses a positional word after `show bgp rib`). Found by `git grep -n 'show bgp rib' -- internal/component/lg`.
- [ ] `internal/component/api/rest/server.go` - `handleRIB` writes `show bgp rib | best | limit family ` for a path ending `/best`, else `show bgp rib | limit family `, then the family by `command.WriteInvocationValue` after `validatePathSegment`, and executes it as `callerIdentity(r)`; `api.ErrUnauthorized` answers 403.
- [ ] `internal/component/api/rest/server_test.go`, `internal/component/api/engine_test.go`, `internal/component/api/schema_test.go`, `internal/component/api/grpc/convert_test.go` - synthetic command registries naming `show bgp rib` and `show bgp rib status`, and the expected lines of the RIB routes; `internal/component/api/schema.go` `operationID` comment (example `"show bgp rib" -> "showBgpRib"`) and `internal/component/api/types.go` `CommandMeta.Name` comment (example `show bgp rib rpf`).
- [ ] `internal/component/mcp/tools.go` - the `ze_execute` command property description `The ze command to execute (e.g., 'show bgp', 'show bgp rib').`; `CommandInfo.Name`, `toolGroup.prefix`, `groupCommands` and `toolName` comments using `show bgp rib` and `show bgp rib rpf` as examples. Tests `tools_test.go`, `tools_determinism_test.go`, `apps_test.go`, `bearer_test.go` use synthetic names `show bgp rib`, `show bgp rib status`, `show bgp rib best`, `show bgp rib best status`, `show bgp rib dump`, and `ze_execute` lines `show bgp rib`, `show bgp rib | count`, `show bgp rib | save /tmp/x`.
- [ ] `internal/plugins/flowspec-firewall/register_tables.go` - `init` reserves the flowspec table with `TableControl.Command` `show bgp rib | best | limit family ipv4/flow`; `internal/component/firewall/reservation.go` `TableControl.Command` is "the exact command that shows that state", read by `TableControlOf` for a message about one of the table's rules, and `MustReserveTableNames` panics on an empty field.

**Behavior to preserve:**
- Every Looking Glass endpoint and page, every REST RIB route and the MCP tools answer the routes they answer today (row shape: child 5); each value is validated before it is written into a line.
- Each surface dispatches under the caller's identity, so authorization judges the line it sends (child 2 judges the canonical line).
- MCP tools and REST/gRPC command lists stay derived from the registry: no surface learns `show rib bgp` by hand.
- The REST `/api/v1/rib/{family}` route keeps its documented answer, the routes received from and sent to the peers of that family (`docs/guide/api.md`, "Convenience routes", maps it to the unscoped `show bgp rib | limit family {family}`, whose answer is `bgp-rib`'s `sent-received` scope, `scopeSentReceived` in `rib_pipeline.go`), by naming that scope (D-7).

**Behavior to change:**
- A BGP line with no scope view answers BGP's `received` routes, the default the approved design sets (D-7); no sender in this child's scope relies on the old unscoped default after the conversion.
- Every dispatched line is the canonical `show rib | limit protocol bgp ...` (or `bmp`), every `| limit` before every view, a terminal (`| count`, `| histogram`) last.
- The Looking Glass reads the routes sent to a peer with `| advertised`, since `| sent` is deleted (child 4 AC-4).
- The texts an operator reads name `show rib bgp ...`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Looking Glass command constants and builders | `internal/component/lg/handler_api.go` `cmdRIBReceived`, `cmdRIBSent`, `cmdRIBBestFamily`, `cmdRIBBMPPeer`, `pipePeer`, `pipeCount`, `pipeHistogram`; `prefix_lookup.go` `prefixLookup.appendTo`, `receivedCommand`; the `textbuf.Buffer` builders in `handler_api.go` and `handler_ui.go` | Build every line the Looking Glass dispatches | Converted: one canonical prefix per provider, the `\| limit` operations appended before the scope view, the terminal last; `cmdRIBSent` replaced by an `advertised` scope. No second builder is added |
| Looking Glass test double of `bgp-rib` | `internal/component/lg/ribfake_test.go`, `server_test.go` `mockDispatch` | Answers a `show bgp rib` line as `bgp-rib` would, refusing what the engine refuses | Converted: it reads the canonical `bgp` and `bmp` lines and refuses a `show bgp rib` line and a `\| limit` after a view as the engine does (D-5); its row shapes are child 5's |
| Looking Glass data access | `docs/architecture/web-interface.md`, "LG Data Access"; `server.go` `askCtx`, `queryCtx` | Every BGP read through `CommandDispatcher` under the request's identity | Kept: only the line text changes |
| REST convenience routes | `internal/component/api/rest/server.go` `handleRIB`; `docs/architecture/api/architecture.md`, "REST convenience routes" | Writes `show bgp rib` with `\| limit family` (and `\| best`) and executes it as the caller | Converted to the canonical line, the family route naming `\| sent-received` so its answer stays the documented one (D-7); validation and the 403 mapping unchanged; the page section reworded (AC-10) |
| Registry-derived MCP tools and REST/gRPC command lists | `internal/component/mcp/tools.go` `groupCommands`, `buildToolDef`; `docs/architecture/mcp/overview.md`, "Auto-Generated Tools" | Derive tools, schemas and operation ids from the registry | Not changed: `show bgp rib` leaves them when child 4 deletes it; only the hand-written description example, the comments and the test names change |
| Firewall table reservation | `internal/component/firewall/reservation.go` `TableControl`, `MustReserveTableNames`, `TableControlOf` | Names the command an operator runs to see what decides a reserved table | Not changed; the flowspec value becomes `show rib bgp \| limit family ipv4/flow \| best` |
| Looking Glass row readers | `internal/component/lg/handler_ui.go` `normalizeBestPathRows`, `extractRoutes` | Read `best-path`, `best-peer` and the top-level row keys | Not this child: child 5 converts them (its AC-9) in the same commit |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Adding a command to one interface by hand is the defect." | agrees | No surface learns `show rib` by hand: MCP and REST stay registry-derived; only the lines the Looking Glass and REST already dispatch and the hand-written example texts are converted |
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | Every surface reaches BGP and BMP through the dispatcher by a text line, as today; nothing calls a plugin package |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` (primary design document) | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No start or auth-mode change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "Login form + session cookie (matching the web UI)" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No authentication change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | Every read keeps going through `askCtx` under the user's identity; the profile now judges the canonical `show rib \| limit protocol bgp ...` or `bmp` line (child 2); no profile migration (Ruling 3) |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "A browser that presents no credential to the web UI" | agrees | No login redirect change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth mode change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No transport change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No transport change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/lg` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/lg` | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | No certificate change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/lg` | "A certificate that cannot be presented never stops ze from starting" | agrees | No start change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/lg` | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | No RFC 8522 transport change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api`, `api/rest`, `api/grpc` (primary design document) | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | No config display change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "A `receive > from` list limits who may address a participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "A send and a receive allow-list of message names" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "The bus does not arbitrate between participants" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "One display shows every registered default beside what the operator wrote" | agrees | No bus display change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail selection change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "The dissemination role graph is compiled once per input generation" | agrees | No role graph change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/api` | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change; only the REST RIB route's command line changes |
| `docs/architecture/api/commands.md` | Design decisions | derived (the lg API handlers, `api`, `mcp`) | "The pipe wins: a command path names the subject and stops" | agrees | Every converted line names the subject `show rib`, scoped by `\| limit protocol <p>`, with its scope and terminal as pipes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it" | agrees | No pipe operation changes; `\| count` and `\| histogram` stay the terminals the Looking Glass appends |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No graceful-restart change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | The Looking Glass's peer reads (`show bgp`, `show bgp peer`) are not changed here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree" | agrees | The surfaces read BGP's table through the one routing-table subject `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Every narrowing the surfaces send is `\| limit <key> <value>`; no single-key pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | The surfaces read lists of rows as today |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | No peer-row field read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Uniform route payload shape and pipe lookup" | agrees | This child reads no row field; the row reshaping and its departure from this row are child 5's (its C-2, Option A, Thomas 2026-12-15) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command that has `\| limit` keys declares one default selector" | agrees | The surfaces send no positional word: every value is on a `\| limit` pipe, so no selector reads their lines |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names a view that command registers" | agrees | The surfaces send views as pipes, the canonical spelling; the MCP example names the sugar `show rib bgp` only, which child 1 rewrites |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | No converted line carries a leftover word; the test double refuses one as the engine does (D-5) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Every value the surfaces send is judged by the provider key's kind before dispatch; their own validation stays as a first check |
| `docs/architecture/api/commands.md` | Design decisions | derived | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | The Looking Glass and REST send registered family names (`ipv4/unicast`, `ipv4/flow`) to `\| limit family`, never a short form |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | No surface keeps or translates `show bgp rib` or `\| sent`, and no text names them (AC-11) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No registration here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a child command" | agrees | No warning change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | The surfaces never send a word after the command; the Looking Glass keeps sending `exact` for a prefix and `covering` for an address, as its search contract states |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`\| limit` is pre-processing" | agrees | Every converted line puts every `\| limit` before its view (`\| received`, `\| advertised`, `\| best`) and its terminal (D-1) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject, `show bgp peer`" | agrees | No peer read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` answers the peer rows themselves" | agrees | No peer read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp \| summary` answers the BGP summary" | agrees | No summary read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No summary read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No history read changes here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/api/rest`, `api/grpc`, `mcp` | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | No YANG change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No YANG node change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | No session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | No session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | No session verb change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the service itself" | agrees | No source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address-matching leaf change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted" | agrees | No firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of its entries" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address of the table" | agrees | No firewall table change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access" | agrees | No source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | No commit change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No startup pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No address group change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall verifier change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behavior change; the flowspec reservation keeps every field set, so `MustReserveTableNames` does not panic |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | No boot change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No mandatory-entry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | No boot-failure change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling" | agrees | No failure-handling change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour retry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall term change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | The lines the surfaces send are read commands `read-only` covers, judged on the canonical line (child 2) |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived for `internal/plugins/flowspec-firewall` | "Static policy groups hold values without per-entry expiry" | agrees | No group change; only the reservation's command text changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No dynamic group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | No dynamic group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "restrict each `dynamic` address group to at most one firewall table" | agrees | No dynamic group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | No reload change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop scenario change (N-A, no wire change) |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No interop change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | No interop change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An HTTP request to a Looking Glass endpoint or page (`/api/looking-glass/routes/...`, `/lg/peer/{address}`, its download, `/lg/search`, `/lg/route/detail`, `/lg/graph`).
- A REST request `GET /api/v1/rib/{family}[/best]` or `POST /api/v1/execute`; an MCP `ze_execute` call or a derived tool call.
- A firewall message about a rule of the flowspec table, which quotes `TableControl.Command` through `TableControlOf`.

### Transformation Path
1. **Build.** The Looking Glass or REST handler validates its values as today and builds the canonical line: `show rib | limit protocol bgp` (or `bmp`), then its `| limit` operations, then the scope view (`| received`, `| advertised`, `| best`), then a terminal (`| count`, `| histogram`).
2. **Dispatch** under the caller's identity: tail judgment and partition (child 1), canonical-line authorization and provider dispatch (child 2), BGP's routing (child 4) to the rows of `bgp-rib` (child 5), or BMP's provider (child 6).
3. **Answer.** The surface reads the D-3 envelope through the readers child 5 converts.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Looking Glass, REST, MCP -> engine dispatcher | The surface's existing dispatch call (`askCtx`, `APIEngine.Execute`), under the caller's identity | Yes (`internal/component/lg/handler_api.go` `serveRoutesForPeer`, `handleAPIRoutesTable`, `handleAPIBMPRoutes`, `handleAPIRoutesExport`, `handleAPIRoutesCount`; `handler_ui.go` `handleUISearch`, `handleUIPeerRoutes`, `handleUIPeerDownload`, `handleUIRouteDetail`; `handler_graph.go` `handleGraph`; `internal/component/api/rest/server.go` `handleRIB`; `TestRESTRIBRouteLines`; `test/plugin/lg-next-hop-range-address-group.ci`) |

### Changed-Wire Census

**Search evidence:** `git grep -n 'show bgp rib'` and `git grep -n 'cmdRIBBMPPeer\|protocol bmp'` over `internal/component/lg`, `internal/component/api`, `internal/component/mcp`, `internal/plugins/flowspec-firewall` on 2026-12-15 (positive controls: `internal/component/lg/handler_api.go` `cmdRIBBMPPeer`, `internal/component/api/rest/server.go` `handleRIB`, `internal/plugins/flowspec-firewall/register_tables.go` `Command`); `git grep -n 'limit family ipv4/flow'` over the tree; `git grep -l 'show bgp rib'` over `test` and `docs`, filtered to the pages and tests of the Looking Glass, REST, gRPC, MCP and flowspec. Other pages and examples naming `show bgp rib` are child 4's scripted rename; history records stay.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Looking Glass BGP route lines | writer | `internal/component/lg/handler_api.go` `cmdRIBReceived`, `cmdRIBSent`, `cmdRIBBestFamily`, `pipePeer`, `pipeCount`, `pipeHistogram` and the handlers appending them; `handler_ui.go` search, `handleUIPeerRoutes`, `handleUIPeerDownload`; `prefix_lookup.go` `appendTo`, `receivedCommand` | Dispatched lines | Converted to `show rib \| limit protocol bgp`, the `\| limit` operations, the view (`\| received`, `\| advertised` for `\| sent`, `\| best`), the terminal (AC-1) |
| Looking Glass BGP route lines | reader | The engine dispatcher and the `bgp` provider (children 1, 2, 4); the `internal/component/lg` tests of Current Behavior, `ribfake_test.go`, `server_test.go` `mockDispatch` | Expected lines and the test double | The provider answers the new lines; the tests and the double converted (AC-1, AC-5) |
| Looking Glass BMP route line | writer | `internal/component/lg/handler_api.go` `cmdRIBBMPPeer`, `handleAPIBMPRoutes` | Dispatched line (child 6 D-5) | Converted to `show rib \| limit protocol bmp \| limit peer <name>` (AC-2) |
| Looking Glass BMP route line | reader | The `bmp` provider (child 6); `handler_api_dispatch_test.go` BMP cases, `server_test.go` `mockDispatch`, `validate_test.go` | Expected lines | The provider answers it; the tests converted (AC-2) |
| REST RIB route lines | writer | `internal/component/api/rest/server.go` `handleRIB` | Dispatched lines | Converted to `show rib \| limit protocol bgp \| limit family <f> \| sent-received` and `... \| limit family <f> \| best` (AC-3, D-7) |
| REST RIB route lines | reader | The `bgp` provider (child 4); `internal/component/api/rest/server_test.go` RIB route cases; `test/plugin/rest-pipe-chain-applied.ci` | Expected lines | Converted (AC-3, AC-9) |
| Flowspec table reference text | writer | `internal/plugins/flowspec-firewall/register_tables.go` `TableControl.Command` | Operator text | `show rib bgp \| limit family ipv4/flow \| best` (AC-6) |
| Flowspec table reference text | reader | `internal/component/firewall/reservation.go` `TableControlOf` and the messages that quote it; operators; `docs/guide/ipsec.md` lines quoting it | Text quoted in messages and the page | The message names the new text; the page lines edited (AC-6, AC-10) |
| MCP `ze_execute` description and comment examples | writer | `internal/component/mcp/tools.go` `ze_execute` input schema, `CommandInfo.Name`, `toolGroup.prefix`, `groupCommands`, `toolName` comments | Operator text, examples | Living spellings (AC-7) |
| MCP `ze_execute` description and comment examples | reader | MCP clients reading the tool list; `docs/architecture/mcp/overview.md` "Auto-Generated Tools" grouping example | Schema text and page | The example reads `show rib bgp`; the page example reworded with living paths (AC-7, AC-10) |
| Synthetic command names in unit tests | writer | The synthetic registries and lines of `internal/component/api` `engine_test.go`, `schema_test.go`; `api/grpc/convert_test.go`; `api/rest/server_test.go`; `mcp` `tools_test.go`, `tools_determinism_test.go`, `apps_test.go`, `bearer_test.go`; the comments of `api/schema.go`, `api/types.go` | Example strings | Renamed by one mapping (D-4, AC-8) |
| Synthetic command names in unit tests | reader | The assertions of the same tests (group prefix, action, tool name, operation id, dispatched line) | Expected values | Rewritten to what the mapping yields (AC-8) |
| Operator lines of the surfaces' functional tests | writer | `test/plugin/lg-best-table.ci`, `lg-next-hop-range-address-group.ci`, `rest-pipe-list.ci`, `rest-pipe-chain-applied.ci`, `mcp-derived-tool-pipe-list.ci`, `mcp-pipe-chain-applied.ci` | Typed lines, comments | Converted (AC-9) |
| Operator lines of the surfaces' functional tests | reader | The Looking Glass, REST `POST /api/v1/execute`, MCP `ze_execute` and derived tool, and the fixture daemon awaits | Lines they run | They run the new lines (AC-4, AC-9) |
| Page sentences stating what these surfaces send | writer | `docs/architecture/api/birdwatcher-compat.md` (endpoint table, prose naming the lines), `docs/guide/api.md` (REST route table, execute examples), `docs/guide/looking-glass.md` (search table), `docs/architecture/api/architecture.md` ("REST convenience routes"), `docs/architecture/mcp/overview.md` ("Auto-Generated Tools"), `docs/guide/ipsec.md` (flowspec table reference) | Prose and tables | Edited to the line each surface sends or shows (D-6, AC-10) |
| Page sentences stating what these surfaces send | reader | Operators and integrators of the Looking Glass, REST, MCP | Published pages | Read the edited sentences |

### Integration Points
- The `bgp` provider of child 4 and the `bmp` provider of child 6: every converted line names only their declared keys and views, or `show rib`'s shared ones (child 3).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Each surface keeps its dispatch call; the line passes children 1 and 2 |
| No unintended coupling (components stay isolated) | Yes | No surface imports a BGP or BMP package; lines are text |
| No duplicated functionality (extends existing, does not recreate) | Yes | Constants and builders converted, none added |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Control-plane lines |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | MCP and REST stay registry-derived |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | No list of protocols is added to any surface |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Children 4, 5, 6, 11, 12, 13 and 14 land in one implementation commit | Child 4 A-1; child 6 D-1; main session split of 2026-12-15 | A sender is left on a deleted path, or a canonical line has no provider | The shared commit | confirmed (`e78b5dc8b7` landed children 4, 5, 6, 11, 12, 13, and 14 together on `main`) |
| A-2 | The `bgp` provider declares `received`, `advertised`, `sent-received`, `best` and `peer`, `path`, with `exact`, `covering`, `family` shared; the `bmp` provider takes `peer` | Child 4 AC-2, AC-3; child 6 user story 1 | A converted line is refused | AC-1, AC-2, AC-3 tests | confirmed (LG/API/MCP/flowspec unit tests and Linux `lg-next-hop-range-address-group.ci` passed on `e78b5dc8b7`) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A converted line keeps a `\| limit` after a view | The test double refuses it (D-5); a partition refusal in a `.ci` | Builders append every `\| limit` before the view |
| R-2 | A renamed synthetic name changes what an MCP grouping test proves | `tools_test.go` expectations | Inputs and expectations change by one mapping; an assertion whose meaning changes goes to the test judge |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Looking Glass route pages and API, REST RIB routes, the flowspec table message, MCP examples |
| How is it reverted? | Standard revert of the commit shared with children 4, 5, 6, 11, 13, 14 |
| Who else touches this path? | Child 5 (Looking Glass row readers, the row shapes of `ribfake_test.go`), child 6 (`bmp-lg-http-routes.ci` header) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| Looking Glass best table and peer count | -> | canonical `\| best`, `\| advertised \| count` lines | `test/plugin/lg-best-table.ci` |
| Looking Glass received and sent routes | -> | `\| received`, `\| advertised` lines | `test/plugin/lg-received-sent.ci` |
| Looking Glass BMP routes | -> | `cmdRIBBMPPeer` | `test/plugin/bmp-lg-http-routes.ci` |
| REST `/api/v1/rib/{family}`, execute | -> | `handleRIB`, the execute route | `test/plugin/rest-pipe-chain-applied.ci`, `rest-pipe-list.ci` |
| MCP `ze_execute`, derived tool | -> | the registry-derived tool | `test/plugin/mcp-pipe-chain-applied.ci`, `mcp-derived-tool-pipe-list.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Every Looking Glass BGP route endpoint and page: API `routes/protocol/{name}`, `routes/peer/{peer}`, `routes/count/protocol/{name}`, `routes/export/{name}`, `routes/prefix`, `routes/search`, `routes/table/{family}`; UI peer page (rows, histogram, download, sent count), search, `/lg/route/detail`, `/lg/graph` | Each dispatches `show rib \| limit protocol bgp`, then its `\| limit` operations (`peer`, `exact`, `covering`, `path`, `family`), then its view (`\| received`; `\| advertised` where it asked `\| sent`; `\| best`), then its terminal (`\| count`, `\| histogram`), and answers the same routes and counts as before; a value holding a space, quote or `\|` is refused before dispatch as today | None |
| AC-2 | Looking Glass `routes/bmp/{name}` for a monitored BMP peer (an IPv4 router, a bracketed IPv6 router) and for a crafted name | Dispatches `show rib \| limit protocol bmp \| limit peer <name>` and lists the routes child 6's `bmp` provider answers; a crafted name is refused before dispatch as today | None |
| AC-3 | REST `GET /api/v1/rib/ipv4%2Funicast`, `/api/v1/rib/ipv4%2Funicast/best`, an invalid family, a caller without the right | The family route dispatches `show rib \| limit protocol bgp \| limit family ipv4/unicast \| sent-received` and answers the routes received from and sent to the peers of that family, as documented (D-7); the best route dispatches `show rib \| limit protocol bgp \| limit family ipv4/unicast \| best` and answers the best paths; an invalid family answers 400 and an unauthorized caller 403 as today; `TestRESTRIBRouteLines` asserts both exact lines | None |
| AC-4 | REST `POST /api/v1/execute` and MCP `ze_execute` with `show rib bgp \| received \| count`; the same as a structured pipe list on `show rib` (`limit protocol bgp`, `received`, `count`), through REST and the derived MCP tool of `show rib`; a pipe name `show rib` does not take | The count of received routes each time; the unknown name refused naming the valid ones, as the `show bgp rib` form was | None |
| AC-5 | The Looking Glass test double (`ribfake_test.go`, `server_test.go` `mockDispatch`) given a canonical `bgp` line, a canonical `bmp` line, a `show bgp rib` line, and a line with a `\| limit` after a view | Answers the first two as `bgp-rib` and BMP would, and refuses the last two as the engine does, so a sender left on a deleted spelling or order fails a unit test | None |
| AC-6 | A firewall message about a rule of the flowspec table (`TableControlOf` on its kernel name) | Names `show rib bgp \| limit family ipv4/flow \| best`, which lists the FlowSpec routes Ze selected that decide the table's rules | None |
| AC-7 | The MCP tool list's `ze_execute` input schema, and the `mcp` comments of Current Behavior | The command description's examples are `'show bgp'` and `'show rib bgp'`; every comment example names a living path and stays true of `groupCommands` and `toolName` | None |
| AC-8 | The synthetic command names and lines in the unit tests of `api`, `api/rest`, `api/grpc`, `mcp`, and the `api` comments | Renamed by one mapping, `show bgp rib` -> `show rib` (D-4), with each test's expected group, action, tool name, operation id and dispatched line rewritten to what the mapping yields; every test keeps its assertions and passes | None |
| AC-9 | `test/plugin/lg-best-table.ci`, `lg-next-hop-range-address-group.ci`, `rest-pipe-list.ci`, `rest-pipe-chain-applied.ci`, `mcp-derived-tool-pipe-list.ci`, `mcp-pipe-chain-applied.ci` | Each runs `show rib bgp ...` (operator lines, every `\| limit` before every view) or the derived tool of `show rib`, and proves what it proved | None |
| AC-10 | The page sentences of the census stating what these surfaces send or show | Each states the line the surface now sends (canonical) or shows (`show rib bgp ...`), `\| advertised` where it said `\| sent` | None |
| AC-11 | Every line the four directories send, show or name, and the AC-9 tests | Each names a living `show rib` spelling (AC-1..AC-9); `git grep 'show bgp rib'` over `internal/component/lg`, `internal/component/api`, `internal/component/mcp`, `internal/plugins/flowspec-firewall` and those tests returns no line | None: the survivors of the set (child 4 AC-10) lie outside these directories |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Opens the Looking Glass page of a peer and reads its routes and the count Ze sent it | `/lg/peer/<a>` -> `show rib \| limit protocol bgp \| limit peer <a> \| received \| histogram`, `... \| advertised \| count` | `test/plugin/lg-best-table.ci`, `lg-received-sent.ci` |
| 2 | Reads one BMP-monitored peer's routes through the Looking Glass API | `routes/bmp/{name}` -> `show rib \| limit protocol bmp \| limit peer <name>` | `test/plugin/bmp-lg-http-routes.ci` |
| 3 | Reads a family's routes over REST | `/api/v1/rib/{family}` -> `show rib \| limit protocol bgp \| limit family <f> \| sent-received` | `test/plugin/rest-pipe-chain-applied.ci`, `TestRESTRIBRouteLines` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| Converted `handler_api_dispatch_test.go`, `handler_api_test.go`, `handler_ui_test.go`, `prefix_lookup_test.go`, `handler_ui_refusal_test.go`, `graph_test.go`, `graph_trace_mode_test.go`, `routes_table_test.go`, `received_sent_test.go` | AC-1, AC-2 | |
| `TestLGTestDoubleRefusesDeletedSpelling` | AC-5 | |
| `TestRESTRIBRouteLines` (converted `server_test.go` RIB route cases) | AC-3: the family route sends `... \| limit family <f> \| sent-received`, the best route `... \| limit family <f> \| best` | |
| Converted `api`, `api/grpc`, `mcp` tests | AC-7, AC-8 | |
| `TestFlowspecTableCommand` | AC-6 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| None | No numeric input added | - | - | - |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| Converted tests of AC-9 | `test/plugin/` | AC-1, AC-3, AC-4, stories 1, 3 | |
| `lg-received-sent`, `bmp-lg-http-routes` | `test/plugin/` | AC-1, AC-2, stories 1, 2 | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes.

## Subsystems changed
- `internal/component/lg` - the Looking Glass lines (BGP and BMP), its test double, tests and comments
- `internal/component/api` - comments and synthetic test names
- `internal/component/api/rest` - the RIB route lines; tests
- `internal/component/api/grpc` - synthetic test names
- `internal/component/mcp` - `ze_execute` description, comments, synthetic test names
- `internal/plugins/flowspec-firewall` - the table reference text; its test

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No YANG change |
| YANG validation constraints | N-A | None |
| YANG custom validators | N-A | None |
| CLI commands/flags | N-A | Child 4 |
| CLI grammar (keyword before value) | N-A | None |
| Editor autocomplete | N-A | None |
| Functional test for new RPC/API | Yes | AC-9 converted tests |
| Pipe completeness | Yes | Every line keeps `\| limit` before views |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | None |
| Doctor code per problem class | N-A | None |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | None |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | Child 4 |
| 4 | API/RPC added/changed? | Yes | `docs/guide/api.md` REST route table; `docs/architecture/api/birdwatcher-compat.md`; `docs/architecture/api/architecture.md` "REST convenience routes" |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/looking-glass.md`, `docs/guide/api.md`, `docs/guide/ipsec.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/mcp/overview.md` grouping example |
| 13 | Route metadata keys added/changed? | No | Child 5 |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors spec plan/release/features/spec-show-rib-12-bgp-product-senders.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The AC-10 pages |

## Design presentation

### What changes
- **Looking Glass:** every line canonical with `| limit` first, `| advertised` for the routes Ze sent, the BMP endpoint on `show rib | limit protocol bmp`.
- **REST:** the RIB routes on the canonical line.
- **Texts:** the flowspec table reference and the MCP example on `show rib bgp`.
- **Tests and pages:** synthetic names renamed; the surfaces' functional tests and the page sentences describing what they send converted.

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| See what decides the flowspec firewall table | `show bgp rib \| best \| limit family ipv4/flow` | `show rib bgp \| limit family ipv4/flow \| best` |
| Count received routes over REST or MCP | `show bgp rib \| received \| count` | `show rib bgp \| received \| count` |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Senders send the sugar `show rib bgp ...` | Authorization judges the canonical line (umbrella D-8); child 4 D-3 has code senders send it |
| Keep `\| sent` in the Looking Glass | Deleted by child 4 (C-2 of the original) |
| Leave the synthetic test names, as never dispatched | A name of a deleted command in a test is stale (child 4 C-2 (a)) |
| A fake that accepts any line | A missed sender would pass against it (`ai/rules/principles.md`, a test that passes against a stub) |

### Decisions of this child

| ID | Decision | Reason |
|----|----------|--------|
| D-1 | Code senders build `show rib \| limit protocol <p>`, then every `\| limit`, then the view, then the terminal | Child 4 D-3; the 2026-12-12 row (`\| limit` is pre-processing) |
| D-2 | The Looking Glass's routes sent to a peer use `\| advertised` | `\| sent` is deleted (child 4 AC-4) |
| D-3 | Operator texts show the sugar `show rib bgp ...` | Child 4 D-3 |
| D-4 | Synthetic test names map `show bgp rib` -> `show rib`, inputs and expectations together | One mapping keeps each test's shape; `show rib` and `show rib rpf` are living paths |
| D-5 | The Looking Glass test double refuses what the engine refuses | A missed sender must fail a unit test, not pass against a lenient fake |
| D-6 | This child edits the page sentences that state what its surfaces send or show; child 4's scripted rename does every other example | The child whose change makes a sentence wrong edits it (umbrella D-7) |
| D-7 | A BGP line with no scope view answers BGP's `received` routes, a change from today's `scopeSentReceived` default (`rib_pipeline.go`) that the approved design makes (`plan/post-release/features/spec-show-rib-every-protocol.md` line 135: "`show rib bgp` defaults to BGP's `received` routes"; child 4 AC-1 agrees). Every sender in this child's scope that relied on the old unscoped default names its scope: the REST `/api/v1/rib/{family}` route, documented in `docs/guide/api.md` "Convenience routes" as the unscoped `show bgp rib \| limit family {family}`, whose answer is the routes received and sent, sends `\| sent-received`. Every Looking Glass line already names its scope (`\| received`, `\| advertised`, `\| best`), and the BMP line is the `bmp` provider's (child 6) | The design Thomas approved on 2026-12-13 sets the default; a surface's documented answer does not change as a side effect of it (main session decision, 2026-12-15) |
| D-8 | In the shared implementation commit, child 4's scripted page rename runs first, then this child's hand edits of the AC-10 sentences | A hand edit made before the script would be renamed over by it, and the script alone writes the sugar with a `\| limit` after a view (main session decision, 2026-12-15) |

### Choices for Thomas

None open.

### Documents departed from

None.

## Implementation Steps

1. **Phase: Looking Glass** -- convert the constants and builders, the test double, tests and comments.
   - Tests: AC-1, AC-2, AC-5 unit tests; the `lg-*` and `bmp-lg-http-routes` `.ci` tests
2. **Phase: REST, MCP, flowspec** -- convert the RIB route, the texts, the synthetic names.
   - Tests: AC-3, AC-4, AC-6..AC-8
3. **Phase: pages** -- after child 4's scripted rename (D-8), edit the AC-10 sentences, the `docs/guide/api.md` route table stating `\| sent-received` for the family route (D-7); run the AC-11 grep.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-11 each at file:line |
| Correctness | Every line keeps `\| limit` before views; same answers as before |
| Data flow | Every surface dispatches under the caller's identity |
| Rule: no-layering | No surface keeps a `show bgp rib` line beside the new one |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Canonical lines from every surface | AC-1..AC-4 tests |
| No `show bgp rib` in these directories | AC-11 grep |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | Each surface keeps dispatching as the caller; the canonical line is what a profile judges |
| Input validation | Every value still checked before it is appended |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior; if misunderstood -> RESEARCH |
| A decision of child 4, 5 or 6 does not fit | DESIGN of that child |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The senders hold their lines in a handful of constants, so the conversion is small; the strict test double keeps a missed one from passing.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Canonical lines in code | The sugar | Canonical-line authorization |

## Known Limitations
- None.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-11 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/lg/`, `./le test unit pkg path ./internal/component/api/`, `./le test unit pkg path ./internal/component/api/rest/`, `./le test unit pkg path ./internal/component/api/grpc/`, `./le test unit pkg path ./internal/component/mcp/`, `./le test unit pkg path ./internal/plugins/flowspec-firewall/`, the AC-9 and Wiring `.ci` tests, `./le cli dispatch check`
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit:** the main session commits the set; this child's implementation commit is shared with children 4, 5, 6, 11, 13, 14

---

## Implementation Summary

### What Was Implemented
- **Looking Glass BGP and BMP route senders (`internal/component/lg`):** Replaced `show bgp rib` constants in `handler_api.go` with canonical `cmdRIBBGP` (`show rib | limit protocol bgp`), `cmdRIBBMPPeer` (`show rib | limit protocol bmp | limit peer `), `pipePeer`, `pipeFamily`, `pipeReceived`, `pipeAdvertised`, `pipeBest`, `pipeCount`, and `pipeHistogram`. Converted `serveRoutesForPeer`, `handleAPIRoutesTable`, `handleAPIBMPRoutes`, `handleAPIRoutesExport`, `handleAPIRoutesCount`, `prefixLookup.appendTo` and `prefixLookup.receivedCommand` (`prefix_lookup.go`), `handleUISearch`, `handleUIPeerRoutes`, `handleUIPeerDownload`, `handleUIRouteDetail` (`handler_ui.go`), and `handleGraph` (`handler_graph.go`) so every `| limit` precedes every view and any terminal comes last, and `| advertised` replaces `| sent`. `transformRoutes` (`handler_api.go`) maps birdwatcher `primary` from `attributes.best` lifted onto each unified `show rib` row.
- **Looking Glass strict test double and unit tests (`internal/component/lg`):** Converted `ribfake_test.go` (`fakeRIBAnswer`, `fakeRIBRead`, `fakeRIBPipeline`) and `server_test.go` (`mockDispatch`) to answer canonical `show rib | limit protocol <bgp|bmp> ...` lines with unified D-3 rows and refuse `show bgp rib`, positional words, `| sent`, and any `| limit` after a view. Added `TestLGTestDoubleRefusesDeletedSpelling` (`ribfake_test.go`) and converted all Looking Glass test files.
- **REST RIB routes and API/gRPC tests (`internal/component/api`, `api/rest`, `api/grpc`):** Converted `RESTServer.handleRIB` (`internal/component/api/rest/server.go`) to dispatch `show rib | limit protocol bgp | limit family <family> | sent-received` (or `| best`), keeping `validatePathSegment`, `command.WriteInvocationValue`, caller identity, and 403 handling intact. Added `TestRESTRIBRouteLines` (`server_test.go`), updated comments in `schema.go` (`operationID`) and `types.go` (`CommandMeta`), and mapped synthetic test names to `show rib` / `show rib rpf` across `engine_test.go`, `schema_test.go`, `grpc/convert_test.go`, and `rest/server_test.go`.
- **MCP `ze_execute` description, comments, and tests (`internal/component/mcp`):** Updated `handcraftedTools` `ze_execute` command description in `tools.go` to `The ze command to execute (e.g., 'show bgp', 'show rib bgp').`, updated comments on `CommandInfo.Name`, `toolGroup.prefix`, `groupCommands`, and `toolName`, added `TestZeExecuteCommandExample` (`tools_test.go`), and converted synthetic command names across `tools_test.go`, `tools_determinism_test.go`, `apps_test.go`, and `bearer_test.go`.
- **FlowSpec firewall table control (`internal/plugins/flowspec-firewall`):** Updated `TableControl.Command` in `register_tables.go` (`init`) to `show rib bgp | limit family ipv4/flow | best` and added `TestFlowspecTableCommand` in `register_tables_test.go`.
- **Functional tests and operator/architecture docs:** Converted `test/plugin/lg-best-table.ci`, `lg-next-hop-range-address-group.ci`, `rest-pipe-list.ci`, `rest-pipe-chain-applied.ci`, `mcp-derived-tool-pipe-list.ci`, `mcp-pipe-chain-applied.ci`, and `bmp-lg-http-routes.ci` header, and updated all six AC-10 pages in `e78b5dc8b7`.
- **Operator news fragment:** Added `website/changes/fragments/show-rib-12-bgp-product-senders.md`.

### Bugs Found/Fixed
- None introduced in Spec 12's product senders; all unit suites (`lg`, `api`, `api/rest`, `api/grpc`, `mcp`, `flowspec-firewall`) and Linux `lg-next-hop-range-address-group.ci` (3.1s on `claude`) passed on `e78b5dc8b7`.

### Documentation Updates
- `docs/architecture/api/birdwatcher-compat.md`: Section 3.1, Section 3.2 table, Section 5 (`routes/bmp/{name}`), Section 6 (`primary` from `attributes.best`), and Section 9 test notes updated in `e78b5dc8b7` (anchors: `internal/component/lg/handler_api.go -- serveRoutesForPeer, handleAPIRoutesExport, handleAPIRoutesCount, handleAPIBMPRoutes, transformRoutes`, `internal/component/lg/handler_ui.go -- handleUIPeerRoutes, ribCount, handleUISearch, handleUIRouteDetail`, `internal/component/lg/prefix_lookup.go -- parsePrefixLookup, prefixLookup.receivedCommand`, `internal/component/lg/ribfake_test.go -- fakeRIBPipeline`).
- `docs/guide/api.md`: Convenience routes table (`/api/v1/rib/{family}` -> `| sent-received`, `/best` -> `| best`), OpenAPI `showRib`, and gRPC `CommandRequest` example updated in `e78b5dc8b7` (anchor: `api/proto/ze.proto -- CommandRequest, PipeOperation`).
- `docs/guide/looking-glass.md`: Prefix/address search table updated to canonical `show rib | limit protocol bgp | limit exact|covering ... | received` in `e78b5dc8b7`.
- `docs/architecture/api/architecture.md`: "REST convenience routes" updated to `show rib | limit protocol bgp | limit family ...` in `e78b5dc8b7` (anchor: `internal/component/api/rest/server.go -- handleConvenience`).
- `docs/architecture/mcp/overview.md`: "Auto-Generated Tools" grouping example updated to living paths (`show config dump`, `show config diff`) in `e78b5dc8b7` (anchor: `internal/component/mcp/tools.go -- groupCommands, buildToolDef`).
- `docs/guide/ipsec.md`: Both flowspec table control references updated to `show rib bgp | limit family ipv4/flow | best` in `e78b5dc8b7` (anchor: `internal/component/ike/dataplane/espform_firewall_linux.go -- espFormJudgeRule`).
- `./bin/le-show-rib/le doc check all`: all in-repo checks passed (574 YANG commands validated, source anchors clean, rules render/round-trip/digest clean, 3189 digest anchors resolved); only external sibling-checkout drift checks (`../wiki/command-catalog.md`, `../gh-pages/data/cli-commands.json`) failed due to sandbox isolation outside the workspace (listed in Owed commands for main-thread confirmation if desired).

### Deviations from Plan
- **AC-11 grep negative-test literals:** `git grep -n 'show bgp rib'` over the four directories and six AC-9 tests returns zero hits in production code, zero hits in `api`, `mcp`, `flowspec-firewall`, and zero hits in the AC-9 `.ci` tests. The only remaining matches are in `internal/component/lg/ribfake_test.go` (`fakeRIBAnswer`, `fakeRIBRead`, `TestLGTestDoubleRefusesDeletedSpelling`), which intentionally pass `"show bgp rib"` strings to prove AC-5/D-5 refusal.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Looking Glass BGP route endpoints & UI pages send canonical `show rib \| limit protocol bgp ...` with `\| limit` before view, `\| advertised` for sent routes, terminals last | Done | `internal/component/lg/handler_api.go` (`cmdRIBBGP`, `serveRoutesForPeer`, `handleAPIRoutesTable`, `handleAPIRoutesExport`, `handleAPIRoutesCount`, `transformRoutes`), `prefix_lookup.go` (`prefixLookup.appendTo`, `receivedCommand`), `handler_ui.go` (`handleUISearch`, `handleUIPeerRoutes`, `handleUIPeerDownload`, `handleUIRouteDetail`), `handler_graph.go` (`handleGraph`) | All BGP routes and UI builders converted |
| Looking Glass BMP endpoint `routes/bmp/{name}` sends `show rib \| limit protocol bmp \| limit peer <name>` | Done | `internal/component/lg/handler_api.go` (`cmdRIBBMPPeer`, `handleAPIBMPRoutes`, `isValidBMPPeerKey`) | Validated by `isValidBMPPeerKey` |
| REST `GET /api/v1/rib/{family}` and `/best` send canonical lines with `\| sent-received` and `\| best` | Done | `internal/component/api/rest/server.go` (`RESTServer.handleRIB`) | Preserves 400 validation and 403 authz |
| MCP `ze_execute` description shows `'show rib bgp'` and comments use living paths | Done | `internal/component/mcp/tools.go` (`handcraftedTools`, `CommandInfo`, `toolGroup`, `groupCommands`, `toolName`) | Verified by `TestZeExecuteCommandExample` |
| FlowSpec firewall `TableControl.Command` names `show rib bgp \| limit family ipv4/flow \| best` | Done | `internal/plugins/flowspec-firewall/register_tables.go` (`init`) | Verified by `TestFlowspecTableCommand` |
| Synthetic test names in `api`, `api/rest`, `api/grpc`, `mcp` and comments in `api` renamed to living paths | Done | `internal/component/api/schema.go` (`operationID`), `types.go` (`CommandMeta`), `engine_test.go`, `schema_test.go`, `grpc/convert_test.go`, `rest/server_test.go`, `mcp/{apps,bearer,tools,tools_determinism}_test.go` | One mapping applied |
| Functional tests and AC-10 pages converted | Done | `test/plugin/{lg-best-table,lg-next-hop-range-address-group,rest-pipe-list,rest-pipe-chain-applied,mcp-derived-tool-pipe-list,mcp-pipe-chain-applied}.ci`, 6 AC-10 docs | Landed in `e78b5dc8b7` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/component/lg/handler_api.go`, `handler_ui.go`, `prefix_lookup.go`, `handler_graph.go`, `lg` unit suite, `test/plugin/lg-best-table.ci`, `lg-received-sent.ci`, `lg-next-hop-range-address-group.ci` | Every `\| limit` precedes view; `\| advertised` replaces `\| sent`; validation preserved |
| AC-2 | Done | `internal/component/lg/handler_api.go` (`cmdRIBBMPPeer`, `handleAPIBMPRoutes`, `isValidBMPPeerKey`), `handler_api_dispatch_test.go`, `validate_test.go`, `test/plugin/bmp-lg-http-routes.ci` | Accepts IPv4 and bracketed IPv6 + zone; refuses crafted keys |
| AC-3 | Done | `internal/component/api/rest/server.go` (`RESTServer.handleRIB`), `internal/component/api/rest/server_test.go` (`TestRESTRIBRouteLines`) | Exact canonical `\| sent-received` and `\| best` lines, 400 and 403 verified |
| AC-4 | Done | `test/plugin/rest-pipe-list.ci`, `rest-pipe-chain-applied.ci`, `mcp-derived-tool-pipe-list.ci`, `mcp-pipe-chain-applied.ci` | Typed `show rib bgp \| received \| count`, structured `pipe` list on `show rib`/`@ze_show_rib`, bogus pipe refusal |
| AC-5 | Done | `internal/component/lg/ribfake_test.go` (`fakeRIBAnswer`, `fakeRIBRead`, `TestLGTestDoubleRefusesDeletedSpelling`), `server_test.go` (`mockDispatch`) | Accepts canonical bgp/bmp; refuses `show bgp rib`, `\| sent`, and `\| limit` after view |
| AC-6 | Done | `internal/plugins/flowspec-firewall/register_tables.go` (`init`), `register_tables_test.go` (`TestFlowspecTableCommand`), `internal/component/firewall/reservation.go` (`TableControlOf`) | Exact command `show rib bgp \| limit family ipv4/flow \| best` |
| AC-7 | Done | `internal/component/mcp/tools.go` (`handcraftedTools`, `CommandInfo`, `toolGroup`, `groupCommands`, `toolName`), `tools_test.go` (`TestZeExecuteCommandExample`) | `ze_execute` description and comments use living paths |
| AC-8 | Done | `internal/component/api/schema.go` (`operationID`), `types.go` (`CommandMeta`), `engine_test.go`, `schema_test.go`, `grpc/convert_test.go`, `rest/server_test.go`, `mcp/*_test.go` | Synthetic names mapped cleanly; unit suites passed |
| AC-9 | Done | `test/plugin/{lg-best-table,lg-next-hop-range-address-group,rest-pipe-list,rest-pipe-chain-applied,mcp-derived-tool-pipe-list,mcp-pipe-chain-applied}.ci` | All 6 read in full and verified on `show rib` / `show rib bgp` / `@ze_show_rib` |
| AC-10 | Done | `docs/architecture/api/birdwatcher-compat.md`, `docs/guide/api.md`, `docs/guide/looking-glass.md`, `docs/architecture/api/architecture.md`, `docs/architecture/mcp/overview.md`, `docs/guide/ipsec.md` | All 6 updated in `e78b5dc8b7`; 0 retired spellings remain |
| AC-11 | Done | `git grep -n 'show bgp rib'` over the 4 directories and 6 AC-9 tests | 0 production/AC-9 hits; only AC-5 negative-test literals in `ribfake_test.go` (`TestLGTestDoubleRefusesDeletedSpelling`) |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Converted Looking Glass unit tests | Done | `internal/component/lg/{handler_api_dispatch,handler_api,handler_ui,prefix_lookup,handler_ui_refusal,graph,graph_trace_mode,routes_table,received_sent}_test.go` | Passed on `e78b5dc8b7` |
| `TestLGTestDoubleRefusesDeletedSpelling` | Done | `internal/component/lg/ribfake_test.go` (`TestLGTestDoubleRefusesDeletedSpelling`) | Passed on `e78b5dc8b7` |
| `TestRESTRIBRouteLines` | Done | `internal/component/api/rest/server_test.go` (`TestRESTRIBRouteLines`) | Passed on `e78b5dc8b7` |
| Converted `api`, `api/grpc`, `mcp` tests + `TestZeExecuteCommandExample` | Done | `internal/component/api/{engine,schema}_test.go`, `grpc/convert_test.go`, `mcp/{apps,bearer,tools,tools_determinism}_test.go` | Passed on `e78b5dc8b7` |
| `TestFlowspecTableCommand` | Done | `internal/plugins/flowspec-firewall/register_tables_test.go` (`TestFlowspecTableCommand`) | Passed on `e78b5dc8b7` |
| Functional tests (`AC-9`, `lg-received-sent`, `bmp-lg-http-routes`) | Done | `test/plugin/*.ci` | `lg-next-hop-range-address-group.ci` passed on Linux `claude` (3.1s) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/lg` (`handler_api.go`, `handler_ui.go`, `prefix_lookup.go`, `graph_trace.go`, `view.go`, `peer_routes.templ`, `peer_routes_templ.go`, 15 test files) | Done | Converted in `e78b5dc8b7` |
| `internal/component/api` (`schema.go`, `types.go`, `engine_test.go`, `schema_test.go`), `api/rest` (`server.go`, `server_test.go`), `api/grpc` (`convert_test.go`) | Done | Converted in `e78b5dc8b7` |
| `internal/component/mcp` (`tools.go`, `apps_test.go`, `bearer_test.go`, `tools_determinism_test.go`, `tools_test.go`) | Done | Converted in `e78b5dc8b7` |
| `internal/plugins/flowspec-firewall` (`register_tables.go`, `register_tables_test.go`) | Done | Converted in `e78b5dc8b7` |
| `test/plugin/{lg-best-table,lg-next-hop-range-address-group,bmp-lg-http-routes,rest-pipe-list,rest-pipe-chain-applied,mcp-derived-tool-pipe-list,mcp-pipe-chain-applied}.ci` and 6 AC-10 doc pages | Done | Converted in `e78b5dc8b7` |
| `website/changes/fragments/show-rib-12-bgp-product-senders.md` | Done | Added for closure |

### Audit Summary
- **Total items:** 29 (7 Task requirements, 11 ACs, 6 TDD test groups, 5 file groups)
- **Done:** 29
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (1 clarification noted in Deviations: `ribfake_test.go` carries `"show bgp rib"` solely as AC-5 negative-test inputs)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Looking Glass BGP and BMP endpoints/pages dispatch canonical `show rib \| limit protocol <bgp\|bmp> ...` lines with `\| limit` before views and `\| advertised` for sent routes | Unit + functional tests | `internal/component/lg` unit suite (`TestLGTestDoubleRefusesDeletedSpelling`, `handler_api_dispatch_test.go`, `received_sent_test.go`, `prefix_lookup_test.go`) passed on `e78b5dc8b7`; `test/plugin/lg-next-hop-range-address-group.ci` passed on Linux `claude` (3.1s); `test/plugin/lg-best-table.ci`, `lg-received-sent.ci`, `bmp-lg-http-routes.ci` verified on living spellings |
| REST `/api/v1/rib/{family}` and `/best` dispatch canonical `\| sent-received` and `\| best` lines under caller authorization | Unit + functional tests | `TestRESTRIBRouteLines` (`internal/component/api/rest/server_test.go`) passed on `e78b5dc8b7` asserting exact lines, 400 on bad family, and 403 authz check; `test/plugin/rest-pipe-chain-applied.ci` and `rest-pipe-list.ci` drive live REST routes |
| MCP `ze_execute` description, derived tool tests, and API/gRPC synthetic tests use living `show rib` spellings | Unit + functional tests | `TestZeExecuteCommandExample` (`internal/component/mcp/tools_test.go`) and `api`, `api/grpc`, `mcp` unit suites passed on `e78b5dc8b7`; `test/plugin/mcp-derived-tool-pipe-list.ci` and `mcp-pipe-chain-applied.ci` verify `@ze_show_rib` and `ze_execute` |
| FlowSpec firewall table control message names `show rib bgp \| limit family ipv4/flow \| best` | Unit test | `TestFlowspecTableCommand` (`internal/plugins/flowspec-firewall/register_tables_test.go`) passed on `e78b5dc8b7` asserting `firewall.TableControlOf(tableName).Command` |
| No retired `show bgp rib` or `\| sent` sender remains in these four subsystems, AC-9 tests, or AC-10 pages | Grep + doc check | `git grep -n 'show bgp rib'` over the 4 directories and 6 AC-9 tests returns 0 production/AC-9 hits (only AC-5 negative inputs in `ribfake_test.go`); `git grep -n 'show bgp rib\|\| sent'` over the 6 AC-10 pages returns only `\| sent-received` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All in-scope deliverables and AC-1..AC-11 landed in `e78b5dc8b7` | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-12-bgp-product-senders-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | `review_gate: OK (0 code files, clean, hashes match tmp/review/show-rib-12-bgp-product-senders-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md)` |
| Rounds | 2 (implementation R1 + R2 CLEAN on `e78b5dc8b7`, plus independent inline closure `/ze-review` + `/ze-review-spec`) |
| Reviewer lenses used | Inline `/ze-review` (logic, wiring, removed-behavior, security/validation, allocation, design-documents over all 9 derived pages, Ze Go style pass) + `/ze-review-spec` (AC-1..AC-11, Task, TDD plan, wiring, AC-10 docs); `./bin/le-show-rib/le go style check` (`go style: OK`, 10 Go files); `./bin/le-show-rib/le test weakened check base origin/main` (`clean`, 359 test files); `./bin/le-show-rib/le repo check` (0 issues in Spec 12 files) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE (2 test-only comment NOTEs: `test/plugin/lg-received-sent.ci` VALIDATES header mentions old `sent` scope name, and `test/plugin/rest-pipe-chain-applied.ci` Method comment omits `\| sent-received`; neither affects product behavior or test assertions) | `internal/component/{lg,api,api/rest,api/grpc,mcp}`, `internal/plugins/flowspec-firewall`, AC-9 `.ci` tests, AC-10 docs, `website/changes/fragments/show-rib-12-bgp-product-senders.md` | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/flowspec-firewall/register_tables_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 733 17 Dec 16:18 internal/plugins/flowspec-firewall/register_tables_test.go` |
| `test/plugin/lg-best-table.ci` | Yes | `-rw-r--r--@ 1 thomas staff 6117 17 Dec 19:07 test/plugin/lg-best-table.ci` |
| `test/plugin/lg-received-sent.ci` | Yes | `-rw-r--r--@ 1 thomas staff 4774 3 Dec 02:46 test/plugin/lg-received-sent.ci` |
| `test/plugin/bmp-lg-http-routes.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2605 17 Dec 18:53 test/plugin/bmp-lg-http-routes.ci` |
| `test/plugin/lg-next-hop-range-address-group.ci` | Yes | `-rw-r--r--@ 1 thomas staff 7804 17 Dec 18:53 test/plugin/lg-next-hop-range-address-group.ci` |
| `test/plugin/rest-pipe-list.ci` | Yes | `-rw-r--r--@ 1 thomas staff 5258 17 Dec 19:07 test/plugin/rest-pipe-list.ci` |
| `test/plugin/rest-pipe-chain-applied.ci` | Yes | `-rw-r--r--@ 1 thomas staff 4974 17 Dec 18:53 test/plugin/rest-pipe-chain-applied.ci` |
| `test/plugin/mcp-derived-tool-pipe-list.ci` | Yes | `-rw-r--r--@ 1 thomas staff 4913 17 Dec 19:07 test/plugin/mcp-derived-tool-pipe-list.ci` |
| `test/plugin/mcp-pipe-chain-applied.ci` | Yes | `-rw-r--r--@ 1 thomas staff 4691 17 Dec 18:53 test/plugin/mcp-pipe-chain-applied.ci` |
| `website/changes/fragments/show-rib-12-bgp-product-senders.md` | Yes | Created in this closure with front matter `spec: show-rib-12-bgp-product-senders`, `topic: Looking Glass`, and the 6 fixed headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Looking Glass BGP route endpoints and UI pages send canonical `show rib \| limit protocol bgp ...` with `\| limit` before view and `\| advertised` for sent | Read `internal/component/lg/handler_api.go` (`cmdRIBBGP`, `serveRoutesForPeer`, `handleAPIRoutesTable`, `handleAPIRoutesExport`, `handleAPIRoutesCount`, `transformRoutes`), `prefix_lookup.go` (`appendTo`, `receivedCommand`), `handler_ui.go` (`handleUISearch`, `handleUIPeerRoutes`, `handleUIPeerDownload`, `handleUIRouteDetail`), `handler_graph.go` (`handleGraph`); `lg` unit suite and `lg-next-hop-range-address-group.ci` (3.1s on `claude`) passed on `e78b5dc8b7` |
| AC-2 | Looking Glass `routes/bmp/{name}` dispatches `show rib \| limit protocol bmp \| limit peer <name>` with `isValidBMPPeerKey` | Read `internal/component/lg/handler_api.go` (`cmdRIBBMPPeer`, `handleAPIBMPRoutes`, `isValidBMPPeerKey`) and `validate_test.go` (`TestIsValidBMPPeerKey`); `lg` unit suite passed on `e78b5dc8b7` |
| AC-3 | REST `/api/v1/rib/{family}` dispatches `\| sent-received`, `/best` dispatches `\| best`, with 400/403 preserved | Read `internal/component/api/rest/server.go` (`RESTServer.handleRIB`) and `server_test.go` (`TestRESTRIBRouteLines`); `api/rest` unit suite passed on `e78b5dc8b7` |
| AC-4 | REST `POST /api/v1/execute` and MCP `ze_execute` / `@ze_show_rib` accept `show rib bgp \| received \| count` and structured pipe list and refuse bogus pipe names | Read `test/plugin/rest-pipe-list.ci`, `rest-pipe-chain-applied.ci`, `mcp-derived-tool-pipe-list.ci`, `mcp-pipe-chain-applied.ci` in full |
| AC-5 | Looking Glass test double accepts canonical `bgp`/`bmp` and refuses `show bgp rib`, `\| sent`, and `\| limit` after view | Read `internal/component/lg/ribfake_test.go` (`fakeRIBAnswer`, `fakeRIBRead`, `TestLGTestDoubleRefusesDeletedSpelling`) and `server_test.go` (`mockDispatch`); `lg` unit suite passed on `e78b5dc8b7` |
| AC-6 | FlowSpec firewall table control names `show rib bgp \| limit family ipv4/flow \| best` | Read `internal/plugins/flowspec-firewall/register_tables.go` (`init`), `register_tables_test.go` (`TestFlowspecTableCommand`), and `internal/component/firewall/reservation.go` (`TableControlOf`); `flowspec-firewall` unit suite passed on `e78b5dc8b7` |
| AC-7 | MCP `ze_execute` description shows `'show bgp'`, `'show rib bgp'` and comments name living paths | Read `internal/component/mcp/tools.go` (`handcraftedTools`, `CommandInfo`, `toolGroup`, `groupCommands`, `toolName`) and `tools_test.go` (`TestZeExecuteCommandExample`); `mcp` unit suite passed on `e78b5dc8b7` |
| AC-8 | Synthetic command names in `api`, `api/rest`, `api/grpc`, `mcp` tests and `api` comments converted to `show rib` / `show rib rpf` | Read `internal/component/api/schema.go` (`operationID`), `types.go` (`CommandMeta`), and `git show e78b5dc8b7` over `api/{engine,schema}_test.go`, `grpc/convert_test.go`, `mcp/{apps,bearer,tools,tools_determinism}_test.go`; all unit suites passed on `e78b5dc8b7` |
| AC-9 | Six AC-9 `.ci` functional tests converted to `show rib` / `show rib bgp` / `@ze_show_rib` | Read all 6 `.ci` files in full; `lg-next-hop-range-address-group.ci` passed on Linux `claude` (3.1s) |
| AC-10 | Six AC-10 doc pages state the living canonical/sugar lines and `\| advertised` | Read `git show e78b5dc8b7` over all 6 docs; `git grep -n 'show bgp rib\|\| sent'` over them matches only `\| sent-received` |
| AC-11 | Zero retired `show bgp rib` senders in the 4 directories and 6 AC-9 tests | `git grep -n 'show bgp rib'` over the 4 directories and 6 AC-9 tests returned 0 production/AC-9 hits and only AC-5 negative-test literals in `internal/component/lg/ribfake_test.go` (`fakeRIBAnswer`, `fakeRIBRead`, `TestLGTestDoubleRefusesDeletedSpelling`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Looking Glass best table, peer count, and UI histogram | `test/plugin/lg-best-table.ci` | Yes (read full file: seq 1-6 query `/api/looking-glass/routes/table/ipv4%2Funicast`, `/routes/count/protocol/10.0.1.1`, and `/lg/peer/10.0.1.1` against real `bgp-rib`) |
| Looking Glass received and sent routes | `test/plugin/lg-received-sent.ci` | Yes (read full file: seq 1-6 verify `routes/protocol`, `routes/peer`, `routes/count/protocol`, `routes/export`, `protocols/bgp`, and `/lg/peer/127.0.0.1` side-by-side counts) |
| Looking Glass BMP routes | `test/plugin/bmp-lg-http-routes.ci` | Yes (read full file: drives BMP receiver + LG HTTP `protocols/bmp` and `routes/bmp/{name}` for `10.0.0.0/24`) |
| Looking Glass search and next-hop graph | `test/plugin/lg-next-hop-range-address-group.ci` | Yes (read full file: awaits `show rib bgp \| received \| json` then verifies `POST /lg/search` and `GET /lg/graph?mode=nexthop&format=text`; passed 3.1s on `claude`) |
| REST `/api/v1/rib/{family}`, `/api/v1/execute` typed & pipe list | `test/plugin/rest-pipe-chain-applied.ci`, `test/plugin/rest-pipe-list.ci` | Yes (read both full files: poll `/api/v1/rib/ipv4/unicast`, run `show rib bgp \| received \| count`, structured `pipe` list on `show rib`, and bogus pipe refusal) |
| MCP `ze_execute` and derived `@ze_show_rib` tool | `test/plugin/mcp-pipe-chain-applied.ci`, `test/plugin/mcp-derived-tool-pipe-list.ci` | Yes (read both full files: await `show rib bgp`, run `@ze_show_rib` pipe list, `ze_execute` typed line, and bogus pipe refusal) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `git show --stat e78b5dc8b7` confirms children 4, 5, 6, 11, 12, 13, and 14 landed together in one shared implementation commit `e78b5dc8b7` |
| A-2 | confirmed | `e78b5dc8b7` registers the `bgp` and `bmp` providers with the expected keys/views; all Spec 12 unit suites (`lg`, `api`, `api/rest`, `api/grpc`, `mcp`, `flowspec-firewall`) and Linux `lg-next-hop-range-address-group.ci` passed on `e78b5dc8b7` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 4. API/RPC (`docs/guide/api.md`, `docs/architecture/api/birdwatcher-compat.md`, `docs/architecture/api/architecture.md`) | Verified `e78b5dc8b7` hunks against `internal/component/api/rest/server.go` (`RESTServer.handleRIB`) and `internal/component/lg/handler_api.go` (`cmdRIBBGP`, `cmdRIBBMPPeer`, `serveRoutesForPeer`, `handleAPIRoutesTable`, `handleAPIBMPRoutes`, `handleAPIRoutesExport`, `handleAPIRoutesCount`, `transformRoutes`); all tables and prose match producing code | Yes |
| 6. User guides (`docs/guide/looking-glass.md`, `docs/guide/api.md`, `docs/guide/ipsec.md`) | Verified `e78b5dc8b7` hunks against `internal/component/lg/prefix_lookup.go` (`prefixLookup.appendTo`, `receivedCommand`), `internal/component/api/rest/server.go` (`RESTServer.handleRIB`), and `internal/plugins/flowspec-firewall/register_tables.go` (`init`) | Yes |
| 12. Internal architecture (`docs/architecture/mcp/overview.md`) | Read "Auto-Generated Tools": grouping example uses living paths (`show config dump`, `show config diff`), anchored to `internal/component/mcp/tools.go -- groupCommands, buildToolDef` | Yes |
| 16 & 17. Source anchors & examples (`./bin/le-show-rib/le doc check all`) | In-repo checks passed: 574 YANG commands validated, all source anchors clean, 3189 digest anchors resolved; `git grep -n 'show bgp rib\|\| sent'` over the 6 AC-10 pages returns only `\| sent-received` | Yes |
| 1, 2, 3, 5, 7, 8, 9, 10, 11, 13, 14, 15. Non-applicable categories (No) | `git show --name-only e78b5dc8b7` over Spec 12's 6 subsystems touches no YANG config/command schema, no wire codec, no `pkg/plugin/`, no RFC protocol handler, no new plugin/metric, and no feature level change | Yes |
