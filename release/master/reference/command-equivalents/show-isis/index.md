# `show isis`

Show IS\-IS speaker overview and status\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show isis`
- Registry path: `show isis`
- Mode: Read\-only
- Wire method: `ze-isis:show-isis`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `database`, `hostname`, `interface`, `neighbor`, `spf-log`
- Answer shape: doc
- Address fields: none
- Column order: configured\, system\-id\, hostname\, level\, metric\-style\, overload\, draining\, interfaces\-total\, interfaces\-active\, adjacencies\-total\, adjacencies\-up\, lsps\-l1\, lsps\-l2\, routes\-ipv4\, routes\-ipv6\, spf\-runs\, nets\, lsp\-lifetime\, lsp\-refresh\-interval
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `status`: Show IS\-IS health and operational status; `summary`: Show compact IS\-IS overview and totals
- Pipe aliases: none

Returns an IS\-IS speaker overview \(System ID\, level\, NETs\, metric style\, overload state\, and counts of circuits\, adjacencies\, LSPs\, routes\, and SPF runs\)\. Use \| status or \| summary for focused views\, or the subcommands for neighbors\, database\, interfaces\, hostnames\, and SPF history\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show isis` | Show IS\-IS speaker overview |
| `show isis \| status` | Show IS\-IS operational health |
| `show isis \| summary` | Show compact IS\-IS totals |

## Mapping intents

### IS\-IS overview

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show isis overview` (verified, junos\-isis\-overview)
  - Intent: IS\-IS overview

### IOS XR
- `show isis protocol` (verified, iosxr\-isis\-commands)
  - Intent: IS\-IS overview

### SR OS
- `show router isis status` (verified, nokia\-cmst\-s)
  - Intent: IS\-IS overview

### VyOS
- `show isis summary` (verified, vyos\-src\-show\-isis)
  - Intent: IS\-IS overview
