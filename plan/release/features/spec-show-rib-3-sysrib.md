# Spec: show-rib-3-sysrib

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers` (the protocol provider registry, the `show rib` tail judgment and leftover-word refusal reading registered redirects, BGP's leftover-word redirect converted from `ribWordBelongs` (C-3), and the pipe-chain merging this child declares its base set into), `spec-show-rib-2-plugin-declaration` (provider forwarding in the dispatcher, so a `\| limit protocol <p>` with a provider never reaches `sysrib`). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-16 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 3 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. This child makes `sysrib` the owner of the unified `show rib`: bare `show rib` answers every Loc-RIB candidate path as flat rows in the unified `{"routes": [...]}` envelope (umbrella D-3); `sysrib` declares `show rib`'s shared `| limit` keys and views (`| best`, `| hidden`, `| ecmp` and the answer-replacing views), registers `SelectByFirstAccepting(longest-match, exact, prefix, protocol)` (umbrella D-1), and declares `show rib` open to protocol providers; it moves the value kinds those keys need from `internal/component/bgp/plugin` into `sysrib` and deletes the BGP registrations in the same change (umbrella I-4); it adds the children `show rib rpf` and `show rib nexthop`; and it deletes `show rib candidates`, `show nexthop-table` and `show ecmp-groups`. It states the envelope rules every provider child (4 to 9) cites: the null rule for a core field with no value, what `selected` means on a provider's row, and what `table` carries. It converts, in the same work, every user the repository carries of the spellings it deletes and of the bare `show rib` answer it reshapes: code senders, interop checkers, fixtures, demos, tests and docs (`ai/META-DECISIONS.md`, "Ze is pre-release"). Two rulings since the approval bind it. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move"): the three deleted spellings get Ze's ordinary unknown-word or unknown-command refusal, and nothing recognises them. Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no authorization-profile migration is owed.

What `sysrib` answers today, and what this child turns it into:

| Command today | What it answers today | After this child |
|---------------|-----------------------|------------------|
| `show rib` | Selected Loc-RIB winner per prefix (`sysRIB.showRIB`), a bare JSON array | `show rib \| best` (or `show rib best`), in the `routes` envelope |
| `show rib candidates` | Every Loc-RIB candidate path, nested `paths[]` per prefix | Bare `show rib`, flat rows in the `routes` envelope; `candidates` is an ordinary unknown word after `show rib` |
| `show nexthop-table` | Resolved next-hop tracking table (`sysRIB.showNHTable`) | `show rib nexthop`; `show nexthop-table` is an unknown command |
| `show ecmp-groups` | Equal-cost groups the system RIB holds (`sysRIB.showECMPGroups`) | `show rib \| ecmp`; `show ecmp-groups` is an unknown command |
| `show bgp rib rpf` (served by `bgp-rib`) | Longest-match RPF lookup in the system Loc-RIB | `show rib rpf`, served by `sysrib` with no BGP dependency; children 4 and 5 delete `show bgp rib rpf` |

Widened scope (2026-12-16, a small defect found in this work, `ai/META-DECISIONS.md` "How agents work"): the shared `show rib` query (`ribrows.Query.addLimit`) refused a `| limit <key>` typed with no value with the fix `ze show rib | limit protocol static` whatever key was typed, so `| limit exact` was told to run a different question, and its value refusals carried examples written beside the value kinds' own (`10.0.0.0/24` for `exact`, whose kind gives `192.0.2.0/24`). The dispatcher's partition refuses a one-word `| limit` before any producer reads it, so the query's refusal answers a caller that hands it operations unjudged; it still owes a fix that runs. The fix types the key the operator typed with the example its own value kind declares, and a key `show rib` does not declare is fixed with the `protocol` key. The examples have one source, the value kind: `ribrows` is a core leaf that cannot import the command registry, so `sysrib`, which declares each key's kind, registers the lookup from `init()` (`ribrows.RegisterKeyExamples`), and `ribrows` keeps no example of its own. AC-14 holds it.

Widened scope (2026-12-16, the same class as AC-14, landed before children 4 to 9 so their tests assert it): the dispatcher refused `| limit <key>` typed with no value (`show rib | limit exact`) in its pipe partition with a plain sentence, `pipe filter limit requires a value after key exact; use: | limit exact <value>`, whose fix is a placeholder, not a command that runs, and which is no operator error. The dispatcher already judged an empty value (`| limit <key> ""`) by the key's kind: the partition records the keyed operation it refused for the value it lacks and the line reader words the refusal by the kind (`judgeDeclaredLimits`). That one route now also takes a key typed with no value: the refusal is an operator error, `missing <noun> in | limit <key>`, its why what the kind takes, its fix the whole line, with the operations typed before the key, followed by the key and the kind's example (`show rib | limit exact 192.0.2.0/24`, `show metrics | limit name name1`). A key that declares no kind has no example: its why says what it takes and its fix is the command's help. The partition's sentence stays the guard of a route that does not read the line. AC-15 holds it.

Widened scope (2026-12-16, two small defects found in this work, `ai/META-DECISIONS.md` "How agents work"): the `address-family` value kind this child moved into `sysrib` named its value `BGP family` in every refusal, so `show rib isis | limit family ipv99` answered `unknown BGP family ipv99` on a command that is not BGP's; the kind is shared by `show rib`, `show bgp peer` and `show bgp rib`, and its values are address families (`ipv4/unicast`), as its plural already says. The kind's noun is now `address family`, and every user that pinned the old text is converted (the unit tests of `show bgp peer` and `show bgp rib`, the `show-bgp-tail-words-and-limit-kinds-typed` UI test, the command reference). And `docs/guide/route-policy.md`, "Seeing the hidden paths", cited `candidatesPrefix`, which the deletion of `show rib candidates` removed, and still taught `show rib candidates`: its anchor now names the producers of today's answer (`candidateEntryOf`, `candidatePathOf`, `routeViewClient.ShowRIB`, `candidateRow`, `hiddenReasonOf`) and its prose describes bare `show rib`, `| best` and `| hidden` as `show_rib.go` builds them. Progress: both fixes are written; the scoped unit tests, the UI test and the changed-code lint are owed to the main thread. AC-16 holds it.

Widened scope (2026-12-16, a defect found in this work, the class of AC-14): the shared query looked a `| limit family` value up again with `family.LookupFamily` in the producer's own process, after the dispatcher had judged it against the daemon's registry, which also holds families plugins declare at Stage 1 (`registerPluginFamilies`). With `sysrib` forked, a family the dispatcher accepted was refused with `show rib | limit family cannot read <f>` and a false why: a wrong refusal, and the second operator refusal the 2026-12-13 row of `docs/architecture/api/commands.md` forbids. The query now narrows by the judged canonical name with no lookup, and its refusals of what the dispatcher refuses first are guards naming the dispatcher defect. Two refusals of `Query.Add` were still worded as operator refusals although the partition refuses their lines first: an operation `show rib` does not declare, and `| totals` with `| histogram` (both declared to replace the answer, so the second is a later view the partition refuses); they are guards now, their problem and fix unchanged, and `TestQueryRefusals` asserts that their why names the dispatcher defect and that the key given twice, the one real refusal, does not (fix written, unit tests owed to the main thread, test change owes a ze-test-judge verdict). The daemon and a forked system RIB are built from the same commit, so they implement the same address families, and no work is owed in this child to make a forked system RIB decode them. Thomas ruled on 2026-12-16 (voice-transcribed): "The RIB code the reactor code are based on the same commit compile and therefore the families implemented are the same in both side and need no developement to ensure they work. external plugin which may need what the RIB need are out of scope ATM." A family only an external plugin declared at Stage 1, which plugin route install admits into the Loc-RIB and which a forked system RIB cannot decode, is therefore outside this child and out of scope at the moment (the 2026-12-16 row of `docs/architecture/rib/unified-locrib.md`, `## Design decisions`). Progress: fix, unit tests and the `unified-locrib.md` paragraph written; unit tests and lint owed to the main thread; test changes owe a ze-test-judge verdict.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/rib/unified-locrib.md` - the Loc-RIB, hidden paths, the route-view placements, candidate commands.
  -> Constraint: `sysrib` arbitrates nothing itself; it reads the daemon Loc-RIB, internal (local reader) or forked (`route-view-*` operations and `selectedProjection`), and both placements answer alike (owner requirement of 2026-11-12).
  -> Constraint: `OSPFRouteType` is the OSPF path type, not `RouteType`, the forwarding action ("The fields an import chain reads").
  -> Constraint: a hidden path stays stored and is listed by `Inspect` and `Iterate`, never selected; `Path.HiddenBy` names the chain role that hid it.
- [ ] `docs/architecture/api/commands.md` - "Design decisions".
  -> Decision: a command path names the subject and stops; scope, presentation and format are pipe operations (2026-08-21).
  -> Decision: one word after a command is judged as child command, then declared view, then default selector (2026-12-09).
  -> Decision: no backward compatibility to earlier command spellings; a former spelling gets the ordinary refusal (2026-12-13).
  -> Constraint: every `| limit` key declares its value kind; a value the kind refuses is refused with a problem, a why and a fix (2026-12-10).
  -> Constraint: `| limit` is pre-processing before any answer-replacing view (2026-12-12).
- [ ] `ai/doors/system.md`.
  -> Constraint: a compile tag is a boundary: `sysrib` never imports a gated package, and reaches a gated protocol only through a registry the protocol fills from its own `init()` ("The core knows nothing, and everything registers").
  -> Constraint: code that only works internal is broken ("A plugin can run in another process").

