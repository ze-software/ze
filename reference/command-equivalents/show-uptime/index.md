# `show uptime`

Show how long the daemon has been running\.

## Ze command

- Registry path: `show uptime`
- Usage: `show uptime`
- Mode: Read\-only
- Wire method: `ze-cmd:show-uptime`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: uptime\, start\-time\, hardware
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns the start time and elapsed uptime\. Handy after a maintenance window to confirm the process restarted\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Software version and uptime

Category: System

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show system uptime` (verified, vyos\-cli)
  - Intent: Software version and uptime
