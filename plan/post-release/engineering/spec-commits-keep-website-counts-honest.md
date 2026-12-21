# Spec: commits-keep-website-counts-honest

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Development tooling: it changes what `./le commit create` refuses and changes no shipped binary, so the release-scope rule (`ai/META-DECISIONS.md`, "Goal and scope") files it after the release. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The website publishes two headline counts: the specs left to the first release,
split into component tiles, and the share of RFC MUST requirements that Ze
proves. Both are derived from files an author has to remember to write. New Go
code can land while those files say nothing about it, and the counts then read
as complete when they are not.

`./le commit create` must refuse that drift when it is introduced:

1. Shipped Go that starts citing an RFC section while the RFC is accounted for
   nowhere.
2. A new plugin or component that no `features/*.md` declaration covers, and a
   spec whose `Subsystem` contradicts the owner of the directories it changes.
3. A spec closed while an RFC requirement named in its `RFC gaps` row is still
   open and no open spec took it over.
4. An RFC summary added or edited so that its requirements leave the published
   count or are gated on a list nobody walked.
5. A `features/*.md` declaration that starts listing an RFC accounted for
   nowhere.

Each check judges only what the commit adds or changes, never debt the parent
already holds. Each refusal is an `opererr` message that names the exact fix.
Each check registers where a registry exists.

The sixth item of the request, deriving the component tiles' `capabilities` and
`limitations` text from the declarations, is evaluated and left out (Choice
C-2). No file under `website/` is edited.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the platform door
  → Constraint: a check registers from its own `init()` and is discovered; the commit code names no feature.
- [ ] `docs/architecture/le-tooling.md` - the primary page of every subsystem changed
  → Constraint: `./le commit create` judges the explicitly named files or hunks; a guard must not block its own author's repair.
- [ ] `docs/contributing/committing.md` - the commit gates and the change-set check table
  → Constraint: a change-set check refuses only what the commit adds; a check that cannot judge answers an error (exit 3), never a pass.
  → Decision: the new checks join the two commands that already exist, `./le rfc check` and `./le feature check`, because a registered name is the command an operator types and one name registers once.
- [ ] `docs/contributing/rfc-conformance-gates.md` - enrolment, sign-off, public row, figures
  → Constraint: one predicate says an RFC is implemented (`Implements`), and one derivation gives its figures (`StemFiguresOf`). Neither is restated.
- [ ] `docs/contributing/feature-maturity.md` - the declaration format
  → Constraint: editing a declaration other than its `Subsystem` row makes its `Doc review` stale, so the refusal text says to renew the review.
- [ ] `docs/contributing/spec-workflow.md` - the header rows and closure
  → Constraint: a spec that moves, is renamed or is split is not closed.
- [ ] `docs/contributing/gh-pages.md`, "Homepage countdown to the first release" - what the tiles show
  → Constraint: the tiles already list features by `Subsystem`, so a missing or wrong declaration changes what a tile shows.
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Protocol and RFC scope"
  → Constraint: no summary is written or enrolled for an RFC that no profile lists. The one exception is a protocol Ze uses but does not implement itself, such as HTTP from Go's standard library: its summary is kept as a reference, marked out of scope, and counts in no figure.
  → Constraint: a `{lower-layer}` row is met by the layer under Ze and still owes a test; until that test is proven it is a gap in testing.
- [ ] `standards/rfc/declined/README.md`, `standards/reference/README.md`
  → Constraint: `declined` means Ze will never implement the document, and only the owner moves a document out of `standards/reference/`. Neither fits an RFC that Ze's own code follows.

**Key insights:**
- An RFC joins a profile only through a row of its own summary. An RFC with no summary is therefore in no profile, and the standing rule forbids writing one until Thomas brings the RFC into scope.
- 233 RFCs are cited by section in shipped Go; 52 of them have no summary. They are existing debt and are never refused.
- Three homes exist: an enrolled, walked summary with a public row for an RFC Ze implements in scope; an out-of-scope summary for a protocol other code implements for Ze; `declined` for one Ze never implements. None exists for an RFC that Ze's own code follows while no profile lists it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/commit/changecheck/changecheck.go` - the seam: a named check judges a `Change` holding carried paths, removed paths, the parent and the carried selection.
- [ ] `internal/le/commit/specsubsystem.go` - refuses a missing, repeated or unknown `Subsystem` id; never compares it with the directories the spec changes.
- [ ] `internal/le/commit/designapproval.go` - `departureRefusal`, the closure gate that reads the closed spec as the parent held it.
- [ ] `internal/le/rfc/discriminate_commit.go` - the one RFC check at commit time; judges proof records only.
- [ ] `internal/le/rfc/check_ratchets.go` - enrolment, sign-off and new-summary checks; they run in `./le rfc check`, over a whole tree.
- [ ] `internal/le/rfc/check_status.go` - `checkPublicRowMonotonic`; runs in the same whole-tree check.
- [ ] `internal/le/rfc/implemented.go` - `Implements`: enrolled, Implementation `ze` or `mixed`, and a public row. Without the row the RFC leaves the published count.
- [ ] `internal/le/rfc/profilecoverage.go` - which rows are proven, excluded or open.
- [ ] `internal/le/rfc/signoff.go` - `evaluateExtraction` judges one sign-off against the source text.
- [ ] `internal/le/feature/check.go` - `./le feature check`; registers no commit check.

**Behavior to preserve:**
- Every existing gate, its order, its exit codes and its refusal texts, except that the owner-record guard's text gains the scope command, and the decision-page check also covers the five trees added to the shipped list.
- `./le rfc check` and `./le feature check` over a whole tree keep their verdicts, with two exceptions: `./le rfc check` also judges the form of the new record of Choice C-1, and an RFC source text it cannot read becomes an error instead of an absent text. A feature's `RFCs` entry still needs a summary.
- A commit that touches no judged file pays no measurable cost.

**Behavior to change:**
- `./le commit create` refuses the five kinds of drift in the Task.

**Measurements, 2026-12-21:**

