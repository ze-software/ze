# Spec: public-pages-a-change-reaches

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P1 |
| Subsystem | evidence |
| Release reason | Release-independent tooling: it makes finished work account for the public pages it reaches. |
| Scope | tooling |
| Depends | - |
| Phase | 7/7 |
| Handoff | - |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Work that operators see can close while a public page still describes the old
behavior. The rules now say which pages count (`ai/rules/documentation.md`),
and nothing but an agent's own search finds them. This spec gives that search a
tool, and makes a closure and a direct fix answer for the few pages that matter
most.

| Goal | What happens on 2026-12-22 |
|------|----------------------------|
| G-1: one command lists the public pages a change reaches | Existing commands list `docs/` pages for one path or for a spec's planned files. For the rest an author greps by hand. The code-to-docs index reads `docs/`, `ai/patterns/`, `features/` and `ai/doors/`, so no page under `website/` is ever listed |
| G-2: a closure answers for the pages closest to its change | The gate judges the pages the fragment names. A page the author forgot is outside what it reads |
| G-3: `no-news` cannot hide a changed command or setting | It answers for the whole closure, so the page questions are never asked |
| G-4: a fix outside a spec answers for what operators see | No check asks. A fix with neither a spec nor a journal row cannot write a valid fragment, because the parser wants one of the two |
| G-5: what the wiki lacks is known at each closure | The lag is known only from `.source-commit`, which a targeted wiki commit does not move |

Publishing the site and the wiki is outside this spec.
`spec-publish-the-regenerated-command-catalog` owns it.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/le-tooling.md` - what a new `le` command owes
  → Constraint: the package path equals the command path, and an area registers from `init()`
- [ ] `docs/contributing/committing.md` - what `./le commit create` refuses, and the fragment gate
  → Constraint: a gate reads the tree the commit produces, never the working tree
- [ ] `docs/contributing/feature-maturity.md` - the feature declaration
  → Decision: `Page` and `Docs` already name a feature's pages, so no second list is written
- [ ] `website/changes/fragments/README.md` - the fragment format

**Key insights:** (minimal context to resume after compaction)
- A list derived from source links is a good reading list and a bad gate. The measurements are under Design Insights.
- The wiki follows `docs/` and is synced with each update report, so what it lacks can be derived.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/le/commit/newspages.go` - `newsClosurePagesProblem` judges `feature`, `pages` and `compare`; `sitePages` reads which pages the site publishes; `sitePendingReport` prints the `site=` line
- [ ] `internal/le/commit/newsfragment.go` - `newsFragmentRefusal` asks a closure for a fragment or `no-news`, and refuses `no-news` on a commit that closes no spec; `newsMetadataProblems` wants exactly one of `spec` and `journal`
- [ ] `internal/le/commit/designapproval.go` - `closureChangeSet` answers every path the closing spec's work touched
- [ ] `internal/le/doc/index/codetodocs.go` - `anchorDirs` names the scanned trees, and `markdownFiles` takes `.md` files only
- [ ] `internal/le/commit/changecheck/changecheck.go` - `Register` is the seam a check of a commit's own additions joins
- [ ] `internal/le/yang/duplicates/statement.go` - `readModules` parses the shipped YANG into statements
- [ ] `internal/le/site/wiki/index.go` - the wiki index reads the wiki's committed `HEAD`, never its working directory
- [ ] `internal/le/site/doctransform.go` - `stripSourceComments` removes source links from the HTML a Markdown page is rendered to. A copy taken from the Markdown source, and `llms-full.txt`, keep them. A copy converted from HTML holds none, because `htmlToMarkdown` (`internal/le/site/mirror.go`) drops comments: that is each page written in HTML, and each Markdown page that holds block HTML

**Behavior to preserve:** (unless the user explicitly said to change it)
- Every refusal the fragment gate makes about `feature`, `pages` and `compare`, and the `site=` line. One changes: a comparison page counts as changed when the data file its tables come from changed.
- A fragment written before this work still parses.
- Lint, tests, internal refactors and documentation owe no fragment.
- Nothing here publishes: the site and the wiki are pushed on Thomas's order.

