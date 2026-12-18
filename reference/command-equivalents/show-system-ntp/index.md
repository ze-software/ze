# `show system ntp`

NTP clock synchronization status\.

## Ze command

- Registry path: `show system ntp`
- Usage: `show system ntp`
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

The answer carries enabled false alone when NTP is off\. It carries the same when the daemon has recorded no state yet\, so the two cases read alike\. An enabled client answers whether it is synced\, its source\, the offset\, the stratum and the poll interval\. The last\-sync time is present only after a synchronization has happened\.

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
