# `show isis interface`

Show IS\-IS\-enabled circuits\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show isis interface`
- Registry path: `show isis interface`
- Mode: Read\-only
- Wire method: `ze-isis:show-interface`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, level\, circuit\-type\, metric\, adjacencies\-up\, passive\, hello\-interval\, hold\-multiplier
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Show one IS\-IS interface by name; `status`: Show IS\-IS circuit health rollups and rows; `summary`: Show compact IS\-IS circuit counts
- Pipe aliases: none

Returns level\, circuit type\, metric\, hello interval\, hold multiplier\, passive flag\, DIS state\, and the count of Up adjacencies per configured circuit\, wrapped in an interfaces array\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show isis interface` | Show all IS\-IS\-enabled circuits |
| `show isis interface \| summary` | Show IS\-IS circuit totals |

## Mapping intents

### Interfaces that run IS\-IS

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show isis interface` (verified, junos\-show\-isis\-interface)
  - Intent: Interfaces that run IS\-IS

### IOS XR
- `show isis interface` (verified, iosxr\-isis\-commands)
  - Intent: Interfaces that run IS\-IS

### SR OS
- `show router isis interface` (verified, nokia\-cmst\-i)
  - Intent: Interfaces that run IS\-IS

### VyOS
- `show isis interface detail` (verified, vyos\-src\-show\-isis)
  - Intent: Interfaces that run IS\-IS
