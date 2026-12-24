---
kind: note
level:
stage:
---
**RFC-tagged test layout and accounting:**
- **Pair positive and negative exact-outcome tests** on every gated requirement (floors like `GreaterOrEqual(TreatAsWithdraw)` pass when code over-reacts with `SessionReset`).
- **Derived RFC artifacts stay untracked** (`ai/RFC-REQUIREMENTS.md`, `standards/rfc/requirements/`, `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt`, `docs/features/rfc-status.md`); never regenerate or commit them after moving or editing tags. Carriers, evidence kinds, and derived tiers live in `docs/contributing/rfc-implementation-guide.md`.
- **`functional/verify` means "runs when the change set reaches that suite",** not "runs on every gating pass"; run the owning suite directly when you need that `.ci`'s evidence.
- **Name single-RFC test files `rfcNNNN_<topic>_test.go`** (or mark `// RFC naming: untagged -- <reason>` on its own line; multi-RFC files take any name claiming no absent RFC). Move misnamed files with `./le rfc move from <old> to <new>` so discrimination records and audit verdicts stay linked (`docs/contributing/rfc-conformance-gates.md`, "Test file names").
