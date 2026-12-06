# Spec: ze-user-store-ownership-and-drop-order

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Correctness defect in the shipped binary: starting `ze start <file>` as root with `ze.user` set opens or creates `<dir>/database/` as uid 0 before `dropPrivileges()` switches euid, so post-drop `secureNode` checks reject store writes (`bootRecord.Start`, commits, `statestore`) with `ErrPermissions`, and `joinDeclaredPlugins`/`eng.Start` fork plugins while still root. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

When `ze start <file>` starts as root with `ze.user` configured:
1. `cmdStart` (`cmd/ze/ze_core_start.go`) opens or creates `<config-dir>/database/` as uid 0 (mode `0700`) before `dropPrivileges()` runs in `hub.runYANGConfig` (`cmd/ze/hub/main.go`). After `dropPrivileges()` switches effective UID to `ze.user`, every post-drop store write (`bootRecord.Start`, commits, `statestore`, reloads) enters `secureNode` (`internal/component/config/storage/tree.go`), which refuses any inode whose owner UID (`0`) differs from `os.Geteuid()`.
2. `joinDeclaredPlugins` and `eng.Start` run before `dropPrivileges()`, so initial external plugins are forked while root (contradicting `internal/component/hub/yang/ze-hub-conf.yang` and `cmd/ze/hub/main_system.go` comments).

Found during research of `spec-privilege-drop-keeps-capabilities` (2026-12-06; now closed, see `docs/architecture/system-architecture.md`, "Privilege Dropping (ExaBGP Pattern)"). Separated per owner decision so capability retention lands cleanly first.

## Required Reading

- [ ] `ai/doors/system.md`, `ai/doors/hub-engine.md`, `ai/doors/core.md`
- [ ] `docs/architecture/storage-backends.md`, `docs/architecture/hub-architecture.md`

## Current Behavior (MANDATORY)

- [ ] `cmd/ze/ze_core_start.go` - `cmdStart`, `openExplicitStore` opens/creates `database/` before entering `hub.run`.
- [ ] `cmd/ze/hub/main.go` - `runYANGConfig` runs `joinDeclaredPlugins`, `eng.Start`, and `writePIDFile` before `dropPrivileges`, and `bootRecord.Start` after.
- [ ] `internal/component/config/storage/tree.go` - `secureNode` requires `int(st.Uid) == os.Geteuid()`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `container-build-leaves-root-owned-scratch.md` | 2026-12-06 | `cmdStart` opens `database/` as root before `dropPrivileges` switches euid to `ze.user` |
