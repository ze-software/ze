# `show ospf ipv6 interface`

Show OSPFv3 \(IPv6\-family\) interfaces and their RFC 4552 IPsec status\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf ipv6 interface`
- Registry path: `show ospf ipv6 interface`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ipv6-interface`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: address\-family\, instance\-id\, interface\, ipsec\, installed
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested OSPF details up to depth N; `limit <address-family|name> <value>`: Narrow interfaces by name or address family; `recursive`: Expand full OSPF details recursively
- Pipe aliases: none

Returns per\-interface OSPFv3 RFC 4552 IPsec status \(protocol\, SPI\, installed\; never the key\)\. Narrow by address family with \| limit address\-family \<af\> and expand full ISM state\, DR\/BDR\, timers\, Interface ID\, and Instance ID with \| depth 2 or \| recursive\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv3 interface state

Category: Routing protocols

`show ospf ipv6 interface | recursive`

Without \| recursive\, Ze shows only the IPsec protection of each interface\.

## Vendor equivalents

### Junos MX
- `show ospf3 interface` (verified, junos\-ospf\-interface)
  - Intent: OSPFv3 interface state

### IOS XR
- `show ospfv3 interface` (verified, iosxr\-ospfv3\-commands)
  - Intent: OSPFv3 interface state

### SR OS
- `show router ospf3 interface` (verified, nokia\-cmst\-i)
  - Intent: OSPFv3 interface state

### VyOS
- `show ipv6 ospfv3 interface` (verified, vyos\-ospf)
  - Intent: OSPFv3 interface state