| Question | Result |
|----------|--------|
| Commits of 2026-10-24 to 2026-12-21 that touch the shipped trees, the four added ones included, test files left out | 2,500 examined, 453 add a section citation |
| How many the "newly cited in the tree" rule would refuse | 15, each for an RFC with no summary: `e1bb8f9d77`, `553606ad81`, `a605fdbd05`, `5d0ef9d66a`, `abeb7d6535`, `fbdd9a82e7`, `7c9228de06`, `091e347f4b`, `2bebae34b5`, `987f0e052b`, `ba972d0bb6`, `7ff7614e5f`, `0dc36bd960`, `2c67ac4254`, `ba03d7c2c7` |
| How many a rule judging each added comment would refuse | 33; the other 18 only extend existing debt |
| Specs with a `Subsystems changed` section that can be compared | 24, of which one contradicts its owner: `spec-single-owner-reload-reconcile-2-iface-reconcile`, tagged `daemon`, directories owned by `forwarding` |
| Closed specs that named RFC gaps, over about 5,000 commits under `plan/` | 34, of which 4 left a named row open. Two of the four recorded where the open part went and two did not |
| Plugin and component directories with neither a package `init` function nor a YANG module, over tracked files | 4: `aihelp`, `debug`, `engine`, `gokrazy`, all under `internal/component` |

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The change-set seam | `internal/le/commit/changecheck/changecheck.go` `Register` | Runs each registered check over the commit | extends: the feature tooling registers its first check; the RFC tooling's registered check judges more |
| The RFC commit check | `internal/le/rfc/discriminate_commit.go` `judgeStaleRecords` | Refuses a proof record the commit makes stale | extends: it becomes one of three judges behind the same registered name |
| Whole-tree RFC checks | `internal/le/rfc/check_ratchets.go` `checkNewSummaries`, `checkEnrolment`; `internal/le/rfc/check_status.go` `checkPublicRowMonotonic` | Judge every summary in `./le rfc check` | extends: the per-summary rule of each is called for the carried summaries, never copied |
| The implemented-RFC predicate | `internal/le/rfc/implemented.go` `Implements` | Decides which RFCs the published share counts | extends: the "accounted for" answer is built on it |
| What a row still owes | `internal/le/rfc/next.go` `rowOwes` | Answers "nothing", "Ze code" or "a test of the layer under Ze" for one row, by the rules of the published figures | extends: closure asks it about each named row |
| Out-of-scope reference summary | `standards/rfc/short/rfc9110.md`; `internal/le/rfc/check_status.go` `checkOutOfScope` | Holds a protocol Ze uses and other code implements; it owes an extracted checklist and a dated decision | extends: it is an accepted disposition, and the refusal names it as the route for such a protocol |
| Declined and reference documents | `standards/rfc/declined/README.md`, `standards/reference/README.md` | Hold documents that oblige Ze to nothing | extends: neither accounts for an RFC Ze's own code follows, because an author can add either alone. The scope record is added beside them (Choice C-1). `declined` holds only two Internet-Drafts today |
| The owner terminal gate | `internal/le/le/human/human.go` `RequireAuthorization` | Refuses an owner action outside an interactive terminal and prints the line to run | extends: `./le rfc scope` is one more action behind it |
| Owner approval with a matching record | `internal/le/deps/approve.go` `Approve`, `Recorded` | Writes a tracked ledger row and an untracked record that the commit gate matches | extends: the scope record and its receipt follow the same pattern, one file per RFC |
| The guarded owner records | `internal/le/hookruntime/ownerrecord.go` `writeOwnerRecord`, `bashOwnerRecord` | Refuses every agent write under `tmp/spec-design/` | extends: the receipt lives there, so what the guard refuses is unchanged; its message gains the scope command |
| Subsystem gate | `internal/le/commit/specsubsystem.go` `specSubsystemRefusal` | Judges that the id exists | extends: it also compares the id with the directories' owners |
| Feature declarations | `internal/le/feature/check.go` `checkPaths`; `Parse` in the same package | Tie `Components`, `Subsystem` and `RFCs` together | extends: read at commit time for the changed entries |
| A spec's declared directories | `internal/le/spec/citation/subsystems.go` `SpecSubsystemDirs`; `internal/le/feature/check.go` `touches` | Reads the directories; matches them with a feature's `Components` for its open fixes | extends: the owner comparison reads the same directories with the same path-boundary match |
| `RFC gaps` parser | `internal/le/spec/status/specstatus.go` `RFCGaps`, `ResolveRFCGaps` | Splits the cell and finds each item's summary | extends: the closure gate reads the closed spec and the open specs through it |
| Excluded rows that owe a test | `plan/release/validation/spec-excluded-requirement-owes-an-observable-test.md` | Plans a gate for an excluded row Ze could still observe | does not apply: it changes what a row owes, and this gate follows whatever `rowOwes` answers |
| Closure gate | `internal/le/commit/designapproval.go` `departureRefusal`; `internal/le/spec/path/closure.go` `ClosedStems` | Finds the closed spec and judges its parent text | extends: the RFC gaps gate uses the same closure detection |
| Tree export | `internal/le/repo/export/export.go` `Commit` | Writes one git tree to an empty directory for reading | extends: the closure gate derives figures from the tree the commit leaves |
| Scoped RFC check | `plan/post-release/engineering/spec-scoped-gates.md` | Plans a faster `./le rfc check` for a developer's change | does not apply: it narrows a command run by hand and refuses no commit, so its scope cannot take this work |
| Shared gate populations | `plan/post-release/engineering/spec-gates-share-one-semantic-population.md` | Plans one shared population for existing gates | does not apply: it changes how existing gates select, not what a commit owes |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/contributing/committing.md` | What the command refuses | gates of `internal/le/commit` | "A check judges only what the commit adds and never an instance its parent already held" | agrees | Every new check compares with the parent, and AC-1 to AC-7 each name the debt that survives |
| `docs/contributing/rfc-conformance-gates.md` | The ratchets | checks of `internal/le/rfc` | "Each fires only on a real downgrade" | agrees | The summary check compares problem kinds with the parent and calls the same per-summary rules |
| `docs/contributing/feature-maturity.md` | Attestations | checks of `internal/le/feature` | "A Doc review older than the newest change to a listed Docs page or to the declaration file is refused at every level" | agrees | The commit check leaves that judgment to `./le feature check`, and its message tells the author to renew the review |
| `ai/META-DECISIONS-SITUATIONAL.md` | Protocol and RFC scope | rule on RFC scope | "no summary is written or enrolled for an RFC that no profile lists" | agrees | The scope record is no summary: it holds no requirement, enrols nothing and enters no figure. A summary is written only once Thomas names the profile |
| `ai/META-DECISIONS-SITUATIONAL.md` | Protocol and RFC scope | rule on RFC scope | "waits for Thomas's scope decision" | agrees | Check 1 is this rule: it refuses until his scope record exists, and until the summary is finished when he brings the RFC into a profile |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | page of the RFC gates | "waits until Thomas brings that RFC into a profile" | agrees | Check 1 holds the commit, only his terminal writes the record, and an RFC the parent already cites is not judged |
| `ai/META-DECISIONS-SITUATIONAL.md` | Protocol and RFC scope | rule on RFC scope | "a protocol Ze uses but does not implement itself" | agrees | Such an RFC takes the out-of-scope summary this rule allows, and the refusal says so |
| `docs/architecture/le-tooling.md` | Design decisions | primary page | "For Codex CLI, use the in-process adapter" | agrees | No harness adapter changes. One hook refusal gains a line of text, and what it refuses stays the same |
| `docs/contributing/spec-workflow.md` | Design decisions | page of the spec gates | "only writes in a choice Thomas himself made" | agrees | Design approval is untouched; the closure gate added here reads no approval |
| `docs/architecture/testing/interop.md` | Design decisions | anchored page | "checks only the kernel capabilities it actually requires" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | anchored page | "End the historical 4.2 api-flow comparison" | agrees | No interop scenario changes |
| `docs/architecture/testing/interop.md` | Design decisions | anchored page | "Repair the scoped VPN helper startup race" | agrees | No interop helper changes |
| `docs/architecture/route-selection.md` | Design decisions | anchored page | "without the operator writing a `connected { }` block" | agrees | Daemon behavior is untouched |
| `docs/contributing/running-commands.md` | Design decisions | page of the hook files | "keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | No Go command is started. The export the gaps gate reads is removed on every exit |
| `docs/contributing/running-commands.md` | Design decisions | page of the hook files | "The age floor below which the store trim" | agrees | No cache is trimmed |
| `docs/architecture/appliance/self-update.md` | Design decisions | page anchored to a hook file | "The automatic update is for Linux only." | agrees | The appliance and its update are untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "programs only the Linux kernel, or that reads only what the Linux kernel sees" | agrees | Daemon behavior is untouched: only commit tooling changes |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "by one verdict that is the same at each" | agrees | Configuration refusal is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "The VPP firewall verifier, not a YANG annotation" | agrees | No firewall or YANG change |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "belongs exclusively in the export filter chain" | agrees | No BGP policy change |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "through one underlying `policychain.Sets` next-hop intent" | agrees | No BGP policy change |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No BGP policy change |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "use standard last-write-wins folding" | agrees | No BGP policy change |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No BGP policy change |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No BGP policy change |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "published through one queryable implied-filter seam" | agrees | No filter display change |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "The configuration of one service never makes `ze start` exit" | agrees | Daemon start is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "is superseded for the start" | agrees | Daemon start is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "hold for the additional services only" | agrees | Daemon start is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "Each plugin registers its own implied entry" | agrees | No plugin registration changes |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "ze keeps only the management plane running" | agrees | Daemon start is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "Keep existing plugin failure handling." | agrees | The declaration a new plugin owes is a repository file for the website, not a runtime declaration |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "reaches the peers without the reactor lock `r.mu`" | agrees | The reactor is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "choose their peers under the lock, release it, and then write" | agrees | The reactor is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "An incomplete BGP peer definition" | agrees | Peer handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Peer handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "are leaf-lists, so the config editor adds" | agrees | No YANG change |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "Table-0 MPLS ingress pushes flow through" | agrees | Forwarding is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "built-in `admin` and `read-only` authorization profiles" | agrees | Authorization is untouched |
| `docs/architecture/core-design.md` | Design decisions | page of the tooling files | "may name an address group" | agrees | Prefix lists are untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le commit create`, with named files, `hunks` selections and removals.

### Transformation Path
1. The commit code resolves the parent and the carried selection, as today.
2. The RFC gaps gate runs when the commit closes a spec whose `RFC gaps` row names an item, or carries a spec whose row lost one.
3. The Subsystem gate parses each carried spec and compares its id with the declarations the commit leaves.
4. The change-set seam runs the RFC check and the feature check.
5. Each answers a refusal text, nothing, or an error that says it could not judge.

"What the commit leaves" always means: absent where the commit removes a path,
the carried selection where it carries one, and the parent everywhere else. The
working tree is never read for a path the commit does not carry, because other
sessions' edits sit there.

### The accounted-for answer

One function in the RFC tooling answers for one RFC over what the commit leaves.
The citation check and the feature check both ask it. The feature check accepts
only a state that has a summary, because `./le feature check` already refuses an
`RFCs` entry with none.

