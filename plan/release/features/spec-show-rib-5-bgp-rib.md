# Spec: show-rib-5-bgp-rib

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P2 |
| Subsystem | bgp |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-3-sysrib` (the envelope rules E-1..E-5, and `show rib rpf`, which must answer before `rpfLookup` goes). Lands in one implementation commit with `spec-show-rib-4-bgp-commands` (C-1): child 4 registers the engine-side `request bgp rib provider-query`, the `bgp` provider's hidden RPC, whose handler forwards to the plugin command `request bgp rib query-routes` this child declares and answers, and deletes the `show bgp rib rpf` path that forwards to `rpfLookup`, so either half alone leaves a forward with no handler. Child 4 declares the `| limit` keys `origin`, `rpki` and `stale` with their kinds; this child implements their filters (C-6). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 5 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. This child changes the `bgp-rib` plugin (`internal/component/bgp/plugins/rib`), which holds BGP's own table and answers every view of it. It turns the plugin command `show bgp rib`, which `bgp-cmd-rib` forwards to today, into one hidden plumbing command, `request bgp rib query-routes`, which `bgp-rib` alone declares and answers. The `bgp` provider's hidden RPC is child 4's engine-side `request bgp rib provider-query`, whose handler sends `| adj-rib-in` and `| pre-policy` to `bgp-adj-rib-in` and every other line to this command through `ForwardToPlugin`; child 6's `bmp` provider names its own hidden RPC, which reaches this command for `show rib bmp`. This child makes every row answer of that command the unified envelope of umbrella D-3 under child 3's rules E-1..E-5, one flat row per path, the `| best` answer included, whose `best-path` key and separate row layout are deleted; it writes `selected`, `hidden`, `hidden-reason` and `ecmp-paths` from facts `bgp-rib` records (C-3, C-4, C-7); it implements the filters of the `| limit` keys `origin`, `rpki` and `stale` that child 4 declares (C-6); it removes `rpfLookup` and its declaration, because child 3 moves the RPF lookup into `sysrib` as `show rib rpf`; it deletes the `sent` scope word, leaving `advertised` (umbrella C-2); it makes `received` the scope of a line that names none, as the approved design says ("`show rib bgp` defaults to BGP's `received` routes", `plan/post-release/features/spec-show-rib-every-protocol.md` line 135, and child 4 AC-1), where today a whole-table read with no scope answers `sent-received` (C-9); and it rewrites every refusal, fix, doctor remedy, command example and YANG description the plugin owns so that each names a living `show rib` spelling. It converts, in the same work, every reader of the `best-path` key, of the `| best` row fields and of the reshaped rows that its own envelope change breaks (the Looking Glass, the interop checkers, the fixtures, the functional tests and the docs), because a change to Ze's output converts its users in the same work (`ai/META-DECISIONS.md`, "Ze is pre-release"). Two rulings since the approval bind it. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move"): nothing in `bgp-rib` recognises or names `show bgp rib`, `show bgp rib rpf` or `| sent` afterwards. Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no authorization-profile migration is owed.

What `bgp-rib` answers today, and what this child turns it into:

| Today | What it answers today | After this child |
|-------|-----------------------|------------------|
| Plugin command `show bgp rib` (`cmdShowRIB`, `rpc show` of `ze-rib-api.yang`), reached through `bgp-cmd-rib`'s forward | Every BGP view: received, advertised (and `\| sent`), sent-received, candidates, best, reason, status, summary, count, totals, histogram, graph, and `\| limit protocol <p>` for injected tables (BMP) | The same views, served by the hidden plugin command `request bgp rib query-routes`, reached through child 4's `request bgp rib provider-query`; `bgp-rib` declares no operator path |
| `\| best` rows | `{"best-path": [...]}`, rows `family`, `prefix`, `best-peer`, `multipath-peers`, `stale`, `stale-level`, `attributes` | `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}`, one flat row per member path of BGP's selection (the best path and each multipath sibling) in the one BGP row shape (E-1, C-7) |
| Received, advertised, sent-received, candidates and injected-protocol rows | `{"routes": [...]}` with `family`, `prefix`, `peer`, `direction`, route metadata and `attributes`, no core keys, no counters; an excluded path marked by `next-hop-resolvable` or `srv6-sid-resolvable` false and `ineligible-reason`, the other exclusions unmarked | The same envelope with the counters, every row carrying the fourteen core keys (E-1) and BGP's own fields under `attributes`; every candidacy exclusion is `hidden` true with its `hidden-reason` (C-4) |
| A line that names no scope | A whole-table read answers `sent-received` (the received and the advertised rows); a lookup walk (`exact`, `covering`, `longest-match`) answers `received`; `\| limit community-list` or `\| limit as-path-list`, or `\| recursive` / `\| depth` of 2 or more over a lookup walk, answers `candidates` | Every read with no scope answers `received`, the whole table included; the automatic `candidates` scope of the inspection and provenance reads stays (C-9) |
| `\| limit origin`, `\| limit rpki`, `\| limit stale` | Do not exist | Narrow the walk by the path's ORIGIN, its RFC 6811 validation state and its stale level (C-6) |
| `\| limit protocol <p>` on an injected protocol RIB (BMP) | Refuses `\| totals` and `\| best`, takes only the keys of `validLimitKeysList` (no `longer`, `next-hop`, `table`), has no `\| hidden` or `\| ecmp` | Takes every shared `\| limit` key and every shared view of `show rib`, applied to the injected rows (C-8) |
| `show bgp rib rpf` (`rpfLookup`) | Longest-match lookup in the system Loc-RIB | Deleted here; `show rib rpf` answers it from `sysrib` (child 3) |
| Fix and doctor texts, examples, YANG descriptions | Name `show bgp rib`, `show bgp rib \| sent`, `show bgp rib \| limit protocol <p>` | Name `show rib bgp ...`, `show rib bgp \| advertised`, `show rib <p>` |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/plugin/rib-storage-design.md` - the `bgp-rib` storage, best-path selection and Loc-RIB mirror (primary design document).
  -> Constraint: the RIB owes no order between different prefixes it sends together (Design decisions); no wire emission changes here.
  -> Constraint: BGP mirrors only its best CIDR path into the Loc-RIB, with no distance and MED as the metric (`rib_bestchange.go`); bare `show rib` answers that one path, `show rib bgp` every path.
- [ ] `docs/architecture/api/commands.md` - "Design decisions".
  -> Decision: uniform route payload, BGP path attributes nested under `attributes` (2026-11-24); this child departs from its separation of route metadata and path attributes (Design documents, `departs`).
  -> Decision: no backward compatibility to earlier command spellings (2026-12-13).
  -> Constraint: `| limit` is pre-processing before any answer-replacing view (2026-12-12).
- [ ] `ai/doors/system.md`.
  -> Constraint: code that only works internal is broken ("A plugin can run in another process"): the hidden command answers alike in-process and forked.
  -> Constraint: every RPC carries a YANG registration ("One schema, one command registry, every interface"): the hidden command has its YANG node.

