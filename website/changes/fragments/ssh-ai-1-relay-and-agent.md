---
spec: ssh-ai-1-relay-and-agent
topic: CLI
feature: ai-first-design
---

## Before

Operators connecting to an air-gapped Ze router had no built-in way to ask an AI assistant about router state or stage configuration edits from inside an SSH session. Using an AI assistant required exposing an inbound MCP HTTP listener on the router and connecting an external client to it. Default builds also had no opt-in AI build gate or guidance when running an AI command.

## After

Operators using an opt-in `ze_ai` build of Ze can keep LLM credentials, DNS, TLS trust, and network access entirely on their laptop while working inside an interactive `ze cli` SSH session. With a profile configured in `~/.config/ze/ai.conf` (or `--ai-endpoint` and `--ai-model` flags), `ze cli` forwards non-secret session metadata and opens a per-session reverse SSH channel (`ze-ai-forward@ze-software.com`) with no router TCP listener and no router `ai {}` configuration. Inside the session, `request ai prompt <text>` streams answers and tool progress using a compact seven-tool set covering live reference, bundled guides, command execution (read-only verbs run directly; eligible operational action commands prompt `[y/N]` with secrets redacted; `commit`, `set`/`delete`, `monitor`, recursive `request ai`, `| save`, and `| log` are refused), and candidate-config staging that prints `show config diff` without ever committing automatically. Default builds omit the agent runner and refuse `request ai` with the exact `-tags "... ze_ai"` rebuild command.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
