---
kind: note
level:
stage:
---
**Prove real interoperability and the stated goal, not just that code runs without error.** Wire-protocol changes need an interop test against another implementation (skipping only pure internal refactors, config-only changes, or peerless tooling), and every spec's Goal Validation table cites concrete evidence per goal (peer scenario, `./le perf` output, full-path `.ci`/`.et`, hex/JSON assertion, fault scenario, or negative security test)—never "tests pass" or "looks correct" (`docs/architecture/testing/interop.md`).
