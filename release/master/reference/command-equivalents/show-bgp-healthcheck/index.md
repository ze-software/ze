# `show bgp healthcheck`

Show healthcheck probe status\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bgp healthcheck`
- Registry path: `show bgp healthcheck`
- Mode: Read\-only
- Wire method: `ze-bgp:show-healthcheck`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, group\, state\, command\, interval\, rise\, fall\, up\-metric\, down\-metric\, disabled\-metric
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow healthcheck probes by probe name; `status`: Show healthcheck probe health rollups by state; `summary`: Show compact healthcheck probe counts
- Pipe aliases: none

Shows each configured probe with its watchdog group\, its FSM state\, its command and its timing and metric parameters\, wrapped in a probes array\. One word typed after the command is the probe it narrows to\, run as \| limit name \<name\>\, or one of its views\, \| status or \| summary\; any other word is refused\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show bgp healthcheck` | Show all healthcheck probes and their FSM state |
| `show bgp healthcheck \| limit name web` | Show one healthcheck probe by name |
| `show bgp healthcheck \| status` | Show healthcheck probe health rollups |
| `show bgp healthcheck \| summary` | Show compact healthcheck probe counts |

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
