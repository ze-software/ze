# The spec workflow

How a spec is written, tracked, closed, and what each artifact around it holds.
`ai/rules/planning.md` states the obligations; this page carries the formats,
the vocabularies, and what each gate reads.

## Spec status vocabulary

<!-- source: internal/le/spec/status -- Answer -->
Every spec carries a metadata table under its `# Spec:` title. `./le spec status`
parses it, and `hookValidateSpec` in `internal/le/hookruntime/lifecycle.go`
validates it on every write.

| Field | Purpose | Values |
|-------|---------|--------|
| Status | Current state | `skeleton`, `design`, `ready`, `in-progress`, `verification`, `blocked`, `deferred`, `done` |
| Priority | Ordering within the release queue | `P0` security, data loss or fail-open; `P1` routing, configuration or lifecycle correctness; `P2` release proof/delivery or a release-independent proposal; `P3` post-release work |
| Subsystem | The component the spec belongs to | A component `id` of `website/data/release-components.json`. Every spec under `plan/release/` owes one row naming a release component, and every spec under `plan/post-release/` one row naming any component, release or after the release (`fleet`); `./le commit create` refuses either missing, empty, repeated or unknown, and a release spec naming a component after the release. The homepage countdown counts only the release specs: a post-release row is ready for the objective the next release sets. A proposal may carry it. An absent row reads as empty. A row that contradicts the feature declarations is refused too: when every directory of `## Subsystems changed` has an owner (`docs/contributing/feature-maturity.md`, "What a commit is refused for") and all the owners share one component, the row names that component, or `evidence`. A release spec whose owner comes after the first release moves under `plan/post-release/` instead. A contradiction the spec's parent text already held is not refused |
| Release reason | Why this work belongs in its release category | A concise rationale based on remaining work and evidence |
| RFC gaps | The RFC gaps the spec closes | A comma list of requirement ids (`RFC3948-5.1-1`) and RFC summary stems (`rfc7947`), or `-` for none. An absent row also declares none. `./le commit create` refuses to close the spec, or to drop an item from the row, while the item still owes work and no other open spec names it ([committing.md](committing.md), "What the command refuses") |
| Handoff | Who closes this spec | `verify` for the two-session handoff, `-` for closure in the same session |
| Design tier | The model tier for the agents that design the spec and review its design | `development tier` or `strongest tier`. A tier, never a vendor's model name. Optional: an absent row means the development tier, and no gate reads it. A row names the strongest tier only when Thomas chose it for that spec, because it costs far more and decides little better (`ai/META-DECISIONS.md`, "Delegate to subagents") |
| Implementation tier | The model tier for the agents that implement, test and review the implementation | `development tier` or `strongest tier`, as for Design tier |
| Depends | Blocking prerequisite | A spec filename, or `-` |
| Phase | Multi-phase progress | `N/M`, or `-` for single-phase |
| Updated | Date of the last status change, except the move to ready of an approved design, which leaves it as it was | `YYYY-MM-DD`, not the last file edit |

| Status | Meaning |
|--------|---------|
| `skeleton` | Task defined, design not started |
| `design` | Research and design in progress |
| `ready` | Design approved: `./le spec design check` passes and an independent `ze-design-judge` recorded `approve` for the design as the spec now states it. Thomas types no approval command ("Design approval" below) |
| `in-progress` | Actively being implemented |
| `verification` | Implementation complete and committed, awaiting an independent review and closure. Reached only under `Handoff: verify` |
| `blocked` | Waiting on the prerequisite named in Depends, or on the blocker its `## Blocker` section names. A closure that cannot finish hands the spec back in this status (`/ze-close`, "How a closure ends") |
| `deferred` | Explicitly postponed |
| `done` | Declared complete. Closure removes the spec, so a `done` spec is one whose removal has not landed |

<!-- source: internal/le/spec/status/specstatus.go -- Vocabulary, Declared -->
The Status values are declared once, in `Vocabulary`. The validation hook and
the release roadmap both read it.

<!-- source: internal/le/spec/status/specstatus.go -- rfcGaps -->
<!-- source: internal/le/commit/rfcgaps.go -- rfcGapsRefusal -->
The `RFC gaps` cell is split into its items as written. An empty or repeated
item is reported as a warning that names the spec and the edit that fixes it,
and is left out of the list. The parser reads one spec and never the RFC
corpus, so it does not judge whether an item names a requirement or a stem
that `standards/rfc/short/` holds. `./le spec status` and the roadmap snapshot carry the
list as `rfc-gaps`.

<!-- source: internal/le/spec/status/specstatus.go -- parseMetadata -->
<!-- source: internal/le/spec/roadmap/roadmap.go -- Item -->
The `Subsystem` cell is read as written, trimmed, from the metadata table
alone. The parser does not check it against `release-components.json`; the
commit gate and the site build do, through `components.Declared`
(`docs/contributing/gh-pages.md`, "Homepage countdown to the first release").
`./le spec status` and the roadmap snapshot carry it as `subsystem`, empty
for a spec with no row.

An edit that only adds one `Subsystem` row to a header table that had none
adds no design, and neither does a move that adds the row
(`specstatus.ExemptRowAdded`). The pre-write hooks read such a write as they
read a relocation (`writeRelocation`, "Moving a spec between queues"): the
gates that judge a design stand aside for it, the door and Design decisions
reads, the source reads and cited paths, the Existing Mechanisms section and
the daemon-path proof included, and `writeLineCitation` judges the added row
itself. A rebase that meets a different `Subsystem` row on each side leaves a
conflict block over the row in the header table; resolving it to one row is
read the same way, against the text without the block
(`specstatus.SubsystemConflictRemoved`), and keeping both rows is an edit. The gates read the row the same way in every spec bucket,
`plan/release/` and `plan/post-release/` alike. The commit gate does not
judge its Existing Mechanisms either, and still refuses a `Subsystem` value
the spec's tree does not admit: an unknown id anywhere, and a component
after the release in a release spec. The row
plus any other changed line is an edit, judged by every gate.

One added `Split from` row, naming the spec this one was split from ("What
each closure gate reads"), adds no design either, and the same gates read it
the same way, `writeLineCitation` judging the row. It passes only alone: one
row, in the header table, to a table that held no `Split from` row, with a
value `specpath.SplitFromValue` accepts, and no other changed line, no move
and no conflict resolution in the same write. A second `Split from` row, a
row below the header table, a malformed value, or the row with any other
change is an edit, judged by every gate. The commit gate does not judge the
spec's Existing Mechanisms for it either, and its split rule
(`specpath.ClosedStems`) still judges the split itself: the row declares a
split only in the commit that removes the named spec.
<!-- source: internal/le/spec/status/subsystem.go -- ExemptRowAdded, SubsystemRows, SubsystemConflictRemoved -->
<!-- source: internal/le/commit/specsubsystem.go -- specSubsystemRefusal, specOwnerRefusals -->
<!-- source: internal/le/hookruntime/specrelocation.go -- writeRelocation, addedRow -->
<!-- source: internal/le/spec/path/closure.go -- SplitFromValue -->
<!-- source: internal/le/commit/specmechanisms.go -- specTextUnedited -->

<!-- source: internal/le/spec/status/specstatus.go -- ResolveRFCGaps, UnknownRFCGap -->
<!-- source: internal/le/hookruntime/lifecycle.go -- validateSpecRFCGaps -->
That judgement is made where a spec edit is refused. The spec validation hook
reads the working tree's `standards/<publisher>/short/` summaries (`rfc.LoadRequirementStems`) and
refuses an item that is neither a requirement id a summary lists nor a summary
stem, naming the item and the command that finds the right one. The id's shape
never decides the stem: `SFLOW-V5-x-1` belongs to `sflow-v5`. A spec with no
gaps reads no summary. An index that does not load is refused too, because an
unjudged cell is not a valid one. The empty and repeated items stay warnings.

| Event | Status change | Phase | Updated |
|-------|--------------|-------|---------|
| Start research | `skeleton` to `design` | - | Yes |
| Spec judged ready: `./le spec design check` passes and `ze-design-judge` recorded `approve`, then the main session sets the Status | `design` to `ready` | - | No: the move changes the Status row alone, because the judge verdict already covers the design |
| Start coding: `./le spec claim`, which re-checks the approval | `ready` to `in-progress` | Set `1/N` | Yes |
| Finish a phase | - | Increment | Yes |
| Hand off for review (`Handoff: verify` only) | `in-progress` to `verification` | - | Yes |
| Blocked | to `blocked` | - | Yes |
| Deferred | to `deferred` | - | Yes |

`./le spec status` prints the whole inventory, and `./le spec status | json`
gives the machine-readable form.

The move to ready of an approved design makes no new claim, so the
main session makes it without the spec-edit read gates: the door and Design
decisions reads (`writeSpecDoorsRead`), the subsystem `README.md` and primary
design document reads (`writeDocsRead`) and the producing-source reads
(`writeDesignEvidence`) stand aside for it. Two conditions make a write this
move, and `writeApprovedReady` judges them once per hook call. The text the
write leaves differs from the file on disk in one line, the metadata `Status`
row, from `design` to `ready` (`specstatus.MovesOnlyToReady`). The text on
disk is an approved design: the lookup (`specdesign.ApprovedOrJudged`) finds
an approval or the judge's `approve` for its design digest, and an admission
recorded while Thomas was away is not one. The same write with any other line
changed, the `Updated` row included, a text whose digest no approval holds,
and a subagent's write are judged by every gate as before, and `writeSpecReady` still refuses a subagent's move to ready. Every
other gate judges the move as before.

An edit that keeps an approved design owes only the sources of what it says.
A large spec names dozens of files and pages, and its design was judged against
its pages when it was approved, so a note or a checklist added later does not
ask for them all again. `writeDesignEvidence` asks for each source file on disk
that a changed block names, in any section, whether the edit writes the block
or takes it away: a block is a list item with the lines and nested items under
it, a paragraph, a table row or a heading. Current Behavior lies outside the
approval, so a claim about the code that the edit adds, changes or drops still
owes a read of the file it names. The door and page gates
(`writeSpecDoorsRead`, `writeDocsRead`) stand aside. Every citation of the spec
is still resolved.

`writeDesignKept` judges the write once per hook call. All of these hold:

- the design digest is the same before and after ("Design admission" below);
- the write does not move the `Status` to `ready` or `in-progress`, the moves
  that open work on the design. A move to `verification` or `blocked` passes;
- no path is declared, under `## Subsystems changed`, `## Files to Modify` or
  `## Files to Create`, that the spec did not declare before;
- the lookup finds an approval or the judge's `approve` for the text on disk
  (`specdesign.ApprovedOrJudged`), an admission recorded while Thomas was away
  excluded.

Every other write is judged by every gate as before. A subagent's write is
judged like the main session's.
<!-- source: internal/le/hookruntime/specdesignkept.go -- designKept, writeDesignKept, changedSubjects, markdownBlocks -->
<!-- source: internal/le/hookruntime/designevidence.go -- designSubjects, designEvidenceProblem -->
<!-- source: internal/le/hookruntime/specapprovedready.go -- approvedReady, writeApprovedReady -->
<!-- source: internal/le/spec/status/statusmove.go -- MovesOnlyToReady -->
<!-- source: internal/le/spec/design/approval.go -- ApprovedOrJudged -->
<!-- source: internal/le/hookruntime/docsread.go -- checkPlanDocsRead -->
<!-- source: internal/le/hookruntime/specdoors.go -- writeSpecDoorsRead -->
<!-- source: internal/le/hookruntime/writeedit.go -- writeDesignEvidence -->

## Design approval

A spec reaches `ready` once `./le spec design check` passes and an independent
judge has approved its design, as the spec states it, against the pages it
cites. Thomas types no approval command. He shapes the design in the
conversation instead: the main session, never a subagent, asks him the open
questions and shows him the design on screen, and carries on when he is away,
showing it to him on his return (`ai/META-DECISIONS.md`, "How agents work").
No gate checks that conversation. The gates read the check and the judge's
record alone, so asking him is the main session's to do.
<!-- source: internal/le/spec/design/admission.go -- Admit -->

### The two sections a design owes

| Section | Where | What it holds |
|---------|-------|---------------|
| `## Design documents` | after `## Existing Mechanisms` | A row only for documentation that says something about the change: one per decision row on a design page the spec's declared subsystems reach, and one per section the design relies on or departs from. A page with nothing to say about the change gets no row. An `agrees` row cites a decision row by its page and a few words of the row, never copied whole; a `departs` row on a decision row quotes its Decision cell whole. Columns: `Document`, `Section`, `Derived from`, `Binding statement`, `Verdict`, `How this design stands against it`. The verdict is `agrees`, `departs` or `silent` |
| `## Design presentation` | before `## Implementation Steps` | Five subsections, each with content: `### What changes`, `### Before and after`, `### Alternatives set aside`, `### Documents departed from` (it may state `none` when no row departs), `### Choices for Thomas` |

`plan/templates/TEMPLATE.md` carries both sections, and `plan/templates/TEMPLATE-FIX.md` carries the compact form with both sections for narrow single-phase `plan/release/fixes/` work.

<!-- source: internal/le/spec/design/check.go -- judgeRow, quoteProblems, contractProblems, resolvePageSection -->
A fact the design rests on (what a unit, a board or an upstream program does)
is written first as a row of the `## Facts` section of its subject's design
page (`docs/architecture/README.md`, "Page format"), and the spec cites it as a
`## Design documents` row: Section `Facts`, the Fact cell whole as the binding
statement, verdict `agrees`. A requirement of a contract summary under
`standards/<publisher>/short/*.md` (including `standards/rfc/short/*.md`,
excluding `standards/reference/` and `standards/rfc/declined/`) is cited the
same way, quoting its checklist line from the `[<PREFIX>-` requirement id on
whenever the row names `Compliance Checklist` or the summary carries checklist
rows; a non-IETF publisher summary with prose sections and no checklist rows
may cite its prose sections verbatim. A tracked full standard text under
`standards/rfc/full/*.txt`, `standards/rfc/drafts/*.txt`, or
`standards/<publisher>/full/*.txt` is cited by numbered RFC/draft section
heading or section number (`3`, `4.1`, `Appendix A`), by an explicit 1-based
line range (`lines <start>-<end>`), or by `Whole` for unnumbered publisher
texts, quoting the standard's words verbatim. Neither a contract summary row
nor a full-text standard row may carry verdict `silent`.
The native check requires an `agrees` or `departs` quotation to occur in its
named section, including for a row the author added beyond the derivation.
The author and independent judge must also check that a fact quotation is the
whole Fact cell and that a checklist contract quotation starts with the requirement ID.
If a fact has status `unverified`, quote it under `### Choices for Thomas` for
his decision. The judge reads those sections and checks that each fact or
contract obligation the spec relies on has a corresponding source row.

<!-- source: internal/le/spec/design/documents.go -- derive, designPage, addPageRows, owedStandard -->
<!-- source: internal/le/standards/derive.go -- DeriveForFiles, GoverningStandard -->
<!-- source: internal/le/spec/citation/anchors.go -- BulletPaths, SpecSourceFiles, SpecFileSectionPaths -->
<!-- source: internal/le/spec/citation/subsystems.go -- IsSubsystemsHeading, SpecSubsystemBullets, SpecSubsystemDirs, SpecSubsystemSources -->
<!-- source: internal/le/spec/design/specfile.go -- modifiedPages, scopeValues -->
A spec names the directories its change lands in, never the files: one bullet
per directory under `## Subsystems changed`, the narrowest package or subtree
that holds the change, with what changes there. The implementation finds the
files, and its review checks that each one lies under a declared directory.
`./le spec design documents spec <path>` derives the pages the table answers
to from those directories, each expanded to the tracked source files under it:
`ai/doors/system.md`; for each of those files, every page its `// Design:`
header names, every page under `docs/architecture/` that a `<!-- source: -->`
anchor ties to it, and each door that covers it; then every row of the
`## Design decisions` section of each of those pages. For each declared
subsystem whose enclosing subsystem `README.md` exists, `./le spec design
documents` also derives that `README.md` and the dedicated primary
`docs/architecture/` design document it names (keeping `owes-row` true only
when a page carries a `## Design decisions` row or is missing). That list is
the whole reading the spec owes. The spec-edit gate derives it from the text the edit
leaves, never from the text before it, so an edit that deletes a subsystem
bullet owes nothing for the directory it removes. A declared directory under
which git tracks no source file yet, such as one the change creates, owes the
doors that cover it and nothing more (`speccitation.SpecSubsystemSources`). A
declared directory that names no directory of the checkout (absolute,
climbing out of it, the root, or holding a blank), or one under which git
tracks nothing and whose parent does not exist, is refused as a misspelling
rather than derived as owing nothing; a new package under an existing
directory is not. So a planned package nested under a directory that does not
exist yet is declared by its top new directory, the one whose parent exists.
The guard reads only the parent: a misspelt leaf under an existing parent is
not caught, and owes the doors covering it and no page. Every tracked page
under a declared directory is one the spec modifies, so a design page among
them is derived, and none of them may have a `silent` row. A spec written before
the section existed keeps its `## Files to Modify` and `## Files to Create`,
and gets the same answer as before: each bullet's source files stand in for
the expanded directories, a path there that is no source file (a directory, a
script, a text file) owes the doors covering it and no page, as a declared
directory with no source file does, and every door or page under `docs/` that
its Files to Modify names is owed too, except the guides (`docs/guide/`) and
the feature pages (`docs/features/`). Each row prints what derived it, and
whether the page owes a row (`owes-row` in the JSON): a page that carries a
decision row owes one, because each of its decision rows owes a verdict, and a
page with none owes no row, so the table gives it one only for a section the
design relies on or departs from. A `silent` row is accepted and never needed.
A page a header names that the checkout does not hold is listed as missing,
and the check refuses it until the header is corrected. The rows of the
`## Facts` section of those pages follow, each with its Status, as facts
available to cite: none owes a row.

When the declared subsystems or files carry governing standards — derived
in-process from `RFC requirement:` test tags in eligible test carriers,
normative `standards/` paths listed in each enclosing subsystem `README.md`
(`## What to read before editing`), and transitive `updates` and `obsoletes`
edges loaded live from `standards/rfc/full/` and `standards/rfc/drafts/` via
`graph.LoadLineage` (so derivation never depends on gitignored
`standards/rfc/graph.tsv`) — `./le spec design documents` also publishes them
as `standards` in JSON (`publisher`, `stem`, optional `summary`, optional
`full-text`, `relation` of `direct`, `obsoletes`, or `updates`, and
`derived-from`) and prints a governing-standards summary block. Non-protocol
specs with no derived standards omit `standards` and keep identical output.

<!-- source: internal/le/spec/design/judge.go -- documentsReads, judgedSections, adviceHarness -->
Last, it lists every read the judge owes before any verdict: one line per door
and per page and section an `agrees` or `departs` row of the spec's
`## Design documents` table names (including cited `.txt` standard sections,
`lines S-E`, and `Whole`), then the `## Design decisions` section of
each derived page that carries a decision row, whatever section the table's
row on that page names, and then — for `approve` — every uncited `updates` or
`obsoletes` RFC of any cited RFC (`Compliance Checklist` when its summary has
one, the summary's top-level sections when it has none, or `lines 1-200` /
`Whole` of its full `.txt` when no summary exists). A `silent` row and a page with no row owe no read. Each line comes with
the Read `offset` and `limit` that clear it, in the parts a large section
needs. These are the lines the judge action prints when it refuses a section
unread, in the same read tool's terms (`StartLine` and `EndLine` under
Antigravity, shell commands under Codex). A judge reads them first and never
submits a verdict to learn them. The JSON answer carries them as `reads`, each with its
`document`, its `section` and its `parts` of `offset` and `limit`, or `whole`
for a door; `table` is false while the spec has no `## Design documents`
section, so an empty list is not read as nothing owed.

