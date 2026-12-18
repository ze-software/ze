# Spec: show-rib-14-bgp-example-rename

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers` (the provider registry, `show rib <p>` sugar, the completer and registry walk over providers), `spec-show-rib-2-plugin-declaration` (provider dispatch), `spec-show-rib-3-sysrib` (`show rib`, its default selector, `show rib rpf`). Lands in one implementation commit with `spec-show-rib-4-bgp-commands` (the `bgp` provider and the deletion of `show bgp rib`, `show bgp rib rpf` and `\| sent`), `spec-show-rib-5-bgp-rib` (`bgp-rib`'s plugin command renamed to `request bgp rib query-routes`), `spec-show-rib-6-bmp`, `spec-show-rib-11-bgp-received`, `spec-show-rib-12-bgp-product-senders` and `spec-show-rib-13-bgp-tooling-senders` (A-1). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | 4 of 4 (closure ready) |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 14 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. The main session split this child off child 4 (`spec-show-rib-4-bgp-commands`) on 2026-12-15, because one spec could not carry the reading every directory naming `show bgp rib` owes. Child 4 deletes `show bgp rib` and `show bgp rib rpf`; child 5 renames `bgp-rib`'s plugin command `show bgp rib` to the hidden `request bgp rib query-routes`. This child converts, in the same implementation commit, every remaining mention of those spellings in the packages that name them only as an example or exercise them only from a test: comments, doc comments, a YANG comment, synthetic command names in unit tests, and the unit tests that resolve, complete, census or dispatch the real `show bgp rib`. So that the census can see the `bgp` provider's keys, it also widens the registry walk test to report each protocol provider's `| limit` keys with their kinds (D-5, the main session's decision of 2026-12-15). Child 4's Choice C-2 decided the route: (a), a scripted rename to a living path, because a comment naming a deleted command is stale (`ai/rules/stale-comments.md`); a rename is done by script, never by hand (`ai/META-DECISIONS.md`, "How agents work"). The script renames; where the renamed sentence or assertion would state something false of the command it now names, this child makes it true of the command that carries that behaviour after the set (D-3, D-4). Two rulings since the approval bind it. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed, as quoted in Depends): no comment, test or literal keeps or names a deleted spelling, except where a test proves its refusal (child 4 AC-5). Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no authorization-profile migration is owed, so the authorization tests' literals are renamed as examples, not migrated.

| Mention today | Where | After this child |
|---------------|-------|------------------|
| `show bgp rib rpf` as an example path | `cmd/ze/hub` `CommandMeta.Name` comment, `cmd/ze/internal/cmdutil` comment, `internal/component/plugin/server` synthetic registrations, `internal/plugins/completion` tests | `show rib rpf` |
| `show bgp rib ...` as an example operator line or synthetic command name | Comments and unit tests of the directories under Subsystems changed | `show rib bgp ...` |
| `show bgp rib 10.1.1.1` running as `\| limit longest-match` (the default selector) | `pkg/plugin/rpc` and `internal/component/command` comments | `show rib 10.1.1.1`: the selector is `show rib`'s (child 3) |
| `"show bgp rib"` passed to `ExecutePeerPipe` | `internal/component/bgp/plugins/gr` tests, which drive `bgp-rib` directly | `"request bgp rib query-routes"` (child 5) |
| Tests asserting the real `show bgp rib` node, completion, census rows and dispatch | `cli/client`, `completion`, `config/yang`, `config/yang/cli`, `command/registrywalk`, `plugin/server`, `cmd/ze/internal/cmdutil` | The same assertions on the living subject (AC-4 to AC-9) |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`.
  -> Constraint: a command is declared once and reaches every interface; a test that names a command names one the registry declares ("One schema, one command registry, every interface").
  -> Constraint: `pkg/` is the public API; this child changes only comments there, so no contract changes ("Ze is a platform").
- [ ] `docs/architecture/api/commands.md` - "Design decisions".
  -> Constraint: no backward compatibility; no help, documentation or message names a former spelling (2026-12-13).
  -> Constraint: `| limit` is pre-processing, typed before any answer-replacing view (2026-12-12).
- [ ] `docs/architecture/cli/command-completion.md` - "Design decisions".
  -> Constraint: Tab in the value position of a `| limit` key offers what its declared type enumerates, with no command name in the completer (2026-12-10).
- [ ] `plan/release/features/spec-show-rib-4-bgp-commands.md` - D-2, D-3, AC-5, AC-6, Choice C-2.
  -> Constraint: code senders send `show rib | limit protocol bgp ...`, texts show `show rib bgp ...`, every `| limit` before every view (child 4 D-3).
  -> Constraint: a leftover word after `show rib bgp` is refused with the fix BGP's redirect names; a view word after `show rib bgp` runs no view (child 4 AC-6).
- [ ] `plan/release/features/spec-show-rib-5-bgp-rib.md` - Task and C-1.
  -> Constraint: `bgp-rib` answers its table through the hidden plugin command `request bgp rib query-routes`, and declares no operator path.

**Key insights:**
- Most mentions are prose or synthetic names in tests that build their own registry or dispatcher, so a rename changes nothing they prove. A smaller set of tests reads the real registered tree, the real completion, the registry walk or the real `bgp-rib` plugin: renaming their literal alone leaves them looking up a node that no longer exists, so each is converted to assert the same property on the living subject.
- A uniform `show bgp rib` -> `show rib bgp` rename is wrong in three places: the default selector moves to `show rib`, not to the provider sugar (child 3); `bgp-rib`'s plugin command becomes `request bgp rib query-routes`, not an operator line (child 5); and `show bgp rib rpf` becomes `show rib rpf`, never `show rib bgp rpf`. The script therefore carries an ordered map and a per-occurrence override list (D-1, D-3).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `git grep -n 'show bgp rib'` over `cmd`, `internal`, `pkg` on 2026-12-15, outside the directories of children 4, 5, 6, 11, 12 and 13 - 23 directories, the census below; every hit read in its line.
- [ ] `internal/component/bgp/plugins/gr/real_rib_test.go` - `realGRRIB.routes` calls `r.engine.ExecutePeerPipe(r.ctx, "show bgp rib", nil, "*", ...)` with the operations `received` then `limit prefix <p>`, and reads `stale`, `stale-level` and `attributes.community` from the rows; `gr_eor_complete_test.go` `realRIBStatus` sends `show bgp rib` with `status` and reads `stale-routes`.
- [ ] `internal/test/pluginengine/pluginengine.go` - `Engine.ExecutePeerPipe` builds an `rpc.ExecuteCommandInput` with the command name and hands it to the real plugin's registered SDK callback (DirectBridge, or the `execute-command` RPC), so the `gr` tests name `bgp-rib`'s plugin command, not an operator path.
- [ ] `internal/component/config/yang/command_test.go` - builds the command tree from the loaded schema and asserts `show bgp rib` exists with wire method `ze-bgp:rib-routes` and the routes description, its child `rpf` with `ze-bgp:rib-rpf`, and no `best`, `status`, `protocol` children.
- [ ] `internal/component/cli/client/main_test.go` - asserts `show bgp rib` is in the command tree with child `rpf` and no retired `status`, `best`; asserts its node carries no positional family hint and that `show bgp rib | limit family ` completes the registered families.
- [ ] `internal/plugins/completion/words_test.go` - asserts `ze completion words show bgp rib rpf` keywords, `show bgp rib` keeping child `rpf`, no positional family, and `show bgp rib | limit family ` (and `l2vpn/`) completion.
- [ ] `internal/component/command/registrywalk/census_kinds_test.go` - `censusTable` carries one row per `| limit` key of `show bgp rib` (`peer`, `asn`, `family`, `prefix`, `exact`, `covering`, `longest-match`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `protocol`) with kind, accepted and refused values; `TestCensusKindsTableCoversEveryKey` refuses a registered key without a row.
- [ ] `internal/component/command/registrywalk/registry_walk_test.go` - `keyedLimit` carries `command`, `key`, `kind`, `channel` and `inheritedFrom`; `registryWalk.limitsAt(path)` answers the keys of the path's own `\| limit` set (`registryLimit`, through `command.PipeFiltersForCommand`) and of every plugin `Pipes` declaration naming the path; `allLimits` walks `paths()`, the walked commands and the plugin pipe paths. Nothing reads a protocol provider, so a provider's extra keys reach neither `TestCensusKindsTableCoversEveryKey` nor `TestCensusKindsJudgeAsTheirHandlers` (`censusKey(row.command, row.key)` looks them up in `registeredLimits`).
- [ ] `internal/component/plugin/server/rfc8907_command_test.go` - `TestBuiltinPathsResolveToTheirOwnHandler` (untagged) loads the real YANG (`yang.DefaultLoader`) and the builtins (`AllBuiltinRPCs`) and asserts each input resolves through `matchBuiltinTokens` to the builtin registered at its own path, `show bgp rib` included; `TestForwardToPluginBuiltinConflict` (untagged, synthetic) registers a builtin `show bgp rib rpf` and its comment says "The path is a real child of show bgp rib".
- [ ] `internal/component/config/yang/command_test.go` `TestBuildCommandTreeCommandNodes` - loads `ze-rib-cmd.yang` alone and asserts the `show bgp rib` node's wire method `ze-bgp:rib-routes` (the YANG node of the engine registration of `forwardRibRoutes`), its "Query routes" description, its `rpf` child `ze-bgp:rib-rpf`, and no `best`, `status`, `protocol` child; `TestRibCmdModule` asserts the `rpf` child's wire method. `show rib` is declared by sysrib's `ze-sysrib-cmd.yang`, which neither test loads.
- [ ] `internal/component/plugin/server/peer_rib_scope_test.go` - registers a handler at `show bgp rib` with the YANG arg definitions, and asserts `show bgp rib received count` is refused with fix `show bgp rib | received | count`, `show bgp rib received` runs as a view, `show bgp rib limit peer "edge 1"` is refused with its pipe fix, and declared operations reach the handler past the selector. `usage_model_test.go` asserts the usage of path `show bgp rib` and no mandatory selector leaf on `show bgp peer` or `show bgp rib`.
- [ ] `cmd/ze/internal/cmdutil/cmdutil_test.go` - `TestInteropHarnessCommandsResolve` resolves `show bgp rib`, `show bgp`, `show isis neighbor` from a shell argv; its comment and the comment at line 60 recount the interop scenarios that were red on `show bgp rib status`.
- [ ] `internal/component/command/column_order.go` - the comment of `commandMatchesPrefix` says the word boundary stops `show bgp rib` from matching `show bgp ribbon`.
- [ ] `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` - the NOTE comment says `show bgp` and `show bgp rib` live in `internal/component/bgp/plugins/cmd/{peer,rib}/schema`.
- [ ] RFC tags: `cmd/ze/hub/rfc8907_aaa_lifecycle_test.go` (tags at lines 256 and 350) and `internal/component/plugin/server/rfc8907_command_test.go` (tags at lines 1274 and 1338) carry `RFC requirement:` tags on functions holding no `show bgp rib` literal; the literals sit in untagged functions (`TestLiveLocalAuthorizerNilStoreAllows`, and the registration, forwarding and conflict tests).

**Behavior to preserve:**
- Every unit test of these directories proves after the change what it proved before, about the subject it now names.
- The RFC-tagged units keep their discrimination records fresh.
- No product behaviour changes in these directories: the only non-test edits are comments.

