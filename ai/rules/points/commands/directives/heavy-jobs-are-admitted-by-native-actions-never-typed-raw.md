---
kind: directive
level: MUST NOT
stage:
---
- **`go test`, lint, and `le test` runners MUST NOT start raw from Bash** (heavy `./le` actions take their own slot; raw commands use `./le job run label <label> [quiet] command <argv...>`). Use `quiet` instead of manual redirects and greps so full logs stay intact in session scratch. One-off bypasses require `ZE_ADMIT_RAW="<reason>"` (main thread only).