The heading is matched as a line prefix, as the file sections' headings and
the other required sections' are, and every reader of the section (the
derivation, the spec check, the design digest and the carry) matches it the
same way (`speccitation.IsSubsystemsHeading`). A `## Subsystems changed`
bullet names one directory: its first back-quoted path, which prose may
precede, cleaned as git prints a path (`./x`, `x/` and `y/../x` all read
`x`), each directory counted once (`speccitation.SpecSubsystemDirs`). From
`design` on, the spec check refuses a bullet whose path list holds a second
path, the template's placeholder `internal/...`, a file, and a path that
names no directory of the checkout (`specmechanisms.Problem`). The second
path is a later back-quoted span of the path list, read as a file bullet's is
read below, that holds a slash; a slashless span after the directory
(`` - `internal/component/bgp/reactor`, where `Peer` lives ``) names a symbol,
not a second directory.

A file bullet of an older spec names every back-quoted path of its path list,
and a table row under the same headings names the path list of its first
cell, read the same way (`speccitation.FileSectionPaths`); a header or
separator row names none. A path list is the text before
its description, so a bullet listing two files separated by a comma owes the
pages of both. The description starts at ` - `, ` -- ` or an em dash with a
blank on each side, standing between two back-quoted spans outside every
parenthesis, or at a colon right after a span, and its back-quoted spans (a
symbol, a command, a file the change mirrors) name no file of the spec.
Prose and a parenthesis between two paths do not end the list, and a span
inside a parenthesis (why the file is listed, the file that declares it) names
no file either. A span with no slash after one with a slash is a file in the
same directory, the way a bullet abbreviates its later files, and one with no
path before it is a file at the checkout root. Both readers of the bullets,
the source files and the modified pages, take the list this way
(`speccitation.BulletPaths`, through `speccitation.FileSectionPaths`).

<!-- source: internal/le/spec/design/check.go -- checkSpec, missingRows, missingStandards, missingDecisionRows, judgeRow, agreedDecisionProblems, departedDecisionProblems, quoteProblems, contractProblems, silentProblems, presentationProblems -->
<!-- source: internal/le/spec/design/answers.go -- answerCheck -->
`./le spec design check spec <path>` judges the table against that derivation
and the presentation, and prints one line per problem with its fix:

- a derived page that carries a decision row and has no row, followed by each
  decision row of that page, and a derived page the checkout does not hold. A
  derived page with no decision row owes no row;
- when governing standards were derived for the spec and the spec's `Scope`
  metadata cell is omitted or includes any scope outside strictly
  `cli`/`tooling`/`docs` (such as `protocol`, `config`, or `plugin`), a table
  that contains no `agrees` or `departs` row matching a derived governing
  standard (summary or full text); strictly `cli`/`tooling`/`docs`-only specs
  owe no standard row and no `silent` row;
- an `agrees` or `departs` row citing an RFC whose transitive `obsoletes`
  replacement in the corpus lacks an `agrees` or `departs` row of its own;
- a decision row on a derived page the table already names that has no
  uniquely matching `agrees` or `departs` row on `Design decisions`;
- a verdict other than the three, a page the checkout does not hold, or a
  section the page does not hold;
- an `agrees` or `departs` row whose Binding statement is empty or is not a
  verbatim span of the section it names (runs of blanks compare as one);
- an `agrees` row on `Design decisions` whose Binding statement cites no
  decision row's Decision or It forbids cell, or matches more than one
  decision row (an exact match on one Decision or It forbids cell resolves
  uniquely before substring matching);
- a `departs` row on `Design decisions` whose Binding statement does not equal
  one decision row's Decision cell whole, since the design's approval is
  matched to that row by it when the row later changes;
- a `silent` row with no reason, on a page the spec modifies, on a decision
  row, on a fact row, on a contract summary under `standards/<publisher>/short/*.md`,
  or on a full-text standard under `standards/*/full/*.txt` or `standards/rfc/drafts/*.txt`;
- a missing or empty presentation subsection, or a `departs` page that
  `### Documents departed from` does not name;
- no current judge approval.

It exits 0 with `ready to present` when nothing is owed. Otherwise it exits 1,
and its last line names the `documents` command that lists the owed rows. It
exits 2 when it cannot answer: a page or a record it cannot read.

### The judge

<!-- source: internal/le/spec/design/judge.go -- judge, judgeSpec, resolveJudgeCaller, uncoveredRows, judgeApprovalProblem -->
<!-- source: internal/le/spec/design/antigravity.go -- resolveAntigravityCaller, loadAntigravityReads, parseAntigravityRead, antigravityReads.sectionRead -->
<!-- source: internal/le/doc/readrecord/readrecord.go -- Stores, CheckoutKey, CheckoutLabel, CompleteSections, WholeDigest, RecordRead, RecordTextRead, SectionRead, ReadParts -->
<!-- source: internal/le/doc/readrecord/textsections.go -- TextSections, FindTextSection, LineRangeSection, WholeSection -->
An agent that did not write the spec runs the `ze-design-judge` skill
(`ai/skills/ze-design-judge.md`) and records its verdict itself:
`./le spec design judge spec <path> verdict approve|refuse reason "<one
sentence>"`. The action verifies the judge's identity and file reads for the
harness it runs under:

- **Claude Code:** refuses a process with no agent identity (`ZE_AGENT_ID`),
  because the main thread is the author's context. It checks the Read hook's
  records in the checkout's own `tmp/session` under the page's path, and, from
  a worktree under another checkout's `.claude/worktrees`, also in that
  checkout's `tmp/session` under the key the hook gives the worktree's copy:
  the SHA-256 of the label `.claude/worktrees/<name>`, a slash and the path
  (`readrecord.Stores`). A read of the holding checkout's own copy carries
  another key, and covers no row of the worktree's spec. A door row is covered
  by the whole-read record the door gate keeps, and any other row by a record
  of its section's current text: one Read that returned the section whole, or
  several Reads of the page that, taken together, returned every line from
  its heading through the heading that ends it (or the page's last line),
  each line as it stands now at the line number it stands at now
  (`readrecord.SectionRead`). Overlapping Reads count; a gap, a line changed
  since, or a line moved by an edit above the section leaves it owed. The Read
  hook writes that section record for every markdown page, the documents an
  edit gate asks a whole read of included (the Go style guide and the doors,
  `hookSourceRead` in `internal/le/hookruntime/lifecycle.go`), so a row that
  cites a section of `docs/contributing/ze-go-style.md` is covered by a Read of
  that section's range or of the whole guide. The whole-read marker those
  gates keep is a second record, written only by a Read that returned every
  line; it covers a door row and no other.
- **Antigravity (`agy`):** when `ZE_AGENT_ID` is unset and
  `ANTIGRAVITY_CONVERSATION_ID` is set (even if an outer shell inherited
  `CLAUDE_CODE_SESSION_ID`), the judge identifies itself
  as `antigravity+<conversation-id>` and reads its own conversation transcript
  under `$ANTIGRAVITY_APP_DATA_DIR/brain/<conversation-id>/.system_generated/logs/`
  (`transcript_full.jsonl`, falling back to `transcript.jsonl` when absent). It
  refuses if this conversation called `write_file` or `edit_file` on the spec
  it is judging. A door row requires a whole `read_file` whose normalized
  digest matches the current door on disk (`readrecord.WholeDigest`), and any
  other row requires a `read_file` that returned that section complete with its
  current digest (`readrecord.CompleteSections`), a matching whole-file digest,
  or complete 1-based line ranges covering `[section.Start, section.Through]`
  against the current file on disk (for plain-text `.txt` standards), confined
  to this checkout.
  Contiguous `Partial read` byte-offset continuations covering `[0, byteTotal)`
  for the same line range and adjacent `Showing lines` ranges for the same file
  are stitched before hashing, so sections exceeding `read_file`'s 46,080-byte
  per-call limit can be verified without gaps.

<!-- source: internal/le/spec/design/codex.go -- codexTranscriptPath, loadCodexReads, codexReads.covered -->
- **Codex** runs the judge from a fresh subagent without a `ZE_AGENT_ID`
  prefix. The judge looks up `CODEX_THREAD_ID` under `$CODEX_HOME/sessions`
  (default `~/.codex/sessions`) and records `codex+<thread-id>`. The rollout
  must identify a spawned thread in this checkout. Inherited reads do not
  count. Run each listed `cat` or `sed -n` command separately and return its
  output verbatim. The judge checks successful command results against the
  text shown to the reviewer and the current file, accepting both whole `cat`
  and stitched `sed -n` ranges covering `1..totalLines` for doors and whole
  files as well as numbered or line-range `.txt` standard sections. It refuses a reviewer
  that patched the spec or whose shell commands show a write to it.

Under each harness, the action refuses while the door or section of any
`agrees` or `departs` row, or the `## Design decisions` section of a derived
page with a decision row, is unread; for `approve`, it also refuses while any
derived-but-uncited `updates` or `obsoletes` standard of a cited RFC is unread,
while `refuse` stays unblocked by unread uncited updaters so a judge can refuse
immediately upon spotting a contradiction or an RFC-settled choice. It prints
the range that clears each one (`offset` and `limit` for
Claude Code, `StartLine` and `EndLine` for Antigravity, shell commands for
Codex), the same lines
`./le spec design documents` printed before any verdict. A read that covers
the range counts however much more it returned: one that starts earlier or
ends later, or several whose union covers it. A read that stops short of the
heading that ends the section leaves it owed. A section larger than
one read returns is printed as consecutive parts, each holding at most about
30,000 bytes and 1,000 lines of the section (`readrecord.Section.ReadParts`),
well under the Read tool's 25,000-token cap, and the parts count together. An `approve` verdict
is also refused while the table fails the check. The reason is one line that
does not start like a trailer. The action checks the reason's form, never its
wording, so it records a placeholder as a verdict once every section is read:
a judge runs it only once it has decided. The record is replaced on each verdict, so a
later `approve` replaces a `refuse`.

`./le spec design check` matches the table to the decision rows, checking that
every decision row on every derived page has a uniquely matching `agrees` or
`departs` row and refusing any citation that matches none or more than one.
The judge reads each page's `## Design decisions` section once and judges
whether each verdict holds against the full text of the decision row it
matches. A spec quotes a decision row in full only
where its own argument needs the words, as a departure does: a `departs` row's
Binding statement holds the row's Decision cell whole, because the design's
approval records the departure by that statement and the gate that lets the
decision row change later finds the approval only by it. The judge action
refuses a judge that has not read the `## Design decisions` section of every
derived page with a decision row, even when the table's row on that page names
another section.

### Design admission (no manual terminal approval required)

<!-- source: internal/le/spec/design/admission.go -- Admit, OwedApprovalTrailer -->
<!-- source: internal/le/spec/design/approve.go -- answerApprove, approve -->
The main session presents the `## Design presentation` to Thomas on screen and
resolves any open choices (carrying on without blocking when Thomas is away, to
present on return). Once `./le spec design check` passes and the independent
`ze-design-judge` has recorded `approve` for the current design digest,
`specdesign.Admit` admits the spec directly: the main session sets `Status` to
`ready` and implements it without asking Thomas to run `./le spec design
approve`. The next commit carrying the spec records a `Design-approved:`
trailer from that judge verdict (`OwedApprovalTrailer`).

`./le spec design approve spec <path> words "<what he said>"` remains available
as a historical owner-terminal command (`human.RequireAuthorization`), and
historical owner or carried approvals still satisfy `Admit`, but agents never
stop to ask Thomas to run it.

<!-- source: internal/le/spec/design/approval.go -- DesignDigest, subsystemsBody, withoutChoices -->
The record binds the design digest: the SHA-256 of four sections, in order,
`## Task`, `## Acceptance Criteria`, `## Design documents`, and
`## Design presentation` without `### Choices for Thomas`, then, when the
spec carries it, the directories `## Subsystems changed` declares, sorted, in
their cleaned spelling. A spec without that section digests as the four
sections alone, so no earlier approval goes stale. Recording his answers in
the Choices subsection, moving the Status and implementation bookkeeping
(ticking the checklists under `## Subsystems changed`, rewording what a
bullet says changes there) leave the approval current. A change of scope, criteria, declared subsystems,
verdicts or presentation makes it stale, and the design goes back to the judge.
A change Thomas has not heard of is discussed with him first.

The `approve` action also keeps the approved text beside the record, as
`approved/<stem>.text`, so the next section can compare a later text with it
before any commit holds the approval.

### An approval carries over to his own decisions

<!-- source: internal/le/spec/design/carry.go -- carry, carryChanges, renameProblem, addedRowProblem, retiredCoarseDoorRow, approvedBases, localApproval -->
A change to an approved design that only writes in a choice Thomas made
himself, or drops an approved `agrees` or `silent` row for a retired coarse
door, is not put back to him ("Design decisions" below). The independent
judge still judges the changed text, and `./le spec design carry spec <path>`
proves, against the text he approved, that nothing else changed. Any agent
runs it, the main session included: the independence is the judge's, and the
action only compares texts and reads the pages. No spec needs a carry to start,
because the judge's `approve` of the changed text admits it. The carry keeps
Thomas's own words and date on a design he approved with `approve`.

It first runs the check with the judge's approval owed, so the new text has
every owed row, every quote verbatim, and a judge record of this digest that
says `approve`. It then recovers the text he approved and accepts the change
only when all of this holds:

| Part of the design | What may change |
|--------------------|-----------------|
| `## Task`, `## Acceptance Criteria`, `## Design presentation` without `### Choices for Thomas`, the directories `## Subsystems changed` declares | Nothing: each is compared as the digest reads it, so a ticked checklist under `## Subsystems changed` carries |
| `## Design documents` outside its table rows | Nothing |
| A row of the approved table | It stays as approved; or only its Binding statement changes, the row is not `departs`, the section it names (including a cited plain-text standard section resolved by `resolvePageSection`) no longer holds the approved quote and holds the new one (a rename on the page); or it is dropped because it is an `agrees` or `silent` row naming a direct child `.md` page under `ai/doors/` (never `ai/doors/system.md` or `ai/doors/README.md`) that no longer exists on disk. Any other removed row (a `departs` row, `ai/doors/system.md`, an existing page, or any non-door path), or a row changed in any other cell, is refused |
| A row the table gained | Its Section is `Design decisions`, its verdict is `agrees` or `silent`, and its page is one `./le spec design documents` derives for the spec (`check`, which runs first, requires every derived decision row to have a uniquely matching verdict row, and the judge still judges whether the verdict holds). Any other added row is refused, a `departs` row or an added governing-standard row included |

The text he approved comes from the most recent of: the carried record's own
copy, the copy `approve` kept, then each `Design-approved:` line reachable
from HEAD, read as the spec its commit carries. An away admission is not his
approval and is never a base. A carried approval is a base like his own, so a
second ruling is carried from the first carry and keeps his date and words.

On a pass the action writes `carried/<stem>.md` and the carried text beside
it, and prints the chain (including `rows-dropped` in JSON and `, <N> retired
door row(s) dropped` in text only when retired coarse-door rows were dropped).
It exits 0 with `already approved` and writes nothing when the text needs no
carry. It exits 2 and writes nothing when the check fails, when he approved no
text of the spec, when the text he approved is kept nowhere, or when a change
is not one of the allowed ones above: the refusal lists each such change and
ends with the `approve` line that puts the design back to him.

### The records

<!-- source: internal/le/spec/design/records.go -- replaceRecord, readRecord -->
<!-- source: internal/le/spec/design/away.go -- recordAway, ActiveAway, answerReturn -->
<!-- source: internal/le/rfc/scope.go -- writeScope, scopeReceipt -->
All five are untracked files under `tmp/spec-design/`, each `Key: value`
lines, replaced atomically. `./le spec design` writes the first four, and
`./le rfc scope` writes the last. A record that cannot be read or parsed is
refused, never read as absent.

| Record | Written by | Fields |
|--------|------------|--------|
| `judged/<stem>.md` | `judge`, from an agent | `Spec`, `Digest`, `Verdict`, `Sentence`, `Judge` (the agent fingerprint), `Date` |
| `approved/<stem>.md` | `approve`, from Thomas's terminal | `Spec`, `Digest`, `Date`, `Machine`, `Owner words`, `Judge` (the judge record's digest, date and sentence), one `Departure` line per `departs` row: page, section and quoted statement |
| `carried/<stem>.md` | `carry`, from any agent | The approval record's fields, with `Digest` the later text, `Date` and `Owner words` those of his approval, `Machine` the host that carried it, `Judge` the judge's verdict on the later text, and two more: `Carried from` (the digest he approved) and `Carried on` |
| `away.md` | `away until <YYYY-MM-DD> words "<text>"`, from Thomas's terminal; `return` removes it | `From`, `Until`, `Owner words` |
| `scope/<stem>.md` | `./le rfc scope`, from Thomas's terminal | `Record` (the path of the RFC scope record it is the receipt for) and `Digest` (the SHA-256 of that record). `./le commit create` compares it with the record a commit carries (`docs/contributing/rfc-conformance-gates.md`, "The scope record") |

