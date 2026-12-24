# `show isis neighbor`

Show IS\-IS adjacencies\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show isis neighbor`
- Registry path: `show isis neighbor`
- Mode: Read\-only
- Wire method: `ze-isis:show-neighbor`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: ipv4\, ipv6
- Column order: system\-id\, interface\, level\, state\, ipv4\, ipv6\, hold\-time\, hold\-expiry\-unix
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit system-id <value>`: Show adjacencies with one IS\-IS system ID; `status`: Show IS\-IS neighbor health rollups and rows; `summary`: Show IS\-IS neighbor counts by level and state
- Pipe aliases: none

Returns the neighbor System ID\, interface\, level\, adjacency state\, and hold time for each IS\-IS neighbor across every live circuit\, wrapped in a neighbors array\. Use \| status or \| summary for adjacency rollups\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show isis neighbor` | Show all IS\-IS neighbor adjacencies |
| `show isis neighbor \| status` | Show neighbor health rollups and rows |
| `show isis neighbor \| summary` | Show neighbor counts |

## Mapping intents

### IS\-IS neighbors and their state

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show isis adjacency` (verified, junos\-show\-isis\-adjacency)
  - Intent: IS\-IS neighbors and their state

### IOS XR
- `show isis neighbors` (verified, iosxr\-isis\-commands)
  - Intent: IS\-IS neighbors and their state

### SR OS
- `show router isis adjacency` (verified, nokia\-cmst\-a)
  - Intent: IS\-IS neighbors and their state

### VyOS
- `show isis neighbor` (verified, vyos\-isis)
  - Intent: IS\-IS neighbors and their state
