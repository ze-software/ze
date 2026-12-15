# Spec: cli-view-word-followed-by-value

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Post-release investigation Thomas ordered on 2026-12-15: whether a view word followed by one value becomes a shorthand for every command. Nothing shipped depends on it; today the form is refused with a fix. |
| RFC gaps | - |
| Depends | `spec-cli-command-rationalization-families` |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

State: skeleton, an investigation. No design is decided here. The investigation answers the open questions below with evidence from the dispatcher and the command registry. The main session then takes the result to Thomas through `/ze-spec`, as a design for the form or as a recommendation not to build it. It runs after the first release.

## Task

Today one word typed after a command is judged in one order: a registered child command, then a view of the command (one of its pipe operations or pipe aliases), then the value of its default selector. The dispatcher rewrites the word into the pipe form in one place (`docs/architecture/api/commands.md`, `## Design decisions`, the 2026-12-09 rows on the default selector and on view words). Two words after a command are refused.

The question is whether a view word followed by one value should run the view narrowed by the command's default key. The rewrite would be the same one-place rewrite, applied to every command that has both a view and a default selector:

| Typed | Would run as |
|-------|--------------|
| `show bgp rpki roas 192.0.2.0/24` | `show bgp rpki \| limit prefix 192.0.2.0/24 \| roas` |
| `show bgp peer history edge1` | `show bgp peer \| limit peer edge1 \| history` |

`prefix` is the default key of `show bgp rpki` (the `DefaultSelector` of its Stage 1 command declaration, `internal/component/bgp/plugins/rpki/rpki.go`). `peer` is the default key of `show bgp peer` (`RegisterDefaultSelector`, `internal/component/bgp/plugins/cmd/peer/peer.go`).

**Ordering constraint.** `| limit` is pre-processing. A `| limit` typed after a view that replaces the command's answer (`| status`, `| summary`, `| count`, or a view of the command's own name) is refused, and the fix is the reordered line with the `| limit` first (`docs/architecture/api/commands.md`, `## Design decisions`, the 2026-12-12 row on `| limit` before a replacing view). So the rewrite places the `| limit <default key> <value>` stage before any view that replaces the answer, never after it. `| history` on `show bgp peer` is such a view (`ReplacesAnswer`). `| roas` on `show bgp rpki` is a pipe alias that expands to `| get roas`, and the plugin's own help example places the `| limit` after it (`show bgp rpki | roas | limit prefix 192.0.2.0/24`). The two examples therefore differ, and Q-3 asks how.

**Thomas's words (voice-transcribed, quoted as transcribed).** He asked about `show bgp rpki roa 192.0.2.0/24`: "why is not show bgp rpki roa 192.0.2.0/24 changed to show bgp rpki roa | limit <roa limit> 192.0.2.0/24 if the roa limit is the same as rpki it is the same as show bgp rpki | limit key 192.0.2.0/24 | roas". He was then asked whether a view word followed by one value should be rewritten this way for every command, and answered: "roas it is and do not do the second rewrite, write a spec to investigate this form after release". The main session read that answer in three parts. The view keeps the one name `| roas`, with no `roa` alias. The two-word form is not built now. This spec investigates the form after the first release. Those three parts are that reading, not his words.

### Open questions the investigation answers

