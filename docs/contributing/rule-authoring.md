# Authoring an Agent Rule

Agent rules live in `ai/rules/`. An agent READS `ai/rules/<rule>.md`. An author
EDITS the point files that generate it. This page is the author's walk-through.
The obligations are in `ai/rules/rule-format.md`, which is short on purpose.

## The layout

One rule is one directory, and inside it one directory per `##` section. The
depth is fixed at two, so a point id is always `<rule>/<section>/<slug>`.

| Path | Holds | Who writes it |
|------|-------|---------------|
| `ai/rules/points/<rule>/manifest.md` | The title, the metadata block, the sections and the reading order | You |
| `ai/rules/points/<rule>/<section>/<slug>.md` | One point: a frontmatter header, then the body verbatim | You |
| `ai/rules/<rule>.md` | The rendered rule an agent reads | `./le ai rules update render` |
| `ai/rules/TRIGGERS.md`, `ai/rules/CORE.md` | The session payload; `TRIGGERS.md` is also the dispatch index | `./le ai rules update condensed` |

An Edit to any generated file is refused by `writeRenderedRule` in
`internal/le/hookruntime/writeedit.go`. The refusal names the point directory.
It also names both regeneration commands, in source order: render the edited
points, then regenerate the session payload from the rendered rules.

A `##` heading is a section DIRECTORY, not a point file. A `###` or `####`
heading stays a point inside its section: it is sub-structure within a section
rather than a section of its own, and that is what keeps the depth at two.

## The five things an author does

| Task | Steps |
|------|-------|
| Change one instruction | Edit the point file. Run `./le ai rules update render` |
| Add an instruction | Pick a slug no file in that SECTION uses, write the point, add the slug under that section in the manifest, render |
| Add a section | Add its line to the manifest, create the directory, and put at least one point in it. An empty section is refused |
| Remove an instruction | Delete the point file AND its manifest line. Either one alone is a hard error |
| Reorder | Move the slug, or the whole section block, in the manifest. Never rename anything: the path is the id and a gate can be bound to it |
| Change the title, trigger, severity, or related list | Edit the manifest frontmatter |

A point body is copied through verbatim. The renderer joins bodies with one
blank line and rewrites nothing inside one. That is what lets
`./le ai rules check points-roundtrip` prove no byte was lost.

## Pick a slug that is free

The slug is a bare lowercase kebab-case component, and the path it forms is the
point's permanent id. A section directory's name is a slug on the same terms.
Before you create a point, check the name:

    ls ai/rules/points/<rule>/<section>/<slug>.md

A Write to a name that already exists is refused by `writePointOverwrite` in
`internal/le/hookruntime/writeedit.go`. The Write replaces the whole file, so the
instruction in it is gone before any gate runs. The refusal names both routes:
edit the point that is there, or pick a slug no file uses. An Edit is targeted
and stays permitted, and so does a Write to a free slug.

## The frontmatter fields

Every point declares three fields, and two are usually empty. Three more are
optional: they are written only when they carry a value, because the split
cannot derive any of them and an empty line would claim the point was examined.

| Field | Values | Notes |
|-------|--------|-------|
| `kind` | `directive`, `table`, `note`, `heading`, `fence` | Describes the block. `heading` and `fence` are structural, so `./le ai rules report gate-map` leaves them out of its counts |
| `level` | `MUST`, `MUST NOT`, `SHOULD`, `SHOULD NOT`, `MAY` | The strongest RFC 2119 level the body states. Required on a `directive`, empty on every other kind. See "Every directive states a level" |
| `stage` | empty | Reserved. It will let a design-phase agent skip implementation directives. Leave it empty |
| `rationale` | a repo-relative path, or the line absent | Where the record of WHY this instruction exists lives: a `plan/learned/NNNN-*.md` summary, or an `ai/rationale/*.md` file |
| `excepted-by` | one or more point ids, comma-separated, or the line absent | The point or points that carve an exception out of this one |
| `applies` | the situation the point applies in, phrased like a trigger, or the line absent | Only on a point of an always-on rule. The point is left out of `ai/rules/CORE.md`, and the rule's core block ends with a line naming the rule file and each such situation. An absent line means the point is shown. Refused on a point that states a prohibition (`level: MUST NOT`, or a negative keyword in any case, "do not", "don't", "never", "forbidden" or "none ... MUST" in its body; "The body budget" below names what is skipped), on a point of a rule that is not always-on, and with an empty value, by `update condensed`, `render` and `check metadata` alike. The closing line is refused over 400 characters (`maxSituationsLine`), never cut |
<!-- source: internal/le/ai/rules/points.go -- parsePoint, situate -->
<!-- source: internal/le/ai/rules/artifacts.go -- coreViews, ruleBlock -->

