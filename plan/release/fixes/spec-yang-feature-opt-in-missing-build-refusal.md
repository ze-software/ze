# Spec: yang feature opt in missing build refusal

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | A build without BFD or LDP still carries the settings their clients use to ask for them: OSPF `ldp-sync` is accepted and holds the link at maximum cost for ever, and the BFD opt-ins are refused only by a commit check, in three client grammars that differ. The grammar change is made before the first release, while no saved config has to be converted. |
| Scope | config |
| Depends | `spec-bgp-live-receive-binding-and-bfd-keep-session`, closed 2026-10-13 (it edits the BGP `connection bfd` readers and the BFD client commit refusal; this spec moves the schema those readers read, so it lands after that spec closes) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Topic | Decision |
|-------|----------|
| BGP BFD leaves (`strict`, `hold-down`, `hold-time`) | Move them together with BGP BFD into BFD's compound-gated augment (`ze_bgp && ze_bfd`). |
| BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes | Standardize all BFD clients on the BGP form `bfd { profile <name>; }`, replacing OSPF's inline timer leaves (`min-tx`, `min-rx`, `multiplier`) and static's `bfd-profile <name>`. |

## Task

Make V-1..V-4 settings belong to their implementing feature and refuse them in builds lacking that feature. Keep the closed BGP-live-receive/BFD prerequisite from the original Depends row. This owns absent-schema admission, while spec-plugin-optional-dependency-refusal owns runtime dependency refusal when schema is present; neither is a substitute for the other.

This ownership split preserves the original obligations and evidence. Migration alone neither admits implementation nor closes any criterion; original owner pauses and dependency ordering still apply.

The four violations, from the audit kept in the engineering sibling:

| # | Setting | Declared today by | Owner |
|---|---------|-------------------|-------|
| V-1 | `bgp peer <p> connection bfd`, and the same container under `bgp group <g> connection` and `bgp group <g> peer <p> connection` | the BGP module (`ze_bgp`) | BFD (`ze_bfd`) |
| V-2 | OSPFv2 and OSPFv3 interface `bfd`, with inline timers | the OSPF module (`ze_ospf`) | BFD (`ze_bfd`) |
| V-3 | static `next hop <address> bfd-profile` | the static module (always linked) | BFD (`ze_bfd`) |
| V-4 | OSPFv2 and OSPFv3 interface `ldp-sync` | the OSPF module (`ze_ospf`) | LDP (`ze_ldp`) |

