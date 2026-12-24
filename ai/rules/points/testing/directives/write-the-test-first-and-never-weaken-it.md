---
kind: directive
level: MUST
stage:
---
- **A test MUST exist and fail before the code that satisfies it is written.** A test that passes immediately proves nothing until strengthened.
- **Acceptance criteria MUST name positive observable behavior and any permitted survivors with their reason** (checked by `ze-spec` design judgment; absence-only assertions pass when every input is dropped).
- **A red test means the code is wrong.** You MUST NOT weaken, skip, retarget, or delete `*_test.go`, `.ci`, or `.et` content without prior approval from an independent `ze-test-judge` agent.
- **Unit tests alone MUST NOT claim a user-facing change done:** pair them with a `.ci` or `.et` exercising the operator entry point (`docs/functional-tests.md`).
- **Platform-limited tests MUST use `//go:build linux` or `t.Skip` with a reason, never a widened assertion accepting both outcomes.**