**Behavior to change:** (only what the user asked for)
- The five goals above.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Code-to-docs index | `internal/le/doc/index/codetodocs.go`, `AnchoredDocumentsByPath` | Maps a source file to the pages whose source links name it. The coverage gate, the read hooks, spec citation and design derivation all read this map | Extends the link reader and its validation to a second, separate population: the website-only and comparison pages, in Markdown and HTML. The existing map keeps its trees, so its other readers see no change |
| Documentation drift check | `internal/le/doc/wiring/checks.go`, `checkDocDrift` and `touchedSymbolsIn`; `internal/le/doc/index/codetodocs_report.go`, `ClaimsByPath` | Over the unpushed commits and the working tree, refuses a changed Go symbol whose claiming page did not change. It reads the same trees as the index, so no website page, and it knows no feature, spec, YANG or wiki | Stays, and keeps its verdicts. The page list reuses its two readers for the symbol tie: `touchedSymbolsIn` moves beside `ClaimsByPath`, and both callers use it there. So a page listed under **To read** by a changed symbol is still refused by this check until it is edited or reviewed |
| Reviewed-claim ledger | `plan/doc-reviewed/<session>.md`, read by `internal/le/doc/wiring/reviewed.go` | Accepts one claim about one symbol after one unpushed commit that preserved behavior. A row covers nothing once its commit is pushed | Stays, and does not serve here. `checked` answers for a whole page after a spec that changed behavior, for pages with no source link too. A ledger row does not answer for an owed page, and `checked` does not excuse a claim |
| Doc review | `features/<id>.md`, row `Doc review`, `docs/contributing/feature-maturity.md`, "Attestations"; `internal/le/feature/staleness.go`, `staleDocReview` | A dated statement by a reader that the declaration and the pages of its `Docs` row match the code. `./le feature check` refuses it once one of them changed later. It notices a page that changed, never code that changed under a page that stood still | Stays, and the two do not replace each other. `checked` says that one page is still right after one spec, and is recorded in that spec's fragment. It does not renew the review, which covers every `Docs` page. A closure that edits an owed `Docs` page owes a renewed review, as today, and the refusal says so. `Doc review` does not cover the `Page` row, a website-only page or a comparison |
| Feature lookup | `internal/le/feature/owner.go`, `OwnersOf` | Answers the declarations whose `Components` hold a directory most closely | Reuses it to find the features of a change. Asked with the named feature alone, it also tells whether that feature holds any of the change |
| Behaviour claims in prose | `plan/post-release/engineering/spec-prose-cites-symbols-not-facts.md`, shape F4 | Plans to refuse a commit that changes a cited symbol while the citing paragraph stands still | Does not overlap: that spec judges whether a claim still matches its code. This one asks which public pages a finished change must answer for. That spec keeps the reviewed-claim ledger as its answer, and this one leaves the ledger alone |
| Feature declaration | `features/<id>.md`, rows `Components`, `Page` and `Docs` | Ties code directories to a feature and a feature to its pages | Extends its use: these rows name the pages a closure answers for. No new kind of row is added |
| News fragment gate | `internal/le/commit/newsfragment.go`, `newsFragmentRefusal` | Asks a closure for a fragment or a reason | Extends: a `no-news` reason names what changed, and a direct fix is asked too |
| Page answers | `internal/le/commit/newspages.go`, `newsPageAnswers` | Declares the keys that name pages. Each key is owed, and each page named must be one the spec changed | Stays. `checked` sits beside it, because it is optional and names pages the spec did not change |
| Commit check seam | `internal/le/commit/changecheck/changecheck.go`, `Register` | A package registers a check of what a commit adds | Does not carry this one: the answer is a keyword or a fragment that only the fragment gate holds. The detection of a changed command or setting is a leaf package the gate calls |
| YANG statement parser | `internal/le/yang/duplicates/statement.go`, `readModules` | Parses the shipped modules of the working tree, so two spellings compare equal | Reuses its parser and canonical rendering over the two git versions of a carried module. It does not reuse `DaemonSchemaPackages` to know what ships, because that walks the disk and a module already removed is gone from it. `productionSchemaDirectory` (`internal/le/yang/glue/compiled_blobs.go`) already judges a directory by its path alone. The detection reuses it, adds the bootstrap directory and leaves out `internal/test/plugins/`, as `DaemonSchemaPackages` does, and no second rule is written |
| Command name reader | `internal/le/cli/dispatch/resolver.go`, `declNamesIn` and `stringConstsByDir` | Reads the name of every `CommandDecl` in the working tree, through constants of its own package and of imported ones, and answers the sites it cannot read | Does not apply: it answers which command a site names, over the whole tree. The detection asks only whether a declaration's text changed in a carried file, so it resolves no name |
| Declaration field reader | `internal/le/plugin/declarations/plugindeclarations.go`, `commandIdentity`, `pipeIdentity` and `entryFields` | Renders each field of a command or pipe entry, to compare what a plugin registers with what it runs. A constant is compared by its spelling | Does not apply: it compares two declarations of one plugin in one tree, and reads two of the forms. The detection compares one file at two commits |
| Local command reader | `internal/le/doc/yangcontract/contract.go`, `scanLocalHandlers` | Reads the commands `ze` registers for its own process, from the files named `register*.go` and the main file | Does not apply: it answers names, and leaves out registrations in other files, such as `internal/component/cmd/show/version.go` |
| Root and flag reader | `internal/le/cli/grammar/flags.go`, `scanGoSurface` | Reads the `ze` root commands and the flags each flag set declares, and counts the set names it cannot resolve | Does not apply: it answers names over the whole tree, for the grammar rules |
| Command catalog | `internal/le/cli/catalog/catalog.go`, `pipeOperationsFor` | Reads every command and its pipes from the live registries of the build it runs in | Does not apply: a build holds one side of a change. Comparing two would build Ze twice in each commit |
| Pages of a path | `./le doc coverage path`, `internal/le/doc/coverage/coverage.go`, `InspectPath` | Lists the pages an agent must read before it edits one path | Does not apply: it answers what to read before a change, for one path, and names no feature page, website page or wiki page |
| Anchored pages of a spec | `./le spec citation anchors`, `internal/le/spec/citation/anchors.go` | Lists the `docs/` pages whose source links name a file a spec declares, for the documentation checklist | Does not apply: it reads what a spec plans, before the work. The page list reads what the commits changed |
| Wiki index | `internal/le/site/wiki/index.go` | Reads wiki pages from the committed `HEAD` | Extends: also answers which `docs/` and `features/` pages each wiki page says it follows |
| Measure of fixes with no fragment | `plan/post-release/engineering/spec-weekly-fragment-measure-verdict.md` | Counts, over two weekly updates, the published fixes that carry no fragment, and designs a check on `fixed:` journal rows only if the count shows a need | Overlaps in part. This work asks now, and only when a command or a setting changed, which a commit shows by itself. A fix that changes neither, or that the detection does not see, stays with that measure |
| Wiki sync procedure | `ai/skills/ze-doc-update.md`, "Phase 1: Enumerate" | An agent lists what changed since `.source-commit` and maps it to wiki pages by hand | Stays the procedure that updates the wiki. The page list gives it the pages behind, and the skill names the command |
| Code and documentation consistency | `internal/le/doc/consistency`, `judgeDocRows` | Judges the decision and fact rows a commit adds, changes or removes | Does not apply: it judges rows of design pages, and finds no page a change reaches |
| Comparison checks | `internal/le/doc/yangcontract/drift.go`, `checkComparisonMD` and `checkComparisonData` | Check that the address families Ze registers appear in the BGP comparison | Does not apply: they judge one kind of fact in the whole table, and no change. Both stay |
| Source link removal | `internal/le/site/doctransform.go`, `stripSourceComments`; `internal/le/site/authored.go`, `publishAuthoredPage` | The first removes source links from the HTML of a page written in Markdown. The second publishes a page written in HTML and does not call it, so its links are published | Extends: `publishAuthoredPage` calls it too. Talk decks have a publisher of their own, `publishFrozenDeck`, which stays as it is |
| Site backlog | `internal/le/commit/newspages.go`, `sitePendingReport` | Prints what the published site lacks | Stays, and gains a `wiki=` line beside it |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/le-tooling.md` | Design decisions | primary design document | "Publish development documentation under `release/master/`" | agrees | Where pages are published is untouched. The renderer only leaves source links out of HTML pages |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document | "Derive links from the same cards" | agrees | A feature's pages are read from its one declaration, and no second list is kept |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document | "Use the existing pre-publication site check" | agrees | The site check is untouched |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document | "Keep one check chain with zero duplicated policy" | agrees | The command and the gate answer from one function, on every harness |
| `docs/architecture/le-tooling.md` | Boundaries and invariants | primary design document | "Package path equals command path." | agrees | `le doc pages` lives at the directory its name predicts |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "A commit fails when it configures a feature" | agrees | Router configuration checks. This work changes development tooling only |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "A configuration that holds such a mismatch is" | agrees | Router configuration checks, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "The VPP firewall verifier, not a YANG annotation" | agrees | Router configuration checks, untouched. This work adds no YANG annotation |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Every data-plane selector names the plane it programs" | agrees | Router configuration, untouched: this work reads YANG and changes none |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "BGP egress next-hop rewriting belongs exclusively in the" | agrees | BGP export, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Egress export chains configure next-hop rewriting through one" | agrees | BGP export, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine" | agrees | BGP export, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Within an export chain, explicit next-hop sets (`self`" | agrees | BGP export, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | BGP policy, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | BGP export, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "is published through one queryable implied-filter seam" | agrees | BGP filter display, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Ze always starts. The configuration of one service" | agrees | Daemon start, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "The rule of 2026-11-23 above, that a configuration" | agrees | Daemon start, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "The two rows of 2026-11-26 above hold for" | agrees | Daemon start, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Each plugin registers its own implied entry in" | agrees | Plugin failure handling, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "When a plugin whose `mandatory` value is `yes`" | agrees | Plugin failure handling, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Keep existing plugin failure handling. This supersedes both" | agrees | Plugin failure handling, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the" | agrees | BGP reactor, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "The two reactor commands that write to a" | agrees | BGP reactor, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "An incomplete BGP peer definition, an undecodable peer" | agrees | BGP peers, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "An accepted configuration commit retries every BGP neighbour" | agrees | BGP peers, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall configuration, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Table-0 MPLS ingress pushes flow through `locrib` and" | agrees | MPLS forwarding, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Ze provides the built-in `admin` and `read-only` authorization" | agrees | Authorization, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "A BGP prefix-list entry may name an address" | agrees | BGP policy, untouched |
| `docs/architecture/core-design.md` | Design decisions | design page of the doc index | "Ze accepts by default a second BGP session" | agrees | BGP sessions, untouched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | design page of the command name reader | "The token-position rule for operational commands" | agrees | Command spelling, untouched: this work reads declarations and changes none |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | design page of the command name reader | "The BGP Egress Peer Engineering and" | agrees | Configuration paths, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "The pipe wins: a command path" | agrees | Command grammar, untouched. A pipe changed where it is written is one of the changes the detection reads |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "A pipe operation works on the answer of the command before it. It" | agrees | Pipes, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "When BGP graceful restart is enabled, reserve" | agrees | BGP restart, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "a record holding scalar keys beside a nested list" | agrees | Command output, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "`show bgp peer` and `show bgp family`" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Interface commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "The shell commands `ze interface up`" | agrees | Shell commands, untouched. A change to one is a change the detection reads |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "Each operational subject owns one rich" | agrees | Command output, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "are standard pipe commands across subjects" | agrees | Pipes, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "fits the terminal horizontally" | agrees | Command output, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "Identity-keyed maps no longer exist in" | agrees | Command output, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "`peer` vs `address` field names across" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "Uniform route payload shape and pipe" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "keys declares one default selector" | agrees | Pipes, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "When the one word typed after" | agrees | Command dispatch, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "A word left over after a" | agrees | Command dispatch, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "Every command declares, for each of" | agrees | Command declarations keep their fields, and the detection changes none |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "On `show bgp` and `show bgp rib`" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "Before the first release Ze owes" | agrees | A renamed command needs no old spelling. It needs its news, which this work asks for |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "A command may not register a" | agrees | Command registration, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "A configured object whose name is" | agrees | Command dispatch, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "The one word typed after `show bgp rib`" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "is pre-processing: it narrows" | agrees | Pipes, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "The BGP peers are their own" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "`show bgp peer` answers the peer" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "answers the BGP summary as the summary command of the other NOSes does" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "the state cell of each peer of" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "names the configured peer in `name`, not `peer`" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "Every operational JSON key and every" | agrees | Router output, untouched. The new `le` command follows the same spelling |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "On `show bgp peer`, the default" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "to be able to filter per the destination ip (ip)" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "selects peers in remote AS 65001" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "On `show bgp peer`, `name` selects" | agrees | BGP commands, untouched |
| `docs/architecture/api/commands.md` | Design decisions | design page of the declaration field reader | "A named commit holds announcements through" | agrees | BGP commands, untouched |
| `docs/architecture/third_party/unkernel.md` | Design decisions | design page of the site directory's router lab tests | "a stripped arm64 archive that only the router lab downloads" | agrees | Release archives, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "we should use/store the hash of the" | agrees | The detection parses the two git versions and reads no compiled cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "A fresh download generates the built-in YANG" | agrees | The generated cache is neither read nor tracked |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The interactive CLI and config editor follow" | agrees | Config editor, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The settings a client gives feature X" | agrees | YANG ownership, untouched: this work reads YANG and changes none |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move" | agrees | BFD configuration, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "BFD client grammar across BGP, OSPFv2/OSPFv3, and" | agrees | BFD configuration, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "A session editor (SSH, attached console) offers" | agrees | Config editor, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The adoption offer is by identity (account" | agrees | Config editor, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Adopting requires the `config set` permission, the" | agrees | Config editor, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Only the sessions of the same user" | agrees | Config editor, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The config editor's session verbs are verb" | agrees | Config editor, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The allow and deny source lists of" | agrees | Service access lists, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "WireGuard, whose socket the kernel holds, offers" | agrees | Service access lists, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "`policy { address-group <name> }` is Ze's" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Refuse the commit: a deny, drop or" | agrees | Router configuration commits, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "One keyword, `none`, may stand alone in" | agrees | Address lists, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "A deny, drop or reject rule whose" | agrees | Address lists, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The row above that begins" | agrees | Address lists, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Every named definition a config references by" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "An address group names each source of" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "A list may name a defined empty" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "A nonempty group with no address of" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The longest matching prefix wins across service" | agrees | Service access lists, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Equal-length matches on both service lists deny" | agrees | Service access lists, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "A management access change that would lock" | agrees | Router configuration commits, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Protect the entire `policy` root against data-plane" | agrees | Daemon start, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Investigate chained set lookups and XFRM marks" | agrees | IPsec policy, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "An address group has at most one" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "An address group `url` accepts HTTP and" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Use the group-level `invert yes` modifier for" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "`invert yes` applies to `cidr`, `dns`, `url`" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The 2026-12-12 row above is narrowed under" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "2-tuples stay separate from unary" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Add `external` as a 6th mutually exclusive" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The two 2026-12-18 rows above are superseded" | agrees | Policy groups, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "When the same YANG structure or type" | agrees | This work adds no YANG. Factoring a shared grouping reads as a changed setting, and one sentence answers it (R-2) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Use `tcp-mss` for the fixed MSS in" | agrees | Setting names, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "Credit what ships: Go's own library, the" | agrees | Credits, untouched: this work adds no dependency |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "Each credit carries name, version, licence, copyright" | agrees | Credits, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "The curated list stays `website/data/dependencies.json`, and the" | agrees | Credits, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "The appliance image's own contents are a" | agrees | Credits, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "The router's web interface gets no dedicated" | agrees | Credits, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "The commands are spelled `ze thanks` and" | agrees | Credits, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "The traffic-usage plugin is Ze's own code" | agrees | Credits, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "The root certificate data inside `golang.org/x/crypto/x509roots/fallback` is" | agrees | Credits, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "Where upstream does not state all of" | agrees | Credits, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "What the licence is matters more than" | agrees | Credits, untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | source link of the site directory | "`NOTICE` carries no per-work attribution: it points" | agrees | Credits, untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | source link of the site directory | "The proposed alarm defaults apply together. A" | agrees | Fleet interface, untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | source link of the site directory | "Thomas chose the following rule for Resource" | agrees | Fleet interface, untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | source link of the site directory | "When a critical alarm becomes visible again" | agrees | Fleet interface, untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | source link of the site directory | "For Force complete on a staged rollout" | agrees | Fleet interface, untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | source link of the site directory | "Thomas chose “Add the device Alarms tab”" | agrees | Fleet interface, untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | source link of the site directory | "Do not build the fleet interface in" | agrees | Fleet interface, untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | source link of the site directory | "no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Plugin start, untouched |
| `docs/architecture/testing/interop.md` | Design decisions | source link of the site directory | "Each Docker interop suite and scenario checks" | agrees | Interop tests, untouched |
| `docs/architecture/testing/interop.md` | Design decisions | source link of the site directory | "End the historical 4.2 api-flow comparison when" | agrees | Interop tests, untouched |
| `docs/architecture/testing/interop.md` | Design decisions | source link of the site directory | "Repair the scoped VPN helper startup race" | agrees | Interop tests, untouched |
| `docs/contributing/spec-workflow.md` | Design decisions | design page of the commit gates | "only writes in a choice Thomas himself made" | agrees | Design approval is untouched |
| `docs/contributing/committing.md` | What the command refuses | design page of the commit gates | "`no-news` on a commit that closes no spec states nothing and is refused" | departs | A commit outside a spec that changes a command or a setting may give `no-news`, and it then states something. On any other commit it is still refused |
| `docs/contributing/committing.md` | What the command refuses | design page of the commit gates | "or any of the last three reasons above" | departs | The last of the three, a page no work of the spec changed, no longer refuses a comparison page whose data file changed |
| `website/changes/fragments/README.md` | Front matter | the format page of the fragments the commit gates read | "Every page named must be one this spec's own commits changed" | departs | `checked` names pages the spec did not change, and `compare` accepts a page whose data file changed |
| `website/changes/fragments/README.md` | When one is owed | the format page of the fragments the commit gates read | "the journal class file's name and a short slug of the fix" | departs | That name stays for a fix that closes a journal row. A fix with none is `<name>.md`, the name its `change` key gives |
| `docs/contributing/spec-workflow.md` | Closing a spec | design page of the commit gates | "plus `no-news "<reason>"` when commit A carries no fragment" | departs | Commit B still gives a reason. When the spec's work changed a command or a setting, the reason names each module and package |
| `docs/contributing/committing.md` | The keywords | design page of the commit gates | "The reason a spec closure carries no news fragment" | departs | A direct fix that changes a command or a setting gives it too |
| `docs/contributing/committing.md` | What the command refuses | design page of the commit gates | "written by this spec's work, or the closure gives" | departs | The closure still gives a reason. When its work changed a command or a setting, the reason names it |
| `docs/contributing/committing.md` | What the command refuses | design page of the commit gates | "both of `spec` and `journal`; no `topic`" | departs | A fragment names exactly one of three: `spec`, `journal` or `change` |
| `docs/contributing/committing.md` | What the command refuses | design page of the commit gates | "The gate does not judge whether a reason is true" | agrees | True of `none` and of `no-news`. The gate checks which pages a `none` reason names, and which modules and packages a `no-news` reason names. Whether either is true stays with the reviewer |
| `docs/contributing/committing.md` | What the command refuses | design page of the commit gates | "An unanswered key and a `none` with no reason are refused" | departs | Both still are. A `none` with a reason settles its key, and leaves unanswered each owed page the reason does not name |
| `docs/contributing/committing.md` | What the command refuses | design page of the commit gates | "When other work already described the change on a" | departs | That answer stays. When the key already names pages it has no room for it, and the page goes under `checked` |
| `website/changes/fragments/README.md` | Front matter | the format page of the fragments the commit gates read | "already described the change there, write" | departs | As the row above |
| `docs/contributing/spec-workflow.md` | What each closure gate reads | design page of the commit gates | "which a commit that closes no spec refuses" | departs | A split still carries no `no-news`. The general statement beside it becomes narrower |
| `website/changes/fragments/README.md` | When one is owed | the format page of the fragments the commit gates read | "No check enforces it" | departs | The commit gate asks a fix that changes a command or a setting |
| `website/changes/fragments/README.md` | Front matter | the format page of the fragments the commit gates read | "one of the two" | departs | One of three: `spec`, `journal` or `change` |
| `plan/journal/README.md` | The Fix marker | the page on fixes the commit gates now ask about | "no check refuses a" | departs | The commit gate refuses such a fix when it changes a command or a setting and gives neither a fragment nor a reason |
| `docs/contributing/documentation-testing.md` | How the tools find drift | design page of the drift check | "(`docs/`, `ai/patterns/`, `features/`, and `ai/doors/`) and refuses a missing" | departs | The check also validates the source links of the website-only and comparison pages |
| `docs/contributing/documentation-testing.md` | How the tools find drift | design page of the drift check | "A row naming a pushed commit covers nothing" | agrees | The ledger is untouched, and is why `checked` is a separate answer |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "Every service that contacts a configured server" | agrees | Router configuration, untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | source link of the site directory | "The source address of the row above is set on each server" | agrees | Router configuration, untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le doc pages list`, with a spec, a commit or a path as its subject.
- `./le commit create`, for a closure and for a commit outside a spec.

