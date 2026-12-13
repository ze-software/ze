# AAA Command Schema (internal/plugins/aaa-cmd)

Embeds and registers the `ze-aaa-cmd` YANG command schema module (`show aaa accounting`), relocated out of the central show schema for plugin self-containment. Does not implement the `show aaa accounting` RPC handler (`internal/component/aaa/cmd`) or AAA backend evaluation (`internal/component/aaa`).

## Primary design document (read first)

- `docs/architecture/aaa-tacacs.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement, command ownership, and removal-test boundaries |
| `ai/doors/access-security.md` | AAA accounting semantics and security contracts |
| `docs/architecture/command-ownership.md` | Where command YANG modules live and what the removal test enforces |
| `docs/architecture/api/commands.md` | Command registry, YANG RPC bindings, and answer shapes |
| `ai/digests/aaa-auth.md` | End-to-end AAA authentication, authorization, and accounting flow |
| `ai/rules/plugins.md` | Plugin self-containment and command-ownership rules |
| `ai/rules/config.md` | YANG schema conventions and help text rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `yang` | Embeds and registers the `ze-aaa-cmd` YANG command schema module for `show aaa accounting` |
