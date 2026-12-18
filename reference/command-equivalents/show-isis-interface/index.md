# `show isis interface`

Show IS\-IS\-enabled circuits\.

## Ze command

- Registry path: `show isis interface`
- Usage: `show isis interface`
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

### IS\-IS neighbors\, database\, routes\, and interfaces

Category: Routing protocols

IS\-IS routes are one protocol of the route table\: show rib isis\, the short form of show rib \| limit protocol isis\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