**Behavior to change:**
- Every comment, doc comment, YANG comment, test literal and synthetic name in these directories that names `show bgp rib` or `show bgp rib rpf` names a living spelling instead.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Scripted rename over the files that name a path | `ai/META-DECISIONS.md`, "How agents work" (a rename is done with code); child 4 Implementation Steps phase 3 (its scripted page rename) | Renames by `git grep` piped to a rewrite | Used: one script, the D-1 map plus the D-3 override list, run only over the files of the census in these directories |
| The `bgp` provider of `show rib` | Child 4 (`spec-show-rib-4-bgp-commands`), registry of child 1 | Does not exist before child 4 | Read: the converted live tests assert its keys (census), its completion and its refusals on `show rib bgp` |
| `show rib`'s default selector and `show rib rpf` | Child 3 (`spec-show-rib-3-sysrib`) | Does not exist before child 3 | Read: sentences about the selector of `show bgp rib` now name `show rib`; the `rpf` child assertions move to `show rib` |
| `bgp-rib`'s hidden plugin command | Child 5 (`spec-show-rib-5-bgp-rib`), `request bgp rib query-routes` | Today the plugin command is `show bgp rib` | Read: the `gr` tests that drive `bgp-rib` through `pluginengine.Engine.ExecutePeerPipe` send the new name; `TestBuildCommandTreeCommandNodes` asserts its hidden command node exists |
| The `bgp` provider's hidden engine-side RPC | Child 4 (`spec-show-rib-4-bgp-commands`) D-1 and AC-14, `request bgp rib provider-query`, handler `forwardRibRoutes` | Today `forwardRibRoutes` is registered at `show bgp rib`, whose YANG node in `ze-rib-cmd.yang` carries the wire method `ze-bgp:rib-routes` and the routes description | Read: the successor of that node; `TestBuildCommandTreeCommandNodes` asserts the hidden `request bgp rib provider-query` node carries the wire method and the description (AC-6) |
| Registry walk | `internal/component/command/registrywalk/registry_walk_test.go` `registryWalk.limitsAt`, `allLimits`, `keyedLimit`; child 1's provider registry (`command.RegisterProtocolProvider`) and its walk checks (`TestProtocolProvidersWellFormed`) | Reports the keys of each path's own `\| limit` set and of plugin `Pipes`; child 1 extends the walk to judge each provider's protocol, hidden command, redirect and families, not its keys | Extended (D-5, AC-11): the walk also reports each registered provider's extra `\| limit` keys with their kinds, keyed by (command, protocol), read from the same provider registry child 1's walk checks read; child 1 is not changed |
| Registry key census | `internal/component/command/registrywalk/census_kinds_test.go` `censusTable`, `censusKey`, `TestCensusKindsTableCoversEveryKey`, `TestCensusKindsJudgeAsTheirHandlers` | One row per registered `\| limit` key, keyed by `censusKey(command, key)`, judged against its handler | Extended: the rows of `show bgp rib`'s BGP-only keys become rows of the `bgp` provider's keys under the provider census key (D-5), with rows added for the keys child 4 declares (`origin`, `rpki`, `stale`) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | No command is added or declared here; every test that names a command after this child names one the registry declares, or a synthetic name in its own isolated registry |
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "A change under `pkg/` is a change to a published contract." | agrees | Under `pkg/plugin/rpc` only comments and test literals change: no type, field or wire byte |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | No import changes; the converted tests link what they link today |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "pipe wins: a command" | agrees | The converted examples name the subject and put scope in pipes (`show rib bgp \| limit peer edge1 \| received`) |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "the command before it." | agrees | No pipe operation change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "When BGP graceful restart" | agrees | No graceful-restart marker change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "output, a record holding" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "declared pipes away from" | agrees | Superseded for the peers by the 2026-12-14 rows; the converted tree tests assert `show bgp` holds `peer` and no `rib` (AC-4, AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "MTU, MAC address, and" | agrees | No interface command |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "stay: they change the" | agrees | No shell command change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "Each operational subject owns" | agrees | No answer shape change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "are standard pipe commands" | agrees | Every keyed narrowing in a converted example is `\| limit <key> <value>` |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "fits the terminal horizontally." | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "Identity-keyed maps no longer" | agrees | No answer shape change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "field names across all" | agrees | No peer-row field change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "Uniform route payload shape" | agrees | The `gr` tests keep reading path attributes under `attributes`; the row reshaping is child 5's |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "Every command that has" | agrees | Selector sentences move to `show rib`, whose one default selector child 3 declares (D-3); no handler reads a positional word |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "after a command names" | agrees | After `show rib bgp` a view word is the second word, so the converted `peer_rib_scope_test.go` asserts its refusal with the one pipe fix (child 4 AC-6), never a view taken from two words (AC-8) |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "word left over after" | agrees | The converted dispatch tests assert each leftover word refused with a problem, a why and a fix (AC-8) |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "Every command declares, for" | agrees | The census rows keep each key's own kind on the `bgp` provider and add the kinds of `origin`, `rpki`, `stale` (AC-7) |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "address family as its" | agrees | The completion tests assert the registered family names offered as values after `show rib bgp \| limit family ` (AC-4, AC-5) |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "Before the first release" | agrees | This child removes every former spelling from the comments and tests of its directories, and no test recognises one (AC-1) |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "command may not register" | agrees | No registration of a view or child |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "A configured object whose" | agrees | No warning change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "as on other routers," | agrees | The selector sentences keep the IP-first forms and move to `show rib` (child 3, D-3); BGP's leftover fixes on `show rib bgp` are child 4's |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "is pre-processing: it narrows" | agrees | Converted lines put every `\| limit` before every view, except the `pipe_partition_test.go` line whose refusal is the subject (D-2) |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "are their own subject," | agrees | The converted tree tests assert `show bgp` holds `peer` and no `rib`, and `TestInteropHarnessCommandsResolve` keeps `show bgp` (AC-4, AC-6, AC-8) |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "answers the peer rows" | agrees | No peer-row change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "answers the BGP summary" | agrees | No summary change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "form: the session state" | agrees | No state cell change |
| `docs/architecture/api/commands.md` | Design decisions | derived for this spec | "names the configured peer" | agrees | No history change |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived for this spec | "that declares a value" | agrees | The completion tests assert Tab after `show rib bgp \| limit family ` offers the registered families, filtered by the typed prefix (`l2vpn/`), with no command name in the completer (AC-5) |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for this spec | "Start interfaces first, then" | agrees | No start or apply-order change: this child edits comments and test literals only |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for this spec | "Start eligible routing protocols" | agrees | No start or apply-order change: this child edits comments and test literals only |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for this spec | "Start configured SSH without" | agrees | No start or apply-order change: this child edits comments and test literals only |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for this spec | "Stagger eligible routing protocol" | agrees | No start or apply-order change: this child edits comments and test literals only |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for this spec | "The three ordering decisions" | agrees | No start or apply-order change: this child edits comments and test literals only |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for this spec | "in the routing configuration" | agrees | No start or apply-order change: this child edits comments and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "we should use/store the" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "A fresh download generates" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "The interactive CLI and" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "The settings a client" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "Move them together with" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "BFD client grammar across" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "offers adoption when it" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "The adoption offer is" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "permission, the one typing" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "Only the sessions of" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "The config editor's session" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "deny source lists of" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "WireGuard, whose socket the" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "named list of addresses" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "Refuse the commit: a" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "alone in any address" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "or reject rule whose" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "row above that begins" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "Every named definition a" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "An address group names" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "name a defined empty" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "Alternate names for these" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "A nonempty group with" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "The longest matching prefix" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "Equal-length matches on both" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "A management access change" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "root against data-plane pruning" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "Investigate chained set lookups" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "An address group has" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "accepts HTTP and HTTPS" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "modifier for the complement" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "Refuse inversion on an" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for this spec | "The 2026-12-12 row above" | agrees | No YANG, config or editor change: one YANG comment and test literals only |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived for this spec | "With no daemon running," | agrees | No query-mode or declaration change |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "commit fails when it" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "A configuration that holds" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "The VPP firewall verifier," | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Every data-plane selector names" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "BGP egress next-hop rewriting" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Egress export chains configure" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "are BGP engine steps" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Within an export chain," | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Explicit next-hop addresses in" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "applies only to forwarded" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Every automatic filter-chain member" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Ze always starts. The" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "The rule of 2026-11-23" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "two rows of 2026-11-26" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Each plugin registers its" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "keeps only the management" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Keep existing plugin failure" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "The reactor's subscriber of" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "An incomplete BGP peer" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "An accepted configuration commit" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "are leaf-lists, so the" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Table-0 MPLS ingress pushes" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "Ze provides the built-in" | agrees | No product behaviour change: the `authz` tests rename literals only and leave the built-in profiles as they are |
| `docs/architecture/core-design.md` | Design decisions | derived for this spec | "A BGP prefix-list entry" | agrees | No product behaviour change: comments and test literals only |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for this spec | "a package lives under" | agrees | No install or launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for this spec | "The launcher runs the" | agrees | No install or launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for this spec | "The systemd unit that" | agrees | No install or launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for this spec | "Old versions are kept:" | agrees | No install or launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for this spec | "The version commands take" | agrees | No install or launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for this spec | "There is no install.sh." | agrees | No install or launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for this spec | "does not require root" | agrees | No install or launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for this spec | "first-release version directory holds" | agrees | No install or launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for this spec | "On vendor Linux kernels," | agrees | No install or launcher change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for this spec | "The proposed alarm defaults" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for this spec | "Thomas chose the following" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for this spec | "When a critical alarm" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for this spec | "For Force complete on" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for this spec | "Thomas chose “Add the" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for this spec | "build the fleet interface" | agrees | No fleet change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "modifies an existing config" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "Everything on the bus" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "written on a participant" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "limits who may address" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "and a receive allow-list" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "written on the participant" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "bus does not arbitrate" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "One display shows every" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "Keep allowing plaintext gNMI" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "Route distribution that is" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "origin NLRI that carries" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "The dissemination role graph" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived for this spec | "An API config session" | agrees | No bus, API session or route-distribution change |
| `docs/architecture/fleet-config.md` | Design decisions | derived for this spec | "A reload that changes" | agrees | No fleet change |
| `docs/architecture/fleet-config.md` | Design decisions | derived for this spec | "Thomas chose “Allow first" | agrees | No fleet change |
| `docs/architecture/web-interface.md` | Design decisions | derived for this spec | "No default: refuse to" | agrees | No looking-glass or web change |
| `docs/architecture/web-interface.md` | Design decisions | derived for this spec | "Login form + session" | agrees | No looking-glass or web change |
| `docs/architecture/web-interface.md` | Design decisions | derived for this spec | "under the same per-user" | agrees | No looking-glass or web change |
| `docs/architecture/web-interface.md` | Design decisions | derived for this spec | "Enforce each authenticated user's" | agrees | No looking-glass or web change |
| `docs/architecture/web-interface.md` | Design decisions | derived for this spec | "A browser that presents" | agrees | No looking-glass or web change |
| `docs/architecture/web-interface.md` | Design decisions | derived for this spec | "The shared-secret authentication mode," | agrees | No looking-glass or web change |
| `docs/architecture/web-interface.md` | Design decisions | derived for this spec | "The looking glass is" | agrees | No looking-glass or web change |
| `docs/architecture/web-interface.md` | Design decisions | derived for this spec | "RFC 8522 API follows" | agrees | No looking-glass or web change |
| `docs/architecture/config/syntax.md` | Design decisions | derived for this spec | "a screen display only." | agrees | No config printer or editor change |
| `docs/architecture/config/syntax.md` | Design decisions | derived for this spec | "list the printer groups" | agrees | No config printer or editor change |
| `docs/architecture/config/syntax.md` | Design decisions | derived for this spec | "A validation hint whose" | agrees | No config printer or editor change |
| `docs/architecture/config/syntax.md` | Design decisions | derived for this spec | "A deactivated list entry" | agrees | No config printer or editor change |
| `docs/architecture/config/syntax.md` | Design decisions | derived for this spec | "refuses a config name" | agrees | No config printer or editor change |
| `docs/architecture/storage-backends.md` | Design decisions | derived for this spec | "Configuration restore uses the" | agrees | No storage or restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived for this spec | "During a live configuration" | agrees | No storage or restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived for this spec | "Keep the BGP graceful-restart" | agrees | No storage or restore change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for this spec | "Every engine operation names" | agrees | No engine operation, event delivery or boot change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for this spec | "Engine-to-plugin event delivery never" | agrees | No engine operation, event delivery or boot change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for this spec | "that only an optional" | agrees | No engine operation, event delivery or boot change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for this spec | "Narrow exception to the" | agrees | No engine operation, event delivery or boot change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for this spec | "The looking glass may" | agrees | No listener or certificate change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for this spec | "web and looking glass" | agrees | No listener or certificate change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for this spec | "A certificate that cannot" | agrees | No listener or certificate change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for this spec | "answers on every listener" | agrees | No listener or certificate change |
| `docs/architecture/resolve.md` | Design decisions | derived for this spec | "Ze itself never reads" | agrees | No DNS change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived for this spec | "with an address group:" | agrees | No address-group change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived for this spec | "Move the bounded change" | agrees | No address-group change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived for this spec | "disk that already holds" | agrees | No installer change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived for this spec | "format of the persistent" | agrees | No installer change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived for this spec | "installs the A/B layout:" | agrees | No installer change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived for this spec | "An installer never reformats" | agrees | No installer change |
| `docs/architecture/le-tooling.md` | Design decisions | derived for this spec | "CLI, use the in-process" | agrees | No hook or tooling change |
| `docs/architecture/route-selection.md` | Design decisions | derived for this spec | "The BGP RIB resolves" | agrees | No RIB dependency change |
| `docs/architecture/update-building.md` | Design decisions | derived for this spec | "Gate draft-simpson 0x0800 FlowSpec" | agrees | No UPDATE building change |
| `docs/architecture/update-building.md` | Design decisions | derived for this spec | "A condition-flip rebuild of" | agrees | No UPDATE building change |
| `docs/architecture/meta/role.md` | Design decisions | derived for this spec | "Follow the RFC, BIRD" | agrees | No OTC change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived for this spec | "no order between different" | agrees | No RIB output change; the `gr` tests assert no wire order |
| `docs/guide/graceful-restart.md` | Design decisions | derived for this spec | "Graceful Restart and Long-Lived" | agrees | No graceful-restart behaviour change: the `gr` tests keep asserting stale marking and purge (AC-9) |
| `docs/guide/graceful-restart.md` | Design decisions | derived for this spec | "Preserve LLGR_STALE on every" | agrees | No graceful-restart behaviour change: the `gr` tests keep asserting stale marking and purge (AC-9) |
| `docs/guide/graceful-restart.md` | Design decisions | derived for this spec | "Toward an IBGP neighbour" | agrees | No graceful-restart behaviour change: the `gr` tests keep asserting stale marking and purge (AC-9) |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived for this spec | "The token-position rule for" | agrees | No grammar or config path change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived for this spec | "BGP Egress Peer Engineering" | agrees | No grammar or config path change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for this spec | "answers a route refresh" | agrees | No ExaBGP bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for this spec | "API 4 neighbor inspection." | agrees | No ExaBGP bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for this spec | "script is an ordinary" | agrees | No ExaBGP bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for this spec | "routes of a migrated" | agrees | No ExaBGP bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for this spec | "ExaBGP wrapper endpoints request" | agrees | No ExaBGP bridge change |
| `docs/architecture/testing/interop.md` | Design decisions | derived for this spec | "Each Docker interop suite" | agrees | No interop suite change |
| `docs/architecture/testing/interop.md` | Design decisions | derived for this spec | "End the historical 4.2" | agrees | No interop suite change |
| `docs/architecture/testing/interop.md` | Design decisions | derived for this spec | "Repair the scoped VPN" | agrees | No interop suite change |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived for this spec | "For a declared device" | agrees | No fleet change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived for this spec | "Record the exact count," | agrees | No refusal accounting change |
| `docs/features/interfaces.md` | Design decisions | derived for this spec | "claims every discovered device" | agrees | No interface command or init change |
| `docs/features/interfaces.md` | Design decisions | derived for this spec | "takes only an explicit" | agrees | No interface command or init change |
| `docs/features/interfaces.md` | Design decisions | derived for this spec | "MTU, MAC address, and" | agrees | No interface command or init change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived for this spec | "Static policy groups hold" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived for this spec | "All firewall tables referencing" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived for this spec | "Refresh the shared expiry" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived for this spec | "The 2026-12-13 cross-table row" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived for this spec | "group entries and remaining" | agrees | No firewall change |
| `docs/contributing/running-commands.md` | Design decisions | derived for this spec | "Go command le starts," | agrees | No temp dir or cache change |
| `docs/contributing/running-commands.md` | Design decisions | derived for this spec | "age floor below which" | agrees | No temp dir or cache change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The rename script, run once in the shared implementation commit over the census files of these directories.
- The converted unit tests, each through the entry point it exercises today (command tree build, completer, registry walk, dispatcher, `pluginengine`).
- The operator line on the daemon, which the functional tests of child 4 drive end to end (`test/plugin/show-rib-bgp-provider.ci`, `test/ui/show-rib-bgp-deleted-spellings.ci`).

### Transformation Path
1. **Census.** `git grep -n -w 'show bgp rib'` over the directories of Subsystems changed lists every occurrence.
2. **Override list.** Each occurrence D-3 sends to another target is listed with its file, line text and target.
3. **Script.** Applies the override list, then the D-1 map in order, to the census files only.
4. **Registry walk.** The walk reports each provider's extra `\| limit` keys with their kinds under the provider census key (D-5, AC-11).
5. **Live tests.** The AC-4 to AC-9 tests are converted to assert their property on the living subject (D-4).
6. **Review.** Every changed comment is read for truth against the subject it names (D-3).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| None in product code | Comments only | N-A |
| Test -> real registry, completer, dispatcher, `bgp-rib` | As today, with the living names (`show rib`, `show rib rpf`, `show rib bgp`, `request bgp rib provider-query`, `request bgp rib query-routes`) | Yes (`registrywalk`, `cli/client`, `completion`, `config/yang`, `config/yang/cli`, `plugin/server`, `cmdutil`, `gr` unit tests green on `e78b5dc8b7`) |

### Changed-Wire Census

**Search evidence:** `git grep -l 'show bgp rib' -- cmd internal pkg` on 2026-12-15, filtered to the directories no other child of the set owns (positive controls: `internal/component/command/pipe_test.go` `processPipesChecked("show bgp rib | count | ndjson | first 1")`, `internal/component/bgp/plugins/gr/real_rib_test.go` `ExecutePeerPipe`, `internal/component/command/registrywalk/census_kinds_test.go` `censusTable`). Files per directory: `cmd/ze` 1, `cmd/ze/hub` 3, `cmd/ze/internal/cmdutil` 2, `internal/component/aaa` 1, `internal/component/authz` 2, `internal/component/bgp/config` 1, `internal/component/bgp/importobserve` 1, `internal/component/bgp/plugins/gr` 2, `internal/component/cli/client` 2, `internal/component/cmd/show/yang` 1, `internal/component/command` 14, `internal/component/command/registrywalk` 1, `internal/component/config/yang` 1, `internal/component/config/yang/cli` 1, `internal/component/plugin` 1, `internal/component/plugin/server` 7, `internal/core/bgp` 1 (`README.md`, a page: census row, not a subsystem), `internal/core/bgp/aspathmatch` 1, `internal/core/events` 1, `internal/core/helpfmt` 1, `internal/core/ipc` 2, `internal/plugins/completion` 1, `pkg/plugin/rpc` 3.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Command path `show bgp rib` | writer | `internal/component/bgp/plugins/cmd/rib` `cmdRibShow` (child 4) | Declares the path | Deleted by child 4 |
| Command path `show bgp rib` | reader (example) | Comments and doc comments: `cmd/ze/hub/command_meta.go`, `cmd/ze/internal/cmdutil/cmdutil.go`, `internal/component/aaa/plugin_authz.go`, `internal/component/bgp/config/peer_keywords_test.go`, `internal/component/bgp/importobserve/receive.go`, `internal/component/cli/client/verb_tree.go`, `internal/component/cmd/show/yang/ze-cli-show-cmd.yang`, `internal/component/command` (`column_order.go`, `command_scope.go`, `declared.go`, `pipe_records.go`, `tail_judgment.go` and test comments), `internal/component/plugin/dispatch_test.go`, `internal/core/bgp/aspathmatch/aspathmatch.go`, `internal/core/bgp/README.md`, `internal/core/events/events.go`, `internal/core/ipc/yang_test.go`, `pkg/plugin/rpc` (`command_declarations.go`, `types.go`) | Prose naming the command | Renamed by script (D-1); sentences D-3 names retargeted by the override list; every changed sentence true of what it names (AC-2) |
| Command path `show bgp rib` | reader (synthetic name) | `cmd/ze/command_help_page_test.go`, `cmd/ze/hub/service_mcp_test.go`, `cmd/ze/hub/rfc8907_aaa_lifecycle_test.go` (untagged function), `internal/component/authz/authz_test.go`, `register_test.go`, `internal/component/command` (`alias_test.go`, `failure_test.go`, `pipe_test.go`), `internal/component/plugin/server` (`benchmark_test.go`, `command_registry_test.go`, `plugin_rpc_test.go`, `rfc8907_command_test.go` untagged functions that register into their own `NewDispatcher`, `TestBuiltinPathsResolveToTheirOwnHandler` excepted, `startup_test.go`), `internal/core/helpfmt/helpfmt_test.go`, `internal/core/ipc/dispatch_test.go`, `pkg/plugin/rpc/types_test.go` | Names registered in an isolated registry or dispatcher, or carried in a synthetic message, fix or profile entry | Renamed by script (D-1); assertions unchanged but for the literal (AC-3) |
| Command path `show bgp rib` | reader (live) | `internal/component/cli/client/main_test.go`, `internal/plugins/completion/words_test.go`, `internal/component/config/yang/command_test.go`, `internal/component/config/yang/cli/doc_test.go`, `internal/component/command/registrywalk/census_kinds_test.go`, `internal/component/plugin/server/peer_rib_scope_test.go`, `usage_model_test.go`, `rfc8907_command_test.go` `TestBuiltinPathsResolveToTheirOwnHandler` (real YANG and builtins), `cmd/ze/internal/cmdutil/cmdutil_test.go` `TestInteropHarnessCommandsResolve` | Look up, complete, census or dispatch the real registered path | Converted to the living subject (D-4, AC-4 to AC-8, AC-11) |
| Command path `show bgp rib rpf` | writer | `internal/component/bgp/plugins/cmd/rib` `cmdRibRPF`, `forwardRibRPF` (child 4) | Declares the path | Deleted by child 4; `show rib rpf` is child 3's |
| Command path `show bgp rib rpf` | reader | `cmd/ze/hub/command_meta.go`, `cmd/ze/internal/cmdutil/cmdutil.go` comments; `internal/component/plugin/server/rfc8907_command_test.go` synthetic proxy conflict; `internal/component/config/yang/command_test.go`, `internal/component/cli/client/main_test.go`, `internal/plugins/completion/words_test.go` live assertions | Example and live | `show rib rpf` (D-1 rule 1); live assertions moved to `show rib`'s child `rpf` (child 3) |
| Plugin command `show bgp rib` of `bgp-rib` | writer | `internal/component/bgp/plugins/rib` `cmdShowRIB` (child 5) | Declares the plugin command | Renamed to `request bgp rib query-routes` by child 5 |
| Plugin command `show bgp rib` of `bgp-rib` | reader | `internal/component/bgp/plugins/gr/real_rib_test.go` `realGRRIB.routes`, `gr_eor_complete_test.go` `realRIBStatus` through `pluginengine.Engine.ExecutePeerPipe` | Send the plugin command name to the real `bgp-rib` | Override list: `request bgp rib query-routes`, `limit` before `received` (AC-9) |

### Integration Points
- Child 1's provider registry and completer: the completion tests read the `bgp` provider through the completer; the registry walk, widened by this child (D-5), reads each provider's extra keys from the same registry, and the census tests read them through the walk.
- Child 3's `show rib` node, `rpf` child and selector: the tree, YANG and completion tests assert them. A YANG test asserting `show rib`'s `rpf` child loads sysrib's `ze-sysrib-cmd.yang` beside `ze-rib-cmd.yang`, because `ze-rib-cmd.yang` alone holds no `show rib` node.
- Child 4's engine-side `request bgp rib provider-query` (handler `forwardRibRoutes`): the successor of the `show bgp rib` YANG node, whose wire method and description the converted `command_test.go` asserts on it (AC-6).
- Child 5's `request bgp rib query-routes`: the `gr` tests send it; the converted `command_test.go` asserts its hidden node exists.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Each live test keeps the entry point it uses today |
| No unintended coupling (components stay isolated) | Yes | No import is added |
| No duplicated functionality (extends existing, does not recreate) | Yes | Comments and tests only |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No product code |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | N-A | No registration |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | The census test stays derived from the registry walk; no hand list is added |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Children 4, 5, 6, 11, 12, 13 and 14 land in one implementation commit | Child 4 A-1; main session split of 2026-12-15 | A test here names a node or plugin command that does not exist yet, or no longer | Shared commit `e78b5dc8b7` (`bgp, bmp, rib: move BGP, BMP, and Adj-RIB-In onto show rib`) landed children 4, 5, 6, 11, 12, 13, and 14 together (with `registry_walk_test.go` provider walk prepared in `a99b3c4bb1`) | confirmed |
| A-2 | Child 1's registry walk reports a provider's `\| limit` keys so the census can key them by provider | Broken against the code (design judge, 2026-12-15): `registryWalk.limitsAt` and `allLimits` (`registry_walk_test.go`) read only a path's own `\| limit` set and the plugin `Pipes`, and child 1's walk extension judges a provider's protocol, hidden command, redirect and families, never its keys | The census test cannot see the `bgp` provider's keys | Resolved by D-5 / AC-11: `providerLimits` + `channelProvider` (`registry_walk_test.go`, `a99b3c4bb1`) and `TestRegistryWalkReportsProviderKeys` (`provider_keys_test.go`, `e78b5dc8b7`) | broken (resolved by D-5, AC-11) |
| A-3 | The census of 2026-12-15 found every occurrence in these directories | `git grep` | A stale mention stays | AC-1 `git grep -n -w -e 'show bgp rib' -e 'show bgp rib rpf' -e 'show rib bgp rpf'` across all 22 directories + `internal/core/bgp/README.md` returned 0 hits on 2026-12-18 | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The uniform map makes a sentence false (`show rib bgp 10.1.1.1` "runs as" a limit, `show rib bgp` vs `show bgp ribbon`, a history anecdote naming a command that never existed) | AC-2 review | D-3 override list; every changed comment read |
| R-2 | A synthetic `show rib bgp` path registered in a `command` package test meets child 1's sugar handling | A red `command` test after the script | The override list gives that occurrence a synthetic name naming no deleted spelling and no path child 1 interprets |
| R-3 | A live test converted to a weaker assertion | Judge review | Every live-test change goes to `ze-test-judge` (D-4) |
| R-4 | A comment line reordered so `\| limit` follows a view where the order is what the test proves (`pipe_partition_test.go` PREVENTS `\| status \| limit peer edge1`) | Review | D-2: the order is kept where it is the subject of the test |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Unit tests of the converted directories; no product behaviour |
| How is it reverted? | Standard revert of the commit shared with children 4, 5, 6, 11, 12, 13 |
| Who else touches this path? | Children 1 and 3 (the subjects the live tests read), 4 and 5 (the deletions and renames), 13 (the interop checkers `TestInteropHarnessCommandsResolve` describes) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `ze completion words show rib bgp \| limit family ` | -> | the completer over the `bgp` provider (child 1) | `internal/plugins/completion/words_test.go` (converted, AC-5) |
| Command tree built from the loaded schema | -> | `show rib` and its `rpf` child; no `rib` under `show bgp` | `internal/component/config/yang/command_test.go`, `internal/component/cli/client/main_test.go` (converted, AC-4, AC-6) |
| `show rib bgp received count` dispatched | -> | the provider's refusal with the pipe fix | `internal/component/plugin/server/peer_rib_scope_test.go` (converted, AC-8); on the daemon, `test/ui/show-rib-bgp-deleted-spellings.ci` (child 4) |
| `show rib bgp \| limit peer <peer> \| received` on the daemon | -> | the subject the converted examples name | `test/plugin/show-rib-bgp-provider.ci` (child 4) |
| `bgp-rib` driven by `pluginengine` | -> | `request bgp rib query-routes` | `internal/component/bgp/plugins/gr` tests (converted, AC-9) |
| Registry walk over the linked composition root | -> | the `bgp` provider's extra keys and kinds (child 4), read from child 1's provider registry | `TestRegistryWalkReportsProviderKeys`, `TestCensusKindsTableCoversEveryKey` (AC-11, AC-7) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `git grep -n -w -e 'show bgp rib' -e 'show bgp rib rpf' -e 'show rib bgp rpf'` over every directory of Subsystems changed and `internal/core/bgp/README.md`, after the shared commit | Every former occurrence reads a living spelling (`show rib`, `show rib bgp`, `show rib rpf`, `request bgp rib query-routes`), and the grep prints no line; the change was made by one script (D-1 map, D-3 override list) whose inputs are recorded in the implementation commit body | None |
| AC-2 | Every comment, doc comment and the YANG comment the script changed | Each states something true of the command it names after the set: selector sentences name `show rib` (child 3); leftover-word and view sentences name `show rib bgp` with child 4's refusals and fixes; the `column_order.go` word-boundary example names a living path and a word that extends its last word; the `ze-cli-show-cmd.yang` NOTE names where `show bgp` and the RIB commands of `bgp-cmd-rib` live; a history anecdote (`cmdutil_test.go` interop scenarios) names the event as it happened, with no deleted spelling | None |
| AC-3 | The synthetic-name tests of the census (isolated registries, dispatchers, authorizers, messages, fixes, MCP tool names) | Each passes with its assertions unchanged but for the renamed literal | None |
| AC-4 | `internal/component/cli/client/main_test.go` | The command tree has `show rib` with child `rpf`, and `show bgp` offers `peer` and no `rib`; the `show rib` node carries no positional family hint; `show rib bgp \| limit family ` completes the registered families | None |
| AC-5 | `internal/plugins/completion/words_test.go` | `ze completion words show rib rpf` offers the `rpf` keywords; `show rib` keeps child `rpf` and offers no family as a positional word; `show rib bgp \| limit family ` offers each registered family as a value, and `l2vpn/` narrows to `l2vpn/evpn` | None |
| AC-6 | `internal/component/config/yang/command_test.go`, `internal/component/config/yang/cli/doc_test.go` | `show bgp` in the tree holds `peer` and no `rib` child; the engine-side `request bgp rib provider-query` node (child 4 D-1, AC-14), the successor of the `show bgp rib` node, is hidden and carries the wire method `ze-bgp:rib-routes` and the routes description that node carried; the hidden `request bgp rib query-routes` command node (child 5) exists; with `ze-sysrib-cmd.yang` loaded beside `ze-rib-cmd.yang`, `show rib`'s `rpf` child exists; the doc output lists `show rib` | None |
| AC-7 | `internal/component/command/registrywalk/census_kinds_test.go` | The rows of `show bgp rib`'s BGP-only keys (`peer`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`) become rows of the `bgp` provider's keys with today's kinds, accepted and refused values, each keyed by the provider census key of D-5 (`command` `show rib`, `protocol` `bgp`, printed `show rib \| limit protocol bgp \| <key>`); rows for `origin` (`igp`, `egp`, `incomplete`), `rpki` (`valid`, `invalid`, `not-found`) and `stale` (`gr`, `llgr`) are added under the same key form, with one refused value each; the rows of `show bgp rib`'s keys that become `show rib`'s shared keys (`family`, `prefix`, `exact`, `covering`, `longest-match`, `protocol`) leave with the path, their `show rib` rows being child 3's; `TestCensusKindsTableCoversEveryKey` and `TestCensusKindsJudgeAsTheirHandlers` pass, and each row's removal or move is judged by `ze-test-judge` (D-4) | Rows of `show rib`'s shared keys are child 3's |
| AC-8 | `internal/component/plugin/server/peer_rib_scope_test.go`, `usage_model_test.go`, `rfc8907_command_test.go` `TestBuiltinPathsResolveToTheirOwnHandler`, `cmd/ze/internal/cmdutil/cmdutil_test.go` `TestInteropHarnessCommandsResolve` | `show rib bgp received count` is refused with the fix `show rib bgp \| received \| count`; `show rib bgp received` is refused with the one fix `show rib bgp \| received` (child 4 AC-6, which replaces today's run-as-view); `show rib bgp limit peer "edge 1"` is refused with the fix `show rib bgp \| limit peer "edge 1"`; `show rib bgp \| limit peer edge1 \| received \| count` reaches the provider's handler with its operations; the usage of `show bgp peer` and `show rib` carries the selector as an optional word; against the real YANG and builtins (the test binary links every plugin through `all_import_test.go`), the `show bgp rib` case becomes `show rib` resolving through `matchBuiltinTokens` to the builtin registered at `show rib` (sysrib's engine-side RPC), never `show rib bgp`, which is provider sugar and no builtin path, and every other case of `TestBuiltinPathsResolveToTheirOwnHandler` keeps its expectation; `show rib`, `show bgp` and `show isis neighbor` resolve from a shell argv; each change is judged by `ze-test-judge` (D-4) | None |
| AC-9 | `internal/component/bgp/plugins/gr` tests | `realGRRIB.routes` and `realRIBStatus` send `request bgp rib query-routes` to the real `bgp-rib` with `limit prefix <p>` before `received`; the tests prove what they prove today about stale marking and end-of-RIB purge | None |
| AC-10 | `./le rfc check` after the commit | Reports the discrimination records of the RFC8907-8.3-4 tagged units in `cmd/ze/hub` and `internal/component/plugin/server` fresh, those tagged functions being byte-identical to `HEAD` | None |
| AC-11 | `internal/component/command/registrywalk/registry_walk_test.go`, with the `bgp` provider registered (child 4) | The walk reports, besides each path's own `\| limit` keys and the plugin `Pipes` keys, every extra `\| limit` key of every registered protocol provider with its declared kind, as a `keyedLimit` carrying the provider's command and protocol, read from the provider registry child 1 records and never from a list in the test; `allLimits` therefore holds `peer`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `origin`, `rpki` and `stale` of `(show rib, bgp)`, each with its kind, so `TestCensusKindsTableCoversEveryKey` refuses a provider key that has no row (a provider key with its census row removed turns it red) and `TestCensusKindsJudgeAsTheirHandlers` finds each provider row; a provider's key is never reported under a command's own key of the same name | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | An operator types the example a comment or help test now shows, `show rib bgp \| limit peer edge1 \| received` | The `bgp` provider of `show rib` (child 4) | `test/plugin/show-rib-bgp-provider.ci` (child 4) |
| 2 | An operator presses Tab after `show rib bgp \| limit family ` | Completer over the `bgp` provider | `internal/plugins/completion/words_test.go` (AC-5) |
| 3 | An operator types `show rib bgp received count` | The leftover-view refusal with the pipe fix | `test/ui/show-rib-bgp-deleted-spellings.ci` (child 4), `peer_rib_scope_test.go` (AC-8) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| The census tests of `cmd/ze`, `cmd/ze/hub`, `internal/component/authz`, `internal/component/command`, `internal/component/plugin/server`, `internal/core/helpfmt`, `internal/core/ipc`, `pkg/plugin/rpc` with renamed literals | AC-3 | |
| `internal/component/cli/client` command tree and family completion tests | AC-4 | |
| `internal/plugins/completion` `words_test.go` | AC-5 | |
| `internal/component/config/yang` `command_test.go`, `config/yang/cli` `doc_test.go` | AC-6 | |
| `TestCensusKindsTableCoversEveryKey`, `TestCensusKindsJudgeAsTheirHandlers` | AC-7 | |
| `TestRegistryWalkReportsProviderKeys` (`registrywalk`): the walk's `allLimits` holds each extra key of `(show rib, bgp)` with its kind under the provider census key, read from the provider registry; and `TestCensusKindsTableCoversEveryKey` names a provider key whose row is withheld | AC-11 | |
| `TestPeerRibRefusesScopeArgument`, `TestPeerRibHandsItsOperationsPastTheSelector` (renamed to their `show rib bgp` subject), the usage model test, `TestBuiltinPathsResolveToTheirOwnHandler`, `TestInteropHarnessCommandsResolve` | AC-8 | |
| `internal/component/bgp/plugins/gr` real-RIB tests | AC-9 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| None | No numeric input changes | - | - | - |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-bgp-provider` (child 4) | `test/plugin/show-rib-bgp-provider.ci` | The `show rib bgp` lines the converted examples name answer on the daemon (story 1) | |
| `show-rib-bgp-deleted-spellings` (child 4) | `test/ui/show-rib-bgp-deleted-spellings.ci` | The refusals the converted `peer_rib_scope_test.go` asserts, through the real entry point (story 3) | |

### Interop Tests (Scope: protocol)
N-A: no protocol behaviour changes; comments and unit tests only.

## Subsystems changed
- `cmd/ze` - test literal (`command_help_page_test.go`)
- `cmd/ze/hub` - comment, synthetic test names
- `cmd/ze/internal/cmdutil` - comments, `TestInteropHarnessCommandsResolve`
- `internal/component/aaa` - comment
- `internal/component/authz` - synthetic test literals and profile entries
- `internal/component/bgp/config` - test comment
- `internal/component/bgp/importobserve` - comment
- `internal/component/bgp/plugins/gr` - tests driving `bgp-rib`
- `internal/component/cli/client` - comment, command tree and completion tests
- `internal/component/cmd/show/yang` - YANG comment
- `internal/component/command` - comments, synthetic test names
- `internal/component/command/registrywalk` - the registry walk reports each provider's `| limit` keys (D-5); census rows
- `internal/component/config/yang` - command tree test
- `internal/component/config/yang/cli` - doc test
- `internal/component/plugin` - test comment
- `internal/component/plugin/server` - synthetic test names, live dispatch and usage tests
- `internal/core/bgp/aspathmatch` - comment
- `internal/core/events` - comments
- `internal/core/helpfmt` - synthetic fix in tests
- `internal/core/ipc` - synthetic message, test comment
- `internal/plugins/completion` - completion tests
- `pkg/plugin/rpc` - comments, synthetic test names

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | One YANG comment only |
| YANG validation constraints | N-A | None |
| YANG custom validators | N-A | None |
| CLI commands/flags | No | Child 4 |
| CLI grammar (keyword before value) | N-A | None |
| Editor autocomplete | No | Tests only (AC-4, AC-5) |
| Functional test for new RPC/API | N-A | None |
| Pipe completeness | N-A | None |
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
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | No | None |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | Comments in `pkg/plugin/rpc` only |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `internal/core/bgp/README.md` (`aspathmatch` line), by the same script |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors spec plan/release/features/spec-show-rib-14-bgp-example-rename.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | No | Pages are child 4's scripted rename |

## Design presentation

### What changes
- **Comments and test literals** in 22 code directories stop naming `show bgp rib` and `show bgp rib rpf`, by one script.
- **Sentences** the uniform rename would make false are retargeted to the command that carries the behaviour: `show rib` for the selector, `show rib rpf`, `request bgp rib query-routes` for `bgp-rib`'s plugin command.
- **Live tests** assert their property on `show rib`, `show rib bgp`, `request bgp rib provider-query` and `request bgp rib query-routes`.
- **The registry walk test** reports each protocol provider's `| limit` keys with their kinds, so the census judges the `bgp` provider's keys.

### Before and after

| Mention | Before | After |
|---------|--------|-------|
| Example operator line | `show bgp rib \| limit peer edge1 \| received \| count` | `show rib bgp \| limit peer edge1 \| received \| count` |
| RPF example path | `show bgp rib rpf` | `show rib rpf` |
| Selector sentence | `show bgp rib 10.1.1.1` runs as `\| limit longest-match 10.1.1.1` | `show rib 10.1.1.1` runs as `\| limit longest-match 10.1.1.1` |
| `gr` test command | `ExecutePeerPipe(ctx, "show bgp rib", ...)` | `ExecutePeerPipe(ctx, "request bgp rib query-routes", ...)` |
| Census row | `command: "show bgp rib", key: "peer"` | `command: "show rib", protocol: "bgp", key: "peer"`, census key `show rib \| limit protocol bgp \| peer` (D-5) |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep the mentions as survivors of umbrella AC-2 | Child 4 C-2 decided (a): a comment naming a deleted command is stale |
| Edit each occurrence by hand | A rename is done with code (`ai/META-DECISIONS.md`) |
| One uniform map `show bgp rib` -> `show rib bgp` with no overrides | Makes selector sentences, the `rpf` path and `bgp-rib`'s plugin command false (Key insights) |
| Delete the live tests because child 4 adds tests of the new refusals | A test is never deleted to clear a red; each keeps its own property on the living subject |

### Decisions of this child

| ID | Decision | Reason |
|----|----------|--------|
| D-1 | One script with an ordered map, applied with word boundaries after the override list: (1) `show bgp rib rpf` -> `show rib rpf`; (2) `show bgp rib` -> `show rib bgp`. It reads only the files of the census in these directories | A rename is done with code; rule order keeps `rpf` off the provider sugar; `show bgp ribbon` stays untouched |
| D-2 | A converted operator line puts every `\| limit` before every view (child 4 D-3), except a line whose wrong order is the thing its test proves | The 2026-12-12 row; `pipe_partition_test.go` proves the refusal of the wrong order |
| D-3 | An override list, read by the same script, retargets each occurrence whose sentence states behaviour that moves elsewhere: the default selector and its IP-first order -> `show rib`; `bgp-rib`'s plugin command -> `request bgp rib query-routes`; the YANG NOTE and the `column_order.go` example -> reworded with living paths; a history anecdote -> the event as it happened, naming no deleted spelling; the `TestForwardToPluginBuiltinConflict` comment "The path is a real child of show bgp rib: "status" is a view of show bgp rib (its pipe operation)" -> reworded to say why the test's synthetic builtin child is not named `status` with living paths (the reason being that a builtin child named like a view of its parent is refused at registration), never "a real child of" a provider sugar line | The uniform map would leave each of these false (`ai/rules/stale-comments.md`) |
| D-5 | The registry walk (`registry_walk_test.go`) reports each registered protocol provider's extra `\| limit` keys with their kinds, keyed by (command, protocol): `keyedLimit` gains the provider's protocol (empty for a command's own key) and a provider channel; `limitsAt`/`allLimits` read the providers from the registry child 1 records, the read its walk checks already use. The census row gains the same protocol, and the census key of a provider key is the canonical line of the provider plus the key, `show rib \| limit protocol bgp \| <key>`, while a command's own key keeps today's form, so a provider key and a shared key of the same name never collide. The change lands in this child, which owns the census test and lands in the same commit as child 4's new keys; child 1 is not changed | A-2 broke against the code: the walk reads only a path's own set and plugin `Pipes`, so neither census test could see the `bgp` provider's keys (judge, 2026-12-15); the main session decided to widen the walk here |
| D-4 | A test that reads the real tree, completer, registry walk, dispatcher or `bgp-rib` keeps the property it proves and asserts it on the living subject; each such change is judged by `ze-test-judge` before the commit, and its verdict line rides with the commit | The change could lower what the test proves (`ai/META-DECISIONS.md`, "Test changes"); the old expectation is shown wrong against children 3, 4 and 5 |

### Choices for Thomas

None open.

### Documents departed from

| Page, row | Departure |
|-----------|-----------|
| None | - |

## Implementation Steps

1. **Phase: census and override list** -- run the AC-1 grep over the directories; write the override list (file, line text, target) for every D-3 occurrence.
   - Tests: none yet
2. **Phase: script** -- run the script once over the census files; record its map and override list in the commit body.
   - Tests: the AC-3 packages
3. **Phase: live tests** -- widen the registry walk to report provider keys (D-5); convert the AC-4 to AC-9 tests on the subjects children 3, 4 and 5 provide; submit each to `ze-test-judge`.
   - Tests: AC-4 to AC-9 and AC-11 tests, child 4's `show-rib-bgp-provider` and `show-rib-bgp-deleted-spellings`
4. **Phase: review** -- read every changed comment for truth (AC-2); run the AC-1 grep.
   - Tests: AC-1 grep, `./le rfc check` (AC-10)

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-11 each at file:line |
| Correctness | No `show rib bgp rpf`; selector sentences name `show rib` |
| Naming | `request bgp rib query-routes` only where `bgp-rib` is driven directly |
| Tests | Each live-test change judged by `ze-test-judge`; no assertion dropped |
| Rule: rename by script | The diff of literals matches the script's output; no hand rename |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| No deleted spelling in these directories | AC-1 grep |
| Live tests green on the living subjects | The scoped package tests |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | The `authz` test literals renamed as examples; no profile semantics change (Ruling 3) |
| Input validation | None changed |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read children 3, 4, 5; if a sibling's contract is missing, DESIGN of that child |
| A decision of the umbrella does not fit | DESIGN of the umbrella |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- A rename that crosses a design change is a map with exceptions: the words move, but the behaviour a sentence describes may land on a different command than the one the words name.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Script with override list | Uniform map; hand edits | Keeps the rename mechanical and every sentence true |
| Live tests converted, judged | Deleted; left red | A test keeps what it proves |

## Known Limitations
- The row keys the `gr` tests read (`stale`, `stale-level`) follow child 5's row; their conversion follows child 5's reader rule.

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
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path` for each directory of Subsystems changed, and child 4's `show-rib-bgp-provider` and `show-rib-bgp-deleted-spellings`
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit:** the main session commits the set; this child's implementation commit is shared with children 4, 5, 6, 11, 12, 13

---

## Implementation Summary

### What Was Implemented
- **Ordered scripted rename and overrides (D-1, D-2, D-3, AC-1..AC-3):** Landed in shared commit `e78b5dc8b7` (`bgp, bmp, rib: move BGP, BMP, and Adj-RIB-In onto show rib`) with the D-1 ordered map (`show bgp rib rpf` -> `show rib rpf`, `show bgp rib | sent` -> `show rib bgp | advertised`, `show bgp rib` -> `show rib bgp`) and D-3 overrides recorded verbatim in `e78b5dc8b7`'s commit body. Converted every comment, doc comment, YANG comment (`internal/component/cmd/show/yang/ze-cli-show-cmd.yang`), synthetic unit-test name, and `internal/core/bgp/README.md` across all 22 declared directories.
- **Registry walk provider-key widening and census migration (D-5, AC-7, AC-11):** `registryWalk.allLimits` (`internal/component/command/registrywalk/registry_walk_test.go`, `a99b3c4bb1`) appends `providerLimits()` (`channelProvider`, `keyedLimit.protocol`) read directly from `command.ProtocolProviders()`, while `limitsAt` excludes provider keys; `TestRegistryWalkReportsProviderKeys` (`internal/component/command/registrywalk/provider_keys_test.go`, `e78b5dc8b7`) enforces complete provider-key reporting and non-collision with command-own keys; `censusTable` and `censusKey` (`internal/component/command/registrywalk/census_kinds_test.go`, `e78b5dc8b7`) move all 7 BGP-only keys (`peer`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`) and add `origin`, `rpki`, and `stale` under `show rib | limit protocol bgp | <key>`.
- **Live unit tests converted to living subjects (D-4, AC-4..AC-6, AC-8, AC-9):**
  - `internal/component/cli/client/main_test.go` (`TestBuildCommandTree`, `TestBuildCommandTreeFamilyValueHints`): asserts `show bgp` holds `peer` and no `rib`, `show rib` holds `rpf` and no `ValueHints`/`status`/`best`, and `show rib bgp | limit family ` completes registered families.
  - `internal/plugins/completion/words_test.go` (`TestWordsDeepPath`, `TestWordsShowBGPRibOffersFamiliesOnlyAtLimitFamily`): asserts `show rib rpf` keywords, `show rib` child `rpf` without views or positional families, and `show rib bgp | limit family ` + `l2vpn/` narrowing.
  - `internal/component/config/yang/command_test.go` (`TestRibCmdModule`, `TestBuildCommandTreeCommandNodes`) and `internal/component/config/yang/cli/doc_test.go` (`TestDocList`, `TestDocCommandCaseInsensitive`): asserts `ze-rib-cmd.yang` adds no `show bgp` node, `show rib` (`ze-sysrib:show-rib`) and `show rib rpf` (`ze-sysrib:show-rib-rpf`) exist with `ze-sysrib-cmd.yang`, hidden `request bgp rib provider-query` (`ze-bgp:rib-provider-query`) and `request bgp rib query-routes` (`ze-bgp:rib-query-routes`) exist, and doc output lists `show rib`.
  - `internal/component/plugin/server/peer_rib_scope_test.go` (`TestShowRibBGPRefusesScopeArgument`, `TestShowRibBGPHandsItsOperationsPastTheSelector`), `usage_model_test.go` (`TestUsageRendersTheDeclaredValues`, `TestCommandsThatTakeNoInheritedValueKeepTheirBareForm`), `rfc8907_command_test.go` (`TestBuiltinPathsResolveToTheirOwnHandler`), and `cmd/ze/internal/cmdutil/cmdutil_test.go` (`TestInteropHarnessCommandsResolve`): asserts `show rib bgp` refusals/fixes, provider dispatch, bare `show rib` usage, builtin resolution (`show rib`, `show rib nexthop`, `show rib bgp` -> `show rib` + `["bgp"]`), and shell argv resolution (`show rib`, `show bgp`, `show isis neighbor`).
  - `internal/component/bgp/plugins/gr/real_rib_test.go` (`realGRRIB.routes`, `realGRRIB.requireStale`) and `gr_eor_complete_test.go` (`realRIBStatus`): queries `request bgp rib query-routes` with `limit prefix <p>` before `received`, reading `stale` and `stale-level` under `attributes`.

### Bugs Found/Fixed
- None in Spec 14's scope. All live-test rewrites and comments verified clean against `e78b5dc8b7` and `a99b3c4bb1`.

### Documentation Updates
- `internal/core/bgp/README.md`: updated `aspathmatch` and `attrmatch` bullets to name `show rib bgp` (landed in `e78b5dc8b7`; no source anchors in this directory README).
- `internal/component/cmd/show/yang/ze-cli-show-cmd.yang`: updated the NOTE comment under `container show` to name `internal/component/bgp/plugins/cmd/peer/yang` for `show bgp` and `internal/component/bgp/plugins/cmd/rib/yang` for `clear bgp rib` and `request bgp rib` (landed in `e78b5dc8b7`).
- `./bin/le-show-rib/le doc check all`: all in-repo checks passed — YANG/handler contract (574 YANG commands validated), Command usage contract, Command help shape, Source anchors, Rules render/round-trip/gate-map/format/digest, Discovery indexes, Documentation hierarchy/coverage, and Digest anchors (3189 anchors across 23 digests resolve). The only 2 errors reported were macOS sandbox `operation not permitted` stats on sibling external checkouts (`../wiki/command-catalog.md`, `../gh-pages/data/cli-commands.json`).

### Deviations from Plan
- **AC-6 wire method name on `request bgp rib provider-query`:** Spec 14's AC-6 text (written on 2026-12-15 before child 4's final schema) wrote `ze-bgp:rib-routes` as the wire method of `request bgp rib provider-query`. Child 4's `internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang` (`e78b5dc8b7`) named the two hidden RPC wire methods `ze-bgp:rib-provider-query` (on `request bgp rib provider-query`) and `ze-bgp:rib-query-routes` (on `request bgp rib query-routes`), and `TestRibCmdModule` / `TestBuildCommandTreeCommandNodes` (`internal/component/config/yang/command_test.go`) assert both living wire methods and `ze:hidden true`.
- **A-2 resolved via D-5 in two commits:** `providerLimits` and `channelProvider` (`internal/component/command/registrywalk/registry_walk_test.go`) were added in `a99b3c4bb1` ahead of `e78b5dc8b7`, which added `TestRegistryWalkReportsProviderKeys` (`provider_keys_test.go`) and migrated `censusTable` (`census_kinds_test.go`).
- **Two post-split Design decisions rows:** Added `agrees` verdicts in `## Design documents` for `docs/architecture/api/commands.md` (2026-12-17 lowercase kebab-case headings) and `docs/architecture/rib/unified-locrib.md` (2026-12-16 same-commit families), both added after 2026-12-15 and unaffected by Spec 14's comment/unit-test scope.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-2 assumed child 1's registry walk already reported each protocol provider's `\| limit` keys for the census | `registryWalk.limitsAt` and `allLimits` read only a path's own `\| limit` set and plugin `Pipes`, never `command.ProtocolProviders()` | Design judge review (2026-12-15) | Resolved before implementation by D-5 / AC-11: `providerLimits()` added to `registry_walk_test.go` (`a99b3c4bb1`) and pinned by `TestRegistryWalkReportsProviderKeys` (`provider_keys_test.go`, `e78b5dc8b7`) |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Ordered scripted rename of `show bgp rib rpf` -> `show rib rpf` and `show bgp rib` -> `show rib bgp` across all 22 directories + `internal/core/bgp/README.md` | Done | Commit `e78b5dc8b7` (commit body records D-1 map + D-3 overrides) | AC-1 grep prints 0 hits |
| Override D-3 sentences (`show rib` selector, `request bgp rib query-routes` in `gr`, `column_order.go`, `ze-cli-show-cmd.yang`, `cmdutil_test.go`, `rfc8907_command_test.go`) | Done | `pkg/plugin/rpc/command_declarations.go` (`KeyValueDecl`), `pkg/plugin/rpc/types.go` (`CommandDecl`), `internal/component/command/command_scope.go` (`SelectorChoice`, `SelectByFirstAccepting`), `column_order.go` (`commandMatchesPrefix`), `tail_judgment.go` (`writeChoiceFix`), `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` (`container show`), `internal/component/bgp/plugins/gr/real_rib_test.go` (`realGRRIB.routes`), `gr_eor_complete_test.go` (`realRIBStatus`), `cmd/ze/internal/cmdutil/cmdutil_test.go` (`TestInteropHarnessCommandsResolve`), `internal/component/plugin/server/rfc8907_command_test.go` (`TestForwardToPluginBuiltinConflict`) | Every changed sentence verified true of its living subject |
| Widen registry walk to report each protocol provider's extra `\| limit` keys with kinds (D-5) | Done | `internal/component/command/registrywalk/registry_walk_test.go` (`channelProvider`, `keyedLimit.protocol`, `registryWalk.allLimits`, `providerLimits`) and `provider_keys_test.go` (`TestRegistryWalkReportsProviderKeys`) | Derived from `command.ProtocolProviders()`, zero hardcoded key lists |
| Convert live tests asserting real tree, completion, census, dispatch, usage, builtin resolution, and `bgp-rib` | Done | `cli/client/main_test.go`, `completion/words_test.go`, `config/yang/command_test.go`, `config/yang/cli/doc_test.go`, `registrywalk/census_kinds_test.go`, `plugin/server/{peer_rib_scope,usage_model,rfc8907_command}_test.go`, `cmdutil/cmdutil_test.go`, `gr/{real_rib,gr_eor_complete}_test.go` | Clean under `./bin/le-show-rib/le test weakened check base origin/main` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `git grep -n -w -e 'show bgp rib' -e 'show bgp rib rpf' -e 'show rib bgp rpf'` over all 22 directories + `internal/core/bgp/README.md` (0 hits); D-1 map + D-3 overrides in `e78b5dc8b7` commit body | Verified 2026-12-18 |
| AC-2 | Done | Inspected all changed comments in `e78b5dc8b7`: `command_scope.go` (`SelectorChoice`, `SelectByFirstAccepting`), `column_order.go` (`commandMatchesPrefix`), `tail_judgment.go` (`writeChoiceFix`), `declared.go` (`Declared`), `pipe_records.go` (package doc), `pipe_partition_test.go` (`TestPartitionStopsClaimingAfterAView`), `ze-cli-show-cmd.yang` (`container show` NOTE), `pkg/plugin/rpc/command_declarations.go` (`KeyValueDecl`), `pkg/plugin/rpc/types.go` (`CommandDecl`), `importobserve/receive.go` (`Session`), `cmdutil_test.go` (`declaredCommandPaths`), `rfc8907_command_test.go` (`TestForwardToPluginBuiltinConflict`) | Every comment accurate against living commands; D-2 order preserved |
| AC-3 | Done | Synthetic tests in `cmd/ze/command_help_page_test.go`, `cmd/ze/hub/{service_mcp,rfc8907_aaa_lifecycle}_test.go`, `internal/component/authz/{authz,register}_test.go`, `internal/component/command/{alias,failure,pipe}_test.go`, `internal/component/plugin/server/{benchmark,command_registry,plugin_rpc,rfc8907_command,startup}_test.go`, `internal/core/helpfmt/helpfmt_test.go`, `internal/core/ipc/dispatch_test.go`, `pkg/plugin/rpc/types_test.go` | Assertions unchanged except renamed literal |
| AC-4 | Done | `internal/component/cli/client/main_test.go` (`TestBuildCommandTree`, `TestBuildCommandTreeFamilyValueHints`) | Main thread unit run green on `e78b5dc8b7` |
| AC-5 | Done | `internal/plugins/completion/words_test.go` (`TestWordsDeepPath`, `TestWordsShowBGPRibOffersFamiliesOnlyAtLimitFamily`) | Main thread unit run + `ui/completion-words-values.ci` green on `e78b5dc8b7` |
| AC-6 | Changed | `internal/component/config/yang/command_test.go` (`TestRibCmdModule`, `TestBuildCommandTreeCommandNodes`), `internal/component/config/yang/cli/doc_test.go` (`TestDocList`, `TestDocCommandCaseInsensitive`) | Wire method is `ze-bgp:rib-provider-query` per child 4 `ze-rib-cmd.yang` (recorded in Deviations) |
| AC-7 | Done | `internal/component/command/registrywalk/census_kinds_test.go` (`censusTable`, `censusKey`, `TestCensusKindsJudgeAsTheirHandlers`, `TestCensusKindsTableCoversEveryKey`) | All 10 BGP provider keys covered under `show rib \| limit protocol bgp \| <key>` |
| AC-8 | Done | `internal/component/plugin/server/peer_rib_scope_test.go` (`TestShowRibBGPRefusesScopeArgument`, `TestShowRibBGPHandsItsOperationsPastTheSelector`), `usage_model_test.go` (`TestUsageRendersTheDeclaredValues`, `TestCommandsThatTakeNoInheritedValueKeepTheirBareForm`), `rfc8907_command_test.go` (`TestBuiltinPathsResolveToTheirOwnHandler`), `cmd/ze/internal/cmdutil/cmdutil_test.go` (`TestInteropHarnessCommandsResolve`) | Main thread unit runs green on `e78b5dc8b7`; `test weakened check` clean |
| AC-9 | Done | `internal/component/bgp/plugins/gr/real_rib_test.go` (`realGRRIB.routes`, `realGRRIB.requireStale`), `gr_eor_complete_test.go` (`realRIBStatus`) | Sends `request bgp rib query-routes` with `limit prefix` before `received`; reads `attributes["stale"]` / `attributes["stale-level"]` |
| AC-10 | Done | `cmd/ze/hub/rfc8907_aaa_lifecycle_test.go` (RFC8907-8.3-4 tagged units untouched; only untagged `TestLiveLocalAuthorizerNilStoreAllows` edited) and `internal/component/plugin/server/rfc8907_command_test.go` (RFC8907-8.3-4 tagged units untouched) | `./bin/le-show-rib/le rfc check` owed to main thread before commit |
| AC-11 | Done | `internal/component/command/registrywalk/registry_walk_test.go` (`channelProvider`, `keyedLimit.protocol`, `registryWalk.allLimits`, `providerLimits`) and `provider_keys_test.go` (`TestRegistryWalkReportsProviderKeys`) | Main thread `command/registrywalk` unit run green on `e78b5dc8b7` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Census synthetic tests (`cmd/ze`, `cmd/ze/hub`, `authz`, `command`, `plugin/server`, `helpfmt`, `ipc`, `pkg/plugin/rpc`) | Done | Existing files in each directory (`e78b5dc8b7`) | Verified green on `e78b5dc8b7` |
| `internal/component/cli/client` command tree and family completion tests | Done | `internal/component/cli/client/main_test.go` (`TestBuildCommandTree`, `TestBuildCommandTreeFamilyValueHints`) | Verified green on `e78b5dc8b7` |
| `internal/plugins/completion` `words_test.go` | Done | `internal/plugins/completion/words_test.go` (`TestWordsDeepPath`, `TestWordsShowBGPRibOffersFamiliesOnlyAtLimitFamily`) | Verified green on `e78b5dc8b7` |
| `internal/component/config/yang` `command_test.go`, `config/yang/cli` `doc_test.go` | Done | `internal/component/config/yang/command_test.go` (`TestRibCmdModule`, `TestBuildCommandTreeCommandNodes`), `internal/component/config/yang/cli/doc_test.go` (`TestDocList`, `TestDocCommandCaseInsensitive`) | Verified green on `e78b5dc8b7` |
| `TestCensusKindsTableCoversEveryKey`, `TestCensusKindsJudgeAsTheirHandlers` | Done | `internal/component/command/registrywalk/census_kinds_test.go` | Verified green on `e78b5dc8b7` |
| `TestRegistryWalkReportsProviderKeys` | Done | `internal/component/command/registrywalk/provider_keys_test.go` | Verified green on `e78b5dc8b7` |
| `TestShowRibBGPRefusesScopeArgument`, `TestShowRibBGPHandsItsOperationsPastTheSelector`, usage model test, `TestBuiltinPathsResolveToTheirOwnHandler`, `TestInteropHarnessCommandsResolve` | Done | `internal/component/plugin/server/{peer_rib_scope,usage_model,rfc8907_command}_test.go`, `cmd/ze/internal/cmdutil/cmdutil_test.go` | Renamed from `TestPeerRib*` per TDD plan; verified green on `e78b5dc8b7` |
| `internal/component/bgp/plugins/gr` real-RIB tests | Done | `internal/component/bgp/plugins/gr/{real_rib,gr_eor_complete}_test.go` | Verified green on `e78b5dc8b7` |
| `show-rib-bgp-provider` (child 4) | Done | `test/plugin/show-rib-bgp-provider.ci` | Added in `e78b5dc8b7`, read in full |
| `show-rib-bgp-deleted-spellings` (child 4) | Done | `test/ui/show-rib-bgp-deleted-spellings.ci` | Added in `e78b5dc8b7`, read in full |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 22 directories under `## Subsystems changed` + `internal/core/bgp/README.md` | Done | Every file touched for Spec 14 in `e78b5dc8b7` and `a99b3c4bb1` sits within the 22 declared directories or `internal/core/bgp/README.md` |
| `internal/component/command/registrywalk/provider_keys_test.go` | Done | Added in `e78b5dc8b7` for AC-11 |
| `test/plugin/show-rib-bgp-provider.ci`, `test/ui/show-rib-bgp-deleted-spellings.ci` | Done | Child 4 functional tests referenced in Wiring Test; added in `e78b5dc8b7` |

### Audit Summary
- **Total items:** 11 ACs + 4 Task requirements + 10 TDD Plan entries
- **Done:** 10 ACs Done, 1 AC Changed (AC-6 wire method name matches child 4), 4/4 Task requirements Done, 10/10 TDD Plan entries Done
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (AC-6: `ze-bgp:rib-provider-query` in place of `ze-bgp:rib-routes`, matching child 4 `ze-rib-cmd.yang`, recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Convert every remaining comment, doc comment, YANG comment, and synthetic test name in the 22 directories + `internal/core/bgp/README.md` by ordered script with no deleted spelling left | Source grep + commit record | `git grep -n -w -e 'show bgp rib' -e 'show bgp rib rpf' -e 'show rib bgp rpf'` across all 22 directories + `internal/core/bgp/README.md` returned 0 hits (2026-12-18); D-1 map + D-3 overrides recorded in `e78b5dc8b7`; `test weakened check base origin/main` clean across 359 test files |
| Retarget every renamed sentence whose behavior moved elsewhere so every comment states truth of its living command | Source inspection | Verified `pkg/plugin/rpc/command_declarations.go` (`KeyValueDecl`), `pkg/plugin/rpc/types.go` (`CommandDecl`), `command_scope.go` (`SelectorChoice`, `SelectByFirstAccepting`) (`show rib` selector), `column_order.go` (`commandMatchesPrefix`, `show rib` vs `show ribbon`), `ze-cli-show-cmd.yang` (`container show` NOTE), `cmdutil_test.go` (`declaredCommandPaths`), `rfc8907_command_test.go` (`TestForwardToPluginBuiltinConflict`), `importobserve/receive.go` (`Session`, D-2 limit-before-view), and `pipe_partition_test.go` (`TestPartitionStopsClaimingAfterAView`, D-2 wrong-order refusal) |
| Widen the registry walk so every protocol provider's extra `\| limit` keys and kinds are covered by the key census | Unit tests | `registryWalk.allLimits` -> `providerLimits()` (`registry_walk_test.go`), `TestRegistryWalkReportsProviderKeys` (`provider_keys_test.go`), `TestCensusKindsTableCoversEveryKey` + `TestCensusKindsJudgeAsTheirHandlers` (`census_kinds_test.go`, all 10 BGP provider keys present); `command/registrywalk` green on `e78b5dc8b7` |
| Convert live tests (tree, completion, YANG, dispatcher, usage, builtin resolution, `gr`) to prove their original properties on living subjects | Unit + functional `.ci` tests | `cli/client/main_test.go`, `completion/words_test.go`, `config/yang/command_test.go`, `config/yang/cli/doc_test.go`, `plugin/server/{peer_rib_scope,usage_model,rfc8907_command}_test.go`, `cmdutil/cmdutil_test.go`, `gr/{real_rib,gr_eor_complete}_test.go` + `ui/completion-words-values.ci` green on `e78b5dc8b7`; end-to-end daemon paths covered by `test/plugin/show-rib-bgp-provider.ci` and `test/ui/show-rib-bgp-deleted-spellings.ci` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | Every in-scope item of `spec-show-rib-14-bgp-example-rename` (AC-1..AC-11, D-1..D-5) is complete in `e78b5dc8b7` and `a99b3c4bb1`. | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-14-bgp-example-rename-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | `review_gate: OK (0 code files, clean, hashes match tmp/review/show-rib-14-bgp-example-rename-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md)` |
| Rounds | 2 (implementation review gate R1 + R2 CLEAN on `e78b5dc8b7`, plus independent inline closure `/ze-review` + `/ze-review-spec` CLEAN) |
| Reviewer lenses used | Inline `/ze-review` (size, test shape, wiring, functional tests, doc drift, design-documents, removed-behavior, test-rewrite, comments, security, allocations, logic, 7-question Go style pass) + `/ze-review-spec` (AC-1..AC-11, TDD plan, changed-wire census, subsystems); `./bin/le-show-rib/le test weakened check base origin/main` (`clean`, 359 test files); `./bin/le-show-rib/le repo check` (0 issues in Spec 14 files; 3 unrelated pre-existing allowlist issues in `firewall`/`addressgroup`); `./bin/le-show-rib/le doc check all` (in-repo checks green; 2 sandbox EPERM stats on external `../wiki` and `../gh-pages`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE, 0 NOTE on Spec 14 files in `e78b5dc8b7` and `a99b3c4bb1` (implementation R2 CLEAN; independent inline closure review CLEAN; 2 post-2026-12-15 Design decisions rows synced in `## Design documents`) | `plan/release/features/spec-show-rib-14-bgp-example-rename.md`, `internal/component/command/registrywalk/{registry_walk,provider_keys,census_kinds}_test.go`, `internal/component/{cli/client,config/yang,plugin/server,bgp/plugins/gr,cmd/show/yang,command,authz,aaa}`, `internal/plugins/completion`, `cmd/ze`, `internal/core`, `pkg/plugin/rpc` | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/command/registrywalk/provider_keys_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 4174 17 Dec 08:31 internal/component/command/registrywalk/provider_keys_test.go` |
| `test/plugin/show-rib-bgp-provider.ci` | Yes | `-rw-r--r--@ 1 thomas staff 10138 17 Dec 20:45 test/plugin/show-rib-bgp-provider.ci` |
| `test/ui/show-rib-bgp-deleted-spellings.ci` | Yes | `-rw-r--r--@ 1 thomas staff 6490 17 Dec 20:50 test/ui/show-rib-bgp-deleted-spellings.ci` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | 0 hits for deleted spellings across all 22 directories + `internal/core/bgp/README.md`; script map + overrides recorded in commit body | `git grep -n -w -e 'show bgp rib' -e 'show bgp rib rpf' -e 'show rib bgp rpf' -- <22 dirs> internal/core/bgp/README.md` -> `ZERO_HITS` (2026-12-18); `git show --stat e78b5dc8b7` prints full D-1 ordered map and D-3 override list |
| AC-2 | Every changed comment states truth of its living subject (selector on `show rib`, redirects on `show rib bgp`, `column_order.go`, `ze-cli-show-cmd.yang`, `cmdutil_test.go`, `rfc8907_command_test.go`, D-2 pipe order) | Verified directly in `git show e78b5dc8b7`: `pkg/plugin/rpc/command_declarations.go` (`KeyValueDecl`), `pkg/plugin/rpc/types.go` (`CommandDecl`), `command_scope.go` (`SelectorChoice`, `SelectByFirstAccepting`), `tail_judgment.go` (`writeChoiceFix`), `column_order.go` (`commandMatchesPrefix`, `show rib` vs `show ribbon`), `ze-cli-show-cmd.yang` (`container show` NOTE; both `peer/yang` and `rib/yang` verified via `ls -d`), `cmdutil_test.go` (`declaredCommandPaths`), `rfc8907_command_test.go` (`TestForwardToPluginBuiltinConflict`), `importobserve/receive.go` (`Session`), `pipe_partition_test.go` (`TestPartitionStopsClaimingAfterAView`) |
| AC-3 | Synthetic-name tests keep assertions unchanged with renamed literals | Inspected `git show e78b5dc8b7` for `command_help_page_test.go`, `service_mcp_test.go`, `rfc8907_aaa_lifecycle_test.go`, `authz/{authz,register}_test.go`, `command/{alias,failure,pipe}_test.go`, `plugin/server/{benchmark,command_registry,plugin_rpc,rfc8907_command,startup}_test.go`, `helpfmt_test.go`, `ipc/dispatch_test.go`, `pkg/plugin/rpc/types_test.go`; `./bin/le-show-rib/le test weakened check base origin/main` -> `clean (359 changed test files)` |
| AC-4 | `cli/client/main_test.go` asserts `show bgp` holds `peer` and no `rib`, `show rib` holds `rpf` and nil `ValueHints`, `show rib bgp \| limit family ` completes registered families | Read `internal/component/cli/client/main_test.go` (`TestBuildCommandTree`, `TestBuildCommandTreeFamilyValueHints`); `cli/client` unit test green on `e78b5dc8b7` |
| AC-5 | `completion/words_test.go` asserts `show rib rpf` keywords, `show rib` child `rpf` without views or positional families, `show rib bgp \| limit family ` + `l2vpn/` narrowing | Read `internal/plugins/completion/words_test.go` (`TestWordsDeepPath`, `TestWordsShowBGPRibOffersFamiliesOnlyAtLimitFamily`); `completion` unit test and `ui/completion-words-values.ci` green on `e78b5dc8b7` |
| AC-6 | `config/yang/command_test.go` and `config/yang/cli/doc_test.go` assert no `show bgp` in `ze-rib-cmd.yang`, `show rib` + `rpf` with `ze-sysrib-cmd.yang`, hidden `provider-query` (`ze-bgp:rib-provider-query`) and `query-routes` (`ze-bgp:rib-query-routes`), doc output `show rib` | Read `command_test.go` (`TestRibCmdModule`, `TestBuildCommandTreeCommandNodes`) and `doc_test.go` (`TestDocList`, `TestDocCommandCaseInsensitive`); `config/yang` and `config/yang/cli` unit tests green on `e78b5dc8b7` |
| AC-7 | `census_kinds_test.go` covers all 10 BGP provider keys (`peer`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `origin`, `rpki`, `stale`) under `show rib \| limit protocol bgp \| <key>` | Read `internal/component/command/registrywalk/census_kinds_test.go` (`censusTable`, `censusKey`, `TestCensusKindsJudgeAsTheirHandlers`, `TestCensusKindsTableCoversEveryKey`); `command/registrywalk` unit test green on `e78b5dc8b7` |
| AC-8 | `peer_rib_scope_test.go`, `usage_model_test.go`, `rfc8907_command_test.go`, `cmdutil_test.go` assert `show rib bgp` refusals/dispatch, bare `show rib` usage, builtin `show rib` resolution, and shell argv resolution | Read `peer_rib_scope_test.go` (`TestShowRibBGPRefusesScopeArgument`, `TestShowRibBGPHandsItsOperationsPastTheSelector`), `usage_model_test.go` (`TestUsageRendersTheDeclaredValues`, `TestCommandsThatTakeNoInheritedValueKeepTheirBareForm`), `rfc8907_command_test.go` (`TestBuiltinPathsResolveToTheirOwnHandler`), `cmdutil_test.go` (`TestInteropHarnessCommandsResolve`); `plugin/server` and `cmdutil` unit tests green on `e78b5dc8b7` |
| AC-9 | `gr` real-RIB tests call `ExecutePeerPipe` with `request bgp rib query-routes`, `limit prefix` before `received`, reading `stale`/`stale-level` under `attributes` | Read `git show e78b5dc8b7` for `internal/component/bgp/plugins/gr/real_rib_test.go` (`realGRRIB.routes`, `realGRRIB.requireStale`) and `gr_eor_complete_test.go` (`realRIBStatus`); `gr` unit test green on `e78b5dc8b7` |
| AC-10 | RFC8907-8.3-4 tagged units in `cmd/ze/hub` and `plugin/server` untouched and discrimination records fresh | `grep -n 'RFC requirement:'` + `git show e78b5dc8b7 -U3` confirmed all four RFC8907-8.3-4 tagged functions in `rfc8907_aaa_lifecycle_test.go` and `rfc8907_command_test.go` had 0 diff hunks; `./bin/le-show-rib/le rfc check` owed to main thread |
| AC-11 | `registry_walk_test.go` reports provider keys from `command.ProtocolProviders()` under `(command, protocol)` and never in `limitsAt`, verified by `TestRegistryWalkReportsProviderKeys` | Read `registry_walk_test.go` (`channelProvider`, `keyedLimit.protocol`, `registryWalk.allLimits`, `providerLimits`) and `provider_keys_test.go` (`TestRegistryWalkReportsProviderKeys`); `command/registrywalk` unit test green on `e78b5dc8b7` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show rib bgp \| limit peer peer1 \| received \| count`, `\| advertised`, shorthand vs `\| limit protocol bgp`, unified row/envelope, `\| table`, `\| resolve`, `\| adj-rib-in` | `test/plugin/show-rib-bgp-provider.ci` | Yes (read in full; boots `ze start`, connects peer sending 3 prefixes, exercises seq 4-30 over `ze cli -c`) |
| Deleted `show bgp rib`, `show bgp rib rpf`, `show rib bgp \| sent`, `show bgp` completion omitting `rib`, `show rib bgp` leftover-word/view refusals and hidden RPC refusal | `test/ui/show-rib-bgp-deleted-spellings.ci` | Yes (read in full; boots `ze start`, exercises seq 3-20 over `ze cli -c` asserting exit=1 and exact refusal/fix lines) |
| Tab family completion, YANG command tree, registry walk over composition root, `gr` real-RIB `ExecutePeerPipe` | Unit wiring tests (`words_test.go`, `command_test.go`, `main_test.go`, `provider_keys_test.go`, `census_kinds_test.go`, `peer_rib_scope_test.go`, `real_rib_test.go`) + `test/ui/completion-words-values.ci` | Yes (all unit tests + `ui/completion-words-values.ci` verified green by main thread on `e78b5dc8b7`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Shared commit `e78b5dc8b7` (`bgp, bmp, rib: move BGP, BMP, and Adj-RIB-In onto show rib`) landed children 4, 5, 6, 11, 12, 13, and 14 together (with `registry_walk_test.go` provider walk prepared in `a99b3c4bb1`) |
| A-2 | broken | Broken during design review (2026-12-15) and resolved by D-5 / AC-11: `providerLimits()` added to `internal/component/command/registrywalk/registry_walk_test.go` (`a99b3c4bb1`) and verified by `TestRegistryWalkReportsProviderKeys` (`provider_keys_test.go`, `e78b5dc8b7`); recorded in Mistake Log and Deviations |
| A-3 | confirmed | AC-1 `git grep -n -w -e 'show bgp rib' -e 'show bgp rib rpf' -e 'show rib bgp rpf'` across all 22 directories + `internal/core/bgp/README.md` returned 0 hits (`ZERO_HITS`) on 2026-12-18 |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 1-11, 13-15, 17. Feature list, config syntax, CLI/API/RPC, plugins, user guide, wire format, SDK, RFC, test infra, comparison, route metadata, metrics, inventory, examples (No) | Spec 14 changes only comments, synthetic/live unit tests, and `internal/core/bgp/README.md` in `e78b5dc8b7` (no product behavior, YANG command/config definition, wire codec, metric, or public SDK signature changed); operator-facing doc/website updates belonged to child 4 (`e78b5dc8b7`) | Yes |
| 12. Internal architecture (`internal/core/bgp/README.md`) | Read `internal/core/bgp/README.md` (`Packages here`): `aspathmatch` and `attrmatch` bullets name `show rib bgp` (updated in `e78b5dc8b7`) | Yes |
| 16. Source anchors (`./bin/le-show-rib/le spec citation anchors`, `./bin/le-show-rib/le doc check all`) | Ran `./bin/le-show-rib/le spec citation anchors spec plan/release/features/spec-show-rib-14-bgp-example-rename.md` (exit 0) and `./bin/le-show-rib/le doc check all`: Source anchors check passed, YANG/handler contract validated 574 commands, and all 3189 digest anchors resolved (only 2 sandbox EPERM stats on external `../wiki` and `../gh-pages`) | Yes |
