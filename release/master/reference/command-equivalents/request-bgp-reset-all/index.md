# `request bgp reset all`

Hard reset all BGP sessions\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp reset all`
- Registry path: `request bgp reset all`
- Mode: Daemon
- Wire method: `ze-bgp:reset-all`
- Backends: any backend
- Task support: forbidden: the MCP server never answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: peer\, name\, group\, action\, result\, reason
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Request an Administrative Reset of each current BGP session\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Hard reset every BGP session

Category: BGP

## Vendor equivalents

### Junos MX
- `clear bgp neighbor all` (verified, junos\-clear\-bgp)
  - Intent: Hard reset every BGP session

### IOS XR
- `clear bgp *` (verified, iosxr\-bgp\-tasks)
  - Intent: Hard reset every BGP session

### SR OS
- `clear router bgp neighbor all` (verified, nokia\-cmst\-n)
  - Intent: Hard reset every BGP session

### VyOS
- `reset ip bgp all` (verified, vyos\-bgp)
  - Intent: Hard reset every BGP session
