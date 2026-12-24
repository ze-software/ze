# `clear vrrp statistics all`

Reset every VRRP virtual router\'s counters to zero\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear vrrp statistics all`
- Registry path: `clear vrrp statistics all`
- Mode: Daemon
- Wire method: `ze-vrrp:clear-statistics`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Protocol state is untouched\: clearing counters never triggers a failover\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Clear VRRP counters

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `clear vrrp all` (verified, junos\-clear\-vrrp)
  - Intent: Clear VRRP counters

### IOS XR
- `clear vrrp statistics` (verified, iosxr\-vrrp\-commands)
  - Intent: Clear VRRP counters

### SR OS
- `clear router vrrp statistics` (verified, nokia\-cmst\-s)
  - Intent: Clear VRRP counters

### VyOS

No equivalent listed.
