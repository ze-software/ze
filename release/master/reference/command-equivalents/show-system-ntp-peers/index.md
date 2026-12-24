# `show system ntp peers`

Show NTP peers with offset\, RTT\, stratum\, and reachability\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system ntp peers`
- Registry path: `show system ntp peers`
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

### NTP servers and the clock offset to each

Category: System

## Vendor equivalents

### Junos MX
- `show ntp associations` (verified, junos\-show\-ntp\-associations)
  - Intent: NTP servers and the clock offset to each

### IOS XR
- `show ntp associations` (verified, iosxr\-ntp\-commands)
  - Intent: NTP servers and the clock offset to each

### SR OS
- `show system ntp servers` (verified, nokia\-cmst\-n)
  - Intent: NTP servers and the clock offset to each

### VyOS
- `show ntp` (verified, vyos\-src\-ntp)
  - Intent: NTP servers and the clock offset to each