### Transformation Path
1. The subject becomes a set of changed paths: the paths of a spec's attributed commits, of one commit, or under one directory. The closure gate passes `closureChangeSet`, which adds the earlier blocks of the closure's own script and the closure itself. Until that script has run, `list spec` cannot see those blocks, so the gate prints the owed pages in full and says that the command gives the whole reading list once the script has run.
2. The paths give the features whose `Components` hold them, and the source links that name them.
3. Features and links give public pages, each with its tie. Each feature's own declaration is listed too.
4. The pages divide into two groups. **Owed**: the `Page` and `Docs` of the feature the fragment names, and each website-only or comparison page whose source link names a changed file, where the site publishes the page (`sitePages`). A comparison page counts as changed when the data file it renders (`website/data/comparisons/`) changed, because the tables are in that file. The `compare` answer accepts the page on the same ground, where today it refuses it as unchanged. A `#section` in a `Page` row is removed first, because `sitePages` compares whole paths. Before a fragment exists, the command shows the pages of every feature it found and says which feature gives each. **To read**: every other page tied to the change, published or not, those whose link names a changed symbol first. A link that names a directory ties its page to the files directly in it, as `directAnchorPages` reads it, and puts the page under To read only, because it says little about one file. An owed page that other work already updated is answered as today, by `none: <page> was updated by <commit or spec>` under `pages` or `compare`, which answers for the page it names. When that key already names pages, the page goes under `checked`. A `none` reason that names no owed page answers for none.
5. The wiki pages that follow a `docs/` or `features/` page the work changed are added from the wiki's committed `HEAD`. A wiki page follows each `docs/` or `features/` page that a line of its text starting "Adapted from", after any quote or emphasis marks, links or names, and no other page it mentions. Publication on the site plays no part, because the wiki follows unpublished pages too. A page the closure's own script changes counts as changed now, because it has no commit yet.
6. The command prints all three. The closure gate refuses on the owed group only, and prints how many remain to read with the command that lists them.
7. When the fragment names no feature, or one whose `Components` hold none of the change, the closure prints that, with the features that hold most of it. It is printed for the reviewer and refuses nothing.

A changed command or setting is found by comparing two parses, before and
after. For YANG the comparison is of statements, with descriptions, help text
and revisions left out. For Go the question is whether a declaration changed
and in which package, never which command it declares. Outside `_test.go`
files, `internal/test/` and `internal/le/`, a declaration is one of three forms:

| Form | How it is recognized |
|------|----------------------|
| A plugin's command or pipe | A `CommandDecl` or `PipeDecl` literal |
| A command, root, local command, pipe, alias, default selector, column, shape or example compiled into Ze | A call of an exported function of `internal/component/command` or its `registry` whose name starts with `Register` or `MustRegister`. The functions are read from those packages, so a new one is judged with no edit here |
| A flag | A call that defines a flag on a `flag.FlagSet` |

For the first two forms, what is compared is the whole top-level function or
variable that holds the form, as Go prints it. So a loop over a table, a
local variable, an assignment and a function literal inside it are all
compared, however the registration is written. For a flag it is the
flag-defining call alone, wherever it stands, because the function around it
is often the command itself. Comments, the text of help and description
fields and the usage text of a flag are left out. Two sides of a package compare equal when they
hold the same set, in any order.

What is compared also changes when a package-level constant or variable it
names changes the value it is declared with. The names inside that value are
followed in the same way, in the package and in the packages it imports. For
a flag, a local name is followed too, and a loop variable to the table it
ranges over. **It never enters another function.** Uses are looked for in the
later of the two trees compared. The refusal prints each package and what
differs.

Comparing the whole function asks more often than comparing the call: 56 of
the last month's 517 direct fixes to product Go, against 21. Some of the 56
change nothing an operator sees, and one sentence answers each.

The detection is partial, which Thomas chose over building Ze twice in each
commit (C-2). The kinds of change known to be missed are these:

| Not seen | Example |
|----------|---------|
| What another function returns | A view a protocol provider function builds, `showRIBKeyValues` |
| A registration that is none of the three forms | One made through a helper outside the two packages, or an environment variable |
| What a command does behind an unchanged declaration | A handler that prints another value |

A setting is judged in the two git trees compared, never on disk. A module
counts as shipped by its path in that tree, under the rule
`DaemonSchemaPackages` applies to the disk: a `.yang` file under `internal/`,
in a directory named `yang` or in the bootstrap directory, outside `internal/test/`,
`testdata` and the isolated ExaBGP migration schema. So a module that an earlier commit
removed is compared with nothing and reads as changed, and another session's
uncommitted module is not seen.

A closure compares each landed commit attributed to the spec with its parent,
and then the tree the closure's script produces with the `HEAD` it starts
from, so work in the script's own first commit is judged. A direct fix
compares its own two trees. A carried file that does not parse is reported as
a changed declaration.

The derivation is a leaf package that takes the changed paths, the feature
named and the published test as arguments. The commit gate and the command both
call it, so neither imports the other's caller.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| this checkout to `../wiki` | read-only git queries of its committed `HEAD` | No |

