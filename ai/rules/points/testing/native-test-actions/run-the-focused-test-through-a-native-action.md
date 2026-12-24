---
kind: note
level:
stage:
---
**Run focused tests through native actions and keep failure signals unambiguous.**
- **Run focused checks, not bare `go test`:** use `./le test unit pkg path <dir>/ [run <regex>] [vet]` or a component group (`./le test unit bgp`), which supply the repo cache, feature tags, and `-race`. For flags the short form omits (`-v`, `-count`, benchmarks), use `./le job run label unit-pkg quiet command go test -race -tags "$tags" <package>` with `$tags` from `docs/contributing/running-commands.md` (never `PKG=`, which belongs to `./le test fuzz`).
- **Use stable scenario or Go test names, never numeric ordinals** (renaming an earlier fixture silently renumbers positions; `docs/architecture/testing/runner-architecture.md`).
- **Name real `slog` subsystems in `ze.log.<subsystem>`** (dots, hyphens, and underscores normalize together; unknown keys silently leave WARN).
- **Reproduction and observers:** pass `any-failure` to `./le test stress-repro run` for non-crash assertion flakes, and rebuild the isolated daemon/runner via `./le test functional <suite>` before trusting a no-build repro after code edits (never loop `functional gating` or `./le verify worktree`). Compiled observers return an error (emitting `ZE-OBSERVER-FAIL`) rather than printing and returning `nil`; prefer asserting production log lines (`expect=stderr:pattern=...` + `reject=stderr:pattern=...`).
