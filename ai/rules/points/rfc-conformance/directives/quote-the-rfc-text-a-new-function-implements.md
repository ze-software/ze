---
kind: note
level:
stage:
rationale: ai/rationale/rfc-compliance.md
---
**Tie new protocol code straight to its quoted requirement.** For functions added from 2026-09-24 (no backfill required for older code), put the quoted text above the implementing function or statement (`// RFC NNNN Section X.Y: "quoted text"`) and put the section reference at callers that apply or verify it (`// RFC NNNN Section X.Y`). For non-RFC contracts under `standards/<publisher>/short/`, use the summary's ID prefix in place of `RFC NNNN` (omitting `Section X.Y` when there are no sections).

Keep quoted sentences byte-exact, including their closing full stop inside the quote marks — never alter a quote to satisfy a comment-punctuation linter (`godot` in `.golangci.yml` exempts quoted text).
