# `show system file-descriptors`

Show how many file descriptors the daemon has open\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system file-descriptors`
- Registry path: `show system file-descriptors`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-file-descriptors`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: total\, by\-type\, soft\-limit\, hard\-limit\, fds
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `recursive`: Include one row per open file descriptor beside the totals; `summary`: Show file descriptor totals by type and soft\/hard limits
- Pipe aliases: none

Returns totals by type \(socket\, pipe\, file\) and soft\/hard limits by default \(same as \'\| summary\'\)\. Pipe through \'\| recursive\' to append one row per open descriptor with its number\, target\, and type\. Linux only \(reads \/proc\/self\/fd\)\. Check this when you suspect fd exhaustion\.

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
