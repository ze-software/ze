# Spec: hook-le-data-arguments

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Agent tooling: a false refusal costs every session a retry and pushes agents toward wrappers, but no shipped behaviour changes |
| RFC gaps | - |
| Depends | - (spec-agent-economy-6-shell-parser, closed: the parse the guards will read, `internal/le/hookruntime/shellparse.go`) |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Symptom (2026-11-11).** `./le commit create subject ... body "... passes
except below; GOOS=darwin go vet ./internal/test/runner/ clean." file ...` was
refused by `bashRawHeavy` as `go vet` run raw. Its advice began a command at
`GOOS=darwin go vet ./internal/test/runner/ 'clean. \'`, so the line was cut
at the `;` inside the double-quoted body. The same text through `body-file`
passed.

**Cause, read at the producer.** `commandSegments`
(`internal/le/hookruntime/bash.go`) splits a line at every separator, inside
quotes included, "which is the text judgment a guard keeps for any line that
is not a reader line". `bashRawHeavy` then runs `rawHeavy`
(`internal/le/hookruntime/rawheavy.go`) over each piece, so quoted prose after
a `;` becomes a command word.

**Why the shell-parser spec does not fix it.**
`spec-agent-economy-6-shell-parser` lifts the text verdict only on a line made
wholly of readers, and keeps the quote-blind text judgment on every other line
by decision ("a quoted string may be run by the command that receives it").
A `./le commit create` line is not a reader line, so the refusal survives that
spec.

**Second symptom, same class (2026-11-14, 2026-11-16).** A here-document body
that a reader only prints into a file (`cat > <session scratch file>
<<'DELIM'`) is data too, and three guards read it as commands. `heavyWork`
(`internal/le/hookruntime/subagent_heavy.go`) cuts it into lines through
`unquotedSegments`, which sets aside quoted parts and no here-document body.
`namesSystemTmp` (`internal/le/hookruntime/systemtmp.go`) matches `systemTmp`
over the whole command text of any line that is not a reader line, and a
write redirection makes it one. `bashTestDeletion` adds every body word.
`bashScratch` alone blanks such a body first (`withoutReaderData`,
`internal/le/hookruntime/readerdata.go`). The owned rows below name each
occurrence.

