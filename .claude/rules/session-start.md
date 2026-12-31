# Session Start

**Blocking:** Complete before any work.
Rationale: `ai/rationale/session-start.md`

## Checklist

```
[ ] 1. Run `./le spec current` to see this session's claimed spec
[ ] 2. Read plan/<spec-name> (if a spec is claimed)
[ ] 3. Read per-spec session state (tmp/session/<YYYY-MM-DD>-<HHMMSS>/state/session-state-<spec-stem>-<SID>.md, located by `./le spec state current`) if exists
[ ] 4. Check git status
[ ] 5. If user provides a handoff: complete Receiving a Handoff (below) before any plan
[ ] 6. Before the first search, grep, or agent: read the page that documents the
       surface (`ai/rules/documentation.md`, always-on in `ai/rules/CORE.md`)
[ ] 7. Start working
```

`ai/META-DECISIONS.md` arrives with `AGENTS.md`, which includes it. If it is not
in context, read it before step 1: a question one of its rows answers is never
put to Thomas, and a new meta decision he states is appended there in the same
turn (`ai/rules/rule-precedence.md`).

The Go style guide is read before the first Go edit, not at session start: `ai/INSTRUCTIONS.md`, "Every session".

## Symbols

Resolve a Go symbol with the LSP tool, or with `gopls` from Bash where the
registry serves no LSP tool. Never read a whole file to find a symbol. The
`gopls` recipes and their costs are in `ai/rules/context-economy.md`.

## Receiving a Handoff

When the user provides a handoff document (structured state from a previous session):

1. **Enumerate every outstanding item** from the handoff into a table. Every AC, every task, every blocked item, every mistake noted. No filtering, no editorializing, no forming opinions about what matters.
2. **Present the enumeration** to the user. This is verification that nothing was dropped.
3. **Only then** propose a plan or ask about priorities.

| Banned | Why |
|--------|-----|
| Skimming for themes | Drops specific items that don't fit the narrative |
| Forming a plan before enumerating | Plan filters out items that seem hard or unfamiliar |
| Summarizing categories instead of listing items | "Data infrastructure" hides 5 specific ACs |
| Proposing action before the user confirms completeness | Commits to a direction before scope is agreed |

**Mechanical check:** count the items in your enumeration. Count the items in the handoff. If they don't match, you missed something.

**When Thomas is away** (he set a goal spanning several phases and said so),
steps 2 and 3 do not stop the session: write the enumeration into the per-spec
session state file and carry on under the handoff's plan. He checks
completeness there.

## Session Focus

Do not switch to a different line of work without confirming with the user first.
When the original task is done (e.g., spec closed), stop and ask "What next?" instead
of picking up other uncommitted work. "Continue what you were doing" means the stated
goal, not "find more things to do."

**One spec per session.** Finish it in this session. When the context fills up,
write the per-spec state file and go on: the harness compacts by itself, and the
session recovers from that file. Never start another session for it
(`ai/META-DECISIONS.md`, "How agents work").
The spec a session supervises may still have its agents run its child specs, or
the specs its work depends on, each under the agent's own claim and inside the
WIP cap (`ai/META-DECISIONS.md`, "How agents work").
