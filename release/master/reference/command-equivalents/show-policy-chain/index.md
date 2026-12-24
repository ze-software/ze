# `show policy chain`

Show the effective filter chain for peers\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show policy chain [import|export]`
- Registry path: `show policy chain`
- Mode: Read\-only
- Wire method: `ze-bgp:show-policy-chain`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: peer
- Column order: peer\, name\, import\, export
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit peer <value>`: Narrow policy inspection by peer selector
- Pipe aliases: none

Shows the effective import and export filter chains after group inheritance is resolved\. Without a direction keyword\, shows both import and export\. Narrow to specific peers with \'\| limit peer \<selector\>\' \(IP\, peer name\, AS pattern such as as65001\, or \*\)\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Import and export policies applied to a BGP peer

Category: BGP

`show policy chain | limit peer <peer>`

Ze shows only the policies\, in the order they run\. The vendor commands name them among the rest of the neighbor detail\.

## Vendor equivalents

### Junos MX
- `show bgp neighbor <peer>` (verified, junos\-bgp\-neighbor)
  - Intent: Import and export policies applied to a BGP peer

### IOS XR
- `show bgp neighbors <peer>` (verified, iosxr\-bgp\-commands)
  - Intent: Import and export policies applied to a BGP peer

### SR OS
- `show router bgp neighbor <peer>` (verified, nokia\-cmst\-n)
  - Intent: Import and export policies applied to a BGP peer

### VyOS
- `show bgp ipv4 neighbors <peer>` (verified, vyos\-bgp)
  - Intent: Import and export policies applied to a BGP peer
