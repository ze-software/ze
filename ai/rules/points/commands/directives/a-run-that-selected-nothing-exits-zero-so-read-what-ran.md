---
kind: note
level:
stage:
rationale: ai/rationale/commands.md
---
**Read the test log for the test's own name—never trust exit code 0 alone.** An empty or all-skipped test selection answers `examined nothing` and exits 3 (`-h`/`help`/`--list` stay 0), and mistyped non-runner commands exit 2. Rebuild `le test` (not just `ze`) whenever a functional fixture changed, because fixture lookup runs in the runner's own binary.
