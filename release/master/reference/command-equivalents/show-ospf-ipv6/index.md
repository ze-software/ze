# `show ospf ipv6`

Show the OSPFv3 \(IPv6\) address\-family instances \(RFC 5838\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf ipv6`
- Registry path: `show ospf ipv6`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ipv6`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `database`, `graceful-restart`, `instance`, `interface`, `neighbor`, `segment-routing`, `spf`
- Answer shape: tab
- Address fields: none
- Column order: address\-family\, instance\-id\, router\-id\, interfaces\, neighbors
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `status`: Show OSPFv3 running address families and neighbor totals; `summary`: Show compact OSPFv3 instance and neighbor counts
- Pipe aliases: none

Lists each configured address family \(ipv6\-unicast\, ipv6\-multicast\, ipv4\-unicast\, ipv4\-multicast\) with its Instance ID\, router\-id\, and neighbor\/interface counts\, so multiple AF instances on a link are distinguishable\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv3 overview\: running instances and their router IDs

Category: Routing protocols

Ze prints one row for each address family\, with its interface and neighbor counts\. It does not list the areas here\.

## Vendor equivalents

### Junos MX
- `show ospf3 overview` (verified, junos\-ospf\-overview)
  - Intent: OSPFv3 overview\: running instances and their router IDs

### IOS XR
- `show ospfv3` (verified, iosxr\-ncs5500\-ospfv3)
  - Intent: OSPFv3 overview\: running instances and their router IDs

### SR OS
- `show router ospf3 status` (verified, nokia\-cmst\-s)
  - Intent: OSPFv3 overview\: running instances and their router IDs

### VyOS
- `show ipv6 ospfv3` (verified, vyos\-ipv6)
  - Intent: OSPFv3 overview\: running instances and their router IDs
