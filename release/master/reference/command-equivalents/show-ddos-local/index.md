# `show ddos local`

Show the on\-host DDoS mitigation status\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ddos local`
- Registry path: `show ddos local`
- Mode: Read\-only
- Wire method: `ze-ddos:show-local`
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

The answer states whether an nftables drop rule is installed now\, and the target vector it covers\: prefix\, protocol\, or port\.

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