### Changed-Wire Census

No wire changes. The fragment's front matter is a file format of this
repository, and it is listed because its writers and readers must agree.

**Search evidence:** `newsKeys`, `ParseNewsFragment` and `website/changes/fragments` were searched over the tracked tree. The positive control is `found-by`, which the search finds in the parser, the weekly report and the format page.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Fragment front matter | writer | An agent, following `website/changes/fragments/README.md` and `ai/skills/ze-close.md` | The format table lists the keys | Two keys are added, `checked` and `change`. Old fragments are untouched |
| Fragment front matter | reader | `internal/le/commit/newsfragment.go`, `parseNewsFragment` | `newsKeys` is the one list of accepted keys | Accepts the two keys |
| Fragment front matter | reader | `internal/le/commit/weekly_source.go`, `weeklyReadFragments` | It reads through the same parser and prints each fragment's spec or journal row | Prints the `change` name where a fragment has neither |
| Fragment front matter | reader | `internal/le/build/release/changelog.go`, through `ParseNewsFragment` | It uses neither identity key | No change |

### Integration Points
- `newsFragmentRefusal` - calls the detection and the page list.
- `/ze-spec`, `/ze-close`, `/ze-review` and `ai/rules/documentation.md` - name the command beside the hand search.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The gate and the command call one function, so they agree once the closure's script has run (step 1) |
| No unintended coupling (components stay isolated) | Yes | Everything is under `internal/le`; no shipped package changes |
| No duplicated functionality (extends existing, does not recreate) | Yes | The Existing Mechanisms table |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The command registers as an area. A new feature is found from its declaration |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | `newsKeys` and `newsPageAnswers` are the declarations the parser and its refusals derive from |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The owed group stays near one unanswered page for a typical closure | 80 closures since 2026-11-20 naming a declared feature left a median of 1 and a mean of 1.38 declared pages unchanged, at most 11. Website-only pages are not in that count, because few carry a source link yet | The gate costs more than it finds | The replay of AC-7, run after the website pages carry source links | confirmed |
| A-2 | Few commits outside a spec change a command or a setting | A text search of the 2,040 since 2026-11-22 found 51 that change YANG structure, and, of the 517 that touch product Go, 56 that change a function holding a registering call, a `CommandDecl` or a `PipeDecl`, read from the diff's own function names. Flags and followed names were not in that search, so the count is a floor | The gate interrupts ordinary fixes | The same replay | confirmed |
| A-3 | A source link in a website HTML page stays off the published HTML page | `stripSourceComments` does it for the HTML of a page written in Markdown | Links show in the page source of the site | `origin/gh-pages:labs/netlab/index.html` holds 17 lines with one, so HTML links are published today and AC-9 removes them | broken |
| A-4 | Most wiki pages can name the page they follow | 105 of 181 name a `docs/` or `features/` page | The `wiki=` line stays partial | The next full wiki sync, which adds the missing notes | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Agents list pages under `checked` without reading them | A review finds a `checked` page that is wrong | The reviewer reads each `checked` page against the change (`ai/skills/ze-review.md`). No gate can judge it |
| R-2 | Moving a definition between YANG modules, or changing one no operator reaches, reads as a changed setting | A refactor is asked for a reason | One `no-news` sentence naming the modules answers it, at a closure and in a direct fix, and the refusal prints the names |
| R-3 | The gate slows every commit | Time of `./le commit create` on a commit that changes one constant many packages import | Each carried product Go file is parsed twice, once for each side, and the two command packages once for the names of their registering functions. Other files are read only when a constant or a variable changed the value it is declared with: those of its package, and those that import it and name it, found by a text search first, and again for each constant or variable found to name it. A commit that carries no product Go and no YANG parses nothing |
| R-4 | A declaration changes unseen, because it takes one of the shapes Data Flow lists as not seen | The replay finds a fragment about a command that the detection read as unchanged | Stated in Known Limitations. The reviewer reads the closure's change |
| R-5 | A refactor of a function that registers a command, with no visible change, is asked for a reason | The replay lists it, and says how many of those asked changed nothing visible | Two sides compare as sets within a package, so a whole function moved inside one asks nothing. One sentence answers the rest |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A commit is refused that owed nothing, or a page is missed as it is today. No shipped binary changes |
| How is it reverted? | One commit revert per phase. Fragments written meanwhile hold keys the older parser refuses, so the parser commit is reverted last |
| Who else touches this path? | `spec-weekly-fragment-measure-verdict` reads fragments through the same parser, and may design a check on `fixed:` journal rows (Existing Mechanisms) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le doc pages list spec <stem>` | → | the page list | `TestPagesListAnswersThroughTheCommand` |
| `./le commit create` closing a spec | → | the owed-page question in the fragment gate | `TestCreateRefusesAClosureThatLeavesAnOwedPageUnanswered` |
| `./le commit create` outside a spec | → | the detection in the fragment gate | `TestCreateAsksAFixOutsideASpecThatChangesACommand` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `./le doc pages list` runs over a change to a feature that a user guide, a website-only page, a comparison and a wiki page describe | It lists all four and the feature's own declaration, each with what ties it to the change | A page with no declared tie stays unlisted, and the output says the list holds declared ties only |
| AC-2 | The command runs where `../wiki` is absent | It lists this repository's pages and states that the wiki was not read | None: an empty wiki list would read as nothing owed |
| AC-3 | A spec closes and every owed page was changed by its work, is named under `checked`, or is named by a `none` reason as updated by other work | The closure is accepted, and prints how many further pages are tied to the change with the command that lists them | Pages to read never refuse a closure, because three in four needed no change when measured |
| AC-4 | A spec closes with a fragment, and an owed page is neither changed nor named. Or `checked` names a page the resulting tree does not hold | The refusal names each such page, what ties it, and the `checked` line to write. It adds that editing a page of the `Docs` row owes a renewed `Doc review` | A fragment that names no feature is asked only about website-only and comparison pages. One that names the wrong feature is asked about that feature's pages, and not about those of the right one. The closure prints the mismatch and the reviewer judges it, because the features that hold a spec's files number nine at the median and asking about them all would bury the answer |
| AC-5 | A spec whose work changed a command or a setting, in a landed commit or in the closure's own script, closes with `no-news` | It is accepted when the reason names each YANG module and each Go package whose declarations changed, and otherwise refused with those names, what differs, and the line to write | A spec that changed neither closes with any reason, as today. A reason names a module or package when it holds the whole name, so `ze-bgp-conf` does not name `ze-bgp`. A reason that names them and is false passes, because only a reader can judge it. A change in a shape the detection does not see passes with any reason, and Data Flow lists those shapes. A `no-news` closure is not asked about owed pages, because it carries no fragment to answer in: the website-only and comparison pages tied to its change are printed for the reviewer |
| AC-6 | A commit outside a spec changes a command or a setting | It is accepted with a fragment it adds or edits, or with a `no-news` reason that names each module and package as AC-5 does, and otherwise refused with both lines ready to copy. A direct fix with no journal row writes `change: <name>` in `<name>.md`, and is refused when a spec or a fragment already has that name. Its `no-news` reason is written as the same `No-news:` trailer a closure carries, and giving both a new fragment and a reason is refused, as at a closure | A commit that changes neither, and a commit attributed to an open spec, owe nothing: the closure answers for the second. Editing an unrelated fragment passes, because correcting an earlier fragment is a true answer and the gate cannot tell the two apart. A change in a shape the detection does not see is asked nothing |
| AC-7 | The finished gate is replayed over the closures and commits of the last month | The report gives how many it would have asked, and about how many pages. It also names each commit whose fragment describes a changed command or setting that the detection read as unchanged. The median closure is asked about three pages or fewer | A closure above that is listed with its feature, because a declaration naming too many pages is then the thing to correct |
| AC-8 | A closure leaves wiki pages behind | A `wiki=` line beside `site=` names each wiki page that follows a `docs/` or `features/` page this work changed and is behind it. It then counts every wiki page that is behind, and those that name no page. A wiki page is behind when a page it follows changed after both the wiki page's own last commit and the commit `.source-commit` names | A targeted wiki commit clears its own page, and a full sync clears every page, those it left unchanged included. No record is edited by hand |
| AC-9 | A website-only or comparison page describes a Ze capability | It carries a source link that the page list reads and `./le doc index check` validates, and the published HTML page holds none, whether its source is HTML or Markdown. The Markdown copies are left as they are: one taken from Markdown source keeps its links, and one converted from HTML holds none. `website/AI.md`, `website/changes/`, `website/blog/` and the talk decks under `website/talks/` stay outside that population: a deck is frozen, and is published exactly as its author wrote it | A page that makes no claim about Ze's behavior, such as an index of links, carries none, because it has no source |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPagesListAnswersThroughTheCommand` | AC-1 | pass |
| `TestPagesListSaysTheWikiWasNotRead` | AC-2 | pass |
| `TestCreateAcceptsAClosureThatAnswersEveryOwedPage` | AC-3 | pass |
| `TestCreateRefusesAClosureThatLeavesAnOwedPageUnanswered` | AC-4 | pass |
| `TestCreateOwesPagesTiedToTheClosuresOwnFirstCommit` | AC-4: the tied file is in an earlier block of the same script | pass |
| `TestCreateOwesAPageDeclaredWithASection` | AC-4 | pass |
| `TestCreatePrintsAFeatureThatHoldsNoneOfTheChange` | AC-4 | pass |
| `TestNoNewsNamesEachChangedPackageAndModule` | AC-5 | pass |
| `TestNoNewsJudgesTheClosuresOwnFirstCommit` | AC-5: the setting is added by an earlier block of the same script | pass |
| `TestCoverageAndReadHooksIgnoreWebsiteLinks` | The existing map keeps its trees | pass |
| The existing drift check tests, unedited | The moved reader answers as before | pass |
| `TestCreateAsksAFixOutsideASpecThatChangesACommand` | AC-6 | pass |
| `TestCreateAsksNothingOfALintCommit` | AC-6 | pass |
| `TestDetectionIgnoresProseAndSpelling` | AC-6: a reworded description, a changed handler in a function of its own and a registering function moved to another file of its package change nothing | pass |
| `TestDetectionReadsALoopOverATable` | AC-6: a row of the table changes, for a registration and for a flag | pass |
| `TestDetectionReadsAFlagInsideAFunctionLiteral` | AC-6 | pass |
| `TestDetectionReadsEachFormOfDeclaration` | AC-6: a plugin command, a plugin pipe, a compiled-in pipe, an alias, a default selector, a local command outside `register.go`, a root and a flag | pass |
| `TestDetectionReadsEveryRegisteringFunction` | AC-6: the functions come from the two packages, and the test fails when the reader finds none | pass |
| `TestDetectionFollowsAVariable` | AC-6: a shared pipe, a column list and a plain list of strings, each as a package variable and as a local one, with the registering calls unchanged | pass |
| `TestDetectionFollowsNamesInsideAValue` | AC-6: a constant named only by a variable that a declaration names | pass |
| `TestDetectionEntersNoOtherFunction` | Pins the stated limit | pass |
| `TestTalkDeckIsPublishedUnchanged` | AC-9 | pass |
| `TestCompareAcceptsAPageWhoseDataChanged` | AC-3 | pass |
| `TestRefusalSaysAnEditedDocsPageOwesADocReview` | AC-4 | pass |
| `TestNoneNamingAnOwedPageAnswersForIt` | AC-3: and a `none` that names no owed page answers for none | pass |
| `TestDetectionJudgesAModuleAnEarlierCommitRemoved` | AC-5: the directory is gone from the disk | pass |
| `TestDetectionIgnoresAnUncommittedModule` | AC-5 | pass |
| `TestNoNewsMatchesWholeNames` | AC-5 | pass |
| `TestDetectionFollowsAChangedConstant` | AC-6: the constant is in another file, and in an imported package | pass |
| `TestComparisonDataCountsAsItsPage` | AC-3 | pass |
| `TestWikiLineNamesPagesBehindAndCountsTheUnjudged` | AC-8 | pass |
| `TestWikiLineClearsAfterATargetedCommit` | AC-8 | pass |
| `TestWikiLineClearsAPageAFullSyncLeftUnchanged` | AC-8 | pass |
| `TestWebsiteSourceLinksAreIndexedAndNotPublished` | AC-9 | pass |
| `TestDetectionRefusesADirectoryThatRegistersNothing` | AC-6: each of the two command packages must yield a registering function | pass |
| `TestASearchThatRunsOutOfTimeIsAnError` | R-3: the text search has a deadline, and a search cut short is an error. This row and the one above run under `./le test unit pkg path ./internal/le/doc/surface/`, the two below under `./le test unit pkg path ./internal/le/commit/` | pass |
| `TestNoNewsNamesEachChangedPackageAndModule`, `TestCreateAcceptsADirectFixThatAnswers` | AC-5, AC-6: a reason that still holds the printed placeholder is refused | pass |
| `TestReplayNewsGate` | AC-7, first part: 50 commits outside a spec and 5 closures, run with `ZE_REPLAY=1` | pass |