The work has three parts. The BFD and LDP modules declare these settings on the client trees, in packages a build carries only with both features. The three BFD clients take one grammar, the owner decision of 2026-11-24. A build without the owner refuses the setting at parse, and the refusal names the build tag that adds it.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/plugin/feature-gates.md` - "Dependent gates and dependent files", "Naming a plugin the build left out", "What stays ungated on purpose"
  → Constraint: a gated package inside another gate's tree gets the compound build constraint from its path; the manifest row stays one tag and one package.
  → Constraint: a binary cannot ask its registry about a plugin it was built without, so a refusal that names a build tag reads the generated table every build compiles.
  → Constraint: `config.KeywordHint` is the one writer of the unknown-keyword hint, for the brace parser, the list entry, the editor context and the set parser.
  → Decision: `bfd/api` and `bfd/packet` stay always-on. The Go readers of the clients do not move.
- [ ] `docs/architecture/config/yang-config-design.md` - module loading, `augment`
  → Constraint: an augment names its target module, so the augmenting package links the target's schema package. A BFD package that augments BGP is built only with both tags.
- [ ] `ai/rules/config.md`
  → Constraint: an unknown key fails at every level with the closest valid key suggested. Every config node declares a `ze:help` and a `description` that differ.
- [ ] `ai/rules/user-facing-errors.md`
  → Constraint: a refusal says what is wrong, why, and the fix on its last line.
- [ ] `ai/META-DECISIONS.md` - "Ze is pre-release"
  → Constraint: a change to the YANG converts, in the same work, every config, `.ci` body, fixture, interop scenario and page the repository carries. No conversion code is written before the first stable release.

### RFC Summaries (references only, no protocol change)
- [ ] `standards/rfc/short/rfc5443.md` - LDP-IGP synchronization
  → Constraint: Section 2: the IGP advertises maximum cost while LDP is not operational. A build without LDP can never end that state.
- [ ] `standards/rfc/short/rfc5881.md` - single-hop BFD
  → Constraint: Section 3: a single-hop session is not passive on both ends. The profile check an OSPF interface gains refuses a passive profile, as the static check does.

**Key insights:**
- BGP `connection bfd` and OSPF `ldp-sync` keep their paths, leaves and defaults. Only the declaring module changes, so their readers and every config that sets them stay as they are.
- OSPF `bfd` and static `bfd-profile` change grammar. Their readers, and every config in the repository that sets them, change in the same work.
- The refusal the Task asks for already exists for a compiled-out config root. This spec extends that mechanism to a node added below another module's tree.

## Current Behavior (MANDATORY)

Observed at HEAD `0bc7b283b8`.

**Source files read:**
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - grouping `peer-fields` declares the presence container `bfd` under `connection`, with `enabled` (default true), `mode`, `profile` (a `ze:reference` to `bfd-profile`), `min-ttl`, `interface`, `strict`, `hold-down`, `hold-time`. `peer-fields` is used at three paths inside grouping `bgp-instance-config`, which is instantiated at both `/bgp:bgp` and `/network-instance:network/network-instance:instance/bgp:bgp` (six `connection` paths total).
- [ ] `internal/plugins/ospf/yang/ze-ospf-conf.yang` - groupings `ospf-interface-bfd` (`enabled` default false, `min-tx`, `min-rx`, `multiplier`) and `ospf-interface-ldp-sync` (`enabled`, `holddown`) are used by the OSPFv2 interface list and `grouping ospf-af-topology` (used by five OSPFv3 family containers) inside `grouping ospf-config`, which is instantiated at both `/ospf:ospf` and `/network-instance:network/network-instance:instance/ospf:ospf` (twelve interface paths total for both `bfd` and `ldp-sync`). The module imports no BFD or LDP module.
- [ ] `internal/plugins/static/yang/ze-static-conf.yang` - `grouping static-routes` declares `leaf bfd-profile` (a `ze:reference` to `bfd-profile`) on `route/action/forward/next/hop`, instantiated at three places: `/static:static/static:table`, `/rt:routing/rt:table/static:static`, and `/network-instance:network/network-instance:instance/static:static`.
- [ ] `internal/component/bfd/api/opt_in_check.go` - `CheckOptIns` refuses a candidate in which a client opts into BFD while the `bfd` section does not run it. With no checker registered, which is the case in a build without `ze_bfd`, the reason is "this build has no BFD plugin".
- [ ] `internal/component/bgp/reactor/peer_bfd.go` - `checkPeerBFDOptIns` hands every peer whose `bfd` container is present and enabled to `CheckOptIns`.
- [ ] `internal/component/bgp/reactor/config.go` - the peer reader takes `bfd` from the `connection` map by key.
- [ ] `internal/plugins/ospf/config.go` - `parseInterfaceBFD` reads `enabled` and the three timers, with OSPF defaults of 50 ms, 50 ms and 3. `parseInterface` reads `ldp-sync`.
- [ ] `internal/plugins/ospf/bfd_client.go` - `bfdRequestForNeighbor` and `bfdRequestForNeighborInVRF` (plus `bfdRequestForNeighborV6InVRF` in `bfd_client_v6.go`) put the three timers in the session request and name no profile. `checkBFDOptIns` and `checkBFDOptInsWithPath` hand every enabled interface (default and named instances) to `CheckOptIns`. OSPF runs no profile check.
- [ ] `internal/plugins/ospf/instance_config.go` - `refuseInstanceInterfaceFeatures` refuses `ldp-sync` inside named network instances (`network instance <name> ospf ...`) with an operator error naming the delete path.
- [ ] `internal/plugins/ospf/ldp_sync.go` - the state machine learns of LDP only from bus events. Its header states that with no LDP events an `ldp-sync` interface never leaves the not-synchronized state.
- [ ] `internal/plugins/static/config.go` - `parseNextHop` reads `bfd-profile` as a string; `parseInterfaceNextHop` rejects `bfd-profile` on interface-only next hops.
- [ ] `internal/plugins/static/instance.go` - `refuseInstanceBFD` refuses a next hop carrying `bfd-profile` in a named network instance (`network instance <name> static ...`), because `setupBFDLocked` opens sessions in the default instance only.
- [ ] `internal/plugins/static/register.go` - `checkBFDProfiles` treats a non-empty profile name as the opt-in, then runs `CheckOptIns` and `CheckProfile`.
- [ ] `internal/component/config/compiled_out_root.go` - `KeywordHint` asks `registry.GatedConfigRootRequirements` for the keyword's path and, when a gated plugin owns it, writes the plugin line and the `fix:` line naming the build tags.
- [ ] `internal/component/plugin/registry/gated_plugins.go` - `GatedConfigRootRequirements` answers for a root and for every root below it, from the generated map of config roots.
- [ ] `internal/le/plugin/gatedtable/gatedtable.go` - `Derive` builds the table from the committed registrations and the gate manifest. A row carries the plugin name, its source directory, its tags, its config roots and its data plane.
- [ ] `cmd/ze/hub/build_tag_bfd_absent_test.go` - `TestBuildTag_BFD_AbsentRejectsBFDConfig`, built only without `ze_bfd`, parses a config with the build's schema and expects the unknown-field refusal.

**What a build without the owner does today:**

| Setting | Build | Today |
|---------|-------|-------|
| BGP `connection bfd`, OSPF `bfd { enabled true }`, static `bfd-profile` | without `ze_bfd` | The schema accepts it. Commit, reload, start and `ze config validate` then refuse it through `CheckOptIns`: "bfd: this build has no BFD plugin, so no client may opt into BFD; remove the bfd opt-in of ... first" (commit `b3cfb912d0`). The message names no build tag. |
| OSPF `ldp-sync { enabled true }` | `ze_ospf` without `ze_ldp` | Accepted. The interface stays at maximum cost, or its transit link stays withheld, for ever. No refusal and no declared need exist: OSPF's registration names LDP nowhere. |

**Behavior to preserve:**
- Every path, leaf, type, default and help text of BGP `connection bfd` (all six paths across default and named network instances) and of OSPF `ldp-sync` (all twelve interface paths across default and named network instances), in a full build.
- The Go readers of BGP `connection bfd` and OSPF `ldp-sync` (including `refuseInstanceInterfaceFeatures` refusing `ldp-sync` in named instances), and the commit checks `CheckOptIns` and `CheckProfile`, including the fail-closed answer of `CheckOptIns` when no checker is registered.
- The named-instance static BFD refusal in `refuseInstanceBFD`: BFD's static augment attaches `bfd` to all three `hop` paths (`/static:static/static:table/...`, `/rt:routing/rt:table/static:static/...`, and `/network-instance:network/network-instance:instance/static:static/...`), matching today's `grouping static-routes` placement so `refuseInstanceBFD` still runs on a `bfd` block in a named instance until `spec-vrf-4d-bfd` Phase 5 lifts `refuseInstanceBFD` and wires the instance into `setupBFDLocked`.
- The doctor check `doctor-ospf-bfd-plugin-absent`: a forked OSPF plugin still finds no BFD service.
- The `bfd-profile` field of the `show rib static` answer. It is command output, not config.
- The closest-key hint for a keyword no build of Ze knows.

**Behavior to change:**
- OSPF interface `bfd` drops `min-tx`, `min-rx` and `multiplier`, gains `profile`, and becomes a presence container whose `enabled` defaults to true, across all twelve interface paths (OSPFv2 and the five OSPFv3 family containers under both `/ospf:ospf` and `/network-instance:network/network-instance:instance/ospf:ospf`).
- Static `bfd-profile <name>` becomes `bfd { profile <name>; }` on all three next-hop paths (`static/table`, `routing/table/*/static`, and `network/instance/*/static`).
- In a build without `ze_bfd` the `bfd` client containers do not exist on any BGP, OSPF, or static path. In a build without `ze_ldp` OSPF `ldp-sync` does not exist on any OSPF path. Each is refused at parse, naming the tag.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| A feature module adds nodes to its host's tree by `augment` | `internal/component/bgp/plugins/gr/yang/ze-graceful-restart.yang`, six `augment` statements on the `peer-fields` paths (three under `/bgp:bgp` and three under `/network-instance:network/network-instance:instance/bgp:bgp`) | The graceful-restart plugin declares its capability container on the BGP tree (default and network instances), and the BGP reader finds it at the same paths | Extends: the BFD and LDP modules attach their client settings the same way, reusing one shared grouping per client setting and writing one `augment` per place the client's grouping is instantiated |
| Compound build constraint from path nesting | `docs/architecture/plugin/feature-gates.md`, "Dependent gates and dependent files"; `all_ze_radius_ze_l2tp.go` | A package listed under one tag and nested in another gate's tree is linked only when both tags are set | Extends: each client package nests under its owner (BFD or LDP) and is listed under the client's tag |
| Unknown-keyword hint that names the build tag | `internal/component/config/compiled_out_root.go` `KeywordHint`; `registry.GatedConfigRootRequirements`; the generated table | A keyword that a compiled-out plugin's config root holds is refused with the plugin line and a `fix:` line naming the tags. A path through a list entry matches nothing | Extends: the table also carries the nodes a gated module adds to another module's tree, and the hint answers for them |
| Generated table of gated plugins | `internal/le/plugin/gatedtable` `Derive`; `./le plugin gated-table update` and `check` | Derives plugin names, tags, config roots and data planes from the committed tree. No row is written by hand | Extends: it derives the added nodes from the committed modules' `augment` statements |
| `ConfigNeed`: a setting that needs a provider | `docs/architecture/plugin/feature-gates.md`, "Refusing a setting whose provider is compiled out" | Refuses, at validate, commit and boot, a setting whose provider is not in the build, and pulls the provider where it is | Does not apply: it keeps the node in the client's module, which the owner's rule forbids, and the Task rules it out as a substitute. Recorded under Alternatives set aside |
| BFD opt-in commit check | `internal/component/bfd/api/opt_in_check.go` `CheckOptIns` | Refuses a client opt-in while the `bfd` section is absent or disabled, and in a build with no BFD plugin | Extends in use only: OSPF and static keep calling it with the new readers. Its text does not change |
| BFD profile commit check and reference | `internal/component/bfd/api/profile_check.go` `CheckProfile`; `ze:reference "bfd-profile"` | BGP and static refuse a profile name no profile defines, and the editor completes the names | Extends: the OSPF interface gains the same check and the same reference |
| Retired-keyword table | `internal/component/config/retired.go` `retiredKeywords` | Names the replacement of a keyword Ze no longer accepts | Does not apply: it is a central table in config code, and a row naming a plugin's leaf is what `ai/META-DECISIONS.md` ("Ze is a modular engine") forbids. Put to Thomas as C-2 |
| Reduced-tag tests | `cmd/ze/hub/build_tag_bfd_absent_test.go`, `build_tag_ldp_absent_test.go` | Tests built only without a tag parse a config with that build's schema | Extends: the new absence tests take this shape |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/feature-gates.md` | Dependent gates and dependent files | `internal/component/plugin/registry` | "a segment-aligned path-prefix of the import) and emits a compound constraint" | agrees | Each client package relies on this derivation for its two-tag constraint and adds no manifest column |
| `docs/architecture/plugin/feature-gates.md` | Refusing a root whose plugin is compiled out | `internal/component/plugin/registry` | "writes the hint for every unknown-keyword refusal" | agrees | The design extends that one writer and its table. The section's last sentence, that a path through a list entry matches no root, is rewritten by this work to describe added nodes |
| `docs/architecture/plugin/feature-gates.md` | What stays ungated on purpose | `internal/component/plugin/registry` | "that contract package stays off the manifest and always-on" | agrees | `bfd/api` and `bfd/packet` stay always-on; only schema packages are added under gates |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | No ExaBGP gate changes; the new BFD and LDP client packages use path-nested compound constraints under the same manifest machinery |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able: it lives in `feature-gates.txt`" | agrees | `ze_bfd`, `ze_bgp`, `ze_ospf`, and `ze_ldp` stay default-on and compile-out-able in `feature-gates.txt`; operator guides document stripped-build behavior without prescribing rebuild flags for standard builds |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | The change adds no engine operation |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | No event delivery path changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | The design adds no dependency edge; BFD and LDP load from their own roots as today |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant and no bus profile is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer" | agrees | No pipe operation changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Graceful-restart storage is not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No answer layout changes; the `show rib static` answer keeps its fields |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP show command path changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and" | agrees | The BFD and LDP opt-ins stay config statements; no command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No interface command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | No operational command data shape changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Server-side indexed narrowing uses" | agrees | No pipe operator changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally. Ze uses horizontal columns when they fit" | agrees | No table rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | No show command row layout changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP peer-row output field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | No BGP route row payload changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "declares one default selector" | agrees | No default command selector changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names a view that command registers" | agrees | No view-word rewrite changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite" | agrees | No command dispatcher leftover-word changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the type of the key's value, and has its default key" | agrees | No `limit` key typing changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the address-family registry lookup with no shorthand expansion" | agrees | No address-family filter check changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No retired command spelling or backward-compatibility aliases added; C-2 keeps config free of retired-keyword rows too |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No command views or child commands added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | No configured-object shadowing rules changed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | No `show bgp rib` or `show rib` selector changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | No pipe pre/post-processing ordering changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | No `show bgp peer` command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | No `show bgp peer` payload changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP summary view changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "Every peer row of `show bgp peer` and every compact row of" | agrees | No BGP summary state cell or received-count changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No BGP peer history changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | No operational JSON keys or CLI table headings changed; `show rib static` keeps its kebab-case `bfd-profile` output field |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default key is `name`." | agrees | No `show bgp peer` default key changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "matching one remote IPv4 or IPv6 address. A peer must match every limit on the line." | agrees | No `show bgp peer` IP filter changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No `show bgp peer` ASN filter changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name` selects a configured name only." | agrees | No `show bgp peer` selector changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | No BGP commit announcement changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | The new and edited modules are YANG inputs of the cache, which the build regenerates; nothing bypasses the hash |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | The spec adds `.yang` sources only and tracks no generated schema file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | No key handling changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | Directly implemented: BFD and LDP declare V-1..V-4 via compound-gated augments, and client modules drop them |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD" | agrees | Directly implemented in Phase 2 (V-1) under `ze_bgp && ze_bfd` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP form" | agrees | Directly implemented in Phase 3 (V-2, V-3), replacing OSPF inline timers and static `bfd-profile` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No config editor session adoption changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)." | agrees | No session adoption identity changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission, the one typing the same changes needs" | agrees | No adoption authorization changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No adoption scoping changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | No config editor session verb changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source-list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard or firewall source-list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No address-group commit validation changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | No address-list `none` keyword changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted" | agrees | No blocking-rule `[ none ]` changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Only a group holding nothing at all is refused in a blocking rule." | agrees | No address-group blocking-rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | No `@name` policy-group changes; BFD profiles remain `ze:reference "bfd-profile"` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | No address-group leaf name changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | No empty address-group list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | No policy group naming changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s family is refused even beside usable literals" | agrees | No address-group family validation changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | No service ACL matching changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | No service ACL tie-breaking changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | No confirmed-commit lockout guard changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | No `policy` root startup pruning changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks before setting any expansion limit" | agrees | No IPsec bypass or discard policy changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | No address-group membership source changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | No address-group URL changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | No address-group inversion changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. Refuse inversion on an empty placeholder" | agrees | No address-group inversion validation changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic`" | agrees | No dynamic address-group inversion changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group`" | agrees | No policy address-pair-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | No external address-group source changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | No firewall pair-group or external source changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | Shared BFD client leaves (`enabled`, `profile`) and OSPF `ldp-sync` are factored into reusable groupings reached through YANG `import` and `uses` rather than duplicated across target paths |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, and `key-chain` for IS-IS and OSPF" | agrees | No `tcp-mss` or `key-chain` leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address of its packets" | agrees | No outbound server `source-address` changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on each server, not once for the service" | agrees | No per-server `source-address` changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server. It contacts no outside service, a DNS or whois server for example" | agrees | No external server defaults or completion entries added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | No IPsec peer `local-address` changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers (Google, Cloudflare and others) and the known whois servers" | agrees | No DNS or whois completion changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | No `source-address listener` or `source-listener` changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | No `policy` root startup rescue changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | The printer is unchanged. A next hop that holds a `bfd` block has something beneath it, so it prints as a block, where one with a `bfd-profile` leaf printed its leaf |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No grouped-list rule changes; the fold fixtures that name `bfd-profile` are converted |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | The unknown-keyword refusal is a parse error on the keyword's own line, not a validation hint on a context header |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No list key handling changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | No `ze config edit -f` storage checks change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | No `connection md5` leaf changes; `connection bfd` moves as a sibling container |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | No dynamic-group overlap validation changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | No watchdog route startup handling changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | No firewall node or annotation changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No next-hop setting changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No policy node changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into" | agrees | No filter chain member changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No export chain behavior changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in" | agrees | No policy statement changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Static route next hops keep their address; only the BFD setting beside it changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | The design inserts nothing on the operator's behalf |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes" | agrees | The design adds no start-time refusal of a service. A keyword the build does not know is a config that does not parse, refused by the same path as any unknown key, and the three clients are essential services under the row of 2026-11-29 |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No data-plane mismatch handling changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | BGP, OSPF and static routes hold the boot today and still do; today a config opting into BFD in a build without it is already refused at start by `CheckOptIns` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | No mandatory-plugin declarations change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No mandatory value or management-plane declaration changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Existing plugin failure handling is preserved unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | No reactor locking changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | No BGP reactor locking or peer-write command changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | The BGP peer reader and its failure reporting are unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | Peer reload behavior is unchanged; the `bfd` container reaches the reader at the same path |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No firewall node changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | LDP's label path is unchanged; only the declaring module of OSPF `ldp-sync` moves |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No authorization profile changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | No BGP prefix-list or address-group changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | No BGP router-id collision handling changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route (`policy route`) left out" | agrees | No policy-route startup rescue changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "When startup refuses the configuration text itself" | agrees | A stripped build without `ze_bfd` or `ze_ldp` refuses the removed keyword at parse, which flows through the unchanged startup rescue path |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | The converted scenarios keep their capability declarations |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | No ExaBGP comparison changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | No VPN helper changes |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "fib-kernel itself rewrites each protected kernel route" | agrees | Fast reroute is not touched |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "Fast-reroute metrics are split by layer" | agrees | No metric changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass node changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | No web authentication changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No web API changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | No dispatch changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | No login flow changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No `auth-mode` leaf changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No listener rule changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No listener rule changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | No storage key changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | The opt-ins imply nothing, so `| implied` shows nothing new |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | No bus list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant" | agrees | No bus list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No bus list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No role is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | The opt-ins are written by the operator and add no registered default |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | No API listener authentication changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | The node BFD adds to a BGP peer is a liveness setting; it sets nothing about the RIB or route distribution |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | No BGP ADD-PATH origin rail changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | No bus dissemination graph compilation changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No API config session delta-commit changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | No managed listener changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits from the device" | agrees | No fleet editing changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode, never its run loop" | agrees | Offline validation parses with the build's schema as before, so the unknown-keyword refusal is the same offline and at boot |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | The BFD and LDP client augments attach to the single VRF-aware plugin schemas (including network-instance paths where the client grouping is instantiated) and spawn no per-VRF processes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The approved Fleet reload design shares" | agrees | No certificate selection changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | No certificate handling changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No listener changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks without the operator writing a" | agrees | The hint reads plugin names and tags from the generated table; config code names no plugin, feature or path |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that has never connected" | agrees | No fleet alarm changes |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR: the two-digit ISO 8601 week-numbering year" | agrees | No release naming changes |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "R in YY.WW.DR is the build's number within its UTC day" | agrees | No build-number rules change |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only" | agrees | No update path changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No route refusal accounting changes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release." | agrees | No documentation release path or website build layout changes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence." | agrees | Public page updates keep feature declarations concise and put operator syntax in the guides |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | Converted guide and website examples follow the new schema so rendered-example validation passes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-14 | "For Codex CLI, use the in-process adapter and verified reads." | agrees | No hook adapter changes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | `gatedtable` reads committed source snapshots and YANG files rather than loading Ze in-process |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "`le` hands the building of an appliance image to `ze-host`." | agrees | `gatedtable` uses only the YANG compiler and source reader toolbox kept in `le` and touches no image builder |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | No operational command path changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | Neither configuration path is touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable, precedence is strictly: (1) command-line option, (2) environment variable, (3) configuration" | agrees | No environment variable or CLI flag precedence changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration blocks rather than being placed under `environment { ... }`" | agrees | The BFD and LDP client settings remain under their protocol trees and add no `environment` leaf |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the first 2026-12-24 row above is superseded: precedence is strictly" | agrees | No env/CLI precedence or overlap logging changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable (with its automatic matching command-line option under `CLI > env` precedence, beside existing `ze.config.dir`)" | agrees | No bootstrap config-file variable changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | No syslog or log-buffer configuration changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under `system { log { ... } }`" | agrees | No logging configuration or subsystem name changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "`system { log { syslog { ... } } }` supports multiple syslog hosts" | agrees | No syslog host configuration changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit compile" | agrees | No RIB address family or external-plugin RIB decoding changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing priority order." | agrees | No startup ordering changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | No RIB-distance ordering changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming." | agrees | No SSH or VPP firewall startup changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | No protocol stagger changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | Configuration apply order is unchanged; moving the client YANG nodes does not alter apply sequence |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | BGP apply ordering is unchanged |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now" | agrees | No IKE plugin placement changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration: the check is the type of the command's key" | agrees | No operational `limit` key or completer changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | No DNS resolver or `resolv.conf` behavior changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS" | agrees | No CLI DNS resolution changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | No CLI DNS configuration file changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address group" | agrees | No address-group or firewall domain-group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | No address-group statestore changes |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | No MCP authentication changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | No route-flap dampening changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No BGP interface-event re-advertisement changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No candidate-family re-advertisement changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | No peer link-scope publication changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused." | agrees | No BGP local-address removal check changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established session." | agrees | No BGP dormant-peer lifecycle changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | No RADIUS or TACACS+ server health changes |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on, one or several" | agrees | No image-server listener changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version, unless an environment variable set in the shell" | agrees | No launcher version-selection changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher." | agrees | No systemd unit changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other." | agrees | No version install or uninstall changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No version command changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | No release tarball or installer script changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run. It runs as the ze user" | agrees | No privilege or service-user changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone: the VPP folder beside ze" | agrees | No VPP packaging changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No kernel-module systemd pre-step changes |
| `standards/rfc/short/rfc5443.md` | Compliance Checklist | derived governing standard (`internal/plugins/ospf`, `internal/plugins/ldp`) | "[RFC5443-2-2] [MUST] In the case of OSPF, this cost is LSInfinity (16-bit value 0xFFFF), as proposed in [RFC3137]. (§2)" | agrees | Moving `ldp-sync` into an LDP-owned augment prevents a build without `ze_ldp` from accepting `ldp-sync` and leaving a link at maximum cost forever while preserving RFC 5443 behavior in builds with LDP |
| `standards/rfc/short/rfc5881.md` | Compliance Checklist | derived governing standard (`internal/component/bfd`) | "[RFC5881-6-1] [MUST] Implementations MUST ensure that all BFD Control packets are transmitted over the one-hop path being protected by BFD. (§6)" | agrees | OSPF and static BFD sessions remain single-hop and both clients refuse passive BFD profiles through `CheckProfile` under the unified `bfd { profile <name>; }` grammar |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | derived governing standard (`internal/component/config`) | "[RFC7950-7.17-1] [MUST] The target node MUST be either a container, list, choice, case, input, output, or notification node." | agrees | Each BFD-owned and LDP-owned module augments container or list targets on the BGP, OSPF, and static trees using absolute schema-node identifiers and adds no mandatory configuration nodes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config text, or `set` lines, parsed against the schema of the modules the binary links.

