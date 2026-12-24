# `show env get`

Show one environment variable in detail\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show env get`
- Registry path: `show env get`
- Mode: read\-only\, offline
- Wire method: `ze-env:show-get`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: key\, type\, default\, current\, description
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one registered environment variable by name
- Pipe aliases: none

Returns the variable name\, current value\, default\, and what it controls\. Narrow to one registered variable name using \| limit name \<name\>\. A name Ze never declared is refused\, even when the process inherited it\.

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
