# `show system watchdog`

Show daemon liveness watchdog status\, probes\, and stall records\.

## Ze command

- Registry path: `show system watchdog`
- Usage: `show system watchdog`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-watchdog`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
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
