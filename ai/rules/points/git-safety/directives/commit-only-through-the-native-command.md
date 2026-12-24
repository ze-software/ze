---
kind: directive
level: MUST
stage:
rationale: ai/rationale/git-safety.md
---
**Every commit MUST go through `./le commit create`**, which uses a private index seeded from HEAD so shared-checkout edits from other sessions cannot leak into your commit; direct `git commit`, `git add`, `git rm`, `git restore --staged`, and `git stash` MUST NOT be run. Copy the exact printed `script=` path, read the message file, run it with `bash`, and report the SHA (`docs/contributing/committing.md`).