`away` refuses a missing `until`, a value that is not a date, and a day
already over. The record lapses on its own after its `until` day.

<!-- source: internal/le/hookruntime/ownerrecord.go -- writeOwnerRecord, bashOwnerRecord -->
No agent writes these files by hand. The pre-write hook `writeOwnerRecord`
refuses a Write or Edit whose path lies under `tmp/spec-design/`, and
`bashOwnerRecord` refuses a Bash line that names the directory and can write
there. A line that names it passes only when every command on it is one that
cannot write there, and its writes go elsewhere:

| A line that names `tmp/spec-design/` | Verdict |
|---------------------------------------|---------|
| Readers (`ls`, `cat`, `grep`), `./le commit create`, and a plain `./le` call that names no path there and holds no word the shell expands, after an agent's identity line or not | Passes |
| A redirection into a file outside the directory, typed literally (`cat tmp/spec-design/away.md > tmp/session/copy.md`, a here-document note that mentions the path) | Passes |
| Any other command anywhere on the line (`rm`, `cp`, `tee`, `xargs`, `exec`, `bash`, `hash`, a function definition, an assignment in front of a command), whatever it is handed: `ls -d tmp/spec-design; rm -rf "$_"` | Refused |
| A redirection into the directory, one whose target the shell builds (`> "$d/x"`), an output process substitution, or any write on a line that runs a `cd` | Refused |
| A `./le` call that names a path there or expands a word (`./le job run rm -rf tmp/spec-design`) | Refused |
| zsh's forced overwrite anywhere on the line (`echo x >! tmp/spec-design/away.md`, `>>!`, `>&!`, `&>!`, `>!tmp//spec-design/away.md`) | Refused |

<!-- source: internal/le/hookruntime/readerline.go -- zshForcedOverwrite, forcedOverwriteIn, forcedOverwriteVerdict -->
<!-- source: internal/le/hookruntime/ownerrecord.go -- ownerRecordForcedTargetsNamed -->
The Bash tool runs zsh (5.9 on the owner's Mac), and the hook parses each line
as bash. zsh reads `>!` as a forced write onto the file after the `!`; bash's
lexer reads `>` and a target word that starts with `!`, so in the tree the
file zsh writes is an argument of the command and the target is a file named
`!`, or, with no blank after the `!`, a file whose name is the path with a
`!` in front (`>!x` writes `!x`). Every guard that reads a redirection target
would judge the wrong file. So an output redirection whose target starts with
an unquoted `!` is refused: by `bashOwnerRecord` on a line that names the
directory, and by `bashGovernedWrite` on any line, whatever it writes, before
a stated `ZE_ADMIT_GOVERNED_WRITE` reason is read. Write the line again with
`|` where the `!` is (`>|`, `>>|`, `&>|`, `&>>|`), and `>&!` as `&>|`; bash's
parser reads those. A file whose name starts with `!` is written with the name
quoted (`> '!x'`). A line that does not parse is read token by token with a
leading `!` also removed, and on a line that parses, such a target word is
read as a path with its `!` removed too, so `>!tmp//spec-design/away.md` names
the directory.

The line names the directory when its text spells it, or when a word's value
as bash passes it reaches the directory from where the line starts or from a
literal `cd` on it: `tmp//spec-design`, `tmp/spec\-design`,
`tmp/spec-desig[n]`, `tmp/*`, and `cd tmp && echo x > spec-design/a` are each
read as naming it.

<!-- source: internal/le/hookruntime/ownerrecord.go -- ownerRecordNamed, ownerRecordExemptBodies, ownerRecordDataLine, ownerRecordBodyNamed, ownerRecordGuardedGlob -->
Every word of the line is read as above, and so is every here-document body,
read as one word with its quoting removed and every brace expanded, a quoted
one included, since a later shell may parse the text again. A body in which
nothing may stand for `spec-design` is left out of every reading (below). An
unbalanced brace group names the directory, except a `{`
that closes in neither the quote-blind nor the quote-aware reading of a word,
with no expansion of the word after it, which is the literal bash keeps
(below). A word with more brace alternatives than the hook lists (64) is
judged by what they hold, not by their number (below). That
reading is the base, and
every other reading only adds a refusal to it: each body is also read token
by token as globs, each token read as written, with its quotes removed, and
from each quoting it may start in, with a quoted brace read both as a brace
and as a literal, a brace group joined through blanks the shell reads quoted,
and a glob's bracket expressions read as bash reads them (`[!x]`, `[]n]`,
`[[:alpha:]]`) beside how `path.Match` reads them.

There is one exemption from reading a body as one word. On a line whose every
command is a reader, `cat`, `tee` or `mkdir` (the line defines no function,
puts no assignment in front of a command, and types each of those three names
as its whole command word, with nothing the shell expands in it), the body of `cat` with its
standard output redirected to a file, or of `tee` with a file argument, whose
output no pipe or substitution takes, only writes the text to a file. Its
text is read token by token as data instead: it names the directory when a
token reading is a literal path to it, or a glob one of whose matched
segments holds anything but `*`, or when its whole text, read as one path or
glob, reaches it. So a note with an unbalanced brace, minified JSON, a Go
function body or `./internal/*/*/rs` passes beside `mkdir`, and
`./*/spec-desig?/x`, `./[t][m][p]/[s]...` or `./tmp/x y/../spec-design/` in
it still names the directory. The words of the body's expansions and the
delimiter are still read like any other word. A command word the shell
builds runs whatever its expansion holds (`$(echo sh /tmp/s)cat` runs
`sh /tmp/scat`), so such a line, or one with `x=1 cat`, exempts no body.

<!-- source: internal/le/hookruntime/ownerrecordtext.go -- shellQuoting, braceJoinedEnd, goGlob, globTyped, ownerRecordUnparsedNamed -->
An interpreter's body (python, perl, ruby, node) is code and is never exempt,
so a `python3` body with a `*/*` glob is refused beside the path it names.

<!-- source: internal/le/hookruntime/ownerrecordbrace.go -- ownerRecordSlashless, ownerRecordUnlistedNamed, braceWalk -->
<!-- source: internal/le/hookruntime/ownerrecordtext.go -- segmentMatches, segmentEndsElsewhere, segmentStartsElsewhere -->
<!-- source: internal/le/hookruntime/ownerrecordnameless.go -- ownerRecordNamelessBodies, recordsNameMayStand, nameReading -->
Code is judged by what it holds. Five answers say "names nothing" only where
no reading a shell makes of a word can name the directory. What a program
builds from the text at run time (a string joined from parts, a decoded
escape, a percent-decoded path) is not a reading, and stays the run-time path
the hook does not see:

