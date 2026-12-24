---
kind: note
level:
stage:
rationale: ai/rationale/commands.md
---
**Read the test log for the test's own name—never trust exit code 0 alone.** A mistyped suite, verb, or selector prints usage and exits 0. Rebuild `le test` (not just `ze`) whenever a functional fixture changed, because fixture lookup runs in the runner's own binary.