**Key insights:**
- `bgp-rib` already answers every BGP view from the declared pipe list alone (`showPipeline`), so serving a provider changes the command's name and the rows it writes, not how it selects or walks routes.
- `rpfLookup` reads only `loc.LPM(fam, addr)` on the system Loc-RIB, never BGP's table, so deleting it loses nothing once `sysrib` answers `show rib rpf` (child 3, its A-1).
- The Loc-RIB discards a producer's protocol distance: BGP offers none, and the Loc-RIB ranks a BGP path at the `rib { distance { } }` value for its class (`mirrorToLocRIB`). BGP holds no distance to show, so its rows write `distance` as `null` (E-1), and bare `show rib` reports the distance the Loc-RIB applied.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `cmdShowRIB` (`show bgp rib`) is registered by `registerPipelineCommand` and answered by `showPipeline` after `refuseRouteReadArguments`; the builtin table maps `show bgp rib rpf` to `rpfLookup`, which takes `family <f> address <a>`, refuses a non-CIDR family, and answers `source`, `family`, `found`, `matched-prefix`, `next-hop`, `distance`, `metric` from `loc.LPM`; its refusal names `show bgp rib rpf`; `fixShowRIBStatus` is `ze show bgp rib | status`.
- [ ] `internal/component/bgp/plugins/rib/rib.go` - `commandDecls`: `cmdShowRIB` with address fields `address`, `peer`, `best-peer`, `next-hop` and `ribShowExamples()` (five examples spelled `show bgp rib ...`); `show bgp rib rpf` with address fields `source`, `next-hop` and `ribRPFExamples()`; the plumbing commands are hidden by the `ze:hidden` of their YANG nodes.
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline.go` - `showRow` and `serializeRouteItem` write `family`, `prefix`, `peer`, `direction`, `origin-*` for a local row, `path-id`, `add-path`, stale marks, the `best` mark, the next-hop and SRv6 SID ineligibility marks, the age, and `attributes` (the next hop inside `attributes` on an advertised row); `showRowsEnvelopeKey` is `routes`; `scopeKeywords` takes `advertised` and `sent` to `scopeSent`; `showPipeline` refuses `| best` with `| limit protocol`, `| reason` without `| best`, two protocols, each with a `show bgp rib ...` fix.
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline.go` - `parsePipelineOperations` (line 1658) starts from `scope := scopeSentReceived`; when the line names no scope, it ends by setting `scopeCandidates` for an inspection read (`inspection`, set by `| limit community-list` or `as-path-list`), `scopeCandidates` for a provenance expansion (`| recursive`, or `| depth` of 2 or more) over a walk that is not `wholeTableRead`, and `scopeReceived` for any other walk that is not `wholeTableRead`; a whole-table read with no scope therefore keeps `sent-received`.
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline_best.go` - `bestPathEnvelopeKey` is `best-path`; `bestResult` is `family`, `prefix`, `best-peer`, `multipath-peers`, `stale`, `stale-level`, `attributes`; `bestRowWriter` refills one buffer per walk; `bestPipeline` streams the rows or folds them for a terminal stage; `| best | reason` answers `best-path-reason`; its key refusals name `show bgp rib | limit ...`.
- [ ] `internal/component/bgp/plugins/rib/rib_inject.go` - `showProtocolPipeline` answers `| limit protocol <p>` from `ribInPool` (BMP), `{"routes":[]}` when empty; `parseProtocolOperations` refuses a scope (`refuseProtocolScope`, naming `show bgp rib | limit protocol <p>`) and `| totals` (naming `show bgp rib | totals`) and an inspection policy under `| limit`, then hands the rest to `parsePipelineOperations`, whose keys are `validLimitKeysList` (`rib_pipeline.go` line 1648: `peer`, `asn`, `family`, `prefix`, `exact`, `covering`, `longest-match`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `protocol`), so the shared keys `longer`, `next-hop` and `table` are not taken on a protocol RIB, and `showPipeline` refuses `| best` with `| limit protocol`; no `| hidden` or `| ecmp` view exists on it.
- [ ] `internal/component/bgp/plugins/rib/rib_bestchange.go` - `mirrorToLocRIB` inserts only BGP's best CIDR path (and its equal-cost set) into the Loc-RIB, "No distance and Metric carries MED. The Loc-RIB ranks the path at the distance `rib { distance { } }` declares for its class"; `isSRv6Ineligible` excludes a path whose Prefix-SID carries SRv6 Service TLVs but no valid SID (RFC 9252 Section 7).
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `candidateAdmittedWithSelf` (line 1975) excludes a stored path from the decision process for three reasons, in order: an applied import denial (`peerRIB.SourcePolicyEligible`, RFC 8212 Section 3), an invalid SRv6 SID (`isSRv6Ineligible`, RFC 9252), a NEXT_HOP that is one of this speaker's own addresses (RFC 4271 Section 5.1.3, logged under `codeDoctorBGPNextHopSelfExcluded` with the fix `fixShowBGPRIB`); the candidate walks call `validationEligible` before it, which excludes a path the receive gate holds ineligible (RPKI or ASPA validation, `rib_validation.go`).
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline_bestfact.go` - `markNextHopFacts` marks a non-best received row whose next hop or SRv6 Service SID fails forwarding admission; `writeNextHopIneligible` and `writeSRv6SIDIneligible` write `next-hop-resolvable` or `srv6-sid-resolvable` false and `ineligible-reason` (`next-hop-unresolvable`, `srv6-sid-unresolvable`); no row marks the other exclusions.
- [ ] `internal/component/bgp/plugins/rib/ribout_entry.go` and `rib.go` (line 1355) - each Adj-RIB-Out entry records `Selected`, read from the sent event's `bgptypes.SelectedMeta`, beside `ConfigStatic` and `DirectOrigin`; `newOutboundSource` (`rib_pipeline.go`, line 445) walks `r.ribOut` for `| advertised`; `rib_replay.go` (line 920) treats a locally originated entry that is neither `ConfigStatic` nor `Selected` as a direct row, sent outside the election.
- [ ] `internal/component/bgp/plugins/rib/storage/routeentry.go` - `StaleLevel` (0 fresh, 1 GR-stale under RFC 4724), `ReceivedLLGRStale`, `AdvertisedStaleLevel` (the higher of the two) and `DepreferenceThreshold` (2, the level at and above which a path is LLGR-stale under RFC 9494); `writeStaleFact` writes `stale` and `stale-level` for a level above 0.
- [ ] `internal/component/bgp/plugins/rib/rib_validation.go` - `validationEligible` asks the receive gate per route through `ribevents.RouteEligible`, and the batch walks through `ribevents.RouteEligibleBatch`; `bgp-rib` holds no RFC 6811 validation state of its own.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_validation.go` - the receive store keeps each installed route's RFC 6811 state in `RawRoute.ValidationState` (`ValidationNotValidated` 0, `ValidationValid` 1, `ValidationNotFound` 2, `ValidationInvalid` 3, `ValidationPending` 4).
- [ ] `internal/core/bgp/ribevents/gate_remote.go` - `EligibilityQuery`, `EligibilityRequest`, `EligibilityAnswer` and `GateDispatch` carry the receive gate's per-route questions across the process boundary to the gate owner's command, batched by `EligibilityBatchMax`; `askGateOwner` presets every answer false and only logs (`logRemoteRefusal`) when `askGateChunk` fails on a dispatch error, a `GateLookupTimeout`, a status other than `done`, a `pending` answer or a short count: the caller gets no error.
- [ ] `internal/core/bgp/ribevents/validation.go` - `RouteEligibleBatch` has no error path; `unservedValidation` (validation enabled in another process that serves no command) answers every query false.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_publication_owner.go` - `failValidationOwner` records the terminal cause and registers `refuseValidationRoute` / `refusePresentRoute` (always false) as the lookup until shutdown; `validationFailure` answers the cause.
- [ ] `internal/component/plugin/server/command.go` - a plugin command is authorized as a write (`isAuthorized(..., false)`, line 1996); `internal/component/authz/authz.go` `builtinReadOnlyProfile` has `Edit: Section{Default: Deny}`, so `read-only` is refused every plugin command.
- [ ] `standards/rfc/full/rfc9252.txt` - Section 7 ("Error Handling") holds "The path having any such Prefix-SID attribute without any valid SRv6 SID information MUST be considered ineligible during the selection of the best path", which `isSRv6Ineligible`'s own comment cites; the comment above its call in `candidateAdmittedWithSelf` (`rib_commands.go` line 1980) says Section 5, a stale citation this child corrects to Section 7. Section 5 holds the SID resolvability check (`srv6-sid-unresolvable`).
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline_covering.go` - the covering, exact and longest-match refusals on the sent scope and on `| best` name `show bgp rib | received | limit ...` and `show bgp rib | limit ...`.
- [ ] `internal/component/bgp/plugins/rib/yang/ze-rib-api.yang` - `rpc show` describes the scopes `| received`, `| sent`, `| advertised`, `| sent-received`, `| candidates` and the views; `internal/component/bgp/plugins/rib/yang/ze-rib.yang` - the `rib` state containers' descriptions name `show bgp rib`, `show bgp rib | status`, `| received` and `| sent`.
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` - `cmdRibShow` (`show bgp rib`) and `cmdRibRPF` (`show bgp rib rpf`) are the names `bgp-cmd-rib` forwards to `bgp-rib`; `fieldBestPeer` is `best-peer`; `pipeOpSent` is declared (child 4's subsystem, read for the forwarding target and the shared field names).
- [ ] `internal/component/lg/handler_ui.go` - `bestPathEnvelopeKey` (`best-path`), `bestPathPeerKey` (`best-peer`), `normalizeBestPathRows` lifts the attributes, copies `best-peer` to `peer-address`, sets `best`; `test/plugin/lg-best-table.ci` checks the copy.
- [ ] `internal/le/interoplab/bgp/check_srv6_resolvability.go` - `srv6ResolvabilityRequireBestVPN` decodes `{"best-path": [...]}` and matches `best-peer`.
- [ ] The other readers, found by `git grep` for `"best-path"` and `best-peer` on 2026-12-15:
  - `internal/component/lg`: `extract_routes_test.go`, `handler_api_pagination_test.go`, `ribfake_test.go`.
  - `internal/le/interoplab/bgp`: `ze_piped_rows.go` (`zeBestPathRowsKey`), `check_best_route_transit_predicate.go`, `check_rpki_reload.go`, and the tests `check_best_route_transit_test.go`, `check_srv6_resolvability_test.go`, `ze_piped_rows_test.go`.
  - `internal/test/fixture`: `plugin_fixture_04_bmp_locrib_order.go`, `plugin_fixture_06_fib.go`, `plugin_fixture_07_fib.go`, `plugin_fixture_10.go`, `plugin_fixture_13_rib.go`, `plugin_fixture_15_show.go`, `policy_final_alternate.go`, `register_show_rib_best_addpath.go`, `rfc4271_next_hop_daemon_fixture.go`, `rfc8212_policy.go`, `rfc8212_reload_observe.go`, `rpki_selected_revalidation.go`, `static_kernel_igp_cost_fixture.go`, `sysrib_bgp_metrics_daemon_fixture.go`, `constants.go` (`fieldBestPeer`).
  - The declarations of `show bgp rib` and their tests, which child 4 deletes and redeclares on the `bgp` provider in the same commit (C-1), with the field names this child gives the rows: `internal/component/bgp/plugins/cmd/rib/rib.go` (`fieldBestPeer`, the `| best` columns), `rib_shape_test.go`, `rib_stage3_test.go`; `internal/component/bgp/plugins/cmd/peer/peer_shape_test.go`, `summary_test.go`; `internal/plugins/help/help_command_plugin_test.go`.
  - `internal/component/bgp/plugins/gr`: `real_rib_test.go` `requireStale` reads `routes[0]["stale-level"]` and `routes[0]["stale"]` at the top of a received row (lines 171-172), under a comment saying the stale level sits on the route row and never under its path attributes; found by `git grep` for `"stale-level"` on 2026-12-15.
  - Functional tests naming the key or the field: `test/plugin/lg-best-table.ci`, `paths-limit-outbound-best-path.ci`, `rib-structured-tree.ci`, `show-rib-best-walk.ci`, `bestpath-reason.ci`, `bgp-rs-fastpath.ci`, `bmp-lg-bestpath-isolation.ci`, `bmp-locrib-external-refuses.ci`, `bmp-locrib.ci`, `fib-ecmp-realtime.ci`, `fib-rib-event.ci`, `peer-rib-to-disable-feeds-scripts-only.ci` (the grep is repeated over `test/`, `docs/`, `demos/` at implementation).

**Behavior to preserve:**
- Every view `show bgp rib` answers today stays answerable through `show rib bgp` (child 4's provider) and `show rib bmp` (child 6's), with no field of today's rows lost: each moves to a core key or under `attributes`.
- Best-path selection, multipath, the Loc-RIB mirror, the streamed walk that answers a million rows with one reused row buffer, and the bounded collapse of a short walk (`CollapseRecords`) are unchanged.
- `clear bgp rib in|out|out-excluding-owner`, `request bgp rib inject|withdraw|fastpath` and every other `bgp-rib` command keep their paths.
- The answer-replacing views (`| status`, `| summary`, `| count`, `| totals`, `| histogram`, `| graph`, `| reason`) keep their answers; only their refusal texts change.

**Behavior to change:**
- `bgp-rib` serves its table through the hidden plugin command `request bgp rib query-routes`, which it alone declares and answers, and declares no operator path.
- Every row answer is the D-3 envelope with the E-5 counters; every row carries the fourteen core keys (E-1) and BGP's own fields under `attributes`; `| best` answers in it, one flat row per member path, `best-path` is gone.
- `selected` comes from the recorded fact of each row (C-3); every candidacy exclusion is `hidden` with its `hidden-reason` (C-4); `ecmp-paths` is the member count of BGP's equal-cost set (C-7).
- `| limit origin`, `| limit rpki` and `| limit stale` narrow the walk (C-6).
- `rpfLookup`, its builtin entry, its declaration and its examples are deleted.
- The protocol pipeline of an injected protocol RIB (`show rib bmp`, any injected protocol) takes every shared `| limit` key and every shared view, applied to the injected rows (C-8).
- `sent` is no longer a scope word; `advertised` is.
- A line that names no scope reads `received`, a whole-table read included (C-9); a line wanting the received and the advertised rows names `| sent-received`.
- Every text the plugin owns names living spellings only.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Unified BGP RIB pipeline | `internal/component/bgp/plugins/rib/rib_commands.go` `registerPipelineCommand`, `internal/component/bgp/plugins/rib/rib_pipeline.go` `showPipeline` | Answers every view of BGP's table from the declared pipe list | Extended: the same pipeline answers under the hidden command's name; no second pipeline |
| Hidden plugin-to-plugin plumbing commands | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls` (`request bgp adj-rib-in query-routes`), `internal/component/bgp/plugins/rib/rib.go` `commandDecls` (plumbing hidden by `ze:hidden`), `pluginserver.Dispatcher.ForwardToPlugin` | `bgp-cmd-rib` forwards views to hidden commands on `bgp-adj-rib-in` | Used: `bgp-rib` alone declares and answers the plugin command `request bgp rib query-routes` the same way; child 4's engine-side `request bgp rib provider-query` (the `bgp` provider's hidden RPC) forwards to it, and child 6's `bmp` hidden RPC reaches it for injected tables |
| Candidacy exclusion | `internal/component/bgp/plugins/rib/rib_commands.go` `candidateAdmittedWithSelf`; `rib_validation.go` `validationEligible` | Excludes a stored path from the decision process: RFC 8212 import denial (`SourcePolicyEligible`), RFC 9252 invalid SRv6 SID (`isSRv6Ineligible`), RFC 4271 Section 5.1.3 self NEXT_HOP; the receive gate's validation ineligibility before it | Extended: it returns which exclusion applied, so the row encoder writes `hidden` true and the one `hidden-reason` from the same decision the election made, never from a second judgment (C-4) |
| Next-hop and SID resolvability marks | `internal/component/bgp/plugins/rib/rib_pipeline_bestfact.go` `markNextHopFacts`, `writeNextHopIneligible`, `writeSRv6SIDIneligible` | Mark a received row whose next hop or SRv6 Service SID fails forwarding admission with `next-hop-resolvable` / `srv6-sid-resolvable` false and `ineligible-reason` | Replaced: the same facts become `hidden` true and `hidden-reason` `next-hop-unresolvable` / `srv6-sid-unresolvable`; the three old keys are deleted, not kept beside them (C-4) |
| Recorded selection of an advertised path | `internal/component/bgp/plugins/rib/ribout_entry.go` `ribOutEntry.Selected`, set in `rib.go` from `bgptypes.SelectedMeta` | Records per Adj-RIB-Out entry whether the election chose the path sent; a direct or `ConfigStatic` row is sent outside the election with `Selected` false | Used: an advertised row's `selected` is that recorded fact (C-3) |
| Recorded election winners and multipath set | `internal/component/bgp/plugins/rib/rib_pipeline_bestfact.go` `markBestFacts`, `bestFactOf`; `RouteItem.MultipathPeers` | Marks a received row best or not from the recorded winner; the best walk carries the multipath siblings | Used: `selected` on received, candidate and best rows, and the member count `ecmp-paths` (C-7) |
| Stale levels | `internal/component/bgp/plugins/rib/storage/routeentry.go` `AdvertisedStaleLevel`, `DepreferenceThreshold` | One stale level per path, GR below the threshold, LLGR at or above it | Used: `\| limit stale gr\|llgr` judges that level (C-6) |
| Shared ORIGIN predicate | `plan/release/features/spec-show-rib-11-bgp-received.md` C-4, the core leaf `internal/core/bgp/attrmatch` | Does not exist today: child 11, which lands in the same commit as this child, creates it and owns it, with the COMMUNITIES membership test that replaces `poolContainsCommunity` | Used: the `\| limit origin` filter this child owns compares the ORIGIN word through it, so no ORIGIN match is written in `bgp-rib` (C-6) |
| Receive gate query | `internal/core/bgp/ribevents/gate_remote.go` `EligibilityQuery`, `EligibilityAnswer`, `GateDispatch`; `validation.go` `RouteEligibleBatch` | Asks the receive store, in process or across the boundary, whether each route is eligible or present; every answer it cannot obtain (dispatch error, timeout, non-`done` status, `pending`, short count, the stopped store's refuser, `unservedValidation`) is written false, fail closed, with no error to the caller | Extended: a query may ask for the route's RFC 6811 state, which the receive store answers from `RawRoute.ValidationState` in `states` (with `unavailable`); a separate state batch returns an error instead of a default, and `\| limit rpki` refuses on it (C-6). The eligibility batch and its fail-closed defaults are unchanged. No second channel to the receive store |
| Route row encoders | `internal/component/bgp/plugins/rib/rib_pipeline.go` `showRow`, `serializeRouteItem`; `internal/component/bgp/plugins/rib/rib_pipeline_best.go` `bestResult`, `bestRowWriter` | Two row layouts: the received/advertised row and the best row | Replaced: one BGP row layout writes the core keys and `attributes` for every view; `bestResult` and the `best-path` key are deleted, not kept beside it; the reused row buffer of `bestRowWriter` serves the one layout |
| Uniform route payload | `docs/architecture/api/commands.md` (2026-11-24 row) | BGP path attributes nested under `attributes` on `show bgp rib` and `\| best` | Extended to the D-3 core keys and the counters; departed from where it keeps BGP's route metadata apart from its path attributes (C-2) |
| Envelope rules | `plan/release/features/spec-show-rib-3-sysrib.md`, "Envelope rules" E-1..E-5 | Bind every `show rib` producer | Applied: the null rule, `selected` as BGP's choice, `table` `default`, canonical `family`, counters (the BGP row table below) |
| Loc-RIB RPF lookup | `internal/component/bgp/plugins/rib/rib_commands.go` `rpfLookup` | Serves `show bgp rib rpf` | Deleted; child 3 adds `show rib rpf` in `sysrib` |
| Injected protocol tables | `internal/component/bgp/plugins/rib/rib_inject.go` `showProtocolPipeline`, `parseProtocolOperations` | Answers `\| limit protocol <p>` for BMP; refuses a scope, `\| totals`, `\| best` and an inspection policy, and takes only the keys of `validLimitKeysList` | Kept as the back end child 6's `bmp` provider reaches through the hidden command; its rows take the same envelope and its refusals name `show rib <p>`. Extended: it takes every shared `\| limit` key and every shared view, applied to the injected rows (C-8, AC-17); the scope refusal stays |
| Shared `\| limit` keys and views | `plan/release/features/spec-show-rib-3-sysrib.md` (the shared keys and views of `show rib`); `plan/release/features/spec-show-rib-1-command-providers.md` (the views reaching a provider) | `sysrib` declares the shared keys of `show rib` (`protocol`, `family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`) and its shared views (`\| best`, `\| hidden`, `\| ecmp`, `\| status`, `\| summary`, `\| count`, `\| totals`, `\| histogram`), which reach every provider's hidden RPC | Applied to the protocol pipeline as to BGP's own: one filter per key over the row's core keys, no second implementation per protocol (C-8) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The hidden command is reached through `ForwardToPlugin`, in-process or forked; AC-10 proves the forked answer is identical |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Every RPC carries a YANG registration." | agrees | `rpc show` of `ze-rib-api.yang` becomes the hidden query RPC; its command node is hidden by `ze:hidden` |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/rib` (primary design document) | "The RIB owes no order between different prefixes it sends together" | agrees | No wire emission change; only command answers change |
| `docs/architecture/route-selection.md` | Design decisions | derived | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | No resolution change; a path whose next hop does not resolve is shown as `hidden` with `hidden-reason` `next-hop-unresolvable` (C-4) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject and stops" | agrees | `bgp-rib` declares no operator path; scope and views stay pipe operations |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it" | agrees | `\| best`, the scopes and the views keep their meaning; the provider dispatch that departs from this row is child 1's |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No restart or storage change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | The envelope counters render above `routes`; JSON keeps its shape |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No `show bgp` command changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree" | agrees | BGP's table is one subject reached as `show rib bgp`; heavy rows stay a lazy streamed walk |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Unchanged views; only their refusal fixes change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | Every answer is a list of rows; the `\| best` rows stay a list under `routes` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | None of those peer-row commands changes; a route row's `peer` moves under `attributes` (C-2) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Uniform route payload shape and pipe lookup: Nest `show bgp rib` path attributes under `attributes` to match `show bgp rib best` uniformly (separating route metadata from BGP path attributes on both commands), and teach pipe operators (`display`, `where`, `resolve`, `origin`) nested attribute lookup." | departs | The nesting and the nested lookup stay, and the best row and the other rows become one layout. The separation does not: the route metadata every protocol shares becomes the D-3 core keys at the top of the row, and BGP's own route metadata (`peer`, `direction`, `path-id`, `add-path`, `raw-nlri`, the stale marks, `origin-*`) moves under `attributes` beside the path attributes, because D-3 (approved 2026-12-13) nests every protocol-only field there (C-2). Thomas agreed to this departure on 2026-12-15 (C-2). This child's implementation edits the row to match, in the same work as the change it describes (umbrella D-7) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command that has `\| limit` keys declares one default selector" | agrees | No selector is declared or changed by `bgp-rib`; child 4 declares the provider's |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names a view that command registers" | agrees | No view registration changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | `refuseRouteReadArguments` keeps refusing leftover words reaching the hidden command, naming `show rib bgp` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | The keys and their kinds are child 4's declarations; `bgp-rib` judges nothing a kind already judged |
| `docs/architecture/api/commands.md` | Design decisions | derived | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | Every row writes the canonical family (E-4) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `bgp-rib` keeps no `show bgp rib`, no `show bgp rib rpf`, no `sent`, and no text names them (AC-6, AC-8) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view" | agrees | No view or child is registered by `bgp-rib` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a child command" | agrees | No child command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | The longest-match, exact and prefix walks of `bgp-rib` are unchanged; the row's `show bgp rib` wording is children 3 and 4's |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`\| limit` is pre-processing" | agrees | `bgp-rib` applies every `\| limit` to its walk before the view, as today; its reordering fixes name `show rib bgp` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject, `show bgp peer`" | agrees | The row leaves the RIB to `show rib`, which this child serves |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` answers the peer rows themselves" | agrees | No peer-row change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp \| summary` answers the BGP summary" | agrees | No summary change; child 4 converts its `fetchRIBSummary` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No summary change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No history change |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived | "A keyed `\| limit` key that declares a value check completes its value from that declaration" | agrees | No key or completion change; the hidden command is not completed |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` (primary design document) | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass start change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` (primary design document) | "Login form + session cookie (matching the web UI)" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` (primary design document) | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No authentication change; the looking glass only reads the reshaped rows |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` (primary design document) | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | The looking glass keeps dispatching under the user's identity; the spelling it sends is child 4's |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` (primary design document) | "A browser that presents no credential to the web UI" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` (primary design document) | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth mode change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` (primary design document) | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No transport change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` (primary design document) | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No transport change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from starting" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | No listener change |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/bgp` (primary design document) | "For Codex CLI, use the in-process adapter and verified reads" | agrees | No hook change; the checkers only decode the reshaped rows |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No suite selection change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No comparison change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | No helper change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change; an advertised row shows the next hop the chain produced |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | The RIB keeps holding the boot; only its command answers change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No mandatory-entry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | No boot-failure change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling" | agrees | No failure-handling change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour retry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No Loc-RIB or label change; BGP's labels stay under `attributes` |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | The hidden command is plumbing; operators reach the table through `show rib bgp`, a read command `read-only` covers |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | No engine operation is added; the hidden command is a plugin command |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "a plugin that only an optional dependency edge loads" | agrees | No boot dependency change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No bus grant change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | No config display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `receive > from` list limits who may address a participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator wrote" | agrees | No bus display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution change; rows of routes kept out of the RIB stay absent from it |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail selection change; `path-id` moves under `attributes` |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | No role graph change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | `bgp-rib`'s declarations stay pure values |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | No editor change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | No editor change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start interfaces first, then configured SSH independently of BGP" | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start eligible routing protocols in ascending order of configured `rib distance`" | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start configured SSH without waiting for VPP firewall programming" | agrees | No SSH change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Stagger eligible routing protocol starts by one second" | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | No apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | No apply order change; the distance stays the Loc-RIB's, so BGP rows write `distance` null |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No encoding change |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | No rebuild change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | No fleet change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | No fleet change; the fleet metric source command keeps its path |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived | "For a declared device that has never connected" | agrees | No fleet change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers" | agrees | No GR config change; the stale marks move under `attributes` |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement" | agrees | No advertisement change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard communities" | agrees | No advertisement change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No refresh change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB switch change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request `base64`" | agrees | No event format change |
| `docs/architecture/resolve.md` | Design decisions | derived | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver change |
| `docs/features/dns-resolver.md` | Design decisions | derived | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver change |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derived | "When Ze does not believe the host has enough resources for VPP to remain stable" | agrees | No VPP change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "restrict each `dynamic` address group to at most one firewall table" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | No firewall change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Replace `firewall domain-group` with an address group" | agrees | No address-group change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Move the bounded change log for sourced address groups" | agrees | No address-group history change |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No egress change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Configuration restore uses the active saved filter records in an existing backup" | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Keep the BGP graceful-restart marker beside the database" | agrees | No marker change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | No dampening change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "A peer's link scope is published by the watch fan-out" | agrees | No link-scope change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "Every Go command le starts, a test run included, keeps its temp dirs in one directory" | agrees | No temp-dir change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry" | agrees | No cache change |
| `docs/architecture/config/system-update.md` | Design decisions | derived | "A Ze release is named YY.WW.DR" | agrees | No release naming change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process whose full readback matches" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "resolves on the VPP lifecycle's two recovery forms" | agrees | No PPPoE change |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived | "The automatic update is for Linux only" | agrees | No update change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang we pre-compiled" | agrees | The renamed RPC regenerates through the normal YANG build |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventions" | agrees | No key binding change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No config node moves; only descriptions in `ze-rib.yang` are reworded |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD leaf change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD grammar change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | No session verb change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address-matching config leaf is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No policy commit validation change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | No blocking-rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody, as the literal" | agrees | No blocking-rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of its entries" | agrees | No address-group leaf change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members" | agrees | No address-group reference change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No policy group name change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | No firewall family check change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service ACL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access" | agrees | No service ACL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | No management access change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No address-group schema change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No address-group URL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No modifier change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No inversion change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No inversion change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Child 4's engine-side `request bgp rib provider-query` (the `bgp` provider's hidden RPC, reached by child 2's provider dispatch for `show rib bgp ...` and `show rib | limit protocol bgp ...`) forwarding every line but `| adj-rib-in` and `| pre-policy`, with the command-owned pipe stages, to the plugin command `request bgp rib query-routes`; child 6's `bmp` hidden RPC forwarding `show rib bmp ...` to it as `| limit protocol bmp`.

### Transformation Path
1. **Registration.** `bgp-rib` alone declares the plugin command `request bgp rib query-routes`, hidden by the `ze:hidden` of its YANG node, with the pipe list as its input; it declares no `show` path, and no engine-side registration carries this name.
2. **Pipeline.** `showPipeline` reads the declared pipe operations as today: scope (`received`, `advertised`, `sent-received`, `candidates`), `| best`, `| limit` keys (with `origin`, `rpki`, `stale`), the answer-replacing views. A line that names no scope starts from `received` (C-9): `parsePipelineOperations` starts from `scopeReceived`, and its branch that set `received` only for a lookup walk is deleted, now that the start value says it; the inspection and provenance branches that pick `candidates` stay.
3. **Facts.** After a buffered walk gives its locks back, the fact steps mark each row: the recorded winner and multipath set (`selected`, `ecmp-paths`), the candidacy exclusion (`hidden`, `hidden-reason`), and, only when `| limit rpki` is typed, the RFC 6811 state asked of the receive gate in batches.
4. **Rows.** One BGP row encoder writes each route: the core keys of the BGP row table below, BGP's own fields under `attributes`, one flat row per member path.
5. **Answer.** The walk streams rows under `routes` with one reused buffer; the counters close it; a short walk collapses to one document of the same shape.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `bgp-cmd-rib` (`request bgp rib provider-query`) / `bgp-bmp` -> `bgp-rib` | `Dispatcher.ForwardToPlugin` to the plugin command `request bgp rib query-routes`, in-process or forked | No |
| `bgp-rib` -> `bgp-adj-rib-in` (receive gate) | `ribevents` gate query, in process or by `GateDispatch` to the gate owner's command, for the RFC 6811 state under `\| limit rpki` | No |

### Changed-Wire Census

**Search evidence:** `git grep` on 2026-12-15 for `"best-path"`, `best-peer`, `show bgp rib` and `| sent` over `internal`, `cmd`, `pkg`, `test`, `docs`, `demos`, `website`. Positive controls: `internal/component/bgp/plugins/rib/rib_pipeline_best.go` `bestPathEnvelopeKey` and `internal/component/lg/handler_ui.go` `bestPathEnvelopeKey`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Plugin command `show bgp rib` | writer | `internal/component/bgp/plugins/rib/rib_commands.go` `cmdShowRIB`; `rib.go` `commandDecls`; `yang/ze-rib-api.yang` `rpc show` | Registers and serves the command | Renamed to the hidden `request bgp rib query-routes`; nothing in `bgp-rib` declares `show bgp rib` |
| Plugin command `show bgp rib` | reader | `internal/component/bgp/plugins/cmd/rib/rib.go` `cmdRibShow` forward; `internal/component/bgp/plugins/bmp/cmd_show_view.go` `branchRIB` | Forward to it | Retargeted by child 4 (same commit, C-1) and child 6 |
| Plugin command `show bgp rib rpf` | writer | `rib_commands.go` builtin entry and `rpfLookup`; `rib.go` declaration and `ribRPFExamples` | Serves the RPF lookup | Deleted; `show rib rpf` in `sysrib` (child 3) |
| Plugin command `show bgp rib rpf` | reader | `internal/component/bgp/plugins/cmd/rib/rib.go` `cmdRibRPF` forward | Forwards to it | Deleted by child 4 in the same commit (C-1) |
| `\| best` envelope and row | writer | `rib_pipeline_best.go` `bestPathEnvelopeKey`, `bestResult`, `bestRowWriter` | `best-path`, `best-peer`, `multipath-peers` | Replaced by `routes`, the counters and the one BGP row (AC-3) |
| `\| best` envelope and row | reader | `internal/component/lg/handler_ui.go` `normalizeBestPathRows` and its tests; `internal/le/interoplab/bgp` `check_srv6_resolvability.go`, `ze_piped_rows.go`, `check_best_route_transit_predicate.go`, `check_rpki_reload.go` and their tests; `internal/test/fixture` (the files in Current Behavior); the `.ci` tests in Current Behavior; docs | 24 Go files and the `.ci` tests read the key or `best-peer` | Converted in this work to `routes`, `selected`, `attributes.peer` and `ecmp-paths` (AC-9). The `show bgp rib` declarations and their tests that name `best-peer` (`cmd/rib`, `cmd/peer`, `help`) are converted by child 4, which deletes and redeclares them in the same commit |
| BGP route rows | writer | `rib_pipeline.go` `showRow`, `serializeRouteItem`, `showRowsEnvelopeKey`; `rib_inject.go` `showProtocolPipeline` | Rows with top-level route metadata, no core keys, no counters | Reshaped (AC-4) |
| BGP route rows | reader | The readers of received and advertised rows in `internal/component/lg`, `internal/le/interoplab/bgp`, `internal/test/fixture`, `test/plugin` (`peer`, `direction`, `best`, `age`, `stale` read at top level), and `internal/component/bgp/plugins/gr` `real_rib_test.go` `requireStale` (`stale`, `stale-level` read at top level) | Same grep, the row keys; `git grep` for `"stale-level"` | Converted in this work (AC-9); child 4 converts the spelling those senders send, and child 14 the command name `real_rib_test.go` sends, in the same commit |
| Scope of a line that names none | writer | `rib_pipeline.go` `parsePipelineOperations` (`scope := scopeSentReceived`, and the no-scope branches at its end) | A whole-table read with no scope answers `sent-received` | Changed to `received` (AC-18, C-9); the inspection and provenance `candidates` defaults stay |
| Scope of a line that names none | reader | Every sender of a whole-table read with no scope that expects the advertised rows too: the REST family route (`internal/component/api/rest/server.go` `handleRIB`), the interop checkers (`zeShowBGPRIB`), the fixtures | `parsePipelineOperations`; children 12 and 13 trace each line from it | Converted by child 12 (D-7, AC-3: the REST family route names `\| sent-received`) and child 13 (D-2, AC-2: a line that relied on the whole-table default names `\| sent-received`, one that relied on the inspection default names `\| candidates`), in the same commit |
| Row keys `next-hop-resolvable`, `srv6-sid-resolvable`, `ineligible-reason` | writer | `rib_pipeline_bestfact.go` `writeNextHopIneligible`, `writeSRv6SIDIneligible` | Mark an unresolvable next hop or SRv6 SID on a received row | Replaced by core `hidden` and `hidden-reason` (AC-4, C-4) |
| Row keys `next-hop-resolvable`, `srv6-sid-resolvable`, `ineligible-reason` | reader | `internal/le/interoplab/bgp/check_srv6_resolvability.go` and its test; `internal/test/fixture/srv6_bestpath_fixture.go`, `pending_refusal_daemon_fixture_test.go`; `test/plugin/rib-unresolved-next-hop-visibility.ci`; the rib package tests `rfc9252_srv6_resolvability_test.go`, `rib_next_hop_visibility_test.go`; `docs/architecture/route-selection.md`, `docs/features/srv6.md`, `test/interop/scenarios/bgp-srv6-resolvability-frr/README.md` | `git grep` for the three keys on 2026-12-15 | Converted in this work to `hidden` and `hidden-reason` (AC-9) |
| Scope word `sent` | writer | `rib_pipeline.go` `scopeKeywords`; `yang/ze-rib-api.yang` and `yang/ze-rib.yang` descriptions | Accepts and documents `sent` | Deleted; `advertised` stays (umbrella C-2) |
| Scope word `sent` | reader | Operators; `internal/component/bgp/plugins/cmd/rib/rib.go` `pipeOpSent` declaration (child 4); `rib_pipeline_*_test.go` calls with `sent` | Declares and sends `sent` | Child 4 deletes the declaration; this child converts its own tests to `advertised` |

### Integration Points
- `Dispatcher.ForwardToPlugin` from child 4's `request bgp rib provider-query` handler in `bgp-cmd-rib` and from child 6's `bmp` hidden RPC to `request bgp rib query-routes`.
- Child 2's refusal of a provider's hidden RPC typed by an operator, which covers `request bgp rib provider-query`.
- The receive gate's query (`ribevents`), answered by `bgp-adj-rib-in`, for the RFC 6811 state under `| limit rpki`.
- The `routes` envelope generic pipes (`| where`, `| sort`, `| select`) read after the provider answers, with nested `attributes` lookup.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The operator reaches the table only through `show rib bgp` / `show rib bmp`, child 1's partition and child 2's dispatcher |
| No unintended coupling (components stay isolated) | Yes | `bgp-rib` imports no `sysrib` code; it follows the envelope rules as a contract |
| No duplicated functionality (extends existing, does not recreate) | Yes | One pipeline, one row encoder; the second row layout is deleted |
| Zero-copy preserved where applicable (refs, not copies) | Yes | The streamed walk keeps one reused row buffer for the one row layout |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | The hidden command is declared in `bgp-rib`'s own registration and YANG |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | No list outside `bgp-rib` learns the command name except the forwarders that name it, as they name the adj-rib-in plumbing commands |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `rpfLookup` needs no BGP state, so `show rib rpf` answers every query it answered | `rpfLookup` reads only `loc.LPM`; child 3 A-1 | An RPF query would lose an answer | Child 3 `TestShowRibWithoutBGPBuild`; AC-7 here | unvalidated |
| A-2 | Every field of today's BGP rows has a core key or an `attributes` slot, so nothing is lost | Current Behavior field lists; D-3 | A row fact would vanish | `TestBGPRowCoreKeysAndAttributes` (AC-4) | unvalidated |
| A-3 | Children 4 and 5 land in one commit | Depends row; C-1 | A forward with no handler between the two | The implementation commit | unvalidated |
| A-4 | `ribOutEntry.Selected` is false exactly on rows sent outside the election | `rib.go` reads `bgptypes.SelectedMeta`; `rib_replay.go` treats a local, non-`ConfigStatic`, unselected entry as direct | An advertised row's `selected` would misreport | `TestAdvertisedRowSelectedFromRecord` (AC-4) | unvalidated |
| A-5 | The receive store holds the RFC 6811 state of every installed route it gates | `adj_rib_in/rib_validation.go` `promoteToInstalled` writes `ValidationState` | `\| limit rpki` would miss paths | `TestGateQueryAnswersValidationState` (AC-12) | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A core key written as zero or empty where BGP holds no value | JSON assertion shows `0` or `""` | E-1: `null` (`ai/rules/principles.md`) |
| R-2 | The streamed walk and the collapsed document disagree on keys | `TestBestWalkAndCollapseSameShape` red | One row encoder feeds both |
| R-3 | A reader of `best-path`, `best-peer` or a top-level row key is missed | A fixture, interop check or `.ci` test red | AC-9 and the grep before the commit |
| R-4 | The one row encoder allocates per row on the million-row walk | The existing allocation test of the best walk | Keep the reused row buffer |
| R-5 | The `\| limit rpki` state question fails: the forked `bgp-adj-rib-in` does not answer within `GateLookupTimeout`, answers non-`done`, `pending` or a short count, the receive store stopped, or the gate is unserved; reusing the eligibility batch would turn each into false and the answer into an empty list | AC-15 tests red, or an empty list where rows exist | The state batch returns an error on the first failed chunk and never writes a default; `\| limit rpki` refuses the whole answer with problem, why and fix (C-6, AC-15) |
| R-6 | The exclusion reason written on a row drifts from the election's | `TestHiddenReasonPerCandidacyExclusion` red | The reason comes from `candidateAdmittedWithSelf` itself, not a second judgment |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `show rib bgp` and `show rib bmp` answers, the Looking Glass route and best-path tables, interop checkers and fixtures reading BGP rows. No selection, wire or forwarding change |
| How is it reverted? | Standard revert of the implementation commit shared with child 4 |
| Who else touches this path? | Child 4 (`bgp-cmd-rib` forward, `show bgp rib` deletion), child 6 (`bmp` provider), child 2 (hidden-command refusal), children 12 and 13 (the senders that name `\| sent-received` once the default scope is `received`, C-9), child 14 (the command name in the graceful-restart tests), `spec-show-bgp-rib-best-row-top-level-fields` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib bgp \| best` | -> | hidden `request bgp rib query-routes`, one BGP row encoder | `test/plugin/show-rib-bgp-best-envelope.ci` |
| `show rib bgp \| limit peer <peer> \| advertised` | -> | hidden command, reshaped rows | `test/plugin/show-rib-bgp-provider.ci` (child 4) |
| forked `bgp-rib` | -> | the same answers | `test/plugin/show-rib-bgp-provider-forked.ci` |
| `show rib bgp \| limit origin igp`, `\| limit stale llgr` | -> | the origin and stale filters in `showPipeline` | `test/plugin/show-rib-bgp-limit-origin-stale.ci` |
| `show rib bgp \| limit rpki invalid` | -> | the RFC 6811 state asked of the receive gate | `test/plugin/show-rib-bgp-limit-rpki.ci` |
| `show rib bgp \| limit rpki invalid` with the receive store silent or stopped | -> | the state batch's error and the whole-answer refusal | `test/plugin/show-rib-bgp-limit-rpki-store-silent.ci`, `test/plugin/show-rib-bgp-limit-rpki-store-stopped.ci` |
| `request bgp rib query-routes` typed under the built-in `read-only` profile | -> | the dispatcher's write authorization of a plugin command | `test/plugin/show-rib-bgp-read-only.ci` |
| `show rib bmp \| limit table default`, `\| hidden`, `\| ecmp`, `\| best`, `\| totals` on injected BMP rows | -> | the protocol pipeline taking every shared key and view (C-8) | `test/plugin/show-rib-bmp-shared-keys-views.ci` |
| `show rib bgp` over excluded paths | -> | `hidden` and `hidden-reason` from the candidacy exclusion | `test/plugin/show-rib-bgp-hidden-reasons.ci` |
| `show rib bgp` and `show rib \| limit protocol bgp` with no scope, then `\| sent-received` | -> | `parsePipelineOperations`' default scope `received` (C-9) | `test/plugin/show-rib-bgp-default-scope.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `bgp-rib`'s declarations, YANG and handler table | The plugin command `request bgp rib query-routes` is declared by `bgp-rib` alone, hidden by its YANG node, with the pipe list as its input, and answered by `showPipeline`; `bgp-rib` declares no `show bgp rib`, no `show bgp rib rpf` and no `request bgp rib provider-query`, which is child 4's engine-side registration | None |
| AC-2 | An operator types `request bgp rib provider-query`, the `bgp` provider's hidden RPC (child 4) that forwards to `request bgp rib query-routes`; help, completion and the command catalog are listed | The line is refused by child 2's refusal of a provider's hidden RPC typed by an operator, before any handler runs and before anything reaches `bgp-rib`, its fix the canonical `show rib \| limit protocol bgp` (child 2 D-9); `request bgp rib query-routes` appears in no help, completion or catalog listing | None |
| AC-3 | `show rib bgp \| best` (through child 4's provider) on two prefixes, P1 whose best path has one multipath sibling with its own next hop, P2 with one path | `{"routes": [...], "routes-total": 3, "prefixes-total": 2, "routes-selected": 3}`: one flat row per member path, two for P1 and one for P2. Each row carries every core key: `protocol` `bgp`, `selected` true, `next-hop` the member path's own, `interface` null, `distance` null, `metric` the path's MED or null when it carries none, `age` the path's age, `table` `default`, `route-type` null, `hidden` false, `hidden-reason` null, `ecmp-paths` the integer 2 on both rows of P1 and null on the row of P2. Under `attributes`: the member's own `peer`, `best` true on the path the decision process ranked first and false on the sibling, the stale marks and the path attributes. No `best-path`, `best-peer` or `multipath-peers` key anywhere, and no list in a core key | None |
| AC-4 | `show rib bgp`, `\| received`, `\| advertised`, `\| sent-received`, `\| candidates`, `show rib bmp`, over a RIB holding a best path, a multipath sibling, a losing path, one path for each candidacy exclusion (an RFC 8212 import denial, an invalid SRv6 SID, a self NEXT_HOP, a path the receive gate holds validation-ineligible, an unresolvable next hop, an unresolvable SRv6 SID), a selected advertised path, a direct (locally originated, outside the election) advertised path and an injected BMP route | Every row carries the fourteen core keys under E-1 and the BGP row table. `selected`: true on a received or candidate row of a member of BGP's selection (the winner and its multipath siblings) and false on every other, for every family, a non-CIDR row keyed by its wire NLRI; on an advertised row the entry's recorded `Selected` (true on the selected path, false on the direct row) (C-3); false on the BMP row. `hidden`: true on each excluded path with `hidden-reason` `import-policy-denied`, `srv6-sid-invalid`, `next-hop-self`, `validation-ineligible`, `next-hop-unresolvable` or `srv6-sid-unresolvable` respectively, false with `hidden-reason` null on every other row (C-4); no `next-hop-resolvable`, `srv6-sid-resolvable` or `ineligible-reason` key remains. `ecmp-paths`: 2 on the best and sibling rows, null on the others. `table`: `default` on BGP's own rows and null on the BMP row, which sits in no table of Ze's routing-table registry (E-3). `peer`, `direction`, `path-id`, `add-path`, `raw-nlri`, the stale marks and `origin-*` sit under `attributes`; the next hop appears once, as core `next-hop`; the counters follow E-5 | None |
| AC-5 | A walk longer than the buffering window and one shorter, for `\| best` and for received rows | The streamed answer and the collapsed document have the same keys and rows | None |
| AC-6 | `show rib bgp \| sent`, and the hidden command handed `sent` | The first is refused as an unknown view by child 1's refusal; `bgp-rib`'s scope map holds no `sent`, so a `sent` that reached it is refused as an internal fault naming its operation | None |
| AC-7 | `rpfLookup`, its builtin entry, its declaration and `ribRPFExamples` | Deleted; `show rib rpf family ipv4/unicast address 192.0.2.1` answers from `sysrib` (child 3) | None |
| AC-8 | Every refusal, fix, doctor code text, runtime doctor fix, command example and YANG description `bgp-rib` owns | Names only living spellings (`show rib bgp ...`, `show rib bgp \| advertised`, `show rib <p>`); a `git grep` for `show bgp rib` and `\| sent` in `internal/component/bgp/plugins/rib` finds no text and no sender | None |
| AC-9 | Every reader of the `best-path` key, the `best-peer` field, the `next-hop-resolvable`, `srv6-sid-resolvable` and `ineligible-reason` keys and the reshaped rows: the Go readers and `.ci` tests of Current Behavior and of the Changed-Wire Census, and the docs | Converted in this work to `routes`, `selected`, `attributes.peer`, `attributes.best`, `ecmp-paths`, `hidden` and `hidden-reason`; a `git grep` for `"best-path"`, `best-peer`, `next-hop-resolvable`, `srv6-sid-resolvable` and `ineligible-reason` finds none outside history records | None |
| AC-10 | `bgp-rib` forked | `show rib bgp`, `show rib bgp \| best`, `show rib bgp \| advertised`, `show rib bgp \| limit rpki invalid`, `show rib bmp` give the same JSON as in-process | None |
| AC-11 | `show rib bgp \| limit origin igp`, `egp`, `incomplete`, on received paths carrying each ORIGIN, and with `\| advertised` | Each answer holds exactly the rows whose ORIGIN attribute (RFC 4271 Section 5.1.1) is the value: on received, candidate and best rows the stored path's ORIGIN, on advertised rows the ORIGIN of the attributes sent; a path that carries no ORIGIN matches no value; the counters count the narrowed rows | None |
| AC-12 | With RPKI origin validation enabled, received paths whose receive-store state is Valid, Invalid, NotFound, and one still pending: `show rib bgp \| limit rpki valid`, `invalid`, `not-found`, and `\| best \| ...` after it | Each answer holds exactly the rows of paths in that RFC 6811 state, read from the receive store through the receive gate's query; a pending or not-validated path matches no value; the `\| best` answer narrows to member paths in that state | None |
| AC-13 | `show rib bgp \| limit rpki valid` with origin validation disabled, and `show rib bgp \| advertised \| limit rpki valid` | The first is refused with a problem (no path carries an RFC 6811 state), a why (origin validation is not enabled) and a fix naming the RTR cache server configuration under `bgp { rpki { } }` that enables it (`docs/guide/rpki.md`); the second is refused with a problem, a why (the state belongs to a received path, not to the Adj-RIB-Out copy) and the fix `show rib bgp \| limit rpki valid`. Neither answers an empty list | None |
| AC-15 | `show rib bgp \| limit rpki invalid` with validation enabled and the receive store unable to answer: (a) `bgp-adj-rib-in` forked and not answering its eligibility command; (b) the receive store stopped after a validation publication failure (`failValidationOwner`); (c) validation enabled in another process that serves no eligibility command (`unservedValidation`) | Each is refused as a whole with a problem, a why naming the cause and a fix (C-6), (a) within one `GateLookupTimeout` of the chunk that failed; none answers an empty or partial `routes` list | None |
| AC-16 | A user whose profile is the built-in `read-only` types `request bgp rib query-routes`, then `show rib bgp` | The first is refused as unauthorized: the dispatcher authorizes a plugin command as a write (`isAuthorized` with read-only false), and `read-only`'s `Edit` section defaults to deny; nothing reaches `bgp-rib`. The second answers BGP's rows, authorized as the read line `show rib \| limit protocol bgp` (child 2) | None |
| AC-14 | `show rib bgp \| limit stale gr`, `\| limit stale llgr`, on a fresh path, a GR-stale path (level 1), an LLGR-stale path (level 2 by `mark-stale`) and a path received with LLGR_STALE (`ReceivedLLGRStale`), and with `\| advertised` | `gr` holds exactly the paths whose combined level (`AdvertisedStaleLevel`) is at least 1 and below `DepreferenceThreshold`; `llgr` exactly those at or above it, the received LLGR_STALE path included; a fresh path matches neither; advertised rows read the Adj-RIB-Out entry's own stale level | None |
| AC-17 | An injected protocol RIB holding BMP rows of two families (`show rib bmp`, the protocol pipeline of `\| limit protocol bmp`, and any injected protocol alike): `\| limit prefix`, `\| limit longest-match`, `\| limit exact`, `\| limit longer`, `\| limit next-hop`, `\| limit family`, `\| limit table default`; then `\| hidden`, `\| ecmp`, `\| best`, `\| totals`, `\| count`, `\| status`, `\| summary` | Every shared key and every shared view is taken, none refused: each key narrows the injected rows by the row's own core key, as it does BGP's own rows (`prefix`, `longest-match`, `exact`, `longer` by the prefix, `next-hop` by core `next-hop`, `family` by the canonical family); `\| limit table default` answers the envelope with an empty `routes` list, because an injected row's `table` is null (E-3); `\| hidden`, `\| ecmp` and `\| best` answer the envelope with an empty `routes` list and its counters at 0, because an injected row is never hidden, carries `ecmp-paths` null and `selected` false (E-2); `\| totals` answers its counters per protocol and family, one entry for `bmp` in each of the two families; `\| count`, `\| status` and `\| summary` answer over the injected rows. A scope is still refused, its fix naming `show rib bmp` | None |
| AC-18 | A RIB holding a received path from one peer and an advertised path to another: bare `show rib bgp`, `show rib \| limit protocol bgp`, `show rib bgp \| sent-received`; then, with no scope, `show rib bgp \| limit community-list <name>`, `\| limit as-path-list <name>`, and `\| limit exact <prefix> \| recursive` | The first two answer the received row and no advertised row, the same JSON from both; `\| sent-received` answers both rows. The inspection reads (`community-list`, `as-path-list`) and the provenance expansion over a lookup walk keep answering the `candidates` scope, as today (C-9). A line that names a scope answers that scope | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Lists BGP's best paths and sorts them by MED | `show rib bgp \| best \| sort metric` | `test/plugin/show-rib-bgp-best-envelope.ci` |
| 2 | Finds the BGP paths excluded from selection and why | `show rib bgp \| where hidden == true \| select prefix hidden-reason` | `test/plugin/show-rib-bgp-hidden-reasons.ci` |
| 3 | Lists the RPKI-invalid routes learned with ORIGIN IGP | `show rib bgp \| limit origin igp \| limit rpki invalid` | `test/plugin/show-rib-bgp-limit-rpki.ci` |
| 4 | Lists the routes kept stale by long-lived graceful restart | `show rib bgp \| limit stale llgr` | `test/plugin/show-rib-bgp-limit-origin-stale.ci` |
| 5 | Lists the equal-cost members BGP selected | `show rib bgp \| best \| where ecmp-paths != null` | `test/plugin/show-rib-bgp-best-envelope.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestQueryRoutesHiddenCommandDeclared` | AC-1 | |
| `TestBGPBestEnvelope` | AC-3 | |
| `TestBGPRowCoreKeysAndAttributes` | AC-4 | |
| `TestBestWalkAndCollapseSameShape` | AC-5 | |
| `TestSentScopeWordGone` | AC-6 | |
| `TestRPFLookupGone` | AC-7 | |
| `TestRIBTextsNameLivingSpellings` | AC-8 | |
| `TestQueryRoutesDeclaredByRIBAlone` | AC-1, AC-2: no engine-side registration in `bgp-rib` and no `provider-query` declaration | |
| `TestAdvertisedRowSelectedFromRecord` | AC-4: `selected` on advertised rows equals `ribOutEntry.Selected`, false on a direct row | |
| `TestHiddenReasonPerCandidacyExclusion` | AC-4: one `hidden-reason` per exclusion, the old ineligibility keys gone | |
| `TestMultipathMembersFlatRows` | AC-3: one row per member, `ecmp-paths` 2 or null, `attributes.best` | |
| `TestInjectedRowTableNullSelectedFalse` | AC-4: BMP rows carry `table` null and `selected` false | |
| `TestLimitOriginFilter` | AC-11 | |
| `TestLimitRPKIFilter` | AC-12, AC-13 | |
| `TestGateQueryAnswersValidationState` | AC-12: the receive store answers a state query in process and across the boundary | |
| `TestLimitStaleFilter` | AC-14 | |
| `TestStateBatchReturnsErrorNotDefault` | AC-15: dispatch error, timeout, non-`done`, `pending`, short count, `unavailable`, the stopped store's refuser and `unservedValidation` each return an error and write no state | |
| `TestLimitRPKIRefusesWhenStoreStopped` | AC-15 (b), (c): refusal with problem, why and fix, never an empty list | |
| `TestReadOnlyProfileRefusedQueryRoutes` | AC-16 | |
| `TestProtocolPipelineSharedLimitKeys` | AC-17: every shared `\| limit` key taken on a protocol RIB and narrowing the injected rows; `\| limit table default` empty | |
| `TestProtocolPipelineSharedViews` | AC-17: `\| hidden`, `\| ecmp`, `\| best` empty envelopes on injected rows; `\| count`, `\| status`, `\| summary` answered; a scope still refused | |
| `TestProtocolPipelineTotalsPerProtocolFamily` | AC-17: `\| totals` counters per protocol and family on injected rows | |
| `TestDefaultScopeReceived` | AC-18: `parsePipelineOperations` with no scope answers `received` for a whole-table read and for a lookup walk, `candidates` for an inspection read and for a provenance expansion over a lookup walk, and the named scope when one is given; red before the change on the whole-table case (`sent-received`) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| (none) | This child adds no numeric input | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-bgp-best-envelope` | `test/plugin/` | AC-3, AC-4, stories 1 and 2 | |
| `show-rib-bgp-provider-forked` | `test/plugin/` | AC-10 | |
| `show-rib-bgp-hidden-reasons` | `test/plugin/` | AC-4, story 2 | |
| `show-rib-bgp-limit-origin-stale` | `test/plugin/` | AC-11, AC-14, story 4 | |
| `show-rib-bgp-limit-rpki` | `test/plugin/` | AC-12, AC-13, story 3 | |
| `show-rib-bgp-limit-rpki-store-silent` | `test/plugin/` | AC-15 (a): a forked `bgp-adj-rib-in` that does not answer; asserts the refusal and no `routes` list | |
| `show-rib-bgp-limit-rpki-store-stopped` | `test/plugin/` | AC-15 (b): a stopped receive store; asserts the refusal and no `routes` list | |
| `show-rib-bgp-read-only` | `test/plugin/` | AC-16 | |
| `show-rib-bmp-shared-keys-views` | `test/plugin/` | AC-17: injected BMP rows under `\| limit table default`, `\| hidden`, `\| ecmp`, `\| best`, `\| totals` and the shared keys | |
| `show-rib-bgp-default-scope` | `test/plugin/` | AC-18: bare `show rib bgp` and `show rib \| limit protocol bgp` answer the received row and no advertised row; `\| sent-received` answers both | |
| Converted tests reading `best-path`, `best-peer` or BGP rows | existing locations, `internal/component/bgp/plugins/gr` `real_rib_test.go` included | AC-9 | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes; the interop checkers reading the best rows are converted (AC-9).

## Subsystems changed
- `internal/component/bgp/plugins/rib` - hidden `request bgp rib query-routes`, one BGP row encoder in the D-3 envelope, `| best` unified, `rpfLookup` removed, `sent` scope word removed, every refusal, fix, doctor text, example and YANG description reworded
- `internal/component/bgp/plugins/adj_rib_in` - the receive store answers the RFC 6811 state of a route asked through the receive gate's query (C-6, AC-12); no other change
- `internal/core/bgp/ribevents` - the receive gate's query carries a request for a route's RFC 6811 state and its answer, in process and across the boundary (C-6)
- `internal/component/lg` - the Looking Glass reads `routes` and the reshaped rows (AC-9)
- `internal/le/interoplab/bgp` - the checkers reading `best-path`, `best-peer` and the row keys (AC-9)
- `internal/test/fixture` - the fixtures reading `best-path`, `best-peer` and the row keys (AC-9)
- `internal/component/bgp/plugins/gr` - the graceful-restart tests (`real_rib_test.go` `requireStale`) read the stale marks `stale` and `stale-level` at the top of a received row, which C-2 moves under `attributes`; converted to `attributes.stale` and `attributes.stale-level`, with the comment above them that says the stale level sits on the row and never under its path attributes (AC-9). Child 14 renames only the command name that file sends

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `ze-rib-api.yang` `rpc show` becomes the plugin command `request bgp rib query-routes`, hidden by `ze:hidden`, declared by `bgp-rib` alone; child 4's `ze-rib-cmd.yang` carries the node of its own `request bgp rib provider-query` (C-1) |
| YANG validation constraints | N-A | No config leaf changes |
| YANG custom validators | N-A | No config leaf changes |
| CLI commands/flags | Yes | `show bgp rib` and `show bgp rib rpf` leave `bgp-rib` |
| CLI grammar (keyword before value) | N-A | No operator command is added |
| Editor autocomplete | N-A | The hidden command is not completed |
| Functional test for new RPC/API | Yes | Functional Tests above |
| Pipe completeness | Yes | Every row answer is the `routes` envelope |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | None |
| Doctor code per problem class | N-A | Codes unchanged; their remedies name living spellings (AC-8) |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Child 4 owns the command pages |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (the `\| best` answer and the row keys) |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`: the Design decisions row of 2026-11-24 ("Uniform route payload shape and pipe lookup") edited to match C-2 as Thomas decided it on 2026-12-15, landing with the implementation (umbrella D-7); the RIB commands section |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/looking-glass.md` where it shows best-path JSON |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/plugin/rib-storage-design.md` (the RIB's command surface; the receive gate's state question in "Validation eligibility"), `internal/component/bgp/plugins/rib/README.md`; `docs/architecture/route-selection.md` and `docs/features/srv6.md` (the exclusion marks become `hidden` / `hidden-reason`); `docs/guide/rpki.md` (`\| limit rpki`); `docs/guide/graceful-restart.md` (`\| limit stale`) |
| 13 | Route metadata keys added/changed? | Yes | `docs/architecture/api/commands.md` |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/features/plugins.md` (`bgp-rib` commands) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/release/features/spec-show-rib-5-bgp-rib.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every `best-path` and `best-peer` example, converted by script |

## Design presentation

### What changes

- **Hidden query command:** `bgp-rib`'s `show bgp rib` becomes the plugin command `request bgp rib query-routes`, hidden, declared by `bgp-rib` alone and reached only by forwarding from child 4's `request bgp rib provider-query` and child 6's `bmp` RPC.
- **One BGP row:** every view writes the same row: core keys, BGP fields under `attributes`; `| best` is that row for each member path of BGP's selection.
- **Recorded facts:** `selected` from the election record and from `ribOutEntry.Selected`; `hidden` with one `hidden-reason` per candidacy exclusion; `ecmp-paths` the equal-cost member count.
- **New filters:** `| limit origin`, `| limit rpki` (through the receive gate), `| limit stale`.
- **Injected protocol RIBs:** `show rib bmp` (and any injected protocol) takes every shared `| limit` key and every shared view, answered from the injected rows' facts (C-8).
- **RPF removed:** `rpfLookup` goes; `show rib rpf` is `sysrib`'s.
- **`| sent` removed:** `advertised` is the one word.
- **Default scope `received`:** a line that names no scope reads BGP's received routes; `| sent-received` names the received and advertised rows (C-9).
- **Texts:** every fix and remedy names `show rib bgp` or `show rib <p>`.

### BGP row (E-1 applied to BGP)

| Core key | Value on a BGP row |
|----------|--------------------|
| `prefix`, `family` | The route's prefix and canonical family |
| `protocol` | `bgp`; on an injected row, the injecting protocol's registered name (`bmp`) |
| `selected` | On a received, candidate or best row, true on a member of BGP's selection (the path the decision process chose and each multipath sibling, E-2), false otherwise; on an advertised row, the `Selected` fact the Adj-RIB-Out entry recorded from the sent event, false on a direct or `ConfigStatic` row sent outside the election (C-3); false on an injected row |
| `next-hop` | The path's next hop; `null` where the route carries none |
| `interface` | `null`: BGP holds no outgoing interface |
| `distance` | `null`: BGP offers the Loc-RIB no distance, and the Loc-RIB applies its configured one (Key insights) |
| `metric` | The MED, the value the Loc-RIB mirror carries as metric; `null` without MED |
| `age` | The route's age as received rows answer it today; `null` where the row holds none |
| `table` | `default` (E-3) on BGP's own rows; `null` on an injected row (`bmp`), whose route sits in no table of Ze's routing-table registry (E-3: a route in no table writes `null`) |
| `route-type` | `null`: BGP has no OSPF path type |
| `hidden`, `hidden-reason` | True with the one reason of the exclusion on a stored path the decision process does not admit (C-4): `import-policy-denied` (RFC 8212), `srv6-sid-invalid` (RFC 9252), `next-hop-self` (RFC 4271 Section 5.1.3), `validation-ineligible` (receive gate), `next-hop-unresolvable`, `srv6-sid-unresolvable`; false and `null` otherwise, on every advertised and injected row included |
| `ecmp-paths` | The member count (an integer of at least 2) of BGP's equal-cost set on every row of a member path (the winner and each multipath sibling) of a received, candidate or best answer; `null` on every other row, advertised and injected rows included (C-7) |

On an injected row `selected` is false: the monitored router's route was chosen by no decision process of Ze's (E-2).

Under `attributes`, beside the path attributes: `peer`, `direction`, `path-id`, `add-path`, `raw-nlri`, `stale`, `stale-level`, `origin-peer-owner`, `origin-receipt`, `origin-source`, and on a received, candidate or best row `best`, true on the path the decision process ranked first.

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| BGP best paths | `show bgp rib \| best`, `{"best-path": [{"best-peer": ..., "multipath-peers": [...], ...}]}` | `show rib bgp \| best`, `{"routes": [{"protocol": "bgp", "selected": true, "ecmp-paths": 2, "attributes": {"peer": ..., "best": true}}, {"protocol": "bgp", "selected": true, "ecmp-paths": 2, "attributes": {"peer": ..., "best": false}}], "routes-total": ..., ...}`, one row per member path |
| BGP received routes | `show bgp rib`, rows with top-level `peer`, `direction`, `best` | `show rib bgp`, rows with the core keys, `peer` and `direction` under `attributes`, `selected` for `best` |
| BGP received and advertised routes together | `show bgp rib` (no scope: `sent-received`) | `show rib bgp \| sent-received`; bare `show rib bgp` reads `received` (C-9) |
| BGP advertised routes | `show bgp rib \| sent` or `\| advertised` | `show rib bgp \| advertised`; `\| sent` is an unknown view |
| Loc-RIB RPF lookup | `show bgp rib rpf ...` | `show rib rpf ...` (child 3) |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `bestResult` and rename only its envelope key to `routes` | Two row layouts under one envelope; `\| where` and `\| select` would read different fields per view (D-3) |
| Keep the plugin command named `show bgp rib` behind the provider | A command named after a deleted spelling (Ruling 2), reachable in the registry |
| Keep BGP's route metadata at the top of the row (C-2) | D-3 nests every protocol-only field under `attributes`; child 3 does so for `sysrib`'s fields |
| BGP's configured class distance on its rows | The Loc-RIB applies the distance and discards a producer's; a number BGP does not hold would read as data (E-1) |
| Move `rpfLookup` with its code into `sysrib` here | Child 3 owns `show rib rpf`; this child only deletes |
| `selected` true on every advertised row | A direct or `ConfigStatic` row is sent outside the election; the entry records the fact, so a constant would be a silently wrong value (C-3) |
| Show only the unresolvable next hop and SID as `hidden` | Leaves four exclusions of the election invisible: a path excluded by import policy or a self next hop would read as a losing candidate (C-4) |
| A copy of the RFC 6811 state in `bgp-rib`'s `RouteEntry` | A second store of a fact the receive store owns, kept in step by events; the record is held at 64 bytes (`TestRouteEntrySize`). The state is read where it lives, through the query `bgp-rib` already asks (C-6) |
| Answer `\| limit rpki` with no rows when validation is off | A silent empty answer reads as "no invalid route" (C-6) |
| The multipath siblings as a list on the best row | E-1 forbids a list in a core key; one row per member keeps `\| where`, `\| sort` and `\| ecmp` uniform (C-7) |

### Documents departed from

| Page, row | Departure | Before | After |
|-----------|-----------|--------|-------|
| `docs/architecture/api/commands.md`, Design decisions, 2026-11-24 ("Uniform route payload shape and pipe lookup") | The nesting under `attributes` and the nested lookup stay; the separation of BGP's route metadata from its path attributes goes, because D-3 puts every protocol-only field under `attributes` and the shared route facts at the top as core keys (C-2). Thomas agreed on 2026-12-15 (C-2). This child's implementation edits the row to match, in the same work as the change it describes (umbrella D-7) | `peer`, `direction`, stale marks beside `attributes`; `show bgp rib \| best` a second row layout under `best-path` | Core keys at the top; `peer`, `direction`, `path-id`, `add-path`, `raw-nlri`, stale marks, `origin-*` and the path attributes under `attributes`; one layout under `routes` |

### Choices for Thomas

None open. Questions the set leaves to this child, decided here by the reading named (the main session confirms or changes them before approval):

| # | Choice | Decision |
|---|--------|----------|
| C-1 | Children 4 and 5 each break the other alone: child 4's provider RPC forwards to the plugin command this child declares, and deleting `bgp-rib`'s `show bgp rib` and `rpfLookup` needs child 4's forward retargeted. Who owns which part of the hidden command (independent review of 2026-12-15, R1) | One implementation commit carries both children. Two distinct names, so no recursion: child 4 registers the engine-side `request bgp rib provider-query` (the `bgp` provider's hidden RPC, its handler today's `forwardRibRoutes`, its YANG node in `ze-rib-cmd.yang`), which sends `\| adj-rib-in` and `\| pre-policy` to `bgp-adj-rib-in` and every other line to `request bgp rib query-routes` by `ForwardToPlugin`; `bgp-rib` alone declares and answers the plugin command `request bgp rib query-routes`, from `rpc show` of `ze-rib-api.yang` renamed. Child 4 converts the `show bgp rib` declarations and their tests that name `best-peer` |
| C-2 | Where BGP's route metadata (`peer`, `direction`, `path-id`, `add-path`, `raw-nlri`, stale marks, `origin-*`) goes: top level beside the core keys (the 2026-11-24 separation) or under `attributes` | Decided by Thomas on 2026-12-15 (typed): "Option A — put BGP's own route facts under attributes with the path attributes, and update the 2026-11-24 row in docs/architecture/api/commands.md to match." Under `attributes`: D-3 (approved 2026-12-13) puts every protocol-only field there, as child 3 does for `instance`, `tag`, `level`; nested lookup keeps `\| where peer == edge1` working. The 2026-11-24 row is departed from, and this child's implementation edits it to match in the same work (umbrella D-7; Documentation checklist row 4) |
| C-3 | `selected` on an advertised (Adj-RIB-Out) row, which E-1 forbids leaving null | The row's recorded fact: `\| advertised` walks `r.ribOut` (`newOutboundSource`), and each `ribOutEntry` carries `Selected`, which `handleSent` sets from the sent event's `bgptypes.SelectedMeta`; a direct or `ConfigStatic` row is sent outside the election and records false (`rib_replay.go`). The row writes that fact, never a constant, so `routes-selected` counts only paths the election chose to send |
| C-4 | What `hidden` means on a BGP row | A stored path the decision process does not admit, as a Loc-RIB hidden path stays stored and is never selected. Every exclusion is shown, each with one `hidden-reason`: the three of `candidateAdmittedWithSelf` (`import-policy-denied` for RFC 8212 Section 3 import denial by `SourcePolicyEligible`, `srv6-sid-invalid` for RFC 9252 Section 7 by `isSRv6Ineligible`, `next-hop-self` for RFC 4271 Section 5.1.3), the receive gate's `validation-ineligible` checked before it (`validationEligible`), and forwarding admission's `next-hop-unresolvable` (RFC 4271 Section 9.1.2) and `srv6-sid-unresolvable` (RFC 9252 Sections 5 and 6), which today write `next-hop-resolvable` / `srv6-sid-resolvable` and `ineligible-reason`, deleted here. The reason comes from the same function the election runs, so the row and the election cannot disagree. Advertised and injected rows are never hidden |
| C-5 | `\| best \| reason` answers `best-path-reason` | Kept: it replaces the answer with per-prefix explanations, not route rows, so D-3 does not bind it |
| C-6 | Where the filters of child 4's keys `origin`, `rpki`, `stale` read their facts (R5) | `origin` reads the ORIGIN attribute of the stored path (`pool.Origin`) or of the attributes sent on an advertised row, and compares the ORIGIN word through the shared core predicate `internal/core/bgp/attrmatch`, which child 11 (`plan/release/features/spec-show-rib-11-bgp-received.md`, C-4) creates, so the ORIGIN match is written once; AC-11's rule that a path carrying no ORIGIN matches no value holds in that predicate. `stale` reads `AdvertisedStaleLevel` of the path (the Adj-RIB-Out entry's own level on an advertised row): `gr` from 1 below `DepreferenceThreshold`, `llgr` at or above it. `rpki` reads the RFC 6811 state, which `bgp-rib` does not hold: the receive store keeps it per installed route (`RawRoute.ValidationState`), so the receive gate's query (`ribevents`), which `bgp-rib` already uses for eligibility in process and across the boundary, gains a state question the receive store answers; `bgp-rib` asks it in batches only when `\| limit rpki` is typed, after the walk gives its locks back. **Wire shape.** A state query is an `EligibilityQuery` with `"state": true`; the gate owner's command answers it in `EligibilityAnswer` as `"states": [...]`, one string per query in query order, each `valid`, `invalid`, `not-found` (RFC 6811), `not-validated` (no decision, or the fail-open timeout), `pending` (awaiting validation) or `unavailable` (the store holds no installed route of that generation, or cannot judge it). **Errors, never defaults.** The eligibility batch (`RouteEligibleBatch`, `askGateOwner`, `askGateChunk`) writes false on a dispatch error, a timeout, a status other than `done`, a `pending` answer or a short count, which is right for selection and wrong here: an unanswered state would be filtered out and the answer would read as an empty list. The state batch is therefore its own function, which writes no default and returns an error to the filter on each of those, on the first chunk that fails, within that chunk's `GateLookupTimeout`; it also returns an error, naming the cause, when the provider this process holds is the stopped receive store's refuser (registered by `bgp-adj-rib-in`'s `failValidationOwner`, whose state answer is `validationFailure()`) or `unservedValidation` (validation enabled in another process that serves no eligibility command), and when any answered state is `unavailable`. **Refusal.** On that error `\| limit rpki` refuses the whole answer with a problem (the RFC 6811 state could not be read), a why (the cause the batch returned) and a fix (for a stopped store, the restart its doctor code `codeDoctorBGPAdjRIBInStopped` names; for an unanswered command, the plugin serving it, as `logRemoteRefusal` names it; for an `unavailable` route, running the command again once the route settles), never a partial or empty list. A `pending` or `not-validated` path matches no value; with validation disabled, or on `\| advertised` / `\| sent-received`, `\| limit rpki` is refused with a fix, never answered with no rows (`ai/rules/principles.md`). Like every `\| limit`, each narrows the walk before any view |
| C-7 | How equal-cost members appear (R3, child 3 E-1) | One flat row per member path of BGP's selection: the path the decision process ranked first and each multipath sibling, each with its own `next-hop` and `attributes.peer`, `selected` true and `ecmp-paths` the member count (an integer of at least 2); `attributes.best` tells the winner from its siblings. Every other row has `ecmp-paths` null, never 0, 1 or a list |
| C-8 | Which `\| limit` keys and views an injected protocol RIB (`show rib bmp`, any injected protocol) takes (main session's decision of 2026-12-15, on child 6's design judge) | Every shared key and every shared view of `show rib` (child 3), applied to the injected rows by the same filters and views as BGP's own rows, so a provider answers every shared word and none is refused for being injected. Today `parseProtocolOperations` refuses `\| totals` and `showPipeline` refuses `\| best` with `\| limit protocol`, and `validLimitKeysList` has no `longer`, `next-hop` or `table`: those refusals go. Each answer follows from the injected row's facts (E-2, E-3): `table` null, so `\| limit table default` keeps no row; `hidden` false, `ecmp-paths` null, `selected` false, so `\| hidden`, `\| ecmp` and `\| best` answer the empty envelope; `\| totals` counts per protocol and family. A scope stays refused, because a protocol RIB holds received routes only |
| C-9 | Which scope a line that names none reads. The approved design says "`show rib bgp` defaults to BGP's `received` routes" (`plan/post-release/features/spec-show-rib-every-protocol.md` line 135) and child 4 AC-1 expects received routes from `show rib bgp` and `show rib \| limit protocol bgp`, but `parsePipelineOperations` starts from `scopeSentReceived`, so a whole-table read with no scope answers the advertised rows too, and no other child owns that function | Decided by the approved design: a line that names no scope reads `received`, the whole table included. `parsePipelineOperations` starts from `scopeReceived`, and its no-scope branch that set `received` only for a lookup walk goes, since the start value now says it. The automatic `candidates` scope stays, from the code: the two branches that set it (an inspection read, `\| limit community-list` or `as-path-list`, and a provenance expansion, `\| recursive` or `\| depth` of 2 or more, over a lookup walk) are separate from the whole-table default, and the design names no change to them. `\| sent-received` keeps answering both directions. The senders that relied on the old default are converted in the same commit by the children that own them: child 12 (D-7, AC-3) makes the REST family route name `\| sent-received`, and child 13 (D-2, AC-2) makes each interop checker and fixture line name the scope `parsePipelineOperations` chose for it today, `\| sent-received` for a whole-table read and `\| candidates` for an inspection read (AC-18) |

## Implementation Steps

1. **Phase: hidden command** -- rename `show bgp rib` in `bgp-rib` to `request bgp rib query-routes` (declaration, `rpc`, handler), delete `rpfLookup` and its declaration (with child 4's forward change, C-1).
   - Tests: `TestQueryRoutesHiddenCommandDeclared`, `TestRPFLookupGone`
2. **Phase: one BGP row** -- one row encoder for every view with the core keys and `attributes`, the counters, `| best` on it, `bestResult` and `best-path` deleted, `sent` deleted, the default scope `received` (C-9).
   - Tests: `TestBGPBestEnvelope`, `TestBGPRowCoreKeysAndAttributes`, `TestBestWalkAndCollapseSameShape`, `TestSentScopeWordGone`, `TestDefaultScopeReceived`
3. **Phase: texts** -- every refusal, fix, doctor remedy, example and YANG description names a living spelling.
   - Tests: `TestRIBTextsNameLivingSpellings`
4. **Phase: facts** -- `selected` from the recorded winner and multipath set and from `ribOutEntry.Selected`; `candidateAdmittedWithSelf` and `validationEligible` name the exclusion, written as `hidden-reason`; the old ineligibility keys deleted; one row per member path with `ecmp-paths`; injected rows `table` null and `selected` false.
   - Tests: `TestAdvertisedRowSelectedFromRecord`, `TestHiddenReasonPerCandidacyExclusion`, `TestMultipathMembersFlatRows`, `TestInjectedRowTableNullSelectedFalse`
5. **Phase: filters** -- `| limit origin`, `| limit stale`; the receive gate's state question in `ribevents`, answered by `bgp-adj-rib-in`; `| limit rpki` with its refusals.
   - Tests: `TestLimitOriginFilter`, `TestLimitStaleFilter`, `TestGateQueryAnswersValidationState`, `TestLimitRPKIFilter`, `TestStateBatchReturnsErrorNotDefault`, `TestLimitRPKIRefusesWhenStoreStopped`, `TestReadOnlyProfileRefusedQueryRoutes`; the `candidateAdmittedWithSelf` comment's RFC 9252 citation corrected to Section 7
6. **Phase: protocol RIB keys and views** -- the protocol pipeline (`parseProtocolOperations`, `showProtocolPipeline`) takes every shared `| limit` key and every shared view on an injected protocol RIB (AC-17, C-8).
   - Tests: `TestProtocolPipelineSharedLimitKeys`, `TestProtocolPipelineSharedViews`, `TestProtocolPipelineTotalsPerProtocolFamily`
7. **Phase: readers and docs** -- convert the Looking Glass, interop checkers, fixtures, the graceful-restart tests, `.ci` tests and docs by script (AC-9).
   - Verify: the converted suites, `show-rib-bgp-default-scope`, `show-rib-bgp-best-envelope`, `show-rib-bgp-provider-forked`, `show-rib-bgp-hidden-reasons`, `show-rib-bgp-limit-origin-stale`, `show-rib-bgp-limit-rpki`, `show-rib-bgp-limit-rpki-store-silent`, `show-rib-bgp-limit-rpki-store-stopped`, `show-rib-bgp-read-only`, `show-rib-bmp-shared-keys-views`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-18 has an implementation at file:line |
| Feature completeness | Every user story has a working path |
| Correctness | Every row answer is the D-3 envelope; no core key written zero for a value BGP lacks |
| Naming | Core field names exactly as D-3; `advertised` the one scope word |
| Data flow | The table is reached only through the hidden command |
| Operator errors and doctor codes | Every refusal names a living spelling (I-6) |
| Rule: no-layering | `bestResult`, `best-path`, `show bgp rib` in `bgp-rib`, `rpfLookup` and `sent` deleted, not kept beside the new ones (I-5) |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| No `best-path` key | `TestBGPBestEnvelope`, the AC-9 grep |
| No `show bgp rib` in `bgp-rib` | `TestQueryRoutesHiddenCommandDeclared`, the AC-8 grep |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | The provider's RPC `request bgp rib provider-query` is refused when typed (AC-2); operators reach the table through `show rib bgp`, authorized on the canonical line (child 2). The plugin command `request bgp rib query-routes` is hidden plumbing like `request bgp adj-rib-in query-routes`: child 2 leaves a hidden command that is no provider's RPC runnable when typed in full; the dispatcher authorizes it as a write, so the built-in `read-only` profile is refused it while `show rib bgp` stays readable (AC-16) |
| Resource exhaustion | The streamed walk keeps one reused buffer and holds no lock across a yield, as today; the `\| limit rpki` state questions go in batches bounded by `EligibilityBatchMax`, asked with no lock held, and only when the key is typed |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood -> RESEARCH |
| A decision of the umbrella or child 3 does not fit | DESIGN of the owning spec |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Making `| best` the ordinary BGP row with `selected` true removes a second row layout, so every view and every generic pipe reads one shape.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One BGP row layout for every view | Keep `bestResult` beside the row | D-3; `ai/rules/no-layering.md` |
| `distance` null on BGP rows | BGP's configured class distance | The Loc-RIB discards a producer's distance; BGP holds none |
| Hidden plumbing command reached by forwarding | Keep `show bgp rib` as the plugin command name | Ruling 2: no command named `show bgp rib` survives |
| `bgp-rib` declares `request bgp rib query-routes` alone; child 4 owns `request bgp rib provider-query` | One name for the engine RPC and the plugin command | Two names, no recursion through the dispatcher's lookup (R1, C-1) |
| `selected`, `hidden`, `ecmp-paths` from recorded facts | Constants per view | A constant is a silently wrong value for a direct advertised row or an excluded path (C-3, C-4, C-7) |
| RFC 6811 state read through the receive gate's query | A copy in `bgp-rib` | The receive store owns the state; one channel already reaches it (C-6) |

## Known Limitations
- Bare `show rib` shows only the best CIDR path BGP offered the Loc-RIB; every BGP path is `show rib bgp`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-18 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/bgp/plugins/rib/`, `./le test unit pkg path ./internal/component/bgp/plugins/adj_rib_in/`, `./le test unit pkg path ./internal/core/bgp/ribevents/`, `./le test unit pkg path ./internal/component/lg/`, `./le test unit pkg path ./internal/le/interoplab/bgp/`, `./le test unit pkg path ./internal/test/fixture/`, `./le test unit pkg path ./internal/component/bgp/plugins/gr/`, `./le test functional plugin`, the interop scenarios whose checkers changed (SRv6 resolvability, best-route transit, RPKI reload)
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit:** the main session commits the set together with the removal of `plan/post-release/features/spec-show-rib-every-protocol.md`; this child's implementation commit, shared with child 4 (C-1), carries code, tests, docs and the edited spec
