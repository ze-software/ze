# Spec: yang feature opt in missing build refusal

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | A build without BFD or LDP still carries the settings their clients use to ask for them: OSPF `ldp-sync` is accepted and holds the link at maximum cost for ever, and the BFD opt-ins are refused only by a commit check, in three client grammars that differ. The grammar change is made before the first release, while no saved config has to be converted. |
| Scope | config |
| Depends | `spec-bgp-live-receive-binding-and-bfd-keep-session`, closed 2026-10-13 (it edits the BGP `connection bfd` readers and the BFD client commit refusal; this spec moves the schema those readers read, so it lands after that spec closes) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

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

Observed at HEAD `df2a90c8d6`.

**Source files read:**
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - grouping `peer-fields` declares the presence container `bfd` under `connection`, with `enabled` (default true), `mode`, `profile` (a `ze:reference` to `bfd-profile`), `min-ttl`, `interface`, `strict`, `hold-down`, `hold-time`. The grouping is used at three paths.
- [ ] `internal/plugins/ospf/yang/ze-ospf-conf.yang` - the OSPFv2 interface list and the grouping `ospf-af-topology` (used by five OSPFv3 family containers) each declare `bfd` (`enabled` default false, `min-tx`, `min-rx`, `multiplier`) and `ldp-sync` (`enabled`, `holddown`). The module imports no BFD or LDP module.
- [ ] `internal/plugins/static/yang/ze-static-conf.yang` - the `hop` list entry declares the leaf `bfd-profile`, a `ze:reference` to `bfd-profile`.
- [ ] `internal/component/bfd/api/opt_in_check.go` - `CheckOptIns` refuses a candidate in which a client opts into BFD while the `bfd` section does not run it. With no checker registered, which is the case in a build without `ze_bfd`, the reason is "this build has no BFD plugin".
- [ ] `internal/component/bgp/reactor/peer_bfd.go` - `checkPeerBFDOptIns` hands every peer whose `bfd` container is present and enabled to `CheckOptIns`.
- [ ] `internal/component/bgp/reactor/config.go` - the peer reader takes `bfd` from the `connection` map by key.
- [ ] `internal/plugins/ospf/config.go` - `parseInterfaceBFD` reads `enabled` and the three timers, with OSPF defaults of 50 ms, 50 ms and 3. `parseInterface` reads `ldp-sync`.
- [ ] `internal/plugins/ospf/bfd_client.go` - `bfdRequestForNeighbor` puts the three timers in the session request and names no profile. `checkBFDOptIns` hands every enabled interface to `CheckOptIns`. OSPF runs no profile check.
- [ ] `internal/plugins/ospf/ldp_sync.go` - the state machine learns of LDP only from bus events. Its header states that with no LDP events an `ldp-sync` interface never leaves the not-synchronized state.
- [ ] `internal/plugins/static/config.go` - `parseNextHop` reads `bfd-profile` as a string.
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
- Every path, leaf, type, default and help text of BGP `connection bfd` and of OSPF `ldp-sync`, in a full build.
- The Go readers of BGP `connection bfd` and OSPF `ldp-sync`, and the commit checks `CheckOptIns` and `CheckProfile`, including the fail-closed answer of `CheckOptIns` when no checker is registered.
- The doctor check `doctor-ospf-bfd-plugin-absent`: a forked OSPF plugin still finds no BFD service.
- The `bfd-profile` field of the `show static` answer. It is command output, not config.
- The closest-key hint for a keyword no build of Ze knows.

