---
kind: note
level:
stage:
---
**Keep tests isolated, small, single-sourced, and replayable.**
- **Draft `.ci` tests in `test/draft/<suite>/`, never edit live `test/<suite>/` in place.** Other sessions run the live tree constantly and cannot separate half-written tests from real regressions. Always finish by promoting or deleting the draft, since `test/draft/` is gitignored and proves nothing (`docs/functional-tests.md`, "Writing a Test: Draft First").
- **One question per test, via the cheapest route that decides it** (unit test, then `.ci`, then lab). Keep a sequence (reload, lifecycle, CLI-to-wire) as one test; give new behavior a new test instead of appending to an existing one. Move every assertion when splitting, sending any flagged split to `ze-test-judge` (`./le test cost report` ranks heavy tests for triage, never as a verdict).
- **Read the single declaration of runner, harness, or lab rules** — never copy placeholder expansion, lab-wide settings, or fixture classifications into a second test file where they drift silently.
- **Replay interop checker changes over committed `testdata/` recordings (`interoplab.ReplayScenario`)** instead of relying only on Docker lab reruns (`docs/architecture/testing/interop.md`). Review recordings like fixtures: environment variable names only, zero secrets.