| A word or body | Why no reading names the directory |
|----------------|------------------------------------|
| It holds no `/` and no character range that covers `/`, and the line starts outside `tmp/` (`ownerRecordSlashless`) | Brace expansion and quote removal only drop bytes the word typed or write a `*` for a group, except a character range: `{c..d}` writes every byte between its ends, so zsh prints `x/y` for `x{...0}y`. Such a range is read as `*`, `/` and `.` wherever braces are read (`braceRangeWrites`), and a word that holds one is expanded like any other. Without one no reading holds a `/`, and a single relative segment names the directory only from `tmp/`. The word is not expanded, so the number of its brace groups and a `{` that never closes do not matter: `uname "func X() {$HOME"` and a `python3` body of Go code with no `/` pass |
| It holds more brace alternatives than the hook lists, and every `{` closes (`ownerRecordUnlistedNamed`) | The hook walks the word once for all alternatives together: it follows the spelling of `tmp/spec-design`, and calls the word named once a segment that may stand for `spec-design` follows one that may stand for `tmp`. A segment may stand for a name when each of its bytes is a letter of the name, `*` or `?`, or when it holds a `[` or a backslash. So a Go test function with a doc comment and a `"/"` string passes, and `tmp/spec-{design,x}`, `./t?p/spec-desig?` or `./tmp/x y/../spec-design/` beside any number of groups is still refused. A `{` that does not close, a word nested deeper than 64 groups and a line past its work budget name the directory |
| It is a here-document body in which nothing may stand for `spec-design` (`ownerRecordNamelessBodies`) | A path into the directory holds a segment that stands for `spec-design`, unless it is read from inside the directory, and a line that starts there clears no body. The hook looks for that one name and for no path, so a quoted parent, a `..`, an alternation or a `cd` in the body hides nothing. The name may begin at any letter, quotes and backslashes drop, the name goes on past any stretch a brace group, a `(a\|b)` or an empty backquote substitution could drop, `?` and a bracket expression stand for one character, and `*` for any. What the hook does not follow keeps the body in the readings above: an expansion the outer shell makes, a `$`, an escape that may write any character (`\163`, `\x73`), zsh's `^`, a `#` that repeats what stands before it, a globbing flag, and an extended glob. So a `python3` body that edits Go code passes whatever its braces, and `cd tmp && rm -rf spec-design` or `./*/*/judged` beside the same code is refused |
| A segment `path.Match` cannot read stands before a slash and ends in a byte that cannot end `tmp` (`segmentEndsElsewhere`) | The byte before the slash is the segment's last byte for every reader, so a segment that ends, past its closing quotes and backslashes, in a letter or digit other than `p` or `P`, `_`, `.`, `:`, `(`, `=`, `,` or a blank is not `tmp`. An unreadable segment used to match any name, so `x = []` before `"a/b"` and `a\` in `"s/$x/a\/b\/c/"` named the directory. The segment is still read as matching when it holds `$`, `^` or `~`, an expansion, or a backslash within ten bytes of its end. An unreadable segment in the place of `spec-design` is read as matching too, unless it opens with a byte that name does not hold (next row). A word or token read as a glob that holds `(#` before a letter, zsh's globbing flag, names the directory whenever it holds a `/` (`ownerRecordFlaggedNamed`), and so does a word in which the bash parser read the flag as an extended glob (`*(#a2)tmx`): under `(#a1)` a segment matches a name it does not spell. A character range's ends are characters, so `{-..é}` covers `/` as `{...0}` does |
| A segment `path.Match` cannot read stands for `spec-design` and opens with a byte that name does not hold (`segmentStartsElsewhere`) | The segment opens right after a slash, and its leading run of letters, digits, `_`, `.`, `-`, `*`, `?` and quotes holds nothing that ends a word, opens a group or starts an expansion, so every shell keeps each typed byte of the run. In `glob.glob('test/*/*.ci'):` before a `c[-1]`, the `.` rules the segment out. It is still read as matching when the run is followed by a `$`, `^`, `~`, `#` (zsh's `x#` may be no `x`), a backslash or a blank, and when an expansion stands in it |

<!-- source: internal/le/hookruntime/ownerrecord.go -- globFlagIsAnchor, ownerRecordLineVerdict -->
The anchor of a Markdown link, `[x](#the-heading)`, is no globbing flag
(`globFlagIsAnchor`): letters, digits, `_` and `-` alone stand up to the `)`,
and one of them, other than `-`, is in no flag list of zshexpn(1) with no `q` before it. zsh
5.9 answers "bad pattern" to such a list under `extendedglob`, and without
that option it matches the group as text. A `|`, a quote, a backslash, a blank
or no `)` keeps the `(#` a flag, and so does an anchor that starts with `q`.

A body of code is still refused, falsely, when it holds both something that
may stand for `spec-design` and a brace or bracket the readings above cannot
judge. A `*` at the start of a word may stand for it, so `30 * time.Second`
in Go code, a regular expression such as `\s*(` and a Markdown `**` each
keep a body in those readings, and so do a `$name` and a back reference such
as `\1`, beside an unbalanced brace group or an
unreadable segment that may end in `p` before another unreadable one. The
refusal of a shell line names the way out (`ownerRecordLineVerdict`): write
such a file with the Write or Edit tool, or write the script with `cat` in one
call and run it in the next. Two bare stars in a row outside a
body (`ls plan/*/*/x`) name the directory whatever `plan/` holds: the hook
never looks at the disk for them, because the line can change what is there
before its own glob expands.

A `{` that closes in neither the
quote-blind nor the quote-aware reading of a word, a quoted body included,
and that no expansion of the word follows, is the literal bash keeps, so a
`python3` body holding `'NR>2{print'`, or a `sed` script
`"${ln}s/x {\$/y/"`, names nothing for it, and the groups after it are
still expanded (`braceGroupOpening`). A `{` one reading closes is still a
group the hook cannot place: in `bash -c 'rm -rf tmp/spec-{design,"{"}'{,}`
the quoted inner `{` lets the later shell close the first group. An unclosed `{` an expansion follows, in an unquoted body or any word that
holds a `/`, still
names the directory, since the expansion may supply the `}` a later shell
closes it with (`bash -c "rm -rf tmp/spec-{design,x$X"`), and a comma-less
brace group holding an expansion keeps its `substitutionMark` when replaced by
`*`. When any `}` follows the `{`, `braceMayCloseUnquoted` still refuses if
reading from that `{` unquoted closes it (catching prefix desyncs such as a
leading `# "` comment or an expansion opening a quote before the `{`, as in
`Q="'"; bash -c "$Q'rm -rf tmp/spec-{design,'{'}"` or
`Q="'"; bash -c "{a$Q} ' ; rm -rf tmp/spec-{design,'{'}"`), or, on
quote-removed text, if the span before the last `}` holds shell syntax
`shellQuoting` does not model (`$'`, `$"`, `$(`, `${`, `$[`, backticks, `<(`,
`>(`, `=(`, zsh `$name[`) or escapes a nested shell removes (`\"`, `\'`, `\{`,
`\}`, `\\`). A brace closed by an escape the interpreter decodes (`\x7d`,
`chr(125)`) is not seen.
Write the file
with the Write or Edit tool, or write the script with `cat` in one call and
run it in another. The token readings of one line share a work budget, and
a line that needs more, such as a long token of many brace groups in a body
read as data, names the directory rather than running past the hook's time
limit.

A line the hook cannot read from its tree (it does not parse, ends in a
backslash, or names fewer commands than bash runs) is refused when it names
the directory. A line that does not parse, a carriage return included, is
read token by token as a script a shell runs: split where bash splits words,
outside quotes, and split at every blank, carriage return and operator byte
whatever the quoting, so `echo a<CR>; rm -rf tmp/spec-desig?` names it. A
path built at run time (a variable, a substitution, `$'...'`
quoting, a `cd` to an expanded target) is not seen: that is the wrapper
`ai/META-DECISIONS.md` bans. A write that reaches the directory through an
ancestor or a link (`cp -r x/spec-design tmp/`, `rm -rf tmp`, a symlink into
it) names no path inside it and is not seen either. That gap is an open
defect, owned by
`plan/post-release/engineering/spec-design-decisions-walk-past-rulings.md`.

Open, for the owner to decide:

- A token of bare stars (`./*/*/x`) in an exempt body can reach the
  directory, and the hook does not refuse it.
- A typed `tmp/*` in a note names the directory, so a `mkdir` on the same
  line is refused.
- A brace group with no comma is read as `*`, as a sequence is, so a format
  string such as `"{root}/{name}-{suffix}"` in an exempt body reads as
  `*/*-*`, whose typed `-` names the directory.
- A line that does not parse is read from where it starts: a `cd` on it moves
  nothing, so `cd tmp; rm -rf spec-desig?` after a carriage return is not
  seen.
- A script written in one call and run in another, from a file or by a shell
  that an earlier call left reading a FIFO, is not seen.
- The single-quoted line of `bash -c '...'` is read without brace expansion.
- The escapes inside a here-string are read as written, not as a shell that
  runs the string reads them.

### What reads the approval

<!-- source: internal/le/spec/design/approval.go -- Approved, ApprovedOrJudged, FormatApprovalTrailer, DepartureApproved -->
<!-- source: internal/le/spec/design/admission.go -- Admit, OwedApprovalTrailer -->
A design is approved when one of these holds the digest of the spec's text, in
this order: Thomas's local approval record, the carried record, a
`Design-approved: <stem> <digest>: ...` line in a commit reachable from HEAD,
or the judge's local record saying `approve`. `Admit` runs the whole check
again when only the judge's local record answers, so a page that changed since
the verdict is caught. A local record never reaches a worktree or the other
machine, so `./le commit create` writes the trailer from it into the next
commit that carries the spec. For a judged design the line is
`Design-approved: <stem> <digest>: judged <date> "<the judge's sentence>"`.
The other forms are in [committing.md](committing.md), "The keywords", under
`Design-approved:`. A trailer-only approval lists the `departs` rows of the spec text in
the commit that carries it.

| Gate | What it refuses |
|------|-----------------|
| `./le spec claim` (`Claim`) | A `ready` spec whose design text `Admit` does not admit. Checked before the WIP cap. The spec stays `ready` and the session keeps its previous claim. The refusal says when the design changed after an approval Thomas recorded, lists what the check or the judge still owes, and names the check and judge commands. An admitted claim reports `judged: <date> "<the judge's sentence>"`, or `approved: <date> "<owner words>"` for an approval of Thomas's, followed for a carried one by the day it was carried and the judge's sentence |
| `writeSpecReady` (pre-write hook) | An edit that makes a spec `ready`, from another Status or as a new file: from a subagent always, from the main session when `Admit` does not admit the proposed text. An edit of a spec already `ready` is not judged |
| `./le commit create` | A hand-written `Design-approved:` body line. When closing a spec: a `departs` row its approval does not list, and an approved `departs` row whose page neither the spec's change set nor, for a child spec, a commit under its umbrella modifies. For a published standard the page is Ze's summary of it (`docs/contributing/committing.md`, "What the command refuses") |
| `./le doc consistency`, on commit | A changed or removed row of a page's `## Design decisions` section, unless an approval lists a departure naming that page and decision, or Thomas ran the commit with `decision-change "<his words>"` |

<!-- source: internal/le/spec/session.go -- Claim -->
<!-- source: internal/le/hookruntime/specready.go -- writeSpecReady, movesToReady -->
<!-- source: internal/le/commit/designapproval.go -- designApprovedTrailers, departureRefusal -->

### While Thomas is away

<!-- source: internal/le/spec/design/admission.go -- Admit, OwedApprovalTrailer, awayAdmission -->
The away record does not decide whether a spec starts. `Admit` asks for the
check and the judge's approval whether he is away or not, in every category
and with or without a `departs` row, so work carries on. The main session
shows him each design on his return.

Before 2026-12-24 every spec waited for his approval, except a judged fix spec
with no `departs` row while he was away. The commit that carried such a spec
recorded `Design-approved: <stem> <digest>: away <from>..<until>`. The lookup
still reads that line from history, and it admits nothing by itself. A commit
writes no new one, because the judge's approval it depends on already earns the
`judged` line.

<!-- source: internal/le/spec/design/pending.go -- pending, readySpecWaits, startedWhileAway, comparePending -->
`./le spec design pending` lists three things:

- Every `ready` spec whose design holds no approval record of Thomas's and no
  `Design-approved:` line in history, an away line not counting as one. They
  are ordered by Priority, then by category in `specpath.Categories` order,
  then by Updated, each with what it lacks (the two sections, the judge, the
  approval). A judged spec stays listed as lacking `approval` until a commit
  carries its `judged` line, although `Admit` already lets it start.
- Every started spec whose only approval is an away admission.
- Whether he is away.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A change to an approved design that only writes in a choice Thomas himself made (an answer he gave to a question the spec put to him) is not put back to him for approval. The independent design judge still judges the changed text, and the work continues once it approves; Thomas may review it later or not. A change that carries anything he did not decide goes back to him as before. The tooling lets an approval carry over when the judge confirms the changes only record his own rulings, text renames, or — per Thomas's 2026-12-13 narrow exception (P2-D3) — dropping an approved `agrees` or `silent` row whose document is a retired coarse door under `ai/doors/` that no longer exists on disk (never `ai/doors/system.md`, never `ai/doors/README.md`, never a `departs` row, never an existing page, and never a non-door path). | A gate that sends a design back to Thomas because rows for his own decisions were added to it, because a quote followed a rename on its page, or because an approved `agrees` or `silent` row naming a retired (missing) coarse door under `ai/doors/` was dropped; and an approval carried over a change of scope, criteria, presentation, any other removed row (including a `departs` row, `ai/doors/system.md`, an existing page, or a non-door path), an added `departs` row, or any text he did not decide | plan/records/ruling-design-approval-carry-over.md, ai/META-DECISIONS.md "How agents work" | 2026-12-13 |

## Work queues and placement

`specpath.Categories` is the one declaration of each queue's name, directory,
display label and release requirement. Inventory, counts and roadmap sections
derive from it. Lifecycle status is independent of placement.
<!-- source: internal/le/spec/path/specpath.go -- Categories, Bucket, All, Find -->

| Directory | Work | Required for release |
|-----------|------|----------------------|
| `plan/release/fixes/` | Incorrect shipped behavior and required repairs | Yes |
| `plan/release/validation/` | Proof of shipped behavior and release support claims | Yes |
| `plan/release/delivery/` | Artifacts, installation, appliance boot and essential onboarding | Yes |
| `plan/release/features/` | New capabilities the owner put in the first release | Yes | <!-- doc-links: ignore (the declared release-features bucket has no directory in a checkout with no specs filed there) -->
| `plan/post-release/features/` | Additional capabilities and absent features | No |
| `plan/post-release/engineering/` | Release-independent refactors, tooling and optimizations | No |
| `plan/post-release/kernel/` | Work on the Linux kernel Ze runs, and the proof routes that build and boot a patched kernel | No |
| `plan/proposals/` | Unapproved work | No |

Current inventory refuses specs at the root or in the retired `immediate`,
`pre-release` and `to-review` directories; it never quietly omits them.
Duplicate stems are errors. A filename remains the identity when work moves,
and moving or splitting a spec is not closure. A split removes the original
spec in the commit that adds its pieces, and each piece declares the split in
a `Split from` metadata row ("What each closure gate reads").

Priority ranks work within the queue, but dependencies take precedence. A
required behavior of an implemented capability cannot be deferred as an absent
feature. When a spec mixes those scopes, split the implementation ownership and
acceptance criteria, with reciprocal `Work Not Done` rows identifying the new
owner of each obligation. Preserve historical narrative as history rather than
turning old Task prose into a claim about the current product.

Templates live under `plan/templates/`, and loose historical records under
`plan/records/`. Named journal, learned, handover, verification-debt and
known-failure directories retain their roles; those live obligations are not
historical deferrals. The root README is the navigation entry point.

### Moving a spec between queues

A spec moves with one command and one commit:

```
./le spec move spec plan/release/fixes/spec-<name>.md to plan/post-release/features priority P3 reason "<why it belongs there>"
```

`priority` and `reason` are optional; without them the Priority and Release
reason rows stay as written. The action writes the spec at the same file name
in the new directory, byte for byte apart from those two rows and its
citations, so a spec of any size moves without passing through an agent's
context. It re-points every citation of the old path, root or relative, in
the spec itself and in every tracked text file, in the form each was written
in, and re-points the moved spec's relative citations of other filed specs
so they still name them. A citation is re-pointed at another spec only when
HEAD holds that spec at a current queue path, because the commit gate reads a
spec as filed only then; a citation of a spec only the working tree holds, or
of a file outside every current queue, is kept as written and reported. It
leaves `plan/.citation-baseline` and the derived artifacts unrewritten, and
removes each untracked derived artifact a written file feeds through
`derived.Invalidate`, the removal the post-write hook asks after a Write, so
the next reader rebuilds it; an artifact it leaves in place, a tracked one
included, is reported as a problem with its fix.

Three kinds of tracked file are left as written even when they cite the spec,
each told by a marker the file carries, and each one that cites the spec is
reported with its reason:

| File | Why it is not rewritten |
|------|-------------------------|
| A Go test (`_test.go`) | Its spec path is a fixture its assertions read, so its author changes it with the test |
| A file under a `testdata` directory | A golden or fixture a test compares byte for byte |
| A patch (`.patch`, `.diff`) | It is recorded against the bytes it applies to, and a rewrite stops it applying |

A Go file outside those, which cites a spec in a `// Design:` or `// Related:`
header, is rewritten in the same move, so no commit leaves a header naming
the removed path. Its commit then carries Go, so the commit line the move
prints claims no `no-test`, and the report lists the scoped
`./le test unit pkg path` run each such package owes before that line runs.
It writes nothing until every text passes `Relocated`, the
rule below, so what it writes is a relocation to every gate, and just before
the write it reads every citer again and refuses one that changed since, so
an edit another session made meanwhile is never overwritten. It then prints
the `./le commit create` line that lands the move: the new file, `remove` of
the old one, and each citer. The old file stays until that commit removes it.

Run that commit line at once. Until it lands both copies are on disk, and
every command that lists the specs through `specpath` (`./le spec status`
among them) refuses the tree with "spec spec-<name>.md is in two buckets". The citation check of any kept citation therefore comes after the
commit, and the report prints it there.

It refuses, naming the fix, a target that is not a queue directory
`specpath` declares or is the spec's own, a destination that already holds a
file, a spec whose name no citation can match, a spec HEAD does not hold or
that has uncommitted edits (an edit it carried would be judged as a design
edit), a citing spec in the same state (the gate judges a citing spec against
HEAD's text too, and the commit would carry the other edit), a `priority` or
`reason` whose row the metadata table lacks (a move may rewrite a row, never
add one), a reason holding a `|` or a line break or longer than 200
characters, and a reason that cites a line number (a file followed by a colon
and a line, or a URL with a line anchor), judged by `linecitation.Find`, the
rule the write hook's line-citation check asks, so a reason one refuses the
other refuses too. A fix line that asks the move again keeps the `priority`
and `reason` the line gave, the reason with any line number removed. The Bash hook's refusal of a shell
write under `plan/` reads the command text for a redirect, an in-place
editor, `tee`, `cp`, `mv` or a script's write call, so a registered le
action that writes there is not refused, and no hook is widened for it; the
Bash hook reads an le line's action table only for `Heavy`, and this action
is light. No Write or Edit hook sees the move. Of the checks the table below
says still judge a relocation, the path check is the action's own (it writes
only at a queue path `specpath` declares and in tracked citers), and it never
writes a scratch or owner-record path.

Moving a spec by hand, by writing its text at the new path with the Write
tool and repairing each citer with Edit, is judged by the same rule.

A move re-files a design and edits none, so the gates that judge a design
stand aside for it. One rule, `Relocated`, states what a relocation is, and
the pre-write hooks, the post-write validation and the commit gate all ask
it. The written text is compared line by line with a base text. It is a
relocation only when both hold the same number of lines and every line that
differs is one of these two:

| Line that differs | Accepted when |
|-------------------|---------------|
| A line that cites specs | It differs only in spec paths, as `specpath.ReferenceExpression` matches them, and each rewritten path names the same file name as before, in a current bucket directory where that spec is filed, or is replaced by the closed citation of a spec that was closed and deleted (below) |
| The `Priority` row or the `Release reason` row of the metadata table | The spec itself moves, and the row names the same field on both sides |

A spec path is written in one of two forms. The root form starts at the
checkout root (`plan/release/fixes/spec-<name>.md`). The relative form starts with
`./` or `../` and is read from the file that holds it, as a Markdown link is:
`../post-release/features/spec-<name>.md` in `plan/release/roadmap.md` names
`plan/post-release/features/spec-<name>.md`. `specpath.Cited` resolves a rewritten
path from where the text is written, so a spec that moves can rewrite its own
relative citations for its new directory, and either form may replace the
other. A relative path that climbs above the checkout root, or that resolves
outside every spec directory, current or historical, cites no spec. A path
quoted in backticks stays quoted when it is rewritten, and a bare path stays
bare.

A spec that was closed is deleted, so a path that cites it names no file.
Such a citation is repaired by its closed citation, the one form
`specpath.ClosedCitation` writes: the spec's file name without `.md`, in
backticks, then `(closed in <commit>)`, where the commit is the closing
commit as `git log --abbrev=10 --format=%h` prints it (ten lower-case hex
digits, more when ten are ambiguous). The path
`plan/release/fixes/spec-<name>.md` becomes
`` `spec-<name>` (closed in <commit>) ``. The closed
citation replaces the path with its backticks, or a bare path. `Relocated`
accepts it only when it is true, and each asker checks that with
`specstatus.ClosedIn`:

- the form is exact and names the cited spec
- the asker files no spec at the path
- HEAD holds no spec of that file name in any spec directory, current or
  historical
- the commit exists, and is written as git abbreviates it, never longer
- the commit's own tree holds no spec of that file name either
- its diff, read with rename detection off, deletes that path

The file name is looked for in every directory, at HEAD and in the commit,
because a move between buckets deletes the old path too: with renames off git
reports the move as a deletion, and a spec moved by one commit and closed by
a later one leaves HEAD empty. The commit gate also refuses the closed citation when the commit
files a spec of that name again. A Markdown link target is never replaced,
because the form would break the link, and a closed citation changed back
into a path, or to another commit, is an edit. `le spec move` passes no
check, so a move never writes a closed citation. `./le spec citation` reads a
closed citation as no path. Beside a dangling path whose latest deletion
passes the same check (`specstatus.ClosingCommit`), it prints the exact
closed citation to write in its place. It prints none for a stale path of a
spec that is still filed, which is repaired by pointing at where the spec is.

Every other difference makes the write an edit, and each gate then judges it
as it judges any other edit: a `Status` change, a line added or removed, a
changed word beside a path, a relative path that resolves to no spec, or a
file name the reference expression does not match. A write that leaves a file
where it is and changes no line re-files nothing, so it is an edit too. A
citation a line keeps unchanged is not judged, even in a spec that moves. A
relative citation the move leaves pointing at no spec is reported by
`./le spec citation`, which resolves it the same way.

The base text, and what "filed" means, follow from what the asker can see:

| Asker | Base text | A spec is filed at a path when |
|-------|-----------|--------------------------------|
| Pre-write hooks, a file on disk (`writeRelocation`) | The file as it is on disk. Only citation lines may differ, and one `Subsystem` row may be added to a header table that had none; or one `Split from` row alone is added (above) | A regular file is there |
| Pre-write hooks, a spec the checkout does not hold yet | The text HEAD holds for the same file name in exactly one other bucket directory (`committedSpec`) | A regular file is there, or the path is the spec being written |
| Post-write validation (`landedRelocation`) | The text HEAD holds at the path. When HEAD holds none, the text of the same file name in exactly one other bucket | A regular file is there, or the path is the spec just written |
| Commit gate (`specTextUnedited`) | The text HEAD holds at the path, or the text of a removed spec of the same file name | The commit carries a text there, or HEAD holds one and the commit does not remove it (`specFiled`) |

A base that git cannot read is no base: the write is then an edit. The
commit gate reads the commit's own population, so the commit that repairs a
citation carries the moved spec, or follows the commit that moved it.

For a recognized relocation the gates do this:

| Gate | On a relocation | Why |
|------|-----------------|-----|
| `writeLineCitation` | Reads the rewritten metadata rows, and an added `Subsystem` or `Split from` row, only | They are the only prose the write adds. A citation the text held before the move is not this write's |
| `writeDesignEvidence` | Stands aside | The write names no producer the text did not name before, so there is no new source to read, and a stale producer path is not resolved again |
| `writeSpecDoorsRead` | Stands aside | The doors and the Design decisions sections bind a design being written, and no design line changes |
| `writeSpecMechanisms` | Stands aside | The Existing Mechanisms section, the census, the criteria and the functional-proof reference are as HEAD holds them |
| `writeSpecReady` | Stands aside | Status cannot differ in a relocation, so a ready spec was ready at the path it leaves |
| `hookValidateSpec` | Reports nothing | Its checks read sections, the `Status` row and source paths, none of which a relocation changes, so every finding is one the committed text draws |
| `specMechanismsRefusal` at commit | Does not judge the spec | The same reason as `writeSpecMechanisms` |
| `writeSpecWIP` | Stands aside | Status cannot differ in a relocation, so an `in-progress` spec was in progress at the path it leaves and takes no new WIP slot, and a spec that was not cannot enter `in-progress` this way |
| Path, scratch, owner-record and budget checks | Still judge | They judge the path and the caller, which a move does change |

<!-- source: internal/le/spec/move/move.go -- Move, prepare, refuseUncommitted, citersOf, unrewritten, refileRows -->
<!-- source: internal/le/spec/move/report.go -- commitLine, owedTests -->
<!-- source: internal/le/spec/move/recite.go -- recite, repoint -->
<!-- source: internal/le/derived/invalidate.go -- Invalidate, Tracked -->
<!-- source: internal/le/doc/linecitation/linecitation.go -- Find, Strip -->
<!-- source: internal/le/spec/status/relocation.go -- Relocated, Closed, refiledRow, recited, citations, recitation, closedReplacement, refiled, RefileRow -->
<!-- source: internal/le/spec/path/specpath.go -- ReferenceExpression, Cited -->
<!-- source: internal/le/spec/path/closedcitation.go -- ClosedCitation, ClosedCitationExpression, ClosedCommit, ClosedCommitDigits -->
<!-- source: internal/le/spec/status/closedcitation.go -- ClosedIn, ClosingCommit, heldAnywhere -->
<!-- source: internal/le/spec/citation/speccitation.go -- danglingInSpec, closureReplacements -->
<!-- source: internal/le/spec/citation/report.go -- DanglingFinding, Text -->
<!-- source: internal/le/hookruntime/specwip.go -- writeSpecWIP -->
<!-- source: internal/le/hookruntime/specrelocation.go -- relocated, writeRelocation, landedRelocation, judgeRelocation, closedAtHead, relocationBase, committedSpec -->
<!-- source: internal/le/hookruntime/writeedit.go -- writeLineCitation, writeDesignEvidence -->
<!-- source: internal/le/hookruntime/specdoors.go -- writeSpecDoorsRead -->
<!-- source: internal/le/hookruntime/specmechanisms.go -- writeSpecMechanisms -->
<!-- source: internal/le/hookruntime/specready.go -- writeSpecReady -->
<!-- source: internal/le/hookruntime/lifecycle.go -- hookValidateSpec -->
<!-- source: internal/le/commit/specmechanisms.go -- specTextUnedited, specFiled, specClosed -->


## Committed release roadmap

`./le spec roadmap list [revision <ref>]` reads a committed Git tree. The default
is `HEAD`, resolved once to a full commit ID. JSON, YAML, and table pipes expose
the same typed snapshot, including its input digest and diagnostics.
`./le spec status` continues to describe the filesystem inventory.
<!-- source: internal/le/spec/roadmap/roadmap.go -- Collect -->

Revision resolution and length-framed blob batches use
`internal/le/repo/objects`. Each reader retains the resolved commit while
selecting its object IDs; neither revision resolution nor blob reads open
working-tree source files. Missing objects, a non-blob source object, or malformed
batch framing refuse the read rather than producing a partial inventory.
`Read` holds its whole batch in memory. Every buffered git read runs under its
caller's context and a five-minute guard against a hung git, never a budget a
loaded machine exceeds; a read its context stopped answers `ErrStopped`, which
says how long it ran and to run it again when the machine is less loaded, and
never advises repairing the repository. `Stream` reads
a larger set, such as every blob of the history, through one streaming
`git cat-file --batch`: it hands each blob to its caller in request order, holds
one blob at a time, applies the same header and framing checks, and is bounded
only by its caller's context. `List` answers every non-tree entry of a commit's
or tree's recursive listing, NUL-framed, with its mode, kind, ID and path;
`Entry.Regular` tells a regular file from a symbolic link or a submodule, and
the committed inventory keeps its own filter over that listing. `FirstParents`
answers a commit's first-parent ancestry, oldest first, with each commit's tree
and its author and committer times in UTC, and refuses a shallow repository,
whose history would end early and still read as complete. `FirstParentChanges`
answers, from one NUL-framed `git log`, the first-parent commits between two
retained commit IDs that changed a path under a prefix, oldest first, each
with the paths it added, deleted, modified or changed the type of against its
first parent. Renames are not detected, so a move is a deletion and an
addition, a merge is diffed against its first parent, a shallow repository
refuses, and a malformed record refuses the whole answer.
<!-- source: internal/le/repo/objects/objects.go -- Resolve, Read, Stream, List, Entry.Regular, FirstParents, FirstParentChanges -->
<!-- source: internal/le/repo/inventory/source.go -- sourceObjects -->

`./le spec roadmap update [revision <ref>]` writes the derived, untracked
`plan/release/roadmap.md` with relative source links. Historical updates are labeled.
The derived-artifact freshness check compares the recorded revision with `HEAD`;
a commit therefore requires regeneration. Pending edits appear only after commit.
<!-- source: internal/le/spec/roadmap/register.go -- Update, indexCurrent -->

The release categories (the rows "Work queues and placement" marks required)
include every spec, whatever its lifecycle state.
Post-release categories and proposals are visible but not required for release;
a proposal is not an approved delivery commitment. Rows sort by priority, then
the existing category, status and name order. Dependencies remain visible; this
report is not a dependency scheduler. Missing or invalid metadata stays visible
with diagnostics; duplicate stems and unreadable trees fail. Counts measure
spec work items and do not establish release readiness. The website consumes
this same collector and category declaration without reading the generated index.
<!-- source: internal/le/spec/roadmap/roadmap.go -- Collect, Snapshot -->

<!-- source: internal/le/spec/roadmap/profiles.go -- loadRFCCorpus, place, rfcBlobs -->
<!-- source: internal/le/rfc/roadmapcorpus.go -- readRoadmapCorpus -->
The Profiles column names, for each spec, every use-case profile that requires
a document its `RFC gaps` names (`profiles` in the snapshot): the profiles that
document's summary writes in its `Use cases` row. An `Optional use cases`
listing places nothing, because the column answers which release a spec
serves. The members are the required tier `./le rfc tree profile <name>`
prints, and they are read from the same revision as the specs: `standards/rfc/short/`
and `standards/rfc/profiles/` come out of that commit's objects, never the working tree,
and only when some spec of the revision declares a gap. No RFC text is read,
because a citation adds no member. A gap the revision cannot
place stays visible as a diagnostic: an unknown id or stem, a revision with no
use-case profile, or a corpus that did not load. The parser's `RFC gaps`
warnings reach the same Diagnostics column. A spec with no gaps shows `-`. The reader
registers from the `init()` of `internal/le/rfc`, so the roadmap package
itself does not link the RFC parsers; a binary without it reports every gap
unjudged rather than unplaced. `TestRoadmapProfilesOverRealCorpus` logs what
the whole collection of HEAD costs with the corpus read.

Old committed revisions retain their actual `after`, `immediate` and
`pre-release` classifications and source paths. Old root work is never guessed
to be a current feature. The formerly excluded `to-review` directory stays
outside old roadmap populations, while historical path recognition includes it
for relocation guards and citations. This is explicit historical interpretation,
not a fallback allowing obsolete current placements.
<!-- source: internal/le/spec/path/specpath.go -- HistoricalBucket, HistoricalCategories -->

`./le spec roadmap compare from <ref> to <ref>` returns both pinned snapshots
and their added, removed, moved, and status-changed items. A move can also change
status. Removed links point into the earlier commit. This endpoint comparison
cannot see items added and removed entirely within the interval, and a removal
alone cannot establish delivered behavior. Weekly drafts retain the full revision
IDs as `release-from` and `release-to` before approval; source verification remains
necessary for delivery claims.
<!-- source: internal/le/spec/roadmap/compare.go -- Compare -->

## Spec sets

A related set of specs shares a prefix and a number.

| Part | Example |
|------|---------|
| Naming | `spec-<prefix>-<N>-<name>.md` |
| Umbrella | `spec-utp-0-umbrella.md`, or a parent with no number, `spec-utp.md`, when the set has no `-0-umbrella` |
| Children | `spec-utp-1-event-format.md`, `spec-utp-2-command-format.md` |
| Done path | Removal of the spec after its completed contents are preserved in commit A; journal rows attribute occurrences and are not completion evidence |

One function reads this naming, `GroupSets` in
`internal/le/spec/status/specset.go`. The `Set` column of `./le spec status`,
the `set` field of the roadmap snapshot and the closure detector's umbrella verdict all
take their answer from it, so they cannot disagree about a set.

- **A member's number** is the first token of its stem made only of digits,
  with a token before and after it. The prefix is everything before that token,
  so a prefix may hold a digit inside a token: `spec-bcp194-2-role-policy.md`
  belongs to set `bcp194`. A token such as `1b` is not a number.
- **The umbrella** is the member named exactly `<prefix>-0-umbrella`. A longer
  name after `0`, such as `spec-knowledge-0-umbrella-deferred-x.md`, is a child
  numbered 0, not an umbrella, and neither is a name that merely holds the word
  `umbrella` elsewhere. A set with no `-0-umbrella` takes as its umbrella the
  spec whose whole stem is the prefix: `spec-single-owner-lifecycle.md` beside
  `spec-single-owner-lifecycle-1-plugin-process.md`. Where a `-0-umbrella`
  exists, a number-less file of the same prefix is not a member at all.
- **A set** is a prefix whose files hold a `-0-umbrella`, or a numbered child
  beside a number-less parent or a second numbered child. Only a `-0-umbrella`
  file is a set on its own, because its children may all have closed and it
  still owes its own criteria. A number-less parent is not: `spec-foo.md` is recognised as an
  umbrella only beside a numbered file of its prefix, so once every numbered
  child has closed it is no set. One numbered file with no umbrella and no
  numbered sibling is no set, and its `Set` column reads `-`, so a two-child
  set with no umbrella stops being a set when one child closes. The files
  alone decide membership, so a reader that read the record of closed specs
  and one that did not name the same sets.
- **A closed child** is a numbered stem in the record of closed specs below,
  listed on the set the files already form for its prefix by the same number
  rule. A closed stem never forms a set, so a lone numbered spec does not
  become one because a sibling closed, and a prefix with no file left is no
  set. A closed umbrella is no child, and a stem the population holds again is
  the open file. `GroupSets` takes the record as an argument, and
  `ClosedChildren` answers the children with whether the record was read:
  given the zero record, which is the record not read, it answers not read.
  The inventory, the roadmap and the closure detector pass the zero record
  today; the roadmap always will, because its snapshot is derived from what
  git tracks. The set view below passes the record `LoadClosedSpecs`
  extends to HEAD, and the session-start lines the one `ReadClosedSpecs`
  reads.

The closure detector never raises an umbrella to a high-confidence closure
candidate, because an umbrella's stem matches its children's closure records.
<!-- source: internal/le/spec/status/specset.go -- GroupSets -->
<!-- source: internal/le/spec/status/closure.go -- inspectClosurePopulation -->

### The record of closed specs

A closed spec's file is gone, so which children of a set closed is read from
git history: every first-parent commit reachable from HEAD that removes a spec
is judged by `specpath.ClosedStems`, the rule the commit gate applies (next
section), with that commit's own blobs as the two sides. A move between
buckets, a pure rename and a declared split are not closures. A merge is judged by its diff
against its first parent.

The answer is kept in one file every session of the checkout shares,
`tmp/session/.closed-specs`. A session's own scratch is empty when it starts,
so a record kept there would be walked again by each one.

```
ze-closed-specs 2
commit <the full commit id it was computed at>
stem <stem>
end
```

One `stem` line per closed spec, sorted. The `end` line is the completion
mark: a file whose last line is not exactly `end` is corrupt, never a shorter
list. The header's number is bumped whenever `ClosedStems` or
`HistoricalBucket` changes what counts as a closure, because the record is
keyed by commit and not by rule: a bumped header reads as corrupt and the
record is recomputed. In a shallow clone, whose history stops at its graft,
`LoadClosedSpecs` answers "not computed" with that reason rather than a
record missing the earlier closures. A path git prints quoted (a control
character in the name) is unquoted and judged like any other path, so a spec
whose name holds a tab closes when it is removed. A quoting that cannot be
unquoted is skipped when its text holds no `spec-`, and refuses the walk when
it does. A spec whose stem is empty (`spec-.md`) or holds a line break is
never recorded closed, because its stem cannot be one line of the record:
written, it would make every later read of the record corrupt and every load
walk the whole history again. A carriage return is no line break here, so a
spec whose name holds one closes like any other.

| Reader | What it does |
|--------|--------------|
| `LoadClosedSpecs` | Extends the record from its commit to HEAD, walking only that range, and rewrites it. A record that is absent, corrupt, or computed at a commit that is no ancestor of HEAD (after a rebase, or a commit git no longer holds) is recomputed from the whole history and replaced; none of these fails the caller. Sessions write without a lock: each one publishes a whole file with one rename, so a reader never sees a torn record and the last writer wins |
| `ReadClosedSpecs` | Answers what the file holds and the commit it was computed at, and runs no git, for the session-start summary. An absent or corrupt record answers "not computed" with the reason, never an empty list |
<!-- source: internal/le/spec/status/closed.go -- LoadClosedSpecs, ReadClosedSpecs, closedInHistory -->
<!-- source: internal/le/spec/path/closure.go -- ClosedStems -->

### The state of a set

A set's state is derived, never declared: the umbrella's own Status does not
decide it. `DeriveSets` reads it from the sets `GroupSets` forms, the record of
closed specs, and every claim marker with the session reaper's verdict on its
holder (`ListClaims`, `internal/le/session/claims.go`).

| State | When |
|-------|------|
| idea | No child closed, no member is claimed, and no open child is past `ready` |
| live | The set was started (a child closed, a member is claimed, or an open child is `in-progress`, `verification`, `done` or `blocked`), a child is open, and a live session holds a claim on a member |
| stalled | Started, a child is open, and no live session or running agent holds a claim on any member. A claim whose holder the reaper proved dead holds nothing |
| children closed | No child is open and the record names at least one closed child: the umbrella owes its own criteria and its closure |
| cannot tell | An input could not be judged: the record of closed specs is not computed and nothing else shows the set started, the claims could not be read, a holder's liveness cannot be told (an agent's marker carries no signal of its own), or a claim marker could not be read and may hold the set. The view says which, and what settles it: `./le spec status set list` computes the record and reads the claims, a holder that cannot be judged is waited on, an unreadable marker of a gone session is removed by `./le session clean` |

