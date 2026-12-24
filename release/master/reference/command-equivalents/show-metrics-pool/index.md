# `show metrics pool`

Show attribute pool memory usage and dedup efficiency\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show metrics pool`
- Registry path: `show metrics pool`
- Mode: Read\-only
- Wire method: `ze-bgp:pool-stats`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, live\-slots\, dead\-slots\, live\-bytes\, dead\-bytes\, intern\, hits\, dedup\-rate
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns allocated entries\, reference counts\, and deduplication hit rates per attribute type\. Watch the dedup rate to gauge how much memory pooling is saving you\.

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
