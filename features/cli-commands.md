# CLI Commands

## Meta

| Field | Value |
|-------|-------|
| Name | CLI Commands |
| Page | docs/features/cli-commands.md |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | partial |
| Scope gaps | declared commands without leaves (plan/release/fixes/spec-declared-commands-without-leaves.md) |
| Level | experimental |
| Components | internal/plugins/signal/main.go, internal/component/ssh/ssh.go, internal/component/command, internal/component/cli/client/register.go |
| Real-path tests | test/ui/cli-verb-daemon-dispatch.ci, test/ui/send-old-paths-are-refused.ci, test/ui/help-parent-node.ci |
| Docs | docs/features/cli-commands.md, docs/guide/cli.md |
| Doc review | 2026-12-30: Added `ze ssh` server-hosted interactive SSH PTY command (`docs/guide/cli.md`, `docs/features/cli-commands.md`). Prior 2026-11-28: `command.Verbs` includes `create`, `update` and `send`. SSH `execMiddleware` maps bare lifecycle controls to canonical requests; the registered interface subcommands retain named selectors. |
| Defect review | 2026-10-07: open: the three Scope gaps specs; spec-cli-question-mark-cannot-be-typed closed on 2026-10-18 |
| Extra criteria | supported: a gate that every declared command path has a handler = none yet |

## Description

Protocol tools, config management, schema discovery, daemon control, AS topology graph, policy dry-run testing (`show policy test`). Registered operational commands use verbs such as `show`, `clear`, `request`, `create`, `update` and `send`. The bare forms are gone from the command tree, not aliased, so the dispatcher answers `unknown command` for `daemon reload`, `daemon status`, `daemon quit`, `bgp summary`, `system memory`, `interface rate` and the rest; the verb-first spellings are `request reload`, `show status`, `request halt`, `show bgp peer`, `show system memory`, `show interface rate`. Three exec verbs stay bare on purpose (`stop`, `restart`, `reboot`): the SSH exec middleware intercepts them before the dispatcher, which registers no key for them. `show interface` reshaped its keywords too: `name <n> detail` and `name <n> counters` replace `detail <n>` and `counters <n>`, and `brief`, `scan`, `type`, `errors` and `rate` each answer a distinct question. <!-- source: internal/plugins/signal/main.go -- ExecCommand mapping and the removed spellings --> <!-- source: internal/component/ssh/ssh.go -- execMiddleware -->
