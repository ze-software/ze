---
kind: note
level:
stage:
rationale: ai/rationale/user-facing-errors.md
---
**Build operator refusals with `internal/core/opererr`** (`plugin.OperatorErrorResponse` for daemon commands): problem, why it matters, and the exact fix command alone on the last line (for built-in peer-guard startup refusals lacking a modeled `selector` leaf, end with `fix: Contact your Ze maintainer for a corrected build.`). Add wrapping context only on the first line without repeating existing prefixes. Checked by `./le arch operator-error check` and `./le arch error-wrap check` (`docs/architecture/cli/error-surface.md`, `docs/contributing/ze-go-style.md`).