**Key insights:**
- `show bgp rib rpf` (`RIBManager.rpfLookup`) runs `loc.LPM(fam, addr)` on the system Loc-RIB, not on BGP's table, so `show rib rpf` belongs to `sysrib`, which already holds an LPM-capable view of that Loc-RIB in both placements.
- The kinds `show rib`'s shared keys need (`route-protocol`, `address-family`, `exact-prefix`, `route-prefix-text`, `ip-prefix-fragment`) are registered by `internal/component/bgp/plugin`, which `ze_bgp` compiles out, so a build without BGP could not judge `show rib 10.0.` or `show rib | limit protocol static`. Moving them into `sysrib` (in every build) fixes that, and deleting the BGP registrations in the same change keeps each kind registered once (`command.RegisterValueKind` panics on a second registration, as `register_value_kind.go` records for `ip-prefix`).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/sysrib/register.go` - `commandDecls` declares `show rib` (columns `prefix`, `next-hop`, `protocol`, `priority`, `family`, `route-type`, `ecmp-paths`), `show rib candidates` (default selector `prefix`), `show nexthop-table` and `show ecmp-groups`; `init` registers them through `registry.Registration.Commands`, `Pipes: candidatesPipeDecls()` and `command.RegisterDeclaredShapes`; `routeViewCommandHandler` dispatches the four and refuses any other command with a message naming all four.
- [ ] `internal/component/sysrib/candidates.go` - `candidateEntry` nests `paths[]` per prefix (`candidatePath`: `source`, `instance`, `next-hop`, `interface`, `distance`, `metric`, `tag`, `level`, `route-type` from `OSPFRouteType`, `selected`, `hidden`, `hidden-by`, `chain`); `candidatesPrefix` reads the one `| limit prefix` key; `candidatesPipeDecls` declares it with kind `network-prefix`; `candidateEntryOf` renders a `PathGroup` with hidden paths included.
- [ ] `internal/component/sysrib/register_value_kind.go` - registers `network-prefix` (`netip.ParsePrefix`, host bits cleared) in `sysrib`, because `ip-prefix` is BGP's and a second registration would panic.
- [ ] `internal/component/sysrib/sysrib.go` - `showRIB` renders one selected route per prefix as a bare array (`prefix`, `family`, `next-hop`, `protocol`, `priority`, `route-type` as the forwarding action, `ecmp-paths`); `showNHTable` the next-hop tracking table; `showECMPGroups` the equal-cost groups computed from the RIB.
- [ ] `internal/component/bgp/plugin/register_limit_value_kinds.go` - registers `address-family`, `ip-prefix`, `as-number`, `nonzero-as-number`, `peer-selector`, `peer-selection` and `route-protocol` (`checkRouteProtocol` reads `redistevents.ProtocolIDOf`; `Enumerate: redistevents.ProtocolNames`).
- [ ] `internal/component/bgp/plugin/register_rib_value_kinds.go` - registers `exact-prefix`, `rib-path-pattern`, `as-path-regexp`, `community`, `route-prefix-text` and `ip-prefix-fragment`, whose `Belongs` today is `ribWordBelongs` (names `show bgp rib`'s keys `asn`, `family`, `community`, `peer`, calling BGP's checks: `checkASNumber`, `checkAddressFamily` (the `address-family` kind's check, in `register_limit_value_kinds.go`, which this child moves), `checkCommunity`, `mistypedIPForm` and `checkPeerSelection`, in that order).
- [ ] `internal/component/command/value_kind.go` - `LookupValueKind(name)` answers the kind registered under a name (its `Check` included), the route by which BGP's redirect reaches the moved `address-family` check; `RegisterValueKind` panics on a name registered twice.
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `rpfLookup` takes `family <f> address <a>`, refuses a non-CIDR family, and answers `source`, `family`, `found`, `matched-prefix`, `next-hop`, `distance`, `metric` from `loc.LPM` (child 5 removes it; read here as the behavior `show rib rpf` takes over).
- [ ] `internal/component/command/command_scope.go` - `SelectByFirstAccepting(choices ...SelectorChoice)`, `RegisterDefaultSelector`, `DefaultSelector.Keys` (child 1's subsystem; this child only calls them).
- [ ] `internal/core/redistevents/registry.go` - `ProtocolNames` answers the names registered at the moment of the call, sorted; `ProtocolIDOf` looks one name up.
- [ ] `internal/core/routingtable/registry.go` - `Registry.Resolve` maps a routing-table name to its kernel table ID; `MainTableName` is `default` (ID 0, the kernel main table), answered for an omitted name too; any other name must be configured, else `not found`; `GetRegistry` answers the process-wide registry. It has no method that lists the names.
- [ ] The users of the deleted spellings and of the bare `show rib` answer, found by `git grep` on 2026-12-14 (census below):
  - `internal/component/policy/doctor.go` `hidesNextHopDiagnostic`: its help and fix name `show rib candidates`; `internal/component/policy/register_doctor_codes.go`: the code's description and example name it too.
  - `internal/le/interoplab/bgp/check_fib_depth.go` `waitZeECMPGroup`, `waitZeNextHopResolved`, `requireZeECMPGroup`, `requireZeNextHopResolved` (with `register_fib_depth.go`'s command constants): send `show ecmp-groups` and `show nexthop-table` and decode both bare arrays.
  - `internal/le/interoplab/bgp/check_import_policy.go` `waitRIBCandidates`, `check_ospf_redistribute_default_diagnostics.go`, `check_rib_candidates_predicate.go`: send `show rib candidates | limit prefix` and read `paths[]`. `checkISISImportPolicy` in the same file also reads bare `show rib` (a wait for the control prefix, and an `opRequireAbsent` of the hidden IS-IS prefix), so its absence check reads `show rib | best` too.
  - `internal/le/interoplab/bgp/check_import_policy_placement.go` (an `opRequireAbsent` of a hidden prefix in bare `show rib`, line 154), `check_import_policy_reload.go`, `check_virtual_link_diagnostics.go`: read bare `show rib`. Once bare `show rib` lists hidden paths, an absence check of a hidden prefix must read `show rib | best`.
  - `internal/test/fixture` (`plugin_fixture_06.go`, `plugin_fixture_06_fib.go`, `plugin_fixture_07_fib.go`, `plugin_fixture_08_drivers.go`, `rib_import_policy_fixture.go`, `register_rib_import_policy.go`, `rpki_selected_revalidation.go`, `sysrib_health_daemon_fixture.go`, `terminal_cover_fixture.go`, `blackhole_honor.go`, `fib_withhold_controller_fixture.go`, `static_distance_fixture.go`, `constants.go`): send the deleted spellings or bare `show rib`.
  - `internal/le/site/terminaldemo/validate_runtime.go`: waits for a prefix in `show rib | no-more` (the selected route), so it reads `show rib | best`.
  - `internal/le/test/netlab/live_diagnostics.go`: captures `show rib` as `rib.json`, a diagnostic file nothing parses; it stays `show rib` and now captures every candidate.
  - `internal/le/test/deployment/vpp_srv6_connected_integration_linux_test.go`, `internal/plugins/fib/kernel/fibwithhold_integration_linux_test.go`: dispatch `show rib` and decode its answer.
  - `internal/component/command/registrywalk/census_kinds_test.go` (a census row for `show rib candidates`'s `prefix` key) and `internal/component/plugin/server/command_registry_test.go` (lists `show ecmp-groups`).
  - Comments naming `show rib candidates`: `internal/core/rib/locrib/candidate.go` (`Path.HiddenBy`), `internal/core/rib/locrib/policy_metrics_test.go`, `internal/core/rib/policy/policy.go` (`ChainRole.String`).
  - Checked and not users: `internal/test/runner/engine_steps_test.go` (the text `show rib` with canned answers tests the runner's step parsing, never `sysrib`'s answer) and `internal/component/bgp/plugins/rib/rib_next_hop_visibility_test.go` (asserts a BGP warning names `show rib`, which stays a living spelling).

**Behavior to preserve:**
- Every query answered today by `show rib`, `show rib candidates`, `show nexthop-table`, `show ecmp-groups` and `show bgp rib rpf` stays answerable through `show rib`, `show rib rpf` or `show rib nexthop`, with no field of today's answers lost.
- Loc-RIB admission, cross-source selection, hidden-path marking, next-hop resolution and ECMP assembly are unchanged: this child changes only how they are asked for and printed.
- Internal and forked `sysrib` answer identically (`docs/architecture/rib/unified-locrib.md`, owner requirement of 2026-11-12).
- `show route` / `show route lookup` and `show fib *` stay distinct subjects outside `show rib`.

**Behavior to change:**
- Bare `show rib` answers every Loc-RIB candidate path flat, one row per path and one per equal-cost next hop (E-1), in the D-3 envelope, with `selected`, `hidden` and `hidden-reason` marked; `ecmp-paths` becomes the group's member count, where today's bare `show rib` carries a list of members (`showRIB`).
- `show rib | best` (or `show rib best`) narrows bare `show rib` to the selected rows (today's bare `show rib`), in the same envelope.
- `show rib | hidden` narrows to hidden paths; `show rib | ecmp` narrows to the selected rows that carry equal-cost paths (today's `show ecmp-groups`).
- `show rib`'s default selector is `SelectByFirstAccepting` in the order IP address, CIDR prefix, IP prefix fragment, registered protocol name.
- `show rib | limit protocol <p>` for a registered protocol with no provider answers the Loc-RIB rows of `<p>` from `sysrib`.
- `show rib rpf` moves into `sysrib`; `show rib nexthop` replaces `show nexthop-table`.
- `show rib candidates`, `show nexthop-table` and `show ecmp-groups` are deleted and get the ordinary refusal (Ruling 2); `routeViewCommandHandler`'s refusal names only living commands.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| System RIB candidates and selected reads | `internal/component/sysrib/candidates.go` `candidateEntryOf`, `candidatePathOf`; `internal/component/sysrib/sysrib.go` `showRIB`, `showECMPGroups` | `show rib candidates` nests `paths[]` per prefix through the route-view worker; `show rib` and `show ecmp-groups` read `sysrib`'s own selected state | Reshapes: bare `show rib` renders one row per candidate path (from the same scan `candidateEntryOf` reads) and joins the selected row's forwarding facts (`ecmp-paths`, forwarding action) from the selected state; the nested shape, the bare array and `showECMPGroups`'s separate answer are deleted, not kept beside the new one |
| Next-hop table | `internal/component/sysrib/sysrib.go` `showNHTable` | Serves `show nexthop-table` at the root | Moves under `show rib nexthop`, behind `RegisterChildBoundary("show rib")`, with the same rows in a named envelope |
| Loc-RIB RPF lookup | `internal/component/bgp/plugins/rib/rib_commands.go` `rpfLookup`; `internal/component/sysrib/projection.go` `selectedProjection.LPM` | `show bgp rib rpf` queries `loc.LPM` through `bgp-rib`; `sysrib` already holds an LPM over the selected view when forked | Replaces: `show rib rpf` answers in `sysrib` from its own view of the Loc-RIB (the local reader internal, `selectedProjection.LPM` forked), with today's fields; children 4 and 5 delete the BGP command and `rpfLookup` |
| Multi-kind default selector | `internal/component/command/command_scope.go` `SelectByFirstAccepting`, `RegisterDefaultSelector` | `show bgp rib` registers it for `longest-match`, `exact`, `prefix` | Used: `sysrib` registers it on `show rib` in the order `longest-match`, `exact`, `prefix` (with kind `ip-prefix-fragment`), `protocol` |
| Value kinds | `internal/component/bgp/plugin/register_limit_value_kinds.go`, `register_rib_value_kinds.go`; `internal/component/sysrib/register_value_kind.go`; `internal/component/command/value_kind_generic.go` | `route-protocol`, `address-family`, `exact-prefix`, `route-prefix-text`, `ip-prefix-fragment` are registered by BGP (`ze_bgp`); `network-prefix` by `sysrib`; `ip-address-no-zone` and `name` are generic in `command` | Moves the five BGP kinds into `sysrib` with their checks unchanged and deletes their BGP registrations in the same change (I-4); the one change the move makes to a kind is the `address-family` kind's noun, which names its value an `address family` where it named a `BGP family`, because the kind now serves `show rib` as well as `show bgp peer` and `show bgp rib` (AC-16). BGP's commands keep naming them by the same kind names, so no BGP command declaration changes, and BGP's leftover-word redirect (child 1, C-3) reaches the moved `address-family` check through `command.LookupValueKind`. The other BGP kinds stay in BGP. Adds one kind of its own, `routing-table` (E-3), whose check reads `routingtable.Registry.Resolve` |
| Redistribution protocol registry | `internal/core/redistevents/registry.go` `ProtocolNames`, `ProtocolIDOf` | Answers the protocol names this binary registered from `init()` | Read, not changed: the `route-protocol` kind and the `protocol` selector choice accept exactly the names it answers, with no list in `sysrib` |
| Child boundary | `internal/component/command` `RegisterChildBoundary` | Confines a parent's declared pipes away from its child commands (used by `show bgp`) | Used on `show rib`, so `rpf` and `nexthop` do not inherit `show rib`'s keys and views |
| Protocol provider registry | Child 1 (`spec-show-rib-1-command-providers`) | Does not exist before child 1 | Used: `sysrib` declares `show rib` open to providers, and its keys and views are the base set child 1 merges a provider's into |
| Dispatcher judgment of a `\| limit` value by its key's kind | `internal/component/command/tail_judgment.go` `judgeDeclaredLimits`, `judgeValuelessLimit`; `internal/component/command/pipe_partition.go` `pipePartition.valueless` | The line reader judges each declared `\| limit <key> <value>` the partition hands it by the key's kind (`judgeKeyValue`) and refuses a value the kind refuses with a problem, a why and the whole line as the fix; a `\| limit <key> ""` the partition refused for its empty value is judged by the kind's check the same way. A key typed with no value is refused by the partition alone, with its sentence `pipe filter limit requires a value after key <key>; use: \| limit <key> <value>` | Extends (AC-15): the partition records a declared key typed with no value in the same `valueless` list, and `judgeDeclaredLimits` judges it in typed order among the declared operations (`judgeMissingKeyValue`): the problem `missing <noun> in \| limit <key>`, the why the kind's form or enumeration (`KindWhy`), the fix the stages typed before the key, then the key and the kind's example (`command.KindExample`); a key with no kind answers what it takes and the command's help. The partition's sentence stays, as the guard of a route that partitions a chain without reading the line; no second refusal path is added |
| Value kind example | `internal/component/command/value_kind.go` `ValueKind.Example`, `KindExample`; `internal/component/sysrib/show_rib_pipes.go` `showRIBKeyExample` | `KindExample` answers the value a refusal's fix carries for a kind: its declared `Example` while its check accepts it, else the smallest value its enumeration answers, else the declared `Example`; the dispatcher's kind refusals (`kindRefusal`) fix their line with it | Extends (AC-14): `sysrib` reads it for each key `showRIBKeyValues` declares (`showRIBKeyExample`) and hands that lookup to `ribrows` through `ribrows.RegisterKeyExamples` from `init()`, because the core leaf `ribrows` cannot import the command registry; the query's refusal fixes then carry the kind's own example, with no example written in `ribrows` |
| Shared `show rib` query | `internal/core/rib/ribrows/query.go` `Query`, `Query.Add`, `Query.addLimit`, `limitFix` | Reads a `show rib` line's own operations for `sysrib` and every provider: the `\| limit` keys narrow the read, `\| best`, `\| hidden` and `\| ecmp` keep rows, `\| totals` and `\| histogram` replace the answer; `addLimit` refuses a value a key's kind should have refused rather than reading it as no narrowing, and refused a stage with no value with the fix `ze show rib \| limit protocol static` whatever key was typed | Extends (AC-14): a stage with no value, no key or an undeclared key is refused with a fix that types the key the operator typed (the `protocol` key for a missing or undeclared one) with its kind's example read through `RegisterKeyExamples`, and bare `ze show rib` when no lookup is registered; the query keeps no example of its own and judges no value again (the 2026-12-13 row): `\| limit family` narrows by the canonical name the dispatcher judged, with no registry lookup, so a forked producer narrows a family only the daemon registered; every refusal of what the dispatcher refuses first (those stages, a value its key's parse refuses, a family not named `<afi>/<safi>`, an operation `show rib` does not declare, and `\| totals` with `\| histogram`, two views declared to replace the answer, of which the partition hands a command one) is a guard whose why names the dispatcher defect. `ribrows` keeps its own guard text rather than `command.TwoViewsFault`: a core leaf may not import the command component. The one real refusal that stays in the query is a key given twice on one line (`addLimit`: `show rib \| limit <key> is given twice`, its fix `ze show rib \| limit <key> <value>` with that key once), which the dispatcher does not refuse: it judges the line's shape, not a value, so the 2026-12-13 row, which forbids a second refusal of a value, does not forbid it |
| Generic `\| count`, `\| status` and `\| summary` | `internal/component/command/pipe_catalog.go` `pipeNameCount`, `pipeNameStatus`, `pipeNameSummary` (the catalog entries of kinds `pipeCount`, `pipeStatus`, `pipeSummary`); `internal/component/command/pipe.go` `applyCount`; `internal/component/command/pipe_tree_ops.go` `applyStatus`, `applySummary` | Generic operations over any structured answer: `\| count` answers `{"count": N}`, N the rows the answer holds (`rowsForOperator`, which refuses an answer holding several row sets rather than count its keys); `\| status` a flat status document rolled up from the answer's state and health fields; `\| summary` the answer's top-level scalar fields, or `{"count": N}` for a bare row list | Used, not replaced (C-2(a)): `sysrib` declares none of the three on `show rib`, so on bare `show rib` they run as residual pipes over the `routes` envelope and no second implementation exists where the generic one answers (the 2026-11-30 row of `docs/architecture/api/commands.md`); `\| count` counts the rows of `routes`, and `\| summary` answers the envelope's counters (`routes-total`, `prefixes-total`, `routes-selected`), its top-level scalars. A provider may replace one of them on the line that selects it, with the generic's data format (the same row) |
| BGP RIB `\| totals` and `\| histogram` | `internal/component/bgp/plugins/rib/rib_pipeline.go` `terminalTotals` (answered by `countRouteDestinations`, `rib_pipeline_totals.go`) and `histogramTerminal`; declared on `show bgp rib` by `internal/component/bgp/plugins/cmd/rib/rib.go` (`pipeOpTotals`, `pipeOpHistogram`, each `ReplacesAnswer`) | On `show bgp rib` only: `\| totals` answers `{"prefix-count": N, "path-count": N}` over BGP's walk, and `\| histogram` answers `{"histogram": {<family>: {"/<length>": <routes>}}, "count": N}`, routes counted per family and prefix length | Stands apart; neither extended nor replaced here (C-2(b) is the alternative that would have made them `show rib`'s). `show rib`'s `\| totals` and `\| histogram` (C-2(a)) are views of the command `sysrib` owns, computed over the shared row by `ribrows` (`TotalsOf`, `HistogramOf`), and their answers are the command's data format: `{"totals": [{"family", "protocol", "routes-total", "prefixes-total", "routes-selected"}]}` and `{"histogram": [{"family", "prefix-length", "prefixes"}]}` (`ribrows.Totals`, `ribrows.Histogram`), prefixes counted per length where BGP's counts routes. BGP's two terminals keep answering `show bgp rib` until the BGP children delete it. On `show rib bgp \| histogram` every stage travels to the BGP provider, which answers in `show rib`'s format and never in BGP's own, because the 2026-11-30 row forbids "a provider answering with another data format than the command's". The umbrella's children table places that work: child 4 (`spec-show-rib-4-bgp-commands`) registers the `bgp` provider on `show rib` and its forwarding to BGP's hidden query RPC, and child 5 (`spec-show-rib-5-bgp-rib`, subsystem `internal/component/bgp/plugins/rib`) owns that RPC and the pipeline behind it, so child 5 carries converting what `terminalTotals` and `histogramTerminal` answer on that route to the `ribrows.Totals` and `ribrows.Histogram` shapes |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | `sysrib` imports no protocol; the moved kinds and the `protocol` choice read `redistevents`, which each protocol fills from its own `init()`, and the kinds leave the `ze_bgp`-gated package for one present in every build |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | `internal/component/sysrib` (primary design document) | "Please change it so we support it both from internal and external correctly." | agrees | Every answer this child adds or reshapes (bare `show rib`, its views, `show rib rpf`, `show rib nexthop`) reads the Loc-RIB through the placement `sysrib` runs in, the local reader internal and the route-view operations and `selectedProjection` forked, and AC-9 with R-4 prove the two answer alike (Behavior to preserve) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib` (primary design document) | "`OSPFRouteType` is the OSPF path type, which is not `RouteType`, the forwarding action." | agrees | The flat row keeps the two facts apart: core `route-type` is the OSPF path type, the forwarding action goes under `attributes` (C-1); no stored field changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/sysrib` (primary design document) | "treating an address family that only an external plugin introduces as in scope for the RIB at the moment" | agrees | A forked `sysrib` is built from the daemon's commit and decodes every family Ze compiles, so AC-14 owes no forked-decode work; `\| limit family` on the forked `sysrib` is proven over a family Ze compiles (`show-rib-sysrib-forked`), and a family only an external plugin declares is outside AC-14 and this child |
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | Every `show rib` answer, `show rib rpf` included, reads the view `sysrib` holds in its placement (local reader internal, route-view operations and `selectedProjection` forked); AC-9 proves both alike |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "The pipe wins: a command path names the subject and stops" | agrees | `show rib` is the subject; scope is `\| limit`, presentation is a view; `rpf` and `nexthop` are distinct child subjects, not scope or presentation |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it" | agrees | `\| best`, `\| hidden`, `\| ecmp` narrow `sysrib`'s own answer and keep its data format. The row as amended permits the one stage that does more, the hand-off of `\| limit protocol <p>` to a registered provider on a command its owner opens to providers: `sysrib` opens `show rib` (AC-12), names no protocol, and answers `\| limit protocol <p>` itself only for a protocol with no provider (AC-3), so nothing here departs from the row; the hand-off itself is built by children 1 and 2 |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No storage, restart or restore change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | The envelope's counters render above the `routes` list in `\| text` and `\| table`; JSON keeps its shape |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No `show bgp` command changes here |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Each operational subject owns one rich, logically nested data tree" | agrees | The Loc-RIB views (`show rib candidates`, `show ecmp-groups`) fold into the one subject `show rib`; bare `show rib` reads Loc-RIB only, never a protocol table |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Every keyed narrowing is `\| limit <key> <value>`; `\| best`, `\| hidden`, `\| ecmp` are zero-argument views, not single-key pipes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | Every answer is a list of rows carrying `prefix`, `family`, `protocol`, `next-hop`; the declared address fields stay `prefix` and `next-hop` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | None of those commands changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Uniform route payload shape and pipe lookup" | agrees | `sysrib`'s rows follow it: core facts top level, fields only some protocols carry under `attributes`, reached by nested pipe lookup; the row's `show bgp rib` wording is children 4 and 5's |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show rib` declares one, `SelectByFirstAccepting`, in `sysrib` where it declares its pipes; `show rib rpf` and `show rib nexthop` declare no `\| limit` key and no selector |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "When the one word typed after a command names a view that command registers" | agrees | `show rib best` runs as `show rib \| best`; the children `rpf` and `nexthop` are judged first |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "A word left over after a command's declared grammar" | agrees | `show rib candidates` and any word no choice accepts get child 1's leftover-word refusal, with a fix |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Each shared key of `show rib` declares its kind (Transformation Path step 1); the row's examples (`show isis route`, `show bgp rib`) stay true until children 4 and 8 delete those commands and edit them |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | The `address-family` kind moves to `sysrib` with its check unchanged (registry lookup, no shorthand), so `show bgp` and `show bgp rib` judge as before, and `show rib \| limit family` takes the same kind (umbrella D-4) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `show rib candidates`, `show nexthop-table` and `show ecmp-groups` are deleted; nothing recognises them and no message names them (AC-8). The row also forbids a second operator refusal of a value beside the key's type, so the shared query judges no `\| limit` value again: `\| limit family` narrows by the canonical name the dispatcher judged against the daemon's registry, with no lookup of its own, so a family a plugin declared at Stage 1, which a forked system RIB's registry does not hold, narrows instead of being refused; and the query's refusals of what the dispatcher refuses first (a stage with no key or no value, an undeclared key, a value its parse refuses, a family not named `<afi>/<safi>`, an undeclared operation, `\| totals` with `\| histogram`) are guards that name the dispatcher defect, never a second judgment of a value: each accepts every value its key's kind accepts and fires only on a line that skipped the dispatcher (AC-14) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "A command may not register a view" | agrees | `show rib`'s views (`best`, `hidden`, `ecmp`, `status`, `summary`, `count`, `totals`, `histogram`) differ from its children `rpf` and `nexthop` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "A configured object whose name is the word of a child command" | agrees | `show rib`'s selector takes IP forms and protocol names, never a configured object's name, so `rpf` and `nexthop` hide no object |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`show rib` takes the same three IP forms as its default selector, in the same order and with the same fragment grammar, and a 4th choice after them, a protocol the RIB has registered" | agrees | `show rib` registers `SelectByFirstAccepting(longest-match, exact, prefix, protocol)` (umbrella D-1): an address, a CIDR prefix and the start of one (`prefix` with kind `ip-prefix-fragment`) are judged first, in the row's order and with its fragment grammar, and a registered protocol name only after them, so `show rib bgp` runs as `show rib \| limit protocol bgp` and `fe80` and `dead` are refused (AC-3). The protocol choice is judged by the `route-protocol` kind, which reads the redistribution registry, never by a case in the dispatcher naming the RIB. The row's `show bgp rib` sentences are children 4 and 5's, which reword them when they delete that command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`\| limit` is pre-processing" | agrees | `sysrib` applies every `\| limit` to its Loc-RIB read before `\| best`, `\| hidden`, `\| ecmp` or an answer-replacing view runs |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "The BGP peers are their own subject, `show bgp peer`" | agrees | No `show bgp` change; the row already leaves the RIB to `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`show bgp peer` answers the peer rows themselves" | agrees | No peer-row change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`show bgp \| summary` answers the BGP summary" | agrees | No BGP summary change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No BGP summary change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No history change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behavior change; the moved kinds register from `init()` as before |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | The RIB keeps holding the boot; only its commands change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No mandatory-entry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | No boot-failure change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling" | agrees | No failure-handling change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour retry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration or decoration change; `sysrib` keeps naming no protocol, and its rows show labels it already holds under `attributes` only where the path carries them |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `show rib`, `show rib rpf` and `show rib nexthop` are read commands that `read-only` covers |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | No engine operation is added; if `show rib rpf` needs an LPM over the forked view it reads `sysrib`'s own projection, not a new operation |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "a plugin that only an optional dependency edge loads" | agrees | No boot dependency change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No bus grant change |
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
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | No apply order change |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No encoding change |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | No rebuild change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | No config display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `receive > from` list limits who may address a participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator wrote" | agrees | No bus display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail selection change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | No role graph change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | `sysrib`'s command and pipe declarations stay pure values returned in query mode |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together" | agrees | No wire emission change |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/bgp` | "For Codex CLI, use the in-process adapter and verified reads" | agrees | No hook change; the `le` packages change only the `show rib` spellings their checkers send |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "we should use/store the hash of the yang we pre-compiled" | agrees | `sysrib`'s command YANG changes through normal regeneration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key binding change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "The settings a client gives feature X" | agrees | No config node moves |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD leaf change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD grammar change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "The adoption offer is by identity (account and origin)" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "Adopting requires the `config set` permission" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "The config editor's session verbs are verb first" | agrees | No session verb change; `show rib`, `show rib rpf`, `show rib nexthop` are verb first |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address-matching config leaf is added; `\| limit` values are command input, not config |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No policy commit validation change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | No blocking-rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody, as the literal" | agrees | No blocking-rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "An address group names each source of its members by the form of its entries" | agrees | No address-group leaf change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "A list may name a defined empty group alongside other members" | agrees | No address-group reference change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No policy group name change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | No firewall family check change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service ACL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "Equal-length matches on both service lists deny access" | agrees | No service ACL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | No management access change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No pruning change; the policy change is doctor text only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No address-group schema change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No address-group URL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No modifier change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No inversion change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No inversion change |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/policy` | "Replace `firewall domain-group` with an address group" | agrees | No address-group change |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/policy` | "Move the bounded change log for sourced address groups" | agrees | No address-group history change |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab/bgp` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No suite selection change; the checkers send `show rib` spellings and decode the envelopes |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab/bgp` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No comparison change |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab/bgp` | "Repair the scoped VPN helper startup race in spec #4" | agrees | No helper change |
| `docs/architecture/route-selection.md` | Design decisions | `internal/le/interoplab/bgp` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | No load or resolution change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/le/interoplab/bgp` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting change |
| `docs/architecture/resolve.md` | Design decisions | `internal/test/fixture` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass auth change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "Login form + session cookie (matching the web UI)" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No looking-glass auth change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | The looking glass sends no spelling this child deletes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "A browser that presents no credential to the web UI" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth mode change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No transport change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No transport change |
| `docs/features/dns-resolver.md` | Design decisions | `internal/test/fixture` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/test/fixture` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/test/fixture` | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/test/fixture` | "A certificate that cannot be presented never stops ze from starting" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/test/fixture` | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | No listener change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/test/fixture` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | No fleet change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/test/fixture` | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | No fleet change |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/test/fixture` | "For a declared device that has never connected" | agrees | No fleet change |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `internal/test/fixture` | "When Ze does not believe the host has enough resources for VPP to remain stable" | agrees | No VPP change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "Static policy groups hold values without per-entry expiry" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "restrict each `dynamic` address group to at most one firewall table" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | No firewall change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No refresh change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB switch change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "ExaBGP wrapper endpoints request `base64`" | agrees | No event format change |
| `docs/architecture/meta/role.md` | Design decisions | `internal/test/fixture` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No egress change |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/test/fixture` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/test/fixture` | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/test/fixture` | "Keep the BGP graceful-restart marker beside the database" | agrees | No marker change |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/test/fixture` | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers" | agrees | No GR config change |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/test/fixture` | "Preserve LLGR_STALE on every further advertisement" | agrees | No advertisement change |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/test/fixture` | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard communities" | agrees | No advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/test/fixture` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | No dampening change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/test/fixture` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/test/fixture` | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/test/fixture` | "A peer's link scope is published by the watch fan-out" | agrees | No link-scope change |
| `docs/contributing/running-commands.md` | Design decisions | `internal/test/fixture` | "Every Go command le starts, a test run included, keeps its temp dirs in one directory" | agrees | No temp-dir change |
| `docs/contributing/running-commands.md` | Design decisions | `internal/test/fixture` | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry" | agrees | No cache change |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/test/fixture` | "A Ze release is named YY.WW.DR" | agrees | No release naming change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/test/fixture` | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/test/fixture` | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/test/fixture` | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process whose full readback matches" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/test/fixture` | "resolves on the VPP lifecycle's two recovery forms" | agrees | No PPPoE change |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/test/fixture` | "The automatic update is for Linux only" | agrees | No update change |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/test/fixture` | "A keyed `\| limit` key that declares a value check completes its value from that declaration" | agrees | Every shared key of `show rib` completes from its kind's registry: `route-protocol` from `redistevents`, `address-family` from the family registry, unchanged by the move; `routing-table` has no registry that lists names, so it offers nothing, which the row allows ("whose type no registry enumerates ... offers nothing there") |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "When a primary link fails, fib-kernel itself rewrites each protected kernel route" | agrees | No takeover change; the fib-kernel change is a test reading `show rib` |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "Fast-reroute metrics are split by layer" | agrees | No metric change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init` claims every discovered device by default" | agrees | No init change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init --confirm` takes only an explicit answer" | agrees | No init change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "or `MigrateInterface` RPC exists" | agrees | No interface command is added |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The token-position rule for operational commands stays unchanged" | agrees | `show rib rpf family <f> address <a>` keeps keyword before value; scoping stays on `\| limit` |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No config path change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout change; AC-15 changes only the dispatcher's refusal of a `\| limit` key typed with no value |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` | "The launcher runs the latest installed version" | agrees | No launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No systemd unit change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` | "Old versions are kept: installing a version removes no other" | agrees | No version removal change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` | "The version commands take the spelling the CLI grammar requires" | agrees | No version command change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` | "There is no install.sh" | agrees | No release artifact change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` | "Ze does not require root to run" | agrees | No privilege change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` | "A first-release version directory holds ze alone" | agrees | No version directory change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No systemd unit change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line on any command surface (CLI, SSH, web, REST, gRPC, MCP): `show rib`, `show rib 10.1.1.1`, `show rib best`, `show rib | hidden`, `show rib | ecmp`, `show rib | limit protocol static`, `show rib rpf family ipv4/unicast address 192.0.2.1`, `show rib nexthop`, entering the daemon dispatcher.

### Transformation Path
1. **Registration** (`sysrib` `init()`, and the same declarations at Stage 1 when forked). `sysrib` registers the moved value kinds; declares `show rib` open to protocol providers; declares its shared `| limit` keys with their kinds: `protocol` (`route-protocol`), `family` (`address-family`), `longest-match`, `covering` and `next-hop` (`ip-address-no-zone`), `exact` (`exact-prefix`), `longer` (`network-prefix`), `prefix` (`route-prefix-text`), `table` (`routing-table`, a kind `sysrib` registers whose check accepts a name `routingtable.Registry.Resolve` resolves in the daemon, where the dispatcher judges the value: `default` or a configured table name); its shared views `best`, `hidden`, `ecmp`, `status`, `summary`, `count`, `totals`, `histogram`; its children `show rib rpf` and `show rib nexthop` behind `RegisterChildBoundary("show rib")`; and `SelectByFirstAccepting(longest-match, exact, prefix with kind ip-prefix-fragment, protocol)`.
2. **Tail judgment** (child 1). One word after `show rib` is judged as child (`rpf`, `nexthop`), then shared view, then default selector; `candidates` is none of these and gets the ordinary leftover-word refusal.
3. **Partition and dispatch** (children 1 and 2). With no `| limit protocol <p>` naming a provider, the line reaches `sysrib`'s handler; with one, it is forwarded to the provider and never reaches `sysrib`.
4. **Answer.** `sysrib` passes the `| limit` stages to its Loc-RIB read as pre-processing (the route-view worker scan that serves candidates today, in either placement), builds one row per candidate path, joins the selected row's forwarding facts from its selected state (one row per equal-cost next hop, E-1), applies `| best`, `| hidden` or `| ecmp`, and returns the D-3 envelope; residual generic pipes run over `routes`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine -> `sysrib` plugin | Existing command dispatch to `routeViewCommandHandler`, in-process or forked | No |
| `sysrib` -> daemon Loc-RIB | Existing route-view candidate operations (forked) or the local reader (internal) | No |

### Changed-Wire Census

**Search evidence:** the census of `spec-show-rib-every-protocol` (searched 2026-12-11 and 2026-12-13 across `test docs internal cmd demos` for `"show rib`, `"show nexthop-table`, `"show ecmp-groups`, `show bgp rib rpf`; positive controls `internal/component/sysrib/register.go` `commandDecls` and `internal/component/policy/doctor.go` `hidesNextHopDiagnostic`): `show rib` in 110 files, 47 of them `show rib candidates`. Every writer and reader row is carried and converted here, whichever subsystem holds the reader (`ai/META-DECISIONS.md`, "Ze is pre-release"). A `git grep` on 2026-12-14 for `show rib candidates`, `show nexthop-table`, `show ecmp-groups` and `"show rib` over `*.go`, `*.py` and `*.sh` outside `internal/component/sysrib` found the Go readers listed in Current Behavior.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Command path `show rib` | writer | `internal/component/sysrib/register.go` `commandDecls`, `routeViewCommandHandler`; `internal/component/sysrib/sysrib.go` `showRIB`; `internal/component/sysrib/candidates.go` | Declares and serves `show rib` | Reshaped: every Loc-RIB candidate path flat in `routes`; selected-only moves to `\| best` |
| Command path `show rib` | reader | `internal/le/interoplab/bgp/check_import_policy_placement.go`, `check_import_policy_reload.go`, `check_virtual_link_diagnostics.go`; `internal/le/site/terminaldemo/validate_runtime.go`; `internal/le/test/netlab/live_diagnostics.go`; `internal/le/test/deployment/vpp_srv6_connected_integration_linux_test.go`; `internal/plugins/fib/kernel/fibwithhold_integration_linux_test.go`; `internal/test/fixture` (the files in Current Behavior); `test/` functional tests, demos and docs reading `show rib` | 63 non-candidates files | Converted in this work: to `show rib \| best` where selected-only rows are expected (an absence check of a hidden prefix included), reading the `routes` envelope; netlab's capture stays `show rib` |
| Command path `show rib candidates` | writer | `internal/component/sysrib/register.go` `commandDecls`; `internal/component/sysrib/candidates.go` `candidatesPipeDecls`, `candidatesPrefix` | Declares and serves `show rib candidates` | Deleted; `candidates` is an ordinary word after `show rib` |
| Command path `show rib candidates` | reader | `internal/component/policy/doctor.go` `hidesNextHopDiagnostic`, `register_doctor_codes.go`; `internal/le/interoplab/bgp/check_import_policy.go` `waitRIBCandidates`, `check_ospf_redistribute_default_diagnostics.go`, `check_rib_candidates_predicate.go`; `internal/test/fixture` (the files in Current Behavior); `internal/component/command/registrywalk/census_kinds_test.go`; comments in `internal/core/rib/locrib`, `internal/core/rib/policy`; `test/` functional tests and docs | 47 files | Converted in this work to `show rib` / `show rib <prefix>` / `show rib \| limit exact <prefix>`, reading flat rows in `routes` instead of `paths[]`; the doctor fix names `show rib <prefix>` |
| Command paths `show nexthop-table`, `show ecmp-groups` | writer | `internal/component/sysrib/register.go` `commandDecls`, `routeViewCommandHandler`; `internal/component/sysrib/sysrib.go` `showNHTable`, `showECMPGroups` | Declares and serves both root commands | Deleted; the ordinary unknown-command refusal answers them; replaced by `show rib nexthop` and `show rib \| ecmp` |
| Command paths `show nexthop-table`, `show ecmp-groups` | reader | `internal/le/interoplab/bgp/check_fib_depth.go` `waitZeECMPGroup`, `waitZeNextHopResolved`, `requireZeECMPGroup`, `requireZeNextHopResolved`, `register_fib_depth.go`; `internal/test/fixture`; `internal/component/plugin/server/command_registry_test.go`; `test/` functional tests and docs | References to both, decoding bare arrays | Converted in this work to `show rib nexthop` and `show rib \| ecmp`, decoding the named envelopes |
| Command path `show rib rpf` | writer | `internal/component/sysrib` (new handler beside `routeViewCommandHandler`) | Added | Added with today's `show bgp rib rpf` grammar and fields |
| Command path `show rib rpf` | reader | Operators on every command surface; the tests and docs of `show bgp rib rpf`, converted by children 4 and 5 when they delete it | New spelling of an existing query | `show bgp rib rpf` keeps answering until children 4 and 5 delete it (I-5); its users then move to `show rib rpf` |
| Value kinds `route-protocol`, `address-family`, `exact-prefix`, `route-prefix-text`, `ip-prefix-fragment` | writer | `internal/component/bgp/plugin/register_limit_value_kinds.go`, `register_rib_value_kinds.go` (deleted entries); `internal/component/sysrib` (new registrations) | `command.RegisterValueKind` calls | Moved in one change (I-4) |
| Value kinds `route-protocol`, `address-family`, `exact-prefix`, `route-prefix-text`, `ip-prefix-fragment` | reader | `internal/component/bgp/plugins/cmd/rib/rib.go` `KeyKinds` and its selector choice; every other command naming these kinds by name | Kind names as strings | Unchanged: they name the kind, not its registrant |

### Integration Points
- `command.SelectByFirstAccepting` on `show rib`: `(longest-match, exact, prefix, protocol)`.
- Child 1's provider registry: `show rib` declared open to providers, with `sysrib`'s keys and views as the base set.
- `RegisterChildBoundary("show rib")` for `rpf` and `nexthop`.
- The value-kind registry: the five moved kinds registered once, by `sysrib`.
- `command.RegisterDeclaredShapes` and Stage 1 `Commands` / `Pipes`: the new columns and declarations, from the one `commandDecls` and one pipe-declaration function both readers share.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Lines reach `sysrib` through tail judgment, partition and `Dispatcher` (children 1 and 2); `sysrib` reads the Loc-RIB through its route-view placement |
| No unintended coupling (components stay isolated) | Yes | `sysrib` imports no protocol plugin and names no protocol (I-1); the moved checks import only core packages (`family`, `redistevents`, `netip`) |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `SelectByFirstAccepting`, `RegisterChildBoundary`, `redistevents`, the candidate scan, `showNHTable`, `ecmpRIBGroup` and the existing LPM views |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Control-plane command answers only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | `sysrib` registers its keys, views, kinds and selector from its own `init()` and Stage 1 declarations |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes, to prove at review | The `protocol` choice and kind read `redistevents`; the `family` kind reads the family registry; `routeViewCommandHandler` knows only `show rib`, `show rib rpf`, `show rib nexthop`, with zero protocol names |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `show rib rpf` needs no BGP state | `rpfLookup` reads only `loc.LPM(fam, addr)` on the system Loc-RIB; `selectedProjection.LPM` exists for the forked placement (`docs/architecture/rib/unified-locrib.md`) | `show rib rpf` would need `ze_bgp` | `TestShowRibWithoutBGPBuild` (AC-6) | unvalidated |
| A-2 | No registered `redistevents` name is `rpf`, `nexthop`, a shared view word, or an IP form | Original A-1 (production `RegisterProtocol` names) | A protocol name would be shadowed | Child 1's registration collision test; `TestShowRibDefaultSelectorRegistered` | unvalidated |
| A-3 | The family registry holds `ipv4/unicast` and `ipv6/unicast` in a build without `ze_bgp`, so `show rib \| limit family` answers there | `address-family` reads `family.LookupFamily` in `internal/core/family`, which is core | `show rib \| limit family` would refuse every family without BGP | `TestShowRibWithoutBGPBuild` (AC-6) | unvalidated |
| A-4 | Child 1 has converted `ribWordBelongs` into BGP's registered leftover-word redirect for `show bgp rib` and its leftover-word refusal reads registered redirects only (C-3), so the order reaches `show bgp rib` from `internal/component/bgp/plugin` whoever registers the kinds, and the moved `ip-prefix-fragment` kind needs no `Belongs` | Umbrella AC distribution: AC-5's judgment and refusal are child 1's; I-1 forbids `sysrib` calling BGP checks; the modular-engine rule of `ai/META-DECISIONS.md` | `show bgp rib member-a` would lose the `\| limit peer` fix and `show bgp rib 65000` the `\| limit asn` fix | AC-13, `TestShowBGPRibLeftoverRedirectAfterKindMove`; child 1's tests | unvalidated |
| A-5 | The `git grep` of 2026-12-14 found every Go user of the deleted spellings and of the bare `show rib` answer; `.ci`, docs and demos are found by the same grep over `test`, `docs`, `demos` at implementation | `ai/META-DECISIONS.md` "Ze is pre-release"; umbrella I-3 | A sender or reader of a deleted spelling or the old shape stays red | AC-10, the converted suites, `./le cli dispatch check` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An IP fragment and a protocol name are confused by the selector | `TestShowRibDefaultSelectorRegistered` (`fe80`, `dead`, `bgp`, `10.0.`) | `checkIPPrefixFragment` unchanged (no colon means IPv4 only); protocol names tried only after the three IP kinds refuse |
| R-2 | A kind registered twice (BGP registration left behind) or missing without `ze_bgp` | `command.RegisterValueKind` panics at start; `TestShowRibWithoutBGPBuild` red | I-4: register in `sysrib` and delete the BGP registration in one change; `TestValueKindsRegisteredOnce` |
| R-3 | A core field written as zero or empty where the Loc-RIB path holds no value (`age`, `interface`, `next-hop` of a connected path) | JSON assertion shows `0` or `""` where the path had none | The null rule: such a field is JSON `null` (`ai/rules/principles.md`: a silent zero reads as data) |
| R-4 | The forked answer differs from the internal one | `show-rib-sysrib-forked` red | Both placements read through the route-view worker that serves candidates today |
| R-5 | A user of a deleted spelling or of the bare array is missed by the conversion | `./le cli dispatch check` red, or an interop or fixture check red | AC-10: every user is converted in this work and the grep repeated before the commit |
| R-6 | An absence check of a hidden prefix that read bare `show rib` passes vacuously or fails, because bare `show rib` now lists hidden paths | `check_import_policy_placement` red | Such checks read `show rib \| best` (census) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Loc-RIB inspection (`show rib`, its views, `show rib rpf`, `show rib nexthop`), every command whose `\| limit` key names a moved kind (`show bgp`, `show bgp rib`), the policy doctor hint, the interop checkers and fixtures that read Loc-RIB answers, tests reading Loc-RIB JSON. No arbitration or forwarding change |
| How is it reverted? | Standard revert of the implementation commit; no persisted state changes |
| Who else touches this path? | Children 1 and 2 (registry, judgment, dispatch), children 4 to 9 (providers on `show rib`, citing the envelope rules) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| bare `show rib`, `show rib 10.0.0.1` | -> | `sysrib` flat candidate rows in the `routes` envelope, `\| limit longest-match` | `test/plugin/show-rib-every-path.ci` |
| `show rib \| best`, `show rib \| hidden`, `show rib \| ecmp` | -> | `sysrib` shared views | `test/plugin/show-rib-shared-views.ci` |
| `show rib rpf`, `show rib nexthop` | -> | `sysrib` children behind `RegisterChildBoundary("show rib")` | `test/plugin/show-rib-children.ci` |
| `show rib candidates`, `show nexthop-table`, `show ecmp-groups` | -> | ordinary refusals | `test/ui/show-rib-sysrib-deleted-spellings.ci` |
| forked `sysrib` | -> | the same answers | `test/plugin/show-rib-sysrib-forked.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Bare `show rib` with BGP, OSPF, static and connected paths for one prefix, one of them hidden by `rib import` | Returns `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` with one flat row per Loc-RIB candidate path, and one per equal-cost next hop where the selected path has several (E-1), carrying the D-3 core fields (`prefix`, `family` canonical such as `ipv4/unicast`, `protocol`, `selected`, `next-hop`, `interface`, `distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason`, `ecmp-paths`), every key present on every row, and a core field the path holds no value for written as JSON `null`, never `0` or `""` (envelope rules, Design presentation); fields only some protocols hold (`instance`, `tag`, `level`, and the others Choice C-1 places) under `attributes`. `\| where protocol == ospf` and `\| sort distance` work directly on the rows. The counters are the row count, the distinct prefix count and the selected row count (E-5). When a path of another protocol sits at the winner's distance and metric, it appears once, as its own candidate row, with `selected` true and `ecmp-paths` the group count, and so does the winner's row; no path or next hop appears twice | Only BGP's winning CIDR path appears (Loc-RIB holds no other); the rest is `show rib bgp`'s |
| AC-2 | `show rib \| best`, `show rib best`, `show rib \| hidden`, `show rib \| ecmp` | `\| best` and the one word `best` return only `selected == true` rows in the same envelope, carrying every fact today's bare `show rib` carries; `\| hidden` returns only `hidden == true` rows with `hidden-reason`; `\| ecmp` returns the selected rows whose `ecmp-paths` is not `null`, one row per member of the selected forwarding group (the winner, its same-protocol equal-cost next hops, and each member from another protocol as its own candidate row), each carrying the group's member count (an integer of at least 2) in `ecmp-paths` and its member's metadata under `attributes` (E-1), so together they carry every fact today's `show ecmp-groups` carries, cross-protocol members included, with no member listed twice | None |
| AC-3 | `show rib 10.1.1.1`, `show rib 10.0.0.0/24`, `show rib 10.0.`, `show rib 2001:db8:`, `show rib <registered protocol>`, `show rib fe80`, `show rib dead` | The registered selector rewrites in order: address -> `\| limit longest-match`, CIDR -> `\| limit exact`, fragment -> `\| limit prefix`, registered protocol name -> `\| limit protocol`; `fe80` and `dead` are accepted by no choice (no colon, not a registered protocol) and get child 1's leftover-word refusal. `show rib \| limit protocol <p>` for a registered protocol with no provider answers the Loc-RIB rows whose `protocol` is `<p>` | None |
| AC-4 | `show rib \| limit covering 10.1.1.1`, `show rib \| limit longer 10.0.0.0/8`, `show rib \| limit next-hop 192.0.2.1`, `show rib \| limit table default`, `show rib \| limit table nosuch`, `show rib \| limit exact 10.0.0.1/24` | `covering` returns the rows of every prefix containing the address; `longer` of every prefix contained in `10.0.0.0/8`; `next-hop` and `table` narrow to rows with that value (every Loc-RIB row carries `table` `default`, the Loc-RIB holding main-table routes only); `table nosuch`, a name no routing table has, is refused by the `routing-table` kind with a problem, a why and a fix, never answered with no rows; `exact 10.0.0.1/24` is refused by `exact-prefix` (host bits set) with its reason naming `10.0.0.0/24` | None |
| AC-5 | `show rib \| limit family ipv4/unicast`, `show rib \| limit family ipv4` | The canonical family narrows the rows; the shorthand is refused by the `address-family` kind with a problem, a why and a fix naming `ipv4/unicast` (umbrella D-4) | None |
| AC-6 | Build without `ze_bgp`: `show rib`, `show rib \| best`, `show rib 10.0.`, `show rib \| limit family ipv4/unicast`, `show rib \| limit protocol <registered>`, `show rib rpf family ipv4/unicast address 192.0.2.1`, `show rib nexthop`, `show rib bgp` | All but the last answer; `show rib bgp` is refused (the `route-protocol` kind accepts no `bgp`), its refusal listing the protocols registered in this build | None |
| AC-7 | `show rib rpf family ipv4/unicast address 192.0.2.1`, `show rib rpf family l2vpn/evpn address 192.0.2.1`, `show rib nexthop`, `show rib nexthop \| limit protocol bgp` | `show rib rpf` answers from `sysrib` the fields `show bgp rib rpf` answers today (`source`, `family`, `found`, `matched-prefix`, `next-hop`, `distance`, `metric`) for the same Loc-RIB; a non-CIDR family is refused with a problem, a why and a fix; `show rib nexthop` answers today's `show nexthop-table` rows; `\| limit protocol` on `show rib nexthop` is refused, because the child boundary keeps `show rib`'s keys off it | None |
| AC-8 | `show rib candidates`, `show rib candidates 10.0.0.0/24`, `show nexthop-table`, `show ecmp-groups` | The first two get the ordinary leftover-word refusal after `show rib`; the last two the ordinary unknown-command refusal. No refusal, help line, YANG description or doc names a replacement for them or recognises them (Ruling 2, D-5); `routeViewCommandHandler`'s own refusal names only `show rib`, `show rib rpf`, `show rib nexthop` | None |
| AC-9 | `sysrib` runs forked (`ze plugin rib` subprocess) | `show rib`, `show rib \| best`, `show rib \| hidden`, `show rib \| ecmp`, `show rib \| limit protocol <p>` (no provider), `show rib rpf ...`, `show rib nexthop` return the same JSON as internal | None |
| AC-10 | Every user the repository carries of `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, or of bare `show rib`'s answer: the Go users of Current Behavior and the census (policy doctor, interop checkers, fixtures, terminal demo, netlab, integration tests, registry tests, comments), and every `.ci` test, demo and doc page | Converted in this work to `show rib`, `show rib <prefix>`, `show rib nexthop`, `show rib \| ecmp`, `show rib \| best` and the envelope; the policy doctor's fix names `show rib <prefix>`; a `git grep` for the three deleted spellings finds no sender, and every message and help text names living spellings only | A literal inside `TestShowRibDeletedSpellingsUnknown` and `show-rib-sysrib-deleted-spellings` proving the ordinary refusal (D-5) |
| AC-11 | A build with `ze_bgp` and one without | `route-protocol`, `address-family`, `exact-prefix`, `route-prefix-text` and `ip-prefix-fragment` are each registered exactly once, by `sysrib`, with their checks unchanged; `internal/component/bgp/plugin` registers none of them; `show bgp \| limit family ipv4` is still refused and `show bgp rib \| limit exact 10.0.0.0/24` still answers (I-4) | None |
| AC-12 | A test provider registers on `show rib` through child 1's registry | Accepted, because `sysrib` declares `show rib` open to providers; the base set child 1 merges into is `sysrib`'s keys and views | None |
| AC-13 | After the five kinds move into `sysrib`: `show bgp rib member-a`, `show bgp rib 65000`, `show bgp rib 256.` | Each is refused by the leftover-word refusal; the fix of the first is `show bgp rib \| limit peer member-a`, of the second `show bgp rib \| limit asn 65000`, and the third names no key (a mistyped IP form), its fix showing the IP forms. The order comes from BGP's registered redirect, not from the kind (C-3) | None |
| AC-14 | The shared `show rib` query handed `\| limit exact`, `\| limit family` or `\| limit longest-match` with no value, `\| limit` with no key, `\| limit peer` with no value, and `\| limit peer 10.0.0.1` (widened scope, Task), an operation `show rib` does not declare (`\| detail`), `\| totals` together with `\| histogram` (two views that each replace the answer), and `\| limit family` naming a family the dispatcher accepted that the producer's own registry does not hold | Each is refused with a guard error, in the problem, why and fix form every message a user sees takes, whose fix types the key the operator typed with the example of that key's own value kind: `ze show rib \| limit exact 192.0.2.0/24`, `ze show rib \| limit family ipv4/unicast`, `ze show rib \| limit longest-match 192.0.2.1`; a missing key, and a key `show rib` does not declare, are fixed with the `protocol` key and the `route-protocol` kind's example; an undeclared operation is fixed with `ze show rib \| best`, and `\| totals` with `\| histogram` with the line ending in the view typed last (`ze show rib \| histogram`), the line the dispatcher's own refusal keeps. The dispatcher refuses each of these lines first (AC-15 and its partition; the partition hands a command only the operations it declares, and refuses a second view declared to replace the answer), so no line the dispatcher judged reaches these guards: each guard's why says the line reached `show rib` unjudged, a defect in Ze, and each guard, the refusal of a value its key cannot parse (an address, a prefix, a family not named `<afi>/<safi>`) included, accepts every value its key's value kind accepts, so none refuses a value the dispatcher accepted. `\| limit family <f>` naming a family the dispatcher accepted that the producer's registry does not hold (one a plugin declared at Stage 1, read by a forked system RIB) narrows to that family's rows and is never refused by the query. A forked system RIB is built from the daemon's commit and decodes every family Ze compiles; a family only an external plugin declared, which a forked system RIB cannot decode, is out of scope at the moment by Thomas's ruling of 2026-12-16 (the 2026-12-16 row of `docs/architecture/rib/unified-locrib.md`, `## Design decisions`) and is not part of this criterion. Every key `show rib` declares has the example its kind gives, accepted by that kind wherever the kind holds a value in the build, and `ribrows` holds no example of its own | None |
| AC-15 | A line read by the dispatcher with a declared `\| limit` key typed and no value after it: `show rib \| limit exact`, `show metrics \| limit name`, `show fleet alarm \| limit hidden`, the key typed after other stages (`... \| peers \| limit pair`), and a key that declares no value kind (widened scope, Task) | Refused before the handler runs with an operator error: the problem `missing <noun> in \| limit <key>`, the why what the key's kind takes (its form sentence, or the values it enumerates), and the fix the whole line, the stages typed before the key included, with the key followed by its kind's example: `show rib \| limit exact 192.0.2.0/24`, `show metrics \| limit name name1`, `show fleet alarm \| limit hidden true`. A key with no kind is refused with a why that says what it takes and the command's help as its fix. No refusal of a missing value carries the placeholder `<value>` | The partition's sentence, which carries `<value>`, on a route that partitions a chain without reading the line (the renderers handed a line the dispatcher already read): the dispatcher refuses the line before any such route runs |
| AC-16 | `show rib \| limit family ipv4`, `show bgp peer \| limit family ipv4`, `show bgp rib \| limit family ipv4`, a 40-byte family value; and the `docs/guide/route-policy.md` section on hidden paths (widened scope, Task) | Each family refusal names the value an `address family`: `unknown address family ipv4`, `invalid address family in \| limit family`, never `BGP family`, with the why listing the registered address families and the fix naming `ipv4/unicast`. The guide's hidden-path section teaches only living spellings (bare `show rib`, `\| best`, `\| hidden`, a prefix typed after `show rib`), describes the row fields `show_rib.go` writes (`hidden-reason`, `attributes.hidden-by`), and every source anchor in it names a symbol that is declared | None |
## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Checks why `10.1.1.1` uses OSPF instead of BGP | `show rib 10.1.1.1` -> `\| limit longest-match 10.1.1.1` -> `sysrib` returns every candidate of the longest-matching prefix with `selected` and `hidden` | `test/plugin/show-rib-every-path.ci` |
| 2 | Finds the paths hidden by an import chain and the ECMP routes | `show rib \| hidden`, `show rib \| ecmp` | `test/plugin/show-rib-shared-views.ci` |
| 3 | Checks the RPF route for a source and the resolved next hops | `show rib rpf family ipv4/unicast address 192.0.2.1`, `show rib nexthop` | `test/plugin/show-rib-children.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestShowRibUnifiedEnvelopeAndFlatRows` | AC-1, AC-2, AC-4: flat rows, counters, every core key present and `null` where the path holds no value, `\| best`, `\| hidden`, `\| ecmp`, `\| limit covering`, `longer`, `next-hop`, `table`, `exact` | |
| `TestShowRibDefaultSelectorRegistered` | AC-3: the four choices in order, `fe80`, `dead`, `10.0.`, `2001:db8:`, a test-registered protocol; a registered protocol with no provider answers its Loc-RIB rows | |
| `TestShowRibFamilyKeyCanonical` | AC-5 | |
| `TestShowRibWithoutBGPBuild` | AC-6, AC-7: the `sysrib` test binary links no BGP; `show rib bgp` refused listing the registered protocols | |
| `TestShowRibDeletedSpellingsUnknown` | AC-8 | |
| `TestValueKindsRegisteredOnce` | AC-11 | |
| `TestShowRibOpenToProviders` | AC-12 | |
| `TestShowBGPRibLeftoverRedirectAfterKindMove` | AC-13: in `internal/component/bgp/plugin`, the three refusals and their fixes with the kinds registered by `sysrib` | |
| `TestShowRIBRefusesWhatItCannotNarrow` | AC-14: through `routeViewClient.ShowRIB`, each missing-value row's fix names the typed key and its kind's example; a missing or undeclared key's fix names `protocol` | |
| `TestShowRIBKeyExamplesFromKinds` | AC-14: every declared key's example is its kind's (`command.KindExample`), accepted by the kind where the kind holds a value; an undeclared key has none | |
| `TestQueryFamilyNarrowsByTheJudgedName` | AC-14: in `internal/core/rib/ribrows`, a family absent from the process's registry narrows, unrefused | |
| `TestQueryRefusals` | AC-14: each guard's why names the dispatcher defect, the undeclared operation and `\| totals` with `\| histogram` included; the key given twice, the one real refusal, names none | |
| `TestCanonicalLineMissingLimitValueJudgedByKind` | AC-15: in `internal/component/command`, a key judged by form and a key that enumerates its values, each typed with no value, alone, after a view, after an accepted `\| limit`, and before a refused one, answer the kind's problem, why and whole-line fix; an untyped key answers what it takes and the command's help | |
| `TestShowRibFamilyKeyCanonical` (its refusal's problem), `TestShowBgpTailIsJudgedByTheDispatcher` (`a limit family value is judged by the address-family kind`), `TestShowBGPRIBLimitValuesAreTyped` | AC-16: in `internal/component/sysrib`, `internal/component/bgp/plugins/cmd/peer` and `internal/component/bgp/plugins/cmd/rib`, the `address-family` kind's refusals read `unknown address family ipv4` and `invalid address family in \| limit family` | |
| `TestAlarmShowHiddenFilter` (missing-value step) | AC-15: in `internal/component/managed`, `show fleet alarm \| limit hidden` dispatched is refused before the handler with `missing boolean value in \| limit hidden`, both boolean values, and the fix `show fleet alarm \| limit hidden true` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `ip-prefix-fragment` value length (moved check, unchanged) | 1-43 bytes | 43 | 0 (empty) | 44 |
| `route-prefix-text` value length (moved check, unchanged) | 1-255 bytes | 255 | 0 (empty) | 256 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-every-path` | `test/plugin/` | AC-1, AC-3, AC-4, story 1 | |
| `show-rib-shared-views` | `test/plugin/` | AC-2 (`best`, `hidden`, `ecmp`), story 2 | |
| `show-rib-children` | `test/plugin/` | AC-7, story 3 | |
| `show-rib-sysrib-deleted-spellings` | `test/ui/` | AC-8 | |
| `show-rib-sysrib-forked` | `test/plugin/` | AC-9; AC-14: a `\| limit family` step on the forked `sysrib` over a family Ze compiles (`ipv6/unicast`), narrowing the rows with no refusal; no step uses a family only an external plugin declares (out of scope at the moment, the 2026-12-16 row of `docs/architecture/rib/unified-locrib.md`, `## Design decisions`) | |
| Converted tests naming the deleted spellings or the old shape | existing locations | AC-10 | |
| `show-bgp-tail-words-and-limit-kinds-typed` | `test/ui/` | AC-16: `show bgp peer \| limit family ipv4` and `show bgp rib \| limit family ipv4` are refused with `unknown address family ipv4`, and a registered family answers with no such refusal | |
| `metrics-name-show` | `test/plugin/` | AC-15: `show metrics \| limit name` dispatched by a plugin through the daemon is refused with `missing name in \| limit name` and the fix `show metrics \| limit name name1`, asserted by the observer and on the daemon's own log line | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes; this child changes command answers only.

## Subsystems changed
- `internal/component/sysrib` - unified `routes` envelope and flat candidate rows on bare `show rib`, shared `| limit` keys and views, `SelectByFirstAccepting(longest-match, exact, prefix, protocol)`, `show rib` open to providers, the five value kinds moved in, `show rib rpf` and `show rib nexthop`, deletion of `show rib candidates`, `show nexthop-table`, `show ecmp-groups`
- `internal/component/bgp/plugin` - only to delete BGP's copies of the five moved kinds: the registrations of `route-protocol`, `address-family`, `exact-prefix`, `route-prefix-text` and `ip-prefix-fragment` and their check functions, which move into `sysrib` in the same change (I-4); to point the family test of BGP's leftover-word redirect (which child 1 converted from `ribWordBelongs`) at the moved `address-family` check through `command.LookupValueKind`, its order and its other checks unchanged (C-3); and to add AC-13's test. The redirect's conversion is child 1's, not this child's
- `internal/component/policy` - the `hidesNextHopDiagnostic` help and fix and the doctor code's description and example name `show rib <prefix>` instead of `show rib candidates` (AC-10)
- `internal/le/interoplab/bgp` - the fib-depth, import-policy, OSPF-default and candidates-predicate checkers send `show rib nexthop`, `show rib | ecmp`, `show rib <prefix>` and `show rib | best`, and decode the envelopes (AC-10)
- `internal/test/fixture` - the fixtures that send the deleted spellings or read bare `show rib` (AC-10)
- `internal/le/site/terminaldemo` - the runtime validation reads `show rib | best` (AC-10)
- `internal/le/test/deployment` - the SRv6 connected integration test decodes the envelope (AC-10)
- `internal/plugins/fib/kernel` - the fib-withhold integration test decodes the envelope (AC-10)
- `internal/component/command/registrywalk` - the census row of `show rib candidates`'s `prefix` key becomes the rows of `show rib`'s keys (AC-10, AC-11)
- `internal/component/plugin/server` - the command registry test's list loses `show ecmp-groups` and the other deleted paths (AC-10)
- `internal/core/rib/locrib` - the `Path.HiddenBy` comment and a test comment name `show rib` instead of `show rib candidates` (AC-10, `ai/rules/stale-comments.md`)
- `internal/core/rib/policy` - the `ChainRole.String` comment names `show rib` instead of `show rib candidates` (AC-10, `ai/rules/stale-comments.md`)
- `internal/component/command` - the line reader judges a declared `| limit` key typed with no value by its kind, on the route that already judged an empty value, and the partition records that operation for it (AC-15, widened scope)
- `internal/component/managed` - the alarm test's missing-value step asserts the kind's refusal (AC-15)
- `internal/core/rib/ribrows` - `Query.addLimit`'s refusal of a `| limit` stage with no value, no key or an undeclared key fixes the line with the key typed and its value kind's example, read through `RegisterKeyExamples`, the seam `sysrib` fills from `init()`; the package keeps no example of its own (AC-14, widened scope)
- `internal/component/bgp/plugins/cmd/peer` - the unit test of `show bgp peer`'s tail (`TestShowBgpTailIsJudgedByTheDispatcher`) pins the `address family` noun of the moved kind's refusal (AC-16)
- `internal/component/bgp/plugins/cmd/rib` - the unit test of `show bgp rib`'s typed `| limit` values (`TestShowBGPRIBLimitValuesAreTyped`) pins the `address family` noun of the moved kind's refusal (AC-16)

`internal/le/test/netlab` is read and needs no edit: its `rib.json` capture keeps `show rib`, which now captures every candidate.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `sysrib`'s command YANG (`ze-sysrib-cmd.yang`): delete `show rib candidates`, `show nexthop-table`, `show ecmp-groups`; add `show rib rpf`, `show rib nexthop` |
| YANG validation constraints | N-A | No config leaf changes |
| YANG custom validators | N-A | No config leaf changes |
| CLI commands/flags | Yes | `show rib`, `show rib rpf`, `show rib nexthop`; no `--flag` |
| CLI grammar (keyword before value) | Yes | `show rib rpf family <f> address <a>`, verified by `./le cli grammar` |
| Editor autocomplete | Yes | Shared keys complete from their kinds' registries (`route-protocol` from `redistevents`, `address-family` from the family registry), through child 1's completer |
| Functional test for new RPC/API | Yes | Functional Tests above |
| Pipe completeness | Yes | Every answer is the `routes` envelope through the pipe chain |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | No new runtime dependency |
| Doctor code per problem class | N-A | No new problem class: the refusals are operator command errors, and `doctor-policy-igp-import-hides-nexthop` keeps its code while its help, fix and example move to `show rib <prefix>` (AC-10) |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The RIB commands' feature page, found with `./le feature report` at implementation |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `website/data/command-equivalents.json`, `docs/guide/route-policy.md` (its `show rib candidates` section) |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`: RIB Commands; the 2026-12-12 one-IP-word row already states the `show rib` selector (Design documents, `agrees`) |
| 5 | Plugin added/changed? | No | `sysrib` stays one plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/cli.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | Child 2 |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | Children 4 to 9 |
| 12 | Internal architecture changed? | Yes | `docs/architecture/rib/unified-locrib.md` (the unknown-command refusal paragraph names the four old commands; `show rib candidates` in the hidden-path paragraph), `internal/component/sysrib/README.md` (its read list names the old commands) |
| 13 | Route metadata keys added/changed? | Yes | `docs/architecture/rib/unified-locrib.md` (flat rows, core fields, `attributes`) |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/guide/status.md`, `docs/features/plugins.md` (`sysrib` commands) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/release/features/spec-show-rib-3-sysrib.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every example of the three deleted spellings and of the bare-array `show rib`, converted by script (I-3) |

## Design presentation

### What changes

`sysrib` owns the unified `show rib`: bare `show rib` lists every Loc-RIB candidate path flat, the old selected-only answer becomes `| best`, and the three Loc-RIB spellings outside it are deleted.

- **Envelope (D-3):** `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}`, one row per path and per equal-cost next hop (E-1), core fields top level, protocol-only fields under `attributes`, under the envelope rules below.
- **Default selector (D-1):** address, CIDR, fragment, registered protocol name, in that order.
- **Shared keys and views:** `protocol`, `family` (canonical, D-4), `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`; `| best`, `| hidden`, `| ecmp`, `| status`, `| summary`, `| count`, `| totals`, `| histogram`. A provider adds its own on top (child 1).
- **Children:** `show rib rpf` (moved from `bgp-rib`, no BGP dependency) and `show rib nexthop`.
- **Value kinds:** five moved from BGP into `sysrib` in one step (I-4).
- **Deleted:** `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, with the ordinary refusal (D-5).
- **Users converted here:** every sender of the deleted spellings and every reader of the bare `show rib` answer, in whatever subsystem it lives (interop checkers, fixtures, the policy doctor, the terminal demo, integration tests, comments).

### Envelope rules (binding on every `show rib` producer; children 4 to 9 cite this section)

| Rule | Statement |
|------|-----------|
| E-1 The row rule (the single binding rule for every row of every `show rib` answer) | **Rows.** Every `show rib` answer, bare `show rib` and every provider's alike, emits one flat row per path and, where a path has equal-cost next hops, one row per equal-cost next hop. A connected route emits one row per covering interface and address, so `interface` is a scalar string or JSON `null`, never a list. **Keys.** Each row carries all fourteen D-3 core keys. A core field the producer has no value for is JSON `null`, never `0`, `""`, `false` or an omitted key: OSPF keeps no per-route age, so its `age` is `null`; a connected path has no gateway, so its `next-hop` is `null`. `selected`, `hidden` and `family` always have a value; `hidden-reason` is `null` on a row that is not hidden. One exception: a view whose rows precede the protocol's own selection writes `selected`, `hidden` and `hidden-reason` as JSON `null`, because no selection has judged those rows yet. Today the one such view is BGP's pre-policy view (`show rib bgp \| pre-policy`), and each such view states the exception in its own spec. **`ecmp-paths`.** On every row of an equal-cost group, core `ecmp-paths` is the group's member count, an integer of at least 2; on a single-path row it is JSON `null`, never `0`, `1` or a list. Per-member metadata (weights, BFD state, labels, SRv6 SID, backup or active role, multipath peer) goes under `attributes`, never in a core key. `show rib \| ecmp` returns the selected rows whose `ecmp-paths` is not `null`. **The selected forwarding group on bare `show rib`.** `sysRIB.ecmpRIBGroup` (through `ecmpGroup`) adds to the winner's group the paths of other protocols at the winner's distance and metric, and each such path is also a Loc-RIB candidate. Such a member is shown by its own candidate row, which is its member row (one row per next hop where that path has several); the winner's same-protocol equal-cost next hops get one row each. No path or next hop appears twice. Every row of the selected forwarding group (the winner and each equal-cost member, same protocol or not) carries `selected` true and the group's member count in `ecmp-paths`. **`distance`.** On bare `show rib`, core `distance` is the distance Loc-RIB resolved for the path (`Path.AdminDistance`, the static route's own `distance` or an import chain's override included); on a `static` provider row it is the route's explicit distance override when one is set, else `null`; on `bgp`, `ospf`, `isis` and `connected` provider rows it is JSON `null` |
| E-2 `selected` | On bare `show rib` (Loc-RIB rows), `selected` is the cross-protocol arbitration's answer: true on every row of the prefix's selected forwarding group, the path Loc-RIB selected and each equal-cost member `sysRIB.ecmpRIBGroup` joins to it, of the same protocol or another (E-1), and false on every other candidate. On a protocol provider's row (`show rib <p>`), `selected` is true when that protocol chose the path as its own best (BGP's best path, the OSPF or IS-IS SPF result, the active static route); cross-protocol arbitration is reported only by bare `show rib`. A view whose rows precede the protocol's own selection (BGP's pre-policy view today) writes `selected` as JSON `null` (E-1's exception) |
| E-3 `table` | `table` is the routing table's name as the configuration spells it in the routing-table registry (`internal/core/routingtable`): `default` for the kernel main table (`routingtable.MainTableName`), the configured name for a named table. A producer that holds a kernel table ID writes its name, and the number itself under `attributes` as `table-id` only where the producer holds one; a producer whose route sits in no table writes `null` (E-1). `\| limit table` takes the `routing-table` kind: a name the registry resolves, judged in the daemon; a number or an unknown name is refused with a problem, a why and a fix. Tab offers nothing in its value position until the registry can list its names (the 2026-12-10 completion row: a kind no registry enumerates offers nothing) |
| E-4 `family` | The canonical registered family name (`ipv4/unicast`), never a short form (D-4) |
| E-5 Counters | `routes-total` is the row count of the answer, `prefixes-total` its distinct `(family, prefix)` count, `routes-selected` its count of rows with `selected` true, each taken after every `\| limit` and view. Each path and each of its next hops is one row and is counted once: a forwarding-group member from another source is counted as its own candidate row, never again as a member of the winner's group (E-1). A view whose rows precede the protocol's own selection (E-1's exception; BGP's pre-policy view today) writes `routes-selected` as JSON `null`, because it counts a fact that view cannot know, and writes `routes-total` and `prefixes-total` as usual |

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| All Loc-RIB candidates across protocols | `show rib candidates` (nested `paths[]`) | `show rib` (flat rows in `routes`) |
| Selected Loc-RIB winners only | `show rib` (bare array) | `show rib \| best` (or `show rib best`) |
| Longest-match lookup across Loc-RIB | (none) | `show rib 10.1.1.1` |
| Loc-RIB RPF lookup / next-hops / ECMP | `show bgp rib rpf ...` / `show nexthop-table` / `show ecmp-groups` | `show rib rpf ...` / `show rib nexthop` / `show rib \| ecmp` |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `show rib candidates` beside a flat bare `show rib` | Two spellings of one answer (`ai/rules/no-layering.md`) |
| Answer the deleted spellings with a refusal naming the replacement | Ruling 2 |
| Move the kinds here and delete the BGP registrations in child 4 | A commit between them could register a kind twice (I-4) |
| Keep `show bgp rib rpf` as the RPF command | It reads the system Loc-RIB, not BGP's table, and would tie RPF to `ze_bgp` |
| Move every BGP kind into `sysrib` | `as-number`, `peer-selection`, `community`, the AS-path kinds and `ip-prefix` serve BGP keys only; moving them would put BGP vocabulary in an always-on package for no `show rib` key |

### Documents departed from

None. The 2026-12-12 row of `docs/architecture/api/commands.md` (one IP word after `show bgp rib`) now states `show rib`'s selector, its three IP forms and the 4th choice Thomas approved on 2026-12-13, so this design agrees with it (Design documents); child 4 rewords the row's `show bgp rib` examples when it deletes that command.

### Choices for Thomas

None open. The approval of 2026-12-13 fixed the envelope's core field names but not how three facts `sysrib` holds today land in them. The main session decided all three on 2026-12-15, because each follows from how the approved design fits the code; none went to Thomas:

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | `route-type` means two things today: on `show rib` the forwarding action (`blackhole`, `unreachable`, `prohibit`, from `RouteType`), on `show rib candidates` the OSPF path type (from `OSPFRouteType`, the `route-type` field `rib import` filters match, `policy.FieldRouteType`); and `show rib` carries `priority`, which no D-3 core field names | (a) recommended: core `route-type` keeps the policy vocabulary's meaning, the OSPF path type, so `\| where route-type == ...` and a `rib import` filter read the same field; the forwarding action goes under `attributes` as `forwarding-action`, and `priority` under `attributes`. (b) core `route-type` is the forwarding action, and the OSPF path type goes under `attributes` as `ospf-route-type` | (a), decided by the main session 2026-12-15. Core `route-type` is the OSPF path type, because the policy field operators already write in `rib import` filters is `route-type` and reads `OSPFRouteType` (`internal/component/policy/register.go`, `policy.FieldRouteType`; the `route-type` leaf-list of `ze-policy-conf.yang`), so one word keeps one meaning across config and CLI. It is `null` on a row whose protocol has no path type (E-1). The forwarding action goes under `attributes` as `forwarding-action`, and `priority` under `attributes` |
| C-2 | What `show rib`'s answer-replacing shared views answer on bare `show rib` (the approved list names them, not their content) | (a) recommended: `\| count` and the standard `\| status` and `\| summary` use their generic implementations over the rows (the 2026-11-30 and 2026-12-07 rows); `\| totals` answers the envelope counters per `protocol` and `family`; `\| histogram` answers the prefix count per prefix length per `family`. (b) `sysrib` declares only `best`, `hidden` and `ecmp` as its own views, and `totals` and `histogram` become BGP provider views (child 4) | (a), decided by the main session 2026-12-15. On bare `show rib`, `\| count`, `\| status` and `\| summary` use their generic implementations over the rows, so no second implementation exists where the generic one answers (the 2026-11-30 row); `\| totals` answers the envelope counters per `protocol` and `family`; `\| histogram` answers the prefix count per prefix length per `family`. The approved shared view list stays whole on `show rib` |
| C-3 | The moved `ip-prefix-fragment` kind's `Belongs` today is `ribWordBelongs`, which names `show bgp rib`'s keys and calls BGP's checks in a fixed order (AS number -> `asn`, registered family -> `family`, community -> `community`, a mistyped IP form -> no key, a peer selector -> `peer`); `sysrib` cannot call them (I-1). The commands.md 2026-12-12 row requires `show bgp rib member-a` fixed by `\| limit peer member-a` and `show bgp rib 65000` by `\| limit asn 65000` | (a) `sysrib` registers the kind without `Belongs` and child 1 derives the key by trying the declared keys' kinds in declared order. Refused: `KeyKinds` is a Go map with no order, `route-prefix-text` accepts any word, and the `name` kind accepts both `member-a` and `65000`, so no derivation reproduces the order. (b) keep a BGP-registered second kind for `show bgp rib`'s selector: two registrations of one meaning (I-4). (c) the order stays with its owner: BGP registers its ordered leftover-word redirect, and child 1's refusal reads registered redirects | (c), decided by the main session 2026-12-15, following the modular-engine rule of `ai/META-DECISIONS.md` (a feature reaches the engine by registration), and placed by the independent review of 2026-12-15. **Child 1 converts** `ribWordBelongs` into BGP's registered leftover-word redirect for `show bgp rib`, its order and checks unchanged, in the same change that makes its leftover-word refusal read registered redirects: child 1's tail judgment stops reading a kind's `Belongs`, and keeping the `Belongs` read beside the redirect read would be two paths to one refusal (`ai/rules/no-layering.md`); it derives no key itself. **This child** moves the `ip-prefix-fragment` kind into `sysrib` with no `Belongs` and registers its value check alone, so `show rib 10.0.` takes `10.0.`, `fe80` is refused, and `sysrib` calls no BGP check (I-1). The redirect stays BGP's and keeps its order; the one edit this child makes to it follows from the move of `address-family`: the redirect's family test reads the moved kind's check through `command.LookupValueKind`, since the check now lives in `sysrib` and a BGP copy of it would be a second declaration. AC-13's test still holds after the move, proving the redirect answers whoever registers the kinds. **Child 4 owes** registering the same redirect for its `bgp` provider on `show rib` when it deletes `show bgp rib`, so `show rib bgp member-a` is fixed by `show rib bgp \| limit peer member-a`. The main session carries both into those children's briefs |

## Implementation Steps

1. **Phase: value kinds and selector** -- register the five moved kinds in `sysrib` and delete their BGP registrations in the same change; register `SelectByFirstAccepting(longest-match, exact, prefix, protocol)` and the shared keys and views on `show rib`; declare `show rib` open to providers.
   - Tests: `TestValueKindsRegisteredOnce`, `TestShowRibDefaultSelectorRegistered`, `TestShowRibFamilyKeyCanonical`, `TestShowRibOpenToProviders`
2. **Phase: envelope and views** -- flatten bare `show rib` into the envelope from the candidate scan joined with the selected state, implement the shared `| limit` keys and the views `| best`, `| hidden`, `| ecmp`, `| totals` and `| histogram` (`| count`, `| status` and `| summary` answer through their generic implementations), delete `show rib candidates` and its pipe declaration.
   - Tests: `TestShowRibUnifiedEnvelopeAndFlatRows`, `show-rib-every-path`, `show-rib-shared-views`
3. **Phase: children and deletions** -- add `show rib rpf` and `show rib nexthop` behind `RegisterChildBoundary("show rib")`, delete `show nexthop-table` and `show ecmp-groups` with their YANG and handler arms, reword `routeViewCommandHandler`'s refusal.
   - Tests: `TestShowRibWithoutBGPBuild`, `TestShowRibDeletedSpellingsUnknown`, `show-rib-children`, `show-rib-sysrib-deleted-spellings`, `show-rib-sysrib-forked`
4. **Phase: convert users and docs** -- convert by script every test, demo and doc this child owns (AC-10), and edit the pages of the Documentation Update Checklist.
   - Verify: `./le cli catalog check`, `./le cli grammar`, the converted suites

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-16 has an implementation at file:line |
| Feature completeness | Every user story has a working path |
| Correctness | Every `sysrib` row answer is the D-3 envelope with flat rows and canonical families; no field written zero for a value the path lacks |
| Naming | Core field names exactly as D-3; C-1 applied |
| Data flow | `sysrib` names no protocol (I-1); both placements read through the route-view worker |
| Operator errors and doctor codes | Every refusal names a living spelling or none (I-6) |
| Rule: no-layering | No fallback, alias or forwarder from a deleted spelling (I-5); the nested shape, the bare array and the BGP kind registrations are deleted, not kept beside the new ones |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Zero operator paths for `show rib candidates`, `show nexthop-table`, `show ecmp-groups` | `./le cli catalog check`, `TestShowRibDeletedSpellingsUnknown` |
| No bare route array from `sysrib` | `TestShowRibUnifiedEnvelopeAndFlatRows`, `.ci` JSON assertions |
| Each moved kind registered once | `TestValueKindsRegisteredOnce` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Every shared `\| limit` key validates its value through its declared kind before `sysrib` reads the Loc-RIB; the moved checks keep their byte bounds (43, 255, 32); `show rib rpf` validates its family and address |
| Resource exhaustion | Bare `show rib` reads Loc-RIB only, never a protocol table, through the bounded route-view request queue that serves candidates today |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood -> RESEARCH |
| A decision of the umbrella does not fit | DESIGN of the umbrella |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Making the full candidate list the bare answer and the selected-only answer `| best` lets one envelope serve every view, so `| where` and `| sort` work over Loc-RIB as over any provider.
- The kinds a key needs belong with the always-on owner of the first command that needs them in every build; the gated package keeps only the kinds no always-on command names.

## Owned journal rows

None.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Bare `show rib` lists every candidate; selected-only is `\| best` | Keep the selected-only bare answer and a `candidates` child | One subject, one envelope; the approved design (2026-12-13) |
| Five kinds move in one step with their BGP registrations deleted | Two-child move; move every BGP kind | I-4; only the kinds `show rib` keys need |
| `show rib rpf` in `sysrib`, from its own view of the Loc-RIB | Keep it in `bgp-rib` | It reads the system Loc-RIB; no `ze_bgp` dependency; works forked |
| A core field the producer holds no value for is JSON `null` (E-1) | Write zero or empty; omit the key | `ai/rules/principles.md`: a silent zero reads as data; a key present on every row keeps `\| select` and `\| sort` uniform (coordinator ruling, 2026-12-14) |
| Convert every user of what this child deletes or reshapes in this work | Leave the code senders red for a later child to convert | `ai/META-DECISIONS.md`, "Ze is pre-release" |

## Known Limitations
- Bare `show rib` shows only the best CIDR path BGP offered Loc-RIB; full BGP inspection is `show rib bgp` (children 4 and 5).
- Tab offers no value after `\| limit table`, because the routing-table registry cannot list its names (E-3).
- The leftover-word fixes depend on child 1's conversion of `ribWordBelongs` into BGP's registered redirect (C-3, A-4); `show rib bgp member-a` gets its `\| limit peer` fix only once child 4 registers BGP's redirect for its `bgp` provider.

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
- [ ] AC-1..AC-16 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/sysrib/`, `./le test unit pkg path ./internal/component/bgp/plugin/`, `./le test unit pkg path ./internal/component/bgp/plugins/cmd/rib/`, `./le test unit pkg path ./internal/component/bgp/plugins/cmd/peer/`, `./le test unit pkg path ./internal/component/command/`, `./le test unit pkg path ./internal/component/managed/`, `./le test unit pkg path ./internal/core/rib/ribrows/`, `./le test unit pkg path ./internal/component/policy/`, `./le test unit pkg path ./internal/le/interoplab/bgp/`, `./le test unit pkg path ./internal/test/fixture/`, `./le test unit pkg path ./internal/le/site/terminaldemo/`, `./le test unit pkg path ./internal/component/command/registrywalk/`, `./le test unit pkg path ./internal/component/plugin/server/`, `./le test unit pkg path ./internal/core/rib/locrib/`, the Linux integration tests of `internal/plugins/fib/kernel` and `internal/le/test/deployment` on their QEMU route, the interop scenarios whose checkers changed (fib depth, import policy, OSPF redistribute default), `./le cli dispatch check`, `./le test functional plugin`, `./le test functional ui`, the UI test `show-bgp-tail-words-and-limit-kinds-typed` (`./le test bgp ui show-bgp-tail-words-and-limit-kinds-typed`), `./le cli catalog check`, `./le cli grammar`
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
- [ ] **Commit:** the main session commits the set together with the removal of `plan/post-release/features/spec-show-rib-every-protocol.md`; this child's implementation commit carries code, tests, docs and the edited spec
