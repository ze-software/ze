# Plugin-Declared Pipe Aliases

## Meta

| Field | Value |
|-------|-------|
| Name | Plugin-Declared Pipe Aliases |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | internal/component/command/alias.go, pkg/plugin/rpc/types.go |
| Real-path tests | test/plugin/plugin-pipe-alias.ci, test/plugin/plugin-pipe-alias-collision.ci, test/plugin/plugin-pipe-alias-help.ci, test/plugin/plugin-pipe-alias-namespaced.ci, test/plugin/rpki-pipe-summary.ci, test/ui/plugin-pipe-alias-completion.ci |
| Docs | docs/features/formatting.md, docs/features/pipe-operators.generated.md |
| Doc review | 2026-12-31: `NewRemoteModelSession` reads the pipe chain in the client and receives no plugin alias from the daemon, the RPKI summary has seven counters, and the help command is `show command help`. |
| Defect review | 2026-10-07: audit found no open immediate spec against pipe aliases; journal rows naming a Component, not each re-verified here: zero-value-as-valid-answer.md:32 |
| Extra criteria | supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

A pipe alias names an operator chain, so `show host \| cpu` says what `show host \| get cpu` says. A plugin names an alias for its own commands in the `pipes` list of its Stage 1 registration, and the engine parses the expansion once at registration. The alias leaves the registry when the plugin stops, so a stopped plugin can start again. The pipe layer selects and re-sequences and never invents new fields, so a command that offers an alias MUST emit its aggregate fields beside its detail rows. Standard catalog operators such as `summary` cannot be declared as aliases. Instead, a plugin declares an entry with `argument` in place of `expansion` to override the operator in its own handler. `bgp-rpki` declares a `summary` override (`argument: "none"`) on `show bgp rpki`, so `show bgp rpki \| summary` skips serializing `cache-servers` and answers only its seven aggregate counters. A declared pipe operation reaches the handler in the `pipe` list of `execute-command` in the order typed, and the engine applies the rest of the chain to the answer. `show command help "<name>"` lists the aliases and operations a command answers to in its `pipe-operations` list, with the chain each alias stands for. A declared alias resolves wherever the daemon reads the chain: `ze cli -c`, SSH sessions (`ze ssh` included), a plugin's `dispatch-command`, MCP, REST, and gRPC. It does NOT resolve in an interactive `ze cli` or for an operational command typed in `ze config edit`, which read the chain in the client process. <!-- source: pkg/plugin/rpc/types.go -- PipeDecl, PipeOperation --> <!-- source: internal/component/command/alias.go -- RegisterPluginAliases, UnregisterPluginAliases, aliasBarriers --> <!-- source: internal/component/command/pipe_filter_plugin.go -- RegisterPluginPipeFilters --> <!-- source: internal/component/bgp/plugins/rpki/rpki.go -- pipeDecls, handleCommandWithPipes, summaryCommand --> <!-- source: internal/component/bgp/plugins/rpki/rpki_command.go -- showRPKICommand, overviewCommand --> <!-- source: internal/plugins/meta/cmd/help.go -- commandHelp --> <!-- source: internal/component/config/cli/cmd_edit.go -- sshCommandExecutor --> <!-- source: internal/component/cli/remote_session.go -- NewRemoteModelSession --> <!-- source: internal/le/cli/stdio/actions.go -- Answer -->
