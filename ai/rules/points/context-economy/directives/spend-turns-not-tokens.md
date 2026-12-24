---
kind: note
level:
stage:
rationale: ai/rationale/context-economy.md
---
**Every API turn re-feeds the whole context.** Batch independent shell commands in one call and independent tool calls in one turn; do not spend a turn re-checking what a prior result already answered (`wc -l` before reading, duplicate `ls`, re-reading digested files). Read files once at the needed line range (located via `./le go symbols list`), and filter `<persisted-output>` files (>33KB) with `grep` or `sed -n` instead of reading them whole.
