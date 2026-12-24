# `show ddos flowspec`

Show the upstream FlowSpec and RTBH DDoS mitigation status\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ddos flowspec`
- Registry path: `show ddos flowspec`
- Mode: Read\-only
- Wire method: `ze-ddos:show-flowspec`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: enabled\, active
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The status names whether a rule is announced now\, the target vector that rule covers\, and whether the leak\-probe is running\.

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
