# `monitor interface rate`

Stream per\-second traffic rates for your interfaces\.

## Ze command

- Registry path: `monitor interface rate`
- Usage: `monitor interface rate`
- Mode: Read\-only
- Wire method: `ze-iface:monitor-interface-rate`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, rx\-bps\, tx\-bps\, rx\-pps\, tx\-pps
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Stream traffic rates for one interface
- Pipe aliases: none

Shows rx\/tx bytes and packets per second\, updating every second\. Narrow to one interface with \'\| limit name \<name\>\'\.

## Arguments

No command-specific arguments listed.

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
