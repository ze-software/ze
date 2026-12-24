# `show agent <claude|codex|opencode|pi> skill`

Show whether the ze skill is set up for each agent harness\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show agent <claude|codex|opencode|pi> skill`
- Registry path: `show agent skill`
- Mode: read\-only\, offline
- Wire method: `ze-skills:show-agent-skill`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: note\, rows\; agent\, item\, harness\, state\, path\, note\, content
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

At a shell\, reports for each harness the plugin knows whether it was found and whether the ze stub skill and\, for Claude Code and Codex\, the session\-start hook are installed\, and changes no file\. Through the daemon\, answers the stub a remote agent places\, since the daemon cannot see the caller\'s home\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `agent` | enum | no | `claude`, `codex`, `opencode`, `pi` | Agent harness\. | The one harness to act on\. Without it create acts on every harness whose configuration directory exists\, and show reports every harness Ze knows\. |

## Mapping intents

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
