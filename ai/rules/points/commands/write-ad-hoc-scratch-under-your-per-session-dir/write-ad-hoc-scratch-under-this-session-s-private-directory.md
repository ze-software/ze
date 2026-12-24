---
kind: directive
level: MUST
stage:
---
**Ad-hoc scratch MUST live under `$(./le session scratch ensure)`, never at the shared `tmp/` root**, where fixed names collide across sessions and nothing cleans them up.
