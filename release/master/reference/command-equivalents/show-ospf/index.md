# `show ospf`

Show the OSPFv2 process summary \(RFC 2328\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf`
- Registry path: `show ospf`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ospf`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `border-routers`, `database`, `graceful-restart`, `instance`, `interface`, `ipv6`, `ldp-sync`, `neighbor`, `segment-routing`, `spf`, `te-database`, `virtual-links`
- Answer shape: tab
- Address fields: none
- Column order: area\-id\, type\, interface\-count
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `status`: Show OSPFv2 health\, role\, and neighbor rollups; `summary`: Show compact OSPFv2 process summary counts
- Pipe aliases: none

Returns the router\-id\, the areas\, the ABR and ASBR status\, and the stub\-router \(max\-metric\) state\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv2 overview\: router ID\, areas and router role

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show ospf overview` (verified, junos\-ospf\-overview)
  - Intent: OSPFv2 overview\: router ID\, areas and router role

### IOS XR
- `show ospf` (verified, iosxr\-ospf\-commands)
  - Intent: OSPFv2 overview\: router ID\, areas and router role

### SR OS
- `show router ospf status` (verified, nokia\-cmst\-s)
  - Intent: OSPFv2 overview\: router ID\, areas and router role

### VyOS
- `show ip ospf` (verified, vyos\-src\-show\-ip\-ospf)
  - Intent: OSPFv2 overview\: router ID\, areas and router role