**Behavior to change:**
- OSPF interface `bfd` drops `min-tx`, `min-rx` and `multiplier`, gains `profile`, and becomes a presence container whose `enabled` defaults to true.
- Static `bfd-profile <name>` becomes `bfd { profile <name>; }` on the next hop.
- In a build without `ze_bfd` the three `bfd` client containers do not exist. In a build without `ze_ldp` OSPF `ldp-sync` does not exist. Each is refused at parse, naming the tag.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| A feature module adds nodes to its host's tree by `augment` | `internal/component/bgp/plugins/gr/yang/ze-graceful-restart.yang`, three `augment` statements on the `peer-fields` paths | The graceful-restart plugin declares its capability container on the BGP tree, and the BGP reader finds it at the same path | Extends: the BFD and LDP modules attach their client settings the same way, one `augment` per place the client's grouping is used |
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
| `docs/architecture/plugin/feature-gates.md` | Dependent gates and dependent files | `internal/component/plugin/registry` | "is a path-prefix of the import) and emits a compound constraint" | agrees | Each client package relies on this derivation for its two-tag constraint and adds no manifest column |
| `docs/architecture/plugin/feature-gates.md` | Refusing a root whose plugin is compiled out | `internal/component/plugin/registry` | "writes the hint for every unknown-keyword refusal" | agrees | The design extends that one writer and its table. The section's last sentence, that a path through a list entry matches no root, is rewritten by this work to describe added nodes |
| `docs/architecture/plugin/feature-gates.md` | What stays ungated on purpose | `internal/component/plugin/registry` | "that contract package stays off the manifest and always-on" | agrees | `bfd/api` and `bfd/packet` stay always-on; only schema packages are added under gates |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | The change adds no engine operation |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | No event delivery path changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | The design adds no dependency edge; BFD and LDP load from their own roots as today |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant and no bus profile is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Graceful-restart storage is not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No answer layout changes; the `show static` answer keeps its fields |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declared command-owned pipe operations" | agrees | No BGP peer view changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and" | agrees | The BFD and LDP opt-ins stay config statements; no command is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | The new and edited modules are YANG inputs of the cache, which the build regenerates; nothing bypasses the hash |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | The spec adds `.yang` sources only and tracks no generated schema file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | No key handling changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | The printer is unchanged. A next hop that holds a `bfd` block has something beneath it, so it prints as a block, where one with a `bfd-profile` leaf printed its leaf |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No grouped-list rule changes; the fold fixtures that name `bfd-profile` are converted |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | The unknown-keyword refusal is a parse error on the keyword's own line, not a validation hint on a context header |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No list key handling changes |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No mandatory value or management-plane declaration changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | No reactor locking changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | The BGP peer reader and its failure reporting are unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | Peer reload behavior is unchanged; the `bfd` container reaches the reader at the same path |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No firewall node changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | LDP's label path is unchanged; only the declaring module of OSPF `ldp-sync` moves |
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
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | The node BFD adds to a BGP peer is a liveness setting; it sets nothing about the RIB or route distribution |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | No managed listener changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits from the device" | agrees | No fleet editing changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode, never its run loop" | agrees | Offline validation parses with the build's schema as before, so the unknown-keyword refusal is the same offline and at boot |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The approved Fleet reload design shares" | agrees | No certificate selection changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | No certificate handling changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No listener changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks without the operator writing a" | agrees | The hint reads plugin names and tags from the generated table; config code names no plugin, feature or path |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that has never connected" | agrees | No fleet alarm changes |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-11-28 | "A Ze release is named by calendar version with a two-digit year" | agrees | No release naming changes |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only" | agrees | No update path changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No route refusal accounting changes |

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
| YANG module to YANG module | `import` plus `augment`; the generated registration links the target's package | No |
| Build tags | one manifest row per client package, compound constraint from path nesting | No |
| Generator to binary | the generated table, compiled into every build | No |
| Config to client plugin | the JSON map of the client's root, same paths | No |
| Client to BFD | `bfd/api` seam: `CheckOptIns`, `CheckProfile`, the session request | No |

### Changed-Wire Census

