# `system help`

List the subcommands the system verb accepts\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `system help`
- Registry path: `system help`
- Mode: Read\-only
- Wire method: `ze-plugin:system-help`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The list carries the built\-in commands first\, then the commands the plugins registered\, each written as \'name \- description\'\. A plugin command marked hidden is left out\. With no dispatcher\, Ze answers a short fixed list instead\.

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