### Boundary Tests (numeric inputs)
N-A: no numeric input.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| The replay of AC-7 | `internal/le/commit/newsreplay_test.go` (`ZE_REPLAY=1`) | What the gate would have asked of a month of real work since 2026-11-25 | pass |

## Subsystems changed
- `internal/le/doc/index` - reads source links from the website pages
- `internal/le/commit` - the owed-page question, the question to a direct fix, the two keys and the `wiki=` line
- `internal/le/site/wiki` - which pages a wiki page follows
- `internal/le/site` - the renderer strips source links from HTML pages
- `internal/le/doc/pages` - new: the command, at the path its name predicts
- `internal/le/doc/reach` - new: the derivation the command and the gate share
- `internal/le/doc/surface` - new: which commands and settings a change touches
- `internal/le/doc/wiring` - calls the changed-symbol reader at its new place, with the same verdicts
- `internal/le/yang/duplicates` - its statement parser takes text as well as files
- `internal/le/yang/glue` - which path holds a shipped module becomes one predicate, with the same answers

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Tooling reads YANG and adds none |
| CLI commands/flags | Yes | `le doc pages list` |
| CLI grammar (keyword before value) | Yes | `list spec <stem>`, `list commit <revision>`, `list path <directory>` |
| Editor autocomplete | N-A | Not a configuration surface |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | Yes | The action answers through the shared renderer |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | N-A | Development tooling |
| Doctor code per problem class | N-A | Development tooling |
| Prometheus counters/metrics | N-A | Development tooling |
| BGP family surface (new SAFI / capability / attribute) | N-A | No protocol |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Development tooling has no declaration |
| 3 | CLI command added/changed? | No | `le` commands are listed by `le help`, not by the operator reference |
| 10 | Test infrastructure changed? | Yes | `docs/contributing/documentation-testing.md`: the index check also reads the website pages, and how the page list, the drift check and the reviewed-claim ledger divide the work |
| 12 | Internal architecture changed? | Yes | `docs/architecture/le-tooling.md`: the new packages and what each answers |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/contributing/committing.md` (the gate, `no-news`, the new keys), `docs/contributing/spec-workflow.md` (the closure's two commits, and what a split owes), `plan/journal/README.md` ("The Fix marker": a fix that changes a command or a setting is now asked), `website/changes/fragments/README.md` (when one is owed, the front matter, and what the weekly report prints for a fragment), `docs/contributing/feature-maturity.md` ("Attestations": what `checked` does and does not say beside `Doc review`), `website/AI.md` (a page that describes a capability carries source links, and they are not published), and the help of `no-news` |

Agent text changes too: `ai/rules/documentation.md` and the spec, close and
review skills name the command.

### Public Pages (BLOCKING when an operator sees the change)
Operators see no change: this is development tooling. The website pages gain
source links, which the published HTML pages do not hold.

## Design presentation

### What changes

One command lists the public pages a change reaches. When a spec closes, the
tooling asks about the few pages closest to the change, and shows the rest as
reading. A fix made outside a spec is asked one question when it changes a
command or a setting. Each closure prints which wiki pages are behind.

Settings are all compared. Commands are not all caught. These kinds of change
are known to be missed, and the reviewer looks for them:

- a value another function builds, such as OSPF's fast-reroute view
- a command registered through a helper outside Ze's two command packages
- an environment variable
- what a command does behind an unchanged declaration

It also asks a little too often: about one direct fix to product code in nine
is asked, and some of those changed nothing an operator sees. They answer in
one sentence.

### Before and after

1. **A spec adds a container setting and forgets the container guide.**
   Before: its fragment says `pages: none: no page covers this`, and it closes.
   After: the closure is refused. It says that `docs/guide/containers.md`
   and `docs/guide/container-shell.md` are pages of the feature `containers`,
   and to update each or, when it is still right, to name it under `checked`.
   The author updates the first and writes
   `checked: docs/guide/container-shell.md`.
2. **A direct fix renames a command.**
   Before: it lands, and nobody is asked anything.
   After: the commit is refused until it carries a fragment, or a reason that
   names the package, such as
   `no-news "internal/component/cmd/show: the command was added this week and is not released"`.
   The refusal prints the declaration as it was and as it is.
3. **A lint commit.** Before and after: nothing is asked.
4. **A spec closes with `no-news` after adding a setting.**
   Before: accepted with any reason.
   After: accepted when the reason names what changed, such as
   `no-news "ze-bgp-conf: the leaf is described in the fragment of the parent spec"`.
   A reason that leaves the module out is refused with its name.
5. **A closure leaves the wiki behind.**
   Before: only the website's backlog is printed.
   After: a second line reads
   `wiki=2 page(s) follow what this work changed: appliance.md, ze-install.md; 100 in all are older than a page they follow, and 76 name none`.
6. **A direct fix with no journal entry writes its news.**
   Before: the fragment is refused, because it must name a spec or a journal row.
   After: it writes `change: rename-show-system-diagnostics` and is accepted.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Refuse a closure until every tied page is answered, as first planned | Measured over 102 closures: the pages tied to a changed file number 15 at the median, and one in six needed a change. Narrowing to the changed symbols gives 7, and one in four. A gate that is wrong three times in four teaches agents to paste answers. The drift check already refuses a page of `docs/` whose claimed Go symbol changed, when CI verifies the work, so a second refusal at closure would ask the same question twice |
| Record `checked` in the reviewed-claim ledger | Its key is a source link, a symbol and an unpushed commit. A feature's page often has no such link, and a row covers nothing once its commit is pushed |
| A `wiki` line written in each fragment, as first planned | Which wiki pages are behind follows from the pages the work changed. A hand-written list would drift from that |
| Also ask about the feature that holds most of the change | Measured over 81 closures: the median rises from 1 page to 3, and 39 closures are asked about more than three |
| Accept a `no-news` that names another fragment | Any old fragment would satisfy it, and a true reason with no fragment to name would be refused, as the closure of `spec-show-rib-2-plugin-declaration` would have been |
| Build Ze before and after, and compare the two command lists | It sees every change, and adds two builds to each commit that touches product code |
| Name the changed command in the refusal | It needs a reader for each way Ze declares one, and each of the readers Ze has covers a few. Asking whether a declaration changed needs none of them |
| Find pages by searching for words taken from the change | A new setting's name is on no page yet, and a common word such as `restart` is on most |
| A list of owed pages kept in a file | Every session would edit it, and git already holds the answer |

### Documents departed from

All are descriptions of today's gate, and none is a decision of Thomas's.

| Page and section | It says today | It says after this work |
|------------------|---------------|-------------------------|
| `docs/contributing/committing.md`, "What the command refuses" | `no-news` on a commit that closes no spec states nothing and is refused | A commit outside a spec that changes a command or a setting gives a fragment or `no-news`. On a commit that changes neither, `no-news` is refused |
| `docs/contributing/committing.md`, "What the command refuses" | A comparison page is refused as an answer when the spec did not change that page | It is accepted when the spec changed the page or the data file its tables come from |
| `docs/contributing/committing.md`, "The keywords" | `no-news` is the reason a spec closure carries no fragment | It is that reason for a closure or for such a direct fix |
| `docs/contributing/committing.md`, "What the command refuses" | A closure carries a fragment or any reason | The reason names each YANG module and Go package whose commands or settings the work changed |
| `docs/contributing/committing.md`, "What the command refuses" | A fragment names a spec or a journal row | It names one of a spec, a journal row or a change |
| `docs/contributing/spec-workflow.md`, "What each closure gate reads" | A commit that closes no spec refuses `no-news` | It refuses it unless it changes a command or a setting. A split still gives none |
| `website/changes/fragments/README.md`, the table of when one is owed | No check enforces a fragment for a fix outside a spec | A fix that changes a command or a setting is asked for one or for a reason |
| `website/changes/fragments/README.md`, the front matter table | `spec` or `journal`, one of the two | `spec`, `journal` or `change`, one of the three, and the optional `checked` |
| `website/changes/fragments/README.md`, the table of when one is owed | A fix's fragment is `<journal-class>-<slug>.md` | A fix with no journal row is `<name>.md`, such as `rename-show-system-diagnostics.md` |
| `docs/contributing/spec-workflow.md`, "Closing a spec" | Commit B gives any `no-news` reason when commit A carries no fragment | The reason names each module and package whose commands or settings the spec changed |
| `website/changes/fragments/README.md`, "Front matter" | Every page named must be one the spec's own commits changed | That holds for `pages`. `checked` names pages the spec did not change, and `compare` also accepts a page whose data file changed |
| `docs/contributing/committing.md`, "What the command refuses" | Any reason after `none` settles the question. `pages: none: no page covers this` closes the spec | It settles only the owed pages it names. With an owed page left out, the closure is refused and names the page |
| `docs/contributing/committing.md`, "What the command refuses", and `website/changes/fragments/README.md`, "Front matter" | A page other work already updated is answered with `none: <page> was updated by <commit or spec>` | The same. When the key already names other pages, the page is named under `checked` |
| `plan/journal/README.md`, "The Fix marker" | No check refuses a `fixed:` row without a fragment | It is refused when the fix changes a command or a setting and gives no reason |
| `docs/contributing/documentation-testing.md`, "How the tools find drift" | The index check scans `docs/`, `ai/patterns/`, `features/` and `ai/doors/` | It also validates the source links of the website-only and comparison pages |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | How strict the closure is about pages tied to the change | (a) recommended: refuse only on the pages of the feature itself and the website-only and comparison pages tied to it, and show the rest as reading; (b) refuse on every tied page, as the plan given to Thomas in conversation on 2026-12-22 said | (a). Thomas, 2026-12-22: "a" |
| C-2 | How completely a changed command is detected | (a) recommended: catch most changes from the source, and state what is missed; (b) leave commands out, and detect settings only; (c) build Ze before and after each change and compare the two command lists | (a). Thomas, 2026-12-22: "a" |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- register `le doc pages list`, with the three wiring tests failing
2. **Phase: Website links** -- the index reads the website pages, and each page that describes a capability gains its source links (AC-9). It comes before the gate, so the gate starts with these pages in view
3. **Phase: Page list** -- features, links and wiki, in their groups (AC-1, AC-2). `features/containers.md` gains the `Components` row that every other declaration has, or the command cannot find it
4. **Phase: Detection** -- YANG statements and Go command declarations, before and after (R-2, R-4)
5. **Phase: Gates** -- `checked`, `change`, `no-news`, and the question to a direct fix (AC-3 to AC-6), then the replay (AC-7)
6. **Phase: Wiki line** -- AC-8
7. **Phase: Agent text** -- the rule and the skills. The rule's sentence "No index lists the pages under `website/`" goes, and the command takes its place. `ai/rules/writing.md` adds the website pages of AC-9 to the trees whose claims carry source links. Each phase above corrects the documentation page it makes wrong

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Correctness | The command and the gate answer from one function |
| Honest absence | A missing wiki and an empty list of registering functions are each reported as not read. A file that does not parse is asked about as a changed declaration |
| Cost | R-3 holds: a commit with no product Go and no YANG parses nothing, and, the two command packages aside, files the commit does not carry are read only after a constant or a variable changed the value it is declared with |
| Operator errors | Each refusal ends with the line to write |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The page command | `./le doc pages list spec <a closed spec's stem>` |
| The replay | its report, pasted |
| The website pages left without a source link | a list of each one and why it makes no claim about Ze's behavior, pasted and read by the reviewer (AC-9) |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | A stem, revision or path reaches git as data, never as an option. A path stays inside the checkout. Wiki text is data |

