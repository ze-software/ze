# `show isis hostname`

Show the IS\-IS dynamic\-hostname mapping \(RFC 5301\)\.

## Ze command

- Registry path: `show isis hostname`
- Usage: `show isis hostname`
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