With the claims not read, a set started only by a claim reads as not started,
so a set whose open children are all `ready` or earlier is an idea. That holds
because a claim moves its spec to `in-progress`; a claim that left a spec
`ready` would break it.

Each set also names the child to run next: the lowest-numbered open child that
no live claim runs and whose `Depends` cell names no open spec. A spec named
there that the population no longer holds has closed, so it is met, and so is
the set's own umbrella, which waits on its children. When every such child
waits and one of them waits on an open spec outside the set, the view names
that spec instead of a child: there is nothing in the set to pick up. A set's
handovers are the tracked files under `plan/handover/` whose name holds the
set's prefix as whole tokens (`2026-11-14-agent-economy.md` for
`agent-economy`), read from the git index.

| Reader | What it reads | What it prints |
|--------|---------------|----------------|
| `./le spec status set list` | `LoadClosedSpecs`, so the record is extended to HEAD, and `ListClaims`, one process-table scan and the reaper's walk of idle session directories | Every set: its state and why, its umbrella, closed and open children, holders with their verdicts, the next child with the `./le spec claim` line that takes it or the spec it waits on, and its handovers |
| `SessionStartSets`, the session-start summary's set lines (`reportSpecSets`, `internal/le/hookruntime/lifecycle.go`) | `ReadClosedSpecs`, the spec files and the git index, and the claims its caller read; it runs no git process. The session-start hook reads the claims with `ListClaims` under a deadline of its own, `sessionStartClaimsBudget` (1 s of the hook's 3.5 s budget), because that scan's cost depends on the host and on the idle session directories | A stalled set with its next child, its claim command and its handover, a set whose children all closed, and a started set whose state cannot be told with what settles it. Claims not read within the deadline, or that could not be read, name every started set with an open child on one line with the reason and `./le spec status set list`, which reads them: such a set is never called stalled or idea. An idea and a live set print nothing there. A record not computed prints "not computed" beside `./le spec status set list`, the command that computes it; otherwise the lines name the commit the record holds |
<!-- source: internal/le/spec/status/setstate.go -- DeriveSets, setState, setNext, SessionStartSets -->
<!-- source: internal/le/spec/status/answer.go -- answerSet -->

