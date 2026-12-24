---
kind: note
level:
stage:
---
**Shared binaries belong to every running session.** Never hardcode `bin/ze` (ask the owning `./le test` action for the session-private path), never delete `bin/builds/*` or edit `bin/le` (use `./le rollback` if a build is bad), and never refresh `./le` by hand—it follows HEAD automatically. To probe uncommitted edits to `internal/le/` or report on them, run `./le --name session <command>`.