### Transformation Path
1. Each schema package registers its modules at `init()`. A client package of BFD or LDP is linked only when both its tags are set.
2. The schema build resolves each `augment` against its target, so the added container sits at the client's path.
3. The parser builds the tree. A keyword the schema does not hold is refused, and `KeywordHint` writes the hint: for a node the generated table lists as added by a compiled-out module, the plugin line and the `fix:` line naming its tags.
4. The client plugin receives its root as today and reads the container at the same path: BGP unchanged, OSPF reading `enabled` and `profile`, static reading the `bfd` container.
5. At commit, each client hands its opt-ins to `CheckOptIns` and its profile names to `CheckProfile`.
6. At session start, OSPF and static name the profile in the BFD session request, as BGP does.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| YANG module to YANG module | `import` plus `augment`; the generated registration links the target's package | Yes (`internal/component/bfd/client/{bgp,ospf,static}/yang/ze-bfd-*-conf.yang`, `internal/plugins/ldp/client/ospf/yang/ze-ldp-ospf-conf.yang`, verified by `TestClientSettingsDeclaredByTheirOwner` and `TestYANGImportsFollowGoImports`) |
| Build tags | one manifest row per client package, compound constraint from path nesting | Yes (`feature-gates.txt`, generated `all_ze_bgp_ze_bfd.go`, `all_ze_ospf_ze_bfd.go`, `all_ze_ospf_ze_ldp.go`, `all_ze_bfd.go`, verified by `./le plugin imports check` and `TestFeatureGatedModulesEnumerated`) |
| Generator to binary | the generated table, compiled into every build | Yes (`internal/le/plugin/gatedtable/added_nodes.go`, `internal/component/plugin/registry/gated_plugins_gen.go`, verified by `./le plugin gated-table check` and `TestGatedTableDerivesAddedNodes`) |
| Config to client plugin | the JSON map of the client's root, same paths | Yes (BGP and OSPF `ldp-sync` readers unchanged; OSPF `parseInterfaceBFD` and static `parseNextHop` read the unified `bfd` container) |
| Client to BFD | `bfd/api` seam: `CheckOptIns`, `CheckProfile`, the session request | Yes (`internal/plugins/ospf/bfd_client.go`, `internal/plugins/static/register.go`, `internal/component/bgp/reactor/peer_bfd.go`) |

### Changed-Wire Census

