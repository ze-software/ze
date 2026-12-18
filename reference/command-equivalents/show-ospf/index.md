# `show ospf`

Show the OSPFv2 process summary \(RFC 2328\)\.

## Ze command

- Registry path: `show ospf`
- Usage: `show ospf`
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

### OSPF overview

Category: Routing protocols

Ze keeps OSPFv2 and OSPFv3 under one object\-rooted OSPF command tree\; IPv6 is a family selector\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
