# `show isis spf-log`

Show recent IS\-IS SPF runs\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show isis spf-log`
- Registry path: `show isis spf-log`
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

### IS\-IS SPF run history

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show isis spf log` (verified, junos\-isis\-spf)
  - Intent: IS\-IS SPF run history

### IOS XR
- `show isis spf-log` (verified, iosxr\-isis\-commands)
  - Intent: IS\-IS SPF run history

### SR OS
- `show router isis spf-log` (verified, nokia\-cmst\-s)
  - Intent: IS\-IS SPF run history

### VyOS

No equivalent listed.
