# `show isis spf-log`

Show recent IS\-IS SPF runs\.

## Ze command

- Registry path: `show isis spf-log`
- Usage: `show isis spf-log`
- Mode: Read\-only
- Wire method: `ze-isis:show-spf-log`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: time\-unix\, level\, trigger\, nodes\, duration\-seconds
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `status`: Show SPF run totals and log entries; `summary`: Show compact SPF run counts by level
- Pipe aliases: none

Returns the most recent SPF runs with their timestamp\, level\, trigger\, duration\, and node count\, newest first\, from a bounded history\, wrapped in an entries array\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show isis spf-log` | Show recent IS\-IS SPF runs |
| `show isis spf-log \| summary` | Show SPF run totals by level |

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