| State of the RFC | Accounted for? |
|------------------|----------------|
| Enrolled, Implementation `ze` or `mixed`, public row present, valid extraction sign-off | yes, and counted |
| Summary with Implementation `third-party` or `foundation`, whatever its Enrolment | yes, not counted |
| Summary with Enrolment `out-of-scope`, `non-normative` or `source-restricted` | yes, not counted |
| A scope record that names a profile, and no summary yet | no: the summary is still to be written in that profile |
| A summary that does not parse | no |
| Held only under `standards/rfc/declined/` or `standards/reference/` | no: neither is a decision by Thomas on code that follows the RFC, so it needs the scope record |
| A scope record that names no profile (Choice C-1), and no summary | yes, not counted, by Thomas's decision |
| Summary in `backlog` or `blocked`, or enrolled `ze`/`mixed` with no valid sign-off or no public row | no |
| None of the above | no |

### The scope record (Choice C-1)

A commit that starts citing an RFC whose summary the parent does not hold waits
for Thomas's decision on scope. Carrying a new summary does not replace that
decision: an author could otherwise write one marked out of scope and pass alone.
The refusal tells the author to ask him, and prints the one line he runs from his
own terminal, with the stem filled in:

`./le rfc scope stem <stem> profile <name or none> use "<what Ze's code does
under the RFC>" words "<his decision>"`

- **He names a profile.** The RFC is in scope. The author writes its summary
  through `/ze-rfc` in that profile and finishes it: enrolled, walked, with a
  public row. The commit lands once it carries the record and the summary.
- **He writes `none`.** The RFC stays out of scope. The commit lands with the
  record. For a protocol other code implements for Ze, the author may also carry
  the out-of-scope summary the standing rule allows.

The action writes one file per RFC, `standards/rfc/scope/<stem>.md`, with five
fields: the RFC, the profile or `none`, what Ze's code does under the RFC,
Thomas's words and the date. It is no summary: it holds no requirement row,
enrols nothing and enters no figure. It never says that Ze owes the RFC nothing.
A record that contradicts the tree is refused: `none` beside an enrolled summary,
or a profile the summary does not name. When he changes his mind he runs the
line again, and the new record replaces the old one.

The action refuses any caller that is not an interactive terminal, through the
gate every owner action uses. It also writes a receipt,
`tmp/spec-design/scope/<stem>.md`, holding the digest of the record. The write
hook and the Bash hook already refuse every agent write into that directory.
Their shared refusal names only `./le spec design` today, so it gains the scope
line: an agent refused there learns which of the two commands Thomas runs. A
commit that adds or changes a scope record is refused unless its receipt matches,
so a record written by hand does not stand in for his decision. A commit that
removes one is refused while shipped Go still cites the RFC and nothing else
accounts for it.

A commit that adds the summary of a numbered RFC under `standards/rfc/short/`
which the parent does not hold needs the record too, whether or not it carries a citation. Otherwise an
author could land an out-of-scope summary alone and cite the RFC in the next
commit, and Thomas would never have decided. A summary that moves keeps its RFC,
so it is not new.

The same holds for an edit. A commit that moves the summary of a numbered RFC
into a state that is accounted for but not counted (`out-of-scope`,
`non-normative`, `source-restricted`, `third-party` or `foundation`), from any
other state, needs a record that says `none`. Five RFCs that no shipped Go cites
have a `blocked` summary today, and an author could otherwise mark one out of
scope and then cite it. A summary the parent already holds, in the state it
keeps, needs no record: it is existing debt or a settled scope, and neither is
judged. Thomas ruled on RFCs, so
an Internet-Draft and a contract of another publisher, such as ONIE's or sFlow's,
need none.

### The five checks

| # | Trigger | Judged | Refused when |
|---|---------|--------|--------------|
| 1 | A carried shipped Go file, not a test, gains a comment of the shape `// RFC <number> Section` or `// RFC <number> Appendix` | Each RFC so cited that no shipped non-test Go of the parent cites in that shape | The RFC is not accounted for |
| 2a | A plugin or component directory gains its first registration, a package `init` function or a YANG module, and the parent held neither under it | The declarations the commit leaves | No `Components` entry names the directory or a path below it |
| 2b | A carried spec declares `Subsystems changed`, its id is not `evidence`, and its parent text, at its old path when it moved, did not hold the same contradiction | The owners of its directories: the declaration with the longest `Components` path at or above the directory, else those below it. Equal paths give several owners. An entry that names one of the three parent directories of check 2a does not own a plugin or component below it | Every directory has an owner, all owners share one component, and it is not the spec's |
| 3 | The commit closes a spec whose `RFC gaps` row names an item, or carries a spec whose row lost an item the parent's row held | Each such item: a requirement, or each MUST row of a named RFC; over the tree the commit leaves | The item still owes work, and no other spec open in that tree names it in its own `RFC gaps` row |
| 4 | A summary or an extraction sign-off is carried, or a summary is removed | The problem kinds the commit leaves, less those the parent had: unparsable, new for a numbered RFC with no scope record or in another profile than the record names, moved into an uncounted state with no `none` record, new and gated but not enrolled, enrolled at the parent and no longer, no valid sign-off, no public row, a requirement row removed with no retirement paragraph (in a summary of any publisher), a gated row that is no longer gated with no correction that authorizes it, removed while shipped Go still cites it | A new kind appears |
| 5 | A carried declaration gains an `RFCs` entry, or does not parse and is new or parsed at the parent | Each added entry | The RFC has no summary, or its summary is not accounted for |

**2a, which directories.** The direct children of `internal/plugins`, of
`internal/component` and of `internal/component/bgp/plugins`. A directory deeper
than that, such as a new backend of an existing plugin, belongs to its parent
and is not judged.

**2a, coverage.** An ancestor entry does not satisfy it. `features/plugins.md`
lists the whole BGP plugin directory, so accepting it would make the check pass
for every new BGP plugin. A YANG module counts as a registration, because the
`init` that registers it is generated and git does not track it: 14 directories
hold only a module. A directory with neither registers nothing and ships no
feature, so it owes no declaration. That is the carve-out, and it needs no list.

**2b, the fix it names.** The owner's id, as a rule. A spec under `plan/release/`
whose owner comes after the first release cannot carry that id, so there the fix
is to move the spec under `plan/post-release/`. A declaration that does not parse
owns nothing here; check 5 judges it.

**5, new and renamed declarations.** A new declaration that does not parse is
refused, because its entries cannot be judged. An entry held by a declaration the
same commit removes counts as already held, so a rename adds nothing.

**3, what "still owes work" means.** The answer of `rowOwes`, the rule behind
`./le rfc next` and the published figures. A proven row, a row excluded with
checked evidence and a row settled by its successor RFC owe nothing. A row that
a layer under Ze performs owes a test until a recorded proof of that layer
exists. An optional row marked `{intent: not-ever}` owes nothing. This gate adds
one rule of its own: `rowOwes` answers nothing for a `{rollup}` row, because the
rows it sums carry the obligation, so a named `{rollup}` row owes work while one
of those rows does. A rollup that sums a row no summary lists, an RFC that is not
enrolled, or itself owes work too, because nothing then settles it. A named RFC
with no extraction sign-off owes its walk, as `./le rfc next` already says.

**3, which specs are open.** Every spec file the commit leaves in a current
bucket under `plan/`. A spec marked `done` whose file is still there is judged at
its own closure.

**3, items without a figure.** A contract of another publisher, such as ONIE,
has no published figure: its row owes work while its summary marks it `{gap}` or
`{partial}`.

**3, items no summary lists.** At closure such an item owes work, unless a
retirement paragraph under `standards/rfc/corrections/` retires it. An author
who misspelled an id corrects the row in an edit before the closure: an edit may
drop an item that neither the parent's tree nor the carried one lists. An edit
that deletes the requirement from its summary is refused by check 4.

**3, the row that lost an item.** A closure is two commits of one script.
Without this, the first commit could empty the row and the second would close a
spec that names nothing. The comparison follows the spec: a moved or renamed
spec is compared with its parent text at the old path, and a split spec with all
the pieces that name it in `Split from`. An item is kept when the spec still
names it, or names the whole RFC it belongs to. An RFC replaced by some of its
requirements loses only the MUST rows the spec no longer names.

**3, the transfer.** The new owner names the item, or the whole RFC the item
belongs to, in its own `RFC gaps` row. The
request asked for a `Work Not Done` row. That table is prose with columns that
differ from spec to spec, and no code reads it, while the `RFC gaps` row already
has one parser and already places the owner in the release roadmap. The refusal
still tells the author to fill `Work Not Done`, which closure owes anyway.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Commit code to a check | The change-set seam; the check returns text or an error | Yes: `judgeChange` in `internal/le/rfc/change.go` and in `internal/le/feature/change.go`, reached by the `TestCreate...` tests |
| Feature tooling to RFC tooling | The feature package already imports the RFC package | Yes: `judgeDeclarations` calls `rfc.AccountFor` and `rfc.CommitLeaves` |
| Commit code to RFC figures | The commit package already imports the RFC package; the tree is exported for reading and removed afterwards | Yes: `internal/le/commit/rfcgaps.go`; `judgeGapCommit` in its test fails on an export left behind |