## What each closure gate reads

<!-- source: internal/le/spec/status/closure.go -- CheckClosure, closureCompletedNotClosed -->
<!-- source: internal/le/hookruntime/lifecycle.go -- hookStop -->
<!-- source: internal/le/commit/review.go -- closureStem, CheckReview -->

| Gate | Where | What it reads |
|------|-------|---------------|
| Detector | `./le spec status closure list` | Every spec still `in-progress`. High confidence requires a non-umbrella spec and either an exact tracked `plan/learned/NNN-<slug>.md` match, or a committed journal row whose Spec cell equals the stem together with a Review Gate section and no unchecked closure marker. `closure check spec <s>` exits 3 only for that set; weaker learned-summary matches are listed under NEEDS VERIFICATION. These are detector heuristics, not proof that the work is complete |
| Stop-hook block | `hookStop` (the `block-premature-stop` action) | The session's claimed spec. It calls `specstatus.CheckClosure`, and refuses the stop when the report is blocked |
| Review artifact | `checkVerificationGates` at `./le commit create` | The one spec this commit closes, which `closureStem` answers, and its whole change set: the commits tagged `Spec-work: <stem>`, the earlier blocks of this script, and this commit |
| Owed pages | `newsOwedPages` at `./le commit create` | The same change set, and the declarations, website pages and page manifest of the tree the script produces |

`closureStem` reads a REMOVED spec file as the closure, and that removal is the
ONLY signal. Which removal is a closure is `ClosedStems` in
`internal/le/spec/path/closure.go`, the one statement of the rule, which the
record of closed specs applies to history too. The same spec name removed from one release bucket and carried in
another in the same commit is a RELOCATION, not a closure, and `relocatedSpecs`
excludes it. It recognizes historical source locations as well as all current
categories, so old-to-new migration remains relocation. A spec removed under one
stem and added under another in the same commit is a RENAME, not a closure, and
`renamedSpecs` excludes it, but only when the added spec is new (absent from the
parent) and its text equals the removed spec's text at the parent with every
occurrence of the old stem replaced by the new stem, and the pairing is one to
one. Any other edit leaves the removal a closure, because the failure the rule
guards is a real closure passing as a rename.

A spec removed in the same commit that adds two or more new specs, each
declaring that it was split from the removed spec, is a SPLIT, not a closure,
and `splitSpecs` excludes it. The declaration is one row of the new spec's
metadata table, the table `specpath.MetadataSpan` reads, naming the removed
spec by its file name without `.md`, bare or in back quotes:

```
| Split from | `spec-<removed stem>` |
```

Every piece of the split carries the row, the umbrella of a set included. Each
piece must be new (absent from the parent) and neither a relocation's nor a
rename's target, and its row must be its table's only `Split from` row with
one value cell naming one spec. A row further down the file, outside the
metadata table, declares nothing, and neither does a prose mention of the
split. One declaring spec is not enough: a closure that leaves one follow-up
spec naming its origin is still a closure and owes its review, so the failure
the rule guards, a real closure passing as a split, needs two specs that each
declare it. A split removes the spec without its work being done, so it owes
no closure gate: no review artifact, no departure correction and no news. A
split that also changes a command or a setting, and belongs to no other open
spec, owes the news any such commit owes
(`docs/contributing/committing.md`, "What the command refuses").
<!-- source: internal/le/spec/path/closure.go -- splitSpecs, splitDeclaration, SplitFromField -->
<!-- source: internal/le/spec/path/metadata.go -- MetadataSpan, MetadataRowField -->

Preparation records HEAD before
content selection and reads whole files and hunks from immutable snapshots.
Closure review judges the prospective tree: recorded HEAD, earlier script blocks
in order, current snapshots and hunks, then removals
(`docs/contributing/committing.md`, "Committing some hunks of a shared file");
the push derivation reads the commit's parent and the commit, through
the same `closedSpecStem`. One commit closes one spec, and `oneStem` refuses a
second: that refusal is the commit gate's, not the rule's, because history
holds commits that closed several.
<!-- source: internal/le/commit/review.go -- closedSpecStem, oneStem -->
<!-- source: internal/le/spec/path/closure.go -- ClosedStems, relocatedSpecs, renamedSpecs -->
<!-- source: internal/le/commit/owed_answers.go -- commitSides -->


A journal row NEVER makes a commit a closure. A row names the spec a defect was
found under and says nothing about whether that spec is closing, and a defect
too big to fix in the work in hand gets a row, so an ordinary `in-progress`
commit can carry one. Reading rows as closures charged those commits with a review
artifact their spec could not yet produce, and charged a session with other
sessions' specs where a class file is shared. A journal file the
commit changes is still validated whole, by `specjournal.ValidateFile`. A file
with no journal header refuses the commit, and so does any row in it, added or
not, that is not five cells, carries a Date that is not `YYYY-MM-DD`, has a
Spec cell that names no readable stem, or has a Fix cell that starts with
neither `fixed: ` nor `open: `. A `Captured:` line that breaks its grammar,
names what the working tree does not declare, or is the file's second refuses
it too. A row that HEAD does not already hold, in this file or unchanged in
another class file, must also stay within the 600-character cap; the pairing
ignores the Fix marker, so a row whose only change is its marker is held.
<!-- source: internal/le/spec/journal/validate.go -- ValidateFile -->

Commit A of the two-commit closure below, and every commit the spec made
before it, is byte-for-byte an ordinary `in-progress` commit, so none of them
is judged when it is prepared. There is no closed status in the vocabulary
above, since closure IS the removal. Commit B carries that removal, and the
review it owes covers the spec's whole change set, so no spec closes without a
clean independent review of the code it landed. The set is the union of three
populations:

- every commit reachable from HEAD whose message holds the line
  `Spec-work: <stem>` exactly, which `./le commit create` writes from the
  session's claim (`docs/contributing/committing.md`); `git log --grep` only
  narrows the search, so `Spec-work: <stem>-old` and a quoted mention are not
  matched
- every path the earlier blocks of the closure's own script commit, snapshot
  entries and removals both, because commit A has not landed when B is
  prepared; a script that cannot be read refuses the closure, as it does for
  the journal check
- the closure commit's own paths

A commit made before the trailer existed carries none and is not searched for,
and a spec renamed mid-work loses the commits tagged with its old stem. The
result lists the tagged commits it judged (`ReviewResult.Commits`), so a short
list is visible. The script's review re-check names the same files, and the
push discharge of a `Review-owed:` judges the same population read at the
closure commit's tree, through the one producer `SpecWorkPopulation`.
<!-- source: internal/le/commit/review.go -- SpecWorkPopulation, scriptPaths -->
<!-- source: internal/le/commit/prepare.go -- checkVerificationGates -->
<!-- source: internal/le/commit/owed_answers.go -- answerReviewed -->

<!-- source: internal/le/spec/review.go -- recordReview, CheckReview -->
The review gate checks no model: review is legwork, so a reviewer agent runs
on the development tier (`ai/META-DECISIONS.md`, "Delegate to subagents").
The artifact records the model when available; review independence comes from
a fresh reviewer context.

The review gate requires a CLEAN `./le spec review record` artifact covering
every reviewable file of that change set, with matching SHA-256 content pins and
Git modes. Historical paths are read from the prospective tree, not live checkout
files. The generated checker receives the originating artifact and actual proposed
tree on every compare-and-swap attempt, after constructing the tree and before
publication; a changed ambient session cannot substitute its own artifact.
Missing or unreadable Git objects refuse.

The recorder accepts `file <path>`, `hunks <path> <patch-file>`,
`blob <path> <full-object-ID> mode <path> <Git-mode>`, and `remove <path>`.
Blob sources require an explicit mode (`100644`, `100755` or `120000`);
removals pin `DELETED` with mode `0`. Each artifact file row carries the content
pin, mode and exact path; `./le spec review hash file <path>` prints that same row.
For ordinary file sources, Git's regular-file executable mode follows the owner
execute bit. Group or other execute bits alone still pin mode `100644`.
A refusal names uncovered or stale files and the record
verb's usage shape, `./le spec review record spec <stem> ...`, which pins nothing
when pasted.
`review-override <reason>` is the only way past, and it writes a `Review-owed:`
trailer that refuses the push until a clean review, a recorded Review Gate or
the owner's attestation answers it.

Ordinary review recording remains noninteractive. Supplying `owner-authorised
"<owner words>"` issues owner authorization, even below the round cap, so both
stdin and stdout must be terminals. A pipe or an unanswered terminal check
refuses before any review artifact or directory is written. Above the cap, the
existing owner-authorization and rounds-reason requirements still apply.
Reading an already-recorded review requires no terminal.
<!-- source: internal/le/spec/review.go -- recordReview, CheckReview -->

A reviewable file is a Makefile or a file whose suffix names code, a test, a
script, a schema or a template. `IsReviewCode` holds that one list, and both the
recorder's check and the commit gate read it. Markdown is never reviewable, so
the spec and the rest of `plan/` stay unpinned: fixing a review NOTE, filling the
closure sections and adding the learned summary after the clean review leave the
artifact valid, as a NOTE never re-opens a round. A pin a reviewer recorded for a
Markdown file is read by neither check.
<!-- source: internal/le/spec/review.go -- IsReviewCode -->
<!-- source: internal/le/commit/review.go -- judgeReviewCoverage -->

## Which reference form each link gate reads

Closure deletes the spec, so every citation of it has to be repointed first. A
grep limited to `// Design:` finds only one of the three forms.

| Gate | Reads |
|------|-------|
| `./le doc check links` | `// Design:` lines and tracked path citations |
| `./le spec citation` (`internal/le/spec/citation`) | Spec-path citations inside current specs, written from the checkout root or relative to the citing spec, including stale citations of historical locations |
| `internal/le/doc/check.CheckLinks` tracked-citation pass | Every tracked path citation, including a target in any current spec category |

## Work not done

An in-scope item a spec does not do is homed in a spec, an existing one amended
to take it or a new one when none fits, and the source spec's
`Work Not Done` table names that spec by path (`plan/templates/TEMPLATE-CLOSURE.md`).
Nothing is parked in a row. `plan/deferrals/` held that role until 2026-09-05, <!-- doc-links: ignore (the directory was deleted on 2026-09-05 and this sentence is the record of it) -->
and `ai/rationale/unfinished-scope-becomes-a-spec.md` records why it was
deleted: 103 live rows on the last day, 29 of them naming no destination spec
at all, so that work sat in no count and nothing scheduled it.

| Column | Content |
|--------|---------|
| What was not done | The specific item, never a vague category. "Edge cases" is not an item |
| Why | Why this spec did not do it |
| The spec that now owns it | The path of a spec that exists on disk in one of the declared current categories |

The destination is a PATH. "later", "future work", "a follow-up" and "TBD" are
not destinations, and a destination that is prose is a deletion with a polite
name. Reducing scope stays the owner's decision, never the author's
(`ai/rules/completion.md`).

### Choosing the destination

Searched in this order, and a new spec is written only after step 1 comes up
empty. The order holds for every reason a spec might be created: an unfinished
item, a found problem too big for the work in hand, and a new request
(`ai/META-DECISIONS.md`). Each spec is claimed, reviewed and closed on its own,
so amending one that exists is the default and a new file is the exception.

| Order | Action |
|-------|--------|
| 1 | Search the declared categories ("Work queues and placement") and `./le spec status` for a spec that already covers the topic. Prefer a `spec-finish-<subsystem>` or `spec-followup-<subsystem>` umbrella that owns the area |
| 2 | If one exists, amend its scope: add the item to its `## Task` section with an acceptance criterion, and name that spec in the table. A spec fits when it changes the same mechanism; one in `verification` is handed off and is not widened |
| 3 | If none does, write a new spec from `plan/templates/TEMPLATE.md` and name it in the table |

A new spec goes in the bucket the ITEM belongs to, which is not always the
bucket the source spec sits in (`plan/README.md`). An item a first-release
operator meets as a bug goes to `plan/release/fixes/`, however small it looked
from inside the source spec.

Name it `plan/<bucket>/spec-<source>-<subtask>.md`: the source stem without its
`spec-` prefix, then a short kebab-case name for the item. Create it from
`plan/templates/TEMPLATE.md` with `Status | skeleton`, fill only the `## Task` section
with the item and any constraint already known, and name the source spec there
so the provenance survives. A skeleton is captured intent, not a designed spec.
It moves to `design` when somebody picks it up.

### What this table does not carry

| Situation | Where it goes |
|-----------|---------------|
| A small defect the work in hand does not depend on | Fix it in the work in hand, in a commit of its own, and widen this spec's scope to carry it: name the fix in `## Task` and add an acceptance criterion. Small means its fix needs no design or open-ended investigation of its own (`ai/rules/completion.md`) |
| A defect too big for that | One row in `plan/journal/<class>.md`, listed in the owned journal rows table of the spec that will fix it, found in the order above, then close the work in hand (`ai/rules/completion.md`) |
| A defect that BLOCKS the goal this work exists to achieve | Fix it now. It is neither a row nor a spec |
| A failure nobody could reproduce | One shard in `plan/known-failures/`, carrying the reproduction attempt and the next step |
| Work that was never in scope | Nothing. This spec does not record it |
| A choice between two valid approaches | Nothing |

