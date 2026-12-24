# `show system watchdog`

Show daemon liveness watchdog status\, probes\, and stall records\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system watchdog`
- Registry path: `show system watchdog`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-watchdog`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: running\, ticks\, stall\-count\, interval\-ms\, stall\-threshold\-ms\, last\-tick\-at\, probes\, hung\-handlers\, recent\-stalls
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Reports the always\-on daemon liveness watchdog state\, tick interval\, stall threshold\, registered health probes\, active hung command handlers\, and recent automatically captured stall records with bounded goroutine stacks\.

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