### Changed-Wire Census

**Search evidence:** scope: every tracked file outside `plan/`, in any language, searched for `RFC gaps`, `RFCGaps`, `rfc-gaps`, `standards/rfc/declined`, `rfc/scope` and `tmp/spec-design`. Positive control: `declined` is found in `internal/le/rfc/check_declined.go` and its README. `standards/rfc/scope` is found nowhere, so the format is new. `tmp/spec-design` is read and written by `internal/le/spec/design` and guarded by `internal/le/hookruntime/ownerrecord.go`; each of its readers opens its own subdirectory, so a new one changes none of them. `Work Not Done` was searched too: rules and skills name it, no Go code reads it, and none will. No other file format changes.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `standards/rfc/scope/<stem>.md` | writer | the action `./le rfc scope` in `internal/le/rfc`, from Thomas's terminal | new format, no writer in the tree | new |
| `standards/rfc/scope/<stem>.md` | reader | the accounted-for answer and `./le rfc check`, both in `internal/le/rfc` | new format, no reader in the tree | new |
| `tmp/spec-design/scope/<stem>.md`, the receipt | writer | the same action | new format | new, never tracked |
| `tmp/spec-design/scope/<stem>.md`, the receipt | reader | the RFC check at commit time, in `internal/le/rfc` | new format | new, never tracked |
| `RFC gaps` header cell | writer | spec authors, by hand, from `plan/templates/TEMPLATE.md` and `plan/templates/TEMPLATE-FIX.md` | the header table of each template | preserved: same syntax |
| `RFC gaps` header cell | reader | the status report in `internal/le/spec/status/report.go`, field `rfc-gaps` | publishes the items `Parse` split | preserved |
| `RFC gaps` header cell | reader | `validateSpecRFCGaps` in `internal/le/hookruntime/lifecycle.go` | calls `RFCGaps`, the one parser of the cell | preserved |
| `RFC gaps` header cell | reader | `Collect` in `internal/le/spec/roadmap/roadmap.go`, placed by `place` in `internal/le/spec/roadmap/profiles.go` | reads the field `Parse` fills through the same split | preserved: a transferred item now places its new owner |
| `RFC gaps` header cell | reader | the RFC map model in `internal/le/site/rfcmap_model.go` | passes each item to `ResolveRFCGaps` | preserved |
| `RFC gaps` header cell | reader | the new gate in `internal/le/commit` | new caller of `RFCGaps` and `ResolveRFCGaps` | new |