| # | Question | What settles it |
|---|----------|-----------------|
| Q-1 | Can the value word conflict with a child command or a view? The first word is already a view, so what is the second word judged against: the command's children, its views, or only the type of the default key? For example, does `show bgp peer history summary` mean the peer named `summary`, or two views? | A census over the registry of every command that has both views and a default selector. For each one it lists the second words that collide with a child name or a view name |
| Q-2 | What do Tab completion and help show? Today Tab after `show bgp rpki roas ` offers nothing for a form the dispatcher refuses. Would it offer the default key's values? (The 2026-12-10 row of `docs/architecture/cli/command-completion.md` makes Tab complete a key's value where the key's type enumerates its values.) Would help list a third spelling beside the pipe and the one-word shorthand, with the pipe still the canonical one? | `docs/architecture/cli/command-completion.md` and the help generator, read against the form |
| Q-3 | Does the form apply to views that do not replace the command's answer? `\| capabilities` and `\| statistics` on `show bgp peer` are pipe aliases for a `\| select` over the row. `\| roas` on `show bgp rpki` is a pipe alias for `\| get roas`, and the plugin documents the `\| limit` after it. For such a view, does the rewrite place the default key's `\| limit` before the view or after it, and do the two orders give the same answer? Or is the form refused for such views? | The pipe partition's verdict on each order (`partitionPipeChain`), checked against the answer each order produces |
| Q-4 | Is the command's default key always the right key for the view's rows? `show bgp rpki aspas 64500` would take `prefix` as its key, and that key's type refuses an AS number, while `\| aspas` narrows by `\| limit asn`. Does a view need a default key of its own? Or is the form refused where the command's default key does not select the view's rows? | The per-command key types (the 2026-12-10 row on `\| limit` key types), read against each view's rows in the census of Q-1 |
| Q-5 | Which decision rows would change? The default-selector row forbids "two or more words taken as a selector value", and the view-word row forbids "two or more words taken as a view". Adopting the form amends both, and that is Thomas's decision | The rows themselves. The design phase quotes each one in a `departs` row |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - `## Design decisions`: the 2026-12-09 row on the default selector, the 2026-12-09 row on view words, the row on leftover words, the 2026-12-10 rows on key types, the 2026-12-12 row on `| limit` before a replacing view, and the 2026-12-13 row on former spellings
  → Decision: one word after a command is judged as a child, then a view, then the default selector's value, and is rewritten into the pipe form in one place.
  → Constraint: two words are refused today. A `| limit` after a replacing view is refused.
- [ ] `docs/architecture/cli/output-and-pipes.md` - "One word after a command: the default selector"
  → Constraint: the pipe stays the canonical spelling in help and documentation.
- [ ] `docs/architecture/cli/command-completion.md` - `## Design decisions`, the 2026-12-10 row on completing a `| limit` value
  → Constraint: Tab completes a key's value from that key's type, and offers nothing where the type enumerates no values (an IP prefix, an AS number).

**Key insights:**
- The rewrite lives in one place (`judgeTailWords`, `internal/component/command/tail_judgment.go`). A new form extends that judgment and touches no handler.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/command/tail_judgment.go` - `judgeTailWords` handles the one-word rewrites. A lone view word becomes its pipe stage (`isViewOf`, tried only when the tail is one word, covering pipe operations and pipe aliases). A lone value becomes a `| limit` stage of the default key (`selectorStage`). A tail of two or more words that holds a pipe operation is refused by `operationWordRefusal`, whose fix is the line in pipe form. The exception is an operation that takes no argument followed by a word that is not an operation: `leftoverRefusal` answers that line.
- [ ] `internal/component/bgp/plugins/rpki/rpki.go` - `commandDecls` declares `prefix` as the default selector of `show bgp rpki`. `pipeDecls` declares the `| limit` keys `prefix` and `asn`, and declares `| roas` as a pipe alias expanding to `get roas`, with the help example `show bgp rpki | roas | limit prefix 192.0.2.0/24`.
- [ ] `internal/component/bgp/plugins/rpki/rpki_command.go` - `showRPKICommand` reads no word typed after the command. The dispatcher rewrites or refuses every word before the command reaches the plugin.
- [ ] `internal/component/bgp/plugins/cmd/peer/peer.go` - `registerBgpPeerPipes` declares `peer` as the default selector of `show bgp peer`, `| history` as a view that replaces the answer, and `| capabilities` and `| statistics` as pipe aliases for a `| select`.

**Behavior to preserve:** every one-word rewrite and refusal that the 2026-12-09 rows define, and the pipe form as the canonical spelling.

**Behavior to change:** none is decided. The investigation decides whether to propose a change.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The one-place dispatcher rewrite of a view word | `internal/component/command/tail_judgment.go` `judgeTailWords`, `isViewOf`; `docs/architecture/api/commands.md` `## Design decisions`, the 2026-12-09 row on view words | Rewrites one word naming a view of the command into that view's pipe stage | Extended if the form is adopted: the same judgment takes a second word, with no second implementation of the view |
| The one-place dispatcher rewrite of the default selector | `internal/component/command/tail_judgment.go` `selectorStage`; `internal/component/command/command_scope.go` `RegisterDefaultSelector`; the 2026-12-09 row on the default selector | Rewrites one word into `\| limit <default key> <word>`, judged by the key's type | Extended if the form is adopted: the second word is judged by the same key type, and the `\| limit` stage is placed where Q-3 settles |
| The leftover-word refusal | `internal/component/command/tail_judgment.go` `leftoverRefusal`, `operationWordRefusal`; the row on leftover words in `## Design decisions` | Refuses any word left after the command's grammar and the rewrites, with a problem, a why and a fix | Stays the answer for every line the form does not take. The investigation names the lines it would stop refusing |
| The pipe partition's ordering check | `internal/component/command/pipe_partition.go` `partitionPipeChain`; the 2026-12-12 row on `\| limit` before a replacing view | Refuses a `\| limit` typed after a view that replaces the answer, and gives the reordered line as the fix | Constrains the rewrite: the partition must accept the line the rewrite produces, unchanged |

