# `show bgp health`

Quick health check for all your BGP peers\.

## Ze command

- Registry path: `show bgp health`
- Usage: `show bgp health`
- Mode: Read\-only
- Wire method: `ze-bgp:show-health`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: peer
- Column order: peer\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, as\, uptime
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each peer with its address\, session FSM state\, peer lifecycle\, current reason\, ASN and uptime\. Also counts all peers and the peers whose lifecycle has not reached established\.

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