**Search evidence:** `git grep -l` at HEAD `0bc7b283b8` for `bfd-profile`, `git grep -lE "(^|[^-])min-(tx|rx)"` for inline OSPF BFD timers, and `git grep -l` for `ldp-sync`, across all tracked files outside `plan/`, `standards/`, `vendor/`, `third_party/`, and `*compiled.go`. Positive control: the known readers `internal/plugins/static/config.go`, `internal/plugins/static/instance.go`, `internal/plugins/ospf/config.go`, `internal/plugins/ospf/bfd_client.go`, and `internal/plugins/ospf/instance_config.go` are all in the results. Separate `grep -n` verified the lines of each new Go test, `.ci`, and demo hit (`test/parse/ni-static-refused.ci`, `test/plugin/ni-bfd-clients.ci`, `demos/terminal/topics/ospf/3-bfd.conf`, `internal/component/plugin/all/positional_list_order_test.go`, `internal/component/config/infra/interface_use_coverage_test.go`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| static next-hop BFD setting | writer | `test/parse/static-bfd-*.ci`, `test/parse/reference-static-bfd-profile-missing.ci`, `test/parse/ni-static-refused.ci`, `test/plugin/static-bfd-profile-undefined-boot.ci`, `test/reload/static-bfd-*.ci` (including `static-bfd-shared-session-widens.ci`), `test/editor/completion/value-static-bfd-profile.et` | found by `git grep` for `bfd-profile`; `ni-static-refused.ci` lines verified | Convert to `bfd { profile <name>; }`; each test keeps its assertion (including `ni-static-refused.ci` checking the refused `bfd` path) |
| static next-hop BFD setting | writer | `internal/test/fixture/misc_fixture_shellports.go`, `plugin_fixture_03.go`; `internal/component/config/serialize_edge_fold_test.go`; `internal/component/plugin/all/positional_list_order_test.go` (`staticHopSlots`); `internal/component/config/infra/interface_use_coverage_test.go` (`"bfd-profile"` leaf-name entry); `internal/plugins/static/bfd_profile_commit_test.go`, `config_test.go`, `config_table_test.go` (`TestRejectBFDOnInterfaceOnly`), `instance_test.go` (`TestStaticInstanceBFDProfileRefused`) | found by `git grep`; `instance_test.go`, `config_table_test.go`, `positional_list_order_test.go` read | Convert the config text, JSON fixtures, slot order expectation (`staticHopSlots`), and coverage map entry to `bfd { profile <name>; }` |
| static next-hop BFD setting | writer | `docs/guide/static-routes.md`, `docs/guide/bfd.md`, `docs/guide/network-instances.md`, `docs/architecture/static-routes.md`, `features/bfd-liveness-detection.md`, `features/configuration-reload.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/testing/interop.md`, `website/blog/posts/one-engine-any-plugin.md` and its two figures | found by `git grep` | Convert every example and sentence that writes the `bfd-profile` config leaf (`show rib static` output `bfd-profile` stays) |
| static next-hop BFD setting | writer | `internal/le/site/testdata/published-configuration.md`, `published-yang-config-tree.json`, `published-routes.txt` | found by `git grep` | Regenerate from the schema |
| static next-hop BFD setting | reader | `internal/plugins/static/config.go` (`parseNextHop`, `parseInterfaceNextHop`); `internal/plugins/static/instance.go` (`refuseInstanceBFD`); `internal/plugins/static/register.go` (`checkBFDProfiles`); `internal/plugins/static/inject.go` (`setupBFDLocked`) | read | Change: `parseNextHop` reads the `bfd` container (`enabled` default true + `profile`), opt-in is its own field; `parseInterfaceNextHop` rejects `bfd` on interface-only next hops; `refuseInstanceBFD` refuses a `bfd` container on a named-instance next hop (kept in place until `spec-vrf-4d-bfd` Phase 5 lifts `refuseInstanceBFD` and wires instance into `setupBFDLocked`) |
| static next-hop BFD setting | reader | an operator's saved config, outside the repository | none can exist before the first release | No conversion code (`ai/META-DECISIONS.md`, "Ze is pre-release") |
| OSPF interface BFD setting | writer | `test/ospf/ospf-bfd-config.ci`, `test/ospfv3/ospfv3-bfd-config.ci`, `test/parse/ospf-bfd-opt-in-no-bfd.ci`, `test/plugin/ni-bfd-clients.ci`, `test/interop/scenarios/ospf-bfd-frr/ze.conf`, `test/interop/scenarios/ospfv3-bfd-frr/ze.conf`, `demos/terminal/topics/ospf/3-bfd.conf` | found by `git grep`; `ni-bfd-clients.ci` and `3-bfd.conf` lines verified | Convert: inline `min-tx`/`min-rx`/`multiplier` move to a `bfd { profile }` entry named by `bfd { profile <name>; }` |
| OSPF interface BFD setting | writer | `deploy/netlab/ze/ze.j2` (Jinja template) and `deploy/netlab/golden/r1.conf`, `r2.conf` | found by `git grep` (moved from `contrib/netlab/`) | Convert the template to name the generated `bfd` profile on the OSPF interface, and regenerate the golden files |
| OSPF interface BFD setting | writer | `docs/guide/bfd.md`, `docs/guide/ospf.md`, `docs/architecture/ospf/bfd-client.md`, `website/use-cases/igp-edge/index.md`, `internal/plugins/ospf/config_bfd_test.go`, `internal/plugins/ospf/instance_config_test.go`, `internal/plugins/ospf/instance_phase3_test.go`, the `internal/le/site/testdata/published-*` files | found by `git grep`; `instance_config_test.go` and `instance_phase3_test.go` read | Convert tests/docs/use-case to `bfd { profile <name>; }`, update `bfdInterfaceConfig` fields in unit tests, and regenerate the published files |
| OSPF interface BFD setting | reader | `internal/plugins/ospf/config.go` (`parseInterfaceBFD`, `DefaultBFD*`); `internal/plugins/ospf/bfd_client.go` (`bfdRequestForNeighbor`, `bfdRequestForNeighborInVRF`, `checkBFDOptIns`, `checkBFDOptInsWithPath`); `internal/plugins/ospf/bfd_client_v6.go` (`bfdRequestForNeighborV6`, `bfdRequestForNeighborV6InVRF`); `internal/plugins/ospf/instance.go`, `iface/iface.go`, `neighbor/neighbor.go` (timer carry fields); `internal/plugins/ospf/doctor.go` (`bfdEnabledInterfaceCount`) | read (`config.go`, `bfd_client.go`) and found by `grep` (`bfd_client_v6.go`, `instance.go`, `iface.go`, `neighbor.go`) | Change: read `enabled` (default true on presence) and `profile`, pass `Profile` in the session request (default and VRF), drop inline timer fields/defaults, add `CheckProfile`; `bfdEnabledInterfaceCount` keeps reading the enabled flag |
| BGP `connection bfd` | writer | `test/reload/bgp-bfd-*.ci`, `test/parse/reference-bgp-bfd-profile-missing.ci`, `test/plugin/bgp-bfd-profile-undefined-boot.ci`, `test/editor/completion/value-bgp-bfd-profile.et`, `test/interop/scenarios/bgp-bfd-*/ze*.conf`, `test/interop/scenarios/ni-bgp-frr/ze.conf` | found by `git grep` | Preserve: same paths (all six across default and named instances), same leaves |
| BGP `connection bfd` | reader | `internal/component/bgp/reactor/config.go` (the `connection` map), `internal/component/bgp/config/peers.go`, `bfd_strict_doctor.go`, `config_findings_doctor.go`; `internal/le/interoplab/bgp/check_bfd_profile_edit.go` | read (first) and found by search (others) | Preserve: the key and its place do not change |
| OSPF `ldp-sync` | writer | `test/ospf/ospf-ldp-sync-*.ci`, `test/ospf/drain-request-shutdown-reactorless.ci`, `test/interop/scenarios/ospf-ldp-sync-frr/ze.conf`, `internal/test/fixture/routing_fixture.go`, `internal/plugins/ospf/instance_config_test.go`, `docs/architecture/ospf/ospf-ext-11-ldp-igp-sync.md` | found by `git grep`; `instance_config_test.go` read | Preserve: same paths (all twelve across default and named instances), same leaves |
| OSPF `ldp-sync` | reader | `internal/plugins/ospf/config.go` `parseInterface`; `internal/plugins/ospf/instance_config.go` `refuseInstanceInterfaceFeatures` | read | Preserve |

### Integration Points
- `internal/le/plugin/imports` - generates the group files; the new packages get their manifest rows.
- `internal/le/yang/glue` - already reads the tracked `.yang` sources of every schema package; the table generator takes the `augment` targets from the same sources.
- `internal/component/plugin/all/config_claims_test.go` `TestFeatureGatedModulesEnumerated` - lists gated modules; the new modules appear in it.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The schema build resolves the augment; readers take the same map |
| No unintended coupling (components stay isolated) | Yes | The client modules lose every mention of BFD and LDP; a client package imports the client's schema only under both tags |
| No duplicated functionality (extends existing, does not recreate) | Yes | Each node is deleted from the client module before its owner declares it (`ai/rules/no-layering.md`); the hint extends `KeywordHint` |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Schema and config parsing only |
| Registration over hardcoding, outbound | Yes | Each client package registers through its generated registration; the table is generated from the modules |
| Registration over hardcoding, inbound | Yes | Searched: `retiredKeywords` (not extended, C-2), `gatedConfigRoots` (generated), `register_debug.go` in the BGP schema package (lists `bfd` as a debug subsystem name, unrelated to the schema node). No list learns a name by hand |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The schema build resolves an augment whose target sits inside a `uses` of a grouping, at each path the grouping is used, and the client plugin receives the added container inside its own root | `ze-graceful-restart.yang` augments all six `peer-fields` paths today (three under `/bgp:bgp` and three under `/network-instance:network/network-instance:instance/bgp:bgp`) | The owner module needs another attachment shape | `TestClientSettingsDeclaredByTheirOwner` asserts all 6 BGP, 12 OSPF `bfd`, 12 OSPF `ldp-sync`, and 3 static `bfd` paths in full build (PASS) | confirmed |
| A-2 | `./le plugin imports update` emits the compound constraint for a schema-only package nested under BFD or LDP and listed under the client's tag, and the plain BFD tag for the static client package | `feature-gates.md`, "Dependent gates and dependent files" | The manifest needs another row form | Generated `all_ze_bgp_ze_bfd.go` (`ze_bfd && ze_bgp`), `all_ze_ospf_ze_bfd.go` (`ze_bfd && ze_ospf`), `all_ze_ospf_ze_ldp.go` (`ze_ldp && ze_ospf`), and `all_ze_bfd.go` (`ze_bfd`); `./le plugin imports check` OK | confirmed |
| A-3 | The table generator can read each `augment` target and the names of the nodes it adds from the committed modules | `internal/le/plugin/imports` already reads schema sources through `internal/le/yang/glue` | The added nodes are declared on the owner's registration and checked against the schema by a full-tag test | `internal/le/plugin/gatedtable/added_nodes.go` (`deriveAddedNodes`) derives every added node from committed `.yang` blobs; `TestGatedTableDerivesAddedNodes` and `./le plugin gated-table check` PASS | confirmed |
| A-4 | The tests built without `ze_bfd` or `ze_ldp` are run by an existing reduced-tag job | `build_tag_bfd_absent_test.go` exists and carries `!ze_bfd` | The owed command names the tag list by hand | `internal/le/verify/deps/verifydeps.go` runs bare `-tags ze_core` only (both BGP and OSPF absent); mixed client-present/owner-absent tests ran via explicit `./le job run` tag lists (`"ze_core ze_bgp ze_ospf"`, `"ze_core ze_ospf"`, `"ze_core ze_bfd"`); recorded in Mistake Log and Deviations | broken |
| A-5 | `./le config claims` and `./le config unread-leaves` accept a leaf declared by one package and read by another | not read | The check learns that the reader of an added node is the plugin that owns the target root | `internal/component/config/claims/schema.go` (`SchemaTree`) builds one merged tree across `ConfModuleNames()`, so augmented nodes are claimed by target roots; `TestRepositoryConfigsValidate` and `TestFeatureGatedModulesEnumerated` PASS | confirmed |
| A-6 | No config in the repository relies on the OSPF BFD default of 50 ms without writing a timer | not read | That scenario's detection time grows to the profile default; it names a profile | Every OSPF BFD carrier in the census (`test/ospf/ospf-bfd-config.ci`, `test/ospfv3/ospfv3-bfd-config.ci`, `test/interop/scenarios/ospf*-bfd-frr/ze.conf`, `deploy/netlab/`, `demos/terminal/topics/ospf/3-bfd.conf`) converted to an explicit named profile; all OSPF and FRR interop suites PASS | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A client package links BGP's schema into a build with BFD and without BGP | the dependency list of a `ze_bfd` build names `internal/component/bgp/yang` | AC-5 and its test |
| R-2 | An added node answers for a keyword above it, so `bgp` in a build without BGP names `ze_bfd` as an alternative | the hint for `bgp` lists two tags | Added nodes are looked up by exact path only; AC-18 |
| R-3 | A typo inside a list entry is answered as a compiled-out plugin | a misspelt leaf names a build tag | AC-18: only a listed path answers |
| R-4 | A moved node loses its help or its default under the augment | `?` on `connection bfd` differs | AC-10 |
| R-5 | An OSPF config with `bfd { }` and no `enabled` leaf, off today, turns BFD on | an OSPF `.ci` opens a session it did not open before | Every carrier is converted and read (A-6); the Before and after table states the change |
| R-6 | The static opt-in keeps testing the profile name, so `bfd { }` with no profile is silently not monitored | a static next hop with `bfd { }` shows no session | AC-15; the opt-in is its own field |
| R-7 | The usage baseline of `./le doc yang-contract` reports the moved nodes as removed | contract diff | Regenerate in the same commit |
| R-8 | Another session edits the same YANG modules | `git status` shows them modified | Commit whole files and name the concurrent edits (`ai/rules/git-safety.md`) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A full build refuses a config it accepted (a wrong augment path), or an OSPF or static config written in the old grammar is refused, which is intended |
| How is it reverted? | Commit revert, together with the converted configs |
| Who else touches this path? | `plan/post-release/engineering/spec-yang-feature-opt-ins-owned-by-feature.md` (V-5..V-8, the same modules and the manifest) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| config text `bgp peer ... connection bfd { profile p; }`, full build | → | BFD-owned module on the BGP tree, BGP peer reader | `test/parse/reference-bgp-bfd-profile-missing.ci` (existing) |
| config text OSPF interface `bfd { profile p; }`, full build | → | BFD-owned module on the OSPF tree, `parseInterfaceBFD`, `CheckProfile` | `test/parse/ospf-bfd-profile-undefined.ci` |
| config text static `next hop A bfd { profile p; }`, full build | → | BFD-owned module on the static tree, `parseNextHop`, `checkBFDProfiles` | `test/parse/static-bfd-profile-defined.ci` (converted) |
| config text OSPF interface `ldp-sync { enabled true; }`, full build | → | LDP-owned module on the OSPF tree, `parseInterface` | `test/ospf/ospf-ldp-sync-config.ci` (existing) |
| config text with a `bfd` client container, build without `ze_bfd` | → | parser, `KeywordHint`, generated table | `TestBuildTag_BFD_AbsentRefusesClientOptIns` |
| config text with OSPF `ldp-sync`, build with `ze_ospf` and without `ze_ldp` | → | parser, `KeywordHint`, generated table | `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync` |

## Acceptance Criteria

AC-1 to AC-7 and AC-10 keep the numbers of the original spec. AC-8, AC-9 and AC-11 to AC-13 belong to the engineering sibling. AC-14 onward are new here.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Full-tag build; every config in the repository that sets BGP `connection bfd` or OSPF `ldp-sync` | Each parses and validates as before, with the same dump text | All of them: these two settings keep their paths, leaves and defaults |
| AC-2 | The schema of a full-tag build | It holds `bfd` at all six BGP `connection` paths (three under `/bgp:bgp` and three under `/network-instance:network/network-instance:instance/bgp:bgp`), at all twelve OSPF interface paths (OSPFv2 and the five OSPFv3 family containers under both `/ospf:ospf` and `/network-instance:network/network-instance:instance/ospf:ospf`), and at all three static next-hop paths (`/static:static/static:table`, `/rt:routing/rt:table/static:static`, and `/network-instance:network/network-instance:instance/static:static`, matching today's `grouping static-routes` placement so `refuseInstanceBFD` still runs on an instance next hop until `spec-vrf-4d-bfd` Phase 5 lifts it), and `ldp-sync` at all twelve OSPF interface paths; the BGP, OSPF and static module sources declare no `bfd`, `bfd-profile` or `ldp-sync` node (this covers the original AC-7) | The word BFD in a client module's prose where it describes the client's own behavior; no node and no setting |
| AC-3 | Build with `ze_bgp`, without `ze_bfd`; config sets `bgp peer <p> connection bfd` | Parse refuses it, exit non-zero: the first line names `bfd` as unknown in `connection`, the next says a plugin this build was compiled without configures it, the last is the `fix:` line naming `ze_bfd` | The same config without the `bfd` block parses: the peer's other settings are BGP's own |
| AC-4 | Build without `ze_bfd`; config sets OSPF interface `bfd` (with `ze_ospf`), or static next-hop `bfd` | Each is refused with the same three lines, naming `bfd` and `ze_bfd` | The interface and the route without the `bfd` block parse: they need no BFD |
| AC-5 | Build with `ze_bfd`, without `ze_bgp` | The schema loads, a top-level `bfd { }` config parses, and the binary's dependencies name no BGP schema package | The static client package: static is in every build |
| AC-6 | Build with `ze_ospf`, without `ze_ldp`; config sets OSPF interface `ldp-sync` | Parse refuses it with the three lines, naming `ldp-sync` and `ze_ldp` | The interface without `ldp-sync` parses and keeps its configured cost |
| AC-10 | `?` and completion on BGP `connection bfd`, on each of its leaves, and on OSPF `ldp-sync` and its leaves, full build | Each shows the `ze:help` and the description it shows today | The descriptions of OSPF `bfd` and of the static setting are rewritten: their grammar changes |
| AC-14 | Full build; OSPF interface, v2 or v3, with `bfd { profile fast; }` and a `bfd` profile `fast` | The config commits, and the session request for a Full neighbor names profile `fast`, so the session runs the profile's timers | `bfd { }` with no profile commits and takes the BFD defaults; `bfd { enabled false; }` commits and opens no session, because the leaf suspends the client |
| AC-15 | Full build; static `next hop A bfd { profile p; }` with profile `p`, and another next hop with `bfd { }` | Both commit and each opens a single-hop session, the first with the profile's settings, the second with the BFD defaults; a session going down removes that next hop from the route | A next hop with no `bfd` block is not monitored: the operator did not ask |
| AC-16 | Full build; an OSPF interface or a static next hop names a profile no `bfd` profile defines | Commit, reload and `ze config validate` refuse it, naming the profiles that exist; the editor completes the names | A defined profile commits. A passive profile is refused on both, since both sessions are single-hop |
| AC-17 | Full build; the `enabled` and `profile` leaves of the three clients | Each client declares both, with the same type, the same default (`enabled` true) and the same `bfd-profile` reference | BGP's `mode`, `min-ttl`, `interface`, `strict`, `hold-down` and `hold-time`: they are BGP's use of BFD and stay on the BGP path only |
| AC-18 | Build without `ze_bfd`; a misspelt leaf inside a list entry, such as `bgp peer <p> connection bfdd`; and the lookup of the keyword `bgp` | The misspelt leaf gets the closest-key hint and names no tag; the lookup of `bgp` answers the tags it answers today | A keyword the table lists at that exact path is the only one answered as compiled out |
| AC-19 | Full build; OSPF interface `bfd { min-tx 100; }`, and static `next hop A bfd-profile p` | Each is refused at parse as an unknown field, naming the keyword; `bfd-profile` carries the closest-key hint `bfd` | None: one grammar is accepted, and nothing in the repository writes the old one |
| AC-20 | The repository after the change | Every config, `.ci` and `.et` body, fixture, interop scenario, template, page and published file the census lists writes the new grammar, and the suites that run them pass | Pages under `plan/` and the dated summaries under `plan/learned/`: records are not rewritten |
| AC-21 | `docs/architecture/plugin/feature-gates.md` after the change | "Refusing a root whose plugin is compiled out" states that a node a gated module adds to another module's tree is answered at its exact path, with the BFD example, and names the client packages under "Dependent gates and dependent files" | The sibling spec's AC-13 still owns the general authoring rule |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | An operator of a full build protects an OSPF adjacency with BFD profile `fast` | config → schema (BFD-owned node) → OSPF reader → `CheckProfile` → session request | `test/ospf/ospf-bfd-config.ci`, `test/interop/scenarios/ospf-bfd-frr` |
| 2 | An operator of a full build monitors a static next hop | config → schema → static reader → `checkBFDProfiles` → session | `test/reload/static-bfd-profile-reload-accepted.ci` (converted) |
| 3 | A builder of an image without BFD loads a config that asks for it | config → parser → `KeywordHint` → refusal naming `ze_bfd` | `TestBuildTag_BFD_AbsentRefusesClientOptIns` |
| 4 | A builder of an image with OSPF and without LDP loads `ldp-sync` | config → parser → `KeywordHint` → refusal naming `ze_ldp` | `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestBuildTag_BFD_AbsentRefusesClientOptIns` (`cmd/ze/hub`, built without `ze_bfd`) | AC-3, AC-4: each client config is refused with the three lines; the same config without the block parses | |
| `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync` (`cmd/ze/hub`, built with `ze_ospf`, without `ze_ldp`) | AC-6 | |
| `TestBuildTag_BFD_WithoutBGPLinksNoBGPSchema` (`cmd/ze/hub`) | AC-5 | |
| `TestClientSettingsDeclaredByTheirOwner` (`internal/component/plugin/all`, full tags) | AC-2: every path exists; the client module sources hold no such node | |
| `TestBFDClientLeavesAgree` (`internal/component/plugin/all`) | AC-17 | |
| `TestMovedNodesKeepHelp` (`internal/component/plugin/all`) | AC-10 | |
| `TestGatedAddedNodeAnswersOnlyItsOwnPath` (`internal/component/plugin/registry`) | AC-18: exact path only; `bgp` unchanged | |
| `TestKeywordHintNamesTagOfAddedNode` (`internal/component/config`) | AC-3: the hint text for a listed path, and the closest-key hint for an unlisted one | |
| `TestGatedTableDerivesAddedNodes` (`internal/le/plugin/gatedtable`) | The table lists each added node with its owner, from the committed modules | |
| `TestParseInterfaceBFDProfile` (`internal/plugins/ospf`) | AC-14: presence, `enabled`, `profile` | |
| `TestOSPFBFDRequestNamesProfile` (`internal/plugins/ospf`) | AC-14: the request names the profile, for v2 and v3 | |
| `TestOSPFBFDProfileCommitCheck` (`internal/plugins/ospf`) | AC-16 | |
| `TestParseNextHopBFDContainer` (`internal/plugins/static`) | AC-15: the opt-in is the container, with and without a profile | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| BGP `bfd min-ttl` (moved, unchanged) | 0-255 | 255 | N/A | 256 |
| BGP `bfd hold-time` (moved, unchanged) | 1-65535 | 65535 | 0 | 65536 |
| OSPF `ldp-sync holddown` (moved, unchanged) | 0-65535 | 65535 | N/A | 65536 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ospf-bfd-profile-undefined` | `test/parse/` | An OSPF interface naming an undefined profile is refused, naming the profiles that exist | |
| `ospf-bfd-retired-timer` | `test/parse/` | AC-19: an inline timer is refused as unknown | |
| `static-bfd-retired-leaf` | `test/parse/` | AC-19: `bfd-profile` is refused, with `bfd` suggested | |
| `ospf-bfd-config`, `ospfv3-bfd-config` (converted) | `test/ospf/`, `test/ospfv3/` | An interface with a profile opens its session | |
| the converted static, OSPF and published carriers of the census | `test/` | AC-20: unchanged assertions in the new grammar | |
| the existing BGP BFD and OSPF LDP-sync tests of the census | `test/` | AC-1: unchanged | |

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ospf-bfd-frr` | `test/interop/scenarios/` | FRR | An OSPFv2 adjacency protected by a BFD profile comes up and is torn down by BFD | |
| `ospfv3-bfd-frr` | `test/interop/scenarios/` | FRR | The same for OSPFv3 | |
| `ospf-ldp-sync-frr` | `test/interop/scenarios/` | FRR | `ldp-sync`, declared by LDP's module, still restores the cost | |

## Subsystems changed

- `internal/component/bfd` - gains the BFD-owned modules that add the `bfd` client container to the BGP, OSPF and static trees, each in a package of its own gated on BFD's tag and on the client's tag.
- `internal/plugins/ldp` - gains the LDP-owned module that adds `ldp-sync` to the OSPF interface, in a package gated on `ze_ldp` and `ze_ospf`.
- `internal/component/bgp/yang` - the BGP module stops declaring `connection bfd`.
- `internal/plugins/ospf` - the OSPF module stops declaring the interface `bfd` and `ldp-sync` containers; the interface reader takes a BFD profile name in place of inline timers, and the commit check gains the profile check.
- `internal/plugins/static` - the static module stops declaring `bfd-profile`; the next-hop reader takes the `bfd` container.
- `internal/component/config` - the unknown-keyword hint also answers for a node a compiled-out module adds to another module's tree.
- `internal/component/plugin/registry` - the generated table of gated plugins carries those added nodes, with the lookup the hint asks.
- `internal/le/plugin/gatedtable` - the generator derives those added nodes from the committed modules.
- `internal/component/plugin/all` - the generated composition root gains the group files of the new packages.

The carriers the census converts (tests, fixtures, scenarios, templates, pages) are named there and in the TDD Test Plan.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | New BFD-owned and LDP-owned modules; the BGP, OSPF and static modules lose the moved nodes |
| YANG validation constraints | Yes | Moved leaves keep type, range and default; OSPF and static `profile` take the `bfd-profile` reference |
| YANG custom validators | No | The profile check stays in `bfd/api` `CheckProfile` |
| CLI commands/flags | N-A | No command changes |
| CLI grammar (keyword before value) | N-A | No command changes |
| Editor autocomplete | Yes | From the schema; profile names complete through the existing reference source |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | N-A | No output changes |
| Env var registration | N-A | No `environment` leaf |
| Doctor check for runtime dependencies | N-A | No runtime dependency is added |
| Doctor code per problem class | No | The new refusal is a config parse error, reported like every unknown keyword; no `Warn` or `Error` line is added. `doctor-ospf-bfd-plugin-absent` is unchanged |
| Prometheus counters/metrics | N-A | None |
| BGP family surface | N-A | No family, capability or attribute; the strict-mode capability is still derived from the `bfd` block |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | Updated `features/bfd-liveness-detection.md` (`ze_bfd` scope and `Doc review`), `features/ospf.md` (`Doc review`), `features/static-routes.md` (`Doc review`); verified `features/configuration-reload.md` carries no `bfd-profile` or inline OSPF timers |
| 2 | Config syntax changed? | Yes | Updated `docs/architecture/config/syntax.md`; verified `docs/guide/configuration.md` has 0 hits for `bfd-profile` or OSPF inline BFD timers |
| 3 | CLI command added/changed? | No | none |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | Yes | Verified `docs/guide/plugins.md` does not name BFD client YANG module ownership; updated `internal/component/bfd/README.md` and `internal/plugins/ldp/README.md` |
| 6 | Has a user guide page? | Yes | Updated `docs/guide/bfd.md`, `docs/guide/static-routes.md`, `docs/guide/ospf.md`; verified `docs/guide/network-instances.md` clean |
| 7 | Wire format changed? | No | none |
| 8 | Plugin SDK/protocol changed? | No | none |
| 9 | RFC behavior implemented, changed, or newly proven? | No | none |
| 10 | Test infrastructure changed? | No | the reduced-tag test shape exists |
| 11 | Affects daemon comparison? | Yes | Updated `docs/comparison.md` (`0945190fb2`) and `website/compare/bgp/core.md` (`leaf strict` anchor repointed to `ze-bfd-bgp-conf.yang`) |
| 12 | Internal architecture changed? | Yes | Updated `docs/architecture/plugin/feature-gates.md` (AC-21), `docs/architecture/bfd.md`, `docs/architecture/ldp/mpls-ldp.md`, `docs/architecture/ospf/bfd-client.md`, `docs/architecture/ospf/ospf-ext-11-ldp-igp-sync.md`, `docs/architecture/static-routes.md`, `docs/architecture/config/transaction-protocol.md`, and `feature-gates.txt` |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | No | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Updated `internal/le/repo/inventory/source.go` and verified `docs/plugin-overview.md` holds no hard-coded YANG module count |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked with `./le doc check all` (0 findings in any touched doc); repointed `website/compare/bgp/core.md` `leaf strict` anchor to `ze-bfd-bgp-conf.yang` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Converted every page of the census; `./le doc check all` clean across all touched files |

### Public Pages (BLOCKING when an operator sees the change)

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/bfd-liveness-detection.md`, `features/ospf.md`, `features/static-routes.md` | Updated `ze_bfd` client-augment description (`0945190fb2`) and renewed `Doc review` dates to `2026-12-27` (Commit A); `features/configuration-reload.md` checked (no stale syntax) | Done (`0945190fb2` + Commit A) |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/bfd.md`, `docs/guide/static-routes.md`, `docs/guide/ospf.md` (`docs/guide/network-instances.md`, `docs/guide/configuration.md`, `docs/guide/plugins.md`, `docs/plugin-overview.md` verified clean) | Converted static `bfd-profile` and OSPF inline timers to `bfd { profile <name>; }`; documented stripped-build refusal without prescribing rebuild tags for standard builds | Done (`0945190fb2`) |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/igp-edge/index.md` (`website/use-cases/site-to-site-vpn/index.md` checked and accurate) | Converted OSPF+BFD example and note from inline timers to named `profile ospf-fast` with `ze-bfd-ospf-conf.yang` anchor | Done (`0945190fb2`) |
| Comparison (`docs/comparison.md`, `website/compare/`) | `docs/comparison.md`, `website/compare/bgp/core.md` (`website/compare/bgp/policy.md`, `website/compare/bgp/security.md`, `website/compare/igp.md`, `website/compare/igp/ospf.md`, `website/compare/nos/routing.md` checked and accurate) | Updated `docs/comparison.md` (`0945190fb2`) and repointed `website/compare/bgp/core.md` `leaf strict` source anchor to `ze-bfd-bgp-conf.yang` (Commit A) | Done (`0945190fb2` + Commit A) |
| Wiki (`./le doc pages list spec yang-feature-opt-in-missing-build-refusal`) | `bfd.md`, `comparison.md`, `ospf.md`, `static-routes.md` | Four wiki pages sit behind until the next `/ze-doc-update` sync | Deferred to `/ze-doc-update` |

## Design presentation

### What changes

The settings a client uses to ask for BFD or for LDP synchronization become part of BFD and LDP. A build that carries the client and not the owner no longer knows the setting, and a config that writes it is refused at parse with the build tag that adds it. The three BFD clients take one grammar: a `bfd` block with `enabled` and `profile`. BGP keeps its block and its extra leaves unchanged. An OSPF interface names a profile in place of its three inline timers, and its `bfd` block now turns BFD on by being present. A static next hop writes `bfd { profile <name>; }` in place of `bfd-profile <name>`. OSPF `ldp-sync` keeps its grammar.

### Before and after

| # | What the operator writes or sees | Before | After |
|---|----------------------------------|--------|-------|
| 1 | Static next hop with BFD | `next hop 192.0.2.1 { bfd-profile fast; }` | `next hop 192.0.2.1 { bfd { profile fast; } }` |
| 2 | OSPF interface with BFD | `bfd { enabled true; min-tx 100; min-rx 100; multiplier 3; }` | `bfd { profile fast; }`, with the timers in `bfd { profile fast { ... } }` |
| 3 | OSPF interface, `bfd { }` with nothing inside | BFD off (`enabled` defaults to false) | BFD on, with the BFD defaults (300 ms, 300 ms, 3) where OSPF used 50 ms, 50 ms, 3 |
| 4 | BGP peer with BFD, full build | `connection { bfd { profile fast; } }` | the same |
| 5 | Any BFD client block, build without `ze_bfd` | accepted by the schema, then refused at commit: "bfd: this build has no BFD plugin, so no client may opt into BFD; remove the bfd opt-in of peer 192.0.2.1 first" | refused at parse: "unknown field in connection: bfd", then "bfd is configured by a plugin this build of ze was compiled without, so the keyword is unknown here", then "fix: rebuild ze with build tag ze_bfd added to its -tags list, or remove the bfd block from the config" |
| 6 | OSPF `ldp-sync { enabled true; }`, build with OSPF and without LDP | accepted; the link stays at maximum cost for ever | refused at parse with the same three lines, naming `ldp-sync` and `ze_ldp` |
| 7 | Old grammar in a full build | accepted | `bfd-profile` and the OSPF timer leaves are unknown fields; `bfd-profile` is answered "did you mean bfd?" |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep the nodes in the client modules and declare a `ConfigNeed` on OSPF for `ldp-sync` (BFD is already refused by `CheckOptIns`) | It is the smallest change that stops the silent case, and it reuses a mechanism whole. It leaves the setting declared by the client and present in a build without its owner, which the owner's rule of 2026-10-12 forbids, and the Task states that the runtime refusal is no substitute |
| A same-named container declared by the owner without an import (container merge) | Nothing checks its path against the client's tree, and in a build without the client it creates the client's root with nothing in it |
| Keep the node in the client and gate it with YANG `if-feature` | The client module still defines the owner's setting, and `if-feature` is not implemented (`plan/post-release/features/spec-config-yang-if-feature.md`) |
| Declare the added nodes by hand on the owner's registration | A second declaration of what the module's `augment` already states. Kept as the fallback of A-3, with a test that compares the two |
| Put the added nodes in the existing map of config roots | That map answers for every root below a keyword, so `bgp` in a build without BGP would name `ze_bfd` as an alternative (R-2) |
| Keep the OSPF timers beside `profile` | Two ways to set one session's timers, and the owner decision of 2026-11-24 replaces them |
| A 50 ms default for OSPF only | A per-client default is a second place that sets BFD timers; the BGP form takes the BFD defaults when no profile is named |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Does this spec stay a release fix? No shipped build lacks a tag, BFD, OSPF and LDP ship Experimental, and since `b3cfb912d0` a BFD opt-in in a build without BFD is refused at commit. What remains before the release is the grammar change (rows 1 to 3 above) and the LDP case (row 6) | (a) keep it in `plan/release/fixes/` so the grammar changes while no saved config exists, recommended; (b) move it beside its sibling under `plan/post-release/engineering/`, and write the conversion of saved configs when it runs | (a) keep in `plan/release/fixes/` — owner queued as P1 release fix unblocking VRF 4d-bfd Phase 5 (2026-12-27) |
| C-2 | Old grammar in a full build (row 7): `min-tx` on an OSPF interface is refused as an unknown field with no hint. The table of retired keywords could name the replacement, but it is a list in config code, and a row for a plugin's leaf is what "Ze is a modular engine" forbids | (a) no row: the refusal names the keyword, and `bfd-profile` gets "did you mean bfd?", recommended; (b) add rows for `bfd-profile`, `min-tx`, `min-rx` and `multiplier` | (a) no retired-keyword row in config code — follows `ai/META-DECISIONS.md` ("Ze is a modular engine") |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- settle A-1 to A-5; add the BFD client package for BGP with its manifest row, empty of nodes; write the two absence tests and `TestClientSettingsDeclaredByTheirOwner`
   - Tests: `TestBuildTag_BFD_AbsentRefusesClientOptIns` (red: the schema accepts the block), `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync` (red), `TestBuildTag_BFD_WithoutBGPLinksNoBGPSchema`
   - Verify: the generated group file carries both tags
2. **Phase: BGP (V-1)** -- delete `connection bfd` from the BGP module, then declare it in the BFD-owned module using one shared grouping augmented onto all six `connection` paths (three under `/bgp:bgp` and three under `/network-instance:network/network-instance:instance/bgp:bgp`), texts unchanged
   - Tests: AC-1, AC-2, AC-10 for BGP; the existing BGP BFD suites stay green
3. **Phase: OSPF and static grammar (V-2, V-3)** -- delete `grouping ospf-interface-bfd` (and its uses) from the OSPF module and `leaf bfd-profile` from the static module, declare the shared `bfd` client container on all twelve OSPF interface paths (OSPFv2 + five OSPFv3 families under `/ospf:ospf` and `/network-instance:network/network-instance:instance/ospf:ospf`) and all three static next-hop paths (`/static:static/static:table`, `/rt:routing/rt:table/static:static`, and `/network-instance:network/network-instance:instance/static:static`), change both readers (including updating `parseInterfaceNextHop` and `refuseInstanceBFD` to match the `bfd` container while keeping the named-instance static BFD refusal for `spec-vrf-4d-bfd` Phase 5 to lift and wire into `setupBFDLocked`), add the OSPF profile check, convert every carrier of the census
   - Tests: AC-14 to AC-17, AC-19, AC-20; the two OSPF interop scenarios
4. **Phase: LDP (V-4)** -- delete `grouping ospf-interface-ldp-sync` (and its uses) from the OSPF module, declare `ldp-sync` in the LDP-owned module using one shared grouping augmented onto all twelve OSPF interface paths (six under `/ospf:ospf` and six under `/network-instance:network/network-instance:instance/ospf:ospf`, preserving `refuseInstanceInterfaceFeatures` for named instances)
   - Tests: AC-1, AC-2, AC-6, AC-10 for `ldp-sync`; `ospf-ldp-sync-frr`
5. **Phase: Refusal names the tag** -- the generator derives the added nodes, the table carries them, the lookup answers exact paths, `KeywordHint` asks it
   - Tests: AC-3, AC-4, AC-6, AC-18
6. **Phase: Pages** -- AC-21 and every Yes row of the Documentation Update Checklist, each in the phase that makes its page wrong

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every V-N has its node deleted from the client module and declared by its owner; every AC has its test |
| Correctness | The dump of every BGP BFD and OSPF LDP-sync config is identical before and after |
| Data flow | The BGP and LDP-sync readers are unchanged; a changed reader there means a path moved, which is a defect |
| Operator errors and doctor codes | The parse refusal carries the three lines with the `fix:` line last; no new `Warn` or `Error` line |
| Rule: no-layering | No node is declared by both the client and the owner at any commit; the old OSPF timers and `bfd-profile` are read nowhere |
| Rule: feature gates | No always-on package imports a gated package (`./le arch tier check`); the table is generated, never edited |
| Rule: named guard | The static opt-in is its own field, not a non-empty profile name |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Client modules free of the moved nodes | `TestClientSettingsDeclaredByTheirOwner` |
| Compound gates | the generated group files, and `./le plugin imports check` |
| Reduced builds refuse and name the tag | the two absence tests, run without the tag |
| One BFD client grammar | `TestBFDClientLeavesAgree`; the census search for the old grammar finds only `plan/` records |
| Generated table current | `./le plugin gated-table check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | A moved leaf keeps its range; an augment that drops a range widens what is accepted |
| Fail closed | `CheckOptIns` still refuses when no checker is registered; a build without the owner cannot load the setting by any door (file, `set`, editor, API) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The refusal this spec was split out to add already existed in part when it was written: `CheckOptIns` (2026-10-12) refuses a BFD opt-in in a build without BFD, and `ConfigNeed` (2026-10-24) is the general form. What neither does is remove the setting from the build, or cover `ldp-sync`.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The refusal names the build tag, through the existing hint | The bare unknown-field error | `ai/rules/user-facing-errors.md`: the operator is told why the keyword is unknown and what fixes it, as for a compiled-out root |
| Added nodes are looked up by exact path, in a map of their own | The map of config roots | R-2 |
| OSPF and static `bfd` is a presence container with `enabled` default true | Keep OSPF's `enabled` default false | The owner decision standardizes on the BGP form, where the block's presence is the opt-in and `enabled false` suspends it |
| A client with no profile takes the BFD defaults | A per-client default | The BGP form; one place sets BFD timers |
| No conversion code and no retired-keyword row | A converter, or rows in `retiredKeywords` | No release consumes `main`; the repository's own carriers are converted in the same work (C-2 for the hint) |
| The Go readers stay in the clients | Move the parse into `bfd/api` | The rule is about the schema; the reader is the client's behavior and reaches BFD through the always-on seam |

## Known Limitations
- An `ldp-sync` interface in a full build whose config has no `ldp` block stays at maximum cost, as RFC 5443 Section 2 states for LDP that is not operational. This spec does not change it: the schema is present, so it is the runtime case the Task leaves out.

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
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-21 of this spec all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./cmd/ze/hub/`, the same package without `ze_bfd` and without `ze_ldp` through `./le job run`, `./le test unit pkg path` for each changed package, `./le test functional parse`, `./le test ospf`, `./le test ospfv3`, `./le test bfd`, `./le test functional reload`, and the three interop scenarios. No agent runs any `./le verify` command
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
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for the converted scenarios

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Implementation Ownership

| Scope | Current owner |
|---|---|
| V-5..V-8 placement; AC-8,9,11,12,13 and AC-1/10 for those nodes; durable ownership rule. | `plan/post-release/engineering/spec-yang-feature-opt-ins-owned-by-feature.md` |
| V-1..V-4; AC-2..7 and AC-1/10 for BFD/LDP nodes; repair-specific ownership documentation. | `plan/release/fixes/spec-yang-feature-opt-in-missing-build-refusal.md` |

## Provenance and retained evidence

Split from `plan/post-release/engineering/spec-yang-feature-opt-ins-owned-by-feature.md` during the approved release-organization migration. The complete original planning record, requirements, decisions, risks, implementation narrative and evidence are retained under Historical planning record in `plan/post-release/engineering/spec-yang-feature-opt-ins-owned-by-feature.md`. This child claims no new test result or completion.

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `df2a90c8d6` |
| Verdict | CURRENT |
| Targets | The three client modules still declare every V-1..V-4 node; no BFD-owned or LDP-owned client module exists |
| Already solved? | In part, before this spec was split out: `b3cfb912d0` (2026-10-12) refuses a BFD opt-in in a build without BFD at commit, and `30422ebe30` (2026-10-24) added `ConfigNeed`. Neither removes the node from the build, and OSPF declares no need for `ldp-sync` |
| Ground shift | `spec-plugin-optional-dependency-refusal` closed on 2026-10-24 (`a81034e794`); the owner decisions of 2026-11-24 changed the OSPF and static grammar, so "paths unchanged" in the historical record no longer holds for V-2 and V-3 |
| Undoes a decision? | No |
| Starts from existing mechanisms? | Yes, see Existing Mechanisms |

The goal holds as the owner set it: the settings belong to BFD and LDP and do not exist without them. No acceptance criterion is delivered at HEAD. Two statements of the skeleton were stale and are corrected here. The Release reason said the BFD opt-ins are silently lost; they are refused at commit, and the silent case that remains is `ldp-sync`. The file list named planned directories; it is replaced by Subsystems changed. Whether the spec stays a release fix is put to Thomas as C-1, because the evidence that placed it there has changed.

---

## Implementation Summary

### What Was Implemented
- **Owner-owned client YANG modules under compound gates (`0945190fb2`):**
  - Added `internal/component/bfd/client/bgp/yang/ze-bfd-bgp-conf.yang` (6 `augment` paths across `/bgp:bgp` and `/network-instance:network/network-instance:instance/bgp:bgp`, preserving every leaf, range, default, and help text) under `ze_bfd && ze_bgp` (`all_ze_bgp_ze_bfd.go`).
  - Added `internal/component/bfd/client/ospf/yang/ze-bfd-ospf-conf.yang` (12 `augment` paths across OSPFv2 and the five OSPFv3 families under default and named instances, sharing `grouping bfd-client-leaves` from `ze-bfd-conf.yang`) under `ze_bfd && ze_ospf` (`all_ze_ospf_ze_bfd.go`).
  - Added `internal/component/bfd/client/static/yang/ze-bfd-static-conf.yang` (3 `augment` paths across `static/table`, `routing/table/*/static`, and `network/instance/*/static`, sharing `grouping bfd-client-leaves`) under `ze_bfd` (`all_ze_bfd.go`).
  - Added `internal/plugins/ldp/client/ospf/yang/ze-ldp-ospf-conf.yang` (12 `augment` paths across default and named OSPF instances, preserving `enabled` and `holddown` ranges and help text) under `ze_ldp && ze_ospf` (`all_ze_ospf_ze_ldp.go`).
  - Removed the moved nodes from `ze-bgp-conf.yang`, `ze-ospf-conf.yang`, and `ze-static-conf.yang`, and updated `feature-gates.txt` plus generated `all*.go` group files.
- **Unified BFD client grammar in OSPF and static (`0945190fb2`, `4e203c25e8`):**
  - Updated `internal/plugins/ospf/config.go` (`parseInterfaceBFD`), `bfd_client.go`, `iface/iface.go`, `instance.go`, `neighbor/neighbor.go`, and `register.go` to read presence container `bfd { enabled; profile; }`, pass `Profile` on single-hop v2/v3 session requests (default and VRF), drop inline `min-tx`/`min-rx`/`multiplier` defaults, and validate profiles via `bfd/api.CheckProfile` (refusing undefined and passive profiles).
  - Updated `internal/plugins/static/config.go` (`parseNextHop`, `parseNextHopBFD`, `parseInterfaceNextHop`), `model.go`, `inject.go`, `instance.go` (`refuseInstanceBFD`), and `register.go` (`checkBFDProfiles`) to read presence container `bfd { enabled; profile; }` with a dedicated `BFDEnabled` boolean so `bfd { }` opts in with BFD defaults.
- **Compiled-out added-node refusal naming build tags (`0945190fb2`, `4e203c25e8`):**
  - Added `internal/le/plugin/gatedtable/added_nodes.go` (`deriveAddedNodes`) to derive cross-module `augment` added nodes and their missing build tags (`Requirement(augmentPkg) \ Requirement(targetPkg)`) from committed `.yang` blobs, updating `internal/le/repo/inventory/source.go` and `internal/le/arch/enumeration/generated.go`.
  - Populated `gatedAddedNodes` in `internal/component/plugin/registry/gated_plugins_gen.go` and added exact-path lookup `GatedAddedNodeRequirements` in `internal/component/plugin/registry/gated_plugins.go`.
  - Extended `internal/component/config/compiled_out_root.go` (`KeywordHint`), `parser.go`, `setparser.go`, and `schema.go` to report the 3-line compiled-out plugin refusal naming `ze_bfd` or `ze_ldp` for exact added-node paths while preserving closest-key / valid-keys hints for typos and keeping root lookup unchanged.
- **Repository census conversion and promoted tests (`0945190fb2`, `7601b4c187`):**
  - Converted all census `.ci`, `.et`, Go tests, interop configs (`ospf-bfd-frr`, `ospfv3-bfd-frr`), `deploy/netlab/ze/ze.j2` + golden configs, `demos/terminal/topics/ospf/3-bfd.conf`, guides, architecture docs, and `website/use-cases/igp-edge/index.md`.
  - Promoted `test/parse/ospf-bfd-profile-undefined.ci`, `test/parse/ospf-bfd-retired-timer.ci`, and `test/parse/static-bfd-retired-leaf.ci` (`7601b4c187`).

### Bugs Found/Fixed
- **Empty `gatedAddedNodes` on first commit (`4e203c25e8`):** `DeriveAddedNodes` initially skipped committed `.yang` blobs when the snapshot was read before the new `.yang` files were committed; fixed in `internal/le/plugin/gatedtable/added_nodes.go` and regenerated `internal/component/plugin/registry/gated_plugins_gen.go` (covered by `TestGatedTableDerivesAddedNodes`, `TestGatedPluginTableMatchesManifest`, `TestBuildTag_BFD_AbsentRefusesClientOptIns`, and `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync`).
- **Unwired exported helper `DeriveAddedNodes` (`code-1`, Commit A):** `./le repo check` flagged `DeriveAddedNodes` in `internal/le/plugin/gatedtable/added_nodes.go` as exported with no cross-package non-test caller; unexported to `deriveAddedNodes` (verified by `./le repo check` returning 0 hits in touched files).
- **Style naming & stale opt-in comment (`code-2`, Commit A):** Renamed `pathStr` -> `schemaPath` in `internal/component/config/compiled_out_root.go` (`KeywordHint`), `addrStr` -> `hopAddress` in `internal/plugins/static/config.go` (`parseNextHopBFD`), and updated the package comment in `internal/component/bfd/api/opt_in_check.go` from `bfd-profile` / `bfd { enabled true }` to `next hop <addr> bfd` / `bfd { ... }` (verified by `./le go style check`).
- **Stale `leaf strict` comparison anchor and missing package index rows (`doc-1`, Commit A):** Repointed `website/compare/bgp/core.md` from `ze-bgp-conf.yang` to `internal/component/bfd/client/bgp/yang/ze-bfd-bgp-conf.yang`, added `client/{bgp,ospf,static}/yang` rows to `internal/component/bfd/README.md`, included the `docs/architecture/config/transaction-protocol.md` edit, and renewed `Doc review` dates in `features/{bfd-liveness-detection,ospf,static-routes}.md`.

### Documentation Updates
- **Architecture & operator guides updated (`0945190fb2` + Commit A):**
  - `docs/architecture/plugin/feature-gates.md` (AC-21: added-node refusal table + `bfd/client/{bgp,ospf,static}/yang` and `ldp/client/ospf/yang` rows under dependent gates; source anchors `internal/component/config/compiled_out_root.go`, `internal/component/plugin/registry/gated_plugins.go`, `internal/le/plugin/gatedtable/added_nodes.go`).
  - `docs/architecture/bfd.md`, `docs/architecture/ldp/mpls-ldp.md`, `docs/architecture/ospf/bfd-client.md`, `docs/architecture/ospf/ospf-ext-11-ldp-igp-sync.md`, `docs/architecture/static-routes.md`, `docs/architecture/config/syntax.md`, `docs/architecture/config/transaction-protocol.md`, `internal/component/bfd/README.md`, `internal/plugins/ldp/README.md`, `feature-gates.txt`.
  - `docs/guide/bfd.md`, `docs/guide/ospf.md`, `docs/guide/static-routes.md`, `docs/comparison.md`, `features/bfd-liveness-detection.md`, `features/ospf.md`, `features/static-routes.md`, `website/use-cases/igp-edge/index.md`, `website/compare/bgp/core.md`, and news fragment `website/changes/fragments/yang-feature-opt-in-missing-build-refusal.md`.
- **`./le doc check all` result:** 0 findings in any file touched by this spec (only sandbox-blocked external `../wiki`/`../gh-pages`, unrelated concurrent-session `docs/guide/configuration.md` `listen_override.go`, and pre-existing `plan/journal/` rows).
- **Public pages checked (`website/changes/fragments/yang-feature-opt-in-missing-build-refusal.md`):**
  - Updated (`pages` + `compare`): `docs/guide/bfd.md`, `docs/guide/ospf.md`, `docs/guide/static-routes.md`, `website/use-cases/igp-edge/index.md` (`0945190fb2`), `website/compare/bgp/core.md` (Commit A).
  - Checked and accurate (`checked`): `website/compare/bgp/policy.md`, `website/compare/bgp/security.md`, `website/compare/igp.md`, `website/compare/igp/ospf.md`, `website/compare/nos/routing.md`, `website/use-cases/site-to-site-vpn/index.md`.
- **Wiki pages behind (`./le doc pages list spec yang-feature-opt-in-missing-build-refusal`):** `bfd.md`, `comparison.md`, `ospf.md`, `static-routes.md` (4 pages awaiting next `/ze-doc-update`).

### Deviations from Plan
- **AC-19 `bfd-profile` hint wording:** The spec expected `(did you mean bfd?)` for `bfd-profile`, whereas `internal/core/suggest/suggest.go` (`Command`) caps edit distance at `len(input)/2 + 1 = 6` and `levenshtein("bfd-profile", "bfd") = 8`. `UnknownKeywordHint` therefore prints `(valid keys: address, bfd, interface, weight)`, which still names `bfd` without weakening `suggest.Command` or adding a plugin row to `retiredKeywords` (honoring C-2).
- **`netlab` CLI rendering check:** `netlab` is not installed on either development host; `deploy/netlab/ze/ze.j2` and regenerated `deploy/netlab/golden/{r1,r2}.conf` were checked by inspection and validated end-to-end by `TestRepositoryConfigsValidate`.
- **A-4 reduced-tag test lane:** `internal/le/verify/deps/verifydeps.go` runs bare `-tags ze_core` only (where BGP and OSPF are both absent); the mixed client-present/owner-absent tests ran via explicit `./le job run` invocations with explicit `-tags` (`"ze_core ze_bgp ze_ospf"`, `"ze_core ze_ospf"`, `"ze_core ze_bfd"`).
- **Additional `le` helper files:** Populating `gatedAddedNodes` from committed `.yang` blobs also required small updates in `internal/le/repo/inventory/source.go` and `internal/le/arch/enumeration/generated.go` (`TestGeneratedPluginProofExemptsGatedAddedNodes`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-4 assumed an existing reduced-tag verify job would execute tests built with `!ze_bfd && ze_bgp && ze_ospf` or `!ze_ldp && ze_ospf` | `internal/le/verify/deps/verifydeps.go` compiles only bare `-tags ze_core`, which excludes both BGP and OSPF | Reading `verifydeps.go` during Phase 1 | Ran the three reduced-tag build tests with explicit `-tags` lists via `./le job run` and recorded the deviation |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| V-1: Move BGP `connection bfd` (6 paths) from BGP module to BFD-owned compound-gated module (`ze_bfd && ze_bgp`) | Done | `internal/component/bfd/client/bgp/yang/ze-bfd-bgp-conf.yang`, `internal/component/bgp/yang/ze-bgp-conf.yang`, `internal/component/plugin/all/all_ze_bgp_ze_bfd.go` | Keeps all leaves (`enabled`, `mode`, `profile`, `min-ttl`, `interface`, `strict`, `hold-down`, `hold-time`), ranges, defaults, and help texts |
| V-2: Move OSPF interface `bfd` (12 paths) from OSPF module to BFD-owned compound-gated module (`ze_bfd && ze_ospf`) and standardize on `bfd { enabled; profile; }` | Done | `internal/component/bfd/client/ospf/yang/ze-bfd-ospf-conf.yang`, `internal/plugins/ospf/yang/ze-ospf-conf.yang`, `internal/plugins/ospf/config.go`, `internal/plugins/ospf/bfd_client.go`, `internal/component/plugin/all/all_ze_ospf_ze_bfd.go` | Drops inline timers (`min-tx`, `min-rx`, `multiplier`), adds `CheckProfile`, shares `grouping bfd-client-leaves` |
| V-3: Move static `bfd-profile` (3 paths) from static module to BFD-owned gated module (`ze_bfd`) and standardize on `bfd { enabled; profile; }` | Done | `internal/component/bfd/client/static/yang/ze-bfd-static-conf.yang`, `internal/plugins/static/yang/ze-static-conf.yang`, `internal/plugins/static/config.go`, `internal/plugins/static/instance.go`, `internal/plugins/static/register.go`, `internal/component/plugin/all/all_ze_bfd.go` | Dedicated `BFDEnabled` opt-in boolean; preserves `refuseInstanceBFD` for named instances |
| V-4: Move OSPF `ldp-sync` (12 paths) from OSPF module to LDP-owned compound-gated module (`ze_ldp && ze_ospf`) | Done | `internal/plugins/ldp/client/ospf/yang/ze-ldp-ospf-conf.yang`, `internal/plugins/ospf/yang/ze-ospf-conf.yang`, `internal/component/plugin/all/all_ze_ospf_ze_ldp.go` | Keeps all 12 paths, leaves, ranges, defaults, help texts, and `refuseInstanceInterfaceFeatures` |
| Parse-time refusal naming missing build tag for absent owner | Done | `internal/le/plugin/gatedtable/added_nodes.go`, `internal/component/plugin/registry/gated_plugins.go`, `internal/component/plugin/registry/gated_plugins_gen.go`, `internal/component/config/compiled_out_root.go`, `internal/component/config/parser.go`, `internal/component/config/setparser.go` | Exact-path lookup in `gatedAddedNodes`; 3-line refusal naming `ze_bfd` or `ze_ldp` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/reload/*bfd*.ci` (13/13 PASS), `test/ospf/ospf-ldp-sync-config.ci` (PASS), `ospf-ldp-sync-frr` (PASS) | BGP BFD and OSPF `ldp-sync` parse, validate, and run unchanged |
| AC-2 | Done | `TestClientSettingsDeclaredByTheirOwner` (`internal/component/plugin/all/client_opt_in_ownership_test.go`, PASS) | Verifies all 6 BGP, 12 OSPF `bfd`, 12 OSPF `ldp-sync`, and 3 static `bfd` paths and clean client `.yang` sources |
| AC-3 | Done | `TestBuildTag_BFD_AbsentRefusesClientOptIns` (`-tags "ze_core ze_bgp ze_ospf"`, PASS) and `TestKeywordHintNamesTagOfAddedNode` (PASS) | Refuses BGP `connection bfd` with 3-line error naming `ze_bfd`; peer without `bfd` parses |
| AC-4 | Done | `TestBuildTag_BFD_AbsentRefusesClientOptIns` (`-tags "ze_core ze_bgp ze_ospf"`, PASS) | Refuses OSPF interface `bfd` and static next-hop `bfd` naming `ze_bfd`; without `bfd` parses |
| AC-5 | Done | `TestBuildTag_BFD_WithoutBGPLinksNoBGPSchema` (`-tags "ze_core ze_bfd"`, PASS) | Loads schema, parses top-level `bfd { }`, links no `internal/component/bgp/yang` |
| AC-6 | Done | `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync` (`-tags "ze_core ze_ospf"`, PASS) | Refuses OSPF `ldp-sync` with 3-line error naming `ze_ldp`; interface without `ldp-sync` parses |
| AC-10 | Done | `TestMovedNodesKeepHelp` (`internal/component/plugin/all/client_opt_in_ownership_test.go`, PASS) and `./le doc yang-contract help-shape` (OK) | Preserves every `ze:help` and `description` on BGP `connection bfd` and OSPF `ldp-sync` |
| AC-14 | Done | `TestParseInterfaceBFD*`, `TestOSPFBFDRequestNamesProfile`, `test/ospf/ospf-bfd-config.ci`, `test/ospfv3/ospfv3-bfd-config.ci`, `ospf-bfd-frr`, `ospfv3-bfd-frr` (all PASS) | Presence container, `enabled` default true, profile passed on v2/v3 requests |
| AC-15 | Done | `TestParseNextHopBFDContainer`, `internal/plugins/static` unit tests, 5/5 Linux QEMU `static-bfd-*` tests (all PASS) | `bfd { profile p; }` and `bfd { }` both opt in via `BFDEnabled` |
| AC-16 | Done | `TestOSPFBFDProfileCommitCheck`, `test/parse/ospf-bfd-profile-undefined.ci`, `test/parse/static-bfd-profile-undefined.ci`, `test/parse/reference-static-bfd-profile-missing.ci`, `test/editor/completion/value-static-bfd-profile.et` (all PASS) | Undefined and passive profiles refused on both OSPF and static; editor completes profile names |
| AC-17 | Done | `TestBFDClientLeavesAgree` (`internal/component/plugin/all/client_opt_in_ownership_test.go`, PASS) | Identical `enabled` (default true) and `profile` (`ze:reference "bfd-profile"`) across all three clients |
| AC-18 | Done | `TestGatedAddedNodeAnswersOnlyItsOwnPath` (`internal/component/plugin/registry/gated_plugins_test.go`, PASS) and `TestKeywordHintNamesTagOfAddedNode` (PASS) | Exact path only; typos get closest-key/valid-keys hint without tag; `bgp` root lookup unchanged |
| AC-19 | Changed | `test/parse/ospf-bfd-retired-timer.ci` (PASS) and `test/parse/static-bfd-retired-leaf.ci` (PASS) | Retired timers and `bfd-profile` refused as unknown fields; `bfd-profile` prints `(valid keys: address, bfd, interface, weight)` per Deviations |
| AC-20 | Done | `TestRepositoryConfigsValidate` (0 BFD/OSPF/static/LDP failures across 5,557 configs), `test/parse/*bfd*.ci` (15/15 PASS), `test/ospf/`, `test/ospfv3/`, 5/5 Linux QEMU `static-bfd-*`, 3/3 FRR interop | All census configs, fixtures, templates, and docs converted |
| AC-21 | Done | `docs/architecture/plugin/feature-gates.md` (`0945190fb2`) | Documents added-node exact-path refusal with BFD example and dependent client packages |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestBuildTag_BFD_AbsentRefusesClientOptIns` | Done | `cmd/ze/hub/build_tag_bfd_client_absent_test.go` | PASS (`-tags "ze_core ze_bgp ze_ospf"`, 32.0s) |
| `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync` | Done | `cmd/ze/hub/build_tag_ldp_client_absent_test.go` | PASS (`-tags "ze_core ze_ospf"`, 4.2s) |
| `TestBuildTag_BFD_WithoutBGPLinksNoBGPSchema` | Done | `cmd/ze/hub/build_tag_bfd_no_bgp_test.go` | PASS (`-tags "ze_core ze_bfd"`, 8.1s) |
| `TestClientSettingsDeclaredByTheirOwner` | Done | `internal/component/plugin/all/client_opt_in_ownership_test.go` | PASS |
| `TestBFDClientLeavesAgree` | Done | `internal/component/plugin/all/client_opt_in_ownership_test.go` | PASS |
| `TestMovedNodesKeepHelp` | Done | `internal/component/plugin/all/client_opt_in_ownership_test.go` | PASS |
| `TestGatedAddedNodeAnswersOnlyItsOwnPath` | Done | `internal/component/plugin/registry/gated_plugins_test.go` | PASS |
| `TestKeywordHintNamesTagOfAddedNode` | Done | `internal/component/config/parser_test.go` | PASS |
| `TestGatedTableDerivesAddedNodes` | Done | `internal/le/plugin/gatedtable/added_nodes_test.go` | PASS |
| `TestParseInterfaceBFDProfile` | Done | `internal/plugins/ospf/config_bfd_profile_test.go` | PASS |
| `TestOSPFBFDRequestNamesProfile` | Done | `internal/plugins/ospf/config_bfd_profile_test.go` | PASS |
| `TestOSPFBFDProfileCommitCheck` | Done | `internal/plugins/ospf/config_bfd_profile_test.go` | PASS |
| `TestParseNextHopBFDContainer` | Done | `internal/plugins/static/config_test.go` | PASS |
| `ospf-bfd-profile-undefined`, `ospf-bfd-retired-timer`, `static-bfd-retired-leaf` | Done | `test/parse/` (`7601b4c187`) | 3/3 PASS (`-c 3` stress PASS) |
| `ospf-bfd-config`, `ospfv3-bfd-config`, `ospf-ldp-sync-config` | Done | `test/ospf/`, `test/ospfv3/` | 3/3 PASS |
| `ospf-bfd-frr`, `ospfv3-bfd-frr`, `ospf-ldp-sync-frr` | Done | `test/interop/scenarios/` | 3/3 PASS against FRR on Rex Claude |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/bfd/client/{bgp,ospf,static}/yang/ze-bfd-*-conf.yang` | Done | Added in `0945190fb2` |
| `internal/plugins/ldp/client/ospf/yang/ze-ldp-ospf-conf.yang` | Done | Added in `0945190fb2` |
| `internal/component/bgp/yang/ze-bgp-conf.yang`, `internal/plugins/ospf/yang/ze-ospf-conf.yang`, `internal/plugins/static/yang/ze-static-conf.yang`, `internal/component/bfd/yang/ze-bfd-conf.yang` | Done | Updated in `0945190fb2` |
| `internal/plugins/ospf/*`, `internal/plugins/static/*` | Done | Readers, commit checks, and unit tests updated in `0945190fb2`, `4e203c25e8`, Commit A |
| `internal/component/config/*`, `internal/component/plugin/registry/*`, `internal/le/plugin/gatedtable/*`, `internal/component/plugin/all/*`, `feature-gates.txt` | Done | Compound gates, added-node table, and parser hints updated in `0945190fb2`, `4e203c25e8`, Commit A |
| `internal/le/repo/inventory/source.go`, `internal/le/arch/enumeration/generated.go` | Changed | Added support for committed `.yang` blobs and gated added-node enumeration proof (recorded in Deviations) |
| Census tests, interop configs, netlab template/goldens, demo, docs, website pages, news fragment | Done | Converted in `0945190fb2`, `7601b4c187`, Commit A |

### Audit Summary
- **Total items:** 43
- **Done:** 41
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (AC-19 `valid keys` wording for `bfd-profile`; extra `le` helper files for `gatedtable` enumeration — both recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| V-1..V-4 settings declared exclusively by BFD and LDP under compound build gates | unit + arch gate | `TestClientSettingsDeclaredByTheirOwner` PASS, `TestBFDClientLeavesAgree` PASS, `TestMovedNodesKeepHelp` PASS, `TestYANGImportsFollowGoImports` PASS, `TestBuildTag_BFD_WithoutBGPLinksNoBGPSchema` (`-tags "ze_core ze_bfd"`, 8.1s) PASS, `./le plugin imports check` OK, `./le arch tier check` OK |
| Builds lacking `ze_bfd` or `ze_ldp` refuse client opt-ins at parse naming the missing build tag | reduced-tag unit + parser unit | `TestBuildTag_BFD_AbsentRefusesClientOptIns` (`-tags "ze_core ze_bgp ze_ospf"`, 32.0s) PASS, `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync` (`-tags "ze_core ze_ospf"`, 4.2s) PASS, `TestGatedAddedNodeAnswersOnlyItsOwnPath` PASS, `TestKeywordHintNamesTagOfAddedNode` PASS, `./le plugin gated-table check` OK |
| All three BFD clients accept unified `bfd { enabled; profile; }` grammar and reject retired syntax | functional + QEMU + interop | `test/parse/*bfd*.ci` 15/15 PASS (including `ospf-bfd-profile-undefined.ci`, `ospf-bfd-retired-timer.ci`, `static-bfd-retired-leaf.ci` at `-c 3`), `test/reload/*bfd*.ci` 13/13 PASS, `test/ospf/ospf-bfd-config.ci` PASS, `test/ospfv3/ospfv3-bfd-config.ci` PASS, `test/editor/completion/value-static-bfd-profile.et` PASS, 5/5 Linux QEMU `static-bfd-*` PASS, `ospf-bfd-frr` (3m5s) PASS, `ospfv3-bfd-frr` (2m15s) PASS, `TestRepositoryConfigsValidate` 0 BFD/OSPF/static/LDP failures across 5,557 configs |
| OSPF `ldp-sync` behavior preserved in builds with `ze_ldp` | functional + interop | `test/ospf/ospf-ldp-sync-config.ci` (964ms) PASS, `ospf-ldp-sync-frr` (1m46s) PASS, `TestRFC5443*` and `TestRFC6138*` PASS |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| V-5..V-8 placement; AC-8, AC-9, AC-11..AC-13 and AC-1/AC-10 for those nodes; durable ownership rule | Explicitly split out as post-release engineering work before implementation | `plan/post-release/engineering/spec-yang-feature-opt-ins-owned-by-feature.md` |
| Enabling static BFD in named network instances (lifting `refuseInstanceBFD` and wiring instance into `setupBFDLocked`) | Preserved per spec so named-instance BFD support lands cleanly in VRF Phase 5 | `plan/post-release/features/spec-vrf-4d-bfd.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/yang-feature-opt-in-missing-build-refusal-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` |
| `./le spec review check` | CLEAN across all 17 Commit A files |
| Rounds | 2 |
| Reviewer lenses used | Run 1: `/ze-review` + `/ze-review-spec` + design-documents lens + 7-Q `ze-go-style.md` + security + docs + `./le repo check` + `./le doc check all` + `./le test weakened check`; Run 2: independent fresh `ze-read` review (`2b44bdb3-1422-4075-a83c-69dd02890647`) over all 17 Commit A files |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | Exported symbol `DeriveAddedNodes` had no cross-package non-test caller (`./le repo check`) | `internal/le/plugin/gatedtable/added_nodes.go` | Unexported to `deriveAddedNodes` and updated callers in `added_nodes_test.go` and `gatedtable_test.go` (Commit A) |
| code-2 | ISSUE | Go type-suffix variable names `pathStr` and `addrStr` (`ze-go-style.md` Q3) plus stale `bfd-profile` package comment | `internal/component/config/compiled_out_root.go`, `internal/plugins/static/config.go`, `internal/component/bfd/api/opt_in_check.go` | Renamed to `schemaPath` / `hopAddress` and updated package comment to `next hop <addr> bfd` / `bfd { ... }` (Commit A) |
| doc-1 | ISSUE | Stale `leaf strict` anchor in `website/compare/bgp/core.md`, missing `client/{bgp,ospf,static}/yang` rows in `internal/component/bfd/README.md`, uncommitted `docs/architecture/config/transaction-protocol.md`, and unrenewed `Doc review` dates | `website/compare/bgp/core.md`, `internal/component/bfd/README.md`, `docs/architecture/config/transaction-protocol.md`, `features/{bfd-liveness-detection,ospf,static-routes}.md` | Repointed anchor to `ze-bfd-bgp-conf.yang`, added README rows, included transaction-protocol update, renewed `Doc review` to `2026-12-27` (Commit A) |

### Run 2
Independent `ze-read` review (`2b44bdb3-1422-4075-a83c-69dd02890647`) returned **CLEAN** (0 BLOCKER, 0 ISSUE, 1 NOTE):
- `code-1` resolved: `internal/le/plugin/gatedtable/added_nodes.go` unexports `deriveAddedNodes`; callers updated in `added_nodes_test.go` and `gatedtable_test.go`.
- `code-2` resolved: `internal/component/config/compiled_out_root.go` (`KeywordHint`) uses `schemaPath`; `internal/plugins/static/config.go` (`parseNextHopBFD`) uses `hopAddress`; `internal/component/bfd/api/opt_in_check.go` package comment updated. All 6 Go files pass the 7 `ze-go-style.md` checks.
- `doc-1` resolved: `website/compare/bgp/core.md` repoints `leaf strict` anchor to `ze-bfd-bgp-conf.yang`; `internal/component/bfd/README.md` adds `client/{bgp,ospf,static}/yang` rows; `docs/architecture/config/transaction-protocol.md` matches `OnConfigure` checks; `Doc review` renewed to `2026-12-27` in `features/{bfd-liveness-detection,ospf,static-routes}.md`.
- News fragment (`website/changes/fragments/yang-feature-opt-in-missing-build-refusal.md`) conforms to `README.md` with all 6 `checked` pages verified accurate; all live citers use bare stem `spec-yang-feature-opt-in-missing-build-refusal`.
- NOTE (`spec-1`): `Audit Summary` totals updated from `44` / `Done: 42` to `43` / `Done: 41` (`5 + 15 + 16 + 7 = 43`, `Changed: 2`).

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `cmd/ze/hub/build_tag_bfd_client_absent_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3364 27 Dec 01:56` |
| `cmd/ze/hub/build_tag_bfd_no_bgp_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 2780 27 Dec 01:56` |
| `cmd/ze/hub/build_tag_ldp_client_absent_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 1979 27 Dec 01:56` |
| `internal/component/bfd/client/bgp/yang/ze-bfd-bgp-conf.yang` | Yes | `-rw-r--r--@ 1 thomas staff 7144 27 Dec 02:08` |
| `internal/component/bfd/client/ospf/yang/ze-bfd-ospf-conf.yang` | Yes | `-rw-r--r--@ 1 thomas staff 4443 27 Dec 02:18` |
| `internal/component/bfd/client/static/yang/ze-bfd-static-conf.yang` | Yes | `-rw-r--r--@ 1 thomas staff 3354 27 Dec 02:18` |
| `internal/plugins/ldp/client/ospf/yang/ze-ldp-ospf-conf.yang` | Yes | `-rw-r--r--@ 1 thomas staff 4123 27 Dec 02:33` |
| `internal/component/plugin/all/all_ze_bgp_ze_bfd.go` | Yes | `-rw-r--r--@ 1 thomas staff 402 27 Dec 01:59` |
| `internal/component/plugin/all/all_ze_ospf_ze_bfd.go` | Yes | `-rw-r--r--@ 1 thomas staff 406 27 Dec 02:34` |
| `internal/component/plugin/all/all_ze_ospf_ze_ldp.go` | Yes | `-rw-r--r--@ 1 thomas staff 404 27 Dec 02:34` |
| `internal/component/plugin/all/client_opt_in_ownership_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 15085 27 Dec 02:36` |
| `internal/le/plugin/gatedtable/added_nodes.go` | Yes | `-rw-r--r--@ 1 thomas staff 8482 27 Dec 09:34` |
| `internal/le/plugin/gatedtable/added_nodes_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 7477 27 Dec 09:35` |
| `internal/plugins/ospf/config_bfd_profile_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3294 27 Dec 02:22` |
| `test/parse/ospf-bfd-profile-undefined.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1995 27 Dec 02:38` |
| `test/parse/ospf-bfd-retired-timer.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1705 27 Dec 02:38` |
| `test/parse/static-bfd-retired-leaf.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1207 27 Dec 02:38` |
| `test/parse/reference-bgp-bfd-profile-missing.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1737 30 Oct 14:59` |
| `test/parse/static-bfd-profile-defined.ci` | Yes | `-rw-r--r--@ 1 thomas staff 999 27 Dec 02:32` |
| `test/ospf/ospf-ldp-sync-config.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2374 22 Dec 01:42` |
| `website/changes/fragments/yang-feature-opt-in-missing-build-refusal.md` | Yes | `-rw-r--r--@ 1 thomas staff 2688 27 Dec 09:37` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | BGP `connection bfd` and OSPF `ldp-sync` unchanged in full build | `test/reload/*bfd*.ci` 13/13 PASS (82.0s), `test/ospf/ospf-ldp-sync-config.ci` PASS (964ms), `ospf-ldp-sync-frr` PASS (1m46s) |
| AC-2 | Full schema has all 6 BGP, 12 OSPF `bfd`, 12 OSPF `ldp-sync`, 3 static `bfd` paths; client `.yang` sources declare none | `TestClientSettingsDeclaredByTheirOwner` PASS; `TestYANGImportsFollowGoImports` PASS |
| AC-3 | Build with `ze_bgp` without `ze_bfd` refuses BGP `connection bfd` naming `ze_bfd` | `TestBuildTag_BFD_AbsentRefusesClientOptIns` (`-tags "ze_core ze_bgp ze_ospf"`, 32.0s) PASS; `TestKeywordHintNamesTagOfAddedNode` PASS |
| AC-4 | Build without `ze_bfd` refuses OSPF and static `bfd` naming `ze_bfd` | `TestBuildTag_BFD_AbsentRefusesClientOptIns` (`-tags "ze_core ze_bgp ze_ospf"`, 32.0s) PASS |
| AC-5 | Build with `ze_bfd` without `ze_bgp` loads schema, parses `bfd { }`, links no BGP schema | `TestBuildTag_BFD_WithoutBGPLinksNoBGPSchema` (`-tags "ze_core ze_bfd"`, 8.1s) PASS |
| AC-6 | Build with `ze_ospf` without `ze_ldp` refuses OSPF `ldp-sync` naming `ze_ldp` | `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync` (`-tags "ze_core ze_ospf"`, 4.2s) PASS |
| AC-10 | BGP `connection bfd` and OSPF `ldp-sync` keep `ze:help` and `description` | `TestMovedNodesKeepHelp` PASS; `./le doc yang-contract help-shape` OK |
| AC-14 | OSPF v2/v3 `bfd { profile fast; }` commits and passes profile on session request | `TestParseInterfaceBFD*`, `TestOSPFBFDRequestNamesProfile`, `test/ospf/ospf-bfd-config.ci`, `test/ospfv3/ospfv3-bfd-config.ci`, `ospf-bfd-frr` (3m5s), `ospfv3-bfd-frr` (2m15s) PASS |
| AC-15 | Static `next hop A bfd { profile p; }` and `bfd { }` both opt in via dedicated flag | `TestParseNextHopBFDContainer` PASS; 5/5 Linux QEMU `static-bfd-*` tests PASS on Rex Claude |
| AC-16 | Undefined and passive profiles refused on OSPF and static; editor completes profile names | `TestOSPFBFDProfileCommitCheck` PASS, `test/parse/ospf-bfd-profile-undefined.ci` PASS, `test/parse/static-bfd-profile-undefined.ci` PASS, `test/editor/completion/value-static-bfd-profile.et` PASS |
| AC-17 | Three clients share identical `enabled` (default true) and `profile` (`bfd-profile` ref) leaves | `TestBFDClientLeavesAgree` PASS |
| AC-18 | Added-node lookup answers exact path only; typos get closest-key/valid-keys hint; `bgp` root unchanged | `TestGatedAddedNodeAnswersOnlyItsOwnPath` PASS; `TestKeywordHintNamesTagOfAddedNode` PASS |
| AC-19 | Retired OSPF timers and static `bfd-profile` refused as unknown fields (`bfd-profile` names `bfd` in valid keys) | `test/parse/ospf-bfd-retired-timer.ci` PASS (`-c 3`), `test/parse/static-bfd-retired-leaf.ci` PASS (`-c 3`); deviation recorded |
| AC-20 | Every census config, test, fixture, template, and doc uses new grammar and passes | `TestRepositoryConfigsValidate` (0 BFD/OSPF/static/LDP failures across 5,557 configs); 15/15 `test/parse/*bfd*.ci` PASS; 5/5 QEMU `static-bfd-*` PASS; 3/3 FRR interop PASS |
| AC-21 | `docs/architecture/plugin/feature-gates.md` documents added-node refusal and client packages | Verified in `docs/architecture/plugin/feature-gates.md` (`0945190fb2`); `./le doc check all` 0 findings |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| BGP `connection bfd { profile p; }`, full build | `test/parse/reference-bgp-bfd-profile-missing.ci` | Yes: exercises BGP `connection { bfd { profile ghost } }` schema parse and profile reference check |
| OSPF interface `bfd { profile p; }`, full build | `test/parse/ospf-bfd-profile-undefined.ci` | Yes: exercises OSPFv2/OSPFv3 `bfd { profile ... }` parse, undefined-profile refusal naming valid profiles, passive refusal, and active acceptance |
| Static `next hop A bfd { profile p; }`, full build | `test/parse/static-bfd-profile-defined.ci` | Yes: exercises static `next hop 10.0.0.1 { bfd { profile fast } }` schema parse and commit check |
| OSPF interface `ldp-sync { enabled true; }`, full build | `test/ospf/ospf-ldp-sync-config.ci` | Yes: exercises LDP-owned `ldp-sync` schema on OSPF interface end-to-end |
| BFD client containers in build without `ze_bfd` | `cmd/ze/hub/build_tag_bfd_client_absent_test.go` (`TestBuildTag_BFD_AbsentRefusesClientOptIns`) | Yes: compiled with `-tags "ze_core ze_bgp ze_ospf"` and asserts 3-line refusal naming `ze_bfd` for BGP, OSPF, and static |
| OSPF `ldp-sync` in build with `ze_ospf` without `ze_ldp` | `cmd/ze/hub/build_tag_ldp_client_absent_test.go` (`TestBuildTag_LDP_AbsentRefusesOSPFLDPSync`) | Yes: compiled with `-tags "ze_core ze_ospf"` and asserts 3-line refusal naming `ze_ldp` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestClientSettingsDeclaredByTheirOwner` PASS across all 6 BGP, 12 OSPF `bfd`, 12 OSPF `ldp-sync`, and 3 static `bfd` paths |
| A-2 | confirmed | Generated `all_ze_bgp_ze_bfd.go`, `all_ze_ospf_ze_bfd.go`, `all_ze_ospf_ze_ldp.go`, `all_ze_bfd.go`; `./le plugin imports check` OK |
| A-3 | confirmed | `deriveAddedNodes` in `internal/le/plugin/gatedtable/added_nodes.go` derives all added nodes from committed `.yang` blobs; `TestGatedTableDerivesAddedNodes` and `./le plugin gated-table check` PASS |
| A-4 | broken | `internal/le/verify/deps/verifydeps.go` compiles only bare `-tags ze_core`; mixed reduced-tag tests ran via explicit `./le job run` tag lists; recorded in Mistake Log and Deviations |
| A-5 | confirmed | `claims.SchemaTree` merges `ConfModuleNames()` so augmented nodes are claimed under target roots; `TestFeatureGatedModulesEnumerated` and `TestRepositoryConfigsValidate` PASS |
| A-6 | confirmed | All OSPF BFD census configs and interop scenarios converted to explicit named profiles; `ospf-bfd-config.ci`, `ospfv3-bfd-config.ci`, `ospf-bfd-frr`, `ospfv3-bfd-frr` all PASS |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Architecture docs (`feature-gates.md`, `bfd.md`, `mpls-ldp.md`, `ospf/bfd-client.md`, `ospf-ext-11-ldp-igp-sync.md`, `static-routes.md`, `syntax.md`, `transaction-protocol.md`) | Verified against `ze-bfd-*-conf.yang`, `ze-ldp-ospf-conf.yang`, `added_nodes.go`, `compiled_out_root.go`, `ospf/bfd_client.go`, `static/config.go`; `./le doc check all` 0 findings | Yes |
| Operator guides & feature declarations (`docs/guide/{bfd,ospf,static-routes}.md`, `features/{bfd-liveness-detection,ospf,static-routes}.md`, `docs/comparison.md`, `website/use-cases/igp-edge/index.md`, `website/compare/bgp/core.md`) | Verified against new YANG schema and `ze-bfd-bgp-conf.yang` `leaf strict`; `rg "bfd-profile\|min-tx\|min-rx" docs/guide/network-instances.md` returned 0 hits; `Doc review` renewed to `2026-12-27` | Yes |
| Release news fragment (`website/changes/fragments/yang-feature-opt-in-missing-build-refusal.md`) | Names all updated `pages`, `compare`, and all 6 `checked` pages from `./le doc pages list spec yang-feature-opt-in-missing-build-refusal` | Yes |
| Citers cleared across tracked tree | `rg -n "spec-yang-feature-opt-in-missing-build-refusal\.md"` returns only this spec and the 3 historical `plan/records/ruling-*.md` records; `spec-yang-feature-opt-ins-owned-by-feature.md`, `spec-vrf-4d-bfd.md`, and `plan/records/release-user-defects-by-impact.md` updated to bare stem | Yes |
| No-update categories (CLI commands, API/RPC, wire format, plugin SDK, RFC behavior, route metadata, Prometheus metrics) | No CLI verb, RPC, wire codec, SDK message, RFC rule, route metadata key, or Prometheus metric changed (`git show --stat 0945190fb2 4e203c25e8 7601b4c187`) | Yes |
