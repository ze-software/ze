# Interop Testing and Goal Validation

**When:** implementing or changing protocol behavior, and when validating that a spec's stated goals are met
**Severity:** blocking

## Directives

**Prove real interoperability and the stated goal, not just that code runs without error.** Wire-protocol changes need an interop test against another implementation (skipping only pure internal refactors, config-only changes, or peerless tooling), and every spec's Goal Validation table cites concrete evidence per goal (peer scenario, `./le perf` output, full-path `.ci`/`.et`, hex/JSON assertion, fault scenario, or negative security test)—never "tests pass" or "looks correct" (`docs/architecture/testing/interop.md`).

**Name interop scenario directories; never number them.** Numbers collide across specs and leave unreadable holes when deleted, whereas the directory name is the selector `interoplab.Discover` and `./le test integration` match.

**A test written against already-working code proves nothing until you watch it fail.** Revert the fix, rebuild the artifact it drives, confirm red, restore and confirm green, and record the red (via `./le rfc record` for RFC-tagged carriers; the main thread runs the rebuilds and tests).

**Verify peer behavior before asserting it in an interop check—clean-room.** A research agent reads the lab peer's source and reports the function and behavior; the agent writing the check works from that report and never opens the peer's source (`ai/META-DECISIONS.md`).
