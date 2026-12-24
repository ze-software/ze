---
kind: note
level:
stage:
rationale: ai/rationale/context-economy.md
---
**Keep every subagent command under five minutes.** A subagent's prompt cache expires at five minutes, so a longer call forces a full-context rewrite on return.