## Design Insights
- Replay of 2026-12-22, over the 102 closures since 2026-11-20 that touched code and fewer than 400 paths, with the source links as they stood before each spec. These specs changed 399 existing published pages.

| Tie | Pages listed | Of the 399 found | Median per closure |
|-----|--------------|------------------|--------------------|
| A link names a changed file | 2,188 | 343 | 15 |
| A link names a changed symbol, or a changed YANG file | 1,238 | 303 | 7 |

- The wiki, the same day: of 181 pages, 105 name a `docs/` or `features/` page they follow, and 100 of those are older than one of them. `../wiki/containers.md` is among the 100, through `features/containers.md` and an unpublished architecture page. A first trial that looked only at pages named by fragments missed it, which is why AC-8 starts from what the work changed. A closure since 2026-11-20 changed pages that 5 wiki pages follow at the median, and 48 at most.
- Over the same closures the feature a fragment names held none of the change in 21 of 81, and one more fragment named no feature. That is the condition AC-4 prints. A feature is chosen by subject and its `Components` follow the code, so refusing would stop a quarter of the closures, some of them right.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `checked` takes page names and no reason | A reason per page | No gate can judge the reason, and the reviewer reads the page either way |
| A third identity, `change`, for a fragment | Require a journal row for each direct fix | A journal row records a defect left open, and a direct fix leaves none |
| A spec of its own | Keep it in `spec-publish-the-regenerated-command-catalog` | That spec's publications wait on Thomas's orders and would hold this work open, and its directories owe about a hundred verdicts on product decisions this work does not touch |

## Known Limitations
- The gate proves that a page was answered for, never that it is right. That is the reviewer's work.
- A page with no declared tie is not listed. The hand search in `ai/rules/documentation.md` stays for a subject no page declares.
- The detection of a changed command is partial, by Thomas's choice (C-2). It compares the function that registers a command and the values that function names, and enters no other function. Data Flow holds the table of what is known to be missed. The reviewer looks for these, and `ai/skills/ze-review.md` lists them.
- The homepage is not listed: its text is a Go template (`internal/le/site/homebody.go`) and its cards come from `website/data/features.json`, neither of which is a page the index reads.
- An unrelated wiki commit to a page clears it from the `wiki=` count although it was never synced, because git shows that the page moved and not why (AC-8).
- Commits are attributed by the spec's exact name, as the closure review does it. Work landed under an earlier name of a renamed spec, or under a spec later split into others, is not judged. Its author names those commits to `./le doc pages list commit` by hand.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [x] Metadata table present, with a valid Status, Depends, Phase and Updated
- [x] No code snippets
- [x] Current Behavior and Data Flow sections completed
- [x] AC-N rows carry testable assertions
- [x] Every assumption has a Basis and a validation method

### Goal Gates (MUST pass)
- [x] AC-1..AC-9 all demonstrated
- [x] Wiring Test table complete
- [x] The targeted tests for what changed pass, run in the main checkout by the main thread
- [x] Every A-N confirmed or broken

### TDD
- [x] Tests written
- [x] Tests FAIL (paste output)
- [x] Tests PASS (paste output)

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove` this spec, in the same script

---

## Implementation Summary

### What Was Implemented
- `./le doc pages list` (`spec <stem>`, `commit <revision>`, `path <directory>`) in `internal/le/doc/pages/` (`actions.go`, `change.go`, `pages.go`, `register.go`, `report.go`, `subject.go`), registered in `internal/le/register.go`.
- Shared derivation in `internal/le/doc/reach/` (`reach.go`, `ties.go`, `comparison.go`) classifying public pages into `Owed`, `ToRead`, and `Wiki`, stripping `#section` fragments on `Page` rows and treating changed `website/data/comparisons/*.json` data files as changed comparison pages.
- Website source-link population in `internal/le/doc/index/` (`website.go`, `touched.go`, `codetodocs.go`, `codetodocs_report.go`, `actions.go`) and `internal/le/doc/wiring/` (`checks.go`, `reviewed.go`, `sources.go`), keeping website links separate from `docs/` coverage/read-hooks while validating them in `./le doc index check`.
- Source-link comment stripping for HTML-authored pages in `internal/le/site/authored.go` (`publishAuthoredPage` -> `stripSourceComments` in `doctransform.go`), while `publishFrozenDeck` keeps talk decks untouched.
- Command and YANG setting change detection in `internal/le/doc/surface/` (`surface.go`, `modules.go`, `packages.go`, `packages_follow.go`, `packages_registering.go`, `packages_source.go`), reusing `internal/le/yang/duplicates/canonical.go` (`Parse`, `Statement`) and `internal/le/yang/glue/sources.go` (`IsDaemonModule`).
- Commit news gate extensions in `internal/le/commit/`: `newsOwedPages` / `newsCheckedPages` / `newsDeclinedNaming` (`newsowed.go`), `newsDirectFix` / `newsClosureSurface` / `newsChangeNameProblem` (`newssurface.go`), `newsClosureReports` (`newsreport.go`), `newsFragmentRefusal` (`newsfragment.go`), `newsClosurePagesProblem` (`newspages.go`), and full-month `TestReplayNewsGate` (`newsreplay_test.go`).
- Wiki lag derivation and reporting in `internal/le/site/wiki/` (`follows.go`, `behind.go`, `index.go`).
- Agent rules and skills updated in `3b06779eae` (`ai/rules/documentation.md`, `ai/rules/writing.md`, `ai/skills/ze-{close,doc-update,implement,review,spec}.md`, `plan/templates/TEMPLATE*.md`).

### Bugs Found/Fixed
- `3b06779eae` repaired seven review findings from the stopped session (`searchTree` bounded by `searchBound` in `internal/le/doc/surface/surface.go`; non-empty registering-function guard in `packages_registering.go`; placeholder refusal in `newssurface.go`).
- `publishAuthoredPage` (`internal/le/site/authored.go`) did not call `stripSourceComments`, leaking `<!-- source: ... -->` comments into HTML-authored pages and their converted Markdown mirrors (broken A-3); fixed and verified by `TestWebsiteSourceLinksAreIndexedAndNotPublished`.

