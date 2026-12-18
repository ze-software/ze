# `show ospf ipv6 database`

Show the OSPFv3 \(IPv6\) link\-state database\, where \| recursive decodes each LSA \(RFC 5340\)\.

## Ze command

- Registry path: `show ospf ipv6 database`
- Usage: `show ospf ipv6 database`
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