The three optional fields are HEADER fields, so none reaches the body and the
rendered rule is byte-identical whether a point carries one or not.
`rationale` and `excepted-by` are also links, so both fail the gate map when
they name nothing:

    ---
    kind: directive
    level: MUST
    stage:
    excepted-by: writing/language-and-spelling/prose-written-in-thomas-s-voice-keeps-uk-british-english
    ---
    - **The project language is US English.** ...

`excepted-by` is declared on the GENERAL point and names the EXCEPTION, never
the other way round. A general instruction must carry its own exception, or a
reader who stops after the general statement is misled, and the repetition that
prevents that is invisible: `ai/rules/writing.md` states the UK English
exception at three levels, and a dedup pass can delete one copy with every gate
staying green. The link closes that. Deleting the exception point leaves the
general point naming nothing, and `./le ai rules report gate-map` fails.

Declare it when the exception lives in a DIFFERENT point. An instruction that
states its own carve-out in the same block needs no link, and neither does one
whose exception is a co-equal branch of a decision table. An invented link is
worse than an absent one: coverage is a measurement and never a red.

The manifest frontmatter carries `title`, `when`, `severity` and an optional
`related`. `internal/le/ai/rules.Answer` validates what those produce in the
rendered file, so the metadata contract did not change when the format did.

The manifest BODY is the rule's structural spine, and it has exactly two line
shapes. A section line is the directory name, one space, then the `##` heading
line VERBATIM. A point line is that section's slug, indented by two spaces.

    directives ## Directives
      write-the-test-first-and-never-weaken-it
      use-project-tmp-for-scratch-files

The heading lives here because a directory name cannot carry capitalisation,
punctuation or the marker, and the rendered rule must come back byte for byte.
A body line matching neither shape is a hard error, never a skipped line.

## Every directive states a level

A rule exists to give understanding, so a point is an explanation, `kind: note`,
unless it is a hard limit. A note names the problem the rule prevents and owes
no obligation word: a reader who understands the problem finds the right
behavior in a case nobody wrote down. `kind: directive` is for the line that
holds whatever the reader makes of it: an act nobody can undo, a ban a hook
enforces, or an exact format a tool reads.

A hard limit whose weight a reader infers from tone is one two readers weigh
differently, so every point whose `kind` is `directive` states its obligation in
RFC 2119 language:

| You mean | Write | `level:` |
|----------|-------|----------|
| An obligation, or a ban | MUST, MUST NOT | `MUST`, `MUST NOT` |
| A strong default a reader can depart from with a stated reason | SHOULD, SHOULD NOT | `SHOULD`, `SHOULD NOT` |
| A permission | MAY | `MAY` |

SHALL, SHALL NOT, REQUIRED, RECOMMENDED, NOT RECOMMENDED and OPTIONAL are
accepted in the body and collapse onto the level they name, so `level:` carries
one spelling per level. When a body states several, `level:` names the strongest
TIER: MAY, then SHOULD with SHOULD NOT, then MUST with MUST NOT. RFC 2119 does
not rank MUST against MUST NOT, so a point stating both declares whichever its
central clause carries.

The lowercase spellings `must`, `shall`, `should` and `may` are refused in a
directive body. They read as the obligation word and carry none of its force,
and `ai/rules/writing.md` bans the hedging spelling outright. Capitalise the
keyword, or rewrite the sentence so it carries no modal at all.

Text inside a code span or a fenced block is quoted, never stated, so neither
gate reads it. A shell snippet or a reproduced error message keeps its own
spelling, and a rule that NAMES a banned word as an example puts it in
backticks.

