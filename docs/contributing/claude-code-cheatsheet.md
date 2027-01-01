# Claude Code Cheat Sheet

Ze uses [Claude Code](https://claude.ai/code) for development. These slash commands
are available inside Claude Code when working in the ze repository.

## Get help without running a skill

Append `help`, `--help`, `-h`, or `?` to any development skill. For example,
`/ze-commit help` explains how to select changes and what the skill commits. It
creates no script and makes no commit. `/ze-status ?` lists the available views
without checking the working tree.

The agent reads the skill source and explains its purpose, arguments, defaults,
and effects with an example. The entire argument must request help. `help ?`
and `help !` work, while a path containing `help` remains an ordinary argument.
If a topic or path is literally named `help` (such as Ze's `help` subsystem),
qualify the path (for example, `/ze-explore internal/plugins/help`).
<!-- source: internal/le/ai/sync/ai.go -- instructionFor -->

## Quick Reference

| Command | What it does |
|---------|-------------|
| `/ze-status` | Get a four-line task briefing or, with no active task, a project overview. See Session management for all views. |
| `/ze-explore <topic>` | Find and read all files related to a topic |
| `/ze-spec` | Create or resume a spec (design document for a task) |
| `/ze-design` | Stress-test a design through structured decisions |
| `/ze-disposition [stem\|stale]` | Before picking up an old spec: does it still belong in `main`? One verdict per spec, recorded in it |
| `/ze-audit` | Pre-implementation: what code already exists for this spec? |
| `/ze-implement` | Implement a spec end-to-end (TDD, review loops, docs) |
| `/ze-verify` | Main thread only: run the scoped tests for what changed, in the main checkout, and report results; it never runs any `./le verify` command |
| `/ze-debug` | Investigate failing tests with parallel hypotheses |
| `/ze-review` | Quick single-pass code review of uncommitted changes |
| `/ze-review-deep` | Multi-agent exhaustive review (up to 11 specialized agents) |
| `/ze-review-spec` | Post-implementation: did we build what the spec says? |
| `/ze-review-docs` | Documentation accuracy, completeness, and quality |
| `/ze-commit` | Commit the named changes through a scoped commit script from `internal/le/commit.Answer`, run at once; no verification (`/ze-commit-check` adds it) |
| `/ze-handoff` | Generate a handoff document for the next session |
| `/ze-rex [run\|serve\|continue\|remote]` | Inside the Rex terminal: run work in a pane, start another session when Thomas asks for one, or test on the other development machine |
| `/ze-coordinator` | Coordinate the agents that run at the same time: unblock them, and keep disk, memory and compiler slots available. It does none of their work |
| `/ze-rfc` | Generate an implementation summary from an RFC |
| `/ze-find-alloc` | Scan encoding paths for allocations that should use buffers |
| `/ze-fix-alloc <file:line>` | Convert a specific allocation to buffer-writing |
| `/ze-extract <src> <dst> <symbols>` | Move Go symbols between files |
| `/ze-hunt [path]` | Sweep the tree for recorded bug classes (silent fall-through, seqnum ordering, unenforced lock contracts, count-asserts) and triage each hit |
| `/ze-update-report` | Draft a customer-facing Zeledon update report, update gh-pages, and post the approved `ze-news` messages |

<!-- source: ai/skills/ze-status.md -- Choose one view -->
<!-- source: ai/skills/ze-review-deep.md -- Select agents -->
<!-- source: ai/skills/ze-commit.md -- scoped commit workflow -->
<!-- source: internal/le/commit/actions.go -- Answer -->
<!-- source: ai/skills/ze-update-report.md -- update report drafting, site update, and Discord post workflow -->

## Typical Workflows

### Contributing a new feature

```
/ze-explore <area>         -- understand what exists
/ze-spec                   -- write the spec (design, ACs, test plan)
/ze-audit                  -- check what's already implemented
/ze-implement              -- TDD implementation with built-in reviews
/ze-verify                 -- run the scoped tests the change reaches
/ze-review-deep            -- multi-agent review before submission
/ze-commit                 -- prepare the commit
```

### Fixing a bug

```
/ze-debug                  -- paste test output, get parallel investigation
/ze-verify                 -- confirm the fix with the tests it reaches
/ze-review                 -- quick review of the fix
/ze-commit                 -- prepare the commit
```

### Publishing an update report

```
/ze-update-report          -- draft from shipped work, update the website, then post after approval
```

The command owns the Discord approval gate, the Product Manager Zeledon voice rules, the gh-pages regeneration path, and the homepage/feed checks.
<!-- source: ai/skills/ze-update-report.md -- hard gates, publish phase, and site update phase -->

### Reviewing changes

```
/ze-review                 -- quick single-pass (~2 min)
/ze-review-deep            -- exhaustive multi-agent review
/ze-review-deep branch     -- review current branch vs main
/ze-review-spec            -- check implementation matches spec
/ze-review-docs            -- check docs match code
```

### Session management

```
/ze-status help              -- show usage without checking the project; --help, -h, and ? also work
/ze-status                   -- current task and next action, or project overview with no active task
/ze-status full              -- what did this session do or skip?
/ze-status progress [spec]   -- which step of the named or claimed spec is incomplete?
/ze-status project           -- what needs attention across Ze, even during a task?
/ze-handoff                  -- prepare state for a new session
```

You can also give `/ze-status` a spec name or path for a briefing on that spec,
or pass a spec to `/ze-status progress` without claiming it. All views are
read-only. The full debrief reports only the current session and does not
recommend a next action.
<!-- source: ai/skills/ze-status.md -- Choose one view, Full session debrief -->

## Review Family

The four review commands serve different purposes:

| Command | Scope | Depth | When to use |
|---------|-------|-------|-------------|
| `/ze-review` | Uncommitted changes | Single pass, ~2 min | Quick sanity check |
| `/ze-review-deep` | Uncommitted or branch | Up to 11 parallel agents | Before merge or commit of significant work |
| `/ze-review-spec` | Selected spec | Spec vs code comparison | After implementing a spec |
| `/ze-review-docs` | `docs/` directory | Accuracy and completeness | Periodic documentation audit |

A finding keeps its ID across review rounds. For example, if `code-2` reports
that a reload test is missing, the next reviewer checks whether the new test
exercises reload. The reviewer reports `code-2` as resolved with evidence or
keeps it open and explains what the test still misses.
<!-- source: ai/skills/ze-review.md -- Follow findings across rounds -->

## Where a Skill Lives

Each command above is a skill, and its text is one file: `ai/skills/<name>.md`.
Edit that file. A change to its body takes effect the next time the skill is
loaded, in every tool, with nothing to run.

Claude Code, Codex, OpenCode and Pi each look for skills in their own directory
(`.claude/skills/`, `.codex/skills/`, `.agents/skills/`). Those directories are
generated and git-ignored. Each holds one stub per skill: the skill's name and
description, and instructions to read `ai/skills/<name>.md` in full and answer
help requests before running the skill. Never edit a stub.
<!-- source: internal/le/ai/sync/ai.go -- stubOf, instructionFor -->

What each tool was seen to do with a stub, on 2026-11-13:

| Tool | Reads its stubs from | Follows the stub to the source |
|------|----------------------|--------------------------------|
| Claude Code | `.claude/skills/` | Yes: the next action after the stub was a full read of `ai/skills/<name>.md`, in the main session and in two fresh agents |
| Codex CLI 0.169.0 | `.agents/skills/` | Yes: it read the stub, then the whole source, and bound the argument it was given |
| OpenCode 1.19.4 | `.agents/skills/` and `.claude/skills/`, each skill listed once | Not run with these stubs: it discovered all 34, and no model was available to it that day. On 2026-11-14 OpenCode 2.2.5 loaded the operator's `ze` stub from `~/.agents/skills/`, then ran the command the stub names |
| Pi 0.73.1 | `.agents/skills/` (by its source) | Not run with these stubs: no model was available to it that day. On 2026-11-14 omp 18.16.0, the Pi-based agent on the proof host, read the operator's `ze` stub from `~/.agents/skills/`, then ran the command the stub names |

| You did | Run |
|---------|-----|
| Edited a skill's body | Nothing |
| Added, removed or renamed a skill, or changed its `name` or `description` | `./le ai sync update` |
| Cloned the repository, or saw "generated agent files are stale" at session start | `./le ai sync update` |

The sync refuses a skill file whose frontmatter lacks a `description`, or a
`name` equal to its file name, and says which line to add or edit. It removes
the stub of a skill that is gone. Any other file it finds in those directories
it leaves in place and names, with the command that deletes it if it is a
leftover. `./le ai sync check` names what is stale and writes nothing.
The file operations behind a stub live in `internal/core/skillstub`, which
`ze` may link as well as `le`: it writes a stub without following a link at
the stub's directory or file, and recognizes and removes a stub only by the
marker line its caller supplies.
<!-- source: internal/le/ai/sync/ai.go -- stubOf, clearLeftovers, Check -->
<!-- source: internal/core/skillstub/skillstub.go -- At, Write, OwnedBy, RemoveOwnedBy, Frontmatter -->
<!-- source: internal/le/ai/sync/report.go -- Report.Text -->

After its verdict, `./le ai sync check` prints one row per agent definition
under `ai/agents/`: its name, whether it omits the project instruction files,
and the rule payload it therefore starts with, in tokens. A definition whose
frontmatter sets `omitClaudeMd` starts with the agent rule set the start hook
hands it; one that does not loads the whole always-loaded payload. A new
definition that forgets the line costs that size at every start, and the row
shows it.

The row is read from the mirror in `.claude/agents/`, the copy the harness and
the start hook read, through the hook's own predicate (`ReadAgentStart`), and
each figure is the total `./le ai rules report payload` measures, never a
second count. A definition whose frontmatter names no agent of its own name
reads as omitting, the side that sends the rule set, and its row says so. A
source not yet mirrored gets a row with no figure and the command that writes
it. Loading the instruction files is a reported fact, never a failure: an
agent may be meant to load them. The check fails only when a payload some row
needs cannot be measured, because a part of it is missing, so no row prints a
figure for a set no agent starts with. `| json` carries the rows under
`agent-payloads`, each with `name`, `start`, `payload` and `tokens`.
<!-- source: internal/le/ai/sync/agentpayload.go -- checkWithPayloads, agentPayloads, payloadRow, AgentPayload -->
<!-- source: internal/le/ai/sync/harnesses.go -- DeclaredHarnesses, InspectHarnesses, HarnessGrants -->
<!-- source: internal/le/ai/rules/ruleset/agentstart.go -- ReadAgentStart, AgentStart -->
<!-- source: internal/le/ai/rules/artifacts.go -- Payload -->

After the agent payloads, `./le ai sync check` prints one row per synced harness
tree (`.claude/skills`, `.codex/skills`, `.agents/skills`) stating which
capabilities that harness actually receives: skill stubs, mirrored subagent
definitions, PreToolUse/PostToolUse hook enforcement (verified live against
`.claude/settings.json` for Claude and `.agents/hooks.json` for `.agents/`
(Antigravity)), and `@path` include expansion. `| json` carries those rows under
`harnesses`. Harnesses without hook enforcement rely on self-enforcing the rules
in `AGENTS.md`.

A skill body holds every step, instruction, prohibition, command and gate the
agent runs, because the whole body loads into that agent. The reasons, history
and examples behind a step may live in `ai/rationale/<name>.md`, the page named
after the skill, one `## ` section per reason. The step that needs a reason
names its section at that point, as the page path and the heading in double
quotes. A sentence moved to a page no step names is never read, so moving it
deletes it. `TestEverySkillRationaleSectionIsNamedByItsSkill` refuses a section
its skill does not name.
<!-- source: internal/le/ai/sync/rationale_test.go -- TestEverySkillRationaleSectionIsNamedByItsSkill -->

## Notes

- `/ze-commit` does **not** run `git commit` or `git add` as direct calls. It generates a message file and executable commit script through `internal/le/commit.Answer` and runs that script, which is what commits.
<!-- source: internal/le/commit/actions.go -- Answer -->
- `/ze-verify` runs in the main thread, which schedules every test on the shared machine: no subagent runs it. It runs the scoped tests for what changed and formats the output as a structured report. It never runs any `./le verify` command: GitHub CI verifies a pushed commit, and `./le verify current` is Thomas's release check.
- `/ze-review-deep` accepts arguments: path scope, agent names, or `branch` for branch review.
- `/ze-hunt` differs from the review family: the reviews look at the **diff**, `/ze-hunt` sweeps the **existing tree** for the recurring bug classes recorded in `plan/learned/RECURRING-PATTERNS.md`. Use it for periodic latent-bug sweeps, not for checking a change.
- All commands are read-only unless explicitly stated. Reviews report findings without making changes.