### Documentation Updates
- `docs/architecture/le-tooling.md`: added "The public pages a change reaches" and "What a change does to commands and settings" (`<!-- source: internal/le/doc/pages/pages.go -- pagesReached -->`, `<!-- source: internal/le/doc/reach/reach.go -- Derive -->`, `<!-- source: internal/le/doc/surface/surface.go -- Compare -->`, `<!-- source: internal/le/site/wiki/behind.go -- Behind, Report -->`).
- `docs/contributing/committing.md`: updated `no-news`, `newsFragmentRefusal`, `newsOwedPages`, `newsClosureReports`, `newsDirectFix`, and added `<!-- source: internal/le/commit/newsreplay_test.go -- TestReplayNewsGate, reportClosureOwedPages -->`.
- `docs/contributing/documentation-testing.md`: documented website anchor checking in `./le doc index check` (with non-behavioral unlinked pages and `drawnPage` templates under `website/pages/`) and the four-mechanism table (`<!-- source: internal/le/doc/index/website.go -- IsWebsitePage -->`, `<!-- source: internal/le/doc/index/touched.go -- ClaimedSymbolsTouched -->`).
- `docs/contributing/spec-workflow.md`: updated "What each closure gate reads" and "Closing a spec" (`<!-- source: internal/le/commit/newsreport.go -- newsClosureReports -->`).
- `docs/contributing/feature-maturity.md`: added `checked` vs `Doc review` under "Attestations" (`<!-- source: internal/le/commit/newsowed.go -- newsCheckedPages, newsOwedText -->`).
- `website/changes/fragments/README.md`: updated `When one is owed` and `Front matter` (`change`, `checked`, `none:` naming, `<!-- source: internal/le/commit/newsowed.go -- newsDeclinedNaming -->`, `<!-- source: internal/le/commit/newssurface.go -- newsDirectFix, newsChangeNameProblem -->`).
- `plan/journal/README.md`: updated "The Fix marker" (`<!-- source: internal/le/commit/newssurface.go -- newsDirectFix, newsChangeNameProblem -->`).
- `website/AI.md`: documented website source links and HTML stripping (`<!-- source: internal/le/site/doctransform.go -- stripSourceComments -->`, `<!-- source: internal/le/site/authored.go -- publishAuthoredPage -->`).
- `./le doc check all`: 0 findings on the 5 edited doc pages or any `website/` pages (exited 1 only due to 2 pre-existing unrelated `CAPTURE UNRESOLVED` lines in `plan/journal/behavior-change-leaves-repository-users-stale.md` and `plan/journal/command-takes-an-untyped-positional-value.md`, sandbox read blocks on `../wiki` and `../gh-pages`, and unrelated dirty-tree `Source anchors` in other files).
- `./le doc index check`: `checked 19780 code paths, 1257 packages`, `checked 535 source links in 80 website pages`, 0 findings on the 5 edited doc pages or website pages.
- Public Pages: development tooling only (`no-news` applies).
- Wiki pages left behind: none caused by this tooling spec (development tooling does not modify `docs/` operator guides; `/ze-doc-update` handles the standing wiki backlog when syncing).

