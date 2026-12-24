---
kind: note
level:
stage:
rationale: ai/rationale/no-partial-completion.md
---
**Judge completion against agreed acceptance criteria and real entry points.** Wire every new exported symbol into a non-test caller first (unused symbols leave the feature unfinished; `./le doc wiring` checks structural wiring). Read the diff hunk by hunk, update every public page the change reaches (`ai/rules/documentation.md`), preserve unrelated unfinished changes, and distinguish tested, unverified, and unimplemented behavior in your report.
