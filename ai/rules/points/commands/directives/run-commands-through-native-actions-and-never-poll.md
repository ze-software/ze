---
kind: directive
level: MUST NOT
stage:
---
- **Run tests, builds, lint, and verification through their registered `./le` actions** (`docs/contributing/running-commands.md`). Bare `go test` omits Ze's build tags and bare `golangci-lint` inherits host defaults, producing phantom reds.
- **Polling loops MUST NOT be written**: background commands notify on exit. Where a poll is genuinely the only signal, wrap it in `timeout <seconds>`, wait at least 30 seconds between wakes, and stop as soon as its condition clears so it does not compete with tests for CPU.