A block that states no obligation is `kind: note` or `kind: table`, never
`kind: directive`. The gate is scoped to directives on purpose: a two-column
lookup gains a word and no obligation from being made to say MUST.

Two gates enforce this. `writePointLanguage` in
`internal/le/hookruntime/writeedit.go` refuses the write, and `./le ai rules check metadata`
refuses the finished tree. A Write carries the whole point, so a missing keyword
is refused there; an Edit carries a fragment, so only the lowercase modal it
introduces is decidable at write time. Run the pass alone with:

    ./le ai rules check metadata

## The rule header

The manifest frontmatter produces the header of the rendered rule. It carries
these elements, in this order:

| Element | Requirement |
|---------|-------------|
| `# Title` | First non-blank line, a single H1. It does not contain "BLOCKING": `**Severity:**` carries that, and no tool can read a title marker |
| `**When:** <trigger>` | Required. One line. The SITUATION that makes this rule apply, phrased so an agent can match it against the task at hand |
| `**Severity:** blocking\|advisory` | Required. `blocking` means a gate or hook enforces it, or violating it breaks correctness. `advisory` means a strong convention. It agrees with the prose: a rule whose body says BLOCKING does not declare `advisory` |
| `**Related:** slug, slug` | Optional. Comma-separated rule slugs (the filename without `.md`), never paths |

A line that legitimately describes ANOTHER artifact's severity is marked
`<!-- severity-note: whose severity this is -->`. `internal/le/ai/rules/lint.go`
reads the RENDERED rule, so an unmarked line reads as this rule's own severity.
The marker is line-scoped on purpose. A file-scoped opt-out would silently cover
every later addition to that file.

## The trigger is a routing key

`**When:**` is not a summary, and it is not the rule's first directive. It names
a situation and nothing else. It is the only field an agent matches against the
task in hand before it decides whether to open the file.

| Requirement | Why |
|-------------|-----|
| Start with a temporal opener (`when`, `whenever`, `before`, `after`, `while`, `during`, `if`, `once`, `unless`, `upon`, `on`, `at`, `any/every/each time`, `prior to`, `as soon as`) or a gerund (`writing`, `adding`, `reviewing`, `naming`, `closing`) | A uniform opening makes the column scannable, and both forms force a situation rather than an assertion |
| Name what the author is DOING, or what has HAPPENED, never what they are obliged to do | "All CLI commands MUST follow these patterns" matches every task and therefore routes nothing. "adding or changing a CLI subcommand, flag, or exit code" routes |
| One complete clause, one line | A trigger that ends on a comma, a dangling `by`, `with` or `the`, or an unbalanced `**` was copied out of a wrapped bold body line |
| Fits its `TRIGGERS.md` row whole: the row, path and severity included, is at most 200 characters | `./le ai rules update condensed` refuses a longer trigger, naming the rule, its length and the room, and never cuts it: a cut trigger drops the situations past the cut. Shorten the manifest's `when:` line by merging or generalising its wording, never by dropping a situation |
| No quotes around the `when:` value | The manifest frontmatter is read verbatim, so quotes reach the rendered rule and the index as text |
<!-- source: internal/le/ai/rules/artifacts.go -- triggerLines, triggerTooLong -->
| Do not restate the directive | The directive belongs under `## Directives`, where the digest picks it up. A copy in the trigger costs tokens in every session and routes nothing |

A reference rule (a lookup table, a glossary, an architecture summary) carries a
trigger too, phrased as the moment you would reach for it: "looking up which
check enforces a rule", "reasoning about where a component sits".

Score a candidate trigger before you split a section into a rule of its own.
`distinctiveTerms` (`internal/le/ai/rules/digest.go`) drops every trigger term
that too many other triggers share, and `unreachableBlocking` names each
blocking rule no past task would surface. `coreMembers` then makes exactly that
set always-on, so a split whose trigger scores nothing returns the new rule to
the core at full size and saves nothing. `./le ai rules report router` prints the
set and the corpus it read.

## The body budget

The lint caps the trigger line, and nothing caps the body. These are the
author's to keep:

