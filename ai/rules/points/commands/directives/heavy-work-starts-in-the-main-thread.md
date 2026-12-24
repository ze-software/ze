---
kind: directive
level: MUST NOT
stage:
rationale: ai/rationale/precommit-verify.md
---
- **Subagents read, review, and edit; they MUST NOT run tests, builds, `go vet`, lint, formatters, `./le job run`, `./le rfc record`, or generators.** They end their report with an `Owed commands` list (exact command, what it proves, expected result).
- **The main thread runs owed commands one CPU-heavy job at a time after checking `./le job report`** (slots, waiters, load, memory, and disk—low load alone can still OOM), sending non-blocking work to agents while slots are busy. Commit once scoped owed commands pass (`ai/META-DECISIONS.md`, "Ze is pre-release").
