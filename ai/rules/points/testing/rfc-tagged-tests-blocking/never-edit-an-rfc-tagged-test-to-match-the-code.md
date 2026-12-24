---
kind: directive
level: MUST
stage:
---
- **A test carrying an `RFC requirement: <id> <polarity>` tag MUST NOT be edited to match the code.** It backs a public claim in `docs/features/rfc-status.md` (`./le rfc check`). Fix the code instead.
- **Changes to an RFC-tagged test MUST get prior approval from an independent `ze-test-judge` agent** (checking only against the cited RFC text, never escalated to Thomas) recorded via `./le rfc approve unit <package>.<TestName> reason "<verdict>"` in `tmp/commit-rfc-approved-<session>.md` (carried as an `RFC-approved:` trailer and consumed on land).
