# `show ospf database`

Show the OSPF link\-state database\.

## Ze command

- Registry path: `show ospf database`
- Usage: `show ospf database`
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

### OSPF link\-state database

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