### Integration Points
- `internal/le/rfc/register.go` - its one registered check runs the record, summary and citation judges.
- `internal/le/feature/register.go` - registers the feature check.
- `Create` in `internal/le/commit/prepare.go` - calls the RFC gaps gate directly after `departureRefusal`.
- `shippedSourceRoots` in `internal/le/doc/consistency/decisionsbinding.go` - the one list of shipped source trees, exported so that the citation check reads it. It misses five trees that shipped Go imports: `internal/exabgp`, `internal/mrt`, `internal/graph`, `internal/thirdparty` and `api/proto` (generated, and it cites no RFC). They are added, which also corrects the design-page check that reads the list today. A test compares the list with the imports, so a new tree cannot be missed. Its named exceptions are `internal/chaos` (only its fault injector is linked, and that holds no protocol rule), and `internal/test` and `internal/le` (reached only from a testing package or behind a build tag no shipped build sets).
- `evaluateExtraction` in `internal/le/rfc/signoff.go`, and the source and sign-off readers it needs - each gains a form that reads through one path-reading function, so one judgment serves a checkout and the tree a commit leaves. An unreadable source text, which reads as absent today, becomes an error in `./le rfc check`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every judge reads the commit through `changecheck.Change`, never the working tree (`CommitLeaves`) |
| No unintended coupling (components stay isolated) | Yes | `internal/le/feature` asks `rfc.AccountFor`, and `internal/le/commit` asks `feature.OwnersOf` and `rfc.JudgeGaps`; no cycle, and nothing shipped changes |
| No duplicated functionality (extends existing, does not recreate) | Yes | `newSummaryOwes`, `lostRequirementIDs`, `leftGatedLevels` and `rowOwes` serve the whole-tree check and the commit |
| Zero-copy preserved where applicable (refs, not copies) | N/A | No wire code |
| Registration over hardcoding, outbound | Yes | Checks 1, 2a, 4 and 5 run behind the two names registered with `changecheck.Register` |
| Registration over hardcoding, inbound | Yes | A new plugin, declaration or summary is found from the tree. `registrantParents` names the three parent directories, not their children |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Every shipped plugin and component directory that ships a feature has a package `init` function or a YANG module somewhere below it | Measured above: four directories have none, and all four are internal infrastructure | A new plugin escapes check 2a | `TestEveryShippedPluginDirectoryRegisters` | validated |
| A-2 | The figures can be derived from an exported tree with no generated file present | GitHub CI runs `./le rfc check` from a clean checkout | The closure gate cannot judge | `TestCreateRefusesAClosureLeavingANamedGapOpen`, which derives one row's state from an export | validated |
| A-3 | One closure with RFC gaps costs seconds, not minutes | `./le rfc tree profile dns` derives the whole corpus in 5.8 seconds | The gate slows closures | Timing on a real open spec: 13 seconds | validated |
| A-4 | The parsers can judge text rather than a path on disk | `ParseMeta` and `ParseSummaryText` take text; the sign-off parser reads a path | The sign-off parser is split into a read and a parse | `TestAccountForEachState`, over carried text | validated |
| A-5 | The comment shape names a claim about the RFC's text, not incidental prose | 7,191 comments of this shape in the shipped trees today; RFC 2119 wording and RFC 3339 timestamps are written without a section | A refusal on prose | The replay of AC-10 | validated: 15 refusals, each a comment on code that follows the RFC |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Work waits on Thomas while he is away | A commit held by check 1 | The author commits the rest of the work without the citing file, and the refusal prints the exact line he runs. 15 of 2,500 commits would have waited |
| R-7 | An author drops the citation, or spells it another way (`// See RFC 7600 Section 5`), to get past the check | Protocol code whose rule has no RFC comment of the required shape | The rule that every enforced MUST carries its RFC comment stands, review reads for it, and the refusal says that removing the comment is not a fix |
| R-2 | A moved comment or file reads as a new citation | A refusal on a rename | The RFC is judged new only when no shipped Go of the parent cites it |
| R-3 | A row the author cannot close blocks a correct closure | A refusal at closure | Adding the item to the `RFC gaps` row of the open spec that takes it over, in the same script, passes it |
| R-4 | Another session's uncommitted edit changes the verdict | A verdict that differs between two sessions | Every read is of the tree the commit leaves |
| R-5 | A repair of an already broken summary is refused | An author cannot save a partial repair | Only problem kinds the parent did not have are refused |
| R-6 | A check that cannot read its inputs passes in silence | A test that removes an input stays green | The check answers an error, exit 3, naming what it could not read |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A correct commit is refused, for every session. No shipped behavior changes |
| How is it reverted? | One commit revert; a scope record that stays behind is read by nothing |
| Who else touches this path? | Every session through `./le commit create`; `spec-scoped-gates` and `spec-gates-share-one-semantic-population` plan work in the same packages |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le commit create` over Go that newly cites an RFC | → | the citation judge behind the RFC check | `TestCreateRefusesANewCitationOfAnUnaccountedRFC` |
| `./le commit create` over an edited summary | → | the summary judge behind the RFC check | `TestCreateRefusesASummaryLeavingThePublishedCount` |
| `./le commit create` over a new plugin directory | → | the feature check | `TestCreateRefusesANewPluginNoFeatureCovers` |
| `./le commit create` over an edited declaration | → | the feature check | `TestCreateRefusesAFeatureListingAnUnaccountedRFC` |
| `./le commit create` over a carried spec | → | the Subsystem gate | `TestCreateRefusesASpecTaggedAgainstItsOwner` |
| `./le commit create` closing a spec | → | the RFC gaps gate | `TestCreateRefusesAClosureLeavingANamedGapOpen` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A carried shipped Go file adds the first section citation in the tree of an RFC that is not accounted for | The commit is refused. The message names the file, the line, the RFC, its state, and the fix: finish the summary when the parent holds one; when it holds none, ask Thomas whether the RFC is in scope, carry the scope record he makes with the printed line, and finish a summary in the profile he names if he names one | An accounted RFC, because its count or its disposition is already public. An RFC the parent's shipped Go cites, because that is existing debt. A mention with no section, a test file and a file outside the shipped trees, because they claim no conformance |
| AC-2 | Thomas runs `./le rfc scope` from his terminal, and the commit carries the citation and the record it wrote, with the finished summary when he named a profile | The record holds the RFC, the profile or `none`, what Ze's code does under the RFC, his words and the date, and the commit is accepted | A record whose receipt matches it, because only his terminal writes one. Refused by name: a record written or changed by hand, an incomplete one, one that contradicts the tree, a new summary with no record or in another profile than he named, and the removal of a record that still accounts for a cited RFC. The action run without an interactive terminal writes nothing and prints the line for him |
| AC-3 | A direct child of `internal/plugins`, `internal/component` or `internal/component/bgp/plugins` gains its first package `init` or YANG module and no declaration names it or a path below it | The commit is refused. The message names the directory and says to add it to the `Components` of the feature it belongs to and renew that `Doc review`, or to write a new declaration | A directory that registers nothing, because it ships no feature. A declaration with Scope `future`, because it states that the feature is not there yet. Directories the parent already registered, because they are existing debt. A deeper directory, because it belongs to the plugin above it |
| AC-4 | A carried spec's directories all belong to one component and its `Subsystem` names another | The commit is refused. The message names the id written, the owning component, and the declaration that says so | `evidence`, because tooling work spans components. Directories with several owners or none, because no single answer exists. A contradiction the parent text already held |
| AC-5 | A commit closes a spec whose `RFC gaps` row names an item that still owes work in the tree the commit leaves, or drops such an item from a carried spec's row | The commit is refused. The message names the item, what it still owes (Ze code, or a test of the layer under Ze), and both fixes: finish it, or add it to the `RFC gaps` row of the open spec that takes it over | A row that is proven, excluded with checked evidence or settled by its successor, because the published figures owe nothing for it. An item another open spec names, because its owner is on the roadmap. A spec that is moved, renamed or split and whose items are all still named, because nothing was lost. A misspelled item corrected in an edit, because no summary lists it. At closure an item no summary lists passes only when it was retired |
| AC-6 | A carried summary, sign-off or summary removal creates a problem kind of check 4 that the parent did not have | The commit is refused. The message names the summary, the problem and the row or command that repairs it | A summary with the same problem at the parent, so that a partial repair can land. A summary that was not enrolled at the parent and keeps a disposition that owes no gate; one that was enrolled stays enrolled. A removal once no shipped Go cites the RFC, because the RFC is then retired |
| AC-7 | A carried declaration adds an `RFCs` entry that has no summary or whose summary is not accounted for, or stops parsing | The commit is refused. The message names the declaration, the entry and its state, and the fix: finish the summary, or drop the entry when the RFC has none, because `./le feature check` accepts no RFC without a summary | Entries the parent's declaration already held. A stale `Doc review` or a missing test run, which `./le feature check` reports and no commit is held for |
| AC-8 | A `hunks` commit whose working-tree file holds drift outside the carried hunks | The commit is accepted, and it is refused when the carried hunks hold the drift | Everything outside the selection, because the commit does not publish it |
| AC-9 | An input a check needs cannot be read | The create answers exit 3 and names the input | None: a check that did not run has accepted nothing |
| AC-10 | The finished checks are replayed over the 2,500 commits measured above | The citation check refuses exactly the 15 commits listed, each judged with the summaries of today as the measurement was. Each refusal by another check is read and confirmed as real drift | A confirmed refusal, because it is the drift this spec exists to stop |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestAccountForEachState` | Each row of the accounted-for table, from what the commit leaves; a declined or a reference document accounts for nothing | |
| `TestSummaryMovedOutOfScopeNeedsTheRecord` | A blocked summary marked out of scope, or given to other code, is refused without a `none` record | |
| `TestShippedTreesHoldWhatShippedCodeImports` | Every package of this repository that shipped Go imports lies in the list, or in a named exception | |
| `TestDecisionPageCheckCoversTheAddedTrees` | The existing check that binds a new decision page to changed shipped code judges a file under `internal/exabgp` | |
| `TestUnreadableSourceTextIsAnError` | `./le rfc check` cannot run on a source text it cannot read, and never calls it absent | |
| `TestCitationShapeIgnoresIncidentalProse` | RFC 2119 and RFC 3339 mentions are not citations | |
| `TestCitationJudgesOnlyAnRFCTheParentDoesNotCite` | Moved comments and existing debt pass | |
| `TestCreateAcceptsACitationWithItsScopeRecord` | Through `./le commit create`: `none` alone passes, and a profile passes with its finished summary | |
| `TestScopeNeedsAnInteractiveTerminal` | Without one, nothing is written and the line for Thomas is printed | |
| `TestScopeWritesTheRecordAndItsReceipt` | The five fields, and the digest that binds them | |
| `TestScopeRecordWithoutItsReceiptIsRefused` | A record written or changed by hand does not pass | |
| `TestScopeRecordNeedsItsFiveFields` | An incomplete record is refused by field name | |
| `TestScopeRecordThatContradictsTheTreeIsRefused` | `none` beside an enrolled summary, and a profile the summary does not name | |
| `TestNewSummaryDoesNotReplaceTheScopeDecision` | A new out-of-scope summary with no record is refused, with a citation or alone, and so is a new summary in another profile | |
| `TestOwnerRecordRefusalNamesTheScopeCommand` | An agent refused a write under `tmp/spec-design/` reads both owner commands | |
| `TestScopeRecordOfACitedRFCIsNotRemoved` | His decision is not deleted while it is what accounts for the RFC | |
| `TestSummaryRefusesOnlyNewProblemKinds` | A repair of a broken summary passes; each new kind is refused | |
| `TestSummaryRemovedWhileCitedIsRefused` | Removal does not empty the count | |
| `TestNewRegisteringDirectoryOwesAFeature` | Coverage at or below; an ancestor entry does not satisfy it | |
| `TestDirectoryWithoutInitOwesNoFeature` | The carve-out | |
| `TestEveryShippedPluginDirectoryRegisters` | Assumption A-1 over the real tree | |
| `TestAddedFeatureRFCEntryMustBeAccounted` | Only added entries are judged | |
| `TestSubsystemOwnerIsTheNearestDeclaration` | Nearest owner, several owners, no owner, `evidence` | |
| `TestClosureAcceptsATransferredGap` | The new owner is open in the tree the commit leaves and names the item in its own row | |
| `TestDroppingAnOpenGapFromTheRowIsRefused` | Emptying the row in the first commit of a closure does not pass the second | |
| `TestClosureOwesATestOfTheLayerUnderZe` | An unproven `{lower-layer}` row is refused, a proven one passes | |
| `TestClosureJudgesAnotherPublishersRow` | A contract row marked `{gap}` is refused, an unmarked one passes | |
| `TestClosureJudgesAnItemNoSummaryLists` | A retired item passes; a misspelled or deleted one is refused at closure, and a misspelled one may be corrected in an edit | |
| `TestSummaryLosingARequirementIsRefused` | A deleted row needs its retirement paragraph | |
| `TestClosureJudgesARollupByTheRowsItSums` | The rule this gate adds to `rowOwes` | |
| `TestGapRowFollowsAMovedOrSplitSpec` | A move with an edit and a split each keep every item | |
| `TestNarrowingAnRFCToItsRowsKeepsTheNamedOnes` | Only the rows no longer named are judged, and an owner that names the RFC covers its rows | |
| `TestNestedPluginDirectoryIsNotJudged` | A new backend below an existing plugin passes | |
| `TestClosureJudgesANamedRFCByItsMandatoryRows` | A cell that names a whole RFC | |
| `TestClosureReadsTheTreeTheCommitLeaves` | An uncommitted edit elsewhere changes nothing | |
| `TestNewChecksJudgeTheCarriedHunks` | AC-8 for each check | |
| `TestNewChecksAnswerAnErrorWhenAnInputCannotBeRead` | AC-9 for each check | |

Each refusal test compares the whole message.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N/A | the checks take no numeric input | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| The six `TestCreate...` tests of the Wiring Test table | the commit package's tests, over a temporary repository | An author prepares a commit and reads the refusal | |

No `.ci` test is planned: `./le commit create` writes to the repository it runs in, so its existing coverage is Go tests over a temporary repository, and these follow it.

## Subsystems changed

