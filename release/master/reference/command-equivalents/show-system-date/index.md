# `show system date`

Show the daemon\'s current wall\-clock time and timezone\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system date`
- Registry path: `show system date`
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

### Current date and time of the system

Category: System

On Junos\, read the Current time line\.

## Vendor equivalents

### Junos MX
- `show system uptime` (verified, junos\-show\-system\-uptime)
  - Intent: Current date and time of the system

### IOS XR
- `show clock` (verified, iosxr\-clock\-commands)
  - Intent: Current date and time of the system

### SR OS
- `show system time` (verified, nokia\-cmst\-t)
  - Intent: Current date and time of the system

### VyOS
- `show date` (verified, vyos\-src\-date)
  - Intent: Current date and time of the system