Before writing "not done, requires X", grep for X. If it exists, implement it.
If it is genuinely absent, name the specific missing thing and where it would be
added.

## The executive summary report

Presented when all the work is complete. The sections are a checklist of what to
cover, never a quota to fill: a section with nothing to report says `None` on one
line, and the whole report stays under about 15 lines.

```
## Executive Summary

**Objective:** [1-2 sentences: what the work aimed to achieve, as understood]

**Changes:**
| File | What changed | Why |
|------|-------------|-----|
| path/file.go | Added X, modified Y | To achieve Z |

**Design decisions:**
- [Decision and reasoning, or "None, all choices were explicit"]

**Deviations:** [From the spec, or "None"]

**Not done:** [Scope boundaries, deferred items, or "N/A"]

**Risks & observations:**
- [Anything noteworthy for future sessions]

**Verification:** [Command run and its result]
```

| Section | Purpose |
|---------|---------|
| Objective | Confirms alignment. If the goal was misunderstood, this is the last chance before it becomes a commit |
| Changes | Per file, with the WHY. `git diff --stat` says "planning.md +8 -5", which is useless; "added the modularity check as step 3" is actionable |
| Design decisions | Choices made during implementation that nobody dictated. The reader should know what was decided for them |
| Deviations | What differed from the spec, and why |
| Not done | The explicit scope boundary, so nothing related is assumed handled |
| Risks & observations | What might bite later. Copy the spec's surviving R-N rows forward rather than inventing this at the end |
| Verification | What ran and what passed: actual output or named tests, not "verify passes" |

## The session handoff

The automatic recovery snapshot is not an ownership ledger. Its Uncommitted and
Staged paths come from the whole checkout, so it labels them
`Shared-checkout changes (session attribution unavailable)`. That label is part
of the snapshot grammar: rotating recovery snapshots keeps the latest three
with their labels and preserves separately authored handoff blocks. A
`## Session:` heading opens a snapshot only at a block start (the top of the
file or after a column-zero `---` separator) or after another snapshot, so a
handoff that quotes the heading in its body is kept whole. A `# Session State`
title further down than the first line is authored text too. Inside a Markdown
code fence (at most three spaces of indentation, three or more backticks or
tildes, closed by a run of the same character at least as long) every line is
quoted: a fenced heading or separator neither opens a snapshot, takes a
retention slot, nor splits the handoff. Each column-zero `---` ends the block
before it, so rotation writes one separator between blocks and never adds
another.
<!-- source: internal/le/session/summary.go -- endSummary, snapshotText, snapshotGrammar, preserveState, snapshotBoundary, nextBlockStart, fenceMarker, closesFence -->


A handoff leads with its rationale so the owner can catch a misaligned handoff
BEFORE the next session applies the edits. Each rationale bullet names a
DECISION, not a fact, and ties to one or more edits below it.

```
RATIONALE (verify this matches what we agreed):
- Decision 1: [what and why] -> EDIT N
- Decision 2: [what and why] -> EDIT N
- Anything still open or assumed: [list]

If any bullet is wrong, STOP and fix the handoff before applying edits.

FILES ALREADY HANDLED (do not re-read): [list]

EDIT 1: [file, with its line range]
- Delete or replace: [exact old text -> new text]

THEN: [test command with a timeout]
```

| Include | Exclude |
|---------|---------|
| The rationale: what was agreed and why, in 3 to 6 bullets | Re-derivation of background research |
| The design decisions the edits encode | File summaries unrelated to the edits |
| A file path and line range per edit | Speculative future work |
| Old text to new text, copy-pasteable | Restatement of the codebase |
| The "do not re-read these" list | |
| The final verification command | |

A handoff that has to survive the chat, for multi-session work or work picked up
days later, is written to `plan/handover/YYYY-MM-DD-<slug>.md` with the same template.
Name it for the spec's stem or its set's prefix: `./le commit create` then
refuses to remove it while that spec, or a child of that set, is still open
(`docs/contributing/committing.md`, `handoverRefusal`).

## Journal rows

`plan/journal/README.md` owns the row format. One row per occurrence, and the
row count is the recurrence. Every open row is listed in the owned journal rows
table of the spec that will fix it, and `./le commit create` refuses a commit
that adds or changes an open row no spec lists (`plan/journal/README.md`,
"Owned rows").

## Creating a spec

Start from `plan/templates/TEMPLATE.md`: read it, copy its full content, fill the relevant
sections and leave the rest as `(fill during design)`. Writing a spec from memory
loses required section headers, which `hookValidateSpec` then rejects.

The closure half of the lifecycle lives in a second template,
`plan/templates/TEMPLATE-CLOSURE.md`, appended by `/ze-close` at step 1. Do not copy the
closure sections into a new spec. Measured across 161 specs, sections copied at
creation but used only at closure arrived at closure untouched in 65-75% of
in-progress specs, while sections authors added when they needed them were
untouched in 0%. Distance from use is what empties a section.

Placeholders belong to `skeleton` alone. From `design` onward the placeholder
guards in `internal/le/hookruntime/lifecycle.go` block the write, because the
status is a claim that those sections are written.

An `in-progress` claim admits source edits through `writeSpecStatus`; it does
not prove that a test ran or that an observed red preceded the implementation.
Those remain the test-first workflow's evidence obligations. Likewise,
`postDeferral` reports deferral wording after a write but cannot refuse a
commit. `hookStop` warns about missing delegation and blocks an
implemented-but-unclosed claim; it does not judge the last message's prose.
<!-- source: internal/le/hookruntime/writeedit.go -- writeSpecStatus -->
<!-- source: internal/le/hookruntime/postwrite.go -- postDeferral -->
<!-- source: internal/le/hookruntime/lifecycle.go -- hookStop -->

A design starts from the mechanisms Ze already has, so a spec whose Status is
`design`, `ready`, `in-progress` or `verification` carries a
`## Existing Mechanisms` section between `## Current Behavior` and
`## Data Flow`. Its table holds one row per existing mechanism that already
does part of the job: the mechanism, where it lives, what it does today, and
whether the spec extends it, replaces it, or does not apply it, with the
reason. The pre-write hook `writeSpecMechanisms` refuses an edit whose result
lacks a data row (the template's bracketed placeholder row does not count),
and `./le commit create` refuses a commit carrying such a spec. Both judge
only a spec whose text changes: a spec nobody edits is never judged, and one
carried unchanged, renamed or moved between buckets passes, so a spec written
before the rule owes the section the next time it is edited. A move may
rewrite the two re-filing rows and the paths of moved specs and still pass,
at the hook and at the commit ("Moving a spec between queues"). A `skeleton`,
`blocked`, `deferred` or `done` spec owes none.
Both consumers obtain the declared Status through `MetadataStatus`, so compact
rows such as `|Status|ready|` have the same mechanisms obligation as spaced
rows. They share the existing gated-status population and section/data-row
judgment. Before the commit consumer asks that narrow section predicate, it
validates the edited carried text with `MetadataStatus`: a missing metadata
header or ambiguous Status refuses with the canonical metadata error, even
when an Existing Mechanisms row is present. Unchanged carried text remains
outside this admission check.
<!-- source: internal/le/spec/mechanisms/specmechanisms.go -- Problem -->
<!-- source: internal/le/hookruntime/specmechanisms.go -- writeSpecMechanisms -->
<!-- source: internal/le/commit/specmechanisms.go -- specMechanismsRefusal -->

New WIP is admitted only by `./le spec claim <spec-file>`. Its claim lock covers
the inventory check and publication of the `ready` to `in-progress` transition.
Before a Write, Edit or MultiEdit adds an `in-progress` spec, `writeSpecWIP`
replays the proposal and `CheckWIPTransition` refuses it with the exact native
claim command. A preflight cannot reserve capacity for an external tool's later
write. Edits to an already active spec and edits that admit no new WIP remain
allowed; a refused native claim names the cap and the work to close first.
<!-- source: internal/le/hookruntime/specwip.go -- writeSpecWIP -->
<!-- source: internal/le/spec/session.go -- CheckWIPTransition -->

Lifecycle permission comes from one declared Status in a metadata table with
the `Field`/`Value` header. `MetadataStatus` shares the inventory's
whitespace-flexible table grammar; a missing header, duplicate Status or unknown
value is an error, not a non-transition. Direct admission, post-write validation,
claimed-source editing and skeleton exemptions use this same reader. A malformed
old spec cannot establish an already-active exemption; it may be repaired to a
valid non-active status before the native claim command starts its work.
<!-- source: internal/le/spec/status/specstatus.go -- MetadataStatus, metaRows -->

A design's source-read backstop retains the union of existing producer subjects
in the selected file and the proposed edit, from Current Behavior and, in a
spec written before `## Subsystems changed` replaced them, Files to Modify
and Files to Create. Replacement prose cannot erase the selected
producer's obligation before that edit lands. Unreadable Current Behavior/Files
to Modify source refuses, and so does a missing one, unless the last commit in
git history that touched the path deleted it: a spec whose own work removed a
producer it names has nothing left to read, while a path git never held still
refuses. A genuinely absent path the proposed text lists under Files to Create
is new, there and wherever else the spec cites it, so a Current Behavior line
naming the file the spec will create owes nothing (`createdPaths`). A missing path is
judged only where the proposed text still cites it: an edit that drops or
corrects a stale citation in the selected file has nothing to read, so the
repair is never refused by the citation it repairs, while a missing path the
edit keeps or adds meets the rule above. A name whose first
segment is no top-level directory of the checkout, such as
`reactor/filter_format.go`, is package-relative shorthand and is matched as a
path suffix against the files git tracks (`trackedSuffixMatches`): one match is
the producer to read, no match leaves nothing to read (the file was deleted or
the name is no path), and several matches refuse, naming each, until the spec
writes the full path. Ambiguity is judged only where the proposed text cites
the name, as a missing path is: an ambiguous name in the selected file names no
producer, so the edit that replaces it with the full path or drops it is never
refused by it. A name the edit adds, or writes on a line it changes, refuses.
A name the edit keeps refuses even on a line the edit does not touch, because
accepting it would let the spec go on citing a producer nobody reads, unless
the edit removes a line that cited an ambiguous name: that edit repairs one
citation, so a spec citing several ambiguous names is repaired one edit at a
time, and the edit that writes the full path is the way out
(`changedLines`). A name that starts at a top-level directory keeps the
rule above. A name under a regular file of the checkout, such as the GitHub
check name `ze/release-evidence-v1` under the root-level `ze` launcher, names
nothing that can exist, so its failed resolution (ENOTDIR) is judged as
written (`checkoutRelativeBelowFile`): a name that is no source kind names no
producer, a source name whose first segment is no top-level directory is
package-relative shorthand, and a source name under a top-level directory, or
one that climbs out of the checkout, still refuses. Each
section is the one its own heading opens: a line that starts with
`## Current Behavior`, `## Files to Modify` or `## Files to Create`, up to the
next heading of that level. A deeper `### Current Behavior` under a historical
record, or prose that quotes a heading, opens no section (`markdownSection`).
Source identities are normalized checkout-relative paths with
symlinks resolved; a source outside this checkout cannot supply evidence.
The checkout is the one the design lies in, and the one each read source
lies in: the nearest directory above the file that is the session's root or a
git checkout of Ze (`gatedCheckout`). A spec in a worktree under
`.claude/worktrees/<name>/`, or in one elsewhere on the disk, owes reads of
that worktree's producers, and the refusal names each by its path from the
session's root (`.claude/worktrees/<name>/internal/...`). A read records the
checkout it lies in (`sourceReadMarker`), so a read of the main checkout's copy
of a path never counts for a worktree's design, nor the reverse: the branch
may hold other source under the same path. The markers stay in the session
root's `tmp/session`. The same checkout decides the Existing Mechanisms gate
(`writeSpecMechanisms`) and the WIP gate (`writeSpecWIP`), so a worktree spec
is judged by both rather than skipped.
<!-- source: internal/le/hookruntime/readgate.go -- gatedCheckout -->
<!-- source: internal/le/hookruntime/designevidence.go -- sourceReadMarker, inCheckout -->
<!-- source: internal/le/hookruntime/specmechanisms.go -- writeSpecMechanisms -->
<!-- source: internal/le/hookruntime/specwip.go -- writeSpecWIP -->

Source-kind and test-only exemptions use that resolved identity, not the
reference's spelling. A test-named or unsupported-extension link to production
still owes its target's current read. Genuine canonical test/non-source
subjects remain exempt; a lookup or confinement failure establishes no
exemption, with one exception: a name whose confinement check fails and that
resolves to a directory outside the checkout is no producer
(`resolvesToDirectory`), so evidence prose naming `cache/go-cache` refuses no
edit. A directory inside the checkout passes the confinement check and is then
skipped as no source kind, unless its name carries a source extension (a
directory named `x.go` refuses as not a regular file). A file or a missing
path outside still refuses.

The native Read PostToolUse result supplies the observed text and its returned
line range. The existing per-context marker records that range's digest,
1-based source bounds, total line count and tool identity, never a digest of a
later filesystem read. Native offset 0 labels the first source line and is
normalized to source line 1. At the design gate, the same canonical checkout
path must still contain matching normalized UTF-8 text in those bounds with the
same total line count. A changed observed range or line count invalidates it.
Ranged or token-capped reads establish only complete returned lines, never an
unreturned whole-file version; changes outside that range are not proved or
judged. Missing or unusable result metadata, a partial last line that cannot be
matched, and location-only LSP results grant no source freshness. Read the
producer through a native Read that returns its source text and bounds.
Subjectless drafts still owe one usable current source read. The backstop does
not prove understanding or population completeness.
<!-- source: internal/le/hookruntime/designevidence.go -- recordSourceRead, designSubjects, createdPaths, changedLines, checkoutRelativeBelowFile, deletedInHistory, rootAnchored, trackedSuffixMatches, resolvesToDirectory, currentSourceReads, designEvidenceProblem -->
<!-- source: internal/le/hookruntime/lifecycle.go -- markdownSection -->

The design admission judgment runs in the harness model through `/ze-spec`
DESIGN, `/ze-design` and `/ze-review-spec`. It requires positive observable
behavior and an explicit reason for what remains permitted. An absence-only AC
does not cover useful output if dropping every input would satisfy it. For
each changed wire, the model compares the census with actual writer/reader
source searches across Go, shell, Python and other carriers, including unchanged
sites and embedded scripts. Each missing known writer or reader requires
REWORK independently; the declared subsystems and the first files opened are
not the population. The template records search scope, terms, a known source control
and each site's migration or preservation disposition.
<!-- source: ai/skills/ze-spec.md -- Design admission judgment -->
<!-- source: ai/skills/ze-design.md -- Step 1: Load Context -->
<!-- source: ai/skills/ze-review-spec.md -- Validate requirements -->
<!-- source: plan/templates/TEMPLATE.md -- Changed-Wire Census and Acceptance Criteria -->

This semantic judgment is not native CLI automation. Unsupported source
evidence, an unavailable model or an unusable verdict is UNJUDGEABLE and refuses
acceptance, not proof of coverage. The source-read hook binds current source
bytes but does not prove understanding or census completeness; `le spec review`
records and checks review artifacts rather than running the model judgment.
The native check judges only the floor of that semantic judgment, the shape
the spec states about itself, described below.
<!-- source: ai/skills/ze-spec.md -- Design admission judgment -->
<!-- source: internal/le/hookruntime/designevidence.go -- designEvidenceProblem -->
<!-- source: internal/le/spec/actions.go -- ReviewArea -->

A spec written from the current template owes a native structural judgment of
its census and criteria too. The pre-write hook `writeSpecMechanisms` and
`./le commit create` apply it through the same `Problem` predicate, over the
same edited specs and the same `design`, `ready`, `in-progress` and
`verification` statuses as the Existing Mechanisms rule. The current template
is recognized by its own structures: a `### Changed-Wire Census` heading, or an
Acceptance Criteria table whose header carries a `Permitted Survivors and Why`
column. A spec that carries either owes both, so a spec that drops one cannot
escape the other. A spec written before the template carried them holds
neither, and its verdict is unchanged.

| Section | Refused |
|---------|---------|
| `### Changed-Wire Census` | The section is missing. Or it holds no data row and states no reason (any prose other than the unfilled `**Search evidence:**` prompt). Or it has rows but no filled `**Search evidence:**` line. Or a row names no wire, no `writer` or `reader` in its Role cell, or no carrier. Or a wire has no writer row or no reader row. A Wire cell of `same` continues the wire of the row above |
| `## Acceptance Criteria` | No row sits under the `Permitted Survivors` header. Or a row's Expected Behavior is empty or a bracketed prompt. Or every outcome clause of that cell carries a negation (`no`, `not`, `never`, `nothing`, `none`, `without`, a `n't` contraction). Or a row's Permitted Survivors and Why cell is empty, a dash or a prompt |

Every wire has two ends, so a census that names a wire and leaves out the only
row for one end has left out a speaker it knows of, whether that speaker is Go,
shell or Python. A census copied from the edit set usually lists one end
only, and is refused that way. A wire whose reader is outside the repository,
such as a protocol peer or a third-party plugin, still owes that reader row.
The check cannot see a speaker the census never mentions, such as a second
reader of a wire that already has one: that remains the harness-model
judgment's job.

The criteria judgment splits the Expected Behavior cell into clauses at
punctuation and at `and`, `but` and condition words. It skips a clause opened
by a condition (`when`, `if`, `unless`, `until`, ...), because that clause says
when the outcome holds rather than what it is. One clause with no negation is
the positive observable, so `the route is installed, and no withdrawal is sent`
and `returns an error when no peer matches` pass. `never panics when the input
is short` is refused.
<!-- source: internal/le/spec/mechanisms/specmechanisms.go -- Problem, currentTemplate -->
<!-- source: internal/le/spec/mechanisms/census.go -- censusProblem, censusWires -->
<!-- source: internal/le/spec/mechanisms/criteria.go -- criteriaProblem, absenceOnly -->
<!-- source: internal/le/spec/one_off_proof_test.go -- TestWireCensusIncludesNonGoSpeakers, TestCriteriaNamePositiveBehavior -->

The manual harness-model regression inputs live in
`internal/le/spec/testdata/design-admission.json`. For each frozen model input,
add the current canonical design instructions and send the fixture's reviewer
instruction to a fresh independent model context. Keep expected verdicts,
previous results and case transformation descriptions out of that payload.
Compare each returned verdict and source-supported finding with the separate
assertions only after the result arrives. The cases omit the Go writer, shell
reader, Python reader or survivor rationale independently, and retain corrected
and unavailable-source controls. Keep prompt bytes, payloads, model identities
and actual decisions in the spec's evidence record. If the model cannot answer,
record UNJUDGEABLE and refuse acceptance. This is a probabilistic manual
regression, not a deterministic CI check or a native model command.
<!-- source: internal/le/spec/testdata/design-admission.json -- protocol and frozen-model-inputs -->

A non-skeleton spec changing runtime source under `internal/component/`,
`internal/core/`, `internal/plugins/`, `pkg/` or `cmd/ze/` names a native
functional proof under `test/`: `.ci`, `.et` or `.wb`. The validator derives
that demand from the directories of `## Subsystems changed` (from Files to
Modify and Files to Create, in an older spec), not from a helper's test name. A test-only or tooling-only change does not create a daemon-path
obligation; a helper-only unit test does not discharge one.
<!-- source: internal/le/hookruntime/specproof.go -- daemonProofProblem -->



