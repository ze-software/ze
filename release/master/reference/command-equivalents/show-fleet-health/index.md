# `show fleet health`

Show aggregated component health across declared managed devices\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet health`
- Registry path: `show fleet health`
- Mode: Read\-only
- Wire method: `ze-managed:fleet-health`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: total\, healthy\, degraded\, down\, unreported\, devices
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Show aggregated component health across declared managed devices\, including healthy\, degraded\, down\, and unreported counts plus the degraded or down devices\.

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
