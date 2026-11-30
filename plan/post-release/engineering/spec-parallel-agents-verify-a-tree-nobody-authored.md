# Spec: parallel agents verify a tree nobody authored

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Release-independent parallel agents verify a tree nobody authored work; historical findings do not establish a current product defect. |
| Scope | tooling |
| Depends | - |
| Phase | - |
| Updated | 2026-11-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Filed in `plan/future/` because it is process tooling, not a release defect: it
matches none of the five defect kinds in `plan/future/README.md`. It costs
accuracy in every session that runs more than one editing agent, so it is worth
doing, and it does not hold the first release.

## Task

Verification that reads a shared mutable workspace cannot bound what it owns.
Every red it meets is therefore attributed to somebody else, and the
attribution is a guess.

A session that runs several editing agents at once in one checkout gives each
agent a tree its siblings are mid-edit in. A working tree records no author, so
an agent cannot separate a sibling's half-finished refactor from a foreign
session's uncommitted work. The failure is not that the build breaks. The
failure is that the break is filed as someone else's, which converts a red the
session owns into a red it may override.

The same shape reaches the commit gate. A full `./le verify current mode full`
certifies the tree as it stands when the run FINISHES, so a run that spans a
sibling's edits certifies content its early stages never saw. That half is
already recorded at `plan/journal/reference-checked-claim-unchecked.md` and
`plan/journal/concurrent-session-corruption.md`; this spec is the agent-fan-out
half of the same condition.

The practice that holds without any tooling, and which the rules should state:
an agent that CHANGES files verifies against a workspace whose contents it
controls, and a red is never attributed to another session without evidence
naming the author.

## What a fix has to decide

| Question | Why it is not obvious |
|----------|-----------------------|
| Isolated worktree per editing agent, or serialised editing agents | A worktree costs setup time and disk per agent, and it splits the build cache. Serialising costs wall-clock and removes the reason to fan out at all |
| Who decides | `CLAUDE.md` forbids an agent from spawning a worktree agent on its own initiative, so a default of "isolate every editing agent" is an owner decision, not an implementer's |
| What a verification result should carry | A verdict that named the file set it covered, and the tree hash it read, would let a reader judge attribution instead of trusting it |
| Whether read-only agents need it | They do not change files, so they cost nothing here. Only the editing fan-out creates the condition |

## Owned journal rows
<!-- Every open journal row this spec will fix, one line each; `./le commit create`
     refuses an open row no spec lists (plan/journal/README.md, "Owned rows"). -->
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `editor-diagnostics-read-as-tree-state.md` | 2026-10-31 | LSP diagnostics over shared checkout |
| `concurrent-session-corruption.md` | 2026-09-06 | `./le session scratch ensure` returns the parent's directory to every subagent |
| `concurrent-session-corruption.md` | 2026-08-19 | parallel editing subagents, one working tree |

The 2026-08-19 row moved here from `spec-snapshot-builds-and-built-commits` on 2026-11-30. It is the observation this spec's Task is written from: editing agents of one session each verify a tree their siblings are mid-edit in, and none can tell a sibling's edit from a foreign session's. A snapshot bounds what a gate reads; who wrote it, and whether editing agents are isolated or serialised, is this spec's question.

The 2026-09-06 row moved here from `spec-snapshot-builds-and-built-commits` on 2026-11-30. It is the same fan-out condition over scratch rather than source: `session.Scratch` answers `lepath.ResolveSession`'s `<session-dir>/scratch`, keyed on the harness session alone, so sibling agents of one session share one directory and one file name is one file for all of them (`docs/contributing/running-commands.md` says so, and asks a tool to pick a per-run name). A sibling's write replaced an agent's commit file list between its write and its read, and `./le commit create dry-run` answered exit 0 over a population three-fortieths its own. The row names the two repairs this spec decides between or takes both of: a scratch directory per agent, and a `create` that prints the population it resolved before its verdict.

## Notes

Do not treat this as a rule-writing task. `ai/rules/evidence.md` already
forbids the unevidenced claim, and restating it buys nothing. What is missing
is a workspace or a verdict shape that makes the claim checkable.
