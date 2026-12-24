# `show system goroutines`

Dump goroutine stacks for debugging hangs or deadlocks\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system goroutines`
- Registry path: `show system goroutines`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-goroutines`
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
- Command pipes: `limit <plugin|mode> <value>`: Select the goroutine view by mode \(summary\, blocked\, full\)\, or inspect a running plugin process by endpoint name; `recursive`: Dump every goroutine stack\, up to 16 MB \(same as \| limit mode full\); `summary`: Show the goroutine total and the count per state \(the default\)
- Pipe aliases: none

Returns the goroutine total and a count per state by default \(same as \'\| summary\'\)\. Pipe through \'\| limit mode blocked\' to list waiting goroutines\, \'\| recursive\' to dump every goroutine stack \(up to 16 MB\)\, or \'\| limit plugin \<name\>\' to inspect a running plugin process\. Share the output with support when the daemon stops responding\.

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
