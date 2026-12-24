# `show traffic stat`

Show aggregated traffic snapshot \(interface rates\, top talkers\, top ports\, severity\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show traffic stat`
- Registry path: `show traffic stat`
- Mode: Read\-only
- Wire method: `ze-trafficstat:show-traffic-stat`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow traffic statistics to one interface
- Pipe aliases: none

Shows all interfaces in the aggregated traffic snapshot\. Narrow to one interface with \'\| limit name \<interface\>\'\.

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
