---
kind: directive
level: MUST NOT
stage:
rationale: ai/rationale/principles.md
---
**A value that is silently wrong MUST NOT be reachable: code that cannot answer MUST say so rather than returning zero, nil, false, empty, or a default.** Callers cannot distinguish a real zero from a hidden failure (silent type-assertion miss, external-plugin no-op, zero-hit search read as absence, stub-passing test). **A zero another branch relies on as a permission guard MUST be named as one**, or a legitimate zero disables the guard silently.
