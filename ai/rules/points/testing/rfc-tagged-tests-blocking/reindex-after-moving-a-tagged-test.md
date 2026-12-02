---
kind: directive
level: MUST NOT
stage:
rationale: ai/rationale/testing.md
---
- **A tagged test that is added, moved, deleted or re-tagged MUST NOT be followed by a regeneration, and `ai/RFC-REQUIREMENTS.md`, `standards/rfc/requirements/`, `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt` and `docs/features/rfc-status.md` MUST NOT be committed**: the five are derived and untracked (`internal/le/rfc/register.go`). Writing a tag carrier removes them, a command that names one rebuilds it, and `./le rfc check` reads the summaries and the tags rather than any generated file.
- **Which carrier a tag MAY live in, and what evidence kind and tier it earns, is `docs/contributing/rfc-implementation-guide.md`.** A tier is derived from the carrier and MUST NOT be declared by the test.
