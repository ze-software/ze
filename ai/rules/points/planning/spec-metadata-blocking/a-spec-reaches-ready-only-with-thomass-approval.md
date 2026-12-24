---
kind: directive
level: MUST
stage:
---
**A spec MUST reach `ready` only from the main session, after `./le spec design check` passes and an independent `ze-design-judge` approves it.** During design, ask Thomas all open questions and show a high-level summary on screen of what you are going to do (concrete configuration or API examples and a high-level integration diagram); once answered and judged clean, move straight to `ready` and implement with no manual terminal-approval command. If Thomas is marked away from keyboard, carry on and give him that high-level presentation when he returns (`docs/contributing/spec-workflow.md`).
