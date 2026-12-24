# `request class-of-service cleanup`

Retry failed cleanup with the original access owners\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request class-of-service cleanup`
- Registry path: `request class-of-service cleanup`
- Mode: Daemon
- Wire method: `ze-cos:cleanup`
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
- Command pipes: none
- Pipe aliases: none

Retry retained failed cleanup once for each original access owner\. Live users and live transaction tokens retain their policy\.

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
