---
kind: note
level:
stage:
rationale: ai/rationale/user-facing-errors.md
---
**Tag every `Warn`/`Error` log and report-bus raise with a registered doctor `code`** (and raise transient problems on the report bus under that code). Reserve `code` strictly for doctor codes — put protocol/exit codes under another key — and log non-faults at `Info` or `Debug`. Checked by `./le arch doctor-coverage check` (`docs/architecture/doctor-and-health-checks.md`).
