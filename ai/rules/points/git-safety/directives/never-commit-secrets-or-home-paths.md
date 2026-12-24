---
kind: directive
level: MUST NOT
stage:
---
**Secrets, private keys, credential files, and local home-directory paths MUST NOT be committed.** `commit secrets check` refuses them at commit time; mark deliberate synthetic test fixtures with `secret-scan: allow`.
