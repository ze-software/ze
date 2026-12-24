# `show storage smart`

Show disk health via SMART data\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show storage smart`
- Registry path: `show storage smart`
- Mode: Read\-only
- Wire method: `ze-storage:show-smart`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, transport\, healthy\, temp\-celsius\, error\-count\, percent\-used\, available\-spare\, power\-on\-hours\, smart\-enabled\, unavailable\, last\-checked\, last\-short\-test\, last\-long\-test
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns health status\, temperature\, power\-on hours\, and self\-test schedule for each block device\. Replace drives that report failing health before they cause data loss\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show disk health from SMART data

Category: System

Ze reports every disk in one answer\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show hardware storage smart <disk>` (verified, vyos\-src\-show\-hardware)
  - Intent: Show disk health from SMART data
