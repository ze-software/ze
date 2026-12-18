# `show ospf neighbor`

Show OSPF neighbors\.

## Ze command

- Registry path: `show ospf neighbor`
- Usage: `show ospf neighbor`
- Mode: Read\-only
- Wire method: `ze-ospf:show-neighbor`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: router\-id\, interface\, state\, area\, priority\, dead\-time\, dr\, bdr\, opaque\-capable
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested OSPF details up to depth N; `limit <router-id|interface> <value>`: Narrow neighbors by router ID or interface; `recursive`: Expand full OSPF details recursively
- Pipe aliases: none

Returns each neighbor\'s router\-id\, interface\, adjacency state\, DR\/BDR\, priority\, dead time\, and address\. Expand full DD sequence\, decoded Options including the RFC 5250 O\-bit\, request\/summary list sizes\, and last NSM event with \| depth 2 or \| recursive\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPF neighbor state

Category: Routing protocols

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