**Search evidence:** `grep -rlE` for `bfd-profile`, for `min-tx|min-rx`, for `ldp-sync`, and for `bfd` in files that also name `ospf`, over the checkout without `.claude`, `plan`, `tmp`, `vendor`, `backups`, `standards`, `third_party` and the generated `compiled.go`, all file types. Positive control: the known readers `internal/plugins/static/config.go` and `internal/plugins/ospf/config.go` are in the results. Limit: `min-tx|min-rx` also matches the BFD profile leaves `desired-min-tx-us` and `required-min-rx-us`, so that list was narrowed by the `ospf` and `bfd` search, which found 11 config carriers. The `.ci`, `.et` and fixture bodies were listed by name and not opened; the implementation reads each one before it converts it.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| static next-hop BFD setting | writer | `test/parse/static-bfd-*.ci`, `test/parse/reference-static-bfd-profile-missing.ci`, `test/plugin/static-bfd-profile-undefined-boot.ci`, `test/reload/static-bfd-*.ci`, `test/editor/completion/value-static-bfd-profile.et` | found by the `bfd-profile` search | Convert to `bfd { profile <name>; }`; each test keeps its assertion |
| static next-hop BFD setting | writer | `internal/test/fixture/misc_fixture_shellports.go`, `plugin_fixture_03.go`; `internal/component/config/serialize_edge_fold_test.go`; `internal/plugins/static/*_test.go` | found by the same search | Convert the config text they carry |
| static next-hop BFD setting | writer | `docs/guide/static-routes.md`, `docs/guide/bfd.md`, `features/bfd-liveness-detection.md`, `features/configuration-reload.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/testing/interop.md`, `website/blog/posts/one-engine-any-plugin.md` and its two figures | found by the same search | Convert every example and sentence that writes the leaf |
| static next-hop BFD setting | writer | `internal/le/site/testdata/published-configuration.md`, `published-yang-config-tree.json`, `published-routes.txt` | found by the same search | Regenerate from the schema |
| static next-hop BFD setting | reader | `internal/plugins/static/config.go` `parseNextHop`; `internal/plugins/static/register.go` `checkBFDProfiles`; `internal/plugins/static/inject.go` `setupBFDLocked` | read | Change: read the `bfd` container; the opt-in is the container with `enabled` true, named as its own field, not a non-empty profile name |
| static next-hop BFD setting | reader | an operator's saved config, outside the repository | none can exist before the first release | No conversion code (`ai/META-DECISIONS.md`, "Ze is pre-release") |
| OSPF interface BFD setting | writer | `test/ospf/ospf-bfd-config.ci`, `test/ospfv3/ospfv3-bfd-config.ci`, `test/parse/ospf-bfd-opt-in-no-bfd.ci`, `test/interop/scenarios/ospf-bfd-frr/ze.conf`, `test/interop/scenarios/ospfv3-bfd-frr/ze.conf` | found by the `ospf` and `bfd` search | Convert: timers move to a `bfd { profile }` entry the interface names |
| OSPF interface BFD setting | writer | `contrib/netlab/ze/ze.j2` (Jinja template) and `contrib/netlab/golden/r1.conf`, `r2.conf` | read: the template writes `min-tx`, `min-rx` and `multiplier` inside the OSPF interface `bfd` block, and already writes a top-level `bfd` profile from the same values | Convert the template to name that profile on the interface, and regenerate the golden files |
| OSPF interface BFD setting | writer | `docs/guide/bfd.md`, `docs/architecture/ospf/bfd-client.md`, `internal/plugins/ospf/config_bfd_test.go`, the `internal/le/site/testdata/published-*` files | found by the two searches | Convert, and regenerate the published files |
| OSPF interface BFD setting | reader | `internal/plugins/ospf/config.go` `parseInterfaceBFD`; `internal/plugins/ospf/bfd_client.go` `bfdRequestForNeighbor`, `bfdRequestForNeighborV6`, `checkBFDOptIns`; `internal/plugins/ospf/doctor.go` `bfdEnabledInterfaceCount` | read | Change: read `enabled` and `profile`, name the profile in the request, add the profile check; the doctor count keeps reading the enabled flag |
| BGP `connection bfd` | writer | `test/reload/bgp-bfd-*.ci`, `test/parse/reference-bgp-bfd-profile-missing.ci`, `test/plugin/bgp-bfd-profile-undefined-boot.ci`, `test/editor/completion/value-bgp-bfd-profile.et`, `test/interop/scenarios/bgp-bfd-*/ze*.conf` | found by the `bfd-profile` and timer searches | Preserve: same path, same leaves |
| BGP `connection bfd` | reader | `internal/component/bgp/reactor/config.go` (the `connection` map), `internal/component/bgp/config/peers.go`, `bfd_strict_doctor.go`, `config_findings_doctor.go`; `internal/le/interoplab/bgp/check_bfd_profile_edit.go` | read (first) and found by search (others) | Preserve: the key and its place do not change |
| OSPF `ldp-sync` | writer | `test/ospf/ospf-ldp-sync-*.ci`, `test/ospf/drain-request-shutdown-reactorless.ci`, `test/interop/scenarios/ospf-ldp-sync-frr/ze.conf`, `internal/test/fixture/routing_fixture.go`, `docs/architecture/ospf/ospf-ext-11-ldp-igp-sync.md` | found by the `ldp-sync` search | Preserve: same path, same leaves |
| OSPF `ldp-sync` | reader | `internal/plugins/ospf/config.go` `parseInterface` | read | Preserve |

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
| A-1 | The schema build resolves an augment whose target sits inside a `uses` of a grouping, at each path the grouping is used, and the client plugin receives the added container inside its own root | `ze-graceful-restart.yang` augments the three `peer-fields` paths today | The owner module needs another attachment shape | Phase 1: a full-tag schema test asserts every path | unvalidated |
| A-2 | `./le plugin imports update` emits the compound constraint for a schema-only package nested under BFD or LDP and listed under the client's tag, and the plain BFD tag for the static client package | `feature-gates.md`, "Dependent gates and dependent files" | The manifest needs another row form | Phase 1: run the generator and read the group files | unvalidated |
| A-3 | The table generator can read each `augment` target and the names of the nodes it adds from the committed modules | `internal/le/plugin/imports` already reads schema sources through `internal/le/yang/glue` | The added nodes are declared on the owner's registration and checked against the schema by a full-tag test | Phase 1: read `yangglue` | unvalidated |
| A-4 | The tests built without `ze_bfd` or `ze_ldp` are run by an existing reduced-tag job | `build_tag_bfd_absent_test.go` exists and carries `!ze_bfd` | The owed command names the tag list by hand | Phase 1: find the job that runs them | unvalidated |
| A-5 | `./le config claims` and `./le config unread-leaves` accept a leaf declared by one package and read by another | not read | The check learns that the reader of an added node is the plugin that owns the target root | Phase 1: run both after the first move | unvalidated |
| A-6 | No config in the repository relies on the OSPF BFD default of 50 ms without writing a timer | not read | That scenario's detection time grows to the profile default; it names a profile | Phase 3: read each OSPF BFD carrier | unvalidated |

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
| AC-2 | The schema of a full-tag build | It holds `bfd` at the three BGP `connection` paths, at the OSPFv2 interface and the five OSPFv3 family interfaces, and on the static next hop, and `ldp-sync` at the six OSPF interface paths; the BGP, OSPF and static module sources declare no `bfd`, `bfd-profile` or `ldp-sync` node (this covers the original AC-7) | The word BFD in a client module's prose where it describes the client's own behavior; no node and no setting |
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
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/bfd-liveness-detection.md`, `features/configuration-reload.md`: the static and OSPF examples |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` where it shows either setting; `docs/architecture/config/syntax.md` only if an example names `bfd-profile` |
| 3 | CLI command added/changed? | No | none |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` if it says which module declares a BFD opt-in |
| 6 | Has a user guide page? | Yes | `docs/guide/bfd.md` (the three clients, one grammar, what a build without BFD answers), `docs/guide/static-routes.md`, `docs/guide/ospf.md` |
| 7 | Wire format changed? | No | none |
| 8 | Plugin SDK/protocol changed? | No | none |
| 9 | RFC behavior implemented, changed, or newly proven? | No | none |
| 10 | Test infrastructure changed? | No | the reduced-tag test shape exists |
| 11 | Affects daemon comparison? | No | `docs/comparison.md` names the features, not their syntax; checked at implementation |
| 12 | Internal architecture changed? | Yes | `docs/architecture/plugin/feature-gates.md` (AC-21), `docs/architecture/bfd.md`, `docs/architecture/ospf/bfd-client.md`, `docs/architecture/ospf/ospf-ext-11-ldp-igp-sync.md`, `docs/architecture/static-routes.md`; the `ze_bfd` comment of `feature-gates.txt` |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | No | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | the YANG module count of `./le repo inventory`, and `docs/plugin-overview.md` if it counts modules |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | derived at Phase 1 with `./le spec citation anchors spec plan/release/fixes/spec-yang-feature-opt-in-missing-build-refusal.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | every page of the census; each example is checked against the new schema |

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
| C-1 | Does this spec stay a release fix? No shipped build lacks a tag, BFD, OSPF and LDP ship Experimental, and since `b3cfb912d0` a BFD opt-in in a build without BFD is refused at commit. What remains before the release is the grammar change (rows 1 to 3 above) and the LDP case (row 6) | (a) keep it in `plan/release/fixes/` so the grammar changes while no saved config exists, recommended; (b) move it beside its sibling under `plan/post-release/engineering/`, and write the conversion of saved configs when it runs | |
| C-2 | Old grammar in a full build (row 7): `min-tx` on an OSPF interface is refused as an unknown field with no hint. The table of retired keywords could name the replacement, but it is a list in config code, and a row for a plugin's leaf is what "Ze is a modular engine" forbids | (a) no row: the refusal names the keyword, and `bfd-profile` gets "did you mean bfd?", recommended; (b) add rows for `bfd-profile`, `min-tx`, `min-rx` and `multiplier` | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- settle A-1 to A-5; add the BFD client package for BGP with its manifest row, empty of nodes; write the two absence tests and `TestClientSettingsDeclaredByTheirOwner`
   - Tests: `TestBuildTag_BFD_AbsentRefusesClientOptIns` (red: the schema accepts the block), `TestBuildTag_LDP_AbsentRefusesOSPFLDPSync` (red), `TestBuildTag_BFD_WithoutBGPLinksNoBGPSchema`
   - Verify: the generated group file carries both tags