**Third symptom, the dialect the line is read in (2026-12-04).** The guards
read each line through one parse in bash mode (`parseCommandLine`), while the
Bash tool runs zsh (5.9.2 on the owner's Mac). A line that only zsh parses
(`echo x >>&! f`, `${(U)x}`) has no tree, so every reading that needs one is
lost (cd tracking, `forcedOverwriteIn`), and `bashGovernedWrite` then lets a
stated `ZE_ADMIT_GOVERNED_WRITE` reason lift an unparsed `>>&!` write. This
spec owns the design that makes the hooks read a line as the shell that runs
it reads it, or refuse a guarded line bash cannot parse (journal
`bash-guard-misses-a-command-shape.md`, 2026-12-04).

**Fourth symptom, a program body read as shell (2026-12-12).** The owner-record
guard (`ownerRecordBodiesNamed`, `internal/le/hookruntime/ownerrecord.go`)
reads the body of a quoted here-document that `python3 -` runs as its program
token by token, as a script a shell would run. Where a `{` has a backquote
before the `}` that may close it (`braceMayCloseUnquoted`),
`braceGroupOpening` cannot place the brace, `ownerRecordTokenReadings`
answers false, and `ownerRecordTokenNamed` reads the unread token as naming
`tmp/spec-design`, whatever bytes it holds: the body text `` {/`,{} `` alone
refuses the line. Deciding how such a body is read changes the guard's model
and the flipped row of `TestHereDocumentBodyIsData`, so this spec owns that
design (journal `hook-existing-patterns-false-positive.md`, 2026-12-12).

This is the refusal agents meet most. On 2026-12-18 at least four agents of one
piece of work had a Python edit script refused as naming the folder, and the
script did not name it. Each made its edits with the Edit tool instead.

**Two attempts at the fourth symptom, neither sound (2026-12-18).** Each
cleared a here-document body that seemed to name nothing, and the first also
cleared plain lines with bare stars. Each time an independent review found
lines that the guard refuses today, that can reach the folder, and that the
change let through. Nothing was committed. The second attempt still stood in the shared checkout that day
(`ownerrecordnameless.go`), and it must not land as it is.

| Attempt | Idea | Why it fails |
|---------|------|--------------|
| 1 | Walk the body for a path that leads to the folder, and look on disk for what a bare `*` can match | The way to the folder can be hidden: a quoted directory name before `..`, a `cd` inside the body, a name glued to an option letter (`-Ctmp//...`), a zsh alternation. The disk is read before the line runs, so a link the line creates is not there yet, and zsh's `**/` goes deeper than one level |
| 2 | Ignore the path. Clear a body when nothing in it can stand for the folder's last name | The name need not be in the body: a script that lists `tmp/` and deletes each entry never spells it. Today's guard reads a brace group with no comma as any text (`braceAlternatives`, `ownerrecord.go`), so `f'./tmp/{d}'` is refused. The attempt read it as at most one character. Its exhaustive test (`everyGrouping`) was changed on the same assumption, so it could not show the hole |

Where the next attempt starts. Write these as refusal rows first, with
`<last>` for the folder's last name. Those marked U need an unplaced brace
beside them, such as `# 'func f() {', 'x := `a/b` {}'`, because that brace is
why the guard refuses them today:

1. A `bash` body holding `ls tmp | xargs -I{} rm -rf tmp/{}`.
2. A `python3` body that loops over `os.listdir('tmp')` and removes
   `f'./tmp/{d}'` or `'./tmp/{}'.format(d)`.
3. `cd tmp &&` before a body holding `ls | xargs -I{} rm -rf {}`, and the same
   body when the session already stands in `tmp/`.
4. `f'./tmp/...'` with an empty `{x}` inside the last name.
5. A bash brace range with a step inside the last name (`{Y..a..3}`).
6. A body that writes a script holding line 1 and then runs it.
7. U: under `<<-`, the last name split by a backslash, a new line and a tab.
8. U: zsh, the last name split by `\ #`, and by `\(#`.
9. U: perl, the last name written with `\E`, `\L` or `\o{...}`.
10. U: macOS, which ignores case: `cd TMP/<LAST> &&` before a body.
11. U: `d=tmp; cd "$d"/<start of last>* &&` before a body.
12. Two plain lines of the first review: `ls <above the checkout>/**/*/away.md |
    xargs rm -rf`, and `ln -s ../tmp plan/l; ls plan/*/*/away.md | xargs rm -rf`.
    Its seven bodies hide the way to the folder as the first row of the table
    says. All nine are rows of `TestOwnerRecordRefusesTheReviewedLines`, in the
    uncommitted `ownerrecord_code_body_test.go`.

Rules the review drew from them:

- A brace group with no comma stands for any text, the empty text included,
  wherever the name may go on. It may also begin the name after a `/`, or when
  the line stands in `tmp/`. The test's own model must say the same.
- A `#` that does not start a word is not read, and neither is a backslash
  before a letter or a digit, apart from a short list of safe ones. An unread
  body is refused.
- A line with a `cd` the hook cannot place clears no body, and directories are
  compared without case.

Decide first what the guard owes a program. It refuses lines 1 and 2 today
because of how it reads their braces. A name built at run time
(`'spec-' + x`) already passes, by the second author's report. With the second
attempt, at most 20 of 42 sampled bodies stayed refused, 8 of them for
`30 * time.Second`, whose `*` is read as a glob. That count comes from a text
model, not from the Go code.

**Goal.** The bash guards know which arguments of a `./le` command are data
that no shell runs (a commit subject or body, a review or approval reason, a
`no-news` reason), declared by the command that owns them rather than listed
in the hook, and judge those arguments as data. A guard still refuses a heavy
job typed anywhere it can run.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/le-tooling.md` - the doors this work crosses
  → Constraint: a hook checks what a command is, never how a message is worded (`ai/META-DECISIONS.md`); a refusal is never passed by a wrapper
- [ ] spec-agent-economy-6-shell-parser (closed; read it from git history, the commit before its removal) - Design Insights and Key Design Decisions on the text verdict, and `.claude/hooks/README.md`, which carries the reader line and the text verdict now
  → Constraint: on a non-reader line the text verdict holds "HEAD or stricter"; this spec must lift it only for arguments a declaration proves are data

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/hookruntime/bash.go` - `commandSegments` (quote-blind split), `bashRawHeavy` (text verdict on every non-reader line)
- [ ] `internal/le/hookruntime/rawheavy.go` - `rawHeavy` (judges one segment's first word past assignments and launchers)

**Behavior to preserve:**
- [to research]

**Behavior to change:**
- A quoted data argument of a `./le` command is never read as a command

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- [Where data enters: wire bytes, API command, config, plugin message]
- [Format at entry]

### Transformation Path
1. [to research]

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hook ↔ le command registry | [to research] | No |

### Integration Points
- [to research]

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A Bash call `./le commit create ... body "<text with ; go vet>"` | → | `bashRawHeavy` | [hook golden row, to design] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| [to design] | `internal/le/hookruntime/` | A quoted `;` followed by `go vet` in a commit body passes; the same words as a real command are refused | |

## Files to Modify
- `internal/le/hookruntime/bash.go` - [to design]

## Implementation Steps

1. **Phase: Wiring and red golden row** -- [to design]
2. **Phase: Data-argument declaration** -- [to design]

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Targeted runs: `./le ai hooks unit`, `./le test unit pkg path ./internal/le/hookruntime/`

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| [to research] | `internal/le/hookruntime/bash.go` `ctxReaderLine`; the le command registry | [to research] | [to research] |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `hook-existing-patterns-false-positive` | 2026-11-11 | `bashRawHeavy`, `rawHeavy` on a quoted `;`: prose after a `;` inside a `./le commit create` body read as a raw `go vet` |
| `bash-guard-misses-a-command-shape` | 2026-12-04 | the hooks parse each line as bash while the Bash tool runs zsh: a line only zsh parses loses its tree, and `ZE_ADMIT_GOVERNED_WRITE` lifts an unparsed `>>&!` write |
| `bash-guard-misses-a-command-shape` | 2026-12-05 | `bashGovernedWrite` reads a redirect target only as a literal `plan/` or `ai/rules/` (`./plan/a.md`, `$PWD/plan/a.md` and quoted parts pass), and a string another shell runs is one word |
| `gate-verdict-depends-on-the-machine` | 2026-11-13 | `fromSubagent`: a workflow agent's payload was never probed, and one that names no agent id is judged as the main thread |
| `hook-existing-patterns-false-positive` | 2026-11-12 | `bashTestDeletion` line-wide words: a reader `for` loop's test paths read as targets of a later top-level `rm -f` |
| `hook-existing-patterns-false-positive` | 2026-11-11 | `bashTestDeletion` line-wide words: test paths given to `git ls-tree` piped into `git update-index --index-info` read as targets of a scratch `rm -f` |
| `hook-existing-patterns-false-positive` | 2026-11-13 | `goBuildText` and `textLossyPipe`: `go build` and `test qemu` inside a quoted grep pattern of an `ssh` argument read as commands |
| `hook-existing-patterns-false-positive` | 2026-11-12 | `bashTestDeletion` line-wide words: the word `rm` in a `./le commit create` here-document message read as deleting the `_test.go` files it names |
| `hook-existing-patterns-false-positive` | 2026-11-12 | `bashTestDeletion` line-wide words: the `test/plugin/` destination of an `mv` from `test/draft/plugin/` read as the target of a scratch `rm -f` |
| `hook-existing-patterns-false-positive` | 2026-11-14 | `heavyWork` over `unquotedSegments`: launcher words in a here-document body written to a file read as a subagent's heavy run |
| `hook-existing-patterns-false-positive` | 2026-11-14 | `bashTestDeletion` (`readDeletionWords` adds every here-document word): the word `rm` in a note appended to a session state file read as deleting the test paths it names |
| `hook-existing-patterns-false-positive` | 2026-11-14 | `testPath` matches `_test.go` in any tree: deleting an untracked scratch copy under `tmp/`, and moving a test file aside, read as deleting a test |
| `hook-existing-patterns-false-positive` | 2026-11-16 | `bashSystemTmp` over `namesSystemTmp`, and `heavyWork` again: a `/tmp/` path and a `go build` line quoted as prose in a here-document body `cat` writes to session scratch read as `/tmp` access and a subagent's build |
| `hook-existing-patterns-false-positive` | 2026-11-19 | `bashGovernedWrite` over the `governed*` patterns: `plan/` or `ai/rules/` matched anywhere in a path, so an in-place edit of `internal/le/ai/rules/digest_test.go`, and a `./le commit create` body quoting that edit, read as writes to the rule tree |
| `hook-existing-patterns-false-positive` | 2026-11-20 | `bashGovernedWrite` over the `governed*` patterns: a `sed` search pattern naming a `plan/` path read as a write to `plan/` while every operand was under `internal/` |
| `hook-existing-patterns-false-positive` | 2026-11-20 | `bashLossyPipe`: a `./le commit create` body string quoting `./le go lint run scope` read as an expensive command filtered through `grep` |
| `hook-existing-patterns-false-positive` | 2026-12-12 | `ownerRecordTokenNamed`: an unreadable token in a `python3` here-document body (`` {/`,{} ``) read as naming `tmp/spec-design` |
| `hook-existing-patterns-false-positive` | 2026-12-16 | `bashOwnerRecord` over `ownerRecordNamed`: a `python3` here-document editing `internal/le/site/*_test.go` read as naming `tmp/spec-design/` |
| `hook-existing-patterns-false-positive` | 2026-12-17 | `bashOwnerRecord` over `ownerRecordNamed`: a plain `cp` of a browser test file to the scratchpad read as naming `tmp/spec-design/` |
| `hook-existing-patterns-false-positive` | 2026-12-22 | `bashSystemTmp` over `namesSystemTmp`: the text `/tmp/` in a string of a `python3` here-document program read as `/tmp` access |