- `internal/le/commit` - the RFC gaps closure gate, and the owner comparison in the Subsystem gate
- `internal/le/rfc` - the accounted-for answer, the citation and summary judges, the scope record and the action that writes it, and what a named row still owes
- `internal/le/feature` - the registered check over new directories and changed declarations, and the nearest-owner answer
- `internal/le/doc/consistency` - its list of shipped source trees gains the five it misses, and is exported for the citation check
- `internal/le/hookruntime` - the refusal text of the owner-record guard names the scope command
- `standards/rfc` - the directory of scope records and its README

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | no config and no RPC |
| YANG validation constraints | N-A | no YANG |
| YANG custom validators | N-A | no YANG |
| CLI commands/flags | Yes | `./le rfc scope`, declared in the action table of `internal/le/rfc/actions.go`, so help and completion show it |
| CLI grammar (keyword before value) | Yes | `stem`, `profile`, `use` and `words` each precede their value; `./le cli grammar` judges it |
| Editor autocomplete | N-A | no YANG |
| Functional test for new RPC/API | N-A | no RPC; the create tests above cover the entry point |
| Pipe completeness | Yes | `./le rfc scope` answers through the shared renderer of the action table |
| Env var registration | N-A | none added |
| Doctor check for runtime dependencies | N-A | development tooling, no shipped runtime dependency |
| Doctor code per problem class | N-A | no daemon problem class |
| Prometheus counters/metrics | N-A | no daemon state |
| BGP family surface (new SAFI / capability / attribute) | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | tooling, no feature declaration |
| 2 | Config syntax changed? | No | none |
| 3 | CLI command added/changed? | No | no `ze` command |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | No | none |
| 6 | Has a user guide page? | Yes | `docs/contributing/committing.md`: the check table and the closure gate |
| 7 | Wire format changed? | No | none |
| 8 | Plugin SDK/protocol changed? | No | none |
| 9 | RFC behavior implemented, changed, or newly proven? | No | no summary changes; `docs/contributing/rfc-conformance-gates.md` gains the accounted-for table and the scope record, and `docs/contributing/spec-workflow.md` gains the receipt in its table of records |
| 10 | Test infrastructure changed? | No | none |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | No | the seam is unchanged |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | No | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | none |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/contributing/feature-maturity.md`, and `docs/contributing/spec-workflow.md` for the `Subsystem` and `RFC gaps` rows; the rest from `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `standards/rfc/README.md` names the new directory; `ai/patterns/plugin.md` and `ai/patterns/registration.md` say that a new directory owes a declaration |

## Design presentation

### What changes

`./le commit create` gains five refusals. Each one fires only when the commit in
hand would put new work outside the website's two counts, and each says exactly
what to write. Nothing that is already in the tree is refused, and nothing under
`website/` changes.

### Before and after

1. **A new RFC citation.** An author adds `// RFC 7600 Section 5` to shipped Go,
   and no file mentions RFC 7600. Today the commit lands. Afterwards it is
   refused. The message names the file and the line, says that the published
   share leaves RFC 7600 out and nothing says so, and tells the author to ask
   Thomas whether the RFC is in scope. Thomas answers with the printed line,
   `./le rfc scope stem rfc7600 profile none use "<what Ze does>" words "<his
   decision>"`, or with a profile's name in place of `none`. The commit carries
   the record it writes. With `none` it lands. With a profile it also needs the
   finished summary of RFC 7600 in that profile.
2. **A new plugin.** An author adds `internal/plugins/example` with its
   registration. Today it lands, and no tile lists it. Afterwards the commit is
   refused until a declaration under `features/` names that directory.
3. **A spec in the wrong tile.** A spec that changes only the interface code is
   tagged `daemon`. Today it counts in the daemon tile. Afterwards the commit is
   refused, and the message says that `features/interfaces.md` puts the
   directory in `forwarding`.
4. **A closure that leaves a gap.** A spec names `RFC4271-5.1.6-1` as its RFC
   gap and closes while that row is still partial. Today it closes, and the
   countdown drops by one. Afterwards the closure is refused until the row is
   finished, or until another open spec names `RFC4271-5.1.6-1` in its own
   `RFC gaps` row. Removing the row from the spec first is refused the same way.
5. **A summary that leaves the count.** An author changes a summary's `Support`
   row to `-`. Today the commit lands, the RFC leaves the published percentage,
   and only the whole-tree check notices later. Afterwards the commit is refused.
6. **A feature that lists an unknown RFC.** An author adds `rfc7600` to a
   feature's `RFCs`. Today the commit lands, and `./le feature check` fails later
   because RFC 7600 has no summary. Afterwards the commit is refused, and the
   message says to drop the entry.

Three points differ from the request:

- The request asks that every RFC gap of a closed spec carries a verified proof
  record. This design asks what the published figures say the row still owes. The
  answer is the same for an ordinary requirement. It differs for a row that is
  excluded with checked evidence or settled by its successor RFC, which carries
  no record of its own and is correctly finished.
- The request transfers an unfinished gap through the `Work Not Done` table.
  This design transfers it through the `RFC gaps` row of the spec that takes it
  over, because that row is already read by the tooling and shows the new owner
  on the roadmap.
- A gap can also name a contract that is not an RFC, such as ONIE's. No figure
  is published for those, so the gate reads only whether the summary still marks
  the requirement as a gap or partial. It asks for no proof, which is weaker
  than the request. These contracts are in neither website count.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Run `./le rfc check` and `./le feature check` whole at commit time | They judge the whole tree, so every author would be refused for debt already there |
| Judge every added citation, not only an RFC new to the tree | It refuses twice as many commits, and the extra ones only extend existing debt |
| Let a declaration of a parent directory cover a new plugin | `features/plugins.md` names the whole BGP plugin directory, so no new BGP plugin would ever be refused |
| Require a proof record for every RFC gap at closure | A row can be finished with no record, for example when it is excluded with checked evidence. The published figures already decide this |
| Read the transfer from the `Work Not Done` table | Its columns differ from spec to spec and no code reads it, so the gate would judge prose |
| Let the author record an unlisted RFC and decide on scope later | Thomas chose that the commit waits for his decision (Choice C-1) |
| Keep a list of packages that need no declaration | The list would grow by hand. A directory that registers nothing answers the same question |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What must an author do when Ze's own code starts following an RFC that no profile lists? RFC 9352 (IS-IS for SRv6) is an example: Ze enforces rules from it, and it has no summary. The standing rule in `ai/META-DECISIONS-SITUATIONAL.md`, "Protocol and RFC scope", forbids writing one. That rule's exception, an out-of-scope summary, covers only a protocol other code implements for Ze | (a) recommended: write a short record that the count leaves the RFC out. The commit lands, and the decision on scope comes later; (b) stop until the RFC is brought into a profile. 15 of the last 2,500 commits would have waited; (c) nothing: check 1 then refuses only an RFC whose summary is unfinished, and none of those 15 commits would have been refused | Thomas, 2026-12-21: "Okay, you can implement, I will go with B but with an escape hatch where I can decide to not bring it in scope" (`plan/records/ruling-new-rfc-waits-for-scope.md`) |
| C-2 | Should the tiles' `capabilities` and `limitations` text be derived from the feature declarations? | (a) recommended: a separate spec, because that text is website wording under the rulings in `website/AI.md`, and the tiles already show the declared features beside it; (b) include it here; (c) leave it as it is | (a) was presented as the way the work goes unless he objects. His answer of 2026-12-21 says "you can implement" and does not mention it |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- register the feature check, join the new judges to the RFC check, call the closure gate and the owner comparison, each as a stub
   - Tests: the six tests of the Wiring Test table
   - Verify: each test reaches its stub and fails for the missing refusal
2. **Phase: The accounted-for answer and the scope record** -- one function over what the commit leaves; the action `./le rfc scope`, the record, its receipt, its README and its place in `./le rfc check`
   - Tests: `TestAccountForEachState` and the scope tests that need no commit
   - Verify: tests fail → implement → tests pass
3. **Phase: Citations and summaries** -- checks 1 and 4
   - Tests: the citation and summary tests
   - Verify: the first two wiring tests pass
4. **Phase: Features and the Subsystem owner** -- checks 2a, 2b and 5
   - Tests: the feature and owner tests
   - Verify: the three matching wiring tests pass
5. **Phase: RFC gaps at closure** -- check 3 over the exported tree
   - Tests: the closure tests
   - Verify: the last wiring test passes; time one real closure
6. **Phase: Replay and documentation** -- replay the finished checks over the measured commits (AC-10), read each refusal, and update the pages of the checklist

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | Each check compares with the parent, and a repair of existing debt can land in steps |
| One rule each | No check restates the implemented-RFC predicate, the rule of what a row owes, the `RFC gaps` parser or the closure rule |
| Data flow | No check reads the working tree for a path the commit does not carry |
| Operator errors and doctor codes | Every refusal is an `opererr` error whose last line is the fix, with the real path and id filled in |
| Rule: `ai/rules/user-facing-errors.md` | The fix can be followed by an agent that has not read this spec |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| The feature check is registered | the wiring test for a new plugin, through the composition root |
| The five refusals | the six wiring tests |
| The directory of scope records and its README | `ls standards/rfc/scope` |
| The owner action | `./le rfc help` lists `scope`; run without a terminal it refuses and prints the line |
| The replay result | the table of refused commits, pasted at closure |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | A stem read from a comment, a cell or a file name is digits after `rfc`, or a known summary stem, before it becomes a path |
| Resource use | The export directory is private to the run and removed on every exit |
| Fail closed | An unreadable input answers an error, never an acceptance |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| The replay refuses a commit that is no drift | The rule is wrong → DESIGN |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Profile membership is a row of the RFC's own summary. "No summary for an RFC no profile lists" therefore covers every RFC with no summary, which is why a new citation needs a home that is not a summary.
- The review found that `features/plugins.md`, a `daemon` declaration, names the whole BGP plugin directory. By the longest path alone it owned 15 BGP plugins, and a `bgp` spec that changes only graceful restart was told to write `daemon`. The rule of check 2a, that such an entry covers no plugin below it, therefore holds for ownership too.

