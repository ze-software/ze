---
kind: directive
level: MUST
stage:
---
- **Prefer deterministic waits over sleeps** (`fixture.Poll` around `fixture.Dispatch`, SDK readiness callbacks, contexts, `wait_until` / `dispatch_until`; observer peer-wait guards enforce this in `internal/test/fixture`).
- **Any remaining sleep MUST carry `// sleep(<kind>): <reason>` naming a checkable mechanism** (enforced by `./le doc wiring` and edit hooks; closed kinds and ratchet in `docs/architecture/testing/ci-format.md`).
