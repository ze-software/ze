# `show ospf ipv6 neighbor`

Show the OSPFv3 \(IPv6\) neighbors\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf ipv6 neighbor`
- Registry path: `show ospf ipv6 neighbor`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ospfv3-neighbor`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: address\-family\, instance\-id\, router\-id\, interface\, state\, area\, priority\, dead\-time\, dr\, bdr
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested OSPF details up to depth N; `limit <address-family|router-id|interface> <value>`: Narrow neighbors by router ID or interface or address family; `recursive`: Expand full OSPF details recursively
- Pipe aliases: none

Each neighbor carries the link\-local address as its identity\, the adjacency state\, the DR and BDR by Router ID\, and the dead time\. Narrow with \| limit address\-family \<af\> and expand full DD sequence\, decoded Options \(R\/V6\/E\/N\/AF\)\, list sizes\, and last NSM event with \| depth 2 or \| recursive\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv3 neighbors and their state

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show ospf3 neighbor` (verified, junos\-show\-ospf\-ospf3\-neighbor)
  - Intent: OSPFv3 neighbors and their state

### IOS XR
- `show ospfv3 neighbor` (verified, iosxr\-ospfv3\-commands)
  - Intent: OSPFv3 neighbors and their state

### SR OS
- `show router ospf3 neighbor` (verified, nokia\-cmst\-n)
  - Intent: OSPFv3 neighbors and their state

### VyOS
- `show ipv6 ospfv3 neighbor` (verified, vyos\-ospf)
  - Intent: OSPFv3 neighbors and their state