The Goal Gates name the targeted tests for what changed: the scoped package
tests, the component groups and functional suites the change reaches, run in
the main checkout by the main thread. No agent runs any `./le verify` command, `./le verify
changed` included: GitHub CI verifies the pushed commit. The full verification
(`./le verify current`) is Thomas's release check, and the terminal gate
refuses it from an agent. The general checklist check asks that a spec name
how its work is tested: it refuses a spec
that holds no `./le test` or `./le verify` command, and any one of them answers.
<!-- source: internal/le/hookruntime/lifecycle.go -- validateSpecText -->

### Risks and assumptions

Every spec carries a `## Risks & Assumptions` section, written during research
and design and kept live through implementation. A concern raised in a `/ze-spec`
gate is written into these tables; gate conversation does not survive the session.

| Table | Captures | Lifecycle |
|-------|----------|-----------|
| Assumptions (A-N) | Beliefs the design depends on, with Basis and a validation method | `unvalidated` to `confirmed` or `broken`. Validate the cheap ones during the `/ze-implement` audit, before coding |
| Risks (R-N) | Failure modes that exist even if the assumptions hold, with an early signal and a mitigation | Reviewed at each phase. A surviving risk copies forward to the Executive Summary, and to the journal row when one is owed |

An assumption with no validation method is a guess: name the test, the grep, or
the user confirmation that would settle it. A `broken` assumption earns a
Deviations entry, and if it invalidates the approved design the work stops and
goes back to the user. No assumption is still `unvalidated` at Pre-Commit
Verification.

## Spec triage

Before working a backlog spec, decide what it is: a defect in the shipped
product, a gap in the evidence that the product is correct, or an improvement.
Only the first two can hold a release. Derive the verdict from the TREE, never
from the spec's own Task or Status: a spec states what its author believed on one
day, and a backlog accumulates specs whose defect another change already fixed. A
spec judged an improvement leaves the release backlog, and a spec whose subject no
longer exists is raised for deletion rather than filed.

## The completion checklist

Once the tests pass, these finish in order, and none is skipped: documentation
updates, the env-var registration check for any new YANG leaf under
`environment/`, the dead-code and file-modularity review of every changed `.go`,
the implementation audit, the Pre-Commit Verification section re-derived from the
spec, the critical review, the spec's own Implementation Summary and Deviations,
any lesson routed to its governing surface and any journal rows owed by the
work, the targeted tests named in the Goal Gates, and the executive summary.
No `./le verify` run follows the closing commit: GitHub CI verifies the pushed
commit, and the full verification is Thomas's release check, not a closing
step. Closure alone requires no lesson artifact.

Pre-Commit Verification does not trust the audit. Re-read the spec from scratch,
list every file the change set adds, give every acceptance criterion fresh
evidence, read every `.ci` file to confirm it tests the claimed path, and drive
every assumption to `confirmed` or `broken` with evidence.

A spec describing work that is ALREADY implemented runs this checklist
immediately and uses the same two-commit closure below. Commit A preserves the
completed spec and any remaining changes; commit B removes it. A spec for work
that is already done is never left in `plan/`.

## The implementation audit

Extract every requirement from the spec (task items, AC-N assertions, TDD tests,
declared subsystems), give each one a status, and fill the audit table from
`plan/templates/TEMPLATE-CLOSURE.md`.

| Status | What it owes |
|--------|--------------|
| Done | The file and the symbol |
| Partial | What is missing, and the user's answer |
| Skipped | Why, and the user's answer |
| Changed | The deviation. No approval is needed when it is an improvement |

For each acceptance criterion, quote its expected behavior from the AC table,
then name the test and its assertion. The assertion verifies the BEHAVIOR, never
only the mechanism.

Then re-verify every item independently, in the spec's own Pre-Commit
Verification section, with fresh evidence:

| Table | What to verify | How |
|-------|---------------|-----|
| Files Exist | Every file the change set adds | `ls -la <path>`, paste the output |
| AC Verified | Every AC-N | grep, test output, or `ls`, never a copy from the audit |
| Wiring Verified | Every wiring test row | Read the `.ci` file, confirm it tests the claimed path |
| Assumptions Resolved | Every A-N | `confirmed` or `broken` with evidence |
| Documentation Verified | Every Yes/No in the documentation checklist | The edited claim checked against source, or the grep proving no update was needed |

| Claim | Acceptable evidence |
|-------|--------------------|
| Feature works | Test name and output |
| Feature is wired in | A wiring test that exercises the entry-to-feature path |
| AC-N done (wiring) | A functional test name exercising the full path |
| AC-N done (logic) | A unit test name and file whose assertion matches the AC text |
| AC-N done (behavior) | A test that asserts the AC's expected behavior directly |

Every table needs at least one evidence row. `pre_commit_verification_gaps`
(`internal/le/commit`) checks them one at a time and names the empty ones on the
closure commit. Each table is a separate obligation.

## Proving a feature is reachable

A wiring test proves the feature is reachable from its intended entry point:
config, CLI, event dispatch, or plugin launch. For a user-facing feature it is a
`.ci` functional test in `test/`, never a Go unit test. Wiring is the FIRST
implementation step: the spec's `## Wiring Test` table names every entry point
before implementation starts, `/ze-implement` step 4 creates the entry-point
skeleton and a failing wiring test, and `/ze-review` step 1 checks wiring before
any other analysis.

For a non-skeleton spec, a source change outside the explicit tooling and test
population must name a functional proof file under `test/` (`.ci`, `.et` or
`.wb`). New source roots owe proof too: `internal/exabgp/` is runtime just as
`internal/component/` is. The nonproduction roots come from the architecture
gate's `DisableableNonProdPrefixes`; `internal/le/`, the `test/` tree,
`.claude/`, `.agents/`, `_test.go` files and exact `testdata` path segments are
also exempt, and so are the public website's sources (`website/`) and the
browser router lab (`third_party/unkernel/`), which never ship in the daemon.
Every other `third_party/` tree is still judged, because some of them feed the
daemon or the appliance.
These classifications use canonical checkout-relative identities, resolving
symlinks through the nearest existing ancestor even for planned files. A raw
tooling or test prefix cannot exempt a runtime target or turn an aliased
non-test file into functional proof. An unresolvable or outside identity refuses,
except a changed name under a regular file of the checkout, such as
`ze/release-evidence-v1` under the `ze` launcher, which cannot exist and is
classified by its spelling (`checkoutRelativeBelowFile`): a name that is no
source kind owes no proof, and a source name owes it like any other root path.
Every name is judged from the checkout root, so package-relative shorthand such
as `bgp/run.go` is read as a root path and owes proof. The refusal names each
path it judged as daemon code, as the spec wrote it, and gives both fixes: the
functional test reference, or the full path of a file outside the daemon
(`daemonProofRefusal`).
`daemonProofProblem` is shared by the proposed-content pre-write check and
post-write validation for Write, Edit and MultiEdit. A named test is a proof
plan, not evidence that the entry point was exercised.
<!-- source: internal/le/hookruntime/specproof.go -- daemonProofProblem, daemonProofExempt, daemonProofRefusal -->
<!-- source: internal/le/hookruntime/designevidence.go -- checkoutRelativeBelowFile -->
<!-- source: internal/le/arch/tier/gates.go -- DisableableNonProdPrefixes -->
<!-- source: internal/le/hookruntime/readgate.go -- checkoutRelative, resolveEvidencePath -->

| New code in | Must be called from |
|-------------|---------------------|
| `internal/component/host/` | `cmd/ze/hub/main.go`, `loader_create.go`, `internal/component/cmd/show/system.go`, or `web/page_system.go` |
| `internal/component/config/system/` | `cmd/ze/hub/main.go`, at startup and at reload |
| A new metrics registration | The `loader_create.go` telemetry block |
| A new report bus emission | Verified through `show warnings` and `show errors` |

| Feature type | Required test | Where its `.ci` test lives |
|--------------|---------------|----------------------------|
| Config option | The option affects runtime behavior | `test/parse/` |
| CLI flag or subcommand | The flag changes program behavior | `test/parse/` or `test/ui/` |
| API or RPC | The caller reaches the handler through the real transport | `test/plugin/` |
| Plugin capability | The engine dispatches to the plugin | `test/plugin/` |
| Event or hook | The event fires and the subscriber receives it | `test/plugin/` |
| Wire encoding | Config with a route, verified hex output | `test/encode/` |
| Wire decoding | Hex input, verified JSON output | `test/decode/` |
| YANG config leaf | The env var is registered and appears in `ze env registered` | `test/parse/` |
| Injectable interface | A fake is injected and the component uses it | Per the consuming surface |

Before modifying a handler, a dispatcher, or a protocol step, grep for ALL of its
implementations: Ze has several code paths for one protocol step, and finding *a*
handler is not finding *the* handler the consumer calls. List every
implementation, trace which one each consumer reaches, and change that one.

## Closing a spec

Closure follows implementation (`in-progress`, or `verification` after a
handoff), a clean Review Gate, and the two commits below. Route any lesson to
the surface that governs it under `ai/rules/planning.md`; use a problem-class
journal row only when no surface governs that lesson yet. A closure without a
lesson creates no lesson artifact. Defect-recording obligations still apply.
A completed spec left in `plan/` is counted as open work by every later session.

It takes TWO commits from ONE `./le commit create` script. The spec is edited
throughout implementation, and those edits are design history that a deletion
destroys.

| Commit | Carries |
|--------|---------|
| A | All code, tests, docs and the spec file itself with every implementation edit, plus any journal rows owed by the work, plus the news fragment `website/changes/fragments/<stem>.md` when operators see the change |
| B | `remove <the spec's path in its bucket>`, plus `no-news "<reason>"` when commit A carries no fragment |

Every closure says whether operators see a change. `./le commit create`
refuses commit B unless the prospective tree holds a valid
`website/changes/fragments/<stem>.md` that this spec's work, this script or, for
a child spec, a commit under its umbrella wrote, or the commit carries `no-news "<reason>"`, which becomes a `No-news:`
trailer. The reason names each YANG module and Go package whose settings or
commands the spec's work changed, and one that leaves a name out is refused with
the names. Carrying both a fragment and a reason is refused. A fragment also
answers for each published page that describes the change and that the work left
alone: `checked` names the ones somebody read and found still right, and commit B
prints `site=`, `pages=`, and `wiki=` summaries for the reviewer. A fragment's presence is never read as
proof that a spec closed: closure is still the removed spec. The fragment
format is `website/changes/fragments/README.md`, and the refusal is in
`docs/contributing/committing.md`.
<!-- source: internal/le/commit/newsfragment.go -- newsFragmentRefusal -->
<!-- source: internal/le/commit/newssurface.go -- newsClosureReasonProblem -->
<!-- source: internal/le/commit/newsowed.go -- newsOwedPages -->
<!-- source: internal/le/commit/newsreport.go -- newsClosureReports -->

Forcing the deletion of a spec that was never committed discards the uncommitted
edits silently. Commit the spec first, always.

Before commit B, grep the WHOLE PATH the spec sits at, its bucket directory
included, across the tree, not the `// Design:` prefix, and repoint every hit
inside commit A: an `ai/rules/` file, a `docs/architecture/` page, or one of
`plan/learned/DESIGN-HISTORY.md`, `plan/learned/HOOK-FRICTION.md`,
`plan/learned/RECURRING-PATTERNS.md`. Then re-read what the substitution
produced. A bulk repoint turns a sentence ABOUT the spec into a sentence about its destination, and some of those become false: a
rule page does not "own rows", is not "active", has no "phase 2b", and is not
somewhere work can be "implemented inside". Grep the new path next to `that spec`,
`this spec`, `owns`, `active` and `Depends`, and rewrite what reads wrong. Naming
the spec WITHOUT its `plan/` path keeps a true sentence about a file that is gone,
because the citation gate matches the path rather than the name.

A spec-to-spec citation has three repairs and the baseline is the last of them:
repoint it at the durable document that replaced the spec, restate the fact
inline, or add the stem to `plan/.citation-baseline` when the citation is a
historical record of the closed spec. All three ride on commit A. A citation with
a live source is repointed or restated; the baseline never absorbs it.
`./le spec citation` passes after the repair.

### What closure owes the Work Not Done table

Closure deletes the spec, so a citation of it survives in files the spec cannot
update, and no gate reads those citations.

| Direction | What closure does |
|-----------|-------------------|
| This spec's own **Work Not Done** table | Every row names a spec that exists on disk. Write any missing one inside commit A, in the bucket the item belongs to, and add `file <that path>` to the same commit |
| A row in a LIVE spec naming THIS spec as the owner of an item | The item landed with this spec, or it did not. If it landed, delete the row. If it did not, repoint the row at the spec that owns the item now, inside commit A |
| An item this spec sourced, homed at another spec | Nothing. That spec is open, counted, and outlives this closure |

Writing the destination spec is not finishing the item, and the spec keeps the
work visible until it lands. The count is the whole point: a spec is counted by
`./le spec status`, by the WIP cap and by the release buckets, and a sentence in
a closed spec is counted by nothing.
