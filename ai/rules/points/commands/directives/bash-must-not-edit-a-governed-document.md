---
kind: directive
level: MUST NOT
stage:
rationale: plan/journal/gate-excludes-part-of-its-population.md
---
- **Files under `plan/` or `ai/rules/` MUST NOT be written from Bash**—use the Write/Edit tool so native write checks run. Answer a false refusal with `ZE_ADMIT_GOVERNED_WRITE="<reason>"` rather than rewording; deliberate renames use `ZE_ADMIT_GOVERNED_WRITE="rename <old> to <new>"`.
