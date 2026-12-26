# RFC Compliance (every protocol, not just BGP)

**When:** writing, changing, reviewing, or testing any protocol-implementing code, for any RFC Ze implements
**Severity:** blocking
**Related:** rfc-conformance, testing, interop-and-goal-validation

## Directives

**Every protocol Ze speaks follows its RFCs on the default path—RFC compliance is the baseline, not a ceiling on explicit operator overrides.** Explicit extensions or raw-octet options stay supported without making the compliant default fail conformance, and RFC work never removes features to raise a score. Put `// RFC NNNN Section X.Y: "quoted requirement"` directly above enforced MUST/MUST NOT rules, keep wire-format ASCII diagrams with byte offsets and RFC references in protocol code, and read `ai/rules/rfc-conformance.md` before editing protocol code, `standards/rfc/short/`, or RFC-tagged tests.

**Every new RFC tag, and every tagged test whose behavior or claim changes, MUST carry a fresh discrimination record in the same commit** (unless `{lower-layer}`, where a positive observation suffices). Because no gate can read a sentence, the proof is a recorded break of the producer under which the tagged test goes red (`./le rfc record`, verified by `./le rfc check`, run by the main thread). **A new or changed Go unit-carrier proof whose producer `gomu` can mutate MUST take `route mutant`, and an existing `mutant` cover MUST NOT downgrade to `revert`** (`.ci` and interop carriers with a `citation`, and unmutatable unit producers, keep `route revert`). **The claim MUST match what the test body actually checks and nothing wider** (`docs/contributing/rfc-conformance-gates.md`).

## Full RFC Coverage

**Shipped capabilities comply with their RFCs; missing RFC features can wait until after the first release** (`ai/META-DECISIONS.md`). Claim a missing Linux primitive only with evidence, and prove capabilities through real entry points and interop—not isolated encoders or unfinished helpers.

**An absent requirement of an implemented RFC is owed work, never a permission question.** Never ask Thomas what the RFC answers; where it is silent or unclear, have a research agent (never the code writer, per clean-room engineering) read FRR and BIRD to pick the interoperable choice. Ask only for a proven Linux limit, a scope exception beyond release timing, or an unresolvable FRR/BIRD disagreement. Preserve prior owner decisions and unfinished code.

**Fix false public support claims immediately to match what evidence proves**, rather than waiting for future tests or code. Keep implemented-and-tested, implemented-but-unverified, and unimplemented capabilities distinct in every report.
