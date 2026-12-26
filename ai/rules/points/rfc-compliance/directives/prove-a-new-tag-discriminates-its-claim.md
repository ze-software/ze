---
kind: directive
level: MUST
stage:
---
**Every new RFC tag, and every tagged test whose behavior or claim changes, MUST carry a fresh discrimination record in the same commit** (unless `{lower-layer}`, where a positive observation suffices). Because no gate can read a sentence, the proof is a recorded break of the producer under which the tagged test goes red (`./le rfc record`, verified by `./le rfc check`, run by the main thread). **A new or changed Go unit-carrier proof whose producer `gomu` can mutate MUST take `route mutant`, and an existing `mutant` cover MUST NOT downgrade to `revert`** (`.ci` and interop carriers with a `citation`, and unmutatable unit producers, keep `route revert`). **The claim MUST match what the test body actually checks and nothing wider** (`docs/contributing/rfc-conformance-gates.md`).