## Design documents

Derived at the design phase with `./le spec design documents spec plan/post-release/features/spec-cli-view-word-followed-by-value.md`. A skeleton investigation records no verdict.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| [page] | [section heading] | [what derived it] | "[verbatim span]" | [agrees / departs] | [why] |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A command line typed on any command surface (CLI, SSH, web, REST, gRPC, MCP), read by the dispatcher (`readDispatchLine`, `CanonicalLine`).

### Transformation Path
1. The dispatcher resolves the command and judges the words after it (`judgeTailWords`).
2. [To be settled by the investigation: where a view word followed by a value would be rewritten, and into which pipe order.]
3. The pipe partition builds the chain and hands the command its own operations (`partitionPipeChain`).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Dispatcher to command handler | The rewritten line in pipe form; no handler reads a positional word | No |

### Changed-Wire Census

**Search evidence:** [the investigation records whether any wire changes; a dispatcher rewrite that produces an existing pipe line changes none]

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| [format] | [role] | [source site] | [finding] | [disposition] |

### Integration Points
- `judgeTailWords` (`internal/component/command/tail_judgment.go`) - the one judgment a new form would extend.
- `partitionPipeChain` (`internal/component/command/pipe_partition.go`) - must accept the rewritten line unchanged.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [a view word and a value typed after a command] | → | [the dispatcher's tail judgment] | [named by the design, if the form is adopted] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| [named by the design, if the form is adopted] | [the rewrite and each refusal Q-1 to Q-4 settle] | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| [named by the design, if the form is adopted] | `test/.../*.ci` | [the two-word form and its pipe form answer the same] | |

## Implementation Steps

1. **Phase: Investigation** -- answer Q-1 to Q-5 with their sources, in this spec.
2. **Phase: Design** -- the main session takes the answers to Thomas through `/ze-spec`. Further phases exist only if he approves a design.

## Acceptance Criteria

These are the investigation's own criteria. Implementation criteria follow only if Thomas approves a design.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The investigation ends | Each of Q-1 to Q-5 has an answer in this spec with its source: a function, a census over the registry, or a decision row | None: every question is answered |
| AC-2 | The answers are in | The main session presents to Thomas, through `/ze-spec`, either a design for the form or a recommendation not to build it | None |

## Subsystems changed
- `internal/component/command` - the dispatcher's tail judgment, if the form is adopted

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Known Limitations
- This is an investigation only: nothing is built until Thomas approves a design.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] No code snippets
- [ ] Q-1 to Q-5 answered with their sources
- [ ] `## Design documents` derived and every decision row given a verdict

### TDD
These apply only if Thomas approves a design.
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] The targeted tests run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/command/` and `./le test unit pkg path ./internal/component/command/registrywalk/`, plus the functional tests the design names
