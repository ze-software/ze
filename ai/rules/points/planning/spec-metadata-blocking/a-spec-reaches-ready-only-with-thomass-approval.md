---
kind: directive
level: MUST
stage:
---
**A spec MUST reach `ready` only from the main session, after `./le spec design check` passes and an independent `ze-design-judge` approves it.** Ask Thomas all open design questions during the design stage (with concrete configuration or API examples and a high-level integration diagram); once answered and judged clean, move straight to `ready` and implement with no manual terminal-approval command (`docs/contributing/spec-workflow.md`).
