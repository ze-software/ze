# Spec: bus delivery graph compiled over peer classes

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | An optimization: the compiled bus answers correctly today, and its cost grows with the square of the peer count. Post-release by category; it may still be built before the release |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas asked (voice-transcribed) "can the rule not be based on the number of
peer?", then "yes, do both in that order". Step 1 compiles the dissemination
role graph once per input generation and shares it across sessions. It landed
separately in `b0c679782b` (`roleGraph`, `disseminationNodeIndex` in
`internal/component/plugin/server/dissemination.go`). This spec is step 2: compile the bus delivery graph over the
distinct peer configurations instead of over the individual peers, so its cost
does not grow with the number of peers that share one configuration. 300 peers
that inherit `group ixp` cost about what one peer costs.

The ruling is the last row of `docs/architecture/api/architecture.md`,
`## Design decisions` (the row that begins "The dissemination role graph is
compiled once per input generation", 2026-12-08).

Background. 70 sessions that came up together ran 66 concurrent full compiles
of the graph and held the first UPDATE of each session for 15 to 20 seconds on
an 8-vCPU guest (`test/plugin/filter-wire-batch.ci`). Step 1 removes the
concurrent compiles. One compile is still at least O(P^2 x M), for P peers and
M declared messages, and step 2 removes that.

The implementation starts after step 1 has landed on `main`, which it has.

## Progress

| Item | State |
|------|-------|
| Step 1 (shared role graph per generation) | Landed in `b0c679782b` |
| Design judges | Four `ze-design-judge` runs refused successive texts, and each fault was fixed in the next text |
| Judge 1 | Provenance strings name the peer, so every peer with a block of its own was a class of one: fixed by "Templated provenance" |
| Judge 2 | `OwnerEndpoint` was missing from the key, so nodes of two plugins could share a class and one could stamp the other's path: fixed by keying it verbatim (AC-11) |
| Judge 3 | String-based coverage kept every peer of migrate's exact-path lists a class of one: fixed by a signature of covering lists, not of matching strings |
| Judge 4 | List precedence: a signature of every written or declared list gave one entry to peers that a dropped list and the kept list name: fixed by building the signature from each owner's resolved lists ("Resolved lists before the pairwise pass") |
| Next step | A fresh `ze-design-judge` on this text; then the main session presents the design to Thomas for approval, and separately asks him Q-1 (the peer-to-peer `bgp:update` and `bgp:refresh` edges) |

## Open questions

| # | Question | Who answers | Does the design depend on it |
|---|----------|-------------|------------------------------|
| Q-1 | Are peer-to-peer edges intended? Under the registered defaults every BGP peer has a compiled edge to every other BGP peer for `bgp:update` and `bgp:refresh` (see Current Behavior). No page documents these edges | Thomas, asked separately by the main session | No. The class compile reproduces today's answers whatever the answer is. If he rules the edges out, that is a change to compiled answers and its own work |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/architecture.md` - "Message Bus and Participant Wiring", "The model", "Data Flow: Config to Delivery", `## Facts`, `## Design decisions`
  → Decision: what is written on a participant and in the `bus` section compiles into one filter per participant; a written `send > to` replaces registration destinations; `receive > from` absent means everybody
  → Decision: the role graph compile is to be keyed on distinct peer configurations, so its cost does not grow with the number of peers sharing one configuration (last decision row)
  → Constraint: a participant takes the central `bus { participant <path> }` entry on its own path, then on its first secondary path that has one, then its parent's or nearest ancestor's entry (Facts row on `applyCentralOverrideToInput`); the class key is taken after that resolution
- [ ] `docs/architecture/rib-transition.md` - `## Facts`, rows 1 and 2 (ordinary owner over one unified node set; shared role graph)
  → Constraint: owner resolution walks every node of the graph as a source; a class scan must answer the same
- [ ] `ai/doors/plugin-infra.md`, `ai/doors/bgp-engine.md`, `ai/doors/system.md`
  → Constraint: `internal/component/plugin/` imports nothing from `internal/component/bgp/`; the class compile names no BGP field, path or plugin

**Key insights:**
- The P^2 cost is in the output, not only in the loop: every per-peer list holds P-1 entries. Memoising pair decisions alone leaves the output P^2.
- Every per-pair list today is sorted by path, so a class expansion that drops the member itself and sorts by path reproduces it exactly.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/plugin/server/bus_filter.go` - `BusParticipantInput`, `CompiledParticipantFilter`, `BusCompiledSendRule`, `BusCompiledReceiveRule`, `CompiledBus` (fields `pathToIdx`, `filters`, `deliveryIndex`, `sendIndex`, `cliSends`, `edges`), `compileBus` (sort by path, duplicate-path and secondary-path collision checks, `parentContainers`, steps 1 to 3), `Receivers` (stored `endpointOnly` slice returned with no allocation), `MaySendWithTags` (`allowedDests` probe), `AllowedDestinations`, `AllowedDestinationTargets`, `compileDeliveryAndSendIndices` (the pairwise loop over every participant pair, per declared message)
- [ ] `internal/component/plugin/server/delivery_graph.go` - `DeliveryGraph`, `peerDelivery`, `buildDeliveryGraph` (one `BusParticipantInput` per peer with `defaultNamespaceDeclarations`, `seenPaths`, `applyCentralOverrideToInput`, `recordCreatedPeerSendGrants`, parent containers), `NewDeliveryGraphFromCompiled` (`g.peers[p.Addr] = pd` per peer, `populatePeerDeliveryFromCompiled` per peer), `populatePeerDeliveryFromCompiled` (walks all of `deliveryIndex` for each peer), `Inspect`, `InspectEdges`
- [ ] `internal/component/plugin/server/bus_op_gate.go` - `filterReceiversByCompiledSender`, the only caller of `CompiledBus.Receivers`; it tests process names with `slices.Contains(admitted, p.Name())`
- [ ] `internal/component/plugin/server/dissemination.go` - `disseminationSource` (scans `g.order` and `g.sourceOnlyOrder`), `ResolveDisseminationOwnerWithRIB` (step 1 seam: `peer.SourceOnly = false`, `roleGraph`, the isolated build that relabels `Addr` to `destination`)
- [ ] `internal/component/plugin/server/dissemination_source.go` - `CheckDisseminationSource` builds a one-peer graph
- [ ] `internal/core/bgp/events/events.go` - `EventUpdate = "update"`, `SendUpdate = "update"`, `EventRefresh = "refresh"`, `SendRefresh = "refresh"`
- [ ] `internal/component/bgp/plugin/register.go` - `bgpBusSends` and `bgpBusReceives` name `bgp:update` and `bgp:refresh` with no default destinations and no `From`
- [ ] `internal/component/bgp/config/bus_requirements.go` - `bgpCompiledBusContext`, the checks that call `slices.Contains(r.ResolvedPaths, ...)` on send and receive rules, `endpointCanonicalPath`
- [ ] `internal/component/bgp/reactor/doctor_recovery_owner.go` - `recoveryTargetCovered` reads `CompiledParticipantFilter.Path` and `.SecondaryPaths`
- [ ] `internal/component/bgp/plugins/cmd/peer/create.go`, `session_facts.go` - read `Compiled().EndpointFilter(name)` and `CompiledBus.MaySend(senderPath, message, destPath)` only
- [ ] `internal/component/config/cli/running_rpc.go` - passes `DeliveryGraph().Compiled()` through `config.ImpliedOptions.LiveCompiled` (type `any`); `internal/component/plugin/server/autoload_reasons.go` is the reader
- [ ] `internal/component/cmd/show/show.go` - `handleShowEventDelivery` prints `InspectEdges()` and `Inspect()`
- [ ] `internal/perf/samples.go` - `PerfSamples`, one row per benchmark with `MaxAllocsPerOp` and `MaxBytesPerOp`; sub-benchmarks keep their slash name

**Reader census (grep for `CompiledBus`, `CompiledParticipantFilter`, `Compiled()` and the accessor names, non-test files, 2026-12-08):**

| Directory | What it reads | Changes under this spec |
|-----------|---------------|-------------------------|
| `internal/component/plugin/server` | Everything | Yes: the compile, the indices, the accessors |
| `internal/component/bgp/config` | `ResolvedPaths` of send and receive rules, `Filter`, `EndpointFilter`, `MaySend`, `Receivers`, `ResolveDisseminationOwner` | Yes: the `ResolvedPaths` membership tests become the constant-time "resolves" check |
| `internal/component/bgp/reactor` | `Filter().Path`, `.SecondaryPaths`, `DeliveryGraph` methods by address | Yes: identity reads move to the identity accessors |
| `internal/component/bgp/plugins/cmd/peer` | `EndpointFilter`, `MaySend` by path | No: both contracts stay (endpoints stay singleton classes; `MaySend` keeps its signature) |
| `internal/component/config/cli` | Passes the pointer through | No |
| `internal/component/cmd/show` | `InspectEdges`, `Inspect` | No: output stays byte-identical |

**Finding (verified at the producer):** BGP peers have a compiled edge to every
other peer under the registered defaults. `bgpevents.SendUpdate` and
`bgpevents.EventUpdate` are both `"update"`, and `SendRefresh` and
`EventRefresh` are both `"refresh"`. `bgpBusSends` declares `bgp:update` and
`bgp:refresh` as sends, `bgpBusReceives` declares them as receptions, neither
with default destinations nor `From`. In `compileDeliveryAndSendIndices` the send
rule of peer A (`ToAll`) meets the receive rule of peer B (`FromAll`), so the
pair produces an edge.

**The P^2 output today (verified by reading the producers above, unless marked):**

| Output | Size |
|--------|------|
| `allowedPaths`, `allowedTargets` of each peer's send entry, `ResolvedPaths` of each send and receive rule | P-1 per peer per message |
| `CompiledBus.edges` | 2·P·(P-1) for the two messages |
| `deliveryIndex` receivers per (sender, message, direction) key | P-1 per key |
| `InspectEdges` (`show event delivery`) | P lines of P-1 destinations; the registered-edge collapse tests `slices.Contains(grp.destinations, ...)` for each edge, so the collapse is O(P^3) (verified by reading `InspectEdges`) |
| `filterReceiversByCompiledSender` | scans a P-long admitted list per event |
| `populatePeerDeliveryFromCompiled` | walks the whole `deliveryIndex` once per peer: O(P^2 x keys) |

**Identity-bearing inputs (verified at the producer by the design read of 2026-12-08; re-read here where marked):**

| Input | Does it make a peer differ from another peer |
|-------|----------------------------------------------|
| `send > to`, `receive > from` and their per-message forms (YANG participant-bus leaf-lists), and the registered `DefaultDestinations` and `From` of each declared message, matched by `pathCoversParticipant` against own path, secondary paths and `ParentPath` through `plugin.PathCovers` | Through the coverage signature, built from each owner's RESOLVED lists: for each direction and declared message the compile keeps exactly one list, the first written one in the order member per-message, member block, parent per-message, parent block (`resolveMessageTargetsFromLayers`), else the declared `DefaultDestinations` or `From` (`compileParticipantFilter`, the `toSet.present` and `fromSet.present` branches). A list the precedence drops covers nobody: a per-message `to [ y ]` written over declared defaults that cover x and y covers y alone, and a member's central `send { to [ y ] }`, which `buildSelfRankLayers` places before the group's inherited `send { to [ x ] }`, covers y alone. A kept list that covers some peers and not others splits them; which string of it matched does not matter, so one list naming 300 peers by exact path keeps them together. Verified (re-read 2026-12-08): `pathCoversParticipant` and `anyPathCoversParticipant` return a boolean, and the pairwise loop of `compileDeliveryAndSendIndices`, `populateReplacedSendDefaults` and `populateCLISendDestinations` test coverage against the rule's resolved `ToPaths` or `FromPaths` only and record nothing about which pattern matched |
| `bus { participant <path> }` | Selects the block (`applyCentralOverrideToInput`); after selection only the block content and its source string matter |
| `CreatedBy`, `GrantedEndpoints` | Become exact-path `BusExtraSendTarget` on the endpoint (`recordCreatedPeerSendGrants`, `matchExtraSendTarget`): identity of the created peer as a destination (re-read: `buildDeliveryGraph`) |
| `InheritedRIB` | Content only |
| `rib { to / from }` | Content only (`resolveRIBFromLayers`) |
| `ParentPath` | Group identity |
| `OwnerEndpoint` | Yes: the plugin that owns the participant. The offline compile sets it to the declaring plugin's name on each participant node (verified: `CompileOfflineBusFromTree` input literal, `collectOfflineNodeTemplates`); `compileParticipantFilter` copies it, else `EndpointName`, into the filter; `ResolveAuthenticatedSender` authorizes a sender stamp on it. Part of the class key verbatim, so nodes owned by different plugins never share a class. Empty for a BGP peer (verified: the peer literal of `buildDeliveryGraph` does not set it) |
| `EndpointName`, `PureContainer`, `Dissemination`, `Claims`, `Required`, `RuntimeReceiveTags`, `ExtraSendTargets` | Singleton triggers: an input with any of them set is a class of one (see Class key) |
| `RIB` | Content, and in practice empty: no non-test code sets it on an input (verified: grep of `RIB:` and `.RIB =` in every non-test file naming `BusParticipantInput`); `buildSelfRankLayers` folds it into the own block, so it is part of the key with the block |
| `DisseminationExplicit` | Endpoint-only: set on endpoint inputs in `autoload_reasons.go` and `delivery_graph.go`, read only in the endpoint loop of `buildDeliveryGraph` (verified by grep and read); endpoints are singletons, so it never reaches a multi-member class |
| Provenance strings | Yes today, for every peer that has a block of its own: a central entry carries `bus > participant <path>` with the path it is written on (verified: `ParseBusConfig` in `internal/component/plugin/bus_config.go`), and an own block carries `<path> > bus` (verified: `buildDeliveryGraph`, the defaults of `buildSelfRankLayers`). Every peer `ze exabgp migrate` converts has its own central entry, and every peer that writes an identical own block has its own source string. Under this design the key abstracts the participant's own path in these strings (see "Templated provenance"), so they no longer split |
| `SecondaryPaths` | A lookup alias and a pattern target |
| `SourceOnly` | Content flag (re-read: the `dInput.SourceOnly` skip in the pairwise loop) |
| `SessionFacts` | Read only in owner resolution, never by `compileBus` |
| Role claimants | Endpoint properties, never peer properties |
| Self-exclusion | Uniform: every participant skips itself (re-read: `if i == j` in the pairwise loop) |
| Compile error text | Names the first offending member in path order: a projection |
| `Addr`, `Name`, `Dynamic` | Projection only |

**Behavior to preserve:**
- Every public answer of `CompiledBus` and `DeliveryGraph`, byte for byte: filter flags, rules, origins, resolved lists, `MaySend` for every pair, `Receivers` for every key, `Edges`, `InspectEdges`, `Inspect`, `Stage2FilterFor`, `PeerRIBState`, `ResolveDisseminationOwner`, validator errors and compile error text.
- The `show event delivery` JSON and the Stage 2 `rpc.BusParticipantFilter` a plugin receives.
- The zero-allocation contract of the dispatch path: `filterReceiversByCompiledSender` admits receivers with no allocation when no receiver carries a runtime tag filter.

**Behavior to change:**
- The compile cost and the stored size: from O(P^2 x M) to O(C^2 x M) plus a linear term in P, for C distinct peer configurations.
- `CompiledBus.Receivers` stops returning a stored P-1 slice (the one contract change, see Design).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Tag interner | `bus_tag_intern.go` `NewTagInterner` | Interns tag names and values for the matchers | Does not apply: unchanged, classes share matchers by pointer |
| Duplicate-path and secondary-path checks | `bus_filter.go` `compileBus`; `delivery_graph.go` `buildDeliveryGraph` `seenPaths` | Refuse a duplicate canonical path and a secondary path on two participants | Extends: they become the checks of the identity table, same error text |
| Parent containers | `compileBus` `parentContainers`; `buildDeliveryGraph` pure container inputs | A group path is a container participant that carries inheritable blocks | Extends: the container stays one participant (a singleton class), its members become one class when their keys match |
| Bus block equality | `internal/component/plugin/bus_config.go` `BusBlockEqual` | Compares two bus blocks | Does not apply: it compares lists as sets, and outputs keep the written order (inferred), so the class key encodes lists in written order instead |
| Per-participant compile and pairwise materialisation | `compileBus` steps 1 to 3, `compileDeliveryAndSendIndices` | One filter per participant, one pairwise pass over every participant pair | Replaces: deleted and rewritten per class, with no second route kept (`ai/rules/no-layering.md`) |
| Per-peer delivery view | `delivery_graph.go` `populatePeerDeliveryFromCompiled`, `peerDelivery` | Builds one view per peer by walking the whole delivery index | Extends: built once per class and shared by pointer; the per-peer entry keeps the projected fields |
| Dissemination source scan | `dissemination.go` `disseminationSource` | Scans every peer and template for a complete source grant | Extends: scans classes, since the answer is a class property |
| Shared role graph (step 1) | `dissemination.go` `ResolveDisseminationOwnerWithRIB`, `roleGraph` | Compiles the role graph once per input generation | Does not apply: step 2 sits below it in `buildDeliveryGraph`, so the role graph becomes cheaper with no change to step 1 |
| Rule provenance | `bus_filter.go` `BusRuleOrigin.Sources`; `bus_config.go` `ParseBusConfig`; `delivery_graph.go` `buildDeliveryGraph` | Carries the concrete config location of each compiled rule, naming the participant's own path for its own and central blocks | Extends: stored templated per class, projected per participant by the accessors |
| Peer-class dedup | none | No peer-class deduplication exists today | Does not apply: nothing to extend |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `bus_filter.go`, `delivery_graph.go`, `dissemination.go` | "it keeps the line intact" | agrees | The `\| implied` view reads the compiled bus through `autoload_reasons.go`; its answers stay byte-identical, so the display does not change |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Everything on the bus is a participant named by its configuration path" | agrees | Every peer stays a participant with its own path in the identity table; a class is an internal grouping of participants whose compiled answers are equal |
| `docs/architecture/api/architecture.md` | Design decisions | same | "replaces the destinations its messages have by registration; it never adds to them" | agrees | The semantics of `send > to` are unchanged; a list that names one peer puts that peer in its own class through the coverage signature |
| `docs/architecture/api/architecture.md` | Design decisions | same | "limits who may address a participant" | agrees | `receive > from` is evaluated per class pair with the same rule; absent still means everybody |
| `docs/architecture/api/architecture.md` | Design decisions | same | "absent means everything declared, empty means nothing" | agrees | Allow-lists are part of the class key and compile as today |
| `docs/architecture/api/architecture.md` | Design decisions | same | "compile into one filter per participant" | agrees | Each participant still has exactly one filter: the class filter value, read with its own identity. Disagreements are refused at commit with the same text, naming the first member in path order as today |
| `docs/architecture/api/architecture.md` | Design decisions | same | "The bus does not arbitrate between participants" | agrees | No arbitration is added; classes change cost, not who receives |
| `docs/architecture/api/architecture.md` | Design decisions | same | "One display shows every registered default beside what the operator wrote" | agrees | `show event delivery`, `ReplacedDefaults` and origins are expanded per member and stay byte-identical |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Keep allowing plaintext gNMI on loopback" | agrees | The design does not touch any listener |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | `rib` lines stay bus participant properties; their content is part of the class key and `PeerRIBState` is a class value |
| `docs/architecture/api/architecture.md` | Design decisions | same | "The rail is chosen per NLRI and per destination peer" | agrees | The rail choice is the reactor's; the delivery graph it reads answers the same per peer |
| `docs/architecture/api/architecture.md` | Design decisions | same | "The compile itself is then to be keyed on the distinct peer configurations rather than on the peers" | agrees | This spec is that step: the delivery graph, and with it the role graph, compiles over classes of equal peer configuration. Equal means equal content with the participant's own path abstracted in provenance strings ("Templated provenance"), and covered by the same resolved target lists, the one list per owner, direction and message the compile keeps, rather than by the same strings (coverage signature), so the peers a migrated ExaBGP script names by exact path and gives each a central entry merge, and so do peers writing the same own block. What stays linear in P is identity (one table entry, one key encoding and one signature walk per peer), not compile: no filter, rule, index entry or edge is built per member ("Why the remaining linear term is within the ruling") |
| `docs/architecture/api/architecture.md` | Facts | page this spec relies on | "When the delivery graph is compiled, a participant takes the central `bus { participant <path> }` entry written on its own path, else the entry on the first of its secondary paths that has one, such as `/bgp/ip/<address>` for a BGP peer. Where the compilation applies a parent's entry, the participant takes as its parent's block the entry on its parent's path, else the entry on the nearest ancestor of its own path. A member of a dynamic group, whose path is `/bgp/group/<name>/peer/<peer>`, therefore takes the entry on the group's path `/bgp/group/<name>`, which is the path of the group's template." | agrees | The class key is taken after `applyCentralOverrideToInput` has chosen each participant's entries, so two peers whose chosen entries are equal in content are one class whatever path the entry was written on; the template rule abstracts only the participant's own and secondary paths, so an entry chosen from a parent or ancestor stays verbatim and is shared by every member that inherits it |
| `docs/architecture/api/architecture.md` | Facts | row this spec adds | "Under the registered defaults every BGP peer has a compiled delivery edge to every other BGP peer for `bgp:update` and `bgp:refresh`. The BGP subsystem declares both messages as sends and as receptions, with no default destinations and no `from`; the send names and the event names are the same strings (`update`, `refresh`); and the compile tries every sender's send rule against the receive rule of every other participant. No page says whether these edges are intended." | agrees | The source of the P^2 output; the class pairing with itself reproduces these edges per member pair, and Q-1 asks whether they are intended |
| `docs/architecture/api/architecture.md` | Facts | row this spec adds | "`compileBus` takes one `BusParticipantInput` per participant. For a BGP peer, `buildDeliveryGraph` fills `Path`, `SecondaryPaths`, `ParentPath`, `Sends`, `Receives`, `OwnBlock`, `OwnOrigin`, `OwnSource`, `InheritedRIB`, `InheritedRIBSource` and `SourceOnly`, and `applyCentralOverrideToInput` fills the bus-side and parent bus-side blocks and their sources. Of these, the values that name the peer itself are its paths (`Path`, `SecondaryPaths`), its `ParentPath` and its source strings; the blocks, the declarations and `SourceOnly` are content. An endpoint's `ExtraSendTargets` names a created peer by its exact path. The offline compile behind the implied view builds one input per participant node a plugin declares, with `OwnerEndpoint` set to the name of the plugin that declared the node and that plugin's whole sends and receptions; `compileParticipantFilter` copies `OwnerEndpoint` (else `EndpointName`) into the filter, and `ResolveAuthenticatedSender` lets an endpoint stamp a sender path only when the filter of that path names it as owner. No non-test code sets the input's `RIB` field, and `DisseminationExplicit` is set and read only for endpoints. The input has no field for a peer's address, name, dynamic flag or session facts: `NewDeliveryGraphFromCompiled` keeps those per peer, outside the compile." | agrees | The class key holds exactly these: content verbatim, `ParentPath` and `OwnerEndpoint` verbatim, the paths through the coverage signature, the source strings templated; address, name, dynamic flag and session facts are projected per peer. How compile stages that are not yet read use these fields stays risk R-3 and is checked at implementation step 1 |
| `docs/architecture/api/architecture.md` | Facts | row this spec adds | "A central `bus { participant <path> }` entry carries the source string `bus > participant <path>`, with the path the entry is written on. A participant's own `bus` block carries `<path> > bus`, with its own path: `buildDeliveryGraph` writes it for a group member's own block, `buildSelfRankLayers` writes it when the input names no source, and the configuration check and the reactor write the same form from the peer's bus path. An inherited `rib` layer whose input names no source carries the bare participant path (`buildFullLayerStack`); the reactor names a created peer's inherited lines `peer creation by <endpoint path>`. The compile copies these strings into the origins of the compiled rules (`BusRuleOrigin.Sources`), which the delivery display, the implied view, the doctor fixes and the refusals print. One more string names a created peer: the send grant `recordCreatedPeerSendGrants` records on its creator and on each granted endpoint, an exact-path extra send target whose source is `peer creation of <peer path>`, followed by ` by <endpoint path>` when the peer has a creator. It is no origin: `matchExtraSendTarget` returns it for that peer alone, and the compile stores it in the endpoint's send rule as the `ExtraTargetSources` value keyed by the peer's path." | agrees | The template rule recognizes exactly the three self-naming forms this fact lists, and the projection table lists the readers it names; `peer creation by <endpoint path>` names another participant and stays verbatim. `peer creation of <peer path>` is never templated: it is an `ExtraTargetSources` value on the endpoint, a singleton, keyed by the created peer's own path, and the exact-path grant is that peer's own signature entry, so the peer it names is always a class of one (Known Limitations) and the value is read per destination path, as today |
| `docs/architecture/api/architecture.md` | Facts | row this spec adds | "`ze exabgp migrate` writes, for each script endpoint, a `send { to [ ... ] }` list naming the exact path of every peer the script feeds, and a `receive { from [ ... ] }` list naming every fed peer whose `api` block grants it a message, with an `allow` list of those messages and a per-message `from` list or direction tag where a message reaches only some of those peers or one direction. When no fed peer's `api` block grants a message, it writes `receive { from [ none ]; }` and no `allow` list. For every converted peer it writes a central `bus { participant <peer path> }` entry holding `rib { to disable; from enable; }`, one per peer, in sorted order." | agrees | The shape AC-9 (i) builds. Each fed peer is named by its own exact path in the endpoint's lists, and the signature is the set of covering resolved lists, not of matching strings. The endpoint writes one block-level `to` and no per-message `to`, so for every message it sends the precedence keeps that block list and every fed peer gets the same entries; the block-level `from` (or `from [ none ]`, which covers nobody) does the same for every message without a per-message `from`; and each converted peer's central entry holds only `rib` lines, so its own lists stay the registered ones. The fed peers merge. A per-message `from` list that names only some fed peers is the list kept for that message, which splits those peers from the rest (Known Limitations) |
| `docs/architecture/rib-transition.md` | Facts | page this spec relies on | "A process is a peer's ordinary selected-output owner only when that peer grants it the destination set of its dissemination declaration, does not carry `rib { from disable; }`, and at least one node of the delivery graph, which may be the destination itself, grants it the declaration's whole source set. For `bgp-rib` the source set is the peer's received updates and its state. Only the nodes the graph was built from are walked as sources: configured peers, kept runtime-created peers, and one `SourceOnly` node per dynamic group's template in both the load/reload graph and the live graph the reactor publishes (`publishDeliveryGraphLocked`). A bus endpoint that produces routes and a redistributed protocol are not nodes, so neither makes a process an owner. A validator runs before the resolution, in the configuration check, in the reactor's load and reload and at a process start. For the ordinary role holder, `validateDisseminationProcess` passes over any node carrying `rib { to disable; }` on the "no complete source" and "incomplete source grants" checks as a stated opt-out of the source half: a configuration whose peers all carry `rib { to disable; from enable; }` is therefore accepted and every peer resolves no ordinary owner. A narrowed bus rule without `rib { to disable; }`, and an explicit role claimant whose source was cut by a narrowed bus rule, remain refused (`TestDisseminationSettingsPreservesUnreadDynamicSources`, `TestDisseminationValidatorTakesRIBToDisableAsOptOut`)." | agrees | The source scan walks classes instead of peers, and a class exists only when at least one node the graph was built from belongs to it, so the set of grants seen is the same set of nodes; the `rib { to disable; }` opt-out is a class value because `rib` content is part of the key. No endpoint or protocol becomes a node |
| `docs/architecture/rib-transition.md` | Facts | page this spec relies on | "A running peer's ordinary owner is resolved over one unified node set (running peers plus `SourceOnly` dynamic-group templates) across load, reload, runtime peer creation/removal, and live session snapshots. Both readers — `offerOriginBatch` (reading `peer.settings.DisseminationOwner`) and state/refresh projections (`selectedDestinationStateForSession`, reading `peer.selectedOwnerSnapshot()`) — agree for the life of a session. `publishDeliveryGraphLocked` includes `SourceOnly: true` template nodes from `r.dynamicGroups`; `AddDynamicPeerWithGrant` and `RemovePeer` call `reconcileRunningDisseminationOwners` to re-resolve every running peer's owner and re-establish (`Cease / Other Configuration Change`) only the running peers whose effective owner changed. A live session snapshot reads the role graph the plugin server compiles once per input generation over that same published node set (`roleGraph`), so sessions of one generation share one compile; a destination that is not exactly one node of the set compiles an isolated graph over the same nodes." | agrees | The node set is unchanged: the class compile groups the same nodes, so the unified set, the shared role graph and the isolated build all see the same nodes; a `SourceOnly` template keeps its flag in the key and so stays apart from live members |
| `docs/architecture/api/architecture.md` | The model | page this spec modifies | "Every message is judged at the bus when received from its sender against both participants' compiled filters" | agrees | The section gains the class compile as how one filter per participant is computed, with no change to the model |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived by `./le spec design documents` | "Every engine operation names the message it carries" | agrees | No engine operation is added; the profile of a plugin identity comes from its endpoint filter, and endpoints stay singleton classes with the same filter |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "never drops events on queue overflow" | agrees | Delivery queues are untouched; each event reaches the same receiver set |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "is dropped when it fails, and ze starts without it" | agrees | Plugin start policy is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "mints one internal, non-wire boolean grant" | agrees | No grant is added; the class key reads no process grant |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject and stops" | agrees | No command or pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the command before it" | agrees | The `show event delivery` answer is byte-identical, so every pipe over it answers the same |
| `docs/architecture/api/commands.md` | Design decisions | derived | "reserve storage for its restart marker before it is needed" | agrees | Graceful-restart storage is untouched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a list holding a single object renders vertically" | agrees | Rendering is untouched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "so BGP peer `capabilities` and `statistics` views live on `show bgp` alone" | agrees | The row of 2026-12-08 that retires `show bgp peer` and `show bgp family` into `show bgp`. This design adds no `show bgp` subcommand, view or pipe and changes no BGP view; `show event delivery`, the one answer it reaches, is not a `show bgp` subject and stays byte-identical |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are declarative through configuration editing" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "they change the machine's state directly" | agrees | The shell interface commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree" | agrees | No subject or subcommand is added; `show event delivery` keeps its tree |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are standard pipe commands across subjects" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "fits the terminal horizontally" | agrees | Rendering is untouched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | The design adds no identity-keyed answer. `show event delivery` answers two lists, `Inspect()` a `[]PeerEdges` of per-peer rows and `InspectEdges()` a `[]DeliveryEdge` (verified: `delivery_graph.go`, `handleShowEventDelivery`), and both stay byte-identical. The per-peer entry the class compile adds is an internal lookup, never an operational answer |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Carry both fields with distinct meanings on all five commands" | agrees | The `show bgp` peer rows are untouched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "nested attribute lookup" | agrees | Route payloads are untouched |
| `docs/architecture/web-interface.md` | Design decisions | derived | "refuse to start Looking Glass unless auth-mode" | agrees | The looking glass is untouched |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Login form + session cookie (matching the web UI)" | agrees | Web authentication is untouched |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | Web authentication is untouched |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Enforce each authenticated user's RBAC profile" | agrees | Command authorization is untouched |
| `docs/architecture/web-interface.md` | Design decisions | derived | "is sent to the login page and returned to the page it asked for after login" | agrees | Web authentication is untouched |
| `docs/architecture/web-interface.md` | Design decisions | derived | "and the leaf that holds its value" | agrees | No `auth-mode` leaf changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | The looking glass is untouched |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The looking glass is untouched |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "installs it on the running listener at that reload" | agrees | Managed listeners are untouched |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "An authorized operator can commit the first or a later version" | agrees | Fleet editing is untouched |
| `docs/architecture/route-selection.md` | Design decisions | derived | "resolves next hops against directly connected networks" | agrees | Next-hop resolution and plugin loading are untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "starts each declared external program in query mode, never its run loop" | agrees | The offline compile (`CompileOfflineBusFromTree`) keeps reading the declarations it reads today; only the compile behind it changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only" | agrees | Config printing is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "prints its entry on the list's own line" | agrees | Config printing is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "is not shown in the view under that context's path" | agrees | Editor hints are untouched |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Every peer keeps its own path in the identity table, so two peers never share a key there either |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Egress attribute handling is untouched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together" | agrees | RIB output order is untouched; the class compile changes no delivery order because the receiver lists keep their path order |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Data-plane verdicts are untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "is refused at daemon start as well as at commit, reload" | agrees | Start, commit, reload and validate keep running the same compile, so a bus compile error keeps one verdict at each |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation" | agrees | The firewall verifier is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Filter chains are untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "exposed in two authoring forms" | agrees | Policy syntax is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "never external plugin RPCs" | agrees | Built-in chain steps are untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "use standard last-write-wins folding" | agrees | Next-hop folding is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Next-hop sets are untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Next-hop handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "is published through one queryable implied-filter seam" | agrees | The implied-filter seam is untouched; the bus part of `\| implied` reads the same answers |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts." | agrees | No start refusal is added; a compile error keeps today's text and handling |
| `docs/architecture/core-design.md` | Design decisions | derived | "is superseded for the start" | agrees | Data-plane mismatch handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "hold for the additional services only" | agrees | Which services hold the boot is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | Boot failure handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "reaches the peers without the reactor lock" | agrees | The reactor's published peer list and its locks are untouched; the class compile runs inside the plugin server and takes no reactor lock |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Peer failures keep being reported for the affected peers; a compile error in a many-member class names the first member in path order, as today |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour" | agrees | The reload comparison of `PeerRIBState` before and after stays per peer; the class value answers the same for each member |
| `docs/architecture/core-design.md` | Design decisions | derived | "are leaf-lists, so the config editor adds" | agrees | Firewall syntax is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through" | agrees | MPLS programming is untouched |
| `docs/features/interfaces.md` | Design decisions | derived | "claims every discovered device by default" | agrees | `ze init` is untouched |
| `docs/features/interfaces.md` | Design decisions | derived | "takes only an explicit answer" | agrees | `ze init` is untouched |
| `docs/features/interfaces.md` | Design decisions | derived | "are declarative through configuration editing" | agrees | No interface command is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "store the hash of the yang we pre-compiled" | agrees | The YANG cache is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | The YANG cache is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "follow shell key conventions" | agrees | CLI keys are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No YANG node is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No YANG node moves |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Standardize all BFD clients on the BGP form" | agrees | No BFD grammar changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "answers a route refresh the way ExaBGP does" | agrees | `rib from disable` keeps its meaning: it is part of the class key and `PeerRIBState` answers the same per peer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Neighbor inspection is untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Endpoints stay singleton classes with today's filters |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The `rib` lines migration writes compile as today. Each converted peer's identical central entry on its own path is templated ("Templated provenance"), and the script endpoint's block-level `to` and `from` lists, which name every fed peer by exact path, are the lists the compile keeps for every message without a per-message list, so each fed peer gets the same signature entries (Class key, coverage signature), and the peers one script feeds with one feed shape form one class (AC-9 (i)) and each still names its own entry in every answer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request" | agrees | Event encoding is untouched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The token-position rule for operational commands stays unchanged" | agrees | The row of 2026-12-08 that folds `show bgp family` into `show bgp \| limit family`. The design adds, removes and moves no command token or subcommand, so the token-position rule and the `show bgp` folding are untouched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | No config path changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived | "After the configured offline grace period from declaration" | agrees | Fleet alarms are untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Listeners are untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared" | agrees | Certificate selection is untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from starting" | agrees | Listeners are untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "and the people calling it choose which to use" | agrees | The looking glass is untouched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time" | agrees | Refusal accounting is untouched |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | UPDATE building is untouched |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row" | agrees | Replay and revision handling are untouched |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | Graceful-restart config is untouched |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement" | agrees | Community handling is untouched |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "is not dropped by the Suppress" | agrees | Community handling is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Restore is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "stage the selected configuration with its filter inputs" | agrees | Restore is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Keep the BGP graceful-restart marker beside the database" | agrees | The restart marker is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | No dampening is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "runs the first flip immediately" | agrees | Re-advertisement timing is untouched; an interface event compiles no delivery graph (step 1 ruling) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "is the candidate family toward the peer whose answer changed" | agrees | Re-advertisement scope is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "A peer's link scope is published by the watch fan-out" | agrees | Link scope publication is untouched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "checks only the kernel capabilities it actually requires" | agrees | No interop suite changes; the work has no wire-visible change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Interop fixtures are untouched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | Interop fixtures are untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A config load or reload, a runtime peer creation or removal, a dynamic peer admission: each builds `[]DeliveryPeer` and calls `buildDeliveryGraph` (reactor publication, the configuration check in `bgp/config`, the read-only preview, `CheckDisseminationSource`, the role graph of step 1). The offline `| implied` view and graph edges compile through `CompileOfflineBusFromTree` (`autoload_reasons.go` `provideImpliedBus`, `provideGraphBusEdges`), which reaches `compileBus` too (verified: it ends in `CompileBus(NewTagInterner(), inputs)`).
- Format at entry: `DeliveryPeer` values and the central `plugin.BusConfig`, then `[]BusParticipantInput`.

### Transformation Path
1. `buildDeliveryGraph` turns each peer into a `BusParticipantInput` after central-override resolution (unchanged).
2. New: the identity table maps every canonical and secondary path to a participant. The content key of each participant (its class key without the coverage signature) is computed from its input (see Design).
3. New: `buildSelfRankLayers` runs once per content key, then the resolved per-message target lists are computed once per content key, then each participant's coverage signature, and with it its class ("Resolved lists before the pairwise pass").
4. New: `compileParticipantFilter` runs once per class, on its lowest-path member, classes visited in that order, over the layer stack and resolved lists of step 3.
5. New: the pairwise pass runs over class pairs; the delivery and send indices are keyed by sender class; a send entry holds a destination-class set.
6. `NewDeliveryGraphFromCompiled` builds one shared delivery view per class and one small per-peer entry that points at it.
7. Readers ask by address or by path; a per-peer list is expanded from the class on demand.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | Stage 2 `rpc.BusParticipantFilter` from `Stage2FilterFor`: same bytes | No, proven by the golden dump |
| Daemon ↔ CLI/API client | `show event delivery` JSON from `InspectEdges` and `Inspect`: same bytes | No, proven by the golden dump and the existing `test/plugin/bus-*.ci` |
| BGP component ↔ plugin server | `DeliveryGraph` and `CompiledBus` methods, in process | Yes: reader census above |

### Changed-Wire Census

No wire changes. The two outputs a reader outside the plugin server parses are
preserved byte for byte, and the rows below record their writers and readers.

**Search evidence:** scope `internal/`, `cmd/`, `pkg/`, `test/`; terms `InspectEdges`, `Inspect()`, `Stage2FilterFor`, `BusParticipantFilter`, `show event delivery`; positive control `handleShowEventDelivery` in `internal/component/cmd/show/show.go` (found); `.ci` readers `test/plugin/bus-delivery-origins.ci`, `bus-lifecycle-deliveries.ci`, `bus-dormant-reception.ci`, `bus-route-server-display.ci`, `bus-aliased-forked-state-doctor.ci` (found by grep for `show event delivery`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `show event delivery` JSON | writer | `internal/component/cmd/show/show.go` `handleShowEventDelivery` over `DeliveryGraph.InspectEdges`, `DeliveryGraph.Inspect` | read: the handler returns `edges` and `peers` from the two methods | Preserve: the expansions sort by path as today; goldens prove it |
| `show event delivery` JSON | reader | operators and API clients; `test/plugin/bus-*.ci` listed above | grep for the command in `test/` | Preserve: no expectation changes |
| Stage 2 bus participant filter | writer | `internal/component/plugin/server/delivery_graph.go` `Stage2FilterFor` | located by symbol; it projects an endpoint's compiled filter | Preserve: endpoints are singleton classes; goldens prove it |
| Stage 2 bus participant filter | reader | `pkg/plugin/rpc` `BusParticipantFilter`, any plugin in any language | the type is the wire contract (`ai/doors/plugin-infra.md`) | Preserve: no field changes |

### Integration Points
- `buildDeliveryGraph` - stays the single entry; the class compile sits inside `compileBus`.
- `ResolveDisseminationOwnerWithRIB` and `roleGraph` (step 1) - unchanged; they call the cheaper compile.
- `filterReceiversByCompiledSender` - switches to the stored endpoint list.
- The bus requirement checks of `internal/component/bgp/config` (`diagnoseMissingReceive`, `diagnoseMissingSend`) - switch from `slices.Contains(r.ResolvedPaths, ...)` to the constant-time "resolves" check.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every graph still comes from `buildDeliveryGraph` and `compileBus` |
| No unintended coupling (components stay isolated) | Yes | The class key reads `BusParticipantInput` fields only; no BGP name enters `plugin/server` |
| No duplicated functionality (extends existing, does not recreate) | Yes | The per-participant compile is deleted, not kept beside the class compile |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Members share the class filter and the class delivery view by pointer |
| Registration over hardcoding, outbound | Yes | No command, view or handler is added |
| Registration over hardcoding, inbound | Yes | The singleton test reads input fields (`Dissemination`, `Claims`, `Required`, `RuntimeReceiveTags`, `ExtraSendTargets`, `EndpointName`, `PureContainer`); it names no plugin, message or path. Lists searched: none gains a name |

## Design

The proposed design, from a strongest-tier design read on 2026-12-08. Claims
are verified at the producer unless marked inferred.

### Shape

The compiled bus holds classes. Identity is one table that maps every path to a
participant and every participant to its class. A per-peer list is expanded from
the class when a caller asks for it.

### Class key

Two peers are in one class when all of these are equal:

| Part | Encoding |
|------|----------|
| `Sends`, `Receives` declarations and `SourceOnly` | As declared |
| `ParentPath` | Verbatim |
| `OwnerEndpoint` | Verbatim: two participants owned by different plugins are never one class, so each keeps its own owner for `ResolveAuthenticatedSender` and the filter's `owner-endpoint` |
| Layer inputs after central-override resolution | Verbatim, in written order, with origins and templated source strings (see "Templated provenance"): own block, bus-side block, parent bus-side block, inherited RIB |
| Coverage signature | The set of (owner content key, direction, message) whose RESOLVED target list covers the participant under `pathCoversParticipant`, plus each extra-target entry that matches it exactly. An owner's resolved list for one direction and declared message is the one list the compile keeps for it: the `ToPaths` or `FromPaths` of its per-message rule after precedence (`resolveMessageTargetsFromLayers`: member per-message, member block, parent per-message, parent block), else its declared `DefaultDestinations` or `From` (`compileParticipantFilter`). A list the precedence drops covers nobody, so two peers that different lists of one owner name get different signatures. A resolved rule with no list (`ToAll`, `FromAll`) or with `none` covers every participant or none alike and adds no entry. The owner content key is the owner's class key without its signature for an input that can share a class, and the owner's path for a singleton input. Owners with one content key have equal resolved lists, because the lists are a function of the layers and declarations the content key holds, so the lists are computed once per content key ("Resolved lists before the pairwise pass") and P equal-content peers that each own a list naming a shared prefix add one entry to each signature, not P (R-9). One endpoint `to` list naming 300 peers by exact path is one resolved list covering all 300, so they merge. Computed by walking the ancestors of the participant's few paths against a map from target string to the resolved lists that hold it |

These are always singleton classes: endpoints, pure containers, and inputs with
`Dissemination`, `Claims`, `Required`, `RuntimeReceiveTags` or
`ExtraSendTargets`.

Projected per peer, never part of the key: `Path`, `SecondaryPaths`, `Addr`,
`Name`, `Dynamic`, `SessionFacts`, and the concrete source strings.
`OwnerEndpoint` is in the key, so it is a class value and never projected.

### Templated provenance

Without this, the key would hold source strings that name the peer, and every
peer with a block of its own would be a class of one. Two shapes are common
and both would stay O(P^2): every peer `ze exabgp migrate` converts, which gets
its own `bus { participant <own path> }` entry with the same two `rib` lines
(`docs/architecture/exabgp-bridge.md`, `## Design decisions`, 2026-12-05) and
is named by exact path in its script endpoint's `to` and `from` lists, and
peers that each write the same own block. The endpoint lists are handled by the
coverage signature over resolved lists (Class key); the central entries by
this rule.

| Step | Rule |
|------|------|
| Template | In each input source string (`OwnSource`, `BusSideSource`, `ParentBusSideSource`, `InheritedRIBSource`) and each default the compile writes in their place (`buildSelfRankLayers`: `<path> > bus` and `bus > participant <path>`; `buildFullLayerStack`: the bare participant path for an inherited `rib` layer with no source), a string of exactly the form `<own path> > bus`, `bus > participant <p>` or `<p>` alone, where `<p>` is the participant's own path or one of its secondary paths, is replaced by a slot that names which of its own paths it held. Any other string stays verbatim: a group's `/bgp/group/<name> > bus`, a parent's or ancestor's central entry (`buildFullLayerStack` writes `bus > participant <parent path>`, which names the parent, shared by the class through the verbatim `ParentPath`), `peer creation by <endpoint>`. A string that names another participant is never templated |
| Key | The class key compares the templated strings. Two peers whose blocks are equal in content and whose sources differ only by their own path are one class |
| Compile | The class compiles once on its lowest-path member with that member's concrete strings, so errors and their text are today's. The compiled origins (`BusRuleOrigin.Sources`) are then stored templated with the same rule |
| Projection | Every reader of an origin gets the asking participant's concrete strings back: the slot is filled with that participant's own path or the secondary path the slot names. Strings with no slot are shared as stored, with no allocation |

The readers that need the projection (found by grep for `Sources`, `OwnSource`,
`BusSideSource`, `ParentBusSideSource`, `InheritedRIBSource` and `BusSource`,
non-test files, 2026-12-08, and read at the use):

| Reader | Directory | What it prints or decides |
|--------|-----------|---------------------------|
| `InspectEdges` through the source chooser (reads `ToOrigin`, `AllowOrigin`, `FromOrigin` and tag origins `Sources`) | `plugin/server` | `show event delivery` edge sources |
| `Inspect` (per-peer process origins) | `plugin/server` | `show event delivery` peers |
| The implied view (`autoload_reasons.go`, origin labels and `RIBCutOrigin`; `provideImpliedBus`) | `plugin/server` | `show config running \| implied` reasons |
| `firstOriginSource` | `plugin/server` (`bus_op_gate.go`) | the refusal text of a bus operation |
| The runtime tag check that reads `ReceiveAllowOrigin.Sources` | `plugin/server` (`bus_runtime_tag.go`) | its diagnostic |
| The commit refusals built from rule origins (`busRefusal5Error` and the other refusals of `compileParticipantFilter`) | `plugin/server` | commit and reload errors; produced on the concrete representative, so already concrete |
| `formatRuleSources` over `AllowOrigin`, `ToOrigin`, `FromOrigin`, `RIBToOrigin` | `bgp/config` | configuration-check refusals and their fix lines |
| The doctor fixes that read `origin.Sources` (`doctor_refusal_bus.go`, `doctor_recovery_owner.go`) | `bgp/reactor` | `ze doctor` findings and fixes |
| The JSON of `CompiledParticipantFilter` and its rules (`sources` keys), and the Stage 2 projection | `plugin/server` | any answer that serializes a filter |

The projection sits in the accessors of `CompiledBus` that hand a filter or a
rule to a reader (implementation step 4), so no reader computes it itself.

### Why the remaining linear term is within the ruling

The ruling forbids a compile whose cost grows with the number of peers sharing
one configuration. Under this design, P peers of one configuration cost one
class compile. What remains linear in P is identity, not compile: one entry
per peer in the identity maps, the encoding of each peer's key, the walk of
its few paths for the coverage signature, and its per-peer delivery entry that
points at the shared class record. No compile stage, filter, rule, index entry
or edge is built per member. AC-3 and AC-4 measure this as a flat core with a
small linear slope.

### Resolved lists before the pairwise pass

The coverage signature needs every owner's resolved lists before the classes
exist, and the classes decide where step 2 runs. Verified at the producer
(`compileBus`, `buildSelfRankLayers`, `buildFullLayerStack`,
`resolveMessageTargetsFromLayers`, `compileParticipantFilter`, read
2026-12-08): the lists can be computed per owner content key between step 1 and
step 2, with no change to compile order or to the first error.

| Order | Stage | Why order and first error stay today's |
|-------|-------|----------------------------------------|
| 1 | Content keys, from each input | A pure encoding; no error |
| 2 | Step 1, `buildSelfRankLayers`, once per content key on its lowest-path member, content keys visited in the order of those members, completing over every content key | Its layers and its one refusal (Refusal 6, `checkSameRankBlockConflict`) read only the input's blocks, `RIB`, origin and sources, which the content key holds or templates, and the shared path tables. The participant that fails first today in path order is the lowest member of its content key, so the first error and its text are today's |
| 3 | New: resolved lists, once per content key on the same member: `buildFullLayerStack` over the completed step-1 layers (its ancestor walk follows `ParentPath`, which the key holds verbatim), then, for each declared message and direction, `resolveMessageTargetsFromLayers` and, when it finds nothing written, the declared `DefaultDestinations` or `From` | Starts only after step 1 has completed. `buildFullLayerStack` and `resolveMessageTargetsFromLayers` return no error and build new slices, and the fallback reads only the input's declarations, so this stage adds no error and writes nothing step 2 reads |
| 4 | New: coverage signatures, then classes | Lookups in the map from target string to resolved list; no error |
| 5 | Step 2, `compileParticipantFilter`, once per class on its lowest-path member, classes visited in that order, over the layer stack of stage 3 | It takes the resolved lists of stage 3 rather than resolving them again, so one computation decides both the signature and the compiled `ToPaths` and `FromPaths`. Its refusals read the class's content, so the first error is today's by the argument of stage 2 |
| 6 | Step 3, `populateReplacedSendDefaults` and the pairwise pass, over class pairs | Reads the compiled rules, as today |

### Per-class compile

| Stage | Today | Under this design |
|-------|-------|-------------------|
| Layers and filter | Step 1 runs `buildSelfRankLayers` over every participant before step 2 runs `buildFullLayerStack` and `compileParticipantFilter` over any | Step 1 once per content key, then the resolved lists once per content key, then step 2 once per class, each on the lowest-path member and in the order of those members ("Resolved lists before the pairwise pass"): step 1 completes before step 2 starts, as today, so the first error of each step is today's first error, text included |
| Pairwise pass | Every participant pair | Every class pair; a class paired with itself means every other member |
| Delivery and send indices | Keyed by sender participant; a send entry holds a destination set of participants | Keyed by sender class; a send entry holds a destination-class set |
| Edges | One per participant pair, `computeEdgeOrigin` per pair | One per class pair, `computeEdgeOrigin` once per pair |
| Dormancy, `toNone` | Per participant | Uniform within a class; the resolved count is the sum of class sizes minus one for self |

### Lookups

| Lookup | How |
|--------|-----|
| By address | `g.peers[addr]` gives a per-peer entry that points at the shared class record: one pointer read, no allocation |
| By path | `pathToIdx` gives the identity, then the class |
| `MaySend` | A probe of the destination-class set, plus "the destination is not the sender" |

### Exact output reproduction

Every per-pair list today is ordered by path. Expanding the members, dropping
self and sorting by path gives the same list. This holds for `ResolvedPaths`,
allowed targets, `Edges()`, `ReplacedDefaults`, dormant receptions,
`InspectEdges` and the Stage 2 projection. `PeerRIBState` and edge origins are
class values. The dissemination owner is resolved per peer with class reads. A
conflict error is formatted with the asking peer's name.

### The one contract change

`CompiledBus.Receivers` can no longer return a stored P-1 slice. Its only caller,
`filterReceiversByCompiledSender`, tests process names, so it splits in two: a
stored endpoint list for dispatch (no allocation, the zero-allocation contract
kept), and an allocating full expansion for inspection.

### Complexity

| Term | Cost |
|------|------|
| Core | O(C^2 x M) for the pairwise pass, plus O(C x (C+E) x M) with E endpoints, plus O(K x M) for step 1 and the resolved lists of K content keys (K at most C) |
| Linear in P | Identity maps, key encoding per peer, signature walk, `disseminationPeers` clone, owner resolution O(processes x declarations x C) per peer |
| P^2 | Only when a caller asks for a P^2 answer, such as `show event delivery` listing peer destinations |

### Risks

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Shared rule pointers: the pairwise loop writes `ResolvedPaths`, `Dormant`, `RIBCutOrigin` and `ExtraTargetSources` on rules | The differential test differs | Argued uniform within a class: `RIBCutOrigin` depends on the sender's `rib to`, part of the key; `ExtraTargetSources` is written only for a sender with extra targets, which is a singleton. The differential test proves it |
| R-2 | Lazy expansions on an immutable snapshot race | `-race` in the package tests | Every lazy expansion is guarded once (`sync.Once` or built at compile) |
| R-3 | Code not yet read changes the key: `bus_runtime_tag.go`, `autoload_reasons.go`, the body of `bus_requirements.go`, `participant_filter_delivery.go`, `read_preview.go`, `compileInboundTagIndex`, `isOrdinaryDisseminationHolder` | An input field read there that the key omits | Read them first (implementation step 1); the dump goldens cover their answers |
| R-4 | The step-1 seam: `ResolveDisseminationOwnerWithRIB` relabels `Addr` and forces `SourceOnly = false` | A role-graph answer differs | Step 2 sits below in `buildDeliveryGraph`; `TestDisseminationRoleGraphMatchesIsolatedBuild` keeps proving the seam |
| R-5 | Same-address peers in the live graph: `g.peers[p.Addr]` is overwritten by the later peer in input order, and the input comes from `publishDeliveryGraphLocked` ranging a map, so the winner looks nondeterministic today (inferred) | A golden that flips between runs | Tests fix the input order; the finding is checked at implementation step 1 and, if confirmed, fixed in this work as a small defect with its own acceptance criterion |
| R-7 | The template rule misreads a source string: templates one that names another participant, or misses one that names self | A golden differs, or AC-9 finds two classes | Template only the three exact self-naming forms (`<own path> > bus`, `bus > participant <own or secondary path>`, the bare own path of `buildFullLayerStack`), and only when the path is the participant's own or one of its secondary paths. A missed self-naming form stays verbatim and only splits classes; a string naming another participant never matches, because the test is equality with the participant's own paths. AC-9 and the dump goldens cover both directions |
| R-9 | Signature size: when every one of P peers owns a resolved list naming a prefix that covers all of them, owner-path identities would give each peer a signature of P entries, O(P^2) in total | The benchmark slope at a shape where every peer writes `send > to [ <group prefix> ]` | Signature entries name the owner by its content key, so equal-content owners, whose resolved lists are equal, add one entry. The differential test proves the merged answers equal the singleton ones |
| R-10 | An output depends on which string of a resolved list matched a participant | A golden differs for a member that a different string of the same list covers | Verified at the producer (2026-12-08): the pairwise loop, `populateReplacedSendDefaults` and `populateCLISendDestinations` test coverage as a boolean against the rule's resolved `ToPaths` or `FromPaths`; `ReplacedDefaults` lists the uncovered receivers' paths, `ExtraTargetSources` is keyed by the destination's own path (a projection per member) and holds the grant's source, which is per extra-target entry and so per singleton; edge origins (`computeEdgeOrigin`), the implied reasons and the delivery display read rule origins, not the matched string. A list the precedence drops is never read by any of them, which is why the signature is built from resolved lists |
| R-8 | A provenance reader is missed and prints the slot or the representative's path | A golden differs on a member that is not the lowest-path one | The projection lives in the `CompiledBus` accessors, not in readers; the dump covers every member of each many-member case |
| R-6 | Dead API: `AllowedDestinations` and `AllowedDestinationTargets` have no caller outside tests | - | Choice C-2 |

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Outputs keep the written order of lists, so the key must too | Inferred from the design read | A set encoding would merge more peers; written order is still correct, only less merging | The dump goldens on a case with reordered lists | unvalidated |
| A-2 | `SessionFacts` are read only in owner resolution, never by `compileBus` | Design read, verified at the producer | A session fact would have to join the key | Grep of `SessionFacts` in `plugin/server` at step 1 | unvalidated |
| A-3 | Every per-pair list today is sorted by path | `compileDeliveryAndSendIndices` sorts `allowedPaths`, `ResolvedPaths`, `ResolvedEndpoints` (re-read) | An unsorted list would need its order kept per pair | The dump goldens | unvalidated |
| A-4 | `populateCLISendDestinations` reads no peer identity beyond what the key holds | Read 2026-12-08: of the destination it reads `SourceOnly` (key) and `Path`, `EndpointName`, `SecondaryPaths` (projected into the per-pair lists), of the sender its resolved `ToPaths`, `ToAll`, `ToNone` and `ExtraSendTargets` (a singleton trigger); peers declare no `cli:` sends by registration | A peer with a `cli:` send would need the key to cover it | Re-read at implementation step 1 against the code then | unvalidated |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Delivery: a peer's events reach the wrong endpoints, or a send is refused or admitted wrongly. The goldens and the differential test exist to catch exactly this |
| How is it reverted? | A single commit revert: no config, wire or state format changes |
| Who else touches this path? | Step 1 (the shared role graph, same package); any spec that changes bus compile rules |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A config with 300 peers in one group, loaded through the configuration check | → | `buildDeliveryGraph` → class compile in `compileBus` | `TestBusClassCompileMatchesDump` (goldens byte-identical) |
| The same compile with a forced one-class-per-participant partition | → | class compile, forced partition | `TestBusClassPartitionDifferential` |
| 70 sessions coming up together | → | reactor publication → class compile → first UPDATE | `test/plugin/filter-wire-batch.ci` in the QEMU guest |
| `show event delivery` | → | `InspectEdges`, `Inspect` over classes | `test/plugin/bus-delivery-origins.ci` (existing, unchanged expectations) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Every hand-built case and every fixed-seed random config of the dump suite | The dump of every public answer per participant (filter flags, rules, origins, resolved lists; `MaySend` for all pairs; `Receivers` for all keys; `Edges`, `InspectEdges`, `Inspect`, `Stage2FilterFor`; `PeerRIBState`, `ResolveDisseminationOwner`, validator errors, compile error text) equals the golden committed from today's code, byte for byte | None: a golden refresh is a test change judged by `ze-test-judge` |
| AC-2 | Random configs, the real partition against a forced one-class-per-participant partition | The two dumps are equal | None |
| AC-3 | P = 1, 10, 100, 300, 1000, 3000 peers at fixed class shapes | The compile benchmark's allocations per op stay flat in the core and grow by a small linear slope in P; each size is a `PerfSamples` row whose ceiling `./le perf samples check` enforces | Time is recorded, not gated: allocations are machine-independent |
| AC-4 | 300 peers inheriting one group and one peer with the same group | The 300-peer graph holds one class for the members; its compile allocates within the linear slope of the one-peer compile | Per-peer identity entries, which are linear by design |
| AC-5 | A peer named alone by path in a `send > to` or `receive > from` list, or by `/bgp/ip/<addr>`; a list naming many peers by exact path; and two peers x and y of otherwise equal content that different lists of one owner name, in the two shapes of the hand-built cases: an endpoint whose declared `DefaultDestinations` cover x and y and whose `send { message <M> { to [ y ] } }` overrides them, and group members that inherit the group's `send { to [ x ] }` and each carry an identical central `send { to [ y ] }` that overrides it | The peer a kept list names alone is its own class; the peers one kept list names together are one class; in both override shapes x and y are DIFFERENT classes, because only the overriding list is kept; all answers match the goldens | A prefix target and a list of exact paths both keep the members they cover together, by design: the signature is the set of covering resolved lists |
| AC-6 | Two peers with one address on different ports, in the live shape and the `DisseminationPeersFromSettings` shape | The answers by address and by path match the goldens, with a fixed input order | The overwrite by the later peer stays today's behavior unless R-5 is confirmed a defect, which then gets its own criterion |
| AC-7 | An event dispatched from a peer with no receiver tag filter | `filterReceiversByCompiledSender` admits the same processes with zero allocations | The inspection expansion of `Receivers` allocates, and only inspection calls it |
| AC-9 | (i) the real migrate shape: one script endpoint whose `send > to` and `receive > from` lists name each fed peer by exact path (`populateEndpointBusFilters`), and each fed peer with its own central `bus { participant <own path> }` entry holding `rib { to disable; from enable; }` (`writeConvertedPeerParticipants`), expected as ONE class for the fed peers, every fed peer granted the same messages: the endpoint writes one block-level `to` and one block-level `from` (`from [ none ]` when no message is granted) and no per-message `to`, so for every message the precedence keeps those block lists, which cover every fed peer alike, and each fed peer's central entry holds only `rib` lines, so its own lists stay the registered ones; (ii) many peers each writing an identical own `bus` block | Each case partitions into ONE class, and the dump of every public answer per peer, source strings included, is byte-identical to the golden from today's code: each peer's origins name its own `bus > participant <own path>` or `<own path> > bus` | None: a peer split off by its source string alone is the defect this criterion catches |
| AC-11 | The offline compile with two plugins whose declared participant nodes have identical content, declarations and templated sources | The nodes stay two classes, one per owner; `ResolveAuthenticatedSender` and each filter's `owner-endpoint` answer as today for each node | None: a node sharing another plugin's owner would let that plugin stamp its path |
| AC-10 | Every reader in the "Templated provenance" projection table | Prints the asking participant's concrete source strings, equal to today's output | Strings with no slot are shared as stored, which is today's text too |
| AC-8 | 70 sessions coming up together on the 8-vCPU guest | The first UPDATE of each session is sent without the 15 to 20 second hold; `test/plugin/filter-wire-batch.ci` passes | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures 300 peers in `group ixp` and starts ze | config → reactor publication → `buildDeliveryGraph` → class compile → sessions send their first UPDATE | `test/plugin/filter-wire-batch.ci` (QEMU guest) |
| 2 | Runs `show event delivery` | command → `InspectEdges`, `Inspect` → expansions | `test/plugin/bus-delivery-origins.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestBusClassCompileMatchesDump` | AC-1: dump of every public answer equals the goldens taken from today's code, hand-built cases and fixed seeds | |
| `TestBusClassPartitionDifferential` | AC-2: real partition against forced singletons, random configs | |
| `TestBusPeerToPeerEdgeUnderDefaults` | Records the Current Behavior finding: two default peers have `bgp:update` and `bgp:refresh` edges to each other | |
| `TestBusClassKeyPartition` | The partition: hand-built cases below land in the expected classes | |
| `TestBusClassReceiversStoredEndpointList` | AC-7: zero allocations on the dispatch path | |

Hand-built cases for the dump and the partition tests: two peers with one
address on different ports (live shape and `DisseminationPeersFromSettings`
shape); a `SourceOnly` template beside group members; an inherited block beside
the same block written on the member; `send > to` and `receive > from` naming one
peer by path and by `/bgp/ip/`; a prefix target; `rib to/from disable` on a peer,
a group and an endpoint; an explicit claimant with session scope beside peers
that differ only in session facts; a created peer with a creator and granted
endpoints; a dynamic member admitted into an existing class, then removed; a
class paired with itself with one member and with many; a compile error in a
many-member class; many migrated peers each with an identical central
`bus { participant <own path> }` entry (AC-9 i), and many peers each writing
an identical own `bus` block (AC-9 ii), both expected as one class; a central
entry written on a peer's `/bgp/ip/<addr>` secondary path beside one written on
its own path; two plugins' offline participant nodes with identical content,
expected as two classes, with `ResolveAuthenticatedSender` answering as today
for each (AC-11); and the two list-precedence shapes of AC-5, each with two
peers x and y of otherwise equal content, both expected as DIFFERENT classes
for x and y: (i) an endpoint that declares a message M with
`DefaultDestinations` covering x and y and carries
`send { message M { to [ y ] } }`, which any plugin may write over its
declared defaults; (ii) group members that inherit the group's own
`send { to [ x ] }` and each carry an identical central
`bus { participant <member path> }` entry holding `send { to [ y ] }`, which
overrides the inherited block.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Class size | 1 to P | P (all peers in one class) | N/A: a class holds at least one member | N/A |

### Benchmark
`BenchmarkBusCompilePeerClasses` in `internal/component/plugin/server`, with one
sub-benchmark per P = 1, 10, 100, 300, 1000, 3000 at fixed class shapes. Each
sub-benchmark is a row of `perf.PerfSamples` (`internal/perf/samples.go`) with
`MaxAllocsPerOp` and `MaxBytesPerOp`, so `./le perf samples check` enforces the
ceilings. A baseline run on today's code is recorded first. `./le perf run`
measures BGP against a DUT and is the wrong tool here.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `filter-wire-batch` | `test/plugin/filter-wire-batch.ci` | 70 sessions come up together and each sends its first UPDATE without the hold, in the QEMU guest | |
| `bus-delivery-origins` | `test/plugin/bus-delivery-origins.ci` | `show event delivery` prints the same edges and origins | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible change; the delivery answers are byte-identical, proven by AC-1.

## Goal Validation

| Goal (from Task) | Evidence | Status |
|------------------|----------|--------|
| The compile cost does not grow with the number of peers sharing one configuration | The pasted `./le perf samples check` output for `BenchmarkBusCompilePeerClasses` at P = 1 to 3000, beside the baseline from today's code | |
| Sessions coming up together are not held by the compile | `test/plugin/filter-wire-batch.ci` passing in the QEMU guest, with the first-UPDATE timing pasted | |
| Delivery answers do not change | `TestBusClassCompileMatchesDump` and `TestBusClassPartitionDifferential` output pasted | |

## Subsystems changed
- `internal/component/plugin/server` - the identity table, class key and coverage signature; the class compile replacing the per-participant compile and pairwise pass; class-keyed indices; expansion accessors on `CompiledBus`; the per-peer entry with a shared class record in `DeliveryGraph`; the class scan in the dissemination source; the `Receivers` split
- `internal/component/bgp/config` - the bus requirement checks use the constant-time "resolves" check instead of a membership test over `ResolvedPaths`
- `internal/component/bgp/reactor` - identity reads of compiled filters (`Path`, `SecondaryPaths`) move to the identity accessors
- `internal/perf` - the benchmark rows with their allocation ceilings

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No config or RPC changes |
| YANG validation constraints | N-A | No leaf added |
| YANG custom validators | N-A | No leaf added |
| CLI commands/flags | N-A | No command changes |
| CLI grammar (keyword before value) | N-A | No command changes |
| Editor autocomplete | N-A | No command changes |
| Functional test for new RPC/API | N-A | No new RPC; existing `.ci` tests cover the outputs |
| Pipe completeness | N-A | No new output |
| Env var registration | N-A | None added |
| Doctor check for runtime dependencies | N-A | No new runtime dependency |
| Doctor code per problem class | N-A | No new refusal; compile errors keep their text and codes |
| Prometheus counters/metrics | N-A | None added |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Internal optimization |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | No | - |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | Stage 2 filter bytes unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | No | - |
| 10 | Test infrastructure changed? | No | The new benchmark rows join `perf.PerfSamples`, which `docs/functional-tests.md` already describes as the one table (source anchor on `internal/perf/samples.go`); no page lists samples by name |
| 11 | Affects daemon comparison? | No | - |
| 12 | Internal architecture changed? | Yes | `docs/architecture/api/architecture.md`: "The model" and "Data Flow: Config to Delivery" gain the class compile and the templated provenance. Its `## Facts` rows for the peer-to-peer edges, the identity-bearing inputs and the two source string formats were written in the design phase (2026-12-08) and are rechecked against the code at landing. The last row of its `## Design decisions` (2026-12-08) says the class compile is "(planned, not yet built)"; when step 2 lands that clause goes stale, and a decision row changes only with Thomas's words: the main session asks him for the wording that marks it built, or records a new row in his words, in the landing commit. `docs/architecture/rib-transition.md` `## Facts` rows 1 and 2 keep their meaning (their sources are rechecked). `ai/doors/plugin-infra.md` gains one trap line: a per-peer list of the compiled bus is an expansion of its class |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; answered at implementation, where each anchor on a changed file is rechecked |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The `show event delivery` examples in `docs/architecture/api/architecture.md` stay valid because the output is byte-identical |

## Design presentation

### What changes

The bus delivery graph is compiled over classes of peers that share one
configuration, instead of over each peer. Peers whose blocks are equal in
content are one class, whether they inherit the same group, each write the same
own block, or are fed by the same migrated script, which names each of them by
exact path and gives each the same central entry on its own path; the peers
one kept target list covers stay together whichever of its strings names them,
while two peers that different lists of one participant name, only one of which
the compile keeps, stay apart; and the
config location each answer names is still the peer's own. The compile does the work for each class once. Every answer the graph gives is unchanged, per peer, byte
for byte; only the compile cost and the stored size change. 300 peers in
`group ixp` cost about what one costs, and sessions that come up together are
no longer held behind the compile.

### Before and after

1. Load a config with 300 peers in `group ixp`. Before: one compile visits
   every peer pair and stores P-1 destinations per peer per message. After: one
   class for the 300 members, one class-pair pass, the per-peer lists expanded
   when asked.
2. `show event delivery`. Before and after: the same JSON.
3. 70 sessions come up together on the 8-vCPU guest. Before: the first UPDATE
   of each session is held 15 to 20 seconds. After: no compile-bound hold
   (`test/plugin/filter-wire-batch.ci`).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Memoise pair decisions, keep per-participant outputs | The output itself stays P^2: lists of P-1 per peer, 2·P·(P-1) edges |
| A coverage signature made of the matching target strings | Every peer a list names by exact path, such as each peer a migrated script feeds, would be covered by its own string and stay a class of one, O(P^2) against the 2026-12-08 ruling; no output depends on which string matched (R-10), so the set of covering resolved lists is enough |
| A coverage signature made of every written or declared list of an owner, keyed by owner, direction and message | The compile keeps one list per owner, direction and message, so two peers that a dropped list and the kept list name would share an entry and get different answers, as when a per-message `to` overrides declared defaults or a central `send { to }` overrides a group's inherited one |
| Keep provenance strings verbatim in the class key | Every peer with a block of its own (every migrated ExaBGP peer, every peer writing the same own block) would stay a class of one, so the compile would still grow with peers sharing one configuration, which the 2026-12-08 ruling forbids. Templating was adopted instead |
| Make grants a class attribute instead of a singleton trigger | A key-only change that can come later if measured |
| Remove peer-to-peer edges | Changes compiled answers; it is Thomas's call (Q-1) |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Inputs with grants (`ExtraSendTargets`) | (a) recommended: singleton classes now, a class attribute later if measured; (b) a class attribute now | |
| C-2 | `AllowedDestinations` and `AllowedDestinationTargets`, which have no caller outside tests | (a) recommended: delete them with their tests' assertions moved to the expansion accessors; (b) keep them as allocating expansions | |

## Implementation Steps

1. **Phase: Baseline on today's code** -- read the code R-3 names; write the dump helper; commit goldens for the hand-built cases and fixed seeds; write the peer-to-peer edge test; record the baseline benchmark
   - Tests: `TestBusClassCompileMatchesDump` (green on today's code), `TestBusPeerToPeerEdgeUnderDefaults`, `BenchmarkBusCompilePeerClasses`
   - Verify: the goldens come from the unchanged compile; check R-5
2. **Phase: Identity and key** -- identity table, content key, the template rule for source strings, step 1 and the resolved per-message lists once per content key, the map from target string to resolved list, coverage signature, class key, with partition unit tests (AC-5 and AC-9 cases included)
   - Tests: `TestBusClassKeyPartition`
3. **Phase: Class compile** -- rewrite `compileBus` steps 1 to 3 and `compileDeliveryAndSendIndices` over content keys and classes in the order of "Resolved lists before the pairwise pass", step 2 taking the resolved lists of phase 2; delete the per-participant indices
   - Tests: `TestBusClassCompileMatchesDump` stays green
4. **Phase: Accessors** -- move identity fields and resolved lists off `CompiledParticipantFilter` and its rules into expansion accessors on `CompiledBus`; store origins templated and project them in those accessors for every reader of the "Templated provenance" table (AC-10); convert every reader; the bus requirement checks get the constant-time "resolves" check
   - Tests: the dump tests, the `bgp/config` and `bgp/reactor` package tests
5. **Phase: Delivery graph** -- per-peer entry with a shared class record, the source scan over classes, the `Receivers` split
   - Tests: `TestBusClassReceiversStoredEndpointList`, the dump tests
6. **Phase: Proof and pages** -- differential test, benchmark rows with ceilings, page and Facts edits, the door trap line
   - Tests: `TestBusClassPartitionDifferential`, `./le perf samples check`, `test/plugin/filter-wire-batch.ci` in the QEMU guest

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation and a test |
| Correctness | No input field that a compile stage reads is missing from the class key or the singleton test |
| Correctness | The first compile error and its text are today's, for a many-member class |
| Data flow | No P^2 structure is built unless a caller asks for a P^2 answer |
| Rule: no-layering | No per-participant compile path survives beside the class compile |
| Rule: performance | The dispatch path keeps zero allocations |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Goldens from today's code | Committed before the compile changes; the commit order shows it |
| Class compile | `TestBusClassCompileMatchesDump`, `TestBusClassPartitionDifferential` green |
| Benchmark rows | `./le perf samples check` lists `BenchmarkBusCompilePeerClasses` |
| Page edits | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open delivery | A class merge that lets a peer receive or send what its own config refuses; the differential test and the per-peer `send > to` cases cover it |
| Resource exhaustion | A config with P distinct peers degrades to today's cost, never worse |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Golden differs after the rewrite | The class key misses an input: back to phase 2 |
| Differential test differs | Shared state written per pair: back to phase 3 (R-1) |
| Test fails for the wrong reason | Fix the test assertion or setup |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The P^2 cost lives in the output, so any design that keeps per-participant output lists keeps the cost.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| A class key in written order | `BusBlockEqual` | It compares lists as sets; outputs keep written order (inferred) |
| Expand per-peer lists on demand | Store them per peer | Storing them is the P^2 cost |
| Gate the benchmark on allocations | Gate on time | Allocations are machine-independent |

## Known Limitations
- A config where every peer writes its own distinct bus block still costs O(P^2 x M): every peer is its own class.
- A created peer that an endpoint's grant names by its exact path stays a class of one: the grant is an exact-path target, so it enters that peer's coverage signature. Peers created by the same endpoint each carry such a grant.
- Migrated peers merge per set of covering resolved lists, so the fed peers of one script split where the script's per-message `from` lists or direction tags differ between them (`populateEndpointBusFilters` writes a per-message `from` list when a message reaches only some fed peers), and peers fed by different scripts are different classes. The number of classes is then the number of distinct feed shapes, not the number of peers.
- A source string whose form the template rule does not recognize (for example a bus path that differs from the participant path, if a caller writes one) stays verbatim and keeps its peer a class of one. This costs merging, never correctness.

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

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/plugin/server/ path ./internal/component/bgp/config/ path ./internal/component/bgp/reactor/`, `./le perf samples check`, `./le test bgp plugin filter-wire-batch` and `./le test bgp plugin bus-delivery-origins` (the first also in the QEMU guest for AC-8)
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-bus-graph-peer-classes.md` only, in the same `./le commit create` script
