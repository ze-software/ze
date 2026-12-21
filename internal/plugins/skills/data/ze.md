---
name: ze
description: Ze network OS overview and agent entry points.
---

# Ze

Ze is a network OS with its own BGP implementation, YANG-modeled config, and agent-facing tooling.

## Agent Entry Points

```sh
ze cli -c "show system diagnostics | json"
ze cli -c "show config validation <file> | json"
ze show diagnostic <diagnostic-code> [| json]
ze config fix --plan <file>
ze help ai '|' json
ze show skills
ze cli -c "show skill | limit name <name> [| recursive]"
```

Start with `show system diagnostics` in the CLI.
Over MCP, call `ze_show_system` with `{"action":"diagnostics"}` or read `ze://diagnostics`.
Run `ze cli -c 'show skill | limit name ze-diagnostics'` for the full runtime debugging playbook (crashes, hangs, reload history, plugin introspection, dataplane drift, firewall/BGP trace, bad packets, and live support bundles).

Driving ze over MCP instead of the CLI? Call the `ze_reference` tool (it appears
in `tools/list` on connect) for the same `ze help ai '|' json` reference. <!-- doc-links: ignore (JSON-RPC method name, not a path) -->

## Version-Matched Skills

Use `ze show skills` to discover skills bundled with this binary.
Use `ze cli -c 'show skill | limit name <name>'` to load the one relevant to your task.

## Agent Setup

At a shell, `ze create agent skill` sets an agent up: it installs the `ze` skill in each agent harness
it finds and, for Claude Code and Codex, a session-start hook that runs `ze show agent context`.
`ze show agent skill` checks the setup, and `ze delete agent skill` removes it.
