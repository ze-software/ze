# `show policy chain`

Show the effective filter chain for peers\.

## Ze command

- Registry path: `show policy chain`
- Usage: `show policy chain [import|export]`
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

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
