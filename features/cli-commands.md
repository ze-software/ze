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
| Components | internal/plugins/signal/main.go, internal/component/ssh/ssh.go, internal/component/command, internal/component/cli/client/register.go, internal/component/cli/localclient, internal/component/cli/remote_session.go, internal/component/cli/remote_editor.go, internal/component/cli/remote_completer.go |
| Real-path tests | test/ui/ze-cli-local-render.ci, test/ui/cli-verb-daemon-dispatch.ci, test/ui/send-old-paths-are-refused.ci, test/ui/help-parent-node.ci, internal/component/cli/client/remote_terminal_test.go::TestLocalRenderInteractiveAuthenticatesOnce, internal/component/cli/client/remote_terminal_test.go::TestRemoteInteractiveLegacyRouterFailsClosed, internal/component/config/cli/edit_remote_test.go::TestStoredConfigEditUsesLocalRender |
| Docs | docs/features/cli-commands.md, docs/guide/cli.md |
| Doc review | 2026-12-31: replaced the retired `show interface` keywords with the pipes and subcommands that `ze-iface-interface-cmd.yang` declares, and checked the lifecycle words against `LifecycleCommand` and `execMiddleware`. Earlier, 2026-12-30: Switched interactive `ze cli` and live stored `ze config edit` to local `cli.Model` rendering over `ze-cli` (`localclient`, `RemoteModelSession`, `RemoteCompleter`, `RemoteEditorBackend`) with `$XDG_CACHE_HOME/ze/schemas/` caching and fail-closed `opererr` naming `ze ssh` on legacy routers; `ze ssh` keeps server-hosted SSH PTYs (`docs/guide/cli.md`, `docs/features/cli-commands.md`). Prior 2026-11-28: `command.Verbs` includes `create`, `update` and `send`. SSH `execMiddleware` maps bare lifecycle controls to canonical requests; the registered interface subcommands retain named selectors. |
| Defect review | 2026-10-07: open: the three Scope gaps specs; spec-cli-question-mark-cannot-be-typed closed on 2026-10-18 |
| Extra criteria | supported: a gate that every declared command path has a handler = none yet |

## Description

Protocol tools, config management, schema discovery, daemon control, AS topology graph, policy dry-run testing (`show policy test`). Interactive `ze cli` and live stored `ze config edit` render `cli.Model` locally over the `ze-cli` SSH subsystem (`localclient.RunLocalInteractiveSession`, `RemoteModelSession`, `RemoteCompleter`, `RemoteEditorBackend`) and fail closed naming `ze ssh` on routers lacking `ze-cli`, while `ze ssh` opens a server-hosted interactive SSH PTY and `ze cli -c` uses one-shot SSH `exec`. Registered operational commands use verbs such as `show`, `clear`, `request`, `create`, `update` and `send`. The bare forms are gone from the command tree, not aliased, so the dispatcher answers `unknown command` for `daemon reload`, `daemon status`, `daemon quit`, `bgp summary`, `system memory`, `interface rate` and the rest; the verb-first spellings are `request reload`, `show status`, `request halt`, `show bgp peer`, `show system memory`, `show interface rate`. Three exec verbs stay bare on purpose (`stop`, `restart`, `reboot`): the SSH exec middleware intercepts them before the dispatcher, which registers no key for them. `show interface` narrows and changes its view with pipes: `\| limit name <n>`, `\| limit type <t>`, `\| summary`, `\| errors`, `\| counters` and `\| extensive`; `scan` and `rate` stay subcommands. <!-- source: internal/component/iface/yang/ze-iface-interface-cmd.yang -- container interface --> <!-- source: internal/plugins/signal/main.go -- ExecCommand mapping and the removed spellings --> <!-- source: internal/component/ssh/ssh.go -- execMiddleware --> <!-- source: internal/component/cli/localclient/local_session.go -- RunLocalInteractiveSession --> <!-- source: internal/component/cli/remote_session.go -- RemoteModelSession, NewRemoteModelSession --> <!-- source: internal/component/cli/remote_completer.go -- RemoteCompleter --> <!-- source: internal/component/cli/remote_editor.go -- RemoteEditorBackend -->
