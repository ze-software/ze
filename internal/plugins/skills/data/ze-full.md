---
name: ze
description: Ze network OS overview and agent entry points (expanded).
---

# Ze

Ze is a network OS in Go with its own BGP implementation, YANG-modeled config,
SSH-accessible CLI, HTMX web UI, and agent-facing tooling.

## Agent Entry Points

```sh
ze cli -c "show system diagnostics | json"
ze cli -c "show config validation <file> | json"
ze show diagnostic <diagnostic-code> [| json]
ze config fix --plan <file>
ze help ai '|' json
ze cli -c "show skills | json"
ze cli -c "show skill | limit name <name> [| recursive]"
```

## Diagnostic Loop

1. Run `ze cli -c "show config validation <file> | json"` to get structured diagnostics.
2. For each diagnostic, check `code` and `help` fields.
3. Run `ze show diagnostic <code>` for codes you do not recognize.
4. Run `ze config fix --plan <file>` for repair candidates.
5. Apply the smallest fix, then re-validate.

## Live Runtime Diagnostics Loop

1. Run `ze cli -c "show system diagnostics | json"` (or MCP `ze_show_system` with `{"action":"diagnostics"}`, or MCP resource `ze://diagnostics`) to capture build provenance, `health`, `doctor`, `errors`, `warnings`, `crashes`, `plugins`, `reload`, `recent-logs`, and `runtime` in one call.
2. Inspect `doctor`, `errors`, `crashes`, and `recent-logs` first (including `doctor-internal-defect` from recovered panics and `doctor-dataplane-drift` from dataplane divergence).
3. Investigate only the problems in the snapshot. Use `show crashes | limit name <file>`, `show log recent | limit level err`, `show event recent`, `show system goroutines | limit mode blocked`, `show system profile type heap | summary`, `show system trace`, `show system reload | status`, `show system reload | history`, `show system watchdog`, `show system drift`, `show system bad-packets`, `show firewall trace`, `show rib bgp | best | reason`, `show plugin list`, or scope runtime queries to one plugin with `| limit plugin <name>` and correlate incidents with `| limit operation <id>`.
4. Load `ze cli -c 'show skill | limit name ze-diagnostics'` for the full symptom-to-command routing table, MCP pipe rules, live `request support archive` modules, and bug report checklist.

## Skills

Use `ze show skills` to see all bundled skills.
Use `ze cli -c 'show skill | limit name ze-diagnostics'` for config diagnostics and live runtime debugging (crashes, hangs, drift, packet trace, bad packets, support bundles).
Use `ze cli -c 'show skill | limit name ze-config'` for config syntax and common errors.
Use `ze cli -c 'show skill | limit name ze-commands'` for CLI and dispatch key reference.
Use `ze cli -c 'show skill | limit name ze-agent'` for the agent edit loop.

## Agent Setup

At a shell, `ze create agent skill` sets an agent up. It writes a stub skill named `ze`
for each agent harness it finds (Claude Code, Codex, OpenCode, Pi). The stub tells the
agent to run `ze cli -c 'show skill | limit name ze'`, so the guide always matches the installed binary. For
Claude Code and Codex it also installs a session-start hook that runs
`ze show agent context`, which prints the Ze version, whether the daemon answered, and
the config directory. `agent <name>` sets up one harness only.

- `ze show agent skill` reports each harness, the state of its stub and hook, and the
  path it read. It changes nothing.
- `ze delete agent skill` removes what Ze installed. `agent <name>` removes
  it from one harness, and keeps the shared stub while another harness found reads it.
- Codex runs a new hook only after you trust it: open Codex, run `/hooks`, and trust
  the hook that runs `ze show agent context`.

Through the daemon (MCP, REST, gRPC, SSH, web, `ze cli`), the three `agent skill`
commands write no file. They answer what an agent on another machine places in its own
home.