### Replay over history, 2026-12-21 (AC-10)

The checks judged past commits with a throwaway harness that is not committed.
Each verdict was read. The last three rows were run again on the code after both
reviews, with the same refusals. The citation judge of the first row did not
change after its run.

| Check | Commits | Refused | Reading |
|-------|---------|---------|---------|
| 1, citations | the last 2,500 that touch shipped Go | 15 | Exactly the 15 listed under Current Behavior, compared by commit id |
| 4, summaries | the 50 that touch the summaries or sign-offs at their present path | 1 | `83c0d5fa79` moved the whole store from `rfc/` to `standards/rfc/`, so every summary looked new. A move of the store happens once |
| 2a, new directories | the last 2,500 that touch `features/`, plugins or components | 11 | Each registered a plugin or component that no declaration named: `602b4a0622`, `037280e58f`, `4096f645dc`, `30629bf25f`, `acdae9f4a3`, `04dc7a7e26`, `fefd30ab74`, `89069bb7a0`, `973f746c42`, `dc6fb631f3`, `12c0ef5d2e` |
| 5, declarations | the same 2,500 | 8 | Six wrote an unescaped pipe in a Description, which splits the row of the published table: `b148c5a6a4`, `3e157b4263`, `5c4486d355`, `0bb5f42ae6`, `787c0cf077`, `955508b41b`. Two added an RFC whose summary is a backlog: `0c737ab78b` (rfc6987) and `32c0edc2e2` (rfc1035) |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Join the two existing commands rather than add new ones | one command per check | A refusal names a command the author can run, and that command already judges the same subject over the whole tree |
| Compare problem kinds with the parent, not problem texts | compare texts | A text holds line numbers and counts, so any edit would make old debt look new |
| Ask the published figures whether a gap is closed | require a proof record | The website reads the same figures, so the closure and the count cannot disagree |

## Known Limitations
- A spec that changes only `internal/component/bgp/reactor` and is tagged `daemon` still passes. Declarations of three components name that directory, so no single owner exists.
- The 52 RFCs already cited with no summary, and the directories already registered with no declaration, are not refused and not repaired here. The request excludes existing debt.
- The tiles' `capabilities` and `limitations` text stays hand-written (Choice C-2, "Work Not Done").
- A new address family under `internal/component/bgp/plugins/nlri`, or a new command under `internal/component/bgp/plugins/cmd`, is not judged by check 2a, because `nlri` and `cmd` are the direct children.
- The replay of AC-10 covers the citation, summary, directory and declaration checks. It does not cover the scope records, which did not exist in history, the lost rows of another publisher's summary, check 2b, which was measured over the 24 comparable specs, or check 3, which was measured over the 34 closed specs that named gaps. Unit tests and tests through `Create` prove those.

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
- [ ] AC-1..AC-N all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path internal/le/commit/`, `./le test unit pkg path internal/le/rfc/`, `./le test unit pkg path internal/le/feature/`, `./le test unit pkg path internal/le/doc/consistency/`, `./le test unit pkg path internal/le/site/components/`. No agent runs any `./le verify` command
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
- [ ] Boundary tests for all numeric inputs: N-A, the checks take none
- [ ] Functional tests for end-to-end behavior: the create tests over a temporary repository
- [ ] Interop tests for protocol features: N-A, no protocol behavior changes

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script

## Implementation Summary

The code landed in `1943d59897`, `ca54fab155` and `f175ba1cee`, and the fixes of
review pass 3 in `81093137bb`.

### What Was Implemented
- `./le commit create` refuses the five drifts of the Task. Checks 1 and 4 join the registered `rfc check` (`judgeChange`, `internal/le/rfc/change.go`). Checks 2a and 5 are the registered `feature check` (`judgeChange`, `internal/le/feature/change.go`). Check 2b is in `specSubsystemRefusal`, and check 3 is `rfcGapsRefusal` (`internal/le/commit/rfcgaps.go`).
- `AccountFor` (`internal/le/rfc/account.go`) answers whether an RFC is accounted for, from what the commit leaves.
- `./le rfc scope` writes Thomas's scope decision and its receipt. `./le rfc check` judges the form of every record.

### Bugs Found/Fixed
- `./le rfc check` called a source text it could not read absent. It now answers that it could not run: `TestUnreadableSourceTextIsAnError`.
- The check that binds a new decision page to changed shipped code missed five shipped source trees: `TestShippedTreesHoldWhatShippedCodeImports`, `TestDecisionPageCheckCoversTheAddedTrees`.

### Documentation Updates
- `docs/contributing/committing.md`, `docs/contributing/feature-maturity.md`, `docs/contributing/rfc-conformance-gates.md`, `docs/contributing/spec-workflow.md`, `docs/architecture/README.md`, `ai/patterns/plugin.md`, `ai/patterns/registration.md`, `ai/skills/ze-rfc.md`, `standards/rfc/README.md`, `standards/rfc/scope/README.md`.
- The recorded `./le doc check links` run ends with "every path reference resolves".

### Deviations from Plan
- Check 2a also accepts a renamed directory that was already undeclared (review finding code-2). AC-3 does not list that survivor.
- Check 4 also judges the lost rows of a summary under `standards/<publisher>/short/` (`judgePublisherSummaries`, review finding code-6).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | The owner of a directory was its longest declared path | `features/plugins.md` names a whole plugin directory and covers no plugin below it | Review pass 1, code-1 | `holdsDirectory` applies the rule of check 2a |
| approach | The fix for code-4 let a gap of any uncounted summary close | Only a numbered RFC needs Thomas's record to become uncounted | Review pass 2, r2-1 | The exemption is asked only of a numbered RFC |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1, a new citation | Done | `internal/le/rfc/citation_commit.go` `judgeCitations` | |
| 2, a new directory, and a spec's Subsystem | Done | `internal/le/feature/change.go` `judgeDirectories`; `internal/le/commit/specsubsystem.go` `specOwnerRefusals` | |
| 3, a closure with an open gap | Done | `internal/le/commit/rfcgaps.go` `rfcGapsRefusal` | |
| 4, a summary leaving the count | Done | `internal/le/rfc/summary_commit.go` `judgeSummaries`; `internal/le/rfc/publisher_commit.go` `judgePublisherSummaries` | |
| 5, a declaration's new RFC | Done | `internal/le/feature/change.go` `judgeDeclarations` | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestCreateRefusesANewCitationOfAnUnaccountedRFC` | |
| AC-2 | Done | `TestCreateAcceptsACitationWithItsScopeRecord`, `TestScopeWritesTheRecordAndItsReceipt` | |
| AC-3 | Done | `TestCreateRefusesANewPluginNoFeatureCovers` | |
| AC-4 | Done | `TestCreateRefusesASpecTaggedAgainstItsOwner` | |
| AC-5 | Done | `TestCreateRefusesAClosureLeavingANamedGapOpen` | |
| AC-6 | Done | `TestCreateRefusesASummaryLeavingThePublishedCount`, `TestNewSummaryIsJudgedAsTheWholeTreeJudgesIt`, `TestAnotherPublishersSummaryLosingARowIsRefused` | |
| AC-7 | Done | `TestCreateRefusesAFeatureListingAnUnaccountedRFC` | |
| AC-8 | Done | `TestCitationJudgeReadsTheCarriedHunks`, `TestFeatureAndOwnerChecksJudgeTheCarriedHunks`, `TestGapRowJudgesTheCarriedHunks` | |
| AC-9 | Done | `TestRFCCheckAnswersExitThreeOnAnUnreadableParent`, `TestFeatureAndOwnerChecksAnswerExitThreeOnAnUnreadableParent`, `TestAnUnreadableCorpusIsNoAcceptance` | |
| AC-10 | Done | "Replay over history" above | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| All 37 unit tests of the plan | Done | `internal/le/{rfc,feature,commit,hookruntime,doc/consistency}` | Each name was found as a function in those packages |
| The six `TestCreate...` tests of the Wiring Test table | Done | `rfcjudges_test.go`, `rfcgaps_test.go`, `feature_gate_test.go` in `internal/le/commit` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The six declared directories | Done | `internal/le/spec/path/closure.go` changed beside them: it holds the closure rule that the gap gate shares |

