---
name: ze-handoff
description: Write a self-contained handoff so a fresh session can continue this work, listing what is done, in progress and remaining, with concrete next edits. Use when ending a session with work left.
---

# Handoff

Generate a session handoff document for continuing work in a new session.

The output is a self-contained document that a fresh session can execute without re-reading the full codebase.

See also: `/ze-status full` (session detail), `/ze-status project` (project overview), `/ze-rex continue` (inside Rex, start another session from the handoff, when Thomas asks for one)

## Steps

1. **Read the spec:** Run `./le spec current`. If a spec is selected, read the spec file.
2. **Identify remaining work:** From the spec, conversation, and task list, enumerate:
   - What is done (committed or implemented)
   - What is in progress (uncommitted changes)
   - What is remaining (unfinished spec items, ACs without evidence)
   - What this spec will not do (its **Work Not Done** table, naming the spec that owns each item) and what this session skipped
3. **Identify files already handled:** List files that were read, understood, and don't need re-reading.
4. **Build the edit list:** For remaining work, produce concrete edits. Each edit must be:
   - File path with line range
   - Exact old text to replace (or "new section after line N")
   - Exact new text
   - Maximum 5 edits per handoff. If more remain, note "Phase 2 needed after these edits."
5. **Determine verification command:** What to run after the edits to confirm they work.
6. **Put spec-owned work in its spec, not in a handover** (`ai/META-DECISIONS.md`: work a spec owns, or will own, is recorded in that spec and never in a handover). For each remaining item a spec owns, write into that spec what the next session needs to start or resume it: its state, the approvals it holds, what it waits on and its next step. If no item is left that no spec owns, write no handover, and remove any handover whose items now all live in specs.
7. **Write and commit the handoff in `plan/handover/`** for the work no spec owns (`ai/META-DECISIONS.md`: a handover lives in `plan/handover/` and is committed in the turn it is written, never only in chat or a session directory). Name it `plan/handover/YYYY-MM-DD-<slug>.md` so concurrent sessions never collide on numeric prefixes, commit it through `./le commit create`, and present a concise link and summary using this format:

```
## Handoff

**Spec:** [name or "none"]
**Branch:** [branch name]
**Goal:** [1-2 sentences]

### Status
- Done: [bullet list]
- In progress: [bullet list]
- Remaining: [bullet list]
- Not done, and the spec that owns each item: [bullet list]

### Files Already Handled (don't re-read)
- [file list with one-line description each]

### Edits

EDIT 1: [file:lines]
- [Delete/Replace/Add]: [exact old text -> new text]

EDIT 2: [file:lines]
- [Delete/Replace/Add]: [exact old text -> new text]

...

### Then
[verification command with timeout]
```

## Rules

- Write only the specs that own the remaining work and the handover file under `plan/handover/`, and commit them via `./le commit create`; do NOT edit product code or unrelated files.
- Each edit must be self-contained -- no "update similarly", spell it out.
- Cite files and symbols (not bare line numbers) in prose; keep exact line numbers only inside fenced code blocks if quoting tool output (`ai/rules/writing.md`).
- Maximum 5 edits. Split into phases if more remain.
- Include what this spec will not do, so the next session knows what was intentionally left and which spec now owns it.

## Done when

Done when every spec-owned item is written into its spec and the handover file, if any work no spec owns remains, is written under `plan/handover/`, committed via `./le commit create`, and presented with its path, SHA, at most five self-contained edits, and a verification command.
