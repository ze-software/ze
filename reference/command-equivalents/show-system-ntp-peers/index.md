# `show system ntp peers`

Show NTP peers with offset\, RTT\, stratum\, and reachability\.

## Ze command

- Registry path: `show system ntp peers`
- Usage: `show system ntp peers`
- Mode: Read\-only
- Wire method: `ze-ntp:show-system-ntp-peers`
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
- Command pipes: none
- Pipe aliases: none

Tells you whether your clock is synced and how far off each NTP server thinks you are\.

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
