---
kind: directive
level: MUST
stage:
---
**Before you claim an interop or functional test validates a change, you MUST revert the change, rebuild the artifact the test drives (the container image, the daemon binary) so the revert takes effect, confirm the test goes red, restore the fix, confirm green, and record the red result.** A test added to already-working code never had a red phase, so its discrimination is unproven until you force one. The vacuity traps and their tells are in `docs/architecture/testing/interop.md`. Where the carrier holds an `RFC requirement:` tag, that walk MUST be run by `./le rfc record`, which performs it, refuses to write a red it did not observe, and stores the result in `standards/rfc/discrimination/<stem>.json` for `./le rfc check` to re-verify on every run. The main thread runs the rebuilds and the test runs of this walk, and an agent lists them as owed commands.
