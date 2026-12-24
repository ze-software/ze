# `show debug`

Show live debug state from the running daemon\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show debug`
- Registry path: `show debug`
- Mode: Read\-only
- Wire method: `ze-debug:debug-state`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `profile`
- Answer shape: tab
- Address fields: none
- Column order: name\, level\, flags\, scopes
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists every registered subsystem with its current log level and any active flag or scope filters\. Unlike \'debug show\' \(which reads the stored profile\)\, this reflects actual runtime state\.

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
