# `show ospf database`

Show the OSPF link\-state database\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf database`
- Registry path: `show ospf database`
- Mode: Read\-only
- Wire method: `ze-ospf:show-database`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `router-information`
- Answer shape: doc
- Address fields: router\-address\, prefix\, local\-addresses\, remote\-addresses\, remote\-asbr\-ipv4\, remote\-asbr\-ipv6
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested OSPF details up to depth N; `limit type <value>`: Narrow OSPFv2 LSAs by LSA type; `recursive`: Expand full OSPF details recursively
- Pipe aliases: none

Lists each LSA with its LS Type\, Link State ID\, Advertising Router\, sequence number\, age\, and checksum\. Narrow by LSA type with \| limit type \<type\> \(router\, network\, summary\, asbr\-summary\, external\, nssa\-external\, opaque\-link\, opaque\-area\, opaque\-as\) and decode opaque LSA bodies with \| depth 2 or \| recursive\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv2 link\-state database

Category: Routing protocols

### OSPF opaque LSAs of an area

Category: Routing protocols

`show ospf database | limit type opaque-area`

Add \| recursive to decode the content of each LSA\. SR OS answers for the area you name\.

## Vendor equivalents

### Junos MX
- `show ospf database` (verified, junos\-show\-ospf\-database)
  - Intent: OSPFv2 link\-state database
- `show ospf database opaque-area` (verified, junos\-show\-ospf\-database)
  - Intent: OSPF opaque LSAs of an area

### IOS XR
- `show ospf database` (verified, iosxr\-ospf\-commands)
  - Intent: OSPFv2 link\-state database
- `show ospf database opaque-area` (verified, iosxr\-ospf\-commands)
  - Intent: OSPF opaque LSAs of an area

### SR OS
- `show router ospf database` (verified, nokia\-cmst\-d)
  - Intent: OSPFv2 link\-state database
- `show router ospf opaque-database area <area>` (verified, nokia\-cmst\-o)
  - Intent: OSPF opaque LSAs of an area

### VyOS
- `show ip ospf database` (verified, vyos\-ospf)
  - Intent: OSPFv2 link\-state database
- `show ip ospf database opaque-area` (verified, vyos\-ospf)
  - Intent: OSPF opaque LSAs of an area
