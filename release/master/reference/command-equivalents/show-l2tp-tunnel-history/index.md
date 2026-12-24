# `show l2tp tunnel history`

Show state transitions for one L2TP tunnel \(narrow with \| limit id \<id\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp tunnel history`
- Registry path: `show l2tp tunnel history`
- Mode: Read\-only
- Wire method: `ze-l2tp:tunnel-history`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: timestamp\, from\, to\, trigger
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit id <value>`: Narrow L2TP display output by local tunnel or session ID
- Pipe aliases: none

Timestamped FSM entries showing how the tunnel selected with \'\| limit id \<id\>\' reached its current state\. Use this to diagnose a tunnel establishment failure\.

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