### Deviations from Plan
- Assumption A-3 was broken (`origin/gh-pages:labs/netlab/index.html` leaked 17 source links because `publishAuthoredPage` did not strip them); extended `publishAuthoredPage` (`internal/le/site/authored.go`) to call `stripSourceComments`.
- `TestReplayNewsGate` (`internal/le/commit/newsreplay_test.go`) was completed in two increments: `3b06779eae` landed the initial 50-commit / 5-closure replay, and this closure's final edit extended it to all non-merge commits since `2026-11-25` (510 direct commits, 228 closures, 176 evaluated for owed pages) using bounded parallel workers (`runReplayWorkers`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-3 assumed `stripSourceComments` kept source links off all published website HTML pages | `publishAuthoredPage` (`internal/le/site/authored.go`) did not call `stripSourceComments`, so HTML-authored pages published comments in HTML and converted Markdown mirrors | Inspected `origin/gh-pages:labs/netlab/index.html` during design/AC-9 check | Called `stripSourceComments` in `publishAuthoredPage` and added `TestWebsiteSourceLinksAreIndexedAndNotPublished` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| G-1: one command lists the public pages a change reaches | Done | `internal/le/doc/pages/actions.go` `answerList`, `internal/le/doc/pages/pages.go` `pagesReached` | Supports `spec <stem>`, `commit <revision>`, `path <directory>` |
| G-2: a closure answers for the pages closest to its change | Done | `internal/le/commit/newsowed.go` `newsOwedPages`, `internal/le/doc/reach/reach.go` `Derive` | Refuses unanswered `Owed` pages; prints `ToRead` counts via `newsClosureReports` |
| G-3: `no-news` cannot hide a changed command or setting | Done | `internal/le/commit/newssurface.go` `newsClosureReasonProblem`, `newsClosureSurface` | Verifies whole-name presence of every changed YANG module and Go package |
| G-4: a fix outside a spec answers for what operators see | Done | `internal/le/commit/newssurface.go` `newsDirectFix`, `internal/le/commit/newsfragment.go` `newsChangeFileProblem` | Accepts `change:` fragments or `no-news` naming changed modules/packages |
| G-5: what the wiki lacks is known at each closure | Done | `internal/le/site/wiki/behind.go` `Behind`, `Report`; `internal/le/commit/newsreport.go` `newsClosureReports` | Emits `wiki=` line from `.source-commit` and wiki commit dates |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/le/doc/pages/pages_test.go` `TestPagesListAnswersThroughTheCommand`; `./le doc pages list spec bgp-netns` | Exited 0 (`files: 171`, `Features: 20`, `Owed: 27`, `To read: 98`, `Wiki: 8`) |
| AC-2 | Done | `internal/le/doc/pages/pages_test.go` `TestPagesListSaysTheWikiWasNotRead` | Reports explicit `ErrNoWiki` notice instead of empty list |
| AC-3 | Done | `internal/le/commit/newsowed_test.go` `TestCreateAcceptsAClosureThatAnswersEveryOwedPage`, `TestCompareAcceptsAPageWhoseDataChanged`, `TestNoneNamingAnOwedPageAnswersForIt` | Accepts changed, `checked`, and `none:`-named owed pages |
| AC-4 | Done | `internal/le/commit/publicpages_test.go` `TestCreateRefusesAClosureThatLeavesAnOwedPageUnanswered`; `newsowed_test.go` `TestCreateOwesPagesTiedToTheClosuresOwnFirstCommit`, `TestCreateOwesAPageDeclaredWithASection`, `TestCreatePrintsAFeatureThatHoldsNoneOfTheChange`, `TestRefusalSaysAnEditedDocsPageOwesADocReview` | Prints missing pages, ties, `checked:` line, and `Doc review` note |
| AC-5 | Done | `internal/le/commit/newssurface_test.go` `TestNoNewsNamesEachChangedPackageAndModule`, `TestNoNewsJudgesTheClosuresOwnFirstCommit`, `TestNoNewsMatchesWholeNames`; `modules_test.go` `TestDetectionJudgesAModuleAnEarlierCommitRemoved`, `TestDetectionIgnoresAnUncommittedModule` | Whole-name match across landed commits and closure script |
| AC-6 | Done | `internal/le/commit/publicpages_test.go` `TestCreateAsksAFixOutsideASpecThatChangesACommand`; `newssurface_test.go` `TestCreateAcceptsADirectFixThatAnswers`, `TestCreateAsksNothingOfALintCommit`, `TestChangeFragmentIdentity`; `packages_test.go` | Handles `change:`, `no-news`, lint commits, and spec commits |
| AC-7 | Done | `internal/le/commit/newsreplay_test.go` `TestReplayNewsGate` (`ZE_REPLAY=1`) | 510 direct commits (80 asked), 228 closures (5 asked), 176 owed evaluations (median 1.0 <= 3) |
| AC-8 | Done | `internal/le/site/wiki/behind_test.go` `TestWikiLineNamesPagesBehindAndCountsTheUnjudged`, `TestWikiLineClearsAfterATargetedCommit`, `TestWikiLineClearsAPageAFullSyncLeftUnchanged`; `newsowed_test.go` `TestClosureNamesTheWikiPagesItLeavesBehind` | Targeted commits and full syncs update lag accurately |
| AC-9 | Done | `internal/le/site/sourcelinks_test.go` `TestWebsiteSourceLinksAreIndexedAndNotPublished`, `TestTalkDeckIsPublishedUnchanged`, `TestStripSourceCommentsKeepsTheTextAroundThem`; `internal/le/doc/index/website_test.go`; `./le doc index check` | 535 source links in 80 website pages; 9 non-behavioral + 7 `website/pages/*` templates audited |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| All 37 unit tests + `TestReplayNewsGate` | Done | `internal/le/commit/`, `internal/le/doc/{index,pages,reach,surface,wiring}/`, `internal/le/site/{,wiki/}`, `internal/le/yang/{duplicates,glue}/` | Every listed test exists with exact name and passed in main-thread runs |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| Implementation + unit tests + rules/skills/templates | Done | Landed in `3b06779eae` (88 files) |
| `internal/le/commit/newsreplay_test.go` | Done | Extended in working tree for full-month AC-7 replay |
| 5 departed docs (`committing.md`, `documentation-testing.md`, `spec-workflow.md`, `website/changes/fragments/README.md`, `plan/journal/README.md`) | Done | Updated in `3b06779eae` and refined in working tree |

### Audit Summary
- **Total items:** 5 Goals, 9 ACs, 38 test entries, 5 departed doc files
- **Done:** All 5 Goals, 9 ACs, 38 tests, 5 departed doc files
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (A-3 HTML comment stripping in `publishAuthoredPage`; parallel AC-7 replay extension in `newsreplay_test.go`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| G-1: one command lists the public pages a change reaches | Unit + CLI command run | `TestPagesListAnswersThroughTheCommand` (`internal/le/doc/pages/pages_test.go`) and `./le doc pages list spec bgp-netns` (`exit 0`, `files: 171`, `Features: 20`, `Owed: 27`, `To read: 98`, `Wiki: 8`) |
| G-2: a closure answers for the pages closest to its change | Unit + AC-7 replay | `TestCreateAcceptsAClosureThatAnswersEveryOwedPage`, `TestCreateRefusesAClosureThatLeavesAnOwedPageUnanswered`, and `TestReplayNewsGate` (`closures owed pages: 176 evaluated, median 1.0, mean 1.45, worst 16`) |
| G-3: `no-news` cannot hide a changed command or setting | Unit + AC-7 replay | `TestNoNewsNamesEachChangedPackageAndModule`, `TestNoNewsJudgesTheClosuresOwnFirstCommit`, `TestNoNewsMatchesWholeNames`, and `TestReplayNewsGate` (`closures: 228 judged, 0 unjudged, 5 asked`) |
| G-4: a fix outside a spec answers for what operators see | Unit + AC-7 replay | `TestCreateAsksAFixOutsideASpecThatChangesACommand`, `TestCreateAcceptsADirectFixThatAnswers`, `TestChangeFragmentIdentity`, and `TestReplayNewsGate` (`commits outside a spec: 510 judged, 0 unjudged, 80 asked`) |
| G-5: what the wiki lacks is known at each closure | Unit tests | `TestWikiLineNamesPagesBehindAndCountsTheUnjudged`, `TestWikiLineClearsAfterATargetedCommit`, `TestWikiLineClearsAPageAFullSyncLeftUnchanged`, `TestClosureNamesTheWikiPagesItLeavesBehind` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Publishing regenerated `../gh-pages` and `../wiki` artifacts | Explicitly outside this spec ("Publishing the site and the wiki is outside this spec") | `plan/post-release/engineering/spec-publish-the-regenerated-command-catalog.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/public-pages-a-change-reaches-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md` |
| `./le spec review check` | clean |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents+ze-go-style |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| - | - | None (0 BLOCKER, 0 ISSUE across `3b06779eae` and working-tree diff) | - | - |

## Pre-Commit Verification

### Files Exist (ls)
Verified on disk (`ls -l`): `internal/le/commit/{newsowed,newsowed_test,newsreplay_test,newsreport,newssurface,newssurface_test,publicpages_test}.go`, `internal/le/doc/index/{touched,website,website_test}.go`, `internal/le/doc/pages/{actions,change,pages,pages_test,register,report,subject}.go`, `internal/le/doc/reach/{comparison,comparison_test,reach,reach_test,ties}.go`, `internal/le/doc/surface/{modules,modules_test,packages,packages_follow,packages_registering,packages_source,packages_test,surface,surface_test}.go`, `internal/le/doc/wiring/sources_website_test.go`, `internal/le/site/sourcelinks_test.go`, `internal/le/site/wiki/{behind,behind_test,follows}.go`, `internal/le/yang/duplicates/{canonical,canonical_test}.go`, `internal/le/yang/glue/daemonmodule_test.go`.

| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/commit/newsreplay_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 18820 27 Dec 23:25 internal/le/commit/newsreplay_test.go` |
| `internal/le/doc/pages/actions.go` (and 37 sibling new `.go` files) | Yes | All 39 new `.go` files from `3b06779eae` verified present via `ls -l` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `./le doc pages list` lists all tied public groups + feature declaration | `./le doc pages list spec bgp-netns` exited 0 (`files: 171`, `Features: 20`, `Owed: 27`, `To read: 98`, `Wiki: 8`); `doc/pages` unit tests pass (`TestPagesListAnswersThroughTheCommand`) |
| AC-2 | Missing `../wiki` states wiki was not read | `doc/pages` unit tests pass (`TestPagesListSaysTheWikiWasNotRead` asserts `ErrNoWiki` notice in `pagesReached`) |
| AC-3 | Closure accepts updated, `checked`, or `none:`-named owed pages | `internal/le/commit` news tests pass (`TestCreateAcceptsAClosureThatAnswersEveryOwedPage`, `TestCompareAcceptsAPageWhoseDataChanged`, `TestNoneNamingAnOwedPageAnswersForIt`) |
| AC-4 | Refusal names owed pages, ties, `checked:` line, and `Doc review` duty | `internal/le/commit` news tests pass (`TestCreateRefusesAClosureThatLeavesAnOwedPageUnanswered`, `TestRefusalSaysAnEditedDocsPageOwesADocReview`, `TestCreatePrintsAFeatureThatHoldsNoneOfTheChange`) |
| AC-5 | `no-news` closure requires whole names of changed modules and packages | `internal/le/commit` + `internal/le/doc/surface` unit tests pass (`TestNoNewsNamesEachChangedPackageAndModule`, `TestNoNewsJudgesTheClosuresOwnFirstCommit`, `TestNoNewsMatchesWholeNames`) |
| AC-6 | Non-spec commit changing command/setting requires fragment (`change:`/`journal:`) or `no-news` | `internal/le/commit` + `internal/le/doc/surface` unit tests pass (`TestCreateAsksAFixOutsideASpecThatChangesACommand`, `TestCreateAcceptsADirectFixThatAnswers`, `TestCreateAsksNothingOfALintCommit`) |
| AC-7 | Replay over month's closures and commits (`median <= 3`) | `ZE_REPLAY=1` `TestReplayNewsGate` passed in 506.53s (non-race) and 903.803s (`-race`): 510 direct commits (80 asked, 11 unchanged-with-fragment; median 0.76s, worst 5.40s); 228 closures (5 asked, 69 unchanged-with-fragment; median 2.81s, worst 88.35s); 176 owed evaluations (52 no fragment, 0 unparseable; sum 255, mean 1.45, median 1.0, worst 16; 20 with `owedUnchanged>3` listed) |
| AC-8 | Closure prints `wiki=` line from `.source-commit` and wiki HEAD dates | `internal/le/site/wiki` + `internal/le/commit` unit tests pass (`TestWikiLineNamesPagesBehindAndCountsTheUnjudged`, `TestWikiLineClearsAfterATargetedCommit`, `TestWikiLineClearsAPageAFullSyncLeftUnchanged`, `TestClosureNamesTheWikiPagesItLeavesBehind`) |
| AC-9 | Website pages carry validated source links; published HTML & converted mirrors strip them; talk decks frozen; non-behavioral pages documented | `./le doc index check` (`checked 535 source links in 80 website pages`, 0 findings on website); `internal/le/site` tests pass (`TestWebsiteSourceLinksAreIndexedAndNotPublished`, `TestTalkDeckIsPublishedUnchanged`, `TestStripSourceCommentsKeepsTheTextAroundThem`); unlinked audit via `git ls-files website/`: 9 non-behavioral pages (`website/compare/comparison.md` overview, `website/compare/igp/projects.md` project table, `website/contribute/contribute.md`, `website/contribute/guide.md`, `website/demos/index.md`, `website/docs/docs.md`, `website/license/license.md`, `website/reference/index.md` index/contribution/license pages, `website/style-guide/index.html` CSS/layout guide) + 7 `website/pages/*` `drawnPage` templates (`activity.html`, `break.html`, `front.html`, `ready.html`, `use-cases.examples.md`, `use-cases.html`, `year.html`) |

### Wiring Verified (end-to-end)
| Entry Point | Test / Handler | Verified |
|-------------|----------------|----------|
| `./le doc pages list` | `internal/le/doc/pages/register.go` (`init` -> `leroot.Register`), `internal/le/register.go`, `TestPagesListAnswersThroughTheCommand` | Yes (unit test exercises CLI action table end-to-end) |
| `./le commit create` (closure owed pages) | `internal/le/commit/newsfragment.go` `newsFragmentRefusal` -> `newsClosurePagesProblem` -> `newsOwedPages`, `TestCreateRefusesAClosureThatLeavesAnOwedPageUnanswered` | Yes (creates real temp git repo + runs `Create`) |
| `./le commit create` (non-spec surface check) | `internal/le/commit/newsfragment.go` `newsFragmentRefusal` -> `newsDirectFix` -> `newsSurface`, `TestCreateAsksAFixOutsideASpecThatChangesACommand` | Yes (creates real temp git repo + runs `Create`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestReplayNewsGate`: 176 evaluated closures had `median=1.0` unchanged owed pages (`mean=1.45`, `sum=255`, `worst=16`, 20 > 3), well within `<= 3` threshold |
| A-2 | confirmed | `TestReplayNewsGate`: 510 non-spec commits touching product Go/YANG were judged; 80 asked (15.7%), median 0.76s, worst 5.40s |
| A-3 | broken | `origin/gh-pages:labs/netlab/index.html` held 17 source comment lines; fixed by calling `stripSourceComments` in `publishAuthoredPage` (`internal/le/site/authored.go`), verified by `TestWebsiteSourceLinksAreIndexedAndNotPublished` |
| A-4 | confirmed | 105 of 181 wiki pages carry `Adapted from` notes naming `docs/`/`features/` pages; `sitewiki.Report` reports behind counts alongside `Unjudged` count (`TestWikiLineNamesPagesBehindAndCountsTheUnjudged`) until `/ze-doc-update` backfills remaining notes |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Category 1 (Feature declaration) — No | Development tooling under `internal/le/` has no `features/*.md` entry; `git grep -l "doc pages" features/` is empty | Yes |
| Category 3 (Operator CLI reference) — No | `le` commands register under `leroot.Register`, excluded from daemon catalog (`internal/le/doc/yangcontract/helpshape.go`) | Yes |
| Category 10 (`docs/contributing/documentation-testing.md`) — Yes | Updated "How the tools find drift" with website anchor population, 9 non-behavioral pages + 7 `drawnPage` templates under `website/pages/`, and 4-mechanism table (`internal/le/doc/index/website.go`, `touched.go`) | Yes |
| Category 12 (`docs/architecture/le-tooling.md`) — Yes | Added "The public pages a change reaches" and "What a change does to commands and settings" anchored to `docpages`, `docreach`, `docsurface`, `sitewiki`, `yangduplicates`, `yangglue` | Yes |
| Category 17 (`committing.md`, `spec-workflow.md`, `fragments/README.md`, `plan/journal/README.md`, `feature-maturity.md`, `website/AI.md`) — Yes | All 15 departed rows in `## Design documents` verified updated in the 5 departed pages + `feature-maturity.md` + `website/AI.md`; `./le doc index check` 0 findings on edited docs | Yes |
