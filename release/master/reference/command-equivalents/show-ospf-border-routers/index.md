# `show ospf border-routers`

Show routes to OSPF area\-border and AS\-boundary routers\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf border-routers`
- Registry path: `show ospf border-routers`
- Mode: Read\-only
- Wire method: `ze-ospf:show-border-routers`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: next\-hop
- Column order: router\-id\, kind\, area\, metric\, next\-hops
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each reachable ABR\/ASBR with its router\-id\, cost\, next\-hops\, and area\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Routes to OSPF area border and AS boundary routers

Category: Routing protocols

Junos lists the two kinds of router with separate commands\.

## Vendor equivalents

### Junos MX
- `show ospf route abr` (verified, junos\-ospf\-route)
  - Intent: Routes to OSPF area border and AS boundary routers
- `show ospf route asbr` (verified, junos\-ospf\-route)
  - Intent: Routes to OSPF area border and AS boundary routers

### IOS XR
- `show ospf border-routers` (verified, iosxr\-ospf\-commands)
  - Intent: Routes to OSPF area border and AS boundary routers

### SR OS

No equivalent listed.

### VyOS
- `show ip ospf border-routers` (verified, vyos\-ospf)
  - Intent: Routes to OSPF area border and AS boundary routers
