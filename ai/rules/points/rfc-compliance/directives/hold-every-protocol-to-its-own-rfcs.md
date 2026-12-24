---
kind: note
level:
stage:
---
**Every protocol Ze speaks follows its RFCs on the default path—RFC compliance is the baseline, not a ceiling on explicit operator overrides.** Explicit extensions or raw-octet options stay supported without making the compliant default fail conformance, and RFC work never removes features to raise a score. Put `// RFC NNNN Section X.Y: "quoted requirement"` directly above enforced MUST/MUST NOT rules, keep wire-format ASCII diagrams with byte offsets and RFC references in protocol code, and read `ai/rules/rfc-conformance.md` before editing protocol code, `standards/rfc/short/`, or RFC-tagged tests.