### Audit Summary
- **Total items:** 5 requirements, 10 acceptance criteria, 37 unit tests
- **Done:** all
- **Partial:** none
- **Skipped:** none
- **Changed:** two, recorded in Deviations

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| `./le commit create` refuses the drift when it is introduced | Tests through `Create`, and a replay over history | The six `TestCreate...` tests compare the whole refusal. The replay refuses the 15 commits measured before the work, 19 that broke the rules for directories and declarations, and the one move of the whole RFC store |
| Existing debt is never judged | Tests with the debt at the parent | `TestCitationJudgesOnlyAnRFCTheParentDoesNotCite`, `TestSummaryRefusesOnlyNewProblemKinds`, `TestSpecOwnerComparisonAdmitsWhatTheParentHeld` |
| Each refusal names the exact fix | Whole-message comparison, and review | The refusal tests compare whole messages, and review pass 4 read the repairs r3-2 had found wrong and found that they hold |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| The tiles' `capabilities` and `limitations` text derived from the declarations | Choice C-2: it changes website wording, which the rulings of `website/AI.md` govern. It was presented to Thomas as the way the work goes unless he objects, and his answer does not mention it | `plan/post-release/engineering/spec-commits-keep-website-counts-honest-tile-text.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | recorded with `./le spec review record`, verdict CLEAN, over the Go files of the four commits |
| `./le spec review check` | run after the record, and again by `./le commit create` on the closure |
| Rounds | 4 |
| Reviewer lenses used | logic, wiring, edge cases, security, spec conformance, tests, documentation |

### Findings fixed

Pass 1 found 1 BLOCKER, 11 ISSUEs and 9 NOTEs. Pass 2 found 2 ISSUEs and 3 NOTEs.

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | BLOCKER | A spec for most BGP plugins was told to write `daemon` | `internal/le/feature/owner.go` | `holdsDirectory` |
| code-2 | ISSUE | Renaming a directory already undeclared was refused as new | `internal/le/feature/change.go` | `retiredDirectories`, `movedFrom` |
| code-3 | ISSUE | An `RFCs` entry moved between two declarations was refused as added | `internal/le/feature/change.go` | `droppedRFCs` |
| code-4 | ISSUE | A spec could not close once its RFC was ruled out of scope | `internal/le/rfc/gapitems.go` | `gapCorpus.uncounted` |
| code-5 | ISSUE | MUST rows lowered to SHOULD left the count | `internal/le/rfc/summary_commit.go` | `loweredLevels` |
| code-6 | ISSUE | A gap in another publisher's contract could be dropped in two commits | `internal/le/rfc/publisher_commit.go` | `judgePublisherSummaries` |
| code-7 | ISSUE | The summary judge restated the whole-tree rules | `internal/le/rfc/check_ratchets.go` | One shared rule each, called by both |
| code-8 | ISSUE | A misspelled `RFCs` entry answered exit 3 | `internal/le/feature/change.go` | `misspelledRefusal` |
| code-9 | ISSUE | A profile of the wrong kind was not told apart | `internal/le/rfc/meta.go` | `checkAggregateKind` |
| spec-1 | ISSUE | No test drove `./le rfc scope` through its action | `internal/le/rfc/scope_test.go` | Tests through the action |
| spec-2 | ISSUE | Three pages were wrong or incomplete | the contributor pages | The pages of Documentation Updates |
| spec-3, r2-2 | ISSUE | AC-10 had no evidence about the finished checks | this spec | The replay table, run again on the finished code |
| r2-1 | ISSUE | A gap in a contract closed by marking its summary uncounted | `internal/le/rfc/gapitems.go`, `summary_commit.go` | The exemption is asked only of a numbered RFC |

### Run 4: clean

An independent reviewer read the fixes of passes 2 and 3 at their producers: 0 BLOCKER, 0 ISSUE, r3-1 and r3-2 resolved.

| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| r4-1, r4-2 | NOTE | `ai/skills/ze-rfc.md` and three texts about a dropped row did not name the new cases | the pages, and the header of `publisher_commit.go` | fixed |
| r4-3 | NOTE | The commit accepts an `out-of-scope` reason with no date, and an empty `backlog` summary moved out of scope with Thomas's record. `./le rfc check` refuses both | `internal/le/rfc/summary_commit.go` `unenrolledSummary` | recorded |

### Run 3

| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| r3-1 | ISSUE | Removing the whole summary of a draft or a contract kept in `standards/rfc/short/` is refused by no judge. `removedSummary` accepts every stem that is no numbered RFC, and `judgePublisherSummaries` skips a stem whose only home is the RFC store. A gap in it can then be dropped from a spec's row, because no summary lists it | `internal/le/rfc/summary_commit.go` `judgeSummaries`, `removedSummary` | fixed: `judgePublisherSummaries` judges that removal by its rows. A draft replaced by its published RFC therefore owes `Retired` paragraphs, as any dropped row does |
| r3-2 | ISSUE | For a new summary in an uncounted state with no gated row, the refusal offers `out-of-scope` without listing the obligations first. `checkOutOfScope` refuses that summary, so following the message turns `./le rfc check` red | `internal/le/rfc/summary_commit.go` `unenrolledSummary` | fixed: the message lists the obligations first, and a new empty `out-of-scope` summary is refused |
| r3-3 | NOTE | `uncountedState` reads the Meta table alone, and `AccountFor` also asks whether the profile exists. They can disagree only over existing debt | `internal/le/rfc/summary_commit.go`, `account.go` | recorded |
| r3-4 | NOTE | A summary broken at the parent can be repaired into `backlog` with no refusal. `./le rfc check` reports it | `internal/le/rfc/summary_commit.go` | recorded |
| r3-5 | NOTE | A run that is killed can leave `tmp/commit-gaps-*` behind | `internal/le/commit/rfcgaps.go` `exportTree` | recorded |

## Pre-Commit Verification

The test runs are those of 2026-12-21 over the code after the last fix.

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/commit/`: `feature_gate_test.go`, `rfcgaps.go`, `rfcgaps_test.go`, `rfcjudges_test.go` | Yes | `ls -l` lists each, 11,150 to 23,308 bytes |
| `internal/le/feature/`: `change.go`, `change_test.go`, `owner.go`, `owner_test.go` | Yes | `ls -l` lists each, 2,015 to 24,183 bytes |
| `internal/le/rfc/`: `account.go`, `account_test.go`, `change.go`, `check_scope.go`, `citation_commit.go`, `citation_commit_test.go`, `gapitems.go`, `gapitems_test.go`, `leaves.go`, `publisher_commit.go`, `publisher_commit_test.go`, `scope.go`, `scope_commit.go`, `scope_test.go`, `summary_commit.go`, `summary_commit_test.go` | Yes | `ls -l` lists each, 2,263 to 28,950 bytes |
| `internal/le/doc/consistency/shippedtrees_test.go`, `standards/rfc/scope/README.md` | Yes | `ls -l`: 5,497 and 1,515 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1, AC-2, AC-5, AC-8, AC-9 | The named tests pass | Both packages in full, split by test name: `internal/le/commit` 53.918s and 217.731s, `internal/le/rfc` 125.399s, 274.865s and 57.349s, every part exit 0 |
| AC-3, AC-4, AC-7 | The named tests pass | `ok github.com/ze-software/ze/internal/le/feature 11.721s`; the `commit` run above |
| AC-6 | The named tests pass | The same `rfc` and `commit` runs |
| AC-10 | The replay was read | the table "Replay over history" |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le commit create`, all six rows | none planned (Functional Tests) | Each test was read: it calls `Create` over a temporary repository and compares the refusal |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestEveryShippedPluginDirectoryRegisters` walks the real tree; it is in the green `feature` run |
| A-2 | confirmed | `TestCreateRefusesAClosureLeavingANamedGapOpen` derives a row's state from an exported tree that holds no generated file |
| A-3 | confirmed | `./le commit create dry-run` of an edit that drops RFC5882-4.4-1 from its real spec was refused in 13 seconds, export and figures included |
| A-4 | confirmed | `AccountFor` reads the summary, the sign-off and the source text through the commit's readers; `TestAccountForEachState` gives it carried text |
| A-5 | confirmed | The replay: 15 refusals, each a comment on code that follows the RFC |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `committing.md`, the check table and the gap gate | `judgeChange` in both packages, `rfcGapsRefusal` | Yes |
| `rfc-conformance-gates.md`, what a commit is refused for | `unenrolledSummary`, `lostRequirements`, `judgeScopeRecords` | Yes |
| `feature-maturity.md`, what a commit is refused for | `judgeDirectories`, `judgeDeclarations` | Yes |
| `spec-workflow.md`, the receipt | `writeScope` | Yes |
| No `ze` command, config, API, wire or plugin change | The three commits change Go only under `internal/le` | Yes |
