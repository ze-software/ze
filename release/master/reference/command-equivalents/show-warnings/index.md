# `show warnings`

Show active warnings across all subsystems\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show warnings`
- Registry path: `show warnings`
- Mode: Read\-only
- Wire method: `ze-cmd:show-warnings`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: raised\, updated\, severity\, source\, code\, subject\, message\, fix\, operation\-id
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit source <value>`: Filter active warnings by source subsystem
- Pipe aliases: none

Displays any conditions that need your attention \(degraded peers\, resource limits approaching\, etc\.\)\. Pipe through \'\| limit source \<name\>\' to narrow to a single subsystem\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Conditions that need attention now

Category: Operations

Ze covers its peers\, its resource limits and its other components\. The alarm commands of the other systems cover mostly hardware and licenses\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
