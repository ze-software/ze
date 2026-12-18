# `show system date`

Show the daemon\'s current wall\-clock time and timezone\.

## Ze command

- Registry path: `show system date`
- Usage: `show system date`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-date`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: time\, timezone\, utc\-offset\-secs\, unix\, unix\-nano
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Useful for correlating log timestamps when the box is in a different timezone than you are\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### System time and NTP state

Category: System

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show date` (verified, vyos\-cli)
  - Intent: System time and NTP state
- `show ntp` (verified, vyos\-cli)
  - Intent: System time and NTP state