| Requirement | Why |
|-------------|-----|
| One example for one point. A second example earns its place only by showing a DIFFERENT reading | A second instance of the same reading teaches nothing and enters every session through the digest |
| An ambiguous directive gets both readings and a statement of which governs, never a third example | Examples hide an ambiguity. Named readings end it |
| One table per distinction. Delete the paragraph that repeats the table | Two statements of one cut drift apart, and then the reader has to decide which is current |
| State the obligation and name the gate. Never narrate the gate's implementation | Flags, exit codes, guard order and line offsets live in the code and its fixtures. A rule that copies them holds a stale second copy |
| A point says what to DO next, and it carries no history | A rule enters EVERY session's context. Route the date a mechanism changed, the post-mortem count, and the account of why the old way failed to `plan/learned/`, `plan/journal/`, `ai/rationale/` or the spec |

A rule over about 150 lines is carrying reference material. Move its tables to
`docs/` and link them, or split the rule at its real seam.

An always-on rule holds prohibitions, and a PROCEDURE lives in its own rule
under its own trigger. `coreMembers` derives eagerness from the precedence
ladder, so a procedure written inside a rung-1 rule is loaded in full by every
session that will never carry it out. The ban earns its permanent seat because
acting without it is unrecoverable, and the how-to is one Read away for the
session that reaches the work. A procedure point that stays inside an
always-on rule declares `applies` with its situation, which takes it out of the
core and leaves it in the rule file. A point that states a prohibition never
does: a `level: MUST NOT`, or anywhere in its body, whatever its kind and
inside a code span, a blockquote or a fence too, a MUST NOT, SHALL NOT, SHOULD
NOT or NOT RECOMMENDED in any case, "do not" or "don't", the word "never" or
"forbidden", or "none" with a keyword after it in one sentence ("none of them
MUST wait"). The body decides, because a body holding both polarities may
carry either label. No text is skipped: a quote counts as stated, a
double-quoted phrase and an RFC sentence quoted in the citation form
`RFC NNNN Section X.Y: "..."` included, because nothing checks a quote against
the text it claims to come from. A point that quotes an RFC prohibition
therefore cannot carry `applies`, and when the refusal cannot be sure, the
point stays in the core. Such a point is split at a blank line, the prohibition into a point with
no `applies` line so it stays shown. Where the prohibition shares a paragraph
with the procedure, no split reproduces the rendered rule, and the point stays
shown whole.

### Write so the directive reaches the digest

The metadata block is contiguous and immediately follows the title, with at most
one blank line between them. Prose, tables and headings never sit between the
title and the block.

Imperative content goes under `## Directives`, or under the rule's own directive
sections. That is what the digest artifacts carry. The "why" goes under
`## Rationale`, and code under `## Examples`. The digest DROPS both sections,
fenced code blocks, and `Rationale:` or `See:` pointer lines, so anything an
agent has to obey belongs in a directive section.

Write directives as bullets, table rows, or `**bold**` lines. Those reach the
digest verbatim, and prose does not. The condenser keeps only the FIRST prose
paragraph of each section, truncated to its first sentence or 220 characters,
and it drops every later prose paragraph in that section outright
(`condense_body` and `flush_prose`, `internal/le/ai/rules/artifacts.go`).

Keep each bullet on ONE physical line when its full text has to reach the
digest. A wrapped bullet's continuation lines do not match the list-item
pattern, so they are read as prose and are dropped or truncated by the paragraph
rule above. A long single line is correct here. Do not wrap it for looks.

## What the renderer refuses

`internal/le/ai/rules.Answer` fails closed rather than rendering a partial rule.

| Refused | Why |
|---------|-----|
| A point file the manifest does not list | The manifest is the reading order, so the point would vanish from the rule with nothing going red |
| A `*.md` sitting directly in a rule directory | It is outside every section, so it has no three-part id and nothing renders it |
| A section directory the manifest does not list | The same silent drop, one level up: a whole section leaves the rule |
| A manifest slug or section with no file or directory | Half a rule is worse than a failed render |
| The same slug twice in one section, or the same section twice | The body would be emitted twice |
| A section listing no point | An empty directory carries no instruction and does not survive a clone |
| A slug carrying a path separator, a leading dot, or a parent reference | A manifest MUST NOT read outside its own rule directory |
| A `*.md` below its section directory, or a directory inside one | The tree is at a fixed depth of two and nothing reads deeper, so the instruction renders into nothing while every gate exits 0 |
| A `##` heading inside a point BODY | A `##` opens a section, and a section is a directory. The rendered bytes are identical either way, so this is the one loss no other gate can see: every point after that heading carries an id naming a section no reader ever sees |
| A point directory named for a generated artifact, such as `CORE` or `TRIGGERS` | The point renderer must not overwrite a file owned by the digest generator |

A `##` heading with no blank line above it is still a section. The manifest
records the missing blank line with a leading `^` on the section line, so the
rendered rule keeps the bytes the source had.

## Retiring a point

A point IS an instruction. Delete the file and its manifest line together and
every gate stays green, because the points and the rendered rule then agree on
the smaller corpus. Git history says what left and when, so no ledger file
records the removal.

Moving a point between sections is a rename, not a retirement: the point's
`// ze point:` binding is repointed at the new id.

## What the session payload artifacts hold

Two generated files load into every session, and one generator emits both from
one parse. `ai/INSTRUCTIONS.md` (copied to `AGENTS.md`) includes them, together
with the hand-written `ai/META-DECISIONS.md`, the owner's decisions about how
agents work and what is in scope.

| Artifact | Holds |
|----------|-------|
| `ai/rules/TRIGGERS.md` | One routing line per rule: its path, its severity, and its `**When:**` trigger. Every rule appears, so none is ever invisible |
| `ai/rules/CORE.md` | The condensed directives of the always-on rules only, less each point that declares `applies`; a block that left a point out ends with a line naming the rule file and the situations |

<!-- source: internal/le/ai/rules/digest.go -- coreMembers -->
Core membership is derived, never listed. A rule is always-on when the ladder in
`ai/rules/rule-precedence.md` names it on rung 1 or 2, when it IS that ladder,
when it has no routable trigger, or when no past task description in `plan/`
would surface it. `./le ai rules report router` prints that last set and the corpus
it read, and `./le ai rules report payload` measures what a session loads against a
40,000-token budget. Beside it, the same report measures the agent rule set
against its own budget, `agentTokenBudget`: the set's size on the day the
budget was set, rounded up to the next thousand tokens, and a set that reaches
the budget reports EXCEEDED. The set is the `Hard Bans` section of
`ai/INSTRUCTIONS.md` (up to the next heading of the same or a higher level),
the part of
`ai/META-DECISIONS.md` from its `Rules for every agent` heading to the line
before its `Rules for the main session` heading, `TRIGGERS.md` and `CORE.md`.
Headings match by their text at any level, and a heading inside a code fence
is not one. A part whose file is absent, or whose heading is absent, repeated
or out of order, is reported missing with the reason, and the report then exits
nonzero, because an absent part is not a smaller set. The subagent start hook
finds the same parts through the same reader, the child package
`internal/le/ai/rules/ruleset`: it sends the hard bans that `HardBans` reads,
and names the every-agent range that `AgentDecisions` answers, so the range it
names to an agent is the text this report measures. The hook source seal
watches that package, not the generator around it.

Which agent starts with the agent rule set is decided in the same package:
`ReadAgentStart` reads a definition's frontmatter in the mirror
`.claude/agents/` and answers whether it omits the instruction files
(`omitClaudeMd` set to any value but a bare `false`), loads them, or names no
agent of its own name and is read as omitting. The start hook sends the rule
set on that answer, and `./le ai sync check` prints, for each definition under
`ai/agents/`, the payload the same answer gives it: the agent rule set's total
or the always-loaded payload's, both taken from this report
(`docs/contributing/claude-code-cheatsheet.md`). The agent rule set's budget is
`agentTokenBudget` in `internal/le/ai/rules/artifacts.go`.
<!-- source: internal/le/ai/rules/artifacts.go -- Payload, readAgentRuleSet, agentRuleSetParts, agentTokenBudget -->
<!-- source: internal/le/ai/rules/ruleset/agentstart.go -- ReadAgentStart, OmitInstructionsKey -->
<!-- source: internal/le/ai/sync/agentpayload.go -- agentPayloads -->
<!-- source: internal/le/ai/rules/ruleset/ruleset.go -- HardBans, AgentDecisions, DecisionsAgentPartHeading, DecisionsMainPartHeading -->

Domain-specific rulings live outside the always-loaded payload in
`ai/META-DECISIONS-SITUATIONAL.md` under the heading `Rules for one kind of
work`. Each section under that heading binds only an agent doing the work the
section's first paragraph names, and that paragraph opens `Read before: `.
`SituationalDecisions` answers every such section, found by heading level and
never by a list of names: its heading, its situation and its line range. Both
`ai/INSTRUCTIONS.md` (for main sessions) and the start hook (for agents that
omit the instruction files) route to those sections on demand. The payload
report measures these sections on a line of their own, outside both the
always-loaded payload and the agent rule set, because neither loads them at
start. The situation may start on the `Read before:` line or wrap onto the
next. A situational file that is absent, lacks the heading or repeats it, is
empty, does not run to the end of the file, holds a bullet or a deeper heading
before its first section, or holds a section with no situation is an error:
the hook then tells the agent to read `ai/META-DECISIONS-SITUATIONAL.md` whole,
and the report marks the sections missing and exits nonzero.
<!-- source: internal/le/ai/rules/ruleset/ruleset.go -- SituationalDecisions, SituationalDecisionsFile, DecisionsSituationalPartHeading, SituationPrefix -->
<!-- source: internal/le/ai/rules/artifacts.go -- SituationalSet, measureSituational -->
<!-- source: internal/le/hookruntime/lifecycle.go -- agentRuleSet -->

## Binding a check to a point

Two kinds of native check bind points: the hook checks `./le ai hooks` runs,
and the change-set checks `./le commit create` runs over the commit it
prepares.

A hook check declares what it enforces with a `// ze point:` comment directly
above its Go function. Only another comment may sit between the binding and the
declaration.

    // ze point: performance/directives/write-wire-encoding-into-pooled-bounded-buffers
    func writeGoPatterns(ctx context) *verdict {

A check that enforces nothing written in `ai/rules/` says so, with a reason:

    // ze point: none -- build hygiene; no rule states where a Go binary must be written
    func bashRootBuild(ctx context) *verdict {

A change-set check is a package, not one function: its `Judge` and the text it
refuses with sit in different functions. Every `// ze point:` comment in a
non-test Go file of the package binds the check that package registers with
`changecheck.Register`, under the `Name` the call gives it, which is the name a
refusal at commit time prints (`arch error-inventory check`). The gate map
finds these packages itself, by the `Register` call, under `internal/le`; no
list names them. The `Name` must be a literal or a package constant, or a `+`
of those, and a package registers one check, because otherwise the gate map
could not say which check a binding belongs to. A binding in a package under
`internal/le` that registers no change-set check sits above no check and
dangles.

<!-- source: internal/le/ai/rules/coverage.go -- bindingLine, noPointLine -->
<!-- source: internal/le/ai/rules/changeset.go -- changeSetSources, readChangeSetRoster, registeredName -->
`./le ai rules report gate-map` joins those comments against the points on disk, and
joins the two optional link fields the same way. It reports the gated points,
the dangling bindings, the points that regressed, the checks that declare
`none`, the two sets of links naming nothing, the ungated count, and the two
coverage counts.

Six of those sets fail. Dangling is a binding naming a point that does not
exist. Regressed is a point that carried a binding at HEAD and carries none now,
which is the one route from gated to ungated that leaves every other gate green.
Declared-none is the same route with one more step: rename the point, then
rewrite the dangling binding as `none -- <why>`. The last two are a `rationale`
naming no record and an `excepted-by` naming no point: the same defect one
direction out, where the explanation or the exception moved out from under the
instruction.

Every count is a measurement and exits 0 whatever its value.

The hook bindings it reads are every Go file in `internal/le/hookruntime`,
checked against the `nativeHookActions` registry there: a registered check with
no binding, a binding on a function the registry does not run, and a registry
entry naming no function are each refused before any set is printed. A
change-set check whose package carries no binding is refused the same way.
Both kinds of binding count in the `bindings` and `checks` totals, and each is
ratcheted against its version at HEAD.

<!-- source: internal/le/ai/rules/coverage.go -- nativeHookSources, headSources, bindingsAtHead -->
<!-- source: internal/le/ai/rules/changeset.go -- changeSetRoster -->

The same target compares the check tables in `.claude/hooks/README.md` against
the hook checks' comments. A change-set check owes no row there. Each table sits under a heading naming its Go source and opens
with the `Check` and `Enforces` columns. A new check therefore owes a row, and
a deleted check's row cannot survive it. What each check triggers on and what
it does is documentation, and it sits in the remaining column of the same
table.

## The order the generators run in

`./le ai rules update condensed` parses the RENDERED rules, so a render that
has not run yet feeds it the previous text.

    ./le ai rules update render
    ./le ai rules update condensed
    ./le ai rules check metadata

`./le doc check all` runs all of them, plus `./le ai rules check render`,
`./le ai rules check points-roundtrip` and `./le ai rules report gate-map`. Run it before you commit.

The two freshness commands (`./le ai rules check render` and
`./le ai rules check condensed`) compare content, not file size. They exit nonzero for drift and
leave the rejected files untouched; only the corresponding update commands
write them. Native command fixtures in `internal/le/ai/rules/rules_test.go`
exercise those decisions through `Answer`, including the emitted routing rows,
core directives and artifact ownership refusals. They assert consumer-visible
behavior rather than a hash of the implementation's source bytes.

After a trigger edit, READ your rule's row in the regenerated `TRIGGERS.md`. The
generator refuses a trigger too long for its row, but whether the row still
routes the situations you meant is visible only in the row.

## Committing

Commit the points and all three generated artifacts together: the rendered
rule, `TRIGGERS.md` and `CORE.md`. The freshness gates regenerate
from the WORKING TREE and compare against it. A commit that carries the point
and not the artifact is therefore green on your machine. CI regenerates from
HEAD, and it fails.

Several sessions share this checkout, so your working tree can hold another
author's unlanded rule text. When it does, generate the artifacts from HEAD plus
your own points rather than from the shared tree:

    git archive HEAD ai/rules internal/le/ai/rules \
        | tar -x -C <scratch>
    # copy your edited point files into <scratch>/ai/rules/points/
    # run the generators there, and commit what they produce

## Why the digest exists

Rules used to load into every session in full. That cost about 99,600 tokens on
every turn. Every session and every subagent paid it, whether or not any of it
applied. A session editing one markdown file paid what a session rewriting the
BGP wire encoder paid. No single rule exceeded 6.4% of the total, and the top 20
were only 55% of it. Trimming files therefore cannot fix a cost shaped like
that.

`TRIGGERS.md` plus `CORE.md` replaced that import. They measure about 21,100
tokens, an 80% reduction. The safety property is awareness rather than
inclusion. Every rule keeps a line in `TRIGGERS.md`. A rule whose body is not
loaded is therefore still named in every session, one Read away.

That is what makes the `**When:**` trigger load-bearing. It is also why
`TRIGGERS.md` can serve as the dispatch index, derived instead of hand-written.

## Why one instruction is one file

The unit of enforcement used to be one rule file, and a rule file holds hundreds
of instructions. Nothing named the sentence a check enforced. Nothing counted
what a refusal had prevented. Nothing said whether a reworded instruction still
had a gate behind it.

The path is now the id, and a machine answers the first two. `gate_map` in
`internal/le/ai/rules.Answer` names the point each check enforces, and a refusal
cites that point rather than a 900-line file.

The third is answered in REVIEW, not by a machine. `Binding` carries the point's
path and no digest of its body, so rewording a body under the same slug leaves
the binding green. A content hash as the id was considered and rejected: it
changes the id on every edit, and every gate bound to it breaks on a typo fix.
What the path buys here is that a reword is a one-file diff, under a name that
did not move, which a reviewer sees and `git log` dates.

Reading order lives in the manifest, not in a numeric filename prefix. That is
what lets you reorder a rule and keep every binding into it.