2. **Phase: BGP (V-1)** -- delete `connection bfd` from the BGP module, then declare it in the BFD-owned module at the three paths, texts unchanged
   - Tests: AC-1, AC-2, AC-10 for BGP; the existing BGP BFD suites stay green
3. **Phase: OSPF and static grammar (V-2, V-3)** -- delete the two OSPF `bfd` containers and the static leaf, declare the `bfd` client container on both trees, change both readers, add the OSPF profile check, convert every carrier of the census
   - Tests: AC-14 to AC-17, AC-19, AC-20; the two OSPF interop scenarios
4. **Phase: LDP (V-4)** -- delete both `ldp-sync` containers from the OSPF module, declare them in the LDP-owned module at the six paths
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

## Review Gate

| Run | Scope | Lenses | Findings | Outcome |
|-----|-------|--------|----------|---------|

## Implementation Ownership

| Scope | Current owner |
|---|---|
| V-5..V-8 placement; AC-8,9,11,12,13 and AC-1/10 for those nodes; durable ownership rule. | `plan/post-release/engineering/spec-yang-feature-opt-ins-owned-by-feature.md` |
| V-1..V-4; AC-2..7 and AC-1/10 for BFD/LDP nodes; repair-specific ownership documentation. | `plan/release/fixes/spec-yang-feature-opt-in-missing-build-refusal.md` |

## Work Not Done

| Scope | Current owner |
|---|---|
| V-5..V-8 placement; AC-8,9,11,12,13 and AC-1/10 for those nodes; durable ownership rule. | `plan/post-release/engineering/spec-yang-feature-opt-ins-owned-by-feature.md` |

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
