# `show container session list`

List open shell sessions across containers\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show container session list`
- Registry path: `show container session list`
- Mode: Read\-only
- Wire method: `ze-container:show-session-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: id\, container\, user\, surface\, remote\-address\, started\-at\, idle\-seconds
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

One row for each open container shell session\: id\, container\, user\, surface\, remote\-address\, started\-at\, and idle\-seconds\.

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
