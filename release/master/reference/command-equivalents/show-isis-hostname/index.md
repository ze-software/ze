# `show isis hostname`

Show the IS\-IS dynamic\-hostname mapping \(RFC 5301\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show isis hostname`
- Registry path: `show isis hostname`
- Mode: Read\-only
- Wire method: `ze-isis:show-hostname`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: system\-id\, hostname\, level
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `status`: Show dynamic hostname counts and rows; `summary`: Show compact dynamic hostname counts
- Pipe aliases: none

Maps each System ID to the hostname it advertises in TLV 137\, wrapped in a hostnames array\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show isis hostname` | Show System ID to hostname mappings |
| `show isis hostname \| summary` | Show dynamic hostname counts |

## Mapping intents

### IS\-IS system ID to hostname mapping

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show isis hostname` (verified, junos\-isis\-hostname)
  - Intent: IS\-IS system ID to hostname mapping

### IOS XR
- `show isis hostname` (verified, iosxr\-isis\-commands)
  - Intent: IS\-IS system ID to hostname mapping

### SR OS
- `show router isis hostname` (verified, nokia\-cmst\-h)
  - Intent: IS\-IS system ID to hostname mapping

### VyOS
- `show isis hostname` (verified, vyos\-src\-show\-isis)
  - Intent: IS\-IS system ID to hostname mapping
