---
kind: note
level:
stage:
rationale: ai/rationale/planning.md
---
**Match the agent to the artifact it produces, and reuse live context where clean-room and review rules allow.** `ze-read` produces reports; `ze-work` writes files. Continue a spawned agent via `SendMessage` so research flows into implementation or a review finding flows into its fix without rediscovering context—except never continue an agent that read external implementation source (FRR/BIRD/freeRtr) into writing Ze code/tests/YANG, and never continue an author into reviewing its own work.
