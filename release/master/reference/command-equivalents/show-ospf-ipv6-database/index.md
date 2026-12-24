# `show ospf ipv6 database`

Show the OSPFv3 \(IPv6\) link\-state database\, where \| recursive decodes each LSA \(RFC 5340\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf ipv6 database`
- Registry path: `show ospf ipv6 database`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ospfv3-database`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `router-information`
- Answer shape: tab
- Address fields: none
- Column order: address\-family\, instance\-id\, lsas
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested OSPF details up to depth N; `limit <address-family|type|scope> <value>`: Narrow OSPFv3 LSAs by address\-family\, type\, or scope; `recursive`: Expand full OSPF details recursively
- Pipe aliases: none

Lists every native OSPFv3 LSA with its scope\-aware header\. Expand with \| depth 2 or \| recursive to decode each body \(base types\, RFC 8362 extended LSAs\, and unknown function codes as body\-hex\)\. Narrow with \| limit address\-family \<af\>\, \| limit type \<type\> \(including router and extended\)\, or \| limit scope \<link\|area\|as\>\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv3 link\-state database

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show ospf3 database` (verified, junos\-show\-ospf3\-database)
  - Intent: OSPFv3 link\-state database

### IOS XR
- `show ospfv3 database` (verified, iosxr\-ncs5500\-ospfv3)
  - Intent: OSPFv3 link\-state database

### SR OS
- `show router ospf3 database` (verified, nokia\-cmst\-d)
  - Intent: OSPFv3 link\-state database

### VyOS
- `show ipv6 ospfv3 database` (verified, vyos\-ospf)
  - Intent: OSPFv3 link\-state database
