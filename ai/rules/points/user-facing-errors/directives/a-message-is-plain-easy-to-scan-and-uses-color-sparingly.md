---
kind: note
level:
stage:
rationale: ai/rationale/user-facing-errors.md
---
**Check host prerequisites up front and write plain, scannable messages.** Refuse missing host programs, kernel features, or policies before starting work rather than failing halfway; diagnose daemon dependencies in `ze doctor`. Order messages problem -> why it matters -> fix command on its own line in Simplified Technical English (`ai/rules/writing.md`). Use color sparingly (`docs/architecture/cli/color-system.md`), never as the sole carrier of meaning, and respect `slogutil.UseColor` (`NO_COLOR`, `TERM=dumb`, non-TTY writers, and JSON output).
