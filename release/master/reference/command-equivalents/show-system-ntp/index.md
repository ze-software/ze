# `show system ntp`

NTP clock synchronization status\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system ntp`
- Registry path: `show system ntp`
- Mode: Read\-only
- Wire method: `ze-ntp:show-system-ntp`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `peers`
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The answer carries enabled false alone when NTP is off\. Until an enabled client has recorded its first state\, the command returns an error\, because a state not known yet is not NTP off\. An enabled client answers whether it is synced\, its source\, the offset\, the stratum and the poll interval\. The last\-sync time is present only after a synchronization has happened\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### NTP synchronization state of the system clock

Category: System

## Vendor equivalents

### Junos MX
- `show ntp status` (verified, junos\-show\-ntp\-status)
  - Intent: NTP synchronization state of the system clock

### IOS XR
- `show ntp status` (verified, iosxr\-ntp\-commands)
  - Intent: NTP synchronization state of the system clock

### SR OS
- `show system ntp` (verified, nokia\-cmst\-n)
  - Intent: NTP synchronization state of the system clock

### VyOS
- `show ntp system` (verified, vyos\-src\-ntp)
  - Intent: NTP synchronization state of the system clock
