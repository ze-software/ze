---
kind: directive
level: MUST
stage:
---
**Every paragraph or table in `docs/`, `ai/patterns/`, `features/`, or `ai/doors/` that carries a factual claim about syntax, field names, behavior, or data structures MUST carry a source anchor, written `<!-- source: <relative-path> -- <symbol-or-topic> -->` after that paragraph or row.** One anchor per factual paragraph or table, never per sentence and never per file. It MUST NOT sit inside a fenced code block, because an HTML comment renders as visible text there. Put it after the closing fence. Those four trees are the exact `anchorDirs` validated by `./le doc index check`.
**When you edit a page you MUST verify its existing anchors and fix a stale one, and when you change code you MUST check whether a doc anchors the changed file and update the claim that is now wrong.** You MUST run `./le doc check all` (which includes `./le doc check hierarchy`) on demand after editing any file under `docs/`, `ai/patterns/`, `features/`, `ai/doors/`, `standards/README.md`, or `ai/INDEX.md`, after adding or removing a plugin, or after touching a YANG `ze:command` declaration. `./le doc check all` is also a stage of `./le verify current` (`fullStages` and `fastStages`), which agents never run directly.
